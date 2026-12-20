package frameworks

import (
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSDKIOSCookies(t *testing.T) {
	name := os.Getenv("WASMANY_IOS_COOKIES_IPA")
	if name == "" {
		t.Skip("build mobile/tests/ios-cookies and set WASMANY_IOS_COOKIES_IPA")
	}
	app, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	t.Cleanup(e.CloseSQLite)
	requests := make(map[string]string)
	e.HTTPFetch = func(method, target string, headers map[string]string, body []byte) HTTPResponse {
		u, err := url.Parse(target)
		if err != nil || u.Host != "cookie.invalid" || method != "GET" {
			t.Fatalf("unexpected fake request: %s %s", method, target)
		}
		for key, value := range headers {
			if strings.EqualFold(key, "Cookie") {
				requests[u.Path] = value
			}
		}
		if _, ok := requests[u.Path]; !ok {
			requests[u.Path] = ""
		}
		switch u.Path {
		case "/account/start":
			return HTTPResponse{StatusCode: 200, SetCookies: []string{
				"first=1; Path=/account; Secure", "second=2; Path=/account; HttpOnly",
			}}
		case "/account/disabled":
			return HTTPResponse{StatusCode: 200, Headers: map[string]string{"Set-Cookie": "disabled=1; Path=/account"}}
		case "/account/isolated":
			return HTTPResponse{StatusCode: 200, Headers: map[string]string{"Set-Cookie": "ephemeral=1; Path=/account"}}
		}
		return HTTPResponse{StatusCode: 200}
	}
	button, _ := findTaskNode(e.ExportUI().Root, "UIButton", "Run cookies")
	if button == nil || !e.TapView(button.Ptr) {
		t.Fatal("could not tap Run cookies")
	}
	// There is no network or scheduler dependency. Drive the guest's queued
	// NSURLSession completions in the same order as the runtime loop.
	e.RT.DrainQueues(20)
	root := e.ExportUI().Root
	if label, _ := findTaskNode(root, "UILabel", "Cookies passed"); label == nil {
		got, _ := findTaskNode(root, "UILabel", "")
		t.Fatalf("cookie sample failed: %+v, requests=%v", got, requests)
	}
	want := map[string]string{
		"/account/start": "", "/account/reuse": "first=1; second=2", "/account/manual": "custom=1",
		"/account/disabled": "", "/account/isolated": "",
	}
	if !reflect.DeepEqual(requests, want) {
		t.Fatalf("request headers: got %v, want %v", requests, want)
	}
}

func TestIOSURLTaskCookieBoundaries(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	shared := rt.CallObjC(rt.Classes["NSHTTPCookieStorage"].Addr, "sharedHTTPCookieStorage")
	cfg := urlCookieConfig{storage: shared}
	req := &urlReqData{Method: "GET"}
	const origin = "https://cookie.invalid/account/login"
	const dest = "https://redirect.invalid/final"
	e.HTTPFetch = func(method, target string, headers map[string]string, body []byte) HTTPResponse {
		if len(headers) != 0 {
			t.Fatalf("unexpected headers: %v", headers)
		}
		return HTTPResponse{URL: dest, Headers: map[string]string{"set-cookie": "new=1; Secure"}}
	}
	e.fetchURLTaskWithCookies(req, cfg, origin, nil)
	if got := e.localCookies.Header(origin); got != "" {
		t.Fatalf("redirect response assigned to original host: %q", got)
	}
	if got := e.localCookies.Header(dest); got != "new=1" {
		t.Fatalf("redirect cookie = %q", got)
	}

	cfg.noSend, cfg.override, cfg.policy = true, true, cookieAcceptNever
	e.fetchURLTaskWithCookies(req, cfg, dest, nil)
	if !e.localCookies.SetLine(dest, "new=2; Secure") {
		t.Fatal("could not prepare existing cookie")
	}
	e.fetchURLTaskWithCookies(req, cfg, dest, nil)
	if got := e.localCookies.Header(dest); got != "new=2" {
		t.Fatalf("never-accept policy changed existing cookie: %q", got)
	}
	if req.Headers != nil {
		t.Fatalf("auto headers mutated original request: %v", req.Headers)
	}
}

func TestIOSAutomaticCookieScope(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	shared := rt.CallObjC(rt.Classes["NSHTTPCookieStorage"].Addr, "sharedHTTPCookieStorage")
	cfg := urlCookieConfig{storage: shared}
	const origin = "https://cookie.invalid/account"
	if !e.localCookies.SetLine(origin, "name=value; Path=/account; Secure") {
		t.Fatal("could not seed fake cookie")
	}
	tests := []struct {
		target   string
		disabled bool
		headers  map[string]string
		want     map[string]string
	}{
		{target: origin, want: map[string]string{"Cookie": "name=value"}},
		{target: origin + "/more", want: map[string]string{"Cookie": "name=value"}},
		{target: origin + "ing"},
		{target: "http://cookie.invalid/account"},
		{target: "https://sub.cookie.invalid/account"},
		{target: origin, headers: map[string]string{"cOoKiE": "manual=1"}, want: map[string]string{"cOoKiE": "manual=1"}},
		{target: origin, headers: map[string]string{"COOKIE": ""}, want: map[string]string{"COOKIE": ""}},
		{target: origin, disabled: true},
	}
	for _, test := range tests {
		e.DisableAutomaticCookies = test.disabled
		req := &urlReqData{Method: "GET", Headers: test.headers}
		e.HTTPFetch = func(method, target string, headers map[string]string, body []byte) HTTPResponse {
			if !reflect.DeepEqual(headers, test.want) {
				t.Errorf("target %q, disabled=%v: headers %v, want %v", target, test.disabled, headers, test.want)
			}
			if test.disabled {
				return HTTPResponse{Headers: map[string]string{"Set-Cookie": "relay=1; Path=/account"}}
			}
			return HTTPResponse{}
		}
		e.fetchURLTaskWithCookies(req, cfg, test.target, nil)
		if !reflect.DeepEqual(req.Headers, test.headers) {
			t.Errorf("automatic cookie mutated the guest request: %v", req.Headers)
		}
	}
	if got := e.localCookies.Header(origin); got != "name=value" {
		t.Errorf("disabled transport stored response cookies: %q", got)
	}
}

func TestIOSNativeRedirectStripsOriginalCookie(t *testing.T) {
	const original = "https://cookie.invalid/account"
	initial, _ := http.NewRequest("GET", original, nil)
	for _, dest := range []string{
		"https://cookie.invalid/other", "http://cookie.invalid/account", "https://sub.cookie.invalid/account",
	} {
		next, err := http.NewRequest("GET", dest, nil)
		if err != nil {
			t.Fatal(err)
		}
		next.Header.Set("Cookie", "name=value")
		next.Header.Set("X-Test", "kept")
		if err := stripURLFetchRedirectCookies(next, []*http.Request{initial}); err != nil ||
			next.Header.Get("Cookie") != "" || next.Header.Get("X-Test") != "kept" {
			t.Errorf("redirect to %s carried the wrong headers: %v, %v", dest, next.Header, err)
		}
	}
}

func TestIOSParsedHostCookiePrefix(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	store := rt.CallObjC(rt.Classes["NSHTTPCookieStorage"].Addr, "sharedHTTPCookieStorage")
	const raw = "https://cookie.invalid/"
	origin := rt.CallObjC(rt.Classes["NSURL"].Addr, "URLWithString:", rt.MakeNSString(raw))
	for _, line := range []string{
		"__Host-valid=1; Secure; Path=/",
		"__Host-domain=1; Secure; Path=/; Domain=cookie.invalid",
		"__Host-no-path=1; Secure",
	} {
		headers := e.MakeNSDictionary(map[string]uint64{"Set-Cookie": rt.MakeNSString(line)})
		list := rt.CallObjC(rt.Classes["NSHTTPCookie"].Addr, "cookiesWithResponseHeaderFields:forURL:", headers, origin)
		for _, c := range e.ReadNSArray(list) {
			rt.CallObjC(store, "setCookie:", c)
		}
	}
	if got := e.localCookies.Header(raw); got != "__Host-valid=1" {
		t.Errorf("host-prefixed cookies: %q", got)
	}
	items := rt.CallObjC(store, "cookiesForURL:", origin)
	cookies := e.ReadNSArray(items)
	if len(cookies) != 1 {
		t.Fatalf("expected one cookie, got %d", len(cookies))
	}
	rt.CallObjC(store, "deleteCookie:", cookies[0])
	rt.CallObjC(store, "setCookie:", cookies[0])
	if got := e.localCookies.Header(raw); got != "__Host-valid=1" {
		t.Errorf("round-trip lost host-only scope: %q", got)
	}
}
