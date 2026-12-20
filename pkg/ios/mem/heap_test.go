package mem

import (
	"bytes"
	"sync"
	"testing"
	"time"
)

func TestHeapGrowthAndTailReuse(t *testing.T) {
	m := New()
	hot := m.HeapData()
	if len(hot) != int(HeapSegmentSize) || m.heapSize != HeapSize {
		t.Fatalf("initial backing %d, reserved size %d", len(hot), m.heapSize)
	}
	oldGen, regions := m.SnapshotRegions()
	stable, ok := m.Slice(HeapBase+0x1000, 8)
	if !ok {
		t.Fatal("first segment missing")
	}
	stable[0] = 0x78
	edge := HeapBase + HeapSegmentSize
	const size = 960 << 10
	for i := 0; i < 4; i++ {
		if p := m.Malloc(size); p != HeapBase+0x1000+uint64(i*size) {
			t.Fatalf("unexpected allocation within first segment %#x", p)
		}
	}
	tail := m.heapPtr
	cold := m.MallocAlign(size, 4096)
	if cold != edge {
		t.Fatalf("allocation straddled segment boundary: %#x", cold)
	}
	if p := m.MallocAlign(1<<20-16, 4096); p != edge+size {
		t.Fatalf("unexpected address of second block %#x", p)
	}
	for i := 0; i < 2; i++ {
		if _, ok := m.Slice(m.Malloc(size), size); !ok {
			t.Fatal("malloc did not return contiguous memory")
		}
	}
	beforeReuse := m.RegionGen()
	// The second segment now has less room than the first segment's saved tail.
	if ptr := m.Malloc(245 << 10); ptr != tail || m.RegionGen() != beforeReuse {
		t.Fatalf("expected recycled tail %#x, got %#x, generation %d -> %d", tail, ptr, beforeReuse, m.RegionGen())
	}

	if &hot[0] != &m.HeapData()[0] || m.Read8(HeapBase+0x1000) != 0x78 {
		t.Fatal("old backing moved during growth")
	}
	newGen, current := m.SnapshotRegions()
	if newGen <= oldGen || len(current) != len(regions)+1 || current[len(regions)].Start != edge {
		t.Fatalf("growth did not publish exactly one new region: generations %d -> %d", oldGen, newGen)
	}
	last := HeapBase + HeapSize - 8
	if !m.EnsureMapped(last, 8) {
		t.Fatal("last heap page could not be committed")
	}
	m.Write64(last, 42)
	if got := m.Read64(last); got != 42 {
		t.Fatalf("read of last heap word: %d", got)
	}
	if _, ok := m.Slice(HeapBase+3*HeapSegmentSize, 1); ok {
		t.Fatal("committing the last page filled the gap")
	}
	if _, ok := m.Slice(HeapBase+HeapSize, 1); ok {
		t.Fatal("past reserved heap is mapped")
	}
}

func TestHeapCrossSegment(t *testing.T) {
	m := New()
	edge := HeapBase + HeapSegmentSize
	m.Write16(edge-2, 0xabcd)
	m.Write32(edge-2, 0x12345678)
	if got := m.Read16(edge - 2); got != 0xabcd {
		t.Fatalf("write into missing segment changed first bytes: %#x", got)
	}
	if got := m.Read32(edge - 2); got != 0 || m.ReadBytes(edge-2, 4) != nil || m.WriteBytes(edge-2, []byte{1, 2, 3}) {
		t.Fatal("unmapped portion of a cross-segment range was accepted")
	}
	if !m.EnsureMapped(edge, 1) {
		t.Fatal("failed to commit second segment")
	}
	for _, span := range []struct {
		size  uint64
		value uint64
		write func(uint64, uint64)
		read  func(uint64) uint64
	}{
		{2, 0xfedc, func(a, v uint64) { m.Write16(a, uint16(v)) }, func(a uint64) uint64 { return uint64(m.Read16(a)) }},
		{4, 0x12345678, func(a, v uint64) { m.Write32(a, uint32(v)) }, func(a uint64) uint64 { return uint64(m.Read32(a)) }},
		{8, 0x1122334455667788, m.Write64, m.Read64},
	} {
		for n := uint64(1); n < span.size; n++ {
			address := edge - n
			span.write(address, span.value)
			if got := span.read(address); got != span.value {
				t.Fatalf("%d-byte access split at %d: got %#x want %#x", span.size, n, got, span.value)
			}
		}
	}
	str := []byte("跨段 string\x00")
	if !m.WriteBytes(edge-2, str) || !bytes.Equal(m.ReadBytes(edge-2, uint64(len(str))), str) || m.ReadCString(edge-2) != "跨段 string" {
		t.Fatal("bulk or C string access did not cross the boundary")
	}
	for _, limit := range []uint64{0, 1, 2, 4, 8, 32} {
		if got := m.ReadCStringN(edge-2, limit); got != string(str[:min(limit, uint64(len(str)-1))]) {
			t.Fatalf("bounded read %d: %q", limit, got)
		}
	}
	if _, ok := m.Slice(edge-2, 8); ok {
		t.Fatal("noncontiguous range borrowed as one slice")
	}
	hot, _ := m.Slice(edge-2, 2)
	cold, _ := m.Slice(edge, 2)
	m.MapExact(edge-2, []byte{5, 6, 7, 8}, "mmap-fixed")
	if !bytes.Equal(hot, []byte{5, 6}) || !bytes.Equal(cold, []byte{7, 8}) || m.Read32(edge-2) != 0x08070605 {
		t.Fatal("fixed mapping changed segment identity or only replaced one segment")
	}
}

func TestHeapFreeReallocAndOverflow(t *testing.T) {
	m := New()
	p := m.Malloc(64)
	m.Write64(p, 0x1234)
	const size = 900 << 10
	for i := 0; i < 4; i++ {
		m.Malloc(size)
	}
	cold := m.Realloc(p, size)
	if cold < HeapBase+HeapSegmentSize || cold >= HeapBase+HeapSize || m.Read64(cold) != 0x1234 || m.IsAlloc(p) {
		t.Fatalf("realloc did not move and preserve bytes: p=%#x cold=%#x", p, cold)
	}
	m.Free(cold)
	if got := m.Calloc(1, size); got != cold || m.Read64(got) != 0 {
		t.Fatalf("calloc of reused cold block: %#x", got)
	}

	m.heapPtr = HeapBase + HeapSize - 16
	last := m.Malloc(16)
	if last != HeapBase+HeapSize-16 {
		t.Fatalf("last block of reserved heap: %#x", last)
	}
	extra := m.Malloc(600 << 10)
	if extra < LargeBase {
		t.Fatalf("overflow did not use large arena: %#x", extra)
	}
	m.Free(extra)
	if _, ok := m.Slice(extra, 1); ok {
		t.Fatal("freed overflow backing is still mapped")
	}
	if p := m.Calloc(1<<63, 16); p != 0 {
		t.Fatalf("overflowing calloc returned %#x", p)
	}
}

func TestHeapConcurrentGrowth(t *testing.T) {
	m := New()
	const count = 64
	const size = 64 << 10
	const threads = 8
	var all [threads][count]uint64
	var wg sync.WaitGroup
	for thread := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range all[thread] {
				ptr := m.MallocAlign(size, 256)
				if ptr%256 != 0 || ptr < HeapBase || ptr >= HeapBase+HeapSize {
					t.Errorf("incorrect address %#x", ptr)
					return
				}
				buf, ok := m.Slice(ptr, size)
				if !ok {
					t.Error("noncontiguous allocation")
					return
				}
				buf[0] = uint8(thread + 1)
				buf[len(buf)-1] = uint8(i + 1)
				all[thread][i] = ptr
			}
		}()
	}
	wg.Wait()
	seen := make(map[uint64]bool)
	for thread, ptrs := range all {
		for i, ptr := range ptrs {
			if ptr == 0 || seen[ptr] || m.Read8(ptr) != uint8(thread+1) || m.Read8(ptr+size-1) != uint8(i+1) {
				t.Fatalf("missing, overlapping, or corrupted allocation %#x", ptr)
			}
			seen[ptr] = true
			m.Free(ptr)
		}
	}
	_, regions := m.SnapshotRegions()
	if len(regions) >= int(HeapSegmentCount) {
		t.Fatalf("32 MiB workload backed too many segments: %d regions", len(regions))
	}
}

func TestHeapMapPinnedDuringGrowth(t *testing.T) {
	m := New()
	edge := HeapBase + HeapSegmentSize
	m.heapPtr = edge - 16
	m.LockHeapMap()
	if ptr := m.Malloc(16); ptr != edge-16 {
		m.UnlockHeapMap()
		t.Fatalf("existing heap backing is not usable during a native quantum: %#x", ptr)
	}
	done := make(chan uint64, 1)
	go func() { done <- m.Malloc(16) }()
	select {
	case ptr := <-done:
		m.UnlockHeapMap()
		t.Fatalf("new backing published during a native quantum: %#x", ptr)
	case <-time.After(10 * time.Millisecond):
		m.UnlockHeapMap()
	}
	if ptr := <-done; ptr != edge {
		t.Fatalf("growth after native quantum got %#x, want %#x", ptr, edge)
	}
}

func BenchmarkMemoryNew(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = New()
	}
}

func BenchmarkHeapWord(b *testing.B) {
	for _, test := range []struct {
		name string
		base uint64
	}{
		{"hot", HeapBase + 0x1000},
		{"second", HeapBase + HeapSegmentSize},
	} {
		b.Run(test.name, func(b *testing.B) {
			m := New()
			m.EnsureMapped(test.base, 512)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				addr := test.base + uint64(i&63)*8
				m.Write64(addr, uint64(i))
				if got := m.Read64(addr); got != uint64(i) {
					b.Fatalf("load after store: %d", got)
				}
			}
		})
	}
}

func BenchmarkHeapSmallAllocFree(b *testing.B) {
	m := New()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Free(m.Malloc(64))
	}
}

func TestContiguousHeapModes(t *testing.T) {
	for _, test := range []struct {
		allocate func() *Memory
		base     uint64
		size     uint64
	}{
		{New32, HeapBase32, HeapSize32},
		{NewModule, HeapBase, 2 << 20},
	} {
		m := test.allocate()
		if m.segments != nil || uint64(len(m.HeapData())) != test.size {
			t.Fatalf("contiguous heap %#x changed backing size to %d", test.base, len(m.HeapData()))
		}
		last := test.base + test.size - 8
		m.Write64(last, 42)
		if m.Read64(last) != 42 || m.Read64(last+8) != 0 {
			t.Fatal("contiguous heap edge changed")
		}
	}
}

func TestRegionSnapshotsKeepProtectionMetadata(t *testing.T) {
	m := NewModule()
	code := m.Map(ImageBase, make([]byte, 32), "code")
	m.SetReadOnlyPrefix(code, 32)
	before, regions := m.SnapshotRegions()
	protected := regions[len(regions)-1]
	m.Write8(ImageBase+4, 1)
	if protected.ROEnd != 32 || m.Read8(ImageBase+4) != 0 {
		t.Fatal("read-only prefix was not enforced")
	}

	m.SetWritable(ImageBase+16, 16)
	after, regions := m.SnapshotRegions()
	m.Write8(ImageBase+20, 2)
	m.Write8(ImageBase+4, 1)
	if after <= before || protected.ROEnd != 32 || regions[len(regions)-1].ROEnd != 16 || m.CodeROEnd() != 16 ||
		m.Read8(ImageBase+20) != 2 || m.Read8(ImageBase+4) != 0 {
		t.Fatal("changing protections mutated the older snapshot or failed to update the live map")
	}
}
