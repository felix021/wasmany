package harmony

import (
	"strconv"
	"testing"
)

func makeEach(tb testing.TB, n int) (*pandaExecCtx, []pandaVal) {
	tb.Helper()
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		tb.Fatal(err)
	}
	// Text.create(item + index)
	fn := &PandaMethod{module: pf, NumVRegs: 2, Code: []byte{
		0x60, 6, 0x0a, 0, 5, 0x61, 0,
		0x3f, 0, 3, 0, 0x61, 1, 0x42, 0, 1, 0, 0x2e, 0, 1, 0, 0x65,
	}}
	a := emptyArray()
	for i := 0; i < n; i++ {
		a.storeIndex(i, pandaVal{kind: pvStr, s: "row "})
	}
	return &pandaExecCtx{pf: pf}, []pandaVal{{}, a, {kind: pvFunc, fn: fn}}
}

func TestArrayAndForEach(t *testing.T) {
	ctx, args := makeEach(t, 100)
	ctx.dispatchArkCall(pandaVal{kind: pvArkComp, s: "ViewPU.forEachUpdateFunction"}, pandaVal{}, args, 0)
	if ctx.unsupported != "" || len(ctx.rootKids) != 100 {
		t.Fatalf("%s: %d", ctx.unsupported, len(ctx.rootKids))
	}
	for i, k := range ctx.rootKids {
		if k.Text != "row "+strconv.Itoa(i) {
			t.Fatalf("item %d: %s", i, k.Text)
		}
	}
	args[1] = pandaVal{}
	ctx.renderEach(args, 0)
	if ctx.unsupported == "" {
		t.Fatal("missing data source treated as an empty list")
	}
}

func TestArrayBytecode(t *testing.T) {
	ctx := pandaExecCtx{}
	// const a=[]; a[3]=9; return a[3]
	code := []byte{5, 0, 0x61, 0, 0x62, 9, 0, 0, 0, 0x3b, 0, 0, 3, 0, 0x60, 0, 0x3a, 0, 3, 0, 0x64}
	if v := ctx.execPandaMethod(&PandaMethod{Code: code, NumVRegs: 1}, 0); v.i != 9 || ctx.unsupported != "" {
		t.Fatal(v, ctx.unsupported)
	}
	pf := PandaFile{RawData: []byte{0, 6, 0, 0, 0, 2, 5, 0, 0, 0, 1, 1, 0xff, 0}}
	a, ok := pf.literal(1, true)
	if !ok || a.props["length"].i != 3 || a.props["0"].i != 5 || !a.props["1"].truthy() || a.props["2"].kind != pvNull {
		t.Fatal(a)
	}
	if _, ok := pf.literal(1, false); ok {
		t.Fatal("unpaired object literal")
	}
}

func TestComponentConstruction(t *testing.T) {
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		t.Fatal(err)
	}
	ctor := PandaMethod{Name: "Child", module: pf, NumVRegs: 1, Code: []byte{
		0x32, 0, 0, 0, 0xfe, 7, 0, 0x60, 4, 0x4a, 0, 7, 0, 0x65,
	}}
	pf.Classes[0].Methods = append(pf.Classes[0].Methods, ctor)
	ctx := pandaExecCtx{pf: pf, thisProps: map[string]pandaVal{}, rt: &Runtime{State: map[string]string{}}}
	v := ctx.construct(pandaVal{kind: pvComponent, fn: &PandaMethod{module: pf}, s: "Child"}, []pandaVal{{kind: pvInt, i: 19}}, 0)
	if ctx.unsupported != "" || v.props["count"].i != 19 || len(ctx.thisProps) != 0 || len(ctx.rt.State) != 0 {
		t.Fatal(v, ctx.unsupported)
	}
	prop := ctx.construct(pandaVal{kind: pvArkComp, s: "ObservedPropertySimplePU"}, []pandaVal{v.props["count"], {}, {kind: pvStr, s: "count"}}, 0)
	ctx.dispatchArkCall(pandaVal{}, prop, []pandaVal{{kind: pvInt, i: 22}}, 0)
	if ctx.dispatchArkCall(pandaVal{}, prop, nil, 0).i != 22 {
		t.Fatal(prop)
	}
}

func BenchmarkForEach500(b *testing.B) {
	ctx, args := makeEach(b, 500)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx.steps = 0
		ctx.rootKids = nil
		ctx.renderEach(args, 0)
		if len(ctx.rootKids) != 500 {
			b.Fatal(ctx.unsupported)
		}
	}
}

func TestComponentLifecycle(t *testing.T) {
	pf, err := ParsePandaABC(buildMinimalCompiledABC())
	if err != nil {
		t.Fatal(err)
	}
	// aboutToAppear initializes count once. updateStateVars receives new parameters.
	pf.Classes[0].Methods = []PandaMethod{
		{Name: "aboutToAppear", module: pf, NumVRegs: 1, Code: []byte{0x62, 11, 0, 0, 0, 0x4a, 0, 7, 0, 0x65}},
		{Name: "updateStateVars", module: pf, NumVRegs: 1, Code: []byte{0x60, 4, 0x4a, 0, 7, 0, 0x65}},
	}
	ctor := pandaVal{kind: pvComponent, s: "Nested", fn: &PandaMethod{module: pf, Code: []byte{0x65}}}
	ctx := pandaExecCtx{pf: pf}
	for _, n := range []int64{11, 23} {
		child := ctx.construct(ctor, []pandaVal{{}, {kind: pvInt, i: n}}, 0)
		ctx.dispatchArkCall(pandaVal{kind: pvArkComp, s: "ViewPU.create"}, pandaVal{}, []pandaVal{child}, 0)
		if child.props["count"].i != n || ctx.unsupported != "" {
			t.Fatal(child, ctx.unsupported)
		}
		ctx.previous, ctx.children = ctx.children, nil
	}
}

func TestArrayCallbacks(t *testing.T) {
	ctx := pandaExecCtx{}
	array := emptyArray()
	for i := 0; i < 4; i++ {
		array.storeIndex(i, pandaVal{kind: pvInt, i: int64(i)})
	}
	call := func(name string, code ...byte) pandaVal {
		fn := pandaVal{kind: pvFunc, fn: &PandaMethod{Code: code}}
		return ctx.dispatchArkCall(pandaVal{kind: pvBuiltin, s: name}, array, []pandaVal{fn}, 0)
	}
	filtered := call("filter", 0x60, 3, 0x64)
	doubled := call("map", 0x60, 3, 0xa, 0, 3, 0x64)
	sum := call("reduce", 0x60, 3, 0xa, 0, 4, 0x64)
	if ctx.unsupported != "" || filtered.props["length"].i != 3 || filtered.props["0"].i != 1 || doubled.props["3"].i != 6 || sum.i != 6 {
		t.Fatal("array callback", ctx.unsupported)
	}
	if call("every", 0x60, 3, 0x64).truthy() || !call("some", 0x60, 3, 0x64).truthy() || call("findIndex", 0x60, 3, 0x64).i != 1 {
		t.Fatal("short circuit")
	}
}

func TestSetAndArrayList(t *testing.T) {
	ctx, args := makeEach(t, 0)
	first, second := pandaVal{kind: pvStr, s: "A"}, pandaVal{kind: pvStr, s: "B"}
	values := emptyArray()
	for i, v := range []pandaVal{first, second, first} {
		values.storeIndex(i, v)
	}
	set := ctx.construct(pandaVal{kind: pvArkComp, s: "Set"}, []pandaVal{values}, 0)
	call := func(name string, v pandaVal) pandaVal {
		return ctx.dispatchArkCall(pandaVal{kind: pvBuiltin, s: name}, set, []pandaVal{v}, 0)
	}
	if set.props["size"].i != 2 || !call("delete", first).truthy() || call("has", first).truthy() {
		t.Fatal("Set membership")
	}
	call("add", first)
	call("forEach", args[2])
	if len(ctx.rootKids) != 2 || ctx.rootKids[0].Text != "BB" || ctx.rootKids[1].Text != "AA" {
		t.Fatal(ctx.rootKids, ctx.unsupported)
	}
	obj := emptyArray()
	call("add", obj)
	call("add", obj)
	if set.props["size"].i != 3 || call("has", emptyArray()).truthy() {
		t.Fatal("object identity")
	}
	call("clear", pandaVal{})
	if set.props["size"].i != 0 || len(set.members) != 0 {
		t.Fatal("clear retained entries")
	}
	binding, _ := ctx.pf.resolveExport(moduleLink{"@ohos:util.ArrayList", "default"})
	list := ctx.construct(ctx.readExport(binding, 0), nil, 0)
	ctx.collectionCall(list, "add", []pandaVal{first})
	if ctx.collectionCall(list, "get", []pandaVal{{kind: pvInt}}).s != "A" || list.s != "ArrayList" || ctx.unsupported != "" {
		t.Fatal(list, ctx.unsupported)
	}
}

func TestArrayListenerOperations(t *testing.T) {
	ctx := &pandaExecCtx{}
	list := emptyArray()
	listener := pandaVal{kind: pvObj, props: map[string]pandaVal{}}
	list.storeIndex(1, listener)
	if idx := ctx.collectionCall(list, "indexOf", []pandaVal{listener}); idx.i != 1 {
		t.Fatal("listener lookup", idx)
	}
	if idx := ctx.collectionCall(list, "indexOf", []pandaVal{{}}); idx.i != -1 {
		t.Fatal("indexOf matched a sparse hole", idx)
	}
	one := pandaVal{kind: pvInt, i: 1}
	zero := pandaVal{kind: pvInt}
	removed := ctx.collectionCall(list, "splice", []pandaVal{zero, one, one, one})
	if removed.props["length"].i != 1 || removed.props["0"].kind != pvUndef ||
		list.props["2"].identity() != listener.identity() {
		t.Fatal("inserting into sparse array lost slot identity", list)
	}
	if removed := ctx.collectionCall(list, "splice", []pandaVal{{kind: pvInt, i: -1}, one}); removed.props["0"].identity() != listener.identity() ||
		list.props["length"].i != 2 || ctx.collectionCall(list, "indexOf", []pandaVal{listener}).i != -1 {
		t.Fatal("removing a listener retained its former entry", list)
	}
}
