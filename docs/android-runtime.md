# Android Multi-DEX / Dalvik & ARM64 ELF/JNI Runtime Internals

The Android engine (`pkg/android/`) executes both pure Java/Kotlin `.apk` packages and hybrid/native APKs shipping `lib/arm64-v8a/*.so` libraries (including Rust / Tauri 2.0 / JNI apps) directly in Go / WebAssembly without booting an Android OS image.

## Boot Pipeline

1. **APK Unpack & Auto-Discovery (`rt/env.go`, `dex/axml.go`)**:
   - Extracts all `classes*.dex` files in order (`classes.dex`, `classes2.dex`, ...), assets (`assets/**`), and native shared libraries (`lib/arm64-v8a/*.so`).
   - Decodes `resources.arsc` (`dex.ParseARSC`) for string, color, drawable, attribute, ID, and layout resource lookup, including complex array resources (`ResTable_map_entry`) and sparse / offset16 type chunks. AAB packages convert protobuf `resources.pb` via `dex.ParseProtoResources`.
   - Host framework class hierarchy (`pkg/android/vm/android_framework_hierarchy.go`) restores superclass links (`TextPaint` → `Paint`, `ShapeDrawable` → `Drawable`, etc.) for host stubs so inherited native overrides resolve correctly.
   - Parses `AndroidManifest.xml` (`dex.ParseAXML`) to auto-discover `package`, custom `Application` (`android:name`), and the `MAIN` + `LAUNCHER` `Activity`.

2. **Dalvik Register VM (`vm/`)**:
   - Implements the Dalvik bytecode instruction set (~220 opcodes: moves, arithmetic, wide/64-bit ops, arrays, virtual/super/direct/static/interface invokes, `filled-new-array`, `packed-switch`, `sparse-switch`, `check-cast`, `instance-of`, `throw`).
   - Structured `try/catch` unwinding with captured stack trace frames.
   - Lazy `<clinit>` class initialization and `RegisterOverride` hooks for selective acceleration.
   - Cooperative `MainQueue` and `BgQueue` event loops driven by `Handler` / `Looper` / `ExecutorService`.

3. **JDK & Android Framework Bridges (`rt/`)**:
   - **JDK Core & Crypto**: `Object`, `Class` + reflection, `String` / `StringBuilder`, `sun.misc.Unsafe` (including typed array/float/double access for Protobuf), collections (`ArrayList`, `HashMap`, `ConcurrentHashMap`, `AbstractList` DEX-subclass delegation), `java.io` / `java.nio` backed by in-memory VFS, `javax.crypto.Cipher` (`AES/GCM`, `AES/ECB`, `AES/CTR`, `AES/CBC` — sufficient for Google Tink `EncryptedSharedPreferences`), `org.json`, and `XmlPullParser`.
   - **v0.6.1 compatibility layer (`rt/android_v07_compat.go`)** adds NIO buffers, channels and charset conversion. APK mounting keeps `META-INF/services/` declarations for Java service discovery.
   - **Earlier compatibility layer (`rt/android_v06_compat.go`)**: `Resources` arrays / integers / `ColorStateList` / `getLayout` XML parser, `AssetManager.openFd` / `AssetFileDescriptor`, Drawable hierarchy (`mutate`, `setTint`, `ShapeDrawable.getPaint`, `GradientDrawable`), `Paint` common methods, `View` / `ViewGroup` / `ViewConfiguration` / `TextView` missing APIs, `AlertDialog.Builder` resource-id overloads, `PendingIntent`, `NotificationChannel`, `ContentObserver`, `System.getenv`, `Character.UnicodeScript`, and SQLite / ActivityManager helpers.
   - **Dalvik VM performance (`vm/object_alloc.go`, `fast_interp.go`)**: independently allocated Java objects, direct primitive/reference field slot quickening, Tier-2 hot-loop execution (`runTier2Hot`), 2-level zero-copy argument substitution inlining, speculative type-guard hoisting, and zero-allocation `java.lang.String` fast paths.
   - **SQLite (`SQLiteOpenHelper` / `SQLiteDatabase` / `Cursor`)**: backed by `sql.js` in the browser Worker (and native `sqlite3` in CLI).
   - **UI, AppCompat & Interactive WebView**: `LayoutInflater` inflates binary `AXML` layouts (including `<include>` expansion), `Window` manages a `DecorView` with `android.R.id.content`, `TypedArray` resolves real resource attribute names for `AppCompatActivity`, and `WebView` supports bidirectional IPC (`@JavascriptInterface` with sync getter snapshotting, `shouldInterceptRequest`, `evaluateJavascript`, `loadUrl("javascript:...")`) hosted in an opaque-origin sandboxed browser `<iframe srcdoc>` (`web/app.js`).

4. **ARM64 Native `.so` Loader & JNI Bridge (`pkg/android/elfjni/`)**:
   - **64-bit ELF Loader (`elf.go`, `runtime.go`)**: parses `ET_DYN` shared objects, maps `PT_LOAD` segments into WasmAny's AArch64 address space (`pkg/ios/mem`), resolves `R_AARCH64_RELATIVE` / `GLOB_DAT` / `JUMP_SLOT` / `ABS64` / `TLS_DTPMOD64` / `TLS_DTPREL64` / `TLS_TPREL64` relocations, executes `.init_array`, and invokes `JNI_OnLoad`.
   - **Bionic libc, Threads & Async I/O (`bionic.go`, `net.go`, `net_wasm.go`)**: implements memory allocation, `pthread` creation (each guest thread runs in its own Go goroutine with an isolated `*arm64.CPU` and TLS block), `futex` wait/wake, `pipe`/`eventfd`/`epoll`/`poll`/`ALooper` (per-thread), `getrandom`, `getauxval` (baseline ARMv8.0 `FP|ASIMD`), VFS file syscalls, and full POSIX TCP + UDP sockets (`socket`, `connect`, `bind`, `listen`, `accept`/`accept4`, `send`/`recv`/`sendto`/`recvfrom`/`sendmsg`/`recvmsg`, `getaddrinfo`).
   - **Pooled `JavaBridge` JNI Execution (`jni.go`)**: bridges `Java_*` symbols and `RegisterNatives` between Dalvik and AArch64. After boot, `@JavascriptInterface` JNI calls execute on pooled worker `*arm64.CPU`s so synchronous native IPC (such as Tauri/wry `MainPipe` commands) can communicate with the main-thread `ALooper` without deadlocking.
   - **Networking & Loopback**: loopback TCP/UDP sockets route locally inside the browser via `BroadcastChannel("wasmany-loopback-v1")` (never touching the server); external TCP/UDP sockets relay over `/api/net?proto=tcp|udp` subject to `wasmany-server`'s `NetPolicy`.

Set `WASMANY_DBG_TRACE=1` when running the native CLI to log invalid guest heap frees, including the calling thread and return address.
