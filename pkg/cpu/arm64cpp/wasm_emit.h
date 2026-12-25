#pragma once
// Zero-dependency freestanding WebAssembly 1.0 MVP binary encoder.
// Writes directly into a caller-provided fixed byte buffer with strict bounds checking
// and ZERO heap allocations or static .data/.bss segments.

#include <stdint.h>

namespace wasm {

// Value types
static constexpr uint8_t VAL_I32 = 0x7f;
static constexpr uint8_t VAL_I64 = 0x7e;
static constexpr uint8_t VAL_F32 = 0x7d;
static constexpr uint8_t VAL_F64 = 0x7c;
static constexpr uint8_t VAL_V128 = 0x7b;
static constexpr uint8_t BLK_VOID = 0x40;

// Section IDs
static constexpr uint8_t SEC_TYPE   = 1;
static constexpr uint8_t SEC_IMPORT = 2;
static constexpr uint8_t SEC_FUNC   = 3;
static constexpr uint8_t SEC_EXPORT = 7;
static constexpr uint8_t SEC_CODE   = 10;

// Control opcodes
static constexpr uint8_t OP_UNREACHABLE = 0x00;
static constexpr uint8_t OP_NOP         = 0x01;
static constexpr uint8_t OP_BLOCK       = 0x02;
static constexpr uint8_t OP_LOOP        = 0x03;
static constexpr uint8_t OP_IF          = 0x04;
static constexpr uint8_t OP_ELSE        = 0x05;
static constexpr uint8_t OP_END         = 0x0b;
static constexpr uint8_t OP_BR          = 0x0c;
static constexpr uint8_t OP_BR_IF       = 0x0d;
static constexpr uint8_t OP_BR_TABLE    = 0x0e;
static constexpr uint8_t OP_RETURN      = 0x0f;
static constexpr uint8_t OP_CALL        = 0x10;

// Parametric / variable opcodes
static constexpr uint8_t OP_DROP       = 0x1a;
static constexpr uint8_t OP_SELECT     = 0x1b;
static constexpr uint8_t OP_SELECT_T   = 0x1c;
static constexpr uint8_t OP_LOCAL_GET  = 0x20;
static constexpr uint8_t OP_LOCAL_SET  = 0x21;
static constexpr uint8_t OP_LOCAL_TEE  = 0x22;

// Memory opcodes
static constexpr uint8_t OP_I32_LOAD     = 0x28;
static constexpr uint8_t OP_I64_LOAD     = 0x29;
static constexpr uint8_t OP_F32_LOAD     = 0x2a;
static constexpr uint8_t OP_F64_LOAD     = 0x2b;
static constexpr uint8_t OP_I32_LOAD8_S  = 0x2c;
static constexpr uint8_t OP_I32_LOAD8_U  = 0x2d;
static constexpr uint8_t OP_I32_LOAD16_S = 0x2e;
static constexpr uint8_t OP_I32_LOAD16_U = 0x2f;
static constexpr uint8_t OP_I64_LOAD8_S  = 0x30;
static constexpr uint8_t OP_I64_LOAD8_U  = 0x31;
static constexpr uint8_t OP_I64_LOAD16_S = 0x32;
static constexpr uint8_t OP_I64_LOAD16_U = 0x33;
static constexpr uint8_t OP_I64_LOAD32_S = 0x34;
static constexpr uint8_t OP_I64_LOAD32_U = 0x35;
static constexpr uint8_t OP_I32_STORE    = 0x36;
static constexpr uint8_t OP_I64_STORE    = 0x37;
static constexpr uint8_t OP_F32_STORE    = 0x38;
static constexpr uint8_t OP_F64_STORE    = 0x39;
static constexpr uint8_t OP_I32_STORE8   = 0x3a;
static constexpr uint8_t OP_I32_STORE16  = 0x3b;
static constexpr uint8_t OP_I64_STORE8   = 0x3c;
static constexpr uint8_t OP_I64_STORE16  = 0x3d;
static constexpr uint8_t OP_I64_STORE32  = 0x3e;

// Constants
static constexpr uint8_t OP_I32_CONST = 0x41;
static constexpr uint8_t OP_I64_CONST = 0x42;
static constexpr uint8_t OP_F32_CONST = 0x43;
static constexpr uint8_t OP_F64_CONST = 0x44;

// i32 comparisons
static constexpr uint8_t OP_I32_EQZ  = 0x45;
static constexpr uint8_t OP_I32_EQ   = 0x46;
static constexpr uint8_t OP_I32_NE   = 0x47;
static constexpr uint8_t OP_I32_LT_S = 0x48;
static constexpr uint8_t OP_I32_LT_U = 0x49;
static constexpr uint8_t OP_I32_GT_S = 0x4a;
static constexpr uint8_t OP_I32_GT_U = 0x4b;
static constexpr uint8_t OP_I32_LE_S = 0x4c;
static constexpr uint8_t OP_I32_LE_U = 0x4d;
static constexpr uint8_t OP_I32_GE_S = 0x4e;
static constexpr uint8_t OP_I32_GE_U = 0x4f;

// i64 comparisons
static constexpr uint8_t OP_I64_EQZ  = 0x50;
static constexpr uint8_t OP_I64_EQ   = 0x51;
static constexpr uint8_t OP_I64_NE   = 0x52;
static constexpr uint8_t OP_I64_LT_S = 0x53;
static constexpr uint8_t OP_I64_LT_U = 0x54;
static constexpr uint8_t OP_I64_GT_S = 0x55;
static constexpr uint8_t OP_I64_GT_U = 0x56;
static constexpr uint8_t OP_I64_LE_S = 0x57;
static constexpr uint8_t OP_I64_LE_U = 0x58;
static constexpr uint8_t OP_I64_GE_S = 0x59;
static constexpr uint8_t OP_I64_GE_U = 0x5a;

// f32 / f64 comparisons
static constexpr uint8_t OP_F32_EQ = 0x5b;
static constexpr uint8_t OP_F32_LT = 0x5d;
static constexpr uint8_t OP_F32_GT = 0x5e;
static constexpr uint8_t OP_F64_EQ = 0x61;
static constexpr uint8_t OP_F64_LT = 0x63;
static constexpr uint8_t OP_F64_GT = 0x64;

// i32 arithmetic
static constexpr uint8_t OP_I32_CLZ   = 0x67;
static constexpr uint8_t OP_I32_ADD   = 0x6a;
static constexpr uint8_t OP_I32_SUB   = 0x6b;
static constexpr uint8_t OP_I32_MUL   = 0x6c;
static constexpr uint8_t OP_I32_DIV_S = 0x6d;
static constexpr uint8_t OP_I32_DIV_U = 0x6e;
static constexpr uint8_t OP_I32_AND   = 0x71;
static constexpr uint8_t OP_I32_OR    = 0x72;
static constexpr uint8_t OP_I32_XOR   = 0x73;
static constexpr uint8_t OP_I32_SHL   = 0x74;
static constexpr uint8_t OP_I32_SHR_S = 0x75;
static constexpr uint8_t OP_I32_SHR_U = 0x76;
static constexpr uint8_t OP_I32_ROTR  = 0x78;

// i64 arithmetic
static constexpr uint8_t OP_I64_CLZ   = 0x79;
static constexpr uint8_t OP_I64_ADD   = 0x7c;
static constexpr uint8_t OP_I64_SUB   = 0x7d;
static constexpr uint8_t OP_I64_MUL   = 0x7e;
static constexpr uint8_t OP_I64_DIV_S = 0x7f;
static constexpr uint8_t OP_I64_DIV_U = 0x80;
static constexpr uint8_t OP_I64_AND   = 0x83;
static constexpr uint8_t OP_I64_OR    = 0x84;
static constexpr uint8_t OP_I64_XOR   = 0x85;
static constexpr uint8_t OP_I64_SHL   = 0x86;
static constexpr uint8_t OP_I64_SHR_S = 0x87;
static constexpr uint8_t OP_I64_SHR_U = 0x88;
static constexpr uint8_t OP_I64_ROTR  = 0x8a;

// f32 / f64 arithmetic
static constexpr uint8_t OP_F32_ABS   = 0x8b;
static constexpr uint8_t OP_F32_NEG   = 0x8c;
static constexpr uint8_t OP_F32_SQRT  = 0x91;
static constexpr uint8_t OP_F32_ADD   = 0x92;
static constexpr uint8_t OP_F32_SUB   = 0x93;
static constexpr uint8_t OP_F32_MUL   = 0x94;
static constexpr uint8_t OP_F32_DIV   = 0x95;
static constexpr uint8_t OP_F32_MIN   = 0x96;
static constexpr uint8_t OP_F32_MAX   = 0x97;
static constexpr uint8_t OP_F64_ABS   = 0x99;
static constexpr uint8_t OP_F64_NE     = 0x62;
static constexpr uint8_t OP_F64_NEG   = 0x9a;
static constexpr uint8_t OP_F64_SQRT  = 0x9f;
static constexpr uint8_t OP_F64_ADD   = 0xa0;
static constexpr uint8_t OP_F64_SUB   = 0xa1;
static constexpr uint8_t OP_F64_MUL   = 0xa2;
static constexpr uint8_t OP_F64_DIV   = 0xa3;
static constexpr uint8_t OP_F64_MIN   = 0xa4;
static constexpr uint8_t OP_F64_MAX   = 0xa5;

// Saturating float-to-int conversions (0xfc prefix)
static constexpr uint8_t OP_FC_PREFIX             = 0xfc;
static constexpr uint8_t FC_I32_TRUNC_SAT_F32_S   = 0x00;
static constexpr uint8_t FC_I32_TRUNC_SAT_F32_U   = 0x01;
static constexpr uint8_t FC_I32_TRUNC_SAT_F64_S   = 0x02;
static constexpr uint8_t FC_I32_TRUNC_SAT_F64_U   = 0x03;
static constexpr uint8_t FC_I64_TRUNC_SAT_F32_S   = 0x04;
static constexpr uint8_t FC_I64_TRUNC_SAT_F32_U   = 0x05;
static constexpr uint8_t FC_I64_TRUNC_SAT_F64_S   = 0x06;
static constexpr uint8_t FC_I64_TRUNC_SAT_F64_U   = 0x07;

// Conversions & reinterpretations
static constexpr uint8_t OP_I32_WRAP_I64         = 0xa7;
static constexpr uint8_t OP_I64_EXTEND_I32_S     = 0xac;
static constexpr uint8_t OP_I64_EXTEND_I32_U     = 0xad;
static constexpr uint8_t OP_F32_CONVERT_I32_S    = 0xb2;
static constexpr uint8_t OP_F32_CONVERT_I32_U    = 0xb3;
static constexpr uint8_t OP_F32_CONVERT_I64_S    = 0xb4;
static constexpr uint8_t OP_F32_CONVERT_I64_U    = 0xb5;
static constexpr uint8_t OP_F32_DEMOTE_F64       = 0xb6;
static constexpr uint8_t OP_F64_CONVERT_I32_S    = 0xb7;
static constexpr uint8_t OP_F64_CONVERT_I32_U    = 0xb8;
static constexpr uint8_t OP_F64_CONVERT_I64_S    = 0xb9;
static constexpr uint8_t OP_F64_CONVERT_I64_U    = 0xba;
static constexpr uint8_t OP_F64_PROMOTE_F32      = 0xbb;
static constexpr uint8_t OP_I32_REINTERPRET_F32  = 0xbc;
static constexpr uint8_t OP_I64_REINTERPRET_F64  = 0xbd;
static constexpr uint8_t OP_F32_REINTERPRET_I32  = 0xbe;
static constexpr uint8_t OP_F64_REINTERPRET_I64  = 0xbf;

// SIMD opcodes (0xfd prefix). Regular lanewise families are computed from these by element size.
static constexpr uint8_t  OP_SIMD_PREFIX  = 0xfd;
static constexpr uint32_t V_LOAD          = 0x00;
static constexpr uint32_t V_STORE         = 0x0b;
static constexpr uint32_t V_CONST         = 0x0c;
static constexpr uint32_t V_SHUFFLE       = 0x0d;
static constexpr uint32_t V_SWIZZLE       = 0x0e;
static constexpr uint32_t V_I64X2_EXTRACT = 0x1d;
static constexpr uint32_t V_I64X2_REPLACE = 0x1e;
static constexpr uint32_t V_F32X4_EXTRACT = 0x1f;
static constexpr uint32_t V_F32X4_REPLACE = 0x20;
static constexpr uint32_t V_F64X2_EXTRACT = 0x21;
static constexpr uint32_t V_F64X2_REPLACE = 0x22;
static constexpr uint32_t V_NOT           = 0x4d;
static constexpr uint32_t V_AND           = 0x4e;
static constexpr uint32_t V_ANDNOT        = 0x4f;
static constexpr uint32_t V_OR            = 0x50;
static constexpr uint32_t V_XOR           = 0x51;
static constexpr uint32_t V_BITSELECT     = 0x52;
static constexpr uint32_t V_LOAD32_ZERO   = 0x5c;
static constexpr uint32_t V_LOAD64_ZERO   = 0x5d;

struct Buf {
    uint8_t* data;
    uint32_t len;
    uint32_t cap;
    bool overflow;

    inline void init(uint8_t* d, uint32_t c) {
        data = d;
        len = 0;
        cap = c;
        overflow = false;
    }

    inline void u8(uint8_t b) {
        if (len < cap) data[len++] = b;
        else overflow = true;
    }

    inline void bytes(const uint8_t* p, uint32_t n) {
        if (n <= cap - len) {
            for (uint32_t i = 0; i < n; i++) data[len++] = p[i];
        } else {
            overflow = true;
        }
    }

    inline void u32(uint32_t v) {
        do {
            uint8_t b = static_cast<uint8_t>(v & 0x7fu);
            v >>= 7;
            if (v != 0) b |= 0x80u;
            u8(b);
        } while (v != 0);
    }

    inline void s32(int32_t v) {
        bool more = true;
        while (more) {
            uint8_t b = static_cast<uint8_t>(v & 0x7f);
            v >>= 7;
            if ((v == 0 && (b & 0x40) == 0) || (v == -1 && (b & 0x40) != 0)) {
                more = false;
            } else {
                b |= 0x80u;
            }
            u8(b);
        }
    }

    inline void s64(int64_t v) {
        bool more = true;
        while (more) {
            uint8_t b = static_cast<uint8_t>(v & 0x7f);
            v >>= 7;
            if ((v == 0 && (b & 0x40) == 0) || (v == -1 && (b & 0x40) != 0)) {
                more = false;
            } else {
                b |= 0x80u;
            }
            u8(b);
        }
    }

    inline void i32_const(int32_t v) { u8(OP_I32_CONST); s32(v); }
    inline void i64_const(int64_t v) { u8(OP_I64_CONST); s64(v); }
    inline void local_get(uint32_t idx) { u8(OP_LOCAL_GET); u32(idx); }
    inline void local_set(uint32_t idx) { u8(OP_LOCAL_SET); u32(idx); }
    inline void local_tee(uint32_t idx) { u8(OP_LOCAL_TEE); u32(idx); }
    inline void call(uint32_t idx) { u8(OP_CALL); u32(idx); }
    inline void br(uint32_t depth) { u8(OP_BR); u32(depth); }
    inline void br_if(uint32_t depth) { u8(OP_BR_IF); u32(depth); }

    inline void mem_op(uint8_t op, uint32_t align_log2, uint32_t offset) {
        u8(op);
        u32(align_log2);
        u32(offset);
    }

    inline void simd(uint32_t op) { u8(OP_SIMD_PREFIX); u32(op); }
    inline void simd_lane(uint32_t op, uint32_t lane) { simd(op); u8(static_cast<uint8_t>(lane)); }
    inline void simd_mem(uint32_t op, uint32_t align_log2, uint32_t offset) { simd(op); u32(align_log2); u32(offset); }
    inline void simd_tee(uint32_t idx) { local_tee(idx); }
    inline void v128_const(uint64_t lo, uint64_t hi) {
        simd(V_CONST);
        for (int i = 0; i < 8; i++) u8(static_cast<uint8_t>(lo >> (8 * i)));
        for (int i = 0; i < 8; i++) u8(static_cast<uint8_t>(hi >> (8 * i)));
    }

    inline void str_lit(const char* s) {
        uint32_t n = 0;
        while (s[n] != 0) n++;
        u32(n);
        for (uint32_t i = 0; i < n; i++) u8(static_cast<uint8_t>(s[i]));
    }

    // Reserve a 5-byte fixed-width LEB128 size slot, patched via patch_size().
    inline uint32_t begin_sized() {
        uint32_t pos = len;
        for (int i = 0; i < 5; i++) u8(0);
        return pos;
    }

    inline void patch_size(uint32_t pos) {
        if (overflow || pos + 5 > len) return;
        uint32_t sz = len - (pos + 5);
        data[pos + 0] = static_cast<uint8_t>((sz & 0x7fu) | 0x80u);
        data[pos + 1] = static_cast<uint8_t>(((sz >> 7) & 0x7fu) | 0x80u);
        data[pos + 2] = static_cast<uint8_t>(((sz >> 14) & 0x7fu) | 0x80u);
        data[pos + 3] = static_cast<uint8_t>(((sz >> 21) & 0x7fu) | 0x80u);
        data[pos + 4] = static_cast<uint8_t>((sz >> 28) & 0x0fu);
    }
};

} // namespace wasm
