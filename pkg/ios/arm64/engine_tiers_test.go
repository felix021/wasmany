package arm64

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	testExtraBase = 0x410000000
	testStackTop  = mem.StackBase + 0x3f000
	stateSize     = int(unsafe.Sizeof(arm64cpp.CPUState{}))
	testPageSize  = 4096
)

// coreWasmPath returns the built arm64 core, unpacking the committed .gz if
// `make build-arm64-core` has not run in this checkout.
func coreWasmPath(t testing.TB, repoRoot string) string {
	t.Helper()
	path := filepath.Join(repoRoot, "web", "runtime", "arm64_core.wasm")
	if fi, err := os.Stat(path); err == nil {
		if gz, gerr := os.Stat(path + ".gz"); gerr != nil || !fi.ModTime().Before(gz.ModTime()) {
			return path
		}
	}
	packed, err := os.Open(path + ".gz")
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	zr, err := gzip.NewReader(packed)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "arm64_core.wasm")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// engineRun is one guest call: State starts it, and it ends at the sentinel.
type engineRun struct {
	State      arm64cpp.CPUState  `json:"-"`
	Space      uint32             `json:"space"`
	Repeat     int                `json:"repeat"`               // same start state each time; the last result counts
	Patch      string             `json:"patch,omitempty"`      // base64, written into the image first
	PatchAt    int                `json:"patchAt,omitempty"`    // image offset
	Invalidate []uint64           `json:"invalidate,omitempty"` // [lo, hi) guest range
	FaultMode  arm64cpp.FaultMode `json:"faultMode,omitempty"`
}

type engineResult struct {
	States  []arm64cpp.CPUState
	Pages   [][]byte // first heap page after each run
	Reasons []uint32
	Ms      []float64
	Faults  []engineFault
	Stats   map[string]any
}

// engineFault is what the engine left in the fault fields of its memory map.
type engineFault struct {
	Sites [][4]uint64 `json:"faults"` // PC, address, info, count
	Addr  uint64      `json:"faultAddr"`
	Info  uint32      `json:"faultInfo"`
}

func runEngine(t testing.TB, mode string, image []byte, runs []engineRun) engineResult {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	states := make([]byte, 0, len(runs)*stateSize)
	for i := range runs {
		states = append(states, unsafe.Slice((*byte)(unsafe.Pointer(&runs[i].State)), stateSize)...)
	}
	out := filepath.Join(dir, "out.bin")
	job, err := json.Marshal(map[string]any{
		"core": coreWasmPath(t, root), "engine": filepath.Join(root, "web", "runtime", "arm64-engine.js"), "mode": mode,
		"image": write("image.bin", image), "states": write("states.bin", states), "out": out, "runs": runs,
		"imageBase": uint64(mem.ImageBase), "heapBase": uint64(mem.HeapBase), "stackBase": uint64(mem.StackBase),
		"trampBase": uint64(mem.ImportBase), "extraBase": uint64(testExtraBase),
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "testdata/harness.cjs", write("job.json", job))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("node (%s): %v\n%s", mode, err, stderr.String())
	}
	var rep struct {
		Results []struct {
			Reason uint32  `json:"reason"`
			Ms     float64 `json:"ms"`
			engineFault
		} `json:"results"`
		Stats  map[string]any `json:"stats"`
		Errors []string       `json:"errors"`
	}
	if err := json.Unmarshal(stdout, &rep); err != nil {
		t.Fatalf("node (%s): %v\n%s", mode, err, stdout)
	}
	if len(rep.Errors) > 0 {
		t.Fatalf("%d regions failed to compile, first: %s", len(rep.Errors), rep.Errors[0])
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	res := engineResult{Stats: rep.Stats}
	for i, r := range rep.Results {
		rec := raw[i*(stateSize+testPageSize):]
		var st arm64cpp.CPUState
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&st)), stateSize), rec)
		res.States = append(res.States, st)
		res.Pages = append(res.Pages, rec[stateSize:stateSize+testPageSize])
		res.Reasons = append(res.Reasons, r.Reason)
		res.Ms = append(res.Ms, r.Ms)
		res.Faults = append(res.Faults, r.engineFault)
	}
	return res
}

func startState(entry uint64) arm64cpp.CPUState {
	var st arm64cpp.CPUState
	st.PC = mem.ImageBase + entry
	st.SP = testStackTop
	st.X[30] = mem.SentinelRet
	st.SentinelPC = mem.SentinelRet
	return st
}

func words(ins ...uint32) []byte {
	var b []byte
	for _, w := range ins {
		b = binary.LittleEndian.AppendUint32(b, w)
	}
	return b
}

// TestEngineKernels runs compiled C (recursion, virtual calls, hashing, sorting,
// a bytecode interpreter, NEON, float) and compares with results of a native build.
func TestEngineKernels(t *testing.T) {
	image, err := os.ReadFile("testdata/kernels.bin")
	if err != nil {
		t.Fatal(err)
	}
	image = append(image, make([]byte, 64)...)
	kernels := []struct {
		name  string
		entry uint64
		want  uint64
	}{
		{"loop", 0x160, 4272940527715647363},
		{"fib", 0x1ac, 288900},
		{"leafcall", 0x204, 436854676},
		{"virtual", 0x250, 15794716525834406251},
		{"hash", 0x2e8, 473351938},
		{"globals", 0x38c, 1610888031},
		{"qsort", 0x404, 417422243930},
		{"interp", 0x4a4, 11068046444319671816},
		{"neon", 0x59c, 10376408340308740481},
		{"float", 0x644, 4523724341936604530},
	}
	var runs []engineRun
	for _, k := range kernels {
		st := startState(k.entry)
		st.X[0], st.X[1], st.X[2] = mem.HeapBase+0x1000, testExtraBase, 200
		runs = append(runs, engineRun{State: st, Space: 1, Repeat: 2})
	}
	for _, mode := range []string{"tier1", "dbt"} {
		t.Run(mode, func(t *testing.T) {
			res := runEngine(t, mode, image, runs)
			for i, k := range kernels {
				if res.Reasons[i] != arm64cpp.ExitRetSentinel || res.States[i].X[0] != k.want {
					t.Errorf("%s: reason %d, result %d, want %d", k.name, res.Reasons[i], res.States[i].X[0], k.want)
				}
				t.Logf("%-10s %6.0f MIPS", k.name, float64(res.States[i].Steps)/res.Ms[i]/1e3)
			}
			if mode == "dbt" && res.Stats["blacklistedBlocks"].(float64) != 0 {
				t.Errorf("stats: %v", res.Stats)
			}
		})
	}
}

// TestEngineRandomLoops runs loops of random instructions taken from the hardware
// vectors, so that values stay in Wasm locals between them, and compares the tiers.
func TestEngineRandomLoops(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var pool []uint32
	for _, v := range loadHWVectors(t) {
		in := v.word
		if isLoadStore(in) {
			if in>>28&3 == 0 && in&(1<<23) != 0 && in&(1<<26) != 0 { // post-indexed structures would move X15
				continue
			}
			if in>>27&7 == 5 && in>>23&1 == 1 || in>>27&7 == 7 && in>>24&1 == 0 && in>>21&1 == 0 && in>>10&1 == 1 {
				continue // pre/post index
			}
		} else if r := in & 31; r >= 14 && r != 31 {
			continue // keep the base, the index and the loop counter intact
		}
		pool = append(pool, in)
	}
	var image []byte
	var runs []engineRun
	for n := 0; n < 400; n++ {
		st := hwInputState(uint32(100000+n), true)
		st.PC = mem.ImageBase + uint64(len(image))
		st.SP, st.X[30], st.SentinelPC = testStackTop, mem.SentinelRet, mem.SentinelRet
		st.X[15] = mem.HeapBase + testPageSize/2
		for k := range st.V {
			for j, v := range st.V[k] {
				if hasNaN(v) {
					st.V[k][j] = 0
				}
			}
		}
		body := []uint32{0xd2800000 | 40<<5 | 28} // movz x28, #40
		size := 4 + rng.Intn(20)
		for i := 0; i < size; i++ {
			body = append(body, pool[rng.Intn(len(pool))])
		}
		body = append(body, 0xd100079c, // sub x28, x28, #1
			0xb5000000|uint32(-(size+1)&0x7ffff)<<5|28, // cbnz x28, loop
			0xd65f03c0)
		image = append(image, words(body...)...)
		runs = append(runs, engineRun{State: st, Space: 1, Repeat: 1})
	}
	t.Run("precise", func(t *testing.T) { // the same loops for a guest that reads FPSR
		precise := slices.Clone(runs)
		for i := range precise {
			st := &precise[i].State
			st.FPMode = arm64cpp.FPExact
			if i%2 == 1 {
				st.FPSR = 0x10 // IXC, the usual state after some arithmetic
			}
			if i%8 == 7 {
				st.FPMode, st.FPCR = st.FPMode|arm64cpp.FPControl, uint32(i>>3&7)<<22 // rounding, flushing
			}
		}
		want, got := runEngine(t, "tier1", image, precise), runEngine(t, "dbt", image, precise)
		for i := range precise {
			w, g := want.States[i], got.States[i]
			if want.Reasons[i] != got.Reasons[i] || w.X != g.X || w.V != g.V || w.NZCV != g.NZCV || w.FPSR != g.FPSR || w.PC != g.PC || w.Steps != g.Steps {
				t.Errorf("loop %d at %#x: tiers disagree\ntier-1 %+v\ntier-2 %+v", i, precise[i].State.PC, w, g)
			}
		}
		if t1, t2 := got.Stats["tier1Steps"].(float64), got.Stats["tier2Steps"].(float64); t2 < t1/4 {
			t.Errorf("%v steps in tier-1, %v in tier-2", t1, t2)
		}
	})
	want, got := runEngine(t, "tier1", image, runs), runEngine(t, "dbt", image, runs)
	compared := 0
	for i := range runs {
		w, g := want.States[i], got.States[i]
		if slices.ContainsFunc(w.V[:], func(q [2]uint64) bool { return hasNaN(q[0]) || hasNaN(q[1]) }) {
			continue
		}
		compared++
		if want.Reasons[i] != got.Reasons[i] || w.X != g.X || w.V != g.V || w.NZCV != g.NZCV || w.PC != g.PC || w.Steps != g.Steps {
			t.Errorf("loop %d at %#x: tiers disagree\ntier-1 %+v\ntier-2 %+v", i, runs[i].State.PC, w, g)
		}
	}
	if compared < 50 {
		t.Errorf("only %d loops without NaN", compared)
	}
	if n := got.Stats["compiledBlocks"].(float64); n < 400 {
		t.Errorf("only %v regions compiled", n)
	}
	t.Logf("%d of %d loops compared", compared, len(runs))
}

// HarmonyOS modules map different code at the same address, and guests may
// replace code they have already run. Compiled regions must follow.
func TestEngineCodeIdentity(t *testing.T) {
	ret := func(v uint32) string { // movz x0, #v; ret
		return base64.StdEncoding.EncodeToString(words(0xd2800000|v<<5, 0xd65f03c0))
	}
	image := append(words(0, 0, 0, 0), words(0xd50b7520, 0xd5033fdf, 0xd65f03c0)...) // at 16: ic ivau, x0; isb; ret
	fn := startState(0)
	flush := startState(16)
	flush.X[0] = mem.ImageBase
	runs := []engineRun{
		{State: fn, Space: 1, Repeat: 300, Patch: ret(1)},
		{State: fn, Space: 2, Repeat: 300, Patch: ret(2)}, // another address space
		{State: fn, Space: 1, Repeat: 1, Patch: ret(1)},
		{State: fn, Space: 1, Repeat: 300, Patch: ret(3), Invalidate: []uint64{mem.ImageBase, mem.ImageBase + 4096}}, // remapped
		{State: flush, Space: 1, Repeat: 1, Patch: ret(4)},
		{State: fn, Space: 1, Repeat: 1}, // rewritten in place, then IC IVAU
	}
	want := []uint64{1, 2, 1, 3, mem.ImageBase, 4}
	res := runEngine(t, "dbt", image, runs)
	for i := range runs {
		if res.Reasons[i] != arm64cpp.ExitRetSentinel || res.States[i].X[0] != want[i] {
			t.Errorf("run %d: reason %d, X0 = %#x, want %#x", i, res.Reasons[i], res.States[i].X[0], want[i])
		}
	}
	if n := res.Stats["compiledBlocks"].(float64); n < 3 {
		t.Errorf("only %v regions compiled: %v", n, res.Stats)
	}
}

// Pointers are never signed here, so signing leaves them alone and LDRAA/LDRAB
// are plain loads with a scaled signed offset.
func TestPointerAuthentication(t *testing.T) {
	image := words(
		0xd2800000|100<<5|28, // movz x28, #100
		// loop:
		0xaa0103e2,                          // mov x2, x1
		0xdac10062,                          // pacia x2, x3
		0xdac11062,                          // autia x2, x3
		0xdac143e2,                          // xpaci x2
		0xf8202440,                          // ldraa x0, [x2, #16]
		0xf8a02c44,                          // ldrab x4, [x2, #16]!
		0xf87ff445,                          // ldraa x5, [x2, #-8]
		0xd100079c,                          // sub x28, x28, #1
		0xb5000000|uint32(-8&0x7ffff)<<5|28, // cbnz x28, loop
		0xd65f03c0,
	)
	const at = mem.HeapBase + 64
	check := func(t *testing.T, x []uint64) {
		t.Helper()
		if x[0] != at+16 || x[4] != at+16 || x[5] != at+8 || x[2] != at+16 {
			t.Errorf("x0=%#x x4=%#x x5=%#x x2=%#x", x[0], x[4], x[5], x[2])
		}
	}
	// The loop first stores each address at itself, so a load names its address.
	var prologue []byte
	for off := uint32(0); off < 32; off += 8 {
		prologue = append(prologue, words(0x91000000|off<<10|1<<5|6, 0xf90000c6)...) // add x6, x1, #off; str x6, [x6]
	}
	image = append(prologue, image...)
	st := startState(0)
	st.X[1], st.X[3] = at, 0x1234
	for _, mode := range []string{"tier1", "dbt"} {
		t.Run(mode, func(t *testing.T) {
			res := runEngine(t, mode, image, []engineRun{{State: st, Space: 1, Repeat: 3}})
			if res.Reasons[0] != arm64cpp.ExitRetSentinel {
				t.Fatalf("reason %d", res.Reasons[0])
			}
			check(t, res.States[0].X[:])
		})
	}
	t.Run("go", func(t *testing.T) {
		m := mem.New()
		m.Map(mem.ImageBase, image, "image")
		c := New(m, nil)
		c.syncFromCpp(&st)
		for n := 0; c.PC != mem.SentinelRet; n++ {
			next := c.PC + 4
			if err := c.exec(m.Read32(c.PC), &next); err != nil || n > 2000 {
				t.Fatalf("pc %#x, step %d: %v", c.PC, n, err)
			}
			c.PC = next
		}
		check(t, c.X[:])
	})
}

// TestEngineRareFloatingPoint runs a loop whose every multiply-add is a case compiled
// code leaves to Tier-1. The engine has to notice and compile that case inline.
func TestEngineRareFloatingPoint(t *testing.T) {
	image := words(
		0x1f020020, // loop: fmadd s0, s1, s2, s0
		0x4e25cc83, // fmla v3.4s, v4.4s, v5.4s
		0xf1000400, // subs x0, x0, #1
		0x54ffffa1, // b.ne loop
		0xd65f03c0,
	)
	const nan, one, half = 0xffc12345, 0x3f800000, 0x33800000 // half: 2^-24, a tie when added to 1
	st := startState(0)
	st.X[0] = 200_000
	st.V[0][0], st.V[1][0], st.V[2][0] = one, nan, one
	for i := range 2 {
		st.V[3][i], st.V[4][i], st.V[5][i] = one<<32|one, one<<32|one, half<<32|half
	}
	for _, mode := range []string{"tier1", "dbt"} {
		t.Run(mode, func(t *testing.T) {
			res := runEngine(t, mode, image, []engineRun{{State: st, Space: 1, Repeat: 1}})
			got := res.States[0]
			if res.Reasons[0] != arm64cpp.ExitRetSentinel || got.Steps != 800_001 {
				t.Fatalf("reason %d after %d steps", res.Reasons[0], got.Steps)
			}
			if got.V[0] != [2]uint64{nan} || got.V[3] != [2]uint64{one<<32 | one, one<<32 | one} {
				t.Errorf("v0=%x v3=%x", got.V[0], got.V[3])
			}
			if t2 := res.Stats["tier2Steps"].(float64); mode == "dbt" && t2 < 700_000 {
				t.Errorf("only %.0f steps in compiled code", t2)
			}
		})
	}
}

// TestEnginePreciseFlags raises one flag after the other in a hot loop that has long been
// compiled, and reads FPSR only at the end.
func TestEnginePreciseFlags(t *testing.T) {
	image := words(
		0xd51b443f, // msr fpsr, xzr
		0x1e612803, // loop: fadd d3, d0, d1
		0x1e610804, // fmul d4, d0, d1
		0x1e621805, // fdiv d5, d0, d2
		0x1e622020, // fcmp d1, d2
		0x9a9f07e6, // cset x6, ne
		0x9e780087, // fcvtzs x7, d4
		0x0b0600a5, // add w5, w5, w6
		0xf1000400, // subs x0, x0, #1
		0x54ffff01, // b.ne loop
		0xd53b4422, // mrs x2, fpsr
		0xd65f03c0,
	)
	const one, third, huge, tiny = 0x3ff0000000000000, 0x3fd5555555555555, 0x7fe0000000000000, 0x0010000000000000
	for _, tc := range []struct {
		name    string
		a, b, c uint64
		want    uint64
	}{
		{"exact", one, one, one, 0},
		{"inexact", one, third, third, 0x10},
		{"overflow", huge, huge, one, 0x15}, // and the conversion of infinity is invalid
		{"underflow", tiny, third, one, 0x18},
		{"divide by zero", one, third, 0, 0x12},
		{"invalid", one, one, 0x7ff0000000000001, 0x01},
	} {
		st := startState(0)
		st.X[0], st.V[0][0], st.V[1][0], st.V[2][0] = 2000, tc.a, tc.b, tc.c
		for _, mode := range []string{"tier1", "dbt"} {
			res := runEngine(t, mode, image, []engineRun{{State: st, Space: 1, Repeat: 1}})
			if got := res.States[0].X[2]; got != tc.want {
				t.Errorf("%s, %s: fpsr %#x, want %#x", tc.name, mode, got, tc.want)
			}
			if t2 := res.Stats["tier2Steps"].(float64); mode == "dbt" && t2 < 17000 {
				t.Errorf("%s: only %.0f steps in compiled code", tc.name, t2)
			}
		}
	}
}

// TestEngineFJCVTZSFlags compares with flags recorded on an Apple M3.
func TestEngineFJCVTZSFlags(t *testing.T) {
	image := words(
		0xd51b4401, // msr fpcr, x1
		0xd51b443f, // loop: msr fpsr, xzr
		0x1e7e0003, // fjcvtzs w3, d0
		0xd53b4422, // mrs x2, fpsr
		0xf1000400, // subs x0, x0, #1
		0x54ffff81, // b.ne loop
		0xd51b441f, // msr fpcr, xzr
		0xd65f03c0,
	)
	const flush = 1 << 24
	for _, tc := range []struct{ in, fpcr, val, flags uint64 }{
		{0, 0, 0, 0},
		{1 << 63, 0, 0, 0},
		{1, 0, 0, 0x10},
		{1, flush, 0, 0x80},
		{0x3ff8000000000000, 0, 1, 0x10},
		{0x41dfffffffe00000, 0, 0x7fffffff, 0x10},
		{0x41e0000000000000, 0, 0x80000000, 0x01},
		{0xc1e0000000000000, 0, 0x80000000, 0},
		{0xc1e0000000100000, 0, 0x80000000, 0x10},
		{0xc1e0000000200000, 0, 0x7fffffff, 0x01},
		{0x4330000000000001, 0, 1, 0x01},
		{0x7fe0000000000000, 0, 0, 0x01},
		{0x7ff0000000000000, 0, 0, 0x01},
		{0x7ff8000000000000, 0, 0, 0x01},
	} {
		st := startState(0)
		st.X[0], st.X[1], st.V[0][0] = 200, tc.fpcr, tc.in
		for _, mode := range []string{"tier1", "dbt"} {
			got := runEngine(t, mode, image, []engineRun{{State: st, Space: 1, Repeat: 1}}).States[0]
			if got.X[3] != tc.val || got.X[2] != tc.flags {
				t.Errorf("%#x, fpcr %#x, %s: %#x with flags %#x, want %#x with %#x", tc.in, tc.fpcr, mode, got.X[3], got.X[2], tc.val, tc.flags)
			}
		}
	}
}

// TestEngineFloatingPointControl changes FPCR and reads FPSR inside a hot loop.
func TestEngineFloatingPointControl(t *testing.T) {
	image := words(
		0xd51b443f, // loop: msr fpsr, xzr
		0xd51b4401, // msr fpcr, x1
		0x1e222823, // fadd s3, s1, s2
		0xd53b4422, // mrs x2, fpsr
		0xd51b441f, // msr fpcr, xzr
		0x1e222824, // fadd s4, s1, s2
		0xd53b4403, // mrs x3, fpcr
		0xf1000400, // subs x0, x0, #1
		0x54ffff01, // b.ne loop
		0xd65f03c0,
	)
	st := startState(0)
	st.X[0], st.X[1] = 3000, 1<<22|0xff00 // towards plus infinity; the trap enables do not exist
	st.V[1][0], st.V[2][0] = 0x3f800000, 0x30800000
	check := func(t *testing.T, st *arm64cpp.CPUState) {
		if st.V[3][0] != 0x3f800001 || st.V[4][0] != 0x3f800000 || st.X[2] != 0x10 || st.X[3] != 0 {
			t.Errorf("s3=%x s4=%x fpsr=%x fpcr=%x", st.V[3][0], st.V[4][0], st.X[2], st.X[3])
		}
	}
	for _, mode := range []string{"tier1", "dbt"} {
		t.Run(mode, func(t *testing.T) {
			res := runEngine(t, mode, image, []engineRun{{State: st, Space: 1, Repeat: 2}})
			check(t, &res.States[0])
		})
	}
	t.Run("native", func(t *testing.T) {
		if !arm64cpp.Available() {
			t.Skip("arm64cpp cgo not available")
		}
		m := mem.New()
		m.Map(mem.ImageBase, image, "image")
		c := New(m, nil)
		start := st
		c.syncFromCpp(&start)
		if err := c.RunUntil(mem.SentinelRet); err != nil {
			t.Fatal(err)
		}
		var end arm64cpp.CPUState
		c.syncToCpp(&end, 0)
		check(t, &end)
	})
}
