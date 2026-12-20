#include <errno.h>
#include <malloc.h>
#include <napi/native_api.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

extern void *__memcpy_chk(void *, const void *, size_t, size_t);
extern void *__memmove_chk(void *, const void *, size_t, size_t);
extern void *__memset_chk(void *, int, size_t, size_t);
extern void *__memchr_chk(const void *, int, size_t, size_t);
extern size_t __strlen_chk(const char *, size_t);
extern char *__strchr_chk(const char *, int, size_t);
extern char *__strrchr_chk(const char *, int, size_t);
extern char *__strcpy_chk(char *, const char *, size_t);

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)

static char *retained;

static napi_value verify(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(!retained || !strcmp(retained, "from constructor"));
    unsigned char *data = calloc(64, 1);
    CHECK(data);
    for (size_t i = 0; i < 64; i++) CHECK(data[i] == 0);
    CHECK(__memset_chk(data, 0x7b, 64, 64) == data);
    CHECK(__memchr_chk(data, 0x7b, 64, 64) == data);
    unsigned char *grown = realloc(data, 257);
    CHECK(grown && grown[0] == 0x7b && grown[63] == 0x7b && malloc_usable_size(grown) >= 257);
    CHECK(__memcpy_chk(grown, "abc", 4, 257) == grown);
    CHECK(__memmove_chk(grown + 1, grown, 4, 256) == grown + 1);
    CHECK(!memcmp(grown, "aabc", 5));
    free(grown);

    char copy[32];
    CHECK(__strcpy_chk(copy, "alphabet", sizeof(copy)) == copy);
    CHECK(__strlen_chk(copy, sizeof(copy)) == 8);
    CHECK(__strchr_chk(copy, 'a', sizeof(copy)) == copy);
    CHECK(__strrchr_chk(copy, 'a', sizeof(copy)) == copy + 4);
    CHECK(__strchr_chk(copy, 0, sizeof(copy)) == copy + 8);
    CHECK(strnlen(copy, 3) == 3 && strncmp(copy, "alpine", 3) == 0);
    CHECK(strstr(copy, "bet") == copy + 5 && strspn(copy, "alp") == 3);
    char *piece = strndup(copy, 3);
    CHECK(piece && !strcmp(piece, "alp"));
    free(piece);

    void *aligned = NULL;
    CHECK(posix_memalign(&aligned, 4096, 257) == 0 && aligned && ((uintptr_t)aligned % 4096) == 0);
    free(aligned);
    volatile size_t large = SIZE_MAX;
    CHECK(calloc(large, 2) == NULL && errno == ENOMEM);
    free(NULL);
    napi_value result;
    CHECK(napi_create_string_utf8(env, "Libc memory and strings passed", NAPI_AUTO_LENGTH, &result) == napi_ok);
    return result;
}

static napi_value release(napi_env env, napi_callback_info info) {
    (void)info;
    free(retained);
    retained = NULL;
    napi_value result;
    CHECK(napi_get_undefined(env, &result) == napi_ok);
    return result;
}

static napi_value violate(napi_env env, napi_callback_info info) {
    (void)env;
    (void)info;
    char guard[8];
    __memset_chk(guard, 0x11, sizeof(guard), sizeof(guard));
    volatile size_t capacity = 4;
    __memcpy_chk(guard, "overflow", sizeof(guard), capacity);
    return NULL;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        { .utf8name = "verify", .method = verify },
        { .utf8name = "release", .method = release },
        { .utf8name = "violate", .method = violate },
    };
    CHECK(napi_define_properties(env, exports, sizeof(methods) / sizeof(methods[0]), methods) == napi_ok);
    return exports;
}

static napi_module module = { .nm_version = 1, .nm_register_func = init, .nm_modname = "libc_demo" };
__attribute__((constructor)) static void setup(void) {
    retained = malloc(32);
    if (retained != NULL) strcpy(retained, "from constructor");
    napi_module_register(&module);
}
