package harmony

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func compiledNestedListsHAP(t testing.TB) []byte {
	t.Helper()
	file := os.Getenv("WASMANY_ARKNESTED_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the nested ArkUI test HAP")
		}
		file = filepath.Join(t.TempDir(), "arknested.hap")
		if out, err := exec.Command(python, "../../mobile/tests/arknested/build_hap.py", file).CombinedOutput(); err != nil {
			t.Fatalf("generate nested List HAP: %v %s", err, out)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func nestedFixtureLists(t testing.TB, ui UIExport) (side, outer *HarmonyNode) {
	t.Helper()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" || len(ui.Root.Children) != 1 || len(ui.Root.Children[0].Children) != 1 {
		t.Fatalf("nested ABC view: %s %s", ui.RenderMode, ui.Diagnostic)
	}
	for i := range ui.Root.Children[0].Children[0].Children {
		node := &ui.Root.Children[0].Children[0].Children[i]
		if node.Type == "List" {
			switch node.TotalItems {
			case 1000:
				side = node
			case 5000:
				outer = node
			}
		}
	}
	if outer == nil {
		t.Fatal("missing outer list")
	}
	return
}

func nestedFixtureInner(t testing.TB, outer *HarmonyNode, index int) *HarmonyNode {
	t.Helper()
	if index < outer.FirstIndex || index >= outer.FirstIndex+len(outer.Children) {
		t.Fatalf("outer row %d not materialized", index)
	}
	row := &outer.Children[index-outer.FirstIndex]
	if findTaskNode(row, "Text", "Outer "+strconv.Itoa(index)) == nil {
		t.Fatalf("wrong outer row for index %d", index)
	}
	list := findTaskNode(row, "List", "")
	if list == nil {
		t.Fatalf("missing inner list at outer row %d", index)
	}
	return list
}

func TestCompiledNestedLists(t *testing.T) {
	rt, err := NewRuntime(compiledNestedListsHAP(t), "arknested.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	side, outer := nestedFixtureLists(t, ui)
	inner0, inner6 := nestedFixtureInner(t, outer, 0), nestedFixtureInner(t, outer, 6)
	if side == nil || side.Height != 96 || len(side.Children) != 8 || outer.Height != 192 || len(outer.Children) != 14 ||
		inner6.Height != 36 || inner6.TotalItems != 1000 || len(inner6.Children) != 5 {
		t.Fatalf("viewport windows side=%v outer=(%d,%d) inner=(%d,%d)", side, outer.Height, len(outer.Children), inner6.Height, len(inner6.Children))
	}
	page := rt.activePage
	counter := func(source, field string) int64 { return int64(page.props[source].props[field].floatValue()) }
	if counter("inner", "reads") != 70 || counter("outer", "reads") != 14 || counter("side", "reads") != 8 ||
		len(page.lists) != 16 || len(page.listKeys) != 16 || len(page.dataSources) != 16 {
		t.Fatalf("initial reads inner=%d outer=%d side=%d; list positions=%d keys=%d subscriptions=%d",
			counter("inner", "reads"), counter("outer", "reads"), counter("side", "reads"), len(page.lists), len(page.listKeys), len(page.dataSources))
	}
	// The retained snapshot and unrelated windows must stay unchanged.
	near := rt.DispatchAction(inner6.Action, "2")
	_, outerNear := nestedFixtureLists(t, near)
	if nestedFixtureInner(t, outerNear, 6).ScrollIndex != 2 || inner6.ScrollIndex != 0 || counter("inner", "reads") != 70 {
		t.Fatal("in-window scroll rebuilt the guest or mutated a public snapshot")
	}
	rt.ApplyAction(side.Action, "600")
	rt.ApplyAction(inner6.Action, "500")
	ui = rt.ExportUI()
	sideNext, outerNext := nestedFixtureLists(t, ui)
	innerNext := nestedFixtureInner(t, outerNext, 6)
	unchangedInner := nestedFixtureInner(t, outerNext, 0)
	if sideNext.ScrollIndex != 600 || innerNext.ScrollIndex != 500 || innerNext.Action != inner6.Action ||
		findTaskNode(innerNext, "Button", "Inner 500") == nil || unchangedInner.ScrollIndex != 0 ||
		findTaskNode(unchangedInner, "Button", "Inner 0").Action != findTaskNode(inner0, "Button", "Inner 0").Action {
		t.Fatal("batched scroll changed the wrong list")
	}
	child := &innerNext.Children[500-innerNext.FirstIndex]
	input := findTaskNode(child, "TextInput", "")
	if input == nil {
		t.Fatal("missing nested input")
	}
	rt.ApplyAction(input.Action, "Nested edit")
	ui = rt.DispatchAction(outer.Action, "8")
	_, outerNext = nestedFixtureLists(t, ui)
	innerNext = nestedFixtureInner(t, outerNext, 6)
	child = &innerNext.Children[500-innerNext.FirstIndex]
	if innerNext.Action != inner6.Action || innerNext.ScrollIndex != 500 || findTaskNode(child, "TextInput", "").Value != "Nested edit" ||
		page.lists[inner0.Action] != nil || counter("inner", "unregisters") != 3 {
		t.Fatalf("outer boundary first=%d inner action=%q want=%q index=%d input=%q evicted=%v unregisters=%d",
			outerNext.FirstIndex, innerNext.Action, inner6.Action, innerNext.ScrollIndex, findTaskNode(child, "TextInput", "").Value, page.lists[inner0.Action] == nil, counter("inner", "unregisters"))
	}
	if other := nestedFixtureInner(t, outerNext, 7); other.ScrollIndex != 0 || findTaskNode(other, "TextInput", "").Value != "" {
		t.Fatal("inner state leaked into a neighboring row")
	}
	staleClick := findTaskNode(inner0, "Button", "Inner 0").Action
	ui = rt.DispatchAction(staleClick, "")
	if ui.State["clicked"] != "" {
		t.Fatal("evicted inner row click was accepted")
	}
	toggle := findTaskNode(&ui.Root, "Button", "Toggle side").Action
	ui = rt.DispatchAction(toggle, "")
	sideNext, outerNext = nestedFixtureLists(t, ui)
	if sideNext != nil || outerNext.Action != outer.Action || outerNext.ScrollIndex != 8 || nestedFixtureInner(t, outerNext, 6).ScrollIndex != 500 {
		t.Fatal("removing a sibling changed remaining list identities or positions")
	}
	ui = rt.DispatchAction(findTaskNode(&ui.Root, "Button", "Toggle side").Action, "")
	sideNext, outerNext = nestedFixtureLists(t, ui)
	if sideNext == nil || sideNext.Action == side.Action || sideNext.ScrollIndex != 0 || outerNext.ScrollIndex != 8 {
		t.Fatal("remount reused retired sibling state")
	}
	ui = rt.DispatchAction(side.Action, "601")
	sideNext, outerNext = nestedFixtureLists(t, ui)
	if sideNext.ScrollIndex != 0 {
		t.Fatal("retired sibling scroll action was accepted")
	}
	button := findTaskNode(nestedFixtureInner(t, outerNext, 6), "Button", "Inner 500")
	ui = rt.DispatchAction(button.Action, "")
	if ui.State["clicked"] != "500" {
		t.Fatalf("visible inner event closed over wrong guest row: %q", ui.State["clicked"])
	}
	if len(page.lists) != 16 || len(page.listKeys) != 16 || len(page.dataSources) != 16 || len(page.itemActions) != 140 ||
		counter("inner", "registers")-counter("inner", "unregisters") != 14 || counter("side", "unregisters") != 1 {
		t.Fatal("list positions, listeners, or events retained past their window lifetime")
	}
	rt.SetBackgrounded(true)
	rt.SetBackgrounded(false)
	ui = rt.ExportUI()
	_, outerNext = nestedFixtureLists(t, ui)
	resumed := nestedFixtureInner(t, outerNext, 6)
	if resumed.Action != inner6.Action || resumed.ScrollIndex != 500 || findTaskNode(resumed, "Button", "Inner 500").Action == button.Action {
		t.Fatal("resumed window lost its position or retained a hidden view action")
	}
}

func BenchmarkCompiledNestedListScroll(b *testing.B) {
	data := compiledNestedListsHAP(b)
	for _, mode := range []string{"adjacent", "jump"} {
		b.Run(mode, func(b *testing.B) {
			rt, err := NewRuntime(data, "arknested.hap")
			if err != nil {
				b.Fatal(err)
			}
			ui := rt.ExportUI()
			side, outer := nestedFixtureLists(b, ui)
			inner := nestedFixtureInner(b, outer, 6)
			if side == nil || inner.TotalItems < 4 {
				b.Fatal("missing independently scrolling windows")
			}
			var wire []byte
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				if mode == "adjacent" {
					rt.ApplyAction(inner.Action, []string{"1", "2"}[i%2])
				} else {
					rt.ApplyAction(side.Action, strconv.Itoa(50+(i%2)*750))
				}
				wire, err = rt.AppendUIJSON(wire[:0])
				if err != nil || len(wire) == 0 {
					b.Fatal(err)
				}
				i++
			}
			if err = json.Unmarshal(wire, &ui); err != nil || ui.Diagnostic != "" {
				b.Fatalf("invalid final view: %v %s", err, ui.Diagnostic)
			}
		})
	}
}
