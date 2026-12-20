const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(ipa) {
  assert.ok(ipa, 'pass stack-spacing.ipa or set WASMANY_IOS_STACK_SPACING_IPA');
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
    const frame = (node, caption = false) => node.evaluate((el, parent) => {
      const { top, height, width } = (parent ? el.parentElement : el).style;
      return [top, height, width].map(value => parseFloat(value));
    }, caption);
    const check = (actual, expected, action) => {
      assert.ok(expected.every((value, index) => Math.abs(actual[index] - value) < 0.05),
        `unexpected geometry after ${action || 'launch'}: ${actual}, expected ${expected}`);
    };

    for (const [action, headline, caption, body, mode = 'Baselines', gap = '38'] of [
      [null, 0, 38, [106, 40, 270]],
      ['Toggle baselines', 0, 63, [131, 40, 270], 'Edges'],
      ['Toggle baselines', 0, 38, [106, 40, 270]],
      ['Narrow column', 0, 38, [106, 60, 86]],
      ['Caption baseline gap', 0, 38, [126.6, 60, 86]],
      ['Hide caption', 0, null, [41.9, 60, 86]],
      ['Move headline', 84.7, 0, [126.6, 60, 86]],
      ['Reset headline gap', 84.7, 0, [122.6, 60, 86], 'Baselines', 'default'],
      ['System column gap', 84.7, 0, [117.7, 60, 86], 'Baselines', 'default'],
    ]) {
      if (action) await button(action).click();
      const status = `Headline ${headline.toFixed(1)} Caption ${caption?.toFixed(1) ?? 'hidden'}` +
        ` Body ${body[0].toFixed(1)} ${body[1].toFixed(1)}`;
      await label(status).waitFor({ state: 'visible' });
      await label(`${mode} Headline gap ${gap}`).waitFor({ state: 'visible' });
      check(await frame(label('Headline')), [headline], action);
      check(await frame(label('First line Next')), body, action);
      if (caption === null) {
        await label('Caption end').waitFor({ state: 'hidden' });
      } else {
        check(await frame(label('Caption end'), true), [caption], action);
      }
    }
    assert.deepEqual(errors, []);
    console.log('UIKit stack used baseline and edge spacing through wrapping, visibility, and arrangement changes');
  } finally {
    await browser.close();
  }
}

run(process.argv[2] || process.env.WASMANY_IOS_STACK_SPACING_IPA)
  .catch(error => { console.error(error); process.exitCode = 1; });
