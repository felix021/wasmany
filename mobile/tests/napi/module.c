#include <node_api.h>

extern void *memcpy(void *, const void *, size_t);

// Cross-compiled as an AArch64 shared object. No host code runs in the guest.
#define CHECK(expr) do { if ((expr) != napi_ok) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static int32_t counter = 40;
static napi_value next(napi_env env, napi_callback_info info) {
    size_t n = 1;
    napi_value arg, result;
    void *data;
    CHECK(napi_get_cb_info(env, info, &n, &arg, NULL, &data));
    int32_t step;
    CHECK(napi_get_value_int32(env, arg, &step));
    int32_t *value = data;
    *value += step;
    CHECK(napi_create_int32(env, *value, &result));
    return result;
}

static napi_value transform(napi_env env, napi_callback_info info) {
    size_t n = 2;
    napi_value args[2], text, number, output, result;
    CHECK(napi_get_cb_info(env, info, &n, args, NULL, NULL));
    char buffer[64];
    size_t length;
    CHECK(napi_get_value_string_utf8(env, args[0], buffer, sizeof(buffer), &length));
    char copy[64];
    memcpy(copy, buffer, length);
    CHECK(napi_create_string_utf8(env, copy, length, &text));
    double d;
    CHECK(napi_get_value_double(env, args[1], &d));
    CHECK(napi_create_double(env, d * 2.5, &number));
    CHECK(napi_create_array(env, &output));
    CHECK(napi_set_element(env, output, 0, text));
    CHECK(napi_set_element(env, output, 1, number));
    CHECK(napi_create_object(env, &result));
    CHECK(napi_set_named_property(env, result, "values", output));
    return result;
}

static napi_ref saved;
static napi_value remember(napi_env env, napi_callback_info info) {
    size_t n = 1;
    napi_value fn;
    CHECK(napi_get_cb_info(env, info, &n, &fn, NULL, NULL));
    CHECK(napi_create_reference(env, fn, 1, &saved));
    return NULL;
}

static napi_value invoke(napi_env env, napi_callback_info info) {
    size_t n = 1;
    napi_value arg, self, result, fn;
    CHECK(napi_get_cb_info(env, info, &n, &arg, &self, NULL));
    CHECK(napi_get_reference_value(env, saved, &fn));
    CHECK(napi_delete_reference(env, saved));
    CHECK(napi_call_function(env, self, fn, 1, &arg, &result));
    return result;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor desc[] = {
        { .utf8name = "next", .method = next, .data = &counter },
        { .utf8name = "remember", .method = remember },
        { .utf8name = "invoke", .method = invoke },
    };
    CHECK(napi_define_properties(env, exports, 3, desc));
    napi_value fn;
    CHECK(napi_create_function(env, "transform", NAPI_AUTO_LENGTH, transform, NULL, &fn));
    CHECK(napi_set_named_property(env, exports, "transform", fn));
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "counter" };
__attribute__((constructor)) static void register_counter(void) {
    napi_module_register(&module);
}
