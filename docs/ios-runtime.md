# iOS ARM64 Runtime Internals

The iOS engine (`pkg/ios/`) executes 64-bit ARM64 iOS `.ipa` applications directly in Go / WebAssembly.

## Boot Pipeline

1. **IPA Unpack & VFS Mount (`frameworks/vfs.go`)**:
   Extracts `Payload/<App>.app/` into an in-memory virtual filesystem, reads `Info.plist` for bundle metadata and executable name, and locates the main Mach-O binary.
2. **Mach-O 64-bit Loading (`macho/macho.go`)**:
   Maps `__TEXT`, `__DATA_CONST`, `__DATA`, and `__DATA_DIRTY` segments into guest virtual memory (`pkg/ios/mem`), applies chained fixups / dyld rebases and binds, and parses Objective-C metadata sections (`__objc_classlist`, `__objc_catlist`, `__objc_selrefs`, `__objc_protolist`, `__objc_ivar`).
3. **AArch64 Interpreter (`arm64/`)**:
   Executes guest ARM64 instructions with full 64-bit general-purpose registers (`X0`–`X30`, `SP`, `PC`, `NZCV`) and SIMD/floating-point registers (`V0`–`V31`). External C/ObjC symbols resolve to stub addresses that trap cleanly into Go host handlers.
4. **Objective-C Runtime (`objc/`)**:
   - Dynamic dispatch via `objc_msgSend` / `objc_msgSendSuper2` with class hierarchy lookup and `+initialize` lazy invocation.
   - Non-fragile ivar offset sliding, instance allocation and partial retain/release tracking. Autorelease pools and full ARC semantics remain incomplete.
   - ObjC Blocks (`_NSConcreteStackBlock`, `_NSConcreteGlobalBlock`, `_NSConcreteMallocBlock`, `_Block_copy`) and Key-Value Coding (`valueForKey:`, `setValue:forKey:`).
5. **Framework Bridges (`frameworks/`)**:
   - **libSystem & GCD**: `malloc/calloc/free`, `memcpy/strlen`, `dispatch_async`, `dispatch_after`, `dispatch_group`, CommonCrypto (`CC_MD5`, `CC_SHA256`), zlib.
   - **SQLite**: bridges `sqlite3_*` C APIs to `libsqlite3` (CLI) or `sql.js` via `globalThis.__wasmanySQLite` (Browser Worker).
   - **Foundation & Networking**: `NSString`, `NSArray`, `NSDictionary`, `NSData`, `NSJSONSerialization`, `NSXMLParser`, `NSFileManager`, `NSUserDefaults`, `NSURLSession`.
   - **UIKit / WebKit / AVFoundation**: maintains a live `UIView` hierarchy (`UIWindow`, `UILabel`, `UIButton`, `UISegmentedControl`, `UIScrollView`, `UITextView`, `UIAlertController`, `WKWebView`, `AVPlayer`), exporting structured JSON snapshots to the browser renderer.

## UIKit navigation memory

The guest and the host both keep references to UIKit objects. A popped controller can still be owned by an application through an ivar, an associated object, an array or a timer. The runtime lets the guest handle its return value before checking reachability. At a completed input boundary, after at least 16 removals, it traces eligible objects created after launch. The roots include the launch objects, UIKit state, CPU registers, aligned guest pointers in mapped data and live allocations, and explicit retains. Only recognized UIKit and Foundation data types participate in reclamation.

The scan skips sessions with additional guest threads, opaque callback state or unsupported object graphs. It defers while dispatch work or a touch is pending. Controllers with guest deallocators stay pinned. Exposed view, controller and bar button addresses are retired to prevent delayed input from targeting a new object at the same address. This leaves some guest address space in use. Other collected allocations return to the guest allocator. The collector assumes ordinary aligned pointers and does not decode custom pointer representations.

Set `WASMANY_TASKS_IPA` to the SDK-built tasks IPA and run `go test -count=1 -run '^TestSDKTask' ./pkg/ios/frameworks` to check both reclamation and later reuse of an application-owned controller. The browser test accepts `WASMANY_NAV_CYCLES` and `WASMANY_NAV_MAX_GROWTH_MIB`. The latter limits the increase in linear memory capacity after three warm-up cycles. Capacity includes allocator slack and does not directly measure live objects.
