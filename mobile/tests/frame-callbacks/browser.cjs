const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

async function run(apk) {
  assert.ok(apk, 'pass frames.apk or set WASMANY_FRAME_CALLBACKS_APK');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ deviceScaleFactor: 1, serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/') ? route.continue() : route.abort();
    });
    await page.routeWebSocket(/.*/, socket => socket.close());
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', apk);
    const card = page.locator('.device-card').last();
    const visible = text => card.getByText(text, { exact: true }).waitFor({ timeout: 10000 });
    await visible('Ready for frames');
    await page.evaluate(() => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const send = app.callWorker.bind(app);
      window.frameTimes = [];
      app.callWorker = (cmd, arg, transfers) => {
        if (cmd === 'vsync') window.frameTimes.push(performance.now());
        return send(cmd, arg, transfers);
      };
    });
    const schedule = () => card.getByText('Schedule', { exact: true }).click();
    await schedule();
    await visible('Frames passed');
    await page.waitForTimeout(450);
    const times = await page.evaluate(() => window.frameTimes);
    assert.equal(times.length, 2, 'a one-shot callback must not keep the render loop running');
    assert.ok(times[1] - times[0] >= 175, 'delayed frame fired early');
    await visible('Frames passed');
    await schedule();
    await visible('First frame');
    const background = minimized => page.evaluate(value => {
      const app = window.__wasmanyStudio.getInstances()[0];
      app.minimized = value;
      app.syncVisibility();
      return app.visibilityUpdate;
    }, minimized);
    await background(true);
    await page.waitForTimeout(350);
    assert.equal(await page.evaluate(() => window.frameTimes.length), 3);
    await background(false);
    await visible('Frames passed');
    await page.waitForTimeout(250);
    assert.equal(await page.evaluate(() => window.frameTimes.length), 4);
    assert.deepEqual(errors, []);
    if (process.env.WASMANY_SHOTS) {
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'frames.png') });
    }
    console.log('Android frame metrics, delay, cancellation, suspension and idle passed', times);
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_FRAME_CALLBACKS_APK)
  .catch(error => { console.error(error); process.exitCode = 1; });
