package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSeerrDeepRequestsAndEditApprove(t *testing.T) {
	var putBody map[string]any
	approvedID := ""
	deletedID := ""

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "test-seerr-key" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/radarr":
			_, _ = w.Write([]byte(`[{"id":0,"name":"arr_stack","is4k":false,"isDefault":true,"activeProfileId":4,"activeDirectory":"/data/Movies"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/radarr/0":
			_, _ = w.Write([]byte(`{"profiles":[{"id":4,"name":"HD-1080p"},{"id":5,"name":"Ultra-HD"}],"rootFolders":[{"path":"/data/Movies/English"},{"path":"/data/Movies/Hindi"}],"tags":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/sonarr":
			_, _ = w.Write([]byte(`[{"id":0,"name":"sonarr","is4k":false,"isDefault":true,"activeProfileId":4,"activeDirectory":"/data/TV-Shows","activeAnimeDirectory":"/data/Anime/Series","activeAnimeProfileId":4}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/sonarr/0":
			_, _ = w.Write([]byte(`{"profiles":[{"id":4,"name":"HD-1080p"}],"rootFolders":[{"path":"/data/TV-Shows"},{"path":"/data/Anime/Series"}],"tags":[{"id":1,"label":"anime"}],"languageProfiles":null}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/request/count":
			_, _ = w.Write([]byte(`{"pending":2,"approved":10,"processing":1,"available":50,"declined":3,"total":66}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/request":
			_, _ = w.Write([]byte(`{"results":[
				{"id":10,"status":1,"type":"movie","is4k":false,"serverId":0,"profileId":4,"rootFolder":"/data/Movies","tags":[],"seasons":[],"createdAt":"2026-11-28T10:00:00Z","media":{"tmdbId":123,"mediaType":"movie","status":2},"requestedBy":{"displayName":"Alex"}},
				{"id":11,"status":1,"type":"tv","is4k":false,"serverId":0,"profileId":4,"rootFolder":"/data/TV-Shows","tags":[1],"seasons":[{"seasonNumber":1}],"createdAt":"2026-11-28T11:00:00Z","media":{"tmdbId":456,"mediaType":"tv","status":2},"requestedBy":{"username":"Sam"}}
			]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/movie/123":
			_, _ = w.Write([]byte(`{"title":"Dune","releaseDate":"2024-03-01"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tv/456":
			_, _ = w.Write([]byte(`{"name":"Frieren","firstAirDate":"2023-09-29","seasons":[{"seasonNumber":0},{"seasonNumber":1},{"seasonNumber":2}]}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/request/"):
			_ = json.NewDecoder(r.Body).Decode(&putBody)
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/approve"):
			approvedID = r.URL.Path
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/request/"):
			deletedID = r.URL.Path
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	ac := NewAppController(&AppConfig{Values: map[string]string{"JELLYSEERR_API_KEY": "test-seerr-key"}}, nil)
	ac.seerrBaseURL = srv.URL

	ov, err := ac.SeerrRequests(context.Background(), "pending", 25)
	if err != nil {
		t.Fatalf("SeerrRequests: %v", err)
	}
	if ov.Counts.Pending != 2 || len(ov.Requests) != 2 {
		t.Fatalf("unexpected overview counts/reqs: %+v", ov)
	}
	if len(ov.RadarrServers) != 1 || len(ov.RadarrServers[0].RootFolders) != 2 {
		t.Fatalf("unexpected radarr servers: %+v", ov.RadarrServers)
	}
	if len(ov.SonarrServers) != 1 || len(ov.SonarrServers[0].Tags) != 1 || ov.SonarrServers[0].Tags[0].Label != "anime" {
		t.Fatalf("unexpected sonarr servers: %+v", ov.SonarrServers)
	}
	if ov.Requests[1].Title != "Frieren" || len(ov.Requests[1].AllSeasons) != 2 {
		t.Fatalf("expected Frieren with 2 non-zero seasons, got %+v", ov.Requests[1])
	}

	// Edit movie root folder & quality + Approve
	msg, err := ac.SeerrEdit(context.Background(), SeerrEditReq{
		ID:           10,
		MediaType:    "movie",
		ServerID:     0,
		ProfileID:    5,
		RootFolder:   "/data/Movies/Hindi",
		Tags:         []int{},
		ApproveAfter: true,
	})
	if err != nil {
		t.Fatalf("SeerrEdit movie: %v", err)
	}
	if !strings.Contains(msg, "/data/Movies/Hindi") || !strings.Contains(msg, "approved") {
		t.Fatalf("unexpected msg: %s", msg)
	}
	if putBody["rootFolder"] != "/data/Movies/Hindi" || putBody["profileId"] != float64(5) || putBody["mediaType"] != "movie" {
		t.Fatalf("unexpected PUT payload: %+v", putBody)
	}
	if approvedID != "/api/v1/request/10/approve" {
		t.Fatalf("expected approve call for #10, got %q", approvedID)
	}

	// TV request with empty seasons must be rejected
	if _, err := ac.SeerrEdit(context.Background(), SeerrEditReq{
		ID: 11, MediaType: "tv", ServerID: 0, ProfileID: 4, RootFolder: "/data/Anime/Series",
	}); err == nil {
		t.Fatalf("expected error for TV request without seasons")
	}

	// Delete request
	if err := ac.SeerrRespond(context.Background(), 12, "delete"); err != nil {
		t.Fatalf("SeerrRespond delete: %v", err)
	}
	if deletedID != "/api/v1/request/12" {
		t.Fatalf("expected DELETE /api/v1/request/12, got %q", deletedID)
	}
}

func TestQBitDeepControlsAndQueuePriority(t *testing.T) {
	hash1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hash5 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		calls = append(calls, r.URL.Path+"?"+r.Form.Encode())
		switch r.URL.Path {
		case "/api/v2/transfer/info":
			_, _ = w.Write([]byte(`{"dl_info_speed":5242880,"up_info_speed":1048576,"dl_rate_limit":10485760,"up_rate_limit":5242880,"connection_status":"connected"}`))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.3.0"))
		case "/api/v2/transfer/speedLimitsMode":
			_, _ = w.Write([]byte("0"))
		case "/api/v2/app/preferences":
			_, _ = w.Write([]byte(`{"queueing_enabled":true,"max_active_downloads":3,"max_active_uploads":12,"max_active_torrents":17}`))
		case "/api/v2/torrents/categories":
			_, _ = w.Write([]byte(`{"anime":{},"movies":{},"tv-shows":{}}`))
		case "/api/v2/torrents/info":
			if r.URL.Query().Get("hashes") == hash5 {
				_, _ = w.Write([]byte(`[{"hash":"` + hash5 + `","name":"Queued #5","state":"queuedDL","priority":5}]`))
				return
			}
			_, _ = w.Write([]byte(`[
				{"hash":"` + hash5 + `","name":"Queued #5","state":"queuedDL","priority":5,"progress":0.1,"size":1000,"category":"anime"},
				{"hash":"` + hash1 + `","name":"Active #1","state":"downloading","priority":1,"progress":0.5,"dlspeed":5242880,"size":2000,"category":"movies"}
			]`))
		default:
			w.WriteHeader(200)
		}
	}))
	defer srv.Close()

	ac := NewAppController(&AppConfig{Values: map[string]string{"QBIT_USER": "u", "QBIT_PASS": "p"}}, nil)
	ac.qbitBaseURL = srv.URL

	sum := ac.QBitSummary(context.Background())
	if !sum.Connected || sum.Version != "v5.3.0" || !sum.QueueingEnabled || sum.MaxActiveDownloads != 3 {
		t.Fatalf("unexpected QBitSummary: %+v", sum)
	}
	if len(sum.Categories) != 3 || sum.Torrents[0].Priority != 1 || sum.Torrents[1].Priority != 5 {
		t.Fatalf("expected priority-ordered torrents and 3 categories: %+v", sum)
	}

	// Move #5 -> #2: optimal path is topPrio + 1 decreasePrio!
	calls = nil
	msg, err := ac.QBitAction(context.Background(), QBitActionReq{Action: "set-prio", Hash: hash5, TargetPriority: 2})
	if err != nil {
		t.Fatalf("set-prio: %v", err)
	}
	if !strings.Contains(msg, "#5") || !strings.Contains(msg, "#2") {
		t.Fatalf("unexpected set-prio msg: %s", msg)
	}
	joined := strings.Join(calls, " | ")
	if !strings.Contains(joined, "/api/v2/torrents/topPrio") || !strings.Contains(joined, "/api/v2/torrents/decreasePrio") {
		t.Fatalf("expected topPrio + decreasePrio path, got: %s", joined)
	}

	// Reject invalid hash
	if _, err := ac.QBitAction(context.Background(), QBitActionReq{Action: "top-prio", Hash: "bad-hash!"}); err == nil {
		t.Fatalf("expected invalid hash error")
	}

	// Force start, limits, category, delete
	tr := true
	lim := int64(2097152)
	if _, err := ac.QBitAction(context.Background(), QBitActionReq{Action: "force-start", Hash: hash1, Value: &tr}); err != nil {
		t.Fatalf("force-start: %v", err)
	}
	if _, err := ac.QBitAction(context.Background(), QBitActionReq{Action: "set-limits", Hash: hash1, DLLimit: &lim}); err != nil {
		t.Fatalf("set-limits: %v", err)
	}
	if _, err := ac.QBitAction(context.Background(), QBitActionReq{Action: "set-category", Hash: hash1, Category: "anime"}); err != nil {
		t.Fatalf("set-category: %v", err)
	}
	if _, err := ac.QBitAction(context.Background(), QBitActionReq{Action: "delete", Hash: hash1, DeleteFiles: true}); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestJellyfinScheduledTasksAndActions(t *testing.T) {
	started := ""
	stopped := ""

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "jf-secret-key") {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/ScheduledTasks":
			_, _ = w.Write([]byte(`[
				{"Id":"t2","Name":"Optimize database","Category":"Maintenance","Description":"Optimizes SQLite","State":"Idle","LastExecutionResult":{"StartTimeUtc":"2026-11-28T10:00:00Z","EndTimeUtc":"2026-11-28T10:00:04.5Z","Status":"Completed"}},
				{"Id":"t1","Name":"Scan Media Library","Category":"Library","Description":"Scans libraries","State":"Running","CurrentProgressPercentage":42.5}
			]`))
		case r.Method == http.MethodPost && r.URL.Path == "/ScheduledTasks/Running/t2":
			started = "t2"
			w.WriteHeader(204)
		case r.Method == http.MethodDelete && r.URL.Path == "/ScheduledTasks/Running/t1":
			stopped = "t1"
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	ac := NewAppController(&AppConfig{Values: map[string]string{"JELLYFIN_API_KEY": "jf-secret-key"}}, nil)
	ac.jellyfinBaseURL = srv.URL

	tasks, err := ac.JellyfinTasks(context.Background())
	if err != nil {
		t.Fatalf("JellyfinTasks: %v", err)
	}
	if len(tasks) != 2 || tasks[0].Category != "Library" || tasks[0].State != "Running" || tasks[0].Progress == nil || *tasks[0].Progress != 42.5 {
		t.Fatalf("unexpected tasks sorting/parsing: %+v", tasks)
	}
	if tasks[1].LastDurationSec < 4.4 || tasks[1].LastDurationSec > 4.6 {
		t.Fatalf("expected ~4.5s duration, got %v", tasks[1].LastDurationSec)
	}

	if _, err := ac.JellyfinTaskAction(context.Background(), "t2", "start"); err != nil || started != "t2" {
		t.Fatalf("task start failed: err=%v started=%q", err, started)
	}
	if _, err := ac.JellyfinTaskAction(context.Background(), "t1", "stop"); err != nil || stopped != "t1" {
		t.Fatalf("task stop failed: err=%v stopped=%q", err, stopped)
	}
	if _, err := ac.JellyfinTaskAction(context.Background(), "../bad", "start"); err == nil {
		t.Fatalf("expected invalid task ID rejection")
	}
}

func TestSeerrAndJellyfinCachingAndInvalidation(t *testing.T) {
	seerrReqHits := 0
	seerrSrvHits := 0
	jfTasksHits := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/radarr":
			seerrSrvHits++
			_, _ = w.Write([]byte(`[{"id":0,"name":"radarr","is4k":false,"isDefault":true,"activeProfileId":4,"activeDirectory":"/movies"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/radarr/0":
			_, _ = w.Write([]byte(`{"profiles":[{"id":4,"name":"1080p"}],"rootFolders":[{"path":"/movies"}],"tags":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/sonarr":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/request/count":
			_, _ = w.Write([]byte(`{"pending":1,"total":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/request":
			seerrReqHits++
			_, _ = w.Write([]byte(`{"results":[{"id":1,"status":1,"type":"movie","serverId":0,"profileId":4,"rootFolder":"/movies","tags":[],"seasons":[],"media":{"tmdbId":99,"mediaType":"movie","status":2},"requestedBy":{"username":"alice"}}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/movie/99":
			_, _ = w.Write([]byte(`{"title":"Arrival","releaseDate":"2016-11-11"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/request/1/approve":
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/ScheduledTasks":
			jfTasksHits++
			_, _ = w.Write([]byte(`[{"Id":"t1","Name":"Scan","Category":"Library","State":"Idle"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/ScheduledTasks/Running/t1":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	ac := NewAppController(&AppConfig{Values: map[string]string{
		"JELLYSEERR_API_KEY": "k1",
		"JELLYFIN_API_KEY":   "k2",
	}}, nil)
	ac.seerrBaseURL = srv.URL
	ac.jellyfinBaseURL = srv.URL

	if _, err := ac.SeerrRequests(context.Background(), "pending", 25); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.SeerrRequests(context.Background(), "pending", 25); err != nil {
		t.Fatal(err)
	}
	if seerrReqHits != 1 || seerrSrvHits != 1 {
		t.Fatalf("expected cached Seerr overview+servers (1, 1), got req=%d srv=%d", seerrReqHits, seerrSrvHits)
	}

	if err := ac.SeerrRespond(context.Background(), 1, "approve"); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.SeerrRequests(context.Background(), "pending", 25); err != nil {
		t.Fatal(err)
	}
	if seerrReqHits != 2 || seerrSrvHits != 1 {
		t.Fatalf("expected overview refresh (req=2) while servers stay cached (srv=1), got req=%d srv=%d", seerrReqHits, seerrSrvHits)
	}

	if _, err := ac.JellyfinTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.JellyfinTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	if jfTasksHits != 1 {
		t.Fatalf("expected cached Jellyfin tasks (1), got %d", jfTasksHits)
	}
	if _, err := ac.JellyfinTaskAction(context.Background(), "t1", "start"); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.JellyfinTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	if jfTasksHits != 2 {
		t.Fatalf("expected Jellyfin tasks cache invalidation after start (2), got %d", jfTasksHits)
	}
}
