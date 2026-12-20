const assert = require('node:assert/strict');
const { chromium } = require('playwright');

const file = process.argv[2];
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
assert.ok(file, 'pass the VariableRows-debug.apk path');

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(10000);
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue()
        : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', file);
    const card = page.locator('.device-card').last();
    const label = text => card.getByText(text, { exact: true });
    await label('Variable rows ready').waitFor();

    const read = () => page.evaluate(() => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      return app.snapshot.android.root;
    });
    const listOf = root => root.children.find(node => node.scrollable);
    const rowsOf = root => listOf(root).children;
    const rowOf = (root, id) => rowsOf(root).find(row => row.children[0]?.text === 'Variable ' + id);
    const frames = async () => {
      const rows = rowsOf(await read());
      assert.ok(rows.length > 0 && rows.length <= 14, 'snapshot must stay viewport sized');
      for (let i = 0; i < rows.length; i++) {
        assert.ok(rows[i].frame[3] > 0, 'visible rows must have a measured height');
        assert.ok(rows[i].rowToken > 0, 'visible rows must have an input token');
        if (i) assert.equal(rows[i].frame[1], rows[i - 1].frame[1] + rows[i - 1].frame[3]);
      }
      return rows.map(row => row.frame[3]);
    };
    const initial = await frames();
    assert.ok(initial[0] < initial[1] && initial[1] < initial[2]);
    assert.equal(initial[0], initial[3]);

    await label('Middle').click();
    await label('Variable 500').waitFor();
    const old = rowOf(await read(), 500);
    assert.equal(old.frame[1], -20);
    await label('Grow').click();
    await page.waitForFunction(height => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const rows = app.snapshot.android.root.children.find(node => node.scrollable).children;
      return rows.some(row => row.children[0]?.text === 'Variable 500' && row.frame[3] > height + 40);
    }, old.frame[3]);
    const stale = await page.evaluate(async ({ id, rowToken }) => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      return JSON.parse(await app.callWorker('tapView', { id, path: rowToken })).android.root;
    }, old);
    assert.equal(stale.children[0].text, 'Variable rows ready');

    for (let i = 1; i <= 12; i++) {
      await label('Batch').click();
      await label('Batch ' + i).waitFor();
      await page.waitForFunction(() => !window.__wasmanyStudio.getInstances().at(-1).snapshot.android.scrollPending);
      await frames();
      assert.equal(rowOf(await read(), 500).frame[1], -20);
    }
    const anchor = rowOf(await read(), 500);
    await card.locator('[data-android-tap="' + anchor.id + '"]').click();
    await card.getByText(/^Selected 500 at 524 created /).waitFor();

    await label('End').click();
    await label('Variable 999').waitFor();
    const end = await read();
    const last = rowOf(end, 999);
    assert.equal(last.frame[1] + last.frame[3], listOf(end).viewport[1]);
    await label('Top').click();
    await label('Variable 0').waitFor();
    assert.deepEqual((await frames()).slice(0, 3), initial.slice(0, 3));

    const viewport = card.locator('[data-scroll-view]').last();
    await viewport.hover();
    await page.mouse.wheel(0, 180);
    await label('Variable 0').waitFor({ state: 'detached' });
    await label('Top').click();
    await label('Variable 0').waitFor();

    // Worker layout, snapshot serialization, and RPC latency only.
    const performanceStats = await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      clearInterval(app.timerHandle);
      const list = app.snapshot.android.root.children.find(node => node.scrollable);
      const encoder = new TextEncoder();
      const samples = [];
      let maxNodes = 0;
      let maxBytes = 0;
      for (let i = 0; i < 66; i++) {
        const start = performance.now();
        const json = await app.callWorker('scrollViewBy', { id: list.id, dx: 0, dy: i % 2 ? -320 : 320 });
        if (i >= 6) samples.push(performance.now() - start);
        const node = JSON.parse(json).android.root.children.find(node => node.scrollable);
        const atTop = node.children.some(row => row.children[0]?.text === 'Variable 0');
        if (atTop !== (i % 2 === 1)) throw new Error('worker scroll did not reach the expected rows');
        maxNodes = Math.max(maxNodes, node.children.length);
        maxBytes = Math.max(maxBytes, encoder.encode(json).length);
      }
      samples.sort((a, b) => a - b);
      return { samples: samples.length, medianMs: (samples[29] + samples[30]) / 2,
        p95Ms: samples[56], maxNodes, maxBytes };
    });
    assert.ok(performanceStats.maxNodes <= 14);
    console.log(performanceStats);
    const log = await card.locator('[data-role="console"]').textContent();
    assert.doesNotMatch(log, / exc:|panic:|go-fatal|VM step limit/);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}

run().catch(error => { console.error(error); process.exitCode = 1; });
