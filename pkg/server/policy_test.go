package server

import (
	"net"
	"testing"
)

func TestNetPolicyDefaults(t *testing.T) {
	p, err := compileNetPolicy(defaultNetPolicyConfig())
	if err != nil {
		t.Fatalf("compile default policy: %v", err)
	}
	// Public IPs allowed
	for _, ip := range []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"} {
		if err := p.CheckIP(net.ParseIP(ip)); err != nil {
			t.Errorf("expected public IP %s allowed, got %v", ip, err)
		}
	}
	// Loopback, private LAN, CGNAT, cloud metadata denied by default
	for _, ip := range []string{
		"127.0.0.1", "::1",
		"10.0.0.1", "172.16.0.1", "192.168.1.1", "100.64.0.1",
		"169.254.169.254", "fe80::1", "fd00:ec2::254", "0.0.0.0",
	} {
		if err := p.CheckIP(net.ParseIP(ip)); err == nil {
			t.Errorf("expected restricted IP %s denied by default", ip)
		}
	}
	if err := p.checkHostAndPort("tcp", "localhost", 22); err == nil {
		t.Errorf("expected localhost denied by default")
	}
	if err := p.checkHostAndPort("http", "metadata.google.internal", 80); err == nil {
		t.Errorf("expected cloud metadata host denied by default")
	}
}

func TestNetPolicyAllowPrivateStillBlocksLoopbackAndMetadata(t *testing.T) {
	cfg := defaultNetPolicyConfig()
	cfg.AllowPrivate = true
	cfg.DenyCIDRs = []string{"10.99.0.0/16"}
	p, err := compileNetPolicy(cfg)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := p.CheckIP(net.ParseIP("192.168.1.50")); err != nil {
		t.Errorf("expected private LAN allowed when AllowPrivate=true: %v", err)
	}
	if err := p.CheckIP(net.ParseIP("10.99.1.2")); err == nil {
		t.Errorf("expected deny_cidrs to override AllowPrivate")
	}
	if err := p.CheckIP(net.ParseIP("127.0.0.1")); err == nil {
		t.Errorf("expected loopback STILL denied when AllowPrivate=true")
	}
	if err := p.CheckIP(net.ParseIP("169.254.169.254")); err == nil {
		t.Errorf("expected cloud metadata STILL denied when AllowPrivate=true")
	}
}

func TestNetPolicySurgicalAllowCIDRAndPortsAndHosts(t *testing.T) {
	cfg := defaultNetPolicyConfig()
	cfg.AllowCIDRs = []string{"10.20.30.40/32"}
	cfg.AllowPorts = []int{22, 443}
	cfg.DenyHosts = []string{"*.secret.internal"}
	p, err := compileNetPolicy(cfg)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := p.CheckIP(net.ParseIP("10.20.30.40")); err != nil {
		t.Errorf("expected surgical allow_cidr allowed: %v", err)
	}
	if err := p.CheckIP(net.ParseIP("10.20.30.41")); err == nil {
		t.Errorf("expected sibling private IP still denied")
	}
	if err := p.checkHostAndPort("tcp", "example.com", 22); err != nil {
		t.Errorf("expected port 22 allowed: %v", err)
	}
	if err := p.checkHostAndPort("tcp", "example.com", 80); err == nil {
		t.Errorf("expected port 80 denied by allow_ports")
	}
	if err := p.checkHostAndPort("http", "db.secret.internal", 443); err == nil {
		t.Errorf("expected wildcard deny_hosts match denied")
	}
}
