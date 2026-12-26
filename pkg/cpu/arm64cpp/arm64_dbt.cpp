// Tier-2 C++ ARM64 -> WebAssembly Dynamic Binary Translator (DBT) for WasmAny.
// Compiles hot ARM64 loops, functions and small callees into compact Wasm modules (MVP plus
// SIMD128 for NEON) sharing Go's memory: zero copies, zero heap allocations, zero .data/.bss.

#include "arm64_abi.h"
#include "arm64_ic.h"
#include "wasm_emit.h"

namespace {

static constexpr uint32_t MAX_BLOCKS = 64;
static constexpr uint32_t MAX_INSNS  = 512;
static constexpr uint32_t MAX_CALLEES = 12;
static constexpr uint32_t MAX_CALLEE_INSNS = 96; // larger callees are compiled on their own

// Imported function indices in every emitted DBT Wasm module:
//   0: env.r8(mem:i32, addr:i64) -> i32
//   1: env.r16(mem:i32, addr:i64) -> i32
//   2: env.r32(mem:i32, addr:i64) -> i32
//   3: env.r64(mem:i32, addr:i64) -> i64
//   4: env.w8(mem:i32, addr:i64, val:i32)
//   5: env.w16(mem:i32, addr:i64, val:i32)
//   6: env.w32(mem:i32, addr:i64, val:i32)
//   7: env.w64(mem:i32, addr:i64, val:i64)
//   8: env.refill(cpu:i32, mem:i32, addr:i64)
//   9: env.exc(cpu:i32, mem:i32, ins:i32, pc:i64) -> i32
//  10: env.fma(a:f64, b:f64, c:f64) -> f64
//  11: run(cpu:i32, mem:i32, max_steps:i64) -> i32   [exported]
static constexpr uint32_t FN_R8  = 0;
[[maybe_unused]] static constexpr uint32_t FN_R16 = 1;
static constexpr uint32_t FN_R32 = 2;
static constexpr uint32_t FN_R64 = 3;
static constexpr uint32_t FN_W8  = 4;
[[maybe_unused]] static constexpr uint32_t FN_W16 = 5;
static constexpr uint32_t FN_W32 = 6;
static constexpr uint32_t FN_W64 = 7;
static constexpr uint32_t FN_REFILL = 8;
static constexpr uint32_t FN_EXEC   = 9;
static constexpr uint32_t FN_FMA64  = 10;
static constexpr uint32_t FN_RUN    = 11;

// Wasm type indices:
//   0: (i32, i64) -> i32       [r8, r16, r32]
//   1: (i32, i64) -> i64       [r64]
//   2: (i32, i64, i32) -> ()   [w8, w16, w32]
//   3: (i32, i64, i64) -> ()   [w64]
//   4: (i32, i32, i64) -> i32  [run]
//   5: (i32, i32, i64) -> ()   [refill]
//   6: (i32, i32, i32, i64) -> i32  [exec]
//   7: (f64, f64, f64) -> f64  [fma]
static constexpr uint32_t TY_R32 = 0;
static constexpr uint32_t TY_R64 = 1;
static constexpr uint32_t TY_W32 = 2;
static constexpr uint32_t TY_W64 = 3;
static constexpr uint32_t TY_RUN = 4;
static constexpr uint32_t TY_REFILL = 5;
static constexpr uint32_t TY_EXEC   = 6;
static constexpr uint32_t TY_FMA    = 7;
static constexpr uint32_t TY_EXIT   = 8;

// CPUState field byte offsets (must match arm64_abi.h)
static constexpr uint32_t OFF_PC          = 0x100;
static constexpr uint32_t OFF_TPIDR       = 0x108;
static constexpr uint32_t OFF_NZCV        = 0x110;
static constexpr uint32_t OFF_STEPS       = 0x120;
static constexpr uint32_t OFF_V           = 0x130;
static constexpr uint32_t OFF_LAST_CNTVCT = 0x348;
static constexpr uint32_t OFF_TLB_BASE    = 0x360;
static constexpr uint32_t OFF_TLB_LIM     = 0x368;
static constexpr uint32_t OFF_TLB_WLIM    = 0x370;
static constexpr uint32_t OFF_TLB_PTR     = 0x378;
static constexpr uint32_t OFF_FPCR        = 0x380;
static constexpr uint32_t OFF_FPSR        = 0x384;
static constexpr uint32_t OFF_FP_MODE     = 0x388;
static constexpr uint32_t OFF_IC_SITE     = 0x390;

// MemMap field byte offsets (must match arm64_abi.h)
static constexpr uint32_t OFF_HEAP_BASE  = 24;
static constexpr uint32_t OFF_FAULT_INFO = 9052;
static constexpr uint32_t OFF_HEAP_PTR   = 32;
static constexpr uint32_t OFF_HEAP_LEN   = 40;
static constexpr uint32_t OFF_STACK_BASE = 48;
static constexpr uint32_t OFF_STACK_PTR  = 56;
static constexpr uint32_t OFF_STACK_LEN  = 64;

static inline uint8_t* ptr_from_u64(uint64_t p) {
    return reinterpret_cast<uint8_t*>(static_cast<uintptr_t>(p));
}

static inline uint32_t ld32_le(const uint8_t* p) {
    uint32_t v;
    __builtin_memcpy(&v, p, 4);
    return v;
}

static inline int64_t sext(uint64_t v, uint32_t n) {
    uint32_t sh = 64u - n;
    return static_cast<int64_t>(v << sh) >> sh;
}

static inline uint32_t clz32(uint32_t v) {
    return v == 0 ? 32u : static_cast<uint32_t>(__builtin_clz(v));
}

// Whether host arithmetic makes the NaNs ARM does: a positive default one, and a
// signalling operand before the first quiet one. x86 differs in both.
template <typename F, typename U>
static bool host_has_arm_nans() {
    typedef F Vec __attribute__((vector_size(16)));
    const U one = static_cast<U>(1), quiet = one << (sizeof(F) == 8 ? 51 : 22);
    const U inf = static_cast<U>(~static_cast<U>(0)) >> 1 & ~(quiet | (quiet - one));
    volatile U in; // keeps the compiler from folding the sums below
    F v[4];
    for (U i = 0; i < 4; i++) { // infinity, a quiet, a signalling and another quiet NaN
        in = inf | (i << 1) | (i & 1 ? quiet : 0);
        U b = in;
        __builtin_memcpy(&v[i], &b, sizeof b);
    }
    auto is = [](F got, U want) { U b; __builtin_memcpy(&b, &got, sizeof b); return b == want; };
    if (!is(v[0] - v[0], inf | quiet) || !is(v[1] + v[2], inf | quiet | 4u) || !is(v[1] * v[3], inf | quiet | 2u)) return false;
    Vec a = {}, b = {};
    a[0] = v[0]; a[1] = v[1];
    b[0] = v[0]; b[1] = v[2];
    Vec d = a - b, s = a + b;
    return is(d[0], inf | quiet) && is(s[1], inf | quiet | 4u);
}

static inline bool decode_bitmasks(uint32_t n, uint32_t imms, uint32_t immr, bool sf, uint64_t* out) {
    uint32_t comb = (n << 6) | ((~imms) & 0x3fu);
    if (comb == 0) return false;
    uint32_t length = 31u - clz32(comb);
    if (length < 1) return false;
    uint32_t esize = 1u << length;
    uint32_t levels = esize - 1u;
    uint32_t s = imms & levels;
    uint32_t r = immr & levels;
    if (s == levels) return false;
    uint64_t welem = (s + 1u == 64u) ? ~0ULL : ((1ULL << (s + 1u)) - 1ULL);
    uint64_t elem;
    if (r == 0) {
        elem = welem;
    } else {
        uint64_t emask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
        elem = (welem >> r) | ((welem << (esize - r)) & emask);
    }
    uint64_t res = 0;
    uint32_t width = sf ? 64u : 32u;
    for (uint32_t off = 0; off < width; off += esize) res |= elem << off;
    *out = res;
    return true;
}

static inline uint64_t decode_fp_imm8_bits(uint32_t imm8) {
    uint64_t sign = (imm8 >> 7) & 1u;
    uint64_t exp3 = (imm8 >> 4) & 7u;
    uint64_t frac = imm8 & 0xfu;
    uint64_t b6 = (exp3 >> 2) & 1u;
    uint64_t exp = (b6 == 0) ? (0x400ULL | (exp3 & 3u)) : (0x3fcULL | (exp3 & 3u));
    return (sign << 63) | (exp << 52) | (frac << 48);
}

// Emit short ASCII names without C string literals (guarantees zero .rodata DATA sections).
static inline void emit_s2(wasm::Buf& b, char c0, char c1) {
    b.u8(2); b.u8(static_cast<uint8_t>(c0)); b.u8(static_cast<uint8_t>(c1));
}
static inline void emit_s3(wasm::Buf& b, char c0, char c1, char c2) {
    b.u8(3); b.u8(static_cast<uint8_t>(c0)); b.u8(static_cast<uint8_t>(c1)); b.u8(static_cast<uint8_t>(c2));
}
static inline void emit_s6(wasm::Buf& b, char c0, char c1, char c2, char c3, char c4, char c5) {
    b.u8(6);
    b.u8(static_cast<uint8_t>(c0)); b.u8(static_cast<uint8_t>(c1));
    b.u8(static_cast<uint8_t>(c2)); b.u8(static_cast<uint8_t>(c3));
    b.u8(static_cast<uint8_t>(c4)); b.u8(static_cast<uint8_t>(c5));
}

// Classify an instruction: is it supported by DBT, does it terminate a block, what regs/flags/mem does it touch?
struct InsInfo {
    bool supported;
    bool is_term;
    bool is_branch_direct;
    bool is_cond_branch;
    bool is_call_bl;
    bool is_indirect;      // BR / BLR / RET
    bool uses_mem;
    bool reads_nzcv;
    bool writes_nzcv;
    bool is_cmp_fusable;   // CMP/SUBS/CMN/ADDS/TST (can fuse with following B.cond)
    uint32_t read_mask;    // bits 0..30 = X0..X30, bit 31 = SP
    uint32_t write_mask;   // bits 0..30 = X0..X30, bit 31 = SP
    uint64_t target_pc;    // valid if is_branch_direct or is_call_bl
    uint32_t v_read, v_write;  // V0..V31
    bool via_tier1;        // executed by wasmany_exec_one
};

static inline void mark_r(InsInfo& info, uint32_t r) {
    if (r < 31u) info.read_mask |= (1u << r);
}
static inline void mark_rsp(InsInfo& info, uint32_t r) {
    info.read_mask |= (1u << r);
}
static inline void mark_w(InsInfo& info, uint32_t r) {
    if (r < 31u) info.write_mask |= (1u << r);
}
static inline void mark_wsp(InsInfo& info, uint32_t r) {
    info.write_mask |= (1u << r);
}

static inline InsInfo via_tier1(InsInfo in) {
    in.supported = true;
    in.via_tier1 = true;
    return in;
}

static InsInfo analyze_insn(uint32_t ins, uint64_t pc) {
    InsInfo in{};
    if (ins == 0u) return in;
    uint32_t op0 = (ins >> 25) & 0xfu;

    // 1. Data Processing -- Immediate
    if ((op0 & 0xeu) == 0x8u) {
        uint32_t sub = (ins >> 23) & 7u;
        bool sf = (ins >> 31) != 0;
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        switch (sub) {
            case 0:
            case 1: // ADR / ADRP
                in.supported = true;
                mark_w(in, rd);
                return in;
            case 2:
            case 3: { // ADD/SUB/ADDS/SUBS imm
                bool setFlags = ((ins >> 29) & 1u) != 0;
                in.supported = true;
                mark_rsp(in, rn);
                if (setFlags) {
                    mark_w(in, rd);
                    in.writes_nzcv = true;
                    in.is_cmp_fusable = true;
                } else {
                    mark_wsp(in, rd);
                }
                return in;
            }
            case 4: { // Logical imm
                uint32_t opc = (ins >> 29) & 3u;
                uint64_t tmp;
                if (!decode_bitmasks((ins >> 22) & 1u, (ins >> 10) & 0x3fu, (ins >> 16) & 0x3fu, sf, &tmp)) {
                    return in;
                }
                in.supported = true;
                mark_r(in, rn);
                if (opc == 3u) {
                    mark_w(in, rd);
                    in.writes_nzcv = true;
                    in.is_cmp_fusable = true;
                } else {
                    mark_wsp(in, rd);
                }
                return in;
            }
            case 5: { // MOVN / MOVZ / MOVK
                uint32_t opc = (ins >> 29) & 3u;
                if (opc == 1u) return in;
                in.supported = true;
                if (opc == 3u) mark_r(in, rd);
                mark_w(in, rd);
                return in;
            }
            case 6: { // SBFM / BFM / UBFM
                uint32_t opc = (ins >> 29) & 3u;
                if (opc > 2u) return in;
                in.supported = true;
                mark_r(in, rn);
                if (opc == 1u) mark_r(in, rd);
                mark_w(in, rd);
                return in;
            }
            case 7: // EXTR
                in.supported = true;
                mark_r(in, rn);
                mark_r(in, (ins >> 16) & 31u);
                mark_w(in, rd);
                return in;
        }
        return in;
    }

    // 2. Branches, Exception, System
    if ((op0 & 0xeu) == 0xau) {
        if ((ins & 0x7c000000u) == 0x14000000u) { // B / BL
            bool isBL = (ins >> 31) != 0;
            int64_t imm26 = sext(ins & 0x03ffffffu, 26) * 4;
            in.supported = true;
            in.is_term = true;
            in.target_pc = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm26);
            if (isBL) {
                in.is_call_bl = true;
                mark_w(in, 30u);
            } else {
                in.is_branch_direct = true;
            }
            return in;
        }
        if ((ins & 0x7e000000u) == 0x34000000u) { // CBZ / CBNZ
            int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) * 4;
            in.supported = true;
            in.is_term = true;
            in.is_branch_direct = true;
            in.is_cond_branch = true;
            in.target_pc = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
            mark_r(in, ins & 31u);
            return in;
        }
        if ((ins & 0x7e000000u) == 0x36000000u) { // TBZ / TBNZ
            int64_t imm14 = sext((ins >> 5) & 0x3fffu, 14) * 4;
            in.supported = true;
            in.is_term = true;
            in.is_branch_direct = true;
            in.is_cond_branch = true;
            in.target_pc = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm14);
            mark_r(in, ins & 31u);
            return in;
        }
        if ((ins & 0xff000010u) == 0x54000000u) { // B.cond
            int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) * 4;
            in.supported = true;
            in.is_term = true;
            in.is_branch_direct = true;
            in.is_cond_branch = true;
            in.reads_nzcv = ((ins & 0xeu) != 0xeu);
            in.target_pc = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
            return in;
        }
        if ((ins & 0xfe000000u) == 0xd6000000u) { // BR / BLR / RET / RETAA / RETAB
            uint32_t opc = (ins >> 21) & 0xfu;
            uint32_t rn = (ins >> 5) & 31u;
            if (opc == 0u || opc == 1u || opc == 2u || opc == 8u || opc == 9u) {
                in.supported = true;
                in.is_term = true;
                in.is_indirect = true;
                mark_r(in, rn);
                if (opc == 1u || opc == 9u) mark_w(in, 30u);
                return in;
            }
            if ((ins & 0xfffffbffu) == 0xd65f0bffu) {
                in.supported = true;
                in.is_term = true;
                in.is_indirect = true;
                mark_r(in, 30u);
                return in;
            }
            return in;
        }
        if ((ins & 0xffc00000u) == 0xd5000000u) { // System (MRS / MSR / NOP / HINT / barriers)
            if ((ins & 0xffffffe0u) == 0xd50b7520u) return in; // IC IVAU ends the region: Tier-1 reports it to the host
            if (ins == 0xd5033f5fu || (ins & 0xffffffe0u) == 0xd50b7420u) return via_tier1(in); // CLREX / DC ZVA
            // MRS/MSR FPCR and FPSR too: they can change how the rest has to run.
            if ((ins & 0xffd00000u) == 0xd5100000u && ((ins >> 6) & 0x3fffu) == 0x2d10u) return in;
            in.supported = true;
            if ((ins & 0xfff00000u) == 0xd5300000u) {
                uint32_t sysreg = (ins >> 5) & 0x7fffu;
                mark_w(in, ins & 31u);
                if (sysreg == 0x5a10u) in.reads_nzcv = true;
            } else if ((ins & 0xfff00000u) == 0xd5100000u) {
                uint32_t sysreg = (ins >> 5) & 0x7fffu;
                if (sysreg == 0x5a10u) {
                    mark_r(in, ins & 31u);
                    in.writes_nzcv = true;
                } else if (sysreg == 0x5e82u) {
                    mark_r(in, ins & 31u);
                }
            }
            return in;
        }
        return in; // SVC / BRK -> exit to Tier-1
    }

    // 3. Loads and Stores
    if ((op0 & 0x5u) == 0x4u) {
        uint32_t rt = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        // 3a. Load literal
        if ((ins & 0x3b000000u) == 0x18000000u) {
            uint32_t opc = (ins >> 30) & 3u;
            uint32_t v = (ins >> 26) & 1u;
            if (v == 1u && opc == 3u) return in;
            in.supported = true;
            in.uses_mem = true;
            if (v == 0u && opc != 3u) mark_w(in, rt);
            return in;
        }
        // 3b. Load/Store Pair (LDP / STP / LDNP / STNP)
        if ((ins & 0x3a000000u) == 0x28000000u) {
            uint32_t opc = (ins >> 30) & 3u;
            uint32_t isV = (ins >> 26) & 1u;
            uint32_t mode = (ins >> 23) & 3u;
            bool isLoad = ((ins >> 22) & 1u) != 0;
            uint32_t rt2 = (ins >> 10) & 31u;
            if (isV == 0u && opc == 3u) return in;
            if (isV == 1u && opc == 3u) return in;
            in.supported = true;
            in.uses_mem = true;
            mark_rsp(in, rn);
            if (mode == 1u || mode == 3u) mark_wsp(in, rn);
            if (isV == 0u) {
                if (isLoad) { mark_w(in, rt); mark_w(in, rt2); }
                else { mark_r(in, rt); mark_r(in, rt2); }
            }
            return in;
        }
        // 3c. Load/Store register (excluding atomics)
        if ((ins & 0x3a000000u) == 0x38000000u) {
            uint32_t isV = (ins >> 26) & 1u;
            uint32_t opc = (ins >> 22) & 3u;
            if (isV == 0u && ((ins >> 24) & 1u) == 0u && ((ins >> 21) & 1u) == 1u && ((ins >> 10) & 3u) == 0u) {
                return in; // Atomics -> Tier-1
            }
            if ((ins & 0xff200400u) == 0xf8200400u) return in; // LDRAA / LDRAB
            in.supported = true;
            in.uses_mem = true;
            mark_rsp(in, rn);
            if (((ins >> 24) & 1u) == 0u) {
                if (((ins >> 21) & 1u) == 1u && ((ins >> 10) & 3u) == 2u) {
                    mark_r(in, (ins >> 16) & 31u); // reg offset
                } else {
                    uint32_t sub = (ins >> 10) & 3u;
                    if (sub == 1u || sub == 3u) mark_wsp(in, rn); // post/pre writeback
                }
            }
            if (isV == 0u) {
                if (opc == 0u) mark_r(in, rt);
                else if (!(opc == 2u && ((ins >> 30) & 3u) == 3u)) mark_w(in, rt);
            }
            return in;
        }
        return in;
    }

    // 4. Data Processing -- Register
    if ((op0 & 0x7u) == 0x5u) {
        uint32_t op1 = (ins >> 28) & 1u;
        uint32_t op2 = (ins >> 21) & 0xfu;
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rm = (ins >> 16) & 31u;

        // Logical shifted register
        if (op1 == 0u && (op2 & 8u) == 0u) {
            uint32_t opc = (ins >> 29) & 3u;
            in.supported = true;
            mark_r(in, rn);
            mark_r(in, rm);
            mark_w(in, rd);
            if (opc == 3u) {
                in.writes_nzcv = true;
                if (((ins >> 21) & 1u) == 0u) in.is_cmp_fusable = true;
            }
            return in;
        }
        // Add/sub shifted register
        if (op1 == 0u && (op2 & 9u) == 8u) {
            bool setFlags = ((ins >> 29) & 1u) != 0;
            in.supported = true;
            mark_r(in, rn);
            mark_r(in, rm);
            mark_w(in, rd);
            if (setFlags) {
                in.writes_nzcv = true;
                in.is_cmp_fusable = true;
            }
            return in;
        }
        // Add/sub extended register
        if (op1 == 0u && (op2 & 9u) == 9u) {
            bool setFlags = ((ins >> 29) & 1u) != 0;
            in.supported = true;
            mark_rsp(in, rn);
            mark_r(in, rm);
            if (setFlags) {
                mark_w(in, rd);
                in.writes_nzcv = true;
            } else {
                mark_wsp(in, rd);
            }
            return in;
        }
        if (op1 == 1u) {
            // 3-source (MADD/MSUB/SMADDL/SMULH/UMADDL/UMULH)
            if (op2 & 8u) {
                uint32_t op31 = (ins >> 21) & 7u;
                if (op31 == 0u || op31 == 1u || op31 == 2u || op31 == 5u || op31 == 6u) {
                    in.supported = true;
                    mark_r(in, rn);
                    mark_r(in, rm);
                    if (op31 != 2u && op31 != 6u) mark_r(in, (ins >> 10) & 31u);
                    mark_w(in, rd);
                    return in;
                }
                return in;
            }
            // CSEL / CSINC / CSINV / CSNEG
            if (op2 == 4u) {
                in.supported = true;
                in.reads_nzcv = true;
                mark_r(in, rn);
                mark_r(in, rm);
                mark_w(in, rd);
                return in;
            }
            // CCMP / CCMN
            if (op2 == 2u) {
                in.supported = true;
                in.reads_nzcv = true;
                in.writes_nzcv = true;
                mark_r(in, rn);
                if (((ins >> 11) & 1u) == 0u) mark_r(in, rm);
                return in;
            }
            // ADC / SBC
            if (op2 == 0u && ((ins >> 10) & 0x3fu) == 0u) {
                in.supported = true;
                in.reads_nzcv = true;
                in.writes_nzcv = ((ins >> 29) & 1u) != 0;
                mark_r(in, rn);
                mark_r(in, rm);
                mark_w(in, rd);
                return in;
            }
            // 1-source & 2-source
            if (op2 == 6u) {
                uint32_t s = (ins >> 29) & 1u;
                uint32_t opc = (ins >> 10) & 0x3fu;
                if (((ins >> 30) & 1u) == 1u && s == 0u) {
                    if (opc <= 5u && rm == 0u) {
                        in.supported = true;
                        mark_r(in, rn);
                        mark_w(in, rd);
                        return in;
                    }
                    return in;
                }
                if (opc == 2u || opc == 3u || (opc >= 8u && opc <= 11u)) {
                    in.supported = true;
                    mark_r(in, rn);
                    mark_r(in, rm);
                    mark_w(in, rd);
                    return in;
                }
                return in;
            }
        }
        return in;
    }

    return in;
}

struct BasicBlock {
    uint64_t start_pc;
    uint32_t count;           // number of ARM64 instructions in this block
    uint32_t insns_off;       // offset in cfg.insns[]
    int16_t  succ_fall;       // block index for fallthrough (-1 if external/none)
    int16_t  succ_taken;      // block index for branch or inlined call target (-1 if external/none)
    uint64_t fall_pc;         // PC after last instruction
    uint64_t taken_pc;        // branch target PC if direct
    bool     ends_with_term;  // ends with branch/ret/call
    bool     nzcv_gen;        // block reads nzcv before writing it
    bool     nzcv_kill;       // block writes nzcv
    bool     nzcv_live_in;
    bool     nzcv_live_out;
    bool     ret_site;        // a BL inside the region returns here
    bool     entry;           // the dispatcher may enter the region here
    int16_t  ic[WASMANY_IC_WAYS]; // inlined targets of the BLR or BR at the end (-1: none)
    bool     ic_learn;        // report other targets of it
};

struct DBTCompiler {
    const WasmAnyMemMap* mem;
    uint64_t code_base;
    uint64_t code_len;
    const uint8_t* code_ptr;
    uint64_t tramp_base;
    const WasmAnyProfileSlot* profile;
    uint32_t epoch;
    bool ic_learning;
    bool check_memory;       // mem->fault_mode is on
    uint64_t cur_pc = 0;     // the instruction being translated
    uint32_t cur_left = 0;   // and how many its block has from there on

    // CFG representation (no heap allocation)
    BasicBlock blocks[MAX_BLOCKS];
    uint32_t num_blocks;
    uint32_t insns[MAX_INSNS];
    bool is_via_tier1[MAX_INSNS];
    uint32_t total_insns;

    // Leader discovery queue
    uint64_t leaders[MAX_BLOCKS];
    uint32_t num_leaders;

    // Register & local allocation
    uint32_t read_mask;
    uint32_t write_mask;
    uint32_t used_mask;
    uint32_t v_used, v_written;
    bool uses_mem;
    bool uses_nzcv;
    bool writes_nzcv;
    bool multi;           // more than one block or entry: needs the br_table dispatcher

    // Wasm local indices
    // Params:
    //   0: $cpu (i32)
    //   1: $mem (i32)
    //   2: $max_steps (i64)
    static constexpr uint32_t L_CPU       = 0;
    static constexpr uint32_t L_MEM       = 1;
    static constexpr uint32_t L_MAX_STEPS = 2;

    uint32_t loc_steps;   // i64
    uint32_t loc_t0;      // i64 scratch
    uint32_t loc_t1;      // i64 scratch
    uint32_t loc_t2;      // i64 scratch
    uint32_t loc_t3;      // i64 scratch
    uint32_t loc_addr;    // i64 scratch
    uint32_t loc_off;     // i64 scratch
    uint32_t loc_reg[32]; // i64 locals for used X0..X30, SP

    // Memory descriptor locals (only allocated if uses_mem). The tlb_* locals mirror
    // cpu->tlb_*, which covers globals, later heap segments, and mmap regions.
    uint32_t loc_heap_base, loc_heap_lim, loc_heap_ptr;
    uint32_t loc_stack_base, loc_stack_lim, loc_stack_ptr;

    uint32_t loc_pc;      // i64: guest PC at exit
    uint32_t loc_v[32];   // v128 locals for used V registers
    uint32_t loc_vt, loc_vt2, loc_vf[4]; // v128 scratch
    uint32_t loc_vchk;       // v128: result waiting for its NaN test
    bool checking = false;   // setQ writes loc_vchk
    bool has_fp = false;
    static constexpr uint32_t MAX_FP_SAVE = 8;
    uint32_t loc_acc[3], loc_save[MAX_FP_SAVE]; // v128, see emit_fp_run
    bool acc_valid = false;
    bool rare_fp_inline = false; // see WASMANY_DBT_RARE_FP_INLINE
    bool precise_fp = false;     // see WASMANY_DBT_PRECISE_FP
    bool host_is_arm = true; // as far as its NaNs tell

    // Emission position
    uint32_t cur_bi;
    uint32_t self_wrap;   // 1 inside the private loop of a self-looping block
    bool sp_based;        // the current access is probably on the stack

    // Dry-run recording (see arm64_dbt_simd.inc)
    bool dry, dry_nr, dry_nw;
    uint32_t dry_xr, dry_xw, dry_vr, dry_vw;

    // i32 locals
    uint32_t loc_bb;      // i32 (only if multi)
    uint32_t loc_nzcv;    // i32 (only if uses_nzcv || writes_nzcv)
    uint32_t loc_i32_0;   // i32 scratch
    uint32_t loc_i32_1;   // i32 scratch

    uint32_t num_i64_locals;
    uint32_t num_i32_locals;
    uint32_t num_v128_locals;

    wasm::Buf w;

    inline bool in_code_region(uint64_t pc) const {
        if ((pc & 3ULL) != 0) return false;
        uint64_t off = pc - code_base;
        return off <= code_len && 4ULL <= code_len - off;
    }

    inline uint32_t fetch(uint64_t pc) const {
        return ld32_le(code_ptr + (pc - code_base));
    }

    int find_leader(uint64_t pc) const {
        for (uint32_t i = 0; i < num_leaders; i++) {
            if (leaders[i] == pc) return static_cast<int>(i);
        }
        return -1;
    }

    bool add_leader(uint64_t pc, uint64_t near) {
        if (find_leader(pc) >= 0) return true;
        if (num_leaders >= MAX_BLOCKS) return false;
        if (!in_code_region(pc)) return false;
        int64_t dist = static_cast<int64_t>(pc) - static_cast<int64_t>(near);
        if (dist < -16384 || dist > 16384) return false;
        leaders[num_leaders++] = pc;
        return true;
    }

    // analyze_insn() plus the classes whose operands only the emitters know.
    InsInfo analyze(uint32_t ins, uint64_t pc) {
        InsInfo in = analyze_insn(ins, pc);
        uint32_t op0 = (ins >> 25) & 0xfu;
        bool fp = (op0 & 7u) == 7u;
        bool ldst = (op0 & 5u) == 4u;
        if (fp) {
            wasm::Buf saved = w;
            w.init(nullptr, 0);
            dry = true; dry_nr = dry_nw = false;
            dry_xr = dry_xw = dry_vr = dry_vw = 0;
            bool ok = emit_fpsimd(ins);
            dry = false;
            w = saved;
            if (!ok) in = via_tier1(in);
            else {
                in.supported = true;
                in.read_mask = dry_xr; in.write_mask = dry_xw;
                in.v_read = dry_vr; in.v_write = dry_vw;
                in.reads_nzcv = dry_nr; in.writes_nzcv = dry_nw;
            }
        } else if (ldst && in.supported && ((ins >> 26) & 1u)) {
            uint32_t v = 1u << (ins & 31u);
            bool load = (ins & 0x3b000000u) == 0x18000000u || ((ins >> 22) & 1u);
            if ((ins & 0x3a000000u) == 0x28000000u) v |= 1u << ((ins >> 10) & 31u);
            (load ? in.v_write : in.v_read) = v;
        } else if (!in.supported && ins != 0u && (ldst || (op0 & 7u) == 5u)) {
            in = InsInfo{};
            VecStruct vs;
            if (ldst && decode_vec_struct(ins, vs)) {
                in.supported = in.uses_mem = true;
                mark_rsp(in, (ins >> 5) & 31u);
                if (vs.post) mark_wsp(in, (ins >> 5) & 31u);
                if (vs.post && ((ins >> 16) & 31u) != 31u) mark_r(in, (ins >> 16) & 31u);
                for (uint32_t i = 0; i < vs.regs; i++) {
                    uint32_t v = 1u << (((ins & 31u) + i) & 31u);
                    if (vs.load) in.v_write |= v;
                    if (!vs.load || vs.lane != VecStruct::ALL) in.v_read |= v;
                }
            } else {
                in = via_tier1(in);
            }
        }
        if (precise_fp && !in.supported && ((ins & 0xffd0ffc0u) == 0xd5104400u) && (ins & 0xfff0ffe0u) != 0xd5104400u) {
            in = via_tier1(in); // MRS FPCR, MRS FPSR, MSR FPSR
        }
        if (in.via_tier1 && !ldst) in.reads_nzcv = in.writes_nzcv = true; // FCCMP, RMIF, FJCVTZS...
        return in;
    }

    // AdvSIMD structure loads and stores. lane < 16: single structure; REP: LD1R; ALL: whole registers.
    struct VecStruct {
        static constexpr uint32_t ALL = 16, REP = 17;
        uint32_t regs, elems, size, lane; // elems: interleaving factor (1 for LD1/ST1)
        bool q, load, post;
    };
    static bool decode_vec_struct(uint32_t ins, VecStruct& vs) {
        vs.q = (ins >> 30) & 1u;
        vs.load = (ins >> 22) & 1u;
        vs.post = (ins >> 23) & 1u;
        vs.size = (ins >> 10) & 3u;
        uint32_t op = (ins >> 12) & 0xfu;
        if (!vs.post && ((ins >> 16) & 31u) != 0u) return false;
        if ((ins & 0xbf200000u) == 0x0c000000u) { // multiple structures
            vs.lane = VecStruct::ALL;
            switch (op) {
                case 0x7: vs.regs = 1; vs.elems = 1; return true;
                case 0xa: vs.regs = 2; vs.elems = 1; return true;
                case 0x6: vs.regs = 3; vs.elems = 1; return true;
                case 0x2: vs.regs = 4; vs.elems = 1; return true;
                case 0x8: vs.regs = vs.elems = 2; return vs.q;
                case 0x0: vs.regs = vs.elems = 4; return vs.q;
            }
            return false; // LD3 / ST3 and 64-bit LD2 / LD4 -> Tier-1
        }
        if ((ins & 0xbf200000u) != 0x0d000000u) return false;
        vs.regs = vs.elems = 1;
        uint32_t s = (op & 1u), q = vs.q ? 1u : 0u;
        switch (op >> 1) {
            case 0: vs.lane = (q << 3) | (s << 2) | vs.size; vs.size = 0; return true;
            case 2: if (vs.size & 1u) return false; vs.lane = (q << 2) | (s << 1) | (vs.size >> 1); vs.size = 1; return true;
            case 4:
                if (vs.size == 0u) { vs.lane = (q << 1) | s; vs.size = 2; return true; }
                if (vs.size == 1u && s == 0u) { vs.lane = q; vs.size = 3; return true; }
                return false;
            case 6: vs.lane = VecStruct::REP; return s == 0u && vs.load && (vs.size < 3u || vs.q);
        }
        return false;
    }

    void emit_vec_struct(uint32_t ins, const VecStruct& vs) {
        uint32_t rt = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u;
        emit_getXSP(rn); w.local_set(loc_addr);
        uint32_t bytes = 0;
        if (vs.lane != VecStruct::ALL) {
            bytes = 1u << vs.size;
            if (vs.load) {
                emit_load_u(vs.size); w.local_set(loc_t0);
                if (vs.lane != VecStruct::REP) w.local_get(loc_v[rt]);
                w.local_get(loc_t0);
                if (vs.size < 3u) w.u8(wasm::OP_I32_WRAP_I64);
                if (vs.lane == VecStruct::REP) { w.simd(0x0f + vs.size); finishQ(rt, vs.q); }
                else { w.simd_lane(vs.size == 0u ? 0x17 : vs.size == 1u ? 0x1a : vs.size == 2u ? 0x1c : 0x1e, vs.lane); setQ(rt); }
            } else {
                getQ(rt);
                w.simd_lane(vs.size == 0u ? 0x16 : vs.size == 1u ? 0x19 : vs.size == 2u ? 0x1b : 0x1d, vs.lane);
                if (vs.size < 3u) w.u8(wasm::OP_I64_EXTEND_I32_U);
                w.local_set(loc_t0);
                emit_store(vs.size, loc_t0);
            }
        } else {
            uint32_t n = vs.regs, each = vs.q ? 16u : 8u, lanes = 16u >> vs.size;
            bytes = n * each;
            auto v = [&](uint32_t i) { return loc_v[(rt + i) & 31u]; };
            auto zip = [&](uint32_t a, uint32_t b, uint32_t part) { // ZIP1 / ZIP2 of two locals
                w.local_get(a); w.local_get(b);
                shuffle(vs.size, [&](uint32_t i) { return ((i & 1u) ? lanes : 0u) + i / 2u + part * (lanes / 2u); });
            };
            auto uzp = [&](uint32_t a, uint32_t b, uint32_t part) {
                w.local_get(a); w.local_get(b);
                shuffle(vs.size, [&](uint32_t i) { return 2u * i + part; });
            };
            auto advance = [&](uint32_t i) {
                if (i + 1u < n) { w.local_get(loc_addr); w.i64_const(static_cast<int64_t>(each)); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr); }
            };
            if (vs.load) {
                for (uint32_t i = 0; i < n; i++) { emit_load_u(vs.q ? SZ_Q : SZ_D); advance(i); }
                for (uint32_t i = n; i-- > 0u; ) w.local_set(v(i));
                // An n-way deinterleave is log2(n) rounds of UZP on register pairs.
                if (vs.elems == 2u) { uzp(v(0), v(1), 0); uzp(v(0), v(1), 1); w.local_set(v(1)); w.local_set(v(0)); }
                if (vs.elems == 4u) {
                    uzp(v(0), v(1), 0); uzp(v(0), v(1), 1); uzp(v(2), v(3), 0); uzp(v(2), v(3), 1);
                    // stack: 02(lo) 13(lo) 02(hi) 13(hi)
                    w.local_set(v(3)); w.local_set(v(2)); w.local_set(v(1)); w.local_set(v(0));
                    uzp(v(0), v(2), 0); uzp(v(1), v(3), 0); uzp(v(0), v(2), 1); uzp(v(1), v(3), 1);
                    w.local_set(v(3)); w.local_set(v(2)); w.local_set(v(1)); w.local_set(v(0));
                }
            } else {
                if (vs.elems == 1u) {
                    for (uint32_t i = 0; i < n; i++) { emit_store(vs.q ? SZ_Q : SZ_D, v(i)); advance(i); }
                } else if (vs.elems == 2u) {
                    for (uint32_t i = 0; i < 2u; i++) { zip(v(0), v(1), i); w.local_set(loc_vt); emit_store(SZ_Q, loc_vt); advance(i); }
                } else {
                    // element order a b c d: zip(zip(a, c), zip(b, d))
                    for (uint32_t i = 0; i < 4u; i++) {
                        zip(v(0), v(2), i >> 1); w.local_set(loc_vt);
                        zip(v(1), v(3), i >> 1); w.local_set(loc_vt2);
                        zip(loc_vt, loc_vt2, i & 1u); w.local_set(loc_vt);
                        emit_store(SZ_Q, loc_vt); advance(i);
                    }
                }
            }
        }
        if (vs.post) {
            emit_getXSP(rn);
            if (rm == 31u) w.i64_const(static_cast<int64_t>(bytes)); else emit_getX(rm);
            w.u8(wasm::OP_I64_ADD);
            emit_setXSP(rn);
        }
    }

    // The targets of an indirect branch worth inlining. A site with more than
    // WASMANY_IC_WAYS targets keeps the ones it has if they cover half of the arrivals;
    // otherwise it is megamorphic and always leaves through the dispatcher.
    const WasmAnyICSlot* ic_targets(uint64_t site) const {
        const WasmAnyICSlot* s = ic_find(profile, epoch, site);
        return s && !ic_megamorphic(s) ? s : nullptr;
    }
    void add_ic_targets(uint64_t site, uint64_t* callees, uint32_t& num_callees) const {
        const WasmAnyICSlot* s = ic_targets(site);
        for (uint32_t i = 0; s && i < WASMANY_IC_WAYS; i++) {
            if (s->count[i] != 0u && num_callees < MAX_CALLEES && in_code_region(s->target[i])) callees[num_callees++] = s->target[i];
        }
    }

    // Follows leaders [from, num_leaders) inside one function. Calls end a block and
    // continue at the return address; their targets are collected as inlining candidates.
    bool discover(uint32_t from, uint32_t& budget, uint64_t near, uint64_t* callees, uint32_t& num_callees) {
        bool complete = true;
        for (uint32_t li = from; li < num_leaders; li++) {
            uint64_t pc = leaders[li];
            for (;;) {
                if (budget == 0u || !in_code_region(pc)) { complete = false; break; }
                InsInfo in = analyze(fetch(pc), pc);
                if (!in.supported) { complete = false; break; }
                budget--;
                if (in.is_term) {
                    if (in.is_branch_direct) {
                        complete &= add_leader(in.target_pc, near);
                        if (in.is_cond_branch) complete &= add_leader(pc + 4, near);
                    } else if (in.is_call_bl || ((fetch(pc) & 0xfe600000u) == 0xd6200000u)) { // BL, BLR*
                        complete &= add_leader(pc + 4, near);
                        if (!in.is_call_bl) add_ic_targets(pc, callees, num_callees);
                        if (in.is_call_bl && num_callees < MAX_CALLEES && in_code_region(in.target_pc)) {
                            callees[num_callees++] = in.target_pc;
                        }
                    } else if ((fetch(pc) & 0xfe600000u) == 0xd6000000u) { // BR*
                        add_ic_targets(pc, callees, num_callees);
                    }
                    break;
                }
                pc += 4;
                if (find_leader(pc) >= 0) break;
            }
        }
        return complete;
    }

    int find_block(uint64_t pc) const {
        for (uint32_t i = 0; i < num_blocks; i++) {
            if (blocks[i].start_pc == pc) return static_cast<int>(i);
        }
        return -1;
    }

    bool find_code_region(uint64_t start_pc) {
        if (start_pc >= mem->img.base && start_pc - mem->img.base + 4ULL <= mem->img.len &&
            start_pc - mem->img.base <= mem->img.len) {
            code_base = mem->img.base;
            code_len = mem->img.len;
            code_ptr = ptr_from_u64(mem->img.ptr);
            return true;
        }
        uint32_t ec = mem->extra_count;
        if (ec > WASMANY_MAX_EXTRA_REGIONS) ec = WASMANY_MAX_EXTRA_REGIONS;
        for (uint32_t i = 0; i < ec; i++) {
            uint64_t off = start_pc - mem->extra[i].base;
            if (off <= mem->extra[i].len && 4ULL <= mem->extra[i].len - off) {
                code_base = mem->extra[i].base;
                code_len = mem->extra[i].len;
                code_ptr = ptr_from_u64(mem->extra[i].ptr);
                return true;
            }
        }
        return false;
    }

    bool build_cfg(uint64_t start_pc, uint32_t max_insns) {
        if (max_insns > MAX_INSNS) max_insns = MAX_INSNS;
        if (!find_code_region(start_pc)) return false;
        tramp_base = mem->tramp_base;

        num_leaders = 0;
        leaders[num_leaders++] = start_pc;

        // Pass 1: the function around start_pc first, then small callees that fit whole.
        // A call into the region is an ordinary branch, and its RET compares X30 with
        // the return sites the region knows, so call-heavy loops never leave the region.
        uint32_t budget = max_insns;
        uint64_t callees[MAX_CALLEES];
        uint32_t num_callees = 0;
        discover(0, budget, start_pc, callees, num_callees);
        for (uint32_t c = 0; c < num_callees; c++) {
            if (find_leader(callees[c]) >= 0) continue;
            uint32_t saved_leaders = num_leaders, saved_callees = num_callees;
            uint32_t limit = budget < MAX_CALLEE_INSNS ? budget : MAX_CALLEE_INSNS;
            uint32_t left = limit;
            if (!add_leader(callees[c], callees[c])) continue;
            if (discover(saved_leaders, left, callees[c], callees, num_callees)) budget -= limit - left;
            else { num_leaders = saved_leaders; num_callees = saved_callees; }
        }

        // Sort leaders[1..num_leaders-1] by ascending PC (keep leaders[0] == start_pc!).
        // Sorting improves fallthrough locality so b -> b+1 is almost always a direct fallthrough!
        for (uint32_t i = 2; i < num_leaders; i++) {
            uint64_t key = leaders[i];
            uint32_t j = i;
            while (j > 1 && leaders[j - 1] > key) {
                leaders[j] = leaders[j - 1];
                j--;
            }
            leaders[j] = key;
        }

        // Pass 2: Materialize basic blocks cleanly split at every leader boundary
        num_blocks = 0;
        total_insns = 0;
        read_mask = 0;
        write_mask = 0;
        v_used = v_written = 0;
        uses_mem = false;
        uses_nzcv = false;
        writes_nzcv = false;

        for (uint32_t li = 0; li < num_leaders && total_insns < max_insns; li++) {
            uint64_t pc = leaders[li];
            BasicBlock& bb = blocks[num_blocks];
            bb.start_pc = pc;
            bb.insns_off = total_insns;
            bb.count = 0;
            bb.succ_fall = -1;
            bb.succ_taken = -1;
            bb.ends_with_term = false;
            bb.nzcv_gen = false;
            bb.nzcv_kill = false;
            bb.nzcv_live_in = false;
            bb.nzcv_live_out = false;
            bb.ret_site = false;
            bb.entry = li == 0;
            for (int16_t& t : bb.ic) t = -1;
            bb.ic_learn = false;

            while (total_insns < max_insns && in_code_region(pc)) {
                if (bb.count > 0 && find_leader(pc) >= 0) break;
                uint32_t ins = fetch(pc);
                InsInfo in = analyze(ins, pc);
                if (!in.supported) break;

                is_via_tier1[total_insns] = in.via_tier1;
                insns[total_insns++] = ins;
                if ((ins & 0x0e000000u) == 0x0e000000u) has_fp = true;
                bb.count++;
                read_mask |= in.read_mask;
                write_mask |= in.write_mask;
                v_used |= in.v_read | in.v_write;
                v_written |= in.v_write;
                if (in.uses_mem) uses_mem = true;
                if (in.reads_nzcv && !bb.nzcv_kill) bb.nzcv_gen = true;
                if (in.writes_nzcv && !in.via_tier1) bb.nzcv_kill = true;
                if (in.reads_nzcv) uses_nzcv = true;
                if (in.writes_nzcv) writes_nzcv = true;

                pc += 4;
                if (in.is_term) {
                    bb.ends_with_term = true;
                    bb.taken_pc = in.target_pc;
                    break;
                }
            }
            bb.fall_pc = pc;
            if (bb.count == 0) {
                if (li == 0) return false; // Start PC itself is untranslatable
                continue;
            }
            num_blocks++;
        }

        if (num_blocks == 0 || total_insns == 0) return false;

        // Pass 3: Wire CFG successor block indices
        for (uint32_t bi = 0; bi < num_blocks; bi++) {
            BasicBlock& bb = blocks[bi];
            uint32_t last_ins = insns[bb.insns_off + bb.count - 1];
            uint64_t last_pc = bb.start_pc + static_cast<uint64_t>(bb.count - 1) * 4ULL;
            InsInfo last_in = analyze_insn(last_ins, last_pc);
            if (!bb.ends_with_term) {
                bb.succ_fall = static_cast<int16_t>(find_block(bb.fall_pc));
            } else if (last_in.is_branch_direct) {
                bb.succ_taken = static_cast<int16_t>(find_block(last_in.target_pc));
                if (last_in.is_cond_branch) {
                    bb.succ_fall = static_cast<int16_t>(find_block(bb.fall_pc));
                }
            } else if (last_in.is_call_bl || (last_ins & 0xfe600000u) == 0xd6200000u) {
                int callee = last_in.is_call_bl ? find_block(last_in.target_pc) : -1;
                int site = find_block(bb.fall_pc);
                bb.succ_taken = static_cast<int16_t>(callee);
                if (site >= 0) {
                    if (callee >= 0) blocks[site].ret_site = true;
                    else blocks[site].entry = true;
                }
            }
            if (bb.ends_with_term && (last_ins & 0xfe400000u) == 0xd6000000u) { // BR* / BLR*
                const WasmAnyICSlot* s = ic_targets(last_pc);
                uint32_t n = 0;
                for (uint32_t i = 0; s && i < WASMANY_IC_WAYS; i++) {
                    int t = s->count[i] != 0u ? find_block(s->target[i]) : -1;
                    if (t >= 0) bb.ic[n++] = static_cast<int16_t>(t);
                }
                int site = find_block(bb.fall_pc);
                if (n != 0u && site >= 0 && (last_ins & 0x00200000u)) blocks[site].ret_site = true;
                const WasmAnyICSlot* seen = ic_find(profile, epoch, last_pc);
                bb.ic_learn = ic_learning && !(seen && (seen->tag & 3u) == WASMANY_IC_GROWTH);
            }
        }

        // Pass 4: Backward liveness analysis for NZCV (enables dead-flag elimination on fused CMP+B.cond!)
        // External CFG exits conservatively treat NZCV as LIVE so cpu->nzcv is always 100% exact on exit.
        for (uint32_t bi = 0; bi < num_blocks; bi++) {
            BasicBlock& bb = blocks[bi];
            uint32_t last_ins = insns[bb.insns_off + bb.count - 1];
            uint64_t last_pc = bb.start_pc + static_cast<uint64_t>(bb.count - 1) * 4ULL;
            InsInfo last_in = analyze_insn(last_ins, last_pc);
            bool has_external_exit = false;
            if (!bb.ends_with_term) {
                if (bb.succ_fall < 0) has_external_exit = true;
            } else if (last_in.is_branch_direct || bb.succ_taken >= 0) {
                if (bb.succ_taken < 0) has_external_exit = true;
                if (last_in.is_cond_branch && bb.succ_fall < 0) has_external_exit = true;
            } else {
                has_external_exit = true; // BL / RET / BR / BLR
            }
            if (has_external_exit) bb.nzcv_live_out = true;
        }
        bool changed = true;
        while (changed) {
            changed = false;
            for (int bi = static_cast<int>(num_blocks) - 1; bi >= 0; bi--) {
                BasicBlock& bb = blocks[bi];
                bool out = bb.nzcv_live_out;
                if (bb.succ_fall >= 0 && blocks[bb.succ_fall].nzcv_live_in) out = true;
                if (bb.succ_taken >= 0 && blocks[bb.succ_taken].nzcv_live_in) out = true;
                if (out != bb.nzcv_live_out) {
                    bb.nzcv_live_out = out;
                    changed = true;
                }
                bool in = bb.nzcv_gen || (bb.nzcv_live_out && !bb.nzcv_kill);
                if (in != bb.nzcv_live_in) {
                    bb.nzcv_live_in = in;
                    changed = true;
                }
            }
        }

        uint32_t entries = 0;
        for (uint32_t bi = 0; bi < num_blocks; bi++) {
            if (blocks[bi].entry && ++entries > WASMANY_MAX_ENTRIES) blocks[bi].entry = false;
        }
        multi = num_blocks > 1;
        if (!multi && num_blocks == 1) {
            for (int16_t k : blocks[0].ic) {
                if (k >= 0) { multi = true; break; }
            }
        }
        used_mask = read_mask | write_mask;
        return true;
    }

    void allocate_locals() {
        // Params are 0 ($cpu:i32), 1 ($mem:i32), 2 ($max_steps:i64)
        uint32_t next = 3;
        // Group 1: i64 locals
        uint32_t i64_start = next;
        loc_steps = next++;
        loc_t0    = next++;
        loc_t1    = next++;
        loc_t2    = next++;
        loc_t3    = next++;
        loc_addr  = next++;
        loc_off   = next++;
        loc_pc    = next++;
        for (uint32_t r = 0; r < 32; r++) loc_reg[r] = (used_mask & (1u << r)) ? next++ : 0xffffffffu;
        if (uses_mem) {
            loc_heap_base  = next++;
            loc_heap_lim   = next++;
            loc_stack_base = next++;
            loc_stack_lim  = next++;
        }
        num_i64_locals = next - i64_start;

        // Group 2: i32 locals
        uint32_t i32_start = next;
        if (uses_mem) {
            loc_heap_ptr  = next++;
            loc_stack_ptr = next++;
        }
        loc_bb = multi ? next++ : 0xffffffffu;
        loc_nzcv = (uses_nzcv || writes_nzcv) ? next++ : 0xffffffffu;
        loc_i32_0 = next++;
        loc_i32_1 = next++;
        num_i32_locals = next - i32_start;

        // Group 3: v128 locals (omitted completely when no SIMD/FP register is used)
        uint32_t v_start = next;
        if (v_used != 0u) {
            loc_vt = next++;
            loc_vt2 = next++;
            loc_vchk = next++;
            for (uint32_t& l : loc_acc) l = next++;
            for (uint32_t& l : loc_save) l = next++;
            for (uint32_t& l : loc_vf) l = next++;
            for (uint32_t r = 0; r < 32; r++) loc_v[r] = (v_used & (1u << r)) ? next++ : 0xffffffffu;
        } else {
            loc_vt = loc_vt2 = loc_vchk = 0xffffffffu;
            for (uint32_t& l : loc_vf) l = 0xffffffffu;
            for (uint32_t r = 0; r < 32; r++) loc_v[r] = 0xffffffffu;
        }
        num_v128_locals = next - v_start;
    }

    // ---- Register Helpers ----
    inline void emit_getX(uint32_t r) {
        if (r == 31u) w.i64_const(0);
        else if (dry) dry_xr |= 1u << r;
        else w.local_get(loc_reg[r]);
    }
    inline void emit_setX(uint32_t r) {
        if (r == 31u) w.u8(wasm::OP_DROP);
        else if (dry) dry_xw |= 1u << r;
        else w.local_set(loc_reg[r]);
    }
    inline void emit_getXSP(uint32_t r) {
        w.local_get(loc_reg[r]);
    }
    inline void emit_setXSP(uint32_t r) {
        w.local_set(loc_reg[r]);
    }
    inline void emit_mask32() {
        w.i64_const(0xffffffffLL);
        w.u8(wasm::OP_I64_AND);
    }

    // ---- Exits ----
    // Every exit sets loc_pc and branches to the end of the outermost block, where the
    // epilogue writes the state back once. PC and reason travel as the block's results:
    // locals read after the loop would occupy registers in it under older V8 versions.

    // Branch depth of the exit label with `extra` scopes open inside the current block.
    uint32_t exit_depth(uint32_t extra) const {
        return (multi ? num_blocks - cur_bi : 0u) + self_wrap + extra;
    }

    void emit_exit(uint32_t reason, uint32_t extra) {
        w.local_get(loc_pc);
        w.i32_const(static_cast<int32_t>(reason));
        w.br(exit_depth(extra));
    }

    void emit_exit_static(uint64_t target_pc, uint32_t reason, uint32_t extra) {
        w.i64_const(static_cast<int64_t>(target_pc));
        w.local_set(loc_pc);
        emit_exit(reason, extra);
    }

    // Leave with STEP_BUDGET if it is used up; push_pc pushes the guest PC to resume at.
    template <typename F>
    void emit_budget_check(uint32_t extra, F push_pc) {
        w.local_get(loc_steps);
        w.local_get(L_MAX_STEPS);
        w.u8(wasm::OP_I64_GE_U);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            push_pc();
            w.local_set(loc_pc);
            emit_exit(WASMANY_EXIT_STEP_BUDGET, extra + 1u);
        w.u8(wasm::OP_END);
    }

    // Takes the PC and the reason from the stack and leaves the reason.
    void emit_epilogue() {
        w.local_set(loc_i32_0);
        w.local_set(loc_pc);
        for (uint32_t r = 0; r < 32u; r++) {
            if (write_mask & (1u << r)) store_x(r);
        }
        for (uint32_t r = 0; r < 32u; r++) {
            if (v_written & (1u << r)) store_v(r);
        }
        if (writes_nzcv) store_nzcv();
        w.local_get(L_CPU);
        w.local_get(L_CPU);
        w.mem_op(wasm::OP_I64_LOAD, 3, OFF_STEPS);
        w.local_get(loc_steps);
        w.u8(wasm::OP_I64_ADD);
        w.mem_op(wasm::OP_I64_STORE, 3, OFF_STEPS);
        w.local_get(L_CPU);
        w.local_get(loc_pc);
        w.mem_op(wasm::OP_I64_STORE, 3, OFF_PC);
        w.local_get(loc_i32_0);
    }

    // CPUState offset of X0..X30 (r < 31) or SP (r == 31): SP follows X30.
    void store_x(uint32_t r) { w.local_get(L_CPU); w.local_get(loc_reg[r]); w.mem_op(wasm::OP_I64_STORE, 3, r * 8u); }
    void load_x(uint32_t r) { w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, r * 8u); w.local_set(loc_reg[r]); }
    void store_v(uint32_t r) { w.local_get(L_CPU); w.local_get(loc_v[r]); w.simd_mem(wasm::V_STORE, 4, OFF_V + r * 16u); }
    void load_v(uint32_t r) { w.local_get(L_CPU); w.simd_mem(wasm::V_LOAD, 4, OFF_V + r * 16u); w.local_set(loc_v[r]); }
    void store_nzcv() { w.local_get(L_CPU); w.local_get(loc_nzcv); w.mem_op(wasm::OP_I32_STORE, 2, OFF_NZCV); }
    void load_nzcv() { w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, OFF_NZCV); w.local_set(loc_nzcv); }

    // Run one instruction in Tier-1. Only registers its operand fields can name are
    // synchronised; anything else it could touch is not cached in locals by design.
    void emit_via_tier1(uint32_t bi, uint32_t index, uint32_t ins, uint64_t pc, uint32_t extra = 0) {
        uint32_t d = ins & 31u, n = (ins >> 5) & 31u, a = (ins >> 10) & 31u, m = (ins >> 16) & 31u;
        uint32_t x = (1u << d) | (1u << n) | (1u << a) | (1u << m) |
                     (1u << ((d + 1u) & 31u)) | (1u << ((m + 1u) & 31u));       // CASP pairs
        uint32_t v = (1u << d) | (1u << n) | (1u << a) | (1u << m) | (1u << (m & 15u)); // halfword elements name Rm in 4 bits
        for (uint32_t i = 1; i < 4u; i++) v |= (1u << ((d + i) & 31u)) | (1u << ((n + i) & 31u)); // LD4, TBL
        bool flags = loc_nzcv != 0xffffffffu && ((ins >> 25) & 5u) != 4u;
        for (uint32_t r = 0; r < 32u; r++) if ((x & write_mask) >> r & 1u) store_x(r);
        for (uint32_t r = 0; r < 32u; r++) if ((v & v_written) >> r & 1u) store_v(r);
        if (flags) store_nzcv();
        w.local_get(L_CPU); w.local_get(L_MEM);
        w.i32_const(static_cast<int32_t>(ins)); w.i64_const(static_cast<int64_t>(pc));
        w.call(FN_EXEC);
        w.local_tee(loc_i32_0);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            // Not executed: stop in front of it and let the host deal with it.
            w.local_get(loc_steps); w.i64_const(static_cast<int64_t>(blocks[bi].count - index)); w.u8(wasm::OP_I64_SUB);
            w.local_set(loc_steps);
            w.i64_const(static_cast<int64_t>(pc)); w.local_get(loc_i32_0);
            w.br(exit_depth(1u + extra));
        w.u8(wasm::OP_END);
        for (uint32_t r = 0; r < 32u; r++) if ((x & used_mask) >> r & 1u) load_x(r);
        for (uint32_t r = 0; r < 32u; r++) if ((v & v_used) >> r & 1u) load_v(r);
        if (flags) load_nzcv();
    }

    // ---- Inline Memory Access ----
    // Order: heap, stack (swapped for SP-relative code), TLB entry, out of line. The
    // limits leave 16 readable bytes, so one check covers any access size.
    enum : uint32_t { SZ_Q = 4, SZ_S = 5, SZ_D = 6 }; // vector registers: 128-bit, and zero-extending 32/64-bit

    // $probe: offset of loc_addr from `base` in loc_off, compared with `lim`.
    void emit_probe(uint32_t base, uint32_t lim) {
        w.local_get(loc_addr); w.local_get(base); w.u8(wasm::OP_I64_SUB);
        w.local_tee(loc_off); w.local_get(lim); w.u8(wasm::OP_I64_LT_U);
    }
    void emit_probe_tlb(bool is_write) {
        w.local_get(loc_addr);
        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_TLB_BASE);
        w.u8(wasm::OP_I64_SUB);
        w.local_tee(loc_off);
        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, is_write ? OFF_TLB_WLIM : OFF_TLB_LIM);
        w.u8(wasm::OP_I64_LT_U);
    }
    void emit_host_addr(uint32_t ptr) {
        w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64); w.local_get(ptr); w.u8(wasm::OP_I32_ADD);
    }
    void emit_host_addr_tlb() {
        w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64);
        w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, OFF_TLB_PTR);
        w.u8(wasm::OP_I32_ADD);
    }
    void emit_refill() {
        w.local_get(L_CPU); w.local_get(L_MEM); w.local_get(loc_addr); w.call(FN_REFILL);
    }

    // After an out-of-line access: a fault ends the region in front of the instruction,
    // which has changed nothing yet but registers it only loads. `extra` as in emit_exit.
    void emit_fault_check(uint32_t extra) {
        if (!check_memory) return;
        w.local_get(L_MEM); w.mem_op(wasm::OP_I32_LOAD, 2, OFF_FAULT_INFO);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            w.local_get(loc_steps); w.i64_const(static_cast<int64_t>(cur_left)); w.u8(wasm::OP_I64_SUB);
            w.local_set(loc_steps);
            w.i64_const(static_cast<int64_t>(cur_pc)); w.i32_const(WASMANY_EXIT_MEM_MISS);
            w.br(exit_depth(extra + 1u));
        w.u8(wasm::OP_END);
    }

    // Load from loc_addr + disp (disp < 16 - access size) for each of `count` registers.
    // Pushes i64 for sizes 0..3 and v128 for SZ_*.
    void emit_load_u(uint32_t size) {
        uint8_t type = size >= SZ_Q ? wasm::VAL_V128 : wasm::VAL_I64;
        auto load_op = [&]() {
            switch (size) {
                case 0: w.mem_op(wasm::OP_I64_LOAD8_U, 0, 0); break;
                case 1: w.mem_op(wasm::OP_I64_LOAD16_U, 0, 0); break;
                case 2: w.mem_op(wasm::OP_I64_LOAD32_U, 0, 0); break;
                case 3: w.mem_op(wasm::OP_I64_LOAD, 0, 0); break;
                case SZ_Q: w.simd_mem(wasm::V_LOAD, 0, 0); break;
                case SZ_S: w.simd_mem(wasm::V_LOAD32_ZERO, 0, 0); break;
                default:   w.simd_mem(wasm::V_LOAD64_ZERO, 0, 0); break;
            }
        };
        auto fast = [&](uint32_t ptr) { emit_host_addr(ptr); load_op(); };
        emit_probe(sp_based ? loc_stack_base : loc_heap_base, sp_based ? loc_stack_lim : loc_heap_lim);
        w.u8(wasm::OP_IF); w.u8(type);
            fast(sp_based ? loc_stack_ptr : loc_heap_ptr);
        w.u8(wasm::OP_ELSE);
            emit_probe(sp_based ? loc_heap_base : loc_stack_base, sp_based ? loc_heap_lim : loc_stack_lim);
            w.u8(wasm::OP_IF); w.u8(type);
                fast(sp_based ? loc_heap_ptr : loc_stack_ptr);
            w.u8(wasm::OP_ELSE);
                emit_probe_tlb(false);
                w.u8(wasm::OP_IF); w.u8(type);
                    emit_host_addr_tlb(); load_op();
                w.u8(wasm::OP_ELSE);
                    if (size >= SZ_Q) w.v128_const(0, 0);
                    w.local_get(L_MEM); w.local_get(loc_addr);
                    if (size < 3u) { w.call(FN_R8 + size); w.u8(wasm::OP_I64_EXTEND_I32_U); }
                    else if (size == SZ_S) { w.call(FN_R32); w.simd_lane(0x1c, 0); }
                    else w.call(FN_R64);
                    if (size == SZ_Q || size == SZ_D) w.simd_lane(wasm::V_I64X2_REPLACE, 0);
                    if (size == SZ_Q) {
                        w.local_get(L_MEM); w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_ADD);
                        w.call(FN_R64); w.simd_lane(wasm::V_I64X2_REPLACE, 1);
                    }
                    emit_refill();
                    emit_fault_check(3);
                w.u8(wasm::OP_END);
            w.u8(wasm::OP_END);
        w.u8(wasm::OP_END);
    }

    // Store `val_local` (i64 for sizes 0..3, v128 for SZ_*) at loc_addr.
    void emit_store(uint32_t size, uint32_t val_local) {
        auto store_op = [&]() {
            w.local_get(val_local);
            switch (size) {
                case 0: w.mem_op(wasm::OP_I64_STORE8, 0, 0); break;
                case 1: w.mem_op(wasm::OP_I64_STORE16, 0, 0); break;
                case 2: w.mem_op(wasm::OP_I64_STORE32, 0, 0); break;
                case 3: w.mem_op(wasm::OP_I64_STORE, 0, 0); break;
                case SZ_Q: w.simd_mem(wasm::V_STORE, 0, 0); break;
                case SZ_S: w.simd_mem(0x5a, 0, 0); w.u8(0); break;
                default:   w.simd_mem(0x5b, 0, 0); w.u8(0); break;
            }
        };
        auto fast = [&](uint32_t ptr) { emit_host_addr(ptr); store_op(); };
        emit_probe(sp_based ? loc_stack_base : loc_heap_base, sp_based ? loc_stack_lim : loc_heap_lim);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            fast(sp_based ? loc_stack_ptr : loc_heap_ptr);
        w.u8(wasm::OP_ELSE);
            emit_probe(sp_based ? loc_heap_base : loc_stack_base, sp_based ? loc_heap_lim : loc_stack_lim);
            w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                fast(sp_based ? loc_heap_ptr : loc_stack_ptr);
            w.u8(wasm::OP_ELSE);
                emit_probe_tlb(true); // 0 for read-only regions
                w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                    emit_host_addr_tlb(); store_op();
                w.u8(wasm::OP_ELSE);
                    // The helpers enforce read-only prefixes exactly as Tier-1 does.
                    w.local_get(L_MEM); w.local_get(loc_addr); w.local_get(val_local);
                    if (size >= SZ_Q) w.simd_lane(wasm::V_I64X2_EXTRACT, 0);
                    if (size < 3u || size == SZ_S) w.u8(wasm::OP_I32_WRAP_I64);
                    w.call(size == SZ_S ? FN_W32 : FN_W8 + (size < 3u ? size : 3u));
                    if (size == SZ_Q) {
                        w.local_get(L_MEM); w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_ADD);
                        w.local_get(val_local); w.simd_lane(wasm::V_I64X2_EXTRACT, 1);
                        w.call(FN_W64);
                    }
                    emit_refill();
                    emit_fault_check(3);
                w.u8(wasm::OP_END);
            w.u8(wasm::OP_END);
        w.u8(wasm::OP_END);
    }

    // B/H/S/D/Q vector register transfer; scale is log2 of the size.
    void emit_load_v(uint32_t rt, uint32_t scale) {
        if (scale < 2u) {
            begin_scalar(); emit_load_u(scale); setLo(rt);
        } else {
            emit_load_u(scale == 4u ? SZ_Q : scale == 2u ? SZ_S : SZ_D);
            setQ(rt);
        }
    }
    void emit_store_v(uint32_t rt, uint32_t scale) {
        if (scale < 2u) { getLo(rt); w.local_set(loc_t0); emit_store(scale, loc_t0); }
        else emit_store(scale == 4u ? SZ_Q : scale == 2u ? SZ_S : SZ_D, loc_v[rt]);
    }

#include "arm64_dbt_simd.inc"
#include "arm64_dbt_fpenv.inc"

    // ---- Flag & Condition Code Emission ----
    // Evaluate ARM64 condition `cc` from `loc_nzcv`, pushing i32 (0 or 1).
    void emit_cond(uint32_t cc) {
        if ((cc >> 1) == 7u) { // AL / NV
            w.i32_const(1);
            return;
        }
        switch (cc >> 1) {
            case 0: // Z
                w.local_get(loc_nzcv); w.i32_const(1 << 30); w.u8(wasm::OP_I32_AND);
                w.i32_const(0); w.u8(wasm::OP_I32_NE);
                break;
            case 1: // C
                w.local_get(loc_nzcv); w.i32_const(1 << 29); w.u8(wasm::OP_I32_AND);
                w.i32_const(0); w.u8(wasm::OP_I32_NE);
                break;
            case 2: // N
                w.local_get(loc_nzcv); w.i32_const(static_cast<int32_t>(1u << 31)); w.u8(wasm::OP_I32_AND);
                w.i32_const(0); w.u8(wasm::OP_I32_NE);
                break;
            case 3: // V
                w.local_get(loc_nzcv); w.i32_const(1 << 28); w.u8(wasm::OP_I32_AND);
                w.i32_const(0); w.u8(wasm::OP_I32_NE);
                break;
            case 4: // C && !Z  <==> (nzcv & 0x60000000) == 0x20000000
                w.local_get(loc_nzcv); w.i32_const(0x60000000); w.u8(wasm::OP_I32_AND);
                w.i32_const(0x20000000); w.u8(wasm::OP_I32_EQ);
                break;
            case 5: // N == V  <==> ((nzcv >> 31) & 1) == ((nzcv >> 28) & 1)
                w.local_get(loc_nzcv); w.i32_const(31); w.u8(wasm::OP_I32_SHR_U);
                w.local_get(loc_nzcv); w.i32_const(28); w.u8(wasm::OP_I32_SHR_U);
                w.i32_const(1); w.u8(wasm::OP_I32_AND);
                w.u8(wasm::OP_I32_EQ);
                break;
            case 6: // !Z && (N == V)
                w.local_get(loc_nzcv); w.i32_const(1 << 30); w.u8(wasm::OP_I32_AND);
                w.u8(wasm::OP_I32_EQZ);
                w.local_get(loc_nzcv); w.i32_const(31); w.u8(wasm::OP_I32_SHR_U);
                w.local_get(loc_nzcv); w.i32_const(28); w.u8(wasm::OP_I32_SHR_U);
                w.i32_const(1); w.u8(wasm::OP_I32_AND);
                w.u8(wasm::OP_I32_EQ);
                w.u8(wasm::OP_I32_AND);
                break;
        }
        if (cc & 1u) {
            w.u8(wasm::OP_I32_EQZ);
        }
    }

    // Compute `loc_t2 = a + b + carry` (with a in loc_t0, b in loc_t1, carry_val = 0, 1, or -1 for loc_nzcv C bit),
    // updating loc_nzcv if setFlags is true. Leaves result in loc_t2 (zero-extended if !sf).
    void emit_add_with_flags(bool sf, bool setFlags, int carry_mode) {
        if (sf) {
            // sum1 = a + b -> loc_t2
            w.local_get(loc_t0); w.local_get(loc_t1); w.u8(wasm::OP_I64_ADD); w.local_set(loc_t2);
            if (carry_mode != 0) {
                w.local_get(loc_t2);
                if (carry_mode == 1) {
                    w.i64_const(1);
                } else {
                    w.local_get(loc_nzcv); w.i32_const(29); w.u8(wasm::OP_I32_SHR_U);
                    w.i32_const(1); w.u8(wasm::OP_I32_AND);
                    w.u8(wasm::OP_I64_EXTEND_I32_U);
                }
                w.u8(wasm::OP_I64_ADD);
                w.local_set(loc_t3); // final sum in loc_t3; sum1 in loc_t2
            } else {
                w.local_get(loc_t2); w.local_set(loc_t3);
            }
            if (setFlags) {
                // N: (sum >> 63) << 31
                w.local_get(loc_t3); w.i64_const(63); w.u8(wasm::OP_I64_SHR_U);
                w.u8(wasm::OP_I32_WRAP_I64); w.i32_const(31); w.u8(wasm::OP_I32_SHL);
                // Z: (sum == 0) << 30
                w.local_get(loc_t3); w.u8(wasm::OP_I64_EQZ); w.i32_const(30); w.u8(wasm::OP_I32_SHL);
                w.u8(wasm::OP_I32_OR);
                // C: ((sum1 < a) | (sum < sum1)) << 29
                w.local_get(loc_t2); w.local_get(loc_t0); w.u8(wasm::OP_I64_LT_U);
                if (carry_mode != 0) {
                    w.local_get(loc_t3); w.local_get(loc_t2); w.u8(wasm::OP_I64_LT_U);
                    w.u8(wasm::OP_I32_OR);
                }
                w.i32_const(29); w.u8(wasm::OP_I32_SHL);
                w.u8(wasm::OP_I32_OR);
                // V: (((~(a ^ b)) & (a ^ sum)) >> 63) << 28
                w.local_get(loc_t0); w.local_get(loc_t1); w.u8(wasm::OP_I64_XOR);
                w.i64_const(-1); w.u8(wasm::OP_I64_XOR);
                w.local_get(loc_t0); w.local_get(loc_t3); w.u8(wasm::OP_I64_XOR);
                w.u8(wasm::OP_I64_AND);
                w.i64_const(63); w.u8(wasm::OP_I64_SHR_U);
                w.u8(wasm::OP_I32_WRAP_I64); w.i32_const(28); w.u8(wasm::OP_I32_SHL);
                w.u8(wasm::OP_I32_OR);
                w.local_set(loc_nzcv);
            }
            w.local_get(loc_t3); w.local_set(loc_t2);
        } else {
            // 32-bit: widen both to unsigned 64-bit, add in 64-bit -> carry is bit 32!
            w.local_get(loc_t0); emit_mask32(); w.local_set(loc_t0);
            w.local_get(loc_t1); emit_mask32(); w.local_set(loc_t1);
            w.local_get(loc_t0); w.local_get(loc_t1); w.u8(wasm::OP_I64_ADD);
            if (carry_mode == 1) {
                w.i64_const(1); w.u8(wasm::OP_I64_ADD);
            } else if (carry_mode < 0) {
                w.local_get(loc_nzcv); w.i32_const(29); w.u8(wasm::OP_I32_SHR_U);
                w.i32_const(1); w.u8(wasm::OP_I32_AND);
                w.u8(wasm::OP_I64_EXTEND_I32_U);
                w.u8(wasm::OP_I64_ADD);
            }
            w.local_tee(loc_t3); // s64 in loc_t3
            emit_mask32();
            w.local_set(loc_t2); // res32 (zero-extended) in loc_t2
            if (setFlags) {
                w.local_get(loc_t2); w.u8(wasm::OP_I32_WRAP_I64); w.local_set(loc_i32_0);
                // N
                w.local_get(loc_i32_0); w.i32_const(static_cast<int32_t>(0x80000000u)); w.u8(wasm::OP_I32_AND);
                // Z
                w.local_get(loc_i32_0); w.u8(wasm::OP_I32_EQZ); w.i32_const(30); w.u8(wasm::OP_I32_SHL);
                w.u8(wasm::OP_I32_OR);
                // C: (s64 >> 32) << 29
                w.local_get(loc_t3); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
                w.u8(wasm::OP_I32_WRAP_I64); w.i32_const(1); w.u8(wasm::OP_I32_AND);
                w.i32_const(29); w.u8(wasm::OP_I32_SHL);
                w.u8(wasm::OP_I32_OR);
                // V
                w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64);
                w.local_get(loc_t1); w.u8(wasm::OP_I32_WRAP_I64);
                w.u8(wasm::OP_I32_XOR); w.i32_const(-1); w.u8(wasm::OP_I32_XOR);
                w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64);
                w.local_get(loc_i32_0); w.u8(wasm::OP_I32_XOR);
                w.u8(wasm::OP_I32_AND);
                w.i32_const(31); w.u8(wasm::OP_I32_SHR_U);
                w.i32_const(28); w.u8(wasm::OP_I32_SHL);
                w.u8(wasm::OP_I32_OR);
                w.local_set(loc_nzcv);
            }
        }
    }

    // Sub: a - b = a + ~b + 1 (a in loc_t0, b in loc_t1) -> result in loc_t2.
    void emit_sub_with_flags(bool sf, bool setFlags) {
        w.local_get(loc_t1);
        w.i64_const(-1);
        w.u8(wasm::OP_I64_XOR);
        if (!sf) emit_mask32();
        w.local_set(loc_t1);
        emit_add_with_flags(sf, setFlags, 1);
    }

    // Shift value on top of stack (i64) by immediate `amt` with `stype` (0=LSL,1=LSR,2=ASR,3=ROR).
    void emit_shift_imm(uint32_t stype, uint32_t amt, bool sf) {
        if (!sf) {
            w.u8(wasm::OP_I32_WRAP_I64);
            amt &= 31u;
            if (amt != 0) {
                w.i32_const(static_cast<int32_t>(amt));
                switch (stype) {
                    case 0: w.u8(wasm::OP_I32_SHL); break;
                    case 1: w.u8(wasm::OP_I32_SHR_U); break;
                    case 2: w.u8(wasm::OP_I32_SHR_S); break;
                    case 3: w.u8(wasm::OP_I32_ROTR); break;
                }
            }
            w.u8(wasm::OP_I64_EXTEND_I32_U);
            return;
        }
        amt &= 63u;
        if (amt == 0) return;
        w.i64_const(static_cast<int64_t>(amt));
        switch (stype) {
            case 0: w.u8(wasm::OP_I64_SHL); break;
            case 1: w.u8(wasm::OP_I64_SHR_U); break;
            case 2: w.u8(wasm::OP_I64_SHR_S); break;
            case 3: w.u8(wasm::OP_I64_ROTR); break;
        }
    }

    // Extend value on top of stack (i64) per ARM64 `opt` (0..7) and `shift`.
    void emit_extend(uint32_t opt, uint32_t shift, bool sf) {
        switch (opt) {
            case 0: w.i64_const(0xff); w.u8(wasm::OP_I64_AND); break;
            case 1: w.i64_const(0xffff); w.u8(wasm::OP_I64_AND); break;
            case 2: emit_mask32(); break;
            case 3: break;
            case 4: w.i64_const(56); w.u8(wasm::OP_I64_SHL); w.i64_const(56); w.u8(wasm::OP_I64_SHR_S); break;
            case 5: w.i64_const(48); w.u8(wasm::OP_I64_SHL); w.i64_const(48); w.u8(wasm::OP_I64_SHR_S); break;
            case 6: w.i64_const(32); w.u8(wasm::OP_I64_SHL); w.i64_const(32); w.u8(wasm::OP_I64_SHR_S); break;
            case 7: break;
        }
        if (shift != 0) {
            w.i64_const(static_cast<int64_t>(shift));
            w.u8(wasm::OP_I64_SHL);
        }
        if (!sf) emit_mask32();
    }

    // Emit high 64 bits of unsigned 64x64 multiply: loc_t0 * loc_t1 -> pushes i64.
    void emit_umul64_hi() {
        // a0 = t0 & 0xffffffff, a1 = t0 >> 32, b0 = t1 & 0xffffffff, b1 = t1 >> 32
        // p00 = a0 * b0 (loc_t2), p01 = a0 * b1 (loc_t3), p10 = a1 * b0 (loc_addr), p11 = a1 * b1 (loc_off)
        // Wait: reuse loc_t2, loc_t3, loc_addr, loc_off safely (all scratch locals!)
        // loc_t2 = (t0 & ffffffff) * (t1 & ffffffff)
        w.local_get(loc_t0); emit_mask32();
        w.local_get(loc_t1); emit_mask32();
        w.u8(wasm::OP_I64_MUL); w.local_set(loc_t2);
        // loc_t3 = (t0 & ffffffff) * (t1 >> 32)
        w.local_get(loc_t0); emit_mask32();
        w.local_get(loc_t1); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
        w.u8(wasm::OP_I64_MUL); w.local_set(loc_t3);
        // loc_addr = (t0 >> 32) * (t1 & ffffffff)
        w.local_get(loc_t0); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
        w.local_get(loc_t1); emit_mask32();
        w.u8(wasm::OP_I64_MUL); w.local_set(loc_addr);
        // loc_off = (t0 >> 32) * (t1 >> 32)
        w.local_get(loc_t0); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
        w.local_get(loc_t1); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
        w.u8(wasm::OP_I64_MUL); w.local_set(loc_off);
        // mid = (p00 >> 32) + (p01 & ffffffff) + (p10 & ffffffff)
        w.local_get(loc_t2); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
        w.local_get(loc_t3); emit_mask32(); w.u8(wasm::OP_I64_ADD);
        w.local_get(loc_addr); emit_mask32(); w.u8(wasm::OP_I64_ADD);
        w.i64_const(32); w.u8(wasm::OP_I64_SHR_U);
        // + p11 + (p01 >> 32) + (p10 >> 32)
        w.local_get(loc_off); w.u8(wasm::OP_I64_ADD);
        w.local_get(loc_t3); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U); w.u8(wasm::OP_I64_ADD);
        w.local_get(loc_addr); w.i64_const(32); w.u8(wasm::OP_I64_SHR_U); w.u8(wasm::OP_I64_ADD);
    }

    // Emit jump from inside block `bi` (at `cur_pc`) to `target_pc` (with `target_blk` = find_block(target_pc)).
    // `extra_depth` is number of surrounding `if`/`block` scopes inside block `bi`.
    void emit_branch_to(uint32_t bi, uint64_t cur_pc, uint64_t target_pc, int16_t target_blk, uint32_t extra_depth) {
        if (target_blk < 0) {
            emit_exit_static(target_pc, WASMANY_EXIT_CONTINUE, extra_depth);
            return;
        }
        // Any guest loop contains a transfer to a lower or equal PC, so checking those is enough.
        if (target_pc <= cur_pc) {
            emit_budget_check(extra_depth, [&]() { w.i64_const(static_cast<int64_t>(target_pc)); });
        }
        uint32_t t = static_cast<uint32_t>(target_blk);
        if (t == bi) {
            w.br(extra_depth); // the block's private loop
        } else if (t > bi) {
            w.br(t - bi - 1u + self_wrap + extra_depth); // end of the label in front of block t
        } else {
            w.i32_const(static_cast<int32_t>(t));
            w.local_set(loc_bb);
            w.br(num_blocks - 1u - bi + self_wrap + extra_depth);
        }
    }

    // Branch from block `bi` to block `k` if loc_t0 is its address.
    void emit_branch_if_target(uint32_t bi, uint32_t k) {
        w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(blocks[k].start_pc)); w.u8(wasm::OP_I64_EQ);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            if (k > bi) w.br(k - bi + self_wrap);
            else {
                w.i32_const(static_cast<int32_t>(k)); w.local_set(loc_bb);
                w.br(num_blocks - bi + self_wrap);
            }
        w.u8(wasm::OP_END);
    }

    // Falling into the next block needs no branch unless a private loop is open.
    bool falls_through(uint32_t bi, uint64_t target_pc, uint64_t cur_pc, int16_t blk) const {
        return blk == static_cast<int16_t>(bi + 1) && target_pc > cur_pc && self_wrap == 0u;
    }

    // Try emitting a fused (CMP/SUBS/CMN/ADDS/TST + B.cond) when NZCV is dead after the branch!
    // Returns true if emitted both instructions (caller skips the B.cond).
    bool try_emit_fused_cmp_bcond(uint32_t bi, uint32_t cmp_ins, uint32_t br_ins, uint64_t br_pc) {
        const BasicBlock& bb = blocks[bi];
        if (bb.nzcv_live_out) return false; // Flags live out (e.g. external exit) -> keep exact NZCV!

        uint32_t cc = br_ins & 0xfu;
        // Skip rare V-flag-only conditions (VS/VC = 6/7) and AL/NV (14/15)
        if ((cc >> 1) == 3u || (cc >> 1) == 7u) return false;

        uint32_t op0 = (cmp_ins >> 25) & 0xfu;
        bool sf = (cmp_ins >> 31) != 0;
        uint32_t rd = cmp_ins & 31u;
        uint32_t rn = (cmp_ins >> 5) & 31u;

        // Case A: SUBS / CMP (imm or shifted reg)
        bool is_sub_cmp = false;
        bool is_tst = false;
        uint64_t imm_val = 0;
        bool rhs_is_imm = false;
        uint32_t rm = 0, stype = 0, imm6 = 0;

        if ((op0 & 0xeu) == 0x8u) {
            uint32_t sub = (cmp_ins >> 23) & 7u;
            if ((sub == 2u || sub == 3u) && ((cmp_ins >> 30) & 1u) == 1u && ((cmp_ins >> 29) & 1u) == 1u) {
                // SUBS imm
                is_sub_cmp = true;
                rhs_is_imm = true;
                imm_val = (cmp_ins >> 10) & 0xfffu;
                if ((cmp_ins >> 22) & 1u) imm_val <<= 12;
            } else if (sub == 4u && ((cmp_ins >> 29) & 3u) == 3u && (cc <= 1u)) {
                // ANDS / TST imm + B.EQ / B.NE
                if (decode_bitmasks((cmp_ins >> 22) & 1u, (cmp_ins >> 10) & 0x3fu, (cmp_ins >> 16) & 0x3fu, sf, &imm_val)) {
                    is_tst = true;
                    rhs_is_imm = true;
                }
            }
        } else if ((op0 & 0x7u) == 0x5u) {
            uint32_t op1 = (cmp_ins >> 28) & 1u;
            uint32_t op2 = (cmp_ins >> 21) & 0xfu;
            if (op1 == 0u && (op2 & 9u) == 8u && ((cmp_ins >> 30) & 1u) == 1u && ((cmp_ins >> 29) & 1u) == 1u) {
                // SUBS shifted reg
                is_sub_cmp = true;
                rhs_is_imm = false;
                rm = (cmp_ins >> 16) & 31u;
                stype = (cmp_ins >> 22) & 3u;
                imm6 = (cmp_ins >> 10) & 0x3fu;
            } else if (op1 == 0u && (op2 & 8u) == 0u && ((cmp_ins >> 29) & 3u) == 3u && ((cmp_ins >> 21) & 1u) == 0u && (cc <= 1u)) {
                // ANDS / TST shifted reg + B.EQ / B.NE
                is_tst = true;
                rhs_is_imm = false;
                rm = (cmp_ins >> 16) & 31u;
                stype = (cmp_ins >> 22) & 3u;
                imm6 = (cmp_ins >> 10) & 0x3fu;
            }
        }

        if (!is_sub_cmp && !is_tst) return false;

        // Only fuse if cc is clean direct comparison (not MI/PL on SUBS which depends on sign bit of diff)
        if (is_sub_cmp && (cc >> 1) == 2u) return false;

        // Materialize LHS -> loc_t0, RHS -> loc_t1
        if (is_sub_cmp && rhs_is_imm) emit_getXSP(rn);
        else emit_getX(rn);
        if (!sf) emit_mask32();
        w.local_set(loc_t0);

        if (rhs_is_imm) {
            w.i64_const(static_cast<int64_t>(sf ? imm_val : (imm_val & 0xffffffffULL)));
            w.local_set(loc_t1);
        } else {
            emit_getX(rm);
            emit_shift_imm(stype, imm6, sf);
            if (!sf) emit_mask32();
            w.local_set(loc_t1);
        }

        // If rd != 31, still write result of SUBS/ANDS to rd!
        if (rd != 31u) {
            w.local_get(loc_t0);
            w.local_get(loc_t1);
            w.u8(is_sub_cmp ? wasm::OP_I64_SUB : wasm::OP_I64_AND);
            if (!sf) emit_mask32();
            emit_setX(rd);
        }

        // Emit native Wasm comparison (pushes i32 0/1)
        if (is_tst) {
            w.local_get(loc_t0);
            w.local_get(loc_t1);
            w.u8(wasm::OP_I64_AND);
            if (!sf) {
                w.u8(wasm::OP_I32_WRAP_I64);
                w.u8(wasm::OP_I32_EQZ);
            } else {
                w.u8(wasm::OP_I64_EQZ);
            }
            if (cc == 1u) w.u8(wasm::OP_I32_EQZ); // NE
        } else {
            if (sf) {
                w.local_get(loc_t0);
                w.local_get(loc_t1);
                switch (cc) {
                    case 0:  w.u8(wasm::OP_I64_EQ);   break; // EQ
                    case 1:  w.u8(wasm::OP_I64_NE);   break; // NE
                    case 2:  w.u8(wasm::OP_I64_GE_U); break; // CS/HS
                    case 3:  w.u8(wasm::OP_I64_LT_U); break; // CC/LO
                    case 8:  w.u8(wasm::OP_I64_GT_U); break; // HI
                    case 9:  w.u8(wasm::OP_I64_LE_U); break; // LS
                    case 10: w.u8(wasm::OP_I64_GE_S); break; // GE
                    case 11: w.u8(wasm::OP_I64_LT_S); break; // LT
                    case 12: w.u8(wasm::OP_I64_GT_S); break; // GT
                    case 13: w.u8(wasm::OP_I64_LE_S); break; // LE
                }
            } else {
                w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64);
                w.local_get(loc_t1); w.u8(wasm::OP_I32_WRAP_I64);
                switch (cc) {
                    case 0:  w.u8(wasm::OP_I32_EQ);   break;
                    case 1:  w.u8(wasm::OP_I32_NE);   break;
                    case 2:  w.u8(wasm::OP_I32_GE_U); break;
                    case 3:  w.u8(wasm::OP_I32_LT_U); break;
                    case 8:  w.u8(wasm::OP_I32_GT_U); break;
                    case 9:  w.u8(wasm::OP_I32_LE_U); break;
                    case 10: w.u8(wasm::OP_I32_GE_S); break;
                    case 11: w.u8(wasm::OP_I32_LT_S); break;
                    case 12: w.u8(wasm::OP_I32_GT_S); break;
                    case 13: w.u8(wasm::OP_I32_LE_S); break;
                }
            }
        }

        // Branch taken vs fallthrough
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            emit_branch_to(bi, br_pc, bb.taken_pc, bb.succ_taken, 1);
        w.u8(wasm::OP_END);
        // Fallthrough
        if (!falls_through(bi, bb.fall_pc, br_pc, bb.succ_fall)) {
            emit_branch_to(bi, br_pc, bb.fall_pc, bb.succ_fall, 0);
        }
        return true;
    }

    // ---- Main Instruction Emitter ----
    void emit_insn(uint32_t bi, uint32_t ins, uint64_t pc) {
        const BasicBlock& bb = blocks[bi];
        uint32_t op0 = (ins >> 25) & 0xfu;

        // 1. Data Processing -- Immediate
        if ((op0 & 0xeu) == 0x8u) {
            uint32_t sub = (ins >> 23) & 7u;
            bool sf = (ins >> 31) != 0;
            uint32_t rd = ins & 31u;
            uint32_t rn = (ins >> 5) & 31u;
            switch (sub) {
                case 0:
                case 1: { // ADR / ADRP
                    uint64_t immlo = (ins >> 29) & 3u;
                    uint64_t immhi = (ins >> 5) & 0x7ffffu;
                    int64_t imm = sext((immhi << 2) | immlo, 21);
                    uint64_t val = sf ? static_cast<uint64_t>(static_cast<int64_t>(pc & ~0xfffULL) + (imm * 4096))
                                      : static_cast<uint64_t>(static_cast<int64_t>(pc) + imm);
                    if (rd != 31u) {
                        w.i64_const(static_cast<int64_t>(val));
                        emit_setX(rd);
                    }
                    return;
                }
                case 2:
                case 3: { // ADD/SUB/ADDS/SUBS imm
                    bool isSub = ((ins >> 30) & 1u) != 0;
                    bool setFlags = ((ins >> 29) & 1u) != 0;
                    uint64_t imm = (ins >> 10) & 0xfffu;
                    if ((ins >> 22) & 1u) imm <<= 12;
                    if (!setFlags) {
                        emit_getXSP(rn);
                        if (imm != 0) {
                            w.i64_const(static_cast<int64_t>(imm));
                            w.u8(isSub ? wasm::OP_I64_SUB : wasm::OP_I64_ADD);
                        }
                        if (!sf) emit_mask32();
                        emit_setXSP(rd);
                    } else {
                        emit_getXSP(rn); w.local_set(loc_t0);
                        w.i64_const(static_cast<int64_t>(imm)); w.local_set(loc_t1);
                        if (isSub) emit_sub_with_flags(sf, true);
                        else emit_add_with_flags(sf, true, 0);
                        if (rd != 31u) { w.local_get(loc_t2); emit_setX(rd); }
                    }
                    return;
                }
                case 4: { // Logical imm
                    uint32_t opc = (ins >> 29) & 3u;
                    uint64_t imm = 0;
                    decode_bitmasks((ins >> 22) & 1u, (ins >> 10) & 0x3fu, (ins >> 16) & 0x3fu, sf, &imm);
                    emit_getX(rn);
                    if (!sf) emit_mask32();
                    w.i64_const(static_cast<int64_t>(imm));
                    switch (opc) {
                        case 0: w.u8(wasm::OP_I64_AND); break;
                        case 1: w.u8(wasm::OP_I64_OR);  break;
                        case 2: w.u8(wasm::OP_I64_XOR); break;
                        case 3:
                            w.u8(wasm::OP_I64_AND);
                            if (!sf) emit_mask32();
                            w.local_tee(loc_t2);
                            emit_setX(rd);
                            // Set N, Z; clear C, V
                            w.local_get(loc_t2);
                            w.i64_const(sf ? 63 : 31); w.u8(wasm::OP_I64_SHR_U);
                            w.u8(wasm::OP_I32_WRAP_I64); w.i32_const(31); w.u8(wasm::OP_I32_SHL);
                            w.local_get(loc_t2); w.u8(wasm::OP_I64_EQZ);
                            w.i32_const(30); w.u8(wasm::OP_I32_SHL);
                            w.u8(wasm::OP_I32_OR);
                            w.local_set(loc_nzcv);
                            return;
                    }
                    if (!sf) emit_mask32();
                    emit_setXSP(rd);
                    return;
                }
                case 5: { // MOVN / MOVZ / MOVK
                    uint32_t opc = (ins >> 29) & 3u;
                    uint32_t sh = ((ins >> 21) & 3u) * 16u;
                    uint64_t imm16 = (ins >> 5) & 0xffffu;
                    if (rd == 31u) return;
                    if (opc == 0u) {
                        uint64_t v = ~(imm16 << sh);
                        if (!sf) v = static_cast<uint32_t>(v);
                        w.i64_const(static_cast<int64_t>(v));
                    } else if (opc == 2u) {
                        uint64_t v = imm16 << sh;
                        if (!sf) v = static_cast<uint32_t>(v);
                        w.i64_const(static_cast<int64_t>(v));
                    } else {
                        emit_getX(rd);
                        uint64_t keep = ~(0xffffULL << sh);
                        w.i64_const(static_cast<int64_t>(keep));
                        w.u8(wasm::OP_I64_AND);
                        if (imm16 != 0) {
                            w.i64_const(static_cast<int64_t>(imm16 << sh));
                            w.u8(wasm::OP_I64_OR);
                        }
                        if (!sf) emit_mask32();
                    }
                    emit_setX(rd);
                    return;
                }
                case 6: { // SBFM / BFM / UBFM
                    uint32_t opc = (ins >> 29) & 3u;
                    uint32_t immr = (ins >> 16) & 0x3fu;
                    uint32_t imms = (ins >> 10) & 0x3fu;
                    uint32_t width = sf ? 64u : 32u;
                    uint64_t maskAll = sf ? ~0ULL : 0xffffffffULL;
                    if (rd == 31u) return;

                    if (imms >= immr) {
                        uint32_t bw = imms - immr + 1u;
                        uint64_t fmask = (bw == 64u) ? ~0ULL : ((1ULL << bw) - 1ULL);
                        emit_getX(rn);
                        if (!sf) emit_mask32();
                        if (immr != 0) {
                            w.i64_const(static_cast<int64_t>(immr));
                            w.u8(wasm::OP_I64_SHR_U);
                        }
                        if (opc == 0u) { // SBFM
                            if (bw < 64u) {
                                w.i64_const(static_cast<int64_t>(64u - bw));
                                w.u8(wasm::OP_I64_SHL);
                                w.i64_const(static_cast<int64_t>(64u - bw));
                                w.u8(wasm::OP_I64_SHR_S);
                            }
                            if (!sf) emit_mask32();
                        } else if (opc == 2u) { // UBFM
                            if (bw < 64u) {
                                w.i64_const(static_cast<int64_t>(fmask));
                                w.u8(wasm::OP_I64_AND);
                            }
                        } else { // BFM
                            if (bw < 64u) {
                                w.i64_const(static_cast<int64_t>(fmask));
                                w.u8(wasm::OP_I64_AND);
                            }
                            w.local_set(loc_t0);
                            emit_getX(rd);
                            w.i64_const(static_cast<int64_t>(maskAll & ~fmask));
                            w.u8(wasm::OP_I64_AND);
                            w.local_get(loc_t0);
                            w.u8(wasm::OP_I64_OR);
                        }
                    } else {
                        uint32_t bw = imms + 1u;
                        uint32_t sh = width - immr;
                        uint64_t fmask = (bw == 64u) ? ~0ULL : ((1ULL << bw) - 1ULL);
                        emit_getX(rn);
                        if (bw < 64u) {
                            w.i64_const(static_cast<int64_t>(fmask));
                            w.u8(wasm::OP_I64_AND);
                        }
                        if (opc == 0u) { // SBFM
                            uint32_t top = sh + bw;
                            w.i64_const(static_cast<int64_t>(sh));
                            w.u8(wasm::OP_I64_SHL);
                            if (top < 64u) {
                                w.i64_const(static_cast<int64_t>(64u - top));
                                w.u8(wasm::OP_I64_SHL);
                                w.i64_const(static_cast<int64_t>(64u - top));
                                w.u8(wasm::OP_I64_SHR_S);
                            }
                            if (!sf) emit_mask32();
                        } else if (opc == 2u) { // UBFM
                            w.i64_const(static_cast<int64_t>(sh));
                            w.u8(wasm::OP_I64_SHL);
                            if (!sf) emit_mask32();
                        } else { // BFM
                            w.i64_const(static_cast<int64_t>(sh));
                            w.u8(wasm::OP_I64_SHL);
                            w.local_set(loc_t0);
                            emit_getX(rd);
                            w.i64_const(static_cast<int64_t>(maskAll & ~(fmask << sh)));
                            w.u8(wasm::OP_I64_AND);
                            w.local_get(loc_t0);
                            w.u8(wasm::OP_I64_OR);
                            if (!sf) emit_mask32();
                        }
                    }
                    emit_setX(rd);
                    return;
                }
                case 7: { // EXTR
                    uint32_t rm = (ins >> 16) & 31u;
                    uint32_t imms = (ins >> 10) & 0x3fu;
                    if (rd == 31u) return;
                    if (imms == 0u) {
                        emit_getX(rm);
                        if (!sf) emit_mask32();
                        emit_setX(rd);
                        return;
                    }
                    if (sf) {
                        emit_getX(rm); w.i64_const(static_cast<int64_t>(imms)); w.u8(wasm::OP_I64_SHR_U);
                        emit_getX(rn); w.i64_const(static_cast<int64_t>(64u - imms)); w.u8(wasm::OP_I64_SHL);
                        w.u8(wasm::OP_I64_OR);
                    } else {
                        emit_getX(rm); w.u8(wasm::OP_I32_WRAP_I64);
                        w.i32_const(static_cast<int32_t>(imms)); w.u8(wasm::OP_I32_SHR_U);
                        emit_getX(rn); w.u8(wasm::OP_I32_WRAP_I64);
                        w.i32_const(static_cast<int32_t>(32u - imms)); w.u8(wasm::OP_I32_SHL);
                        w.u8(wasm::OP_I32_OR);
                        w.u8(wasm::OP_I64_EXTEND_I32_U);
                    }
                    emit_setX(rd);
                    return;
                }
            }
            return;
        }

        // 2. Branches & System
        if ((op0 & 0xeu) == 0xau) {
            if ((ins & 0x7c000000u) == 0x14000000u) { // B / BL
                bool isBL = (ins >> 31) != 0;
                if (isBL) {
                    w.i64_const(static_cast<int64_t>(pc + 4));
                    emit_setX(30u);
                }
                {
                    if (!falls_through(bi, bb.taken_pc, pc, bb.succ_taken)) {
                        emit_branch_to(bi, pc, bb.taken_pc, bb.succ_taken, 0);
                    }
                }
                return;
            }
            if ((ins & 0x7e000000u) == 0x34000000u) { // CBZ / CBNZ
                bool sf = (ins >> 31) != 0;
                bool isNZ = ((ins >> 24) & 1u) != 0;
                uint32_t rt = ins & 31u;
                emit_getX(rt);
                if (!sf) {
                    w.u8(wasm::OP_I32_WRAP_I64);
                    w.i32_const(0);
                    w.u8(isNZ ? wasm::OP_I32_NE : wasm::OP_I32_EQ);
                } else {
                    w.u8(wasm::OP_I64_EQZ);
                    if (isNZ) w.u8(wasm::OP_I32_EQZ);
                }
                w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                    emit_branch_to(bi, pc, bb.taken_pc, bb.succ_taken, 1);
                w.u8(wasm::OP_END);
                if (!falls_through(bi, bb.fall_pc, pc, bb.succ_fall)) {
                    emit_branch_to(bi, pc, bb.fall_pc, bb.succ_fall, 0);
                }
                return;
            }
            if ((ins & 0x7e000000u) == 0x36000000u) { // TBZ / TBNZ
                uint32_t bit = (((ins >> 31) & 1u) << 5) | ((ins >> 19) & 0x1fu);
                bool isNZ = ((ins >> 24) & 1u) != 0;
                uint32_t rt = ins & 31u;
                emit_getX(rt);
                if (bit != 0) {
                    w.i64_const(static_cast<int64_t>(bit));
                    w.u8(wasm::OP_I64_SHR_U);
                }
                w.u8(wasm::OP_I32_WRAP_I64);
                w.i32_const(1);
                w.u8(wasm::OP_I32_AND);
                if (!isNZ) w.u8(wasm::OP_I32_EQZ);
                w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                    emit_branch_to(bi, pc, bb.taken_pc, bb.succ_taken, 1);
                w.u8(wasm::OP_END);
                if (!falls_through(bi, bb.fall_pc, pc, bb.succ_fall)) {
                    emit_branch_to(bi, pc, bb.fall_pc, bb.succ_fall, 0);
                }
                return;
            }
            if ((ins & 0xff000010u) == 0x54000000u) { // B.cond
                emit_cond(ins & 0xfu);
                w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                    emit_branch_to(bi, pc, bb.taken_pc, bb.succ_taken, 1);
                w.u8(wasm::OP_END);
                if (!falls_through(bi, bb.fall_pc, pc, bb.succ_fall)) {
                    emit_branch_to(bi, pc, bb.fall_pc, bb.succ_fall, 0);
                }
                return;
            }
            if ((ins & 0xfe000000u) == 0xd6000000u) { // BR / BLR / RET / RETAA / RETAB
                uint32_t opc = (ins >> 21) & 0xfu;
                uint32_t rn = (ins >> 5) & 31u;
                bool ret = opc == 2u;
                if ((ins & 0xfffffbffu) == 0xd65f0bffu) { rn = 30u; ret = true; }
                emit_getX(rn); w.local_set(loc_t0); // read target BEFORE overwriting X30!
                if (opc == 1u || opc == 9u) {
                    w.i64_const(static_cast<int64_t>(pc + 4));
                    emit_setX(30u);
                }
                if (!ret) {
                    bool back = false;
                    for (int16_t t : bb.ic) back |= t >= 0 && blocks[t].start_pc <= pc;
                    if (back) emit_budget_check(0, [&]() { w.local_get(loc_t0); });
                    for (int16_t t : bb.ic) if (t >= 0) emit_branch_if_target(bi, static_cast<uint32_t>(t));
                    if (bb.ic_learn) {
                        w.local_get(L_CPU); w.i64_const(static_cast<int64_t>(pc)); w.mem_op(wasm::OP_I64_STORE, 3, OFF_IC_SITE);
                    }
                }
                bool checked = false;
                for (uint32_t k = 0; ret && k < num_blocks; k++) {
                    if (!blocks[k].ret_site) continue;
                    if (!checked) {
                        emit_budget_check(0, [&]() { w.local_get(loc_t0); });
                        checked = true;
                    }
                    emit_branch_if_target(bi, k);
                }
                w.local_get(loc_t0); w.local_set(loc_pc);
                emit_exit(!ret && bb.ic_learn ? WASMANY_EXIT_IC_MISS : WASMANY_EXIT_CONTINUE, 0);
                return;
            }
            if ((ins & 0xffc00000u) == 0xd5000000u) { // System (MRS / MSR / NOP / barriers)
                if ((ins & 0xfff00000u) == 0xd5300000u) {
                    uint32_t rt = ins & 31u;
                    uint32_t sysreg = (ins >> 5) & 0x7fffu;
                    if (sysreg == 0x5f01u || sysreg == 0x5f02u || sysreg == 0x5f05u || sysreg == 0x5f06u) {
                        // prev = cpu->last_cntvct; if (prev == 0) prev = 1000000000;
                        w.i64_const(1000000000LL);
                        w.local_get(L_CPU);
                        w.mem_op(wasm::OP_I64_LOAD, 3, OFF_LAST_CNTVCT);
                        w.local_tee(loc_t0);
                        w.local_get(loc_t0);
                        w.u8(wasm::OP_I64_EQZ);
                        w.u8(wasm::OP_SELECT);
                        w.local_set(loc_t0); // loc_t0 = prev
                        // z = prev + 0x9E3779B97F4A7C15
                        w.local_get(loc_t0);
                        w.i64_const(static_cast<int64_t>(0x9E3779B97F4A7C15ULL));
                        w.u8(wasm::OP_I64_ADD);
                        w.local_tee(loc_t1);
                        w.local_get(loc_t1); w.i64_const(30); w.u8(wasm::OP_I64_SHR_U);
                        w.u8(wasm::OP_I64_XOR);
                        w.i64_const(static_cast<int64_t>(0xBF58476D1CE4E5B9ULL));
                        w.u8(wasm::OP_I64_MUL);
                        w.local_tee(loc_t1);
                        w.local_get(loc_t1); w.i64_const(27); w.u8(wasm::OP_I64_SHR_U);
                        w.u8(wasm::OP_I64_XOR);
                        w.i64_const(static_cast<int64_t>(0x94D049BB133111EBULL));
                        w.u8(wasm::OP_I64_MUL);
                        w.local_tee(loc_t1);
                        w.local_get(loc_t1); w.i64_const(31); w.u8(wasm::OP_I64_SHR_U);
                        w.u8(wasm::OP_I64_XOR);
                        w.i64_const(0x3FF);
                        w.u8(wasm::OP_I64_AND);
                        w.i64_const(17);
                        w.u8(wasm::OP_I64_ADD);
                        w.local_get(loc_t0);
                        w.u8(wasm::OP_I64_ADD);
                        w.local_set(loc_t0); // loc_t0 = next
                        w.local_get(L_CPU);
                        w.local_get(loc_t0);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_LAST_CNTVCT);
                        if (rt != 31u) {
                            w.local_get(loc_t0);
                            emit_setX(rt);
                        }
                    } else if (rt != 31u) {
                        if (sysreg == 0x5e83u || sysreg == 0x5e82u) {
                            w.local_get(L_CPU);
                            w.mem_op(wasm::OP_I64_LOAD, 3, OFF_TPIDR);
                        } else if (sysreg == 0x5a10u) {
                            w.local_get(loc_nzcv);
                            w.i32_const(static_cast<int32_t>(0xf0000000u));
                            w.u8(wasm::OP_I32_AND);
                            w.u8(wasm::OP_I64_EXTEND_I32_U);
                        } else if (sysreg == 0x5f00u) {
                            w.i64_const(1000000000LL);
                        } else if (sysreg == 0x5807u) {
                            w.i64_const(0x04LL);
                        } else if (sysreg == 0x5801u) {
                            w.i64_const(static_cast<int64_t>(0x9444c004ULL));
                        } else {
                            w.i64_const(0);
                        }
                        emit_setX(rt);
                    }
                } else if ((ins & 0xfff00000u) == 0xd5100000u) {
                    uint32_t rt = ins & 31u;
                    uint32_t sysreg = (ins >> 5) & 0x7fffu;
                    if (sysreg == 0x5a10u) {
                        emit_getX(rt);
                        w.u8(wasm::OP_I32_WRAP_I64);
                        w.i32_const(static_cast<int32_t>(0xf0000000u));
                        w.u8(wasm::OP_I32_AND);
                        w.local_set(loc_nzcv);
                    } else if (sysreg == 0x5e82u) {
                        w.local_get(L_CPU);
                        emit_getX(rt);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_TPIDR);
                    }
                }
                return;
            }
            return;
        }

        // 3. Loads and Stores
        if ((op0 & 0x5u) == 0x4u) {
            uint32_t rt = ins & 31u;
            uint32_t rn = (ins >> 5) & 31u;
            sp_based = (rn == 31u || rn == 29u) && (ins & 0x3b000000u) != 0x18000000u;
            VecStruct vs;
            if ((ins & 0xbe000000u) == 0x0c000000u && decode_vec_struct(ins, vs)) {
                emit_vec_struct(ins, vs);
                return;
            }

            // 3a. Load literal
            if ((ins & 0x3b000000u) == 0x18000000u) {
                uint32_t opc = (ins >> 30) & 3u;
                uint32_t v = (ins >> 26) & 1u;
                int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) * 4;
                uint64_t addr = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
                if (v == 1u) {
                    w.i64_const(static_cast<int64_t>(addr)); w.local_set(loc_addr);
                    emit_load_v(rt, 2u + opc);
                    return;
                }
                if (opc == 3u || rt == 31u) return;
                w.i64_const(static_cast<int64_t>(addr)); w.local_set(loc_addr);
                emit_load_u(opc == 1u ? 3u : 2u);
                if (opc == 2u) {
                    w.i64_const(32); w.u8(wasm::OP_I64_SHL);
                    w.i64_const(32); w.u8(wasm::OP_I64_SHR_S);
                }
                emit_setX(rt);
                return;
            }

            // 3b. Load/Store Pair (LDP / STP / LDNP / STNP)
            if ((ins & 0x3a000000u) == 0x28000000u) {
                uint32_t opc = (ins >> 30) & 3u;
                uint32_t isV = (ins >> 26) & 1u;
                uint32_t mode = (ins >> 23) & 3u;
                bool isLoad = ((ins >> 22) & 1u) != 0;
                int64_t imm7 = sext((ins >> 15) & 0x7fu, 7);
                uint32_t rt2 = (ins >> 10) & 31u;
                uint32_t scale = isV ? (2u + opc) : (opc == 2u ? 3u : 2u);
                int64_t off = imm7 << scale;
                uint64_t step = 1ULL << scale;

                // loc_t2 = base, loc_addr = effective address
                emit_getXSP(rn); w.local_tee(loc_t2);
                if (mode != 1u && off != 0) {
                    w.i64_const(off); w.u8(wasm::OP_I64_ADD);
                }
                w.local_set(loc_addr);

                if (isV) {
                    auto next = [&]() {
                        w.local_get(loc_addr); w.i64_const(static_cast<int64_t>(step)); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                    };
                    if (isLoad) {
                        uint32_t sz = scale == 4u ? SZ_Q : scale == 2u ? SZ_S : SZ_D;
                        emit_load_u(sz); w.local_set(loc_vt);
                        next();
                        emit_load_u(sz); w.local_set(loc_vt2);
                        w.local_get(loc_vt); setQ(rt);
                        w.local_get(loc_vt2); setQ(rt2);
                    } else { emit_store_v(rt, scale); next(); emit_store_v(rt2, scale); }
                } else if (isLoad) {
                    uint32_t sz = (opc == 2u) ? 3u : 2u;
                    emit_load_u(sz);
                    if (opc == 1u) { w.i64_const(32); w.u8(wasm::OP_I64_SHL); w.i64_const(32); w.u8(wasm::OP_I64_SHR_S); }
                    w.local_set(loc_t0);
                    w.local_get(loc_addr); w.i64_const(static_cast<int64_t>(step)); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                    emit_load_u(sz);
                    if (opc == 1u) { w.i64_const(32); w.u8(wasm::OP_I64_SHL); w.i64_const(32); w.u8(wasm::OP_I64_SHR_S); }
                    w.local_set(loc_t1);
                    if (rt != 31u) { w.local_get(loc_t0); emit_setX(rt); }
                    if (rt2 != 31u) { w.local_get(loc_t1); emit_setX(rt2); }
                } else {
                    uint32_t sz = (opc == 2u) ? 3u : 2u;
                    emit_getX(rt); w.local_set(loc_t0);
                    emit_store(sz, loc_t0);
                    w.local_get(loc_addr); w.i64_const(static_cast<int64_t>(step)); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                    emit_getX(rt2); w.local_set(loc_t0);
                    emit_store(sz, loc_t0);
                }

                if (mode == 1u || mode == 3u) {
                    w.local_get(loc_t2);
                    if (off != 0) { w.i64_const(off); w.u8(wasm::OP_I64_ADD); }
                    emit_setXSP(rn);
                }
                return;
            }

            // 3c. Load/Store register
            if ((ins & 0x3a000000u) == 0x38000000u) {
                uint32_t size = (ins >> 30) & 3u;
                uint32_t isV = (ins >> 26) & 1u;
                uint32_t opc = (ins >> 22) & 3u;
                bool writeback = false;
                int64_t wb_off = 0;

                emit_getXSP(rn); w.local_set(loc_t2); // save base in loc_t2
                if ((ins >> 24) & 1u) { // unsigned imm
                    uint64_t imm12 = (ins >> 10) & 0xfffu;
                    uint32_t scale = (isV && (opc & 2u)) ? 4u : size;
                    w.local_get(loc_t2);
                    if (imm12 != 0) {
                        w.i64_const(static_cast<int64_t>(imm12 << scale));
                        w.u8(wasm::OP_I64_ADD);
                    }
                    w.local_set(loc_addr);
                } else if (((ins >> 21) & 1u) == 1u && ((ins >> 10) & 3u) == 2u) { // reg offset
                    uint32_t rm = (ins >> 16) & 31u;
                    uint32_t opt = (ins >> 13) & 7u;
                    uint32_t s = (ins >> 12) & 1u;
                    uint32_t scale = (isV && (opc & 2u)) ? 4u : size;
                    w.local_get(loc_t2);
                    emit_getX(rm);
                    emit_extend(opt, s ? scale : 0u, true);
                    w.u8(wasm::OP_I64_ADD);
                    w.local_set(loc_addr);
                } else { // unscaled / post / pre
                    uint32_t sub = (ins >> 10) & 3u;
                    int64_t imm9 = sext((ins >> 12) & 0x1ffu, 9);
                    w.local_get(loc_t2);
                    if (sub == 1u) {
                        w.local_set(loc_addr);
                        writeback = true;
                        wb_off = imm9;
                    } else {
                        if (imm9 != 0) { w.i64_const(imm9); w.u8(wasm::OP_I64_ADD); }
                        w.local_set(loc_addr);
                        if (sub == 3u) { writeback = true; wb_off = imm9; }
                    }
                }

                if (isV) {
                    uint32_t scale = (opc & 2u) ? 4u : size;
                    if (opc & 1u) emit_load_v(rt, scale);
                    else emit_store_v(rt, scale);
                } else {
                    if (opc == 0u) { // STR
                        emit_getX(rt); w.local_set(loc_t0);
                        emit_store(size, loc_t0);
                    } else if (opc == 1u) { // LDR unsigned
                        emit_load_u(size);
                        emit_setX(rt);
                    } else if (opc == 2u) { // LDRS 64 / PRFM
                        if (size < 3u) {
                            emit_load_u(size);
                            uint32_t sh = 64u - (8u << size);
                            w.i64_const(static_cast<int64_t>(sh)); w.u8(wasm::OP_I64_SHL);
                            w.i64_const(static_cast<int64_t>(sh)); w.u8(wasm::OP_I64_SHR_S);
                            emit_setX(rt);
                        }
                    } else if (opc == 3u && size < 2u) { // LDRS 32
                        emit_load_u(size);
                        uint32_t sh = 64u - (8u << size);
                        w.i64_const(static_cast<int64_t>(sh)); w.u8(wasm::OP_I64_SHL);
                        w.i64_const(static_cast<int64_t>(sh)); w.u8(wasm::OP_I64_SHR_S);
                        emit_mask32();
                        emit_setX(rt);
                    }
                }
                if (writeback) {
                    w.local_get(loc_t2);
                    if (wb_off != 0) { w.i64_const(wb_off); w.u8(wasm::OP_I64_ADD); }
                    emit_setXSP(rn);
                }
                return;
            }
            return;
        }

        // 4. Data Processing -- Register
        if ((op0 & 0x7u) == 0x5u) {
            bool sf = (ins >> 31) != 0;
            uint32_t op1 = (ins >> 28) & 1u;
            uint32_t op2 = (ins >> 21) & 0xfu;
            uint32_t rd = ins & 31u;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rm = (ins >> 16) & 31u;

            // Logical shifted register
            if (op1 == 0u && (op2 & 8u) == 0u) {
                uint32_t opc = (ins >> 29) & 3u;
                uint32_t stype = (ins >> 22) & 3u;
                uint32_t N = (ins >> 21) & 1u;
                uint32_t imm6 = (ins >> 10) & 0x3fu;
                emit_getX(rn);
                if (!sf) emit_mask32();
                emit_getX(rm);
                emit_shift_imm(stype, imm6, sf);
                if (N) {
                    w.i64_const(-1); w.u8(wasm::OP_I64_XOR);
                    if (!sf) emit_mask32();
                }
                switch (opc) {
                    case 0: w.u8(wasm::OP_I64_AND); break;
                    case 1: w.u8(wasm::OP_I64_OR);  break;
                    case 2: w.u8(wasm::OP_I64_XOR); break;
                    case 3:
                        w.u8(wasm::OP_I64_AND);
                        if (!sf) emit_mask32();
                        w.local_tee(loc_t2);
                        emit_setX(rd);
                        w.local_get(loc_t2); w.i64_const(sf ? 63 : 31); w.u8(wasm::OP_I64_SHR_U);
                        w.u8(wasm::OP_I32_WRAP_I64); w.i32_const(31); w.u8(wasm::OP_I32_SHL);
                        w.local_get(loc_t2); w.u8(wasm::OP_I64_EQZ); w.i32_const(30); w.u8(wasm::OP_I32_SHL);
                        w.u8(wasm::OP_I32_OR);
                        w.local_set(loc_nzcv);
                        return;
                }
                if (!sf) emit_mask32();
                emit_setX(rd);
                return;
            }

            // Add/sub shifted register
            if (op1 == 0u && (op2 & 9u) == 8u) {
                bool isSub = ((ins >> 30) & 1u) != 0;
                bool setFlags = ((ins >> 29) & 1u) != 0;
                uint32_t stype = (ins >> 22) & 3u;
                uint32_t imm6 = (ins >> 10) & 0x3fu;
                if (!setFlags) {
                    emit_getX(rn);
                    emit_getX(rm);
                    emit_shift_imm(stype, imm6, sf);
                    w.u8(isSub ? wasm::OP_I64_SUB : wasm::OP_I64_ADD);
                    if (!sf) emit_mask32();
                    emit_setX(rd);
                } else {
                    emit_getX(rn); w.local_set(loc_t0);
                    emit_getX(rm); emit_shift_imm(stype, imm6, sf); w.local_set(loc_t1);
                    if (isSub) emit_sub_with_flags(sf, true);
                    else emit_add_with_flags(sf, true, 0);
                    if (rd != 31u) { w.local_get(loc_t2); emit_setX(rd); }
                }
                return;
            }

            // Add/sub extended register
            if (op1 == 0u && (op2 & 9u) == 9u) {
                bool isSub = ((ins >> 30) & 1u) != 0;
                bool setFlags = ((ins >> 29) & 1u) != 0;
                uint32_t opt = (ins >> 13) & 7u;
                uint32_t imm3 = (ins >> 10) & 7u;
                if (!setFlags) {
                    emit_getXSP(rn);
                    emit_getX(rm);
                    emit_extend(opt, imm3, sf);
                    w.u8(isSub ? wasm::OP_I64_SUB : wasm::OP_I64_ADD);
                    if (!sf) emit_mask32();
                    emit_setXSP(rd);
                } else {
                    emit_getXSP(rn); w.local_set(loc_t0);
                    emit_getX(rm); emit_extend(opt, imm3, sf); w.local_set(loc_t1);
                    if (isSub) emit_sub_with_flags(sf, true);
                    else emit_add_with_flags(sf, true, 0);
                    if (rd != 31u) { w.local_get(loc_t2); emit_setX(rd); }
                }
                return;
            }

            if (op1 == 1u) {
                // 3-source
                if (op2 & 8u) {
                    uint32_t op31 = (ins >> 21) & 7u;
                    uint32_t o0 = (ins >> 15) & 1u;
                    uint32_t ra = (ins >> 10) & 31u;
                    if (rd == 31u) return;
                    if (op31 == 0u) { // MADD / MSUB
                        emit_getX(ra);
                        emit_getX(rn); emit_getX(rm); w.u8(wasm::OP_I64_MUL);
                        w.u8(o0 == 0u ? wasm::OP_I64_ADD : wasm::OP_I64_SUB);
                        if (!sf) emit_mask32();
                    } else if (op31 == 1u) { // SMADDL / SMSUBL
                        emit_getX(ra);
                        emit_getX(rn); w.u8(wasm::OP_I32_WRAP_I64); w.u8(wasm::OP_I64_EXTEND_I32_S);
                        emit_getX(rm); w.u8(wasm::OP_I32_WRAP_I64); w.u8(wasm::OP_I64_EXTEND_I32_S);
                        w.u8(wasm::OP_I64_MUL);
                        w.u8(o0 == 0u ? wasm::OP_I64_ADD : wasm::OP_I64_SUB);
                    } else if (op31 == 5u) { // UMADDL / UMSUBL
                        emit_getX(ra);
                        emit_getX(rn); emit_mask32();
                        emit_getX(rm); emit_mask32();
                        w.u8(wasm::OP_I64_MUL);
                        w.u8(o0 == 0u ? wasm::OP_I64_ADD : wasm::OP_I64_SUB);
                    } else if (op31 == 6u) { // UMULH
                        emit_getX(rn); w.local_set(loc_t0);
                        emit_getX(rm); w.local_set(loc_t1);
                        emit_umul64_hi();
                    } else if (op31 == 2u) { // SMULH
                        emit_getX(rn); w.local_set(loc_t0);
                        emit_getX(rm); w.local_set(loc_t1);
                        emit_umul64_hi();
                        // if (int64(a) < 0) hi -= b
                        w.local_get(loc_t0); w.i64_const(0); w.u8(wasm::OP_I64_LT_S);
                        w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                            w.local_get(loc_t1);
                        w.u8(wasm::OP_ELSE);
                            w.i64_const(0);
                        w.u8(wasm::OP_END);
                        w.u8(wasm::OP_I64_SUB);
                        // if (int64(b) < 0) hi -= a
                        w.local_get(loc_t1); w.i64_const(0); w.u8(wasm::OP_I64_LT_S);
                        w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                            w.local_get(loc_t0);
                        w.u8(wasm::OP_ELSE);
                            w.i64_const(0);
                        w.u8(wasm::OP_END);
                        w.u8(wasm::OP_I64_SUB);
                    }
                    emit_setX(rd);
                    return;
                }

                // CSEL / CSINC / CSINV / CSNEG
                if (op2 == 4u) {
                    uint32_t cc = (ins >> 12) & 0xfu;
                    uint32_t op = (ins >> 30) & 1u;
                    uint32_t op2b = (ins >> 10) & 3u;
                    if (rd == 31u) return;
                    emit_getX(rn);
                    emit_getX(rm);
                    if (op == 1u) { w.i64_const(-1); w.u8(wasm::OP_I64_XOR); }
                    if (op2b == 1u) { w.i64_const(1); w.u8(wasm::OP_I64_ADD); }
                    emit_cond(cc);
                    w.u8(wasm::OP_SELECT);
                    if (!sf) emit_mask32();
                    emit_setX(rd);
                    return;
                }

                // CCMP / CCMN
                if (op2 == 2u) {
                    bool isSub = ((ins >> 30) & 1u) != 0;
                    uint32_t cc = (ins >> 12) & 0xfu;
                    uint32_t imm_nzcv = ins & 0xfu;
                    bool isImm = ((ins >> 11) & 1u) != 0;
                    emit_cond(cc);
                    w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                        emit_getX(rn); w.local_set(loc_t0);
                        if (isImm) w.i64_const(static_cast<int64_t>(rm));
                        else emit_getX(rm);
                        w.local_set(loc_t1);
                        if (isSub) emit_sub_with_flags(sf, true);
                        else emit_add_with_flags(sf, true, 0);
                    w.u8(wasm::OP_ELSE);
                        w.i32_const(static_cast<int32_t>(imm_nzcv << 28));
                        w.local_set(loc_nzcv);
                    w.u8(wasm::OP_END);
                    return;
                }

                // ADC / SBC
                if (op2 == 0u) {
                    bool isSub = ((ins >> 30) & 1u) != 0;
                    bool setFlags = ((ins >> 29) & 1u) != 0;
                    emit_getX(rn); w.local_set(loc_t0);
                    emit_getX(rm);
                    if (isSub) {
                        w.i64_const(-1); w.u8(wasm::OP_I64_XOR);
                        if (!sf) emit_mask32();
                    }
                    w.local_set(loc_t1);
                    emit_add_with_flags(sf, setFlags, -1);
                    if (rd != 31u) { w.local_get(loc_t2); emit_setX(rd); }
                    return;
                }

                // 1-source & 2-source
                if (op2 == 6u) {
                    uint32_t s = (ins >> 29) & 1u;
                    uint32_t opc = (ins >> 10) & 0x3fu;
                    if (rd == 31u) return;
                    if (((ins >> 30) & 1u) == 1u && s == 0u) { // 1-source
                        emit_getX(rn);
                        if (!sf) emit_mask32();
                        w.local_set(loc_t0);
                        switch (opc) {
                            case 4: // CLZ
                                if (sf) {
                                    w.local_get(loc_t0); w.u8(wasm::OP_I64_CLZ);
                                } else {
                                    w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64);
                                    w.u8(wasm::OP_I32_CLZ); w.u8(wasm::OP_I64_EXTEND_I32_U);
                                }
                                break;
                            case 5: // CLS
                                if (sf) {
                                    w.local_get(loc_t0); w.i64_const(0); w.u8(wasm::OP_I64_LT_S);
                                    w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                                        w.local_get(loc_t0); w.i64_const(-1); w.u8(wasm::OP_I64_XOR);
                                    w.u8(wasm::OP_ELSE);
                                        w.local_get(loc_t0);
                                    w.u8(wasm::OP_END);
                                    w.u8(wasm::OP_I64_CLZ);
                                    w.i64_const(1); w.u8(wasm::OP_I64_SUB);
                                } else {
                                    w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64); w.local_tee(loc_i32_0);
                                    w.i32_const(0); w.u8(wasm::OP_I32_LT_S);
                                    w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32);
                                        w.local_get(loc_i32_0); w.i32_const(-1); w.u8(wasm::OP_I32_XOR);
                                    w.u8(wasm::OP_ELSE);
                                        w.local_get(loc_i32_0);
                                    w.u8(wasm::OP_END);
                                    w.u8(wasm::OP_I32_CLZ);
                                    w.i32_const(1); w.u8(wasm::OP_I32_SUB);
                                    w.u8(wasm::OP_I64_EXTEND_I32_U);
                                }
                                break;
                            case 1: // REV16
                                w.local_get(loc_t0); w.i64_const(0x00ff00ff00ff00ffLL); w.u8(wasm::OP_I64_AND);
                                w.i64_const(8); w.u8(wasm::OP_I64_SHL);
                                w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(0xff00ff00ff00ff00ULL)); w.u8(wasm::OP_I64_AND);
                                w.i64_const(8); w.u8(wasm::OP_I64_SHR_U);
                                w.u8(wasm::OP_I64_OR);
                                if (!sf) emit_mask32();
                                break;
                            case 2: // REV32
                                // Swap bytes inside each 32-bit lane: swap 8-bit pairs then 16-bit pairs
                                w.local_get(loc_t0); w.i64_const(0x00ff00ff00ff00ffLL); w.u8(wasm::OP_I64_AND);
                                w.i64_const(8); w.u8(wasm::OP_I64_SHL);
                                w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(0xff00ff00ff00ff00ULL)); w.u8(wasm::OP_I64_AND);
                                w.i64_const(8); w.u8(wasm::OP_I64_SHR_U);
                                w.u8(wasm::OP_I64_OR); w.local_set(loc_t0);
                                w.local_get(loc_t0); w.i64_const(0x0000ffff0000ffffLL); w.u8(wasm::OP_I64_AND);
                                w.i64_const(16); w.u8(wasm::OP_I64_SHL);
                                w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(0xffff0000ffff0000ULL)); w.u8(wasm::OP_I64_AND);
                                w.i64_const(16); w.u8(wasm::OP_I64_SHR_U);
                                w.u8(wasm::OP_I64_OR);
                                if (!sf) emit_mask32();
                                break;
                            case 3: // REV (64)
                                w.local_get(loc_t0); w.i64_const(0x00ff00ff00ff00ffLL); w.u8(wasm::OP_I64_AND);
                                w.i64_const(8); w.u8(wasm::OP_I64_SHL);
                                w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(0xff00ff00ff00ff00ULL)); w.u8(wasm::OP_I64_AND);
                                w.i64_const(8); w.u8(wasm::OP_I64_SHR_U);
                                w.u8(wasm::OP_I64_OR); w.local_set(loc_t0);
                                w.local_get(loc_t0); w.i64_const(0x0000ffff0000ffffLL); w.u8(wasm::OP_I64_AND);
                                w.i64_const(16); w.u8(wasm::OP_I64_SHL);
                                w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(0xffff0000ffff0000ULL)); w.u8(wasm::OP_I64_AND);
                                w.i64_const(16); w.u8(wasm::OP_I64_SHR_U);
                                w.u8(wasm::OP_I64_OR); w.local_set(loc_t0);
                                w.local_get(loc_t0); w.i64_const(32); w.u8(wasm::OP_I64_ROTR);
                                break;
                            case 0: // RBIT
                                // Parallel bit-reverse (6 stages for 64-bit, 5 stages for 32-bit)
                                auto swap_bits = [&](uint64_t mask, int sh) {
                                    w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(mask)); w.u8(wasm::OP_I64_AND);
                                    w.i64_const(sh); w.u8(wasm::OP_I64_SHL);
                                    w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(~mask)); w.u8(wasm::OP_I64_AND);
                                    w.i64_const(sh); w.u8(wasm::OP_I64_SHR_U);
                                    w.u8(wasm::OP_I64_OR); w.local_set(loc_t0);
                                };
                                swap_bits(0x5555555555555555ULL, 1);
                                swap_bits(0x3333333333333333ULL, 2);
                                swap_bits(0x0f0f0f0f0f0f0f0fULL, 4);
                                swap_bits(0x00ff00ff00ff00ffULL, 8);
                                swap_bits(0x0000ffff0000ffffULL, 16);
                                w.local_get(loc_t0);
                                if (sf) {
                                    w.i64_const(32); w.u8(wasm::OP_I64_ROTR);
                                } else {
                                    emit_mask32();
                                }
                                break;
                        }
                        emit_setX(rd);
                        return;
                    }
                    // 2-source (UDIV, SDIV, LSLV, LSRV, ASRV, RORV)
                    emit_getX(rn); w.local_set(loc_t0);
                    emit_getX(rm); w.local_set(loc_t1);
                    if (opc == 2u) { // UDIV (guard div-by-zero)
                        if (sf) {
                            w.local_get(loc_t1); w.u8(wasm::OP_I64_EQZ);
                            w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64); w.i64_const(0);
                            w.u8(wasm::OP_ELSE);
                                w.local_get(loc_t0); w.local_get(loc_t1); w.u8(wasm::OP_I64_DIV_U);
                            w.u8(wasm::OP_END);
                        } else {
                            w.local_get(loc_t1); w.u8(wasm::OP_I32_WRAP_I64); w.local_tee(loc_i32_1);
                            w.u8(wasm::OP_I32_EQZ);
                            w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32); w.i32_const(0);
                            w.u8(wasm::OP_ELSE);
                                w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64);
                                w.local_get(loc_i32_1); w.u8(wasm::OP_I32_DIV_U);
                            w.u8(wasm::OP_END);
                            w.u8(wasm::OP_I64_EXTEND_I32_U);
                        }
                    } else if (opc == 3u) { // SDIV (guard div-by-zero & INT_MIN / -1)
                        if (sf) {
                            w.local_get(loc_t1); w.u8(wasm::OP_I64_EQZ);
                            w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64); w.i64_const(0);
                            w.u8(wasm::OP_ELSE);
                                w.local_get(loc_t0); w.i64_const(static_cast<int64_t>(0x8000000000000000ULL)); w.u8(wasm::OP_I64_EQ);
                                w.local_get(loc_t1); w.i64_const(-1); w.u8(wasm::OP_I64_EQ);
                                w.u8(wasm::OP_I32_AND);
                                w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                                    w.i64_const(static_cast<int64_t>(0x8000000000000000ULL));
                                w.u8(wasm::OP_ELSE);
                                    w.local_get(loc_t0); w.local_get(loc_t1); w.u8(wasm::OP_I64_DIV_S);
                                w.u8(wasm::OP_END);
                            w.u8(wasm::OP_END);
                        } else {
                            w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64); w.local_set(loc_i32_0);
                            w.local_get(loc_t1); w.u8(wasm::OP_I32_WRAP_I64); w.local_tee(loc_i32_1);
                            w.u8(wasm::OP_I32_EQZ);
                            w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32); w.i32_const(0);
                            w.u8(wasm::OP_ELSE);
                                w.local_get(loc_i32_0); w.i32_const(static_cast<int32_t>(0x80000000u)); w.u8(wasm::OP_I32_EQ);
                                w.local_get(loc_i32_1); w.i32_const(-1); w.u8(wasm::OP_I32_EQ);
                                w.u8(wasm::OP_I32_AND);
                                w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32);
                                    w.i32_const(static_cast<int32_t>(0x80000000u));
                                w.u8(wasm::OP_ELSE);
                                    w.local_get(loc_i32_0); w.local_get(loc_i32_1); w.u8(wasm::OP_I32_DIV_S);
                                w.u8(wasm::OP_END);
                            w.u8(wasm::OP_END);
                            w.u8(wasm::OP_I64_EXTEND_I32_U);
                        }
                    } else { // LSLV(8) / LSRV(9) / ASRV(10) / RORV(11)
                        // Wasm shifts/rotates automatically mask count mod 32/64 — exact ARM64 semantics!
                        if (sf) {
                            w.local_get(loc_t0); w.local_get(loc_t1);
                            switch (opc) {
                                case 8:  w.u8(wasm::OP_I64_SHL);   break;
                                case 9:  w.u8(wasm::OP_I64_SHR_U); break;
                                case 10: w.u8(wasm::OP_I64_SHR_S); break;
                                case 11: w.u8(wasm::OP_I64_ROTR);  break;
                            }
                        } else {
                            w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64);
                            w.local_get(loc_t1); w.u8(wasm::OP_I32_WRAP_I64);
                            switch (opc) {
                                case 8:  w.u8(wasm::OP_I32_SHL);   break;
                                case 9:  w.u8(wasm::OP_I32_SHR_U); break;
                                case 10: w.u8(wasm::OP_I32_SHR_S); break;
                                case 11: w.u8(wasm::OP_I32_ROTR);  break;
                            }
                            w.u8(wasm::OP_I64_EXTEND_I32_U);
                        }
                    }
                    emit_setX(rd);
                    return;
                }
            }
            return;
        }

        // 5. FP and Advanced SIMD
        if ((op0 & 0x7u) == 0x7u) emit_fpsimd(ins);
    }

    void emit_block_body(uint32_t bi) {
        const BasicBlock& bb = blocks[bi];
        cur_bi = bi;
        self_wrap = (bb.succ_taken == static_cast<int16_t>(bi) || bb.succ_fall == static_cast<int16_t>(bi)) ? 1u : 0u;
        if (self_wrap) { w.u8(wasm::OP_LOOP); w.u8(wasm::BLK_VOID); }
        emit_block_insns(bi);
        if (self_wrap) { w.u8(wasm::OP_END); w.u8(wasm::OP_UNREACHABLE); }
        self_wrap = 0;
    }

    void emit_block_insns(uint32_t bi) {
        const BasicBlock& bb = blocks[bi];
        // Increment $steps ONCE per basic block!
        w.local_get(loc_steps);
        w.i64_const(static_cast<int64_t>(bb.count));
        w.u8(wasm::OP_I64_ADD);
        w.local_set(loc_steps);

        for (uint32_t i = 0; i < bb.count; i++) {
            uint32_t ins = insns[bb.insns_off + i];
            uint64_t pc = bb.start_pc + static_cast<uint64_t>(i) * 4ULL;
            cur_pc = pc;
            cur_left = bb.count - i;
            // Fused CMP/SUBS/TST + B.cond check
            if (i + 2u == bb.count) {
                uint32_t next_ins = insns[bb.insns_off + i + 1u];
                if ((next_ins & 0xff000010u) == 0x54000000u) {
                    if (try_emit_fused_cmp_bcond(bi, ins, next_ins, pc + 4)) {
                        return; // Both instructions emitted!
                    }
                }
            }
            if (uint32_t n = emit_fp_run(bi, i)) { i += n - 1u; continue; }
            if (is_via_tier1[bb.insns_off + i]) emit_via_tier1(bi, i, ins, pc);
            else if (precise_fp && is_fp_data(ins)) emit_fpsimd_precise(bi, i, ins, pc);
            else if ((ins & 0x0e000000u) == 0x0e000000u && wants_nan_check(ins)) emit_fpsimd_checked(bi, i, ins, pc);
            else emit_insn(bi, ins, pc);
        }

        // Non-terminator block: handle fallthrough
        if (!bb.ends_with_term) {
            uint64_t last_pc = bb.start_pc + static_cast<uint64_t>(bb.count - 1u) * 4ULL;
            if (!falls_through(bi, bb.fall_pc, last_pc, bb.succ_fall)) {
                emit_branch_to(bi, last_pc, bb.fall_pc, bb.succ_fall, 0);
            }
        }
    }

    // Emit the complete Wasm binary module into `out_wasm`.
    uint32_t emit_module(uint8_t* out_wasm, uint32_t out_cap) {
        w.init(out_wasm, out_cap);

        // Magic + Version 1
        w.u8(0x00); w.u8(0x61); w.u8(0x73); w.u8(0x6d);
        w.u8(0x01); w.u8(0x00); w.u8(0x00); w.u8(0x00);

        // 1. TYPE SECTION (8 types)
        w.u8(wasm::SEC_TYPE);
        uint32_t sz_type = w.begin_sized();
        w.u32(9);
        // ty 0: (i32, i64) -> i32
        w.u8(0x60); w.u32(2); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u32(1); w.u8(wasm::VAL_I32);
        // ty 1: (i32, i64) -> i64
        w.u8(0x60); w.u32(2); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u32(1); w.u8(wasm::VAL_I64);
        // ty 2: (i32, i64, i32) -> ()
        w.u8(0x60); w.u32(3); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u8(wasm::VAL_I32); w.u32(0);
        // ty 3: (i32, i64, i64) -> ()
        w.u8(0x60); w.u32(3); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u8(wasm::VAL_I64); w.u32(0);
        // ty 4: (i32, i32, i64) -> i32
        w.u8(0x60); w.u32(3); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u32(1); w.u8(wasm::VAL_I32);
        // ty 5: (i32, i32, i64) -> ()
        w.u8(0x60); w.u32(3); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u32(0);
        // ty 6: (i32, i32, i32, i64) -> i32
        w.u8(0x60); w.u32(4); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I32); w.u8(wasm::VAL_I64); w.u32(1); w.u8(wasm::VAL_I32);
        // ty 7: (f64, f64, f64) -> f64
        w.u8(0x60); w.u32(3); w.u8(wasm::VAL_F64); w.u8(wasm::VAL_F64); w.u8(wasm::VAL_F64); w.u32(1); w.u8(wasm::VAL_F64);
        // ty 8: () -> (i64, i32), the type of the exit block
        w.u8(0x60); w.u32(0); w.u32(2); w.u8(wasm::VAL_I64); w.u8(wasm::VAL_I32);
        w.patch_size(sz_type);

        // 2. IMPORT SECTION (1 memory + 11 core helpers)
        w.u8(wasm::SEC_IMPORT);
        uint32_t sz_imp = w.begin_sized();
        w.u32(12);
        // env.memory (min=1 page, no max)
        emit_s3(w, 'e', 'n', 'v'); emit_s6(w, 'm', 'e', 'm', 'o', 'r', 'y');
        w.u8(0x02); w.u8(0x00); w.u32(1);
        // env.r8, r16, r32, r64, w8, w16, w32, w64
        emit_s3(w, 'e', 'n', 'v'); emit_s2(w, 'r', '8');      w.u8(0x00); w.u32(TY_R32);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'r', '1', '6'); w.u8(0x00); w.u32(TY_R32);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'r', '3', '2'); w.u8(0x00); w.u32(TY_R32);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'r', '6', '4'); w.u8(0x00); w.u32(TY_R64);
        emit_s3(w, 'e', 'n', 'v'); emit_s2(w, 'w', '8');      w.u8(0x00); w.u32(TY_W32);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'w', '1', '6'); w.u8(0x00); w.u32(TY_W32);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'w', '3', '2'); w.u8(0x00); w.u32(TY_W32);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'w', '6', '4'); w.u8(0x00); w.u32(TY_W64);
        emit_s3(w, 'e', 'n', 'v'); emit_s6(w, 'r', 'e', 'f', 'i', 'l', 'l'); w.u8(0x00); w.u32(TY_REFILL);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'e', 'x', 'c'); w.u8(0x00); w.u32(TY_EXEC);
        emit_s3(w, 'e', 'n', 'v'); emit_s3(w, 'f', 'm', 'a'); w.u8(0x00); w.u32(TY_FMA);
        w.patch_size(sz_imp);

        // 3. FUNCTION SECTION (1 local function: FN_RUN)
        w.u8(wasm::SEC_FUNC);
        uint32_t sz_fn = w.begin_sized();
        w.u32(1);
        w.u32(TY_RUN);
        w.patch_size(sz_fn);

        // 4. EXPORT SECTION ("run")
        w.u8(wasm::SEC_EXPORT);
        uint32_t sz_exp = w.begin_sized();
        w.u32(1);
        emit_s3(w, 'r', 'u', 'n');
        w.u8(0x00);
        w.u32(FN_RUN);
        w.patch_size(sz_exp);

        // 5. CODE SECTION
        w.u8(wasm::SEC_CODE);
        uint32_t sz_code = w.begin_sized();
        w.u32(1);
        uint32_t sz_body = w.begin_sized();

        // Local declarations (2 groups for integer-only, 3 with v128)
        w.u32(num_v128_locals ? 3 : 2);
        w.u32(num_i64_locals); w.u8(wasm::VAL_I64);
        w.u32(num_i32_locals); w.u8(wasm::VAL_I32);
        if (num_v128_locals) { w.u32(num_v128_locals); w.u8(wasm::VAL_V128); }

        // Only Tier-1 implements the FPCR modes and FPSR. The dispatcher runs it.
        if (has_fp && !precise_fp) {
            w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, OFF_FP_MODE);
            w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                w.i32_const(WASMANY_EXIT_COMPILED_PC); w.u8(wasm::OP_RETURN);
            w.u8(wasm::OP_END);
        }

        // Prologue: load used registers from $cpu
        for (uint32_t r = 0; r < 32u; r++) if (used_mask & (1u << r)) load_x(r);
        for (uint32_t r = 0; r < 32u; r++) if (v_used & (1u << r)) load_v(r);
        if (loc_nzcv != 0xffffffffu) load_nzcv();

        // Prologue: load pinned memory region descriptors if any load/store exists
        if (uses_mem) {
            auto load_region = [&](uint32_t base_off, uint32_t ptr_off, uint32_t len_off,
                                   uint32_t l_base, uint32_t l_lim, uint32_t l_ptr) {
                w.local_get(L_MEM); w.mem_op(wasm::OP_I64_LOAD, 3, base_off); w.local_set(l_base);
                w.local_get(L_MEM); w.mem_op(wasm::OP_I32_LOAD, 2, ptr_off);  w.local_set(l_ptr);
                // lim = max(len, 15) - 15
                w.local_get(L_MEM); w.mem_op(wasm::OP_I64_LOAD, 3, len_off); w.local_tee(loc_t0);
                w.i64_const(15);
                w.local_get(loc_t0); w.i64_const(15); w.u8(wasm::OP_I64_GT_U);
                w.u8(wasm::OP_SELECT);
                w.i64_const(15); w.u8(wasm::OP_I64_SUB);
                w.local_set(l_lim);
            };
            load_region(OFF_HEAP_BASE, OFF_HEAP_PTR, OFF_HEAP_LEN, loc_heap_base, loc_heap_lim, loc_heap_ptr);
            load_region(OFF_STACK_BASE, OFF_STACK_PTR, OFF_STACK_LEN, loc_stack_base, loc_stack_lim, loc_stack_ptr);
        }

        self_wrap = 0;
        w.u8(wasm::OP_BLOCK); w.u8(TY_EXIT); // exit label
        if (!multi) {
            emit_block_body(0);
        } else {
            // Select the block to start in; 0 (the default) is start_pc.
            w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_PC); w.local_set(loc_pc);
            for (uint32_t bi = 1; bi < num_blocks; bi++) {
                if (!blocks[bi].entry) continue;
                w.i32_const(static_cast<int32_t>(bi)); w.local_get(loc_bb);
                w.local_get(loc_pc); w.i64_const(static_cast<int64_t>(blocks[bi].start_pc)); w.u8(wasm::OP_I64_EQ);
                w.u8(wasm::OP_SELECT);
                w.local_set(loc_bb);
            }
            // One loop around nested blocks: label k ends right in front of block k.
            // Forward branches go straight to the label; backward ones through br_table.
            w.u8(wasm::OP_LOOP); w.u8(wasm::BLK_VOID);
                for (uint32_t i = 0; i < num_blocks; i++) {
                    w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID);
                }
                w.local_get(loc_bb);
                w.u8(wasm::OP_BR_TABLE);
                w.u32(num_blocks);
                for (uint32_t i = 0; i < num_blocks; i++) w.u32(i);
                w.u32(0); // default target
                for (uint32_t bi = 0; bi < num_blocks; bi++) {
                    w.u8(wasm::OP_END);
                    emit_block_body(bi);
                }
            w.u8(wasm::OP_END);
        }
        w.u8(wasm::OP_UNREACHABLE); // every path above has branched
        w.u8(wasm::OP_END);
        emit_epilogue();
        w.u8(wasm::OP_END); // end of function

        w.patch_size(sz_body);
        w.patch_size(sz_code);

        if (w.overflow) return 0;
        return w.len;
    }
};

} // namespace

extern "C" {

uint32_t wasmany_dbt_compile(
    const WasmAnyMemMap* mem,
    uint64_t start_pc,
    uint8_t* out_wasm,
    uint32_t out_cap,
    uint32_t max_insns,
    uint32_t flags,
    const WasmAnyProfileSlot* profile,
    uint32_t epoch
) {
    if (!mem || !out_wasm || out_cap < 256u + WASMANY_META_BYTES) return 0;
    out_cap -= WASMANY_META_BYTES;
    DBTCompiler c;
    c.mem = mem;
    c.profile = profile;
    c.epoch = epoch;
    c.ic_learning = profile && !(flags & WASMANY_DBT_NO_IC_LEARN);
    c.check_memory = mem->fault_mode != WASMANY_FAULT_OFF;
    c.dry = false;
    c.sp_based = false;
    c.precise_fp = (flags & WASMANY_DBT_PRECISE_FP) != 0u;
    c.rare_fp_inline = c.precise_fp || (flags & WASMANY_DBT_RARE_FP_INLINE) != 0u;
    c.host_is_arm = host_has_arm_nans<double, uint64_t>() && host_has_arm_nans<float, uint32_t>();
    c.w.init(nullptr, 0);
    if (!c.build_cfg(start_pc, max_insns)) return 0;
    c.allocate_locals();
    uint32_t len = c.emit_module(out_wasm, out_cap);

    uint8_t* meta = out_wasm + out_cap;
    auto put = [&](uint32_t i, uint64_t v) { __builtin_memcpy(meta + 8u * i, &v, 8); };
    uint64_t lo = ~0ULL, hi = 0;
    uint32_t n = 0;
    for (uint32_t bi = 0; bi < c.num_blocks; bi++) {
        const BasicBlock& bb = c.blocks[bi];
        if (bb.entry) put(++n, bb.start_pc);
        if (bb.start_pc < lo) lo = bb.start_pc;
        uint64_t end = bb.start_pc + 4ULL * bb.count;
        if (end > hi) hi = end;
    }
    put(0, n);
    put(WASMANY_MAX_ENTRIES + 1u, lo);
    put(WASMANY_MAX_ENTRIES + 2u, hi);
    return len;
}

} // extern "C"
