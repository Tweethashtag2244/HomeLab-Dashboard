package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web/*
var webFS embed.FS

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	authPath := envOr("CASAVAULT_AUTH_PATH", "/etc/casavault-home/auth.json")
	initPassPath := envOr("CASAVAULT_INIT_PASS_PATH", "/etc/casavault-home/initial-password.txt")
	configEnvPath := envOr("CASAVAULT_CONFIG_ENV", "/etc/casavault-home/config.env")
	listenAddr := envOr("CASAVAULT_LISTEN", "0.0.0.0:3006")
	upstreamURL := envOr("CASAVAULT_UPSTREAM", "http://127.0.0.1:3007")
	dockerSock := envOr("CASAVAULT_DOCKER_SOCK", "/var/run/docker.sock")
	appearancePath := envOr("CASAVAULT_APPEARANCE_PATH", "/etc/casavault-home/appearance.json")
	wallpapersDir := envOr("CASAVAULT_WALLPAPERS_DIR", "/var/lib/casavault-home/wallpapers")
	homepageDir := envOr("CASAVAULT_HOMEPAGE_DIR", "/srv/dev-disk-by-uuid-11111111-1111-4111-8111-111111111111/proxshare-ssd/StackData/AppData/homepage")
	publicCustomJS := envOr("CASAVAULT_PUBLIC_CUSTOM_JS", filepath.Join(homepageDir, "public", "custom.js"))
	publicPresetsPath := envOr("CASAVAULT_PUBLIC_PRESETS_PATH", "/etc/casavault-home/public-presets.json")
	adminServicesPath := envOr("CASAVAULT_ADMIN_SERVICES_YAML", filepath.Join(homepageDir, "admin", "services.yaml"))
	publicServicesPath := envOr("CASAVAULT_PUBLIC_SERVICES_YAML", filepath.Join(homepageDir, "public", "services.yaml"))
	publicSettingsPath := envOr("CASAVAULT_PUBLIC_SETTINGS_YAML", filepath.Join(homepageDir, "public", "settings.yaml"))
	urlsJSONPath := envOr("CASAVAULT_URLS_JSON", filepath.Join(homepageDir, "urls.json"))

	// CLI subcommand: casavault-control set-password
	if len(os.Args) >= 2 && os.Args[1] == "set-password" {
		am, err := NewAuthManager(authPath, initPassPath)
		if err != nil {
			log.Fatalf("init auth: %v", err)
		}
		var newPass string
		if len(os.Args) >= 3 {
			newPass = os.Args[2]
		} else {
			fmt.Print("New admin password (min 8 chars): ")
			sc := bufio.NewScanner(os.Stdin)
			if sc.Scan() {
				newPass = strings.TrimSpace(sc.Text())
			}
		}
		if err := am.ForceSetPassword(newPass); err != nil {
			log.Fatalf("set-password failed: %v", err)
		}
		fmt.Println("Password updated successfully.")
		return
	}

	authMgr, err := NewAuthManager(authPath, initPassPath)
	if err != nil {
		log.Fatalf("failed to initialize auth: %v", err)
	}
	appCfg := LoadEnvConfig(configEnvPath)
	dockerClient := NewDockerClient(dockerSock)
	telemetry := NewTelemetryCollector(dockerClient)
	apps := NewAppController(appCfg, dockerClient)
	appearance, err := NewAppearanceManager(appearancePath, wallpapersDir, publicCustomJS)
	if err != nil {
		log.Fatalf("failed to initialize appearance manager: %v", err)
	}
	pubCatalog, err := NewPublicCatalogManager(
		publicPresetsPath,
		adminServicesPath,
		publicServicesPath,
		publicSettingsPath,
		urlsJSONPath,
		publicCustomJS,
	)
	if err != nil {
		log.Fatalf("failed to initialize public catalog manager: %v", err)
	}

	target, err := url.Parse(upstreamURL)
	if err != nil {
		log.Fatalf("invalid upstream URL: %v", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origHost := req.Host
		origDirector(req)
		// Preserve Host header so Homepage's HOMEPAGE_ALLOWED_HOSTS validates cleanly
		req.Host = origHost
		req.Header.Set("X-Forwarded-Host", origHost)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "Admin Homepage backend (127.0.0.1:3007) temporarily unavailable", http.StatusBadGateway)
	}

	staticSub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embed sub: %v", err)
	}
	loginHTML, err := webFS.ReadFile("web/login.html")
	if err != nil {
		log.Fatalf("embed login.html: %v", err)
	}

	internalToken := appCfg.Get("INTERNAL_TOKEN")

	mux := http.NewServeMux()

	// Unauthenticated health probe
	mux.HandleFunc("/ctrl/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	// Unauthenticated read-only Public Appearance, Dual URLs & Wallpapers (zero secrets, CORS-enabled)
	mux.HandleFunc("/ctrl/public/appearance", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "no-cache")
		cfg := appearance.Get()
		writeJSON(w, 200, map[string]any{
			"updated_at":   cfg.UpdatedAt,
			"public_dark":  cfg.PublicDark,
			"public_light": cfg.PublicLight,
			"urls":         pubCatalog.GetPublicDualURLs(),
		})
	})

	mux.HandleFunc("/ctrl/public/urls", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "no-cache")
		writeJSON(w, 200, map[string]any{
			"urls": pubCatalog.GetPublicDualURLs(),
		})
	})

	mux.HandleFunc("/ctrl/public/wallpapers/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/ctrl/public/wallpapers/")
		appearance.ServeWallpaper(w, r, name)
	})

	// Internal token-protected VPN info endpoint for Homepage Admin's Gluetun card
	mux.HandleFunc("/ctrl/internal/gluetun", func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Internal-Token")
		if internalToken == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(internalToken)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		vpn := telemetry.GetVPN(r.Context())
		status := "Disconnected"
		if vpn.Running {
			status = "Connected"
		}
		writeJSON(w, 200, map[string]any{
			"status":         status,
			"public_ip":      vpn.PublicIP,
			"forwarded_port": vpn.ForwardedPort,
		})
	})

	// Internal token-protected Jellyfin 10.11+ summary endpoint for Homepage Admin's Jellyfin card
	mux.HandleFunc("/ctrl/internal/jellyfin", func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Internal-Token")
		if internalToken == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(internalToken)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		summary, err := apps.JellyfinSummary(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, summary)
	})

	// Login page & POST
	mux.HandleFunc("/ctrl/login", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if authMgr.IsAuthenticated(r) {
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			page := strings.ReplaceAll(string(loginHTML), "__TOTP_ENABLED__", fmt.Sprintf("%v", authMgr.TOTPEnabled()))
			_, _ = w.Write([]byte(page))

		case http.MethodPost:
			ip := ClientIP(r)
			if ok, waitSec := authMgr.CheckRateLimit(ip); !ok {
				w.Header().Set("Retry-After", fmt.Sprintf("%d", waitSec))
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error":       fmt.Sprintf("Too many failed login attempts. Try again in %d seconds.", waitSec),
					"retry_after": waitSec,
				})
				return
			}
			var body struct {
				Password string `json:"password"`
				TOTP     string `json:"totp"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
				writeJSON(w, 400, map[string]string{"error": "Invalid JSON body"})
				return
			}
			ok, msg := authMgr.VerifyLogin(body.Password, body.TOTP)
			if !ok {
				authMgr.RecordFailure(ip)
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"error":        msg,
					"totp_enabled": authMgr.TOTPEnabled(),
				})
				return
			}
			authMgr.ClearFailures(ip)
			authMgr.SetSessionCookie(w, r)
			writeJSON(w, 200, map[string]any{"ok": true})

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/ctrl/logout", func(w http.ResponseWriter, r *http.Request) {
		authMgr.ClearSessionCookie(w, r)
		if r.Method == http.MethodPost {
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		http.Redirect(w, r, "/ctrl/login", http.StatusFound)
	})

	// Helper middleware for authenticated /ctrl/* routes
	requireAuth := func(next http.HandlerFunc, mutating bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !authMgr.IsAuthenticated(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
				return
			}
			if mutating && !CheckCSRF(r) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "CSRF check failed"})
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next(w, r)
		}
	}

	// Authenticated static assets injected into Homepage Admin
	staticServer := http.StripPrefix("/ctrl/static/", http.FileServer(http.FS(staticSub)))
	mux.HandleFunc("/ctrl/static/", func(w http.ResponseWriter, r *http.Request) {
		if !authMgr.IsAuthenticated(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		staticServer.ServeHTTP(w, r)
	})

	// Telemetry (pull-only!)
	mux.HandleFunc("/ctrl/api/telemetry", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		snap := telemetry.Collect(r.Context())
		writeJSON(w, 200, snap)
	}, false))

	// Appearance, Wallpaper & Layout Controls (Admin Dark/Light + Public Dark/Light + Top/Left/Right)
	mux.HandleFunc("/ctrl/api/appearance", func(w http.ResponseWriter, r *http.Request) {
		if !authMgr.IsAuthenticated(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodGet:
			uploads, _ := appearance.ListUploads()
			writeJSON(w, 200, map[string]any{
				"config":  appearance.Get(),
				"uploads": uploads,
			})
		case http.MethodPost:
			if !CheckCSRF(r) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "CSRF check failed"})
				return
			}
			var next AppearanceConfig
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&next); err != nil {
				writeJSON(w, 400, map[string]string{"error": "invalid appearance JSON"})
				return
			}
			saved, err := appearance.Update(next)
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "config": saved, "message": "Appearance & wallpapers saved"})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/ctrl/api/appearance/upload", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		item, err := appearance.SaveUpload(r)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "upload": item, "message": "Wallpaper uploaded"})
	}, true))

	mux.HandleFunc("/ctrl/api/appearance/uploads/", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete && r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/ctrl/api/appearance/uploads/")
		if err := appearance.DeleteUpload(name); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Wallpaper deleted"})
	}, true))

	// Public Dashboard Service Publishing & Per-Service Presets (Zero Admin Insights)
	mux.HandleFunc("/ctrl/api/public/catalog", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cat, err := pubCatalog.GetCatalog()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, cat)
	}, false))

	mux.HandleFunc("/ctrl/api/public/publish", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			PublicServicePreset
			UsePreset bool `json:"use_preset"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid JSON body"})
			return
		}
		cat, saved, err := pubCatalog.Publish(req.PublicServicePreset, req.UsePreset)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("Added %s to Public Panel (%s) — admin insights excluded", saved.Name, saved.PublicGroup),
			"preset":  saved,
			"catalog": cat,
		})
	}, true))

	mux.HandleFunc("/ctrl/api/public/preset", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			PublicServicePreset
			AlsoUpdateLive bool `json:"also_update_live"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid JSON body"})
			return
		}
		cat, saved, err := pubCatalog.SavePreset(req.PublicServicePreset, req.AlsoUpdateLive)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("Saved public preset for %s", saved.Name),
			"preset":  saved,
			"catalog": cat,
		})
	}, true))

	mux.HandleFunc("/ctrl/api/public/remove", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid JSON body"})
			return
		}
		cat, removed, err := pubCatalog.Remove(req.Name)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		msg := fmt.Sprintf("Removed %s from Public Panel (preset kept)", strings.TrimSpace(req.Name))
		if !removed {
			msg = fmt.Sprintf("%s was not on Public Panel", strings.TrimSpace(req.Name))
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"removed": removed,
			"message": msg,
			"catalog": cat,
		})
	}, true))

	// Auth & YubiKey 2FA management
	mux.HandleFunc("/ctrl/api/auth/status", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		secret, uri, enabled := authMgr.TOTPSetupInfo()
		qrPNG, _ := qrcode.Encode(uri, qrcode.Medium, 200)
		qrDataURI := ""
		if len(qrPNG) > 0 {
			qrDataURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG)
		}
		_, initPassExists := os.Stat(initPassPath)
		writeJSON(w, 200, map[string]any{
			"totp_enabled":          enabled,
			"totp_secret":           secret,
			"totp_uri":              uri,
			"totp_qr":               qrDataURI,
			"using_initial_pass":    initPassExists == nil,
			"immich_key_configured": appCfg.Get("IMMICH_API_KEY") != "",
		})
	}, false))

	mux.HandleFunc("/ctrl/api/auth/totp", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Action string `json:"action"` // enable, disable, rotate
			Code   string `json:"code"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		switch req.Action {
		case "enable":
			if err := authMgr.SetTOTPEnabled(true, req.Code); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "message": "YubiKey 2FA enabled for login"})
		case "disable":
			if err := authMgr.SetTOTPEnabled(false, ""); err != nil {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "message": "YubiKey 2FA disabled (password-only login)"})
		case "rotate":
			secret, uri, err := authMgr.RotateTOTPSecret()
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
				return
			}
			qrPNG, _ := qrcode.Encode(uri, qrcode.Medium, 200)
			writeJSON(w, 200, map[string]any{
				"ok":          true,
				"message":     "New YubiKey TOTP secret generated (scan and verify to enable)",
				"totp_secret": secret,
				"totp_qr":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG),
			})
		default:
			writeJSON(w, 400, map[string]string{"error": "unknown totp action"})
		}
	}, true))

	mux.HandleFunc("/ctrl/api/auth/password", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Current string `json:"current"`
			New     string `json:"new"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		if err := authMgr.ChangePassword(req.Current, req.New); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		// Refresh session cookie for current browser so user stays signed in while old sessions invalidate
		authMgr.SetSessionCookie(w, r)
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Password changed (other sessions signed out)"})
	}, true))

	// Containers list & actions (4.1)
	mux.HandleFunc("/ctrl/api/containers", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		list, err := dockerClient.ListContainers(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"containers": list})
	}, false))

	mux.HandleFunc("/ctrl/api/containers/", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/ctrl/api/containers/")
		parts := strings.Split(rest, "/")
		if len(parts) != 2 {
			writeJSON(w, 400, map[string]string{"error": "expected /ctrl/api/containers/{name}/{start|stop|restart}"})
			return
		}
		name, action := parts[0], parts[1]
		if err := dockerClient.ContainerAction(r.Context(), name, action); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": fmt.Sprintf("Container %s: %s complete", name, action)})
	}, true))

	// qBittorrent (Deep Granular & Queue Priority Controls)
	mux.HandleFunc("/ctrl/api/qbit/summary", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, apps.QBitSummary(r.Context()))
	}, false))

	mux.HandleFunc("/ctrl/api/qbit/action", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req QBitActionReq
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		msg, err := apps.QBitAction(r.Context(), req)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
	}, true))

	// Jellyseerr (Deep Request Editor, Profiles/Root Folders & Approval)
	mux.HandleFunc("/ctrl/api/seerr/pending", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		items, err := apps.SeerrPending(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"requests": items})
	}, false))

	mux.HandleFunc("/ctrl/api/seerr/requests", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		filter := r.URL.Query().Get("filter")
		take, _ := strconv.Atoi(r.URL.Query().Get("take"))
		ov, err := apps.SeerrRequests(r.Context(), filter, take)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, ov)
	}, false))

	mux.HandleFunc("/ctrl/api/seerr/edit", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req SeerrEditReq
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		msg, err := apps.SeerrEdit(r.Context(), req)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
	}, true))

	mux.HandleFunc("/ctrl/api/seerr/respond", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     int    `json:"id"`
			Action string `json:"action"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		if err := apps.SeerrRespond(r.Context(), req.ID, req.Action); err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		verb := req.Action + "d"
		if req.Action == "retry" {
			verb = "retried"
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": fmt.Sprintf("Request #%d %s", req.ID, verb)})
	}, true))

	// Jellyfin sessions, scheduled tasks & stop stream + direct app actions
	mux.HandleFunc("/ctrl/api/apps/jellyfin/sessions", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		sessions, err := apps.JellyfinSessions(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"sessions": sessions})
	}, false))

	mux.HandleFunc("/ctrl/api/apps/jellyfin/tasks", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		tasks, err := apps.JellyfinTasks(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"tasks": tasks})
	}, false))

	mux.HandleFunc("/ctrl/api/apps/jellyfin/tasks/action", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			TaskID string `json:"task_id"`
			Action string `json:"action"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		msg, err := apps.JellyfinTaskAction(r.Context(), req.TaskID, req.Action)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
	}, true))

	mux.HandleFunc("/ctrl/api/apps/jellyfin/stop", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			SessionID string `json:"session_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		if err := apps.JellyfinStopSession(r.Context(), req.SessionID); err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": "Stopped Jellyfin stream"})
	}, true))

	mux.HandleFunc("/ctrl/api/apps/trigger", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			App    string `json:"app"`
			Action string `json:"action"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid body"})
			return
		}
		msg, err := apps.TriggerAppAction(r.Context(), req.App, req.Action)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
	}, true))

	// Host SSD fstrim ONLY (NO reboot/shutdown/sleep — OMV handles power actions!)
	mux.HandleFunc("/ctrl/api/host/fstrim", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		lines, err := RunSSDFstrim(r.Context())
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"results": lines,
			"message": strings.Join(lines, " · "),
		})
	}, true))

	// Default handler: protect & reverse-proxy Homepage Admin (127.0.0.1:3007)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !authMgr.IsAuthenticated(r) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
				return
			}
			http.Redirect(w, r, "/ctrl/login", http.StatusFound)
			return
		}
		proxy.ServeHTTP(w, r)
	})

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("casavault-control listening on %s -> %s", listenAddr, upstreamURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen failed: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
