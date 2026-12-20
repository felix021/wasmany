// Run with the blank.ipa produced by build.sh in this directory.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(file) {
  assert.ok(file, 'pass blank.ipa');
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    const page = await browser.newPage({ serviceWorkers: 'block' });
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === origin && !url.pathname.startsWith('/api/')
        ? route.continue() : route.abort();
    });
    await page.routeWebSocket(/.*/, ws => ws.close());
    await page.goto(origin, { waitUntil: 'networkidle' });
    await page.setInputFiles('#fileInput', file);
    await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0]?.bootCompleted);

    await page.evaluate(() => {
      const app = window.__wasmanyStudio.getInstances()[0];
      const bus = new BroadcastChannel('wasmany-loopback-v1');
      const requests = new Map();
      const connections = new Map();
      const encode = text => new TextEncoder().encode(text);
      const decode = new TextDecoder();
      let snapshot;
      bus.onmessage = ({ data: m }) => {
        if (m.kind === 'tcp-syn' && m.dstPort === 49219) {
          const send = (kind, data) => bus.postMessage({ kind, connId: m.connId, from: 'startup-web-test', to: m.from, data });
          connections.set(m.connId, { send, bytes: '' });
          send('tcp-synack');
          return;
        }
        const connection = connections.get(m.connId);
        if (!connection || m.kind !== 'tcp-data') return;
        connection.bytes += decode.decode(m.data);
        const request = connection.bytes.match(/^GET (\S+) HTTP\/1\.[01][\s\S]*\r\n\r\n/);
        if (!request) return;
        connections.delete(m.connId);
        requests.set(request[1], connection.send);
      };
      window.fullWebTest = {
        requests,
        debug: () => app.logs.slice(-12),
        start(path) {
          snapshot = structuredClone(app.snapshot);
          snapshot.ios.webView = { url: 'http://127.0.0.1:49219' + path };
          app.applySnapshotJSON(JSON.stringify(snapshot), true);
          snapshot = app.snapshot;
          app.updateAnomalyUI(true);
        },
        reply(path, code, body) {
          const send = requests.get(path);
          send('tcp-data', encode('HTTP/1.1 ' + code + ' Test\r\nContent-Type: text/html\r\nContent-Length: ' +
            encode(body).length + '\r\nConnection: close\r\n\r\n' + body));
          send('tcp-close');
        },
        state() {
          return {
            visible: app.hasVisibleUI(),
            ready: app.fullWebReady,
            sameSnapshot: snapshot === app.snapshot,
            anomaly: app.elAnomaly.style.display === 'none' ? 'hidden' : app.elAnomaly.className,
            errors: app.exceptions.map(error => error.message),
          };
        },
      };
    });

    const start = async path => {
      await page.evaluate(path => window.fullWebTest.start(path), path);
      try {
        await page.waitForFunction(path => window.fullWebTest.requests.has(path), path, { timeout: 7000 });
      } catch (err) {
        console.error(await page.evaluate(() => window.fullWebTest.debug()));
        throw err;
      }
    };
    const reply = (path, code, body) => page.evaluate(args => window.fullWebTest.reply(...args), [path, code, body]);
    const state = () => page.evaluate(() => window.fullWebTest.state());

    await start('/success');
    assert.deepEqual(await state(), {
      visible: false, ready: false, sameSnapshot: true, anomaly: 'hidden', errors: [],
    });
    await reply('/success', 200, '<p>Full WebView ready</p>');
    await page.frameLocator('iframe.webview-full-frame').getByText('Full WebView ready').waitFor();
    await page.waitForFunction(() => window.fullWebTest.state().ready);
    assert.deepEqual(await state(), {
      visible: true, ready: true, sameSnapshot: true, anomaly: 'hidden', errors: [],
    });

    await start('/empty');
    await reply('/empty', 200, '<!doctype html><html><head><title>Empty</title></head><body></body></html>');
    await page.waitForFunction(() => window.fullWebTest.state().ready);
    assert.equal((await state()).visible, false);

    await start('/old');
    await start('/failure');
    await reply('/old', 503, '');
    await reply('/failure', 404, '');
    await page.waitForFunction(() => window.fullWebTest.state().errors.length > 0);
    const failed = await state();
    assert.equal(failed.visible, false);
    assert.equal(failed.ready, false);
    assert.equal(failed.sameSnapshot, true);
    assert.match(failed.anomaly, /mode-card/);
    assert.deepEqual(failed.errors, ['[webview-mount-err] Local document unavailable (404)']);
    console.log('Full WebView waits for mounting, recognizes content without a new snapshot, and reports a failed document');
  } finally {
    await browser.close();
  }
}

run(process.argv[2]).catch(error => { console.error(error); process.exitCode = 1; });
