// Run against a local WasmAny server with blank.apk, blank.ipa and entry.hap
// produced by build.sh in this directory.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const inputs = process.argv.slice(2);
const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;

async function launch(page, file, platform) {
  const id = await page.evaluate(({ encoded, name, platform }) => {
    const bytes = Uint8Array.from(atob(encoded), char => char.charCodeAt(0));
    return window.__wasmanyStudio.addInstance({ name, bytes, platform }).id;
  }, { encoded: fs.readFileSync(file).toString('base64'), name: path.basename(file), platform });
  await page.waitForFunction(id => {
    const app = window.__wasmanyStudio.getInstances().find(instance => instance.id === id);
    if (app?.bootError) throw new Error(app.bootError);
    return app?.bootCompleted;
  }, id, { timeout: 15000 });
  return id;
}

async function run() {
  assert.equal(inputs.length, 3, 'pass blank APK, blank IPA and WindowStage HAP');
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    let releaseResponse;
    const delayed = new Promise(resolve => { releaseResponse = resolve; });
    await page.route('**/*', async route => {
      const url = new URL(route.request().url());
      if (url.origin === origin && url.pathname === '/visibility-slow-page') {
        await delayed;
        return route.fulfill({ contentType: 'text/html', body: '<p>Slow web page ready</p>' });
      }
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.fulfill({ status: 403, body: 'offline' });
    });
    await page.goto(origin, { waitUntil: 'networkidle' });
    await page.waitForFunction(() => !!window.__wasmanyStudio?.prepareInstance);
    const ids = [];
    for (const [i, platform] of ['android', 'ios', 'harmony'].entries()) {
      ids.push(await launch(page, inputs[i], platform));
    }

    const observed = await page.evaluate(ids => {
      const [android, ios, harmony] = ids.map(id => window.__wasmanyStudio.getInstances().find(app => app.id === id));
      const contains = (node, predicate) => !!node && (predicate(node) || (node.children || []).some(child => contains(child, predicate)));
      const results = {};
      for (const [app, platform, clazz] of [[android, 'android', 'WebView'], [ios, 'ios', 'WKWebView']]) {
        const saved = app.snapshot;
        const field = platform === 'ios' ? 'class' : 'tag';
        const root = { [field]: clazz };
        results[platform] = {
          sdkTree: contains(saved[platform].root, node => node[field] === clazz && !node.webHtml && !node.webUrl),
          sdkVisible: app.hasVisibleUI(),
        };
        const result = (node, extra = {}) => {
          app.snapshot = { platform, [platform]: { root: { ...root, ...node }, ...extra } };
          app.updateAnomalyUI(true);
          return [app.hasVisibleUI(), app.elAnomaly.style.display === 'none'];
        };
        const shell = app.fullWebFrame;
        try {
          Object.assign(results[platform], {
            blank: result({ webUrl: 'about:blank#empty' }),
            emptyMarkup: result({ webHtml: '<!doctype html><html><head><title>Title</title></head><body><!-- empty --></body></html>' }),
            missingFile: result({ webUrl: 'file:///missing.html' }),
            loading: result({ webUrl: 'https://slow.example.invalid/' }),
            script: result({ webHtml: '<html><head><script src="app.js"></script></head></html>' }),
            content: result({}, { webView: { html: '<p>Loaded</p>' } }),
          });
          app.fullWebFrame = document.createElement('iframe');
          results[platform].frameShell = result({});
          app.fullWebFrame = shell;
          results[platform].modalShell = result({}, { overlay: { webUrl: 'about:blank' } });
          results[platform].video = result({}, { overlay: { videoUrl: 'https://media.example.invalid/clip' } });
          results[platform].hidden = result({
            ...(platform === 'ios' ? { alpha: 0 } : { visibility: 4 }),
            webHtml: '<p>Hidden</p>',
          });
          if (platform === 'ios') {
            results.ios.navigation = result({}, { title: 'App navigation' });
          }
        } finally {
          app.fullWebFrame = shell;
          app.snapshot = saved;
        }
      }

      const saved = harmony.snapshot;
      results.harmony = { sdkVisible: harmony.hasVisibleUI(), sdkMode: saved.harmony.renderMode };
      const visible = input => {
        harmony.snapshot = { platform: 'harmony', harmony: input };
        return harmony.hasVisibleUI();
      };
      results.harmony.inspector = visible({
        renderMode: 'inspector', diagnostic: 'Unsupported entry', root: { type: 'Text', text: 'Inspector fallback' },
      });
      results.harmony.empty = visible({
        renderMode: 'abc', diagnostic: 'Unsupported action', root: { type: 'Column', children: [{ type: 'Card' }] },
      });
      results.harmony.partial = visible({
        renderMode: 'abc', diagnostic: 'Unsupported action', root: { type: 'Text', text: 'App content' },
      });
      results.harmony.web = visible({ renderMode: 'web', webApp: true, webEntry: 'resources/rawfile/web/index.html' });
      harmony.snapshot = saved;
      return results;
    }, ids);

    const native = {
      sdkTree: true, sdkVisible: false,
      blank: [false, false], emptyMarkup: [false, false], missingFile: [false, false],
      loading: [false, true], script: [true, true], content: [true, true],
      frameShell: [false, false], modalShell: [false, false], video: [true, true], hidden: [false, false],
    };
    assert.deepEqual(observed, {
      android: native,
      ios: { ...native, navigation: [true, true] },
      harmony: { sdkVisible: true, sdkMode: 'abc', inspector: false, empty: false, partial: true, web: true },
    });
    const request = page.waitForRequest(request => new URL(request.url()).pathname === '/visibility-slow-page');
    try {
      const state = await page.evaluate(async id => {
        const app = window.__wasmanyStudio.getInstances().find(instance => instance.id === id);
        const snapshot = structuredClone(app.snapshot);
        snapshot.android.root.webUrl = '/visibility-slow-page';
        // The blank APK still sends its unchanged snapshot on timer ticks.
        // Keep the worker's lastSnapshotJSON intact for this renderer-only case.
        app.snapshot = snapshot;
        app.renderSnapshot(snapshot);
        app.applySnapshotJSON(await app.callWorker('tickTimers'));
        app.updateAnomalyUI(true);
        return [app.hasVisibleUI(), app.elAnomaly.style.display === 'none'];
      }, ids[0]);
      assert.deepEqual(state, [false, true]);
      await request;
    } finally {
      releaseResponse();
    }
    await page.frameLocator('iframe[src="/visibility-slow-page"]').getByText('Slow web page ready').waitFor();
    console.log('Startup visibility passed for Android WebView, iOS WKWebView and HarmonyOS ArkUI');
  } finally {
    await browser.close();
  }
}

run().catch(error => { console.error(error); process.exitCode = 1; });
