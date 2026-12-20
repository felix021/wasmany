package rt

import (
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestReferenceQueue(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	defer v.Close()
	owner := v.NewObject("Ljava/lang/ref/ReferenceQueue;")
	ref := v.NewObject("Ljava/lang/ref/WeakReference;")
	v.CallVirtual(ref, "<init>", "(Ljava/lang/Object;Ljava/lang/ref/ReferenceQueue;)V", vm.RefVal(v.NewObject("Ljava/lang/Object;")), vm.RefVal(owner))
	v.LockGIL()
	start := time.Now()
	r, exc := v.CallVirtual(owner, "remove", "(J)Ljava/lang/ref/Reference;", vm.LongVal(8))
	v.UnlockGIL()
	if exc != nil || r.Ref != nil || time.Since(start) < 8*time.Millisecond {
		t.Fatal("timed remove did not wait")
	}
	ready := make(chan struct{})
	done := make(chan vm.Val, 1)
	go func() {
		v.LockGIL()
		close(ready)
		val, _ := v.CallVirtual(owner, "remove", "()Ljava/lang/ref/Reference;")
		v.UnlockGIL()
		done <- val
	}()
	<-ready
	v.LockGIL()
	first, _ := v.CallVirtual(ref, "enqueue", "()Z")
	second, _ := v.CallVirtual(ref, "enqueue", "()Z")
	queued, _ := v.CallVirtual(ref, "isEnqueued", "()Z")
	v.UnlockGIL()
	if !first.Bool() || second.Bool() || !queued.Bool() {
		t.Fatal("duplicate or missing enqueue")
	}
	select {
	case val := <-done:
		if val.Ref != ref {
			t.Fatal("wrong reference")
		}
	case <-time.After(time.Second):
		t.Fatal("waiter not notified")
	}
	v.LockGIL()
	defer v.UnlockGIL()
	queued, _ = v.CallVirtual(ref, "isEnqueued", "()Z")
	if queued.Bool() {
		t.Fatal("still queued")
	}
	v.Close()
	if _, exc = v.CallVirtual(owner, "remove", "(J)Ljava/lang/ref/Reference;", vm.LongVal(0)); exc == nil {
		t.Fatal("closed VM waited on reference queue")
	}
}
