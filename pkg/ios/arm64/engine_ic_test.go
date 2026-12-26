package arm64

import (
	"encoding/base64"
	"encoding/binary"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const icTable = 0x800 // image offset of the method table

// virtualCalls is a loop of X1 calls through a pseudo-random entry (masked by X2) of
// the table at X3, followed by `methods` different callees and the table itself. Every
// third callee reaches its last part with BR.
func virtualCalls(methods int) []byte {
	image := words(
		0xaa1e03f4, // mov x20, x30
		0xd28838e8, // mov x8, #0x41c7
		0xf2a9cda8, // movk x8, #0x4e6d, lsl #16
		// loop:
		0x9b0820a5, // madd x5, x5, x8, x8
		0xd354fca4, // lsr x4, x5, #20
		0x8a020084, // and x4, x4, x2
		0xf8647866, // ldr x6, [x3, x4, lsl #3]
		0xf1000c9f, // cmp x4, #3
		0xd63f00c0, // blr x6
		0x9a809400, // cinc x0, x0, hi
		0xd1000421, // sub x1, x1, #1
		0xb5ffff01, // cbnz x1, loop
		0xaa1403fe, // mov x30, x20
		0xd65f03c0, // ret
	)
	table := make([]byte, 8*methods)
	for i := range methods {
		binary.LittleEndian.PutUint64(table[8*i:], mem.ImageBase+uint64(len(image)))
		movz := 0xd2800007 | uint32(i+1)<<5 // mov x7, #i+1
		if i%3 == 2 {
			image = append(image, words(movz,
				0x10000049, // adr x9, .+8
				0xd61f0120, // br x9
				0x93c01c00, // ror x0, x0, #7
				0x8b070000, // add x0, x0, x7
				0xd65f03c0)...)
		} else {
			image = append(image, words(movz,
				0x9b081c00, // madd x0, x0, x8, x7
				0xca403400, // eor x0, x0, x0, lsr #13
				0xd65f03c0)...)
		}
	}
	image = append(image, make([]byte, icTable-len(image))...)
	return append(image, table...)
}

func virtualRun(count, mask, first uint64) engineRun {
	st := startState(0)
	st.X[1], st.X[2], st.X[3], st.X[5] = count, mask, mem.ImageBase+icTable+8*first, 1
	return engineRun{State: st, Space: 1, Repeat: 1}
}

func compareTiers(t *testing.T, image []byte, runs []engineRun) engineResult {
	t.Helper()
	want, got := runEngine(t, "tier1", image, runs), runEngine(t, "dbt", image, runs)
	for i := range runs {
		w, g := want.States[i], got.States[i]
		if want.Reasons[i] != arm64cpp.ExitRetSentinel || got.Reasons[i] != want.Reasons[i] ||
			w.X != g.X || w.NZCV != g.NZCV || w.PC != g.PC || w.SP != g.SP || w.Steps != g.Steps {
			t.Errorf("run %d: tiers disagree\ntier-1 %d %+v\ntier-2 %d %+v", i, want.Reasons[i], w, got.Reasons[i], g)
		}
	}
	return got
}

// An indirect call with a few targets stays inside its region; one with many goes
// through the dispatcher and stops asking for new translations.
func TestEngineInlineCache(t *testing.T) {
	const calls = 200000
	for _, tc := range []struct {
		name     string
		methods  int
		maxExits float64 // regions entered per call
		minExits float64
	}{
		{"monomorphic", 1, 0.02, 0},
		{"bimorphic", 2, 0.02, 0},
		{"polymorphic", 4, 0.02, 0},
		{"megamorphic8", 8, 3, 1},
		{"megamorphic32", 32, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := compareTiers(t, virtualCalls(tc.methods), []engineRun{virtualRun(calls, uint64(tc.methods-1), 0)})
			exits := res.Stats["tier2Calls"].(float64) / calls
			if exits > tc.maxExits || exits < tc.minExits {
				t.Errorf("%.3f region entries per call, want %v..%v", exits, tc.minExits, tc.maxExits)
			}
			if n := res.Stats["icRecompiles"].(float64); n > 4 {
				t.Errorf("%v recompilations", n)
			}
			t.Logf("%.4f region entries per call, stats %v", exits, res.Stats)
		})
	}
}

// The targets of a call site change while its region is running, and later the code of
// one inlined callee changes too.
func TestEngineInlineCachePhases(t *testing.T) {
	image := virtualCalls(16)
	callee := binary.LittleEndian.Uint64(image[icTable:]) - mem.ImageBase
	patched := virtualRun(100000, 0, 0)
	patched.Patch = base64.StdEncoding.EncodeToString(words(0xd2800007 | 99<<5)) // mov x7, #99
	patched.PatchAt = int(callee)
	patched.Invalidate = []uint64{mem.ImageBase + callee, mem.ImageBase + callee + 4}
	res := compareTiers(t, image, []engineRun{
		virtualRun(100000, 0, 0),
		virtualRun(100000, 1, 0),
		virtualRun(100000, 1, 2), // four targets by now
		virtualRun(100000, 15, 0),
		virtualRun(100000, 0, 9),
		patched,
	})
	if n := res.Stats["icRecompiles"].(float64); n < 2 || n > 12 {
		t.Errorf("%v recompilations", n)
	}
	if n := res.Stats["invalidations"].(float64); n != 1 {
		t.Errorf("%v invalidations", n)
	}
	t.Logf("stats %v", res.Stats)
}

// A single-block region whose indirect branch targets its own entry must compile cleanly.
func TestEngineInlineCacheSingleBlockSelf(t *testing.T) {
	// Loop: sub x0, x0, #1; cbz x0, +8; br x1 (where x1 == entry); ret
	// Single-block variant: sub x0, x0, #1; csel x2, x30, x1, eq (subs x0, x0, #1; csel x2, x30, x1, eq; br x2)
	image := words(
		0xf1000400, // subs x0, x0, #1
		0x9a8103c2, // csel x2, x30, x1, eq
		0xd61f0040, // br x2
	)
	st := startState(0)
	st.X[0] = 200
	st.X[1] = mem.ImageBase
	res := compareTiers(t, image, []engineRun{{State: st, Space: 1, Repeat: 4}})
	if res.Stats["compileErrors"].(float64) != 0 || res.Stats["blacklistedBlocks"].(float64) != 0 {
		t.Fatalf("single-block self-IC failed: %v", res.Stats)
	}
}
