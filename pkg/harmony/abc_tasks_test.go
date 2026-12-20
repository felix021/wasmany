package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/felix021/wasmany/pkg/preferences"
)

func compiledTasksHAP(t testing.TB) []byte {
	t.Helper()
	file := os.Getenv("WASMANY_TASKS_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to generate the compiled tasks application")
		}
		file = filepath.Join(t.TempDir(), "tasks.hap")
		script := filepath.Join("..", "..", "mobile", "tests", "tasks", "harmony", "build_hap.py")
		if output, err := exec.Command(python, script, file).CombinedOutput(); err != nil {
			t.Fatalf("generate tasks HAP: %v %s", err, output)
		}
	}
	hap, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func findTaskNode(node *HarmonyNode, typ, text string) *HarmonyNode {
	if node.Type == typ && (text == "" || node.Text == text) {
		return node
	}
	for i := range node.Children {
		if found := findTaskNode(&node.Children[i], typ, text); found != nil {
			return found
		}
	}
	return nil
}

func TestCompiledTasks(t *testing.T) {
	hap := compiledTasksHAP(t)
	saved := preferences.Snapshot{"persistent": {}}
	var logs []string
	open := func() *Runtime {
		t.Helper()
		rt, err := NewRuntime(hap, "tasks.hap")
		if err != nil {
			t.Fatal(err)
		}
		rt.RestorePreferences(saved)
		rt.SavePreferences = func(edit preferences.Edit) {
			for key, value := range edit.Values {
				saved[edit.Scope][key] = *value
			}
		}
		rt.OnHiLog = func(level, tag, message string) {
			logs = append(logs, message)
		}
		return rt
	}
	list := func(ui UIExport, target int, label string) *HarmonyNode {
		t.Helper()
		if ui.Diagnostic != "" || ui.RenderMode != "abc" || ui.CurrentPage != "pages/Index" || ui.CanGoBack {
			t.Fatalf("list route %s mode=%s: %s", ui.CurrentPage, ui.RenderMode, ui.Diagnostic)
		}
		node := findTaskNode(&ui.Root, "List", "")
		if node == nil {
			t.Fatal("no List node")
		}
		first := arkListFirst(target, 1000, 0)
		if node.FirstIndex != first || node.ScrollIndex != target || node.TotalItems != 1000 ||
			len(node.Children) != min(arkListWindowSize, 1000-first) {
			t.Fatalf("list window: first=%d scroll=%d count=%d rendered=%d", node.FirstIndex, node.ScrollIndex, node.TotalItems, len(node.Children))
		}
		if findTaskNode(node, "Button", label) == nil {
			t.Fatalf("task %q absent", label)
		}
		return node
	}
	click := func(rt *Runtime, ui UIExport, title string) UIExport {
		t.Helper()
		node := findTaskNode(&ui.Root, "Button", title)
		if node == nil || node.Action == "" {
			t.Fatalf("missing action for %q", title)
		}
		return rt.DispatchAction(node.Action, "")
	}
	rt := open()
	ui := rt.ExportUI()
	firstList := list(ui, 0, "Task 0")
	staleRow := findTaskNode(firstList, "Button", "Task 0").Action
	if tabs := findTaskNode(&ui.Root, "Tabs", ""); tabs != nil {
		t.Fatal("compiled router emitted package navigation tabs")
	}
	ui = rt.DispatchAction("page:pages/DetailPage", "")
	list(ui, 0, "Task 0")
	for _, index := range []int{990, 999, 500} {
		ui = rt.DispatchAction(firstList.Action, strconv.Itoa(index))
		next := list(ui, index, "Task "+strconv.Itoa(index))
		if next.Action != firstList.Action {
			t.Fatal("list action changed")
		}
	}
	ui = rt.DispatchAction(staleRow, "")
	list(ui, 500, "Task 501")
	ui = click(rt, ui, "Jump")
	list(ui, 500, "Task 501")
	staleRow = findTaskNode(&ui.Root, "Button", "Task 501").Action
	ui = click(rt, ui, "Task 501")
	if ui.CurrentPage != "pages/DetailPage" || ui.Diagnostic != "" || ui.Toast != "" || !ui.CanGoBack {
		t.Fatalf("detail route %s: %s", ui.CurrentPage, ui.Diagnostic)
	}
	input := findTaskNode(&ui.Root, "TextInput", "")
	if input == nil || input.Value != "Task 501" {
		t.Fatalf("task editor input: %+v", input)
	}
	rt.ApplyAction(input.Action, "Edited 501")
	ui = click(rt, ui, "Save")
	if updated := list(ui, 500, "Edited 501"); updated.Action != firstList.Action {
		t.Fatal("back did not retain the original list")
	}
	ui = rt.DispatchAction(staleRow, "")
	list(ui, 500, "Edited 501")
	want := []string{"Index.appear", "Index.build", "Index.show", "Index.hide",
		"Detail.appear", "Detail.build", "Detail.show", "Detail.hide", "Detail.disappear", "Index.show"}
	if !reflect.DeepEqual(logs, want) {
		t.Fatalf("lifecycle order %q; want %q", logs, want)
	}
	if got := saved["persistent"]["taskNames"]; got != `{"501":"Edited 501"}` {
		t.Fatalf("preferences %s", got)
	}

	rt = open()
	ui = rt.ExportUI()
	list(ui, 0, "Task 0")
	ui = click(rt, ui, "Jump")
	list(ui, 500, "Edited 501")
	ui = click(rt, ui, "Edited 501")
	input = findTaskNode(&ui.Root, "TextInput", "")
	if input == nil || input.Value != "Edited 501" {
		t.Fatalf("restored editor: %+v", input)
	}
	logs = nil
	ui = rt.DispatchAction(input.Action, "blocked")
	ui = rt.DispatchAction("router:back", "")
	if ui.CurrentPage != "pages/DetailPage" || !ui.CanGoBack || ui.Diagnostic != "" {
		t.Fatalf("onBackPress did not keep the active detail: %s %t %q", ui.CurrentPage, ui.CanGoBack, ui.Diagnostic)
	}
	input = findTaskNode(&ui.Root, "TextInput", "")
	if input == nil || input.Value != "blocked" {
		t.Fatalf("intercepted back lost draft: %+v", input)
	}
	rt.ApplyAction(input.Action, "unsaved")
	ui = rt.DispatchAction("router:back", "")
	list(ui, 500, "Edited 501")
	ui = click(rt, ui, "Edited 501")
	input = findTaskNode(&ui.Root, "TextInput", "")
	if input == nil || input.Value != "Edited 501" || !ui.CanGoBack {
		t.Fatalf("new detail reused discarded draft: %+v", input)
	}
	want = []string{"Detail.back", "Detail.back", "Detail.hide", "Detail.disappear",
		"Index.show", "Index.hide", "Detail.appear", "Detail.build", "Detail.show"}
	if !reflect.DeepEqual(logs, want) {
		t.Fatalf("system back lifecycle order %q; want %q", logs, want)
	}
}
