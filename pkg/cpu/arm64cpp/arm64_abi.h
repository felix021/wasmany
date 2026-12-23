#pragma once
#include <stdint.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

// Exit codes returned by Tier-1 interpreter and Tier-2 DBT blocks.
enum WasmAnyExitReason {
    WASMANY_EXIT_STEP_BUDGET   = 0,  // Cooperative yield (max_steps reached)
    WASMANY_EXIT_RET_SENTINEL  = 1,  // PC == sentinel_pc
    WASMANY_EXIT_TRAMPOLINE    = 2,  // PC >= tramp_base (host symbol / ObjC / JNI trap)
    WASMANY_EXIT_SVC           = 3,  // SVC / HVC / BRK (last_ins holds instruction word)
    WASMANY_EXIT_UNHANDLED_INS = 4,  // Unhandled instruction (last_ins set) -> Go fallback
    WASMANY_EXIT_MEM_MISS      = 5,  // Unmapped memory access
    WASMANY_EXIT_HOT_PC        = 6,  // Hot PC reached threshold -> compile Tier-2 DBT
    WASMANY_EXIT_FAULT         = 7,  // Zero instruction or unmapped PC
    WASMANY_EXIT_COMPILED_PC   = 8,  // Target PC is already compiled in Tier-2 cache
    WASMANY_EXIT_CONTINUE      = 9,  // Tier-2 exited CFG to another guest PC -> continue in JS driver
};

// Profile entry flags (stored in WasmAnyProfileSlot::flags).
enum WasmAnyProfileFlags {
    WASMANY_PROF_COMPILED    = 1u << 0,
    WASMANY_PROF_BLACKLISTED = 1u << 1,
};

#define WASMANY_MAX_EXTRA_REGIONS 256
#define WASMANY_HEAP_SEGMENT_SHIFT 22
#define WASMANY_HEAP_EXTRA_SEGMENTS 31
#define WASMANY_PROFILE_SLOTS     2048
#define WASMANY_PROFILE_MASK      (WASMANY_PROFILE_SLOTS - 1)
#define WASMANY_HOT_THRESHOLD     32u

// Shared 16-byte aligned CPU state mapped directly in Go linear memory (wasm32)
// or pinned Go memory (cgo). Every field has fixed width and explicit alignment.
typedef struct WasmAnyCPUState {
    uint64_t x[31];          // offset 0x000 (248 bytes): X0..X30
    uint64_t sp;             // offset 0x0F8 (8 bytes)
    uint64_t pc;             // offset 0x100 (8 bytes)
    uint64_t tpidr;          // offset 0x108 (8 bytes): TPIDR_EL0 / TPIDRRO_EL0
    uint32_t nzcv;           // offset 0x110 (4 bytes): bits 31..28 = N, Z, C, V
    uint32_t exit_reason;    // offset 0x114 (4 bytes): WasmAnyExitReason
    uint32_t last_ins;       // offset 0x118 (4 bytes): faulting / unhandled instruction word
    uint32_t excl_valid;     // offset 0x11C (4 bytes): LL/SC monitor valid flag
    uint64_t steps;          // offset 0x120 (8 bytes): cumulative instructions executed
    uint64_t sentinel_pc;    // offset 0x128 (8 bytes): stop execution when PC == sentinel_pc
    uint64_t v_lo[32];       // offset 0x130 (256 bytes): SIMD V0..V31 low 64 bits
    uint64_t v_hi[32];       // offset 0x230 (256 bytes): SIMD V0..V31 high 64 bits
    uint64_t excl_addr;      // offset 0x330 (8 bytes): LL/SC monitor address
    uint64_t excl_val;       // offset 0x338 (8 bytes): LL/SC monitor value 1
    uint64_t excl_val2;      // offset 0x340 (8 bytes): LL/SC monitor value 2 (LDXP/STXP)
    uint64_t last_cntvct;    // offset 0x348 (8 bytes): monotonic virtual counter state (CNTVCT_EL0)
} WasmAnyCPUState;

// Flat memory region descriptor (24 bytes).
// `ptr` stores a byte offset into WebAssembly linear memory on wasm32 (high 32 bits = 0),
// or a full 64-bit host pointer on native 64-bit cgo targets.
typedef struct WasmAnyMemRegion {
    uint64_t base;           // Guest virtual start address
    uint64_t ptr;            // Host linear-memory offset (wasm32) or host pointer (native)
    uint64_t len;            // Byte length
} WasmAnyMemRegion;

// Flat memory map passed on every Tier-1 / Tier-2 entry.
// The first heap segment, stack, and image are cached by the fast paths.
typedef struct WasmAnyMemMap {
    WasmAnyMemRegion img;    // offset 0x000: Primary executable image (ImageBase)
    WasmAnyMemRegion heap;   // offset 0x018: Guest heap (HeapBase)
    WasmAnyMemRegion stack;  // offset 0x030: Guest stack (StackBase)
    uint64_t tramp_base;     // offset 0x048: Host trampoline threshold (mem.ImportBase)
    uint32_t extra_count;    // offset 0x050: Number of active extra regions
    uint32_t map_gen;        // offset 0x054: Incremented when regions change
    WasmAnyMemRegion extra[WASMANY_MAX_EXTRA_REGIONS]; // offset 0x058: __DATA, TLS, ObjCCls, extra ELFs
    uint64_t img_ro_end;                               // Read-only prefix length in img (0 = writable)
    uint64_t extra_ro_end[WASMANY_MAX_EXTRA_REGIONS];  // Read-only prefix length in extra[i] (0 = writable)
    WasmAnyMemRegion heap_segments[WASMANY_HEAP_EXTRA_SEGMENTS]; // Segments after the first 4 MiB
} WasmAnyMemMap;

// Open-addressed hotness profile table slot (16 bytes * 2048 = 32 KB).
typedef struct WasmAnyProfileSlot {
    uint64_t pc;
    uint32_t count;
    uint32_t flags;
} WasmAnyProfileSlot;

#ifdef __cplusplus
static_assert(offsetof(WasmAnyCPUState, sp) == 0x0F8, "sp offset mismatch");
static_assert(offsetof(WasmAnyCPUState, pc) == 0x100, "pc offset mismatch");
static_assert(offsetof(WasmAnyCPUState, nzcv) == 0x110, "nzcv offset mismatch");
static_assert(offsetof(WasmAnyCPUState, steps) == 0x120, "steps offset mismatch");
static_assert(offsetof(WasmAnyCPUState, v_lo) == 0x130, "v_lo offset mismatch");
static_assert(offsetof(WasmAnyCPUState, v_hi) == 0x230, "v_hi offset mismatch");
static_assert(offsetof(WasmAnyCPUState, last_cntvct) == 0x348, "last_cntvct offset mismatch");
static_assert(sizeof(WasmAnyCPUState) == 848, "WasmAnyCPUState size mismatch");
static_assert(offsetof(WasmAnyMemMap, heap) == 24, "heap offset mismatch");
static_assert(offsetof(WasmAnyMemMap, stack) == 48, "stack offset mismatch");
static_assert(offsetof(WasmAnyMemMap, tramp_base) == 72, "tramp_base offset mismatch");
static_assert(offsetof(WasmAnyMemMap, extra_count) == 80, "extra_count offset mismatch");
static_assert(offsetof(WasmAnyMemMap, extra) == 88, "extra offset mismatch");
static_assert(offsetof(WasmAnyMemMap, heap_segments) == 8288, "heap_segments offset mismatch");
static_assert(sizeof(WasmAnyProfileSlot) == 16, "WasmAnyProfileSlot size mismatch");
#endif

// Tier-1 interpreter entry point.
// On wasm32, pointers are uint32_t linear-memory offsets; on native 64-bit, uintptr_t.
uint32_t wasmany_arm64_run(
    WasmAnyCPUState* cpu,
    const WasmAnyMemMap* mem,
    WasmAnyProfileSlot* profile,
    uint64_t max_steps
);

// Slow-path memory helpers exported for Tier-2 DBT Wasm modules.
uint32_t wasmany_mem_r8(const WasmAnyMemMap* mem, uint64_t addr);
uint32_t wasmany_mem_r16(const WasmAnyMemMap* mem, uint64_t addr);
uint32_t wasmany_mem_r32(const WasmAnyMemMap* mem, uint64_t addr);
uint64_t wasmany_mem_r64(const WasmAnyMemMap* mem, uint64_t addr);
void wasmany_mem_w8(const WasmAnyMemMap* mem, uint64_t addr, uint32_t val);
void wasmany_mem_w16(const WasmAnyMemMap* mem, uint64_t addr, uint32_t val);
void wasmany_mem_w32(const WasmAnyMemMap* mem, uint64_t addr, uint32_t val);
void wasmany_mem_w64(const WasmAnyMemMap* mem, uint64_t addr, uint64_t val);

// Tier-2 DBT compiler entry point: translates hot CFG starting at start_pc into Wasm 1.0 binary.
uint32_t wasmany_dbt_compile(
    const WasmAnyMemMap* mem,
    uint64_t start_pc,
    uint8_t* out_wasm,
    uint32_t out_cap,
    uint32_t max_insns
);

// Helper to mark a PC in the profile table (compiled / blacklisted).
void wasmany_profile_mark(WasmAnyProfileSlot* profile, uint64_t pc, uint32_t flag);

#ifdef __cplusplus
}
#endif
