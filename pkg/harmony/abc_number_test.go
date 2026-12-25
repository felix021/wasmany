package harmony

import (
	"math"
	"testing"
)

func arkNum(x float64) pandaVal { return pandaNumber(x) }
func arkStr(s string) pandaVal  { return pandaVal{kind: pvStr, s: s} }

// Expected values are what any ECMAScript engine prints for String(expression).
func TestArkNumberSemantics(t *testing.T) {
	inf, undef, null := pandaFloat(math.Inf(1)), pandaVal{}, pandaVal{kind: pvNull}
	binary := func(op byte, a, b pandaVal) pandaVal {
		t.Helper()
		// lda v1; <op> 0, v0; return
		pm := &PandaMethod{Name: "f", NumVRegs: 2, NumArgs: 0, Code: []byte{0x60, 6, op, 0, 5, 0x64}}
		ctx := &pandaExecCtx{}
		got := ctx.execPandaMethod(pm, 0, a, b)
		if ctx.unsupported != "" {
			t.Fatalf("op %#x: %s", op, ctx.unsupported)
		}
		return got
	}
	for _, c := range []struct {
		expr string
		op   byte
		a, b pandaVal
		want string
	}{
		{"Infinity + 1", 0x0a, inf, arkNum(1), "Infinity"},
		{"undefined + 1", 0x0a, undef, arkNum(1), "NaN"},
		{"null + 1", 0x0a, null, arkNum(1), "1"},
		{"true + 1", 0x0a, pandaBool(true), arkNum(1), "2"},
		{"0.1 + 0.2", 0x0a, arkNum(0.1), arkNum(0.2), "0.30000000000000004"},
		{"2**53 + 2", 0x0a, arkNum(1 << 53), arkNum(2), "9007199254740994"},
		{"'a' + undefined", 0x0a, arkStr("a"), undef, "aundefined"},
		{"1e21 + ''", 0x0a, arkNum(1e21), arkStr(""), "1e+21"},
		{"1.5e-7 + ''", 0x0a, arkNum(1.5e-7), arkStr(""), "1.5e-7"},
		{"'5' - 2", 0x0b, arkStr("5"), arkNum(2), "3"},
		{"Infinity - Infinity", 0x0b, inf, inf, "NaN"},
		{"2**40 * 2**40", 0x0c, arkNum(1 << 40), arkNum(1 << 40), "1.2089258196146292e+24"},
		{"'0x10' * 1", 0x0c, arkStr("0x10"), arkNum(1), "16"},
		{"'1_0' * 1", 0x0c, arkStr("1_0"), arkNum(1), "NaN"},
		{"-7 % 3", 0x0e, arkNum(-7), arkNum(3), "-1"},
		{"1 << 33", 0x15, arkNum(1), arkNum(33), "2"},
		{"-1 >>> 0", 0x16, arkNum(-1), arkNum(0), "4294967295"},
		{"-8 >> 1", 0x17, arkNum(-8), arkNum(1), "-4"},
		{"Infinity | 5", 0x19, inf, arkNum(5), "5"},
		{"2 ** 10", 0x1b, arkNum(2), arkNum(10), "1024"},
		{"1 ** Infinity", 0x1b, arkNum(1), inf, "NaN"},
		{"'b' > 'a'", 0x13, arkStr("b"), arkStr("a"), "true"},
		{"'10' < '9'", 0x11, arkStr("10"), arkStr("9"), "true"},
		{"'10' < 9", 0x11, arkStr("10"), arkNum(9), "false"},
		{"undefined <= 1", 0x12, undef, arkNum(1), "false"},
		{"'abc' == 5", 0x0f, arkStr("abc"), arkNum(5), "false"},
	} {
		if got := binary(c.op, c.a, c.b).asString(); got != c.want {
			t.Errorf("%s = %s, want %s", c.expr, got, c.want)
		}
	}
	if z := pandaMul(arkNum(-1), arkNum(0)); !math.Signbit(z.floatValue()) || z.kind != pvFloat {
		t.Errorf("-1 * 0 lost its sign: %+v", z)
	}
	ctx := &pandaExecCtx{}
	if got := ctx.execPandaMethod(&PandaMethod{Name: "f", Code: []byte{0x6b, 0x20, 0, 0x64}}, 0); got.asString() != "-1" {
		t.Errorf("~Infinity = %s", got.asString())
	}
}

// v0 counts down from n: loop: lda v0; dec; sta v0; jnez loop.
func arkCountdown(n int64) (*PandaMethod, pandaVal) {
	return &PandaMethod{Name: "loop", NumVRegs: 1, Code: []byte{0x60, 4, 0x22, 0, 0x61, 4, 0x51, 0xfa, 0x64}}, arkNum(float64(n))
}

func TestArkLoopsAreNotCutShort(t *testing.T) {
	pm, n := arkCountdown(100_000)
	ctx := &pandaExecCtx{}
	if got := ctx.execPandaMethod(pm, 0, n); ctx.unsupported != "" || got.asString() != "0" {
		t.Fatalf("got %s, %s", got.asString(), ctx.unsupported)
	}
	pm, n = arkCountdown(1 << 40)
	if ctx = new(pandaExecCtx); ctx.execPandaMethod(pm, 0, n).kind != pvUndef || ctx.unsupported == "" {
		t.Fatal("runaway loop was not stopped")
	}
}

func BenchmarkArkLoop(b *testing.B) {
	pm, n := arkCountdown(100_000)
	for b.Loop() {
		new(pandaExecCtx).execPandaMethod(pm, 0, n)
	}
}

func BenchmarkArkCall(b *testing.B) {
	pm := &PandaMethod{Name: "f", NumVRegs: 4, Code: []byte{0x64}}
	ctx := &pandaExecCtx{running: true}
	for b.Loop() {
		ctx.runPandaMethod(pm, 0, nil)
	}
}
