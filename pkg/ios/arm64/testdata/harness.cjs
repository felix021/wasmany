// Runs guest code on web/runtime/arm64-engine.js under Node. Usage: node harness.cjs job.json
// See runEngine in engine_tiers_test.go for the job format.
'use strict';
const fs = require('fs');
const { performance } = require('perf_hooks');
const job = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const { initWasmAnyArm64Engine } = require(job.engine);

const STATE = 928, PAGE = 4096;
// Host layout. Guest addresses come from the job.
const CPU = 0x20000, MAP = 0x21000, PROFILE = 0x30000, ARENA = 0x62000, ARENA_CAP = 0x3e000;
const STACK = 0xa0000, STACK_LEN = 0x40000, IMAGE = 0x100000, EXTRA = 0x300000, EXTRA_LEN = 0x10000;
const HEAP = 0x400000, HEAP_LEN = 0x400000;

(async () => {
  const mem = new WebAssembly.Memory({ initial: 256 });
  const errors = [];
  const eng = await initWasmAnyArm64Engine(mem, fs.readFileSync(job.core), {
    mode: job.mode,
    onCompileError: (pc, err) => errors.push('0x' + pc.toString(16) + ': ' + err),
  });
  eng.setStackTop(CPU);
  const u8 = new Uint8Array(mem.buffer), dv = new DataView(mem.buffer);
  const region = (off, base, ptr, len) => {
    dv.setBigUint64(MAP + off, BigInt(base), true);
    dv.setBigUint64(MAP + off + 8, BigInt(ptr), true);
    dv.setBigUint64(MAP + off + 16, BigInt(len), true);
  };
  const image = fs.readFileSync(job.image);
  u8.set(image, IMAGE);
  region(0, job.imageBase, IMAGE, image.length);
  region(24, job.heapBase, HEAP, HEAP_LEN);
  region(48, job.stackBase, STACK, STACK_LEN);
  dv.setBigUint64(MAP + 72, BigInt(job.trampBase), true);
  dv.setUint32(MAP + 80, 1, true);
  dv.setUint32(MAP + 84, 1, true);
  region(88, job.extraBase, EXTRA, EXTRA_LEN);

  const pattern = Uint8Array.from({ length: PAGE }, (_, i) => i * 167 + 13 + (i >> 8));
  const states = fs.readFileSync(job.states);
  const out = Buffer.alloc(job.runs.length * (STATE + PAGE));
  const results = [];
  job.runs.forEach((run, n) => {
    if (run.patch) u8.set(Buffer.from(run.patch, 'base64'), IMAGE + (run.patchAt || 0));
    if (run.invalidate) eng.invalidate(run.space, run.invalidate[0], run.invalidate[1]);
    dv.setUint32(MAP + 9032, run.space, true);
    dv.setUint32(MAP + 9048, run.faultMode || 0, true);
    dv.setBigUint64(MAP + 9064, 0n, true); // fault_total, fault_site_count
    let reason, ms = Infinity;
    for (let k = 0; k < run.repeat; k++) {
      u8.set(states.subarray(n * STATE, (n + 1) * STATE), CPU);
      u8.set(pattern, HEAP);
      const t0 = performance.now();
      do reason = eng.run(CPU, MAP, PROFILE, ARENA, ARENA_CAP, 500000);
      while (reason === 0 && performance.now() - t0 < 60000);
      ms = Math.min(ms, performance.now() - t0);
    }
    const faults = [];
    for (let i = 0; i < dv.getUint32(MAP + 9068, true); i++) {
      const site = MAP + 9072 + 24 * i;
      faults.push([Number(dv.getBigUint64(site, true)), Number(dv.getBigUint64(site + 8, true)), dv.getUint32(site + 16, true), dv.getUint32(site + 20, true)]);
    }
    results.push({ reason, ms, faults, faultAddr: Number(dv.getBigUint64(MAP + 9056, true)), faultInfo: dv.getUint32(MAP + 9052, true) });
    out.set(u8.subarray(CPU, CPU + STATE), n * (STATE + PAGE));
    out.set(u8.subarray(HEAP, HEAP + PAGE), n * (STATE + PAGE) + STATE);
  });
  fs.writeFileSync(job.out, out);
  process.stdout.write(JSON.stringify({ results, stats: eng.stats(), errors }));
})().catch((e) => { console.error(e); process.exit(1); });
