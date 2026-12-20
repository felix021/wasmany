package rt

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestConcurrentSkipListSetCollectionDispatch(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	set := v.NewObject(concurrentSkipListSetClass)
	file := &dex.File{Methods: []dex.MethodID{{Class: concurrentSkipListSetClass, Name: "<init>", Descriptor: "()V"}}}
	ctor := &vm.Method{
		Class: set.Class, Name: "constructSkipListSet", Descriptor: "()V", ReturnType: "V", Dex: file,
		Code: &dex.CodeItem{RegistersSize: 1, InsSize: 1, Insns: []uint16{
			0x1070, 0, 0, // invoke-direct {v0}, ConcurrentSkipListSet.<init>
			0x000e, // return-void
		}},
	}
	if _, exc := v.ExecMethod(ctor, set, nil); exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	empty := func(want bool) {
		t.Helper()
		value, exc := callCollectionInterface(v, set, "isEmpty", "()Z")
		if exc != nil || value.Bool() != want {
			t.Fatalf("Collection.isEmpty = %v, exception %v, want %t", value, exc, want)
		}
	}
	empty(true)
	uncomparable := vm.RefVal(v.NewObject("Ljava/lang/Object;"))
	for _, method := range []string{"contains", "remove"} {
		if result, exc := callCollectionInterface(v, set, method, "(Ljava/lang/Object;)Z", uncomparable); exc != nil || result.Bool() {
			t.Fatalf("%s on empty set = %v, exception %v", method, result, exc)
		}
	}
	for i, word := range []string{"c", "a", "b", "a"} {
		value, exc := callCollectionInterface(v, set, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString(word)))
		if exc != nil || value.Bool() != (i != 3) {
			t.Fatalf("Collection.add(%q) = %v, exception %v", word, value, exc)
		}
	}
	empty(false)
	if !v.IsAssignableFrom(set.Class, v.ResolveClass(navigableSetClass)) {
		t.Fatal("ConcurrentSkipListSet does not implement NavigableSet")
	}
	items := e.ReadJavaList(set)
	got := make([]string, len(items))
	for i, item := range items {
		got[i] = v.GoString(item)
	}
	if !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("set items = %v", got)
	}
}

func TestConcurrentSkipListSetConstructorsAndIteration(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	call := func(self *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		value, exc := v.CallVirtual(self, name, desc, args...)
		if exc != nil {
			t.Fatalf("%s%s: %s", name, desc, v.FormatException(exc))
		}
		return value
	}
	const comparatorClass = "Ltest/SkipListComparator;"
	v.RegisterHostClass(comparatorClass, "Ljava/lang/Object;", "Ljava/util/Comparator;")
	v.RegisterNative(comparatorClass, "compare", compareObjectsDesc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(strings.Compare(strings.ToLower(v.GoString(args[1].Ref)), strings.ToLower(v.GoString(args[0].Ref))))), nil
	})
	const elementMethod = "(Ljava/lang/Object;)Z"
	const resultObject = "()Ljava/lang/Object;"
	const iteratorMethod = "()Ljava/util/Iterator;"
	a, b, c := v.NewString("a"), v.NewString("b"), v.NewString("c")
	set := v.NewObject(concurrentSkipListSetClass)
	call(set, "<init>", "(Ljava/util/Comparator;)V", vm.RefVal(v.NewObject(comparatorClass)))
	for _, item := range []*vm.Object{a, b, c} {
		call(set, "add", elementMethod, vm.RefVal(item))
	}
	if call(set, "add", elementMethod, vm.RefVal(v.NewString("A"))).Bool() {
		t.Fatal("custom comparator did not suppress a duplicate")
	}
	if got := call(set, "first", resultObject).Ref; got != c {
		t.Fatalf("custom comparator first = %v, want %v", got, c)
	}
	for _, tc := range []struct{ name, desc string }{
		{"add", elementMethod}, {"contains", elementMethod}, {"remove", elementMethod},
		{"lower", "(Ljava/lang/Object;)Ljava/lang/Object;"},
	} {
		if _, exc := v.CallVirtual(set, tc.name, tc.desc, vm.NullVal()); exc == nil || exc.Class.Descriptor != "Ljava/lang/NullPointerException;" {
			t.Fatalf("%s(null) returned %v", tc.name, exc)
		}
	}

	copySet := v.NewObject(concurrentSkipListSetClass)
	call(copySet, "<init>", "(Ljava/util/SortedSet;)V", vm.RefVal(set))
	if got := e.ReadJavaList(copySet); !slices.Equal(got, []*vm.Object{c, b, a}) {
		t.Fatalf("sorted set copy lost comparator: %v", got)
	}
	natural := v.NewObject(concurrentSkipListSetClass)
	call(natural, "<init>", "(Ljava/util/Collection;)V", vm.RefVal(set))
	if got := e.ReadJavaList(natural); !slices.Equal(got, []*vm.Object{a, b, c}) {
		t.Fatalf("collection copy did not use natural order: %v", got)
	}
	view := call(set, "descendingSet", "()Ljava/util/NavigableSet;").Ref
	it := call(view, "iterator", iteratorMethod).Ref
	if got := call(it, "next", resultObject).Ref; got != a {
		t.Fatalf("descending view starts at %v, want %v", got, a)
	}
	call(set, "add", elementMethod, vm.RefVal(v.NewString("d")))
	call(it, "remove", "()V")
	if call(set, "contains", elementMethod, vm.RefVal(a)).Bool() {
		t.Fatal("iterator.remove did not remove from the backing set")
	}
	if got := call(it, "next", resultObject).Ref; got != b {
		t.Fatalf("iterator did not survive set mutation: %v", got)
	}
	if got := call(view, "pollLast", resultObject); v.GoString(got.Ref) != "d" {
		t.Fatalf("descending view did not see backing set mutation: %v", got)
	}
}

func TestConcurrentSkipListSetConcurrentAdd(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	set := v.NewObject(concurrentSkipListSetClass)
	v.CallVirtual(set, "<init>", "()V")
	values := make([]vm.Val, 64)
	for i := range values {
		values[i] = vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(i))))
	}
	v.CallVirtual(set, "add", "(Ljava/lang/Object;)Z", values[0])
	var writers sync.WaitGroup
	for range 4 {
		writers.Add(1)
		go func() {
			defer writers.Done()
			for i := len(values) - 1; i >= 0; i-- {
				if _, exc := v.CallVirtual(set, "add", "(Ljava/lang/Object;)Z", values[i]); exc != nil {
					t.Error(v.FormatException(exc))
				}
			}
		}()
	}
	writers.Wait()
	items := e.ReadJavaList(set)
	if len(items) != len(values) {
		t.Fatalf("set size = %d, want %d", len(items), len(values))
	}
	for i, item := range items {
		if item != values[i].Ref {
			t.Fatalf("set item %d = %v, want %v", i, item, values[i].Ref)
		}
	}
}
