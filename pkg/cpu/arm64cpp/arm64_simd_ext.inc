// AdvSIMD, half-precision and FP forms the main decoder leaves out. Included inside
// struct Interp and reached only where execFPSIMD would have given up, so it favours
// one generic lane loop per encoding group over speed.
//
// Element sizes are log2(bytes). FP lanes are computed in double: a single rounded
// operation on widened singles or halves rounds correctly when narrowed, and fused
// operations go through fp_fused, which keeps the sticky bit.

typedef __int128 i128;

inline uint64_t lane(uint32_t r, uint32_t sz, uint32_t i) const {
    uint32_t bits = 8u << sz, per = 8u >> sz;
    uint64_t v = cpu->v[r][i / per];
    return sz == 3u ? v : (v >> ((i % per) * bits)) & ((1ULL << bits) - 1ULL);
}
static inline int64_t sx(uint64_t v, uint32_t sz) {
    uint32_t s = 64u - (8u << sz);
    return static_cast<int64_t>(v << s) >> s;
}
static inline i128 widen(uint64_t v, uint32_t sz, bool uns) { return uns ? static_cast<i128>(v) : static_cast<i128>(sx(v, sz)); }
inline uint64_t sat_to(i128 v, uint32_t sz, bool uns) { // records saturation in FPSR.QC
    uint32_t bits = 8u << sz;
    i128 hi = (static_cast<i128>(1) << (uns ? bits : bits - 1u)) - 1, lo = uns ? 0 : -hi - 1;
    if (v <= hi && v >= lo) return static_cast<uint64_t>(v);
    cpu->fpsr |= FP_QC;
    return static_cast<uint64_t>(v > hi ? hi : lo);
}

struct Lanes {
    uint64_t v[2];
    inline Lanes() { v[0] = 0; v[1] = 0; }
    inline void set(uint32_t sz, uint32_t i, uint64_t val) {
        uint32_t bits = 8u << sz, per = 8u >> sz;
        if (sz == 3u) { v[i] = val; return; }
        uint64_t mask = (1ULL << bits) - 1ULL;
        uint32_t s = (i % per) * bits;
        v[i / per] = (v[i / per] & ~(mask << s)) | ((val & mask) << s);
    }
};
inline uint32_t put(uint32_t rd, const Lanes& o) { cpu->v[rd][0] = o.v[0]; cpu->v[rd][1] = o.v[1]; return 0; }

static inline double fp_in(uint64_t bits, uint32_t sz) {
    if (sz == 3u) return u64_to_f64(bits);
    if (sz == 2u) return static_cast<double>(u32_to_f32(static_cast<uint32_t>(bits)));
    return u64_to_f64(fp16_to_fp64_bits(static_cast<uint16_t>(bits)));
}
static inline uint64_t fp_out(double d, uint32_t sz) {
    if (sz == 3u) return f64_to_u64(d);
    if (sz == 2u) return f32_to_u32(static_cast<float>(d));
    return fp64_to_fp16_bits(f64_to_u64(d));
}
inline double flane(uint32_t r, uint32_t sz, uint32_t i) const { return fp_in(lane(r, sz, i), sz); }
static inline bool is_inf(double d) { return fp_abs(d) == __builtin_inf(); }
static inline double fused(double a, double b, double c, uint32_t sz) { return sz == 3u ? fp_fma64(a, b, c) : fp_fused(a, b, c); }
static inline double mulx(double a, double b) {
    if ((is_inf(a) && b == 0.0) || (is_inf(b) && a == 0.0)) return ((f64_to_u64(a) ^ f64_to_u64(b)) >> 63) ? -2.0 : 2.0;
    return a * b;
}
// (3 - a * b) / 2 with one rounding: halving the larger factor is exact.
static inline double rsqrt_step(double a, double b, uint32_t sz) {
    if ((is_inf(a) && b == 0.0) || (is_inf(b) && a == 0.0)) return 1.5;
    if (fp_abs(a) >= fp_abs(b)) a *= 0.5; else b *= 0.5;
    return fused(-a, b, 1.5, sz);
}
static inline double recip_step(double a, double b, uint32_t sz) {
    if ((is_inf(a) && b == 0.0) || (is_inf(b) && a == 0.0)) return 2.0;
    return fused(-a, b, 2.0, sz);
}

// Integer to double with the bits that do not fit folded into the last one, so
// that a later rounding to single or half is still correct.
static inline double int_to_f64(uint64_t v, bool uns, bool sticky) {
    if (!sticky) return uns ? static_cast<double>(v) : static_cast<double>(static_cast<int64_t>(v));
    bool neg = !uns && (v >> 63);
    uint64_t m = neg ? 0ULL - v : v;
    if (m >> 53) m = (m & ~0x7ffULL) | ((m & 0x7ffULL) ? 0x800ULL : 0ULL);
    double d = static_cast<double>(m);
    return neg ? -d : d;
}
static inline uint64_t fp_to_int(double f, uint32_t sz, bool uns) {
    if (sz == 3u) return uns ? fp_to_u64(f) : static_cast<uint64_t>(fp_to_i64(f));
    if (sz == 2u) return uns ? fp_to_u32(f) : static_cast<uint32_t>(fp_to_i32(f));
    double hi = uns ? 65535.0 : 32767.0, lo = uns ? 0.0 : -32768.0;
    if (is_nan_f64(f)) return 0;
    return static_cast<uint64_t>(static_cast<int64_t>(f > hi ? hi : f < lo ? lo : f)) & 0xffffu;
}

static inline uint32_t recip_estimate(uint32_t a) { // 256..511 -> 256..511
    a = a * 2u + 1u;
    return ((1u << 19) / a + 1u) / 2u;
}
static inline uint32_t rsqrt_estimate(uint32_t a) { // 128..511 -> 256..511
    a = a < 256u ? a * 2u + 1u : ((a | 1u) * 2u);
    uint32_t b = 512u;
    while (static_cast<uint64_t>(a) * (b + 1u) * (b + 1u) < (1ULL << 28)) b++;
    return (b + 1u) / 2u;
}
static uint64_t fp_estimate(uint64_t bits, uint32_t sz, bool rsqrt) {
    const uint32_t fb = sz == 3u ? 52u : sz == 2u ? 23u : 10u, eb = sz == 3u ? 11u : sz == 2u ? 8u : 5u;
    const int32_t emax = (1 << eb) - 1, bias = emax >> 1;
    uint64_t sign = (bits >> (fb + eb)) << (fb + eb), inf = static_cast<uint64_t>(emax) << fb;
    int32_t e = static_cast<int32_t>((bits >> fb) & static_cast<uint32_t>(emax));
    uint64_t f = (bits & ((1ULL << fb) - 1ULL)) << (52u - fb);
    const uint64_t top = 1ULL << 51, all = (1ULL << 52) - 1ULL;
    if (e == emax && f) return bits | (1ULL << (fb - 1u));
    if (e == 0 && f == 0ULL) return sign | inf;
    if (rsqrt) {
        if (sign) return inf | (1ULL << (fb - 1u));
        if (e == emax) return 0;
        if (e == 0) { while (!(f & top)) { f = (f << 1) & all; e--; } f = (f << 1) & all; }
        uint32_t scaled = (e & 1) ? 128u | static_cast<uint32_t>(f >> 45) : 256u | static_cast<uint32_t>(f >> 44);
        int32_t re = (3 * bias - 1 - e) >> 1;
        return (static_cast<uint64_t>(re) << fb) | (static_cast<uint64_t>(rsqrt_estimate(scaled) & 0xffu) << (fb - 8u));
    }
    if (e == emax) return sign;
    if (e == 0) {
        if (!(f >> 50)) return sign | inf; // magnitude below 2^-(bias+1): overflows
        if (!(f & top)) { e = -1; f = (f << 2) & all; } else f = (f << 1) & all;
    }
    int32_t re = 2 * bias - 1 - e;
    uint64_t r = static_cast<uint64_t>(recip_estimate(256u | static_cast<uint32_t>(f >> 44)) & 0xffu) << 44;
    if (re == 0) r = top | (r >> 1);
    else if (re == -1) { r = (top >> 1) | (r >> 2); re = 0; }
    return sign | (static_cast<uint64_t>(re) << fb) | (r >> (52u - fb));
}

// FRINT32 / FRINT64: out-of-range values become the most negative integer.
static inline double rint_range(double v, bool to64, bool exact_mode) {
    double r = exact_mode ? fp_rint(v) : fp_trunc(v), lim = to64 ? 9223372036854775808.0 : 2147483648.0;
    return (r >= -lim && r < lim) ? r : -lim;
}

// SSHL / SQSHL / SRSHL / SQRSHL and the unsigned forms: shift by a signed amount.
inline uint64_t shift_reg(uint64_t a, uint64_t b, uint32_t sz, bool uns, bool round, bool sat) {
    int32_t s = static_cast<int8_t>(b), bits = 8 << sz;
    i128 v = widen(a, sz, uns);
    if (s >= 0) {
        if (s >= bits) {
            if (!sat || v == 0) return 0;
            return sat_to(v < 0 ? -(static_cast<i128>(1) << 100) : static_cast<i128>(1) << 100, sz, uns);
        }
        v = static_cast<i128>(static_cast<unsigned __int128>(v) << s);
    } else {
        s = -s;
        if (round) v = s > 65 ? 0 : (v + (static_cast<i128>(1) << (s - 1))) >> s;
        else v >>= s > 126 ? 126 : s;
    }
    return sat ? sat_to(v, sz, uns) : static_cast<uint64_t>(v);
}

// SQDMULH family: (acc << esize) +- 2 * a * b, optionally rounded, high half.
inline uint64_t dmulh(i128 acc, uint64_t a, uint64_t b, uint32_t sz, bool sub, bool round) {
    uint32_t bits = 8u << sz;
    i128 p = static_cast<i128>(sx(a, sz)) * sx(b, sz) * 2;
    i128 v = acc * (static_cast<i128>(1) << bits) + (sub ? -p : p);
    if (round) v += static_cast<i128>(1) << (bits - 1u);
    return sat_to(v >> bits, sz, false);
}

static bool fp_compare(uint32_t kind, double a, double b) { // 0 eq, 1 ge, 2 gt
    return kind == 0u ? a == b : kind == 1u ? a >= b : a > b;
}

uint32_t ext_fp3same(uint32_t rd, uint32_t rn, uint32_t rm, bool u, bool a, uint32_t op, uint32_t sz, uint32_t n) {
    Lanes o;
    const uint32_t k = (u ? 2u : 0u) | (a ? 1u : 0u);
    const bool pair = u && (op == 0x18u || op == 0x1eu || (op == 0x1au && !a));
    if (pair && n < 2u) return WASMANY_EXIT_UNHANDLED_INS;
    for (uint32_t i = 0; i < n; i++) {
        double x, y;
        if (pair) {
            uint32_t r = i < n / 2u ? rn : rm, j = (i % (n / 2u)) * 2u;
            x = flane(r, sz, j); y = flane(r, sz, j + 1u);
        } else { x = flane(rn, sz, i); y = flane(rm, sz, i); }
        double r = 0.0;
        bool cmp = false, res = false;
        switch (op) {
            case 0x18: r = a ? fp_minnm(x, y) : fp_maxnm(x, y); break;
            case 0x19: if (u) return WASMANY_EXIT_UNHANDLED_INS; r = fused(a ? -x : x, y, flane(rd, sz, i), sz); break;
            case 0x1a: r = k == 1u ? x - y : k == 3u ? fp_abs(x - y) : x + y; break;
            case 0x1b: if (a) return WASMANY_EXIT_UNHANDLED_INS; r = u ? x * y : mulx(x, y); break;
            case 0x1c: if (k == 1u) return WASMANY_EXIT_UNHANDLED_INS; cmp = true; res = fp_compare(k ? k - 1u : 0u, x, y); break;
            case 0x1d: if (!u) return WASMANY_EXIT_UNHANDLED_INS; cmp = true; res = fp_compare(k - 1u, fp_abs(x), fp_abs(y)); break;
            case 0x1e: r = a ? fp_min(x, y) : fp_max(x, y); break;
            case 0x1f:
                if (k == 3u) return WASMANY_EXIT_UNHANDLED_INS;
                r = k == 0u ? recip_step(x, y, sz) : k == 1u ? rsqrt_step(x, y, sz) : x / y;
                break;
            default: return WASMANY_EXIT_UNHANDLED_INS;
        }
        o.set(sz, i, cmp ? (res ? ~0ULL : 0ULL) : fp_out(r, sz));
    }
    return put(rd, o);
}

uint32_t ext_2misc(uint32_t rd, uint32_t rn, bool scalar, bool q, bool u, uint32_t size, uint32_t op, bool half) {
    Lanes o;
    const bool a = (size & 2u) != 0u;
    const uint32_t bytes = q ? 16u : 8u;
    if (!half) {
        const uint32_t n = scalar ? 1u : bytes >> size;
        if (op == 0x03u) { // SUQADD / USQADD
            for (uint32_t i = 0; i < n; i++)
                o.set(size, i, sat_to(widen(lane(rd, size, i), size, u) + widen(lane(rn, size, i), size, !u), size, u));
            return put(rd, o);
        }
        if (op == 0x07u) { // SQABS / SQNEG
            if (size == 3u && !q) return WASMANY_EXIT_UNHANDLED_INS;
            for (uint32_t i = 0; i < n; i++) {
                i128 v = widen(lane(rn, size, i), size, false);
                o.set(size, i, sat_to(u || v < 0 ? -v : v, size, false));
            }
            return put(rd, o);
        }
        if ((op == 0x12u && !(scalar && !u)) || op == 0x14u) { // XTN, SQXTUN, SQXTN, UQXTN
            if (size == 3u) return WASMANY_EXIT_UNHANDLED_INS;
            const bool up = q && !scalar;
            if (up) o.v[0] = cpu->v[rd][0];
            for (uint32_t i = 0, m = scalar ? 1u : 8u >> size; i < m; i++) {
                uint64_t v = lane(rn, size + 1u, i);
                if (op == 0x14u) v = sat_to(widen(v, size + 1u, u), size, u);
                else if (u) v = sat_to(widen(v, size + 1u, false), size, true);
                o.set(size, up ? i + m : i, v);
            }
            return put(rd, o);
        }
        if (op == 0x1cu && size == 2u) { // URECPE / URSQRTE
            for (uint32_t i = 0; i < n; i++) {
                uint32_t v = static_cast<uint32_t>(lane(rn, 2, i));
                if (u) o.set(2, i, (v >> 30) == 0u ? 0xffffffffu : rsqrt_estimate(v >> 23) << 23);
                else o.set(2, i, (v >> 31) == 0u ? 0xffffffffu : recip_estimate(v >> 23) << 23);
            }
            return put(rd, o);
        }
        if (op == 0x16u && scalar && u && size == 1u) { // FCVTXN
            o.v[0] = fp64_to_fp32_rodd_bits(cpu->v[rn][0]);
            return put(rd, o);
        }
    }
    const uint32_t sz = half ? 1u : (size & 1u) ? 3u : 2u;
    if (sz == 3u && !scalar && !q) return WASMANY_EXIT_UNHANDLED_INS;
    const uint32_t n = scalar ? 1u : bytes >> sz;
    for (uint32_t i = 0; i < n; i++) {
        uint64_t raw = lane(rn, sz, i), out;
        double v = fp_in(raw, sz), r = 0.0;
        switch (op | (a ? 0x20u : 0u) | (u ? 0x40u : 0u)) {
            case 0x2c: out = v > 0.0 ? ~0ULL : 0ULL; break;  // FCMGT #0
            case 0x6c: out = v >= 0.0 ? ~0ULL : 0ULL; break; // FCMGE
            case 0x2d: out = v == 0.0 ? ~0ULL : 0ULL; break; // FCMEQ
            case 0x6d: out = v <= 0.0 ? ~0ULL : 0ULL; break; // FCMLE
            case 0x2e: out = v < 0.0 ? ~0ULL : 0ULL; break;  // FCMLT
            case 0x2f: out = raw & ~(1ULL << ((8u << sz) - 1u)); break; // FABS
            case 0x6f: out = raw ^ (1ULL << ((8u << sz) - 1u)); break;  // FNEG
            case 0x18: r = fp_rint(v); goto fp;                  // FRINTN
            case 0x58: r = fp_round_away(v); goto fp;            // FRINTA
            case 0x38: r = fp_ceil(v); goto fp;                  // FRINTP
            case 0x19: r = fp_floor(v); goto fp;                 // FRINTM
            case 0x59: case 0x79: r = fp_rint(v); goto fp;       // FRINTX / FRINTI
            case 0x39: r = fp_trunc(v); goto fp;                 // FRINTZ
            case 0x1e: case 0x5e: case 0x1f: case 0x5f:          // FRINT32 / FRINT64
                if (half) return WASMANY_EXIT_UNHANDLED_INS;
                r = rint_range(v, op == 0x1fu, u); goto fp;
            case 0x7f: r = fp_sqrt(v); goto fp;                  // FSQRT
            case 0x1a: case 0x5a: r = fp_rint(v); goto to_int;       // FCVTN
            case 0x3a: case 0x7a: r = fp_ceil(v); goto to_int;       // FCVTP
            case 0x1b: case 0x5b: r = fp_floor(v); goto to_int;      // FCVTM
            case 0x3b: case 0x7b: r = fp_trunc(v); goto to_int;      // FCVTZ
            case 0x1c: case 0x5c: r = fp_round_away(v); goto to_int; // FCVTA
            case 0x1d: case 0x5d:                                // SCVTF / UCVTF
                r = int_to_f64(u ? raw : static_cast<uint64_t>(sx(raw, sz)), u, sz != 3u); goto fp;
            case 0x3d: out = fp_estimate(raw, sz, false); break; // FRECPE
            case 0x7d: out = fp_estimate(raw, sz, true); break;  // FRSQRTE
            case 0x3f: {                                         // FRECPX
                if (!scalar) return WASMANY_EXIT_UNHANDLED_INS;
                uint32_t fb = sz == 3u ? 52u : sz == 2u ? 23u : 10u, eb = (8u << sz) - 1u - fb;
                uint64_t em = ((1ULL << eb) - 1ULL) << fb;
                if (is_nan_f64(v)) out = raw | (1ULL << (fb - 1u));
                else out = (raw & (1ULL << (fb + eb))) | ((raw & em) ? (~raw & em) : em - (1ULL << fb));
                break;
            }
            default: return WASMANY_EXIT_UNHANDLED_INS;
            fp: out = fp_out(r, sz); break;
            to_int: out = fp_to_int(r, sz, u); break;
        }
        o.set(sz, i, out);
    }
    return put(rd, o);
}

uint32_t ext_shift_imm(uint32_t rd, uint32_t rn, bool scalar, bool q, bool u, uint32_t immhb, uint32_t op) {
    Lanes o;
    const uint32_t sz = 31u - clz32(immhb >> 3), bits = 8u << sz, bytes = q ? 16u : 8u;
    const uint32_t right = 2u * bits - immhb, n = scalar ? 1u : bytes >> sz;
    if (op == 0x0cu || op == 0x0eu) { // SQSHLU, SQSHL, UQSHL
        if (op == 0x0cu && !u) return WASMANY_EXIT_UNHANDLED_INS;
        if (sz == 3u && !scalar && !q) return WASMANY_EXIT_UNHANDLED_INS;
        for (uint32_t i = 0; i < n; i++) {
            i128 v = widen(lane(rn, sz, i), sz, u && op == 0x0eu) * (static_cast<i128>(1) << (immhb - bits));
            o.set(sz, i, sat_to(v, sz, u));
        }
        return put(rd, o);
    }
    if (op >= 0x10u && op <= 0x13u) { // narrowing right shifts
        if (sz == 3u || (scalar && op < 0x12u && !u)) return WASMANY_EXIT_UNHANDLED_INS;
        const bool up = q && !scalar, plain = op < 0x12u && !u;
        const bool src_uns = plain || (op >= 0x12u && u);
        if (up) o.v[0] = cpu->v[rd][0];
        for (uint32_t i = 0, m = scalar ? 1u : 8u >> sz; i < m; i++) {
            i128 v = widen(lane(rn, sz + 1u, i), sz + 1u, src_uns);
            if (op & 1u) v += static_cast<i128>(1) << (right - 1u);
            v >>= right;
            o.set(sz, up ? i + m : i, plain ? static_cast<uint64_t>(v) : sat_to(v, sz, u));
        }
        return put(rd, o);
    }
    if ((op == 0x1cu || op == 0x1fu) && sz != 0u) { // fixed-point conversions
        if (sz == 3u && !scalar && !q) return WASMANY_EXIT_UNHANDLED_INS;
        for (uint32_t i = 0; i < n; i++) {
            uint64_t raw = lane(rn, sz, i);
            if (op == 0x1cu) {
                double v = int_to_f64(u ? raw : static_cast<uint64_t>(sx(raw, sz)), u, sz != 3u);
                o.set(sz, i, fp_out(fp_ldexp_small(v, -static_cast<int>(right)), sz));
            } else {
                o.set(sz, i, fp_to_int(fp_trunc(fp_ldexp_small(fp_in(raw, sz), static_cast<int>(right))), sz, u));
            }
        }
        return put(rd, o);
    }
    return WASMANY_EXIT_UNHANDLED_INS;
}

// acc +- sat(2 * a * b) in double-width lanes: SQDMLAL, SQDMLSL, SQDMULL. acc_op: 0 none, 1 add, 2 subtract.
inline uint64_t dmull(uint64_t acc, uint64_t a, uint64_t b, uint32_t sz, uint32_t acc_op) {
    i128 p = widen(sat_to(static_cast<i128>(sx(a, sz)) * sx(b, sz) * 2, sz + 1u, false), sz + 1u, false);
    if (acc_op == 0u) return static_cast<uint64_t>(p);
    i128 c = widen(acc, sz + 1u, false);
    return sat_to(acc_op == 1u ? c + p : c - p, sz + 1u, false);
}

inline void fcmla_pair(Lanes& o, uint32_t rd, uint32_t rn, double mr, double mi, uint32_t rot, uint32_t sz, uint32_t p) {
    double n = flane(rn, sz, 2u * p + (rot & 1u));
    double xr = (rot & 1u) ? mi : mr, xi = (rot & 1u) ? mr : mi; // rot 90/270 multiply by i
    bool negR = rot == 1u || rot == 2u, negI = rot >= 2u;
    o.set(sz, 2u * p, fp_out(fused(negR ? -n : n, xr, flane(rd, sz, 2u * p), sz), sz));
    o.set(sz, 2u * p + 1u, fp_out(fused(negI ? -n : n, xi, flane(rd, sz, 2u * p + 1u), sz), sz));
}

static inline int32_t dot4(uint32_t a, uint32_t b, bool ua, bool ub) {
    int32_t s = 0;
    for (uint32_t k = 0; k < 32u; k += 8u) {
        int32_t x = ua ? static_cast<int32_t>((a >> k) & 0xffu) : static_cast<int8_t>(a >> k);
        int32_t y = ub ? static_cast<int32_t>((b >> k) & 0xffu) : static_cast<int8_t>(b >> k);
        s += x * y;
    }
    return s;
}

uint32_t ext_by_element(uint32_t ins, bool scalar, bool q, bool u, uint32_t size, uint32_t op) {
    const uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u;
    const uint32_t H = (ins >> 11) & 1u, L = (ins >> 21) & 1u, M = (ins >> 20) & 1u;
    const uint32_t rm4 = (ins >> 16) & 15u, rm5 = (ins >> 16) & 31u;
    const uint32_t bytes = q ? 16u : 8u;
    Lanes o;
    if (!scalar && op == 0xeu && size == 2u) { // SDOT / UDOT
        uint32_t m = static_cast<uint32_t>(lane(rm5, 2, H * 2u + L));
        for (uint32_t i = 0; i < bytes / 4u; i++) o.set(2, i, lane(rd, 2, i) + static_cast<uint32_t>(dot4(static_cast<uint32_t>(lane(rn, 2, i)), m, u, u)));
        return put(rd, o);
    }
    if (!scalar && !u && op == 0xfu && (size == 0u || size == 2u)) { // SUDOT / USDOT
        uint32_t m = static_cast<uint32_t>(lane(rm5, 2, H * 2u + L));
        for (uint32_t i = 0; i < bytes / 4u; i++) o.set(2, i, lane(rd, 2, i) + static_cast<uint32_t>(dot4(static_cast<uint32_t>(lane(rn, 2, i)), m, size == 2u, size == 0u)));
        return put(rd, o);
    }
    if (!scalar && u && (op & 9u) == 1u && (size == 1u || size == 2u)) { // FCMLA
        uint32_t idx = size == 1u ? H * 2u + L : H, rm = rm5;
        if ((size == 1u && !q && H) || (size == 2u && (!q || L))) return WASMANY_EXIT_UNHANDLED_INS;
        double mr = flane(rm, size, 2u * idx), mi = flane(rm, size, 2u * idx + 1u);
        for (uint32_t p = 0; p < (bytes >> size) / 2u; p++) fcmla_pair(o, rd, rn, mr, mi, (op >> 1) & 3u, size, p);
        return put(rd, o);
    }
    if (!scalar && size == 2u && (op == (u ? 0x8u : 0x0u) || op == (u ? 0xcu : 0x4u))) { // FMLAL(2) / FMLSL(2)
        double m = flane(rm4, 1, H * 4u + L * 2u + M);
        uint32_t cnt = bytes / 4u;
        for (uint32_t i = 0; i < cnt; i++) {
            double x = flane(rn, 1, i + (u ? cnt : 0u));
            o.set(2, i, fp_out(fused((op & 4u) ? -x : x, m, flane(rd, 2, i), 2), 2));
        }
        return put(rd, o);
    }
    if (op == 0x1u || op == 0x5u || op == 0x9u) { // FMLA / FMLS / FMUL / FMULX
        if (size == 1u || (u && op != 0x9u)) return WASMANY_EXIT_UNHANDLED_INS;
        uint32_t sz = size == 0u ? 1u : size, rm = sz == 1u ? rm4 : rm5;
        if (sz == 3u && (L || (!scalar && !q))) return WASMANY_EXIT_UNHANDLED_INS;
        double m = flane(rm, sz, sz == 1u ? H * 4u + L * 2u + M : sz == 2u ? H * 2u + L : H);
        for (uint32_t i = 0; i < (scalar ? 1u : bytes >> sz); i++) {
            double x = flane(rn, sz, i);
            double r = op == 0x9u ? (u ? mulx(x, m) : x * m) : fused(op == 0x5u ? -x : x, m, flane(rd, sz, i), sz);
            o.set(sz, i, fp_out(r, sz));
        }
        return put(rd, o);
    }
    if (size != 1u && size != 2u) return WASMANY_EXIT_UNHANDLED_INS;
    const uint64_t m = size == 1u ? lane(rm4, 1, H * 4u + L * 2u + M) : lane(rm5, 2, H * 2u + L);
    const uint32_t n = scalar ? 1u : bytes >> size;
    if (op == 0xcu || op == 0xdu || (u && op == 0xfu)) { // SQDMULH, SQRDMULH, SQRDMLAH, SQRDMLSH
        if (u && op == 0xcu) return WASMANY_EXIT_UNHANDLED_INS;
        for (uint32_t i = 0; i < n; i++)
            o.set(size, i, dmulh(u ? sx(lane(rd, size, i), size) : 0, lane(rn, size, i), m, size, op == 0xfu, op != 0xcu));
        return put(rd, o);
    }
    const uint32_t kind = op & 3u, acc_op = (op >> 2) == 0u ? 1u : (op >> 2) == 1u ? 2u : 0u; // LAL, LSL, ULL
    if (op >= 0xcu || kind < 2u || (kind == 3u && u) || (kind == 2u && scalar)) return WASMANY_EXIT_UNHANDLED_INS;
    const uint32_t cnt = scalar ? 1u : 8u >> size, base = (q && !scalar) ? cnt : 0u;
    for (uint32_t i = 0; i < cnt; i++) {
        uint64_t x = lane(rn, size, i + base), acc = lane(rd, size + 1u, i), r;
        if (kind == 3u) r = dmull(acc, x, m, size, acc_op);
        else {
            uint64_t p = static_cast<uint64_t>(widen(x, size, u) * widen(m, size, u));
            r = acc_op == 0u ? p : acc_op == 1u ? acc + p : acc - p;
        }
        o.set(size + 1u, i, r);
    }
    return put(rd, o);
}

uint32_t execSimdExt(uint32_t ins) {
    const uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u, size = (ins >> 22) & 3u;
    const bool q = (ins >> 30) & 1u, u = (ins >> 29) & 1u;

    if ((ins & 0xff207c00u) == 0x1e204000u) { // FP 1-source: half precision, FRINT32 / FRINT64
        uint32_t opc = (ins >> 15) & 0x3fu, sz = size == 3u ? 1u : size == 1u ? 3u : 2u;
        if (size == 2u) return WASMANY_EXIT_UNHANDLED_INS;
        double v = flane(rn, sz, 0), r;
        switch (opc) {
            case 3: r = fp_sqrt(v); break;
            case 8: case 14: case 15: r = fp_rint(v); break;
            case 9: r = fp_ceil(v); break;
            case 10: r = fp_floor(v); break;
            case 11: r = fp_trunc(v); break;
            case 12: r = fp_round_away(v); break;
            case 16: case 17: case 18: case 19:
                if (sz == 1u) return WASMANY_EXIT_UNHANDLED_INS;
                r = rint_range(v, opc >= 18u, opc & 1u);
                break;
            default: return WASMANY_EXIT_UNHANDLED_INS;
        }
        Lanes o;
        o.v[0] = fp_out(r, sz);
        return put(rd, o);
    }
    if (ins >> 31) return WASMANY_EXIT_UNHANDLED_INS;
    if ((ins & 0xbfe09c00u) == 0x0e001000u) { // TBX
        uint32_t len = 16u * (((ins >> 13) & 3u) + 1u);
        Lanes o;
        for (uint32_t i = 0; i < (q ? 16u : 8u); i++) {
            uint32_t k = static_cast<uint32_t>(lane(rm, 0, i));
            o.set(0, i, k < len ? lane((rn + k / 16u) & 31u, 0, k % 16u) : lane(rd, 0, i));
        }
        return put(rd, o);
    }

    const bool scalar = (ins >> 28) & 1u;
    if (scalar && !q) return WASMANY_EXIT_UNHANDLED_INS;
    const uint32_t key = ins & 0x0fffffffu; // without Q, U and the scalar bit's neighbours
    const uint32_t bytes = q ? 16u : 8u;

    if ((key & 0x0f200400u) == 0x0e200400u) { // three same
        uint32_t op = (ins >> 11) & 0x1fu;
        if (op == 0x08u || op == 0x09u || op == 0x0au || op == 0x0bu) {
            Lanes o;
            if (size == 3u && !q) return WASMANY_EXIT_UNHANDLED_INS;
            for (uint32_t i = 0; i < (scalar ? 1u : bytes >> size); i++)
                o.set(size, i, shift_reg(lane(rn, size, i), lane(rm, size, i), size, u, op & 2u, op & 1u));
            return put(rd, o);
        }
        if (op == 0x01u || op == 0x05u) { // SQADD, UQADD, SQSUB, UQSUB
            Lanes o;
            if (size == 3u && !q) return WASMANY_EXIT_UNHANDLED_INS;
            for (uint32_t i = 0; i < (scalar ? 1u : bytes >> size); i++) {
                i128 x = widen(lane(rn, size, i), size, u), y = widen(lane(rm, size, i), size, u);
                o.set(size, i, sat_to(op == 0x01u ? x + y : x - y, size, u));
            }
            return put(rd, o);
        }
        if (op == 0x16u && (size == 1u || size == 2u)) { // SQDMULH / SQRDMULH
            Lanes o;
            for (uint32_t i = 0; i < (scalar ? 1u : bytes >> size); i++)
                o.set(size, i, dmulh(0, lane(rn, size, i), lane(rm, size, i), size, false, u));
            return put(rd, o);
        }
        if (!scalar && !(size & 1u) && op == (u ? 0x19u : 0x1du)) { // FMLAL(2) / FMLSL(2)
            Lanes o;
            uint32_t cnt = bytes / 4u, base = u ? cnt : 0u;
            for (uint32_t i = 0; i < cnt; i++) {
                double x = flane(rn, 1, base + i);
                o.set(2, i, fp_out(fused(size ? -x : x, flane(rm, 1, base + i), flane(rd, 2, i), 2), 2));
            }
            return put(rd, o);
        }
        if (op < 0x18u) return WASMANY_EXIT_UNHANDLED_INS;
        uint32_t sz = (size & 1u) ? 3u : 2u;
        if (sz == 3u && !q) return WASMANY_EXIT_UNHANDLED_INS;
        return ext_fp3same(rd, rn, rm, u, size & 2u, op, sz, scalar ? 1u : bytes >> sz);
    }
    if ((key & 0x0f60c400u) == 0x0e400400u) // three same, half precision
        return ext_fp3same(rd, rn, rm, u, size & 2u, 0x18u | ((ins >> 11) & 7u), 1, scalar ? 1u : bytes / 2u);
    if ((key & 0x0f3e0c00u) == 0x0e200800u) return ext_2misc(rd, rn, scalar, q, u, size, (ins >> 12) & 0x1fu, false);
    if ((key & 0x0f7e0c00u) == 0x0e780800u) return ext_2misc(rd, rn, scalar, q, u, size, (ins >> 12) & 0x1fu, true);

    if ((key & 0x0f3e0c00u) == 0x0e300800u) { // across lanes, scalar pairwise
        uint32_t op = (ins >> 12) & 0x1fu;
        if (!scalar && op == 0x03u && size < 3u) { // SADDLV / UADDLV
            i128 s = 0;
            for (uint32_t i = 0; i < bytes >> size; i++) s += widen(lane(rn, size, i), size, u);
            Lanes o;
            o.set(size + 1u, 0, static_cast<uint64_t>(s));
            return put(rd, o);
        }
        if (op != 0x0cu && op != 0x0du && op != 0x0fu) return WASMANY_EXIT_UNHANDLED_INS;
        const bool a = size & 2u;
        const uint32_t sz = u ? ((size & 1u) ? 3u : 2u) : 1u;
        if ((!u && (size & 1u)) || (op == 0x0du && (a || !scalar)) || (!scalar && (sz == 3u || (sz == 2u && !q)))) return WASMANY_EXIT_UNHANDLED_INS;
        double t[8];
        uint32_t n = scalar ? 2u : bytes >> sz;
        for (uint32_t i = 0; i < n; i++) t[i] = flane(rn, sz, i);
        for (; n > 1u; n /= 2u)
            for (uint32_t i = 0; i < n / 2u; i++) {
                double x = t[2u * i], y = t[2u * i + 1u];
                t[i] = op == 0x0du ? x + y : op == 0x0cu ? (a ? fp_minnm(x, y) : fp_maxnm(x, y)) : (a ? fp_min(x, y) : fp_max(x, y));
            }
        Lanes o;
        o.set(sz, 0, fp_out(t[0], sz));
        return put(rd, o);
    }
    if ((key & 0x0f200c00u) == 0x0e200000u) { // three different
        uint32_t op = (ins >> 12) & 0xfu;
        if (size == 3u) return WASMANY_EXIT_UNHANDLED_INS;
        const uint32_t cnt = scalar ? 1u : 8u >> size;
        Lanes o;
        if (!scalar && (op == 0x4u || op == 0x6u)) { // (R)ADDHN / (R)SUBHN
            if (q) o.v[0] = cpu->v[rd][0];
            uint32_t bits = 8u << size;
            for (uint32_t i = 0; i < cnt; i++) {
                uint64_t x = lane(rn, size + 1u, i), y = lane(rm, size + 1u, i);
                x = (op == 0x4u ? x + y : x - y) + (u ? 1ULL << (bits - 1u) : 0ULL);
                o.set(size, q ? i + cnt : i, x >> bits);
            }
            return put(rd, o);
        }
        if (!u && size != 0u && (op == 0x9u || op == 0xbu || op == 0xdu)) {
            uint32_t base = (q && !scalar) ? cnt : 0u;
            for (uint32_t i = 0; i < cnt; i++)
                o.set(size + 1u, i, dmull(lane(rd, size + 1u, i), lane(rn, size, i + base), lane(rm, size, i + base), size, op == 0x9u ? 1u : op == 0xbu ? 2u : 0u));
            return put(rd, o);
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }
    if ((key & 0x0f208400u) == 0x0e008400u) { // three same, extra
        uint32_t op = (ins >> 11) & 0xfu;
        Lanes o;
        if (u && op < 2u && (size == 1u || size == 2u)) { // SQRDMLAH / SQRDMLSH
            for (uint32_t i = 0; i < (scalar ? 1u : bytes >> size); i++)
                o.set(size, i, dmulh(sx(lane(rd, size, i), size), lane(rn, size, i), lane(rm, size, i), size, op == 1u, true));
            return put(rd, o);
        }
        if (scalar) return WASMANY_EXIT_UNHANDLED_INS;
        if (size == 2u && ((op == 2u) || (op == 3u && !u))) { // SDOT / UDOT / USDOT
            for (uint32_t i = 0; i < bytes / 4u; i++)
                o.set(2, i, lane(rd, 2, i) + static_cast<uint32_t>(dot4(static_cast<uint32_t>(lane(rn, 2, i)), static_cast<uint32_t>(lane(rm, 2, i)), u || op == 3u, u)));
            return put(rd, o);
        }
        if (size == 2u && q && (op == 4u || (op == 5u && !u))) { // SMMLA / UMMLA / USMMLA
            for (uint32_t i = 0; i < 4u; i++) {
                uint64_t a = cpu->v[rn][i >> 1], b = cpu->v[rm][i & 1u];
                int32_t s = dot4(static_cast<uint32_t>(a), static_cast<uint32_t>(b), u || op == 5u, u) +
                            dot4(static_cast<uint32_t>(a >> 32), static_cast<uint32_t>(b >> 32), u || op == 5u, u);
                o.set(2, i, lane(rd, 2, i) + static_cast<uint32_t>(s));
            }
            return put(rd, o);
        }
        if (u && size != 0u && (size != 3u || q) && op >= 8u) {
            for (uint32_t p = 0; p < (bytes >> size) / 2u; p++) {
                double mr = flane(rm, size, 2u * p), mi = flane(rm, size, 2u * p + 1u);
                if (op < 0xcu) { fcmla_pair(o, rd, rn, mr, mi, op & 3u, size, p); continue; }
                if (op & 1u) return WASMANY_EXIT_UNHANDLED_INS;
                double nr = flane(rn, size, 2u * p), ni = flane(rn, size, 2u * p + 1u);
                bool r270 = (op & 2u) != 0u; // FCADD
                o.set(size, 2u * p, fp_out(r270 ? nr + mi : nr - mi, size));
                o.set(size, 2u * p + 1u, fp_out(r270 ? ni - mr : ni + mr, size));
            }
            return put(rd, o);
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }
    if ((key & 0x0f800400u) == 0x0f000400u) {
        if ((ins >> 19) & 0xfu) return ext_shift_imm(rd, rn, scalar, q, u, (ins >> 16) & 0x7fu, (ins >> 11) & 0x1fu);
        if (!scalar && !u && (ins & 0xfc00u) == 0xfc00u) { // FMOV (vector, immediate), half precision
            uint64_t h = fp64_to_fp16_bits(f64_to_u64(decode_fp_imm8((((ins >> 16) & 7u) << 5) | ((ins >> 5) & 31u))));
            h *= 0x0001000100010001ULL;
            cpu->v[rd][0] = h;
            cpu->v[rd][1] = q ? h : 0ULL;
            return 0;
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }
    if ((key & 0x0f000400u) == 0x0f000000u) return ext_by_element(ins, scalar, q, u, size, (ins >> 12) & 0xfu);
    return WASMANY_EXIT_UNHANDLED_INS;
}
