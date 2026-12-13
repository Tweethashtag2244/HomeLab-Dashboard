package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type AppConfig struct {
	Values map[string]string
}

func LoadEnvConfig(path string) *AppConfig {
	cfg := &AppConfig{Values: make(map[string]string)}
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		cfg.Values[k] = v
	}
	return cfg
}

func (c *AppConfig) Get(key string) string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.Values[key])
}

var (
	validTorrentHash = regexp.MustCompile(`^[a-fA-F0-9]{16,64}$`)
	validTaskID      = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
)

type seerrServersEntry struct {
	at      time.Time
	servers []SeerrServiceServer
}

type seerrMetaEntry struct {
	at      time.Time
	title   string
	year    string
	seasons []int
}

type seerrOverviewEntry struct {
	at       time.Time
	overview SeerrOverview
}

type jfTasksEntry struct {
	at         time.Time
	anyRunning bool
	tasks      []JellyfinTask
}

type jfSummaryEntry struct {
	at      time.Time
	summary JellyfinCounts
}

type AppController struct {
	cfg    *AppConfig
	docker *DockerClient
	http   *http.Client

	qbitBaseURL     string
	seerrBaseURL    string
	jellyfinBaseURL string

	qbitMu   sync.Mutex
	qbitHTTP *http.Client

	cacheMu            sync.Mutex
	seerrServersCache  map[string]seerrServersEntry
	seerrMetaCache     map[string]seerrMetaEntry
	seerrOverviewCache map[string]seerrOverviewEntry
	jfTasksCache       jfTasksEntry
	jfSummaryCache     jfSummaryEntry
}

func NewAppController(cfg *AppConfig, docker *DockerClient) *AppController {
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     30 * time.Second,
	}
	return &AppController{
		cfg:             cfg,
		docker:          docker,
		http:            &http.Client{Transport: tr, Timeout: 10 * time.Second},
		qbitBaseURL:     "http://127.0.0.1:8701",
		seerrBaseURL:    "http://127.0.0.1:5055",
		jellyfinBaseURL: "http://127.0.0.1:8097",
		qbitHTTP: &http.Client{
			Jar:       jar,
			Transport: tr,
			Timeout:   10 * time.Second,
		},
		seerrServersCache:  make(map[string]seerrServersEntry),
		seerrMetaCache:     make(map[string]seerrMetaEntry),
		seerrOverviewCache: make(map[string]seerrOverviewEntry),
	}
}

func (ac *AppController) invalidateSeerrOverview() {
	ac.cacheMu.Lock()
	defer ac.cacheMu.Unlock()
	if ac.seerrOverviewCache != nil {
		clear(ac.seerrOverviewCache)
	}
}

func (ac *AppController) invalidateJellyfinCache() {
	ac.cacheMu.Lock()
	defer ac.cacheMu.Unlock()
	ac.jfTasksCache = jfTasksEntry{}
	ac.jfSummaryCache = jfSummaryEntry{}
}

// ---------- qBittorrent (Granular Control & Queue Priority) ----------

type QBitSummary struct {
	Connected          bool          `json:"connected"`
	Version            string        `json:"version,omitempty"`
	ConnStatus         string        `json:"conn_status"`
	DLSpeed            int64         `json:"dl_speed"`
	UPSpeed            int64         `json:"up_speed"`
	DLLimit            int64         `json:"dl_limit"`
	UPLimit            int64         `json:"up_limit"`
	AltSpeedMode       bool          `json:"alt_speed_mode"`
	QueueingEnabled    bool          `json:"queueing_enabled"`
	MaxActiveDownloads int           `json:"max_active_downloads"`
	MaxActiveUploads   int           `json:"max_active_uploads"`
	MaxActiveTorrents  int           `json:"max_active_torrents"`
	Categories         []string      `json:"categories"`
	ActiveCount        int           `json:"active_count"`
	DownloadingCount   int           `json:"downloading_count"`
	SeedingCount       int           `json:"seeding_count"`
	QueuedCount        int           `json:"queued_count"`
	PausedCount        int           `json:"paused_count"`
	TotalCount         int           `json:"total_count"`
	Torrents           []QBitTorrent `json:"torrents"`
	Error              string        `json:"error,omitempty"`
}

type QBitTorrent struct {
	Hash           string  `json:"hash"`
	Name           string  `json:"name"`
	State          string  `json:"state"`
	Progress       float64 `json:"progress"`
	DLSpeed        int64   `json:"dlspeed"`
	UPSpeed        int64   `json:"upspeed"`
	Size           int64   `json:"size"`
	Completed      int64   `json:"completed"`
	AmountLeft     int64   `json:"amount_left"`
	ETA            int64   `json:"eta"`
	Priority       int     `json:"priority"`
	Category       string  `json:"category"`
	Tags           string  `json:"tags"`
	Ratio          float64 `json:"ratio"`
	NumSeeds       int     `json:"num_seeds"`
	NumLeechs      int     `json:"num_leechs"`
	NumComplete    int     `json:"num_complete"`
	NumIncomplete  int     `json:"num_incomplete"`
	DLLimit        int64   `json:"dl_limit"`
	UPLimit        int64   `json:"up_limit"`
	ForceStart     bool    `json:"force_start"`
	SeqDL          bool    `json:"seq_dl"`
	FLPiecePrio    bool    `json:"f_l_piece_prio"`
	AddedOn        int64   `json:"added_on"`
	SavePath       string  `json:"save_path"`
}

type QBitActionReq struct {
	Action             string `json:"action"`
	Hash               string `json:"hash"`
	Value              *bool  `json:"value,omitempty"`
	DeleteFiles        bool   `json:"delete_files,omitempty"`
	Category           string `json:"category,omitempty"`
	DLLimit            *int64 `json:"dl_limit,omitempty"`
	UPLimit            *int64 `json:"up_limit,omitempty"`
	TargetPriority     int    `json:"target_priority,omitempty"`
	QueueingEnabled    *bool  `json:"queueing_enabled,omitempty"`
	MaxActiveDownloads *int   `json:"max_active_downloads,omitempty"`
	MaxActiveUploads   *int   `json:"max_active_uploads,omitempty"`
	MaxActiveTorrents  *int   `json:"max_active_torrents,omitempty"`
}

func (ac *AppController) qbitLoginLocked(ctx context.Context) error {
	user := ac.cfg.Get("QBIT_USER")
	pass := ac.cfg.Get("QBIT_PASS")
	if user == "" || pass == "" {
		return errors.New("QBIT_USER/QBIT_PASS not set in config.env")
	}
	form := url.Values{"username": {user}, "password": {pass}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ac.qbitBaseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", ac.qbitBaseURL)
	resp, err := ac.qbitHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if resp.StatusCode == 204 || (resp.StatusCode == 200 && strings.Contains(string(body), "Ok.")) {
		return nil
	}
	return fmt.Errorf("qBittorrent login failed (HTTP %d)", resp.StatusCode)
}

func (ac *AppController) qbitDo(ctx context.Context, method, path string, form url.Values) ([]byte, int, error) {
	ac.qbitMu.Lock()
	defer ac.qbitMu.Unlock()

	doOnce := func() ([]byte, int, error) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, ac.qbitBaseURL+path, body)
		if err != nil {
			return nil, 0, err
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("Referer", ac.qbitBaseURL)
		resp, err := ac.qbitHTTP.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		return data, resp.StatusCode, nil
	}

	data, code, err := doOnce()
	if err != nil {
		return nil, 0, err
	}
	if code == 403 {
		if err := ac.qbitLoginLocked(ctx); err != nil {
			return nil, 403, err
		}
		return doOnce()
	}
	return data, code, nil
}

func qbitIsPaused(state string) bool {
	s := strings.ToLower(state)
	return strings.Contains(s, "paused") || strings.Contains(s, "stopped")
}

func qbitIsQueued(state string) bool {
	return strings.Contains(strings.ToLower(state), "queued")
}

func qbitIsDownloading(state string) bool {
	s := strings.ToLower(state)
	return s == "downloading" || s == "forceddl" || s == "metadl" || s == "forcedmetadl" || s == "stalleddl" || s == "allocating" || s == "checkingdl"
}

func qbitIsSeeding(state string) bool {
	s := strings.ToLower(state)
	return s == "uploading" || s == "forcedup" || s == "stalledup" || s == "checkingup"
}

func (ac *AppController) QBitSummary(ctx context.Context) QBitSummary {
	sum := QBitSummary{Categories: []string{}, Torrents: []QBitTorrent{}}
	tData, code, err := ac.qbitDo(ctx, http.MethodGet, "/api/v2/transfer/info", nil)
	if err != nil || code != 200 {
		if err != nil {
			sum.Error = err.Error()
		} else {
			sum.Error = fmt.Sprintf("qBittorrent HTTP %d", code)
		}
		return sum
	}
	var ti struct {
		DLInfoSpeed      int64  `json:"dl_info_speed"`
		UPInfoSpeed      int64  `json:"up_info_speed"`
		DLRateLimit      int64  `json:"dl_rate_limit"`
		UPRateLimit      int64  `json:"up_rate_limit"`
		ConnectionStatus string `json:"connection_status"`
	}
	_ = json.Unmarshal(tData, &ti)
	sum.Connected = true
	sum.ConnStatus = ti.ConnectionStatus
	sum.DLSpeed = ti.DLInfoSpeed
	sum.UPSpeed = ti.UPInfoSpeed
	sum.DLLimit = ti.DLRateLimit
	sum.UPLimit = ti.UPRateLimit

	if verData, vc, verr := ac.qbitDo(ctx, http.MethodGet, "/api/v2/app/version", nil); verr == nil && vc == 200 {
		sum.Version = strings.TrimSpace(string(verData))
	}
	if altData, code2, err2 := ac.qbitDo(ctx, http.MethodGet, "/api/v2/transfer/speedLimitsMode", nil); err2 == nil && code2 == 200 {
		sum.AltSpeedMode = strings.TrimSpace(string(altData)) == "1"
	}
	if prefData, pc, perr := ac.qbitDo(ctx, http.MethodGet, "/api/v2/app/preferences", nil); perr == nil && pc == 200 {
		var prefs struct {
			QueueingEnabled    bool  `json:"queueing_enabled"`
			MaxActiveDownloads int   `json:"max_active_downloads"`
			MaxActiveUploads   int   `json:"max_active_uploads"`
			MaxActiveTorrents  int   `json:"max_active_torrents"`
			DLLimit            int64 `json:"dl_limit"`
			UPLimit            int64 `json:"up_limit"`
		}
		if json.Unmarshal(prefData, &prefs) == nil {
			sum.QueueingEnabled = prefs.QueueingEnabled
			sum.MaxActiveDownloads = prefs.MaxActiveDownloads
			sum.MaxActiveUploads = prefs.MaxActiveUploads
			sum.MaxActiveTorrents = prefs.MaxActiveTorrents
			if sum.DLLimit == 0 && prefs.DLLimit > 0 {
				sum.DLLimit = prefs.DLLimit
			}
			if sum.UPLimit == 0 && prefs.UPLimit > 0 {
				sum.UPLimit = prefs.UPLimit
			}
		}
	}
	if catData, cc, cerr := ac.qbitDo(ctx, http.MethodGet, "/api/v2/torrents/categories", nil); cerr == nil && cc == 200 {
		var catMap map[string]any
		if json.Unmarshal(catData, &catMap) == nil {
			cats := make([]string, 0, len(catMap))
			for k := range catMap {
				cats = append(cats, k)
			}
			sort.Strings(cats)
			sum.Categories = cats
		}
	}

	listData, code3, err3 := ac.qbitDo(ctx, http.MethodGet, "/api/v2/torrents/info?sort=priority", nil)
	if err3 == nil && code3 == 200 {
		var all []QBitTorrent
		if json.Unmarshal(listData, &all) == nil {
			sum.TotalCount = len(all)
			for _, t := range all {
				if t.DLSpeed > 0 || t.UPSpeed > 0 || t.State == "downloading" || t.State == "forcedDL" || t.State == "uploading" || t.State == "forcedUP" || t.State == "metaDL" {
					sum.ActiveCount++
				}
				if qbitIsDownloading(t.State) {
					sum.DownloadingCount++
				}
				if qbitIsSeeding(t.State) {
					sum.SeedingCount++
				}
				if qbitIsQueued(t.State) {
					sum.QueuedCount++
				}
				if qbitIsPaused(t.State) {
					sum.PausedCount++
				}
			}
			// Sort: priority > 0 in ascending queue order (#1, #2, #3...), then active speed, then newest
			sort.SliceStable(all, func(i, j int) bool {
				pi, pj := all[i].Priority, all[j].Priority
				if (pi > 0) != (pj > 0) {
					return pi > 0
				}
				if pi > 0 && pj > 0 && pi != pj {
					return pi < pj
				}
				si := all[i].DLSpeed + all[i].UPSpeed
				sj := all[j].DLSpeed + all[j].UPSpeed
				if si != sj {
					return si > sj
				}
				return all[i].AddedOn > all[j].AddedOn
			})
			if len(all) > 200 {
				all = all[:200]
			}
			sum.Torrents = all
		}
	}
	return sum
}

func (ac *AppController) QBitAction(ctx context.Context, req QBitActionReq) (string, error) {
	action := strings.TrimSpace(req.Action)
	hash := strings.TrimSpace(req.Hash)

	requireHash := func() error {
		if !validTorrentHash.MatchString(hash) {
			return errors.New("invalid or missing torrent hash")
		}
		return nil
	}

	postSimple := func(ep string, form url.Values) error {
		_, code, err := ac.qbitDo(ctx, http.MethodPost, ep, form)
		if err != nil {
			return err
		}
		if code < 200 || code >= 300 {
			return fmt.Errorf("qBittorrent %s HTTP %d", action, code)
		}
		return nil
	}

	switch action {
	case "toggle-alt":
		return "Toggled qBittorrent alternative speed limits", postSimple("/api/v2/transfer/toggleSpeedLimitsMode", url.Values{})

	case "set-global-limits":
		if req.DLLimit != nil {
			v := *req.DLLimit
			if v < 0 {
				v = 0
			}
			if err := postSimple("/api/v2/transfer/setDownloadLimit", url.Values{"limit": {strconv.FormatInt(v, 10)}}); err != nil {
				return "", err
			}
		}
		if req.UPLimit != nil {
			v := *req.UPLimit
			if v < 0 {
				v = 0
			}
			if err := postSimple("/api/v2/transfer/setUploadLimit", url.Values{"limit": {strconv.FormatInt(v, 10)}}); err != nil {
				return "", err
			}
		}
		return "Updated qBittorrent global speed limits", nil

	case "set-queue-prefs":
		prefs := map[string]any{}
		if req.QueueingEnabled != nil {
			prefs["queueing_enabled"] = *req.QueueingEnabled
		}
		clampQ := func(v int) int {
			if v < -1 {
				return -1
			}
			if v > 500 {
				return 500
			}
			return v
		}
		if req.MaxActiveDownloads != nil {
			prefs["max_active_downloads"] = clampQ(*req.MaxActiveDownloads)
		}
		if req.MaxActiveUploads != nil {
			prefs["max_active_uploads"] = clampQ(*req.MaxActiveUploads)
		}
		if req.MaxActiveTorrents != nil {
			prefs["max_active_torrents"] = clampQ(*req.MaxActiveTorrents)
		}
		if len(prefs) == 0 {
			return "", errors.New("no queue preferences provided")
		}
		jb, _ := json.Marshal(prefs)
		return "Updated qBittorrent queue preferences", postSimple("/api/v2/app/setPreferences", url.Values{"json": {string(jb)}})

	case "pause-all":
		hash = "all"
		action = "pause"
	case "resume-all":
		hash = "all"
		action = "resume"
	case "pause", "resume":
		if err := requireHash(); err != nil {
			return "", err
		}

	case "top-prio":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Moved torrent to top of queue (#1)", postSimple("/api/v2/torrents/topPrio", url.Values{"hashes": {hash}})

	case "up-prio":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Moved torrent up in queue", postSimple("/api/v2/torrents/increasePrio", url.Values{"hashes": {hash}})

	case "down-prio":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Moved torrent down in queue", postSimple("/api/v2/torrents/decreasePrio", url.Values{"hashes": {hash}})

	case "bottom-prio":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Moved torrent to bottom of queue", postSimple("/api/v2/torrents/bottomPrio", url.Values{"hashes": {hash}})

	case "set-prio":
		if err := requireHash(); err != nil {
			return "", err
		}
		target := req.TargetPriority
		if target < 1 || target > 200 {
			return "", errors.New("target queue priority must be between 1 and 200")
		}
		if target == 1 {
			return "Moved torrent to queue #1", postSimple("/api/v2/torrents/topPrio", url.Values{"hashes": {hash}})
		}
		data, code, err := ac.qbitDo(ctx, http.MethodGet, "/api/v2/torrents/info?hashes="+url.QueryEscape(hash), nil)
		if err != nil || code != 200 {
			return "", fmt.Errorf("could not read current torrent priority (HTTP %d)", code)
		}
		var list []QBitTorrent
		if json.Unmarshal(data, &list) != nil || len(list) == 0 {
			return "", errors.New("torrent not found")
		}
		cur := list[0].Priority
		if cur <= 0 {
			return "", errors.New("torrent is not in the download queue (seeding or force-started)")
		}
		if cur == target {
			return fmt.Sprintf("Torrent is already at queue #%d", target), nil
		}
		form := url.Values{"hashes": {hash}}
		if cur > target {
			stepsUp := cur - target
			// Faster path: jump to #1 then step down if target is closer to top
			if target < stepsUp {
				if err := postSimple("/api/v2/torrents/topPrio", form); err != nil {
					return "", err
				}
				for i := 1; i < target; i++ {
					if err := postSimple("/api/v2/torrents/decreasePrio", form); err != nil {
						return "", err
					}
				}
			} else {
				for i := 0; i < stepsUp; i++ {
					if err := postSimple("/api/v2/torrents/increasePrio", form); err != nil {
						return "", err
					}
				}
			}
		} else {
			stepsDown := target - cur
			for i := 0; i < stepsDown; i++ {
				if err := postSimple("/api/v2/torrents/decreasePrio", form); err != nil {
					return "", err
				}
			}
		}
		return fmt.Sprintf("Moved torrent from #%d to queue #%d", cur, target), nil

	case "force-start":
		if err := requireHash(); err != nil {
			return "", err
		}
		val := true
		if req.Value != nil {
			val = *req.Value
		}
		vStr := "false"
		if val {
			vStr = "true"
		}
		msg := "Force Start disabled"
		if val {
			msg = "Force Start enabled (bypasses queue)"
		}
		return msg, postSimple("/api/v2/torrents/setForceStart", url.Values{"hashes": {hash}, "value": {vStr}})

	case "toggle-seq":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Toggled sequential download", postSimple("/api/v2/torrents/toggleSequentialDownload", url.Values{"hashes": {hash}})

	case "toggle-flp":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Toggled first/last piece priority", postSimple("/api/v2/torrents/toggleFirstLastPiecePrio", url.Values{"hashes": {hash}})

	case "recheck":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Torrent recheck queued", postSimple("/api/v2/torrents/recheck", url.Values{"hashes": {hash}})

	case "reannounce":
		if err := requireHash(); err != nil {
			return "", err
		}
		return "Tracker reannounce sent", postSimple("/api/v2/torrents/reannounce", url.Values{"hashes": {hash}})

	case "set-category":
		if err := requireHash(); err != nil {
			return "", err
		}
		cat := strings.TrimSpace(req.Category)
		label := cat
		if label == "" {
			label = "(none)"
		}
		return "Category set to " + label, postSimple("/api/v2/torrents/setCategory", url.Values{"hashes": {hash}, "category": {cat}})

	case "set-limits":
		if err := requireHash(); err != nil {
			return "", err
		}
		if req.DLLimit != nil {
			v := *req.DLLimit
			if v < 0 {
				v = 0
			}
			if err := postSimple("/api/v2/torrents/setDownloadLimit", url.Values{"hashes": {hash}, "limit": {strconv.FormatInt(v, 10)}}); err != nil {
				return "", err
			}
		}
		if req.UPLimit != nil {
			v := *req.UPLimit
			if v < 0 {
				v = 0
			}
			if err := postSimple("/api/v2/torrents/setUploadLimit", url.Values{"hashes": {hash}, "limit": {strconv.FormatInt(v, 10)}}); err != nil {
				return "", err
			}
		}
		return "Updated per-torrent speed limits", nil

	case "delete":
		if err := requireHash(); err != nil {
			return "", err
		}
		delStr := "false"
		msg := "Torrent removed from qBittorrent (files kept)"
		if req.DeleteFiles {
			delStr = "true"
			msg = "Torrent and downloaded files deleted"
		}
		return msg, postSimple("/api/v2/torrents/delete", url.Values{"hashes": {hash}, "deleteFiles": {delStr}})

	default:
		return "", errors.New("unknown qBittorrent action: " + action)
	}

	// qBittorrent v5 uses /torrents/stop & /torrents/start; v4 uses /torrents/pause & /torrents/resume
	v5Path := "/api/v2/torrents/stop"
	v4Path := "/api/v2/torrents/pause"
	msg := "Torrent paused"
	if action == "resume" {
		v5Path = "/api/v2/torrents/start"
		v4Path = "/api/v2/torrents/resume"
		msg = "Torrent resumed"
	}
	if hash == "all" {
		if action == "resume" {
			msg = "All torrents resumed"
		} else {
			msg = "All torrents paused"
		}
	}
	form := url.Values{"hashes": {hash}}
	_, code, err := ac.qbitDo(ctx, http.MethodPost, v5Path, form)
	if err == nil && code >= 200 && code < 300 {
		return msg, nil
	}
	_, code2, err2 := ac.qbitDo(ctx, http.MethodPost, v4Path, form)
	if err2 != nil {
		return "", err2
	}
	if code2 < 200 || code2 >= 300 {
		return "", fmt.Errorf("qBittorrent %s HTTP %d", action, code2)
	}
	return msg, nil
}

// ---------- Jellyseerr (Deep Request Editor & Approval) ----------

type SeerrNamedID struct {
	ID    int    `json:"id"`
	Name  string `json:"name,omitempty"`
	Label string `json:"label,omitempty"`
}

type SeerrServiceServer struct {
	ID                   int            `json:"id"`
	Name                 string         `json:"name"`
	Is4K                 bool           `json:"is4k"`
	IsDefault            bool           `json:"is_default"`
	ActiveProfileID      int            `json:"active_profile_id"`
	ActiveDirectory      string         `json:"active_directory"`
	ActiveAnimeProfileID *int           `json:"active_anime_profile_id,omitempty"`
	ActiveAnimeDirectory string         `json:"active_anime_directory,omitempty"`
	Profiles             []SeerrNamedID `json:"profiles"`
	RootFolders          []string       `json:"root_folders"`
	Tags                 []SeerrNamedID `json:"tags"`
	LanguageProfiles     []SeerrNamedID `json:"language_profiles,omitempty"`
}

type SeerrCounts struct {
	Pending    int `json:"pending"`
	Approved   int `json:"approved"`
	Processing int `json:"processing"`
	Available  int `json:"available"`
	Declined   int `json:"declined"`
	Total      int `json:"total"`
}

type SeerrRequestItem struct {
	ID                int    `json:"id"`
	Type              string `json:"type"`
	TmdbID            int    `json:"tmdb_id"`
	Title             string `json:"title"`
	Year              string `json:"year"`
	RequestedBy       string `json:"requested_by"`
	CreatedAt         string `json:"created_at"`
	Status            int    `json:"status"`
	MediaStatus       int    `json:"media_status"`
	Is4K              bool   `json:"is4k"`
	ServerID          *int   `json:"server_id"`
	ProfileID         *int   `json:"profile_id"`
	RootFolder        string `json:"root_folder"`
	LanguageProfileID *int   `json:"language_profile_id,omitempty"`
	Tags              []int  `json:"tags"`
	Seasons           []int  `json:"seasons"`
	AllSeasons        []int  `json:"all_seasons,omitempty"`
}

type SeerrOverview struct {
	Filter        string               `json:"filter"`
	Counts        SeerrCounts          `json:"counts"`
	Requests      []SeerrRequestItem   `json:"requests"`
	RadarrServers []SeerrServiceServer `json:"radarr_servers"`
	SonarrServers []SeerrServiceServer `json:"sonarr_servers"`
}

type SeerrEditReq struct {
	ID                int    `json:"id"`
	MediaType         string `json:"media_type"`
	ServerID          int    `json:"server_id"`
	ProfileID         int    `json:"profile_id"`
	RootFolder        string `json:"root_folder"`
	LanguageProfileID *int   `json:"language_profile_id,omitempty"`
	Tags              []int  `json:"tags"`
	Seasons           []int  `json:"seasons,omitempty"`
	ApproveAfter      bool   `json:"approve_after"`
}

func (ac *AppController) seerrGetJSON(ctx context.Context, key, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ac.seerrBaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", key)
	resp, err := ac.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Jellyseerr %s HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func (ac *AppController) seerrFetchServers(ctx context.Context, key, service string) []SeerrServiceServer {
	ac.cacheMu.Lock()
	if ac.seerrServersCache != nil {
		if ent, ok := ac.seerrServersCache[service]; ok && time.Since(ent.at) < 5*time.Minute {
			cp := make([]SeerrServiceServer, len(ent.servers))
			copy(cp, ent.servers)
			ac.cacheMu.Unlock()
			return cp
		}
	}
	ac.cacheMu.Unlock()

	var list []struct {
		ID                   int    `json:"id"`
		Name                 string `json:"name"`
		Is4K                 bool   `json:"is4k"`
		IsDefault            bool   `json:"isDefault"`
		ActiveProfileID      int    `json:"activeProfileId"`
		ActiveDirectory      string `json:"activeDirectory"`
		ActiveAnimeProfileID *int   `json:"activeAnimeProfileId"`
		ActiveAnimeDirectory string `json:"activeAnimeDirectory"`
	}
	if err := ac.seerrGetJSON(ctx, key, "/api/v1/service/"+service, &list); err != nil {
		return []SeerrServiceServer{}
	}
	out := make([]SeerrServiceServer, 0, len(list))
	for _, s := range list {
		srv := SeerrServiceServer{
			ID:                   s.ID,
			Name:                 s.Name,
			Is4K:                 s.Is4K,
			IsDefault:            s.IsDefault,
			ActiveProfileID:      s.ActiveProfileID,
			ActiveDirectory:      s.ActiveDirectory,
			ActiveAnimeProfileID: s.ActiveAnimeProfileID,
			ActiveAnimeDirectory: s.ActiveAnimeDirectory,
			Profiles:             []SeerrNamedID{},
			RootFolders:          []string{},
			Tags:                 []SeerrNamedID{},
		}
		var det struct {
			Profiles []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"profiles"`
			RootFolders []struct {
				Path string `json:"path"`
			} `json:"rootFolders"`
			Tags []struct {
				ID    int    `json:"id"`
				Label string `json:"label"`
			} `json:"tags"`
			LanguageProfiles []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"languageProfiles"`
		}
		if err := ac.seerrGetJSON(ctx, key, fmt.Sprintf("/api/v1/service/%s/%d", service, s.ID), &det); err == nil {
			for _, p := range det.Profiles {
				srv.Profiles = append(srv.Profiles, SeerrNamedID{ID: p.ID, Name: p.Name})
			}
			for _, rf := range det.RootFolders {
				if strings.TrimSpace(rf.Path) != "" {
					srv.RootFolders = append(srv.RootFolders, rf.Path)
				}
			}
			for _, tg := range det.Tags {
				srv.Tags = append(srv.Tags, SeerrNamedID{ID: tg.ID, Label: tg.Label, Name: tg.Label})
			}
			for _, lp := range det.LanguageProfiles {
				srv.LanguageProfiles = append(srv.LanguageProfiles, SeerrNamedID{ID: lp.ID, Name: lp.Name})
			}
		}
		out = append(out, srv)
	}
	ac.cacheMu.Lock()
	if ac.seerrServersCache == nil {
		ac.seerrServersCache = make(map[string]seerrServersEntry)
	}
	cp := make([]SeerrServiceServer, len(out))
	copy(cp, out)
	ac.seerrServersCache[service] = seerrServersEntry{at: time.Now(), servers: cp}
	ac.cacheMu.Unlock()
	return out
}

func (ac *AppController) SeerrRequests(ctx context.Context, filter string, take int) (SeerrOverview, error) {
	key := ac.cfg.Get("JELLYSEERR_API_KEY")
	if key == "" {
		return SeerrOverview{}, errors.New("JELLYSEERR_API_KEY not configured")
	}
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "pending", "approved", "processing", "available", "failed", "unavailable", "all":
		filter = strings.ToLower(strings.TrimSpace(filter))
	default:
		filter = "pending"
	}
	if take <= 0 {
		take = 25
	}
	if take > 50 {
		take = 50
	}

	ovCacheKey := fmt.Sprintf("%s:%d", filter, take)
	ac.cacheMu.Lock()
	if ac.seerrOverviewCache != nil {
		if ent, ok := ac.seerrOverviewCache[ovCacheKey]; ok && time.Since(ent.at) < 10*time.Second {
			cached := ent.overview
			ac.cacheMu.Unlock()
			return cached, nil
		}
	}
	ac.cacheMu.Unlock()

	ov := SeerrOverview{
		Filter:        filter,
		Requests:      []SeerrRequestItem{},
		RadarrServers: ac.seerrFetchServers(ctx, key, "radarr"),
		SonarrServers: ac.seerrFetchServers(ctx, key, "sonarr"),
	}

	var cnt struct {
		Pending    int `json:"pending"`
		Approved   int `json:"approved"`
		Processing int `json:"processing"`
		Available  int `json:"available"`
		Declined   int `json:"declined"`
		Total      int `json:"total"`
	}
	if ac.seerrGetJSON(ctx, key, "/api/v1/request/count", &cnt) == nil {
		ov.Counts = SeerrCounts{
			Pending:    cnt.Pending,
			Approved:   cnt.Approved,
			Processing: cnt.Processing,
			Available:  cnt.Available,
			Declined:   cnt.Declined,
			Total:      cnt.Total,
		}
	}

	var parsed struct {
		Results []struct {
			ID                int    `json:"id"`
			Status            int    `json:"status"`
			Type              string `json:"type"`
			Is4K              bool   `json:"is4k"`
			ServerID          *int   `json:"serverId"`
			ProfileID         *int   `json:"profileId"`
			RootFolder        string `json:"rootFolder"`
			LanguageProfileID *int   `json:"languageProfileId"`
			Tags              []int  `json:"tags"`
			CreatedAt         string `json:"createdAt"`
			Seasons           []struct {
				SeasonNumber int `json:"seasonNumber"`
			} `json:"seasons"`
			Media struct {
				TmdbID int    `json:"tmdbId"`
				Type   string `json:"mediaType"`
				Status int    `json:"status"`
			} `json:"media"`
			RequestedBy struct {
				DisplayName string `json:"displayName"`
				Username    string `json:"username"`
			} `json:"requestedBy"`
		} `json:"results"`
	}
	ep := fmt.Sprintf("/api/v1/request?take=%d&filter=%s&sort=added", take, url.QueryEscape(filter))
	if err := ac.seerrGetJSON(ctx, key, ep, &parsed); err != nil {
		return SeerrOverview{}, err
	}

	type tmdbMeta struct {
		title   string
		year    string
		seasons []int
	}
	metaCache := map[string]tmdbMeta{}

	for _, r := range parsed.Results {
		mType := r.Type
		if mType == "" {
			mType = r.Media.Type
		}
		cacheKey := fmt.Sprintf("%s:%d", mType, r.Media.TmdbID)
		meta, ok := metaCache[cacheKey]
		if !ok {
			t, y, allS := ac.seerrLookupMeta(ctx, key, mType, r.Media.TmdbID)
			meta = tmdbMeta{title: t, year: y, seasons: allS}
			metaCache[cacheKey] = meta
		}
		who := r.RequestedBy.DisplayName
		if who == "" {
			who = r.RequestedBy.Username
		}
		reqSeasons := make([]int, 0, len(r.Seasons))
		for _, s := range r.Seasons {
			reqSeasons = append(reqSeasons, s.SeasonNumber)
		}
		sort.Ints(reqSeasons)
		tags := r.Tags
		if tags == nil {
			tags = []int{}
		}
		ov.Requests = append(ov.Requests, SeerrRequestItem{
			ID:                r.ID,
			Type:              mType,
			TmdbID:            r.Media.TmdbID,
			Title:             meta.title,
			Year:              meta.year,
			RequestedBy:       who,
			CreatedAt:         r.CreatedAt,
			Status:            r.Status,
			MediaStatus:       r.Media.Status,
			Is4K:              r.Is4K,
			ServerID:          r.ServerID,
			ProfileID:         r.ProfileID,
			RootFolder:        r.RootFolder,
			LanguageProfileID: r.LanguageProfileID,
			Tags:              tags,
			Seasons:           reqSeasons,
			AllSeasons:        meta.seasons,
		})
	}
	ac.cacheMu.Lock()
	if ac.seerrOverviewCache == nil {
		ac.seerrOverviewCache = make(map[string]seerrOverviewEntry)
	}
	ac.seerrOverviewCache[ovCacheKey] = seerrOverviewEntry{at: time.Now(), overview: ov}
	ac.cacheMu.Unlock()
	return ov, nil
}

func (ac *AppController) SeerrPending(ctx context.Context) ([]SeerrRequestItem, error) {
	ov, err := ac.SeerrRequests(ctx, "pending", 25)
	if err != nil {
		return nil, err
	}
	return ov.Requests, nil
}

func (ac *AppController) seerrLookupMeta(ctx context.Context, key, mType string, tmdbID int) (string, string, []int) {
	if tmdbID <= 0 {
		return "Unknown Title", "", nil
	}
	metaKey := fmt.Sprintf("%s:%d", mType, tmdbID)
	ac.cacheMu.Lock()
	if ac.seerrMetaCache != nil {
		if ent, ok := ac.seerrMetaCache[metaKey]; ok && time.Since(ent.at) < 30*time.Minute {
			ac.cacheMu.Unlock()
			return ent.title, ent.year, ent.seasons
		}
	}
	ac.cacheMu.Unlock()

	ep := "movie"
	if mType == "tv" {
		ep = "tv"
	}
	var m struct {
		Title        string `json:"title"`
		Name         string `json:"name"`
		ReleaseDate  string `json:"releaseDate"`
		FirstAirDate string `json:"firstAirDate"`
		Seasons      []struct {
			SeasonNumber int `json:"seasonNumber"`
		} `json:"seasons"`
	}
	if err := ac.seerrGetJSON(ctx, key, fmt.Sprintf("/api/v1/%s/%d", ep, tmdbID), &m); err != nil {
		return fmt.Sprintf("TMDB #%d", tmdbID), "", nil
	}
	title := m.Title
	if title == "" {
		title = m.Name
	}
	if title == "" {
		title = fmt.Sprintf("TMDB #%d", tmdbID)
	}
	date := m.ReleaseDate
	if date == "" {
		date = m.FirstAirDate
	}
	year := ""
	if len(date) >= 4 {
		year = date[:4]
	}
	var allSeasons []int
	if mType == "tv" && len(m.Seasons) > 0 {
		for _, s := range m.Seasons {
			if s.SeasonNumber > 0 {
				allSeasons = append(allSeasons, s.SeasonNumber)
			}
		}
		sort.Ints(allSeasons)
	}
	ac.cacheMu.Lock()
	if ac.seerrMetaCache == nil || len(ac.seerrMetaCache) > 500 {
		ac.seerrMetaCache = make(map[string]seerrMetaEntry)
	}
	ac.seerrMetaCache[metaKey] = seerrMetaEntry{at: time.Now(), title: title, year: year, seasons: allSeasons}
	ac.cacheMu.Unlock()
	return title, year, allSeasons
}

func (ac *AppController) SeerrEdit(ctx context.Context, in SeerrEditReq) (string, error) {
	key := ac.cfg.Get("JELLYSEERR_API_KEY")
	if key == "" {
		return "", errors.New("JELLYSEERR_API_KEY not configured")
	}
	if in.ID <= 0 {
		return "", errors.New("invalid request id")
	}
	mType := strings.ToLower(strings.TrimSpace(in.MediaType))
	if mType != "movie" && mType != "tv" {
		return "", errors.New("media_type must be movie or tv")
	}
	rootFolder := strings.TrimSpace(in.RootFolder)
	if rootFolder == "" {
		return "", errors.New("root folder is required")
	}
	if in.ProfileID <= 0 {
		return "", errors.New("quality profile is required")
	}
	tags := in.Tags
	if tags == nil {
		tags = []int{}
	}

	payload := map[string]any{
		"mediaType":  mType,
		"serverId":   in.ServerID,
		"profileId":  in.ProfileID,
		"rootFolder": rootFolder,
		"tags":       tags,
	}
	if mType == "tv" {
		if len(in.Seasons) == 0 {
			return "", errors.New("at least one season must be selected for TV requests")
		}
		payload["seasons"] = in.Seasons
		if in.LanguageProfileID != nil && *in.LanguageProfileID > 0 {
			payload["languageProfileId"] = *in.LanguageProfileID
		}
	}

	jb, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("%s/api/v1/request/%d", ac.seerrBaseURL, in.ID), bytes.NewReader(jb))
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ac.http.Do(req)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Jellyseerr edit HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	ac.invalidateSeerrOverview()

	if in.ApproveAfter {
		if err := ac.SeerrRespond(ctx, in.ID, "approve"); err != nil {
			return "", fmt.Errorf("saved edits, but approve failed: %w", err)
		}
		return fmt.Sprintf("Request #%d updated (%s) & approved", in.ID, rootFolder), nil
	}
	return fmt.Sprintf("Request #%d updated (%s)", in.ID, rootFolder), nil
}

func (ac *AppController) SeerrRespond(ctx context.Context, id int, action string) error {
	if id <= 0 {
		return errors.New("invalid request id")
	}
	key := ac.cfg.Get("JELLYSEERR_API_KEY")
	if key == "" {
		return errors.New("JELLYSEERR_API_KEY not configured")
	}
	var method, endpoint string
	switch action {
	case "approve", "decline", "retry":
		method = http.MethodPost
		endpoint = fmt.Sprintf("%s/api/v1/request/%d/%s", ac.seerrBaseURL, id, action)
	case "delete":
		method = http.MethodDelete
		endpoint = fmt.Sprintf("%s/api/v1/request/%d", ac.seerrBaseURL, id)
	default:
		return errors.New("invalid Jellyseerr action (use approve, decline, retry, or delete)")
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", key)
	resp, err := ac.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("Jellyseerr %s HTTP %d: %s", action, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	ac.invalidateSeerrOverview()
	return nil
}

// ---------- Jellyfin (Sessions, Summary & Scheduled Tasks) ----------

type JellyfinSession struct {
	ID         string `json:"id"`
	User       string `json:"user"`
	Client     string `json:"client"`
	Device     string `json:"device"`
	Title      string `json:"title"`
	PlayMethod string `json:"play_method"`
	IsPaused   bool   `json:"is_paused"`
}

type JellyfinTask struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Key             string   `json:"key"`
	Category        string   `json:"category"`
	Description     string   `json:"description"`
	State           string   `json:"state"` // Idle, Running, Cancelling
	Progress        *float64 `json:"progress,omitempty"`
	LastStatus      string   `json:"last_status,omitempty"`
	LastStart       string   `json:"last_start,omitempty"`
	LastEnd         string   `json:"last_end,omitempty"`
	LastDurationSec float64  `json:"last_duration_sec,omitempty"`
}

func (ac *AppController) JellyfinTasks(ctx context.Context) ([]JellyfinTask, error) {
	key := ac.cfg.Get("JELLYFIN_API_KEY")
	if key == "" {
		return nil, errors.New("JELLYFIN_API_KEY not configured")
	}
	ac.cacheMu.Lock()
	if !ac.jfTasksCache.at.IsZero() {
		ttl := 5 * time.Second
		if ac.jfTasksCache.anyRunning {
			ttl = 1500 * time.Millisecond
		}
		if time.Since(ac.jfTasksCache.at) < ttl {
			cp := make([]JellyfinTask, len(ac.jfTasksCache.tasks))
			copy(cp, ac.jfTasksCache.tasks)
			ac.cacheMu.Unlock()
			return cp, nil
		}
	}
	ac.cacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ac.jellyfinBaseURL+"/ScheduledTasks?isHidden=false", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", key))
	resp, err := ac.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Jellyfin tasks HTTP %d", resp.StatusCode)
	}
	var raw []struct {
		ID                        string   `json:"Id"`
		Name                      string   `json:"Name"`
		Key                       string   `json:"Key"`
		Category                  string   `json:"Category"`
		Description               string   `json:"Description"`
		State                     string   `json:"State"`
		CurrentProgressPercentage *float64 `json:"CurrentProgressPercentage"`
		LastExecutionResult       *struct {
			StartTimeUtc string `json:"StartTimeUtc"`
			EndTimeUtc   string `json:"EndTimeUtc"`
			Status       string `json:"Status"`
		} `json:"LastExecutionResult"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]JellyfinTask, 0, len(raw))
	anyRunning := false
	for _, r := range raw {
		if r.State == "Running" || r.State == "Cancelling" {
			anyRunning = true
		}
		cat := strings.TrimSpace(r.Category)
		if cat == "" {
			cat = "Other"
		}
		t := JellyfinTask{
			ID:          r.ID,
			Name:        r.Name,
			Key:         r.Key,
			Category:    cat,
			Description: r.Description,
			State:       r.State,
			Progress:    r.CurrentProgressPercentage,
		}
		if r.LastExecutionResult != nil {
			t.LastStatus = r.LastExecutionResult.Status
			t.LastStart = r.LastExecutionResult.StartTimeUtc
			t.LastEnd = r.LastExecutionResult.EndTimeUtc
			if st, e1 := time.Parse(time.RFC3339Nano, r.LastExecutionResult.StartTimeUtc); e1 == nil {
				if en, e2 := time.Parse(time.RFC3339Nano, r.LastExecutionResult.EndTimeUtc); e2 == nil && !en.Before(st) {
					t.LastDurationSec = en.Sub(st).Seconds()
				}
			}
		}
		out = append(out, t)
	}
	catOrder := map[string]int{
		"Library":          1,
		"Intro Skipper":    2,
		"Maintenance":      3,
		"Trakt":            4,
		"Application":      5,
		"Moonfin":          6,
		"Startup Services": 7,
	}
	sort.SliceStable(out, func(i, j int) bool {
		// Running tasks float to top within their category; categories in clean priority order
		oi := catOrder[out[i].Category]
		if oi == 0 {
			oi = 50
		}
		oj := catOrder[out[j].Category]
		if oj == 0 {
			oj = 50
		}
		if oi != oj {
			return oi < oj
		}
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	ac.cacheMu.Lock()
	cp := make([]JellyfinTask, len(out))
	copy(cp, out)
	ac.jfTasksCache = jfTasksEntry{at: time.Now(), anyRunning: anyRunning, tasks: cp}
	ac.cacheMu.Unlock()
	return out, nil
}

func (ac *AppController) JellyfinTaskAction(ctx context.Context, taskID, action string) (string, error) {
	key := ac.cfg.Get("JELLYFIN_API_KEY")
	if key == "" {
		return "", errors.New("JELLYFIN_API_KEY not configured")
	}
	taskID = strings.TrimSpace(taskID)
	if !validTaskID.MatchString(taskID) {
		return "", errors.New("invalid Jellyfin task id")
	}
	var method, verb string
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "start", "run":
		method = http.MethodPost
		verb = "started"
	case "stop", "cancel":
		method = http.MethodDelete
		verb = "stopped"
	default:
		return "", errors.New("action must be start or stop")
	}
	req, err := http.NewRequestWithContext(ctx, method, ac.jellyfinBaseURL+"/ScheduledTasks/Running/"+url.PathEscape(taskID), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", key))
	resp, err := ac.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return "", fmt.Errorf("Jellyfin task %s HTTP %d: %s", action, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	ac.invalidateJellyfinCache()
	return "Jellyfin scheduled task " + verb, nil
}

func (ac *AppController) JellyfinSessions(ctx context.Context) ([]JellyfinSession, error) {
	key := ac.cfg.Get("JELLYFIN_API_KEY")
	if key == "" {
		return nil, errors.New("JELLYFIN_API_KEY not configured")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ac.jellyfinBaseURL+"/Sessions", nil)
	req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", key))
	resp, err := ac.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Jellyfin HTTP %d", resp.StatusCode)
	}
	var raw []struct {
		ID             string `json:"Id"`
		UserName       string `json:"UserName"`
		Client         string `json:"Client"`
		DeviceName     string `json:"DeviceName"`
		NowPlayingItem *struct {
			Name       string `json:"Name"`
			SeriesName string `json:"SeriesName"`
		} `json:"NowPlayingItem"`
		PlayState *struct {
			PlayMethod string `json:"PlayMethod"`
			IsPaused   bool   `json:"IsPaused"`
		} `json:"PlayState"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]JellyfinSession, 0)
	for _, s := range raw {
		if s.NowPlayingItem == nil {
			continue
		}
		title := s.NowPlayingItem.Name
		if s.NowPlayingItem.SeriesName != "" {
			title = s.NowPlayingItem.SeriesName + " — " + title
		}
		pm := ""
		paused := false
		if s.PlayState != nil {
			pm = s.PlayState.PlayMethod
			paused = s.PlayState.IsPaused
		}
		out = append(out, JellyfinSession{
			ID:         s.ID,
			User:       s.UserName,
			Client:     s.Client,
			Device:     s.DeviceName,
			Title:      title,
			PlayMethod: pm,
			IsPaused:   paused,
		})
	}
	return out, nil
}

type JellyfinCounts struct {
	Movies   int `json:"movies"`
	Series   int `json:"series"`
	Episodes int `json:"episodes"`
	Streams  int `json:"streams"`
}

func (ac *AppController) JellyfinSummary(ctx context.Context) (JellyfinCounts, error) {
	key := ac.cfg.Get("JELLYFIN_API_KEY")
	if key == "" {
		return JellyfinCounts{}, errors.New("JELLYFIN_API_KEY not configured")
	}
	ac.cacheMu.Lock()
	if !ac.jfSummaryCache.at.IsZero() && time.Since(ac.jfSummaryCache.at) < 15*time.Second {
		cached := ac.jfSummaryCache.summary
		ac.cacheMu.Unlock()
		return cached, nil
	}
	ac.cacheMu.Unlock()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ac.jellyfinBaseURL+"/Items/Counts", nil)
	req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", key))
	resp, err := ac.http.Do(req)
	if err != nil {
		return JellyfinCounts{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return JellyfinCounts{}, fmt.Errorf("Jellyfin counts HTTP %d", resp.StatusCode)
	}
	var raw struct {
		MovieCount   int `json:"MovieCount"`
		SeriesCount  int `json:"SeriesCount"`
		EpisodeCount int `json:"EpisodeCount"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return JellyfinCounts{}, err
	}
	sessions, _ := ac.JellyfinSessions(ctx)
	res := JellyfinCounts{
		Movies:   raw.MovieCount,
		Series:   raw.SeriesCount,
		Episodes: raw.EpisodeCount,
		Streams:  len(sessions),
	}
	ac.cacheMu.Lock()
	ac.jfSummaryCache = jfSummaryEntry{at: time.Now(), summary: res}
	ac.cacheMu.Unlock()
	return res, nil
}

func (ac *AppController) JellyfinStopSession(ctx context.Context, sessionID string) error {
	key := ac.cfg.Get("JELLYFIN_API_KEY")
	if key == "" {
		return errors.New("JELLYFIN_API_KEY not configured")
	}
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("missing session id")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/Sessions/%s/Playing/Stop", ac.jellyfinBaseURL, url.PathEscape(sessionID)), nil)
	req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", key))
	resp, err := ac.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Jellyfin stop HTTP %d", resp.StatusCode)
	}
	ac.invalidateJellyfinCache()
	return nil
}

// ---------- Direct App Triggers (4.2c) ----------

func (ac *AppController) TriggerAppAction(ctx context.Context, app, action string) (string, error) {
	switch app {
	case "jellyfin":
		if action != "scan" {
			return "", errors.New("unsupported jellyfin action")
		}
		key := ac.cfg.Get("JELLYFIN_API_KEY")
		if key == "" {
			return "", errors.New("JELLYFIN_API_KEY not configured")
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ac.jellyfinBaseURL+"/Library/Refresh", nil)
		req.Header.Set("Authorization", fmt.Sprintf("MediaBrowser Token=%q", key))
		resp, err := ac.http.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return "", fmt.Errorf("Jellyfin scan HTTP %d", resp.StatusCode)
		}
		ac.invalidateJellyfinCache()
		return "Jellyfin library scan triggered", nil

	case "sonarr":
		return ac.triggerArrCommand(ctx, "http://127.0.0.1:8989/api/v3/command", ac.cfg.Get("SONARR_API_KEY"), action, "Sonarr")
	case "radarr":
		return ac.triggerArrCommand(ctx, "http://127.0.0.1:7878/api/v3/command", ac.cfg.Get("RADARR_API_KEY"), action, "Radarr")
	case "lidarr":
		return ac.triggerArrCommand(ctx, "http://127.0.0.1:8686/api/v1/command", ac.cfg.Get("LIDARR_API_KEY"), action, "Lidarr")
	case "prowlarr":
		if action != "sync" {
			return "", errors.New("unsupported prowlarr action")
		}
		return ac.triggerArrCommand(ctx, "http://127.0.0.1:9696/api/v1/command", ac.cfg.Get("PROWLARR_API_KEY"), "ApplicationIndexerSync", "Prowlarr")

	case "bazarr":
		key := ac.cfg.Get("BAZARR_API_KEY")
		if key == "" {
			return "", errors.New("BAZARR_API_KEY not configured")
		}
		taskIDs := []string{"wanted_search_missing_subtitles_series", "wanted_search_missing_subtitles_movies"}
		if action == "series" {
			taskIDs = []string{"wanted_search_missing_subtitles_series"}
		} else if action == "movies" {
			taskIDs = []string{"wanted_search_missing_subtitles_movies"}
		}
		for _, tid := range taskIDs {
			form := url.Values{"taskid": {tid}}
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:6767/api/system/tasks", strings.NewReader(form.Encode()))
			req.Header.Set("X-API-KEY", key)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err := ac.http.Do(req)
			if err != nil {
				return "", err
			}
			resp.Body.Close()
			if resp.StatusCode >= 300 {
				return "", fmt.Errorf("Bazarr task %s HTTP %d", tid, resp.StatusCode)
			}
		}
		return "Bazarr missing subtitles search queued", nil

	case "komga":
		return ac.triggerKomgaScan(ctx)

	case "kavita":
		return ac.triggerKavitaScan(ctx)

	case "immich":
		return ac.triggerImmichJobs(ctx, action)

	case "photoprism":
		if ac.docker == nil {
			return "", errors.New("docker client unavailable")
		}
		switch action {
		case "index":
			if err := ac.docker.ExecDetached(ctx, "photoprism", []string{"photoprism", "index"}); err != nil {
				return "", err
			}
			return "PhotoPrism indexing started in background", nil
		case "purge":
			if err := ac.docker.ExecDetached(ctx, "photoprism", []string{"photoprism", "purge"}); err != nil {
				return "", err
			}
			return "PhotoPrism cache purge started in background", nil
		default:
			return "", errors.New("unsupported photoprism action")
		}

	case "gluetun":
		if action != "restart" {
			return "", errors.New("unsupported gluetun action")
		}
		if ac.docker == nil {
			return "", errors.New("docker client unavailable")
		}
		deps, err := ac.docker.ContainerActionWithDependents(ctx, "gluetun", "restart")
		if err != nil {
			return "", err
		}
		if len(deps) > 0 {
			return fmt.Sprintf("Gluetun VPN restarted (+ %d dependent containers: %s)", len(deps), strings.Join(deps, ", ")), nil
		}
		return "Gluetun VPN container restarted", nil
	}
	return "", errors.New("unknown app")
}

func (ac *AppController) triggerArrCommand(ctx context.Context, endpoint, key, action, label string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("%s API key not configured", label)
	}
	cmdName := action
	switch action {
	case "rss":
		cmdName = "RssSync"
	case "downloads":
		cmdName = "RefreshMonitoredDownloads"
	}
	body, _ := json.Marshal(map[string]string{"name": cmdName})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ac.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return "", fmt.Errorf("%s %s HTTP %d: %s", label, cmdName, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return fmt.Sprintf("%s %s queued", label, cmdName), nil
}

func (ac *AppController) triggerKomgaScan(ctx context.Context) (string, error) {
	user := ac.cfg.Get("KOMGA_USER")
	pass := ac.cfg.Get("KOMGA_PASS")
	if user == "" || pass == "" {
		return "", errors.New("KOMGA_USER/KOMGA_PASS not configured")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:25600/api/v1/libraries", nil)
	req.SetBasicAuth(user, pass)
	resp, err := ac.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("Komga libraries HTTP %d", resp.StatusCode)
	}
	var libs []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&libs); err != nil {
		return "", err
	}
	for _, l := range libs {
		r2, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:25600/api/v1/libraries/%s/scan", url.PathEscape(l.ID)), nil)
		r2.SetBasicAuth(user, pass)
		resp2, err := ac.http.Do(r2)
		if err != nil {
			return "", err
		}
		resp2.Body.Close()
	}
	return fmt.Sprintf("Komga scan triggered across %d libraries", len(libs)), nil
}

func (ac *AppController) triggerKavitaScan(ctx context.Context) (string, error) {
	apiKey := ac.cfg.Get("KAVITA_API_KEY")
	if apiKey == "" {
		return "", errors.New("KAVITA_API_KEY not configured")
	}
	authURL := fmt.Sprintf("http://127.0.0.1:5000/api/Plugin/authenticate?apiKey=%s&pluginName=CasaVault", url.QueryEscape(apiKey))
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, authURL, nil)
	resp, err := ac.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("Kavita auth HTTP %d", resp.StatusCode)
	}
	var authRes struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&authRes); err != nil || authRes.Token == "" {
		return "", errors.New("Kavita returned empty JWT")
	}
	r2, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:5000/api/Library/scan-all", nil)
	r2.Header.Set("Authorization", "Bearer "+authRes.Token)
	resp2, err := ac.http.Do(r2)
	if err != nil {
		return "", err
	}
	defer resp2.Body.Close()
	if resp2.StatusCode >= 300 {
		return "", fmt.Errorf("Kavita scan-all HTTP %d", resp2.StatusCode)
	}
	return "Kavita full library scan triggered", nil
}

func (ac *AppController) triggerImmichJobs(ctx context.Context, action string) (string, error) {
	key := ac.cfg.Get("IMMICH_API_KEY")
	if key == "" {
		return "", errors.New("IMMICH_API_KEY not yet set — add your Immich API key to /etc/casavault-home/config.env and restart casavault-control")
	}
	if action != "pause" && action != "resume" {
		return "", errors.New("immich action must be pause or resume")
	}
	queues := []string{"thumbnailGeneration", "metadataExtraction", "smartSearch", "faceDetection", "videoConversion", "backgroundTask"}
	body, _ := json.Marshal(map[string]any{"command": action, "force": false})
	okCount := 0
	for _, q := range queues {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("http://127.0.0.1:2283/api/jobs/%s", q), bytes.NewReader(body))
		req.Header.Set("x-api-key", key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := ac.http.Do(req)
		if err == nil {
			if resp.StatusCode < 300 {
				okCount++
			}
			resp.Body.Close()
		}
	}
	if okCount == 0 {
		return "", errors.New("Immich rejected job control request — check IMMICH_API_KEY permissions")
	}
	return fmt.Sprintf("Immich background jobs %sd (%d queues)", action, okCount), nil
}
