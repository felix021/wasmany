#include <napi/native_api.h>
#include <stddef.h>
#include <stdint.h>
#include <uv.h>

_Static_assert(sizeof(uv_loop_t) == 848 && sizeof(uv_handle_t) == 96 && sizeof(uv_async_t) == 128,
    "OpenHarmony arm64 libuv layout");
_Static_assert(offsetof(uv_loop_t, data) == 0 && offsetof(uv_loop_t, stop_flag) == 48,
    "OpenHarmony arm64 loop fields");
_Static_assert(offsetof(uv_async_t, loop) == 8 && offsetof(uv_async_t, type) == 16 &&
    offsetof(uv_async_t, flags) == 88 && offsetof(uv_async_t, async_cb) == 96 &&
    offsetof(uv_async_t, pending) == 120, "OpenHarmony arm64 async fields");

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)
#define REQUIRE(expr) do { if (!(expr)) { failure = __LINE__; return; } } while (0)

static uv_loop_t manual;
static uv_async_t handle, managed;
static unsigned calls, closes, deliveries, managed_closed, failure;
static char token;

static void managed_close(uv_handle_t *h) {
    REQUIRE(uv_is_closing(h) && !uv_is_active(h) && uv_handle_get_data(h) == &token);
    managed_closed++;
}

static void managed_async(uv_async_t *h) {
    REQUIRE(h == &managed && h->data == &token);
    deliveries++;
    if (deliveries % 2 == 1) {
        REQUIRE(uv_async_send(h) == 0 && uv_async_send(h) == 0);
    } else {
        uv_close((uv_handle_t *)h, managed_close);
    }
}

static void close_reused(uv_handle_t *h) {
    REQUIRE(h == (uv_handle_t *)&handle && uv_is_closing(h) && !uv_is_active(h));
    closes++;
}

static void reused(uv_async_t *h) {
    REQUIRE(h->data == &token);
    calls++;
    uv_close((uv_handle_t *)h, close_reused);
}

static void close_first(uv_handle_t *h) {
    REQUIRE(h == (uv_handle_t *)&handle && uv_is_closing(h) && !uv_is_active(h));
    REQUIRE(uv_handle_get_loop(h) == &manual && uv_handle_get_type(h) == UV_ASYNC);
    REQUIRE(uv_handle_get_data(h) == &token);
    closes++;
    REQUIRE(uv_async_init(&manual, &handle, reused) == 0);
    uv_handle_set_data(h, &token);
    REQUIRE(uv_async_send(&handle) == 0);
}

static void manual_async(uv_async_t *h) {
    REQUIRE(h == &handle && h->loop == &manual && h->type == UV_ASYNC && h->data == &token);
    REQUIRE(uv_run(&manual, UV_RUN_NOWAIT) == UV_EBUSY);
    calls++;
    REQUIRE(uv_async_send(h) == 0);
    if (calls == 1) {
        REQUIRE(uv_async_send(h) == 0);
        uv_stop(&manual);
    } else {
        uv_close((uv_handle_t *)h, close_first);
        uv_close((uv_handle_t *)h, close_first);
        REQUIRE(uv_async_send(h) == UV_ECANCELED);
    }
}

static void neutral(uv_async_t *h) {
    calls++;
    uv_close((uv_handle_t *)h, NULL);
}

static napi_value number(napi_env env, unsigned value) {
    napi_value out;
    CHECK(napi_create_uint32(env, value, &out) == napi_ok);
    return out;
}

static napi_value probe(napi_env env, napi_callback_info info) {
    (void)info;
    calls = closes = failure = 0;
    CHECK(uv_loop_size() == sizeof(uv_loop_t) && uv_handle_size(UV_ASYNC) == sizeof(uv_async_t));
    manual.data = &token;
    CHECK(uv_loop_init(&manual) == 0 && manual.data == &token);
    CHECK(uv_loop_get_data(&manual) == &token);
    uv_loop_set_data(&manual, NULL);
    CHECK(manual.data == NULL);
    CHECK(uv_loop_init(&manual) == UV_EBUSY && uv_loop_alive(&manual) == 0);
    handle.data = &token;
    CHECK(uv_async_init(&manual, &handle, manual_async) == 0);
    CHECK(uv_handle_get_data((uv_handle_t *)&handle) == &token);
    CHECK(uv_loop_close(&manual) == UV_EBUSY && uv_loop_alive(&manual) == 1);
    CHECK(uv_backend_fd(&manual) == -1 && uv_backend_timeout(&manual) == -1);
    CHECK(uv_run(&manual, UV_RUN_NOWAIT) == 1 && calls == 0);

    for (int i = 0; i < 4096; ++i) CHECK(uv_async_send(&handle) == 0);
    CHECK(uv_backend_timeout(&manual) == 0);
    uv_stop(&manual);
    CHECK(uv_run(&manual, UV_RUN_NOWAIT) == 1 && calls == 0);
    CHECK(uv_run(&manual, UV_RUN_ONCE) == 1 && calls == 1 && !failure);
    CHECK(uv_run(&manual, UV_RUN_NOWAIT) == 1 && calls == 2 && closes == 1 && !failure);
    CHECK(uv_run(&manual, UV_RUN_DEFAULT) == 0 && calls == 3 && closes == 2 && !failure);
    CHECK(uv_async_send(&handle) == UV_EINVAL);

    CHECK(uv_async_init(&manual, &handle, neutral) == 0);
    uv_unref((uv_handle_t *)&handle);
    CHECK(uv_loop_alive(&manual) == 0 && !uv_has_ref((uv_handle_t *)&handle));
    CHECK(uv_async_send(&handle) == 0 && uv_run(&manual, UV_RUN_NOWAIT) == 0 && calls == 3);
    CHECK(uv_loop_close(&manual) == UV_EBUSY);
    uv_ref((uv_handle_t *)&handle);
    CHECK(uv_loop_alive(&manual) == 1 && uv_has_ref((uv_handle_t *)&handle));
    CHECK(uv_run(&manual, UV_RUN_NOWAIT) == 0 && calls == 4);
    CHECK(uv_loop_close(&manual) == 0 && uv_loop_close(&manual) == UV_EINVAL);
    CHECK(uv_strerror(UV_EBUSY) && uv_strerror(UV_EBUSY)[0] == 'r');
    return number(env, calls * 10 + closes);
}

static napi_value arm(napi_env env, napi_callback_info info) {
    (void)info;
    uv_loop_t *a = NULL, *b = NULL;
    CHECK(napi_get_uv_event_loop(env, &a) == napi_ok && a);
    CHECK(napi_get_uv_event_loop(env, &b) == napi_ok && b == a);
    CHECK(napi_get_uv_event_loop(env, NULL) == napi_invalid_arg);
    uv_loop_t *d = uv_default_loop();
    CHECK(d && d != a && uv_default_loop() == d && uv_loop_close(d) == 0);
    CHECK(uv_loop_close(a) == UV_EBUSY);
    CHECK(uv_async_init(a, &managed, managed_async) == 0);
    managed.data = &token;
    unsigned before = deliveries;
    for (int i = 0; i < 32; ++i) CHECK(uv_async_send(&managed) == 0);
    CHECK(deliveries == before && !failure);
    return number(env, before);
}

static napi_value status(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(!failure);
    return number(env, deliveries * 10 + managed_closed);
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor props[] = {
        {.utf8name = "probe", .method = probe},
        {.utf8name = "arm", .method = arm},
        {.utf8name = "status", .method = status},
    };
    CHECK(napi_define_properties(env, exports, sizeof(props) / sizeof(props[0]), props) == napi_ok);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "uv_demo"};
__attribute__((constructor)) static void register_demo(void) { napi_module_register(&module); }
