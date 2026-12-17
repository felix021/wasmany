# Multi-Platform Runtimes & WasmAny OS (v0.6.0)

WasmAny v0.6.0 extends the browser runtime beyond iOS `.ipa` and Android `.apk` into a browser-native desktop OS and additional execution backends. All runtimes are written in pure Go / JavaScript (zero third-party Go modules) and execute inside the browser using WebAssembly or pure-JS guest engines.

## Supported Package Types

| Format | Platform | Entrypoints |
|---|---|---|
| `.ipa` | iOS ARM64 | Web desktop, CLI |
| `.apk` / `.apks` / `.xapk` / `.apkm` | Android | Web desktop, CLI |
| `.aab` | Android App Bundle (direct install) | Web desktop, CLI, Google Play panel |
| `.hap` / `.hpa` / `.app` | HarmonyOS NEXT | Web desktop, CLI |
| `.elf` / `.bin` | POSIX Linux x86 / x86_64 | Web desktop, CLI |
| `.exe` | Win32 / Win64 PE (DirectX 9–12) | Web desktop, CLI |

## WasmAny OS Desktop (`web/index.html`, `web/runtime/`)

- **Window manager (`os-wm.js`)**: multi-window desktop with tile / cascade, minimize / maximize / close, dock taskbar, launchpad, wallpaper picker, and per-instance app windows.
- **Control Center**: quick toggles for theme, language, offline mode, backend status, device profiles (Android / iOS clean templates, GPS coordinates, sensors), and notifications.
- **Persistent filesystem (`os-fs.js`)**: IndexedDB-backed VFS with `/Home`, `/Applications`, `/Shared`, `/tmp`, and shared-folder mounts; supports bidirectional host folder import/export.
- **Shells (`os-terminal.js`, `runtime/shells/`)**: truecolor WebAssembly Unix terminal with BusyBox, Bash, and Zsh; pipes, redirections, symlinks, `flock`, `ping`, tab completion, and SMB / NFS mounts.
- **Browser (`os-browser.js`)**: built-in multi-tab browser with in-app help and same-origin WebView integration.
- **Wabo agent (`os-agent.js`)**: zero-dependency built-in assistant that can inspect live app diagnostics (UI trees, exceptions, `[UNIMPL]` / `[elf-unimpl]` / `[UNIMPL-SYM]` gaps), run terminal commands, read/write OS files, and automate windows.
- **Device manager & hardware panels (`hw-panel.js`)**: virtual device profiles, sensors, GPS, and display controls.

## Additional Execution Runtimes

### POSIX Linux x86 / x86_64 (`pkg/cpu/x86`, `pkg/linux`, `web/runtime/os-multiplatform.js`)

- Clean-room 32-bit (`i386`) and 64-bit (`x86_64`) CPU interpreter with SSE / SSE2 / SSSE3 / SSE4 / AVX (`VEX`), BMI1 / BMI2, and x87 FPU.
- ELF32 / ELF64 static, PIE, and dynamic loader, POSIX syscalls, `libc.so.6` / `libm.so.6` shims, and `/dev/fb0` framebuffer output.

### Win32 / Win64 PE & DirectX (`pkg/win32`)

- PE32 / PE32+ loader with TEB / PEB, `kernel32` / `msvcrt` / `ucrtbase` / `user32` / `gdi32` / `WinHvPlatform.dll` shims.
- COM vtable dispatch and a 3D triangle rasterizer covering **DirectX 9**, **DXGI**, **DirectX 11**, and **DirectX 12** command paths.

### Linux LiveCD (planned)

- Linux LiveCD booting is on the roadmap, using a neutral, self-contained x86 web runtime (`libv86.js` + `v86.wasm`) with WasmAny's own naming. No third-party hypervisor brands or trademarks are used.

### HarmonyOS NEXT HAP / HPA (`pkg/harmony`, `web/runtime/harmony-webapp.js`)

- `.hap` / `.hpa` / `.app` archive loader and JSON5 `module.json5` parser.
- `RestoolV2` / `RestoolV1` binary `resources.index` decoder.
- ArkCompiler Panda `.abc` (`v9`–`v13+`) bytecode inspector and reactive ArkUI engine (fallback rendering for native HAPs).
- Hybrid **WebApp fast path**: HarmonyOS apps that ship a web app bundle (e.g. Podic Dictionary HAP/HPA) render and run their interactive web UI directly inside WasmAny with full browser capabilities.
- Known limitation: full native ArkTS `.abc` JIT execution is still partial; native HAPs currently use the ArkUI fallback renderer.

### Google Play & Direct AAB Install (`pkg/playstore`, `web/runtime/os-playstore.js`, `pkg/android/dex/proto_aab.go`)

- Multi-account Google Play login, AES-256-GCM encrypted credential vault, and active account switching.
- Direct `.aab` download and zero-dependency protobuf `resources.pb` → AXML / ARSC conversion so bundles install without a prebuilt APK.

## Performance: `vm.Object` Slab Arena & Tier-2 Dalvik Engine

See [perf-vm-object-design.md](perf-vm-object-design.md) for benchmark details:

- `vm.Object` header reduced to **48 B (64-bit)** / **32 B (`wasm32`)**, lock-free slab allocator pools (`pkg/android/vm/arena.go`), compact primitive/reference field slots.
- Tier-2 Dalvik hot-loop compiler (`fast_interp.go`): quickened field/new-instance ops, superinstructions, 2-level zero-copy inlining, speculative type-guard hoisting, and zero-allocation `java.lang.String` fast paths.
- Measured ~10× faster object/graph workloads and ~13× faster string operations versus the v0.5 baseline.

## Framework Compatibility Additions (v0.6.0)

- `resources.arsc` complex array resources (`ResTable_map_entry`) and sparse / offset16 type chunk parsing (`pkg/android/dex/axml.go`), including AAB protobuf arrays (`proto_aab.go`).
- Android host class hierarchy mapping (`pkg/android/vm/android_framework_hierarchy.go`) so stub classes inherit real framework parents (e.g. `TextPaint` → `Paint`).
- Broad API coverage (`pkg/android/rt/android_v06_compat.go`): `Resources.getIntArray` / `getStringArray` / `getLayout` / `getXml`, `Xml.asAttributeSet`, `AssetManager.openFd` / `AssetFileDescriptor`, `Drawable` / `ShapeDrawable` / `GradientDrawable` / `ColorDrawable`, `View` / `ViewGroup` / `ViewConfiguration` / `TextView` / `Button`, `AlertDialog.Builder` resource-id overloads, `PendingIntent`, `PackageManager` receiver/service info, `NotificationChannel`, `ContentResolver` observers, `SQLiteDatabase.beginTransactionNonExclusive`, `System.getenv`, `Appendable.append(char)`, `Character.UnicodeScript`, and more.
