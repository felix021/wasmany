// Records what a real ARM64 CPU does, for TestHardwareVectors.
//
//   clang -O1 -o /tmp/hwvectors hwvectors.c && /tmp/hwvectors words.txt hwvectors.bin   (macOS on Apple silicon)
//   /tmp/hwvectors fpwords.txt fpvectors.bin fp                                         (for TestHardwareFloatingPoint)
//
// words.txt lists instruction words in hex, one per line. Words the CPU rejects are
// skipped. Every record is {uint32 word, uint32 seed, uint64 hash}: the word runs
// once on the register file input_state(seed) and the hash covers the state after
// it. NaN results are avoided, because WebAssembly leaves their bits open. In fp mode
// they are not, and two thirds of the seeds set FPCR and cover FPSR (see fpcr_of).
// Loads and stores must use X15 as base; it points into the middle of a 4 KB page.
#include <libkern/OSCacheControl.h>
#include <pthread.h>
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>

typedef struct { uint64_t x[31], nzcv, v[32][2]; } State; // nzcv: FPCR (in) or FPSR (out) in the high half

static sigjmp_buf trap;
static void on_signal(int s) { siglongjmp(trap, s); }

// Loads *st, calls code, stores the registers back. X18, X29 and X30 stay out of it.
void enter(State* st, void* code);
__asm__(
    ".globl _enter\n.p2align 4\n_enter:\n"
    "stp x29,x30,[sp,#-176]!\nstp x19,x20,[sp,#16]\nstp x21,x22,[sp,#32]\nstp x23,x24,[sp,#48]\n"
    "stp x25,x26,[sp,#64]\nstp x27,x28,[sp,#80]\nstp d8,d9,[sp,#96]\nstp d10,d11,[sp,#112]\n"
    "stp d12,d13,[sp,#128]\nstp d14,d15,[sp,#144]\nstr x0,[sp,#160]\n"
    "mov x30,x1\nldr x1,[x0,#248]\nmsr nzcv,x1\nlsr x2,x1,#32\nmsr fpcr,x2\nmsr fpsr,xzr\nadd x1,x0,#256\n"
    "ld1 {v0.16b-v3.16b},[x1],#64\nld1 {v4.16b-v7.16b},[x1],#64\nld1 {v8.16b-v11.16b},[x1],#64\n"
    "ld1 {v12.16b-v15.16b},[x1],#64\nld1 {v16.16b-v19.16b},[x1],#64\nld1 {v20.16b-v23.16b},[x1],#64\n"
    "ld1 {v24.16b-v27.16b},[x1],#64\nld1 {v28.16b-v31.16b},[x1]\n"
    "ldp x2,x3,[x0,#16]\nldp x4,x5,[x0,#32]\nldp x6,x7,[x0,#48]\nldp x8,x9,[x0,#64]\n"
    "ldp x10,x11,[x0,#80]\nldp x12,x13,[x0,#96]\nldp x14,x15,[x0,#112]\nldp x16,x17,[x0,#128]\n"
    "ldr x19,[x0,#152]\nldp x20,x21,[x0,#160]\nldp x22,x23,[x0,#176]\nldp x24,x25,[x0,#192]\n"
    "ldp x26,x27,[x0,#208]\nldr x28,[x0,#224]\nldp x0,x1,[x0]\nblr x30\n"
    "stp x0,x1,[sp,#-16]!\nldr x0,[sp,#176]\nstp x2,x3,[x0,#16]\nstp x4,x5,[x0,#32]\nstp x6,x7,[x0,#48]\n"
    "stp x8,x9,[x0,#64]\nstp x10,x11,[x0,#80]\nstp x12,x13,[x0,#96]\nstp x14,x15,[x0,#112]\n"
    "stp x16,x17,[x0,#128]\nstr x19,[x0,#152]\nstp x20,x21,[x0,#160]\nstp x22,x23,[x0,#176]\n"
    "stp x24,x25,[x0,#192]\nstp x26,x27,[x0,#208]\nstr x28,[x0,#224]\nldp x2,x3,[sp],#16\nstp x2,x3,[x0]\n"
    "mrs x1,nzcv\nmrs x2,fpsr\norr x1,x1,x2,lsl #32\nstr x1,[x0,#248]\nmsr fpcr,xzr\nadd x1,x0,#256\n"
    "st1 {v0.16b-v3.16b},[x1],#64\nst1 {v4.16b-v7.16b},[x1],#64\nst1 {v8.16b-v11.16b},[x1],#64\n"
    "st1 {v12.16b-v15.16b},[x1],#64\nst1 {v16.16b-v19.16b},[x1],#64\nst1 {v20.16b-v23.16b},[x1],#64\n"
    "st1 {v24.16b-v27.16b},[x1],#64\nst1 {v28.16b-v31.16b},[x1]\n"
    "ldp x19,x20,[sp,#16]\nldp x21,x22,[sp,#32]\nldp x23,x24,[sp,#48]\nldp x25,x26,[sp,#64]\n"
    "ldp x27,x28,[sp,#80]\nldp d8,d9,[sp,#96]\nldp d10,d11,[sp,#112]\nldp d12,d13,[sp,#128]\n"
    "ldp d14,d15,[sp,#144]\nldp x29,x30,[sp],#176\nret\n");

// ---- Mirrored in hwvectors_test.go ----
static uint64_t splitmix(uint64_t* s) {
    uint64_t z = (*s += 0x9E3779B97F4A7C15ull);
    z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9ull;
    z = (z ^ (z >> 27)) * 0x94D049BB133111EBull;
    return z ^ (z >> 31);
}
static const uint64_t kInt[16] = {0, 1, 2, ~0ull, 1ull << 63, ~0ull >> 1, 0x80000000, 0x7fffffff, 0xffffffff, 1ull << 32,
                                  31, 63, 0xffffffff80000000, 0x8000800080008000, 0x7fff7fff7fff7fff, 0x00ff00ff80017f80};
static const uint64_t kF64[16] = {0, 1ull << 63, 0x3ff0000000000000, 0xbff0000000000000, 0x7ff0000000000000, 0xfff0000000000000,
                                  0x7ff8000000000000, 0x3fdfffffffffffff, 1, 0x7fefffffffffffff, 0x43e0000000000000, 0xc3e0000000000000,
                                  0x41e0000000000000, 0x3fe0000000000001, 0x4004000000000000, 0x36a0000000000000};
static const uint32_t kF32[16] = {0, 0x80000000, 0x3f800000, 0xbf800000, 0x7f800000, 0xff800000, 0x7fc00000, 1,
                                  0x807fffff, 0x7f7fffff, 0x4f000000, 0xcf000000, 0x5f000000, 0x3f000000, 0x40200000, 0x33800000};
static uint64_t f64_of(uint64_t r) { double d = (double)(int32_t)r / (double)(1 + ((r >> 32) & 7)) / 65536.0; memcpy(&r, &d, 8); return r; }
static uint32_t f32_of(uint64_t r) { float f = (float)(int32_t)r / 65536.0f; uint32_t b; memcpy(&b, &f, 4); return b; }
static void input_state(uint64_t seed, int mem, State* st) {
    uint64_t s = seed;
    for (int i = 0; i < 31; i++) { uint64_t r = splitmix(&s); st->x[i] = (r & 3) ? r >> ((r >> 2) & 31) : kInt[(r >> 2) & 15]; }
    if (mem) st->x[14] &= 63;
    st->nzcv = (splitmix(&s) & 15) << 28;
    for (int i = 0; i < 64; i++) {
        uint64_t r = splitmix(&s), q = splitmix(&s), v;
        switch (r & 7) {
            case 0: v = kF64[(r >> 3) & 15]; break;
            case 1: case 2: v = f64_of(q); break;
            case 3: v = (uint64_t)kF32[(r >> 3) & 15] << 32 | kF32[(r >> 7) & 15]; break;
            case 4: case 5: v = (uint64_t)f32_of(q) << 32 | f32_of(r >> 24); break;
            case 6: v = kInt[(r >> 3) & 15]; break;
            default: v = q; break;
        }
        st->v[i / 2][i % 2] = v;
    }
}
// RMode, FZ, DN and FZ16 at random, or the default mode with *flags = 0: ignore FPSR.
static uint32_t fpcr_of(uint32_t seed, int* flags) {
    uint64_t s = (uint64_t)seed << 32, r = splitmix(&s);
    *flags = r % 3 != 0;
    return *flags ? (uint32_t)(r >> 8) & 0x03c80000 : 0;
}
static uint8_t page_byte(int i) { return (uint8_t)(i * 167 + 13 + (i >> 8)); }
static uint64_t mix(uint64_t h, uint64_t v) { h = (h ^ v) * 0x100000001b3ull; return h ^ (h >> 29); }
// ---------------------------------------

static int has_nan(uint64_t v) {
    if ((v << 1) > 0xffe0000000000000ull) return 1;
    for (int i = 0; i < 2; i++) if (((v >> (32 * i)) & 0x7fffffff) > 0x7f800000) return 1;
    for (int i = 0; i < 4; i++) if (((v >> (16 * i)) & 0x7fff) > 0x7c00) return 1;
    return 0;
}

int main(int argc, char** argv) {
    if (argc != 3 && argc != 4) return 2;
    static int fp;
    fp = argc == 4;
    FILE *in = fopen(argv[1], "r"), *out = fopen(argv[2], "wb");
    if (!in || !out) return 2;
    uint32_t* code = mmap(0, 16384, PROT_READ | PROT_WRITE | PROT_EXEC, MAP_PRIVATE | MAP_ANON | MAP_JIT, -1, 0);
    if (code == MAP_FAILED) return 1;
    stack_t ss = {.ss_sp = malloc(65536), .ss_size = 65536};
    sigaltstack(&ss, 0);
    struct sigaction sa = {.sa_handler = on_signal, .sa_flags = SA_ONSTACK | SA_NODEFER};
    int sigs[] = {SIGILL, SIGSEGV, SIGBUS, SIGTRAP};
    for (int i = 0; i < 4; i++) sigaction(sigs[i], &sa, 0);
    static uint8_t page[4096] __attribute__((aligned(16384)));
    static State before, st;
    static uint32_t word, seed;
    static int written;
    while (fscanf(in, "%x", &word) == 1) {
        pthread_jit_write_protect_np(0);
        code[0] = word; code[1] = 0xd65f03c0;
        pthread_jit_write_protect_np(1);
        sys_icache_invalidate(code, 8);
        const int mem = ((word >> 25) & 5) == 4;
        static int attempt;
        for (attempt = 0; attempt < (fp ? 2 : 12); attempt++) {
            seed++;
            input_state(seed, mem, &before);
            st = before;
            for (int i = 0; i < 4096; i++) page[i] = page_byte(i);
            if (mem) st.x[15] = (uint64_t)page + 2048;
            static int flags;
            if (fp) st.nzcv |= (uint64_t)fpcr_of(seed, &flags) << 32;
            if (sigsetjmp(trap, 1)) { __asm__ volatile("msr fpcr, xzr"); break; }
            enter(&st, code);
            if (mem) st.x[15] -= (uint64_t)page;
            int nan = 0;
            for (int i = 0; i < 64; i++) nan |= st.v[i / 2][i % 2] != before.v[i / 2][i % 2] && has_nan(st.v[i / 2][i % 2]);
            if (nan && !fp) continue;
            uint64_t h = 0xcbf29ce484222325ull;
            for (int i = 0; i < 29; i++) if (i != 18) h = mix(h, st.x[i]);
            h = mix(h, (uint32_t)st.nzcv >> 28);
            for (int i = 0; i < 64; i++) h = mix(h, st.v[i / 2][i % 2]);
            if (fp && flags) h = mix(h, (st.nzcv >> 32) & 0x0800009f);
            if (mem) for (int i = 0; i < 512; i++) { uint64_t v; memcpy(&v, page + 8 * i, 8); h = mix(h, v); }
            fwrite(&word, 4, 1, out); fwrite(&seed, 4, 1, out); fwrite(&h, 8, 1, out);
            written++;
            if (!fp) break;
        }
    }
    fprintf(stderr, "%d vectors\n", written);
    return 0;
}
