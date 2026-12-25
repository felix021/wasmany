package rt

import (
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestTemporaryDetachAndReattach(t *testing.T) {
	e := rowLayout()
	v := e.VM
	root := e.getViewNode(v.NewObject("Landroid/widget/LinearLayout;"))
	e.RootView = root
	a, b := v.NewObject("Landroid/widget/TextView;"), v.NewObject("Landroid/widget/TextView;")
	call := func(name, sig string, args ...vm.Val) {
		t.Helper()
		if _, ex := v.CallVirtual(root.Obj, name, sig, args...); ex != nil {
			t.Fatal(v.FormatException(ex))
		}
	}
	call("addView", "(Landroid/view/View;II)V", vm.RefVal(a), vm.IntVal(0), vm.IntVal(120))
	call("addView", "(Landroid/view/View;I)V", vm.RefVal(b), vm.IntVal(0))
	e.LayoutIfNeeded()
	an, bn := e.getViewNode(a), e.getViewNode(b)
	lp := a.GetField("_lp").Ref
	if len(root.Children) != 2 || root.Children[0] != bn || lp == nil || lp.GetField("height").Int() != 120 || lp.GetField("width").Int() != 0 {
		t.Fatal("addView overloads")
	}
	call("detachViewFromParent", "(I)V", vm.IntVal(1))
	if an.Parent != nil || !an.attached || len(root.Children) != 1 {
		t.Fatal("temporary detach changed the window")
	}
	call("attachViewToParent", "(Landroid/view/View;ILandroid/view/ViewGroup$LayoutParams;)V", vm.RefVal(a), vm.IntVal(0), vm.RefVal(lp))
	if an.Parent != root || root.Children[0] != an || len(root.Children) != 2 {
		t.Fatal("wrong child position")
	}
	call("detachViewsFromParent", "(II)V", vm.IntVal(0), vm.IntVal(2))
	call("removeDetachedView", "(Landroid/view/View;Z)V", vm.RefVal(a), vm.BoolVal(false))
	if len(root.Children) != 0 || an.attached || !bn.attached {
		t.Fatal("permanent removal")
	}
}

// A view has a handler exactly while it is in a window, and it runs on the main looper.
func TestViewHandlerFollowsWindow(t *testing.T) {
	e := rowLayout()
	v := e.VM
	view := v.NewObject("Landroid/view/View;")
	handler := func() *vm.Object {
		t.Helper()
		h, ex := v.CallVirtual(view, "getHandler", "()Landroid/os/Handler;")
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return h.Ref
	}
	if handler() != nil {
		t.Fatal("a detached view has a handler")
	}
	e.setViewWindow(e.getViewNode(view), true)
	h := handler()
	if h == nil || h != handler() {
		t.Fatal("an attached view needs one stable handler")
	}
	got, ex := v.CallVirtual(h, "getLooper", "()Landroid/os/Looper;")
	want, ex2 := v.CallStatic("Landroid/os/Looper;", "getMainLooper", "()Landroid/os/Looper;")
	if ex != nil || ex2 != nil || got.Ref == nil || got.Ref != want.Ref {
		t.Fatal("the handler does not use the main looper")
	}
	e.setViewWindow(e.getViewNode(view), false)
	if handler() != nil {
		t.Fatal("the handler outlived the window")
	}
}

func TestViewAnimationFrames(t *testing.T) {
	e := rowLayout()
	v := e.VM
	view := v.NewObject("Landroid/view/View;")
	e.RootView = e.getViewNode(view)
	const cls = "Landroid/view/ViewPropertyAnimator;"
	a, ex := v.CallVirtual(view, "animate", "()"+cls)
	if ex != nil || a.Ref == nil {
		t.Fatal(ex)
	}
	p := a.Ref.Data.(*propertyAnimator)
	start := time.Now()
	v.CallVirtual(a.Ref, "setDuration", "(J)"+cls, vm.LongVal(100))
	v.CallVirtual(a.Ref, "translationY", "(F)"+cls, vm.FloatVal(80))
	v.CallVirtual(a.Ref, "alpha", "(F)"+cls, vm.FloatVal(0))
	e.tickProperties(start)
	e.tickProperties(start.Add(50 * time.Millisecond))
	snap := e.ExportUI()
	if !snap.ScrollPending || snap.Root.Transform == nil || *snap.Root.Transform != (viewTransform{0.5, 0, 40}) {
		t.Fatal(snap.Root.Transform)
	}
	e.tickProperties(start.Add(110 * time.Millisecond))
	if e.ExportUI().ScrollPending || p.view.properties()[2] != 80 || snap.Root.Transform[2] != 40 {
		t.Fatal("unstable snapshot or unfinished animation")
	}
	v.CallVirtual(a.Ref, "alpha", "(F)"+cls, vm.FloatVal(1))
	e.tickProperties(start)
	v.CallVirtual(a.Ref, "cancel", "()V")
	e.tickProperties(start.Add(time.Second))
	if p.view.properties()[0] != 0 || e.ExportUI().ScrollPending {
		t.Fatal("cancel did not stop the animation")
	}
}
