// Run against a local WasmAny server with GridRecycler-debug.apk from this project.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(apk) {
  assert.ok(apk, 'pass GridRecycler-debug.apk');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.abort();
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', apk);
    const card = page.locator('.device-card').last();
    const label = text => card.getByText(text, { exact: true });
    await label('Grid ready').waitFor();

    const grid = () => page.evaluate(() =>
      window.__wasmanyStudio.getInstances().at(-1).snapshot.android.root.children[2]);
    const tile = (node, n) => node.children.find(child => child.text.split('\n')[0] === 'Tile ' + n);
    const waitTile = n => page.waitForFunction(n => {
      const grid = window.__wasmanyStudio.getInstances().at(-1)?.snapshot?.android?.root?.children?.[2];
      return grid?.children.some(child => child.text.split('\n')[0] === 'Tile ' + n);
    }, n);

    const initial = await grid();
    const header = tile(initial, 0);
    assert.equal(header.frame[2] + 6, initial.viewport[0]);
    const row = [1, 2, 3].map(n => tile(initial, n).frame);
    assert.equal(row[0][1], row[1][1]);
    assert.equal(row[1][1], row[2][1]);
    assert.equal(row[0][3], row[1][3]);
    assert.equal(row[1][3], row[2][3]);
    assert.equal(row[0][0] + row[0][2] + 6, row[1][0]);
    assert.equal(row[1][0] + row[1][2] + 6, row[2][0]);
    assert.equal(row[0][2] + row[1][2] + row[2][2] + 18, initial.viewport[0]);
    assert.notEqual(tile(initial, 4).frame[3], row[0][3]);
    const stale = tile(initial, 2);

    await label('Middle').click();
    await waitTile(2400);
    assert.equal(tile(await grid(), 2400).frame[1], -8);
    const unchanged = await page.evaluate(async ({ id, rowToken }) => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const reply = await app.callWorker('tapView', { id, path: rowToken });
      return JSON.parse(reply).android.root.children[0].text;
    }, stale);
    assert.equal(unchanged, 'Grid ready');
    const target = tile(await grid(), 2402);
    await card.locator('[data-android-tap="' + target.id + '"]').click();
    await label('Selected 2402 id 2403').waitFor();

    await label('End').click();
    await waitTile(3999);
    const last = tile(await grid(), 3999).frame;
    assert.equal(last[1] + last[3], 655);
    await label('Start').click();
    await waitTile(0);
    const viewport = card.locator('[data-scroll-view="' + initial.id + '"]');
    await viewport.hover();
    await page.mouse.wheel(0, 170);
    await label('Tile 0').waitFor({ state: 'detached' });
    assert.ok((await grid()).children.length < 36);
    const log = await card.locator('[data-role="console"]').textContent();
    assert.doesNotMatch(log, / exc:|panic:|go-fatal|VM step limit/);
    console.log('Android GridLayoutManager mixed spans, variable row heights, stale taps and scrolling passed');
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).catch(error => { console.error(error); process.exitCode = 1; });
