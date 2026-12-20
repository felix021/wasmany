// Pass the arklists HAP, or the arklife HAP followed by --lifecycle.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run(file) {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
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
    await page.setInputFiles('#fileInput', file);
    const card = page.locator('.device-card').last();
    const list = card.locator('.harmony-list');
    const button = text => card.getByText(text, { exact: true });
    if (process.argv.includes('--lifecycle')) {
      page.setDefaultTimeout(6000);
      await button('Index show 1').waitFor();
      await button('Child Alpha - 0').waitFor();
      await button('Bump child').click();
      await button('Child Alpha - 1').waitFor();
      await button('Rename').click();
      await button('Child Beta - 1').waitFor();
      await button('Row A - 0').click();
      await button('Row A - 1').waitFor();
      await button('Swap rows').click();
      await page.waitForFunction(() => {
        const root = window.__wasmanyStudio.getInstances()[0].elScreen;
        const rows = Array.from(root.querySelectorAll('button'), b => b.textContent).filter(t => t.startsWith('Row '));
        return rows.join(',') === 'Row B - 0,Row A - 1';
      });
      // Restore the window while the tab remains hidden. Only returning to
      // the visible tab should trigger onPageShow.
      await page.evaluate(async () => {
        const app = window.__wasmanyStudio.getInstances()[0];
        const id = 'app-' + app.id;
        const wm = window.__wasmanyWM;
        const visibility = hidden => {
          Object.defineProperty(document, 'hidden', { configurable: true, value: hidden });
          document.dispatchEvent(new Event('visibilitychange'));
        };
        try {
          wm.minimizeWindow(id);
          visibility(true);
          wm.restoreWindow(id);
          await app.visibilityUpdate;
          if (!app.backgrounded) throw new Error('unexpected resume in hidden tab');
          visibility(false);
          await app.visibilityUpdate;
        } finally {
          delete document.hidden;
        }
      });
      await button('Index show 2').waitFor();
      await button('Child Beta - 1').waitFor();
      await button('Open details').click();
      await button('Details').waitFor();
      await button('Back').click();
      await button('Index show 3').waitFor();
      await button('Child Beta - 1').waitFor();
      await button('Row A - 1').waitFor();
      await button('Toggle child').click();
      await button('Child Beta - 1').waitFor({ state: 'detached' });
      await button('Toggle child').click();
      await button('Child Beta - 0').waitFor();
      assert.deepEqual(errors, []);
      if (process.env.WASMANY_SHOTS) await card.screenshot({
        path: require('node:path').join(process.env.WASMANY_SHOTS, 'arklife.png'),
      });
      console.log('ArkUI update, keyed reorder, suspend, routing and remount passed');
      return;
    }
    const rows = list.locator(':scope > div > *');
    await list.waitFor();
    const checkOrder = async (first, second) => {
      await rows.first().getByText(first, { exact: true }).waitFor({ timeout: 5000 });
      assert.equal((await rows.nth(1).textContent()).trim(), second);
    };
    await checkOrder('Row 0', 'Row 1');
    await button('Swap first two').click();
    await checkOrder('Row 1', 'Row 0');
    const mounted = await list.elementHandle();
    assert.equal(await list.evaluate(el => el.scrollHeight), 20000 * 48);
    const firstRow = await rows.first().elementHandle();
    await list.evaluate(el => { el.scrollTop = 4 * 48; });
    await page.waitForFunction(() => {
      const root = window.__wasmanyStudio.getInstances()[0].snapshot.harmony.root;
      const scrolled = n => (n.type === 'List' && n.scrollIndex === 4) || n.children?.some(scrolled);
      return scrolled(root);
    });
    assert.equal(await firstRow.evaluate(el => el.isConnected), true, 'small scroll replaced unchanged rows');
    for (const index of [16000, 19999, 0]) {
      const position = await list.evaluate((el, i) => {
        el.scrollTop = i * 48 + (i ? 5 : 0);
        return el.scrollTop;
      }, index);
      const label = 'Row ' + (index || 1);
      await list.getByText(label, { exact: true }).waitFor({ timeout: 5000 });
      assert.ok(await rows.count() <= 28);
      assert.equal(await mounted.evaluate(el => el.isConnected && el.scrollTop), position);
      const visible = await list.getByText(label, { exact: true }).evaluate(el => {
        const area = el.closest('.harmony-list').getBoundingClientRect();
        const rect = el.getBoundingClientRect();
        return rect.bottom > area.top && rect.top < area.bottom;
      });
      assert.ok(visible, label + ' lies outside the scrolled viewport');
    }
    await button('Toggle list').click();
    await list.waitFor({ state: 'detached' });
    await button('Toggle list').click();
    await checkOrder('Row 1', 'Row 0');
    await button('Swap first two').click();
    await checkOrder('Row 0', 'Row 1');
    assert.deepEqual(errors, []);
    console.log('LazyForEach passed with 20000 items, swaps, scroll, hide and resubscribe');
  } finally {
    await browser.close();
  }
}
run(process.argv[2]).catch(err => { console.error(err); process.exitCode = 1; });
