package main

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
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

type fakeNetTimeoutErr struct{}

func (fakeNetTimeoutErr) Error() string   { return "i/o timeout" }
func (fakeNetTimeoutErr) Timeout() bool   { return true }
func (fakeNetTimeoutErr) Temporary() bool { return true }

func TestReverseProxyErrorHandlingAndStaleDockerCache(t *testing.T) {
	var logs []string
	logf := func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	}

	// 1. context.Canceled must NOT log or emit 502
	reqCancel := httptest.NewRequest(http.MethodGet, "/api/services/proxy", nil)
	recCancel := httptest.NewRecorder()
	handleReverseProxyError(recCancel, reqCancel, context.Canceled, logf)
	if len(logs) != 0 {
		t.Fatalf("expected 0 logs on context.Canceled, got %v", logs)
	}

	// 2. Timeout error returns 504 Gateway Timeout
	reqTO := httptest.NewRequest(http.MethodGet, "/api/services/proxy", nil)
	recTO := httptest.NewRecorder()
	var netErr net.Error = fakeNetTimeoutErr{}
	handleReverseProxyError(recTO, reqTO, netErr, logf)
	if recTO.Code != http.StatusGatewayTimeout || len(logs) != 1 {
		t.Fatalf("expected 504 + 1 log, got code=%d logs=%v", recTO.Code, logs)
	}

	// 3. Other dial error returns 502 Bad Gateway
	reqDial := httptest.NewRequest(http.MethodGet, "/api/services", nil)
	recDial := httptest.NewRecorder()
	handleReverseProxyError(recDial, reqDial, errors.New("connection refused"), logf)
	if recDial.Code != http.StatusBadGateway || len(logs) != 2 {
		t.Fatalf("expected 502 + 2 logs, got code=%d logs=%v", recDial.Code, logs)
	}

	// 4. dockerProxyCache serves STALE entry when expired <60s and upstream fails
	var failUpstream atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			hj, ok := w.(http.Hijacker)
			if ok {
				conn, _, err := hj.Hijack()
				if err == nil {
					_ = conn.Close()
					return
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stats":{"jellyfin":{"cpu":1.0}}}`))
	}))
	defer upstream.Close()

	u, _ := url.Parse(upstream.URL)
	cache := newDockerProxyCache(u, upstream.Client().Transport)

	req1 := httptest.NewRequest(http.MethodGet, "http://192.168.1.100:3006/api/docker/stats", nil)
	rec1 := httptest.NewRecorder()
	cache.Serve(rec1, req1, 50*time.Millisecond)
	if rec1.Code != 200 || rec1.Header().Get("X-CasaVault-Cache") != "MISS" {
		t.Fatalf("expected initial 200 MISS, got %d %q", rec1.Code, rec1.Header().Get("X-CasaVault-Cache"))
	}

	// Expire entry (<60s stale) and break upstream
	time.Sleep(80 * time.Millisecond)
	failUpstream.Store(true)

	req2 := httptest.NewRequest(http.MethodGet, "http://192.168.1.100:3006/api/docker/stats", nil)
	rec2 := httptest.NewRecorder()
	cache.Serve(rec2, req2, 50*time.Millisecond)
	if rec2.Code != 200 || rec2.Header().Get("X-CasaVault-Cache") != "STALE" || !strings.Contains(rec2.Body.String(), "jellyfin") {
		t.Fatalf("expected 200 STALE fallback, got code=%d hdr=%q body=%q", rec2.Code, rec2.Header().Get("X-CasaVault-Cache"), rec2.Body.String())
	}
}
