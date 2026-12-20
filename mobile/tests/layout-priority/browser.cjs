// Check the widths read back by the UIKit app after each layout pass.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');

async function run(ipa) {
  assert.ok(ipa, 'pass layout-priority.ipa');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.route('**/*', route => {
      const u = new URL(route.request().url());
      return u.origin === origin && !u.pathname.startsWith('/api/') ? route.continue() : route.abort();
    });
    await page.routeWebSocket(/.*/, socket => socket.close());
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', ipa);
    const screen = page.locator('.device-card [data-role="screen"]').last();
    const label = text => screen.getByText(text, { exact: true });
    for (const [button, row, stack] of [
      [null, '162/70', '162/70'],
      ['Grow content', '110/70', '110/70'],
      ['Swap priority', '140/40', '140/40'],
      ['Raise width rule', '130/50', '140/40'],
    ]) {
      if (button) await label(button).click();
      await label('Row ' + row + ' Stack ' + stack).waitFor({ state: 'visible' });
    }
    assert.deepEqual(errors, []);
    console.log('UIKit row and stack widths followed content changes and constraint priorities');
  } finally {
    await browser.close();
  }
}
run(process.argv[2]).catch(err => { console.error(err); process.exitCode = 1; });
