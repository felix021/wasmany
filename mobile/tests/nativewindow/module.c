#include <napi/native_api.h>
#include <native_window/external_window.h>
#include <native_window/graphic_error_code.h>
#include <native_buffer/native_buffer.h>
#include <native_image/native_image.h>
#include <stddef.h>
#include <stdint.h>

_Static_assert(sizeof(BufferHandle) == 64 && offsetof(BufferHandle, virAddr) == 32,
    "AArch64 BufferHandle ABI");
_Static_assert(sizeof(Region) == 16 && offsetof(Region, rectNumber) == 8, "AArch64 Region ABI");
_Static_assert(NATIVEBUFFER_PIXEL_FMT_RGBA_8888 == 12 && NATIVEBUFFER_PIXEL_FMT_BGRA_8888 == 20,
    "window pixel format ABI");

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static OHNativeWindow *window;
static unsigned frame_count;

static napi_value number(napi_env env, int32_t value) {
    napi_value out;
    CHECK(napi_create_int32(env, value, &out) == napi_ok);
    return out;
}

static void color(BufferHandle *buffer, uint32_t value) {
    for (int y = 0; y < buffer->height; y++) {
        uint32_t *row = (uint32_t *)((uint8_t *)buffer->virAddr + y * buffer->stride);
        for (int x = 0; x < buffer->width; x++) {
            row[x] = value;
        }
    }
}

static int draw(uint32_t value, Region region, int format) {
    OHNativeWindowBuffer *buffer;
    int fence;
    if (OH_NativeWindow_NativeWindowHandleOpt(window, SET_FORMAT, format) ||
        OH_NativeWindow_NativeWindowRequestBuffer(window, &buffer, &fence)) {
        return 1;
    }
    BufferHandle *memory = OH_NativeWindow_GetBufferHandleFromNative(buffer);
    if (!memory || !memory->virAddr || memory->fd != -1 || fence != -1 ||
        memory->width != 96 || memory->height != 64 || memory->stride != 96 * 4 ||
        memory->size != memory->stride * memory->height || memory->format != format ||
        memory->usage != (NATIVEBUFFER_USAGE_CPU_READ | NATIVEBUFFER_USAGE_CPU_WRITE)) {
        return 2;
    }
    color(memory, value);
    if (OH_NativeWindow_NativeWindowFlushBuffer(window, buffer, -1, region)) {
        return 3;
    }
    // A guest write through the returned buffer must not change a presented frame.
    ((uint32_t *)memory->virAddr)[0] = 0;
    frame_count++;
    return 0;
}

static napi_value open_surface(napi_env env, napi_callback_info info) {
    size_t n = 2;
    napi_value args[2];
    CHECK(napi_get_cb_info(env, info, &n, args, NULL, NULL) == napi_ok && n == 2);
    char text[24];
    size_t len;
    CHECK(napi_get_value_string_utf8(env, args[0], text, sizeof(text), &len) == napi_ok && len > 0 && len < 20);
    uint64_t id = 0;
    for (size_t i = 0; i < len; i++) {
        CHECK(text[i] >= '0' && text[i] <= '9');
        id = id * 10 + (unsigned)(text[i] - '0');
    }
    int32_t value;
    CHECK(napi_get_value_int32(env, args[1], &value) == napi_ok);
    CHECK(OH_NativeWindow_CreateNativeWindowFromSurfaceId(id, &window) == 0);
    CHECK(OH_NativeWindow_NativeObjectReference(window) == 0);
    CHECK(OH_NativeWindow_NativeObjectUnreference(window) == 0);
    uint64_t actual;
    CHECK(OH_NativeWindow_GetSurfaceId(window, &actual) == 0 && actual == id);
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_BUFFER_GEOMETRY, 96, 64) == 0);
    int width, height;
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, GET_BUFFER_GEOMETRY, &height, &width) == 0);
    CHECK(width == 96 && height == 64);
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_USAGE,
        (uint64_t)(NATIVEBUFFER_USAGE_CPU_READ | NATIVEBUFFER_USAGE_CPU_WRITE)) == 0);
    CHECK(draw((uint32_t)value, (Region){0}, NATIVEBUFFER_PIXEL_FMT_RGBA_8888) == 0);
    return number(env, (int32_t)frame_count);
}

static napi_value update(napi_env env, napi_callback_info info) {
    (void)info;
    struct Rect rect = { 8, 6, 16, 12 };
    CHECK(draw(0xffeb8b21, (Region){ &rect, 1 }, NATIVEBUFFER_PIXEL_FMT_BGRA_8888) == 0);
    return number(env, (int32_t)frame_count);
}

static napi_value probe_queue(napi_env env, napi_callback_info info) {
    (void)info;
    int size, fence = 123;
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, GET_BUFFERQUEUE_SIZE, &size) == 0 && size == 3);
    OHNativeWindowBuffer *queue[3], *spare = 0;
    for (int i = 0; i < size; i++) {
        CHECK(OH_NativeWindow_NativeWindowRequestBuffer(window, &queue[i], &fence) == 0 && fence == -1);
    }
    CHECK(OH_NativeWindow_NativeWindowRequestBuffer(window, &spare, &fence) == NATIVE_ERROR_NO_BUFFER);
    CHECK(!spare && fence == -1);
    CHECK(OH_NativeWindow_NativeWindowFlushBuffer(window, queue[0], 10, (Region){0}) == NATIVE_ERROR_UNSUPPORTED);
    BufferHandle *memory = OH_NativeWindow_GetBufferHandleFromNative(queue[0]);
    CHECK(memory);
    color(memory, 0xff0000ff);
    CHECK(OH_NativeWindow_NativeWindowAbortBuffer(window, queue[0]) == 0);
    CHECK(OH_NativeWindow_NativeWindowAbortBuffer(window, queue[0]) == NATIVE_ERROR_BUFFER_STATE_INVALID);
    CHECK(OH_NativeWindow_NativeWindowRequestBuffer(window, &spare, &fence) == 0 && spare == queue[0]);
    CHECK(OH_NativeWindow_NativeWindowAbortBuffer(window, spare) == 0);
    OH_NativeWindow_DestroyNativeWindowBuffer(queue[1]);
    CHECK(!OH_NativeWindow_GetBufferHandleFromNative(queue[1]));
    CHECK(OH_NativeWindow_NativeWindowAbortBuffer(window, queue[2]) == 0);
    return number(env, (int32_t)frame_count);
}

static napi_value probe_budget(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_BUFFER_GEOMETRY, INT32_MAX, 2) == NATIVE_ERROR_INVALID_ARGUMENTS);
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_BUFFER_GEOMETRY, 4096, 1024) == 0);
    OHNativeWindowBuffer *queue[3];
    int fence;
    for (int i = 0; i < 3; i++) {
        CHECK(OH_NativeWindow_NativeWindowRequestBuffer(window, &queue[i], &fence) == 0);
    }
    CHECK(OH_NativeWindow_NativeWindowFlushBuffer(window, queue[0], -1, (Region){0}) == NATIVE_ERROR_MEM_OPERATION_ERROR);
    for (int i = 0; i < 3; i++) {
        CHECK(OH_NativeWindow_NativeWindowAbortBuffer(window, queue[i]) == 0);
        OH_NativeWindow_DestroyNativeWindowBuffer(queue[i]);
    }
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_BUFFER_GEOMETRY, 96, 64) == 0);
    return number(env, (int32_t)frame_count);
}

static napi_value destroy(napi_env env, napi_callback_info info) {
    (void)info;
    OH_NativeWindow_DestroyNativeWindow(window);
    uint64_t id;
    CHECK(OH_NativeWindow_GetSurfaceId(window, &id) == NATIVE_ERROR_INVALID_ARGUMENTS);
    return number(env, (int32_t)frame_count);
}

static void image_frame(void *context) {
    ++*(int *)context;
}

static napi_value probe_image(napi_env env, napi_callback_info info) {
    (void)info;
    OH_NativeImage *image = OH_ConsumerSurface_Create();
    CHECK(image);
    int frames = 0;
    OH_OnFrameAvailableListener listener = { &frames, image_frame };
    CHECK(OH_NativeImage_SetOnFrameAvailableListener(image, listener) == 0);
    CHECK(OH_ConsumerSurface_SetDefaultSize(image, 4, 2) == 0);
    CHECK(OH_ConsumerSurface_SetDefaultUsage(image,
        NATIVEBUFFER_USAGE_CPU_READ | NATIVEBUFFER_USAGE_CPU_WRITE) == 0);
    uint64_t id = 0, window_id = 0;
    CHECK(OH_NativeImage_GetSurfaceId(image, &id) == 0 && id != 0);
    OHNativeWindow *producer = OH_NativeImage_AcquireNativeWindow(image);
    CHECK(producer && OH_NativeWindow_GetSurfaceId(producer, &window_id) == 0 && id == window_id);
    OHNativeWindow *by_id = 0;
    CHECK(OH_NativeWindow_CreateNativeWindowFromSurfaceId(id, &by_id) == 0 && by_id == producer);
    OH_NativeWindow_DestroyNativeWindow(by_id);

    OHNativeWindowBuffer *buffers[3], *item = 0;
    int fence = 123;
    CHECK(OH_NativeImage_AcquireNativeWindowBuffer(image, &item, &fence) == NATIVE_ERROR_NO_BUFFER);
    CHECK(item == 0 && fence == 123);
    for (int i = 0; i < 3; i++) {
        CHECK(OH_NativeWindow_NativeWindowRequestBuffer(producer, &buffers[i], &fence) == 0 && fence == -1);
        BufferHandle *pixels = OH_NativeWindow_GetBufferHandleFromNative(buffers[i]);
        CHECK(pixels && pixels->width == 4 && pixels->height == 2);
        color(pixels, 0xff111100 + (uint32_t)i);
        CHECK(OH_NativeWindow_NativeWindowFlushBuffer(producer, buffers[i], -1, (Region){0}) == 0);
    }
    CHECK(frames == 3 && OH_NativeWindow_NativeWindowRequestBuffer(producer, &item, &fence) == NATIVE_ERROR_NO_BUFFER);
    for (int i = 0; i < 3; i++) {
        CHECK(OH_NativeImage_AcquireNativeWindowBuffer(image, &item, &fence) == 0 && item == buffers[i] && fence == -1);
        CHECK(OH_NativeWindow_NativeObjectReference(item) == 0);
        BufferHandle *pixels = OH_NativeWindow_GetBufferHandleFromNative(item);
        CHECK(pixels && ((uint32_t *)pixels->virAddr)[1] == 0xff111100 + (uint32_t)i);
        CHECK(OH_NativeWindow_NativeObjectUnreference(item) == 0);
    }
    CHECK(OH_NativeWindow_NativeWindowRequestBuffer(producer, &item, &fence) == NATIVE_ERROR_NO_BUFFER);
    CHECK(OH_NativeImage_ReleaseNativeWindowBuffer(image, buffers[0], -1) == 0);
    CHECK(OH_NativeImage_ReleaseNativeWindowBuffer(image, buffers[0], -1) == NATIVE_ERROR_BUFFER_STATE_INVALID);
    CHECK(OH_NativeImage_UnsetOnFrameAvailableListener(image) == 0);
    CHECK(OH_NativeWindow_NativeWindowRequestBuffer(producer, &item, &fence) == 0 && item == buffers[0]);
    CHECK(OH_NativeWindow_NativeWindowFlushBuffer(producer, item, -1, (Region){0}) == 0 && frames == 3);

    float matrix[16];
    CHECK(OH_NativeImage_GetTransformMatrixV2(image, matrix) == 0);
    for (int i = 0; i < 16; i++) {
        CHECK(matrix[i] == (float)(i % 5 == 0));
    }
    OH_NativeImage_Destroy(&image);
    CHECK(!image && !OH_NativeWindow_GetBufferHandleFromNative(buffers[1]));
    CHECK(OH_NativeWindow_CreateNativeWindowFromSurfaceId(id, &by_id) == NATIVE_ERROR_NO_CONSUMER);
    image = OH_NativeImage_Create(0, 0x8d65);
    CHECK(image && OH_NativeImage_GetSurfaceId(image, &window_id) == 0 && window_id != id);
    OH_NativeImage_Destroy(&image);
    CHECK(!image);
    return number(env, frames);
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        { .utf8name = "open", .method = open_surface },
        { .utf8name = "update", .method = update },
        { .utf8name = "probe", .method = probe_queue },
        { .utf8name = "budget", .method = probe_budget },
        { .utf8name = "destroy", .method = destroy },
        { .utf8name = "probeImage", .method = probe_image },
    };
    CHECK(napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "surface_demo" };
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
