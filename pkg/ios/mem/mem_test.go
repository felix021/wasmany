package mem

import "testing"

func TestMemoryBoundaryNoWraparoundAndLargeUnmap(t *testing.T) {
	m := New()

	// Unsigned wraparound regression: addresses just below HeapBase/StackBase must NOT panic.
	for _, addr := range []uint64{HeapBase - 8, HeapBase - 4, HeapBase - 2, StackBase - 8, StackBase - 4, StackBase - 2} {
		if got := m.Read64(addr); got != 0 {
			t.Fatalf("Read64(0x%x) = 0x%x, want 0", addr, got)
		}
		if got := m.Read32(addr); got != 0 {
			t.Fatalf("Read32(0x%x) = 0x%x, want 0", addr, got)
		}
		m.Write64(addr, 0xdeadbeef)
		m.Write32(addr, 0x1234)
	}

	// LargeBase reclaimable mapping: allocate 8 MiB via Malloc, write/read, unmap, confirm reclaimed.
	const sz = 8 << 20
	p := m.Malloc(sz)
	if p < LargeBase {
		t.Fatalf("Malloc(8MiB) returned 0x%x < LargeBase 0x%x", p, LargeBase)
	}
	m.Write64(p+128, 0x1122334455667788)
	if got := m.Read64(p + 128); got != 0x1122334455667788 {
		t.Fatalf("Read64 large = 0x%x", got)
	}
	m.Unmap(p)
	if _, ok := m.Slice(p, 16); ok {
		t.Fatalf("expected unmapped large region to be inaccessible")
	}

	// Virtual-only reservation (e.g. Dart VM 8 GiB compressed-pointer cage on 32-bit Wasm) + on-demand commit
	base := m.ReserveVirtual(8 << 30)
	if base < LargeBase {
		t.Fatalf("ReserveVirtual(8GiB) returned 0x%x < LargeBase", base)
	}
	if _, ok := m.Slice(base+0x10000, 4096); ok {
		t.Fatalf("expected reserved virtual range to not be physically committed yet")
	}
	if !m.EnsureMapped(base+0x10000, 65536) {
		t.Fatalf("EnsureMapped failed")
	}
	m.Write64(base+0x10000, 0xcafebabe12345678)
	if got := m.Read64(base + 0x10000); got != 0xcafebabe12345678 {
		t.Fatalf("Read64 after EnsureMapped = 0x%x", got)
	}
}

func TestModuleMemory(t *testing.T) {
	m := NewModule()
	for _, r := range []struct {
		start uint64
		data  []byte
	}{{HeapBase, m.HeapData()}, {StackBase, m.StackData()}} {
		end := r.start + uint64(len(r.data))
		m.Write64(end-8, 123)
		if m.Read64(end-8) != 123 || m.Read64(end) != 0 {
			t.Fatal("last word of module region")
		}
		if _, ok := m.Slice(end-1, ^uint64(0)); ok {
			t.Fatal("oversized slice")
		}
	}
}
