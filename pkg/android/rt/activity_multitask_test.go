package rt

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestActivityMultiTaskAPK(t *testing.T) {
	path := os.Getenv("WASMANY_ACTIVITY_MULTITASK_APK")
	if path == "" {
		t.Skip("set WASMANY_ACTIVITY_MULTITASK_APK to the APK built by mobile/tests/activity-multitask")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mount := func(t *testing.T) *Env {
		t.Helper()
		v := vm.New()
		v.LogFunc = func(line string) { t.Log(line) }
		e := NewEnv(v, NewVFS(t.TempDir()))
		e.SurfaceWidth, e.SurfaceHeight = 380, 1448
		if err := e.MountAPK(apk); err != nil {
			t.Fatal(err)
		}
		return e
	}
	var find func(*UINodeSnap, string, string) *UINodeSnap
	find = func(node *UINodeSnap, text, hint string) *UINodeSnap {
		if node == nil || (text != "" && node.Text == text) || (hint != "" && node.Hint == hint) {
			return node
		}
		for _, child := range node.Children {
			if match := find(child, text, hint); match != nil {
				return match
			}
		}
		return nil
	}
	label := func(t *testing.T, e *Env, text string) *UINodeSnap {
		t.Helper()
		root := e.ExportUI().Root
		node := find(root, text, "")
		if node == nil {
			var labels []string
			var collect func(*UINodeSnap)
			collect = func(node *UINodeSnap) {
				if node != nil {
					if node.Text != "" {
						labels = append(labels, node.Text)
					}
					for _, child := range node.Children {
						collect(child)
					}
				}
			}
			collect(root)
			t.Fatalf("label %q missing, saw %q", text, labels)
		}
		return node
	}
	tap := func(t *testing.T, e *Env, text string) {
		t.Helper()
		node := label(t, e, text)
		if !e.TapViewWithRowToken(node.ID, node.RowToken) {
			t.Fatalf("click %q failed", text)
		}
		e.LayoutIfNeeded()
	}
	draft := func(t *testing.T, e *Env, screen string) *UINodeSnap {
		t.Helper()
		node := find(e.ExportUI().Root, "", screen+" draft")
		if node == nil {
			t.Fatalf("%s draft missing", screen)
		}
		return node
	}
	write := func(t *testing.T, e *Env, screen, value string) {
		t.Helper()
		if !e.SetViewTextWithRowToken(draft(t, e, screen).ID, value, 0) {
			t.Fatalf("could not write %s draft", screen)
		}
	}
	read := func(t *testing.T, e *Env, screen, value string) {
		t.Helper()
		if got := draft(t, e, screen).Text; got != value {
			t.Fatalf("%s draft got %q, want %q", screen, got, value)
		}
	}
	boot := func(t *testing.T) *Env {
		t.Helper()
		e := mount(t)
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		return e
	}
	back := func(t *testing.T, e *Env) {
		t.Helper()
		if !e.ExportUI().CanGoBack || !e.Back() {
			t.Fatal("missing task Back")
		}
	}
	save := func(t *testing.T, source *Env) []byte {
		t.Helper()
		state, err := source.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	restore := func(t *testing.T, state []byte) *Env {
		t.Helper()
		target := mount(t)
		if err := target.BootWithActivityState(state); err != nil {
			t.Fatal(err)
		}
		return target
	}
	t.Run("new-task-resumes-entire-stack-and-preserves-drafts", func(t *testing.T) {
		e := boot(t)
		write(t, e, "Home", "Home 草稿")
		home := e.TopAct
		tap(t, e, "Open lab task")
		label(t, e, "Task 2 root")
		write(t, e, "Lab", "Lab 草稿")
		lab := e.TopAct
		tap(t, e, "Open details")
		label(t, e, "Task 2 child")
		write(t, e, "Detail", "Detail 草稿")
		detail := e.TopAct
		tap(t, e, "Home task")
		if e.TopAct != home || len(e.activityStack) != 0 {
			t.Fatal("NEW_TASK did not bring the previous Home task forward")
		}
		label(t, e, "Task 1 root")
		read(t, e, "Home", "Home 草稿")
		tap(t, e, "Open lab task")
		if e.TopAct != detail || len(e.activityStack) != 1 {
			t.Fatal("bringing Lab forward did not preserve its top Activity")
		}
		read(t, e, "Detail", "Detail 草稿")
		if !home.GetField("_stopped").Bool() || !lab.GetField("_stopped").Bool() || detail.GetField("_stopped").Bool() {
			t.Fatal("only the active task's top Activity may be started")
		}

		target := restore(t, save(t, e))
		label(t, target, "Task 2 child")
		label(t, target, "Restored")
		read(t, target, "Detail", "Detail 草稿")
		// Capturing again before either covered Activity runs onCreate must
		// preserve both pending view states and the ordering of the tasks.
		target = restore(t, save(t, target))
		back(t, target)
		label(t, target, "Task 2 root")
		read(t, target, "Lab", "Lab 草稿")
		back(t, target)
		label(t, target, "Task 1 root")
		label(t, target, "Restored")
		read(t, target, "Home", "Home 草稿")
		if target.ExportUI().CanGoBack {
			t.Fatal("finished task remained in the return order")
		}
		tap(t, target, "Open single task")
		label(t, target, "Task 3 root")
	})
	t.Run("affinity-and-cross-task-results", func(t *testing.T) {
		e := boot(t)
		tap(t, e, "Open lab in place")
		label(t, e, "Task 1 child")
		back(t, e)
		tap(t, e, "Open lab for result")
		label(t, e, "Task 2 root")
		e = restore(t, save(t, e))
		tap(t, e, "Finish with result")
		label(t, e, "Home result 41/0 none")
		tap(t, e, "Open lab task")
		tap(t, e, "Open details")
		tap(t, e, "Open local task")
		label(t, e, "Local")
		label(t, e, "Task 1 child")
		back(t, e)
		label(t, e, "Home")
		back(t, e)
		label(t, e, "Detail")
		label(t, e, "Task 3 child")
	})
	t.Run("single-task-reuses-a-covered-instance-after-restoration", func(t *testing.T) {
		e := boot(t)
		tap(t, e, "Open single task")
		label(t, e, "Task 2 root")
		write(t, e, "Single", "single draft")
		tap(t, e, "Open details")
		tap(t, e, "Home task")
		target := restore(t, save(t, e))
		label(t, target, "Home")
		tap(t, target, "Open single task")
		label(t, target, "Task 2 root")
		label(t, target, "Single intent first to first")
		label(t, target, "Restored")
		read(t, target, "Single", "single draft")
		tap(t, target, "Open details")
		tap(t, target, "Bring single task")
		label(t, target, "Single intent first to again")
		read(t, target, "Single", "single draft")
		back(t, target)
		label(t, target, "Home")
	})
	t.Run("move-to-back-and-multiple-tasks", func(t *testing.T) {
		e := boot(t)
		tap(t, e, "Open lab task")
		write(t, e, "Lab", "first")
		tap(t, e, "Move task back")
		label(t, e, "Task 1 root")
		tap(t, e, "Open second lab task")
		label(t, e, "Task 3 root")
		read(t, e, "Lab", "")
		back(t, e)
		label(t, e, "Home")
		tap(t, e, "Open lab task")
		label(t, e, "Task 2 root")
		read(t, e, "Lab", "first")
	})
	t.Run("hidden-task-switch-defers-resume", func(t *testing.T) {
		e := boot(t)
		home := e.TopAct
		e.SetBackgrounded(true)
		tap(t, e, "Open lab task")
		lab := e.TopAct
		if !home.GetField("_stopped").Bool() || lab.GetField("_started").Bool() {
			t.Fatal("opening a background task started an Activity while hidden")
		}
		e.SetBackgrounded(false)
		if !lab.GetField("_started").Bool() || lab.GetField("_paused").Bool() {
			t.Fatal("foreground task did not resume")
		}
		e.SetBackgrounded(true)
		tap(t, e, "Finish with result")
		if e.TopAct != home || !home.GetField("_stopped").Bool() {
			t.Fatal("closing the hidden task resumed another Activity prematurely")
		}
		e.SetBackgrounded(false)
		if home.GetField("_stopped").Bool() || home.GetField("_paused").Bool() {
			t.Fatal("previous task did not resume after becoming visible")
		}
	})
	t.Run("unaffiliated-task-and-invalid-saved-task", func(t *testing.T) {
		e := boot(t)
		tap(t, e, "Open unaffiliated")
		label(t, e, "Task 2 root")
		snapshot := save(t, e)
		change := map[string]func(*activityStateSnapshot){
			"bad serial":        func(s *activityStateSnapshot) { s.TaskSerial = 0 },
			"duplicate task":    func(s *activityStateSnapshot) { s.Background[0].Info.ID = s.Task.ID },
			"cross-task result": func(s *activityStateSnapshot) { s.Stack[0].ResultTarget = 2 },
		}
		for name, mutate := range change {
			t.Run(name, func(t *testing.T) {
				var state activityStateSnapshot
				if err := json.Unmarshal(snapshot, &state); err != nil {
					t.Fatal(err)
				}
				mutate(&state)
				bad, err := json.Marshal(state)
				if err != nil {
					t.Fatal(err)
				}
				target := mount(t)
				if err := target.BootWithActivityState(bad); err == nil || target.AppObj != nil || target.TopAct != nil {
					t.Fatalf("corrupt task reached startup: %v", err)
				}
			})
		}
	})
}
