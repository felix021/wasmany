//go:build !js

package frameworks

import "testing"

func startSDKTaskNavigation(t *testing.T) *Env {
	t.Helper()
	e := bootSDKIPA(t, sdkTasksIPA(t), nil)
	jump, _ := findTaskNode(e.ExportUI().Root, "UIButton", "Jump")
	if jump == nil || !e.TapView(jump.Ptr) {
		t.Fatal("could not jump to the SDK task rows")
	}
	return e
}

func openSDKTaskEditor(t *testing.T, e *Env) uint64 {
	t.Helper()
	_, row := findTaskNode(e.ExportUI().Root, "UILabel", "Task 501")
	if row == nil || !e.TapTableRow(row.Ptr, row.TableRow) || !e.canNavigateBack() {
		t.Fatal("could not open the SDK task editor")
	}
	return e.getVC(e.RootVC).topChild()
}

func backToSDKTaskList(t *testing.T, e *Env) {
	t.Helper()
	e.NavigateBack()
	if e.canNavigateBack() || e.firstResponder != 0 || len(e.getVC(e.RootVC).Children) != 1 {
		t.Fatal("navigation did not restore the original list or clear text input focus")
	}
}

func TestSDKTaskNavigationRetention(t *testing.T) {
	e := startSDKTaskNavigation(t)
	visit := func() {
		openSDKTaskEditor(t, e)
		backToSDKTaskList(t, e)
	}
	for range 32 {
		visit()
	}

	type retained struct {
		objects, pages, views int
	}
	count := func() retained {
		result := retained{objects: len(e.RT.HostObjs)}
		var subtreeCount func(uint64) int
		subtreeCount = func(ptr uint64) int {
			obj := e.RT.GetHostObj(ptr)
			if obj == nil {
				return 0
			}
			view, ok := obj.Data.(*UIViewNode)
			if !ok {
				return 0
			}
			n := 1
			for _, child := range view.Subviews {
				n += subtreeCount(child)
			}
			return n
		}
		for _, obj := range e.RT.HostObjs {
			vc, ok := obj.Data.(*UIVCData)
			if ok && obj.Class != nil && obj.Class.Name == "Editor" && vc.NavVC == 0 {
				result.pages++
				result.views += subtreeCount(vc.View)
			}
		}
		return result
	}

	initial := count()
	for range 1024 {
		visit()
	}
	final := count()
	t.Logf("before %+v, after 1024 visits %+v", initial, final)
	if final.objects > initial.objects+256 || final.pages > initial.pages+4 || final.views > initial.views+20 {
		t.Fatalf("1024 visits grew Objective-C objects by %d, detached editors by %d and detached views by %d",
			final.objects-initial.objects, final.pages-initial.pages, final.views-initial.views)
	}
}

func TestSDKTaskRetainedEditorCanReappear(t *testing.T) {
	e := startSDKTaskNavigation(t)
	rt := e.RT
	editor := openSDKTaskEditor(t, e)
	field, _ := findTaskNode(e.ExportUI().Root, "UITextField", "Task 501")
	if field == nil || !e.EditText(field.Ptr, "change", "Retained draft") {
		t.Fatal("could not edit the retained task")
	}

	// The Tasks controller owns this array through a retained association.
	// The array is the only app-owned reference keeping the popped Editor alive.
	owner := e.getVC(e.RootVC).Children[0]
	key := rt.Mem.AllocCString("tasks.retainedEditor")
	array := e.MakeNSArray([]uint64{editor})
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3] = owner, key, array, 1
	rt.SymbolHandlers["_objc_setAssociatedObject"](rt)
	rt.CPU.X[2] = 0 // discard the argument register as a second root
	backToSDKTaskList(t, e)

	for range 40 {
		openSDKTaskEditor(t, e)
		backToSDKTaskList(t, e)
	}

	rt.CPU.X[0], rt.CPU.X[1] = owner, key
	rt.SymbolHandlers["_objc_getAssociatedObject"](rt)
	retained := rt.CallObjC(rt.CPU.X[0], "objectAtIndex:", 0)
	if retained != editor {
		t.Fatalf("retained editor changed from %#x to %#x while offscreen", editor, retained)
	}
	rt.CallObjC(e.RootVC, "pushViewController:animated:", retained, 0)
	restored, _ := findTaskNode(e.ExportUI().Root, "UITextField", "Retained draft")
	if !e.canNavigateBack() || restored == nil || restored.Ptr != field.Ptr {
		t.Fatal("retained editor did not reopen with the original field and draft")
	}
	if !e.EditText(restored.Ptr, "change", "Retained draft updated") {
		t.Fatal("reopened editor did not receive input")
	}
	if edited, _ := findTaskNode(e.ExportUI().Root, "UITextField", "Retained draft updated"); edited == nil {
		t.Fatal("reopened editor did not retain the new text")
	}
}
