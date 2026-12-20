package rt

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestRecyclerViewUpdatesAPK(t *testing.T) {
	path := os.Getenv("WASMANY_RECYCLER_APK")
	if path == "" {
		t.Skip("set WASMANY_RECYCLER_APK to the APK built by mobile/tests/recycler")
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
	settle := func() {
		for range 5 {
			v.DrainQueues(0)
			e.LayoutIfNeeded()
			now := time.Now().Add(time.Second)
			e.runAnimationTasks(now)
			e.tickProperties(now)
		}
		e.LayoutIfNeeded()
	}
	var find func(*UINodeSnap, string) *UINodeSnap
	find = func(n *UINodeSnap, text string) *UINodeSnap {
		if n == nil || n.Text == text {
			return n
		}
		for _, c := range n.Children {
			if match := find(c, text); match != nil {
				return match
			}
		}
		return nil
	}
	require := func(t *testing.T, text string) *UINodeSnap {
		t.Helper()
		n := find(e.ExportUI().Root, text)
		if n == nil {
			t.Fatalf("missing label %q", text)
		}
		return n
	}
	tap := func(t *testing.T, text string) {
		t.Helper()
		n := require(t, text)
		if !e.TapViewWithRowToken(n.ID, n.RowToken) {
			t.Fatalf("click rejected: %q", text)
		}
		settle()
	}
	tap(t, "Changes")
	require(t, "Updates ready")
	tap(t, "Anchor")

	list := e.RootView.Children[2]
	rows := func(t *testing.T) []*UINodeSnap {
		t.Helper()
		ui := e.ExportUI()
		for _, n := range ui.Root.Children {
			if n.ID == list.ID {
				return n.Children
			}
		}
		t.Fatal("RecyclerView missing")
		return nil
	}
	labels := func(t *testing.T) []int {
		var result []int
		for _, n := range rows(t) {
			id, err := strconv.Atoi(strings.TrimPrefix(n.Text, "Item "))
			if err != nil {
				t.Fatalf("unexpected list row %q", n.Text)
			}
			result = append(result, id)
		}
		return result
	}
	anchorID := require(t, "Item 5000").ID
	checkAnchor := func(t *testing.T, stage string, want []int) {
		t.Helper()
		got := labels(t)
		if !slices.Equal(got[:min(len(want), len(got))], want) {
			t.Fatalf("%s first rows %v, want prefix %v", stage, got, want)
		}
		id := require(t, "Item 5000").ID
		if id != anchorID {
			t.Fatalf("%s replaced unmodified anchor view %d with %d", stage, anchorID, id)
		}
		row := findNodeByID(e.RootView, id)
		if top := row.Obj.GetField("_t").Int(); top != -25 {
			t.Fatalf("%s anchor offset = %d, want -25", stage, top)
		}
	}
	t.Run("updates", func(t *testing.T) {
		checkAnchor(t, "anchor", []int{5000, 5001, 5002, 5003, 5004, 5005})
		tap(t, "Insert")
		checkAnchor(t, "insert", []int{5000, 5001, 5002, 5003, 5004, 5005})
		removed := require(t, "Item 5002")
		tap(t, "Delete")
		if e.TapViewWithRowToken(removed.ID, removed.RowToken) {
			t.Error("deleted item accepted a prior click")
		}
		checkAnchor(t, "delete", []int{5000, 5001, 5004, 5005, 5006, 5007})
		tap(t, "Move")
		checkAnchor(t, "move", []int{5000, 5005, 5001, 5007, 5004, 5006})
		tap(t, "Item 5005")
		if got := e.RootView.Children[0].Text; !strings.HasPrefix(got, "Selected 5005 at 5004 created ") {
			t.Fatalf("click after moves selected %q", got)
		}
	})
	t.Run("recycling-and-stale-click", func(t *testing.T) {
		tap(t, "Start")
		if got := labels(t); !slices.Equal(got, []int{0, 1, 2, 3, 4, 5, 6, 10000, 10001, 10002}) {
			t.Fatalf("inserted items at start = %v", got)
		}
		old := make(map[uint64]*UINodeSnap)
		remember := func() {
			for _, n := range rows(t) {
				old[n.ID] = n
			}
		}
		remember()
		matched := false
		for range 16 {
			if !e.ScrollViewBy(list.ID, 0, 100) {
				t.Fatal("RecyclerView did not scroll")
			}
			settle()
			for _, n := range rows(t) {
				if prior := old[n.ID]; prior != nil && prior.Text != n.Text {
					matched = true
					if e.TapViewWithRowToken(prior.ID, prior.RowToken) {
						t.Errorf("stale tap for %q accepted after binding %q to the same view", prior.Text, n.Text)
					}
					if e.SetViewTextWithRowToken(prior.ID, "Stale edit", prior.RowToken) {
						t.Errorf("stale edit for %q reached %q", prior.Text, n.Text)
					}
					if prior.RowToken == 0 || n.RowToken == 0 || prior.RowToken == n.RowToken {
						t.Errorf("rebound view %d kept its old row token %d", n.ID, prior.RowToken)
					}
					if !e.TapViewWithRowToken(n.ID, n.RowToken) {
						t.Errorf("fresh tap for %q rejected", n.Text)
					}
					id, err := strconv.Atoi(strings.TrimPrefix(n.Text, "Item "))
					if err != nil {
						t.Fatal(err)
					}
					at := id
					switch {
					case id >= 10000:
						at = id - 10000 + 7
					case id >= 7:
						at = id + 3
					}
					want := "Selected " + strconv.Itoa(id) + " at " + strconv.Itoa(at) + " created "
					if got := e.RootView.Children[0].Text; !strings.HasPrefix(got, want) {
						t.Errorf("fresh tap reported %q, want prefix %q", got, want)
					}
					break
				}
			}
			if matched {
				break
			}
			remember()
		}
		if !matched {
			t.Fatal("no holder was rebound")
		}

		tap(t, "Anchor")
		tap(t, "Start")
		stats := func() (created, bound, recycled int32) {
			return e.TopAct.GetField("created").Int(), e.TopAct.GetField("bound").Int(), e.TopAct.GetField("recycled").Int()
		}
		created, bound, recycled := stats()
		steps := v.Steps
		start := time.Now()
		const scrolls = 500
		for range scrolls {
			if !e.ScrollViewBy(list.ID, 0, 100) {
				t.Fatal("RecyclerView did not scroll")
			}
			settle()
		}
		c, b, r := stats()
		t.Logf("%d row scrolls: %.1f ms, %d VM steps, %d creations, %d binds, %d recycles", scrolls, float64(time.Since(start).Microseconds())/1000, v.Steps-steps, c-created, b-bound, r-recycled)
		if c-created > 4 || b-bound < scrolls-4 || r-recycled < scrolls-4 {
			t.Fatalf("poor reuse after warmup: created %d, bound %d, recycled %d", c-created, b-bound, r-recycled)
		}
	})
}
