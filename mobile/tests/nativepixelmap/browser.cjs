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
    const image = screen.locator('img[src^="data:image/png;base64,"]');
    const button = name => screen.getByRole('button', { name, exact: true });
    const frame = async (background, patch) => {
      await image.waitFor({ state: 'visible' });
      await page.waitForFunction(([background, patch]) => {
        const surface = [...document.querySelectorAll('.device-card')].at(-1)
          ?.querySelector('[data-role="screen"] img[src^="data:image/png;base64,"]');
        if (!surface?.complete || surface.naturalWidth !== 96 || surface.naturalHeight !== 64) return false;
        const canvas = document.createElement('canvas');
        canvas.width = 96;
        canvas.height = 64;
        const context = canvas.getContext('2d', { willReadFrequently: true });
        context.drawImage(surface, 0, 0);
        const pixel = (x, y, rgba) => context.getImageData(x, y, 1, 1).data.every((v, i) => v === rgba[i]);
        return pixel(5, 12, patch) && pixel(5, 9, background) &&
          pixel(5, 18, background) && pixel(95, 63, background);
      }, [background, patch], { polling: 100, timeout: 10000 });
    };
    await screen.getByText('PixelMap state: 10', { exact: true }).waitFor();
    await frame([32, 93, 166, 255], [255, 0, 0, 128]);
    if (process.env.WASMANY_SHOTS) {
      await fs.mkdir(process.env.WASMANY_SHOTS, { recursive: true });
      await screen.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'pixelmap-png.png') });
    }
    await button('Show JPEG').click();
    await screen.getByText('PixelMap state: 20', { exact: true }).waitFor();
    const green = [41, 179, 94, 255];
    await frame(green, green);
    if (process.env.WASMANY_SHOTS) {
      await screen.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'pixelmap-jpeg.png') });
    }
    await button('Toggle surface').click();
    await image.waitFor({ state: 'detached' });
    await button('Read PixelMap state').click();
    await screen.getByText('PixelMap state: 21', { exact: true }).waitFor();
    assert.deepEqual(errors, []);
    console.log('native PixelMap PNG alpha, JPEG pixels and teardown passed');
  } finally {
    await browser.close();
  }
}

run().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
