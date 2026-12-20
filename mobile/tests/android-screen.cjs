// Usage: node android-screen.cjs app.apk text 'Expected label' [next.apk hint 'Expected input hint' ...]
// sms-allow-hint and sms-deny-hint exercise a simulated role request in an isolated page.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function check(page, file, kind, label) {
  assert.ok(['text', 'hint', 'sms-allow-hint', 'sms-deny-hint'].includes(kind), 'invalid check type');
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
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
  const root = card.locator('.and-root');
  if (kind.startsWith('sms-')) {
    const dialog = card.locator('.dialog-box');
    await dialog.getByText('Default SMS app', { exact: true }).waitFor();
    assert.match(await dialog.locator('.dialog-msg').innerText(), /inside this WasmAny instance\?$/);
    const buttons = dialog.locator('.dialog-actions button');
    assert.deepEqual(await buttons.allTextContents(), ["Don't allow", 'Allow']);
    await buttons.nth(kind === 'sms-allow-hint' ? 1 : 0).click();
    await dialog.waitFor({ state: 'detached' });
    if (kind === 'sms-allow-hint' && process.env.WASMANY_SMS_READY) {
      await root.getByText(process.env.WASMANY_SMS_READY, { exact: true }).waitFor();
    }
  }
  const target = kind !== 'text'
    ? root.getByPlaceholder(label, { exact: true })
    : root.getByText(label, { exact: true });
  await target.first().waitFor({ state: 'attached' });
  // The first snapshot can arrive under the boot cover. Start the same
  // visibility check only once startup has actually completed.
  await page.waitForFunction(() => {
    const app = window.__wasmanyStudio.getInstances()[0];
    if (app?.bootError) throw new Error(app.bootError);
    return app?.bootCompleted && getComputedStyle(app.elBootCover).display === 'none';
  });
  // Include callbacks queued during startup. Multiple tabs may share a label.
  await page.waitForTimeout(800);
  const visible = () => target.evaluateAll(elements => elements.some(el => {
    if (!el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) return false;
    const rect = el.getBoundingClientRect();
    if (!rect.width || !rect.height) return false;
    const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
    if (!el.contains(hit)) return false;
    const style = getComputedStyle(el, el.matches('input') ? '::placeholder' : null);
    const alpha = style.color.match(/^rgba\([^)]*,\s*([\d.]+)\)$/);
    return !alpha || Number(alpha[1]) >= 0.1;
  }));
  assert.ok(await visible(), 'expected label is hidden, transparent or obscured');
  if (process.env.WASMANY_SCREEN_RESUME) {
    await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const id = 'app-' + app.id;
      window.__wasmanyWM.minimizeWindow(id);
      await app.visibilityUpdate;
      window.__wasmanyWM.restoreWindow(id);
      await app.visibilityUpdate;
    });
    await page.waitForTimeout(300);
    assert.ok(await visible(), 'expected label disappeared after resume');
  }
  if (process.env.WASMANY_SHOTS && kind.startsWith('sms-')) {
    await card.screenshot({ path: require('node:path').join(process.env.WASMANY_SHOTS, kind + '.png') });
  }
  if (process.env.WASMANY_SCREEN_MEMORY) {
    const worker = page.workers().find(w => new URL(w.url()).pathname.endsWith('/worker.js'));
    console.log(await worker.evaluate(() => ({
      MiB: globalThis.__wasmanyGoMem.buffer.byteLength / 1048576,
      native: JSON.parse(globalThis.WasmAny.gpuStats()).arm64Initialized,
    })));
  }
  const logs = await card.locator('[data-role="console"]').textContent();
  const error = logs.split('\n').find(line => /VM step limit|\[activity\] \w+:|\[inflate\]|-exc\]| exc:|go-fatal|panic:/.test(line));
  assert.ok(!error, 'guest reported an error: ' + error?.slice(0, 300));
  assert.deepEqual(errors, []);
}

async function run(args) {
  assert.ok(args.length && args.length % 3 === 0, 'pass APK, text or hint, and expected label');
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    for (let i = 0; i < args.length; i += 3) {
      const page = await browser.newPage({ serviceWorkers: 'block' });
      try {
        await check(page, ...args.slice(i, i + 3));
        console.log('PASS', i / 3 + 1);
      } catch (err) {
        console.error('FAIL', i / 3 + 1, err.message);
        process.exitCode = 1;
      } finally {
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }
}
run(process.argv.slice(2)).catch(err => { console.error(err); process.exitCode = 1; });
