#!/usr/bin/env bash
# Run the SDK-backed checks together so changes to constructors and lifecycle
# callbacks are also exercised by programmatic and XML-based views.
set -euo pipefail
cd "$(dirname "$0")/../.."

for key in WASMANY_RECYCLER_APK WASMANY_SUPPLEMENTARY_IPA WASMANY_ARKNESTED_HAP \
           WASMANY_MATERIAL_APK WASMANY_CUSTOM_LAYOUT_IPA WASMANY_FRAGMENT_APK WASMANY_NESTED_APK WASMANY_PTHREAD_SO \
           WASMANY_CROSS_LAYOUT_IPA WASMANY_ARKPERF_HAP WASMANY_ARKLIFE_HAP; do
    if [[ ! -s ${!key:-} ]]; then
        echo "Set $key to a non-empty guest artifact. See docs/mobile-compatibility-review.md" >&2
        exit 2
    fi
done

go test -count=1 ./pkg/android/elfjni ./pkg/android/rt ./pkg/ios/frameworks ./pkg/harmony
node mobile/tests/layout/browser.cjs --nested "$WASMANY_NESTED_APK"
node mobile/tests/layout/browser.cjs --fragments "$WASMANY_FRAGMENT_APK"
node mobile/tests/layout/browser.cjs --night-mode "$WASMANY_FRAGMENT_APK"
node mobile/tests/layout/browser.cjs --material "$WASMANY_MATERIAL_APK"
node mobile/tests/layout/browser.cjs --custom-layout "$WASMANY_CUSTOM_LAYOUT_IPA"
node mobile/tests/layout/browser.cjs --supplementary "$WASMANY_SUPPLEMENTARY_IPA"
node mobile/tests/layout/browser.cjs --updates "$WASMANY_RECYCLER_APK"
node mobile/tests/arknested/browser.cjs web/runtime/wasmany.wasm "$WASMANY_ARKNESTED_HAP"
node mobile/tests/layout/browser.cjs --cross-layout "$WASMANY_CROSS_LAYOUT_IPA"
node mobile/tests/memory/ark.cjs "$WASMANY_ARKLIFE_HAP" --lifecycle
node mobile/tests/memory/ark.cjs "$WASMANY_ARKPERF_HAP" --lifecycle

if [[ -n ${WASMANY_ACTIVITY_STATE_APK:-} ]]; then
  node mobile/tests/preferences/browser.cjs --activity "$WASMANY_ACTIVITY_STATE_APK"
fi
if [[ -n ${WASMANY_FILE_STORE_IPA:-} ]]; then
  node mobile/tests/preferences/browser.cjs --files "$WASMANY_FILE_STORE_IPA"
fi
if [[ -n ${WASMANY_FILE_STORE_APK:-} ]]; then
  node mobile/tests/preferences/browser.cjs --files "$WASMANY_FILE_STORE_APK"
fi
if [[ -n ${WASMANY_LAZYJNI_APK:-} && -n ${WASMANY_IOS_NIB_IPA:-} ]]; then
  node mobile/tests/loopback-http.cjs "$WASMANY_LAZYJNI_APK" "$WASMANY_IOS_NIB_IPA"
fi
if [[ -n ${WASMANY_WEBDATA_APK:-} ]]; then
  node mobile/tests/preferences/browser.cjs --webdata "$WASMANY_WEBDATA_APK"
fi
if [[ -n ${WASMANY_WEBCLIENT_APK:-} ]]; then
  node mobile/tests/preferences/browser.cjs --webclient "$WASMANY_WEBCLIENT_APK"
fi
if [[ -n ${WASMANY_WEBVIEW_APK:-} ]]; then
  node mobile/tests/preferences/browser.cjs --webview "$WASMANY_WEBVIEW_APK"
fi
if [[ -n ${WASMANY_ARKDATA_PREFS_HAP:-} ]]; then
  node mobile/tests/preferences/harmony/browser.cjs "$WASMANY_ARKDATA_PREFS_HAP"
fi
node mobile/tests/database/bridge.cjs
if [[ -n ${WASMANY_DATABASE_APK:-} ]]; then
  node mobile/tests/preferences/browser.cjs --database "$WASMANY_DATABASE_APK"
fi
if [[ -n ${WASMANY_IOS_SQLITE_IPA:-} ]]; then
  node mobile/tests/preferences/browser.cjs --database "$WASMANY_IOS_SQLITE_IPA"
fi
if [[ -n ${WASMANY_ARKFILES_HAP:-} ]]; then
  node mobile/tests/files/harmony/browser.cjs "$WASMANY_ARKFILES_HAP"
fi
if [[ -n ${WASMANY_VARIABLE_RECYCLER_APK:-} ]]; then
  node mobile/tests/recycler/variable/browser.cjs "$WASMANY_VARIABLE_RECYCLER_APK"
fi
if [[ -n ${WASMANY_IOS_TRANSFORMS_IPA:-} ]]; then
  node mobile/tests/layout/browser.cjs --transforms "$WASMANY_IOS_TRANSFORMS_IPA"
fi
if [[ -n ${WASMANY_GESTURES_HAP:-} ]]; then
  node mobile/tests/gestures/harmony/browser.cjs "$WASMANY_GESTURES_HAP"
fi
if [[ -n ${WASMANY_ACTIVITY_STACK_APK:-} ]]; then
  node mobile/tests/activity-stack/browser.cjs "$WASMANY_ACTIVITY_STACK_APK"
fi
if [[ -n ${WASMANY_IOS_NAVIGATION_IPA:-} ]]; then
  node mobile/tests/navigation/ios/browser.cjs "$WASMANY_IOS_NAVIGATION_IPA"
fi
if [[ -n ${WASMANY_ARK_NAVIGATION_HAP:-} ]]; then
  node mobile/tests/navigation/harmony/browser.cjs "$WASMANY_ARK_NAVIGATION_HAP"
fi
if [[ -n ${WASMANY_ACTIVITY_LAUNCH_APK:-} ]]; then
  node mobile/tests/activity-launch/browser.cjs "$WASMANY_ACTIVITY_LAUNCH_APK"
fi
if [[ -n ${WASMANY_IOS_TABS_IPA:-} ]]; then
  node mobile/tests/tabs/ios/browser.cjs "$WASMANY_IOS_TABS_IPA"
fi
if [[ -n ${WASMANY_ARK_STACK_HAP:-} ]]; then
  node mobile/tests/navigation/stack/browser.cjs "$WASMANY_ARK_STACK_HAP"
fi
if [[ -n ${WASMANY_ACTIVITY_MULTITASK_APK:-} ]]; then
  node mobile/tests/activity-multitask/browser.cjs "$WASMANY_ACTIVITY_MULTITASK_APK"
fi
if [[ -n ${WASMANY_IOS_DECORATION_IPA:-} ]]; then
  node mobile/tests/decoration/ios/browser.cjs "$WASMANY_IOS_DECORATION_IPA"
fi
if [[ -n ${WASMANY_ARK_ENTRY_HAP:-} ]]; then
  node mobile/tests/arkentry/browser.cjs "$WASMANY_ARK_ENTRY_HAP"
fi
if [[ -n ${WASMANY_DIALOG_APK:-} ]]; then
  node mobile/tests/dialogs/browser.cjs "$WASMANY_DIALOG_APK"
fi
if [[ -n ${WASMANY_DIALOG_IPA:-} ]]; then
  node mobile/tests/dialogs/browser.cjs "$WASMANY_DIALOG_IPA"
fi
if [[ -n ${WASMANY_IOS_FLOW_IPA:-} ]]; then
  node mobile/tests/flow/ios/browser.cjs "$WASMANY_IOS_FLOW_IPA"
fi
if [[ -n ${WASMANY_NATIVE_WINDOW_HAP:-} ]]; then
  node mobile/tests/nativewindow/browser.cjs "$WASMANY_NATIVE_WINDOW_HAP"
fi
if [[ -n ${WASMANY_IOS_NIB_IPA:-} ]]; then
  node mobile/tests/nib/ios/browser.cjs "$WASMANY_IOS_NIB_IPA"
fi
if [[ -n ${WASMANY_NATIVE_VSYNC_HAP:-} ]]; then
  node mobile/tests/nativevsync/browser.cjs "$WASMANY_NATIVE_VSYNC_HAP"
fi
if [[ -n ${WASMANY_NATIVE_XCOMPONENT_HAP:-} ]]; then
  node mobile/tests/nativexcomponent/browser.cjs "$WASMANY_NATIVE_XCOMPONENT_HAP"
fi
if [[ -n ${WASMANY_IOS_SWIFT_BRIDGE_IPA:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_IOS_SWIFT_BRIDGE_IPA" --text 'Swift bridge passed'
fi
if [[ -n ${WASMANY_IOS_SWIFT_EXECUTOR_IPA:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_IOS_SWIFT_EXECUTOR_IPA" --text 'Swift executor passed'
fi
if [[ -n ${WASMANY_IOS_SWIFT_REQUEST_IPA:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_IOS_SWIFT_REQUEST_IPA" --text 'Swift request passed'
fi
if [[ -n ${WASMANY_NESTED_RECYCLER_APK:-} ]]; then
  node mobile/tests/recycler/nested/browser.cjs "$WASMANY_NESTED_RECYCLER_APK"
fi
if [[ -n ${WASMANY_IOS_NIB_CONTROLLER_IPA:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_IOS_NIB_CONTROLLER_IPA" --click 'Check nib view' --text 'Nib view kept'
fi
if [[ -n ${WASMANY_NATIVE_RAWFILE_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_NATIVE_RAWFILE_HAP" --click 'Read rawfiles' --text 'Rawfile marker: 42'
fi
if [[ -n ${WASMANY_HILOG_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_HILOG_HAP" --text 'Native HiLog: 1'
fi
if [[ -n ${WASMANY_MATH_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_MATH_HAP" --text 'Native Math: 42'
fi
if [[ -n ${WASMANY_NATIVE_LIBC_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_NATIVE_LIBC_HAP" --text 'Libc memory and strings passed'
fi
if [[ -n ${WASMANY_NAPI_BINARY_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_NAPI_BINARY_HAP" --text 'Shared typed array: 4660'
fi
if [[ -n ${WASMANY_NATIVE_UV_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_NATIVE_UV_HAP" --click 'Send async' --text 'Environment loop: 21'
fi
if [[ -n ${WASMANY_NATIVE_SCOPE_HAP:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_NATIVE_SCOPE_HAP" --text 'Native Scope: 42'
fi
if [[ -n ${WASMANY_NATIVE_EGL_HAP:-} ]]; then
  node mobile/tests/nativeegl/browser.cjs "$WASMANY_NATIVE_EGL_HAP"
fi
if [[ -n ${WASMANY_GRID_RECYCLER_APK:-} ]]; then
  node mobile/tests/recycler/grid/browser.cjs "$WASMANY_GRID_RECYCLER_APK"
fi
if [[ -n ${WASMANY_IOS_LAYOUT_PRIORITY_IPA:-} ]]; then
  node mobile/tests/layout-priority/browser.cjs "$WASMANY_IOS_LAYOUT_PRIORITY_IPA"
fi
if [[ -n ${WASMANY_IOS_LAYOUT_BASELINE_IPA:-} ]]; then
  node mobile/tests/layout-baseline/browser.cjs "$WASMANY_IOS_LAYOUT_BASELINE_IPA"
fi
if [[ -n ${WASMANY_NATIVE_PIXELMAP_HAP:-} ]]; then
  node mobile/tests/nativepixelmap/browser.cjs "$WASMANY_NATIVE_PIXELMAP_HAP"
fi
if [[ -n ${WASMANY_INPUT_EVENTS_APK:-} ]]; then
  node mobile/tests/input-events/browser.cjs "$WASMANY_INPUT_EVENTS_APK"
fi
if [[ -n ${WASMANY_IOS_STACK_BASELINE_IPA:-} ]]; then
  node mobile/tests/stack-baseline/browser.cjs "$WASMANY_IOS_STACK_BASELINE_IPA"
fi
if [[ -n ${WASMANY_NATIVE_PIXEL_BRIDGE_HAP:-} ]]; then
  node mobile/tests/nativepixelbridge/browser.cjs "$WASMANY_NATIVE_PIXEL_BRIDGE_HAP"
fi
if [[ -n ${WASMANY_TEXT_RANGE_APK:-} ]]; then
  node mobile/tests/offline-screen.cjs "$WASMANY_TEXT_RANGE_APK" --text 'UTF-16 ranges passed'
  node mobile/tests/offline-screen.cjs "$WASMANY_TEXT_RANGE_APK" --click Measure --text 'Dimensions passed'
fi
if [[ -n ${WASMANY_PATH_OPS_APK:-} ]]; then
  node mobile/tests/path-ops/browser.cjs "$WASMANY_PATH_OPS_APK"
fi
if [[ -n ${WASMANY_IOS_STACK_SPACING_IPA:-} ]]; then
  node mobile/tests/stack-spacing/browser.cjs "$WASMANY_IOS_STACK_SPACING_IPA"
fi
if [[ -n ${WASMANY_NATIVE_PTHREAD_HAP:-} ]]; then
  node mobile/tests/nativepthread/browser.cjs "$WASMANY_NATIVE_PTHREAD_HAP"
fi
if [[ -n ${WASMANY_FRAME_CALLBACKS_APK:-} ]]; then
  node mobile/tests/frame-callbacks/browser.cjs "$WASMANY_FRAME_CALLBACKS_APK"
fi
if [[ -n ${WASMANY_LOCAL_SERVICE_APK:-} ]]; then
  node mobile/tests/local-service/browser.cjs "$WASMANY_LOCAL_SERVICE_APK"
fi
if [[ -n ${WASMANY_IOS_SCROLL_VIEW_IPA:-} ]]; then
  node mobile/tests/scroll-view/browser.cjs "$WASMANY_IOS_SCROLL_VIEW_IPA"
fi
