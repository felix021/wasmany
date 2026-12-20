package elfjni

import "testing"

func TestNativeKeyQueueMetadata(t *testing.T) {
	r, call := pthreadRuntime(t)
	out := r.Mem.Calloc(1, 8)
	r.Env.DispatchKeyWithMeta(0, 29, 0x41, 3)
	r.Env.DispatchKey(1, 29)
	for action := range 2 {
		if call("AInputQueue_getEvent", 1, out) != 0 {
			t.Fatal("missing key")
		}
		h := r.Mem.Read64(out)
		want := map[string]uint64{"AInputEvent_getType": 1, "AInputEvent_getSource": 0x101, "AKeyEvent_getKeyCode": 29, "AKeyEvent_getAction": uint64(action), "AKeyEvent_getRepeatCount": 0, "AKeyEvent_getMetaState": 0}
		if action == 0 {
			want["AKeyEvent_getRepeatCount"] = 3
			want["AKeyEvent_getMetaState"] = 0x41
		}
		for name, value := range want {
			if got := call(name, h); got != value {
				t.Errorf("%s = %d, want %d", name, got, value)
			}
		}
		if call("AKeyEvent_getEventTime", h) == 0 {
			t.Fatal("missing timestamp")
		}
		call("AInputQueue_finishEvent", 1, h, 1)
		if call("AKeyEvent_getKeyCode", h) != 0 {
			t.Fatal("finished key was retained")
		}
	}
	if call("AInputQueue_hasEvents", 1) != 0 {
		t.Fatal("duplicate key")
	}
}
