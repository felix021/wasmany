// CHROMIUM_PATH=/path/to/chromium node browser.cjs wasmany.wasm arknested.hap
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const zlib = require('node:zlib');
const { chromium } = require('playwright');

const [wasmPath, hapPath] = process.argv.slice(2);
assert.ok(wasmPath && hapPath, 'supply a unified Wasm runtime and the nested list HAP');
const web = path.resolve(__dirname, '../../../web');
const wasm = zlib.gzipSync(fs.readFileSync(wasmPath));
const mime = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json' };

const server = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost');
  res.setHeader('Cross-Origin-Opener-Policy', 'same-origin');
  res.setHeader('Cross-Origin-Embedder-Policy', 'require-corp');
  if (url.pathname === '/runtime/wasmany.wasm.gz') {
    res.setHeader('Content-Type', 'application/octet-stream');
    return res.end(wasm);
  }
  const file = path.resolve(web, '.' + (url.pathname === '/' ? '/index.html' : url.pathname));
  if (!file.startsWith(web + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) {
    return res.writeHead(404).end();
  }
  res.setHeader('Content-Type', mime[path.extname(file)] || 'application/octet-stream');
  fs.createReadStream(file).pipe(res);
});

async function verify(page, id) {
  const lists = await page.evaluate(id => {
    const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
    const root = app.snapshot.harmony.root.children[0].children[0];
    const [side, outer] = root.children.filter(n => n.type === 'List');
    const inner = outer.children[6].children[0].children[1];
    return { side: side.action, outer: outer.action, inner: inner.action };
  }, id);
  const list = action => page.locator(`.harmony-list[data-action="${action}"]`);
  const scroll = async (action, index) => {
    const started = Date.now();
    await list(action).evaluate((el, index) => { el.scrollTop = index * 48; }, index);
    await page.waitForFunction(({ id, action, index }) => {
      const root = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id).snapshot.harmony.root;
      const find = node => node.action === action ? node : (node.children || []).map(find).find(Boolean);
      return find(root)?.scrollIndex === index;
    }, { id, action, index });
    return Date.now() - started;
  };
  const position = action => list(action).evaluate(el => el.scrollTop);
  for (const [action, expected] of [[lists.side, 96], [lists.outer, 192], [lists.inner, 36]]) {
    assert.equal(await list(action).evaluate(el => el.clientHeight), expected);
  }
  await page.evaluate(({ side, outer }) => {
    for (const action of [side, outer]) {
      document.querySelector(`.harmony-list[data-action="${action}"]`).dataset.original = 'yes';
    }
  }, lists);
  const elapsed = {
    sideJump: await scroll(lists.side, 600),
    outerAdjacent: await scroll(lists.outer, 3),
    innerJump: await scroll(lists.inner, 500),
  };
  assert.equal(await position(lists.side), 600 * 48);
  assert.equal(await position(lists.outer), 3 * 48);
  assert.equal(await list(lists.side).getAttribute('data-original'), 'yes');
  assert.equal(await list(lists.outer).getAttribute('data-original'), 'yes');

  const row = list(lists.inner).getByRole('button', { name: 'Inner 500', exact: true }).locator('..');
  const input = row.locator('input');
  await input.fill('Nested edit');
  await row.getByRole('button', { name: 'Inner 500', exact: true }).click();
  await page.waitForFunction(id => {
    return window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id).snapshot.harmony.state?.clicked === '500';
  }, id);
  assert.equal(await input.inputValue(), 'Nested edit');

  elapsed.outerBoundary = await scroll(lists.outer, 8);
  await scroll(lists.outer, 6);
  assert.equal(await position(lists.inner), 500 * 48);
  assert.equal(await input.inputValue(), 'Nested edit');
  assert.equal(await position(lists.side), 600 * 48);

  const toggle = page.getByRole('button', { name: 'Toggle side', exact: true });
  await toggle.click();
  await list(lists.side).waitFor({ state: 'detached' });
  assert.equal(await position(lists.outer), 6 * 48);
  assert.equal(await position(lists.inner), 500 * 48);
  await toggle.click();
  const sideAgain = page.locator('.harmony-list').filter({ hasText: 'Side 0' });
  await sideAgain.waitFor();
  const remountedSide = await sideAgain.getAttribute('data-action');
  assert.notEqual(remountedSide, lists.side);
  assert.equal(await position(remountedSide), 0);
  assert.equal(await position(lists.outer), 6 * 48);
  assert.equal(await input.inputValue(), 'Nested edit');
  // Deliver two scroll events in the same animation frame.
  await page.evaluate(({ side, inner }) => {
    document.querySelector(`.harmony-list[data-action="${side}"]`).scrollTop = 800 * 48;
    document.querySelector(`.harmony-list[data-action="${inner}"]`).scrollTop = 700 * 48;
  }, { side: remountedSide, inner: lists.inner });
  await page.waitForFunction(({ id, side, inner }) => {
    const root = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id).snapshot.harmony.root;
    const find = (n, action) => n.action === action ? n : (n.children || []).map(child => find(child, action)).find(Boolean);
    return find(root, side)?.scrollIndex === 800 && find(root, inner)?.scrollIndex === 700;
  }, { id, side: remountedSide, inner: lists.inner });
  assert.equal(await position(lists.outer), 6 * 48);
  return elapsed;
}

(async () => {
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const origin = `http://127.0.0.1:${server.address().port}`;
  let browser;
  try {
    browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
    const page = await browser.newPage({ serviceWorkers: 'block', viewport: { width: 1280, height: 960 } });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const id = await page.evaluate(encoded => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      return window.__wasmanyStudio.addInstance({ name: 'arknested.hap', bytes, platform: 'harmony' }).id;
    }, fs.readFileSync(hapPath).toString('base64'));
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      if (app?.bootError) throw new Error(app.bootError);
      if (app?.bootCompleted && app.snapshot?.harmony?.renderMode !== 'abc') {
        throw new Error(app.snapshot?.harmony?.diagnostic || 'missing compiled ArkUI view');
      }
      return app?.bootCompleted && app?.snapshot?.harmony?.renderMode === 'abc';
    }, id);
    console.log(JSON.stringify({ elapsedMilliseconds: await verify(page, id) }));
  } finally {
    await browser?.close();
    await new Promise(resolve => server.close(resolve));
  }
})().catch(err => { console.error(err); process.exitCode = 1; });
