package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	sessionCookieName = "cv_session"
	sessionDuration   = 7 * 24 * time.Hour
	maxLoginAttempts  = 5
	rateLimitWindow   = 15 * time.Minute
)

type AuthState struct {
	PasswordHash string `json:"password_hash"`
	SessionKey   string `json:"session_key"`
	TOTPSecret   string `json:"totp_secret"`
	TOTPEnabled  bool   `json:"totp_enabled"`
}

type AuthManager struct {
	mu           sync.RWMutex
	path         string
	initPassPath string
	state        AuthState

	rlMu     sync.Mutex
	attempts map[string][]time.Time
}

func NewAuthManager(authPath, initPassPath string) (*AuthManager, error) {
	am := &AuthManager{
		path:         authPath,
		initPassPath: initPassPath,
		attempts:     make(map[string][]time.Time),
	}
	if err := am.loadOrInit(); err != nil {
		return nil, err
	}
	return am, nil
}

func (am *AuthManager) loadOrInit() error {
	data, err := os.ReadFile(am.path)
	if err == nil {
		var st AuthState
		if err := json.Unmarshal(data, &st); err != nil {
			return fmt.Errorf("parse %s: %w", am.path, err)
		}
		changed := false
		if st.SessionKey == "" {
			st.SessionKey = randomHex(32)
			changed = true
		}
		if st.TOTPSecret == "" {
			st.TOTPSecret = generateTOTPSecret()
			changed = true
		}
		am.state = st
		if changed {
			return am.saveLocked()
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(am.path), 0700); err != nil {
		return err
	}

	initialPass := generateReadablePassword()
	hash, err := hashPasswordArgon2id(initialPass)
	if err != nil {
		return err
	}

	am.state = AuthState{
		PasswordHash: hash,
		SessionKey:   randomHex(32),
		TOTPSecret:   generateTOTPSecret(),
		TOTPEnabled:  false,
	}
	if err := am.saveLocked(); err != nil {
		return err
	}

	if am.initPassPath != "" {
		content := fmt.Sprintf("# Initial CasaVault Admin Dashboard password (delete after changing in Admin Drawer -> Security)\n%s\n", initialPass)
		if err := os.WriteFile(am.initPassPath, []byte(content), 0600); err != nil {
			return err
		}
	}
	return nil
}

func (am *AuthManager) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(am.path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(am.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := am.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, am.path)
}

func generateReadablePassword() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	out := make([]byte, 0, 19)
	for i, b := range raw {
		if i > 0 && i%4 == 0 {
			out = append(out, '-')
		}
		out = append(out, alphabet[int(b)%len(alphabet)])
	}
	return string(out)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

func generateTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

func hashPasswordArgon2id(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const (
		timeCost = 3
		memoryKB = 64 * 1024
		threads  = 2
		keyLen   = 32
	)
	key := argon2.IDKey([]byte(password), salt, timeCost, memoryKB, threads, keyLen)
	debug.FreeOSMemory()
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		memoryKB,
		timeCost,
		threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

func verifyPasswordArgon2id(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	computed := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(expected)))
	ok := subtle.ConstantTimeCompare(computed, expected) == 1
	debug.FreeOSMemory()
	return ok
}

func VerifyTOTP(secret, code string, now time.Time) bool {
	clean := strings.TrimSpace(strings.ReplaceAll(code, " ", ""))
	if len(clean) != 6 {
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return false
	}
	step := now.Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		if generateTOTPCode(key, step+delta) == clean {
			return true
		}
	}
	return false
}

func generateTOTPCode(key []byte, counter int64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", binCode%1000000)
}

func (am *AuthManager) TOTPEnabled() bool {
	am.mu.RLock()
	defer am.mu.RUnlock()
	return am.state.TOTPEnabled
}

func (am *AuthManager) TOTPSetupInfo() (secret, uri string, enabled bool) {
	am.mu.RLock()
	defer am.mu.RUnlock()
	uri = fmt.Sprintf("otpauth://totp/CasaVault:admin?secret=%s&issuer=CasaVault&algorithm=SHA1&digits=6&period=30", am.state.TOTPSecret)
	return am.state.TOTPSecret, uri, am.state.TOTPEnabled
}

func (am *AuthManager) SetTOTPEnabled(enable bool, verifyCode string) error {
	am.mu.Lock()
	defer am.mu.Unlock()
	if enable {
		if !VerifyTOTP(am.state.TOTPSecret, verifyCode, time.Now()) {
			return errors.New("invalid 6-digit authenticator code — verify your YubiKey / authenticator clock and try again")
		}
	}
	am.state.TOTPEnabled = enable
	return am.saveLocked()
}

func (am *AuthManager) RotateTOTPSecret() (string, string, error) {
	am.mu.Lock()
	defer am.mu.Unlock()
	am.state.TOTPSecret = generateTOTPSecret()
	am.state.TOTPEnabled = false
	if err := am.saveLocked(); err != nil {
		return "", "", err
	}
	uri := fmt.Sprintf("otpauth://totp/CasaVault:admin?secret=%s&issuer=CasaVault&algorithm=SHA1&digits=6&period=30", am.state.TOTPSecret)
	return am.state.TOTPSecret, uri, nil
}

func (am *AuthManager) VerifyLogin(password, totpCode string) (bool, string) {
	am.mu.RLock()
	st := am.state
	am.mu.RUnlock()

	if !verifyPasswordArgon2id(password, st.PasswordHash) {
		return false, "Invalid password"
	}
	if st.TOTPEnabled {
		if strings.TrimSpace(totpCode) == "" {
			return false, "YubiKey 2FA code required"
		}
		if !VerifyTOTP(st.TOTPSecret, totpCode, time.Now()) {
			return false, "Invalid YubiKey 2FA code"
		}
	}
	return true, ""
}

func (am *AuthManager) ChangePassword(currentPass, newPass string) error {
	if len(newPass) < 8 {
		return errors.New("new password must be at least 8 characters")
	}
	am.mu.Lock()
	defer am.mu.Unlock()
	if currentPass != "" && !verifyPasswordArgon2id(currentPass, am.state.PasswordHash) {
		return errors.New("current password is incorrect")
	}
	hash, err := hashPasswordArgon2id(newPass)
	if err != nil {
		return err
	}
	am.state.PasswordHash = hash
	if err := am.saveLocked(); err != nil {
		return err
	}
	// Remove initial password file once password has been changed
	if am.initPassPath != "" {
		_ = os.Remove(am.initPassPath)
	}
	return nil
}

func (am *AuthManager) ForceSetPassword(newPass string) error {
	return am.ChangePassword("", newPass)
}

type sessionPayload struct {
	Exp int64  `json:"exp"`
	Ver string `json:"ver"`
}

func (am *AuthManager) sessionVersionLocked() string {
	sum := sha256.Sum256([]byte(am.state.PasswordHash))
	return fmt.Sprintf("%x", sum[:6])
}

func (am *AuthManager) CreateSessionToken() string {
	am.mu.RLock()
	key := am.state.SessionKey
	ver := am.sessionVersionLocked()
	am.mu.RUnlock()

	p := sessionPayload{
		Exp: time.Now().Add(sessionDuration).Unix(),
		Ver: ver,
	}
	raw, _ := json.Marshal(p)
	enc := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(enc))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return enc + "." + sig
}

func (am *AuthManager) ValidateSessionToken(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	am.mu.RLock()
	key := am.state.SessionKey
	ver := am.sessionVersionLocked()
	am.mu.RUnlock()

	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(parts[0]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expected)) != 1 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var p sessionPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return false
	}
	if time.Now().Unix() > p.Exp {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(p.Ver), []byte(ver)) == 1
}

func (am *AuthManager) IsAuthenticated(r *http.Request) bool {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	return am.ValidateSessionToken(c.Value)
}

func (am *AuthManager) SetSessionCookie(w http.ResponseWriter, r *http.Request) {
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    am.CreateSessionToken(),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionDuration.Seconds()),
	})
}

func (am *AuthManager) ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// ClientIP respects X-Forwarded-For / X-Real-IP only when connected via trusted proxy (loopback, LAN, Tailscale CGNAT).
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip != nil && isTrustedProxy(ip) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
				return strings.TrimSpace(parts[0])
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	return host
}

func isTrustedProxy(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() {
		return true
	}
	// Tailscale CGNAT range 100.64.0.0/10
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	return cgnat.Contains(ip)
}

func (am *AuthManager) CheckRateLimit(ip string) (allowed bool, retryAfterSec int) {
	am.rlMu.Lock()
	defer am.rlMu.Unlock()
	now := time.Now()
	cutoff := now.Add(-rateLimitWindow)
	list := am.attempts[ip]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(am.attempts, ip)
		return true, 0
	}
	am.attempts[ip] = kept
	if len(kept) >= maxLoginAttempts {
		oldest := kept[0]
		wait := int(time.Until(oldest.Add(rateLimitWindow)).Seconds()) + 1
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	return true, 0
}

func (am *AuthManager) RecordFailure(ip string) {
	am.rlMu.Lock()
	defer am.rlMu.Unlock()
	am.attempts[ip] = append(am.attempts[ip], time.Now())
}

func (am *AuthManager) ClearFailures(ip string) {
	am.rlMu.Lock()
	defer am.rlMu.Unlock()
	delete(am.attempts, ip)
}

func stripDefaultPort(host string) string {
	host = strings.TrimSpace(host)
	if strings.HasSuffix(host, ":443") {
		return strings.TrimSuffix(host, ":443")
	}
	if strings.HasSuffix(host, ":80") {
		return strings.TrimSuffix(host, ":80")
	}
	return host
}

// CheckCSRF enforces custom header + same-host Origin validation on state-changing requests.
func CheckCSRF(r *http.Request) bool {
	if r.Header.Get("X-CasaVault-CSRF") != "1" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		reqHost := r.Host
		if xfh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfh != "" {
			reqHost = strings.Split(xfh, ",")[0]
		}
		if !strings.EqualFold(stripDefaultPort(u.Host), stripDefaultPort(reqHost)) {
			return false
		}
	}
	return true
}
