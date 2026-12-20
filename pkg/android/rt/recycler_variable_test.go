package rt

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestRecyclerViewVariableAPK(t *testing.T) {
	path := os.Getenv("WASMANY_VARIABLE_RECYCLER_APK")
	if path == "" {
		t.Skip("set WASMANY_VARIABLE_RECYCLER_APK to the APK built by mobile/tests/recycler/variable")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	v.LogFunc = func(line string) {
		if strings.Contains(line, " exc:") || strings.Contains(line, "VM step limit") {
			t.Error(line)
		} else {
			t.Log(line)
		}
	}
	e := NewEnv(v, NewVFS(t.TempDir()))
	e.SurfaceWidth, e.SurfaceHeight = 380, 1200
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	if e.RootView == nil || len(e.RootView.Children) != 4 {
		t.Fatal("missing RecyclerView and controls")
	}
	list := e.RootView.Children[3]
	settle := func() {
		for range 4 {
			v.DrainQueues(0)
			e.LayoutIfNeeded()
			then := time.Now().Add(time.Second)
			e.runAnimationTasks(then)
			e.tickProperties(then)
		}
		e.LayoutIfNeeded()
	}
	var find func(*UINodeSnap, string) *UINodeSnap
	find = func(n *UINodeSnap, text string) *UINodeSnap {
		if n == nil || n.Text == text {
			return n
		}
		for _, c := range n.Children {
			if found := find(c, text); found != nil {
				return found
			}
		}
		return nil
	}
	tap := func(label string) {
		t.Helper()
		n := find(e.ExportUI().Root, label)
		if n == nil || !e.TapViewWithRowToken(n.ID, n.RowToken) {
			t.Fatalf("could not click %q", label)
		}
		settle()
	}
	findRow := func(item int) *ViewNode {
		t.Helper()
		label := fmt.Sprintf("Variable %d", item)
		for _, row := range list.Children {
			if len(row.Children) > 0 && row.Children[0].Text == label {
				return row
			}
		}
		t.Fatalf("missing row %q", label)
		return nil
	}
	checkFrames := func(step string) []int32 {
		t.Helper()
		if len(list.Children) == 0 || len(list.Children) > 20 {
			t.Fatalf("%s attached %d rows, expected viewport-sized work (created %d, bound %d)",
				step, len(list.Children), e.TopAct.GetField("created").Int(), e.TopAct.GetField("bound").Int())
		}
		var heights []int32
		var bottom int32
		for i, row := range list.Children {
			_, y, _, h := row.guestFrame()
			if h <= 0 || i > 0 && y != bottom {
				t.Fatalf("%s row %d has frame (%d, %d) after bottom %d", step, i, y, h, bottom)
			}
			if len(row.Children) != 2 {
				t.Fatalf("%s row %d lost children", step, i)
			}
			_, _, _, titleH := row.Children[0].guestFrame()
			_, detailY, _, detailH := row.Children[1].guestFrame()
			if titleH <= 0 || detailH <= 0 || detailY+detailH+3 != h {
				t.Fatalf("%s row %d children do not fill the row: title %d, detail (%d, %d), row %d", step, i, titleH, detailY, detailH, h)
			}
			bottom = y + h
			heights = append(heights, h)
		}
		return heights
	}
	heights := checkFrames("initial")
	t.Logf("initial rows: heights %v, created %d, bound %d", heights,
		e.TopAct.GetField("created").Int(), e.TopAct.GetField("bound").Int())
	if len(heights) < 4 || heights[0] >= heights[1] || heights[1] >= heights[2] || heights[0] != heights[3] {
		t.Fatalf("wrap_content did not produce three recurring heights: %v", heights)
	}
	tap("Middle")
	row := findRow(500)
	_, y, _, height := row.guestFrame()
	if y != -20 {
		t.Fatalf("middle anchor at %d, want -20", y)
	}
	oldID, oldToken := row.ID, row.inputRowToken()
	// The Worker forwards the synchronous notification before the tap RPC
	// returns. The first frame must already reflect the changed height.
	var published int32
	e.OnUIUpdate = func() {
		_, _, _, published = findRow(500).guestFrame()
	}
	tap("Grow")
	e.OnUIUpdate = nil
	if published <= height+40 {
		t.Fatalf("published stale row height %d after growth from %d", published, height)
	}
	row = findRow(500)
	_, y, _, after := row.guestFrame()
	if y != -20 || after <= height+40 {
		t.Fatalf("growth at (%d, %d), before (-20, %d)", y, after, height)
	}
	if e.TapViewWithRowToken(oldID, oldToken) {
		t.Fatal("input from before the row rebind was accepted")
	}
	checkFrames("grow")

	const batches = 12
	for i := 1; i <= batches; i++ {
		tap("Batch")
		checkFrames(fmt.Sprintf("batch %d", i))
		if _, y, _, _ := findRow(500).guestFrame(); y != -20 {
			t.Fatalf("batch %d moved the anchor to %d", i, y)
		}
	}
	row = findRow(500)
	if !e.TapViewWithRowToken(row.ID, row.inputRowToken()) {
		t.Fatal("fresh click on the changed anchor was rejected")
	}
	want := fmt.Sprintf("Selected 500 at %d created ", 500+2*batches)
	if status := e.RootView.Children[0].Text; !strings.HasPrefix(status, want) {
		t.Fatalf("click reported %q, want prefix %q", status, want)
	}
	tap("End")
	_, tailY, _, tailH := findRow(999).guestFrame()
	if tailY+tailH != 880 {
		t.Fatalf("last row ends at %d, want viewport height 880", tailY+tailH)
	}
	tap("Top")
	initial := checkFrames("top after jump")
	if !slices.Equal(initial[:3], heights[:3]) {
		t.Fatalf("recycled rows changed height: initial %v, after jump %v", heights, initial)
	}

	stats := func() (created, bound, recycled int32) {
		return e.TopAct.GetField("created").Int(), e.TopAct.GetField("bound").Int(), e.TopAct.GetField("recycled").Int()
	}
	startCreated, startBound, startRecycled := stats()
	steps, start := v.Steps, time.Now()
	for range 300 {
		if !e.ScrollViewBy(list.ID, 0, 96) {
			t.Fatal("wheel scroll rejected")
		}
	}
	checkFrames("scroll")
	created, bound, recycled := stats()
	scrollSteps := v.Steps - steps
	t.Logf("300 scrolls: %v, %d VM steps, %d new holders, %d binds, %d recycles",
		time.Since(start), scrollSteps, created-startCreated, bound-startBound, recycled-startRecycled)
	if scrollSteps > 2_500_000 {
		t.Errorf("scrolling triggered excessive guest layout work: %d VM steps", scrollSteps)
	}
	if created-startCreated > 8 || bound-startBound < 120 || recycled-startRecycled < 120 {
		t.Fatalf("insufficient reuse or scroll, created %d, bound %d, recycled %d", created-startCreated, bound-startBound, recycled-startRecycled)
	}
}
