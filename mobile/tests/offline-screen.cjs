// A boot reply and a WebView node can both precede the first usable page.
// Check an explicit screen landmark. Never log the contents of the screen.
const { chromium } = require('playwright');
const { parseArgs } = require('node:util');
const assert = require('node:assert/strict');

const { values, positionals } = parseArgs({
  options: {
    text: { type: 'string' }, selector: { type: 'string' },
    timeout: { type: 'string', default: '60000' },
    click: { type: 'string' }, screenshot: { type: 'string' },
  },
  allowPositionals: true,
});
assert.ok(positionals.length === 1 && !!values.text !== !!values.selector,
  'pass one application file and either --text or --selector');
const timeout = Number(values.timeout);
assert.ok(Number.isSafeInteger(timeout) && timeout > 0);
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
assert.ok(['localhost', '127.0.0.1', '[::1]'].includes(new URL(origin).hostname), 'use a loopback server');

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const ctx = await browser.newContext({ serviceWorkers: 'block' });
    let denied = 0;
    await ctx.route('**/*', route => {
      const u = new URL(route.request().url());
      if (u.origin === origin && !u.pathname.startsWith('/api/')) return route.continue();
      denied++;
      return route.fulfill({ status: 403, body: 'offline' });
    });
    await ctx.routeWebSocket(/.*/, ws => ws.close());
    const page = await ctx.newPage();
    let errors = 0;
    page.on('pageerror', () => errors++);
    await page.goto(origin, { waitUntil: 'networkidle' });
    const close = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await close.isVisible()) await close.click();
    await page.setInputFiles('#fileInput', positionals[0]);
    const card = page.locator('.device-card').last();
    const screen = card.locator('[data-role="screen"]');
    const start = Date.now();
    let matched = false, clicked = false;
    const visible = async root => {
      const text = values.click && !clicked ? values.click : values.text;
      const elements = text ? root.getByText(text, { exact: true }) : root.locator(values.selector);
      const candidates = elements.filter({ visible: true });
      return await candidates.count() ? candidates : null;
    };
    while (Date.now() - start < timeout) {
      const state = await page.evaluate(() => {
        const app = window.__wasmanyStudio.getInstances()[0];
        if (!app) return 'starting';
        if (app.bootError || app.snapshot?.harmony?.diagnostic ||
            app.logs.some(line => /\[go-fatal\]|guest error|invoke error at/.test(line))) return 'failed';
        return app.bootCompleted ? 'ready' : 'starting';
      });
      if (state === 'failed' || errors) break;
      if (state === 'ready') {
        let target = await visible(screen);
        const frames = screen.locator('iframe');
        for (let i = 0, n = await frames.count(); !target && i < n; i++) {
          const frame = frames.nth(i);
          if (await frame.isVisible()) target = await visible(frame.contentFrame()).catch(() => null);
        }
        if (target && values.click && !clicked) {
          await target.click({ timeout: Math.max(1, timeout - (Date.now() - start)) })
            .catch(() => { throw new Error('expected one actionable control'); });
          clicked = true;
        } else if (target) {
          matched = true;
          break;
        }
      }
      await page.waitForTimeout(100);
    }
    console.log(JSON.stringify({ matched, clicked, denied, pageErrors: errors, elapsedMs: Date.now() - start }));
    if (values.screenshot && await card.isVisible()) await card.screenshot({ path: values.screenshot });
    assert.ok(matched && !errors, 'expected application screen did not pass');
  } finally {
    await browser.close();
  }
}
run().catch(err => { console.error(err.message); process.exitCode = 1; });
