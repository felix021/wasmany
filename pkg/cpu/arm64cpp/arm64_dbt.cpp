// Tier-2 C++ ARM64 -> WebAssembly 1.0 MVP Dynamic Binary Translator (DBT) for WasmAny.
// Compiles hot ARM64 basic blocks & intra-function loop CFGs into compact Wasm 1.0 modules
// sharing Go's WebAssembly.Memory with zero copies, zero heap allocations, and zero .data/.bss.

#include "arm64_abi.h"
#include "wasm_emit.h"

namespace {

static constexpr uint32_t MAX_BLOCKS = 48;
static constexpr uint32_t MAX_INSNS  = 384;

// Imported function indices in every emitted DBT Wasm module:
//   0: env.r8(mem:i32, addr:i64) -> i32
//   1: env.r16(mem:i32, addr:i64) -> i32
//   2: env.r32(mem:i32, addr:i64) -> i32
//   3: env.r64(mem:i32, addr:i64) -> i64
//   4: env.w8(mem:i32, addr:i64, val:i32)
//   5: env.w16(mem:i32, addr:i64, val:i32)
//   6: env.w32(mem:i32, addr:i64, val:i32)
//   7: env.w64(mem:i32, addr:i64, val:i64)
//   8: run(cpu:i32, mem:i32, max_steps:i64) -> i32   [exported]
static constexpr uint32_t FN_R8  = 0;
static constexpr uint32_t FN_R16 = 1;
static constexpr uint32_t FN_R32 = 2;
static constexpr uint32_t FN_R64 = 3;
static constexpr uint32_t FN_W8  = 4;
static constexpr uint32_t FN_W16 = 5;
static constexpr uint32_t FN_W32 = 6;
static constexpr uint32_t FN_W64 = 7;

// Wasm type indices:
//   0: (i32, i64) -> i32       [r8, r16, r32]
//   1: (i32, i64) -> i64       [r64]
//   2: (i32, i64, i32) -> ()   [w8, w16, w32]
//   3: (i32, i64, i64) -> ()   [w64]
//   4: (i32, i32, i64) -> i32  [run]
static constexpr uint32_t TY_R32 = 0;
static constexpr uint32_t TY_R64 = 1;
static constexpr uint32_t TY_W32 = 2;
static constexpr uint32_t TY_W64 = 3;
static constexpr uint32_t TY_RUN = 4;

// CPUState field byte offsets (must match arm64_abi.h)
static constexpr uint32_t OFF_SP          = 0x0F8;
static constexpr uint32_t OFF_PC          = 0x100;
static constexpr uint32_t OFF_TPIDR       = 0x108;
static constexpr uint32_t OFF_NZCV        = 0x110;
static constexpr uint32_t OFF_EXIT_REASON = 0x114;
static constexpr uint32_t OFF_STEPS       = 0x120;
static constexpr uint32_t OFF_SENTINEL    = 0x128;
static constexpr uint32_t OFF_VLO         = 0x130;
static constexpr uint32_t OFF_VHI         = 0x230;
static constexpr uint32_t OFF_LAST_CNTVCT = 0x348;

// MemMap field byte offsets (must match arm64_abi.h)
static constexpr uint32_t OFF_IMG_BASE   = 0;
static constexpr uint32_t OFF_IMG_PTR    = 8;
static constexpr uint32_t OFF_IMG_LEN    = 16;
static constexpr uint32_t OFF_HEAP_BASE  = 24;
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
    uint64_t target_pc;    // valid if is_branch_direct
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
            int64_t imm26 = sext(ins & 0x03ffffffu, 26) << 2;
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
            int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) << 2;
            in.supported = true;
            in.is_term = true;
            in.is_branch_direct = true;
            in.is_cond_branch = true;
            in.target_pc = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
            mark_r(in, ins & 31u);
            return in;
        }
        if ((ins & 0x7e000000u) == 0x36000000u) { // TBZ / TBNZ
            int64_t imm14 = sext((ins >> 5) & 0x3fffu, 14) << 2;
            in.supported = true;
            in.is_term = true;
            in.is_branch_direct = true;
            in.is_cond_branch = true;
            in.target_pc = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm14);
            mark_r(in, ins & 31u);
            return in;
        }
        if ((ins & 0xff000010u) == 0x54000000u) { // B.cond
            int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) << 2;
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
            if (ins == 0xd5033f5fu || (ins & 0xffffffe0u) == 0xd50b7420u) return in; // CLREX / DC ZVA -> Tier-1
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
            if (op2 == 0u) {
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
                    if (opc <= 5u) {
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

    // 5. Hot Scalar FP instructions
    if ((op0 & 0x7u) == 0x7u) {
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        if ((ins & 0x5f200000u) == 0x1e200000u) {
            uint32_t ftype = (ins >> 22) & 3u;
            // FMOV Xd, Vn.D[1] (0x9eae0000) and FMOV Vd.D[1], Xn (0x9eaf0000)
            if (ftype == 2u) {
                uint32_t sf = (ins >> 31) & 1u;
                uint32_t rmode = (ins >> 19) & 3u;
                uint32_t opcode = (ins >> 16) & 7u;
                if ((ins & 0x5f20fc00u) == 0x1e200000u && sf == 1u && rmode == 1u && (opcode == 6u || opcode == 7u)) {
                    in.supported = true;
                    if (opcode == 6u) mark_w(in, rd);
                    else mark_r(in, rn);
                }
                return in;
            }
            if (ftype > 1u) return in;
            // FP 1-src (FMOV, FABS, FNEG, FSQRT, FCVT S<->D)
            if (((ins >> 21) & 1u) == 1u && (ins & 0x00007c00u) == 0x00004000u && ((ins >> 31) & 1u) == 0u) {
                uint32_t opc = (ins >> 15) & 0x3fu;
                if (opc <= 3u || (ftype == 1u && opc == 4u) || (ftype == 0u && opc == 5u)) {
                    in.supported = true;
                    return in;
                }
                return in;
            }
            // FP Compare
            if ((ins & 0x7f20fc07u) == 0x1e202000u) {
                in.supported = true;
                in.writes_nzcv = true;
                return in;
            }
            // FMOV imm8
            if ((ins & 0x7f201fe0u) == 0x1e201000u) {
                in.supported = true;
                return in;
            }
            // FCSEL
            if ((ins & 0x7f200c00u) == 0x1e200c00u) {
                in.supported = true;
                in.reads_nzcv = true;
                return in;
            }
            // FP 2-source (FMUL, FDIV, FADD, FSUB, FMAX, FMIN, FMAXNM, FMINNM, FNMUL)
            if ((ins & 0x7f200c00u) == 0x1e200800u) {
                uint32_t opc = (ins >> 12) & 0xfu;
                if (opc <= 8u) {
                    in.supported = true;
                    return in;
                }
                return in;
            }
            // FCVTZS / FCVTZU / SCVTF / UCVTF / FMOV GPR<->FP
            if ((ins & 0x5f20fc00u) == 0x1e200000u) {
                uint32_t rmode = (ins >> 19) & 3u;
                uint32_t opcode = (ins >> 16) & 7u;
                if (rmode == 3u && (opcode == 0u || opcode == 1u)) {
                    in.supported = true;
                    mark_w(in, rd);
                    return in;
                }
                if (opcode == 2u || opcode == 3u) {
                    in.supported = true;
                    mark_r(in, rn);
                    return in;
                }
                if (opcode == 6u) {
                    in.supported = true;
                    mark_w(in, rd);
                    return in;
                }
                if (opcode == 7u) {
                    in.supported = true;
                    mark_r(in, rn);
                    return in;
                }
            }
        }
        // FP 3-source (FMADD/FMSUB/FNMADD/FNMSUB)
        if ((ins & 0x7f000000u) == 0x1f000000u) {
            uint32_t ftype = (ins >> 22) & 3u;
            if (ftype <= 1u) {
                in.supported = true;
                return in;
            }
        }
        // Advanced SIMD bitwise logical 3-same (AND/BIC/ORR/MOV/ORN/EOR/BSL/BIT/BIF): opcode == 0x03
        if ((ins & 0x9f20fc00u) == 0x0e201c00u) {
            in.supported = true;
            return in;
        }
        // Advanced SIMD integer ADD/SUB 3-same (2S/4S/2D): opcode == 0x10, size == 2 or 3
        if ((ins & 0x9f20fc00u) == 0x0e208400u && (((ins >> 22) & 3u) >= 2u)) {
            in.supported = true;
            return in;
        }
        // Advanced SIMD modified immediate (MOVI/MVNI/ORR/BIC/FMOV)
        if ((ins & 0x9ff80c00u) == 0x0f000400u) {
            in.supported = true;
            return in;
        }
        // Advanced SIMD float 3-same (FADD/FSUB/FMUL/FDIV/FMLA/FMLS/FMAX/FMIN/FMAXNM/FMINNM on 2S/4S/2D)
        if ((ins & 0x9f200400u) == 0x0e200400u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t sz = (ins >> 22) & 3u;
            uint32_t opc = (ins >> 11) & 0x1fu;
            bool is_f64 = (sz & 1u) != 0u;
            if (!is_f64 || q == 1u) {
                if ((u == 0u && (opc == 0x19u || opc == 0x1au || opc == 0x1eu || opc == 0x18u)) ||
                    (u == 1u && (sz & 2u) == 0u && (opc == 0x1bu || opc == 0x1fu))) {
                    in.supported = true;
                    return in;
                }
            }
        }
        // SIMD 2-reg misc vector float convert & unary (SCVTF/UCVTF/FCVTZS/FCVTZU/FABS/FNEG/FSQRT on 2S/4S/2D)
        if ((ins & 0x9fbffc00u) == 0x0e21d800u || (ins & 0x9fbffc00u) == 0x0ea1b800u ||
            (ins & 0x9fbffc00u) == 0x0ea0f800u || (ins & 0xbfbffc00u) == 0x2ea1f800u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t sz = (ins >> 22) & 1u;
            if (sz == 0u || q == 1u) {
                in.supported = true;
                return in;
            }
        }
        // SIMD scalar FCVTZS / FCVTZU (0x5ea1b800) & DUP scalar (0x5e000400, imm5!=0 && imm5!=16) & scalar ADD/SUB Dd, Dn, Dm (0x5ee08400)
        if ((ins & 0x5fbffc00u) == 0x5ea1b800u ||
            ((ins & 0xffe0fc00u) == 0x5e000400u && (((ins >> 16) & 0x1fu) != 0u) && (((ins >> 16) & 0x1fu) != 16u)) ||
            (ins & 0xdfe0fc00u) == 0x5ee08400u ||
            (ins & 0xffe08000u) == 0xce000000u || (ins & 0xffe08000u) == 0xce200000u ||
            (ins & 0xffe00000u) == 0xce800000u || (ins & 0xffe0fc00u) == 0xce608c00u) {
            in.supported = true;
            return in;
        }
        // Advanced SIMD float vector x indexed element (FMUL/FMLA/FMLS on 2S/4S/2D)
        if ((ins & 0x9f000400u) == 0x0f000000u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t sz = (ins >> 22) & 3u;
            uint32_t opc = (ins >> 12) & 0xfu;
            if (u == 0u && (sz == 2u || (sz == 3u && q == 1u)) && (opc == 0x1u || opc == 0x5u || opc == 0x9u)) {
                in.supported = true;
                return in;
            }
        }
    }

    return in;
}

struct BasicBlock {
    uint64_t start_pc;
    uint32_t count;           // number of ARM64 instructions in this block
    uint32_t insns_off;       // offset in cfg.insns[]
    int16_t  succ_fall;       // block index for fallthrough (-1 if external/none)
    int16_t  succ_taken;      // block index for branch target (-1 if external/none)
    uint64_t fall_pc;         // PC after last instruction
    uint64_t taken_pc;        // branch target PC if direct
    bool     ends_with_term;  // ends with branch/ret/call
    bool     nzcv_gen;        // block reads nzcv before writing it
    bool     nzcv_kill;       // block writes nzcv
    bool     nzcv_live_in;
    bool     nzcv_live_out;
};

struct DBTCompiler {
    const WasmAnyMemMap* mem;
    uint64_t code_base;
    uint64_t code_len;
    const uint8_t* code_ptr;
    uint64_t tramp_base;

    // CFG representation (no heap allocation)
    BasicBlock blocks[MAX_BLOCKS];
    uint32_t num_blocks;
    uint32_t insns[MAX_INSNS];
    uint32_t total_insns;

    // Leader discovery queue
    uint64_t leaders[MAX_BLOCKS];
    uint32_t num_leaders;

    // Register & local allocation
    uint32_t read_mask;
    uint32_t write_mask;
    uint32_t used_mask;
    bool uses_mem;
    bool uses_nzcv;
    bool writes_nzcv;
    bool single_self_loop;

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

    // Memory descriptor locals (only allocated if uses_mem)
    uint32_t loc_heap_base, loc_heap_lim, loc_heap_ptr;
    uint32_t loc_stack_base, loc_stack_lim, loc_stack_ptr;
    uint32_t loc_img_base, loc_img_lim, loc_img_ptr;

    // i32 locals
    uint32_t loc_bb;      // i32 (only if !single_self_loop && num_blocks > 1)
    uint32_t loc_nzcv;    // i32 (only if uses_nzcv || writes_nzcv)
    uint32_t loc_i32_0;   // i32 scratch
    uint32_t loc_i32_1;   // i32 scratch

    uint32_t num_i64_locals;
    uint32_t num_i32_locals;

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

    bool add_leader(uint64_t pc, uint64_t start_pc) {
        if (find_leader(pc) >= 0) return true;
        if (num_leaders >= MAX_BLOCKS) return false;
        if (!in_code_region(pc)) return false;
        int64_t dist = static_cast<int64_t>(pc) - static_cast<int64_t>(start_pc);
        if (dist < -16384 || dist > 16384) return false;
        leaders[num_leaders++] = pc;
        return true;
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

        // Pass 1: Bounded BFS to discover all reachable intra-region block leaders
        uint32_t budget = max_insns;
        for (uint32_t li = 0; li < num_leaders && budget > 0; li++) {
            uint64_t pc = leaders[li];
            uint32_t scanned = 0;
            while (scanned < 64 && budget > 0 && in_code_region(pc)) {
                uint32_t ins = fetch(pc);
                InsInfo in = analyze_insn(ins, pc);
                if (!in.supported) break;
                scanned++;
                budget--;
                if (in.is_term) {
                    if (in.is_branch_direct) {
                        add_leader(in.target_pc, start_pc);
                        if (in.is_cond_branch) add_leader(pc + 4, start_pc);
                    }
                    break;
                }
                pc += 4;
                if (find_leader(pc) >= 0) break;
            }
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

            while (total_insns < max_insns && in_code_region(pc)) {
                if (bb.count > 0 && find_leader(pc) >= 0) break;
                uint32_t ins = fetch(pc);
                InsInfo in = analyze_insn(ins, pc);
                if (!in.supported) break;

                insns[total_insns++] = ins;
                bb.count++;
                read_mask |= in.read_mask;
                write_mask |= in.write_mask;
                if (in.uses_mem) uses_mem = true;
                if (in.reads_nzcv && !bb.nzcv_kill) bb.nzcv_gen = true;
                if (in.writes_nzcv) bb.nzcv_kill = true;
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
            } else if (last_in.is_branch_direct) {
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

        // Detect ultra-fast single-block self-loop pattern
        single_self_loop = (num_blocks == 1) &&
            (blocks[0].succ_taken == 0 || blocks[0].succ_fall == 0);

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
        for (uint32_t r = 0; r < 32; r++) {
            if (used_mask & (1u << r)) loc_reg[r] = next++;
            else loc_reg[r] = 0xffffffffu;
        }
        if (uses_mem) {
            loc_heap_base  = next++;
            loc_heap_lim   = next++;
            loc_stack_base = next++;
            loc_stack_lim  = next++;
            loc_img_base   = next++;
            loc_img_lim    = next++;
        }
        num_i64_locals = next - i64_start;

        // Group 2: i32 locals
        uint32_t i32_start = next;
        if (uses_mem) {
            loc_heap_ptr  = next++;
            loc_stack_ptr = next++;
            loc_img_ptr   = next++;
        }
        if (!single_self_loop && num_blocks > 1) {
            loc_bb = next++;
        } else {
            loc_bb = 0xffffffffu;
        }
        if (uses_nzcv || writes_nzcv) {
            loc_nzcv = next++;
        } else {
            loc_nzcv = 0xffffffffu;
        }
        loc_i32_0 = next++;
        loc_i32_1 = next++;
        num_i32_locals = next - i32_start;
    }

    // ---- Register Helpers ----
    inline void emit_getX(uint32_t r) {
        if (r == 31u) w.i64_const(0);
        else w.local_get(loc_reg[r]);
    }
    inline void emit_setX(uint32_t r) {
        if (r == 31u) w.u8(wasm::OP_DROP);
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

    // ---- Flush & Exit ----
    void emit_flush_state() {
        for (uint32_t r = 0; r < 31u; r++) {
            if (write_mask & (1u << r)) {
                w.local_get(L_CPU);
                w.local_get(loc_reg[r]);
                w.mem_op(wasm::OP_I64_STORE, 3, r * 8u);
            }
        }
        if (write_mask & (1u << 31)) {
            w.local_get(L_CPU);
            w.local_get(loc_reg[31]);
            w.mem_op(wasm::OP_I64_STORE, 3, OFF_SP);
        }
        if (writes_nzcv && loc_nzcv != 0xffffffffu) {
            w.local_get(L_CPU);
            w.local_get(loc_nzcv);
            w.mem_op(wasm::OP_I32_STORE, 2, OFF_NZCV);
        }
        // cpu->steps += loc_steps
        w.local_get(L_CPU);
        w.local_get(L_CPU);
        w.mem_op(wasm::OP_I64_LOAD, 3, OFF_STEPS);
        w.local_get(loc_steps);
        w.u8(wasm::OP_I64_ADD);
        w.mem_op(wasm::OP_I64_STORE, 3, OFF_STEPS);
    }

    // Exit with static target PC and known exit reason (or auto-classified sentinel/tramp/continue).
    void emit_exit_static(uint64_t target_pc, int32_t forced_reason) {
        emit_flush_state();
        w.local_get(L_CPU);
        w.i64_const(static_cast<int64_t>(target_pc));
        w.mem_op(wasm::OP_I64_STORE, 3, OFF_PC);

        if (forced_reason >= 0) {
            w.local_get(L_CPU);
            w.i32_const(forced_reason);
            w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
            w.i32_const(forced_reason);
            w.u8(wasm::OP_RETURN);
            return;
        }
        if (target_pc >= tramp_base) {
            w.local_get(L_CPU);
            w.i32_const(WASMANY_EXIT_TRAMPOLINE);
            w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
            w.i32_const(WASMANY_EXIT_TRAMPOLINE);
            w.u8(wasm::OP_RETURN);
            return;
        }
        // Check target_pc == cpu->sentinel_pc
        w.i64_const(static_cast<int64_t>(target_pc));
        w.local_get(L_CPU);
        w.mem_op(wasm::OP_I64_LOAD, 3, OFF_SENTINEL);
        w.u8(wasm::OP_I64_EQ);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            w.local_get(L_CPU);
            w.i32_const(WASMANY_EXIT_RET_SENTINEL);
            w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
            w.i32_const(WASMANY_EXIT_RET_SENTINEL);
            w.u8(wasm::OP_RETURN);
        w.u8(wasm::OP_END);
        w.local_get(L_CPU);
        w.i32_const(WASMANY_EXIT_CONTINUE);
        w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
        w.i32_const(WASMANY_EXIT_CONTINUE);
        w.u8(wasm::OP_RETURN);
    }

    // Exit with dynamic target PC stored in `target_local` (i64).
    void emit_exit_dynamic(uint32_t target_local) {
        emit_flush_state();
        w.local_get(L_CPU);
        w.local_get(target_local);
        w.mem_op(wasm::OP_I64_STORE, 3, OFF_PC);

        // If target == sentinel -> EXIT_RET_SENTINEL
        w.local_get(target_local);
        w.local_get(L_CPU);
        w.mem_op(wasm::OP_I64_LOAD, 3, OFF_SENTINEL);
        w.u8(wasm::OP_I64_EQ);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            w.local_get(L_CPU);
            w.i32_const(WASMANY_EXIT_RET_SENTINEL);
            w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
            w.i32_const(WASMANY_EXIT_RET_SENTINEL);
            w.u8(wasm::OP_RETURN);
        w.u8(wasm::OP_END);

        // If target >= tramp_base -> EXIT_TRAMPOLINE
        w.local_get(target_local);
        w.i64_const(static_cast<int64_t>(tramp_base));
        w.u8(wasm::OP_I64_GE_U);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            w.local_get(L_CPU);
            w.i32_const(WASMANY_EXIT_TRAMPOLINE);
            w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
            w.i32_const(WASMANY_EXIT_TRAMPOLINE);
            w.u8(wasm::OP_RETURN);
        w.u8(wasm::OP_END);

        w.local_get(L_CPU);
        w.i32_const(WASMANY_EXIT_CONTINUE);
        w.mem_op(wasm::OP_I32_STORE, 2, OFF_EXIT_REASON);
        w.i32_const(WASMANY_EXIT_CONTINUE);
        w.u8(wasm::OP_RETURN);
    }

    // ---- Inline 3-region Fast Memory Load/Store + Cold Helper Fallback ----
    // Address must already be stored in `loc_addr`.
    // Pushes loaded value as i64 onto the Wasm stack.
    void emit_load_u(uint32_t size) {
        uint8_t load_op = wasm::OP_I64_LOAD;
        uint32_t slow_fn = FN_R64;
        bool slow_is_i32 = false;
        switch (size) {
            case 0: load_op = wasm::OP_I64_LOAD8_U;  slow_fn = FN_R8;  slow_is_i32 = true; break;
            case 1: load_op = wasm::OP_I64_LOAD16_U; slow_fn = FN_R16; slow_is_i32 = true; break;
            case 2: load_op = wasm::OP_I64_LOAD32_U; slow_fn = FN_R32; slow_is_i32 = true; break;
            default: load_op = wasm::OP_I64_LOAD;    slow_fn = FN_R64; slow_is_i32 = false; break;
        }

        // Fast check 1: heap
        w.local_get(loc_addr); w.local_get(loc_heap_base); w.u8(wasm::OP_I64_SUB);
        w.local_tee(loc_off); w.local_get(loc_heap_lim); w.u8(wasm::OP_I64_LT_U);
        w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
            w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64);
            w.local_get(loc_heap_ptr); w.u8(wasm::OP_I32_ADD);
            w.mem_op(load_op, 0, 0);
        w.u8(wasm::OP_ELSE);
            // Fast check 2: stack
            w.local_get(loc_addr); w.local_get(loc_stack_base); w.u8(wasm::OP_I64_SUB);
            w.local_tee(loc_off); w.local_get(loc_stack_lim); w.u8(wasm::OP_I64_LT_U);
            w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64);
                w.local_get(loc_stack_ptr); w.u8(wasm::OP_I32_ADD);
                w.mem_op(load_op, 0, 0);
            w.u8(wasm::OP_ELSE);
                // Fast check 3: image
                w.local_get(loc_addr); w.local_get(loc_img_base); w.u8(wasm::OP_I64_SUB);
                w.local_tee(loc_off); w.local_get(loc_img_lim); w.u8(wasm::OP_I64_LT_U);
                w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                    w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64);
                    w.local_get(loc_img_ptr); w.u8(wasm::OP_I32_ADD);
                    w.mem_op(load_op, 0, 0);
                w.u8(wasm::OP_ELSE);
                    w.local_get(L_MEM);
                    w.local_get(loc_addr);
                    w.call(slow_fn);
                    if (slow_is_i32) w.u8(wasm::OP_I64_EXTEND_I32_U);
                w.u8(wasm::OP_END);
            w.u8(wasm::OP_END);
        w.u8(wasm::OP_END);
    }

    // Address in `loc_addr`, value (i64) in `val_local`.
    void emit_store(uint32_t size, uint32_t val_local) {
        uint8_t store_op = wasm::OP_I64_STORE;
        uint32_t slow_fn = FN_W64;
        bool slow_is_i32 = false;
        switch (size) {
            case 0: store_op = wasm::OP_I64_STORE8;  slow_fn = FN_W8;  slow_is_i32 = true; break;
            case 1: store_op = wasm::OP_I64_STORE16; slow_fn = FN_W16; slow_is_i32 = true; break;
            case 2: store_op = wasm::OP_I64_STORE32; slow_fn = FN_W32; slow_is_i32 = true; break;
            default: store_op = wasm::OP_I64_STORE;  slow_fn = FN_W64; slow_is_i32 = false; break;
        }

        // Fast check 1: heap
        w.local_get(loc_addr); w.local_get(loc_heap_base); w.u8(wasm::OP_I64_SUB);
        w.local_tee(loc_off); w.local_get(loc_heap_lim); w.u8(wasm::OP_I64_LT_U);
        w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
            w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64);
            w.local_get(loc_heap_ptr); w.u8(wasm::OP_I32_ADD);
            w.local_get(val_local);
            w.mem_op(store_op, 0, 0);
        w.u8(wasm::OP_ELSE);
            // Fast check 2: stack
            w.local_get(loc_addr); w.local_get(loc_stack_base); w.u8(wasm::OP_I64_SUB);
            w.local_tee(loc_off); w.local_get(loc_stack_lim); w.u8(wasm::OP_I64_LT_U);
            w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                w.local_get(loc_off); w.u8(wasm::OP_I32_WRAP_I64);
                w.local_get(loc_stack_ptr); w.u8(wasm::OP_I32_ADD);
                w.local_get(val_local);
                w.mem_op(store_op, 0, 0);
            w.u8(wasm::OP_ELSE);
                // Image & extra regions go through slow_fn so read-only .text/.rodata
                // protection (img_ro_end / extra_ro_end) is enforced identically to Tier-1.
                w.local_get(L_MEM);
                w.local_get(loc_addr);
                w.local_get(val_local);
                if (slow_is_i32) w.u8(wasm::OP_I32_WRAP_I64);
                w.call(slow_fn);
            w.u8(wasm::OP_END);
        w.u8(wasm::OP_END);
    }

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
            emit_exit_static(target_pc, -1);
            return;
        }
        bool is_back_edge = (target_pc <= cur_pc);
        if (is_back_edge) {
            // Cooperative budget check on loop back-edges
            w.local_get(loc_steps);
            w.local_get(L_MAX_STEPS);
            w.u8(wasm::OP_I64_GE_U);
            w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                emit_exit_static(target_pc, WASMANY_EXIT_STEP_BUDGET);
            w.u8(wasm::OP_END);
        }
        if (single_self_loop) {
            // Single flat loop at depth = extra_depth
            w.br(extra_depth);
            return;
        }
        // Multi-block dispatcher: loop $dispatch is at depth (num_blocks - 1 - bi) + extra_depth
        if (num_blocks == 1) {
            // Single non-looping block shouldn't have target_blk == 0, but just in case
            emit_exit_static(target_pc, -1);
            return;
        }
        w.i32_const(static_cast<int32_t>(target_blk));
        w.local_set(loc_bb);
        w.br((num_blocks - 1u - bi) + extra_depth);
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
        if (bb.succ_fall != static_cast<int16_t>(bi + 1) || bb.fall_pc <= br_pc || single_self_loop) {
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
                    uint64_t val = sf ? static_cast<uint64_t>(static_cast<int64_t>(pc & ~0xfffULL) + (imm << 12))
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
                    emit_exit_static(bb.taken_pc, -1);
                } else {
                    if (bb.succ_taken != static_cast<int16_t>(bi + 1) || bb.taken_pc <= pc || single_self_loop) {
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
                if (bb.succ_fall != static_cast<int16_t>(bi + 1) || bb.fall_pc <= pc || single_self_loop) {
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
                if (bb.succ_fall != static_cast<int16_t>(bi + 1) || bb.fall_pc <= pc || single_self_loop) {
                    emit_branch_to(bi, pc, bb.fall_pc, bb.succ_fall, 0);
                }
                return;
            }
            if ((ins & 0xff000010u) == 0x54000000u) { // B.cond
                emit_cond(ins & 0xfu);
                w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
                    emit_branch_to(bi, pc, bb.taken_pc, bb.succ_taken, 1);
                w.u8(wasm::OP_END);
                if (bb.succ_fall != static_cast<int16_t>(bi + 1) || bb.fall_pc <= pc || single_self_loop) {
                    emit_branch_to(bi, pc, bb.fall_pc, bb.succ_fall, 0);
                }
                return;
            }
            if ((ins & 0xfe000000u) == 0xd6000000u) { // BR / BLR / RET / RETAA / RETAB
                uint32_t opc = (ins >> 21) & 0xfu;
                uint32_t rn = (ins >> 5) & 31u;
                if ((ins & 0xfffffbffu) == 0xd65f0bffu) {
                    emit_getX(30u); w.local_set(loc_t0);
                    emit_exit_dynamic(loc_t0);
                    return;
                }
                emit_getX(rn); w.local_set(loc_t0); // read target BEFORE overwriting X30!
                if (opc == 1u || opc == 9u) {
                    w.i64_const(static_cast<int64_t>(pc + 4));
                    emit_setX(30u);
                }
                emit_exit_dynamic(loc_t0);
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

            // 3a. Load literal
            if ((ins & 0x3b000000u) == 0x18000000u) {
                uint32_t opc = (ins >> 30) & 3u;
                uint32_t v = (ins >> 26) & 1u;
                int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) << 2;
                uint64_t addr = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
                if (v == 1u) {
                    w.i64_const(static_cast<int64_t>(addr)); w.local_set(loc_addr);
                    w.local_get(L_CPU);
                    emit_load_u(opc == 0u ? 2u : 3u);
                    w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rt * 8u);
                    w.local_get(L_CPU);
                    if (opc == 2u) {
                        w.i64_const(static_cast<int64_t>(addr + 8)); w.local_set(loc_addr);
                        emit_load_u(3u);
                    } else {
                        w.i64_const(0);
                    }
                    w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + rt * 8u);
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
                    auto load_v = [&](uint32_t reg) {
                        w.local_get(L_CPU);
                        emit_load_u(scale == 2u ? 2u : 3u);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + reg * 8u);
                        w.local_get(L_CPU);
                        if (scale == 4u) {
                            w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                            emit_load_u(3u);
                            w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_SUB); w.local_set(loc_addr);
                        } else {
                            w.i64_const(0);
                        }
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + reg * 8u);
                    };
                    auto store_v = [&](uint32_t reg) {
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + reg * 8u);
                        w.local_set(loc_t0);
                        emit_store(scale == 2u ? 2u : 3u, loc_t0);
                        if (scale == 4u) {
                            w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VHI + reg * 8u);
                            w.local_set(loc_t0);
                            emit_store(3u, loc_t0);
                            w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_SUB); w.local_set(loc_addr);
                        }
                    };
                    if (isLoad) {
                        load_v(rt);
                        w.local_get(loc_addr); w.i64_const(static_cast<int64_t>(step)); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                        load_v(rt2);
                    } else {
                        store_v(rt);
                        w.local_get(loc_addr); w.i64_const(static_cast<int64_t>(step)); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                        store_v(rt2);
                    }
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
                    if (opc & 1u) { // load FP
                        w.local_get(L_CPU);
                        emit_load_u(scale == 4u ? 3u : scale);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rt * 8u);
                        w.local_get(L_CPU);
                        if (scale == 4u) {
                            w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                            emit_load_u(3u);
                        } else {
                            w.i64_const(0);
                        }
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + rt * 8u);
                    } else { // store FP
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rt * 8u);
                        w.local_set(loc_t0);
                        emit_store(scale == 4u ? 3u : scale, loc_t0);
                        if (scale == 4u) {
                            w.local_get(loc_addr); w.i64_const(8); w.u8(wasm::OP_I64_ADD); w.local_set(loc_addr);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VHI + rt * 8u);
                            w.local_set(loc_t0);
                            emit_store(3u, loc_t0);
                        }
                    }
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

        // 5. Hot Scalar FP instructions
        if ((op0 & 0x7u) == 0x7u) {
            uint32_t rd = ins & 31u;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rm = (ins >> 16) & 31u;

            auto load_fp_d = [&](uint32_t r) { w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, OFF_VLO + r * 8u); };
            auto load_fp_s = [&](uint32_t r) { w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, OFF_VLO + r * 8u); };
            auto zero_vhi = [&](uint32_t r) {
                w.local_get(L_CPU); w.i64_const(0); w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + r * 8u);
            };

            if ((ins & 0x5f200000u) == 0x1e200000u) {
                bool sf = (ins >> 31) != 0;
                uint32_t ftype = (ins >> 22) & 3u;

                // FP 1-src
                if (((ins >> 21) & 1u) == 1u && (ins & 0x00007c00u) == 0x00004000u && ((ins >> 31) & 1u) == 0u) {
                    uint32_t opc = (ins >> 15) & 0x3fu;
                    if (ftype == 1u) {
                        if (opc == 4u) { // FCVT S <- D
                            w.local_get(L_CPU);
                            load_fp_d(rn); w.u8(wasm::OP_F32_DEMOTE_F64);
                            w.u8(wasm::OP_I32_REINTERPRET_F32); w.u8(wasm::OP_I64_EXTEND_I32_U);
                            w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                        } else {
                            w.local_get(L_CPU);
                            load_fp_d(rn);
                            if (opc == 1u) w.u8(wasm::OP_F64_ABS);
                            else if (opc == 2u) w.u8(wasm::OP_F64_NEG);
                            else if (opc == 3u) w.u8(wasm::OP_F64_SQRT);
                            w.mem_op(wasm::OP_F64_STORE, 3, OFF_VLO + rd * 8u);
                        }
                    } else {
                        if (opc == 5u) { // FCVT D <- S
                            w.local_get(L_CPU);
                            load_fp_s(rn); w.u8(wasm::OP_F64_PROMOTE_F32);
                            w.mem_op(wasm::OP_F64_STORE, 3, OFF_VLO + rd * 8u);
                        } else {
                            w.local_get(L_CPU);
                            load_fp_s(rn);
                            if (opc == 1u) w.u8(wasm::OP_F32_ABS);
                            else if (opc == 2u) w.u8(wasm::OP_F32_NEG);
                            else if (opc == 3u) w.u8(wasm::OP_F32_SQRT);
                            w.u8(wasm::OP_I32_REINTERPRET_F32); w.u8(wasm::OP_I64_EXTEND_I32_U);
                            w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                        }
                    }
                    zero_vhi(rd);
                    return;
                }

                // FP Compare
                if ((ins & 0x7f20fc07u) == 0x1e202000u) {
                    uint32_t opc2 = (ins >> 3) & 3u;
                    auto push_a = [&]() { if (ftype == 1u) load_fp_d(rn); else { load_fp_s(rn); w.u8(wasm::OP_F64_PROMOTE_F32); } };
                    auto push_b = [&]() {
                        if (opc2 & 1u) { w.i64_const(0); w.u8(wasm::OP_F64_REINTERPRET_I64); }
                        else if (ftype == 1u) load_fp_d(rm);
                        else { load_fp_s(rm); w.u8(wasm::OP_F64_PROMOTE_F32); }
                    };
                    // if a == b -> 0x60000000 else if a < b -> 0x80000000 else if a > b -> 0x20000000 else NaN -> 0x30000000
                    push_a(); push_b(); w.u8(wasm::OP_F64_EQ);
                    w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32); w.i32_const(0x60000000);
                    w.u8(wasm::OP_ELSE);
                        push_a(); push_b(); w.u8(wasm::OP_F64_LT);
                        w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32); w.i32_const(static_cast<int32_t>(0x80000000u));
                        w.u8(wasm::OP_ELSE);
                            push_a(); push_b(); w.u8(wasm::OP_F64_GT);
                            w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32); w.i32_const(0x20000000);
                            w.u8(wasm::OP_ELSE); w.i32_const(0x30000000);
                            w.u8(wasm::OP_END);
                        w.u8(wasm::OP_END);
                    w.u8(wasm::OP_END);
                    w.local_set(loc_nzcv);
                    return;
                }

                // FMOV imm8
                if ((ins & 0x7f201fe0u) == 0x1e201000u) {
                    uint64_t dbits = decode_fp_imm8_bits((ins >> 13) & 0xffu);
                    w.local_get(L_CPU);
                    if (ftype == 1u) {
                        w.i64_const(static_cast<int64_t>(dbits));
                    } else {
                        w.i64_const(static_cast<int64_t>(dbits));
                        w.u8(wasm::OP_F64_REINTERPRET_I64);
                        w.u8(wasm::OP_F32_DEMOTE_F64);
                        w.u8(wasm::OP_I32_REINTERPRET_F32);
                        w.u8(wasm::OP_I64_EXTEND_I32_U);
                    }
                    w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                    zero_vhi(rd);
                    return;
                }

                // FCSEL
                if ((ins & 0x7f200c00u) == 0x1e200c00u) {
                    w.local_get(L_CPU);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rn * 8u);
                    if (ftype == 0u) emit_mask32();
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rm * 8u);
                    if (ftype == 0u) emit_mask32();
                    emit_cond((ins >> 12) & 0xfu);
                    w.u8(wasm::OP_SELECT);
                    w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                    zero_vhi(rd);
                    return;
                }

                // FP 2-source (FMUL, FDIV, FADD, FSUB, FMAX, FMIN, FMAXNM, FMINNM, FNMUL)
                if ((ins & 0x7f200c00u) == 0x1e200800u) {
                    uint32_t opc = (ins >> 12) & 0xfu;
                    w.local_get(L_CPU);
                    if (ftype == 1u) {
                        load_fp_d(rn); load_fp_d(rm);
                        switch (opc) {
                            case 0: w.u8(wasm::OP_F64_MUL); break;
                            case 1: w.u8(wasm::OP_F64_DIV); break;
                            case 2: w.u8(wasm::OP_F64_ADD); break;
                            case 3: w.u8(wasm::OP_F64_SUB); break;
                            case 4: case 6: w.u8(wasm::OP_F64_MAX); break;
                            case 5: case 7: w.u8(wasm::OP_F64_MIN); break;
                            case 8: w.u8(wasm::OP_F64_MUL); w.u8(wasm::OP_F64_NEG); break;
                        }
                        w.mem_op(wasm::OP_F64_STORE, 3, OFF_VLO + rd * 8u);
                    } else {
                        load_fp_s(rn); load_fp_s(rm);
                        switch (opc) {
                            case 0: w.u8(wasm::OP_F32_MUL); break;
                            case 1: w.u8(wasm::OP_F32_DIV); break;
                            case 2: w.u8(wasm::OP_F32_ADD); break;
                            case 3: w.u8(wasm::OP_F32_SUB); break;
                            case 4: case 6: w.u8(wasm::OP_F32_MAX); break;
                            case 5: case 7: w.u8(wasm::OP_F32_MIN); break;
                            case 8: w.u8(wasm::OP_F32_MUL); w.u8(wasm::OP_F32_NEG); break;
                        }
                        w.u8(wasm::OP_I32_REINTERPRET_F32); w.u8(wasm::OP_I64_EXTEND_I32_U);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                    }
                    zero_vhi(rd);
                    return;
                }

                // FCVTZS / FCVTZU / SCVTF / UCVTF / FMOV GPR<->FP
                if ((ins & 0x5f20fc00u) == 0x1e200000u) {
                    uint32_t rmode = (ins >> 19) & 3u;
                    uint32_t opcode = (ins >> 16) & 7u;
                    if (ftype == 2u) {
                        if (opcode == 6u) { // FMOV Xd, Vn.D[1]
                            if (rd != 31u) {
                                w.local_get(L_CPU);
                                w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VHI + rn * 8u);
                                emit_setX(rd);
                            }
                        } else { // FMOV Vd.D[1], Xn (preserves V_LO!)
                            w.local_get(L_CPU);
                            emit_getX(rn);
                            w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + rd * 8u);
                        }
                        return;
                    }
                    if (rmode == 3u && (opcode == 0u || opcode == 1u)) {
                        if (rd != 31u) {
                            if (ftype == 1u) load_fp_d(rn);
                            else load_fp_s(rn);
                            w.u8(wasm::OP_FC_PREFIX);
                            if (sf) {
                                if (ftype == 1u) w.u8(opcode == 0u ? wasm::FC_I64_TRUNC_SAT_F64_S : wasm::FC_I64_TRUNC_SAT_F64_U);
                                else w.u8(opcode == 0u ? wasm::FC_I64_TRUNC_SAT_F32_S : wasm::FC_I64_TRUNC_SAT_F32_U);
                            } else {
                                if (ftype == 1u) w.u8(opcode == 0u ? wasm::FC_I32_TRUNC_SAT_F64_S : wasm::FC_I32_TRUNC_SAT_F64_U);
                                else w.u8(opcode == 0u ? wasm::FC_I32_TRUNC_SAT_F32_S : wasm::FC_I32_TRUNC_SAT_F32_U);
                                w.u8(wasm::OP_I64_EXTEND_I32_U);
                            }
                            emit_setX(rd);
                        }
                        return;
                    }
                    if (opcode == 2u || opcode == 3u) {
                        w.local_get(L_CPU);
                        emit_getX(rn);
                        if (ftype == 1u) {
                            if (sf) w.u8(opcode == 2u ? wasm::OP_F64_CONVERT_I64_S : wasm::OP_F64_CONVERT_I64_U);
                            else { w.u8(wasm::OP_I32_WRAP_I64); w.u8(opcode == 2u ? wasm::OP_F64_CONVERT_I32_S : wasm::OP_F64_CONVERT_I32_U); }
                            w.mem_op(wasm::OP_F64_STORE, 3, OFF_VLO + rd * 8u);
                        } else {
                            if (sf) w.u8(opcode == 2u ? wasm::OP_F32_CONVERT_I64_S : wasm::OP_F32_CONVERT_I64_U);
                            else { w.u8(wasm::OP_I32_WRAP_I64); w.u8(opcode == 2u ? wasm::OP_F32_CONVERT_I32_S : wasm::OP_F32_CONVERT_I32_U); }
                            w.u8(wasm::OP_I32_REINTERPRET_F32); w.u8(wasm::OP_I64_EXTEND_I32_U);
                            w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                        }
                        zero_vhi(rd);
                        return;
                    }
                    if (opcode == 6u) { // FMOV GPR <- FP
                        if (rd != 31u) {
                            w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rn * 8u);
                            if (ftype == 0u) emit_mask32();
                            emit_setX(rd);
                        }
                        return;
                    }
                    if (opcode == 7u) { // FMOV FP <- GPR
                        w.local_get(L_CPU);
                        emit_getX(rn);
                        if (ftype == 0u) emit_mask32();
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                        zero_vhi(rd);
                        return;
                    }
                }
            }
            // FP 3-source (FMADD/FMSUB/FNMADD/FNMSUB)
            if ((ins & 0x7f000000u) == 0x1f000000u) {
                uint32_t ftype = (ins >> 22) & 3u;
                uint32_t o1 = (ins >> 21) & 1u;
                uint32_t o0 = (ins >> 15) & 1u;
                uint32_t ra = (ins >> 10) & 31u;
                w.local_get(L_CPU);
                if (ftype == 1u) {
                    load_fp_d(ra); load_fp_d(rn); load_fp_d(rm); w.u8(wasm::OP_F64_MUL);
                    w.u8(o0 == 0u ? wasm::OP_F64_ADD : wasm::OP_F64_SUB);
                    if (o1 == 1u) w.u8(wasm::OP_F64_NEG);
                    w.mem_op(wasm::OP_F64_STORE, 3, OFF_VLO + rd * 8u);
                } else {
                    load_fp_s(ra); w.u8(wasm::OP_F64_PROMOTE_F32);
                    load_fp_s(rn); w.u8(wasm::OP_F64_PROMOTE_F32);
                    load_fp_s(rm); w.u8(wasm::OP_F64_PROMOTE_F32);
                    w.u8(wasm::OP_F64_MUL);
                    w.u8(o0 == 0u ? wasm::OP_F64_ADD : wasm::OP_F64_SUB);
                    if (o1 == 1u) w.u8(wasm::OP_F64_NEG);
                    w.u8(wasm::OP_F32_DEMOTE_F64);
                    w.u8(wasm::OP_I32_REINTERPRET_F32); w.u8(wasm::OP_I64_EXTEND_I32_U);
                    w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                }
                zero_vhi(rd);
                return;
            }
            // Advanced SIMD bitwise logical 3-same (AND/BIC/ORR/MOV/ORN/EOR/BSL/BIT/BIF)
            if ((ins & 0x9f20fc00u) == 0x0e201c00u) {
                uint32_t q = (ins >> 30) & 1u;
                uint32_t u = (ins >> 29) & 1u;
                uint32_t size = (ins >> 22) & 3u;
                auto emit_lane = [&](uint32_t voff) {
                    w.local_get(L_CPU);
                    if (u == 0u && size == 2u && rn == rm) {
                        // Fast path: MOV Vd, Vn (ORR Vd, Vn, Vn)
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                    } else if (u == 0u) {
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rm * 8u);
                        if (size == 1u || size == 3u) { w.i64_const(-1); w.u8(wasm::OP_I64_XOR); }
                        w.u8((size <= 1u) ? wasm::OP_I64_AND : wasm::OP_I64_OR);
                    } else if (size == 0u) { // EOR
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rm * 8u);
                        w.u8(wasm::OP_I64_XOR);
                    } else { // BSL(1), BIT(2), BIF(3)
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u); w.local_set(loc_t0);
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rm * 8u); w.local_set(loc_t1);
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rd * 8u); w.local_set(loc_t2);
                        if (size == 1u) { // (d & a) | (~d & b)
                            w.local_get(loc_t2); w.local_get(loc_t0); w.u8(wasm::OP_I64_AND);
                            w.local_get(loc_t2); w.i64_const(-1); w.u8(wasm::OP_I64_XOR);
                            w.local_get(loc_t1); w.u8(wasm::OP_I64_AND);
                            w.u8(wasm::OP_I64_OR);
                        } else if (size == 2u) { // (d & ~b) | (a & b)
                            w.local_get(loc_t2); w.local_get(loc_t1); w.i64_const(-1); w.u8(wasm::OP_I64_XOR); w.u8(wasm::OP_I64_AND);
                            w.local_get(loc_t0); w.local_get(loc_t1); w.u8(wasm::OP_I64_AND);
                            w.u8(wasm::OP_I64_OR);
                        } else { // (d & b) | (a & ~b)
                            w.local_get(loc_t2); w.local_get(loc_t1); w.u8(wasm::OP_I64_AND);
                            w.local_get(loc_t0); w.local_get(loc_t1); w.i64_const(-1); w.u8(wasm::OP_I64_XOR); w.u8(wasm::OP_I64_AND);
                            w.u8(wasm::OP_I64_OR);
                        }
                    }
                    w.mem_op(wasm::OP_I64_STORE, 3, voff + rd * 8u);
                };
                emit_lane(OFF_VLO);
                if (q) emit_lane(OFF_VHI);
                else zero_vhi(rd);
                return;
            }
            // Advanced SIMD integer ADD/SUB 3-same (2S/4S/2D)
            if ((ins & 0x9f20fc00u) == 0x0e208400u && (((ins >> 22) & 3u) >= 2u)) {
                uint32_t q = (ins >> 30) & 1u;
                uint32_t u = (ins >> 29) & 1u; // 0=ADD, 1=SUB
                uint32_t size = (ins >> 22) & 3u;
                if (size == 3u) { // 2D
                    uint8_t op64 = u ? wasm::OP_I64_SUB : wasm::OP_I64_ADD;
                    w.local_get(L_CPU);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rn * 8u);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rm * 8u);
                    w.u8(op64);
                    w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                    if (q) {
                        w.local_get(L_CPU);
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VHI + rn * 8u);
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VHI + rm * 8u);
                        w.u8(op64);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + rd * 8u);
                    } else {
                        zero_vhi(rd);
                    }
                } else { // 2S / 4S
                    uint8_t op32 = u ? wasm::OP_I32_SUB : wasm::OP_I32_ADD;
                    auto emit_s_pair = [&](uint32_t voff) {
                        for (uint32_t b = 0; b < 8u; b += 4u) {
                            w.local_get(L_CPU);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, voff + rn * 8u + b);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, voff + rm * 8u + b);
                            w.u8(op32);
                            w.mem_op(wasm::OP_I32_STORE, 2, voff + rd * 8u + b);
                        }
                    };
                    emit_s_pair(OFF_VLO);
                    if (q) emit_s_pair(OFF_VHI);
                    else zero_vhi(rd);
                }
                return;
            }
            // Advanced SIMD modified immediate (MOVI/MVNI/ORR/BIC/FMOV)
            if ((ins & 0x9ff80c00u) == 0x0f000400u) {
                uint32_t q = (ins >> 30) & 1u;
                uint32_t op = (ins >> 29) & 1u;
                uint32_t cmode = (ins >> 12) & 0xfu;
                uint64_t imm8 = (static_cast<uint64_t>((ins >> 16) & 7u) << 5) | ((ins >> 5) & 0x1fu);
                uint64_t val = 0;
                uint32_t kind = 0; // 0=mov, 1=mvn, 2=orr, 3=bic
                if ((cmode & 0x9u) == 0x0u) {
                    uint64_t w32 = (imm8 << ((cmode >> 1) * 8u)) & 0xffffffffULL;
                    val = w32 | (w32 << 32);
                    if (op) kind = 1;
                } else if ((cmode & 0x9u) == 0x1u) {
                    uint64_t w32 = (imm8 << ((cmode >> 1) * 8u)) & 0xffffffffULL;
                    val = w32 | (w32 << 32);
                    kind = op ? 3u : 2u;
                } else if ((cmode & 0xdu) == 0x8u) {
                    uint64_t h16 = (imm8 << (((cmode >> 1) & 1u) * 8u)) & 0xffffULL;
                    val = h16 | (h16 << 16) | (h16 << 32) | (h16 << 48);
                    if (op) kind = 1;
                } else if ((cmode & 0xdu) == 0x9u) {
                    uint64_t h16 = (imm8 << (((cmode >> 1) & 1u) * 8u)) & 0xffffULL;
                    val = h16 | (h16 << 16) | (h16 << 32) | (h16 << 48);
                    kind = op ? 3u : 2u;
                } else if ((cmode & 0xeu) == 0xcu) {
                    uint32_t sh = ((cmode & 1u) + 1u) * 8u;
                    uint64_t w32 = ((imm8 << sh) | ((1ULL << sh) - 1ULL)) & 0xffffffffULL;
                    val = w32 | (w32 << 32);
                    if (op) kind = 1;
                } else if (cmode == 0xeu && op == 0u) {
                    val = imm8 * 0x0101010101010101ULL;
                } else if (cmode == 0xeu && op == 1u) {
                    for (int i = 0; i < 8; i++) if ((imm8 >> i) & 1ULL) val |= 0xffULL << (i * 8);
                } else if (cmode == 0xfu) {
                    uint64_t dbits = decode_fp_imm8_bits(static_cast<uint32_t>(imm8));
                    if (op == 1u) {
                        val = dbits;
                    } else {
                        // Demote double -> float via Wasm at compile/run time
                        w.local_get(L_CPU);
                        w.i64_const(static_cast<int64_t>(dbits));
                        w.u8(wasm::OP_F64_REINTERPRET_I64);
                        w.u8(wasm::OP_F32_DEMOTE_F64);
                        w.u8(wasm::OP_I32_REINTERPRET_F32);
                        w.u8(wasm::OP_I64_EXTEND_I32_U);
                        w.local_tee(loc_t0);
                        w.local_get(loc_t0); w.i64_const(32); w.u8(wasm::OP_I64_SHL);
                        w.u8(wasm::OP_I64_OR); w.local_tee(loc_t0);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                        w.local_get(L_CPU);
                        if (q) w.local_get(loc_t0); else w.i64_const(0);
                        w.mem_op(wasm::OP_I64_STORE, 3, OFF_VHI + rd * 8u);
                        return;
                    }
                }
                if (kind == 1u) { val = ~val; kind = 0u; }
                auto emit_mod = [&](uint32_t voff) {
                    w.local_get(L_CPU);
                    if (kind == 0u) {
                        w.i64_const(static_cast<int64_t>(val));
                    } else if (kind == 2u) {
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rd * 8u);
                        w.i64_const(static_cast<int64_t>(val)); w.u8(wasm::OP_I64_OR);
                    } else {
                        w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rd * 8u);
                        w.i64_const(static_cast<int64_t>(~val)); w.u8(wasm::OP_I64_AND);
                    }
                    w.mem_op(wasm::OP_I64_STORE, 3, voff + rd * 8u);
                };
                emit_mod(OFF_VLO);
                if (q) emit_mod(OFF_VHI);
                else zero_vhi(rd);
                return;
            }
            // Advanced SIMD float 3-same (FADD/FSUB/FMUL/FDIV/FMLA/FMLS/FMAX/FMIN/FMAXNM/FMINNM on 2S/4S/2D)
            if ((ins & 0x9f200400u) == 0x0e200400u) {
                uint32_t q = (ins >> 30) & 1u;
                uint32_t u = (ins >> 29) & 1u;
                uint32_t sz = (ins >> 22) & 3u;
                uint32_t opc = (ins >> 11) & 0x1fu;
                bool is_f64 = (sz & 1u) != 0u;
                bool hi = (sz & 2u) != 0u;
                auto emit_fop = [&](bool f64) {
                    if (u == 0u && opc == 0x1au) w.u8(hi ? (f64 ? wasm::OP_F64_SUB : wasm::OP_F32_SUB) : (f64 ? wasm::OP_F64_ADD : wasm::OP_F32_ADD));
                    else if (u == 1u && opc == 0x1bu) w.u8(f64 ? wasm::OP_F64_MUL : wasm::OP_F32_MUL);
                    else if (u == 1u && opc == 0x1fu) w.u8(f64 ? wasm::OP_F64_DIV : wasm::OP_F32_DIV);
                    else if (u == 0u && (opc == 0x1eu || opc == 0x18u)) w.u8(hi ? (f64 ? wasm::OP_F64_MIN : wasm::OP_F32_MIN) : (f64 ? wasm::OP_F64_MAX : wasm::OP_F32_MAX));
                };
                bool is_fma = (u == 0u && opc == 0x19u);
                if (is_f64) {
                    for (uint32_t p = 0; p < 2u; p++) {
                        uint32_t voff = (p == 0u) ? OFF_VLO : OFF_VHI;
                        w.local_get(L_CPU);
                        if (is_fma) {
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rd * 8u);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rn * 8u);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rm * 8u);
                            w.u8(wasm::OP_F64_MUL);
                            w.u8(hi ? wasm::OP_F64_SUB : wasm::OP_F64_ADD);
                        } else {
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rn * 8u);
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rm * 8u);
                            emit_fop(true);
                        }
                        w.mem_op(wasm::OP_F64_STORE, 3, voff + rd * 8u);
                    }
                } else {
                    auto emit_s_pair = [&](uint32_t voff) {
                        for (uint32_t b = 0; b < 8u; b += 4u) {
                            w.local_get(L_CPU);
                            if (is_fma) {
                                w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rd * 8u + b);
                                w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rn * 8u + b);
                                w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rm * 8u + b);
                                w.u8(wasm::OP_F32_MUL);
                                w.u8(hi ? wasm::OP_F32_SUB : wasm::OP_F32_ADD);
                            } else {
                                w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rn * 8u + b);
                                w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rm * 8u + b);
                                emit_fop(false);
                            }
                            w.mem_op(wasm::OP_F32_STORE, 2, voff + rd * 8u + b);
                        }
                    };
                    emit_s_pair(OFF_VLO);
                    if (q) emit_s_pair(OFF_VHI);
                    else zero_vhi(rd);
                }
                return;
            }
            // SIMD 2-reg misc vector float convert & unary (SCVTF/UCVTF/FCVTZS/FCVTZU/FABS/FNEG/FSQRT on 2S/4S/2D)
            if ((ins & 0x9fbffc00u) == 0x0e21d800u || (ins & 0x9fbffc00u) == 0x0ea1b800u ||
                (ins & 0x9fbffc00u) == 0x0ea0f800u || (ins & 0xbfbffc00u) == 0x2ea1f800u) {
                uint32_t q = (ins >> 30) & 1u;
                uint32_t u = (ins >> 29) & 1u;
                uint32_t sz = (ins >> 22) & 1u;
                bool isCvtToF = (ins & 0x9fbffc00u) == 0x0e21d800u;
                bool isCvtToI = (ins & 0x9fbffc00u) == 0x0ea1b800u;
                bool isAbsNeg = (ins & 0x9fbffc00u) == 0x0ea0f800u;
                if (sz == 1u) {
                    for (uint32_t p = 0; p < 2u; p++) {
                        uint32_t voff = (p == 0u) ? OFF_VLO : OFF_VHI;
                        w.local_get(L_CPU);
                        w.local_get(L_CPU);
                        if (isCvtToF) {
                            w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                            w.u8(u == 0u ? wasm::OP_F64_CONVERT_I64_S : wasm::OP_F64_CONVERT_I64_U);
                            w.mem_op(wasm::OP_F64_STORE, 3, voff + rd * 8u);
                        } else if (isCvtToI) {
                            w.mem_op(wasm::OP_F64_LOAD, 3, voff + rn * 8u);
                            w.u8(wasm::OP_FC_PREFIX);
                            w.u8(u == 0u ? wasm::FC_I64_TRUNC_SAT_F64_S : wasm::FC_I64_TRUNC_SAT_F64_U);
                            w.mem_op(wasm::OP_I64_STORE, 3, voff + rd * 8u);
                        } else {
                            w.mem_op(wasm::OP_F64_LOAD, 3, voff + rn * 8u);
                            w.u8(isAbsNeg ? (u == 0u ? wasm::OP_F64_ABS : wasm::OP_F64_NEG) : wasm::OP_F64_SQRT);
                            w.mem_op(wasm::OP_F64_STORE, 3, voff + rd * 8u);
                        }
                    }
                } else {
                    auto emit_s_pair = [&](uint32_t voff) {
                        for (uint32_t b = 0; b < 8u; b += 4u) {
                            w.local_get(L_CPU);
                            w.local_get(L_CPU);
                            if (isCvtToF) {
                                w.mem_op(wasm::OP_I32_LOAD, 2, voff + rn * 8u + b);
                                w.u8(u == 0u ? wasm::OP_F32_CONVERT_I32_S : wasm::OP_F32_CONVERT_I32_U);
                                w.mem_op(wasm::OP_F32_STORE, 2, voff + rd * 8u + b);
                            } else if (isCvtToI) {
                                w.mem_op(wasm::OP_F32_LOAD, 2, voff + rn * 8u + b);
                                w.u8(wasm::OP_FC_PREFIX);
                                w.u8(u == 0u ? wasm::FC_I32_TRUNC_SAT_F32_S : wasm::FC_I32_TRUNC_SAT_F32_U);
                                w.mem_op(wasm::OP_I32_STORE, 2, voff + rd * 8u + b);
                            } else {
                                w.mem_op(wasm::OP_F32_LOAD, 2, voff + rn * 8u + b);
                                w.u8(isAbsNeg ? (u == 0u ? wasm::OP_F32_ABS : wasm::OP_F32_NEG) : wasm::OP_F32_SQRT);
                                w.mem_op(wasm::OP_F32_STORE, 2, voff + rd * 8u + b);
                            }
                        }
                    };
                    emit_s_pair(OFF_VLO);
                    if (q) emit_s_pair(OFF_VHI);
                    else zero_vhi(rd);
                }
                return;
            }
            // Scalar ADD/SUB Dd, Dn, Dm (0x5ee08400 / 0x7ee08400)
            if ((ins & 0xdfe0fc00u) == 0x5ee08400u) {
                uint32_t u = (ins >> 29) & 1u;
                w.local_get(L_CPU);
                w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rn * 8u);
                w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rm * 8u);
                w.u8(u ? wasm::OP_I64_SUB : wasm::OP_I64_ADD);
                w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                zero_vhi(rd);
                return;
            }
            // ARMv8.2 SHA3: EOR3 / BCAX / XAR / RAX1
            if ((ins & 0xffe08000u) == 0xce000000u || (ins & 0xffe08000u) == 0xce200000u) {
                bool isBcax = (ins & 0x00200000u) != 0u;
                uint32_t ra = (ins >> 10) & 31u;
                for (uint32_t p = 0; p < 2u; p++) {
                    uint32_t voff = p ? OFF_VHI : OFF_VLO;
                    w.local_get(L_CPU);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rm * 8u);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + ra * 8u);
                    if (isBcax) {
                        w.i64_const(-1LL);
                        w.u8(wasm::OP_I64_XOR);
                        w.u8(wasm::OP_I64_AND);
                    } else {
                        w.u8(wasm::OP_I64_XOR);
                    }
                    w.u8(wasm::OP_I64_XOR);
                    w.mem_op(wasm::OP_I64_STORE, 3, voff + rd * 8u);
                }
                return;
            }
            if ((ins & 0xffe00000u) == 0xce800000u) { // XAR
                uint32_t imm6 = (ins >> 10) & 0x3fu;
                for (uint32_t p = 0; p < 2u; p++) {
                    uint32_t voff = p ? OFF_VHI : OFF_VLO;
                    w.local_get(L_CPU);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rm * 8u);
                    w.u8(wasm::OP_I64_XOR);
                    if (imm6 != 0u) { w.i64_const(imm6); w.u8(wasm::OP_I64_ROTR); }
                    w.mem_op(wasm::OP_I64_STORE, 3, voff + rd * 8u);
                }
                return;
            }
            if ((ins & 0xffe0fc00u) == 0xce608c00u) { // RAX1
                for (uint32_t p = 0; p < 2u; p++) {
                    uint32_t voff = p ? OFF_VHI : OFF_VLO;
                    w.local_get(L_CPU);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rn * 8u);
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, voff + rm * 8u);
                    w.i64_const(63); w.u8(wasm::OP_I64_ROTR);
                    w.u8(wasm::OP_I64_XOR);
                    w.mem_op(wasm::OP_I64_STORE, 3, voff + rd * 8u);
                }
                return;
            }
            // SIMD scalar FCVTZS / FCVTZU (0x5ea1b800)
            if ((ins & 0x5fbffc00u) == 0x5ea1b800u) {
                uint32_t u = (ins >> 29) & 1u;
                uint32_t sz = (ins >> 22) & 1u;
                w.local_get(L_CPU);
                if (sz == 1u) {
                    load_fp_d(rn);
                    w.u8(wasm::OP_FC_PREFIX);
                    w.u8(u == 0u ? wasm::FC_I64_TRUNC_SAT_F64_S : wasm::FC_I64_TRUNC_SAT_F64_U);
                } else {
                    load_fp_s(rn);
                    w.u8(wasm::OP_FC_PREFIX);
                    w.u8(u == 0u ? wasm::FC_I32_TRUNC_SAT_F32_S : wasm::FC_I32_TRUNC_SAT_F32_U);
                    w.u8(wasm::OP_I64_EXTEND_I32_U);
                }
                w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                zero_vhi(rd);
                return;
            }
            // DUP scalar element (0x5e000400): MOV Sd/Dd, Vn.Ts[idx]
            if ((ins & 0xffe0fc00u) == 0x5e000400u) {
                uint32_t imm5 = (ins >> 16) & 0x1fu;
                uint32_t tz = 0;
                while (tz < 4u && ((imm5 >> tz) & 1u) == 0u) tz++;
                uint32_t idx = imm5 >> (tz + 1u);
                uint32_t esize = 8u << tz;
                uint32_t bitOff = idx * esize;
                uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
                w.local_get(L_CPU);
                w.local_get(L_CPU);
                if (bitOff < 64u) {
                    w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VLO + rn * 8u);
                    if (bitOff > 0u) { w.i64_const(bitOff); w.u8(wasm::OP_I64_SHR_U); }
                } else {
                    w.mem_op(wasm::OP_I64_LOAD, 3, OFF_VHI + rn * 8u);
                    if (bitOff > 64u) { w.i64_const(bitOff - 64u); w.u8(wasm::OP_I64_SHR_U); }
                }
                if (esize < 64u) { w.i64_const(static_cast<int64_t>(mask)); w.u8(wasm::OP_I64_AND); }
                w.mem_op(wasm::OP_I64_STORE, 3, OFF_VLO + rd * 8u);
                zero_vhi(rd);
                return;
            }
            // Advanced SIMD float vector x indexed element (FMUL/FMLA/FMLS on 2S/4S/2D)
            if ((ins & 0x9f000400u) == 0x0f000000u) {
                uint32_t q = (ins >> 30) & 1u;
                uint32_t sz = (ins >> 22) & 3u;
                uint32_t lBit = (ins >> 21) & 1u;
                uint32_t mBit = (ins >> 20) & 1u;
                uint32_t rmLow = (ins >> 16) & 0xfu;
                uint32_t opc = (ins >> 12) & 0xfu; // 1=FMLA, 5=FMLS, 9=FMUL
                uint32_t hBit = (ins >> 11) & 1u;
                uint32_t vrm = (mBit << 4) | rmLow;
                if (sz == 3u) { // 2D
                    uint32_t srcOff = (hBit ? OFF_VHI : OFF_VLO) + vrm * 8u;
                    // Load indexed double bits into loc_t0 first to avoid aliasing when rd == vrm!
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD, 3, srcOff); w.local_set(loc_t0);
                    for (uint32_t p = 0; p < 2u; p++) {
                        uint32_t voff = (p == 0u) ? OFF_VLO : OFF_VHI;
                        w.local_get(L_CPU);
                        if (opc == 0x1u || opc == 0x5u) {
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rd * 8u);
                        }
                        w.local_get(L_CPU); w.mem_op(wasm::OP_F64_LOAD, 3, voff + rn * 8u);
                        w.local_get(loc_t0); w.u8(wasm::OP_F64_REINTERPRET_I64);
                        w.u8(wasm::OP_F64_MUL);
                        if (opc == 0x1u) w.u8(wasm::OP_F64_ADD);
                        else if (opc == 0x5u) w.u8(wasm::OP_F64_SUB);
                        w.mem_op(wasm::OP_F64_STORE, 3, voff + rd * 8u);
                    }
                } else { // 2S / 4S
                    uint32_t idx = (hBit << 1) | lBit;
                    uint32_t srcOff = ((idx >= 2u) ? OFF_VHI : OFF_VLO) + vrm * 8u + (idx & 1u) * 4u;
                    // Load indexed float bits into loc_t0 first to avoid aliasing when rd == vrm!
                    w.local_get(L_CPU); w.mem_op(wasm::OP_I64_LOAD32_U, 2, srcOff); w.local_set(loc_t0);
                    auto emit_s_pair = [&](uint32_t voff) {
                        for (uint32_t b = 0; b < 8u; b += 4u) {
                            w.local_get(L_CPU);
                            if (opc == 0x1u || opc == 0x5u) {
                                w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rd * 8u + b);
                            }
                            w.local_get(L_CPU); w.mem_op(wasm::OP_F32_LOAD, 2, voff + rn * 8u + b);
                            w.local_get(loc_t0); w.u8(wasm::OP_I32_WRAP_I64); w.u8(wasm::OP_F32_REINTERPRET_I32);
                            w.u8(wasm::OP_F32_MUL);
                            if (opc == 0x1u) w.u8(wasm::OP_F32_ADD);
                            else if (opc == 0x5u) w.u8(wasm::OP_F32_SUB);
                            w.mem_op(wasm::OP_F32_STORE, 2, voff + rd * 8u + b);
                        }
                    };
                    emit_s_pair(OFF_VLO);
                    if (q) emit_s_pair(OFF_VHI);
                    else zero_vhi(rd);
                }
                return;
            }
        }
    }

    void emit_block_body(uint32_t bi) {
        const BasicBlock& bb = blocks[bi];
        // Increment $steps ONCE per basic block!
        w.local_get(loc_steps);
        w.i64_const(static_cast<int64_t>(bb.count));
        w.u8(wasm::OP_I64_ADD);
        w.local_set(loc_steps);

        for (uint32_t i = 0; i < bb.count; i++) {
            uint32_t ins = insns[bb.insns_off + i];
            uint64_t pc = bb.start_pc + static_cast<uint64_t>(i) * 4ULL;
            // Fused CMP/SUBS/TST + B.cond check
            if (i + 2u == bb.count) {
                uint32_t next_ins = insns[bb.insns_off + i + 1u];
                if ((next_ins & 0xff000010u) == 0x54000000u) {
                    if (try_emit_fused_cmp_bcond(bi, ins, next_ins, pc + 4)) {
                        return; // Both instructions emitted!
                    }
                }
            }
            emit_insn(bi, ins, pc);
        }

        // Non-terminator block: handle fallthrough
        if (!bb.ends_with_term) {
            uint64_t last_pc = bb.start_pc + static_cast<uint64_t>(bb.count - 1u) * 4ULL;
            if (bb.succ_fall != static_cast<int16_t>(bi + 1) || bb.fall_pc <= last_pc || single_self_loop) {
                emit_branch_to(bi, last_pc, bb.fall_pc, bb.succ_fall, 0);
            }
        }
    }

    // Emit the complete Wasm 1.0 MVP binary module into `out_wasm`.
    uint32_t emit_module(uint8_t* out_wasm, uint32_t out_cap) {
        w.init(out_wasm, out_cap);

        // Magic + Version 1
        w.u8(0x00); w.u8(0x61); w.u8(0x73); w.u8(0x6d);
        w.u8(0x01); w.u8(0x00); w.u8(0x00); w.u8(0x00);

        // 1. TYPE SECTION (5 types)
        w.u8(wasm::SEC_TYPE);
        uint32_t sz_type = w.begin_sized();
        w.u32(5);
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
        w.patch_size(sz_type);

        // 2. IMPORT SECTION (1 memory + 8 slow-path mem helpers)
        w.u8(wasm::SEC_IMPORT);
        uint32_t sz_imp = w.begin_sized();
        w.u32(9);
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
        w.patch_size(sz_imp);

        // 3. FUNCTION SECTION (1 local function: index 8 -> TY_RUN)
        w.u8(wasm::SEC_FUNC);
        uint32_t sz_fn = w.begin_sized();
        w.u32(1);
        w.u32(TY_RUN);
        w.patch_size(sz_fn);

        // 4. EXPORT SECTION ("run" -> func 8)
        w.u8(wasm::SEC_EXPORT);
        uint32_t sz_exp = w.begin_sized();
        w.u32(1);
        emit_s3(w, 'r', 'u', 'n');
        w.u8(0x00);
        w.u32(8);
        w.patch_size(sz_exp);

        // 5. CODE SECTION
        w.u8(wasm::SEC_CODE);
        uint32_t sz_code = w.begin_sized();
        w.u32(1);
        uint32_t sz_body = w.begin_sized();

        // Local declarations (2 groups: i64, i32)
        w.u32(2);
        w.u32(num_i64_locals); w.u8(wasm::VAL_I64);
        w.u32(num_i32_locals); w.u8(wasm::VAL_I32);

        // Prologue: load used registers from $cpu
        for (uint32_t r = 0; r < 31u; r++) {
            if (used_mask & (1u << r)) {
                w.local_get(L_CPU);
                w.mem_op(wasm::OP_I64_LOAD, 3, r * 8u);
                w.local_set(loc_reg[r]);
            }
        }
        if (used_mask & (1u << 31)) {
            w.local_get(L_CPU);
            w.mem_op(wasm::OP_I64_LOAD, 3, OFF_SP);
            w.local_set(loc_reg[31]);
        }
        if (loc_nzcv != 0xffffffffu) {
            w.local_get(L_CPU);
            w.mem_op(wasm::OP_I32_LOAD, 2, OFF_NZCV);
            w.local_set(loc_nzcv);
        }

        // Prologue: load pinned memory region descriptors if any load/store exists
        if (uses_mem) {
            auto load_region = [&](uint32_t base_off, uint32_t ptr_off, uint32_t len_off,
                                   uint32_t l_base, uint32_t l_lim, uint32_t l_ptr) {
                w.local_get(L_MEM); w.mem_op(wasm::OP_I64_LOAD, 3, base_off); w.local_set(l_base);
                w.local_get(L_MEM); w.mem_op(wasm::OP_I32_LOAD, 2, ptr_off);  w.local_set(l_ptr);
                // lim = (len >= 8) ? (len - 7) : 0
                w.local_get(L_MEM); w.mem_op(wasm::OP_I64_LOAD, 3, len_off); w.local_tee(loc_t0);
                w.i64_const(8); w.u8(wasm::OP_I64_GE_U);
                w.u8(wasm::OP_IF); w.u8(wasm::VAL_I64);
                    w.local_get(loc_t0); w.i64_const(7); w.u8(wasm::OP_I64_SUB);
                w.u8(wasm::OP_ELSE);
                    w.i64_const(0);
                w.u8(wasm::OP_END);
                w.local_set(l_lim);
            };
            load_region(OFF_HEAP_BASE, OFF_HEAP_PTR, OFF_HEAP_LEN, loc_heap_base, loc_heap_lim, loc_heap_ptr);
            load_region(OFF_STACK_BASE, OFF_STACK_PTR, OFF_STACK_LEN, loc_stack_base, loc_stack_lim, loc_stack_ptr);
            load_region(OFF_IMG_BASE, OFF_IMG_PTR, OFF_IMG_LEN, loc_img_base, loc_img_lim, loc_img_ptr);
        }

        // Emit CFG body
        if (single_self_loop) {
            // Ultra-fast flat single-block self-loop (zero br_table!)
            w.u8(wasm::OP_LOOP); w.u8(wasm::BLK_VOID);
                emit_block_body(0);
            w.u8(wasm::OP_END);
        } else if (num_blocks == 1) {
            // Straight-line single block
            emit_block_body(0);
        } else {
            // Multi-block structured CFG loop + nested blocks + br_table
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

        // Safety fallback return (unreachable if every path returns)
        w.i32_const(WASMANY_EXIT_STEP_BUDGET);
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
    uint32_t max_insns
) {
    if (!mem || !out_wasm || out_cap < 256u) return 0;
    DBTCompiler c;
    c.mem = mem;
    if (!c.build_cfg(start_pc, max_insns)) return 0;
    c.allocate_locals();
    return c.emit_module(out_wasm, out_cap);
}

} // extern "C"
