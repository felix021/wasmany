package rt

import (
	"github.com/felix021/wasmany/pkg/android/vm"
	"testing"
)

func TestCollectionContracts(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	for _, cls := range []string{"Ljava/lang/StringBuilder;", "Ljava/lang/StringBuffer;"} {
		obj := v.NewObject(cls)
		v.CallVirtual(obj, "<init>", "(Ljava/lang/String;)V", str("中🙂ab"))
		snapshot, _ := v.CallVirtual(obj, "toString", "()Ljava/lang/String;")
		r, ex := v.CallVirtual(obj, "reverse", "()"+cls)
		if ex != nil || r.Ref != obj || v.GoString(obj) != "ba🙂中" || v.GoString(snapshot.Ref) != "中🙂ab" {
			t.Fatal(cls, ex, v.GoString(obj))
		}
	}
	for _, cls := range []string{"Ljava/util/HashMap;", "Ljava/util/concurrent/ConcurrentHashMap;"} {
		obj := v.NewObject(cls)
		v.CallVirtual(obj, "<init>", "()V")
		for _, key := range []string{"Aa", "BB"} {
			v.CallVirtual(obj, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", str(key), str(key+"!"))
		}
		for _, tc := range []struct {
			k, val string
			want   bool
		}{{"Aa", "BB!", false}, {"Aa", "Aa!", true}, {"Aa", "Aa!", false}, {"BB", "BB!", true}} {
			got, ex := v.CallVirtual(obj, "remove", "(Ljava/lang/Object;Ljava/lang/Object;)Z", str(tc.k), str(tc.val))
			if ex != nil || got.Bool() != tc.want {
				t.Fatal(cls, tc, ex, got.Bool())
			}
		}
	}
	m := &javaMap{}
	key := v.NewString("key")
	old := v.NewString("old")
	replacement := v.NewString("new")
	m.put(v, key, old)
	const probe = "Ltest/ReentrantEquals;"
	v.RegisterHostClass(probe, "Ljava/lang/Object;")
	v.RegisterNative(probe, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m.put(v, key, replacement)
		return vm.BoolVal(a[0].Ref == old), nil
	})
	if _, ok := m.removeMatching(v, key, v.NewObject(probe), true); ok {
		t.Fatal("removed replacement")
	}
	if got, _ := m.get(v, key); got != replacement {
		t.Fatal("replacement lost")
	}
}

func TestPackedListPositions(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	const cls = "Landroid/widget/ExpandableListView;"
	call := func(name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		value, ex := v.CallStatic(cls, "getPackedPosition"+name, desc, args...)
		if ex != nil {
			t.Fatal(name, ex)
		}
		return value
	}
	group := call("ForGroup", "(I)J", vm.IntVal(9))
	child := call("ForChild", "(II)J", vm.IntVal(9), vm.IntVal(35))
	for _, tc := range []struct {
		p                  vm.Val
		kind, group, child int32
	}{{vm.LongVal(0xffffffff), 2, -1, -1}, {group, 0, 9, -1}, {child, 1, 9, 35}} {
		if call("Group", "(J)I", tc.p).Int() != tc.group || call("Child", "(J)I", tc.p).Int() != tc.child || call("Type", "(J)I", tc.p).Int() != tc.kind {
			t.Fatal(tc)
		}
	}
}
