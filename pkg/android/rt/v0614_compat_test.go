package rt

import (
	"fmt"
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestConcurrentAndroidClipboardLeafLock(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		id := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				e.SetClipboard(fmt.Sprintf("clip-%d-%d", id, i))
			}
		}()
	}
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = e.GetClipboard()
			}
		}()
	}
	wg.Wait()
	e.SetClipboard("final-ssh-key")
	if got := e.GetClipboard(); got != "final-ssh-key" {
		t.Fatalf("GetClipboard() = %q, want %q", got, "final-ssh-key")
	}
}

func TestLinkedHashMapSubclassOverridingEntrySetDoesNotRecurseOnSizeOrIsEmpty(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	v.LockGIL()
	defer v.UnlockGIL()

	subDesc := "Lsample/CustomLinkedMap;"
	v.RegisterHostClass(subDesc, "Ljava/util/LinkedHashMap;")
	entrySetCalls := 0
	superES := v.LookupVirtual(v.ResolveClass("Ljava/util/LinkedHashMap;"), "entrySet", "()Ljava/util/Set;")
	v.RegisterNative(subDesc, "entrySet", "()Ljava/util/Set;", func(vmInst *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		entrySetCalls++
		if entrySetCalls > 8 {
			t.Fatal("unbounded mutual recursion between LinkedHashMap.isEmpty/size and overridden entrySet()")
		}
		emptyVal, exc := vmInst.CallVirtual(self, "isEmpty", "()Z")
		if exc != nil {
			return vm.NullVal(), exc
		}
		if emptyVal.Bool() {
			return vmInst.CallStatic("Ljava/util/Collections;", "emptySet", "()Ljava/util/Set;")
		}
		return vmInst.ExecMethod(superES, self, nil)
	})

	inst := v.NewObject(subDesc)
	initM := v.LookupDirectOrStatic("Ljava/util/LinkedHashMap;", "<init>", "()V")
	if _, exc := v.ExecMethod(initM, inst, nil); exc != nil {
		t.Fatalf("LinkedHashMap.<init> threw %v", v.FormatException(exc))
	}

	emptyRes, exc := v.CallVirtual(inst, "isEmpty", "()Z")
	if exc != nil {
		t.Fatalf("isEmpty() threw %v", v.FormatException(exc))
	}
	if !emptyRes.Bool() {
		t.Fatal("expected empty CustomLinkedMap.isEmpty() == true")
	}
	if entrySetCalls != 0 {
		t.Fatalf("LinkedHashMap.isEmpty() must read backing host map directly without calling overridden entrySet(), got %d calls", entrySetCalls)
	}

	k := vm.RefVal(v.NewString("alpha"))
	val := vm.RefVal(v.NewString("one"))
	if _, exc := v.CallVirtual(inst, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", k, val); exc != nil {
		t.Fatalf("put() threw %v", v.FormatException(exc))
	}
	szRes, exc := v.CallVirtual(inst, "size", "()I")
	if exc != nil || szRes.Int() != 1 {
		t.Fatalf("size() = %d (exc=%v), want 1", szRes.Int(), v.FormatException(exc))
	}
	esRes, exc := v.CallVirtual(inst, "entrySet", "()Ljava/util/Set;")
	if exc != nil || esRes.Ref == nil {
		t.Fatalf("entrySet() failed: ref=%v exc=%v", esRes.Ref, v.FormatException(exc))
	}
	if entrySetCalls != 1 {
		t.Fatalf("entrySetCalls = %d, want 1", entrySetCalls)
	}
}
