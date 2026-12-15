// Pure C++ freestanding Tier-2 Dalvik -> WebAssembly 1.0 MVP Dynamic Binary Translator.
// Compiles cleanly with `clang++ --target=wasm32 -Os -nostdlib` (zero DATA sections)
// AND natively via cgo for lockstep verification & benchmarks.
//
// Translates hot Dalvik loops & arithmetic/array CFGs into standalone WebAssembly 1.0
// modules that import Go's WebAssembly.Memory with zero copies, letting V8 TurboFan /
// WebKit OMG JIT compile Dalvik bytecode straight to native machine code.

#include "dalvik_abi.h"
#include "../arm64cpp/wasm_emit.h"

namespace {

using namespace wasm;

static constexpr uint8_t OP_I32_REM_S = 0x6f;
static constexpr uint8_t OP_I64_REM_S = 0x81;

static constexpr uint32_t MAX_BLOCKS      = 48;
static constexpr uint32_t MAX_ACTIVE_REGS = 64;
static constexpr uint32_t MAX_QUEUE       = 128;

// Offsets inside WasmAnyDalvikState (verified by static_assert in dalvik_abi.h)
static constexpr uint32_t OFF_NUM         = 0x0000;
static constexpr uint32_t OFF_REF_ID      = 0x0800;
static constexpr uint32_t OFF_PC          = 0x1010;
static constexpr uint32_t OFF_EXIT_REASON = 0x1014;
static constexpr uint32_t OFF_RET_REG     = 0x1018;
static constexpr uint32_t OFF_ARR_COUNT   = 0x101C;
static constexpr uint32_t OFF_STEPS       = 0x1020;
static constexpr uint32_t OFF_ARRS        = 0x1030;

// Fixed Wasm local indices in emitted run(st: i32, max_steps: i64) -> i32
static constexpr uint32_t L_ST       = 0;
static constexpr uint32_t L_MAX      = 1;
static constexpr uint32_t L_BLK      = 2;
static constexpr uint32_t L_STEPS    = 3;
static constexpr uint32_t L_TMP32_A  = 4;
static constexpr uint32_t L_TMP32_B  = 5;
static constexpr uint32_t L_TMP32_C  = 6;
static constexpr uint32_t L_TMP64_A  = 7;
static constexpr uint32_t L_TMP64_B  = 8;
static constexpr uint32_t L_TMPF32_A = 9;
static constexpr uint32_t L_TMPF32_B = 10;
static constexpr uint32_t L_TMPF64_A = 11;
static constexpr uint32_t L_TMPF64_B = 12;
static constexpr uint32_t L_ARR0_ID   = 13;
static constexpr uint32_t L_ARR0_PTR  = 14;
static constexpr uint32_t L_ARR0_LEN  = 15;
static constexpr uint32_t L_ARR0_KIND = 16;
static constexpr uint32_t L_ARR1_ID   = 17;
static constexpr uint32_t L_ARR1_PTR  = 18;
static constexpr uint32_t L_ARR1_LEN  = 19;
static constexpr uint32_t L_ARR1_KIND = 20;
static constexpr uint32_t L_ASLOT     = 21;
static constexpr uint32_t L_FIRST_REG = 22;

struct BlockInfo {
    uint32_t start_pc;
    uint32_t end_pc;      // exclusive
    uint32_t insn_count;  // number of Dalvik instructions in [start_pc, end_pc)
};

// Returns instruction width in 16-bit code units for supported Tier-2 opcodes, or 0 if unsupported.
static uint32_t insn_width_if_supported(const uint16_t* insns, uint32_t code_len, uint32_t pc, uint32_t num_regs) {
    if (pc >= code_len) return 0;
    uint16_t w0 = insns[pc];
    uint8_t op = static_cast<uint8_t>(w0 & 0xffu);
    switch (op) {
    case 0x00: return 1; // nop
    case 0x01: case 0x04: case 0x07: return 1; // move* 12x
    case 0x02: case 0x05: case 0x08: // move*/from16
        if (pc + 1 >= code_len) return 0;
        if (((w0 >> 8) & 0xffu) >= num_regs || insns[pc + 1] >= num_regs) return 0;
        return 2;
    case 0x03: case 0x06: case 0x09: // move*/16
        if (pc + 2 >= code_len) return 0;
        if (insns[pc + 1] >= num_regs || insns[pc + 2] >= num_regs) return 0;
        return 3;
    case 0x0e: case 0x0f: case 0x10: case 0x11: return 1; // return*
    case 0x12: return 1; // const/4
    case 0x13: case 0x15: case 0x16: case 0x19: return (pc + 1 < code_len) ? 2 : 0;
    case 0x14: case 0x17: return (pc + 2 < code_len) ? 3 : 0;
    case 0x18: return (pc + 4 < code_len) ? 5 : 0;
    case 0x21: return 1; // array-length
    case 0x28: return 1; // goto
    case 0x29: return (pc + 1 < code_len) ? 2 : 0; // goto/16
    case 0x2a: return (pc + 2 < code_len) ? 3 : 0; // goto/32
    case 0x2d: case 0x2e: case 0x2f: case 0x30: case 0x31: // cmp*
    case 0x32: case 0x33: case 0x34: case 0x35: case 0x36: case 0x37: // if-*
    case 0x38: case 0x39: case 0x3a: case 0x3b: case 0x3c: case 0x3d: // if-*z
    case 0x44: case 0x45: case 0x47: case 0x48: case 0x49: case 0x4a: // aget* prim
    case 0x4b: case 0x4c: case 0x4e: case 0x4f: case 0x50: case 0x51: // aput* prim
        return (pc + 1 < code_len) ? 2 : 0;
    case 0x7b: case 0x7c: case 0x7d: case 0x7e: case 0x7f: case 0x80:
    case 0x81: case 0x82: case 0x83: case 0x84: case 0x85: case 0x86:
    case 0x87: case 0x88: case 0x89: case 0x8a: case 0x8b: case 0x8c:
    case 0x8d: case 0x8e: case 0x8f:
        return 1; // unary
    case 0x90: case 0x91: case 0x92: case 0x93: case 0x94: case 0x95: case 0x96: case 0x97:
    case 0x98: case 0x99: case 0x9a: case 0x9b: case 0x9c: case 0x9d: case 0x9e: case 0x9f:
    case 0xa0: case 0xa1: case 0xa2: case 0xa3: case 0xa4: case 0xa5: case 0xa6: case 0xa7:
    case 0xa8: case 0xa9: /* skip 0xaa rem-float */
    case 0xab: case 0xac: case 0xad: case 0xae: /* skip 0xaf rem-double */
        return (pc + 1 < code_len) ? 2 : 0;
    case 0xb0: case 0xb1: case 0xb2: case 0xb3: case 0xb4: case 0xb5: case 0xb6: case 0xb7:
    case 0xb8: case 0xb9: case 0xba: case 0xbb: case 0xbc: case 0xbd: case 0xbe: case 0xbf:
    case 0xc0: case 0xc1: case 0xc2: case 0xc3: case 0xc4: case 0xc5: case 0xc6: case 0xc7:
    case 0xc8: case 0xc9: /* skip 0xca rem-float/2addr */
    case 0xcb: case 0xcc: case 0xcd: case 0xce: /* skip 0xcf rem-double/2addr */
        return 1;
    case 0xd0: case 0xd1: case 0xd2: case 0xd3: case 0xd4: case 0xd5: case 0xd6: case 0xd7:
    case 0xd8: case 0xd9: case 0xda: case 0xdb: case 0xdc: case 0xdd: case 0xde: case 0xdf:
    case 0xe0: case 0xe1: case 0xe2:
        return (pc + 1 < code_len) ? 2 : 0;
    default:
        return 0;
    }
}

static inline bool is_block_terminator(uint8_t op) {
    return (op >= 0x0e && op <= 0x11) || (op >= 0x28 && op <= 0x2a) || (op >= 0x32 && op <= 0x3d);
}

struct Compiler {
    const uint16_t* insns;
    uint32_t code_len;
    uint32_t num_regs;
    uint32_t start_pc;

    BlockInfo blocks[MAX_BLOCKS];
    uint32_t num_blocks;

    // Active Dalvik register mapping
    uint16_t reg_to_slot[WASMANY_DEX_MAX_REGS]; // 0xffff = unused
    uint16_t slot_to_reg[MAX_ACTIVE_REGS];
    uint8_t  slot_written[MAX_ACTIVE_REGS];
    uint8_t  slot_uses_ref[MAX_ACTIVE_REGS];
    uint32_t num_active;
    bool     uses_arrays;
    bool     reg_overflow;

    // Wasm local index for active slot k
    uint32_t loc_num[MAX_ACTIVE_REGS];
    uint32_t loc_ref[MAX_ACTIVE_REGS];

    int find_block(uint32_t pc) const {
        for (uint32_t i = 0; i < num_blocks; i++) {
            if (blocks[i].start_pc == pc) return static_cast<int>(i);
        }
        return -1;
    }

    int add_or_get_reg(uint32_t r, bool write, bool ref_op) {
        if (r >= num_regs || r >= WASMANY_DEX_MAX_REGS) {
            reg_overflow = true;
            return -1;
        }
        uint16_t s = reg_to_slot[r];
        if (s == 0xffffu) {
            if (num_active >= MAX_ACTIVE_REGS) {
                reg_overflow = true;
                return -1;
            }
            s = static_cast<uint16_t>(num_active++);
            reg_to_slot[r] = s;
            slot_to_reg[s] = static_cast<uint16_t>(r);
            slot_written[s] = 0;
            slot_uses_ref[s] = 0;
        }
        if (write) {
            slot_written[s] = 1;
            // Any register written anywhere in the CFG is flushed on every exit
            // (including early bailouts before the write executes). Always track
            // its live ref_id from entry so early bailouts / untaken branches never
            // clobber a live object reference with 0 (null).
            slot_uses_ref[s] = 1;
        }
        if (ref_op) slot_uses_ref[s] = 1;
        return static_cast<int>(s);
    }

    bool discover_cfg(uint32_t max_insns) {
        uint32_t queue[MAX_QUEUE];
        uint32_t qh = 0, qt = 0;
        uint32_t leaders[MAX_BLOCKS];
        uint32_t num_leaders = 0;

        auto add_leader = [&](uint32_t pc) -> bool {
            if (pc >= code_len) return false;
            if (insn_width_if_supported(insns, code_len, pc, num_regs) == 0) return false;
            for (uint32_t i = 0; i < num_leaders; i++) {
                if (leaders[i] == pc) return true;
            }
            if (num_leaders >= MAX_BLOCKS || qt >= MAX_QUEUE) return false;
            leaders[num_leaders++] = pc;
            queue[qt++] = pc;
            return true;
        };

        if (!add_leader(start_pc)) return false;

        // First pass: discover all reachable basic block leader PCs
        uint32_t total_scanned = 0;
        while (qh < qt && total_scanned < max_insns) {
            uint32_t pc = queue[qh++];
            while (pc < code_len && total_scanned < max_insns) {
                uint32_t w = insn_width_if_supported(insns, code_len, pc, num_regs);
                if (w == 0) break;
                uint16_t w0 = insns[pc];
                uint8_t op = static_cast<uint8_t>(w0 & 0xffu);
                total_scanned++;
                uint32_t next_pc = pc + w;

                if (op >= 0x0e && op <= 0x11) {
                    break; // return*
                } else if (op == 0x28) {
                    int32_t off = static_cast<int32_t>(static_cast<int8_t>(w0 >> 8));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    add_leader(tgt);
                    break;
                } else if (op == 0x29) {
                    int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    add_leader(tgt);
                    break;
                } else if (op == 0x2a) {
                    int32_t off = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    add_leader(tgt);
                    break;
                } else if (op >= 0x32 && op <= 0x3d) {
                    int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    add_leader(tgt);
                    add_leader(next_pc);
                    break;
                }
                pc = next_pc;
            }
        }

        // Keep leaders[0] == start_pc, sort remaining leaders ascending for clean block boundaries
        for (uint32_t i = 1; i < num_leaders; i++) {
            for (uint32_t j = i + 1; j < num_leaders; j++) {
                if (leaders[j] < leaders[i]) {
                    uint32_t tmp = leaders[i];
                    leaders[i] = leaders[j];
                    leaders[j] = tmp;
                }
            }
        }

        auto is_leader = [&](uint32_t pc) -> bool {
            for (uint32_t i = 0; i < num_leaders; i++) {
                if (leaders[i] == pc) return true;
            }
            return false;
        };

        // Build non-overlapping basic blocks
        num_blocks = 0;
        uint32_t total_insns = 0;
        for (uint32_t i = 0; i < num_leaders; i++) {
            uint32_t pc = leaders[i];
            uint32_t cnt = 0;
            while (pc < code_len && total_insns < max_insns) {
                if (cnt > 0 && is_leader(pc)) break;
                uint32_t w = insn_width_if_supported(insns, code_len, pc, num_regs);
                if (w == 0) break;
                uint8_t op = static_cast<uint8_t>(insns[pc] & 0xffu);
                pc += w;
                cnt++;
                total_insns++;
                if (is_block_terminator(op)) break;
            }
            if (cnt == 0) {
                if (i == 0) return false;
                continue;
            }
            blocks[num_blocks].start_pc = leaders[i];
            blocks[num_blocks].end_pc = pc;
            blocks[num_blocks].insn_count = cnt;
            num_blocks++;
        }

        if (num_blocks == 0 || total_insns < 2) {
            // Allow 1-insn block only if it's a self-loop or return
            if (num_blocks == 0 || total_insns == 0) return false;
            uint8_t op0 = static_cast<uint8_t>(insns[blocks[0].start_pc] & 0xffu);
            if (!(op0 >= 0x0e && op0 <= 0x11) && !(op0 >= 0x28 && op0 <= 0x3d)) return false;
        }
        return true;
    }

    bool collect_registers() {
        for (uint32_t i = 0; i < WASMANY_DEX_MAX_REGS; i++) reg_to_slot[i] = 0xffffu;
        num_active = 0;
        uses_arrays = false;
        reg_overflow = false;

        for (uint32_t bi = 0; bi < num_blocks; bi++) {
            uint32_t pc = blocks[bi].start_pc;
            while (pc < blocks[bi].end_pc) {
                uint16_t w0 = insns[pc];
                uint8_t op = static_cast<uint8_t>(w0 & 0xffu);
                uint32_t w = insn_width_if_supported(insns, code_len, pc, num_regs);
                switch (op) {
                case 0x00: case 0x0e: case 0x28: case 0x29: case 0x2a: break;
                case 0x01: case 0x04: case 0x07:
                    add_or_get_reg((w0 >> 8) & 0xfu, true, true);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, true);
                    break;
                case 0x02: case 0x05: case 0x08:
                    add_or_get_reg((w0 >> 8) & 0xffu, true, true);
                    add_or_get_reg(insns[pc + 1], false, true);
                    break;
                case 0x03: case 0x06: case 0x09:
                    add_or_get_reg(insns[pc + 1], true, true);
                    add_or_get_reg(insns[pc + 2], false, true);
                    break;
                case 0x0f: case 0x10:
                    add_or_get_reg((w0 >> 8) & 0xffu, false, false);
                    break;
                case 0x11:
                    add_or_get_reg((w0 >> 8) & 0xffu, false, true);
                    break;
                case 0x12:
                    add_or_get_reg((w0 >> 8) & 0xfu, true, false);
                    break;
                case 0x13: case 0x14: case 0x15: case 0x16: case 0x17: case 0x18: case 0x19:
                    add_or_get_reg((w0 >> 8) & 0xffu, true, false);
                    break;
                case 0x21:
                    uses_arrays = true;
                    add_or_get_reg((w0 >> 8) & 0xfu, true, false);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, true);
                    break;
                case 0x2d: case 0x2e: case 0x2f: case 0x30: case 0x31:
                    add_or_get_reg((w0 >> 8) & 0xffu, true, false);
                    add_or_get_reg(insns[pc + 1] & 0xffu, false, false);
                    add_or_get_reg(insns[pc + 1] >> 8, false, false);
                    break;
                case 0x32: case 0x33:
                    add_or_get_reg((w0 >> 8) & 0xfu, false, true);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, true);
                    break;
                case 0x34: case 0x35: case 0x36: case 0x37:
                    add_or_get_reg((w0 >> 8) & 0xfu, false, false);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, false);
                    break;
                case 0x38: case 0x39:
                    add_or_get_reg((w0 >> 8) & 0xffu, false, true);
                    break;
                case 0x3a: case 0x3b: case 0x3c: case 0x3d:
                    add_or_get_reg((w0 >> 8) & 0xffu, false, false);
                    break;
                case 0x44: case 0x45: case 0x47: case 0x48: case 0x49: case 0x4a:
                    uses_arrays = true;
                    add_or_get_reg((w0 >> 8) & 0xffu, true, false);
                    add_or_get_reg(insns[pc + 1] & 0xffu, false, true);
                    add_or_get_reg(insns[pc + 1] >> 8, false, false);
                    break;
                case 0x4b: case 0x4c: case 0x4e: case 0x4f: case 0x50: case 0x51:
                    uses_arrays = true;
                    add_or_get_reg((w0 >> 8) & 0xffu, false, false);
                    add_or_get_reg(insns[pc + 1] & 0xffu, false, true);
                    add_or_get_reg(insns[pc + 1] >> 8, false, false);
                    break;
                case 0x7b: case 0x7c: case 0x7d: case 0x7e: case 0x7f: case 0x80:
                case 0x81: case 0x82: case 0x83: case 0x84: case 0x85: case 0x86:
                case 0x87: case 0x88: case 0x89: case 0x8a: case 0x8b: case 0x8c:
                case 0x8d: case 0x8e: case 0x8f:
                    add_or_get_reg((w0 >> 8) & 0xfu, true, false);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, false);
                    break;
                case 0x90: case 0x91: case 0x92: case 0x93: case 0x94: case 0x95: case 0x96: case 0x97:
                case 0x98: case 0x99: case 0x9a: case 0x9b: case 0x9c: case 0x9d: case 0x9e: case 0x9f:
                case 0xa0: case 0xa1: case 0xa2: case 0xa3: case 0xa4: case 0xa5: case 0xa6: case 0xa7:
                case 0xa8: case 0xa9: case 0xab: case 0xac: case 0xad: case 0xae:
                    add_or_get_reg((w0 >> 8) & 0xffu, true, false);
                    add_or_get_reg(insns[pc + 1] & 0xffu, false, false);
                    add_or_get_reg(insns[pc + 1] >> 8, false, false);
                    break;
                case 0xb0: case 0xb1: case 0xb2: case 0xb3: case 0xb4: case 0xb5: case 0xb6: case 0xb7:
                case 0xb8: case 0xb9: case 0xba: case 0xbb: case 0xbc: case 0xbd: case 0xbe: case 0xbf:
                case 0xc0: case 0xc1: case 0xc2: case 0xc3: case 0xc4: case 0xc5: case 0xc6: case 0xc7:
                case 0xc8: case 0xc9: case 0xcb: case 0xcc: case 0xcd: case 0xce:
                    add_or_get_reg((w0 >> 8) & 0xfu, true, false);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, false);
                    break;
                case 0xd0: case 0xd1: case 0xd2: case 0xd3: case 0xd4: case 0xd5: case 0xd6: case 0xd7:
                    add_or_get_reg((w0 >> 8) & 0xfu, true, false);
                    add_or_get_reg((w0 >> 12) & 0xfu, false, false);
                    break;
                case 0xd8: case 0xd9: case 0xda: case 0xdb: case 0xdc: case 0xdd: case 0xde: case 0xdf:
                case 0xe0: case 0xe1: case 0xe2:
                    add_or_get_reg((w0 >> 8) & 0xffu, true, false);
                    add_or_get_reg(insns[pc + 1] & 0xffu, false, false);
                    break;
                }
                pc += w;
            }
        }
        return !reg_overflow;
    }

    // Helper: set primitive value (i64 on Wasm stack) into active register r, clearing ref_id if tracked.
    void emit_set_prim(Buf& b, uint32_t r) {
        uint16_t s = reg_to_slot[r];
        b.local_set(loc_num[s]);
        if (slot_uses_ref[s]) {
            b.i64_const(0);
            b.local_set(loc_ref[s]);
        }
    }

    // Helper: push int32 (i32) from register r onto Wasm stack.
    void emit_get_i32(Buf& b, uint32_t r) {
        b.local_get(loc_num[reg_to_slot[r]]);
        b.u8(OP_I32_WRAP_I64);
    }

    // Helper: set int32 (i32 on Wasm stack) into register r (sign-extended to i64, matching IntVal).
    void emit_set_i32(Buf& b, uint32_t r) {
        b.u8(OP_I64_EXTEND_I32_S);
        emit_set_prim(b, r);
    }

    // Helper: flush all written active registers, update st->steps, st->pc, st->exit_reason, return reason.
    void emit_exit(Buf& b, uint32_t reason, uint32_t exit_pc, uint32_t extra_steps, int32_t ret_reg = -1) {
        for (uint32_t k = 0; k < num_active; k++) {
            if (!slot_written[k]) continue;
            uint32_t r = slot_to_reg[k];
            b.local_get(L_ST);
            b.local_get(loc_num[k]);
            b.mem_op(OP_I64_STORE, 3, OFF_NUM + r * 8);

            b.local_get(L_ST);
            if (slot_uses_ref[k]) {
                b.local_get(loc_ref[k]);
            } else {
                b.i64_const(0);
            }
            b.mem_op(OP_I64_STORE, 3, OFF_REF_ID + r * 8);
        }
        // st->steps += loc_steps + extra_steps
        b.local_get(L_ST);
        b.local_get(L_ST);
        b.mem_op(OP_I64_LOAD, 3, OFF_STEPS);
        b.local_get(L_STEPS);
        if (extra_steps > 0) {
            b.i64_const(static_cast<int64_t>(extra_steps));
            b.u8(OP_I64_ADD);
        }
        b.u8(OP_I64_ADD);
        b.mem_op(OP_I64_STORE, 3, OFF_STEPS);

        b.local_get(L_ST);
        b.i32_const(static_cast<int32_t>(exit_pc));
        b.mem_op(OP_I32_STORE, 2, OFF_PC);

        if (ret_reg >= 0) {
            b.local_get(L_ST);
            b.i32_const(ret_reg);
            b.mem_op(OP_I32_STORE, 2, OFF_RET_REG);
        }

        b.local_get(L_ST);
        b.i32_const(static_cast<int32_t>(reason));
        b.mem_op(OP_I32_STORE, 2, OFF_EXIT_REASON);

        b.i32_const(static_cast<int32_t>(reason));
        b.u8(OP_RETURN);
    }

    // Helper: jump to target_pc (either inside CFG via br $dispatch or exit CONTINUE).
    // Assumes L_STEPS has ALREADY been updated with current block's insn_count.
    void emit_branch_to(Buf& b, uint32_t cur_pc, uint32_t target_pc, uint32_t dispatch_depth) {
        int tgt_blk = find_block(target_pc);
        if (tgt_blk >= 0) {
            // On backward edges, enforce cooperative step budget before looping.
            if (target_pc <= cur_pc) {
                b.local_get(L_STEPS);
                b.local_get(L_MAX);
                b.u8(OP_I64_GE_U);
                b.u8(OP_IF); b.u8(BLK_VOID);
                emit_exit(b, WASMANY_DEX_EXIT_STEP_BUDGET, target_pc, 0);
                b.u8(OP_END);
            }
            b.i32_const(tgt_blk);
            b.local_set(L_BLK);
            b.br(dispatch_depth);
        } else {
            emit_exit(b, WASMANY_DEX_EXIT_CONTINUE, target_pc, 0);
        }
    }

    // Helper: resolve array slot for obj_id in reg arr_reg into (L_TMP32_A=data_ptr, L_TMP32_B=arr_len, L_TMP32_C=kind).
    // Bails out with WASMANY_DEX_EXIT_UNHANDLED if null or not pinned.
    void emit_resolve_arr(Buf& b, uint32_t arr_reg, uint32_t cur_pc, uint32_t insns_before) {
        uint16_t s = reg_to_slot[arr_reg];
        b.local_get(loc_ref[s]);
        b.local_tee(L_TMP64_A);
        b.u8(OP_I64_EQZ);
        b.u8(OP_IF); b.u8(BLK_VOID);
        emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, cur_pc, insns_before);
        b.u8(OP_END);

        // Fast hit 0
        b.local_get(L_TMP64_A);
        b.local_get(L_ARR0_ID);
        b.u8(OP_I64_EQ);
        b.u8(OP_IF); b.u8(BLK_VOID);
        b.local_get(L_ARR0_PTR);  b.local_set(L_TMP32_A);
        b.local_get(L_ARR0_LEN);  b.local_set(L_TMP32_B);
        b.local_get(L_ARR0_KIND); b.local_set(L_TMP32_C);
        b.u8(OP_ELSE);
        // Fast hit 1
        b.local_get(L_TMP64_A);
        b.local_get(L_ARR1_ID);
        b.u8(OP_I64_EQ);
        b.u8(OP_IF); b.u8(BLK_VOID);
        b.local_get(L_ARR1_PTR);  b.local_set(L_TMP32_A);
        b.local_get(L_ARR1_LEN);  b.local_set(L_TMP32_B);
        b.local_get(L_ARR1_KIND); b.local_set(L_TMP32_C);
        b.u8(OP_ELSE);
        // Slow path: call env.find_arr(st, obj_id) (import func 0)
        b.local_get(L_ST);
        b.local_get(L_TMP64_A);
        b.call(0);
        b.local_tee(L_ASLOT);
        b.u8(OP_I32_EQZ);
        b.u8(OP_IF); b.u8(BLK_VOID);
        emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, cur_pc, insns_before);
        b.u8(OP_END);
        b.local_get(L_ASLOT); b.mem_op(OP_I32_LOAD, 2, 8);  b.local_set(L_TMP32_A);
        b.local_get(L_ASLOT); b.mem_op(OP_I32_LOAD, 2, 16); b.local_set(L_TMP32_B);
        b.local_get(L_ASLOT); b.mem_op(OP_I32_LOAD, 2, 20); b.local_set(L_TMP32_C);
        b.u8(OP_END);
        b.u8(OP_END);
    }

    // Helper: emit int32 / int64 / f32 / f64 binary op `sub` (0..30 except 26).
    void emit_bin_op(Buf& b, uint8_t sub, uint32_t dst, uint32_t ra, uint32_t rb, uint32_t cur_pc, uint32_t insns_before) {
        if (sub <= 10) { // int32 ops
            if (sub == 3 || sub == 4) { // div-int / rem-int
                emit_get_i32(b, ra); b.local_set(L_TMP32_A);
                emit_get_i32(b, rb); b.local_set(L_TMP32_B);
                // if b == 0 -> bailout to Go ArithmeticException
                b.local_get(L_TMP32_B);
                b.u8(OP_I32_EQZ);
                b.u8(OP_IF); b.u8(BLK_VOID);
                emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, cur_pc, insns_before);
                b.u8(OP_END);
                // if a == INT32_MIN && b == -1 -> INT32_MIN (div) / 0 (rem)
                b.local_get(L_TMP32_A); b.i32_const(-2147483647 - 1); b.u8(OP_I32_EQ);
                b.local_get(L_TMP32_B); b.i32_const(-1); b.u8(OP_I32_EQ);
                b.u8(OP_I32_AND);
                b.u8(OP_IF); b.u8(VAL_I32);
                b.i32_const(sub == 3 ? (-2147483647 - 1) : 0);
                b.u8(OP_ELSE);
                b.local_get(L_TMP32_A);
                b.local_get(L_TMP32_B);
                b.u8(sub == 3 ? OP_I32_DIV_S : OP_I32_REM_S);
                b.u8(OP_END);
                emit_set_i32(b, dst);
                return;
            }
            emit_get_i32(b, ra);
            emit_get_i32(b, rb);
            switch (sub) {
            case 0: b.u8(OP_I32_ADD); break;
            case 1: b.u8(OP_I32_SUB); break;
            case 2: b.u8(OP_I32_MUL); break;
            case 5: b.u8(OP_I32_AND); break;
            case 6: b.u8(OP_I32_OR); break;
            case 7: b.u8(OP_I32_XOR); break;
            case 8: b.u8(OP_I32_SHL); break; // Wasm i32.shl masks count by 0x1f
            case 9: b.u8(OP_I32_SHR_S); break;
            case 10: b.u8(OP_I32_SHR_U); break;
            }
            emit_set_i32(b, dst);
            return;
        }
        if (sub <= 21) { // int64 ops
            uint8_t ls = sub - 11;
            if (ls == 3 || ls == 4) { // div-long / rem-long
                b.local_get(loc_num[reg_to_slot[ra]]); b.local_set(L_TMP64_A);
                b.local_get(loc_num[reg_to_slot[rb]]); b.local_set(L_TMP64_B);
                b.local_get(L_TMP64_B);
                b.u8(OP_I64_EQZ);
                b.u8(OP_IF); b.u8(BLK_VOID);
                emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, cur_pc, insns_before);
                b.u8(OP_END);
                b.local_get(L_TMP64_A); b.i64_const(static_cast<int64_t>(0x8000000000000000ULL)); b.u8(OP_I64_EQ);
                b.local_get(L_TMP64_B); b.i64_const(-1); b.u8(OP_I64_EQ);
                b.u8(OP_I32_AND);
                b.u8(OP_IF); b.u8(VAL_I64);
                b.i64_const(ls == 3 ? static_cast<int64_t>(0x8000000000000000ULL) : 0);
                b.u8(OP_ELSE);
                b.local_get(L_TMP64_A);
                b.local_get(L_TMP64_B);
                b.u8(ls == 3 ? OP_I64_DIV_S : OP_I64_REM_S);
                b.u8(OP_END);
                emit_set_prim(b, dst);
                return;
            }
            b.local_get(loc_num[reg_to_slot[ra]]);
            if (ls >= 8) {
                // Shift count in Dalvik is int32 in rb; Wasm i64 shift masks by 0x3f.
                emit_get_i32(b, rb);
                b.u8(OP_I64_EXTEND_I32_U);
            } else {
                b.local_get(loc_num[reg_to_slot[rb]]);
            }
            switch (ls) {
            case 0: b.u8(OP_I64_ADD); break;
            case 1: b.u8(OP_I64_SUB); break;
            case 2: b.u8(OP_I64_MUL); break;
            case 5: b.u8(OP_I64_AND); break;
            case 6: b.u8(OP_I64_OR); break;
            case 7: b.u8(OP_I64_XOR); break;
            case 8: b.u8(OP_I64_SHL); break;
            case 9: b.u8(OP_I64_SHR_S); break;
            case 10: b.u8(OP_I64_SHR_U); break;
            }
            emit_set_prim(b, dst);
            return;
        }
        if (sub <= 25) { // f32 ops
            emit_get_i32(b, ra); b.u8(OP_F32_REINTERPRET_I32);
            emit_get_i32(b, rb); b.u8(OP_F32_REINTERPRET_I32);
            switch (sub) {
            case 22: b.u8(OP_F32_ADD); break;
            case 23: b.u8(OP_F32_SUB); break;
            case 24: b.u8(OP_F32_MUL); break;
            case 25: b.u8(OP_F32_DIV); break;
            }
            b.u8(OP_I32_REINTERPRET_F32);
            emit_set_i32(b, dst);
            return;
        }
        // f64 ops (27..30)
        b.local_get(loc_num[reg_to_slot[ra]]); b.u8(OP_F64_REINTERPRET_I64);
        b.local_get(loc_num[reg_to_slot[rb]]); b.u8(OP_F64_REINTERPRET_I64);
        switch (sub) {
        case 27: b.u8(OP_F64_ADD); break;
        case 28: b.u8(OP_F64_SUB); break;
        case 29: b.u8(OP_F64_MUL); break;
        case 30: b.u8(OP_F64_DIV); break;
        }
        b.u8(OP_I64_REINTERPRET_F64);
        emit_set_prim(b, dst);
    }

    void emit_lit_op(Buf& b, uint8_t sub, uint32_t dst, uint32_t src, int32_t lit, uint32_t cur_pc, uint32_t insns_before) {
        if (sub == 1) { // rsub: lit - src
            b.i32_const(lit);
            emit_get_i32(b, src);
            b.u8(OP_I32_SUB);
            emit_set_i32(b, dst);
            return;
        }
        if (sub == 3 || sub == 4) { // div / rem by literal
            if (lit == 0) {
                emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, cur_pc, insns_before);
                return;
            }
            emit_get_i32(b, src);
            if (lit == -1) {
                if (sub == 3) {
                    // src / -1 == -src (wrapping, INT32_MIN stays INT32_MIN!)
                    b.local_set(L_TMP32_A);
                    b.i32_const(0);
                    b.local_get(L_TMP32_A);
                    b.u8(OP_I32_SUB);
                } else {
                    b.u8(OP_DROP);
                    b.i32_const(0);
                }
            } else {
                b.i32_const(lit);
                b.u8(sub == 3 ? OP_I32_DIV_S : OP_I32_REM_S);
            }
            emit_set_i32(b, dst);
            return;
        }
        emit_get_i32(b, src);
        b.i32_const(lit);
        switch (sub) {
        case 0: b.u8(OP_I32_ADD); break;
        case 2: b.u8(OP_I32_MUL); break;
        case 5: b.u8(OP_I32_AND); break;
        case 6: b.u8(OP_I32_OR); break;
        case 7: b.u8(OP_I32_XOR); break;
        case 8: b.u8(OP_I32_SHL); break;
        case 9: b.u8(OP_I32_SHR_S); break;
        case 10: b.u8(OP_I32_SHR_U); break;
        }
        emit_set_i32(b, dst);
    }

    uint32_t emit_module(uint8_t* out_wasm, uint32_t out_cap) {
        // Assign Wasm locals for active Dalvik registers (all i64)
        uint32_t next_loc = L_FIRST_REG;
        uint32_t extra_i64_locals = 0;
        for (uint32_t k = 0; k < num_active; k++) {
            loc_num[k] = next_loc++;
            extra_i64_locals++;
            if (slot_uses_ref[k]) {
                loc_ref[k] = next_loc++;
                extra_i64_locals++;
            } else {
                loc_ref[k] = 0;
            }
        }

        Buf b;
        b.init(out_wasm, out_cap);

        // Wasm 1.0 header (immediate bytes -> zero static DATA segments)
        b.u8(0x00); b.u8(0x61); b.u8(0x73); b.u8(0x6d);
        b.u8(0x01); b.u8(0x00); b.u8(0x00); b.u8(0x00);

        // Section 1: Type section (1 type)
        // type 0: (i32, i64) -> i32  [shared by env.find_arr AND exported run]
        b.u8(SEC_TYPE);
        uint32_t sz_type = b.begin_sized();
        b.u32(1); // 1 type
        b.u8(0x60); b.u32(2); b.u8(VAL_I32); b.u8(VAL_I64); b.u32(1); b.u8(VAL_I32);
        b.patch_size(sz_type);

        // Section 2: Import section (env.memory + env.find_arr)
        b.u8(SEC_IMPORT);
        uint32_t sz_imp = b.begin_sized();
        b.u32(2);
        // Import 0: memory "env"."memory" (min 1 page)
        b.u32(3); b.u8('e'); b.u8('n'); b.u8('v');
        b.u32(6); b.u8('m'); b.u8('e'); b.u8('m'); b.u8('o'); b.u8('r'); b.u8('y');
        b.u8(0x02); b.u8(0x00); b.u32(1);
        // Import 1: func 0 "env"."find_arr" : type 0
        b.u32(3); b.u8('e'); b.u8('n'); b.u8('v');
        b.u32(8); b.u8('f'); b.u8('i'); b.u8('n'); b.u8('d'); b.u8('_'); b.u8('a'); b.u8('r'); b.u8('r');
        b.u8(0x00); b.u32(0);
        b.patch_size(sz_imp);

        // Section 3: Function section (func 1 = type 0)
        b.u8(SEC_FUNC);
        uint32_t sz_func = b.begin_sized();
        b.u32(1);
        b.u32(0);
        b.patch_size(sz_func);

        // Section 7: Export section ("run" -> func 1)
        b.u8(SEC_EXPORT);
        uint32_t sz_exp = b.begin_sized();
        b.u32(1);
        b.u32(3); b.u8('r'); b.u8('u'); b.u8('n');
        b.u8(0x00); b.u32(1);
        b.patch_size(sz_exp);

        // Section 10: Code section
        b.u8(SEC_CODE);
        uint32_t sz_code = b.begin_sized();
        b.u32(1); // 1 function body
        uint32_t sz_body = b.begin_sized();

        // Local declarations matching L_BLK..L_FIRST_REG + extra_i64_locals:
        //   2: L_BLK (i32)
        //   3: L_STEPS (i64)
        //   4..6: L_TMP32_A..C (3 x i32)
        //   7..8: L_TMP64_A..B (2 x i64)
        //   9..10: L_TMPF32_A..B (2 x f32)
        //   11..12: L_TMPF64_A..B (2 x f64)
        //   13: L_ARR0_ID (i64)
        //   14..16: L_ARR0_PTR/LEN/KIND (3 x i32)
        //   17: L_ARR1_ID (i64)
        //   18..21: L_ARR1_PTR/LEN/KIND/L_ASLOT (4 x i32)
        //   22..: extra_i64_locals x i64
        uint32_t n_groups = (extra_i64_locals > 0) ? 11 : 10;
        b.u32(n_groups);
        b.u32(1); b.u8(VAL_I32); // 2
        b.u32(1); b.u8(VAL_I64); // 3
        b.u32(3); b.u8(VAL_I32); // 4..6
        b.u32(2); b.u8(VAL_I64); // 7..8
        b.u32(2); b.u8(VAL_F32); // 9..10
        b.u32(2); b.u8(VAL_F64); // 11..12
        b.u32(1); b.u8(VAL_I64); // 13
        b.u32(3); b.u8(VAL_I32); // 14..16
        b.u32(1); b.u8(VAL_I64); // 17
        b.u32(4); b.u8(VAL_I32); // 18..21
        if (extra_i64_locals > 0) {
            b.u32(extra_i64_locals); b.u8(VAL_I64);
        }

        // --- Prologue: load active registers from WasmAnyDalvikState ---
        for (uint32_t k = 0; k < num_active; k++) {
            uint32_t r = slot_to_reg[k];
            b.local_get(L_ST);
            b.mem_op(OP_I64_LOAD, 3, OFF_NUM + r * 8);
            b.local_set(loc_num[k]);
            if (slot_uses_ref[k]) {
                b.local_get(L_ST);
                b.mem_op(OP_I64_LOAD, 3, OFF_REF_ID + r * 8);
                b.local_set(loc_ref[k]);
            }
        }
        // Load inline 2-entry array cache if CFG touches arrays
        if (uses_arrays) {
            b.local_get(L_ST);
            b.mem_op(OP_I32_LOAD, 2, OFF_ARR_COUNT);
            b.local_tee(L_TMP32_A);
            b.i32_const(0);
            b.u8(OP_I32_GT_U);
            b.u8(OP_IF); b.u8(BLK_VOID);
            b.local_get(L_ST); b.mem_op(OP_I64_LOAD, 3, OFF_ARRS + 0);  b.local_set(L_ARR0_ID);
            b.local_get(L_ST); b.mem_op(OP_I32_LOAD, 2, OFF_ARRS + 8);  b.local_set(L_ARR0_PTR);
            b.local_get(L_ST); b.mem_op(OP_I32_LOAD, 2, OFF_ARRS + 16); b.local_set(L_ARR0_LEN);
            b.local_get(L_ST); b.mem_op(OP_I32_LOAD, 2, OFF_ARRS + 20); b.local_set(L_ARR0_KIND);
            b.local_get(L_TMP32_A);
            b.i32_const(1);
            b.u8(OP_I32_GT_U);
            b.u8(OP_IF); b.u8(BLK_VOID);
            b.local_get(L_ST); b.mem_op(OP_I64_LOAD, 3, OFF_ARRS + 24 + 0);  b.local_set(L_ARR1_ID);
            b.local_get(L_ST); b.mem_op(OP_I32_LOAD, 2, OFF_ARRS + 24 + 8);  b.local_set(L_ARR1_PTR);
            b.local_get(L_ST); b.mem_op(OP_I32_LOAD, 2, OFF_ARRS + 24 + 16); b.local_set(L_ARR1_LEN);
            b.local_get(L_ST); b.mem_op(OP_I32_LOAD, 2, OFF_ARRS + 24 + 20); b.local_set(L_ARR1_KIND);
            b.u8(OP_END);
            b.u8(OP_END);
        }

        // L_BLK = 0, L_STEPS = 0 (already zero-initialized by Wasm spec)
        // Outer dispatch loop
        b.u8(OP_LOOP); b.u8(BLK_VOID);

        // Open nested blocks $b_{N-1} .. $b_0
        for (uint32_t i = 0; i < num_blocks; i++) {
            b.u8(OP_BLOCK); b.u8(BLK_VOID);
        }
        b.local_get(L_BLK);
        b.u8(OP_BR_TABLE);
        b.u32(num_blocks);
        for (uint32_t i = 0; i < num_blocks; i++) b.u32(i);
        b.u32(0); // default

        // Emit each basic block body
        for (uint32_t bi = 0; bi < num_blocks; bi++) {
            b.u8(OP_END); // close block $b_{bi}
            const BlockInfo& blk = blocks[bi];
            const uint32_t dispatch_depth = num_blocks - 1 - bi;
            uint32_t pc = blk.start_pc;
            uint32_t idx_in_blk = 0;
            bool terminated = false;

            while (pc < blk.end_pc) {
                uint16_t w0 = insns[pc];
                uint8_t op = static_cast<uint8_t>(w0 & 0xffu);
                uint32_t w = insn_width_if_supported(insns, code_len, pc, num_regs);

                switch (op) {
                case 0x00: // nop
                    break;

                // --- move ---
                case 0x01: case 0x04: case 0x07: {
                    uint32_t dst = (w0 >> 8) & 0xfu;
                    uint32_t src = (w0 >> 12) & 0xfu;
                    b.local_get(loc_num[reg_to_slot[src]]); b.local_set(loc_num[reg_to_slot[dst]]);
                    b.local_get(loc_ref[reg_to_slot[src]]); b.local_set(loc_ref[reg_to_slot[dst]]);
                    break;
                }
                case 0x02: case 0x05: case 0x08: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t src = insns[pc + 1];
                    b.local_get(loc_num[reg_to_slot[src]]); b.local_set(loc_num[reg_to_slot[dst]]);
                    b.local_get(loc_ref[reg_to_slot[src]]); b.local_set(loc_ref[reg_to_slot[dst]]);
                    break;
                }
                case 0x03: case 0x06: case 0x09: {
                    uint32_t dst = insns[pc + 1];
                    uint32_t src = insns[pc + 2];
                    b.local_get(loc_num[reg_to_slot[src]]); b.local_set(loc_num[reg_to_slot[dst]]);
                    b.local_get(loc_ref[reg_to_slot[src]]); b.local_set(loc_ref[reg_to_slot[dst]]);
                    break;
                }

                // --- return ---
                case 0x0e:
                    emit_exit(b, WASMANY_DEX_EXIT_RET_VOID, pc, idx_in_blk + 1);
                    terminated = true;
                    break;
                case 0x0f: case 0x10:
                    emit_exit(b, WASMANY_DEX_EXIT_RET_PRIM, pc, idx_in_blk + 1, static_cast<int32_t>((w0 >> 8) & 0xffu));
                    terminated = true;
                    break;
                case 0x11:
                    emit_exit(b, WASMANY_DEX_EXIT_RET_OBJ, pc, idx_in_blk + 1, static_cast<int32_t>((w0 >> 8) & 0xffu));
                    terminated = true;
                    break;

                // --- const ---
                case 0x12: {
                    uint32_t dst = (w0 >> 8) & 0xfu;
                    int32_t lit = static_cast<int32_t>(static_cast<int16_t>(w0) >> 12);
                    b.i64_const(static_cast<int64_t>(lit));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x13: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    b.i64_const(static_cast<int64_t>(static_cast<int16_t>(insns[pc + 1])));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x14: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    int32_t lit = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
                    b.i64_const(static_cast<int64_t>(lit));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x15: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    int32_t lit = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) << 16);
                    b.i64_const(static_cast<int64_t>(lit));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x16: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    b.i64_const(static_cast<int64_t>(static_cast<int16_t>(insns[pc + 1])));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x17: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    int32_t lit = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
                    b.i64_const(static_cast<int64_t>(lit));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x18: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint64_t lo = static_cast<uint64_t>(insns[pc + 1]) | (static_cast<uint64_t>(insns[pc + 2]) << 16);
                    uint64_t hi = static_cast<uint64_t>(insns[pc + 3]) | (static_cast<uint64_t>(insns[pc + 4]) << 16);
                    b.i64_const(static_cast<int64_t>(lo | (hi << 32)));
                    emit_set_prim(b, dst);
                    break;
                }
                case 0x19: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    b.i64_const(static_cast<int64_t>(static_cast<uint64_t>(insns[pc + 1]) << 48));
                    emit_set_prim(b, dst);
                    break;
                }

                // --- array-length ---
                case 0x21: {
                    uint32_t dst = (w0 >> 8) & 0xfu;
                    uint32_t src = (w0 >> 12) & 0xfu;
                    emit_resolve_arr(b, src, pc, idx_in_blk);
                    b.local_get(L_TMP32_B);
                    emit_set_i32(b, dst);
                    break;
                }

                // --- goto ---
                case 0x28: case 0x29: case 0x2a: {
                    int32_t off = 0;
                    if (op == 0x28) off = static_cast<int32_t>(static_cast<int8_t>(w0 >> 8));
                    else if (op == 0x29) off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
                    else off = static_cast<int32_t>(static_cast<uint32_t>(insns[pc + 1]) | (static_cast<uint32_t>(insns[pc + 2]) << 16));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    b.local_get(L_STEPS);
                    b.i64_const(static_cast<int64_t>(idx_in_blk + 1));
                    b.u8(OP_I64_ADD);
                    b.local_set(L_STEPS);
                    emit_branch_to(b, pc, tgt, dispatch_depth);
                    terminated = true;
                    break;
                }

                // --- comparisons ---
                case 0x2d: case 0x2e: { // cmpl-float, cmpg-float
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t rb = insns[pc + 1] & 0xffu;
                    uint32_t rc = insns[pc + 1] >> 8;
                    emit_get_i32(b, rb); b.u8(OP_F32_REINTERPRET_I32); b.local_set(L_TMPF32_A);
                    emit_get_i32(b, rc); b.u8(OP_F32_REINTERPRET_I32); b.local_set(L_TMPF32_B);
                    b.local_get(L_TMPF32_A); b.local_get(L_TMPF32_B);
                    b.u8(op == 0x2d ? OP_F32_GT : OP_F32_LT);
                    b.u8(OP_IF); b.u8(VAL_I32);
                    b.i32_const(op == 0x2d ? 1 : -1);
                    b.u8(OP_ELSE);
                    b.local_get(L_TMPF32_A); b.local_get(L_TMPF32_B); b.u8(OP_F32_EQ);
                    b.u8(OP_IF); b.u8(VAL_I32);
                    b.i32_const(0);
                    b.u8(OP_ELSE);
                    b.i32_const(op == 0x2d ? -1 : 1);
                    b.u8(OP_END);
                    b.u8(OP_END);
                    emit_set_i32(b, dst);
                    break;
                }
                case 0x2f: case 0x30: { // cmpl-double, cmpg-double
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t rb = insns[pc + 1] & 0xffu;
                    uint32_t rc = insns[pc + 1] >> 8;
                    b.local_get(loc_num[reg_to_slot[rb]]); b.u8(OP_F64_REINTERPRET_I64); b.local_set(L_TMPF64_A);
                    b.local_get(loc_num[reg_to_slot[rc]]); b.u8(OP_F64_REINTERPRET_I64); b.local_set(L_TMPF64_B);
                    b.local_get(L_TMPF64_A); b.local_get(L_TMPF64_B);
                    b.u8(op == 0x2f ? OP_F64_GT : OP_F64_LT);
                    b.u8(OP_IF); b.u8(VAL_I32);
                    b.i32_const(op == 0x2f ? 1 : -1);
                    b.u8(OP_ELSE);
                    b.local_get(L_TMPF64_A); b.local_get(L_TMPF64_B); b.u8(OP_F64_EQ);
                    b.u8(OP_IF); b.u8(VAL_I32);
                    b.i32_const(0);
                    b.u8(OP_ELSE);
                    b.i32_const(op == 0x2f ? -1 : 1);
                    b.u8(OP_END);
                    b.u8(OP_END);
                    emit_set_i32(b, dst);
                    break;
                }
                case 0x31: { // cmp-long
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t rb = insns[pc + 1] & 0xffu;
                    uint32_t rc = insns[pc + 1] >> 8;
                    b.local_get(loc_num[reg_to_slot[rb]]); b.local_set(L_TMP64_A);
                    b.local_get(loc_num[reg_to_slot[rc]]); b.local_set(L_TMP64_B);
                    b.local_get(L_TMP64_A); b.local_get(L_TMP64_B); b.u8(OP_I64_LT_S);
                    b.u8(OP_IF); b.u8(VAL_I32);
                    b.i32_const(-1);
                    b.u8(OP_ELSE);
                    b.local_get(L_TMP64_A); b.local_get(L_TMP64_B); b.u8(OP_I64_GT_S);
                    b.u8(OP_IF); b.u8(VAL_I32);
                    b.i32_const(1);
                    b.u8(OP_ELSE);
                    b.i32_const(0);
                    b.u8(OP_END);
                    b.u8(OP_END);
                    emit_set_i32(b, dst);
                    break;
                }

                // --- conditional branches (22t) ---
                case 0x32: case 0x33: case 0x34: case 0x35: case 0x36: case 0x37: {
                    uint32_t ra = (w0 >> 8) & 0xfu;
                    uint32_t rb = (w0 >> 12) & 0xfu;
                    int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    uint32_t fall = pc + 2;

                    b.local_get(L_STEPS);
                    b.i64_const(static_cast<int64_t>(idx_in_blk + 1));
                    b.u8(OP_I64_ADD);
                    b.local_set(L_STEPS);

                    if (op == 0x32 || op == 0x33) {
                        uint16_t sa = reg_to_slot[ra], sb = reg_to_slot[rb];
                        b.local_get(loc_ref[sa]); b.local_get(loc_ref[sb]); b.u8(OP_I64_OR);
                        b.i64_const(0); b.u8(OP_I64_NE);
                        b.u8(OP_IF); b.u8(VAL_I32);
                        b.local_get(loc_ref[sa]); b.local_get(loc_ref[sb]);
                        b.u8(op == 0x32 ? OP_I64_EQ : OP_I64_NE);
                        b.u8(OP_ELSE);
                        emit_get_i32(b, ra); emit_get_i32(b, rb);
                        b.u8(op == 0x32 ? OP_I32_EQ : OP_I32_NE);
                        b.u8(OP_END);
                    } else {
                        emit_get_i32(b, ra);
                        emit_get_i32(b, rb);
                        switch (op) {
                        case 0x34: b.u8(OP_I32_LT_S); break;
                        case 0x35: b.u8(OP_I32_GE_S); break;
                        case 0x36: b.u8(OP_I32_GT_S); break;
                        case 0x37: b.u8(OP_I32_LE_S); break;
                        }
                    }
                    b.u8(OP_IF); b.u8(BLK_VOID);
                    emit_branch_to(b, pc, tgt, dispatch_depth + 1);
                    b.u8(OP_END);
                    emit_branch_to(b, pc, fall, dispatch_depth);
                    terminated = true;
                    break;
                }

                // --- conditional zero branches (21t) ---
                case 0x38: case 0x39: case 0x3a: case 0x3b: case 0x3c: case 0x3d: {
                    uint32_t ra = (w0 >> 8) & 0xffu;
                    int32_t off = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
                    uint32_t tgt = static_cast<uint32_t>(static_cast<int64_t>(pc) + static_cast<int64_t>(off));
                    uint32_t fall = pc + 2;

                    b.local_get(L_STEPS);
                    b.i64_const(static_cast<int64_t>(idx_in_blk + 1));
                    b.u8(OP_I64_ADD);
                    b.local_set(L_STEPS);

                    if (op == 0x38 || op == 0x39) {
                        uint16_t sa = reg_to_slot[ra];
                        b.local_get(loc_ref[sa]);
                        b.local_get(loc_num[sa]);
                        b.u8(OP_I64_OR);
                        if (op == 0x38) {
                            b.u8(OP_I64_EQZ);
                        } else {
                            b.i64_const(0); b.u8(OP_I64_NE);
                        }
                    } else {
                        emit_get_i32(b, ra);
                        b.i32_const(0);
                        switch (op) {
                        case 0x3a: b.u8(OP_I32_LT_S); break;
                        case 0x3b: b.u8(OP_I32_GE_S); break;
                        case 0x3c: b.u8(OP_I32_GT_S); break;
                        case 0x3d: b.u8(OP_I32_LE_S); break;
                        }
                    }
                    b.u8(OP_IF); b.u8(BLK_VOID);
                    emit_branch_to(b, pc, tgt, dispatch_depth + 1);
                    b.u8(OP_END);
                    emit_branch_to(b, pc, fall, dispatch_depth);
                    terminated = true;
                    break;
                }

                // --- primitive aget* ---
                case 0x44: case 0x45: case 0x47: case 0x48: case 0x49: case 0x4a: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t arr_reg = insns[pc + 1] & 0xffu;
                    uint32_t idx_reg = insns[pc + 1] >> 8;
                    emit_resolve_arr(b, arr_reg, pc, idx_in_blk);
                    // Bounds check: uint32(idx) >= arr_len -> bailout
                    emit_get_i32(b, idx_reg);
                    b.local_tee(L_ASLOT); // reuse L_ASLOT for idx
                    b.local_get(L_TMP32_B);
                    b.u8(OP_I32_GE_U);
                    b.u8(OP_IF); b.u8(BLK_VOID);
                    emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, pc, idx_in_blk);
                    b.u8(OP_END);

                    // Branch on kind: 0 = ArrByte, 1 = ArrInt
                    b.local_get(L_TMP32_C);
                    b.u8(OP_I32_EQZ);
                    b.u8(OP_IF); b.u8(VAL_I64);
                    if (op == 0x47 || op == 0x48) {
                        b.local_get(L_TMP32_A); b.local_get(L_ASLOT); b.u8(OP_I32_ADD);
                        if (op == 0x47) {
                            b.mem_op(OP_I32_LOAD8_U, 0, 0);
                            b.i32_const(0); b.u8(OP_I32_NE);
                            b.u8(OP_I64_EXTEND_I32_U);
                        } else {
                            b.mem_op(OP_I32_LOAD8_S, 0, 0);
                            b.u8(OP_I64_EXTEND_I32_S);
                        }
                    } else {
                        emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, pc, idx_in_blk);
                        b.u8(OP_UNREACHABLE);
                    }
                    b.u8(OP_ELSE);
                    // ArrInt: ptr + (idx << 3)
                    b.local_get(L_TMP32_A);
                    b.local_get(L_ASLOT); b.i32_const(3); b.u8(OP_I32_SHL);
                    b.u8(OP_I32_ADD);
                    b.mem_op(OP_I64_LOAD, 3, 0);
                    switch (op) {
                    case 0x44: // aget (int32)
                        b.u8(OP_I32_WRAP_I64); b.u8(OP_I64_EXTEND_I32_S); break;
                    case 0x45: // aget-wide (int64)
                        break;
                    case 0x47: // aget-boolean
                        b.i64_const(0); b.u8(OP_I64_NE); b.u8(OP_I64_EXTEND_I32_U); break;
                    case 0x48: // aget-byte
                        b.u8(OP_I32_WRAP_I64); b.i32_const(24); b.u8(OP_I32_SHL); b.i32_const(24); b.u8(OP_I32_SHR_S); b.u8(OP_I64_EXTEND_I32_S); break;
                    case 0x49: // aget-char (uint16)
                        b.i64_const(0xffff); b.u8(OP_I64_AND); break;
                    case 0x4a: // aget-short (int16)
                        b.u8(OP_I32_WRAP_I64); b.i32_const(16); b.u8(OP_I32_SHL); b.i32_const(16); b.u8(OP_I32_SHR_S); b.u8(OP_I64_EXTEND_I32_S); break;
                    }
                    b.u8(OP_END);
                    emit_set_prim(b, dst);
                    break;
                }

                // --- primitive aput* ---
                case 0x4b: case 0x4c: case 0x4e: case 0x4f: case 0x50: case 0x51: {
                    uint32_t src = (w0 >> 8) & 0xffu;
                    uint32_t arr_reg = insns[pc + 1] & 0xffu;
                    uint32_t idx_reg = insns[pc + 1] >> 8;
                    emit_resolve_arr(b, arr_reg, pc, idx_in_blk);
                    emit_get_i32(b, idx_reg);
                    b.local_tee(L_ASLOT);
                    b.local_get(L_TMP32_B);
                    b.u8(OP_I32_GE_U);
                    b.u8(OP_IF); b.u8(BLK_VOID);
                    emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, pc, idx_in_blk);
                    b.u8(OP_END);

                    b.local_get(L_TMP32_C);
                    b.u8(OP_I32_EQZ);
                    b.u8(OP_IF); b.u8(BLK_VOID);
                    if (op == 0x4e || op == 0x4f) {
                        b.local_get(L_TMP32_A); b.local_get(L_ASLOT); b.u8(OP_I32_ADD);
                        if (op == 0x4e) {
                            b.local_get(loc_num[reg_to_slot[src]]);
                            b.i64_const(0); b.u8(OP_I64_NE);
                        } else {
                            emit_get_i32(b, src);
                        }
                        b.mem_op(OP_I32_STORE8, 0, 0);
                    } else {
                        emit_exit(b, WASMANY_DEX_EXIT_UNHANDLED, pc, idx_in_blk);
                    }
                    b.u8(OP_ELSE);
                    b.local_get(L_TMP32_A);
                    b.local_get(L_ASLOT); b.i32_const(3); b.u8(OP_I32_SHL);
                    b.u8(OP_I32_ADD);
                    switch (op) {
                    case 0x4b: emit_get_i32(b, src); b.u8(OP_I64_EXTEND_I32_S); break;
                    case 0x4c: b.local_get(loc_num[reg_to_slot[src]]); break;
                    case 0x4e: b.local_get(loc_num[reg_to_slot[src]]); b.i64_const(0); b.u8(OP_I64_NE); b.u8(OP_I64_EXTEND_I32_U); break;
                    case 0x4f: emit_get_i32(b, src); b.i32_const(24); b.u8(OP_I32_SHL); b.i32_const(24); b.u8(OP_I32_SHR_S); b.u8(OP_I64_EXTEND_I32_S); break;
                    case 0x50: b.local_get(loc_num[reg_to_slot[src]]); b.i64_const(0xffff); b.u8(OP_I64_AND); break;
                    case 0x51: emit_get_i32(b, src); b.i32_const(16); b.u8(OP_I32_SHL); b.i32_const(16); b.u8(OP_I32_SHR_S); b.u8(OP_I64_EXTEND_I32_S); break;
                    }
                    b.mem_op(OP_I64_STORE, 3, 0);
                    b.u8(OP_END);
                    break;
                }

                // --- unary ops (12x) ---
                case 0x7b: case 0x7c: case 0x7d: case 0x7e: case 0x7f: case 0x80:
                case 0x81: case 0x82: case 0x83: case 0x84: case 0x85: case 0x86:
                case 0x87: case 0x88: case 0x89: case 0x8a: case 0x8b: case 0x8c:
                case 0x8d: case 0x8e: case 0x8f: {
                    uint32_t dst = (w0 >> 8) & 0xfu;
                    uint32_t src = (w0 >> 12) & 0xfu;
                    switch (op) {
                    case 0x7b: b.i32_const(0); emit_get_i32(b, src); b.u8(OP_I32_SUB); emit_set_i32(b, dst); break;
                    case 0x7c: emit_get_i32(b, src); b.i32_const(-1); b.u8(OP_I32_XOR); emit_set_i32(b, dst); break;
                    case 0x7d: b.i64_const(0); b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_I64_SUB); emit_set_prim(b, dst); break;
                    case 0x7e: b.local_get(loc_num[reg_to_slot[src]]); b.i64_const(-1); b.u8(OP_I64_XOR); emit_set_prim(b, dst); break;
                    case 0x7f: emit_get_i32(b, src); b.u8(OP_F32_REINTERPRET_I32); b.u8(OP_F32_NEG); b.u8(OP_I32_REINTERPRET_F32); emit_set_i32(b, dst); break;
                    case 0x80: b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_F64_REINTERPRET_I64); b.u8(OP_F64_NEG); b.u8(OP_I64_REINTERPRET_F64); emit_set_prim(b, dst); break;
                    case 0x81: emit_get_i32(b, src); b.u8(OP_I64_EXTEND_I32_S); emit_set_prim(b, dst); break;
                    case 0x82: emit_get_i32(b, src); b.u8(OP_F32_CONVERT_I32_S); b.u8(OP_I32_REINTERPRET_F32); emit_set_i32(b, dst); break;
                    case 0x83: emit_get_i32(b, src); b.u8(OP_F64_CONVERT_I32_S); b.u8(OP_I64_REINTERPRET_F64); emit_set_prim(b, dst); break;
                    case 0x84: emit_get_i32(b, src); emit_set_i32(b, dst); break;
                    case 0x85: b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_F32_CONVERT_I64_S); b.u8(OP_I32_REINTERPRET_F32); emit_set_i32(b, dst); break;
                    case 0x86: b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_F64_CONVERT_I64_S); b.u8(OP_I64_REINTERPRET_F64); emit_set_prim(b, dst); break;
                    case 0x87: emit_get_i32(b, src); b.u8(OP_F32_REINTERPRET_I32); b.u8(OP_FC_PREFIX); b.u32(FC_I32_TRUNC_SAT_F32_S); emit_set_i32(b, dst); break;
                    case 0x88: emit_get_i32(b, src); b.u8(OP_F32_REINTERPRET_I32); b.u8(OP_FC_PREFIX); b.u32(FC_I64_TRUNC_SAT_F32_S); emit_set_prim(b, dst); break;
                    case 0x89: emit_get_i32(b, src); b.u8(OP_F32_REINTERPRET_I32); b.u8(OP_F64_PROMOTE_F32); b.u8(OP_I64_REINTERPRET_F64); emit_set_prim(b, dst); break;
                    case 0x8a: b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_F64_REINTERPRET_I64); b.u8(OP_FC_PREFIX); b.u32(FC_I32_TRUNC_SAT_F64_S); emit_set_i32(b, dst); break;
                    case 0x8b: b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_F64_REINTERPRET_I64); b.u8(OP_FC_PREFIX); b.u32(FC_I64_TRUNC_SAT_F64_S); emit_set_prim(b, dst); break;
                    case 0x8c: b.local_get(loc_num[reg_to_slot[src]]); b.u8(OP_F64_REINTERPRET_I64); b.u8(OP_F32_DEMOTE_F64); b.u8(OP_I32_REINTERPRET_F32); emit_set_i32(b, dst); break;
                    case 0x8d: emit_get_i32(b, src); b.i32_const(24); b.u8(OP_I32_SHL); b.i32_const(24); b.u8(OP_I32_SHR_S); emit_set_i32(b, dst); break;
                    case 0x8e: emit_get_i32(b, src); b.i32_const(0xffff); b.u8(OP_I32_AND); emit_set_i32(b, dst); break;
                    case 0x8f: emit_get_i32(b, src); b.i32_const(16); b.u8(OP_I32_SHL); b.i32_const(16); b.u8(OP_I32_SHR_S); emit_set_i32(b, dst); break;
                    }
                    break;
                }

                // --- binary 3-reg ---
                case 0x90: case 0x91: case 0x92: case 0x93: case 0x94: case 0x95: case 0x96: case 0x97:
                case 0x98: case 0x99: case 0x9a: case 0x9b: case 0x9c: case 0x9d: case 0x9e: case 0x9f:
                case 0xa0: case 0xa1: case 0xa2: case 0xa3: case 0xa4: case 0xa5: case 0xa6: case 0xa7:
                case 0xa8: case 0xa9: case 0xab: case 0xac: case 0xad: case 0xae: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t ra = insns[pc + 1] & 0xffu;
                    uint32_t rb = insns[pc + 1] >> 8;
                    emit_bin_op(b, static_cast<uint8_t>(op - 0x90u), dst, ra, rb, pc, idx_in_blk);
                    break;
                }

                // --- binary 2addr ---
                case 0xb0: case 0xb1: case 0xb2: case 0xb3: case 0xb4: case 0xb5: case 0xb6: case 0xb7:
                case 0xb8: case 0xb9: case 0xba: case 0xbb: case 0xbc: case 0xbd: case 0xbe: case 0xbf:
                case 0xc0: case 0xc1: case 0xc2: case 0xc3: case 0xc4: case 0xc5: case 0xc6: case 0xc7:
                case 0xc8: case 0xc9: case 0xcb: case 0xcc: case 0xcd: case 0xce: {
                    uint32_t dst = (w0 >> 8) & 0xfu;
                    uint32_t src = (w0 >> 12) & 0xfu;
                    emit_bin_op(b, static_cast<uint8_t>(op - 0xb0u), dst, dst, src, pc, idx_in_blk);
                    break;
                }

                // --- lit16 ---
                case 0xd0: case 0xd1: case 0xd2: case 0xd3: case 0xd4: case 0xd5: case 0xd6: case 0xd7: {
                    uint32_t dst = (w0 >> 8) & 0xfu;
                    uint32_t src = (w0 >> 12) & 0xfu;
                    int32_t lit = static_cast<int32_t>(static_cast<int16_t>(insns[pc + 1]));
                    emit_lit_op(b, static_cast<uint8_t>(op - 0xd0u), dst, src, lit, pc, idx_in_blk);
                    break;
                }

                // --- lit8 ---
                case 0xd8: case 0xd9: case 0xda: case 0xdb: case 0xdc: case 0xdd: case 0xde: case 0xdf:
                case 0xe0: case 0xe1: case 0xe2: {
                    uint32_t dst = (w0 >> 8) & 0xffu;
                    uint32_t src = insns[pc + 1] & 0xffu;
                    int32_t lit = static_cast<int32_t>(static_cast<int8_t>(insns[pc + 1] >> 8));
                    emit_lit_op(b, static_cast<uint8_t>(op - 0xd8u), dst, src, lit, pc, idx_in_blk);
                    break;
                }
                }

                pc += w;
                idx_in_blk++;
            }

            if (!terminated) {
                b.local_get(L_STEPS);
                b.i64_const(static_cast<int64_t>(blk.insn_count));
                b.u8(OP_I64_ADD);
                b.local_set(L_STEPS);
                // Fallthrough to blk.end_pc
                int next_blk = find_block(blk.end_pc);
                if (next_blk >= 0) {
                    b.i32_const(next_blk);
                    b.local_set(L_BLK);
                    b.br(dispatch_depth);
                } else {
                    uint32_t reason = (blk.end_pc < code_len && insn_width_if_supported(insns, code_len, blk.end_pc, num_regs) == 0)
                        ? WASMANY_DEX_EXIT_UNHANDLED
                        : WASMANY_DEX_EXIT_CONTINUE;
                    emit_exit(b, reason, blk.end_pc, 0);
                }
            }
        }

        b.u8(OP_END); // end $dispatch loop
        b.u8(OP_UNREACHABLE);
        b.u8(OP_END); // end function body

        b.patch_size(sz_body);
        b.patch_size(sz_code);

        return b.overflow ? 0 : b.len;
    }
};

} // namespace

extern "C" {

uint32_t wasmany_dalvik_dbt_compile(
    const WasmAnyDalvikState* st,
    uint32_t start_pc,
    uint8_t* out_wasm,
    uint32_t out_cap,
    uint32_t max_insns
) {
    if (!st || !out_wasm || out_cap < 256) return 0;
    const uint16_t* insns = reinterpret_cast<const uint16_t*>(static_cast<uintptr_t>(st->code_ptr));
    if (!insns || st->code_len == 0 || st->num_regs > WASMANY_DEX_MAX_REGS || start_pc >= st->code_len) {
        return 0;
    }
    if (max_insns == 0 || max_insns > 512) max_insns = 384;

    Compiler c;
    c.insns = insns;
    c.code_len = st->code_len;
    c.num_regs = st->num_regs;
    c.start_pc = start_pc;

    if (!c.discover_cfg(max_insns)) return 0;
    if (!c.collect_registers()) return 0;
    return c.emit_module(out_wasm, out_cap);
}

} // extern "C"
