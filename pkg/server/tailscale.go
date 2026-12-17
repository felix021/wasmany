package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DERPNode matches Tailscale's official tailcfg.DERPNode schema, including all
// self-hosted DERP & IP-DERP parameters (IPv4/IPv6, DERPPort, STUNPort, CertName, InsecureForTests).
type DERPNode struct {
	Name             string `json:"Name"`
	RegionID         int    `json:"RegionID"`
	HostName         string `json:"HostName"`
	CertName         string `json:"CertName,omitempty"`
	IPv4             string `json:"IPv4,omitempty"`
	IPv6             string `json:"IPv6,omitempty"`
	STUNPort         int    `json:"STUNPort,omitempty"`
	STUNOnly         bool   `json:"STUNOnly,omitempty"`
	DERPPort         int    `json:"DERPPort,omitempty"`
	InsecureForTests bool   `json:"InsecureForTests,omitempty"`
	CanPort80        bool   `json:"CanPort80,omitempty"`
}

// DERPRegion matches Tailscale's official tailcfg.DERPRegion schema.
type DERPRegion struct {
	RegionID   int        `json:"RegionID"`
	RegionCode string     `json:"RegionCode"`
	RegionName string     `json:"RegionName"`
	Avoid      bool       `json:"Avoid,omitempty"`
	Nodes      []DERPNode `json:"Nodes"`
}

// DERPMap matches Tailscale's official tailcfg.DERPMap schema.
type DERPMap struct {
	OmitDefaultRegions bool                `json:"OmitDefaultRegions,omitempty"`
	Regions            map[int]*DERPRegion `json:"Regions"`
}

// TailscaleConfig holds all configurable parameters for desktop-integrated Tailscale.
type TailscaleConfig struct {
	Enabled            bool    `json:"enabled"`
	EngineMode         string  `json:"engineMode"` // "auto" | "tailscaled" | "socks5"
	ControlURL         string  `json:"controlUrl"` // "" or "https://controlplane.tailscale.com" or Headscale URL
	AuthKey            string  `json:"authKey,omitempty"`
	Hostname           string  `json:"hostname"`
	AdvertiseTags      string  `json:"advertiseTags,omitempty"`
	AcceptRoutes       bool    `json:"acceptRoutes"`
	AcceptDNS          bool    `json:"acceptDns"`
	ExitNode           string  `json:"exitNode,omitempty"`
	ExitNodeAllowLAN   bool    `json:"exitNodeAllowLan"`
	Ephemeral          bool    `json:"ephemeral"`
	Socks5Addr         string  `json:"socks5Addr,omitempty"` // used in "socks5" mode or managed port override
	StateDir           string  `json:"stateDir,omitempty"`
	RouteTailnet       bool    `json:"routeTailnet"`       // route 100.64.0.0/10 and *.ts.net
	ExtraCIDRs         string  `json:"extraCidrs"`         // comma-separated extra CIDRs to route via Tailscale
	RouteAllTraffic    bool    `json:"routeAllTraffic"`    // route all app traffic via Tailscale (Exit Node)
	DERPMode           string  `json:"derpMode"`           // "default" | "append" | "custom_only"
	CustomDERPURLs     string  `json:"customDerpUrls,omitempty"` // simple shorthand e.g. "https://derp.example.com:6443"
	DERPMap            DERPMap `json:"derpMap"`
}

type TailscalePeer struct {
	ID            string   `json:"id"`
	HostName      string   `json:"hostName"`
	DNSName       string   `json:"dnsName"`
	OS            string   `json:"os"`
	TailscaleIPs  []string `json:"tailscaleIps"`
	Online        bool     `json:"online"`
	Active        bool     `json:"active"`
	Relay         string   `json:"relay"`
	CurAddr       string   `json:"curAddr"`
	RxBytes       int64    `json:"rxBytes"`
	TxBytes       int64    `json:"txBytes"`
}

type TailscaleStatus struct {
	State           string          `json:"state"` // "disconnected" | "connecting" | "needs_login" | "connected" | "error"
	Engine          string          `json:"engine"`
	Error           string          `json:"error,omitempty"`
	AuthURL         string          `json:"authUrl,omitempty"`
	SelfIP          string          `json:"selfIp,omitempty"`
	SelfIPs         []string        `json:"selfIps,omitempty"`
	SelfHostName    string          `json:"selfHostName,omitempty"`
	MagicDNSSuffix  string          `json:"magicDnsSuffix,omitempty"`
	Socks5Addr      string          `json:"socks5Addr,omitempty"`
	HasTailscaleBin bool            `json:"hasTailscaleBin"`
	HasDaemonBin    bool            `json:"hasDaemonBin"`
	Peers           []TailscalePeer `json:"peers"`
	Logs            []string        `json:"logs"`
	Config          TailscaleConfig `json:"config"`
	DERPMapJSON     string          `json:"derpMapJson"`
	HeadscaleYAML   string          `json:"headscaleYaml"`
}

type DERPProbeResult struct {
	RegionID      int    `json:"regionId"`
	RegionCode    string `json:"regionCode"`
	NodeName      string `json:"nodeName"`
	TargetAddr    string `json:"targetAddr"`
	ServerName    string `json:"serverName"`
	DERPOK        bool   `json:"derpOk"`
	DERPStatus    string `json:"derpStatus"`
	DERPRttMs     int64  `json:"derpRttMs"`
	DERPError     string `json:"derpError,omitempty"`
	CertSHA256    string `json:"certSha256,omitempty"`
	STUNOK        bool   `json:"stunOk"`
	STUNRttMs     int64  `json:"stunRttMs"`
	STUNMapped    string `json:"stunMapped,omitempty"`
	STUNError     string `json:"stunError,omitempty"`
}

// TailscaleManager manages an optional Tailscale/Headscale userspace connection,
// custom DERP/IP-DERP configuration, real DERP/STUN probing, and transparent
// SOCKS5 dial routing for /api/fetch and /api/net.
type TailscaleManager struct {
	mu           sync.RWMutex
	cfg          TailscaleConfig
	state        string
	engine       string
	lastErr      string
	authURL      string
	selfIPs      []string
	selfHost     string
	dnsSuffix    string
	peers        []TailscalePeer
	logs         []string
	activeSocks5 string
	extraNets    []*net.IPNet
	tailnetCIDR  *net.IPNet

	daemonCmd    *exec.Cmd
	daemonCancel context.CancelFunc
	socketPath   string
	stateDir     string
	tailscaleBin string
	daemonBin    string
}

func DefaultTailscaleConfig() TailscaleConfig {
	return TailscaleConfig{
		Enabled:          false,
		EngineMode:       "auto",
		ControlURL:       "https://controlplane.tailscale.com",
		Hostname:         "wasmany-os",
		AcceptRoutes:     true,
		AcceptDNS:        true,
		ExitNodeAllowLAN: true,
		RouteTailnet:     true,
		DERPMode:         "default",
		DERPMap: DERPMap{
			OmitDefaultRegions: false,
			Regions:            map[int]*DERPRegion{},
		},
	}
}

func NewTailscaleManager() *TailscaleManager {
	_, tsNet, _ := net.ParseCIDR("100.64.0.0/10")
	tsBin, _ := exec.LookPath("tailscale")
	tsdBin, _ := exec.LookPath("tailscaled")
	m := &TailscaleManager{
		cfg:          DefaultTailscaleConfig(),
		state:        "disconnected",
		tailnetCIDR:  tsNet,
		tailscaleBin: tsBin,
		daemonBin:    tsdBin,
	}
	m.recompileRoutesLocked()
	return m
}

func (m *TailscaleManager) appendLogLocked(format string, args ...any) {
	line := time.Now().Format("15:04:05") + " " + fmt.Sprintf(format, args...)
	m.logs = append(m.logs, line)
	if len(m.logs) > 200 {
		m.logs = m.logs[len(m.logs)-200:]
	}
}

func (m *TailscaleManager) recompileRoutesLocked() {
	m.extraNets = nil
	for _, part := range strings.Split(m.cfg.ExtraCIDRs, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			if ip := net.ParseIP(s); ip != nil {
				if ip.To4() != nil {
					s += "/32"
				} else {
					s += "/128"
				}
			}
		}
		if _, ipNet, err := net.ParseCIDR(s); err == nil {
			m.extraNets = append(m.extraNets, ipNet)
		}
	}
}

// ValidateAndNormalizeDERPMap cleans and validates a DERPMap, enforcing Tailscale
// region ID & port defaults and IP-DERP constraints.
func ValidateAndNormalizeDERPMap(dm *DERPMap, mode string) error {
	if dm == nil {
		return nil
	}
	switch mode {
	case "custom_only":
		dm.OmitDefaultRegions = true
	case "append":
		dm.OmitDefaultRegions = false
	case "default", "":
		dm.OmitDefaultRegions = false
	default:
		return fmt.Errorf("invalid derpMode %q (expected default, append, or custom_only)", mode)
	}
	if dm.Regions == nil {
		dm.Regions = map[int]*DERPRegion{}
	}
	for id, reg := range dm.Regions {
		if reg == nil {
			delete(dm.Regions, id)
			continue
		}
		if reg.RegionID == 0 {
			reg.RegionID = id
		}
		if reg.RegionID < 1 || reg.RegionID > 65535 {
			return fmt.Errorf("invalid DERP RegionID %d (must be 1..65535; 900..999 recommended for custom)", reg.RegionID)
		}
		if strings.TrimSpace(reg.RegionCode) == "" {
			reg.RegionCode = fmt.Sprintf("custom-%d", reg.RegionID)
		}
		if strings.TrimSpace(reg.RegionName) == "" {
			reg.RegionName = reg.RegionCode
		}
		for i := range reg.Nodes {
			n := &reg.Nodes[i]
			n.RegionID = reg.RegionID
			n.HostName = strings.TrimSpace(n.HostName)
			n.IPv4 = strings.TrimSpace(n.IPv4)
			n.IPv6 = strings.TrimSpace(n.IPv6)
			n.CertName = strings.TrimSpace(n.CertName)
			if n.Name == "" {
				n.Name = fmt.Sprintf("%d%c", reg.RegionID, 'a'+rune(i%26))
			}
			if n.HostName == "" && n.IPv4 == "" && n.IPv6 == "" {
				return fmt.Errorf("DERP node %s in region %d requires HostName or IPv4/IPv6", n.Name, reg.RegionID)
			}
			// For IP-DERP without a domain, HostName may be set to IPv4 or CertName
			if n.HostName == "" {
				if n.IPv4 != "" {
					n.HostName = n.IPv4
				} else {
					n.HostName = n.IPv6
				}
			}
			if n.IPv4 != "" && n.IPv4 != "none" && net.ParseIP(n.IPv4) == nil {
				return fmt.Errorf("DERP node %s has invalid IPv4 %q", n.Name, n.IPv4)
			}
			if n.IPv6 != "" && n.IPv6 != "none" && net.ParseIP(n.IPv6) == nil {
				return fmt.Errorf("DERP node %s has invalid IPv6 %q", n.Name, n.IPv6)
			}
			if n.DERPPort < 0 || n.DERPPort > 65535 {
				return fmt.Errorf("DERP node %s has invalid DERPPort %d", n.Name, n.DERPPort)
			}
			if n.STUNPort < -1 || n.STUNPort > 65535 {
				return fmt.Errorf("DERP node %s has invalid STUNPort %d", n.Name, n.STUNPort)
			}
		}
	}
	return nil
}

// RenderDERPMapJSON returns the canonical Tailscale ACL derpMap JSON snippet.
func RenderDERPMapJSON(dm DERPMap) string {
	b, err := json.MarshalIndent(map[string]any{"derpMap": dm}, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}

// RenderHeadscaleDERPYAML returns a ready-to-use Headscale derp.yaml file for custom DERP/IP-DERP.
func RenderHeadscaleDERPYAML(dm DERPMap) string {
	var sb strings.Builder
	sb.WriteString("# Headscale custom DERP map (generated by WasmAny OS)\n")
	sb.WriteString("regions:\n")
	if len(dm.Regions) == 0 {
		sb.WriteString("  # Add custom DERP regions above\n")
		return sb.String()
	}
	// Deterministic sorted region IDs
	ids := make([]int, 0, len(dm.Regions))
	for id := range dm.Regions {
		ids = append(ids, id)
	}
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	for _, id := range ids {
		reg := dm.Regions[id]
		if reg == nil {
			continue
		}
		fmt.Fprintf(&sb, "  %d:\n", reg.RegionID)
		fmt.Fprintf(&sb, "    regionid: %d\n", reg.RegionID)
		fmt.Fprintf(&sb, "    regioncode: %q\n", reg.RegionCode)
		fmt.Fprintf(&sb, "    regionname: %q\n", reg.RegionName)
		if reg.Avoid {
			sb.WriteString("    avoid: true\n")
		}
		sb.WriteString("    nodes:\n")
		for _, n := range reg.Nodes {
			fmt.Fprintf(&sb, "      - name: %q\n", n.Name)
			fmt.Fprintf(&sb, "        regionid: %d\n", reg.RegionID)
			fmt.Fprintf(&sb, "        hostname: %q\n", n.HostName)
			if n.CertName != "" {
				fmt.Fprintf(&sb, "        certname: %q\n", n.CertName)
			}
			if n.IPv4 != "" {
				fmt.Fprintf(&sb, "        ipv4: %q\n", n.IPv4)
			}
			if n.IPv6 != "" {
				fmt.Fprintf(&sb, "        ipv6: %q\n", n.IPv6)
			}
			if n.DERPPort > 0 && n.DERPPort != 443 {
				fmt.Fprintf(&sb, "        derpport: %d\n", n.DERPPort)
			}
			if n.STUNPort != 0 && n.STUNPort != 3478 {
				fmt.Fprintf(&sb, "        stunport: %d\n", n.STUNPort)
			}
			if n.STUNOnly {
				sb.WriteString("        stunonly: true\n")
			}
			if n.InsecureForTests {
				sb.WriteString("        insecurefortests: true\n")
			}
			if n.CanPort80 {
				sb.WriteString("        canport80: true\n")
			}
		}
	}
	return sb.String()
}

// ParseSimpleDERPURLs parses one or more shorthand DERP URLs (e.g. "https://derp.example.com:6443"
// or "https://203.0.113.10:33445") into a normalized Tailscale DERPMap.
func ParseSimpleDERPURLs(raw string, omitDefault bool) (DERPMap, error) {
	dm := DERPMap{
		OmitDefaultRegions: omitDefault,
		Regions:            map[int]*DERPRegion{},
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t' || r == ';'
	})
	rid := 901
	for _, entry := range fields {
		s := strings.TrimSpace(entry)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "://") {
			s = "https://" + s
		}
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return dm, fmt.Errorf("invalid DERP URL %q", entry)
		}
		host := u.Hostname()
		port := 443
		if pStr := u.Port(); pStr != "" {
			p, perr := strconv.Atoi(pStr)
			if perr != nil || p < 1 || p > 65535 {
				return dm, fmt.Errorf("invalid DERP port in %q", entry)
			}
			port = p
		}
		q := u.Query()
		stunPort := 3478
		if spStr := strings.TrimSpace(q.Get("stun")); spStr != "" {
			if sp, err := strconv.Atoi(spStr); err == nil && sp >= -1 && sp <= 65535 {
				stunPort = sp
			}
		}
		ip := net.ParseIP(host)
		node := DERPNode{
			Name:     fmt.Sprintf("%da", rid),
			RegionID: rid,
			HostName: host,
			DERPPort: port,
			STUNPort: stunPort,
			CertName: strings.TrimSpace(q.Get("cert")),
		}
		if ip != nil {
			if ip.To4() != nil {
				node.IPv4 = ip.String()
			} else {
				node.IPv6 = ip.String()
			}
			if node.CertName == "" {
				node.InsecureForTests = true
			}
		}
		if q.Get("insecure") == "1" || strings.EqualFold(q.Get("insecure"), "true") {
			node.InsecureForTests = true
		}
		code := fmt.Sprintf("custom%d", rid-900)
		dm.Regions[rid] = &DERPRegion{
			RegionID:   rid,
			RegionCode: code,
			RegionName: fmt.Sprintf("Custom DERP (%s:%d)", host, port),
			Nodes:      []DERPNode{node},
		}
		rid++
		if rid > 999 {
			break
		}
	}
	return dm, nil
}

// UpdateConfig validates and stores a new TailscaleConfig.
func (m *TailscaleManager) UpdateConfig(next TailscaleConfig) error {
	if next.EngineMode == "" {
		next.EngineMode = "auto"
	}
	if next.Hostname == "" {
		next.Hostname = "wasmany-os"
	}
	if next.ControlURL == "" {
		next.ControlURL = "https://controlplane.tailscale.com"
	}
	if strings.TrimSpace(next.CustomDERPURLs) != "" && len(next.DERPMap.Regions) == 0 {
		if next.DERPMode == "" || next.DERPMode == "default" {
			next.DERPMode = "append"
		}
		parsed, err := ParseSimpleDERPURLs(next.CustomDERPURLs, next.DERPMode == "custom_only")
		if err != nil {
			return err
		}
		next.DERPMap = parsed
	}
	if next.DERPMode == "" {
		next.DERPMode = "default"
	}
	if err := ValidateAndNormalizeDERPMap(&next.DERPMap, next.DERPMode); err != nil {
		return err
	}
	m.mu.Lock()
	// Keep previous authKey if caller omitted redacted key
	if next.AuthKey == "********" {
		next.AuthKey = m.cfg.AuthKey
	}
	m.cfg = next
	m.recompileRoutesLocked()
	m.appendLogLocked("config updated (mode=%s control=%s derpMode=%s regions=%d)",
		next.EngineMode, next.ControlURL, next.DERPMode, len(next.DERPMap.Regions))
	m.mu.Unlock()
	return nil
}

// ShouldRoute reports whether traffic to host should be routed through Tailscale.
func (m *TailscaleManager) ShouldRoute(host string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.state != "connected" || m.activeSocks5 == "" {
		return false
	}
	if m.cfg.RouteAllTraffic {
		return true
	}
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "" {
		return false
	}
	if m.cfg.RouteTailnet {
		if strings.HasSuffix(h, ".ts.net") || (m.dnsSuffix != "" && strings.HasSuffix(h, "."+strings.ToLower(m.dnsSuffix))) {
			return true
		}
		if ip := net.ParseIP(h); ip != nil && m.tailnetCIDR != nil && m.tailnetCIDR.Contains(ip) {
			return true
		}
		// Match known peer short hostnames
		for _, p := range m.peers {
			if p.HostName != "" && strings.EqualFold(p.HostName, h) {
				return true
			}
		}
	}
	if ip := net.ParseIP(h); ip != nil {
		for _, n := range m.extraNets {
			if n.Contains(ip) {
				return true
			}
		}
	}
	return false
}

// DialContext opens a TCP connection through the active Tailscale SOCKS5 proxy.
func (m *TailscaleManager) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	m.mu.RLock()
	socksAddr := m.activeSocks5
	st := m.state
	m.mu.RUnlock()
	if st != "connected" || socksAddr == "" {
		return nil, errors.New("tailscale is not connected")
	}
	return dialSOCKS5(ctx, socksAddr, addr)
}

// dialSOCKS5 implements a minimal RFC 1928 SOCKS5 TCP dialer with zero dependencies.
func dialSOCKS5(ctx context.Context, proxyAddr, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, err
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("invalid port %q", portStr)
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("tailscale socks5 dial %s: %w", proxyAddr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
		defer conn.SetDeadline(time.Time{})
	} else {
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
		defer conn.SetDeadline(time.Time{})
	}

	// Greeting: VER=5, NMETHODS=1, METHOD=0 (no auth)
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var greetResp [2]byte
	if _, err := io.ReadFull(conn, greetResp[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if greetResp[0] != 0x05 || greetResp[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 auth rejected: %x", greetResp)
	}

	// CONNECT request
	var req bytes.Buffer
	req.Write([]byte{0x05, 0x01, 0x00})
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req.WriteByte(0x01)
			req.Write(ip4)
		} else {
			req.WriteByte(0x04)
			req.Write(ip.To16())
		}
	} else {
		if len(host) > 255 {
			_ = conn.Close()
			return nil, fmt.Errorf("socks5 hostname too long: %s", host)
		}
		req.WriteByte(0x03)
		req.WriteByte(byte(len(host)))
		req.WriteString(host)
	}
	var pbuf [2]byte
	binary.BigEndian.PutUint16(pbuf[:], uint16(portNum))
	req.Write(pbuf[:])

	if _, err := conn.Write(req.Bytes()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if hdr[0] != 0x05 || hdr[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect failed (rep=%d) to %s", hdr[1], targetAddr)
	}
	// Drain bound address
	var skip int
	switch hdr[3] {
	case 0x01:
		skip = 4 + 2
	case 0x04:
		skip = 16 + 2
	case 0x03:
		var lb [1]byte
		if _, err := io.ReadFull(conn, lb[:]); err != nil {
			_ = conn.Close()
			return nil, err
		}
		skip = int(lb[0]) + 2
	default:
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 unknown atyp %d", hdr[3])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(skip)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// ProbeDERPNode runs a real TCP/TLS Upgrade: derp handshake (with full IP-DERP
// IPv4/DERPPort/CertName/InsecureForTests semantics) AND an RFC 5389 UDP STUN Binding probe.
func ProbeDERPNode(ctx context.Context, reg DERPRegion, node DERPNode) DERPProbeResult {
	res := DERPProbeResult{
		RegionID:   reg.RegionID,
		RegionCode: reg.RegionCode,
		NodeName:   node.Name,
	}
	dialHost := node.IPv4
	if dialHost == "" || dialHost == "none" {
		dialHost = node.HostName
	}
	if dialHost == "" {
		res.DERPError = "missing IPv4 and HostName"
		return res
	}
	derpPort := node.DERPPort
	if derpPort <= 0 {
		derpPort = 443
	}
	res.TargetAddr = net.JoinHostPort(dialHost, strconv.Itoa(derpPort))

	// Determine TLS ServerName & optional sha256-raw cert pin (Tailscale IP-DERP spec)
	sni := node.HostName
	pinnedHex := ""
	if node.CertName != "" {
		if strings.HasPrefix(strings.ToLower(node.CertName), "sha256-raw:") {
			pinnedHex = strings.ToLower(strings.TrimSpace(node.CertName[len("sha256-raw:"):]))
			// With sha256-raw pinning, ServerName is typically omitted or HostName
			if net.ParseIP(sni) != nil {
				sni = ""
			}
		} else {
			sni = node.CertName
		}
	}
	res.ServerName = sni

	if !node.STUNOnly {
		t0 := time.Now()
		dialer := &net.Dialer{Timeout: 6 * time.Second}
		rawConn, err := dialer.DialContext(ctx, "tcp", res.TargetAddr)
		if err != nil {
			res.DERPError = "tcp dial: " + err.Error()
		} else {
			tlsCfg := &tls.Config{
				ServerName:         sni,
				InsecureSkipVerify: node.InsecureForTests || pinnedHex != "",
				MinVersion:         tls.VersionTLS12,
			}
			if pinnedHex != "" {
				tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
					if len(rawCerts) == 0 {
						return errors.New("no peer certificate")
					}
					sum := sha256.Sum256(rawCerts[0])
					got := hex.EncodeToString(sum[:])
					if got != pinnedHex {
						return fmt.Errorf("cert sha256-raw mismatch: got %s want %s", got, pinnedHex)
					}
					return nil
				}
			}
			tlsConn := tls.Client(rawConn, tlsCfg)
			_ = tlsConn.SetDeadline(time.Now().Add(7 * time.Second))
			if err := tlsConn.HandshakeContext(ctx); err != nil {
				res.DERPError = "tls handshake: " + err.Error()
			} else {
				cs := tlsConn.ConnectionState()
				if len(cs.PeerCertificates) > 0 {
					sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
					res.CertSHA256 = hex.EncodeToString(sum[:])
				}
				hostHdr := node.HostName
				if hostHdr == "" {
					hostHdr = dialHost
				}
				reqStr := fmt.Sprintf("GET /derp HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: derp\r\nUser-Agent: wasmany-derp-probe\r\n\r\n", hostHdr)
				if _, err := io.WriteString(tlsConn, reqStr); err != nil {
					res.DERPError = "write upgrade: " + err.Error()
				} else {
					br := bufio.NewReader(tlsConn)
					statusLine, err := br.ReadString('\n')
					if err != nil {
						res.DERPError = "read response: " + err.Error()
					} else {
						res.DERPStatus = strings.TrimSpace(statusLine)
						res.DERPRttMs = time.Since(t0).Milliseconds()
						if strings.Contains(res.DERPStatus, " 101 ") {
							res.DERPOK = true
						} else {
							res.DERPError = "expected HTTP 101 Switching Protocols, got: " + res.DERPStatus
						}
					}
				}
			}
			_ = tlsConn.Close()
		}
	}

	// STUN UDP Binding Request probe (unless STUNPort == -1)
	if node.STUNPort != -1 {
		stunPort := node.STUNPort
		if stunPort == 0 {
			stunPort = 3478
		}
		mapped, rtt, serr := probeSTUN(ctx, net.JoinHostPort(dialHost, strconv.Itoa(stunPort)))
		if serr != nil {
			res.STUNError = serr.Error()
		} else {
			res.STUNOK = true
			res.STUNMapped = mapped
			res.STUNRttMs = rtt.Milliseconds()
		}
	}
	return res
}

// probeSTUN sends a minimal RFC 5389 STUN Binding Request and parses XOR-MAPPED-ADDRESS / MAPPED-ADDRESS.
func probeSTUN(ctx context.Context, addr string) (string, time.Duration, error) {
	t0 := time.Now()
	d := &net.Dialer{Timeout: 4 * time.Second}
	conn, err := d.DialContext(ctx, "udp", addr)
	if err != nil {
		return "", 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))

	var req [20]byte
	binary.BigEndian.PutUint16(req[0:2], 0x0001)     // Binding Request
	binary.BigEndian.PutUint16(req[2:4], 0)          // Length = 0
	binary.BigEndian.PutUint32(req[4:8], 0x2112A442) // Magic Cookie
	_, _ = rand.Read(req[8:20])                      // Transaction ID

	if _, err := conn.Write(req[:]); err != nil {
		return "", 0, err
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		return "", 0, err
	}
	if n < 20 || binary.BigEndian.Uint16(buf[0:2]) != 0x0101 || !bytes.Equal(buf[8:20], req[8:20]) {
		return "", 0, errors.New("invalid STUN Binding Response")
	}
	// Parse attributes
	pos := 20
	for pos+4 <= n {
		attrType := binary.BigEndian.Uint16(buf[pos : pos+2])
		attrLen := int(binary.BigEndian.Uint16(buf[pos+2 : pos+4]))
		pos += 4
		if pos+attrLen > n {
			break
		}
		val := buf[pos : pos+attrLen]
		if (attrType == 0x0020 || attrType == 0x0001) && attrLen >= 8 { // XOR-MAPPED-ADDRESS or MAPPED-ADDRESS
			family := val[1]
			port := binary.BigEndian.Uint16(val[2:4])
			if attrType == 0x0020 {
				port ^= 0x2112
			}
			if family == 0x01 && attrLen >= 8 {
				ip := make(net.IP, 4)
				copy(ip, val[4:8])
				if attrType == 0x0020 {
					cookie := buf[4:8]
					for i := 0; i < 4; i++ {
						ip[i] ^= cookie[i]
					}
				}
				return net.JoinHostPort(ip.String(), strconv.Itoa(int(port))), time.Since(t0), nil
			}
		}
		pos += (attrLen + 3) &^ 3
	}
	return "ok", time.Since(t0), nil
}

// defaultTailscaleStateDir returns a stable, persistent state directory keyed by
// control plane URL so disconnect/reconnect (and server restarts) reuse the same
// Tailscale/Headscale node key without triggering re-authorization.
func defaultTailscaleStateDir(controlURL string) (string, error) {
	key := strings.ToLower(strings.TrimRight(strings.TrimSpace(controlURL), "/"))
	if key == "" {
		key = "official"
	}
	sum := sha256.Sum256([]byte(key))
	sub := hex.EncodeToString(sum[:8])
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "wasmany", "tailscale", sub)
	if err := os.MkdirAll(dir, 0700); err != nil {
		// Fallback to temp dir if user config dir is read-only
		dir = filepath.Join(os.TempDir(), "wasmany-tailscale", sub)
		if err2 := os.MkdirAll(dir, 0700); err2 != nil {
			return "", err2
		}
	}
	return dir, nil
}

// Connect starts the configured Tailscale engine (managed userspace tailscaled or external SOCKS5).
func (m *TailscaleManager) Connect(ctx context.Context) error {
	m.Disconnect()

	m.mu.Lock()
	cfg := m.cfg
	m.cfg.Enabled = true
	m.state = "connecting"
	m.lastErr = ""
	m.authURL = ""
	mode := cfg.EngineMode
	if mode == "" || mode == "auto" {
		if m.daemonBin != "" && m.tailscaleBin != "" {
			mode = "tailscaled"
		} else {
			mode = "socks5"
		}
	}
	m.engine = mode
	m.appendLogLocked("connecting via engine=%s control=%s derpMode=%s", mode, cfg.ControlURL, cfg.DERPMode)
	m.mu.Unlock()

	if mode == "socks5" {
		addr := strings.TrimSpace(cfg.Socks5Addr)
		if addr == "" {
			addr = "127.0.0.1:1055"
		}
		d := &net.Dialer{Timeout: 3 * time.Second}
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			m.mu.Lock()
			m.state = "error"
			m.lastErr = fmt.Sprintf("SOCKS5 proxy %s unreachable: %v", addr, err)
			m.appendLogLocked("ERROR: %s", m.lastErr)
			m.mu.Unlock()
			return errors.New(m.lastErr)
		}
		_ = c.Close()
		m.mu.Lock()
		m.activeSocks5 = addr
		m.state = "connected"
		m.appendLogLocked("connected to Tailscale SOCKS5 proxy at %s", addr)
		m.mu.Unlock()
		// Best-effort status query from host tailscale CLI if available
		m.refreshStatusFromCLI("")
		return nil
	}

	// Managed isolated userspace tailscaled (--tun=userspace-networking)
	if m.daemonBin == "" || m.tailscaleBin == "" {
		err := errors.New("tailscale/tailscaled binaries not found on host; install tailscale or switch Engine Mode to SOCKS5 proxy")
		m.mu.Lock()
		m.state = "error"
		m.lastErr = err.Error()
		m.appendLogLocked("ERROR: %v", err)
		m.mu.Unlock()
		return err
	}

	stateDir := strings.TrimSpace(cfg.StateDir)
	if stateDir == "" {
		var err error
		stateDir, err = defaultTailscaleStateDir(cfg.ControlURL)
		if err != nil {
			return err
		}
	} else {
		_ = os.MkdirAll(stateDir, 0700)
	}
	// Remove any stale Unix socket from an earlier run before launching tailscaled
	_ = os.Remove(filepath.Join(stateDir, "tailscaled.sock"))
	// Persist custom DERP map JSON & Headscale YAML into state dir for reference/tooling
	_ = os.WriteFile(filepath.Join(stateDir, "derp-map.json"), []byte(RenderDERPMapJSON(cfg.DERPMap)), 0600)
	_ = os.WriteFile(filepath.Join(stateDir, "derp.yaml"), []byte(RenderHeadscaleDERPYAML(cfg.DERPMap)), 0600)

	// Pick free local port for SOCKS5 proxy
	socksAddr := strings.TrimSpace(cfg.Socks5Addr)
	if socksAddr == "" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		socksAddr = ln.Addr().String()
		_ = ln.Close()
	}
	sockPath := filepath.Join(stateDir, "tailscaled.sock")
	stateFile := filepath.Join(stateDir, "tailscaled.state")

	dCtx, dCancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(dCtx, m.daemonBin,
		"--tun=userspace-networking",
		"--statedir="+stateDir,
		"--state="+stateFile,
		"--socket="+sockPath,
		"--socks5-server="+socksAddr,
	)
	var logBuf bytes.Buffer
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	if err := cmd.Start(); err != nil {
		dCancel()
		m.mu.Lock()
		m.state = "error"
		m.lastErr = "start tailscaled: " + err.Error()
		m.appendLogLocked("ERROR: %s", m.lastErr)
		m.mu.Unlock()
		return err
	}

	m.mu.Lock()
	m.daemonCmd = cmd
	m.daemonCancel = dCancel
	m.socketPath = sockPath
	m.stateDir = stateDir
	m.activeSocks5 = socksAddr
	m.appendLogLocked("started userspace tailscaled (pid=%d socks5=%s)", cmd.Process.Pid, socksAddr)
	m.mu.Unlock()

	// Wait up to 5s for socket file
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(sockPath); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Run tailscale up in background so interactive login URL returns immediately
	upArgs := []string{"--socket=" + sockPath, "up"}
	if cfg.ControlURL != "" {
		upArgs = append(upArgs, "--login-server="+cfg.ControlURL)
	}
	if cfg.Hostname != "" {
		upArgs = append(upArgs, "--hostname="+cfg.Hostname)
	}
	if cfg.AuthKey != "" {
		upArgs = append(upArgs, "--authkey="+cfg.AuthKey)
	}
	if cfg.AcceptRoutes {
		upArgs = append(upArgs, "--accept-routes")
	}
	if cfg.AcceptDNS {
		upArgs = append(upArgs, "--accept-dns")
	} else {
		upArgs = append(upArgs, "--accept-dns=false")
	}
	if cfg.AdvertiseTags != "" {
		upArgs = append(upArgs, "--advertise-tags="+cfg.AdvertiseTags)
	}
	if cfg.ExitNode != "" {
		upArgs = append(upArgs, "--exit-node="+cfg.ExitNode)
		if cfg.ExitNodeAllowLAN {
			upArgs = append(upArgs, "--exit-node-allow-lan-access")
		}
	}

	go func() {
		upCmd := exec.CommandContext(dCtx, m.tailscaleBin, upArgs...)
		out, err := upCmd.CombinedOutput()
		txt := strings.TrimSpace(string(out))
		m.mu.Lock()
		if txt != "" {
			for _, l := range strings.Split(txt, "\n") {
				l = strings.TrimSpace(l)
				if l != "" {
					m.appendLogLocked("[up] %s", l)
				}
				if idx := strings.Index(l, "https://"); idx >= 0 {
					u := strings.Fields(l[idx:])[0]
					if m.state != "connected" {
						m.authURL = u
						if m.state == "connecting" {
							m.state = "needs_login"
						}
					}
				}
			}
		}
		if err != nil && dCtx.Err() == nil {
			m.lastErr = err.Error()
			if m.authURL == "" {
				m.state = "error"
			}
		}
		m.mu.Unlock()
		m.refreshStatusFromCLI(sockPath)
	}()

	// Poll status briefly to surface auth URL or Running state quickly
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-dCtx.Done():
				return
			case <-ticker.C:
				m.refreshStatusFromCLI(sockPath)
			}
		}
	}()

	return nil
}

func (m *TailscaleManager) refreshStatusFromCLI(sockPath string) {
	if m.tailscaleBin == "" {
		return
	}
	args := []string{}
	if sockPath != "" {
		args = append(args, "--socket="+sockPath)
	}
	args = append(args, "status", "--json")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, m.tailscaleBin, args...).Output()
	if err != nil || len(out) == 0 {
		return
	}
	var raw struct {
		BackendState   string `json:"BackendState"`
		AuthURL        string `json:"AuthURL"`
		MagicDNSSuffix string `json:"MagicDNSSuffix"`
		Self           *struct {
			HostName     string   `json:"HostName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
		Peer map[string]struct {
			ID           string   `json:"ID"`
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			OS           string   `json:"OS"`
			TailscaleIPs []string `json:"TailscaleIPs"`
			Online       bool     `json:"Online"`
			Active       bool     `json:"Active"`
			Relay        string   `json:"Relay"`
			CurAddr      string   `json:"CurAddr"`
			RxBytes      int64    `json:"RxBytes"`
			TxBytes      int64    `json:"TxBytes"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if raw.AuthURL != "" {
		m.authURL = raw.AuthURL
	}
	if raw.MagicDNSSuffix != "" {
		m.dnsSuffix = raw.MagicDNSSuffix
	}
	if raw.Self != nil {
		m.selfHost = raw.Self.HostName
		m.selfIPs = raw.Self.TailscaleIPs
	}
	peers := make([]TailscalePeer, 0, len(raw.Peer))
	for _, p := range raw.Peer {
		peers = append(peers, TailscalePeer{
			ID:           p.ID,
			HostName:     p.HostName,
			DNSName:      p.DNSName,
			OS:           p.OS,
			TailscaleIPs: p.TailscaleIPs,
			Online:       p.Online,
			Active:       p.Active,
			Relay:        p.Relay,
			CurAddr:      p.CurAddr,
			RxBytes:      p.RxBytes,
			TxBytes:      p.TxBytes,
		})
	}
	m.peers = peers
	switch raw.BackendState {
	case "Running":
		m.state = "connected"
		m.authURL = ""
	case "NeedsLogin":
		m.state = "needs_login"
	case "Starting":
		if m.state != "connected" {
			m.state = "connecting"
		}
	}
}

// Disconnect stops any managed userspace tailscaled and clears active routing.
func (m *TailscaleManager) Disconnect() {
	m.mu.Lock()
	cancel := m.daemonCancel
	cmd := m.daemonCmd
	sock := m.socketPath
	tsBin := m.tailscaleBin
	m.daemonCancel = nil
	m.daemonCmd = nil
	m.activeSocks5 = ""
	m.socketPath = ""
	m.state = "disconnected"
	m.authURL = ""
	m.selfIPs = nil
	m.selfHost = ""
	m.dnsSuffix = ""
	m.peers = nil
	m.cfg.Enabled = false
	m.appendLogLocked("disconnected")
	m.mu.Unlock()

	// Ask tailscaled to bring interface down gracefully so tailscaled.state is flushed cleanly.
	if sock != "" && tsBin != "" {
		downCtx, downCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = exec.CommandContext(downCtx, tsBin, "--socket="+sock, "down").Run()
		downCancel()
	}
	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	if sock != "" {
		_ = os.Remove(sock)
	}
}

// Close releases background Tailscale resources on server shutdown.
func (m *TailscaleManager) Close() {
	m.Disconnect()
}

// Status returns a full sanitized snapshot for the Desktop OS Tailscale UI.
func (m *TailscaleManager) Status() TailscaleStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfgCopy := m.cfg
	if cfgCopy.AuthKey != "" {
		cfgCopy.AuthKey = "********"
	}
	selfIP := ""
	if len(m.selfIPs) > 0 {
		selfIP = m.selfIPs[0]
	}
	logsCopy := append([]string(nil), m.logs...)
	peersCopy := append([]TailscalePeer(nil), m.peers...)
	authURL := m.authURL
	if m.state == "connected" {
		authURL = ""
	}
	return TailscaleStatus{
		State:           m.state,
		Engine:          m.engine,
		Error:           m.lastErr,
		AuthURL:         authURL,
		SelfIP:          selfIP,
		SelfIPs:         append([]string(nil), m.selfIPs...),
		SelfHostName:    m.selfHost,
		MagicDNSSuffix:  m.dnsSuffix,
		Socks5Addr:      m.activeSocks5,
		HasTailscaleBin: m.tailscaleBin != "",
		HasDaemonBin:    m.daemonBin != "",
		Peers:           peersCopy,
		Logs:            logsCopy,
		Config:          cfgCopy,
		DERPMapJSON:     RenderDERPMapJSON(m.cfg.DERPMap),
		HeadscaleYAML:   RenderHeadscaleDERPYAML(m.cfg.DERPMap),
	}
}

// RegisterRoutes mounts /api/tailscale/* endpoints on the server mux.
func (m *TailscaleManager) RegisterRoutes(mux *http.ServeMux, auth *AuthManager, setCORS func(http.ResponseWriter, *http.Request) bool) {
	authorize := func(w http.ResponseWriter, r *http.Request) bool {
		if auth != nil {
			if _, status, msg := auth.AuthorizeRelay(r); status != 0 {
				if status == http.StatusUnauthorized {
					w.Header().Set("WWW-Authenticate", `Bearer realm="wasmany"`)
				}
				http.Error(w, msg, status)
				return false
			}
		}
		return true
	}

	mux.HandleFunc("/api/tailscale/status", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(m.Status())
	})

	mux.HandleFunc("/api/tailscale/config", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var next TailscaleConfig
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&next); err != nil {
			http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := m.UpdateConfig(next); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(m.Status())
	})

	mux.HandleFunc("/api/tailscale/connect", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Optional config payload included with connect
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if len(bytes.TrimSpace(body)) > 0 {
			var next TailscaleConfig
			if err := json.Unmarshal(body, &next); err != nil {
				http.Error(w, "invalid config: "+err.Error(), http.StatusBadRequest)
				return
			}
			if err := m.UpdateConfig(next); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		if err := m.Connect(r.Context()); err != nil {
			log.Printf("[tailscale] connect failed: %v", err)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(m.Status())
	})

	mux.HandleFunc("/api/tailscale/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		m.Disconnect()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(m.Status())
	})

	mux.HandleFunc("/api/tailscale/probe-derp", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			DERPMap DERPMap `json:"derpMap"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
			http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := ValidateAndNormalizeDERPMap(&req.DERPMap, "append"); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var results []DERPProbeResult
		var wg sync.WaitGroup
		var rmu sync.Mutex
		for _, reg := range req.DERPMap.Regions {
			if reg == nil {
				continue
			}
			for _, node := range reg.Nodes {
				regCopy := *reg
				nodeCopy := node
				wg.Add(1)
				go func() {
					defer wg.Done()
					pr := ProbeDERPNode(r.Context(), regCopy, nodeCopy)
					rmu.Lock()
					results = append(results, pr)
					rmu.Unlock()
				}()
			}
		}
		wg.Wait()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	})

	mux.HandleFunc("/api/tailscale/ping", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Target string `json:"target"`
			Port   int    `json:"port"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Target) == "" {
			http.Error(w, "target required", http.StatusBadRequest)
			return
		}
		t0 := time.Now()
		m.mu.RLock()
		sockPath := m.socketPath
		tsBin := m.tailscaleBin
		m.mu.RUnlock()

		if tsBin != "" && sockPath != "" {
			ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, tsBin, "--socket="+sockPath, "ping", "-c", "1", req.Target).CombinedOutput()
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     err == nil,
				"rttMs":  time.Since(t0).Milliseconds(),
				"output": strings.TrimSpace(string(out)),
			})
			return
		}
		port := req.Port
		if port <= 0 {
			port = 80
		}
		c, err := m.DialContext(r.Context(), "tcp", net.JoinHostPort(req.Target, strconv.Itoa(port)))
		if c != nil {
			_ = c.Close()
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     err == nil,
			"rttMs":  time.Since(t0).Milliseconds(),
			"output": fmt.Sprintf("tcp %s:%d -> err=%v", req.Target, port, err),
		})
	})
}
