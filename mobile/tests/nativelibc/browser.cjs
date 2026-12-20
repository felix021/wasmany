// Run against a local WasmAny server with native-libc.hap produced by build.sh.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(hap) {
  assert.ok(hap, 'pass native-libc.hap');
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
    await page.setInputFiles('#fileInput', hap);
    const card = page.locator('.device-card').last();
    const passed = card.getByText('Libc memory and strings passed', { exact: true });
    await passed.waitFor();
    await card.getByRole('button', { name: 'Free constructor storage' }).click();
    await passed.waitFor();
    await card.getByRole('button', { name: 'Check capacity error' }).click();
    await page.waitForFunction(() => {
      const harmony = window.__wasmanyStudio.getInstances().at(-1)?.snapshot?.harmony;
      return harmony?.diagnostic?.includes('__memcpy_chk');
    });
    console.log('OpenHarmony SDK libc ran through ArkUI, and an out-of-bounds Fortify copy produced a diagnostic');
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).catch(error => { console.error(error); process.exitCode = 1; });
