// Run with the APK produced by build.sh and a local WasmAny server.
const { chromium } = require('playwright');
const path = require('node:path');
const assert = require('node:assert/strict');

async function run() {
  const apk = process.argv[2];
  assert.ok(apk, 'pass the Activity launch APK');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', err => errors.push(err.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const close = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await close.isVisible()) await close.click();
    await page.setInputFiles('#fileInput', apk);
    const card = page.locator('.device-card').last();
    const expect = text => card.getByText(text, { exact: true }).waitFor({ timeout: 12000 });
    const click = text => card.getByText(text, { exact: true }).click({ timeout: 5000 });
    const capture = async name => {
      if (process.env.WASMANY_SHOTS) {
        await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'activity-launch-' + name + '.png') });
      }
    };
    const draft = card.getByPlaceholder('Draft', { exact: true });
    const back = card.locator('[data-action="navigateBack"]');

    await expect('Home');
    await click('Open plain');
    await expect('Plain 1');
    await draft.fill('保留 draft');
    await draft.blur();
    await page.evaluate(() => window.__wasmanyStudio.getInstances().at(-1).nativeEdit);
    await click('Same with flag');
    await expect('New original to incoming');
    await expect('Current original');
    await expect('Create Start Resume Pause New Resume');
    await click('Same and adopt');
    await expect('Current adopted');
    await capture('single-top');

    await click('Cover for result');
    await expect('Cover 2');
    await click('Reorder page');
    await expect('Plain 1');
    await expect('Current reordered');
    assert.equal(await draft.inputValue(), '保留 draft');
    await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const old = app.worker;
      await app.recreateProcess();
      if (app.worker === old) throw new Error('process recreation reused the Worker');
    });
    await expect('Plain 1');
    await expect('RestoreCreate Start Restore Resume');
    assert.equal(await draft.inputValue(), '保留 draft');
    await capture('restored-reorder');
    await click('Bring cover');
    await expect('Cover 2');
    await expect('RestoreCreate Start Restore New Resume');
    await click('Finish with result');
    await expect('Result 77/-1 cover');
    await capture('returned-result');
    await click('Finish with result');
    await expect('Home result 41/-1 plain');
    assert.equal(await back.isVisible(), false);

    await click('Open single');
    await expect('Single 3');
    await click('Same without flag');
    await expect('New original to same');
    await expect('Single 3');
    await click('Cover for result');
    await expect('Cover 4');
    await click('Clear top new');
    await expect('New original to clear-new');
    await expect('Single 3');
    await back.click();
    await expect('Home');

    await click('Open plain');
    await expect('Plain 5');
    await click('Cover for result');
    await expect('Cover 6');
    await click('Clear top reuse');
    await expect('Current clear-reuse');
    await expect('Plain 5');
    await click('Cover for result');
    await expect('Cover 7');
    await click('Clear top new');
    await expect('Current clear-new');
    await expect('Plain 8');
    await capture('clear-top-replaced');
    await back.click();
    await expect('Home result 41/0 none');
    assert.equal(await back.isVisible(), false);
    assert.deepEqual(errors, []);
    console.log('Android singleTop, CLEAR_TOP and REORDER_TO_FRONT passed in Chromium');
  } finally {
    await browser.close();
  }
}

run().catch(err => { console.error(err); process.exitCode = 1; });
