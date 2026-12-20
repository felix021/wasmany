#include <napi/native_api.h>
#include <stdbool.h>
#include <stdint.h>

static napi_ref backing;
static uint8_t *last_data;

static napi_value number(napi_env env, int value) {
    napi_value result = NULL;
    napi_create_int32(env, value, &result);
    return result;
}

#define REQUIRE(check, code) do { if (!(check)) return number(env, -(code)); } while (0)

static napi_value make(napi_env env, napi_callback_info info) {
    (void)info;
    napi_value result, buffer, view, big, zero, wrong;
    void *data, *other_data;
    size_t size;
    bool check;
    REQUIRE(napi_create_arraybuffer(env, 16, &data, &buffer) == napi_ok && data, 1);
    REQUIRE(napi_get_arraybuffer_info(env, buffer, &other_data, &size) == napi_ok &&
        data == other_data && size == 16, 2);
    REQUIRE(napi_get_arraybuffer_info(env, buffer, NULL, &size) == napi_ok && size == 16, 3);
    REQUIRE(napi_is_arraybuffer(env, buffer, &check) == napi_ok && check, 4);
    REQUIRE(napi_is_typedarray(env, buffer, &check) == napi_ok && !check, 5);
    REQUIRE(napi_create_arraybuffer(env, 0, &other_data, &zero) == napi_ok && !other_data, 6);
    REQUIRE(napi_get_arraybuffer_info(env, zero, NULL, &size) == napi_ok && size == 0, 7);
    REQUIRE(napi_create_typedarray(env, napi_uint16_array, 2, buffer, 4, &view) == napi_ok, 8);
    REQUIRE(napi_create_typedarray(env, napi_uint16_array, 1, buffer, 3, &wrong) != napi_ok, 9);
    REQUIRE(napi_create_typedarray(env, napi_uint16_array, 8, buffer, 4, &wrong) != napi_ok, 10);
    REQUIRE(napi_is_typedarray(env, view, &check) == napi_ok && check, 11);
    REQUIRE(napi_is_arraybuffer(env, view, &check) == napi_ok && !check, 12);
    REQUIRE(napi_get_arraybuffer_info(env, view, NULL, &size) == napi_arraybuffer_expected, 13);
    last_data = data;
    for (int i = 0; i < 16; i++) {
        REQUIRE(last_data[i] == 0, 14);
    }
    last_data[4] = 11;
    last_data[6] = 22;
    if (backing) napi_delete_reference(env, backing);
    REQUIRE(napi_create_reference(env, buffer, 1, &backing) == napi_ok, 15);
    uint64_t words[] = {UINT64_C(0x0123456789abcdef), UINT64_C(0x8000000000000000), 0};
    REQUIRE(napi_create_bigint_words(env, 1, 3, words, &big) == napi_ok, 16);
    REQUIRE(napi_create_object(env, &result) == napi_ok, 17);
    REQUIRE(napi_set_named_property(env, result, "view", view) == napi_ok &&
        napi_set_named_property(env, result, "big", big) == napi_ok, 18);
    return result;
}

static napi_value update(napi_env env, napi_callback_info info) {
    napi_value argv[2], buffer, direct_buffer, small, unsigned_value;
    size_t argc = 2, length, offset;
    napi_typedarray_type type;
    napi_valuetype type_of;
    void *element_data, *base_data;
    bool lossless;
    uint64_t word, unsigned_result;
    int64_t signed_result;
    int sign;
    REQUIRE(napi_get_cb_info(env, info, &argc, argv, NULL, NULL) == napi_ok && argc == 2, 20);
    REQUIRE(napi_get_typedarray_info(env, argv[0], &type, &length, &element_data, &buffer, &offset) == napi_ok &&
        type == napi_uint16_array && length == 2 && offset == 4, 21);
    REQUIRE(napi_get_reference_value(env, backing, &direct_buffer) == napi_ok, 22);
    REQUIRE(napi_get_arraybuffer_info(env, direct_buffer, &base_data, &length) == napi_ok &&
        base_data == last_data && length == 16 && element_data == last_data + 4, 23);
    REQUIRE(napi_get_arraybuffer_info(env, buffer, &base_data, NULL) == napi_ok && base_data == last_data, 24);
    uint16_t *elements = element_data;
    REQUIRE(elements[0] == 513 && elements[1] == 22, 25);
    REQUIRE(napi_get_element(env, argv[0], 0, &small) == napi_ok, 26);
    int32_t element;
    REQUIRE(napi_get_value_int32(env, small, &element) == napi_ok && element == 513, 27);
    elements[1] = 4660;
    REQUIRE(napi_typeof(env, argv[1], &type_of) == napi_ok && type_of == napi_bigint, 28);
    length = 0;
    REQUIRE(napi_get_value_bigint_words(env, argv[1], NULL, &length, NULL) == napi_ok && length == 2, 29);
    length = 1;
    REQUIRE(napi_get_value_bigint_words(env, argv[1], &sign, &length, &word) == napi_ok &&
        sign == 1 && length == 2 && word == UINT64_C(0x0123456789abcdef), 30);
    REQUIRE(napi_get_value_bigint_uint64(env, argv[1], &unsigned_result, &lossless) == napi_ok &&
        !lossless && unsigned_result == -word, 31);
    REQUIRE(napi_create_bigint_int64(env, INT64_MIN, &small) == napi_ok &&
        napi_get_value_bigint_int64(env, small, &signed_result, &lossless) == napi_ok &&
        lossless && signed_result == INT64_MIN, 32);
    REQUIRE(napi_create_bigint_uint64(env, UINT64_MAX, &unsigned_value) == napi_ok &&
        napi_get_value_bigint_int64(env, unsigned_value, &signed_result, &lossless) == napi_ok &&
        !lossless && signed_result == -1, 33);
    REQUIRE(napi_get_value_bigint_uint64(env, unsigned_value, &unsigned_result, &lossless) == napi_ok &&
        lossless && unsigned_result == UINT64_MAX, 34);
    return number(env, 42);
}

static napi_value init(napi_env env, napi_value exports) {
    const napi_property_descriptor methods[] = {
        {.utf8name = "make", .method = make},
        {.utf8name = "update", .method = update},
    };
    napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "bin_demo"};
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
