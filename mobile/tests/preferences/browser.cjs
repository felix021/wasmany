// Run with the APK, IPA and HAP described in docs/mobile-compatibility-review.md.
const { chromium } = require('playwright');
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function run() {
  const mode = process.argv[2]?.startsWith('--') ? process.argv[2] : '';
  const files = process.argv.slice(mode ? 3 : 2);
  assert.ok(files.length, 'pass guest files');
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    for (const file of files) {
      const page = await browser.newPage();
      const errors = [];
      page.on('pageerror', err => errors.push(err.message));
      await page.route('**/*', route => {
        const url = new URL(route.request().url());
        return url.origin === origin && !url.pathname.startsWith('/api/')
          ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
      });
      const open = async () => {
        await page.goto(origin, { waitUntil: 'networkidle' });
        await page.waitForFunction(() => !!window.__wasmanyStudio?.launchInstalledApp);
      };
      const platform = file.endsWith('.apk') ? 'android' : file.endsWith('.ipa') ? 'ios' : 'harmony';
      const install = isClone => page.evaluate(async ({ encoded, platform, isClone }) => {
        const bytes = Uint8Array.from(atob(encoded), c => c.charCodeAt(0));
        const name = isClone ? 'Copy' : 'Original';
        const meta = await window.__wasmanyFS.installApp({ name, originalName: name + '.' +
          ({ android: 'apk', ios: 'ipa', harmony: 'hap' })[platform], bytes, platform, isClone });
        return meta.id;
      }, { encoded: fs.readFileSync(file).toString('base64'), platform, isClone });
      const launch = id => page.evaluate(async id => {
        const apps = await window.__wasmanyFS.listInstalledApps();
        const meta = apps.find(app => app.id === id);
        if (!meta) throw new Error('installation missing');
        const studio = window.__wasmanyStudio;
        const [first, second] = await Promise.all([studio.launchInstalledApp(meta), studio.launchInstalledApp(meta)]);
        if (!first || first !== second || studio.getInstances().filter(i => i.spec.installationId === id).length !== 1) {
          throw new Error('concurrent launches created duplicate instances');
        }
      }, id);
      const check = async (id, n, waitForStorage = true) => {
        await page.waitForFunction(([id, n]) => {
          const app = window.__wasmanyStudio.getInstances().find(i => i.spec.installationId === id);
          return app?.bootCompleted && app.elScreen.textContent.includes('Launch ' + n);
        }, [id, n], { timeout: 15000 });
        if (!waitForStorage) return;
        await page.waitForFunction(async ([id, n]) => {
          const raw = await window.__wasmanyFS.readPreferences(id);
          if (!raw) return false;
          const data = JSON.parse(raw);
          return data.__proto__?.launch === 'i' + n || data.persistent?.count === String(n) ||
            (data.standard?.launch && JSON.parse(data.standard.launch).n === n);
        }, [id, n], { timeout: 5000 });
      };
      try {
        await open();
        const close = page.locator('#osHelpWindow .os-win-btn-close, .os-help-win .os-win-btn-close').first();
        if (await close.isVisible()) await close.click();
        const card = page.locator('.device-card').last();
        const capture = async name => {
          if (process.env.WASMANY_SHOTS) {
            await card.screenshot({ path: path.join(process.env.WASMANY_SHOTS, platform + '-' + name + '.png') });
          }
        };
        const click = text => card.getByText(text, { exact: true }).click({ timeout: 5000 });
        const expect = text => card.getByText(text, { exact: true }).first().waitFor({ timeout: 12000 });
        const restart = () => page.evaluate(() => window.__wasmanyStudio.getInstances()[0].start());
        const id = await install(false);
        if (mode === '--database') {
          await require('../database/check.cjs')({ page, platform, id, open, install, launch, restart, expect, click, capture });
          assert.deepEqual(errors, []);
          continue;
        }
        if (mode === '--webdata') {
          await launch(id);
          const frames = card.frameLocator('iframe.webview-frame');
          for (const [index, text] of ['A+B 中文', '中文', '<b>龘</b>'].entries()) {
            await frames.nth(index).getByText(text, { exact: true }).waitFor({ timeout: 10000 });
          }
          assert.equal(await card.locator('iframe.webview-full-frame').count(), 0);
          await capture('web-data');
          assert.deepEqual(errors, []);
          console.log('GB2312, base64 and GBK data documents rendered independently');
          continue;
        }
        if (mode === '--webclient') {
          await require('../webclient/check.cjs')({ page, card, launch, id, click, capture });
          assert.deepEqual(errors, []);
          continue;
        }
        if (mode === '--webview') {
          await launch(id);
          const frame = card.frameLocator('iframe.webview-frame');
          await frame.getByText('Alpha').waitFor({ timeout: 10000 });
          await click('Replace page');
          await frame.getByText('Bravo').waitFor({ timeout: 5000 });
          await capture('web-replaced');
          await frame.getByText('Bravo').evaluate(el => { el.textContent = 'Edited DOM'; });
          await click('Reload');
          await frame.getByText('Bravo').waitFor({ timeout: 5000 });
          await click('Open assets');
          await frame.getByText('Packaged scripts ready').waitFor({ timeout: 5000 });
          await click('Previous');
          await frame.getByText('Bravo').waitFor({ timeout: 5000 });
          await click('Next');
          await frame.getByText('Packaged scripts ready').waitFor({ timeout: 5000 });
          await click('Previous');
          await frame.getByText('Bravo').waitFor({ timeout: 5000 });
          await click('Missing page');
          await frame.getByText('Bravo').waitFor({ state: 'detached', timeout: 5000 });
          assert.equal(await card.locator('iframe.webview-frame').getAttribute('src'), null);
          assert.deepEqual(errors, []);
          const checkAssets = async selector => {
            const status = card.frameLocator(selector).getByText('Packaged scripts ready');
            await status.waitFor({ timeout: 10000 });
            assert.equal(await status.evaluate(el => getComputedStyle(el).color), 'rgb(37, 72, 110)');
            const requests = await status.evaluate(async () => {
              const file = 'file:///android_asset/page/data/app%20config.json';
              const config = await window.configReady;
              const head = await fetch(new Request(file, { method: 'HEAD' }));
              const missing = await fetch('missing.json');
              const denied = await fetch('file:///data/other/file.json');
              const post = await fetch(file, { method: 'POST' });
              const stop = new AbortController();
              stop.abort();
              const abort = await fetch(file, { signal: stop.signal }).catch(error => error.name);
              return [config, head.status, head.headers.get('content-type'), await head.text(),
                missing.status, denied.status, post.status, abort];
            });
            assert.deepEqual(requests, ['本地配置', 200, 'application/json', '', 404, 403, 405, 'AbortError']);
            const dynamic = await status.evaluate(async () => {
              const image = new Image();
              image.src = './img/mark%20(1).svg?fresh#icon';
              const pending = !image.complete && image.hasAttribute('src');
              await image.decode();
              const script = document.createElement('script');
              const loaded = new Promise((resolve, reject) => {
                script.onload = resolve;
                script.onerror = () => reject(Error('packaged script failed'));
              });
              window.message = '';
              script.setAttributeNS(null, 'src', 'js/first.js?reload');
              document.head.append(script);
              await loaded;
              return [image.naturalWidth, pending, image.complete, window.message, script.getAttribute('src')];
            });
            assert.deepEqual(dynamic, [17, true, true, 'Packaged', 'js/first.js?reload']);
            const nested = await status.evaluate(async el => {
              const sheet = getComputedStyle(el);
              const badge = getComputedStyle(el.ownerDocument.querySelector('#badge'));
              const src = sheet.backgroundImage.slice(5, -2);
              const image = new Image();
              image.src = src;
              await image.decode();
              return [sheet.paddingLeft, image.naturalWidth, src.endsWith('#icon'),
                badge.backgroundImage === sheet.backgroundImage.replace('#icon', ''),
                badge.maskImage === badge.backgroundImage, sheet.getPropertyValue('--sample').trim()];
            });
            assert.deepEqual(nested, ['19px', 17, true, true, true, '"url(not-a-file.svg)"']);
          };
          // A native callback can block the guest Worker for a long time.
          // Static dependencies must be available independently of that RPC.
          await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const call = app.callWorker.bind(app);
            app.callWorker = (cmd, ...args) => {
              if (cmd === 'readWebAsset') throw Error('unexpected Worker asset read');
              return call(cmd, ...args);
            };
            const fs = window.__wasmanyFS;
            const url = 'file:///android_asset/page/js/second%20file.js?v=3#status';
            const valid = await fs.readAPKWebAsset(app.spec, url);
            if (!valid?.length) throw Error('missing packaged script');
            const bytes = new Uint8Array(app.spec.bytes);
            const view = new DataView(bytes.buffer);
            const entry = fs.parseZipCentralDirectory(bytes).find(e => e.name === 'assets/page/js/second file.js');
            const offset = entry.localHdrOff;
            const start = offset + 30 + view.getUint16(offset + 26, true) + view.getUint16(offset + 28, true);
            bytes[start + (entry.compSize >> 1)] ^= 0xff;
            const split = { bytes: app.spec.bytes, splits: [{ bytes }] };
            if (await fs.readAPKWebAsset(split, url)) throw Error('accepted corrupted split overlay');
            for (const bad of ['file:///data/file', 'file://remote/android_asset/page/js/first.js',
              'file:///android_asset/..%2Fpage/js/first.js', 'file:///android_asset/%00']) {
              if (await fs.readAPKWebAsset(app.spec, bad)) throw Error('invalid asset URL');
            }
          });
          await click('Open assets');
          await checkAssets('iframe.webview-frame');
          const assetStats = await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const fs = window.__wasmanyFS;
            const original = fs.readAPKWebAsset;
            const base = 'file:///android_asset/page/main.html';
            const frame = document.createElement('iframe');
            let reads = 0, live = 0, peak = 0;
            fs.readAPKWebAsset = async (...args) => {
              reads++;
              peak = Math.max(peak, ++live);
              try { return await original(...args); } finally { live--; }
            };
            try {
              const css = Array.from({ length: 2000 }, (_, i) =>
                '.icon' + i + '{background:url("img/mark (1).svg?v=' + (i % 16) + '#icon")}').join('');
              const start = performance.now();
              const { html } = await app.prepareWebAssets(frame,
                '<link rel="stylesheet" href="css/main.css"><link rel="stylesheet" href="css/nested/layout.css">' +
                '<style>' + css + '</style>', base);
              const ms = performance.now() - start;
              const blobs = app.webAssets.get(frame).size;
              app.releaseWebAssets(false);
              return { reads, peak, blobs, ms, released: !app.webAssets.has(frame),
                rewritten: (html.match(/blob:/g) || []).length };
            } finally {
              fs.readAPKWebAsset = original;
            }
          });
          console.log('2000 CSS references', assetStats);
          assert.equal(assetStats.blobs, 18);
          assert.equal(assetStats.reads, 18);
          assert.equal(assetStats.rewritten, 2002);
          assert.ok(assetStats.released);
          assert.ok(assetStats.peak <= 8);
          await click('Full page');
          await checkAssets('iframe.webview-full-frame');
          await capture('web-assets');
          assert.deepEqual(errors, []);
          console.log('android WebView navigation, packaged script order and CSS in both frame modes passed');
          continue;
        }
        if (mode === '--activity') {
          await launch(id);
          await expect('Count 0 instance 1 fresh');
          const draft = card.getByPlaceholder('Draft text');
          await draft.fill('未完成 draft');
          await draft.blur();
          await click('Increment');
          await expect('Count 1 instance 1 fresh');
          const recreate = () => page.evaluate(() => window.__wasmanyStudio.getInstances()[0].recreateProcess());
          await click('Toggle save error');
          await expect('Count 1 instance 1 fresh save error');
          await assert.rejects(recreate(), /Requested save error/);
          assert.equal(await draft.inputValue(), '未完成 draft');
          await click('Toggle save error');
          await expect('Count 1 instance 1 fresh');
          const saves = await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const call = app.callWorker.bind(app);
            let saved = 0;
            app.callWorker = (cmd, ...args) => {
              if (cmd === 'saveActivityState') saved++;
              return call(cmd, ...args);
            };
            await Promise.all([app.recreateProcess(), app.recreateProcess()]);
            return saved;
          });
          assert.equal(saves, 1, 'concurrent requests must share one process save');
          await expect('Restored 1 instance 1 fresh');
          assert.equal(await draft.inputValue(), '未完成 draft');
          await capture('restored-state');
          await click('Recreate');
          await expect('Restored 1 instance 2 retained');
          assert.equal(await draft.inputValue(), '未完成 draft');
          // Restart in the same browser task as the tap, before its RPC can complete.
          await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const button = [...app.elScreen.querySelectorAll('[data-android-tap]')]
              .find(el => el.textContent === 'Increment');
            button.click();
            if (!app.busyRequests) throw new Error('tap did not start a request');
            await app.start();
          });
          await expect('Count 0 instance 1 fresh');
          assert.equal(await draft.inputValue(), '');
          assert.deepEqual(errors, []);
          // A synchronous DataCloneError must release both the request and its busy indicator.
          assert.deepEqual(await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const before = app.pending.size;
            try {
              await app.callWorker('tapView', { id: () => {} });
            } catch (err) {
              return [err.name, app.pending.size - before, app.elBusyBar.classList.contains('active')];
            }
          }), ['DataCloneError', 0, false]);
          const worker = page.workers().find(w => new URL(w.url()).pathname.endsWith('/worker.js'));
          assert.ok(worker);
          const result = await worker.evaluate(async encoded => {
            const bytes = Uint8Array.from(atob(encoded), c => c.charCodeAt(0));
            const opts = { fileName: 'activity.apk' };
            for (const activityState of [{}, new Uint8Array(1048577)]) {
              try {
                await WasmAny.boot(bytes, { ...opts, activityState });
                return 'invalid transport accepted';
              } catch (error) {
                if (!String(error).includes('Uint8Array') || WasmAny.getUI() === '{}') throw error;
              }
            }
            try {
              await WasmAny.boot(bytes, { ...opts, activityState: new Uint8Array([1, 2]) });
              return 'invalid state accepted';
            } catch (error) {
              if (WasmAny.getUI() !== '{}') return 'disposed activity still visible';
            }
            return WasmAny.boot(bytes, opts);
          }, fs.readFileSync(file).toString('base64'));
          assert.match(result, /Count 0 instance 1 fresh/);
          console.log('android save failure, process recreation, configuration change, cold boot passed');
          continue;
        }
        if (mode === '--files') {
          await page.evaluate(() => window.__wasmanyFS.osWriteFile('/Shared/Downloads/start.bin', new Uint8Array([1])));
          await launch(id);
          await expect('Fresh store');
          await click('Save files');
          await expect('Saved notes and data');
          const stats = await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const fs = window.__wasmanyFS;
            const { dataDir, platform } = await app.callWorker('getVfsInfo');
            await fs.readPreferences(app.spec.installationId);
            const batch = Array.from({ length: 128 }, (_, i) => ({
              op: 'write', path: dataDir + '/bulk/' + i, bytes: new Uint8Array(4096).fill(i)
            }));
            const cache = platform === 'ios' ? '/Library/Caches/skip' : '/cache/skip';
            batch.push({ op: 'write', path: dataDir + cache, bytes: new Uint8Array([42]) });
            const transaction = IDBDatabase.prototype.transaction;
            let writes = 0;
            IDBDatabase.prototype.transaction = function (...args) {
              if (args[1] === 'readwrite' && args[0] === 'nodes') writes++;
              return transaction.apply(this, args);
            };
            const start = performance.now();
            try {
              await fs.handleAppVFSChanges(app, batch);
              return { writes, ms: performance.now() - start };
            } finally {
              IDBDatabase.prototype.transaction = transaction;
            }
          });
          assert.equal(stats.writes, 1);
          console.log(platform, '128 x 4 KiB host batch', stats);
          await restart();
          await expect('Restored notes and data');
          await page.evaluate(async () => {
            const app = window.__wasmanyStudio.getInstances()[0];
            const { dataDir, platform } = await app.callWorker('getVfsInfo');
            const read = path => app.callWorker('readVfsFile', { path: dataDir + path });
            const last = new Uint8Array(await read('/bulk/127'));
            if (last.length !== 4096 || last[4095] !== 127) throw new Error('batch lost');
            if (await read(platform === 'ios' ? '/Library/Caches/skip' : '/cache/skip')) throw new Error('cache restored');
          });
          const clone = await install(true);
          await launch(clone);
          await expect('Fresh store');
          await page.evaluate(async id => {
            const app = (await window.__wasmanyFS.listInstalledApps()).find(a => a.id === id);
            await window.__wasmanyFS.renameInstalledApp(app.appDir, 'Renamed');
          }, id);
          await open();
          await launch(id);
          await expect('Restored notes and data');
          await capture('restored-files');
          await click('Delete files');
          await expect('Deleted files');
          await restart();
          await expect('Fresh store');
          await click('Save files');
          await expect('Saved notes and data');
          await page.evaluate(async id => {
            const fs = window.__wasmanyFS;
            const app = (await fs.listInstalledApps()).find(a => a.id === id);
            const inst = window.__wasmanyStudio.getInstances()[0];
            const info = await inst.callWorker('getVfsInfo');
            await fs.uninstallApp(app.appDir);
            await fs.handleAppVFSChange(inst, 'write', info.dataDir + '/late', new Uint8Array([1]));
            if (await fs.osReadFile(app.appDir + '/data/sandbox/late')) throw new Error('late write');
          }, id);
          await open();
          const fresh = await install(false);
          assert.notEqual(id, fresh);
          await launch(fresh);
          await expect('Fresh store');
          assert.deepEqual(errors, []);
          console.log(platform, 'files, restart, clone, rename, reload, deletion, reinstall passed');
          continue;
        }
        await launch(id);
        await check(id, 1, false);
        await page.evaluate(() => window.__wasmanyStudio.getInstances()[0].start());
        await check(id, 2);
        const clone = await install(true);
        await launch(clone);
        await check(clone, 1);
        await check(id, 2);
        await page.evaluate(async id => {
          const app = (await window.__wasmanyFS.listInstalledApps()).find(a => a.id === id);
          await window.__wasmanyFS.renameInstalledApp(app.appDir, 'Renamed');
        }, id);
        await open();
        await launch(id);
        await check(id, 3);
        await page.evaluate(async id => {
          const app = (await window.__wasmanyFS.listInstalledApps()).find(a => a.id === id);
          await window.__wasmanyFS.uninstallApp(app.appDir);
          await window.__wasmanyFS.savePreferences(id, ['{"scope":"late","values":{"x":"1"}}']);
          if (await window.__wasmanyFS.osReadFile(app.appDir + '/data/preferences.json')) {
            throw new Error('late write recreated uninstalled data');
          }
        }, id);
        await open();
        const fresh = await install(false);
        assert.notEqual(id, fresh);
        await launch(fresh);
        await check(fresh, 1);
        await launch(clone);
        await check(clone, 2);
        assert.deepEqual(errors, []);
        console.log(platform, 'restart, clone, rename, reload, reinstall passed');
      } catch (err) {
        console.error(platform, errors, await page.evaluate(() => window.__wasmanyStudio.getInstances().map(app =>
          [app.bootError, app.elScreen.textContent.slice(0, 220), app.logs.slice(-3)])));
        throw err;
      } finally {
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }
}
run().catch(err => { console.error(err); process.exitCode = 1; });
