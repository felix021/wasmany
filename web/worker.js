// WasmAny isolated per-app Web Worker.
// Each running .ipa or .apk gets its own Worker, its own sql.js SQLite store,
// and its own Go->WebAssembly runtime instance — keeping the main UI thread at 60fps.

/* global importScripts, Go, initSqlJs, createWasmAnySQLiteBridge, WasmAny */

let readyPromise = null;

async function ensureRuntimeReady(runtimeBase, arm64Mode) {
  if (readyPromise) return readyPromise;
  readyPromise = (async () => {
    const base = (runtimeBase || './runtime/').replace(/\/?$/, '/');
    importScripts(base + 'wasm_exec.js', base + 'sql-wasm.js', base + 'sqlite-bridge.js', base + 'arm64-engine.js');

    const SQL = await initSqlJs({
      locateFile: (f) => base + f,
    });
    globalThis.__wasmanySQLite = createWasmAnySQLiteBridge(SQL);

    const go = new Go();
    let result;
    const wasmURL = base + 'wasmany.wasm?v=' + Date.now();
    if (WebAssembly.instantiateStreaming) {
      try {
        result = await WebAssembly.instantiateStreaming(fetch(wasmURL), go.importObject);
      } catch (_) {
        const buf = await (await fetch(wasmURL)).arrayBuffer();
        result = await WebAssembly.instantiate(buf, go.importObject);
      }
    } else {
      const buf = await (await fetch(wasmURL)).arrayBuffer();
      result = await WebAssembly.instantiate(buf, go.importObject);
    }
    // Initialize zero-copy C++ Tier-1 + Tier-2 ARM64->Wasm DBT engine sharing Go's WebAssembly.Memory
    const goMem = result.instance.exports.mem;
    globalThis.__wasmanyGoMem = goMem;
    const mode = arm64Mode || 'dbt';
    if (mode !== 'go' && goMem && typeof initWasmAnyArm64Engine === 'function') {
      try {
        const coreURL = base + 'arm64_core.wasm?v=' + Date.now();
        await initWasmAnyArm64Engine(goMem, coreURL, {
          mode,
          onCompileError: (pc, err) => {
            self.postMessage({ type: 'log', line: '[arm64-dbt] compile skip 0x' + pc.toString(16) + ': ' + String(err) });
          },
        });
        self.postMessage({ type: 'log', line: '[arm64-cpp] engine ready (mode=' + mode + ')' });
      } catch (err) {
        self.postMessage({ type: 'log', line: '[arm64-cpp] fallback to Go interpreter: ' + String(err) });
      }
    }

    // Start Go runtime loop (non-blocking)
    go.run(result.instance).catch((err) => {
      self.postMessage({ type: 'log', line: '[worker] Go runtime exited: ' + String(err) });
    });

    // Wait briefly for globalThis.WasmAny registration
    for (let i = 0; i < 100 && !globalThis.WasmAny; i++) {
      await new Promise((r) => setTimeout(r, 10));
    }
    if (!globalThis.WasmAny) {
      throw new Error('WasmAny global API did not initialize');
    }
  })();
  return readyPromise;
}

self.onmessage = async (ev) => {
  const msg = ev.data || {};
  const { reqId, cmd } = msg;
  try {
    if (cmd === 'boot') {
      await ensureRuntimeReady(msg.runtimeBase, msg.options && msg.options.arm64Mode);
      const bytes = new Uint8Array(msg.bytes);
      const opts = Object.assign({}, msg.options || {}, {
        onLog: (line) => self.postMessage({ type: 'log', line: String(line) }),
        onUIUpdate: (snapJSON) => self.postMessage({ type: 'ui', snapshot: snapJSON }),
        onOpenURL: (url) => self.postMessage({ type: 'openUrl', url: String(url), source: 'native' }),
        onEvalJS: (script) => self.postMessage({ type: 'evalJs', script: String(script) }),
      });
      const snapJSON = await WasmAny.boot(bytes, opts);
      self.postMessage({ type: 'resp', reqId, ok: true, data: snapJSON });
      return;
    }

    if (!globalThis.WasmAny) {
      throw new Error('Runtime not booted');
    }

    switch (cmd) {
      case 'tapView': {
        const snap = await WasmAny.tapView(msg.id);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'selectSegment': {
        const snap = await WasmAny.selectSegment(msg.id, msg.index);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'tapDialog': {
        const snap = await WasmAny.tapDialog(msg.index, msg.inputText || '');
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'setClipboard': {
        WasmAny.setClipboard(msg.text || '');
        self.postMessage({ type: 'resp', reqId, ok: true, data: null });
        break;
      }
      case 'videoEnded': {
        const snap = await WasmAny.videoEnded();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'dismissOverlay': {
        const snap = await WasmAny.dismissOverlay();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'tickTimers': {
        const snap = await WasmAny.tickTimers();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'readVfsFile': {
        const u8 = WasmAny.readVfsFile(msg.path);
        if (!u8) {
          self.postMessage({ type: 'resp', reqId, ok: true, data: null });
        } else {
          const copy = new Uint8Array(u8);
          self.postMessage({ type: 'resp', reqId, ok: true, data: copy.buffer }, [copy.buffer]);
        }
        break;
      }
      case 'webInterceptRequest': {
        const res = await WasmAny.webInterceptRequest(msg.url || '', msg.method || 'GET', msg.headersJSON || '');
        self.postMessage({ type: 'resp', reqId, ok: true, data: res });
        break;
      }
      case 'webCallJSInterface': {
        const res = await WasmAny.webCallJSInterface(msg.iface || '', msg.method || '', msg.argsJSON || '[]');
        self.postMessage({ type: 'resp', reqId, ok: true, data: res });
        break;
      }
      case 'setAuthToken': {
        if (WasmAny.setAuthToken) WasmAny.setAuthToken(msg.token || '');
        self.postMessage({ type: 'resp', reqId, ok: true, data: null });
        break;
      }
      case 'getUI': {
        const snap = WasmAny.getUI();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'arm64Stats': {
        const stats = globalThis.__wasmanyArm64 && typeof globalThis.__wasmanyArm64.stats === 'function'
          ? globalThis.__wasmanyArm64.stats()
          : null;
        self.postMessage({ type: 'resp', reqId, ok: true, data: stats });
        break;
      }
      default:
        throw new Error('Unknown worker command: ' + cmd);
    }
  } catch (err) {
    self.postMessage({ type: 'resp', reqId, ok: false, error: String((err && err.message) || err) });
  }
};
