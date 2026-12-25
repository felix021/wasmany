// go test -exec wrapper: runs a js/wasm test binary under Node with the C++ ARM64
// engine attached, as web/worker.js does in production.
//
//   GOOS=js GOARCH=wasm go test -exec="node $PWD/web/tests/go_js_engine_exec.cjs" ./pkg/ios/arm64
//
// WASMANY_ARM64_MODE selects dbt (default) or tier1.
'use strict';
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');
const zlib = require('zlib');

const runtime = path.join(__dirname, '..', 'runtime');
const goroot = process.env.GOROOT || execFileSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).trim();

globalThis.require = require;
globalThis.fs = fs;
globalThis.path = path;
if (!globalThis.crypto) globalThis.crypto = require('node:crypto').webcrypto;
require(path.join(goroot, 'lib', 'wasm', 'wasm_exec.js'));
const { initWasmAnyArm64Engine } = require(path.join(runtime, 'arm64-engine.js'));

(async () => {
  const go = new Go();
  go.argv = process.argv.slice(2);
  go.env = Object.assign({ TMPDIR: require('os').tmpdir() }, process.env);
  go.exit = (code) => {
    if (process.env.WASMANY_ENGINE_STATS) console.error(JSON.stringify(globalThis.__wasmanyArm64.stats()));
    process.exit(code);
  };
  const { instance } = await WebAssembly.instantiate(fs.readFileSync(process.argv[2]), go.importObject);
  const core = zlib.gunzipSync(fs.readFileSync(path.join(runtime, 'arm64_core.wasm.gz')));
  await initWasmAnyArm64Engine(instance.exports.mem, core, {
    mode: process.env.WASMANY_ARM64_MODE || 'dbt',
    onCompileError: (pc, err) => {
      console.error('region at 0x' + pc.toString(16) + ' failed to compile:', err);
      process.exitCode = 2;
    },
  });
  process.on('exit', (code) => {
    if (code === 0 && !go.exited) { // deadlock: make Go print its stacks
      go._pendingEvent = { id: 0 };
      go._resume();
    }
  });
  await go.run(instance);
})().catch((err) => { console.error(err); process.exit(1); });
