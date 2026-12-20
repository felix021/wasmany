package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func navigationHAP(t testing.TB) []byte {
	t.Helper()
	hap := os.Getenv("WASMANY_ARK_NAVIGATION_HAP")
	if hap == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the navigation test HAP")
		}
		hap = filepath.Join(t.TempDir(), "ark-navigation.hap")
		if output, err := exec.Command(python, "../../mobile/tests/navigation/harmony/build_hap.py", hap).CombinedOutput(); err != nil {
			t.Fatalf("build the navigation HAP: %v %s", err, output)
		}
	}
	data, err := os.ReadFile(hap)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledArkNavigation(t *testing.T) {
	rt, err := NewRuntime(navigationHAP(t), "ark-navigation.hap")
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	rt.OnHiLog = func(_, _, msg string) { logs = append(logs, msg) }
	ui := rt.ExportUI()
	view := func(page string, depth int, expected ...string) {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.CurrentPage != "pages/"+page || ui.CanGoBack != (depth > 1) {
			t.Fatalf("page=%s depth=%d expected=%s,%d mode=%s diagnostic=%s", ui.CurrentPage, len(rt.routeStack), page, depth, ui.RenderMode, ui.Diagnostic)
		}
		if len(rt.routeStack) != depth {
			t.Fatalf("stack has %d pages, expected %d", len(rt.routeStack), depth)
		}
		for _, text := range expected {
			if findTaskNode(&ui.Root, "Text", text) == nil {
				t.Fatalf("missing %q in %+v", text, ui.Root)
			}
		}
	}
	button := func(label string) string {
		t.Helper()
		node := findTaskNode(&ui.Root, "Button", label)
		if node == nil || node.Action == "" {
			t.Fatalf("missing clickable %s in %+v", label, ui)
		}
		return node.Action
	}
	click := func(label string) {
		t.Helper()
		ui = rt.DispatchAction(button(label), "")
	}
	draft := func(value string) string {
		t.Helper()
		node := findTaskNode(&ui.Root, "TextInput", "")
		if node == nil || node.Value != value {
			t.Fatalf("draft want %q got %+v", value, node)
		}
		return node.Action
	}
	events := func(expected ...string) {
		t.Helper()
		if !reflect.DeepEqual(logs, expected) {
			t.Fatalf("lifecycle events\ngot  %q\nwant %q", logs, expected)
		}
		logs = nil
	}
	released := func(page *arkPage) {
		t.Helper()
		if page.props != nil || page.closures != nil || page.state != nil || page.params.kind != pvUndef || page.dataSources != nil {
			t.Fatalf("retained discarded page %d", page.id)
		}
		for _, remaining := range rt.routeStack[:cap(rt.routeStack)] {
			if remaining == page {
				t.Fatalf("stack backing array retained page %d", page.id)
			}
		}
	}

	view("Index", 1, "Home shown: 1", "Depth: 1", "Route: Index", "Argument: none")
	events("Ability.foreground", "Home.appear", "Home.show")
	home := rt.activePage
	ui = rt.DispatchAction(draft("Home draft"), "Kept at home")
	click("Open details")
	view("DetailPage", 2, "Detail shown: 1", "Depth: 2", "Matching details: 1", "Argument: first")
	events("Home.hide: Kept at home", "Detail.appear", "Detail.show")
	first := rt.activePage
	ui = rt.DispatchAction(draft("New draft"), "Kept in first")
	oldAction := button("Open review")
	click("Open another detail")
	view("DetailPage", 3, "Detail shown: 1", "Depth: 3", "Matching details: 2", "Argument: second")
	draft("New draft")
	events("Detail.hide: Kept in first", "Detail.appear", "Detail.show")
	second := rt.activePage
	secondReview := button("Open review")
	ui = rt.DispatchAction(oldAction, "")
	view("DetailPage", 3, "Argument: second")
	click("Close detail")
	view("DetailPage", 2, "Detail shown: 2", "Matching details: 1", "Argument: first")
	draft("Kept in first")
	events("Detail.hide: New draft", "Detail.disappear", "Detail.delete", "Detail.show")
	released(second)

	click("Open review")
	view("ReviewPage", 3, "Review shown: 1", "Argument: to review", "First route: Index")
	events("Detail.hide: Kept in first", "Review.appear", "Review.show")
	review := rt.activePage
	click("Back to detail")
	view("DetailPage", 2, "Detail shown: 3", "Argument: reviewed")
	events("Review.hide: ", "Review.disappear", "Review.delete", "Detail.show")
	released(review)
	ui = rt.DispatchAction(draft("Kept in first"), "blocked")

	rt.SetBackgrounded(true)
	rt.SetBackgrounded(true)
	events("Detail.hide: blocked", "Ability.background")
	ui = rt.ExportUI()
	rt.ApplyAction(button("Back home"), "")
	rt.ApplyAction(draft("blocked"), "ignored hidden edit")
	rt.ApplyAction("router:back", "")
	rt.SetBackgrounded(false)
	rt.SetBackgrounded(false)
	ui = rt.ExportUI()
	view("DetailPage", 2, "Detail shown: 4", "Argument: reviewed")
	draft("blocked")
	events("Ability.foreground", "Detail.show")
	ui = rt.DispatchAction("router:back", "")
	view("DetailPage", 2, "Detail shown: 4")
	events("Detail.back")
	ui = rt.DispatchAction(draft("blocked"), "Kept in first")

	click("Open review")
	review = rt.activePage
	events("Detail.hide: Kept in first", "Review.appear", "Review.show")
	click("Replace with detail")
	view("DetailPage", 3, "Detail shown: 1", "Matching details: 2", "Argument: replaced")
	draft("New draft")
	events("Detail.appear", "Detail.show", "Review.hide: ", "Review.disappear", "Review.delete")
	released(review)
	replaced := rt.activePage
	ui = rt.DispatchAction(secondReview, "")
	view("DetailPage", 3, "Argument: replaced")
	click("Back home")
	view("Index", 1, "Home shown: 2", "Depth: 1", "Argument: saved")
	draft("Kept at home")
	events("Detail.hide: New draft", "Detail.disappear", "Detail.delete", "Detail.disappear", "Detail.delete", "Home.show")
	released(replaced)
	released(first)
	if rt.activePage != home {
		t.Fatal("return did not restore the original home page")
	}

	click("Open details")
	first = rt.activePage
	click("Open review")
	events("Home.hide: Kept at home", "Detail.appear", "Detail.show", "Detail.hide: New draft", "Review.appear", "Review.show")
	review = rt.activePage
	click("Clear history")
	view("ReviewPage", 1, "Review shown: 1", "Depth: 1", "First route: ReviewPage", "Depth after clear: 1", "Matching details: 0")
	events("Detail.disappear", "Detail.delete", "Home.disappear", "Home.delete")
	if rt.activePage != review || len(rt.abcSubscribers) != 1 {
		t.Fatalf("clear changed the active page or leaked subscribers: %d", len(rt.abcSubscribers))
	}
	released(home)
	released(first)
}

func BenchmarkArkNavigationRoundTrip(b *testing.B) {
	rt, err := NewRuntime(navigationHAP(b), "ark-navigation.hap")
	if err != nil {
		b.Fatal(err)
	}
	ui := rt.ExportUI()
	button := findTaskNode(&ui.Root, "Button", "Open details")
	if button == nil || ui.Diagnostic != "" {
		b.Fatalf("navigation entry: %s", ui.Diagnostic)
	}
	var dst []byte
	b.ReportAllocs()
	for b.Loop() {
		rt.ApplyAction(button.Action, "")
		dst, err = rt.AppendUIJSON(dst[:0])
		if err != nil || len(rt.routeStack) != 2 {
			b.Fatalf("push stack length %d: %v", len(rt.routeStack), err)
		}
		rt.ApplyAction("router:back", "")
		dst, err = rt.AppendUIJSON(dst[:0])
		if err != nil || len(rt.routeStack) != 1 {
			b.Fatalf("back stack length %d: %v", len(rt.routeStack), err)
		}
	}
}

func TestArkNavigationClearFromHideHook(t *testing.T) {
	rt, err := NewRuntime(navigationHAP(t), "ark-navigation.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	click := func(label string) {
		t.Helper()
		node := findTaskNode(&ui.Root, "Button", label)
		if node == nil {
			t.Fatalf("missing %q: %s", label, ui.Diagnostic)
		}
		ui = rt.DispatchAction(node.Action, "")
	}
	click("Open details")
	home, detail := rt.routeStack[0], rt.activePage
	input := findTaskNode(&ui.Root, "TextInput", "")
	if input == nil {
		t.Fatal("missing draft input")
	}
	ui = rt.DispatchAction(input.Action, "clear on hide")
	click("Open review")
	if ui.CurrentPage != "pages/ReviewPage" || ui.CanGoBack || ui.Diagnostic != "" ||
		len(rt.routeStack) != 1 || len(rt.abcSubscribers) != 1 || home.props != nil || detail.props != nil {
		t.Fatalf("clear in hide disturbed transition: page=%s canBack=%t diagnostic=%s stack=%d subscribers=%d",
			ui.CurrentPage, ui.CanGoBack, ui.Diagnostic, len(rt.routeStack), len(rt.abcSubscribers))
	}
}
