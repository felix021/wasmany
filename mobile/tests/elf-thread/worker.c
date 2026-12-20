#include <errno.h>
#include <pthread.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <unistd.h>

static pthread_key_t key;
static pthread_once_t once = PTHREAD_ONCE_INIT;
static int once_calls;
static int continued;
static int callbacks;
static int token;

static void clean(void *arg) {
    if (arg == &token && pthread_getspecific(key) == &token) callbacks = 1;
}

static void destroy(void *arg) {
    if (arg == &token && callbacks == 1 && pthread_getspecific(key) == NULL) callbacks = 2;
}

static void init_once(void) {
    if (++once_calls == 1) pthread_exit(&token);
}

static void *once_worker(void *unused) {
    (void)unused;
    if (pthread_setspecific(key, &token)) return NULL;
    pthread_cleanup_push(clean, &token);
    pthread_once(&once, init_once);
    pthread_cleanup_pop(0);
    continued++;
    return NULL;
}

int exercise_nested_exit(void) {
    pthread_t worker;
    void *value = NULL;
    if (pthread_key_create(&key, destroy)) return 1;
    if (pthread_create(&worker, NULL, once_worker, NULL) || pthread_join(worker, &value)) return 2;
    if (value != &token || continued || callbacks != 2) return 3;
    if (pthread_once(&once, init_once) || pthread_once(&once, init_once) || once_calls != 2) return 4;
    if (pthread_key_delete(key)) return 5;
    return 0;
}

static int compare(const void *left, const void *right) {
    (void)left;
    (void)right;
    pthread_exit(&token);
}

static void *sort_worker(void *unused) {
    (void)unused;
    int values[] = {3, 2, 1};
    qsort(values, sizeof(values) / sizeof(values[0]), sizeof(values[0]), compare);
    return NULL;
}

int exercise_sort_exit(void) {
    pthread_t worker;
    void *value = NULL;
    if (pthread_create(&worker, NULL, sort_worker, NULL) || pthread_join(worker, &value)) return 1;
    return value != &token;
}

static void *kernel_worker(void *unused) {
    (void)unused;
    syscall(SYS_exit, 42);
    return &token;
}

static void *svc_worker(void *unused) {
    (void)unused;
    register long number __asm__("x8") = SYS_exit;
    register long status __asm__("x0") = 42;
    __asm__ volatile("svc #0" : "+r"(status) : "r"(number) : "memory");
    return &token;
}

static int exercise_kernel_worker(void *(*start)(void *)) {
    pthread_t worker;
    void *value = &token;
    if (pthread_create(&worker, NULL, start, NULL) || pthread_join(worker, &value)) return 1;
    return value != NULL;
}

int exercise_kernel_exit(void) {
    return exercise_kernel_worker(kernel_worker);
}

int exercise_svc_exit(void) {
    return exercise_kernel_worker(svc_worker);
}

uintptr_t exercise_mapping(size_t length, int raw) {
    void *memory;
    if (raw) {
        memory = (void *)syscall(SYS_mmap, NULL, length, PROT_READ | PROT_WRITE,
                                 MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    } else {
        memory = mmap(NULL, length, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    }
    if (memory == MAP_FAILED || !memory) return 0;
    volatile unsigned char *bytes = memory;
    if (bytes[0] != 0 || bytes[length - 1] != 0) return 0;
    bytes[0] = 63;
    bytes[length - 1] = 71;
    long invalid = raw ? syscall(SYS_munmap, (char *)memory + 1, length)
                       : munmap((char *)memory + 1, length);
    if (invalid != -1 || errno != EINVAL || bytes[0] != 63 || bytes[length - 1] != 71) return 0;
    long status = raw ? syscall(SYS_munmap, memory, length) : munmap(memory, length);
    return status == 0 ? (uintptr_t)memory : 0;
}

#define MEM_PAGE 4096UL

static void *map_memory(void *addr, size_t len, int prot, int extra, int raw) {
    int flags = MAP_PRIVATE | MAP_ANONYMOUS | extra;
    return raw ? (void *)syscall(SYS_mmap, addr, len, prot, flags, -1, 0)
               : mmap(addr, len, prot, flags, -1, 0);
}

static int unmap_memory(void *addr, size_t len, int raw) {
    return raw ? (int)syscall(SYS_munmap, addr, len) : munmap(addr, len);
}

// Leave an unmapped middle range for the host to inspect without reading it.
uintptr_t exercise_mapping_hole(int raw, int reserve) {
    const size_t size = 1024 * 1024;
    int prot = PROT_READ | PROT_WRITE;
    volatile unsigned char *bytes = map_memory(NULL, size, reserve ? PROT_NONE : prot, 0, raw);
    if (bytes == MAP_FAILED) return 0;
    if (reserve && mprotect((void *)bytes, size, prot)) return 0;
    bytes[MEM_PAGE - 1] = 63;
    bytes[size - MEM_PAGE] = 71;
    if (unmap_memory((void *)(bytes + MEM_PAGE), size - 2 * MEM_PAGE - 1, raw)) return 0;
    if (bytes[MEM_PAGE - 1] != 63 || bytes[size - MEM_PAGE] != 71) return 0;
    return (uintptr_t)bytes;
}

int exercise_mapping_refill(uintptr_t address, int raw) {
    const size_t size = 1024 * 1024;
    unsigned char *bytes = (unsigned char *)address;
    volatile unsigned char *hole = map_memory(bytes + MEM_PAGE, MEM_PAGE,
                                               PROT_READ | PROT_WRITE, MAP_FIXED, raw);
    if (hole != bytes + MEM_PAGE || hole[0] != 0 || hole[MEM_PAGE - 1] != 0) return 1;
    hole[0] = 33;
    if (unmap_memory(bytes, 1, raw) || unmap_memory(bytes + size - MEM_PAGE, 1, raw)) return 2;
    if (hole[0] != 33 || unmap_memory(bytes, size, raw)) return 3;
    return unmap_memory(bytes, size, raw) != 0;
}

int exercise_small_mappings(int raw) {
    enum { count = 300 };
    volatile unsigned char *maps[count];
    for (size_t i = 0; i < count; ++i) {
        maps[i] = map_memory(NULL, 3 * MEM_PAGE, PROT_READ | PROT_WRITE, 0, raw);
        if (maps[i] == MAP_FAILED) return 1;
        maps[i][0] = (unsigned char)i;
        maps[i][2 * MEM_PAGE] = (unsigned char)(i >> 8);
    }
    for (size_t i = 0; i < count; ++i) {
        if (unmap_memory((void *)(maps[i] + MEM_PAGE), MEM_PAGE, raw)) return 2;
        if (maps[i][0] != (unsigned char)i || maps[i][2 * MEM_PAGE] != (unsigned char)(i >> 8)) return 3;
        if (unmap_memory((void *)(maps[i] + 2 * MEM_PAGE), 1, raw) ||
            unmap_memory((void *)maps[i], 1, raw)) return 4;
    }
    return 0;
}
