package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFindNetNSDependentsAndCascadeRestart(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	gluetunInspects := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/containers/json":
			_, _ = w.Write([]byte(`[
				{"Id":"0f401c2d385a1ecb52521738b6b37e84d719da5f0a4620bae5a3e5db52cbd019","Names":["/gluetun"],"Image":"qmcgaw/gluetun","State":"running","Status":"Up 1h","Labels":{},"Ports":[]},
				{"Id":"111111111111","Names":["/sonarr"],"Image":"lscr.io/linuxserver/sonarr","State":"running","Status":"Up 1h","Labels":{},"Ports":[]},
				{"Id":"222222222222","Names":["/radarr"],"Image":"lscr.io/linuxserver/radarr","State":"running","Status":"Up 1h","Labels":{},"Ports":[]},
				{"Id":"333333333333","Names":["/jellyfin"],"Image":"lscr.io/linuxserver/jellyfin","State":"running","Status":"Up 1h","Labels":{},"Ports":[]}
			]`))
		case r.Method == http.MethodGet && r.URL.Path == "/containers/gluetun/json":
			mu.Lock()
			gluetunInspects++
			n := gluetunInspects
			mu.Unlock()
			health := "starting"
			if n >= 3 {
				health = "healthy"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":   "0f401c2d385a1ecb52521738b6b37e84d719da5f0a4620bae5a3e5db52cbd019",
				"Name": "/gluetun",
				"State": map[string]any{
					"Running": true,
					"Health":  map[string]any{"Status": health},
				},
				"HostConfig": map[string]any{"NetworkMode": "arrstack_ssd_default"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/containers/sonarr/json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":         "111111111111",
				"Name":       "/sonarr",
				"State":      map[string]any{"Running": true},
				"HostConfig": map[string]any{"NetworkMode": "container:0f401c2d385a1ecb52521738b6b37e84d719da5f0a4620bae5a3e5db52cbd019"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/containers/radarr/json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":         "222222222222",
				"Name":       "/radarr",
				"State":      map[string]any{"Running": true},
				"HostConfig": map[string]any{"NetworkMode": "container:0f401c2d385a"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/containers/jellyfin/json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":         "333333333333",
				"Name":       "/jellyfin",
				"State":      map[string]any{"Running": true},
				"HostConfig": map[string]any{"NetworkMode": "bridge"},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/restart"):
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/containers/"), "/")
			mu.Lock()
			actions = append(actions, parts[0])
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dc := &DockerClient{
		http: &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
				},
			},
			Timeout: 5 * time.Second,
		},
		waitPollInterval: 5 * time.Millisecond,
	}

	deps, err := dc.ContainerActionWithDependents(context.Background(), "gluetun", "restart")
	if err != nil {
		t.Fatalf("ContainerActionWithDependents: %v", err)
	}
	wantDeps := []string{"radarr", "sonarr"}
	if !reflect.DeepEqual(deps, wantDeps) {
		t.Fatalf("expected dependents %v, got %v", wantDeps, deps)
	}
	wantActions := []string{"gluetun", "radarr", "sonarr"}
	if !reflect.DeepEqual(actions, wantActions) {
		t.Fatalf("expected restart order %v, got %v", wantActions, actions)
	}
}
