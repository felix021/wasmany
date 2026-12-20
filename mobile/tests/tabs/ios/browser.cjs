// Usage: WASMANY_URL=http://127.0.0.1:8080 node browser.cjs tabs.ipa
const assert = require('node:assert/strict');
const { mkdirSync } = require('node:fs');
const { join } = require('node:path');
const { chromium } = require('playwright');

async function run(file) {
  assert.ok(file, 'Pass the tabs SDK IPA');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    const help = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
    if (await help.isVisible()) await help.click();
    await page.setInputFiles('#fileInput', file);
    const card = page.locator('.device-card').last();
    const button = name => card.getByRole('button', { name, exact: true });
    const list = card.getByRole('tablist');
    const tab = name => list.getByRole('tab', { name, exact: true });
    const title = value => card.locator('.ios-navigation-title').getByText(value, { exact: true }).waitFor();
    const text = value => card.getByText(value, { exact: true }).waitFor();
    const taskDraft = card.getByPlaceholder('Task draft', { exact: true });
    const noteDraft = card.getByPlaceholder('Note draft', { exact: true });
    const shots = process.env.WASMANY_SHOTS;
    if (shots) mkdirSync(shots, { recursive: true });
    const shot = name => shots && card.screenshot({ path: join(shots, name + '.png') });
    const selected = name => list.getByRole('tab', { name, exact: true, selected: true }).waitFor();
    const edit = async (field, value) => {
      await field.fill(value);
      await page.waitForFunction(value => JSON.stringify(window.__wasmanyStudio.getInstances()[0]?.snapshot).includes(value), value);
    };

    await title('Tasks');
    await text('Tasks root');
    await selected('Tasks');
    assert.equal(await list.evaluate(el => el.offsetHeight), 49);
    assert.ok(await tab('Disabled').isDisabled());
    assert.equal(await tab('Notes').locator('.ios-tab-badge').textContent(), '2');
    await tab('Tasks').focus();
    await tab('Tasks').press('End');
    assert.ok(await tab('Locked').evaluate(el => document.activeElement === el));
    await tab('Locked').press('Enter');
    await text('Vetoed Locked');
    await selected('Tasks');

    await button('Open task').click();
    await title('Task detail');
    await text('Editor ready');
    await edit(taskDraft, 'Browser task draft');
    await tab('Notes').click();
    await selected('Notes');
    await title('Notes');
    await text('Selected Notes');
    assert.ok(!await button('Back').isVisible());
    await button('Open note').click();
    await title('Note detail');
    await edit(noteDraft, 'Browser note draft');
    await button('Present').click();
    await title('Modal');
    const dialog = card.getByRole('dialog');
    await dialog.getByText('Modal ready', { exact: true }).waitFor();
    assert.equal(await list.count(), 0);
    assert.ok(!await button('Back').isVisible());
    assert.ok(await noteDraft.evaluate(el => el.closest('[inert]') !== null));
    await shot('modal');

    await page.evaluate(async () => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const id = 'app-' + app.id;
      window.__wasmanyWM.minimizeWindow(id);
      await app.visibilityUpdate;
      window.__wasmanyWM.restoreWindow(id);
      await app.visibilityUpdate;
    });
    await dialog.getByText('Resumed', { exact: true }).waitFor();
    await button('Close modal').click();
    await title('Note detail');
    await selected('Notes');
    assert.equal(await noteDraft.inputValue(), 'Browser note draft');

    await tab('Tasks').click();
    await title('Task detail');
    await text('Selected Tasks');
    assert.equal(await taskDraft.inputValue(), 'Browser task draft');
    if (process.env.WASMANY_TAB_PERF === '1') {
      // Time the click handler through DOM replacement, excluding paint.
      const worker = page.workers().find(w => w.url().includes('worker.js'));
      const capacity = () => worker.evaluate(() => globalThis.__wasmanyGoMem.buffer.byteLength / 1048576);
      const MiB = [await capacity()];
      const times = [];
      for (let batch = 0; batch < 10; batch++) {
        times.push(...await page.evaluate(async () => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const samples = [];
          for (let n = 0; n < 500; n++) {
            const i = 1 - n % 2;
            const button = app.elScreen.querySelectorAll('.ios-tab-bar [role=tab]')[i];
            const start = performance.now();
            await button.onclick({ detail: 1 });
            samples.push(performance.now() - start);
            const expected = i ? 'Browser note draft' : 'Browser task draft';
            if (app.snapshot.ios.tabBar.selectedIndex !== i ||
                app.elScreen.querySelector('.ios-input')?.value !== expected)
              throw new Error('lost selection or draft at ' + n);
          }
          return samples;
        }));
        MiB.push(await capacity());
      }
      times.sort((a, b) => a - b);
      console.log(JSON.stringify({ MiB, count: times.length, p50: times[2500], p95: times[4750] }));
      assert.ok(MiB.at(-1) - MiB[0] <= 24, 'Tab switching grew the Wasm heap by more than 24 MiB');
    }
    await shot('restored-task');
    await button('Hide tabs').click();
    await title('Full height');
    assert.equal(await list.count(), 0);
    await button('Back').click();
    await title('Task detail');
    await selected('Tasks');
    assert.equal(await taskDraft.inputValue(), 'Browser task draft');
    await button('Back').click();
    await title('Tasks');
    assert.ok(!await button('Back').isVisible());
    await tab('Notes').click();
    await title('Note detail');
    assert.equal(await noteDraft.inputValue(), 'Browser note draft');
    await shot('restored-note');
    await button('Back').click();
    await title('Notes');
    assert.ok(!await button('Back').isVisible());
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).then(() => console.log('PASS iOS tabs, independent navigation stacks, drafts, modal, and resume'))
  .catch(error => { console.error(error); process.exitCode = 1; });
