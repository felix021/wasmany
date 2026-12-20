package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestSparseIntArrayIndexedAccess(t *testing.T) {
	v := vm.New()
	_ = NewEnv(v, NewVFS(t.TempDir()))
	obj := v.NewObject("Landroid/util/SparseIntArray;")
	call := func(name, descriptor string, ints ...int32) int32 {
		t.Helper()
		args := make([]vm.Val, len(ints))
		for i, n := range ints {
			args[i] = vm.IntVal(n)
		}
		value, ex := v.CallVirtual(obj, name, descriptor, args...)
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return value.Int()
	}
	call("<init>", "(I)V", 32)
	call("append", "(II)V", 9, 27)
	call("append", "(II)V", -5, 19)
	call("put", "(II)V", 2, 0)
	call("put", "(II)V", 9, 28)
	for i, pair := range [][2]int32{{-5, 19}, {2, 0}, {9, 28}} {
		if key, value := call("keyAt", "(I)I", int32(i)), call("valueAt", "(I)I", int32(i)); key != pair[0] || value != pair[1] {
			t.Fatalf("entry %d = (%d,%d), want %v", i, key, value, pair)
		}
	}
	if got := call("get", "(II)I", 2, 17); got != 0 {
		t.Fatalf("stored zero returned %d", got)
	}
	call("delete", "(I)V", -5)
	if got := call("indexOfKey", "(I)I", 9); got != 1 {
		t.Fatalf("index after deletion = %d", got)
	}
	if got := call("get", "(II)I", -5, 17); got != 17 {
		t.Fatalf("deleted key returned %d", got)
	}
	call("clear", "()V")
	if got := call("size", "()I"); got != 0 {
		t.Fatalf("size after clear = %d", got)
	}
	for i := int32(0); i < 4096; i++ {
		call("put", "(II)V", 2*i, i)
	}

	index := vm.IntVal(2023)
	allocations := testing.AllocsPerRun(50, func() {
		value, ex := v.CallVirtual(obj, "keyAt", "(I)I", index)
		if ex != nil || value.Int() != 4046 {
			t.Fatal("the cached key is missing")
		}
	})
	// Use a keyed lookup to account for the VM's call allocations. Indexed
	// access must not allocate a copy of the keys in addition to those.
	key := vm.IntVal(4046)
	keyedAllocations := testing.AllocsPerRun(50, func() {
		value, ex := v.CallVirtual(obj, "get", "(I)I", key)
		if ex != nil || value.Int() != 2023 {
			t.Fatal("the cached value is missing")
		}
	})
	if allocations > keyedAllocations {
		t.Fatalf("indexed access allocates %.1f times versus %.1f for keyed access", allocations, keyedAllocations)
	}
}
