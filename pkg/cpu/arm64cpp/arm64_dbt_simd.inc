// FP and Advanced SIMD translation. Included inside struct DBTCompiler.
//
// emit_fpsimd() is the only decoder for this instruction class: analysis runs it
// with `dry` set, which discards the code and records the registers it names.
// Returning false sends the instruction to Tier-1 through wasmany_exec_one.

// ---- V register access (V0..V31 live in v128 locals) ----
void getQ(uint32_t r) {
    if (dry) { dry_vr |= 1u << r; return; }
    w.local_get(loc_v[r]);
}
void setQ(uint32_t r) {
    if (dry) { dry_vw |= 1u << r; return; }
    w.local_set(checking ? loc_vchk : loc_v[r]);
}
void getLo(uint32_t r) { getQ(r); w.simd_lane(wasm::V_I64X2_EXTRACT, 0); }
void getHi(uint32_t r) { getQ(r); w.simd_lane(wasm::V_I64X2_EXTRACT, 1); }
void getFD(uint32_t r) { getQ(r); w.simd_lane(wasm::V_F64X2_EXTRACT, 0); }
void getFS(uint32_t r) { getQ(r); w.simd_lane(wasm::V_F32X4_EXTRACT, 0); }
void getF(uint32_t r, bool d) { if (d) getFD(r); else getFS(r); }

// A scalar write clears the rest of the register: begin_scalar(), push the value, set*().
void begin_scalar() { w.v128_const(0, 0); }
void setLo(uint32_t r) { w.simd_lane(wasm::V_I64X2_REPLACE, 0); setQ(r); }
void setF(uint32_t r, bool d) { w.simd_lane(d ? wasm::V_F64X2_REPLACE : wasm::V_F32X4_REPLACE, 0); setQ(r); }

// Vector write: 64-bit forms clear the high half.
void finishQ(uint32_t r, bool q) {
    if (!q) { w.v128_const(~0ULL, 0); w.simd(wasm::V_AND); }
    setQ(r);
}

void getNZCV() { if (dry) dry_nr = true; else w.local_get(loc_nzcv); }
void setNZCV() { if (dry) dry_nw = true; else w.local_set(loc_nzcv); }

// Shuffle selecting element f(i) of concat(a, b) for each result element.
template <typename F>
void shuffle(uint32_t size, F f) {
    w.simd(wasm::V_SHUFFLE);
    uint32_t n = 16u >> size;
    for (uint32_t i = 0; i < n; i++) {
        uint32_t src = f(i) << size;
        for (uint32_t b = 0; b < (1u << size); b++) w.u8(static_cast<uint8_t>((src + b) & 31u));
    }
}

// Splat element idx of register r.
void dup_elem(uint32_t r, uint32_t size, uint32_t idx) {
    getQ(r); getQ(r);
    shuffle(size, [&](uint32_t) { return idx; });
}

// Lanewise opcodes repeat every 0x20 per element size.
static uint32_t by_size(uint32_t op8, uint32_t size) { return op8 + 0x20u * size; }
// Integer compares repeat every 10; k: 0 eq, 1 ne, 2 lt_s, 3 lt_u, 4 gt_s, 5 gt_u, 6 le_s, 7 le_u, 8 ge_s, 9 ge_u.
static uint32_t icmp(uint32_t size, uint32_t k) { return 0x23u + 10u * size + k; }

void v_not() { w.simd(wasm::V_NOT); }
void v_shift(uint32_t op8, uint32_t size, uint32_t n) { w.i32_const(static_cast<int32_t>(n)); w.simd(by_size(op8, size)); }

// Compare two pushed operands; k as in icmp(). The unsigned 64-bit forms do not exist in Wasm.
template <typename A, typename B>
bool compare(uint32_t size, uint32_t k, A a, B b) {
    if (size < 3u) { a(); b(); w.simd(icmp(size, k)); return true; }
    bool uns = k >= 2u && (k & 1u);
    auto flip = [&]() { if (uns) { w.v128_const(1ULL << 63, 1ULL << 63); w.simd(wasm::V_XOR); } };
    a(); flip(); b(); flip();
    w.simd(k < 2u ? 0xd6u + k : 0xd8u + (k - 2u) / 2u);
    return true;
}

template <typename A, typename B>
bool mul_lanes(uint32_t size, A a, B b) {
    if (size == 0u) { // no i8x16.mul: multiply even and odd bytes as 16-bit lanes
        a(); b(); w.simd(0x95); w.v128_const(0x00ff00ff00ff00ffULL, 0x00ff00ff00ff00ffULL); w.simd(wasm::V_AND);
        a(); v_shift(0x6d, 1, 8); b(); v_shift(0x6d, 1, 8); w.simd(0x95); v_shift(0x6b, 1, 8);
        w.simd(wasm::V_OR);
        return true;
    }
    if (size == 3u) return false;
    a(); b(); w.simd(by_size(0x75, size)); // 0x95, 0xb5
    return true;
}

// Fused multiply-add on singles, computed in double. The product is exact, so demoting
// the rounded sum r is wrong only if r lies on a tie between two singles, or is
// subnormal as a single; then r is first moved to the odd neighbour of the exact sum.
// See fp_fused in Tier-1. emit_fp_run looks for those two cases and NaNs at the end of
// a run, in what this gathers in loc_acc; with rare_fp_inline there is code for them here.
// getC, getA and getB push the widened operands of half h.
template <typename C, typename A, typename B>
void fused_single(uint32_t halves, C getC, A getA, B getB) {
    const uint32_t* r = &loc_vf[0];
    const uint32_t p = loc_vf[2], t = loc_vf[3];
    auto demote = [&]() {
        w.local_get(r[0]); w.simd(0x5e);
        if (halves == 2u) { w.local_get(r[1]); w.simd(0x5e); shuffle(3, [](uint32_t i) { return i * 2u; }); }
    };
    for (uint32_t h = 0; h < halves; h++) {
        getA(h); getB(h); w.simd(0xf2); getC(h); w.simd(0xf0);
        if (!dry) w.local_set(r[h]);
    }
    if (dry) return;
    if (!rare_fp_inline) {
        auto gather = [&](uint32_t acc, uint32_t op) {
            if (acc_valid) { w.local_get(loc_acc[acc]); w.simd(op); }
            w.local_set(loc_acc[acc]);
        };
        // 2|x| - 1 wraps for zero and is below 2^24 up to the least normal number.
        demote(); w.local_tee(t); w.local_get(t); w.simd(0xae); w.v128_const(~0ULL, ~0ULL); w.simd(0xae);
        gather(0, 0xb7); // min_u
        w.local_get(t); gather(1, 0xe4); // f32x4.add keeps a NaN
        // The bits demoting drops, moved to the top: a tie is the least integer.
        w.local_get(r[0]); w.local_get(r[halves - 1u]); shuffle(2, [](uint32_t i) { return i * 2u; });
        w.i32_const(3); w.simd(0xab);
        gather(2, 0xb6); // min_s
        acc_valid = true;
        w.local_get(t);
        return;
    }
    // Good: zero, or above the least normal number (false for NaN), and not on a tie.
    // V8 can build these constants in one instruction.
    auto splat = [&](uint32_t v) { uint64_t d = (uint64_t{v} << 32) | v; w.v128_const(d, d); };
    demote(); w.local_tee(t); w.simd(0xe0); splat(0x00800000u); w.simd(0x44);
    w.local_get(t); w.v128_const(0, 0); w.simd(0x41); w.simd(wasm::V_OR);
    w.local_get(r[0]); w.local_get(r[halves - 1u]); shuffle(2, [](uint32_t i) { return i * 2u; });
    w.i32_const(3); w.simd(0xab); splat(0x80000000u); w.simd(icmp(2, 0));
    w.simd(wasm::V_ANDNOT);
    w.simd(0xa3); w.u8(wasm::OP_I32_EQZ);
    w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
        for (uint32_t h = 0; h < halves; h++) { any_nan(r[h], true); w.br_if(1); } // to nan_exit
        for (uint32_t h = 0; h < halves; h++) {
            getA(h); getB(h); w.simd(0xf2); w.local_set(p);
            w.local_get(r[h]); w.local_get(p); w.simd(0xf1); w.local_set(t);
            w.local_get(p); w.local_get(r[h]); w.local_get(t); w.simd(0xf1); w.simd(0xf1);
            getC(h); w.local_get(t); w.simd(0xf1);
            w.simd(0xf0); w.local_set(t);                                   // rounding error of r
            w.local_get(r[h]);
            w.local_get(t); w.local_get(r[h]); w.simd(wasm::V_XOR); w.i32_const(63); w.simd(0xcc);
            w.v128_const(1, 1); w.simd(wasm::V_OR);                         // +1 away from zero, -1 towards it
            w.local_get(t); w.simd(0xec); w.v128_const(0, 0); w.simd(0x4a); // if inexact
            w.simd(wasm::V_AND);
            w.local_get(r[h]); w.v128_const(1, 1); w.simd(wasm::V_AND); w.v128_const(1, 1); w.simd(0xd1);
            w.simd(wasm::V_AND);                                            // and even
            w.simd(0xce);
            w.local_set(r[h]);
        }
    w.u8(wasm::OP_END);
    demote();
}

// Lanewise fused multiply-add of pushed closures: d + n * m, or d - n * m.
template <typename N, typename M>
void fmla(bool d64, bool q, bool neg, uint32_t rd, N getN, M getM) {
    if (d64) {
        for (uint32_t p = 0; p < 2u; p++) {
            getN(); w.simd_lane(wasm::V_F64X2_EXTRACT, p); if (neg) w.u8(wasm::OP_F64_NEG);
            getM(); w.simd_lane(wasm::V_F64X2_EXTRACT, p);
            getQ(rd); w.simd_lane(wasm::V_F64X2_EXTRACT, p);
            w.call(FN_FMA64);
            if (p == 0u) w.simd(0x14); // f64x2.splat
        }
        // stack: splat(r0), r1
        w.simd_lane(wasm::V_F64X2_REPLACE, 1);
        return;
    }
    auto widen = [&](auto get, uint32_t h) {
        get();
        if (h) { w.v128_const(0, 0); shuffle(3, [](uint32_t) { return 1u; }); }
        w.simd(0x5f);
    };
    fused_single(q ? 2 : 1,
                 [&](uint32_t h) { widen([&]() { getQ(rd); }, h); },
                 [&](uint32_t h) { widen(getN, h); if (neg) w.simd(0xed); },
                 [&](uint32_t h) { widen(getM, h); });
}

// FMAX/FMIN (nm = false) or the maxNum forms, which prefer a number over a quiet NaN.
template <typename A, typename B>
void fminmax(bool d64, bool is_min, bool nm, A a, B b) {
    uint32_t op = (d64 ? 0xf4u : 0xe8u) + (is_min ? 0u : 1u);
    if (!nm) { a(); b(); w.simd(op); return; }
    uint32_t eq = d64 ? 0x47u : 0x41u;
    a(); b(); a(); a(); w.simd(eq); w.simd(wasm::V_BITSELECT);
    b(); a(); b(); b(); w.simd(eq); w.simd(wasm::V_BITSELECT);
    w.simd(op);
}

// Wasm leaves the bits of a NaN result open, so these instructions test for one and
// hand the rare hit to Tier-1. Multiply-add and FMAXNM never map to a single host
// instruction; the rest only need the test where the host's own NaN rules differ.
bool wants_nan_check(uint32_t ins) const {
    if ((ins & 0x7f000000u) == 0x1f000000u || is_minmaxnm(ins)) return true;
    if ((ins & 0x9f20fc00u) == 0x0e20cc00u) return true;                             // FMLA, FMLS
    const uint32_t op = (ins >> 12) & 15u;
    const bool elem = (ins & 0x9f000400u) == 0x0f000000u && ((ins >> 22) & 3u) >= 2u;
    if (elem && (op == 1u || op == 5u)) return !((ins >> 29) & 1u);
    if (host_is_arm) return false;
    if (elem && op == 9u) return true;
    if ((ins & 0xff200000u) == 0x1e200000u) return (ins & 0xc00u) == 0x800u || ((ins & 0x7c00u) == 0x4000u && ((ins >> 15) & 63u) >= 3u);
    if ((ins & 0x9f20c400u) == 0x0e20c400u) { uint32_t o = (ins >> 11) & 7u; return o != 4u && o != 5u; } // three same
    if ((ins & 0x9f3e0c00u) == 0x0e200800u) { // sqrt, rounding, float conversion (exclude FCVTZS/U, SCVTF/UCVTF)
        uint32_t o = (ins >> 12) & 31u;
        return o >= 0x16u && o != 0x1bu && o != 0x1du;
    }
    return false;
}
static bool is_fp_data(uint32_t ins) { return (ins & 0x0e000000u) == 0x0e000000u; }
// FMADD and relatives, FMLA and FMLS on single precision
static bool is_fused_single(uint32_t ins) {
    if ((ins & 0x7f000000u) == 0x1f000000u) return ((ins >> 22) & 3u) == 0u;
    if ((ins & 0x9f60fc00u) == 0x0e20cc00u) return true;
    return (ins & 0x9fc0b400u) == 0x0f801000u; // by element; bit 14 is FMLS
}
static bool is_minmaxnm(uint32_t ins) {
    return (ins & 0xff20ec00u) == 0x1e206800u || (ins & 0x9f20fc00u) == 0x0e20c400u || (ins & 0x8f3efc00u) == 0x0e30c800u;
}
void any_nan(uint32_t local, bool d) {
    w.local_get(local); w.local_get(local); w.simd(d ? 0x48u : 0x42u); // ne
    w.simd(0x53);                                                      // v128.any_true
}
// Stop in front of an instruction; the dispatcher continues in Tier-1. That keeps calls
// and register reloads out of loops.
void leave_to_tier1(uint32_t bi, uint32_t index, uint64_t pc) {
    w.local_get(loc_steps); w.i64_const(static_cast<int64_t>(blocks[bi].count - index)); w.u8(wasm::OP_I64_SUB);
    w.local_set(loc_steps);
    w.i64_const(static_cast<int64_t>(pc)); w.i32_const(WASMANY_EXIT_COMPILED_PC);
    w.br(exit_depth(1));
}
void emit_rare_fp(uint32_t bi, uint32_t index, uint32_t ins, uint64_t pc) {
    if (rare_fp_inline) emit_via_tier1(bi, index, ins, pc, 1);
    else leave_to_tier1(bi, index, pc);
}

// A run of instructions that only write V registers, starting with a fused multiply-add
// on singles, shares one test at its end. If that fails, the overwritten registers get
// their old values back and Tier-1 repeats the run. Returns the length, 0 if none starts here.
uint32_t emit_fp_run(uint32_t bi, uint32_t index) {
    const BasicBlock& bb = blocks[bi];
    const uint32_t* code = &insns[bb.insns_off];
    if (rare_fp_inline || !is_fp_data(code[index]) || !is_fused_single(code[index])) return 0;
    uint32_t n = 0, end = index, written = 0;
    for (uint32_t i = index; i < bb.count && i - index < 32u; i++) {
        if (!is_fp_data(code[i]) || is_via_tier1[bb.insns_off + i]) break;
        const bool fused = is_fused_single(code[i]);
        if (!fused && wants_nan_check(code[i])) break;
        const InsInfo in = analyze(code[i], bb.start_pc + uint64_t{i} * 4u);
        if (in.write_mask || in.writes_nzcv) break;
        written |= in.v_write;
        if (static_cast<uint32_t>(__builtin_popcount(written)) > MAX_FP_SAVE) break;
        if (fused) end = i + 1u;
    }
    if (end == index) return 0;
    uint32_t saved[MAX_FP_SAVE];
    written = 0;
    acc_valid = false;
    w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID);
        w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID);
            for (uint32_t i = index; i < end; i++) {
                uint32_t fresh = analyze(code[i], bb.start_pc + uint64_t{i} * 4u).v_write & ~written;
                written |= fresh;
                for (; fresh; fresh &= fresh - 1u) {
                    saved[n] = static_cast<uint32_t>(__builtin_ctz(fresh));
                    w.local_get(loc_v[saved[n]]); w.local_set(loc_save[n]);
                    n++;
                }
                emit_fpsimd(code[i]);
            }
            w.local_get(loc_acc[0]); w.v128_const(0x00ffffff00ffffffULL, 0x00ffffff00ffffffULL); w.simd(icmp(2, 5));
            w.local_get(loc_acc[1]); w.local_get(loc_acc[1]); w.simd(0x41); w.simd(wasm::V_AND);
            w.local_get(loc_acc[2]); w.v128_const(0x8000000080000000ULL, 0x8000000080000000ULL); w.simd(icmp(2, 1)); w.simd(wasm::V_AND);
            w.simd(0xa3); w.br_if(1);
        w.u8(wasm::OP_END);
        while (n--) { w.local_get(loc_save[n]); w.local_set(loc_v[saved[n]]); }
        leave_to_tier1(bi, index, bb.start_pc + uint64_t{index} * 4u);
    w.u8(wasm::OP_END);
    return end - index;
}
void emit_fpsimd_checked(uint32_t bi, uint32_t index, uint32_t ins, uint64_t pc) {
    const uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u;
    const bool d = (ins >> 22) & 1u;
    if (is_fused_single(ins)) { // only with rare_fp_inline; fused_single tests for NaN itself
        w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID);
            w.u8(wasm::OP_BLOCK); w.u8(wasm::BLK_VOID); // nan_exit
                emit_fpsimd(ins);
                w.br(1);
            w.u8(wasm::OP_END);
            emit_rare_fp(bi, index, ins, pc);
        w.u8(wasm::OP_END);
        return;
    }
    checking = true;
    emit_fpsimd(ins);
    checking = false;
    if (is_minmaxnm(ins)) { // the wrong answer to a signalling NaN may be a number
        any_nan(loc_v[rn], d);
        if ((ins & 0x8f3efc00u) != 0x0e30c800u) { any_nan(loc_v[rm], d); w.u8(wasm::OP_I32_OR); }
    } else {
        bool d_out = d;
        if ((ins & 0xff207c00u) == 0x1e204000u) { // scalar FCVT s,d / d,s
            uint32_t opc = (ins >> 15) & 0x3fu;
            if (opc == 4u) d_out = false;
            else if (opc == 5u) d_out = true;
        } else if ((ins & 0x9f3e0c00u) == 0x0e200800u) { // vector FCVTN(2) / FCVTL(2)
            uint32_t op2 = (ins >> 12) & 31u;
            if (op2 == 0x16u) d_out = false;
            else if (op2 == 0x17u) d_out = true;
        }
        any_nan(loc_vchk, d_out);
    }
    w.u8(wasm::OP_IF); w.u8(wasm::BLK_VOID);
        emit_rare_fp(bi, index, ins, pc);
    w.u8(wasm::OP_ELSE);
        w.local_get(loc_vchk); w.local_set(loc_v[rd]);
    w.u8(wasm::OP_END);
}

bool emit_fpsimd(uint32_t ins) {
    uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u;
    if ((ins & 0x5f200000u) == 0x1e200000u) return emit_fp_scalar(ins);
    if ((ins & 0x7f000000u) == 0x1f000000u) { // FMADD / FMSUB / FNMADD / FNMSUB
        uint32_t ftype = (ins >> 22) & 3u, ra = (ins >> 10) & 31u;
        bool o1 = (ins >> 21) & 1u, o0 = (ins >> 15) & 1u;
        if (ftype > 1u) return false;
        if (ftype == 1u) {
            begin_scalar();
            getFD(rn); if (o0 != o1) w.u8(wasm::OP_F64_NEG);
            getFD(rm);
            getFD(ra); if (o1) w.u8(wasm::OP_F64_NEG);
            w.call(FN_FMA64);
        } else {
            fused_single(1,
                         [&](uint32_t) { getQ(ra); w.simd(0x5f); if (o1) w.simd(0xed); },
                         [&](uint32_t) { getQ(rn); w.simd(0x5f); if (o0 != o1) w.simd(0xed); },
                         [&](uint32_t) { getQ(rm); w.simd(0x5f); });
            w.v128_const(0xffffffffULL, 0); w.simd(wasm::V_AND);
            setQ(rd);
            return true;
        }
        setF(rd, true);
        return true;
    }
    bool q = (ins >> 30) & 1u;
    bool u = (ins >> 29) & 1u;
    uint32_t size = (ins >> 22) & 3u;

    if ((ins & 0xffe08000u) == 0xce000000u || (ins & 0xffe08000u) == 0xce200000u) { // EOR3 / BCAX
        uint32_t ra = (ins >> 10) & 31u;
        getQ(rn); getQ(rm); getQ(ra);
        w.simd((ins & 0x00200000u) ? wasm::V_ANDNOT : wasm::V_XOR);
        w.simd(wasm::V_XOR);
        setQ(rd);
        return true;
    }
    if ((ins & 0xffe00000u) == 0xce800000u) { // XAR
        uint32_t n = (ins >> 10) & 0x3fu;
        getQ(rn); getQ(rm); w.simd(wasm::V_XOR);
        if (n) {
            w.simd_tee(loc_vt);
            v_shift(0x6d, 3, n);
            w.local_get(loc_vt); v_shift(0x6b, 3, 64u - n);
            w.simd(wasm::V_OR);
        }
        setQ(rd);
        return true;
    }
    if ((ins & 0xffe0fc00u) == 0xce608c00u) { // RAX1
        getQ(rn);
        getQ(rm); v_shift(0x6b, 3, 1); getQ(rm); v_shift(0x6d, 3, 63); w.simd(wasm::V_OR);
        w.simd(wasm::V_XOR);
        setQ(rd);
        return true;
    }

    // ---- Scalar AdvSIMD ----
    if ((ins & 0xdfe0fc00u) == 0x5ee08400u) { // ADD / SUB Dd, Dn, Dm
        getQ(rn); getQ(rm); w.simd(u ? 0xd1 : 0xce); finishQ(rd, false);
        return true;
    }
    if ((ins & 0xffe0fc00u) == 0x5e000400u) { // DUP (scalar element)
        uint32_t imm5 = rm, tz = 0;
        while (tz < 4u && !((imm5 >> tz) & 1u)) tz++;
        if (tz == 4u) return false;
        uint32_t idx = imm5 >> (tz + 1u);
        w.v128_const(0, 0); getQ(rn);
        uint32_t n = 16u >> tz;
        shuffle(tz, [&](uint32_t i) { return i == 0u ? n + idx : 0u; });
        setQ(rd);
        return true;
    }
    if ((ins & 0xdf800400u) == 0x5f000400u) { // scalar shift by immediate, 64-bit forms
        uint32_t immh = (ins >> 19) & 0xfu, op = (ins >> 11) & 0x1fu;
        if (!(immh & 8u)) return false;
        if (!shift_imm(rd, rn, 3, ((ins >> 16) & 0x7fu), u, op)) return false;
        finishQ(rd, false);
        return true;
    }
    if ((ins & 0x5fbffc00u) == 0x5ea1b800u) { // FCVTZS / FCVTZU scalar
        begin_scalar();
        bool d = (ins >> 22) & 1u;
        getF(rn, d);
        w.u8(wasm::OP_FC_PREFIX);
        w.u8(static_cast<uint8_t>(d ? 6u + u : 0u + u));
        if (!d) w.u8(wasm::OP_I64_EXTEND_I32_U);
        setLo(rd);
        return true;
    }
    if ((ins & 0xdfbffc00u) == 0x5e21d800u) { // SCVTF / UCVTF scalar
        bool d = (ins >> 22) & 1u;
        begin_scalar();
        if (d) { getLo(rn); w.u8(u ? wasm::OP_F64_CONVERT_I64_U : wasm::OP_F64_CONVERT_I64_S); }
        else { getLo(rn); w.u8(wasm::OP_I32_WRAP_I64); w.u8(u ? wasm::OP_F32_CONVERT_I32_U : wasm::OP_F32_CONVERT_I32_S); }
        setF(rd, d);
        return true;
    }
    if ((ins >> 28) & 1u) return false; // other scalar forms -> Tier-1
    if (ins >> 31) return false;

    // ---- EXT / TBL / permute / copy ----
    if ((ins & 0xbfe08400u) == 0x2e000000u) { // EXT
        uint32_t pos = (ins >> 11) & 0xfu;
        if (!q && pos > 7u) return false;
        getQ(rn); getQ(rm);
        if (q) shuffle(0, [&](uint32_t i) { return i + pos; });
        else shuffle(0, [&](uint32_t i) { uint32_t s = (i & 7u) + pos; return s < 8u ? s : s + 8u; });
        finishQ(rd, q);
        return true;
    }
    if ((ins & 0xbfe08c00u) == 0x0e000000u) { // TBL (1-4 registers), TBX via Tier-1
        if ((ins >> 12) & 1u) return false;
        uint32_t len = ((ins >> 13) & 3u) + 1u;
        for (uint32_t i = 0; i < len; i++) {
            getQ((rn + i) & 31u); getQ(rm);
            if (i) {
                uint64_t k = 0x1010101010101010ULL * i;
                w.v128_const(k, k); w.simd(0x71);
            }
            w.simd(wasm::V_SWIZZLE);
            if (i) w.simd(wasm::V_OR);
        }
        finishQ(rd, q);
        return true;
    }
    if ((ins & 0xbf208c00u) == 0x0e000800u) { // UZP / TRN / ZIP
        uint32_t op = (ins >> 12) & 7u;
        if (size == 3u && !q) return false;
        uint32_t n = 16u >> size;          // lanes of the 128-bit shuffle
        uint32_t e = q ? n : n / 2u;       // lanes of the operand
        uint32_t part = op >> 2;           // 0 = first form, 1 = second
        uint32_t kind = op & 3u;           // 1 = UZP, 2 = TRN, 3 = ZIP
        if (kind == 0u) return false;
        getQ(rn); getQ(rm);
        shuffle(size, [&](uint32_t i) {
            i %= e;
            if (kind == 1u) { uint32_t s = 2u * i + part; return s < e ? s : n + (s - e); }
            if (kind == 2u) return ((i & 1u) ? n : 0u) + (i & ~1u) + part;
            return ((i & 1u) ? n : 0u) + i / 2u + part * (e / 2u);
        });
        finishQ(rd, q);
        return true;
    }
    if ((ins & 0x9fe08400u) == 0x0e000400u) { // copy group
        uint32_t imm5 = rm, imm4 = (ins >> 11) & 0xfu, tz = 0;
        while (tz < 4u && !((imm5 >> tz) & 1u)) tz++;
        if (tz == 4u) return false;
        uint32_t idx = imm5 >> (tz + 1u), n = 16u >> tz;
        if (u) { // INS (element)
            if (!q) return false;
            uint32_t src = imm4 >> tz;
            getQ(rd); getQ(rn);
            shuffle(tz, [&](uint32_t i) { return i == idx ? n + src : i; });
            setQ(rd);
            return true;
        }
        switch (imm4) {
            case 0: // DUP (element)
                if (tz == 3u && !q) return false;
                dup_elem(rn, tz, idx);
                finishQ(rd, q);
                return true;
            case 1: // DUP (general)
                if (tz == 3u && !q) return false;
                emit_getX(rn);
                if (tz < 3u) w.u8(wasm::OP_I32_WRAP_I64);
                w.simd(0x0f + tz);
                finishQ(rd, q);
                return true;
            case 3: // INS (general)
                if (!q) return false;
                getQ(rd); emit_getX(rn);
                if (tz < 3u) w.u8(wasm::OP_I32_WRAP_I64);
                w.simd_lane(tz == 0u ? 0x17 : tz == 1u ? 0x1a : tz == 2u ? 0x1c : 0x1e, idx);
                setQ(rd);
                return true;
            case 5:   // SMOV
            case 7: { // UMOV
                bool sgn = imm4 == 5u;
                if (sgn ? (tz == 3u || (tz == 2u && !q)) : (q != (tz == 3u))) return false;
                getQ(rn);
                if (tz == 3u) w.simd_lane(wasm::V_I64X2_EXTRACT, idx);
                else {
                    w.simd_lane(tz == 0u ? (sgn ? 0x15 : 0x16) : tz == 1u ? (sgn ? 0x18 : 0x19) : 0x1b, idx);
                    w.u8(sgn && q ? wasm::OP_I64_EXTEND_I32_S : wasm::OP_I64_EXTEND_I32_U);
                }
                emit_setX(rd);
                return true;
            }
        }
        return false;
    }

    if ((ins & 0x9f200400u) == 0x0e200400u) return emit_3same(rd, rn, rm, q, u, size, (ins >> 11) & 0x1fu);
    if ((ins & 0x9f3e0c00u) == 0x0e200800u) return emit_2misc(rd, rn, q, u, size, (ins >> 12) & 0x1fu);
    if ((ins & 0x9f3e0c00u) == 0x0e300800u) return emit_across(rd, rn, q, u, size, (ins >> 12) & 0x1fu);
    if ((ins & 0x9f200c00u) == 0x0e200000u) return emit_3diff(rd, rn, rm, q, u, size, (ins >> 12) & 0xfu);
    if ((ins & 0x9f800400u) == 0x0f000400u) {
        uint32_t immh = (ins >> 19) & 0xfu;
        if (immh == 0u) return emit_modimm(ins);
        uint32_t sz = 31u - clz32(immh), op = (ins >> 11) & 0x1fu, immhb = (ins >> 16) & 0x7fu;
        if (op == 0x14u) { // SSHLL / USHLL
            if (sz == 3u) return false;
            getQ(rn);
            w.simd(by_size(0x87, sz) + (q ? 1u : 0u) + (u ? 2u : 0u));
            uint32_t sh = immhb - (8u << sz);
            if (sh) v_shift(0x6b, sz + 1u, sh);
            setQ(rd);
            return true;
        }
        if (op == 0x10u && !u) { // SHRN / SHRN2
            if (sz == 3u) return false;
            uint32_t sh = (16u << sz) - immhb, n = 16u >> sz;
            if (q) getQ(rd); else w.v128_const(0, 0);
            getQ(rn); v_shift(0x6d, sz + 1u, sh);
            shuffle(sz, [&](uint32_t i) {
                if (q) return i < n / 2u ? i : n + 2u * (i - n / 2u);
                return i < n / 2u ? n + 2u * i : i;
            });
            setQ(rd);
            return true;
        }
        if (sz == 3u && !q) return false;
        if (!shift_imm(rd, rn, sz, immhb, u, op)) return false;
        finishQ(rd, q);
        return true;
    }
    if ((ins & 0x9f000400u) == 0x0f000000u) return emit_indexed(ins, rd, rn, q, u, size);
    return false;
}

// SSHR/USHR, SSRA/USRA, SHL, SRI, SLI. Leaves the full 128-bit result on the stack.
bool shift_imm(uint32_t rd, uint32_t rn, uint32_t sz, uint32_t immhb, bool u, uint32_t op) {
    uint32_t es = 8u << sz;
    uint32_t right = 2u * es - immhb, left = immhb - es;
    auto lanes = [&](uint64_t v) {
        for (uint32_t b = es; b < 64u; b *= 2u) v |= v << b;
        w.v128_const(v, v);
    };
    uint64_t full = es == 64u ? ~0ULL : (1ULL << es) - 1ULL;
    switch (op) {
        case 0x00:
        case 0x02:
            // Wasm takes the count modulo the lane width; ARM allows shifting everything out.
            if (right == es && u) w.v128_const(0, 0);
            else { getQ(rn); v_shift(u ? 0x6d : 0x6c, sz, right == es ? es - 1u : right); }
            if (op == 0x02u) { getQ(rd); w.simd(by_size(0x6e, sz)); }
            return true;
        case 0x08: // SRI
            if (!u) return false;
            if (right == es) { getQ(rd); return true; }
            getQ(rn); v_shift(0x6d, sz, right);
            getQ(rd); lanes(full & ~(full >> right)); w.simd(wasm::V_AND);
            w.simd(wasm::V_OR);
            return true;
        case 0x0a: // SHL / SLI
            getQ(rn); if (left) v_shift(0x6b, sz, left);
            if (u) {
                getQ(rd); lanes((1ULL << left) - 1ULL); w.simd(wasm::V_AND);
                w.simd(wasm::V_OR);
            }
            return true;
    }
    return false;
}

bool emit_3same(uint32_t rd, uint32_t rn, uint32_t rm, bool q, bool u, uint32_t size, uint32_t op) {
    auto n = [&]() { getQ(rn); };
    auto m = [&]() { getQ(rm); };
    auto pairs = [&](uint32_t sz, uint32_t part) { // even (0) or odd (1) elements of n:m
        uint32_t lanes = 16u >> sz, e = q ? lanes : lanes / 2u;
        n(); m();
        shuffle(sz, [&](uint32_t i) { uint32_t s = 2u * (i % e) + part; return s < e ? s : lanes + (s - e); });
    };
    if (op == 0x03u) { // bitwise
        if (!u) {
            if (size == 2u && rn == rm) n();
            else {
                n(); m();
                if (size == 0u) w.simd(wasm::V_AND);
                else if (size == 1u) w.simd(wasm::V_ANDNOT);
                else { if (size == 3u) v_not(); w.simd(wasm::V_OR); }
            }
        } else if (size == 0u) { n(); m(); w.simd(wasm::V_XOR); }
        else if (size == 1u) { n(); m(); getQ(rd); w.simd(wasm::V_BITSELECT); }  // BSL
        else if (size == 2u) { n(); getQ(rd); m(); w.simd(wasm::V_BITSELECT); }  // BIT
        else { getQ(rd); n(); m(); w.simd(wasm::V_BITSELECT); }                  // BIF
        finishQ(rd, q);
        return true;
    }
    if (op < 0x18u) {
        if (size == 3u && !q) return false;
        switch (op) {
            case 0x01: // SQADD / UQADD (the sticky QC flag is not modelled by any tier)
            case 0x05: // SQSUB / UQSUB
                if (size > 1u) return false;
                n(); m(); w.simd(by_size(op == 1u ? 0x6f : 0x72, size) + (u ? 1u : 0u));
                break;
            case 0x02: // URHADD
                if (!u || size > 1u) return false;
                n(); m(); w.simd(by_size(0x7b, size));
                break;
            case 0x06: compare(size, u ? 5 : 4, n, m); break; // CMGT / CMHI
            case 0x07: compare(size, u ? 9 : 8, n, m); break; // CMGE / CMHS
            case 0x0c: // SMAX / UMAX
            case 0x0d: // SMIN / UMIN
                if (size == 3u) return false;
                n(); m(); w.simd(by_size(op == 0x0cu ? 0x78 : 0x76, size) + (u ? 1u : 0u));
                break;
            case 0x0e: // SABD / UABD
            case 0x0f: // SABA / UABA
                if (size == 3u) return false;
                n(); m(); w.simd(by_size(0x78, size) + (u ? 1u : 0u));
                n(); m(); w.simd(by_size(0x76, size) + (u ? 1u : 0u));
                w.simd(by_size(0x71, size));
                if (op == 0x0fu) { getQ(rd); w.simd(by_size(0x6e, size)); }
                break;
            case 0x10: n(); m(); w.simd(by_size(u ? 0x71 : 0x6e, size)); break;
            case 0x11:
                if (u) compare(size, 0, n, m); // CMEQ
                else { // CMTST
                    compare(size, 1, [&]() { n(); m(); w.simd(wasm::V_AND); }, [&]() { w.v128_const(0, 0); });
                }
                break;
            case 0x12: // MLA / MLS
                if (size == 3u) return false;
                getQ(rd); mul_lanes(size, n, m); w.simd(by_size(u ? 0x71 : 0x6e, size));
                break;
            case 0x13:
                if (u || !mul_lanes(size, n, m)) return false;
                break;
            case 0x14: // SMAXP / UMAXP
            case 0x15: // SMINP / UMINP
                if (size == 3u) return false;
                pairs(size, 0); pairs(size, 1); w.simd(by_size(op == 0x14u ? 0x78 : 0x76, size) + (u ? 1u : 0u));
                break;
            case 0x17: // ADDP
                if (u) return false;
                pairs(size, 0); pairs(size, 1); w.simd(by_size(0x6e, size));
                break;
            default: return false;
        }
        finishQ(rd, q);
        return true;
    }
    // Floating point: size<0> selects double, size<1> the second operation.
    bool d = size & 1u, alt = size & 2u;
    if (d && !q) return false;
    uint32_t base = d ? 0xf0u : 0xe4u; // add, sub, mul, div, min, max
    uint32_t cmp = d ? 0x47u : 0x41u;  // eq, ne, lt, gt, le, ge
    if (!u) {
        switch (op) {
            case 0x18: fminmax(d, alt, true, n, m); break;
            case 0x19: fmla(d, q, alt, rd, n, m); break;
            case 0x1a: n(); m(); w.simd(base + (alt ? 1u : 0u)); break;
            case 0x1c: if (alt) return false; n(); m(); w.simd(cmp); break;
            case 0x1e: fminmax(d, alt, false, n, m); break;
            default: return false;
        }
    } else {
        uint32_t abs = d ? 0xecu : 0xe0u;
        switch (op) {
            case 0x18: // FMAXNMP / FMINNMP
            case 0x1e: // FMAXP / FMINP
                if (op == 0x18u) return false;
                pairs(d ? 3 : 2, 0); pairs(d ? 3 : 2, 1); w.simd(base + (alt ? 4u : 5u));
                break;
            case 0x1a:
                if (alt) { n(); m(); w.simd(base + 1u); w.simd(abs); } // FABD
                else { pairs(d ? 3 : 2, 0); pairs(d ? 3 : 2, 1); w.simd(base); } // FADDP
                break;
            case 0x1b: if (alt) return false; n(); m(); w.simd(base + 2u); break;
            case 0x1c: n(); m(); w.simd(cmp + (alt ? 3u : 5u)); break; // FCMGT / FCMGE
            case 0x1d: n(); w.simd(abs); m(); w.simd(abs); w.simd(cmp + (alt ? 3u : 5u)); break; // FACGT / FACGE
            case 0x1f: if (alt) return false; n(); m(); w.simd(base + 3u); break;
            default: return false;
        }
    }
    finishQ(rd, q);
    return true;
}

bool emit_2misc(uint32_t rd, uint32_t rn, bool q, bool u, uint32_t size, uint32_t op) {
    auto n = [&]() { getQ(rn); };
    auto zero = [&]() { w.v128_const(0, 0); };
    uint32_t lanes = 16u >> size;
    switch (op) {
        case 0x00:   // REV64 / REV32
        case 0x01: { // REV16
            uint32_t bytes = op == 1u ? 2u : (u ? 4u : 8u);
            if ((op == 1u && u) || (1u << size) >= bytes) return false;
            uint32_t mask = (bytes >> size) - 1u;
            n(); n(); shuffle(size, [&](uint32_t i) { return i ^ mask; });
            break;
        }
        case 0x02:   // SADDLP / UADDLP
        case 0x06: { // SADALP / UADALP
            if (size > 1u) return false;
            n(); w.simd((size ? 0x7eu : 0x7cu) + (u ? 1u : 0u));
            if (op == 6u) { getQ(rd); w.simd(by_size(0x6e, size + 1u)); }
            break;
        }
        case 0x05:
            if (!u && size == 0u) { n(); w.simd(0x62); } // CNT
            else if (u && size == 0u) { n(); v_not(); }  // NOT
            else return false;
            break;
        case 0x08: // CMGT / CMGE #0
        case 0x09: // CMEQ / CMLE #0
        case 0x0a: // CMLT #0
            if ((size == 3u && !q) || (op == 0x0au && u)) return false;
            compare(size, op == 8u ? (u ? 8 : 4) : op == 9u ? (u ? 6 : 0) : 2, n, zero);
            break;
        case 0x0b:
            if (size == 3u && !q) return false;
            n(); w.simd(by_size(u ? 0x61 : 0x60, size));
            break;
        case 0x12: // XTN / XTN2
            if (u || size == 3u) return false;
            if (q) getQ(rd); else zero();
            n();
            shuffle(size, [&](uint32_t i) {
                if (q) return i < lanes / 2u ? i : lanes + 2u * (i - lanes / 2u);
                return i < lanes / 2u ? lanes + 2u * i : i;
            });
            setQ(rd);
            return true;
        case 0x16: // FCVTN / FCVTN2 (double -> single)
            if (u || size != 1u) return false;
            if (q) getQ(rd); else zero();
            n(); w.simd(0x5e);
            shuffle(3, [&](uint32_t i) { return q ? 2u * i : (i == 0u ? 2u : 0u); });
            setQ(rd);
            return true;
        case 0x17: // FCVTL / FCVTL2 (single -> double)
            if (u || size != 1u) return false;
            n(); if (q) { zero(); shuffle(3, [](uint32_t) { return 1u; }); }
            w.simd(0x5f);
            setQ(rd);
            return true;
        default: {
            if (op < 0x0cu) return false;
            bool d = size & 1u, hi = size & 2u;
            if (d && !q) return false;
            uint32_t cmp = d ? 0x47u : 0x41u;
            if (hi && op == 0x0cu) { n(); zero(); w.simd(cmp + (u ? 5u : 3u)); }      // FCMGT / FCMGE #0
            else if (hi && op == 0x0du) { n(); zero(); w.simd(cmp + (u ? 4u : 0u)); } // FCMEQ / FCMLE #0
            else if (hi && op == 0x0eu && !u) { n(); zero(); w.simd(cmp + 2u); }      // FCMLT #0
            else if (hi && op == 0x0fu) { n(); w.simd((d ? 0xecu : 0xe0u) + (u ? 1u : 0u)); } // FABS / FNEG
            else if (hi && op == 0x1fu && u) { n(); w.simd(d ? 0xef : 0xe3); }        // FSQRT
            else if (!u && op == 0x18u) { n(); w.simd(hi ? (d ? 0x74 : 0x67) : (d ? 0x94 : 0x6a)); } // FRINTP / FRINTN
            else if (!u && op == 0x19u) { n(); w.simd(hi ? (d ? 0x7a : 0x69) : (d ? 0x75 : 0x68)); } // FRINTZ / FRINTM
            else if (hi && op == 0x1bu && !d) { n(); w.simd(u ? 0xf9 : 0xf8); }       // FCVTZS / FCVTZU
            else if (!hi && op == 0x1du && !d) { n(); w.simd(u ? 0xfb : 0xfa); }      // SCVTF / UCVTF
            else if ((hi && op == 0x1bu) || (!hi && op == 0x1du)) { // 64-bit lanes: no vector form
                for (uint32_t p = 0; p < 2u; p++) {
                    if (op == 0x1bu) {
                        n(); w.simd_lane(wasm::V_F64X2_EXTRACT, p);
                        w.u8(wasm::OP_FC_PREFIX); w.u8(static_cast<uint8_t>(6u + u));
                        if (p == 0u) w.simd(0x12); else w.simd_lane(wasm::V_I64X2_REPLACE, 1);
                    } else {
                        n(); w.simd_lane(wasm::V_I64X2_EXTRACT, p);
                        w.u8(u ? wasm::OP_F64_CONVERT_I64_U : wasm::OP_F64_CONVERT_I64_S);
                        if (p == 0u) w.simd(0x14); else w.simd_lane(wasm::V_F64X2_REPLACE, 1);
                    }
                }
            } else return false;
        }
    }
    finishQ(rd, q);
    return true;
}

bool emit_across(uint32_t rd, uint32_t rn, bool q, bool u, uint32_t size, uint32_t op) {
    if (size == 3u || (size == 2u && !q)) return false;
    uint32_t fold;
    if (op == 0x1bu && !u) fold = by_size(0x6e, size);                      // ADDV
    else if (op == 0x0au) fold = by_size(0x78, size) + (u ? 1u : 0u);       // SMAXV / UMAXV
    else if (op == 0x1au) fold = by_size(0x76, size) + (u ? 1u : 0u);       // SMINV / UMINV
    else return false;
    getQ(rn);
    for (uint32_t half = q ? 8u : 4u; half >= (1u << size); half >>= 1) {
        w.simd_tee(loc_vt);
        w.local_get(loc_vt); w.local_get(loc_vt);
        shuffle(0, [&](uint32_t i) { return (i + half) & 15u; });
        w.simd(fold);
    }
    uint64_t keep = (1ULL << (8u << size)) - 1ULL;
    w.v128_const(keep, 0); w.simd(wasm::V_AND);
    setQ(rd);
    return true;
}

// Widening multiply of the low or high halves.
template <typename A, typename B>
void mul_wide(A a, B b, uint32_t size, bool high, bool u, bool square = false) {
    const uint32_t form = (high ? 1u : 0u) + (u ? 2u : 0u);
    if ((high || square) && !host_is_arm) {
        // V8's baseline compiler on x64 miscompiles extmul_high when the result
        // takes the register of an operand, and extmul_low of a value by itself.
        a(); w.simd(by_size(0x87, size) + form);
        b(); w.simd(by_size(0x87, size) + form);
        w.simd(by_size(0x75, size + 1u));
        return;
    }
    a(); b(); w.simd(by_size(0x9c, size) + form);
}

bool emit_3diff(uint32_t rd, uint32_t rn, uint32_t rm, bool q, bool u, uint32_t size, uint32_t op) {
    if (size == 3u) return false;
    uint32_t half = (q ? 1u : 0u) + (u ? 2u : 0u);
    auto wide = [&](uint32_t r) { getQ(r); w.simd(by_size(0x87, size) + half); };
    auto mull = [&]() { mul_wide([&]() { getQ(rn); }, [&]() { getQ(rm); }, size, q, u, rn == rm); };
    uint32_t add = by_size(0x6e, size + 1u), sub = by_size(0x71, size + 1u);
    switch (op) {
        case 0x0: wide(rn); wide(rm); w.simd(add); break;      // ADDL
        case 0x1: getQ(rn); wide(rm); w.simd(add); break;      // ADDW
        case 0x2: wide(rn); wide(rm); w.simd(sub); break;      // SUBL
        case 0x3: getQ(rn); wide(rm); w.simd(sub); break;      // SUBW
        case 0x8: getQ(rd); mull(); w.simd(add); break; // MLAL
        case 0xa: getQ(rd); mull(); w.simd(sub); break; // MLSL
        case 0xc: mull(); break;                        // MULL
        default: return false;
    }
    setQ(rd);
    return true;
}

bool emit_indexed(uint32_t ins, uint32_t rd, uint32_t rn, bool q, bool u, uint32_t size) {
    uint32_t op = (ins >> 12) & 0xfu, h = (ins >> 11) & 1u, l = (ins >> 21) & 1u, m = (ins >> 20) & 1u;
    uint32_t rm = (ins >> 16) & 0x1fu;
    auto n = [&]() { getQ(rn); };
    if (!u && size >= 2u && (op == 1u || op == 5u || op == 9u)) { // FMLA / FMLS / FMUL
        bool d = size == 3u;
        if (d && (!q || l)) return false;
        auto e = [&]() { dup_elem(rm, d ? 3 : 2, d ? h : (h << 1) | l); };
        if (op == 9u) { n(); e(); w.simd(d ? 0xf2 : 0xe6); }
        else fmla(d, q, op == 5u, rd, n, e);
        finishQ(rd, q);
        return true;
    }
    if (size != 1u && size != 2u) return false;
    uint32_t idx = size == 1u ? (h << 2) | (l << 1) | m : (h << 1) | l;
    if (size == 1u) rm &= 15u;
    auto e = [&]() { dup_elem(rm, size, idx); };
    if ((op == 8u && !u) || (u && (op == 0u || op == 4u))) { // MUL / MLA / MLS
        if (op != 8u) getQ(rd);
        mul_lanes(size, n, e);
        if (op != 8u) w.simd(by_size(op == 0u ? 0x6e : 0x71, size));
        finishQ(rd, q);
        return true;
    }
    if (op == 2u || op == 6u || op == 0xau) { // MLAL / MLSL / MULL
        if (op != 0xau) getQ(rd);
        mul_wide(n, e, size, q, u);
        if (op != 0xau) w.simd(by_size(op == 2u ? 0x6e : 0x71, size + 1u));
        setQ(rd);
        return true;
    }
    return false;
}

bool emit_modimm(uint32_t ins) { // MOVI / MVNI / ORR / BIC / FMOV (vector, immediate)
    uint32_t rd = ins & 31u, cmode = (ins >> 12) & 0xfu;
    bool q = (ins >> 30) & 1u, op = (ins >> 29) & 1u;
    if ((ins >> 11) & 1u) return false; // FP16
    uint64_t imm8 = (((ins >> 16) & 7u) << 5) | ((ins >> 5) & 0x1fu);
    uint64_t v;
    bool logical = false;
    if (cmode < 8u) { v = imm8 << (8u * (cmode >> 1)); v |= v << 32; logical = cmode & 1u; }
    else if (cmode < 12u) { v = imm8 << (8u * ((cmode >> 1) & 1u)); v |= v << 16; v |= v << 32; logical = cmode & 1u; }
    else if (cmode < 14u) { v = cmode & 1u ? (imm8 << 16) | 0xffffu : (imm8 << 8) | 0xffu; v |= v << 32; }
    else if (cmode == 14u) {
        if (!op) v = imm8 * 0x0101010101010101ULL;
        else {
            v = 0;
            for (uint32_t i = 0; i < 8u; i++) if ((imm8 >> i) & 1u) v |= 0xffULL << (8u * i);
            op = false;
        }
    } else if (!op) { // FMOV single
        uint64_t s = ((imm8 >> 7) << 31) | (((imm8 >> 6) & 1u) ? 0x3e000000ULL : 0x40000000ULL) | ((imm8 & 0x3fu) << 19);
        v = s | (s << 32);
    } else {          // FMOV double
        if (!q) return false;
        v = decode_fp_imm8_bits(static_cast<uint32_t>(imm8));
        op = false;
    }
    if (logical) {
        if (op) v = ~v;
        getQ(rd); w.v128_const(v, v); w.simd(op ? wasm::V_AND : wasm::V_OR);
        finishQ(rd, q);
        return true;
    }
    if (op) v = ~v;
    w.v128_const(v, q ? v : 0);
    setQ(rd);
    return true;
}

bool emit_fp_scalar(uint32_t ins) {
    uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u;
    bool sf = ins >> 31;
    uint32_t ftype = (ins >> 22) & 3u, rmode = (ins >> 19) & 3u, opcode = (ins >> 16) & 7u;
    if (ins & 0x20000000u) return false;
    if ((ins & 0x0000fc00u) == 0u) { // conversions between FP and general registers
        if (ftype == 2u) {
            if (!sf || rmode != 1u || opcode < 6u) return false;
            if (opcode == 6u) { getHi(rn); emit_setX(rd); }                 // FMOV Xd, Vn.D[1]
            else { getQ(rd); emit_getX(rn); w.simd_lane(wasm::V_I64X2_REPLACE, 1); setQ(rd); }
            return true;
        }
        if (ftype > 1u) return false;
        bool d = ftype == 1u;
        if (opcode < 2u) { // FCVT{N,P,M,Z}{S,U}
            getF(rn, d);
            if (rmode != 3u) w.u8(static_cast<uint8_t>((d ? 0x9bu : 0x8du) + (rmode == 0u ? 3u : rmode - 1u)));
            w.u8(wasm::OP_FC_PREFIX);
            w.u8(static_cast<uint8_t>((sf ? 4u : 0u) + (d ? 2u : 0u) + opcode));
            if (!sf) w.u8(wasm::OP_I64_EXTEND_I32_U);
            emit_setX(rd);
            return true;
        }
        if (rmode != 0u) return false;
        if (opcode < 4u) { // SCVTF / UCVTF
            begin_scalar();
            emit_getX(rn); if (!sf) w.u8(wasm::OP_I32_WRAP_I64);
            w.u8(static_cast<uint8_t>((d ? 0xb7u : 0xb2u) + (sf ? 2u : 0u) + (opcode - 2u)));
            setF(rd, d);
            return true;
        }
        if (sf != d) return false;
        if (opcode == 6u) { getLo(rn); if (!d) emit_mask32(); emit_setX(rd); return true; }
        if (opcode == 7u) { begin_scalar(); emit_getX(rn); if (!d) emit_mask32(); setLo(rd); return true; }
        return false; // FCVTA*
    }
    if (sf || ftype > 1u) return false;
    bool d = ftype == 1u;
    if ((ins & 0x00007c00u) == 0x00004000u) { // one source
        uint32_t opc = (ins >> 15) & 0x3fu;
        if (opc == 0u) { getQ(rn); w.v128_const(d ? ~0ULL : 0xffffffffULL, 0); w.simd(wasm::V_AND); setQ(rd); return true; }
        if (opc == 4u && d) { begin_scalar(); getFD(rn); w.u8(wasm::OP_F32_DEMOTE_F64); setF(rd, false); return true; }
        if (opc == 5u && !d) { begin_scalar(); getFS(rn); w.u8(wasm::OP_F64_PROMOTE_F32); setF(rd, true); return true; }
        uint32_t o;
        if (opc == 1u) o = 0x8b;       // abs
        else if (opc == 2u) o = 0x8c;  // neg
        else if (opc == 3u) o = 0x91;  // sqrt
        else if (opc == 8u || opc == 14u || opc == 15u) o = 0x90; // FRINTN / X / I
        else if (opc == 9u) o = 0x8d;  // FRINTP
        else if (opc == 10u) o = 0x8e; // FRINTM
        else if (opc == 11u) o = 0x8f; // FRINTZ
        else return false;
        begin_scalar(); getF(rn, d); w.u8(static_cast<uint8_t>(o + (d ? 0x0eu : 0u))); setF(rd, d);
        return true;
    }
    auto flags_of = [&](bool zero) {
        auto a = [&]() { getF(rn, d); };
        auto b = [&]() {
            if (!zero) { getF(rm, d); return; }
            if (d) { w.i64_const(0); w.u8(wasm::OP_F64_REINTERPRET_I64); }
            else { w.i32_const(0); w.u8(wasm::OP_F32_REINTERPRET_I32); }
        };
        // eq 0110, lt 1000, gt 0010, unordered 0011
        a(); b(); w.u8(d ? wasm::OP_F64_EQ : wasm::OP_F32_EQ);
        w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32); w.i32_const(0x60000000);
        w.u8(wasm::OP_ELSE);
            w.i32_const(static_cast<int32_t>(0x80000000u));
            w.i32_const(0x20000000); w.i32_const(0x30000000);
            a(); b(); w.u8(d ? wasm::OP_F64_GT : wasm::OP_F32_GT); w.u8(wasm::OP_SELECT);
            a(); b(); w.u8(d ? wasm::OP_F64_LT : wasm::OP_F32_LT); w.u8(wasm::OP_SELECT);
        w.u8(wasm::OP_END);
    };
    if ((ins & 0x0000fc07u) == 0x00002000u) { // FCMP / FCMPE
        flags_of((ins >> 3) & 1u);
        setNZCV();
        return true;
    }
    if ((ins & 0x00001fe0u) == 0x00001000u) { // FMOV immediate
        uint64_t imm8 = (ins >> 13) & 0xffu;
        uint64_t s = ((imm8 >> 7) << 31) | (((imm8 >> 6) & 1u) ? 0x3e000000ULL : 0x40000000ULL) | ((imm8 & 0x3fu) << 19);
        w.v128_const(d ? decode_fp_imm8_bits(static_cast<uint32_t>(imm8)) : s, 0);
        setQ(rd);
        return true;
    }
    if ((ins & 0x00000c00u) == 0x00000400u) { // FCCMP
        dry_nr = true;
        emit_cond((ins >> 12) & 0xfu);
        w.u8(wasm::OP_IF); w.u8(wasm::VAL_I32);
            flags_of(false);
        w.u8(wasm::OP_ELSE);
            w.i32_const(static_cast<int32_t>((ins & 0xfu) << 28));
        w.u8(wasm::OP_END);
        setNZCV();
        return true;
    }
    if ((ins & 0x00000c00u) == 0x00000c00u) { // FCSEL
        dry_nr = true;
        getQ(rn); getQ(rm); emit_cond((ins >> 12) & 0xfu); w.u8(wasm::OP_SELECT_T); w.u32(1); w.u8(wasm::VAL_V128);
        w.v128_const(d ? ~0ULL : 0xffffffffULL, 0); w.simd(wasm::V_AND);
        setQ(rd);
        return true;
    }
    if ((ins & 0x00000c00u) == 0x00000800u) { // two source
        uint32_t opc = (ins >> 12) & 0xfu;
        if (opc > 8u) return false;
        begin_scalar();
        uint32_t base = d ? 0xa0u : 0x92u; // add, sub, mul, div, min, max
        if (opc == 6u || opc == 7u) { // FMAXNM / FMINNM: a NaN loses
            getF(rn, d); getF(rm, d);
            getF(rn, d); getF(rn, d); w.u8(d ? wasm::OP_F64_EQ : wasm::OP_F32_EQ); w.u8(wasm::OP_SELECT);
            getF(rm, d); getF(rn, d);
            getF(rm, d); getF(rm, d); w.u8(d ? wasm::OP_F64_EQ : wasm::OP_F32_EQ); w.u8(wasm::OP_SELECT);
            w.u8(static_cast<uint8_t>(base + (opc == 7u ? 4u : 5u)));
        } else {
            getF(rn, d); getF(rm, d);
            uint32_t o = opc == 0u || opc == 8u ? 2u : opc == 1u ? 3u : opc == 2u ? 0u : opc == 3u ? 1u : opc == 4u ? 5u : 4u;
            w.u8(static_cast<uint8_t>(base + o));
            if (opc == 8u) w.u8(d ? wasm::OP_F64_NEG : wasm::OP_F32_NEG);
        }
        setF(rd, d);
        return true;
    }
    return false;
}
