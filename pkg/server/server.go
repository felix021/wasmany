package server

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/playstore"
)

// Exported helpers wrapping internal constructors for CLI & mobile callers.
func DefaultNetPolicyConfig() NetPolicyConfig                     { return defaultNetPolicyConfig() }
func LoadNetPolicyFile(p string, cfg *NetPolicyConfig) error      { return loadNetPolicyFile(p, cfg) }
func CompileNetPolicy(cfg NetPolicyConfig) (*NetPolicy, error)    { return compileNetPolicy(cfg) }
func ParsePortCSV(csv string) ([]int, error)                      { return parsePortCSV(csv) }
func LoadAuthConfigFile(p string) (AuthConfig, error)             { return loadAuthConfigFile(p) }
func NewAuthManager(cfg AuthConfig) (*AuthManager, error)         { return newAuthManager(cfg) }

// Options configures a WasmAny HTTP/WebSocket server instance (desktop CLI or embedded mobile).
type Options struct {
	Addr        string
	WebDir      string            // Directory on disk containing web/ assets (used if WebFS == nil)
	WebFS       fs.FS             // Optional fs.FS (e.g., ZIP sub-FS from Android APK or go:embed)
	CatalogPath string            // Optional external catalog JSON file
	MaxProxyMB  int64             // Max /api/fetch response size in MB (default 64)
	Mounts      map[string]string // Extra /prefix -> disk directory static mounts
	Policy      *NetPolicy        // Required compiled NetPolicy (defaults applied if nil)
	PolicyPath  string            // Optional JSON file path backing -net-policy (for admin save-to-file)
	Auth        *AuthManager      // Optional AuthManager (disabled if nil)
	PlayVault     string            // Optional encrypted file path for multi-account Google Play vault
	MockServerURL string            // Optional local mock HTTP server URL for /api/fetch relay (sends X-WasmAny-Target-URL)
	Admin         AdminOptions      // Optional dedicated admin HTTP(S) control panel
}

type pasteEntry struct {
	Body      []byte
	MediaType string
	CreatedAt time.Time
}

type pasteStore struct {
	mu      sync.RWMutex
	entries map[string]pasteEntry
}

func newPasteStore() *pasteStore {
	return &pasteStore{entries: make(map[string]pasteEntry)}
}

func (ps *pasteStore) put(body []byte, mediaType string) string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	id := hex.EncodeToString(buf[:])
	ps.mu.Lock()
	if len(ps.entries) > 512 {
		cutoff := time.Now().Add(-2 * time.Hour)
		for k, v := range ps.entries {
			if v.CreatedAt.Before(cutoff) {
				delete(ps.entries, k)
			}
		}
	}
	ps.entries[id] = pasteEntry{Body: body, MediaType: mediaType, CreatedAt: time.Now()}
	ps.mu.Unlock()
	return id
}

func (ps *pasteStore) get(id string) (pasteEntry, bool) {
	ps.mu.RLock()
	e, ok := ps.entries[id]
	ps.mu.RUnlock()
	return e, ok
}

type localFileEntry struct {
	Name string
	Path string
}

// Instance holds a running or mountable WasmAny HTTP/WebSocket server.
type Instance struct {
	Handler    http.Handler
	Policy     *NetPolicy
	Auth       *AuthManager
	Tailscale  *TailscaleManager
	NetFS      *NetFSManager
	PlayStore  *playstore.Manager
	Audit      *AuditLog
	ListenAddr string
	PolicyPath string
	Mounts     map[string]string
	StartedAt  time.Time

	policyMu   sync.RWMutex
	policyPtr  atomic.Pointer[NetPolicy]
	maxProxyMB atomic.Int64
	localMu    sync.RWMutex
	localFile  map[string]localFileEntry
	httpSrv    *http.Server
	ln         net.Listener
	adminSrv   *http.Server
	adminLn    net.Listener
	adminURL   string
	zipCloser  io.Closer
}

// CurrentPolicy returns the active compiled NetPolicy (hot-reloadable via admin panel).
func (inst *Instance) CurrentPolicy() *NetPolicy {
	if p := inst.policyPtr.Load(); p != nil {
		return p
	}
	return inst.Policy
}

// CurrentMaxProxyMB returns the active /api/fetch response size limit in MB.
func (inst *Instance) CurrentMaxProxyMB() int64 {
	if v := inst.maxProxyMB.Load(); v > 0 {
		return v
	}
	return 512
}

// AdminURL returns the bound admin control panel URL if started, or "".
func (inst *Instance) AdminURL() string { return inst.adminURL }

// UpdatePolicy compiles cfg, atomically swaps the live NetPolicy, updates maxProxyMB,
// and optionally persists cfg back to PolicyPath.
func (inst *Instance) UpdatePolicy(cfg NetPolicyConfig, maxProxyMB int64, saveToFile bool) error {
	pol, err := compileNetPolicy(cfg)
	if err != nil {
		return err
	}
	if maxProxyMB > 0 {
		if maxProxyMB > 1024 {
			maxProxyMB = 1024
		}
		inst.maxProxyMB.Store(maxProxyMB)
	}
	inst.policyMu.Lock()
	inst.Policy = pol
	inst.policyPtr.Store(pol)
	if inst.NetFS != nil {
		inst.NetFS.policy = pol
	}
	inst.policyMu.Unlock()
	if saveToFile && inst.PolicyPath != "" {
		raw, err := json.MarshalIndent(pol.Config(), "", "  ")
		if err != nil {
			return fmt.Errorf("marshal policy: %w", err)
		}
		if err := os.WriteFile(inst.PolicyPath, append(raw, '\n'), 0o600); err != nil {
			return fmt.Errorf("write policy file %s: %w", inst.PolicyPath, err)
		}
	}
	return nil
}

// RegisterLocalFile registers a local .ipa/.apk file on disk (used by mobile "Open With" intents)
// and returns a one-time URL path (/api/local-file/<id>) readable by the embedded WebView.
func (inst *Instance) RegisterLocalFile(name, diskPath string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	id := hex.EncodeToString(buf[:])
	inst.localMu.Lock()
	inst.localFile[id] = localFileEntry{Name: name, Path: diskPath}
	inst.localMu.Unlock()
	return "/api/local-file/" + id
}

// Close shuts down a running local server and releases any open APK zip handle.
func (inst *Instance) Close() {
	if inst.Tailscale != nil {
		inst.Tailscale.Close()
	}
	if inst.adminSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = inst.adminSrv.Shutdown(ctx)
		cancel()
	}
	if inst.adminLn != nil {
		_ = inst.adminLn.Close()
	}
	if inst.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = inst.httpSrv.Shutdown(ctx)
		cancel()
	}
	if inst.ln != nil {
		_ = inst.ln.Close()
	}
	if inst.zipCloser != nil {
		_ = inst.zipCloser.Close()
	}
}

// Port returns the bound TCP port when started via StartLocal.
func (inst *Instance) Port() int {
	if inst.ln == nil {
		return 0
	}
	if ta, ok := inst.ln.Addr().(*net.TCPAddr); ok {
		return ta.Port
	}
	return 0
}

// OpenAPKWebFS opens an Android APK (ZIP) directly and returns a sub-FS rooted at prefix (e.g. "assets/web").
func OpenAPKWebFS(apkPath, prefix string) (fs.FS, io.Closer, error) {
	rc, err := zip.OpenReader(apkPath)
	if err != nil {
		return nil, nil, err
	}
	sub, err := fs.Sub(rc, strings.Trim(prefix, "/"))
	if err != nil {
		_ = rc.Close()
		return nil, nil, err
	}
	return sub, rc, nil
}

// isConfiguredEnvProxyAddr reports whether addr matches the host:port of an
// operator-configured HTTP_PROXY / HTTPS_PROXY / ALL_PROXY environment variable.
// Destination targets are still strictly checked against NetPolicy before and
// during redirects; this only prevents NetPolicy from blocking the server's own
// local/LAN outbound proxy (e.g. 127.0.0.1:3128 or corporate proxy).
func isConfiguredEnvProxyAddr(addr string) bool {
	target := strings.ToLower(strings.TrimSpace(addr))
	if target == "" {
		return false
	}
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		h := u.Hostname()
		p := u.Port()
		if p == "" {
			switch strings.ToLower(u.Scheme) {
			case "https":
				p = "443"
			case "socks5", "socks5h":
				p = "1080"
			default:
				p = "80"
			}
		}
		if strings.ToLower(net.JoinHostPort(h, p)) == target {
			return true
		}
	}
	return false
}

func newHTTPClient(getPolicy func() *NetPolicy, tsMgr *TailscaleManager) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			if req != nil && req.URL != nil && tsMgr != nil && tsMgr.ShouldRoute(req.URL.Hostname()) {
				return nil, nil
			}
			return http.ProxyFromEnvironment(req)
		},
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     60 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if tsMgr != nil && tsMgr.ShouldRoute(host) {
				return tsMgr.DialContext(ctx, network, addr)
			}
			if isConfiguredEnvProxyAddr(addr) {
				return dialer.DialContext(ctx, network, addr)
			}
			port, err := strconv.Atoi(portStr)
			if err != nil {
				return nil, fmt.Errorf("invalid port %q", portStr)
			}
			ip, err := getPolicy().ResolveAndValidate(ctx, "http", host, port)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), portStr))
		},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return fmt.Errorf("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("disallowed redirect scheme %q", req.URL.Scheme)
			}
			if tsMgr != nil && tsMgr.ShouldRoute(req.URL.Hostname()) {
				return nil
			}
			port := 80
			if req.URL.Scheme == "https" {
				port = 443
			}
			if pStr := req.URL.Port(); pStr != "" {
				if pv, err := strconv.Atoi(pStr); err == nil {
					port = pv
				}
			}
			if err := getPolicy().checkHostAndPort("http", req.URL.Hostname(), port); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}

func contentTypeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".wasm":
		return "application/wasm"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	default:
		return ""
	}
}

// serveFSWithPreGzip serves static files from any fs.FS (disk dir OR Android APK zip),
// transparently delivering pre-compressed .gz variants when the client accepts gzip.
func serveFSWithPreGzip(w http.ResponseWriter, r *http.Request, fsys fs.FS, relPath string) {
	clean := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if st, err := fs.Stat(fsys, clean); err == nil && st.IsDir() {
		clean = path.Join(clean, "index.html")
	}

	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		gzName := clean + ".gz"
		if st, err := fs.Stat(fsys, gzName); err == nil && !st.IsDir() {
			if f, err := fsys.Open(gzName); err == nil {
				defer f.Close()
				if ct := contentTypeForExt(path.Ext(clean)); ct != "" {
					w.Header().Set("Content-Type", ct)
				}
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Vary", "Accept-Encoding")
				w.Header().Set("Cache-Control", "no-cache")
				if st.Size() > 0 {
					w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
				}
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = io.Copy(w, f)
				}
				return
			}
		}
	}

	f, err := fsys.Open(clean)
	if err != nil {
		serveMissingWithBoot404(w, r, fsys, clean)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(path.Ext(clean))
	if ct := contentTypeForExt(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if ext == ".wasm" || ext == ".html" || ext == ".js" || ext == ".css" || ext == ".json" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, st.Name(), st.ModTime(), rs)
		return
	}
	if st.Size() > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, f)
	}
}

// serveMissingWithBoot404 answers a missing static path with web/404.html when the
// FS provides one. Sandboxed guest WebView iframes navigate real site paths (e.g.
// /terminal.html) directly at the studio origin; the boot-guarded 404 page keeps
// window.location.pathname alive for Tauri/SPA entry detection. iframe navigations
// get 200 so devtools stay clean; every other client keeps a proper 404 status.
func serveMissingWithBoot404(w http.ResponseWriter, r *http.Request, fsys fs.FS, clean string) {
	if clean == "404.html" || clean == "404" || clean == "api" || strings.HasPrefix(clean, "api/") {
		http.NotFound(w, r)
		return
	}
	openName := "404.html"
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		if st, err := fs.Stat(fsys, "404.html.gz"); err == nil && !st.IsDir() {
			openName = "404.html.gz"
		}
	}
	f, err := fsys.Open(openName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	status := http.StatusNotFound
	if r.Header.Get("Sec-Fetch-Dest") == "iframe" && r.Method == http.MethodGet {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if openName == "404.html.gz" {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
	}
	w.Header().Set("Cache-Control", "no-cache")
	if st.Size() > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, f)
	}
}

// New constructs a configured WasmAny server Instance without binding a socket yet.
func New(opts Options) (*Instance, error) {
	if opts.MaxProxyMB <= 0 {
		opts.MaxProxyMB = 512
	}
	var mockURL *url.URL
	var mockBase string
	if rawMock := strings.TrimSpace(opts.MockServerURL); rawMock != "" {
		parsedMock, err := url.Parse(rawMock)
		if err != nil || (parsedMock.Scheme != "http" && parsedMock.Scheme != "https") || parsedMock.Host == "" || parsedMock.RawQuery != "" || parsedMock.Fragment != "" {
			return nil, fmt.Errorf("invalid MockServerURL %q", opts.MockServerURL)
		}
		mockURL = parsedMock
		mockBase = strings.TrimRight(parsedMock.String(), "/")
	}
	netPolicy := opts.Policy
	if netPolicy == nil {
		var err error
		netPolicy, err = compileNetPolicy(defaultNetPolicyConfig())
		if err != nil {
			return nil, err
		}
	}
	authMgr := opts.Auth
	if authMgr == nil {
		var err error
		authMgr, err = newAuthManager(AuthConfig{Enabled: false})
		if err != nil {
			return nil, err
		}
	}
	webFS := opts.WebFS
	if webFS == nil {
		if opts.WebDir == "" {
			opts.WebDir = "./web"
		}
		webFS = os.DirFS(opts.WebDir)
	}

	tsMgr := NewTailscaleManager()
	netFSMgr := NewNetFSManager(netPolicy, tsMgr)
	inst := &Instance{
		Policy:     netPolicy,
		Auth:       authMgr,
		Tailscale:  tsMgr,
		NetFS:      netFSMgr,
		Audit:      newAuditLog(200),
		ListenAddr: opts.Addr,
		PolicyPath: opts.PolicyPath,
		Mounts:     opts.Mounts,
		StartedAt:  time.Now(),
		localFile:  make(map[string]localFileEntry),
	}
	inst.policyPtr.Store(netPolicy)
	inst.maxProxyMB.Store(opts.MaxProxyMB)

	client := newHTTPClient(inst.CurrentPolicy, tsMgr)
	mockClient := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	playMgr := playstore.NewManager(func() *http.Client { return client }, opts.PlayVault, os.Getenv("WASMANY_PLAY_SECRET"))
	inst.PlayStore = playMgr
	pastes := newPasteStore()
	mux := http.NewServeMux()

	authMgr.RegisterRoutes(mux)

	setAPICORS := func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	}

	tsMgr.RegisterRoutes(mux, authMgr, setAPICORS)
	netFSMgr.RegisterRoutes(mux, authMgr, setAPICORS)
	registerPlayStoreRoutes(mux, playMgr, authMgr, setAPICORS)

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`{"ok":true,"service":"wasmany-server","features":["tailscale","netfs","playstore","aab"]}`))
	})
	mux.HandleFunc("/api/net-policy", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(inst.CurrentPolicy().Summary())
	})
	mux.HandleFunc("/api/catalog", func(w http.ResponseWriter, r *http.Request) {
		if setAPICORS(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if opts.CatalogPath == "" {
			_, _ = w.Write([]byte(`{"apps":[],"rewrites":[]}`))
			return
		}
		b, err := os.ReadFile(opts.CatalogPath)
		if err != nil {
			http.Error(w, `{"error":"catalog unavailable"}`, http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(b)
	})

	// Mobile "Open With" local package stream endpoint (only serves explicitly registered files)
	mux.HandleFunc("/api/local-file/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/local-file/")
		inst.localMu.RLock()
		entry, ok := inst.localFile[id]
		inst.localMu.RUnlock()
		if !ok || entry.Path == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, entry.Path)
	})

	handleFetchRelay := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Range, X-WasmAny-Headers, X-WasmAny-Token, *")
		w.Header().Set("Access-Control-Expose-Headers", "X-Final-URL, X-WasmAny-Resp-Headers, Content-Type, Content-Length, Content-Range, Accept-Ranges, ETag, Last-Modified")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if _, status, msg := authMgr.AuthorizeRelay(r); status != 0 {
			if status == http.StatusUnauthorized {
				w.Header().Set("WWW-Authenticate", `Bearer realm="wasmany"`)
			}
			http.Error(w, msg, status)
			return
		}
		pol := inst.CurrentPolicy()
		if err := pol.CheckHTTPMethod(r.Method); err != nil {
			inst.Audit.Record("http", r.URL.Query().Get("url"), false, err.Error())
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		target := strings.TrimSpace(r.URL.Query().Get("url"))
		u, err := url.Parse(target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			http.Error(w, "invalid url parameter", http.StatusBadRequest)
			return
		}
		dstPort := 80
		if u.Scheme == "https" {
			dstPort = 443
		}
		if ps := u.Port(); ps != "" {
			if pv, perr := strconv.Atoi(ps); perr == nil {
				dstPort = pv
			}
		}
		if mockURL == nil && !tsMgr.ShouldRoute(u.Hostname()) {
			if err := pol.checkHostAndPort("http", u.Hostname(), dstPort); err != nil {
				inst.Audit.Record("http", target, false, err.Error())
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}

		method := r.Method
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
		default:
			method = http.MethodGet
		}
		var bodyReader io.Reader
		if method != http.MethodGet && method != http.MethodHead && r.Body != nil {
			bodyReader = io.LimitReader(r.Body, 16<<20)
		}
		upstreamURL := target
		if mockURL != nil {
			upstreamURL = mockBase + u.RequestURI()
		}
		req, err := http.NewRequestWithContext(r.Context(), method, upstreamURL, bodyReader)
		if err != nil {
			http.Error(w, "bad upstream request", http.StatusBadRequest)
			return
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
		if ct := r.Header.Get("Content-Type"); ct != "" && method != http.MethodGet && method != http.MethodHead {
			req.Header.Set("Content-Type", ct)
		}
		if rng := r.Header.Get("Range"); rng != "" {
			req.Header.Set("Range", rng)
		}
		streamingReq := false
		if rawHdrs := r.Header.Get("X-WasmAny-Headers"); rawHdrs != "" {
			var extra map[string]string
			if json.Unmarshal([]byte(rawHdrs), &extra) == nil {
				for k, val := range extra {
					kl := strings.ToLower(strings.TrimSpace(k))
					if kl == "" || kl == "host" || kl == "connection" || kl == "transfer-encoding" || kl == "content-length" || kl == "accept-encoding" || kl == "x-wasmany-target-url" {
						continue
					}
					if kl == "x-accept-response-streaming" && strings.EqualFold(strings.TrimSpace(val), "true") {
						streamingReq = true
					}
					req.Header.Set(k, val)
				}
			}
		}
		if mockURL != nil {
			req.Header.Set("X-WasmAny-Target-URL", target)
		}
		if streamingReq {
			sctx, scancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer scancel()
			req = req.WithContext(sctx)
		}

		activeClient := client
		if mockURL != nil {
			activeClient = mockClient
		}
		resp, err := activeClient.Do(req)
		if err != nil {
			status := http.StatusBadGateway
			if strings.Contains(err.Error(), "denied by") || strings.Contains(err.Error(), "not in allow_") || strings.Contains(err.Error(), "redirect blocked") {
				status = http.StatusForbidden
			}
			inst.Audit.Record("http", target, false, err.Error())
			http.Error(w, "upstream fetch failed: "+err.Error(), status)
			return
		}
		defer resp.Body.Close()
		inst.Audit.Record("http", target, true, fmt.Sprintf("HTTP %d", resp.StatusCode))

		for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
			if v := resp.Header.Get(h); v != "" {
				w.Header().Set(h, v)
			}
		}
		if len(resp.Header) > 0 {
			flat := make(map[string]string, len(resp.Header))
			for k, vals := range resp.Header {
				if len(vals) > 0 {
					flat[k] = strings.Join(vals, ", ")
				}
			}
			if jb, jerr := json.Marshal(flat); jerr == nil && len(jb) <= 32768 {
				w.Header().Set("X-WasmAny-Resp-Headers", string(jb))
			}
		}
		if mockURL != nil {
			w.Header().Set("X-Final-URL", target)
		} else if resp.Request != nil && resp.Request.URL != nil {
			w.Header().Set("X-Final-URL", resp.Request.URL.String())
		}
		if method == http.MethodGet || method == http.MethodHead {
			w.Header().Set("Cache-Control", "public, max-age=300")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.WriteHeader(resp.StatusCode)
		if method != http.MethodHead {
			_, _ = io.Copy(w, io.LimitReader(resp.Body, inst.CurrentMaxProxyMB()<<20))
		}
	}
	mux.HandleFunc("/api/fetch", handleFetchRelay)
	mux.HandleFunc("/api/proxy-fetch", handleFetchRelay)

	// /api/ping: ICMP echo (with automatic TCP connect RTT fallback & Tailscale routing)
	pingTimeRe := regexp.MustCompile(`time[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)
	pingTTLRe := regexp.MustCompile(`(?i)ttl[=:]\s*([0-9]+)`)
	pingIPRe := regexp.MustCompile(`\(([0-9a-fA-F:.]+)\)`)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-WasmAny-Token, *")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if _, status, msg := authMgr.AuthorizeRelay(r); status != 0 {
			http.Error(w, msg, status)
			return
		}
		host := strings.TrimSpace(r.URL.Query().Get("host"))
		if host == "" || strings.ContainsAny(host, " \t\r\n/\\;|&$`\"'") {
			http.Error(w, "invalid host", http.StatusBadRequest)
			return
		}
		count := 4
		if cs := r.URL.Query().Get("count"); cs != "" {
			if n, err := strconv.Atoi(cs); err == nil && n >= 1 {
				count = n
			}
		}
		if count > 10 {
			count = 10
		}
		timeoutSec := 3
		if ts := r.URL.Query().Get("timeout"); ts != "" {
			if n, err := strconv.Atoi(ts); err == nil && n >= 1 {
				timeoutSec = n
			}
		}
		if timeoutSec > 10 {
			timeoutSec = 10
		}

		viaTS := tsMgr != nil && tsMgr.ShouldRoute(host)
		if !viaTS {
			pol := inst.CurrentPolicy()
			if err := pol.checkHostAndPort("tcp", host, 443); err != nil {
				if err2 := pol.checkHostAndPort("tcp", host, 80); err2 != nil {
					inst.Audit.Record("ping", host, false, err.Error())
					http.Error(w, err.Error(), http.StatusForbidden)
					return
				}
			}
		}

		type pingHop struct {
			Seq   int     `json:"seq"`
			OK    bool    `json:"ok"`
			RttMs float64 `json:"rttMs"`
			TTL   int     `json:"ttl,omitempty"`
			Error string  `json:"error,omitempty"`
		}

		resolvedIP := host
		if !viaTS {
			if ips, err := net.DefaultResolver.LookupIPAddr(r.Context(), host); err == nil && len(ips) > 0 {
				resolvedIP = ips[0].IP.String()
			}
		}

		results := make([]pingHop, 0, count)
		method := "icmp"
		tcpProbe := func(seq int) pingHop {
			ports := []string{"443", "80", "22", "8080"}
			var lastErr error
			for _, port := range ports {
				t0 := time.Now()
				pctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeoutSec)*time.Second)
				var conn net.Conn
				var err error
				addr := net.JoinHostPort(host, port)
				if viaTS {
					conn, err = tsMgr.DialContext(pctx, "tcp", addr)
				} else {
					var d net.Dialer
					conn, err = d.DialContext(pctx, "tcp", addr)
				}
				cancel()
				elapsed := float64(time.Since(t0).Microseconds()) / 1000.0
				if err == nil {
					_ = conn.Close()
					return pingHop{Seq: seq, OK: true, RttMs: elapsed, TTL: 64}
				}
				if strings.Contains(strings.ToLower(err.Error()), "refused") {
					return pingHop{Seq: seq, OK: true, RttMs: elapsed, TTL: 64}
				}
				lastErr = err
			}
			msg := "timeout"
			if lastErr != nil {
				msg = lastErr.Error()
			}
			return pingHop{Seq: seq, OK: false, Error: msg}
		}

		useTCP := viaTS
		if !useTCP {
			if _, err := exec.LookPath("ping"); err != nil {
				useTCP = true
			}
		}
		if useTCP {
			method = "tcp"
		}

		for seq := 1; seq <= count; seq++ {
			if !useTCP {
				pctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeoutSec+1)*time.Second)
				t0 := time.Now()
				cmd := exec.CommandContext(pctx, "ping", "-c", "1", "-W", strconv.Itoa(timeoutSec), host)
				outBytes, err := cmd.CombinedOutput()
				cancel()
				outStr := string(outBytes)
				if m := pingIPRe.FindStringSubmatch(outStr); len(m) == 2 {
					resolvedIP = m[1]
				}
				if err == nil {
					rtt := float64(time.Since(t0).Microseconds()) / 1000.0
					if m := pingTimeRe.FindStringSubmatch(outStr); len(m) == 2 {
						if v, perr := strconv.ParseFloat(m[1], 64); perr == nil {
							rtt = v
						}
					}
					ttl := 64
					if m := pingTTLRe.FindStringSubmatch(outStr); len(m) == 2 {
						if v, perr := strconv.Atoi(m[1]); perr == nil {
							ttl = v
						}
					}
					results = append(results, pingHop{Seq: seq, OK: true, RttMs: rtt, TTL: ttl})
					continue
				}
				low := strings.ToLower(outStr)
				if seq == 1 && (strings.Contains(low, "operation not permitted") || strings.Contains(low, "socket:") || strings.Contains(low, "permission denied")) {
					useTCP = true
					method = "tcp"
					results = append(results, tcpProbe(seq))
					continue
				}
				results = append(results, pingHop{Seq: seq, OK: false, Error: "request timed out"})
			} else {
				results = append(results, tcpProbe(seq))
			}
		}

		received := 0
		minMs, maxMs, sumMs := 0.0, 0.0, 0.0
		for _, h := range results {
			if h.OK {
				if received == 0 || h.RttMs < minMs {
					minMs = h.RttMs
				}
				if h.RttMs > maxMs {
					maxMs = h.RttMs
				}
				sumMs += h.RttMs
				received++
			}
		}
		avgMs := 0.0
		if received > 0 {
			avgMs = sumMs / float64(received)
		}
		lossPct := float64(count-received) * 100.0 / float64(count)
		inst.Audit.Record("ping", host, received > 0, fmt.Sprintf("%s %d/%d avg=%.1fms", method, received, count, avgMs))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"host":         host,
			"ip":           resolvedIP,
			"method":       method,
			"viaTailscale": viaTS,
			"results":      results,
			"sent":         count,
			"received":     received,
			"lossPct":      lossPct,
			"minMs":        minMs,
			"avgMs":        avgMs,
			"maxMs":        maxMs,
		})
	})

	// Streaming AI API proxy (handles CORS-restricted LLM providers like Anthropic / custom endpoints).
	mux.HandleFunc("/api/ai/proxy", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-WasmAny-Token, *")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if _, status, msg := authMgr.AuthorizeRelay(r); status != 0 {
			http.Error(w, msg, status)
			return
		}
		var payload struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
			Body    json.RawMessage   `json:"body"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&payload); err != nil {
			http.Error(w, "invalid json payload", http.StatusBadRequest)
			return
		}
		target := strings.TrimSpace(payload.URL)
		u, err := url.Parse(target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			http.Error(w, "invalid target url", http.StatusBadRequest)
			return
		}
		dstPort := 80
		if u.Scheme == "https" {
			dstPort = 443
		}
		if ps := u.Port(); ps != "" {
			if pv, perr := strconv.Atoi(ps); perr == nil {
				dstPort = pv
			}
		}
		pol := inst.CurrentPolicy()
		if !tsMgr.ShouldRoute(u.Hostname()) {
			if err := pol.checkHostAndPort("http", u.Hostname(), dstPort); err != nil {
				inst.Audit.Record("ai", target, false, err.Error())
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
		}
		method := strings.ToUpper(strings.TrimSpace(payload.Method))
		if method == "" {
			method = http.MethodPost
		}
		var reqBody io.Reader
		if len(payload.Body) > 0 && string(payload.Body) != "null" {
			reqBody = strings.NewReader(string(payload.Body))
		}
		upReq, err := http.NewRequestWithContext(r.Context(), method, target, reqBody)
		if err != nil {
			http.Error(w, "bad upstream request", http.StatusBadRequest)
			return
		}
		upReq.Header.Set("Content-Type", "application/json")
		for k, v := range payload.Headers {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "host" || lk == "content-length" || lk == "connection" || lk == "transfer-encoding" {
				continue
			}
			upReq.Header.Set(k, v)
		}
		resp, err := client.Do(upReq)
		if err != nil {
			inst.Audit.Record("ai", target, false, err.Error())
			http.Error(w, "upstream ai error: "+err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		inst.Audit.Record("ai", target, true, fmt.Sprintf("HTTP %d", resp.StatusCode))
		if ct := resp.Header.Get("Content-Type"); ct != "" {
			w.Header().Set("Content-Type", ct)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(resp.StatusCode)
		fl, canFlush := w.(http.Flusher)
		buf := make([]byte, 4096)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				_, _ = w.Write(buf[:n])
				if canFlush {
					fl.Flush()
				}
			}
			if rerr != nil {
				break
			}
		}
	})

	mux.HandleFunc("/api/paste", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil || len(body) == 0 {
			http.Error(w, "empty body", http.StatusBadRequest)
			return
		}
		mt := r.Header.Get("Content-Type")
		if mt == "" {
			mt = "application/json; charset=utf-8"
		}
		id := pastes.put(body, mt)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"id":   id,
			"path": "/p/" + id,
		})
	})
	mux.HandleFunc("/p/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/p/")
		e, ok := pastes.get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", e.MediaType)
		_, _ = w.Write(e.Body)
	})

	mux.HandleFunc("/api/net", handleNetRelay(inst.CurrentPolicy, authMgr, tsMgr, inst.Audit))

	for prefix, dir := range opts.Mounts {
		p := prefix
		mountFS := os.DirFS(dir)
		mux.HandleFunc(p+"/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			rel := strings.TrimPrefix(r.URL.Path, p)
			serveFSWithPreGzip(w, r, mountFS, rel)
		})
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		serveFSWithPreGzip(w, r, webFS, r.URL.Path)
	})

	inst.Handler = mux
	return inst, nil
}

// StartLocal binds a local listener (e.g. "127.0.0.1:0") and serves in a background goroutine.
func StartLocal(opts Options) (*Instance, error) {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:0"
	}
	inst, err := New(opts)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		Handler:           inst.Handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	inst.ln = ln
	inst.httpSrv = srv
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[wasmany-local] serve error: %v", err)
		}
	}()
	return inst, nil
}

// ListenAndServe binds opts.Addr and blocks until the server exits.
func ListenAndServe(opts Options) error {
	if opts.Addr == "" {
		opts.Addr = ":8080"
	}
	inst, err := New(opts)
	if err != nil {
		return err
	}
	if opts.Admin.Enabled {
		if err := StartAdminServer(inst, opts.Admin); err != nil {
			return err
		}
		defer inst.Close()
	}
	srv := &http.Server{
		Addr:              opts.Addr,
		Handler:           inst.Handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("wasmany-server listening on %s (web=%s, catalog=%q, auth=%v, policy=%+v)",
		opts.Addr, opts.WebDir, opts.CatalogPath, inst.Auth.Enabled, inst.Policy.Summary())
	return srv.ListenAndServe()
}
