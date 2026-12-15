#pragma once
#include <stdint.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

// Exit codes returned by Dalvik Tier-1 C++ interpreter and Tier-2 Wasm DBT blocks.
enum WasmAnyDalvikExit {
    WASMANY_DEX_EXIT_STEP_BUDGET = 0, // Cooperative yield (max_steps reached)
    WASMANY_DEX_EXIT_UNHANDLED   = 1, // Complex opcode / exception -> execute single insn in Go
    WASMANY_DEX_EXIT_RET_VOID    = 2, // return-void (0x0e)
    WASMANY_DEX_EXIT_RET_PRIM    = 3, // return / return-wide (0x0f / 0x10), ret_reg holds index
    WASMANY_DEX_EXIT_RET_OBJ     = 4, // return-object (0x11), ret_reg holds index
    WASMANY_DEX_EXIT_HOT_PC      = 5, // Hot backward-branch PC -> compile Tier-2 Wasm DBT
    WASMANY_DEX_EXIT_COMPILED_PC = 6, // Target PC is already compiled in Tier-2 cache
    WASMANY_DEX_EXIT_CONTINUE    = 7, // Tier-2 exited CFG to another PC in same method
    WASMANY_DEX_EXIT_FAULT       = 8, // Out-of-bounds PC
};

// Profile entry flags (stored in WasmAnyDalvikProfileSlot::flags).
enum WasmAnyDalvikProfileFlags {
    WASMANY_DEX_PROF_COMPILED    = 1u << 0,
    WASMANY_DEX_PROF_BLACKLISTED = 1u << 1,
};

// Primitive array storage kinds (mirrors pkg/android/vm/types.go Object):
//   0 = byte[] (Object.ArrByte, 1 byte/element)
//   1 = int64-backed primitive array (Object.ArrInt, 8 bytes/element: Z/C/S/I/F/J/D)
enum WasmAnyDalvikArrKind {
    WASMANY_DEX_ARR_BYTE = 0,
    WASMANY_DEX_ARR_INT  = 1,
};

#define WASMANY_DEX_MAX_REGS      256
#define WASMANY_DEX_MAX_ARRS      32
#define WASMANY_DEX_PROFILE_SLOTS 2048
#define WASMANY_DEX_PROFILE_MASK  (WASMANY_DEX_PROFILE_SLOTS - 1)
#define WASMANY_DEX_HOT_THRESHOLD 32u

// Pinned zero-copy primitive array descriptor (24 bytes).
typedef struct WasmAnyDalvikArrSlot {
    uint64_t obj_id;   // Object.ID (non-zero)
    uint64_t data_ptr; // Linear-memory offset (wasm32) or host pointer (native)
    uint32_t arr_len;  // Object.ArrLen
    uint32_t kind;     // WasmAnyDalvikArrKind
} WasmAnyDalvikArrSlot;

// Shared 8-byte aligned Dalvik execution state mapped directly in Go linear memory
// (wasm32) or pinned Go memory (cgo). Contains zero Go pointer fields.
typedef struct WasmAnyDalvikState {
    int64_t  num[WASMANY_DEX_MAX_REGS];    // offset 0x0000 (2048 B): Val.I for v0..v255
    uint64_t ref_id[WASMANY_DEX_MAX_REGS]; // offset 0x0800 (2048 B): Object.ID (0 = null/primitive)
    uint64_t code_ptr;                     // offset 0x1000 (8 B): pointer to code.Insns[0] (uint16_t*)
    uint32_t code_len;                     // offset 0x1008 (4 B): len(code.Insns) in 16-bit code units
    uint32_t num_regs;                     // offset 0x100C (4 B): code.RegistersSize (<= 256)
    uint32_t pc;                           // offset 0x1010 (4 B): current PC in 16-bit code units
    uint32_t exit_reason;                  // offset 0x1014 (4 B): WasmAnyDalvikExit
    uint32_t ret_reg;                      // offset 0x1018 (4 B): return register index
    uint32_t arr_count;                    // offset 0x101C (4 B): active entries in arrs[]
    uint64_t steps;                        // offset 0x1020 (8 B): cumulative instructions executed
    uint64_t method_key;                   // offset 0x1028 (8 B): unique method ID (profile key high bits)
    WasmAnyDalvikArrSlot arrs[WASMANY_DEX_MAX_ARRS]; // offset 0x1030 (768 B)
} WasmAnyDalvikState;

// Open-addressed hotness profile table slot (16 bytes * 2048 = 32 KB).
typedef struct WasmAnyDalvikProfileSlot {
    uint64_t key;   // (method_key << 32) | pc
    uint32_t count;
    uint32_t flags;
} WasmAnyDalvikProfileSlot;

#ifdef __cplusplus
static_assert(offsetof(WasmAnyDalvikState, ref_id) == 0x0800, "ref_id offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, code_ptr) == 0x1000, "code_ptr offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, code_len) == 0x1008, "code_len offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, num_regs) == 0x100C, "num_regs offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, pc) == 0x1010, "pc offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, exit_reason) == 0x1014, "exit_reason offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, ret_reg) == 0x1018, "ret_reg offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, arr_count) == 0x101C, "arr_count offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, steps) == 0x1020, "steps offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, method_key) == 0x1028, "method_key offset mismatch");
static_assert(offsetof(WasmAnyDalvikState, arrs) == 0x1030, "arrs offset mismatch");
static_assert(sizeof(WasmAnyDalvikArrSlot) == 24, "WasmAnyDalvikArrSlot size mismatch");
static_assert(sizeof(WasmAnyDalvikState) == 0x1330, "WasmAnyDalvikState size mismatch");
static_assert(sizeof(WasmAnyDalvikProfileSlot) == 16, "WasmAnyDalvikProfileSlot size mismatch");
#endif

// Tier-1 C++ Dalvik bytecode interpreter entry point.
uint32_t wasmany_dalvik_run(
    WasmAnyDalvikState* st,
    WasmAnyDalvikProfileSlot* profile,
    uint64_t max_steps
);

// Exported slow-path array slot lookup for Tier-2 DBT Wasm modules.
// Returns pointer to matching WasmAnyDalvikArrSlot (as uint32_t on wasm32) or 0 if not found.
uint32_t wasmany_dalvik_find_arr(const WasmAnyDalvikState* st, uint64_t obj_id);

// Tier-2 Dalvik -> Wasm 1.0 MVP dynamic binary translator.
// Returns emitted Wasm byte length, or 0 if block is ineligible / buffer overflow.
uint32_t wasmany_dalvik_dbt_compile(
    const WasmAnyDalvikState* st,
    uint32_t start_pc,
    uint8_t* out_wasm,
    uint32_t out_cap,
    uint32_t max_insns
);

// Helper to mark a profile key (compiled / blacklisted).
void wasmany_dalvik_profile_mark(WasmAnyDalvikProfileSlot* profile, uint64_t key, uint32_t flag);

#ifdef __cplusplus
}
#endif
