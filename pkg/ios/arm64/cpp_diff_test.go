package arm64

import (
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func setupCode(insns []uint32) (*mem.Memory, uint64) {
	m := mem.New()
	code := make([]byte, len(insns)*4+64)
	for i, ins := range insns {
		binary.LittleEndian.PutUint32(code[i*4:], ins)
	}
	m.Map(mem.ImageBase, code, "test_code")
	return m, mem.ImageBase
}

func assertStateEqual(t *testing.T, name string, goCPU, cppCPU *CPU) {
	t.Helper()
	if goCPU.PC != cppCPU.PC {
		t.Fatalf("%s: PC mismatch go=0x%x cpp=0x%x", name, goCPU.PC, cppCPU.PC)
	}
	if goCPU.SP != cppCPU.SP {
		t.Fatalf("%s: SP mismatch go=0x%x cpp=0x%x", name, goCPU.SP, cppCPU.SP)
	}
	if goCPU.N != cppCPU.N || goCPU.Z != cppCPU.Z || goCPU.C != cppCPU.C || goCPU.O != cppCPU.O {
		t.Fatalf("%s: NZCV mismatch go=(%v,%v,%v,%v) cpp=(%v,%v,%v,%v)",
			name, goCPU.N, goCPU.Z, goCPU.C, goCPU.O, cppCPU.N, cppCPU.Z, cppCPU.C, cppCPU.O)
	}
	if goCPU.Steps != cppCPU.Steps {
		t.Fatalf("%s: Steps mismatch go=%d cpp=%d", name, goCPU.Steps, cppCPU.Steps)
	}
	for i := 0; i < 31; i++ {
		if goCPU.X[i] != cppCPU.X[i] {
			t.Fatalf("%s: X[%d] mismatch go=0x%016x cpp=0x%016x", name, i, goCPU.X[i], cppCPU.X[i])
		}
	}
	for i := 0; i < 32; i++ {
		if goCPU.V[i] != cppCPU.V[i] {
			t.Fatalf("%s: V[%d] mismatch go=(0x%016x,0x%016x) cpp=(0x%016x,0x%016x)",
				name, i, goCPU.V[i][0], goCPU.V[i][1], cppCPU.V[i][0], cppCPU.V[i][1])
		}
	}
}

// Run a program on both pure-Go and C++ Tier-1 interpreters and verify exact bit-for-bit parity.
func runLockstep(t *testing.T, name string, insns []uint32, initFn func(c *CPU, m *mem.Memory)) (*CPU, *CPU) {
	t.Helper()
	if !arm64cpp.Available() {
		t.Skip("arm64cpp not available")
	}

	mGo, pcGo := setupCode(insns)
	cGo := New(mGo, nil)
	cGo.DisableCpp = true
	cGo.PC = pcGo
	cGo.X[30] = mem.SentinelRet
	if initFn != nil {
		initFn(cGo, mGo)
	}
	if err := cGo.RunUntil(mem.SentinelRet); err != nil {
		t.Fatalf("%s: Go interpreter failed: %v", name, err)
	}

	mCpp, pcCpp := setupCode(insns)
	cCpp := New(mCpp, nil)
	cCpp.DisableCpp = false
	cCpp.PC = pcCpp
	cCpp.X[30] = mem.SentinelRet
	if initFn != nil {
		initFn(cCpp, mCpp)
	}
	if err := cCpp.RunUntil(mem.SentinelRet); err != nil {
		t.Fatalf("%s: C++ interpreter failed: %v", name, err)
	}

	assertStateEqual(t, name, cGo, cCpp)
	return cGo, cCpp
}

func TestCppTier1LockstepComprehensive(t *testing.T) {
	// 1. Integer ALU, shifts, bitfields, mul/div, bit-reverse, clz, csel, ccmp, adc/sbc
	runLockstep(t, "scalar_alu_bitfield_mul_div", []uint32{
		0xd2824680, // movz x0, #0x1234
		0xf2aace00, // movk x0, #0x5670, lsl #16
		0x92800021, // movn x1, #1  (= -2)
		0x8b010002, // add x2, x0, x1
		0xeb010003, // subs x3, x0, x1
		0xba020064, // adcs x4, x3, x2
		0xda010085, // sbc x5, x4, x1
		0x9b017c06, // mul x6, x0, x1
		0x9bc17c07, // umulh x7, x0, x1
		0x9b417c08, // smulh x8, x0, x1
		0x9ac20809, // udiv x9, x0, x2
		0x9ac10c0a, // sdiv x10, x0, x1
		0xdac0000b, // rbit x11, x0
		0xdac00c0c, // rev x12, x0
		0xdac0100d, // clz x13, x0
		0xdac0140e, // cls x14, x1
		0xd3442c0f, // ubfx x15, x0, #4, #8  (immr=4, imms=11)
		0x93442c30, // sbfx x16, x1, #4, #8
		0x93c11011, // extr x17, x0, x1, #4
		0x9a811002, // csel x2, x0, x1, ne
		0x9a810413, // csinc x19, x0, x1, eq
		0xfa411805, // ccmp x0, x1, #5, ne
		0x92401c14, // and x20, x0, #0xff
		0xb2701c15, // orr x21, x0, #0xff0000
		0xd2701c16, // eor x22, x0, #0xff0000
		0x9ac32000, // lslv x0, x0, x3
		0x9ac32421, // lsrv x1, x1, x3
		0x9ac32822, // asrv x2, x1, x3
		0x9ac32c03, // rorv x3, x0, x3
		0x52800044, // movz w4, #2
		0x1b047c05, // mul w5, w0, w4
		0xd53bd057, // mrs x23, tpidr_el0
		0xd65f03c0, // ret
	}, nil)

	// 2. Load/Store (stack, heap, image, TLS, pre/post-index, reg offset, LDP/STP, signed loads, atomics)
	runLockstep(t, "load_store_all_modes", []uint32{
		0xa9bf7bfd, // stp x29, x30, [sp, #-16]!
		0xf9000001, // str x1, [x0]
		0xf9400002, // ldr x2, [x0]
		0x39002001, // strb w1, [x0, #8]
		0x39402003, // ldrb w3, [x0, #8]
		0x39802004, // ldrsb x4, [x0, #8]
		0x79001401, // strh w1, [x0, #10]
		0x79801405, // ldrsh x5, [x0, #10]
		0xb9000c01, // str w1, [x0, #12]
		0xb9800c06, // ldrsw x6, [x0, #12]
		0xf8008401, // str x1, [x0], #8  (post-index)
		0xf85f8007, // ldur x7, [x0, #-8]
		0xf8408c08, // ldr x8, [x0, #8]! (pre-index)
		0xf8696809, // ldr x9, [x0, x9]  (reg offset)
		0xa9010c01, // stp x1, x3, [x0, #16]
		0xa941140a, // ldp x10, x5, [x0, #16]
		0xf82b000c, // ldadd x11, x12, [x0]
		0xc85f7c0d, // ldxr x13, [x0]
		0x910005ad, // add x13, x13, #1
		0xc80e7c0d, // stxr w14, x13, [x0]
		0xa8c17bfd, // ldp x29, x30, [sp], #16
		0xd65f03c0, // ret
	}, func(c *CPU, m *mem.Memory) {
		ptr := m.Malloc(256)
		c.X[0] = ptr
		c.X[1] = 0x112233445566ff88
		c.X[9] = 0
		c.X[11] = 0x100
		m.Write64(ptr+16, 0xdeadbeefcafebabe)
	})

	// 3. Floating-point & Advanced SIMD
	runLockstep(t, "fp_and_asimd", []uint32{
		0x9e620000, // scvtf d0, x0
		0x9e620021, // scvtf d1, x1
		0x1e612802, // fadd d2, d0, d1
		0x1e610803, // fmul d3, d0, d1
		0x1e611804, // fdiv d4, d3, d1
		0x1e61c085, // fsqrt d5, d4
		0x1e612040, // fcmp d2, d1
		0x1e601c26, // fcsel d6, d1, d0, gt
		0x9e7800c2, // fcvtzs x2, d6
		0x9e6600a3, // fmov x3, d5
		0x4e080c07, // dup v7.2d, x0
		0x4e080c28, // dup v8.2d, x1
		0x4ee884e9, // add v9.2d, v7.2d, v8.2d
		0x6ea81ce9, // eor v9.16b, v7.16b, v8.16b
		0x6e20592a, // not v10.16b, v9.16b
		0x4e20594b, // cnt v11.16b, v10.16b
		0x4e31b96c, // addv b12, v11.16b
		0x0e013d84, // umov w4, v12.b[0]
		0xd65f03c0, // ret
	}, func(c *CPU, m *mem.Memory) {
		c.X[0] = 42
		c.X[1] = 7
	})

	// 4. Tight loop (FNV-1a style hash + memory copy)
	runLockstep(t, "hot_loop_hash_and_copy", []uint32{
		// x0 = src, x1 = dst, x2 = len, x3 = hash init
		0xd2800004, // 0:  movz x4, #0 (i = 0)
		0xeb02009f, // 4:  cmp x4, x2
		0x540000c2, // 8:  b.cs +24 (to 32: ret)
		0x38646805, // 12: ldrb w5, [x0, x4]
		0x38246825, // 16: strb w5, [x1, x4]
		0xca050063, // 20: eor x3, x3, x5
		0x9b067c63, // 24: mul x3, x3, x6
		0x91000484, // 28: add x4, x4, #1
		0x17fffff9, // 32: b -28 (to 4)  -- wait: offset from 32 to 4 is -28 = -7 insns (0x3fffff9)
		0xaa0303e0, // 36: mov x0, x3
		0xd65f03c0, // 40: ret
	}, func(c *CPU, m *mem.Memory) {
		// Fix branch offset for b.cs: from pc+8 to pc+36 is +28 = +7 insns
		codeBase, codeData := m.CodeRegion()
		_ = codeBase
		binary.LittleEndian.PutUint32(codeData[8:], 0x540000e2) // b.cs +28 (to 36)

		src := m.Malloc(1024)
		dst := m.Malloc(1024)
		for i := 0; i < 512; i++ {
			m.Write8(src+uint64(i), byte((i*37+13)&0xff))
		}
		c.X[0] = src
		c.X[1] = dst
		c.X[2] = 512
		c.X[3] = 0xcbf29ce484222325
		c.X[6] = 0x100000001b3
	})
}

func TestCppTier1ReentrantTrapAndCall(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("arm64cpp not available")
	}
	// Guest func A (at +0): calls host trap at ImportBase+0, adds 100 to result, returns.
	// Guest func B (at +16): multiplies x0 by 3 and returns.
	// Host trap invokes c.Call(funcB, x0+1) recursively!
	insns := []uint32{
		// func A (+0):
		0xa9bf7bfd, // stp x29, x30, [sp, #-16]!
		0x94000000, // placeholder: blr x9
		0x91019000, // add x0, x0, #100
		0xa8c17bfd, // ldp x29, x30, [sp], #16
		0xd65f03c0, // ret
		// func B (+20):
		0xd2800061, // movz x1, #3
		0x9b017c00, // mul x0, x0, x1
		0xd65f03c0, // ret
	}
	insns[1] = 0xd63f0120 // blr x9

	runOne := func(disableCpp bool) (uint64, uint64) {
		m, base := setupCode(insns)
		funcB := base + 20
		var c *CPU
		c = New(m, func(cpu *CPU, pc uint64) error {
			if pc != mem.ImportBase {
				return fmt.Errorf("unexpected trap 0x%x", pc)
			}
			r, err := cpu.Call(funcB, cpu.X[0]+1)
			if err != nil {
				return err
			}
			cpu.X[0] = r
			return nil
		})
		c.DisableCpp = disableCpp
		c.X[9] = mem.ImportBase
		res, err := c.Call(base, 10)
		if err != nil {
			t.Fatalf("disableCpp=%v Call failed: %v", disableCpp, err)
		}
		return res, c.Steps
	}

	goRes, goSteps := runOne(true)
	cppRes, cppSteps := runOne(false)
	if goRes != 133 || cppRes != 133 || goSteps != cppSteps {
		t.Fatalf("reentrant trap mismatch: go=(%d, steps=%d) cpp=(%d, steps=%d)", goRes, goSteps, cppRes, cppSteps)
	}
}

func TestCppTier1SpeedupBenchmark(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("arm64cpp not available")
	}
	// 1M iterations of a 8-insn FNV-1a hash loop (~8M ARM64 instructions)
	insns := []uint32{
		0xd2800004, // 0:  movz x4, #0
		0xeb02009f, // 4:  cmp x4, x2
		0x540000e2, // 8:  b.cs +28 (to 36)
		0x92402887, // 12: and x7, x4, #0x7ff
		0x38676805, // 16: ldrb w5, [x0, x7]
		0xca050063, // 20: eor x3, x3, x5
		0x9b067c63, // 24: mul x3, x3, x6
		0x91000484, // 28: add x4, x4, #1
		0x17fffff9, // 32: b -28 (to 4)
		0xaa0303e0, // 36: mov x0, x3
		0xd65f03c0, // 40: ret
	}

	runBench := func(disableCpp bool) (uint64, uint64, time.Duration) {
		m, base := setupCode(insns)
		buf := m.Malloc(2048)
		for i := 0; i < 2048; i++ {
			m.Write8(buf+uint64(i), byte((i*17+3)&0xff))
		}
		c := New(m, nil)
		c.DisableCpp = disableCpp
		c.MaxSteps = 100_000_000
		c.PC = base
		c.X[0] = buf
		c.X[2] = 1_000_000
		c.X[3] = 0xcbf29ce484222325
		c.X[6] = 0x100000001b3
		c.X[30] = mem.SentinelRet
		t0 := time.Now()
		if err := c.RunUntil(mem.SentinelRet); err != nil {
			t.Fatalf("disableCpp=%v failed: %v", disableCpp, err)
		}
		return c.X[0], c.Steps, time.Since(t0)
	}

	goHash, goSteps, goDur := runBench(true)
	cppHash, cppSteps, cppDur := runBench(false)
	if goHash != cppHash || goSteps != cppSteps {
		t.Fatalf("hash mismatch: go=(0x%x,%d) cpp=(0x%x,%d)", goHash, goSteps, cppHash, cppSteps)
	}
	goMIPS := float64(goSteps) / goDur.Seconds() / 1e6
	cppMIPS := float64(cppSteps) / cppDur.Seconds() / 1e6
	t.Logf("Native Tier-1 benchmark (%d insns): Go=%.1f MIPS (%v) vs C++=%.1f MIPS (%v) => %.2fx speedup",
		goSteps, goMIPS, goDur, cppMIPS, cppDur, goDur.Seconds()/cppDur.Seconds())
}
