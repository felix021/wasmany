package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
)

// NetPolicyConfig defines configurable network egress rules shared by
// the HTTP fetch relay (/api/fetch) and the TCP/UDP WebSocket relay (/api/net).
//
// Safe defaults:
//   - Loopback (127.0.0.0/8, ::1, localhost) is DENIED (browser handles loopback locally).
//   - Cloud metadata & link-local (169.254.0.0/16, fe80::/10, metadata.*) are DENIED.
//   - Private LAN (RFC1918, ULA fc00::/7, CGNAT 100.64.0.0/10) is DENIED unless explicitly enabled.
type NetPolicyConfig struct {
	EnableHTTP    *bool    `json:"enable_http,omitempty"`
	EnableTCP     *bool    `json:"enable_tcp,omitempty"`
	EnableUDP     *bool    `json:"enable_udp,omitempty"`
	AllowPrivate  bool     `json:"allow_private"`
	AllowLoopback bool     `json:"allow_loopback"`
	AllowCIDRs    []string `json:"allow_cidrs,omitempty"`
	DenyCIDRs     []string `json:"deny_cidrs,omitempty"`
	AllowHosts    []string `json:"allow_hosts,omitempty"`
	DenyHosts     []string `json:"deny_hosts,omitempty"`
	AllowPorts    []int    `json:"allow_ports,omitempty"`
	DenyPorts     []int    `json:"deny_ports,omitempty"`
	HTTPMethods   []string `json:"http_allow_methods,omitempty"`
}

// NetPolicy is the compiled, immutable runtime network policy.
type NetPolicy struct {
	EnableHTTP    bool
	EnableTCP     bool
	EnableUDP     bool
	AllowPrivate  bool
	AllowLoopback bool

	allowNets    []*net.IPNet
	denyNets     []*net.IPNet
	allowHosts   []string
	denyHosts    []string
	allowPorts   map[int]bool
	denyPorts    map[int]bool
	httpMethods  map[string]bool
	cgnatNet     *net.IPNet
	zeroNet      *net.IPNet
	ec2MetaNet   *net.IPNet
	defaultHosts []string
	rawConfig    NetPolicyConfig
	lookupIP     func(ctx context.Context, host string) ([]net.IPAddr, error)
}

// Config returns a copy of the NetPolicyConfig used to compile this policy.
func (p *NetPolicy) Config() NetPolicyConfig {
	eh, et, eu := p.EnableHTTP, p.EnableTCP, p.EnableUDP
	cfg := p.rawConfig
	cfg.EnableHTTP = &eh
	cfg.EnableTCP = &et
	cfg.EnableUDP = &eu
	cfg.AllowPrivate = p.AllowPrivate
	cfg.AllowLoopback = p.AllowLoopback
	if len(cfg.HTTPMethods) == 0 {
		cfg.HTTPMethods = []string{"GET", "HEAD", "POST", "OPTIONS"}
	}
	return cfg
}

func defaultNetPolicyConfig() NetPolicyConfig {
	t := true
	return NetPolicyConfig{
		EnableHTTP:  &t,
		EnableTCP:   &t,
		EnableUDP:   &t,
		HTTPMethods: []string{"GET", "HEAD", "POST", "OPTIONS"},
	}
}

func loadNetPolicyFile(path string, cfg *NetPolicyConfig) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, cfg)
}

func compileNetPolicy(cfg NetPolicyConfig) (*NetPolicy, error) {
	p := &NetPolicy{
		EnableHTTP:    cfg.EnableHTTP == nil || *cfg.EnableHTTP,
		EnableTCP:     cfg.EnableTCP == nil || *cfg.EnableTCP,
		EnableUDP:     cfg.EnableUDP == nil || *cfg.EnableUDP,
		AllowPrivate:  cfg.AllowPrivate,
		AllowLoopback: cfg.AllowLoopback,
		allowPorts:    make(map[int]bool),
		denyPorts:     make(map[int]bool),
		httpMethods:   make(map[string]bool),
		defaultHosts:  []string{"metadata.google.internal", "metadata.goog", "instance-data"},
	}
	_, p.cgnatNet, _ = net.ParseCIDR("100.64.0.0/10")
	_, p.zeroNet, _ = net.ParseCIDR("0.0.0.0/8")
	_, p.ec2MetaNet, _ = net.ParseCIDR("fd00:ec2::/32")

	parseCIDR := func(s string) (*net.IPNet, error) {
		s = strings.TrimSpace(s)
		if !strings.Contains(s, "/") {
			ip := net.ParseIP(s)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP/CIDR %q", s)
			}
			if ip.To4() != nil {
				s += "/32"
			} else {
				s += "/128"
			}
		}
		_, n, err := net.ParseCIDR(s)
		return n, err
	}

	for _, c := range cfg.AllowCIDRs {
		if strings.TrimSpace(c) == "" {
			continue
		}
		n, err := parseCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("allow_cidrs: %w", err)
		}
		p.allowNets = append(p.allowNets, n)
	}
	for _, c := range cfg.DenyCIDRs {
		if strings.TrimSpace(c) == "" {
			continue
		}
		n, err := parseCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("deny_cidrs: %w", err)
		}
		p.denyNets = append(p.denyNets, n)
	}
	for _, h := range cfg.AllowHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			p.allowHosts = append(p.allowHosts, h)
		}
	}
	for _, h := range cfg.DenyHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			p.denyHosts = append(p.denyHosts, h)
		}
	}
	for _, port := range cfg.AllowPorts {
		if port > 0 && port <= 65535 {
			p.allowPorts[port] = true
		}
	}
	for _, port := range cfg.DenyPorts {
		if port > 0 && port <= 65535 {
			p.denyPorts[port] = true
		}
	}
	methods := cfg.HTTPMethods
	if len(methods) == 0 {
		methods = []string{"GET", "HEAD", "POST", "OPTIONS"}
	}
	for _, m := range methods {
		p.httpMethods[strings.ToUpper(strings.TrimSpace(m))] = true
	}
	eh, et, eu := p.EnableHTTP, p.EnableTCP, p.EnableUDP
	p.rawConfig = NetPolicyConfig{
		EnableHTTP:    &eh,
		EnableTCP:     &et,
		EnableUDP:     &eu,
		AllowPrivate:  p.AllowPrivate,
		AllowLoopback: p.AllowLoopback,
		AllowCIDRs:    append([]string(nil), cfg.AllowCIDRs...),
		DenyCIDRs:     append([]string(nil), cfg.DenyCIDRs...),
		AllowHosts:    append([]string(nil), cfg.AllowHosts...),
		DenyHosts:     append([]string(nil), cfg.DenyHosts...),
		AllowPorts:    append([]int(nil), cfg.AllowPorts...),
		DenyPorts:     append([]int(nil), cfg.DenyPorts...),
		HTTPMethods:   append([]string(nil), methods...),
	}
	return p, nil
}

func matchHostPattern(pattern, host string) bool {
	pattern = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(pattern), "."))
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if pattern == "" || host == "" {
		return false
	}
	if pattern == "*" {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suf := pattern[1:] // ".example.com"
		return strings.HasSuffix(host, suf) || host == pattern[2:]
	}
	return host == pattern
}

func (p *NetPolicy) CheckHTTPMethod(method string) error {
	if !p.EnableHTTP {
		return fmt.Errorf("http relay disabled by policy")
	}
	m := strings.ToUpper(strings.TrimSpace(method))
	if !p.httpMethods[m] {
		return fmt.Errorf("http method %q denied by policy", m)
	}
	return nil
}

func (p *NetPolicy) CheckProtocol(proto string) error {
	switch strings.ToLower(proto) {
	case "http", "https":
		if !p.EnableHTTP {
			return fmt.Errorf("http relay disabled by policy")
		}
	case "tcp":
		if !p.EnableTCP {
			return fmt.Errorf("tcp relay disabled by policy")
		}
	case "udp":
		if !p.EnableUDP {
			return fmt.Errorf("udp relay disabled by policy")
		}
	default:
		return fmt.Errorf("unsupported protocol %q", proto)
	}
	return nil
}

func (p *NetPolicy) checkHostAndPort(proto, host string, port int) error {
	if err := p.CheckProtocol(proto); err != nil {
		return err
	}
	host = strings.TrimSpace(host)
	if host == "" || port <= 0 || port > 65535 {
		return fmt.Errorf("invalid host %q or port %d", host, port)
	}
	if p.denyPorts[port] {
		return fmt.Errorf("port %d denied by policy", port)
	}
	if len(p.allowPorts) > 0 && !p.allowPorts[port] {
		return fmt.Errorf("port %d not in allow_ports", port)
	}

	lh := strings.ToLower(strings.TrimSuffix(host, "."))
	if !p.AllowLoopback && (lh == "localhost" || strings.HasSuffix(lh, ".localhost")) {
		return fmt.Errorf("loopback host %q denied by policy (handled locally in browser)", host)
	}
	for _, dh := range p.defaultHosts {
		if matchHostPattern(dh, lh) {
			return fmt.Errorf("metadata host %q denied by policy", host)
		}
	}
	for _, dh := range p.denyHosts {
		if matchHostPattern(dh, lh) {
			return fmt.Errorf("host %q denied by rule %q", host, dh)
		}
	}
	if len(p.allowHosts) > 0 {
		matched := false
		for _, ah := range p.allowHosts {
			if matchHostPattern(ah, lh) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("host %q not in allow_hosts", host)
		}
	}
	return nil
}

// CheckIP evaluates a single resolved IP against deny_cidrs -> allow_cidrs -> built-in safety rules.
func (p *NetPolicy) CheckIP(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("nil IP")
	}
	// 1. Explicit deny_cidrs always wins.
	for _, n := range p.denyNets {
		if n.Contains(ip) {
			return fmt.Errorf("IP %s denied by deny_cidrs (%s)", ip, n)
		}
	}
	// 2. Explicit allow_cidrs punches a surgical hole (e.g. a single jumpbox or subnet).
	for _, n := range p.allowNets {
		if n.Contains(ip) {
			return nil
		}
	}
	// 3. Loopback is denied unless allow_loopback is set.
	if ip.IsLoopback() {
		if p.AllowLoopback {
			return nil
		}
		return fmt.Errorf("loopback IP %s denied by policy (use browser local loopback)", ip)
	}
	// 4. Link-local, cloud metadata, unspecified, multicast are ALWAYS blocked unless in allow_cidrs.
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() ||
		(p.zeroNet != nil && p.zeroNet.Contains(ip)) ||
		(p.ec2MetaNet != nil && p.ec2MetaNet.Contains(ip)) {
		return fmt.Errorf("link-local/metadata/special IP %s denied by policy", ip)
	}
	// 5. Private LAN (RFC1918, ULA, CGNAT) is denied unless allow_private is set.
	if ip.IsPrivate() || (p.cgnatNet != nil && p.cgnatNet.Contains(ip)) {
		if p.AllowPrivate {
			return nil
		}
		return fmt.Errorf("private LAN IP %s denied by policy (enable -allow-private or -allow-cidr)", ip)
	}
	return nil
}

// ResolveAndValidate resolves host ONCE, validates EVERY returned IP against the policy,
// and returns the chosen validated IP to dial directly (preventing DNS rebinding / TOCTOU).
func (p *NetPolicy) ResolveAndValidate(ctx context.Context, proto, host string, port int) (net.IP, error) {
	if err := p.checkHostAndPort(proto, host, port); err != nil {
		log.Printf("[net-policy] DENY proto=%s target=%s:%d reason=%v", proto, host, port, err)
		return nil, err
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := p.CheckIP(ip); err != nil {
			log.Printf("[net-policy] DENY proto=%s target=%s:%d reason=%v", proto, host, port, err)
			return nil, err
		}
		return ip, nil
	}
	lookup := net.DefaultResolver.LookupIPAddr
	if p.lookupIP != nil {
		lookup = p.lookupIP
	}
	ips, err := lookup(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("dns lookup failed for %s: %w", host, err)
	}
	var chosen net.IP
	for _, rec := range ips {
		if err := p.CheckIP(rec.IP); err != nil {
			log.Printf("[net-policy] DENY proto=%s target=%s:%d resolved=%s reason=%v", proto, host, port, rec.IP, err)
			return nil, err
		}
		if chosen == nil && rec.IP.To4() != nil {
			chosen = rec.IP
		}
	}
	if chosen == nil {
		chosen = ips[0].IP
	}
	return chosen, nil
}

func (p *NetPolicy) Summary() map[string]any {
	return map[string]any{
		"enableHttp":    p.EnableHTTP,
		"enableTcp":     p.EnableTCP,
		"enableUdp":     p.EnableUDP,
		"allowPrivate":  p.AllowPrivate,
		"allowLoopback": p.AllowLoopback,
		"allowCidrCnt":  len(p.allowNets),
		"denyCidrCnt":   len(p.denyNets),
		"allowHostCnt":  len(p.allowHosts),
		"denyHostCnt":   len(p.denyHosts),
		"allowPortCnt":  len(p.allowPorts),
		"denyPortCnt":   len(p.denyPorts),
	}
}

func parsePortCSV(s string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, err := strconv.Atoi(part)
		if err != nil || v <= 0 || v > 65535 {
			return nil, fmt.Errorf("invalid port %q", part)
		}
		out = append(out, v)
	}
	return out, nil
}
