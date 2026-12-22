// Package guestcookie keeps an app's HTTP cookies separate from the host and
// from other app instances. It never reads or writes browser cookies.
package guestcookie

import (
	"cmp"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxBytes = 4096
	maxHost  = 128
	maxTotal = 1024
)

type key struct{ name, path string }
type entry struct {
	c        http.Cookie
	order    uint64
	hostOnly bool
}
type bucket map[key]*entry

// Common two-label public suffixes rejected as registrable cookie domains
// without adding external dependencies to go.mod.
var twoLabelPublicSuffixes = map[string]struct{}{
	"co.uk": {}, "org.uk": {}, "gov.uk": {}, "ac.uk": {}, "net.uk": {},
	"com.cn": {}, "net.cn": {}, "org.cn": {}, "gov.cn": {}, "edu.cn": {},
	"com.hk": {}, "com.tw": {}, "com.sg": {}, "com.my": {}, "com.au": {},
	"net.au": {}, "org.au": {}, "co.jp": {}, "ne.jp": {}, "or.jp": {},
	"co.kr": {}, "co.in": {}, "co.nz": {}, "co.za": {}, "com.br": {}, "com.mx": {},
	"com.jp": {}, "eu.org": {}, "github.io": {}, "appspot.com": {}, "pages.dev": {}, "vercel.app": {},
	"netlify.app": {}, "workers.dev": {}, "cloudfront.net": {}, "herokuapp.com": {}, "azurewebsites.net": {},
}

// Jar is a bounded, session-local store. The zero value accepts cookies.
type Jar struct {
	mu       sync.Mutex
	disabled bool
	hosts    map[string]bucket
	count    int
	seq      uint64
}

func (j *Jar) Enabled() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return !j.disabled
}

func (j *Jar) SetEnabled(enabled bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.disabled = !enabled
}

func isIPLiteral(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil
}

func isRegistrableDomain(d string) bool {
	if d == "" || len(d) > 255 || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") || isIPLiteral(d) {
		return false
	}
	labels := 1
	labelLen := 0
	for i := 0; i < len(d); i++ {
		ch := d[i]
		if ch == '.' {
			if labelLen == 0 {
				return false
			}
			labels++
			labelLen = 0
			continue
		}
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
			return false
		}
		labelLen++
	}
	if labelLen == 0 || labels < 2 {
		return false
	}
	if labels == 2 {
		if _, blocked := twoLabelPublicSuffixes[d]; blocked {
			return false
		}
	}
	return true
}

func resolveCookieDomain(host, rawDomain string) (storeDomain string, hostOnly, ok bool) {
	if rawDomain == "" {
		return host, true, true
	}
	d := strings.ToLower(strings.TrimPrefix(rawDomain, "."))
	if d == "" || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
		return "", false, false
	}
	if isIPLiteral(host) || host == "localhost" {
		if d == host {
			return host, true, true
		}
		return "", false, false
	}
	if !isRegistrableDomain(d) {
		return "", false, false
	}
	if d != host && !strings.HasSuffix(host, "."+d) {
		return "", false, false
	}
	return d, false, true
}

func target(raw string) (host, path string, secure bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" {
		return "", "", false
	}
	host = strings.ToLower(u.Hostname())
	if len(host) > 255 || strings.ContainsAny(host, "%\\") {
		return "", "", false
	}
	path = u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return host, path, u.Scheme == "https"
}

func (j *Jar) SetLine(rawURL, line string) bool {
	if len(line) > maxBytes || strings.ContainsAny(line, "\r\n\x00") {
		return false
	}
	c, err := http.ParseSetCookie(line)
	return err == nil && j.Set(rawURL, c)
}

// Set accepts a cookie from an HTTP response. Cookies without an explicit
// Domain attribute remain host-only, while explicit registrable parent or self
// domains are shared across subdomains per RFC 6265.
func (j *Jar) Set(rawURL string, input *http.Cookie) bool {
	if input == nil {
		return false
	}
	host, path, secure := target(rawURL)
	c := *input
	if host == "" || c.Partitioned || c.Secure && !secure || c.SameSite == http.SameSiteNoneMode && !c.Secure {
		return false
	}
	if strings.HasPrefix(c.Name, "__Secure-") && !c.Secure || strings.HasPrefix(c.Name, "__Host-") && (!c.Secure || c.Path != "/" || c.Domain != "") {
		return false
	}
	storeDomain, hostOnly, ok := resolveCookieDomain(host, c.Domain)
	if !ok {
		return false
	}
	if !strings.HasPrefix(c.Path, "/") {
		c.Path = "/"
		if end := strings.LastIndexByte(path, '/'); end > 0 {
			c.Path = path[:end]
		}
	}
	if len(c.Name)+len(c.Value)+len(c.Path) > maxBytes || c.Valid() != nil {
		return false
	}
	// A short host or default path may otherwise retain an entire URL.
	storeDomain = strings.Clone(storeDomain)
	c.Domain = storeDomain
	c.Path = strings.Clone(c.Path)
	c.Raw, c.RawExpires, c.Unparsed = "", "", nil
	now := time.Now()
	if c.MaxAge > 0 {
		// Saturate at year 9999 without overflowing a duration for large Max-Age values.
		c.Expires = time.Unix(min(int64(c.MaxAge), 253402300799-now.Unix())+now.Unix(), int64(now.Nanosecond())).UTC()
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.disabled {
		return false
	}
	if !secure {
		ip := isIPLiteral(host)
		for cur, exact := host, true; cur != ""; exact = false {
			for _, e := range j.hosts[cur] {
				if (exact || !e.hostOnly || cur == storeDomain) && e.c.Name == c.Name && e.c.Secure && !expired(e.c, now) &&
					(matches(c.Path, e.c.Path) || matches(e.c.Path, c.Path)) {
					return false
				}
			}
			if ip {
				break
			}
			_, next, hasDot := strings.Cut(cur, ".")
			if !hasDot {
				break
			}
			cur = next
		}
	}
	b := j.hosts[storeDomain]
	k := key{c.Name, c.Path}
	old, exists := b[k]
	var order uint64
	if exists {
		order = old.order
	}
	if c.MaxAge < 0 || expired(c, now) {
		j.remove(storeDomain, k)
		return true
	}
	if !exists {
		if len(b) >= maxHost {
			j.evict(storeDomain, now)
		} else if j.count >= maxTotal {
			j.evict("", now)
		}
		if j.hosts == nil {
			j.hosts = make(map[string]bucket)
		}
		b = j.hosts[storeDomain]
		if b == nil {
			b = make(bucket)
			j.hosts[storeDomain] = b
		}
		j.count++
		j.seq++
		order = j.seq
	}
	b[k] = &entry{c: c, order: order, hostOnly: hostOnly}
	return true
}

func expired(c http.Cookie, now time.Time) bool { return !c.Expires.IsZero() && !c.Expires.After(now) }
func matches(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix) && (strings.HasSuffix(prefix, "/") || path[len(prefix)] == '/')
}

func (j *Jar) remove(host string, k key) bool {
	b := j.hosts[host]
	if _, ok := b[k]; !ok {
		return false
	}
	delete(b, k)
	j.count--
	if len(b) == 0 {
		delete(j.hosts, host)
	}
	return true
}

func (j *Jar) evict(only string, now time.Time) {
	var host string
	var oldest key
	var order uint64
	for h, b := range j.hosts {
		if only != "" && only != h {
			continue
		}
		for k, e := range b {
			if expired(e.c, now) {
				j.remove(h, k)
				return
			}
			if order == 0 || e.order < order {
				host, oldest, order = h, k, e.order
			}
		}
	}
	j.remove(host, oldest)
}

func (j *Jar) Delete(c *http.Cookie) bool {
	if c == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.remove(strings.ToLower(strings.TrimPrefix(c.Domain, ".")), key{c.Name, c.Path})
}

func (j *Jar) Clear(sessionOnly bool) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	before := j.count
	if !sessionOnly {
		j.hosts = nil
		j.count = 0
		return before > 0
	}
	for h, b := range j.hosts {
		for k, e := range b {
			if e.c.Expires.IsZero() {
				j.remove(h, k)
			}
		}
	}
	return j.count < before
}

// Entries are immutable after insertion. Sort the pointers after releasing
// the lock, and only copy cookie structs for callers that need metadata.
func (j *Jar) selectEntries(raw string, all, automatic bool) []*entry {
	j.mu.Lock()
	if j.count == 0 || automatic && j.disabled {
		j.mu.Unlock()
		return nil
	}
	var entries []*entry
	var now time.Time
	add := func(h, path string, secure, exactHost bool, b bucket) {
		for k, e := range b {
			if !all && !exactHost && e.hostOnly {
				continue
			}
			if !e.c.Expires.IsZero() {
				if now.IsZero() {
					now = time.Now()
				}
				if expired(e.c, now) {
					j.remove(h, k)
					continue
				}
			}
			if all || (!e.c.Secure || secure) && matches(path, k.path) {
				entries = append(entries, e)
			}
		}
	}
	if all {
		entries = make([]*entry, 0, j.count)
		for h, b := range j.hosts {
			add(h, "", false, true, b)
		}
	} else {
		host, path, secure := target(raw)
		if host != "" {
			ip := isIPLiteral(host)
			for cur, exact := host, true; cur != ""; exact = false {
				if b := j.hosts[cur]; len(b) != 0 {
					if entries == nil {
						entries = make([]*entry, 0, len(b))
					}
					add(cur, path, secure, exact, b)
				}
				if ip {
					break
				}
				_, next, hasDot := strings.Cut(cur, ".")
				if !hasDot {
					break
				}
				cur = next
			}
		}
	}
	j.mu.Unlock()
	slices.SortFunc(entries, func(a, b *entry) int {
		if n := len(b.c.Path) - len(a.c.Path); n != 0 {
			return n
		}
		return cmp.Compare(a.order, b.order)
	})
	return entries
}

func copies(entries []*entry) []*http.Cookie {
	result := make([]*http.Cookie, len(entries))
	for i, e := range entries {
		c := e.c
		result[i] = &c
	}
	return result
}

func (j *Jar) Cookies(rawURL string) []*http.Cookie {
	return copies(j.selectEntries(rawURL, false, false))
}
func (j *Jar) All() []*http.Cookie { return copies(j.selectEntries("", true, false)) }

func (j *Jar) Header(rawURL string) string {
	return header(j.selectEntries(rawURL, false, true))
}

// LookupHeader is an explicit application query, even with automatic cookies disabled.
func (j *Jar) LookupHeader(rawURL string) string {
	return header(j.selectEntries(rawURL, false, false))
}

func header(entries []*entry) string {
	if len(entries) == 0 {
		return ""
	}
	size := 0
	for _, e := range entries {
		size += len(e.c.Name) + len(e.c.Value) + 5
	}
	var out strings.Builder
	out.Grow(size)
	for i, e := range entries {
		if i != 0 {
			out.WriteString("; ")
		}
		out.WriteString(e.c.Name)
		out.WriteByte('=')
		quoted := e.c.Quoted || strings.ContainsAny(e.c.Value, " ,")
		if quoted {
			out.WriteByte('"')
		}
		out.WriteString(e.c.Value)
		if quoted {
			out.WriteByte('"')
		}
	}
	return out.String()
}
