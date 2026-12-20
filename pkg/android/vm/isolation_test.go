package vm

import (
	"runtime"
	"testing"
	"weak"
)

func TestObjectStorageIsolation(t *testing.T) {
	first, second := New(), New()
	a, b := first.NewObject("Ljava/lang/Object;"), second.NewObject("Ljava/lang/Object;")
	if a.ID != b.ID {
		t.Fatal("test requires equal VM-local object IDs")
	}
	a.SetField("width", IntVal(20))
	b.SetField("width", IntVal(40))
	a.SetField("parent", RefVal(a))
	b.SetField("parent", RefVal(b))
	a.SetUTF16([]uint16{0xd800})
	b.SetUTF16([]uint16{0xdc00})
	if a.GetField("width").Int() != 20 || a.GetField("parent").Ref != a || a.GetUTF16()[0] != 0xd800 {
		t.Fatal("second VM overwrote object data")
	}
	if b.GetField("width").Int() != 40 || b.GetField("parent").Ref != b || b.GetUTF16()[0] != 0xdc00 {
		t.Fatal("first VM overwrote object data")
	}
}

func TestIndependentObjectCollection(t *testing.T) {
	v := New()
	root, live, dead := func() (*Object, weak.Pointer[Object], weak.Pointer[Object]) {
		root := v.NewObject("Ljava/lang/Object;")
		retained := v.NewObject("Ljava/lang/Object;")
		unreachable := v.NewObject("Ljava/lang/Object;")
		root.SetField("retained", RefVal(retained))
		unreachable.SetField("cycle", RefVal(unreachable))
		return root, weak.Make(retained), weak.Make(unreachable)
	}()
	runtime.GC()
	if live.Value() == nil || dead.Value() != nil {
		t.Fatal("object collection did not follow Java references")
	}
	root.SetField("retained", NullVal())
	runtime.GC()
	if live.Value() != nil {
		t.Fatal("the removed reference kept the object alive")
	}
	runtime.KeepAlive(root)
	runtime.KeepAlive(v)
}

func TestObjectFieldStorageBeyondSlotRange(t *testing.T) {
	v := New()
	c := &Class{}
	const tooMany = 1 << 16
	c.layout.Store(buildSlotTable(map[string]slotSpec{
		"first": {name: "first", kind: slotBoth},
	}, nil, 0, 0, tooMany, tooMany))
	o := v.allocObject(c)
	o.SetField("first", RefVal(o))
	o.SetField("outside", RefVal(v.allocRaw(c)))
	if got := o.GetField("first").Ref; got != o {
		t.Fatal("an unsupported slot overwrote the first field")
	}
	if o.primTotalCap() != maxObjectFieldSlots || o.refCap != maxObjectFieldSlots {
		t.Fatalf("field capacities wrapped: %d primitives, %d references", o.primTotalCap(), o.refCap)
	}
}

func TestGrowingInlineSlotsReleasesOldReference(t *testing.T) {
	v := New()
	c := v.ResolveClass("Ljava/lang/Object;")
	v.allocObject(c).SetField("first", NullVal())
	root := v.allocObject(c)
	dead := func() weak.Pointer[Object] {
		child := v.allocObject(c)
		root.SetField("first", RefVal(child))
		root.SetField("grow", RefVal(root))
		root.SetField("first", NullVal())
		return weak.Make(child)
	}()
	runtime.GC()
	if dead.Value() != nil {
		t.Fatal("the abandoned inline slot kept the object alive")
	}
	runtime.KeepAlive(root)
}
