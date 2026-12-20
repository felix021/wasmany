package rt

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestRecyclerViewNestedAPK(t *testing.T) {
	path := os.Getenv("WASMANY_NESTED_RECYCLER_APK")
	if path == "" {
		t.Skip("set WASMANY_NESTED_RECYCLER_APK to the APK built by mobile/tests/recycler/nested")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	v.LogFunc = func(line string) {
		if strings.Contains(line, " exc:") || strings.Contains(line, "step limit") {
			t.Error(line)
		}
	}
	e := NewEnv(v, NewVFS(t.TempDir()))
	e.SurfaceWidth, e.SurfaceHeight = 400, 650
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	if e.RootView == nil || len(e.RootView.Children) != 3 {
		t.Fatal("missing native scroll container and heading")
	}
	page := e.RootView.Children[2]
	if len(page.Children) != 1 || len(page.Children[0].Children) < 3 {
		t.Fatal("missing nested RecyclerViews")
	}
	horizontal, vertical := page.Children[0].Children[1], page.Children[0].Children[2]
	for _, list := range []*ViewNode{horizontal, vertical} {
		if !list.guestScroll || len(list.Children) == 0 || len(list.Children) > 16 {
			t.Fatalf("expected attached children bounded by viewport, got %d", len(list.Children))
		}
	}

	scroll := func(n *ViewNode, dx, dy int32) {
		t.Helper()
		if !e.ScrollViewBy(n.ID, dx, dy) {
			t.Fatalf("scroll %d by (%d,%d) rejected", n.ID, dx, dy)
		}
	}
	pageY := func() int32 { return page.Obj.GetField("_scrollY").Int() }
	resetPage := func() {
		t.Helper()
		if _, ex := v.CallVirtual(page.Obj, "scrollTo", "(II)V", vm.IntVal(0), vm.IntVal(0)); ex != nil {
			t.Fatal(v.FormatException(ex))
		}
	}

	scroll(horizontal, 0, 45)
	if got := pageY(); got != 45 {
		t.Errorf("horizontal RecyclerView consumed vertical movement, page y=%d, want 45", got)
	}
	if got := horizontal.Children[0].Text; got != "Card 0" {
		t.Errorf("vertical movement changed the horizontal anchor to %q", got)
	}

	resetPage()
	scroll(horizontal, 146, 35)
	if got := horizontal.Children[0].Text; got != "Card 2" {
		t.Errorf("diagonal movement did not advance the carousel, first=%q", got)
	}
	if got := pageY(); got != 35 {
		t.Errorf("diagonal movement did not reach the page on its own axis: y=%d", got)
	}

	resetPage()
	button := e.RootView.Children[1]
	if !e.TapViewWithRowToken(button.ID, 0) {
		t.Fatal("could not jump to the last entry")
	}
	e.LayoutIfNeeded()
	tail := func() int32 {
		t.Helper()
		n := vertical.Children[len(vertical.Children)-1]
		if n.Text != "Entry 999" {
			t.Fatalf("expected the last entry, got %q", n.Text)
		}
		_, y, _, h := n.guestFrame()
		return y + h
	}
	if got := tail(); got != 220 {
		t.Fatalf("jump aligned the last entry at y=%d rather than the viewport's 220", got)
	}
	scroll(vertical, 0, -37)
	if got := tail(); got != 257 || pageY() != 0 {
		t.Fatalf("retreat moved last entry to %d, page y=%d", got, pageY())
	}
	scroll(vertical, 0, 92)
	if got := tail(); got != 220 || pageY() != 55 {
		t.Errorf("37 pixels should reach the list boundary and 55 reach the page: got tail=%d page=%d", got, pageY())
	}
	y := pageY()
	scroll(vertical, 0, 18)
	if got := pageY(); got != y+18 {
		t.Errorf("scroll at the list boundary did not move the page: from %d to %d", y, got)
	}

	resetPage()
	const scrolls = 300
	created := e.TopAct.GetField("created").Int()
	bound := e.TopAct.GetField("bound").Int()
	recycled := e.TopAct.GetField("recycled").Int()
	startSteps, start := v.Steps, time.Now()
	for range scrolls {
		scroll(horizontal, 73, 0)
	}
	steps := v.Steps - startSteps
	creations := e.TopAct.GetField("created").Int() - created
	binds := e.TopAct.GetField("bound").Int() - bound
	recycles := e.TopAct.GetField("recycled").Int() - recycled
	t.Logf("%d carousel scrolls in %v, %d VM steps, %d new holders, %d binds and %d recycles",
		scrolls, time.Since(start), steps, creations, binds, recycles)
	if pageY() != 0 || creations > 9 || binds < 290 || recycles < 290 || steps > 1_350_000 {
		t.Fatalf("excessive work, lost reuse, or leaked vertical movement (page y=%d)", pageY())
	}
	if len(horizontal.Children) > 12 || horizontal.Children[0].Text != "Card 302" {
		t.Fatalf("expected virtualized carousel at card 302, got %d children from %q", len(horizontal.Children), horizontal.Children[0].Text)
	}
}
