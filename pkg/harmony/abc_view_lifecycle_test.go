package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func compiledArkLifeHAP(t testing.TB) []byte {
	t.Helper()
	file := os.Getenv("WASMANY_ARKLIFE_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the lifecycle test HAP")
		}
		file = filepath.Join(t.TempDir(), "arklife.hap")
		if output, err := exec.Command(python, "../../mobile/tests/arklife/build_hap.py", file).CombinedOutput(); err != nil {
			t.Fatalf("generate lifecycle HAP: %v %s", err, output)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledArkLifecycle(t *testing.T) {
	hap := compiledArkLifeHAP(t)
	rt, err := NewRuntime(hap, "arklife.hap")
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	rt.OnHiLog = func(_, _, msg string) { logs = append(logs, msg) }
	ui := rt.ExportUI()
	check := func(typ, label string) *HarmonyNode {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("ABC mode %s: %s", ui.RenderMode, ui.Diagnostic)
		}
		node := findTaskNode(&ui.Root, typ, label)
		if node == nil {
			t.Fatalf("missing %s %q (page %s): %+v", typ, label, ui.CurrentPage, ui.Root)
		}
		return node
	}
	click := func(label string) {
		t.Helper()
		ui = rt.DispatchAction(check("Button", label).Action, "")
	}
	events := func(expected ...string) {
		t.Helper()
		if !reflect.DeepEqual(logs, expected) {
			t.Fatalf("lifecycle order\ngot  %q\nwant %q", logs, expected)
		}
		logs = nil
	}
	check("Text", "Index show 1")
	check("Text", "Child Alpha - 0")
	check("Button", "Row A - 0")
	check("Button", "Row B - 0")
	events("Ability.create", "Ability.stage", "Ability.foreground", "Index.appear",
		"Child Alpha.construct", "Child Alpha.appear", "Child Alpha.build",
		"Row A.construct", "Row A.appear", "Row A.build", "Row B.construct", "Row B.appear", "Row B.build",
		"Index.build", "Index.show")
	if len(rt.abcSubscribers) != 4 || len(rt.activePage.children) != 3 {
		t.Fatalf("mount retention subscribers=%d children=%d", len(rt.abcSubscribers), len(rt.activePage.children))
	}
	ui = rt.ExportUI()
	events()
	click("Bump child")
	check("Text", "Child Alpha - 1")
	click("Rename")
	check("Text", "Child Beta - 1")
	events("Child Beta.update")
	click("Row A - 0")
	rowA := check("Button", "Row A - 1").Action
	removedChild := check("Button", "Bump child").Action
	click("Swap rows")
	check("Button", "Row A - 1")
	check("Button", "Row B - 0")
	if rowA != check("Button", "Row A - 1").Action {
		t.Fatal("row action changed when its sibling moved")
	}
	events()
	click("Toggle child")
	if findTaskNode(&ui.Root, "Text", "Child Beta - 1") != nil ||
		len(rt.abcSubscribers) != 3 || len(rt.activePage.children) != 2 {
		t.Fatal("removed child retained a subscriber or component")
	}
	events("Child Beta.disappear", "Child Beta.delete")
	ui = rt.DispatchAction(removedChild, "")
	check("Button", "Row A - 1")
	events()
	click("Toggle child")
	check("Text", "Child Beta - 0")
	check("Button", "Row A - 1")
	events("Child Beta.construct", "Child Beta.appear", "Child Beta.build")

	rt.SetBackgrounded(true)
	rt.SetBackgrounded(true)
	ui = rt.ExportUI()
	check("Text", "Index show 1")
	events("Index.hide", "Ability.background")
	rt.SetBackgrounded(false)
	rt.SetBackgrounded(false)
	ui = rt.ExportUI()
	check("Text", "Index show 2")
	check("Button", "Row A - 1")
	events("Ability.foreground", "Index.show")

	click("Open details")
	check("Text", "Details")
	if !ui.CanGoBack {
		t.Fatal("details cannot go back")
	}
	events("Index.hide", "Detail.appear", "Detail.show")
	detail := rt.activePage
	click("Back")
	check("Text", "Index show 3")
	check("Button", "Row A - 1")
	events("Detail.hide", "Detail.disappear", "Detail.delete", "Index.show")
	if len(rt.abcSubscribers) != 4 || detail.props != nil || detail.children != nil || detail.closures != nil {
		t.Fatal("discarded detail retained state")
	}
	click("Open details")
	check("Text", "Details")
	if detail == rt.activePage {
		t.Fatal("return reused the discarded detail")
	}
	events("Index.hide", "Detail.appear", "Detail.show")
	rt.DispatchAction("router:back", "")
	events("Detail.hide", "Detail.disappear", "Detail.delete", "Index.show")

	cold, err := NewRuntime(hap, "arklife.hap")
	if err != nil {
		t.Fatal(err)
	}
	cold.OnHiLog = rt.OnHiLog
	cold.SetBackgrounded(true)
	cold.ExportUI()
	for _, event := range logs {
		if strings.HasSuffix(event, ".show") || strings.HasSuffix(event, ".foreground") || strings.HasSuffix(event, ".background") {
			t.Fatalf("hidden startup fired visibility callback %q", event)
		}
	}
	logs = nil
	cold.SetBackgrounded(false)
	cold.ExportUI()
	events("Ability.foreground", "Index.show")
}

func BenchmarkArkLifecycleSnapshot(b *testing.B) {
	hap := compiledArkLifeHAP(b)
	rt, err := NewRuntime(hap, "arklife.hap")
	if err != nil {
		b.Fatal(err)
	}
	updates := 0
	rt.OnHiLog = func(_, _, msg string) {
		if strings.HasSuffix(msg, ".update") {
			updates++
		}
	}
	if ui := rt.ExportUI(); ui.Diagnostic != "" {
		b.Fatal(ui.Diagnostic)
	}
	updates = 0
	b.ReportAllocs()
	for b.Loop() {
		if ui := rt.ExportUI(); ui.Diagnostic != "" {
			b.Fatal(ui.Diagnostic)
		}
	}
	b.ReportMetric(float64(updates)/float64(b.N), "updates/op")
}

func TestArkViewFailedBuildCleanup(t *testing.T) {
	rt, err := NewRuntime(compiledArkLifeHAP(t), "arklife.hap")
	if err != nil {
		t.Fatal(err)
	}
	var deleted int
	rt.OnHiLog = func(_, _, msg string) {
		if strings.HasSuffix(msg, ".delete") {
			deleted++
		}
	}
	// Reject a real instruction after all three custom children were built.
	for i := range rt.ABC.Classes {
		for j := range rt.ABC.Classes[i].Methods {
			m := &rt.ABC.Classes[i].Methods[j]
			if m.Name == "IndexRoot#initialRender" {
				m.Code[len(m.Code)-1] = 0xff
			}
		}
	}
	for i := 0; i < 3; i++ {
		ui := rt.ExportUI()
		if ui.RenderMode != "inspector" || !strings.Contains(ui.Diagnostic, "(0xff)") {
			t.Fatalf("expected malformed instruction diagnostic, got %q", ui.Diagnostic)
		}
		if len(rt.abcSubscribers) != 1 || len(rt.activePage.children) != 0 || deleted != 3*(i+1) {
			t.Fatalf("failed rebuild retained component state: subscribers=%d children=%d deleted=%d",
				len(rt.abcSubscribers), len(rt.activePage.children), deleted)
		}
	}
}
