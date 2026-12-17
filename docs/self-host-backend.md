# Self-Hosting the WasmAny Backend (`wasmany-server`) / 自建 WasmAny 后端指南

WasmAny's public demo at **`https://wasmany.felix021.com`** runs **100% client-side in WebAssembly** — your `.ipa` and `.apk` files never leave your browser.

Because static hosting (like GitHub Pages) has no server-side proxy, browsers restrict guest apps from making non-CORS HTTP requests or opening raw TCP/UDP sockets. By running your own lightweight **`wasmany-server`** backend and entering its URL in the Studio UI, you unlock **full HTTP(S), TCP, and UDP networking** while keeping complete control over your traffic and security policy.

---

## What Works Offline vs. With a Self-Hosted Backend / 离线模式 vs 自建后端对比

| Capability / 能力 | Pure Browser Demo (No Backend / 无后端) | With Self-Hosted `wasmany-server` (自建后端) |
| :--- | :---: | :---: |
| Upload & run local `.ipa` / `.apk` (iOS & Android) | ✅ 100% local | ✅ 100% local |
| C++ ARM64 DBT JIT + Multi-DEX Dalvik + SQLite + VFS | ✅ | ✅ |
| 60 FPS WebGL2 / Metal / GLES3 / Canvas2D / Web Audio | ✅ | ✅ |
| In-browser loopback (`127.0.0.1` / `localhost` via `BroadcastChannel`) | ✅ | ✅ |
| CORS-enabled HTTPS APIs | ✅ Direct `fetch()` | ✅ |
| Arbitrary HTTP(S) requests (bypassing browser CORS) | ❌ | ✅ `/api/fetch` |
| Raw TCP & UDP sockets (SSH, game servers, custom protocols) | ❌ | ✅ `/api/net` (WebSocket relay) |
| Custom `NetPolicy` allow/deny rules & OAuth2/OIDC whitelist | ❌ | ✅ |

---

## Option 1: Run Locally with Go (Fastest — ~30 seconds) / 方式一：本地 Go 一键启动

Requires **Go 1.24+** (standard library only, zero third-party Go modules):

```bash
git clone https://github.com/felix021/wasmany.git
cd wasmany

# Build the standalone backend binary
go build -ldflags="-s -w" -o bin/wasmany-server ./cmd/wasmany-server

# Start on localhost:8080 (CORS enabled by default for https://wasmany.felix021.com)
./bin/wasmany-server -addr 127.0.0.1:8080
```

> **Tip**: Modern Chromium/Firefox/Safari treat `http://127.0.0.1:8080` as a secure context, so you can connect `https://wasmany.felix021.com/studio/` directly to your local `http://127.0.0.1:8080` without setting up TLS!
>
> If you also want to serve the full Studio UI locally from the same process, run `make all` first and open `http://127.0.0.1:8080`.

---

## Option 2: Deploy on a Remote Server with HTTPS (Caddy / Nginx) / 方式二：远程服务器 + HTTPS 部署

When connecting from `https://wasmany.felix021.com` to a remote server, browsers require **HTTPS** (and `wss://` for WebSockets).

### 1. Start `wasmany-server` on your server

```bash
./bin/wasmany-server \
  -addr 127.0.0.1:8080 \
  -net-policy ./docs/net-policy.example.json
```

If you need apps to reach your private LAN (e.g., SSH to home servers), pass `-allow-private` or allow specific CIDRs via `-allow-cidr 192.168.1.0/24` (and **always** enable `-auth-config` if the server is exposed to the internet!).

### 2. Put Caddy in front for automatic HTTPS + WebSocket support

```caddyfile
relay.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Or Nginx:

```nginx
server {
    listen 443 ssl http2;
    server_name relay.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_read_timeout 3600s;
    }
}
```

### 3. Optional: Run via Docker

```bash
docker run -d --name wasmany-server --network host \
  -v $(pwd):/src -w /src golang:1.24-alpine \
  go run ./cmd/wasmany-server -addr :8080
```

---

## Connecting Your Backend to `https://wasmany.felix021.com` / 在网页端接入自建后端

1. Open **[https://wasmany.felix021.com/studio/](https://wasmany.felix021.com/studio/)**.
2. Click the **Backend / 后端** pill in the top toolbar.
3. Enter your backend origin (for example `http://127.0.0.1:8080` or `https://relay.example.com`) and click **Test & Save (测试并保存)**.
   - WasmAny probes `<backend>/healthz` and `<backend>/api/net-policy`, displays the active HTTP/TCP/UDP relay status, and saves the URL in your browser's `localStorage`.
   - You can also pass the backend URL directly via query string:
     `https://wasmany.felix021.com/?backend=https://relay.example.com`
4. Upload or restart your `.ipa` / `.apk` — all guest HTTP (`/api/fetch`) and TCP/UDP (`/api/net`) traffic now relays through your own backend.

---

## Security Recommendations / 安全建议

1. **Default-Deny `NetPolicy`**: Out of the box, `wasmany-server` blocks loopback (`127.0.0.0/8`, `::1`), cloud metadata (`169.254.0.0/16`), and private RFC 1918 LANs on both HTTP and TCP/UDP relays, with DNS-rebinding protection. Customize rules via `-net-policy` (see [`docs/net-policy.example.json`](net-policy.example.json)) or CLI flags (`-allow-cidr`, `-deny-port`, `-disable-udp`).
2. **Require OAuth2 / OIDC Auth on Public Servers**: Never expose an unauthenticated relay with `-allow-private` to the public internet. Pass `-auth-config ./docs/auth-config.example.json` to require GitHub / Google / OIDC login and whitelist only your own account(s). The Studio UI automatically detects auth-enabled backends and shows a **Sign In** button.
3. **Verify Active Policy Anytime**: Visit `https://relay.example.com/api/net-policy` to inspect the live relay policy JSON.

---

## Native Tailscale & Self-Hosted DERP / IP-DERP Integration

WasmAny OS includes a native desktop **Tailscale** app backed by `/api/tailscale/*` on `wasmany-server`:

- **Two Tunnel Modes**:
  1. **Managed Isolated Userspace `tailscaled`** (`--tun=userspace-networking`, zero root/TUN privileges required — works inside standard containers if `tailscale`/`tailscaled` binaries are installed).
  2. **External SOCKS5 Proxy** (reuse an existing host `tailscaled --socks5-server=127.0.0.1:1055`).
- **Control Plane**: Works with both official Tailscale and self-hosted **Headscale** (`ControlURL`), Pre-Auth Key (`tskey-auth-...`) or interactive browser login URL, Exit Nodes, subnet routes (`--accept-routes`), and transparent routing for `100.64.0.0/10`, `*.ts.net`, and custom CIDRs.
- **Self-Hosted DERP & IP-DERP**:
  - Full visual editor for `OmitDefaultRegions`, `RegionID` (900–999), `RegionCode`, `RegionName`, `HostName`, `IPv4`, `IPv6`, `DERPPort`, `STUNPort`, `STUNOnly`, `InsecureForTests`, `CertName` (including `sha256-raw:<64-hex>` cert pinning for IP-DERP), and `CanPort80`.
  - Built-in live **DERP / STUN Prober** (`POST /api/tailscale/probe-derp`) verifies real TLS + HTTP `Upgrade: derp` (`101 Switching Protocols`) and RFC 5389 UDP STUN connectivity, and extracts the server certificate SHA-256 for one-click `CertName` pinning.
  - Exports ready-to-paste Tailscale ACL `derpMap` JSON and Headscale `derp.yaml`.

---

## Admin Control Panel / 独立管理控制面板

`wasmany-server` includes an optional dedicated HTTP(S) admin control panel for inspecting server status, auditing relay decisions, managing Tailscale, and hot-reloading `NetPolicy` rules without restarting the server:

```bash
# 1. Local loopback mode (default 127.0.0.1:8089, HTTP)
./wasmany-server -addr :8080 -admin

# 2. Local loopback with HTTP Basic Auth and self-signed HTTPS
./wasmany-server -addr :8080 -admin -admin-self-signed -admin-user admin -admin-pass "change-me"

# 3. Remote / LAN bind (HTTPS + Basic Auth are mandatory automatically;
#    uses your cert/key if provided, or auto-generates a self-signed ECDSA cert)
./wasmany-server -addr :8080 \
  -admin-addr 0.0.0.0:8443 \
  -admin-tls-cert /path/to/fullchain.pem \
  -admin-tls-key /path/to/privkey.pem \
  -admin-pass "strong-secret"
```

| Flag | Default | Description |
| :--- | :--- | :--- |
| `-admin` | `false` | Enable the dedicated admin control panel server |
| `-admin-addr` | `127.0.0.1:8089` | Bind address (passing any `-admin-*` flag enables the panel) |
| `-admin-tls-cert` / `-admin-tls-key` | *(empty)* | PEM certificate & private key for HTTPS |
| `-admin-self-signed` | `false` | Force HTTPS using an auto-generated ECDSA P-256 self-signed cert |
| `-admin-user` | `admin` | HTTP Basic Auth username |
| `-admin-pass` | `""` (`WASMANY_ADMIN_PASS`) | HTTP Basic Auth password (auto-generated on non-loopback bind if omitted) |

> **Security guardrails**: Whenever `-admin-addr` is not loopback (`127.0.0.1`, `::1`, or `localhost`), `wasmany-server` **enforces HTTPS** (auto-generating a self-signed certificate and logging its SHA-256 fingerprint if no cert/key is supplied) and **enforces HTTP Basic Auth** (auto-generating a random temporary password printed once to logs if `-admin-pass` / `WASMANY_ADMIN_PASS` is unset).


