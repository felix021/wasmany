package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func BenchmarkArkListScroll1000(b *testing.B) {
	hap := compiledTasksHAP(b)
	for _, mode := range []string{"adjacent", "jump"} {
		b.Run(mode, func(b *testing.B) {
			rt, err := NewRuntime(hap, "tasks.hap")
			if err != nil {
				b.Fatal(err)
			}
			ui := rt.ExportUI()
			list := findTaskNode(&ui.Root, "List", "")
			if list == nil {
				b.Fatal(ui.Diagnostic)
			}
			const samples = 1000
			offsets := make([]string, samples)
			for i := range offsets {
				idx := 1 + i%970
				if mode == "jump" {
					idx = (i * 97) % 1000
				}
				offsets[i] = strconv.Itoa(idx)
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				ui = rt.DispatchAction(list.Action, offsets[i%samples])
				if ui.Diagnostic != "" {
					b.Fatal(ui.Diagnostic)
				}
				i++
			}
		})
	}
}

func compiledLazyListHAP(t testing.TB) []byte {
	t.Helper()
	out := os.Getenv("WASMANY_ARKLISTS_HAP")
	if out == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the LazyForEach test HAP")
		}
		out = filepath.Join(t.TempDir(), "arklists.hap")
		if msg, err := exec.Command(python, "../../mobile/tests/arklists/build_hap.py", out).CombinedOutput(); err != nil {
			t.Fatalf("generate LazyForEach HAP: %v %s", err, msg)
		}
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledLazyList(t *testing.T) {
	rt, err := NewRuntime(compiledLazyListHAP(t), "arklists.hap")
	if err != nil {
		t.Fatal(err)
	}
	check := func(ui UIExport, index, first int, label string) *HarmonyNode {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("ABC mode %s: %s", ui.RenderMode, ui.Diagnostic)
		}
		list := findTaskNode(&ui.Root, "List", "")
		if list == nil {
			t.Fatal("missing LazyForEach List")
		}
		if list.TotalItems != 20000 || list.ScrollIndex != index || list.FirstIndex != first ||
			len(list.Children) != arkListWindowSize || list.Children[0].Children[0].Text != label {
			t.Fatalf("List: index=%d first=%d total=%d built=%d firstRow=%+v", list.ScrollIndex,
				list.FirstIndex, list.TotalItems, len(list.Children), list.Children[0])
		}
		return list
	}
	ui := rt.ExportUI()
	list := check(ui, 0, 0, "Row 0")
	source := rt.activePage.props["source"].props
	reads := func() int64 {
		value, _ := source["reads"].asNumber()
		return int64(value)
	}
	if reads() != 28 || source["registers"].floatValue() != 1 || len(rt.activePage.dataSources) != 1 {
		t.Fatalf("initial IDataSource work reads=%d, registers=%+v", reads(), source["registers"])
	}
	for i := 1; i <= 4; i++ {
		check(rt.DispatchAction(list.Action, strconv.Itoa(i)), i, 0, "Row 0")
	}
	if reads() != 28 || list.ScrollIndex != 0 {
		t.Fatalf("pure scroll should reuse the materialized window without mutating prior snapshots, reads=%d", reads())
	}
	check(rt.DispatchAction(list.Action, "16000"), 16000, 15994, "Row 15994")
	if reads() != 56 || len(rt.activePage.dataSources) != 1 {
		t.Fatalf("jump reloaded offscreen rows, reads=%d subscriptions=%d", reads(), len(rt.activePage.dataSources))
	}
	ui = rt.DispatchAction(list.Action, "0")
	swap := findTaskNode(&ui.Root, "Button", "Swap first two")
	ui = rt.DispatchAction(swap.Action, "")
	list = check(ui, 0, 0, "Row 1")
	if next := list.Children[1].Children[0].Text; next != "Row 0" {
		t.Fatal("guest change notification did not reorder rows:", next)
	}
	toggle := findTaskNode(&ui.Root, "Button", "Toggle list")
	ui = rt.DispatchAction(toggle.Action, "")
	if ui.Diagnostic != "" || findTaskNode(&ui.Root, "List", "") != nil || len(rt.activePage.lists) != 0 ||
		len(rt.activePage.dataSources) != 0 || source["listener"].kind != pvUndef || source["unregisters"].floatValue() != 1 {
		t.Fatalf("hiding list retained subscriptions or positions: %s %+v", ui.Diagnostic, source["unregisters"])
	}
	ui = rt.DispatchAction(toggle.Action, "")
	check(ui, 0, 0, "Row 1")
	if source["registers"].floatValue() != 2 || len(rt.activePage.dataSources) != 1 {
		t.Fatal("recreated list did not register exactly one listener")
	}
}

func TestRepeatedComponentKeys(t *testing.T) {
	pf, err := ParsePandaABC(buildPageABC("route"))
	if err != nil {
		t.Fatal(err)
	}
	pf.Classes[0].Methods = []PandaMethod{
		{Name: "aboutToAppear", module: pf, Code: []byte{0x62, 11, 0, 0, 0, 0x4a, 0, 7, 0, 0x65}},
		{Name: "aboutToDisappear", module: pf, Code: []byte{0x62, 99, 0, 0, 0, 0x4a, 0, 7, 0, 0x65}},
	}
	child := pandaVal{kind: pvComponent, s: "RepeatedChild", fn: &PandaMethod{module: pf, Code: []byte{0x65}}}
	builder := pandaVal{kind: pvFunc, env: &lexicalEnv{slots: []pandaVal{child}}, fn: &PandaMethod{module: pf, NumVRegs: 2, Code: []byte{
		0x3c, 0, 0x61, 0, 8, 0, 1, 0, 0x61, 1,
		0x3f, 0, 11, 0, 0x61, 0, 0x42, 0, 1, 0, 0x2e, 0, 0, 1, 0x65,
	}}}
	key := pandaVal{kind: pvFunc, fn: &PandaMethod{module: pf, Code: []byte{0x60, 3, 0x64}}}
	var previous []arkChild
	build := func(ids ...int64) []arkChild {
		t.Helper()
		items := emptyArray()
		for i, id := range ids {
			items.storeIndex(i, pandaVal{kind: pvInt, i: id})
		}
		ctx := &pandaExecCtx{pf: pf, previous: previous}
		ctx.renderEach([]pandaVal{{}, items, builder, key}, 0)
		if ctx.unsupported != "" {
			t.Fatal(ctx.unsupported)
		}
		ctx.disappearPreviousChildren()
		previous = ctx.children
		return ctx.children
	}
	original := build(1, 2, 3)
	original[1].component.props["count"] = pandaVal{kind: pvInt, i: 902}
	reordered := build(2, 3, 1)
	if value := reordered[0].component.props["count"].i; value != 902 {
		t.Fatalf("reordering transferred or reset component state: %d", value)
	}
	newRows := build(3, 4)
	if value := reordered[0].component.props["count"].i; value != 99 {
		t.Fatalf("removed component was not disposed: %d", value)
	}
	if value := newRows[1].component.props["count"].i; value != 11 {
		t.Fatalf("new row inherited removed component state: %d", value)
	}
}

func TestVisibleListInputState(t *testing.T) {
	rt := &Runtime{renderMode: "abc"}
	page := rt.newPage("pages/Index", pandaVal{})
	rt.activatePage(page)
	build := func(index int, rows ...string) (map[string]string, map[string]string) {
		t.Helper()
		page.renderID++
		ctx := &pandaExecCtx{rt: rt, closures: make(map[string]pandaVal)}
		ctx.createList([]pandaVal{{kind: pvObj, props: map[string]pandaVal{"initialIndex": {kind: pvInt}}}})
		actions, values := make(map[string]string), make(map[string]string)
		for i, key := range rows {
			ctx.repeatItem = &arkRepeatItem{group: "1", key: key, explicitKey: true, index: index + i}
			ctx.dispatchArkCall(pandaVal{kind: pvArkComp, s: "TextInput.create"}, pandaVal{}, nil, 0)
			actions[key], values[key] = ctx.lastCreated.Action, ctx.lastCreated.Value
		}
		page.closures = ctx.closures
		page.viewControlActions, page.viewControlValues = ctx.viewControlActions, ctx.viewControlValues
		return actions, values
	}
	actions, _ := build(0, "one", "two")
	rt.ApplyAction(actions["two"], "edited")
	next, values := build(1, "two", "three")
	if values["two"] != "edited" || values["three"] != "" || len(rt.State) != 0 || actions["two"] == next["two"] {
		t.Fatalf("field state did not follow its own visible row: %+v (%+v)", values, rt.State)
	}
	rt.ApplyAction(actions["two"], "stale")
	_, values = build(1, "two", "three")
	if values["two"] != "edited" {
		t.Fatal("old action overwrote the visible field")
	}
	build(2, "three", "four")
	_, values = build(1, "two", "three")
	if values["two"] != "" || len(page.viewControlValues) != 2 || len(rt.State) != 0 {
		t.Fatalf("off-window fields retained UI-only state: %+v", values)
	}
}
