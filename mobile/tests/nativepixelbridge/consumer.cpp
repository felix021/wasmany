#include "probe.h"
#include <multimedia/image_framework/image/pixelmap_native.h>
#include <multimedia/image_framework/image_pixel_map_napi.h>
#include <native_buffer/native_buffer.h>

static OH_PixelmapNative *retained;
static const NativePixelMap *borrowed;

static napi_value roundTrip(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value arg;
    CHECK(!retained && napi_get_cb_info(env, info, &argc, &arg, nullptr, nullptr) == napi_ok && argc == 1);
    OH_PixelmapNative *native = nullptr;
    CHECK(OH_PixelmapNative_ConvertPixelmapNativeFromNapi(env, arg, &native) == IMAGE_SUCCESS && native);
    const NativePixelMap *legacy = OH_PixelMap_InitNativePixelMap(env, arg);
    CHECK(legacy && legacy == OH_PixelMap_InitNativePixelMap(env, arg));
    OhosPixelMapInfos metadata;
    CHECK(OH_PixelMap_GetImageInfo(legacy, &metadata) == 0 && metadata.width == width &&
          metadata.height == height && metadata.rowSize == pitch && metadata.pixelFormat == PIXEL_FORMAT_RGBA_8888);
    OHOS::Media::OhosPixelMapInfo direct;
    CHECK(OHOS::Media::OH_GetImageInfo(env, arg, &direct) == 0 && direct.width == width && direct.height == height);
    int32_t editable = 0, alpha = 1, stride = 0;
    CHECK(OH_PixelMap_GetIsEditable(legacy, &editable) == 0 && editable == 1);
    CHECK(OH_PixelMap_IsSupportAlpha(legacy, &alpha) == 0 && alpha == 0);
    CHECK(OH_PixelMap_GetBytesNumberPerRow(legacy, &stride) == 0 && stride == pitch);

    void *a = nullptr, *b = nullptr, *c = nullptr;
    CHECK(OH_PixelMap_AccessPixels(legacy, &a) == 0 && a);
    CHECK(OHOS::Media::OH_AccessPixels(env, arg, &b) == 0 && a == b);
    CHECK(OH_PixelmapNative_AccessPixels(native, &c) == IMAGE_SUCCESS && c == a);
    CHECK(OHOS::Media::OH_UnAccessPixels(env, arg) == 0);
    CHECK(OH_PixelMap_UnAccessPixels(legacy) == 0);
    CHECK(OH_PixelMap_UnAccessPixels(legacy) != 0);
    auto *pixels = static_cast<uint32_t *>(c);
    CHECK(pixels[width] == initial && pixels[width * height - 1] == initial);
    pixels[width * height - 1] = changed;
    CHECK(OH_PixelmapNative_UnaccessPixels(native) == IMAGE_SUCCESS);

    OH_NativeBuffer *buffer = nullptr;
    CHECK(OH_PixelmapNative_GetNativeBuffer(native, &buffer) == IMAGE_SUCCESS && buffer);
    CHECK(OH_NativeBuffer_Reference(buffer) == 0 && OH_NativeBuffer_Map(buffer, &a) == 0);
    CHECK(static_cast<uint32_t *>(a)[width * height - 1] == changed);
    CHECK(OH_NativeBuffer_Unmap(buffer) == 0 && OH_NativeBuffer_Unreference(buffer) == 0);
    napi_value roundtrip;
    CHECK(OH_PixelmapNative_ConvertPixelmapNativeToNapi(env, native, &roundtrip) == IMAGE_SUCCESS && roundtrip);
    borrowed = legacy;
    retained = native;
    return roundtrip;
}

static napi_value dispose(napi_env env, napi_callback_info info) {
    size_t argc = 1;
    napi_value arg;
    CHECK(retained && napi_get_cb_info(env, info, &argc, &arg, nullptr, nullptr) == napi_ok && argc == 1);
    CHECK(!OH_PixelMap_InitNativePixelMap(env, arg));
    OH_PixelmapNative *invalid = nullptr;
    CHECK(OH_PixelmapNative_ConvertPixelmapNativeFromNapi(env, arg, &invalid) == IMAGE_BAD_PARAMETER && !invalid);
    OhosPixelMapInfos metadata;
    CHECK(OH_PixelMap_GetImageInfo(borrowed, &metadata) != 0);
    uint32_t pixels[width * height];
    size_t size = sizeof(pixels);
    CHECK(OH_PixelmapNative_ReadPixels(retained, reinterpret_cast<uint8_t *>(pixels), &size) == IMAGE_SUCCESS);
    CHECK(size == sizeof(pixels) && pixels[0] == initial && pixels[width * height - 1] == changed);
    CHECK(OH_PixelmapNative_Release(retained) == IMAGE_SUCCESS);
    retained = nullptr;
    borrowed = nullptr;
    napi_value result;
    CHECK(napi_create_uint32(env, 201, &result) == napi_ok);
    return result;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        {.utf8name = "roundTrip", .method = roundTrip},
        {.utf8name = "dispose", .method = dispose},
    };
    CHECK(napi_define_properties(env, exports, 2, methods) == napi_ok);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "pixel_consumer"};
__attribute__((constructor)) static void register_module() { napi_module_register(&module); }
