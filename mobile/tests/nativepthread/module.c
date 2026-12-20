#define _GNU_SOURCE
#include <errno.h>
#include <hitrace/trace.h>
#include <napi/native_api.h>
#include <pthread.h>
#include <stdint.h>
#include <uv.h>

#define CHECK(expr) do { if (!(expr)) { napi_throw_error(env, NULL, #expr); return NULL; } } while (0)
#define WORKER(expr) do { if (!(expr)) return (void *)(uintptr_t)__LINE__; } while (0)

_Static_assert(sizeof(pthread_t) == 8 && sizeof(pthread_key_t) == 4 &&
    sizeof(pthread_mutex_t) == 40 && sizeof(pthread_cond_t) == 48 && sizeof(pthread_attr_t) == 56 &&
    sizeof(pthread_rwlock_t) == 56 && sizeof(pthread_rwlockattr_t) == 8 && sizeof(pthread_once_t) == 4,
    "OpenHarmony AArch64 pthread ABI");

static pthread_t main_id;
static pthread_key_t key;
static pthread_mutex_t mutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t condition = PTHREAD_COND_INITIALIZER;
static int *main_errno;
static unsigned stage, destructor_calls, events;
static volatile unsigned work;
static uv_async_t handoff;
static napi_env worker_env;

static void destructor(void *arg) {
    if (arg == (void *)19) {
        ++destructor_calls;
        pthread_setspecific(key, (void *)23);
    } else if (arg == (void *)23) {
        ++destructor_calls;
    }
}

static void *waiter(void *arg) {
    OH_HiTrace_StartTrace("wasmany-sdk-worker");
    OH_HiTrace_StartTrace("wasmany-sdk-nested-worker");
    OH_HiTrace_FinishTrace();
    OH_HiTrace_FinishAsyncTrace("wasmany-sdk-cross-thread", -8);
    OH_HiTrace_FinishAsyncTrace("wasmany-sdk-cross-thread", -9);
    WORKER(!pthread_equal(pthread_self(), main_id));
    WORKER(pthread_join(pthread_self(), NULL) == EDEADLK);
    pthread_attr_t local;
    void *stack = NULL;
    size_t stack_size = 0;
    WORKER(pthread_getattr_np(pthread_self(), &local) == 0);
    WORKER(pthread_attr_getstack(&local, &stack, &stack_size) == 0 && stack_size == 65536);
    WORKER((uintptr_t)&local >= (uintptr_t)stack && (uintptr_t)&local < (uintptr_t)stack + stack_size);
    WORKER(pthread_attr_destroy(&local) == 0);
    WORKER(&errno != main_errno && errno == 0);
    errno = 42;
    WORKER(pthread_getspecific(key) == NULL);
    WORKER(pthread_setspecific(key, arg) == 0);
    WORKER(pthread_mutex_lock(&mutex) == 0);
    // Remain inside the lock across at least one scheduler slice.
    for (unsigned n = 0; n < 17000; ++n) work = n;
    stage = 1;
    WORKER(pthread_cond_broadcast(&condition) == 0);
    while (stage == 1) {
        WORKER(pthread_cond_wait(&condition, &mutex) == 0);
    }
    WORKER(pthread_mutex_unlock(&mutex) == 0);
    WORKER(pthread_getspecific(key) == arg && errno == 42);
    OH_HiTrace_FinishTrace();
    return (void *)101;
}

static void *signaler(void *arg) {
    int status = pthread_mutex_trylock(&mutex);
    if (status == EBUSY) {
        WORKER(pthread_mutex_lock(&mutex) == 0);
    } else {
        WORKER(status == 0);
    }
    while (stage == 0) {
        WORKER(pthread_cond_wait(&condition, &mutex) == 0);
    }
    WORKER(stage == 1);
    stage = 2;
    WORKER(pthread_cond_signal(&condition) == 0);
    WORKER(pthread_mutex_unlock(&mutex) == 0);
    pthread_exit(arg);
}

static void *main_signaler(void *arg) {
    WORKER(pthread_mutex_lock(&mutex) == 0);
    stage = 3;
    WORKER(pthread_cond_broadcast(&condition) == 0);
    WORKER(pthread_mutex_unlock(&mutex) == 0);
    return arg;
}

static void *quick(void *arg) { return arg; }

static void *forbidden_napi(void *arg) {
    napi_value val;
    napi_create_uint32(worker_env, 42, &val);
    return arg;
}

static napi_value number(napi_env env, unsigned value) {
    napi_value result;
    CHECK(napi_create_uint32(env, value, &result) == napi_ok);
    return result;
}

static pthread_rwlock_t rwlock = PTHREAD_RWLOCK_INITIALIZER;
static pthread_once_t once = PTHREAD_ONCE_INIT;
static pthread_once_t nested_once = PTHREAD_ONCE_INIT;
static unsigned once_calls, sync_stage;
static pthread_t init_owner, sync_writer_id, sync_late_reader_id;

static void *sync_writer(void *arg);
static void *sync_late_reader(void *arg);

static void nested_initializer(void) { ++once_calls; }

static void initializer(void) {
    pthread_t peer;
    void *result = NULL;
    init_owner = pthread_self();
    if (pthread_once(&nested_once, nested_initializer) == 0 &&
        pthread_create(&peer, NULL, quick, (void *)17) == 0 &&
        pthread_join(peer, &result) == 0 && result == (void *)17) {
        ++once_calls;
    }
}

static void *sync_reader(void *arg) {
    WORKER(pthread_rwlock_rdlock(&rwlock) == 0);
    sync_stage = 1;
    WORKER(pthread_create(&sync_writer_id, NULL, sync_writer, (void *)20) == 0);
    WORKER(pthread_create(&sync_late_reader_id, NULL, sync_late_reader, (void *)21) == 0);
    for (unsigned n = 0; n < 17000; ++n) work = n;
    WORKER(sync_stage == 1 && pthread_rwlock_unlock(&rwlock) == 0);
    WORKER(pthread_once(&once, initializer) == 0 && once_calls == 2);
    return arg;
}

static void *sync_writer(void *arg) {
    WORKER(sync_stage == 1 && pthread_rwlock_trywrlock(&rwlock) == EBUSY);
    WORKER(pthread_rwlock_wrlock(&rwlock) == 0);
    sync_stage = 2;
    WORKER(pthread_rwlock_tryrdlock(&rwlock) == EBUSY);
    WORKER(pthread_rwlock_unlock(&rwlock) == 0);
    WORKER(pthread_once(&once, initializer) == 0 && once_calls == 2);
    return arg;
}

static void *sync_late_reader(void *arg) {
    WORKER(pthread_rwlock_tryrdlock(&rwlock) == EBUSY);
    WORKER(pthread_rwlock_rdlock(&rwlock) == 0);
    WORKER(sync_stage == 2 && pthread_rwlock_unlock(&rwlock) == 0);
    return arg;
}

static void exit_initializer(void) { pthread_exit((void *)22); }

static void *abort_initializer(void *arg) {
    (void)arg;
    pthread_once(&once, exit_initializer);
    return NULL;
}

static napi_value probe_sync(napi_env env) {
    pthread_rwlockattr_t attr;
    int share = -1;
    pthread_t reader;
    void *result = NULL;
    CHECK(pthread_rwlockattr_init(&attr) == 0);
    CHECK(pthread_rwlockattr_getpshared(&attr, &share) == 0 && share == PTHREAD_PROCESS_PRIVATE);
    CHECK(pthread_rwlock_init(&rwlock, &attr) == 0);
    CHECK(pthread_rwlockattr_destroy(&attr) == 0);
    CHECK(pthread_rwlock_rdlock(&rwlock) == 0 && pthread_rwlock_tryrdlock(&rwlock) == 0);
    CHECK(pthread_rwlock_trywrlock(&rwlock) == EBUSY && pthread_rwlock_destroy(&rwlock) == EBUSY);
    CHECK(pthread_rwlock_unlock(&rwlock) == 0 && pthread_rwlock_unlock(&rwlock) == 0);

    once = nested_once = PTHREAD_ONCE_INIT;
    once_calls = sync_stage = 0;
    CHECK(pthread_create(&reader, NULL, sync_reader, (void *)19) == 0);
    CHECK(pthread_join(reader, &result) == 0 && result == (void *)19);
    CHECK(pthread_join(sync_writer_id, &result) == 0 && result == (void *)20);
    CHECK(pthread_join(sync_late_reader_id, &result) == 0 && result == (void *)21);
    CHECK(pthread_equal(reader, init_owner) && once_calls == 2 && sync_stage == 2);
    CHECK(pthread_rwlock_destroy(&rwlock) == 0);

    once = nested_once = PTHREAD_ONCE_INIT;
    once_calls = 0;
    CHECK(pthread_create(&reader, NULL, abort_initializer, NULL) == 0);
    CHECK(pthread_join(reader, &result) == 0 && result == (void *)22);
    CHECK(pthread_once(&once, initializer) == 0 && pthread_once(&once, initializer) == 0 && once_calls == 2);
    CHECK(pthread_equal(main_id, init_owner));
    return number(env, 201);
}

static napi_value joined(napi_env env, napi_callback_info info) {
    (void)info;
    main_id = pthread_self();
    main_errno = &errno;
    errno = 7;
    stage = destructor_calls = 0;
    CHECK(pthread_key_create(&key, destructor) == 0);
    CHECK(pthread_setspecific(key, (void *)5) == 0);

    pthread_attr_t attr;
    size_t size = 0;
    CHECK(pthread_attr_init(&attr) == 0);
    CHECK(pthread_attr_setstacksize(&attr, 32) == EINVAL);
    CHECK(pthread_attr_setstacksize(&attr, 65536) == 0);
    CHECK(pthread_attr_getstacksize(&attr, &size) == 0 && size == 65536);
    pthread_t a, b;
    OH_HiTrace_StartTrace("wasmany-sdk-main");
    OH_HiTrace_StartAsyncTrace("wasmany-sdk-cross-thread", -9);
    CHECK(pthread_create(&a, &attr, waiter, (void *)19) == 0);
    CHECK(pthread_attr_destroy(&attr) == 0);
    CHECK(pthread_create(&b, NULL, signaler, (void *)102) == 0);
    void *ra = NULL, *rb = NULL;
    CHECK(pthread_join(a, &ra) == 0 && ra == (void *)101);
    OH_HiTrace_FinishTrace();
    CHECK(pthread_join(b, &rb) == 0 && rb == (void *)102);
    CHECK(destructor_calls == 2 && errno == 7 && pthread_getspecific(key) == (void *)5);
    CHECK(pthread_join(a, NULL) == ESRCH && pthread_join(main_id, NULL) == EDEADLK);
    CHECK(pthread_key_delete(key) == 0 && pthread_getspecific(key) == NULL);

    CHECK(pthread_mutex_lock(&mutex) == 0);
    CHECK(pthread_create(&a, NULL, main_signaler, (void *)103) == 0);
    while (stage != 3) {
        CHECK(pthread_cond_wait(&condition, &mutex) == 0);
    }
    CHECK(pthread_mutex_unlock(&mutex) == 0);
    CHECK(pthread_join(a, &ra) == 0 && ra == (void *)103);

    pthread_mutexattr_t recursive;
    CHECK(pthread_mutexattr_init(&recursive) == 0);
    CHECK(pthread_mutexattr_settype(&recursive, PTHREAD_MUTEX_RECURSIVE) == 0);
    CHECK(pthread_mutex_init(&mutex, &recursive) == 0);
    CHECK(pthread_mutexattr_destroy(&recursive) == 0);
    CHECK(pthread_mutex_lock(&mutex) == 0 && pthread_mutex_lock(&mutex) == 0);
    CHECK(pthread_mutex_destroy(&mutex) == EBUSY);
    CHECK(pthread_mutex_unlock(&mutex) == 0 && pthread_mutex_unlock(&mutex) == 0);
    CHECK(pthread_mutex_destroy(&mutex) == 0 && pthread_mutex_init(&mutex, NULL) == 0);
    CHECK(pthread_cond_destroy(&condition) == 0 && pthread_cond_init(&condition, NULL) == 0);

    worker_env = env;
    CHECK(pthread_create(&a, NULL, forbidden_napi, NULL) == 0);
    CHECK(pthread_join(a, NULL) == EIO);

    pthread_t batch[16];
    for (unsigned i = 0; i < 16; ++i) {
        CHECK(pthread_create(&batch[i], NULL, quick, (void *)(uintptr_t)(i+1)) == 0);
    }
    CHECK(pthread_create(&a, NULL, quick, NULL) == EAGAIN);
    for (unsigned i = 0; i < 16; ++i) {
        CHECK(pthread_join(batch[i], &ra) == 0 && ra == (void *)(uintptr_t)(i+1));
    }
    return probe_sync(env);
}

static void on_handoff(uv_async_t *handle) {
    if (pthread_equal(pthread_self(), main_id) && events == 2) {
        events = 3;
    }
    uv_close((uv_handle_t *)handle, NULL);
}

static void *background(void *arg) {
    WORKER(!pthread_equal(pthread_self(), main_id));
    for (unsigned n = 0; n < 30000; ++n) work = n;
    events = 2;
    WORKER(uv_async_send(arg) == 0);
    WORKER(uv_async_send(arg) == 0);
    return NULL;
}

static napi_value start(napi_env env, napi_callback_info info) {
    (void)info;
    uv_loop_t *loop = NULL;
    CHECK(napi_get_uv_event_loop(env, &loop) == napi_ok && loop);
    CHECK(uv_async_init(loop, &handoff, on_handoff) == 0);
    main_id = pthread_self();
    events = 1;
    pthread_t thread;
    CHECK(pthread_create(&thread, NULL, background, &handoff) == 0);
    CHECK(pthread_detach(thread) == 0 && pthread_join(thread, NULL) == EINVAL);
    return number(env, events);
}

static void *parked(void *arg) {
    WORKER(pthread_mutex_lock(&mutex) == 0);
    events = 5;
    while (events == 5) {
        WORKER(pthread_cond_wait(&condition, &mutex) == 0);
    }
    WORKER(pthread_mutex_unlock(&mutex) == 0);
    return arg;
}

static napi_value park(napi_env env, napi_callback_info info) {
    (void)info;
    pthread_t thread;
    CHECK(pthread_create(&thread, NULL, parked, NULL) == 0);
    CHECK(pthread_detach(thread) == 0);
    events = 4;
    return number(env, events);
}

static napi_value wake(napi_env env, napi_callback_info info) {
    (void)info;
    CHECK(pthread_mutex_lock(&mutex) == 0);
    CHECK(events == 5);
    events = 6;
    CHECK(pthread_cond_signal(&condition) == 0);
    CHECK(pthread_mutex_unlock(&mutex) == 0);
    return number(env, events);
}

static napi_value status(napi_env env, napi_callback_info info) {
    (void)info;
    return number(env, events);
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor props[] = {
        {.utf8name = "joined", .method = joined},
        {.utf8name = "start", .method = start},
        {.utf8name = "status", .method = status},
        {.utf8name = "park", .method = park},
        {.utf8name = "wake", .method = wake},
    };
    CHECK(napi_define_properties(env, exports, sizeof(props) / sizeof(props[0]), props) == napi_ok);
    return exports;
}

static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "pthread_demo"};
__attribute__((constructor)) static void register_demo(void) { napi_module_register(&module); }
