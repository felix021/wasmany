#!/usr/bin/env bash
# Build self-contained WasmAny Android APK (runs BOTH .ipa and .apk directly offline on Android).
# Requires: Go 1.24+, JDK 17+, Android SDK (build-tools + platforms/android-34).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
MOD_DIR="$ROOT/mobile/android"
GO_BIN="${GO:-go}"

# Auto-detect Android SDK
SDK="${ANDROID_SDK_ROOT:-${ANDROID_HOME:-}}"
if [ -z "$SDK" ]; then
  for d in "$HOME/Android/Sdk" "$HOME/android-sdk" /opt/android-sdk; do
    if [ -d "$d/platforms" ] && [ -d "$d/build-tools" ]; then
      SDK="$d"
      break
    fi
  done
fi
[ -n "$SDK" ] || { echo "ERROR: Android SDK not found. Set ANDROID_SDK_ROOT." >&2; exit 1; }

BT_VER="$(ls -1 "$SDK/build-tools" | sort -V | tail -n 1)"
PLAT_VER="$(ls -1 "$SDK/platforms" | sort -V | tail -n 1)"
AAPT2="$SDK/build-tools/$BT_VER/aapt2"
D8="$SDK/build-tools/$BT_VER/d8"
ZIPALIGN="$SDK/build-tools/$BT_VER/zipalign"
APKSIGNER="$SDK/build-tools/$BT_VER/apksigner"
ANDROID_JAR="$SDK/platforms/$PLAT_VER/android.jar"

echo "==> Using Android SDK: $SDK (build-tools=$BT_VER, platform=$PLAT_VER)"

# 1. Ensure platform-split Wasm runtimes are up to date
cd "$ROOT"
if [ ! -f web/runtime/wasmany.wasm.gz ] || [ ! -f web/runtime/wasmany-android.wasm.gz ] || [ ! -f web/runtime/wasmany-ios.wasm.gz ]; then
  echo "==> Building platform-split Wasm runtimes..."
  make GO="$GO_BIN" build-wasm
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/wasmany-apk.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

# 2. Cross-compile native Go embedded server for arm64-v8a & x86_64
echo "==> Compiling native Go local engine (arm64-v8a & x86_64)..."
mkdir -p "$WORK/apk-extra/lib/arm64-v8a" "$WORK/apk-extra/lib/x86_64"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 "$GO_BIN" build -ldflags="-s -w" \
  -o "$WORK/apk-extra/lib/arm64-v8a/libwasmany_server.so" ./cmd/wasmany-mobile-android
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "$GO_BIN" build -ldflags="-s -w" \
  -o "$WORK/apk-extra/lib/x86_64/libwasmany_server.so" ./cmd/wasmany-mobile-android

# 3. Stage web assets (ship pre-gzipped .wasm.gz only to keep APK compact!)
echo "==> Staging web/ + split Wasm + C++ DBT core assets..."
mkdir -p "$WORK/assets/web/runtime"
cp web/index.html web/styles.css web/app.js web/worker.js web/webview-frame.html web/version.js "$WORK/assets/web/"
cp web/runtime/wasm_exec.js web/runtime/sql-wasm.js web/runtime/sqlite-bridge.js \
   web/runtime/arm64-engine.js web/runtime/gpu-webgl2.js web/runtime/gpu-canvas2d.js \
   web/runtime/audio-bridge.js web/runtime/hw-panel.js web/runtime/os-wm.js web/runtime/os-fs.js \
   web/runtime/os-tailscale.js web/runtime/os-browser.js web/runtime/os-terminal.js web/runtime/os-help.js \
   web/runtime/os-agent.js web/runtime/harmony-webapp.js web/runtime/os-multiplatform.js web/runtime/os-playstore.js \
   web/runtime/sql-wasm.wasm.gz web/runtime/arm64_core.wasm.gz web/runtime/wasmany-android.wasm.gz \
   web/runtime/wasmany-ios.wasm.gz web/runtime/wasmany.wasm.gz "$WORK/assets/web/runtime/"
if [ -f web/runtime/dalvik-engine.js ]; then cp web/runtime/dalvik-engine.js "$WORK/assets/web/runtime/"; fi
if [ -f web/runtime/dalvik_core.wasm.gz ]; then cp web/runtime/dalvik_core.wasm.gz "$WORK/assets/web/runtime/"; fi
if [ -d web/runtime/shells ]; then cp -R web/runtime/shells "$WORK/assets/web/runtime/"; fi

# 4. Compile Android resources & link base APK via aapt2
echo "==> Compiling Android resources (aapt2)..."
mkdir -p "$WORK/res-flat" "$WORK/gen" "$WORK/classes" "$WORK/dex"
"$AAPT2" compile --dir "$MOD_DIR/res" -o "$WORK/res-flat/res.zip"
"$AAPT2" link \
  -I "$ANDROID_JAR" \
  --manifest "$MOD_DIR/AndroidManifest.xml" \
  -A "$WORK/assets" \
  --java "$WORK/gen" \
  --min-sdk-version 26 \
  --target-sdk-version 34 \
  -o "$WORK/base-unaligned.apk" \
  "$WORK/res-flat/res.zip"

# 5. Compile Java -> classes -> DEX (d8)
echo "==> Compiling MainActivity.java -> classes.dex..."
JAVA_FILES=("$MOD_DIR/src/app/wasmany/mobile/MainActivity.java")
while IFS= read -r rf; do JAVA_FILES+=("$rf"); done < <(find "$WORK/gen" -name '*.java')
javac --release 11 -classpath "$ANDROID_JAR" -d "$WORK/classes" "${JAVA_FILES[@]}"
"$D8" --min-api 26 --lib "$ANDROID_JAR" --output "$WORK/dex" $(find "$WORK/classes" -name '*.class')

# 6. Inject classes.dex & native lib/*.so into APK (keep .so uncompressed for Android direct extraction/mapping)
cp "$WORK/dex/classes.dex" "$WORK/apk-extra/classes.dex"
(cd "$WORK/apk-extra" && zip -q -0 -r "$WORK/base-unaligned.apk" classes.dex lib/)

# 7. Zipalign + Sign (auto-generate local debug keystore if KEYSTORE not set)
KEYSTORE="${KEYSTORE:-$HOME/.android/wasmany-debug.jks}"
KS_PASS="${KS_PASS:-android}"
KS_ALIAS="${KS_ALIAS:-wasmany}"
if [ ! -f "$KEYSTORE" ]; then
  mkdir -p "$(dirname "$KEYSTORE")"
  keytool -genkeypair -v -keystore "$KEYSTORE" -storepass "$KS_PASS" -keypass "$KS_PASS" \
    -alias "$KS_ALIAS" -keyalg RSA -keysize 2048 -validity 10000 \
    -dname "CN=WasmAny Debug, OU=Mobile, O=WasmAny, C=US" >/dev/null 2>&1
fi

mkdir -p "$ROOT/dist"
OUT_APK="$ROOT/dist/wasmany-android.apk"
"$ZIPALIGN" -f -p 4 "$WORK/base-unaligned.apk" "$WORK/aligned.apk"
"$APKSIGNER" sign \
  --ks "$KEYSTORE" \
  --ks-key-alias "$KS_ALIAS" \
  --ks-pass "pass:$KS_PASS" \
  --key-pass "pass:$KS_PASS" \
  --out "$OUT_APK" \
  "$WORK/aligned.apk"

"$APKSIGNER" verify --verbose "$OUT_APK" | head -n 6
echo "==> Built: $OUT_APK ($(du -h "$OUT_APK" | cut -f1))"
