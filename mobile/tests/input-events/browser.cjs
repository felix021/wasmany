const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(apk) {
  assert.ok(apk, 'pass input.apk or set WASMANY_INPUT_EVENTS_APK');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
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

    const screen = page.locator('.device-card [data-role="screen"]').last();
    const label = text => screen.getByText(text, { exact: true });
    const button = name => screen.getByRole('button', { name, exact: true });
    const expect = text => label(text).waitFor({ timeout: 6000 });
    await expect('Input checks passed');
    await button('Click me').click();
    await expect('Click 1');
    await button('Remove click').click();
    await expect('Listener removed');
    await button('Click me').click();
    await button('Focus keys').click();
    await expect('Keys focused');
    await page.keyboard.down('ShiftLeft');
    await page.keyboard.down('KeyA');
    await expect('Key KEYCODE_A DOWN SHIFT (0)');
    await page.keyboard.down('KeyA');
    await expect('Key KEYCODE_A DOWN SHIFT (1)');
    await page.keyboard.up('KeyA');
    await expect('Key KEYCODE_A UP SHIFT (0)');
    await page.keyboard.up('ShiftLeft');
    await page.keyboard.down('KeyB');
    await expect('Activity KEYCODE_B DOWN NONE (0)');
    await page.keyboard.up('KeyB');
    await expect('Activity KEYCODE_B UP NONE (0)');
    await page.keyboard.down('ControlRight');
    await page.keyboard.press('KeyB');
    await expect('Activity KEYCODE_B UP CTRL (0)');
    await page.keyboard.up('ControlRight');
    await page.keyboard.down('KeyA');
    await expect('Key KEYCODE_A DOWN NONE (0)');
    await screen.evaluate(el => el.blur());
    await expect('Key KEYCODE_A UP NONE (0)');
    await page.keyboard.up('KeyA');
    await expect('Listener removed');
    assert.deepEqual(errors, []);
    console.log('Android click removal, Shift+A, repeat, activity fallback and focus loss passed');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_INPUT_EVENTS_APK)
  .catch(error => { console.error(error); process.exitCode = 1; });
