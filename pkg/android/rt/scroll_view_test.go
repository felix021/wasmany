package rt

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func buildHostScrollColumn(e *Env, count int) (*ViewNode, *ViewNode) {
	v := e.VM
	scroll := e.getViewNode(v.NewObject(scrollViewClass))
	e.RootView = scroll
	scroll.Obj.SetField("_padT", vm.IntVal(10))
	scroll.Obj.SetField("_padB", vm.IntVal(7))
	column := e.getViewNode(v.NewObject("Landroid/widget/LinearLayout;"))
	column.Orientation = "vertical"
	lp := v.NewObject("Landroid/widget/FrameLayout$LayoutParams;")
	lp.SetField("width", vm.IntVal(-1))
	lp.SetField("height", vm.IntVal(-2))
	addChildNode(e, scroll.Obj, column.Obj, -1, lp)
	for i := range count {
		child := e.getViewNode(v.NewObject("Landroid/widget/TextView;"))
		child.Text = strconv.Itoa(i)
		lp := v.NewObject("Landroid/widget/LinearLayout$LayoutParams;")
		lp.SetField("width", vm.IntVal(-1))
		lp.SetField("height", vm.IntVal(30))
		addChildNode(e, column.Obj, child.Obj, -1, lp)
	}
	e.LayoutIfNeeded()
	return scroll, column
}

func TestAndroidScrollViewPaddedViewportAndHit(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.SurfaceWidth, e.SurfaceHeight = 240, 160
	scroll, column := buildHostScrollColumn(e, 100)
	if len(column.Children) != 100 {
		t.Fatal("Android view hierarchy lost offscreen children")
	}
	const listener = "Ltest/ScrollChangeListener;"
	v.RegisterHostClass(listener, "Ljava/lang/Object;")
	var offsets [][4]int32
	v.RegisterNative(listener, "onScrollChange", "(Landroid/view/View;IIII)V", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		offsets = append(offsets, [4]int32{args[1].Int(), args[2].Int(), args[3].Int(), args[4].Int()})
		return vm.NullVal(), nil
	})
	_, _ = v.CallVirtual(scroll.Obj, "setOnScrollChangeListener", "(Landroid/view/View$OnScrollChangeListener;)V", vm.RefVal(v.NewObject(listener)))

	const clickListener = "Ltest/ScrollClickListener;"
	v.RegisterHostClass(clickListener, "Ljava/lang/Object;")
	clicked := 0
	v.RegisterNative(clickListener, "onClick", "(Landroid/view/View;)V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		clicked++
		return vm.NullVal(), nil
	})
	first := column.Children[0]
	first.OnClick = v.NewObject(clickListener)

	if !e.ScrollViewBy(scroll.ID, 0, 15) {
		t.Fatal("ScrollView rejected vertical scroll")
	}
	snap := e.ExportUI().Root
	if !snap.Scrollable || snap.Viewport == nil || *snap.Viewport != [2]int32{240, 160} {
		t.Fatalf("missing scroll viewport: %+v", snap)
	}
	content := snap.Children[0]
	if content.Frame[1] != -5 || len(content.Children) != 6 {
		t.Fatalf("wrong content offset or visible child count: %v / %d", content.Frame, len(content.Children))
	}
	if clip := content.Children[0].Clip; clip == nil || *clip != [4]int32{0, 15, 0, 0} {
		t.Fatalf("padded crop of first child: %v", clip)
	}
	if !e.TapViewWithRowToken(first.ID, 0) || clicked != 1 {
		t.Fatal("partly visible child was not tappable")
	}
	e.ScrollViewBy(scroll.ID, 0, 100)
	if e.TapViewWithRowToken(first.ID, 0) || clicked != 1 {
		t.Fatal("a child outside the viewport received a stale tap")
	}
	if len(offsets) != 2 || offsets[0] != [4]int32{0, 15, 0, 0} || offsets[1] != [4]int32{0, 115, 0, 15} {
		t.Fatalf("incorrect scroll change notifications: %v", offsets)
	}
	_, _ = v.CallVirtual(scroll.Obj, "scrollTo", "(II)V", vm.IntVal(200), vm.IntVal(1<<31-1))
	if scroll.canScrollVertical(1) || scroll.Obj.GetField("_scrollX").Int() != 0 {
		t.Fatal("ScrollView did not clamp programmatic scrolling to its vertical range")
	}
	if got := e.ExportUI().Root.Children[0].Children; got[len(got)-1].Text != "99" {
		t.Fatal("the final child was not visible at the bottom")
	}
}

func TestNestedScrollAndroidAPK(t *testing.T) {
	path := os.Getenv("WASMANY_NESTED_APK")
	if path == "" {
		t.Skip("set WASMANY_NESTED_APK to the APK built by mobile/tests/nested/build.sh")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	e.SurfaceWidth = 380
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	var find func(*UINodeSnap, func(*UINodeSnap) bool) *UINodeSnap
	find = func(n *UINodeSnap, match func(*UINodeSnap) bool) *UINodeSnap {
		if n == nil || match(n) {
			return n
		}
		for _, child := range n.Children {
			if found := find(child, match); found != nil {
				return found
			}
		}
		return nil
	}
	text := func(name string) *UINodeSnap {
		return find(e.ExportUI().Root, func(n *UINodeSnap) bool { return n.Text == name })
	}
	tap := func(n *UINodeSnap) {
		t.Helper()
		if n == nil || !e.TapViewWithRowToken(n.ID, n.RowToken) {
			t.Fatalf("tap was not dispatched: %+v", n)
		}
		e.LayoutIfNeeded()
	}
	for _, tag := range []string{"ScrollView", "NestedScrollView"} {
		t.Run(tag, func(t *testing.T) {
			root := e.ExportUI().Root
			outer := find(root, func(n *UINodeSnap) bool { return n.Tag == tag })
			list := find(root, func(n *UINodeSnap) bool { return n.Tag == "ListView" })
			if outer == nil || list == nil || !outer.Scrollable || !list.Scrollable || text("Outer start") == nil || text("Item 0") == nil {
				t.Fatal("native scroll container and nested list were not visible")
			}
			if len(outer.Children) != 1 || len(outer.Children[0].Children) >= 10 || text("Outer item 119") != nil {
				t.Fatal("far content was serialized outside the viewport")
			}
			outerNode := findNodeByID(e.RootView, outer.ID)
			scrollY := func() int32 { return outerNode.Obj.GetField("_scrollY").Int() }

			tap(text("List end"))
			if !e.ScrollViewBy(list.ID, 0, -75) || scrollY() != 0 {
				t.Fatalf("inner scroll moved the ancestor before reaching its boundary: %d", scrollY())
			}
			if !e.ScrollViewBy(list.ID, 0, 220) || scrollY() != 145 || text("Outer start") != nil {
				t.Fatalf("expected the 145 px residual at the ancestor, got %d", scrollY())
			}
			list = find(e.ExportUI().Root, func(n *UINodeSnap) bool { return n.Tag == "ListView" })
			row := list.Children[len(list.Children)-1]
			if row.Text != "Item 39" {
				t.Fatalf("the list did not settle on its last item: %q", row.Text)
			}
			tap(row)
			if text("Detail for Item 39") == nil {
				t.Fatal("click missed the nested row after ancestor scrolling")
			}
			tap(text("Back to list"))
			if scrollY() != 145 || text("Item 39") == nil || text("Outer start") != nil {
				t.Fatal("returning to the list lost its inner or outer scroll state")
			}
			if !e.ScrollViewBy(outer.ID, 0, -145) || scrollY() != 0 || text("Outer start") == nil {
				t.Fatal("direct ancestor scroll did not restore the top")
			}
		})
		if tag == "ScrollView" {
			tap(text("Use AndroidX"))
		}
	}
}

func BenchmarkAndroidScrollViewSnapshot(b *testing.B) {
	for _, count := range []int{120, 2400} {
		b.Run(fmt.Sprintf("%d_rows", count), func(b *testing.B) {
			v := vm.New()
			e := NewEnv(v, NewVFS(""))
			e.SurfaceWidth, e.SurfaceHeight = 380, 650
			scroll, _ := buildHostScrollColumn(e, count)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dy := int32(17)
				if i%2 != 0 {
					dy = -dy
				}
				e.ScrollViewBy(scroll.ID, 0, dy)
				snap := e.ExportUI()
				if len(snap.Root.Children[0].Children) > 24 {
					b.Fatal("serialized offscreen rows")
				}
			}
		})
	}
}
