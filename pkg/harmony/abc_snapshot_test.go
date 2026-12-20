package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func compiledArkPerfHAP(t testing.TB) []byte {
	t.Helper()
	file := os.Getenv("WASMANY_ARKPERF_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the nested ViewPU test HAP")
		}
		file = filepath.Join(t.TempDir(), "arkperf.hap")
		if output, err := exec.Command(python, "../../mobile/tests/arkperf/build_hap.py", file).CombinedOutput(); err != nil {
			t.Fatalf("generate nested ViewPU HAP: %v %s", err, output)
		}
	}
	hap, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestArkNestedPaintReuse(t *testing.T) {
	rt, err := NewRuntime(compiledArkPerfHAP(t), "arkperf.hap")
	if err != nil {
		t.Fatal(err)
	}
	paints := 0
	rt.OnHiLog = func(_, _, msg string) {
		if msg == "Child.paint" {
			paints++
		}
	}
	ui := rt.ExportUI()
	button := func(label string) *HarmonyNode {
		t.Helper()
		n := findTaskNode(&ui.Root, "Button", label)
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || n == nil {
			t.Fatalf("missing %s in %s: %s", label, ui.RenderMode, ui.Diagnostic)
		}
		return n
	}
	row := func(label string) arkChild {
		t.Helper()
		for _, child := range rt.activePage.children {
			if child.component.s == "LifeCard" && child.component.props["title"].s == label {
				return child
			}
		}
		t.Fatalf("missing child %s", label)
		return arkChild{}
	}
	a, b := row("Row A"), row("Row B")
	if a.key.owner == 0 || b.key.owner == 0 || a.key.owner == b.key.owner || a.paint == nil || b.paint == nil ||
		row("Child Alpha").paint != nil {
		t.Fatal("expected cacheable leaves under distinct parents and a separately executed effectful child")
	}
	actionA, actionB := button("Row A - 0").Action, button("Row B - 0").Action
	renders, effects := rt.activePage.renderID, paints
	for i := 0; i < 4; i++ {
		if next := rt.ExportUI(); !reflect.DeepEqual(next, ui) {
			t.Fatal("idle export changed the published UI")
		}
	}
	if rt.activePage.renderID != renders || paints != effects {
		t.Fatal("idle export executed guest render code")
	}

	button("Row A - 0").Text = "caller edit"
	ui.Root.Children[0].Type = "caller edit"
	ui.Pages[0] = "caller edit"
	next := rt.ExportUI()
	if next.Pages[0] == "caller edit" || next.Root.Children[0].Type == "caller edit" ||
		findTaskNode(&next.Root, "Button", "Row A - 0") == nil {
		t.Fatal("returned tree or metadata aliases the cached snapshot")
	}
	ui = rt.DispatchAction(actionA, "")
	button("Row A - 1")
	button("Row B - 0")
	if row("Row A").paint == a.paint || row("Row B").paint != b.paint || paints != effects+1 {
		t.Fatal("local event did not update exactly the affected nested leaf, or skipped a guest side effect")
	}
	updatedA := row("Row A").paint
	ui = rt.DispatchAction(button("Swap rows").Action, "")
	if button("Row A - 1").Action != actionA || button("Row B - 0").Action != actionB ||
		row("Row A").paint != updatedA || row("Row B").paint != b.paint {
		t.Fatal("keyed reorder lost a cached paint or rebound its actions")
	}
	ui = rt.DispatchAction(actionB, "")
	button("Row A - 1")
	button("Row B - 1")
	ui = rt.DispatchAction(button("Toggle child").Action, "")
	if findTaskNode(&ui.Root, "Text", "Child Alpha - 0") != nil {
		t.Fatal("conditional removal retained child output")
	}
	ui = rt.DispatchAction(button("Toggle child").Action, "")
	if findTaskNode(&ui.Root, "Text", "Child Alpha - 0") == nil {
		t.Fatal("conditional remount did not execute its child")
	}
	rt.State["name"] = "Host"
	ui = rt.ExportUI()
	if findTaskNode(&ui.Root, "Text", "Child Host - 0") == nil {
		t.Fatal("cached tree missed a public page state edit")
	}
}

func TestArkSnapshotCopiesNestedData(t *testing.T) {
	root := HarmonyNode{Type: "Column", Children: []HarmonyNode{{
		Type: "Row", Pan: &panOptions{Distance: 7}, Gestures: map[string]string{"tap": "original"},
		Children: []HarmonyNode{{Type: "Text", Text: "owned by runtime"}},
	}, {Type: "Footer"}}}
	children, pans := snapshotSize(&root)
	snap := arkSnapshot{root: root, descendants: children, pans: pans}
	first, second := snap.publicRoot(), snap.publicRoot()
	first.Children[0].Pan.Distance = 100
	first.Children[0].Gestures["tap"] = "changed"
	first.Children[0].Children[0].Text = "changed"
	first.Children[0].Children = append(first.Children[0].Children, HarmonyNode{Type: "Extra"})
	if second.Children[0].Pan.Distance != 7 || root.Children[0].Gestures["tap"] != "original" ||
		second.Children[0].Children[0].Text != "owned by runtime" || first.Children[1].Type != "Footer" {
		t.Fatal("snapshot gesture, pan options, or child slice is shared")
	}
}

func TestArkScrollSnapshotOwnership(t *testing.T) {
	rt, err := NewRuntime(compiledLazyListHAP(t), "arklists.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	list := findTaskNode(&ui.Root, "List", "")
	if list == nil {
		t.Fatal(ui.Diagnostic)
	}
	list.Children[0].Children[0].Text = "caller edit"
	next := rt.DispatchAction(list.Action, "1")
	list = findTaskNode(&next.Root, "List", "")
	if list == nil || list.ScrollIndex != 1 || list.Children[0].Children[0].Text != "Row 0" {
		t.Fatal("pure scroll used caller-owned nodes")
	}
}

func BenchmarkArkNestedAction(b *testing.B) {
	rt, err := NewRuntime(compiledArkPerfHAP(b), "arkperf.hap")
	if err != nil {
		b.Fatal(err)
	}
	ui := rt.ExportUI()
	button := findTaskNode(&ui.Root, "Button", "Row A - 0")
	if button == nil {
		b.Fatal(ui.Diagnostic)
	}
	action := button.Action
	b.ReportAllocs()
	for b.Loop() {
		if ui := rt.DispatchAction(action, ""); ui.Diagnostic != "" {
			b.Fatal(ui.Diagnostic)
		}
	}
}
