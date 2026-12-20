#include <napi/native_api.h>

#define CHECK(expr) do { if (!(expr)) return -__LINE__; } while (0)

static int check(napi_env env) {
    napi_value value, saved, error, msg;
    napi_handle_scope outer, inner;
    napi_escapable_handle_scope escape;
    const napi_extended_error_info *last;
    CHECK(napi_open_handle_scope(env, &outer) == napi_ok);
    CHECK(napi_open_handle_scope(env, &inner) == napi_ok);
    CHECK(napi_close_handle_scope(env, outer) == napi_handle_scope_mismatch);
    CHECK(napi_get_last_error_info(env, &last) == napi_ok);
    CHECK(last && last->error_code == napi_handle_scope_mismatch && last->error_message);
    CHECK(napi_close_handle_scope(env, inner) == napi_ok);
    CHECK(napi_open_escapable_handle_scope(env, &escape) == napi_ok);
    CHECK(napi_create_int32(env, 42, &value) == napi_ok);
    CHECK(napi_escape_handle(env, escape, value, &saved) == napi_ok);
    CHECK(napi_escape_handle(env, escape, value, &value) == napi_escape_called_twice);
    CHECK(napi_close_escapable_handle_scope(env, escape) == napi_ok);
    for (int i = 0; i < 600; ++i) {
        CHECK(napi_open_handle_scope(env, &inner) == napi_ok);
        for (int j = 0; j < 16; ++j)
            CHECK(napi_create_int32(env, j, &value) == napi_ok);
        CHECK(napi_close_handle_scope(env, inner) == napi_ok);
    }
    int32_t answer;
    CHECK(napi_get_value_int32(env, saved, &answer) == napi_ok);
    CHECK(napi_throw_type_error(env, "E_TEST", "oops") == napi_ok);
    bool pending = false;
    CHECK(napi_is_exception_pending(env, &pending) == napi_ok && pending);
    CHECK(napi_get_and_clear_last_exception(env, &error) == napi_ok);
    CHECK(napi_is_exception_pending(env, &pending) == napi_ok && !pending);
    CHECK(napi_get_named_property(env, error, "message", &msg) == napi_ok);
    char text[8];
    size_t n;
    CHECK(napi_get_value_string_utf8(env, msg, text, sizeof(text), &n) == napi_ok);
    CHECK(n == 4 && text[0] == 'o' && text[3] == 's');
    napi_ref ref;
    uint32_t count;
    CHECK(napi_create_object(env, &value) == napi_ok);
    CHECK(napi_set_named_property(env, value, "answer", saved) == napi_ok);
    CHECK(napi_create_reference(env, value, 2, &ref) == napi_ok);
    CHECK(napi_reference_unref(env, ref, &count) == napi_ok && count == 1);
    CHECK(napi_reference_unref(env, ref, &count) == napi_ok && count == 0);
    CHECK(napi_reference_ref(env, ref, &count) == napi_ok && count == 1);
    CHECK(napi_close_handle_scope(env, outer) == napi_ok);
    CHECK(napi_get_reference_value(env, ref, &value) == napi_ok && value);
    CHECK(napi_get_named_property(env, value, "answer", &saved) == napi_ok);
    CHECK(napi_get_value_int32(env, saved, &answer) == napi_ok && answer == 42);
    CHECK(napi_delete_reference(env, ref) == napi_ok);
    return answer;
}
static napi_value probe(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value result = NULL;
    napi_create_int32(env, check(env), &result);
    return result;
}

static napi_value init(napi_env env, napi_value exports) {
    const napi_property_descriptor p = {.utf8name = "probe", .method = probe};
    napi_define_properties(env, exports, 1, &p);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "scope_demo"};
__attribute__((constructor)) static void register_demo(void) { napi_module_register(&module); }
