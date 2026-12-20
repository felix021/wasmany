#import <UIKit/UIKit.h>
#include <stdlib.h>
#include <malloc/malloc.h>

// Keep all blocks live while the heap grows. Guest loads and stores must
// see the same bytes as the host's calloc and realloc implementations.
enum { blockCount = 280, blockBytes = 512 * 1024 };
static volatile uint64_t *blocks[blockCount];

static uint64_t marker(unsigned i) {
    return UINT64_C(0xfedcba9876543210) ^ ((uint64_t)i << 32) ^ i;
}

static NSString *probe(void) {
    malloc_zone_t *zone = malloc_default_zone();
    if (!zone || !zone->malloc || !zone->size || !zone->free) return @"Missing zone";
    uint8_t *ptr = malloc_zone_calloc(zone, 19, 7);
    if (!ptr || ptr[132] || malloc_size(ptr) < 133 || malloc_zone_from_ptr(ptr) != zone)
        return @"Zone allocation failed";
    ptr[132] = 73;
    ptr = malloc_zone_realloc(zone, ptr, 1025);
    if (!ptr || ptr[132] != 73 || zone->size(zone, ptr) < 1025) return @"Zone resize failed";
    zone->free(zone, ptr);
    ptr = zone->malloc(zone, 81);
    if (!ptr || malloc_size(ptr) < 81) return @"Zone callback failed";
    malloc_zone_free(zone, ptr);
    void *aligned = NULL;
    if (posix_memalign(&aligned, 4096, 100) || !aligned || ((uintptr_t)aligned & 4095))
        return @"Alignment failed";
    free(aligned);

    for (unsigned i = 0; i < blockCount; i++) {
        volatile uint64_t *p = calloc(1, blockBytes);
        if (!p || p[0] || p[blockBytes / 8 - 1]) return @"Allocation failed";
        p[0] = marker(i);
        p[blockBytes / 8 - 1] = ~marker(i);
        blocks[i] = p;
    }
    for (unsigned i = 0; i < blockCount; i++) {
        volatile uint64_t *p = blocks[i];
        if (i % 17 == 0) {
            p = realloc((void *)p, blockBytes * 2);
            if (!p) return @"Reallocation failed";
            blocks[i] = p;
        }
        if (p[0] != marker(i) || p[blockBytes / 8 - 1] != ~marker(i)) return @"Corrupt block";
    }
    for (unsigned i = 0; i < blockCount; i++) free((void *)blocks[i]);
    return @"140 MiB verified";
}

int main(void) {
    UIWindow *window = [[UIWindow alloc] initWithFrame:CGRectMake(0, 0, 390, 844)];
    UILabel *status = [[UILabel alloc] initWithFrame:CGRectMake(20, 80, 300, 40)];
    status.text = probe();
    [window addSubview:status];
    [window makeKeyAndVisible];
    return 0;
}
