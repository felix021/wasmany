package harmony

import "testing"

func TestImageNDKQueueEvictionDoesNotCorruptInFlight(t *testing.T) {
	rt := &Runtime{}
	rec := &arkImageReceiver{
		rt:       rt,
		capacity: 2,
	}
	f1 := &arkImageFrame{receiver: rec, rt: rt, charged: 16, data: make([]byte, 16), acquired: true}
	rec.inFlight = 1
	rt.nativeBytes = 32
	fQueued := &arkImageFrame{receiver: rec, rt: rt, charged: 16, data: make([]byte, 16), acquired: false}
	rec.queue = []*arkImageFrame{fQueued}

	// Evicting an unacquired queued frame must NOT decrement rec.inFlight.
	fQueued.releaseStorage()
	if rec.inFlight != 1 {
		t.Fatalf("evicting queued frame corrupted inFlight: got %d, want 1", rec.inFlight)
	}
	if rt.nativeBytes != 16 {
		t.Fatalf("nativeBytes = %d, want 16", rt.nativeBytes)
	}

	// Releasing the acquired frame must decrement inFlight once (idempotent).
	f1.releaseStorage()
	f1.releaseStorage()
	if rec.inFlight != 0 || rt.nativeBytes != 0 {
		t.Fatalf("after releasing acquired frame: inFlight=%d nativeBytes=%d", rec.inFlight, rt.nativeBytes)
	}
}

func TestVSyncDuplicateTimestampRearms(t *testing.T) {
	rt := &Runtime{}
	notifyCount := 0
	rt.SetVSyncNotifier(func() { notifyCount++ })
	rt.nativeVSync.pending = append(rt.nativeVSync.pending, nativeVSyncRequest{})
	rt.nativeVSync.timestamped = true
	rt.nativeVSync.lastNS = 100_000_000 // 100ms
	rt.nativeVSync.armed = true

	// Delivering a duplicate/non-monotonic timestamp must clear armed and re-notify.
	if rt.TickVSync(100.0) {
		t.Fatal("expected duplicate timestamp to return false")
	}
	if notifyCount == 0 || !rt.nativeVSync.armed {
		t.Fatalf("VSync did not re-arm on duplicate timestamp: notifyCount=%d armed=%v", notifyCount, rt.nativeVSync.armed)
	}
}
