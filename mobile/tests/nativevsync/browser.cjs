const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const hap = process.argv[2] || process.env.WASMANY_NATIVE_VSYNC_HAP;
assert.ok(hap, 'pass the NativeVSync HAP');
const encoded = fs.readFileSync(hap).toString('base64');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.addInitScript(() => {
      window.vsyncTimes = [];
      const post = Worker.prototype.postMessage;
      Worker.prototype.postMessage = function (message, ...args) {
        if (message.cmd === 'vsync') window.vsyncTimes.push(message.ts);
        return post.call(this, message, ...args);
      };
    });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    await page.waitForFunction(() => !!window.__wasmanyStudio?.addInstance);
    const id = await page.evaluate(encoded => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      return window.__wasmanyStudio.addInstance({ name: 'native-vsync.hap', bytes, platform: 'harmony' }).id;
    }, encoded);
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      if (app?.bootError) throw new Error(app.bootError);
      if (!app?.bootCompleted) return false;
      if (app.snapshot?.harmony?.renderMode !== 'abc' || app.snapshot.harmony.diagnostic) {
        throw new Error(app.snapshot?.harmony?.diagnostic || 'missing ABC view');
      }
      return true;
    }, id);

    const card = page.locator('.device-card').last();
    const label = text => card.getByText(text, { exact: true });
    const click = name => card.getByRole('button', { name, exact: true }).click();
    const image = card.locator('.harmony-arkui-view img[src^="data:image/png;base64,"]');
    const requestCount = () => page.evaluate(() => window.vsyncTimes.length);
    const pixel = () => image.evaluate(async img => {
      await img.decode();
      const canvas = document.createElement('canvas');
      canvas.width = img.naturalWidth;
      canvas.height = img.naturalHeight;
      const ctx = canvas.getContext('2d');
      ctx.drawImage(img, 0, 0);
      return Array.from(ctx.getImageData(10, 10, 1, 1).data);
    });
    const idle = async count => {
      await page.waitForTimeout(140);
      assert.equal(await requestCount(), count);
    };
    async function visibility(hidden) {
      return page.evaluate(async ({ id, hidden }) => {
        const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
        const wm = window.__wasmanyWM;
        if (hidden) wm.minimizeWindow('app-' + id);
        else wm.restoreWindow('app-' + id);
        await app.visibilityUpdate;
        if (app.backgrounded !== hidden) throw new Error('visibility transition did not settle');
        return window.vsyncTimes.length;
      }, { id, hidden });
    }

    await label('Frames: 1').waitFor();
    assert.deepEqual(await pixel(), [1, 0x40, 0x80, 255]);
    await idle(1);
    // Replay a compositor timestamp once. Only the next distinct frame
    // may reach the guest, and its outstanding callback must survive.
    await page.evaluate(id => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      const schedule = app._requestHarmonyVSync;
      app._requestHarmonyVSync = function () {
        delete this._requestHarmonyVSync;
        const raf = window.requestAnimationFrame;
        window.requestAnimationFrame = callback => raf(() => {
          window.replayedFrame = true;
          callback(window.vsyncTimes.at(-1));
        });
        try { schedule.call(this); } finally { window.requestAnimationFrame = raf; }
      };
    }, id);
    await click('Request twice');
    await page.waitForFunction(() => window.replayedFrame);
    await label('Trace: 13').waitFor();
    await idle(2);
    await click('Request multiple');
    await label('Trace: 3456').waitFor();
    assert.deepEqual(await pixel(), [5, 0x40, 0x80, 255]);
    await idle(4);
    await click('Fill and cancel queue');
    await idle(4);

    await click('Animate');
    await page.waitForFunction(() => window.vsyncTimes.length > 4);
    const suspended = await visibility(true);
    await idle(suspended);
    await visibility(false);
    await label('Frames: 35').waitFor();
    await label('Status: 0').waitFor();
    assert.deepEqual(await pixel(), [35, 0x40, 0x80, 255]);
    const finished = await requestCount();
    assert.ok(finished === 34 || finished === 35, 'unexpected frame requests through resume');
    await idle(finished);
    if (process.env.WASMANY_SHOTS) {
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'native-vsync.png') });
    }

    await click('Animate');
    await page.waitForFunction(finished => window.vsyncTimes.length > finished, finished);
    await card.getByRole('button', { name: 'Toggle surface', exact: true }).evaluate(button => button.click());
    await image.waitFor({ state: 'detached' });
    const closed = await requestCount();
    const frameLabel = card.getByText(/^Frames: /);
    const finalFrames = await frameLabel.textContent();
    assert.ok(closed > finished && closed < finished + 30, 'destruction must stop a running animation');
    // A rAF already requested before the destroy action can still report a
    // timestamp. Its empty response settles the clock without a guest callback.
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(candidate => candidate.id === id);
      return !app.vsyncActive && !app.vsyncPending && !app.vsyncInFlight;
    }, id);
    const settled = await requestCount();
    assert.ok(settled <= closed + 1, 'destruction left more than one in-flight frame');
    await idle(settled);
    assert.equal(await frameLabel.textContent(), finalFrames);
    const times = await page.evaluate(() => window.vsyncTimes);
    const intervals = times.slice(1).map((time, i) => time - times[i]);
    assert.ok(intervals.every(delta => delta > 0));
    assert.deepEqual(errors, []);
    console.log(`Native ARM64 VSync passed, ${settled} frame RPCs, none over each 140 ms idle check`);
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
