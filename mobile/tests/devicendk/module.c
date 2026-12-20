#include <deviceinfo.h>
#include <napi/native_api.h>

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

#ifdef PROBE_BUILD_HOST
static napi_value profile(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value value;
    CHECK(napi_create_string_utf8(env, OH_GetBuildHost(), NAPI_AUTO_LENGTH, &value) == napi_ok);
    return value;
}
#else
static int loaded_api;
static const char *loaded_model;

static int same_text(const char *a, const char *b) {
    if (!a || !b) {
        return 0;
    }
    while (*a && *a == *b) {
        ++a;
        ++b;
    }
    return *a == *b;
}

static napi_value profile(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value result, value;
    CHECK(napi_create_object(env, &result) == napi_ok);
    int api = OH_GetSdkApiVersion();
    CHECK(loaded_api == api && OH_GetFirstApiVersion() <= api && OH_GetDistributionOSApiVersion() == api);
    CHECK(loaded_model && loaded_model == OH_GetProductModel());
    CHECK(same_text(OH_GetDistributionOSVersion(), OH_GetOSFullName()));
    CHECK(same_text(OH_GetDistributionOSReleaseType(), OH_GetOsReleaseType()));
    const char *distribution = OH_GetDistributionOSName();
    CHECK(distribution && *distribution == 0);
    CHECK(napi_create_int32(env, api, &value) == napi_ok);
    CHECK(napi_set_named_property(env, result, "api", value) == napi_ok);

    const char *keys[] = { "type", "abi", "os", "brand", "manufacturer", "market", "series", "model", "software",
                           "display", "release" };
    const char *text[] = { OH_GetDeviceType(), OH_GetAbiList(), OH_GetOSFullName(), OH_GetBrand(), OH_GetManufacture(),
                           OH_GetMarketName(), OH_GetProductSeries(), OH_GetProductModel(), OH_GetSoftwareModel(),
                           OH_GetDisplayVersion(), OH_GetOsReleaseType() };
    for (unsigned i = 0; i < sizeof(keys) / sizeof(keys[0]); i++) {
        CHECK(text[i] && *text[i]);
        CHECK(napi_create_string_utf8(env, text[i], NAPI_AUTO_LENGTH, &value) == napi_ok);
        CHECK(napi_set_named_property(env, result, keys[i], value) == napi_ok);
    }
    return result;
}

static napi_value api_level(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value result;
    CHECK(napi_create_int32(env, OH_GetSdkApiVersion(), &result) == napi_ok);
    return result;
}
#endif

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        { .utf8name = "profile", .method = profile },
#ifndef PROBE_BUILD_HOST
        { .utf8name = "apiLevel", .method = api_level },
#endif
    };
    CHECK(napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "deviceinfo_demo" };
__attribute__((constructor)) static void register_demo(void) {
#ifndef PROBE_BUILD_HOST
    loaded_api = OH_GetSdkApiVersion();
    loaded_model = OH_GetProductModel();
#endif
    napi_module_register(&module);
}
