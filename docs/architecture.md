# WasmAny Architecture

WasmAny runs unmodified mobile binaries (`.ipa` and `.apk`) directly inside a standard web browser without shipping heavyweight Linux/Android VM images.

## Design Principles

1. **Process-level / ABI-level execution instead of full-OS virtualization**:
   Full VM emulators in the browser require downloading 400 MB–3 GB disk images and burn gigabytes of RAM just to boot a guest kernel. WasmAny parses app binaries directly (Mach-O for iOS, Multi-DEX + AXML + 64-bit ELF `.so` for Android), interprets guest instructions in Go compiled to WebAssembly, and bridges OS APIs directly to browser primitives.
2. **One Web Worker per app instance**:
   Each launched app spawns its own dedicated `Worker('./worker.js')` hosting its own `wasmany.wasm` instance, its own `sql.js` SQLite store, and its own in-memory virtual filesystem (VFS). Multiple `.ipa` and `.apk` apps run side-by-side on one page with zero state collision and zero main-thread jank.
3. **Shared AArch64 CPU engine across iOS and Android native `.so` libraries**:
   WasmAny's clean-room 64-bit AArch64 interpreter (`pkg/ios/arm64`) powers both iOS Mach-O binaries and Android `lib/arm64-v8a/*.so` ELF libraries (loaded via `pkg/android/elfjni`), complete with multi-threaded `pthread`/`futex`/`epoll`/`ALooper` support and JNI bridging to the Dalvik VM.
4. **Browser-native GPU media and full-bleed interactive WebViews**:
   Instead of software-decoding H.264/HEVC or bundling Chromium inside Wasm, WasmAny intercepts `AVPlayer` / `MediaPlayer` and streams VFS bytes via `Blob` URLs to hardware-accelerated `<video>`, and hosts `WKWebView` / `WebView` apps (including hybrid Tauri / Rust / WebView shells) in a same-origin `<iframe>` (`web/webview-frame.html`) with bidirectional `@JavascriptInterface` / `shouldInterceptRequest` / `evaluateJavascript` IPC.

## Directory Layout

| Path | Role |
|---|---|
| `pkg/ios/mem` | Guest virtual address space, fast-path heap/stack/image memory, segment mapping |
| `pkg/ios/macho` | 64-bit Mach-O parser, chained fixups, ObjC metadata extraction |
| `pkg/ios/arm64` | Clean-room AArch64 CPU interpreter (64-bit GP + ASIMD/FP, scalar fast-paths, trampolines) |
| `pkg/ios/objc` | Objective-C runtime (`objc_msgSend`, `+initialize`, ivar sliding, blocks, KVC) |
| `pkg/ios/frameworks` | VFS, libSystem/GCD, SQLite, Foundation, XML, HTTP, UIKit, WebKit, AVFoundation |
| `pkg/android/dex` | DEX 035–039 parser, Android Binary XML (`AXML`), `resources.arsc` decoder |
| `pkg/android/vm` | 220-opcode Dalvik register VM, exception unwinding + stack traces, `<clinit>`, overrides |
| `pkg/android/rt` | JDK core (including JCE AES/GCM/ECB/CTR/CBC & `Unsafe`), SQLite, Android Activity/AppCompat/View/WebView/Media |
| `pkg/android/elfjni` | 64-bit Android ELF `.so` loader, bionic libc/pthread/futex/epoll/ALooper shims, pooled `JNIEnv` bridge, POSIX TCP/UDP sockets & browser-local loopback bus |
| `pkg/cpu/x86` | Clean-room x86 / x86_64 interpreter (GP, x87 FPU, SSE/AVX/VEX, BMI1/BMI2) |
| `pkg/linux` | ELF32/ELF64 loader, POSIX syscalls, `libc.so.6`/`libm.so.6` shims, `/dev/fb0` |
| `pkg/win32` | PE32/PE32+ loader, TEB/PEB, `kernel32`/`msvcrt`/`ucrtbase`/`user32`/`gdi32`, DirectX 9 / DXGI / 11 / 12 rasterizer |
| `pkg/harmony` | HarmonyOS `.hap`/`.hpa`/`.app` loader, JSON5 `module.json5`, `resources.index`, Panda `.abc` bytecode, ArkUI renderer |
| `pkg/playstore` | Multi-account Google Play login, AES-256-GCM vault, AAB download flow |
| `cmd/wasmany-wasm` | Unified `js/wasm` entrypoint auto-detecting `.ipa`, `.apk`, Linux ELF, `.exe`, and Harmony HAP/HPA |
| `cmd/wasmany-cli` | Headless native CLI runner for `.ipa`, `.apk`, `.hap`/`.hpa`, Linux ELF, and Win32 PE |
| `cmd/wasmany-server` | Zero-dependency Go HTTP/WebSocket server: `.gz` passthrough, policy-enforced `/api/fetch` (HTTP) and `/api/net` (TCP+UDP), `/api/net-policy` |
| `web/` | WasmAny OS desktop & Multi-App Studio frontend (`index.html`, `webview-frame.html`, `styles.css`, `app.js`, `worker.js`, `runtime/os-*.js`, `runtime/harmony-webapp.js`) |

## Multi-Platform & OS Layers (v0.7.0)

Beyond iOS/Android app compatibility:

- **WasmAny OS desktop** (`web/runtime/os-wm.js`, `os-fs.js`, `os-terminal.js`, `os-agent.js`, `os-browser.js`): multi-window desktop shell, dock / launchpad, Control Center, persistent IndexedDB VFS, BusyBox / Bash / Zsh WebAssembly terminals, and the built-in **Wabo** agent.
- **Multi-platform runtimes** (`web/runtime/os-multiplatform.js`, `os-playstore.js`, `harmony-webapp.js`): Linux x86/x86_64 ELF, Win32/Win64 DirectX, HarmonyOS HAP/HPA, and multi-account Google Play / AAB installation — see [multi-platform-runtime.md](multi-platform-runtime.md).
- **VM & performance** (`pkg/android/vm`): independently collectible Java objects with compact field storage, Tier-2 Dalvik hot-loop engine, zero-copy 2-level inlining, and zero-allocation `String` fast paths — see [perf-vm-object-design.md](perf-vm-object-design.md).

## Network Relay & Security Model

Guest apps running inside WasmAny can use HTTP(S) as well as raw POSIX TCP and UDP sockets (e.g., SSH clients, DNS, STUN, custom protocols):

1. **Browser-Local Loopback Bus (`BroadcastChannel("wasmany-loopback-v1")`)**:
   - Connections targeting loopback addresses (`127.0.0.0/8`, `::1`, `localhost`, `*.localhost`, `0.0.0.0`) are **never** proxied to `wasmany-server`.
   - Same-process listeners connect instantly in-memory; cross-app loopback connections route between running WasmAny Web Workers inside the same browser origin over `BroadcastChannel`.
   - Both TCP (`listen`/`accept`/`connect`) and UDP (`bind`/`sendto`/`recvfrom`) loopback stay strictly inside the browser.

2. **Policy-Enforced Server Relay (`cmd/wasmany-server/policy.go`)**:
   - `/api/fetch?url=...` relays guest HTTP(S) requests; `/api/net?proto=tcp|udp` relays raw TCP streams and framed UDP datagrams over WebSocket (zero external Go packages; native RFC 6455 framing).
   - Both endpoints share a single `NetPolicy` engine with DNS-rebinding-resistant single-resolve IP validation and redirect validation.
   - **Safe defaults**: loopback (`127.0.0.0/8`, `::1`), link-local / cloud metadata (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::/32`, `metadata.google.internal`), and RFC 1918 / CGNAT / ULA private LAN ranges (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`, `fc00::/7`) are **denied by default**.
   - **On-demand configuration**: load a JSON policy file with `-net-policy docs/net-policy.example.json` or override via CLI flags (`-allow-private`, `-allow-loopback`, `-allow-cidr`, `-deny-cidr`, `-allow-host`, `-deny-host`, `-allow-port`, `-deny-port`, `-disable-http`, `-disable-tcp`, `-disable-udp`). Active rules can be inspected at `GET /api/net-policy`.
