#include <napi/native_api.h>
#include <native_vsync/native_vsync.h>
#include <native_window/external_window.h>
#include <native_window/graphic_error_code.h>
#include <stdint.h>

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static OHNativeWindow *window;
static OH_NativeVSync *clock, *cancelled;
static uint32_t count, trace, remaining;
static long long timestamp, period;
static int32_t status;

static void present(long long ts, void *data) {
    unsigned digit = (unsigned)(uintptr_t)data;
    if (digit == 5 && timestamp != ts) {
        status = NATIVE_ERROR_INVALID_ARGUMENTS;
        return;
    }
    count++;
    trace = (trace % 1000) * 10 + digit;
    timestamp = ts;
    status = OH_NativeVSync_GetPeriod(clock, &period);
    if (status != 0 || digit == 8) return;
    OHNativeWindowBuffer *buffer;
    int fence;
    status = OH_NativeWindow_NativeWindowRequestBuffer(window, &buffer, &fence);
    if (status != 0) return;
    BufferHandle *memory = OH_NativeWindow_GetBufferHandleFromNative(buffer);
    if (memory && memory->virAddr) {
        for (int y = 0; y < memory->height; y++) {
            uint32_t *row = (uint32_t *)((uint8_t *)memory->virAddr + y * memory->stride);
            for (int x = 0; x < memory->width; x++) {
                row[x] = 0xff804000 | (count & 255);
            }
        }
    }
    status = OH_NativeWindow_NativeWindowFlushBuffer(window, buffer, fence, (Region){0});
    if (status != 0) return;
    if (digit == 4 && cancelled) {
        OH_NativeVSync_Destroy(cancelled);
        cancelled = NULL;
    } else if (digit == 5) {
        status = OH_NativeVSync_RequestFrame(clock, present, (void *)6);
    } else if (digit == 7 && remaining > 0 && --remaining > 0) {
        status = OH_NativeVSync_RequestFrame(clock, present, (void *)7);
    }
}

static napi_value open_surface(napi_env env, napi_callback_info info) {
    size_t n = 1, len;
    napi_value arg;
    char text[24];
    CHECK(napi_get_cb_info(env, info, &n, &arg, NULL, NULL) == napi_ok && n == 1);
    CHECK(napi_get_value_string_utf8(env, arg, text, sizeof(text), &len) == napi_ok && len > 0 && len < 20);
    uint64_t id = 0;
    for (size_t i = 0; i < len; i++) {
        CHECK(text[i] >= '0' && text[i] <= '9');
        id = id * 10 + (unsigned)(text[i] - '0');
    }
    CHECK(OH_NativeWindow_CreateNativeWindowFromSurfaceId(id, &window) == 0);
    CHECK(OH_NativeWindow_NativeWindowHandleOpt(window, SET_BUFFER_GEOMETRY, 48, 32) == 0);
    CHECK((clock = OH_NativeVSync_Create("surface", 7)) != NULL);
    long long before = -1;
    CHECK(OH_NativeVSync_GetPeriod(clock, &before) != 0 && before == -1);
    CHECK(OH_NativeVSync_RequestFrame(clock, NULL, NULL) == NATIVE_ERROR_INVALID_ARGUMENTS);
    CHECK(OH_NativeVSync_RequestFrame(clock, present, (void *)1) == 0);
    return NULL;
}

static napi_value single(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(OH_NativeVSync_RequestFrame(clock, present, (void *)2) == 0);
    CHECK(OH_NativeVSync_RequestFrame(clock, present, (void *)3) == 0);
    return NULL;
}

static napi_value multi(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK((cancelled = OH_NativeVSync_Create("cancelled", 9)) != NULL);
    CHECK(OH_NativeVSync_RequestFrameWithMultiCallback(clock, present, (void *)4) == 0);
    CHECK(OH_NativeVSync_RequestFrameWithMultiCallback(clock, present, (void *)5) == 0);
    CHECK(OH_NativeVSync_RequestFrame(cancelled, present, (void *)9) == 0);
    return NULL;
}

static napi_value animate(napi_env env, napi_callback_info info) {
    napi_value n;
    size_t len = 1;
    int32_t frames;
    CHECK(napi_get_cb_info(env, info, &len, &n, NULL, NULL) == napi_ok && len == 1);
    CHECK(napi_get_value_int32(env, n, &frames) == napi_ok && frames > 0);
    remaining = (uint32_t)frames;
    CHECK(OH_NativeVSync_RequestFrame(clock, present, (void *)7) == 0);
    return NULL;
}

static napi_value count_only(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(OH_NativeVSync_RequestFrame(clock, present, (void *)8) == 0);
    return NULL;
}

static napi_value exhaust(napi_env env, napi_callback_info info) {
    (void)info;
    OH_NativeVSync *many = OH_NativeVSync_Create("many", 4);
    CHECK(many);
    for (int i = 0; i < 256; i++) {
        CHECK(OH_NativeVSync_RequestFrameWithMultiCallback(many, present, (void *)9) == 0);
    }
    CHECK(OH_NativeVSync_RequestFrameWithMultiCallback(many, present, (void *)9) == NATIVE_ERROR_BINDER_ERROR);
    OH_NativeVSync_Destroy(many);
    CHECK(OH_NativeVSync_RequestFrame(many, present, (void *)9) == NATIVE_ERROR_INVALID_ARGUMENTS);
    return NULL;
}

static napi_value stats(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value object, n;
    CHECK(napi_create_object(env, &object) == napi_ok);
    CHECK(napi_create_int32(env, (int32_t)count, &n) == napi_ok && napi_set_named_property(env, object, "count", n) == napi_ok);
    CHECK(napi_create_int32(env, (int32_t)trace, &n) == napi_ok && napi_set_named_property(env, object, "trace", n) == napi_ok);
    CHECK(napi_create_int32(env, status, &n) == napi_ok && napi_set_named_property(env, object, "status", n) == napi_ok);
    CHECK(napi_create_double(env, (double)timestamp, &n) == napi_ok && napi_set_named_property(env, object, "timestamp", n) == napi_ok);
    CHECK(napi_create_double(env, (double)period, &n) == napi_ok && napi_set_named_property(env, object, "period", n) == napi_ok);
    return object;
}

static napi_value destroy(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    OH_NativeVSync_Destroy(clock);
    if (cancelled) OH_NativeVSync_Destroy(cancelled);
    OH_NativeWindow_DestroyNativeWindow(window);
    window = NULL;
    cancelled = clock = NULL;
    return NULL;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        { .utf8name = "open", .method = open_surface },
        { .utf8name = "single", .method = single },
        { .utf8name = "multi", .method = multi },
        { .utf8name = "animate", .method = animate },
        { .utf8name = "exhaust", .method = exhaust },
        { .utf8name = "countOnly", .method = count_only },
        { .utf8name = "stats", .method = stats },
        { .utf8name = "destroy", .method = destroy },
    };
    CHECK(napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "vsync_demo" };
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
