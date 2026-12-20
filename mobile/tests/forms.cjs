// Run against a local WasmAny server with Playwright and Python 3 installed.
const { chromium } = require('playwright');
const { execFileSync } = require('node:child_process');
const assert = require('node:assert/strict');

const hap = execFileSync('python3', ['-c', `
import sys, zipfile
with zipfile.ZipFile(sys.stdout.buffer, 'w') as z:
    z.writestr('module.json', '{"app":{"bundleName":"org.example.forms","label":"Forms"},"module":{"pages":"$profile:routes"}}')
    z.writestr('resources/base/profile/routes.json', '{"src":["pages/Main","pages/Detail"]}')
    z.writestr('ets/pages/Main.ets', """@State first: string = 'one';
@State second: string = 'two';
@State count: number = 0;
Text(this.count)
TextInput({ placeholder: 'First', text: this.first })
TextInput({ placeholder: 'Second', text: this.second })
Button('Submit').onClick(() => { this.count++; })""")
    z.writestr('ets/pages/Detail.ets', """@State first: string = 'detail';
Text(this.first)""")
`]);

async function run() {
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage();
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
    await page.evaluate(() => {
      const marks = window.formTimings = {};
      document.addEventListener('input', e => {
        if (e.target.id !== 'fileInput') return;
        marks.open = performance.now();
      }, { capture: true, once: true });
      document.addEventListener('click', e => {
        if (e.target.matches('.harmony-action-btn')) marks.submit ??= performance.now();
      }, true);
      const observer = new MutationObserver(() => {
        if (!document.querySelector('.harmony-text-input')) return;
        marks.ready ??= performance.now();
        if (marks.submit && window.__wasmanyStudio.getInstances()[0].snapshot.harmony.state.count === '1') {
          marks.updated = performance.now();
          observer.disconnect();
        }
      });
      observer.observe(document.body, { childList: true, subtree: true });
    });
    await page.setInputFiles('#fileInput', { name: 'forms.hap', mimeType: 'application/zip', buffer: hap });
    const inputs = page.locator('.harmony-text-input');
    await inputs.first().fill('edited');
    await inputs.last().fill('');
    // Include an idle refresh interval to catch unwanted snapshot resets.
    await page.waitForTimeout(2100);
    await page.locator('.harmony-action-btn').click();
    await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0].snapshot.harmony.state.count === '1');
    const snapshot = () => page.evaluate(() => window.__wasmanyStudio.getInstances()[0].snapshot.harmony);
    const main = await snapshot();
    assert.equal(main.renderMode, 'ets');
    assert.deepEqual(main.state, { first: 'edited', second: '', count: '1' });
    await page.locator('.harmony-tab-btn', { hasText: 'Detail' }).click();
    await inputs.first().waitFor({ state: 'detached' });
    assert.equal((await snapshot()).state.first, 'detail');
    await page.locator('.harmony-tab-btn', { hasText: 'Main' }).click();
    await inputs.first().waitFor();
    assert.deepEqual((await snapshot()).state, main.state);
    if (process.argv[2]) {
      await page.setInputFiles('#fileInput', process.argv[2]);
      const counter = n => page.getByText('Panda Bytecode Count: ' + n, { exact: true });
      const { x, y } = await counter(10).boundingBox();
      await page.mouse.move(x + 15, y + 10);
      await page.mouse.down();
      await page.mouse.move(x + 45, y + 10);
      await counter(30).waitFor();
      await page.mouse.move(x + 110, y + 10, { steps: 12 });
      await page.mouse.up();
      await counter(95).waitFor();
      // Movement past the parent's pan threshold can still be within
      // the child's tap tolerance. Only the recognized pan should fire.
      await page.mouse.move(x + 15, y + 10);
      await page.mouse.down();
      await page.mouse.move(x + 22, y + 10);
      await counter(7).waitFor();
      await page.mouse.up();
      await page.waitForTimeout(150);
      assert.equal(await counter(7).count(), 1);
      await counter(7).click();
      await counter(0).waitFor();
    }
    if (process.argv[3]) {
      const start = performance.now();
      await page.setInputFiles('#fileInput', process.argv[3]);
      const card = page.locator('.device-card').last().locator('.harmony-card');
      const rows = card.locator(':scope > div');
      await card.getByText('1499', { exact: true }).waitFor();
      assert.equal(await rows.count(), 500);
      assert.equal(await rows.first().textContent(), '1000');
      await rows.last().scrollIntoViewIfNeeded();
      assert.ok(await rows.last().evaluate(el => {
        const box = el.getBoundingClientRect();
        return document.elementFromPoint(box.x + 8, box.y + box.height / 2) === el;
      }));
      console.log({ listOpenAndScrollMs: performance.now() - start });
    }
    for (const [file, first] of [[process.argv[4], 41], [process.argv[5], 71]]) {
      if (!file) continue;
      await page.setInputFiles('#fileInput', file);
      const app = page.locator('.device-card').last();
      for (const value of [first, first + 1, first + 2]) {
        await app.getByText('Panda Bytecode Count: ' + value, { exact: true }).waitFor();
        if (value < first + 2) await app.getByText('+1 via Panda ABC', { exact: true }).click();
      }
    }
    if (process.argv[6]) {
      await page.setInputFiles('#fileInput', process.argv[6]);
      const editor = page.locator('.harmony-ime');
      await editor.click();
      const event = text => page.getByText('Input event: ' + text, { exact: true }).waitFor();
      await page.keyboard.insertText('中文👋');
      await event('中文👋');
      await page.keyboard.press('Backspace');
      await event('1');
      const session = await page.context().newCDPSession(page);
      await session.send('Input.imeSetComposition', { text: 'ni', selectionStart: 2, selectionEnd: 2 });
      assert.equal(await editor.inputValue(), 'ni');
      await event('1');
      await session.send('Input.insertText', { text: '你' });
      await event('你');
      await page.keyboard.press('Delete');
      await event('1');
      await page.keyboard.type('abcd');
      await event('d');
      assert.ok(await editor.evaluate(el => el === document.activeElement && !el.value));
      console.log('Harmony input composition, deletion and continuous editing passed');
    }
    if (process.argv[7]) {
      await page.setInputFiles('#fileInput', process.argv[7]);
      const app = page.locator('.device-card').last();
      for (const value of [41, 43, 45]) {
        await app.getByText('Native count: ' + value, { exact: true }).waitFor();
        if (value < 45) await app.getByText('Add two', { exact: true }).click();
      }
      console.log('Harmony ARM64 N-API counter passed');
    }
    if (process.argv[8]) {
      await page.setInputFiles('#fileInput', process.argv[8]);
      const app = page.locator('.device-card').last();
      const image = app.locator('.harmony-arkui-view img[src^="data:image/png;"]');
      await image.waitFor();
      assert.equal(await page.evaluate(() =>
        window.__wasmanyStudio.getInstances().at(-1).snapshot.harmony.renderMode), 'abc');
      const pixels = await image.evaluate(async img => {
        await img.decode();
        const canvas = document.createElement('canvas');
        canvas.width = img.naturalWidth;
        canvas.height = img.naturalHeight;
        const ctx = canvas.getContext('2d');
        ctx.drawImage(img, 0, 0);
        return [[canvas.width, canvas.height], ...[[8,28], [30,24], [13,13], [60,46], [95,54]]
          .map(([x,y]) => Array.from(ctx.getImageData(x, y, 1, 1).data))];
      });
      // Background, solid fill, antialiased edge, alpha blend, clipped right edge.
      assert.deepEqual(pixels, [[96,72], [22,51,85,255], [240,128,32,255],
        [131,90,58,255], [136,176,96,255], [27,138,123,255]]);
      if (process.env.WASMANY_SHOTS) {
        await app.screenshot({ path: require('node:path').join(process.env.WASMANY_SHOTS, 'drawing.png') });
      }
      console.log('Harmony ARM64 drawing pixels passed');
    }
    assert.deepEqual(errors, []);
    const { open, ready, submit, updated } = await page.evaluate(() => window.formTimings);
    assert.ok(ready >= open && updated >= submit);
    console.log(JSON.stringify({ openToDOMms: ready - open, submitToDOMms: updated - submit }));
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
