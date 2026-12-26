// FP code for guests that read FPSR or set FPCR (cpu->fp_mode is not 0). Included inside
// struct DBTCompiler.
//
// Such regions are separate translations. Only what can raise a new flag, or depends on
// FPCR, goes to Tier-1, and most of that only when its operands or its result say so:
// a finite result above the least normal number means that IXC is the one flag the
// operation can have raised, and the sticky IXC is usually set already.

enum FpCheck : uint8_t {
    FP_NEUTRAL,  // neither reads FPCR nor raises a flag
    FP_TIER1,
    FP_FREE,     // can only raise IXC
    FP_FINITE,   // only IXC if the result is finite
    FP_ORDINARY, // only IXC if the result is finite and above the least normal number
    FP_OPERANDS, // nothing if no operand is a NaN
    FP_TO_INT,   // only IXC if the operand is well inside the range
};
struct FpClass {
    FpCheck check;
    bool d = false;       // width of what is checked
    uint32_t lanes = 1;   // 1, 2 (low half) or 4 (whole register)
    bool inexact = true;  // may raise IXC
};

static bool fp_is_neutral(uint32_t ins) {
    const uint32_t size = (ins >> 22) & 3u;
    const bool u = (ins >> 29) & 1u;
    if ((ins >> 24) == 0xceu) return true;                                // EOR3, BCAX, XAR, RAX1
    if ((ins & 0x7f200000u) == 0x1e200000u) {
        if ((ins & 0xfffffc00u) == 0x1e7e0000u) return false;             // FJCVTZS sets NZCV and FPSR
        const uint32_t low = ins & 0xfc00u;
        if (low == 0u) return ((ins >> 17) & 3u) == 3u;                   // FMOV to and from general registers
        if (ins >> 31) return false;
        if ((low & 0x7c00u) == 0x4000u) return ((ins >> 15) & 63u) <= 2u; // FMOV, FABS, FNEG
        return (ins & 0x1fe0u) == 0x1000u || (low & 0xc00u) == 0xc00u;    // FMOV immediate, FCSEL
    }
    if ((ins & 0xffe0fc00u) == 0x5e000400u) return true;                  // DUP (scalar)
    if ((ins & 0xdfe0fc00u) == 0x5ee08400u) return true;                  // ADD, SUB (scalar)
    if ((ins & 0xdf800400u) == 0x5f000400u) {                             // scalar shifts by immediate
        const uint32_t op = (ins >> 11) & 0x1fu;
        return op <= 0x0au;
    }
    if (ins & 0x90000000u) return false;
    if ((ins & 0xbfe08400u) == 0x2e000000u || (ins & 0xbf208c00u) == 0x0e000000u ||
        (ins & 0xbf208c00u) == 0x0e000800u || (ins & 0x9fe08400u) == 0x0e000400u) return true; // EXT, TBL, ZIP.., DUP..
    if ((ins & 0x9f200400u) == 0x0e200400u) {
        const uint32_t op = (ins >> 11) & 0x1fu;                          // all but SQADD, SQSUB, SQSHL, SQRSHL, SQDMULH, FP
        return op < 0x18u && op != 0x01u && op != 0x05u && op != 0x09u && op != 0x0bu && op != 0x16u;
    }
    if ((ins & 0x9f3e0c00u) == 0x0e200800u) {
        const uint32_t op = (ins >> 12) & 0x1fu;
        return (op < 0x0cu && op != 0x03u && op != 0x07u) || (op == 0x12u && !u) || (op == 0x13u && u) || (op == 0x0fu && size >= 2u);
    }
    if ((ins & 0x9f3e0c00u) == 0x0e300800u) {
        const uint32_t op = (ins >> 12) & 0x1fu;
        return op == 0x03u || op == 0x0au || op == 0x1au || op == 0x1bu;
    }
    if ((ins & 0x9f200c00u) == 0x0e200000u) {
        const uint32_t op = (ins >> 12) & 0xfu;
        return op != 9u && op != 11u && op != 13u;                        // SQDMLAL, SQDMLSL, SQDMULL
    }
    if ((ins & 0x9f800400u) == 0x0f000400u) {
        const uint32_t op = (ins >> 11) & 0x1fu;
        return ((ins >> 19) & 0xfu) == 0u || op <= 0x0au || op == 0x14u || (op == 0x10u && !u);
    }
    if ((ins & 0x9f000400u) == 0x0f000000u) {                             // MUL, MLA, MLS, SMULL, SMLAL, SMLSL by element
        const uint32_t op = (ins >> 12) & 0xfu;
        return op == 8u ? !u : (op == 0u || op == 4u) ? u : op == 2u || op == 6u || op == 10u;
    }
    return false;
}

static FpClass fp_classify(uint32_t ins) {
    if (fp_is_neutral(ins)) return {FP_NEUTRAL};
    const bool d = (ins >> 22) & 1u, u = (ins >> 29) & 1u, q = (ins >> 30) & 1u, hi = (ins >> 23) & 1u;
    const FpClass tier1 = {FP_TIER1};
    if ((ins & 0x7f800000u) == 0x1f000000u) return {FP_ORDINARY, d};      // FMADD and relatives
    if ((ins & 0x7fa00000u) == 0x1e200000u) {
        if ((ins & 0xfc00u) == 0u) {
            const uint32_t op = (ins >> 16) & 7u;
            return op < 2u ? FpClass{FP_TO_INT, d} : op < 4u ? FpClass{FP_FREE, d} : tier1;
        }
        if ((ins & 0x7c00u) == 0x4000u) {
            const uint32_t op = (ins >> 15) & 63u;
            if (op == 3u) return {FP_FINITE, d};                          // FSQRT
            if (op == 4u) return {FP_ORDINARY, false};                    // FCVT s, d
            if (op == 5u) return {FP_FINITE, true, 1, false};
            return op >= 8u && op < 16u ? FpClass{FP_FINITE, d, 1, op == 14u} : tier1; // FRINT*
        }
        if ((ins & 0xfc07u) == 0x2000u || (ins & 0xc00u) == 0x400u) return {FP_OPERANDS, d, 1, false}; // FCMP, FCCMP
        if ((ins & 0xc00u) != 0x800u) return tier1;
        const uint32_t op = (ins >> 12) & 15u;
        if (op == 2u || op == 3u) return {FP_FINITE, d};
        return op < 2u || op == 8u ? FpClass{FP_ORDINARY, d} : FpClass{FP_OPERANDS, d, 1, false}; // FMUL.. : FMAX..
    }
    if ((ins & 0x5fbffc00u) == 0x5ea1b800u) return {FP_TO_INT, d};        // FCVTZS, FCVTZU
    if ((ins & 0xdfbffc00u) == 0x5e21d800u) return {FP_FREE, d};          // SCVTF, UCVTF
    if (ins & 0x90000000u) return tier1;
    const uint32_t lanes = q ? 4u : 2u;
    if ((ins & 0x9f20c400u) == 0x0e20c400u) {                             // three same
        switch ((ins >> 11) & 7u) {
            case 0: case 6: return u ? tier1 : FpClass{FP_OPERANDS, d, lanes, false}; // FMAX, FMIN, FMAXNM, FMINNM
            case 1: return u ? tier1 : FpClass{FP_ORDINARY, d, lanes};    // FMLA, FMLS
            case 2: return {FP_FINITE, d, lanes};                         // FADD, FSUB, FADDP, FABD
            case 3: return u ? FpClass{FP_ORDINARY, d, lanes} : tier1;    // FMUL
            case 4: return {FP_OPERANDS, d, lanes, false};                // FCMEQ, FCMGE, FCMGT
            case 5: return u ? FpClass{FP_OPERANDS, d, lanes, false} : tier1; // FACGE, FACGT
            default: return u ? FpClass{FP_ORDINARY, d, lanes} : tier1;   // FDIV
        }
    }
    if ((ins & 0x9f000400u) == 0x0f000000u && hi) {                       // by element
        const uint32_t op = (ins >> 12) & 15u;
        return !u && (op == 1u || op == 5u || op == 9u) ? FpClass{FP_ORDINARY, d, lanes} : tier1;
    }
    if ((ins & 0x9f3e0c00u) == 0x0e200800u) {
        switch ((ins >> 12) & 31u) {
            case 0x16: return u || q ? tier1 : FpClass{FP_ORDINARY, false, 2}; // FCVTN
            case 0x17: return u ? tier1 : FpClass{FP_FINITE, true, 4, false};  // FCVTL
            case 0x18: return {FP_FINITE, d, lanes, false};               // FRINTN, FRINTP, FRINTA
            case 0x19: return {FP_FINITE, d, lanes, u && !hi};            // FRINTM, FRINTZ, FRINTX, FRINTI
            case 0x1b: return hi && !u ? FpClass{FP_TO_INT, d, lanes} : tier1; // FCVTZS
            case 0x1d: return hi ? tier1 : FpClass{FP_FREE, d, lanes};    // SCVTF, UCVTF
            case 0x1f: return hi && u ? FpClass{FP_FINITE, d, lanes} : tier1; // FSQRT
        }
    }
    return tier1;
}

// Pushes whether some checked lane of `local` is not finite, or for ORDINARY also zero,
// subnormal, or the least normal number (which may have been rounded up from below).
void emit_not_ordinary(uint32_t local, const FpClass& c) {
    const bool ordinary = c.check == FP_ORDINARY;
    w.local_get(local);
    if (c.lanes == 1u) { // on the bits without the sign
        if (c.d) {
            const uint64_t least = ordinary ? 0x0020000000000001ULL : 0u;
            w.simd_lane(wasm::V_I64X2_EXTRACT, 0); w.i64_const(1); w.u8(wasm::OP_I64_SHL);
            if (least) { w.i64_const(static_cast<int64_t>(least)); w.u8(wasm::OP_I64_SUB); }
            w.i64_const(static_cast<int64_t>(0xffe0000000000000ULL - least)); w.u8(wasm::OP_I64_GE_U);
        } else {
            const uint32_t least = ordinary ? 0x01000001u : 0u;
            w.simd_lane(0x1b, 0); w.i32_const(1); w.u8(0x74);
            if (least) { w.i32_const(static_cast<int32_t>(least)); w.u8(0x6b); }
            w.i32_const(static_cast<int32_t>(0xff000000u - least)); w.u8(0x4f);
        }
        return;
    }
    auto splat = [&](uint64_t d, uint64_t s) { const uint64_t v = c.d ? d : (s << 32) | s; w.v128_const(v, v); };
    if (c.lanes == 2u) { w.local_get(local); shuffle(3, [](uint32_t) { return 0u; }); }
    w.simd(c.d ? 0xec : 0xe0); w.local_tee(loc_vt); // abs
    splat(0x7ff0000000000000ULL, 0x7f800000u); w.simd(c.d ? 0x49 : 0x43); // lt
    if (ordinary) {
        w.local_get(loc_vt); splat(0x0010000000000000ULL, 0x00800000u); w.simd(c.d ? 0x4a : 0x44); // gt
        w.simd(wasm::V_AND);
    }
    w.simd(c.d ? 0xc3 : 0xa3); w.u8(wasm::OP_I32_EQZ); // all_true
}

// Pushes whether rounding rn to an integer could leave the range. Half of it is plenty.
void emit_out_of_range(uint32_t ins, const FpClass& c) {
    const uint32_t rn = (ins >> 5) & 31u;
    const bool general = (ins & 0x7f200000u) == 0x1e200000u;
    const bool uns = general ? (ins >> 16) & 1u : (ins >> 29) & 1u, wide = general ? (ins >> 31) != 0u : c.d;
    const uint32_t bits = wide ? 62u : 30u;
    const uint64_t dbl = uint64_t{1023u + bits} << 52, sgl = uint64_t{127u + bits} << 23;
    if (c.lanes > 1u) {
        const uint64_t v = c.d ? dbl : (sgl << 32) | sgl;
        w.local_get(loc_v[rn]);
        if (c.lanes == 2u) { w.local_get(loc_v[rn]); shuffle(3, [](uint32_t) { return 0u; }); }
        w.simd(c.d ? 0xec : 0xe0); w.v128_const(v, v); w.simd(c.d ? 0x49 : 0x43);
        w.simd(c.d ? 0xc3 : 0xa3); w.u8(wasm::OP_I32_EQZ);
        return;
    }
    // The bits as an unsigned number: a set sign is larger than any limit.
    w.local_get(loc_v[rn]);
    if (c.d) {
        w.simd_lane(wasm::V_I64X2_EXTRACT, 0);
        if (!uns) { w.i64_const(0x7fffffffffffffffLL); w.u8(wasm::OP_I64_AND); }
        w.i64_const(static_cast<int64_t>(dbl)); w.u8(wasm::OP_I64_GE_U);
    } else {
        w.simd_lane(0x1b, 0);
        if (!uns) { w.i32_const(0x7fffffff); w.u8(wasm::OP_I32_AND); }
        w.i32_const(static_cast<int32_t>(sgl)); w.u8(0x4f);
    }
}

void emit_fpsimd_precise(uint32_t bi, uint32_t index, uint32_t ins, uint64_t pc) {
    const FpClass c = fp_classify(ins);
    if (c.check == FP_NEUTRAL) { emit_fpsimd(ins); return; }
    if (c.check == FP_TIER1) { emit_via_tier1(bi, index, ins, pc); return; }
    const uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u;
    w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID);
        w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID); // to Tier-1; fused_single branches here too
            // Rounding to nearest, no flushing, and IXC already set if it could be raised.
            w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, OFF_FPCR);
            w.i32_const(0x01c00000); w.u8(wasm::OP_I32_AND);
            if (c.inexact) {
                w.local_get(L_CPU); w.mem_op(wasm::OP_I32_LOAD, 2, OFF_FPSR);
                w.i32_const(0x10); w.u8(wasm::OP_I32_AND); w.i32_const(0x10); w.u8(wasm::OP_I32_XOR);
                w.u8(wasm::OP_I32_OR);
            }
            w.br_if(0);
            if (c.check == FP_OPERANDS) {
                any_nan(loc_v[rn], c.d);
                const bool scalar_compare = (ins & 0x5f20fc07u) == 0x1e202000u;
                if (!(scalar_compare && (ins & 8u))) { any_nan(loc_v[rm], c.d); w.u8(wasm::OP_I32_OR); }
                w.br_if(0);
            } else if (c.check == FP_TO_INT) {
                emit_out_of_range(ins, c);
                w.br_if(0);
            }
            checking = c.check == FP_FINITE || c.check == FP_ORDINARY;
            emit_fpsimd(ins);
            if (checking) {
                checking = false;
                emit_not_ordinary(loc_vchk, c);
                w.br_if(0);
                w.local_get(loc_vchk); w.local_set(loc_v[rd]);
            }
            w.br(1);
        w.u8(wasm::OP_END);
        emit_via_tier1(bi, index, ins, pc, 1);
    w.u8(wasm::OP_END);
}
