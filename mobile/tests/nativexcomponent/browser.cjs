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
    const im = screen.locator('img[data-ark-tap]');
    const button = name => screen.getByRole('button', { name, exact: true });
    const state = label => screen.getByText(label, { exact: true }).waitFor();
    const frame = async (width, rgb) => {
      await im.waitFor({ state: 'visible' });
      await page.waitForFunction(([width, rgb]) => {
        const card = [...document.querySelectorAll('.device-card')].at(-1);
        const image = card?.querySelector('img[data-ark-tap]');
        if (!image?.complete || image.naturalWidth !== width || image.naturalHeight !== 64) return false;
        const canvas = document.createElement('canvas');
        canvas.width = canvas.height = 1;
        const ctx = canvas.getContext('2d');
        ctx.drawImage(image, 0, 0, 1, 1);
        const rgba = ctx.getImageData(0, 0, 1, 1).data;
        return rgba[3] === 255 && rgb.every((value, i) => rgba[i] === value);
      }, [width, rgb], { polling: 100, timeout: 10000 });
    };

    await state('Loaded counters: 10000');
    await frame(96, [32, 93, 166]);
    await im.click({ position: { x: 18, y: 20 } });
    await frame(96, [218, 140, 55]);
    await button('Resize surface').click();
    await frame(120, [42, 179, 94]);
    if (process.env.WASMANY_SHOTS) {
      await fs.mkdir(process.env.WASMANY_SHOTS, { recursive: true });
      await screen.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'native-xcomponent.png') });
    }
    await button('Toggle surface').click();
    await im.waitFor({ state: 'detached' });
    await button('Read counters').click();
    await state('Read counters: 11120');
    assert.deepEqual(errors, []);
    console.log('native XComponent rendered, received a click and resize, and released its window');
  } finally {
    await browser.close();
  }
}

run().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
