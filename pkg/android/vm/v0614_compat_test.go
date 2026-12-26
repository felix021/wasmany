package vm

import (
	"sync"
	"testing"
)

func TestTryLockGILContentionAndReentrancy(t *testing.T) {
	v := New()
	defer v.Close()
	if !v.TryLockGIL() {
		t.Fatal("expected uncontended TryLockGIL to succeed")
	}
	if !v.TryLockGIL() {
		t.Fatal("expected reentrant TryLockGIL on owner goroutine to succeed")
	}
	if v.gilDepth != 2 {
		t.Fatalf("gilDepth = %d, want 2", v.gilDepth)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if v.TryLockGIL() {
			v.UnlockGIL()
			t.Error("expected TryLockGIL on contending goroutine to return false")
		}
	}()
	wg.Wait()

	v.UnlockGIL()
	v.UnlockGIL()

	wg.Add(1)
	go func() {
		defer wg.Done()
		if !v.TryLockGIL() {
			t.Error("expected TryLockGIL to succeed after owner released GIL")
			return
		}
		v.UnlockGIL()
	}()
	wg.Wait()
}

func TestHostCallDepthGuardConvertsDeepRecursionToStackOverflowError(t *testing.T) {
	v := New()
	defer v.Close()
	v.RegisterHostClass("Ljava/lang/Object;", "")
	v.RegisterHostClass("Ljava/lang/Throwable;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/Error;", "Ljava/lang/Throwable;")
	v.RegisterHostClass("Ljava/lang/VirtualMachineError;", "Ljava/lang/Error;")
	v.RegisterHostClass("Ljava/lang/StackOverflowError;", "Ljava/lang/VirtualMachineError;")
	v.RegisterHostClass("Lsample/MutualRecurse;", "Ljava/lang/Object;")

	var reached int32
	v.RegisterNative("Lsample/MutualRecurse;", "recurse", "()V", func(vmInst *VM, _ *Object, _ []Val) (Val, *Object) {
		reached++
		return vmInst.CallStatic("Lsample/MutualRecurse;", "recurse", "()V")
	})

	v.LockGIL()
	defer v.UnlockGIL()
	_, exc := v.CallStatic("Lsample/MutualRecurse;", "recurse", "()V")
	if exc == nil {
		t.Fatal("expected StackOverflowError from unbounded host-frame recursion")
	}
	if exc.Class == nil || exc.Class.Descriptor != "Ljava/lang/StackOverflowError;" {
		t.Fatalf("got exception %v, want Ljava/lang/StackOverflowError;", exc.Class)
	}
	if reached != maxHostCallDepth() {
		t.Fatalf("reached depth %d, want %d", reached, maxHostCallDepth())
	}
	if v.hostCallDepth != 0 {
		t.Fatalf("hostCallDepth leaked after unwind: %d", v.hostCallDepth)
	}
}
