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

func loadHWVectors(t testing.TB) []hwVector {
	t.Helper()
	raw, err := os.ReadFile("testdata/hwvectors.bin")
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
	// The Go interpreter lacks some extensions, but what it runs has to be right.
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
