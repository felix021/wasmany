package rt

import (
	"fmt"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestListViewAdapterWindow(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.SurfaceWidth, e.SurfaceHeight = 200, 100
	list := v.NewObject(listViewClass)
	e.RootView = e.getViewNode(list)

	call := func(o *vm.Object, name, descriptor string, args ...vm.Val) vm.Val {
		t.Helper()
		value, ex := v.CallVirtual(o, name, descriptor, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return value
	}
	const adapterClass = "Ltest/Rows;"
	v.RegisterHostClass(adapterClass, baseAdapterClass)
	count := int32(10000)
	prefix := "Row"
	binds, reused := 0, 0
	v.RegisterNative(adapterClass, "getCount", "()I", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(count), nil
	})
	v.RegisterNative(adapterClass, "getViewTypeCount", "()I", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(2), nil
	})
	v.RegisterNative(adapterClass, "getItemViewType", "(I)I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(args[0].Int() % 2), nil
	})
	v.RegisterNative(adapterClass, "getItemId", "(I)J", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(1<<40 + int64(args[0].Int())), nil
	})
	v.RegisterNative(adapterClass, "isEnabled", "(I)Z", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(args[0].Int() != 2), nil
	})
	const textView = "Landroid/widget/TextView;"
	const linearLayout = "Landroid/widget/LinearLayout;"
	v.RegisterNative(adapterClass, "getView", adapterGetView, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		binds++
		pos, child := args[0].Int(), args[1].Ref
		if args[2].Ref != list || pos < 0 || pos >= count {
			t.Fatalf("getView(%d) received incorrect adapter state", pos)
		}
		class, height := textView, int32(25)
		if pos%2 == 1 {
			class, height = linearLayout, 35
		}
		if child == nil {
			child = v.NewObject(class)
			lp := v.NewObject("Landroid/widget/AbsListView$LayoutParams;")
			lp.SetField("width", vm.IntVal(-1))
			lp.SetField("height", vm.IntVal(height))
			call(child, "setLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)V", vm.RefVal(lp))
			if class == linearLayout {
				label := v.NewObject(textView)
				call(child, "addView", "(Landroid/view/View;)V", vm.RefVal(label))
			}
		} else {
			reused++
			if child.Class.Descriptor != class || e.getViewNode(child).Parent != nil {
				t.Fatalf("getView(%d) received invalid convertView: %s", pos, child.Class.Descriptor)
			}
		}
		label := e.getViewNode(child)
		if pos%2 == 1 {
			label = label.Children[0]
		}
		call(label.Obj, "setText", "(Ljava/lang/CharSequence;)V", vm.RefVal(v.NewString(fmt.Sprintf("%s %d", prefix, pos))))
		return vm.RefVal(child), nil
	})

	const listenerClass = "Ltest/ListClick;"
	v.RegisterHostClass(listenerClass, "Ljava/lang/Object;", listItemClick)
	var clicked []int32
	v.RegisterNative(listenerClass, "onItemClick", adapterItemClick, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		position := args[2].Int()
		if args[0].Ref != list || e.getViewNode(args[1].Ref).listRow.position != position || args[3].Long() != 1<<40+int64(position) {
			t.Fatalf("incorrect item click arguments for %d", position)
		}
		clicked = append(clicked, position)
		return vm.NullVal(), nil
	})
	adapter := v.NewObject(adapterClass)
	call(list, "setAdapter", "(Landroid/widget/ListAdapter;)V", vm.RefVal(adapter))
	call(list, "setOnItemClickListener", "("+listItemClick+")V", vm.RefVal(v.NewObject(listenerClass)))
	if got := call(list, "getCount", "()I").Int(); got != count {
		t.Fatalf("getCount before first layout = %d", got)
	}
	e.LayoutIfNeeded()
	snap := e.ExportUI().Root
	if !snap.Scrollable || snap.Viewport == nil || *snap.Viewport != [2]int32{200, 100} || len(snap.Children) != 4 || binds != 4 {
		t.Fatalf("initial viewport %v, rows %d, binds %d", snap.Viewport, len(snap.Children), binds)
	}
	old := snap.Children[0]
	composite := snap.Children[1]
	if !composite.Clickable || composite.RowToken == 0 || composite.Children[0].Text != "Row 1" {
		t.Fatalf("composite row snapshot: %+v", composite)
	}
	if !e.TapViewWithRowToken(composite.Children[0].ID, composite.RowToken) || e.TapViewWithRowToken(snap.Children[2].ID, snap.Children[2].RowToken) {
		t.Fatal("nested row click or disabled row handling failed")
	}
	if !e.ScrollViewBy(snap.ID, 0, 95) {
		t.Fatal("scroll was rejected")
	}
	snap = e.ExportUI().Root
	if got := call(list, "getFirstVisiblePosition", "()I").Int(); got != 3 {
		t.Fatalf("first visible position after scroll = %d", got)
	}
	if reused != 3 || binds != 7 || len(snap.Children) != 4 {
		t.Fatalf("scroll work: binds = %d, reused = %d, rows = %d", binds, reused, len(snap.Children))
	}
	idx := slices.IndexFunc(snap.Children, func(n *UINodeSnap) bool { return old.ID == n.ID })
	if idx < 0 || old.RowToken == snap.Children[idx].RowToken {
		t.Fatal("expected old view to be rebound with a new token")
	}
	if e.TapViewWithRowToken(old.ID, old.RowToken) || !e.TapViewWithRowToken(old.ID, snap.Children[idx].RowToken) || !slices.Equal(clicked, []int32{1, 6}) {
		t.Fatalf("stale or current token mishandled, click positions %v", clicked)
	}

	if e.SetViewTextWithRowToken(old.ID, "stale", old.RowToken) ||
		!e.SetViewTextWithRowToken(old.ID, "current", snap.Children[idx].RowToken) {
		t.Fatal("row token did not guard delayed input")
	}

	prefix = "Updated"
	token := snap.Children[0].RowToken
	call(adapter, "notifyDataSetChanged", "()V")
	e.LayoutIfNeeded()
	snap = e.ExportUI().Root
	if snap.Children[0].Children[0].Text != "Updated 3" || snap.Children[0].RowToken == token {
		t.Fatalf("data refresh failed for initial visible row: %+v", snap.Children[0])
	}
	before, reusedBefore := binds, reused
	call(list, "setSelection", "(I)V", vm.IntVal(9999))
	e.LayoutIfNeeded()
	snap = e.ExportUI().Root
	if got := call(list, "getLastVisiblePosition", "()I").Int(); got != 9999 || binds-before > 6 {
		t.Fatalf("selection bound too many rows or failed to show endpoint: position=%d binds=%d", got, binds-before)
	}
	bottom := snap.Children[len(snap.Children)-1].Frame
	if reused-reusedBefore < 3 {
		t.Fatalf("selection jump reused only %d views", reused-reusedBefore)
	}
	if bottom[1]+bottom[3] != 100 {
		t.Fatalf("last row should be aligned to bottom: frame %v", bottom)
	}

	for _, test := range []struct{ position, offset int32 }{
		{0, -1 << 31},
		{6000, 1<<31 - 1},
	} {
		before := binds
		call(list, "setSelectionFromTop", "(II)V", vm.IntVal(test.position), vm.IntVal(test.offset))
		e.LayoutIfNeeded()
		rows := e.ExportUI().Root.Children
		if len(rows) == 0 || binds-before > 8 {
			t.Fatalf("selection offset %d bound %d rows, visible %d", test.offset, binds-before, len(rows))
		}
		first := call(list, "getFirstVisiblePosition", "()I").Int()
		if first > test.position || first < test.position-5 {
			t.Fatalf("selection offset %d unexpectedly moved first row to %d", test.offset, first)
		}
	}

	count = 1
	call(adapter, "notifyDataSetChanged", "()V")
	e.LayoutIfNeeded()
	snap = e.ExportUI().Root
	if len(snap.Children) != 1 || snap.Children[0].Text != "Updated 0" || snap.Children[0].Frame[1] != 0 {
		t.Fatalf("shrinking list failed to show and align remaining row: %+v", snap.Children)
	}
	call(adapter, "notifyDataSetInvalidated", "()V")
	e.LayoutIfNeeded()
	if got := e.ExportUI().Root; len(got.Children) != 0 || got.Scrollable {
		t.Fatal("invalidated list still exposes rows or scrolling")
	}
	call(adapter, "notifyDataSetChanged", "()V")
	e.LayoutIfNeeded()
	if got := e.ExportUI().Root; len(got.Children) != 1 {
		t.Fatal("validating the adapter did not restore its rows")
	}
	call(list, "setAdapter", "(Landroid/widget/ListAdapter;)V", vm.NullVal())
	e.LayoutIfNeeded()
	call(adapter, "notifyDataSetChanged", "()V")
	if e.NeedLayout || len(e.ExportUI().Root.Children) != 0 {
		t.Fatal("former adapter still affects list after unregistering")
	}
}

func TestListViewArrayAdapter(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.SurfaceWidth, e.SurfaceHeight = 380, 300
	list := v.NewObject(listViewClass)
	e.RootView = e.getViewNode(list)

	call := func(o *vm.Object, name, descriptor string, args ...vm.Val) vm.Val {
		t.Helper()
		value, ex := v.CallVirtual(o, name, descriptor, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return value
	}
	items := e.NewJavaList([]*vm.Object{v.NewString("one"), v.NewString("two")})
	adapter := v.NewObject(arrayAdapterClass)
	call(adapter, "<init>", "(Landroid/content/Context;IILjava/util/List;)V",
		vm.RefVal(v.NewObject("Landroid/content/Context;")), vm.IntVal(0x01090003), vm.IntVal(0x01020014), vm.RefVal(items))
	call(list, "setAdapter", "(Landroid/widget/Adapter;)V", vm.RefVal(adapter))
	e.LayoutIfNeeded()
	if got := e.ExportUI().Root; len(got.Children) != 2 || got.Scrollable || got.Children[0].Text != "one" || got.Children[1].Text != "two" {
		t.Fatalf("short ArrayAdapter layout failed: %+v", got)
	}
	call(items, "set", "(ILjava/lang/Object;)Ljava/lang/Object;", vm.IntVal(0), vm.RefVal(v.NewString("changed")))
	call(adapter, "notifyDataSetChanged", "()V")
	e.LayoutIfNeeded()
	if got := e.ExportUI().Root.Children[0].Text; got != "changed" {
		t.Fatalf("supplied live List did not propagate its change: %q", got)
	}

	snapshots := 0
	e.OnUIUpdate = func() { snapshots++ }
	call(adapter, "add", "(Ljava/lang/Object;)V", vm.RefVal(v.NewString("three")))
	call(adapter, "add", "(Ljava/lang/Object;)V", vm.RefVal(v.NewString("four")))
	if snapshots != 0 {
		t.Fatalf("adapter bound synchronously inside data mutation: %d snapshots", snapshots)
	}
	v.DrainQueues(0)
	got := e.ExportUI().Root
	if snapshots != 1 || !got.Scrollable || got.Children[2].Text != "three" {
		t.Fatalf("coalesced observer refresh failed: snapshots = %d, rows = %+v", snapshots, got.Children)
	}
}

func TestListViewStableAnchorSearchIsBounded(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.SurfaceWidth, e.SurfaceHeight = 200, 100
	list := v.NewObject(listViewClass)
	e.RootView = e.getViewNode(list)
	const class = "Ltest/StableRows;"
	v.RegisterHostClass(class, baseAdapterClass)
	var shift, removed int32
	var generation int64
	var idCalls, binds int
	v.RegisterNative(class, "getCount", "()I", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1<<30 + shift), nil
	})
	v.RegisterNative(class, "hasStableIds", "()Z", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative(class, "getItemId", "(I)J", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idCalls++
		position := args[0].Int() - shift
		if removed >= 0 && position >= removed {
			position++
		}
		return vm.LongVal(generation + int64(position)), nil
	})
	v.RegisterNative(class, "getView", adapterGetView, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		binds++
		row := args[1].Ref
		if row == nil {
			row = v.NewObject("Landroid/widget/TextView;")
			params := v.NewObject("Landroid/widget/AbsListView$LayoutParams;")
			params.SetField("width", vm.IntVal(-1))
			params.SetField("height", vm.IntVal(25))
			row.SetField("_lp", vm.RefVal(params))
		}
		return vm.RefVal(row), nil
	})
	removed = -1
	adapter := v.NewObject(class)
	_, _ = v.CallVirtual(list, "setAdapter", "(Landroid/widget/ListAdapter;)V", vm.RefVal(adapter))
	_, _ = v.CallVirtual(list, "setSelectionFromTop", "(II)V", vm.IntVal(500), vm.IntVal(-14))
	e.LayoutIfNeeded()
	check := func(label string, anchor int32, id int64, limit int) {
		t.Helper()
		l := e.RootView.list
		if l.first != anchor || len(l.rows) == 0 || l.rows[0].itemID != id || l.top != -14 {
			t.Fatalf("%s: wrong position, stable ID or pixel offset", label)
		}
		if idCalls > limit || binds > 5 {
			t.Fatalf("%s: ID lookups=%d row binds=%d", label, idCalls, binds)
		}
		t.Logf("%s: %d ID lookups, %d row binds", label, idCalls, binds)
	}
	refresh := func() {
		idCalls, binds = 0, 0
		_, _ = v.CallVirtual(adapter, "notifyDataSetChanged", "()V")
		e.LayoutIfNeeded()
	}
	shift = 1
	refresh()
	check("insert at head", 501, 500, 7)
	shift = 0
	refresh()
	check("delete at head", 500, 500, 8)
	removed = 500
	refresh()
	check("delete the anchored row", 500, 501, listIDSearchLimit+5)
	generation = 1 << 45
	refresh()
	check("replace all stable IDs", 500, generation+501, listIDSearchLimit+5)
}
