#include <math.h>
#include <napi/native_api.h>

// Exercise the actual AArch64 calling convention, including simultaneous
// floating-point arguments, integer exponents, and out parameters.
static int check(void) {
    if (hypot(3, 4) != 5 || powf(2, -3) != 0.125f) return 1;
    if (scalbnf(12.0f, -3) != 1.5f || ldexp(0.25, 3) != 2) return 2;
    if (ilogbf(0.125f) != -3 || ilogb(0) != FP_ILOGB0) return 3;
    int exponent = 0;
    if (frexp(-12, &exponent) != -0.75 || exponent != 4) return 4;
    double whole = 0;
    if (modf(-2.75, &whole) != -0.75 || whole != -2) return 5;
    if (remainder(7.0, 4.0) != -1 || fmodf(7, 4) != 3) return 6;
    if (nextafterf(1, 2) != 0x1.000002p0f) return 7;
    double missing = nan("");
    if (!isnan(missing) || fmin(missing, 8) != 8 || fmax(7, missing) != 7) return 8;
    if (!signbit(nextafter(0.0, -0.0)) || !signbit(modf(-INFINITY, &whole))) return 9;
    if (fabs(log2(8) - 3) > 1e-12 || fabs(sin(acos(0)) - 1) > 1e-12) return 10;
    if (round(-2.5) != -3 || nearbyintf(2.5f) != 2) return 11;
    return 42;
}

static napi_value probe(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value result = NULL;
    napi_create_int32(env, check(), &result);
    return result;
}

static napi_value init(napi_env env, napi_value exports) {
    const napi_property_descriptor p = {.utf8name = "probe", .method = probe};
    napi_define_properties(env, exports, 1, &p);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "math_demo"};
__attribute__((constructor)) static void register_demo(void) { napi_module_register(&module); }
