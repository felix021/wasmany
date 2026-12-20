package rt

import (
	"cmp"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestTreeSetNavigation(t *testing.T) {
	v, env := newTestAndroidEnv(t)
	set := v.NewObject(treeSetClass)
	call := func(self *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		result, exc := v.CallVirtual(self, name, desc, args...)
		if exc != nil {
			t.Fatalf("%s: %s", name, v.FormatException(exc))
		}
		return result
	}
	box := func(n int32) vm.Val { return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(n))) }
	unbox := func(o *vm.Object) int32 { return vm.UnboxValue("I", o).Int() }
	const noArgsObject = "()Ljava/lang/Object;"
	const objectBool = "(Ljava/lang/Object;)Z"
	const objectObject = "(Ljava/lang/Object;)Ljava/lang/Object;"
	call(set, "<init>", "()V")
	if !v.IsAssignableFrom(set.Class, v.ResolveClass(navigableSetClass)) ||
		!v.IsAssignableFrom(set.Class, v.ResolveClass(sortedSetClass)) ||
		!v.IsAssignableFrom(set.Class, v.ResolveClass("Ljava/util/Set;")) ||
		v.IsAssignableFrom(v.ResolveClass("Ljava/util/HashSet;"), v.ResolveClass(navigableSetClass)) {
		t.Fatal("TreeSet and HashSet have incorrect Set interfaces")
	}
	for _, name := range []string{"first", "last"} {
		_, exc := v.CallVirtual(set, name, noArgsObject)
		if exc == nil || exc.Class.Descriptor != "Ljava/util/NoSuchElementException;" {
			t.Fatalf("%s on empty set: %v", name, exc)
		}
	}
	for _, name := range []string{"pollFirst", "pollLast"} {
		if value := call(set, name, noArgsObject); value.Ref != nil {
			t.Fatalf("%s on empty set: %v", name, value)
		}
	}
	for _, value := range []int32{7, 1, 3} {
		if !call(set, "add", objectBool, box(value)).Bool() {
			t.Fatalf("new element %d rejected", value)
		}
	}
	if call(set, "add", objectBool, box(3)).Bool() {
		t.Fatal("added a duplicate")
	}
	for _, tc := range []struct {
		name      string
		key, want int32
	}{{"lower", 3, 1}, {"floor", 3, 3}, {"ceiling", 3, 3}, {"higher", 3, 7},
		{"lower", 6, 3}, {"floor", 6, 3}, {"ceiling", 6, 7}, {"higher", 6, 7}} {
		if got := unbox(call(set, tc.name, objectObject, box(tc.key)).Ref); got != tc.want {
			t.Errorf("%s(%d) = %d, want %d", tc.name, tc.key, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		key  int32
	}{{"lower", 1}, {"floor", 0}, {"ceiling", 8}, {"higher", 7}} {
		if got := call(set, tc.name, objectObject, box(tc.key)); got.Ref != nil {
			t.Errorf("%s(%d) should return null", tc.name, tc.key)
		}
	}
	method := &vm.Method{
		Class: set.Class, Name: "callPollFirst", Descriptor: noArgsObject, ReturnType: "Ljava/lang/Object;",
		Dex: &dex.File{Methods: []dex.MethodID{{Class: navigableSetClass, Name: "pollFirst", Descriptor: noArgsObject}}},
		Code: &dex.CodeItem{RegistersSize: 2, InsSize: 1, Insns: []uint16{
			0x1072, 0, 1, // invoke-interface {v1}, NavigableSet.pollFirst
			0x000c, 0x0011, // move-result-object v0; return-object v0
		}},
	}
	value, exc := v.ExecMethod(method, set, nil)
	if exc != nil || unbox(value.Ref) != 1 {
		t.Fatalf("invoke-interface pollFirst = %v, exception %v", value, exc)
	}
	reverse := call(set, "descendingSet", "()Ljava/util/NavigableSet;").Ref
	if unbox(call(reverse, "first", noArgsObject).Ref) != 7 ||
		unbox(call(reverse, "higher", objectObject, box(7)).Ref) != 3 {
		t.Fatal("descending view did not reverse navigation")
	}
	if got := call(reverse, "pollLast", noArgsObject); unbox(got.Ref) != 3 {
		t.Fatalf("descending pollLast returned %d", unbox(got.Ref))
	}
	call(reverse, "add", objectBool, box(2))
	got := env.ReadJavaList(set)
	if len(got) != 2 || unbox(got[0]) != 2 || unbox(got[1]) != 7 {
		t.Fatalf("backing set did not see the descending view changes: %v", got)
	}

	it := call(set, "descendingIterator", "()Ljava/util/Iterator;").Ref
	if got := unbox(call(it, "next", noArgsObject).Ref); got != 7 {
		t.Fatalf("descending iterator started at %d", got)
	}
	call(it, "remove", "()V")
	if call(set, "contains", objectBool, box(7)).Bool() || unbox(call(it, "next", noArgsObject).Ref) != 2 {
		t.Fatal("iterator.remove did not update the set and iterator")
	}
}

func TestTreeSetComparatorAndCopy(t *testing.T) {
	v, env := newTestAndroidEnv(t)
	const comparatorClass = "Ltest/TreeComparator;"
	const objectBool = "(Ljava/lang/Object;)Z"
	v.RegisterHostClass(comparatorClass, "Ljava/lang/Object;", "Ljava/util/Comparator;")
	set := v.NewObject(treeSetClass)
	var reentries int
	v.RegisterNative(comparatorClass, "compare", compareObjectsDesc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, exc := v.CallVirtual(set, "size", "()I")
		reentries++
		return vm.IntVal(int32(cmp.Compare(len(v.GoString(args[1].Ref)), len(v.GoString(args[0].Ref))))), exc
	})
	comparator := v.NewObject(comparatorClass)
	call := func(self *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		result, exc := v.CallVirtual(self, name, desc, args...)
		if exc != nil {
			t.Fatalf("%s: %s", name, v.FormatException(exc))
		}
		return result
	}
	call(set, "<init>", "(Ljava/util/Comparator;)V", vm.RefVal(comparator))
	values := []*vm.Object{v.NewString("x"), v.NewString("abcd"), v.NewString("ab")}
	list := env.NewJavaList(values)
	if !call(set, "addAll", "(Ljava/util/Collection;)Z", vm.RefVal(list)).Bool() ||
		call(set, "addAll", "(Ljava/util/Collection;)Z", vm.RefVal(list)).Bool() {
		t.Fatal("addAll did not report whether it changed the set")
	}
	if call(set, "add", objectBool, vm.RefVal(v.NewString("xy"))).Bool() ||
		!call(set, "contains", objectBool, vm.RefVal(v.NewString("cd"))).Bool() ||
		!call(set, "remove", objectBool, vm.RefVal(v.NewString("12"))).Bool() {
		t.Fatal("TreeSet did not use comparator equality")
	}
	if reentries == 0 || !slices.Equal(env.ReadJavaList(set), []*vm.Object{values[1], values[0]}) {
		t.Fatal("custom comparator did not order the set")
	}

	// The SortedSet constructor preserves its comparator, including a reversed view.
	reversed := call(set, "descendingSet", "()Ljava/util/NavigableSet;").Ref
	copied := v.NewObject(treeSetClass)
	call(copied, "<init>", "(Ljava/util/SortedSet;)V", vm.RefVal(reversed))
	if !slices.Equal(env.ReadJavaList(copied), []*vm.Object{values[0], values[1]}) {
		t.Fatal("SortedSet constructor lost the source comparator")
	}
	call(copied, "clear", "()V")
	if call(set, "size", "()I").Int() != 2 {
		t.Fatal("SortedSet constructor shared mutable storage")
	}

	bad := v.NewObject(treeSetClass)
	call(bad, "<init>", "()V")
	for _, item := range []struct {
		value vm.Val
		want  string
	}{{vm.NullVal(), "Ljava/lang/NullPointerException;"}, {vm.RefVal(v.NewObject("Ljava/lang/Object;")), "Ljava/lang/ClassCastException;"}} {
		_, exc := v.CallVirtual(bad, "add", objectBool, item.value)
		if exc == nil || exc.Class.Descriptor != item.want {
			t.Fatalf("add(%v) returned %v, want %s", item.value, exc, item.want)
		}
	}
}

func BenchmarkTreeSetContains(b *testing.B) {
	v := vm.New()
	b.Cleanup(v.Close)
	NewEnv(v, NewVFS(""))
	for _, n := range []int{64, 4096} {
		b.Run(map[int]string{64: "64", 4096: "4096"}[n], func(b *testing.B) {
			set := v.NewObject(treeSetClass)
			v.CallVirtual(set, "<init>", "()V")
			keys := make([]vm.Val, n)
			for i := range keys {
				keys[i] = vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(i))))
				if _, exc := v.CallVirtual(set, "add", "(Ljava/lang/Object;)Z", keys[i]); exc != nil {
					b.Fatalf("add: %s", v.FormatException(exc))
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, exc := v.CallVirtual(set, "contains", "(Ljava/lang/Object;)Z", keys[i%n])
				if exc != nil || !result.Bool() {
					b.Fatal("missing key")
				}
			}
		})
	}
}
