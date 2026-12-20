package rt

import (
	"cmp"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// Fail promptly on a regression rather than wedging the test in the guest's
// reentrant call. The tests then exercise the real methods once unlocked.
func assertListCallbackUnlocked(t *testing.T, list *vm.Object) bool {
	t.Helper()
	l := list.Data.(*javaList)
	if !l.mu.TryLock() {
		t.Error("guest callback ran with the backing list locked")
		return false
	}
	l.mu.Unlock()
	return true
}

func TestHashSetAddUsesUnlockedEquals(t *testing.T) {
	v, env := newTestAndroidEnv(t)
	set := v.NewObject("Ljava/util/HashSet;")
	v.CallVirtual(set, "<init>", "()V")
	const elementClass = "Ltest/SetElement;"
	v.RegisterHostClass(elementClass, "Ljava/lang/Object;")
	v.RegisterNative(elementClass, "toString", "()Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		t.Error("HashSet.add used toString to compare elements")
		return vm.RefVal(v.NewString("same rendering")), nil
	})
	v.RegisterNative(elementClass, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if !assertListCallbackUnlocked(t, set) {
			return vm.BoolVal(false), nil
		}
		if _, exc := v.CallVirtual(set, "size", "()I"); exc != nil {
			return vm.BoolVal(false), exc
		}
		return vm.BoolVal(self.Data == args[0].Ref.Data), nil
	})
	a, b := v.NewObjectWithData(elementClass, 1), v.NewObjectWithData(elementClass, 2)
	duplicate := v.NewObjectWithData(elementClass, 1)
	for i, item := range []*vm.Object{a, b, duplicate} {
		added, exc := v.CallVirtual(set, "add", "(Ljava/lang/Object;)Z", vm.RefVal(item))
		if exc != nil || added.Bool() != (i != 2) {
			t.Fatalf("add element %d = %v, exception %v", i, added, exc)
		}
	}
	if got := env.ReadJavaList(set); !slices.Equal(got, []*vm.Object{a, b}) {
		t.Fatalf("HashSet items = %v", got)
	}
}

func TestListMutationRevalidatesAfterReentrantEquals(t *testing.T) {
	for _, method := range []string{"remove", "removeAll", "addIfAbsent"} {
		t.Run(method, func(t *testing.T) {
			v, env := newTestAndroidEnv(t)
			const elementClass = "Ltest/ReentrantElement;"
			v.RegisterHostClass(elementClass, "Ljava/lang/Object;")
			existing := v.NewObject(elementClass)
			probe := v.NewString("probe")
			inserted := v.NewString("inserted")
			list := env.NewJavaList([]*vm.Object{existing})
			calls := 0
			v.RegisterNative(elementClass, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				if !assertListCallbackUnlocked(t, list) {
					return vm.BoolVal(false), nil
				}
				calls++
				if calls == 1 {
					if method == "addIfAbsent" {
						_, exc := v.CallVirtual(list, "add", "(Ljava/lang/Object;)Z", vm.RefVal(probe))
						return vm.BoolVal(false), exc
					}
					_, exc := v.CallVirtual(list, "add", "(ILjava/lang/Object;)V", vm.IntVal(0), vm.RefVal(inserted))
					return vm.BoolVal(true), exc
				}
				return vm.BoolVal(method != "addIfAbsent" && args[0].Ref == probe), nil
			})
			want := []*vm.Object{inserted}
			desc, arg := "(Ljava/lang/Object;)Z", probe
			switch method {
			case "removeAll":
				desc, arg = "(Ljava/util/Collection;)Z", env.NewJavaList([]*vm.Object{probe})
			case "addIfAbsent":
				want = []*vm.Object{existing, probe}
			}
			changed, exc := v.CallVirtual(list, method, desc, vm.RefVal(arg))
			if exc != nil || changed.Bool() != (method != "addIfAbsent") {
				t.Fatalf("%s = %v, exception %v", method, changed, exc)
			}
			if got := env.ReadJavaList(list); !slices.Equal(got, want) {
				t.Fatalf("%s overwrote a reentrant change: items = %v, want %v", method, got, want)
			}
		})
	}
}

func TestPriorityQueueRevalidatesAfterReentrantComparator(t *testing.T) {
	v, env := newTestAndroidEnv(t)
	const comparatorClass = "Ltest/PriorityComparator;"
	v.RegisterHostClass(comparatorClass, "Ljava/lang/Object;", "Ljava/util/Comparator;")
	queue := v.NewObject("Ljava/util/PriorityQueue;")
	one, two, three := v.NewString("a"), v.NewString("b"), v.NewString("c")
	modified := false
	v.RegisterNative(comparatorClass, "compare", compareObjectsDesc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if !assertListCallbackUnlocked(t, queue) {
			return vm.IntVal(0), nil
		}
		if !modified {
			modified = true
			v.CallVirtual(queue, "clear", "()V")
			v.CallVirtual(queue, "offer", "(Ljava/lang/Object;)Z", vm.RefVal(three))
		}
		return vm.IntVal(int32(cmp.Compare(v.GoString(args[0].Ref), v.GoString(args[1].Ref)))), nil
	})
	v.CallVirtual(queue, "<init>", "(Ljava/util/Comparator;)V", vm.RefVal(v.NewObject(comparatorClass)))
	v.CallVirtual(queue, "offer", "(Ljava/lang/Object;)Z", vm.RefVal(one))
	v.CallVirtual(queue, "offer", "(Ljava/lang/Object;)Z", vm.RefVal(two))
	if got := env.ReadJavaList(queue); !slices.Equal(got, []*vm.Object{two, three}) {
		t.Fatalf("PriorityQueue lost a reentrant change: %v", got)
	}
}

func TestCollectionsSortPreservesComparatorMutation(t *testing.T) {
	v, env := newTestAndroidEnv(t)
	a, b, c := v.NewString("a"), v.NewString("b"), v.NewString("c")
	list := env.NewJavaList([]*vm.Object{b, a})
	const comparatorClass = "Ltest/SortComparator;"
	v.RegisterHostClass(comparatorClass, "Ljava/lang/Object;", "Ljava/util/Comparator;")
	v.RegisterNative(comparatorClass, "compare", compareObjectsDesc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if assertListCallbackUnlocked(t, list) {
			v.CallVirtual(list, "add", "(Ljava/lang/Object;)Z", vm.RefVal(c))
		}
		return vm.IntVal(int32(cmp.Compare(v.GoString(args[0].Ref), v.GoString(args[1].Ref)))), nil
	})
	_, exc := v.CallStatic("Ljava/util/Collections;", "sort", "(Ljava/util/List;Ljava/util/Comparator;)V", vm.RefVal(list), vm.RefVal(v.NewObject(comparatorClass)))
	if exc == nil || exc.Class.Descriptor != "Ljava/util/ConcurrentModificationException;" {
		t.Fatalf("Collections.sort exception = %v", exc)
	}
	if got := env.ReadJavaList(list); !slices.Equal(got, []*vm.Object{b, a, c}) {
		t.Fatalf("Collections.sort overwrote comparator modification: %v", got)
	}
}
