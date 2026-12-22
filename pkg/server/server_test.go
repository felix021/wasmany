package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// The boot-guarded web/404.html lets sandboxed guest WebView iframes navigate real
// site paths (e.g. /terminal.html) while keeping window.location.pathname intact.
func TestServeFSWithPreGzipBoot404(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>studio</html>")},
		"404.html":   &fstest.MapFile{Data: []byte("<html>boot404</html>")},
		"app.js":     &fstest.MapFile{Data: []byte("console.log(1)")},
	}

	get := func(path string, headers map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		serveFSWithPreGzip(w, r, fsys, path)
		return w
	}

	// iframe navigation to a missing guest entry path: guarded boot page with 200.
	w := get("/terminal.html", map[string]string{"Sec-Fetch-Dest": "iframe"})
	if w.Code != http.StatusOK {
		t.Fatalf("iframe miss: status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("iframe miss: content-type = %q", ct)
	}
	if body := w.Body.String(); !strings.Contains(body, "boot404") {
		t.Fatalf("iframe miss: body = %q", body)
	}

	// Non-iframe client keeps a proper 404 status, still rendering the boot page body.
	w = get("/terminal.html", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("plain miss: status = %d, want 404", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, "boot404") {
		t.Fatalf("plain miss: body = %q", body)
	}

	// Existing files are never hijacked by the 404 fallback.
	w = get("/app.js", nil)
	if w.Code != http.StatusOK || w.Body.String() != "console.log(1)" {
		t.Fatalf("existing /app.js: status=%d body=%q", w.Code, w.Body.String())
	}
	w = get("/", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "studio") {
		t.Fatalf("existing index: status=%d body=%q", w.Code, w.Body.String())
	}

	// A pre-gzipped 404 page is preferred when the client accepts gzip.
	gzFS := fstest.MapFS{
		"404.html.gz": &fstest.MapFile{Data: []byte("\x1f\x8b fake gzip payload")},
	}
	r := httptest.NewRequest(http.MethodGet, "/missing.html", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("Sec-Fetch-Dest", "iframe")
	w = httptest.NewRecorder()
	serveFSWithPreGzip(w, r, gzFS, "/missing.html")
	if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gz boot404: status=%d encoding=%q", w.Code, w.Header().Get("Content-Encoding"))
	}

	// Without a 404.html in the FS (e.g. custom mounts) behavior stays http.NotFound.
	bare := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html>studio</html>")}}
	w = httptest.NewRecorder()
	serveFSWithPreGzip(w, httptest.NewRequest(http.MethodGet, "/terminal.html", nil), bare, "/terminal.html")
	if w.Code != http.StatusNotFound {
		t.Fatalf("bare miss: status = %d, want 404", w.Code)
	}
	body, _ := io.ReadAll(w.Body)
	if !strings.Contains(string(body), "404") {
		t.Fatalf("bare miss: body = %q", body)
	}

	// /api/* misses must stay 404 even for iframe Sec-Fetch-Dest.
	w = get("/api/missing", map[string]string{"Sec-Fetch-Dest": "iframe"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("/api/missing iframe: status = %d, want 404", w.Code)
	}

	// serveMissingWithBoot404 itself must not recurse when clean is 404.html.
	r404 := httptest.NewRequest(http.MethodGet, "/404.html", nil)
	r404.Header.Set("Sec-Fetch-Dest", "iframe")
	w = httptest.NewRecorder()
	serveMissingWithBoot404(w, r404, fsys, "404.html")
	if w.Code != http.StatusNotFound {
		t.Fatalf("serveMissingWithBoot404(404.html): status = %d, want 404", w.Code)
	}
}