//go:build !js

package frameworks

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Exercise the actual client with a local response chain. An automatic
// header from /private must not be forwarded to /public on the same host.
func TestIOSCookieTransportRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/private/start":
			if got := r.Header.Get("Cookie"); got != "session=guest" {
				t.Errorf("initial header %q", got)
			}
			http.Redirect(w, r, "/public/end", http.StatusFound)
		case "/public/end":
			if got := r.Header.Get("Cookie"); got != "" {
				t.Errorf("redirect sent %q", got)
			}
			w.Header().Add("Set-Cookie", "one=1")
			w.Header().Add("Set-Cookie", "two=2")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected URL")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	e, _, _, _ := layoutScene()
	e.HTTPFetch = DefaultHTTPFetch
	start := server.URL + "/private/start"
	if !e.localCookies.SetLine(start, "session=guest; Path=/private") {
		t.Fatal("initial cookie")
	}
	shared := e.RT.CallObjC(e.RT.Classes["NSHTTPCookieStorage"].Addr, "sharedHTTPCookieStorage")
	result := e.fetchURLTaskWithCookies(&urlReqData{Method: "GET"}, urlCookieConfig{storage: shared}, start, nil)
	if result.Err != nil || result.StatusCode != 204 || result.URL != server.URL+"/public/end" {
		t.Fatalf("redirect result %+v", result)
	}
	if got := e.localCookies.Header(result.URL); got != "one=1; two=2" {
		t.Errorf("final header %q", got)
	}
	if got := e.localCookies.Header(start); got != "session=guest" {
		t.Errorf("initial path received final cookies: %q", got)
	}
}
