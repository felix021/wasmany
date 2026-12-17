package vm

import (
	"encoding/json"
	"math"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/cpu/dalvikcpp"
)

func makeSyntheticMethod(name string, numRegs, insSize uint16, params []string, retType string, insns []uint16) *Method {
	cls := &Class{Descriptor: "Ltest/Synthetic;", InitState: 2}
	return &Method{
		Class:       cls,
		Name:        name,
		Descriptor:  "()V",
		Params:      params,
		ReturnType:  retType,
		AccessFlags: dex.AccStatic | dex.AccPublic,
		Code: &dex.CodeItem{
			RegistersSize: numRegs,
			InsSize:       insSize,
			Insns:         insns,
		},
	}
}

// Helper encoders for Dalvik instructions
func op12x(op byte, dst, src uint16) uint16 {
	return uint16(op) | ((dst & 0xf) << 8) | ((src & 0xf) << 12)
}
func op11x(op byte, reg uint16) uint16 {
	return uint16(op) | ((reg & 0xff) << 8)
}
func opGoto(off int8) uint16 {
	return 0x28 | (uint16(uint8(off)) << 8)
}
func op11n(op byte, dst uint16, lit int8) uint16 {
	return uint16(op) | ((dst & 0xf) << 8) | ((uint16(lit) & 0xf) << 12)
}
func op21s(op byte, dst uint16, lit int16) []uint16 {
	return []uint16{uint16(op) | ((dst & 0xff) << 8), uint16(lit)}
}
func op22t(op byte, a, b uint16, off int16) []uint16 {
	return []uint16{uint16(op) | ((a & 0xf) << 8) | ((b & 0xf) << 12), uint16(off)}
}
func op21t(op byte, a uint16, off int16) []uint16 {
	return []uint16{uint16(op) | ((a & 0xff) << 8), uint16(off)}
}
func op23x(op byte, dst, b, c uint16) []uint16 {
	return []uint16{uint16(op) | ((dst & 0xff) << 8), (b & 0xff) | ((c & 0xff) << 8)}
}
func op22b(op byte, dst, src uint16, lit int8) []uint16 {
	return []uint16{uint16(op) | ((dst & 0xff) << 8), (src & 0xff) | (uint16(uint8(lit)) << 8)}
}
func op22s(op byte, dst, src uint16, lit int16) []uint16 {
	return []uint16{uint16(op) | ((dst & 0xf) << 8) | ((src & 0xf) << 12), uint16(lit)}
}

func appendInsns(dst []uint16, parts ...any) []uint16 {
	for _, p := range parts {
		switch x := p.(type) {
		case uint16:
			dst = append(dst, x)
		case []uint16:
			dst = append(dst, x...)
		}
	}
	return dst
}

func runDiff(t *testing.T, name string, m *Method, argsFn func(v *VM) []Val, checkExtra func(t *testing.T, label string, v *VM, args []Val)) {
	t.Helper()
	if !dalvikcpp.Available() {
		t.Skip("dalvikcpp cgo unavailable")
	}

	vGo := New()
	vGo.DisableCpp = true
	defer vGo.Close()
	argsGo := argsFn(vGo)
	resGo, excGo := vGo.ExecMethod(m, nil, argsGo)

	vCpp := New()
	vCpp.ForceCpp = true
	defer vCpp.Close()
	argsCpp := argsFn(vCpp)
	resCpp, excCpp := vCpp.ExecMethod(m, nil, argsCpp)

	if (excGo == nil) != (excCpp == nil) {
		t.Fatalf("%s: exc mismatch go=%v cpp=%v", name, excGo, excCpp)
	}
	if excGo != nil && excCpp != nil {
		if excGo.Class.Descriptor != excCpp.Class.Descriptor {
			t.Fatalf("%s: exc class mismatch go=%s cpp=%s", name, excGo.Class.Descriptor, excCpp.Class.Descriptor)
		}
	} else {
		if resGo.I != resCpp.I || (resGo.Ref == nil) != (resCpp.Ref == nil) {
			t.Fatalf("%s: result mismatch go=(I=%d ref=%v) cpp=(I=%d ref=%v)", name, resGo.I, resGo.Ref != nil, resCpp.I, resCpp.Ref != nil)
		}
	}
	if vGo.Steps != vCpp.Steps {
		t.Fatalf("%s: step count mismatch go=%d cpp=%d (cppSteps=%d)", name, vGo.Steps, vCpp.Steps, vCpp.CppSteps)
	}
	if vCpp.CppSteps == 0 {
		t.Fatalf("%s: expected CppSteps > 0, got 0", name)
	}
	if checkExtra != nil {
		checkExtra(t, "go", vGo, argsGo)
		checkExtra(t, "cpp", vCpp, argsCpp)
	}
}

func TestDalvikCppDifferentialOpcodes(t *testing.T) {
	// 1. Integer ALU loop + bit ops + shifts + INT32_MIN / -1 + INT32_MIN % -1
	insns1 := appendInsns(nil,
		op21s(0x13, 0, 0),            // v0 = 0 (acc)
		op21s(0x13, 1, 1),            // v1 = 1 (i)
		op21s(0x13, 2, 200),          // v2 = 200 (n)
		// loop @ pc=6:
		op22t(0x35, 1, 2, 13),        // if-ge v1, v2 -> exit (pc=19)
		op22b(0xd8, 3, 1, 7),         // v3 = v1 + 7
		op23x(0x92, 3, 3, 1),         // v3 = v3 * v1
		op22b(0xe0, 4, 3, 3),         // v4 = v3 << 3
		op22b(0xe2, 5, 3, 2),         // v5 = v3 >>> 2
		op12x(0xb7, 4, 5),            // v4 ^= v5
		op12x(0xb0, 0, 4),            // v0 += v4
		op22b(0xd8, 1, 1, 1),         // v1 += 1
		opGoto(-12),                  // goto -12 (pc=6)
		// pc=19: INT32_MIN / -1 and INT32_MIN % -1
		op21s(0x15, 6, -32768),       // const/high16 v6, 0x80000000 (INT32_MIN)
		op11n(0x12, 7, -1),           // const/4 v7, -1
		op23x(0x93, 8, 6, 7),         // v8 = INT32_MIN / -1 == INT32_MIN
		op23x(0x94, 9, 6, 7),         // v9 = INT32_MIN % -1 == 0
		op12x(0xb7, 0, 8),            // v0 ^= v8
		op12x(0xb0, 0, 9),            // v0 += v9
		op11x(0x0f, 0),               // return v0
	)
	runDiff(t, "int_alu_and_edge", makeSyntheticMethod("intAlu", 10, 0, nil, "I", insns1),
		func(v *VM) []Val { return nil }, nil)

	// 2. Div-by-zero must fall back to Go ArithmeticException with exact step count
	insnsDiv0 := appendInsns(nil,
		op11n(0x12, 0, 7),
		op11n(0x12, 1, 0),
		op23x(0x93, 2, 0, 1), // div-int by zero
		op11x(0x0f, 2),
	)
	runDiff(t, "div_by_zero", makeSyntheticMethod("div0", 4, 0, nil, "I", insnsDiv0),
		func(v *VM) []Val { return nil }, nil)

	// 3. Long + Double + Float + NaN cmpl/cmpg + saturating float-to-int/long casts
	insnsFP := appendInsns(nil,
		op21s(0x16, 0, 100),      // const-wide/16 v0, 100
		op21s(0x16, 2, -7),       // const-wide/16 v2, -7
		op23x(0x9d, 4, 0, 2),     // mul-long v4, v0, v2 (-700)
		op23x(0x9e, 4, 4, 2),     // div-long v4, v4, v2 (100)
		op12x(0x86, 6, 4),        // long-to-double v6, v4 (100.0)
		op12x(0x80, 6, 6),        // neg-double v6, v6 (-100.0)
		op23x(0xab, 6, 6, 6),     // add-double v6, v6, v6 (-200.0)
		op12x(0x8c, 8, 6),        // double-to-float v8, v6 (-200.0f)
		op23x(0xa9, 9, 8, 8),     // div-float v9, v8, v8 (1.0f)
		op11n(0x12, 10, 0),       // const/4 v10, 0 (0.0f)
		op23x(0xa9, 11, 10, 10),  // 0.0f / 0.0f = NaN
		op23x(0x2d, 12, 11, 9),   // cmpl-float(NaN, 1.0f) = -1
		op23x(0x2e, 13, 11, 9),   // cmpg-float(NaN, 1.0f) = +1
		op12x(0x87, 14, 11),      // float-to-int(NaN) = 0
		op12x(0x8a, 15, 6),       // double-to-int(-200.0) = -200
		op12x(0xb0, 15, 12),      // -201
		op12x(0xb0, 15, 13),      // -200
		op12x(0xb0, 15, 14),      // -200
		op11x(0x0f, 15),
	)
	runDiff(t, "long_float_double_nan", makeSyntheticMethod("fpTest", 16, 0, nil, "I", insnsFP),
		func(v *VM) []Val { return nil }, nil)

	// 4. Primitive arrays (byte[] + int[]) with array-length, aget*, aput*, and OOB fallback
	// Params: p0=v4 (byte[]), p1=v5 (int[])
	insnsArr := appendInsns(nil,
		op12x(0x21, 0, 4),        // pc=0: v0 = p0.length
		op11n(0x12, 1, 0),        // pc=1: v1 = 0 (i)
		op11n(0x12, 2, 0),        // pc=2: v2 = 0 (sum)
		// loop @ pc=3:
		op22t(0x35, 1, 0, 12),    // pc=3: if-ge v1, v0 -> pc=15
		op23x(0x48, 3, 4, 1),     // pc=5: aget-byte v3, p0[v1]
		op22b(0xdf, 3, 3, 0x5a),  // pc=7: xor-int/lit8 v3, v3, 0x5a
		op23x(0x4f, 3, 4, 1),     // pc=9: aput-byte v3, p0[v1]
		op23x(0x4b, 3, 5, 1),     // pc=11: aput v3, p1[v1]
		op12x(0xb0, 2, 3),        // pc=13: v2 += v3
		op22b(0xd8, 1, 1, 1),     // pc=14: v1 += 1 (wait: width 2!)
	)
	// Recompute exact branch target cleanly:
	insnsArr = appendInsns(nil,
		op12x(0x21, 0, 4),                  // pc=0 (w=1): v0 = p0.length
		op11n(0x12, 1, 0),                  // pc=1 (w=1): v1 = 0
		op11n(0x12, 2, 0),                  // pc=2 (w=1): v2 = 0
		op22t(0x35, 1, 0, 14),              // pc=3 (w=2): if-ge v1, v0 -> pc=17
		op23x(0x48, 3, 4, 1),               // pc=5 (w=2): aget-byte v3, p0[v1]
		op22b(0xdf, 3, 3, 0x5a),            // pc=7 (w=2): xor-int/lit8 v3, v3, 0x5a
		op23x(0x4f, 3, 4, 1),               // pc=9 (w=2): aput-byte v3, p0[v1]
		op23x(0x4b, 3, 5, 1),               // pc=11 (w=2): aput v3, p1[v1]
		op12x(0xb0, 2, 3),                  // pc=13 (w=1): v2 += v3
		op22b(0xd8, 1, 1, 1),               // pc=14 (w=2): v1 += 1
		opGoto(-13),                        // pc=16 (w=1): goto pc=3 (16-13=3)
		op11x(0x0f, 2),                     // pc=17: return v2
	)
	runDiff(t, "prim_array_loop", makeSyntheticMethod("arrLoop", 6, 2, []string{"[B", "[I"}, "I", insnsArr),
		func(v *VM) []Val {
			ba := v.NewArray("[B", 128)
			ia := v.NewArray("[I", 128)
			for i := 0; i < 128; i++ {
				ba.Bytes()[i] = byte(i*3 - 64)
			}
			return []Val{RefVal(ba), RefVal(ia)}
		},
		func(t *testing.T, label string, v *VM, args []Val) {
			ba, ia := args[0].Ref, args[1].Ref
			for i := 0; i < 128; i++ {
				want := int8(byte(i*3-64)) ^ 0x5a
				if int8(ba.Bytes()[i]) != want || ia.Ints()[i] != int64(want) {
					t.Fatalf("%s: array mismatch at %d: byte=%d int=%d want=%d", label, i, int8(ba.Bytes()[i]), ia.Ints()[i], want)
				}
			}
		})

	// 5. packed-switch & sparse-switch
	// pc=0: packed-switch v0, +6 (tab @ pc=6)
	// pc=3: const/16 v1, 99; return v1 (pc=5)
	// pc=6: ident=0x0100, size=3, firstKey=10 (lo=10, hi=0), targets: +16 (pc=16), +19 (pc=19), +22 (pc=22)
	insnsSwitch := appendInsns(nil,
		[]uint16{0x002b, 6, 0}, // pc=0 (w=3): packed-switch v0, tab@6
		op21s(0x13, 1, 99),     // pc=3 (w=2): default v1=99
		op11x(0x0f, 1),         // pc=5 (w=1): return v1
		// pc=6: packed-switch-payload (4 + 3*2 = 10 code units -> ends at pc=16)
		[]uint16{0x0100, 3, 10, 0, 16, 0, 19, 0, 22, 0},
		op21s(0x13, 1, 100), op11x(0x0f, 1), // pc=16: case 10 -> 100
		op21s(0x13, 1, 200), op11x(0x0f, 1), // pc=19: case 11 -> 200
		op21s(0x13, 1, 300), op11x(0x0f, 1), // pc=22: case 12 -> 300
	)
	mSw := makeSyntheticMethod("packedSw", 2, 1, []string{"I"}, "I", insnsSwitch)
	// Notice insSize=1, regs=2 => param p0 is in v1! Move p0->v0 or set insSize=2? Easier: use reg 1 in packed-switch!
	insnsSwitch[0] = 0x012b // packed-switch v1
	for _, k := range []int32{9, 10, 11, 12, 13} {
		k := k
		runDiff(t, "packed_switch", mSw, func(v *VM) []Val { return []Val{IntVal(k)} }, nil)
	}

	// 6. Object reference comparison (if-eq, if-ne, if-eqz, if-nez) + move-object + return-object
	// p0=v2, p1=v3
	insnsRef := appendInsns(nil,
		op21t(0x38, 2, 5),  // pc=0 (w=2): if-eqz v2 -> pc=5 (return p1)
		op22t(0x32, 2, 3, 3), // pc=2 (w=2): if-eq v2, v3 -> pc=5 (return p1)
		op11x(0x11, 2),     // pc=4 (w=1): return-object v2
		op12x(0x07, 0, 3),  // pc=5 (w=1): move-object v0, v3
		op11x(0x11, 0),     // pc=6 (w=1): return-object v0
	)
	mRef := makeSyntheticMethod("refCmp", 4, 2, []string{"Ljava/lang/Object;", "Ljava/lang/Object;"}, "Ljava/lang/Object;", insnsRef)
	runDiff(t, "ref_cmp_diff", mRef, func(v *VM) []Val {
		return []Val{RefVal(v.NewString("a")), RefVal(v.NewString("b"))}
	}, nil)
	runDiff(t, "ref_cmp_null", mRef, func(v *VM) []Val {
		return []Val{NullVal(), RefVal(v.NewString("b"))}
	}, nil)
}

func TestDalvikTier2DBTInNodeV8(t *testing.T) {
	if !dalvikcpp.Available() {
		t.Skip("dalvikcpp cgo unavailable")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}

	// Build 3 realistic hot loops:
	// (A) Tight integer LCG/mix loop (200,000 iters)
	insnsInt := appendInsns(nil,
		op21s(0x13, 0, 12345),              // pc=0 (w=2): v0 = acc
		op11n(0x12, 1, 0),                  // pc=2 (w=1): v1 = i
		// loop @ pc=3: p0=v3 is n
		op22t(0x35, 1, 3, 12),              // pc=3 (w=2): if-ge v1, v3 -> pc=15
		op22s(0xd2, 2, 0, 16645),           // pc=5 (w=2): v2 = v0 * 16645
		op22b(0xd8, 2, 2, 101),             // pc=7 (w=2): v2 += 101
		op22b(0xe2, 0, 0, 5),               // pc=9 (w=2): v0 = v0 >>> 5
		op12x(0xb7, 0, 2),                  // pc=11 (w=1): v0 ^= v2
		op22b(0xd8, 1, 1, 1),               // pc=12 (w=2): v1 += 1
		opGoto(-11),                        // pc=14 (w=1): goto pc=3
		op11x(0x0f, 0),                     // pc=15: return v0
	)
	mInt := makeSyntheticMethod("lcgLoop", 4, 1, []string{"I"}, "I", insnsInt)

	// (B) Two-array dot product + byte[] XOR (arr0 & arr1 inline cache!)
	// p0=v5 (byte[]), p1=v6 (int[])
	insnsArr := appendInsns(nil,
		op12x(0x21, 0, 5),                  // pc=0 (w=1)
		op11n(0x12, 1, 0),                  // pc=1 (w=1)
		op11n(0x12, 2, 0),                  // pc=2 (w=1)
		op22t(0x35, 1, 0, 15),              // pc=3 (w=2): if-ge v1, v0 -> pc=18
		op23x(0x48, 3, 5, 1),               // pc=5 (w=2): aget-byte v3, p0[v1]
		op23x(0x44, 4, 6, 1),               // pc=7 (w=2): aget v4, p1[v1]
		op12x(0xb2, 3, 4),                  // pc=9 (w=1): v3 *= v4
		op12x(0xb0, 2, 3),                  // pc=10 (w=1): v2 += v3
		op22b(0xdf, 3, 3, 0x33),            // pc=11 (w=2): v3 ^= 0x33
		op23x(0x4f, 3, 5, 1),               // pc=13 (w=2): aput-byte v3, p0[v1]
		op22b(0xd8, 1, 1, 1),               // pc=15 (w=2): v1 += 1
		opGoto(-14),                        // pc=17 (w=1): goto pc=3 (17-14=3)
		op11x(0x0f, 2),                     // pc=18 (w=1): return v2
	)
	mArr := makeSyntheticMethod("dotXor", 7, 2, []string{"[B", "[I"}, "I", insnsArr)

	// Compute Go ground truth
	vGo := New()
	vGo.DisableCpp = true
	defer vGo.Close()
	wantInt, exc := vGo.ExecMethod(mInt, nil, []Val{IntVal(200000)})
	if exc != nil {
		t.Fatalf("go lcgLoop exc=%v", exc)
	}
	wantIntSteps := vGo.Steps

	ba := vGo.NewArray("[B", 4096)
	ia := vGo.NewArray("[I", 4096)
	for i := 0; i < 4096; i++ {
		ba.Bytes()[i] = byte(i*7 + 13)
		ia.Ints()[i] = int64(i*3 - 1000)
	}
	vGo.Steps = 0
	wantArr, exc := vGo.ExecMethod(mArr, nil, []Val{RefVal(ba), RefVal(ia)})
	if exc != nil {
		t.Fatalf("go dotXor exc=%v", exc)
	}
	wantArrSteps := vGo.Steps

	// Also verify native C++ Tier-1 matches Go ground truth
	vCpp := New()
	vCpp.ForceCpp = true
	defer vCpp.Close()
	gotIntCpp, _ := vCpp.ExecMethod(mInt, nil, []Val{IntVal(200000)})
	if gotIntCpp.Int() != wantInt.Int() || vCpp.Steps != wantIntSteps {
		t.Fatalf("cgo Tier-1 lcgLoop mismatch: got=(%d, %d) want=(%d, %d)", gotIntCpp.Int(), vCpp.Steps, wantInt.Int(), wantIntSteps)
	}

	// Verify Tier-2 Wasm DBT compiles cleanly via cgo CompileDBT AND executes identically inside Node.js V8
	// using the REAL web/runtime/dalvik_core.wasm + web/runtime/dalvik-engine.js!
	ctx := &dalvikcpp.ExecContext{}
	ctx.State.NumRegs = 4
	wasmInt := dalvikcpp.CompileDBT(ctx, insnsInt, 3, 384)
	if len(wasmInt) == 0 {
		t.Fatalf("CompileDBT returned 0 bytes for lcgLoop")
	}
	ctx.State.NumRegs = 7
	wasmArr := dalvikcpp.CompileDBT(ctx, insnsArr, 3, 384)
	if len(wasmArr) == 0 {
		t.Fatalf("CompileDBT returned 0 bytes for dotXor")
	}

	repoRoot, _ := filepath.Abs("../../..")
	coreWasmPath := filepath.Join(repoRoot, "web", "runtime", "dalvik_core.wasm")
	engineJSPath := filepath.Join(repoRoot, "web", "runtime", "dalvik-engine.js")

	payload, _ := json.Marshal(map[string]any{
		"coreWasmPath": coreWasmPath,
		"engineJSPath": engineJSPath,
		"insnsInt":     insnsInt,
		"insnsArr":     insnsArr,
		"wantInt":      wantInt.Int(),
		"wantIntSteps": wantIntSteps,
		"wantArr":      wantArr.Int(),
		"wantArrSteps": wantArrSteps,
		"wantByte0":    ba.Bytes()[0],
		"wantByte4095": ba.Bytes()[4095],
	})

	nodeScript := `
const fs = require('fs');
const zlib = require('zlib');
const cfg = JSON.parse(process.argv[1]);
const { initWasmAnyDalvikEngine } = require(cfg.engineJSPath);

(async () => {
  const mem = new WebAssembly.Memory({ initial: 32, maximum: 64 });
  const coreBytes = fs.existsSync(cfg.coreWasmPath) ? fs.readFileSync(cfg.coreWasmPath) : zlib.gunzipSync(fs.readFileSync(cfg.coreWasmPath + '.gz'));
  const eng = await initWasmAnyDalvikEngine(mem, coreBytes, {
    mode: 'dbt',
    onCompileError: (k, e) => { throw new Error('DBT compile error ' + k + ': ' + e); }
  });
  // Layout inside linear memory:
  // 0x010000: shadow stack (64KB, top=0x020000)
  // 0x020000: WasmAnyDalvikState (0x1330 bytes)
  // 0x022000: ProfileTable (32KB)
  // 0x02A000: ScratchArena (256KB)
  // 0x070000: insns buffer
  // 0x080000: byte[] (4096B)
  // 0x090000: int64[] (4096*8B)
  eng.setStackTop(0x020000);
  const dv = new DataView(mem.buffer);
  const u8 = new Uint8Array(mem.buffer);
  const u16 = new Uint16Array(mem.buffer);

  const ST = 0x020000;
  const PROF = 0x022000;
  const ARENA = 0x02A000;
  const ARENA_CAP = 256 * 1024;
  const CODE = 0x070000;

  function runCase(methodKey, insns, numRegs, initFn, maxSteps) {
    u8.fill(0, ST, ST + 0x1330);
    for (let i = 0; i < insns.length; i++) u16[(CODE >> 1) + i] = insns[i];
    dv.setBigUint64(ST + 0x1000, BigInt(CODE), true);
    dv.setUint32(ST + 0x1008, insns.length, true);
    dv.setUint32(ST + 0x100C, numRegs, true);
    dv.setUint32(ST + 0x1010, 0, true);
    dv.setBigUint64(ST + 0x1028, BigInt(methodKey), true);
    initFn(dv, u8, ST);
    const reason = eng.run(ST, PROF, ARENA, ARENA_CAP, maxSteps);
    const retReg = dv.getUint32(ST + 0x1018, true);
    const retVal = dv.getInt32(ST + retReg * 8, true);
    const steps = Number(dv.getBigUint64(ST + 0x1020, true));
    return { reason, retVal, steps };
  }

  // Case A: lcgLoop(200000)
  const rInt = runCase(1, cfg.insnsInt, 4, (dv, _u8, ST) => {
    dv.setBigInt64(ST + 3 * 8, 200000n, true);
  }, 5000000);
  if (rInt.reason !== 3 || rInt.retVal !== cfg.wantInt || rInt.steps !== cfg.wantIntSteps) {
    throw new Error('V8 DBT lcgLoop mismatch: ' + JSON.stringify(rInt) + ' want ' + cfg.wantInt + '/' + cfg.wantIntSteps);
  }

  // Case B: dotXor(byte[4096], int[4096])
  const B_PTR = 0x080000;
  const I_PTR = 0x090000;
  for (let i = 0; i < 4096; i++) {
    u8[B_PTR + i] = (i * 7 + 13) & 0xff;
    dv.setBigInt64(I_PTR + i * 8, BigInt(i * 3 - 1000), true);
  }
  const rArr = runCase(2, cfg.insnsArr, 7, (dv, _u8, ST) => {
    // p0=v5 (objId=101), p1=v6 (objId=102)
    dv.setBigUint64(ST + 0x800 + 5 * 8, 101n, true);
    dv.setBigUint64(ST + 0x800 + 6 * 8, 102n, true);
    dv.setUint32(ST + 0x101C, 2, true); // arr_count=2
    // arrs[0] = byte[]
    dv.setBigUint64(ST + 0x1030 + 0, 101n, true);
    dv.setBigUint64(ST + 0x1030 + 8, BigInt(B_PTR), true);
    dv.setUint32(ST + 0x1030 + 16, 4096, true);
    dv.setUint32(ST + 0x1030 + 20, 0, true);
    // arrs[1] = int[]
    dv.setBigUint64(ST + 0x1030 + 24 + 0, 102n, true);
    dv.setBigUint64(ST + 0x1030 + 24 + 8, BigInt(I_PTR), true);
    dv.setUint32(ST + 0x1030 + 24 + 16, 4096, true);
    dv.setUint32(ST + 0x1030 + 24 + 20, 1, true);
  }, 5000000);
  if (rArr.reason !== 3 || rArr.retVal !== cfg.wantArr || rArr.steps !== cfg.wantArrSteps) {
    throw new Error('V8 DBT dotXor mismatch: ' + JSON.stringify(rArr) + ' want ' + cfg.wantArr + '/' + cfg.wantArrSteps);
  }
  if (u8[B_PTR] !== cfg.wantByte0 || u8[B_PTR + 4095] !== cfg.wantByte4095) {
    throw new Error('V8 DBT byte[] mutation mismatch: got ' + u8[B_PTR] + '/' + u8[B_PTR + 4095]);
  }

  const st = eng.stats();
  if (st.compiledBlocks < 2 || st.tier2Steps < 1000000 || st.compileErrors !== 0) {
    throw new Error('Expected Tier-2 DBT execution, got stats=' + JSON.stringify(st));
  }

  // (C) Regression test: Tier-2 DBT compiled loop where v0 holds a live object ref (777)
  // at entry, one branch bails out early (array-length on unpinned ref v2), and another
  // branch overwrites v0 with a primitive int. Verify BOTH:
  //   1) Early bailout preserves live ref_id[0] === 777n (does not clobber to 0).
  //   2) Taking the primitive write path clears ref_id[0] === 0n.
  // pc=0 (w=2): if-nez v4, +5 (pc=5, bailout branch)
  // pc=2 (w=2): add-int/lit8 v3, v3, -1
  // pc=4 (w=2): if-gtz v3, -4 (pc=0, hot backward branch!)
  // pc=6 (w=1): const/4 v0, 0 (primitive write to v0)
  // pc=7 (w=1): return v0
  // pc=8 (w=1): array-length v1, v2 (unpinned -> early bailout!)
  // pc=9 (w=1): return v1
  const insnsBail = [
    0x0439, 0x0008, // pc=0: if-nez v4, +8 -> pc=8
    0x03d8, 0xff03, // pc=2: add-int/lit8 v3, v3, -1
    0x033c, 0xfffc, // pc=4: if-gtz v3, -4 -> pc=0
    0x0012,         // pc=6: const/4 v0, 0
    0x000f,         // pc=7: return v0
    0x2121,         // pc=8: array-length v1, v2
    0x010f,         // pc=9: return v1
  ];
  // Warm up methodKey=3 with v3=64 so backward branch to pc=0 compiles to Tier-2 DBT
  const beforeBlocks = eng.stats().compiledBlocks;
  const rw = runCase(3, insnsBail, 5, (dv, _u8, ST) => {
    dv.setBigUint64(ST + 0x800 + 0 * 8, 777n, true); // v0 = live ref
    dv.setBigInt64(ST + 3 * 8, 64n, true);           // v3 = 64 iters -> triggers DBT at 32
    dv.setBigInt64(ST + 4 * 8, 0n, true);            // v4 = 0 -> takes const/4 v0, 0 at end
  }, 5000);
  const gotRef0AfterWrite = dv.getBigUint64(ST + 0x800 + 0 * 8, true);
  if (rw.reason !== 3 || gotRef0AfterWrite !== 0n) {
    throw new Error('Primitive write path failed to clear ref_id[0]: reason=' + rw.reason + ' gotRef0=' + gotRef0AfterWrite);
  }
  const stAfterWarm = eng.stats();
  if (stAfterWarm.compiledBlocks <= beforeBlocks) {
    throw new Error('Expected bailout regression method to compile to Tier-2 DBT, stats=' + JSON.stringify(stAfterWarm));
  }
  // Now execute the compiled Tier-2 Wasm block along the early bailout path (v4=1, entered via pc=0 backward branch)
  // First trigger the compiled PC by running 1 loop iteration with v4=0? Better: jump directly via pc=0 on a second loop iter:
  // Actually, if we call with v3=2, v4=1, pc=0 runs in Tier-1? Wait: Tier-1 checks profile on backward branch!
  // So let's use a tiny 1-iter pre-branch: pc=0 is already compiled in jitCache; when Tier-1 hits backward branch to pc=0
  // with v4=1 on the 2nd iteration, it enters Tier-2 Wasm at pc=0 and IMMEDIATELY hits array-length bailout!
  // Let's set v4 = v3 == 1? Even simpler: insnsBail2 where pc=0 is entered on backward branch when v3==1 -> v4=1!
  // Instead, test with v3=2 and v4=1 directly: wait, if pc=0 is compiled, let's check if Tier-1 runs pc=0..5 -> backward branch to pc=0!
  // If v4=1 on entry, pc=0 jumps to pc=8 in Tier-1. To enter Tier-2 at pc=0 AND bail out in Tier-2, flip v4 inside loop:
  // Actually: use v3=50 with v4=0? No, we can test: if v3 <= 1 -> goto pc=8 (array-length)!
  // Let's run a second test where v3 counts down from 50: iters 50..18 warm up + compile Tier-2 at pc=0,
  // then inside Tier-2 when v3 reaches 0 -> array-length v1, v2 bails out while v0 STILL holds live ref 777!
  const insnsBailLoop = [
    0x033b, 0x0005, // pc=0: if-ge v3? No, 0x3b is if-gez? 0x3d is if-lez v3, +5 -> pc=5 (bailout when v3<=0)
    0x03d8, 0xff03, // pc=2: add-int/lit8 v3, v3, -1
    0xfc28,         // pc=4: goto -4 -> pc=0 (hot backward branch!)
    0x2121,         // pc=5: array-length v1, v2 (unpinned -> early bailout INSIDE Tier-2!)
    0x0012,         // pc=6: const/4 v0, 0 (later in same compiled block!)
    0x000f,         // pc=7: return v0
  ];
  insnsBailLoop[0] = 0x033d; // if-lez v3, +5 -> pc=5
  const beforeT2 = eng.stats().tier2Calls;
  const rb = runCase(4, insnsBailLoop, 4, (dv, _u8, ST) => {
    dv.setBigUint64(ST + 0x800 + 0 * 8, 777n, true); // v0 = live Comparator ref
    dv.setBigUint64(ST + 0x800 + 2 * 8, 888n, true); // v2 = unpinned String[] ref
    dv.setBigInt64(ST + 3 * 8, 50n, true);           // v3 = 50 -> compiles at 32, enters Tier-2, reaches 0 inside Tier-2 -> bails at pc=5!
    dv.setUint32(ST + 0x101C, 0, true);              // arr_count = 0
  }, 5000);
  const gotRef0 = dv.getBigUint64(ST + 0x800 + 0 * 8, true);
  const stAfterBail = eng.stats();
  if (stAfterBail.tier2Calls <= beforeT2) {
    throw new Error('Expected Tier-2 DBT execution on bailout path, stats=' + JSON.stringify(stAfterBail));
  }
  if (rb.reason !== 1 || gotRef0 !== 777n) {
    throw new Error('Tier-2 DBT bailout clobbered live ref_id[0]! reason=' + rb.reason + ' gotRef0=' + gotRef0);
  }
  console.log(JSON.stringify(stAfterBail));
})().catch((e) => { console.error(e); process.exit(1); });
`
	cmd := exec.Command("node", "-e", nodeScript, string(payload))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Node V8 Tier-2 DBT test failed: %v\noutput:\n%s", err, string(out))
	}
	t.Logf("V8 Tier-2 Dalvik DBT verified bit-exact! stats=%s (wasmInt=%dB wasmArr=%dB)", string(out), len(wasmInt), len(wasmArr))
}

func BenchmarkDalvikHotLoop(b *testing.B) {
	// LCG compute loop: 50,000 iterations (~350,000 Dalvik instructions per op)
	insns := appendInsns(nil,
		op21s(0x13, 0, 12345),
		op11n(0x12, 1, 0),
		op22t(0x35, 1, 3, 12),
		op22s(0xd2, 2, 0, 16645),
		op22b(0xd8, 2, 2, 101),
		op22b(0xe2, 0, 0, 5),
		op12x(0xb7, 0, 2),
		op22b(0xd8, 1, 1, 1),
		opGoto(-11),
		op11x(0x0f, 0),
	)
	m := makeSyntheticMethod("benchLcg", 4, 1, []string{"I"}, "I", insns)
	_ = math.NaN // keep import clean if needed

	b.Run("GoInterp", func(b *testing.B) {
		v := New()
		v.DisableCpp = true
		v.MaxSteps = 0
		defer v.Close()
		args := []Val{IntVal(50000)}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, _ = v.ExecMethod(m, nil, args)
		}
	})

	b.Run("CppTier1", func(b *testing.B) {
		if !dalvikcpp.Available() {
			b.Skip("dalvikcpp unavailable")
		}
		v := New()
		v.MaxSteps = 0
		defer v.Close()
		args := []Val{IntVal(50000)}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, _ = v.ExecMethod(m, nil, args)
		}
	})
}
