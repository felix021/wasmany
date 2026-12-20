// Pass the APK and IPA built from this directory.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');
const path = require('node:path');

async function check(browser, origin, file) {
  const page = await browser.newPage({ serviceWorkers: 'block' });
  try {
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const close = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await close.isVisible()) await close.click();
    await page.setInputFiles('#fileInput', file);
    const card = page.locator('.device-card').last();
    const open = card.getByText('Edit profile', { exact: true });
    await open.click({ timeout: 15000 });
    const box = card.locator('.dialog-box');
    await box.waitFor({ timeout: 5000 });
    assert.equal(await box.locator('.dialog-input').count(), 2);
    const name = box.getByPlaceholder('Name');
    const code = box.getByPlaceholder('Code');
    assert.equal(await code.getAttribute('type'), 'password');
    await name.fill('草稿');
    await code.fill('1234');
    const token = await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const dialog = app.snapshot.android?.dialog || app.snapshot.ios.alert;
      const field = document.activeElement;
      const index = field.selectionStart;
      app.applySnapshotJSON(app.lastSnapshotJSON, true);
      if (document.activeElement !== field || field.selectionStart !== index) throw Error('lost input focus');
      const wm = window.__wasmanyWM;
      wm.minimizeWindow('app-' + app.id);
      await app.visibilityUpdate;
      await app.callWorker('tapDialog', { index: 1, dialogId: dialog.dialogId });
      wm.restoreWindow('app-' + app.id);
      await app.visibilityUpdate;
      return dialog.dialogId;
    });
    assert.ok(token);
    if (file.endsWith('.ipa')) {
      assert.ok(await box.getByText('Remove').isDisabled());
      const response = await page.evaluate(dialogId =>
        window.__wasmanyStudio.getInstances()[0].callWorker('tapDialog', { dialogId, index: 2 }), token);
      assert.equal(response, '{}');
    }
    assert.equal(await name.inputValue(), '草稿');
    assert.equal(await code.inputValue(), '1234');
    if (process.env.WASMANY_SHOTS) await card.screenshot({
      path: path.join(process.env.WASMANY_SHOTS, 'dialog-' + path.extname(file).slice(1) + '.png'),
    });
    const save = box.getByText('Save', { exact: true });
    await save.evaluate(b => { b.click(); b.click(); });
    await page.waitForFunction(first => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const current = app.snapshot.android?.dialog || app.snapshot.ios?.alert;
      return current && current.dialogId !== first;
    }, token, { timeout: 5000 });
    await page.evaluate(async dialogId => {
      const app = window.__wasmanyStudio.getInstances()[0];
      app.applySnapshotJSON(await app.callWorker('tapDialog', { index: 1, dialogId }));
    }, token);
    assert.equal(await name.inputValue(), 'Initial');
    assert.equal(await code.inputValue(), '');
    await name.fill('');
    await save.click();
    await card.getByText('Saved twice', { exact: true }).waitFor({ timeout: 5000 });
    await open.click();
    await box.getByText('Cancel', { exact: true }).click();
    await card.getByText('Cancelled', { exact: true }).waitFor({ timeout: 5000 });
    if (file.endsWith('.apk')) {
      await card.getByText('Wait for decisions', { exact: true }).click();
      const confirm = box.getByText('Confirm', { exact: true });
      await confirm.waitFor({ timeout: 5000 });
      const first = await page.evaluate(() => window.__wasmanyStudio.getInstances()[0].snapshot.android.dialog.dialogId);
      await confirm.click();
      await page.waitForFunction(id => {
        const current = window.__wasmanyStudio.getInstances()[0].snapshot.android.dialog;
        return current && current.dialogId !== id;
      }, first, { timeout: 5000 });
      await confirm.click();
      await card.getByText('Both confirmed', { exact: true }).waitFor({ timeout: 5000 });
    }
    assert.deepEqual(errors, []);
    console.log(path.extname(file), 'dialog drafts, replay rejection, empty and secure inputs, repeated presentation passed');
  } finally {
    await page.close();
  }
}

(async () => {
  const files = process.argv.slice(2);
  assert.ok(files.length);
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
    for (const file of files) await check(browser, origin, file);
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
