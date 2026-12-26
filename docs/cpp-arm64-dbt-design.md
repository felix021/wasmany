# C++ Native ARM64 Execution Engine & Dynamic Binary Translator (DBT) Design

## 1. Motivation & Baseline

WasmAny currently executes guest ARM64 binaries (iOS Mach-O `.ipa` and Android `lib/arm64-v8a/*.so` ELF) via a pure-Go AArch64 interpreter (`pkg/ios/arm64/cpu.go`) compiled to WebAssembly (`GOOS=js GOARCH=wasm`).

- **Current baseline**: ~9–10 MIPS in Chromium V8 (e.g., unpacking/decrypting a ~5 MB native asset bundle executing ~185M ARM64 instructions takes ~20s).
- **Bottlenecks in Go-Wasm**:
  1. Go runtime GC safepoint checks and slice bounds checks inside the hot fetch-decode-execute loop.
  2. Per-instruction virtual-address dispatch and switch-based decoding on every loop iteration.
  3. Lack of native JIT compilation of hot guest loops (e.g., `flate2`/`zlib` inflate, `sha2`, `chacha20`, `aes-gcm`, `memcpy`, `html5ever`, `serde_json`).
- **Design goals**:
  1. **Cross-platform extreme performance** across **Desktop Browser + unjailbroken iOS (`WKWebView`) + Android (`WebView`) + Native CLI**, targeting **5×–20× speedup** on compute-heavy workloads (e.g., heavy native cold-start workloads from ~20s down to **1.5–4s**).
  2. **Zero external runtime bloat**: keep the C++ Wasm core freestanding (`-nostdlib`, ~72 KB gzipped) with zero Emscripten glue and zero memory copying between Go and C++.
  3. **Compliance on unjailbroken iOS**: iOS forbids `PROT_EXEC` on runtime-loaded native code pages (`CS_KILL`), while Apple's `WKWebView` provides a legitimate hardware WebAssembly JIT (WebKit BBQ/OMG). Translating hot ARM64 code into WebAssembly modules lets unjailbroken iPhones execute translated guest loops as real hardware ARM64 machine code.

---

## 2. Two-Tier C++ Execution Architecture

Sections 3, 4 and 7 describe the engine as implemented. The diagram gives the original outline.

```
┌────────────────────────────────────────────────────────────────────────────┐
│  Shared Linear Memory (Go's WebAssembly.Memory = goInst.exports.mem)       │
│  ┌─────────────────────┐ ┌─────────────────────┐ ┌──────────────────────┐ │
│  │ WasmAnyCPUState     │ │ Guest RAM Regions   │ │ Scratch Arena (256KB)│ │
│  │ X[31], SP, PC, NZCV │ │ image / heap / stack│ │ DBT emit buf + hot   │ │
│  │ V[32], TPIDR, steps │ │ (pinned Go slices)  │ │ PC profile table     │ │
│  └──────────▲──────────┘ └──────────▲──────────┘ └───────────▲──────────┘ │
└─────────────┼───────────────────────┼────────────────────────┼────────────┘
              │ Zero-copy imported    │ Zero-copy              │ Zero-copy
              │ env.memory            │ direct pointers        │ arena
              ▼                       ▼                        ▼
┌────────────────────────────────────────────────────────────────────────────┐
│  Tier 1: C++ Freestanding ARM64 Interpreter (pkg/cpu/arm64cpp/)            │
│    • Wasm target: clang++ --target=wasm32 -O3 -nostdlib                    │
│      -Wl,--no-entry -Wl,--import-memory -> web/runtime/arm64_core.wasm     │
│    • Native target: cgo (-O3) with computed-goto threaded dispatch         │
│    • Executes full scalar ARM64 + FP + hot ASIMD without returning to Go   │
│    • Exits to Go only on trampolines (>=0x90000000), SVC, unhandled ins,   │
│      step budget yield, or hot-block compilation trigger                   │
└────────────────────────────────────┬───────────────────────────────────────┘
                                     │ Hot PC (hit_count >= 64)
                                     ▼
┌────────────────────────────────────────────────────────────────────────────┐
│  Tier 2: C++ ARM64 -> WebAssembly Dynamic Binary Translator (dbt_wasm.cpp) │
│    • Pure C++ CFG scanner + WebAssembly 1.0 binary emitter (zero deps)     │
│    • Translates hot basic blocks & intra-function LOOPS into compact       │
│      WebAssembly modules in the scratch arena                              │
│    • JS host instantiates WebAssembly.Module importing goInst.exports.mem  │
│      -> V8 Liftoff/TurboFan & WebKit BBQ/OMG JIT emit real machine code!   │
│    • Keeps ARM64 X0..X30, SP, NZCV in Wasm locals (= hardware registers)   │
└────────────────────────────────────────────────────────────────────────────┘
```

### 2.1 Zero-Copy Shared `WebAssembly.Memory` Contract

In Go's `wasm_exec.js`, the Go Wasm module exports its linear memory as `result.instance.exports.mem`.

1. **Worker initialization (`web/worker.js`)**:
   - Store `globalThis.__wasmanyGoMem = result.instance.exports.mem`.
   - Instantiate `arm64_core.wasm` with `{ env: { memory: globalThis.__wasmanyGoMem } }`.
   - Go's GC is non-moving; once `image`, `heapData`, and `stackData` slices are allocated (and before any resize), their `uintptr(unsafe.Pointer(&slice[0]))` offsets are exact byte offsets inside `env.memory`.
   - If Go triggers `memory.grow`, every Wasm module sharing `env.memory` automatically observes the grown linear memory without re-instantiation.
2. **Preventing Static Data / Stack Collisions**:
   - `arm64_core.wasm` MUST have **zero mutable static globals** and **zero static `.data`/`.bss` segments** (or pass a Go-allocated 256 KB aligned scratch arena `arenaPtr` + stack top to every entry point).
   - Verify with `llvm-objdump` / Wasm section inspection during build that `arm64_core.wasm` contains no conflicting data segments overlapping Go's linear memory.

---

## 3. C ABI Data Contract

`pkg/cpu/arm64cpp/arm64_abi.h` is the only definition of the shared structures. `types.go` mirrors it, `dbt_test.go` checks the offsets, and `arm64-engine.js` repeats the few offsets it reads.

- `WasmAnyCPUState`: X0–X30, SP, PC, TPIDR, NZCV, the exclusive monitor, the step count, and a one-entry software TLB. V0–V31 are stored as 32 contiguous 128-bit values, so that one `v128.load` reads a register.
- `WasmAnyMemMap`: image, first heap segment, stack, further heap segments, up to 256 other regions, and `space_id`, which identifies the guest address space.
- `WasmAnyProfileSlot`: a two-way table that counts arrivals at a PC and, once the PC is compiled, holds its function table index. A slot is valid only while its epoch matches.

| Export | Purpose |
|---|---|
| `wasmany_arm64_exec` | Runs both tiers until the host has work to do |
| `wasmany_arm64_run` | Tier-1 only |
| `wasmany_exec_one` | Runs one instruction in Tier-1 on behalf of a compiled region |
| `wasmany_dbt_compile` | Translates the region at a PC into a Wasm module |
| `wasmany_profile_mark` | Records a compiled or rejected PC |
| `wasmany_tlb_refill` | Points the software TLB at the region holding an address |

---

## 4. Tier-2 ARM64 → WebAssembly DBT

### 4.1 Dispatch

Compiled regions live in the core module's function table. `wasmany_arm64_exec` looks up the PC and calls the region with `call_indirect`, so moving between regions, or between a region and Tier-1, never passes through JavaScript. The driver returns to JavaScript only to compile a hot PC or handle `IC IVAU`, and to Go only for traps, `SVC`, unsupported instructions, faults and the step budget.

### 4.2 Regions

- A region holds up to 512 instructions in 64 blocks. Blocks are found by following direct branches from the hot PC.
- Direct calls to small functions (up to 96 instructions, 12 per region) are translated into the caller's region. `RET` compares the guest return address with the expected one, so a guest that changes X30 still goes to the right place.
- A region has up to 13 entry points, including the return addresses of calls it does not inline.
- An instruction the translator does not know is run by `wasmany_exec_one`. Only the registers its operand fields can name are written back and reloaded. One such instruction no longer keeps a whole loop out of Tier-2.

### 4.3 Registers and flags

- General registers used by the region are `i64` locals. V registers are `v128` locals, and NEON maps to Wasm SIMD where the semantics match.
- NZCV is computed only where it is live. Compare-and-branch pairs become one Wasm comparison.
- Fused multiply-add on singles computes the product in double and corrects the rounding on a rarely taken branch. Doubles use an exact helper.

### 4.4 Memory

Each access checks the first heap segment, then the stack (stack first for SP-relative code), then the software TLB, and only then calls a helper. The TLB covers globals, later heap segments and mapped files. Limits leave 16 readable bytes, so one comparison covers every access size.

### 4.5 Invalidation

Compiled code belongs to an address space (`mem.Memory.ID`). It is dropped when:

- the guest unmaps or replaces memory it was translated from (`mem.Memory.TakeUnmapped`), or
- the guest executes `IC IVAU` on a line it was translated from.

Dropping code gives the space a new epoch, which empties its part of the profile table at once. A guest that rewrites code without `IC IVAU` is not detected. Real hardware does not guarantee that case either.

---

## 5. Optional Phase 3 (Android-Only Native Direct Execution)

While the C++ Tier-1 + ARM64→Wasm Tier-2 DBT works identically across **Browser + unjailbroken iOS + Android**, Android hosts additionally permit `mprotect(PROT_READ | PROT_EXEC)`. As a future Android-specific acceleration path (`mobile/android/`):
- Map iOS Mach-O `__TEXT` or Android ELF `.so` directly into native ARM64 memory on the Android device.
- Bind external symbols / `objc_msgSend` / JNI stubs directly to C++/Go host shims.
- Rewrite inline `SVC #0x80` instructions (or intercept via `seccomp-bpf` `SIGSYS`) to dispatch Darwin syscalls to WasmAny's VFS/network layer.

---

## 6. Implementation & Verification Plan

### Directory Layout
- `pkg/cpu/arm64cpp/arm64_abi.h` — Shared C ABI structs (`WasmAnyCPUState`, `WasmAnyMemMap`, exit codes)
- `pkg/cpu/arm64cpp/arm64_interp.cpp` — Tier-1 freestanding C++ ARM64 interpreter (Wasm + native cgo)
- `pkg/cpu/arm64cpp/wasm_emit.h` — Zero-dependency WebAssembly 1.0 binary encoder
- `pkg/cpu/arm64cpp/arm64_dbt.cpp` — Tier-2 CFG builder + ARM64 → Wasm DBT compiler
- `pkg/cpu/arm64cpp/bridge_wasm.go` (`//go:build js && wasm`) — Zero-copy Go ↔ `arm64_core.wasm` + JS `WebAssembly.Module` DBT cache bridge
- `pkg/cpu/arm64cpp/bridge_cgo.go` (`//go:build !js && cgo`) — Native C++ Tier-1 bridge for CLI & differential tests
- `web/runtime/arm64_core.wasm` (+ `.gz`) — Prebuilt freestanding C++ Wasm module (~72 KB gzipped)

### Phased Rollout & Acceptance Criteria

1. **Phase 1 — C++ Tier-1 Interpreter + Differential Lockstep Testing**
   - Implement `arm64_abi.h` + `arm64_interp.cpp` + `bridge_cgo.go` + `bridge_wasm.go`.
   - Build lockstep differential test suite comparing Go `pkg/ios/arm64` vs C++ Tier-1 register-by-register (`X0..X30, SP, PC, NZCV, V0..V31`) across synthetic instruction tests and real ARM64 binary workloads.
   - Acceptance: 0 register/memory divergences, measurable 2×–4× speedup on Tier-1 alone.

2. **Phase 2 — C++ ARM64 → Wasm DBT (Straight-Line Blocks)**
   - Implement `wasm_emit.h` and single-block translation in `arm64_dbt.cpp`.
   - Validate every emitted Wasm module passes `WebAssembly.validate()` in Chromium V8 and matches Tier-1 state identically.

3. **Phase 3 — Intra-Function Loop CFGs + Fused `CMP+B.cond` + Inline 3-Region Memory**
   - Add CFG discovery (`br_table` loop dispatcher), register liveness pruning, fused compare-branch, and step-budget back-edge yield.
   - Benchmark in headless Chrome:
     - Compute-heavy native workloads (crypto/compression/SQLite/layout): **5×–20×** over Go-Wasm baseline.
     - Full network/IPC regression across real `.apk` and `.ipa` apps with 0 errors.

4. **Phase 4 — Cross-Platform Packaging**
   - Update `Makefile`, `mobile/android/build.sh`, and `mobile/ios/build.sh` to bundle `arm64_core.wasm.gz` alongside `wasmany.wasm.gz`.
   - Verify `make all`, `make test`, `make build-android`, and `make build-ios` all pass cleanly.

---

## 7. Performance and the Path to 10×

### 7.1 Results

Throughput in MIPS under Node 24 on an Apple M3, median of five interleaved runs. "Near" keeps the data in the first 4 MiB heap segment. "Far" puts it in a later one, as in any app with a larger heap. The kernels are small C programs, not apps.

| Kernel | Near: v0.6.10 | Near: v0.6.11 | Far: v0.6.10 | Far: v0.6.11 |
|---|---:|---:|---:|---:|
| Tight integer loop | 4833 | 3976 | 1850 | 1985 |
| Recursive Fibonacci | 101 | 1801 | 92 | 1942 |
| Leaf calls | 48 | 1962 | 48 | 3884 |
| Virtual calls | 59 | 482 | 46 | 548 |
| Hash | 4889 | 4546 | 1567 | 4431 |
| Globals | 423 | 1487 | 417 | 2151 |
| Quicksort | 361 | 1711 | 265 | 1628 |
| Bytecode interpreter | 1990 | 3983 | 1491 | 4033 |
| NEON | 36 | 4163 | 34 | 4737 |
| Float | 68 | 546 | 57 | 576 |
| **Geometric mean of speedups** | | **6.5×** | | **9.7×** |

Single runs vary by up to a factor of two or more on some kernels. For v0.6.12, measured with paired runs, see [the results](cpp-arm64-dbt-results-v0.6.12.md#8-性能). Those runs do not show the slower tight loop of this table: it is as fast as in v0.6.10 or faster.

### 7.2 Remaining steps

The kernels do not measure calls into Go, which real apps make constantly (`BenchmarkHostCall` does). The proposed order is:

1. **Host calls.** Done for memory and string functions and for ARC functions without an effect: they run inside the core (`run_host_leaf`). Still open are `objc_msgSend`, `objc_retain`/`release` on real objects, and `malloc`/`free`; [the v0.6.12 results](cpp-arm64-dbt-results-v0.6.12.md#4-go-调用边界) say what each would need.
2. **Indirect calls.** Done for small targets: each `BLR`/`BR` site inlines up to four targets it has seen and goes back to the shared lookup when there are too many ([the v0.6.13 results](cpp-arm64-dbt-results-v0.6.13.md#1-虚调用多态内联缓存) describe the policy). Still open are direct calls to targets too large to inline, a jump table for 5 to 16 targets, and learning again after a site became megamorphic.
3. **Compile cost.** Compile larger regions asynchronously while Tier-1 continues, and keep translated modules in IndexedDB keyed by code hash.
4. **Tight loops.** Count steps once per loop entry when the trip count is known.
5. **ArkTS.** Shrink the 72-byte values and 18 KB frames, then add inline caches for property access.

Measure each step on real apps (cold start and frame time) as well as on the kernels.

### 7.3 Known gaps in the instruction set

- `FPSR` flags raised before the guest first reads or writes `FPSR` (or calls a `<fenv.h>` flag function) are lost. From then on the C++ core tracks them, and Tier-2 compiles floating point with a check per instruction: one that may raise a new flag, or that runs under a non-default rounding or flushing mode, is executed by Tier-1.
- Pointer authentication never signs, and a failed authentication is never reported.
- By default, reads of unmapped memory return zero and writes to it are dropped. `WASMANY_FAULT_MODE=audit` (or `globalThis.__wasmanyFaultMode` in a browser) records such accesses, and `strict` raises a fault at the instruction. Neither mode covers library functions implemented in Go or the Go interpreter.
- The Go interpreter, which runs only where the C++ core is missing, ignores `FPCR`, does not reproduce NaN payloads, and lacks FP16, FCMA, FP16FML, FRINTTS, I8MM and BF16. The runtimes advertise none of these to guests. `goGaps` in `hwvectors_test.go` is the full list, and the test fails if anything else is missing.

### 7.4 Tests

- `hwvectors_test.go` compares every engine with results recorded on an Apple M3 (`testdata/hwvectors.c` regenerates them).
- `TestHardwareFloatingPoint` does the same for NaN bits, `FPCR` modes, `FPSR` flags and BF16 (`testdata/fpvectors.bin`). The bits are compared exactly.
- `TestHostLeaves` compares the functions inside the core with the Go handlers on random operands.
- `TestSampleAPK` and `TestSampleIPA` boot an app given by path, to compare engines on real programs.
- `engine_ic_test.go` tests the inline caches with 1 to many targets per site, growth and invalidation. `fault_test.go` checks that both tiers report the same bad accesses.
- `engine_tiers_test.go` compares Tier-1 with Tier-2 on compiled C and on random loops, and tests invalidation.
- `web/tests/go_js_engine_exec.cjs` runs the Go tests as js/wasm with the C++ core attached, as the browser does.
