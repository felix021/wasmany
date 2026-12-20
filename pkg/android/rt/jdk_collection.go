package rt

import "github.com/felix021/wasmany/pkg/android/vm"

func removeCollectionIf(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
	predicate := args[0].Ref
	if predicate == nil {
		return vm.BoolVal(false), v.NewThrowable("Ljava/lang/NullPointerException;", "Collection.removeIf predicate")
	}
	test := func(item *vm.Object) (vm.Val, *vm.Object) {
		return v.CallVirtual(predicate, "test", "(Ljava/lang/Object;)Z", vm.RefVal(item))
	}
	// The host list iterator is a snapshot. Leave its backing list intact if
	// the predicate throws, and detect changes made during a predicate call.
	if list, ok := self.Data.(*javaList); ok && list != nil {
		items := list.snapshotItems()
		kept := make([]*vm.Object, 0, len(items))
		for _, item := range items {
			remove, exc := test(item)
			if exc != nil {
				return vm.BoolVal(false), exc
			}
			if !remove.Bool() {
				kept = append(kept, item)
			}
		}
		if !list.lockUnchangedItems(items) {
			return vm.BoolVal(false), v.NewThrowable("Ljava/util/ConcurrentModificationException;", "collection changed during removeIf")
		}
		defer list.mu.Unlock()
		if len(kept) == len(items) {
			return vm.BoolVal(false), nil
		}
		list.items = kept
		return vm.BoolVal(true), nil
	}

	iterator, exc := v.CallVirtual(self, "iterator", "()Ljava/util/Iterator;")
	if exc != nil {
		return vm.BoolVal(false), exc
	}
	changed := false
	for {
		more, exc := v.CallVirtual(iterator.Ref, "hasNext", "()Z")
		if exc != nil || !more.Bool() {
			return vm.BoolVal(changed), exc
		}
		item, exc := v.CallVirtual(iterator.Ref, "next", "()Ljava/lang/Object;")
		if exc != nil {
			return vm.BoolVal(false), exc
		}
		remove, exc := test(item.Ref)
		if exc != nil {
			return vm.BoolVal(false), exc
		}
		if remove.Bool() {
			if _, exc := v.CallVirtual(iterator.Ref, "remove", "()V"); exc != nil {
				return vm.BoolVal(false), exc
			}
			changed = true
		}
	}
}
