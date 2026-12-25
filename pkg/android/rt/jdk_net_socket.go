package rt

import (
	"bufio"
	"bytes"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// ==================== RFC 3492 Punycode / IDNA (stdlib-only) ====================

func idnToASCII(s string) string {
	if s == "" {
		return ""
	}
	// Fast path: pure ASCII
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	// Normalize IDNA label separators: '.', U+3002, U+FF0E, U+FF61
	var labels []string
	var cur strings.Builder
	for _, r := range s {
		if r == '.' || r == '\u3002' || r == '\uff0e' || r == '\uff61' {
			labels = append(labels, cur.String())
			cur.Reset()
		} else {
			cur.WriteRune(unicode.ToLower(r))
		}
	}
	labels = append(labels, cur.String())
	for i, lbl := range labels {
		allASCII := true
		for _, r := range lbl {
			if r >= 0x80 {
				allASCII = false
				break
			}
		}
		if !allASCII {
			if enc, err := punycodeEncode(lbl); err == nil {
				labels[i] = "xn--" + enc
			}
		}
	}
	return strings.Join(labels, ".")
}

func idnToUnicode(s string) string {
	if !strings.Contains(strings.ToLower(s), "xn--") {
		return s
	}
	parts := strings.Split(s, ".")
	for i, p := range parts {
		if strings.HasPrefix(strings.ToLower(p), "xn--") {
			if dec, err := punycodeDecode(p[4:]); err == nil {
				parts[i] = dec
			}
		}
	}
	return strings.Join(parts, ".")
}

func punycodeAdapt(delta, numPoints int, firstTime bool) int {
	if firstTime {
		delta /= 700
	} else {
		delta /= 2
	}
	delta += delta / numPoints
	k := 0
	for delta > ((36-1)*26)/2 {
		delta /= 35
		k += 36
	}
	return k + (36*delta)/(delta+38)
}

func punycodeEncodeDigit(d int) byte {
	if d < 26 {
		return byte('a' + d)
	}
	return byte('0' + (d - 26))
}

func punycodeDecodeDigit(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b-'0') + 26
	case b >= 'A' && b <= 'Z':
		return int(b - 'A')
	case b >= 'a' && b <= 'z':
		return int(b - 'a')
	default:
		return 36
	}
}

func punycodeEncode(input string) (string, error) {
	runes := []rune(input)
	var out bytes.Buffer
	for _, r := range runes {
		if r < 0x80 {
			out.WriteByte(byte(r))
		}
	}
	b := out.Len()
	h := b
	if b > 0 {
		out.WriteByte('-')
	}
	n, delta, bias := 128, 0, 72
	for h < len(runes) {
		m := 0x7fffffff
		for _, r := range runes {
			if int(r) >= n && int(r) < m {
				m = int(r)
			}
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, r := range runes {
			if int(r) < n {
				delta++
			} else if int(r) == n {
				q := delta
				for k := 36; ; k += 36 {
					t := k - bias
					if t < 1 {
						t = 1
					} else if t > 26 {
						t = 26
					}
					if q < t {
						break
					}
					out.WriteByte(punycodeEncodeDigit(t + (q-t)%(36-t)))
					q = (q - t) / (36 - t)
				}
				out.WriteByte(punycodeEncodeDigit(q))
				bias = punycodeAdapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return out.String(), nil
}

func punycodeDecode(input string) (string, error) {
	var out []rune
	pos := 0
	if idx := strings.LastIndexByte(input, '-'); idx >= 0 {
		for i := 0; i < idx; i++ {
			out = append(out, rune(input[i]))
		}
		pos = idx + 1
	}
	n, i, bias := 128, 0, 72
	for pos < len(input) {
		oldi := i
		w := 1
		for k := 36; ; k += 36 {
			if pos >= len(input) {
				return input, io.ErrUnexpectedEOF
			}
			digit := punycodeDecodeDigit(input[pos])
			pos++
			if digit >= 36 {
				return input, fmt.Errorf("invalid punycode digit")
			}
			i += digit * w
			t := k - bias
			if t < 1 {
				t = 1
			} else if t > 26 {
				t = 26
			}
			if digit < t {
				break
			}
			w *= 36 - t
		}
		bias = punycodeAdapt(i-oldi, len(out)+1, oldi == 0)
		n += i / (len(out) + 1)
		i %= len(out) + 1
		out = append(out, 0)
		copy(out[i+1:], out[i:])
		out[i] = rune(n)
		i++
	}
	return string(out), nil
}

// ==================== net.Conn adapter for io.ReadWriteCloser ====================

type dummyAddr struct {
	netName string
	str     string
}

func (a dummyAddr) Network() string { return a.netName }
func (a dummyAddr) String() string  { return a.str }

type rwcNetConn struct {
	rwc    io.ReadWriteCloser
	remote net.Addr
}

func (c *rwcNetConn) Read(b []byte) (int, error)         { return c.rwc.Read(b) }
func (c *rwcNetConn) Write(b []byte) (int, error)        { return c.rwc.Write(b) }
func (c *rwcNetConn) Close() error                       { return c.rwc.Close() }
func (c *rwcNetConn) LocalAddr() net.Addr                { return dummyAddr{"tcp", "127.0.0.1:0"} }
func (c *rwcNetConn) RemoteAddr() net.Addr               { return c.remote }
func (c *rwcNetConn) SetDeadline(t time.Time) error      { return nil }
func (c *rwcNetConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *rwcNetConn) SetWriteDeadline(t time.Time) error { return nil }

// ==================== Transparent HTTP/1.1 <-> HTTPFetch Virtual Connection ====================
// Used automatically when no raw TCP dialer is configured (pure-browser serverless mode)
// or when raw TCP connect fails on standard HTTP/HTTPS sockets. Works generically for
// OkHttp, Apache HttpClient, Volley, Retrofit, Ktor, and any HTTP/1.1 wire client.

type httpVirtualConn struct {
	env    *Env
	host   string
	port   int
	useTLS bool

	mu      sync.Mutex
	reqBuf  bytes.Buffer
	respBuf bytes.Buffer
	closed  bool
	lastErr error
}

func (h *httpVirtualConn) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return 0, io.ErrClosedPipe
	}
	h.reqBuf.Write(p)
	h.tryDispatchLocked()
	return len(p), nil
}

// tryDispatchLocked parses any complete HTTP/1.1 request(s) accumulated in reqBuf,
// executes them via env.HTTPFetch, and appends standard HTTP/1.1 responses into respBuf.
func (h *httpVirtualConn) tryDispatchLocked() {
	for h.reqBuf.Len() > 0 {
		raw := h.reqBuf.Bytes()
		hdrEnd := bytes.Index(raw, []byte("\r\n\r\n"))
		if hdrEnd < 0 {
			return // wait for full headers
		}
		headerBlock := string(raw[:hdrEnd])
		lines := strings.Split(headerBlock, "\r\n")
		if len(lines) == 0 {
			return
		}
		// Check if body is complete before invoking http.ReadRequest
		var contentLen int64
		isChunked := false
		for _, ln := range lines[1:] {
			if idx := strings.IndexByte(ln, ':'); idx > 0 {
				k := strings.ToLower(strings.TrimSpace(ln[:idx]))
				val := strings.TrimSpace(ln[idx+1:])
				if k == "content-length" {
					if n, err := strconv.ParseInt(val, 10, 64); err == nil && n > 0 {
						contentLen = n
					}
				} else if k == "transfer-encoding" && strings.Contains(strings.ToLower(val), "chunked") {
					isChunked = true
				}
			}
		}
		bodyStart := hdrEnd + 4
		if !isChunked && int64(len(raw)-bodyStart) < contentLen {
			return // wait for remaining request body bytes
		}
		if isChunked && !bytes.Contains(raw[bodyStart:], []byte("0\r\n\r\n")) {
			return // wait for terminating chunk
		}

		br := bufio.NewReader(bytes.NewReader(raw))
		req, err := http.ReadRequest(br)
		if err != nil {
			h.lastErr = err
			return
		}
		var bodyBytes []byte
		if req.Body != nil {
			bodyBytes, _ = io.ReadAll(req.Body)
			_ = req.Body.Close()
		}
		consumed := len(raw) - br.Buffered()
		if consumed <= 0 {
			consumed = len(raw)
		}
		h.reqBuf.Next(consumed)

		scheme := "http"
		if h.useTLS {
			scheme = "https"
		}
		hostHdr := req.Host
		if hostHdr == "" {
			hostHdr = h.host
			if (h.useTLS && h.port != 443) || (!h.useTLS && h.port != 80) {
				hostHdr = fmt.Sprintf("%s:%d", h.host, h.port)
			}
		}
		reqURI := req.URL.RequestURI()
		if reqURI == "" {
			reqURI = "/"
		}
		fullURL := fmt.Sprintf("%s://%s%s", scheme, hostHdr, reqURI)
		if req.URL.IsAbs() {
			fullURL = req.URL.String()
		}
		hdrs := make(map[string]string, len(req.Header))
		for k, vals := range req.Header {
			lk := strings.ToLower(k)
			if lk == "host" || lk == "connection" || lk == "accept-encoding" || lk == "content-length" {
				continue
			}
			hdrs[k] = strings.Join(vals, ", ")
		}

		// Unlock during HTTPFetch so concurrent callbacks don't stall
		h.mu.Unlock()
		h.env.VM.Log("[socket-http] %s %s", req.Method, fullURL)
		var resp HTTPResponse
		if h.env != nil && h.env.VM != nil {
			h.env.VM.YieldGIL(func() {
				resp = h.env.HTTPFetch(req.Method, fullURL, hdrs, bodyBytes)
			})
		} else {
			resp = h.env.HTTPFetch(req.Method, fullURL, hdrs, bodyBytes)
		}
		h.mu.Lock()

		if resp.Err != nil {
			h.env.VM.Log("[socket-http] ERR %s: %v", fullURL, resp.Err)
			h.lastErr = resp.Err
			return
		}
		h.env.VM.Log("[socket-http] %d %s (%d bytes)", resp.StatusCode, fullURL, len(resp.Body))
		code := resp.StatusCode
		if code <= 0 {
			code = 200
		}
		statusText := http.StatusText(code)
		if statusText == "" {
			statusText = "OK"
		}
		fmt.Fprintf(&h.respBuf, "HTTP/1.1 %d %s\r\n", code, statusText)
		hasCT := false
		for k, val := range resp.Headers {
			lk := strings.ToLower(k)
			if lk == "transfer-encoding" || lk == "content-encoding" || lk == "content-length" || lk == "connection" {
				continue
			}
			if lk == "content-type" {
				hasCT = true
			}
			fmt.Fprintf(&h.respBuf, "%s: %s\r\n", k, val)
		}
		if !hasCT {
			h.respBuf.WriteString("Content-Type: application/octet-stream\r\n")
		}
		fmt.Fprintf(&h.respBuf, "Content-Length: %d\r\nConnection: keep-alive\r\n\r\n", len(resp.Body))
		if req.Method != "HEAD" && len(resp.Body) > 0 {
			h.respBuf.Write(resp.Body)
		}
	}
}

func (h *httpVirtualConn) Read(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.respBuf.Len() == 0 && h.reqBuf.Len() > 0 {
		h.tryDispatchLocked()
	}
	if h.respBuf.Len() > 0 {
		return h.respBuf.Read(p)
	}
	if h.lastErr != nil {
		err := h.lastErr
		h.lastErr = nil
		return 0, err
	}
	return 0, io.EOF
}

func (h *httpVirtualConn) Close() error {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	return nil
}

// ==================== Java Socket / SSLSocket / InetAddress / IDN ====================

type inetAddrData struct {
	host string
	ip   net.IP
}

type inetSockAddrData struct {
	host       string
	addrObj    *vm.Object
	port       int32
	unresolved bool
}

type javaSocket struct {
	env       *Env
	host      string
	port      int
	isTLS     bool
	connected bool
	closed    bool
	soTimeout int32
	alpn      string

	// Underlying transport (either real TCP / *tls.Conn OR *httpVirtualConn)
	rawConn     io.ReadWriteCloser
	tlsConn     *tls.Conn
	virtConn    *httpVirtualConn
	peerCerts   []*x509.Certificate
	handshakeOk bool
}

func (s *javaSocket) activeRWC() io.ReadWriteCloser {
	if s.tlsConn != nil {
		return s.tlsConn
	}
	if s.rawConn != nil {
		return s.rawConn
	}
	if s.virtConn != nil {
		return s.virtConn
	}
	return nil
}

func (s *javaSocket) Read(p []byte) (int, error) {
	if s.closed {
		return 0, io.EOF
	}
	if s.isTLS && !s.handshakeOk {
		if err := s.ensureTLS(); err != nil {
			return 0, err
		}
	}
	rwc := s.activeRWC()
	if rwc == nil {
		return 0, io.EOF
	}
	var (
		n   int
		err error
	)
	if s.env != nil && s.env.VM != nil && s.rawConn != nil {
		s.env.VM.YieldGIL(func() {
			n, err = rwc.Read(p)
		})
	} else {
		n, err = rwc.Read(p)
	}
	return n, err
}

func (s *javaSocket) Write(p []byte) (int, error) {
	if s.closed {
		return 0, io.ErrClosedPipe
	}
	if s.isTLS && !s.handshakeOk {
		if err := s.ensureTLS(); err != nil {
			return 0, err
		}
	}
	rwc := s.activeRWC()
	if rwc == nil {
		return 0, io.ErrClosedPipe
	}
	var (
		n   int
		err error
	)
	if s.env != nil && s.env.VM != nil && s.rawConn != nil {
		s.env.VM.YieldGIL(func() {
			n, err = rwc.Write(p)
		})
	} else {
		n, err = rwc.Write(p)
	}
	return n, err
}

func (s *javaSocket) Close() error {
	s.closed = true
	var err error
	if s.tlsConn != nil {
		err = s.tlsConn.Close()
		s.tlsConn = nil
	}
	if s.rawConn != nil {
		_ = s.rawConn.Close()
		s.rawConn = nil
	}
	if s.virtConn != nil {
		_ = s.virtConn.Close()
		s.virtConn = nil
	}
	return err
}

func (s *javaSocket) connect(host string, port int) error {
	s.host = host
	s.port = port
	// When an HTTP(S) proxy is configured in the host environment and the target is a standard
	// HTTP/HTTPS port, route via the HTTP/1.1 <-> HTTPFetch bridge so host proxy settings apply
	// immediately without waiting for direct TCP dial timeouts.
	useProxyHTTPBridge := (port == 80 || port == 443 || s.isTLS) &&
		((s.env != nil && s.env.PreferHTTPBridge) ||
			os.Getenv("http_proxy") != "" || os.Getenv("https_proxy") != "" ||
			os.Getenv("HTTP_PROXY") != "" || os.Getenv("HTTPS_PROXY") != "")
	if s.env.DialTCP != nil && !useProxyHTTPBridge {
		var (
			c   io.ReadWriteCloser
			err error
		)
		if s.env.VM != nil {
			s.env.VM.YieldGIL(func() { c, err = s.env.DialTCP(host, port) })
		} else {
			c, err = s.env.DialTCP(host, port)
		}
		if err == nil {
			s.rawConn = c
			s.connected = true
			return nil
		} else {
			isLoopback := host == "127.0.0.1" || host == "localhost" || host == "::1" || host == "0.0.0.0"
			if isLoopback || (port != 80 && port != 443) {
				return err
			}
			s.env.VM.Log("[socket] DialTCP(%s:%d) fallback to HTTP bridge: %v", host, port, err)
		}
	}
	// Transparent HTTP/1.1 <-> HTTPFetch virtual socket (works in serverless mode & proxy environments)
	s.virtConn = &httpVirtualConn{
		env:    s.env,
		host:   host,
		port:   port,
		useTLS: s.isTLS || port == 443,
	}
	s.connected = true
	return nil
}

func (s *javaSocket) ensureTLS() error {
	if s.handshakeOk {
		return nil
	}
	s.isTLS = true
	if s.virtConn != nil {
		s.virtConn.useTLS = true
		s.alpn = "http/1.1"
		s.handshakeOk = true
		return nil
	}
	if s.rawConn == nil && s.host != "" && s.port > 0 {
		if err := s.connect(s.host, s.port); err != nil {
			return err
		}
		if s.virtConn != nil {
			s.virtConn.useTLS = true
			s.alpn = "http/1.1"
			s.handshakeOk = true
			return nil
		}
	}
	if s.rawConn != nil {
		nc, ok := s.rawConn.(net.Conn)
		if !ok {
			nc = &rwcNetConn{rwc: s.rawConn, remote: dummyAddr{"tcp", fmt.Sprintf("%s:%d", s.host, s.port)}}
		}
		tc := tls.Client(nc, &tls.Config{
			ServerName:         s.host,
			NextProtos:         []string{"http/1.1"},
			InsecureSkipVerify: true,
		})
		var hsErr error
		if s.env != nil && s.env.VM != nil {
			s.env.VM.YieldGIL(func() { hsErr = tc.Handshake() })
		} else {
			hsErr = tc.Handshake()
		}
		if hsErr != nil {
			// If TLS handshake fails over raw TCP (e.g. proxy-only network), seamlessly fall back to HTTP/1.1 fetch bridge.
			s.env.VM.Log("[tls] Handshake(%s:%d) failed (%v); falling back to HTTP bridge", s.host, s.port, hsErr)
			_ = s.rawConn.Close()
			s.rawConn = nil
			s.virtConn = &httpVirtualConn{env: s.env, host: s.host, port: s.port, useTLS: true}
			s.alpn = "http/1.1"
			s.handshakeOk = true
			return nil
		}
		st := tc.ConnectionState()
		s.tlsConn = tc
		s.peerCerts = st.PeerCertificates
		s.alpn = st.NegotiatedProtocol
		if s.alpn == "" {
			s.alpn = "http/1.1"
		}
		s.handshakeOk = true
		return nil
	}
	return fmt.Errorf("socket not connected")
}

type x509CertData struct {
	host   string
	raw    []byte
	cert   *x509.Certificate
	pubKey *vm.Object
}

func (e *Env) newAPKCertObject(der []byte) *vm.Object {
	c, _ := x509.ParseCertificate(der)
	return e.VM.NewObjectWithData("Ljava/security/cert/X509Certificate;", &x509CertData{
		host: e.PkgName,
		raw:  der,
		cert: c,
	})
}

func (e *Env) registerJavaSocketsAndTLS() {
	v := e.VM

	// Network & SSL Exception classes
	for _, ex := range [][2]string{
		{"Ljava/net/SocketException;", "Ljava/io/IOException;"},
		{"Ljava/net/SocketTimeoutException;", "Ljava/io/InterruptedIOException;"},
		{"Ljava/net/ConnectException;", "Ljava/net/SocketException;"},
		{"Ljava/net/BindException;", "Ljava/net/SocketException;"},
		{"Ljava/net/NoRouteToHostException;", "Ljava/net/SocketException;"},
		{"Ljava/net/UnknownHostException;", "Ljava/io/IOException;"},
		{"Ljava/net/ProtocolException;", "Ljava/io/IOException;"},
		{"Ljava/net/MalformedURLException;", "Ljava/io/IOException;"},
		{"Ljava/net/URISyntaxException;", "Ljava/lang/Exception;"},
		{"Ljavax/net/ssl/SSLException;", "Ljava/io/IOException;"},
		{"Ljavax/net/ssl/SSLHandshakeException;", "Ljavax/net/ssl/SSLException;"},
		{"Ljavax/net/ssl/SSLPeerUnverifiedException;", "Ljavax/net/ssl/SSLException;"},
		{"Ljavax/net/ssl/SSLProtocolException;", "Ljavax/net/ssl/SSLException;"},
		{"Ljava/security/cert/CertificateException;", "Ljava/security/GeneralSecurityException;"},
		{"Ljava/security/cert/CertificateParsingException;", "Ljava/security/cert/CertificateException;"},
	} {
		v.RegisterHostClass(ex[0], ex[1])
	}

	// ---- java.net.IDN ----
	v.RegisterHostClass("Ljava/net/IDN;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/net/IDN;", "ALLOW_UNASSIGNED", "I", vm.IntVal(1))
	v.RegisterStaticField("Ljava/net/IDN;", "USE_STD3_ASCII_RULES", "I", vm.IntVal(2))
	v.RegisterNative("Ljava/net/IDN;", "toASCII", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(idnToASCII(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/net/IDN;", "toASCII", "(Ljava/lang/String;I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(idnToASCII(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/net/IDN;", "toUnicode", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(idnToUnicode(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/net/IDN;", "toUnicode", "(Ljava/lang/String;I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(idnToUnicode(v.GoString(args[0].Ref)))), nil
	})

	// ---- java.net.InetAddress / Inet4Address / Inet6Address ----
	v.RegisterHostClass("Ljava/net/InetAddress;", "Ljava/lang/Object;", "Ljava/io/Serializable;")
	v.RegisterHostClass("Ljava/net/Inet4Address;", "Ljava/net/InetAddress;")
	v.RegisterHostClass("Ljava/net/Inet6Address;", "Ljava/net/InetAddress;")

	makeInetAddr := func(host string, ip net.IP) *vm.Object {
		cls := "Ljava/net/Inet4Address;"
		if ip4 := ip.To4(); ip4 != nil {
			ip = ip4
		} else if len(ip) == 16 {
			cls = "Ljava/net/Inet6Address;"
		} else {
			ip = net.IPv4(127, 0, 0, 1).To4()
		}
		return v.NewObjectWithData(cls, &inetAddrData{host: host, ip: ip})
	}
	resolveHost := func(host string) []*vm.Object {
		host = strings.TrimSpace(host)
		if host == "" || host == "localhost" {
			return []*vm.Object{makeInetAddr("localhost", net.IPv4(127, 0, 0, 1).To4())}
		}
		if ip := net.ParseIP(host); ip != nil {
			return []*vm.Object{makeInetAddr(host, ip)}
		}
		// On native builds, attempt real DNS lookup; on GOOS=js or failure, synthesize deterministic IPv4
		// while preserving the real hostname on inetAddrData so Socket.connect dials the real domain!
		if runtime.GOOS != "js" {
			if ips, err := net.LookupIP(host); err == nil && len(ips) > 0 {
				out := make([]*vm.Object, 0, len(ips))
				for _, ip := range ips {
					if ip4 := ip.To4(); ip4 != nil {
						out = append(out, makeInetAddr(host, ip4))
					}
				}
				if len(out) == 0 {
					out = append(out, makeInetAddr(host, ips[0]))
				}
				return out
			}
		}
		h := fnv.New32a()
		_, _ = h.Write([]byte(strings.ToLower(host)))
		sum := h.Sum32()
		ip := net.IPv4(198, 18, byte(sum>>8), byte(sum|1)).To4()
		return []*vm.Object{makeInetAddr(host, ip)}
	}
	getInetData := func(o *vm.Object) *inetAddrData {
		if o != nil {
			if d, ok := o.Data.(*inetAddrData); ok && d != nil {
				return d
			}
		}
		return &inetAddrData{host: "127.0.0.1", ip: net.IPv4(127, 0, 0, 1).To4()}
	}

	v.RegisterNative("Ljava/net/InetAddress;", "getByName", "(Ljava/lang/String;)Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := resolveHost(v.GoString(args[0].Ref))
		return vm.RefVal(list[0]), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getAllByName", "(Ljava/lang/String;)[Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := resolveHost(v.GoString(args[0].Ref))
		arr := v.NewArray("[Ljava/net/InetAddress;", len(list))
		copy(arr.Refs(), list)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getByAddress", "([B)Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ip net.IP
		if args[0].Ref != nil {
			ip = net.IP(append([]byte(nil), args[0].Ref.Bytes()...))
		}
		return vm.RefVal(makeInetAddr(ip.String(), ip)), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getByAddress", "(Ljava/lang/String;[B)Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ip net.IP
		if args[1].Ref != nil {
			ip = net.IP(append([]byte(nil), args[1].Ref.Bytes()...))
		}
		return vm.RefVal(makeInetAddr(v.GoString(args[0].Ref), ip)), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getLocalHost", "()Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeInetAddr("localhost", net.IPv4(127, 0, 0, 1).To4())), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getLoopbackAddress", "()Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeInetAddr("localhost", net.IPv4(127, 0, 0, 1).To4())), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getHostName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getInetData(self)
		if d.host != "" {
			return vm.RefVal(v.NewString(d.host)), nil
		}
		return vm.RefVal(v.NewString(d.ip.String())), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getCanonicalHostName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getInetData(self)
		if d.host != "" {
			return vm.RefVal(v.NewString(d.host)), nil
		}
		return vm.RefVal(v.NewString(d.ip.String())), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getHostAddress", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getInetData(self).ip.String())), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "getAddress", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray(getInetData(self).ip)), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "isLoopbackAddress", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getInetData(self).ip.IsLoopback()), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "isAnyLocalAddress", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getInetData(self).ip.IsUnspecified()), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "isLinkLocalAddress", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getInetData(self).ip.IsLinkLocalUnicast()), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "isSiteLocalAddress", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getInetData(self).ip.IsPrivate()), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "isReachable", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		a, b := getInetData(self), getInetData(args[0].Ref)
		return vm.BoolVal(a.ip.Equal(b.ip) && a.host == b.host), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ip := getInetData(self).ip.To4()
		if len(ip) == 4 {
			return vm.IntVal(int32(binary.BigEndian.Uint32(ip))), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Ljava/net/InetAddress;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getInetData(self)
		return vm.RefVal(v.NewString(d.host + "/" + d.ip.String())), nil
	})

	// ---- java.net.SocketAddress & InetSocketAddress ----
	v.RegisterHostClass("Ljava/net/SocketAddress;", "Ljava/lang/Object;", "Ljava/io/Serializable;")
	v.RegisterHostClass("Ljava/net/InetSocketAddress;", "Ljava/net/SocketAddress;")
	getISA := func(o *vm.Object) *inetSockAddrData {
		if o != nil {
			if d, ok := o.Data.(*inetSockAddrData); ok && d != nil {
				return d
			}
		}
		return &inetSockAddrData{host: "127.0.0.1", port: 0}
	}
	v.RegisterNative("Ljava/net/InetSocketAddress;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addr := makeInetAddr("0.0.0.0", net.IPv4zero.To4())
		self.Data = &inetSockAddrData{host: "0.0.0.0", addrObj: addr, port: args[0].Int()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "<init>", "(Ljava/net/InetAddress;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addr := args[0].Ref
		host := "0.0.0.0"
		if addr == nil {
			addr = makeInetAddr("0.0.0.0", net.IPv4zero.To4())
		} else {
			d := getInetData(addr)
			if d.host != "" {
				host = d.host
			} else {
				host = d.ip.String()
			}
		}
		self.Data = &inetSockAddrData{host: host, addrObj: addr, port: args[1].Int()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "<init>", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		host := v.GoString(args[0].Ref)
		addr := resolveHost(host)[0]
		self.Data = &inetSockAddrData{host: host, addrObj: addr, port: args[1].Int()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "createUnresolved", "(Ljava/lang/String;I)Ljava/net/InetSocketAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		host := v.GoString(args[0].Ref)
		return vm.RefVal(v.NewObjectWithData("Ljava/net/InetSocketAddress;", &inetSockAddrData{
			host: host, port: args[1].Int(), unresolved: true,
		})), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "getAddress", "()Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getISA(self).addrObj), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "getHostName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getISA(self).host)), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "getHostString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getISA(self).host)), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "getPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getISA(self).port), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "isUnresolved", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getISA(self).unresolved), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		a, b := getISA(self), getISA(args[0].Ref)
		return vm.BoolVal(a.host == b.host && a.port == b.port), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getISA(self)
		h := fnv.New32a()
		_, _ = h.Write([]byte(d.host))
		return vm.IntVal(int32(h.Sum32()) + d.port), nil
	})
	v.RegisterNative("Ljava/net/InetSocketAddress;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getISA(self)
		return vm.RefVal(v.NewString(fmt.Sprintf("%s:%d", d.host, d.port))), nil
	})

	// ---- java.net.Proxy & Proxy$Type & ProxySelector ----
	v.RegisterHostClass("Ljava/net/Proxy$Type;", "Ljava/lang/Enum;")
	proxyTypes := make([]*vm.Object, 3)
	for i, name := range []string{"DIRECT", "HTTP", "SOCKS"} {
		pt := v.NewObjectWithData("Ljava/net/Proxy$Type;", name)
		pt.SetField("name", vm.RefVal(v.NewString(name)))
		pt.SetField("ordinal", vm.IntVal(int32(i)))
		v.RegisterStaticField("Ljava/net/Proxy$Type;", name, "Ljava/net/Proxy$Type;", vm.RefVal(pt))
		proxyTypes[i] = pt
	}
	v.RegisterNative("Ljava/net/Proxy$Type;", "values", "()[Ljava/net/Proxy$Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/net/Proxy$Type;", len(proxyTypes))
		copy(arr.Refs(), proxyTypes)
		return vm.RefVal(arr), nil
	})

	v.RegisterHostClass("Ljava/net/Proxy;", "Ljava/lang/Object;")
	noProxy := v.NewObject("Ljava/net/Proxy;")
	noProxy.SetField("_type", vm.RefVal(proxyTypes[0]))
	v.RegisterStaticField("Ljava/net/Proxy;", "NO_PROXY", "Ljava/net/Proxy;", vm.RefVal(noProxy))
	v.RegisterNative("Ljava/net/Proxy;", "<init>", "(Ljava/net/Proxy$Type;Ljava/net/SocketAddress;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_type", args[0])
		self.SetField("_addr", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/Proxy;", "type", "()Ljava/net/Proxy$Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if t := self.GetField("_type"); t.Ref != nil {
			return t, nil
		}
		return vm.RefVal(proxyTypes[0]), nil
	})
	v.RegisterNative("Ljava/net/Proxy;", "address", "()Ljava/net/SocketAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_addr"), nil
	})
	v.RegisterNative("Ljava/net/Proxy;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(self.GetField("_type").Ref == args[0].Ref.GetField("_type").Ref && self.GetField("_addr").Ref == args[0].Ref.GetField("_addr").Ref), nil
	})
	v.RegisterNative("Ljava/net/Proxy;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("DIRECT")), nil
	})

	v.RegisterHostClass("Ljava/net/ProxySelector;", "Ljava/lang/Object;")
	defaultProxySel := v.NewObject("Ljava/net/ProxySelector;")
	v.RegisterNative("Ljava/net/ProxySelector;", "getDefault", "()Ljava/net/ProxySelector;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultProxySel), nil
	})
	v.RegisterNative("Ljava/net/ProxySelector;", "setDefault", "(Ljava/net/ProxySelector;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			defaultProxySel = args[0].Ref
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/ProxySelector;", "select", "(Ljava/net/URI;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{noProxy})), nil
	})
	v.RegisterNative("Ljava/net/ProxySelector;", "connectFailed", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// ---- X509Certificate / X500Principal / SSLSession / SSLParameters ----
	v.RegisterHostClass("Ljava/security/PublicKey;", "Ljava/lang/Object;", "Ljava/security/Key;")
	v.RegisterHostClass("Ljavax/security/auth/x500/X500Principal;", "Ljava/lang/Object;", "Ljava/security/Principal;")
	v.RegisterNative("Ljavax/security/auth/x500/X500Principal;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/security/auth/x500/X500Principal;", "getName", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Ljavax/security/auth/x500/X500Principal;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})

	v.RegisterHostClass("Ljava/security/cert/Certificate;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/security/cert/X509Certificate;", "Ljava/security/cert/Certificate;")
	makeX509Obj := func(host string, cert *x509.Certificate) *vm.Object {
		return v.NewObjectWithData("Ljava/security/cert/X509Certificate;", &x509CertData{host: host, cert: cert})
	}
	v.RegisterNative("Ljava/security/cert/X509Certificate;", "getSubjectAlternativeNames", "()Ljava/util/Collection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd, _ := self.Data.(*x509CertData)
		var entries []*vm.Object
		if cd != nil && cd.cert != nil {
			for _, dns := range cd.cert.DNSNames {
				entries = append(entries, e.NewJavaList([]*vm.Object{vm.BoxValue(v, "I", vm.IntVal(2)), v.NewString(dns)}))
			}
			for _, ip := range cd.cert.IPAddresses {
				entries = append(entries, e.NewJavaList([]*vm.Object{vm.BoxValue(v, "I", vm.IntVal(7)), v.NewString(ip.String())}))
			}
		}
		if len(entries) == 0 && cd != nil && cd.host != "" {
			sanType := int32(2) // dNSName
			if net.ParseIP(cd.host) != nil {
				sanType = 7 // iPAddress
			}
			entries = append(entries, e.NewJavaList([]*vm.Object{vm.BoxValue(v, "I", vm.IntVal(sanType)), v.NewString(cd.host)}))
		}
		return vm.RefVal(e.NewJavaList(entries)), nil
	})
	v.RegisterNative("Ljava/security/cert/X509Certificate;", "getSubjectX500Principal", "()Ljavax/security/auth/x500/X500Principal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd, _ := self.Data.(*x509CertData)
		cn := "CN=localhost"
		if cd != nil {
			if cd.cert != nil && cd.cert.Subject.String() != "" {
				cn = cd.cert.Subject.String()
			} else if cd.host != "" {
				cn = "CN=" + cd.host
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljavax/security/auth/x500/X500Principal;", cn)), nil
	})
	v.RegisterNative("Ljava/security/cert/X509Certificate;", "getIssuerX500Principal", "()Ljavax/security/auth/x500/X500Principal;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd, _ := self.Data.(*x509CertData)
		cn := "CN=WasmAnyCA"
		if cd != nil && cd.cert != nil && cd.cert.Issuer.String() != "" {
			cn = cd.cert.Issuer.String()
		}
		return vm.RefVal(v.NewObjectWithData("Ljavax/security/auth/x500/X500Principal;", cn)), nil
	})
	certGetEncoded := func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		cd, _ := self.Data.(*x509CertData)
		if cd != nil {
			if len(cd.raw) > 0 {
				return vm.RefVal(v.NewByteArray(cd.raw)), nil
			}
			if cd.cert != nil && len(cd.cert.Raw) > 0 {
				return vm.RefVal(v.NewByteArray(cd.cert.Raw)), nil
			}
			return vm.RefVal(v.NewByteArray([]byte("wasmany-cert:" + cd.host))), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	}
	certGetPubKey := func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		cd, _ := self.Data.(*x509CertData)
		if cd != nil && cd.pubKey != nil {
			return vm.RefVal(cd.pubKey), nil
		}
		if cd != nil && cd.cert != nil {
			if rsaPub, ok := cd.cert.PublicKey.(*rsa.PublicKey); ok && rsaPub != nil {
				return vm.RefVal(v.NewObjectWithData("Ljava/security/WasmAnyRSAPublicKey;", &rsaKeyObj{
					pub: rsaPub,
					der: cd.cert.RawSubjectPublicKeyInfo,
				})), nil
			}
		}
		pk := v.NewObject("Ljava/security/PublicKey;")
		if cd != nil && cd.cert != nil && len(cd.cert.RawSubjectPublicKeyInfo) > 0 {
			pk.Data = cd.cert.RawSubjectPublicKeyInfo
		} else if cd != nil && len(cd.raw) > 0 {
			pk.Data = cd.raw
		} else {
			pk.Data = []byte("wasmany-spki")
		}
		return vm.RefVal(pk), nil
	}
	v.RegisterNative("Ljava/security/cert/Certificate;", "getEncoded", "()[B", certGetEncoded)
	v.RegisterNative("Ljava/security/cert/X509Certificate;", "getEncoded", "()[B", certGetEncoded)
	v.RegisterNative("Ljava/security/cert/Certificate;", "getPublicKey", "()Ljava/security/PublicKey;", certGetPubKey)
	v.RegisterNative("Ljava/security/cert/X509Certificate;", "getPublicKey", "()Ljava/security/PublicKey;", certGetPubKey)
	v.RegisterNative("Ljava/security/PublicKey;", "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterNative("Ljava/security/cert/X509Certificate;", "checkValidity", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/security/cert/CertificateFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/cert/CertificateFactory;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/security/cert/CertificateFactory;")), nil
	})
	readCertStream := func(inObj *vm.Object) []byte {
		if inObj == nil {
			return nil
		}
		if ins, ok := inObj.Data.(*ioInStream); ok && ins != nil && ins.r != nil {
			b, _ := io.ReadAll(ins.r)
			return b
		}
		if rdr, ok := inObj.Data.(io.Reader); ok && rdr != nil {
			b, _ := io.ReadAll(rdr)
			return b
		}
		buf := v.NewByteArray(make([]byte, 8192))
		var out []byte
		for i := 0; i < 64; i++ {
			nVal, exc := v.CallVirtual(inObj, "read", "([B)I", vm.RefVal(buf))
			if exc != nil || nVal.Int() <= 0 {
				break
			}
			out = append(out, buf.Bytes()[:nVal.Int()]...)
		}
		return out
	}
	v.RegisterNative("Ljava/security/cert/CertificateFactory;", "generateCertificate", "(Ljava/io/InputStream;)Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/cert/CertificateException;", "Missing input stream")
		}
		raw := readCertStream(args[0].Ref)
		if len(raw) == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/security/cert/CertificateException;", "Empty certificate stream")
		}
		if blk, _ := pem.Decode(raw); blk != nil {
			if len(blk.Bytes) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/security/cert/CertificateException;", "Empty PEM block")
			}
			raw = blk.Bytes
		}
		if _, err := x509.ParseCertificate(raw); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/cert/CertificateException;", err.Error())
		}
		return vm.RefVal(e.newAPKCertObject(raw)), nil
	})
	v.RegisterNative("Ljava/security/cert/CertificateFactory;", "generateCertificates", "(Ljava/io/InputStream;)Ljava/util/Collection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/cert/CertificateException;", "Missing input stream")
		}
		raw := readCertStream(args[0].Ref)
		if len(raw) == 0 {
			return vm.RefVal(e.NewJavaList(nil)), nil
		}
		var certs []*vm.Object
		rest := raw
		for {
			blk, rem := pem.Decode(rest)
			if blk == nil {
				break
			}
			rest = rem
			if len(blk.Bytes) == 0 {
				continue
			}
			if _, err := x509.ParseCertificate(blk.Bytes); err == nil {
				certs = append(certs, e.newAPKCertObject(blk.Bytes))
			}
		}
		if len(certs) == 0 {
			if parsed, err := x509.ParseCertificates(raw); err == nil {
				for _, c := range parsed {
					certs = append(certs, e.newAPKCertObject(c.Raw))
				}
			} else if _, err := x509.ParseCertificate(raw); err == nil {
				certs = append(certs, e.newAPKCertObject(raw))
			} else {
				return vm.NullVal(), v.NewThrowable("Ljava/security/cert/CertificateException;", err.Error())
			}
		}
		return vm.RefVal(e.NewJavaList(certs)), nil
	})

	// SSLSession
	v.RegisterHostClass("Ljavax/net/ssl/SSLSession;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getProtocol", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("TLSv1.3")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getCipherSuite", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("TLS_AES_128_GCM_SHA256")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getPeerHost", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s, ok := self.Data.(*javaSocket); ok {
			return vm.RefVal(v.NewString(s.host)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getPeerPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s, ok := self.Data.(*javaSocket); ok {
			return vm.IntVal(int32(s.port)), nil
		}
		return vm.IntVal(443), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getPeerCertificates", "()[Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(*javaSocket)
		if s != nil && len(s.peerCerts) > 0 {
			arr := v.NewArray("[Ljava/security/cert/Certificate;", len(s.peerCerts))
			for i, c := range s.peerCerts {
				arr.Refs()[i] = makeX509Obj(s.host, c)
			}
			return vm.RefVal(arr), nil
		}
		host := ""
		if s != nil {
			host = s.host
		}
		arr := v.NewArray("[Ljava/security/cert/Certificate;", 1)
		arr.Refs()[0] = makeX509Obj(host, nil)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getLocalCertificates", "()[Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "isValid", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSession;", "getId", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray([]byte{1, 2, 3, 4})), nil
	})

	// SSLParameters & SNIHostName
	v.RegisterHostClass("Ljavax/net/ssl/SSLParameters;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/net/ssl/SNIServerName;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/net/ssl/SNIHostName;", "Ljavax/net/ssl/SNIServerName;")
	v.RegisterNative("Ljavax/net/ssl/SNIHostName;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLParameters;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLParameters;", "setApplicationProtocols", "([Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_alpn", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLParameters;", "getApplicationProtocols", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f := self.GetField("_alpn"); f.Ref != nil {
			return f, nil
		}
		arr := v.NewArray("[Ljava/lang/String;", 1)
		arr.Refs()[0] = v.NewString("http/1.1")
		return vm.RefVal(arr), nil
	})
	for _, m := range []string{"setServerNames", "getServerNames", "setEndpointIdentificationAlgorithm", "setCipherSuites", "setProtocols"} {
		v.RegisterNative("Ljavax/net/ssl/SSLParameters;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// Standard AOSP Android Conscrypt / android.net.ssl.SSLSockets bootclasspath classes
	// (probed via reflection by OkHttp Android10Platform / AndroidPlatform when java.vm.name == "Dalvik").
	v.RegisterHostClass("Lcom/android/org/conscrypt/SSLParametersImpl;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/ssl/SSLSockets;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/ssl/SSLSockets;", "isSupportedSocket", "(Ljavax/net/ssl/SSLSocket;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(args[0].Ref != nil), nil
	})
	v.RegisterNative("Landroid/net/ssl/SSLSockets;", "setUseSessionTickets", "(Ljavax/net/ssl/SSLSocket;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getApplicationProtocol", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("http/1.1")), nil
	})

	// HostnameVerifier
	v.RegisterHostClass("Ljavax/net/ssl/HostnameVerifier;", "Ljava/lang/Object;")
	defaultHV := v.NewObject("Ljavax/net/ssl/HostnameVerifier;")
	v.RegisterNative("Ljavax/net/ssl/HostnameVerifier;", "verify", "(Ljava/lang/String;Ljavax/net/ssl/SSLSession;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljavax/net/ssl/HttpsURLConnection;", "getDefaultHostnameVerifier", "()Ljavax/net/ssl/HostnameVerifier;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultHV), nil
	})
	v.RegisterNative("Ljavax/net/ssl/HttpsURLConnection;", "getDefaultSSLSocketFactory", "()Ljavax/net/ssl/SSLSocketFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/ssl/SSLSocketFactory;")), nil
	})

	// X509ExtendedTrustManager & KeyManagerFactory
	v.RegisterHostClass("Ljavax/net/ssl/X509ExtendedTrustManager;", "Ljava/lang/Object;", "Ljavax/net/ssl/X509TrustManager;", "Ljavax/net/ssl/TrustManager;")
	for _, m := range []string{"checkClientTrusted", "checkServerTrusted"} {
		v.RegisterNative("Ljavax/net/ssl/X509TrustManager;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterHostClass("Ljavax/net/ssl/KeyManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/net/ssl/KeyManagerFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/net/ssl/KeyManagerFactory;", "getDefaultAlgorithm", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("X509")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/KeyManagerFactory;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/ssl/KeyManagerFactory;")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/KeyManagerFactory;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/KeyManagerFactory;", "getKeyManagers", "()[Ljavax/net/ssl/KeyManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Ljavax/net/ssl/KeyManager;", 0)), nil
	})

	// ---- java.net.Socket & javax.net.ssl.SSLSocket ----
	v.RegisterHostClass("Ljava/net/Socket;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;")
	v.RegisterHostClass("Ljavax/net/ssl/SSLSocket;", "Ljava/net/Socket;")
	v.RegisterHostClass("Ljava/net/SocketInputStream;", "Ljava/io/InputStream;")
	v.RegisterHostClass("Ljava/net/SocketOutputStream;", "Ljava/io/OutputStream;")

	getSock := func(o *vm.Object) *javaSocket {
		if o != nil {
			if s, ok := o.Data.(*javaSocket); ok && s != nil {
				return s
			}
		}
		s := &javaSocket{env: e}
		if o != nil {
			o.Data = s
		}
		return s
	}

	v.RegisterNative("Ljava/net/Socket;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &javaSocket{env: e}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "<init>", "(Ljava/net/Proxy;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &javaSocket{env: e}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "<init>", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := &javaSocket{env: e}
		self.Data = s
		if err := s.connect(v.GoString(args[0].Ref), int(args[1].Int())); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/net/ConnectException;", err.Error())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "<init>", "(Ljava/net/InetAddress;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := &javaSocket{env: e}
		self.Data = s
		d := getInetData(args[0].Ref)
		host := d.host
		if host == "" {
			host = d.ip.String()
		}
		if err := s.connect(host, int(args[1].Int())); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/net/ConnectException;", err.Error())
		}
		return vm.NullVal(), nil
	})
	connectSock := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		isa := getISA(args[0].Ref)
		host := isa.host
		if host == "" && isa.addrObj != nil {
			d := getInetData(isa.addrObj)
			host = d.host
			if host == "" {
				host = d.ip.String()
			}
		}
		if err := s.connect(host, int(isa.port)); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/net/ConnectException;", err.Error())
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative("Ljava/net/Socket;", "connect", "(Ljava/net/SocketAddress;)V", connectSock)
	v.RegisterNative("Ljava/net/Socket;", "connect", "(Ljava/net/SocketAddress;I)V", connectSock)
	v.RegisterNative("Ljava/net/Socket;", "getInputStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		return vm.RefVal(v.NewObjectWithData("Ljava/net/SocketInputStream;", s)), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getOutputStream", "()Ljava/io/OutputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		return vm.RefVal(v.NewObjectWithData("Ljava/net/SocketOutputStream;", s)), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_ = getSock(self).Close()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "isConnected", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		return vm.BoolVal(s.connected && !s.closed), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "isClosed", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getSock(self).closed), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "isBound", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getSock(self).connected), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "isInputShutdown", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getSock(self).closed), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "isOutputShutdown", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getSock(self).closed), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "setSoTimeout", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getSock(self).soTimeout = args[0].Int()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getSoTimeout", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getSock(self).soTimeout), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getInetAddress", "()Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		return vm.RefVal(resolveHost(s.host)[0]), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getLocalAddress", "()Ljava/net/InetAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeInetAddr("127.0.0.1", net.IPv4(127, 0, 0, 1).To4())), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getSock(self).port)), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getLocalPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(54321), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getRemoteSocketAddress", "()Ljava/net/SocketAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		addr := resolveHost(s.host)[0]
		return vm.RefVal(v.NewObjectWithData("Ljava/net/InetSocketAddress;", &inetSockAddrData{host: s.host, addrObj: addr, port: int32(s.port)})), nil
	})
	v.RegisterNative("Ljava/net/Socket;", "getLocalSocketAddress", "()Ljava/net/SocketAddress;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addr := makeInetAddr("127.0.0.1", net.IPv4(127, 0, 0, 1).To4())
		return vm.RefVal(v.NewObjectWithData("Ljava/net/InetSocketAddress;", &inetSockAddrData{host: "127.0.0.1", addrObj: addr, port: 54321})), nil
	})
	for _, m := range []string{"bind", "setTcpNoDelay", "getTcpNoDelay", "setKeepAlive", "getKeepAlive", "setReuseAddress", "setSendBufferSize", "setReceiveBufferSize", "setSoLinger", "shutdownInput", "shutdownOutput", "setTrafficClass"} {
		v.RegisterNative("Ljava/net/Socket;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// ---- SSLSocket methods ----
	tlsProtocols := []string{"TLSv1.3", "TLSv1.2"}
	tlsCiphers := []string{"TLS_AES_128_GCM_SHA256", "TLS_AES_256_GCM_SHA384", "TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256", "TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256"}
	strArr := func(items []string) *vm.Object {
		arr := v.NewArray("[Ljava/lang/String;", len(items))
		for i, s := range items {
			arr.Refs()[i] = v.NewString(s)
		}
		return arr
	}
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "startHandshake", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		if err := s.ensureTLS(); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljavax/net/ssl/SSLHandshakeException;", err.Error())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getSession", "()Ljavax/net/ssl/SSLSession;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		_ = s.ensureTLS()
		return vm.RefVal(v.NewObjectWithData("Ljavax/net/ssl/SSLSession;", s)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getHandshakeSession", "()Ljavax/net/ssl/SSLSession;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljavax/net/ssl/SSLSession;", getSock(self))), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getSupportedProtocols", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(strArr(tlsProtocols)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getEnabledProtocols", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(strArr(tlsProtocols)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getSupportedCipherSuites", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(strArr(tlsCiphers)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getEnabledCipherSuites", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(strArr(tlsCiphers)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getSSLParameters", "()Ljavax/net/ssl/SSLParameters;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := self.GetField("_sslParams").Ref
		if p == nil {
			p = v.NewObject("Ljavax/net/ssl/SSLParameters;")
			self.SetField("_sslParams", vm.RefVal(p))
		}
		return vm.RefVal(p), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "setSSLParameters", "(Ljavax/net/ssl/SSLParameters;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_sslParams", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getApplicationProtocol", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		if s.alpn != "" {
			return vm.RefVal(v.NewString(s.alpn)), nil
		}
		return vm.RefVal(v.NewString("http/1.1")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getAlpnSelectedProtocol", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := getSock(self)
		p := s.alpn
		if p == "" {
			p = "http/1.1"
		}
		return vm.RefVal(v.NewByteArray([]byte(p))), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "setHostname", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h := v.GoString(args[0].Ref); h != "" {
			getSock(self).host = h
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocket;", "getUseClientMode", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	for _, m := range []string{"setEnabledProtocols", "setEnabledCipherSuites", "setUseClientMode", "setNeedClientAuth", "setWantClientAuth", "setEnableSessionCreation", "addHandshakeCompletedListener", "removeHandshakeCompletedListener", "setUseSessionTickets", "setAlpnProtocols", "setNpnProtocols", "getNpnSelectedProtocol"} {
		v.RegisterNative("Ljavax/net/ssl/SSLSocket;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// ---- SocketFactory & SSLSocketFactory ----
	v.RegisterNative("Ljavax/net/SocketFactory;", "createSocket", "()Ljava/net/Socket;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/net/Socket;", &javaSocket{env: e})), nil
	})
	v.RegisterNative("Ljavax/net/SocketFactory;", "createSocket", "(Ljava/lang/String;I)Ljava/net/Socket;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := &javaSocket{env: e}
		if err := s.connect(v.GoString(args[0].Ref), int(args[1].Int())); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/net/ConnectException;", err.Error())
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/net/Socket;", s)), nil
	})
	v.RegisterNative("Ljavax/net/SocketFactory;", "createSocket", "(Ljava/net/InetAddress;I)Ljava/net/Socket;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := &javaSocket{env: e}
		d := getInetData(args[0].Ref)
		host := d.host
		if host == "" {
			host = d.ip.String()
		}
		if err := s.connect(host, int(args[1].Int())); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/net/ConnectException;", err.Error())
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/net/Socket;", s)), nil
	})

	v.RegisterNative("Ljavax/net/ssl/SSLSocketFactory;", "getDefault", "()Ljavax/net/SocketFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/ssl/SSLSocketFactory;")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocketFactory;", "getDefaultCipherSuites", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(strArr(tlsCiphers)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocketFactory;", "getSupportedCipherSuites", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(strArr(tlsCiphers)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocketFactory;", "createSocket", "()Ljava/net/Socket;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljavax/net/ssl/SSLSocket;", &javaSocket{env: e, isTLS: true})), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocketFactory;", "createSocket", "(Ljava/lang/String;I)Ljava/net/Socket;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := &javaSocket{env: e, isTLS: true}
		if err := s.connect(v.GoString(args[0].Ref), int(args[1].Int())); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/net/ConnectException;", err.Error())
		}
		return vm.RefVal(v.NewObjectWithData("Ljavax/net/ssl/SSLSocket;", s)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLSocketFactory;", "createSocket", "(Ljava/net/Socket;Ljava/lang/String;IZ)Ljava/net/Socket;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := getSock(args[0].Ref)
		host := v.GoString(args[1].Ref)
		port := int(args[2].Int())
		if host != "" {
			base.host = host
		}
		if port > 0 {
			base.port = port
		}
		base.isTLS = true
		if base.virtConn != nil {
			base.virtConn.host = base.host
			base.virtConn.port = base.port
			base.virtConn.useTLS = true
		}
		return vm.RefVal(v.NewObjectWithData("Ljavax/net/ssl/SSLSocket;", base)), nil
	})

	// ---- java.net.CookieHandler / CookiePolicy / CookieStore / CookieManager / HttpCookie ----
	type httpCookieData struct {
		name     string
		value    string
		domain   string
		path     string
		maxAge   int64
		secure   bool
		httpOnly bool
		version  int32
		discard  bool
	}
	type cookieStoreData struct {
		mu      sync.Mutex
		cookies []*vm.Object
	}
	v.RegisterHostClass("Ljava/net/CookieHandler;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/net/CookiePolicy;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/net/CookieStore;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/net/CookieManager;", "Ljava/net/CookieHandler;")
	v.RegisterHostClass("Ljava/net/HttpCookie;", "Ljava/lang/Object;")

	acceptAllPolicy := v.NewObjectWithData("Ljava/net/CookiePolicy;", "ACCEPT_ALL")
	acceptNonePolicy := v.NewObjectWithData("Ljava/net/CookiePolicy;", "ACCEPT_NONE")
	acceptOrigPolicy := v.NewObjectWithData("Ljava/net/CookiePolicy;", "ACCEPT_ORIGINAL_SERVER")
	v.RegisterStaticField("Ljava/net/CookiePolicy;", "ACCEPT_ALL", "Ljava/net/CookiePolicy;", vm.RefVal(acceptAllPolicy))
	v.RegisterStaticField("Ljava/net/CookiePolicy;", "ACCEPT_NONE", "Ljava/net/CookiePolicy;", vm.RefVal(acceptNonePolicy))
	v.RegisterStaticField("Ljava/net/CookiePolicy;", "ACCEPT_ORIGINAL_SERVER", "Ljava/net/CookiePolicy;", vm.RefVal(acceptOrigPolicy))

	var defaultCookieHandler *vm.Object
	v.RegisterNative("Ljava/net/CookieHandler;", "getDefault", "()Ljava/net/CookieHandler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultCookieHandler), nil
	})
	v.RegisterNative("Ljava/net/CookieHandler;", "setDefault", "(Ljava/net/CookieHandler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		defaultCookieHandler = args[0].Ref
		return vm.NullVal(), nil
	})

	newCookieStore := func() *vm.Object {
		return v.NewObjectWithData("Ljava/net/CookieStore;", &cookieStoreData{})
	}
	ensureCookieStore := func(cm *vm.Object) *vm.Object {
		if cm == nil {
			return newCookieStore()
		}
		if f := cm.GetField("_store").Ref; f != nil {
			return f
		}
		st := newCookieStore()
		cm.SetField("_store", vm.RefVal(st))
		return st
	}
	v.RegisterNative("Ljava/net/CookieManager;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 && args[0].Ref != nil {
			self.SetField("_store", args[0])
		} else {
			self.SetField("_store", vm.RefVal(newCookieStore()))
		}
		if len(args) >= 2 && args[1].Ref != nil {
			self.SetField("_policy", args[1])
		} else {
			self.SetField("_policy", vm.RefVal(acceptOrigPolicy))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/CookieManager;", "getCookieStore", "()Ljava/net/CookieStore;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(ensureCookieStore(self)), nil
	})
	v.RegisterNative("Ljava/net/CookieManager;", "setCookiePolicy", "(Ljava/net/CookiePolicy;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_policy", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/CookieManager;", "get", "(Ljava/net/URI;Ljava/util/Map;)Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", map[string]*vm.Object{})), nil
	})
	v.RegisterNative("Ljava/net/CookieManager;", "put", "(Ljava/net/URI;Ljava/util/Map;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	getStoreData := func(self *vm.Object) *cookieStoreData {
		if self == nil {
			return &cookieStoreData{}
		}
		if cs, ok := self.Data.(*cookieStoreData); ok && cs != nil {
			return cs
		}
		cs := &cookieStoreData{}
		self.Data = cs
		return cs
	}
	v.RegisterNative("Ljava/net/CookieStore;", "add", "(Ljava/net/URI;Ljava/net/HttpCookie;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) < 2 || args[1].Ref == nil {
			return vm.NullVal(), nil
		}
		cs := getStoreData(self)
		c := args[1].Ref
		cd, _ := c.Data.(*httpCookieData)
		cs.mu.Lock()
		defer cs.mu.Unlock()
		replaced := false
		if cd != nil {
			for i, existing := range cs.cookies {
				if ed, ok := existing.Data.(*httpCookieData); ok && ed.name == cd.name && ed.domain == cd.domain && ed.path == cd.path {
					cs.cookies[i] = c
					replaced = true
					break
				}
			}
		}
		if !replaced {
			cs.cookies = append(cs.cookies, c)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/CookieStore;", "getCookies", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getStoreData(self)
		cs.mu.Lock()
		cp := make([]*vm.Object, len(cs.cookies))
		copy(cp, cs.cookies)
		cs.mu.Unlock()
		return vm.RefVal(e.NewJavaList(cp)), nil
	})
	v.RegisterNative("Ljava/net/CookieStore;", "get", "(Ljava/net/URI;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getStoreData(self)
		cs.mu.Lock()
		cp := make([]*vm.Object, len(cs.cookies))
		copy(cp, cs.cookies)
		cs.mu.Unlock()
		return vm.RefVal(e.NewJavaList(cp)), nil
	})
	v.RegisterNative("Ljava/net/CookieStore;", "getURIs", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Ljava/net/CookieStore;", "remove", "(Ljava/net/URI;Ljava/net/HttpCookie;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) < 2 || args[1].Ref == nil {
			return vm.BoolVal(false), nil
		}
		cs := getStoreData(self)
		target := args[1].Ref
		td, _ := target.Data.(*httpCookieData)
		cs.mu.Lock()
		defer cs.mu.Unlock()
		for i, c := range cs.cookies {
			ed, _ := c.Data.(*httpCookieData)
			if c == target || (td != nil && ed != nil && td.name == ed.name && td.domain == ed.domain) {
				cs.cookies = append(cs.cookies[:i], cs.cookies[i+1:]...)
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/net/CookieStore;", "removeAll", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getStoreData(self)
		cs.mu.Lock()
		had := len(cs.cookies) > 0
		cs.cookies = nil
		cs.mu.Unlock()
		return vm.BoolVal(had), nil
	})

	getCookieData := func(self *vm.Object) *httpCookieData {
		if self == nil {
			return &httpCookieData{maxAge: -1}
		}
		if d, ok := self.Data.(*httpCookieData); ok && d != nil {
			return d
		}
		d := &httpCookieData{maxAge: -1}
		self.Data = d
		return d
	}
	v.RegisterNative("Ljava/net/HttpCookie;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &httpCookieData{
			name:   v.GoString(args[0].Ref),
			value:  v.GoString(args[1].Ref),
			maxAge: -1,
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "parse", "(Ljava/lang/String;)Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hdr := strings.TrimSpace(v.GoString(args[0].Ref))
		if strings.HasPrefix(strings.ToLower(hdr), "set-cookie:") {
			hdr = strings.TrimSpace(hdr[len("set-cookie:"):])
		}
		parts := strings.Split(hdr, ";")
		if len(parts) == 0 {
			return vm.RefVal(e.NewJavaList(nil)), nil
		}
		kv := strings.SplitN(strings.TrimSpace(parts[0]), "=", 2)
		if len(kv) == 0 || kv[0] == "" {
			return vm.RefVal(e.NewJavaList(nil)), nil
		}
		cd := &httpCookieData{name: strings.TrimSpace(kv[0]), maxAge: -1}
		if len(kv) == 2 {
			cd.value = strings.TrimSpace(kv[1])
		}
		for _, attr := range parts[1:] {
			akv := strings.SplitN(strings.TrimSpace(attr), "=", 2)
			k := strings.ToLower(strings.TrimSpace(akv[0]))
			val := ""
			if len(akv) == 2 {
				val = strings.TrimSpace(akv[1])
			}
			switch k {
			case "domain":
				cd.domain = val
			case "path":
				cd.path = val
			case "secure":
				cd.secure = true
			case "httponly":
				cd.httpOnly = true
			case "max-age":
				if n, err := strconv.ParseInt(val, 10, 64); err == nil {
					cd.maxAge = n
				}
			}
		}
		return vm.RefVal(e.NewJavaList([]*vm.Object{v.NewObjectWithData("Ljava/net/HttpCookie;", cd)})), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getCookieData(self).name)), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getValue", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getCookieData(self).value)), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setValue", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).value = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getDomain", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getCookieData(self).domain
		if d == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(d)), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setDomain", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).domain = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := getCookieData(self).path
		if p == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(p)), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setPath", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).path = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getMaxAge", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(getCookieData(self).maxAge), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setMaxAge", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).maxAge = args[0].Long()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getSecure", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getCookieData(self).secure), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setSecure", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).secure = args[0].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "isHttpOnly", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getCookieData(self).httpOnly), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setHttpOnly", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).httpOnly = args[0].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "hasExpired", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getCookieData(self).maxAge == 0), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "getVersion", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getCookieData(self).version), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "setVersion", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCookieData(self).version = args[0].Int()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpCookie;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getCookieData(self)
		return vm.RefVal(v.NewString(d.name + "=" + d.value)), nil
	})
}
