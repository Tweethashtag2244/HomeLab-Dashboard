package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupCatalogTestDir(t *testing.T) (*PublicCatalogManager, string) {
	t.Helper()
	dir := t.TempDir()

	adminYAML := `- Media & Reading:
    - Jellyfin:
        icon: jellyfin.png
        href: http://192.168.1.100:8097
        description: Movies, Shows & Anime (QSV)
        server: casavault
        container: jellyfin
        widget:
          type: customapi
          url: http://host.docker.internal:3006/ctrl/internal/jellyfin
- Photos, Files & Search:
    - Immich:
        icon: immich.png
        href: http://192.168.1.100:2283
        description: Photos & OpenVINO ML
        server: casavault
        container: immich_server
- On-Demand Utilities:
    - Stirling PDF:
        icon: stirling-pdf.png
        href: http://192.168.1.100:32771
        description: PDF Toolkit (Start in bar above)
        server: casavault
        container: big-bear-stirling-pdf
    - ConvertX:
        icon: mdi-file-swap
        href: http://192.168.1.100:3333
        description: Universal File Converter
        server: casavault
        container: convertx
`
	publicYAML := `- Media & Reading:
    - Jellyfin:
        icon: jellyfin.png
        href: http://192.168.1.100:8097
        description: Movies, Shows & Anime Streaming
        siteMonitor: http://192.168.1.100:8097/health
- Utilities (On-Demand):
    - Stirling PDF:
        icon: stirling-pdf.png
        href: http://192.168.1.100:32771
        description: Merge, Split & Convert PDFs
        siteMonitor: http://192.168.1.100:32771
`
	publicSettings := `title: CasaVault
description: Media, Reading & Utilities
theme: light
statusStyle: dot
layout:
  Media & Reading:
    style: row
    columns: 4
  Utilities (On-Demand):
    style: row
    columns: 3
`
	urlsJSON := `{
  "public_hosts": {"local": "http://192.168.1.100:3005", "remote": "https://home.homelab.example.com"},
  "admin_hosts": {"local": "http://192.168.1.100:3006", "remote": "https://admin.homelab.example.com"},
  "dual_url_services": [
    {"name": "Jellyfin", "public": true, "local": "http://192.168.1.100:8097", "remote": "https://jellyfin.homelab.example.com"},
    {"name": "Stirling PDF", "public": true, "local": "http://192.168.1.100:32771", "remote": "https://pdfutils.homelab.example.com"},
    {"name": "Immich", "public": false, "local": "http://192.168.1.100:2283", "remote": "https://immich.homelab.example.com"},
    {"name": "Proxmox VE", "public": false, "local": "https://192.168.1.10:8006", "remote": "https://proxmox.homelab.example.com"}
  ]
}
`
	publicCustomJS := "/*CV_APPEARANCE_START*/window.__cvPublicAppearance=null;/*CV_APPEARANCE_END*/\n/*CV_URLS_START*/window.__cvPublicUrls=null;/*CV_URLS_END*/\n(function(){})();\n"

	write := func(rel, content string) string {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	adminPath := write("admin/services.yaml", adminYAML)
	pubPath := write("public/services.yaml", publicYAML)
	pubSetPath := write("public/settings.yaml", publicSettings)
	urlsPath := write("urls.json", urlsJSON)
	jsPath := write("public/custom.js", publicCustomJS)
	presetsPath := filepath.Join(dir, "etc", "public-presets.json")

	mgr, err := NewPublicCatalogManager(presetsPath, adminPath, pubPath, pubSetPath, urlsPath, jsPath)
	if err != nil {
		t.Fatalf("NewPublicCatalogManager: %v", err)
	}
	return mgr, dir
}

func TestPublicCatalogPresetPublishRemoveAndZeroInsights(t *testing.T) {
	mgr, dir := setupCatalogTestDir(t)

	// 1. Verify initial catalog & zero private URL leaks in public/custom.js
	cat, err := mgr.GetCatalog()
	if err != nil {
		t.Fatalf("GetCatalog: %v", err)
	}
	var immich *CatalogServiceItem
	for i := range cat.Services {
		if cat.Services[i].Name == "Immich" {
			immich = &cat.Services[i]
		}
	}
	if immich == nil {
		t.Fatalf("Immich missing from catalog")
	}
	if immich.OnPublic {
		t.Fatalf("expected Immich not on public initially")
	}
	if !immich.HasInsights {
		t.Fatalf("expected Immich HasInsights=true because admin card has server+container")
	}
	if immich.Preset.RemoteURL != "https://immich.homelab.example.com" || immich.Preset.LocalURL != "http://192.168.1.100:2283" {
		t.Fatalf("unexpected Immich preset URLs: %+v", immich.Preset)
	}
	if immich.Preset.PublicGroup != "Photos, Files & Search" {
		t.Fatalf("unexpected Immich group: %s", immich.Preset.PublicGroup)
	}

	jsInit, _ := os.ReadFile(filepath.Join(dir, "public/custom.js"))
	if strings.Contains(string(jsInit), "immich.homelab.example.com") || strings.Contains(string(jsInit), "proxmox.homelab.example.com") {
		t.Fatalf("private URLs must not leak into public/custom.js before publishing: %s", string(jsInit))
	}

	// 2. One-click Publish Immich using preset
	cat2, saved, err := mgr.Publish(PublicServicePreset{Name: "Immich"}, true)
	if err != nil {
		t.Fatalf("Publish Immich: %v", err)
	}
	if saved.PublicGroup != "Photos, Files & Search" || saved.RemoteURL != "https://immich.homelab.example.com" {
		t.Fatalf("unexpected published Immich preset: %+v", saved)
	}

	// Verify public/services.yaml contains Immich with ZERO admin insights!
	pubBytes, _ := os.ReadFile(filepath.Join(dir, "public/services.yaml"))
	pubStr := string(pubBytes)
	if !strings.Contains(pubStr, "Immich:") || !strings.Contains(pubStr, "http://192.168.1.100:2283") {
		t.Fatalf("expected Immich in public/services.yaml, got:\n%s", pubStr)
	}
	for _, forbidden := range []string{"server:", "container:", "widget:", "widgets:", "showStats:", "immich_server", "casavault"} {
		if strings.Contains(pubStr, forbidden) {
			t.Fatalf("FORBIDDEN admin insight key %q leaked into public/services.yaml:\n%s", forbidden, pubStr)
		}
	}

	// Verify public/settings.yaml automatically added layout for new group and preserved existing settings
	setBytes, _ := os.ReadFile(filepath.Join(dir, "public/settings.yaml"))
	setStr := string(setBytes)
	if !strings.Contains(setStr, "Photos, Files & Search:") || !strings.Contains(setStr, "title: CasaVault") || !strings.Contains(setStr, "columns: 3") {
		t.Fatalf("unexpected public/settings.yaml:\n%s", setStr)
	}

	// Verify public/custom.js synced immich.homelab.example.com (and still NOT proxmox!)
	jsPub, _ := os.ReadFile(filepath.Join(dir, "public/custom.js"))
	if !strings.Contains(string(jsPub), "https://immich.homelab.example.com") {
		t.Fatalf("expected immich remote URL in public/custom.js: %s", string(jsPub))
	}
	if strings.Contains(string(jsPub), "proxmox.homelab.example.com") {
		t.Fatalf("proxmox URL must still not leak into public/custom.js")
	}

	// Verify catalog shows Immich on public now
	var immichOn bool
	for _, s := range cat2.Services {
		if s.Name == "Immich" {
			immichOn = s.OnPublic
		}
	}
	if !immichOn {
		t.Fatalf("expected catalog to mark Immich OnPublic=true")
	}

	// 3. Remove Immich and verify empty group cleanup + URL scrubbing
	_, removed, err := mgr.Remove("Immich")
	if err != nil || !removed {
		t.Fatalf("Remove Immich failed: removed=%v err=%v", removed, err)
	}
	pubAfter, _ := os.ReadFile(filepath.Join(dir, "public/services.yaml"))
	if strings.Contains(string(pubAfter), "Immich") || strings.Contains(string(pubAfter), "Photos, Files & Search") {
		t.Fatalf("expected Immich and empty group removed from public/services.yaml:\n%s", string(pubAfter))
	}
	setAfter, _ := os.ReadFile(filepath.Join(dir, "public/settings.yaml"))
	if strings.Contains(string(setAfter), "Photos, Files & Search") {
		t.Fatalf("expected empty group removed from public/settings.yaml:\n%s", string(setAfter))
	}
	jsAfter, _ := os.ReadFile(filepath.Join(dir, "public/custom.js"))
	if strings.Contains(string(jsAfter), "immich.homelab.example.com") {
		t.Fatalf("expected immich URL scrubbed from public/custom.js after removal: %s", string(jsAfter))
	}
}

func TestCustomPresetPersistenceAndValidation(t *testing.T) {
	mgr, dir := setupCatalogTestDir(t)

	// Reject javascript: URL
	_, _, err := mgr.SavePreset(PublicServicePreset{
		Name:        "ConvertX",
		PublicGroup: "Tools",
		LocalURL:    "javascript:alert(1)",
	}, false)
	if err == nil {
		t.Fatalf("expected javascript: URL to be rejected")
	}

	// Save custom preset for ConvertX WITHOUT publishing
	_, saved, err := mgr.SavePreset(PublicServicePreset{
		Name:          "ConvertX",
		PublicGroup:   "Custom Tools",
		Icon:          "mdi-file-swap",
		LocalURL:      "http://192.168.1.100:3333",
		RemoteURL:     "https://convert.homelab.example.com",
		Description:   "Fast File Converter",
		EnableMonitor: false,
	}, false)
	if err != nil {
		t.Fatalf("SavePreset: %v", err)
	}
	if saved.SiteMonitor != "" || saved.EnableMonitor {
		t.Fatalf("expected monitor disabled: %+v", saved)
	}

	// Verify NOT in public/services.yaml yet
	pubBytes, _ := os.ReadFile(filepath.Join(dir, "public/services.yaml"))
	if strings.Contains(string(pubBytes), "ConvertX") {
		t.Fatalf("ConvertX must not be on public yet")
	}

	// Reload manager from disk and verify custom preset persists
	mgr2, err := NewPublicCatalogManager(
		filepath.Join(dir, "etc", "public-presets.json"),
		filepath.Join(dir, "admin/services.yaml"),
		filepath.Join(dir, "public/services.yaml"),
		filepath.Join(dir, "public/settings.yaml"),
		filepath.Join(dir, "urls.json"),
		filepath.Join(dir, "public/custom.js"),
	)
	if err != nil {
		t.Fatalf("reload mgr2: %v", err)
	}
	_, pubSaved, err := mgr2.Publish(PublicServicePreset{Name: "ConvertX"}, true)
	if err != nil {
		t.Fatalf("1-click Publish with saved preset: %v", err)
	}
	if pubSaved.PublicGroup != "Custom Tools" || pubSaved.RemoteURL != "https://convert.homelab.example.com" || pubSaved.EnableMonitor {
		t.Fatalf("expected saved custom preset to be used on 1-click publish: %+v", pubSaved)
	}

	pubAfter, _ := os.ReadFile(filepath.Join(dir, "public/services.yaml"))
	if !strings.Contains(string(pubAfter), "Custom Tools:") || !strings.Contains(string(pubAfter), "ConvertX:") || strings.Contains(string(pubAfter), "siteMonitor: http://192.168.1.100:3333") {
		t.Fatalf("unexpected public/services.yaml after custom preset publish:\n%s", string(pubAfter))
	}
	jsAfter, _ := os.ReadFile(filepath.Join(dir, "public/custom.js"))
	if !strings.Contains(string(jsAfter), "https://convert.homelab.example.com") {
		t.Fatalf("expected custom remote URL synced to public/custom.js: %s", string(jsAfter))
	}
}

func TestRealStackCatalogAllServices(t *testing.T) {
	// Copy actual repo stack files into a temp dir so every real service preset is verified end-to-end
	dir := t.TempDir()
	copyFile := func(src, rel string) string {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0644); err != nil {
			t.Fatal(err)
		}
		return dst
	}

	adminPath := copyFile("stack/admin/services.yaml", "admin/services.yaml")
	urlsPath := copyFile("stack/urls.json", "urls.json")
	pubPath := filepath.Join(dir, "public/services.yaml")
	pubSetPath := filepath.Join(dir, "public/settings.yaml")
	jsPath := filepath.Join(dir, "public/custom.js")
	if err := os.MkdirAll(filepath.Dir(pubPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pubPath, []byte("---\n- Entertainment:\n    - Jellyfin:\n        href: http://192.168.1.100:8096\n    - Jellyseerr:\n        href: http://192.168.1.100:5055\n    - Kavita:\n        href: http://192.168.1.100:5000\n    - Komga:\n        href: http://192.168.1.100:25600\n- Utilities & Tools:\n    - Stirling PDF:\n        href: http://192.168.1.100:8080\n    - LibreSpeed:\n        href: http://192.168.1.100:8088\n    - Remote Chrome:\n        href: http://192.168.1.100:3001\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pubSetPath, []byte("layout:\n  Entertainment:\n    tab: Services\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsPath, []byte("/*CV_APPEARANCE_START*/window.__cvPublicAppearance=null;/*CV_APPEARANCE_END*/\n/*CV_URLS_START*/window.__cvPublicUrls=null;/*CV_URLS_END*/\n"), 0644); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewPublicCatalogManager(filepath.Join(dir, "presets.json"), adminPath, pubPath, pubSetPath, urlsPath, jsPath)
	if err != nil {
		t.Fatalf("init real stack catalog: %v", err)
	}
	cat, err := mgr.GetCatalog()
	if err != nil {
		t.Fatalf("GetCatalog: %v", err)
	}
	if len(cat.Services) < 30 {
		t.Fatalf("expected >= 30 services from real stack/admin/services.yaml, got %d", len(cat.Services))
	}

	onPub := 0
	for _, s := range cat.Services {
		if s.OnPublic {
			onPub++
		}
		if s.Preset.PublicGroup == "" || (s.Preset.LocalURL == "" && s.Preset.RemoteURL == "") {
			t.Fatalf("service %q missing valid preset: %+v", s.Name, s.Preset)
		}
	}
	if onPub != 7 {
		t.Fatalf("expected 7 services initially on public, got %d", onPub)
	}

	// Simulate right-click 1-click publish of Immich, then verify zero insights, then remove
	if _, _, err := mgr.Publish(PublicServicePreset{Name: "Immich"}, true); err != nil {
		t.Fatalf("Publish Immich on real stack: %v", err)
	}
	pubYAML, _ := os.ReadFile(pubPath)
	for _, bad := range []string{"server:", "container:", "widget:", "widgets:", "showStats:", "immich_server"} {
		if strings.Contains(string(pubYAML), bad) {
			t.Fatalf("forbidden insight %q leaked into real public/services.yaml", bad)
		}
	}
	if !strings.Contains(string(pubYAML), "Immich:") || !strings.Contains(string(pubYAML), "http://192.168.1.100:2283/api/server/ping") {
		t.Fatalf("expected Immich with ping monitor in real public/services.yaml:\n%s", string(pubYAML))
	}
	if _, removed, err := mgr.Remove("Immich"); err != nil || !removed {
		t.Fatalf("Remove Immich: removed=%v err=%v", removed, err)
	}
	pubYAML2, _ := os.ReadFile(pubPath)
	if strings.Contains(string(pubYAML2), "Immich") || strings.Contains(string(pubYAML2), "Photos, Files & Search") {
		t.Fatalf("expected clean restoration after Remove:\n%s", string(pubYAML2))
	}
}
