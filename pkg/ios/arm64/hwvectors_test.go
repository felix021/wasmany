package arm64

import (
	"encoding/binary"
	"math"
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

// hwVector is one instruction executed by a real ARM64 CPU. See testdata/hwvectors.c.
type hwVector struct {
	word, seed uint32
	hash       uint64
}

func loadHWVectors(t testing.TB) []hwVector { return readHWVectors(t, "testdata/hwvectors.bin") }

func readHWVectors(t testing.TB, path string) []hwVector {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var vs []hwVector
	for ; len(raw) >= 16; raw = raw[16:] {
		vs = append(vs, hwVector{binary.LittleEndian.Uint32(raw), binary.LittleEndian.Uint32(raw[4:]), binary.LittleEndian.Uint64(raw[8:])})
	}
	return vs
}

func isLoadStore(ins uint32) bool { return ins>>25&5 == 4 }

func splitmix(s *uint64) uint64 {
	*s += 0x9E3779B97F4A7C15
	z := *s
	z = (z ^ z>>30) * 0xBF58476D1CE4E5B9
	z = (z ^ z>>27) * 0x94D049BB133111EB
	return z ^ z>>31
}

var (
	hwInts = [16]uint64{0, 1, 2, 1<<64 - 1, 1 << 63, 1<<63 - 1, 0x80000000, 0x7fffffff, 0xffffffff, 1 << 32,
		31, 63, 0xffffffff80000000, 0x8000800080008000, 0x7fff7fff7fff7fff, 0x00ff00ff80017f80}
	hwF64 = [16]uint64{0, 1 << 63, 0x3ff0000000000000, 0xbff0000000000000, 0x7ff0000000000000, 0xfff0000000000000,
		0x7ff8000000000000, 0x3fdfffffffffffff, 1, 0x7fefffffffffffff, 0x43e0000000000000, 0xc3e0000000000000,
		0x41e0000000000000, 0x3fe0000000000001, 0x4004000000000000, 0x36a0000000000000}
	hwF32 = [16]uint32{0, 0x80000000, 0x3f800000, 0xbf800000, 0x7f800000, 0xff800000, 0x7fc00000, 1,
		0x807fffff, 0x7f7fffff, 0x4f000000, 0xcf000000, 0x5f000000, 0x3f000000, 0x40200000, 0x33800000}
)

// hwInputState mirrors input_state in testdata/hwvectors.c.
func hwInputState(seed uint32, loadStore bool) arm64cpp.CPUState {
	var st arm64cpp.CPUState
	s := uint64(seed)
	for i := range st.X {
		if r := splitmix(&s); r&3 != 0 {
			st.X[i] = r >> (r >> 2 & 31)
		} else {
			st.X[i] = hwInts[r>>2&15]
		}
	}
	if loadStore {
		st.X[14] &= 63
	}
	st.NZCV = uint32(splitmix(&s)&15) << 28
	f32 := func(r uint64) uint64 { return uint64(math.Float32bits(float32(int32(r)) / 65536)) }
	for i := 0; i < 64; i++ {
		r := splitmix(&s)
		v := splitmix(&s)
		switch r & 7 {
		case 0:
			v = hwF64[r>>3&15]
		case 1, 2:
			d := float64(int32(v)) / float64(1+(v>>32&7))
			v = math.Float64bits(d / 65536)
		case 3:
			v = uint64(hwF32[r>>3&15])<<32 | uint64(hwF32[r>>7&15])
		case 4, 5:
			v = f32(v)<<32 | f32(r>>24)
		case 6:
			v = hwInts[r>>3&15]
		}
		st.V[i/2][i%2] = v
	}
	return st
}

func hwHash(st *arm64cpp.CPUState, page []byte) uint64 {
	h := uint64(0xcbf29ce484222325)
	mix := func(v uint64) { h = (h ^ v) * 0x100000001b3; h ^= h >> 29 }
	for i := 0; i < 29; i++ {
		if i != 18 {
			mix(st.X[i])
		}
	}
	mix(uint64(st.NZCV >> 28))
	for _, v := range st.V {
		mix(v[0])
		mix(v[1])
	}
	for ; len(page) >= 8; page = page[8:] {
		mix(binary.LittleEndian.Uint64(page))
	}
	return h
}

// hasNaN reports whether v holds a single or double NaN, whose bits WebAssembly
// leaves to the host.
func hasNaN(v uint64) bool {
	return v<<1 > 0xffe0000000000000 || uint32(v)<<1 > 0xff000000 || uint32(v>>32)<<1 > 0xff000000
}

// TestHardwareVectors compares every engine tier with an ARM64 CPU, two
// executions per instruction shape.
func TestHardwareVectors(t *testing.T) {
	vectors := loadHWVectors(t)
	if len(vectors) < 2000 {
		t.Fatalf("only %d vectors", len(vectors))
	}
	var image []byte
	runs := make([]engineRun, len(vectors))
	for i, v := range vectors {
		st := hwInputState(v.seed, isLoadStore(v.word))
		st.PC = mem.ImageBase + uint64(len(image))
		// The CPU reported these as it was given them; hwHash leaves out X29 and X30.
		st.SP, st.X[30], st.SentinelPC = testStackTop, mem.SentinelRet, mem.SentinelRet
		if isLoadStore(v.word) {
			st.X[15] = mem.HeapBase + testPageSize/2
		}
		image = append(image, words(v.word, 0xd65f03c0)...)
		runs[i] = engineRun{State: st, Space: 1, Repeat: 1}
	}
	check := func(t *testing.T, i int, reason uint32, st arm64cpp.CPUState, page []byte) {
		v := vectors[i]
		if reason != arm64cpp.ExitRetSentinel {
			t.Errorf("%08x: exit reason %d", v.word, reason)
			return
		}
		if isLoadStore(v.word) {
			st.X[15] -= mem.HeapBase
		} else {
			page = nil
		}
		if hwHash(&st, page) != v.hash {
			t.Errorf("%08x (seed %d): differs from hardware", v.word, v.seed)
		}
	}

	t.Run("native", func(t *testing.T) {
		if !arm64cpp.Available() {
			t.Skip("arm64cpp cgo not available")
		}
		m := mem.New()
		m.Map(mem.ImageBase, append([]byte(nil), image...), "vectors")
		page, ok := m.Slice(mem.HeapBase, testPageSize)
		if !ok {
			t.Fatal("no heap")
		}
		ctx := new(arm64cpp.ExecContext)
		for i := range runs {
			for k := range page {
				page[k] = byte(k*167 + 13 + k>>8)
			}
			ctx.State = runs[i].State
			reason := arm64cpp.Run(ctx, m, 16)
			check(t, i, reason, ctx.State, page)
		}
	})
	// The Go interpreter lacks the extensions in goGaps, but what it runs has to be right.
	t.Run("go", func(t *testing.T) {
		m := mem.New()
		page, ok := m.Slice(mem.HeapBase, testPageSize)
		if !ok {
			t.Fatal("no heap")
		}
		unhandled := 0
		for i := range runs {
			for k := range page {
				page[k] = byte(k*167 + 13 + k>>8)
			}
			st := runs[i].State
			c := New(m, nil)
			c.syncFromCpp(&st)
			next := c.PC + 4
			if err := c.exec(vectors[i].word, &next); err != nil {
				unhandled++
				if w := vectors[i].word; goGap(w) == "" {
					t.Errorf("%08x: %v", w, err)
				}
				continue
			}
			c.syncToCpp(&st, mem.SentinelRet)
			check(t, i, arm64cpp.ExitRetSentinel, st, page)
		}
		t.Logf("%d of %d vectors not supported", unhandled, len(vectors))
	})
	for _, mode := range []string{"tier1", "dbt"} {
		t.Run(mode, func(t *testing.T) {
			rs := append([]engineRun(nil), runs...)
			if mode == "dbt" {
				for i := range rs {
					rs[i].Repeat = 130 // enough arrivals to compile, then one run of the result
				}
			}
			res := runEngine(t, mode, image, rs)
			for i := range rs {
				check(t, i, res.Reasons[i], res.States[i], res.Pages[i])
			}
			if mode == "dbt" && res.Stats["compiledBlocks"].(float64) < float64(len(rs)) {
				t.Errorf("not every vector was compiled: %v", res.Stats)
			}
		})
	}
}

// TestHardwareFloatingPoint covers what TestHardwareVectors leaves out: the bits of
// NaN results, the FPCR modes, the FPSR flags and BF16.
func TestHardwareFloatingPoint(t *testing.T) {
	vectors := readHWVectors(t, "testdata/fpvectors.bin")
	if len(vectors) < 3000 {
		t.Fatalf("only %d vectors", len(vectors))
	}
	var image []byte
	runs := make([]engineRun, len(vectors))
	for i, v := range vectors {
		st := hwInputState(v.seed, false)
		st.PC = mem.ImageBase + uint64(len(image))
		st.SP, st.X[30], st.SentinelPC = testStackTop, mem.SentinelRet, mem.SentinelRet
		// fpcr_of in testdata/hwvectors.c
		s := uint64(v.seed) << 32
		if r := splitmix(&s); r%3 != 0 {
			st.FPCR = uint32(r>>8) & arm64cpp.FPCRMask
			st.FPMode = arm64cpp.FPExact
			if st.FPCR != 0 {
				st.FPMode |= arm64cpp.FPControl
			}
		}
		image = append(image, words(v.word, 0xd65f03c0)...)
		runs[i] = engineRun{State: st, Space: 1, Repeat: 1}
	}
	check := func(t *testing.T, i int, reason uint32, st arm64cpp.CPUState) {
		v := vectors[i]
		if reason != arm64cpp.ExitRetSentinel {
			t.Errorf("%08x: exit reason %d", v.word, reason)
			return
		}
		h := hwHash(&st, nil)
		if runs[i].State.FPMode != 0 {
			h = (h ^ uint64(st.FPSR)) * 0x100000001b3
			h ^= h >> 29
		}
		if h != v.hash {
			t.Errorf("%08x (seed %d, FPCR %#x): differs from hardware", v.word, v.seed, st.FPCR)
		}
	}
	t.Run("native", func(t *testing.T) {
		if !arm64cpp.Available() {
			t.Skip("arm64cpp cgo not available")
		}
		m := mem.New()
		m.Map(mem.ImageBase, append([]byte(nil), image...), "vectors")
		ctx := new(arm64cpp.ExecContext)
		for i := range runs {
			ctx.State = runs[i].State
			reason := arm64cpp.Run(ctx, m, 16)
			check(t, i, reason, ctx.State)
		}
	})
	for _, mode := range []string{"tier1", "dbt"} {
		t.Run(mode, func(t *testing.T) {
			rs := append([]engineRun(nil), runs...)
			if mode == "dbt" {
				for i := range rs {
					rs[i].Repeat = 130
				}
			}
			res := runEngine(t, mode, image, rs)
			for i := range rs {
				check(t, i, res.Reasons[i], res.States[i])
			}
		})
	}
}

// goGaps lists what only the C++ core implements. The runtimes advertise none
// of these to guests, and Go interprets only where the core is missing.
var goGaps = []struct {
	name       string
	mask, bits uint32
}{
	{"FP16 scalar", 0x5ec00000, 0x1ec00000},
	{"FP16 vector", 0x9f60c400, 0x0e400400},
	{"FP16 vector", 0x9f7e0c00, 0x0e780800},
	{"FP16 vector", 0xdf60c400, 0x5e400400},
	{"FP16 vector", 0xdf7e0c00, 0x5e780800},
	{"FP16 across lanes", 0xbf3e0c00, 0x0e300800},
	{"FP16 by element", 0x8fc00400, 0x0f000000},
	{"FP16 fixed point", 0x8ff0e400, 0x0f10e400},
	{"FP16 immediate", 0xbff8fc00, 0x0f00fc00},
	{"FCMA", 0xbf20e400, 0x2e00c400},
	{"FCMA", 0xbf20ec00, 0x2e00e400},
	{"FCMA by element", 0xbf009400, 0x2f001000},
	{"FP16FML", 0xbf20fc00, 0x0e20ec00},
	{"FP16FML", 0xbf20fc00, 0x2e20cc00},
	{"FP16FML by element", 0xbfc0b400, 0x0f800000},
	{"FP16FML by element", 0xbfc0b400, 0x2f808000},
	{"FRINTTS", 0xffbe7c00, 0x1e284000},
	{"FRINTTS", 0x9fbeec00, 0x0e21e800},
	{"I8MM", 0xbfe0fc00, 0x0e809c00},
	{"I8MM", 0xbf40f400, 0x0f00f000},
	{"I8MM", 0xdfe0f400, 0x4e80a400},
}

func goGap(ins uint32) string {
	for _, g := range goGaps {
		if ins&g.mask == g.bits {
			return g.name
		}
	}
	return ""
}

// isMinMaxNum matches FMAXNM and its relatives. Go computes on widened values, which
// are quiet by then, so it lets a number win over a signaling NaN too.
func isMinMaxNum(ins uint32) bool {
	return ins&0xff20ec00 == 0x1e206800 || ins&0x9f20fc00 == 0x0e20c400 || ins&0x8f3efc00 == 0x0e30c800
}

func hasSignalingNaN(v uint64) bool {
	s := func(x uint32) bool { return x<<1 > 0xff000000 && x&(1<<22) == 0 }
	return v<<1 > 0xffe0000000000000 && v&(1<<51) == 0 || s(uint32(v)) || s(uint32(v>>32))
}

// sameButNaN reports whether a and b are equal, or hold NaNs in the same lanes.
func sameButNaN(a, b uint64) bool {
	if a == b || a<<1 > 0xffe0000000000000 && b<<1 > 0xffe0000000000000 {
		return true
	}
	for s := 0; s < 64; s += 32 {
		x, y := uint32(a>>s), uint32(b>>s)
		if x != y && (x<<1 <= 0xff000000 || y<<1 <= 0xff000000) {
			return false
		}
	}
	return true
}

// TestGoInterpreterMatchesCore runs each vector's instruction in Go and in the
// C++ core, which are written independently, over many more inputs.
func TestGoInterpreterMatchesCore(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("arm64cpp cgo not available")
	}
	rounds := uint32(200)
	if testing.Short() {
		rounds = 4
	}
	m := mem.New()
	vectors := loadHWVectors(t)
	var image []byte
	for _, v := range vectors {
		image = append(image, words(v.word, 0xd65f03c0)...)
	}
	m.Map(mem.ImageBase, image, "vectors")
	ctx := new(arm64cpp.ExecContext)
	bad := 0
	for i, v := range vectors {
		if isLoadStore(v.word) || goGap(v.word) != "" {
			continue
		}
		for k := range rounds {
			st := hwInputState(v.seed*1000+k, false)
			if n, m := st.V[v.word>>5&31], st.V[v.word>>16&31]; isMinMaxNum(v.word) &&
				(hasSignalingNaN(n[0]) || hasSignalingNaN(n[1]) || hasSignalingNaN(m[0]) || hasSignalingNaN(m[1])) {
				continue
			}
			st.PC, st.SP, st.X[30], st.SentinelPC = mem.ImageBase+uint64(8*i), testStackTop, mem.SentinelRet, mem.SentinelRet
			c := New(m, nil)
			c.syncFromCpp(&st)
			next := c.PC + 4
			if err := c.exec(v.word, &next); err != nil {
				t.Fatalf("%08x: %v", v.word, err)
			}
			ctx.State = st
			if reason := arm64cpp.Run(ctx, m, 16); reason != arm64cpp.ExitRetSentinel {
				t.Fatalf("%08x: core exit reason %d", v.word, reason)
			}
			same := c.X == ctx.State.X
			for r := range c.V {
				same = same && sameButNaN(c.V[r][0], ctx.State.V[r][0]) && sameButNaN(c.V[r][1], ctx.State.V[r][1])
			}
			c.syncToCpp(&st, mem.SentinelRet)
			if !same || st.NZCV != ctx.State.NZCV {
				bad++
				rd, rn, rm := v.word&31, v.word>>5&31, v.word>>16&31
				in := hwInputState(v.seed*1000+k, false)
				t.Errorf("%08x: Vn=%x Vm=%x Vd=%x: go %x, core %x", v.word, in.V[rn], in.V[rm], in.V[rd], c.V[rd], ctx.State.V[rd])
				break
			}
		}
	}
	if bad > 0 {
		t.Logf("%d instructions differ", bad)
	}
}
