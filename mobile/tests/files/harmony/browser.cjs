// WASMANY_URL=http://127.0.0.1:8080 node browser.cjs arkfiles.hap
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { chromium } = require('playwright');

const file = process.argv[2];
assert.ok(file, 'pass the ArkTS file API HAP');
const encoded = fs.readFileSync(file).toString('base64');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
const guestRoot = '/data/storage/el2/base';
const sampleDir = '/files/io-demo/nested';
const expected = [0, 255, 128, 65];

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    async function open() {
      await page.goto(origin, { waitUntil: 'networkidle' });
      await page.waitForFunction(() => !!window.__wasmanyStudio?.launchInstalledApp);
    }
    const install = isClone => page.evaluate(async ({ encoded, isClone }) => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      return window.__wasmanyFS.installApp({
        name: isClone ? 'Ark Files copy' : 'Ark Files', originalName: 'arkfiles.hap', bytes, platform: 'harmony', isClone,
      });
    }, { encoded, isClone });
    async function launch(id) {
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
    }
    async function close(id) {
      await page.evaluate(id => {
        const studio = window.__wasmanyStudio;
        const app = studio.getInstances().find(i => i.spec.installationId === id);
        if (!app) throw new Error('installation is not open');
        studio.removeInstance(app.id);
      }, id);
      await page.waitForFunction(id => !window.__wasmanyStudio.getInstances().some(i => i.spec.installationId === id), id);
    }
    const click = name => page.getByRole('button', { name, exact: true }).click();
    const visible = (...labels) => Promise.all(labels.map(label => page.getByText(label, { exact: true }).waitFor()));
    const persisted = (meta, name) => page.evaluate(async path => {
      const bytes = await window.__wasmanyFS.osReadFile(path);
      return bytes == null ? null : [...bytes];
    }, meta.appDir + '/data/sandbox' + sampleDir + '/' + name);
    const list = (id, dir) => page.evaluate(async ({ id, dir }) => {
      const app = window.__wasmanyStudio.getInstances().find(i => i.spec.installationId === id);
      return app.callWorker('listVfs', { dir });
    }, { id, dir });

    await open();
    const app = await install(false);
    await launch(app.id);
    await visible('Missing', 'Files: 0');
    await click('Save binary');
    await visible('Bytes: 0,255,128,65', 'Files: 2');
    await click('Probe closed');
    await visible('File error: 13900008');
    await click('Probe missing');
    await visible('File error: 13900002');
    const entries = await list(app.id, guestRoot + sampleDir);
    assert.deepEqual(entries, [
      { name: 'bytes.bin', path: guestRoot + sampleDir + '/bytes.bin', isDir: false, size: 4 },
      { name: 'empty', path: guestRoot + sampleDir + '/empty', isDir: false, size: 0 },
    ]);
    await close(app.id);
    await launch(app.id);
    await visible('Bytes: 0,255,128,65', 'Files: 2');
    assert.deepEqual(await persisted(app, 'bytes.bin'), expected);
    assert.deepEqual(await persisted(app, 'empty'), []);
    await open();
    await launch(app.id);
    await visible('Bytes: 0,255,128,65', 'Files: 2');
    await close(app.id);
    const clone = await install(true);
    assert.notEqual(clone.id, app.id);
    await launch(clone.id);
    await visible('Missing', 'Files: 0');
    await close(clone.id);
    await launch(app.id);
    await click('Delete files');
    await visible('Missing', 'Files: 0');
    await close(app.id);
    await launch(app.id);
    await visible('Missing', 'Files: 0');
    assert.equal(await persisted(app, 'bytes.bin'), null);
    assert.equal(await persisted(app, 'empty'), null);
    console.log('Ark file API binary/empty files, close, reload, isolation and deletion passed');
  } finally {
    await browser.close();
  }
}
run().catch(err => { console.error(err); process.exitCode = 1; });
