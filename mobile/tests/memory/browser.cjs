// Supply the APK, IPA and HAP built under mobile/tests/tasks.
const { chromium } = require('playwright');
const fs = require('node:fs');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run(files) {
  assert.deepEqual(files.map(f => f.slice(-4)), ['.apk', '.ipa', '.hap']);
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', err => errors.push(err.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const platforms = ['android', 'ios', 'harmony'];
    const capacity = worker => worker.evaluate(() => globalThis.__wasmanyGoMem.buffer.byteLength / 1048576);
    const workers = [];
    const samples = [];
    for (const [i, file] of files.entries()) {
      const platform = platforms[i];
      const started = page.waitForEvent('worker', w => new URL(w.url()).pathname.endsWith('/worker.js'));
      const id = await page.evaluate(({ platform, encoded }) => {
        const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
        const start = performance.now();
        const app = window.__wasmanyStudio.addInstance({ name: 'Tasks', bytes, platform });
        app.testStart = start;
        return app.id;
      }, { platform, encoded: fs.readFileSync(file).toString('base64') });
      const worker = await started;
      workers.push(worker);
      await page.waitForFunction(id => {
        const app = window.__wasmanyStudio.getInstances().find(a => a.id === id);
        if (app?.bootError) throw new Error(app.bootError);
        if (!app?.bootCompleted || !app.elScreen.textContent.includes('Task 0')) return false;
        app.testElapsed = performance.now() - app.testStart;
        return true;
      }, id);
      const readyMs = await page.evaluate(id =>
        window.__wasmanyStudio.getInstances().find(a => a.id === id).testElapsed, id);
      samples.push({ id, platform, readyMs, MiB: await capacity(worker) });
    }
    console.log(JSON.stringify({ samples, totalMiB: samples.reduce((sum, row) => sum + row.MiB, 0) }));
    // A single eager 128 MiB heap would exceed the budget for all three.
    assert.ok(samples.reduce((sum, row) => sum + row.MiB, 0) < 128);
    // Rapid transitions must stay ordered, and a minimized instance must
    // leave both other windows active. Use the window manager for both paths.
    await page.evaluate(async () => {
      const [app, ios, harmony] = window.__wasmanyStudio.getInstances();
      const id = 'app-' + app.id;
      const wm = window.__wasmanyWM;
      for (let i = 0; i < 4; i++) {
        wm.minimizeWindow(id);
        wm.restoreWindow(id);
      }
      wm.minimizeWindow(id);
      await app.visibilityUpdate;
      if (!app.backgrounded || app.timerHandle || ios.backgrounded || harmony.backgrounded || !ios.timerHandle) {
        throw new Error('visibility leaked across instances');
      }
      wm.restoreWindow(id);
      await app.visibilityUpdate;
      if (!app.timerHandle || app.backgrounded || app.pending.size) throw new Error('resume did not settle');
    });
    // One instance moves to a different window. The other two must stay put.
    await page.evaluate(() => {
      const [app] = window.__wasmanyStudio.getInstances();
      Array.from(app.elScreen.querySelectorAll('button')).find(b => b.textContent === 'Jump').click();
    });
    await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0].elScreen.textContent.includes('Task 501'));
    // Exercise the same Go exit hook as a trap while a user action and
    // an unrelated RPC both await a reply. The other windows must survive.
    await workers[1].evaluate(() => {
      WasmAny.tapView = () => new Promise(() => {});
      WasmAny.navigateBack = () => {
        activeGo.exit(2);
        return new Promise(() => {});
      };
    });
    const failure = await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances()[1];
      const replies = Promise.allSettled([app.callWorker('tapView', { id: 1 }), app.callWorker('navigateBack')]);
      const result = await Promise.race([replies, new Promise(resolve => setTimeout(() => resolve(null), 2500))]);
      if (!result) throw new Error('Go exit left pending Worker calls');
      return [result.map(r => r.reason?.message), app.pending.size, !!app.worker,
        !!app.timerHandle, app.elBusyBar.classList.contains('active'), app.bootCompleted, app.bootError];
    });
    assert.match(failure[6], /exit code 2/);
    assert.deepEqual(failure.slice(0, 6), [[failure[6], failure[6]], 0, false, false, false, false]);
    const replacement = page.waitForEvent('worker', w => new URL(w.url()).pathname.endsWith('/worker.js'));
    await page.evaluate(() => window.__wasmanyStudio.getInstances()[1].start());
    workers[1] = await replacement;
    assert.deepEqual(await page.evaluate(() => window.__wasmanyStudio.getInstances().map(app =>
      [app.bootCompleted, app.bootError, app.elScreen.textContent.includes('Task 501')])),
    [[true, '', true], [true, '', false], [true, '', false]]);
    for (const i of [1, 0, 2]) {
      const exited = workers[i].waitForEvent('close');
      await page.evaluate(id => window.__wasmanyStudio.removeInstance(id), samples[i].id);
      await exited;
      const remaining = await page.evaluate(() => window.__wasmanyStudio.getInstances().map(app =>
        [app.platform, app.elScreen.textContent.includes('Task 0'), app.elScreen.textContent.includes('Task 501')]));
      platforms.splice(platforms.indexOf(samples[i].platform), 1);
      assert.deepEqual(remaining, platforms.map(platform => [platform, platform !== 'android', platform === 'android']));
    }
    // A file read may finish after the window was closed. It must not create
    // a detached Worker or retain the bytes after teardown.
    const late = await page.evaluate(async () => {
      let finish;
      const file = { arrayBuffer: () => new Promise(resolve => { finish = resolve; }) };
      const app = window.__wasmanyStudio.addInstance({ name: 'Closed', platform: 'android', file });
      window.__wasmanyStudio.removeInstance(app.id);
      finish(new ArrayBuffer(8));
      await Promise.resolve();
      return [!!app.worker, !!app.spec.bytes, app.pending.size];
    });
    assert.deepEqual(late, [false, false, 0], 'a removed instance resumed booting');
    const cancelled = await page.evaluate(async () => {
      const fetch = window.fetch;
      let signal;
      window.fetch = (_, options) => new Promise((resolve, reject) => {
        signal = options?.signal;
        signal?.addEventListener('abort', () => reject(signal.reason), { once: true });
      });
      try {
        const app = window.__wasmanyStudio.addInstance({ name: 'Download', platform: 'android', url: '/test.apk' });
        window.__wasmanyStudio.removeInstance(app.id);
        await Promise.resolve();
        return [signal?.aborted, !!app.worker, app.bootError];
      } finally {
        window.fetch = fetch;
      }
    });
    assert.deepEqual(cancelled, [true, false, '']);
    const restarted = await page.evaluate(async () => {
      const reads = [];
      const file = { arrayBuffer: () => new Promise(resolve => reads.push(resolve)) };
      const app = window.__wasmanyStudio.addInstance({ name: 'Restart', platform: 'android', file });
      const boot = app.start();
      reads[0](new ArrayBuffer(8));
      await Promise.resolve();
      const stale = !!app.worker || !!app.spec.bytes;
      window.__wasmanyStudio.removeInstance(app.id);
      reads[1](new ArrayBuffer(8));
      await boot;
      return [stale, !!app.worker, app.bootError, app.pending.size];
    });
    assert.deepEqual(restarted, [false, false, '', 0]);
    // Worker script errors occur before the runtime can reply to boot.
    await page.route('**/worker.js*', route => route.abort());
    await page.evaluate(() => {
      window.__wasmanyStudio.addInstance({ name: 'Startup', platform: 'ios', bytes: Uint8Array.of(1) });
    });
    await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0]?.bootError, null, { timeout: 5000 });
    const startup = await page.evaluate(() => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const state = [!!app.worker, app.pending.size, !!app.timerHandle, app.bootCompleted, app.bootError];
      window.__wasmanyStudio.removeInstance(app.id);
      return state;
    });
    assert.deepEqual(startup.slice(0, 4), [false, 0, false, false]);
    assert.match(startup[4], /worker/i);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}

run(process.argv.slice(2)).catch(err => { console.error(err); process.exitCode = 1; });
