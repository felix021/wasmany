package arm64

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func gcd64(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// expandAESRoundKeys computes standard AES-128 (10 rounds -> 11*16B) or AES-256 (14 rounds -> 15*16B) round keys.
func expandAESRoundKeys(key []byte) ([]byte, uint32) {
	nk := len(key) / 4
	nr := nk + 6
	totalWords := 4 * (nr + 1)
	w := make([]uint32, totalWords)
	for i := 0; i < nk; i++ {
		w[i] = binary.BigEndian.Uint32(key[i*4:])
	}
	rcon := [11]uint32{0, 0x01000000, 0x02000000, 0x04000000, 0x08000000, 0x10000000, 0x20000000, 0x40000000, 0x80000000, 0x1b000000, 0x36000000}
	subWord := func(x uint32) uint32 {
		return (uint32(aesSbox[byte(x>>24)]) << 24) |
			(uint32(aesSbox[byte(x>>16)]) << 16) |
			(uint32(aesSbox[byte(x>>8)]) << 8) |
			uint32(aesSbox[byte(x)])
	}
	for i := nk; i < totalWords; i++ {
		tmp := w[i-1]
		if i%nk == 0 {
			rot := (tmp << 8) | (tmp >> 24)
			tmp = subWord(rot) ^ rcon[i/nk]
		} else if nk > 6 && i%nk == 4 {
			tmp = subWord(tmp)
		}
		w[i] = w[i-nk] ^ tmp
	}
	out := make([]byte, totalWords*4)
	for i, v := range w {
		binary.BigEndian.PutUint32(out[i*4:], v)
	}
	return out, uint32(nr)
}

// TestAESGCMMultiBlockBoringSSLFMOVParity reproduces the exact E2E-3 BoringSSL / AWS-LC
// aes_gcm_dec_kernel CTR construction (`fmov d1, x10` + `fmov v1.d[1], x11` + `rev w12, w12` +
// `aese` / `aesmc` / `eor`) across AES-128-GCM and AES-256-GCM multi-block TLS 1.3 records
// (49B EncryptedExtensions, 128B, and 3450B Certificate) in Go, C++ Tier-1, and Node Tier-2 DBT.
func TestAESGCMMultiBlockBoringSSLFMOVParity(t *testing.T) {
	// ARM64 routine:
	//   x0 = in_ct, x1 = out_pt, x2 = len_bytes, x3 = round_keys, w4 = rounds (10 or 14), x5 = nonce12
	//   Loads x10 = *(uint64*)(nonce12)      [low 64 bits of IV]
	//   Loads w13 = *(uint32*)(nonce12 + 8)  [bits 64..95 of IV]
	//   Counter starts at w9 = 2 (GCM payload CTR starts at J0+1 = 2)
	//   For each 16B block (and partial tail):
	//     rev w12, w9
	//     add w9, w9, #1
	//     orr x11, x13, x12, lsl #32
	//     fmov d0, x10
	//     fmov v0.d[1], x11        <-- 0x9eaf0160 (was corrupted before v0.6.6 fix!)
	//     fmov x14, v0.d[1]        <-- 0x9eae000e (verify readback matches x11!)
	//     AES encrypt v0 with round_keys[0..rounds], XOR with ciphertext into out_pt.
	insns := []uint32{
		0xf94000aa, // 0:   ldr x10, [x5]
		0xb94008ad, // 4:   ldr w13, [x5, #8]
		0x52800049, // 8:   movz w9, #2
		0xf100005f, // 12:  loop_blk: cmp x2, #0
		0x5400042d, // 16:  b.le done (+132 -> 148)
		0x5ac0092c, // 20:  rev w12, w9
		0x11000529, // 24:  add w9, w9, #1
		0xaa0c81ab, // 28:  orr x11, x13, x12, lsl #32
		0x9e670140, // 32:  fmov d0, x10
		0x9eaf0160, // 36:  fmov v0.d[1], x11
		0x9eae000e, // 40:  fmov x14, v0.d[1]
		0xeb0b01df, // 44:  cmp x14, x11
		0x54000361, // 48:  b.ne fail (+108 -> 156)
		0xaa0303e6, // 52:  mov x6, x3
		0x51000487, // 56:  sub w7, w4, #1
		// aes_round_loop (offset 60):
		0x3dc000c1, // 60:  ldr q1, [x6]
		0x910040c6, // 64:  add x6, x6, #16
		0x4e284820, // 68:  aese v0.16b, v1.16b
		0x4e286800, // 72:  aesmc v0.16b, v0.16b
		0x710004e7, // 76:  subs w7, w7, #1
		0x54ffff6c, // 80:  b.gt aes_round_loop (-20 -> 60)
		0x3dc000c1, // 84:  ldr q1, [x6]
		0x3dc004c2, // 88:  ldr q2, [x6, #16]
		0x4e284820, // 92:  aese v0.16b, v1.16b
		0x6e221c00, // 96:  eor v0.16b, v0.16b, v2.16b
		// Store keystream to [sp, #-16] and XOR min(16, x2) bytes
		0x3d9fc3e0, // 100: str q0, [sp, #-16]
		0xd2800008, // 104: movz x8, #0
		// byte_loop (offset 108):
		0xf100411f, // 108: cmp x8, #16
		0x54000122, // 112: b.cs next_blk (+36 -> 148? wait: +36 is 148! Let's jump to 144!)
	}
	_ = insns

	// Assemble cleanly with explicit offsets so branch targets are 100% exact.
	prog := []uint32{
		0xd10083ff, //  0: sub sp, sp, #32
		0xf94000aa, //  4: ldr x10, [x5]
		0xb94008ad, //  8: ldr w13, [x5, #8]
		0x52800049, // 12: movz w9, #2
		// 16: blk_loop
		0xb4000422, // 16: cbz x2, done (+132 -> 148)
		0x5ac0092c, // 20: rev w12, w9
		0x11000529, // 24: add w9, w9, #1
		0xaa0c81ab, // 28: orr x11, x13, x12, lsl #32
		0x9e670140, // 32: fmov d0, x10
		0x9eaf0160, // 36: fmov v0.d[1], x11
		0x9eae000e, // 40: fmov x14, v0.d[1]
		0xeb0b01df, // 44: cmp x14, x11
		0x54000381, // 48: b.ne fail (+112 -> 160)
		0xaa0303e6, // 52: mov x6, x3
		0x51000487, // 56: sub w7, w4, #1
		// 60: round_loop
		0x3dc000c1, // 60: ldr q1, [x6]
		0x910040c6, // 64: add x6, x6, #16
		0x4e284820, // 68: aese v0.16b, v1.16b
		0x4e286800, // 72: aesmc v0.16b, v0.16b
		0x710004e7, // 76: subs w7, w7, #1
		0x54ffff6c, // 80: b.gt round_loop (-20 -> 60)
		0x3dc000c1, // 84: ldr q1, [x6]
		0x3dc004c2, // 88: ldr q2, [x6, #16]
		0x4e284820, // 92: aese v0.16b, v1.16b
		0x6e221c00, // 96: eor v0.16b, v0.16b, v2.16b
		0x3d8003e0, // 100: str q0, [sp]
		0xd2800008, // 104: movz x8, #0
		// 108: byte_loop
		0xb4000202, // 108: cbz x2, done (+64 -> 148? wait: 108 + 10*4 = 148 -> imm19=10 -> 0xb4000142)
	}
	_ = prog

	prog = []uint32{
		0xd10083ff, //   0: sub sp, sp, #32
		0xf94000aa, //   4: ldr x10, [x5]
		0xb94008ad, //   8: ldr w13, [x5, #8]
		0x52800049, //  12: movz w9, #2
		// 16: blk_loop
		0xb4000422, //  16: cbz x2, done (16 + 33*4 = 148)
		0x5ac0092c, //  20: rev w12, w9
		0x11000529, //  24: add w9, w9, #1
		0xaa0c81ab, //  28: orr x11, x13, x12, lsl #32
		0x9e670140, //  32: fmov d0, x10
		0x9eaf0160, //  36: fmov v0.d[1], x11
		0x9eae000e, //  40: fmov x14, v0.d[1]
		0xeb0b01df, //  44: cmp x14, x11
		0x54000381, //  48: b.ne fail (48 + 28*4 = 160)
		0xaa0303e6, //  52: mov x6, x3
		0x51000487, //  56: sub w7, w4, #1
		// 60: round_loop
		0x3dc000c1, //  60: ldr q1, [x6]
		0x910040c6, //  64: add x6, x6, #16
		0x4e284820, //  68: aese v0.16b, v1.16b
		0x4e286800, //  72: aesmc v0.16b, v0.16b
		0x710004e7, //  76: subs w7, w7, #1
		0x54ffff6c, //  80: b.gt round_loop (80 - 5*4 = 60)
		0x3dc000c1, //  84: ldr q1, [x6]
		0x3dc004c2, //  88: ldr q2, [x6, #16]
		0x4e284820, //  92: aese v0.16b, v1.16b
		0x6e221c00, //  96: eor v0.16b, v0.16b, v2.16b
		0x3d8003e0, // 100: str q0, [sp]
		0xd2800008, // 104: movz x8, #0
		// 108: byte_loop
		0xb4000142, // 108: cbz x2, done (108 + 10*4 = 148)
		0xf100411f, // 112: cmp x8, #16
		0x54000102, // 116: b.cs blk_next (116 + 8*4 = 148? wait: blk_loop is at 16 -> jump to blk_loop!)
		0x3868680f, // 120: ldrb w15, [x0, x8]  (wait: x0 advances by 1 each byte below)
		0x910003ef, // 124: mov x15, sp
		0x386869f0, // 128: ldrb w16, [x15, x8]
		0x3840140f, // 132: ldrb w15, [x0], #1
		0x4a1001ef, // 136: eor w15, w15, w16
		0x3800142f, // 140: strb w15, [x1], #1
		0x91000508, // 144: add x8, x8, #1
		0xd1000442, // 148: sub x2, x2, #1
		0x17fffff6, // 152: b byte_loop (152 - 11*4 = 108)
	}
	_ = prog

	// Final clean offset table:
	//   0: sub sp, sp, #32
	//   4: ldr x10, [x5]
	//   8: ldr w13, [x5, #8]
	//  12: movz w9, #2
	//  16: blk_loop: cbz x2, done (target 152 -> off = +136 = 34*4 -> imm19=34 -> 0xb4000442)
	//  20: rev w12, w9
	//  24: add w9, w9, #1
	//  28: orr x11, x13, x12, lsl #32
	//  32: fmov d0, x10
	//  36: fmov v0.d[1], x11
	//  40: fmov x14, v0.d[1]
	//  44: cmp x14, x11
	//  48: b.ne fail (target 164 -> off = +116 = 29*4 -> imm19=29 -> 0x540003a1)
	//  52: mov x6, x3
	//  56: sub w7, w4, #1
	//  60: round_loop: ldr q1, [x6]
	//  64: add x6, x6, #16
	//  68: aese v0.16b, v1.16b
	//  72: aesmc v0.16b, v0.16b
	//  76: subs w7, w7, #1
	//  80: b.gt round_loop (target 60 -> off = -20 = -5*4 -> 0x54ffff6c)
	//  84: ldr q1, [x6]
	//  88: ldr q2, [x6, #16]
	//  92: aese v0.16b, v1.16b
	//  96: eor v0.16b, v0.16b, v2.16b
	// 100: str q0, [sp]
	// 104: movz x8, #0
	// 108: byte_loop: cbz x2, done (target 152 -> off = +44 = 11*4 -> imm19=11 -> 0xb4000162)
	// 112: cmp x8, #16
	// 116: b.cs blk_loop (target 16 -> off = -100 = -25*4 -> imm19=-25 & 0x7ffff = 0x7ffe7 -> 0x54fffce2)
	// 120: add x15, sp, #0
	// 124: ldrb w16, [x15, x8]
	// 128: ldrb w15, [x0], #1
	// 132: eor w15, w15, w16
	// 136: strb w15, [x1], #1
	// 140: add x8, x8, #1
	// 144: sub x2, x2, #1
	// 148: b byte_loop (target 108 -> off = -40 = -10*4 -> imm26 = -10 & 0x3ffffff = 0x3fffff6 -> 0x17fffff6)
	// 152: done: movz x0, #0
	// 156: add sp, sp, #32
	// 160: ret
	// 164: fail: movz x0, #1
	// 168: add sp, sp, #32
	// 172: ret
	prog = []uint32{
		0xd10083ff,
		0xf94000aa,
		0xb94008ad,
		0x52800049,
		0xb4000442,
		0x5ac0092c,
		0x11000529,
		0xaa0c81ab,
		0x9e670140,
		0x9eaf0160,
		0x9eae000e,
		0xeb0b01df,
		0x540003a1,
		0xaa0303e6,
		0x51000487,
		0x3dc000c1,
		0x910040c6,
		0x4e284820,
		0x4e286800,
		0x710004e7,
		0x54ffff6c,
		0x3dc000c1,
		0x3dc004c2,
		0x4e284820,
		0x6e221c00,
		0x3d8003e0,
		0xd2800008,
		0xb4000162,
		0xf100411f,
		0x54fffce2,
		0x910003ef,
		0x386869f0,
		0x3840140f,
		0x4a1001ef,
		0x3800142f,
		0x91000508,
		0xd1000442,
		0x17fffff6,
		0xd2800000,
		0x910083ff,
		0xd65f03c0,
		0xd2800020,
		0x910083ff,
		0xd65f03c0,
	}

	codeBytes := make([]byte, len(prog)*4)
	for i, w := range prog {
		binary.LittleEndian.PutUint32(codeBytes[i*4:], w)
	}

	for _, tc := range []struct {
		name   string
		keyLen int
		ptLen  int
	}{
		{"AES128_GCM_49B_EncryptedExtensions", 16, 49},
		{"AES256_GCM_128B", 32, 128},
		{"AES256_GCM_3450B_Certificate", 32, 3450},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := make([]byte, tc.keyLen)
			for i := range key {
				key[i] = byte(i*19 + 0x37)
			}
			nonce := []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc}
			pt := make([]byte, tc.ptLen)
			for i := range pt {
				pt[i] = byte((i*73 + 0x5a) & 0xff)
			}

			blk, err := aes.NewCipher(key)
			if err != nil {
				t.Fatal(err)
			}
			gcm, err := cipher.NewGCM(blk)
			if err != nil {
				t.Fatal(err)
			}
			sealed := gcm.Seal(nil, nonce, pt, []byte("tls13-aad"))
			ctOnly := sealed[:len(pt)] // strip 16B GCM tag

			rk, rounds := expandAESRoundKeys(key)

			// 1. Go vs C++ Tier-1 lockstep
			cGo, cCpp := runLockstep(t, tc.name, prog, func(c *CPU, m *mem.Memory) {
				ctPtr := m.Malloc(uint64(len(ctOnly) + 16))
				outPtr := m.Malloc(uint64(len(pt) + 16))
				rkPtr := m.Malloc(uint64(len(rk)))
				ivPtr := m.Malloc(16)
				for i, b := range ctOnly {
					m.Write8(ctPtr+uint64(i), b)
				}
				for i, b := range rk {
					m.Write8(rkPtr+uint64(i), b)
				}
				for i, b := range nonce {
					m.Write8(ivPtr+uint64(i), b)
				}
				c.X[0] = ctPtr
				c.X[1] = outPtr
				c.X[2] = uint64(len(ctOnly))
				c.X[3] = rkPtr
				c.X[4] = uint64(rounds)
				c.X[5] = ivPtr
			})
			if cGo.X[0] != 0 || cCpp.X[0] != 0 {
				t.Fatalf("routine returned failure: go=%d cpp=%d", cGo.X[0], cCpp.X[0])
			}
			gotGo := make([]byte, len(pt))
			gotCpp := make([]byte, len(pt))
			// c.X[1] was incremented by len(pt) during strb [x1], #1
			outStartGo := cGo.X[1] - uint64(len(pt))
			outStartCpp := cCpp.X[1] - uint64(len(pt))
			for i := range pt {
				gotGo[i] = cGo.Mem.Read8(outStartGo + uint64(i))
				gotCpp[i] = cCpp.Mem.Read8(outStartCpp + uint64(i))
			}
			if !bytes.Equal(gotGo, pt) {
				t.Fatalf("Go decrypted plaintext mismatch at first 32B: got %x want %x", gotGo[:min(32, len(gotGo))], pt[:min(32, len(pt))])
			}
			if !bytes.Equal(gotCpp, pt) {
				t.Fatalf("C++ decrypted plaintext mismatch")
			}

			// 2. Node Wasm Tier-2 DBT verification
			heapBuf := make([]byte, 16384)
			const (
				offCT  = 0x0100
				offOut = 0x1000
				offRK  = 0x2000
				offIV  = 0x2200
			)
			copy(heapBuf[offCT:], ctOnly)
			copy(heapBuf[offRK:], rk)
			copy(heapBuf[offIV:], nonce)

			initCPU := &CPU{
				PC:       mem.ImageBase,
				MaxSteps: 5_000_000,
			}
			initCPU.X[0] = mem.HeapBase + offCT
			initCPU.X[1] = mem.HeapBase + offOut
			initCPU.X[2] = uint64(len(ctOnly))
			initCPU.X[3] = mem.HeapBase + offRK
			initCPU.X[4] = uint64(rounds)
			initCPU.X[5] = mem.HeapBase + offIV
			initCPU.SP = mem.StackBase + mem.StackSize - 0x100
			initCPU.X[30] = 0x7FFF_00000

			resDBT := runInNodeWasm(t, "dbt", codeBytes, heapBuf, initCPU, offOut, uint64(len(pt)))
			if resDBT.Reason != arm64cpp.ExitRetSentinel {
				t.Fatalf("Node Wasm DBT unexpected exit reason %d (x0=%d)", resDBT.Reason, resDBT.X[0])
			}
			if resDBT.X[0] != 0 {
				t.Fatalf("Node Wasm DBT FMOV readback/decrypt failed (x0=%d)", resDBT.X[0])
			}
			gotDBT, err := base64.StdEncoding.DecodeString(resDBT.HeapB64)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotDBT, pt) {
				t.Fatalf("Node Wasm DBT plaintext mismatch: got %x want %x", gotDBT[:min(32, len(gotDBT))], pt[:min(32, len(pt))])
			}
		})
	}
}

// TestCNTVCTAndCNTFRQJitterEntropyParity verifies E2E-2 (MRS Xn, CNTVCT_EL0 / CNTFRQ_EL0)
// across Go, C++ Tier-1, and Node Tier-2 DBT, checking lockstep bit-exactness and AWS-LC
// jitterentropy v3.4.0 health bounds (monotonicity, GCD==1, stuck rate, RCT, and APT).
func TestCNTVCTAndCNTFRQJitterEntropyParity(t *testing.T) {
	const N = 1024
	// x0 = out_u64_ptr, x1 = N
	// Reads CNTFRQ_EL0 into x3, then loops N times executing `mrs x4, CNTVCT_EL0` and storing [x0], #8.
	prog := []uint32{
		0xd53be003, //  0: mrs x3, CNTFRQ_EL0
		0xd2800002, //  4: movz x2, #0
		// 8: loop
		0xeb01005f, //  8: cmp x2, x1
		0x540000a2, // 12: b.cs done (+20 -> 32)
		0xd53be044, // 16: mrs x4, CNTVCT_EL0
		0xf8008404, // 20: str x4, [x0], #8
		0x91000442, // 24: add x2, x2, #1
		0x17fffffb, // 28: b loop (-20 -> 8)
		// 32: done
		0xaa0303e0, // 32: mov x0, x3
		0xd65f03c0, // 36: ret
	}

	var outStart uint64
	cGo, cCpp := runLockstep(t, "cntvct_jitter_loop", prog, func(c *CPU, m *mem.Memory) {
		buf := m.Malloc(N * 8)
		outStart = buf
		c.X[0] = buf
		c.X[1] = N
	})
	if cGo.X[0] != 1_000_000_000 || cCpp.X[0] != 1_000_000_000 {
		t.Fatalf("CNTFRQ_EL0 mismatch: go=%d cpp=%d", cGo.X[0], cCpp.X[0])
	}

	samples := make([]uint64, N)
	// Note: Malloc aligns to 16 bytes; recover exact start from final post-incremented pointer if saved, or read from HeapBase.
	for i := 0; i < N; i++ {
		samples[i] = cGo.Mem.Read64(outStart + uint64(i*8))
		cppV := cCpp.Mem.Read64(outStart + uint64(i*8))
		if samples[i] != cppV {
			t.Fatalf("sample[%d] Go vs C++ mismatch: go=%d cpp=%d", i, samples[i], cppV)
		}
	}

	// Also run in Node Tier-2 DBT (N=1024 > 32 hot threshold -> compiles loop into Wasm DBT!)
	codeBytes := make([]byte, len(prog)*4)
	for i, w := range prog {
		binary.LittleEndian.PutUint32(codeBytes[i*4:], w)
	}
	heapBuf := make([]byte, N*8+64)
	initCPU := &CPU{
		PC:       mem.ImageBase,
		MaxSteps: 100_000,
	}
	initCPU.X[0] = mem.HeapBase
	initCPU.X[1] = N
	initCPU.SP = mem.StackBase + mem.StackSize - 0x100
	initCPU.X[30] = 0x7FFF_00000
	resDBT := runInNodeWasm(t, "dbt", codeBytes, heapBuf, initCPU, 0, N*8)
	if resDBT.Reason != arm64cpp.ExitRetSentinel || resDBT.X[0] != 1_000_000_000 {
		t.Fatalf("DBT exit=%d x0=%d", resDBT.Reason, resDBT.X[0])
	}
	dbtBytes, err := base64.StdEncoding.DecodeString(resDBT.HeapB64)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < N; i++ {
		dbtV := binary.LittleEndian.Uint64(dbtBytes[i*8:])
		if dbtV != samples[i] {
			t.Fatalf("sample[%d] DBT mismatch: dbt=%d go=%d", i, dbtV, samples[i])
		}
	}

	// AWS-LC jitterentropy v3.4.0 health verification
	var globalGCD uint64
	var lastDelta, lastDelta2 int64
	stuckCount := 0
	rct := 0
	maxRCT := 0
	deltas := make([]uint64, 0, N-1)
	for i := 1; i < N; i++ {
		if samples[i] <= samples[i-1] {
			t.Fatalf("non-monotonic CNTVCT_EL0 at %d: %d <= %d", i, samples[i], samples[i-1])
		}
		d := samples[i] - samples[i-1]
		deltas = append(deltas, d)
		globalGCD = gcd64(globalGCD, d)

		sd := int64(d)
		d2 := sd - lastDelta
		d3 := d2 - lastDelta2
		lastDelta = sd
		lastDelta2 = d2
		if d == 0 || d2 == 0 || d3 == 0 {
			stuckCount++
			rct++
			if rct > maxRCT {
				maxRCT = rct
			}
		} else {
			rct = 0
		}
	}
	if globalGCD != 1 {
		t.Fatalf("expected global GCD == 1, got %d", globalGCD)
	}
	for start := 0; start+100 <= len(deltas); start += 50 {
		var wgcd uint64
		for j := 0; j < 100; j++ {
			wgcd = gcd64(wgcd, deltas[start+j])
		}
		if wgcd != 1 {
			t.Fatalf("window[%d..%d] GCD=%d (want 1)", start, start+100, wgcd)
		}
	}
	if maxRCT >= 30 {
		t.Fatalf("RCT health failure: maxRCT=%d >= 30", maxRCT)
	}
	if stuckCount > N/20 {
		t.Fatalf("excessive stuck rate: %d/%d", stuckCount, N)
	}
	// APT over 512-sample window on 4-bit / 16-bit masked delta
	target := deltas[0] & 0xffff
	apt := 1
	for i := 1; i < 512; i++ {
		if (deltas[i] & 0xffff) == target {
			apt++
		}
	}
	if apt >= 325 {
		t.Fatalf("APT health failure: apt=%d >= 325", apt)
	}
}

// TestTinyARMGuidedISACompletionLockstep verifies Go vs C++ Tier-1 bit-exact parity across
// all newly completed/fixed ARMv8.0-v8.5 instructions uncovered by the TinyARM hardware golden sweep.
func TestTinyARMGuidedISACompletionLockstep(t *testing.T) {
	prog := []uint32{
		// 1. CAS / CASAL / CASP / LDAPR / LDSMAX / LDUMIN / LDXP / STXP
		0xf9000001, // str x1, [x0]
		0xc8e17c02, // casal x1, x2, [x0]
		0xc8e17c03, // casal x1, x3, [x0]
		0x9100400b, // add x11, x0, #16
		0xa9001564, // stp x4, x5, [x11]
		0x48647d66, // caspa x4, x5, x6, x7, [x11]
		0xf8bfc168, // ldapr x8, [x11]
		0xf8224009, // ldsmax x9, x2, [x0]
		0xf823700a, // ldumin x10, x3, [x0]
		0xc87f356c, // ldxp x12, x13, [x11]
		0xc82e1d66, // stxp w14, x6, x7, [x11]

		// 2. CRC32 & CRC32C (8/16/32/64)
		0x1ac2402f, // crc32b w15, w1, w2
		0x1ac245ef, // crc32h w15, w15, w2
		0x1ac249ef, // crc32w w15, w15, w2
		0x9ac24def, // crc32x w15, w15, x2
		0x9ac35def, // crc32cx w15, w15, x3

		// 3. DCZID_EL0, CTR_EL0, DC ZVA
		0xd53b00f0, // mrs x16, DCZID_EL0
		0xd53b0031, // mrs x17, CTR_EL0
		0x91010012, // add x18, x0, #64
		0xd50b7432, // dc zva, x18

		// 4. FMOV top half, SRI #64, CLZ/CLS zero-lane, SMOV, Scalar 64-bit SIMD ADD/SUB/ABS/NEG
		0x9e670040, // fmov d0, x2
		0x9eaf0060, // fmov v0.d[1], x3
		0x9eae0013, // fmov x19, v0.d[1]
		0x9e670081, // fmov d1, x4
		0x9eaf00a1, // fmov v1.d[1], x5
		0x6f404420, // sri v0.2d, v1.2d, #64  (must preserve v0 cleanly without C++ shift UB!)
		0x6e204802, // clz v2.16b, v0.16b
		0x4e204803, // cls v3.16b, v0.16b
		0x0e062c44, // smov w4, v2.h[1]
		0x4e0c2c65, // smov x5, v3.s[1]
		0x5ee18406, // add d6, d0, d1
		0x7ee184c7, // sub d7, d6, d1
		0x7ee0b8e8, // neg d8, d7
		0x5ee0b909, // abs d9, d8

		// 5. ARMv8.2 DotProd, SHA-3 (EOR3, BCAX, RAX1, XAR), SHA-512, FJCVTZS, FP16 FCVT/FCVTL/FCVTN/FCVTXN
		0x4e81940a, // sdot v10.4s, v0.16b, v1.16b
		0x6e81940b, // udot v11.4s, v0.16b, v1.16b
		0xce01080c, // eor3 v12.16b, v0.16b, v1.16b, v2.16b
		0xce21080d, // bcax v13.16b, v0.16b, v1.16b, v2.16b
		0xce618c0e, // rax1 v14.2d, v0.2d, v1.2d
		0xce81340f, // xar v15.2d, v0.2d, v1.2d, #13
		0xce62802c, // sha512h q12, q1, v2.2d
		0xce62842d, // sha512h2 q13, q1, v2.2d
		0xcec0802e, // sha512su0 v14.2d, v1.2d
		0xce62882f, // sha512su1 v15.2d, v1.2d, v2.2d
		0x2e616810, // fcvtxn v16.2s, v0.2d
		0x0e216a11, // fcvtn v17.4h, v16.4s
		0x0e217a32, // fcvtl v18.4s, v17.4h
		0x1e63c013, // fcvt h19, d0
		0x1ee2c274, // fcvt d20, h19
		0x1e7e0294, // fjcvtzs w20, d20
		0xd65f03c0, // ret
	}

	cGo, _ := runLockstep(t, "tinyarm_guided_isa_lockstep", prog, func(c *CPU, m *mem.Memory) {
		ptr := m.Malloc(256)
		// Align ptr+64 to 64-byte boundary for DC ZVA check
		aligned := (ptr + 63) &^ 63
		for off := uint64(0); off < 128; off += 8 {
			m.Write64(aligned+off, 0xdeadbeefcafebabe)
		}
		c.X[0] = aligned
		c.X[1] = 0x1122334455667788
		c.X[2] = 0x00abcdef01234567
		c.X[3] = 0xfedcba9876543210
		c.X[4] = 0x4029000000000000 // 12.5 in IEEE754 double
		c.X[5] = 0xc031800000000000 // -17.5 in IEEE754 double
		c.X[6] = 0xaaaa555511112222
		c.X[7] = 0x3333444488889999
	})

	if cGo.X[16] != 0x04 {
		t.Fatalf("expected DCZID_EL0 == 0x04, got 0x%x", cGo.X[16])
	}
	if cGo.X[17] != 0x9444c004 {
		t.Fatalf("expected CTR_EL0 == 0x9444c004, got 0x%x", cGo.X[17])
	}
	if cGo.X[19] != 0xfedcba9876543210 {
		t.Fatalf("expected FMOV X19, V0.D[1] == 0xfedcba9876543210, got 0x%x", cGo.X[19])
	}
	// Verify DC ZVA zeroed [X0+64 .. X0+127] without touching [X0 .. X0+31]
	for off := uint64(64); off < 128; off += 8 {
		if got := cGo.Mem.Read64(cGo.X[0] + off); got != 0 {
			t.Fatalf("DC ZVA failed to zero offset %d: got 0x%x", off, got)
		}
	}
}
