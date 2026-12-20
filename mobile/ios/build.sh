#!/usr/bin/env bash
# Build self-contained WasmAny iOS IPA (runs BOTH .apk and .ipa directly offline on iOS).
# Works directly on Linux x86_64 via xtool's Darwin SDK + clang + ld64.lld (no macOS required),
# as well as natively on macOS with Xcode Command Line Tools.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
IOS_DIR="$ROOT/mobile/ios"
GO_BIN="${GO:-go}"

if [ -f "$HOME/.local/share/swiftly/env.sh" ]; then
  # shellcheck disable=SC1091
  . "$HOME/.local/share/swiftly/env.sh"
fi

# 1. Ensure platform-split Wasm runtimes are up to date
cd "$ROOT"
if [ ! -f web/runtime/wasmany.wasm.gz ] || [ ! -f web/runtime/wasmany-android.wasm.gz ] || [ ! -f web/runtime/wasmany-ios.wasm.gz ]; then
  echo "==> Building platform-split Wasm runtimes..."
  make GO="$GO_BIN" build-wasm
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/wasmany-ipa.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

# 2. Cross-compile Go embedded server as iOS ARM64 static archive (libwasmany_ios.a)
mkdir -p "$IOS_DIR/Vendor"
IOS_PLATFORM="${IOS_PLATFORM:-iphoneos}"
if [ "$(uname -s)" = "Darwin" ]; then
  IOS_SDK="$(xcrun --sdk "$IOS_PLATFORM" --show-sdk-path)"
  CLANG_BIN="$(xcrun --sdk "$IOS_PLATFORM" --find clang)"
  if [ "$IOS_PLATFORM" = "iphonesimulator" ]; then
    IOS_TARGET="arm64-apple-ios16.0-simulator"
  else
    IOS_TARGET="arm64-apple-ios16.0"
  fi
else
  DARWIN_SDK="${DARWIN_SDK:-$HOME/.swiftpm/swift-sdks/darwin.artifactbundle}"
  IOS_SDK="${IOS_SDK:-$DARWIN_SDK/Developer/Platforms/iPhoneOS.platform/Developer/SDKs/iPhoneOS.sdk}"
  LD64_LLD="${LD64_LLD:-$DARWIN_SDK/toolset/bin/ld64.lld}"
  IOS_TARGET=arm64-apple-ios16.0
  [ -d "$IOS_SDK" ] || { echo "ERROR: iPhoneOS.sdk not found at $IOS_SDK" >&2; exit 1; }
  [ -x "$LD64_LLD" ] || { echo "ERROR: Darwin ld64.lld not found at $LD64_LLD" >&2; exit 1; }
  runtimes=("$IOS_SDK"/usr/lib/clang/*/lib/darwin/libclang_rt.ios.a)
  IOS_RUNTIME="${IOS_RUNTIME:-${runtimes[-1]}}"
  [ -f "$IOS_RUNTIME" ] || { echo "ERROR: set IOS_RUNTIME to libclang_rt.ios.a" >&2; exit 1; }
  # Some toolchain shims exit successfully without producing an object.
  for cc in "${CLANG_BIN:-}" "$HOME"/.local/share/swiftly/toolchains/*/usr/bin/clang "$(command -v clang || true)"; do
    [ -x "$cc" ] || continue
    if echo '#import <UIKit/UIKit.h>' | "$cc" -target "$IOS_TARGET" -isysroot "$IOS_SDK" \
        -fobjc-arc -x objective-c -c - -o "$WORK/probe.o" && [ -s "$WORK/probe.o" ]; then
      CLANG_BIN="$cc"
      break
    fi
  done
  [ -s "$WORK/probe.o" ] || { echo "ERROR: set CLANG_BIN to a clang capable of compiling UIKit for $IOS_TARGET" >&2; exit 1; }
fi

IOS_CC="${IOS_CC:-$WORK/ios-clang}"
if [ "$IOS_CC" = "$WORK/ios-clang" ]; then
  cat > "$IOS_CC" <<EOF
#!/usr/bin/env bash
exec "$CLANG_BIN" -target "$IOS_TARGET" -isysroot "$IOS_SDK" "\$@"
EOF
  chmod +x "$IOS_CC"
fi
[ -x "$IOS_CC" ] || { echo "ERROR: IOS_CC is not executable: $IOS_CC" >&2; exit 1; }

echo "==> Compiling Go iOS ARM64 static library ($IOS_PLATFORM -> libwasmany_ios.a)..."
GOOS=ios GOARCH=arm64 CGO_ENABLED=1 CC="$IOS_CC" CXX="$IOS_CC" \
  "$GO_BIN" build -buildmode=c-archive -ldflags="-s -w" \
  -o "$IOS_DIR/Vendor/libwasmany_ios.a" ./cmd/wasmany-mobile-ios

# 3. Compile ObjC UIKit/WKWebView shell & link with libwasmany_ios.a -> ARM64 Mach-O binary
echo "==> Compiling & linking WasmAny ARM64 Mach-O executable ($IOS_PLATFORM)..."
APP_DIR="$WORK/Payload/WasmAny.app"
mkdir -p "$APP_DIR/web/runtime"

if [ "$(uname -s)" = "Darwin" ]; then
  "$CLANG_BIN" -target "$IOS_TARGET" -isysroot "$IOS_SDK" \
    -fobjc-arc -O2 \
    -I "$IOS_DIR/Sources/CWasmAnyCore/include" \
    "$IOS_DIR/Sources/WasmAnyObjC/main.m" \
    "$IOS_DIR/Vendor/libwasmany_ios.a" \
    -framework UIKit -framework WebKit -framework Foundation -framework CoreGraphics \
    -framework CoreMotion -framework CoreLocation -framework Security -framework CoreFoundation -lresolv \
    -o "$APP_DIR/WasmAny"
else
  "$CLANG_BIN" -target "$IOS_TARGET" -isysroot "$IOS_SDK" \
    -fobjc-arc -O2 -c \
    -I "$IOS_DIR/Sources/CWasmAnyCore/include" \
    "$IOS_DIR/Sources/WasmAnyObjC/main.m" \
    -o "$WORK/main.o"

  "$LD64_LLD" \
    -arch arm64 \
    -platform_version ios 16.0.0 26.5 \
    -syslibroot "$IOS_SDK" \
    -F"$IOS_SDK/System/Library/Frameworks" \
    -L"$IOS_SDK/usr/lib" \
    -ObjC -dead_strip \
    "$WORK/main.o" \
    "$IOS_DIR/Vendor/libwasmany_ios.a" \
    -framework UIKit -framework WebKit -framework Foundation -framework CoreGraphics \
    -framework CoreMotion -framework CoreLocation -framework Security -framework CoreFoundation -lobjc -lSystem -lresolv -lc++ "$IOS_RUNTIME" \
    -o "$APP_DIR/WasmAny"
fi
chmod 0755 "$APP_DIR/WasmAny"

# 4. Assemble WasmAny.app bundle metadata & embedded web/ + wasmany.wasm.gz + arm64_core.wasm.gz
cp "$IOS_DIR/Info.plist" "$APP_DIR/Info.plist"
printf 'APPL????' > "$APP_DIR/PkgInfo"
cp "$ROOT/web/index.html" "$ROOT/web/styles.css" "$ROOT/web/app.js" \
   "$ROOT/web/worker.js" "$ROOT/web/webview-frame.html" "$ROOT/web/version.js" "$APP_DIR/web/"
cp "$ROOT/web/runtime/wasm_exec.js" "$ROOT/web/runtime/sql-wasm.js" \
   "$ROOT/web/runtime/sqlite-bridge.js" "$ROOT/web/runtime/arm64-engine.js" \
   "$ROOT/web/runtime/gpu-webgl2.js" "$ROOT/web/runtime/gpu-canvas2d.js" \
   "$ROOT/web/runtime/audio-bridge.js" "$ROOT/web/runtime/hw-panel.js" \
   "$ROOT/web/runtime/os-wm.js" "$ROOT/web/runtime/os-fs.js" \
   "$ROOT/web/runtime/os-tailscale.js" "$ROOT/web/runtime/os-browser.js" "$ROOT/web/runtime/os-terminal.js" "$ROOT/web/runtime/os-help.js" \
   "$ROOT/web/runtime/os-agent.js" "$ROOT/web/runtime/harmony-webapp.js" "$ROOT/web/runtime/os-multiplatform.js" "$ROOT/web/runtime/os-playstore.js" \
   "$ROOT/web/runtime/sql-wasm.wasm.gz" "$ROOT/web/runtime/arm64_core.wasm.gz" \
   "$ROOT/web/runtime/wasmany-android.wasm.gz" "$ROOT/web/runtime/wasmany-ios.wasm.gz" "$ROOT/web/runtime/wasmany.wasm.gz" \
   "$APP_DIR/web/runtime/"
if [ -f "$ROOT/web/runtime/dalvik-engine.js" ]; then cp "$ROOT/web/runtime/dalvik-engine.js" "$APP_DIR/web/runtime/"; fi
if [ -f "$ROOT/web/runtime/dalvik_core.wasm.gz" ]; then cp "$ROOT/web/runtime/dalvik_core.wasm.gz" "$APP_DIR/web/runtime/"; fi
if [ -d "$ROOT/web/runtime/shells" ]; then cp -R "$ROOT/web/runtime/shells" "$APP_DIR/web/runtime/"; fi

# 5. Output Simulator .app or unsigned/resignable IPA
mkdir -p "$ROOT/dist"
if [ "$IOS_PLATFORM" = "iphonesimulator" ]; then
  OUT_APP="$ROOT/dist/WasmAny-sim.app"
  rm -rf "$OUT_APP"
  cp -R "$APP_DIR" "$OUT_APP"
  codesign --force --sign - "$OUT_APP" >/dev/null 2>&1 || true
  file "$OUT_APP/WasmAny"
  echo "==> Built Simulator app: $OUT_APP ($(du -sh "$OUT_APP" | cut -f1))"
else
  OUT_IPA="$ROOT/dist/wasmany-ios.ipa"
  rm -f "$OUT_IPA"
  (cd "$WORK" && zip -qr "$OUT_IPA" Payload)
  file "$APP_DIR/WasmAny"
  echo "==> Built: $OUT_IPA ($(du -h "$OUT_IPA" | cut -f1))"
  echo "    (Unsigned IPA — install/sign via xtool install, AltStore, SideStore, TrollStore, or rcodesign)"
fi
