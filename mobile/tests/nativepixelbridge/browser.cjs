const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const path = require('node:path');

const hap = process.argv[2];
assert.ok(hap, 'pass the SDK sample HAP');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(new URL(origin).hostname), 'use a loopback server');

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const ctx = await browser.newContext({ serviceWorkers: 'block' });
    await ctx.route('**/*', route => {
      const url = new URL(route.request().url());
      if (url.origin === origin && !url.pathname.startsWith('/api/')) return route.continue();
      return route.fulfill({ status: 403 });
    });
    await ctx.routeWebSocket(/.*/, ws => ws.close());

    const page = await ctx.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.goto(origin, { waitUntil: 'networkidle' });
    const close = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await close.isVisible()) await close.click();
    await page.setInputFiles('#fileInput', hap);

    const screen = page.locator('.device-card').last().locator('[data-role="screen"]');
    for (const text of ['Width: 4', 'Shared pixel: 204', 'ArkTS pixel: 204', 'Released: 0']) {
      await screen.getByText(text, { exact: true }).waitFor();
    }
    const release = screen.getByRole('button', { name: 'Release PixelMaps', exact: true });
    await release.click();
    await screen.getByText('Released: 201', { exact: true }).waitFor();
    await release.click();
    assert.equal(await screen.getByText('Released: 201', { exact: true }).count(), 1);
    if (process.env.WASMANY_SHOTS) {
      await fs.mkdir(process.env.WASMANY_SHOTS, { recursive: true });
      await screen.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'pixel-bridge.png') });
    }
    assert.deepEqual(errors, []);
    console.log('native PixelMap cross-module sharing, ArkTS dimensions and release passed');
  } finally {
    await browser.close();
  }
}

run().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
