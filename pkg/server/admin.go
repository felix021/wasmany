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
		if err := inst.UpdatePolicy(defaultNetPolicyConfig(), 64, false); err != nil {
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
  <h1>WasmAny Server 控制面板 <span id="hdrScheme" class="badge">...</span> <span id="hdrAuth" class="badge">...</span></h1>
  <div class="row" style="margin:0">
    <button onclick="refreshAll()">刷新状态</button>
  </div>
</header>
<main>
  <section class="card">
    <h2>运行概览 <span id="uptimeBadge" class="badge">-</span></h2>
    <div class="stats">
      <div class="stat"><div class="k">主服务地址</div><div class="v mono" id="stServerAddr">-</div></div>
      <div class="stat"><div class="k">控制面板</div><div class="v mono" id="stAdminAddr">-</div></div>
      <div class="stat"><div class="k">放行 / 拦截</div><div class="v" id="stAuditCounts">0 / 0</div></div>
      <div class="stat"><div class="k">OAuth / Relay 鉴权</div><div class="v" id="stAuth">-</div></div>
      <div class="stat"><div class="k">Tailscale 状态</div><div class="v" id="stTS">-</div></div>
    </div>
    <div id="tsRow" class="row" style="display:none">
      <span class="mono" id="tsDetail" style="font-size:12px;color:var(--muted)"></span>
      <button class="danger" onclick="disconnectTS()">断开 Tailscale</button>
    </div>
  </section>

  <section class="card">
    <h2>网络安全策略（实时热生效）</h2>
    <div class="toggles">
      <label><input type="checkbox" id="pHTTP"> 启用 HTTP 转发 (/api/fetch)</label>
      <label><input type="checkbox" id="pTCP"> 启用 TCP 隧道 (/api/net)</label>
      <label><input type="checkbox" id="pUDP"> 启用 UDP 隧道 (/api/net)</label>
      <label><input type="checkbox" id="pPriv"> 允许私网 LAN (RFC1918)</label>
      <label><input type="checkbox" id="pLoop"> 允许回环地址 (127.0.0.1 / ::1)</label>
    </div>
    <div class="grid2">
      <div>
        <label>允许域名白名单 (每行一个或逗号分隔，支持 *.example.com)</label>
        <textarea id="pAllowHosts" placeholder="留空表示不限制域名白名单"></textarea>
        <label>拒绝域名黑名单</label>
        <textarea id="pDenyHosts" placeholder="例如 *.internal"></textarea>
        <label>允许目标端口 (逗号分隔，留空不限)</label>
        <input type="text" id="pAllowPorts" placeholder="80,443,8080">
        <label>拒绝目标端口 (逗号分隔)</label>
        <input type="text" id="pDenyPorts" placeholder="22,25,3306">
      </div>
      <div>
        <label>允许 CIDR / IP 白名单 (每行一个或逗号分隔)</label>
        <textarea id="pAllowCIDRs" placeholder="例如 10.20.0.5/32"></textarea>
        <label>拒绝 CIDR / IP 黑名单 (优先于允许私网)</label>
        <textarea id="pDenyCIDRs" placeholder="例如 192.168.1.0/24"></textarea>
        <label>允许 HTTP 方法 (逗号分隔)</label>
        <input type="text" id="pMethods" placeholder="GET,HEAD,POST,OPTIONS">
        <label>单次 /api/fetch 响应体积上限 (MB)</label>
        <input type="number" id="pMaxMB" min="1" max="1024" value="64">
      </div>
    </div>
    <div class="row">
      <button class="primary" onclick="savePolicy(false)">应用策略</button>
      <button id="btnSaveFile" style="display:none" onclick="savePolicy(true)">应用并写入策略文件</button>
      <button onclick="resetPolicy()">恢复默认策略</button>
      <span id="policyMsg" class="msg"></span>
    </div>
  </section>

  <section class="card">
    <h2>策略连通性测试</h2>
    <div class="row" style="margin-top:0">
      <select id="tProto" style="width:110px">
        <option value="http">HTTP</option>
        <option value="tcp">TCP</option>
        <option value="udp">UDP</option>
      </select>
      <input type="text" id="tTarget" style="flex:1;min-width:220px" placeholder="https://example.com 或 10.0.0.1:443">
      <button class="primary" onclick="testPolicy()">测试规则</button>
    </div>
    <div id="testResult" class="msg" style="margin:10px 0 0"></div>
  </section>

  <section class="card">
    <h2>
      <span>转发审计日志（最近 200 条）</span>
      <button onclick="clearAudit()">清空日志</button>
    </h2>
    <div style="overflow:auto;max-height:320px">
      <table>
        <thead><tr><th>时间 (UTC)</th><th>协议</th><th>目标</th><th>结果</th><th>说明</th></tr></thead>
        <tbody id="auditBody"><tr><td colspan="5" style="color:var(--muted)">暂无记录</td></tr></tbody>
      </table>
    </div>
  </section>
</main>
<script>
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
  document.getElementById('pMaxMB').value = maxMB || 64;
  document.getElementById('btnSaveFile').style.display = policyFile ? '' : 'none';
}

async function refreshAll() {
  try {
    const [st, pol, aud] = await Promise.all([
      api('/api/admin/status'),
      api('/api/admin/policy'),
      api('/api/admin/audit')
    ]);
    document.getElementById('hdrScheme').textContent = (st.adminScheme || 'http').toUpperCase() + (st.selfSignedTLS ? ' (自签名)' : '');
    document.getElementById('hdrScheme').className = 'badge ' + (st.adminScheme === 'https' ? 'ok' : '');
    document.getElementById('hdrAuth').textContent = st.basicAuthEnabled ? 'Basic Auth 已启用' : '无密码 (仅本机)';
    document.getElementById('hdrAuth').className = 'badge ' + (st.basicAuthEnabled ? 'ok' : 'warn');
    document.getElementById('uptimeBadge').textContent = '运行 ' + st.uptimeSeconds + 's';
    document.getElementById('stServerAddr').textContent = st.serverAddr || '-';
    document.getElementById('stAdminAddr').textContent = st.adminAddr || '-';
    document.getElementById('stAuditCounts').textContent = (st.auditTotals?.allowed || 0) + ' / ' + (st.auditTotals?.blocked || 0);
    document.getElementById('stAuth').textContent = st.authEnabled ? '已启用' : '未启用';
    const ts = st.tailscale || {};
    document.getElementById('stTS').textContent = ts.state || 'disconnected';
    const tsRow = document.getElementById('tsRow');
    if (ts.state && ts.state !== 'disconnected') {
      tsRow.style.display = '';
      document.getElementById('tsDetail').textContent = [ts.ip, ts.hostname, ts.authUrl].filter(Boolean).join(' · ');
    } else {
      tsRow.style.display = 'none';
    }
    fillPolicy(pol.config || {}, pol.maxProxyMB, pol.policyFile);
    renderAudit(aud.events || []);
  } catch (e) {
    document.getElementById('policyMsg').className = 'msg bad';
    document.getElementById('policyMsg').textContent = '加载失败: ' + e.message;
  }
}

function renderAudit(events) {
  const tb = document.getElementById('auditBody');
  if (!events.length) {
    tb.innerHTML = '<tr><td colspan="5" style="color:var(--muted)">暂无记录</td></tr>';
    return;
  }
  tb.innerHTML = events.map(ev => '<tr>' +
    '<td class="mono">' + esc(ev.time) + '</td>' +
    '<td>' + esc((ev.proto || '').toUpperCase()) + '</td>' +
    '<td class="mono">' + esc(ev.target) + '</td>' +
    '<td class="' + (ev.allowed ? 'pill-ok' : 'pill-bad') + '">' + (ev.allowed ? '放行' : '拦截') + '</td>' +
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
      maxProxyMB: parseInt(document.getElementById('pMaxMB').value, 10) || 64,
      saveToFile: !!saveToFile
    };
    const r = await api('/api/admin/policy', {
      method: 'PUT',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(payload)
    });
    msg.className = 'msg ok';
    msg.textContent = r.saved ? '已生效并写回策略文件' : '已实时生效';
  } catch (e) {
    msg.className = 'msg bad';
    msg.textContent = '保存失败: ' + e.message;
  }
}

async function resetPolicy() {
  const msg = document.getElementById('policyMsg');
  try {
    const r = await api('/api/admin/policy/reset', {method: 'POST'});
    fillPolicy(r.config || {}, r.maxProxyMB, document.getElementById('btnSaveFile').style.display !== 'none');
    msg.className = 'msg ok';
    msg.textContent = '已恢复默认安全策略';
  } catch (e) {
    msg.className = 'msg bad';
    msg.textContent = '重置失败: ' + e.message;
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
    el.textContent = (r.allowed ? '✓ 放行: ' : '✗ 拦截: ') + (r.reason || '');
  } catch (e) {
    el.className = 'msg bad';
    el.textContent = '测试出错: ' + e.message;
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

refreshAll();
setInterval(() => api('/api/admin/audit').then(a => renderAudit(a.events || [])).catch(() => {}), 5000);
</script>
</body>
</html>
`
