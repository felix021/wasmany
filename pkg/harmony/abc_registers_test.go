package harmony

import "testing"

// A register operand is an unchecked byte, so a method can write above its own
// frame. The next call that borrows the frame must still find undefined there.
func TestArkRegisterFrameClearsWritesAboveTheMethodFrame(t *testing.T) {
	for name, code := range map[string][]byte{
		"sta":   {0x62, 42, 0, 0, 0, 0x61, 200, 0x65},
		"mov.8": {0x62, 42, 0, 0, 0, 0x61, 0, 0x45, 200, 0, 0x65},
	} {
		ctx := &pandaExecCtx{running: true, thisProps: map[string]pandaVal{}, pf: &PandaFile{}}
		ctx.runPandaMethod(&PandaMethod{Name: name, NumVRegs: 1, Code: code}, 0, nil)
		if ctx.unsupported != "" {
			t.Fatalf("%s: %s", name, ctx.unsupported)
		}
		for i, v := range ctx.registers[0].regs {
			if v.kind != pvUndef || v.i != 0 {
				t.Fatalf("%s: register %d still holds %+v", name, i, v)
			}
		}
		if got := ctx.runPandaMethod(&PandaMethod{Name: "lda", NumVRegs: 1, Code: []byte{0x60, 200, 0x64}}, 0, nil); got.kind != pvUndef {
			t.Fatalf("%s: next call read %+v from register 200", name, got)
		}
	}
}

func BenchmarkArkSmallCall(b *testing.B) {
	ctx := &pandaExecCtx{running: true, thisProps: map[string]pandaVal{}, pf: &PandaFile{}}
	pm := &PandaMethod{Name: "small", NumVRegs: 10, Code: []byte{0x62, 42, 0, 0, 0, 0x64}}
	for b.Loop() {
		ctx.steps = 0
		ctx.runPandaMethod(pm, 0, nil, pandaVal{}, pandaVal{})
	}
}
