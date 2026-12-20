package rt

import (
	"os"
	"runtime"
	"testing"
	"weak"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func openTaskList(tb testing.TB) (*Env, func(string)) {
	tb.Helper()
	apkPath := os.Getenv("WASMANY_TASKS_APK")
	if apkPath == "" {
		tb.Skip("set WASMANY_TASKS_APK to the APK built by mobile/tests/tasks/android/build.sh")
	}
	apk, err := os.ReadFile(apkPath)
	if err != nil {
		tb.Fatal(err)
	}
	e := NewEnv(vm.New(), NewVFS(""))
	if err := e.MountAPK(apk); err != nil {
		tb.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		tb.Fatal(err)
	}
	var find func(*UINodeSnap, string) *UINodeSnap
	find = func(node *UINodeSnap, label string) *UINodeSnap {
		if node == nil || node.Text == label {
			return node
		}
		for _, child := range node.Children {
			if found := find(child, label); found != nil {
				return found
			}
		}
		return nil
	}
	tap := func(label string) {
		tb.Helper()
		node := find(e.ExportUI().Root, label)
		if node == nil || !e.TapViewWithRowToken(node.ID, node.RowToken) {
			tb.Fatalf("tap %q rejected", label)
		}
		e.LayoutIfNeeded()
	}
	tap("Jump")
	return e, tap
}

func TestAndroidLongTaskNavigationCollectsFinishedActivities(t *testing.T) {
	e, tap := openTaskList(t)
	const rounds = 1200
	listActivity := e.TopAct
	editors := make([]weak.Pointer[vm.Object], 0, rounds)
	views := make([]weak.Pointer[ViewNode], 0, rounds)
	for i := range rounds {
		tap("Task 501")
		if e.TopAct == listActivity || e.RootView == nil || len(e.activityStack) != 1 {
			t.Fatalf("round %d failed to open the editor", i)
		}
		editors = append(editors, weak.Make(e.TopAct))
		views = append(views, weak.Make(e.RootView))
		tap("Cancel")
		if e.TopAct != listActivity || e.RootView == nil || len(e.activityStack) != 0 {
			t.Fatalf("round %d failed to return to the list", i)
		}
	}
	// Measure reachable objects with the application still running.
	runtime.GC()
	runtime.GC()
	liveEditors, liveViews := 0, 0
	for i := range rounds {
		if editors[i].Value() != nil {
			liveEditors++
		}
		if views[i].Value() != nil {
			liveViews++
		}
	}
	if liveEditors != 0 || liveViews != 0 {
		t.Errorf("%d finished editors and %d detached roots remain reachable after %d rounds", liveEditors, liveViews, rounds)
	}
	runtime.KeepAlive(e)
}

func BenchmarkAndroidTaskNavigation(b *testing.B) {
	e, tap := openTaskList(b)
	e.VM.MaxSteps = 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tap("Task 501")
		tap("Cancel")
	}
}
