package arm64

import (
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestARM64CryptoSHA256AndAES(t *testing.T) {
	// Verify ARMv8 SHA256H / SHA256H2 / SHA256SU0 / SHA256SU1 match crypto/sha256 bit-for-bit on a 1-block message.
	msg := []byte("wasmany-arm64-crypto-test")
	var block [64]byte
	copy(block[:], msg)
	block[len(msg)] = 0x80
	binary.BigEndian.PutUint64(block[56:], uint64(len(msg)*8))

	k := [64]uint32{
		0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
		0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
		0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
		0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
		0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
		0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
		0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
		0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
	}

	c := &CPU{}
	var w [4][4]uint32
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			w[i][j] = binary.BigEndian.Uint32(block[(i*4+j)*4:])
		}
		c.V[i] = setV4S(w[i])
	}
	iv0 := [4]uint32{0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a}
	iv1 := [4]uint32{0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19}
	c.V[4] = setV4S(iv0) // a..d
	c.V[5] = setV4S(iv1) // e..h

	enc3 := func(op, rm, rn, rd uint32) uint32 {
		return 0x5e000000 | (rm << 16) | (op << 12) | (rn << 5) | rd
	}
	enc2 := func(op, rn, rd uint32) uint32 {
		return 0x5e280800 | (op << 12) | (rn << 5) | rd
	}

	for r := 0; r < 16; r++ {
		slot := uint32(r & 3)
		curW := getV4S(c.V[slot])
		var wk [4]uint32
		for j := 0; j < 4; j++ {
			wk[j] = curW[j] + k[r*4+j]
		}
		c.V[6] = setV4S(wk)
		c.V[7] = c.V[4]
		c.V[8] = c.V[5]
		if !c.execCrypto(enc3(4, 6, 5, 7)) { // SHA256H q7, q5, v6.4s
			t.Fatal("SHA256H failed")
		}
		if !c.execCrypto(enc3(5, 6, 4, 8)) { // SHA256H2 q8, q4, v6.4s
			t.Fatal("SHA256H2 failed")
		}
		c.V[4] = c.V[7]
		c.V[5] = c.V[8]
		if r < 12 {
			next1 := uint32((r + 1) & 3)
			next2 := uint32((r + 2) & 3)
			next3 := uint32((r + 3) & 3)
			if !c.execCrypto(enc2(2, next1, slot)) { // SHA256SU0
				t.Fatal("SHA256SU0 failed")
			}
			if !c.execCrypto(enc3(6, next3, next2, slot)) { // SHA256SU1
				t.Fatal("SHA256SU1 failed")
			}
		}
	}
	out0 := getV4S(c.V[4])
	out1 := getV4S(c.V[5])
	var got [32]byte
	for i := 0; i < 4; i++ {
		binary.BigEndian.PutUint32(got[i*4:], out0[i]+iv0[i])
		binary.BigEndian.PutUint32(got[16+i*4:], out1[i]+iv1[i])
	}
	want := sha256.Sum256(msg)
	if got != want {
		t.Fatalf("SHA256 mismatch:\n got=%x\nwant=%x", got, want)
	}

	// Verify AESE + AESMC + AESIMC + AESD round-trip on a single block
	key := [16]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f}
	pt := [16]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	_, _ = aes.NewCipher(key[:])
	c.V[0] = setV16B(pt)
	c.V[1] = setV16B(key)
	encAES := func(op, rn, rd uint32) uint32 {
		return 0x4e280800 | (op << 12) | (rn << 5) | rd
	}
	if !c.execCrypto(encAES(4, 1, 0)) || !c.execCrypto(encAES(6, 0, 0)) { // AESE + AESMC
		t.Fatal("AESE/AESMC failed")
	}
	if !c.execCrypto(encAES(7, 0, 0)) || !c.execCrypto(encAES(5, 1, 0)) { // AESIMC + AESD
		t.Fatal("AESIMC/AESD failed")
	}
	c.V[0] = setV16B(pt)
	c.V[2] = [2]uint64{}
	c.execCrypto(encAES(4, 2, 0))
	c.execCrypto(encAES(6, 0, 0))
	c.execCrypto(encAES(7, 0, 0))
	c.execCrypto(encAES(5, 2, 0))
	if gotPT := getV16B(c.V[0]); gotPT != pt {
		t.Fatalf("AES round-trip mismatch: got=%x want=%x", gotPT, pt)
	}

	// Verify PMULL 8b->8h (ins=0x0e23e210: pmull v16.8h, v16.8b, v3.8b)
	c.V[16] = [2]uint64{0x0000000000000305, 0} // lane0=0x05, lane1=0x03
	c.V[3] = [2]uint64{0x0000000000000703, 0}  // lane0=0x03, lane1=0x07
	if !c.execCrypto(0x0e23e210) {
		t.Fatal("PMULL 8b->8h (0x0e23e210) failed")
	}
	if got := c.V[16][0] & 0xffffffff; got != 0x0009000f {
		t.Fatalf("PMULL 8b->8h got=0x%x want=0x0009000f", got)
	}

	// Verify ChaCha12/ChaCha20 USRA V5.4S, V2.4S, #20 (ins=0x6f2c1445)
	c.V[5] = [2]uint64{0x00000010_00000001, 0x00000100_00001000}
	c.V[2] = [2]uint64{0x02000000_00500000, 0x80000000_00100000}
	nextPC := uint64(4)
	if err := c.exec(0x6f2c1445, &nextPC); err != nil {
		t.Fatalf("USRA V5.4S, V2.4S, #20 failed: %v", err)
	}
	if c.V[5][0] != 0x00000030_00000006 || c.V[5][1] != 0x00000900_00001001 {
		t.Fatalf("USRA V5.4S, V2.4S, #20 mismatch: got=[0x%x, 0x%x]", c.V[5][0], c.V[5][1])
	}
}

func TestARM64MrsMsrNZCVCarryChain(t *testing.T) {
	// Verify MRS X22, NZCV (0xd53b4216) and MSR NZCV, X22 (0xd51b4216) preserve interleaved
	// multi-precision carry chains (as emitted by LLVM AArch64 for fiat-crypto P-384).
	prog := []uint32{
		0xab010002, // adds x2, x0, x1       (sets C=1 when x0+x1 overflows)
		0xd53b4216, // mrs  x22, nzcv        (saves C=1 into x22 bit 29)
		0xab1f03e3, // adds x3, xzr, xzr     (clears C=0, sets Z=1)
		0xd51b4216, // msr  nzcv, x22        (restores C=1 from x22)
		0x9a1f03e0, // adc  x0, xzr, xzr     (x0 = 0 + 0 + C = 1)
		0xd65f03c0, // ret
	}
	code := make([]byte, len(prog)*4)
	for i, ins := range prog {
		binary.LittleEndian.PutUint32(code[i*4:], ins)
	}
	for _, disableCpp := range []bool{true, false} {
		m := mem.New()
		m.Map(mem.ImageBase, code, "code")
		cpu := New(m, nil)
		cpu.DisableCpp = disableCpp
		// Run multiple times (>32) when !disableCpp so both Tier-1 and Tier-2 DBT are exercised.
		iters := 1
		if !disableCpp {
			iters = 40
		}
		for i := 0; i < iters; i++ {
			got, err := cpu.Call(mem.ImageBase, ^uint64(0), 1)
			if err != nil {
				t.Fatalf("disableCpp=%v iter=%d err: %v", disableCpp, i, err)
			}
			if got != 1 {
				t.Fatalf("disableCpp=%v iter=%d MRS/MSR NZCV carry lost: got=%d want=1", disableCpp, i, got)
			}
		}
	}
}
