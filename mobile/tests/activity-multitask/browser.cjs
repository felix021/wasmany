// Run with the APK produced by build.sh and a local WasmAny server.
const { clickTimer, navigationTimings } = require('../navigation/timing.cjs');
const { chromium } = require('playwright');
const path = require('node:path');
const assert = require('node:assert/strict');

async function run() {
  const apk = process.argv[2];
  assert.ok(apk, 'pass the Android multitask APK');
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
    const back = card.locator('[data-action="navigateBack"]');
    const draft = screen => card.getByPlaceholder(screen + ' draft', { exact: true });
    const write = async (screen, text) => {
      await draft(screen).fill(text);
      await draft(screen).blur();
      await page.evaluate(() => window.__wasmanyStudio.getInstances().at(-1).nativeEdit);
    };
    const capture = async name => {
      if (process.env.WASMANY_SHOTS) {
        await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'activity-multitask-' + name + '.png') });
      }
    };
    const recreate = async () => page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const previous = app.worker;
      await app.recreateProcess();
      if (previous === app.worker) throw new Error('process recreation reused the Worker');
    });
    await expect('Task 1 root');
    await write('Home', '首页草稿');
    await click('Open lab task');
    await expect('Task 2 root');
    await write('Lab', '实验草稿');
    await click('Open details');
    await expect('Task 2 child');
    await write('Detail', '详情草稿');
    await click('Home task');
    await expect('Task 1 root');
    assert.equal(await draft('Home').inputValue(), '首页草稿');
    await click('Open lab task');
    await expect('Task 2 child');
    assert.equal(await draft('Detail').inputValue(), '详情草稿');

    if (process.env.WASMANY_MULTITASK_PERF === '1') {
      const worker = page.workers().find(w => new URL(w.url()).pathname.endsWith('/worker.js'));
      const capacity = () => worker.evaluate(() => globalThis.__wasmanyGoMem.buffer.byteLength / 1048576);
      const step = await clickTimer(page);
      const times = [], MiB = [await capacity()];
      for (let batch = 0; batch < 10; batch++) {
        times.push(...await page.evaluate(async step => {
          const screen = window.__wasmanyStudio.getInstances()[0].elScreen;
          const result = [];
          for (let j = 0; j < 200; j++) {
            const label = j % 2 ? 'Open lab task' : 'Home task';
            const next = j % 2 ? 'Task 2 child' : 'Task 1 root';
            const button = [...screen.querySelectorAll('.and-btn')].find(b => b.textContent === label);
            result.push(await step(button, () => screen.textContent.includes(next)));
            const draft = j % 2 ? '详情草稿' : '首页草稿';
            if (screen.querySelector('input')?.value !== draft) throw Error('draft lost on ' + next);
          }
          return result;
        }, step));
        MiB.push(await capacity());
      }
      await step.dispose();
      console.log(JSON.stringify({ count: times.length, MiB, ...navigationTimings(times) }));
      assert.ok(Math.max(...MiB) - MiB[0] <= 24, 'task switches grew Wasm capacity by more than 24 MiB');
    }
    await recreate();
    await expect('Task 2 child');
    await expect('Restored');
    assert.equal(await draft('Detail').inputValue(), '详情草稿');
    await capture('restored-details');
    await back.click();
    await expect('Task 2 root');
    assert.equal(await draft('Lab').inputValue(), '实验草稿');
    await back.click();
    await expect('Task 1 root');
    await expect('Restored');
    assert.equal(await draft('Home').inputValue(), '首页草稿');
    assert.equal(await back.isVisible(), false);
    await capture('returned-home');

    await click('Open single task');
    await expect('Task 3 root');
    await write('Single', '单实例草稿');
    await click('Open details');
    await expect('Task 3 child');
    await click('Bring single task');
    await expect('Task 3 root');
    await expect('Single intent first to again');
    assert.equal(await draft('Single').inputValue(), '单实例草稿');
    await capture('single-task');
    await back.click();
    await expect('Task 1 root');

    await click('Open lab for result');
    await expect('Task 4 root');
    await click('Finish with result');
    await expect('Home result 41/0 none');
    assert.equal(await back.isVisible(), false);
    assert.deepEqual(errors, []);
    console.log('Android task switching, process restoration, singleTask and cross-task result cancellation passed in Chromium');
  } finally {
    await browser.close();
  }
}

run().catch(err => { console.error(err); process.exitCode = 1; });
