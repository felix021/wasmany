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
   - Non-fragile ivar offset sliding and instance allocation (`alloc`, `init`, ARC retain/release/autorelease).
   - ObjC Blocks (`_NSConcreteStackBlock`, `_NSConcreteGlobalBlock`, `_NSConcreteMallocBlock`, `_Block_copy`) and Key-Value Coding (`valueForKey:`, `setValue:forKey:`).
5. **Framework Bridges (`frameworks/`)**:
   - **libSystem & GCD**: `malloc/calloc/free`, `memcpy/strlen`, `dispatch_async`, `dispatch_after`, `dispatch_group`, CommonCrypto (`CC_MD5`, `CC_SHA256`), zlib.
   - **SQLite**: bridges `sqlite3_*` C APIs to `libsqlite3` (CLI) or `sql.js` via `globalThis.__wasmanySQLite` (Browser Worker).
   - **Foundation & Networking**: `NSString`, `NSArray`, `NSDictionary`, `NSData`, `NSJSONSerialization`, `NSXMLParser`, `NSFileManager`, `NSUserDefaults`, `NSURLSession`.
   - **UIKit / WebKit / AVFoundation**: maintains a live `UIView` hierarchy (`UIWindow`, `UILabel`, `UIButton`, `UISegmentedControl`, `UIScrollView`, `UITextView`, `UIAlertController`, `WKWebView`, `AVPlayer`), exporting structured JSON snapshots to the browser renderer.
