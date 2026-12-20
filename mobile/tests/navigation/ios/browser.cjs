// Usage: WASMANY_URL=http://127.0.0.1:8080 node browser.cjs navigation.ipa
const assert = require('node:assert/strict');
const { mkdirSync } = require('node:fs');
const { join } = require('node:path');
const { chromium } = require('playwright');

async function run(file) {
  assert.ok(file, 'Pass the navigation SDK IPA');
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
    const button = name => card.getByRole('button', { name, exact: true });
    const barButton = name => card.locator('.ios-navigation').getByRole('button', { name, exact: true });
    const shots = process.env.WASMANY_SHOTS;
    if (shots) mkdirSync(shots, { recursive: true });
    const shot = name => shots && card.screenshot({ path: join(shots, name + '.png') });
    const text = value => card.getByText(value, { exact: true }).waitFor();
    const title = value => card.locator('.ios-navigation-title').getByText(value, { exact: true }).waitFor();
    const dialog = async value => {
      const layer = card.getByRole('dialog');
      await layer.getByText(value, { exact: true }).waitFor();
      const boxes = await layer.evaluate(el => {
        const stage = el.closest('.ios-stage');
        return [el.offsetWidth, el.offsetHeight, stage.offsetWidth, stage.offsetHeight];
      });
      assert.deepEqual(boxes.slice(0, 2), boxes.slice(2), 'full-screen modal leaves the underlying page exposed');
    };
    await title('Home');
    await text('Count 0');
    await barButton('Add').click();
    await text('Count 1');
    await button('Open detail').click();
    await title('Detail');
    const editor = card.getByPlaceholder('Draft', { exact: true });
    await editor.fill('Browser draft');
    await page.waitForFunction(() => JSON.stringify(window.__wasmanyStudio.getInstances()[0]?.snapshot).includes('Browser draft'));
    await barButton('Present').click();
    await title('Sheet');
    await dialog('Sheet shown');
    assert.ok(await editor.evaluate(el => el.closest('[inert]') !== null), 'covered input is not inert');
    await button('Nest').click();
    await title('Nested');
    assert.ok(await button('Back').isVisible(), 'modal navigation cannot go back');
    await button('Confirm').click();
    await title('Confirmation');
    await dialog('Confirmation ready');
    await shot('nested-modal');
    assert.ok(!await button('Back').isVisible(), 'Back reaches a covered navigation stack');

    await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const id = 'app-' + app.id;
      window.__wasmanyWM.minimizeWindow(id);
      await app.visibilityUpdate;
      window.__wasmanyWM.restoreWindow(id);
      await app.visibilityUpdate;
    });
    await title('Confirmation');
    await dialog('Resumed');
    await shot('resumed-modal');
    await button('Done').click();
    await title('Nested');
    await dialog('Dismissed');
    await button('Back').click();
    await title('Sheet');
    await dialog('Sheet shown');
    await barButton('Close').click();
    await title('Detail');
    assert.equal(await editor.inputValue(), 'Browser draft');
    assert.equal(await card.getByRole('dialog').count(), 0);
    await shot('restored-detail');
    await barButton('Home').click();
    await title('Home');
    await text('Count 1');
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).then(() => console.log('PASS iOS navigation, nested modal, draft and background resume'))
  .catch(error => { console.error(error); process.exitCode = 1; });
