# Web Worker RPC & UI Snapshot Protocol

Each app instance runs inside its own dedicated Web Worker (`web/worker.js`) so multiple `.ipa` and `.apk` apps operate concurrently without blocking the browser UI thread.

## Main Thread → Worker Messages

All commands include a numeric `reqId` and receive `{ type: "resp", reqId, ok, data | error }`.

| Command | Payload | Result |
|---|---|---|
| `boot` | `{ runtimeBase, bytes: ArrayBuffer, options }` | Unified UI snapshot JSON string |
| `tapView` | `{ id: number }` | Updated UI snapshot JSON |
| `selectSegment` | `{ id: number, index: number }` | Updated UI snapshot JSON (iOS `UISegmentedControl`) |
| `tapDialog` | `{ index: number, inputText?: string }` | Updated UI snapshot JSON (iOS Alert / Android Dialog) |
| `setClipboard` | `{ text: string }` | `null` |
| `videoEnded` | `{}` | Updated UI snapshot JSON (notifies guest playback completion) |
| `dismissOverlay` | `{}` | Updated UI snapshot JSON (closes presented fullscreen overlay/Activity) |
| `tickTimers` | `{}` | Updated UI snapshot JSON (advances guest runloop / `ALooper` / queues) |
| `readVfsFile` | `{ path: string }` | Transferable `ArrayBuffer` (or `null`) |
| `webInterceptRequest` | `{ url: string, method?: string, headers?: object, body?: string }` | `{ status, mimeType, encoding, headers, bodyBase64 }` (Android `WebViewClient.shouldInterceptRequest`) |
| `webCallJSInterface` | `{ iface: string, method: string, args: any[] }` | Serialized return value from `@JavascriptInterface` method |
| `getUI` | `{}` | Current UI snapshot JSON |

## Worker → Main Thread Push Events

- `{ type: "ui", snapshot: "<JSON>" }` — emitted whenever guest code mutates UI state or presents an overlay.
- `{ type: "evalJS", code: "<string>" }` — emitted when guest native/Java code calls `WebView.evaluateJavascript(...)` or `loadUrl("javascript:...")`; executed inside the app's same-origin WebView `<iframe>`.
- `{ type: "openUrl", url: "<string>" }` — emitted when guest code opens an external link; intercepted by WasmAny's in-app simulated browser sheet instead of escaping to a real browser tab.
- `{ type: "log", line: "<string>" }` — live stdout / guest runtime log stream for the per-instance console drawer.

## Browser-Local Loopback Channel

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
