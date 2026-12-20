package elfjni

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

func pthreadRuntime(t *testing.T) (*Runtime, func(string, ...uint64) uint64) {
	t.Helper()
	v := vm.New()
	r := New(v, rt.NewEnv(v, rt.NewVFS("")))
	t.Cleanup(r.Close)
	return r, func(name string, args ...uint64) uint64 {
		t.Helper()
		if r.symTramp[name] == 0 {
			t.Fatalf("missing %s", name)
		}
		result, err := r.CPU.Call(r.symTramp[name], args...)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
}

func TestPthreadJoinReclaimsResources(t *testing.T) {
	r, call := pthreadRuntime(t)
	out := r.Mem.Calloc(1, 16)
	var first uint64
	start := r.allocTrap("worker", func(c *arm64.CPU) error {
		ts := r.threadOf(c)
		if first == 0 {
			first = ts.stackBase
		} else if first != ts.stackBase {
			t.Errorf("stack not reused: %x vs %x", first, ts.stackBase)
		}
		if r.Mem.Read64(c.TLSAddr+128) != 0 {
			t.Error("stale TLS")
		}
		r.Mem.Write64(c.TLSAddr+128, 123)
		c.X[0]++
		return nil
	})
	for i := uint64(0); i < 64; i++ {
		if rc := call("pthread_create", out, 0, start, i); rc != 0 {
			t.Fatal(rc)
		}
		tid := r.Mem.Read64(out)
		ts := r.threads[tid]
		tls := ts.cpu.TLSAddr - 0x100
		if rc := call("pthread_join", tid, out+8); rc != 0 || r.Mem.Read64(out+8) != i+1 {
			t.Fatal("join", rc)
		}
		if r.threads[tid] != nil || r.Mem.IsAlloc(tls) || r.Mem.IsAlloc(ts.errnoAddr) {
			t.Fatal("joined thread retained")
		}
		if call("pthread_join", tid, 0) != 3 {
			t.Fatal("second join should report ESRCH")
		}
	}
	if call("pthread_join", 1000, 0) != 35 {
		t.Error("self join should report EDEADLK")
	}
}

func TestPthreadDetachedStack(t *testing.T) {
	r, call := pthreadRuntime(t)
	attr := r.Mem.Malloc(64)
	out := attr + 56
	r.Mem.Write64(attr+8, 123)
	call("pthread_attr_init", attr)
	if r.Mem.Read64(attr+8) != 0 || call("pthread_attr_setstacksize", attr, 1024) != 22 {
		t.Fatal("invalid attributes")
	}
	if call("pthread_attr_setstacksize", attr, 128<<10) != 0 || call("pthread_attr_setdetachstate", attr, 1) != 0 {
		t.Fatal("set attributes")
	}
	wait := make(chan struct{})
	start := r.allocTrap("worker", func(c *arm64.CPU) error { <-wait; return nil })
	if call("pthread_create", out, attr, start, 0) != 0 {
		t.Fatal("create")
	}
	tid := r.Mem.Read64(out)
	ts := r.threads[tid]
	if ts.stackSize != 128<<10 || call("pthread_join", tid, 0) != 22 || call("pthread_detach", tid) != 22 {
		t.Error("detached attributes ignored")
	}
	close(wait)
	select {
	case <-ts.doneCh:
	case <-time.After(time.Second):
		t.Fatal("worker stuck")
	}
	r.thMu.Lock()
	defer r.thMu.Unlock()
	if r.threads[tid] != nil {
		t.Error("detached thread retained")
	}
}

func TestPthreadLateDetachAndCallerStack(t *testing.T) {
	r, call := pthreadRuntime(t)
	attr := r.Mem.Calloc(1, 64)
	out := attr + 56
	stack := r.Mem.Malloc(65536)
	replacement := r.Mem.Calloc(1, 4096)
	call("pthread_attr_init", attr)
	if call("pthread_attr_setstack", attr, stack, 65536) != 0 {
		t.Fatal("setstack")
	}
	var owned uint64
	start := r.allocTrap("worker", func(c *arm64.CPU) error {
		if c.SP < stack || c.SP >= stack+65536 {
			t.Error("unexpected stack pointer")
		}
		owned = c.TLSAddr - 0x100
		c.TLSAddr = replacement + 0x100
		return nil
	})
	if call("pthread_create", out, attr, start, 0) != 0 {
		t.Fatal("create")
	}
	tid := r.Mem.Read64(out)
	ts := r.threads[tid]
	<-ts.doneCh
	if call("pthread_detach", tid) != 0 || r.threads[tid] != nil || r.Mem.IsAlloc(owned) || !r.Mem.IsAlloc(stack) || !r.Mem.IsAlloc(replacement) {
		t.Fatal("incorrect resource ownership after detach")
	}
}

func TestPthreadKeyDestructors(t *testing.T) {
	r, call := pthreadRuntime(t)
	out := r.Mem.Calloc(1, 32)
	var order []uint64
	var key uint64
	dtor := r.allocTrap("destructor", func(c *arm64.CPU) error {
		order = append(order, c.X[0])
		if c.X[0] == 9 {
			if got, err := c.Call(r.symTramp["pthread_getspecific"], key); err != nil || got != 0 {
				t.Error("key not cleared before destructor")
			}
			if _, err := c.Call(r.symTramp["pthread_setspecific"], key, 9); err != nil {
				t.Error(err)
			}
		}
		return nil
	})
	if call("pthread_key_create", out, dtor) != 0 {
		t.Fatal("create key")
	}
	key = uint64(r.Mem.Read32(out))
	start := r.allocTrap("worker", func(c *arm64.CPU) error {
		for _, v := range []uint64{1, 2} {
			if _, err := c.Call(r.symTramp["__cxa_thread_atexit_impl"], dtor, v, 0); err != nil {
				return err
			}
		}
		_, err := c.Call(r.symTramp["pthread_setspecific"], key, 9)
		return err
	})
	if call("pthread_create", out+8, 0, start, 0) != 0 || call("pthread_join", r.Mem.Read64(out+8), 0) != 0 {
		t.Fatal("create/join")
	}
	if len(order) != 6 || order[0] != 2 || order[1] != 1 || order[5] != 9 {
		t.Fatalf("destructors %v", order)
	}
	if call("pthread_setspecific", key, 42) != 0 || call("pthread_key_delete", key) != 0 || call("pthread_getspecific", key) != 0 {
		t.Fatal("deleted key still readable")
	}
}

func TestPthreadNDK(t *testing.T) {
	path := os.Getenv("WASMANY_PTHREAD_SO")
	if path == "" {
		t.Skip("set WASMANY_PTHREAD_SO to the NDK build of mobile/tests/pthread/worker.c")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := pthreadRuntime(t)
	if err = r.LoadLibrary("worker", data); err != nil {
		t.Fatal(err)
	}
	entry := r.ExportSyms["exercise_threads"]
	if entry == 0 {
		t.Fatal("missing exercise_threads")
	}
	if rc, err := r.CPU.Call(entry); err != nil || rc != 0 {
		t.Fatalf("exercise_threads failure %d: %v", rc, err)
	}
	if len(r.threads) != 1 {
		t.Fatalf("retained %d threads", len(r.threads)-1)
	}
}

func TestPthreadPollShutdown(t *testing.T) {
	r, call := pthreadRuntime(t)
	ep := call("epoll_create1", 0)
	fd := call("eventfd", 1, 0)
	event := r.Mem.Calloc(1, 16)
	r.Mem.Write32(event, 1)
	r.Mem.Write64(event+8, 77)
	// A thread already asleep in epoll_wait must notice an added ready fd.
	wake := r.ioNotifyCh()
	if call("epoll_ctl", ep, 1, fd, event) != 0 {
		t.Fatal("epoll_ctl")
	}
	select {
	case <-wake:
	default:
		t.Error("no notification on adding a ready fd")
	}
	if call("epoll_wait", ep, event, 1, 0) != 1 || r.Mem.Read64(event+8) != 77 {
		t.Error("ready event missing")
	}
	r.Close()
	if _, err := r.CPU.Call(r.symTramp["poll"], 0, 0, 0); !errors.Is(err, errRuntimeClosed) {
		t.Fatalf("guest can retry poll after close: %v", err)
	}
}
