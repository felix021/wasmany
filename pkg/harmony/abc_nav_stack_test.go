package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func compiledNavStackHAP(t testing.TB) []byte {
	t.Helper()
	hap := os.Getenv("WASMANY_ARK_STACK_HAP")
	if hap == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the navigation stack test HAP")
		}
		hap = filepath.Join(t.TempDir(), "stack.hap")
		if output, err := exec.Command(python, "../../mobile/tests/navigation/stack/build_hap.py", hap).CombinedOutput(); err != nil {
			t.Fatalf("build navigation stack HAP: %v %s", err, output)
		}
	}
	data, err := os.ReadFile(hap)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledArkNavStack(t *testing.T) {
	rt, err := NewRuntime(compiledNavStackHAP(t), "stack.hap")
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	rt.OnHiLog = func(_, _, msg string) { events = append(events, msg) }
	ui := rt.ExportUI()
	check := func(typ, label string) *HarmonyNode {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.CurrentPage != "pages/Index" || len(rt.routeStack) != 1 {
			t.Fatalf("navigation rendered outside its page: %s, %s, %q", ui.RenderMode, ui.CurrentPage, ui.Diagnostic)
		}
		n := findTaskNode(&ui.Root, typ, label)
		if n == nil {
			t.Fatalf("missing %s %q in %v", typ, label, ui.Root)
		}
		return n
	}
	click := func(label string) {
		t.Helper()
		ui = rt.DispatchAction(check("Button", label).Action, "")
	}
	logs := func(want ...string) {
		t.Helper()
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("lifecycle got %q, want %q", events, want)
		}
		events = nil
	}
	draft := func(value string) string {
		t.Helper()
		node := check("TextInput", "")
		if node.Value != value {
			t.Fatalf("draft got %q, want %q", node.Value, value)
		}
		return node.Action
	}
	check("Text", "Navigation home")
	check("Text", "Depth: 0")
	if ui.CanGoBack {
		t.Fatal("empty Navigation has back action")
	}
	logs("Index.show")
	home := rt.activePage
	click("Open editor")
	check("Text", "Edit task")
	check("Text", "Label: First")
	check("Text", "First param: First")
	check("Text", "Depth: 1")
	logs("Editor.ready", "Editor.show")
	first := home.navigation.active
	if !ui.CanGoBack || ui.State["readyName"] != "Editor" || len(rt.abcSubscribers) != 2 {
		t.Fatalf("first path not active: back=%t state=%v subscribers=%d", ui.CanGoBack, ui.State, len(rt.abcSubscribers))
	}
	ui = rt.DispatchAction(draft("New draft"), "First draft")
	oldAction := check("Button", "Return result").Action
	click("Open another editor")
	check("Text", "Label: Second")
	check("Text", "First param: First")
	check("Text", "Depth: 2")
	draft("New draft")
	logs("Editor.hide", "Editor.ready", "Editor.show")
	second := home.navigation.active
	if second == first || len(rt.abcSubscribers) != 3 {
		t.Fatal("same name did not create an independent editor")
	}
	ui = rt.DispatchAction(oldAction, "")
	check("Text", "Label: Second")
	logs()
	click("Return result")
	check("Text", "Label: First")
	check("Text", "Last result: Saved")
	draft("First draft")
	logs("Stack.pop", "Editor.hide", "Editor.disappear", "Editor.delete", "Editor.show")
	if ui.State["callbackName"] != "Editor" || ui.State["poppedName"] != "Editor" ||
		second.surface.state != nil || second.surface.children != nil || len(rt.abcSubscribers) != 2 {
		t.Fatalf("pop did not return info or release the removed editor: %+v, subscribers=%d", ui.State, len(rt.abcSubscribers))
	}

	click("Block system back")
	ui = rt.DispatchAction("router:back", "")
	check("Text", "Depth: 1")
	logs("Editor.back")
	rt.SetBackgrounded(true)
	rt.SetBackgrounded(true)
	rt.ApplyAction(check("Button", "Clear stack").Action, "")
	rt.ApplyAction("router:back", "")
	rt.SetBackgrounded(false)
	rt.SetBackgrounded(false)
	ui = rt.ExportUI()
	check("Text", "Depth: 1")
	draft("First draft")
	logs("Editor.hide", "Index.hide", "Index.show", "Editor.show")
	click("Allow system back")
	ui = rt.DispatchAction("router:back", "")
	check("Text", "Navigation home")
	check("Text", "Last result: Saved")
	logs("Editor.back", "Stack.pop", "Editor.hide", "Editor.disappear", "Editor.delete")
	if ui.CanGoBack || len(home.navigation.destinations) != 0 || len(rt.abcSubscribers) != 1 {
		t.Fatal("return left destination resources")
	}

	click("Open editor")
	draft("New draft")
	click("Open another editor")
	logs("Editor.ready", "Editor.show", "Editor.hide", "Editor.ready", "Editor.show")
	click("Clear stack")
	check("Text", "Depth: 0")
	logs("Editor.hide", "Editor.disappear", "Editor.delete", "Editor.disappear", "Editor.delete")
	if ui.CanGoBack || len(home.navigation.destinations) != 0 || len(rt.abcSubscribers) != 1 {
		t.Fatal("clear retained a destination or guest subscriber")
	}
	rt.OnHiLog = nil
	for i := 0; i < 128; i++ {
		click("Open editor")
		draft("New draft")
		ui = rt.DispatchAction("router:back", "")
		if ui.CanGoBack || len(home.navigation.destinations) != 0 || len(rt.abcSubscribers) != 1 {
			t.Fatalf("round trip %d retained an editor", i)
		}
	}
}
