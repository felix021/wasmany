const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(ipa) {
  assert.ok(ipa, 'pass scroll.ipa or set WASMANY_IOS_SCROLL_VIEW_IPA');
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
    const card = page.locator('.device-card').last();
    const scroll = card.locator('.ios-scroll');
    const offset = () => scroll.evaluate(el => [el.scrollLeft, el.scrollTop]);
    const status = label => card.getByText(label, { exact: true }).waitFor({ timeout: 10000 });
    await status('Insets 11,17,23,29');
    await status('Offset -17,-11');
    assert.deepEqual(await offset(), [0, 0]);
    await scroll.hover();
    await page.mouse.wheel(40, 50);
    await status('Offset 23,39');
    assert.deepEqual(await offset(), [40, 50]);
    await card.getByRole('button', { name: 'Jump' }).click();
    await status('Offset 279,423');
    assert.deepEqual(await offset(), [296, 434]);
    await scroll.evaluate(el => el.scrollTo(10000, 10000));
    await status('Offset 449,663');
    assert.deepEqual(await offset(), [466, 674]);
    await scroll.evaluate(el => el.scrollTo(0, 0));
    await status('Offset -17,-11');
    assert.deepEqual(await offset(), [0, 0]);
    await card.getByRole('button', { name: 'Overshoot' }).click();
    await status('Offset -27,-21');
    assert.deepEqual(await offset(), [0, 0]);
    await scroll.hover();
    await page.mouse.wheel(30, 30);
    await status('Offset 3,9');
    assert.deepEqual(await offset(), [20, 20]);
    assert.deepEqual(errors, []);
    console.log('iOS inset, visibility, and browser scroll bounds passed');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_IOS_SCROLL_VIEW_IPA)
  .catch(error => { console.error(error); process.exitCode = 1; });
