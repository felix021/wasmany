#include <napi/native_api.h>
#include <native_buffer/native_buffer.h>
#include <native_window/external_window.h>
#include <native_window/graphic_error_code.h>
#include <stddef.h>
#include <stdint.h>

_Static_assert(sizeof(OH_NativeBuffer_Config) == 20 && offsetof(OH_NativeBuffer_Config, stride) == 16,
    "AArch64 NativeBuffer config ABI");
_Static_assert(sizeof(BufferHandle) == 64 && offsetof(BufferHandle, virAddr) == 32,
    "AArch64 Window BufferHandle ABI");

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static OHNativeWindow *window;
static uint32_t first_buffer_seq;

static napi_value number(napi_env env, uint32_t n) {
    napi_value out;
    CHECK(napi_create_uint32(env, n, &out) == napi_ok);
    return out;
}

static void fill(void *pixels, OH_NativeBuffer_Config cfg, uint32_t color) {
    for (int y = 0; y < cfg.height; y++) {
        uint32_t *row = (uint32_t *)((unsigned char *)pixels + y * cfg.stride);
        for (int x = 0; x < cfg.width; x++) row[x] = color;
    }
}

static napi_value open_surface(napi_env env, napi_callback_info info) {
    size_t n = 1, len;
    napi_value arg;
    char id[24];
    CHECK(napi_get_cb_info(env, info, &n, &arg, NULL, NULL) == napi_ok && n == 1);
    CHECK(napi_get_value_string_utf8(env, arg, id, sizeof(id), &len) == napi_ok && len > 0 && len < 20);
    uint64_t surface = 0;
    for (size_t i = 0; i < len; i++) {
        CHECK(id[i] >= '0' && id[i] <= '9');
        surface = surface * 10 + (unsigned)(id[i] - '0');
    }
    CHECK(OH_NativeWindow_CreateNativeWindowFromSurfaceId(surface, &window) == 0);
    OH_NativeBuffer_Config cfg = {
        .width = 96, .height = 64, .format = NATIVEBUFFER_PIXEL_FMT_BGRA_8888,
        .usage = NATIVEBUFFER_USAGE_CPU_READ | NATIVEBUFFER_USAGE_CPU_WRITE,
    };
    OH_NativeBuffer_Config invalid = cfg;
    invalid.format = NATIVEBUFFER_PIXEL_FMT_YCBCR_420_SP;
    CHECK(OH_NativeBuffer_Alloc(&invalid) == NULL);
    invalid = cfg;
    invalid.usage = NATIVEBUFFER_USAGE_HW_RENDER;
    CHECK(OH_NativeBuffer_Alloc(&invalid) == NULL);
    OH_NativeBuffer *buffer = OH_NativeBuffer_Alloc(&cfg);
    CHECK(buffer);
    first_buffer_seq = OH_NativeBuffer_GetSeqNum(buffer);
    CHECK(first_buffer_seq != 0);

    OH_NativeBuffer_GetConfig(buffer, &cfg);
    CHECK(cfg.width == 96 && cfg.height == 64 && cfg.stride == 384);
    CHECK(cfg.format == NATIVEBUFFER_PIXEL_FMT_BGRA_8888 &&
        cfg.usage == (NATIVEBUFFER_USAGE_CPU_READ | NATIVEBUFFER_USAGE_CPU_WRITE));
    void *mapped, *again;
    CHECK(OH_NativeBuffer_Map(buffer, &mapped) == 0 && mapped);
    CHECK(OH_NativeBuffer_Map(buffer, &again) == 0 && again == mapped);
    fill(mapped, cfg, 0xffd47924);
    CHECK(OH_NativeBuffer_Unmap(buffer) == 0);

    OHNativeWindowBuffer *wrapper = OH_NativeWindow_CreateNativeWindowBufferFromNativeBuffer(buffer);
    CHECK(wrapper);
    BufferHandle *handle = OH_NativeWindow_GetBufferHandleFromNative(wrapper);
    CHECK(handle && handle->virAddr && handle->virAddr != mapped && handle->stride == cfg.stride &&
        handle->fd == -1 && *(uint32_t *)handle->virAddr == 0xffd47924);
    volatile uint32_t *cpu_pixel = mapped;
    volatile uint32_t *window_pixel = handle->virAddr;
    *cpu_pixel = 0xff010203;
    CHECK(*window_pixel == 0xff010203);
    *window_pixel = 0xffd47924;
    CHECK(*cpu_pixel == 0xffd47924);
    CHECK(OH_NativeBuffer_Unmap(buffer) == 0);
    CHECK(OH_NativeBuffer_Unmap(buffer) == NATIVE_ERROR_BUFFER_STATE_INVALID);
    CHECK(*(uint32_t *)handle->virAddr == 0xffd47924);
    OH_NativeBuffer *borrowed;
    CHECK(OH_NativeBuffer_FromNativeWindowBuffer(wrapper, &borrowed) == 0 && buffer == borrowed);
    CHECK(OH_NativeBuffer_GetSeqNum(borrowed) == first_buffer_seq);
    CHECK(OH_NativeBuffer_Unreference(buffer) == 0); // The window wrapper retains the same storage.
    CHECK(OH_NativeBuffer_Reference(borrowed) == 0);

    CHECK(OH_NativeWindow_NativeWindowAttachBuffer(window, wrapper) == 0);
    CHECK(OH_NativeWindow_NativeWindowAttachBuffer(window, wrapper) == NATIVE_ERROR_BUFFER_IN_CACHE);
    OHNativeWindowBuffer *second_wrapper = OH_NativeWindow_CreateNativeWindowBufferFromNativeBuffer(borrowed);
    CHECK(second_wrapper && second_wrapper != wrapper);
    CHECK(OH_NativeWindow_NativeWindowAttachBuffer(window, second_wrapper) == NATIVE_ERROR_BUFFER_IN_CACHE);
    OH_NativeWindow_DestroyNativeWindowBuffer(second_wrapper);
    CHECK(OH_NativeWindow_NativeWindowFlushBuffer(window, wrapper, -1, (Region){0}) == 0);
    CHECK(OH_NativeWindow_NativeWindowDetachBuffer(window, wrapper) == 0);
    CHECK(OH_NativeWindow_NativeWindowDetachBuffer(window, wrapper) == NATIVE_ERROR_BUFFER_NOT_IN_CACHE);
    OH_NativeWindow_DestroyNativeWindowBuffer(wrapper);
    CHECK(!OH_NativeWindow_GetBufferHandleFromNative(wrapper));
    CHECK(OH_NativeBuffer_Map(borrowed, &again) == 0 && again != mapped && *(uint32_t *)again == 0xffd47924);
    CHECK(OH_NativeBuffer_Unmap(borrowed) == 0);
    CHECK(OH_NativeBuffer_Unreference(borrowed) == 0);
    CHECK(OH_NativeBuffer_GetSeqNum(borrowed) == 0);
    return number(env, first_buffer_seq);
}

static napi_value request_and_present(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_BUFFER_GEOMETRY, 96, 64) == 0);
    OHNativeWindowBuffer *wrapper;
    int fence;
    CHECK(OH_NativeWindow_NativeWindowRequestBuffer(window, &wrapper, &fence) == 0 && fence == -1);
    OH_NativeBuffer *buffer;
    CHECK(OH_NativeBuffer_FromNativeWindowBuffer(wrapper, &buffer) == 0 && buffer);
    uint32_t seq = OH_NativeBuffer_GetSeqNum(buffer);
    CHECK(seq > first_buffer_seq);
    CHECK(OH_NativeBuffer_Reference(buffer) == 0);
    OH_NativeBuffer_Config cfg;
    OH_NativeBuffer_GetConfig(buffer, &cfg);
    CHECK(cfg.format == NATIVEBUFFER_PIXEL_FMT_RGBA_8888 && cfg.stride == 384);
    void *mapped;
    CHECK(OH_NativeBuffer_Map(buffer, &mapped) == 0);
    fill(mapped, cfg, 0xff235e9b);
    CHECK(OH_NativeBuffer_Unmap(buffer) == 0);
    CHECK(OH_NativeWindow_NativeWindowFlushBuffer(window, wrapper, fence, (Region){0}) == 0);
    OH_NativeWindow_DestroyNativeWindow(window);
    window = NULL;
    CHECK(!OH_NativeWindow_GetBufferHandleFromNative(wrapper));
    CHECK(OH_NativeBuffer_Map(buffer, &mapped) == 0 && *(uint32_t *)mapped == 0xff235e9b);
    CHECK(OH_NativeBuffer_Unmap(buffer) == 0);
    CHECK(OH_NativeBuffer_Unreference(buffer) == 0);
    CHECK(OH_NativeBuffer_GetSeqNum(buffer) == 0);
    return number(env, seq);
}

static napi_value probe_budget(napi_env env, napi_callback_info info) {
    (void)info;
    OH_NativeBuffer_Config cfg = {
        .width = 4096, .height = 1024, .format = NATIVEBUFFER_PIXEL_FMT_RGBA_8888,
        .usage = NATIVEBUFFER_USAGE_CPU_WRITE,
    };
    OH_NativeBuffer *buffers[3];
    for (int i = 0; i < 3; i++) {
        buffers[i] = OH_NativeBuffer_Alloc(&cfg);
        CHECK(buffers[i]);
        void *unavailable = NULL;
        CHECK(OH_NativeBuffer_Map(buffers[i], &unavailable) == NATIVE_ERROR_UNSUPPORTED && !unavailable);
    }
    CHECK(OH_NativeBuffer_Alloc(&cfg) == NULL);
    for (int i = 0; i < 3; i++) {
        CHECK(OH_NativeBuffer_Unreference(buffers[i]) == 0);
    }
    return number(env, 3);
}

static napi_value close_surface(napi_env env, napi_callback_info info) {
    (void)info;
    if (window) {
        OH_NativeWindow_DestroyNativeWindow(window);
        window = NULL;
    }
    return number(env, first_buffer_seq);
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        { .utf8name = "open", .method = open_surface },
        { .utf8name = "request", .method = request_and_present },
        { .utf8name = "budget", .method = probe_budget },
        { .utf8name = "close", .method = close_surface },
    };
    CHECK(napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "buffer_demo" };
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
