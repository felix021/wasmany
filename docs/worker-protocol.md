# Web Worker RPC & UI Snapshot Protocol

Each app instance runs inside its own dedicated Web Worker (`web/worker.js`) so multiple `.ipa` and `.apk` apps operate concurrently without blocking the browser UI thread.

## Main Thread → Worker Messages

Request-response commands include a numeric `reqId` and receive `{ type: "resp", reqId, ok, data | error }`.

| Command | Payload | Result |
|---|---|---|
| `boot` | `{ runtimeBase, bytes: ArrayBuffer, options }` | Unified UI snapshot JSON string |
| `readWebAsset` | `{url: string}` | Android only. Returns a transferred ArrayBuffer for a packaged file under `file:///android_asset/`, or null for a missing, invalid or oversized entry. The limit is 32 MiB per entry. Studio can also read these assets from its copy of the APK and splits while the Worker is busy. The last matching split wins. Both paths check sizes and CRCs. |
| `saveActivityState` | `{}` | Android Activity stack state as a transferable Uint8Array. Send it to a fresh Worker in `boot.options.activityState` with the same APK and splits. |
| `tapView` | `{ id: number, path?: number }` | Updated UI snapshot JSON. For iOS cells, send the current `tableRow` as `path`. For Android ListView, send the nearest row’s `rowToken` as `path`, including for nested controls. Missing or stale tokens on these Android rows reject the tap. |
| `key` | `{ action, keyCode, metaState?, repeatCount?, snapshot? }` | Android uses Android hardware key codes and modifier bits. Action 0 is down and 1 is up. Set `snapshot` to true for the updated Java view hierarchy. GPU stages omit `reqId` and `snapshot` for asynchronous input. Text composition stays on the editor path. |
| `setViewText` | `{ id: number, text: string, rowToken?: number, phase?: string }` | For Android use the token from the original ListView row so delayed edits cannot affect a different item after recycling. For UIKit, use the field pointer and `focus`, `change` (default), `return` or `blur`. A change supplies the full text, including empty strings. The returned snapshot reflects delegate acceptance or rejection. |
| `navigateBack` | `{}` | Android dispatches Back to the foreground Activity. iOS pops the top controller of the visible navigation stack. Use `canGoBack` in the platform snapshot to show the host control. For ArkUI use `harmonyAction` with `router:back` and pending edits so the page can intercept the request. |
| `scrollViewBy` | `{ id: number, dx: number, dy: number }` | Android snapshot after the guest view processes a relative scroll in display pixels. Send the delta to the innermost attached, enabled `scrollable` view. Android passes unused vertical movement to its scroll parent. Nested frames may include `clip`, the pixel insets in left, top, right, bottom order relative to the child's own frame. |
| `scrollTable` | `{ id: number, y: number }` | iOS snapshot after moving a table or collection. The legacy `y` argument is the offset in points along the scrolling axis. `tableHeight` is the content length on that axis and `tableOffset` is the current offset. Collections set `collection` and horizontal layouts set `tableHorizontal`. Child coordinates are content-relative. An unsolicited `ui` message may deliver the same snapshot before the reply. Both paths preserve the scroll container when only its children, extent and offset change. |
| `selectSegment` | `{ id: number, index: number }` | Updated UI snapshot JSON (iOS `UISegmentedControl`) |
| `tapDialog` | `{ index: number, dialogId?: number, inputs?: string[], inputText?: string }` | Updated UI snapshot JSON (iOS Alert / Android Dialog) |
| `setClipboard` | `{ text: string }` | `null` |
| `videoEnded` | `{}` | Updated UI snapshot JSON (notifies guest playback completion) |
| `dismissOverlay` | `{}` | Updated UI snapshot JSON (closes presented fullscreen overlay/Activity) |
| `setBackgrounded` | `{ hidden: boolean, edits?: [string, string][] }` | Mobile visibility transition. Send pending ArkUI input edits when hiding. Returns the JSON string `{}` for hide and unchanged state, or a fresh UI snapshot on resume. |
| `tickTimers` | `{}` | Updated UI snapshot JSON (advances guest runloop / `ALooper` / queues) |
| `readVfsFile` | `{ path: string }` | Transferable `ArrayBuffer` (or `null`) |
| `readLocalHTTP` | `{ url, method?, headersJSON?, body?: Uint8Array, redirect? }` | `{ status, statusText, mime, headersJSON, bytes, url, redirected }` from a browser-local TCP listener or `{ manual: true }` for a filtered redirect |
| `readWebResource` | `{ viewId: number, revision: number, url: string, method?: string, headersJSON?: string, allowCookies?: boolean }` | `{ status, mime, headersJSON, bytes }` with a transferred Uint8Array, or `null` if unhandled or stale |
| `webInterceptRequest` | `{ url: string, method?: string, headersJSON?: string, bodyBase64?: string }` | JSON string containing `handled`, `status`, `mime`, `headers` and `bodyBase64` for the active virtual origin |
| `webEvaluationResult` | `{ viewId: number, revision: number, request: number, value: string }` | Whether an Android callback for that document accepted the JSON result |
| `webCallJSInterface` | `{ iface: string, method: string, argsJSON: string, viewId?: number, revision?: number }` | Serialized return value from an Android JavaScript interface or iOS message handler |
| `harmonyAction` | `{ action, value, edits?: [string, string][] }` | Apply pending form edits in order, then dispatch the action and return one snapshot. For self-drawn editors, use `ime:<inputSession>:insertText` with committed text or `ime:<inputSession>:deleteLeft` / `deleteRight` for one deletion. A windowed ArkUI List receives its first visible index as a decimal string through its `action`. The snapshot supplies `scrollIndex`, `firstIndex` (start of the rendered rows), `itemExtent` and `totalItems`. Missing indices default to zero. The Harmony snapshot exposes `inputSession` only for a visible editor. Events for older sessions are ignored. |
| `getUI` | `{}` | Current UI snapshot JSON |

For UIKit tables with self-sizing cells, the Worker can revise both `tableHeight` and `tableOffset` after measuring the visible rows. Apply both values from the same snapshot to preserve the scroll position. A `UILabel` uses `numLines` for a positive line limit. An omitted limit allows wrapping within the exported frame.

## Android and iOS dialogs

Send the displayed `dialogId` with the zero-based action index. Each presentation gets a new ID, even when the next dialog has the same title. The runtime rejects actions for a stale ID. Legacy callers can omit it but lose that protection.

The snapshot lists fields in `inputs`, with `hint`, `initialText`, `secure` and optional `multiline`. Send one string per field in display order, including an empty string for a cleared field. The legacy `inputText` supplies a single value when the array is absent. Secure fields mask the display only. Treat the payload as sensitive. On iOS, `actionStyles` and `disabled` describe the corresponding actions.

## Worker → Main Thread Push Events

- `{ type: "ui", snapshot: "<JSON>" }` — emitted whenever guest code mutates UI state or presents an overlay.
- `{ type: "evalJs", script: "<string>", viewId?, revision?, request? }` — emitted when guest native/Java code calls `WebView.evaluateJavascript(...)` or `loadUrl("javascript:...")`; executed inside the app's same-origin WebView `<iframe>`.
- `{ type: "openUrl", url: "<string>" }` — emitted when guest code opens an external link; intercepted by WasmAny's in-app simulated browser sheet instead of escaping to a real browser tab.
- `{ type: "log", line: "<string>" }` — live stdout / guest runtime log stream for the per-instance console drawer.
- `{ type: "preferences", edits: string[] }` carries one batch of preference changes. Each string encodes a JSON object with a scope, an optional clear flag and a values map. The host clears the scope first, then applies the keys. A null value removes the key. Other values remain opaque strings so JavaScript never rounds a guest's 64-bit integer.

## Mobile pointer events

UIKit snapshots optionally include `transform: [a,b,c,d,tx,ty]` for a center-based affine transform of the layout box. A node with `touchEvents: true` receives `touch` messages in logical window coordinates. The Worker converts to view coordinates. The host retains pointer capture across redraws until release or cancellation.

ArkUI nodes advertise gesture actions in `gestures` and options in `tap`, `longPress` and `pan`. The `harmonyAction` value is a JSON string containing local and window coordinates, a nanosecond timestamp, offsets, velocity, input source, repeat flag and finger list. The host coalesces pending move events and keeps start, end and cancellation in order.

## Window visibility

The host queues transitions for each Worker after boot. A minimized window stays in the background even when the tab becomes visible. A covered but unminimized window in a visible tab keeps running. Idle timer requests and display frame requests stop while hidden. iOS also stops its periodic run loop pump and checks overdue work on return. Android keeps native I/O running. This protocol preserves the running instance and does not imply process termination or automatic persistence of unsaved edits.

## Restoring files and Android activities

With `boot.options.loadFiles` enabled, Android, iOS and HarmonyOS send `{type: "loadFiles", info}` after mounting the package and before running application code. The transferred MessagePort receives one response, either `{entries: [{path, bytes?}]}` or `{error: string}`. An omitted byte array represents a directory. A zero-length Uint8Array represents an empty file. Paths use the guest namespace. The host supplies private files for the installation and explicit shared mounts. The most specific guest mount takes precedence.

The Worker batches mutations as `{type: "vfsChanges", changes: [{op, path, bytes}]}` with operations `mkdir`, `write`, and `remove`. Each batch uses one IndexedDB transaction. A subsequent launch waits for queued mutations. Cache directories and iOS and HarmonyOS temporary files are excluded. HarmonyOS private paths are rooted at `/data/storage/el2/base`. Closing the browser before it processes the messages may lose outstanding writes.

Android and iOS SQLite databases use the same file channel. A commit sends a complete database image. WAL mode checkpoints committed frames. When readers prevent a checkpoint, SQLite recovers a private copy of the database and WAL. A SQLite commit does not wait for an IndexedDB acknowledgement. The bundled sql.js includes local `wasmAnyFileView` and `wasmAnyRestoreWAL` hooks to inspect the open database without closing prepared statements. Preserve these hooks and iterator cleanup when upgrading sql.js and run `node mobile/tests/database/bridge.cjs`.

The Studio method `recreateProcess()` waits for pending edits and visibility changes before saving the Android tasks in that instance. Concurrent callers share one save and restart. A failed save leaves the existing Worker running. A successful save replaces it. A regular restart omits the snapshot. Version 4 preserves task order, task IDs, affinity, per-task stacks, result targets, null intents and queued new intents. All tasks together may contain up to 128 Java Activity entries in a total of 1 MiB. The visible Activity is restored first. Covered entries are recreated on demand when exposed, including their pending results. Version 1 single-Activity and versions 2 and 3 single-task snapshots remain readable. The APK and split set must match.

Android WebView snapshots include `webRevision` on the view node and on the full-page WebView. The latter also carries `viewId`. A changed revision reloads the frame even if the URL and HTML are identical. Repeated snapshots at the same revision keep the existing frame. Each WebView tracks its own navigation history in the current process.

When an Android HTTP(S) page carries `webIntercepted`, resolve its same-origin scripts, stylesheets, images and fetch requests against the document URL. Send `readWebResource` with the node ID and `webRevision`. The Worker uses that view's client and rejects stale replies. For fetch with `credentials: 'omit'`, set `allowCookies` to false to suppress both request cookies and response storage. The guest WebView cookie store is private to the Android session. Set-Cookie headers never reach the frame. A missing response on this path must not initiate a network request. Local APK files retain their separate `readWebAsset` path.

The full-page Android bridge installs annotated Java methods at navigation time. Pass the document's `viewId` and `webRevision` as `viewId` and `revision` when calling them. Old clients without these fields address the active page. Sync getter values are sampled once per document. Interface additions and removals take effect on the next navigation.

HarmonyOS native VSync uses one `vsync` RPC per requested frame, with a browser timestamp in milliseconds. Another request during an outstanding RPC schedules the following frame. Minimizing suspends delivery. When the last callback is cancelled, an already dispatched frame may complete without running guest code.

When a window hides, the host cancels active touches before sending `setBackgrounded`. Rapid transitions preserve the order of guest lifecycle callbacks. Only the last outstanding resume updates the visible screen. Native view edits, taps, scrolling, segment selection, back and overlay dismissal return `{}` when their session has been replaced or suspended before dispatch.

A Go runtime exit sends `{type: "runtimeExit", error}` once. Studio rejects that instance’s outstanding requests, stops its timers and allows an independent restart.

An iOS `tabBar` contains a zero-based `selectedIndex` and `items` with `ptr`, `title`, `enabled` and optional `badge`. Use `tapView` with the enabled item pointer and read selection from the returned snapshot because the application may veto the change. The bar is omitted when hidden or covered by a full-screen modal.

iOS snapshots may provide `navigationButtons.left` and `navigationButtons.right`, each an array of items with `ptr`, `title` and `enabled`. Enabled buttons use `tapView` with the item pointer. The view identified by `modalPtr` is the active modal. The host disables interaction with underlying views and uses `canGoBack` for the visible navigation stack.

## Installed application preferences

Installed apps receive `options.persistPreferences` and `options.savedPreferences` at boot. The latter is a JSON string mapping scope names to key/value dictionaries. A missing snapshot is represented by an empty string. Android applies the snapshot after the optional `prefsJSON` seed. The Worker queues changes in a microtask and flushes pending edits before pushing a UI update.

The main thread chooses the destination from the installation ID and serializes writes, directory renames and uninstall operations. Preference names and keys never become file paths. Each clone has its own `data/preferences.json` under its installation. A guest commit changes memory immediately. IndexedDB completion is asynchronous and a guest has no durability acknowledgement. Failures are logged in the instance console. This storage is local application data and provides no secure credential vault.

## Browser-Local Loopback Channel

The Android and iOS HTTP adapters and WebView loaders can reach an app's HTTP listener through the in-browser TCP bus. The Worker validates the destination again, without sending server credentials. The RPC runs outside the guest execution lock so the listener can process the request. The WebView resolves same-origin static resources and fetch calls relative to the document. An Android WebViewClient response takes priority. Local WebView HTTP requests follow up to 20 same-origin redirects. The worker preserves bodies on 307/308, changes POST to GET on 301/302 and applies GET semantics on 303 except for HEAD. It rejects a different host, scheme, port or embedded credentials. Relative resources resolve against the final document or stylesheet URL. Local HTTPS and dynamically inserted resource tags are not implemented. Each exchange uses one connection with a 30-second timeout after dialing. Response bodies and WebView request bodies are limited to 32 MiB.

Inside a prepared document, relative Request objects and asynchronous XMLHttpRequest calls resolve against the guest base URL. Local XHR uses the same worker transport as fetch, including binary request bodies, response headers, HTTP errors and redirects. Text, JSON, ArrayBuffer, Blob and document responses are buffered. Timeout and abort discard late completions on the page. An already dispatched worker exchange can continue until completion or the transport deadline. Synchronous guest XHR, incremental response delivery and upload progress are unsupported. Cross-origin loopback XHR is rejected before the browser can send it.

All Workers in the same browser origin share `BroadcastChannel("wasmany-loopback-v1")`. Guest TCP/UDP traffic targeting loopback (`127.0.0.0/8`, `::1`, `localhost`) routes locally over this channel without contacting `wasmany-server`.

## Unified UI Snapshot Schema

```json
{
  "platform": "ios | android",
  "appName": "MyApp",
  "bundleId": "com.example.myapp",
  "ios": {
    "title": "...",
    "root": { "ptr": 123, "class": "UIWindow", "x": 0, "y": 0, "w": 390, "h": 844, "children": [] },
    "alert": { "title": "...", "message": "...", "actions": ["OK"], "hasText": false },
    "overlay": { "videoUrl": "/...", "videoEnded": false, "webUrl": "", "webHtml": "" }
  },
  "android": {
    "root": { "id": 1, "tag": "LinearLayout", "orientation": "vertical", "children": [] },
    "dialog": { "title": "...", "message": "...", "actions": ["OK"], "hasInput": false },
    "webView": {
      "url": "https://tauri.localhost/",
      "html": "...",
      "jsInterfaces": ["ipc", "Android", "..."],
      "jsSyncValues": { "Android": { "getAppVersion": "1.0.0" } }
    },
    "overlay": { "activityClass": "...", "videoUrl": "/...", "videoEnded": false, "webUrl": "", "webHtml": "" },
    "toast": ""
  }
}
```

### Android Java frame requests

A `needVSync` message with a numeric `delayMs` schedules one Java frame. A negative value cancels the pending request. The host waits until the deadline, then schedules a browser animation frame. The request uses `vsync` with `javaFrame: true` to obtain an updated UI snapshot. A hidden instance keeps its deadline and resumes on visibility change. A running surface loop can drive callbacks itself. The existing `needVSync` message without a delay still requests the platform's usual rendering loop.

### Document scripts and scroll offsets

Android sends `evalJs` with `viewId` and `revision` so that inline and full-screen frames receive only scripts for their current document. The corresponding `webCallJSInterface` request carries the same pair. A nonzero `request` asks the browser to send one `webEvaluationResult` with that pair and request number. The browser serializes the immediate result with JSON.stringify and sends the string `null` for exceptions or unrepresentable values. Navigation and destruction discard outstanding callbacks. A non-active inline node may include `webBridge` with its own interface names and cached synchronous values. The active document keeps these fields in `webView`.

For ordinary iOS scroll views, `scrollIOSView` sends the view pointer as `id` and the content offset in points as `x` and `y`. Tables and collection views retain their separate scrolling commands.
