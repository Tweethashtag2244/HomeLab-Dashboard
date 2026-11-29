package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppearancePersistenceAndPublicSync(t *testing.T) {
	dir := t.TempDir()
	appPath := filepath.Join(dir, "appearance.json")
	wpDir := filepath.Join(dir, "wallpapers")
	pubJS := filepath.Join(dir, "custom.js")

	initialJS := "/*CV_APPEARANCE_START*/window.__cvPublicAppearance=null;/*CV_APPEARANCE_END*/\nconsole.log('ok');\n"
	if err := os.WriteFile(pubJS, []byte(initialJS), 0644); err != nil {
		t.Fatal(err)
	}

	am, err := NewAppearanceManager(appPath, wpDir, pubJS)
	if err != nil {
		t.Fatalf("NewAppearanceManager: %v", err)
	}

	cfg := am.Get()
	if cfg.AdminLayout != "top" {
		t.Fatalf("expected default layout top, got %q", cfg.AdminLayout)
	}

	// Reject bottom layout (must sanitize back to top) and cap excessive glass_blur to 24px (strobe prevention)
	cfg.AdminLayout = "bottom"
	cfg.AdminDark.GlassBlur = 38
	cfg.AdminDark.FontFamily = "outfit"
	cfg.AdminDark.CardRadius = 20
	cfg.AdminDark.Motion = "calm"
	cfg.PublicDark.Kind = "color"
	cfg.PublicDark.Color = "#112233"
	cfg.PublicLight.Kind = "gradient"
	cfg.PublicLight.FontFamily = "jakarta"
	cfg.AdminLight.Kind = "gradient"
	cfg.AdminLight.GradC1 = "#ff8866"
	saved, err := am.Update(cfg)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if saved.AdminLayout != "top" {
		t.Fatalf("bottom layout must not be permitted, got %q", saved.AdminLayout)
	}
	if saved.AdminDark.GlassBlur != 24 {
		t.Fatalf("expected GlassBlur capped at 24px, got %d", saved.AdminDark.GlassBlur)
	}
	if saved.AdminDark.FontFamily != "outfit" || saved.PublicLight.FontFamily != "jakarta" {
		t.Fatalf("expected independent per-slot font families")
	}

	// Accept left / right layouts
	cfg.AdminLayout = "left"
	saved, err = am.Update(cfg)
	if err != nil || saved.AdminLayout != "left" {
		t.Fatalf("expected left layout, got %q err=%v", saved.AdminLayout, err)
	}

	// Confirm public custom.js received embedded public_dark color
	jsBytes, err := os.ReadFile(pubJS)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsBytes), "#112233") {
		t.Fatalf("public custom.js was not synced with updated public appearance")
	}
}
