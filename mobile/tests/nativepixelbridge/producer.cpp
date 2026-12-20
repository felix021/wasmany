#include "probe.h"

static napi_value create(napi_env env, napi_callback_info) {
    OhosPixelMapCreateOps config = {width, height, 3, OHOS_PIXEL_MAP_EDITABLE, OHOS_PIXEL_MAP_ALPHA_TYPE_OPAQUE, 0};
    uint32_t rgba[height][width + 1];
    for (auto &row : rgba) {
        for (unsigned col = 0; col < width; ++col) row[col] = initial;
        row[width] = 0xdeadbeef;
    }
    napi_value pixel = nullptr;
    CHECK(OH_PixelMap_CreatePixelMapWithStride(env, config, rgba, sizeof(rgba) - 8, pitch + 4, &pixel) != 0 && !pixel);
    CHECK(OH_PixelMap_CreatePixelMapWithStride(env, config, rgba, sizeof(rgba), pitch + 4, &pixel) == 0 && pixel);
    return pixel;
}

static napi_value checkShared(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value arg;
    CHECK(napi_get_cb_info(env, info, &argc, &arg, nullptr, nullptr) == napi_ok && argc == 1);
    const NativePixelMap *legacy = OH_PixelMap_InitNativePixelMap(env, arg);
    void *addr = nullptr;
    CHECK(legacy && OH_PixelMap_AccessPixels(legacy, &addr) == 0 && addr);
    unsigned color = static_cast<uint32_t *>(addr)[width * height - 1];
    CHECK(OH_PixelMap_UnAccessPixels(legacy) == 0 && color == changed);
    napi_value result;
    CHECK(napi_create_uint32(env, color & 0xff, &result) == napi_ok);
    return result;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        {.utf8name = "create", .method = create},
        {.utf8name = "checkShared", .method = checkShared},
    };
    CHECK(napi_define_properties(env, exports, 2, methods) == napi_ok);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "pixel_producer"};
__attribute__((constructor)) static void register_module() { napi_module_register(&module); }
