// Floating point as the Arm pseudocode defines it: NaN propagation, every FPCR
// rounding and flushing mode, and the FPSR exception bits. Included inside struct
// Interp. The fast paths compute with host arithmetic, whose NaN bits are not
// specified; execFPSIMD redoes an instruction here when its result may hold a NaN,
// FPCR is not the default or FPSR is being observed. Nothing here is hot.
//
// Element sizes are log2(bytes): 1 half, 2 single, 3 double. SZ_BF is bfloat16.

enum : uint32_t { FP_IOC = 1u, FP_DZC = 2u, FP_OFC = 4u, FP_UFC = 8u, FP_IXC = 16u, FP_IDC = 128u, FP_QC = 1u << 27 };
enum : uint32_t { RM_N = 0, RM_P = 1, RM_M = 2, RM_Z = 3, RM_AWAY = 4, RM_ODD = 5, RM_BF = 6 }; // 0..3 as in FPCR.RMode; RM_BF is RM_ODD, but overflows to infinity
enum : uint32_t { SZ_BF = 0 };
enum FpClass : uint8_t { FC_ZERO, FC_NUM, FC_INF, FC_QNAN, FC_SNAN };

// The FPSR flags of FJCVTZS: a value outside int32 after truncation is invalid,
// though the result wraps. Minus zero is inexact only for the Z flag.
static inline uint32_t fjcvtzs_flags(uint64_t d, bool exact, bool flush) {
    const uint64_t mag = d & ~(1ULL << 63);
    if (flush && (mag >> 52) == 0ULL && mag != 0ULL) return FP_IDC;
    if (exact || mag == 0ULL) return 0u;
    const uint64_t limit = 0x41e0000000000000ULL + ((d >> 63) != 0ULL ? 1ULL << 21 : 0ULL); // 2^31, or 2^31 + 1 below zero
    return mag >= limit ? FP_IOC : FP_IXC;
}

typedef unsigned __int128 u128;

struct FpEnv {
    uint32_t rm;
    bool fz, fz16, dn;
    uint32_t flags;
    inline FpEnv(uint32_t r, bool z, bool z16, bool d) { rm = r; fz = z; fz16 = z16; dn = d; flags = 0u; } // no constant image: the core has no data
};

// value = m * 2^(e - 63) with the top bit of m set.
struct FpNum {
    FpClass cls;
    bool neg;
    int32_t e;
    uint64_t m;
    inline bool nan() const { return cls >= FC_QNAN; }
};

static inline uint32_t fp_fbits(uint32_t sz) { return (0x34170a07u >> (8u * sz)) & 0xffu; } // packed: a switch would become a data table
static inline uint32_t fp_width(uint32_t sz) { return sz == SZ_BF ? 16u : 8u << sz; }
static inline uint32_t fp_ebits(uint32_t sz) { return fp_width(sz) - 1u - fp_fbits(sz); }
static inline uint64_t fp_sign(uint32_t sz) { return 1ULL << (fp_width(sz) - 1u); }
static inline uint64_t fp_inf(bool neg, uint32_t sz) { return (neg ? fp_sign(sz) : 0ULL) | (((1ULL << fp_ebits(sz)) - 1ULL) << fp_fbits(sz)); }
static inline uint64_t fp_defnan(uint32_t sz) { return fp_inf(false, sz) | (1ULL << (fp_fbits(sz) - 1u)); }

static FpNum fp_unpack(uint64_t bits, uint32_t sz, FpEnv& env) {
    const uint32_t fb = fp_fbits(sz), eb = fp_ebits(sz);
    const uint64_t frac = bits & ((1ULL << fb) - 1ULL);
    const uint32_t ex = static_cast<uint32_t>(bits >> fb) & ((1u << eb) - 1u);
    const int32_t bias = (1 << (eb - 1u)) - 1;
    FpNum r = {FC_NUM, (bits & fp_sign(sz)) != 0ULL, 0, 0};
    if (ex == (1u << eb) - 1u) {
        r.cls = frac == 0ULL ? FC_INF : (frac >> (fb - 1u)) ? FC_QNAN : FC_SNAN;
    } else if (ex != 0u) {
        r.e = static_cast<int32_t>(ex) - bias;
        r.m = (1ULL << 63) | (frac << (63u - fb));
    } else if (frac == 0ULL) {
        r.cls = FC_ZERO;
    } else if (sz == 1u ? env.fz16 : env.fz) {
        r.cls = FC_ZERO;
        if (sz != 1u) env.flags |= FP_IDC;
    } else {
        uint32_t lz = clz64(frac);
        r.e = 1 - bias - static_cast<int32_t>(lz + fb - 63u);
        r.m = frac << lz;
    }
    return r;
}

static uint64_t fp_round(bool neg, int32_t e, uint64_t m, bool sticky, uint32_t sz, uint32_t rm, FpEnv& env) {
    const uint32_t fb = fp_fbits(sz), eb = fp_ebits(sz);
    const int32_t emin = 2 - (1 << (eb - 1u));
    const uint64_t sign = neg ? fp_sign(sz) : 0ULL;
    if (e < emin && (sz == 1u ? env.fz16 : env.fz)) {
        env.flags |= FP_UFC;
        return sign;
    }
    uint32_t shift = 63u - fb;
    int32_t biased = e - emin + 1;
    if (biased <= 0) {
        shift = emin - e > 64 ? 65u + shift : shift + static_cast<uint32_t>(emin - e);
        biased = 0;
    }
    uint64_t q = shift < 64u ? m >> shift : 0ULL;
    bool half = shift <= 64u && ((m >> (shift - 1u)) & 1ULL);
    bool rest = sticky || (shift > 64u ? m != 0ULL : (m & ((1ULL << (shift - 1u)) - 1ULL)) != 0ULL);
    bool inexact = half || rest;
    if (biased == 0 && inexact) env.flags |= FP_UFC;
    bool up = false;
    switch (rm) {
        case RM_N: up = half && (rest || (q & 1ULL)); break;
        case RM_P: up = inexact && !neg; break;
        case RM_M: up = inexact && neg; break;
        case RM_AWAY: up = half; break;
        case RM_ODD: case RM_BF: if (inexact) q |= 1ULL; break;
        default: break;
    }
    if (up) q++;
    uint64_t bits = biased == 0 ? q : (static_cast<uint64_t>(biased - 1) << fb) + q; // a carry moves into the exponent
    if (bits >= fp_inf(false, sz)) {
        env.flags |= FP_OFC | FP_IXC;
        bool to_inf = rm == RM_N || rm == RM_AWAY || rm == RM_BF || (rm == RM_P && !neg) || (rm == RM_M && neg);
        return sign | (fp_inf(false, sz) - (to_inf ? 0ULL : 1ULL));
    }
    if (inexact) env.flags |= FP_IXC;
    return sign | bits;
}

static uint64_t fp_quiet(uint64_t bits, uint32_t sz, FpEnv& env) {
    return env.dn ? fp_defnan(sz) : bits | (1ULL << (fp_fbits(sz) - 1u));
}
static uint64_t fp_invalid(uint32_t sz, FpEnv& env) { env.flags |= FP_IOC; return fp_defnan(sz); }

// The NaN an operation on a and b returns: a signalling one first, then in order.
static uint64_t fp_pick_nan(const FpNum& na, uint64_t a, const FpNum& nb, uint64_t b, uint32_t sz, FpEnv& env) {
    if (na.cls == FC_SNAN || nb.cls == FC_SNAN) {
        env.flags |= FP_IOC;
        return fp_quiet(na.cls == FC_SNAN ? a : b, sz, env);
    }
    return fp_quiet(na.nan() ? a : b, sz, env);
}

// (neg_p, p, ep) + c, scaled by 2^scale and rounded once. p has its top bit at 124
// or 125 and stands for p * 2^(ep - 124); zero p or c leaves the other operand.
static uint64_t fp_sum(bool pneg, u128 p, int32_t ep, const FpNum& c, int32_t scale, uint32_t sz, FpEnv& env) {
    bool neg = pneg;
    int32_t e = ep;
    if (c.cls == FC_NUM) {
        u128 q = static_cast<u128>(c.m) << 61;
        if (p == 0) { p = q; neg = c.neg; e = c.e; }
        else {
            int32_t d = ep - c.e;
            u128* low = &q;
            if (d < 0) { low = &p; d = -d; e = c.e; }
            if (d > 126) *low = 1;
            else if (d > 0) {
                bool lost = (*low & ((static_cast<u128>(1) << d) - 1)) != 0;
                *low = (*low >> d) | (lost ? 1 : 0);
            }
            if (pneg == c.neg) p += q;
            else if (p >= q) p -= q;
            else { p = q - p; neg = c.neg; }
            if (p == 0) return env.rm == RM_M ? fp_sign(sz) : 0ULL;
        }
    } else if (p == 0) {
        return (pneg == c.neg ? pneg : env.rm == RM_M) ? fp_sign(sz) : 0ULL;
    }
    uint64_t hi = static_cast<uint64_t>(p >> 64);
    uint32_t lz = hi ? clz64(hi) : 64u + clz64(static_cast<uint64_t>(p));
    p <<= lz;
    return fp_round(neg, e + 3 - static_cast<int32_t>(lz) + scale, static_cast<uint64_t>(p >> 64), static_cast<uint64_t>(p) != 0ULL, sz, env.rm, env);
}
static inline u128 fp_prod(const FpNum& a, const FpNum& b, int32_t* e) {
    *e = a.e + b.e;
    return a.cls == FC_NUM && b.cls == FC_NUM ? (static_cast<u128>(a.m) * b.m) >> 2 : 0;
}
static inline bool fp_inf_zero(const FpNum& a, const FpNum& b) {
    return (a.cls == FC_INF && b.cls == FC_ZERO) || (a.cls == FC_ZERO && b.cls == FC_INF);
}

static uint64_t fp_add(uint64_t a, uint64_t b, uint32_t sz, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (x.nan() || y.nan()) return fp_pick_nan(x, a, y, b, sz, env);
    if (x.cls == FC_INF && y.cls == FC_INF && x.neg != y.neg) return fp_invalid(sz, env);
    if (x.cls == FC_INF || y.cls == FC_INF) return fp_inf(x.cls == FC_INF ? x.neg : y.neg, sz);
    return fp_sum(x.neg, x.cls == FC_NUM ? static_cast<u128>(x.m) << 61 : 0, x.e, y, 0, sz, env);
}
static inline uint64_t fp_sub(uint64_t a, uint64_t b, uint32_t sz, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (x.nan() || y.nan()) return fp_pick_nan(x, a, y, b, sz, env); // the NaN keeps its sign
    return fp_add(a, b ^ fp_sign(sz), sz, env);
}
static uint64_t fp_mul(uint64_t a, uint64_t b, uint32_t sz, bool extended, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (x.nan() || y.nan()) return fp_pick_nan(x, a, y, b, sz, env);
    bool neg = x.neg != y.neg;
    if (fp_inf_zero(x, y)) {
        if (!extended) return fp_invalid(sz, env);
        return (neg ? fp_sign(sz) : 0ULL) | (1ULL << (fp_width(sz) - 2u)); // 2.0
    }
    if (x.cls == FC_INF || y.cls == FC_INF) return fp_inf(neg, sz);
    int32_t e;
    u128 p = fp_prod(x, y, &e);
    if (p == 0) return neg ? fp_sign(sz) : 0ULL;
    FpNum none = {FC_ZERO, neg, 0, 0};
    return fp_sum(neg, p, e, none, 0, sz, env);
}
static uint64_t fp_div(uint64_t a, uint64_t b, uint32_t sz, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (x.nan() || y.nan()) return fp_pick_nan(x, a, y, b, sz, env);
    bool neg = x.neg != y.neg;
    if (x.cls == y.cls && x.cls != FC_NUM) return fp_invalid(sz, env);
    if (x.cls == FC_INF) return fp_inf(neg, sz);
    if (y.cls == FC_ZERO) { env.flags |= FP_DZC; return fp_inf(neg, sz); }
    if (x.cls == FC_ZERO || y.cls == FC_INF) return neg ? fp_sign(sz) : 0ULL;
    int32_t e = x.e - y.e;
    u128 rem = x.m;
    if (x.m < y.m) { rem <<= 1; e--; }
    uint64_t q = 0;
    for (uint32_t i = 0; i < 64u; i++) {
        q <<= 1;
        if (rem >= y.m) { rem -= y.m; q |= 1ULL; }
        rem <<= 1;
    }
    return fp_round(neg, e, q, rem != 0, sz, env.rm, env);
}
static uint64_t fp_root(uint64_t a, uint32_t sz, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env);
    if (x.nan()) return fp_pick_nan(x, a, x, a, sz, env);
    if (x.cls == FC_ZERO) return x.neg ? fp_sign(sz) : 0ULL;
    if (x.neg) return fp_invalid(sz, env);
    if (x.cls == FC_INF) return fp_inf(false, sz);
    // m * 2^(e - 63) = v * 2^(2k) with v in [2^126, 2^128).
    int32_t k = (x.e & 1) ? x.e - 1 : x.e;
    u128 v = static_cast<u128>(x.m) << ((x.e & 1) ? 64 : 63), r = 0;
    u128 bit = static_cast<u128>(1) << 126;
    while (bit != 0) {
        if (v >= r + bit) { v -= r + bit; r = (r >> 1) + bit; }
        else r >>= 1;
        bit >>= 2;
    }
    return fp_round(false, k / 2, static_cast<uint64_t>(r), v != 0, sz, env.rm, env);
}
// c + a * b. The operands of a widening multiply come in as szm.
static uint64_t fp_muladd(uint64_t c, uint64_t a, uint64_t b, uint32_t sz, uint32_t szm, FpEnv& env) {
    FpNum z = fp_unpack(c, sz, env), x = fp_unpack(a, szm, env), y = fp_unpack(b, szm, env);
    bool bad = fp_inf_zero(x, y);
    if (z.nan() || x.nan() || y.nan()) {
        if (z.cls == FC_QNAN && bad) return fp_invalid(sz, env);
        bool sig = z.cls == FC_SNAN || x.cls == FC_SNAN || y.cls == FC_SNAN;
        if (sig) env.flags |= FP_IOC;
        const FpClass want = sig ? FC_SNAN : FC_QNAN;
        if (z.cls == want) return fp_quiet(c, sz, env);
        uint64_t n = x.cls == want ? a : b;
        return szm == sz ? fp_quiet(n, sz, env) : fp_convert_nan(n, szm, sz, env);
    }
    bool neg = x.neg != y.neg;
    bool pinf = x.cls == FC_INF || y.cls == FC_INF;
    if (bad || (z.cls == FC_INF && pinf && z.neg != neg)) return fp_invalid(sz, env);
    if (pinf || z.cls == FC_INF) return fp_inf(pinf ? neg : z.neg, sz);
    int32_t e;
    u128 p = fp_prod(x, y, &e);
    return fp_sum(neg, p, e, z, 0, sz, env);
}
// FRECPS (2 - a * b) and FRSQRTS ((3 - a * b) / 2).
static uint64_t fp_step(uint64_t a, uint64_t b, uint32_t sz, bool rsqrt, FpEnv& env) {
    a ^= fp_sign(sz);
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (x.nan() || y.nan()) return fp_pick_nan(x, a, y, b, sz, env);
    FpNum c = {FC_NUM, false, 1, rsqrt ? 3ULL << 62 : 1ULL << 63};
    bool neg = x.neg != y.neg;
    int32_t e = 0;
    u128 p = 0;
    if (!fp_inf_zero(x, y)) {
        if (x.cls == FC_INF || y.cls == FC_INF) return fp_inf(neg, sz);
        p = fp_prod(x, y, &e);
    }
    return fp_sum(neg, p, e, c, rsqrt ? -1 : 0, sz, env);
}

static bool fp_less(const FpNum& a, const FpNum& b) { // neither is a NaN
    if (a.cls == FC_ZERO && b.cls == FC_ZERO) return false;
    bool an = a.neg && a.cls != FC_ZERO, bn = b.neg && b.cls != FC_ZERO;
    if (an != bn) return an;
    int32_t ea = a.cls == FC_ZERO ? -100000 : a.cls == FC_INF ? 100000 : a.e;
    int32_t eb = b.cls == FC_ZERO ? -100000 : b.cls == FC_INF ? 100000 : b.e;
    uint64_t ma = a.cls == FC_NUM ? a.m : 0ULL, mb = b.cls == FC_NUM ? b.m : 0ULL;
    bool lt = ea != eb ? ea < eb : ma < mb, gt = ea != eb ? ea > eb : ma > mb;
    return an ? gt : lt;
}
static uint64_t fp_minmax(uint64_t a, uint64_t b, uint32_t sz, bool min, bool number, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (number && x.cls == FC_QNAN && !y.nan()) { x = y; a = b; }
    else if (number && y.cls == FC_QNAN && !x.nan()) { y = x; b = a; }
    if (x.nan() || y.nan()) return fp_pick_nan(x, a, y, b, sz, env);
    bool first = min ? fp_less(x, y) : fp_less(y, x);
    if (x.cls == FC_ZERO && y.cls == FC_ZERO) first = x.neg == min;
    const FpNum& r = first ? x : y;
    return r.cls == FC_ZERO ? (r.neg ? fp_sign(sz) : 0ULL) : first ? a : b;
}
// -1 less, 0 equal, 1 greater, 2 unordered.
static int32_t fp_cmp(uint64_t a, uint64_t b, uint32_t sz, bool signal, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env), y = fp_unpack(b, sz, env);
    if (x.nan() || y.nan()) {
        if (signal || x.cls == FC_SNAN || y.cls == FC_SNAN) env.flags |= FP_IOC;
        return 2;
    }
    return fp_less(x, y) ? -1 : fp_less(y, x) ? 1 : 0;
}
static bool fp_test(uint32_t kind, uint64_t a, uint64_t b, uint32_t sz, FpEnv& env) { // 0 eq, 1 ge, 2 gt
    int32_t c = fp_cmp(a, b, sz, kind != 0u, env);
    return kind == 0u ? c == 0 : kind == 1u ? c == 0 || c == 1 : c == 1;
}

// |x| * 2^scale as an integer; *over if it does not fit in 64 bits.
static uint64_t fp_magnitude(const FpNum& x, int32_t scale, uint32_t rm, bool* inexact, bool* over) {
    int32_t s = 63 - (x.e + scale);
    *inexact = false;
    *over = s < 0;
    if (s <= 0) return x.m;
    uint64_t q = s < 64 ? x.m >> s : 0ULL;
    bool half = s <= 64 && ((x.m >> (s - 1)) & 1ULL);
    bool rest = s > 64 || (x.m & ((1ULL << (s - 1)) - 1ULL)) != 0ULL;
    *inexact = half || rest;
    bool up = rm == RM_N ? half && (rest || (q & 1ULL)) : rm == RM_AWAY ? half
            : rm == RM_P ? *inexact && !x.neg : rm == RM_M ? *inexact && x.neg : false;
    return q + (up ? 1ULL : 0ULL); // s > 0, so q < 2^63
}
static uint64_t fp_from_mag(bool neg, uint64_t m, int32_t scale, uint32_t sz, uint32_t rm, FpEnv& env) {
    if (m == 0ULL) return neg ? fp_sign(sz) : 0ULL;
    uint32_t lz = clz64(m);
    return fp_round(neg, 63 - static_cast<int32_t>(lz) + scale, m << lz, false, sz, rm, env);
}
// FRINT*. bits is 32 or 64 for FRINT32 and FRINT64, else 0.
static uint64_t fp_rint_to(uint64_t a, uint32_t sz, uint32_t rm, bool exact, uint32_t bits, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env);
    if (bits != 0u && (x.nan() || x.cls == FC_INF)) {
        env.flags |= FP_IOC;
        return fp_from_mag(true, 1ULL << (bits - 1u), 0, sz, RM_N, env);
    }
    if (x.nan()) return fp_pick_nan(x, a, x, a, sz, env);
    if (x.cls != FC_NUM) return x.cls == FC_INF ? a : x.neg ? fp_sign(sz) : 0ULL;
    bool inexact, over;
    uint64_t m = fp_magnitude(x, 0, rm, &inexact, &over);
    if (bits != 0u && (over || m > (1ULL << (bits - 1u)) - (x.neg ? 0ULL : 1ULL))) {
        env.flags |= FP_IOC;
        return fp_from_mag(true, 1ULL << (bits - 1u), 0, sz, RM_N, env);
    }
    if (over) return a;
    if (inexact && exact) env.flags |= FP_IXC;
    return fp_from_mag(x.neg, m, 0, sz, RM_N, env);
}
static uint64_t fp_to_fixed(uint64_t a, uint32_t sz, uint32_t isz, bool uns, int32_t fbits, uint32_t rm, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env);
    const uint32_t w = 8u << isz;
    const uint64_t mask = ~0ULL >> (64u - w);
    if (x.nan()) { env.flags |= FP_IOC; return 0; }
    if (x.cls == FC_ZERO) return 0;
    bool inexact = false, over = true;
    uint64_t m = x.cls == FC_INF ? 0ULL : fp_magnitude(x, fbits, rm, &inexact, &over);
    uint64_t lim = uns ? (x.neg ? 0ULL : mask) : (mask >> 1) + (x.neg ? 1ULL : 0ULL);
    if (over || m > lim) { env.flags |= FP_IOC; m = lim; }
    else if (inexact) env.flags |= FP_IXC;
    return (x.neg ? 0ULL - m : m) & mask;
}
static uint64_t fp_from_int(uint64_t v, bool uns, int32_t fbits, uint32_t sz, FpEnv& env) { // v is extended to 64 bits
    bool neg = !uns && (v >> 63);
    return fp_from_mag(neg, neg ? 0ULL - v : v, -fbits, sz, env.rm, env);
}
static uint64_t fp_convert_nan(uint64_t a, uint32_t from, uint32_t to, FpEnv& env) {
    if (env.dn) return fp_defnan(to);
    uint32_t ff = fp_fbits(from), ft = fp_fbits(to);
    uint64_t frac = a & ((1ULL << ff) - 1ULL);
    frac = ft >= ff ? frac << (ft - ff) : frac >> (ff - ft);
    return fp_defnan(to) | frac | ((a & fp_sign(from)) ? fp_sign(to) : 0ULL);
}
static uint64_t fp_convert(uint64_t a, uint32_t from, uint32_t to, uint32_t rm, FpEnv& env) {
    bool fz16 = env.fz16;
    env.fz16 = false; // FZ16 does not apply to conversions between formats
    FpNum x = fp_unpack(a, from, env);
    uint64_t r;
    if (x.nan()) {
        if (x.cls == FC_SNAN) env.flags |= FP_IOC;
        r = fp_convert_nan(a, from, to, env);
    } else if (x.cls != FC_NUM) {
        r = x.cls == FC_INF ? fp_inf(x.neg, to) : x.neg ? fp_sign(to) : 0ULL;
    } else {
        r = fp_round(x.neg, x.e, x.m, false, to, rm, env);
    }
    env.fz16 = fz16;
    return r;
}
static uint64_t fp_soft_estimate(uint64_t a, uint32_t sz, bool rsqrt, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env);
    if (x.nan()) return fp_pick_nan(x, a, x, a, sz, env);
    if (x.cls == FC_ZERO) { env.flags |= FP_DZC; return fp_inf(x.neg, sz); }
    if (rsqrt) return x.neg ? fp_invalid(sz, env) : fp_estimate(a, sz, true);
    const int32_t bias = (1 << (fp_ebits(sz) - 1u)) - 1;
    if (x.cls == FC_NUM && x.e < -bias - 1) { // the reciprocal overflows
        env.flags |= FP_OFC | FP_IXC;
        bool to_inf = env.rm == RM_N || (env.rm == RM_P && !x.neg) || (env.rm == RM_M && x.neg);
        return fp_inf(x.neg, sz) - (to_inf ? 0ULL : 1ULL);
    }
    if (x.cls == FC_NUM && x.e >= bias - 1 && (sz == 1u ? env.fz16 : env.fz)) { // and here it is subnormal
        env.flags |= FP_UFC;
        return x.neg ? fp_sign(sz) : 0ULL;
    }
    return fp_estimate(a, sz, false);
}
static uint64_t fp_recpx(uint64_t a, uint32_t sz, FpEnv& env) {
    FpNum x = fp_unpack(a, sz, env);
    if (x.nan()) return fp_pick_nan(x, a, x, a, sz, env);
    const uint64_t em = fp_inf(false, sz);
    return (a & fp_sign(sz)) | ((a & em) ? (~a & em) : em - (1ULL << fp_fbits(sz)));
}

// BFDOT and BFMMLA: r + (a0 * b0 + a1 * b1). Every step rounds to odd, flushes
// subnormals and returns the default NaN; FPCR and FPSR are not involved.
static uint64_t fp_bfdot(uint64_t r, uint32_t a, uint32_t b) {
    FpEnv env(RM_BF, true, true, true);
    uint64_t p[2];
    for (uint32_t i = 0; i < 2u; i++)
        p[i] = fp_mul(static_cast<uint64_t>((a >> (16u * i)) & 0xffffu) << 16, static_cast<uint64_t>((b >> (16u * i)) & 0xffffu) << 16, 2, false, env);
    return fp_add(r, fp_add(p[0], p[1], 2, env), 2, env);
}

// Element i of register r as it was before the instruction.
const uint64_t* soft_vd; // previous value of Vd
uint32_t soft_rd;
inline uint64_t elem(uint32_t r, uint32_t sz, uint32_t i) const {
    const uint64_t* v = r == soft_rd ? soft_vd : cpu->v[r];
    uint32_t bits = 8u << sz, per = 8u >> sz;
    return sz == 3u ? v[i] : (v[i / per] >> ((i % per) * bits)) & ((1ULL << bits) - 1ULL);
}

inline uint64_t fp_dyadic(uint32_t op, uint64_t a, uint64_t b, uint32_t sz, FpEnv& env) const {
    switch (op) { // as in scalar "two source"
        case 0: return fp_mul(a, b, sz, false, env);
        case 1: return fp_div(a, b, sz, env);
        case 2: return fp_add(a, b, sz, env);
        case 3: return fp_sub(a, b, sz, env);
        case 4: return fp_minmax(a, b, sz, false, false, env);
        case 5: return fp_minmax(a, b, sz, true, false, env);
        case 6: return fp_minmax(a, b, sz, false, true, env);
        case 7: return fp_minmax(a, b, sz, true, true, env);
        default: return fp_mul(a, b, sz, false, env) ^ fp_sign(sz); // FNMUL
    }
}

bool soft_scalar(uint32_t ins, uint32_t old_nzcv, FpEnv& env, Lanes& o, bool* wrote) {
    const uint32_t rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u, rd = ins & 31u, ftype = (ins >> 22) & 3u;
    const uint32_t sz = ftype == 3u ? 1u : ftype == 1u ? 3u : 2u;
    const uint32_t isz = (ins >> 31) ? 3u : 2u;
    const uint64_t a = elem(rn, sz, 0);
    if ((ins & 0x5f000000u) == 0x1f000000u) { // FMADD, FMSUB, FNMADD, FNMSUB
        if (ftype == 2u) return false;
        const uint64_t s = fp_sign(sz);
        const bool o0 = (ins >> 15) & 1u, o1 = (ins >> 21) & 1u;
        o.v[0] = fp_muladd(elem((ins >> 10) & 31u, sz, 0) ^ (o1 ? s : 0ULL), a ^ (o0 != o1 ? s : 0ULL), elem(rm, sz, 0), sz, sz, env);
        return true;
    }
    if ((ins >> 29) & 1u) return false;
    const bool fixed = !((ins >> 21) & 1u);
    if (fixed || (ins & 0xfc00u) == 0u) { // conversions with general registers
        if (ftype == 2u) return false;
        const uint32_t opcode = (ins >> 16) & 7u, rmode = (ins >> 19) & 3u;
        const int32_t fbits = fixed ? 64 - static_cast<int32_t>((ins >> 10) & 63u) : 0;
        if (opcode == 2u || opcode == 3u) { // SCVTF, UCVTF
            if (rmode != 0u) return false;
            uint64_t v = getX(cpu, rn);
            if (isz == 2u) v = opcode == 2u ? static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(v))) : static_cast<uint32_t>(v);
            o.v[0] = fp_from_int(v, opcode == 3u, fbits, sz, env);
            return true;
        }
        if (opcode < 2u || (!fixed && (opcode & 6u) == 4u && rmode == 0u)) { // FCVT*
            *wrote = false;
            setX(cpu, rd, fp_to_fixed(a, sz, isz, opcode & 1u, fbits, opcode >= 4u ? static_cast<uint32_t>(RM_AWAY) : rmode, env));
            return true;
        }
        return false; // FMOV, FJCVTZS
    }
    if ((ins >> 31) != 0u) return false;
    const uint32_t kind = (ins >> 10) & 3u;
    if ((ins & 0x7c00u) == 0x4000u) { // one source
        const uint32_t opc = (ins >> 15) & 63u;
        if (ftype == 2u) return false;
        switch (opc) {
            case 3: o.v[0] = fp_root(a, sz, env); return true;
            case 4: case 5: case 7: {
                uint32_t to = opc == 4u ? 2u : opc == 5u ? 3u : 1u;
                o.v[0] = fp_convert(a, sz, to, env.rm, env);
                return true;
            }
            case 6: if (sz != 3u) return false; o.v[0] = fp_convert(a, 2, SZ_BF, env.rm, env); return true; // BFCVT
            case 8: case 9: case 10: case 11: o.v[0] = fp_rint_to(a, sz, opc - 8u, false, 0, env); return true;
            case 12: o.v[0] = fp_rint_to(a, sz, RM_AWAY, false, 0, env); return true;
            case 14: case 15: o.v[0] = fp_rint_to(a, sz, env.rm, opc == 14u, 0, env); return true;
            case 16: case 17: case 18: case 19:
                if (sz == 1u) return false;
                o.v[0] = fp_rint_to(a, sz, (opc & 1u) ? env.rm : static_cast<uint32_t>(RM_Z), true, opc >= 18u ? 64 : 32, env);
                return true;
            default: return false;
        }
    }
    if (ftype == 2u) return false;
    if ((ins & 0xfc07u) == 0x2000u || kind == 1u) { // FCMP, FCMPE, FCCMP, FCCMPE
        const bool cmp = kind == 0u;
        *wrote = false;
        nzcv = old_nzcv;
        if (!cmp && !cond((ins >> 12) & 15u)) { nzcv = (ins & 15u) << 28; return true; }
        int32_t c = fp_cmp(a, cmp && ((ins >> 3) & 1u) ? 0ULL : elem(rm, sz, 0), sz, (ins >> 4) & 1u, env);
        nzcv = ((0x30206080u >> (8 * (c + 1))) & 0xffu) << 24; // less, equal, greater, unordered
        return true;
    }
    if (kind == 2u && ((ins >> 12) & 15u) <= 8u) {
        o.v[0] = fp_dyadic((ins >> 12) & 15u, a, elem(rm, sz, 0), sz, env);
        return true;
    }
    return false; // FCSEL, FMOV
}

// Lanes of the "three same" encodings; op is bits 15:11, k is U:a.
bool soft_3same(uint32_t rd, uint32_t rn, uint32_t rm, uint32_t op, uint32_t k, uint32_t sz, uint32_t n, FpEnv& env, Lanes& o) {
    const bool pair = (k & 2u) && (op == 0x18u || op == 0x1eu || (op == 0x1au && k == 2u));
    const uint64_t s = fp_sign(sz);
    for (uint32_t i = 0; i < n; i++) {
        uint64_t a, b, r;
        if (pair) {
            uint32_t v = i < n / 2u ? rn : rm, j = (i % (n / 2u)) * 2u;
            a = elem(v, sz, j); b = elem(v, sz, j + 1u);
        } else { a = elem(rn, sz, i); b = elem(rm, sz, i); }
        switch (op) {
            case 0x18: r = fp_dyadic(6u + (k & 1u), a, b, sz, env); break;
            case 0x19: if (k > 1u) return false; r = fp_muladd(elem(rd, sz, i), k ? a ^ s : a, b, sz, sz, env); break;
            case 0x1a: r = (k & 1u) ? fp_sub(a, b, sz, env) : fp_add(a, b, sz, env); if (k == 3u) r &= ~s; break;
            case 0x1b: if (k & 1u) return false; r = fp_mul(a, b, sz, k == 0u, env); break;
            case 0x1c: if (k == 1u) return false; r = fp_test(k ? k - 1u : 0u, a, b, sz, env) ? ~0ULL : 0ULL; break;
            case 0x1d: if (k < 2u) return false; r = fp_test(k - 1u, a & ~s, b & ~s, sz, env) ? ~0ULL : 0ULL; break;
            case 0x1e: r = fp_dyadic(4u + (k & 1u), a, b, sz, env); break;
            case 0x1f: if (k == 3u) return false; r = k == 2u ? fp_div(a, b, sz, env) : fp_step(a, b, sz, k == 1u, env); break;
            default: return false;
        }
        o.set(sz, i, r);
    }
    return true;
}

// Two-register miscellaneous; op is U:a:bits 16:12 as in ext_2misc.
bool soft_2misc(uint32_t rn, uint32_t op, uint32_t sz, uint32_t n, FpEnv& env, Lanes& o) {
    const uint32_t dir = ((op >> 5) & 1u) | ((op & 1u) << 1); // N, P, M, Z
    for (uint32_t i = 0; i < n; i++) {
        uint64_t a = elem(rn, sz, i), r;
        bool uns = (op & 0x40u) != 0u;
        switch (op) {
            case 0x2c: r = fp_test(2, a, 0, sz, env) ? ~0ULL : 0ULL; break;
            case 0x6c: r = fp_test(1, a, 0, sz, env) ? ~0ULL : 0ULL; break;
            case 0x2d: r = fp_test(0, a, 0, sz, env) ? ~0ULL : 0ULL; break;
            case 0x6d: r = fp_test(1, 0, a, sz, env) ? ~0ULL : 0ULL; break;
            case 0x2e: r = fp_test(2, 0, a, sz, env) ? ~0ULL : 0ULL; break;
            case 0x18: case 0x19: case 0x38: case 0x39: r = fp_rint_to(a, sz, dir, false, 0, env); break;
            case 0x58: r = fp_rint_to(a, sz, RM_AWAY, false, 0, env); break;
            case 0x59: case 0x79: r = fp_rint_to(a, sz, env.rm, op == 0x59u, 0, env); break;
            case 0x1e: case 0x5e: case 0x1f: case 0x5f:
                if (sz == 1u) return false;
                r = fp_rint_to(a, sz, uns ? env.rm : static_cast<uint32_t>(RM_Z), true, (op & 1u) ? 64 : 32, env); break;
            case 0x7f: r = fp_root(a, sz, env); break;
            case 0x1a: case 0x5a: case 0x1b: case 0x5b: case 0x3a: case 0x7a: case 0x3b: case 0x7b:
                r = fp_to_fixed(a, sz, sz, uns, 0, dir, env); break;
            case 0x1c: case 0x5c: r = fp_to_fixed(a, sz, sz, uns, 0, RM_AWAY, env); break;
            case 0x1d: case 0x5d: r = fp_from_int(uns ? a : static_cast<uint64_t>(sx(a, sz)), uns, 0, sz, env); break;
            case 0x3d: r = fp_soft_estimate(a, sz, false, env); break;
            case 0x7d: r = fp_soft_estimate(a, sz, true, env); break;
            case 0x3f: r = fp_recpx(a, sz, env); break;
            default: return false;
        }
        o.set(sz, i, r);
    }
    return true;
}

void soft_fcmla(uint32_t rd, uint32_t rn, uint64_t mr, uint64_t mi, uint32_t rot, uint32_t sz, uint32_t p, FpEnv& env, Lanes& o) {
    const uint64_t s = fp_sign(sz), n = elem(rn, sz, 2u * p + (rot & 1u));
    uint64_t xr = (rot & 1u) ? mi : mr, xi = (rot & 1u) ? mr : mi;
    if (rot == 1u || rot == 2u) xr ^= s;
    if (rot >= 2u) xi ^= s;
    o.set(sz, 2u * p, fp_muladd(elem(rd, sz, 2u * p), n, xr, sz, sz, env));
    o.set(sz, 2u * p + 1u, fp_muladd(elem(rd, sz, 2u * p + 1u), n, xi, sz, sz, env));
}

bool soft_vector(uint32_t ins, FpEnv& env, Lanes& o) {
    const uint32_t rd = ins & 31u, rn = (ins >> 5) & 31u, rm = (ins >> 16) & 31u, size = (ins >> 22) & 3u;
    const bool q = (ins >> 30) & 1u, u = (ins >> 29) & 1u, scalar = (ins >> 28) & 1u;
    const uint32_t bytes = q ? 16u : 8u, k = (u ? 2u : 0u) | (size >> 1), key = ins & 0x0fffffffu;
    if (scalar && !q) return false;

    if ((key & 0x0f200400u) == 0x0e200400u) { // three same
        const uint32_t op = (ins >> 11) & 31u;
        if (!scalar && !(size & 1u) && op == (u ? 0x19u : 0x1du)) { // FMLAL, FMLSL
            const uint32_t cnt = bytes / 4u, base = u ? cnt : 0u;
            for (uint32_t i = 0; i < cnt; i++)
                o.set(2, i, fp_muladd(elem(rd, 2, i), elem(rn, 1, base + i) ^ (size ? 0x8000ULL : 0ULL), elem(rm, 1, base + i), 2, 1, env));
            return true;
        }
        const uint32_t sz = 2u | (size & 1u);
        return op >= 0x18u && soft_3same(rd, rn, rm, op, k, sz, scalar ? 1u : bytes >> sz, env, o);
    }
    if ((key & 0x0f60c400u) == 0x0e400400u) return soft_3same(rd, rn, rm, 0x18u | ((ins >> 11) & 7u), k, 1, scalar ? 1u : bytes / 2u, env, o);
    const bool half = (key & 0x0f7e0c00u) == 0x0e780800u;
    if (half || (key & 0x0f3e0c00u) == 0x0e200800u) {
        const uint32_t op = (ins >> 12) & 31u, sz = half ? 1u : 2u | (size & 1u);
        if (!half && (op == 0x16u || op == 0x17u)) { // between formats
            if (op == 0x16u && u && size == 1u) { // FCVTXN
                if (q && !scalar) o.v[0] = soft_vd[0];
                const uint32_t cnt = scalar ? 1u : 2u;
                for (uint32_t i = 0; i < cnt; i++) o.set(2, i + (q && !scalar ? 2u : 0u), fp_convert(elem(rn, 3, i), 3, 2, RM_ODD, env));
                return true;
            }
            const bool bf = op == 0x16u && size == 2u;
            if (scalar || u || (size > 1u && !bf)) return false;
            const uint32_t lo = bf || size == 0u ? 1u : 2u, cnt = 8u >> lo, up = q ? cnt : 0u;
            if (op == 0x16u && q) o.v[0] = soft_vd[0];
            for (uint32_t i = 0; i < cnt; i++) {
                if (op == 0x17u) o.set(lo + 1u, i, fp_convert(elem(rn, lo, i + up), lo, lo + 1u, env.rm, env));
                else o.set(lo, i + up, fp_convert(elem(rn, lo + 1u, i), lo + 1u, bf ? static_cast<uint32_t>(SZ_BF) : lo, env.rm, env));
            }
            return true;
        }
        if (op == 0x1cu && size >= 2u) return false; // URECPE, URSQRTE
        return op >= 0x0cu && soft_2misc(rn, op | ((size & 2u) ? 0x20u : 0u) | (u ? 0x40u : 0u), sz, scalar ? 1u : bytes >> sz, env, o);
    }
    if ((key & 0x0f3e0c00u) == 0x0e300800u) { // across lanes, scalar pairwise
        const uint32_t op = (ins >> 12) & 31u, sz = u ? 2u | (size & 1u) : 1u;
        if (op != 0x0cu && op != 0x0du && op != 0x0fu) return false;
        const uint32_t dy = op == 0x0du ? 2u : (op == 0x0cu ? 6u : 4u) + (size >> 1);
        uint64_t t[8];
        uint32_t n = scalar ? 2u : bytes >> sz;
        for (uint32_t i = 0; i < n; i++) t[i] = elem(rn, sz, i);
        for (; n > 1u; n /= 2u)
            for (uint32_t i = 0; i < n / 2u; i++) t[i] = fp_dyadic(dy, t[2u * i], t[2u * i + 1u], sz, env);
        o.set(sz, 0, t[0]);
        return true;
    }
    if (!scalar && u && (key & 0x0f208400u) == 0x0e008400u) { // three same, extra
        const uint32_t op = (ins >> 11) & 15u;
        if (op == 0xfu && size == 1u) { // BFDOT
            for (uint32_t i = 0; i < bytes / 4u; i++) o.set(2, i, fp_bfdot(elem(rd, 2, i), static_cast<uint32_t>(elem(rn, 2, i)), static_cast<uint32_t>(elem(rm, 2, i))));
            return true;
        }
        if (op == 0xfu && size == 3u) { // BFMLALB, BFMLALT
            for (uint32_t i = 0; i < 4u; i++)
                o.set(2, i, fp_muladd(elem(rd, 2, i), elem(rn, 1, 2u * i + (q ? 1u : 0u)), elem(rm, 1, 2u * i + (q ? 1u : 0u)), 2, SZ_BF, env));
            return true;
        }
        if (op == 0xdu && size == 1u && q) { // BFMMLA
            for (uint32_t i = 0; i < 4u; i++) {
                const uint64_t n = elem(rn, 3, i >> 1), m = elem(rm, 3, i & 1u);
                uint64_t sum = fp_bfdot(elem(rd, 2, i), static_cast<uint32_t>(n), static_cast<uint32_t>(m));
                o.set(2, i, fp_bfdot(sum, static_cast<uint32_t>(n >> 32), static_cast<uint32_t>(m >> 32)));
            }
            return true;
        }
        if (size == 0u || op < 8u) return false;
        for (uint32_t p = 0; p < (bytes >> size) / 2u; p++) {
            uint64_t mr = elem(rm, size, 2u * p), mi = elem(rm, size, 2u * p + 1u);
            if (op < 0xcu) { soft_fcmla(rd, rn, mr, mi, op & 3u, size, p, env, o); continue; }
            if (op & 1u) return false;
            if (op & 2u) mr ^= fp_sign(size); else mi ^= fp_sign(size); // FCADD
            o.set(size, 2u * p, fp_add(elem(rn, size, 2u * p), mi, size, env));
            o.set(size, 2u * p + 1u, fp_add(elem(rn, size, 2u * p + 1u), mr, size, env));
        }
        return true;
    }
    if ((key & 0x0f800400u) == 0x0f000400u) { // fixed-point conversions
        const uint32_t op = (ins >> 11) & 31u, immhb = (ins >> 16) & 127u;
        if ((op != 0x1cu && op != 0x1fu) || immhb < 16u) return false;
        const uint32_t sz = 31u - clz32(immhb >> 3);
        const int32_t fbits = static_cast<int32_t>((16u << sz) - immhb);
        for (uint32_t i = 0; i < (scalar ? 1u : bytes >> sz); i++) {
            uint64_t a = elem(rn, sz, i);
            o.set(sz, i, op == 0x1fu ? fp_to_fixed(a, sz, sz, u, fbits, RM_Z, env)
                                     : fp_from_int(u ? a : static_cast<uint64_t>(sx(a, sz)), u, fbits, sz, env));
        }
        return true;
    }
    if ((key & 0x0f000400u) == 0x0f000000u) { // by element
        const uint32_t op = (ins >> 12) & 15u, H = (ins >> 11) & 1u, L = (ins >> 21) & 1u, M = (ins >> 20) & 1u, rm4 = rm & 15u;
        if (!scalar && u && (op & 9u) == 1u && (size == 1u || size == 2u)) { // FCMLA
            const uint32_t idx = size == 1u ? H * 2u + L : H;
            for (uint32_t p = 0; p < (bytes >> size) / 2u; p++)
                soft_fcmla(rd, rn, elem(rm, size, 2u * idx), elem(rm, size, 2u * idx + 1u), (op >> 1) & 3u, size, p, env, o);
            return true;
        }
        if (!scalar && size == 2u && (op == (u ? 0x8u : 0x0u) || op == (u ? 0xcu : 0x4u))) { // FMLAL, FMLSL
            const uint32_t cnt = bytes / 4u;
            const uint64_t m = elem(rm4, 1, H * 4u + L * 2u + M);
            for (uint32_t i = 0; i < cnt; i++)
                o.set(2, i, fp_muladd(elem(rd, 2, i), elem(rn, 1, i + (u ? cnt : 0u)) ^ ((op & 4u) ? 0x8000ULL : 0ULL), m, 2, 1, env));
            return true;
        }
        if (!scalar && !u && op == 0xfu && (size == 1u || size == 3u)) { // BFDOT, BFMLALB, BFMLALT
            if (size == 1u) {
                const uint32_t m = static_cast<uint32_t>(elem(rm, 2, H * 2u + L));
                for (uint32_t i = 0; i < bytes / 4u; i++) o.set(2, i, fp_bfdot(elem(rd, 2, i), static_cast<uint32_t>(elem(rn, 2, i)), m));
                return true;
            }
            const uint64_t m = elem(rm4, 1, H * 4u + L * 2u + M);
            for (uint32_t i = 0; i < 4u; i++) o.set(2, i, fp_muladd(elem(rd, 2, i), elem(rn, 1, 2u * i + (q ? 1u : 0u)), m, 2, SZ_BF, env));
            return true;
        }
        if ((op != 1u && op != 5u && op != 9u) || size == 1u || (u && op != 9u)) return false;
        const uint32_t sz = size == 0u ? 1u : size;
        const uint64_t m = sz == 1u ? elem(rm4, 1, H * 4u + L * 2u + M) : elem(rm, sz, sz == 2u ? H * 2u + L : H);
        for (uint32_t i = 0; i < (scalar ? 1u : bytes >> sz); i++) {
            uint64_t a = elem(rn, sz, i);
            o.set(sz, i, op == 9u ? fp_mul(a, m, sz, u, env) : fp_muladd(elem(rd, sz, i), op == 5u ? a ^ fp_sign(sz) : a, m, sz, sz, env));
        }
        return true;
    }
    return false;
}

// Redoes ins from the registers it started with. False if it is not an FP operation.
bool softFP(uint32_t ins, const uint64_t* old_vd, uint32_t old_nzcv) {
    const uint32_t cr = cpu->fpcr;
    FpEnv env((cr >> 22) & 3u, ((cr >> 24) & 1u) != 0u, ((cr >> 19) & 1u) != 0u, ((cr >> 25) & 1u) != 0u);
    soft_vd = old_vd;
    soft_rd = ins & 31u;
    Lanes o;
    bool wrote = true;
    const bool sc = ((ins >> 28) & 1u) && !((ins >> 30) & 1u);
    if (!(sc ? soft_scalar(ins, old_nzcv, env, o, &wrote) : (ins >> 31) == 0u && soft_vector(ins, env, o))) return false;
    if (wrote) put(soft_rd, o);
    cpu->fpsr |= env.flags;
    return true;
}
