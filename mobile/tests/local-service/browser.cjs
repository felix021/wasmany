const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(apk) {
  assert.ok(apk, 'pass local.apk or set WASMANY_LOCAL_SERVICE_APK');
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

    const card = page.locator('.device-card').last();
    const text = label => card.getByText(label, { exact: true });
    const visible = label => text(label).waitFor({ timeout: 10000 });
    await visible('Ready to bind');
    await visible('Created 0');
    for (const generation of [1, 2]) {
      await text('Bind').click();
      await visible('Bound 42');
      await visible('Created ' + generation);
      await text('Unbind').click();
      await visible('Released');
    }
    assert.deepEqual(errors, []);
    console.log('Android local service bind, unbind, destroy and recreation passed');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_LOCAL_SERVICE_APK)
  .catch(error => { console.error(error); process.exitCode = 1; });
