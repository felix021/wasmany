#include <pthread.h>
#include <stdint.h>

// A guest-built shared object exercises NDK layout, imported calls and the
// actual ARM64 stack, including cleanup after a normal worker return.
static pthread_key_t key;
static int destroyed;
static void destroy(void *p) {
    if (pthread_getspecific(key) == NULL && p == &destroyed) ++destroyed;
}

static void *worker(void *arg) {
    pthread_attr_t attr;
    void *base;
    size_t size;
    if (pthread_getattr_np(pthread_self(), &attr) ||
        pthread_attr_getstack(&attr, &base, &size) ||
        pthread_attr_destroy(&attr)) return NULL;
    uintptr_t offset = (uintptr_t)&attr - (uintptr_t)base;
    if (size != 128 * 1024 || offset >= size || pthread_getspecific(key) ||
        pthread_setspecific(key, &destroyed)) return NULL;
    return arg;
}

int exercise_threads(void) {
    pthread_attr_t attr;
    if (pthread_key_create(&key, destroy) || pthread_attr_init(&attr) ||
        pthread_attr_setstacksize(&attr, 128 * 1024)) return 1;
    destroyed = 0;
    for (int i = 1; i <= 128; ++i) {
        pthread_t thread;
        void *result = NULL;
        if (pthread_create(&thread, &attr, worker, &attr)) return 2;
        if (pthread_join(thread, &result)) return 3;
        if (result != &attr) return 4;
        if (destroyed != i) return 5;
    }
    if (pthread_attr_destroy(&attr) || pthread_key_delete(key)) return 6;
    return 0;
}
