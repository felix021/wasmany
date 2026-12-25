// WasmAny isolated per-app Web Worker.
// Each running .ipa or .apk gets its own Worker, its own sql.js SQLite store,
// and its own Go->WebAssembly runtime instance — keeping the main UI thread at 60fps.

/* global importScripts, Go, initSqlJs, createWasmAnySQLiteBridge, WasmAny, WasmAnyWebGL2, WasmAnyCanvas2D, initWasmAnyArm64Engine, initWasmAnyDalvikEngine */

let readyPromise = null;
let loadedPlatform = '';
let activeGo = null;
let goExited = false;
let goFatalReason = '';
let goExitRejectors = new Set();

function formatGoFatalError() {
  if (goFatalReason) {
    return 'Go Wasm runtime terminated: ' + goFatalReason;
  }
  return 'Go Wasm runtime exited unexpectedly (possible OOM exceeding 2 GB 32-bit Wasm limit)';
}

function notifyGoRuntimeExited(extraMsg) {
  if (goExited) return;
  if (extraMsg && !goFatalReason) {
    goFatalReason = String(extraMsg);
  }
  goExited = true;
  const err = new Error(formatGoFatalError());
  // Go callbacks cannot resolve after exit. Let the host reject every
  // pending RPC and stop its timers, even when no call is being watched.
  self.postMessage({ type: 'runtimeExit', error: err.message });
  for (const rej of goExitRejectors) {
    try { rej(err); } catch (_) {}
  }
  goExitRejectors.clear();
}

async function guardGoCall(promiseOrVal) {
  if (goExited || (activeGo && activeGo.exited)) {
    notifyGoRuntimeExited();
    throw new Error(formatGoFatalError());
  }
  if (!promiseOrVal || typeof promiseOrVal.then !== 'function') {
    if (goExited || (activeGo && activeGo.exited)) {
      notifyGoRuntimeExited();
      throw new Error(formatGoFatalError());
    }
    return promiseOrVal;
  }
  let cancelWatch = null;
  const watch = new Promise((_, reject) => {
    cancelWatch = () => goExitRejectors.delete(reject);
    goExitRejectors.add(reject);
  });
  try {
    return await Promise.race([promiseOrVal, watch]);
  } finally {
    if (cancelWatch) cancelWatch();
  }
}
let gpuGL = null;
let gpu2D = null;
let gpuMode = 'none'; // 'offscreen' | 'fallback'
let gpuActivatedKind = '';
let lastHudPost = 0;

function initWorkerGPU(offscreenGL, offscreen2D, width, height) {
  gpuGL = null;
  gpu2D = null;
  gpuMode = 'fallback';
  gpuActivatedKind = '';

  const notifyActivated = (kind, caps) => {
    if (gpuActivatedKind === kind) return;
    gpuActivatedKind = kind;
    self.postMessage({ type: 'gpuActivated', kind, caps: caps || null });
  };
  const notifyFrame = (st) => {
    const now = performance.now();
    if (now - lastHudPost >= 250) {
      lastHudPost = now;
      self.postMessage({ type: 'gpuStats', stats: st });
    }
  };

  if (offscreenGL && typeof WasmAnyWebGL2 === 'function') {
    try {
      offscreenGL.width = width || 760;
      offscreenGL.height = height || 1448;
      gpuGL = new WasmAnyWebGL2(offscreenGL, {
        offscreen: true,
        onActivated: notifyActivated,
        onFrame: notifyFrame,
      });
      gpuMode = 'offscreen';
    } catch (e) {
      self.postMessage({ type: 'log', line: '[gpu] OffscreenCanvas WebGL2 unavailable, falling back to main thread: ' + String(e) });
    }
  }
  if (offscreen2D && typeof WasmAnyCanvas2D === 'function') {
    try {
      offscreen2D.width = width || 760;
      offscreen2D.height = height || 1448;
      gpu2D = new WasmAnyCanvas2D(offscreen2D, {
        offscreen: true,
        onActivated: notifyActivated,
        onFrame: notifyFrame,
      });
    } catch (e) {
      self.postMessage({ type: 'log', line: '[gpu] OffscreenCanvas 2D unavailable, falling back to main thread: ' + String(e) });
    }
  }

  globalThis.__wasmanyGPU = {
    mode: gpuMode,
    flushGL: (ptr, len, syncOp, syncArgs, syncStr) => {
      const goMem = globalThis.__wasmanyGoMem;
      if (!goMem) return { ret: 0, data: null };
      if (gpuGL) {
        return gpuGL.executeBatch(new Uint8Array(goMem.buffer), ptr, len, syncOp, syncArgs, syncStr);
      }
      // Main-thread fallback: transfer copy of binary command buffer to main thread
      if (len > 0) {
        const copy = new Uint8Array(len);
        copy.set(new Uint8Array(goMem.buffer, ptr, len));
        self.postMessage({ type: 'gpuGLBatch', buf: copy.buffer }, [copy.buffer]);
      }
      if (!syncOp) return { ret: 0, data: null };
      // Sync queries in fallback mode return sane defaults
      if (syncOp === 4 || syncOp === 5) return { ret: 1, data: null }; // compile/link ok
      if (syncOp === 8) return { ret: 0x8CD5, data: null }; // FRAMEBUFFER_COMPLETE
      return { ret: 0, data: null };
    },
    flush2D: (ptr, len) => {
      const goMem = globalThis.__wasmanyGoMem;
      if (!goMem || len <= 0) return;
      if (gpu2D) {
        gpu2D.executeBatch(new Uint8Array(goMem.buffer), ptr, len);
        return;
      }
      const copy = new Uint8Array(len);
      copy.set(new Uint8Array(goMem.buffer, ptr, len));
      self.postMessage({ type: 'gpu2DBatch', buf: copy.buffer }, [copy.buffer]);
    },
    writeAudio: (sampleRate, channels, ptr, numSamples) => {
      const goMem = globalThis.__wasmanyGoMem;
      if (!goMem || numSamples <= 0) return;
      const byteLen = numSamples * 2;
      const copy = new Uint8Array(byteLen);
      copy.set(new Uint8Array(goMem.buffer, ptr, byteLen));
      self.postMessage({ type: 'audioPCM', sampleRate, channels, buf: copy.buffer }, [copy.buffer]);
    },
    stats: () => ({
      gl: gpuGL ? gpuGL.stats() : null,
      c2d: gpu2D ? gpu2D.stats() : null,
    }),
  };
}

function detectZipPlatform(bytes) {
  if (!bytes || bytes.length < 22) return '';
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const minPos = Math.max(0, bytes.length - 65557);
  let eocd = -1;
  for (let i = bytes.length - 22; i >= minPos; i--) {
    if (view.getUint32(i, true) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) return '';
  const cdSize = view.getUint32(eocd + 12, true);
  const cdOff = view.getUint32(eocd + 16, true);
  const cdEnd = Math.min(bytes.length, cdOff + cdSize);
  const dec = typeof TextDecoder === 'function' ? new TextDecoder('utf-8') : null;
  let pos = cdOff;
  let hasIOS = false;
  let hasAndroid = false;
  while (pos + 46 <= cdEnd && view.getUint32(pos, true) === 0x02014b50) {
    const nameLen = view.getUint16(pos + 28, true);
    const extraLen = view.getUint16(pos + 30, true);
    const commLen = view.getUint16(pos + 32, true);
    const nameStart = pos + 46;
    if (nameStart + nameLen <= bytes.length) {
      let name = '';
      if (dec) {
        name = dec.decode(bytes.subarray(nameStart, nameStart + nameLen));
      } else {
        for (let k = 0; k < nameLen; k++) name += String.fromCharCode(bytes[nameStart + k]);
      }
      if (name.startsWith('Payload/') && name.includes('.app/')) {
        hasIOS = true;
        break;
      }
      if (name === 'classes.dex' || name === 'AndroidManifest.xml' || name === 'base/manifest/AndroidManifest.xml' || name === 'BundleConfig.pb' || name.toLowerCase().endsWith('.apk')) {
        hasAndroid = true;
      }
    }
    pos = nameStart + nameLen + extraLen + commLen;
  }
  if (hasIOS) return 'ios';
  if (hasAndroid) return 'android';
  return '';
}

async function ensureRuntimeReady(runtimeBase, platform, arm64Mode, dalvikMode, buildCommit, localRuntimeBase) {
  if (readyPromise) return readyPromise;
  const plat = (platform === 'ios' || platform === 'android') ? platform : '';
  loadedPlatform = plat;
  readyPromise = (async () => {
    const base = (runtimeBase || './runtime/').replace(/\/?$/, '/');
    const localBase = (localRuntimeBase && localRuntimeBase !== base) ? localRuntimeBase.replace(/\/?$/, '/') : '';
    const commitTag = String(buildCommit || '').trim();
    const versionQ = commitTag ? ('?v=' + encodeURIComponent(commitTag)) : '';
    const wasmCachePrefix = 'wasmany-wasm-v1-';
    const wasmCacheName = wasmCachePrefix + (commitTag || 'dev');

    // Prune stale commit caches in the background so browser storage stays clean across releases.
    if (typeof caches !== 'undefined' && caches && typeof caches.keys === 'function') {
      caches.keys().then((keys) => Promise.all(
        keys.filter((k) => k.startsWith(wasmCachePrefix) && k !== wasmCacheName).map((k) => caches.delete(k))
      )).catch(() => {});
    }

    const scripts = [
      base + 'wasm_exec.js',
      base + 'sql-wasm.js',
      base + 'sqlite-bridge.js',
      base + 'arm64-engine.js',
      base + 'gpu-webgl2.js',
      base + 'gpu-canvas2d.js',
    ];
    importScripts(...scripts);
    // Hook wasm_exec.js fs.writeSync so Go runtime fatal errors / panics / OOM stack headers
    // are captured and surfaced directly in WasmAny logs instead of generic 'reading exports'.
    if (globalThis.fs && typeof globalThis.fs.writeSync === 'function' && !globalThis.fs.__wasmanyHooked) {
      const origWriteSync = globalThis.fs.writeSync.bind(globalThis.fs);
      const dec = new TextDecoder('utf-8');
      let stderrBuf = '';
      globalThis.fs.writeSync = (fd, buf) => {
        try {
          if (fd === 1 || fd === 2) {
            stderrBuf += dec.decode(buf, { stream: true });
            let nl;
            while ((nl = stderrBuf.indexOf('\n')) >= 0) {
              const line = stderrBuf.slice(0, nl).replace(/\r$/, '');
              stderrBuf = stderrBuf.slice(nl + 1);
              if (/^(fatal error:|panic:|runtime: out of memory|runtime: cannot allocate memory)/i.test(line)) {
                if (!goFatalReason) goFatalReason = line;
                self.postMessage({ type: 'log', line: '[go-fatal] ' + line });
              } else if (goFatalReason && line.trim()) {
                self.postMessage({ type: 'log', line: '[go-fatal] ' + line });
              }
            }
          }
        } catch (_) {}
        return origWriteSync(fd, buf);
      };
      globalThis.fs.__wasmanyHooked = true;
    }
    if (plat !== 'ios') {
      try {
        importScripts(base + 'dalvik-engine.js');
      } catch (_) {}
    }

    const postBootStatus = (msg) => self.postMessage({ type: 'bootStatus', text: msg });

    const openWasmCache = async () => {
      if (typeof caches === 'undefined' || !caches || typeof caches.open !== 'function') return null;
      try { return await caches.open(wasmCacheName); } catch (_) { return null; }
    };

    const fetchBytesWithProgress = async (url, onProgress, timeoutMs) => {
      let lastErr = null;
      const stallMs = timeoutMs || 35000;
      for (let attempt = 0; attempt < 2; attempt++) {
        const ac = typeof AbortController === 'function' ? new AbortController() : null;
        let stallTimer = null;
        const armStallTimer = () => {
          if (stallTimer) clearTimeout(stallTimer);
          if (ac) stallTimer = setTimeout(() => ac.abort(), stallMs);
        };
        armStallTimer();
        try {
          const resp = await fetch(url, {
            cache: attempt === 0 ? 'default' : 'reload',
            signal: ac ? ac.signal : undefined,
          });
          if (!resp.ok || (resp.headers.get('content-type') || '').toLowerCase().includes('text/html')) {
            if (stallTimer) clearTimeout(stallTimer);
            const err = new Error('HTTP ' + resp.status + ' fetching ' + url);
            err.httpStatus = resp.status;
            return { ok: false, status: resp.status, error: err };
          }
          const total = Number(resp.headers.get('content-length') || 0);
          if (resp.body && typeof resp.body.getReader === 'function') {
            const reader = resp.body.getReader();
            const chunks = [];
            let loaded = 0;
            let lastEmit = 0;
            while (true) {
              const { done, value } = await reader.read();
              if (done) break;
              armStallTimer();
              if (value && value.byteLength) {
                chunks.push(value);
                loaded += value.byteLength;
                const now = performance.now();
                if (onProgress && (now - lastEmit >= 120 || (total > 0 && loaded >= total))) {
                  lastEmit = now;
                  onProgress(loaded, total);
                }
              }
            }
            if (stallTimer) clearTimeout(stallTimer);
            const out = new Uint8Array(loaded);
            let off = 0;
            for (const c of chunks) { out.set(c, off); off += c.byteLength; }
            return { ok: true, bytes: out };
          }
          const ab = await resp.arrayBuffer();
          if (stallTimer) clearTimeout(stallTimer);
          const u8 = new Uint8Array(ab);
          if (onProgress) onProgress(u8.byteLength, total || u8.byteLength);
          return { ok: true, bytes: u8 };
        } catch (err) {
          if (stallTimer) clearTimeout(stallTimer);
          lastErr = err;
        }
      }
      throw lastErr || new Error('Failed to fetch ' + url);
    };

    const inflateIfGzip = async (u8) => {
      if (u8.byteLength >= 2 && u8[0] === 0x1f && u8[1] === 0x8b) {
        if (typeof DecompressionStream !== 'function') {
          throw new Error('Browser lacks DecompressionStream("gzip")');
        }
        const stream = new Blob([u8]).stream().pipeThrough(new DecompressionStream('gzip'));
        return await new Response(stream).arrayBuffer();
      }
      return u8.buffer.slice(u8.byteOffset, u8.byteOffset + u8.byteLength);
    };

    const loadWasmResource = async (file, importObject, onProgress) => {
      const t0 = performance.now();
      const cache = await openWasmCache();
      const canGz = typeof DecompressionStream === 'function';
      const primaryGzKey = base + file + '.gz' + versionQ;
      const primaryRawKey = base + file + versionQ;
      let rawBytes = null;
      let usedFile = file;
      let sourceTag = 'network';
      let gzStatus = 0;

      // 1. Check persistent versioned Cache Storage first (~1-5ms, 0 bytes network).
      if (cache) {
        try {
          const hitGz = canGz ? await cache.match(primaryGzKey) : null;
          const hit = (hitGz && hitGz.ok) ? hitGz : await cache.match(primaryRawKey);
          if (hit && hit.ok) {
            rawBytes = new Uint8Array(await hit.arrayBuffer());
            usedFile = (hit === hitGz) ? (file + '.gz') : file;
            sourceTag = 'cache';
          }
        } catch (_) {}
      }

      // 2. If connected to a same-commit local wasmany-server, pull from localhost first (~10ms).
      if (!rawBytes && localBase && canGz) {
        try {
          const rLocal = await fetchBytesWithProgress(localBase + file + '.gz' + versionQ, onProgress, 6000);
          if (rLocal.ok && rLocal.bytes && rLocal.bytes.byteLength > 0) {
            rawBytes = rLocal.bytes;
            usedFile = file + '.gz';
            sourceTag = 'local';
          }
        } catch (_) {}
      }

      // 3. Prefer pre-compressed .wasm.gz FIRST from primary CDN/origin (~4x smaller).
      if (!rawBytes && canGz) {
        try {
          const rGz = await fetchBytesWithProgress(primaryGzKey, onProgress);
          if (rGz.ok) {
            rawBytes = rGz.bytes;
            usedFile = file + '.gz';
            sourceTag = 'network';
          } else {
            gzStatus = rGz.status || 0;
          }
        } catch (_) {}
      }

      if (!rawBytes) {
        const rRaw = await fetchBytesWithProgress(primaryRawKey, onProgress);
        if (!rRaw.ok) {
          if (!canGz && (rRaw.status === 404 || gzStatus === 0)) {
            throw new Error(
              'Failed to load ' + file + ' (raw HTTP ' + (rRaw.status || 0) +
              '): this deployment serves gzipped WebAssembly (.wasm.gz) only and requires a modern browser with DecompressionStream support (Chrome 80+, Edge 80+, Safari 16.4+, Firefox 113+).'
            );
          }
          throw new Error('Failed to load ' + file + ' (gz ' + gzStatus + ' / raw ' + (rRaw.status || 0) + ')');
        }
        rawBytes = rRaw.bytes;
        usedFile = file;
        sourceTag = 'network';
      }

      // Persist into versioned Cache Storage for instant subsequent boots.
      if (cache && sourceTag !== 'cache' && rawBytes && rawBytes.byteLength > 0) {
        const storeKey = usedFile.endsWith('.gz') ? primaryGzKey : primaryRawKey;
        const resp = new Response(rawBytes, {
          status: 200,
          headers: { 'Content-Type': usedFile.endsWith('.gz') ? 'application/gzip' : 'application/wasm' },
        });
        cache.put(storeKey, resp).catch(() => {});
      }

      const wireBytes = rawBytes.byteLength;
      const buf = await inflateIfGzip(rawBytes);
      const res = importObject ? await WebAssembly.instantiate(buf, importObject) : buf;
      const elapsedMs = Math.round(performance.now() - t0);
      if (importObject) {
        return { res, usedFile, wireBytes, rawSize: buf.byteLength, elapsedMs, sourceTag };
      }
      return res;
    };

    const targetWasm = (plat === 'ios' || plat === 'android') ? ('wasmany-' + plat + '.wasm') : 'wasmany.wasm';
    const loadMainWasm = async (go) => {
      const label = 'Loading WasmAny ' + (plat || 'unified') + ' runtime…';
      const onProg = (loaded, total) => {
        const lMB = (loaded / (1024 * 1024)).toFixed(1);
        if (total > 0) {
          const tMB = (total / (1024 * 1024)).toFixed(1);
          const pct = Math.min(99, Math.round((loaded / total) * 100));
          postBootStatus(`${label} ${lMB} / ${tMB} MB (${pct}%)`);
        } else {
          postBootStatus(`${label} ${lMB} MB`);
        }
      };
      try {
        const loaded = await loadWasmResource(targetWasm, go.importObject, onProg);
        postBootStatus('Starting WasmAny ' + (plat || 'unified') + ' runtime…');
        return { res: loaded.res, file: loaded.usedFile, wireBytes: loaded.wireBytes, rawSize: loaded.rawSize, elapsedMs: loaded.elapsedMs, sourceTag: loaded.sourceTag };
      } catch (primaryErr) {
        if (targetWasm === 'wasmany.wasm') throw primaryErr;
        const loaded = await loadWasmResource('wasmany.wasm', go.importObject, onProg);
        postBootStatus('Starting WasmAny runtime…');
        return { res: loaded.res, file: loaded.usedFile, wireBytes: loaded.wireBytes, rawSize: loaded.rawSize, elapsedMs: loaded.elapsedMs, sourceTag: loaded.sourceTag };
      }
    };

    const aMode = arm64Mode || 'dbt';
    const dMode = dalvikMode || 'dbt';
    postBootStatus('Loading WasmAny ' + (plat || 'unified') + ' runtime…');
    const go = new Go();
    activeGo = go;
    goExited = false;
    goFatalReason = '';

    // Fetch sql.js (.wasm.gz), platform-split Go Wasm (.wasm.gz), and C++ DBT cores concurrently to minimize cold-boot time.
    const sqlPromise = loadWasmResource('sql-wasm.wasm', null)
      .then((sqlWasmBuf) => initSqlJs({ wasmBinary: sqlWasmBuf, locateFile: (f) => base + f }))
      .catch(() => initSqlJs({ locateFile: (f) => base + f }));
    const mainPromise = loadMainWasm(go);
    const arm64BytesPromise = (aMode !== 'go' && typeof initWasmAnyArm64Engine === 'function')
      ? loadWasmResource('arm64_core.wasm', null).catch((err) => ({ __err: err }))
      : Promise.resolve(null);
    const dalvikBytesPromise = (plat !== 'ios' && dMode !== 'go' && typeof initWasmAnyDalvikEngine === 'function')
      ? loadWasmResource('dalvik_core.wasm', null).catch((err) => ({ __err: err }))
      : Promise.resolve(null);

    const [SQL, mainLoaded, arm64CoreBytes, dalvikCoreBytes] = await Promise.all([
      sqlPromise,
      mainPromise,
      arm64BytesPromise,
      dalvikBytesPromise,
    ]);
    globalThis.__wasmanySQLite = createWasmAnySQLiteBridge(SQL);
    const result = mainLoaded.res;
    const wireMB = mainLoaded.wireBytes ? (mainLoaded.wireBytes / (1024 * 1024)).toFixed(2) : '?';
    const rawMB = mainLoaded.rawSize ? (mainLoaded.rawSize / (1024 * 1024)).toFixed(2) : '?';
    self.postMessage({ type: 'log', line: `[runtime] loaded ${mainLoaded.file} (${wireMB} MB -> ${rawMB} MB in ${mainLoaded.elapsedMs || 0}ms, src=${mainLoaded.sourceTag || 'network'})` });

    // Initialize zero-copy C++ Tier-1 + Tier-2 DBT engines sharing Go's WebAssembly.Memory
    const goMem = result.instance.exports.mem;
    globalThis.__wasmanyGoMem = goMem;
    if (aMode !== 'go' && goMem && arm64CoreBytes) {
      if (arm64CoreBytes.__err) {
        self.postMessage({ type: 'log', line: '[arm64-cpp] fallback to Go interpreter: ' + String(arm64CoreBytes.__err) });
      } else {
        try {
          postBootStatus('Initializing ARM64 DBT engine…');
          await initWasmAnyArm64Engine(goMem, arm64CoreBytes, {
            mode: aMode,
            onCompileError: (pc, err) => {
              self.postMessage({ type: 'log', line: '[arm64-dbt] compile skip 0x' + pc.toString(16) + ': ' + String(err) });
            },
          });
          self.postMessage({ type: 'log', line: '[arm64-cpp] engine ready (mode=' + aMode + ')' });
        } catch (err) {
          self.postMessage({ type: 'log', line: '[arm64-cpp] fallback to Go interpreter: ' + String(err) });
        }
      }
    }
    if (plat !== 'ios' && dMode !== 'go' && goMem && dalvikCoreBytes) {
      if (dalvikCoreBytes.__err) {
        self.postMessage({ type: 'log', line: '[dalvik-cpp] fallback to Go interpreter: ' + String(dalvikCoreBytes.__err) });
      } else {
        try {
          postBootStatus('Initializing Dalvik DBT engine…');
          await initWasmAnyDalvikEngine(goMem, dalvikCoreBytes, {
            mode: dMode,
            onCompileError: (key, err) => {
              self.postMessage({ type: 'log', line: '[dalvik-dbt] compile skip ' + String(key) + ': ' + String(err) });
            },
          });
          self.postMessage({ type: 'log', line: '[dalvik-cpp] engine ready (mode=' + dMode + ')' });
        } catch (err) {
          self.postMessage({ type: 'log', line: '[dalvik-cpp] fallback to Go interpreter: ' + String(err) });
        }
      }
    }
    postBootStatus('Mounting app package…');

    // Start Go runtime loop (non-blocking) and detect fatal wasmExit / OOM immediately
    const origExit = typeof go.exit === 'function' ? go.exit.bind(go) : null;
    if (origExit) {
      go.exit = (code) => {
        origExit(code);
        const detail = goFatalReason ? `${goFatalReason} (code=${code})` : `exit code ${code}`;
        notifyGoRuntimeExited(detail);
      };
    }
    go.run(result.instance).then(() => {
      notifyGoRuntimeExited();
    }).catch((err) => {
      notifyGoRuntimeExited(String((err && err.message) || err));
    });

    // Wait briefly for globalThis.WasmAny registration
    for (let i = 0; i < 100 && !globalThis.WasmAny; i++) {
      await new Promise((r) => setTimeout(r, 10));
    }
    if (!globalThis.WasmAny) {
      throw new Error('WasmAny global API did not initialize');
    }
  })().catch((err) => {
    readyPromise = null;
    throw err;
  });
  return readyPromise;
}

// Keep the original request body in the worker for 307/308. A redirect
// must never switch listeners or escape to the host's network stack.
async function readLocalHTTP({url, method = 'GET', headersJSON, body, redirect}) {
  let target = new URL(url);
  const origin = target.origin;
  for (let hops = 0; ; hops++) {
    const res = await WasmAny.readLocalHTTP(target.href, method, headersJSON || '', body);
    if (!res) return null;
    res.url = target.href;
    res.redirected = hops !== 0;
    if (![301, 302, 303, 307, 308].includes(res.status)) return res;
    const location = JSON.parse(res.headersJSON)?.Location;
    if (location == null) return res;
    if (redirect === 'manual') return { manual: true };
    if (redirect === 'error' || hops >= 20) throw new TypeError('Local redirect rejected');
    target = new URL(location, target);
    if (target.protocol !== 'http:' || target.origin !== origin || target.username || target.password) {
      throw new TypeError('Cross-origin local redirect');
    }
    method = String(method || 'GET').toUpperCase();
    if ((res.status === 303 && method !== 'HEAD' && method !== 'GET') ||
        ((res.status === 301 || res.status === 302) && method === 'POST')) {
      method = 'GET';
      body = null;
      const headers = new Headers(JSON.parse(headersJSON || '{}'));
      for (const name of ['content-type', 'content-encoding', 'content-language', 'content-location']) {
        headers.delete(name);
      }
      headersJSON = JSON.stringify(Object.fromEntries(headers));
    }
  }
}

self.onmessage = async (ev) => {
  const msg = ev.data || {};
  const { reqId, cmd } = msg;
  try {
    if (cmd === 'boot') {
      const bytes = new Uint8Array(msg.bytes);
      const plat = (msg.platform === 'ios' || msg.platform === 'android')
        ? msg.platform
        : detectZipPlatform(bytes);
      await ensureRuntimeReady(
        msg.runtimeBase,
        plat,
        msg.options && msg.options.arm64Mode,
        msg.options && msg.options.dalvikMode,
        msg.buildCommit || '',
        msg.localRuntimeBase || ''
      );
      initWorkerGPU(msg.offscreenGL || null, msg.offscreen2D || null, msg.surfaceWidth || 760, msg.surfaceHeight || 1448);
      const splits = Array.isArray(msg.splits)
        ? msg.splits.map((s) => ({ name: String(s.name || ''), bytes: new Uint8Array(s.buf) }))
        : [];
      let changes = [];
      const flushFiles = () => {
        if (!changes.length) return;
        self.postMessage({ type: 'vfsChanges', changes }, changes.filter(c => c.bytes).map(c => c.bytes.buffer));
        changes = [];
      };
      let edits = [];
      const flushPreferences = () => {
        if (!edits.length) return;
        self.postMessage({ type: 'preferences', edits });
        edits = [];
      };
      const opts = Object.assign({}, msg.options || {}, {
        loadFiles: msg.options?.loadFiles ? (info, done) => {
          const { port1, port2 } = new MessageChannel();
          port1.onmessage = e => {
            port1.close();
            done(e.data);
          };
          self.postMessage({ type: 'loadFiles', info }, [port2]);
        } : undefined,
        savePreferences: msg.options?.persistPreferences ? raw => {
          edits.push(raw);
          if (edits.length === 1) queueMicrotask(flushPreferences);
        } : undefined,
        fileName: msg.fileName || '',
        surfaceWidth: msg.surfaceWidth || 760,
        surfaceHeight: msg.surfaceHeight || 1448,
        logicalWidth: msg.logicalWidth || 0,
        logicalHeight: msg.logicalHeight || 0,
        screenScale: msg.screenScale || 0,
        splits,
        onLog: (line) => self.postMessage({ type: 'log', line: String(line) }),
        onUIUpdate: (snapJSON) => {
          flushFiles();
          flushPreferences();
          self.postMessage({ type: 'ui', snapshot: snapJSON });
        },
        onOpenURL: (url) => self.postMessage({ type: 'openUrl', url: String(url), source: 'native' }),
        onClipboardWrite: (text) => self.postMessage({ type: 'clipboardWrite', text: String(text == null ? '' : text) }),
        onEvalJS: (script, viewId, revision, request) => self.postMessage({ type: 'evalJs', script: String(script), viewId, revision, request }),
        onNeedVSync: delayMs => self.postMessage({ type: 'needVSync', delayMs }),
        onVFSChange: (op, path, u8) => {
          // Go allocates a fresh JS Uint8Array per write. Transfer it once.
          changes.push({ op, path, bytes: u8 });
          if (changes.length === 1) queueMicrotask(flushFiles);
        },
      });
      const snapJSON = await guardGoCall(WasmAny.boot(bytes, opts));
      if (globalThis.__wasmanyDalvik && typeof globalThis.__wasmanyDalvik.stats === 'function') {
        const ds = globalThis.__wasmanyDalvik.stats();
        self.postMessage({
          type: 'log',
          line: '[dalvik-cpp] boot stats: tier1=' + ds.tier1Steps + ' tier2=' + ds.tier2Steps + ' compiled=' + ds.compiledBlocks + ' errors=' + ds.compileErrors,
        });
      }
      self.postMessage({ type: 'resp', reqId, ok: true, data: snapJSON });
      return;
    }

    if (goExited || (activeGo && activeGo.exited)) {
      throw new Error(formatGoFatalError());
    }
    if (!globalThis.WasmAny) {
      throw new Error('Runtime not booted');
    }

    switch (cmd) {
      case 'saveActivityState': {
        const data = await WasmAny.saveActivityState();
        self.postMessage({ type: 'resp', reqId, ok: true, data }, [data.buffer]);
        break;
      }
      case 'scrollViewBy': {
        const snap = await WasmAny.scrollViewBy(msg.id, msg.dx, msg.dy);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'scrollIOSView': {
        const snap = await WasmAny.scrollIOSView(msg.id, msg.x, msg.y);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'scrollTable': {
        const snap = await WasmAny.scrollTable(msg.id, msg.y);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'tapView': {
        const snap = await WasmAny.tapView(msg.id, msg.path);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'setViewText': {
        const snap = WasmAny.setViewText ? await WasmAny.setViewText(msg.id, msg.text || '', msg.rowToken, msg.phase) : null;
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'selectSegment': {
        const snap = await WasmAny.selectSegment(msg.id, msg.index);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'tapDialog': {
        const snap = await WasmAny.tapDialog(msg.index, msg.inputText, msg.dialogId, msg.inputs);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'setClipboard': {
        await WasmAny.setClipboard(msg.text || '');
        self.postMessage({ type: 'resp', reqId, ok: true, data: null });
        break;
      }
      case 'videoEnded': {
        const snap = await WasmAny.videoEnded();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'navigateBack': {
        const snap = await WasmAny.navigateBack();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'dismissOverlay': {
        const snap = await WasmAny.dismissOverlay();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'setBackgrounded': {
        const snap = await WasmAny.setBackgrounded(!!msg.hidden, msg.edits);
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'tickTimers': {
        const snap = await WasmAny.tickTimers();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'readLocalHTTP': {
        const res = await readLocalHTTP(msg);
        self.postMessage({ type: 'resp', reqId, ok: true, data: res }, res?.bytes ? [res.bytes.buffer] : []);
        break;
      }
      case 'readWebResource': {
        const res = await WasmAny.readWebResource(msg.viewId, msg.revision, msg.url, msg.method || 'GET', msg.headersJSON || '', msg.allowCookies !== false);
        self.postMessage({ type: 'resp', reqId, ok: true, data: res }, res ? [res.bytes.buffer] : []);
        break;
      }
      case 'readWebAsset': {
        const bytes = WasmAny.readWebAsset(msg.url);
        self.postMessage({ type: 'resp', reqId, ok: true, data: bytes?.buffer || null },
          bytes ? [bytes.buffer] : []);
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
      case 'listVfs': {
        const raw = WasmAny.listVfs ? WasmAny.listVfs(msg.dir || '/') : '[]';
        self.postMessage({ type: 'resp', reqId, ok: true, data: JSON.parse(raw) });
        break;
      }
      case 'writeVfsFile': {
        const bytes = msg.bytes ? new Uint8Array(msg.bytes) : new Uint8Array(0);
        const ok = WasmAny.writeVfsFile ? Boolean(WasmAny.writeVfsFile(msg.path || '', bytes)) : false;
        self.postMessage({ type: 'resp', reqId, ok: true, data: ok });
        break;
      }
      case 'mkdirVfs': {
        const ok = WasmAny.mkdirVfs ? Boolean(WasmAny.mkdirVfs(msg.path || '')) : false;
        self.postMessage({ type: 'resp', reqId, ok: true, data: ok });
        break;
      }
      case 'deleteVfsPath': {
        const ok = WasmAny.deleteVfsPath ? Boolean(WasmAny.deleteVfsPath(msg.path || '')) : false;
        self.postMessage({ type: 'resp', reqId, ok: true, data: ok });
        break;
      }
      case 'getVfsInfo': {
        const raw = WasmAny.getVfsInfo ? WasmAny.getVfsInfo() : '{}';
        self.postMessage({ type: 'resp', reqId, ok: true, data: JSON.parse(raw) });
        break;
      }
      case 'webInterceptRequest': {
        const res = await WasmAny.webInterceptRequest(msg.url || '', msg.method || 'GET', msg.headersJSON || '', msg.bodyBase64 || '');
        self.postMessage({ type: 'resp', reqId, ok: true, data: res });
        break;
      }
      case 'webEvaluationResult': {
        const data = await WasmAny.webEvaluationResult(
          msg.viewId,
          msg.revision,
          msg.request,
          String(msg.value ?? 'null'),
          String(msg.error || '')
        );
        self.postMessage({ type: 'resp', reqId, ok: true, data });
        break;
      }
      case 'webCallJSInterface': {
        const res = await WasmAny.webCallJSInterface(msg.iface || '', msg.method || '', msg.argsJSON || '[]', msg.viewId, msg.revision);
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
      case 'dalvikStats': {
        const stats = globalThis.__wasmanyDalvik && typeof globalThis.__wasmanyDalvik.stats === 'function'
          ? globalThis.__wasmanyDalvik.stats()
          : null;
        self.postMessage({ type: 'resp', reqId, ok: true, data: stats });
        break;
      }
      case 'vsync': {
        let data = null;
        if (WasmAny.onVSync) {
          data = await WasmAny.onVSync(msg.ts || performance.now(), !!msg.javaFrame);
        }
        self.postMessage({ type: 'resp', reqId, ok: true, data });
        break;
      }
      case 'touch': {
        if (WasmAny.sendTouch) {
          WasmAny.sendTouch(msg.action | 0, msg.pointerId | 0, Number(msg.x) || 0, Number(msg.y) || 0);
        }
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: null });
        break;
      }
      case 'key': {
        const snap = WasmAny.sendKey && WasmAny.sendKey(msg.action | 0, msg.keyCode | 0,
          msg.metaState | 0, msg.repeatCount | 0, !!msg.snapshot);
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: await snap });
        break;
      }
      case 'resize':
      case 'resizeSurface': {
        if (WasmAny.resizeSurface) {
          WasmAny.resizeSurface(
            msg.width | 0,
            msg.height | 0,
            Number(msg.logicalWidth) || 0,
            Number(msg.logicalHeight) || 0,
            Number(msg.screenScale) || 0
          );
        }
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: null });
        break;
      }
      case 'gpuStats': {
        const st = globalThis.__wasmanyGPU ? globalThis.__wasmanyGPU.stats() : null;
        const goSt = WasmAny.gpuStats ? JSON.parse(WasmAny.gpuStats() || '{}') : null;
        self.postMessage({ type: 'resp', reqId, ok: true, data: { worker: st, runtime: goSt } });
        break;
      }
      case 'getHWConfig': {
        const cfg = WasmAny.getHWConfig ? JSON.parse(WasmAny.getHWConfig() || '{}') : null;
        self.postMessage({ type: 'resp', reqId, ok: true, data: cfg });
        break;
      }
      case 'setHWConfig': {
        const ok = WasmAny.setHWConfig ? !!WasmAny.setHWConfig(JSON.stringify(msg.config || {})) : false;
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: ok });
        break;
      }
      case 'triggerShake': {
        if (WasmAny.triggerShake) WasmAny.triggerShake();
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: true });
        break;
      }
      case 'pushHardwareSensor': {
        if (WasmAny.pushHardwareSensor) WasmAny.pushHardwareSensor(JSON.stringify(msg.sample || {}));
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: true });
        break;
      }
      case 'pushCameraFrame': {
        if (WasmAny.pushCameraFrame && msg.bytes) {
          const u8 = msg.bytes instanceof Uint8Array ? msg.bytes : new Uint8Array(msg.bytes);
          WasmAny.pushCameraFrame(u8, msg.width | 0, msg.height | 0);
        }
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: true });
        break;
      }
      case 'pushMicPCM16': {
        if (WasmAny.pushMicPCM16 && msg.bytes) {
          const u8 = msg.bytes instanceof Uint8Array ? msg.bytes : new Uint8Array(msg.bytes);
          WasmAny.pushMicPCM16(u8);
        }
        if (reqId) self.postMessage({ type: 'resp', reqId, ok: true, data: true });
        break;
      }
      case 'sampleSensors': {
        const snap = WasmAny.sampleSensors ? JSON.parse(WasmAny.sampleSensors() || '{}') : null;
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'sendStdin': {
        const snap = WasmAny.sendStdin ? await WasmAny.sendStdin(msg.text || '') : WasmAny.getUI();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      case 'harmonyAction': {
        const snap = WasmAny.harmonyAction ? await WasmAny.harmonyAction(msg.action || '', msg.value || '', msg.edits || []) : WasmAny.getUI();
        self.postMessage({ type: 'resp', reqId, ok: true, data: snap });
        break;
      }
      default:
        throw new Error('Unknown worker command: ' + cmd);
    }
  } catch (err) {
    self.postMessage({ type: 'resp', reqId, ok: false, error: String((err && err.message) || err) });
  }
};
