// Usage: WASMANY_URL=http://127.0.0.1:8080 node browser.cjs decoration.ipa
const assert = require('node:assert/strict');
const { mkdirSync } = require('node:fs');
const { join } = require('node:path');
const { chromium } = require('playwright');

async function run(file) {
  assert.ok(file, 'Pass the decoration SDK IPA');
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
    const label = text => card.getByText(text, { exact: true });
    const button = text => card.getByRole('button', { name: text, exact: true });
    const shots = process.env.WASMANY_SHOTS;
    if (shots) mkdirSync(shots, { recursive: true });
    const shot = name => shots && card.screenshot({ path: join(shots, name + '.png') });
    const section = async (n, version) => {
      await label('Backdrop ' + n).waitFor();
      await label('Heading ' + n).waitFor();
      await label('Live ' + n + ':0 v' + version).waitFor();
      const layers = await card.locator('.ios-collection').evaluate(el => {
        const nodes = Array.from(el.children).slice(1);
        return [nodes[0].textContent, nodes[nodes.length - 1].textContent];
      });
      assert.deepEqual(layers, ['Backdrop ' + n, 'Heading ' + n]);
    };

    await label('Ready').waitFor();
    await section(0, 0);
    await button('Jump').click();
    await label('Jumped with reuse').waitFor();
    await section(7, 0);
    await button('Refresh').click();
    await label('Reloaded 7').waitFor();
    await section(7, 1);
    await shot('section-7');
    await label('Live 7:1 v1').click();
    await label('Selected 7:1').waitFor();
    const collection = card.locator('.ios-collection');
    await collection.evaluate(el => { el.scrollTop += 76; });
    await label('Live 7:5 v1').waitFor();
    assert.equal(await label('Heading 7').count(), 0);
    await button('Top').click();
    await label('At top').waitFor();
    await section(0, 0);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).then(() => console.log('PASS iOS decorations, display callbacks, reuse, and section reload'))
  .catch(error => { console.error(error); process.exitCode = 1; });
