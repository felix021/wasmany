const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const hap = process.argv[2] || process.env.WASMANY_ARK_ENTRY_HAP;
assert.ok(hap, 'pass the WindowStage HAP');
const encoded = fs.readFileSync(hap).toString('base64');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    await page.waitForFunction(() => !!window.__wasmanyStudio?.addInstance);
    const id = await page.evaluate(encoded => {
      const bytes = Uint8Array.from(atob(encoded), char => char.charCodeAt(0));
      return window.__wasmanyStudio.addInstance({ name: 'window-entry.hap', bytes, platform: 'harmony' }).id;
    }, encoded);
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(instance => instance.id === id);
      if (app?.bootError) throw new Error(app.bootError);
      if (!app?.bootCompleted) return false;
      const ui = app.snapshot?.harmony;
      if (ui?.renderMode !== 'abc' || ui.diagnostic || ui.currentPage !== 'pages/Home') {
        throw new Error(ui?.diagnostic || 'WindowStage did not load the requested ABC page');
      }
      return true;
    }, id);
    const card = page.locator('.device-card').last();
    await Promise.all([
      'Window-loaded home', 'Order: start-window-invalid-accepted-loaded', 'Same window: true',
      'Showing: true', 'Invalid code: 401', 'Success code: 0',
    ].map(label => card.getByText(label, { exact: true }).waitFor()));
    assert.equal(await card.locator('.harmony-tab-btn').count(), 0);
    assert.equal(await card.getByText('Provisional page').count(), 0);
    if (process.env.WASMANY_SHOTS) {
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'window-entry.png') });
    }
    assert.deepEqual(errors, []);
    console.log('WindowStage ABC main-window identity, asynchronous results and first page passed');
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
