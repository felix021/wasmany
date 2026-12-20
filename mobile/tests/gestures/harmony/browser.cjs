const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const hap = process.argv[2];
assert.ok(hap, 'pass the ArkUI gesture HAP');
const encoded = fs.readFileSync(hap).toString('base64');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ viewport: { width: 1280, height: 1000 }, serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.addInitScript(() => {
      document.addEventListener('pointerdown', e => { window.__arkPointerId = e.pointerId; }, true);
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    await page.waitForFunction(() => !!window.__wasmanyStudio?.addInstance);
    await page.evaluate(encoded => {
      const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0));
      window.__wasmanyStudio.addInstance({ name: 'Ark Gestures', originalName: 'arkgestures.hap', bytes, platform: 'harmony' });
    }, encoded);
    await page.waitForFunction(() => {
      const app = window.__wasmanyStudio.getInstances().find(i => i.spec.name === 'Ark Gestures');
      if (app?.bootError) throw new Error(app.bootError);
      if (app?.bootCompleted && app.snapshot?.harmony?.renderMode !== 'abc') {
        throw new Error(app.snapshot?.harmony?.diagnostic || 'missing ABC view');
      }
      return app?.bootCompleted && app.snapshot?.harmony?.renderMode === 'abc';
    });
    const label = text => page.getByText(text, { exact: true });
    const visible = text => label(text).waitFor();
    const cancel = () => page.evaluate(() => {
      document.dispatchEvent(new PointerEvent('pointercancel', {
        pointerId: window.__arkPointerId, pointerType: 'mouse', bubbles: true,
      }));
    });
    async function start(text) {
      const node = label(text);
      await node.scrollIntoViewIfNeeded();
      const box = await node.boundingBox();
      const x = box.x + 15, y = box.y + box.height / 2;
      await page.mouse.move(x, y);
      await page.mouse.down();
      return { x, y };
    }
    const readCounter = prefix => page.getByText(new RegExp('^' + prefix + ':')).textContent()
      .then(text => Number(text.slice(text.indexOf(':') + 1)));

    const tap = label('Double tap here');
    await tap.click();
    await page.waitForTimeout(330);
    assert.equal(await readCounter('Taps'), 0);
    await tap.dblclick();
    await visible('Taps: 1');
    await visible('Tap fingers: 1');
    await visible('Mouse tap: true');
    assert.ok(await readCounter('Tap X') > 0);

    await start('Hold here');
    await visible('Holds: 1');
    await page.waitForFunction(() => [...document.querySelectorAll('.harmony-arkui-view span, .harmony-arkui-view div')]
      .some(el => el.childElementCount === 0 && /^Repeats: [1-9]\d*$/.test(el.textContent)));
    await page.mouse.up();
    await visible('Hold ends: 1');
    await start('Hold here');
    await visible('Holds: 2');
    await cancel();
    await page.mouse.up();
    await visible('Hold cancels: 1');
    assert.equal(await readCounter('Hold ends'), 1);
    const repeats = await readCounter('Repeats');
    await page.waitForTimeout(210);
    assert.equal(await readCounter('Repeats'), repeats);

    let p = await start('Pan here');
    await page.mouse.move(p.x + 2, p.y);
    await page.mouse.up();
    p = await start('Pan here');
    await page.mouse.move(p.x, p.y + 32);
    await page.mouse.up();
    assert.equal(await readCounter('Pan starts'), 0);
    p = await start('Pan here');
    await page.mouse.move(p.x + 65, p.y, { steps: 7 });
    await page.mouse.up();
    await visible('Pan starts: 1');
    await visible('Pan ends: 1');
    assert.ok(await readCounter('Pan updates') > 0);
    assert.ok(await readCounter('Pan X') > 10);

    p = await start('Pan here');
    await page.mouse.move(p.x + 36, p.y, { steps: 4 });
    await visible('Pan starts: 2');
    await cancel();
    await page.mouse.up();
    await visible('Pan cancels: 1');
    assert.equal(await readCounter('Pan ends'), 1);

    const visibility = hidden => page.evaluate(async hidden => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const wm = window.__wasmanyWM;
      if (hidden) wm.minimizeWindow('app-' + app.id);
      else wm.restoreWindow('app-' + app.id);
      await app.visibilityUpdate;
    }, hidden);
    await start('Hold here');
    await visible('Holds: 3');
    await visibility(true);
    const atHide = await readCounter('Repeats');
    await page.waitForTimeout(410);
    await visibility(false);
    await page.mouse.up();
    assert.equal(await readCounter('Hold cancels'), 2, 'long press was not cancelled on hide');
    assert.equal(await readCounter('Repeats'), atHide, 'long press repeated in the background');
    assert.equal(await readCounter('Hold ends'), 1, 'old release reached resumed page');
    p = await start('Pan here');
    await page.mouse.move(p.x + 35, p.y);
    await visible('Pan starts: 3');
    await visibility(true);
    await visibility(false);
    await page.mouse.up();
    assert.equal(await readCounter('Pan cancels'), 2, 'drag was not cancelled on hide');
    assert.equal(await readCounter('Pan ends'), 1);
    if (process.env.WASMANY_SHOTS) {
      fs.mkdirSync(process.env.WASMANY_SHOTS, { recursive: true });
      await page.screenshot({ path: path.join(process.env.WASMANY_SHOTS, 'arkgestures.png') });
    }
    console.log('ArkUI ABC double tap, repeating long press, horizontal pan, event fields and cancellation passed');
  } finally {
    await browser.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
