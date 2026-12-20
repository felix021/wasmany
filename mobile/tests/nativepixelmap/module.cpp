#include <ace/xcomponent/native_interface_xcomponent.h>
#include <multimedia/image_framework/image/image_source_native.h>
#include <multimedia/image_framework/image/pixelmap_native.h>
#include <napi/native_api.h>
#include <native_buffer/native_buffer.h>
#include <native_window/external_window.h>
#include <rawfile/raw_file_manager.h>
#include <stdint.h>

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, nullptr, #expr); return nullptr; } } while (0)

static OHNativeWindow *window;
static unsigned frames, destroyed;

static napi_value number(napi_env env, unsigned value) {
    napi_value result;
    CHECK(napi_create_uint32(env, value, &result) == napi_ok);
    return result;
}

static size_t read_resource(NativeResourceManager *manager, const char *name, uint8_t *out, size_t capacity) {
    RawFile *file = OH_ResourceManager_OpenRawFile(manager, name);
    if (!file) return 0;
    long size = OH_ResourceManager_GetRawFileSize(file);
    int got = size > 0 && (size_t)size <= capacity ? OH_ResourceManager_ReadRawFile(file, out, (size_t)size) : 0;
    OH_ResourceManager_CloseRawFile(file);
    return got > 0 ? (size_t)got : 0;
}

static bool rgba(const uint8_t *p, unsigned r, unsigned g, unsigned b, unsigned a) {
    return p[0] == r && p[1] == g && p[2] == b && p[3] == a;
}

static napi_value show(napi_env env, napi_callback_info info, bool jpeg) {
    napi_value arg;
    size_t argc = 1;
    CHECK(window && napi_get_cb_info(env, info, &argc, &arg, nullptr, nullptr) == napi_ok && argc == 1);
    NativeResourceManager *manager = OH_ResourceManager_InitNativeResourceManager(env, arg);
    CHECK(manager);
    uint8_t encoded[4096];
    OH_ImageSourceNative *source = nullptr;
    size_t size = read_resource(manager, "oversize.png", encoded, sizeof(encoded));
    CHECK(size && OH_ImageSourceNative_CreateFromData(encoded, size, &source) == IMAGE_SOURCE_TOO_LARGE && !source);
    size = read_resource(manager, jpeg ? "image.jpg" : "image.png", encoded, sizeof(encoded));
    OH_ResourceManager_ReleaseNativeResourceManager(manager);
    CHECK(size && OH_ImageSourceNative_CreateFromData(encoded, size, &source) == IMAGE_SUCCESS && source);
    encoded[0] = 0; // The source owns a copy of the encoded data.

    OH_ImageSource_Info *source_info = nullptr;
    uint32_t width, height, count;
    bool hdr = true;
    CHECK(OH_ImageSourceInfo_Create(&source_info) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_GetImageInfo(source, 1, source_info) == IMAGE_BAD_PARAMETER);
    CHECK(OH_ImageSourceNative_GetImageInfo(source, 0, source_info) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_GetFrameCount(source, &count) == IMAGE_SUCCESS && count == 1);
    CHECK(OH_ImageSourceInfo_GetWidth(source_info, &width) == IMAGE_SUCCESS && width == 96);
    CHECK(OH_ImageSourceInfo_GetHeight(source_info, &height) == IMAGE_SUCCESS && height == 64);
    CHECK(OH_ImageSourceInfo_GetDynamicRange(source_info, &hdr) == IMAGE_SUCCESS && !hdr);
    CHECK(OH_ImageSourceInfo_Release(source_info) == IMAGE_SUCCESS);

    OH_DecodingOptions *options = nullptr;
    CHECK(OH_DecodingOptions_Create(&options) == IMAGE_SUCCESS);
    CHECK(OH_DecodingOptions_SetDesiredDynamicRange(options, IMAGE_DYNAMIC_RANGE_SDR) == IMAGE_SUCCESS);
    CHECK(OH_DecodingOptions_SetIndex(options, 1) == IMAGE_SUCCESS);
    OH_PixelmapNative *pixels = nullptr;
    CHECK(OH_ImageSourceNative_CreatePixelmap(source, options, &pixels) == IMAGE_BAD_PARAMETER && !pixels);
    CHECK(OH_DecodingOptions_SetIndex(options, 0) == IMAGE_SUCCESS);
    CHECK(OH_DecodingOptions_SetPixelFormat(options, PIXEL_FORMAT_RGBA_F16) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_CreatePixelmap(source, options, &pixels) == IMAGE_SOURCE_UNSUPPORTED_OPTIONS && !pixels);
    const int32_t format = jpeg ? PIXEL_FORMAT_RGBA_8888 : PIXEL_FORMAT_BGRA_8888;
    CHECK(OH_DecodingOptions_SetPixelFormat(options, format) == IMAGE_SUCCESS);
    Image_Size scale = {48, 0};
    CHECK(OH_DecodingOptions_SetDesiredSize(options, &scale) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_CreatePixelmapUsingAllocator(source, options, IMAGE_ALLOCATOR_TYPE_DMA, &pixels) == IMAGE_SUCCESS);
    OH_Pixelmap_ImageInfo *pixel_info = nullptr;
    CHECK(OH_PixelmapImageInfo_Create(&pixel_info) == IMAGE_SUCCESS);
    CHECK(OH_PixelmapNative_GetImageInfo(pixels, pixel_info) == IMAGE_SUCCESS);
    CHECK(OH_PixelmapImageInfo_GetWidth(pixel_info, &width) == IMAGE_SUCCESS && width == 48);
    CHECK(OH_PixelmapImageInfo_GetHeight(pixel_info, &height) == IMAGE_SUCCESS && height == 32);
    CHECK(OH_PixelmapNative_Release(pixels) == IMAGE_SUCCESS);

    scale = {0, 0};
    CHECK(OH_DecodingOptions_SetDesiredSize(options, &scale) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_CreatePixelmap(source, options, &pixels) == IMAGE_SUCCESS && pixels);
    CHECK(OH_ImageSourceNative_Release(source) == IMAGE_SUCCESS && OH_DecodingOptions_Release(options) == IMAGE_SUCCESS);
    uint32_t stride, bytes;
    int32_t storedFormat, alpha;
    CHECK(OH_PixelmapNative_GetImageInfo(pixels, pixel_info) == IMAGE_SUCCESS);
    CHECK(OH_PixelmapImageInfo_GetRowStride(pixel_info, &stride) == IMAGE_SUCCESS && stride == 96 * 4);
    CHECK(OH_PixelmapImageInfo_GetPixelFormat(pixel_info, &storedFormat) == IMAGE_SUCCESS && storedFormat == format);
    CHECK(OH_PixelmapImageInfo_GetAlphaType(pixel_info, &alpha) == IMAGE_SUCCESS);
    CHECK(alpha == (jpeg ? PIXELMAP_ALPHA_TYPE_OPAQUE : PIXELMAP_ALPHA_TYPE_PREMULTIPLIED));
    CHECK(OH_PixelmapImageInfo_Release(pixel_info) == IMAGE_SUCCESS);
    CHECK(OH_PixelmapNative_GetByteCount(pixels, &bytes) == IMAGE_SUCCESS && bytes == 96 * 64 * 4);

    uint8_t out[96 * 64 * 4 + 1];
    out[0] = out[sizeof(out) - 1] = 0xA5;
    size = 4;
    CHECK(OH_PixelmapNative_ReadPixels(pixels, out, &size) == IMAGE_BAD_PARAMETER && out[0] == 0xA5);
    size = sizeof(out);
    CHECK(OH_PixelmapNative_ReadPixels(pixels, out, &size) == IMAGE_SUCCESS && size == bytes && out[bytes] == 0xA5);
    if (!jpeg) {
        CHECK(rgba(out, 166, 93, 32, 255));
        CHECK(rgba(out + (12 * 96 + 5) * 4, 0, 0, 128, 128));
    } else {
        CHECK(out[0] >= 40 && out[0] <= 44 && out[1] >= 177 && out[1] <= 181 &&
            out[2] >= 92 && out[2] <= 96 && out[3] == 255);
    }
    OH_NativeBuffer *buffer = nullptr;
    CHECK(OH_PixelmapNative_GetNativeBuffer(pixels, &buffer) == IMAGE_SUCCESS && buffer);
    CHECK(OH_NativeBuffer_Reference(buffer) == 0);
    OH_NativeBuffer_Config config;
    OH_NativeBuffer_GetConfig(buffer, &config);
    CHECK(config.width == 96 && config.height == 64 && config.stride == 96 * 4 &&
        config.format == (jpeg ? NATIVEBUFFER_PIXEL_FMT_RGBA_8888 : NATIVEBUFFER_PIXEL_FMT_BGRA_8888));
    void *view = nullptr, *mapped = nullptr;
    CHECK(OH_PixelmapNative_AccessPixels(pixels, &view) == IMAGE_SUCCESS && view);
    CHECK(OH_NativeBuffer_Map(buffer, &mapped) == 0 && mapped && mapped != view);
    volatile uint8_t *producer = static_cast<uint8_t *>(mapped);
    volatile uint8_t *consumer = static_cast<uint8_t *>(view);
    CHECK(producer[0] == out[0] && consumer[0] == out[0]);
    producer[0] = 17;
    CHECK(consumer[0] == 17);
    consumer[0] = out[0];
    CHECK(OH_PixelmapNative_Release(pixels) == IMAGE_BAD_PARAMETER);
    CHECK(OH_PixelmapNative_UnaccessPixels(pixels) == IMAGE_SUCCESS);
    CHECK(OH_NativeBuffer_Unmap(buffer) == 0 && OH_PixelmapNative_Release(pixels) == IMAGE_SUCCESS);

    OHNativeWindowBuffer *wrapper = OH_NativeWindow_CreateNativeWindowBufferFromNativeBuffer(buffer);
    CHECK(wrapper && OH_NativeWindow_NativeWindowAttachBuffer(window, wrapper) == 0);
    CHECK(OH_NativeWindow_NativeWindowFlushBuffer(window, wrapper, -1, Region{}) == 0);
    CHECK(OH_NativeWindow_NativeWindowDetachBuffer(window, wrapper) == 0);
    OH_NativeWindow_DestroyNativeWindowBuffer(wrapper);
    CHECK(OH_NativeBuffer_Unreference(buffer) == 0 && OH_NativeBuffer_GetSeqNum(buffer) == 0);
    ++frames;
    return number(env, frames * 10 + destroyed);
}

static void created(OH_NativeXComponent *, void *surface) {
    window = static_cast<OHNativeWindow *>(surface);
}

static void closed(OH_NativeXComponent *, void *surface) {
    if (window == surface) {
        window = nullptr;
        ++destroyed;
    }
}

static napi_value png(napi_env env, napi_callback_info info) { return show(env, info, false); }
static napi_value jpeg(napi_env env, napi_callback_info info) { return show(env, info, true); }
static napi_value state(napi_env env, napi_callback_info) { return number(env, frames * 10 + destroyed); }
static OH_NativeXComponent_Callback callbacks = {created, nullptr, closed, nullptr};

static napi_value probe_gif(napi_env env, napi_callback_info info) {
    (void)info;
    // A 3x2 animation with transparent holes, restore-previous and restore-background.
    static uint8_t data[] = {
        0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 0x03, 0x00, 0x02, 0x00, 0x81, 0x00,
        0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00,
        0xff, 0x21, 0xff, 0x0b, 0x4e, 0x45, 0x54, 0x53, 0x43, 0x41, 0x50, 0x45,
        0x32, 0x2e, 0x30, 0x03, 0x01, 0x00, 0x00, 0x00, 0x21, 0xf9, 0x04, 0x05,
        0x01, 0x00, 0x00, 0x00, 0x2c, 0x00, 0x00, 0x00, 0x00, 0x03, 0x00, 0x02,
        0x00, 0x00, 0x02, 0x03, 0x4c, 0x60, 0x51, 0x00, 0x21, 0xf9, 0x04, 0x0d,
        0x02, 0x00, 0x00, 0x00, 0x2c, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x01,
        0x00, 0x00, 0x02, 0x02, 0x14, 0x0a, 0x00, 0x21, 0xf9, 0x04, 0x09, 0x03,
        0x00, 0x00, 0x00, 0x2c, 0x01, 0x00, 0x00, 0x00, 0x02, 0x00, 0x01, 0x00,
        0x00, 0x02, 0x02, 0x14, 0x0a, 0x00, 0x21, 0xf9, 0x04, 0x05, 0x04, 0x00,
        0x00, 0x00, 0x2c, 0x02, 0x00, 0x01, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
        0x02, 0x02, 0x5c, 0x01, 0x00, 0x3b
    };
    OH_ImageSourceNative *source = nullptr;
    OH_DecodingOptions *options = nullptr;
    OH_PixelmapNative *map = nullptr;
    uint32_t count = 0;
    int32_t delay[5] = {0, 0, 0, 0, 71};
    CHECK(OH_ImageSourceNative_CreateFromData(data, sizeof(data), &source) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_GetFrameCount(source, &count) == IMAGE_SUCCESS && count == 4);
    CHECK(OH_ImageSourceNative_GetDelayTimeList(source, delay, count - 1) == IMAGE_BAD_PARAMETER && delay[0] == 0);
    CHECK(OH_ImageSourceNative_GetDelayTimeList(source, delay, count) == IMAGE_SUCCESS);
    CHECK(delay[0] == 10 && delay[1] == 20 && delay[2] == 30 && delay[3] == 40 && delay[4] == 71);
    CHECK(OH_DecodingOptions_Create(&options) == IMAGE_SUCCESS);
    CHECK(OH_DecodingOptions_SetIndex(options, 3) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_CreatePixelmap(source, options, &map) == IMAGE_SUCCESS);
    uint8_t pixels[24];
    size_t bytes = sizeof(pixels);
    CHECK(OH_PixelmapNative_ReadPixels(map, pixels, &bytes) == IMAGE_SUCCESS && bytes == sizeof(pixels));
    CHECK(rgba(pixels, 255, 0, 0, 255) && rgba(pixels + 4, 0, 0, 0, 0) &&
        rgba(pixels + 8, 0, 0, 0, 0) && rgba(pixels + 20, 0, 0, 255, 255));
    CHECK(OH_PixelmapNative_Release(map) == IMAGE_SUCCESS);
    CHECK(OH_DecodingOptions_Release(options) == IMAGE_SUCCESS);
    CHECK(OH_ImageSourceNative_Release(source) == IMAGE_SUCCESS);
    return number(env, count);
}

static napi_value init(napi_env env, napi_value exports) {
    napi_value object;
    bool found;
    CHECK(napi_has_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &found) == napi_ok);
    if (found) {
        OH_NativeXComponent *component;
        CHECK(napi_get_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &object) == napi_ok);
        CHECK(napi_unwrap(env, object, reinterpret_cast<void **>(&component)) == napi_ok && component);
        CHECK(OH_NativeXComponent_RegisterCallback(component, &callbacks) == 0);
    }
    napi_property_descriptor methods[] = {
        {.utf8name = "png", .method = png},
        {.utf8name = "jpeg", .method = jpeg},
        {.utf8name = "state", .method = state},
        {.utf8name = "probeGIF", .method = probe_gif},
    };
    CHECK(napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods) == napi_ok);
    return exports;
}
static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "pixelmap_demo"};
__attribute__((constructor)) static void register_demo() { napi_module_register(&module); }
