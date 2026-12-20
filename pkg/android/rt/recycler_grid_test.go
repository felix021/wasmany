package rt

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestRecyclerViewGridAPK(t *testing.T) {
	path := os.Getenv("WASMANY_GRID_RECYCLER_APK")
	if path == "" {
		t.Skip("set WASMANY_GRID_RECYCLER_APK to the APK from mobile/tests/recycler/grid")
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
	e.SurfaceWidth, e.SurfaceHeight = 400, 850
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	if e.RootView == nil || len(e.RootView.Children) != 3 {
		t.Fatal("missing grid and controls")
	}
	controls, grid := e.RootView.Children[1], e.RootView.Children[2]

	tile := func(position int) *ViewNode {
		t.Helper()
		label := fmt.Sprintf("Tile %d", position)
		for _, child := range grid.Children {
			title, _, _ := strings.Cut(child.Text, "\n")
			if title == label {
				return child
			}
		}
		labels := make([]string, 0, len(grid.Children))
		for _, child := range grid.Children {
			title, _, _ := strings.Cut(child.Text, "\n")
			labels = append(labels, title)
		}
		manager := getFieldNamed(grid.Obj, "mLayout").Ref
		t.Fatalf("missing visible %s, attached %v, needLayout=%v pending=%d scrollbar=%d", label, labels,
			e.NeedLayout, getFieldNamed(manager, "mPendingScrollPosition").Int(), e.TopAct.GetField("scrollbar").Int())
		return nil
	}

	tap := func(n *ViewNode) {
		t.Helper()
		if !e.TapViewWithRowToken(n.ID, n.inputRowToken()) {
			t.Fatalf("tap failed for %q", n.Text)
		}
		e.LayoutIfNeeded()
	}
	scroll := func(delta int32) {
		t.Helper()
		if !e.ScrollViewBy(grid.ID, 0, delta) {
			t.Fatal("grid scroll failed")
		}
	}
	stats := func() (int32, int32, int32, int32) {
		a := e.TopAct
		return a.GetField("created").Int(), a.GetField("bound").Int(), a.GetField("recycled").Int(), a.GetField("spanReads").Int()
	}
	frame := func(n *ViewNode) [4]int32 {
		x, y, w, h := n.guestFrame()
		return [4]int32{x, y, w, h}
	}
	if !grid.guestScroll || len(grid.Children) < 5 || len(grid.Children) > 36 {
		t.Fatalf("expected viewport-sized grid, got %d children", len(grid.Children))
	}
	first := frame(tile(0))
	if first[0] != 3 || first[1] != 5 || first[2] != 394 || first[3] <= 0 {
		t.Fatalf("full-width decorated tile has frame %v", first)
	}
	y2, h2 := int32(-1), int32(-1)
	for i, want := range [][2]int32{{3, 94}, {103, 194}, {303, 94}} {
		got := frame(tile(i + 1))
		if got[0] != want[0] || got[2] != want[1] || got[1] != first[1]+first[3]+10 {
			t.Fatalf("mixed-span tile %d has frame %v, want x/w %v, y %d", i+1, got, want, first[1]+first[3]+10)
		}
		if i == 0 {
			y2, h2 = got[1], got[3]
		}
		if got[1] != y2 || got[3] != h2 || got[3] <= first[3] {
			t.Fatalf("mixed row did not equalize its height: %v, previous %d, row %d", got, first[3], h2)
		}
	}
	if got := frame(tile(4)); got[1] != y2+h2+10 || got[3] == h2 {
		t.Fatalf("following row did not keep its own height: %v after %d", got, y2+h2)
	}
	stale := tile(2)
	id, token := stale.ID, stale.inputRowToken()

	tap(controls.Children[1])
	if got := frame(tile(2400)); got[0] != 3 || got[1] != -8 || got[2] != 394 {
		t.Fatalf("jump did not preserve decorated anchor: %v", got)
	}
	if e.TapViewWithRowToken(id, token) {
		t.Fatal("grid accepted a tap from an earlier tile binding")
	}
	tap(tile(2402))
	if got := e.RootView.Children[0].Text; got != "Selected 2402 id 2403" {
		t.Fatalf("clicked wrong tile or stale adapter position: %q", got)
	}
	tap(controls.Children[2])
	if got := frame(tile(3999)); got[0] != 303 || got[1]+got[3] != 655 {
		t.Fatalf("boundary did not align final decorated row: %v", got)
	}
	scroll(-79)
	scroll(250)
	if got := frame(tile(3999)); got[1]+got[3] != 655 {
		t.Fatalf("scroll at the end moved beyond the viewport: %v", got)
	}

	// Long sequential browsing with the real span-based scrollbar enabled.
	// The manager calls SparseIntArray.keyAt while finding cached spans.
	tap(controls.Children[0])
	initialCreated, initialBound, initialRecycled, initialReads := stats()
	started, steps := time.Now(), v.Steps
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 350 {
		scroll(96)
	}
	runtime.ReadMemStats(&after)
	created, bound, recycled, reads := stats()
	t.Logf("350 grid scrolls in %v, %d VM steps, %d KiB allocated, %d holders created, %d binds, %d recycles, %d span reads",
		time.Since(started), v.Steps-steps, (after.TotalAlloc-before.TotalAlloc)/1024, created-initialCreated,
		bound-initialBound, recycled-initialRecycled, reads-initialReads)
	if created-initialCreated > 20 || bound-initialBound < 180 || recycled-initialRecycled < 180 || v.Steps-steps > 2_100_000 {
		t.Fatal("grid failed to reuse its multi-type tiles")
	}
	if len(grid.Children) > 36 || !strings.HasPrefix(grid.Children[0].Text, "Tile ") || e.TopAct.GetField("scrollbar").Int() <= 0 {
		t.Fatal("expected a populated viewport and span-based scroll metrics after scrolling")
	}
}

func BenchmarkSparseIntArrayKeyAt(b *testing.B) {
	v := vm.New()
	_ = NewEnv(v, NewVFS(b.TempDir()))
	values := v.NewObject("Landroid/util/SparseIntArray;")
	for i := int32(0); i < 4096; i++ {
		if _, ex := v.CallVirtual(values, "put", "(II)V", vm.IntVal(i*2), vm.IntVal(i)); ex != nil {
			b.Fatal(v.FormatException(ex))
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		k := int32(i % 4096)
		got, ex := v.CallVirtual(values, "keyAt", "(I)I", vm.IntVal(k))
		if ex != nil || got.Int() != k*2 {
			b.Fatal("wrong key order")
		}
	}
}
