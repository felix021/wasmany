package arm64

import "testing"

// Guest binaries hit ARMv8-A scalar NEON shift-by-immediate encodings (bit30=1, bit28=1,
// immh=1xxx -> esize=64) in crypto paths. Per ARMv8-A, scalar SIMD shift-by-immediate
// operates on the 64-bit D register and zero-extends the result to 128 bits (V[rd][1]=0).
func TestScalarShiftByImmediate(t *testing.T) {
	c := &CPU{}
	// 0x5f785508: shl d8, d8, #56 (scalar form: Q=1, U=0, bit28=1, immh=1111 -> esize=64, lsh=56).
	c.V[8] = [2]uint64{0x00000000000000ff, 0xaabbccddeeff0011}
	if err := c.execFPSIMD(0x5f785508); err != nil {
		t.Fatalf("scalar SHL rejected: %v", err)
	}
	if want := uint64(0xff) << 56; c.V[8][0] != want {
		t.Fatalf("V8[0]=0x%016x want 0x%016x", c.V[8][0], want)
	}
	// ARMv8-A scalar SIMD writes ZeroExtend(result, 128) -> upper 64 bits MUST be zeroed.
	if c.V[8][1] != 0 {
		t.Fatalf("V8[1]=0x%016x want 0 (scalar SIMD must zero upper 64 bits)", c.V[8][1])
	}

	// 0x7f480508: ushr d8, d8, #56 (scalar form: Q=1, U=1, bit28=1, immh=1001, immb=000 -> rsh=56).
	c.V[8] = [2]uint64{0xfe00000000000000, 0x1122334455667788}
	if err := c.execFPSIMD(0x7f480508); err != nil {
		t.Fatalf("scalar USHR rejected: %v", err)
	}
	if c.V[8][0] != 0xfe || c.V[8][1] != 0 {
		t.Fatalf("scalar USHR got V8=[0x%016x, 0x%016x] want [0xfe, 0]", c.V[8][0], c.V[8][1])
	}

	// 0x7f785508: sli d8, d8, #56 (scalar form: Q=1, U=1, bit28=1, opcode=0x0a -> preserves low 56 bits, zeroes upper 64).
	c.V[9] = [2]uint64{0x00000000000000ab, 0xdeadbeefdeadbeef}
	c.V[8] = [2]uint64{0x1122334455667788, 0xcafebabecafebabe}
	if err := c.execFPSIMD(0x7f785528); err != nil {
		t.Fatalf("scalar SLI rejected: %v", err)
	}
	if want := (uint64(0xab) << 56) | 0x0022334455667788; c.V[8][0] != want || c.V[8][1] != 0 {
		t.Fatalf("scalar SLI got V8=[0x%016x, 0x%016x] want [0x%016x, 0]", c.V[8][0], c.V[8][1], want)
	}

	// Vector form (bit28=0) keeps its existing behavior: q=0 zeroes the upper word.
	c.V[8] = [2]uint64{0xdeadbeefdeadbeef, 0xaabbccddeeff0011}
	if err := c.execFPSIMD(0x0f785508); err != nil {
		t.Fatalf("vector SHL rejected: %v", err)
	}
	src := uint64(0xdeadbeefdeadbeef)
	if want := src << 56; c.V[8][0] != want {
		t.Fatalf("V8[0]=0x%016x want 0x%016x", c.V[8][0], want)
	}
	if c.V[8][1] != 0 {
		t.Fatalf("V8[1]=0x%016x want 0", c.V[8][1])
	}
}