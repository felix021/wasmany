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
    WASMANY_EXIT_CONTINUE      = 9,  // Tier-2 left its region for another guest PC -> dispatcher looks it up
    WASMANY_EXIT_IC_IVAU       = 10, // IC IVAU executed (last_ins holds the word) -> host drops stale code
    WASMANY_EXIT_RARE_FP       = 11, // Regions keep leaving for rare FP cases -> host recompiles with them inline
    WASMANY_EXIT_IC_MISS       = 12, // CONTINUE from an indirect branch whose target the region has no code for (cpu->ic_site)
    WASMANY_EXIT_IC_GROW       = 13, // That site has learnt enough: host recompiles region cpu->last_ins (table index)
};

// Profile entry state (low two bits of WasmAnyProfileSlot::tag; the rest is the
// epoch of the address space the entry belongs to).
enum WasmAnyProfileFlags {
    WASMANY_PROF_COMPILED    = 1u << 0,
    WASMANY_PROF_BLACKLISTED = 1u << 1,
};

// Host functions the core runs itself instead of returning WASMANY_EXIT_TRAMPOLINE.
// Mirrored in pkg/ios/mem/leaf.go.
enum WasmAnyHostLeaf {
    WASMANY_LEAF_NONE    = 0,
    WASMANY_LEAF_RETURN  = 1, // returns its first argument
    WASMANY_LEAF_MEMMOVE = 2, // also memcpy
    WASMANY_LEAF_MEMSET  = 3,
    WASMANY_LEAF_BZERO   = 4,
    WASMANY_LEAF_MEMCMP  = 5,
    WASMANY_LEAF_MEMCHR  = 6,
    WASMANY_LEAF_STRLEN  = 7,
    WASMANY_LEAF_STRCMP  = 8,
    WASMANY_LEAF_STRNCMP = 9,
};

// Flags of wasmany_dbt_compile.
enum WasmAnyDBTFlags {
    WASMANY_DBT_RARE_FP_INLINE = 1u << 0, // handle rare FP cases in the region instead of leaving it
    WASMANY_DBT_NO_IC_LEARN    = 1u << 1, // indirect branches stop reporting unknown targets
    WASMANY_DBT_PRECISE_FP     = 1u << 2, // for guests with fp_mode != 0: every flag of FPSR, and any FPCR
};

// WasmAnyCPUState::fp_mode.
enum WasmAnyFPMode {
    WASMANY_FP_CONTROL = 1u << 0, // FPCR selects a rounding or flushing mode
    WASMANY_FP_EXACT   = 1u << 1, // the guest reads FPSR, so every exception bit counts
};
#define WASMANY_FPCR_MASK 0x03c80000u // DN, FZ, RMode, FZ16
#define WASMANY_FPSR_MASK 0x0800009fu // QC, IDC, IXC, UFC, OFC, DZC, IOC

#define WASMANY_MAX_EXTRA_REGIONS 256
#define WASMANY_HEAP_SEGMENT_SHIFT 22
#define WASMANY_HEAP_EXTRA_SEGMENTS 31
#define WASMANY_PROFILE_SLOTS     8192
#define WASMANY_PROFILE_MASK      (WASMANY_PROFILE_SLOTS - 1)
#define WASMANY_HOT_THRESHOLD     256u // sum of the edge weights below
#define WASMANY_WEIGHT_BACKEDGE   8u   // loop headers: 32 iterations
#define WASMANY_WEIGHT_CALL       2u   // call / return targets: 128 arrivals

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
    uint64_t v[32][2];       // offset 0x130 (512 bytes): SIMD V0..V31 as {low, high}, 16-byte aligned
    uint64_t excl_addr;      // offset 0x330 (8 bytes): LL/SC monitor address
    uint64_t excl_val;       // offset 0x338 (8 bytes): LL/SC monitor value 1
    uint64_t excl_val2;      // offset 0x340 (8 bytes): LL/SC monitor value 2 (LDXP/STXP)
    uint64_t last_cntvct;    // offset 0x348 (8 bytes): monotonic virtual counter state (CNTVCT_EL0)
    uint64_t t2_steps;       // offset 0x350 (8 bytes): instructions retired in Tier-2 (statistics)
    uint64_t t2_calls;       // offset 0x358 (8 bytes): Tier-2 region entries (statistics)
    // One-entry software TLB for regions outside the first heap segment and the
    // stack (globals, later heap segments, mmap). Must be zeroed when the map changes.
    uint64_t tlb_base;       // offset 0x360
    uint64_t tlb_lim;        // offset 0x368: accesses of <= 16 bytes at offset < tlb_lim are readable
    uint64_t tlb_wlim;       // offset 0x370: same for writes (0 = read-only)
    uint64_t tlb_ptr;        // offset 0x378
    uint32_t fpcr;           // offset 0x380: WASMANY_FPCR_MASK bits only
    uint32_t fpsr;           // offset 0x384: complete only under WASMANY_FP_EXACT
    uint32_t fp_mode;        // offset 0x388: WasmAnyFPMode; 0 allows the fast paths
    uint32_t fp_rare;        // offset 0x38C: dispatcher count of rare floating-point exits
    uint64_t ic_site;        // offset 0x390: PC of the branch behind WASMANY_EXIT_IC_MISS
    uint64_t pad;
} WasmAnyCPUState;

// Flat memory region descriptor (24 bytes).
// `ptr` stores a byte offset into WebAssembly linear memory on wasm32 (high 32 bits = 0),
// or a full 64-bit host pointer on native 64-bit cgo targets.
typedef struct WasmAnyMemRegion {
    uint64_t base;           // Guest virtual start address
    uint64_t ptr;            // Host linear-memory offset (wasm32) or host pointer (native)
    uint64_t len;            // Byte length
} WasmAnyMemRegion;

// What to do about an access to memory that is not mapped or not writable.
enum WasmAnyFaultMode {
    WASMANY_FAULT_OFF    = 0, // reads give 0, writes are dropped
    WASMANY_FAULT_AUDIT  = 1, // the same, and recorded in fault_sites
    WASMANY_FAULT_STRICT = 2, // WASMANY_EXIT_MEM_MISS in front of the instruction
};
enum WasmAnyFaultInfo {
    WASMANY_FAULT_SIZE  = 0xff,
    WASMANY_FAULT_WRITE = 1u << 8,
    WASMANY_FAULT_MAP   = 1u << 16, // no memory there
    WASMANY_FAULT_ACCESS = 2u << 16, // read-only
    WASMANY_FAULT_ALIGN = 3u << 16, // exclusive or atomic access across 16 bytes
};

// One faulting instruction, for audit.
#define WASMANY_FAULT_SITES 32
typedef struct WasmAnyFaultSite {
    uint64_t pc;
    uint64_t addr;           // of the first fault
    uint32_t info;
    uint32_t count;
} WasmAnyFaultSite;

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
    uint32_t space_id;                                 // Identifies the guest address space (compiled code is per space)
    uint32_t host_leaf_len;                            // Entries in host_leaves
    uint64_t host_leaves;                              // uint8_t WasmAnyHostLeaf per trampoline, index (pc - tramp_base) / 4
    // Written by the engine although the map is passed as const.
    uint32_t fault_mode;                               // WasmAnyFaultMode
    uint32_t fault_info;                               // the current instruction faulted: size | WasmAnyFaultInfo
    uint64_t fault_addr;                               // first byte it could not access
    uint32_t fault_total;                              // audit: faulting instructions executed since the host cleared this
    uint32_t fault_site_count;
    WasmAnyFaultSite fault_sites[WASMANY_FAULT_SITES];
} WasmAnyMemMap;

// Two-way hotness profile and jump table (16 bytes * 8192 = 128 KB). A slot is
// valid only while its epoch matches, so changing the epoch empties the table.
typedef struct WasmAnyProfileSlot {
    uint64_t pc;
    uint32_t val;            // arrivals while counting, function table index once compiled
    uint32_t tag;            // epoch << 2 | WasmAnyProfileFlags
} WasmAnyProfileSlot;

// Targets seen at one BLR or BR. The table follows the profile table in memory.
// Tier-1 counts every arrival, Tier-2 only the targets it has no code for.
#define WASMANY_IC_WAYS   4
#define WASMANY_IC_SLOTS  1024 // two-way
#define WASMANY_IC_GROWTH 3u   // recompilations one site may ask for
typedef struct WasmAnyICSlot {
    uint64_t site;
    uint32_t tag;            // epoch << 2 | recompilations so far
    uint32_t misses;         // reported by Tier-2 since the last one
    uint32_t count[WASMANY_IC_WAYS];
    uint64_t target[WASMANY_IC_WAYS];
    uint32_t other;          // arrivals at targets beyond WASMANY_IC_WAYS
    uint32_t pad;
} WasmAnyICSlot;

#ifdef __cplusplus
static_assert(offsetof(WasmAnyCPUState, sp) == 0x0F8, "sp offset mismatch");
static_assert(offsetof(WasmAnyCPUState, pc) == 0x100, "pc offset mismatch");
static_assert(offsetof(WasmAnyCPUState, nzcv) == 0x110, "nzcv offset mismatch");
static_assert(offsetof(WasmAnyCPUState, steps) == 0x120, "steps offset mismatch");
static_assert(offsetof(WasmAnyCPUState, v) == 0x130, "v offset mismatch");
static_assert(offsetof(WasmAnyCPUState, last_cntvct) == 0x348, "last_cntvct offset mismatch");
static_assert(offsetof(WasmAnyCPUState, t2_steps) == 0x350, "t2_steps offset mismatch");
static_assert(offsetof(WasmAnyCPUState, tlb_base) == 0x360, "tlb_base offset mismatch");
static_assert(offsetof(WasmAnyCPUState, fp_mode) == 0x388, "fp_mode offset mismatch");
static_assert(sizeof(WasmAnyCPUState) == 928, "WasmAnyCPUState size mismatch");
static_assert(offsetof(WasmAnyMemMap, heap) == 24, "heap offset mismatch");
static_assert(offsetof(WasmAnyMemMap, stack) == 48, "stack offset mismatch");
static_assert(offsetof(WasmAnyMemMap, tramp_base) == 72, "tramp_base offset mismatch");
static_assert(offsetof(WasmAnyMemMap, extra_count) == 80, "extra_count offset mismatch");
static_assert(offsetof(WasmAnyMemMap, extra) == 88, "extra offset mismatch");
static_assert(offsetof(WasmAnyMemMap, heap_segments) == 8288, "heap_segments offset mismatch");
static_assert(offsetof(WasmAnyMemMap, space_id) == 9032, "space_id offset mismatch");
static_assert(offsetof(WasmAnyMemMap, fault_mode) == 9048, "fault_mode offset mismatch");
static_assert(sizeof(WasmAnyMemMap) == 9840, "WasmAnyMemMap size mismatch");
static_assert(sizeof(WasmAnyICSlot) == 72, "WasmAnyICSlot size mismatch");
static_assert(sizeof(WasmAnyProfileSlot) == 16, "WasmAnyProfileSlot size mismatch");
#endif

// Tier-1 interpreter entry point (no profiling, never enters Tier-2).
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

// Executes one non-branch instruction on behalf of Tier-2, which has flushed the
// registers it names. Returns 0, or the exit reason if Tier-1 cannot run it.
uint32_t wasmany_exec_one(WasmAnyCPUState* cpu, const WasmAnyMemMap* mem, uint32_t ins, uint64_t pc);

// Points cpu->tlb_* at the region holding addr. Leaves it alone if there is none.
void wasmany_tlb_refill(WasmAnyCPUState* cpu, const WasmAnyMemMap* mem, uint64_t addr);

// Correctly rounded a * b + c.
double wasmany_fma64(double a, double b, double c);

#if defined(__wasm__)
// Tier-1 + Tier-2 dispatcher. Compiled regions are called through the function
// table, so moving between regions never leaves WebAssembly. Returns to the host
// only for work it has to do: HOT_PC, IC_IVAU, traps, SVC, and the step budget.
uint32_t wasmany_arm64_exec(
    WasmAnyCPUState* cpu,
    const WasmAnyMemMap* mem,
    WasmAnyProfileSlot* profile,
    uint32_t epoch,
    uint32_t precise_epoch,  // of the code compiled with WASMANY_DBT_PRECISE_FP, used while cpu->fp_mode != 0
    uint64_t max_steps
);
#endif

// Tier-2 DBT compiler entry point: translates the hot region starting at start_pc into a Wasm module.
// The last WASMANY_META_BYTES (8 * (WASMANY_MAX_ENTRIES + 3)) bytes of out_wasm receive a uint64 entry
// count followed by the guest PCs at which the module can be entered, then the
// lowest and one-past-highest guest PC it was translated from.
#define WASMANY_MAX_ENTRIES 13
#define WASMANY_META_BYTES  (8 * (WASMANY_MAX_ENTRIES + 3))
uint32_t wasmany_dbt_compile(
    const WasmAnyMemMap* mem,
    uint64_t start_pc,
    uint8_t* out_wasm,
    uint32_t out_cap,
    uint32_t max_insns,
    uint32_t flags,          // WasmAnyDBTFlags
    const WasmAnyProfileSlot* profile, // with the IC table behind it; may be null
    uint32_t epoch
);

// Marks a PC as compiled (val = function table index) or blacklisted.
void wasmany_profile_mark(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t pc, uint32_t flag, uint32_t val);

#ifdef __cplusplus
}
#endif
