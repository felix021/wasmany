const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const hap = process.argv[2] || process.env.WASMANY_NATIVE_WINDOW_HAP;
assert.ok(hap, 'pass the native window HAP');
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
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      return window.__wasmanyStudio.addInstance({ name: 'native-window.hap', bytes, platform: 'harmony' }).id;
    }, encoded);
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      if (app?.bootError) throw new Error(app.bootError);
      if (!app?.bootCompleted) return false;
      if (app.snapshot?.harmony?.renderMode !== 'abc' || app.snapshot.harmony.diagnostic) {
        throw new Error(app.snapshot?.harmony?.diagnostic || 'missing ABC view');
      }
      return true;
    }, id);

    const card = page.locator('.device-card').last();
    const image = card.locator('.harmony-arkui-view img[src^="data:image/png;base64,"]');
    const label = name => card.getByText(name, { exact: true });
    const click = name => card.getByRole('button', { name, exact: true }).click();
    const state = (key, want) => page.waitForFunction(({ id, key, want }) => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      const snap = app?.snapshot?.harmony;
      if (snap?.diagnostic) throw new Error(snap.diagnostic);
      return snap?.state?.[key] === want;
    }, { id, key, want });
    const pixels = () => image.evaluate(async img => {
      await img.decode();
      const canvas = document.createElement('canvas');
      canvas.width = img.naturalWidth;
      canvas.height = img.naturalHeight;
      if (canvas.width !== 96 || canvas.height !== 64) throw new Error('unexpected native frame dimensions');
      const ctx = canvas.getContext('2d');
      ctx.drawImage(img, 0, 0);
      return [[0, 0], [10, 10], [24, 10]].map(([x, y]) => Array.from(ctx.getImageData(x, y, 1, 1).data));
    });

    const base = [0x1a, 0x34, 0x6b, 255], accent = [0xeb, 0x8b, 0x21, 255];
    await label('Loaded: 1').waitFor();
    assert.deepEqual(await pixels(), [base, base, base]);
    await click('Dirty update');
    await state('updated', '2');
    assert.deepEqual(await pixels(), [base, accent, base]);
    await click('Test queue');
    await state('queuePassed', '2');
    assert.deepEqual(await pixels(), [base, accent, base]);
    if (process.env.WASMANY_SHOTS) {
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'native-window.png') });
    }
    await click('Destroy producer');
    await state('producerDestroyed', '2');
    assert.deepEqual(await pixels(), [base, accent, base]);
    await click('Toggle surface');
    await label('Destroyed: 1').waitFor();
    assert.equal(await image.count(), 0);
    await click('Toggle surface');
    await label('Loaded: 3').waitFor();
    assert.deepEqual(await pixels(), [base, base, base]);
    assert.deepEqual(errors, []);
    console.log('Native ARM64 XComponent pixels, dirty update, queue, destruction and remount passed');
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
