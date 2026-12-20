package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func compiledWindowEntry(t testing.TB) []byte {
	t.Helper()
	hap := os.Getenv("WASMANY_ARK_ENTRY_HAP")
	if hap == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the WindowStage HAP")
		}
		hap = filepath.Join(t.TempDir(), "window-entry.hap")
		if output, err := exec.Command(python, "../../mobile/tests/arkentry/build_hap.py", hap).CombinedOutput(); err != nil {
			t.Fatalf("build WindowStage HAP: %v %s", err, output)
		}
	}
	data, err := os.ReadFile(hap)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledWindowEntry(t *testing.T) {
	hap := compiledWindowEntry(t)
	rt, err := NewRuntime(hap, "window-entry.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.CurrentPage != "pages/Home" || ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.CanGoBack {
		t.Fatalf("stage did not load first page: %s %s %s", ui.CurrentPage, ui.RenderMode, ui.Diagnostic)
	}
	for _, label := range []string{
		"Window-loaded home", "Order: start-window-invalid-accepted-loaded", "Same window: true",
		"Showing: true", "Invalid code: 401", "Success code: 0",
	} {
		if findTaskNode(&ui.Root, "Text", label) == nil {
			t.Fatalf("missing %q in first page", label)
		}
	}
	if findTaskNode(&ui.Root, "Text", "Provisional page") != nil ||
		findTaskNode(&ui.Root, "Tabs", "") != nil || len(rt.tabPages) != 1 {
		t.Fatal("startup retained the provisional page")
	}
	ctx := &pandaExecCtx{rt: rt}
	active := rt.activePage
	for _, name := range []string{"", "/pages/Missing"} {
		result := ctx.windowStageCall("loadContent", []pandaVal{{kind: pvStr, s: name}})
		if result.kind != pvPromise || result.props["status"].i != 2 || result.props["result"].props["code"].i != 401 ||
			rt.pendingRoute != nil || rt.activePage != active {
			t.Fatalf("rejected route %q changed the window or resolved", name)
		}
	}
	rt.Pages = append(rt.Pages, "feature/Home")
	result := ctx.windowStageCall("loadContentByName", []pandaVal{{kind: pvStr, s: "Home"}})
	if result.kind != pvPromise || result.props["status"].i != 2 || rt.pendingRoute != nil {
		t.Fatal("ambiguous short name was accepted")
	}
	ctx.windowStageCall("loadContent", []pandaVal{{kind: pvStr, s: "pages/Other"}})
	ctx.route("pushUrl", []pandaVal{{kind: pvStr, s: "pages/Home"}})
	ui = rt.ExportUI()
	if ui.Diagnostic != "" || !ui.CanGoBack || len(rt.routeStack) != 2 ||
		rt.routeStack[0].name != "pages/Other" || ui.CurrentPage != "pages/Home" {
		t.Fatalf("navigation did not follow window content: %+v", ui)
	}
	rt.SetBackgrounded(true)
	if ctx.windowCall("isWindowShowing", nil).truthy() {
		t.Fatal("main window reported visible in background")
	}
	rt.SetBackgrounded(false)
	if !ctx.windowCall("isWindowShowing", nil).truthy() {
		t.Fatal("main window reported hidden in foreground")
	}
	other, err := NewRuntime(hap, "window-entry.hap")
	if err != nil {
		t.Fatal(err)
	}
	other.ExportUI()
	if rt.mainWindow().identity() == other.mainWindow().identity() {
		t.Fatal("main window was shared across instances")
	}
}

func BenchmarkCompiledWindowEntry(b *testing.B) {
	hap := compiledWindowEntry(b)
	b.ReportAllocs()
	for b.Loop() {
		rt, err := NewRuntime(hap, "window-entry.hap")
		if err != nil {
			b.Fatal(err)
		}
		if ui := rt.ExportUI(); ui.RenderMode != "abc" {
			b.Fatal(ui.Diagnostic)
		}
	}
}
