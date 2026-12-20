package frameworks

import (
	"maps"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/internal/guestcookie"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	cookieAcceptAlways = iota
	cookieAcceptNever
	cookieAcceptMainDocument
)

type cookieStorage struct {
	jar    *guestcookie.Jar
	policy uint64
}

type urlCookieConfig struct {
	storage  uint64
	noSend   bool
	policy   uint64
	override bool
}

type httpCookieData struct {
	http.Cookie
	origin  string
	version int64
}

func cookieURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" {
		return nil
	}
	return u
}

func syntheticCookieURL(domain string, secure bool) string {
	host := strings.TrimPrefix(domain, ".")
	if host == "" || strings.ContainsAny(host, "/?#@") || strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	scheme := "http"
	if secure {
		scheme = "https"
	}
	return scheme + "://" + host
}

func normalizedCookie(c *http.Cookie, rawURL string) (*http.Cookie, bool) {
	u := cookieURL(rawURL)
	if c == nil || u == nil || c.Valid() != nil {
		return nil, false
	}
	out := *c
	out.Domain = strings.ToLower(u.Hostname())
	if c.Domain != "" && !strings.EqualFold(strings.TrimPrefix(c.Domain, "."), out.Domain) {
		return nil, false
	}
	if !strings.HasPrefix(out.Path, "/") {
		p := u.EscapedPath()
		out.Path = "/"
		if slash := strings.LastIndexByte(p, '/'); slash > 0 {
			out.Path = p[:slash]
		}
	}
	return &out, true
}

func (e *Env) cookieData(ptr uint64) *httpCookieData {
	if obj := e.RT.GetHostObj(ptr); obj != nil {
		c, _ := obj.Data.(*httpCookieData)
		return c
	}
	return nil
}

func (e *Env) cookieStorage(ptr uint64) *cookieStorage {
	if obj := e.RT.GetHostObj(ptr); obj != nil {
		store, _ := obj.Data.(*cookieStorage)
		return store
	}
	return nil
}

func (e *Env) allCookieObjects(cookies []*http.Cookie) uint64 {
	items := make([]uint64, 0, len(cookies))
	for _, c := range cookies {
		data := &httpCookieData{Cookie: *c, origin: syntheticCookieURL(c.Domain, c.Secure)}
		if strings.HasPrefix(c.Name, "__Host-") {
			// The jar only stores this prefix for host-only cookies.
			data.Domain = ""
		}
		items = append(items, e.RT.AllocHostObj("NSHTTPCookie", data))
	}
	return e.MakeNSArray(items)
}

func (e *Env) cookieFromProperties(ptr uint64) *httpCookieData {
	rt := e.RT
	obj := rt.GetHostObj(ptr)
	if obj == nil {
		return nil
	}
	d, ok := obj.Data.(*nsDictData)
	if !ok || d.Vals["Name"] == 0 || d.Vals["Value"] == 0 {
		return nil
	}
	str := func(k string) string { return rt.GoString(d.Vals[k]) }
	integer := func(k string) (int64, bool) {
		if n, ok := e.ReadNSNumber(d.Vals[k]); ok {
			return n.IntVal, true
		}
		n, err := strconv.ParseInt(str(k), 10, 64)
		return n, err == nil
	}
	flag := func(k string) bool {
		n, _ := integer(k)
		return n != 0 || strings.EqualFold(str(k), "true") || strings.EqualFold(str(k), "yes")
	}
	version, _ := integer("Version")
	c := &httpCookieData{
		Cookie: http.Cookie{
			Name: str("Name"), Value: str("Value"), Domain: str("Domain"), Path: str("Path"),
			Secure: flag("Secure"), HttpOnly: flag("HttpOnly"),
		},
		version: version,
	}
	if age, ok := integer("Maximum-Age"); ok {
		c.MaxAge = int(max(-1, min(age, int64(1<<31-1))))
		if c.MaxAge == 0 {
			c.MaxAge = -1
		}
	}
	if date := rt.GetHostObj(d.Vals["Expires"]); date != nil {
		c.Expires, _ = date.Data.(time.Time)
	}
	if flag("Discard") {
		c.Expires = time.Time{}
		c.MaxAge = 0
	}
	c.origin = e.urlString(d.Vals["OriginURL"])
	if c.origin == "" {
		c.origin = str("OriginURL")
	}
	if c.origin == "" {
		c.origin = syntheticCookieURL(c.Domain, c.Secure)
	}
	if _, ok := normalizedCookie(&c.Cookie, c.origin); !ok {
		return nil
	}
	return c
}

func (e *Env) registerHTTPCookies() uint64 {
	rt := e.RT
	rt.RegisterHostClass("NSHTTPCookie", "NSObject")
	rt.RegisterHostClass("NSHTTPCookieStorage", "NSObject")
	for _, name := range []string{"Name", "Value", "Domain", "Path", "Expires", "MaximumAge", "Secure", "Version", "OriginURL", "Discard"} {
		key := name
		if key == "MaximumAge" {
			key = "Maximum-Age"
		}
		rt.Mem.Write64(rt.AllocDataSymbol("_NSHTTPCookie"+name, 8), rt.MakeNSString(key))
	}
	rt.AddClassMethod("NSHTTPCookie", "cookieWithProperties:", func(rt *objc.Runtime, self uint64, _ string) {
		c := e.cookieFromProperties(rt.CPU.X[2])
		rt.CPU.X[0] = 0
		if c != nil {
			rt.CPU.X[0] = rt.AllocHostObj("NSHTTPCookie", c)
		}
	})
	rt.AddMethod("NSHTTPCookie", "initWithProperties:", func(rt *objc.Runtime, self uint64, _ string) {
		c := e.cookieFromProperties(rt.CPU.X[2])
		rt.CPU.X[0] = 0
		if c != nil {
			rt.EnsureHostObj(self).Data = c
			rt.CPU.X[0] = self
		}
	})
	rt.AddClassMethod("NSHTTPCookie", "cookiesWithResponseHeaderFields:forURL:", func(rt *objc.Runtime, self uint64, _ string) {
		rawURL := e.urlString(rt.CPU.X[3])
		var cookies []uint64
		if obj := rt.GetHostObj(rt.CPU.X[2]); obj != nil {
			if d, ok := obj.Data.(*nsDictData); ok {
				for key, field := range d.Vals {
					if !strings.EqualFold(key, "Set-Cookie") {
						continue
					}
					values := e.ReadNSArray(field)
					if values == nil {
						values = []uint64{field}
					}
					for _, value := range values {
						c, err := http.ParseSetCookie(rt.GoString(value))
						if err != nil {
							continue
						}
						if _, ok := normalizedCookie(c, rawURL); ok {
							cookies = append(cookies, rt.AllocHostObj("NSHTTPCookie", &httpCookieData{Cookie: *c, origin: rawURL}))
						}
					}
				}
			}
		}
		rt.CPU.X[0] = e.MakeNSArray(cookies)
	})
	rt.AddClassMethod("NSHTTPCookie", "requestHeaderFieldsWithCookies:", func(rt *objc.Runtime, self uint64, _ string) {
		req := &http.Request{Header: make(http.Header)}
		for _, ptr := range e.ReadNSArray(rt.CPU.X[2]) {
			if c := e.cookieData(ptr); c != nil {
				req.AddCookie(&c.Cookie)
			}
		}
		headers := make(map[string]uint64)
		if value := req.Header.Get("Cookie"); value != "" {
			headers["Cookie"] = rt.MakeNSString(value)
		}
		rt.CPU.X[0] = e.MakeNSDictionary(headers)
	})
	get := func(sel string, value func(c *httpCookieData) uint64) {
		rt.AddMethod("NSHTTPCookie", sel, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = 0
			if c := e.cookieData(self); c != nil {
				rt.CPU.X[0] = value(c)
			}
		})
	}
	domain := func(c *httpCookieData) string {
		if c.Domain == "" {
			if u := cookieURL(c.origin); u != nil {
				return strings.ToLower(u.Hostname())
			}
		}
		return strings.ToLower(strings.TrimPrefix(c.Domain, "."))
	}
	path := func(c *httpCookieData) string {
		if normalized, ok := normalizedCookie(&c.Cookie, c.origin); ok {
			return normalized.Path
		}
		return c.Path
	}
	get("name", func(c *httpCookieData) uint64 { return rt.MakeNSString(c.Name) })
	get("value", func(c *httpCookieData) uint64 { return rt.MakeNSString(c.Value) })
	get("domain", func(c *httpCookieData) uint64 { return rt.MakeNSString(domain(c)) })
	get("path", func(c *httpCookieData) uint64 { return rt.MakeNSString(path(c)) })
	get("version", func(c *httpCookieData) uint64 { return uint64(c.version) })
	get("isHTTPOnly", func(c *httpCookieData) uint64 { return boolInt(c.HttpOnly) })
	get("isSecure", func(c *httpCookieData) uint64 { return boolInt(c.Secure) })
	get("isSessionOnly", func(c *httpCookieData) uint64 { return boolInt(c.Expires.IsZero() && c.MaxAge == 0) })
	get("expiresDate", func(c *httpCookieData) uint64 {
		if c.Expires.IsZero() {
			return 0
		}
		return rt.AllocHostObj("NSDate", c.Expires)
	})
	get("properties", func(c *httpCookieData) uint64 {
		m := map[string]uint64{
			"Name": rt.MakeNSString(c.Name), "Value": rt.MakeNSString(c.Value), "Domain": rt.MakeNSString(domain(c)),
			"Path": rt.MakeNSString(path(c)), "Version": e.MakeNSNumberInt(c.version),
			"Secure": e.MakeNSNumberBool(c.Secure), "HttpOnly": e.MakeNSNumberBool(c.HttpOnly),
		}
		if !c.Expires.IsZero() {
			m["Expires"] = rt.AllocHostObj("NSDate", c.Expires)
		}
		if c.MaxAge != 0 {
			m["Maximum-Age"] = e.MakeNSNumberInt(int64(c.MaxAge))
		}
		return e.MakeNSDictionary(m)
	})

	shared := rt.AllocHostObj("NSHTTPCookieStorage", &cookieStorage{jar: &e.localCookies})
	rt.AddClassMethod("NSHTTPCookieStorage", "sharedHTTPCookieStorage", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = shared
	})
	rt.AddMethod("NSHTTPCookieStorage", "cookies", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		if store := e.cookieStorage(self); store != nil {
			rt.CPU.X[0] = e.allCookieObjects(store.jar.All())
		}
	})
	rt.AddMethod("NSHTTPCookieStorage", "cookiesForURL:", func(rt *objc.Runtime, self uint64, _ string) {
		raw := e.urlString(rt.CPU.X[2])
		rt.CPU.X[0] = 0
		if store := e.cookieStorage(self); store != nil {
			rt.CPU.X[0] = e.allCookieObjects(store.jar.Cookies(raw))
		}
	})
	rt.AddMethod("NSHTTPCookieStorage", "setCookie:", func(rt *objc.Runtime, self uint64, _ string) {
		store, c := e.cookieStorage(self), e.cookieData(rt.CPU.X[2])
		if store != nil && c != nil {
			store.jar.Set(c.origin, &c.Cookie)
		}
	})
	rt.AddMethod("NSHTTPCookieStorage", "deleteCookie:", func(rt *objc.Runtime, self uint64, _ string) {
		store, c := e.cookieStorage(self), e.cookieData(rt.CPU.X[2])
		if store != nil && c != nil {
			copy := c.Cookie
			copy.Domain, copy.Path = domain(c), path(c)
			store.jar.Delete(&copy)
		}
	})
	rt.AddMethod("NSHTTPCookieStorage", "setCookies:forURL:mainDocumentURL:", func(rt *objc.Runtime, self uint64, _ string) {
		store := e.cookieStorage(self)
		raw, main := e.urlString(rt.CPU.X[3]), e.urlString(rt.CPU.X[4])
		if store == nil || !allowsCookieResponse(store.policy, raw, main) {
			return
		}
		for _, ptr := range e.ReadNSArray(rt.CPU.X[2]) {
			if c := e.cookieData(ptr); c != nil {
				store.jar.Set(raw, &c.Cookie)
			}
		}
	})
	rt.AddMethod("NSHTTPCookieStorage", "setCookieAcceptPolicy:", func(rt *objc.Runtime, self uint64, _ string) {
		if store := e.cookieStorage(self); store != nil && rt.CPU.X[2] <= cookieAcceptMainDocument {
			store.policy = rt.CPU.X[2]
		}
	})
	rt.AddMethod("NSHTTPCookieStorage", "cookieAcceptPolicy", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = cookieAcceptAlways
		if store := e.cookieStorage(self); store != nil {
			rt.CPU.X[0] = store.policy
		}
	})
	return shared
}

func (e *Env) registerURLCookieConfig(defaults urlCookieConfig) func(uint64) *urlCookieConfig {
	rt := e.RT
	const class = "NSURLSessionConfiguration"
	get := func(ptr uint64) *urlCookieConfig {
		if ptr == 0 {
			return &defaults
		}
		obj := rt.EnsureHostObj(ptr)
		config, ok := obj.Data.(*urlCookieConfig)
		if !ok {
			copy := defaults
			config = &copy
			obj.Data = config
		}
		return config
	}
	rt.AddClassMethod(class, "defaultSessionConfiguration", func(rt *objc.Runtime, self uint64, _ string) {
		copy := defaults
		rt.CPU.X[0] = rt.AllocHostObj(class, &copy)
	})
	rt.AddClassMethod(class, "ephemeralSessionConfiguration", func(rt *objc.Runtime, self uint64, _ string) {
		storage := rt.AllocHostObj("NSHTTPCookieStorage", &cookieStorage{jar: &guestcookie.Jar{}})
		rt.CPU.X[0] = rt.AllocHostObj(class, &urlCookieConfig{storage: storage})
	})
	rt.AddMethod(class, "setHTTPShouldSetCookies:", func(rt *objc.Runtime, self uint64, _ string) {
		get(self).noSend = rt.CPU.X[2] == 0
	})
	rt.AddMethod(class, "HTTPShouldSetCookies", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(!get(self).noSend)
	})
	rt.AddMethod(class, "setHTTPCookieStorage:", func(rt *objc.Runtime, self uint64, _ string) {
		get(self).storage = rt.CPU.X[2]
	})
	rt.AddMethod(class, "HTTPCookieStorage", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = get(self).storage
	})
	rt.AddMethod(class, "setHTTPCookieAcceptPolicy:", func(rt *objc.Runtime, self uint64, _ string) {
		if rt.CPU.X[2] <= cookieAcceptMainDocument {
			conf := get(self)
			conf.policy, conf.override = rt.CPU.X[2], true
		}
	})
	rt.AddMethod(class, "HTTPCookieAcceptPolicy", func(rt *objc.Runtime, self uint64, _ string) {
		config := get(self)
		rt.CPU.X[0] = config.policy
		if !config.override {
			if store := e.cookieStorage(config.storage); store != nil {
				rt.CPU.X[0] = store.policy
			}
		}
	})
	return get
}

func allowsCookieResponse(policy uint64, rawURL, mainURL string) bool {
	if policy != cookieAcceptMainDocument || mainURL == "" {
		return policy != cookieAcceptNever
	}
	response, main := cookieURL(rawURL), cookieURL(mainURL)
	return response != nil && main != nil && strings.EqualFold(response.Hostname(), main.Hostname())
}

func (e *Env) fetchURLTaskWithCookies(req *urlReqData, config urlCookieConfig, targetURL string, body []byte) HTTPResponse {
	store := e.cookieStorage(config.storage)
	if e.DisableAutomaticCookies || req.SkipCookies || store == nil {
		return e.HTTPFetch(req.Method, targetURL, req.Headers, body)
	}
	headers := req.Headers
	if !config.noSend {
		hasCookie := false
		for key := range headers {
			if strings.EqualFold(key, "Cookie") {
				hasCookie = true
				break
			}
		}
		if !hasCookie {
			if header := store.jar.Header(targetURL); header != "" {
				headers = maps.Clone(headers)
				if headers == nil {
					headers = make(map[string]string)
				}
				headers["Cookie"] = header
			}
		}
	}
	response := e.HTTPFetch(req.Method, targetURL, headers, body)
	if response.Err != nil {
		return response
	}
	responseURL := targetURL
	if response.URL != "" {
		responseURL = response.URL
	}
	policy := store.policy
	if config.override {
		policy = config.policy
	}
	if allowsCookieResponse(policy, responseURL, e.urlString(req.MainDocumentURL)) {
		for _, line := range response.SetCookies {
			store.jar.SetLine(responseURL, line)
		}
		if len(response.SetCookies) == 0 {
			for key, line := range response.Headers {
				if strings.EqualFold(key, "Set-Cookie") {
					store.jar.SetLine(responseURL, line)
				}
			}
		}
	}
	return response
}
