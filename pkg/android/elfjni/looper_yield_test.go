package elfjni

import "testing"

func TestLooperYield(t *testing.T) {
	r, call := pthreadRuntime(t)
	yields := 0
	r.YieldLooper = func() { yields++ }
	looper := call("ALooper_prepare", 0)
	poll := func(name string, timeout uint64, want int32, count int) {
		t.Helper()
		rc := int32(call(name, timeout, 0, 0, 0))
		if rc != want || yields != count {
			t.Fatalf("%s(%d) returned %d, yields %d, want %d, %d", name, timeout, rc, yields, want, count)
		}
	}
	poll("ALooper_pollOnce", 1, -3, 0)
	r.MarkBooted()
	poll("ALooper_pollOnce", 0, -3, 0)
	poll("ALooper_pollOnce", 1, -3, 1)
	call("ALooper_wake", looper)
	poll("ALooper_pollAll", ^uint64(0), -1, 2)
	call("ALooper_wake", looper)
	poll("ALooper_pollOnce", 0, -1, 2)
	poll("ALooper_pollOnce", 0, -3, 2)
}

func TestLooperWakeTargetsOneThread(t *testing.T) {
	r, call := pthreadRuntime(t)
	main := call("ALooper_prepare", 0)
	tid := r.CPU.ThreadID
	r.CPU.ThreadID++
	other := call("ALooper_prepare", 0)
	call("ALooper_wake", main)
	if rc := int32(call("ALooper_pollOnce", 1, 0, 0, 0)); rc != -3 {
		t.Fatalf("thread %x consumed wake for %x: %d", other, main, rc)
	}
	r.CPU.ThreadID = tid
	if rc := int32(call("ALooper_pollOnce", 5, 0, 0, 0)); rc != -1 {
		t.Fatalf("lost targeted wake: %d", rc)
	}
}
