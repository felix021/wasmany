const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

async function run(apk) {
  assert.ok(apk, 'pass path-ops.apk or set WASMANY_PATH_OPS_APK');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ deviceScaleFactor: 1, serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/') ? route.continue() : route.abort();
    });
    await page.routeWebSocket(/.*/, socket => socket.close());
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', apk);
    const card = page.locator('.device-card').last();
    await card.getByText('Path ops passed', { exact: true }).waitFor({ state: 'attached' });
    const canvas = card.locator('canvas.gpu-canvas.active');
    await canvas.waitFor();
    const board = await canvas.screenshot();
    const samples = [
      [26, 90, [37, 99, 235, 255]], [117, 145, [37, 99, 235, 255]],
      [117, 86, [255, 255, 255, 255]],
      [231, 124, [22, 163, 74, 255]], [155, 83, [255, 255, 255, 255]],
      [30, 245, [220, 38, 38, 255]], [77, 246, [255, 255, 255, 255]],
      [168, 207, [147, 51, 234, 255]], [220, 246, [255, 255, 255, 255]],
    ];
    const actual = await page.evaluate(async ({ png, coords, size }) => {
      const image = new Image();
      image.src = 'data:image/png;base64,' + png;
      await image.decode();
      const capture = document.createElement('canvas');
      capture.width = image.width;
      capture.height = image.height;
      const ctx = capture.getContext('2d', { willReadFrequently: true });
      ctx.drawImage(image, 0, 0);
      return coords.map(([x, y]) => Array.from(ctx.getImageData(
        Math.round(x * image.width / size[0]), Math.round(y * image.height / size[1]), 1, 1,
      ).data));
    }, { png: board.toString('base64'), coords: samples.map(([x, y]) => [x, y]),
      size: await canvas.evaluate(element => [element.width, element.height]) });
    for (let i = 0; i < samples.length; i++) {
      const [x, y, expected] = samples[i];
      assert.deepEqual(actual[i], expected, `pixel at (${x}, ${y})`);
    }
    assert.deepEqual(errors, []);
    if (process.env.WASMANY_SHOTS) {
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      fs.writeFileSync(path.join(process.env.WASMANY_SHOTS, 'path-ops.png'), board);
    }
    console.log('Android Path SDK checks and Canvas2D pixels passed');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_PATH_OPS_APK)
  .catch(error => { console.error(error); process.exitCode = 1; });
