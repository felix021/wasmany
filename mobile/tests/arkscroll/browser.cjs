// Compare the real browser Worker with two builds of cmd/wasmany-wasm.
// node browser.cjs before.wasm after.wasm tasks.hap arklists.hap
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const zlib = require('node:zlib');
const { chromium } = require('playwright');

const web = path.resolve(__dirname, '../../../web');
const [before, after, tasks, lazy] = process.argv.slice(2);
assert.ok(before && after && tasks && lazy, 'supply the two Wasm files and two HAPs');
const samples = Number(process.env.ARK_SCROLL_RUNS || 3);
const steps = Number(process.env.ARK_SCROLL_STEPS || 240);
assert.ok(Number.isInteger(samples) && samples > 0 && Number.isInteger(steps) && steps >= 16);

async function serverFor(wasm) {
  const gzip = zlib.gzipSync(fs.readFileSync(wasm));
  const mime = { '.html': 'text/html', '.js': 'application/javascript', '.css': 'text/css',
    '.json': 'application/json', '.wasm': 'application/wasm' };
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, 'http://localhost');
    res.setHeader('Cross-Origin-Opener-Policy', 'same-origin');
    res.setHeader('Cross-Origin-Embedder-Policy', 'require-corp');
    if (url.pathname === '/runtime/wasmany.wasm.gz') {
      res.writeHead(200, { 'Content-Type': 'application/octet-stream', 'Content-Length': gzip.length });
      res.end(gzip);
      return;
    }
    const file = path.resolve(web, '.' + (url.pathname === '/' ? '/index.html' : url.pathname));
    if (!file.startsWith(web + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) {
      res.writeHead(404).end();
      return;
    }
    res.setHeader('Content-Type', mime[path.extname(file)] || 'application/octet-stream');
    fs.createReadStream(file).pipe(res);
  });
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  return { server, origin: `http://127.0.0.1:${server.address().port}` };
}

async function runCase(browser, origin, file, total, reentrant) {
  const page = await browser.newPage({ serviceWorkers: 'block' });
  try {
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const encoded = fs.readFileSync(file).toString('base64');
    const started = page.waitForEvent('worker', worker => new URL(worker.url()).pathname.endsWith('/worker.js'));
    const id = await page.evaluate(({ encoded, fileName }) => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      return window.__wasmanyStudio.addInstance({ name: fileName, bytes, platform: 'harmony' }).id;
    }, { encoded, fileName: path.basename(file) });
    const worker = await started;
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      if (app?.bootError) throw new Error(app.bootError);
      return app?.bootCompleted && app?.snapshot?.harmony?.renderMode === 'abc';
    }, id);

    const internal = await worker.evaluate(async ({ total, steps }) => {
      function find(node, type, text) {
        if (node.type === type && (text === undefined || node.text === text)) return node;
        for (const child of node.children || []) {
          const result = find(child, type, text);
          if (result) return result;
        }
      }
      function snapshot(wire) {
        const ui = JSON.parse(wire).harmony;
        if (ui.diagnostic) throw new Error(ui.diagnostic);
        return ui;
      }
      function checkWindow(wire, index) {
        const list = find(snapshot(wire).root, 'List');
        const first = list.firstIndex || 0;
        if (list.totalItems !== total || (list.scrollIndex || 0) !== index ||
            index < first || index >= first + list.children.length || list.children.length > 28) {
          throw new Error('stale or invalid serialized row window');
        }
        return list;
      }
      const limit = globalThis.__wasmanyGoMem;
      const action = checkWindow(WasmAny.getUI(), 0).action;
      const send = index => WasmAny.harmonyAction(action, String(index), []);
      for (let i = 1; i <= 32; i++) checkWindow(await send(i), i);
      const steadyBytes = limit.buffer.byteLength;
      async function measure(indexAt) {
        const begin = performance.now();
        let wire;
        for (let i = 0; i < steps; i++) wire = await send(indexAt(i));
        const elapsed = performance.now() - begin;
        checkWindow(wire, indexAt(steps - 1));
        if (wire !== WasmAny.getUI()) throw new Error('getUI returned a different published window');
        return { us: elapsed * 1000 / steps, bytes: new TextEncoder().encode(wire).length };
      }
      const adjacent = await measure(i => i % Math.min(900, total - 40) + 1);
      const jump = await measure(i => ((i + 1) * 97) % total);
      const atRest = WasmAny.getUI();
      const start = performance.now();
      for (let i = 0; i < steps; i++) {
        if (WasmAny.getUI() !== atRest) throw new Error('idle read changed the published view');
      }
      const idleUs = (performance.now() - start) * 1000 / steps;
      const retained = limit.buffer.byteLength;
      checkWindow(await send(0), 0);
      return { adjacent, jump, idleUs, steadyBytes, retained };
    }, { total, steps });

    const roundTrip = await page.evaluate(async ({ id, total }) => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      const find = (n, kind, text) => n.type === kind && (text === undefined || n.text === text)
        ? n : (n.children || []).map(child => find(child, kind, text)).find(Boolean);
      const call = async (action, value = '', edits = []) =>
        JSON.parse(await app.callWorker('harmonyAction', { action, value, edits })).harmony;
      let ui = JSON.parse(await app.callWorker('getUI')).harmony;
      const list = find(ui.root, 'List');
      const limit = 64;
      const start = performance.now();
      for (let i = 1; i <= limit; i++) ui = await call(list.action, String(i));
      const us = (performance.now() - start) * 1000 / limit;
      if (find(ui.root, 'List').scrollIndex !== limit) throw new Error('Worker RPC scroll is stale');
      if (total === 1000) {
        ui = await call(list.action, '500');
        const old = find(ui.root, 'Button', 'Task 501').action;
        ui = await call(list.action, '800');
        ui = await call(old);
        if (ui.currentPage !== 'pages/Index') throw new Error('evicted row handler fired');
        ui = await call(list.action, '500');
        ui = await call(find(ui.root, 'Button', 'Task 501').action);
        const name = find(ui.root, 'TextInput');
        if (!ui.canGoBack || name.value !== 'Task 501') throw new Error('visible row opened wrong detail');
        ui = await call(find(ui.root, 'Button', 'Save').action, '', [[name.action, 'Edited 501']]);
        if (!find(ui.root, 'Button', 'Edited 501') || find(ui.root, 'List').scrollIndex !== 500) {
          throw new Error('save or restored row location is wrong');
        }
      } else {
        ui = await call(list.action, '16000');
        if (!find(ui.root, 'Text', 'Row 16000')) throw new Error('remote lazy row missing');
        ui = await call(list.action, '0');
        ui = await call(find(ui.root, 'Button', 'Swap first two').action);
        const rows = find(ui.root, 'List').children;
        if (rows[0].children[0].text !== 'Row 1' || rows[1].children[0].text !== 'Row 0') {
          throw new Error('lazy list click did not reorder current source');
        }
      }
      return us;
    }, { id, total });

    if (reentrant && total === 1000) {
      await worker.evaluate(async encoded => {
        const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
        let duringSave;
        let saving = false;
        let wire = await WasmAny.boot(bytes, {
          fileName: 'tasks.hap',
          savePreferences() {
            if (saving) duringSave = JSON.parse(WasmAny.getUI()).harmony.currentPage;
          },
        });
        const find = (n, kind, text) => n.type === kind && (text === undefined || n.text === text)
          ? n : (n.children || []).map(child => find(child, kind, text)).find(Boolean);
        const root = () => JSON.parse(wire).harmony.root;
        wire = await WasmAny.harmonyAction(find(root(), 'Button', 'Jump').action, '', []);
        wire = await WasmAny.harmonyAction(find(root(), 'Button', 'Task 501').action, '', []);
        const input = find(root(), 'TextInput');
        saving = true;
        wire = await WasmAny.harmonyAction(find(root(), 'Button', 'Save').action, '', [[input.action, 'Saved in callback']]);
        if (duringSave !== 'pages/DetailPage' || wire !== WasmAny.getUI()) {
          throw new Error('reentrant getUI did not return the last complete snapshot');
        }
      }, encoded);
    }
    return { total, steps, ...internal, rpcUs: roundTrip };
  } finally {
    await page.close();
  }
}

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const variants = await Promise.all([serverFor(before), serverFor(after)]);
    try {
      for (let i = 0; i < samples; i++) {
        // Alternate order to reduce warmup and host load bias.
        for (const variant of i % 2 ? [1, 0] : [0, 1]) {
          for (const [file, total] of [[tasks, 1000], [lazy, 20000]]) {
            const result = await runCase(browser, variants[variant].origin, file, total, variant === 1 && i === 0);
            console.log(JSON.stringify({ run: i + 1, variant: variant ? 'after' : 'before', ...result }));
          }
        }
      }
    } finally {
      await Promise.all(variants.map(({ server }) => new Promise(resolve => server.close(resolve))));
    }
  } finally {
    await browser.close();
  }
})().catch(err => { console.error(err); process.exitCode = 1; });
