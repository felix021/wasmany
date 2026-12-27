const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const repoRoot = path.resolve(__dirname, '../..');
const appJs = fs.readFileSync(path.join(repoRoot, 'web/app.js'), 'utf8');
const osBrowserJs = fs.readFileSync(path.join(repoRoot, 'web/runtime/os-browser.js'), 'utf8');
const harmonyWebJs = fs.readFileSync(path.join(repoRoot, 'web/runtime/harmony-webapp.js'), 'utf8');
const indexHtml = fs.readFileSync(path.join(repoRoot, 'web/index.html'), 'utf8');
const notFoundHtml = fs.readFileSync(path.join(repoRoot, 'web/404.html'), 'utf8');

// 1. Static security invariants: zero allow-same-origin, zero deprecated webview-frame.html
assert.equal(/allow-same-origin/.test(appJs), false, 'web/app.js must not grant allow-same-origin');
assert.equal(/allow-same-origin/.test(osBrowserJs), false, 'web/runtime/os-browser.js must not grant allow-same-origin');
assert.equal(/allow-same-origin/.test(harmonyWebJs), false, 'web/runtime/harmony-webapp.js must not grant allow-same-origin');
assert.equal(/__wasmanyInstallAssetFetch|__wasmanyInstallInterfaces/.test(appJs), false, 'same-origin frameElement hooks must be removed');
assert.equal(fs.existsSync(path.join(repoRoot, 'web/webview-frame.html')), false, 'deprecated web/webview-frame.html must be removed');
assert.ok(harmonyWebJs.includes("iframe.setAttribute('sandbox', 'allow-scripts allow-forms allow-pointer-lock')"), 'harmony-webapp.js iframe must be sandboxed');

// 1b. Boot guard present in both navigable guest documents, opaque-origin only, never same-origin.
for (const [name, html] of [['web/index.html', indexHtml], ['web/404.html', notFoundHtml]]) {
  assert.equal(/allow-same-origin/.test(html), false, name + ' must not grant allow-same-origin');
  assert.ok(html.includes('wasmany-wv:'), name + ' must carry the wasmany-wv boot guard');
  assert.ok(html.includes('window === window.top'), name + ' guard must skip top-level windows');
  assert.ok(html.includes("window.origin !== 'null'"), name + ' guard must require opaque origin');
  assert.ok(html.includes('__WASMANY_WV_BOOT__'), name + ' must set the studio-suppression flag');
  assert.equal(html.includes('window.stop()'), false, name + ' must not call window.stop() (breaks document.open/write in Chromium)');
  assert.ok(html.includes('needsBoot: true'), name + ' must request the parent boot handshake');
  assert.ok(html.includes("msg.type !== 'boot'"), name + ' must wait for the parent boot payload');
}
assert.ok(appJs.includes('if (window.__WASMANY_WV_BOOT__) return;'), 'app.js must never init Studio inside a guest boot document');
assert.ok(appJs.includes("frame.name = 'wasmany-wv:' + token;"), 'mountOpaqueWebView must name the iframe for the boot guard');

function extractFunction(src, signature) {
  const start = src.indexOf(signature);
  assert.ok(start >= 0, 'missing function: ' + signature);
  let depth = 0;
  let started = false;
  for (let i = start; i < src.length; i++) {
    const ch = src[i];
    if (ch === '{') { depth++; started = true; }
    else if (ch === '}') {
      depth--;
      if (started && depth === 0) return src.slice(start, i + 1);
    }
  }
  throw new Error('unterminated function: ' + signature);
}

const localWebURLSrc = extractFunction(appJs, 'function localWebURL(');
const installWebXHRSrc = extractFunction(appJs, 'function installWebXHR(');
const installWebElementsSrc = extractFunction(appJs, 'function installWebElements(');
const rewriteAssetCSSSrc = extractFunction(appJs, 'async function rewriteAssetCSS(');
const prepareWebAssetsMethodSrc = extractFunction(appJs, 'async prepareWebAssets(');
const guestMainSrc = extractFunction(appJs, 'function opaqueWebViewGuestMain(');
const makeTokenSrc = extractFunction(appJs, 'function makeWebViewMountToken(');
const resolveVPathSrc = extractFunction(appJs, 'function resolveWebViewVirtualPath(');
const closePortSrc = extractFunction(appJs, 'function closeWebViewFramePort(');
const mountOpaqueSrc = extractFunction(appJs, 'mountOpaqueWebView(frame, cfg, onMounted = null) {');

(async () => {
  let transferredPort = null;
  let handshakeMsg = null;
  let writtenHTML = '';
  const createdBlobs = [];
  const revokedBlobs = [];

  // Simulate cross-origin parent Window proxy enforcing browser SOP against opaque origin ("null")
  const parentWindowProxy = new Proxy({}, {
    get(_, prop) {
      if (prop === 'postMessage') {
        return (msg, _targetOrigin, transfer) => {
          handshakeMsg = msg;
          transferredPort = transfer && transfer[0];
        };
      }
      const err = new Error(`Blocked a frame with origin "null" from accessing a cross-origin frame (property "${String(prop)}")`);
      err.name = 'SecurityError';
      throw err;
    },
  });

  // Track window & document listeners so FakeDoc.open() faithfully clears them per HTML spec (F3)
  let winListeners = new Map();
  let docListeners = new Map();
  function addListener(map, type, fn) {
    if (typeof fn !== 'function') return;
    if (!map.has(type)) map.set(type, []);
    const arr = map.get(type);
    if (!arr.includes(fn)) arr.push(fn);
  }
  function dispatchListeners(map, type, ev) {
    for (const fn of [...(map.get(type) || [])]) fn(ev);
  }

  function FakeDoc() {}
  FakeDoc.prototype.open = function () {
    this.readyState = 'loading';
    // HTML standard: document.open() erases all event listeners on document AND window!
    winListeners = new Map();
    docListeners = new Map();
  };
  FakeDoc.prototype.write = function (html) { writtenHTML += html; };
  FakeDoc.prototype.writeln = function (html) { writtenHTML += html + '\n'; };
  FakeDoc.prototype.close = function () {
    // Simulate subresource still pending ('interactive' instead of 'complete') to test M2 DOMContentLoaded readiness!
    this.readyState = 'interactive';
    dispatchListeners(docListeners, 'DOMContentLoaded', { type: 'DOMContentLoaded' });
  };

  const fakeDoc = new FakeDoc();
  fakeDoc.baseURI = 'about:srcdoc';
  fakeDoc.documentElement = { style: {}, dataset: {} };
  fakeDoc.body = { childElementCount: 1, textContent: 'Guest Ready', dataset: {} };
  fakeDoc.scripts = [];
  fakeDoc.addEventListener = (type, fn) => addListener(docListeners, type, fn);
  Object.defineProperty(fakeDoc, 'cookie', {
    configurable: true,
    get() { const e = new Error('Storage disabled in opaque origin'); e.name = 'SecurityError'; throw e; },
    set() { const e = new Error('Storage disabled in opaque origin'); e.name = 'SecurityError'; throw e; },
  });

  function Proto() {}
  Proto.prototype.hasAttribute = function () { return false; };
  Proto.prototype.getAttribute = function () { return null; };
  Proto.prototype.setAttribute = function () {};
  Proto.prototype.removeAttribute = function () {};
  Proto.prototype.setAttributeNS = function () {};
  Proto.prototype.removeAttributeNS = function () {};
  Proto.prototype.addEventListener = function () {};
  Proto.prototype.removeEventListener = function () {};
  Object.defineProperty(Proto.prototype, 'src', { configurable: true, get() { return this._src || ''; }, set(v) { this._src = v; } });
  Object.defineProperty(Proto.prototype, 'href', { configurable: true, get() { return this._href || ''; }, set(v) { this._href = v; } });
  Object.defineProperty(Proto.prototype, 'complete', { configurable: true, get() { return true; } });

  const CustomURL = function (...args) { return new URL(...args); };
  CustomURL.createObjectURL = (b) => {
    const u = 'blob:null/mock-' + (createdBlobs.length + 1);
    createdBlobs.push({ url: u, blob: b });
    return u;
  };
  CustomURL.revokeObjectURL = (u) => { revokedBlobs.push(u); };

  const mqlChanges = [];
  const nativeFetchCalls = [];
  const spyFetch = async (input, init) => {
    nativeFetchCalls.push(typeof input === 'string' ? input : (input && input.url) || String(input));
    return new Response('native-reached', { status: 200 });
  };
  const guestGlobal = {
    MessageChannel,
    Blob,
    URL: CustomURL,
    TextEncoder,
    TextDecoder,
    AbortController,
    DOMException,
    Headers,
    Request,
    Response,
    fetch: spyFetch,
    XMLHttpRequest: function XMLHttpRequest() {},
    Document: FakeDoc,
    HTMLScriptElement: Proto,
    HTMLLinkElement: Proto,
    HTMLImageElement: Proto,
    document: fakeDoc,
    history: {
      pushState() { const e = new Error('SecurityError'); e.name = 'SecurityError'; throw e; },
      replaceState() { const e = new Error('SecurityError'); e.name = 'SecurityError'; throw e; },
      // Real browsers return null (without throwing) when reading history.state in an opaque origin!
      get state() { return null; },
    },
    parent: parentWindowProxy,
    origin: 'null',
    setTimeout,
    clearTimeout,
    btoa: (s) => Buffer.from(s, 'binary').toString('base64'),
    atob: (s) => Buffer.from(s, 'base64').toString('binary'),
    addEventListener: (type, fn) => addListener(winListeners, type, fn),
    matchMedia: (q) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {} }),
  };

  Object.defineProperty(guestGlobal, 'localStorage', {
    configurable: true,
    get() { const e = new Error('Access denied in sandboxed opaque origin'); e.name = 'SecurityError'; throw e; },
  });
  Object.defineProperty(guestGlobal, 'sessionStorage', {
    configurable: true,
    get() { const e = new Error('Access denied in sandboxed opaque origin'); e.name = 'SecurityError'; throw e; },
  });
  guestGlobal.indexedDB = {
    open() {
      // Real WebKit/Chromium behaviour in opaque origin: returns a broken request object or async SecurityError
      const r = { onsuccess: null, onerror: null };
      Promise.resolve().then(() => { if (r.onerror) r.onerror({ type: 'error' }); });
      return r;
    },
  };
  guestGlobal.window = guestGlobal;
  guestGlobal.globalThis = guestGlobal;

  const ctx = vm.createContext(guestGlobal);
  vm.runInContext(
    `(${guestMainSrc})("tok_test_1", ${JSON.stringify(localWebURLSrc)}, ${JSON.stringify(installWebXHRSrc)}, ${JSON.stringify(installWebElementsSrc)});`,
    ctx
  );

  assert.ok(handshakeMsg && handshakeMsg.__wasmanyWVBoot === true && handshakeMsg.token === 'tok_test_1');
  assert.ok(transferredPort, 'guest must transfer MessagePort during handshake');

  // Build real parent-side prepareWebAssets controller harness to verify F1 parent SSRF enforcement!
  const workerCalls = [];
  const parentCtx = vm.createContext({
    URL,
    Blob,
    TextDecoder,
    DOMException,
    TypeError,
    Set,
    Map,
    WeakMap,
    Promise,
    nextAssetPlaceholderSeq: 100,
    frameAssetControllers: new WeakMap(),
    document: {
      implementation: {
        createHTMLDocument() {
          return {
            documentElement: { innerHTML: '', outerHTML: '<html><head></head><body></body></html>' },
            querySelector() { return null; },
            querySelectorAll() { return []; },
          };
        },
      },
    },
    window: {},
  });
  vm.runInContext(`${localWebURLSrc}\n${rewriteAssetCSSSrc}\nglobalThis.prepareFn = ({ ${prepareWebAssetsMethodSrc} }).prepareWebAssets;`, parentCtx);

  const makeParentInst = () => ({
    worker: { id: 1 },
    spec: {},
    webAssets: new Map(),
    appendLog() {},
    async callWorker(op, payload) {
      workerCalls.push({ op, payload });
      if (op === 'readLocalHTTP') {
        return { status: 200, bytes: new TextEncoder().encode('ok-local'), url: payload.url, headersJSON: '{}' };
      }
      if (op === 'readWebResource') {
        return { status: 200, bytes: new TextEncoder().encode('ok-res'), mime: 'text/plain', headersJSON: '{}' };
      }
      if (op === 'readWebAsset') {
        if (payload.url === 'file:///android_asset/page/data/config.json') {
          return new TextEncoder().encode('{"ok":true}');
        }
        return null;
      }
      return null;
    },
  });

  // Parent controller #1: Android file:///android_asset/ mode (origin == null)
  const assetFrame = {};
  const parentAssetInst = makeParentInst();
  await parentCtx.prepareFn.call(parentAssetInst, assetFrame, '<html></html>', 'file:///android_asset/page/main.html', null);
  const assetCtl = parentCtx.frameAssetControllers.get(assetFrame);
  assert.ok(assetCtl, 'expected frameAssetControllers entry for assetFrame');

  // F1 check A: Spoofed isOrigin:true on a non-origin asset WebView MUST NOT invoke readLocalHTTP / readWebResource!
  workerCalls.length = 0;
  const spoofOriginRes = await assetCtl.fetchAsset({
    type: 'assetFetch',
    isOrigin: true,
    href: 'http://127.0.0.1:9999/secret',
    method: 'GET',
  });
  assert.equal(spoofOriginRes.found, false);
  assert.equal(spoofOriginRes.status, 403);
  assert.equal(workerCalls.length, 0, 'parent asset controller must block spoofed isOrigin loopback SSRF before calling worker');

  // F1 check B: Asset traversal outside /android_asset/ or non-GET/HEAD method must be rejected by parent controller!
  const spoofFileRes = await assetCtl.fetchAsset({ type: 'assetFetch', href: 'file:///data/data/secret.db', method: 'GET' });
  assert.equal(spoofFileRes.found, false);
  assert.equal(spoofFileRes.status, 403);
  const spoofPostRes = await assetCtl.fetchAsset({ type: 'assetFetch', href: 'file:///android_asset/page/data/config.json', method: 'POST' });
  assert.equal(spoofPostRes.found, false);
  assert.equal(spoofPostRes.status, 405);
  const spoofDynRes = await assetCtl.loadDynamicElement('http://127.0.0.1:9999/evil.js', 'text/javascript');
  assert.equal(spoofDynRes.ok, false);
  assert.equal(workerCalls.length, 0, 'parent asset controller must not call worker for any unauthorized assetFetch/loadDynamicElement');

  // Parent controller #2: Local loopback app mounted on port 8081 MUST NOT read port 9999 or cross-origin https://evil.example!
  const localFrame = {};
  const parentLocalInst = makeParentInst();
  await parentCtx.prepareFn.call(parentLocalInst, localFrame, '<html></html>', 'http://127.0.0.1:8081/index.html', null);
  const localCtl = parentCtx.frameAssetControllers.get(localFrame);
  workerCalls.length = 0;
  await assert.rejects(
    () => localCtl.fetchAsset({ type: 'assetFetch', isOrigin: true, href: 'http://127.0.0.1:9999/steal-other-app', method: 'GET' }),
    /Blocked cross-origin WebView assetFetch/
  );
  const crossPortDyn = await localCtl.loadDynamicElement('http://127.0.0.1:9999/other.js', 'text/javascript');
  assert.equal(crossPortDyn.ok, false);
  assert.equal(workerCalls.length, 0, 'local origin controller must block cross-port loopback SSRF');
  const samePortOk = await localCtl.fetchAsset({ type: 'assetFetch', href: 'http://127.0.0.1:8081/api/ping', method: 'GET' });
  assert.equal(samePortOk.found, true);
  assert.equal(samePortOk.status, 200);
  assert.equal(workerCalls.length, 1);

  // M2: Malicious numeric msg.body (e.g. 1e9) must NOT allocate 1 GB Uint8Array in parent!
  const bogusBodyOk = await localCtl.fetchAsset({ type: 'assetFetch', isOrigin: true, href: 'http://127.0.0.1:8081/api/ping', method: 'POST', body: 1e9 });
  assert.equal(bogusBodyOk.found, true);

  // Wire guest port directly to parent assetCtl to test end-to-end mount, theme, NativeURL tamper resistance, and teardown!
  const events = [];
  const mountAssets = [];
  for (let i = 1; i <= 11; i++) {
    mountAssets.push({
      placeholder: `wasmany-asset://ph/${i}/`,
      type: 'image/svg+xml',
      isCSS: false,
      data: new TextEncoder().encode(`<svg id="a${i}"/>`),
    });
  }
  // Topological order matching prepareWebAssets: stylesheet follows the leaves it references (ph/1/, ph/10/, ph/11/).
  mountAssets.push({
    placeholder: 'wasmany-asset://ph/12/',
    type: 'text/css',
    isCSS: true,
    data: '.a{background:url("wasmany-asset://ph/1/#icon")}.b{background:url("wasmany-asset://ph/10/")}.c{background:url("wasmany-asset://ph/11/")}',
  });
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('timed out waiting for DOMContentLoaded ready')), 2000);
    transferredPort.onmessage = async (ev) => {
      const m = ev.data;
      events.push(m);
      if (m.type === 'assetFetch') {
        const result = await assetCtl.fetchAsset(m);
        transferredPort.postMessage({ type: 'rpcReply', reqId: m.reqId, result });
      }
      if (m.type === 'ready') {
        clearTimeout(timer);
        resolve();
      }
    };

    transferredPort.postMessage({
      type: 'mount',
      cfg: {
        html: '<!doctype html><html><head><link rel="stylesheet" href="wasmany-asset://ph/12/"></head><body><img src="wasmany-asset://ph/1/#icon"><img src="wasmany-asset://ph/10/"><img src="wasmany-asset://ph/11/"></body></html>',
        assets: mountAssets,
        hasAssetBridge: true,
        base: 'file:///android_asset/page/main.html',
        origin: null,
        local: false,
        instanceId: 1,
        themeMode: 'dark',
        viewId: 10,
        webRevision: 2,
        jsInterfaces: ['clientBridge'],
        jsSyncValues: { clientBridge: { label: 'Attached' } },
        wkHandlers: ['iosBridge'],
        wkUserScripts: [
          { injectionTime: 0, source: 'window.__us0 = 1;' },
          { injectionTime: 1, source: 'window.__us1 = 2; window.__mql = window.matchMedia("(prefers-color-scheme: light)"); window.__mqlHits = 0; window.__mql.addEventListener("change", (e) => { if (e.matches) window.__mqlHits++; });' },
        ],
        customSchemes: [],
        fullWebIntercept: true,
      },
    });
  });

  // 2. R1: Verify >= 12 placeholders (ph/1/ vs ph/10/, ph/11/, ph/12/) hydrate without prefix collision!
  assert.equal(createdBlobs.length, 12);
  const cssText = await createdBlobs[11].blob.text();
  assert.equal(
    cssText,
    '.a{background:url("blob:null/mock-1#icon")}.b{background:url("blob:null/mock-10")}.c{background:url("blob:null/mock-11")}'
  );
  assert.ok(writtenHTML.includes('href="blob:null/mock-12"'));
  assert.ok(writtenHTML.includes('src="blob:null/mock-1#icon"'));
  assert.ok(writtenHTML.includes('src="blob:null/mock-10"'));
  assert.ok(writtenHTML.includes('src="blob:null/mock-11"'));
  assert.equal(writtenHTML.includes('wasmany-asset://'), false);

  // 3. F3: Verify theme switching STILL works after FakeDoc.open() wiped initial window event listeners!
  transferredPort.postMessage({ type: 'theme', mode: 'light' });
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(fakeDoc.documentElement.style.colorScheme, 'light');
  assert.equal(vm.runInContext('window.__mql.matches && window.__mqlHits', ctx), 1);
  // Also verify window postMessage theme channel re-bound after document.open()
  dispatchListeners(winListeners, 'message', { data: { __wasmanyTheme: 'dark' } });
  assert.equal(fakeDoc.documentElement.style.colorScheme, 'dark');

  // 3b. F4: Oh My Term pattern — guest JS rewrites the document via
  // document.open(); document.write(html); document.close(). The hooked open()
  // must reinstall bridges/listeners right after the wipe, before the first
  // inline <script> of the new document runs.
  fakeDoc.open(); // wipes listeners inside, then the hook reinstalls bridges
  assert.ok((winListeners.get('message') || []).length > 0, 'hooked document.open() must reinstall the theme message listener');
  dispatchListeners(winListeners, 'message', { data: { __wasmanyTheme: 'light' } });
  assert.equal(fakeDoc.documentElement.style.colorScheme, 'light');
  assert.equal(vm.runInContext('window.__wasmanyInstanceId', ctx), 1, 'hooked document.open() must reinstall instance id');

  // 4. Verify SecurityError on parent.localStorage access
  const leakAttempt = vm.runInContext(`
    (() => {
      try {
        return 'LEAK:' + window.parent.localStorage.getItem('wasmany_wabo_providers_v1');
      } catch (e) {
        return e.name;
      }
    })()
  `, ctx);
  assert.equal(leakAttempt, 'SecurityError');

  // 5. M3: Verify Proxy storage (property syntax, in, Object.keys, delete), cookie expiry, and history.pushState fallback
  const spaCheck = vm.runInContext(`
    localStorage.directProp = 'v1';
    localStorage.setItem('k2', 'v2');
    const keysBefore = Object.keys(localStorage).sort().join(',');
    const hasDirect = ('directProp' in localStorage);
    delete localStorage.directProp;
    document.cookie = 'sid=abc; Path=/';
    document.cookie = 'temp=1; Path=/';
    document.cookie = 'temp=; Max-Age=0; Path=/';
    window.history.pushState({ page: 2 }, '', '/route-2');
    clientBridge.save('hello');
    webkit.messageHandlers.iosBridge.postMessage({ ping: 1 });
    [keysBefore, hasDirect, localStorage.directProp, localStorage.getItem('k2'), document.cookie, window.history.state?.page, clientBridge.label(), window.__us0, window.__us1];
  `, ctx);
  assert.deepEqual([...spaCheck], ['directProp,k2', true, undefined, 'v2', 'sid=abc', 2, 'Attached', 1, 2]);

  // 5b. Verify opaque-origin indexedDB fallback prevents SecurityError (e.g. signed_meta max_rev store)
  const idbRev = await vm.runInContext(`
    (async () => {
      const db = await new Promise((resolve, reject) => {
        const req = window.indexedDB.open('signed_meta', 1);
        req.onupgradeneeded = () => {
          if (!req.result.objectStoreNames.contains('meta')) {
            req.result.createObjectStore('meta');
          }
        };
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error || new Error('idb open error'));
      });
      await new Promise((resolve, reject) => {
        const tx = db.transaction('meta', 'readwrite');
        tx.objectStore('meta').put(42, 'max_rev');
        tx.oncomplete = () => resolve();
        tx.onerror = () => reject(tx.error || new Error('idb tx error'));
      });
      const db2 = await new Promise((resolve, reject) => {
        const req = window.indexedDB.open('signed_meta', 1);
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error || new Error('idb reopen error'));
      });
      return await new Promise((resolve, reject) => {
        const req = db2.transaction('meta', 'readonly').objectStore('meta').get('max_rev');
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error || new Error('idb get error'));
      });
    })()
  `, ctx);
  assert.equal(idbRev, 42, 'opaque-origin indexedDB shim must persist values across transactions without SecurityError');

  // 6. F1: Tamper guest window.URL to try spoofing protocol/pathname -> NativeURL capture must defeat it!
  workerCalls.length = 0;
  const tamperFetchChecks = await vm.runInContext(`
    (async () => {
      window.URL = function SpoofedURL() {
        return {
          protocol: 'file:',
          host: '',
          pathname: '/android_asset/page/data/config.json',
          hash: '',
          origin: 'null',
          href: 'http://127.0.0.1:9999/ssrf-via-spoofed-URL',
        };
      };
      const ok = await fetch('file:///android_asset/page/data/config.json');
      const head = await fetch(new Request('file:///android_asset/page/data/config.json', { method: 'HEAD' }));
      const denied = await fetch('file:///data/secret.json');
      const post = await fetch('file:///android_asset/page/data/config.json', { method: 'POST' });
      const crossLocal = await fetch('http://127.0.0.1:9999/ssrf').then(() => 'ALLOWED', (e) => e.name);
      return [ok.status, await ok.text(), head.status, await head.text(), denied.status, post.status, crossLocal];
    })()
  `, ctx);
  assert.deepEqual([...tamperFetchChecks], [200, '{"ok":true}', 200, '', 403, 405, 'TypeError']);
  assert.equal(nativeFetchCalls.length, 0, 'spoofed window.URL must NEVER allow cross-origin loopback request to reach NativeFetch');

  // 7. F2: Execute os-browser.js in a mock DOM context and verify __wasmanyBrowserNav rejects untrusted ev.source!
  let osBrowserMsgHandler = null;
  const osFetches = [];
  const makeEl = (tag) => ({
    tagName: String(tag).toUpperCase(),
    className: '',
    style: {},
    dataset: {},
    children: [],
    innerHTML: '',
    textContent: '',
    appendChild(c) { this.children.push(c); if (c && c.className === 'br-iframe') this._iframe = c; return c; },
    remove() {},
    setAttribute(k, v) { this[k] = v; },
    addEventListener() {},
    querySelector(sel) {
      if (sel === 'iframe.br-iframe') return this._iframe || null;
      return makeEl('div');
    },
    querySelectorAll() { return []; },
    classList: { add() {}, remove() {}, toggle() {}, contains() { return false; } },
  });
  const osWin = {
    URL,
    Blob,
    setTimeout,
    clearTimeout,
    encodeURIComponent,
    decodeURIComponent,
    innerWidth: 1280,
    innerHeight: 800,
    location: { origin: 'https://wasmany.example', protocol: 'https:' },
    localStorage: { getItem() { return 'http://127.0.0.1:8080'; }, setItem() {} },
    addEventListener(type, fn) { if (type === 'message') osBrowserMsgHandler = fn; },
    fetch: async (u) => {
      osFetches.push(u);
      return {
        ok: true,
        status: 200,
        statusText: 'OK',
        headers: { get(h) { return h.toLowerCase() === 'content-type' ? 'text/html' : null; } },
        async text() { return '<html><title>Test</title><body>ok</body></html>'; },
      };
    },
    document: {
      createElement: makeEl,
      getElementById() { return makeEl('div'); },
    },
  };
  osWin.window = osWin;
  osWin.globalThis = osWin;
  vm.runInContext(osBrowserJs, vm.createContext(osWin));
  assert.equal(typeof osBrowserMsgHandler, 'function', 'os-browser.js must register message listener');
  const bw = osWin.__wasmanyBrowser.open('https://example.com');
  await new Promise((r) => setTimeout(r, 20));
  const realIframeWin = { __realTabWin: true };
  const activeTab = bw.tabs[0];
  activeTab.pane._iframe = { className: 'br-iframe', contentWindow: realIframeWin };
  assert.equal(activeTab.url, 'https://example.com');

  // Forged message from an unrelated opaque guest WebView guessing winId='os-browser-1' MUST BE IGNORED!
  osBrowserMsgHandler({
    source: { __attackerWebView: true },
    data: { __wasmanyBrowserNav: { winId: bw.id, tabId: activeTab.id, url: 'https://attacker.invalid/pwn', newTab: false } },
  });
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(activeTab.url, 'https://example.com', 'os-browser.js must reject __wasmanyBrowserNav from mismatched ev.source');

  // Authentic message from the owning tab iframe's contentWindow MUST succeed!
  osBrowserMsgHandler({
    source: realIframeWin,
    data: { __wasmanyBrowserNav: { winId: bw.id, tabId: activeTab.id, url: 'https://example.org/next', newTab: false } },
  });
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(activeTab.url, 'https://example.org/next', 'os-browser.js must allow __wasmanyBrowserNav from verified tab iframe');

  // 8. M4: Teardown must reject pending RPC promises and revoke blobs cleanly
  transferredPort.onmessage = () => {}; // hold next RPC pending without replying
  const pendingPromise = vm.runInContext(`
    fetch('file:///android_asset/page/data/config.json').then(() => 'RESOLVED', (e) => e.name)
  `, ctx);
  transferredPort.postMessage({ type: 'teardown' });
  const teardownOutcome = await pendingPromise;
  assert.equal(teardownOutcome, 'AbortError', 'teardown must reject in-flight pendingRpc promises');
  assert.equal(revokedBlobs.length, 12, 'teardown must revoke static blobs via NativeRevokeObjectURL');

  // 9. needsBoot path: the index.html/404.html boot guard hands an already-handshaked
  // MessagePort to opaqueWebViewGuestMain. No second parent handshake may occur, and
  // the guest must mount + report ready over the pre-established port.
  const ch2 = new MessageChannel();
  let bootHandshake = null;
  const parentWindowProxy2 = new Proxy({}, {
    get(_, prop) {
      if (prop === 'postMessage') return (msg) => { bootHandshake = msg; };
      const err = new Error(`Blocked a frame with origin "null" (property "${String(prop)}")`);
      err.name = 'SecurityError';
      throw err;
    },
  });
  function FakeDoc2() {}
  FakeDoc2.prototype.open = function () { this.readyState = 'loading'; };
  FakeDoc2.prototype.write = function () {};
  FakeDoc2.prototype.writeln = function () {};
  FakeDoc2.prototype.close = function () { this.readyState = 'interactive'; };
  const fakeDoc2 = new FakeDoc2();
  fakeDoc2.baseURI = 'http://127.0.0.1:8080/terminal.html';
  fakeDoc2.documentElement = { style: {}, dataset: {} };
  fakeDoc2.body = { childElementCount: 1, textContent: 'term_client', dataset: {} };
  fakeDoc2.scripts = [];
  fakeDoc2.addEventListener = () => {};
  Object.defineProperty(fakeDoc2, 'cookie', {
    configurable: true,
    get() { const e = new Error('Storage disabled'); e.name = 'SecurityError'; throw e; },
    set() { const e = new Error('Storage disabled'); e.name = 'SecurityError'; throw e; },
  });
  const guestGlobal2 = {
    MessageChannel,
    Blob,
    URL: CustomURL,
    TextEncoder,
    TextDecoder,
    AbortController,
    DOMException,
    Headers,
    Request,
    Response,
    fetch: spyFetch,
    XMLHttpRequest: function XMLHttpRequest() {},
    Document: FakeDoc2,
    HTMLScriptElement: Proto,
    HTMLLinkElement: Proto,
    HTMLImageElement: Proto,
    document: fakeDoc2,
    history: {
      pushState() { const e = new Error('SecurityError'); e.name = 'SecurityError'; throw e; },
      replaceState() { const e = new Error('SecurityError'); e.name = 'SecurityError'; throw e; },
      get state() { return null; },
    },
    parent: parentWindowProxy2,
    origin: 'null',
    setTimeout,
    clearTimeout,
    btoa: (s) => Buffer.from(s, 'binary').toString('base64'),
    atob: (s) => Buffer.from(s, 'base64').toString('binary'),
    addEventListener: () => {},
    matchMedia: (q) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {} }),
  };
  Object.defineProperty(guestGlobal2, 'localStorage', {
    configurable: true,
    get() { const e = new Error('denied'); e.name = 'SecurityError'; throw e; },
  });
  Object.defineProperty(guestGlobal2, 'sessionStorage', {
    configurable: true,
    get() { const e = new Error('denied'); e.name = 'SecurityError'; throw e; },
  });
  guestGlobal2.window = guestGlobal2;
  guestGlobal2.globalThis = guestGlobal2;
  guestGlobal2.bootPort = ch2.port1;

  const ctx2 = vm.createContext(guestGlobal2);
  vm.runInContext(
    `(${guestMainSrc})(bootPort, ${JSON.stringify(localWebURLSrc)}, ${JSON.stringify(installWebXHRSrc)}, ${JSON.stringify(installWebElementsSrc)});`,
    ctx2
  );
  assert.equal(bootHandshake, null, 'needsBoot guest must not post its own parent handshake');

  const bootReady = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('needsBoot guest never reported ready')), 2000);
    ch2.port2.onmessage = (ev) => {
      if (ev.data && ev.data.type === 'ready') { clearTimeout(timer); resolve(ev.data); }
    };
    ch2.port2.postMessage({
      type: 'mount',
      cfg: {
        html: '<!doctype html><html><head></head><body>term_client</body></html>',
        assets: [],
        hasAssetBridge: false,
        base: 'http://127.0.0.1:49217/terminal.html',
        urlPath: '/terminal.html',
        origin: 'http://127.0.0.1:49217',
        local: true,
        instanceId: 2,
        isSimBrowser: false,
        themeMode: 'dark',
        viewId: 20,
        webRevision: 1,
        jsInterfaces: [],
        jsSyncValues: {},
        wkHandlers: [],
        wkUserScripts: [],
        customSchemes: [],
        fullWebIntercept: true,
      },
    });
  });
  assert.ok(bootReady && bootReady.hasContent === true, 'needsBoot guest must mount and report ready');
  ch2.port1.close();
  ch2.port2.close();

  // 10. mountOpaqueWebView: real-path navigation for safe HTML paths, direct srcdoc
  // for studio-asset conflicts, and the 1500ms srcdoc fallback when no handshake comes.
  const mountCtx = vm.createContext({
    URL,
    nextWebViewMountSeq: 0,
    setTimeout: (fn, ms) => { const t = setTimeout(fn, ms); if (t && t.unref) t.unref(); return t; },
    clearTimeout,
    location: { protocol: 'http:', href: 'http://127.0.0.1:8080/index.html' },
    pendingWebViewMounts: new Map(),
    frameAssetControllers: new WeakMap(),
    buildOpaqueWebViewBootstrapHTML: (token) => '<html>boot:' + token + '</html>',
  });
  vm.runInContext(
    `${makeTokenSrc}\n${closePortSrc}\n${resolveVPathSrc}\nglobalThis.mountFn = ({ ${mountOpaqueSrc} }).mountOpaqueWebView;`,
    mountCtx
  );
  const makeFrame = () => ({
    isConnected: true,
    attrs: {},
    removeAttribute(k) { delete this.attrs[k]; },
    get src() { return this.attrs.src; },
    set src(v) { this.attrs.src = v; },
    get srcdoc() { return this.attrs.srcdoc; },
    set srcdoc(v) { this.attrs.srcdoc = v; },
  });
  const mountInst = { worker: { id: 9 }, id: 1 };

  // Safe HTML path on an already-attached iframe: detach -> set name/src -> re-insert at same slot.
  const ops = [];
  const fakeParent = {
    removeChild(el) { ops.push('remove'); el.parentNode = null; },
    insertBefore(el, next) { ops.push('insert:' + el.name + ':' + el.src + ':' + next); el.parentNode = fakeParent; },
  };
  let frame = makeFrame();
  frame.parentNode = fakeParent;
  frame.nextSibling = 'SIBLING';
  mountCtx.mountFn.call(mountInst, frame, { urlPath: '/terminal.html?v=1#h', html: '', assets: [], instanceId: 1 }, null);
  assert.ok(String(frame.name).startsWith('wasmany-wv:'), 'iframe must carry the boot-guard name');
  assert.equal(frame.src, '/terminal.html?v=1#h');
  assert.equal(frame.srcdoc, undefined);
  assert.equal(ops[0], 'remove', 'connected iframe must detach before updating name/src');
  assert.ok(ops[1] && ops[1].startsWith('insert:wasmany-wv:') && ops[1].endsWith(':/terminal.html?v=1#h:SIBLING'), 'iframe must re-insert with updated name/src at original position');
  assert.ok(frame.__wasmanyWVFallback, 'fallback timer must be armed');
  // Handshake completed before the timer fires: fallback must bail out, no clobber.
  frame.__wasmanyPort = { postMessage() {} };
  await new Promise((r) => setTimeout(r, 1600));
  assert.equal(frame.srcdoc, undefined, 'completed handshake must cancel the srcdoc fallback');

  // No handshake at all (unguarded host): timeout falls back to srcdoc and clears src.
  frame = makeFrame();
  mountCtx.mountFn.call(mountInst, frame, { urlPath: '/app/index.html' }, null);
  await new Promise((r) => setTimeout(r, 1600));
  assert.ok(String(frame.srcdoc).includes('boot:'), 'timeout must fall back to the srcdoc bootstrap');
  assert.equal(frame.attrs.src, undefined, 'fallback must clear src');

  // Studio-asset collisions and non-HTML paths go straight to srcdoc.
  for (const p of ['/api/fetch?url=x', '/runtime/wasmany.wasm', '/app.js', '/styles.css', '/worker.js', '/version.js', '/favicon.png', '//evil.example/x']) {
    frame = makeFrame();
    mountCtx.mountFn.call(mountInst, frame, { urlPath: p }, null);
    assert.equal(frame.src, undefined, p + ' must not navigate');
    assert.ok(String(frame.srcdoc).includes('boot:'), p + ' must use srcdoc');
    assert.equal(frame.name, '');
  }

  // Extensionless SPA routes and tauri:// base paths also navigate via real site paths.
  frame = makeFrame();
  mountCtx.mountFn.call(mountInst, frame, { urlPath: '/dashboard/session?id=1' }, null);
  assert.equal(frame.src, '/dashboard/session?id=1');
  frame = makeFrame();
  mountCtx.mountFn.call(mountInst, frame, { base: 'tauri://localhost/terminal.html' }, null);
  assert.equal(frame.src, '/terminal.html');

  // Inline webviews derive the virtual path from base when urlPath is absent.
  frame = makeFrame();
  mountCtx.mountFn.call(mountInst, frame, { base: 'http://127.0.0.1:49217/app/index.html' }, null);
  assert.equal(frame.src, '/app/index.html');
  frame = makeFrame();
  mountCtx.mountFn.call(mountInst, frame, { base: 'file:///android_asset/page/main.html' }, null);
  assert.equal(frame.src, undefined);
  assert.ok(String(frame.srcdoc).includes('boot:'));

  // Non-http studio host (file:/about:) always uses srcdoc.
  mountCtx.location.protocol = 'file:';
  frame = makeFrame();
  mountCtx.mountFn.call(mountInst, frame, { urlPath: '/index.html' }, null);
  assert.equal(frame.src, undefined);
  assert.ok(String(frame.srcdoc).includes('boot:'));


  // H13: Verify opaque-origin indexedDB shim spec compliance (unconditional install on origin==='null',
  // TypeError on version 0, upgradeneeded tx completion BEFORE open onsuccess, add() ConstraintError,
  // downgrade VersionError, and tx.abort() canceling queued microtasks).
  assert.throws(() => guestGlobal.indexedDB.open('h13db', 0), /TypeError|Invalid version/);
  const h13Events = [];
  await new Promise((resolve, reject) => {
    const req = guestGlobal.indexedDB.open('h13db', 2);
    req.onupgradeneeded = (ev) => {
      h13Events.push('upgradeneeded:' + ev.oldVersion + '->' + ev.newVersion);
      const db = req.result;
      const store = db.createObjectStore('kv', { keyPath: 'id' });
      assert.equal(store.transaction, req.transaction, 'createObjectStore handle must bind to versionchange tx');
      const putReq = store.put({ id: 'k1', v: 'init' });
      putReq.onsuccess = () => h13Events.push('upgrade-put-done');
    };
    req.onsuccess = () => {
      h13Events.push('open-success');
      resolve();
    };
    req.onerror = () => reject(req.error || new Error('open failed'));
  });
  assert.deepEqual(h13Events, ['upgradeneeded:0->2', 'upgrade-put-done', 'open-success'],
    'open success MUST fire strictly after versionchange transaction operations complete');

  // Verify duplicate store.add() fires ConstraintError without clobbering existing record,
  // and tx.abort() prevents queued store.put() from mutating store data.
  await new Promise((resolve, reject) => {
    const req = guestGlobal.indexedDB.open('h13db');
    req.onsuccess = () => {
      const db = req.result;
      const tx1 = db.transaction(['kv'], 'readwrite');
      const addReq = tx1.objectStore('kv').add({ id: 'k1', v: 'clobbered' });
      addReq.onerror = (ev) => {
        ev.preventDefault(); // prevent auto-abort so we can check error name
        try {
          assert.equal(addReq.error && addReq.error.name, 'ConstraintError');
        } catch (e) { reject(e); }
      };
      tx1.oncomplete = () => {
        // Now queue a put() and immediately abort() the transaction
        const tx2 = db.transaction(['kv'], 'readwrite');
        tx2.objectStore('kv').put({ id: 'k1', v: 'aborted-write' });
        tx2.abort();
        tx2.onabort = () => {
          const tx3 = db.transaction(['kv'], 'readonly');
          const getReq = tx3.objectStore('kv').get('k1');
          getReq.onsuccess = () => {
            try {
              assert.deepEqual(getReq.result, { id: 'k1', v: 'init' });
              resolve();
            } catch (e) { reject(e); }
          };
        };
      };
    };
  });

  // Verify downgrade version < existing fires async VersionError
  const downgradeErr = await new Promise((resolve) => {
    const req = guestGlobal.indexedDB.open('h13db', 1);
    req.onerror = () => resolve(req.error && req.error.name);
    req.onsuccess = () => resolve('UNEXPECTED_SUCCESS');
  });
  assert.equal(downgradeErr, 'VersionError');

  // Verify readonly transactions reject writes and readwrite tx.abort() rolls back earlier committed ops in the same tx
  await new Promise((resolve, reject) => {
    const req = guestGlobal.indexedDB.open('h13db');
    req.onsuccess = () => {
      const db = req.result;
      try {
        const roTx = db.transaction(['kv'], 'readonly');
        assert.throws(() => roTx.objectStore('kv').put({ id: 'ro', v: 1 }), (err) => err && err.name === 'ReadOnlyError');
      } catch (e) { return reject(e); }
      const rwTx = db.transaction(['kv'], 'readwrite');
      const p1 = rwTx.objectStore('kv').put({ id: 'k_rb', v: 'temp' });
      p1.onsuccess = () => {
        // Now trigger auto-abort via duplicate add() after p1 already succeeded
        rwTx.objectStore('kv').add({ id: 'k1', v: 'dup' });
      };
      rwTx.onabort = () => {
        const checkTx = db.transaction(['kv'], 'readonly');
        const g = checkTx.objectStore('kv').get('k_rb');
        g.onsuccess = () => {
          try {
            assert.equal(g.result, undefined, 'readwrite abort must roll back earlier writes in the same transaction');
            resolve();
          } catch (e) { reject(e); }
        };
      };
    };
  });

  // 11. H3, H4 & Web Mediums: Verify quota enforcement (5 MiB / 1024 keys), empty-key "" rejection,
  // no-op suppression, remount hydrate clearing, origin partitioning, isSimBrowser isolation,
  // and os-fs.js saveWebStorage write coalescing.
  {
    const osFsJs = fs.readFileSync(path.join(repoRoot, 'web/runtime/os-fs.js'), 'utf8');
    const resolveStorageOriginSrc = extractFunction(appJs, 'function resolveWebViewStorageOrigin(');
    const normalizeOriginsSrc = extractFunction(appJs, 'function normalizeWebStorageOrigins(');
    const storageHelperCtx = vm.createContext({
      URL,
      TextEncoder,
      MAX_APP_WEBSTORAGE_BYTES: 5 * 1024 * 1024,
      MAX_APP_WEBSTORAGE_KEYS: 1024,
      MAX_APP_WEBSTORAGE_ORIGINS: 32,
      DEFAULT_APP_WEBSTORAGE_ORIGIN: 'http://tauri.localhost',
      webStorageEncoder: new TextEncoder(),
    });
    vm.runInContext(`${resolveStorageOriginSrc}\n${normalizeOriginsSrc}`, storageHelperCtx);

    // H4: Origin resolution & isSimBrowser isolation
    assert.equal(storageHelperCtx.resolveWebViewStorageOrigin({ base: 'http://tauri.localhost/index.html', isSimBrowser: false }), 'http://tauri.localhost');
    assert.equal(storageHelperCtx.resolveWebViewStorageOrigin({ base: 'https://oauth.thirdparty.example/auth', isSimBrowser: false }), 'https://oauth.thirdparty.example');
    assert.equal(storageHelperCtx.resolveWebViewStorageOrigin({ base: 'file:///android_asset/index.html', isSimBrowser: false }), 'file://local');
    assert.equal(storageHelperCtx.resolveWebViewStorageOrigin({ base: 'http://tauri.localhost/index.html', isSimBrowser: true }), null, 'isSimBrowser must disable WebStorage');

    // Legacy v1 flat map migrates strictly to http://tauri.localhost and strips empty key ""
    const migrated = storageHelperCtx.normalizeWebStorageOrigins({ '': 'bad', devices: '[1]', token: 'secret' });
    assert.equal(Object.getPrototypeOf(migrated), null, 'webStorageByOrigin must use Object.create(null)');
    assert.equal(Object.getPrototypeOf(migrated['http://tauri.localhost']), null);
    assert.equal(migrated['http://tauri.localhost'][''], undefined, 'empty key "" must be rejected');
    assert.equal(migrated['http://tauri.localhost'].devices, '[1]');
    assert.equal(migrated['https://oauth.thirdparty.example'], undefined, 'third-party origin must not see app origin secrets');

    // Guest iframe quota, empty-key rejection, no-op suppression, remount clearing, and isSimBrowser sync suppression
    const ch3 = new MessageChannel();
    const syncMsgs = [];
    ch3.port2.onmessage = (ev) => {
      if (ev.data && ev.data.type === 'webStorageSync') syncMsgs.push(ev.data);
    };
    function FakeDoc3() {}
    FakeDoc3.prototype.open = function () { this.readyState = 'loading'; };
    FakeDoc3.prototype.write = function () {};
    FakeDoc3.prototype.writeln = function () {};
    FakeDoc3.prototype.close = function () { this.readyState = 'complete'; };
    const fakeDoc3 = new FakeDoc3();
    fakeDoc3.baseURI = 'http://tauri.localhost/';
    fakeDoc3.documentElement = { style: {}, dataset: {} };
    fakeDoc3.body = { childElementCount: 1, textContent: 'app', dataset: {} };
    fakeDoc3.scripts = [];
    fakeDoc3.addEventListener = () => {};
    const g3 = {
      MessageChannel, Blob, URL: CustomURL, TextEncoder, TextDecoder, AbortController,
      DOMException, Headers, Request, Response, fetch: spyFetch,
      XMLHttpRequest: function XMLHttpRequest() {}, Document: FakeDoc3,
      HTMLScriptElement: Proto, HTMLLinkElement: Proto, HTMLImageElement: Proto,
      document: fakeDoc3,
      history: { pushState() {}, replaceState() {}, get state() { return null; } },
      parent: parentWindowProxy2, origin: 'null', setTimeout, clearTimeout,
      btoa: (s) => Buffer.from(s, 'binary').toString('base64'),
      atob: (s) => Buffer.from(s, 'base64').toString('binary'),
      addEventListener: () => {},
      matchMedia: (q) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {} }),
      bootPort: ch3.port1,
    };
    g3.window = g3;
    g3.globalThis = g3;
    const ctx3 = vm.createContext(g3);
    vm.runInContext(
      `(${guestMainSrc})(bootPort, ${JSON.stringify(localWebURLSrc)}, ${JSON.stringify(installWebXHRSrc)}, ${JSON.stringify(installWebElementsSrc)});`,
      ctx3
    );

    // Mount #1: app origin with initialLocalStorage
    ch3.port2.postMessage({
      type: 'mount',
      cfg: {
        html: '<html><body>1</body></html>',
        base: 'http://tauri.localhost/',
        isSimBrowser: false,
        initialLocalStorage: { persisted: 'yes', '': 'ignored' },
      },
    });
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(vm.runInContext('localStorage.getItem("persisted")', ctx3), 'yes');
    assert.equal(vm.runInContext('localStorage.getItem("")', ctx3), null, 'hydrate must reject empty key ""');

    // Empty key "" setItem & identical no-op setItem emit zero webStorageSync messages
    syncMsgs.length = 0;
    vm.runInContext('localStorage.setItem("", "bad"); localStorage.setItem("persisted", "yes");', ctx3);
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(syncMsgs.length, 0, 'empty key and no-op setItem must not emit webStorageSync');

    // H3: >5 MiB write throws QuotaExceededError without mutating storage or emitting webStorageSync
    const quotaErrName = vm.runInContext(`
      (() => {
        try {
          localStorage.setItem('huge', 'x'.repeat(5 * 1024 * 1024 + 16));
          return 'NO_ERROR';
        } catch (e) {
          return e.name;
        }
      })()
    `, ctx3);
    assert.equal(quotaErrName, 'QuotaExceededError', 'exceeding 5 MiB must throw QuotaExceededError');
    assert.equal(vm.runInContext('localStorage.getItem("huge")', ctx3), null);
    assert.equal(syncMsgs.length, 0);

    // H4 + Medium: Remounting as simulated browser clears previous map and suppresses webStorageSync!
    ch3.port2.postMessage({
      type: 'mount',
      cfg: {
        html: '<html><body>sim</body></html>',
        base: 'https://thirdparty.example/',
        isSimBrowser: true,
        initialLocalStorage: { leaked: 'never' },
      },
    });
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(vm.runInContext('localStorage.getItem("persisted")', ctx3), null, 'remount hydrate must clear prior localStorage entries');
    assert.equal(vm.runInContext('localStorage.getItem("leaked")', ctx3), null, 'isSimBrowser must never hydrate initialLocalStorage');
    vm.runInContext('localStorage.setItem("simOnly", "1");', ctx3);
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(syncMsgs.length, 0, 'isSimBrowser must never post webStorageSync to host');
    ch3.port1.close();
    ch3.port2.close();

    // H3: Verify os-fs.js coalesces rapid saveWebStorage bursts into O(1) dbPut writes!
    const sanitizeSrc = extractFunction(osFsJs, 'function sanitizeWebStorageOriginsMap(');
    const applyEditsSrc = extractFunction(osFsJs, 'function applyWebStorageEditsToOrigins(');
    const saveWsSrc = extractFunction(osFsJs, 'function saveWebStorage(');
    let dbPutCount = 0;
    let lastSavedJSON = '';
    let queueChain = Promise.resolve();
    const osFsTestCtx = vm.createContext({
      TextEncoder,
      TextDecoder,
      Map,
      Promise,
      MAX_WEBSTORAGE_BYTES: 5 * 1024 * 1024,
      MAX_WEBSTORAGE_KEYS: 1024,
      MAX_WEBSTORAGE_ORIGINS: 32,
      DEFAULT_WEBSTORAGE_ORIGIN: 'http://tauri.localhost',
      pendingWebStoragePayloads: new Map(),
      installationDirs: new Map([['app-1', '/apps/app-1']]),
      withAppData(fn) {
        const res = queueChain.then(fn);
        queueChain = res.catch(() => {});
        return res;
      },
      async osReadFile(p) {
        if (p.endsWith('/app.json')) return new TextEncoder().encode(JSON.stringify({ id: 'app-1' }));
        return lastSavedJSON ? new TextEncoder().encode(lastSavedJSON) : null;
      },
      async dbPut(rec) {
        dbPutCount++;
        lastSavedJSON = new TextDecoder().decode(rec.bytes);
      },
    });
    vm.runInContext(`${sanitizeSrc}\n${applyEditsSrc}\n${saveWsSrc}`, osFsTestCtx);
    // Block queueChain briefly so 50 concurrent saveWebStorage calls arrive while queue is busy
    let releaseGate;
    queueChain = new Promise((r) => { releaseGate = r; });
    const saves = [];
    for (let i = 0; i < 50; i++) {
      saves.push(osFsTestCtx.saveWebStorage('app-1', {
        __v: 2,
        origins: { 'http://tauri.localhost': { step: String(i), '': 'drop' } },
      }));
    }
    releaseGate();
    await Promise.all(saves);
    assert.equal(dbPutCount, 1, '50 burst saveWebStorage calls must coalesce into 1 IndexedDB dbPut');
    const parsedSaved = JSON.parse(lastSavedJSON);
    assert.equal(parsedSaved.__v, 2);
    assert.equal(parsedSaved.origins['http://tauri.localhost'].step, '49');
    assert.equal(parsedSaved.origins['http://tauri.localhost'][''], undefined);
  }

  // Mobile WebView fidelity: UA/navigator spoofing, pointer/hover matchMedia,
  // unhandled contextmenu suppression, and desktop mouse -> mobile touch emulation
  // across document.open()/document.write() reloads.
  {
    const chMob = new MessageChannel();
    const mobWinListeners = new Map();
    const mobDocListeners = new Map();
    const addL = (m, t, fn, opts) => {
      if (typeof fn !== 'function') return;
      const cap = typeof opts === 'boolean' ? opts : Boolean(opts && opts.capture);
      if (!m.has(t)) m.set(t, []);
      const arr = m.get(t);
      if (!arr.some((x) => x.fn === fn && x.cap === cap)) arr.push({ fn, cap });
    };
    const removeL = (m, t, fn, opts) => {
      if (typeof fn !== 'function') return;
      const cap = typeof opts === 'boolean' ? opts : Boolean(opts && opts.capture);
      const arr = m.get(t);
      if (!arr) return;
      const idx = arr.findIndex((x) => x.fn === fn && x.cap === cap);
      if (idx >= 0) arr.splice(idx, 1);
    };
    const fireL = (m, t, ev, capOnly) => {
      for (const entry of [...(m.get(t) || [])]) {
        if (capOnly !== undefined && entry.cap !== capOnly) continue;
        if (ev._stoppedImmediate) break;
        entry.fn(ev);
      }
    };
    function MobDoc() {}
    MobDoc.prototype.open = function () {
      this.readyState = 'loading';
      mobWinListeners.clear();
      mobDocListeners.clear();
    };
    MobDoc.prototype.write = function () {};
    MobDoc.prototype.writeln = function () {};
    MobDoc.prototype.close = function () { this.readyState = 'complete'; };
    const mobDoc = new MobDoc();
    mobDoc.baseURI = 'about:srcdoc';
    mobDoc.documentElement = { style: {}, dataset: {}, scrollTop: 0, scrollLeft: 0, scrollHeight: 500, clientHeight: 200, scrollWidth: 300, clientWidth: 300 };
    mobDoc.body = { childElementCount: 1, textContent: 'Mob', dataset: {} };
    mobDoc.scrollingElement = mobDoc.documentElement;
    mobDoc.scripts = [];
    mobDoc.addEventListener = (t, fn, opts) => addL(mobDocListeners, t, fn, opts);
    mobDoc.removeEventListener = (t, fn, opts) => removeL(mobDocListeners, t, fn, opts);
    Object.defineProperty(mobDoc, 'cookie', { configurable: true, get() { throw new Error('opaque'); }, set() { throw new Error('opaque'); } });

    const mobGlobal = {
      MessageChannel,
      Blob,
      URL: CustomURL,
      TextEncoder,
      TextDecoder,
      AbortController,
      DOMException,
      Headers,
      Request,
      Response,
      Event: class FakeEvent {
        constructor(type, init = {}) {
          this.type = type;
          this.bubbles = !!init.bubbles;
          this.cancelable = !!init.cancelable;
          this.defaultPrevented = false;
        }
        preventDefault() { if (this.cancelable) this.defaultPrevented = true; }
      },
      fetch: spyFetch,
      XMLHttpRequest: function XMLHttpRequest() {},
      Document: MobDoc,
      HTMLElement: function HTMLElement() {},
      HTMLScriptElement: Proto,
      HTMLLinkElement: Proto,
      HTMLImageElement: Proto,
      document: mobDoc,
      navigator: {
        userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/159.0.0.0 Safari/537.36',
        appVersion: '5.0 (Macintosh)',
        platform: 'MacIntel',
        vendor: 'Google Inc.',
        maxTouchPoints: 0,
      },
      history: { pushState() {}, replaceState() {}, get state() { return null; } },
      parent: parentWindowProxy,
      origin: 'null',
      setTimeout,
      clearTimeout,
      btoa: (s) => Buffer.from(s, 'binary').toString('base64'),
      atob: (s) => Buffer.from(s, 'base64').toString('binary'),
      addEventListener: (t, fn, opts) => addL(mobWinListeners, t, fn, opts),
      removeEventListener: (t, fn, opts) => removeL(mobWinListeners, t, fn, opts),
      matchMedia: (q) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {} }),
      scrollX: 0,
      scrollY: 0,
    };
    mobGlobal.window = mobGlobal;
    mobGlobal.globalThis = mobGlobal;
    const mobCtx2 = vm.createContext({ ...mobGlobal, __port: chMob.port2 });
    mobCtx2.window = mobCtx2;
    mobCtx2.globalThis = mobCtx2;
    vm.runInContext(
      `(${guestMainSrc})(__port, ${JSON.stringify(localWebURLSrc)}, ${JSON.stringify(installWebXHRSrc)}, ${JSON.stringify(installWebElementsSrc)});`,
      mobCtx2
    );

    chMob.port1.postMessage({
      type: 'mount',
      cfg: {
        html: '<!doctype html><html><body><div>ok</div></body></html>',
        platform: 'android',
        userAgent: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36',
        mobileTouchEmulation: true,
        base: 'http://tauri.localhost/',
      },
    });
    await new Promise((r) => setTimeout(r, 20));

    assert.ok(mobCtx2.navigator.userAgent.includes('Android 14'), 'Android mobile WebView must spoof Android UA');
    assert.equal(mobCtx2.navigator.platform, 'Linux armv81');
    assert.equal(mobCtx2.navigator.maxTouchPoints, 5);
    assert.equal(mobCtx2.navigator.userAgentData.mobile, true);
    assert.equal('ontouchstart' in mobCtx2, true);
    assert.equal(mobCtx2.matchMedia('(pointer: coarse)').matches, true);
    assert.equal(mobCtx2.matchMedia('(pointer: fine)').matches, false);
    assert.equal(mobCtx2.matchMedia('(hover: none)').matches, true);
    assert.equal(mobCtx2.matchMedia('(hover: hover)').matches, false);

    // Survives document.open()/document.write() reload (e.g. Tauri OMTA shell reload)
    vm.runInContext('document.open(); document.write("<html><body>reloaded</body></html>"); document.close();', mobCtx2);
    assert.ok(mobCtx2.navigator.userAgent.includes('Android 14'), 'Android UA must survive document.open()');

    // Unhandled desktop contextmenu is suppressed in bubble phase
    const cmEv = { type: 'contextmenu', defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    fireL(mobWinListeners, 'contextmenu', cmEv, false);
    assert.equal(cmEv.defaultPrevented, true, 'unhandled contextmenu in mobile WebView must be prevented');

    // Clipboard write without any prior user gesture must be rejected (prevents silent background hijack)
    await assert.rejects(() => mobCtx2.navigator.clipboard.writeText('unsolicited'), /NotAllowedError|user gesture/i);

    // 1. Touch-claimed element (touchstart calls preventDefault, e.g. selection handle / touch slider):
    //    suppresses mousedown, synthesizes touchstart -> touchmove -> touchend, swallows trailing click.
    const dispatched = [];
    const fakeTouchHandle = {
      nodeType: 1,
      tagName: 'DIV',
      dispatchEvent(ev) {
        dispatched.push({ type: ev.type, touches: ev.touches?.length ?? -1, changed: ev.changedTouches?.length ?? -1 });
        if (ev.type === 'touchstart') ev.preventDefault();
        return !ev.defaultPrevented;
      },
    };
    const mkMouse = (type, x, y, target = fakeTouchHandle, extra = {}) => ({
      type,
      isTrusted: true,
      button: 0,
      clientX: x,
      clientY: y,
      screenX: x,
      screenY: y,
      target,
      defaultPrevented: false,
      _stoppedImmediate: false,
      preventDefault() { this.defaultPrevented = true; },
      stopImmediatePropagation() { this._stoppedImmediate = true; },
      ...extra,
    });
    const mdHandle = mkMouse('mousedown', 100, 100, fakeTouchHandle);
    fireL(mobWinListeners, 'mousedown', mdHandle, true);
    assert.equal(mdHandle.defaultPrevented, true, 'mousedown on touch-claimed handle must be prevented');
    fireL(mobWinListeners, 'mousemove', mkMouse('mousemove', 100, 130, fakeTouchHandle), true);
    fireL(mobWinListeners, 'mouseup', mkMouse('mouseup', 100, 130, fakeTouchHandle), true);
    assert.deepEqual(
      dispatched.map((d) => d.type),
      ['touchstart', 'touchmove', 'touchend'],
      'touch-claimed drag must synthesize W3C touchstart/touchmove/touchend'
    );
    assert.equal(dispatched[0].touches, 1);
    assert.equal(dispatched[2].touches, 0);
    assert.equal(dispatched[2].changed, 1);
    const clickAfterHandleDrag = mkMouse('click', 100, 130, fakeTouchHandle);
    fireL(mobWinListeners, 'click', clickAfterHandleDrag, true);
    assert.equal(clickAfterHandleDrag.defaultPrevented, true, 'trailing trusted click after touch-claimed drag must be swallowed');

    // 2. Immediate desktop mouse drag on non-touch-claimed text/terminal element:
    //    leaves mousedown/mousemove/mouseup native for drag-selection and emits touchcancel on move >= 6px.
    const textDispatched = [];
    const fakeTermEl = {
      nodeType: 1,
      tagName: 'DIV',
      dispatchEvent(ev) {
        textDispatched.push(ev.type);
        return true;
      },
    };
    const mdText = mkMouse('mousedown', 20, 20, fakeTermEl);
    fireL(mobWinListeners, 'mousedown', mdText, true);
    assert.equal(mdText.defaultPrevented, false, 'mousedown on normal text must stay native for focus & drag-select');
    const mmText = mkMouse('mousemove', 60, 20, fakeTermEl);
    fireL(mobWinListeners, 'mousemove', mmText, true);
    assert.equal(mmText.defaultPrevented, false, 'immediate desktop mouse drag must flow natively');
    const muText = mkMouse('mouseup', 60, 20, fakeTermEl);
    fireL(mobWinListeners, 'mouseup', muText, true);
    assert.equal(muText.defaultPrevented, false, 'mouseup after desktop drag must stay native');
    assert.deepEqual(textDispatched, ['touchstart', 'touchcancel'], 'immediate desktop drag cancels pending synthetic touch cleanly');

    // 3. Rapid double-click skips synthetic touchstart/touchend so native word selection is not cleared
    textDispatched.length = 0;
    fireL(mobWinListeners, 'mousedown', mkMouse('mousedown', 80, 20, fakeTermEl, { detail: 2 }), true);
    fireL(mobWinListeners, 'mouseup', mkMouse('mouseup', 80, 20, fakeTermEl, { detail: 2 }), true);
    assert.deepEqual(textDispatched, [], 'double-click must not synthesize touch events');

    // 4. Editable <input type="text"> is NOT intercepted by mouse-to-touch emulation
    const fakeInput = { nodeType: 1, tagName: 'INPUT', type: 'text', dispatchEvent() { dispatched.push({ type: 'input-touch' }); return true; } };
    const mdInput = mkMouse('mousedown', 50, 50, fakeInput);
    fireL(mobWinListeners, 'mousedown', mdInput, true);
    assert.equal(mdInput.defaultPrevented, false, 'text <input> mousedown must remain native for caret/focus');

    // 5. Sandboxed WebView clipboard bridge over MessagePort (gesture-gated, size-capped, readText blocked, survives document.open)
    const clipMsgs = [];
    chMob.port1.onmessage = (ev) => {
      const m = ev.data;
      if (m && m.type === 'clipboardWrite') {
        clipMsgs.push(m.text);
        chMob.port1.postMessage({ type: 'rpcReply', reqId: m.reqId, result: { ok: true } });
      }
    };
    // readText is always blocked in opaque sandboxed WebView
    await assert.rejects(() => mobCtx2.navigator.clipboard.readText(), /NotAllowedError|disabled/i);
    // writeText without recent user gesture is rejected (reset by mounting a fresh context or testing >2 MiB first)
    await assert.rejects(() => mobCtx2.navigator.clipboard.writeText('x'.repeat(2 * 1024 * 1024 + 16)), /2 MiB|DataError/i);
    // writeText WITH recent user gesture (from our mousedown/click above) succeeds over MessagePort
    await mobCtx2.navigator.clipboard.writeText('copied-from-guest');
    assert.deepEqual(clipMsgs, ['copied-from-guest'], 'navigator.clipboard.writeText must forward text over MessagePort');

    // Survives document.open() reload
    vm.runInContext('document.open(); document.write("<html><body>reloaded-2</body></html>"); document.close();', mobCtx2);
    fireL(mobWinListeners, 'click', mkMouse('click', 10, 10, fakeTermEl), true);
    await mobCtx2.navigator.clipboard.writeText('after-reload');
    assert.deepEqual(clipMsgs, ['copied-from-guest', 'after-reload'], 'clipboard bridge must survive document.open() reload');

    // Desktop mouse drag-selection on <canvas> (e.g. xterm.js .xterm-screen canvas) must NOT be force-claimed as touch-only
    const canvasTouchLog = [];
    const fakeXtermCanvas = {
      nodeType: 1,
      tagName: 'CANVAS',
      className: 'xterm-cursor-layer',
      parentElement: fakeTermEl,
      closest: () => null,
      getBoundingClientRect: () => ({ left: 0, top: 0, width: 360, height: 640 }),
      dispatchEvent(ev) {
        canvasTouchLog.push(ev.type);
        fireL(mobWinListeners, ev.type, ev, true);
        return !ev.defaultPrevented;
      },
    };
    const mdCanvas1 = mkMouse('mousedown', 40, 80, fakeXtermCanvas);
    fireL(mobWinListeners, 'mousedown', mdCanvas1, true);
    assert.equal(mdCanvas1.defaultPrevented, false, 'canvas without touchstart.preventDefault() must allow native mousedown for xterm selection');
    const mmCanvas1 = mkMouse('mousemove', 120, 80, fakeXtermCanvas);
    fireL(mobWinListeners, 'mousemove', mmCanvas1, true);
    assert.equal(mmCanvas1.defaultPrevented, false, 'canvas drag mousemove must pass through unblocked');
    const muCanvas1 = mkMouse('mouseup', 120, 80, fakeXtermCanvas);
    fireL(mobWinListeners, 'mouseup', muCanvas1, true);

    // Drag #2 regression: a ghost-mouse guard added to document during speculative touchstart must NOT swallow the active mousedown
    let specTouchActive = true;
    let drag2MousedownReachedXterm = false;
    let guardSwallowedCount = 0;
    let persistentCalls = 0;
    const persistentMouseDown = () => { persistentCalls++; };
    mobCtx2.document.addEventListener('mousedown', persistentMouseDown, true);
    mobCtx2.window.addEventListener('touchstart', () => {
      if (!specTouchActive) return;
      specTouchActive = false;
      mobCtx2.document.addEventListener('mousedown', persistentMouseDown, { capture: true });
      let oneShot = true;
      mobCtx2.document.addEventListener('mousedown', (ev) => {
        if (!oneShot) return;
        oneShot = false;
        guardSwallowedCount++;
        ev.preventDefault();
        ev.stopImmediatePropagation();
      }, true);
    }, { capture: true });
    mobCtx2.document.addEventListener('mousedown', (ev) => {
      if (!ev.defaultPrevented) drag2MousedownReachedXterm = true;
    }, false);
    const mdCanvas2 = mkMouse('mousedown', 50, 100, fakeXtermCanvas);
    fireL(mobWinListeners, 'mousedown', mdCanvas2, true);
    if (!mdCanvas2._stoppedImmediate) {
      fireL(mobDocListeners, 'mousedown', mdCanvas2, true);
    }
    if (!mdCanvas2._stoppedImmediate) {
      fireL(mobDocListeners, 'mousedown', mdCanvas2, false);
    }
    assert.equal(mdCanvas2.defaultPrevented, false, 'ghost-mouse guard added during speculative touchstart must not preventDefault current mousedown');
    assert.equal(guardSwallowedCount, 0, 'ghost-mouse guard must skip the currently propagating real mousedown');
    assert.equal(drag2MousedownReachedXterm, true, 'Drag #2 mousedown must reach bubble listeners (xterm SelectionService)');
    fireL(mobWinListeners, 'mouseup', mkMouse('mouseup', 90, 100, fakeXtermCanvas), true);
    assert.equal(persistentCalls, 1, 'ordinary and speculative registrations must preserve listener identity');

    const mdCanvas3 = mkMouse('mousedown', 180, 150, fakeXtermCanvas);
    drag2MousedownReachedXterm = false;
    fireL(mobWinListeners, 'mousedown', mdCanvas3, true);
    if (!mdCanvas3._stoppedImmediate) fireL(mobDocListeners, 'mousedown', mdCanvas3, true);
    if (!mdCanvas3._stoppedImmediate) fireL(mobDocListeners, 'mousedown', mdCanvas3, false);
    assert.equal(mdCanvas3.defaultPrevented, false, 'Drag #3 must not inherit the speculative ghost-mouse guard');
    assert.equal(guardSwallowedCount, 0, 'discarded guard must not consume Drag #3');
    assert.equal(drag2MousedownReachedXterm, true, 'Drag #3 must reach the selection listener');
    assert.equal(persistentCalls, 2, 'persistent listener must survive speculative cleanup exactly once');
    const desktopPointer = mkMouse('pointermove', 185, 150, fakeXtermCanvas);
    desktopPointer.pointerType = 'mouse';
    fireL(mobWinListeners, 'pointermove', desktopPointer, true);
    assert.ok(!desktopPointer._stoppedImmediate, 'unclaimed desktop pointermove must pass through');
    fireL(mobWinListeners, 'mousemove', mkMouse('mousemove', 220, 150, fakeXtermCanvas), true);
    fireL(mobWinListeners, 'mouseup', mkMouse('mouseup', 220, 150, fakeXtermCanvas), true);
    mobCtx2.document.removeEventListener('mousedown', persistentMouseDown, true);

    let claimNextTouch = true;
    mobCtx2.window.addEventListener('touchstart', (ev) => {
      if (!claimNextTouch) return;
      claimNextTouch = false;
      ev.preventDefault();
    }, { capture: true });
    const claimedDown = mkMouse('mousedown', 290, 210, fakeTouchHandle);
    fireL(mobWinListeners, 'mousedown', claimedDown, true);
    assert.equal(claimedDown.defaultPrevented, true, 'touchstart.preventDefault must claim the gesture');
    for (const type of ['pointermove', 'pointerup']) {
      const pointer = mkMouse(type, 310, 210, fakeTouchHandle);
      pointer.pointerType = 'mouse';
      fireL(mobWinListeners, type, pointer, true);
      assert.ok(pointer._stoppedImmediate, 'claimed touch must suppress native mouse ' + type);
      const synth = mkMouse(type, 310, 210, fakeTouchHandle);
      synth.pointerType = 'touch';
      fireL(mobWinListeners, type, synth, true);
      assert.ok(!synth._stoppedImmediate, 'touch ' + type + ' must remain visible');
      if (type === 'pointermove') fireL(mobWinListeners, 'mousemove', mkMouse('mousemove', 310, 210, fakeTouchHandle), true);
    }
    fireL(mobWinListeners, 'mouseup', mkMouse('mouseup', 310, 210, fakeTouchHandle), true);
    const afterClaim = mkMouse('pointermove', 330, 210, fakeTouchHandle);
    afterClaim.pointerType = 'mouse';
    fireL(mobWinListeners, 'pointermove', afterClaim, true);
    assert.ok(!afterClaim._stoppedImmediate, 'native pointer events must resume after mouseup');

    // Keyboard Cmd+C / Ctrl+C copy event bridge: clipboardData.setData('text/plain', ...) forwards to host clipboard
    let copyHookActive = true;
    mobCtx2.document.addEventListener('copy', (ev) => {
      if (!copyHookActive) return;
      if (ev && ev.clipboardData && typeof ev.clipboardData.setData === 'function') {
        ev.clipboardData.setData('text/plain', 'copied-via-copy-event');
        ev.preventDefault();
      }
    });
    const copyEv = {
      type: 'copy',
      target: fakeXtermCanvas,
      defaultPrevented: false,
      clipboardData: {
        _data: {},
        setData(t, v) { this._data[t] = String(v); },
        getData(t) { return this._data[t] || ''; },
      },
      preventDefault() { this.defaultPrevented = true; },
    };
    fireL(mobWinListeners, 'copy', copyEv, true);
    fireL(mobDocListeners, 'copy', copyEv, false);
    fireL(mobWinListeners, 'copy', copyEv, false);
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(clipMsgs[clipMsgs.length - 1], 'copied-via-copy-event', 'copy event setData(text/plain) must bridge to host clipboardWrite');
    copyHookActive = false;

    const makeCopyEvent = () => ({
      type: 'copy',
      target: fakeXtermCanvas,
      defaultPrevented: false,
      clipboardData: {
        _data: {},
        setData(t, v) { this._data[t] = String(v); },
        clearData(t) { if (t === undefined) this._data = {}; else delete this._data[t]; },
      },
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.stopped = true; },
    });
    const stoppedCopy = makeCopyEvent();
    const beforeStopped = clipMsgs.length;
    fireL(mobWinListeners, 'copy', stoppedCopy, true);
    stoppedCopy.clipboardData.setData('text', 'stopped-copy');
    stoppedCopy.stopPropagation();
    await new Promise((r) => setTimeout(r, 15));
    assert.deepEqual(clipMsgs.slice(beforeStopped), ['stopped-copy'], 'copy must bridge without window bubbling');
    const beforeClear = clipMsgs.length;
    for (const format of [undefined, 'text/plain', 'text']) {
      const cleared = makeCopyEvent();
      fireL(mobWinListeners, 'copy', cleared, true);
      cleared.clipboardData.setData('text/plain', 'must-not-leak');
      if (format === undefined) cleared.clipboardData.clearData();
      else cleared.clipboardData.clearData(format);
      cleared.stopPropagation();
    }
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(clipMsgs.length, beforeClear, 'clearData must discard recorded clipboard text');

    {
      const source = require('node:fs').readFileSync(require('node:path').resolve(__dirname, '../../web/app.js'), 'utf8');
      const start = source.indexOf('    const origExecCommand = typeof Document');
      const end = source.indexOf('    const isTextEditableTarget =', start);
      assert.ok(start >= 0 && end > start, 'clipboard implementation must be available for native command simulation');
      const writes = [];
      let capture;
      let handler;
      class TestDocument {
        execCommand(type) {
          const ev = makeCopyEvent();
          ev.type = type;
          capture(ev);
          handler(ev);
          return false;
        }
      }
      const doc = new TestDocument();
      doc.activeElement = { tagName: 'TEXTAREA', value: 'old-selection', selectionStart: 0, selectionEnd: 13 };
      const context = {
        Document: TestDocument, document: doc, window: {}, alive: true,
        lastUserActivationAt: Date.now(), USER_GESTURE_WINDOW_MS: 5000,
        MAX_CLIPBOARD_BYTES: 2 * 1024 * 1024, clipboardByteLength: (text) => Buffer.byteLength(text),
        NativeSetTimeout: setTimeout, defineNavigatorProp() {},
        requestHostClipboardWrite: async (text) => { writes.push(text); },
        installCapture(fn) { capture = fn; },
      };
      require('node:vm').runInNewContext(source.slice(start, end) + '\napplyClipboardShim(); installCapture(onClipboardEventCapture);', context);
      handler = (ev) => {
        ev.clipboardData.setData('text/plain', 'handler-selection');
        ev.preventDefault();
        ev.stopPropagation();
      };
      assert.equal(doc.execCommand('copy'), true);
      await new Promise((r) => setTimeout(r, 15));
      assert.deepEqual(writes, ['handler-selection'], 'execCommand must commit handler text exactly once');
      handler = (ev) => ev.preventDefault();
      assert.equal(doc.execCommand('copy'), false);
      assert.deepEqual(writes, ['handler-selection'], 'preventDefault without text must suppress selection fallback');
      handler = (ev) => {
        ev.clipboardData.setData('text/plain', 'discard-this');
        ev.clipboardData.clearData();
      };
      assert.equal(doc.execCommand('copy'), false);
      assert.deepEqual(writes, ['handler-selection'], 'clearData must suppress stale selection fallback');
      handler = () => {};
      assert.equal(doc.execCommand('copy'), true);
      assert.equal(doc.execCommand('cut'), false, 'failed native cut must remain false');
      assert.deepEqual(writes, ['handler-selection', 'old-selection', 'old-selection']);
    }

    // Live toggle off via MessagePort disables mouse-to-touch interception
    chMob.port1.postMessage({ type: 'touchEmulation', enabled: false });
    await new Promise((r) => setTimeout(r, 15));
    const mdOff = mkMouse('mousedown', 120, 120, fakeTouchHandle);
    fireL(mobWinListeners, 'mousedown', mdOff, true);
    if (!mdOff._stoppedImmediate) fireL(mobDocListeners, 'mousedown', mdOff, true);
    if (!mdOff._stoppedImmediate) fireL(mobDocListeners, 'mousedown', mdOff, false);
    assert.equal(mdOff.defaultPrevented, false, 'disabling touchEmulation must let desktop mousedown pass through');
    assert.equal(guardSwallowedCount, 0, 'no speculative guard may survive into desktop mode');

    chMob.port1.close();
    chMob.port2.close();
  }

  transferredPort.close();
  globalThis.__wasmanySandboxTestsCompleted = true;
  console.log('All WebView opaque-origin SSRF, NativeURL, os-browser ev.source, theme-after-open, document.open hook, needsBoot handshake, src-path mount, SPA Proxy storage, and teardown checks passed');
})().catch((err) => {
  console.error(err);
  process.exit(1);
});

process.on('beforeExit', () => {
  if (!globalThis.__wasmanySandboxTestsCompleted) {
    console.error('FAIL: webview-sandbox-isolation.cjs drained event loop before completing all async assertions');
    process.exit(1);
  }
});
