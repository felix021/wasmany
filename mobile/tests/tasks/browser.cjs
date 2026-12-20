// Run with the APK, IPA and HAP described in docs/mobile-compatibility-review.md.
const { chromium } = require('playwright');
const fs = require('node:fs');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

// WASMANY_NAV_PERF keeps the short 20-cycle sample. WASMANY_NAV_CYCLES
// selects the soak length and WASMANY_NAV_MAX_GROWTH_MIB limits growth after warm-up.
function navigationOptions() {
  const { WASMANY_NAV_PERF, WASMANY_NAV_CYCLES, WASMANY_NAV_HEAP } = process.env;
  function limit(name) {
    const value = process.env[name];
    if (value === undefined) return;
    const bytes = Number(value) * 1024 ** 2;
    assert.ok(value.trim() && Number.isFinite(bytes) && bytes >= 0, name + ' must be a nonnegative number');
    return bytes;
  }
  const maxGrowthBytes = limit('WASMANY_NAV_MAX_GROWTH_MIB');
  const maxRetainedBytes = limit('WASMANY_NAV_MAX_RETAINED_MIB');
  const sampleHeap = WASMANY_NAV_HEAP === '1' || maxRetainedBytes !== undefined;
  if (!WASMANY_NAV_PERF && WASMANY_NAV_CYCLES === undefined && maxGrowthBytes === undefined && !sampleHeap) {
    return null;
  }
  const cycles = Number(WASMANY_NAV_CYCLES ?? 20);
  assert.ok(Number.isSafeInteger(cycles) && cycles > 0, 'WASMANY_NAV_CYCLES must be a positive integer');
  return { cycles, maxGrowthBytes, sampleHeap, maxRetainedBytes };
}

const { clickTimer, navigationTimings } = require('../navigation/timing.cjs');

// Re-open a visible row without saving. Time the browser click through
// the next DOM update, including guest callbacks but excluding final paint.
async function measureNavigation(page, platform, { cycles, maxGrowthBytes, sampleHeap, maxRetainedBytes }) {
  const worker = page.workers().find(w => new URL(w.url()).pathname.endsWith('/worker.js'));
  assert.ok(worker, 'application Worker not found');
  // Linear memory capacity includes free space. It is not a live heap count.
  const capacity = () => worker.evaluate(() => globalThis.__wasmanyGoMem.buffer.byteLength);
  const step = await clickTimer(page);
  const runCycles = count => page.evaluate(async ({ count, step }) => {
    const app = window.__wasmanyStudio.getInstances()[0];
    const detail = () => app.elScreen.querySelector('input');
    const row = () => Array.from(app.elScreen.querySelectorAll('button, div'))
      .find(el => el.textContent === 'Task 501' && !el.children.length);
    const open = [], back = [];
    const snapshotBytes = () => new TextEncoder().encode(app.lastSnapshotJSON).length;
    const listBytes = snapshotBytes();
    let editorBytes;
    for (let i = 0; i < count; i++) {
      open.push(await step(row(), detail));
      if (i === 0) editorBytes = snapshotBytes();
      back.push(await step(app.btnBack, row));
    }
    return { open, back, listBytes, editorBytes };
  }, { count, step });

  const before = await capacity();
  const { listBytes, editorBytes } = await runCycles(3);
  const sample = async cycles => {
    if (!sampleHeap) return { cycles, bytes: await capacity() };
    const stats = await worker.evaluate(() => {
      if (!globalThis.__wasmanyReadHeap) throw Error('Rebuild the app runtime with -tags wasmany_memstats');
      const heap = globalThis.__wasmanyReadHeap();
      return { ...heap, bytes: globalThis.__wasmanyGoMem.buffer.byteLength };
    });
    return { cycles, ...stats };
  };
  const first = await sample(0);
  const baseline = first.bytes;
  const capacityCurve = [first];
  const open = [], back = [];
  const batchSize = Math.ceil(cycles / 20);
  for (let completed = 0; completed < cycles;) {
    const count = Math.min(batchSize, cycles - completed);
    const batch = await runCycles(count);
    for (const time of batch.open) open.push(time);
    for (const time of batch.back) back.push(time);
    completed += count;
    capacityCurve.push(await sample(completed));
  }
  await step.dispose();
  const after = capacityCurve.at(-1).bytes;
  const growthBytes = Math.max(...capacityCurve.map(sample => sample.bytes)) - baseline;
  console.log(platform, `open and back, ${cycles} samples`, {
    open: navigationTimings(open), back: navigationTimings(back), listBytes, editorBytes,
    before, baseline, after, growthBytes, maxGrowthBytes, capacityCurve,
  });
  if (sampleHeap) {
    const last = capacityCurve.at(-1);
    const retainedBytes = last.liveBytes - first.liveBytes;
    console.log('heap samples', JSON.stringify({ platform, capacityCurve, retainedBytes, maxRetainedBytes,
      retainedObjects: last.liveObjects - first.liveObjects,
      allocatedPerCycle: Math.round((last.totalAllocated - first.totalAllocated) / cycles),
    }));
    if (maxRetainedBytes !== undefined) {
      assert.ok(retainedBytes <= maxRetainedBytes,
        `${platform} live heap grew by ${retainedBytes} bytes after warm-up, limit ${maxRetainedBytes} bytes`);
    }
  }
  if (maxGrowthBytes !== undefined) {
    assert.ok(growthBytes <= maxGrowthBytes,
      `${platform} Wasm capacity grew by ${growthBytes} bytes after warm-up, limit ${maxGrowthBytes} bytes`);
  }
}

async function run() {
  assert.ok(process.argv.length > 2, 'pass guest files');
  const navigation = navigationOptions();
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    for (const file of process.argv.slice(2)) {
      assert.match(file, /\.(apk|ipa|hap)$/);
      const page = await browser.newPage();
      page.setDefaultTimeout(12000);
      const errors = [];
      page.on('pageerror', err => errors.push(err.message));
      await page.route('**/*', route => {
        const url = new URL(route.request().url());
        return url.origin === origin && !url.pathname.startsWith('/api/')
          ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
      });
      const open = async () => {
        await page.goto(origin, { waitUntil: 'networkidle' });
        await page.waitForFunction(() => !!window.__wasmanyStudio?.launchInstalledApp);
      };
      const platform = file.endsWith('.apk') ? 'android' : file.endsWith('.ipa') ? 'ios' : 'harmony';
      const install = () => page.evaluate(async ({ encoded, platform }) => {
        const bytes = Uint8Array.from(atob(encoded), c => c.charCodeAt(0));
        const name = 'Tasks';
        const meta = await window.__wasmanyFS.installApp({ name, originalName: name + '.' +
          ({ android: 'apk', ios: 'ipa', harmony: 'hap' })[platform], bytes, platform });
        return meta.id;
      }, { encoded: fs.readFileSync(file).toString('base64'), platform });
      const launch = id => page.evaluate(async id => {
        const apps = await window.__wasmanyFS.listInstalledApps();
        const meta = apps.find(app => app.id === id);
        if (!meta) throw new Error('installation missing');
        await window.__wasmanyStudio.launchInstalledApp(meta);
      }, id);
      const card = page.locator('.device-card').last();
      const text = name => card.getByText(name, { exact: true });
      const input = card.locator('input.and-input, input.ios-input, input.harmony-text-input');
      const visible = async label => {
        const item = text(label);
        await item.waitFor();
        assert.ok(await item.evaluate(el => {
          const box = el.getBoundingClientRect();
          const target = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
          return !!target && el.contains(target);
        }), label + ' is clipped or covered');
      };
      const shot = async stage => {
        if (process.env.WASMANY_SHOTS) await card.screenshot({
          path: require('node:path').join(process.env.WASMANY_SHOTS, platform + '-' + stage + '.png'),
        });
      };
      const jump = async expected => {
        await text('Task 0').waitFor();
        await text('Jump').click();
        await visible(expected);
        await text('Task 0').waitFor({ state: 'detached' });
        assert.ok(await card.getByText(/^Task [0-9]+$/).count() < 100);
      };
      try {
        await open();
        const id = await install();
        await launch(id);
        await jump('Task 501');
        if (platform === 'harmony') {
          await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            if (await app.callWorker('getUI') !== app.lastSnapshotJSON) {
              throw new Error('reading the page changed its event IDs');
            }
          });
          const list = card.locator('.harmony-list');
          const original = await list.elementHandle();
          assert.equal(await list.evaluate(el => el.scrollTop), 500 * 48);
          await list.evaluate(el => { el.scrollTop = el.scrollHeight; });
          await visible('Task 999');
          await list.evaluate(el => { el.scrollTop = 500 * 48 + 5; });
          await visible('Task 501');
          assert.equal(await original.evaluate(el => el.isConnected && el.scrollTop), 500 * 48 + 5);
        }
        if (platform === 'android') {
          await text('First task 500 / 500').waitFor();
          await text('Insert').click();
          await text('First task 500 / 501').waitFor();
          await text('Delete').click();
          await text('First task 500 / 500').waitFor();
        }
        if (navigation) await measureNavigation(page, platform, navigation);
        await text('Task 501').click();
        await input.fill('Unsaved');
        const transitions = await page.evaluate(async () => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const wm = window.__wasmanyWM;
          const previous = app.callWorker;
          const sent = [];
          let emittedFrame = false;
          app.callWorker = function (cmd, args, ...rest) {
            if (cmd === 'setBackgrounded') sent.push(args.hidden);
            return previous.call(this, cmd, args, ...rest);
          };
          try {
            const id = 'app-' + app.id;
            wm.minimizeWindow(id);
            wm.minimizeWindow(id);
            await app.visibilityUpdate;
            if (!app.backgrounded || app.vsyncActive || app.timerHandle) throw new Error('app is still active');
            // Simulate messages from the old DOM reaching the Worker after
            // suspension. They must neither edit the draft nor pop the page.
            if (app.platform !== 'harmony') {
              const field = app.elScreen.querySelector('input[data-view-id]');
              const edit = await app.callWorker('setViewText', {
                id: Number(field.dataset.viewId), phase: 'change', text: 'late input',
              });
              const back = await app.callWorker('navigateBack');
              emittedFrame = edit !== '{}' || back !== '{}';
            }
            wm.restoreWindow(id);
            wm.restoreWindow(id);
            await app.visibilityUpdate;
            if (app.backgrounded) throw new Error('app is still hidden');
            if (emittedFrame) {
              const value = app.elScreen.querySelector('input[data-view-id]')?.value;
              throw new Error('hidden input produced a new frame, restored draft: ' + value);
            }
            if (!!app.timerHandle !== (app.platform !== 'harmony')) throw new Error('incorrect foreground polling');
            return sent;
          } finally {
            app.callWorker = previous;
          }
        });
        assert.deepEqual(transitions, [true, false]);
        if (platform === 'android') await text('Resumed PSRT').waitFor();
        if (platform === 'ios') await text('Resumed').waitFor();
        assert.equal(await input.inputValue(), 'Unsaved');
        await input.focus();
        const back = card.locator('[data-action="navigateBack"]');
        await back.waitFor();
        if (platform === 'harmony') {
          assert.equal(await card.locator('.harmony-tab-btn').count(), 0);
          await input.fill('blocked');
          await back.click();
          await page.waitForFunction(() => !window.__wasmanyStudio.getInstances()[0].btnBack.disabled);
          assert.equal(await input.inputValue(), 'blocked');
          await input.fill('Unsaved');
        }
        if (platform === 'android') await input.press('Escape');
        else await back.click();
        await visible('Task 501');
        assert.equal(await back.isVisible(), false);
        if (platform === 'android') await text('First task 500 / 500').waitFor();
        await text('Task 501').click();
        assert.equal(await input.inputValue(), 'Task 501');
        await input.fill('');
        await page.keyboard.type('Edited ', { delay: 20 });
        if (platform !== 'harmony') {
          await page.waitForFunction(() => !window.__wasmanyStudio.getInstances()[0].nativeEdit);
        }
        const editor = await input.elementHandle();
        await page.keyboard.type('50');
        await page.waitForFunction(() => !window.__wasmanyStudio.getInstances()[0].nativeEdit);
        assert.ok(await editor.evaluate(el => el.isConnected && document.activeElement === el));
        if (platform === 'ios') {
          await text('Changed').waitFor();
          await input.press('Enter');
          await page.waitForFunction(() => !document.activeElement.matches('.ios-input'));
          await input.focus();
          await input.press('End');
        }
        assert.equal(await input.inputValue(), 'Edited 50');
        await shot('editor');
        // Save immediately, without waiting for a debounce or idle refresh.
        await page.keyboard.type('1');
        await text('Save').click();
        await visible('Edited 501');
        await text('Task 500').waitFor();
        assert.equal(await input.count(), 0);
        await shot('saved');
        await page.waitForFunction(async id =>
          (await window.__wasmanyFS.readPreferences(id))?.includes('Edited 501'), id);
        await open();
        await launch(id);
        await jump('Edited 501');
        await text('Edited 501').click();
        assert.equal(await input.inputValue(), 'Edited 501');
        // A burst of transitions still needs every guest lifecycle callback,
        // but only the final resume should render a snapshot.
        const burst = await page.evaluate(async () => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const call = app.callWorker.bind(app);
          const applied = app.applySnapshotJSON.bind(app);
          const states = [];
          const resumes = new Set();
          let renders = 0;
          app.callWorker = async (cmd, opts, ...rest) => {
            const result = await call(cmd, opts, ...rest);
            if (cmd === 'setBackgrounded') {
              states.push(opts.hidden);
              if (!opts.hidden) resumes.add(result);
            }
            return result;
          };
          app.applySnapshotJSON = (snapshot, ...args) => {
            if (resumes.has(snapshot)) renders++;
            return applied(snapshot, ...args);
          };
          for (let i = 0; i < 8; i++) {
            app.minimized = !app.minimized;
            app.syncVisibility();
          }
          await app.visibilityUpdate;
          return [states, renders, app.backgrounded];
        });
        assert.deepEqual(burst, [[true, false, true, false, true, false, true, false], 1, false]);
        assert.equal(await input.inputValue(), 'Edited 501');
        assert.deepEqual(errors, []);
        console.log(platform, 'list, detail, suspend, resume, edit, save, return, reload passed');
      } catch (error) {
        console.error(platform, errors, await page.evaluate(() => window.__wasmanyStudio.getInstances().map(app =>
          [app.bootError, app.elScreen.textContent.slice(0, 400), app.logs.slice(-5)])));
        if (await card.isVisible()) await shot('failure').catch(() => {});
        throw error;
      } finally {
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }
}
run().catch(err => { console.error(err); process.exitCode = 1; });
