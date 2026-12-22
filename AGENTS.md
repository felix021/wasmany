# AGENTS.md

Developer and AI agent guide for the **WasmAny** repository.

## Project Overview

WasmAny compiles clean-room mobile and desktop runtimes into Go → WebAssembly binaries (`web/runtime/wasmany.wasm`, plus split `wasmany-android.wasm` and `wasmany-ios.wasm`), paired with a multi-instance Web Worker UI (`web/`) and a zero-dependency Go HTTP/WebSocket server (`cmd/wasmany-server`):

- **iOS Runtime (`pkg/ios/`)**: 64-bit Mach-O loader (`macho`), virtual memory with fast-path accessors (`mem`), AArch64 CPU interpreter with inline scalar fast-paths and full ASIMD (`arm64`), Objective-C runtime (`objc`), and Apple framework shims (`frameworks`: VFS, libSystem/GCD, SQLite, Foundation, NSXMLParser, NSURLSession, UIKit, WebKit, AVFoundation).
- **Android Runtime (`pkg/android/`)**:
  - Multi-DEX + binary XML (`AXML`) + `resources.arsc` parser (`dex`)
  - 220-opcode Dalvik register VM with exception stack traces (`vm`)
  - JDK + Android framework shims (`rt`: JCE AES/GCM/ECB/CTR/CBC, `Unsafe`, VFS, SQLite, AppCompat Activity/View/LayoutInflater, interactive WebView IPC, Media)
  - **64-bit ARM64 ELF `.so` & JNI runtime (`elfjni`)**: ELF dynamic loader, bionic libc, multi-threaded `pthread`/`futex`/`epoll`/`ALooper`, pooled `JNIEnv` worker CPUs, POSIX TCP+UDP sockets, and browser-local `BroadcastChannel` loopback bus.
- **Shared Server Core (`pkg/server/`)**: reusable zero-dependency HTTP/WebSocket server, `NetPolicy`, optional OAuth2/OIDC + Bearer whitelist (`AuthManager`), and zero-copy `fs.FS` / APK ZIP static serving.
- **Entrypoints (`cmd/` & `mobile/`)**:
  - `cmd/wasmany-wasm`: Unified `js/wasm` binary auto-detecting `.ipa` vs `.apk`, running inside an isolated Web Worker per app instance.
  - `cmd/wasmany-cli`: Native headless CLI runner for `.ipa` and `.apk` debugging.
  - `cmd/wasmany-server`: Standalone Go HTTP/WebSocket server CLI.
  - `cmd/wasmany-mobile-android` + `mobile/android/`: Standalone Android APK (`make build-android` -> `dist/wasmany-android.apk`) running both `.ipa` and `.apk` offline.
  - `cmd/wasmany-mobile-ios` + `mobile/ios/`: Standalone iOS IPA (`make build-ios` -> `dist/wasmany-ios.ipa`, built on Linux via `xtool` or on macOS) running both `.apk` and `.ipa` offline.

## Build & Verification Commands

```bash
# Build all targets (Wasm + gzip, server, CLI)
make all

# Build individually
make build-wasm
make build-server
make build-cli

# Run Go unit tests (including NetPolicy security tests)
make test

# Headless CLI smoke test
./bin/wasmany-cli -app /path/to/app.ipa
./bin/wasmany-cli -app /path/to/app.apk

# Start local server (default-deny loopback / metadata / private LAN)
./bin/wasmany-server -addr :8080 -web ./web

# Start server with custom network policy
./bin/wasmany-server -addr :8080 -web ./web -net-policy ./docs/net-policy.example.json
```

## Coding & Hygiene Rules

1. **Zero third-party Go dependencies**: keep `go.mod` dependency-free so Wasm builds remain small, reproducible, and fast.
2. **Strict open-source hygiene**: never hardcode private domains, internal hostnames, credentials, tokens, or company-specific sample URLs anywhere in this repository. Use `--catalog`, `--mount`, `--net-policy`, and runtime `rewrites` options for deployment-specific data.
3. **Worker-first isolation**: do not introduce browser `window`-only globals into `pkg/` or `cmd/wasmany-wasm`; always use `globalThis` (e.g., `globalThis.__wasmanySQLite`, `globalThis.WasmAny`, `BroadcastChannel`) so every app instance remains isolated inside its own Web Worker.
4. **Go-Wasm event-loop fairness**: in `GOOS=js GOARCH=wasm`, `runtime.Gosched()` does not yield to V8's Worker `onmessage`/`WebSocket` loop; long CPU bursts must periodically yield via `time.Sleep(time.Millisecond)`.
5. **Loopback & network security**: loopback addresses (`127.0.0.0/8`, `::1`, `localhost`) must stay inside the browser (`BroadcastChannel("wasmany-loopback-v1")`) and never proxy to `wasmany-server`. All server-side relays (`/api/fetch`, `/api/net`) must go through `NetPolicy.ResolveAndValidate`.
6. **Build tags**:
   - Native-only backends (e.g., `libsqlite3` via `cgo` or host TCP/UDP dialers) must be guarded with `//go:build !js`.
   - Browser/Wasm backends must be guarded with `//go:build js` or `//go:build js && wasm`.
7. **Commit messages**: clear, concise, and never include AI co-author trailers.

## Documentation Map

- `README.md` / `README.zh-CN.md`: Project overview, quick start, and `NetPolicy` usage
- `docs/architecture.md`: End-to-end architecture, isolation model, and network security
- `docs/ios-runtime.md`: iOS ARM64 / Mach-O / ObjC internals
- `docs/android-runtime.md`: Android Multi-DEX / Dalvik / ARM64 ELF & JNI internals
- `docs/worker-protocol.md`: Worker RPC commands, WebView IPC, loopback bus, and UI snapshot contract
- `docs/multi-platform-runtime.md`: Linux, Win32, HarmonyOS, and WasmAny OS runtimes
- `docs/mobile-compatibility-review.md`: Mobile compatibility audit, benchmarks, and regression procedures
- `docs/harmony-native-coverage.md`: HarmonyOS ARM64 native library & N-API coverage
- `docs/net-policy.example.json`: Example outbound network security policy
- `docs/auth-config.example.json`: Example optional OAuth2 / OIDC + relay whitelist configuration
- `docs/roadmap.md`: Completed milestones and upcoming roadmap
