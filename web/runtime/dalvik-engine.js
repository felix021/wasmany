// WasmAny C++ Tier-1 Dalvik Interpreter + Tier-2 Dalvik->Wasm 1.0 DBT Execution Driver.
// Imports Go's exported WebAssembly.Memory (goInst.exports.mem) with zero copies.
// Runs inside Android Web Workers (Browser, Android WebView, iOS WKWebView) or Node.js,
// letting V8 TurboFan / WebKit OMG JIT compile hot Dalvik loops to native machine code.

(function (global) {
  'use strict';

  const EXIT_STEP_BUDGET = 0;
  const EXIT_UNHANDLED   = 1;
  const EXIT_RET_VOID    = 2;
  const EXIT_RET_PRIM    = 3;
  const EXIT_RET_OBJ     = 4;
  const EXIT_HOT_PC      = 5;
  const EXIT_COMPILED_PC = 6;
  const EXIT_CONTINUE    = 7;
  const EXIT_FAULT       = 8;

  const PROF_COMPILED    = 1;
  const PROF_BLACKLISTED = 2;
  const MAX_JIT_BLOCKS   = 4096;

  // Offsets inside WasmAnyDalvikState (must match pkg/cpu/dalvikcpp/dalvik_abi.h)
  const OFF_PC         = 0x1010;
  const OFF_STEPS      = 0x1020;
  const OFF_METHOD_KEY = 0x1028;

  async function initWasmAnyDalvikEngine(goMem, coreWasmUrlOrBytes, options) {
    const opts = options || {};
    const mode = opts.mode || global.__wasmanyDalvikMode || 'dbt';
    if (mode === 'go') {
      const stub = { disabled: true, mode: 'go', stats: () => ({ mode: 'go' }) };
      global.__wasmanyDalvik = stub;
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
    const coreRun = ex.wasmany_dalvik_run;
    const coreCompile = ex.wasmany_dalvik_dbt_compile;
    const coreMark = ex.wasmany_dalvik_profile_mark;
    const stackPtrGlobal = ex.__stack_pointer;

    const dbtImports = {
      env: {
        memory: goMem,
        find_arr: ex.wasmany_dalvik_find_arr,
      },
    };

    const jitCache = new Map();
    const enableDBT = (mode !== 'tier1');

    let cachedBuf = goMem.buffer;
    let u32 = new Uint32Array(cachedBuf);

    function syncViews() {
      if (goMem.buffer !== cachedBuf) {
        cachedBuf = goMem.buffer;
        u32 = new Uint32Array(cachedBuf);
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
      return u32[idx] + u32[idx + 1] * 4294967296;
    }

    function compileAndCache(stPtr, profilePtr, arenaPtr, arenaCap, methodKey, pc, cacheKey) {
      const t0 = typeof performance !== 'undefined' ? performance.now() : 0;
      if (jitCache.size >= MAX_JIT_BLOCKS) {
        jitCache.clear();
        syncViews();
        const profWords = (2048 * 16) >>> 2;
        const pBase = profilePtr >>> 2;
        for (let i = 0; i < profWords; i++) u32[pBase + i] = 0;
        stats.cacheEvictions++;
      }
      const keyBig = (BigInt(methodKey >>> 0) << 32n) | BigInt(pc >>> 0);
      const wasmLen = coreCompile(stPtr, pc >>> 0, arenaPtr, arenaCap, 384) >>> 0;
      if (wasmLen === 0) {
        coreMark(profilePtr, keyBig, PROF_BLACKLISTED);
        stats.blacklistedBlocks++;
        return null;
      }
      try {
        syncViews();
        const slice = new Uint8Array(cachedBuf, arenaPtr, wasmLen);
        const mod = new WebAssembly.Module(slice);
        const inst = new WebAssembly.Instance(mod, dbtImports);
        const fn = inst.exports.run;
        jitCache.set(cacheKey, fn);
        coreMark(profilePtr, keyBig, PROF_COMPILED);
        stats.compiledBlocks++;
        if (t0) stats.compileTimeMs += performance.now() - t0;
        return fn;
      } catch (err) {
        coreMark(profilePtr, keyBig, PROF_BLACKLISTED);
        stats.compileErrors++;
        if (opts.onCompileError) opts.onCompileError(methodKey + '@' + pc, err);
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
      run(stPtr, profilePtr, arenaPtr, arenaCap, maxSteps) {
        syncViews();
        const startSteps = readU64Num(stPtr + OFF_STEPS);
        const targetSteps = startSteps + maxSteps;
        const methodKey = u32[(stPtr + OFF_METHOD_KEY) >>> 2] >>> 0;
        const effProfile = (enableDBT && methodKey !== 0) ? profilePtr : 0;

        for (;;) {
          syncViews();
          const curSteps = readU64Num(stPtr + OFF_STEPS);
          const rem = targetSteps - curSteps;
          if (rem <= 0) {
            return EXIT_STEP_BUDGET;
          }

          const pc = u32[(stPtr + OFF_PC) >>> 2] >>> 0;
          const cacheKey = methodKey * 4294967296 + pc;
          const jitFn = (enableDBT && methodKey !== 0) ? jitCache.get(cacheKey) : undefined;
          let reason;

          if (jitFn !== undefined) {
            stats.tier2Calls++;
            reason = jitFn(stPtr, BigInt(rem)) >>> 0;
            syncViews();
            stats.tier2Steps += readU64Num(stPtr + OFF_STEPS) - curSteps;
          } else {
            stats.tier1Calls++;
            reason = coreRun(stPtr, effProfile, BigInt(rem)) >>> 0;
            syncViews();
            stats.tier1Steps += readU64Num(stPtr + OFF_STEPS) - curSteps;
          }

          if (reason === EXIT_CONTINUE) {
            continue;
          }
          if (reason === EXIT_COMPILED_PC && enableDBT && methodKey !== 0) {
            syncViews();
            const nextPC = u32[(stPtr + OFF_PC) >>> 2] >>> 0;
            const nextKey = methodKey * 4294967296 + nextPC;
            if (!jitCache.has(nextKey)) {
              compileAndCache(stPtr, profilePtr, arenaPtr, arenaCap, methodKey, nextPC, nextKey);
            }
            continue;
          }
          if (reason === EXIT_HOT_PC && enableDBT && methodKey !== 0) {
            syncViews();
            const hotPC = u32[(stPtr + OFF_PC) >>> 2] >>> 0;
            const hotKey = methodKey * 4294967296 + hotPC;
            if (!jitCache.has(hotKey)) {
              compileAndCache(stPtr, profilePtr, arenaPtr, arenaCap, methodKey, hotPC, hotKey);
            } else {
              const keyBig = (BigInt(methodKey) << 32n) | BigInt(hotPC);
              coreMark(profilePtr, keyBig, PROF_COMPILED);
            }
            continue;
          }
          return reason;
        }
      },
    };

    global.__wasmanyDalvik = engine;
    return engine;
  }

  global.initWasmAnyDalvikEngine = initWasmAnyDalvikEngine;
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { initWasmAnyDalvikEngine };
  }
})(typeof globalThis !== 'undefined' ? globalThis : self);
