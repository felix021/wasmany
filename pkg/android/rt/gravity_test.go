package rt

import (
	"github.com/felix021/wasmany/pkg/android/vm"
	"testing"
)

func TestGravityApply(t *testing.T) {
	e := rowLayout()
	v := e.VM
	const rect = "Landroid/graphics/Rect;"
	bounds, out := v.NewObject(rect), v.NewObject(rect)
	v.CallVirtual(bounds, "set", "(IIII)V", vm.IntVal(44), vm.IntVal(44), vm.IntVal(716), vm.IntVal(1404))
	for _, tc := range []struct {
		flags, dir int32
		want       [4]int32
	}{
		{0x800055, 0, [4]int32{562, 1250, 716, 1404}},
		{0x800055, 1, [4]int32{44, 1250, 198, 1404}},
		{0x11, 0, [4]int32{303, 647, 457, 801}},
		{0x77, 0, [4]int32{44, 44, 716, 1404}},
	} {
		_, ex := v.CallStatic("Landroid/view/Gravity;", "apply", "(III"+rect+rect+"I)V", vm.IntVal(tc.flags), vm.IntVal(154), vm.IntVal(154), vm.RefVal(bounds), vm.RefVal(out), vm.IntVal(tc.dir))
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		got := [4]int32{out.GetField("left").Int(), out.GetField("top").Int(), out.GetField("right").Int(), out.GetField("bottom").Int()}
		if got != tc.want {
			t.Errorf("gravity %x direction %d got %v want %v", tc.flags, tc.dir, got, tc.want)
		}
	}
}

func TestRelativeLayoutForwardReference(t *testing.T) {
	e := rowLayout()
	v := e.VM
	root := e.getViewNode(v.NewObject("Landroid/widget/RelativeLayout;"))
	for i := 0; i < 2; i++ {
		obj := v.NewObject("Landroid/view/View;")
		n := e.getViewNode(obj)
		n.ResID = uint32(i + 1)
		lp := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
		lp.SetField("width", vm.IntVal(-1))
		if i == 0 {
			lp.SetField("height", vm.IntVal(-1))
			v.CallVirtual(lp, "addRule", "(II)V", vm.IntVal(above), vm.IntVal(2))
		} else {
			lp.SetField("height", vm.IntVal(120))
			v.CallVirtual(lp, "addRule", "(I)V", vm.IntVal(alignParentBottom))
		}
		addChildNode(e, root.Obj, obj, -1, lp)
	}
	e.layoutNode(root, 0, 0, 380, 724, 0)
	if root.Children[0].Obj.GetField("_b").Int() != 604 || root.Children[1].Obj.GetField("_t").Int() != 604 {
		t.Fatal("list overlaps bottom bar")
	}
	if _, _, _, _, ok := root.guestViewport(); !ok {
		t.Fatal("missing positioned children")
	}
}

func TestMotionEventCopy(t *testing.T) {
	v := rowLayout().VM
	const cls = "Landroid/view/MotionEvent;"
	m, ex := v.CallStatic(cls, "obtain", "(JJIFFI)"+cls, vm.LongVal(10), vm.LongVal(15), vm.IntVal(3), vm.FloatVal(2.5), vm.FloatVal(5), vm.IntVal(0))
	if ex != nil || m.Ref == nil {
		t.Fatal(ex)
	}
	clone, ex := v.CallStatic(cls, "obtain", "("+cls+")"+cls, m)
	if ex != nil || clone.Ref == nil {
		t.Fatal(ex)
	}
	v.CallVirtual(m.Ref, "recycle", "()V")
	x, _ := v.CallVirtual(clone.Ref, "getX", "()F")
	a, _ := v.CallVirtual(clone.Ref, "getAction", "()I")
	if x.Float() != 2.5 || a.Int() != 3 {
		t.Fatal("lost copied event data")
	}
}
