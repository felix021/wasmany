// WasmAny C++ Tier-1 ARM64 Interpreter + Tier-2 ARM64->Wasm DBT host driver.
// Imports Go's exported WebAssembly.Memory (goInst.exports.mem) with zero copies.
// Runs entirely inside Web Worker (Desktop Browser, Android WebView, unjailbroken iOS WKWebView)
// or Node.js, letting V8 TurboFan / WebKit OMG JIT compile hot ARM64 regions to native machine code.
//
// Dispatch between Tier-1 and compiled regions happens inside arm64_core.wasm
// (wasmany_arm64_exec) through its function table. This file only compiles hot
// regions, installs them, and drops them when their guest code goes away.

(function (global) {
  'use strict';

  const EXIT_STEP_BUDGET = 0;
  const EXIT_HOT_PC      = 6;
  const EXIT_IC_IVAU     = 10;
  const EXIT_RARE_FP     = 11;
  const EXIT_IC_GROW     = 13;
  const DBT_RARE_FP_INLINE = 1;
  const DBT_NO_IC_LEARN    = 2;
  const DBT_PRECISE_FP     = 4;
  const MAX_REGION_VERSIONS = 8; // after that a region keeps the inline caches it has

  const PROF_COMPILED    = 1;
  const PROF_BLACKLISTED = 2;
  const MAX_REGIONS      = 8192;
  const MAX_SPACES       = 128; // two for each guest address space

  // Must match pkg/cpu/arm64cpp/arm64_abi.h
  const OFF_PC       = 0x100;
  const OFF_LAST_INS = 0x118;
  const OFF_STEPS    = 0x120;
  const OFF_T2_STEPS = 0x350;
  const OFF_T2_CALLS = 0x358;
  const OFF_FP_MODE  = 0x388;
  const OFF_SPACE_ID   = 9032; // in WasmAnyMemMap
  const OFF_FAULT_MODE = 9048;
  const MAX_ENTRIES  = 13;
  const META_BYTES   = 8 * (MAX_ENTRIES + 3);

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
    const coreExec = ex.wasmany_arm64_exec;
    const coreCompile = ex.wasmany_dbt_compile;
    const coreMark = ex.wasmany_profile_mark;
    const table = ex.__indirect_function_table;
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
        refill: ex.wasmany_tlb_refill,
        exc: ex.wasmany_exec_one,
        fma: ex.wasmany_fma64,
      },
    };

    // Compiled code belongs to one guest address space: HarmonyOS native modules
    // each map their own image at the same address. An epoch names one generation
    // of one space's code; profile slots of any other epoch are ignored. Guests that
    // read FPSR or set FPCR run other translations, kept as a space of their own.
    const spaces = new Map(); // 2 * space id + (precise floating point) -> { epoch, entries: Map(pc -> table index), regions, lo, hi, flags for the compiler }
    const freeSlots = [];
    let nextEpoch = 1;
    let regionCount = 0;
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
      tier2Calls: 0,
      tier1Steps: 0,
      tier2Steps: 0,
      compiledBlocks: 0,
      blacklistedBlocks: 0,
      compileErrors: 0,
      compileTimeMs: 0,
      compiledBytes: 0,
      cacheEvictions: 0,
      invalidations: 0,
      icRecompiles: 0,
    };

    function readU64(byteOff) { // exact for guest addresses and step counts (< 2^53)
      const idx = byteOff >>> 2;
      return u32[idx] + u32[idx + 1] * 4294967296;
    }

    function getSpace(guestId, precise) {
      const id = 2 * guestId + precise;
      let space = spaces.get(id);
      if (space === undefined) {
        if (spaces.size >= MAX_SPACES) {
          const oldest = spaces.keys().next().value;
          flushSpace(spaces.get(oldest));
          spaces.delete(oldest);
        }
        space = { epoch: nextEpoch++, entries: new Map(), regions: [], lo: Infinity, hi: 0, flags: precise ? DBT_PRECISE_FP : 0, faultMode: 0 };
        spaces.set(id, space);
      }
      return space;
    }

    function flushSpace(space) {
      for (const region of space.regions) {
        table.set(region.slot, null);
        freeSlots.push(region.slot);
      }
      regionCount -= space.regions.length;
      space.epoch = nextEpoch++;
      space.entries.clear();
      space.regions = [];
      space.lo = Infinity;
      space.hi = 0;
    }

    function invalidateRange(space, lo, hi) {
      if (hi <= space.lo || lo >= space.hi) return;
      if (space.regions.some((r) => lo < r.hi && hi > r.lo)) {
        flushSpace(space);
        stats.invalidations++;
      }
    }

    function compileHot(space, memPtr, profilePtr, arenaPtr, arenaCap, pc) {
      const known = space.entries.get(pc);
      if (known !== undefined) { // evicted from the profile table, still compiled
        coreMark(profilePtr, space.epoch, BigInt(pc), PROF_COMPILED, known);
        return;
      }
      const t0 = typeof performance !== 'undefined' ? performance.now() : 0;
      if (regionCount >= MAX_REGIONS) {
        for (const s of spaces.values()) flushSpace(s);
        stats.cacheEvictions++;
      }
      if (!translate(space, memPtr, profilePtr, arenaPtr, arenaCap, pc, null)) {
        coreMark(profilePtr, space.epoch, BigInt(pc), PROF_BLACKLISTED, 0);
        stats.blacklistedBlocks++;
      }
      if (t0) stats.compileTimeMs += performance.now() - t0;
    }

    // An indirect branch of a region keeps reaching targets the region has no code for:
    // translate it again with the inline caches the profile has now.
    function growRegion(space, memPtr, profilePtr, arenaPtr, arenaCap, slot) {
      const old = space.regions.find((r) => r.slot === slot);
      if (old === undefined || old.fixed) return;
      const t0 = typeof performance !== 'undefined' ? performance.now() : 0;
      if (translate(space, memPtr, profilePtr, arenaPtr, arenaCap, old.pc, old)) stats.icRecompiles++;
      else old.fixed = true;
      if (t0) stats.compileTimeMs += performance.now() - t0;
    }

    function dropRegion(space, profilePtr, region) {
      for (const [entry, slot] of space.entries) {
        if (slot !== region.slot) continue;
        space.entries.delete(entry);
        coreMark(profilePtr, space.epoch, BigInt(entry), 0, 0);
      }
      space.regions.splice(space.regions.indexOf(region), 1);
      table.set(region.slot, null);
      freeSlots.push(region.slot);
      regionCount--;
    }

    // Compiles the region at pc and installs it, in place of `old` if given.
    function translate(space, memPtr, profilePtr, arenaPtr, arenaCap, pc, old) {
      const version = old ? old.version + 1 : 0;
      const flags = space.flags | (version >= MAX_REGION_VERSIONS ? DBT_NO_IC_LEARN : 0);
      const wasmLen = coreCompile(memPtr, BigInt(pc), arenaPtr, arenaCap, 512, flags, profilePtr, space.epoch) >>> 0;
      if (wasmLen === 0) return false;
      try {
        syncViews();
        const mod = new WebAssembly.Module(new Uint8Array(cachedBuf, arenaPtr, wasmLen));
        const fn = new WebAssembly.Instance(mod, dbtImports).exports.run;
        if (old) dropRegion(space, profilePtr, old);
        const slot = freeSlots.length ? freeSlots.pop() : table.grow(1);
        table.set(slot, fn);
        const meta = arenaPtr + arenaCap - META_BYTES;
        const region = { slot, pc, version, fixed: false, lo: readU64(meta + 8 * (MAX_ENTRIES + 1)), hi: readU64(meta + 8 * (MAX_ENTRIES + 2)) };
        space.regions.push(region);
        space.lo = Math.min(space.lo, region.lo);
        space.hi = Math.max(space.hi, region.hi);
        regionCount++;
        for (let i = readU64(meta); i > 0; i--) {
          const entry = readU64(meta + 8 * i);
          if (space.entries.has(entry)) continue;
          space.entries.set(entry, slot);
          coreMark(profilePtr, space.epoch, BigInt(entry), PROF_COMPILED, slot);
        }
        stats.compiledBlocks++;
        stats.compiledBytes += wasmLen;
        return true;
      } catch (err) {
        stats.compileErrors++;
        if (opts.onCompileError) opts.onCompileError(pc, err);
        return false;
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
        for (const space of spaces.values()) flushSpace(space);
      },
      // Guest memory [lo, hi) of an address space was unmapped or replaced.
      invalidate(spaceId, lo, hi) {
        for (const id of [2 * spaceId, 2 * spaceId + 1]) {
          const space = spaces.get(id);
          if (space !== undefined) invalidateRange(space, lo, hi);
        }
      },
      stats() {
        return Object.assign({ cacheSize: regionCount }, stats);
      },
      // Returns run() bound to six uint32 arguments at argsPtr in linear memory. Passing
      // them through syscall/js would cost Go more than the rest of a short call.
      bindRun(argsPtr) {
        const i = argsPtr >>> 2;
        return () => {
          syncViews();
          return engine.run(u32[i], u32[i + 1], u32[i + 2], u32[i + 3], u32[i + 4], u32[i + 5]);
        };
      },
      // Execute up to maxSteps across Tier-1 & Tier-2 without returning to Go on internal transitions.
      run(cpuPtr, memPtr, profilePtr, arenaPtr, arenaCap, maxSteps) {
        syncViews();
        const startSteps = readU64(cpuPtr + OFF_STEPS);
        if (!enableDBT) {
          const reason = coreRun(cpuPtr, memPtr, 0, BigInt(maxSteps)) >>> 0;
          syncViews();
          stats.tier1Steps += readU64(cpuPtr + OFF_STEPS) - startSteps;
          return reason;
        }
        const spaceId = u32[(memPtr + OFF_SPACE_ID) >>> 2];
        const both = [getSpace(spaceId, 0), getSpace(spaceId, 1)];
        const faultMode = u32[(memPtr + OFF_FAULT_MODE) >>> 2];
        for (const space of both) {
          if (space.faultMode !== faultMode) { // compiled code depends on it
            flushSpace(space);
            space.faultMode = faultMode;
          }
        }
        const t2Steps = readU64(cpuPtr + OFF_T2_STEPS);
        const t2Calls = readU64(cpuPtr + OFF_T2_CALLS);
        let left = maxSteps;
        let reason = EXIT_STEP_BUDGET;
        while (left > 0) {
          reason = coreExec(cpuPtr, memPtr, profilePtr, both[0].epoch, both[1].epoch, BigInt(left)) >>> 0;
          const space = both[u32[(cpuPtr + OFF_FP_MODE) >>> 2] ? 1 : 0];
          if (reason === EXIT_HOT_PC) {
            compileHot(space, memPtr, profilePtr, arenaPtr, arenaCap, readU64(cpuPtr + OFF_PC));
          } else if (reason === EXIT_IC_GROW) {
            growRegion(space, memPtr, profilePtr, arenaPtr, arenaCap, u32[(cpuPtr + OFF_LAST_INS) >>> 2]);
          } else if (reason === EXIT_IC_IVAU) {
            const rt = u32[(cpuPtr + OFF_LAST_INS) >>> 2] & 31;
            const line = rt === 31 ? 0 : readU64(cpuPtr + rt * 8) - (u32[(cpuPtr + rt * 8) >>> 2] & 63);
            for (const s of both) invalidateRange(s, line, line + 64);
          } else if (reason === EXIT_RARE_FP) {
            if (space.flags !== DBT_RARE_FP_INLINE) {
              space.flags = DBT_RARE_FP_INLINE;
              flushSpace(space);
            }
          } else {
            break;
          }
          reason = EXIT_STEP_BUDGET;
          left = startSteps + maxSteps - readU64(cpuPtr + OFF_STEPS);
        }
        const inTier2 = readU64(cpuPtr + OFF_T2_STEPS) - t2Steps;
        stats.tier2Steps += inTier2;
        stats.tier1Steps += readU64(cpuPtr + OFF_STEPS) - startSteps - inTier2;
        stats.tier2Calls += readU64(cpuPtr + OFF_T2_CALLS) - t2Calls;
        return reason;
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
