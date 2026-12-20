// Run with the APK produced by build.sh and a local WasmAny server.
const { chromium } = require('playwright');
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');

async function run() {
  const apk = process.argv[2];
  assert.ok(apk, 'pass the Activity stack APK');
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
    const capture = async name => {
      if (process.env.WASMANY_SHOTS) {
        await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'activity-stack-' + name + '.png') });
      }
    };
    const back = card.locator('[data-action="navigateBack"]');
    const label = text => card.getByText(text, { exact: true });
    const expect = text => label(text).waitFor({ timeout: 12000 });
    const click = text => label(text).click({ timeout: 5000 });
    const draft = name => card.getByPlaceholder(name + ' draft', { exact: true });
    const write = async (name, text) => {
      await draft(name).fill(text);
      await draft(name).blur();
      await page.evaluate(() => window.__wasmanyStudio.getInstances().at(-1).nativeEdit);
    };
    const reopen = () => page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const worker = app.worker;
      await app.recreateProcess();
      if (worker === app.worker) throw new Error('process recreation reused the Worker');
    });

    await expect('Root fresh');
    await write('Root', '根页面');
    await click('Open editor');
    await expect('Editor 501');
    await write('Editor', '编辑文本');
    await click('Open review');
    await expect('Review direct');
    await write('Review', '审核意见');
    await click('Prepare result');
    await expect('Prepared');
    await reopen();
    await expect('Review restored 0/0');
    await expect('Review direct');
    await expect('Prepared');
    assert.equal(await draft('Review').inputValue(), '审核意见');
    await capture('restored-review');

    await back.click();
    await expect('Editor restored');
    await expect('Editor 501');
    await expect('42/-1 审核意见 with 编辑文本');
    assert.equal(await draft('Editor').inputValue(), '编辑文本');
    await capture('returned-editor');
    await click('Queue result and cover');
    await expect('Review covered');
    await reopen();
    await expect('Review restored 0/0');
    await draft('Review').press('Escape');
    await expect('42/-1 审核意见 with 编辑文本 then 43/-1 queued with 编辑文本');
    await click('Send editor result');
    await expect('Root restored');
    await expect('41/-1 编辑文本 with 根页面');
    assert.equal(await draft('Root').inputValue(), '根页面');
    assert.equal(await back.isVisible(), false);
    await capture('returned-root');

    const corrupt = await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const state = JSON.parse(new TextDecoder().decode(await app.callWorker('saveActivityState')));
      state.stack[0].resultTarget = 1;
      return JSON.stringify(state);
    });
    const worker = page.workers().find(w => new URL(w.url()).pathname.endsWith('/worker.js'));
    assert.ok(worker);
    const boot = await worker.evaluate(async ({ encoded, corrupt }) => {
      const bytes = Uint8Array.from(atob(encoded), c => c.charCodeAt(0));
      const options = { fileName: 'activity-stack.apk' };
      try {
        await WasmAny.boot(bytes, { ...options, activityState: new TextEncoder().encode(corrupt) });
        throw new Error('invalid stack accepted');
      } catch (err) {
        if (!String(err).includes('invalid saved Activity') || WasmAny.getUI() !== '{}') throw err;
      }
      return WasmAny.boot(bytes, options);
    }, { encoded: fs.readFileSync(apk).toString('base64'), corrupt });
    assert.match(boot, /Root fresh/);
    assert.deepEqual(errors, []);
    console.log('Android Activity task restored in Chromium with drafts, results, Back and Escape');
  } finally {
    await browser.close();
  }
}

run().catch(err => { console.error(err); process.exitCode = 1; });
