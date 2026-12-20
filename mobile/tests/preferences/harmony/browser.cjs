// WASMANY_URL=http://127.0.0.1:8080 node browser.cjs arkprefs.hap
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { chromium } = require('playwright');

const file = process.argv[2];
assert.ok(file, 'pass the ArkData preferences HAP');
const encoded = fs.readFileSync(file).toString('base64');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    const open = async () => {
      await page.goto(origin, { waitUntil: 'networkidle' });
      await page.waitForFunction(() => !!window.__wasmanyStudio?.launchInstalledApp);
    };
    const install = isClone => page.evaluate(async ({ encoded, isClone }) => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      const meta = await window.__wasmanyFS.installApp({
        name: isClone ? 'Ark Preferences copy' : 'Ark Preferences', originalName: 'arkprefs.hap',
        bytes, platform: 'harmony', isClone,
      });
      return meta.id;
    }, { encoded, isClone });
    const launch = async id => {
      await page.evaluate(async id => {
        const meta = (await window.__wasmanyFS.listInstalledApps()).find(app => app.id === id);
        if (!meta) throw new Error('installation missing');
        await window.__wasmanyStudio.launchInstalledApp(meta);
      }, id);
      await page.waitForFunction(id => {
        const app = window.__wasmanyStudio.getInstances().find(i => i.spec.installationId === id);
        if (app?.bootError) throw new Error(app.bootError);
        if (app?.bootCompleted && app.snapshot?.harmony?.renderMode !== 'abc') {
          throw new Error(app.snapshot?.harmony?.diagnostic || 'missing ABC view');
        }
        return app?.bootCompleted && app.snapshot?.harmony?.renderMode === 'abc';
      }, id);
    };
    const close = async id => {
      await page.evaluate(id => {
        const studio = window.__wasmanyStudio;
        const app = studio.getInstances().find(i => i.spec.installationId === id);
        if (!app) throw new Error('no open installation to close');
        studio.removeInstance(app.id);
      }, id);
      await page.waitForFunction(id => !window.__wasmanyStudio.getInstances().some(i => i.spec.installationId === id), id);
    };
    const click = label => page.getByRole('button', { name: label, exact: true }).click();
    const edit = value => page.locator('.harmony-text-input').fill(value);
    const visible = labels => Promise.all(labels.map(label => page.getByText(label, { exact: true }).waitFor()));
    const saved = id => page.evaluate(async id => {
      const raw = await window.__wasmanyFS.readPreferences(id);
      return raw ? JSON.parse(raw) : null;
    }, id);

    await open();
    const id = await install(false);
    await launch(id);
    await visible(['Primary: Empty', 'Secondary: Empty']);
    await edit('Unflushed');
    await click('Stage');
    await visible(['Primary: Unflushed', 'Staged: Unflushed']);
    assert.equal(await saved(id), null);
    await close(id);
    await launch(id);
    await visible(['Primary: Empty', 'Secondary: Empty']);

    await edit('Saved value');
    await click('Stage');
    await visible(['Staged: Saved value']);
    await click('Flush');
    await visible(['Flushed']);
    await close(id);
    assert.deepEqual(await saved(id), { 'preferences:profile': { name: '"Saved value"' } });
    await open();
    await launch(id);
    await visible(['Primary: Saved value', 'Secondary: Empty']);
    await edit('Other value');
    await click('Save secondary');
    await visible(['Primary: Saved value', 'Secondary: Other value']);
    await click('Invalid key');
    await visible(['Error 401']);
    await close(id);

    const clone = await install(true);
    assert.notEqual(clone, id);
    await launch(clone);
    await visible(['Primary: Empty', 'Secondary: Empty']);
    assert.equal(await saved(clone), null);
    await close(clone);
    await launch(id);
    await visible(['Primary: Saved value', 'Secondary: Other value']);
    await click('Delete');
    await visible(['Primary: Empty', 'Secondary: Other value']);
    await click('Clear');
    await visible(['Primary: Empty', 'Secondary: Empty']);
    await close(id);
    assert.deepEqual(await saved(id), { 'preferences:profile': {}, 'preferences:secondary': {} });
    await launch(id);
    await visible(['Primary: Empty', 'Secondary: Empty']);
    console.log('ArkData Preferences close, reload, clone, deletion and clear passed');
  } finally {
    await browser.close();
  }
}
run().catch(err => { console.error(err); process.exitCode = 1; });
