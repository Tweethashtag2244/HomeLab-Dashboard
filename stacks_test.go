package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStacksDiscoveryPortainerPathTranslationAndEnvSafety(t *testing.T) {
	dir := t.TempDir()
	portainerData := filepath.Join(dir, "portainer_data")
	compose3 := filepath.Join(portainerData, "compose/3")
	casaWebDAV := filepath.Join(dir, "var/lib/casaos/apps/webdav")
	homepageDir := filepath.Join(dir, "homepage")

	for _, d := range []string{compose3, casaWebDAV, homepageDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(compose3, "docker-compose.yml"), []byte("services:\n  remote-chrome:\n    image: lscr.io/linuxserver/chrome:latest\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(casaWebDAV, "docker-compose.yml"), []byte("name: webdav\nservices:\n  webdav:\n    image: ugeek/webdav\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(homepageDir, "docker-compose.yml"), []byte("services:\n  homepage-admin:\n    image: ghcr.io/gethomepage/homepage:latest\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Create .env & admin.env files with secrets and verify ONLY filenames (never contents) appear
	if err := os.WriteFile(filepath.Join(homepageDir, ".env"), []byte("SECRET=super-secret-env-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(homepageDir, "admin.env"), []byte("HOMEPAGE_VAR_KEY=top-secret-key\n"), 0600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/json" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`[
			{
				"Id":"111111111111aaaa",
				"Names":["/f1-remote-chrome"],
				"Image":"lscr.io/linuxserver/chrome:latest",
				"State":"exited",
				"Status":"Exited (0)",
				"Labels":{
					"com.docker.compose.project":"browser",
					"com.docker.compose.service":"remote-chrome",
					"com.docker.compose.project.working_dir":"/data/compose/3",
					"com.docker.compose.project.config_files":"/data/compose/3/docker-compose.yml"
				},
				"Ports":[]
			},
			{
				"Id":"222222222222bbbb",
				"Names":["/webdav"],
				"Image":"ugeek/webdav:amd64",
				"State":"running",
				"Status":"Up 3 days",
				"Labels":{
					"com.docker.compose.project":"webdav",
					"com.docker.compose.service":"webdav",
					"com.docker.compose.project.working_dir":"` + casaWebDAV + `",
					"com.docker.compose.project.config_files":"` + filepath.Join(casaWebDAV, "docker-compose.yml") + `"
				},
				"Ports":[]
			},
			{
				"Id":"333333333333cccc",
				"Names":["/homepage-admin"],
				"Image":"ghcr.io/gethomepage/homepage:latest",
				"State":"running",
				"Status":"Up 1 hour",
				"Labels":{
					"com.docker.compose.project":"homepage",
					"com.docker.compose.service":"homepage-admin",
					"com.docker.compose.project.working_dir":"` + homepageDir + `",
					"com.docker.compose.project.config_files":"` + filepath.Join(homepageDir, "docker-compose.yml") + `"
				},
				"Ports":[]
			},
			{
				"Id":"444444444444dddd",
				"Names":["/homepage-public"],
				"Image":"ghcr.io/gethomepage/homepage:latest",
				"State":"running",
				"Status":"Up 1 hour",
				"Labels":{
					"com.docker.compose.project":"homepage",
					"com.docker.compose.service":"homepage-public",
					"com.docker.compose.project.working_dir":"` + homepageDir + `",
					"com.docker.compose.project.config_files":"` + filepath.Join(homepageDir, "docker-compose.yml") + `"
				},
				"Ports":[]
			},
			{
				"Id":"555555555555eeee",
				"Names":["/adhoc"],
				"Image":"alpine:latest",
				"State":"exited",
				"Status":"Exited (0)",
				"Labels":{},
				"Ports":[]
			}
		]`))
	}))
	defer srv.Close()

	origRT := srv.Client().Transport
	dc := &DockerClient{
		http: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = "http"
				cloned.URL.Host = strings.TrimPrefix(srv.URL, "http://")
				return origRT.RoundTrip(cloned)
			}),
		},
	}

	sm := NewStackManager(dc, filepath.Join(dir, "backups"), portainerData, nil)

	// Container list must enrich Project/Service/StackSource/ConfigFiles with /data/compose mapping
	cnts, err := dc.ListContainers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var browserCnt *ContainerSummary
	for i := range cnts {
		if cnts[i].Name == "f1-remote-chrome" {
			browserCnt = &cnts[i]
		}
	}
	if browserCnt == nil || browserCnt.Project != "browser" || browserCnt.Service != "remote-chrome" || browserCnt.StackSource != "portainer" {
		t.Fatalf("unexpected browser container attribution: %+v", browserCnt)
	}

	stacks, err := sm.ListStacks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(stacks) != 3 {
		t.Fatalf("expected 3 stacks (excluding standalone adhoc), got %d", len(stacks))
	}
	// Multi-container running stack 'homepage' must be sorted first
	if stacks[0].Name != "homepage" || stacks[0].TotalCount != 2 || stacks[0].RunningCount != 2 || !stacks[0].Protected {
		t.Fatalf("expected homepage multi-container protected stack first, got %+v", stacks[0])
	}
	if len(stacks[0].EnvFiles) != 2 {
		t.Fatalf("expected .env & admin.env filenames detected, got %+v", stacks[0].EnvFiles)
	}

	var browserStack *StackInfo
	for i := range stacks {
		if stacks[i].Name == "browser" {
			browserStack = &stacks[i]
		}
	}
	if browserStack == nil || !browserStack.ConfigExists || !browserStack.Editable || browserStack.Source != "portainer" {
		t.Fatalf("expected resolved Portainer browser stack, got %+v", browserStack)
	}
	if browserStack.ConfigFile != filepath.Join(compose3, "docker-compose.yml") {
		t.Fatalf("unexpected resolved ConfigFile: %s", browserStack.ConfigFile)
	}

	cfg, err := sm.GetConfig(context.Background(), "homepage")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cfg.Content, "super-secret-env-value") || strings.Contains(cfg.Content, "top-secret-key") {
		t.Fatalf("env secret leaked in GetConfig output")
	}
}

func TestStackSaveConfigValidationBackupAndPermissions(t *testing.T) {
	dir := t.TempDir()
	wdir := filepath.Join(dir, "portainer/compose/2")
	bakDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(wdir, 0755); err != nil {
		t.Fatal(err)
	}
	origContent := "services:\n  redis:\n    image: redis:alpine\n"
	cfgFile := filepath.Join(wdir, "docker-compose.yml")
	if err := os.WriteFile(cfgFile, []byte(origContent), 0600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{
			"Id":"aaaaaaaaaaaa1111",
			"Names":["/searxng-redis"],
			"Image":"redis:alpine",
			"State":"running",
			"Status":"Up 2 days",
			"Labels":{
				"com.docker.compose.project":"searxng",
				"com.docker.compose.service":"redis",
				"com.docker.compose.project.working_dir":"` + wdir + `",
				"com.docker.compose.project.config_files":"` + cfgFile + `"
			},
			"Ports":[]
		}]`))
	}))
	defer srv.Close()

	origRT := srv.Client().Transport
	dc := &DockerClient{
		http: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = "http"
				cloned.URL.Host = strings.TrimPrefix(srv.URL, "http://")
				return origRT.RoundTrip(cloned)
			}),
		},
	}

	sm := NewStackManager(dc, bakDir, dir, nil)
	var validationCalls int
	var failValidation bool
	sm.composeRunner = func(ctx context.Context, workDir string, args []string, onLine func(string)) (string, error) {
		validationCalls++
		if failValidation {
			return "services.redis additional property 'bogus' not allowed", errors.New("exit status 1")
		}
		return "", nil
	}

	// 1. Unknown/path-traversal stack name rejected
	if _, err := sm.GetConfig(context.Background(), "../../etc/passwd"); err == nil {
		t.Fatalf("expected invalid stack name error")
	}

	// 2. Invalid YAML syntax rejected without touching disk
	if _, err := sm.SaveConfig(context.Background(), "searxng", "services:\n  redis:\n    [broken", false, false); err == nil {
		t.Fatalf("expected YAML syntax error")
	}

	// 3. Failed docker compose validation must leave original file untouched
	failValidation = true
	if _, err := sm.SaveConfig(context.Background(), "searxng", "services:\n  redis:\n    bogus: true\n", false, false); err == nil {
		t.Fatalf("expected compose validation error")
	}
	cur, _ := os.ReadFile(cfgFile)
	if string(cur) != origContent {
		t.Fatalf("failed validation modified original compose file!")
	}

	// 4. validateOnly must succeed without modifying disk or creating backups
	failValidation = false
	newContent := "services:\n  redis:\n    image: redis:7-alpine\n"
	resVal, err := sm.SaveConfig(context.Background(), "searxng", newContent, true, false)
	if err != nil || !resVal.Valid {
		t.Fatalf("validateOnly failed: res=%+v err=%v", resVal, err)
	}
	cur, _ = os.ReadFile(cfgFile)
	if string(cur) != origContent {
		t.Fatalf("validateOnly modified compose file!")
	}

	// 5. Real save must create backup, update file atomically, and preserve 0600 permissions
	resSave, err := sm.SaveConfig(context.Background(), "searxng", newContent, false, false)
	if err != nil || !resSave.OK || validationCalls < 2 {
		t.Fatalf("SaveConfig failed: res=%+v err=%v", resSave, err)
	}
	cur, _ = os.ReadFile(cfgFile)
	if string(cur) != newContent {
		t.Fatalf("expected updated compose file, got:\n%s", string(cur))
	}
	fi, _ := os.Stat(cfgFile)
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 permissions preserved, got %o", fi.Mode().Perm())
	}
	baks, _ := os.ReadDir(bakDir)
	if len(baks) != 1 || !strings.HasPrefix(baks[0].Name(), "stack-searxng-") {
		t.Fatalf("expected timestamped backup in %s, got %+v", bakDir, baks)
	}
}

func TestStackActionsAsyncJobConcurrencyAndComposeArgs(t *testing.T) {
	dir := t.TempDir()
	wdir := filepath.Join(dir, "arrstack_ssd")
	if err := os.MkdirAll(wdir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(wdir, "docker-compose.yml")
	if err := os.WriteFile(cfgFile, []byte("services:\n  gluetun:\n    image: qmcgaw/gluetun\n"), 0600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	runningCount := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		rc := runningCount
		mu.Unlock()
		st := "running"
		if rc == 0 {
			st = "exited"
		}
		_, _ = w.Write([]byte(`[{
			"Id":"bbbbbbbbbbbb2222",
			"Names":["/gluetun"],
			"Image":"qmcgaw/gluetun",
			"State":"` + st + `",
			"Status":"Up",
			"Labels":{
				"com.docker.compose.project":"arrstack_ssd",
				"com.docker.compose.service":"gluetun",
				"com.docker.compose.project.working_dir":"` + wdir + `",
				"com.docker.compose.project.config_files":"` + cfgFile + `"
			},
			"Ports":[]
		}]`))
	}))
	defer srv.Close()

	origRT := srv.Client().Transport
	dc := &DockerClient{
		http: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = "http"
				cloned.URL.Host = strings.TrimPrefix(srv.URL, "http://")
				return origRT.RoundTrip(cloned)
			}),
		},
	}

	var calls [][]string
	var callbackCalled string
	blockCh := make(chan struct{})
	startedCh := make(chan struct{})

	sm := NewStackManager(dc, filepath.Join(dir, "bak"), dir, func(stackName string, containers []StackContainer) {
		mu.Lock()
		callbackCalled = stackName
		mu.Unlock()
	})

	sm.composeRunner = func(ctx context.Context, workDir string, args []string, onLine func(string)) (string, error) {
		mu.Lock()
		cp := append([]string(nil), args...)
		calls = append(calls, cp)
		idx := len(calls)
		ch := blockCh
		mu.Unlock()
		if onLine != nil {
			onLine("step-" + strings.Join(args[len(args)-2:], " "))
		}
		if idx == 1 && ch != nil {
			select {
			case <-startedCh:
			default:
				close(startedCh)
			}
			<-ch
		}
		return "ok", nil
	}

	// Start pull-restart: blocks on step 1 so we can assert ErrStackBusy on concurrent action
	job, err := sm.StartAction(context.Background(), "arrstack_ssd", "pull-restart")
	if err != nil {
		t.Fatalf("StartAction pull-restart: %v", err)
	}
	<-startedCh

	if _, err := sm.StartAction(context.Background(), "arrstack_ssd", "restart"); !errors.Is(err, ErrStackBusy) {
		t.Fatalf("expected ErrStackBusy during concurrent stack action, got %v", err)
	}

	mu.Lock()
	chToClose := blockCh
	blockCh = nil
	mu.Unlock()
	close(chToClose)

	// Poll until job completes
	var doneJob StackJob
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, ok := sm.GetJob(job.ID)
		if ok && j.Status != "running" {
			doneJob = j
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if doneJob.Status != "done" || !strings.Contains(doneJob.Output, "Completed") {
		t.Fatalf("expected completed pull-restart job, got %+v", doneJob)
	}

	mu.Lock()
	if callbackCalled != "arrstack_ssd" {
		t.Fatalf("expected onActionComplete for arrstack_ssd, got %q", callbackCalled)
	}
	wantStep1 := []string{"--project-name", "arrstack_ssd", "--project-directory", wdir, "-f", cfgFile, "pull"}
	wantStep2 := []string{"--project-name", "arrstack_ssd", "--project-directory", wdir, "-f", cfgFile, "up", "-d"}
	if len(calls) != 2 || !reflect.DeepEqual(calls[0], wantStep1) || !reflect.DeepEqual(calls[1], wantStep2) {
		t.Fatalf("unexpected pull-restart compose args: %+v", calls)
	}
	calls = nil
	mu.Unlock()

	// Test stopped-stack restart uses `up -d --no-recreate`
	mu.Lock()
	runningCount = 0
	mu.Unlock()
	job2, err := sm.StartAction(context.Background(), "arrstack_ssd", "restart")
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, ok := sm.GetJob(job2.ID)
		if ok && j.Status != "running" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	wantStoppedRestart := []string{"--project-name", "arrstack_ssd", "--project-directory", wdir, "-f", cfgFile, "up", "-d", "--no-recreate"}
	if len(calls) != 1 || !reflect.DeepEqual(calls[0], wantStoppedRestart) {
		t.Fatalf("expected stopped restart to run up -d --no-recreate, got %+v", calls)
	}
	mu.Unlock()
}

func TestPruneBackupsKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"stack-arrstack-20261201-010000.yml.bak",
		"stack-arrstack-20261201-020000.yml.bak",
		"stack-arrstack-20261201-030000.yml.bak",
		"stack-arrstack-20261201-040000.yml.bak",
		"stack-arrstack-20261201-050000.yml.bak",
		"stack-immich-20261201-010000.yml.bak",
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	pruneBackups(dir, "stack-arrstack-", 2)

	if _, err := os.Stat(filepath.Join(dir, "stack-arrstack-20261201-050000.yml.bak")); err != nil {
		t.Fatalf("newest backup should be kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "stack-arrstack-20261201-040000.yml.bak")); err != nil {
		t.Fatalf("second newest backup should be kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "stack-arrstack-20261201-030000.yml.bak")); !os.IsNotExist(err) {
		t.Fatalf("older backup beyond keepMax should be pruned")
	}
	if _, err := os.Stat(filepath.Join(dir, "stack-immich-20261201-010000.yml.bak")); err != nil {
		t.Fatalf("unrelated stack backup must remain untouched: %v", err)
	}
}

func TestStackOrderedRestartForServiceNetworkMode(t *testing.T) {
	dir := t.TempDir()
	wdir := filepath.Join(dir, "arrstack_ssd")
	if err := os.MkdirAll(wdir, 0755); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(wdir, "docker-compose.yml")
	composeYAML := `services:
  gluetun:
    image: qmcgaw/gluetun
    container_name: gluetun
  sonarr:
    image: lscr.io/linuxserver/sonarr
    container_name: sonarr
    network_mode: service:gluetun
  radarr:
    image: lscr.io/linuxserver/radarr
    container_name: radarr
    network_mode: service:gluetun
  jellyfin:
    image: lscr.io/linuxserver/jellyfin
    container_name: jellyfin
`
	if err := os.WriteFile(cfgFile, []byte(composeYAML), 0600); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/containers/json":
			_, _ = w.Write([]byte(`[
				{"Id":"g1","Names":["/gluetun"],"Image":"qmcgaw/gluetun","State":"running","Status":"Up 1h","Labels":{"com.docker.compose.project":"arrstack_ssd","com.docker.compose.service":"gluetun","com.docker.compose.project.working_dir":"` + wdir + `","com.docker.compose.project.config_files":"` + cfgFile + `"},"Ports":[]},
				{"Id":"s1","Names":["/sonarr"],"Image":"sonarr","State":"running","Status":"Up 1h","Labels":{"com.docker.compose.project":"arrstack_ssd","com.docker.compose.service":"sonarr","com.docker.compose.project.working_dir":"` + wdir + `","com.docker.compose.project.config_files":"` + cfgFile + `"},"Ports":[]},
				{"Id":"r1","Names":["/radarr"],"Image":"radarr","State":"running","Status":"Up 1h","Labels":{"com.docker.compose.project":"arrstack_ssd","com.docker.compose.service":"radarr","com.docker.compose.project.working_dir":"` + wdir + `","com.docker.compose.project.config_files":"` + cfgFile + `"},"Ports":[]},
				{"Id":"j1","Names":["/jellyfin"],"Image":"jellyfin","State":"running","Status":"Up 1h","Labels":{"com.docker.compose.project":"arrstack_ssd","com.docker.compose.service":"jellyfin","com.docker.compose.project.working_dir":"` + wdir + `","com.docker.compose.project.config_files":"` + cfgFile + `"},"Ports":[]}
			]`))
		case "/containers/gluetun/json":
			_, _ = w.Write([]byte(`{"Id":"g1","Name":"/gluetun","State":{"Running":true,"Health":{"Status":"healthy"}},"HostConfig":{"NetworkMode":"arrstack_ssd_default"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	origRT := srv.Client().Transport
	dc := &DockerClient{
		http: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = "http"
				cloned.URL.Host = strings.TrimPrefix(srv.URL, "http://")
				return origRT.RoundTrip(cloned)
			}),
		},
		waitPollInterval: 5 * time.Millisecond,
	}
	sm := NewStackManager(dc, filepath.Join(dir, "backups"), filepath.Join(dir, "portainer"), nil)

	var mu sync.Mutex
	var calls [][]string
	sm.composeRunner = func(ctx context.Context, workDir string, args []string, onLine func(string)) (string, error) {
		mu.Lock()
		calls = append(calls, append([]string{}, args...))
		mu.Unlock()
		return "ok", nil
	}

	job, err := sm.StartAction(context.Background(), "arrstack_ssd", "restart")
	if err != nil {
		t.Fatalf("StartAction ordered restart: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, ok := sm.GetJob(job.ID)
		if ok && j.Status != "running" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("expected 2 ordered compose restart calls, got %d (%+v)", len(calls), calls)
	}
	wantStep1 := []string{"--project-name", "arrstack_ssd", "--project-directory", wdir, "-f", cfgFile, "restart", "-t", "20", "gluetun"}
	wantStep2 := []string{"--project-name", "arrstack_ssd", "--project-directory", wdir, "-f", cfgFile, "restart", "-t", "20", "jellyfin", "radarr", "sonarr"}
	if !reflect.DeepEqual(calls[0], wantStep1) {
		t.Fatalf("step 1 mismatch:\ngot:  %v\nwant: %v", calls[0], wantStep1)
	}
	if !reflect.DeepEqual(calls[1], wantStep2) {
		t.Fatalf("step 2 mismatch:\ngot:  %v\nwant: %v", calls[1], wantStep2)
	}
}
