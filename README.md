<p align="center">
  <img src="web/logo.png" alt="WasmAny Logo" width="128" height="128" />
</p>

<h1 align="center">WasmAny</h1>

<p align="center">
  <a href="README.md">English</a> |
  <a href="README.zh-CN.md">简体中文</a> |
  <a href="https://wasmany.felix021.com">Live Demo (<code>wasmany.felix021.com</code>)</a> |
  <a href="docs/self-host-backend.md">Self-Host Backend Guide</a>
</p>

**WasmAny** is a lightweight, clean-room WebAssembly runtime that runs **both iOS (`.ipa`) and Android (`.apk`) apps natively inside a web browser** — side by side on the same page, with zero VM images, zero server-side emulators, and zero cloud streaming.

- **Single ~4.0 MB gzipped Wasm binary + ~33 KB C++ ARM64 DBT core** covering both platforms:
  - **iOS**: ARM64 Mach-O + Objective-C runtime + UIKit / WebKit / AVFoundation + **Metal (`MTKView` + MSL→GLSL ES 3.00) / OpenGL ES / `CADisplayLink` / CoreGraphics**.
  - **Android**: Multi-DEX Dalvik VM + **64-bit ARM64 ELF `.so` / JNI / `ANativeActivity` / `libEGL` / `libGLESv2`/`v3` / `libOpenSLES` / multi-threaded `pthread` / `futex` / `epoll` / `ALooper`** + Java `GLSurfaceView`/`GLES20`/`Canvas` + AppCompat + full-bleed interactive WebView IPC.
- **Hardware-accelerated 3D/2D graphics & audio**: zero-copy binary GPU command streams drive **WebGL2 (`OffscreenCanvas` in Web Worker)**, **2D Canvas**, and **Web Audio API** at 60 FPS with VSync pacing, NEON float SIMD JIT acceleration, and multi-touch/pointer forwarding — alongside GPU `<video>` playback and interactive same-origin WebViews.
- **Real TCP + UDP networking, browser-local loopback & configurable security policy**:
  - Guest loopback traffic (`127.0.0.0/8`, `::1`, `localhost`) **never** leaves the browser — it routes directly in-memory or across running WasmAny app Workers via `BroadcastChannel("wasmany-loopback-v1")`.
  - External HTTP(S) (`/api/fetch`) and raw TCP/UDP (`/api/net?proto=tcp|udp`) are relayed by the zero-dependency Go backend (`cmd/wasmany-server`) behind a unified, DNS-rebinding-resistant `NetPolicy` (default-deny on loopback, cloud metadata, and private LAN; configurable per CIDR, host, port, and HTTP method).

---

## Architecture

```
Browser Main Thread (60 fps UI + GPU <video> + Same-Origin Interactive WebView <iframe>)
  │
  ├── Instance #1 (iOS .ipa)     ──► Dedicated Web Worker
  │                                    └── wasmany.wasm (ARM64 + Mach-O + ObjC + UIKit + WebKit + AVFoundation)
  │                                        + sql.js SQLite + In-Memory VFS
  │
  └── Instance #2 (Android .apk) ──► Dedicated Web Worker
                                       └── wasmany.wasm (Multi-DEX Dalvik + ARM64 ELF/JNI + bionic/pthread/epoll + WebView IPC)
                                           + sql.js SQLite + In-Memory VFS
        ▲                                      ▲
        └── BroadcastChannel("wasmany-loopback-v1") ──┘   (127.0.0.0/8, ::1, localhost stay strictly in-browser)
  │
  ▼
wasmany-server (Zero-dep Go HTTP / WebSocket Server)
  ├── Static frontend & transparent .wasm.gz serving
  ├── Unified NetPolicy engine (-net-policy policy.json / CLI flags / GET /api/net-policy)
  ├── Optional OAuth2 / OIDC Auth & Relay Whitelist (-auth-config auth.json, /api/auth/*)
  ├── /api/fetch?url=...              (Policy + Bearer-enforced HTTP(S) CORS relay)
  ├── /api/net?proto=tcp|udp&...      (Policy + Bearer-enforced TCP stream & UDP WebSocket relay)
  ├── /api/paste & /p/:id             (Optional in-memory short links)
  └── /api/catalog                    (Optional JSON catalog for preloaded apps)
```

---

## Quick Start

### Prerequisites

- **Go 1.24+** (standard library only — zero third-party Go modules)

### Build & Run

```bash
git clone https://github.com/felix021/wasmany.git
cd wasmany

# Build unified Wasm runtime (~3.9 MB gzipped), Go server, and native CLI
make all

# Start local studio on http://localhost:8080
./bin/wasmany-server -addr :8080 -web ./web
```

Open `http://localhost:8080`, then drag and drop any `.ipa` or `.apk` file onto the page (or drop multiple files to launch them side by side).

### Native CLI Smoke Test

Run an `.ipa` or `.apk` headlessly in your terminal without a browser:

```bash
./bin/wasmany-cli -app /path/to/MyApp.ipa -ui
./bin/wasmany-cli -app /path/to/MyApp.apk -ui
```

### Standalone Mobile Apps (Android `.apk` & iOS `.ipa`)

WasmAny also ships self-contained native mobile shells that embed the Go local server (`pkg/server`) and unified `wasmany.wasm.gz` engine — so an **Android phone can directly run `.ipa` & `.apk`**, and an **iPhone/iPad can directly run `.apk` & `.ipa`** completely offline (no external server required):

```bash
# Build signed Android APK (arm64-v8a + x86_64) -> dist/wasmany-android.apk
make build-android

# Build unsigned/resignable iOS IPA (ARM64 Mach-O; works on Linux via xtool or on macOS) -> dist/wasmany-ios.ipa
make build-ios
```

- **Android (`mobile/android/`)**: launches the bundled native Go local server (`libwasmany_server.so`) serving `assets/web/` directly from `base.apk` (zero extraction) into a full-screen `WebView` with multi-file `.ipa`/`.apk` picking and Android `ACTION_VIEW` / `ACTION_SEND` support.
- **iOS (`mobile/ios/`)**: statically links Go `libwasmany_ios.a` (`c-archive`) into an ARM64 UIKit + `WKWebView` binary (`NSAllowsLocalNetworking`) with iOS Files picking and "Open in WasmAny" document types for `.apk` and `.ipa`. Sign & install via `xtool install`, AltStore, SideStore, TrollStore, or `rcodesign`.

### Network Security Policy (`NetPolicy`)

By default, `wasmany-server` blocks **loopback** (`127.0.0.0/8`, `::1`, `localhost`), **cloud metadata / link-local** (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::/32`, `metadata.google.internal`), and **private LAN** (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`) on both `/api/fetch` and `/api/net`.

Customize rules on demand via JSON ([`docs/net-policy.example.json`](docs/net-policy.example.json)) or CLI flags:

```bash
./bin/wasmany-server \
  -addr :8080 \
  -web ./web \
  -net-policy ./docs/net-policy.example.json \
  -allow-cidr 10.20.0.10/32 \
  -deny-port 25,3306,6379
```

Key flags:
- `-net-policy <file>`: load a JSON security policy file (`enable_http`, `enable_tcp`, `enable_udp`, `allow_private`, `allow_loopback`, `allow_cidrs`, `deny_cidrs`, `allow_hosts`, `deny_hosts`, `allow_ports`, `deny_ports`, `http_allow_methods`).
- `-allow-private` / `-allow-loopback`: explicitly permit RFC 1918 LAN or server loopback targets (both `false` by default; note that guest loopback already routes inside the browser via `BroadcastChannel`).
- `-allow-cidr`, `-deny-cidr`, `-allow-host`, `-deny-host`, `-allow-port`, `-deny-port`: comma-separated fine-grained overrides.
- `-disable-http`, `-disable-tcp`, `-disable-udp`: disable individual proxy protocols.
- Inspect the active policy summary anytime at `GET /api/net-policy`.

### Optional OAuth2 / OIDC Authentication & Relay Whitelist

For multi-user or internet-facing deployments, enable optional OAuth2 / OIDC login and backend whitelist enforcement via `-auth-config`:

```bash
./bin/wasmany-server \
  -addr :8080 \
  -web ./web \
  -auth-config ./docs/auth-config.example.json
```

Supported providers (pure Go stdlib, zero external modules):
- **Standard OIDC (`oidc`)**: automatic `/.well-known/openid-configuration` discovery + PKCE (`S256`) + `id_token` / `userinfo` (works with Casdoor, Keycloak, Auth0, Okta, Microsoft Entra ID, GitLab, etc.).
- **Built-in presets**: **Google** (`google`), **GitHub** (`github`), **Feishu / Lark** (`feishu` / `lark`), **DingTalk v2** (`dingtalk`), and custom **`oauth2`**.

How it works:
1. After OAuth authorization succeeds, `wasmany-server` issues a stateless HMAC-SHA256 signed **Bearer token** to the browser frontend and broadcasts it to all running app Web Workers (`Authorization: Bearer <token>` for `/api/fetch`, `Sec-WebSocket-Protocol: wasmany-v1, bearer.<token>` for `/api/net` so tokens never leak into URLs).
2. Every backend relay request (`/api/fetch`, `/api/proxy-fetch`, `/api/net`) validates the Bearer token (`401` if missing/invalid) and checks the user against `relay_whitelist` (`emails` with `*@domain` wildcards, `subjects` including `provider:id`/`union_id`, `usernames`, `providers`, or explicit `allow_all_authenticated: true`) — returning `403` when not whitelisted (fail-closed by default).
3. When `-auth-config` is omitted (or `enabled: false`), authentication is completely disabled and the UI shows no login chrome.

### External Catalog & Mounts

Preload apps from an external JSON file without baking private URLs into the repository:

```bash
./bin/wasmany-server \
  -addr :8080 \
  -web ./web \
  -catalog /path/to/catalog.json \
  -mount /apps=/path/to/packages
```

Example `catalog.json`:

```json
{
  "autoLaunch": "dual",
  "apps": [
    {
      "name": "Demo iOS",
      "label": "iOS App",
      "platform": "ios",
      "url": "/apps/demo.ipa"
    },
    {
      "name": "Demo Android",
      "label": "Android App",
      "platform": "android",
      "url": "/apps/demo.apk"
    }
  ],
  "rewrites": []
}
```

---

## Documentation

- [Architecture Overview & Network Security](docs/architecture.md)
- [iOS ARM64 Runtime Internals](docs/ios-runtime.md)
- [Android Multi-DEX / Dalvik & ARM64 ELF/JNI Runtime Internals](docs/android-runtime.md)
- [Web Worker RPC & UI Snapshot Protocol](docs/worker-protocol.md)
- [Example Network Policy Config](docs/net-policy.example.json)
- [Example OAuth2 / OIDC & Whitelist Config](docs/auth-config.example.json)
- [Roadmap & Milestones](docs/roadmap.md)

---

## License

[MIT](LICENSE)
