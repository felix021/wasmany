// Usage: WASMANY_URL=http://127.0.0.1:8080 node browser.cjs flow.ipa
const assert = require('node:assert/strict');
const { mkdirSync } = require('node:fs');
const { join } = require('node:path');
const { chromium } = require('playwright');

async function run(file) {
  assert.ok(file, 'Pass the Flow Layout SDK IPA');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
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
    const help = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', file);
    const card = page.locator('.device-card').last();
    const list = card.locator('.ios-collection');
    const label = text => card.getByText(text, { exact: true });
    const button = text => card.getByRole('button', { name: text, exact: true });
    const shots = process.env.WASMANY_SHOTS;
    if (shots) mkdirSync(shots, { recursive: true });
    const shot = name => shots && card.screenshot({ path: join(shots, name + '.png') });

    const section = async (index, x) => {
      await label('Band ' + index).waitFor();
      await label('Header ' + index).waitFor();
      const row = label('Flow ' + index + ':0');
      await row.waitFor();
      assert.equal(await row.evaluate(el => el.parentElement.parentElement.offsetLeft), x);
      assert.equal(await list.evaluate(el => el.children[1].textContent), 'Band ' + index);
    };

    await label('Ready').waitFor();
    await section(0, 28);
    await button('Jump').click();
    await label('Jumped with reuse').waitFor();
    await section(7, 28);
    await button('Shift').click();
    await label('Shifted').waitFor();
    await section(7, 50);
    await shot('shifted-section');
    await label('Flow 7:1').click();
    await label('Selected 7:1').waitFor();
    await list.evaluate(el => { el.scrollTop = 8 * 44066 - 40; });
    await label('Footer 7').waitFor();
    await label('Header 8').waitFor();
    await shot('section-boundary');
    await button('Top').click();
    await label('At top').waitFor();
    await section(0, 50);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).then(() => console.log('PASS iOS Flow Layout superclass geometry, decoration reuse, and scrolling'))
  .catch(error => { console.error(error); process.exitCode = 1; });
