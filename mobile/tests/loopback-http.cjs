// Exercise both renderers against a second endpoint on the browser's TCP bus.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');

async function run(files) {
  assert.ok(files.length);
  const origin = new URL(process.env.WASMANY_URL || 'http://127.0.0.1:8080').origin;
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
  try {
    for (const file of files) {
      const page = await browser.newPage({ serviceWorkers: 'block' });
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      await page.route('**/*', route => {
        const url = new URL(route.request().url());
        if (url.pathname === '/api/fetch' || ['49217', '49218'].includes(url.port)) errors.push('escaped local request');
        if (url.origin === origin && !url.pathname.startsWith('/api/')) return route.continue();
        return route.fulfill({ status: 403, body: 'offline' });
      });
      await page.routeWebSocket(/.*/, ws => ws.close());
      await page.goto(origin, { waitUntil: 'networkidle' });
      await page.setInputFiles('#fileInput', file);
      await page.waitForFunction(() => window.__wasmanyStudio.getInstances()[0]?.bootCompleted);
      await page.evaluate(() => {
        const bus = new BroadcastChannel('wasmany-loopback-v1');
        const pending = new Map();
        window.requests = [];
        const encode = text => new TextEncoder().encode(text);
        bus.onmessage = ({ data: m }) => {
          const id = m.connId;
          const send = (kind, data) => bus.postMessage({ kind, connId: id, from: 'local-test', to: m.from, data });
          if (m.kind === 'tcp-syn' && m.dstPort === 49217) {
            pending.set(id, []);
            send('tcp-synack');
          }
          if (m.kind !== 'tcp-data' || !pending.has(id)) return;
          const bytes = pending.get(id);
          bytes.push(...m.data);
          const text = String.fromCharCode(...bytes);
          const end = text.indexOf('\r\n\r\n');
          if (end < 0) return;
          const length = Number(text.match(/Content-Length: (\d+)/i)?.[1] || 0);
          if (bytes.length < end + 4 + length) return;
          pending.delete(id);
          const request = text.split(' HTTP/')[0];
          window.requests.push(request);
          let type = 'text/html', body = '<link rel="stylesheet" href="theme.css"><p>Loading</p><script src="./run.js"></script>';
          const redirects = {
            'GET /': [302, '/app/index.html'],
            'GET /app/lazy.css': [302, '/styles/lazy.css'],
            'GET /app/theme.css': [301, '../styles/main.css'],
            'POST /app/send?q=1': [307, 'save'],
            'POST /app/save': [303, 'done'],
            'GET /app/escape': [302, 'http://127.0.0.1:49218/offsite'],
            'GET /app/cycle': [308, 'cycle'],
          };
          if (redirects[request]) {
            let [code, location] = redirects[request];
            if (request === 'POST /app/save' && (bytes.slice(end + 4).join(',') !== '0,255,42' ||
                !/Content-Type: application\/octet-stream/i.test(text))) code = 400;
            send('tcp-data', encode('HTTP/1.1 ' + code + ' Redirect\r\nLocation: ' + location + '\r\nContent-Length: 0\r\n\r\n'));
            send('tcp-close');
            return;
          }
          if (request === 'POST /app/items') {
            type = 'application/json';
            body = JSON.stringify({ ok: /X-Custom: test/i.test(text) && text.endsWith('data') });
          } else if (request === 'GET /app/content') {
            type = 'application/octet-stream';
            body = 'ABC';
          } else if (request === 'GET /app/missing') {
            send('tcp-data', encode('HTTP/1.1 404 Not Found\r\nSet-Cookie: test=private\r\nContent-Length: 3\r\n\r\nbad'));
            send('tcp-close');
            return;
          } else if (request === 'GET /app/wait') {
            setTimeout(() => {
              send('tcp-data', encode('HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n'));
              send('tcp-close');
            }, 200);
            return;
          } else if (request === 'GET /app/run.js') {
            type = 'text/javascript';
            body = `(async () => {
              const xhr = new XMLHttpRequest();
              const events = [];
              xhr.onreadystatechange = () => events.push(xhr.readyState);
              const send = (path, format = '', data = null, timeout = 0) => new Promise((resolve, reject) => {
                xhr.onload = () => resolve(xhr.response);
                xhr.onerror = () => reject(Error('unexpected XHR error'));
                xhr.ontimeout = () => resolve('timeout');
                xhr.onabort = () => resolve('abort');
                xhr.open(data ? 'POST' : 'GET', path);
                xhr.timeout = timeout;
                xhr.responseType = format;
                xhr.setRequestHeader('X-Custom', 'test');
                xhr.send(data);
              });
              let blocked = false;
              try { xhr.open('GET', 'http://127.0.0.1:49218/outside'); } catch (e) { blocked = e.name === 'SecurityError'; }
              if (!blocked) throw Error('cross-port XHR');
              const obj = await send('./items', 'json', 'data');
              if (!obj.ok || xhr.status !== 200 || !xhr.responseURL.endsWith('/app/items') ||
                  xhr.getResponseHeader('Content-Type') !== 'application/json' ||
                  !xhr.getAllResponseHeaders().includes('content-type: application/json') ||
                  events.join() !== '1,2,3,4') throw Error('invalid XHR result');
              const binary = await send('content', 'arraybuffer');
              if (new Uint8Array(binary).join() !== '65,66,67') throw Error('incorrect binary response');
              if (await send('missing') !== 'bad' || xhr.status !== 404 || xhr.statusText !== 'Not Found' || xhr.getResponseHeader('set-cookie')) throw Error('missing HTTP error');
              if (await send('wait', '', null, 50) !== 'timeout') throw Error('missing timeout');
              const cancelled = send('wait');
              xhr.abort();
              if (await cancelled !== 'abort' || xhr.readyState !== 0) throw Error('failed to abort');
              if (await send('content') !== 'ABC') throw Error('reuse after abort');
              await new Promise(done => setTimeout(done, 250));
              if (xhr.responseText !== 'ABC') throw Error('stale response');
              const transport = new Request('./send?q=1#ignored', { method: 'POST', body: new Uint8Array([0,255,42]),
                headers: { 'Content-Type': 'application/octet-stream' } });
              const r = await fetch(transport);
              if (!r.redirected || !r.url.endsWith('/app/done') || r.clone().url !== r.url) throw Error('incorrect response URL');
              for (const [path, mode] of [['escape','follow'], ['theme.css','error'], ['cycle','follow']]) {
                const rejected = await fetch(path, {redirect: mode}).then(() => false, e => e instanceof TypeError);
                if (!rejected) throw Error('unexpected redirect ' + path);
              }
              const manual = await fetch('escape', {redirect:'manual'});
              if (manual.type !== 'opaqueredirect' || manual.status || manual.headers.has('location')) throw Error('manual redirect');
              const load = (node, ok = true) => new Promise((resolve, reject) => {
                node.onload = () => ok ? resolve() : reject(Error('loaded blocked resource'));
                node.onerror = () => ok ? reject(Error('missing dynamic ' + node.localName)) : resolve();
              });
              const script = document.createElement('script');
              script.setAttribute('src', './chunk.js?v=2');
              const chunk = load(script);
              document.head.append(script);
              await chunk;
              if (window.chunkURL !== 'http://127.0.0.1:49217/app/chunk.js?v=2') throw Error('chunk URL ' + window.chunkURL);
              window.order = [];
              await Promise.all(['slow', 'fast'].map(name => {
                const node = document.createElement('script');
                node.async = false;
                node.src = name + '.js';
                const done = load(node);
                document.head.append(node);
                return done;
              }));
              if (order.join() !== 'slow,fast') throw Error('script execution order');
              const removed = document.createElement('script');
              removed.src = 'fast.js';
              document.head.append(removed);
              removed.removeAttribute('src');
              const link = document.createElement('link');
              link.rel = 'stylesheet';
              document.head.append(link);
              const style = load(link);
              link.href = 'lazy.css';
              await style;
              if (getComputedStyle(document.body).paddingTop !== '7px') throw Error('lazy style');
              const img = new Image();
              const loaded = load(img);
              img.src = './icon.svg#image';
              await loaded;
              if (img.naturalWidth !== 17 || !img.src.endsWith('/app/icon.svg#image')) throw Error('lazy image');
              const bad = document.createElement('script');
              const rejected = load(bad, false);
              bad.src = 'missing';
              document.head.append(bad);
              await rejected;
              const denied = load(img, false);
              img.setAttribute('SRC', 'http://127.0.0.1:49218/blocked');
              await denied;
              const replaced = load(img);
              img.src = './wait';
              img.src = 'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%223%22 height=%223%22/%3E';
              await replaced;
              await new Promise(done => setTimeout(done, 250));
              if (order.length !== 2 || removed.hasAttribute('src')) throw Error('removed script ran');
              if (img.naturalWidth !== 3) throw Error('superseded resource');
              document.querySelector('p').textContent = r.status + ' ' + await r.text();
            })().catch(e => document.querySelector('p').textContent = e.message)`;
          } else if (request === 'GET /app/slow.js') {
            const script = 'order.push("slow")';
            setTimeout(() => {
              send('tcp-data', encode('HTTP/1.1 200 OK\r\nContent-Type: text/javascript\r\nContent-Length: ' + script.length + '\r\n\r\n' + script));
              send('tcp-close');
            }, 100);
            return;
          } else if (request === 'GET /app/fast.js') {
            type = 'text/javascript';
            body = 'order.push("fast")';
          } else if (request === 'GET /app/chunk.js?v=2') {
            type = 'text/javascript';
            body = 'window.chunkURL = document.currentScript.src;';
          } else if (request === 'GET /styles/lazy.css') {
            type = 'text/css';
            body = '@import "./more.css";';
          } else if (request === 'GET /styles/more.css') {
            type = 'text/css';
            body = 'body { padding-top: 7px }';
          } else if (request === 'GET /app/icon.svg') {
            type = 'image/svg+xml';
            body = '<svg xmlns="http://www.w3.org/2000/svg" width="17" height="2"></svg>';
          } else if (request === 'GET /styles/main.css') {
            type = 'text/css';
            body = '@import "./colors.css";';
          } else if (request === 'GET /styles/colors.css') {
            type = 'text/css';
            body = 'p { color: rgb(1, 2, 3) }';
          } else if (request === 'GET /app/done') {
            type = 'text/plain';
            body = !length && !/Content-Type:/i.test(text) ? '收到' : 'bad headers';
          }
          send('tcp-data', encode('HTTP/1.1 200 OK\r\nContent-Type: ' + type + '\r\nContent-Length: ' + encode(body).length + '\r\n\r\n' + body));
          send('tcp-close');
        };
      });
      for (const full of [false, true]) {
        await page.evaluate(full => {
          const app = window.__wasmanyStudio.getInstances()[0];
          const url = 'http://127.0.0.1:49217/';
          if (full) app.renderFullWebView({ url });
          else {
            const frame = document.createElement('iframe');
            app.elScreen.replaceChildren(frame);
            app.setInlineWebHTML(frame, '', url);
          }
        }, full);
        const screen = page.locator('.device-card').last().locator('[data-role="screen"]');
        const result = screen.frameLocator('iframe').getByText('200 收到', { exact: true });
        await result.waitFor({ timeout: 8000 }).catch(async err => {
          console.error(await screen.frameLocator('iframe').locator('p').textContent({ timeout: 1000 }), errors);
          throw err;
        });
        assert.equal(await result.evaluate(el => getComputedStyle(el).color), 'rgb(1, 2, 3)');
        if (full) assert.equal(await result.evaluate(el => el.ownerDocument.location.pathname), '/app/index.html');
      }
      const calls = ['GET /', 'GET /app/index.html', 'GET /app/theme.css', 'GET /styles/main.css',
        'GET /styles/colors.css', 'GET /app/run.js', 'POST /app/items', 'GET /app/content',
        'GET /app/missing', 'GET /app/wait', 'GET /app/wait', 'GET /app/content', 'POST /app/send?q=1', 'POST /app/save', 'GET /app/done',
        'GET /app/slow.js', 'GET /app/fast.js', 'GET /app/fast.js',
        'GET /app/chunk.js?v=2', 'GET /app/lazy.css', 'GET /styles/lazy.css', 'GET /styles/more.css',
        'GET /app/icon.svg', 'GET /app/missing', 'GET /app/wait',
        'GET /app/escape', 'GET /app/theme.css', ...Array(21).fill('GET /app/cycle'), 'GET /app/escape'];
      assert.deepEqual((await page.evaluate(() => window.requests)).sort(), [...calls, ...calls].sort());
      assert.deepEqual(errors, []);
      console.log('Local HTTP passed for inline and full WebViews', file.split('.').pop());
      await page.close();
    }
  } finally {
    await browser.close();
  }
}
run(process.argv.slice(2)).catch(err => { console.error(err); process.exitCode = 1; });
