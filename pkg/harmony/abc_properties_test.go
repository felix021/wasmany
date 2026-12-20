package harmony

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

func TestCompiledRoute(t *testing.T) {
	hap := packageFiles(t, map[string][]byte{"module.json": []byte(`{"module":{"name":"entry","mainElement":"EntryAbility","abilities":[{"name":"EntryAbility","srcEntry":"./ets/entryability/EntryAbility.ets"}]}}`),
		"resources/base/profile/main_pages.json": []byte(`{"src":["pages/Other","pages/Index"]}`), "ets/modules.abc": buildPageABC("route")})
	if path := os.Getenv("WASMANY_ROUTE_HAP"); path != "" {
		if err := os.WriteFile(path, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := NewRuntime(hap, "route.hap")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"71", "72", "73"} {
		ui := rt.ExportUI()
		launch := rt.abcAbility.props["launchWant"]
		if launch.props["abilityName"].s != "EntryAbility" || launch.props["parameters"].kind != pvObj || launch.identity() != rt.abcAbility.props["lastRequestWant"].identity() {
			t.Fatal("missing ability Want")
		}
		if rt.CurrentPage != "pages/Index" || rt.abcAbility.props["phase"].asString() != "3" {
			t.Fatalf("page %s phase %s diagnostic %s", rt.CurrentPage, rt.abcAbility.props["phase"].asString(), ui.Diagnostic)
		}
		if ui.RenderMode != "abc" || len(ui.Root.Children) == 0 || len(ui.Root.Children[len(ui.Root.Children)-1].Children) != 1 {
			t.Fatalf("route %s %s", ui.RenderMode, ui.Diagnostic)
		}
		rows := ui.Root.Children[len(ui.Root.Children)-1].Children[0].Children
		if len(rows) != 2 || rows[0].Text != "Panda Bytecode Count: "+want {
			t.Fatalf("want %s, got %+v", want, rows)
		}
		rt.ApplyAction(rows[1].Action, "")
	}
}

// The manifest lists another page first. Only the Stage entry can open Index.
// The phase counter checks that await resumes before the next callback.
func writeStageAbility(b *bytes.Buffer, str func(string) uint32, entities *[]uint32) uint32 {
	word := func(v ...uint32) { binary.Write(b, binary.LittleEndian, v) }
	field, local, key, entry := str("moduleRecordIdx"), str("EntryAbility"), str("default"), str("func_main_0")
	create, stage, foreground := str("onCreate"), str("onWindowStageCreate"), str("onForeground")
	*entities = append(*entities, str("UIAbility"), 0, 0, str("phase"), str("loadContent"), str("pages/Index"))
	record := uint32(b.Len())
	word(0, 0, 0, 0, 1, local, key, 0, 0)
	code := func(ins ...byte) uint32 {
		off := uint32(b.Len())
		b.Write([]byte{2, 5, byte(len(ins)), 0})
		b.Write(ins)
		return off
	}
	main := code(0x3f, 0, 20, 0, 0x61, 0, 0x35, 0, 21, 0, 22, 0, 0, 0, 0, 0x7c, 0, 0x65)
	ctor := code(0x32, 0, 0, 0, 0x65)
	start := code(0xae, 0x61, 0, 0x62, 1, 0, 0, 0, 0xc4, 0, 0xc3, 0, 0x60, 0, 0xbf, 0x4a, 0, 23, 0, 0x03, 0xcd, 0, 0x64)
	open := code(0x3e, 25, 0, 0x61, 0, 0x60, 5, 0x42, 0, 24, 0, 0x2e, 0, 5, 0, 0x49, 0, 23, 0, 0x21, 0, 0x4a, 0, 23, 0, 0x65)
	show := code(0x49, 0, 23, 0, 0x21, 0, 0x4a, 0, 23, 0, 0x65)
	cls := str("Lets/entryability/EntryAbility;")
	word(0)
	b.Write([]byte{1, 1, 5, 0})
	writeModuleField(b, field, record)
	method := func(name, body uint32) uint32 {
		off := uint32(b.Len())
		word(1, name)
		b.Write([]byte{1, 1})
		word(body)
		b.WriteByte(0)
		return off
	}
	method(entry, main)
	(*entities)[21] = method(local, ctor)
	calls := [][2]uint32{{create, method(create, start)}, {stage, method(stage, open)}, {foreground, method(foreground, show)}}
	(*entities)[22] = uint32(b.Len())
	word(20)
	for _, m := range calls {
		b.WriteByte(5)
		word(m[0])
		b.WriteByte(6)
		word(m[1])
		b.Write([]byte{9, 0, 0})
	}
	b.WriteByte(2)
	word(3)
	return cls
}

func TestArkMetadataScope(t *testing.T) {
	ctx := &pandaExecCtx{rt: &Runtime{}}
	key := pandaVal{kind: pvStr, s: "tag"}
	parent := pandaVal{kind: pvClass, props: map[string]pandaVal{}}
	child := pandaVal{kind: pvClass, props: map[string]pandaVal{}, members: map[string]pandaVal{"super": parent}}
	ctx.metadata("defineMetadata", []pandaVal{key, {kind: pvInt, i: 42}, parent})
	if ctx.metadata("getMetadata", []pandaVal{key, child}).i != 42 || ctx.metadata("hasOwnMetadata", []pandaVal{key, child}).truthy() || ctx.metadata("hasMetadata", []pandaVal{key, parent, key}).truthy() {
		t.Fatal("metadata scope")
	}
	other := &pandaExecCtx{rt: &Runtime{}}
	if other.metadata("hasMetadata", []pandaVal{key, parent}).truthy() || !ctx.metadata("deleteMetadata", []pandaVal{key, parent}).truthy() || ctx.metadata("hasMetadata", []pandaVal{key, child}).truthy() || ctx.unsupported != "" {
		t.Fatal("metadata isolation or deletion", ctx.unsupported)
	}
}

func TestArkStorageScope(t *testing.T) {
	ctx := &pandaExecCtx{rt: &Runtime{CurrentPage: "a"}}
	key := pandaVal{kind: pvStr, s: "n"}
	args := []pandaVal{key, {kind: pvInt, i: 10}}
	ctx.appStorage("setOrCreate", args)
	args[1].i = 11
	prop := ctx.storageProperty("createStorageProp", args)
	local := ctx.storageProperty("createLocalStorageLink", args)
	get := func(p pandaVal) int64 { return ctx.dispatchArkCall(pandaVal{}, p, nil, 0).i }
	if get(prop) != 10 || get(local) != 11 {
		t.Fatal("storage defaults")
	}
	ctx.dispatchArkCall(pandaVal{}, prop, args[1:], 0)
	if get(prop) != 11 || ctx.appStorage("get", args[:1]).i != 10 {
		t.Fatal("one-way property wrote through")
	}
	ctx.rt.CurrentPage = "b"
	args[1].i = 12
	link := ctx.storageProperty("createStorageLink", args)
	if get(link) != 10 || get(ctx.storageProperty("createLocalStorageLink", args)) != 12 {
		t.Fatal("page storage leaked")
	}
	ctx.dispatchArkCall(pandaVal{}, link, args[1:], 0)
	if get(prop) != 12 || get(local) != 11 || ctx.appStorage("delete", args[:1]).truthy() || ctx.unsupported != "" {
		t.Fatal("storage link update", ctx.unsupported)
	}
}

func TestArkAwait(t *testing.T) {
	for _, status := range []int64{0, 1, 2} {
		ctx := &pandaExecCtx{}
		promise := pandaVal{kind: pvPromise, props: map[string]pandaVal{"status": {kind: pvInt, i: status}, "result": {kind: pvInt, i: 42}}}
		// Return the resume mode on rejection, otherwise the awaited value.
		code := []byte{0xae, 0x61, 0, 0x60, 5, 0xc4, 0, 0xc3, 0, 0x60, 0, 0xbf, 0x61, 1, 0x60, 0, 0xc0}
		if status == 2 {
			code = append(code, 0xce, 0, 0x64)
		} else {
			code = append(code, 0x60, 1, 0xcd, 0, 0x64)
		}
		got := ctx.execPandaMethod(&PandaMethod{NumVRegs: 2, Code: code}, 0, promise)
		if status == 0 {
			if ctx.unsupported != "pending external promise" {
				t.Fatal(ctx.unsupported)
			}
			continue
		}
		want := int64(42)
		if status == 2 {
			want = 1
		}
		if ctx.unsupported != "" || len(ctx.jobs) != 0 || got.props["status"].i != status || got.props["result"].i != want {
			t.Fatalf("status %d result %v error %s", status, got.props, ctx.unsupported)
		}
	}
}

func TestArkStringOffsets(t *testing.T) {
	ctx := &pandaExecCtx{}
	s := "A😀中"
	if ctx.stringProperty(s, "length").i != 4 || ctx.stringProperty(s, "3").s != "中" {
		t.Fatal("UTF-16 indexing")
	}
	for _, tt := range []struct {
		method string
		args   []pandaVal
		want   string
	}{
		{"toLowerCase", nil, "a😀中"},
		{"slice", []pandaVal{{kind: pvInt, i: -3}, {kind: pvInt, i: -1}}, "😀"},
		{"substring", []pandaVal{{kind: pvInt, i: 3}, {kind: pvInt, i: 1}}, "😀"},
		{"indexOf", []pandaVal{{kind: pvStr, s: "中"}}, "3"},
		{"charCodeAt", []pandaVal{{kind: pvInt, i: 1}}, "55357"},
	} {
		got := ctx.dispatchArkCall(ctx.stringProperty(s, tt.method), pandaVal{kind: pvStr, s: s}, tt.args, 0)
		if got.asString() != tt.want || ctx.unsupported != "" {
			t.Errorf("%s got %s %s", tt.method, got.asString(), ctx.unsupported)
		}
	}
}

func TestPromiseExecutorAndReactions(t *testing.T) {
	// (resolve, reject) => { resolve(40); reject(40) }
	exec := pandaVal{kind: pvFunc, fn: &PandaMethod{NumVRegs: 1, Code: []byte{
		0x62, 40, 0, 0, 0, 0x61, 0, 0x60, 4, 0x2a, 0, 0, 0x60, 5, 0x2a, 0, 0, 0x65,
	}}}
	ctx := &pandaExecCtx{running: true}
	p := ctx.construct(pandaVal{kind: pvArkComp, s: "Promise"}, []pandaVal{exec}, 0)
	if p.props["status"].i != 1 || p.props["result"].i != 40 {
		t.Fatal("executor did not settle exactly once", ctx.unsupported)
	}
	inc := pandaVal{kind: pvFunc, fn: &PandaMethod{Code: []byte{0x60, 3, 0x21, 0, 0x64}}}
	then := func(v pandaVal) pandaVal {
		return ctx.dispatchArkCall(pandaVal{kind: pvBuiltin, s: "then"}, v, []pandaVal{inc}, 0)
	}
	chain := then(then(p))
	if chain.props["status"].i != 0 {
		t.Fatal("synchronous reaction")
	}
	rejected := newPromise()
	ctx.settlePromise(rejected, pandaVal{kind: pvInt, i: 9}, true)
	recovered := ctx.promiseChain(then(rejected), "catch", []pandaVal{inc})
	outer := newPromise()
	ctx.settlePromise(outer, chain, false)
	ctx.settlePromise(outer, pandaVal{}, true)
	ctx.drainJobs()
	if outer.props["status"].i != 1 || outer.props["result"].asString() != "42" || recovered.props["result"].asString() != "10" || ctx.unsupported != "" {
		t.Fatal(outer, recovered, ctx.unsupported)
	}
	cycle := newPromise()
	ctx.settlePromise(cycle, cycle, false)
	if cycle.props["status"].i != 2 {
		t.Fatal("self resolution")
	}
}
