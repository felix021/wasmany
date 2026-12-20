package rt

import (
	"cmp"
	"slices"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type sparseIntEntry struct{ key, value int32 }

type sparseIntArray struct {
	entries []sparseIntEntry
}

func sparseIntData(obj *vm.Object) *sparseIntArray {
	array, _ := obj.Data.(*sparseIntArray)
	if array == nil {
		array = &sparseIntArray{}
		obj.Data = array
	}
	return array
}

func (a *sparseIntArray) index(key int32) (int, bool) {
	return slices.BinarySearchFunc(a.entries, key, func(entry sparseIntEntry, key int32) int {
		return cmp.Compare(entry.key, key)
	})
}

func (a *sparseIntArray) put(key, value int32) {
	entry := sparseIntEntry{key, value}
	if len(a.entries) == 0 || a.entries[len(a.entries)-1].key < key {
		a.entries = append(a.entries, entry)
		return
	}
	index, exists := a.index(key)
	if exists {
		a.entries[index] = entry
		return
	}
	a.entries = slices.Insert(a.entries, index, entry)
}

func registerSparseIntArray(v *vm.VM) {
	const class = "Landroid/util/SparseIntArray;"
	v.RegisterHostClass(class, "Ljava/lang/Object;")
	v.RegisterNative(class, "<init>", "", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &sparseIntArray{}
		return vm.NullVal(), nil
	})
	put := func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sparseIntData(self).put(args[0].Int(), args[1].Int())
		return vm.NullVal(), nil
	}
	v.RegisterNative(class, "put", "(II)V", put)
	v.RegisterNative(class, "append", "(II)V", put)
	for _, descriptor := range []string{"(I)I", "(II)I"} {
		v.RegisterNative(class, "get", descriptor, func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			array := sparseIntData(self)
			if index, exists := array.index(args[0].Int()); exists {
				return vm.IntVal(array.entries[index].value), nil
			}
			if len(args) == 2 {
				return args[1], nil
			}
			return vm.IntVal(0), nil
		})
	}
	v.RegisterNative(class, "size", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(sparseIntData(self).entries))), nil
	})
	v.RegisterNative(class, "clear", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		array := sparseIntData(self)
		array.entries = array.entries[:0]
		return vm.NullVal(), nil
	})
	v.RegisterNative(class, "delete", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		array := sparseIntData(self)
		if index, exists := array.index(args[0].Int()); exists {
			array.entries = slices.Delete(array.entries, index, index+1)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(class, "indexOfKey", "(I)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if index, exists := sparseIntData(self).index(args[0].Int()); exists {
			return vm.IntVal(int32(index)), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative(class, "keyAt", "(I)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		entries := sparseIntData(self).entries
		index := int(args[0].Int())
		if index < 0 || index >= len(entries) {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(entries[index].key), nil
	})
	v.RegisterNative(class, "valueAt", "(I)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		entries := sparseIntData(self).entries
		index := int(args[0].Int())
		if index < 0 || index >= len(entries) {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(entries[index].value), nil
	})
}
