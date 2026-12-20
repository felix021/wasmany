// Pass a test APK or IPA and the matching option, e.g. --nested, --selfsizing or --suspend.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

// Measure Worker RPC plus JSON delivery separately from DOM rendering.
async function measureScroll(page, card, ios) {
  await card.getByText(ios ? 'Item 0 / 0' : 'Row 0', { exact: true }).waitFor();
  const result = await page.evaluate(async ios => {
    const app = window.__wasmanyStudio.getInstances()[0];
    clearInterval(app.timerHandle);
    const id = ios ? app.snapshot.ios.root.children[1].ptr
      : Number(document.querySelector('[data-scroll-view]').dataset.scrollView);
    const times = [], sizes = [];
    const encoder = new TextEncoder();
    for (let i = 0; i < 55; i++) {
      const atStart = i % 2 === 1;
      const start = performance.now();
      const json = ios ? await app.callWorker('scrollTable', { id, y: atStart ? 0 : 210855 })
        : await app.callWorker('scrollViewBy', { id, dx: 0, dy: atStart ? -750 : 750 });
      const elapsed = performance.now() - start;
      if (json.includes(ios ? '"Item 0 / 0"' : '"Row 0"') !== atStart ||
          !json.includes(ios ? '"Item ' : '"Row ')) throw new Error('incorrect scroll at iteration ' + i);
      if (i >= 5) {
        times.push(elapsed);
        sizes.push(encoder.encode(json).length);
      }
    }
    times.sort((a, b) => a - b);
    return { platform: ios ? 'ios' : 'android', samples: times.length,
      medianMs: (times[24] + times[25]) / 2, p95Ms: times[47],
      minBytes: Math.min(...sizes), maxBytes: Math.max(...sizes) };
  }, ios);
  console.log(result);
}

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    for (const file of process.argv.slice(2).filter(arg => !arg.startsWith('--'))) {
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
      if (process.argv.includes('--variable')) {
        await page.evaluate(() => {
          const observer = new MutationObserver(() => {
            const list = document.querySelector('.ios-table');
            if (!list) return;
            window.firstTable = list;
            observer.disconnect();
          });
          observer.observe(document.body, { childList: true, subtree: true });
        });
      }
      await page.setInputFiles('#fileInput', file);
      const card = page.locator('.device-card').last();
      if (process.argv.includes('--scroll-perf')) {
        await measureScroll(page, card, file.endsWith('.ipa'));
      } else if (process.argv.includes('--suspend')) {
        await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0]?.bootCompleted);
        await page.evaluate(async () => {
          const app = window.__wasmanyStudio.getInstances()[0];
          window.__wasmanyWM.minimizeWindow('app-' + app.id);
          await app.visibilityUpdate;
        });
        await page.waitForTimeout(950);
        const held = await page.evaluate(async () => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const snapshot = await app.callWorker('getUI');
          window.__wasmanyWM.restoreWindow('app-' + app.id);
          await app.visibilityUpdate;
          return snapshot;
        });
        assert.match(held, /Timer waiting/);
        assert.match(held, /Queue waiting/);
        await card.getByText('Timer fired', { exact: true }).waitFor();
        await card.getByText('Queue fired', { exact: true }).waitFor();
      } else if (file.endsWith('.ipa') && process.argv.includes('--timers')) {
        await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0]?.bootCompleted);
        // Verify pushes from the run loop independently of the host's 2 s poll.
        await page.evaluate(() => clearInterval(window.__wasmanyStudio.getInstances()[0].timerHandle));
        await card.getByText('Timer waiting', { exact: true }).waitFor();
        await card.getByText('Queue waiting', { exact: true }).waitFor();
        await card.getByText('Timer fired', { exact: true }).waitFor();
        await card.getByText('Queue fired', { exact: true }).waitFor();
      } else if (file.endsWith('.ipa') && process.argv.includes('--automatic')) {
        const list = card.locator('.ios-table');
        const item = (section, row) => list.getByText('Section ' + section + ' row ' + row +
          (row % 2 ? ' Second line Third line' : ''), { exact: true });
        await card.getByText('Requested 7', { exact: true }).waitFor();
        await item(0, 1).waitFor();
        assert.equal(await list.evaluate(el => el.scrollHeight), 500022);
        assert.deepEqual(await list.locator(':scope > .ios-node').evaluateAll(rows =>
          rows.map(row => row.offsetHeight)), [36, 76, 36, 76, 36, 76, 36]);
        assert.ok(await item(0, 1).evaluate(el => el.scrollHeight === el.clientHeight && el.clientHeight === 60));
        await list.evaluate(el => { el.scrollTop = 250022; });
        await item(1, 1).waitFor();
        assert.equal(await list.evaluate(el => el.scrollTop), 250034);
        await item(1, 1).click();
        await card.getByText('Selected 1 / 1', { exact: true }).waitFor();
        await list.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await item(1, 4999).waitFor();
        assert.equal(await list.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight), 0);
        await item(1, 4999).click();
        await card.getByText('Selected 1 / 4999', { exact: true }).waitFor();
        await list.evaluate(el => { el.scrollTop = 0; });
        await item(0, 0).click();
        await card.getByText('Selected 0 / 0', { exact: true }).waitFor();
      } else if (file.endsWith('.ipa') && process.argv.includes('--variable')) {
        const list = card.locator('.ios-table');
        const row = text => list.getByText(text, { exact: true });
        await row('Section 0 row 0').waitFor();
        await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0]?.bootCompleted);
        const original = await list.elementHandle();
        assert.equal(await original.evaluate(el => el === window.firstTable), true);
        assert.equal(await list.evaluate(el => el.scrollHeight), 440032);
        const idleUpdates = await page.evaluate(async () => {
          const { worker } = window.__wasmanyStudio.getInstances()[0];
          let updates = 0;
          const count = event => { if (event.data.type === 'ui') updates++; };
          worker.addEventListener('message', count);
          await new Promise(resolve => setTimeout(resolve, 600));
          worker.removeEventListener('message', count);
          return updates;
        });
        console.log({ idleUpdates });
        assert.equal(idleUpdates, 0);
        // Force a timer push to arrive before the matching scroll response.
        await page.evaluate(() => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const call = app.callWorker;
          app.callWorker = async function (cmd, ...args) {
            const result = await call.call(this, cmd, ...args);
            if (cmd === 'scrollTable') {
              app.callWorker = call;
              this.worker.onmessage({ data: { type: 'ui', snapshot: result } });
              window.pushedScroll = true;
            }
            return result;
          };
        });
        await list.evaluate(el => { el.scrollTop = 220032; });
        await row('Section 1 row 0').waitFor();
        await page.waitForFunction(() => window.pushedScroll);
        assert.equal(await original.evaluate(el => el.isConnected), true);
        assert.deepEqual(await list.evaluate(el => [el.scrollTop, el.scrollHeight]), [220040, 440072]);
        await row('Section 1 row 3').click();
        await card.getByText('Selected 1 / 3', { exact: true }).waitFor();
        assert.equal(await list.evaluate(el => el.scrollTop), 220040);
        await list.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await row('Section 1 row 4999').waitFor();
        assert.equal(await list.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight), 0);
        await row('Section 1 row 4999').click();
        await card.getByText('Selected 1 / 4999', { exact: true }).waitFor();
        await list.evaluate(el => { el.scrollTop = 0; });
        await row('Section 0 row 0').click();
        await card.getByText('Selected 0 / 0', { exact: true }).waitFor();
      } else if (process.argv.includes('--night-mode')) {
        const label = text => card.getByText(text, { exact: true });
        await label('Open night mode').click();
        const palette = async (name, button) => {
          await label(name).waitFor();
          await label(button).waitFor();
          // The worker can replace the root between Playwright calls. Read
          // both computed styles from the same live tree in one browser task.
          return card.evaluate((device, title) => {
            const root = device.querySelector('.and-root');
            const control = [...root.querySelectorAll('button')].find(el => el.textContent === title);
            return [root, control].flatMap(el => {
              const style = getComputedStyle(el);
              return [style.backgroundColor, style.color];
            });
          }, button);
        };
        assert.deepEqual(await palette('Day palette', 'Night mode 16, created 1'),
          ['rgb(241, 245, 249)', 'rgb(15, 23, 42)', 'rgb(20, 70, 106)', 'rgb(255, 255, 255)']);
        await label('Night mode 16, created 1').click();
        await label('Night mode 32, created 2').waitFor();
        assert.equal(await label('Night mode 16, created 1').count(), 0);
        assert.deepEqual(await palette('Night palette', 'Night mode 32, created 2'),
          ['rgb(18, 18, 18)', 'rgb(230, 230, 230)', 'rgb(168, 219, 255)', 'rgb(0, 37, 60)']);
      } else if (process.argv.includes('--fragments')) {
        const label = text => card.getByText(text, { exact: true });
        await label('Child resumed 1').waitFor();
        await label('Open cover').click();
        await label('Return to fragments').click();
        await label('Child resumed 2').waitFor();
        await label('Replace child').click();
        await label('Replacement resumed 1').waitFor();
        await label('Recreate').click();
        await label('Replacement resumed 2').waitFor();
        await label('Show XML host').click();
        await label('Show XML host').waitFor({ state: 'detached' });
        await label('Child resumed 1').waitFor();
        await label('Recreate').click();
        await label('Child resumed 2').waitFor();
      } else if (process.argv.includes('--transforms')) {
        const probe = card.getByText('Probe', { exact: true });
        const check = async x => {
          await card.getByText('Target ' + x + ',172', { exact: true }).waitFor();
          const frame = await probe.evaluate(el => {
            const stage = el.closest('.ios-stage');
            const root = stage.getBoundingClientRect(), box = el.getBoundingClientRect();
            const scale = root.width / stage.offsetWidth;
            return [box.left - root.left, box.top - root.top, box.width, box.height]
              .map(value => Math.round(value / scale));
          });
          assert.deepEqual(frame, [x, 172, 80, 48]);
          const box = await probe.boundingBox();
          await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
          await card.getByText('Touch 40,24', { exact: true }).waitFor({ timeout: 5000 });
        };
        await check(142);
        await card.getByText('Move', { exact: true }).click();
        await check(162);
        const box = await probe.boundingBox();
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
        await page.mouse.down();
        await page.mouse.move(box.x + box.width * 1.25, box.y + box.height / 2);
        await card.getByText('Move 100,24 from 40,24', { exact: true }).waitFor({ timeout: 5000 });
        await page.mouse.up();
        await card.getByText('Touch 100,24', { exact: true }).waitFor({ timeout: 5000 });
        await page.evaluate(() => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const post = app.worker.postMessage.bind(app.worker);
          app.touchLog = [];
          app.worker.postMessage = (msg, ...args) => {
            if (msg.cmd === 'touch') app.touchLog.push(msg.action);
            post(msg, ...args);
          };
        });
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
        await page.mouse.down();
        await page.evaluate(async () => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const wm = window.__wasmanyWM;
          wm.minimizeWindow('app-' + app.id);
          await app.visibilityUpdate;
          wm.restoreWindow('app-' + app.id);
          await app.visibilityUpdate;
        });
        await page.mouse.up();
        assert.deepEqual(await page.evaluate(() => {
          const app = window.__wasmanyStudio.getInstances()[0];
          return [app.touchLog, app.pointerCancels.size];
        }), [[0, 3], 0]);
        console.log('Nested rotation, layout update and touch capture across redraw passed');
      } else if (process.argv.includes('--cross-layout')) {
        const field = card.getByPlaceholder('First name');
        const checkFrame = async (x, y, width) => {
          await card.getByText(`Field ${x},${y} width ${width}`, { exact: true }).waitFor();
          const frame = await field.evaluate(el => {
            const stage = el.closest('.ios-stage');
            const root = stage.getBoundingClientRect();
            const box = el.getBoundingClientRect();
            const scale = root.width / stage.offsetWidth;
            return [box.left - root.left, box.top - root.top, box.width, box.height]
              .map(value => Math.round(value / scale));
          });
          assert.deepEqual(frame, [x, y, width, 32]);
        };
        await checkFrame(180, 112, 170);
        assert.equal(await field.inputValue(), 'Taylor');
        await field.fill('Morgan');
        await card.getByText('Reflow', { exact: true }).click();
        await checkFrame(200, 130, 150);
        assert.equal(await field.inputValue(), 'Morgan');
      } else if (process.argv.includes('--material')) {
        const button = text => card.getByText(text, { exact: true });
        const tint = label => button(label).evaluate(el => getComputedStyle(el).backgroundColor);
        assert.equal(await tint('Material ready'), 'rgb(39, 78, 161)');
        await button('Material ready').click();
        assert.equal(await tint('Material checked'), 'rgb(25, 131, 76)');
      } else if (process.argv.includes('--supplementary')) {
        const grid = card.locator('.ios-collection');
        const label = text => card.getByText(text, { exact: true });
        const band = text => grid.evaluate((el, title) => {
          const row = [...el.querySelectorAll(':scope > .ios-node')].find(n => n.textContent === title);
          return [row.offsetTop, row.offsetHeight];
        }, text);
        await label('Created H3 F2').waitFor();
        assert.deepEqual(await grid.evaluate(el => [el.clientHeight, el.scrollHeight]), [232, 115276]);
        for (const [text, y, height] of [['Header 0', 0, 30], ['Footer 0', 132, 18],
          ['Header 1', 150, 24], ['Footer 1', 190, 18], ['Header 2', 208, 40]]) {
          assert.deepEqual(await band(text), [y, height]);
        }
        await label('Jump').click();
        await label('Tile 2 / 4').waitFor();
        assert.equal(await grid.evaluate(el => el.scrollTop), 252);
        assert.deepEqual(await band('Header 2'), [252, 40]);
        await label('Tile 2 / 4').click();
        await label('Selected 2 / 4').waitFor();
        await label('End').click();
        await label('Footer 2').waitFor();
        await card.getByText(/^Reused H\d+ F[1-9]/).waitFor();
        assert.deepEqual(await band('Footer 2'), [115258, 18]);
        assert.equal(await grid.evaluate(el => el.scrollTop), 115044);
        await grid.evaluate(el => { el.scrollTop = 0; });
        await label('Header 0').waitFor();
        assert.deepEqual(await band('Header 1'), [150, 24]);
        await label('End').click();
        await label('Footer 2').waitFor();
        await card.getByText(/^Reused H[1-9]\d* F[1-9]/).waitFor();
      } else if (process.argv.includes('--custom-layout')) {
        const grid = card.locator('.ios-collection');
        const tile = index => grid.getByText('Card ' + index, { exact: true });
        const cells = grid.locator(':scope > .ios-node');
        const frames = () => cells.evaluateAll(nodes =>
          [0, 1, 2].map(i => nodes.find(el => el.textContent === 'Card ' + i)).map(el => [el.offsetLeft, el.offsetTop, el.offsetWidth, el.offsetHeight]));
        await tile(0).waitFor();
        await card.getByText('Prepared 1, queried 1, created 8, applied 8', { exact: true }).waitFor();
        assert.deepEqual(await frames(), [[16,8,160,80], [208,8,166,34], [208,50,166,34]]);
        assert.deepEqual(await grid.evaluate(el => [el.clientHeight, el.scrollHeight]), [240,320064]);
        assert.ok(await cells.count() < 24);
        await card.getByText('Jump', { exact: true }).click();
        await tile(6001).waitFor();
        assert.equal(await grid.evaluate(el => el.scrollTop), 192008);
        await tile(6001).click();
        await card.getByText(/^Selected 6001, reused [1-9]/).waitFor();
        await card.getByText('Flip', { exact: true }).click();
        await page.waitForFunction(() => document.querySelector('.ios-collection')?.scrollHeight === 386744);
        await grid.evaluate(el => { el.scrollTop = 0; });
        await tile(0).waitFor();
        assert.deepEqual((await frames()).map(f => f[0]), [214,16,16]);
        await grid.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await tile(9999).waitFor();
        assert.ok(await cells.count() < 24);
      } else if (process.argv.includes('--selfsizing')) {
        const grid = card.locator('.ios-collection');
        const tile = key => grid.getByText('Item ' + key, { exact: true });
        const jump = card.getByText('Jump', { exact: true });
        await jump.waitFor();
        const style = await jump.evaluate(el => {
          const css = getComputedStyle(el);
          return [css.color, parseFloat(css.fontSize)];
        });
        assert.deepEqual(style, ['rgb(0, 90, 193)', 17], 'default button must remain readable on the light iOS stage');
        const cells = grid.locator(':scope > .ios-node');
        const frames = () => cells.evaluateAll(nodes =>
          nodes.slice(0, 4).map(el => [el.offsetLeft, el.offsetTop, el.offsetWidth, el.offsetHeight]));
        await tile('0 / 0').waitFor();
        assert.deepEqual(await frames(), [[10,12,170,36], [210,8,170,44], [10,62,170,76], [210,72,170,56]]);
        assert.ok(await cells.count() < 24);
        const height = await grid.evaluate(el => el.scrollHeight);
        assert.ok(height > 300000 && height < 301000);
        await tile('0 / 0').click();
        await grid.getByText(/Fourth line/).waitFor();
        assert.equal((await frames())[0][3], 96);
        assert.ok(await grid.evaluate(el => el.scrollHeight) > height);
        await card.getByText('Jump', { exact: true }).click();
        await tile('2 / 0').click();
        await card.getByText(/^Selected 2 \/ 0 reused [1-9]/).waitFor();
        await grid.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await tile('2 / 4999').waitFor();
        assert.equal(await grid.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight), 0);
        await tile('2 / 4999').click();
        await card.getByText(/^Selected 2 \/ 4999 reused [1-9]/).waitFor();
      } else if (file.endsWith('.ipa') && process.argv.includes('--grid')) {
        const grid = card.locator('.ios-collection');
        const tile = key => grid.getByText('Item ' + key, { exact: true });
        const frames = () => grid.locator(':scope > .ios-node').evaluateAll(nodes =>
          nodes.slice(0, 3).map(el => ['left', 'top', 'width', 'height'].map(k => parseFloat(el.style[k]))));
        await tile('0 / 0').waitFor();
        await card.getByText('Created 8, sized 10000', { exact: true }).waitFor();
        assert.deepEqual(await frames(), [[10,23.5,68,29.5], [88,8,118,60.5], [10,80.5,149.5,42]]);
        assert.equal(await grid.evaluate(el => el.scrollHeight), 421679);
        await grid.evaluate(el => { el.scrollTop = 210855; });
        await tile('2 / 0').click();
        await card.getByText(/^Selected 2 \/ 0 reused [1-9]/).waitFor();
        await grid.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await tile('2 / 4999').click();
        await tile('0 / 0').waitFor();
        assert.deepEqual(await frames(), [[35,8,68,29.5], [10,67.5,118,60.5], [140,8,149.5,42]]);
        // Two items per column. Each section has 833 cycles of widths 118, 149.5, 149.5 and one final 118.
        assert.equal(await grid.evaluate(el => el.scrollWidth), 755006);
        await grid.evaluate(el => { el.scrollLeft = el.scrollWidth; });
        await tile('2 / 4999').waitFor();
        assert.equal(await grid.evaluate(el => el.scrollWidth - el.clientWidth - el.scrollLeft), 0);
      } else if (file.endsWith('.ipa') && process.argv.includes('--collection')) {
        const grid = card.locator('.ios-collection');
        const tile = key => grid.getByText('Item ' + key, { exact: true });
        await tile('0 / 0').waitFor();
        assert.equal(await grid.locator(':scope > .ios-node').count(), 18);
        assert.equal(await grid.evaluate(el => el.scrollHeight), 200064);
        await grid.evaluate(el => { el.scrollTop = 100040; });
        await tile('2 / 2').click();
        await card.getByText('Selected 2 / 2 reused 18', { exact: true }).waitFor();
        assert.equal(await grid.evaluate(el => el.scrollTop), 100040);
        await grid.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await tile('2 / 4999').click();
        await card.getByText(/^Selected 2 \/ 4999 reused /).waitFor();
        await tile('0 / 0').waitFor();
        assert.equal(await grid.evaluate(el => el.scrollWidth), 305066);
        await grid.evaluate(el => { el.scrollLeft = 152548; });
        await tile('2 / 1').click();
        await card.getByText(/^Selected 2 \/ 1 reused /).waitFor();
        assert.equal(await grid.evaluate(el => el.scrollLeft), 152548);
        await grid.evaluate(el => { el.scrollLeft = 0; });
        await tile('0 / 0').click();
        await card.getByText(/^Selected 0 \/ 0 reused /).waitFor();
      } else if (file.endsWith('.ipa') && process.argv.includes('--table')) {
        const table = card.locator('.ios-table');
        await table.getByText('Section 0 row 0', { exact: true }).waitFor();
        const rows = () => table.locator(':scope > .ios-node').count();
        assert.equal(await rows(), 7);
        assert.equal(await table.evaluate(el => el.scrollHeight), 480000);
        await table.evaluate(el => { el.scrollTop = 5000 * 48; });
        const item = table.getByText('Section 1 row 2', { exact: true });
        await item.waitFor();
        assert.equal(await rows(), 9);
        await item.click();
        await card.getByText('Selected 1 / 2', { exact: true }).waitFor();
        assert.equal(await table.evaluate(el => el.scrollTop), 240000);
        await table.evaluate(el => { el.scrollTop = el.scrollHeight; });
        await table.getByText('Section 1 row 4999', { exact: true }).click();
        await card.getByText('Selected 1 / 4999', { exact: true }).waitFor();
        await table.evaluate(el => { el.scrollTop = 0; });
        await table.getByText('Section 0 row 0', { exact: true }).click();
        await card.getByText('Selected 0 / 0', { exact: true }).waitFor();
      } else if (process.argv.includes('--constraints')) {
        const group = card.locator('[data-viewport="825,660"]');
        const label = text => group.getByText(text, { exact: true });
        const frame = async (text, expected) => {
          await label(text).waitFor();
          const actual = await label(text).evaluate(el => {
            const box = el.getBoundingClientRect();
            const parent = el.closest('[data-viewport]').getBoundingClientRect();
            return [box.x - parent.x, box.y - parent.y, box.width, box.height]
              .map((n, i) => n * (i % 2 ? 660 / parent.height : 825 / parent.width));
          });
          actual.forEach((n, i) => assert.ok(Math.abs(n - expected[i]) < 1, text + ' ' + actual));
        };
        await group.waitFor();
        assert.deepEqual(await group.evaluate(el => [el.offsetWidth, el.offsetHeight]), [300, 240]);
        await frame('Heading', [138, 33, 275, 110]);
        await frame('Move', [44, 165, 715, 132]);
        await frame('Aligned', [330, 297, 275, 88]);
        await frame('First', [0, 550, 275, 110]);
        await frame('Second', [275, 550, 550, 110]);
        await label('Heading').click();
        await frame('Mirrored', [413, 33, 275, 110]);
        await frame('Move', [66, 165, 715, 132]);
        await frame('Aligned', [220, 297, 275, 88]);
        await frame('First', [550, 550, 275, 110]);
        await frame('Second', [0, 550, 550, 110]);
        await label('Mirrored').click();
        await frame('Heading', [138, 33, 275, 110]);
        await label('Move').click();
        await frame('Moved', [44, 165, 715, 132]);
        await frame('Heading', [413, 33, 275, 110]);
      } else if (process.argv.includes('--nested')) {
        const label = text => card.getByText(text, { exact: true });
        const outer = card.locator('[data-scroll-view]').first();
        const inner = outer.locator('[data-scroll-view]');
        const hit = async text => {
          const node = label(text);
          await node.waitFor();
          assert.ok(await node.evaluate(el => {
            const r = el.getBoundingClientRect();
            return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
          }), text + ' is outside the viewport');
        };
        for (const platform of ['native', 'AndroidX']) {
          await hit('Outer start');
          await hit('Item 0');
          assert.ok(await card.getByText(/^Outer item /).count() < 10);
          await inner.hover();
          await page.mouse.wheel(0, 90);
          await label('Item 0').waitFor({ state: 'detached', timeout: 5000 });
          await hit('Outer start');
          await label('List end').click();
          await hit('Item 39');
          await inner.hover();
          await page.mouse.wheel(0, 68);
          await label('Outer start').waitFor({ state: 'detached', timeout: 5000 });
          await hit('Item 39');
          await label('Item 39').click();
          await label('Detail for Item 39').waitFor();
          await label('Back to list').click();
          await hit('Item 39');
          assert.equal(await label('Outer start').count(), 0);
          await outer.hover();
          await page.mouse.wheel(0, 10000);
          await hit('Outer end');
          assert.ok(await card.getByText(/^Outer item /).count() < 10);
          if (platform === 'native') await label('Use AndroidX').click();
        }
      } else if (file.endsWith('.apk') && process.argv.includes('--listview')) {
        const list = card.locator('[data-scroll-view]');
        const label = text => card.getByText(text, { exact: true });
        const row = n => label('Row ' + n);
        await row(1).click();
        const status = label('Clicked 1 / 10001');
        await status.waitFor();
        const bindings = () => list.locator('[data-row-token][data-android-tap]').evaluateAll(nodes =>
          nodes.map(r => ({ id: Number(r.dataset.androidTap), path: Number(r.dataset.rowToken) })));
        const initial = await bindings();
        assert.equal(initial.length, 8);
        await list.hover();
        await page.mouse.wheel(0, 280);
        await row(1).waitFor({ state: 'detached' });
        const current = await bindings();
        const rebound = initial.filter(a => current.some(b => b.id === a.id && b.path !== a.path));
        assert.ok(rebound.length >= 2, 'scroll should reuse multiple views');
        const old = rebound[0];
        assert.ok(old?.path, 'expected a visible recycled view with a fresh token');
        const recycled = list.locator('[data-android-tap="' + old.id + '"]');
        // Replay input queued before the view was rebound.
        await page.evaluate(async event => {
          const app = window.__wasmanyStudio.getInstances()[0];
          app.applySnapshotJSON(await app.callWorker('tapView', event));
          app.applySnapshotJSON(await app.callWorker('setViewText', {
            id: event.id, rowToken: event.path, text: 'Stale input',
          }));
        }, old);
        assert.ok(await status.isVisible());
        const n = Number((await recycled.innerText()).match(/Row (\d+)/)[1]);
        assert.ok(n > 1);
        await row(n).click();
        await label('Clicked ' + n + ' / ' + (10000 + n)).waitFor();
        await label('Check reuse').click();
        await card.getByText(/^Reused [1-9]/).waitFor();
        await label('Update rows').click();
        await label('Updated ' + n).waitFor();
        await label('Jump').click();
        await label('Updated 6000').click();
        await label('Clicked 6000 / 16000').waitFor();
      } else if (process.argv.includes('--updates')) {
        const label = text => card.getByText(text, { exact: true });
        const list = card.locator('[data-scroll-view]');
        await label('Changes').click();
        await label('Updates ready').waitFor();
        await label('Anchor').click();
        await label('Item 5000').waitFor();
        const first = () => card.evaluate(device => {
          const el = device.querySelector('[data-scroll-view]');
          const row = el.querySelector('button');
          const relativeY = (row.getBoundingClientRect().top - el.getBoundingClientRect().top) / row.getBoundingClientRect().height;
          return [row.dataset.androidTap, Math.round(100 * relativeY)];
        });
        const anchor = await first();
        assert.equal(anchor[1], -25);
        for (const action of ['Insert', 'Delete', 'Move']) {
          await label(action).click();
          if (action === 'Delete') await label('Item 5002').waitFor({ state: 'detached' });
          if (action === 'Move') await page.waitForFunction(() =>
            document.querySelectorAll('[data-scroll-view] button')[1]?.textContent === 'Item 5005');
          assert.deepEqual(await first(), anchor);
        }
        const ids = () => list.locator('button').evaluateAll(nodes => nodes.map(el => Number(el.textContent.slice(5))));
        assert.deepEqual((await ids()).slice(0, 5), [5000, 5005, 5001, 5007, 5004]);
        await label('Item 5005').click();
        await card.getByText(/^Selected 5005 at 5004 created /).waitFor();
        await label('Start').click();
        await label('Item 0').waitFor();
        assert.deepEqual(await ids(), [0,1,2,3,4,5,6,10000,10001,10002]);
        // Capture an event before recycling, then replay it through Worker RPC.
        await list.evaluate(async el => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const id = Number(el.dataset.scrollView);
          const rows = () => [...document.querySelectorAll('[data-scroll-view] button')];
          const old = new Map(rows().map(b => [b.dataset.androidTap, [b.textContent, b.dataset.rowToken]]));
          for (let i = 0; i < 16; ++i) {
            app.applySnapshotJSON(await app.callWorker('scrollViewBy', { id, dx: 0, dy: 100 }));
            const reused = rows().find(b => old.has(b.dataset.androidTap) && old.get(b.dataset.androidTap)[0] !== b.textContent);
            if (!reused) continue;
            const [prior, token] = old.get(reused.dataset.androidTap);
            if (!Number(token) || !Number(reused.dataset.rowToken) || reused.dataset.rowToken === token)
              throw new Error('invalid binding for ' + prior);
            const tap = path => app.callWorker('tapView', { id: Number(reused.dataset.androidTap), path: Number(path) });
            const stale = await tap(token);
            if (!stale.includes('Selected 5005 at 5004')) throw new Error('stale tap changed selection');
            const fresh = await tap(reused.dataset.rowToken);
            if (!fresh.includes('Selected ' + reused.textContent.slice(5) + ' at ')) throw new Error('fresh tap rejected');
            app.applySnapshotJSON(fresh);
            return;
          }
          throw new Error('no recycled view found');
        });
      } else if (process.argv.includes('--recycler')) {
        const list = card.locator('[data-scroll-view]');
        const label = text => card.getByText(text, { exact: true });
        const row = n => label('Row ' + n);
        const rows = list.locator('button');
        page.setDefaultTimeout(6500);
        await row(9).waitFor();
        assert.equal(await rows.count(), 10);
        await list.hover();
        await page.mouse.wheel(0, 180);
        await row(0).waitFor({ state: 'detached' });
        const first = Number((await rows.first().innerText()).split(' ')[1]);
        assert.ok(first > 0);
        const box = await list.boundingBox();
        await page.mouse.move(box.x + 30, box.y + 240);
        await page.mouse.down();
        await page.mouse.move(box.x + 30, box.y + 120, { steps: 5 });
        await page.mouse.up();
        await row(first).waitFor({ state: 'detached' });
        for (const [button, position] of [['Middle', 5000], ['Last', 9999], ['First', 0]]) {
          await label(button).click();
          await row(position).click();
          const status = card.getByText(new RegExp('^Selected ' + position + ' created '));
          await status.waitFor();
          const text = await status.innerText();
          console.log(text);
          const [, created, bound, recycled] = text.match(/\d+/g).map(Number);
          assert.ok(created < 40 && bound > created && recycled > 0);
          assert.equal(await rows.count(), 10);
        }
        // Check reuse after warming the pool with long-distance jumps.
        const counts = async () => {
          const text = await card.getByText(/^Selected /).innerText();
          return text.match(/\d+/g).map(Number);
        };
        const [, warmCreated, warmBound, warmRecycled] = await counts();
        await list.hover();
        for (let i = 0; i < 20; i++) {
          const prior = await rows.first().innerText();
          await page.mouse.wheel(0, 55);
          await label(prior).waitFor({ state: 'detached' });
        }
        const selected = rows.nth(3);
        const index = Number((await selected.innerText()).split(' ')[1]);
        await selected.click();
        await card.getByText(new RegExp('^Selected ' + index + ' created ')).waitFor();
        const [, created, bound, recycled] = await counts();
        console.log({ created, bound, recycled });
        assert.ok(created <= warmCreated + 1 && bound >= warmBound + 20 && recycled >= warmRecycled + 20);
        await label('First').click();
        await row(0).waitFor();
        await label('Remove').click();
        await row(0).waitFor({ state: 'detached' });
        await page.waitForFunction(() => !window.__wasmanyStudio.getInstances()[0].snapshot.android.scrollPending);
        await row(10).waitFor();
        assert.equal(await rows.count(), 10);
        assert.ok(Math.abs((await row(1).boundingBox()).y - (await list.boundingBox()).y) < 1);
        await row(1).click();
        await card.getByText(/^Selected 1 created /).waitFor();
        const log = await card.locator('[data-role="console"]').textContent();
        assert.doesNotMatch(log, / exc:|panic:|go-fatal|VM step limit/);
      } else if (file.endsWith('.ipa')) {
        await card.getByText('Anchor test', { exact: true }).first().waitFor();
        const label = await page.evaluate(() => window.__wasmanyStudio.getInstances()[0].snapshot.ios.root.children[0]);
        assert.deepEqual([label.x, label.y, label.w, label.h], [100, 67, 190, 44]);
      } else {
        const title = card.getByText('中文换行测试中文换行测试', { exact: true });
        const submit = card.locator('button.and-btn', { hasText: '提交' });
        const cancel = card.locator('button.and-btn', { hasText: '取消' });
        await submit.waitFor();
        const [t, a, b] = await Promise.all([title, submit, cancel].map(el => el.boundingBox()));
        console.log({ title: t, submit: a, cancel: b });
        assert.ok(t.height > 2 * 16 && a.y >= t.y + t.height - 1);
        assert.equal(a.height, 48);
        assert.equal(b.height, 48);
        assert.ok(Math.abs(a.width * 2 - b.width) < 2);
        await submit.click();
        await card.getByText('已提交', { exact: true }).waitFor();
        const next = card.getByText('Next page', { exact: true });
        const prev = card.getByText('Previous page', { exact: true });
        await next.waitFor();
        assert.equal(await prev.count(), 0);
        await next.click();
        await next.waitFor({ state: 'detached' });
        await prev.click();
        await prev.waitFor({ state: 'detached' });
        await next.waitFor();
      }
      if (process.env.WASMANY_SHOTS) {
        const path = require('node:path');
        await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, path.basename(file) + '.png') });
      }
      assert.deepEqual(errors, []);
      await page.close();
    }
  } finally {
    await browser.close();
  }
}
assert.ok(process.argv.slice(2).some(file => /\.(apk|ipa)$/.test(file)), 'pass a guest APK or IPA');
run().catch(error => { console.error(error); process.exitCode = 1; });
