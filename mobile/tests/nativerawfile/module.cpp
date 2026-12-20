#include <napi/native_api.h>
#include <rawfile/raw_file_manager.h>
#include <stddef.h>
#include <stdint.h>

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static bool equal(const char *a, const char *b) {
    if (!a || !b) return false;
    while (*a && *a == *b) { a++; b++; }
    return *a == *b;
}

static napi_value probe(napi_env env, napi_callback_info info) {
    size_t n = 2;
    napi_value args[2];
    CHECK(napi_get_cb_info(env, info, &n, args, NULL, NULL) == napi_ok && n == 2);
    CHECK(!OH_ResourceManager_InitNativeResourceManager(env, args[1]));
    NativeResourceManager *manager = OH_ResourceManager_InitNativeResourceManager(env, args[0]);
    CHECK(manager);
    CHECK(!OH_ResourceManager_OpenRawDir(manager, NULL));
    CHECK(!OH_ResourceManager_OpenRawDir(manager, "/"));
    CHECK(!OH_ResourceManager_OpenRawDir(manager, "missing"));
    CHECK(!OH_ResourceManager_OpenRawDir(manager, "payload.bin"));
    CHECK(OH_ResourceManager_IsRawDir(manager, ""));
    CHECK(OH_ResourceManager_IsRawDir(manager, "rawfile/data/"));
    CHECK(!OH_ResourceManager_IsRawDir(manager, "data/blob.bin"));
    CHECK(!OH_ResourceManager_IsRawDir(manager, "other-module"));

    RawDir *root = OH_ResourceManager_OpenRawDir(manager, "");
    CHECK(root && OH_ResourceManager_GetRawFileCount(root) == 2);
    CHECK(equal(OH_ResourceManager_GetRawFileName(root, 0), "payload.bin"));
    CHECK(equal(OH_ResourceManager_GetRawFileName(root, 1), "zero.txt"));
    CHECK(!OH_ResourceManager_GetRawFileName(root, -1) && !OH_ResourceManager_GetRawFileName(root, 2));
    RawDir *nested = OH_ResourceManager_OpenRawDir(manager, "data");
    CHECK(nested && OH_ResourceManager_GetRawFileCount(nested) == 2);
    const char *name = OH_ResourceManager_GetRawFileName(nested, 0);
    CHECK(equal(name, "data/blob.bin"));
    CHECK(equal(OH_ResourceManager_GetRawFileName(nested, 1), "data/large.bin"));
    RawDir *empty = OH_ResourceManager_OpenRawDir(manager, "data/empty/");
    CHECK(empty && OH_ResourceManager_GetRawFileCount(empty) == 0);
    OH_ResourceManager_CloseRawDir(empty);

    CHECK(!OH_ResourceManager_OpenRawFile(manager, "data"));
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "../module.json"));
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "/payload.bin"));
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "data/../payload.bin"));
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "data\\blob.bin"));
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "malformed.bin"));
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "other-module/secret.bin"));
    RawFile *file = OH_ResourceManager_OpenRawFile(manager, name);
    RawFile *zero = OH_ResourceManager_OpenRawFile(manager, "zero.txt");
    RawFile64 *large = OH_ResourceManager_OpenRawFile64(manager, "rawfile/data/large.bin");
    RawFile64 *second = OH_ResourceManager_OpenRawFile64(manager, "data/large.bin");
    CHECK(file && zero && large && second && second != large);
    OH_ResourceManager_ReleaseNativeResourceManager(manager);
    CHECK(!OH_ResourceManager_OpenRawFile(manager, "payload.bin"));

    uint8_t buf[8];
    CHECK(OH_ResourceManager_GetRawFileSize(zero) == 0);
    CHECK(OH_ResourceManager_ReadRawFile(zero, buf, sizeof(buf)) == 0);
    CHECK(OH_ResourceManager_GetRawFileSize(file) == 5);
    CHECK(OH_ResourceManager_ReadRawFile(file, NULL, 1) == 0);
    CHECK(OH_ResourceManager_ReadRawFile(file, buf, 2) == 2 && buf[0] == 0 && buf[1] == 255);
    CHECK(OH_ResourceManager_GetRawFileOffset(file) == 2);
    CHECK(OH_ResourceManager_GetRawFileRemainingLength(file) == 3);
    CHECK(OH_ResourceManager_SeekRawFile(file, -3, 1) == -1);
    CHECK(OH_ResourceManager_GetRawFileOffset(file) == 2);
    CHECK(OH_ResourceManager_SeekRawFile(file, 1, 2) == -1);
    CHECK(OH_ResourceManager_SeekRawFile(file, -2, 2) == 0);
    CHECK(OH_ResourceManager_ReadRawFile(file, buf, sizeof(buf)) == 2 && buf[0] == 42 && buf[1] == 0);
    CHECK(OH_ResourceManager_ReadRawFile(file, buf, sizeof(buf)) == 0);
    CHECK(OH_ResourceManager_SeekRawFile(file, 0, 0) == 0);
    CHECK(OH_ResourceManager_SeekRawFile(file, 1, 1) == 0 && OH_ResourceManager_GetRawFileOffset(file) == 1);

    CHECK(OH_ResourceManager_GetRawFileSize64(large) == (9 << 20) + 2);
    CHECK(OH_ResourceManager_SeekRawFile64(large, INT64_MIN, 1) == -1);
    CHECK(OH_ResourceManager_SeekRawFile64(large, INT64_MAX, 2) == -1);
    CHECK(OH_ResourceManager_SeekRawFile64(large, -2, 2) == 0);
    CHECK(OH_ResourceManager_GetRawFileOffset64(large) == (9 << 20));
    CHECK(OH_ResourceManager_GetRawFileRemainingLength64(large) == 2);
    CHECK(OH_ResourceManager_ReadRawFile64(large, buf, -1) == 0);
    CHECK(OH_ResourceManager_ReadRawFile64(large, buf, sizeof(buf)) == 2 && buf[0] == 17);
    uint32_t marker = buf[1];
    CHECK(OH_ResourceManager_GetRawFileOffset64(second) == 0);
    OH_ResourceManager_CloseRawFile64(large);
    CHECK(OH_ResourceManager_GetRawFileRemainingLength64(second) == (9 << 20) + 2);
    CHECK(OH_ResourceManager_ReadRawFile64(second, buf, 1) == 1 && buf[0] == 0);
    OH_ResourceManager_CloseRawFile64(second);
    OH_ResourceManager_CloseRawFile(zero);
    OH_ResourceManager_CloseRawFile(file);
    CHECK(OH_ResourceManager_ReadRawFile(file, buf, 1) == 0);
    CHECK(OH_ResourceManager_SeekRawFile(file, 0, 0) == -1);
    OH_ResourceManager_CloseRawDir(nested);
    OH_ResourceManager_CloseRawDir(root);
    CHECK(OH_ResourceManager_GetRawFileCount(root) == 0);
    napi_value out;
    CHECK(napi_create_uint32(env, marker, &out) == napi_ok);
    return out;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor prop = {.utf8name = "probe", .method = probe};
    CHECK(napi_define_properties(env, exports, 1, &prop) == napi_ok);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "rawfile_demo"};
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
