const { readFileSync } = require('node:fs');
const { chromium } = require('playwright');

// Compile with GOOS=js GOARCH=wasm go test -c -o /tmp/netbus.test.wasm ./pkg/netbus
// Run with node pkg/netbus/browser.cjs /tmp/netbus.test.wasm "$(go env GOROOT)/lib/wasm/wasm_exec.js"
async function run() {
  const [, , wasm, wasmExec] = process.argv;
  const origin = 'http://127.0.0.1:18612';
  const worker = `
    importScripts('/wasm_exec.js');
    onmessage = async ({data}) => {
      try {
        const go = new Go();
        go.argv = ['netbus.test', '-test.run=' + data.pattern, '-test.timeout=12s', '-test.v'];
        go.env = data.env;
        go.exit = code => postMessage({exit: code});
        const {instance} = await WebAssembly.instantiateStreaming(fetch('/test.wasm'), go.importObject);
        await go.run(instance);
      } catch (error) {
        postMessage({error: error.stack});
      }
    };
  `;
  const assets = new Map([
    ['/', {contentType: 'text/html', body: '<!doctype html><title>Loopback test</title>'}],
    ['/worker.js', {contentType: 'text/javascript', body: worker}],
    ['/test.wasm', {contentType: 'application/wasm', body: readFileSync(wasm)}],
    ['/wasm_exec.js', {contentType: 'text/javascript', body: readFileSync(wasmExec)}],
  ]);
  const browser = await chromium.launch({executablePath: process.env.CHROMIUM_PATH});
  try {
    const context = await browser.newContext();
    await context.route('**/*', route => {
      const url = new URL(route.request().url());
      const asset = url.origin === origin && assets.get(url.pathname);
      return asset ? route.fulfill(asset) : route.abort();
    });
    const page = await context.newPage();
    page.on('console', message => console.log(message.text()));
    await page.goto(origin);
    await page.evaluate(async () => {
      const workers = [];
      const ready = Promise.withResolvers();
      function start(pattern, env = {}) {
        const worker = new Worker('/worker.js');
        workers.push(worker);
        return new Promise((resolve, reject) => {
          worker.onerror = event => reject(new Error(event.message));
          worker.onmessage = ({data}) => {
            if (data === 'netbus-listening') ready.resolve();
            if (data.error) reject(new Error(data.error));
            if (data.exit === 0) resolve();
            if (data.exit) reject(new Error(`Wasm test exited with ${data.exit}`));
          };
          worker.postMessage({pattern, env});
        });
      }

      const timeout = setTimeout(() => ready.reject(new Error('Listener startup timed out')), 12000);
      try {
        await start('^TestLoopback');
        const channel = 'wasmany-netbus-workers-' + crypto.randomUUID();
        const listener = start('^TestLoopbackAcrossWorkers$', {
          WASMANY_NETBUS_ROLE: 'listener', WASMANY_NETBUS_CHANNEL: channel,
        });
        await Promise.race([ready.promise, listener]);
        const dialer = start('^TestLoopbackAcrossWorkers$', {
          WASMANY_NETBUS_ROLE: 'dialer', WASMANY_NETBUS_CHANNEL: channel,
        });
        await Promise.all([listener, dialer]);
      } finally {
        clearTimeout(timeout);
        for (const worker of workers) worker.terminate();
      }
    });
  } finally {
    await browser.close();
  }
}

run().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
