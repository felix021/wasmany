# WasmAny Roadmap

## Completed Milestones

### Android ARM64 `.so` (ELF / JNI) & Multi-Threaded Runtime *(Done)*
- [x] Reused WasmAny's clean-room 64-bit AArch64 interpreter (`pkg/ios/arm64`) and virtual memory manager (`pkg/ios/mem`) with inline scalar fast-paths and full ASIMD support for Android native libraries.
- [x] Implemented a 64-bit ELF shared-object loader (`pkg/android/elfjni`: `ET_DYN`, `PT_LOAD`, relocations, TLS, `.init_array`, `JNI_OnLoad`).
- [x] Implemented bionic libc, `pthread`, `futex`, `epoll`/`poll`/`ALooper`, VFS file I/O, and full POSIX TCP + UDP socket syscalls.
- [x] Implemented a pooled `JNIEnv` function table bridging Dalvik `native` methods (`Java_*` and `RegisterNatives`) to AArch64 execution without deadlocking synchronous main-thread `ALooper` pipes.
- [x] Added full-bleed interactive WebView IPC (`@JavascriptInterface`, `shouldInterceptRequest`, `evaluateJavascript`) enabling complex Rust / Tauri 2.0 Android APKs to run directly in the browser.
- [x] Added real TCP + UDP WebSocket relay (`/api/net`), browser-local `BroadcastChannel` loopback bus, and configurable `NetPolicy` security controls (`-net-policy`, CIDR/host/port/method allow & deny lists).

### C++ Native ARM64 Core & Dynamic Binary Translator (DBT) *(Done — see [docs/cpp-arm64-dbt-design.md](cpp-arm64-dbt-design.md))*
- [x] Implemented freestanding C++ Tier-1 ARM64 interpreter (`pkg/cpu/arm64cpp/arm64_interp.cpp`) sharing Go's `WebAssembly.Memory` with zero copy (`web/runtime/arm64_core.wasm`, ~29 KB gzipped, zero `.data`/`.bss` segments, plus `cgo` native path for CLI/tests).
- [x] Implemented C++ Tier-2 ARM64 → WebAssembly Dynamic Binary Translator (`pkg/cpu/arm64cpp/arm64_dbt.cpp`, `wasm_emit.h`) with multi-block CFG discovery, `br_table` loop dispatch, register & NZCV liveness pruning, fused `CMP+B.cond`, inline 3-region memory fast paths, scalar FP, and NEON SIMD (~1,045 MIPS in V8, ~7.4× over C++ Tier-1 and ~100× over Go-Wasm baseline).
- [x] Removed all app-specific runtime hooks; generic `.ipa` (`Info.plist` XML + binary `bplist00` parser) and `.apk` execution across Desktop Browser, Native CLI, Android APK, and iOS IPA/Simulator.

## Planned Milestones

### 1. Native Execution Extensions & Code Decoupling
- [ ] Optional Android-only native direct `PROT_EXEC` execution path for iOS Mach-O / Android ELF binaries.
- [ ] Extract `pkg/ios/arm64` and `pkg/ios/mem` into shared packages (`pkg/cpu/arm64`, `pkg/cpu/mem`) cleanly decoupled from iOS naming.

### 2. Rendering & Graphics Acceleration
- [ ] Optional WebGL2 / OffscreenCanvas backend for custom `CALayer` / Android `Canvas` / OpenGL ES drawing workloads.
- [ ] Richer layout engine parity (`AutoLayout` constraint solver for iOS, `ConstraintLayout` / `RecyclerView` for Android).

### 3. Developer Experience & Persistence
- [ ] Optional IndexedDB persistence for VFS & SQLite databases across page reloads (with 1-click snapshot export/import).
- [ ] Built-in Network Inspector panel per app instance showing guest HTTP, TCP, UDP, and browser-loopback connections alongside active `NetPolicy` decisions.
- [ ] Automated CI matrix compiling `wasmany.wasm`, `wasmany-server`, and `wasmany-cli` with unit & headless Chromium smoke tests.
