#include <hilog/log.h>
#include <napi/native_api.h>
#include <stdint.h>

#undef LOG_DOMAIN
#undef LOG_TAG
#define LOG_DOMAIN 0x017A
#define LOG_TAG "HilogSDK"

static napi_value number(napi_env env, int32_t value) {
    napi_value result = NULL;
    napi_create_int32(env, value, &result);
    return result;
}

static int vprint(const char *format, ...) {
    va_list args;
    va_start(args, format);
    int result = OH_LOG_VPrint(LOG_APP, LOG_WARN, LOG_DOMAIN, LOG_TAG, format, args);
    va_end(args);
    return result;
}

static napi_value probe(napi_env env, napi_callback_info info) {
    (void)info;
    if (!OH_LOG_IsLoggable(LOG_DOMAIN, LOG_TAG, LOG_INFO)) {
        // A host that has not enabled logs can still start the application.
        return number(env, OH_LOG_PrintMsg(LOG_APP, LOG_INFO, LOG_DOMAIN, LOG_TAG, "disabled") < 0 ? 1 : -1);
    }
    int print = OH_LOG_Print(LOG_APP, LOG_INFO, LOG_DOMAIN, LOG_TAG,
        "ready=%{public}s token=%{private}s fallback=%s value=%{public}lld percent=%%",
        "yes", "private-fixture-secret", "implicit-fixture-secret", 4294967311LL);
    int variadic = vprint("hex=%{public}#x width=%{public}*.*s int=%{public}d fp=%{public}.2f tail=%{public}u",
        0x2a, 5, 3, "abcdef", -32, 1.25, 9u);
    int stacks = OH_LOG_Print(LOG_APP, LOG_DEBUG, LOG_DOMAIN, LOG_TAG,
        "fp=%{public}.1f,%{public}.1f,%{public}.1f,%{public}.1f,%{public}.1f,%{public}.1f,%{public}.1f,%{public}.1f,"
        "%{public}.1f ints=%{public}d,%{public}d,%{public}d,%{public}d",
        1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10, 11, 12, 13);
    int message = OH_LOG_PrintMsg(LOG_APP, LOG_ERROR, LOG_DOMAIN, LOG_TAG, "plain message");
    static const char bounded[] = {'a', 'b', 'c', 'd', 'e', 'f'};
    int length = OH_LOG_PrintMsgByLen(LOG_APP, LOG_FATAL, LOG_DOMAIN, "prefix", 3, bounded, 3);
    return number(env, print >= 0 && variadic >= 0 && stacks >= 0 && message >= 0 && length == 3 ? 42 : -2);
}

static napi_value filter(napi_env env, napi_callback_info info) {
    (void)info;
    OH_LOG_SetMinLogLevel(LOG_ERROR);
    if (OH_LOG_IsLoggable(LOG_DOMAIN, LOG_TAG, LOG_INFO) ||
        OH_LOG_PrintMsg(LOG_APP, LOG_INFO, LOG_DOMAIN, LOG_TAG, "filtered fixture message") >= 0 ||
        !OH_LOG_IsLoggable(LOG_DOMAIN, LOG_TAG, LOG_ERROR)) {
        return number(env, -1);
    }
    OH_LOG_SetLogLevel(LOG_FATAL, PREFER_OPEN_LOG);
    if (!OH_LOG_IsLoggable(LOG_DOMAIN, NULL, LOG_DEBUG)) {
        return number(env, -2);
    }
    OH_LOG_SetLogLevel(LOG_ERROR, PREFER_CLOSE_LOG);
    return number(env, !OH_LOG_IsLoggable(LOG_DOMAIN, LOG_TAG, LOG_INFO) ? 1 : -3);
}

static napi_value burst(napi_env env, napi_callback_info info) {
    (void)info;
    OH_LOG_SetLogLevel(LOG_DEBUG, UNSET_LOGLEVEL);
    int count = 0;
    for (int i = 0; i < 1024; i++) {
        count += OH_LOG_Print(LOG_APP, LOG_INFO, LOG_DOMAIN, LOG_TAG, "burst %{public}04d", i) >= 0;
    }
    return number(env, count);
}

static napi_value init(napi_env env, napi_value exports) {
    const napi_property_descriptor properties[] = {
        {.utf8name = "probe", .method = probe},
        {.utf8name = "filter", .method = filter},
        {.utf8name = "burst", .method = burst},
    };
    napi_define_properties(env, exports, sizeof(properties) / sizeof(properties[0]), properties);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "hilog_demo"};
__attribute__((constructor)) static void register_demo(void) {
    napi_module_register(&module);
}
