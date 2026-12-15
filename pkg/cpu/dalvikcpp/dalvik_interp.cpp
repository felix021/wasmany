// Pure C++ freestanding Tier-1 Dalvik bytecode interpreter.
// Compiles cleanly with `clang++ --target=wasm32 -O3 -nostdlib` (zero DATA sections)
// AND natively via cgo on Linux/macOS/Android/iOS.
//
// Zero-copy shared state: reads DEX uint16_t bytecode, Dalvik registers, and pinned
// primitive arrays directly out of Go linear memory (wasm32) or Go heap (cgo).

#include "dalvik_abi.h"

namespace {

static inline float bits_to_f32(uint32_t b) {
    union { uint32_t u; float f; } v;
    v.u = b;
    return v.f;
}

static inline uint32_t f32_to_bits(float f) {
    union { uint32_t u; float f; } v;
    v.f = f;
    return v.u;
}

static inline double bits_to_f64(uint64_t b) {
    union { uint64_t u; double d; } v;
    v.u = b;
    return v.d;
}

static inline uint64_t f64_to_bits(double d) {
    union { uint64_t u; double d; } v;
    v.d = d;
    return v.u;
}

static inline int32_t float_to_i32(double f) {
    if (f != f) return 0; // NaN
    if (f >= 2147483647.0) return 2147483647;
    if (f <= -2147483648.0) return (-2147483647 - 1);
    return static_cast<int32_t>(f);
}

static inline int64_t float_to_i64(double f) {
    if (f != f) return 0; // NaN
    if (f >= 9223372036854775808.0) return static_cast<int64_t>(0x7fffffffffffffffULL);
    if (f <= -9223372036854775808.0) return static_cast<int64_t>(0x8000000000000000ULL);
    return static_cast<int64_t>(f);
}

static inline const WasmAnyDalvikArrSlot* find_arr_slot(const WasmAnyDalvikState* st, uint64_t obj_id) {
    if (obj_id == 0) return nullptr;
    uint32_t n = st->arr_count;
    if (n > WASMANY_DEX_MAX_ARRS) n = WASMANY_DEX_MAX_ARRS;
    for (uint32_t i = 0; i < n; i++) {
        if (st->arrs[i].obj_id == obj_id) {
            return &st->arrs[i];
        }
    }
    return nullptr;
}

static inline uint32_t hash_profile_key(uint64_t key) {
    key ^= key >> 33;
    key *= 0xff51afd7ed558ccdULL;
    key ^= key >> 33;
    return static_cast<uint32_t>(key) & WASMANY_DEX_PROFILE_MASK;
}

// Returns 0 = continue Tier-1, 1 = HOT_PC (trigger DBT compile), 2 = COMPILED_PC (jump to Tier-2).
static inline uint32_t profile_bump(WasmAnyDalvikProfileSlot* profile, uint64_t method_key, uint32_t target_pc) {
    if (!profile || method_key == 0) return 0;
    uint64_t key = (method_key << 32) | static_cast<uint64_t>(target_pc);
    uint32_t idx = hash_profile_key(key);
    for (uint32_t probe = 0; probe < 8; probe++) {
        WasmAnyDalvikProfileSlot* slot = &profile[(idx + probe) & WASMANY_DEX_PROFILE_MASK];
        if (slot->key == key) {
            if (slot->flags & WASMANY_DEX_PROF_COMPILED) return 2;
            if (slot->flags & WASMANY_DEX_PROF_BLACKLISTED) return 0;
            uint32_t c = ++slot->count;
            if (c >= WASMANY_DEX_HOT_THRESHOLD) return 1;
            return 0;
        }
        if (slot->key == 0) {
            slot->key = key;
            slot->count = 1;
            slot->flags = 0;
            return 0;
        }
    }
    return 0;
}

static inline bool exec_bin_op(uint8_t sub, int64_t a, int64_t b, int64_t* out) {
    switch (sub) {
    // int (0..10)
    case 0:  *out = static_cast<int64_t>(static_cast<int32_t>(static_cast<uint32_t>(a) + static_cast<uint32_t>(b))); return true;
    case 1:  *out = static_cast<int64_t>(static_cast<int32_t>(static_cast<uint32_t>(a) - static_cast<uint32_t>(b))); return true;
    case 2:  *out = static_cast<int64_t>(static_cast<int32_t>(static_cast<uint32_t>(a) * static_cast<uint32_t>(b))); return true;
    case 3: {
        int32_t ai = static_cast<int32_t>(a);
        int32_t bi = static_cast<int32_t>(b);
        if (bi == 0) return false;
        if (ai == (-2147483647 - 1) && bi == -1) { *out = static_cast<int64_t>(ai); return true; }
        *out = static_cast<int64_t>(ai / bi);
        return true;
    }
    case 4: {
        int32_t ai = static_cast<int32_t>(a);
        int32_t bi = static_cast<int32_t>(b);
        if (bi == 0) return false;
        if (ai == (-2147483647 - 1) && bi == -1) { *out = 0; return true; }
        *out = static_cast<int64_t>(ai % bi);
        return true;
    }
    case 5:  *out = static_cast<int64_t>(static_cast<int32_t>(a) & static_cast<int32_t>(b)); return true;
    case 6:  *out = static_cast<int64_t>(static_cast<int32_t>(a) | static_cast<int32_t>(b)); return true;
    case 7:  *out = static_cast<int64_t>(static_cast<int32_t>(a) ^ static_cast<int32_t>(b)); return true;
    case 8:  *out = static_cast<int64_t>(static_cast<int32_t>(static_cast<uint32_t>(a) << (static_cast<uint32_t>(b) & 0x1fu))); return true;
    case 9:  *out = static_cast<int64_t>(static_cast<int32_t>(a) >> (static_cast<uint32_t>(b) & 0x1fu)); return true;
    case 10: *out = static_cast<int64_t>(static_cast<int32_t>(static_cast<uint32_t>(a) >> (static_cast<uint32_t>(b) & 0x1fu))); return true;

    // long (11..21)
    case 11: *out = static_cast<int64_t>(static_cast<uint64_t>(a) + static_cast<uint64_t>(b)); return true;
    case 12: *out = static_cast<int64_t>(static_cast<uint64_t>(a) - static_cast<uint64_t>(b)); return true;
    case 13: *out = static_cast<int64_t>(static_cast<uint64_t>(a) * static_cast<uint64_t>(b)); return true;
    case 14: {
        if (b == 0) return false;
        if (a == static_cast<int64_t>(0x8000000000000000ULL) && b == -1) { *out = a; return true; }
        *out = a / b;
        return true;
    }
    case 15: {
        if (b == 0) return false;
        if (a == static_cast<int64_t>(0x8000000000000000ULL) && b == -1) { *out = 0; return true; }
        *out = a % b;
        return true;
    }
    case 16: *out = a & b; return true;
    case 17: *out = a | b; return true;
    case 18: *out = a ^ b; return true;
    case 19: *out = static_cast<int64_t>(static_cast<uint64_t>(a) << (static_cast<uint32_t>(b) & 0x3fu)); return true;
    case 20: *out = a >> (static_cast<uint32_t>(b) & 0x3fu); return true;
    case 21: *out = static_cast<int64_t>(static_cast<uint64_t>(a) >> (static_cast<uint32_t>(b) & 0x3fu)); return true;

    // float (22..25; 26 rem-float delegates to Go math.Mod)
    case 22: *out = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(bits_to_f32(static_cast<uint32_t>(a)) + bits_to_f32(static_cast<uint32_t>(b))))); return true;
    case 23: *out = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(bits_to_f32(static_cast<uint32_t>(a)) - bits_to_f32(static_cast<uint32_t>(b))))); return true;
    case 24: *out = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(bits_to_f32(static_cast<uint32_t>(a)) * bits_to_f32(static_cast<uint32_t>(b))))); return true;
    case 25: *out = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(bits_to_f32(static_cast<uint32_t>(a)) / bits_to_f32(static_cast<uint32_t>(b))))); return true;
    case 26: return false;

    // double (27..30; 31 rem-double delegates to Go math.Mod)
    case 27: *out = static_cast<int64_t>(f64_to_bits(bits_to_f64(static_cast<uint64_t>(a)) + bits_to_f64(static_cast<uint64_t>(b)))); return true;
    case 28: *out = static_cast<int64_t>(f64_to_bits(bits_to_f64(static_cast<uint64_t>(a)) - bits_to_f64(static_cast<uint64_t>(b)))); return true;
    case 29: *out = static_cast<int64_t>(f64_to_bits(bits_to_f64(static_cast<uint64_t>(a)) * bits_to_f64(static_cast<uint64_t>(b)))); return true;
    case 30: *out = static_cast<int64_t>(f64_to_bits(bits_to_f64(static_cast<uint64_t>(a)) / bits_to_f64(static_cast<uint64_t>(b)))); return true;
    case 31: return false;
    default: return false;
    }
}

static inline bool exec_lit_op(uint8_t sub, int32_t src, int32_t lit, int32_t* out) {
    switch (sub) {
    case 0:  *out = static_cast<int32_t>(static_cast<uint32_t>(src) + static_cast<uint32_t>(lit)); return true;
    case 1:  *out = static_cast<int32_t>(static_cast<uint32_t>(lit) - static_cast<uint32_t>(src)); return true;
    case 2:  *out = static_cast<int32_t>(static_cast<uint32_t>(src) * static_cast<uint32_t>(lit)); return true;
    case 3:
        if (lit == 0) return false;
        if (src == (-2147483647 - 1) && lit == -1) { *out = src; return true; }
        *out = src / lit;
        return true;
    case 4:
        if (lit == 0) return false;
        if (src == (-2147483647 - 1) && lit == -1) { *out = 0; return true; }
        *out = src % lit;
        return true;
    case 5:  *out = src & lit; return true;
    case 6:  *out = src | lit; return true;
    case 7:  *out = src ^ lit; return true;
    case 8:  *out = static_cast<int32_t>(static_cast<uint32_t>(src) << (static_cast<uint32_t>(lit) & 0x1fu)); return true;
    case 9:  *out = src >> (static_cast<uint32_t>(lit) & 0x1fu); return true;
    case 10: *out = static_cast<int32_t>(static_cast<uint32_t>(src) >> (static_cast<uint32_t>(lit) & 0x1fu)); return true;
    default: return false;
    }
}

} // namespace

extern "C" {

void wasmany_dalvik_profile_mark(WasmAnyDalvikProfileSlot* profile, uint64_t key, uint32_t flag) {
    if (!profile || key == 0) return;
    uint32_t idx = hash_profile_key(key);
    for (uint32_t probe = 0; probe < 8; probe++) {
        WasmAnyDalvikProfileSlot* slot = &profile[(idx + probe) & WASMANY_DEX_PROFILE_MASK];
        if (slot->key == key || slot->key == 0) {
            slot->key = key;
            slot->flags |= flag;
            return;
        }
    }
    WasmAnyDalvikProfileSlot* slot = &profile[idx];
    slot->key = key;
    slot->count = 0;
    slot->flags = flag;
}

uint32_t wasmany_dalvik_find_arr(const WasmAnyDalvikState* st, uint64_t obj_id) {
    const WasmAnyDalvikArrSlot* slot = find_arr_slot(st, obj_id);
    return static_cast<uint32_t>(reinterpret_cast<uintptr_t>(slot));
}

uint32_t wasmany_dalvik_run(
    WasmAnyDalvikState* st,
    WasmAnyDalvikProfileSlot* profile,
    uint64_t max_steps
) {
    const uint16_t* insns = reinterpret_cast<const uint16_t*>(static_cast<uintptr_t>(st->code_ptr));
    const uint32_t code_len = st->code_len;
    const uint32_t num_regs = st->num_regs;
    int64_t* num = st->num;
    uint64_t* ref_id = st->ref_id;
    uint32_t pc = st->pc;
    uint64_t executed = 0;

    if (!insns || num_regs > WASMANY_DEX_MAX_REGS) {
        st->exit_reason = WASMANY_DEX_EXIT_UNHANDLED;
        return WASMANY_DEX_EXIT_UNHANDLED;
    }

    auto finish = [&](uint32_t reason) -> uint32_t {
        st->pc = pc;
        st->steps += executed;
        st->exit_reason = reason;
        return reason;
    };

    while (executed < max_steps) {
        if (pc >= code_len) {
            return finish(WASMANY_DEX_EXIT_FAULT);
        }
        const uint32_t cur_pc = pc;
        const uint16_t w0 = insns[pc];
        const uint8_t op = static_cast<uint8_t>(w0 & 0xffu);

        switch (op) {
        case 0x00: // nop
            pc += 1;
            executed++;
            break;

        // --- move (12x, 22x, 32x) ---
        case 0x01: case 0x04: case 0x07: {
            uint32_t dst = (w0 >> 8) & 0xfu;
            uint32_t src = (w0 >> 12) & 0xfu;
            num[dst] = num[src];
            ref_id[dst] = ref_id[src];
            pc += 1;
            executed++;
            break;
        }
        case 0x02: case 0x05: case 0x08: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t src = insns[pc + 1];
            if (dst >= num_regs || src >= num_regs) return finish(WASMANY_DEX_EXIT_UNHANDLED);
            num[dst] = num[src];
            ref_id[dst] = ref_id[src];
            pc += 2;
            executed++;
            break;
        }
        case 0x03: case 0x06: case 0x09: {
            if (pc + 2 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = insns[pc + 1];
            uint32_t src = insns[pc + 2];
            if (dst >= num_regs || src >= num_regs) return finish(WASMANY_DEX_EXIT_UNHANDLED);
            num[dst] = num[src];
            ref_id[dst] = ref_id[src];
            pc += 3;
            executed++;
            break;
        }

        // --- return ---
        case 0x0e: // return-void
            executed++;
            return finish(WASMANY_DEX_EXIT_RET_VOID);
        case 0x0f: // return
        case 0x10: // return-wide
            st->ret_reg = (w0 >> 8) & 0xffu;
            executed++;
            return finish(WASMANY_DEX_EXIT_RET_PRIM);
        case 0x11: // return-object
            st->ret_reg = (w0 >> 8) & 0xffu;
            executed++;
            return finish(WASMANY_DEX_EXIT_RET_OBJ);

        // --- const ---
        case 0x12: { // const/4
            uint32_t dst = (w0 >> 8) & 0xfu;
            int32_t lit = static_cast<int32_t>(static_cast<int16_t>(w0) >> 12);
            num[dst] = static_cast<int64_t>(lit);
            ref_id[dst] = 0;
            pc += 1;
            executed++;
            break;
        }
        case 0x13: { // const/16
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            int32_t lit = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
            num[dst] = static_cast<int64_t>(lit);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }
        case 0x14: { // const
            if (pc + 2 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            int32_t lit = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
            num[dst] = static_cast<int64_t>(lit);
            ref_id[dst] = 0;
            pc += 3;
            executed++;
            break;
        }
        case 0x15: { // const/high16
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            int32_t lit = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) << 16);
            num[dst] = static_cast<int64_t>(lit);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }
        case 0x16: { // const-wide/16
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            num[dst] = static_cast<int64_t>(static_cast<int16_t>(insns[pc + 1]));
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }
        case 0x17: { // const-wide/32
            if (pc + 2 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            int32_t lit = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
            num[dst] = static_cast<int64_t>(lit);
            ref_id[dst] = 0;
            pc += 3;
            executed++;
            break;
        }
        case 0x18: { // const-wide
            if (pc + 4 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint64_t lo = static_cast<uint64_t>(insns[pc + 1]) | (static_cast<uint64_t>(insns[pc + 2]) << 16);
            uint64_t hi = static_cast<uint64_t>(insns[pc + 3]) | (static_cast<uint64_t>(insns[pc + 4]) << 16);
            num[dst] = static_cast<int64_t>(lo | (hi << 32));
            ref_id[dst] = 0;
            pc += 5;
            executed++;
            break;
        }
        case 0x19: { // const-wide/high16
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            num[dst] = static_cast<int64_t>(static_cast<uint64_t>(insns[pc + 1]) << 48);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }

        // --- array-length (12x) ---
        case 0x21: {
            uint32_t dst = (w0 >> 8) & 0xfu;
            uint32_t src = (w0 >> 12) & 0xfu;
            const WasmAnyDalvikArrSlot* slot = find_arr_slot(st, ref_id[src]);
            if (!slot) return finish(WASMANY_DEX_EXIT_UNHANDLED);
            num[dst] = static_cast<int64_t>(static_cast<int32_t>(slot->arr_len));
            ref_id[dst] = 0;
            pc += 1;
            executed++;
            break;
        }

        // --- branches & switches ---
        case 0x28: { // goto
            int32_t off = static_cast<int32_t>(static_cast<int8_t>(w0 >> 8));
            uint32_t target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(off));
            pc = target;
            executed++;
            if (target <= cur_pc && profile) {
                uint32_t p = profile_bump(profile, st->method_key, target);
                if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
            }
            break;
        }
        case 0x29: { // goto/16
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
            uint32_t target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(off));
            pc = target;
            executed++;
            if (target <= cur_pc && profile) {
                uint32_t p = profile_bump(profile, st->method_key, target);
                if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
            }
            break;
        }
        case 0x2a: { // goto/32
            if (pc + 2 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            int32_t off = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
            uint32_t target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(off));
            pc = target;
            executed++;
            if (target <= cur_pc && profile) {
                uint32_t p = profile_bump(profile, st->method_key, target);
                if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
            }
            break;
        }
        case 0x2b: { // packed-switch
            if (pc + 2 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t reg = (w0 >> 8) & 0xffu;
            int32_t rel = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
            int32_t val = static_cast<int32_t>(num[reg]);
            uint32_t tab_pc = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(rel));
            if (tab_pc + 3 >= code_len) return finish(WASMANY_DEX_EXIT_UNHANDLED);
            int32_t size = static_cast<int32_t>(insns[tab_pc + 1]);
            int32_t first_key = static_cast<int32_t>(static_cast<uint32_t>(insns[tab_pc + 2]) | (static_cast<uint32_t>(insns[tab_pc + 3]) << 16));
            int64_t idx64 = static_cast<int64_t>(val) - static_cast<int64_t>(first_key);
            uint32_t target = pc + 3;
            if (idx64 >= 0 && idx64 < size) {
                uint32_t off_pc = tab_pc + 4 + static_cast<uint32_t>(idx64) * 2;
                if (off_pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_UNHANDLED);
                int32_t trel = static_cast<int32_t>(static_cast<uint32_t>(insns[off_pc]) | (static_cast<uint32_t>(insns[off_pc + 1]) << 16));
                target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(trel));
            }
            pc = target;
            executed++;
            if (target <= cur_pc && profile) {
                uint32_t p = profile_bump(profile, st->method_key, target);
                if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
            }
            break;
        }
        case 0x2c: { // sparse-switch
            if (pc + 2 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t reg = (w0 >> 8) & 0xffu;
            int32_t rel = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
            int32_t val = static_cast<int32_t>(num[reg]);
            uint32_t tab_pc = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(rel));
            if (tab_pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_UNHANDLED);
            uint32_t size = insns[tab_pc + 1];
            uint32_t keys_base = tab_pc + 2;
            uint32_t targets_base = keys_base + size * 2;
            if (targets_base + size * 2 > code_len) return finish(WASMANY_DEX_EXIT_UNHANDLED);
            uint32_t target = pc + 3;
            for (uint32_t i = 0; i < size; i++) {
                int32_t k = static_cast<int32_t>(static_cast<uint32_t>(insns[keys_base + i * 2]) | (static_cast<uint32_t>(insns[keys_base + i * 2 + 1]) << 16));
                if (k == val) {
                    int32_t trel = static_cast<int32_t>(static_cast<uint32_t>(insns[targets_base + i * 2]) | (static_cast<uint32_t>(insns[targets_base + i * 2 + 1]) << 16));
                    target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(trel));
                    break;
                }
            }
            pc = target;
            executed++;
            if (target <= cur_pc && profile) {
                uint32_t p = profile_bump(profile, st->method_key, target);
                if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
            }
            break;
        }

        // --- comparisons (23x) ---
        case 0x2d: case 0x2e: { // cmpl-float, cmpg-float
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t b = insns[pc + 1] & 0xffu;
            uint32_t c = insns[pc + 1] >> 8;
            float fb = bits_to_f32(static_cast<uint32_t>(num[b]));
            float fc = bits_to_f32(static_cast<uint32_t>(num[c]));
            int32_t res;
            if (op == 0x2d) {
                res = (fb > fc) ? 1 : ((fb == fc) ? 0 : -1);
            } else {
                res = (fb < fc) ? -1 : ((fb == fc) ? 0 : 1);
            }
            num[dst] = static_cast<int64_t>(res);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }
        case 0x2f: case 0x30: { // cmpl-double, cmpg-double
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t b = insns[pc + 1] & 0xffu;
            uint32_t c = insns[pc + 1] >> 8;
            double db = bits_to_f64(static_cast<uint64_t>(num[b]));
            double dc = bits_to_f64(static_cast<uint64_t>(num[c]));
            int32_t res;
            if (op == 0x2f) {
                res = (db > dc) ? 1 : ((db == dc) ? 0 : -1);
            } else {
                res = (db < dc) ? -1 : ((db == dc) ? 0 : 1);
            }
            num[dst] = static_cast<int64_t>(res);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }
        case 0x31: { // cmp-long
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t b = insns[pc + 1] & 0xffu;
            uint32_t c = insns[pc + 1] >> 8;
            int64_t lb = num[b], lc = num[c];
            num[dst] = (lb < lc) ? -1 : ((lb > lc) ? 1 : 0);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }

        // --- conditional branches (22t) ---
        case 0x32: case 0x33: case 0x34: case 0x35: case 0x36: case 0x37: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t ra = (w0 >> 8) & 0xfu;
            uint32_t rb = (w0 >> 12) & 0xfu;
            int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
            bool take = false;
            if (op == 0x32 || op == 0x33) {
                bool eq = (ref_id[ra] != 0 || ref_id[rb] != 0)
                    ? (ref_id[ra] == ref_id[rb])
                    : (static_cast<int32_t>(num[ra]) == static_cast<int32_t>(num[rb]));
                take = (op == 0x32) ? eq : !eq;
            } else {
                int32_t ai = static_cast<int32_t>(num[ra]);
                int32_t bi = static_cast<int32_t>(num[rb]);
                switch (op) {
                case 0x34: take = ai < bi; break;
                case 0x35: take = ai >= bi; break;
                case 0x36: take = ai > bi; break;
                case 0x37: take = ai <= bi; break;
                }
            }
            executed++;
            if (take) {
                uint32_t target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(off));
                pc = target;
                if (target <= cur_pc && profile) {
                    uint32_t p = profile_bump(profile, st->method_key, target);
                    if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                    if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
                }
            } else {
                pc += 2;
            }
            break;
        }

        // --- conditional zero branches (21t) ---
        case 0x38: case 0x39: case 0x3a: case 0x3b: case 0x3c: case 0x3d: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t ra = (w0 >> 8) & 0xffu;
            int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
            bool take = false;
            switch (op) {
            case 0x38: take = (ref_id[ra] == 0 && num[ra] == 0); break;
            case 0x39: take = (ref_id[ra] != 0 || num[ra] != 0); break;
            case 0x3a: take = static_cast<int32_t>(num[ra]) < 0; break;
            case 0x3b: take = static_cast<int32_t>(num[ra]) >= 0; break;
            case 0x3c: take = static_cast<int32_t>(num[ra]) > 0; break;
            case 0x3d: take = static_cast<int32_t>(num[ra]) <= 0; break;
            }
            executed++;
            if (take) {
                uint32_t target = static_cast<uint32_t>(static_cast<int64_t>(cur_pc) + static_cast<int64_t>(off));
                pc = target;
                if (target <= cur_pc && profile) {
                    uint32_t p = profile_bump(profile, st->method_key, target);
                    if (p == 2) return finish(WASMANY_DEX_EXIT_COMPILED_PC);
                    if (p == 1) return finish(WASMANY_DEX_EXIT_HOT_PC);
                }
            } else {
                pc += 2;
            }
            break;
        }

        // --- primitive array get (23x) ---
        case 0x44: case 0x45: case 0x47: case 0x48: case 0x49: case 0x4a: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t arr_reg = insns[pc + 1] & 0xffu;
            uint32_t idx_reg = insns[pc + 1] >> 8;
            const WasmAnyDalvikArrSlot* slot = find_arr_slot(st, ref_id[arr_reg]);
            int32_t idx = static_cast<int32_t>(num[idx_reg]);
            if (!slot || idx < 0 || static_cast<uint32_t>(idx) >= slot->arr_len) {
                return finish(WASMANY_DEX_EXIT_UNHANDLED);
            }
            uint32_t uidx = static_cast<uint32_t>(idx);
            if (slot->kind == WASMANY_DEX_ARR_BYTE) {
                const uint8_t* bp = reinterpret_cast<const uint8_t*>(static_cast<uintptr_t>(slot->data_ptr));
                uint8_t b = bp[uidx];
                if (op == 0x47) { // aget-boolean
                    num[dst] = (b != 0) ? 1 : 0;
                } else if (op == 0x48) { // aget-byte
                    num[dst] = static_cast<int64_t>(static_cast<int8_t>(b));
                } else {
                    return finish(WASMANY_DEX_EXIT_UNHANDLED);
                }
            } else {
                const int64_t* ip = reinterpret_cast<const int64_t*>(static_cast<uintptr_t>(slot->data_ptr));
                int64_t val = ip[uidx];
                switch (op) {
                case 0x44: num[dst] = static_cast<int64_t>(static_cast<int32_t>(val)); break;
                case 0x45: num[dst] = val; break;
                case 0x47: num[dst] = (val != 0) ? 1 : 0; break;
                case 0x48: num[dst] = static_cast<int64_t>(static_cast<int8_t>(val)); break;
                case 0x49: num[dst] = static_cast<int64_t>(static_cast<uint16_t>(val)); break;
                case 0x4a: num[dst] = static_cast<int64_t>(static_cast<int16_t>(val)); break;
                }
            }
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }

        // --- primitive array put (23x) ---
        case 0x4b: case 0x4c: case 0x4e: case 0x4f: case 0x50: case 0x51: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t src = (w0 >> 8) & 0xffu;
            uint32_t arr_reg = insns[pc + 1] & 0xffu;
            uint32_t idx_reg = insns[pc + 1] >> 8;
            const WasmAnyDalvikArrSlot* slot = find_arr_slot(st, ref_id[arr_reg]);
            int32_t idx = static_cast<int32_t>(num[idx_reg]);
            if (!slot || idx < 0 || static_cast<uint32_t>(idx) >= slot->arr_len) {
                return finish(WASMANY_DEX_EXIT_UNHANDLED);
            }
            uint32_t uidx = static_cast<uint32_t>(idx);
            int64_t val = num[src];
            if (slot->kind == WASMANY_DEX_ARR_BYTE) {
                uint8_t* bp = reinterpret_cast<uint8_t*>(static_cast<uintptr_t>(slot->data_ptr));
                if (op == 0x4e) { // aput-boolean
                    bp[uidx] = (val != 0) ? 1 : 0;
                } else if (op == 0x4f) { // aput-byte
                    bp[uidx] = static_cast<uint8_t>(val);
                } else {
                    return finish(WASMANY_DEX_EXIT_UNHANDLED);
                }
            } else {
                int64_t* ip = reinterpret_cast<int64_t*>(static_cast<uintptr_t>(slot->data_ptr));
                switch (op) {
                case 0x4b: ip[uidx] = static_cast<int64_t>(static_cast<int32_t>(val)); break;
                case 0x4c: ip[uidx] = val; break;
                case 0x4e: ip[uidx] = (val != 0) ? 1 : 0; break;
                case 0x4f: ip[uidx] = static_cast<int64_t>(static_cast<int8_t>(val)); break;
                case 0x50: ip[uidx] = static_cast<int64_t>(static_cast<uint16_t>(val)); break;
                case 0x51: ip[uidx] = static_cast<int64_t>(static_cast<int16_t>(val)); break;
                }
            }
            pc += 2;
            executed++;
            break;
        }

        // --- unary ops (12x) ---
        case 0x7b: case 0x7c: case 0x7d: case 0x7e: case 0x7f: case 0x80:
        case 0x81: case 0x82: case 0x83: case 0x84: case 0x85: case 0x86:
        case 0x87: case 0x88: case 0x89: case 0x8a: case 0x8b: case 0x8c:
        case 0x8d: case 0x8e: case 0x8f: {
            uint32_t dst = (w0 >> 8) & 0xfu;
            uint32_t src = (w0 >> 12) & 0xfu;
            int64_t sv = num[src];
            int64_t res = 0;
            switch (op) {
            case 0x7b: res = static_cast<int64_t>(static_cast<int32_t>(0u - static_cast<uint32_t>(sv))); break;
            case 0x7c: res = static_cast<int64_t>(~static_cast<int32_t>(sv)); break;
            case 0x7d: res = static_cast<int64_t>(0ULL - static_cast<uint64_t>(sv)); break;
            case 0x7e: res = ~sv; break;
            case 0x7f: res = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(-bits_to_f32(static_cast<uint32_t>(sv))))); break;
            case 0x80: res = static_cast<int64_t>(f64_to_bits(-bits_to_f64(static_cast<uint64_t>(sv)))); break;
            case 0x81: res = static_cast<int64_t>(static_cast<int32_t>(sv)); break;
            case 0x82: res = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(static_cast<float>(static_cast<int32_t>(sv))))); break;
            case 0x83: res = static_cast<int64_t>(f64_to_bits(static_cast<double>(static_cast<int32_t>(sv)))); break;
            case 0x84: res = static_cast<int64_t>(static_cast<int32_t>(sv)); break;
            case 0x85: res = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(static_cast<float>(sv)))); break;
            case 0x86: res = static_cast<int64_t>(f64_to_bits(static_cast<double>(sv))); break;
            case 0x87: res = static_cast<int64_t>(float_to_i32(static_cast<double>(bits_to_f32(static_cast<uint32_t>(sv))))); break;
            case 0x88: res = float_to_i64(static_cast<double>(bits_to_f32(static_cast<uint32_t>(sv)))); break;
            case 0x89: res = static_cast<int64_t>(f64_to_bits(static_cast<double>(bits_to_f32(static_cast<uint32_t>(sv))))); break;
            case 0x8a: res = static_cast<int64_t>(float_to_i32(bits_to_f64(static_cast<uint64_t>(sv)))); break;
            case 0x8b: res = float_to_i64(bits_to_f64(static_cast<uint64_t>(sv))); break;
            case 0x8c: res = static_cast<int64_t>(static_cast<int32_t>(f32_to_bits(static_cast<float>(bits_to_f64(static_cast<uint64_t>(sv)))))); break;
            case 0x8d: res = static_cast<int64_t>(static_cast<int8_t>(static_cast<int32_t>(sv))); break;
            case 0x8e: res = static_cast<int64_t>(static_cast<uint16_t>(static_cast<int32_t>(sv))); break;
            case 0x8f: res = static_cast<int64_t>(static_cast<int16_t>(static_cast<int32_t>(sv))); break;
            }
            num[dst] = res;
            ref_id[dst] = 0;
            pc += 1;
            executed++;
            break;
        }

        // --- binary ops 3-reg (23x) ---
        case 0x90: case 0x91: case 0x92: case 0x93: case 0x94: case 0x95: case 0x96: case 0x97:
        case 0x98: case 0x99: case 0x9a: case 0x9b: case 0x9c: case 0x9d: case 0x9e: case 0x9f:
        case 0xa0: case 0xa1: case 0xa2: case 0xa3: case 0xa4: case 0xa5: case 0xa6: case 0xa7:
        case 0xa8: case 0xa9: case 0xaa: case 0xab: case 0xac: case 0xad: case 0xae: case 0xaf: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t ra = insns[pc + 1] & 0xffu;
            uint32_t rb = insns[pc + 1] >> 8;
            int64_t res = 0;
            if (!exec_bin_op(static_cast<uint8_t>(op - 0x90u), num[ra], num[rb], &res)) {
                return finish(WASMANY_DEX_EXIT_UNHANDLED);
            }
            num[dst] = res;
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }

        // --- binary ops 2addr (12x) ---
        case 0xb0: case 0xb1: case 0xb2: case 0xb3: case 0xb4: case 0xb5: case 0xb6: case 0xb7:
        case 0xb8: case 0xb9: case 0xba: case 0xbb: case 0xbc: case 0xbd: case 0xbe: case 0xbf:
        case 0xc0: case 0xc1: case 0xc2: case 0xc3: case 0xc4: case 0xc5: case 0xc6: case 0xc7:
        case 0xc8: case 0xc9: case 0xca: case 0xcb: case 0xcc: case 0xcd: case 0xce: case 0xcf: {
            uint32_t dst = (w0 >> 8) & 0xfu;
            uint32_t src = (w0 >> 12) & 0xfu;
            int64_t res = 0;
            if (!exec_bin_op(static_cast<uint8_t>(op - 0xb0u), num[dst], num[src], &res)) {
                return finish(WASMANY_DEX_EXIT_UNHANDLED);
            }
            num[dst] = res;
            ref_id[dst] = 0;
            pc += 1;
            executed++;
            break;
        }

        // --- binary ops lit16 (22s) ---
        case 0xd0: case 0xd1: case 0xd2: case 0xd3: case 0xd4: case 0xd5: case 0xd6: case 0xd7: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xfu;
            uint32_t src = (w0 >> 12) & 0xfu;
            int32_t lit = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
            int32_t res = 0;
            if (!exec_lit_op(static_cast<uint8_t>(op - 0xd0u), static_cast<int32_t>(num[src]), lit, &res)) {
                return finish(WASMANY_DEX_EXIT_UNHANDLED);
            }
            num[dst] = static_cast<int64_t>(res);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }

        // --- binary ops lit8 (22b) ---
        case 0xd8: case 0xd9: case 0xda: case 0xdb: case 0xdc: case 0xdd: case 0xde: case 0xdf:
        case 0xe0: case 0xe1: case 0xe2: {
            if (pc + 1 >= code_len) return finish(WASMANY_DEX_EXIT_FAULT);
            uint32_t dst = (w0 >> 8) & 0xffu;
            uint32_t src = insns[pc + 1] & 0xffu;
            int32_t lit = static_cast<int32_t>(static_cast<int8_t>(insns[pc + 1] >> 8));
            int32_t res = 0;
            if (!exec_lit_op(static_cast<uint8_t>(op - 0xd8u), static_cast<int32_t>(num[src]), lit, &res)) {
                return finish(WASMANY_DEX_EXIT_UNHANDLED);
            }
            num[dst] = static_cast<int64_t>(res);
            ref_id[dst] = 0;
            pc += 2;
            executed++;
            break;
        }

        default:
            return finish(WASMANY_DEX_EXIT_UNHANDLED);
        }
    }

    return finish(WASMANY_DEX_EXIT_STEP_BUDGET);
}

} // extern "C"
