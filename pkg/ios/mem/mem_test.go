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

func TestWritableSliceRejectsROEnd(t *testing.T) {
	m := New()
	const base = 0x50000000
	buf := []byte("0123456789abcdefWRITABLE")
	r := m.Map(base, buf, "ro-prefix")
	r.ROEnd = 16

	if _, ok := m.Slice(base, 8); !ok {
		t.Fatal("expected read-only Slice to succeed")
	}
	if _, ok := m.WritableSlice(base, 8); ok {
		t.Fatal("expected WritableSlice inside ROEnd to be rejected")
	}
	if _, ok := m.WritableSlice(base+12, 8); ok {
		t.Fatal("expected WritableSlice straddling ROEnd to be rejected")
	}
	w, ok := m.WritableSlice(base+16, 8)
	if !ok {
		t.Fatal("expected WritableSlice at ROEnd boundary to succeed")
	}
	copy(w, "MUTATED!")
	if string(buf[:16]) != "0123456789abcdef" || string(buf[16:]) != "MUTATED!" {
		t.Fatalf("unexpected buffer state: %q", string(buf))
	}
}

func TestVisitObjCRootsWithLargeAlloc(t *testing.T) {
	m := New()
	small := m.Malloc(64)
	large := m.Malloc(2 << 20)
	if large < LargeBase {
		t.Fatalf("expected large alloc >= LargeBase, got 0x%x", large)
	}
	const marker = 0xfeedfacecafebeef
	m.Write64(large+128, marker)

	foundMarker := false
	ok := m.VisitObjCRoots(m.StackTop(), ObjCClsBase, func(ptr uint64) bool {
		return ptr == small
	}, func(b []byte) {
		for i := 0; i+8 <= len(b); i += 8 {
			v := uint64(b[i]) | uint64(b[i+1])<<8 | uint64(b[i+2])<<16 | uint64(b[i+3])<<24 |
				uint64(b[i+4])<<32 | uint64(b[i+5])<<40 | uint64(b[i+6])<<48 | uint64(b[i+7])<<56
			if v == marker {
				foundMarker = true
			}
		}
	})
	if !ok {
		t.Fatal("VisitObjCRoots aborted when a large allocation was live")
	}
	if !foundMarker {
		t.Fatal("VisitObjCRoots did not scan contents of live large allocation")
	}
}

func TestTakeUnmappedReportsReplacedCode(t *testing.T) {
	m := New()
	if other := New(); other.ID() == m.ID() {
		t.Fatalf("two memories share ID %d", m.ID())
	}
	const base = LargeBase + 0x10000000
	m.MapExact(base, make([]byte, 0x3000), "mmap-fixed")
	if r := m.TakeUnmapped(); len(r) != 0 {
		t.Fatalf("a fresh mapping replaced %v", r)
	}
	m.MapExact(base+0x1000, make([]byte, 0x1000), "mmap-fixed")
	if r := m.TakeUnmapped(); len(r) != 1 || r[0] != (Range{base + 0x1000, base + 0x2000}) {
		t.Fatalf("replacing the middle page reported %v", r)
	}
	if r := m.TakeUnmapped(); len(r) != 0 {
		t.Fatalf("reported twice: %v", r)
	}
	m.Unmap(base)
	if r := m.TakeUnmapped(); len(r) != 1 || r[0] != (Range{base, base + 0x1000}) {
		t.Fatalf("Unmap reported %v", r)
	}
	// Past the limit the ranges merge, but must still cover everything.
	for i := uint64(0); i < 100; i++ {
		m.MapExact(base+0x1000, make([]byte, 0x1000), "mmap-fixed")
		m.MapExact(base+0x2000+i*0x1000, make([]byte, 0x1000), "mmap-fixed")
	}
	m.MapExact(base+0x2000+50*0x1000, make([]byte, 0x1000), "mmap-fixed")
	covered := false
	for _, r := range m.TakeUnmapped() {
		covered = covered || r.Start <= base+0x2000+50*0x1000 && r.End >= base+0x3000+50*0x1000
	}
	if !covered {
		t.Fatal("a replaced page is missing after merging")
	}

	// Explicit in-place overwrite invalidation (e.g. MAP_FIXED below LargeBase).
	m.InvalidateCode(0x10000, 0x14000)
	if r := m.TakeUnmapped(); len(r) != 1 || r[0] != (Range{0x10000, 0x14000}) {
		t.Fatalf("InvalidateCode reported %v", r)
	}
	// Overlapping Map() must also report the superseded range.
	const mapBase = 0x50000000
	m.Map(mapBase, make([]byte, 0x2000), "seg1")
	if r := m.TakeUnmapped(); len(r) != 0 {
		t.Fatalf("fresh Map reported %v", r)
	}
	m.Map(mapBase+0x1000, make([]byte, 0x2000), "seg2")
	if r := m.TakeUnmapped(); len(r) != 1 || r[0] != (Range{mapBase + 0x1000, mapBase + 0x3000}) {
		t.Fatalf("overlapping Map reported %v", r)
	}
}
