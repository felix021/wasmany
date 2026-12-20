const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const hap = process.argv[2];
assert.ok(hap, 'pass the ArkUI navigation HAP');
const encoded = fs.readFileSync(hap).toString('base64');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ viewport: { width: 1280, height: 1000 }, serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    await page.waitForFunction(() => !!window.__wasmanyStudio?.addInstance);
    const id = await page.evaluate(encoded => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      return window.__wasmanyStudio.addInstance({ name: 'ark-navigation.hap', bytes, platform: 'harmony' }).id;
    }, encoded);
    await page.waitForFunction(id => {
      const app = window.__wasmanyStudio.getInstances().find(instance => instance.id === id);
      if (app?.bootError) throw new Error(app.bootError);
      if (app?.bootCompleted && app.snapshot?.harmony?.renderMode !== 'abc') {
        throw new Error(app.snapshot?.harmony?.diagnostic || 'missing ABC view');
      }
      return app?.bootCompleted && app.snapshot?.harmony?.renderMode === 'abc';
    }, id);
    const card = page.locator('.device-card').last();
    const text = value => card.getByText(value, { exact: true });
    const visible = (...labels) => Promise.all(labels.map(label => text(label).waitFor()));
    const button = name => card.getByRole('button', { name, exact: true });
    const input = title => card.getByPlaceholder(title + ' draft', { exact: true });
    const back = card.locator('[data-action="navigateBack"]');
    async function screenshot(name) {
      if (!process.env.WASMANY_SHOTS) return;
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, name) });
    }

    await visible('Home shown: 1', 'Depth: 1', 'Argument: none');
    await back.waitFor({ state: 'hidden' });
    await input('Home').fill('Kept at home');
    await button('Open details').click();
    await visible('Detail shown: 1', 'Depth: 2', 'Argument: first');
    await input('Detail').fill('Kept in first');
    await button('Open another detail').click();
    await visible('Detail shown: 1', 'Depth: 3', 'Argument: second', 'Matching details: 2');
    assert.equal(await input('Detail').inputValue(), 'New draft');
    await button('Close detail').click();
    await visible('Detail shown: 2', 'Depth: 2', 'Argument: first');
    assert.equal(await input('Detail').inputValue(), 'Kept in first');

    await button('Open review').click();
    await visible('Review shown: 1', 'Depth: 3', 'Argument: to review');
    await button('Back to detail').click();
    await visible('Detail shown: 3', 'Argument: reviewed');
    await input('Detail').fill('blocked');
    const transition = await page.evaluate(async id => {
      const app = window.__wasmanyStudio.getInstances().find(instance => instance.id === id);
      const wm = window.__wasmanyWM;
      const windowID = 'app-' + id;
      const events = [];
      const call = app.callWorker;
      app.callWorker = function (method, args, ...rest) {
        if (method === 'setBackgrounded') events.push(args.hidden);
        return call.call(this, method, args, ...rest);
      };
      try {
        wm.minimizeWindow(windowID);
        wm.minimizeWindow(windowID);
        await app.visibilityUpdate;
        if (!app.backgrounded) throw new Error('app did not enter the background');
        const hidden = JSON.parse(await app.callWorker('harmonyAction', { action: 'router:back', value: '' }));
        wm.restoreWindow(windowID);
        wm.restoreWindow(windowID);
        await app.visibilityUpdate;
        if (app.backgrounded) throw new Error('app did not resume');
        return { events, hiddenPage: hidden.harmony.currentPage };
      } finally {
        app.callWorker = call;
      }
    }, id);
    assert.deepEqual(transition, { events: [true, false], hiddenPage: 'pages/DetailPage' });
    await visible('Detail shown: 4', 'Depth: 2', 'Argument: reviewed');
    assert.equal(await input('Detail').inputValue(), 'blocked');
    await screenshot('ark-navigation-resumed.png');
    await back.click();
    await page.waitForFunction(id => !window.__wasmanyStudio.getInstances().find(instance => instance.id === id).btnBack.disabled, id);
    await visible('Detail shown: 4', 'Depth: 2');

    await input('Detail').fill('Keep editing');
    await button('Open review').click();
    await visible('Review shown: 1', 'Depth: 3');
    await button('Replace with detail').click();
    await visible('Detail shown: 1', 'Depth: 3', 'Argument: replaced', 'Matching details: 2');
    assert.equal(await input('Detail').inputValue(), 'New draft');
    await button('Back home').click();
    await visible('Home shown: 2', 'Depth: 1', 'Argument: saved');
    assert.equal(await input('Home').inputValue(), 'Kept at home');
    await back.waitFor({ state: 'hidden' });

    await button('Open details').click();
    await visible('Detail shown: 1', 'Argument: first');
    assert.equal(await input('Detail').inputValue(), 'New draft');
    await button('Open review').click();
    await visible('Review shown: 1', 'Depth: 3');
    await button('Clear history').click();
    await visible('Review shown: 1', 'Depth: 1', 'First route: ReviewPage', 'Depth after clear: 1', 'Matching details: 0');
    await back.waitFor({ state: 'hidden' });
    await screenshot('ark-navigation-cleared.png');
    assert.deepEqual(errors, []);
    console.log('ArkUI ABC duplicate pages, route params, replace, targeted back, snapshot restore and history clear passed');
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
