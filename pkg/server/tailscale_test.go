package server

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func TestDERPMapValidationAndRender(t *testing.T) {
	dm := DERPMap{
		Regions: map[int]*DERPRegion{
			900: {
				RegionID:   900,
				RegionCode: "home-ip",
				RegionName: "Self-Hosted IP DERP",
				Nodes: []DERPNode{
					{
						Name:             "900a",
						IPv4:             "203.0.113.10",
						DERPPort:         33445,
						STUNPort:         3478,
						InsecureForTests: true,
						CertName:         "sha256-raw:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
					},
				},
			},
		},
	}
	if err := ValidateAndNormalizeDERPMap(&dm, "custom_only"); err != nil {
		t.Fatalf("unexpected validation err: %v", err)
	}
	if !dm.OmitDefaultRegions {
		t.Fatalf("expected OmitDefaultRegions=true for custom_only")
	}
	if dm.Regions[900].Nodes[0].HostName != "203.0.113.10" {
		t.Fatalf("expected HostName fallback to IPv4 for IP-DERP, got %q", dm.Regions[900].Nodes[0].HostName)
	}

	j := RenderDERPMapJSON(dm)
	if !strings.Contains(j, `"OmitDefaultRegions": true`) || !strings.Contains(j, `"DERPPort": 33445`) {
		t.Fatalf("unexpected derpMap JSON:\n%s", j)
	}
	y := RenderHeadscaleDERPYAML(dm)
	if !strings.Contains(y, `ipv4: "203.0.113.10"`) || !strings.Contains(y, `derpport: 33445`) || !strings.Contains(y, `insecurefortests: true`) {
		t.Fatalf("unexpected headscale YAML:\n%s", y)
	}

	bad := DERPMap{
		Regions: map[int]*DERPRegion{
			901: {RegionID: 901, Nodes: []DERPNode{{Name: "bad", IPv4: "not-an-ip"}}},
		},
	}
	if err := ValidateAndNormalizeDERPMap(&bad, "append"); err == nil {
		t.Fatalf("expected error for invalid IPv4")
	}
}

func TestProbeIPDERPAndSTUN(t *testing.T) {
	// Generate ephemeral self-signed cert (exact IP-DERP scenario)
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "ip-derp.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	certSum := sha256.Sum256(derBytes)
	certHex := hex.EncodeToString(certSum[:])

	tlsCert := tls.Certificate{Certificate: [][]byte{derBytes}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{tlsCert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				for {
					line, err := br.ReadString('\n')
					if err != nil || line == "\r\n" {
						break
					}
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: derp\r\nConnection: Upgrade\r\n\r\n")
			}(c)
		}
	}()

	// Mock RFC 5389 UDP STUN server
	udpLn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpLn.Close()
	go func() {
		buf := make([]byte, 512)
		for {
			n, raddr, err := udpLn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if n < 20 {
				continue
			}
			resp := make([]byte, 32)
			binary.BigEndian.PutUint16(resp[0:2], 0x0101)      // Binding Success Response
			binary.BigEndian.PutUint16(resp[2:4], 12)          // Attr length
			copy(resp[4:8], buf[4:8])                          // Cookie
			copy(resp[8:20], buf[8:20])                        // TxID
			binary.BigEndian.PutUint16(resp[20:22], 0x0020)    // XOR-MAPPED-ADDRESS
			binary.BigEndian.PutUint16(resp[22:24], 8)         // Len
			resp[24] = 0
			resp[25] = 0x01                                    // IPv4
			binary.BigEndian.PutUint16(resp[26:28], uint16(raddr.Port)^0x2112)
			ip4 := raddr.IP.To4()
			for i := 0; i < 4; i++ {
				resp[28+i] = ip4[i] ^ buf[4+i]
			}
			_, _ = udpLn.WriteToUDP(resp, raddr)
		}
	}()

	derpPort := ln.Addr().(*net.TCPAddr).Port
	stunPort := udpLn.LocalAddr().(*net.UDPAddr).Port

	// 1. Probe with sha256-raw CertName pinning (official Tailscale IP-DERP verification!)
	reg := DERPRegion{RegionID: 900, RegionCode: "local-ip"}
	node := DERPNode{
		Name:     "900a",
		RegionID: 900,
		HostName: "127.0.0.1",
		IPv4:     "127.0.0.1",
		DERPPort: derpPort,
		STUNPort: stunPort,
		CertName: "sha256-raw:" + certHex,
	}
	res := ProbeDERPNode(context.Background(), reg, node)
	if !res.DERPOK || !res.STUNOK || res.CertSHA256 != certHex || !strings.HasPrefix(res.STUNMapped, "127.0.0.1:") {
		t.Fatalf("expected IP-DERP + STUN probe success, got: %+v", res)
	}

	// 2. Probe with wrong sha256-raw pin MUST fail TLS verification
	nodeBadPin := node
	nodeBadPin.CertName = "sha256-raw:" + strings.Repeat("0", 64)
	resBad := ProbeDERPNode(context.Background(), reg, nodeBadPin)
	if resBad.DERPOK {
		t.Fatalf("expected mismatched sha256-raw cert pin to fail, got: %+v", resBad)
	}
}

func TestTailscaleShouldRoute(t *testing.T) {
	m := NewTailscaleManager()
	cfg := DefaultTailscaleConfig()
	cfg.RouteTailnet = true
	cfg.ExtraCIDRs = "192.168.50.0/24"
	if err := m.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	// Disconnected -> never route
	if m.ShouldRoute("100.64.1.2") {
		t.Fatalf("should not route while disconnected")
	}
	m.mu.Lock()
	m.state = "connected"
	m.activeSocks5 = "127.0.0.1:1055"
	m.dnsSuffix = "example.ts.net"
	m.mu.Unlock()

	if !m.ShouldRoute("100.100.100.100") || !m.ShouldRoute("box.example.ts.net") || !m.ShouldRoute("192.168.50.12") {
		t.Fatalf("expected Tailnet IP, MagicDNS, and ExtraCIDR to route via Tailscale")
	}
	if m.ShouldRoute("8.8.8.8") || m.ShouldRoute("example.com") {
		t.Fatalf("expected public internet traffic not to route when RouteAllTraffic=false")
	}
}

func TestParseSimpleDERPURLs(t *testing.T) {
	dm, err := ParseSimpleDERPURLs("https://derp.example.com:6443, 203.0.113.10:33445?stun=3479", true)
	if err != nil {
		t.Fatalf("ParseSimpleDERPURLs failed: %v", err)
	}
	if !dm.OmitDefaultRegions || len(dm.Regions) != 2 {
		t.Fatalf("unexpected derpMap: %+v", dm)
	}
	n1 := dm.Regions[901].Nodes[0]
	if n1.HostName != "derp.example.com" || n1.DERPPort != 6443 || n1.STUNPort != 3478 || n1.InsecureForTests {
		t.Fatalf("unexpected domain DERP node: %+v", n1)
	}
	n2 := dm.Regions[902].Nodes[0]
	if n2.HostName != "203.0.113.10" || n2.IPv4 != "203.0.113.10" || n2.DERPPort != 33445 || n2.STUNPort != 3479 || !n2.InsecureForTests {
		t.Fatalf("unexpected IP-DERP node: %+v", n2)
	}
}
