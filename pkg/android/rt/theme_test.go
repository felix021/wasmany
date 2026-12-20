package rt

import (
	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
	"testing"
	"time"
)

func TestThemeInheritance(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.ResTable = &dex.ResourceTable{ByID: map[uint32]dex.ResEntry{
		1: {TypeName: "style", Array: []dex.ResEntry{{ID: 7, DataType: 2, Data: 8}, {ID: 8, DataType: 16, Data: 42}, {ID: 9, DataType: 2, Data: 9}}},
		2: {TypeName: "style", Data: 1, Array: []dex.ResEntry{{ID: 8, DataType: 1, Data: 3}}},
		3: {DataType: 28, Data: 123},
	}}
	e.applicationTheme = 2
	ctx := v.NewObject("Landroid/content/Context;")
	th, _ := v.CallVirtual(ctx, "getTheme", "()Landroid/content/res/Resources$Theme;")
	tv := v.NewObject("Landroid/util/TypedValue;")
	resolve := func(obj *vm.Object, id int32, refs bool) bool {
		r, exc := v.CallVirtual(obj, "resolveAttribute", "(ILandroid/util/TypedValue;Z)Z", vm.IntVal(id), vm.RefVal(tv), vm.BoolVal(refs))
		if exc != nil {
			t.Fatal(v.FormatException(exc))
		}
		return r.Bool()
	}
	if resolve(th.Ref, 6, true) || resolve(th.Ref, 9, true) || !resolve(th.Ref, 7, false) || tv.GetField("type").Int() != 1 {
		t.Fatal("missing, cyclic or unresolved attribute")
	}
	clone := v.NewObject("Landroid/content/res/Resources$Theme;")
	v.CallVirtual(clone, "setTo", "(Landroid/content/res/Resources$Theme;)V", th)
	for _, force := range []bool{false, true} {
		v.CallVirtual(clone, "applyStyle", "(IZ)V", vm.IntVal(1), vm.BoolVal(force))
		if !resolve(clone, 7, true) || (tv.GetField("data").Int() == 42) != force {
			t.Fatal("style precedence", force)
		}
	}
	if !resolve(th.Ref, 7, true) || tv.GetField("resourceId").Int() != 3 || tv.GetField("data").Int() != 123 {
		t.Fatal("theme copy changed original")
	}
}

func TestLiveMenuAttributes(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const path = "res/menu/main.xml"
	e.ResTable = &dex.ResourceTable{ByID: map[uint32]dex.ResEntry{1: {StrVal: path}}}
	e.APKFiles[path] = dex.EncodeAXML(&dex.XMLNode{Tag: "menu", Children: []*dex.XMLNode{{Tag: "item", Attrs: map[string]dex.XMLAttr{"id": {Name: "id", ResID: 0x010100d0, DataType: 1, Data: 88}}}}})
	p, _ := v.CallVirtual(v.NewObject("Landroid/content/res/Resources;"), "getLayout", "(I)Landroid/content/res/XmlResourceParser;", vm.IntVal(1))
	attrs, _ := v.CallStatic("Landroid/util/Xml;", "asAttributeSet", "(Lorg/xmlpull/v1/XmlPullParser;)Landroid/util/AttributeSet;", p)
	for i := 1; i <= 2; i++ {
		event, _ := v.CallVirtual(p.Ref, "next", "()I")
		depth, _ := v.CallVirtual(p.Ref, "getDepth", "()I")
		count, _ := v.CallVirtual(attrs.Ref, "getAttributeCount", "()I")
		if event.Int() != 2 || depth.Int() != int32(i) || count.Int() != int32(i-1) {
			t.Fatalf("event %d depth %d count %d", event.Int(), depth.Int(), count.Int())
		}
	}
	ids := v.NewArray("[I", 1)
	ids.Ints()[0] = 0x010100d0
	arr, _ := v.CallVirtual(v.NewObject("Landroid/content/Context;"), "obtainStyledAttributes", "(Landroid/util/AttributeSet;[I)Landroid/content/res/TypedArray;", attrs, vm.RefVal(ids))
	v.CallVirtual(p.Ref, "next", "()I")
	value, _ := v.CallVirtual(arr.Ref, "getResourceId", "(II)I", vm.IntVal(0), vm.IntVal(-1))
	if value.Int() != 88 {
		t.Fatalf("typed array lost resource id: %d", value.Int())
	}
}

func TestDrawableState(t *testing.T) {
	e := rowLayout()
	v := e.VM
	e.ResTable.ByID[2] = dex.ResEntry{DataType: 3, StrVal: "layers.xml"}
	e.APKFiles["layers.xml"] = dex.EncodeAXML(&dex.XMLNode{Tag: "layer-list", Children: []*dex.XMLNode{{Tag: "item", Attrs: map[string]dex.XMLAttr{"id": {Name: "id", DataType: 1, Data: 99}}, Children: []*dex.XMLNode{{Tag: "vector"}}}}})
	layer := e.resourceDrawable(2)
	child, _ := v.CallVirtual(layer, "findDrawableByLayerId", "(I)Landroid/graphics/drawable/Drawable;", vm.IntVal(99))
	if child.Ref == nil || child.Ref.Class.Descriptor != "Landroid/graphics/drawable/VectorDrawable;" {
		t.Fatal("vector layer missing")
	}
	cls, _ := v.CallVirtual(child.Ref, "getClass", "()Ljava/lang/Class;")
	if cls.Ref == nil {
		t.Fatal("broken Drawable inheritance")
	}
	v.CallVirtual(child.Ref, "setBounds", "(IIII)V", vm.IntVal(2), vm.IntVal(3), vm.IntVal(24), vm.IntVal(13))
	rect, _ := v.CallVirtual(child.Ref, "getBounds", "()Landroid/graphics/Rect;")
	f := v.NewObject("Landroid/graphics/RectF;")
	v.CallVirtual(f, "set", "(Landroid/graphics/Rect;)V", rect)
	width, _ := v.CallVirtual(f, "width", "()F")
	if width.Float() != 22 || layersOf(e.resourceDrawable(2))[0].obj == child.Ref {
		t.Fatal("drawable geometry or instance sharing")
	}
}

func TestFactoryAndMenuRemoval(t *testing.T) {
	e := rowLayout()
	v := e.VM
	ctx := v.NewObject("Landroid/app/Activity;")
	li, _ := v.CallStatic("Landroid/view/LayoutInflater;", "from", "(Landroid/content/Context;)Landroid/view/LayoutInflater;", vm.RefVal(ctx))
	factory := v.NewObject("LTestFactory;")
	calls := 0
	v.RegisterNative("LTestFactory;", "onCreateView", "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil && a[2].Ref == ctx && v.GoString(a[1].Ref) == "TextView" {
			calls++
			return vm.RefVal(v.NewObject("Landroid/widget/Button;")), nil
		}
		return vm.NullVal(), nil
	})
	v.CallVirtual(li.Ref, "setFactory2", "(Landroid/view/LayoutInflater$Factory2;)V", vm.RefVal(factory))
	other, _ := v.CallVirtual(ctx, "getLayoutInflater", "()Landroid/view/LayoutInflater;")
	root, _ := v.CallVirtual(other.Ref, "inflate", "(ILandroid/view/ViewGroup;)Landroid/view/View;", vm.IntVal(1), vm.NullVal())
	p := e.getViewNode(root.Ref)
	if calls != 12 || len(p.Children) != 12 || p.Children[0].Obj.Class.Descriptor != "Landroid/widget/Button;" {
		t.Fatal("factory not used", calls)
	}
	child := p.Children[1]
	v.CallVirtual(root.Ref, "removeViewAt", "(I)V", vm.IntVal(1))
	if child.Parent != nil || len(p.Children) != 11 {
		t.Fatal("stale menu child")
	}
}

func TestForegroundWindow(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.MainAct = v.NewObject("Landroid/app/Activity;")
	e.TopAct = v.NewObject("Landroid/app/Activity;")
	set := func(act *vm.Object) *vm.Object {
		w, _ := v.CallVirtual(act, "getWindow", "()Landroid/view/Window;")
		view := v.NewObject("Landroid/widget/TextView;")
		v.CallVirtual(w.Ref, "setContentView", "(Landroid/view/View;)V", vm.RefVal(view))
		return view
	}
	foreground := set(e.TopAct)
	launcher := set(e.MainAct)
	if e.RootView.Obj != foreground {
		t.Fatal("late launcher decor replaced foreground")
	}
	if e.MainAct.GetField("_contentView").Ref != launcher {
		t.Fatal("background decor lost")
	}
}

func TestCalendarAndDatePatterns(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	c, _ := v.CallStatic("Ljava/util/Calendar;", "getInstance", "()Ljava/util/Calendar;")
	v.CallVirtual(c.Ref, "setTimeInMillis", "(J)V", vm.LongVal(0))
	date, _ := v.CallVirtual(c.Ref, "getTime", "()Ljava/util/Date;")
	if date.Ref.Data != int64(0) {
		t.Fatal("epoch replaced with current time")
	}
	f, _ := v.CallStatic("Landroid/text/format/DateFormat;", "getDateFormat", "(Landroid/content/Context;)Ljava/text/DateFormat;", vm.NullVal())
	p, _ := v.CallVirtual(f.Ref, "toLocalizedPattern", "()Ljava/lang/String;")
	if v.GoString(p.Ref) != "M/d/yy" {
		t.Fatal("default pattern lost")
	}
	if got := formatDate(time.UnixMilli(123).UTC(), "yyyy-MM-dd'T'HH:mm:ss.SSS"); got != "1970-01-01T00:00:00.123" {
		t.Fatal(got)
	}
}

func TestAndroidColorAliasAndCompoundImages(t *testing.T) {
	e := rowLayout()
	v := e.VM
	e.ResTable.ByID[2] = dex.ResEntry{ID: 2, DataType: 1, Data: 0x01060042}
	e.ResTable.ByID[3] = dex.ResEntry{ID: 3, DataType: 1, Data: 3}
	if c, ok := e.resourceColor(2); !ok || c != 0xff001945 {
		t.Fatalf("system accent %#x", c)
	}
	if _, ok := e.resourceColor(3); ok {
		t.Fatal("cyclic resource")
	}
	text := v.NewObject("Landroid/widget/TextView;")
	const get = "()[Landroid/graphics/drawable/Drawable;"
	a, _ := v.CallVirtual(text, "getCompoundDrawables", get)
	if a.Ref.Len() != 4 {
		t.Fatal("expected four slots")
	}
	v.CallVirtual(text, "setCompoundDrawablesWithIntrinsicBounds", "(IIII)V", vm.IntVal(2), vm.IntVal(0), vm.IntVal(0), vm.IntVal(0))
	b, _ := v.CallVirtual(text, "getCompoundDrawables", get)
	if a.Ref.Refs()[0] != nil || b.Ref.Refs()[0] == nil || b.Ref.Refs()[1] != nil {
		t.Fatal("unexpected drawable state")
	}
}

func TestAppendableUTF16Range(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	sb := v.NewObject("Ljava/lang/StringBuilder;")
	for _, s := range []string{"[abc]", "[😀a]"} {
		r, exc := v.CallVirtual(sb, "append", "(Ljava/lang/CharSequence;II)Ljava/lang/Appendable;", vm.RefVal(v.NewString(s)), vm.IntVal(1), vm.IntVal(4))
		if exc != nil || r.Ref != sb {
			t.Fatal("append bridge")
		}
	}
	if s := v.GoString(sb); s != "abc😀a" {
		t.Fatal(s)
	}
}
