package rt

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestActivityLaunchAPK(t *testing.T) {
	path := os.Getenv("WASMANY_ACTIVITY_LAUNCH_APK")
	if path == "" {
		t.Skip("set WASMANY_ACTIVITY_LAUNCH_APK to the APK built by mobile/tests/activity-launch")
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
	input := func(t *testing.T, e *Env) *UINodeSnap {
		t.Helper()
		node := find(e.ExportUI().Root, "", "Draft")
		if node == nil {
			t.Fatal("draft missing")
		}
		return node
	}
	start := func(t *testing.T, button string) *Env {
		t.Helper()
		e := mount(t)
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		tap(t, e, button)
		return e
	}
	checkpoint := func(t *testing.T, source *Env) *Env {
		t.Helper()
		state, err := source.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		target := mount(t)
		if err := target.BootWithActivityState(state); err != nil {
			t.Fatal(err)
		}
		return target
	}
	t.Run("single-top-and-explicit-set-intent", func(t *testing.T) {
		e := start(t, "Open plain")
		plain := e.TopAct
		tap(t, e, "Same with flag")
		if e.TopAct != plain || len(e.activityStack) != 1 {
			t.Fatal("SINGLE_TOP pushed a new Activity")
		}
		label(t, e, "New original to incoming")
		label(t, e, "Current original")
		label(t, e, "Create Start Resume Pause New Resume")
		tap(t, e, "Same and adopt")
		label(t, e, "New original to adopted")
		label(t, e, "Current adopted")
		tap(t, e, "Same without flag")
		label(t, e, "Plain 2")
		if len(e.activityStack) != 2 || !e.Back() {
			t.Fatal("standard launch did not leave the first instance on the stack")
		}
		label(t, e, "Plain 1")
		label(t, e, "Current adopted")
		tap(t, e, "Finish with result")
		label(t, e, "Home result 41/-1 plain")
	})
	t.Run("on-new-intent-can-queue-another-intent-before-resume", func(t *testing.T) {
		e := start(t, "Open plain")
		intent := e.VM.NewObjectWithData("Landroid/content/Intent;", &intentData{
			comp: e.TopAct.Class.Descriptor, flags: activityFlagSingleTop,
			extras: map[string]vm.Val{"name": vm.RefVal(e.VM.NewString("chain"))},
		})
		e.LaunchActivityIntent(intent)
		label(t, e, "New original to chained")
		label(t, e, "Create Start Resume Pause New New Resume")
		if len(e.activityStack) != 1 {
			t.Fatal("follow-up Intent changed the stack depth")
		}
	})

	t.Run("manifest-single-top", func(t *testing.T) {
		e := start(t, "Open single")
		single := e.TopAct
		tap(t, e, "Same without flag")
		label(t, e, "New original to same")
		if e.TopAct != single || len(e.activityStack) != 1 {
			t.Fatal("singleTop manifest did not reuse the current Activity")
		}
		tap(t, e, "Cover for result")
		tap(t, e, "Clear top new")
		label(t, e, "Single 1")
		label(t, e, "New original to clear-new")
		if e.TopAct != single || len(e.activityStack) != 1 {
			t.Fatal("CLEAR_TOP replaced the singleTop manifest target")
		}
	})
	t.Run("clear-top-reuse-and-replacement", func(t *testing.T) {
		e := start(t, "Open plain")
		if !e.SetViewTextWithRowToken(input(t, e).ID, "draft", 0) {
			t.Fatal("draft update failed")
		}
		plain := e.TopAct
		tap(t, e, "Cover for result")
		cover := e.TopAct
		tap(t, e, "Clear top reuse")
		label(t, e, "Plain 1")
		label(t, e, "Current clear-reuse")
		label(t, e, "Result 77/0 none")
		if !cover.GetField("_destroyed").Bool() || e.TopAct != plain || len(e.activityStack) != 1 || input(t, e).Text != "draft" {
			t.Fatal("CLEAR_TOP preserved the wrong stack or replaced the retained view")
		}
		tap(t, e, "Cover for result")
		cover = e.TopAct
		tap(t, e, "Clear top new")
		label(t, e, "Plain 4")
		label(t, e, "Current clear-new")
		if !cover.GetField("_destroyed").Bool() || !plain.GetField("_destroyed").Bool() ||
			len(e.activityStack) != 1 || input(t, e).Text != "" || !e.Back() {
			t.Fatal("standard CLEAR_TOP did not replace the old instance")
		}
		label(t, e, "Home result 41/0 none")
	})
	t.Run("clear-top-matches-nearest-instance", func(t *testing.T) {
		e := start(t, "Open plain")
		tap(t, e, "Same without flag")
		label(t, e, "Plain 2")
		tap(t, e, "Cover for result")
		tap(t, e, "Clear top reuse")
		label(t, e, "Plain 2")
		if len(e.activityStack) != 2 || !e.Back() {
			t.Fatal("CLEAR_TOP discarded the older instance")
		}
		label(t, e, "Plain 1")
	})

	t.Run("background-intents-are-delivered-on-resume", func(t *testing.T) {
		e := start(t, "Open plain")
		e.SetBackgrounded(true)
		tap(t, e, "Same with flag")
		tap(t, e, "Same and adopt")
		label(t, e, "No new intent")
		label(t, e, "Current original")
		label(t, e, "Create Start Resume Pause Stop")

		restored := checkpoint(t, e)
		label(t, restored, "RestoreCreate Start Restore New New Resume")
		label(t, restored, "New original to adopted")
		label(t, restored, "Current adopted")

		e.SetBackgrounded(false)
		label(t, e, "Create Start Resume Pause Stop Restart Start New New Resume")
		label(t, e, "Current adopted")
	})

	t.Run("set-intent-null-survives-restoration", func(t *testing.T) {
		e := start(t, "Open plain")
		if _, ex := e.VM.CallVirtual(e.TopAct, "setIntent", "(Landroid/content/Intent;)V", vm.NullVal()); ex != nil {
			t.Fatal(e.VM.FormatException(ex))
		}
		restored := checkpoint(t, e)
		label(t, restored, "Current null")
	})

	t.Run("reorder-result-target-after-in-process-recreate", func(t *testing.T) {
		e := start(t, "Open plain")
		tap(t, e, "Cover for result")
		tap(t, e, "Reorder page")
		old := e.TopAct
		if _, ex := e.VM.CallVirtual(old, "recreate", "()V"); ex != nil {
			t.Fatal(e.VM.FormatException(ex))
		}
		e.VM.DrainQueues(2000)
		if e.TopAct == old {
			t.Fatal("recreate kept the old Activity")
		}
		tap(t, e, "Bring cover")
		tap(t, e, "Finish with result")
		label(t, e, "Result 77/-1 cover")
	})

	t.Run("reorder-result-target-after-process-recreation", func(t *testing.T) {
		e := start(t, "Open plain")
		if !e.SetViewTextWithRowToken(input(t, e).ID, "retained draft", 0) {
			t.Fatal("draft update failed")
		}
		tap(t, e, "Cover for result")
		tap(t, e, "Reorder page")
		label(t, e, "Plain 1")
		label(t, e, "Current reordered")
		if len(e.activityStack) != 2 || input(t, e).Text != "retained draft" {
			t.Fatal("REORDER_TO_FRONT did not keep the covered Activity and original view")
		}
		restored := checkpoint(t, e)
		label(t, restored, "Plain 1")
		label(t, restored, "Current reordered")
		if input(t, restored).Text != "retained draft" {
			t.Fatal("restored draft is missing")
		}
		tap(t, restored, "Bring cover")
		label(t, restored, "Cover 2")
		label(t, restored, "RestoreCreate Start Restore New Resume")
		tap(t, restored, "Finish with result")
		label(t, restored, "Result 77/-1 cover")
		tap(t, restored, "Finish with result")
		label(t, restored, "Home result 41/-1 plain")
	})
}
