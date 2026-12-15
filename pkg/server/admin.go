package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// AdminOptions configures the optional dedicated HTTP(S) management control panel.
//
// Security defaults:
//   - Defaults to loopback (127.0.0.1:8089).
//   - When bound to any non-loopback address, HTTPS is mandatory (custom cert/key
//     or an auto-generated self-signed ECDSA P-256 certificate) and HTTP Basic Auth
//     is enforced (auto-generating a random password if none was provided).
type AdminOptions struct {
	Enabled       bool
	Addr          string
	TLSCertFile   string
	TLSKeyFile    string
	SelfSignedTLS bool
	Username      string
	Password      string
}

// AuditEvent captures a single relay decision for the admin control panel audit log.
type AuditEvent struct {
	Time    string `json:"time"`
	Proto   string `json:"proto"`
	Target  string `json:"target"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

// AuditLog is a bounded thread-safe ring buffer of recent network relay decisions.
type AuditLog struct {
	mu           sync.RWMutex
	events       []AuditEvent
	cap          int
	allowedTotal atomic.Int64
	blockedTotal atomic.Int64
}

func newAuditLog(capacity int) *AuditLog {
	if capacity <= 0 {
		capacity = 200
	}
	return &AuditLog{cap: capacity}
}

func (a *AuditLog) Record(proto, target string, allowed bool, reason string) {
	if a == nil {
		return
	}
	if allowed {
		a.allowedTotal.Add(1)
	} else {
		a.blockedTotal.Add(1)
	}
	ev := AuditEvent{
		Time:    time.Now().UTC().Format(time.RFC3339),
		Proto:   proto,
		Target:  target,
		Allowed: allowed,
		Reason:  reason,
	}
	a.mu.Lock()
	a.events = append(a.events, ev)
	if len(a.events) > a.cap {
		a.events = a.events[len(a.events)-a.cap:]
	}
	a.mu.Unlock()
}

func (a *AuditLog) Snapshot() ([]AuditEvent, int64, int64) {
	if a == nil {
		return nil, 0, 0
	}
	a.mu.RLock()
	out := make([]AuditEvent, len(a.events))
	// Return newest first for operator convenience.
	for i := range a.events {
		out[len(a.events)-1-i] = a.events[i]
	}
	a.mu.RUnlock()
	return out, a.allowedTotal.Load(), a.blockedTotal.Load()
}

func (a *AuditLog) Clear() {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.events = nil
	a.mu.Unlock()
}

// IsLoopbackListenAddr reports whether addr binds strictly to a loopback host
// (127.0.0.1, ::1, or localhost). Empty host (":8089"), 0.0.0.0, "::", or LAN IPs
// return false.
func IsLoopbackListenAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// GenerateSelfSignedTLSConfig creates an in-memory ECDSA P-256 self-signed TLS
// configuration suitable for the admin control panel and returns the config along
// with its SHA-256 certificate fingerprint.
func GenerateSelfSignedTLSConfig(listenAddr string) (*tls.Config, string, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", fmt.Errorf("generate ecdsa key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, "", fmt.Errorf("generate serial: %w", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"WasmAny Admin"},
			CommonName:   "wasmany-admin",
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(listenAddr)); err == nil && host != "" {
		if ip := net.ParseIP(host); ip != nil {
			if !ip.IsUnspecified() && !ip.IsLoopback() {
				tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
			}
		} else if !strings.EqualFold(host, "localhost") {
			tmpl.DNSNames = append(tmpl.DNSNames, host)
		}
	}
	if hn, err := os.Hostname(); err == nil && hn != "" && !strings.EqualFold(hn, "localhost") {
		tmpl.DNSNames = append(tmpl.DNSNames, hn)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, "", fmt.Errorf("create self-signed certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, "", fmt.Errorf("marshal ecdsa key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, "", fmt.Errorf("load self-signed keypair: %w", err)
	}
	sum := sha256.Sum256(der)
	fpParts := make([]string, len(sum))
	for i, b := range sum {
		fpParts[i] = fmt.Sprintf("%02X", b)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{tlsCert},
	}, strings.Join(fpParts, ":"), nil
}

func generateRandomPassword(numBytes int) (string, error) {
	if numBytes < 12 {
		numBytes = 15
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

type adminResolvedConfig struct {
	Addr             string
	UseTLS           bool
	SelfSigned       bool
	TLSConfig        *tls.Config
	CertFingerprint  string
	RequireBasicAuth bool
	Username         string
	Password         string
	AutoGeneratedPwd bool
}

func resolveAdminConfig(opts AdminOptions) (*adminResolvedConfig, error) {
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = "127.0.0.1:8089"
	}
	user := strings.TrimSpace(opts.Username)
	if user == "" {
		user = "admin"
	}
	pass := opts.Password
	if pass == "" {
		pass = os.Getenv("WASMANY_ADMIN_PASS")
	}
	loopback := IsLoopbackListenAddr(addr)
	res := &adminResolvedConfig{
		Addr:     addr,
		Username: user,
		Password: pass,
	}

	hasCert := strings.TrimSpace(opts.TLSCertFile) != ""
	hasKey := strings.TrimSpace(opts.TLSKeyFile) != ""
	if hasCert != hasKey {
		return nil, fmt.Errorf("both -admin-tls-cert and -admin-tls-key must be provided together")
	}

	if hasCert && hasKey {
		cert, err := tls.LoadX509KeyPair(opts.TLSCertFile, opts.TLSKeyFile)
		if err != nil {
			return nil, fmt.Errorf("load admin TLS cert/key: %w", err)
		}
		res.UseTLS = true
		res.TLSConfig = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		}
	} else if opts.SelfSignedTLS || !loopback {
		// Non-loopback bind MUST serve HTTPS; fall back to an auto-generated self-signed cert.
		tlsCfg, fp, err := GenerateSelfSignedTLSConfig(addr)
		if err != nil {
			return nil, err
		}
		res.UseTLS = true
		res.SelfSigned = true
		res.TLSConfig = tlsCfg
		res.CertFingerprint = fp
	}

	if res.Password != "" {
		res.RequireBasicAuth = true
	} else if !loopback {
		// Never expose an unauthenticated admin panel beyond loopback.
		gen, err := generateRandomPassword(15)
		if err != nil {
			return nil, fmt.Errorf("generate admin password: %w", err)
		}
		res.Password = gen
		res.RequireBasicAuth = true
		res.AutoGeneratedPwd = true
	}

	return res, nil
}

// NewAdminHandler builds the HTTP handler for the WasmAny Server admin control panel.
func NewAdminHandler(inst *Instance, resolved *adminResolvedConfig) http.Handler {
	mux := http.NewServeMux()

	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(adminPanelHTML))
	})

	mux.HandleFunc("/api/admin/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		pol := inst.CurrentPolicy()
		_, allowed, blocked := inst.Audit.Snapshot()
		scheme := "http"
		if resolved != nil && resolved.UseTLS {
			scheme = "https"
		}
		var tsStatus any
		if inst.Tailscale != nil {
			tsStatus = inst.Tailscale.Status()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"serverAddr":       inst.ListenAddr,
			"adminAddr":        resolved.Addr,
			"adminScheme":      scheme,
			"selfSignedTLS":    resolved.SelfSigned,
			"certFingerprint":  resolved.CertFingerprint,
			"basicAuthEnabled": resolved.RequireBasicAuth,
			"startedAt":        inst.StartedAt.UTC().Format(time.RFC3339),
			"uptimeSeconds":    int64(time.Since(inst.StartedAt).Seconds()),
			"maxProxyMB":       inst.CurrentMaxProxyMB(),
			"policyFile":       inst.PolicyPath,
			"authEnabled":      inst.Auth != nil && inst.Auth.Enabled,
			"mounts":           inst.Mounts,
			"policySummary":    pol.Summary(),
			"auditTotals": map[string]int64{
				"allowed": allowed,
				"blocked": blocked,
			},
			"tailscale": tsStatus,
		})
	})

	mux.HandleFunc("/api/admin/policy", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			pol := inst.CurrentPolicy()
			writeJSON(w, http.StatusOK, map[string]any{
				"config":     pol.Config(),
				"summary":    pol.Summary(),
				"maxProxyMB": inst.CurrentMaxProxyMB(),
				"policyFile": inst.PolicyPath,
			})
		case http.MethodPut, http.MethodPost:
			var req struct {
				Config     NetPolicyConfig `json:"config"`
				MaxProxyMB int64           `json:"maxProxyMB"`
				SaveToFile bool            `json:"saveToFile"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON: " + err.Error()})
				return
			}
			if err := inst.UpdatePolicy(req.Config, req.MaxProxyMB, req.SaveToFile); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			pol := inst.CurrentPolicy()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":         true,
				"config":     pol.Config(),
				"summary":    pol.Summary(),
				"maxProxyMB": inst.CurrentMaxProxyMB(),
				"saved":      req.SaveToFile && inst.PolicyPath != "",
			})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/admin/policy/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := inst.UpdatePolicy(defaultNetPolicyConfig(), 512, false); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		pol := inst.CurrentPolicy()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"config":     pol.Config(),
			"summary":    pol.Summary(),
			"maxProxyMB": inst.CurrentMaxProxyMB(),
		})
	})

	mux.HandleFunc("/api/admin/policy/test", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Proto  string `json:"proto"`
			Target string `json:"target"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON"})
			return
		}
		proto := strings.ToLower(strings.TrimSpace(req.Proto))
		if proto == "" {
			proto = "http"
		}
		target := strings.TrimSpace(req.Target)
		pol := inst.CurrentPolicy()

		host, port := "", 0
		if proto == "http" {
			method := strings.ToUpper(strings.TrimSpace(req.Method))
			if method == "" {
				method = http.MethodGet
			}
			if err := pol.CheckHTTPMethod(method); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"allowed": false, "reason": err.Error()})
				return
			}
			raw := target
			if !strings.Contains(raw, "://") {
				raw = "https://" + raw
			}
			u, err := url.Parse(raw)
			if err != nil || u.Hostname() == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"allowed": false, "reason": "invalid target URL"})
				return
			}
			host = u.Hostname()
			port = 80
			if u.Scheme == "https" {
				port = 443
			}
			if ps := u.Port(); ps != "" {
				port, _ = strconv.Atoi(ps)
			}
		} else {
			h, ps, err := net.SplitHostPort(target)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"allowed": false, "reason": "expected host:port for " + proto})
				return
			}
			host = h
			port, _ = strconv.Atoi(ps)
		}

		if inst.Tailscale != nil && inst.Tailscale.ShouldRoute(host) {
			writeJSON(w, http.StatusOK, map[string]any{
				"allowed": true,
				"via":     "tailscale",
				"host":    host,
				"port":    port,
				"reason":  "routed through connected Tailscale tailnet",
			})
			return
		}
		if err := pol.checkHostAndPort(proto, host, port); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"allowed": false, "host": host, "port": port, "reason": err.Error()})
			return
		}
		if ip := net.ParseIP(host); ip != nil {
			if err := pol.CheckIP(ip); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"allowed": false, "host": host, "port": port, "reason": err.Error()})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"allowed": true,
			"host":    host,
			"port":    port,
			"reason":  "permitted by active NetPolicy",
		})
	})

	mux.HandleFunc("/api/admin/audit", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			events, allowed, blocked := inst.Audit.Snapshot()
			writeJSON(w, http.StatusOK, map[string]any{
				"events":       events,
				"allowedTotal": allowed,
				"blockedTotal": blocked,
			})
		case http.MethodDelete:
			inst.Audit.Clear()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/admin/tailscale", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if inst.Tailscale == nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": false})
			return
		}
		writeJSON(w, http.StatusOK, inst.Tailscale.Status())
	})

	mux.HandleFunc("/api/admin/tailscale/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if inst.Tailscale != nil {
			inst.Tailscale.Disconnect()
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": inst.Tailscale.Status()})
	})

	var userHash, passHash [32]byte
	if resolved != nil && resolved.RequireBasicAuth {
		userHash = sha256.Sum256([]byte(resolved.Username))
		passHash = sha256.Sum256([]byte(resolved.Password))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if resolved != nil && resolved.RequireBasicAuth {
			u, p, ok := r.BasicAuth()
			uh := sha256.Sum256([]byte(u))
			ph := sha256.Sum256([]byte(p))
			if !ok || subtle.ConstantTimeCompare(uh[:], userHash[:]) != 1 || subtle.ConstantTimeCompare(ph[:], passHash[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="WasmAny Admin", charset="UTF-8"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// StartAdminServer binds and starts the dedicated admin control panel HTTP(S) server
// in the background, storing its listener/server on inst for graceful Close().
func StartAdminServer(inst *Instance, opts AdminOptions) error {
	resolved, err := resolveAdminConfig(opts)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", resolved.Addr)
	if err != nil {
		return fmt.Errorf("admin listen %s: %w", resolved.Addr, err)
	}
	resolved.Addr = ln.Addr().String()
	handler := NewAdminHandler(inst, resolved)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	scheme := "http"
	if resolved.UseTLS {
		scheme = "https"
		ln = tls.NewListener(ln, resolved.TLSConfig)
	}
	inst.adminSrv = srv
	inst.adminLn = ln
	inst.adminURL = fmt.Sprintf("%s://%s/", scheme, resolved.Addr)

	log.Printf("[wasmany-admin] control panel listening on %s (tls=%v, self_signed=%v, basic_auth=%v)",
		inst.adminURL, resolved.UseTLS, resolved.SelfSigned, resolved.RequireBasicAuth)
	if resolved.SelfSigned && resolved.CertFingerprint != "" {
		log.Printf("[wasmany-admin] self-signed TLS SHA-256 fingerprint: %s", resolved.CertFingerprint)
	}
	if resolved.AutoGeneratedPwd {
		log.Printf("[wasmany-admin] non-loopback bind without -admin-pass: generated temporary credentials user=%q password=%q",
			resolved.Username, resolved.Password)
	}

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[wasmany-admin] serve error: %v", err)
		}
	}()
	return nil
}

const adminPanelHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>WasmAny Server Admin Panel</title>
<style>
  :root {
    --bg: #0f172a; --panel: #1e293b; --border: #334155; --text: #f1f5f9;
    --muted: #94a3b8; --accent: #38bdf8; --ok: #22c55e; --bad: #ef4444; --warn: #f59e0b;
  }
  @media (prefers-color-scheme: light) {
    :root {
      --bg: #f8fafc; --panel: #ffffff; --border: #e2e8f0; --text: #0f172a;
      --muted: #64748b; --accent: #0284c7; --ok: #16a34a; --bad: #dc2626; --warn: #d97706;
    }
  }
  * { box-sizing: border-box; }
  body { margin: 0; font: 14px/1.5 system-ui, -apple-system, sans-serif; background: var(--bg); color: var(--text); }
  header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px;
           padding: 16px 24px; border-bottom: 1px solid var(--border); background: var(--panel); }
  h1 { margin: 0; font-size: 18px; display: flex; align-items: center; gap: 10px; }
  .badge { display: inline-flex; align-items: center; padding: 2px 8px; border-radius: 999px; font-size: 12px;
           border: 1px solid var(--border); color: var(--muted); }
  .badge.ok { border-color: var(--ok); color: var(--ok); }
  .badge.warn { border-color: var(--warn); color: var(--warn); }
  main { max-width: 1120px; margin: 20px auto; padding: 0 20px 40px; display: grid; gap: 18px; }
  .grid2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 16px; }
  .card { background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 18px; }
  .card h2 { margin: 0 0 12px; font-size: 15px; display: flex; align-items: center; justify-content: space-between; }
  .stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 12px; }
  .stat { padding: 12px; border: 1px solid var(--border); border-radius: 8px; }
  .stat .k { font-size: 12px; color: var(--muted); }
  .stat .v { font-size: 18px; font-weight: 600; margin-top: 2px; word-break: break-all; }
  label { display: block; font-size: 12px; color: var(--muted); margin: 10px 0 4px; }
  input[type=text], input[type=number], select, textarea {
    width: 100%; padding: 8px 10px; border-radius: 8px; border: 1px solid var(--border);
    background: var(--bg); color: var(--text); font: inherit;
  }
  textarea { min-height: 62px; resize: vertical; font-family: ui-monospace, monospace; font-size: 12px; }
  .toggles { display: flex; flex-wrap: wrap; gap: 14px; margin: 8px 0 12px; }
  .toggles label { display: inline-flex; align-items: center; gap: 6px; margin: 0; color: var(--text); font-size: 13px; cursor: pointer; }
  .row { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; margin-top: 14px; }
  button { padding: 8px 14px; border-radius: 8px; border: 1px solid var(--border); background: var(--panel);
           color: var(--text); cursor: pointer; font: inherit; font-weight: 500; }
  button.primary { background: var(--accent); border-color: var(--accent); color: #fff; }
  button.danger { border-color: var(--bad); color: var(--bad); }
  button:hover { opacity: 0.9; }
  .msg { font-size: 13px; margin-left: 6px; }
  .msg.ok { color: var(--ok); }
  .msg.bad { color: var(--bad); }
  table { width: 100%; border-collapse: collapse; font-size: 12px; }
  th, td { text-align: left; padding: 6px 8px; border-bottom: 1px solid var(--border); vertical-align: top; }
  th { color: var(--muted); font-weight: 500; }
  .mono { font-family: ui-monospace, monospace; word-break: break-all; }
  .pill-ok { color: var(--ok); font-weight: 600; }
  .pill-bad { color: var(--bad); font-weight: 600; }
</style>
</head>
<body>
<header>
  <h1><span data-i="title">WasmAny Server Admin Panel</span> <span id="hdrScheme" class="badge">...</span> <span id="hdrAuth" class="badge">...</span></h1>
  <div class="row" style="margin:0">
    <select id="langSel" style="width:auto;padding:6px 10px" onchange="setLang(this.value)">
      <option value="zh">中文</option>
      <option value="en">English</option>
      <option value="ja">日本語</option>
      <option value="fr">Français</option>
      <option value="es">Español</option>
      <option value="ru">Русский</option>
    </select>
    <button onclick="refreshAll()" data-i="refresh">刷新状态</button>
  </div>
</header>
<main>
  <section class="card">
    <h2><span data-i="overview">运行概览</span> <span id="uptimeBadge" class="badge">-</span></h2>
    <div class="stats">
      <div class="stat"><div class="k" data-i="stServer">主服务地址</div><div class="v mono" id="stServerAddr">-</div></div>
      <div class="stat"><div class="k" data-i="stAdmin">控制面板</div><div class="v mono" id="stAdminAddr">-</div></div>
      <div class="stat"><div class="k" data-i="stCounts">放行 / 拦截</div><div class="v" id="stAuditCounts">0 / 0</div></div>
      <div class="stat"><div class="k" data-i="stAuth">OAuth / Relay 鉴权</div><div class="v" id="stAuth">-</div></div>
      <div class="stat"><div class="k" data-i="stTS">Tailscale 状态</div><div class="v" id="stTS">-</div></div>
    </div>
    <div id="tsRow" class="row" style="display:none">
      <span class="mono" id="tsDetail" style="font-size:12px;color:var(--muted)"></span>
      <button class="danger" onclick="disconnectTS()" data-i="disconnectTS">断开 Tailscale</button>
    </div>
  </section>

  <section class="card">
    <h2 data-i="policyTitle">网络安全策略（实时热生效）</h2>
    <div class="toggles">
      <label><input type="checkbox" id="pHTTP"> <span data-i="enHTTP">启用 HTTP 转发 (/api/fetch)</span></label>
      <label><input type="checkbox" id="pTCP"> <span data-i="enTCP">启用 TCP 隧道 (/api/net)</span></label>
      <label><input type="checkbox" id="pUDP"> <span data-i="enUDP">启用 UDP 隧道 (/api/net)</span></label>
      <label><input type="checkbox" id="pPriv"> <span data-i="alPriv">允许私网 LAN (RFC1918)</span></label>
      <label><input type="checkbox" id="pLoop"> <span data-i="alLoop">允许回环地址 (127.0.0.1 / ::1)</span></label>
    </div>
    <div class="grid2">
      <div>
        <label data-i="allowHostsLbl">允许域名白名单 (每行一个或逗号分隔，支持 *.example.com)</label>
        <textarea id="pAllowHosts" data-ip="allowHostsPh" placeholder="留空表示不限制域名白名单"></textarea>
        <label data-i="denyHostsLbl">拒绝域名黑名单</label>
        <textarea id="pDenyHosts" data-ip="denyHostsPh" placeholder="例如 *.internal"></textarea>
        <label data-i="allowPortsLbl">允许目标端口 (逗号分隔，留空不限)</label>
        <input type="text" id="pAllowPorts" placeholder="80,443,8080">
        <label data-i="denyPortsLbl">拒绝目标端口 (逗号分隔)</label>
        <input type="text" id="pDenyPorts" placeholder="22,25,3306">
      </div>
      <div>
        <label data-i="allowCIDRsLbl">允许 CIDR / IP 白名单 (每行一个或逗号分隔)</label>
        <textarea id="pAllowCIDRs" data-ip="allowCIDRsPh" placeholder="例如 10.20.0.5/32"></textarea>
        <label data-i="denyCIDRsLbl">拒绝 CIDR / IP 黑名单 (优先于允许私网)</label>
        <textarea id="pDenyCIDRs" data-ip="denyCIDRsPh" placeholder="例如 192.168.1.0/24"></textarea>
        <label data-i="methodsLbl">允许 HTTP 方法 (逗号分隔)</label>
        <input type="text" id="pMethods" placeholder="GET,HEAD,POST,OPTIONS">
        <label data-i="maxMBLbl">单次 /api/fetch 响应体积上限 (MB)</label>
        <input type="number" id="pMaxMB" min="1" max="1024" value="512">
      </div>
    </div>
    <div class="row">
      <button class="primary" onclick="savePolicy(false)" data-i="applyBtn">应用策略</button>
      <button id="btnSaveFile" style="display:none" onclick="savePolicy(true)" data-i="saveFileBtn">应用并写入策略文件</button>
      <button onclick="resetPolicy()" data-i="resetBtn">恢复默认策略</button>
      <span id="policyMsg" class="msg"></span>
    </div>
  </section>

  <section class="card">
    <h2 data-i="testTitle">策略连通性测试</h2>
    <div class="row" style="margin-top:0">
      <select id="tProto" style="width:110px">
        <option value="http">HTTP</option>
        <option value="tcp">TCP</option>
        <option value="udp">UDP</option>
      </select>
      <input type="text" id="tTarget" style="flex:1;min-width:220px" data-ip="testPh" placeholder="https://example.com 或 10.0.0.1:443">
      <button class="primary" onclick="testPolicy()" data-i="testBtn">测试规则</button>
    </div>
    <div id="testResult" class="msg" style="margin:10px 0 0"></div>
  </section>

  <section class="card">
    <h2>
      <span data-i="auditTitle">转发审计日志（最近 200 条）</span>
      <button onclick="clearAudit()" data-i="clearAudit">清空日志</button>
    </h2>
    <div style="overflow:auto;max-height:320px">
      <table>
        <thead><tr><th data-i="colTime">时间 (UTC)</th><th data-i="colProto">协议</th><th data-i="colTarget">目标</th><th data-i="colRes">结果</th><th data-i="colReason">说明</th></tr></thead>
        <tbody id="auditBody"><tr><td colspan="5" style="color:var(--muted)" data-i="noRecords">暂无记录</td></tr></tbody>
      </table>
    </div>
  </section>
</main>
<script>
const I18N = {
  zh: {
    title: 'WasmAny Server 控制面板', refresh: '刷新状态', overview: '运行概览',
    stServer: '主服务地址', stAdmin: '控制面板', stCounts: '放行 / 拦截', stAuth: 'OAuth / Relay 鉴权', stTS: 'Tailscale 状态',
    disconnectTS: '断开 Tailscale', policyTitle: '网络安全策略（实时热生效）',
    enHTTP: '启用 HTTP 转发 (/api/fetch)', enTCP: '启用 TCP 隧道 (/api/net)', enUDP: '启用 UDP 隧道 (/api/net)',
    alPriv: '允许私网 LAN (RFC1918)', alLoop: '允许回环地址 (127.0.0.1 / ::1)',
    allowHostsLbl: '允许域名白名单 (每行一个或逗号分隔，支持 *.example.com)', allowHostsPh: '留空表示不限制域名白名单',
    denyHostsLbl: '拒绝域名黑名单', denyHostsPh: '例如 *.internal',
    allowPortsLbl: '允许目标端口 (逗号分隔，留空不限)', denyPortsLbl: '拒绝目标端口 (逗号分隔)',
    allowCIDRsLbl: '允许 CIDR / IP 白名单 (每行一个或逗号分隔)', allowCIDRsPh: '例如 10.20.0.5/32',
    denyCIDRsLbl: '拒绝 CIDR / IP 黑名单 (优先于允许私网)', denyCIDRsPh: '例如 192.168.1.0/24',
    methodsLbl: '允许 HTTP 方法 (逗号分隔)', maxMBLbl: '单次 /api/fetch 响应体积上限 (MB)',
    applyBtn: '应用策略', saveFileBtn: '应用并写入策略文件', resetBtn: '恢复默认策略',
    testTitle: '策略连通性测试', testPh: 'https://example.com 或 10.0.0.1:443', testBtn: '测试规则',
    auditTitle: '转发审计日志（最近 200 条）', clearAudit: '清空日志',
    colTime: '时间 (UTC)', colProto: '协议', colTarget: '目标', colRes: '结果', colReason: '说明', noRecords: '暂无记录',
    selfSigned: '(自签名)', authOn: 'Basic Auth 已启用', authOff: '无密码 (仅本机)',
    uptime: '运行 ', enabled: '已启用', disabled: '未启用',
    allow: '放行', block: '拦截', applied: '已实时生效', appliedSaved: '已生效并写回策略文件',
    resetOk: '已恢复默认安全策略', loadErr: '加载失败: ', saveErr: '保存失败: ', resetErr: '重置失败: ', testErr: '测试出错: ',
    testAllow: '✓ 放行: ', testBlock: '✗ 拦截: '
  },
  en: {
    title: 'WasmAny Server Admin Panel', refresh: 'Refresh', overview: 'Overview',
    stServer: 'Server Address', stAdmin: 'Admin Panel', stCounts: 'Allowed / Blocked', stAuth: 'OAuth / Relay Auth', stTS: 'Tailscale Status',
    disconnectTS: 'Disconnect Tailscale', policyTitle: 'Network Security Policy (Live Hot-Reload)',
    enHTTP: 'Enable HTTP Relay (/api/fetch)', enTCP: 'Enable TCP Tunnel (/api/net)', enUDP: 'Enable UDP Tunnel (/api/net)',
    alPriv: 'Allow Private LAN (RFC1918)', alLoop: 'Allow Loopback (127.0.0.1 / ::1)',
    allowHostsLbl: 'Allowed Hosts (one per line or comma-separated, supports *.example.com)', allowHostsPh: 'Leave empty for no host allowlist',
    denyHostsLbl: 'Denied Hosts', denyHostsPh: 'e.g. *.internal',
    allowPortsLbl: 'Allowed Target Ports (comma-separated, empty = any)', denyPortsLbl: 'Denied Target Ports (comma-separated)',
    allowCIDRsLbl: 'Allowed CIDRs / IPs (one per line or comma-separated)', allowCIDRsPh: 'e.g. 10.20.0.5/32',
    denyCIDRsLbl: 'Denied CIDRs / IPs (overrides Allow Private)', denyCIDRsPh: 'e.g. 192.168.1.0/24',
    methodsLbl: 'Allowed HTTP Methods (comma-separated)', maxMBLbl: 'Max /api/fetch Response Size (MB)',
    applyBtn: 'Apply Policy', saveFileBtn: 'Apply & Write Policy File', resetBtn: 'Reset Defaults',
    testTitle: 'Policy Connectivity Tester', testPh: 'https://example.com or 10.0.0.1:443', testBtn: 'Test Rule',
    auditTitle: 'Relay Audit Log (Last 200)', clearAudit: 'Clear Log',
    colTime: 'Time (UTC)', colProto: 'Proto', colTarget: 'Target', colRes: 'Result', colReason: 'Reason', noRecords: 'No records yet',
    selfSigned: '(Self-Signed)', authOn: 'Basic Auth On', authOff: 'No Password (Localhost)',
    uptime: 'Uptime ', enabled: 'Enabled', disabled: 'Disabled',
    allow: 'Allowed', block: 'Blocked', applied: 'Applied live', appliedSaved: 'Applied & saved to policy file',
    resetOk: 'Restored default security policy', loadErr: 'Load failed: ', saveErr: 'Save failed: ', resetErr: 'Reset failed: ', testErr: 'Test error: ',
    testAllow: '✓ Allowed: ', testBlock: '✗ Blocked: '
  },
  ja: {
    title: 'WasmAny Server 管理パネル', refresh: '更新', overview: '稼働概要',
    stServer: 'サーバーアドレス', stAdmin: '管理パネル', stCounts: '許可 / 拒否', stAuth: 'OAuth / Relay 認証', stTS: 'Tailscale 状態',
    disconnectTS: 'Tailscale 切断', policyTitle: 'ネットワークセキュリティポリシー (即時反映)',
    enHTTP: 'HTTP リレーを有効化 (/api/fetch)', enTCP: 'TCP トンネルを有効化 (/api/net)', enUDP: 'UDP トンネルを有効化 (/api/net)',
    alPriv: 'プライベート LAN を許可 (RFC1918)', alLoop: 'ループバックを許可 (127.0.0.1 / ::1)',
    allowHostsLbl: '許可ホスト (改行またはカンマ区切り、*.example.com 可)', allowHostsPh: '空欄でホワイトリスト制限なし',
    denyHostsLbl: '拒否ホスト', denyHostsPh: '例: *.internal',
    allowPortsLbl: '許可ポート (カンマ区切り)', denyPortsLbl: '拒否ポート (カンマ区切り)',
    allowCIDRsLbl: '許可 CIDR / IP', allowCIDRsPh: '例: 10.20.0.5/32',
    denyCIDRsLbl: '拒否 CIDR / IP (LAN許可より優先)', denyCIDRsPh: '例: 192.168.1.0/24',
    methodsLbl: '許可 HTTP メソッド', maxMBLbl: '/api/fetch 最大レスポンスサイズ (MB)',
    applyBtn: 'ポリシーを適用', saveFileBtn: '適用してファイル保存', resetBtn: '初期値に戻す',
    testTitle: 'ポリシー疎通テスト', testPh: 'https://example.com または 10.0.0.1:443', testBtn: 'ルールをテスト',
    auditTitle: 'リレー監査ログ (直近 200 件)', clearAudit: 'ログを消去',
    colTime: '時刻 (UTC)', colProto: 'プロトコル', colTarget: '宛先', colRes: '結果', colReason: '理由', noRecords: '記録なし',
    selfSigned: '(自己署名)', authOn: 'Basic Auth 有効', authOff: 'パスワードなし (ローカル)',
    uptime: '稼働 ', enabled: '有効', disabled: '無効',
    allow: '許可', block: '拒否', applied: '即時反映しました', appliedSaved: '反映しファイルに保存しました',
    resetOk: 'デフォルトポリシーに戻しました', loadErr: '読込失敗: ', saveErr: '保存失敗: ', resetErr: 'リセット失敗: ', testErr: 'テストエラー: ',
    testAllow: '✓ 許可: ', testBlock: '✗ 拒否: '
  },
  fr: {
    title: 'Panneau Admin WasmAny Server', refresh: 'Actualiser', overview: 'Aperçu',
    stServer: 'Adresse Serveur', stAdmin: 'Panneau Admin', stCounts: 'Autorisés / Bloqués', stAuth: 'Auth OAuth / Relay', stTS: 'État Tailscale',
    disconnectTS: 'Déconnecter Tailscale', policyTitle: 'Politique de sécurité réseau (à chaud)',
    enHTTP: 'Activer relais HTTP (/api/fetch)', enTCP: 'Activer tunnel TCP (/api/net)', enUDP: 'Activer tunnel UDP (/api/net)',
    alPriv: 'Autoriser LAN privé (RFC1918)', alLoop: 'Autoriser Loopback (127.0.0.1 / ::1)',
    allowHostsLbl: 'Hôtes autorisés (ligne ou virgule, *.example.com)', allowHostsPh: 'Vide = aucune liste blanche',
    denyHostsLbl: 'Hôtes refusés', denyHostsPh: 'ex. *.internal',
    allowPortsLbl: 'Ports autorisés (virgules)', denyPortsLbl: 'Ports refusés (virgules)',
    allowCIDRsLbl: 'CIDR / IP autorisés', allowCIDRsPh: 'ex. 10.20.0.5/32',
    denyCIDRsLbl: 'CIDR / IP refusés', denyCIDRsPh: 'ex. 192.168.1.0/24',
    methodsLbl: 'Méthodes HTTP autorisées', maxMBLbl: 'Taille max /api/fetch (Mo)',
    applyBtn: 'Appliquer', saveFileBtn: 'Appliquer & Enregistrer', resetBtn: 'Réinitialiser',
    testTitle: 'Testeur de règles', testPh: 'https://example.com ou 10.0.0.1:443', testBtn: 'Tester',
    auditTitle: 'Journal d’audit (200 derniers)', clearAudit: 'Vider',
    colTime: 'Heure (UTC)', colProto: 'Proto', colTarget: 'Cible', colRes: 'Résultat', colReason: 'Raison', noRecords: 'Aucun événement',
    selfSigned: '(Auto-signé)', authOn: 'Basic Auth activé', authOff: 'Sans mot de passe (local)',
    uptime: 'Actif ', enabled: 'Activé', disabled: 'Désactivé',
    allow: 'Autorisé', block: 'Bloqué', applied: 'Appliqué à chaud', appliedSaved: 'Appliqué et enregistré',
    resetOk: 'Politique par défaut restaurée', loadErr: 'Erreur chargement: ', saveErr: 'Erreur sauvegarde: ', resetErr: 'Erreur réinit.: ', testErr: 'Erreur test: ',
    testAllow: '✓ Autorisé: ', testBlock: '✗ Bloqué: '
  },
  es: {
    title: 'Panel Admin WasmAny Server', refresh: 'Actualizar', overview: 'Resumen',
    stServer: 'Dirección Servidor', stAdmin: 'Panel Admin', stCounts: 'Permitidos / Bloqueados', stAuth: 'Auth OAuth / Relay', stTS: 'Estado Tailscale',
    disconnectTS: 'Desconectar Tailscale', policyTitle: 'Política de seguridad de red (en vivo)',
    enHTTP: 'Habilitar relay HTTP (/api/fetch)', enTCP: 'Habilitar túnel TCP (/api/net)', enUDP: 'Habilitar túnel UDP (/api/net)',
    alPriv: 'Permitir LAN privada (RFC1918)', alLoop: 'Permitir Loopback (127.0.0.1 / ::1)',
    allowHostsLbl: 'Dominios permitidos (línea o coma, *.example.com)', allowHostsPh: 'Vacío = sin lista blanca',
    denyHostsLbl: 'Dominios denegados', denyHostsPh: 'ej. *.internal',
    allowPortsLbl: 'Puertos permitidos (comas)', denyPortsLbl: 'Puertos denegados (comas)',
    allowCIDRsLbl: 'CIDR / IP permitidos', allowCIDRsPh: 'ej. 10.20.0.5/32',
    denyCIDRsLbl: 'CIDR / IP denegados', denyCIDRsPh: 'ej. 192.168.1.0/24',
    methodsLbl: 'Métodos HTTP permitidos', maxMBLbl: 'Tamaño máx. /api/fetch (MB)',
    applyBtn: 'Aplicar política', saveFileBtn: 'Aplicar y guardar archivo', resetBtn: 'Restaurar valores',
    testTitle: 'Probador de reglas', testPh: 'https://example.com o 10.0.0.1:443', testBtn: 'Probar regla',
    auditTitle: 'Registro de auditoría (últimos 200)', clearAudit: 'Limpiar',
    colTime: 'Hora (UTC)', colProto: 'Proto', colTarget: 'Destino', colRes: 'Resultado', colReason: 'Motivo', noRecords: 'Sin registros',
    selfSigned: '(Autofirmado)', authOn: 'Basic Auth activo', authOff: 'Sin contraseña (local)',
    uptime: 'Activo ', enabled: 'Activo', disabled: 'Inactivo',
    allow: 'Permitido', block: 'Bloqueado', applied: 'Aplicado en vivo', appliedSaved: 'Aplicado y guardado',
    resetOk: 'Política predeterminada restaurada', loadErr: 'Error al cargar: ', saveErr: 'Error al guardar: ', resetErr: 'Error al restablecer: ', testErr: 'Error de prueba: ',
    testAllow: '✓ Permitido: ', testBlock: '✗ Bloqueado: '
  },
  ru: {
    title: 'Панель управления WasmAny Server', refresh: 'Обновить', overview: 'Обзор',
    stServer: 'Адрес сервера', stAdmin: 'Панель админа', stCounts: 'Разрешено / Блок.', stAuth: 'OAuth / Relay Auth', stTS: 'Статус Tailscale',
    disconnectTS: 'Отключить Tailscale', policyTitle: 'Политика безопасности сети (на лету)',
    enHTTP: 'Включить HTTP ретранслятор (/api/fetch)', enTCP: 'Включить TCP туннель (/api/net)', enUDP: 'Включить UDP туннель (/api/net)',
    alPriv: 'Разрешить частную LAN (RFC1918)', alLoop: 'Разрешить Loopback (127.0.0.1 / ::1)',
    allowHostsLbl: 'Разрешённые домены (построчно или через запятую)', allowHostsPh: 'Пусто = без белого списка',
    denyHostsLbl: 'Запрещённые домены', denyHostsPh: 'напр. *.internal',
    allowPortsLbl: 'Разрешённые порты (через запятую)', denyPortsLbl: 'Запрещённые порты (через запятую)',
    allowCIDRsLbl: 'Разрешённые CIDR / IP', allowCIDRsPh: 'напр. 10.20.0.5/32',
    denyCIDRsLbl: 'Запрещённые CIDR / IP', denyCIDRsPh: 'напр. 192.168.1.0/24',
    methodsLbl: 'Разрешённые HTTP методы', maxMBLbl: 'Макс. размер ответа /api/fetch (МБ)',
    applyBtn: 'Применить', saveFileBtn: 'Применить и сохранить файл', resetBtn: 'Сбросить',
    testTitle: 'Проверка правил политики', testPh: 'https://example.com или 10.0.0.1:443', testBtn: 'Проверить',
    auditTitle: 'Журнал аудита (последние 200)', clearAudit: 'Очистить',
    colTime: 'Время (UTC)', colProto: 'Прот.', colTarget: 'Цель', colRes: 'Итог', colReason: 'Причина', noRecords: 'Нет записей',
    selfSigned: '(Самоподп.)', authOn: 'Basic Auth вкл.', authOff: 'Без пароля (локально)',
    uptime: 'Аптайм ', enabled: 'Включено', disabled: 'Выключено',
    allow: 'Разрешено', block: 'Блокировано', applied: 'Применено на лету', appliedSaved: 'Применено и сохранено в файл',
    resetOk: 'Политика сброшена по умолчанию', loadErr: 'Ошибка загрузки: ', saveErr: 'Ошибка сохранения: ', resetErr: 'Ошибка сброса: ', testErr: 'Ошибка теста: ',
    testAllow: '✓ Разрешено: ', testBlock: '✗ Блокировано: '
  }
};
let curLang = (() => {
  try { const s = localStorage.getItem('wasmany_admin_lang'); if (s && I18N[s]) return s; } catch (_) {}
  const n = (navigator.language || 'en').toLowerCase();
  if (n.startsWith('zh')) return 'zh';
  if (n.startsWith('ja')) return 'ja';
  if (n.startsWith('fr')) return 'fr';
  if (n.startsWith('es')) return 'es';
  if (n.startsWith('ru')) return 'ru';
  return 'en';
})();
const t = k => (I18N[curLang] && I18N[curLang][k]) || I18N.en[k] || k;
let lastStatus = null, lastAudit = [];
function applyLang() {
  document.documentElement.lang = curLang;
  document.title = t('title');
  const sel = document.getElementById('langSel');
  if (sel) sel.value = curLang;
  document.querySelectorAll('[data-i]').forEach(el => { el.textContent = t(el.getAttribute('data-i')); });
  document.querySelectorAll('[data-ip]').forEach(el => { el.placeholder = t(el.getAttribute('data-ip')); });
  if (lastStatus) renderStatus(lastStatus);
  renderAudit(lastAudit);
}
function setLang(l) {
  if (!I18N[l]) return;
  curLang = l;
  try { localStorage.setItem('wasmany_admin_lang', l); } catch (_) {}
  applyLang();
}

const splitList = s => (s || '').split(/[\n,]+/).map(x => x.trim()).filter(Boolean);
const splitPorts = s => splitList(s).map(x => parseInt(x, 10)).filter(n => Number.isFinite(n) && n > 0 && n <= 65535);

async function api(path, opts) {
  const res = await fetch(path, opts);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
  return data;
}

function fillPolicy(cfg, maxMB, policyFile) {
  document.getElementById('pHTTP').checked = cfg.enable_http !== false;
  document.getElementById('pTCP').checked = cfg.enable_tcp !== false;
  document.getElementById('pUDP').checked = cfg.enable_udp !== false;
  document.getElementById('pPriv').checked = !!cfg.allow_private;
  document.getElementById('pLoop').checked = !!cfg.allow_loopback;
  document.getElementById('pAllowHosts').value = (cfg.allow_hosts || []).join('\n');
  document.getElementById('pDenyHosts').value = (cfg.deny_hosts || []).join('\n');
  document.getElementById('pAllowCIDRs').value = (cfg.allow_cidrs || []).join('\n');
  document.getElementById('pDenyCIDRs').value = (cfg.deny_cidrs || []).join('\n');
  document.getElementById('pAllowPorts').value = (cfg.allow_ports || []).join(',');
  document.getElementById('pDenyPorts').value = (cfg.deny_ports || []).join(',');
  document.getElementById('pMethods').value = (cfg.http_allow_methods || ['GET','HEAD','POST','OPTIONS']).join(',');
  document.getElementById('pMaxMB').value = maxMB || 512;
  document.getElementById('btnSaveFile').style.display = policyFile ? '' : 'none';
}

function renderStatus(st) {
  lastStatus = st;
  document.getElementById('hdrScheme').textContent = (st.adminScheme || 'http').toUpperCase() + (st.selfSignedTLS ? ' ' + t('selfSigned') : '');
  document.getElementById('hdrScheme').className = 'badge ' + (st.adminScheme === 'https' ? 'ok' : '');
  document.getElementById('hdrAuth').textContent = st.basicAuthEnabled ? t('authOn') : t('authOff');
  document.getElementById('hdrAuth').className = 'badge ' + (st.basicAuthEnabled ? 'ok' : 'warn');
  document.getElementById('uptimeBadge').textContent = t('uptime') + st.uptimeSeconds + 's';
  document.getElementById('stServerAddr').textContent = st.serverAddr || '-';
  document.getElementById('stAdminAddr').textContent = st.adminAddr || '-';
  document.getElementById('stAuditCounts').textContent = (st.auditTotals?.allowed || 0) + ' / ' + (st.auditTotals?.blocked || 0);
  document.getElementById('stAuth').textContent = st.authEnabled ? t('enabled') : t('disabled');
  const ts = st.tailscale || {};
  document.getElementById('stTS').textContent = ts.state || 'disconnected';
  const tsRow = document.getElementById('tsRow');
  if (ts.state && ts.state !== 'disconnected') {
    tsRow.style.display = '';
    const detailParts = [ts.selfIp || ts.ip, ts.selfHostName || ts.hostname, ts.state !== 'connected' ? ts.authUrl : ''].filter(Boolean);
    document.getElementById('tsDetail').textContent = detailParts.join(' · ');
  } else {
    tsRow.style.display = 'none';
  }
}

async function refreshAll() {
  try {
    const [st, pol, aud] = await Promise.all([
      api('/api/admin/status'),
      api('/api/admin/policy'),
      api('/api/admin/audit')
    ]);
    renderStatus(st);
    fillPolicy(pol.config || {}, pol.maxProxyMB, pol.policyFile);
    renderAudit(aud.events || []);
  } catch (e) {
    document.getElementById('policyMsg').className = 'msg bad';
    document.getElementById('policyMsg').textContent = t('loadErr') + e.message;
  }
}

function renderAudit(events) {
  lastAudit = events || [];
  const tb = document.getElementById('auditBody');
  if (!lastAudit.length) {
    tb.innerHTML = '<tr><td colspan="5" style="color:var(--muted)">' + esc(t('noRecords')) + '</td></tr>';
    return;
  }
  tb.innerHTML = lastAudit.map(ev => '<tr>' +
    '<td class="mono">' + esc(ev.time) + '</td>' +
    '<td>' + esc((ev.proto || '').toUpperCase()) + '</td>' +
    '<td class="mono">' + esc(ev.target) + '</td>' +
    '<td class="' + (ev.allowed ? 'pill-ok' : 'pill-bad') + '">' + esc(ev.allowed ? t('allow') : t('block')) + '</td>' +
    '<td>' + esc(ev.reason || '') + '</td></tr>').join('');
}

function esc(s) {
  return String(s || '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

async function savePolicy(saveToFile) {
  const msg = document.getElementById('policyMsg');
  try {
    const payload = {
      config: {
        enable_http: document.getElementById('pHTTP').checked,
        enable_tcp: document.getElementById('pTCP').checked,
        enable_udp: document.getElementById('pUDP').checked,
        allow_private: document.getElementById('pPriv').checked,
        allow_loopback: document.getElementById('pLoop').checked,
        allow_hosts: splitList(document.getElementById('pAllowHosts').value),
        deny_hosts: splitList(document.getElementById('pDenyHosts').value),
        allow_cidrs: splitList(document.getElementById('pAllowCIDRs').value),
        deny_cidrs: splitList(document.getElementById('pDenyCIDRs').value),
        allow_ports: splitPorts(document.getElementById('pAllowPorts').value),
        deny_ports: splitPorts(document.getElementById('pDenyPorts').value),
        http_allow_methods: splitList(document.getElementById('pMethods').value).map(x => x.toUpperCase())
      },
      maxProxyMB: parseInt(document.getElementById('pMaxMB').value, 10) || 512,
      saveToFile: !!saveToFile
    };
    const r = await api('/api/admin/policy', {
      method: 'PUT',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(payload)
    });
    msg.className = 'msg ok';
    msg.textContent = r.saved ? t('appliedSaved') : t('applied');
  } catch (e) {
    msg.className = 'msg bad';
    msg.textContent = t('saveErr') + e.message;
  }
}

async function resetPolicy() {
  const msg = document.getElementById('policyMsg');
  try {
    const r = await api('/api/admin/policy/reset', {method: 'POST'});
    fillPolicy(r.config || {}, r.maxProxyMB, document.getElementById('btnSaveFile').style.display !== 'none');
    msg.className = 'msg ok';
    msg.textContent = t('resetOk');
  } catch (e) {
    msg.className = 'msg bad';
    msg.textContent = t('resetErr') + e.message;
  }
}

async function testPolicy() {
  const el = document.getElementById('testResult');
  try {
    const r = await api('/api/admin/policy/test', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({
        proto: document.getElementById('tProto').value,
        target: document.getElementById('tTarget').value
      })
    });
    el.className = 'msg ' + (r.allowed ? 'ok' : 'bad');
    el.textContent = (r.allowed ? t('testAllow') : t('testBlock')) + (r.reason || '');
  } catch (e) {
    el.className = 'msg bad';
    el.textContent = t('testErr') + e.message;
  }
}

async function clearAudit() {
  await api('/api/admin/audit', {method: 'DELETE'});
  refreshAll();
}

async function disconnectTS() {
  await api('/api/admin/tailscale/disconnect', {method: 'POST'});
  refreshAll();
}

applyLang();
refreshAll();
setInterval(() => api('/api/admin/audit').then(a => renderAudit(a.events || [])).catch(() => {}), 5000);
</script>
</body>
</html>
`
