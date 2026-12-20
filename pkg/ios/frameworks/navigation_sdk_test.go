package frameworks

import (
	"os"
	"testing"
)

func TestSDKNavigationLifecycleAndResume(t *testing.T) {
	ipa := os.Getenv("WASMANY_IOS_NAVIGATION_IPA")
	if ipa == "" {
		t.Skip("set WASMANY_IOS_NAVIGATION_IPA to the IPA built by mobile/tests/navigation/ios/build.sh")
	}
	app, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	screen := func(title, label string, modal, back bool) UISnapshot {
		t.Helper()
		s := e.ExportUI()
		if s.Title != title || (s.ModalPtr != 0) != modal || s.CanGoBack != back || s.Overlay != nil {
			t.Fatalf("wanted title=%q modal=%v back=%v, got title=%q modal=%#x back=%v overlay=%+v",
				title, modal, back, s.Title, s.ModalPtr, s.CanGoBack, s.Overlay)
		}
		if node, _ := findTaskNode(s.Root, "UILabel", label); node == nil {
			t.Fatalf("missing %q on %s", label, title)
		}
		return s
	}
	body := func(label string) {
		t.Helper()
		button, _ := findTaskNode(e.ExportUI().Root, "UIButton", label)
		if button == nil || !e.TapView(button.Ptr) {
			t.Fatalf("cannot tap %q", label)
		}
	}
	bar := func(label string) uint64 {
		t.Helper()
		s := e.ExportUI()
		if s.NavigationButtons != nil {
			for _, buttons := range [][]navigationButtonSnapshot{s.NavigationButtons.Left, s.NavigationButtons.Right} {
				for _, button := range buttons {
					if button.Title == label && button.Enabled && e.TapView(button.Ptr) {
						return button.Ptr
					}
				}
			}
		}
		t.Fatalf("cannot tap navigation button %q", label)
		return 0
	}

	screen("Home", "Count 0", false, false)
	add := bar("Add")
	screen("Home", "Count 1", false, false)
	body("Open detail")
	detail := screen("Detail", "Detail ready", false, true)
	if trace, _ := findTaskNode(detail.Root, "UILabel", "HomeW+ HomeD+ HomeW- DetailW+ HomeD- DetailD+"); trace == nil {
		t.Fatal("wrong push lifecycle order")
	}
	if e.TapView(add) {
		t.Fatal("stale Home navigation button still accepted input")
	}
	field, _ := findTaskNode(detail.Root, "UITextField", "Initial draft")
	if field == nil || !e.EditText(field.Ptr, "focus", "") || !e.EditText(field.Ptr, "change", "Keep this draft") {
		t.Fatal("cannot edit Detail draft")
	}

	bar("Present")
	sheet := screen("Sheet", "Sheet shown", true, false)
	if e.firstResponder != 0 || e.EditText(field.Ptr, "change", "late input") {
		t.Fatal("presenting a modal retained focus or accepted hidden input")
	}
	if trace, _ := findTaskNode(sheet.Root, "UILabel", "HomeW+ HomeD+ HomeW- DetailW+ HomeD- DetailD+ DetailW- SheetW+ DetailD- SheetD+"); trace == nil {
		t.Fatal("wrong full-screen presentation lifecycle order")
	}
	body("Nest")
	nested := screen("Nested", "Nested ready", true, true)
	if nested.ModalPtr != sheet.ModalPtr {
		t.Fatal("pushing inside the navigation modal replaced its root")
	}
	body("Confirm")
	conf := screen("Confirmation", "Confirmation ready", true, false)
	if conf.ModalPtr == sheet.ModalPtr {
		t.Fatal("nested modal was not made frontmost")
	}
	traceText := func(s UISnapshot) string {
		t.Helper()
		for _, node := range s.Root.Children {
			if node.Ptr == s.ModalPtr && len(node.Children) >= 2 {
				return node.Children[1].Text
			}
		}
		t.Fatal("modal trace label missing")
		return ""
	}
	confTrace := traceText(conf)
	e.SetBackgrounded(true)
	e.SetBackgrounded(true)
	e.SetBackgrounded(false)
	e.SetBackgrounded(false)
	resumed := screen("Confirmation", "Resumed", true, false)
	if resumed.ModalPtr != conf.ModalPtr || traceText(resumed) != confTrace {
		t.Fatal("backgrounding changed the presented view or replayed its lifecycle")
	}
	body("Done")
	nested = screen("Nested", "Dismissed", true, true)
	if nested.ModalPtr != sheet.ModalPtr {
		t.Fatal("dismissing the top modal detached its presenter")
	}
	e.NavigateBack()
	sheet = screen("Sheet", "Sheet shown", true, false)
	bar("Close")
	detail = screen("Detail", "Dismissed", false, true)
	restored, _ := findTaskNode(detail.Root, "UITextField", "Keep this draft")
	if restored == nil || restored.Ptr != field.Ptr {
		t.Fatal("dismissing the modal recreated or reset the Detail editor")
	}
	bar("Home")
	screen("Home", "Count 1", false, false)
}

func BenchmarkSDKNavigationRoundTrip(b *testing.B) {
	p := os.Getenv("WASMANY_IOS_NAVIGATION_IPA")
	if p == "" {
		b.Skip("set WASMANY_IOS_NAVIGATION_IPA")
	}
	app, err := os.ReadFile(p)
	if err != nil {
		b.Fatal(err)
	}
	e := bootSDKIPA(b, app, nil)
	button, _ := findTaskNode(e.ExportUI().Root, "UIButton", "Open detail")
	if button == nil {
		b.Fatal("Home view missing")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !e.TapView(button.Ptr) {
			b.Fatal("push failed")
		}
		e.NavigateBack()
	}
}
