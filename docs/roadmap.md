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

### Rendering & Graphics Acceleration *(Done — see [docs/graphics-acceleration-design.md](graphics-acceleration-design.md))*
- [x] Implemented a unified zero-copy binary GPU command buffer (`pkg/gpu`: `GLESContext`, `Canvas2D`, `AudioBridge`, GLSL ES sanitizer, MSL → GLSL ES 3.00 shader transpiler, and clean-room ETC1/ETC2 software fallback decoder) feeding dedicated `OffscreenCanvas` WebGL2, 2D Canvas, and Web Audio executors in Web Workers (`web/runtime/{gpu-webgl2.js,gpu-canvas2d.js,audio-bridge.js}`) with VSync pacing and multi-touch/keyboard forwarding.
- [x] Implemented Android NDK & Java game graphics bridges (`libEGL.so`, `libGLESv2.so`/`libGLESv3.so`, `libandroid.so` `ANativeActivity`/`ANativeWindow`/`AAssetManager`/`AInputQueue`/`AChoreographer`, `libOpenSLES.so`, Java `GLSurfaceView`/`GLES20`/`GLES30`/`Matrix`/`SurfaceView`/`Canvas`/`Paint`/`Bitmap`/`AudioTrack`).
- [x] Implemented iOS Metal & OpenGL ES bridges (`MTLDevice`, `MTLCommandQueue`, `MTLCommandBuffer`, `MTLRenderCommandEncoder`, `MTLBuffer`, `MTLTexture`, `MTLLibrary`, `MTLVertexDescriptor`, `MTKView`, `CAMetalLayer`, `EAGLContext`, `GLKView`, `CADisplayLink`, `CoreGraphics`, `UITouch`, and single/double-precision `libm`).
- [x] Extended Tier-2 ARM64 → Wasm DBT with scalar FP (`FMIN`/`FMAX`/`FCVTZS`/`FCVTZU`) and NEON float SIMD (`FADD`/`FSUB`/`FMUL`/`FDIV`/`FMLA`/`FMLS`/`FMAX`/`FMIN`, indexed element multiply-accumulate, `SCVTF`/`UCVTF`/`FCVTZS`/`FABS`/`FNEG`/`FSQRT`, scalar `DUP`) for smooth 60 FPS 3D game math across Desktop Chromium, Android WebView, and iOS `WKWebView`.

## Planned Milestones

### 1. Native Execution Extensions & Code Decoupling
- [ ] Optional Android-only native direct `PROT_EXEC` execution path for iOS Mach-O / Android ELF binaries.
- [ ] Extract `pkg/ios/arm64` and `pkg/ios/mem` into shared packages (`pkg/cpu/arm64`, `pkg/cpu/mem`) cleanly decoupled from iOS naming.

### 2. Layout Engine Parity
- [ ] Richer layout engine parity (`AutoLayout` constraint solver for iOS, `ConstraintLayout` / `RecyclerView` for Android).

### 3. Developer Experience & Persistence
- [x] Persistent IndexedDB OS filesystem, per-app isolated sandboxes, bidirectional shared folder mounts, SMB/NFS network mounts, and Truecolor WebAssembly Unix Terminal (`busybox.wasm` / `bash.wasm`).
- [ ] Built-in Network Inspector panel per app instance showing guest HTTP, TCP, UDP, and browser-loopback connections alongside active `NetPolicy` decisions.
- [ ] Automated CI matrix compiling `wasmany.wasm`, `wasmany-server`, and `wasmany-cli` with unit & headless Chromium smoke tests.

### 4. Additional CPU Architectures & App Platforms (Planned)
- [ ] **x86 / x86_64 Execution Engine**: Clean-room x86 / x86_64 Tier-1 C++ interpreter and Tier-2 → WebAssembly DBT (SSE/AVX scalar/SIMD lowering) to run x86/x86_64 Android APKs (`lib/x86_64/*.so`) and Linux binaries directly in the browser.
- [ ] **HarmonyOS (`.hap` / `.hpa`) Runtime**: ArkTS / Ark Bytecode (`.abc` / Panda VM) loader, HarmonyOS `module.json5` / `pack.info` manifest parser, N-API native `.so` bridge (`libace_napi.z.so`), and ArkUI declarative layout renderer.

## Completed Multi-Platform Expansion Milestones

- [x] **Multi-Account Google Play & Native AAB Direct Install (`pkg/playstore`, `pkg/android/dex`, `pkg/android/rt`, `web/runtime/os-playstore.js`)**:
  - Multi-account Google Play login, AES-256-GCM encrypted vault, active account switching, and direct `.aab` (Android App Bundle) download & zero-dependency `resources.pb` -> AXML/ARSC in-browser execution.
- [x] **Standard x86 / x86_64 POSIX Linux Binary Runtime (`pkg/cpu/x86`, `pkg/linux`)**:
  - Clean-room 32-bit (`i386`) & 64-bit (`x86_64`) CPU interpreter with SSE/SSE2/SSSE3/SSE4/AVX (`VEX`), BMI1/BMI2, x87 FPU, ELF32/ELF64 static/PIE/dynamic loader, POSIX syscalls, `libc.so.6`/`libm.so.6` shims, and `/dev/fb0`.
- [x] **Win32 / Win64 PE Runtime, DirectX 9–12 Games & VirtualBox Graphical Linux LiveCD (`pkg/win32`, `pkg/vbox`, `web/runtime/os-vbox.js`)**:
  - PE32/PE32+ loader, Win32/Win64 TEB/PEB, `kernel32`/`msvcrt`/`ucrtbase`/`user32`/`gdi32`/`WinHvPlatform.dll`, and COM vtables + 3D triangle rasterizer for **DirectX 9**, **DXGI**, **DirectX 11**, and **DirectX 12**.
  - Pure-Go VirtualBox `.vbox`/`.ova`/`.vdi`/`.iso` parser & disk converter + WasmAny Ring-0 x86 WebAssembly Hypervisor (`os-vbox.js`) booting graphical X11/FLWM Linux LiveCDs (`TinyCore-current.iso`) in the browser.
- [x] **HarmonyOS NEXT HPA / HAP Runtime (`pkg/harmony`)**:
  - `.hap` / `.hpa` / `.app` loader, JSON5 `module.json5` parser, `RestoolV2`/`RestoolV1` binary `resources.index` decoder, ArkCompiler Panda `.abc` (`v9`–`v13+`) bytecode inspector, and reactive ArkUI engine.
