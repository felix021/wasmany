const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(ipa) {
  assert.ok(ipa, 'pass baseline.ipa or set WASMANY_IOS_LAYOUT_BASELINE_IPA');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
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
    await page.setInputFiles('#fileInput', ipa);

    const screen = page.locator('.device-card [data-role="screen"]').last();
    const label = text => screen.getByText(text, { exact: true });
    const button = name => screen.getByRole('button', { name, exact: true });
    const top = node => node.evaluate(el => parseFloat(el.style.top));
    const mark = x => screen.evaluate((el, wantedX) => {
      const line = [...el.querySelectorAll('.ios-node')].find(node =>
        parseFloat(node.style.left) === wantedX && parseFloat(node.style.height) === 2);
      return line ? parseFloat(line.style.top) : null;
    }, x);

    for (const [action, fieldY, buttonY, firstY, lastY] of [
      [null, 78, 69, 205.6, 205.6],
      ['Change text', 78, 69, 195.6, 215.6],
      ['Resize text', 88, 79, 193.4, 223.4],
      ['Narrow label', 88, 79, 178.4, 238.4],
    ]) {
      if (action) await button(action).click();
      await label(`Field ${fieldY.toFixed(1)} Button ${buttonY.toFixed(1)}`).waitFor({ state: 'visible' });
      await label(`First ${firstY.toFixed(1)} Last ${lastY.toFixed(1)}`).waitFor({ state: 'visible' });
      const actual = [await top(screen.getByRole('textbox')), await top(button('Done')), await mark(188), await mark(222)];
      const expected = [fieldY, buttonY, firstY, lastY];
      // A zero-height inline block sits on the actual CSS line baseline.
      // Read in guest coordinates to account for the scaled phone preview.
      const rendered = await screen.evaluate(root => {
        const text = [...root.querySelectorAll('.ios-node')].find(el =>
          parseFloat(el.style.top) === 150 && parseFloat(el.style.height) === 100);
        const start = document.createElement('span');
        start.style.cssText = 'display:inline-block;width:0;height:0;vertical-align:baseline';
        const end = start.cloneNode();
        text.prepend(start);
        text.append(end);
        const bounds = text.getBoundingClientRect();
        const y = el => 150 + (el.getBoundingClientRect().top - bounds.top) * 100 / bounds.height;
        const positions = [y(start), y(end)];
        start.remove();
        end.remove();
        return positions;
      });
      assert.ok(Math.abs(rendered[0] - firstY) < 1.5 && Math.abs(rendered[1] - lastY) < 1.5,
        `rendered baselines after ${action || 'launch'}: ${rendered} (want ${firstY}, ${lastY})`);
      for (const [i, y] of actual.entries()) {
        assert.ok(Number.isFinite(y) && Math.abs(y - expected[i]) < 0.05,
          `unexpected baseline geometry after ${action || 'launch'}: ${actual} (want ${expected})`);
      }
    }
    assert.deepEqual(errors, []);
    console.log('UIKit first and last baselines stayed aligned after text, font, and width changes');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_IOS_LAYOUT_BASELINE_IPA)
  .catch(error => { console.error(error); process.exitCode = 1; });
