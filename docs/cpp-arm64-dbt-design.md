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
  2. **Zero external runtime bloat**: keep the C++ Wasm core freestanding (`-nostdlib`, ~25–40 KB gzipped) with zero Emscripten glue and zero memory copying between Go and C++.
  3. **Compliance on unjailbroken iOS**: iOS forbids `PROT_EXEC` on runtime-loaded native code pages (`CS_KILL`), while Apple's `WKWebView` provides a legitimate hardware WebAssembly JIT (WebKit BBQ/OMG). Translating hot ARM64 code into WebAssembly modules lets unjailbroken iPhones execute translated guest loops as real hardware ARM64 machine code.

---

## 2. Two-Tier C++ Execution Architecture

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

## 3. C ABI Data Contract (`pkg/cpu/arm64cpp/arm64_abi.h`)

```c
#pragma once
#include <stdint.h>

enum WasmAnyExitReason : uint32_t {
    EXIT_STEP_BUDGET    = 0,  // Cooperative yield (allows Worker event loop / timer pump)
    EXIT_RET_SENTINEL   = 1,  // PC == sentinel return address
    EXIT_TRAMPOLINE     = 2,  // PC in host trampoline range (>= 0x90000000)
    EXIT_SVC            = 3,  // SVC #imm (Linux / Darwin syscall)
    EXIT_UNHANDLED_INS  = 4,  // Rare / unimplemented SIMD or system instruction -> Go fallback
    EXIT_MEM_MISS       = 5,  // Address outside 3 fast regions (e.g. dynamic mmap) -> Go fallback
    EXIT_HOT_PC         = 6,  // PC hit threshold reached -> request Tier-2 DBT compile
    EXIT_FAULT          = 7,  // Invalid PC or unmapped fault
};

// Aligned 16-byte C struct mapped directly in Go linear memory (no copy).
struct alignas(16) WasmAnyCPUState {
    uint64_t x[31];          // X0..X30
    uint64_t sp;             // Stack pointer
    uint64_t pc;             // Program counter
    uint64_t tpidr;          // TPIDR_EL0 (TLS base)
    uint32_t nzcv;           // Bits 31..28: N, Z, C, V
    uint32_t exit_reason;    // WasmAnyExitReason
    uint32_t last_ins;       // Faulting / unhandled 32-bit instruction word
    uint32_t pad0;
    uint64_t steps;          // Total guest instructions executed
    uint64_t sentinel_pc;    // Stop when PC == sentinel_pc
    uint64_t v_lo[32];       // SIMD V0..V31 low 64 bits
    uint64_t v_hi[32];       // SIMD V0..V31 high 64 bits
    uint64_t excl_addr;      // LL/SC exclusive monitor address (LDAXR/STLXR)
    uint64_t excl_val;       // LL/SC exclusive monitor value
};

// Flat 3-region memory descriptor passed on every Tier-1 / Tier-2 entry.
// Covers >99.5% of guest loads/stores with 3 unsigned range checks.
struct WasmAnyMemMap {
    uint64_t img_base;       // Guest virtual base of mapped binary image
    uint32_t img_ptr;        // Offset in linear memory (Go &image[0])
    uint32_t img_len;

    uint64_t heap_base;      // Guest virtual base of heap
    uint32_t heap_ptr;       // Offset in linear memory (Go &heapData[0])
    uint32_t heap_len;

    uint64_t stack_base;     // Guest virtual base of current thread stack
    uint32_t stack_ptr;      // Offset in linear memory (Go &stackData[0])
    uint32_t stack_len;

    uint64_t tramp_base;     // Host trampoline threshold (e.g. 0x90000000)
};
```

### Exported C++ Functions

```c
// Tier 1: run up to max_steps instructions; returns WasmAnyExitReason.
uint32_t wasmany_arm64_run(
    uint32_t cpu_ptr,
    uint32_t mem_ptr,
    uint32_t profile_ptr,    // Hotness hash table in Go scratch arena
    uint64_t max_steps
);

// Tier 2: translate hot ARM64 CFG starting at start_pc into a WebAssembly 1.0 module
// written into [out_wasm_ptr .. out_wasm_ptr + out_cap).
// Returns emitted byte length (0 if block is not translatable).
uint32_t wasmany_dbt_compile(
    uint32_t mem_ptr,
    uint64_t start_pc,
    uint32_t out_wasm_ptr,
    uint32_t out_cap,
    uint32_t max_insns       // e.g. 256 instructions / up to 32 basic blocks
);
```

---

## 4. Tier-2 ARM64 → WebAssembly DBT Design (`dbt_wasm.cpp`)

### 4.1 Hot-Block & Intra-Function Loop Discovery (CFG Builder)

Straight-line basic-block JITs lose most of their speedup to Go↔JS↔Wasm call overhead on tight loops (e.g. 6-instruction `memcpy` or 30-instruction `inflate` loops). Tier-2 MUST translate **whole hot loops / intra-function CFGs**:

1. Starting from `start_pc`, perform bounded BFS/DFS over ARM64 instructions inside the same executable image (`img_base <= pc < img_base + img_len`) up to `MAX_BLOCKS = 32` / `MAX_INSNS = 256`:
   - Follow direct intra-region targets of `B`, `B.cond`, `CBZ`, `CBNZ`, `TBZ`, `TBNZ`.
   - Treat `BL`, `BLR`, `BR`, `RET`, `SVC`, trampoline targets, and unsupported instructions as **CFG exits** (writing updated PC + dirty registers back to `WasmAnyCPUState` and returning `EXIT_*`).
2. Assign each discovered block a dense index `0 .. N-1` (with block `0` = `start_pc`).
3. Emit a structured Wasm irreducible-CFG loop dispatcher using a `$block_idx` `i32` local + `loop` + nested `block`s + `br_table`:
   - When a loop back-edge jumps from block `k` back to block `j` inside the same CFG, it executes **zero host calls**—just sets `$block_idx = j`, increments `$steps`, checks `$steps < $budget`, and branches to the Wasm `loop` header!
   - When a branch exits the CFG, it stores dirty locals back to `cpu_ptr`, writes `cpu->pc = target_pc`, updates `cpu->steps += $steps`, and returns!

### 4.2 Register & Flag Allocation

- **Wasm locals**:
  - Scan the CFG once to compute `live_in` / `dirty` bitmasks over `X0..X30` and `SP`.
  - Only load registers actually read/written in the CFG into Wasm `i64` locals on entry, and only store `dirty` registers back on exit! (Huge win for small 10–40 instruction loops that only touch 5–8 registers.)
  - Keep `WasmAnyMemMap` base/ptr/len constants as Wasm `i64`/`i32` locals (or immediate constants when compiling a region whose slices are pinned, with a fast generation check).
- **Flags (`NZCV`)**:
  - Maintain a 32-bit Wasm local `$nzcv` (only materialized when an instruction in the CFG actually sets flags `ADDS`/`SUBS`/`ANDS`/`CMP`/`CMN`/`TST`/`CCMP` and another instruction reads flags `B.cond`/`CSEL`/`CSINC`/`CSINV`/`CSNEG`/`ADC`/`SBC`).
  - Optimize the ultra-common fused `CMP + B.cond` and `SUBS + B.cond` patterns directly into native Wasm `i64.eq` / `i64.lt_u` / `i64.lt_s` / `i64.ge_u` / `i64.ge_s` without even computing `NZCV` bits when flags are dead after the branch!

### 4.3 Instruction Translation Coverage (Priority Order)

| Group | Instructions | Wasm Mapping |
|---|---|---|
| **Integer ALU (64 & 32-bit)** | `ADD`/`SUB`/`ADDS`/`SUBS` (imm, shifted reg, extended reg), `AND`/`ORR`/`EOR`/`BIC`/`ORN`/`EON`/`ANDS`, `MOVZ`/`MOVN`/`MOVK`, `ADRP`/`ADR` | Direct `i64.add`/`sub`/`and`/`or`/`xor`/`shl`/`shr_u`/`shr_s` (+ `0xffffffff` mask for 32-bit W-ops) |
| **Shifts, Bitfields & Multiply/Div** | `LSLV`/`LSRV`/`ASRV`/`RORV`, `UBFM`/`SBFM`/`BFM`, `EXTR`, `MADD`/`MSUB`/`MUL`/`SMULL`/`UMULL`/`UDIV`/`SDIV`, `CLZ`/`RBIT`/`REV`/`REV16`/`REV32` | Native `i64.rotr`/`clz`/`mul`/`div_u`/`div_s` + inline bitfield helpers |
| **Branches & Conditionals** | `B`, `B.cond`, `CBZ`, `CBNZ`, `TBZ`, `TBNZ`, `CSEL`/`CSINC`/`CSINV`/`CSNEG`, `CCMP`/`CCMN` | Structured `br_table` / `if` / `select` |
| **Memory Load/Store** | `LDR`/`STR`, `LDRB`/`STRB`, `LDRH`/`STRH`, `LDRW`/`STRW`, `LDRSW`/`LDRSB`/`LDRSH` (unsigned imm, pre/post-index, reg offset), `LDP`/`STP` | Inline 3-region range check (`heap` -> `stack` -> `image`) + direct `i64.load`/`i64.store`/`i32.load8_u`/etc. on imported `env.memory`; miss bails out cleanly with `EXIT_MEM_MISS` |
| **Cooperative Yield** | Loop back-edge step counter | `if ($steps >= $budget) { flush; return EXIT_STEP_BUDGET; }` — guarantees Worker `onmessage`/`WebSocket` never starves |

### 4.4 Code Cache & Invalidation

- Host JS maintains `jitCache: Map<BigInt, { fn, gen }>` (bounded to e.g. 2048 compiled CFGs with FIFO/LRU eviction).
- On guest `munmap` / dynamic code reload / `mprotect`, increment a `codeGen` counter and clear affected PCs (or flush `jitCache`).
- Compilation threshold: `HOT_THRESHOLD = 64` hits (avoids wasting compile time on cold one-shot init code, immediately JIT-compiles every real loop).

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
- `web/runtime/arm64_core.wasm` (+ `.gz`) — Prebuilt freestanding C++ Wasm module (~30 KB gzipped)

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
