package frameworks

import (
	"os"
	"slices"
	"testing"
)

func sdkTabs(t testing.TB) *Env {
	t.Helper()
	path := os.Getenv("WASMANY_IOS_TABS_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_TABS_IPA to the IPA built by mobile/tests/tabs/ios/build.sh")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bootSDKIPA(t, data, nil)
}

func TestSDKTabStacksKeepDrafts(t *testing.T) {
	e := sdkTabs(t)
	screen := func(title, status string, selected int, back, modal bool) UISnapshot {
		t.Helper()
		s := e.ExportUI()
		if s.Root == nil || s.Title != title || s.CanGoBack != back || (s.ModalPtr != 0) != modal || (s.TabBar == nil) != (selected < 0) {
			t.Fatalf("wanted title=%s tab=%d back=%v modal=%v, got title=%s tab=%+v back=%v modal=%v", title, selected, back, modal, s.Title, s.TabBar, s.CanGoBack, s.ModalPtr != 0)
		}
		if s.TabBar != nil && s.TabBar.SelectedIndex != selected {
			t.Fatalf("selected tab=%d, want %d", s.TabBar.SelectedIndex, selected)
		}
		if status != "" {
			if label, _ := findTaskNode(s.Root, "UILabel", status); label == nil {
				t.Fatalf("missing status %q", status)
			}
		}
		return s
	}
	tap := func(label string) {
		t.Helper()
		node, _ := findTaskNode(e.ExportUI().Root, "UIButton", label)
		if node == nil || !e.TapView(node.Ptr) {
			t.Fatalf("cannot tap %q", label)
		}
	}
	field := func(text string) uint64 {
		t.Helper()
		node, _ := findTaskNode(e.ExportUI().Root, "UITextField", text)
		if node == nil {
			t.Fatalf("missing editor containing %q", text)
		}
		return node.Ptr
	}
	selectTab := func(item tabItemSnapshot) {
		t.Helper()
		if !e.TapView(item.Ptr) {
			t.Fatalf("cannot tap tab %q", item.Title)
		}
	}

	s := screen("Tasks", "Tasks root", 0, false, false)
	items := s.TabBar.Items
	if len(items) != 4 || items[0].Title != "Tasks" || items[1].Title != "Notes" || items[1].Badge != "2" ||
		items[2].Title != "Locked" || !items[2].Enabled || items[3].Title != "Disabled" || items[3].Enabled {
		t.Fatalf("invalid tab items %+v", items)
	}
	tabs := e.RootVC
	taskNav, noteNav := e.getVC(tabs).Children[0], e.getVC(tabs).Children[1]
	checkHeight := func(controller uint64, height float64) {
		t.Helper()
		view := e.getView(e.getVCView(controller))
		if view == nil || view.Frame != [4]float64{0, 0, 390, height} {
			t.Fatalf("controller frame %+v, want 390x%g", view, height)
		}
	}
	checkHeight(taskNav, 844-tabBarHeight)
	checkHeight(e.getVC(taskNav).topChild(), 844-tabBarHeight)
	if e.TapView(items[3].Ptr) {
		t.Fatal("disabled tab accepted input")
	}
	selectTab(items[2])
	screen("Tasks", "Vetoed Locked", 0, false, false)

	tap("Open task")
	screen("Task detail", "Editor ready", 0, true, false)
	taskEditor := e.getVC(taskNav).topChild()
	taskDraft := field("Initial task")
	if !e.EditText(taskDraft, "focus", "") || !e.EditText(taskDraft, "change", "Task kept") {
		t.Fatal("cannot edit task")
	}
	selectTab(items[1])
	screen("Notes", "Selected Notes", 1, false, false)
	if e.firstResponder != 0 || e.EditText(taskDraft, "change", "late") || e.getVC(taskEditor).Appeared {
		t.Fatal("inactive tab retained focus, accepted a late edit, or missed its disappearance")
	}
	e.NavigateBack()
	screen("Notes", "Selected Notes", 1, false, false)

	tap("Open note")
	screen("Note detail", "Editor ready", 1, true, false)
	noteDraft := field("Initial note")
	if !e.EditText(noteDraft, "focus", "") || !e.EditText(noteDraft, "change", "Note kept") {
		t.Fatal("cannot edit note")
	}
	tap("Present")
	screen("Modal", "Modal ready", -1, false, true)
	if e.TapView(items[0].Ptr) {
		t.Fatal("covered tab accepted input")
	}
	e.SetBackgrounded(true)
	e.SetBackgrounded(false)
	screen("Modal", "Resumed", -1, false, true)
	tap("Close modal")
	screen("Note detail", "Editor ready", 1, true, false)
	if field("Note kept") != noteDraft {
		t.Fatal("dismissal replaced the editor")
	}
	selectTab(items[0])
	screen("Task detail", "Selected Tasks", 0, true, false)
	if field("Task kept") != taskDraft || !e.getVC(taskEditor).Appeared {
		t.Fatal("switching back replaced the editor or missed its appearance")
	}
	tap("Hide tabs")
	screen("Full height", "Full height", -1, true, false)
	checkHeight(taskNav, 844)
	e.NavigateBack()
	screen("Task detail", "Selected Tasks", 0, true, false)
	checkHeight(taskNav, 844-tabBarHeight)
	selectTab(items[1])
	screen("Note detail", "Selected Notes", 1, true, false)
	if field("Note kept") != noteDraft {
		t.Fatal("tab switch replaced the note editor")
	}
	e.NavigateBack()
	screen("Notes", "Selected Notes", 1, false, false)

	e.navigationMemory.removed = 0
	var popped []uint64
	for range 32 {
		tap("Open note")
		popped = append(popped, e.getVC(noteNav).topChild())
		e.NavigateBack()
	}
	reclaimed := slices.ContainsFunc(popped, func(ptr uint64) bool { return e.RT.GetHostObj(ptr) == nil })
	if !reclaimed || e.navigationMemory.removed != 0 || e.navigationMemory.opaque {
		t.Fatal("navigation did not reclaim any popped pages")
	}
	selectTab(items[0])
	s = screen("Task detail", "Selected Tasks", 0, true, false)
	if !slices.Equal(items, s.TabBar.Items) || field("Task kept") != taskDraft || e.getVC(taskNav).topChild() != taskEditor {
		t.Fatal("object collection lost inactive editors, tabs, or navigation state")
	}

	rt := e.RT
	tabBar := rt.CallObjC(tabs, "tabBar")
	if got := e.ReadNSArray(rt.CallObjC(tabBar, "items")); len(got) != 4 || got[1] != items[1].Ptr {
		t.Fatalf("native tab bar returned %v", got)
	}
	if got := rt.CallObjC(tabBar, "selectedItem"); got != items[0].Ptr {
		t.Fatalf("native selected item = %#x, want %#x", got, items[0].Ptr)
	}
	rt.CallObjC(tabs, "setSelectedViewController:", noteNav)
	screen("Notes", "Selected Notes", 1, false, false)
	rt.CallObjC(tabs, "setSelectedIndex:", 2)
	screen("Locked", "Locked", 2, false, false)
	rt.CallObjC(tabs, "setViewControllers:", e.MakeNSArray([]uint64{noteNav, taskNav}))
	s = screen("Task detail", "Selected Tasks", 1, true, false)
	if s.TabBar.Items[0].Ptr != items[1].Ptr || s.TabBar.Items[1].Ptr != items[0].Ptr {
		t.Fatal("replacing the tab array did not keep the remaining tab identities")
	}
	rt.CallObjC(tabBar, "setHidden:", 1)
	screen("Task detail", "Selected Tasks", -1, true, false)
	checkHeight(taskNav, 844)
	rt.CallObjC(tabBar, "setHidden:", 0)
	screen("Task detail", "Selected Tasks", 1, true, false)
	checkHeight(taskNav, 844-tabBarHeight)
	e.SetLogicalViewport(430, 900, 3, true)
	if got := e.getView(e.getVCView(taskEditor)).Frame; got != [4]float64{0, 0, 430, 851} {
		t.Fatalf("editor frame after viewport change %v", got)
	}
	e.NavigateBack()
	screen("Tasks", "Vetoed Locked", 1, false, false)
}

func BenchmarkSDKTabSwitch(b *testing.B) {
	e := sdkTabs(b)
	items := e.ExportUI().TabBar.Items
	e.TapView(items[1].Ptr)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.TapView(items[i%2].Ptr)
	}
}
