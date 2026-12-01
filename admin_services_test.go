package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyRepoFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestAdminServicesPreserveRealYAMLAddDockerAndNewGroupPublish(t *testing.T) {
	dir := t.TempDir()
	adminSvc := filepath.Join(dir, "admin/services.yaml")
	adminSet := filepath.Join(dir, "admin/settings.yaml")
	pubSvc := filepath.Join(dir, "public/services.yaml")
	pubSet := filepath.Join(dir, "public/settings.yaml")
	urlsPath := filepath.Join(dir, "urls.json")
	pubJS := filepath.Join(dir, "public/custom.js")
	adminEnv := filepath.Join(dir, "admin.env")
	backupDir := filepath.Join(dir, "backups")

	copyRepoFile(t, "stack/admin/services.yaml", adminSvc)
	copyRepoFile(t, "stack/admin/settings.yaml", adminSet)
	copyRepoFile(t, "stack/public/services.yaml", pubSvc)
	copyRepoFile(t, "stack/public/settings.yaml", pubSet)
	copyRepoFile(t, "stack/urls.json", urlsPath)
	copyRepoFile(t, "stack/public/custom.js", pubJS)
	if err := os.WriteFile(adminEnv, []byte("HOMEPAGE_VAR_EXISTING_KEY=super-secret-value\n"), 0600); err != nil {
		t.Fatal(err)
	}

	pubMgr, err := NewPublicCatalogManager(filepath.Join(dir, "presets.json"), adminSvc, pubSvc, pubSet, urlsPath, pubJS)
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewAdminServiceManager(adminSvc, adminSet, adminEnv, urlsPath, backupDir, nil, pubMgr)

	// 1. Add Docker service to existing group & verify zero double dots + preserved comments/quotes
	resp, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name:        "Grafana",
		Group:       "Host, Cloud & Network",
		Icon:        "grafana.png",
		Href:        "http://192.168.1.100:3030",
		Description: "Host Metrics & Dashboards",
		MonitorKind: "docker",
		Server:      "casavault",
		Container:   "grafana",
		SiteMonitor: "http://192.168.1.100:3030", // must be stripped automatically for docker monitor
	})
	if err != nil {
		t.Fatalf("Upsert Docker service: %v", err)
	}
	if !resp.OK || resp.Service.MonitorKind != "docker" || resp.Service.SiteMonitor != "" || resp.Service.Container != "grafana" {
		t.Fatalf("unexpected Docker service save result: %+v", resp.Service)
	}
	rawAdmin, _ := os.ReadFile(adminSvc)
	adminStr := string(rawAdmin)
	if !strings.Contains(adminStr, "# Optional: generate an Immich API key") {
		t.Fatalf("expected existing comments in admin/services.yaml to be preserved")
	}
	if !strings.Contains(adminStr, `"{{HOMEPAGE_VAR_JELLYSEERR_KEY}}"`) {
		t.Fatalf("expected double-quoted HOMEPAGE_VAR_* placeholders to remain quoted")
	}
	if !strings.Contains(adminStr, "Grafana:") || !strings.Contains(adminStr, "container: grafana") {
		t.Fatalf("expected Grafana entry in admin/services.yaml:\n%s", adminStr)
	}

	// Duplicate name must be rejected
	if _, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name: "grafana", Group: "Host, Cloud & Network", Href: "http://192.168.1.100:3030", MonitorKind: "none",
	}); err == nil {
		t.Fatalf("expected duplicate service rejection")
	}

	// 2. Add non-Docker service to a BRAND NEW group with RemoteURL & verify layout + Public catalog integration
	resp2, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name:         "Home Assistant",
		Group:        "Smart Home",
		GroupColumns: 3,
		Icon:         "home-assistant.png",
		Href:         "http://192.168.1.50:8123",
		RemoteURL:    "https://hass.homelab.example.com",
		Description:  "Smart Home Hub",
		MonitorKind:  "siteMonitor",
		SiteMonitor:  "http://192.168.1.50:8123/manifest.json",
	})
	if err != nil {
		t.Fatalf("Upsert new-group service: %v", err)
	}
	if resp2.Service.RemoteURL != "https://hass.homelab.example.com" || resp2.Service.MonitorKind != "siteMonitor" {
		t.Fatalf("unexpected Smart Home save result: %+v", resp2.Service)
	}
	rawSet, _ := os.ReadFile(adminSet)
	if !strings.Contains(string(rawSet), "Smart Home:") || !strings.Contains(string(rawSet), "columns: 3") {
		t.Fatalf("expected new Smart Home layout with columns: 3 in settings.yaml:\n%s", string(rawSet))
	}
	rawURLs, _ := os.ReadFile(urlsPath)
	if !strings.Contains(string(rawURLs), "https://hass.homelab.example.com") {
		t.Fatalf("expected dual URL saved in urls.json:\n%s", string(rawURLs))
	}

	// Verify newly added service immediately works in PublicCatalogManager -> Publish (zero admin insights!)
	cat, err := pubMgr.GetCatalog()
	if err != nil {
		t.Fatal(err)
	}
	foundHass := false
	for _, s := range cat.Services {
		if s.Name == "Home Assistant" {
			foundHass = true
			if s.Preset.RemoteURL != "https://hass.homelab.example.com" || s.Preset.SiteMonitor != "http://192.168.1.50:8123/manifest.json" {
				t.Fatalf("expected Home Assistant preset synced cleanly, got %+v", s.Preset)
			}
		}
	}
	if !foundHass {
		t.Fatalf("expected newly added Home Assistant to appear in PublicCatalogManager")
	}
	if _, _, err := pubMgr.Publish(PublicServicePreset{Name: "Grafana"}, true); err != nil {
		t.Fatalf("Publish Grafana to Public: %v", err)
	}
	pubRaw, _ := os.ReadFile(pubSvc)
	if !strings.Contains(string(pubRaw), "Grafana:") || strings.Contains(string(pubRaw), "container: grafana") {
		t.Fatalf("expected clean Grafana on Public with zero insights:\n%s", string(pubRaw))
	}

	// 3. Edit & rename Home Assistant, move to Host, Cloud & Network, clear RemoteURL -> old group pruned & stale dual URL cleared
	resp3, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		OriginalName: "Home Assistant",
		Name:         "Hassio",
		Group:        "Host, Cloud & Network",
		Icon:         "home-assistant.png",
		Href:         "http://192.168.1.50:8123",
		RemoteURL:    "",
		Description:  "Renamed Smart Hub",
		MonitorKind:  "ping",
	})
	if err != nil {
		t.Fatalf("Edit/rename move group: %v", err)
	}
	if resp3.Service.Ping != "192.168.1.50" || resp3.Service.RemoteURL != "" {
		t.Fatalf("expected ping 192.168.1.50 and cleared RemoteURL, got %+v", resp3.Service)
	}
	rawSetAfterMove, _ := os.ReadFile(adminSet)
	if strings.Contains(string(rawSetAfterMove), "Smart Home:") {
		t.Fatalf("expected empty Smart Home group pruned from settings.yaml:\n%s", string(rawSetAfterMove))
	}
	rawURLsAfterMove, _ := os.ReadFile(urlsPath)
	if strings.Contains(string(rawURLsAfterMove), "hass.homelab.example.com") {
		t.Fatalf("expected stale RemoteURL removed from urls.json:\n%s", string(rawURLsAfterMove))
	}

	// 4. Delete Grafana (including from Public)
	if _, removed, err := mgr.Delete(context.Background(), "Grafana", true); err != nil || !removed {
		t.Fatalf("Delete Grafana failed: removed=%v err=%v", removed, err)
	}
	pubRawAfterDel, _ := os.ReadFile(pubSvc)
	if strings.Contains(string(pubRawAfterDel), "Grafana:") {
		t.Fatalf("expected Grafana removed from public services.yaml")
	}
}

func TestAdminServicesWidgetValidationAndMissingEnvVars(t *testing.T) {
	dir := t.TempDir()
	adminSvc := filepath.Join(dir, "admin/services.yaml")
	adminSet := filepath.Join(dir, "admin/settings.yaml")
	urlsPath := filepath.Join(dir, "urls.json")
	adminEnv := filepath.Join(dir, "admin.env")

	_ = os.MkdirAll(filepath.Dir(adminSvc), 0755)
	_ = os.WriteFile(adminSvc, []byte("- Monitoring:\n"), 0644)
	_ = os.WriteFile(adminSet, []byte("layout:\n  Monitoring:\n    style: row\n    columns: 4\n"), 0644)
	_ = os.WriteFile(urlsPath, []byte(`{"dual_url_services":[]}`), 0644)
	_ = os.WriteFile(adminEnv, []byte("HOMEPAGE_VAR_PRESENT_KEY=dont-leak-this-secret\n"), 0600)

	mgr := NewAdminServiceManager(adminSvc, adminSet, adminEnv, urlsPath, "", nil, nil)

	// Reject non-mapping or missing-type widget
	if _, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name: "Bad1", Group: "Monitoring", Href: "http://192.168.1.100:9100", MonitorKind: "none",
		WidgetYAML: "just a string",
	}); err == nil {
		t.Fatalf("expected non-mapping widget rejection")
	}
	if _, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name: "Bad2", Group: "Monitoring", Href: "http://192.168.1.100:9100", MonitorKind: "none",
		WidgetYAML: "url: http://192.168.1.100:9100",
	}); err == nil {
		t.Fatalf("expected missing type rejection")
	}

	// Accept JSON widget syntax & detect missing env var without leaking existing secret value
	respJSON, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name:        "AdGuard",
		Group:       "Monitoring",
		Href:        "http://192.168.1.100:3080",
		MonitorKind: "docker",
		Container:   "adguardhome",
		WidgetYAML:  `{"type":"adguard","url":"http://192.168.1.100:3080","key":"{{HOMEPAGE_VAR_PRESENT_KEY}}","password":"{{HOMEPAGE_VAR_BRAND_NEW_SECRET}}"}`,
	})
	if err != nil {
		t.Fatalf("Upsert JSON widget: %v", err)
	}
	if len(respJSON.MissingEnvVars) != 1 || respJSON.MissingEnvVars[0] != "HOMEPAGE_VAR_BRAND_NEW_SECRET" {
		t.Fatalf("expected only HOMEPAGE_VAR_BRAND_NEW_SECRET missing, got %+v", respJSON.MissingEnvVars)
	}
	rawAdmin, _ := os.ReadFile(adminSvc)
	if strings.Contains(string(rawAdmin), "dont-leak-this-secret") {
		t.Fatalf("secret leaked into services.yaml")
	}
	if !strings.Contains(string(rawAdmin), `"{{HOMEPAGE_VAR_BRAND_NEW_SECRET}}"`) {
		t.Fatalf("expected double-quoted HOMEPAGE_VAR placeholder in services.yaml:\n%s", string(rawAdmin))
	}
}

func TestDockerPortDiscoveryAndStoppedInspect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/containers/json":
			_, _ = w.Write([]byte(`[
				{
					"Id":"1111111111112222",
					"Names":["/grafana"],
					"Image":"grafana/grafana:latest",
					"State":"running",
					"Status":"Up 2 hours",
					"Ports":[
						{"IP":"::","PrivatePort":3000,"PublicPort":3030,"Type":"tcp"},
						{"IP":"0.0.0.0","PrivatePort":3000,"PublicPort":3030,"Type":"tcp"}
					]
				},
				{
					"Id":"2222222222223333",
					"Names":["/big-bear-stopped-app"],
					"Image":"example/app:latest",
					"State":"exited",
					"Status":"Exited (0)",
					"Ports":[]
				}
			]`))
		case "/containers/big-bear-stopped-app/json":
			_, _ = w.Write([]byte(`{
				"Name":"/big-bear-stopped-app",
				"State":{"Running":false},
				"Config":{"Image":"example/app:latest","ExposedPorts":{"8080/tcp":{}}},
				"HostConfig":{"NetworkMode":"bridge","PortBindings":{"8080/tcp":[{"HostIp":"0.0.0.0","HostPort":"8844"}]}}
			}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	dc := &DockerClient{http: srv.Client()}
	// Rewrite unix http://docker requests cleanly to our httptest server via RoundTripper
	origRT := srv.Client().Transport
	dc.http = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cloned := req.Clone(req.Context())
			cloned.URL.Scheme = "http"
			cloned.URL.Host = strings.TrimPrefix(srv.URL, "http://")
			return origRT.RoundTrip(cloned)
		}),
	}

	mgr := NewAdminServiceManager("", "", "", "", "", dc, nil)
	st, err := mgr.GetState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Containers) != 2 {
		t.Fatalf("expected 2 containers, got %d", len(st.Containers))
	}
	// Grafana (port 3030) sorted before stopped app without runtime ports
	if st.Containers[0].Name != "grafana" || st.Containers[0].SuggestedPort != 3030 || st.Containers[0].SuggestedHref != "http://192.168.1.100:3030" {
		t.Fatalf("unexpected Grafana suggestion: %+v", st.Containers[0])
	}

	info, err := dc.InspectContainerPorts(context.Background(), "big-bear-stopped-app")
	if err != nil {
		t.Fatal(err)
	}
	if len(info.PublicPorts) != 1 || info.PublicPorts[0] != 8844 {
		t.Fatalf("expected inspected stopped port 8844, got %+v", info)
	}
	sName, _, sPort, sHref := mgr.SuggestContainerDefaults(info.Name, info.Image, info.PublicPorts)
	if sName != "Stopped App" || sPort != 8844 || sHref != "http://192.168.1.100:8844" {
		t.Fatalf("unexpected stopped defaults: name=%q port=%d href=%q", sName, sPort, sHref)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAdminServicesOptionalHrefDockerBackends(t *testing.T) {
	dir := t.TempDir()
	adminSvc := filepath.Join(dir, "admin/services.yaml")
	adminSet := filepath.Join(dir, "admin/settings.yaml")
	urlsPath := filepath.Join(dir, "urls.json")
	adminEnv := filepath.Join(dir, "admin.env")

	_ = os.MkdirAll(filepath.Dir(adminSvc), 0755)
	_ = os.WriteFile(adminSvc, []byte("- Existing:\n"), 0644)
	_ = os.WriteFile(adminSet, []byte("layout:\n  Existing:\n    style: row\n    columns: 4\n"), 0644)
	_ = os.WriteFile(urlsPath, []byte(`{"dual_url_services":[]}`), 0644)
	_ = os.WriteFile(adminEnv, []byte(""), 0600)

	mgr := NewAdminServiceManager(adminSvc, adminSet, adminEnv, urlsPath, "", nil, nil)

	// Empty href with MonitorKind="none" must fail
	if _, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name: "StaticBad", Group: "Dependencies & Backends", MonitorKind: "none",
	}); err == nil {
		t.Fatalf("expected empty href with MonitorKind=none to fail")
	}

	// Empty href with RemoteURL set must fail
	if _, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name: "RemoteBad", Group: "Dependencies & Backends", MonitorKind: "docker",
		Container: "redis", RemoteURL: "https://redis.homelab.example.com",
	}); err == nil {
		t.Fatalf("expected empty href with RemoteURL to fail")
	}

	// Empty href with MonitorKind="docker" must succeed and omit href: in YAML
	resp, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		Name:         "Immich Redis",
		Group:        "Dependencies & Backends",
		GroupColumns: 4,
		Icon:         "sh-valkey",
		Href:         "",
		Description:  "Valkey Cache",
		MonitorKind:  "docker",
		Container:    "immich_redis",
	})
	if err != nil {
		t.Fatalf("Upsert optional-href docker backend: %v", err)
	}
	if resp.Service.Href != "" || resp.Service.MonitorKind != "docker" || resp.Service.Container != "immich_redis" || resp.Service.Server != "casavault" {
		t.Fatalf("unexpected service state: %+v", resp.Service)
	}
	rawAdmin, _ := os.ReadFile(adminSvc)
	if !strings.Contains(string(rawAdmin), "container: immich_redis") || strings.Contains(string(rawAdmin), "href:") {
		t.Fatalf("expected omitted href and present container in admin/services.yaml:\n%s", string(rawAdmin))
	}
	rawSet, _ := os.ReadFile(adminSet)
	if !strings.Contains(string(rawSet), "Dependencies & Backends:") {
		t.Fatalf("expected Dependencies & Backends in settings.yaml:\n%s", string(rawSet))
	}

	// Edit & delete headless service cleanly
	resp2, err := mgr.Upsert(context.Background(), AdminServiceSaveReq{
		OriginalName: "Immich Redis",
		Name:         "Immich Valkey",
		Group:        "Dependencies & Backends",
		Icon:         "sh-valkey",
		Description:  "Valkey 8 Cache",
		MonitorKind:  "docker",
		Container:    "immich_redis",
	})
	if err != nil || resp2.Service.Name != "Immich Valkey" {
		t.Fatalf("edit headless service failed: resp=%+v err=%v", resp2, err)
	}
	if _, removed, err := mgr.Delete(context.Background(), "Immich Valkey", false); err != nil || !removed {
		t.Fatalf("delete headless service failed: removed=%v err=%v", removed, err)
	}
}
