package rt

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestRelativeMarginsAndLayoutRequests(t *testing.T) {
	e := rowLayout()
	v := e.VM
	root := v.NewObject("Landroid/widget/FrameLayout;")
	child := v.NewObject("Landroid/widget/TextView;")
	lp := v.NewObject("Landroid/widget/FrameLayout$LayoutParams;")
	lp.SetField("leftMargin", vm.IntVal(7))
	lp.SetField("rightMargin", vm.IntVal(9))
	v.CallVirtual(lp, "setMarginStart", "(I)V", vm.IntVal(0))
	addChildNode(e, root, child, -1, lp)
	e.RootView = e.getViewNode(root)
	if !e.getViewNode(child).layoutRequested {
		t.Fatal("new child not marked for layout")
	}
	check := func(l, r int32) {
		t.Helper()
		if got := insets(lp, marginKeys); got[0] != l || got[2] != r {
			t.Fatalf("expected %d/%d got %v", l, r, got)
		}
	}
	check(0, 9)
	v.CallVirtual(root, "setLayoutDirection", "(I)V", vm.IntVal(1))
	check(7, 0)
	v.CallVirtual(child, "setLayoutDirection", "(I)V", vm.IntVal(0))
	check(0, 9)
	v.CallVirtual(child, "setLayoutDirection", "(I)V", vm.IntVal(2))
	check(7, 0)
	v.CallVirtual(root, "setLayoutDirection", "(I)V", vm.IntVal(0))
	check(0, 9)
	e.LayoutIfNeeded()
	set := func() {
		v.CallVirtual(child, "setText", "(Ljava/lang/CharSequence;)V", vm.RefVal(v.NewString("content")))
	}
	set()
	if !e.RootView.layoutRequested || !e.getViewNode(child).layoutRequested {
		t.Fatal("layout request did not propagate")
	}
	e.LayoutIfNeeded()
	set()
	if e.NeedLayout || e.RootView.layoutRequested {
		t.Fatal("identical text requested another layout")
	}
}

func TestTypedArrayNumbers(t *testing.T) {
	e := rowLayout()
	v := e.VM
	e.ResTable.ByID[9] = dex.ResEntry{DataType: 4, Data: math.Float32bits(.25)}
	attrs := v.NewObjectWithData("Landroid/util/AttributeSet;", map[string]dex.XMLAttr{
		"bias":     {ResID: 21, DataType: 1, Data: 9},
		"distance": {ResID: 22, DataType: 5, Data: 1<<8 | 1},
		"width":    {ResID: 23, DataType: 0x10, Data: 0xfffffffe},
	})
	ids := v.NewArray("[I", 4)
	copy(ids.Ints(), []int64{21, 22, 23, 24})
	arr, _ := v.CallVirtual(v.NewObject("Landroid/content/Context;"), "obtainStyledAttributes", "(Landroid/util/AttributeSet;[I)Landroid/content/res/TypedArray;", vm.RefVal(attrs), vm.RefVal(ids))
	for _, tt := range []struct {
		name, sig string
		index     int32
		want      vm.Val
	}{
		{"getFloat", "(IF)F", 0, vm.FloatVal(.25)},
		{"getDimension", "(IF)F", 1, vm.FloatVal(2.75)},
		{"getDimensionPixelOffset", "(II)I", 1, vm.IntVal(2)},
		{"getDimensionPixelSize", "(II)I", 1, vm.IntVal(3)},
		{"getLayoutDimension", "(II)I", 2, vm.IntVal(-2)},
		{"getDimensionPixelSize", "(II)I", 3, vm.IntVal(88)},
	} {
		got, ex := v.CallVirtual(arr.Ref, tt.name, tt.sig, vm.IntVal(tt.index), vm.IntVal(88))
		if ex != nil || got.I != tt.want.I {
			t.Errorf("%s got %v want %v", tt.name, got, tt.want)
		}
	}
}

func BenchmarkLayoutUnchanged(b *testing.B) {
	e := rowLayout()
	e.RootView = e.inflateLayoutByID(1)
	e.LayoutIfNeeded()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.LayoutIfNeeded()
	}
}

func TestLayoutSurfaceCallbacks(t *testing.T) {
	e := rowLayout()
	v := e.VM
	e.RootView = e.inflateLayoutByID(1)
	e.LayoutIfNeeded()
	const cls = "Lexample/Listener;"
	v.RegisterHostClass(cls, "Ljava/lang/Object;")
	first, second := v.NewObject(cls), v.NewObject(cls)
	texture := v.NewObject("Landroid/view/TextureView;")
	set := func(l *vm.Object) {
		v.CallVirtual(texture, "setSurfaceTextureListener", "(Landroid/view/TextureView$SurfaceTextureListener;)V", vm.RefVal(l))
	}
	var available, changed []*vm.Object
	v.RegisterNative(cls, "onSurfaceTextureAvailable", "(Landroid/graphics/SurfaceTexture;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		available = append(available, self)
		if self == first {
			set(second)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "onSurfaceTextureSizeChanged", "(Landroid/graphics/SurfaceTexture;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		changed = append(changed, self)
		return vm.NullVal(), nil
	})
	set(first)
	e.LayoutIfNeeded()
	v.DrainQueues(0)
	e.LayoutIfNeeded()
	e.LayoutIfNeeded()
	if len(available) != 2 || available[0] != first || available[1] != second || len(changed) != 1 || changed[0] != second || e.surfacePending.Load() {
		t.Fatalf("available %d changed %d pending %v", len(available), len(changed), e.surfacePending.Load())
	}
}

func TestSurfaceCallbackOrder(t *testing.T) {
	e := rowLayout()
	v := e.VM
	const cls = "Lexample/SurfaceListener;"
	v.RegisterHostClass(cls, "Ljava/lang/Object;")
	first, second := v.NewObject(cls), v.NewObject(cls)
	holder, _ := v.CallVirtual(v.NewObject("Landroid/view/SurfaceView;"), "getHolder", "()Landroid/view/SurfaceHolder;")
	call := func(method string, cb *vm.Object) {
		v.CallVirtual(holder.Ref, method, "(Landroid/view/SurfaceHolder$Callback;)V", vm.RefVal(cb))
	}
	var calls string
	v.RegisterNative(cls, "surfaceCreated", "(Landroid/view/SurfaceHolder;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == first {
			calls += "A"
		} else {
			calls += "B"
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "surfaceChanged", "(Landroid/view/SurfaceHolder;III)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == first {
			calls += "a"
		} else {
			calls += "b"
		}
		return vm.NullVal(), nil
	})
	call("addCallback", first)
	call("addCallback", first)
	call("addCallback", second)
	call("removeCallback", second)
	e.PumpSurfaceCallbacks()
	v.DrainQueues(0)
	e.PumpSurfaceCallbacks()
	call("addCallback", second)
	v.DrainQueues(0)
	call("removeCallback", second)
	e.PumpSurfaceCallbacks()
	if calls != "AaB" || e.surfacePending.Load() {
		t.Fatalf("surface callbacks %q", calls)
	}
}

func TestStablePaddingDoesNotScheduleAnotherPass(t *testing.T) {
	e := rowLayout()
	e.RootView = e.inflateLayoutByID(1)
	child := e.RootView.Children[0].Obj
	for _, method := range []string{"setPadding", "setPaddingRelative"} {
		set := func() {
			e.VM.CallVirtual(child, method, "(IIII)V", vm.IntVal(11), vm.IntVal(3), vm.IntVal(20), vm.IntVal(2))
		}
		set()
		e.LayoutIfNeeded()
		set()
		if e.NeedLayout {
			t.Fatalf("%s scheduled another pass", method)
		}
	}
	e.VM.CallVirtual(e.RootView.Obj, "setLayoutDirection", "(I)V", vm.IntVal(1))
	if got := insets(child, paddingKeys); got != [4]int32{20, 3, 11, 2} {
		t.Fatal(got)
	}
	start, _ := e.VM.CallVirtual(child, "getPaddingStart", "()I")
	if start.Int() != 11 {
		t.Fatal(start)
	}
}

func TestRelativeXMLPadding(t *testing.T) {
	e := rowLayout()
	n := e.buildViewFromXML(&dex.XMLNode{Tag: "TextView", Attrs: map[string]dex.XMLAttr{
		"paddingLeft":  {DataType: 0x10, Data: 4},
		"paddingRight": {DataType: 0x10, Data: 5},
		"paddingStart": {DataType: 0x10, Data: 12},
	}})
	if got := insets(n.Obj, paddingKeys); got != [4]int32{12, 0, 5, 0} {
		t.Fatal(got)
	}
	e.VM.CallVirtual(n.Obj, "setLayoutDirection", "(I)V", vm.IntVal(1))
	if got := insets(n.Obj, paddingKeys); got != [4]int32{4, 0, 12, 0} {
		t.Fatal(got)
	}
}
