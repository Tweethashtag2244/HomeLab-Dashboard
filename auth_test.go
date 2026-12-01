package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestAuthArgon2AndSession(t *testing.T) {
	dir := t.TempDir()
	authFile := filepath.Join(dir, "auth.json")
	initFile := filepath.Join(dir, "init.txt")

	am, err := NewAuthManager(authFile, initFile)
	if err != nil {
		t.Fatalf("NewAuthManager: %v", err)
	}
	if am.TOTPEnabled() {
		t.Fatalf("expected TOTP disabled by default")
	}

	if err := am.ForceSetPassword("SuperSecret123!"); err != nil {
		t.Fatalf("ForceSetPassword: %v", err)
	}
	if ok, _ := am.VerifyLogin("wrongpass", ""); ok {
		t.Fatalf("wrong password should fail")
	}
	if ok, msg := am.VerifyLogin("SuperSecret123!", ""); !ok {
		t.Fatalf("valid password should pass, got: %s", msg)
	}

	tok := am.CreateSessionToken()
	if !am.ValidateSessionToken(tok) {
		t.Fatalf("fresh session token should validate")
	}

	// Changing password must invalidate old session token
	if err := am.ChangePassword("SuperSecret123!", "AnotherStrongPass99"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if am.ValidateSessionToken(tok) {
		t.Fatalf("old session token should be invalidated after password change")
	}
}

func TestTOTPFlow(t *testing.T) {
	dir := t.TempDir()
	am, err := NewAuthManager(filepath.Join(dir, "auth.json"), "")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	_ = am.ForceSetPassword("MyAdminPass99")

	secret, uri, enabled := am.TOTPSetupInfo()
	if secret == "" || uri == "" || enabled {
		t.Fatalf("unexpected initial TOTP info: secret=%q enabled=%v", secret, enabled)
	}

	// Invalid code cannot enable TOTP
	if err := am.SetTOTPEnabled(true, "000000"); err == nil {
		t.Fatalf("expected invalid TOTP code to fail enable")
	}

	// Compute real current TOTP code and enable
	now := time.Now()
	key, _ := base32DecodeTest(secret)
	code := generateTOTPCode(key, now.Unix()/30)
	if !VerifyTOTP(secret, code, now) {
		t.Fatalf("VerifyTOTP rejected freshly generated code")
	}
	if err := am.SetTOTPEnabled(true, code); err != nil {
		t.Fatalf("SetTOTPEnabled failed: %v", err)
	}

	// Login without code must now fail
	if ok, _ := am.VerifyLogin("MyAdminPass99", ""); ok {
		t.Fatalf("expected login without TOTP to fail when enabled")
	}
	// Login with valid code succeeds
	if ok, msg := am.VerifyLogin("MyAdminPass99", code); !ok {
		t.Fatalf("expected login with TOTP to pass, got %s", msg)
	}
}

func base32DecodeTest(s string) ([]byte, error) {
	// reuse stdlib via VerifyTOTP helper
	const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	var bits uint64
	var nbits int
	var out []byte
	for i := 0; i < len(s); i++ {
		idx := -1
		for j := 0; j < len(alpha); j++ {
			if alpha[j] == s[i] {
				idx = j
				break
			}
		}
		if idx < 0 {
			continue
		}
		bits = (bits << 5) | uint64(idx)
		nbits += 5
		if nbits >= 8 {
			nbits -= 8
			out = append(out, byte((bits>>nbits)&0xff))
		}
	}
	return out, nil
}

func TestRateLimiterAndCSRF(t *testing.T) {
	dir := t.TempDir()
	am, _ := NewAuthManager(filepath.Join(dir, "auth.json"), "")
	ip := "203.0.113.10"
	for i := 0; i < maxLoginAttempts; i++ {
		if ok, _ := am.CheckRateLimit(ip); !ok {
			t.Fatalf("attempt %d should be allowed", i)
		}
		am.RecordFailure(ip)
	}
	if ok, wait := am.CheckRateLimit(ip); ok || wait <= 0 {
		t.Fatalf("expected rate limit block after %d failures", maxLoginAttempts)
	}
	am.ClearFailures(ip)
	if ok, _ := am.CheckRateLimit(ip); !ok {
		t.Fatalf("expected rate limit cleared")
	}

	// CSRF test
	r1 := httptest.NewRequest(http.MethodPost, "http://192.168.1.100:3006/ctrl/api/host/fstrim", nil)
	if CheckCSRF(r1) {
		t.Fatalf("missing CSRF header should fail")
	}
	r1.Header.Set("X-CasaVault-CSRF", "1")
	r1.Header.Set("Origin", "http://evil.example")
	if CheckCSRF(r1) {
		t.Fatalf("mismatched Origin should fail")
	}
	r1.Header.Set("Origin", "http://192.168.1.100:3006")
	if !CheckCSRF(r1) {
		t.Fatalf("matching Origin + CSRF header should pass")
	}

	// Reverse-proxied HTTPS with default :443 port in X-Forwarded-Host
	r2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3006/ctrl/api/services/save", nil)
	r2.Header.Set("X-CasaVault-CSRF", "1")
	r2.Header.Set("Origin", "https://dashboard.homelab.example.com")
	r2.Header.Set("X-Forwarded-Host", "dashboard.homelab.example.com:443")
	if !CheckCSRF(r2) {
		t.Fatalf("HTTPS proxy Origin should match X-Forwarded-Host with :443")
	}
}
