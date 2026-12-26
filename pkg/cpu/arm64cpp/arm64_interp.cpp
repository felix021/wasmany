// Freestanding C++ ARM64 Tier-1 Interpreter for WasmAny.
// Compiles cleanly both as:
//   1. WebAssembly 32-bit freestanding module (clang++ --target=wasm32 -O3 -nostdlib)
//      importing Go's linear memory with ZERO static .data/.bss segments.
//   2. Native 64-bit cgo library (-O3) for CLI & lockstep differential testing.

#include "arm64_abi.h"
#include "arm64_ic.h"

#if !defined(__wasm__)
#include <atomic>
#endif

// Fused and separate operations are chosen explicitly.
#if defined(__clang__)
#pragma clang fp contract(off)
#elif defined(__GNUC__)
#pragma GCC optimize("fp-contract=off")
#endif

#if defined(__wasm__)
// 128-bit helpers clang calls on wasm32; -nostdlib leaves out compiler-rt.
extern "C" {
typedef unsigned __int128 wa_u128;
wa_u128 __ashlti3(wa_u128 v, int n) {
    uint64_t w[2];
    __builtin_memcpy(w, &v, 16);
    if (n >= 64) { w[1] = w[0] << (n & 63); w[0] = 0; }
    else if (n != 0) { w[1] = (w[1] << n) | (w[0] >> (64 - n)); w[0] <<= n; }
    __builtin_memcpy(&v, w, 16);
    return v;
}
wa_u128 __lshrti3(wa_u128 v, int n) {
    uint64_t w[2];
    __builtin_memcpy(w, &v, 16);
    if (n >= 64) { w[0] = w[1] >> (n & 63); w[1] = 0; }
    else if (n != 0) { w[0] = (w[0] >> n) | (w[1] << (64 - n)); w[1] >>= n; }
    __builtin_memcpy(&v, w, 16);
    return v;
}
wa_u128 __ashrti3(wa_u128 v, int n) {
    uint64_t w[2];
    __builtin_memcpy(w, &v, 16);
    int64_t hi = static_cast<int64_t>(w[1]);
    if (n >= 64) { w[0] = static_cast<uint64_t>(hi >> (n & 63)); w[1] = static_cast<uint64_t>(hi >> 63); }
    else if (n != 0) { w[0] = (w[0] >> n) | (w[1] << (64 - n)); w[1] = static_cast<uint64_t>(hi >> n); }
    __builtin_memcpy(&v, w, 16);
    return v;
}
wa_u128 __multi3(wa_u128 x, wa_u128 y) {
    uint64_t a[2], b[2], r[2];
    __builtin_memcpy(a, &x, 16);
    __builtin_memcpy(b, &y, 16);
    uint64_t a0 = a[0] & 0xffffffffULL, a1 = a[0] >> 32, b0 = b[0] & 0xffffffffULL, b1 = b[0] >> 32;
    uint64_t t = a0 * b0, k = t >> 32;
    uint64_t m = a1 * b0 + k, l = a0 * b1 + (m & 0xffffffffULL);
    r[0] = (l << 32) | (t & 0xffffffffULL);
    r[1] = a1 * b1 + (m >> 32) + (l >> 32) + a[0] * b[1] + a[1] * b[0];
    wa_u128 v;
    __builtin_memcpy(&v, r, 16);
    return v;
}
}
#endif

namespace {

static inline uint8_t* ptr_from_u64(uint64_t p) {
    return reinterpret_cast<uint8_t*>(static_cast<uintptr_t>(p));
}

// Unaligned little-endian loads/stores (safe on wasm32, x86_64, arm64).
static inline uint16_t ld16_le(const uint8_t* p) {
    uint16_t v;
    __builtin_memcpy(&v, p, 2);
    return v;
}
static inline uint32_t ld32_le(const uint8_t* p) {
    uint32_t v;
    __builtin_memcpy(&v, p, 4);
    return v;
}
static inline uint64_t ld64_le(const uint8_t* p) {
    uint64_t v;
    __builtin_memcpy(&v, p, 8);
    return v;
}
static inline void st16_le(uint8_t* p, uint16_t v) {
    __builtin_memcpy(p, &v, 2);
}
static inline void st32_le(uint8_t* p, uint32_t v) {
    __builtin_memcpy(p, &v, 4);
}
static inline void st64_le(uint8_t* p, uint64_t v) {
    __builtin_memcpy(p, &v, 8);
}

static inline uint64_t f64_to_bits(double d) {
    uint64_t b;
    __builtin_memcpy(&b, &d, 8);
    return b;
}
static inline double bits_to_f64(uint64_t b) {
    double d;
    __builtin_memcpy(&d, &b, 8);
    return d;
}
static inline uint32_t f32_to_bits(float f) {
    uint32_t b;
    __builtin_memcpy(&b, &f, 4);
    return b;
}
static inline float bits_to_f32(uint32_t b) {
    float f;
    __builtin_memcpy(&f, &b, 4);
    return f;
}

static inline bool is_nan_f64(double d) { return d != d; }

// Freestanding IEEE-754 helpers (compile to single Wasm ops on wasm32, zero libm).
static inline double fp_abs(double d) { return __builtin_fabs(d); }
static inline double fp_sqrt(double d) { return __builtin_sqrt(d); }
static inline double fp_ceil(double d) { return __builtin_ceil(d); }
static inline double fp_floor(double d) { return __builtin_floor(d); }
static inline double fp_trunc(double d) { return __builtin_trunc(d); }
static inline double fp_rint(double d) { return __builtin_rint(d); }

// Round half away from zero (matches Go math.Round / ARM64 FRINTA).
static inline double fp_round_away(double d) {
    if (is_nan_f64(d)) return d;
    uint64_t bits = f64_to_bits(d);
    uint64_t exp = (bits >> 52) & 0x7ffu;
    if (exp >= 1023 + 52) return d; // already integer or inf
    double a = fp_abs(d);
    double r = fp_floor(a);
    if (a - r >= 0.5) r += 1.0; // a + 0.5 would round up just below one half
    return (bits >> 63) ? -r : r;
}

static inline double fp_quiet_nan_f64(double x) {
    return bits_to_f64(f64_to_bits(x) | 0x0008000000000000ULL);
}
static inline bool is_snan_f64(double x) {
    uint64_t b = f64_to_bits(x);
    return ((b >> 52) & 0x7ffULL) == 0x7ffULL && (b & 0x000fffffffffffffULL) != 0ULL && (b & 0x0008000000000000ULL) == 0ULL;
}
static inline double fp_nan2_f64(double a, double b) {
    if (is_snan_f64(a)) return fp_quiet_nan_f64(a);
    if (is_snan_f64(b)) return fp_quiet_nan_f64(b);
    if (is_nan_f64(a)) return a;
    return b;
}

static inline double fp_max(double a, double b) {
    if (is_nan_f64(a) || is_nan_f64(b)) return fp_nan2_f64(a, b);
    if (a == 0.0 && b == 0.0) {
        return ((f64_to_bits(a) & f64_to_bits(b)) >> 63) ? -0.0 : 0.0;
    }
    return a > b ? a : b;
}

static inline double fp_min(double a, double b) {
    if (is_nan_f64(a) || is_nan_f64(b)) return fp_nan2_f64(a, b);
    if (a == 0.0 && b == 0.0) {
        return ((f64_to_bits(a) | f64_to_bits(b)) >> 63) ? -0.0 : 0.0;
    }
    return a < b ? a : b;
}

// maxNum/minNum (FMAXNM/FMINNM): a quiet NaN loses against a number.
static inline double fp_maxnm(double a, double b) {
    if (is_nan_f64(a)) return is_nan_f64(b) ? fp_nan2_f64(a, b) : b;
    if (is_nan_f64(b)) return a;
    return fp_max(a, b);
}
static inline double fp_minnm(double a, double b) {
    if (is_nan_f64(a)) return is_nan_f64(b) ? fp_nan2_f64(a, b) : b;
    if (is_nan_f64(b)) return a;
    return fp_min(a, b);
}

// Correctly rounded a * b + c without libm: the exact 106-bit product and the
// addend are aligned in 128-bit integers and rounded once, to nearest even.
static double fp_fma64(double a, double b, double c) {
    uint64_t ua = f64_to_bits(a), ub = f64_to_bits(b), uc = f64_to_bits(c);
    uint32_t ea = (ua >> 52) & 0x7ffu, eb = (ub >> 52) & 0x7ffu, ec = (uc >> 52) & 0x7ffu;
    if (ea == 0x7ffu || eb == 0x7ffu || a == 0.0 || b == 0.0) return a * b + c; // exact, or NaN/Inf rules
    if (ec == 0x7ffu) return c + 0.0;
    const uint64_t kFrac = (1ULL << 52) - 1ULL;
    uint64_t ma = ua & kFrac, mb = ub & kFrac, mc = uc & kFrac;
    int32_t xa = static_cast<int32_t>(ea), xb = static_cast<int32_t>(eb), xc = static_cast<int32_t>(ec);
    if (ea) ma |= 1ULL << 52; else { int32_t s = __builtin_clzll(ma) - 11; ma <<= s; xa = 1 - s; }
    if (eb) mb |= 1ULL << 52; else { int32_t s = __builtin_clzll(mb) - 11; mb <<= s; xb = 1 - s; }
    if (ec) mc |= 1ULL << 52;
    else if (mc) { int32_t s = __builtin_clzll(mc) - 11; mc <<= s; xc = 1 - s; }
    bool sp = ((ua ^ ub) >> 63) != 0, sc = (uc >> 63) != 0;

    typedef unsigned __int128 u128;
    // Leading bit of the product is at 124 or 125; value = p * 2^(xp - 1075 - 72).
    u128 p = (static_cast<u128>(ma) * mb) << 20;
    int32_t xp = xa + xb - 1023;       // exponent of bit 124
    if (mc == 0) {
        // keep p
    } else {
        u128 q = static_cast<u128>(mc) << 72; // leading bit at 124
        int32_t d = xp - xc;
        u128* small = &q;
        if (d < 0) { small = &p; d = -d; xp = xc; }
        if (d > 0) {
            if (d > 126) *small = 1;
            else {
                u128 lost = *small & ((static_cast<u128>(1) << d) - 1);
                *small = (*small >> d) | (lost != 0 ? 1 : 0);
            }
        }
        if (sp == sc) p += q;
        else if (p >= q) p -= q;
        else { p = q - p; sp = sc; }
        if (p == 0) return 0.0; // exact cancellation is +0 in round-to-nearest
    }
    uint64_t hi = static_cast<uint64_t>(p >> 64);
    int32_t lz = hi ? __builtin_clzll(hi) : 64 + __builtin_clzll(static_cast<uint64_t>(p));
    p <<= lz;                          // leading bit at 127
    int32_t e = xp + 3 - lz;           // biased exponent of the leading bit
    int32_t shift = 75;                // 128 - 53
    if (e <= 0) { shift += 1 - e; e = 0; }
    uint64_t sign = sp ? (1ULL << 63) : 0ULL;
    if (e >= 0x7ff) return bits_to_f64(sign | (0x7ffULL << 52));
    if (shift > 129) return bits_to_f64(sign);
    uint64_t m;
    bool half, sticky;
    if (shift >= 128) {
        m = 0;
        half = shift == 128 && (p >> 127) != 0;
        sticky = shift == 128 ? (p << 1) != 0 : true;
    } else {
        m = static_cast<uint64_t>(p >> shift);
        half = ((p >> (shift - 1)) & 1) != 0;
        sticky = (p & ((static_cast<u128>(1) << (shift - 1)) - 1)) != 0;
    }
    if (half && (sticky || (m & 1u))) m++;
    uint64_t bits = e == 0 ? m : ((static_cast<uint64_t>(e) - 1ULL) << 52) + m; // carries propagate
    return bits_to_f64(sign | bits);
}

// a * b + c for widened singles and halves, to be narrowed by the caller. The
// product is exact in double. An inexact sum is moved to the odd neighbour (round
// to odd), so narrowing it gives the result of one rounding.
static inline double fp_fused(double a, double b, double c) {
    double p = a * b;
    double r = p + c;
    double t = r - p;
    double err = (p - (r - t)) + (c - t);
    uint64_t bits = f64_to_bits(r);
    if (fp_abs(err) > 0.0 && !(bits & 1ULL)) bits += ((f64_to_bits(err) ^ bits) >> 63) ? ~0ULL : 1ULL;
    return bits_to_f64(bits);
}
static inline float fp_mla32(float a, float b, float c) { return static_cast<float>(fp_fused(a, b, c)); }

// Multiply by 2^exp (exp in [-64, 64]) without libm.
static inline double fp_ldexp_small(double x, int exp) {
    if (exp == 0 || x == 0.0 || is_nan_f64(x)) return x;
    uint64_t pow2_bits = static_cast<uint64_t>(1023 + exp) << 52;
    return x * bits_to_f64(pow2_bits);
}
static inline float u32_to_f32(uint32_t b) { float v; __builtin_memcpy(&v, &b, 4); return v; }
static inline uint32_t f32_to_u32(float v) { uint32_t b; __builtin_memcpy(&b, &v, 4); return b; }
static inline double u64_to_f64(uint64_t b) { double v; __builtin_memcpy(&v, &b, 8); return v; }
static inline uint64_t f64_to_u64(double v) { uint64_t b; __builtin_memcpy(&b, &v, 8); return b; }

// Safe float -> integer conversions (avoids Wasm trap on NaN / out-of-range).
static inline int64_t fp_to_i64(double d) {
    if (is_nan_f64(d)) return 0;
    if (d >= 9223372036854775808.0) return 0x7fffffffffffffffLL;
    if (d <= -9223372036854775808.0) return static_cast<int64_t>(0x8000000000000000ULL);
    return static_cast<int64_t>(d);
}
static inline uint64_t fp_to_u64(double d) {
    if (is_nan_f64(d) || d <= 0.0) return 0;
    if (d >= 18446744073709551616.0) return 0xffffffffffffffffULL;
    return static_cast<uint64_t>(d);
}
static inline int32_t fp_to_i32(double d) {
    if (is_nan_f64(d)) return 0;
    if (d >= 2147483647.0) return 0x7fffffff;
    if (d <= -2147483648.0) return static_cast<int32_t>(0x80000000u);
    return static_cast<int32_t>(d);
}
static inline uint32_t fp_to_u32(double d) {
    if (is_nan_f64(d) || d <= 0.0) return 0;
    if (d >= 4294967295.0) return 0xffffffffu;
    return static_cast<uint32_t>(d);
}

static inline uint64_t next_cntvct(uint64_t prev) {
    if (prev == 0) prev = 1000000000ULL;
    uint64_t z = prev + 0x9E3779B97F4A7C15ULL;
    z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9ULL;
    z = (z ^ (z >> 27)) * 0x94D049BB133111EBULL;
    z = z ^ (z >> 31);
    return prev + 17ULL + (z & 0x3FFULL);
}

static inline uint32_t crc32_step(uint32_t crc, uint64_t val, uint32_t nbytes, uint32_t poly) {
    uint32_t c = crc;
    for (uint32_t i = 0; i < nbytes; i++) {
        c ^= static_cast<uint32_t>(static_cast<uint8_t>(val >> (i * 8u)));
        for (uint32_t b = 0; b < 8u; b++) {
            c = (c & 1u) ? ((c >> 1) ^ poly) : (c >> 1);
        }
    }
    return c;
}

static inline uint32_t fp16_to_fp32_bits(uint16_t h) {
    uint32_t sign = (static_cast<uint32_t>(h) >> 15) & 1u;
    uint32_t exp  = (static_cast<uint32_t>(h) >> 10) & 0x1fu;
    uint32_t frac = static_cast<uint32_t>(h) & 0x3ffu;
    if (exp == 0u) {
        if (frac == 0u) return sign << 31;
        uint32_t e = 127u - 14u;
        while ((frac & 0x400u) == 0u) {
            frac <<= 1;
            e--;
        }
        frac &= 0x3ffu;
        return (sign << 31) | (e << 23) | (frac << 13);
    }
    if (exp == 0x1fu) {
        if (frac == 0u) return (sign << 31) | 0x7f800000u;
        return (sign << 31) | 0x7fc00000u | (frac << 13);
    }
    return (sign << 31) | ((exp + 112u) << 23) | (frac << 13);
}

static inline uint64_t fp16_to_fp64_bits(uint16_t h) {
    if (((h >> 10) & 0x1fu) == 0x1fu && (h & 0x3ffu) != 0u) {
        uint64_t sign = (static_cast<uint64_t>(h) >> 15) & 1ULL;
        uint64_t frac = static_cast<uint64_t>(h) & 0x3ffULL;
        return (sign << 63) | 0x7ff8000000000000ULL | (frac << 42);
    }
    return f64_to_u64(static_cast<double>(u32_to_f32(fp16_to_fp32_bits(h))));
}

static inline uint16_t fp64_to_fp16_bits(uint64_t d) {
    uint16_t sign = static_cast<uint16_t>((d >> 63) & 1ULL);
    int32_t exp = static_cast<int32_t>((d >> 52) & 0x7ffULL);
    uint64_t frac = d & 0x000fffffffffffffULL;
    if (exp == 0x7ff) {
        if (frac == 0ULL) return static_cast<uint16_t>((sign << 15) | 0x7c00u);
        return static_cast<uint16_t>((sign << 15) | 0x7e00u | static_cast<uint16_t>(frac >> 42));
    }
    if (exp == 0) return static_cast<uint16_t>(sign << 15);
    int32_t unbiased = exp - 1023;
    uint64_t sig = frac | (1ULL << 52);
    int32_t hExp = unbiased + 15;
    if (hExp >= 31) return static_cast<uint16_t>((sign << 15) | 0x7c00u);
    if (hExp <= 0) {
        uint32_t sh = static_cast<uint32_t>(42 + (1 - hExp));
        if (sh > 63u) return static_cast<uint16_t>(sign << 15);
        uint64_t q = sig >> sh;
        uint64_t rem = sig & ((1ULL << sh) - 1ULL);
        uint64_t half = 1ULL << (sh - 1u);
        if (rem > half || (rem == half && (q & 1ULL) != 0ULL)) q++;
        return static_cast<uint16_t>((sign << 15) | static_cast<uint16_t>(q));
    }
    uint64_t q = sig >> 42;
    uint64_t rem = sig & ((1ULL << 42) - 1ULL);
    constexpr uint64_t half = 1ULL << 41;
    if (rem > half || (rem == half && (q & 1ULL) != 0ULL)) {
        q++;
        if (q >= (1ULL << 11)) {
            q >>= 1;
            hExp++;
            if (hExp >= 31) return static_cast<uint16_t>((sign << 15) | 0x7c00u);
        }
    }
    return static_cast<uint16_t>((sign << 15) | (static_cast<uint16_t>(hExp) << 10) | static_cast<uint16_t>(q & 0x3ffULL));
}

static inline uint16_t fp32_to_fp16_bits(uint32_t s) {
    uint16_t sign = static_cast<uint16_t>((s >> 31) & 1u);
    uint32_t exp = (s >> 23) & 0xffu;
    uint32_t frac = s & 0x7fffffu;
    if (exp == 0xffu) {
        if (frac == 0u) return static_cast<uint16_t>((sign << 15) | 0x7c00u);
        return static_cast<uint16_t>((sign << 15) | 0x7e00u | static_cast<uint16_t>(frac >> 13));
    }
    return fp64_to_fp16_bits(f64_to_u64(static_cast<double>(u32_to_f32(s))));
}

static inline uint32_t fp64_to_fp32_rodd_bits(uint64_t d) {
    uint32_t sign = static_cast<uint32_t>((d >> 63) & 1ULL);
    int32_t exp = static_cast<int32_t>((d >> 52) & 0x7ffULL);
    uint64_t frac = d & 0x000fffffffffffffULL;
    if (exp == 0x7ff) {
        if (frac == 0ULL) return (sign << 31) | 0x7f800000u;
        return (sign << 31) | 0x7fc00000u | static_cast<uint32_t>(frac >> 29);
    }
    if (exp == 0 && frac == 0ULL) return sign << 31;
    int32_t unbiased;
    uint64_t sig;
    if (exp == 0) {
        unbiased = -1022;
        sig = frac;
        while ((sig & (1ULL << 52)) == 0ULL) {
            sig <<= 1;
            unbiased--;
        }
    } else {
        unbiased = exp - 1023;
        sig = frac | (1ULL << 52);
    }
    int32_t sExp = unbiased + 127;
    if (sExp >= 255) return (sign << 31) | 0x7f7fffffu;
    if (sExp <= 0) {
        uint32_t sh = static_cast<uint32_t>(29 + (1 - sExp));
        if (sh >= 64u) return (sign << 31) | (sig != 0ULL ? 1u : 0u);
        uint64_t q = sig >> sh;
        if ((sig & ((1ULL << sh) - 1ULL)) != 0ULL) q |= 1ULL;
        return (sign << 31) | static_cast<uint32_t>(q);
    }
    uint64_t q = sig >> 29;
    if ((sig & ((1ULL << 29) - 1ULL)) != 0ULL) q |= 1ULL;
    return (sign << 31) | (static_cast<uint32_t>(sExp) << 23) | static_cast<uint32_t>(q & 0x7fffffULL);
}

static inline uint32_t fjcvtzs_eval(uint64_t d, bool* out_exact, bool flush) {
    bool neg = (d >> 63) != 0ULL;
    int32_t biased = static_cast<int32_t>((d >> 52) & 0x7ffULL);
    uint64_t frac = d & ((1ULL << 52) - 1ULL);
    if (biased == 0x7ff) { *out_exact = false; return 0u; }
    if (biased < 1023) { *out_exact = (biased == 0 && (frac == 0ULL || flush) && !neg); return 0u; }
    uint64_t mant = frac | (1ULL << 52);
    int32_t shift = biased - 1075;
    uint64_t mag = 0ULL;
    bool inexact = false;
    if (shift >= 0) {
        if (shift < 64) mag = mant << static_cast<uint32_t>(shift);
    } else {
        uint32_t rsh = static_cast<uint32_t>(-shift);
        mag = mant >> rsh;
        inexact = (mant & ((1ULL << rsh) - 1ULL)) != 0ULL;
    }
    uint32_t val = static_cast<uint32_t>(mag);
    if (neg) val = 0u - val;
    int32_t unbiased = biased - 1023;
    bool inRange = (unbiased < 31) || (unbiased == 31 && neg && frac == 0ULL);
    *out_exact = inRange && !inexact && !(neg && val == 0u);
    return val;
}

static inline uint64_t sat_signed(int64_t val, uint32_t esize) {
    int64_t maxV = static_cast<int64_t>((1ULL << (esize - 1u)) - 1ULL);
    int64_t minV = -maxV - 1LL;
    if (val > maxV) val = maxV;
    else if (val < minV) val = minV;
    return (esize == 64u) ? static_cast<uint64_t>(val) : (static_cast<uint64_t>(val) & ((1ULL << esize) - 1ULL));
}

static inline uint64_t sat_unsigned(uint64_t val, uint32_t esize) {
    if (esize == 64u) return val;
    uint64_t maxV = (1ULL << esize) - 1ULL;
    return (val > maxV) ? maxV : val;
}

// Zero-table algebraic GF(2^8) AES S-box & InvS-box (emits ZERO .rodata / DATA segments in Wasm!).
static inline uint8_t aes_gf_mul(uint8_t a, uint8_t b) {
    uint8_t p = 0;
    for (int i = 0; i < 8; i++) {
        if (b & 1u) p ^= a;
        uint8_t hi = a & 0x80u;
        a = static_cast<uint8_t>(a << 1);
        if (hi) a ^= 0x1bu;
        b >>= 1;
    }
    return p;
}

static inline uint8_t aes_gf_inv(uint8_t a) {
    uint8_t a2   = aes_gf_mul(a, a);
    uint8_t a4   = aes_gf_mul(a2, a2);
    uint8_t a8   = aes_gf_mul(a4, a4);
    uint8_t a16  = aes_gf_mul(a8, a8);
    uint8_t a32  = aes_gf_mul(a16, a16);
    uint8_t a64  = aes_gf_mul(a32, a32);
    uint8_t a128 = aes_gf_mul(a64, a64);
    return aes_gf_mul(aes_gf_mul(aes_gf_mul(a2, a4), aes_gf_mul(a8, a16)),
                      aes_gf_mul(aes_gf_mul(a32, a64), a128));
}

static inline uint8_t rotl8_u(uint8_t x, uint32_t n) {
    return static_cast<uint8_t>((x << n) | (x >> (8u - n)));
}

static inline uint8_t aes_sbox_calc(uint8_t x) {
    uint8_t y = aes_gf_inv(x);
    return static_cast<uint8_t>(y ^ rotl8_u(y, 1) ^ rotl8_u(y, 2) ^ rotl8_u(y, 3) ^ rotl8_u(y, 4) ^ 0x63u);
}

static inline uint8_t aes_inv_sbox_calc(uint8_t x) {
    uint8_t y = static_cast<uint8_t>(rotl8_u(x, 1) ^ rotl8_u(x, 3) ^ rotl8_u(x, 6) ^ 0x05u);
    return aes_gf_inv(y);
}

static inline uint32_t rotr32_c(uint32_t x, uint32_t n) {
    return (n == 0u) ? x : ((x >> n) | (x << (32u - n)));
}
static inline uint64_t rotr64_c(uint64_t x, uint32_t n) {
    return (n == 0u) ? x : ((x >> n) | (x << (64u - n)));
}

// Pure 64x64 -> high 64 bits multiply (avoids __multi3 in freestanding wasm32).
static inline uint64_t umul64_hi(uint64_t a, uint64_t b) {
    uint64_t a0 = static_cast<uint32_t>(a), a1 = a >> 32;
    uint64_t b0 = static_cast<uint32_t>(b), b1 = b >> 32;
    uint64_t p00 = a0 * b0;
    uint64_t p01 = a0 * b1;
    uint64_t p10 = a1 * b0;
    uint64_t p11 = a1 * b1;
    uint64_t mid = (p00 >> 32) + static_cast<uint32_t>(p01) + static_cast<uint32_t>(p10);
    return p11 + (p01 >> 32) + (p10 >> 32) + (mid >> 32);
}

static inline uint32_t clz32(uint32_t v) {
    return v == 0 ? 32u : static_cast<uint32_t>(__builtin_clz(v));
}
static inline uint32_t ctz32(uint32_t v) {
    return v == 0 ? 32u : static_cast<uint32_t>(__builtin_ctz(v));
}
static inline uint32_t clz64(uint64_t v) {
    return v == 0 ? 64u : static_cast<uint32_t>(__builtin_clzll(v));
}
static inline uint32_t ror32(uint32_t v, uint32_t amt) {
    amt &= 31u;
    return amt == 0 ? v : ((v >> amt) | (v << (32u - amt)));
}
static inline uint64_t ror64(uint64_t v, uint32_t amt) {
    amt &= 63u;
    return amt == 0 ? v : ((v >> amt) | (v << (64u - amt)));
}
static inline uint32_t bswap32(uint32_t v) { return __builtin_bswap32(v); }
static inline uint64_t bswap64(uint64_t v) { return __builtin_bswap64(v); }

static inline uint8_t rbit8(uint8_t x) {
    x = static_cast<uint8_t>(((x & 0x55u) << 1) | ((x >> 1) & 0x55u));
    x = static_cast<uint8_t>(((x & 0x33u) << 2) | ((x >> 2) & 0x33u));
    return static_cast<uint8_t>((x << 4) | (x >> 4));
}
static inline uint32_t rbit32(uint32_t x) {
    x = ((x & 0x55555555u) << 1) | ((x >> 1) & 0x55555555u);
    x = ((x & 0x33333333u) << 2) | ((x >> 2) & 0x33333333u);
    x = ((x & 0x0f0f0f0fu) << 4) | ((x >> 4) & 0x0f0f0f0fu);
    return bswap32(x);
}
static inline uint64_t rbit64(uint64_t x) {
    x = ((x & 0x5555555555555555ULL) << 1) | ((x >> 1) & 0x5555555555555555ULL);
    x = ((x & 0x3333333333333333ULL) << 2) | ((x >> 2) & 0x3333333333333333ULL);
    x = ((x & 0x0f0f0f0f0f0f0f0fULL) << 4) | ((x >> 4) & 0x0f0f0f0f0f0f0f0fULL);
    return bswap64(x);
}
static inline uint8_t popcnt8(uint8_t x) {
    return static_cast<uint8_t>(__builtin_popcount(x));
}

static inline int64_t sext(uint64_t v, uint32_t n) {
    uint32_t sh = 64u - n;
    return static_cast<int64_t>(v << sh) >> sh;
}

static inline double decode_fp_imm8(uint32_t imm8) {
    uint64_t sign = (imm8 >> 7) & 1u;
    uint64_t exp3 = (imm8 >> 4) & 7u;
    uint64_t frac = imm8 & 0xfu;
    uint64_t b6 = (exp3 >> 2) & 1u;
    uint64_t exp = (b6 == 0) ? (0x400ULL | (exp3 & 3u)) : (0x3fcULL | (exp3 & 3u));
    return bits_to_f64((sign << 63) | (exp << 52) | (frac << 48));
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
    for (uint32_t off = 0; off < width; off += esize) {
        res |= elem << off;
    }
    *out = res;
    return true;
}

static inline uint64_t shift_val(uint64_t v, uint32_t stype, uint32_t amt, bool sf) {
    if (!sf) {
        uint32_t v32 = static_cast<uint32_t>(v);
        amt &= 31u;
        switch (stype) {
            case 0: return static_cast<uint64_t>(v32 << amt);
            case 1: return static_cast<uint64_t>(v32 >> amt);
            case 2: return static_cast<uint64_t>(static_cast<uint32_t>(static_cast<int32_t>(v32) >> amt));
            case 3: return static_cast<uint64_t>(ror32(v32, amt));
        }
        return static_cast<uint64_t>(v32);
    }
    amt &= 63u;
    switch (stype) {
        case 0: return v << amt;
        case 1: return v >> amt;
        case 2: return static_cast<uint64_t>(static_cast<int64_t>(v) >> amt);
        case 3: return ror64(v, amt);
    }
    return v;
}

static inline uint64_t extend_val(uint64_t v, uint32_t opt, uint32_t shift, bool sf) {
    uint64_t e = v;
    switch (opt) {
        case 0: e = static_cast<uint64_t>(static_cast<uint8_t>(v)); break;
        case 1: e = static_cast<uint64_t>(static_cast<uint16_t>(v)); break;
        case 2: e = static_cast<uint64_t>(static_cast<uint32_t>(v)); break;
        case 3: e = v; break;
        case 4: e = static_cast<uint64_t>(static_cast<int64_t>(static_cast<int8_t>(v))); break;
        case 5: e = static_cast<uint64_t>(static_cast<int64_t>(static_cast<int16_t>(v))); break;
        case 6: e = static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(v))); break;
        case 7: e = v; break;
    }
    e <<= shift;
    return sf ? e : static_cast<uint64_t>(static_cast<uint32_t>(e));
}

// Native multi-thread atomic spinlock (no-op on single-threaded wasm32).
#if !defined(__wasm__)
static std::atomic_flag g_atomic_lock = ATOMIC_FLAG_INIT;
struct AtomicGuard {
    AtomicGuard() { while (g_atomic_lock.test_and_set(std::memory_order_acquire)) {} }
    ~AtomicGuard() { g_atomic_lock.clear(std::memory_order_release); }
};
#else
struct AtomicGuard {};
#endif

constexpr uint64_t heap_segment_size = 1ULL << WASMANY_HEAP_SEGMENT_SHIFT;

static inline uint8_t* resolve_heap(const WasmAnyMemMap* m, uint64_t addr, uint64_t size) {
    uint64_t off = addr - m->heap.base;
    if (off <= m->heap.len && size <= m->heap.len - off) return ptr_from_u64(m->heap.ptr) + off;
    uint64_t index = (off >> WASMANY_HEAP_SEGMENT_SHIFT) - 1;
    if (index >= WASMANY_HEAP_EXTRA_SEGMENTS) return nullptr;
    const WasmAnyMemRegion& r = m->heap_segments[index];
    uint64_t segment_off = off & (heap_segment_size - 1);
    if (segment_off <= r.len && size <= r.len - segment_off) return ptr_from_u64(r.ptr) + segment_off;
    return nullptr;
}

// Resolve both parts before reading or writing so a missing second segment
// never produces a partial access. Only the heap has segmented backing.
static inline bool split_heap(const WasmAnyMemMap* m, uint64_t addr, uint64_t size,
                              uint8_t*& first, uint8_t*& second, uint64_t& first_size) {
    uint64_t off = addr - m->heap.base;
    if (off >= heap_segment_size * (WASMANY_HEAP_EXTRA_SEGMENTS + 1)) return false;
    first_size = heap_segment_size - (off & (heap_segment_size - 1));
    if (first_size >= size) return false;
    first = resolve_heap(m, addr, first_size);
    second = resolve_heap(m, addr + first_size, size - first_size);
    return first && second;
}

static inline uint64_t read_split_heap(const WasmAnyMemMap* m, uint64_t addr, uint64_t size) {
    uint8_t *first, *second;
    uint64_t n;
    if (!split_heap(m, addr, size, first, second, n)) return 0;
    uint64_t value = 0;
    for (uint64_t i = 0; i < n; ++i) value |= static_cast<uint64_t>(first[i]) << (8 * i);
    for (uint64_t i = n; i < size; ++i) value |= static_cast<uint64_t>(second[i - n]) << (8 * i);
    return value;
}

static inline void write_split_heap(const WasmAnyMemMap* m, uint64_t addr, uint64_t size, uint64_t v) {
    uint8_t *first, *second;
    uint64_t n;
    if (!split_heap(m, addr, size, first, second, n)) return;
    for (uint64_t i = 0; i < n; ++i) first[i] = static_cast<uint8_t>(v >> (8 * i));
    for (uint64_t i = n; i < size; ++i) second[i - n] = static_cast<uint8_t>(v >> (8 * i));
}

// Memory lookup after the cached heap, stack, and image checks.
static inline uint8_t* resolve_mem_slow(const WasmAnyMemMap* m, uint64_t addr, uint64_t size) {
    if (uint8_t* p = resolve_heap(m, addr, size)) return p;
    uint64_t off = addr - m->stack.base;
    if (off <= m->stack.len && size <= m->stack.len - off) return ptr_from_u64(m->stack.ptr) + off;
    off = addr - m->img.base;
    if (off <= m->img.len && size <= m->img.len - off) return ptr_from_u64(m->img.ptr) + off;
    uint32_t n = m->extra_count;
    if (n > WASMANY_MAX_EXTRA_REGIONS) n = WASMANY_MAX_EXTRA_REGIONS;
    for (uint32_t i = 0; i < n; i++) {
        off = addr - m->extra[i].base;
        if (off <= m->extra[i].len && size <= m->extra[i].len - off) {
            return ptr_from_u64(m->extra[i].ptr) + off;
        }
    }
    return nullptr;
}

static inline uint8_t* resolve_mem_write_slow(const WasmAnyMemMap* m, uint64_t addr, uint64_t size) {
    if (uint8_t* p = resolve_heap(m, addr, size)) return p;
    uint64_t off = addr - m->stack.base;
    if (off <= m->stack.len && size <= m->stack.len - off) return ptr_from_u64(m->stack.ptr) + off;
    off = addr - m->img.base;
    if (off <= m->img.len && size <= m->img.len - off) {
        if (m->img_ro_end > 0 && off < m->img_ro_end) return nullptr;
        return ptr_from_u64(m->img.ptr) + off;
    }
    uint32_t n = m->extra_count;
    if (n > WASMANY_MAX_EXTRA_REGIONS) n = WASMANY_MAX_EXTRA_REGIONS;
    for (uint32_t i = 0; i < n; i++) {
        off = addr - m->extra[i].base;
        if (off <= m->extra[i].len && size <= m->extra[i].len - off) {
            if (m->extra_ro_end[i] > 0 && off < m->extra_ro_end[i]) return nullptr;
            return ptr_from_u64(m->extra[i].ptr) + off;
        }
    }
    return nullptr;
}

// Notes a fault of the current instruction, unless every byte is there: then the
// access only straddles two regions. True if so.
static bool check_fault(const WasmAnyMemMap* m, uint64_t addr, uint32_t size, bool write) {
    for (uint32_t i = 0; i < size; i++) {
        if (write ? resolve_mem_write_slow(m, addr + i, 1) : resolve_mem_slow(m, addr + i, 1)) continue;
        if (m->fault_info == 0u) {
            WasmAnyMemMap* map = const_cast<WasmAnyMemMap*>(m);
            const bool present = write && resolve_mem_slow(m, addr + i, 1);
            map->fault_addr = addr + i;
            map->fault_info = size | (write ? static_cast<uint32_t>(WASMANY_FAULT_WRITE) : 0u) |
                              static_cast<uint32_t>(present ? WASMANY_FAULT_ACCESS : WASMANY_FAULT_MAP);
        }
        return false;
    }
    return true;
}

// Accesses no single region covers.
__attribute__((noinline)) static uint64_t read_miss(const WasmAnyMemMap* m, uint64_t addr, uint32_t size) {
    uint8_t *first, *second;
    uint64_t n;
    if (split_heap(m, addr, size, first, second, n)) return read_split_heap(m, addr, size);
    if (m->fault_mode == WASMANY_FAULT_OFF || !check_fault(m, addr, size, false)) return 0;
    uint64_t value = 0;
    for (uint32_t i = 0; i < size; i++) value |= static_cast<uint64_t>(*resolve_mem_slow(m, addr + i, 1)) << (8u * i);
    return value;
}
__attribute__((noinline)) static void write_miss(const WasmAnyMemMap* m, uint64_t addr, uint32_t size, uint64_t v) {
    uint8_t *first, *second;
    uint64_t n;
    if (split_heap(m, addr, size, first, second, n)) return write_split_heap(m, addr, size, v);
    if (m->fault_mode == WASMANY_FAULT_OFF || !check_fault(m, addr, size, true)) return;
    for (uint32_t i = 0; i < size; i++) *resolve_mem_write_slow(m, addr + i, 1) = static_cast<uint8_t>(v >> (8u * i));
}

static inline uint32_t hash_pc(uint64_t pc) {
    uint64_t h = pc >> 2;
    h ^= h >> 13;
    return static_cast<uint32_t>(h) & WASMANY_PROFILE_MASK;
}

static inline uint64_t ld_sized(const uint8_t* p, uint32_t size) {
    switch (size) {
        case 0: return *p;
        case 1: return ld16_le(p);
        case 2: return ld32_le(p);
        default: return ld64_le(p);
    }
}
static inline void st_sized(uint8_t* p, uint32_t size, uint64_t v) {
    switch (size) {
        case 0: *p = static_cast<uint8_t>(v); break;
        case 1: st16_le(p, static_cast<uint16_t>(v)); break;
        case 2: st32_le(p, static_cast<uint32_t>(v)); break;
        default: st64_le(p, v); break;
    }
}

// Fast interpreter state wrapper with cached hot region pointers in registers/locals.
struct Interp {
    WasmAnyCPUState* cpu;
    const WasmAnyMemMap* mem;
    uint64_t heap_base, heap_len;
    uint8_t* heap_ptr;
    uint64_t stack_base, stack_len;
    uint8_t* stack_ptr;
    uint64_t img_base, img_len;
    uint8_t* img_ptr;
    uint32_t nzcv;

    inline void init(WasmAnyCPUState* c, const WasmAnyMemMap* m) {
        cpu = c;
        mem = m;
        heap_base = m->heap.base;
        heap_len = m->heap.len;
        heap_ptr = ptr_from_u64(m->heap.ptr);
        stack_base = m->stack.base;
        stack_len = m->stack.len;
        stack_ptr = ptr_from_u64(m->stack.ptr);
        img_base = m->img.base;
        img_len = m->img.len;
        img_ptr = ptr_from_u64(m->img.ptr);
        nzcv = c->nzcv;
    }

    static inline uint64_t getX(const WasmAnyCPUState* c, uint32_t r) {
        return r == 31u ? 0ULL : c->x[r];
    }
    static inline void setX(WasmAnyCPUState* c, uint32_t r, uint64_t v) {
        if (r != 31u) c->x[r] = v;
    }
    static inline uint64_t getXSP(const WasmAnyCPUState* c, uint32_t r) {
        return r == 31u ? c->sp : c->x[r];
    }
    static inline void setXSP(WasmAnyCPUState* c, uint32_t r, uint64_t v) {
        if (r == 31u) c->sp = v;
        else c->x[r] = v;
    }

    inline double getD(uint32_t r) const { return bits_to_f64(cpu->v[r][0]); }
    inline void setD(uint32_t r, double d) {
        cpu->v[r][0] = f64_to_bits(d);
        cpu->v[r][1] = 0;
    }
    inline float getS(uint32_t r) const { return bits_to_f32(static_cast<uint32_t>(cpu->v[r][0])); }
    inline void setS(uint32_t r, float f) {
        cpu->v[r][0] = static_cast<uint64_t>(f32_to_bits(f));
        cpu->v[r][1] = 0;
    }

    // ftype: 0 = single, 1 = double, 3 = half. Single and half are widened exactly;
    // one +, -, *, / or sqrt in double followed by one rounding is correctly rounded.
    inline double getF(uint32_t r, uint32_t ftype) const {
        if (ftype == 1u) return getD(r);
        if (ftype == 0u) return static_cast<double>(getS(r));
        return u64_to_f64(fp16_to_fp64_bits(static_cast<uint16_t>(cpu->v[r][0])));
    }
    inline void setF(uint32_t r, uint32_t ftype, double v) {
        if (ftype == 1u) setD(r, v);
        else if (ftype == 0u) setS(r, static_cast<float>(v));
        else {
            cpu->v[r][0] = fp64_to_fp16_bits(f64_to_u64(v));
            cpu->v[r][1] = 0;
        }
    }

#include "arm64_simd_ext.inc"
#include "arm64_softfp.inc"

    inline bool cond(uint32_t cc) const {
        uint32_t n = (nzcv >> 31) & 1u;
        uint32_t z = (nzcv >> 30) & 1u;
        uint32_t c = (nzcv >> 29) & 1u;
        uint32_t v = (nzcv >> 28) & 1u;
        bool r;
        switch (cc >> 1) {
            case 0: r = z != 0; break;
            case 1: r = c != 0; break;
            case 2: r = n != 0; break;
            case 3: r = v != 0; break;
            case 4: r = (c != 0) && (z == 0); break;
            case 5: r = (n == v); break;
            case 6: r = (z == 0) && (n == v); break;
            default: return true; // AL / NV
        }
        return (cc & 1u) ? !r : r;
    }

    inline uint64_t addWithFlags(uint64_t a, uint64_t b, uint64_t carry, bool sf, bool setFlags) {
        if (sf) {
            uint64_t sum1 = a + b;
            uint64_t c1 = sum1 < a ? 1ULL : 0ULL;
            uint64_t sum = sum1 + carry;
            if (setFlags) {
                uint64_t c2 = sum < sum1 ? 1ULL : 0ULL;
                uint32_t n = static_cast<uint32_t>(sum >> 63);
                uint32_t z = (sum == 0) ? 1u : 0u;
                uint32_t c = static_cast<uint32_t>(c1 | c2);
                uint32_t v = static_cast<uint32_t>(((~(a ^ b)) & (a ^ sum)) >> 63);
                nzcv = (n << 31) | (z << 30) | (c << 29) | (v << 28);
            }
            return sum;
        }
        uint32_t a32 = static_cast<uint32_t>(a);
        uint32_t b32 = static_cast<uint32_t>(b);
        uint64_t s64 = static_cast<uint64_t>(a32) + static_cast<uint64_t>(b32) + carry;
        uint32_t res = static_cast<uint32_t>(s64);
        if (setFlags) {
            uint32_t n = res >> 31;
            uint32_t z = (res == 0) ? 1u : 0u;
            uint32_t c = static_cast<uint32_t>(s64 >> 32) & 1u;
            uint32_t v = (((~(a32 ^ b32)) & (a32 ^ res)) >> 31) & 1u;
            nzcv = (n << 31) | (z << 30) | (c << 29) | (v << 28);
        }
        return static_cast<uint64_t>(res);
    }

    inline uint64_t subWithFlags(uint64_t a, uint64_t b, bool sf, bool setFlags) {
        if (sf) return addWithFlags(a, ~b, 1ULL, true, setFlags);
        return addWithFlags(a & 0xffffffffULL, (~b) & 0xffffffffULL, 1ULL, false, setFlags);
    }

    inline uint8_t* resolveFast(uint64_t addr, uint64_t sz) const {
        uint64_t off = addr - heap_base;
        if (__builtin_expect(off <= heap_len && sz <= heap_len - off, 1)) {
            return heap_ptr + off;
        }
        off = addr - stack_base;
        if (__builtin_expect(off <= stack_len && sz <= stack_len - off, 1)) {
            return stack_ptr + off;
        }
        off = addr - img_base;
        if (off <= img_len && sz <= img_len - off) {
            return img_ptr + off;
        }
        off = addr - cpu->tlb_base;
        if (off < cpu->tlb_lim) return ptr_from_u64(cpu->tlb_ptr) + off;
        wasmany_tlb_refill(cpu, mem, addr);
        return resolve_mem_slow(mem, addr, sz);
    }

    inline uint8_t* resolveWriteFast(uint64_t addr, uint64_t sz) const {
        uint64_t off = addr - heap_base;
        if (__builtin_expect(off <= heap_len && sz <= heap_len - off, 1)) {
            return heap_ptr + off;
        }
        off = addr - stack_base;
        if (__builtin_expect(off <= stack_len && sz <= stack_len - off, 1)) {
            return stack_ptr + off;
        }
        off = addr - cpu->tlb_base;
        if (off < cpu->tlb_wlim) return ptr_from_u64(cpu->tlb_ptr) + off;
        wasmany_tlb_refill(cpu, mem, addr);
        return resolve_mem_write_slow(mem, addr, sz);
    }

    inline uint8_t read8(uint64_t addr) const {
        uint8_t* p = resolveFast(addr, 1);
        return p ? *p : static_cast<uint8_t>(read_miss(mem, addr, 1));
    }
    inline uint16_t read16(uint64_t addr) const {
        uint8_t* p = resolveFast(addr, 2);
        return p ? ld16_le(p) : static_cast<uint16_t>(read_miss(mem, addr, 2));
    }
    inline uint32_t read32(uint64_t addr) const {
        uint8_t* p = resolveFast(addr, 4);
        return p ? ld32_le(p) : static_cast<uint32_t>(read_miss(mem, addr, 4));
    }
    inline uint64_t read64(uint64_t addr) const {
        uint8_t* p = resolveFast(addr, 8);
        return p ? ld64_le(p) : read_miss(mem, addr, 8);
    }
    inline void write8(uint64_t addr, uint8_t v) const {
        uint8_t* p = resolveWriteFast(addr, 1);
        if (p) *p = v;
        else write_miss(mem, addr, 1, v);
    }
    inline void write16(uint64_t addr, uint16_t v) const {
        uint8_t* p = resolveWriteFast(addr, 2);
        if (p) st16_le(p, v);
        else write_miss(mem, addr, 2, v);
    }
    inline void write32(uint64_t addr, uint32_t v) const {
        uint8_t* p = resolveWriteFast(addr, 4);
        if (p) st32_le(p, v);
        else write_miss(mem, addr, 4, v);
    }
    inline void write64(uint64_t addr, uint64_t v) const {
        uint8_t* p = resolveWriteFast(addr, 8);
        if (p) st64_le(p, v);
        else write_miss(mem, addr, 8, v);
    }

    inline uint64_t readSized(uint64_t addr, uint32_t size) const {
        switch (size) {
            case 0: return read8(addr);
            case 1: return read16(addr);
            case 2: return read32(addr);
            default: return read64(addr);
        }
    }
    inline void writeSized(uint64_t addr, uint32_t size, uint64_t v) const {
        switch (size) {
            case 0: write8(addr, static_cast<uint8_t>(v)); break;
            case 1: write16(addr, static_cast<uint16_t>(v)); break;
            case 2: write32(addr, static_cast<uint32_t>(v)); break;
            default: write64(addr, v); break;
        }
    }

    inline void loadFP(uint32_t rt, uint64_t addr, uint32_t scale) {
        switch (scale) {
            case 0: cpu->v[rt][0] = read8(addr); cpu->v[rt][1] = 0; break;
            case 1: cpu->v[rt][0] = read16(addr); cpu->v[rt][1] = 0; break;
            case 2: cpu->v[rt][0] = read32(addr); cpu->v[rt][1] = 0; break;
            case 3: cpu->v[rt][0] = read64(addr); cpu->v[rt][1] = 0; break;
            case 4: cpu->v[rt][0] = read64(addr); cpu->v[rt][1] = read64(addr + 8); break;
        }
    }
    inline void storeFP(uint32_t rt, uint64_t addr, uint32_t scale) const {
        switch (scale) {
            case 0: write8(addr, static_cast<uint8_t>(cpu->v[rt][0])); break;
            case 1: write16(addr, static_cast<uint16_t>(cpu->v[rt][0])); break;
            case 2: write32(addr, static_cast<uint32_t>(cpu->v[rt][0])); break;
            case 3: write64(addr, cpu->v[rt][0]); break;
            case 4: write64(addr, cpu->v[rt][0]); write64(addr + 8, cpu->v[rt][1]); break;
        }
    }

    // Returns 0 on success, or non-zero WasmAnyExitReason on exit/unhandled.
    uint32_t execDPImm(uint32_t ins, uint64_t pc) {
        uint32_t op0 = (ins >> 23) & 7u;
        bool sf = (ins >> 31) != 0;
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;

        switch (op0) {
            case 0:
            case 1: { // ADR / ADRP
                uint64_t immlo = (ins >> 29) & 3u;
                uint64_t immhi = (ins >> 5) & 0x7ffffu;
                int64_t imm = sext((immhi << 2) | immlo, 21);
                if (sf) {
                    setX(cpu, rd, static_cast<uint64_t>(static_cast<int64_t>(pc & ~0xfffULL) + (imm * 4096)));
                } else {
                    setX(cpu, rd, static_cast<uint64_t>(static_cast<int64_t>(pc) + imm));
                }
                return 0;
            }
            case 2:
            case 3: { // ADD/SUB imm
                bool isSub = ((ins >> 30) & 1u) != 0;
                bool setFlags = ((ins >> 29) & 1u) != 0;
                uint64_t imm = (ins >> 10) & 0xfffu;
                if ((ins >> 22) & 1u) imm <<= 12;
                uint64_t a = getXSP(cpu, rn);
                uint64_t res = isSub ? subWithFlags(a, imm, sf, setFlags)
                                     : addWithFlags(a, imm, 0, sf, setFlags);
                if (setFlags) setX(cpu, rd, res);
                else setXSP(cpu, rd, res);
                return 0;
            }
            case 4: { // Logical immediate
                uint32_t opc = (ins >> 29) & 3u;
                uint32_t n = (ins >> 22) & 1u;
                uint32_t immr = (ins >> 16) & 0x3fu;
                uint32_t imms = (ins >> 10) & 0x3fu;
                uint64_t imm = 0;
                if (!decode_bitmasks(n, imms, immr, sf, &imm)) return WASMANY_EXIT_UNHANDLED_INS;
                uint64_t a = getX(cpu, rn);
                if (!sf) a = static_cast<uint32_t>(a);
                uint64_t res = 0;
                switch (opc) {
                    case 0: res = a & imm; break;
                    case 1: res = a | imm; break;
                    case 2: res = a ^ imm; break;
                    case 3: {
                        res = a & imm;
                        uint32_t nb = sf ? static_cast<uint32_t>(res >> 63)
                                         : (static_cast<uint32_t>(res) >> 31);
                        uint32_t zb = (res == 0) ? 1u : 0u;
                        nzcv = (nb << 31) | (zb << 30);
                        setX(cpu, rd, res);
                        return 0;
                    }
                }
                if (!sf) res = static_cast<uint32_t>(res);
                setXSP(cpu, rd, res);
                return 0;
            }
            case 5: { // MOVN / MOVZ / MOVK
                uint32_t opc = (ins >> 29) & 3u;
                uint32_t hw = (ins >> 21) & 3u;
                uint64_t imm16 = (ins >> 5) & 0xffffu;
                uint32_t sh = hw * 16u;
                uint64_t res = 0;
                switch (opc) {
                    case 0: res = ~(imm16 << sh); break;
                    case 2: res = imm16 << sh; break;
                    case 3: {
                        uint64_t cur = getX(cpu, rd);
                        uint64_t mask = 0xffffULL << sh;
                        res = (cur & ~mask) | (imm16 << sh);
                        break;
                    }
                    default: return WASMANY_EXIT_UNHANDLED_INS;
                }
                if (!sf) res = static_cast<uint32_t>(res);
                setX(cpu, rd, res);
                return 0;
            }
            case 6: { // SBFM / BFM / UBFM
                uint32_t opc = (ins >> 29) & 3u;
                uint32_t immr = (ins >> 16) & 0x3fu;
                uint32_t imms = (ins >> 10) & 0x3fu;
                uint32_t width = sf ? 64u : 32u;
                uint64_t maskAll = sf ? ~0ULL : 0xffffffffULL;
                uint64_t src = getX(cpu, rn) & maskAll;
                uint64_t dst = getX(cpu, rd) & maskAll;
                uint64_t res = 0;
                if (imms >= immr) {
                    uint32_t bw = imms - immr + 1u;
                    uint64_t fmask = (bw == 64u) ? ~0ULL : ((1ULL << bw) - 1ULL);
                    uint64_t val = (src >> immr) & fmask;
                    switch (opc) {
                        case 0:
                            if (bw < 64u && ((val >> (bw - 1u)) & 1ULL)) val |= ~fmask;
                            res = val & maskAll;
                            break;
                        case 1:
                            res = (dst & ~fmask) | val;
                            break;
                        case 2:
                            res = val;
                            break;
                        default: return WASMANY_EXIT_UNHANDLED_INS;
                    }
                } else {
                    uint32_t bw = imms + 1u;
                    uint32_t sh = width - immr;
                    uint64_t fmask = (bw == 64u) ? ~0ULL : ((1ULL << bw) - 1ULL);
                    uint64_t val = (src & fmask) << sh;
                    switch (opc) {
                        case 0: {
                            uint32_t top = sh + bw;
                            if (top < 64u && ((src >> (bw - 1u)) & 1ULL)) {
                                val |= ~((1ULL << top) - 1ULL);
                            }
                            res = val & maskAll;
                            break;
                        }
                        case 1:
                            res = (dst & ~(fmask << sh)) | val;
                            break;
                        case 2:
                            res = val & maskAll;
                            break;
                        default: return WASMANY_EXIT_UNHANDLED_INS;
                    }
                }
                setX(cpu, rd, res);
                return 0;
            }
            case 7: { // EXTR
                uint32_t rm = (ins >> 16) & 31u;
                uint32_t imms = (ins >> 10) & 0x3fu;
                uint64_t a = getX(cpu, rn);
                uint64_t b = getX(cpu, rm);
                uint64_t res;
                if (sf) {
                    res = (imms == 0) ? b : ((b >> imms) | (a << (64u - imms)));
                } else {
                    uint32_t a32 = static_cast<uint32_t>(a);
                    uint32_t b32 = static_cast<uint32_t>(b);
                    uint32_t r32 = (imms == 0) ? b32 : ((b32 >> imms) | (a32 << (32u - imms)));
                    res = static_cast<uint64_t>(r32);
                }
                setX(cpu, rd, res);
                return 0;
            }
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }

    uint32_t execBranchSys(uint32_t ins, uint64_t pc, uint64_t* nextPC) {
        if ((ins & 0x7c000000u) == 0x14000000u) { // B / BL
            int64_t imm26 = sext(ins & 0x03ffffffu, 26) * 4;
            if (ins >> 31) cpu->x[30] = pc + 4;
            *nextPC = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm26);
            return 0;
        }
        if ((ins & 0x7e000000u) == 0x34000000u) { // CBZ / CBNZ
            bool sf = (ins >> 31) != 0;
            bool isNZ = ((ins >> 24) & 1u) != 0;
            uint32_t rt = ins & 31u;
            uint64_t v = getX(cpu, rt);
            if (!sf) v = static_cast<uint32_t>(v);
            if ((v != 0) == isNZ) {
                int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) * 4;
                *nextPC = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
            }
            return 0;
        }
        if ((ins & 0x7e000000u) == 0x36000000u) { // TBZ / TBNZ
            uint32_t bit = (((ins >> 31) & 1u) << 5) | ((ins >> 19) & 0x1fu);
            bool isNZ = ((ins >> 24) & 1u) != 0;
            uint32_t rt = ins & 31u;
            uint64_t v = (getX(cpu, rt) >> bit) & 1ULL;
            if ((v != 0) == isNZ) {
                int64_t imm14 = sext((ins >> 5) & 0x3fffu, 14) * 4;
                *nextPC = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm14);
            }
            return 0;
        }
        if ((ins & 0xff000010u) == 0x54000000u) { // B.cond
            if (cond(ins & 0xfu)) {
                int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) * 4;
                *nextPC = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
            }
            return 0;
        }
        if ((ins & 0xfe000000u) == 0xd6000000u) { // BR / BLR / RET / RETAA / RETAB
            uint32_t opc = (ins >> 21) & 0xfu;
            uint32_t rn = (ins >> 5) & 31u;
            switch (opc) {
                case 0: *nextPC = getX(cpu, rn); return 0;
                case 1: {
                    uint64_t target = getX(cpu, rn);
                    cpu->x[30] = pc + 4;
                    *nextPC = target;
                    return 0;
                }
                case 2: *nextPC = getX(cpu, rn); return 0;
                case 8:
                case 9: {
                    uint64_t target = getX(cpu, rn);
                    if (opc == 9) cpu->x[30] = pc + 4;
                    *nextPC = target;
                    return 0;
                }
            }
            if ((ins & 0xfffffbffu) == 0xd65f0bffu) { // RETAA / RETAB
                *nextPC = cpu->x[30];
                return 0;
            }
            return WASMANY_EXIT_UNHANDLED_INS;
        }
        if ((ins & 0xffc00000u) == 0xd5000000u) { // System (MRS / MSR / HINT / barriers)
            if (ins == 0xd5033f5fu) { // CLREX
                cpu->excl_valid = 0;
                return 0;
            }
            if ((ins & 0xfff00000u) == 0xd5300000u) { // MRS
                uint32_t rt = ins & 31u;
                uint32_t sysreg = (ins >> 5) & 0x7fffu;
                if (sysreg == 0x5e83u || sysreg == 0x5e82u) {
                    setX(cpu, rt, cpu->tpidr);
                } else if (sysreg == 0x5a10u) {
                    setX(cpu, rt, static_cast<uint64_t>(nzcv & 0xf0000000u));
                } else if (sysreg == 0x5f00u) {
                    setX(cpu, rt, 1000000000ULL);
                } else if (sysreg == 0x5f01u || sysreg == 0x5f02u || sysreg == 0x5f05u || sysreg == 0x5f06u) {
                    cpu->last_cntvct = next_cntvct(cpu->last_cntvct);
                    setX(cpu, rt, cpu->last_cntvct);
                } else if (sysreg == 0x5807u) {
                    setX(cpu, rt, 0x04ULL);
                } else if (sysreg == 0x5801u) {
                    setX(cpu, rt, 0x9444c004ULL);
                } else if (sysreg == 0x5a20u) {
                    setX(cpu, rt, cpu->fpcr);
                } else if (sysreg == 0x5a21u) {
                    cpu->fp_mode |= WASMANY_FP_EXACT;
                    setX(cpu, rt, cpu->fpsr);
                } else {
                    setX(cpu, rt, 0);
                }
                return 0;
            }
            if ((ins & 0xffffffe0u) == 0xd50b7520u) return WASMANY_EXIT_IC_IVAU;
            if ((ins & 0xffffffe0u) == 0xd50b7420u) { // DC ZVA, Xt
                uint64_t base = getX(cpu, ins & 31u) & ~63ULL;
                for (uint64_t off = 0; off < 64ULL; off += 8ULL) {
                    write64(base + off, 0ULL);
                }
                return 0;
            }
            if ((ins & 0xfff00000u) == 0xd5100000u) { // MSR (register)
                uint32_t rt = ins & 31u;
                uint32_t sysreg = (ins >> 5) & 0x7fffu;
                uint64_t val = getX(cpu, rt);
                if (sysreg == 0x5a10u) {
                    nzcv = static_cast<uint32_t>(val) & 0xf0000000u;
                } else if (sysreg == 0x5e82u) {
                    cpu->tpidr = val;
                } else if (sysreg == 0x5a20u) {
                    cpu->fpcr = static_cast<uint32_t>(val) & WASMANY_FPCR_MASK;
                    cpu->fp_mode = (cpu->fp_mode & ~static_cast<uint32_t>(WASMANY_FP_CONTROL)) | (cpu->fpcr ? static_cast<uint32_t>(WASMANY_FP_CONTROL) : 0u);
                } else if (sysreg == 0x5a21u) {
                    cpu->fp_mode |= WASMANY_FP_EXACT; // code that reads the flags clears them first
                    cpu->fpsr = static_cast<uint32_t>(val) & WASMANY_FPSR_MASK;
                }
                return 0;
            }
            return 0; // NOP / HINT / barrier / other MSR
        }
        if ((ins & 0xff000000u) == 0xd4000000u) { // BRK / SVC / HVC
            return WASMANY_EXIT_SVC;
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }

    uint32_t execAtomic(uint32_t ins) {
        uint32_t size = (ins >> 30) & 3u;
        uint32_t rs = (ins >> 16) & 31u;
        uint32_t opc = (ins >> 12) & 0xfu;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rt = ins & 31u;
        uint64_t addr = getXSP(cpu, rn);
        [[maybe_unused]] AtomicGuard guard;
        if ((ins & 0x3ffffc00u) == 0x38bfc000u) { // LDAPR / LDAPRB / LDAPRH
            setX(cpu, rt, readSized(addr, size));
            return 0;
        }
        uint32_t esize = 8u << size;
        uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
        uint64_t old = readSized(addr, size) & mask;
        uint64_t val = getX(cpu, rs) & mask;
        uint64_t nv = 0;
        switch (opc) {
            case 0: nv = old + val; break;     // LDADD
            case 1: nv = old & ~val; break;    // LDCLR
            case 2: nv = old ^ val; break;     // LDEOR
            case 3: nv = old | val; break;     // LDSET
            case 4: nv = (sext(old, esize) >= sext(val, esize)) ? old : val; break; // LDSMAX
            case 5: nv = (sext(old, esize) <= sext(val, esize)) ? old : val; break; // LDSMIN
            case 6: nv = (old >= val) ? old : val; break; // LDUMAX
            case 7: nv = (old <= val) ? old : val; break; // LDUMIN
            case 8: nv = val; break;           // SWP
            default: return WASMANY_EXIT_UNHANDLED_INS;
        }
        writeSized(addr, size, nv);
        setX(cpu, rt, old);
        return 0;
    }

    uint32_t execExclusive(uint32_t ins) {
        uint32_t size = (ins >> 30) & 3u;
        uint32_t o2 = (ins >> 23) & 1u;
        uint32_t L = (ins >> 22) & 1u;
        uint32_t o1 = (ins >> 21) & 1u;
        uint32_t rs = (ins >> 16) & 31u;
        uint32_t rt2 = (ins >> 10) & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rt = ins & 31u;
        uint64_t addr = getXSP(cpu, rn);

        [[maybe_unused]] AtomicGuard guard;
        // CAS / CASA / CASL / CASAL / CASB / CASH (o2=1, o1=1, rt2=31)
        if (o2 == 1u && o1 == 1u && ((ins >> 24) & 1u) == 0u && ((ins >> 25) & 7u) == 4u && rt2 == 31u) {
            uint64_t old = readSized(addr, size);
            uint64_t cmp = getX(cpu, rs);
            uint64_t mask = (size < 3u) ? ((1ULL << (8u << size)) - 1ULL) : ~0ULL;
            if ((old & mask) == (cmp & mask)) {
                writeSized(addr, size, getX(cpu, rt));
            }
            setX(cpu, rs, old & mask);
            return 0;
        }
        // CASP / CASPA / CASPL / CASPAL (bit31=0, o2=0, o1=1, rt2=31)
        if ((ins >> 31) == 0u && o2 == 0u && o1 == 1u && ((ins >> 24) & 1u) == 0u && ((ins >> 25) & 7u) == 4u && rt2 == 31u) {
            if ((rs & 1u) != 0u || (rt & 1u) != 0u) return WASMANY_EXIT_UNHANDLED_INS;
            if ((size & 1u) == 1u) {
                uint64_t old0 = read64(addr);
                uint64_t old1 = read64(addr + 8);
                if (old0 == getX(cpu, rs) && old1 == getX(cpu, rs + 1u)) {
                    write64(addr, getX(cpu, rt));
                    write64(addr + 8, getX(cpu, rt + 1u));
                }
                setX(cpu, rs, old0);
                setX(cpu, rs + 1u, old1);
            } else {
                uint64_t old0 = read32(addr);
                uint64_t old1 = read32(addr + 4);
                if (static_cast<uint32_t>(old0) == static_cast<uint32_t>(getX(cpu, rs)) &&
                    static_cast<uint32_t>(old1) == static_cast<uint32_t>(getX(cpu, rs + 1u))) {
                    write32(addr, static_cast<uint32_t>(getX(cpu, rt)));
                    write32(addr + 4, static_cast<uint32_t>(getX(cpu, rt + 1u)));
                }
                setX(cpu, rs, old0);
                setX(cpu, rs + 1u, old1);
            }
            return 0;
        }
        // LDXP / STXP / LDAXP / STLXP (bit31=1, o1=1, o2=0)
        if ((ins >> 31) == 1u && o1 == 1u && o2 == 0u) {
            uint64_t step = (size == 3u) ? 8ULL : 4ULL;
            if (L == 1) {
                uint64_t v1 = readSized(addr, size);
                uint64_t v2 = readSized(addr + step, size);
                cpu->excl_valid = 1;
                cpu->excl_addr = addr;
                cpu->excl_val = v1;
                cpu->excl_val2 = v2;
                setX(cpu, rt, v1);
                setX(cpu, rt2, v2);
            } else {
                if (cpu->excl_valid && cpu->excl_addr == addr &&
                    readSized(addr, size) == cpu->excl_val &&
                    readSized(addr + step, size) == cpu->excl_val2) {
                    writeSized(addr, size, getX(cpu, rt));
                    writeSized(addr + step, size, getX(cpu, rt2));
                    setX(cpu, rs, 0);
                } else {
                    setX(cpu, rs, 1);
                }
                cpu->excl_valid = 0;
            }
            return 0;
        }
        // LDXR / STXR / LDAR / STLR / LDAXR / STLXR
        if (L == 1) {
            uint64_t v = readSized(addr, size);
            if (o2 == 0) {
                cpu->excl_valid = 1;
                cpu->excl_addr = addr;
                cpu->excl_val = v;
            }
            setX(cpu, rt, v);
        } else {
            if (o2 == 0) {
                if (cpu->excl_valid && cpu->excl_addr == addr && readSized(addr, size) == cpu->excl_val) {
                    writeSized(addr, size, getX(cpu, rt));
                    setX(cpu, rs, 0);
                } else {
                    setX(cpu, rs, 1);
                }
                cpu->excl_valid = 0;
            } else {
                writeSized(addr, size, getX(cpu, rt));
            }
        }
        return 0;
    }

    uint32_t execSIMDLoadStore(uint32_t ins) {
        uint32_t q = (ins >> 30) & 1u;
        bool isLoad = ((ins >> 22) & 1u) != 0;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rt = ins & 31u;
        uint64_t addr = getXSP(cpu, rn);
        uint64_t bytes = q ? 16ULL : 8ULL;
        if (((ins >> 24) & 1u) == 0) {
            uint32_t opcode = (ins >> 12) & 0xfu;
            uint32_t size = (ins >> 10) & 3u;
            int rpt = 0, selem = 0;
            switch (opcode) {
                case 0x0: rpt = 1; selem = 4; break;
                case 0x2: rpt = 4; selem = 1; break;
                case 0x4: rpt = 1; selem = 3; break;
                case 0x6: rpt = 3; selem = 1; break;
                case 0x7: rpt = 1; selem = 1; break;
                case 0x8: rpt = 1; selem = 2; break;
                case 0xa: rpt = 2; selem = 1; break;
                default: return WASMANY_EXIT_UNHANDLED_INS;
            }
            uint64_t cur = addr;
            if (selem == 1) {
                for (int i = 0; i < rpt; i++) {
                    uint32_t r = (rt + static_cast<uint32_t>(i)) & 31u;
                    if (isLoad) {
                        cpu->v[r][0] = read64(cur);
                        cpu->v[r][1] = q ? read64(cur + 8) : 0;
                    } else {
                        write64(cur, cpu->v[r][0]);
                        if (q) write64(cur + 8, cpu->v[r][1]);
                    }
                    cur += bytes;
                }
            } else {
                uint32_t esize = 8u << size;
                uint64_t ebytes = 1ULL << size;
                uint32_t elems = static_cast<uint32_t>(bytes * 8ULL) / esize;
                uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
                if (isLoad) {
                    uint64_t out_lo[4] = {0, 0, 0, 0};
                    uint64_t out_hi[4] = {0, 0, 0, 0};
                    for (uint32_t e = 0; e < elems; e++) {
                        uint32_t bitOff = e * esize;
                        for (int s = 0; s < selem; s++) {
                            uint64_t val = readSized(cur, size) & mask;
                            if (bitOff < 64u) out_lo[s] |= val << bitOff;
                            else out_hi[s] |= val << (bitOff - 64u);
                            cur += ebytes;
                        }
                    }
                    for (int s = 0; s < selem; s++) {
                        uint32_t r = (rt + static_cast<uint32_t>(s)) & 31u;
                        cpu->v[r][0] = out_lo[s];
                        cpu->v[r][1] = out_hi[s];
                    }
                } else {
                    for (uint32_t e = 0; e < elems; e++) {
                        uint32_t bitOff = e * esize;
                        for (int s = 0; s < selem; s++) {
                            uint32_t r = (rt + static_cast<uint32_t>(s)) & 31u;
                            uint64_t val = (bitOff < 64u)
                                ? ((cpu->v[r][0] >> bitOff) & mask)
                                : ((cpu->v[r][1] >> (bitOff - 64u)) & mask);
                            writeSized(cur, size, val);
                            cur += ebytes;
                        }
                    }
                }
            }
            if ((ins >> 23) & 1u) {
                uint32_t rm = (ins >> 16) & 31u;
                setXSP(cpu, rn, (rm == 31u) ? cur : (addr + getX(cpu, rm)));
            }
            return 0;
        }
        // Single structure LD1..LD4 / ST1..ST4 / LD1R..LD4R (bit 24 == 1)
        if (((ins >> 24) & 1u) == 1u) {
            uint32_t rBit = (ins >> 21) & 1u;
            uint32_t opcode = (ins >> 13) & 7u;
            uint32_t sBit = (ins >> 12) & 1u;
            uint32_t size = (ins >> 10) & 3u;
            int selem = static_cast<int>(((opcode & 1u) << 1) | rBit) + 1;
            if (opcode == 6u || opcode == 7u) { // LD1R..LD4R
                if (!isLoad) return WASMANY_EXIT_UNHANDLED_INS;
                uint32_t scale = size;
                uint32_t esize = 8u << scale;
                uint64_t cur = addr;
                for (int i = 0; i < selem; i++) {
                    uint32_t reg = (rt + static_cast<uint32_t>(i)) & 31u;
                    uint64_t elem = readSized(cur, scale);
                    uint64_t rep = 0;
                    for (uint32_t o = 0; o < 64u; o += esize) rep |= elem << o;
                    cpu->v[reg][0] = rep;
                    cpu->v[reg][1] = q ? rep : 0;
                    cur += 1ULL << scale;
                }
                if ((ins >> 23) & 1u) {
                    uint32_t rm = (ins >> 16) & 31u;
                    setXSP(cpu, rn, (rm == 31u) ? cur : (addr + getX(cpu, rm)));
                }
                return 0;
            }
            uint32_t scale = 0, idx = 0;
            if ((opcode >> 1) == 0u) {
                scale = 0; idx = (q << 3) | (sBit << 2) | size;
            } else if ((opcode >> 1) == 1u) {
                scale = 1; idx = (q << 2) | (sBit << 1) | (size >> 1);
            } else if ((opcode >> 1) == 2u) {
                if ((size & 1u) == 0u) { scale = 2; idx = (q << 1) | sBit; }
                else { scale = 3; idx = q; }
            } else {
                return WASMANY_EXIT_UNHANDLED_INS;
            }
            uint32_t esize = 8u << scale;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            uint32_t bitOff = idx * esize;
            uint64_t cur = addr;
            for (int i = 0; i < selem; i++) {
                uint32_t reg = (rt + static_cast<uint32_t>(i)) & 31u;
                if (isLoad) {
                    uint64_t val = readSized(cur, scale) & mask;
                    if (bitOff < 64u) {
                        cpu->v[reg][0] = (cpu->v[reg][0] & ~(mask << bitOff)) | (val << bitOff);
                    } else {
                        uint32_t bo = bitOff - 64u;
                        cpu->v[reg][1] = (cpu->v[reg][1] & ~(mask << bo)) | (val << bo);
                    }
                } else {
                    uint64_t val = (bitOff < 64u) ? ((cpu->v[reg][0] >> bitOff) & mask)
                                                  : ((cpu->v[reg][1] >> (bitOff - 64u)) & mask);
                    writeSized(cur, scale, val);
                }
                cur += 1ULL << scale;
            }
            if ((ins >> 23) & 1u) {
                uint32_t rm = (ins >> 16) & 31u;
                setXSP(cpu, rn, (rm == 31u) ? cur : (addr + getX(cpu, rm)));
            }
            return 0;
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }

    uint32_t execLoadStore(uint32_t ins, uint64_t pc) {
        uint32_t op0 = (ins >> 28) & 0xfu;
        uint32_t op1 = (ins >> 26) & 1u;
        uint32_t op2 = (ins >> 23) & 3u;
        uint32_t rt = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;

        // 1. Load literal
        if ((ins & 0x3b000000u) == 0x18000000u) {
            uint32_t opc = (ins >> 30) & 3u;
            uint32_t v = (ins >> 26) & 1u;
            int64_t imm19 = sext((ins >> 5) & 0x7ffffu, 19) * 4;
            uint64_t addr = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
            if (v == 1) {
                switch (opc) {
                    case 0: cpu->v[rt][0] = read32(addr); cpu->v[rt][1] = 0; break;
                    case 1: cpu->v[rt][0] = read64(addr); cpu->v[rt][1] = 0; break;
                    case 2: cpu->v[rt][0] = read64(addr); cpu->v[rt][1] = read64(addr + 8); break;
                }
                return 0;
            }
            switch (opc) {
                case 0: setX(cpu, rt, read32(addr)); break;
                case 1: setX(cpu, rt, read64(addr)); break;
                case 2: setX(cpu, rt, static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(read32(addr))))); break;
                case 3: break; // PRFM
            }
            return 0;
        }

        // 2. Load/Store Pair
        if ((ins & 0x3a000000u) == 0x28000000u) {
            uint32_t opc = (ins >> 30) & 3u;
            uint32_t isV = (ins >> 26) & 1u;
            uint32_t mode = (ins >> 23) & 3u;
            bool isLoad = ((ins >> 22) & 1u) != 0;
            int64_t imm7 = sext((ins >> 15) & 0x7fu, 7);
            uint32_t rt2 = (ins >> 10) & 31u;
            uint64_t base = getXSP(cpu, rn);
            uint32_t scale = isV ? (2u + opc) : (opc == 2u ? 3u : 2u);
            int64_t off = static_cast<int64_t>(static_cast<uint64_t>(imm7) << scale);
            uint64_t addr = (mode != 1u) ? static_cast<uint64_t>(static_cast<int64_t>(base) + off) : base;
            uint64_t sz = 1ULL << scale;

            if (isV) {
                if (isLoad) {
                    loadFP(rt, addr, scale);
                    loadFP(rt2, addr + sz, scale);
                } else {
                    storeFP(rt, addr, scale);
                    storeFP(rt2, addr + sz, scale);
                }
            } else if (isLoad) {
                switch (opc) {
                    case 0:
                        setX(cpu, rt, read32(addr));
                        setX(cpu, rt2, read32(addr + 4));
                        break;
                    case 1:
                        setX(cpu, rt, static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(read32(addr)))));
                        setX(cpu, rt2, static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(read32(addr + 4)))));
                        break;
                    case 2:
                        setX(cpu, rt, read64(addr));
                        setX(cpu, rt2, read64(addr + 8));
                        break;
                }
            } else {
                if (opc == 2u) {
                    write64(addr, getX(cpu, rt));
                    write64(addr + 8, getX(cpu, rt2));
                } else {
                    write32(addr, static_cast<uint32_t>(getX(cpu, rt)));
                    write32(addr + 4, static_cast<uint32_t>(getX(cpu, rt2)));
                }
            }
            if (mode == 1u || mode == 3u) {
                setXSP(cpu, rn, static_cast<uint64_t>(static_cast<int64_t>(base) + off));
            }
            return 0;
        }

        // 3. Load/Store register
        if ((ins & 0x3a000000u) == 0x38000000u) {
            uint32_t size = (ins >> 30) & 3u;
            uint32_t isV = (ins >> 26) & 1u;
            uint32_t opc = (ins >> 22) & 3u;
            uint64_t base = getXSP(cpu, rn);

            if (isV == 0 && ((ins >> 24) & 1u) == 0 && ((ins >> 21) & 1u) == 1 && ((ins >> 10) & 3u) == 0) {
                return execAtomic(ins);
            }
            if ((ins & 0xff200400u) == 0xf8200400u) { // LDRAA / LDRAB: the base is never signed here
                uint64_t imm10 = ((ins >> 12) & 0x1ffu) | ((ins >> 13) & 0x200u);
                uint64_t at = base + static_cast<uint64_t>(sext(imm10, 10) * 8);
                setX(cpu, rt, read64(at));
                if ((ins >> 11) & 1u) setXSP(cpu, rn, at);
                return 0;
            }

            uint64_t addr = 0;
            bool writeback = false;
            uint64_t wbVal = 0;

            if ((ins >> 24) & 1u) {
                uint64_t imm12 = (ins >> 10) & 0xfffu;
                uint32_t scale = (isV && (opc & 2u)) ? 4u : size;
                addr = base + (imm12 << scale);
            } else if (((ins >> 21) & 1u) == 1 && ((ins >> 10) & 3u) == 2u) {
                uint32_t rm = (ins >> 16) & 31u;
                uint32_t opt = (ins >> 13) & 7u;
                uint32_t s = (ins >> 12) & 1u;
                uint32_t scale = (isV && (opc & 2u)) ? 4u : size;
                uint32_t sh = s ? scale : 0u;
                addr = base + extend_val(getX(cpu, rm), opt, sh, true);
            } else {
                uint32_t sub = (ins >> 10) & 3u;
                int64_t imm9 = sext((ins >> 12) & 0x1ffu, 9);
                switch (sub) {
                    case 0:
                    case 2:
                        addr = static_cast<uint64_t>(static_cast<int64_t>(base) + imm9);
                        break;
                    case 1:
                        addr = base;
                        writeback = true;
                        wbVal = static_cast<uint64_t>(static_cast<int64_t>(base) + imm9);
                        break;
                    case 3:
                        addr = static_cast<uint64_t>(static_cast<int64_t>(base) + imm9);
                        writeback = true;
                        wbVal = addr;
                        break;
                }
            }

            if (isV) {
                uint32_t scale = (opc & 2u) ? 4u : size;
                if (opc & 1u) loadFP(rt, addr, scale);
                else storeFP(rt, addr, scale);
            } else {
                switch (opc) {
                    case 0: writeSized(addr, size, getX(cpu, rt)); break;
                    case 1: setX(cpu, rt, readSized(addr, size)); break;
                    case 2:
                        switch (size) {
                            case 0: setX(cpu, rt, static_cast<uint64_t>(static_cast<int64_t>(static_cast<int8_t>(read8(addr))))); break;
                            case 1: setX(cpu, rt, static_cast<uint64_t>(static_cast<int64_t>(static_cast<int16_t>(read16(addr))))); break;
                            case 2: setX(cpu, rt, static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(read32(addr))))); break;
                            case 3: break; // PRFM
                        }
                        break;
                    case 3:
                        switch (size) {
                            case 0: setX(cpu, rt, static_cast<uint64_t>(static_cast<uint32_t>(static_cast<int32_t>(static_cast<int8_t>(read8(addr)))))); break;
                            case 1: setX(cpu, rt, static_cast<uint64_t>(static_cast<uint32_t>(static_cast<int32_t>(static_cast<int16_t>(read16(addr)))))); break;
                        }
                        break;
                }
            }
            if (writeback) setXSP(cpu, rn, wbVal);
            return 0;
        }

        // 4. Exclusive / ordered / CAS
        if (op1 == 0 && (op0 & 3u) == 0 && op2 <= 1u) {
            return execExclusive(ins);
        }

        // 5. SIMD LD1/ST1
        if ((ins & 0xbf000000u) == 0x0c000000u || (ins & 0xbf000000u) == 0x0d000000u) {
            return execSIMDLoadStore(ins);
        }

        return WASMANY_EXIT_UNHANDLED_INS;
    }

    uint32_t execDPReg(uint32_t ins) {
        bool sf = (ins >> 31) != 0;
        uint32_t op1 = (ins >> 28) & 1u;
        uint32_t op2 = (ins >> 21) & 0xfu;
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rm = (ins >> 16) & 31u;

        // Logical shifted register
        if (op1 == 0 && (op2 & 8u) == 0) {
            uint32_t opc = (ins >> 29) & 3u;
            uint32_t stype = (ins >> 22) & 3u;
            uint32_t N = (ins >> 21) & 1u;
            uint32_t imm6 = (ins >> 10) & 0x3fu;
            uint64_t a = getX(cpu, rn);
            uint64_t b = shift_val(getX(cpu, rm), stype, imm6, sf);
            if (!sf) {
                a = static_cast<uint32_t>(a);
                b = static_cast<uint32_t>(b);
            }
            if (N) {
                b = ~b;
                if (!sf) b = static_cast<uint32_t>(b);
            }
            uint64_t res = 0;
            switch (opc) {
                case 0: res = a & b; break;
                case 1: res = a | b; break;
                case 2: res = a ^ b; break;
                case 3: {
                    res = a & b;
                    uint32_t nb = sf ? static_cast<uint32_t>(res >> 63)
                                     : (static_cast<uint32_t>(res) >> 31);
                    uint32_t zb = (res == 0) ? 1u : 0u;
                    nzcv = (nb << 31) | (zb << 30);
                    break;
                }
            }
            if (!sf) res = static_cast<uint32_t>(res);
            setX(cpu, rd, res);
            return 0;
        }

        // Add/subtract shifted register
        if (op1 == 0 && (op2 & 9u) == 8u) {
            bool isSub = ((ins >> 30) & 1u) != 0;
            bool setFlags = ((ins >> 29) & 1u) != 0;
            uint32_t stype = (ins >> 22) & 3u;
            uint32_t imm6 = (ins >> 10) & 0x3fu;
            uint64_t a = getX(cpu, rn);
            uint64_t b = shift_val(getX(cpu, rm), stype, imm6, sf);
            uint64_t res = isSub ? subWithFlags(a, b, sf, setFlags)
                                 : addWithFlags(a, b, 0, sf, setFlags);
            setX(cpu, rd, res);
            return 0;
        }

        // Add/subtract extended register
        if (op1 == 0 && (op2 & 9u) == 9u) {
            bool isSub = ((ins >> 30) & 1u) != 0;
            bool setFlags = ((ins >> 29) & 1u) != 0;
            uint32_t opt = (ins >> 13) & 7u;
            uint32_t imm3 = (ins >> 10) & 7u;
            uint64_t a = getXSP(cpu, rn);
            uint64_t b = extend_val(getX(cpu, rm), opt, imm3, sf);
            uint64_t res = isSub ? subWithFlags(a, b, sf, setFlags)
                                 : addWithFlags(a, b, 0, sf, setFlags);
            if (setFlags) setX(cpu, rd, res);
            else setXSP(cpu, rd, res);
            return 0;
        }

        if (op1 == 1) {
            // 3-source (MADD/MSUB/SMADDL/SMULH/UMADDL/UMULH)
            if (op2 & 8u) {
                uint32_t op31 = (ins >> 21) & 7u;
                uint32_t o0 = (ins >> 15) & 1u;
                uint32_t ra = (ins >> 10) & 31u;
                uint64_t a = getX(cpu, rn);
                uint64_t b = getX(cpu, rm);
                uint64_t acc = getX(cpu, ra);
                uint64_t res = 0;
                switch (op31) {
                    case 0:
                        res = (o0 == 0) ? (acc + a * b) : (acc - a * b);
                        if (!sf) res = static_cast<uint32_t>(res);
                        break;
                    case 1: {
                        uint64_t p = static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(a)) *
                                                           static_cast<int64_t>(static_cast<int32_t>(b)));
                        res = (o0 == 0) ? acc + p : acc - p;
                        break;
                    }
                    case 2: {
                        uint64_t hi = umul64_hi(a, b);
                        if (static_cast<int64_t>(a) < 0) hi -= b;
                        if (static_cast<int64_t>(b) < 0) hi -= a;
                        res = hi;
                        break;
                    }
                    case 5: {
                        uint64_t p = static_cast<uint64_t>(static_cast<uint32_t>(a)) *
                                     static_cast<uint64_t>(static_cast<uint32_t>(b));
                        res = (o0 == 0) ? (acc + p) : (acc - p);
                        break;
                    }
                    case 6:
                        res = umul64_hi(a, b);
                        break;
                    default:
                        return WASMANY_EXIT_UNHANDLED_INS;
                }
                setX(cpu, rd, res);
                return 0;
            }

            // Conditional select (CSEL/CSINC/CSINV/CSNEG)
            if (op2 == 4u) {
                uint32_t cc = (ins >> 12) & 0xfu;
                uint32_t op = (ins >> 30) & 1u;
                uint32_t op2b = (ins >> 10) & 3u;
                uint64_t res;
                if (cond(cc)) {
                    res = getX(cpu, rn);
                } else {
                    res = getX(cpu, rm);
                    if (op == 1u) res = ~res;
                    if (op2b == 1u) res++;
                }
                if (!sf) res = static_cast<uint32_t>(res);
                setX(cpu, rd, res);
                return 0;
            }

            // Conditional compare (CCMN / CCMP)
            if (op2 == 2u) {
                bool isSub = ((ins >> 30) & 1u) != 0;
                uint32_t cc = (ins >> 12) & 0xfu;
                uint32_t imm_nzcv = ins & 0xfu;
                bool isImm = ((ins >> 11) & 1u) != 0;
                if (cond(cc)) {
                    uint64_t a = getX(cpu, rn);
                    uint64_t b = isImm ? static_cast<uint64_t>(rm) : getX(cpu, rm);
                    if (isSub) subWithFlags(a, b, sf, true);
                    else addWithFlags(a, b, 0, sf, true);
                } else {
                    nzcv = imm_nzcv << 28;
                }
                return 0;
            }

            if (op2 == 0u && ((ins >> 10) & 0x3fu) != 0u) {
                uint32_t mask, val;
                if ((ins & 0xffe07c10u) == 0xba000400u) { // RMIF
                    mask = ins & 15u;
                    val = static_cast<uint32_t>(ror64(getX(cpu, rn), (ins >> 15) & 0x3fu)) & 15u;
                } else if ((ins & 0xffffbc1fu) == 0x3a00080du) { // SETF8 / SETF16
                    uint32_t x = static_cast<uint32_t>(getX(cpu, rn)), n = ((ins >> 14) & 1u) ? 16u : 8u;
                    uint32_t s = (x >> (n - 1u)) & 1u;
                    mask = 13u;
                    val = (s << 3) | ((x & ((1u << n) - 1u)) == 0u ? 4u : 0u) | (((x >> n) & 1u) ^ s);
                } else return WASMANY_EXIT_UNHANDLED_INS;
                nzcv = (nzcv & ~(mask << 28)) | ((val & mask) << 28);
                return 0;
            }
            // ADC / SBC
            if (op2 == 0u) {
                bool isSub = ((ins >> 30) & 1u) != 0;
                bool setFlags = ((ins >> 29) & 1u) != 0;
                uint64_t carry = (nzcv >> 29) & 1u;
                uint64_t a = getX(cpu, rn);
                uint64_t b = getX(cpu, rm);
                if (isSub) {
                    b = ~b;
                    if (!sf) b &= 0xffffffffULL;
                }
                setX(cpu, rd, addWithFlags(a, b, carry, sf, setFlags));
                return 0;
            }

            // 1-source & 2-source
            if (op2 == 6u) {
                uint32_t s = (ins >> 29) & 1u;
                uint32_t opc = (ins >> 10) & 0x3fu;
                if (((ins >> 30) & 1u) == 1u && s == 0u) { // 1-source
                    if (rm != 0u) { // PAC*, AUT*, XPAC*: guest pointers are never signed
                        return (rm == 1u && sf && opc <= 0x11u) ? 0u : static_cast<uint32_t>(WASMANY_EXIT_UNHANDLED_INS);
                    }
                    uint64_t a = getX(cpu, rn);
                    if (!sf) a = static_cast<uint32_t>(a);
                    uint64_t res = 0;
                    switch (opc) {
                        case 0: res = sf ? rbit64(a) : static_cast<uint64_t>(rbit32(static_cast<uint32_t>(a))); break;
                        case 1:
                            res = ((a & 0x00ff00ff00ff00ffULL) << 8) | ((a & 0xff00ff00ff00ff00ULL) >> 8);
                            if (!sf) res = static_cast<uint32_t>(res);
                            break;
                        case 2: {
                            uint64_t lo = bswap32(static_cast<uint32_t>(a));
                            uint64_t hi = bswap32(static_cast<uint32_t>(a >> 32));
                            res = sf ? (lo | (hi << 32)) : lo;
                            break;
                        }
                        case 3: res = bswap64(a); break;
                        case 4: res = sf ? clz64(a) : clz32(static_cast<uint32_t>(a)); break;
                        case 5: {
                            if (sf) {
                                uint64_t v = (static_cast<int64_t>(a) < 0) ? ~a : a;
                                res = clz64(v) - 1u;
                            } else {
                                uint32_t v = static_cast<uint32_t>(a);
                                if (static_cast<int32_t>(v) < 0) v = ~v;
                                res = clz32(v) - 1u;
                            }
                            break;
                        }
                        default: return WASMANY_EXIT_UNHANDLED_INS;
                    }
                    setX(cpu, rd, res);
                    return 0;
                }
                // 2-source
                uint64_t a = getX(cpu, rn);
                uint64_t b = getX(cpu, rm);
                uint64_t res = 0;
                switch (opc) {
                    case 2: // UDIV
                        if (sf) res = (b != 0) ? (a / b) : 0;
                        else res = (static_cast<uint32_t>(b) != 0)
                                       ? static_cast<uint64_t>(static_cast<uint32_t>(a) / static_cast<uint32_t>(b))
                                       : 0;
                        break;
                    case 3: // SDIV
                        if (sf) {
                            int64_t sa = static_cast<int64_t>(a);
                            int64_t sb = static_cast<int64_t>(b);
                            if (sb == 0) res = 0;
                            else if (a == 0x8000000000000000ULL && sb == -1) res = 0x8000000000000000ULL;
                            else res = static_cast<uint64_t>(sa / sb);
                        } else {
                            int32_t sa = static_cast<int32_t>(a);
                            int32_t sb = static_cast<int32_t>(b);
                            if (sb == 0) res = 0;
                            else if (static_cast<uint32_t>(sa) == 0x80000000u && sb == -1) res = 0x80000000u;
                            else res = static_cast<uint64_t>(static_cast<uint32_t>(sa / sb));
                        }
                        break;
                    case 8: res = sf ? (a << (b & 63u)) : static_cast<uint64_t>(static_cast<uint32_t>(a) << (b & 31u)); break;
                    case 9: res = sf ? (a >> (b & 63u)) : static_cast<uint64_t>(static_cast<uint32_t>(a) >> (b & 31u)); break;
                    case 10: res = sf ? static_cast<uint64_t>(static_cast<int64_t>(a) >> (b & 63u))
                                      : static_cast<uint64_t>(static_cast<uint32_t>(static_cast<int32_t>(a) >> (b & 31u))); break;
                    case 11: res = sf ? ror64(a, static_cast<uint32_t>(b))
                                      : static_cast<uint64_t>(ror32(static_cast<uint32_t>(a), static_cast<uint32_t>(b))); break;
                    case 16: case 17: case 18: case 19:
                    case 20: case 21: case 22: case 23: {
                        uint32_t sz = opc & 3u;
                        if ((sz == 3u) != sf) return WASMANY_EXIT_UNHANDLED_INS;
                        uint32_t poly = (opc >= 20u) ? 0x82F63B78u : 0xEDB88320u;
                        res = crc32_step(static_cast<uint32_t>(a), b, 1u << sz, poly);
                        break;
                    }
                    default: return WASMANY_EXIT_UNHANDLED_INS;
                }
                setX(cpu, rd, res);
                return 0;
            }
        }
        return WASMANY_EXIT_UNHANDLED_INS;
    }

    uint32_t execFPSIMD(uint32_t ins) {
        const uint32_t rd = ins & 31u, old_nzcv = nzcv;
        const uint64_t old_vd[2] = {cpu->v[rd][0], cpu->v[rd][1]};
        if (cpu->fp_mode != 0u && softFP(ins, old_vd, old_nzcv)) return 0u;
        // execSimdExt has every saturating instruction and records QC.
        const bool exact = (cpu->fp_mode & WASMANY_FP_EXACT) != 0u;
        uint32_t status = exact ? execSimdExt(ins) : execFPSIMDCommon(ins);
        if (status == WASMANY_EXIT_UNHANDLED_INS) status = exact ? execFPSIMDCommon(ins) : execSimdExt(ins);
        if (status == WASMANY_EXIT_UNHANDLED_INS) return softFP(ins, old_vd, old_nzcv) ? 0u : status; // BF16
        if (cpu->fp_mode == 0u && (may_hold_nan(cpu->v[rd][0]) || may_hold_nan(cpu->v[rd][1]) || is_minmaxnm(ins)))
            softFP(ins, old_vd, old_nzcv);
        return status;
    }
    // Any 16-bit lane with five exponent bits set: true for a NaN of every size.
    static inline bool may_hold_nan(uint64_t v) {
        return (((v & 0x7c007c007c007c00ULL) + 0x0400040004000400ULL) & 0x8000800080008000ULL) != 0ULL;
    }
    // FMAXNM and FMINNM in all forms: a signalling NaN operand wins, but the fast path may return a number.
    static inline bool is_minmaxnm(uint32_t ins) {
        return (ins & 0xff20ec00u) == 0x1e206800u || (ins & 0x9f20fc00u) == 0x0e20c400u ||
               (ins & 0x9f60fc00u) == 0x0e400400u || (ins & 0x8f3efc00u) == 0x0e30c800u;
    }
    uint32_t execFPSIMDCommon(uint32_t ins) {
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rm = (ins >> 16) & 31u;

        // FP <-> fixed-point
        if ((ins & 0x5f200000u) == 0x1e000000u) {
            bool sf = (ins >> 31) != 0;
            uint32_t ftype = (ins >> 22) & 3u;
            uint32_t opcode = (ins >> 16) & 7u;
            int scale = 64 - static_cast<int>((ins >> 10) & 0x3fu);
            if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
            if (opcode == 2u || opcode == 3u) {
                uint64_t raw = getX(cpu, rn);
                if (!sf) raw = opcode == 2u ? static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(raw))) : static_cast<uint32_t>(raw);
                setF(rd, ftype, fp_ldexp_small(int_to_f64(raw, opcode == 3u, ftype != 1u), -scale));
                return 0;
            }
            if (opcode == 0u || opcode == 1u) {
                double f = fp_trunc(fp_ldexp_small(getF(rn, ftype), scale));
                if (opcode == 0u) {
                    setX(cpu, rd, sf ? static_cast<uint64_t>(fp_to_i64(f))
                                     : static_cast<uint64_t>(static_cast<uint32_t>(fp_to_i32(f))));
                } else {
                    setX(cpu, rd, sf ? fp_to_u64(f) : static_cast<uint64_t>(fp_to_u32(f)));
                }
                return 0;
            }
        }

        // Scalar FP block
        if ((ins & 0x5f200000u) == 0x1e200000u) {
            bool sf = (ins >> 31) != 0;
            uint32_t ftype = (ins >> 22) & 3u;
            uint32_t rmode = (ins >> 19) & 3u;
            uint32_t opcode = (ins >> 16) & 7u;

            // FP 1-source
            if (((ins >> 21) & 1u) == 1u && (ins & 0x00007c00u) == 0x00004000u && ((ins >> 31) & 1u) == 0u) {
                uint32_t opc = (ins >> 15) & 0x3fu;
                if (ftype == 1u) {
                    double v = getD(rn);
                    switch (opc) {
                        case 0: setD(rd, v); return 0;
                        case 1: setD(rd, fp_abs(v)); return 0;
                        case 2: setD(rd, -v); return 0;
                        case 3: setD(rd, fp_sqrt(v)); return 0;
                        case 4: setS(rd, static_cast<float>(v)); return 0;
                        case 7: cpu->v[rd][0] = fp64_to_fp16_bits(cpu->v[rn][0]); cpu->v[rd][1] = 0; return 0;
                        case 8: setD(rd, fp_rint(v)); return 0;
                        case 9: setD(rd, fp_ceil(v)); return 0;
                        case 10: setD(rd, fp_floor(v)); return 0;
                        case 11: setD(rd, fp_trunc(v)); return 0;
                        case 12: setD(rd, fp_round_away(v)); return 0;
                        case 14: case 15: setD(rd, fp_rint(v)); return 0;
                        default: return WASMANY_EXIT_UNHANDLED_INS;
                    }
                }
                if (ftype == 0u) {
                    double v = static_cast<double>(getS(rn));
                    switch (opc) {
                        case 0: setS(rd, static_cast<float>(v)); return 0;
                        case 1: setS(rd, static_cast<float>(fp_abs(v))); return 0;
                        case 2: setS(rd, static_cast<float>(-v)); return 0;
                        case 3: setS(rd, static_cast<float>(fp_sqrt(v))); return 0;
                        case 5: setD(rd, v); return 0;
                        case 7: cpu->v[rd][0] = fp32_to_fp16_bits(static_cast<uint32_t>(cpu->v[rn][0])); cpu->v[rd][1] = 0; return 0;
                        case 8: setS(rd, static_cast<float>(fp_rint(v))); return 0;
                        case 9: setS(rd, static_cast<float>(fp_ceil(v))); return 0;
                        case 10: setS(rd, static_cast<float>(fp_floor(v))); return 0;
                        case 11: setS(rd, static_cast<float>(fp_trunc(v))); return 0;
                        case 12: setS(rd, static_cast<float>(fp_round_away(v))); return 0;
                        case 14: case 15: setS(rd, static_cast<float>(fp_rint(v))); return 0;
                        default: return WASMANY_EXIT_UNHANDLED_INS;
                    }
                }
                if (ftype == 3u) {
                    uint16_t h = static_cast<uint16_t>(cpu->v[rn][0]);
                    switch (opc) {
                        case 0: cpu->v[rd][0] = h; cpu->v[rd][1] = 0; return 0;
                        case 1: cpu->v[rd][0] = h & 0x7fffu; cpu->v[rd][1] = 0; return 0;
                        case 2: cpu->v[rd][0] = h ^ 0x8000u; cpu->v[rd][1] = 0; return 0;
                        case 4: cpu->v[rd][0] = fp16_to_fp32_bits(h); cpu->v[rd][1] = 0; return 0;
                        case 5: cpu->v[rd][0] = fp16_to_fp64_bits(h); cpu->v[rd][1] = 0; return 0;
                        default: return WASMANY_EXIT_UNHANDLED_INS;
                    }
                }
            }
            if ((ins & 0xfffffc00u) == 0x1e7e0000u) { // FJCVTZS Wd, Dn
                bool exact = false;
                const uint64_t d = cpu->v[rn][0];
                const bool flush = ((cpu->fpcr >> 24) & 1u) != 0u;
                uint32_t val = fjcvtzs_eval(d, &exact, flush);
                if (cpu->fp_mode != 0u) cpu->fpsr |= fjcvtzs_flags(d, exact, flush);
                setX(cpu, rd, val);
                nzcv = exact ? 0x40000000u : 0u;
                return 0;
            }

            // FP Compare
            if ((ins & 0x7f20fc07u) == 0x1e202000u) {
                uint32_t opc2 = (ins >> 3) & 3u;
                if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
                double a = getF(rn, ftype);
                double b = (opc2 & 1u) ? 0.0 : getF(rm, ftype);
                if (is_nan_f64(a) || is_nan_f64(b)) nzcv = 0x30000000u; // C=1, V=1
                else if (a == b) nzcv = 0x60000000u;                     // Z=1, C=1
                else if (a < b) nzcv = 0x80000000u;                      // N=1
                else nzcv = 0x20000000u;                                 // C=1
                return 0;
            }

            // FMOV imm8
            if ((ins & 0x7f201fe0u) == 0x1e201000u) {
                double v = decode_fp_imm8((ins >> 13) & 0xffu);
                if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
                setF(rd, ftype, v);
                return 0;
            }

            // FCCMP / FCCMPE
            if ((ins & 0x7f200c00u) == 0x1e200400u) {
                if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
                uint32_t cc = (ins >> 12) & 0xfu;
                uint32_t imm_nzcv = ins & 0xfu;
                if (cond(cc)) {
                    double a = getF(rn, ftype), b = getF(rm, ftype);
                    if (is_nan_f64(a) || is_nan_f64(b)) nzcv = 0x30000000u;
                    else if (a == b) nzcv = 0x60000000u;
                    else if (a < b) nzcv = 0x80000000u;
                    else nzcv = 0x20000000u;
                } else {
                    nzcv = imm_nzcv << 28;
                }
                return 0;
            }

            // FCSEL
            if ((ins & 0x7f200c00u) == 0x1e200c00u) {
                uint32_t cc = (ins >> 12) & 0xfu;
                uint32_t src = cond(cc) ? rn : rm;
                if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
                uint64_t keep = ftype == 1u ? ~0ULL : (ftype == 0u ? 0xffffffffULL : 0xffffULL);
                cpu->v[rd][0] = cpu->v[src][0] & keep;
                cpu->v[rd][1] = 0;
                return 0;
            }

            // FP 2-source
            if ((ins & 0x7f200c00u) == 0x1e200800u) {
                uint32_t opc = (ins >> 12) & 0xfu;
                if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
                double a = getF(rn, ftype), b = getF(rm, ftype);
                double r = 0.0;
                switch (opc) {
                    case 0: r = a * b; break;
                    case 1: r = a / b; break;
                    case 2: r = a + b; break;
                    case 3: r = a - b; break;
                    case 4: r = fp_max(a, b); break;
                    case 5: r = fp_min(a, b); break;
                    case 6: r = fp_maxnm(a, b); break;
                    case 7: r = fp_minnm(a, b); break;
                    case 8: r = -(a * b); break;
                    default: return WASMANY_EXIT_UNHANDLED_INS;
                }
                setF(rd, ftype, r);
                return 0;
            }

            // FP <-> Int & FMOV GPR<->FP
            if ((ins & 0x5f20fc00u) == 0x1e200000u) {
                if (ftype == 2u) {
                    if (sf && rmode == 1u && opcode == 6u) {
                        setX(cpu, rd, cpu->v[rn][1]);
                        return 0;
                    }
                    if (sf && rmode == 1u && opcode == 7u) {
                        cpu->v[rd][1] = getX(cpu, rn);
                        return 0;
                    }
                    return WASMANY_EXIT_UNHANDLED_INS;
                }
                switch (opcode) {
                    case 0:
                    case 1: {
                        double f = (ftype == 1u) ? getD(rn)
                                 : ((ftype == 0u) ? static_cast<double>(getS(rn))
                                                  : u64_to_f64(fp16_to_fp64_bits(static_cast<uint16_t>(cpu->v[rn][0]))));
                        switch (rmode) {
                            case 0: f = fp_rint(f); break;
                            case 1: f = fp_ceil(f); break;
                            case 2: f = fp_floor(f); break;
                            case 3: f = fp_trunc(f); break;
                        }
                        if (opcode == 0u) {
                            setX(cpu, rd, sf ? static_cast<uint64_t>(fp_to_i64(f))
                                             : static_cast<uint64_t>(static_cast<uint32_t>(fp_to_i32(f))));
                        } else {
                            setX(cpu, rd, sf ? fp_to_u64(f) : static_cast<uint64_t>(fp_to_u32(f)));
                        }
                        return 0;
                    }
                    case 4:
                    case 5: {
                        if (rmode != 0u) return WASMANY_EXIT_UNHANDLED_INS;
                        double f = fp_round_away(getF(rn, ftype));
                        if (opcode == 4u) {
                            setX(cpu, rd, sf ? static_cast<uint64_t>(fp_to_i64(f))
                                             : static_cast<uint64_t>(static_cast<uint32_t>(fp_to_i32(f))));
                        } else {
                            setX(cpu, rd, sf ? fp_to_u64(f) : static_cast<uint64_t>(fp_to_u32(f)));
                        }
                        return 0;
                    }
                    case 2:
                    case 3: {
                        uint64_t raw = getX(cpu, rn);
                        if (!sf) raw = opcode == 2u ? static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(raw))) : static_cast<uint32_t>(raw);
                        setF(rd, ftype, int_to_f64(raw, opcode == 3u, ftype != 1u));
                        return 0;
                    }
                    case 6: // FMOV GPR <- FP
                        if (rmode != 0u) return WASMANY_EXIT_UNHANDLED_INS;
                        setX(cpu, rd, (ftype == 1u) ? cpu->v[rn][0]
                                    : ((ftype == 0u) ? static_cast<uint32_t>(cpu->v[rn][0])
                                                     : static_cast<uint16_t>(cpu->v[rn][0])));
                        return 0;
                    case 7: // FMOV FP <- GPR
                        if (rmode != 0u) return WASMANY_EXIT_UNHANDLED_INS;
                        cpu->v[rd][0] = (ftype == 1u) ? getX(cpu, rn)
                                      : ((ftype == 0u) ? static_cast<uint32_t>(getX(cpu, rn))
                                                       : static_cast<uint16_t>(getX(cpu, rn)));
                        cpu->v[rd][1] = 0;
                        return 0;
                }
            }
        }

        // FP 3-source (FMADD/FMSUB/FNMADD/FNMSUB)
        if ((ins & 0x7f000000u) == 0x1f000000u) {
            uint32_t ftype = (ins >> 22) & 3u;
            uint32_t o1 = (ins >> 21) & 1u;
            uint32_t o0 = (ins >> 15) & 1u;
            uint32_t ra = (ins >> 10) & 31u;
            if (ftype == 2u) return WASMANY_EXIT_UNHANDLED_INS;
            double a = getF(rn, ftype), b = getF(rm, ftype), acc = getF(ra, ftype);
            if (o0 != o1) a = -a;   // FMSUB, FNMADD
            if (o1 == 1u) acc = -acc; // FNMADD, FNMSUB
            setF(rd, ftype, ftype == 1u ? fp_fma64(a, b, acc) : fp_fused(a, b, acc));
            return 0;
        }

        // SIMD scalar FCVT{N,P,M,Z,A}{S,U}
        if ((ins & 0x5f3ffc00u) == 0x5e21a800u || (ins & 0x5f3ffc00u) == 0x5e21b800u || (ins & 0x5fbffc00u) == 0x5e21c800u) {
            uint32_t u = (ins >> 29) & 1u;
            uint32_t sz = (ins >> 22) & 1u;
            uint32_t hi = (ins >> 23) & 1u;
            uint32_t op = (ins >> 12) & 0x1fu;
            double f = (sz == 1u) ? getD(rn) : static_cast<double>(getS(rn));
            if (op == 0x1au && hi == 0u) f = fp_rint(f);
            else if (op == 0x1au && hi == 1u) f = fp_ceil(f);
            else if (op == 0x1bu && hi == 0u) f = fp_floor(f);
            else if (op == 0x1bu && hi == 1u) f = fp_trunc(f);
            else if (op == 0x1cu && hi == 0u) f = fp_round_away(f);
            if (sz == 1u) {
                cpu->v[rd][0] = (u == 0u) ? static_cast<uint64_t>(fp_to_i64(f)) : fp_to_u64(f);
            } else {
                cpu->v[rd][0] = (u == 0u) ? static_cast<uint64_t>(static_cast<uint32_t>(fp_to_i32(f)))
                                          : static_cast<uint64_t>(fp_to_u32(f));
            }
            cpu->v[rd][1] = 0;
            return 0;
        }

        // Advanced SIMD modified immediate
        if ((ins & 0x9ff80c00u) == 0x0f000400u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t op = (ins >> 29) & 1u;
            uint32_t cmode = (ins >> 12) & 0xfu;
            uint64_t imm8 = (static_cast<uint64_t>((ins >> 16) & 7u) << 5) | ((ins >> 5) & 0x1fu);
            uint64_t val = 0;
            uint32_t kind = 0; // 0=mov, 1=mvn, 2=orr, 3=bic
            if ((cmode & 0x9u) == 0x0u) {
                uint32_t sh = (cmode >> 1) * 8u;
                uint64_t w = (imm8 << sh) & 0xffffffffULL;
                val = w | (w << 32);
                if (op) kind = 1;
            } else if ((cmode & 0x9u) == 0x1u) {
                uint32_t sh = (cmode >> 1) * 8u;
                uint64_t w = (imm8 << sh) & 0xffffffffULL;
                val = w | (w << 32);
                kind = op ? 3u : 2u;
            } else if ((cmode & 0xdu) == 0x8u) {
                uint32_t sh = ((cmode >> 1) & 1u) * 8u;
                uint64_t h = (imm8 << sh) & 0xffffULL;
                val = h | (h << 16) | (h << 32) | (h << 48);
                if (op) kind = 1;
            } else if ((cmode & 0xdu) == 0x9u) {
                uint32_t sh = ((cmode >> 1) & 1u) * 8u;
                uint64_t h = (imm8 << sh) & 0xffffULL;
                val = h | (h << 16) | (h << 32) | (h << 48);
                kind = op ? 3u : 2u;
            } else if ((cmode & 0xeu) == 0xcu) {
                uint32_t sh = ((cmode & 1u) + 1u) * 8u;
                uint64_t w = ((imm8 << sh) | ((1ULL << sh) - 1ULL)) & 0xffffffffULL;
                val = w | (w << 32);
                if (op) kind = 1;
            } else if (cmode == 0xeu && op == 0u) {
                val = imm8 * 0x0101010101010101ULL;
            } else if (cmode == 0xeu && op == 1u) {
                for (int i = 0; i < 8; i++) {
                    if ((imm8 >> i) & 1ULL) val |= 0xffULL << (i * 8);
                }
            } else if (cmode == 0xfu) {
                if (op == 0u) {
                    uint64_t w = f32_to_bits(static_cast<float>(decode_fp_imm8(static_cast<uint32_t>(imm8))));
                    val = w | (w << 32);
                } else {
                    val = f64_to_bits(decode_fp_imm8(static_cast<uint32_t>(imm8)));
                }
            }
            auto apply = [&](uint64_t cur) -> uint64_t {
                switch (kind) {
                    case 1: return ~val;
                    case 2: return cur | val;
                    case 3: return cur & ~val;
                    default: return val;
                }
            };
            cpu->v[rd][0] = apply(cpu->v[rd][0]);
            cpu->v[rd][1] = q ? apply(cpu->v[rd][1]) : 0;
            return 0;
        }

        // Advanced SIMD shift by immediate (vector: bit28=0, scalar: bit30=1, bit28=1)
        if ((((ins & 0x9f800400u) == 0x0f000400u) || ((ins & 0xdf800400u) == 0x5f000400u)) && ((ins >> 19) & 0xfu) != 0u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t immh = (ins >> 19) & 0xfu;
            uint32_t immb = (ins >> 16) & 7u;
            uint32_t opcode = (ins >> 11) & 0x1fu;
            uint32_t imm7 = (immh << 3) | immb;
            bool scalar = ((ins >> 28) & 1u) != 0u;
            uint32_t esize = (immh & 8u) ? 64u : ((immh & 4u) ? 32u : ((immh & 2u) ? 16u : 8u));
            uint32_t lsh = imm7 - esize;
            uint32_t rsh = 2u * esize - imm7;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);

            if (!scalar && opcode == 0x14u && esize < 64u) { // SSHLL / USHLL
                uint64_t srcWord = q ? cpu->v[rn][1] : cpu->v[rn][0];
                uint32_t dstEsize = esize * 2u;
                uint64_t dstMask = (dstEsize == 64u) ? ~0ULL : ((1ULL << dstEsize) - 1ULL);
                uint32_t lanes = 64u / esize;
                uint64_t out0 = 0, out1 = 0;
                for (uint32_t l = 0; l < lanes; l++) {
                    uint64_t elem = (srcWord >> (l * esize)) & mask;
                    uint64_t wide = (u == 0u) ? (static_cast<uint64_t>(sext(elem, esize)) & dstMask) : elem;
                    wide = (wide << lsh) & dstMask;
                    uint32_t bp = l * dstEsize;
                    if (bp < 64u) out0 |= wide << bp;
                    else out1 |= wide << (bp - 64u);
                }
                cpu->v[rd][0] = out0;
                cpu->v[rd][1] = out1;
                return 0;
            }
            if (!scalar && opcode == 0x10u && u == 0u && esize < 64u) { // SHRN(2)
                uint32_t srcEsize = esize * 2u;
                uint64_t srcMask = (srcEsize == 64u) ? ~0ULL : ((1ULL << srcEsize) - 1ULL);
                uint32_t lanes = 64u / esize;
                uint64_t packed = 0;
                for (uint32_t l = 0; l < lanes; l++) {
                    uint32_t bp = l * srcEsize;
                    uint64_t elem = (bp < 64u) ? ((cpu->v[rn][0] >> bp) & srcMask)
                                               : ((cpu->v[rn][1] >> (bp - 64u)) & srcMask);
                    packed |= ((elem >> rsh) & mask) << (l * esize);
                }
                if (q == 0u) {
                    cpu->v[rd][0] = packed;
                    cpu->v[rd][1] = 0;
                } else {
                    cpu->v[rd][1] = packed;
                }
                return 0;
            }
            if ((!scalar || esize == 64u) && (opcode == 0x00u || opcode == 0x02u || opcode == 0x04u || opcode == 0x06u || opcode == 0x0au || (opcode == 0x08u && u == 1u))) {
                int words = (q && !scalar) ? 2 : 1;
                uint32_t lanes = 64u / esize;
                uint64_t out[2] = {0, 0};
                auto shrElem = [&](uint64_t a, bool round) -> uint64_t {
                    uint64_t rndBit = (round && rsh > 0u && rsh <= esize) ? ((a >> (rsh - 1u)) & 1ULL) : 0ULL;
                    if (u == 0u) {
                        int64_t sa = sext(a, esize);
                        int64_t shifted = (rsh >= esize) ? ((sa < 0) ? -1LL : 0LL) : (sa >> rsh);
                        return static_cast<uint64_t>(shifted + static_cast<int64_t>(rndBit)) & mask;
                    }
                    uint64_t shifted = (rsh < esize) ? (a >> rsh) : 0ULL;
                    return (shifted + rndBit) & mask;
                };
                for (int w = 0; w < words; w++) {
                    uint64_t srcW = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                    uint64_t dstW = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                    uint64_t res = 0;
                    for (uint32_t l = 0; l < lanes; l++) {
                        uint32_t sh = l * esize;
                        uint64_t a = (srcW >> sh) & mask;
                        uint64_t d = (dstW >> sh) & mask;
                        uint64_t r = 0;
                        if (opcode == 0x00u) {
                            r = shrElem(a, false);
                        } else if (opcode == 0x02u) {
                            r = (d + shrElem(a, false)) & mask;
                        } else if (opcode == 0x04u) {
                            r = shrElem(a, true);
                        } else if (opcode == 0x06u) {
                            r = (d + shrElem(a, true)) & mask;
                        } else if (opcode == 0x0au) {
                            if (u == 0u) r = (a << lsh) & mask;
                            else {
                                uint64_t loMask = (lsh == 64u) ? ~0ULL : ((1ULL << lsh) - 1ULL);
                                r = ((a << lsh) | (d & loMask)) & mask;
                            }
                        } else {
                            uint32_t keep = esize - rsh;
                            uint64_t loKeep = (keep == 64u) ? ~0ULL : ((1ULL << keep) - 1ULL);
                            uint64_t shifted = (rsh < esize) ? (a >> rsh) : 0ULL;
                            r = (shifted | (d & (mask & ~loKeep))) & mask;
                        }
                        res |= (r & mask) << sh;
                    }
                    out[w] = res;
                }
                cpu->v[rd][0] = out[0];
                cpu->v[rd][1] = out[1];
                return 0;
            }
        }

        // DUP general
        if ((ins & 0xbfe0fc00u) == 0x0e000c00u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t tz = ctz32(imm5);
            if (tz > 3u || (q == 0u && tz == 3u)) return WASMANY_EXIT_UNHANDLED_INS;
            uint64_t v = getX(cpu, rn);
            uint64_t out = v;
            if (tz == 0u) out = (v & 0xffULL) * 0x0101010101010101ULL;
            else if (tz == 1u) out = (v & 0xffffULL) * 0x0001000100010001ULL;
            else if (tz == 2u) { uint64_t s = v & 0xffffffffULL; out = s | (s << 32); }
            cpu->v[rd][0] = out;
            cpu->v[rd][1] = q ? out : 0;
            return 0;
        }
        // SMOV
        if ((ins & 0xbfe0fc00u) == 0x0e002c00u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t tz = ctz32(imm5);
            if (tz > 2u || (q == 0u && tz == 2u)) return WASMANY_EXIT_UNHANDLED_INS;
            uint32_t idx = imm5 >> (tz + 1u);
            uint32_t esize = 8u << tz;
            uint32_t bitOff = idx * esize;
            uint64_t word = (bitOff < 64u) ? (cpu->v[rn][0] >> bitOff) : (cpu->v[rn][1] >> (bitOff - 64u));
            int64_t sval = sext(word, esize);
            setX(cpu, rd, q ? static_cast<uint64_t>(sval) : static_cast<uint64_t>(static_cast<uint32_t>(sval)));
            return 0;
        }
        // UMOV
        if ((ins & 0xbfe0fc00u) == 0x0e003c00u) {
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t tz = ctz32(imm5);
            if (tz > 3u) return WASMANY_EXIT_UNHANDLED_INS;
            uint32_t idx = imm5 >> (tz + 1u);
            uint32_t bitOff = idx * (8u << tz);
            uint64_t word = (bitOff < 64u) ? (cpu->v[rn][0] >> bitOff) : (cpu->v[rn][1] >> (bitOff - 64u));
            if (tz < 3u) word &= (1ULL << (8u << tz)) - 1ULL;
            setX(cpu, rd, word);
            return 0;
        }
        // INS general
        if ((ins & 0xffe0fc00u) == 0x4e001c00u) {
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t tz = ctz32(imm5);
            if (tz > 3u) return WASMANY_EXIT_UNHANDLED_INS;
            uint32_t idx = imm5 >> (tz + 1u);
            uint32_t esize = 8u << tz;
            uint32_t bitOff = idx * esize;
            uint64_t v = getX(cpu, rn);
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            if (bitOff < 64u) {
                cpu->v[rd][0] = (cpu->v[rd][0] & ~(mask << bitOff)) | ((v & mask) << bitOff);
            } else {
                uint32_t bo = bitOff - 64u;
                cpu->v[rd][1] = (cpu->v[rd][1] & ~(mask << bo)) | ((v & mask) << bo);
            }
            return 0;
        }
        // INS element (0110 1110 000 imm5 0 imm4 1 Rn Rd)
        if ((ins & 0xffe08400u) == 0x6e000400u) {
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t imm4 = (ins >> 11) & 0xfu;
            uint32_t tz = ctz32(imm5);
            if (tz > 3u) return WASMANY_EXIT_UNHANDLED_INS;
            uint32_t dstIdx = imm5 >> (tz + 1u);
            uint32_t srcIdx = imm4 >> tz;
            uint32_t esize = 8u << tz;
            uint32_t srcBit = srcIdx * esize;
            uint32_t dstBit = dstIdx * esize;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            uint64_t elem = (srcBit < 64u)
                ? ((cpu->v[rn][0] >> srcBit) & mask)
                : ((cpu->v[rn][1] >> (srcBit - 64u)) & mask);
            if (dstBit < 64u) {
                cpu->v[rd][0] = (cpu->v[rd][0] & ~(mask << dstBit)) | (elem << dstBit);
            } else {
                uint32_t bo = dstBit - 64u;
                cpu->v[rd][1] = (cpu->v[rd][1] & ~(mask << bo)) | (elem << bo);
            }
            return 0;
        }
        // DUP scalar (0101 1110 000 imm5 000001 Rn Rd)
        if ((ins & 0xffe0fc00u) == 0x5e000400u) {
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t tz = ctz32(imm5);
            if (tz > 3u) return WASMANY_EXIT_UNHANDLED_INS;
            uint32_t idx = imm5 >> (tz + 1u);
            uint32_t esize = 8u << tz;
            uint32_t bitOff = idx * esize;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            uint64_t elem = (bitOff < 64u)
                ? ((cpu->v[rn][0] >> bitOff) & mask)
                : ((cpu->v[rn][1] >> (bitOff - 64u)) & mask);
            cpu->v[rd][0] = elem;
            cpu->v[rd][1] = 0;
            return 0;
        }
        // DUP element (bit 29 == 0)
        if ((ins & 0xbfe0fc00u) == 0x0e000400u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t imm5 = (ins >> 16) & 0x1fu;
            uint32_t tz = ctz32(imm5);
            if (tz > 3u || (q == 0u && tz == 3u)) return WASMANY_EXIT_UNHANDLED_INS;
            uint32_t idx = imm5 >> (tz + 1u);
            uint32_t esize = 8u << tz;
            uint32_t bitOff = idx * esize;
            uint64_t elem = (bitOff < 64u) ? (cpu->v[rn][0] >> bitOff) : (cpu->v[rn][1] >> (bitOff - 64u));
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            elem &= mask;
            uint64_t out = 0;
            for (uint32_t o = 0; o < 64u; o += esize) out |= elem << o;
            cpu->v[rd][0] = out;
            cpu->v[rd][1] = q ? out : 0;
            return 0;
        }
        // EXT
        if ((ins & 0xbfe08400u) == 0x2e000000u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t imm4 = (ins >> 11) & 0xfu;
            uint8_t buf[32];
            if (q == 0u) {
                st64_le(buf, cpu->v[rn][0]);
                st64_le(buf + 8, cpu->v[rm][0]);
                cpu->v[rd][0] = ld64_le(buf + (imm4 & 7u));
                cpu->v[rd][1] = 0;
            } else {
                st64_le(buf, cpu->v[rn][0]);
                st64_le(buf + 8, cpu->v[rn][1]);
                st64_le(buf + 16, cpu->v[rm][0]);
                st64_le(buf + 24, cpu->v[rm][1]);
                cpu->v[rd][0] = ld64_le(buf + imm4);
                cpu->v[rd][1] = ld64_le(buf + imm4 + 8);
            }
            return 0;
        }
        // TBL / TBX
        if ((ins & 0xbfe09c00u) == 0x0e000000u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t nregs = ((ins >> 13) & 3u) + 1u;
            bool isTbx = ((ins >> 12) & 1u) != 0;
            uint8_t table[64];
            for (uint32_t r = 0; r < nregs; r++) {
                uint32_t reg = (rn + r) & 31u;
                st64_le(table + r * 16, cpu->v[reg][0]);
                st64_le(table + r * 16 + 8, cpu->v[reg][1]);
            }
            uint32_t limit = nregs * 16u;
            uint32_t bytesOut = q ? 16u : 8u;
            uint8_t out[16];
            if (isTbx) {
                st64_le(out, cpu->v[rd][0]);
                st64_le(out + 8, cpu->v[rd][1]);
            } else {
                st64_le(out, 0);
                st64_le(out + 8, 0);
            }
            uint8_t idxs[16];
            st64_le(idxs, cpu->v[rm][0]);
            st64_le(idxs + 8, cpu->v[rm][1]);
            for (uint32_t i = 0; i < bytesOut; i++) {
                if (idxs[i] < limit) out[i] = table[idxs[i]];
            }
            cpu->v[rd][0] = ld64_le(out);
            cpu->v[rd][1] = q ? ld64_le(out + 8) : 0;
            return 0;
        }
        // ADDP scalar Dd, Vn.2D
        if ((ins & 0xfffffc00u) == 0x5ef1b800u) {
            cpu->v[rd][0] = cpu->v[rn][0] + cpu->v[rn][1];
            cpu->v[rd][1] = 0;
            return 0;
        }
        // Across lanes (SMAXV/UMAXV/SMINV/UMINV/ADDV)
        if ((ins & 0x9f3e0c00u) == 0x0e300800u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t op = (ins >> 12) & 0x1fu;
            uint32_t esize = 8u << size;
            uint32_t lpw = 64u / esize;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            uint32_t words = q ? 2u : 1u;
            uint64_t vals[16];
            uint32_t cnt = 0;
            for (uint32_t w = 0; w < words; w++) {
                uint64_t vw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                for (uint32_t l = 0; l < lpw; l++) vals[cnt++] = (vw >> (l * esize)) & mask;
            }
            uint64_t acc = 0;
            bool matched = true;
            if (op == 0x0au && u == 1u) {
                acc = vals[0];
                for (uint32_t i = 1; i < cnt; i++) if (vals[i] > acc) acc = vals[i];
            } else if (op == 0x0au && u == 0u) {
                int64_t sacc = sext(vals[0], esize);
                for (uint32_t i = 1; i < cnt; i++) { int64_t sv = sext(vals[i], esize); if (sv > sacc) sacc = sv; }
                acc = static_cast<uint64_t>(sacc) & mask;
            } else if (op == 0x1au && u == 1u) {
                acc = vals[0];
                for (uint32_t i = 1; i < cnt; i++) if (vals[i] < acc) acc = vals[i];
            } else if (op == 0x1au && u == 0u) {
                int64_t sacc = sext(vals[0], esize);
                for (uint32_t i = 1; i < cnt; i++) { int64_t sv = sext(vals[i], esize); if (sv < sacc) sacc = sv; }
                acc = static_cast<uint64_t>(sacc) & mask;
            } else if (op == 0x1bu && u == 0u) {
                for (uint32_t i = 0; i < cnt; i++) acc = (acc + vals[i]) & mask;
            } else {
                matched = false;
            }
            if (matched) {
                cpu->v[rd][0] = acc & mask;
                cpu->v[rd][1] = 0;
                return 0;
            }
        }
        // Two-register miscellaneous
        if ((ins & 0x9f3e0c00u) == 0x0e200800u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t op = (ins >> 12) & 0x1fu;

            if ((op == 0x00u && size <= 2u) || (op == 0x01u && u == 0u && size == 0u)) {
                uint32_t cbits = (op == 0x01u) ? 16u : ((u == 1u) ? 32u : 64u);
                uint32_t esize = 8u << size;
                if (esize < cbits) {
                    uint64_t mask = (1ULL << esize) - 1ULL;
                    uint32_t epc = cbits / esize;
                    uint32_t cpw = 64u / cbits;
                    auto revW = [&](uint64_t w) -> uint64_t {
                        uint64_t out = 0;
                        for (uint32_t ci = 0; ci < cpw; ci++) {
                            uint32_t base = ci * cbits;
                            for (uint32_t ei = 0; ei < epc; ei++) {
                                uint64_t e = (w >> (base + ei * esize)) & mask;
                                out |= e << (base + (epc - 1u - ei) * esize);
                            }
                        }
                        return out;
                    };
                    cpu->v[rd][0] = revW(cpu->v[rn][0]);
                    cpu->v[rd][1] = q ? revW(cpu->v[rn][1]) : 0;
                    return 0;
                }
            }
            if (op == 0x13u && u == 1u && size <= 2u) { // SHLL / SHLL2
                uint64_t src = q ? cpu->v[rn][1] : cpu->v[rn][0];
                uint32_t esize = 8u << size;
                uint32_t dstEsize = esize * 2u;
                uint32_t laneCnt = 64u / esize;
                uint64_t mask = (1ULL << esize) - 1ULL;
                uint64_t lo = 0ULL, hi = 0ULL;
                for (uint32_t l = 0; l < laneCnt; l++) {
                    uint64_t v = ((src >> (l * esize)) & mask) << esize;
                    uint32_t bp = l * dstEsize;
                    if (bp < 64u) lo |= v << bp;
                    else hi |= v << (bp - 64u);
                }
                cpu->v[rd][0] = lo;
                cpu->v[rd][1] = hi;
                return 0;
            }
            if (op == 0x16u && size <= 1u) { // FCVTN / FCVTN2 & FCVTXN / FCVTXN2
                if (u == 0u && size == 0u) {
                    uint64_t packed = 0ULL;
                    for (uint32_t i = 0; i < 4u; i++) {
                        uint64_t w = (i < 2u) ? cpu->v[rn][0] : cpu->v[rn][1];
                        uint32_t s = static_cast<uint32_t>(w >> ((i & 1u) * 32u));
                        packed |= static_cast<uint64_t>(fp32_to_fp16_bits(s)) << (i * 16u);
                    }
                    if (q) cpu->v[rd][1] = packed;
                    else { cpu->v[rd][0] = packed; cpu->v[rd][1] = 0; }
                    return 0;
                }
                if (size == 1u) {
                    uint32_t f0 = (u == 1u) ? fp64_to_fp32_rodd_bits(cpu->v[rn][0])
                                            : f32_to_bits(static_cast<float>(bits_to_f64(cpu->v[rn][0])));
                    uint32_t f1 = (u == 1u) ? fp64_to_fp32_rodd_bits(cpu->v[rn][1])
                                            : f32_to_bits(static_cast<float>(bits_to_f64(cpu->v[rn][1])));
                    uint64_t packed = static_cast<uint64_t>(f0) | (static_cast<uint64_t>(f1) << 32);
                    if (q) cpu->v[rd][1] = packed;
                    else { cpu->v[rd][0] = packed; cpu->v[rd][1] = 0; }
                    return 0;
                }
            }
            if (op == 0x17u && u == 0u && size <= 1u) { // FCVTL / FCVTL2
                uint64_t src = q ? cpu->v[rn][1] : cpu->v[rn][0];
                if (size == 0u) {
                    cpu->v[rd][0] = static_cast<uint64_t>(fp16_to_fp32_bits(static_cast<uint16_t>(src))) |
                                    (static_cast<uint64_t>(fp16_to_fp32_bits(static_cast<uint16_t>(src >> 16))) << 32);
                    cpu->v[rd][1] = static_cast<uint64_t>(fp16_to_fp32_bits(static_cast<uint16_t>(src >> 32))) |
                                    (static_cast<uint64_t>(fp16_to_fp32_bits(static_cast<uint16_t>(src >> 48))) << 32);
                } else {
                    cpu->v[rd][0] = f64_to_bits(static_cast<double>(bits_to_f32(static_cast<uint32_t>(src))));
                    cpu->v[rd][1] = f64_to_bits(static_cast<double>(bits_to_f32(static_cast<uint32_t>(src >> 32))));
                }
                return 0;
            }
            if (op == 0x05u && u == 1u && size == 0u) { // NOT
                cpu->v[rd][0] = ~cpu->v[rn][0];
                cpu->v[rd][1] = q ? ~cpu->v[rn][1] : 0;
                return 0;
            }
            if (op == 0x05u && u == 1u && size == 1u) { // RBIT
                auto revB = [](uint64_t w) -> uint64_t {
                    uint64_t out = 0;
                    for (int i = 0; i < 8; i++) out |= static_cast<uint64_t>(rbit8(static_cast<uint8_t>(w >> (i * 8)))) << (i * 8);
                    return out;
                };
                cpu->v[rd][0] = revB(cpu->v[rn][0]);
                cpu->v[rd][1] = q ? revB(cpu->v[rn][1]) : 0;
                return 0;
            }
            if (op == 0x05u && u == 0u && size == 0u) { // CNT
                auto cntB = [](uint64_t w) -> uint64_t {
                    uint64_t out = 0;
                    for (int i = 0; i < 8; i++) out |= static_cast<uint64_t>(popcnt8(static_cast<uint8_t>(w >> (i * 8)))) << (i * 8);
                    return out;
                };
                cpu->v[rd][0] = cntB(cpu->v[rn][0]);
                cpu->v[rd][1] = q ? cntB(cpu->v[rn][1]) : 0;
                return 0;
            }
            if ((op == 0x02u || op == 0x06u) && size <= 2u) { // SADDLP/UADDLP/SADALP/UADALP
                uint32_t esize = 8u << size;
                uint32_t dstEsize = esize * 2u;
                uint64_t mask = (1ULL << esize) - 1ULL;
                uint64_t dstMask = (dstEsize == 64u) ? ~0ULL : ((1ULL << dstEsize) - 1ULL);
                int words = q ? 2 : 1;
                uint32_t ppw = 64u / dstEsize;
                uint64_t out[2] = {0, 0};
                for (int w = 0; w < words; w++) {
                    uint64_t srcW = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                    uint64_t dstW = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                    uint64_t res = 0;
                    for (uint32_t p = 0; p < ppw; p++) {
                        uint64_t a = (srcW >> (2u * p * esize)) & mask;
                        uint64_t b = (srcW >> ((2u * p + 1u) * esize)) & mask;
                        uint64_t sum = (u == 0u)
                                           ? (static_cast<uint64_t>(sext(a, esize) + sext(b, esize)) & dstMask)
                                           : ((a + b) & dstMask);
                        if (op == 0x06u) sum = (sum + ((dstW >> (p * dstEsize)) & dstMask)) & dstMask;
                        res |= sum << (p * dstEsize);
                    }
                    out[w] = res;
                }
                cpu->v[rd][0] = out[0];
                cpu->v[rd][1] = out[1];
                return 0;
            }
            // Lane misc (CMGT/CMGE/CMEQ/CMLE/CMLT #0, ABS, NEG, CLZ)
            uint32_t esize = 8u << size;
            uint32_t lanes = 64u / esize;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            int words = q ? 2 : 1;
            uint64_t out[2] = {0, 0};
            bool ok = true;
            for (int w = 0; w < words && ok; w++) {
                uint64_t srcW = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                uint64_t res = 0;
                for (uint32_t l = 0; l < lanes; l++) {
                    uint32_t sh = l * esize;
                    uint64_t a = (srcW >> sh) & mask;
                    int64_t sa = sext(a, esize);
                    uint64_t r = 0;
                    if (u == 0u && op == 0x08u) r = (sa > 0) ? mask : 0;
                    else if (u == 1u && op == 0x08u) r = (sa >= 0) ? mask : 0;
                    else if (u == 0u && op == 0x09u) r = (a == 0) ? mask : 0;
                    else if (u == 1u && op == 0x09u) r = (sa <= 0) ? mask : 0;
                    else if (u == 0u && op == 0x0au) r = (sa < 0) ? mask : 0;
                    else if (u == 0u && op == 0x0bu) r = (sa < 0) ? ((0u - static_cast<uint64_t>(sa)) & mask) : a;
                    else if (u == 1u && op == 0x0bu) r = (0u - static_cast<uint64_t>(sa)) & mask;
                    else if (u == 0u && op == 0x07u) {
                        if (sa < 0) r = (esize == 64u && static_cast<uint64_t>(sa) == 0x8000000000000000ULL) ? 0x7fffffffffffffffULL : sat_signed(-sa, esize);
                        else r = a;
                    }
                    else if (u == 1u && op == 0x07u) {
                        r = (esize == 64u && static_cast<uint64_t>(sa) == 0x8000000000000000ULL) ? 0x7fffffffffffffffULL : sat_signed(-sa, esize);
                    }
                    else if (u == 0u && op == 0x04u && esize <= 32u) {
                        uint64_t v = (a & (1ULL << (esize - 1u))) ? ((~a) & mask) : a;
                        r = (v == 0ULL) ? (esize - 1u) : (clz64(v << (64u - esize)) - 1u);
                    }
                    else if (u == 1u && op == 0x04u && esize <= 32u) {
                        r = (a == 0ULL) ? esize : clz64(a << (64u - esize));
                    }
                    else { ok = false; break; }
                    res |= (r & mask) << sh;
                }
                out[w] = res;
            }
            if (ok) {
                cpu->v[rd][0] = out[0];
                cpu->v[rd][1] = out[1];
                return 0;
            }
        }

        // Advanced SIMD three same
        if ((ins & 0x9f200400u) == 0x0e200400u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t opcode = (ins >> 11) & 0x1fu;

            if (opcode == 0x03u) { // Bitwise logical
                auto applyBit = [&](uint64_t a, uint64_t b, uint64_t d) -> uint64_t {
                    if (u == 0u) {
                        switch (size) {
                            case 0: return a & b;
                            case 1: return a & ~b;
                            case 2: return a | b;
                            default: return a | ~b;
                        }
                    } else {
                        switch (size) {
                            case 0: return a ^ b;
                            case 1: return (d & a) | (~d & b);
                            case 2: return (d & ~b) | (a & b);
                            default: return (d & b) | (a & ~b);
                        }
                    }
                };
                cpu->v[rd][0] = applyBit(cpu->v[rn][0], cpu->v[rm][0], cpu->v[rd][0]);
                cpu->v[rd][1] = q ? applyBit(cpu->v[rn][1], cpu->v[rm][1], cpu->v[rd][1]) : 0;
                return 0;
            }

            // Advanced SIMD float 3-same (FADD/FSUB/FMUL/FDIV/FMLA/FMLS/FMAX/FMIN/FMAXNM/FMINNM on 2S/4S/2D)
            if ((u == 0u && (opcode == 0x19u || opcode == 0x1au || opcode == 0x1eu || opcode == 0x18u)) ||
                (u == 1u && (size & 2u) == 0u && (opcode == 0x1bu || opcode == 0x1fu))) {
                bool is_f64 = (size & 1u) != 0u;
                bool hi = (size & 2u) != 0u;
                if (!is_f64 || q == 1u) {
                    if (is_f64) {
                        double outD[2] = {0.0, 0.0};
                        for (int p = 0; p < 2; p++) {
                            double a = u64_to_f64(p == 0 ? cpu->v[rn][0] : cpu->v[rn][1]);
                            double b = u64_to_f64(p == 0 ? cpu->v[rm][0] : cpu->v[rm][1]);
                            double d = u64_to_f64(p == 0 ? cpu->v[rd][0] : cpu->v[rd][1]);
                            if (u == 0u && opcode == 0x1au) outD[p] = hi ? (a - b) : (a + b);
                            else if (u == 1u && opcode == 0x1bu) outD[p] = a * b;
                            else if (u == 1u && opcode == 0x1fu) outD[p] = a / b;
                            else if (u == 0u && opcode == 0x19u) outD[p] = fp_fma64(hi ? -a : a, b, d);
                            else if (opcode == 0x18u) outD[p] = hi ? fp_minnm(a, b) : fp_maxnm(a, b);
                            else outD[p] = hi ? fp_min(a, b) : fp_max(a, b);
                        }
                        cpu->v[rd][0] = f64_to_u64(outD[0]);
                        cpu->v[rd][1] = f64_to_u64(outD[1]);
                    } else {
                        uint64_t outW[2] = {0, 0};
                        int words2 = q ? 2 : 1;
                        for (int w = 0; w < words2; w++) {
                            uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                            uint64_t bw = (w == 0) ? cpu->v[rm][0] : cpu->v[rm][1];
                            uint64_t dw = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                            uint64_t res = 0;
                            for (int l = 0; l < 2; l++) {
                                float a = u32_to_f32(static_cast<uint32_t>(aw >> (l * 32)));
                                float b = u32_to_f32(static_cast<uint32_t>(bw >> (l * 32)));
                                float d = u32_to_f32(static_cast<uint32_t>(dw >> (l * 32)));
                                float r = 0.0f;
                                if (u == 0u && opcode == 0x1au) r = hi ? (a - b) : (a + b);
                                else if (u == 1u && opcode == 0x1bu) r = a * b;
                                else if (u == 1u && opcode == 0x1fu) r = a / b;
                                else if (u == 0u && opcode == 0x19u) r = fp_mla32(hi ? -a : a, b, d);
                                else if (opcode == 0x18u) r = static_cast<float>(hi ? fp_minnm(a, b) : fp_maxnm(a, b));
                                else r = static_cast<float>(hi ? fp_min(a, b) : fp_max(a, b));
                                res |= static_cast<uint64_t>(f32_to_u32(r)) << (l * 32);
                            }
                            outW[w] = res;
                        }
                        cpu->v[rd][0] = outW[0];
                        cpu->v[rd][1] = outW[1];
                    }
                    return 0;
                }
            }

            uint32_t esize = 8u << size;
            uint32_t lpw = 64u / esize;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            int words = q ? 2 : 1;

            if (opcode == 0x14u || opcode == 0x15u || (opcode == 0x17u && u == 0u)) {
                int total = words * static_cast<int>(lpw);
                auto getElem = [&](uint32_t reg, int idx) -> uint64_t {
                    int w = idx / static_cast<int>(lpw);
                    uint32_t l = static_cast<uint32_t>(idx % static_cast<int>(lpw));
                    return ((w == 0 ? cpu->v[reg][0] : cpu->v[reg][1]) >> (l * esize)) & mask;
                };
                uint64_t out[2] = {0, 0};
                for (int i = 0; i < total; i++) {
                    uint64_t a, b;
                    if (2 * i < total) {
                        a = getElem(rn, 2 * i);
                        b = getElem(rn, 2 * i + 1);
                    } else {
                        int j = 2 * i - total;
                        a = getElem(rm, j);
                        b = getElem(rm, j + 1);
                    }
                    uint64_t r = 0;
                    if (opcode == 0x14u) {
                        r = (u == 0u) ? (sext(a, esize) >= sext(b, esize) ? a : b) : (a >= b ? a : b);
                    } else if (opcode == 0x15u) {
                        r = (u == 0u) ? (sext(a, esize) <= sext(b, esize) ? a : b) : (a <= b ? a : b);
                    } else {
                        r = (a + b) & mask;
                    }
                    int w = i / static_cast<int>(lpw);
                    uint32_t l = static_cast<uint32_t>(i % static_cast<int>(lpw));
                    out[w] |= (r & mask) << (l * esize);
                }
                cpu->v[rd][0] = out[0];
                cpu->v[rd][1] = out[1];
                return 0;
            }

            uint64_t out[2] = {0, 0};
            bool ok = true;
            for (int w = 0; w < words && ok; w++) {
                uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                uint64_t bw = (w == 0) ? cpu->v[rm][0] : cpu->v[rm][1];
                uint64_t dw = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                uint64_t res = 0;
                for (uint32_t l = 0; l < lpw; l++) {
                    uint32_t sh = l * esize;
                    uint64_t a = (aw >> sh) & mask;
                    uint64_t b = (bw >> sh) & mask;
                    uint64_t r = 0;
                    switch (opcode) {
                        case 0x08u: {
                            int8_t s = static_cast<int8_t>(b & 0xffu);
                            if (s >= 0) {
                                r = (static_cast<uint32_t>(s) >= esize) ? 0 : ((a << s) & mask);
                            } else {
                                uint32_t rsh = static_cast<uint32_t>(-static_cast<int>(s));
                                if (rsh >= esize) r = (u == 0u && sext(a, esize) < 0) ? mask : 0;
                                else if (u == 0u) r = static_cast<uint64_t>(sext(a, esize) >> rsh) & mask;
                                else r = (a >> rsh) & mask;
                            }
                            break;
                        }
                        case 0x10u: r = (u == 0u) ? ((a + b) & mask) : ((a - b) & mask); break;
                        case 0x12u: {
                            uint64_t d = (dw >> sh) & mask;
                            r = (u == 0u) ? ((d + a * b) & mask) : ((d - a * b) & mask);
                            break;
                        }
                        case 0x00u:
                            if (esize < 64u) r = (u == 0u) ? (static_cast<uint64_t>((sext(a, esize) + sext(b, esize)) >> 1) & mask)
                                                           : (((a + b) >> 1) & mask);
                            else ok = false;
                            break;
                        case 0x01u:
                            if (u == 0u) {
                                if (esize == 64u) {
                                    int64_t sa = static_cast<int64_t>(a), sb = static_cast<int64_t>(b);
                                    int64_t s = static_cast<int64_t>(a + b);
                                    if (((sa ^ s) & (sb ^ s)) < 0) r = (sa < 0) ? 0x8000000000000000ULL : 0x7fffffffffffffffULL;
                                    else r = static_cast<uint64_t>(s);
                                } else r = sat_signed(sext(a, esize) + sext(b, esize), esize);
                            } else {
                                if (esize == 64u) { uint64_t s = a + b; r = (s < a) ? ~0ULL : s; }
                                else r = sat_unsigned(a + b, esize);
                            }
                            break;
                        case 0x02u:
                            if (esize < 64u) r = (u == 0u) ? (static_cast<uint64_t>((sext(a, esize) + sext(b, esize) + 1LL) >> 1) & mask)
                                                           : (((a + b + 1ULL) >> 1) & mask);
                            else ok = false;
                            break;
                        case 0x04u:
                            if (esize < 64u) r = (u == 0u) ? (static_cast<uint64_t>((sext(a, esize) - sext(b, esize)) >> 1) & mask)
                                                           : (static_cast<uint64_t>((static_cast<int64_t>(a) - static_cast<int64_t>(b)) >> 1) & mask);
                            else ok = false;
                            break;
                        case 0x05u:
                            if (u == 0u) {
                                if (esize == 64u) {
                                    int64_t sa = static_cast<int64_t>(a), sb = static_cast<int64_t>(b);
                                    int64_t d = static_cast<int64_t>(a - b);
                                    if (((sa ^ sb) & (sa ^ d)) < 0) r = (sa < 0) ? 0x8000000000000000ULL : 0x7fffffffffffffffULL;
                                    else r = static_cast<uint64_t>(d);
                                } else r = sat_signed(sext(a, esize) - sext(b, esize), esize);
                            } else {
                                r = (a < b) ? 0ULL : ((a - b) & mask);
                            }
                            break;
                        case 0x0au: {
                            int8_t s = static_cast<int8_t>(b & 0xffu);
                            if (s >= 0) {
                                r = (static_cast<uint32_t>(s) >= esize) ? 0ULL : ((a << static_cast<uint32_t>(s)) & mask);
                            } else {
                                uint32_t rsh = static_cast<uint32_t>(-static_cast<int>(s));
                                if (rsh > esize) r = 0ULL;
                                else if (u == 0u) {
                                    int64_t sa = sext(a, esize);
                                    r = (rsh == 64u) ? 0ULL : (static_cast<uint64_t>((sa >> rsh) + ((sa >> (rsh - 1u)) & 1LL)) & mask);
                                } else {
                                    r = (rsh == 64u) ? (a >> 63) : (((a >> rsh) + ((a >> (rsh - 1u)) & 1ULL)) & mask);
                                }
                            }
                            break;
                        }
                        case 0x0eu:
                            if (esize < 64u) {
                                if (u == 0u) { int64_t d = sext(a, esize) - sext(b, esize); r = static_cast<uint64_t>(d < 0 ? -d : d) & mask; }
                                else r = (a >= b) ? (a - b) : (b - a);
                            } else ok = false;
                            break;
                        case 0x0fu:
                            if (esize < 64u) {
                                uint64_t d0 = (dw >> sh) & mask;
                                uint64_t diff;
                                if (u == 0u) { int64_t d = sext(a, esize) - sext(b, esize); diff = static_cast<uint64_t>(d < 0 ? -d : d); }
                                else diff = (a >= b) ? (a - b) : (b - a);
                                r = (d0 + diff) & mask;
                            } else ok = false;
                            break;
                        case 0x13u:
                            if (u == 0u && esize < 64u) r = (a * b) & mask;
                            else if (u == 1u && esize == 8u) {
                                uint64_t p = 0;
                                for (uint32_t bit = 0; bit < 8u; bit++) if ((b >> bit) & 1ULL) p ^= (a << bit);
                                r = p & 0xffULL;
                            } else ok = false;
                            break;
                        case 0x16u:
                            if (esize == 16u || esize == 32u) {
                                int64_t sa = sext(a, esize);
                                int64_t sb = sext(b, esize);
                                int64_t minVal = -(1LL << (esize - 1u));
                                if (sa == minVal && sb == minVal) {
                                    r = (1ULL << (esize - 1u)) - 1ULL;
                                } else {
                                    int64_t prod = 2LL * sa * sb;
                                    if (u == 1u) prod += (1LL << (esize - 1u));
                                    r = sat_signed(prod >> esize, esize);
                                }
                            } else ok = false;
                            break;
                        case 0x11u: r = ((u == 1u) ? (a == b) : ((a & b) != 0)) ? mask : 0; break;
                        case 0x06u: r = ((u == 1u) ? (a > b) : (sext(a, esize) > sext(b, esize))) ? mask : 0; break;
                        case 0x07u: r = ((u == 1u) ? (a >= b) : (sext(a, esize) >= sext(b, esize))) ? mask : 0; break;
                        case 0x0cu: r = (u == 0u) ? (sext(a, esize) >= sext(b, esize) ? a : b) : (a >= b ? a : b); break;
                        case 0x0du: r = (u == 0u) ? (sext(a, esize) <= sext(b, esize) ? a : b) : (a <= b ? a : b); break;
                        default: ok = false; break;
                    }
                    if (!ok) break;
                    res |= (r & mask) << sh;
                }
                out[w] = res;
            }
            if (ok) {
                cpu->v[rd][0] = out[0];
                cpu->v[rd][1] = out[1];
                return 0;
            }
        }

        // Advanced SIMD three different (SADDL/UADDL/SADDW/UADDW/SSUBL/USUBL/SSUBW/USUBW/SABDL/UABDL/SABAL/UABAL/SMLAL/UMLAL/SMLSL/UMLSL/SMULL/UMULL)
        if ((ins & 0x9f200c00u) == 0x0e200000u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t opcode = (ins >> 12) & 0xfu;
            if (u == 0u && opcode == 0xeu && size == 3u) {
                // PMULL / PMULL2 (64x64 -> 128 carryless polynomial multiply)
                uint64_t a = q ? cpu->v[rn][1] : cpu->v[rn][0];
                uint64_t b = q ? cpu->v[rm][1] : cpu->v[rm][0];
                uint64_t lo = 0, hi = 0;
                for (uint32_t i = 0; i < 64u; i++) {
                    if ((b >> i) & 1ULL) {
                        lo ^= a << i;
                        if (i > 0u) hi ^= a >> (64u - i);
                    }
                }
                cpu->v[rd][0] = lo;
                cpu->v[rd][1] = hi;
                return 0;
            }
            if (size <= 2u) {
                uint32_t esize = 8u << size;
                uint32_t dstEsize = esize * 2u;
                uint32_t lanes = 64u / esize;
                uint64_t mask = (1ULL << esize) - 1ULL;
                uint64_t dstMask = (dstEsize == 64u) ? ~0ULL : ((1ULL << dstEsize) - 1ULL);
                uint64_t aWord = q ? cpu->v[rn][1] : cpu->v[rn][0];
                uint64_t bWord = q ? cpu->v[rm][1] : cpu->v[rm][0];
                auto getWide = [&](uint32_t reg, uint32_t l) -> uint64_t {
                    uint32_t bp = l * dstEsize;
                    return (bp < 64u) ? ((cpu->v[reg][0] >> bp) & dstMask)
                                      : ((cpu->v[reg][1] >> (bp - 64u)) & dstMask);
                };
                uint64_t out0 = 0, out1 = 0;
                bool ok = true;
                for (uint32_t l = 0; l < lanes; l++) {
                    uint64_t an = (aWord >> (l * esize)) & mask;
                    uint64_t bn = (bWord >> (l * esize)) & mask;
                    uint64_t aw = getWide(rn, l);
                    uint64_t dw = getWide(rd, l);
                    uint64_t r = 0;
                    switch (opcode) {
                        case 0x0u: r = (u == 0u) ? (static_cast<uint64_t>(sext(an, esize)) + static_cast<uint64_t>(sext(bn, esize))) : (an + bn); break;
                        case 0x1u: r = (u == 0u) ? (static_cast<uint64_t>(sext(aw, dstEsize)) + static_cast<uint64_t>(sext(bn, esize))) : (aw + bn); break;
                        case 0x2u: r = (u == 0u) ? (static_cast<uint64_t>(sext(an, esize)) - static_cast<uint64_t>(sext(bn, esize))) : (an - bn); break;
                        case 0x3u: r = (u == 0u) ? (static_cast<uint64_t>(sext(aw, dstEsize)) - static_cast<uint64_t>(sext(bn, esize))) : (aw - bn); break;
                        case 0x5u:
                        case 0x7u: {
                            uint64_t diff;
                            if (u == 0u) {
                                int64_t d = sext(an, esize) - sext(bn, esize);
                                diff = static_cast<uint64_t>(d < 0 ? -d : d);
                            } else {
                                diff = (an >= bn) ? (an - bn) : (bn - an);
                            }
                            r = (opcode == 0x5u) ? (dw + diff) : diff;
                            break;
                        }
                        case 0x8u: r = (u == 0u) ? (static_cast<uint64_t>(sext(dw, dstEsize)) + static_cast<uint64_t>(sext(an, esize) * sext(bn, esize))) : (dw + an * bn); break;
                        case 0xau: r = (u == 0u) ? (static_cast<uint64_t>(sext(dw, dstEsize)) - static_cast<uint64_t>(sext(an, esize) * sext(bn, esize))) : (dw - an * bn); break;
                        case 0xcu: r = (u == 0u) ? static_cast<uint64_t>(sext(an, esize) * sext(bn, esize)) : (an * bn); break;
                        case 0xeu:
                            if (u == 0u && size == 0u) {
                                uint64_t p = 0;
                                for (uint32_t bit = 0; bit < 8u; bit++) {
                                    if ((bn >> bit) & 1ULL) p ^= (an << bit);
                                }
                                r = p;
                            } else {
                                ok = false;
                            }
                            break;
                        default: ok = false; break;
                    }
                    if (!ok) break;
                    r &= dstMask;
                    uint32_t bp = l * dstEsize;
                    if (bp < 64u) out0 |= r << bp;
                    else out1 |= r << (bp - 64u);
                }
                if (ok) {
                    cpu->v[rd][0] = out0;
                    cpu->v[rd][1] = out1;
                    return 0;
                }
            }
        }

        // Advanced SIMD permute: UZP1 (1), TRN1 (2), ZIP1 (3), UZP2 (5), TRN2 (6), ZIP2 (7)
        if ((ins & 0xbf208c00u) == 0x0e000800u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t opcode = (ins >> 12) & 7u;
            if ((q == 1u || size < 3u) && (opcode == 1u || opcode == 2u || opcode == 3u || opcode == 5u || opcode == 6u || opcode == 7u)) {
                uint32_t esize = 8u << size;
                uint32_t datasize = q ? 128u : 64u;
                uint32_t elems = datasize / esize;
                uint32_t pairs = elems / 2u;
                uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
                auto getElem = [&](uint32_t reg, uint32_t idx) -> uint64_t {
                    uint32_t bp = idx * esize;
                    return (bp < 64u) ? ((cpu->v[reg][0] >> bp) & mask) : ((cpu->v[reg][1] >> (bp - 64u)) & mask);
                };
                uint64_t out[2] = {0, 0};
                auto setOut = [&](uint32_t idx, uint64_t val) {
                    uint32_t bp = idx * esize;
                    if (bp < 64u) out[0] |= (val & mask) << bp;
                    else out[1] |= (val & mask) << (bp - 64u);
                };
                if (opcode == 1u || opcode == 5u) {
                    uint32_t part = opcode >> 2;
                    for (uint32_t e = 0; e < elems; e++) {
                        uint32_t src = 2u * e + part;
                        setOut(e, (src < elems) ? getElem(rn, src) : getElem(rm, src - elems));
                    }
                } else if (opcode == 2u || opcode == 6u) {
                    uint32_t part = opcode >> 2;
                    for (uint32_t p = 0; p < pairs; p++) {
                        setOut(2u * p, getElem(rn, 2u * p + part));
                        setOut(2u * p + 1u, getElem(rm, 2u * p + part));
                    }
                } else {
                    uint32_t base = (opcode == 7u) ? pairs : 0u;
                    for (uint32_t p = 0; p < pairs; p++) {
                        setOut(2u * p, getElem(rn, base + p));
                        setOut(2u * p + 1u, getElem(rm, base + p));
                    }
                }
                cpu->v[rd][0] = out[0];
                cpu->v[rd][1] = out[1];
                return 0;
            }
        }

        // Scalar SIMD SCVTF / UCVTF
        if ((ins & 0xdfbffc00u) == 0x5e21d800u) {
            uint32_t u = (ins >> 29) & 1u;
            uint32_t sz = (ins >> 22) & 1u;
            if (sz == 0u) {
                float f = u ? static_cast<float>(static_cast<uint32_t>(cpu->v[rn][0]))
                            : static_cast<float>(static_cast<int32_t>(cpu->v[rn][0]));
                setS(rd, f);
            } else {
                double d = u ? static_cast<double>(cpu->v[rn][0])
                             : static_cast<double>(static_cast<int64_t>(cpu->v[rn][0]));
                setD(rd, d);
            }
            return 0;
        }
        // Advanced SIMD 2-reg misc vector float convert & unary:
        // SCVTF/UCVTF (0x0e21d800), FCVTZS/FCVTZU (0x0ea1b800), FABS (0x0ea0f800), FNEG (0x2ea0f800), FSQRT (0x2ea1f800)
        if ((ins & 0x9fbffc00u) == 0x0e21d800u || (ins & 0x9fbffc00u) == 0x0ea1b800u ||
            (ins & 0x9fbffc00u) == 0x0ea0f800u || (ins & 0xbfbffc00u) == 0x2ea1f800u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t sz = (ins >> 22) & 1u;
            bool isCvtToF = (ins & 0x9fbffc00u) == 0x0e21d800u;
            bool isCvtToI = (ins & 0x9fbffc00u) == 0x0ea1b800u;
            bool isAbsNeg = (ins & 0x9fbffc00u) == 0x0ea0f800u;
            bool isSqrt   = (ins & 0xbfbffc00u) == 0x2ea1f800u;
            if (sz == 1u && q == 1u) {
                uint64_t outD[2];
                for (int p = 0; p < 2; p++) {
                    uint64_t v = (p == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                    if (isCvtToF) outD[p] = f64_to_u64(u == 0u ? static_cast<double>(static_cast<int64_t>(v)) : static_cast<double>(v));
                    else if (isCvtToI) {
                        double f = fp_trunc(u64_to_f64(v));
                        outD[p] = (u == 0u) ? static_cast<uint64_t>(fp_to_i64(f)) : fp_to_u64(f);
                    } else if (isAbsNeg) {
                        outD[p] = u == 0u ? v & 0x7fffffffffffffffULL : v ^ 0x8000000000000000ULL;
                    } else if (isSqrt) {
                        outD[p] = f64_to_u64(__builtin_sqrt(u64_to_f64(v)));
                    } else outD[p] = v;
                }
                cpu->v[rd][0] = outD[0];
                cpu->v[rd][1] = outD[1];
                return 0;
            }
            if (sz == 0u) {
                uint64_t outW[2] = {0, 0};
                int words2 = q ? 2 : 1;
                for (int w = 0; w < words2; w++) {
                    uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                    uint64_t res = 0;
                    for (int l = 0; l < 2; l++) {
                        uint32_t bits = static_cast<uint32_t>(aw >> (l * 32));
                        uint32_t ob = 0;
                        if (isCvtToF) ob = f32_to_u32(u == 0u ? static_cast<float>(static_cast<int32_t>(bits)) : static_cast<float>(bits));
                        else if (isCvtToI) {
                            double f = fp_trunc(static_cast<double>(u32_to_f32(bits)));
                            ob = (u == 0u) ? static_cast<uint32_t>(fp_to_i32(f)) : fp_to_u32(f);
                        } else if (isAbsNeg) {
                            ob = u == 0u ? bits & 0x7fffffffu : bits ^ 0x80000000u;
                        } else if (isSqrt) {
                            ob = f32_to_u32(__builtin_sqrtf(u32_to_f32(bits)));
                        }
                        res |= static_cast<uint64_t>(ob) << (l * 32);
                    }
                    outW[w] = res;
                }
                cpu->v[rd][0] = outW[0];
                cpu->v[rd][1] = outW[1];
                return 0;
            }
        }
        // Advanced SIMD vector x indexed element: MUL, MLA, MLS, SQDMULH, SQRDMULH
        if ((ins & 0x9f000400u) == 0x0f000000u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t lBit = (ins >> 21) & 1u;
            uint32_t mBit = (ins >> 20) & 1u;
            uint32_t rmLow = (ins >> 16) & 0xfu;
            uint32_t opcode = (ins >> 12) & 0xfu;
            uint32_t hBit = (ins >> 11) & 1u;
            // Advanced SIMD float vector x indexed element: FMUL (op=9), FMLA (op=1), FMLS (op=5)
            if (u == 0u && (size == 2u || (size == 3u && q == 1u)) && (opcode == 0x1u || opcode == 0x5u || opcode == 0x9u)) {
                uint32_t vrm = (mBit << 4) | rmLow;
                if (size == 3u) {
                    double b = u64_to_f64(hBit ? cpu->v[vrm][1] : cpu->v[vrm][0]);
                    double outD[2];
                    for (int p = 0; p < 2; p++) {
                        double a = u64_to_f64(p == 0 ? cpu->v[rn][0] : cpu->v[rn][1]);
                        double d = u64_to_f64(p == 0 ? cpu->v[rd][0] : cpu->v[rd][1]);
                        if (opcode == 0x9u) outD[p] = a * b;
                        else outD[p] = fp_fma64(opcode == 0x5u ? -a : a, b, d);
                    }
                    cpu->v[rd][0] = f64_to_u64(outD[0]);
                    cpu->v[rd][1] = f64_to_u64(outD[1]);
                } else {
                    uint32_t idx = (hBit << 1) | lBit;
                    uint64_t sw = (idx >= 2u) ? cpu->v[vrm][1] : cpu->v[vrm][0];
                    float b = u32_to_f32(static_cast<uint32_t>(sw >> ((idx & 1u) * 32u)));
                    uint64_t outW[2] = {0, 0};
                    int words2 = q ? 2 : 1;
                    for (int w = 0; w < words2; w++) {
                        uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                        uint64_t dw = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                        uint64_t res = 0;
                        for (int l = 0; l < 2; l++) {
                            float a = u32_to_f32(static_cast<uint32_t>(aw >> (l * 32)));
                            float d = u32_to_f32(static_cast<uint32_t>(dw >> (l * 32)));
                            float r = (opcode == 0x9u) ? (a * b) : fp_mla32(opcode == 0x5u ? -a : a, b, d);
                            res |= static_cast<uint64_t>(f32_to_u32(r)) << (l * 32);
                        }
                        outW[w] = res;
                    }
                    cpu->v[rd][0] = outW[0];
                    cpu->v[rd][1] = outW[1];
                }
                return 0;
            }
            if (size == 1u || size == 2u) {
                uint32_t esize = 8u << size;
                uint64_t mask = (1ULL << esize) - 1ULL;
                uint32_t vrm = (size == 1u) ? rmLow : ((mBit << 4) | rmLow);
                uint32_t elemIdx = (size == 1u) ? ((hBit << 2) | (lBit << 1) | mBit) : ((hBit << 1) | lBit);
                uint32_t ebp = elemIdx * esize;
                uint64_t b = (ebp < 64u) ? ((cpu->v[vrm][0] >> ebp) & mask) : ((cpu->v[vrm][1] >> (ebp - 64u)) & mask);
                int64_t minS = -(1LL << (esize - 1u));
                int64_t maxS = (1LL << (esize - 1u)) - 1LL;
                int64_t sb = sext(b, esize);
                int words = q ? 2 : 1;
                uint32_t lanes = 64u / esize;
                uint64_t out[2] = {0, 0};
                bool ok = true;
                for (int w = 0; w < words && ok; w++) {
                    uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                    uint64_t dw = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                    uint64_t res = 0;
                    for (uint32_t l = 0; l < lanes; l++) {
                        uint32_t sh = l * esize;
                        uint64_t a = (aw >> sh) & mask;
                        uint64_t d = (dw >> sh) & mask;
                        uint64_t r = 0;
                        if (u == 1u && opcode == 0x0u) {
                            r = (d + a * b) & mask;
                        } else if (u == 1u && opcode == 0x4u) {
                            r = (d - a * b) & mask;
                        } else if (u == 0u && opcode == 0x8u) {
                            r = (a * b) & mask;
                        } else if (u == 0u && (opcode == 0xcu || opcode == 0xdu)) {
                            int64_t sa = sext(a, esize);
                            if (sa == minS && sb == minS) {
                                r = static_cast<uint64_t>(maxS) & mask;
                            } else {
                                int64_t prod = 2LL * sa * sb;
                                if (opcode == 0xdu) prod += (1LL << (esize - 1u));
                                int64_t qv = prod >> esize;
                                if (qv > maxS) qv = maxS;
                                else if (qv < minS) qv = minS;
                                r = static_cast<uint64_t>(qv) & mask;
                            }
                        } else {
                            ok = false;
                            break;
                        }
                        res |= (r & mask) << sh;
                    }
                    out[w] = res;
                }
                if (ok) {
                    cpu->v[rd][0] = out[0];
                    cpu->v[rd][1] = out[1];
                    return 0;
                }
            }
        }

        // ARMv8.2 DotProd vector: SDOT (U=0) / UDOT (U=1)
        if ((ins & 0x9fe0fc00u) == 0x0e809400u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            int words = q ? 2 : 1;
            uint64_t out[2] = {0, 0};
            for (int w = 0; w < words; w++) {
                uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                uint64_t bw = (w == 0) ? cpu->v[rm][0] : cpu->v[rm][1];
                uint64_t dw = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                uint64_t res = 0;
                for (uint32_t l = 0; l < 2u; l++) {
                    uint32_t acc = static_cast<uint32_t>(dw >> (l * 32u));
                    for (uint32_t k = 0; k < 4u; k++) {
                        uint8_t ab = static_cast<uint8_t>(aw >> ((l * 4u + k) * 8u));
                        uint8_t bb = static_cast<uint8_t>(bw >> ((l * 4u + k) * 8u));
                        if (u == 0u) acc += static_cast<uint32_t>(static_cast<int32_t>(static_cast<int8_t>(ab)) * static_cast<int32_t>(static_cast<int8_t>(bb)));
                        else acc += static_cast<uint32_t>(ab) * static_cast<uint32_t>(bb);
                    }
                    res |= static_cast<uint64_t>(acc) << (l * 32u);
                }
                out[w] = res;
            }
            cpu->v[rd][0] = out[0];
            cpu->v[rd][1] = out[1];
            return 0;
        }
        // ARMv8.2 DotProd by element
        if ((ins & 0x9f80fc00u) == 0x0f80e000u) {
            uint32_t q = (ins >> 30) & 1u;
            uint32_t u = (ins >> 29) & 1u;
            uint32_t lBit = (ins >> 21) & 1u;
            uint32_t mBit = (ins >> 20) & 1u;
            uint32_t rmLow = (ins >> 16) & 0xfu;
            uint32_t hBit = (ins >> 11) & 1u;
            uint32_t vrm = (mBit << 4) | rmLow;
            uint32_t idx = (hBit << 1) | lBit;
            uint64_t vw = (idx >= 2u) ? cpu->v[vrm][1] : cpu->v[vrm][0];
            uint32_t elem32 = static_cast<uint32_t>(vw >> ((idx & 1u) * 32u));
            int words = q ? 2 : 1;
            uint64_t out[2] = {0, 0};
            for (int w = 0; w < words; w++) {
                uint64_t aw = (w == 0) ? cpu->v[rn][0] : cpu->v[rn][1];
                uint64_t dw = (w == 0) ? cpu->v[rd][0] : cpu->v[rd][1];
                uint64_t res = 0;
                for (uint32_t l = 0; l < 2u; l++) {
                    uint32_t acc = static_cast<uint32_t>(dw >> (l * 32u));
                    for (uint32_t k = 0; k < 4u; k++) {
                        uint8_t ab = static_cast<uint8_t>(aw >> ((l * 4u + k) * 8u));
                        uint8_t bb = static_cast<uint8_t>(elem32 >> (k * 8u));
                        if (u == 0u) acc += static_cast<uint32_t>(static_cast<int32_t>(static_cast<int8_t>(ab)) * static_cast<int32_t>(static_cast<int8_t>(bb)));
                        else acc += static_cast<uint32_t>(ab) * static_cast<uint32_t>(bb);
                    }
                    res |= static_cast<uint64_t>(acc) << (l * 32u);
                }
                out[w] = res;
            }
            cpu->v[rd][0] = out[0];
            cpu->v[rd][1] = out[1];
            return 0;
        }

        // Scalar 64-bit / saturating AdvSIMD 2-reg misc
        if ((ins & 0xdf3e0c00u) == 0x5e200800u) {
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t op = (ins >> 12) & 0x1fu;
            uint32_t esize = 8u << size;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            uint64_t a = cpu->v[rn][0] & mask;
            int64_t sa = sext(a, esize);
            if (size == 3u && op == 0x08u) { cpu->v[rd][0] = ((u == 0u) ? (sa > 0) : (sa >= 0)) ? ~0ULL : 0ULL; cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && op == 0x09u) { cpu->v[rd][0] = ((u == 0u) ? (a == 0ULL) : (sa <= 0)) ? ~0ULL : 0ULL; cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && u == 0u && op == 0x0au) { cpu->v[rd][0] = (sa < 0) ? ~0ULL : 0ULL; cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && op == 0x0bu) { cpu->v[rd][0] = (u == 0u && sa >= 0) ? a : 0u - static_cast<uint64_t>(sa); cpu->v[rd][1] = 0; return 0; }
            if (op == 0x07u) {
                if (u == 0u) cpu->v[rd][0] = (sa < 0) ? ((esize == 64u && a == 0x8000000000000000ULL) ? 0x7fffffffffffffffULL : sat_signed(-sa, esize)) : a;
                else cpu->v[rd][0] = (esize == 64u && a == 0x8000000000000000ULL) ? 0x7fffffffffffffffULL : sat_signed(-sa, esize);
                cpu->v[rd][1] = 0;
                return 0;
            }
            if (size <= 2u && op == 0x14u) {
                uint32_t srcBits = 16u << size;
                uint64_t srcMask = (srcBits == 64u) ? ~0ULL : ((1ULL << srcBits) - 1ULL);
                uint64_t sv = cpu->v[rn][0] & srcMask;
                cpu->v[rd][0] = (u == 0u) ? sat_signed(sext(sv, srcBits), esize) : sat_unsigned(sv, esize);
                cpu->v[rd][1] = 0;
                return 0;
            }
            if (size <= 2u && u == 1u && op == 0x12u) {
                uint32_t srcBits = 16u << size;
                uint64_t srcMask = (srcBits == 64u) ? ~0ULL : ((1ULL << srcBits) - 1ULL);
                int64_t ssa = sext(cpu->v[rn][0] & srcMask, srcBits);
                cpu->v[rd][0] = (ssa < 0) ? 0ULL : sat_unsigned(static_cast<uint64_t>(ssa), esize);
                cpu->v[rd][1] = 0;
                return 0;
            }
        }

        // Scalar AdvSIMD integer 3-same
        if ((ins & 0xdf200400u) == 0x5e200400u) {
            uint32_t u = (ins >> 29) & 1u;
            uint32_t size = (ins >> 22) & 3u;
            uint32_t opcode = (ins >> 11) & 0x1fu;
            uint32_t esize = 8u << size;
            uint64_t mask = (esize == 64u) ? ~0ULL : ((1ULL << esize) - 1ULL);
            uint64_t a = cpu->v[rn][0] & mask;
            uint64_t b = cpu->v[rm][0] & mask;
            int64_t sa = sext(a, esize);
            int64_t sb = sext(b, esize);
            if (size == 3u && opcode == 0x10u) { cpu->v[rd][0] = (u == 0u) ? (a + b) : (a - b); cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && opcode == 0x11u) { cpu->v[rd][0] = ((u == 1u) ? (a == b) : ((a & b) != 0ULL)) ? ~0ULL : 0ULL; cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && opcode == 0x06u) { cpu->v[rd][0] = ((u == 1u) ? (a > b) : (sa > sb)) ? ~0ULL : 0ULL; cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && opcode == 0x07u) { cpu->v[rd][0] = ((u == 1u) ? (a >= b) : (sa >= sb)) ? ~0ULL : 0ULL; cpu->v[rd][1] = 0; return 0; }
            if (size == 3u && opcode == 0x08u) {
                int8_t sh = static_cast<int8_t>(b & 0xffu);
                uint64_t r = 0ULL;
                if (sh >= 0) { if (static_cast<uint32_t>(sh) < 64u) r = a << static_cast<uint32_t>(sh); }
                else {
                    uint32_t rsh = static_cast<uint32_t>(-static_cast<int>(sh));
                    if (rsh >= 64u) r = (u == 0u && sa < 0) ? ~0ULL : 0ULL;
                    else r = (u == 0u) ? static_cast<uint64_t>(sa >> rsh) : (a >> rsh);
                }
                cpu->v[rd][0] = r; cpu->v[rd][1] = 0; return 0;
            }
            if (opcode == 0x01u) {
                if (u == 0u) {
                    if (esize == 64u) { int64_t s = static_cast<int64_t>(a + b); cpu->v[rd][0] = (((sa ^ s) & (sb ^ s)) < 0) ? (sa < 0 ? 0x8000000000000000ULL : 0x7fffffffffffffffULL) : static_cast<uint64_t>(s); }
                    else cpu->v[rd][0] = sat_signed(sa + sb, esize);
                } else {
                    if (esize == 64u) { uint64_t s = a + b; cpu->v[rd][0] = (s < a) ? ~0ULL : s; }
                    else cpu->v[rd][0] = sat_unsigned(a + b, esize);
                }
                cpu->v[rd][1] = 0; return 0;
            }
            if (opcode == 0x05u) {
                if (u == 0u) {
                    if (esize == 64u) { int64_t d = static_cast<int64_t>(a - b); cpu->v[rd][0] = (((sa ^ sb) & (sa ^ d)) < 0) ? (sa < 0 ? 0x8000000000000000ULL : 0x7fffffffffffffffULL) : static_cast<uint64_t>(d); }
                    else cpu->v[rd][0] = sat_signed(sa - sb, esize);
                } else {
                    cpu->v[rd][0] = (a < b) ? 0ULL : ((a - b) & mask);
                }
                cpu->v[rd][1] = 0; return 0;
            }
        }

        // Inline zero-table ARMv8.0-v8.2 Crypto (AES, SHA1, SHA256, SHA512, SHA3) — zero Go exits, zero DATA segments!
        if (execCrypto(ins)) return 0;

        return WASMANY_EXIT_UNHANDLED_INS;
    }

    bool execCrypto(uint32_t ins) {
        uint32_t rd = ins & 31u;
        uint32_t rn = (ins >> 5) & 31u;
        uint32_t rm = (ins >> 16) & 31u;

        // AES: AESE (4), AESD (5), AESMC (6), AESIMC (7)
        if ((ins & 0xff3e0c00u) == 0x4e280800u) {
            uint32_t op = (ins >> 12) & 0x1fu;
            if (op >= 4u && op <= 7u) {
                uint8_t d[16], n[16], out[16];
                st64_le(d, cpu->v[rd][0]); st64_le(d + 8, cpu->v[rd][1]);
                st64_le(n, cpu->v[rn][0]); st64_le(n + 8, cpu->v[rn][1]);
                if (op == 4u) { // AESE: ShiftRows(SubBytes(d ^ n))
                    uint8_t s[16];
                    for (int i = 0; i < 16; i++) s[i] = d[i] ^ n[i];
                    out[0]  = aes_sbox_calc(s[0]);  out[1]  = aes_sbox_calc(s[5]);  out[2]  = aes_sbox_calc(s[10]); out[3]  = aes_sbox_calc(s[15]);
                    out[4]  = aes_sbox_calc(s[4]);  out[5]  = aes_sbox_calc(s[9]);  out[6]  = aes_sbox_calc(s[14]); out[7]  = aes_sbox_calc(s[3]);
                    out[8]  = aes_sbox_calc(s[8]);  out[9]  = aes_sbox_calc(s[13]); out[10] = aes_sbox_calc(s[2]);  out[11] = aes_sbox_calc(s[7]);
                    out[12] = aes_sbox_calc(s[12]); out[13] = aes_sbox_calc(s[1]);  out[14] = aes_sbox_calc(s[6]);  out[15] = aes_sbox_calc(s[11]);
                } else if (op == 5u) { // AESD: InvShiftRows(InvSubBytes(d ^ n))
                    uint8_t s[16];
                    for (int i = 0; i < 16; i++) s[i] = d[i] ^ n[i];
                    out[0]  = aes_inv_sbox_calc(s[0]);  out[1]  = aes_inv_sbox_calc(s[13]); out[2]  = aes_inv_sbox_calc(s[10]); out[3]  = aes_inv_sbox_calc(s[7]);
                    out[4]  = aes_inv_sbox_calc(s[4]);  out[5]  = aes_inv_sbox_calc(s[1]);  out[6]  = aes_inv_sbox_calc(s[14]); out[7]  = aes_inv_sbox_calc(s[11]);
                    out[8]  = aes_inv_sbox_calc(s[8]);  out[9]  = aes_inv_sbox_calc(s[5]);  out[10] = aes_inv_sbox_calc(s[2]);  out[11] = aes_inv_sbox_calc(s[15]);
                    out[12] = aes_inv_sbox_calc(s[12]); out[13] = aes_inv_sbox_calc(s[9]);  out[14] = aes_inv_sbox_calc(s[6]);  out[15] = aes_inv_sbox_calc(s[3]);
                } else if (op == 6u) { // AESMC
                    for (int col = 0; col < 4; col++) {
                        uint8_t a0 = n[col * 4], a1 = n[col * 4 + 1], a2 = n[col * 4 + 2], a3 = n[col * 4 + 3];
                        out[col * 4 + 0] = aes_gf_mul(a0, 2) ^ aes_gf_mul(a1, 3) ^ a2 ^ a3;
                        out[col * 4 + 1] = a0 ^ aes_gf_mul(a1, 2) ^ aes_gf_mul(a2, 3) ^ a3;
                        out[col * 4 + 2] = a0 ^ a1 ^ aes_gf_mul(a2, 2) ^ aes_gf_mul(a3, 3);
                        out[col * 4 + 3] = aes_gf_mul(a0, 3) ^ a1 ^ a2 ^ aes_gf_mul(a3, 2);
                    }
                } else { // AESIMC
                    for (int col = 0; col < 4; col++) {
                        uint8_t a0 = n[col * 4], a1 = n[col * 4 + 1], a2 = n[col * 4 + 2], a3 = n[col * 4 + 3];
                        out[col * 4 + 0] = aes_gf_mul(a0, 0x0e) ^ aes_gf_mul(a1, 0x0b) ^ aes_gf_mul(a2, 0x0d) ^ aes_gf_mul(a3, 0x09);
                        out[col * 4 + 1] = aes_gf_mul(a0, 0x09) ^ aes_gf_mul(a1, 0x0e) ^ aes_gf_mul(a2, 0x0b) ^ aes_gf_mul(a3, 0x0d);
                        out[col * 4 + 2] = aes_gf_mul(a0, 0x0d) ^ aes_gf_mul(a1, 0x09) ^ aes_gf_mul(a2, 0x0e) ^ aes_gf_mul(a3, 0x0b);
                        out[col * 4 + 3] = aes_gf_mul(a0, 0x0b) ^ aes_gf_mul(a1, 0x0d) ^ aes_gf_mul(a2, 0x09) ^ aes_gf_mul(a3, 0x0e);
                    }
                }
                cpu->v[rd][0] = ld64_le(out);
                cpu->v[rd][1] = ld64_le(out + 8);
                return true;
            }
        }

        // SHA1 / SHA256 3-register
        if ((ins & 0xffe08c00u) == 0x5e000000u) {
            uint32_t op = (ins >> 12) & 7u;
            uint32_t d[4] = {static_cast<uint32_t>(cpu->v[rd][0]), static_cast<uint32_t>(cpu->v[rd][0] >> 32),
                             static_cast<uint32_t>(cpu->v[rd][1]), static_cast<uint32_t>(cpu->v[rd][1] >> 32)};
            uint32_t n[4] = {static_cast<uint32_t>(cpu->v[rn][0]), static_cast<uint32_t>(cpu->v[rn][0] >> 32),
                             static_cast<uint32_t>(cpu->v[rn][1]), static_cast<uint32_t>(cpu->v[rn][1] >> 32)};
            uint32_t m[4] = {static_cast<uint32_t>(cpu->v[rm][0]), static_cast<uint32_t>(cpu->v[rm][0] >> 32),
                             static_cast<uint32_t>(cpu->v[rm][1]), static_cast<uint32_t>(cpu->v[rm][1] >> 32)};
            auto pack4s = [&](const uint32_t w[4]) {
                cpu->v[rd][0] = static_cast<uint64_t>(w[0]) | (static_cast<uint64_t>(w[1]) << 32);
                cpu->v[rd][1] = static_cast<uint64_t>(w[2]) | (static_cast<uint64_t>(w[3]) << 32);
            };
            if (op <= 2u) {
                uint32_t y = n[0];
                for (int i = 0; i < 4; i++) {
                    uint32_t f = (op == 0u) ? (((d[2] ^ d[3]) & d[1]) ^ d[3])
                               : ((op == 1u) ? (d[1] ^ d[2] ^ d[3])
                                             : ((d[1] & d[2]) | ((d[1] | d[2]) & d[3])));
                    uint32_t t = rotr32_c(d[0], 27) + f + y + m[i];
                    y = d[3]; d[3] = d[2]; d[2] = rotr32_c(d[1], 2); d[1] = d[0]; d[0] = t;
                }
                pack4s(d);
                return true;
            }
            if (op == 3u) {
                uint32_t out[4] = {d[0] ^ d[2] ^ m[0], d[1] ^ d[3] ^ m[1], d[2] ^ n[0] ^ m[2], d[3] ^ n[1] ^ m[3]};
                pack4s(out);
                return true;
            }
            if (op == 4u || op == 5u) {
                uint32_t x[4], y[4];
                for (int i = 0; i < 4; i++) { x[i] = (op == 4u) ? d[i] : n[i]; y[i] = (op == 4u) ? n[i] : d[i]; }
                for (int i = 0; i < 4; i++) {
                    uint32_t ch  = ((y[1] ^ y[2]) & y[0]) ^ y[2];
                    uint32_t maj = (x[0] & x[1]) | ((x[0] | x[1]) & x[2]);
                    uint32_t s1  = rotr32_c(y[0], 6) ^ rotr32_c(y[0], 11) ^ rotr32_c(y[0], 25);
                    uint32_t s0  = rotr32_c(x[0], 2) ^ rotr32_c(x[0], 13) ^ rotr32_c(x[0], 22);
                    uint32_t t1 = y[3] + ch + s1 + m[i];
                    uint32_t t2 = maj + s0;
                    y[3] = y[2]; y[2] = y[1]; y[1] = y[0]; y[0] = x[3] + t1;
                    x[3] = x[2]; x[2] = x[1]; x[1] = x[0]; x[0] = t1 + t2;
                }
                pack4s(op == 4u ? x : y);
                return true;
            }
            if (op == 6u) {
                auto sig1 = [](uint32_t v) { return rotr32_c(v, 17) ^ rotr32_c(v, 19) ^ (v >> 10); };
                uint32_t out[4];
                out[0] = d[0] + n[1] + sig1(m[2]);
                out[1] = d[1] + n[2] + sig1(m[3]);
                out[2] = d[2] + n[3] + sig1(out[0]);
                out[3] = d[3] + m[0] + sig1(out[1]);
                pack4s(out);
                return true;
            }
        }

        // SHA1 / SHA256 2-register
        if ((ins & 0xff3e0c00u) == 0x5e280800u) {
            uint32_t op = (ins >> 12) & 0x1fu;
            if (op == 0u) {
                cpu->v[rd][0] = rotr32_c(static_cast<uint32_t>(cpu->v[rn][0]), 2);
                cpu->v[rd][1] = 0;
                return true;
            }
            if (op == 1u || op == 2u) {
                uint32_t d[4] = {static_cast<uint32_t>(cpu->v[rd][0]), static_cast<uint32_t>(cpu->v[rd][0] >> 32),
                                 static_cast<uint32_t>(cpu->v[rd][1]), static_cast<uint32_t>(cpu->v[rd][1] >> 32)};
                uint32_t n[4] = {static_cast<uint32_t>(cpu->v[rn][0]), static_cast<uint32_t>(cpu->v[rn][0] >> 32),
                                 static_cast<uint32_t>(cpu->v[rn][1]), static_cast<uint32_t>(cpu->v[rn][1] >> 32)};
                uint32_t out[4];
                if (op == 1u) {
                    out[0] = rotr32_c(d[0] ^ n[1], 31);
                    out[1] = rotr32_c(d[1] ^ n[2], 31);
                    out[2] = rotr32_c(d[2] ^ n[3], 31);
                    out[3] = rotr32_c(d[3] ^ out[0], 31);
                } else {
                    auto sig0 = [](uint32_t v) { return rotr32_c(v, 7) ^ rotr32_c(v, 18) ^ (v >> 3); };
                    out[0] = d[0] + sig0(d[1]);
                    out[1] = d[1] + sig0(d[2]);
                    out[2] = d[2] + sig0(d[3]);
                    out[3] = d[3] + sig0(n[0]);
                }
                cpu->v[rd][0] = static_cast<uint64_t>(out[0]) | (static_cast<uint64_t>(out[1]) << 32);
                cpu->v[rd][1] = static_cast<uint64_t>(out[2]) | (static_cast<uint64_t>(out[3]) << 32);
                return true;
            }
        }

        // SHA3 & SHA512
        if ((ins & 0xffe08000u) == 0xce000000u) { // EOR3
            uint32_t ra = (ins >> 10) & 31u;
            cpu->v[rd][0] = cpu->v[rn][0] ^ cpu->v[rm][0] ^ cpu->v[ra][0];
            cpu->v[rd][1] = cpu->v[rn][1] ^ cpu->v[rm][1] ^ cpu->v[ra][1];
            return true;
        }
        if ((ins & 0xffe08000u) == 0xce200000u) { // BCAX
            uint32_t ra = (ins >> 10) & 31u;
            cpu->v[rd][0] = cpu->v[rn][0] ^ (cpu->v[rm][0] & ~cpu->v[ra][0]);
            cpu->v[rd][1] = cpu->v[rn][1] ^ (cpu->v[rm][1] & ~cpu->v[ra][1]);
            return true;
        }
        if ((ins & 0xffe00000u) == 0xce800000u) { // XAR
            uint32_t imm6 = (ins >> 10) & 0x3fu;
            cpu->v[rd][0] = rotr64_c(cpu->v[rn][0] ^ cpu->v[rm][0], imm6);
            cpu->v[rd][1] = rotr64_c(cpu->v[rn][1] ^ cpu->v[rm][1], imm6);
            return true;
        }
        if ((ins & 0xffe0f000u) == 0xce608000u) { // SHA512H (0), SHA512H2 (1), SHA512SU1 (2), RAX1 (3)
            uint32_t op = (ins >> 10) & 3u;
            uint64_t w0 = cpu->v[rd][0], w1 = cpu->v[rd][1];
            uint64_t x0 = cpu->v[rn][0], x1 = cpu->v[rn][1];
            uint64_t y0 = cpu->v[rm][0], y1 = cpu->v[rm][1];
            auto cap0 = [](uint64_t v) { return rotr64_c(v, 28) ^ rotr64_c(v, 34) ^ rotr64_c(v, 39); };
            auto cap1 = [](uint64_t v) { return rotr64_c(v, 14) ^ rotr64_c(v, 18) ^ rotr64_c(v, 41); };
            auto sig1 = [](uint64_t v) { return rotr64_c(v, 19) ^ rotr64_c(v, 61) ^ (v >> 6); };
            if (op == 0u) {
                uint64_t hi = ((y1 & x0) ^ (~y1 & x1)) + cap1(y1) + w1;
                uint64_t t = hi + y0;
                uint64_t lo = ((t & y1) ^ (~t & x0)) + cap1(t) + w0;
                cpu->v[rd][0] = lo; cpu->v[rd][1] = hi;
            } else if (op == 1u) {
                uint64_t hi = ((x0 & y1) ^ (x0 & y0) ^ (y1 & y0)) + cap0(y0) + w1;
                uint64_t lo = ((hi & y0) ^ (hi & y1) ^ (y1 & y0)) + cap0(hi) + w0;
                cpu->v[rd][0] = lo; cpu->v[rd][1] = hi;
            } else if (op == 2u) {
                cpu->v[rd][0] = w0 + sig1(x0) + y0;
                cpu->v[rd][1] = w1 + sig1(x1) + y1;
            } else {
                cpu->v[rd][0] = x0 ^ rotr64_c(y0, 63);
                cpu->v[rd][1] = x1 ^ rotr64_c(y1, 63);
            }
            return true;
        }
        if ((ins & 0xfffffc00u) == 0xcec08000u) { // SHA512SU0
            uint64_t w0 = cpu->v[rd][0], w1 = cpu->v[rd][1], x0 = cpu->v[rn][0];
            auto sig0 = [](uint64_t v) { return rotr64_c(v, 1) ^ rotr64_c(v, 8) ^ (v >> 7); };
            cpu->v[rd][0] = w0 + sig0(w1);
            cpu->v[rd][1] = w1 + sig0(x0);
            return true;
        }
        return false;
    }
};

// Check hotness profile table on backward branch / BL target.
// Backward branches (real loops) pass weight=8 (compile after 32 iterations);
// forward BL / Tier-1 entries pass weight=1 (compile after 256 calls, avoiding cold-helper thrash).
// Returns 0 (continue Tier-1), WASMANY_EXIT_COMPILED_PC, or WASMANY_EXIT_HOT_PC.
static inline WasmAnyProfileSlot* find_slot(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t pc) {
    uint32_t idx = hash_pc(pc);
    WasmAnyProfileSlot* slot = &profile[idx];
    if (__builtin_expect(slot->pc == pc && (slot->tag >> 2) == epoch, 1)) return slot;
    slot = &profile[idx ^ 1u];
    if (slot->pc == pc && (slot->tag >> 2) == epoch) return slot;
    return nullptr;
}

static inline WasmAnyProfileSlot* claim_slot(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t pc, bool force) {
    uint32_t idx = hash_pc(pc);
    WasmAnyProfileSlot* slot = &profile[idx];
    if ((slot->tag >> 2) == epoch && (slot->tag & 3u) != 0u) {
        WasmAnyProfileSlot* other = &profile[idx ^ 1u];
        if ((other->tag >> 2) != epoch || (other->tag & 3u) == 0u) slot = other;
        else if (!force) {
            // Both ways hold finished entries. Let a persistent newcomer in now and
            // then: the host still has the evicted code and will reinstall it.
            if ((other->pc ^ pc) & 0x1cu) return nullptr;
            slot = other;
        }
    }
    slot->pc = pc;
    slot->val = 0;
    slot->tag = epoch << 2;
    return slot;
}

// Counts an arrival at target_pc. Non-zero means leave Tier-1: the PC is compiled or has become hot.
static inline uint32_t probe_hot_pc(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t target_pc, uint32_t weight) {
    WasmAnyProfileSlot* slot = find_slot(profile, epoch, target_pc);
    if (!slot) {
        slot = claim_slot(profile, epoch, target_pc, false);
        if (!slot) return 0;
    }
    uint32_t state = slot->tag & 3u;
    if (state == 0u) {
        slot->val += weight;
        return slot->val >= WASMANY_HOT_THRESHOLD ? static_cast<uint32_t>(WASMANY_EXIT_HOT_PC) : 0u;
    }
    return (state & WASMANY_PROF_COMPILED) ? static_cast<uint32_t>(WASMANY_EXIT_COMPILED_PC) : 0u;
}

} // namespace

extern "C" {

void wasmany_profile_mark(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t pc, uint32_t flag, uint32_t val) {
    if (!profile) return;
    WasmAnyProfileSlot* slot = find_slot(profile, epoch, pc);
    if (!slot) slot = claim_slot(profile, epoch, pc, true);
    slot->val = val;
    slot->tag = (epoch << 2) | flag;
}

void wasmany_tlb_refill(WasmAnyCPUState* cpu, const WasmAnyMemMap* m, uint64_t addr) {
    const WasmAnyMemRegion* r = nullptr;
    uint64_t ro_end = 0;
    uint64_t off = addr - m->heap.base;
    uint64_t seg = off >> WASMANY_HEAP_SEGMENT_SHIFT;
    if (off < m->heap.len) {
        r = &m->heap;
    } else if (seg - 1u < WASMANY_HEAP_EXTRA_SEGMENTS && m->heap_segments[seg - 1u].len != 0) {
        r = &m->heap_segments[seg - 1u];
    } else if (addr - m->img.base < m->img.len) {
        r = &m->img;
        ro_end = m->img_ro_end;
    } else {
        uint32_t n = m->extra_count;
        if (n > WASMANY_MAX_EXTRA_REGIONS) n = WASMANY_MAX_EXTRA_REGIONS;
        for (uint32_t i = 0; i < n; i++) {
            if (addr - m->extra[i].base < m->extra[i].len) {
                r = &m->extra[i];
                ro_end = m->extra_ro_end[i];
                break;
            }
        }
    }
    if (!r) return;
    uint64_t start = 0, end = r->len;
    if (ro_end > end) ro_end = end;
    bool writable = (addr - r->base) >= ro_end;
    if (writable) start = ro_end;
    else end = ro_end;
    cpu->tlb_base = r->base + start;
    cpu->tlb_ptr = r->ptr + start;
    cpu->tlb_lim = (end - start > 15u) ? end - start - 15u : 0u;
    cpu->tlb_wlim = writable ? cpu->tlb_lim : 0u;
}

uint32_t wasmany_mem_r8(const WasmAnyMemMap* mem, uint64_t addr) {
    uint8_t* p = resolve_mem_slow(mem, addr, 1);
    return p ? static_cast<uint32_t>(*p) : static_cast<uint32_t>(read_miss(mem, addr, 1));
}
uint32_t wasmany_mem_r16(const WasmAnyMemMap* mem, uint64_t addr) {
    uint8_t* p = resolve_mem_slow(mem, addr, 2);
    return p ? ld16_le(p) : static_cast<uint32_t>(read_miss(mem, addr, 2));
}
uint32_t wasmany_mem_r32(const WasmAnyMemMap* mem, uint64_t addr) {
    uint8_t* p = resolve_mem_slow(mem, addr, 4);
    return p ? ld32_le(p) : static_cast<uint32_t>(read_miss(mem, addr, 4));
}
uint64_t wasmany_mem_r64(const WasmAnyMemMap* mem, uint64_t addr) {
    uint8_t* p = resolve_mem_slow(mem, addr, 8);
    return p ? ld64_le(p) : read_miss(mem, addr, 8);
}
void wasmany_mem_w8(const WasmAnyMemMap* mem, uint64_t addr, uint32_t val) {
    uint8_t* p = resolve_mem_write_slow(mem, addr, 1);
    if (p) *p = static_cast<uint8_t>(val);
    else write_miss(mem, addr, 1, val);
}
void wasmany_mem_w16(const WasmAnyMemMap* mem, uint64_t addr, uint32_t val) {
    uint8_t* p = resolve_mem_write_slow(mem, addr, 2);
    if (p) st16_le(p, static_cast<uint16_t>(val));
    else write_miss(mem, addr, 2, val);
}
void wasmany_mem_w32(const WasmAnyMemMap* mem, uint64_t addr, uint32_t val) {
    uint8_t* p = resolve_mem_write_slow(mem, addr, 4);
    if (p) st32_le(p, val);
    else write_miss(mem, addr, 4, val);
}
void wasmany_mem_w64(const WasmAnyMemMap* mem, uint64_t addr, uint64_t val) {
    uint8_t* p = resolve_mem_write_slow(mem, addr, 8);
    if (p) st64_le(p, val);
    else write_miss(mem, addr, 8, val);
}

// Host pointer for guest address addr and the bytes up to the end of its region.
static uint8_t* resolve_span(const WasmAnyMemMap* m, uint64_t addr, uint64_t& avail, bool write) {
    const WasmAnyMemRegion* r = nullptr;
    uint64_t ro_end = 0;
    const uint64_t seg = (addr - m->heap.base) >> WASMANY_HEAP_SEGMENT_SHIFT;
    if (addr - m->heap.base < m->heap.len) r = &m->heap;
    else if (addr - m->stack.base < m->stack.len) r = &m->stack;
    else if (seg - 1u < WASMANY_HEAP_EXTRA_SEGMENTS && addr - m->heap_segments[seg - 1u].base < m->heap_segments[seg - 1u].len) {
        r = &m->heap_segments[seg - 1u];
    } else if (addr - m->img.base < m->img.len) {
        r = &m->img;
        ro_end = m->img_ro_end;
    } else {
        const uint32_t n = m->extra_count < WASMANY_MAX_EXTRA_REGIONS ? m->extra_count : WASMANY_MAX_EXTRA_REGIONS;
        for (uint32_t i = 0; i < n && !r; i++) {
            if (addr - m->extra[i].base < m->extra[i].len) { r = &m->extra[i]; ro_end = m->extra_ro_end[i]; }
        }
    }
    if (!r || (write && addr - r->base < ro_end)) return nullptr;
    avail = r->len - (addr - r->base);
    return ptr_from_u64(r->ptr) + (addr - r->base);
}

// Runs the host function behind trampoline pc if it is a WasmAnyHostLeaf and all the
// memory involved lies in one region per operand. Returns its cost in steps, or 0
// with nothing changed: then the Go handler does it. The results are the handlers'.
static uint64_t run_host_leaf(WasmAnyCPUState* cpu, const WasmAnyMemMap* m, uint64_t pc) {
    const uint64_t index = (pc - m->tramp_base) >> 2;
    if (index >= m->host_leaf_len || (pc & 3u)) return 0;
    const uint32_t kind = __atomic_load_n(&ptr_from_u64(m->host_leaves)[index], __ATOMIC_RELAXED);
    if (kind == WASMANY_LEAF_NONE) return 0;
    uint64_t* x = cpu->x;
    if (kind == WASMANY_LEAF_RETURN) return 1;

    const uint64_t kMax = 1u << 20;
    uint64_t a_avail = 0, b_avail = 0;
    const bool write = kind == WASMANY_LEAF_MEMMOVE || kind == WASMANY_LEAF_MEMSET || kind == WASMANY_LEAF_BZERO;
    uint8_t* a = resolve_span(m, x[0], a_avail, write);
    if (!a) return 0;
    uint64_t n = kind == WASMANY_LEAF_BZERO ? x[1] : kind == WASMANY_LEAF_STRLEN || kind == WASMANY_LEAF_STRCMP ? kMax : x[2];
    const uint8_t* b = nullptr;
    if (kind == WASMANY_LEAF_MEMMOVE || kind == WASMANY_LEAF_MEMCMP || kind == WASMANY_LEAF_STRCMP || kind == WASMANY_LEAF_STRNCMP) {
        b = resolve_span(m, x[1], b_avail, false);
        if (!b) return 0;
    } else {
        b_avail = a_avail;
    }
    const uint64_t avail = a_avail < b_avail ? a_avail : b_avail;
    uint64_t i = 0;
    if (kind >= WASMANY_LEAF_STRLEN) {
        const uint64_t limit = avail < kMax ? avail : kMax;
        const uint64_t end = n < limit ? n : limit;
        if (kind == WASMANY_LEAF_STRLEN) {
            while (i < end && a[i]) i++;
            if (i == end) return 0;
            x[0] = i;
        } else {
            while (i < end && a[i] && a[i] == b[i]) i++;
            if (i < end) x[0] = a[i] == b[i] ? 0 : a[i] < b[i] ? ~0ULL : 1;
            else if (i == n && kind == WASMANY_LEAF_STRNCMP) x[0] = 0;
            else return 0;
        }
        return 1 + (i >> 4);
    }
    if (n > avail || n > kMax) return 0;
    switch (kind) {
        case WASMANY_LEAF_MEMMOVE: __builtin_memmove(a, b, static_cast<size_t>(n)); break;
        case WASMANY_LEAF_MEMSET:  __builtin_memset(a, static_cast<int>(x[1] & 0xffu), static_cast<size_t>(n)); break;
        case WASMANY_LEAF_BZERO:   __builtin_memset(a, 0, static_cast<size_t>(n)); break;
        case WASMANY_LEAF_MEMCMP:
            while (n - i >= 8u && ld64_le(a + i) == ld64_le(b + i)) i += 8;
            while (i < n && a[i] == b[i]) i++;
            x[0] = i == n ? 0 : a[i] < b[i] ? ~0ULL : 1;
            break;
        case WASMANY_LEAF_MEMCHR:
            while (i < n && a[i] != static_cast<uint8_t>(x[1])) i++;
            x[0] = i == n ? 0 : x[0] + i;
            break;
        default: return 0;
    }
    return 1 + (n >> 4);
}

__attribute__((noinline)) static uint32_t run_one(WasmAnyCPUState* cpu, const WasmAnyMemMap* mem, uint32_t ins, uint64_t pc) {
    Interp I;
    I.init(cpu, mem);
    uint32_t op0 = (ins >> 25) & 0xfu;
    uint64_t next = pc + 4;
    uint32_t status = WASMANY_EXIT_UNHANDLED_INS;
    if ((op0 & 0x5u) == 0x4u) status = I.execLoadStore(ins, pc);
    else if ((op0 & 0x7u) == 0x7u) status = I.execFPSIMD(ins);
    else if ((op0 & 0x7u) == 0x5u) status = I.execDPReg(ins);
    else if ((op0 & 0xeu) == 0x8u) status = I.execDPImm(ins, pc);
    else if ((op0 & 0xeu) == 0xau) status = I.execBranchSys(ins, pc, &next);
    cpu->nzcv = I.nzcv;
    if (status != 0u) cpu->last_ins = ins;
    return status;
}

static inline bool accesses_memory(uint32_t ins) {
    return ((ins >> 25) & 5u) == 4u || (ins & 0xffffffe0u) == 0xd50b7420u; // loads and stores, DC ZVA
}

// Bytes an exclusive, ordered or atomic instruction accesses at [Xn], or 0 for others.
static uint32_t atomic_size(uint32_t ins) {
    if ((ins & 0x3f000000u) == 0x08000000u) return (ins & 0x00a00000u) == 0x00200000u ? 8u << ((ins >> 30) & 1u) : 1u << (ins >> 30);
    return (ins & 0x3f200c00u) == 0x38200000u ? 1u << (ins >> 30) : 0u;
}

// wasmany_exec_one for an instruction that accesses memory while fault_mode is on. After
// a fault mem->fault_info is set, and with `undo` the registers it could use are as before.
static uint32_t exec_checked(WasmAnyCPUState* cpu, const WasmAnyMemMap* mem, uint32_t ins, uint64_t pc, bool undo) {
    WasmAnyMemMap* map = const_cast<WasmAnyMemMap*>(mem);
    const uint32_t fields[6] = {ins & 31u, (ins >> 5) & 31u, (ins >> 10) & 31u, (ins >> 16) & 31u,
                                ((ins & 31u) + 1u) & 31u, (((ins >> 16) & 31u) + 1u) & 31u};
    uint64_t saved[6]; // x[31] is SP
    for (uint32_t i = 0; i < 6u; i++) saved[i] = Interp::getXSP(cpu, fields[i]);
    const uint32_t vfields[5] = {ins & 31u, ((ins & 31u) + 1u) & 31u, ((ins & 31u) + 2u) & 31u,
                                 ((ins & 31u) + 3u) & 31u, (ins >> 10) & 31u};
    uint64_t saved_v[5][2];
    uint32_t saved_excl_valid = 0;
    uint64_t saved_excl_addr = 0, saved_excl_val = 0, saved_excl_val2 = 0;
    if (undo) {
        for (uint32_t i = 0; i < 5u; i++) {
            saved_v[i][0] = cpu->v[vfields[i]][0];
            saved_v[i][1] = cpu->v[vfields[i]][1];
        }
        saved_excl_valid = cpu->excl_valid;
        saved_excl_addr = cpu->excl_addr;
        saved_excl_val = cpu->excl_val;
        saved_excl_val2 = cpu->excl_val2;
    }
    map->fault_info = 0;
    if (const uint32_t size = atomic_size(ins)) {
        const uint64_t addr = saved[1];
        if ((addr & 15u) + size > 16u) {
            map->fault_addr = addr;
            map->fault_info = size | WASMANY_FAULT_ALIGN;
            if (undo) return 0u;
        }
    }
    const uint32_t status = run_one(cpu, mem, ins, pc);
    if (undo && mem->fault_info != 0u) {
        for (uint32_t i = 0; i < 6u; i++) Interp::setXSP(cpu, fields[i], saved[i]);
        for (uint32_t i = 0; i < 5u; i++) {
            cpu->v[vfields[i]][0] = saved_v[i][0];
            cpu->v[vfields[i]][1] = saved_v[i][1];
        }
        cpu->excl_valid = saved_excl_valid;
        cpu->excl_addr = saved_excl_addr;
        cpu->excl_val = saved_excl_val;
        cpu->excl_val2 = saved_excl_val2;
    }
    return status;
}

static void record_fault(WasmAnyMemMap* map, uint64_t pc) {
    const uint32_t info = map->fault_info;
    map->fault_info = 0;
    map->fault_total++;
    uint32_t i = 0;
    while (i < map->fault_site_count && map->fault_sites[i].pc != pc) i++;
    if (i == WASMANY_FAULT_SITES) return;
    if (i == map->fault_site_count) {
        map->fault_sites[i] = {pc, map->fault_addr, info, 0};
        map->fault_site_count++;
    }
    map->fault_sites[i].count++;
}

// Tier-1's step for loads and stores while fault_mode is on. They leave the flags alone.
__attribute__((noinline)) static uint32_t step_checked(WasmAnyCPUState* cpu, const WasmAnyMemMap* mem, uint32_t ins, uint64_t pc) {
    if (mem->fault_mode == WASMANY_FAULT_OFF) return run_one(cpu, mem, ins, pc);
    const bool strict = mem->fault_mode == WASMANY_FAULT_STRICT;
    const uint32_t status = exec_checked(cpu, mem, ins, pc, strict);
    if (status != 0u || mem->fault_info == 0u) return status;
    if (strict) return WASMANY_EXIT_MEM_MISS;
    record_fault(const_cast<WasmAnyMemMap*>(mem), pc);
    return 0;
}

static uint32_t run_tier1(
    WasmAnyCPUState* cpu,
    const WasmAnyMemMap* mem,
    WasmAnyProfileSlot* profile,
    uint32_t epoch,
    uint64_t max_steps
) {
    Interp I;
    I.init(cpu, mem);

    // Active code-fetch region cache (fast switching across multiple ELF .so regions)
    uint64_t code_base = mem->img.base;
    uint64_t code_len = mem->img.len;
    uint8_t* code_ptr = I.img_ptr;

    uint64_t pc = cpu->pc;
    const uint64_t sentinel = cpu->sentinel_pc;
    const uint64_t tramp = mem->tramp_base;
    const bool precise_fp = cpu->fp_mode != 0u;
    uint64_t executed = 0;
    uint32_t exit_reason = WASMANY_EXIT_STEP_BUDGET;

    // Loop headers, call targets, and return sites are counted; a compiled or hot
    // one ends the Tier-1 quantum so the dispatcher can take over.

    while (executed < max_steps) {
        if (__builtin_expect(pc == sentinel, 0)) {
            exit_reason = WASMANY_EXIT_RET_SENTINEL;
            break;
        }
        if (__builtin_expect(pc >= tramp, 0)) {
            if (uint64_t cost = run_host_leaf(cpu, mem, pc)) {
                executed += cost;
                pc = cpu->x[30];
                continue;
            }
            exit_reason = WASMANY_EXIT_TRAMPOLINE;
            break;
        }

        // Fast instruction fetch
        uint32_t ins;
        uint64_t coff = pc - code_base;
        if (__builtin_expect(coff + 4ULL <= code_len && coff <= code_len, 1)) {
            ins = ld32_le(code_ptr + coff);
        } else {
            // Try switching active code region cache (e.g. second .so ELF)
            uint8_t* p = resolve_mem_slow(mem, pc, 4);
            if (!p) {
                cpu->last_ins = 0;
                exit_reason = WASMANY_EXIT_FAULT;
                break;
            }
            ins = ld32_le(p);
            uint32_t ec = mem->extra_count;
            if (ec > WASMANY_MAX_EXTRA_REGIONS) ec = WASMANY_MAX_EXTRA_REGIONS;
            for (uint32_t i = 0; i < ec; i++) {
                uint64_t eo = pc - mem->extra[i].base;
                if (eo + 4ULL <= mem->extra[i].len && eo <= mem->extra[i].len) {
                    code_base = mem->extra[i].base;
                    code_len = mem->extra[i].len;
                    code_ptr = ptr_from_u64(mem->extra[i].ptr);
                    break;
                }
            }
        }

        if (__builtin_expect(ins == 0u, 0)) {
            cpu->last_ins = 0;
            exit_reason = WASMANY_EXIT_FAULT;
            break;
        }

        executed++;

        // Ultra-hot scalar fast paths
        if (ins == 0xd65f03c0u) { // RET (X30)
            pc = cpu->x[30];
            if (profile && pc < tramp) {
                uint32_t hot = probe_hot_pc(profile, epoch, pc, WASMANY_WEIGHT_CALL);
                if (hot != 0u) {
                    exit_reason = hot;
                    break;
                }
            }
            continue;
        }
        if ((ins & 0xff000010u) == 0x54000000u) { // B.cond
            if (I.cond(ins & 0xfu)) {
                int64_t imm19 = static_cast<int64_t>(static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(ins << 8) >> 13)) << 2);
                uint64_t target = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
                if (profile && target <= pc) {
                    uint32_t hot = probe_hot_pc(profile, epoch, target, WASMANY_WEIGHT_BACKEDGE);
                    if (__builtin_expect(hot != 0, 0)) {
                        pc = target;
                        exit_reason = hot;
                        break;
                    }
                }
                pc = target;
            } else {
                pc += 4;
            }
            continue;
        }
        if ((ins & 0x7e000000u) == 0x34000000u) { // CBZ / CBNZ
            uint32_t rt = ins & 31u;
            uint64_t v = (rt < 31u) ? cpu->x[rt] : 0ULL;
            if ((ins >> 31) == 0u) v = static_cast<uint32_t>(v);
            bool taken = (((ins >> 24) & 1u) == 0u) ? (v == 0) : (v != 0);
            if (taken) {
                int64_t imm19 = static_cast<int64_t>(static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(ins << 8) >> 13)) << 2);
                uint64_t target = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm19);
                if (profile && target <= pc) {
                    uint32_t hot = probe_hot_pc(profile, epoch, target, WASMANY_WEIGHT_BACKEDGE);
                    if (__builtin_expect(hot != 0, 0)) {
                        pc = target;
                        exit_reason = hot;
                        break;
                    }
                }
                pc = target;
            } else {
                pc += 4;
            }
            continue;
        }
        if ((ins & 0x7c000000u) == 0x14000000u) { // B / BL
            bool isBL = (ins >> 31) != 0;
            if (isBL) cpu->x[30] = pc + 4;
            int64_t imm26 = static_cast<int64_t>(static_cast<uint64_t>(static_cast<int64_t>(static_cast<int32_t>(ins << 6) >> 6)) << 2);
            uint64_t target = static_cast<uint64_t>(static_cast<int64_t>(pc) + imm26);
            if (profile && (isBL || target <= pc) && target < tramp) {
                uint32_t hot = probe_hot_pc(profile, epoch, target, isBL ? WASMANY_WEIGHT_CALL : WASMANY_WEIGHT_BACKEDGE);
                if (__builtin_expect(hot != 0, 0)) {
                    pc = target;
                    exit_reason = hot;
                    break;
                }
            }
            pc = target;
            continue;
        }
        if ((ins & 0x3f800000u) == 0x39000000u) { // LDR/STR unsigned imm (isV=0, opc=0/1)
            uint32_t size = (ins >> 30) & 3u;
            uint32_t opc = (ins >> 22) & 3u;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rt = ins & 31u;
            uint64_t base = (rn == 31u) ? cpu->sp : cpu->x[rn];
            uint64_t addr = base + (static_cast<uint64_t>((ins >> 10) & 0xfffu) << size);
            uint8_t* p = opc == 0u ? I.resolveWriteFast(addr, 1u << size) : I.resolveFast(addr, 1u << size);
            if (__builtin_expect(p != nullptr, 1)) {
                if (opc == 0u) st_sized(p, size, Interp::getX(cpu, rt));
                else Interp::setX(cpu, rt, ld_sized(p, size));
                pc += 4;
                continue;
            }
        }
        if ((ins & 0x3fa00c00u) == 0x38200800u && ((ins >> 13) & 7u) == 3u) { // LDR/STR [Xn, Xm{, LSL #size}] (isV=0, opc=0/1, LSL)
            uint32_t size = (ins >> 30) & 3u;
            uint32_t opc = (ins >> 22) & 3u;
            uint32_t rm = (ins >> 16) & 31u;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rt = ins & 31u;
            uint64_t base = (rn == 31u) ? cpu->sp : cpu->x[rn];
            uint64_t idx = (rm < 31u) ? cpu->x[rm] : 0ULL;
            if ((ins >> 12) & 1u) idx <<= size;
            uint64_t addr = base + idx;
            uint8_t* p = opc == 0u ? I.resolveWriteFast(addr, 1u << size) : I.resolveFast(addr, 1u << size);
            if (__builtin_expect(p != nullptr, 1)) {
                if (opc == 0u) st_sized(p, size, Interp::getX(cpu, rt));
                else Interp::setX(cpu, rt, ld_sized(p, size));
                pc += 4;
                continue;
            }
        }
        if ((ins & 0x3fa00c00u) == 0x38000400u) { // LDR/STR post-index [Xn], #simm9 (isV=0, opc=0/1)
            uint32_t size = (ins >> 30) & 3u;
            uint32_t opc = (ins >> 22) & 3u;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rt = ins & 31u;
            int64_t simm9 = sext((ins >> 12) & 0x1ffu, 9);
            uint64_t base = (rn == 31u) ? cpu->sp : cpu->x[rn];
            uint8_t* p = opc == 0u ? I.resolveWriteFast(base, 1u << size) : I.resolveFast(base, 1u << size);
            if (__builtin_expect(p != nullptr, 1)) {
                if (opc == 0u) st_sized(p, size, Interp::getX(cpu, rt));
                else Interp::setX(cpu, rt, ld_sized(p, size));
                uint64_t wb = static_cast<uint64_t>(static_cast<int64_t>(base) + simm9);
                if (rn == 31u) cpu->sp = wb;
                else cpu->x[rn] = wb;
                pc += 4;
                continue;
            }
        }
        if ((ins & 0x3f800000u) == 0x11000000u) { // ADD/SUB imm (no flags)
            bool sf = (ins >> 31) != 0;
            bool isSub = ((ins >> 30) & 1u) != 0;
            uint64_t imm = (ins >> 10) & 0xfffu;
            if ((ins >> 22) & 1u) imm <<= 12;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rd = ins & 31u;
            uint64_t a = (rn == 31u) ? cpu->sp : cpu->x[rn];
            uint64_t res = isSub ? (a - imm) : (a + imm);
            if (!sf) res = static_cast<uint32_t>(res);
            if (rd == 31u) cpu->sp = res;
            else cpu->x[rd] = res;
            pc += 4;
            continue;
        }
        if ((ins & 0x3f800000u) == 0x31000000u) { // ADDS/SUBS/CMP/CMN imm
            bool sf = (ins >> 31) != 0;
            bool isSub = ((ins >> 30) & 1u) != 0;
            uint64_t imm = (ins >> 10) & 0xfffu;
            if ((ins >> 22) & 1u) imm <<= 12;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rd = ins & 31u;
            uint64_t a = (rn == 31u) ? cpu->sp : cpu->x[rn];
            uint64_t res = isSub ? I.subWithFlags(a, imm, sf, true)
                                 : I.addWithFlags(a, imm, 0, sf, true);
            if (rd < 31u) cpu->x[rd] = res;
            pc += 4;
            continue;
        }
        if ((ins & 0x3fe0fc00u) == 0x0b000000u) { // ADD/SUB reg (no flags, LSL #0)
            bool sf = (ins >> 31) != 0;
            bool isSub = ((ins >> 30) & 1u) != 0;
            uint32_t rm = (ins >> 16) & 31u;
            uint32_t rn = (ins >> 5) & 31u;
            uint32_t rd = ins & 31u;
            uint64_t a = (rn < 31u) ? cpu->x[rn] : 0ULL;
            uint64_t b = (rm < 31u) ? cpu->x[rm] : 0ULL;
            uint64_t res = isSub ? (a - b) : (a + b);
            if (!sf) res = static_cast<uint32_t>(res);
            if (rd < 31u) cpu->x[rd] = res;
            pc += 4;
            continue;
        }
        if ((ins & 0x7fe0ffe0u) == 0x2a0003e0u) { // MOV Rd, Rm
            uint32_t rm = (ins >> 16) & 31u;
            uint32_t rd = ins & 31u;
            uint64_t v = (rm < 31u) ? cpu->x[rm] : 0ULL;
            if ((ins >> 31) == 0u) v = static_cast<uint32_t>(v);
            if (rd < 31u) cpu->x[rd] = v;
            pc += 4;
            continue;
        }

        // General top-level decode (mirrors pkg/ios/arm64/cpu.go::exec)
        uint32_t op0 = (ins >> 25) & 0xfu;
        uint64_t nextPC = pc + 4;
        uint32_t status = WASMANY_EXIT_UNHANDLED_INS;

        if ((op0 & 0xeu) == 0x8u) {
            status = I.execDPImm(ins, pc);
        } else if ((op0 & 0xeu) == 0xau) {
            if (__builtin_expect((ins & 0xffffffe0u) == 0xd50b7420u, 0)) status = step_checked(cpu, mem, ins, pc); // DC ZVA
            else status = I.execBranchSys(ins, pc, &nextPC);
            if (__builtin_expect((ins & 0xffd00000u) == 0xd5100000u, 0) && profile && (cpu->fp_mode != 0u) != precise_fp) {
                pc = nextPC; // MSR FPCR or an access to FPSR: the rest has other translations
                exit_reason = WASMANY_EXIT_COMPILED_PC;
                break;
            }
            bool indirect = (ins & 0xfe000000u) == 0xd6000000u;
            if (profile && status == 0 && (ins & 0xfe400000u) == 0xd6000000u && nextPC < tramp) ic_record(profile, epoch, pc, nextPC);
            if (status == 0 && profile && (indirect || nextPC <= pc) && nextPC < tramp) {
                uint32_t hot = probe_hot_pc(profile, epoch, nextPC, nextPC <= pc ? WASMANY_WEIGHT_BACKEDGE : WASMANY_WEIGHT_CALL);
                if (__builtin_expect(hot != 0, 0)) {
                    pc = nextPC;
                    exit_reason = hot;
                    break;
                }
            }
        } else if ((op0 & 0x5u) == 0x4u) {
            if (__builtin_expect(mem->fault_mode != WASMANY_FAULT_OFF, 0)) status = step_checked(cpu, mem, ins, pc);
            else status = I.execLoadStore(ins, pc);
        } else if ((op0 & 0x7u) == 0x5u) {
            status = I.execDPReg(ins);
        } else if ((op0 & 0x7u) == 0x7u) {
            status = I.execFPSIMD(ins);
        }

        if (__builtin_expect(status != 0, 0)) {
            if (status == WASMANY_EXIT_IC_IVAU) {
                if (!profile) { // nothing compiled that could be stale
                    pc += 4;
                    continue;
                }
                cpu->last_ins = ins;
                pc += 4;
                exit_reason = status;
                break;
            }
            // Undo step count for faulting/unhandled instruction so Go fallback can execute it cleanly
            executed--;
            cpu->last_ins = ins;
            exit_reason = status;
            break;
        }
        pc = nextPC;
    }

    cpu->pc = pc;
    cpu->nzcv = I.nzcv;
    cpu->steps += executed;
    cpu->exit_reason = exit_reason;
    return exit_reason;
}

uint32_t wasmany_arm64_run(
    WasmAnyCPUState* cpu,
    const WasmAnyMemMap* mem,
    WasmAnyProfileSlot*,
    uint64_t max_steps
) {
    return run_tier1(cpu, mem, nullptr, 0u, max_steps);
}

uint32_t wasmany_exec_one(WasmAnyCPUState* cpu, const WasmAnyMemMap* mem, uint32_t ins, uint64_t pc) {
    if (__builtin_expect(mem->fault_mode != WASMANY_FAULT_OFF, 0) && accesses_memory(ins)) {
        const uint32_t status = exec_checked(cpu, mem, ins, pc, true);
        return status == 0u && mem->fault_info != 0u ? static_cast<uint32_t>(WASMANY_EXIT_MEM_MISS) : status;
    }
    return run_one(cpu, mem, ins, pc);
}

double wasmany_fma64(double a, double b, double c) { return fp_fma64(a, b, c); }

#if defined(__wasm__)
// 64 exits within a window of 2^20 instructions. fp_rare: window number, 8-bit count.
static bool rare_fp_is_frequent(WasmAnyCPUState* cpu) {
    const uint32_t window = static_cast<uint32_t>(cpu->steps >> 20) << 8;
    cpu->fp_rare = (cpu->fp_rare & ~0xffu) == window ? cpu->fp_rare + 1u : window + 1u;
    if ((cpu->fp_rare & 0xffu) < 64u) return false;
    cpu->fp_rare = window;
    return true;
}

uint32_t wasmany_arm64_exec(
    WasmAnyCPUState* cpu,
    const WasmAnyMemMap* mem,
    WasmAnyProfileSlot* profile,
    uint32_t fast_epoch,
    uint32_t precise_epoch,
    uint64_t max_steps
) {
    typedef uint32_t (*Region)(WasmAnyCPUState*, const WasmAnyMemMap*, uint64_t);
    const uint64_t end = cpu->steps + max_steps;
    const uint64_t tramp = mem->tramp_base;
    if (mem->fault_mode != WASMANY_FAULT_OFF) const_cast<WasmAnyMemMap*>(mem)->fault_info = 0;
    uint32_t reason;
    for (;;) {
        uint64_t pc = cpu->pc;
        if (__builtin_expect(pc == cpu->sentinel_pc, 0)) { reason = WASMANY_EXIT_RET_SENTINEL; break; }
        uint64_t steps = cpu->steps;
        if (__builtin_expect(steps >= end, 0)) { reason = WASMANY_EXIT_STEP_BUDGET; break; }
        if (__builtin_expect(pc >= tramp, 0)) {
            uint64_t cost = run_host_leaf(cpu, mem, pc);
            if (!cost) { reason = WASMANY_EXIT_TRAMPOLINE; break; }
            cpu->steps += cost;
            cpu->pc = cpu->x[30];
            continue;
        }

        const uint32_t epoch = __builtin_expect(cpu->fp_mode != 0u, 0) ? precise_epoch : fast_epoch;
        WasmAnyProfileSlot* slot = find_slot(profile, epoch, pc);
        if (__builtin_expect(slot && (slot->tag & WASMANY_PROF_COMPILED), 1)) {
            Region fn = reinterpret_cast<Region>(static_cast<uintptr_t>(slot->val));
            reason = fn(cpu, mem, end - steps);
            uint64_t delta = cpu->steps - steps;
            cpu->t2_steps += delta;
            if (__builtin_expect(reason == WASMANY_EXIT_CONTINUE, 1)) {
                cpu->t2_calls++;
                continue;
            }
            if (delta || reason != WASMANY_EXIT_COMPILED_PC) cpu->t2_calls++;
            if (reason == WASMANY_EXIT_IC_MISS) {
                const uint32_t region = slot->val;
                if (__builtin_expect(cpu->pc >= tramp || !ic_miss(profile, epoch, cpu->ic_site, cpu->pc), 1)) continue;
                cpu->last_ins = region;
                reason = WASMANY_EXIT_IC_GROW;
                break;
            }
            if (reason == WASMANY_EXIT_MEM_MISS) { // Tier-1 finds out what is wrong
                const uint64_t rem = cpu->steps < end ? end - cpu->steps : 1u;
                reason = run_tier1(cpu, mem, profile, epoch, rem);
                if (reason == WASMANY_EXIT_COMPILED_PC) continue;
                break;
            }
            if (reason != WASMANY_EXIT_COMPILED_PC) break;
            // The region met a rare floating-point case it has no code for.
            if (cpu->fp_mode == 0u && rare_fp_is_frequent(cpu)) { reason = WASMANY_EXIT_RARE_FP; break; }
            reason = run_tier1(cpu, mem, profile, epoch, end - steps);
            if (reason == WASMANY_EXIT_COMPILED_PC) continue;
            break;
        }
        // Tier-2 arrived somewhere that is not compiled: this is how return sites
        // and indirect call targets become hot.
        if (probe_hot_pc(profile, epoch, pc, WASMANY_WEIGHT_CALL) == WASMANY_EXIT_HOT_PC) {
            reason = WASMANY_EXIT_HOT_PC;
            break;
        }
        reason = run_tier1(cpu, mem, profile, epoch, end - steps);
        if (reason == WASMANY_EXIT_COMPILED_PC) continue;
        break;
    }
    cpu->exit_reason = reason;
    return reason;
}
#endif

} // extern "C"
