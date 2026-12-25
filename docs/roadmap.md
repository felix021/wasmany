# WasmAny Roadmap

See the [mobile compatibility review](mobile-compatibility-review.md) for current gaps, benchmarks and regression tests.

## Completed Milestones

### v0.6.6

- **AArch64 User-Mode ISA Completion, Zero-Table C++ Crypto & Tier-2 DBT Parity**: fixed `FMOV Vd.D[1], Xn` (`0x9eaf0000`) and `FMOV Xd, Vn.D[1]` (`0x9eae0000`) top-lane 64-bit SIMD transfers across Go, C++ Tier-1, and Wasm Tier-2 DBT (preventing multi-block TLS 1.3 AES-GCM CTR nonce corruption); implemented monotonic SplitMix64-jittered `CNTVCT_EL0`/`CNTPCT_EL0`, `CNTFRQ_EL0` (1 GHz), `DCZID_EL0`, `CTR_EL0`, and `DC ZVA` across all three engines; corrected LSE `CAS` `o2` decoding (`LDXP`/`STXP` reachability) and added `CASP`, `LDAPR*` (`FEAT_LRCPC`), `LDSMAX`/`LDSMIN`/`LDUMAX`/`LDUMIN`, `CRC32*`/`CRC32C*`, `CLS`, `SMOV`, `SHLL`/`SHLL2`, FP16 `FCVT`/`FCVTL`/`FCVTN`, `FCVTXN`, `FJCVTZS`, `SDOT`/`UDOT`, `EOR3`/`BCAX`/`RAX1`/`XAR` (`FEAT_SHA3`), `SHA512*`, and scalar 64-bit AdvSIMD integer ops; moved ARMv8.0-v8.2 AES/SHA1/SHA256/SHA512/SHA3 natively into `arm64_interp.cpp` with an algebraic `GF(2^8)` S-box (`0` static Wasm `DATA` segments, `-msimd128` enabled).
- **Cross-Platform WebView IPC, GIL Decoupling & Tokio/ICE P2P Unblocking**: decoupled Android `appSession.mu` from Dalvik `VM` GIL-protected UI/timer/VSync/WebView/sensor paths (`cmd/wasmany-wasm`, `pkg/android/rt`) and added `stopCh`-interruptible `OnAwaitIPC` + `fireDueTimers` on iOS (`pkg/ios/frameworks`).
- **Android Edge-Triggered `epoll` (`EPOLLET`), Atomic `readv` & Raw `SVC #0` Networking**: implemented per-descriptor `readGen`/`writeGen` and `modGen` tracking for `EPOLLET` and concurrent `EPOLLONESHOT`/`EPOLL_CTL_MOD`, validated `epoll_pwait2`/`ppoll` `timespec` bounds, implemented single-read atomic scatter `readv`, `eventfd2`, `dup3`, `sendmsg`/multi-`iovec` `recvmsg` (`EFAULT`/`EMSGSIZE`/`EINVAL`), `/proc/net/route` (`192.168.1.0/24`), dual-stack IPv4/IPv6 `getifaddrs`, and raw Linux AArch64 `SVC #0` socket/epoll/eventfd/timerfd routing.
- **iOS Cooperative `_pthread_once` / `_dispatch_once`, Jittered Monotonic Clocks & BSD P2P Sockets**: replaced nested `_pthread_once`/`_dispatch_once`/`_dispatch_once_f` calls with a cooperative preemptible host-return trampoline supporting multi-million-step initializers across 2M-step worker slices and parking concurrent waiters; unified `_clock_gettime(CLOCK_MONOTONIC)`, `_clock_gettime_nsec_np`, `_mach_absolute_time`, `_mach_continuous_time`, and `_dispatch_time` on a shared jittered monotonic clock; implemented `_getentropy`, `_SecRandomCopyBytes`, `_arc4random_buf`, character-device `/dev/urandom`, dual-stack `_getifaddrs` (`192.168.1.108` / `fd00::1:6c`), and `EVFILT_USER` worker wakeups.
- **Ref-Counted `SO_REUSEPORT` Listeners, Race-Free Wasm WebSocket Relay & Spec-Compliant Opaque `indexedDB`**: replaced boolean `sharedListen` with ref-counted shared TCP listener queues on Android and iOS; eliminated `wsStreamConn`/`wsUDPConn` send-on-closed-channel races and `Close()`-during-handshake stalls (`pkg/netbus`, `pkg/android/elfjni`); closed upstream relay sockets immediately on unclean WebSocket EOF (`pkg/server/netrelay.go`); and upgraded the opaque-origin `indexedDB` shim (`web/app.js`) with unconditional `origin === "null"` installation, `versionchange` transaction completion ordering, `add()` `ConstraintError`, `VersionError`, and `abort()` rollback.

### v0.6.5

- **ARM64 Scalar NEON Shift-by-Immediate**: implemented ARMv8-A 64-bit scalar SIMD shift-by-immediate (`SHL`/`SSHR`/`USHR`/`SRSHR`/`URSHR`/`SSRA`/`USRA`/`SRSRA`/`URSRA`/`SLI`/`SRI`, `Q=1`, `bit28=1`, `immh=1xxx`) with 128-bit zero-extension in both the Go interpreter (`pkg/ios/arm64/cpu.go`) and the C++ ARM64 core (`pkg/cpu/arm64cpp/arm64_interp.cpp`, rebuilt `web/runtime/arm64_core.wasm.gz`), fixing guest crypto thread crashes on `0x5f785508` (`shl d8, d8, #56`).
- **iOS Async `WKURLSchemeTask` IPC Completion**: replaced the fixed 120-iteration pump budget in `WebInterceptRequest` (`pkg/ios/frameworks/media_web.go`) with a bounded wall-clock wait loop so asynchronous Tauri/custom-scheme IPC commands complete reliably instead of returning empty `200` bodies.
- Verified end-to-end device onboarding and live interactive terminal sessions in real Chromium for both iOS IPA and Android APK mobile clients.

### v0.6.4

- **Opaque-Origin WebView Virtual Path Preservation**: fixed the v0.6.3 `about:srcdoc` regression (`location.pathname === "srcdoc"`) that broke Tauri/SPA entry detection (e.g. Oh My Term Android & iOS `omta_load_entry` and `/app/index.html` routing) while strictly preserving `sandbox="allow-scripts allow-forms allow-pointer-lock"` opaque-origin isolation (`window.origin === "null"`, zero `allow-same-origin`).
- Added opaque-origin boot guards in `web/404.html` and `web/index.html` with `MessageChannel` `needsBoot` handshaking, DOM re-insertion in `mountOpaqueWebView` so Chromium initializes `window.name` on fresh browsing contexts, `Document.prototype.open` bridge re-installation for `document.open()/write()/close()` app loaders, `Sec-Fetch-Dest: iframe` `200 OK` 404-boot delivery in `pkg/server`, `srcdoc` timeout fallback, and mobile build staging for `web/404.html`.

### v0.6.3

- **Performance & Security (P0)**: restored Dalvik `runTier2Hot` leaf-function hot-loop throughput while preserving per-object GC; isolated all guest WebView `<iframe>` contexts in opaque origins (`sandbox="allow-scripts allow-forms allow-pointer-lock"`) backed by a parent-verified `MessageChannel` asset/HTTP/JSInterface/WKWebView bridge with SPA `Proxy` storage/cookie/history shims and `ev.source`-bound navigation; enforced `ROEnd` read-only memory protection via `mem.Memory.WritableSlice` across HarmonyOS native shims with bounded `rawfile` virtual mappings and signed `Region::Rect` decoding.
- **Android, iOS, HarmonyOS & Linux Hardening (P1)**: implemented real `Configuration.equals`/`diff`, safe `ViewPropertyAnimator` access & duration clamping, `Bundle` explicit `null` sentinel semantics across `Bundle`/`BaseBundle` getters and snapshot round-trips, `CharBuffer` `readOnly` enforcement across mutators and `slice`/`duplicate`, `Parcel.unmarshall` cursor reset & ASCII fast path, pooled `SQLiteDatabase`/`Context.deleteDatabase` canonical path eviction, ELF/JNI `dl_iterate_phdr` scratch cleanup, `mremap` growth/shrink unmap, POSIX `pthread_join` with per-thread atomic progress liveness, concurrent circular `DT_NEEDED` cycle breaking, `sem_wait` close notification, Wasm spin-loop yielding, iOS `_dispatch_semaphore_wait` exact cond wakeup without step inflation (plus nested & async main-thread waits), `darwinFD` `dup`/`dup2`/`fcntl(F_DUPFD)`/`close` reference counting, span-based `mmap`/`munmap` reclamation, `LargeBase` ObjC root scanning, live `AuthToken` refresh across Android/iOS/Linux dialers (including `bootingSession`), HarmonyOS `bindXComponent`/`nativeExport` shared-module-safe failure rollback, and Linux `freeaddrinfo` freeing with FIFO-bounded RFC 2544 DNS tables.
- **CI/CD & Repository Hygiene (P2)**: added `.github/workflows/ci.yml` (`go_js_wasm_exec`), enabled `vX.Y.Z` semver tag auto-deploy in `.github/workflows/pages.yml`, removed legacy `web/webview-frame.html`, added clear `DecompressionStream` downgrade diagnostics in `web/worker.js`, added `sql-wasm.js` symbol documentation & startup WAL smoke checks in `web/runtime/sqlite-bridge.js`, and cleaned hardcoded test paths, duplicate iOS symbol registrations, and local commit hashes in docs.

### v0.6.2

- **Android**: per-`ClassLoader` class isolation (`ClassScope`), two-pass `RelativeLayout` (RTL/baseline/cycle breaking), `TreeSet` / `ConcurrentSkipListSet` range views, `SharedPreferences` XML import & change listeners, WebView HTML `<meta charset>` sniffing, and `glSamplerParameteriv` / `SYS_fallocate` / `LayoutIfNeeded` / `Intent.getPackage` fixes.
- **iOS**: dynamic `safeAreaInsets` & `adjustedContentInset` across `UINavigationController` / `UITabBarController`, `UITableViewHeaderFooterView` section reuse, per-section `UICollectionViewFlowLayout` insets/spacing, `bplist00` `NSKeyedArchiver` nib decoding with DAG/depth bounds, Swift `Set`/`Array` bidirectional bridging, `NSEnumerator`, and ARM64 C++ SIMD rounding/accumulating right-shift parity.
- **HarmonyOS**: `@Watch` & `@ObjectLink` reactivity, full `Slider` modes/vertical/reverse styling, N-API `DataView`, `libqos.so`, `libimage_ndk.z.so`, `librawfile` 32/64-bit virtual FDs, `libuv` timers & virtual-FD poll, plus bounded ZIP extraction and VSync/ImageNDK stability fixes.
- **Security & Web Runtime**: RFC 6265 subdomain & `localhost` cookie jar, hardened loopback isolation (`*.localhost`, IPv4-mapped IPv6, scheme-relative & relative URLs), SQLite WAL salt-checked persistence & error-safe `finalize`, Wabo Agent RPC fixes, and DOM XSS removal in multi-platform headers.

### v0.6.1

- Wabo provides 21 tools, a collapsible list of 17 provider presets and a narrow-screen layout.
- The Android runtime adds NIO buffers, charset conversion and Java service discovery across split APKs.
- The iOS runtime adds socket and kqueue calls, keychain support and Tauri IPC. Linux gains socket calls, and HarmonyOS gains a partial ABC interpreter.
- Linux builds can use the Darwin Swift SDK and Clang to produce an unsigned ARM64 IPA.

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
- [ ] ARM64 engine: host-call fast paths, inline caches for indirect calls, and asynchronous compilation (see [the plan](cpp-arm64-dbt-design.md#72-remaining-steps)).
- [ ] ARM64 semantics: `FPCR`/`FPSR`, BF16, and faults on unmapped reads.
- [ ] iOS: load frameworks embedded in the IPA (`LC_LOAD_DYLIB` entries are only recorded today).
- [ ] Android: `invoke-polymorphic`, `invoke-custom` and `MethodHandle`.
- [ ] HarmonyOS: ArkTS iterators, generators, spread, `for-in`, `delete`, regular expressions and exception tables.
- [ ] Optional Android-only native direct `PROT_EXEC` execution path for iOS Mach-O / Android ELF binaries.
- [ ] Extract `pkg/ios/arm64` and `pkg/ios/mem` into shared packages (`pkg/cpu/arm64`, `pkg/cpu/mem`) cleanly decoupled from iOS naming.

### 2. Layout Engine Parity
- [ ] Richer layout engine parity (`AutoLayout` constraint solver for iOS, `ConstraintLayout` / `RecyclerView` for Android).
- [ ] Broader Android framework coverage for modern Compose / AppCompat / FOSS apps (layout inflation edge cases, remaining `UNIMPL` APIs, VM step-limit tuning).
- [ ] Broader iOS system library coverage (`libc++` / `libSystem` symbols used by large native games).
- [ ] Full ArkTS / Panda `.abc` JIT execution for native HarmonyOS HAPs.

### 3. Developer Experience & Persistence
- [x] Persistent IndexedDB OS filesystem, per-app isolated sandboxes, bidirectional shared folder mounts, SMB/NFS network mounts, and Truecolor WebAssembly Unix Terminal (`busybox.wasm` / `bash.wasm`).
- [ ] Built-in Network Inspector panel per app instance showing guest HTTP, TCP, UDP, and browser-loopback connections alongside active `NetPolicy` decisions.
- [ ] Automated CI matrix compiling `wasmany.wasm`, `wasmany-server`, and `wasmany-cli` with unit & headless Chromium smoke tests.

### 4. Additional CPU Architectures & App Platforms *(see [docs/multi-platform-runtime.md](multi-platform-runtime.md))*
- [x] **x86 / x86_64 Execution Engine**: Clean-room x86 / x86_64 interpreter (`pkg/cpu/x86`) with SSE/SSE2/SSSE3/SSE4/AVX, BMI1/BMI2, x87 FPU, ELF32/ELF64 loader (`pkg/linux`), POSIX syscalls, `libc`/`libm` shims, and `/dev/fb0`.
- [x] **Win32 / Win64 PE & DirectX Runtime (`pkg/win32`)**: PE32/PE32+ loader, TEB/PEB, `kernel32`/`msvcrt`/`ucrtbase`/`user32`/`gdi32`, COM vtables, and DirectX 9 / DXGI / 11 / 12 triangle rasterizer.
- [ ] **Linux LiveCD Runtime (planned)**: Boot Linux LiveCD images in the browser with a neutral x86 web runtime (`libv86.js` + `v86.wasm`). Use WasmAny's own neutral naming and avoid third-party hypervisor brands or trademarks.
- [x] **HarmonyOS NEXT HAP / HPA Runtime (`pkg/harmony`, `web/runtime/harmony-webapp.js`)**: `.hap`/`.hpa`/`.app` loading, JSON5 `module.json5`, `RestoolV2`/`RestoolV1` `resources.index` decoding, Panda `.abc` bytecode inspection, ArkUI fallback renderer, and full hybrid WebApp execution.

## Completed Multi-Platform Expansion Milestones

- [x] **Multi-Account Google Play & Native AAB Direct Install (`pkg/playstore`, `pkg/android/dex`, `pkg/android/rt`, `web/runtime/os-playstore.js`)**:
  - Multi-account Google Play login, AES-256-GCM encrypted vault, active account switching, and direct `.aab` (Android App Bundle) download & zero-dependency `resources.pb` -> AXML/ARSC in-browser execution.
- [x] **Standard x86 / x86_64 POSIX Linux Binary Runtime (`pkg/cpu/x86`, `pkg/linux`)**:
  - Clean-room 32-bit (`i386`) & 64-bit (`x86_64`) CPU interpreter with SSE/SSE2/SSSE3/SSE4/AVX (`VEX`), BMI1/BMI2, x87 FPU, ELF32/ELF64 static/PIE/dynamic loader, POSIX syscalls, `libc.so.6`/`libm.so.6` shims, and `/dev/fb0`.
- [x] **Win32 / Win64 PE Runtime & DirectX 9–12 Games (`pkg/win32`)**:
  - PE32/PE32+ loader, Win32/Win64 TEB/PEB, `kernel32`/`msvcrt`/`ucrtbase`/`user32`/`gdi32`/`WinHvPlatform.dll`, and COM vtables + 3D triangle rasterizer for **DirectX 9**, **DXGI**, **DirectX 11**, and **DirectX 12**.
- [x] **HarmonyOS NEXT HPA / HAP Runtime (`pkg/harmony`)**:
  - `.hap` / `.hpa` / `.app` loader, JSON5 `module.json5` parser, `RestoolV2`/`RestoolV1` binary `resources.index` decoder, ArkCompiler Panda `.abc` (`v9`–`v13+`) bytecode inspector, and reactive ArkUI engine.
