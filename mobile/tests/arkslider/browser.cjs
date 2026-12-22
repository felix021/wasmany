const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const zlib = require('node:zlib');
const { chromium } = require('playwright');

const [wasm, hap] = process.argv.slice(2);
assert.ok(wasm && hap, 'supply the Wasm binary and Slider HAP');
const web = path.resolve(__dirname, '../../../web');
const gzip = zlib.gzipSync(fs.readFileSync(wasm));
const types = { '.html': 'text/html', '.js': 'application/javascript', '.css': 'text/css', '.json': 'application/json' };
const server = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost');
  res.setHeader('Cross-Origin-Opener-Policy', 'same-origin');
  res.setHeader('Cross-Origin-Embedder-Policy', 'require-corp');
  if (url.pathname === '/runtime/wasmany.wasm.gz') {
    res.writeHead(200, { 'Content-Type': 'application/octet-stream' });
    res.end(gzip);
    return;
  }
  const file = path.resolve(web, '.' + (url.pathname === '/' ? '/index.html' : url.pathname));
  if (!file.startsWith(web + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) {
    res.writeHead(404).end();
    return;
  }
  res.setHeader('Content-Type', types[path.extname(file)] || 'application/octet-stream');
  fs.createReadStream(file).pipe(res);
});

(async () => {
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const origin = `http://127.0.0.1:${server.address().port}`;
  let browser;
  try {
    browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
    const page = await browser.newPage({ hasTouch: true, serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.routeWebSocket(/.*/, socket => socket.close());
    await page.goto(origin, { waitUntil: 'networkidle' });
    const encoded = fs.readFileSync(hap).toString('base64');
    await page.evaluate(encoded => {
      const bytes = Uint8Array.from(atob(encoded), char => char.charCodeAt(0));
      window.__wasmanyStudio.addInstance({ name: 'arkslider.hap', bytes, platform: 'harmony' });
    }, encoded);
    const range = page.getByRole('slider', { name: 'Volume' });
    const expectText = text => page.getByText(text, { exact: true }).waitFor({ state: 'visible' });
    await range.waitFor({ state: 'visible' });
    assert.equal(await range.inputValue(), '0.5');
    const locked = page.getByRole('slider', { name: 'Locked slider' });
    assert.equal(await locked.isDisabled(), true);
    assert.equal(await locked.getAttribute('min'), '0');
    assert.equal(await locked.getAttribute('max'), '100');
    assert.equal(await locked.getAttribute('step'), '1');

    await range.press('ArrowRight');
    await expectText('Level: 0.75');
    await expectText('Changes: 1');
    await expectText('Mode: 3');
    assert.equal(await range.evaluate(input => document.activeElement === input), true);

    const box = await range.boundingBox();
    const session = await page.context().newCDPSession(page);
    const y = Math.round(box.y + box.height / 2);
    const sendTouch = (type, x) => session.send('Input.dispatchTouchEvent', {
      type, touchPoints: x == null ? [] : [{ x: Math.round(box.x + box.width * x), y }],
    });
    await sendTouch('touchStart', 0.58);
    for (const x of [0.65, 0.72, 0.78, 0.84, 0.9]) await sendTouch('touchMove', x);
    await sendTouch('touchEnd');
    await expectText('Mode: 2');
    assert.ok(Number(await range.inputValue()) > 0.75);
    const afterDragChanges = Number((await page.getByText(/^Changes: \d+$/).textContent()).split(': ')[1]);
    assert.ok(afterDragChanges >= 3, `expected Begin/Moving/End callbacks, got ${afterDragChanges}`);

    // Repeated DOM notifications within one frame publish a single update.
    await range.evaluate(input => {
      for (let i = 0; i < 50; i++) {
        input.value = i % 2 === 0 ? '-1' : '-0.75';
        input.dispatchEvent(new Event('change', { bubbles: true }));
      }
    });
    await expectText('Level: -0.75');
    await expectText(`Changes: ${afterDragChanges + 1}`);
    await range.evaluate(input => input.dispatchEvent(new Event('change', { bubbles: true })));
    await page.getByRole('button', { name: 'Restore defaults' }).click();
    await expectText('Level: 0.5');
    await expectText(`Changes: ${afterDragChanges + 1}`);
    // Keep the first action in flight while another edit replaces its DOM node.
    await range.evaluate(async input => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const call = app.callWorker;
      let release, started;
      const pending = new Promise(resolve => { release = resolve; });
      const sent = new Promise(resolve => { started = resolve; });
      app.callWorker = async function (cmd, ...args) {
        if (cmd === 'harmonyAction') {
          started();
          await pending;
        }
        return call.call(this, cmd, ...args);
      };
      const edit = value => {
        input.value = value;
        input.dispatchEvent(new Event('change', { bubbles: true }));
      };
      try {
        edit('1');
        await sent;
        edit('-1');
        edit('1.75');
      } finally {
        app.callWorker = call;
        release();
      }
    });
    await expectText('Level: 1.75');
    await expectText(`Changes: ${afterDragChanges + 3}`);
    assert.equal(await range.inputValue(), '1.75');
    console.log('ArkUI Slider passed offline keyboard, touch drag, accessibility and input coalescing');
  } finally {
    if (browser) await browser.close();
    await new Promise(resolve => server.close(resolve));
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
