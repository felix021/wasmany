package rt

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/preferences"
)

func TestAndroidTasksAPK(t *testing.T) {
	path := os.Getenv("WASMANY_TASKS_APK")
	if path == "" {
		t.Skip("set WASMANY_TASKS_APK to the APK built by mobile/tests/tasks/android/build.sh")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	persisted := make(preferences.Snapshot)
	save := func(edit preferences.Edit) {
		if persisted[edit.Scope] == nil || edit.Clear {
			persisted[edit.Scope] = make(map[string]string)
		}
		for key, value := range edit.Values {
			if value == nil {
				delete(persisted[edit.Scope], key)
			} else {
				persisted[edit.Scope][key] = *value
			}
		}
	}
	boot := func() *Env {
		t.Helper()
		v := vm.New()
		v.LogFunc = func(message string) { t.Log(message) }
		v.Profile = make(map[string]uint64)
		e := NewEnv(v, NewVFS(t.TempDir()))
		e.SavePreferences = save
		e.RestorePreferences(persisted)
		if err := e.MountAPK(apk); err != nil {
			t.Fatal(err)
		}
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		return e
	}
	var find func(*UINodeSnap, func(*UINodeSnap) bool) *UINodeSnap
	find = func(n *UINodeSnap, match func(*UINodeSnap) bool) *UINodeSnap {
		if n == nil || match(n) {
			return n
		}
		for _, child := range n.Children {
			if result := find(child, match); result != nil {
				return result
			}
		}
		return nil
	}
	text := func(e *Env, value string) *UINodeSnap {
		t.Helper()
		found := find(e.ExportUI().Root, func(n *UINodeSnap) bool { return n.Text == value })
		if found == nil {
			t.Fatalf("screen missing text %q", value)
		}
		return found
	}
	tap := func(e *Env, label string) {
		t.Helper()
		button := text(e, label)
		if !e.TapViewWithRowToken(button.ID, button.RowToken) {
			t.Fatalf("tap %q rejected", label)
		}
		e.LayoutIfNeeded()
	}

	e := boot()
	text(e, "Task 0")
	tap(e, "Jump")
	list := find(e.ExportUI().Root, func(n *UINodeSnap) bool { return n.Tag == "ListView" })
	if list == nil || !e.ScrollViewBy(list.ID, 0, 23) {
		t.Fatal("list scrolling unavailable")
	}
	anchor := text(e, "Task 500")
	if anchor.Frame == nil || anchor.Frame[1] != -23 {
		t.Fatalf("partial first row after scroll: %+v", anchor)
	}
	bindsBefore := e.VM.Steps
	tap(e, "Insert")
	t.Logf("head insertion and viewport rebuild used %d Dalvik steps", e.VM.Steps-bindsBefore)
	text(e, "First task 500 / 501")
	if got := text(e, "Task 500"); got.Frame[1] != anchor.Frame[1] {
		t.Fatalf("insert moved anchor: %v vs %v", got.Frame, anchor.Frame)
	}
	tap(e, "Delete")
	text(e, "First task 500 / 500")
	if got := text(e, "Task 500"); got.Frame[1] != anchor.Frame[1] {
		t.Fatalf("delete moved anchor: %v vs %v", got.Frame, anchor.Frame)
	}

	const rowBind = "Lorg/example/tasks/Main$Rows;.getView"
	bindProfile := e.VM.Profile[rowBind]
	if bindProfile == 0 {
		t.Fatal("could not verify guest row binding")
	}
	old := text(e, "Task 501")
	tap(e, "Task 501")
	text(e, "Edit task 501")
	if got := e.ExportUI(); !got.CanGoBack || got.Overlay != nil {
		t.Fatal("expected a native Activity with back navigation")
	}
	if !e.Back() {
		t.Fatal("back from the editor was rejected")
	}
	if e.ExportUI().CanGoBack || e.TapViewWithRowToken(old.ID, old.RowToken) {
		t.Fatal("editor remained on the stack or a tap from before navigation was accepted")
	}
	if e.VM.Profile[rowBind] != bindProfile {
		t.Fatal("returning without changes rebound the visible rows")
	}
	if got := text(e, "Task 501"); got.ID != old.ID || got.RowToken == old.RowToken {
		t.Fatal("unchanged row was either rebound or retained an old navigation token")
	}
	tap(e, "Task 501")
	input := find(e.ExportUI().Root, func(n *UINodeSnap) bool { return strings.HasSuffix(n.Tag, "EditText") })
	if input == nil || input.Text != "Task 501" || !e.SetViewTextWithRowToken(input.ID, "Edited 501", 0) {
		t.Fatalf("editor input unavailable: %+v", input)
	}
	tap(e, "Save")
	text(e, "Edited 501")
	if got := text(e, "Task 500"); got.Frame[1] != anchor.Frame[1] {
		t.Fatalf("save moved anchor: %v vs %v", got.Frame, anchor.Frame)
	}
	if e.ExportUI().CanGoBack || e.SetViewTextWithRowToken(input.ID, "Late edit", 0) {
		t.Fatal("finished editor remained on the stack or accepted late input")
	}
	if got := persisted["tasks"]["task-501"]; got != "sEdited 501" {
		t.Fatalf("persistent title = %q", got)
	}

	restarted := boot()
	text(restarted, "Task 0")
	tap(restarted, "Jump")
	text(restarted, "Edited 501")
}
