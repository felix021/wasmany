package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func rowLayout() *Env {
	e := NewEnv(vm.New(), NewVFS(""))
	row := &dex.XMLNode{Tag: "LinearLayout"}
	for i := 0; i < 12; i++ {
		row.Children = append(row.Children, &dex.XMLNode{Tag: "TextView"})
	}
	e.ResTable = &dex.ResourceTable{ByID: map[uint32]dex.ResEntry{1: {StrVal: "res/layout/row.xml"}}}
	e.APKFiles["res/layout/row.xml"] = dex.EncodeAXML(row)
	return e
}

func BenchmarkInflateRow(b *testing.B) {
	e := rowLayout()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n := e.inflateLayoutByID(1); n == nil || len(n.Children) != 12 {
			b.Fatal("invalid row")
		}
	}
}

func TestRowInflationAndLayout(t *testing.T) {
	e := rowLayout()
	root := e.inflateLayoutByID(1)
	other := e.inflateLayoutByID(1)
	if root.Children[0].Obj == other.Children[0].Obj || len(e.layoutXML) != 1 {
		t.Fatal("inflations must have separate views and one parsed XML tree")
	}
	root.Children = root.Children[:4]
	a, hidden, b, c := root.Children[0], root.Children[1], root.Children[2], root.Children[3]
	hidden.Visibility = 8
	a.Weight = 1
	b.Weight = 3
	lp := e.VM.NewObject("Landroid/widget/LinearLayout$LayoutParams;")
	lp.SetField("width", vm.IntVal(20))
	lp.SetField("height", vm.IntVal(20))
	c.Obj.SetField("_lp", vm.RefVal(lp))
	e.layoutNode(root, 0, 0, 121, 100, 0)
	if a.Obj.GetField("_r").Int() != 25 || b.Obj.GetField("_l").Int() != 25 || b.Obj.GetField("_r").Int() != 101 || c.Obj.GetField("_r").Int() != 121 {
		t.Fatal("incorrect horizontal allocation")
	}
	root.Orientation = "vertical"
	e.layoutNode(root, 0, 0, 121, 100, 0)
	if b.Obj.GetField("_t").Int() != 20 || c.Obj.GetField("_t").Int() != 80 || c.Obj.GetField("_b").Int() != 100 {
		t.Fatal("incorrect vertical allocation")
	}
}

func TestAwaitPublishesEachDialogOnce(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	latch := v.NewObject("Ljava/util/concurrent/CountDownLatch;")
	latch.SetField("_count", vm.LongVal(1))
	e.ActiveDialog = &DialogState{}
	updates, waits := 0, 0
	e.OnUIUpdate = func() { updates++ }
	e.OnAwaitDialog = func() {
		waits++
		if waits == 2 {
			e.ActiveDialog = &DialogState{}
		}
		if waits == 4 {
			v.CallVirtual(latch, "countDown", "()V")
		}
	}
	_, exc := v.CallVirtual(latch, "await", "()V")
	if exc != nil || waits != 4 || updates != 2 {
		t.Fatalf("waits=%d updates=%d exception=%v", waits, updates, exc)
	}
}

func TestTextDimensionsAndInsets(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	px := func(n int32) dex.XMLAttr { return dex.XMLAttr{DataType: 5, Data: uint32(n) << 8} }
	wrap := dex.XMLAttr{DataType: 0x10, Data: 0xfffffffe}
	e.ResTable = &dex.ResourceTable{ByID: map[uint32]dex.ResEntry{1: {DataType: 5, Data: 4<<8 | 1}}}
	root := e.buildViewFromXML(&dex.XMLNode{Tag: "LinearLayout", Attrs: map[string]dex.XMLAttr{
		"orientation": {Data: 1}, "padding": {DataType: 1, Data: 1},
	}, Children: []*dex.XMLNode{
		{Tag: "TextView", Attrs: map[string]dex.XMLAttr{"layout_width": px(80), "layout_height": wrap, "layout_marginTop": px(3), "textSize": px(20)}},
		{Tag: "View", Attrs: map[string]dex.XMLAttr{"layout_height": px(30), "layout_margin": px(2)}},
	}})
	a, b := root.Children[0], root.Children[1]
	a.Text = "中文中文中文"
	e.layoutNode(root, 0, 0, 180, 300, 0)
	check := func(n *ViewNode, l, t0, r, b int32) {
		t.Helper()
		got := [4]int32{n.Obj.GetField("_l").Int(), n.Obj.GetField("_t").Int(), n.Obj.GetField("_r").Int(), n.Obj.GetField("_b").Int()}
		if got != [4]int32{l, t0, r, b} {
			t.Fatalf("%s frame=%v", n.Tag, got)
		}
	}
	check(a, 11, 14, 91, 64)
	check(b, 13, 66, 167, 96)
	e.RootView = root
	if style := e.ExportUI().Root.Children[0].Layout; style == nil || style.Width != 80 || style.Margin[1] != 3 {
		t.Fatalf("missing style: %+v", style)
	}
	e.NeedLayout = false
	e.VM.CallVirtual(a.Obj, "setPadding", "(IIII)V", vm.IntVal(20), vm.IntVal(1), vm.IntVal(20), vm.IntVal(2))
	if !e.NeedLayout {
		t.Fatal("padding did not request layout")
	}
	e.layoutNode(root, 0, 0, 180, 300, 0)
	check(a, 11, 14, 91, 92)
	check(b, 13, 94, 167, 124)
	e.VM.CallVirtual(a.Obj, "measure", "(II)V", vm.IntVal(-0x80000000+80), vm.IntVal(0))
	if got := a.Obj.GetField("_mh").Int(); got != 78 {
		t.Fatalf("intrinsic height=%d", got)
	}
	e.VM.CallVirtual(a.Obj, "measure", "(II)V", vm.IntVal(0x40000000), vm.IntVal(0x40000000))
	w, _ := e.VM.CallVirtual(a.Obj, "getMeasuredWidth", "()I")
	if w.Int() != 0 {
		t.Fatalf("zero measure returned %d", w.Int())
	}
}
