const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(apk) {
  assert.ok(apk, 'pass NestedRecycler-debug.apk');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.abort();
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', apk);
    const card = page.locator('.device-card').last();
    await card.getByText('Nested lists ready', { exact: true }).waitFor();

    const initial = await page.evaluate(() => {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const outer = app.snapshot.android.root.children[2];
      return { outer: outer.id, horizontal: outer.children[0].children[1].id, vertical: outer.children[0].children[2].id };
    });
    async function wheel(id, dx, dy) {
      await card.locator('[data-scroll-view="' + id + '"]').evaluate((el, { dx, dy }) => {
        const rect = el.getBoundingClientRect();
        const [width, height] = el.dataset.viewport.split(',').map(Number);
        el.dispatchEvent(new WheelEvent('wheel', {
          deltaX: dx * rect.width / width, deltaY: dy * rect.height / height,
          bubbles: true, cancelable: true,
        }));
      }, { dx, dy });
      await page.waitForFunction(id => {
        const motion = window.__wasmanyStudio.getInstances().at(-1).androidMotion;
        return motion?.id === id && !motion.busy;
      }, id);
    }

    function snapshotState(ids) {
      const app = window.__wasmanyStudio.getInstances().at(-1);
      const outer = app.snapshot.android.root.children.find(node => node.id === ids.outer);
      const content = outer.children[0];
      const horizontal = content.children.find(node => node.id === ids.horizontal);
      const vertical = content.children.find(node => node.id === ids.vertical);
      const last = vertical?.children.at(-1);
      return { pageY: -content.frame[1] || 0, card: horizontal?.children[0]?.text,
        last: last?.text, bottom: last ? last.frame[1] + last.frame[3] : 0 };
    }
    const read = () => page.evaluate(snapshotState, initial);
    await wheel(initial.horizontal, 0, 45);
    assert.equal((await read()).pageY, 45);
    assert.equal((await read()).card, 'Card 0');
    await wheel(initial.horizontal, 146, 35);
    assert.equal((await read()).pageY, 80);
    assert.equal((await read()).card, 'Card 2');

    await card.getByText('Last entry', { exact: true }).click();
    await card.getByText('Entry 999', { exact: true }).waitFor();
    assert.equal((await read()).bottom, 220);
    await wheel(initial.vertical, 0, -37);
    assert.equal((await read()).pageY, 80);
    await wheel(initial.vertical, 0, 92);
    assert.equal((await read()).pageY, 135);
    assert.equal((await read()).last, 'Entry 999');
    assert.equal((await read()).bottom, 220);
    console.log('Nested RecyclerView routes both wheel axes and sends exactly 55 remaining pixels to ScrollView');
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).catch(error => { console.error(error); process.exitCode = 1; });
