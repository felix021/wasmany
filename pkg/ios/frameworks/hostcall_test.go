package frameworks

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

// hostCallLoop calls X19(X20, X21, X22) X23 times.
var hostCallLoop = []uint32{
	0xaa1e03f8, // mov x24, x30
	0xaa1403e0, // loop: mov x0, x20
	0xaa1503e1, // mov x1, x21
	0xaa1603e2, // mov x2, x22
	0xd63f0260, // blr x19
	0xf10006f7, // subs x23, x23, #1
	0x54ffff61, // b.ne loop
	0xaa1803fe, // mov x30, x24
	0xd65f03c0,
}

func hostCallRuntime(tb testing.TB, symbols []string) *objc.Runtime {
	tb.Helper()
	m := mem.New()
	code := make([]byte, 4096)
	for i, w := range hostCallLoop {
		binary.LittleEndian.PutUint32(code[4*i:], w)
		if w == 0xd63f0260 {
			w = 0xd503201f // the same loop without the call
		}
		binary.LittleEndian.PutUint32(code[1024+4*i:], w)
	}
	m.Map(mem.ImageBase, code, "image")
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	NewEnv(rt, NewVFS(""))
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	for i, name := range symbols {
		sym := &macho.ImportSym{Name: name, ID: uint32(i)}
		img.Imports = append(img.Imports, sym)
		img.ImportByID[uint32(i)] = sym
	}
	if err := rt.AttachImage(img); err != nil {
		tb.Fatal(err)
	}
	return rt
}

// BenchmarkHostCall measures a guest call of an imported function. Subtract "loop".
func BenchmarkHostCall(b *testing.B) {
	symbols := []string{"_objc_opt_self", "_strlen", "_memcpy", "_memset", "_memcmp", "_objc_retain", "_objc_release", "_malloc", "_free", "_objc_msgSend", "_getpid"}
	rt := hostCallRuntime(b, symbols)
	src, dst := rt.Mem.AllocCString("sixteen letters."), rt.Mem.Calloc(1, 4096)
	run := func(b *testing.B, entry, fn, x0, x1, x2 uint64) {
		c := rt.CPU
		c.MaxSteps = 0
		c.X[19], c.X[20], c.X[21], c.X[22], c.X[23] = fn, x0, x1, x2, uint64(b.N)
		c.X[30], c.PC = mem.SentinelRet, entry
		if err := c.RunUntil(mem.SentinelRet); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("loop", func(b *testing.B) { run(b, mem.ImageBase+1024, 0, 0, 0, 0) })
	obj := rt.AllocHostObj("NSObject", nil)
	args := map[string][3]uint64{
		"_strlen": {src}, "_memcpy": {dst, src, 64}, "_memset": {dst, 1, 256}, "_memcmp": {src, src, 32}, "_malloc": {32},
		"_objc_opt_self": {obj}, "_objc_retain": {obj}, "_objc_release": {obj}, "_objc_msgSend": {obj, rt.RegisterSelector("hash")},
	}
	for i, name := range symbols {
		b.Run(name[1:], func(b *testing.B) {
			a := args[name]
			run(b, mem.ImageBase, mem.ImportBase+4*uint64(i), a[0], a[1], a[2])
		})
	}
}

// TestHostLeaves runs the functions the C++ core has its own copy of both ways, on
// operands that are ordinary, cross heap segments, are read only or are not mapped.
func TestHostLeaves(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("C++ core not available")
	}
	symbols := []string{"_memcpy", "_memmove", "_memset", "_bzero", "_memcmp", "_memchr", "_strlen", "_strcmp", "_strncmp", "_objc_opt_self"}
	rt := hostCallRuntime(t, symbols)
	m, c := rt.Mem, rt.CPU
	c.MaxSteps = 0
	const segment = mem.HeapBase + mem.HeapSegmentSize
	for end := uint64(0); end < segment+4096; {
		end = m.Malloc(4096) + 4096
	}
	const constants = 0x1_9000_0000
	constantData := make([]byte, 4096)
	m.Map(constants, constantData, "constants").ROEnd = 2048
	poke := func(addr uint64, b byte) {
		if off := addr - constants; off < uint64(len(constantData)) {
			constantData[off] = b
		} else {
			m.Write8(addr, b)
		}
	}
	windows := []uint64{segment - 4096, segment - 128, mem.StackBase + 4096, constants, constants + 2048 - 64}
	const size = 256
	rng := rand.New(rand.NewPCG(1, 2))
	call := func(i int, x [3]uint64) uint64 {
		c.X[19], c.X[20], c.X[21], c.X[22], c.X[23] = mem.ImportBase+4*uint64(i), x[0], x[1], x[2], 1
		c.X[30], c.PC = mem.SentinelRet, mem.ImageBase
		if err := c.RunUntil(mem.SentinelRet); err != nil {
			t.Fatal(err)
		}
		return c.X[0]
	}
	inCore := 0
	for round := range 6000 {
		i := rng.IntN(len(symbols))
		ptr := func() uint64 {
			if rng.IntN(12) == 0 {
				return []uint64{0, 0x6_0000_0000, 1 << 63}[rng.IntN(3)]
			}
			return windows[rng.IntN(len(windows))] + uint64(rng.IntN(size))
		}
		n := uint64(rng.IntN(size))
		x := [3]uint64{ptr(), ptr(), n}
		switch symbols[i] {
		case "_memset", "_memchr":
			x[1] = uint64(rng.IntN(4))
		case "_bzero":
			x[1] = n
		}
		var before [5][]byte
		for k, w := range windows {
			before[k] = make([]byte, 2*size)
			for j := range before[k] {
				if before[k][j] = byte(rng.IntN(4)); rng.IntN(16) > 0 {
					before[k][j] = 'a'
				}
			}
			for j, b := range before[k] {
				poke(w+uint64(j), b)
			}
		}
		snapshot := func() (s []byte) {
			for _, w := range windows {
				for j := range uint64(2 * size) {
					s = append(s, m.Read8(w+j))
				}
			}
			return s
		}
		start := snapshot()
		m.ClearHostLeaves()
		wantX := call(i, x)
		want := snapshot()
		// Put back what the handler changed; the second call runs in the core.
		for k, w := range windows {
			for j := range 2 * size {
				poke(w+uint64(j), start[2*size*k+j])
			}
		}
		steps := c.Steps
		gotX := call(i, x)
		if c.Steps-steps > uint64(len(hostCallLoop)-1) {
			inCore++
		}
		if gotX != wantX || !bytes.Equal(snapshot(), want) {
			t.Fatalf("round %d: %s(%#x, %#x, %#x) = %#x in the core, %#x in Go", round, symbols[i], x[0], x[1], x[2], gotX, wantX)
		}
	}
	if inCore < 3000 {
		t.Errorf("only %d calls stayed in the core", inCore)
	}

	// A new handler replaces the core's copy.
	call(6, [3]uint64{windows[0]})
	rt.RegisterSymbol("_strlen", func(rt *objc.Runtime) { rt.CPU.X[0] = 1234 })
	for range 2 {
		if got := call(6, [3]uint64{windows[0]}); got != 1234 {
			t.Fatalf("replaced handler returned %d", got)
		}
	}
}
