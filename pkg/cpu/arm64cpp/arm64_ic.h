#pragma once
// Inline cache feedback: which targets the indirect branches of a guest program reach.
// On this level the class of a receiver is visible only as the method it leads to, so
// a cache is keyed by the address of the branch and compares the branch target.
#include "arm64_abi.h"

static inline WasmAnyICSlot* ic_table(const WasmAnyProfileSlot* profile) {
    return reinterpret_cast<WasmAnyICSlot*>(const_cast<WasmAnyProfileSlot*>(profile + WASMANY_PROFILE_SLOTS));
}

static inline uint32_t ic_hash(uint64_t site) {
    const uint32_t x = static_cast<uint32_t>(site >> 2);
    return (x ^ (x >> 9)) & (WASMANY_IC_SLOTS - 1u);
}

static inline WasmAnyICSlot* ic_find(const WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t site) {
    if (!profile) return nullptr;
    WasmAnyICSlot* t = ic_table(profile);
    const uint32_t h = ic_hash(site);
    for (uint32_t way = 0; way < 2u; way++) {
        WasmAnyICSlot* s = &t[h ^ way];
        if (s->site == site && (s->tag >> 2) == epoch) return s;
    }
    return nullptr;
}

static inline bool ic_megamorphic(const WasmAnyICSlot* s) {
    return s->other > s->count[0] + s->count[1] + s->count[2] + s->count[3];
}

// Counts an arrival. An old site gives way to a new one if it has seen less than it
// (its counts are halved at every conflict).
static inline WasmAnyICSlot* ic_record(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t site, uint64_t target) {
    WasmAnyICSlot* s = ic_find(profile, epoch, site);
    if (__builtin_expect(!s, 0)) {
        WasmAnyICSlot* t = ic_table(profile);
        const uint32_t h = ic_hash(site);
        for (uint32_t way = 0; way < 2u && !s; way++) if ((t[h ^ way].tag >> 2) != epoch) s = &t[h ^ way];
        if (!s) {
            WasmAnyICSlot *a = &t[h], *b = &t[h ^ 1u];
            auto weight = [](const WasmAnyICSlot* x) -> uint64_t {
                return uint64_t{x->count[0]} + x->count[1] + x->count[2] + x->count[3] + x->other;
            };
            WasmAnyICSlot* low = weight(a) <= weight(b) ? a : b;
            for (uint32_t i = 0; i < WASMANY_IC_WAYS; i++) low->count[i] >>= 1;
            low->other >>= 1;
            if (weight(low) != 0u) return nullptr;
            s = low;
        }
        *s = WasmAnyICSlot{};
        s->site = site;
        s->tag = epoch << 2;
    }
    for (uint32_t i = 0; i < WASMANY_IC_WAYS; i++) {
        if (s->count[i] == 0u) s->target[i] = target;
        if (s->target[i] == target) {
            if (s->count[i] < (1u << 28)) s->count[i]++;
            return s;
        }
    }
    if (s->other < (1u << 30)) s->other++;
    return s;
}

// Tier-2 left a region because of an unknown target. True if the site has now changed
// enough for a new translation; the thresholds grow because each one costs a compilation.
static inline bool ic_miss(WasmAnyProfileSlot* profile, uint32_t epoch, uint64_t site, uint64_t target) {
    WasmAnyICSlot* s = ic_record(profile, epoch, site, target);
    if (!s) return false;
    const uint32_t version = s->tag & 3u;
    if (++s->misses < (version < WASMANY_IC_GROWTH ? 64u << (3u * version) : 1024u)) return false;
    s->misses = 0;
    // A site that is done learning still asks: the new translation does not report it.
    if (ic_megamorphic(s)) s->tag |= WASMANY_IC_GROWTH;
    else if (version < WASMANY_IC_GROWTH) s->tag++;
    return true;
}
