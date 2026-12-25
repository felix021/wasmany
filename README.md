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

**WasmAny v0.6.3** is a lightweight, clean-room WebAssembly runtime that runs **iOS (`.ipa`), Android (`.apk` / `.aab`), POSIX Linux x86 / x86_64 ELF, Win32 / Win64 DirectX 9–12 executables, and HarmonyOS NEXT (`.hap` / `.hpa`) apps natively inside a web browser** — side by side on the same page, with zero VM images for app execution, zero server-side emulators, and zero cloud streaming.

**New in v0.6.3**  Restores Dalvik `runTier2Hot` leaf-function hot-loop throughput (-43% latency vs v0.6.2 while preserving per-object GC); isolates all guest WebView `<iframe>` instances in opaque origins (`sandbox` without `allow-same-origin`) over a `MessageChannel` asset/IPC bridge to protect host storage; enforces `ROEnd` read-only memory write protection (`WritableSlice`) across HarmonyOS native shims; fixes Android `Configuration.equals/diff`, `Bundle` explicit `null` defaults, `CharBuffer` `readOnly`, `Parcel.unmarshall`, `deleteDatabase` pool eviction, and ELF/JNI `dl_iterate_phdr`/`mremap`/circular `DT_NEEDED`/`pthread_join` leaks & deadlocks; fixes iOS `_dispatch_semaphore_wait` permit handoff, `dup`/`dup2`/`close` refcounting, `munmap` reclamation, `LargeBase` ObjC root scanning, and live `AuthToken` updates; adds HarmonyOS `bindXComponent` rollback, Linux `freeaddrinfo`/DNS bounds, SQLite WAL patch self-checks, and automated CI & tag-driven Pages releases.

- **Compact gzipped Wasm runtimes (~4.3 MB iOS / ~5.8 MB Android / ~7.9 MB unified) + ~72 KB C++ ARM64 DBT core**:
  - **iOS**: ARM64 Mach-O + Objective-C runtime + UIKit / WebKit / AVFoundation + **Metal (`MTKView` + MSL→GLSL ES 3.00) / OpenGL ES / `CADisplayLink` / CoreGraphics**.
  - **Android**: Multi-DEX Dalvik VM + **64-bit ARM64 ELF `.so` / JNI / `ANativeActivity` / `libEGL` / `libGLESv2`/`v3` / `libOpenSLES` / multi-threaded `pthread` / `futex` / `epoll` / `ALooper`** + Java `GLSurfaceView`/`GLES20`/`Canvas` + AppCompat + full-bleed interactive WebView IPC.
- **Hardware-accelerated 3D/2D graphics & audio**: zero-copy binary GPU command streams drive **WebGL2 (`OffscreenCanvas` in Web Worker)**, **2D Canvas**, and **Web Audio API** at 60 FPS with VSync pacing, NEON float SIMD JIT acceleration, and multi-touch/pointer forwarding — alongside GPU `<video>` playback and interactive opaque-origin sandboxed WebViews.
- **Real TCP + UDP networking, browser-local loopback & configurable security policy**:
  - Guest loopback traffic (`127.0.0.0/8`, `::1`, `localhost`) **never** leaves the browser — it routes directly in-memory or across running WasmAny app Workers via `BroadcastChannel("wasmany-loopback-v1")`.
  - External HTTP(S) (`/api/fetch`) and raw TCP/UDP (`/api/net?proto=tcp|udp`) are relayed by the zero-dependency Go backend (`cmd/wasmany-server`) behind a unified, DNS-rebinding-resistant `NetPolicy` (default-deny on loopback, cloud metadata, and private LAN; configurable per CIDR, host, port, and HTTP method).
- **WasmAny OS desktop & multi-platform runtimes (v0.6.3)**:
  - Browser desktop workspace with multi-window manager, dock / launchpad, Control Center, built-in **Wabo** agent, persistent IndexedDB filesystem, shared folders, SMB / NFS mounts, and a truecolor WebAssembly Unix terminal (BusyBox / Bash / Zsh).
  - Multi-account Google Play with an encrypted vault and direct `.aab` / `.apks` / `.xapk` install (zero-dependency `resources.pb` → AXML / ARSC conversion); clean-room x86 / x86_64 Linux binary runtime; Win32 / Win64 PE loader with DirectX 9 / DXGI / 11 / 12 software rasterizer; HarmonyOS NEXT HAP / HPA runtime (JSON5 `module.json5`, `restool` `resources.index`, Panda `.abc` bytecode, ArkUI renderer, WebApp fast path).
- **Performance & VM** use independent Java object allocations, compact primitive and reference fields, and a Tier-2 Dalvik hot-loop engine. See the [VM design history](docs/perf-vm-object-design.md).

---

## Architecture

```
Browser Main Thread (60 fps UI + GPU <video> + Opaque-Origin Sandboxed WebView <iframe>)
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

### WasmAny OS & Multi-Platform Runtimes (v0.6.3)

WasmAny OS (`web/index.html` + `web/runtime/*.js`) turns the studio into a browser desktop:

- **Desktop shell**: multi-window manager, dock, launchpad, Control Center, clock, wallpaper, device manager, built-in browser, and persistent OS filesystem (`os-fs.js`).
- **Wabo agent**: zero-dependency built-in assistant (`os-agent.js`) that can inspect running apps / UI snapshots / exceptions, run terminal commands, edit files, and automate windows.
- **Terminal**: BusyBox / Bash / Zsh compiled to WebAssembly with pipes, redirections, `flock`, shared mounts, and SMB / NFS.
- **Additional runtimes** — drag any of `.ipa`, `.apk`, `.aab`, `.apks`, `.xapk`, `.apkm`, `.hap`, `.hpa`, `.exe`, `.elf`, `.bin` into the workspace:
  - **Linux x86 / x86_64** (`pkg/cpu/x86`, `pkg/linux`, `web/runtime/os-multiplatform.js`): 32/64-bit interpreter with SSE / AVX / x87, ELF32/ELF64 loader, POSIX syscalls, `libc` / `libm` shims, `/dev/fb0`.
  - **Win32 / Win64** (`pkg/win32`): PE32 / PE32+ loader, TEB / PEB, `kernel32` / `msvcrt` / `user32` / `gdi32`, COM vtables, and a DirectX 9 / 11 / 12 triangle rasterizer.
  - **HarmonyOS NEXT** (`pkg/harmony`, `web/runtime/harmony-webapp.js`): `.hap` / `.hpa` / `.app` loading, `module.json5`, `resources.index`, Panda `.abc` bytecode inspection, ArkUI fallback rendering, and full hybrid WebApp execution.
  - **Google Play** (`pkg/playstore`, `web/runtime/os-playstore.js`): multi-account sign-in, AES-256-GCM vault, account switching, and direct AAB installation.

See [docs/multi-platform-runtime.md](docs/multi-platform-runtime.md) for details.

---

## Quick Start

### Prerequisites

- **Go 1.24+** (standard library only — zero third-party Go modules)

### Build & Run

```bash
git clone https://github.com/felix021/wasmany.git
cd wasmany

# Build split & unified Wasm runtimes, Go server, and native CLI
make all

# Start local studio on http://localhost:8080
./bin/wasmany-server -addr :8080 -web ./web
```

Open `http://localhost:8080`, then drag and drop any `.ipa`, `.apk`, `.aab`, `.hap` / `.hpa`, `.exe`, or Linux ELF onto the page (or drop multiple files to launch them side by side).

### Native CLI Smoke Test

Run an `.ipa`, `.apk`, `.aab`, `.hap` / `.hpa`, Linux ELF, or Windows `.exe` headlessly in your terminal without a browser:

```bash
./bin/wasmany-cli -app /path/to/MyApp.ipa -ui
./bin/wasmany-cli -app /path/to/MyApp.apk -ui
./bin/wasmany-cli -app /path/to/MyApp.hap -wait 2500 -ui
./bin/wasmany-cli -app /path/to/app.exe -ui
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

## Compatibility Notes

WasmAny is an evolving clean-room runtime; some apps still hit missing framework APIs or architecture gaps. Notable known limitations in v0.6.3:

- FairPlay-DRM encrypted App Store `.ipa` binaries are rejected by design; open-source / unsigned / decrypted IPAs run.
- Some iOS games/binaries depending on system `libc++` / `libSystem` symbols (e.g., PPSSPP, Delta) abort at `PC=0x0`; simple WebView / UIKit apps (e.g., Oh My Term) render fully in-browser.
- Some modern Android Compose / AppCompat apps still encounter layout-inflation edge cases or VM step limits (e.g., Fossify Gallery), and GPU-heavy games may render 0 draws until all Canvas / GL paths are bridged.
- HarmonyOS native HAPs currently run via ArkUI fallback / WebApp fast path; full ArkTS `.abc` JIT execution is partial.

---

## Documentation

- [Architecture Overview & Network Security](docs/architecture.md)
- [Multi-Platform Runtimes & WasmAny OS](docs/multi-platform-runtime.md)
- [iOS ARM64 Runtime Internals](docs/ios-runtime.md)
- [Android Multi-DEX / Dalvik & ARM64 ELF/JNI Runtime Internals](docs/android-runtime.md)
- [vm.Object Storage & Tier-2 Dalvik Engine Performance](docs/perf-vm-object-design.md)
- [Web Worker RPC & UI Snapshot Protocol](docs/worker-protocol.md)
- [Mobile Compatibility Review & Benchmarks](docs/mobile-compatibility-review.md)
- [HarmonyOS Native Library Coverage](docs/harmony-native-coverage.md)
- [Example Network Policy Config](docs/net-policy.example.json)
- [Example OAuth2 / OIDC & Whitelist Config](docs/auth-config.example.json)
- [Roadmap & Milestones](docs/roadmap.md)

---

## License

[MIT](LICENSE)
