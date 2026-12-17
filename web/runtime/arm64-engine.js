// WasmAny C++ Tier-1 ARM64 Interpreter + Tier-2 ARM64->Wasm DBT Execution Driver.
// Imports Go's exported WebAssembly.Memory (goInst.exports.mem) with zero copies.
// Runs entirely inside Web Worker (Desktop Browser, Android WebView, unjailbroken iOS WKWebView)
// or Node.js, letting V8 TurboFan / WebKit OMG JIT compile hot ARM64 loops to native machine code.

(function (global) {
  'use strict';

  const EXIT_STEP_BUDGET   = 0;
  const EXIT_RET_SENTINEL  = 1;
  const EXIT_TRAMPOLINE    = 2;
  const EXIT_SVC           = 3;
  const EXIT_UNHANDLED_INS = 4;
  const EXIT_MEM_MISS      = 5;
  const EXIT_HOT_PC        = 6;
  const EXIT_FAULT         = 7;
  const EXIT_COMPILED_PC   = 8;
  const EXIT_CONTINUE      = 9;

  const PROF_COMPILED    = 1;
  const PROF_BLACKLISTED = 2;
  const MAX_JIT_BLOCKS   = 4096;

  // Offsets inside WasmAnyCPUState (must match pkg/cpu/arm64cpp/arm64_abi.h)
  const OFF_PC       = 0x100;
  const OFF_STEPS    = 0x120;
  const OFF_SENTINEL = 0x128;

  async function initWasmAnyArm64Engine(goMem, coreWasmUrlOrBytes, options) {
    const opts = options || {};
    const mode = opts.mode || global.__wasmanyEngineMode || 'dbt';
    if (mode === 'go') {
      const stub = { disabled: true, mode: 'go', stats: () => ({ mode: 'go' }) };
      global.__wasmanyArm64 = stub;
      return stub;
    }

    const coreImport = { env: { memory: goMem } };
    let coreInst;
    if (coreWasmUrlOrBytes instanceof ArrayBuffer || ArrayBuffer.isView(coreWasmUrlOrBytes)) {
      const mod = new WebAssembly.Module(coreWasmUrlOrBytes);
      coreInst = new WebAssembly.Instance(mod, coreImport);
    } else if (WebAssembly.instantiateStreaming && typeof fetch === 'function') {
      try {
        const res = await WebAssembly.instantiateStreaming(fetch(coreWasmUrlOrBytes), coreImport);
        coreInst = res.instance;
      } catch (_) {
        const buf = await (await fetch(coreWasmUrlOrBytes)).arrayBuffer();
        const res = await WebAssembly.instantiate(buf, coreImport);
        coreInst = res.instance;
      }
    } else {
      const buf = await (await fetch(coreWasmUrlOrBytes)).arrayBuffer();
      const res = await WebAssembly.instantiate(buf, coreImport);
      coreInst = res.instance;
    }

    const ex = coreInst.exports;
    const coreRun = ex.wasmany_arm64_run;
    const coreCompile = ex.wasmany_dbt_compile;
    const coreMark = ex.wasmany_profile_mark;
    const stackPtrGlobal = ex.__stack_pointer;

    const dbtImports = {
      env: {
        memory: goMem,
        r8:  ex.wasmany_mem_r8,
        r16: ex.wasmany_mem_r16,
        r32: ex.wasmany_mem_r32,
        r64: ex.wasmany_mem_r64,
        w8:  ex.wasmany_mem_w8,
        w16: ex.wasmany_mem_w16,
        w32: ex.wasmany_mem_w32,
        w64: ex.wasmany_mem_w64,
      },
    };

    const jitCache = new Map();
    const enableDBT = (mode !== 'tier1');

    let cachedBuf = goMem.buffer;
    let u32 = new Uint32Array(cachedBuf);
    let u64 = typeof BigUint64Array !== 'undefined' ? new BigUint64Array(cachedBuf) : null;

    function syncViews() {
      if (goMem.buffer !== cachedBuf) {
        cachedBuf = goMem.buffer;
        u32 = new Uint32Array(cachedBuf);
        u64 = typeof BigUint64Array !== 'undefined' ? new BigUint64Array(cachedBuf) : null;
      }
    }

    const stats = {
      mode,
      tier1Calls: 0,
      tier2Calls: 0,
      tier1Steps: 0,
      tier2Steps: 0,
      compiledBlocks: 0,
      blacklistedBlocks: 0,
      compileErrors: 0,
      compileTimeMs: 0,
      cacheEvictions: 0,
    };

    function readU64Num(byteOff) {
      const idx = byteOff >>> 2;
      const lo = u32[idx];
      const hi = u32[idx + 1];
      return lo + hi * 4294967296;
    }

    function readU64Big(byteOff) {
      if (u64) return u64[byteOff >>> 3];
      const idx = byteOff >>> 2;
      return BigInt(u32[idx]) | (BigInt(u32[idx + 1]) << 32n);
    }

    function compileAndCache(memPtr, profilePtr, arenaPtr, arenaCap, pcKey, pcBig) {
      const t0 = typeof performance !== 'undefined' ? performance.now() : 0;
      if (jitCache.size >= MAX_JIT_BLOCKS) {
        jitCache.clear();
        // Reset profile table flags so newly hot blocks recompile cleanly
        syncViews();
        const profWords = (2048 * 16) >>> 2;
        const pBase = profilePtr >>> 2;
        for (let i = 0; i < profWords; i++) u32[pBase + i] = 0;
        stats.cacheEvictions++;
      }
      const wasmLen = coreCompile(memPtr, pcBig, arenaPtr, arenaCap, 384) >>> 0;
      if (wasmLen === 0) {
        coreMark(profilePtr, pcBig, PROF_BLACKLISTED);
        stats.blacklistedBlocks++;
        return null;
      }
      try {
        syncViews();
        // Copy exact emitted slice so WebAssembly.Module parses only the emitted module
        const slice = new Uint8Array(cachedBuf, arenaPtr, wasmLen);
        const mod = new WebAssembly.Module(slice);
        const inst = new WebAssembly.Instance(mod, dbtImports);
        const fn = inst.exports.run;
        jitCache.set(pcKey, fn);
        coreMark(profilePtr, pcBig, PROF_COMPILED);
        stats.compiledBlocks++;
        if (t0) stats.compileTimeMs += performance.now() - t0;
        return fn;
      } catch (err) {
        coreMark(profilePtr, pcBig, PROF_BLACKLISTED);
        stats.compileErrors++;
        if (opts.onCompileError) opts.onCompileError(pcKey, err);
        return null;
      }
    }

    const engine = {
      disabled: false,
      mode,
      coreInstance: coreInst,
      setStackTop(sp) {
        if (stackPtrGlobal) stackPtrGlobal.value = sp >>> 0;
      },
      clearCache() {
        jitCache.clear();
      },
      stats() {
        return Object.assign({ cacheSize: jitCache.size }, stats);
      },
      // Execute up to maxSteps across Tier-1 & Tier-2 DBT without returning to Go on internal transitions.
      run(cpuPtr, memPtr, profilePtr, arenaPtr, arenaCap, maxSteps) {
        syncViews();
        const startSteps = readU64Num(cpuPtr + OFF_STEPS);
        const targetSteps = startSteps + maxSteps;
        const sentLo = u32[(cpuPtr + OFF_SENTINEL) >>> 2];
        const sentHi = u32[(cpuPtr + OFF_SENTINEL + 4) >>> 2];
        const effProfile = enableDBT ? profilePtr : 0;

        let transitions = 0;
        let zeroProgressHits = 0;
        for (;;) {
          if (++transitions > 50000) {
            return EXIT_STEP_BUDGET;
          }
          syncViews();
          const curSteps = readU64Num(cpuPtr + OFF_STEPS);
          const rem = targetSteps - curSteps;
          if (rem <= 0) {
            return EXIT_STEP_BUDGET;
          }

          const pcLo = u32[(cpuPtr + OFF_PC) >>> 2];
          const pcHi = u32[(cpuPtr + OFF_PC + 4) >>> 2];
          if (pcLo === sentLo && pcHi === sentHi) {
            return EXIT_RET_SENTINEL;
          }

          const pcKey = pcLo + pcHi * 4294967296;
          let jitFn = enableDBT ? jitCache.get(pcKey) : undefined;
          let reason;

          if (jitFn !== undefined) {
            stats.tier2Calls++;
            reason = jitFn(cpuPtr, memPtr, BigInt(rem)) >>> 0;
            syncViews();
            const delta = readU64Num(cpuPtr + OFF_STEPS) - curSteps;
            stats.tier2Steps += delta;
            const afterLo = u32[(cpuPtr + OFF_PC) >>> 2];
            const afterHi = u32[(cpuPtr + OFF_PC + 4) >>> 2];
            if (delta === 0 && afterLo === pcLo && afterHi === pcHi && (reason === EXIT_CONTINUE || reason === EXIT_COMPILED_PC || reason === EXIT_HOT_PC)) {
              jitCache.delete(pcKey);
              coreMark(profilePtr, readU64Big(cpuPtr + OFF_PC), PROF_BLACKLISTED);
              stats.blacklistedBlocks++;
              if (opts.onCompileError) opts.onCompileError(pcKey, 'zero-progress tier2 bailout');
              // Execute in Tier-1 immediately so we make forward progress
              reason = coreRun(cpuPtr, memPtr, 0, BigInt(1)) >>> 0;
              syncViews();
              stats.tier1Steps += readU64Num(cpuPtr + OFF_STEPS) - curSteps;
            }
          } else {
            stats.tier1Calls++;
            reason = coreRun(cpuPtr, memPtr, effProfile, BigInt(rem)) >>> 0;
            syncViews();
            const delta = readU64Num(cpuPtr + OFF_STEPS) - curSteps;
            stats.tier1Steps += delta;
            if (delta === 0 && (reason === EXIT_CONTINUE || reason === EXIT_COMPILED_PC || reason === EXIT_HOT_PC)) {
              if (++zeroProgressHits > 8) {
                coreMark(profilePtr, readU64Big(cpuPtr + OFF_PC), PROF_BLACKLISTED);
                jitCache.delete(pcKey);
                reason = coreRun(cpuPtr, memPtr, 0, BigInt(1)) >>> 0;
                zeroProgressHits = 0;
              }
            } else {
              zeroProgressHits = 0;
            }
          }

          if (reason === EXIT_CONTINUE) {
            continue;
          }
          if (reason === EXIT_COMPILED_PC) {
            if (enableDBT) {
              syncViews();
              const nextLo = u32[(cpuPtr + OFF_PC) >>> 2];
              const nextHi = u32[(cpuPtr + OFF_PC + 4) >>> 2];
              const nextKey = nextLo + nextHi * 4294967296;
              if (!jitCache.has(nextKey)) {
                const nextBig = readU64Big(cpuPtr + OFF_PC);
                compileAndCache(memPtr, profilePtr, arenaPtr, arenaCap, nextKey, nextBig);
              }
            }
            continue;
          }
          if (reason === EXIT_HOT_PC && enableDBT) {
            syncViews();
            const hotLo = u32[(cpuPtr + OFF_PC) >>> 2];
            const hotHi = u32[(cpuPtr + OFF_PC + 4) >>> 2];
            const hotKey = hotLo + hotHi * 4294967296;
            if (!jitCache.has(hotKey)) {
              const hotBig = readU64Big(cpuPtr + OFF_PC);
              compileAndCache(memPtr, profilePtr, arenaPtr, arenaCap, hotKey, hotBig);
            } else {
              coreMark(profilePtr, readU64Big(cpuPtr + OFF_PC), PROF_COMPILED);
            }
            continue;
          }
          return reason;
        }
      },
    };

    global.__wasmanyArm64 = engine;
    return engine;
  }

  global.initWasmAnyArm64Engine = initWasmAnyArm64Engine;
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { initWasmAnyArm64Engine };
  }
})(typeof globalThis !== 'undefined' ? globalThis : self);
