package frameworks

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
	"github.com/felix021/wasmany/pkg/preferences"
)

func sdkTasksIPA(tb testing.TB) []byte {
	tb.Helper()
	path := os.Getenv("WASMANY_TASKS_IPA")
	if path == "" {
		tb.Skip("set WASMANY_TASKS_IPA to the IPA built by mobile/tests/tasks/ios/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return app
}

func bootSDKIPA(tb testing.TB, app []byte, prefs preferences.Snapshot) *Env {
	tb.Helper()
	return bootSDKIPAWithVFS(tb, app, prefs, NewVFS(""))
}

func bootSDKIPAWithVFS(tb testing.TB, app []byte, prefs preferences.Snapshot, vfs *VFS) *Env {
	tb.Helper()
	memory := mem.New()
	runtime := objc.New(memory)
	binary, name, err := vfs.MountIPA(app)
	if err != nil {
		tb.Fatal(err)
	}
	env := NewEnv(runtime, vfs)
	env.RestorePreferences(prefs)
	image, err := macho.Load(binary, memory, runtime.ResolveMachODataSymbol)
	if err != nil {
		tb.Fatal(err)
	}
	if err := runtime.AttachImage(image); err != nil {
		tb.Fatal(err)
	}
	runtime.CPU.MaxSteps = 80_000_000
	if err := runtime.RunInitAndLoad(); err != nil {
		tb.Fatal(err)
	}
	args := memory.Calloc(2, 8)
	memory.Write64(args, memory.AllocCString(vfs.BundleDir+"/"+name))
	if _, err := runtime.CPU.Call(image.EntryPoint, 1, args); err != nil {
		tb.Fatal(err)
	}
	return env
}

func findTaskNode(node *UISnapshotNode, class, text string) (match, row *UISnapshotNode) {
	if (class == "" || node.Class == class) && (text == "" || node.Text == text) {
		return node, nil
	}
	for _, child := range node.Children {
		match, row := findTaskNode(child, class, text)
		if match != nil {
			if node.TableRow != 0 {
				row = node
			}
			return match, row
		}
	}
	return nil, nil
}

func TestSDKTaskEditor(t *testing.T) {
	app := sdkTasksIPA(t)
	prefs := preferences.Snapshot{"standard": {}}
	env := bootSDKIPA(t, app, prefs)
	env.SavePreferences = func(edit preferences.Edit) {
		for key, value := range edit.Values {
			if value != nil {
				prefs[edit.Scope][key] = *value
			}
		}
	}

	jump := func(env *Env) *UISnapshotNode {
		snap := env.ExportUI()
		initial, _ := findTaskNode(snap.Root, "UILabel", "Task 0")
		table, _ := findTaskNode(snap.Root, "UITableView", "")
		button, _ := findTaskNode(snap.Root, "UIButton", "Jump")
		if snap.CanGoBack || !snap.NavigationBarHidden || snap.Title != "Tasks" || initial == nil || button == nil || table == nil || *table.TableHeight != 44000 ||
			len(table.Children) > 24 || !env.TapView(button.Ptr) {
			t.Fatal("initial list, Jump button, or visible cell limit is incorrect")
		}
		root := env.ExportUI().Root
		table, _ = findTaskNode(root, "UITableView", "")
		if table.TableOffset != 500*44 {
			t.Fatalf("jump offset %g", table.TableOffset)
		}
		return root
	}

	root := jump(env)
	_, row := findTaskNode(root, "UILabel", "Task 501")
	if row == nil || !env.TapTableRow(row.Ptr, row.TableRow) {
		t.Fatal("could not select Task 501")
	}
	detail := env.ExportUI()
	field, _ := findTaskNode(detail.Root, "UITextField", "Task 501")
	table, _ := findTaskNode(detail.Root, "UITableView", "")
	if !detail.CanGoBack || detail.Title != "Edit Task" || table != nil || field == nil || !field.Editable ||
		field.Placeholder != "Task name" || field.X != 8 || field.Y != 8 || field.W != 342 || field.H != 42 {
		t.Fatalf("wrong nav tree or nested input layout: field %+v, title %s", field, detail.Title)
	}
	if !env.EditText(field.Ptr, "change", "草稿 🌕") {
		t.Fatal("draft rejected")
	}
	env.NavigateBack()
	restored := env.ExportUI()
	_, row = findTaskNode(restored.Root, "UILabel", "Task 501")
	if restored.CanGoBack || row == nil || env.firstResponder != 0 || len(prefs["standard"]) != 0 ||
		env.EditText(field.Ptr, "change", "late") {
		t.Fatal("back failed to discard the draft, clear focus or reject detached input")
	}
	if !env.TapTableRow(row.Ptr, row.TableRow) {
		t.Fatal("could not reopen the same row")
	}
	field, _ = findTaskNode(env.ExportUI().Root, "UITextField", "Task 501")
	if field == nil {
		t.Fatal("unsaved draft survived navigation")
	}
	if !env.EditText(field.Ptr, "focus", "") || !env.EditText(field.Ptr, "change", "Edited 501") {
		t.Fatal("edit event rejected")
	}
	detail = env.ExportUI()
	field, _ = findTaskNode(detail.Root, "UITextField", "Edited 501")
	changed, _ := findTaskNode(detail.Root, "UILabel", "Changed")
	save, _ := findTaskNode(detail.Root, "UIButton", "Save")
	if field == nil || !field.Focused || changed == nil || save == nil || !env.TapView(save.Ptr) {
		t.Fatal("field snapshot, change event, or Save failed")
	}
	saved := env.ExportUI()
	edited, _ := findTaskNode(saved.Root, "UILabel", "Edited 501")
	if saved.Title != "Tasks" || env.firstResponder != 0 || edited == nil || len(prefs["standard"]) != 1 {
		t.Fatal("Save did not return to the list, clear focus, and retain the name")
	}
	restarted := bootSDKIPA(t, app, prefs)
	if edited, _ := findTaskNode(jump(restarted), "UILabel", "Edited 501"); edited == nil {
		t.Fatal("new runtime did not restore edited task from preferences")
	}
}

func BenchmarkSDKTaskJump(b *testing.B) {
	env := bootSDKIPA(b, sdkTasksIPA(b), nil)
	root := env.ExportUI().Root
	button, _ := findTaskNode(root, "UIButton", "Jump")
	table, _ := findTaskNode(root, "UITableView", "")
	if button == nil || table == nil {
		b.Fatal("list not ready")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		env.ScrollTable(table.Ptr, 0)
		env.TapView(button.Ptr)
	}
}
