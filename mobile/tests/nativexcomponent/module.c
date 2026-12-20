#include <ace/xcomponent/native_interface_xcomponent.h>
#include <napi/native_api.h>
#include <native_window/external_window.h>
#include <stddef.h>
#include <stdint.h>

_Static_assert(sizeof(OH_NativeXComponent_Callback) == 32, "callback table ABI");
_Static_assert(sizeof(OH_NativeXComponent_TouchPoint) == 56, "touch point ABI");
_Static_assert(sizeof(OH_NativeXComponent_TouchEvent) == 624, "touch event ABI");
_Static_assert(offsetof(OH_NativeXComponent_TouchEvent, touchPoints) == 56 &&
    offsetof(OH_NativeXComponent_TouchEvent, numPoints) == 616, "touch event field offsets");

static OH_NativeXComponent *previous;
static uint32_t mounted, resized, destroyed, touches, cancelled, failed;

// Record native callback failures so the ArkTS side can check them after the callback.
#define REQUIRE(expr) do { if (!(expr)) { failed = __LINE__; return; } } while (0)
#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static void paint(void *window, uint32_t rgba) {
    OHNativeWindowBuffer *buffer;
    int fd;
    REQUIRE(OH_NativeWindow_NativeWindowRequestBuffer(window, &buffer, &fd) == 0 && fd == -1);
    BufferHandle *handle = OH_NativeWindow_GetBufferHandleFromNative(buffer);
    REQUIRE(handle && handle->virAddr && handle->height == 64 && (handle->width == 96 || handle->width == 120));
    for (int y = 0; y < handle->height; y++) {
        uint32_t *row = (uint32_t *)((unsigned char *)handle->virAddr + y * handle->stride);
        for (int x = 0; x < handle->width; x++) row[x] = rgba;
    }
    REQUIRE(OH_NativeWindow_NativeWindowFlushBuffer(window, buffer, fd, (Region){0}) == 0);
}

static void created(OH_NativeXComponent *component, void *window) {
    uint64_t w, h;
    REQUIRE(component && component != previous);
    REQUIRE(OH_NativeXComponent_GetXComponentSize(component, window, &w, &h) == 0 && w == 96 && h == 64);
    REQUIRE(OH_NativeWindow_NativeObjectReference(window) == 0);
    REQUIRE(OH_NativeWindow_NativeObjectUnreference(window) == 0);
    previous = component;
    mounted++;
    paint(window, 0xffa65d20);
}

static void changed(OH_NativeXComponent *component, void *window) {
    uint64_t w, h;
    REQUIRE(component == previous);
    REQUIRE(OH_NativeXComponent_GetXComponentSize(component, window, &w, &h) == 0 && w == 120 && h == 64);
    resized++;
    paint(window, 0xff5eb32a);
}

static void released(OH_NativeXComponent *component, void *window) {
    uint64_t id;
    REQUIRE(component == previous && OH_NativeWindow_GetSurfaceId(window, &id) == 0 && id != 0);
    destroyed++;
}

static void touch(OH_NativeXComponent *component, void *window) {
    OH_NativeXComponent_TouchEvent event;
    OH_NativeXComponent_TouchPointToolType tool;
    REQUIRE(component == previous && OH_NativeXComponent_GetTouchEvent(component, window, &event) == 0);
    REQUIRE(event.numPoints == 1 && event.id == event.touchPoints[0].id);
    REQUIRE(event.x == event.touchPoints[0].x && event.y == event.touchPoints[0].y);
    REQUIRE(event.timeStamp == event.touchPoints[0].timeStamp);
    REQUIRE(OH_NativeXComponent_GetTouchPointToolType(component, 0, &tool) == 0);
    REQUIRE(tool == OH_NATIVEXCOMPONENT_TOOL_TYPE_MOUSE || tool == OH_NATIVEXCOMPONENT_TOOL_TYPE_FINGER);
    if (tool == OH_NATIVEXCOMPONENT_TOOL_TYPE_FINGER && event.id == 5) {
        REQUIRE(event.x == 18.0f && event.y == 25.0f && event.screenX == 31.0f && event.screenY == 89.0f);
        REQUIRE(event.timeStamp == 1200000 && event.force == 0.5f);
    }
    REQUIRE(event.touchPoints[0].isPressed ==
        (event.type == OH_NATIVEXCOMPONENT_DOWN || event.type == OH_NATIVEXCOMPONENT_MOVE));
    touches++;
    switch (event.type) {
        case OH_NATIVEXCOMPONENT_UP:
            paint(window, event.x < 48.0f ? 0xff378cda : 0xff6848cd);
            break;
        case OH_NATIVEXCOMPONENT_CANCEL:
            cancelled++;
            break;
        default:
            break;
    }
}

static OH_NativeXComponent_Callback events = {created, changed, released, touch};

static napi_value counters(napi_env env, napi_callback_info info) {
    (void)info;
    if (failed) {
        napi_value number;
        CHECK(napi_create_uint32(env, failed, &number) == napi_ok);
        return number;
    }
    napi_value number;
    CHECK(napi_create_uint32(env, 10000 * mounted + 1000 * resized + 100 * destroyed + 10 * touches + cancelled,
        &number) == napi_ok);
    return number;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_value object;
    bool has;
    OH_NativeXComponent *component;
    CHECK(napi_has_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &has) == napi_ok);
    if (has) {
        CHECK(napi_get_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &object) == napi_ok);
        CHECK(napi_unwrap(env, object, (void **)&component) == napi_ok && component);
        uint64_t size = 3;
        char name[129];
        CHECK(OH_NativeXComponent_GetXComponentId(component, name, &size) == OH_NATIVEXCOMPONENT_RESULT_BAD_PARAMETER);
        size = sizeof(name);
        CHECK(OH_NativeXComponent_GetXComponentId(component, name, &size) == 0 &&
            size == 6 && name[0] == 'c' && name[5] == 's' && name[6] == '\0');
        CHECK(OH_NativeXComponent_RegisterCallback(component, &events) == 0);
    }
    napi_property_descriptor prop = { .utf8name = "counters", .method = counters };
    CHECK(napi_define_properties(env, exports, 1, &prop) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "xcomponent_demo" };
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
