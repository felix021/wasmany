const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const hap = process.argv[2] || process.env.WASMANY_ARK_STACK_HAP;
assert.ok(hap, 'pass the ArkUI Navigation stack HAP');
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
      return window.__wasmanyStudio.addInstance({ name: 'stack.hap', bytes, platform: 'harmony' }).id;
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
    const visible = (...labels) => Promise.all(labels.map(label => card.getByText(label, { exact: true }).waitFor()));
    const click = name => card.getByRole('button', { name, exact: true }).click();
    const input = card.getByPlaceholder('Editor draft', { exact: true });
    const back = card.locator('[data-action="navigateBack"]');
    async function shot(name) {
      if (!process.env.WASMANY_SHOTS) return;
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, name) });
    }

    await visible('Navigation home', 'Depth: 0');
    await back.waitFor({ state: 'hidden' });
    await click('Open editor');
    await visible('Edit task', 'Label: First', 'Depth: 1');
    await input.fill('Retained draft');
    await click('Open another editor');
    await visible('Label: Second', 'First param: First', 'Depth: 2');
    assert.equal(await input.inputValue(), 'New draft');
    await click('Return result');
    await visible('Label: First', 'Last result: Saved', 'Depth: 1');
    assert.equal(await input.inputValue(), 'Retained draft');
    await shot('stack-return.png');

    await click('Block system back');
    await back.click();
    await page.waitForFunction(id => !window.__wasmanyStudio.getInstances().find(instance => instance.id === id).btnBack.disabled, id);
    await visible('Depth: 1');
    await click('Allow system back');
    await input.fill('Resumed draft');
    const hidden = await page.evaluate(async id => {
      const app = window.__wasmanyStudio.getInstances().find(instance => instance.id === id);
      const wm = window.__wasmanyWM;
      const windowID = 'app-' + id;
      wm.minimizeWindow(windowID);
      await app.visibilityUpdate;
      if (!app.backgrounded) throw new Error('app did not enter the background');
      const snap = JSON.parse(await app.callWorker('harmonyAction', { action: 'router:back', value: '' }));
      wm.restoreWindow(windowID);
      await app.visibilityUpdate;
      if (app.backgrounded) throw new Error('app did not resume');
      return snap.harmony.canGoBack;
    }, id);
    assert.equal(hidden, true);
    await visible('Label: First', 'Depth: 1');
    assert.equal(await input.inputValue(), 'Resumed draft');
    await back.click();
    await visible('Navigation home', 'Depth: 0', 'Last result: Saved');

    await click('Open editor');
    await visible('Label: First');
    assert.equal(await input.inputValue(), 'New draft');
    await click('Open another editor');
    await visible('Label: Second', 'Depth: 2');
    await click('Clear stack');
    await visible('Navigation home', 'Depth: 0');
    await back.waitFor({ state: 'hidden' });
    await shot('stack-cleared.png');
    assert.deepEqual(errors, []);
    console.log('ArkUI Navigation ABC push, duplicate drafts, pop result, system back, resume and clear passed');
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
