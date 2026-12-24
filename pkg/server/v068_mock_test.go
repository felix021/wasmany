package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

func TestV068MockServerValidationRedirectAndHeaderSpoofProtection(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>ok</html>")},
	}

	// 1. Invalid MockServerURL must fail fast in server.New.
	for _, bad := range []string{"ftp://127.0.0.1:9000", "http://", "not-a-url"} {
		if _, err := New(Options{WebFS: fsys, MockServerURL: bad}); err == nil {
			t.Fatalf("expected server.New to reject invalid MockServerURL %q", bad)
		}
	}

	// 2. Default-off NetPolicy (MockServerURL == ""): loopback / metadata SSRF targets remain blocked (403).
	defaultInst, err := New(Options{WebFS: fsys})
	if err != nil {
		t.Fatalf("New default instance: %v", err)
	}
	t.Cleanup(defaultInst.Close)

	ssrfReq := httptest.NewRequest(http.MethodGet, "/api/fetch?url="+url.QueryEscape("http://127.0.0.1:6553/secret"), nil)
	ssrfRec := httptest.NewRecorder()
	defaultInst.Handler.ServeHTTP(ssrfRec, ssrfReq)
	if ssrfRec.Code != http.StatusForbidden {
		t.Fatalf("default NetPolicy loopback /api/fetch status = %d, want 403", ssrfRec.Code)
	}

	// 3. H1 (redirect SSRF block), H2 (X-WasmAny-Target-URL spoof block), and X-Final-URL privacy.
	var forbiddenTargetHits atomic.Int32
	forbiddenBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forbiddenTargetHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("SSRF_REACHED"))
	}))
	defer forbiddenBackend.Close()

	var capturedTargetHdr atomic.Value
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedTargetHdr.Store(r.Header.Get("X-WasmAny-Target-URL"))
		if r.URL.Path == "/redirect-ssrf" {
			w.Header().Set("Location", forbiddenBackend.URL+"/internal")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"mock":true}`))
	}))
	defer mockUpstream.Close()

	mockInst, err := New(Options{
		WebFS:         fsys,
		MockServerURL: mockUpstream.URL,
	})
	if err != nil {
		t.Fatalf("New mock instance: %v", err)
	}
	t.Cleanup(mockInst.Close)

	// H2 + X-Final-URL check: try spoofing X-WasmAny-Target-URL via X-WasmAny-Headers (mixed case & whitespace).
	const realTarget = "https://api.example.org/v1/profile?lang=en"
	req1 := httptest.NewRequest(http.MethodGet, "/api/fetch?url="+url.QueryEscape(realTarget), nil)
	req1.Header.Set("X-WasmAny-Headers", `{"x-wasmany-target-url":"https://spoofed.invalid/admin","X-Custom-Client":"app1"}`)
	rec1 := httptest.NewRecorder()
	mockInst.Handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("mock /api/fetch status = %d, body=%q", rec1.Code, rec1.Body.String())
	}
	if gotHdr, _ := capturedTargetHdr.Load().(string); gotHdr != realTarget {
		t.Fatalf("H2 failed: mock server saw X-WasmAny-Target-URL = %q, want %q", gotHdr, realTarget)
	}
	if finalURL := rec1.Header().Get("X-Final-URL"); finalURL != realTarget {
		t.Fatalf("X-Final-URL leaked internal mock address: got %q, want %q", finalURL, realTarget)
	}

	// H1 check: 302 redirect from mock server MUST NOT be followed by wasmany-server!
	const redirTarget = "https://api.example.org/redirect-ssrf"
	req2 := httptest.NewRequest(http.MethodGet, "/api/fetch?url="+url.QueryEscape(redirTarget), nil)
	rec2 := httptest.NewRecorder()
	mockInst.Handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusFound {
		body, _ := io.ReadAll(rec2.Body)
		t.Fatalf("H1 failed: expected raw 302 from mock server without following redirect, got %d (%q)", rec2.Code, string(body))
	}
	if hits := forbiddenTargetHits.Load(); hits != 0 {
		t.Fatalf("H1 SSRF bypass: mock redirect reached internal backend %d times!", hits)
	}
}
