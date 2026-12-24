package main

import (
	"flag"
	"log"
	"strings"

	"github.com/felix021/wasmany/pkg/server"
)

type mountList []string

func (m *mountList) String() string { return strings.Join(*m, ",") }
func (m *mountList) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	webDir := flag.String("web", "./web", "Directory containing WasmAny web frontend assets")
	catalogPath := flag.String("catalog", "", "Optional JSON catalog file defining preloaded apps")
	authConfigPath := flag.String("auth-config", "", "Optional JSON OAuth2/OIDC & relay whitelist config file (see docs/auth-config.example.json)")
	playVaultPath := flag.String("play-accounts", "", "Optional encrypted vault path for multi-account Google Play sessions")
	netPolicyPath := flag.String("net-policy", "", "Optional JSON network security policy file (see docs/net-policy.example.json)")
	allowPrivate := flag.Bool("allow-private", false, "Allow HTTP/TCP/UDP relay to reach RFC1918 private LAN (still blocks loopback & cloud metadata)")
	allowLoopback := flag.Bool("allow-loopback", false, "Allow HTTP/TCP/UDP relay to reach server loopback (NOT recommended; browser handles loopback locally)")
	disableHTTP := flag.Bool("disable-http", false, "Disable /api/fetch HTTP relay")
	disableTCP := flag.Bool("disable-tcp", false, "Disable /api/net?proto=tcp relay")
	disableUDP := flag.Bool("disable-udp", false, "Disable /api/net?proto=udp relay")
	allowPortsCSV := flag.String("allow-port", "", "Comma-separated allowed destination ports (empty = all non-denied ports)")
	denyPortsCSV := flag.String("deny-port", "", "Comma-separated denied destination ports")
	maxProxyMB := flag.Int64("max-proxy-mb", 512, "Maximum response size (MB) for /api/fetch relay")
	mockServerURL := flag.String("mock-server", "", "Optional catch-all mock HTTP server base URL for /api/fetch relay (sends X-WasmAny-Target-URL)")
	adminEnabled := flag.Bool("admin", false, "Enable dedicated HTTP(S) admin control panel server (default 127.0.0.1:8089)")
	adminAddr := flag.String("admin-addr", "127.0.0.1:8089", "Admin control panel listen address (non-loopback enforces HTTPS + Basic Auth)")
	adminTLSCert := flag.String("admin-tls-cert", "", "Optional TLS certificate PEM file for admin control panel")
	adminTLSKey := flag.String("admin-tls-key", "", "Optional TLS private key PEM file for admin control panel")
	adminSelfSigned := flag.Bool("admin-self-signed", false, "Enable HTTPS with an auto-generated self-signed TLS certificate on the admin panel")
	adminUser := flag.String("admin-user", "admin", "HTTP Basic Auth username for the admin control panel")
	adminPass := flag.String("admin-pass", "", "HTTP Basic Auth password for the admin control panel (or WASMANY_ADMIN_PASS env)")
	var mounts, allowCIDRs, denyCIDRs, allowHosts, denyHosts mountList
	flag.Var(&mounts, "mount", "Extra static directory mount in /prefix=/path/on/disk form (repeatable)")
	flag.Var(&allowCIDRs, "allow-cidr", "Explicitly allow IP/CIDR for relay (repeatable, e.g. 10.20.0.5/32)")
	flag.Var(&denyCIDRs, "deny-cidr", "Explicitly deny IP/CIDR for relay (repeatable, overrides allow-private)")
	flag.Var(&allowHosts, "allow-host", "Allowed destination hostname pattern (repeatable, e.g. *.example.com)")
	flag.Var(&denyHosts, "deny-host", "Denied destination hostname pattern (repeatable, e.g. *.internal)")
	flag.Parse()

	polCfg := server.DefaultNetPolicyConfig()
	if *netPolicyPath != "" {
		if err := server.LoadNetPolicyFile(*netPolicyPath, &polCfg); err != nil {
			log.Fatalf("load -net-policy %s: %v", *netPolicyPath, err)
		}
	}
	if *allowPrivate {
		polCfg.AllowPrivate = true
	}
	if *allowLoopback {
		polCfg.AllowLoopback = true
	}
	if *disableHTTP {
		f := false
		polCfg.EnableHTTP = &f
	}
	if *disableTCP {
		f := false
		polCfg.EnableTCP = &f
	}
	if *disableUDP {
		f := false
		polCfg.EnableUDP = &f
	}
	polCfg.AllowCIDRs = append(polCfg.AllowCIDRs, allowCIDRs...)
	polCfg.DenyCIDRs = append(polCfg.DenyCIDRs, denyCIDRs...)
	polCfg.AllowHosts = append(polCfg.AllowHosts, allowHosts...)
	polCfg.DenyHosts = append(polCfg.DenyHosts, denyHosts...)
	if *allowPortsCSV != "" {
		ps, err := server.ParsePortCSV(*allowPortsCSV)
		if err != nil {
			log.Fatalf("-allow-port: %v", err)
		}
		polCfg.AllowPorts = append(polCfg.AllowPorts, ps...)
	}
	if *denyPortsCSV != "" {
		ps, err := server.ParsePortCSV(*denyPortsCSV)
		if err != nil {
			log.Fatalf("-deny-port: %v", err)
		}
		polCfg.DenyPorts = append(polCfg.DenyPorts, ps...)
	}
	netPolicy, err := server.CompileNetPolicy(polCfg)
	if err != nil {
		log.Fatalf("invalid network policy: %v", err)
	}

	var authCfg server.AuthConfig
	if *authConfigPath != "" {
		authCfg, err = server.LoadAuthConfigFile(*authConfigPath)
		if err != nil {
			log.Fatalf("load -auth-config %s: %v", *authConfigPath, err)
		}
	}
	authMgr, err := server.NewAuthManager(authCfg)
	if err != nil {
		log.Fatalf("invalid auth config: %v", err)
	}

	mountMap := make(map[string]string)
	for _, m := range mounts {
		parts := strings.SplitN(m, "=", 2)
		if len(parts) == 2 && strings.HasPrefix(parts[0], "/") && parts[1] != "" {
			prefix := strings.TrimRight(parts[0], "/")
			mountMap[prefix] = parts[1]
		}
	}

	adminOn := *adminEnabled
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "admin-addr" || f.Name == "admin-tls-cert" || f.Name == "admin-tls-key" || f.Name == "admin-self-signed" || f.Name == "admin-pass" {
			adminOn = true
		}
	})

	if err := server.ListenAndServe(server.Options{
		Addr:        *addr,
		WebDir:      *webDir,
		CatalogPath: *catalogPath,
		MaxProxyMB:  *maxProxyMB,
		Mounts:      mountMap,
		Policy:      netPolicy,
		PolicyPath:  *netPolicyPath,
		Auth:        authMgr,
		PlayVault:     *playVaultPath,
		MockServerURL: *mockServerURL,
		Admin: server.AdminOptions{
			Enabled:       adminOn,
			Addr:          *adminAddr,
			TLSCertFile:   *adminTLSCert,
			TLSKeyFile:    *adminTLSKey,
			SelfSignedTLS: *adminSelfSigned,
			Username:      *adminUser,
			Password:      *adminPass,
		},
	}); err != nil {
		log.Fatal(err)
	}
}
