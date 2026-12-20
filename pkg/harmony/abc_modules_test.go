package harmony

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

func writeModuleField(b *bytes.Buffer, name, record uint32) {
	b.Write(make([]byte, 4))
	binary.Write(b, binary.LittleEndian, name)
	b.Write([]byte{0, 2})
	binary.Write(b, binary.LittleEndian, record)
	b.WriteByte(0)
}

// Counter exports a live number and a default class with a static next()
// method. Both page construction and event dispatch import the same class.
func writeCounterModule(b *bytes.Buffer, str func(string) uint32, field uint32, entities *[]uint32) (uint32, uint32) {
	word := func(values ...uint32) { binary.Write(b, binary.LittleEndian, values) }
	source, key, local, next, value, entry := str("@package:counter"), str("default"), str("Counter"), str("next"), str("value"), str("func_main_0")
	page := uint32(b.Len())
	word(0, 1, source, 1, local, key)
	b.Write([]byte{0, 0})
	word(0, 0, 0, 0)
	record := uint32(b.Len())
	word(0, 0, 0, 0, 2, value, value, local, key, 0, 0)
	code := func(ins ...byte) uint32 {
		off := uint32(b.Len())
		b.Write([]byte{3, 3, byte(len(ins)), 0})
		b.Write(ins)
		return off
	}
	main := code(0x62, 40, 0, 0, 0, 0x7c, 0, 0x70, 0x61, 0, 0x35, 0, 12, 0, 13, 0, 0, 0, 0, 0xfd, 0xf, 1, 0, 0x65)
	ctor := code(0x6f, 0x64)
	increment := code(0xfd, 0x10, 0, 0, 0x21, 0, 0x7c, 0, 0x64)
	cls := str("Lcounter;")
	word(0)
	b.Write([]byte{1, 1, 3, 0})
	writeModuleField(b, field, record)
	method := func(name, off uint32) uint32 {
		pos := uint32(b.Len())
		word(1, name)
		b.Write([]byte{1, 1})
		word(off)
		b.WriteByte(0)
		return pos
	}
	method(entry, main)
	constructor := method(local, ctor)
	inc := method(next, increment)
	literal := uint32(b.Len())
	word(8)
	b.WriteByte(5)
	word(next)
	b.WriteByte(6)
	word(inc)
	b.Write([]byte{9, 0, 0, 2})
	word(0)
	*entities = append(*entities, next, constructor, literal, value)
	return cls, page
}

func TestCompiledModules(t *testing.T) {
	hap := packageFiles(t, map[string][]byte{"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("modules")})
	if path := os.Getenv("WASMANY_MODULE_HAP"); path != "" {
		if err := os.WriteFile(path, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := NewRuntime(hap, "counter.hap")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"41", "42", "43"} {
		ui := rt.ExportUI()
		if ui.RenderMode != "abc" || len(ui.Root.Children) == 0 || len(ui.Root.Children[0].Children) != 1 || len(ui.Root.Children[0].Children[0].Children) < 2 {
			t.Fatalf("missing module UI: %+v", ui)
		}
		rows := ui.Root.Children[0].Children[0].Children
		if rows[0].Text != "Panda Bytecode Count: "+want {
			t.Fatalf("got %q want %s (%s)", rows[0].Text, want, ui.Diagnostic)
		}
		rt.ApplyAction(rows[1].Action, "")
	}
}

func TestModuleIsolationAndFailure(t *testing.T) {
	pf, err := ParsePandaABC(buildPageABC("modules"))
	if err != nil {
		t.Fatal(err)
	}
	page := &pf.Classes[0].Methods[0]
	ctx := &pandaExecCtx{rt: &Runtime{}, pf: pf}
	value := func(c *pandaExecCtx) int64 {
		cls := c.moduleValue(page, 0, 0, true)
		if c.unsupported != "" {
			t.Fatal(c.unsupported)
		}
		n, _ := c.invoke(cls.props["next"], 0).asNumber()
		return int64(n)
	}
	other := &pandaExecCtx{rt: &Runtime{}, pf: pf}
	if value(ctx) != 41 || value(ctx) != 42 || value(other) != 41 {
		t.Fatal("module state crossed runtime boundary")
	}
	// Namespace and lazy imports must reference the same live binding.
	code := &PandaMethod{Code: []byte{0x7b, 0, 0x42, 0, 14, 0, 0x64}}
	cls := &pf.Classes[1]
	if got := ctx.execPandaMethod(code, 0); got.asString() != "42" || ctx.unsupported != "" {
		t.Fatalf("namespace %s %s", got.asString(), ctx.unsupported)
	}
	cls.Methods[0].Code = []byte{0x7d, 1, 0x65}
	bad := &pandaExecCtx{rt: &Runtime{}, pf: pf}
	bad.moduleValue(page, 0, 0, true)
	if bad.unsupported == "" {
		t.Fatal("read an uninitialized cyclic binding")
	}
	steps, reason := bad.steps, bad.unsupported
	bad.unsupported = ""
	bad.moduleValue(page, 0, 0, true)
	if bad.steps != steps || bad.unsupported != reason {
		t.Fatal("retried failed module entry")
	}
}

func TestModuleInheritanceAndDescriptors(t *testing.T) {
	pf, err := ParsePandaABC(buildPageABC("modules"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := &pandaExecCtx{pf: pf, rt: &Runtime{State: map[string]string{}}}
	base := ctx.moduleValue(&pf.Classes[0].Methods[0], 0, 0, true)
	base.fn.Code = []byte{0x60, 6, 0x4a, 0, 7, 0, 0x65}
	proto := base.props["prototype"]
	key := pandaVal{kind: pvStr, s: "read"}
	proto.props[key.s] = base.props["next"]
	desc := ctx.objectProperty("getOwnPropertyDescriptor", []pandaVal{proto, key})
	desc.props["value"] = pandaVal{kind: pvFunc, s: "method", fn: &PandaMethod{Code: []byte{0x49, 0, 7, 0, 0x64}}}
	ctx.objectProperty("defineProperty", []pandaVal{proto, key, desc})
	literal := pf.resolveEntity(0, 13)
	derived, ok := pf.defineClass(base.fn.MethodOff, literal, nil, base)
	if !ok {
		t.Fatal("class definition")
	}
	derived.fn = &PandaMethod{NumVRegs: 3, Code: []byte{0x32, 0, 1, 6, 0x64}}
	for _, n := range []int64{7, 19} {
		obj := ctx.construct(derived, []pandaVal{{kind: pvInt, i: n}}, 0)
		for _, typ := range []pandaVal{base, derived} {
			check := &PandaMethod{Code: []byte{0x60, 4, 0x26, 0, 3, 0x64}}
			if !ctx.execPandaMethod(check, 0, obj, typ).truthy() {
				t.Fatal("missing prototype chain")
			}
		}
		if ctx.unsupported != "" || ctx.invoke(obj.props["read"], 0).i != n || len(ctx.rt.State) != 0 {
			t.Fatal("inherited receiver", ctx.unsupported)
		}
	}
	for _, off := range []uint32{0, literal + 1, uint32(len(pf.RawData) - 1), ^uint32(0)} {
		if _, ok := pf.defineClass(base.fn.MethodOff, off, nil, base); ok {
			t.Fatal("accepted invalid buffer", off)
		}
	}
}

func TestModuleCollections(t *testing.T) {
	ctx := pandaExecCtx{}
	obj := ctx.construct(pandaVal{kind: pvArkComp, s: "Map"}, nil, 0)
	keys := []pandaVal{{kind: pvInt, i: 1}, {kind: pvStr, s: "1"}, {kind: pvObj, props: map[string]pandaVal{}}, {kind: pvObj, props: map[string]pandaVal{}}, {kind: pvFunc, members: map[string]pandaVal{}}}
	for i, k := range keys {
		ctx.collectionCall(obj, "set", []pandaVal{k, {kind: pvInt, i: int64(i + 1)}})
	}
	if obj.props["size"].i != 5 {
		t.Fatal("key collision")
	}
	for i, k := range keys {
		if ctx.collectionCall(obj, "get", []pandaVal{k}).i != int64(i+1) || !ctx.collectionCall(obj, "delete", []pandaVal{k}).truthy() {
			t.Fatal("key", i)
		}
	}
	if len(obj.props) != 1 || obj.props["size"].i != 0 || ctx.unsupported != "" {
		t.Fatal("retained keys", ctx.unsupported)
	}
}

func BenchmarkModuleImport(b *testing.B) {
	pf, err := ParsePandaABC(buildPageABC("modules"))
	if err != nil {
		b.Fatal(err)
	}
	context := pandaExecCtx{pf: pf, rt: &Runtime{}}
	page := &pf.Classes[0].Methods[0]
	context.moduleValue(page, 0, 0, true)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if context.moduleValue(page, 0, 0, true).kind != pvClass {
			b.Fatal(context.unsupported)
		}
	}
}

func TestArgumentsAndDynamicProperties(t *testing.T) {
	ctx := pandaExecCtx{}
	args := []pandaVal{{kind: pvStr, s: "ignored"}, {kind: pvInt, i: 5}, pandaFloat(2.25)}
	for _, code := range [][]byte{{0xcf, 1, 0x64}, {0xfd, 0xb, 1, 0, 0x64}} {
		rest := ctx.execPandaMethod(&PandaMethod{Code: code}, 0, args...)
		a := emptyArray()
		ctx.dispatchArkCall(pandaVal{kind: pvApply, s: "apply"}, pandaVal{kind: pvBuiltin, s: "push"}, []pandaVal{a, rest}, 0)
		if ctx.unsupported != "" || a.props["length"].i != 2 || a.props["1"].asString() != "2.25" {
			t.Fatal("rest arguments", ctx.unsupported)
		}
	}
	// arguments[5] = arguments[2]
	code := []byte{0x6c, 0x61, 0, 0x62, 5, 0, 0, 0, 0x61, 1, 0x60, 7, 0x38, 0, 0, 1, 0x60, 0, 0x64}
	got := ctx.execPandaMethod(&PandaMethod{NumVRegs: 2, Code: code}, 0, args...)
	if got.props["length"].i != 6 || got.props["5"].asString() != "2.25" {
		t.Fatal("dynamic write", ctx.unsupported)
	}
}

func TestModuleExecutionLimits(t *testing.T) {
	ctx := pandaExecCtx{}
	ctx.execPandaMethod(&PandaMethod{Code: []byte{0x65}}, maxArkCallDepth+1)
	if ctx.unsupported != "ArkTS call depth limit" {
		t.Fatal(ctx.unsupported)
	}
	ctx = pandaExecCtx{}
	ctx.execPandaMethod(&PandaMethod{Name: "loop", Code: []byte{0x4d, 0}}, 0)
	if ctx.unsupported != "loop +0 (ArkTS instruction limit)" {
		t.Fatal(ctx.unsupported)
	}
}
