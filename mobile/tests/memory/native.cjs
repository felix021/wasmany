// Check a large iOS heap and an Android app that loads its first library on demand.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run(files) {
  assert.ok(files.length && files.every(f => /\.(ipa|apk)$/.test(f)));
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    for (const file of files) {
      const split = file.endsWith('/base.apk');
      for (const mode of split ? ['split-only', 'base-and-split'] : ['dbt', 'tier1', 'go']) {
        const page = await browser.newPage({ serviceWorkers: 'block' });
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
        await page.evaluate(mode => {
          const send = Worker.prototype.postMessage;
          Worker.prototype.postMessage = function (msg, ...rest) {
            if (msg.cmd === 'boot') msg.options.arm64Mode = mode;
            return send.call(this, msg, ...rest);
          };
        }, split ? 'dbt' : mode);
        const started = page.waitForEvent('worker', w => new URL(w.url()).pathname.endsWith('/worker.js'));
        await page.setInputFiles('#fileInput', file);
        let worker = await started;
        const card = page.locator('.device-card').last();
        const label = text => card.getByText(text, { exact: true });
        const capacity = () => worker.evaluate(() => globalThis.__wasmanyGoMem.buffer.byteLength / 1048576);
        const android = file.endsWith('.apk');
        try {
          await label(android ? 'Java ready' : '140 MiB verified').waitFor();
          if (split) {
            const path = require('node:path');
            const extra = path.join(path.dirname(file), 'split_config.arm64_v8a.apk');
            const replacement = page.waitForEvent('worker', w => new URL(w.url()).pathname.endsWith('/worker.js'));
            const closed = worker.waitForEvent('close');
            await page.setInputFiles('#fileInput', mode === 'split-only' ? extra : [file, extra]);
            [worker] = await Promise.all([replacement, closed]);
            await page.waitForFunction(() => {
              const apps = window.__wasmanyStudio.getInstances();
              return apps.length === 1 && apps[0].bootCompleted && apps[0].spec.splits.length === 1;
            });
            await label('Java ready').waitFor();
          }
          const before = await capacity();
          const metrics = () => worker.evaluate(() => JSON.parse(globalThis.WasmAny.gpuStats()));
          if (android) {
            assert.equal((await metrics()).arm64Initialized, false);
            await label('Call missing JNI').click();
            await card.getByText(/^Missing JNI (0|unavailable)$/).waitFor();
            assert.equal((await metrics()).arm64Initialized, false, 'missing JNI allocated an ARM64 heap');
            await label('Load native').click();
            await label('Native result 42 / buffer 43').waitFor();
            const native = await metrics();
            assert.equal(native.arm64Initialized, true);
            assert.ok(native.arm64Steps > 0);
          }
          const after = await capacity();
          const stats = await worker.evaluate(() => globalThis.__wasmanyArm64?.stats());
          console.log(JSON.stringify({ platform: android ? 'android' : 'ios', mode, before, after, stats }));
          if (mode === 'go') assert.ok(!stats || stats.mode === 'go');
          else {
            assert.equal(stats.mode, split ? 'dbt' : mode);
            assert.equal(stats.compileErrors, 0);
            assert.ok(stats.tier1Steps > 0);
            if (mode === 'tier1') assert.equal(stats.tier2Steps, 0);
            if (!android && mode === 'dbt') assert.ok(stats.tier2Steps > 0);
          }
          assert.deepEqual(errors, []);
        } catch (err) {
          console.error((await card.innerText()).slice(-800), await page.evaluate(() =>
            window.__wasmanyStudio.getInstances()[0]?.logs.slice(-7)));
          throw err;
        } finally {
          await page.close();
        }
      }
    }
  } finally {
    await browser.close();
  }
}

run(process.argv.slice(2)).catch(err => { console.error(err); process.exitCode = 1; });
