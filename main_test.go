package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func TestDockerProxyCacheCoalescingAndInvalidation(t *testing.T) {
	var hits atomic.Int32
	var return503 atomic.Bool
	payload := `{"stats":{"jellyfin":{"cpu":1.5,"mem":128000000},"sonarr":{"cpu":0.2,"mem":64000000}}}` + strings.Repeat(" ", 600)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			time.Sleep(50 * time.Millisecond)
		}
		if return503.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"down"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer upstream.Close()

	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	cache := newDockerProxyCache(u, upstream.Client().Transport)

	// 1. Concurrent first calls coalesce to 1 upstream request
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "http://192.168.1.100:3006/api/docker/stats?server=", nil)
			rec := httptest.NewRecorder()
			cache.Serve(rec, req, 20*time.Second)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "jellyfin") {
				t.Errorf("unexpected response code=%d body=%q", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced upstream hit, got %d", got)
	}

	// 2. Cached hit with gzip returns compressed JSON cleanly
	reqGz := httptest.NewRequest(http.MethodGet, "http://192.168.1.100:3006/api/docker/stats?server=", nil)
	reqGz.Header.Set("Accept-Encoding", "gzip, deflate")
	recGz := httptest.NewRecorder()
	cache.Serve(recGz, reqGz, 20*time.Second)
	if recGz.Header().Get("X-CasaVault-Cache") != "HIT" || recGz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected HIT + gzip, got headers=%v", recGz.Header())
	}
	gr, err := gzip.NewReader(recGz.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	dec, _ := io.ReadAll(gr)
	_ = gr.Close()
	if string(dec) != payload {
		t.Fatalf("decoded gzip mismatch")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected cached hit without upstream call, got %d", got)
	}

	// 3. Invalidate forces upstream refresh
	cache.Invalidate()
	req2 := httptest.NewRequest(http.MethodGet, "http://192.168.1.100:3006/api/docker/stats?server=", nil)
	rec2 := httptest.NewRecorder()
	cache.Serve(rec2, req2, 20*time.Second)
	if rec2.Header().Get("X-CasaVault-Cache") != "MISS" || hits.Load() != 2 {
		t.Fatalf("expected MISS and hit count 2, got hdr=%q hits=%d", rec2.Header().Get("X-CasaVault-Cache"), hits.Load())
	}

	// 4. Non-200 response must NEVER be cached
	cache.Invalidate()
	return503.Store(true)
	for i := 0; i < 2; i++ {
		reqErr := httptest.NewRequest(http.MethodGet, "http://192.168.1.100:3006/api/docker/stats?server=", nil)
		recErr := httptest.NewRecorder()
		cache.Serve(recErr, reqErr, 20*time.Second)
		if recErr.Code != 503 {
			t.Fatalf("expected 503, got %d", recErr.Code)
		}
	}
	if hits.Load() != 4 {
		t.Fatalf("expected 503 not to be cached (4 total upstream hits), got %d", hits.Load())
	}
}

func TestEmbeddedAssetsGzipAndETag304(t *testing.T) {
	bodyJS := "console.log('casavault');\n" + strings.Repeat("var x = 1;\n", 150)
	fsys := fstest.MapFS{
		"admin-inject.js": &fstest.MapFile{Data: []byte(bodyJS)},
	}
	assets, err := buildEmbeddedAssets(fsys)
	if err != nil {
		t.Fatalf("buildEmbeddedAssets: %v", err)
	}
	handler := serveEmbeddedAssets(assets)

	// 1. Gzip request
	r1 := httptest.NewRequest(http.MethodGet, "/ctrl/static/admin-inject.js?v=10", nil)
	r1.Header.Set("Accept-Encoding", "gzip")
	w1 := httptest.NewRecorder()
	handler(w1, r1)
	if w1.Code != 200 || w1.Header().Get("Content-Encoding") != "gzip" || w1.Header().Get("ETag") == "" {
		t.Fatalf("expected 200 + gzip + ETag, got code=%d headers=%v", w1.Code, w1.Header())
	}
	etag := w1.Header().Get("ETag")
	gr, err := gzip.NewReader(w1.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	decoded, _ := io.ReadAll(gr)
	_ = gr.Close()
	if string(decoded) != bodyJS {
		t.Fatalf("decoded JS mismatch")
	}

	// 2. Conditional If-None-Match -> 304 Not Modified
	r2 := httptest.NewRequest(http.MethodGet, "/ctrl/static/admin-inject.js?v=10", nil)
	r2.Header.Set("If-None-Match", etag)
	r2.Header.Set("Accept-Encoding", "gzip")
	w2 := httptest.NewRecorder()
	handler(w2, r2)
	if w2.Code != http.StatusNotModified || w2.Body.Len() != 0 {
		t.Fatalf("expected 304 empty body, got code=%d len=%d", w2.Code, w2.Body.Len())
	}

	// 3. Uncompressed client gets raw JS
	r3 := httptest.NewRequest(http.MethodGet, "/ctrl/static/admin-inject.js?v=10", nil)
	w3 := httptest.NewRecorder()
	handler(w3, r3)
	if w3.Code != 200 || w3.Header().Get("Content-Encoding") != "" || w3.Body.String() != bodyJS {
		t.Fatalf("expected raw 200 response, got code=%d enc=%q", w3.Code, w3.Header().Get("Content-Encoding"))
	}
}
