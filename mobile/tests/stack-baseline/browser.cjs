const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(ipa) {
  assert.ok(ipa, 'pass stack-baseline.ipa or set WASMANY_IOS_STACK_BASELINE_IPA');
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
    await page.setInputFiles('#fileInput', ipa);

    const screen = page.locator('.device-card [data-role="screen"]').last();
    const label = text => screen.getByText(text, { exact: true });
    const button = name => screen.getByRole('button', { name, exact: true });
    const frame = (node, accessory = false) => node.evaluate((el, parent) => {
      const { left, top, width, height } = (parent ? el.parentElement : el).style;
      return [left, top, width, height].map(value => parseFloat(value));
    }, accessory);
    const check = (actual, expected, action) => {
      assert.ok(expected.every((value, index) => Math.abs(actual[index] - value) < 0.05),
        `unexpected geometry after ${action || 'launch'}: ${actual}, expected ${expected}`);
    };

    for (const [action, title, accessory] of [
      [null, [0, 2.9, 144, 20], [156, 0]],
      ['Last baseline', [0, 28.9, 144, 20], [156, 0]],
      ['Wrap title', [0, 8.9, 144, 40], [156, 0]],
      ['Grow title', [0, 0, 144, 60], [156, 8.9]],
      ['Narrow row', [0, 0, 80, 90], [92, 38.9]],
      ['Hide accessory', [0, 0, 172, 60], null],
      ['Reorder accessory', [92, 0, 80, 90], [0, 38.9]],
    ]) {
      if (action) await button(action).click();
      const status = `Title ${title[1].toFixed(1)} ${title[3].toFixed(1)}` +
        (accessory ? ` Accessory ${accessory[0].toFixed(1)} ${accessory[1].toFixed(1)}` : ' Hidden');
      await label(status).waitFor({ state: 'visible' });
      check(await frame(label(title[3] === 20 ? 'Title' : 'First line Next')), title, action);
      if (accessory) {
        check(await frame(label('Caption'), true), accessory, action);
      } else {
        await label('Caption').waitFor({ state: 'hidden' });
      }
    }
    assert.deepEqual(errors, []);
    console.log('UIKit stack baselines followed text, font, width, visibility, and arrangement changes');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_IOS_STACK_BASELINE_IPA)
  .catch(error => { console.error(error); process.exitCode = 1; });
