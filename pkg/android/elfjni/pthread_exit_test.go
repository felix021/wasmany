package elfjni

import (
	"os"
	"strings"
	"sync"
	"testing"
)

func TestPthreadExitNDK(t *testing.T) {
	path := os.Getenv("WASMANY_ELF_THREAD_SO")
	if path == "" {
		t.Skip("set WASMANY_ELF_THREAD_SO to the NDK build from mobile/tests/elf-thread")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	load := func(t *testing.T) *Runtime {
		t.Helper()
		r, _ := pthreadRuntime(t)
		if err := r.LoadLibrary("worker", data); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, name := range []string{"exercise_nested_exit", "exercise_sort_exit", "exercise_kernel_exit", "exercise_svc_exit"} {
		t.Run(name, func(t *testing.T) {
			r := load(t)
			var mu sync.Mutex
			r.VM.LogFunc = func(line string) {
				if strings.Contains(line, "exit err:") {
					mu.Lock()
					t.Errorf("worker reported an execution error: %s", line)
					mu.Unlock()
				}
			}
			entry := r.ExportSyms[name]
			if entry == 0 {
				t.Fatal("missing worker export")
			}
			if rc, err := r.CPU.Call(entry); err != nil || rc != 0 {
				t.Fatalf("%s failure %d: %v", name, rc, err)
			}
			r.thMu.Lock()
			defer r.thMu.Unlock()
			if len(r.threads) != 1 {
				t.Fatalf("thread resources retained: %d", len(r.threads)-1)
			}
		})
	}
	t.Run("libc-and-syscall-mapping-lifetime", func(t *testing.T) {
		r := load(t)
		entry := r.ExportSyms["exercise_mapping"]
		if entry == 0 {
			t.Fatal("missing mapping export")
		}
		for _, raw := range []uint64{0, 1} {
			for _, length := range []uint64{8192, 1 << 20} {
				address, err := r.CPU.Call(entry, length, raw)
				if err != nil || address == 0 || address&4095 != 0 {
					t.Fatalf("mapping %d bytes, syscall=%d: address=%#x error=%v", length, raw, address, err)
				}
				if length >= 1<<20 {
					if _, _, kind, ok := r.Mem.ContainInfo(address); ok {
						t.Errorf("munmap left %s backing at %#x (syscall=%d)", kind, address, raw)
					}
				} else {
					// Small mappings share the heap. Their backing starts at
					// the mapped page or within one page before it.
					for base := address - 4096 + 16; base <= address; base += 16 {
						if size, ok := r.Mem.AllocInfo(base); ok && size == length+4096 {
							t.Errorf("munmap retained heap allocation %#x for %#x (syscall=%d)", base, address, raw)
						}
					}
				}
			}
		}
	})
}

func TestMmapHolesNDK(t *testing.T) {
	path := os.Getenv("WASMANY_ELF_THREAD_SO")
	if path == "" {
		t.Skip("set WASMANY_ELF_THREAD_SO to the NDK build from mobile/tests/elf-thread")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := pthreadRuntime(t)
	if err := r.LoadLibrary("worker", data); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []uint64{0, 1} {
		for _, reserve := range []uint64{0, 1} {
			start, err := r.CPU.Call(r.ExportSyms["exercise_mapping_hole"], raw, reserve)
			if err != nil || start == 0 {
				t.Fatalf("mapping syscall=%d reserve=%d: address=%#x err=%v", raw, reserve, start, err)
			}
			for _, off := range []uint64{4096, (1 << 20) - 4097} {
				if _, _, kind, ok := r.Mem.ContainInfo(start + off); ok {
					t.Errorf("mapping syscall=%d reserve=%d: page %#x still backed by %s", raw, reserve, start+off, kind)
				}
			}
			if rc, err := r.CPU.Call(r.ExportSyms["exercise_mapping_refill"], start, raw); err != nil || rc != 0 {
				t.Fatalf("remap syscall=%d reserve=%d: status=%d err=%v", raw, reserve, rc, err)
			}
			for off := uint64(0); off < 1<<20; off += 4096 {
				if _, _, kind, ok := r.Mem.ContainInfo(start + off); ok {
					t.Fatalf("range cleanup syscall=%d reserve=%d: page %#x still backed by %s", raw, reserve, start+off, kind)
				}
			}
		}
		if rc, err := r.CPU.Call(r.ExportSyms["exercise_small_mappings"], raw); err != nil || rc != 0 {
			t.Fatalf("300 small mappings syscall=%d: status=%d err=%v", raw, rc, err)
		}
		if len(r.mmapBackings) != 0 {
			t.Fatalf("syscall=%d retained %d small mmap allocations", raw, len(r.mmapBackings))
		}
	}
}
