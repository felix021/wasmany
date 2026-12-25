package mem

import (
	"bytes"
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
)

const (
	ImageBase   uint64 = 0x100000000
	HeapBase    uint64 = 0x200000000
	HeapSize    uint64 = 128 * 1024 * 1024 // 128 MiB guest heap
	LargeBase   uint64 = 0x400000000       // On-demand large malloc/mmap arena (reclaimed on Free/Unmap); above Stack/TLS, below ImportBase so 8 GiB virtual cages (e.g. Dart/Flutter) never overlap the stack
	StackBase   uint64 = 0x300000000
	StackSize   uint64 = 16 * 1024 * 1024 // 16 MiB guest stack region (top 4 MiB main stack + 12 MiB isolated pthread stacks)
	TLSBase     uint64 = 0x310000000
	TLSSize     uint64 = 64 * 1024
	ImportBase  uint64 = 0x700000000 // Host C/dyld symbol trampolines (4B stride)
	ObjCImpBase uint64 = 0x710000000 // Host ObjC method IMP trampolines (4B stride)
	ObjCClsBase uint64 = 0x720000000 // Host ObjC Class object region
	ObjCClsSize uint64 = 2 * 1024 * 1024
	SentinelRet uint64 = 0x7FFF00000 // Return sentinel for CallGuest()

	// 32-bit address space layout (for i386 Linux ELF32 & Win32 PE32)
	HeapBase32    uint64 = 0x20000000
	HeapSize32    uint64 = 64 * 1024 * 1024 // 64 MiB 32-bit heap
	LargeBase32   uint64 = 0x30000000
	StackBase32   uint64 = 0x78000000
	StackSize32   uint64 = 8 * 1024 * 1024
	TLSBase32     uint64 = 0x7A000000
	ImportBase32  uint64 = 0x7E000000
	SentinelRet32 uint64 = 0x7FFF0000
)

type Region struct {
	Start uint64
	Data  []byte
	Name  string
	ROEnd uint64 // bytes [0..ROEnd) are read-only (e.g. ELF PT_LOAD R-X code/rodata)
}

type Memory struct {
	mu         sync.Mutex
	AtomicMu   sync.Mutex
	Regions    []*Region
	regionGen  atomic.Uint32
	id         uint32
	staleSet   atomic.Bool
	stale      []Range
	heap       *Region
	heapData   []byte
	segments   *heapSegments
	heapTails  []heapTail
	heapMapMu  sync.RWMutex
	stack      *Region
	stackData  []byte
	image      atomic.Pointer[Region]
	heapPtr    uint64
	largePtr   uint64
	thStackPtr uint64
	freeStacks map[uint64][]uint64
	allocs     map[uint64]uint64   // ptr -> aligned size
	freeList   map[uint64][]uint64 // aligned size -> reusable ptrs
	tls        *Region
	cstrPool   map[string]uint64
	hostLeaves []byte
	is32       bool
	noReuse    bool
	heapBase   uint64
	heapSize   uint64
	largeBase  uint64
	stackBase  uint64
	stackSize  uint64
	tlsBase    uint64
}

func New() *Memory {
	m := new64(HeapSize, StackSize)
	m.Map(ObjCClsBase, make([]byte, ObjCClsSize), "objc_host_cls")
	return m
}

// NewModule reserves a small single-thread address space for native plugins.
func NewModule() *Memory { return new64(2<<20, 2<<20) }

func new64(heapSize, stackSize uint64) *Memory {
	m := &Memory{
		id:        nextID.Add(1),
		allocs:    make(map[uint64]uint64),
		freeList:  make(map[uint64][]uint64),
		cstrPool:  make(map[string]uint64),
		heapBase:  HeapBase,
		heapSize:  heapSize,
		largeBase: LargeBase,
		stackBase: StackBase,
		stackSize: stackSize,
		tlsBase:   TLSBase,
	}
	if heapSize == HeapSize {
		m.segments = new(heapSegments)
		m.heap = m.commitHeapSegment(0)
	} else {
		m.heap = m.Map(HeapBase, make([]byte, heapSize), "heap")
	}
	m.heapData = m.heap.Data
	m.heapPtr = HeapBase + 0x1000
	m.largePtr = LargeBase
	m.stack = m.Map(StackBase, make([]byte, stackSize), "stack")
	m.stackData = m.stack.Data
	m.thStackPtr = StackBase + 0x10000 // leave 64 KiB guard at bottom of StackBase
	m.tls = m.Map(TLSBase, make([]byte, TLSSize), "tls")

	return m
}

// New32 allocates a 32-bit guest virtual address space (< 2 GiB) for i386 Linux and Win32 PE32 execution.
func New32() *Memory {
	m := &Memory{
		id:        nextID.Add(1),
		allocs:    make(map[uint64]uint64),
		freeList:  make(map[uint64][]uint64),
		cstrPool:  make(map[string]uint64),
		is32:      true,
		heapBase:  HeapBase32,
		heapSize:  HeapSize32,
		largeBase: LargeBase32,
		stackBase: StackBase32,
		stackSize: StackSize32,
		tlsBase:   TLSBase32,
	}
	m.heap = m.Map(HeapBase32, make([]byte, HeapSize32), "heap")
	m.heapData = m.heap.Data
	m.heapPtr = HeapBase32 + 0x1000
	m.largePtr = LargeBase32
	m.stack = m.Map(StackBase32, make([]byte, StackSize32), "stack")
	m.stackData = m.stack.Data
	m.thStackPtr = StackBase32 + 0x10000
	m.tls = m.Map(TLSBase32, make([]byte, TLSSize), "tls")
	return m
}

func (m *Memory) Is32Bit() bool { return m.is32 }

// SetNoReuse disables recycling of freed small heap blocks (diagnostic quarantine).
func (m *Memory) SetNoReuse(v bool) {
	m.mu.Lock()
	m.noReuse = v
	m.mu.Unlock()
}

// addRegionLocked preserves earlier region snapshots for CPUs already running.
func (m *Memory) addRegionLocked(r *Region) {
	next := make([]*Region, len(m.Regions)+1)
	copy(next, m.Regions)
	next[len(m.Regions)] = r
	m.Regions = next
}

func (m *Memory) Map(start uint64, data []byte, name string) *Region {
	m.mu.Lock()
	defer m.mu.Unlock()
	end := start + uint64(len(data))
	for _, existing := range m.Regions {
		eEnd := existing.Start + uint64(len(existing.Data))
		if start < eEnd && end > existing.Start {
			m.noteUnmappedLocked(start, end)
			break
		}
	}
	r := &Region{Start: start, Data: data, Name: name}
	m.addRegionLocked(r)
	if (start == ImageBase || start == 0x400000 || start == 0x08048000 || start == 0x140000000) && m.image.Load() == nil {
		m.image.Store(r)
	}
	m.regionGen.Add(1)
	return r
}

// InvalidateCode marks [start, end) as replaced so any cached compiled code
// translated from that range is dropped before next execution.
func (m *Memory) InvalidateCode(start, end uint64) {
	if end <= start {
		return
	}
	m.mu.Lock()
	m.noteUnmappedLocked(start, end)
	m.mu.Unlock()
}

var nextID atomic.Uint32

// ID identifies this address space for the life of the process. Different
// memories map different code at the same guest addresses.
func (m *Memory) ID() uint32 { return m.id }

// Range is the half-open guest address range [Start, End).
type Range struct{ Start, End uint64 }

// noteUnmappedLocked records that whatever was mapped at [start, end) is gone,
// so code translated from it must not run again.
func (m *Memory) noteUnmappedLocked(start, end uint64) {
	const limit = 32
	if n := len(m.stale); n >= limit {
		m.stale[n-1].Start = min(m.stale[n-1].Start, start)
		m.stale[n-1].End = max(m.stale[n-1].End, end)
	} else {
		m.stale = append(m.stale, Range{start, end})
	}
	m.staleSet.Store(true)
}

// TakeUnmapped returns and clears the ranges unmapped or replaced since the last call.
func (m *Memory) TakeUnmapped() []Range {
	if !m.staleSet.Load() {
		return nil
	}
	m.mu.Lock()
	out := m.stale
	m.stale = nil
	m.staleSet.Store(false)
	m.mu.Unlock()
	return out
}

// RegionGen returns a monotonically increasing generation counter bumped whenever
// mapped regions or their RO protection bounds change.
func (m *Memory) RegionGen() uint32 {
	return m.regionGen.Load()
}

// SnapshotRegions returns a consistent snapshot of all mapped regions under lock.
func (m *Memory) SnapshotRegions() (gen uint32, regions []*Region) {
	m.mu.Lock()
	gen = m.regionGen.Load()
	regions = m.Regions
	m.mu.Unlock()
	return gen, regions
}

func (m *Memory) StackTop() uint64 {
	return m.stackBase + m.stackSize - 0x1000
}

// AllocThreadStack allocates an isolated guest stack inside StackBase (below the
// 4 MiB main-thread stack) with a 64 KiB guard gap, keeping thread stacks completely
// separate from malloc/free heap memory while still hitting the C++ fast stack path.
func (m *Memory) AllocThreadStack(size uint64) uint64 {
	if size == 0 || size > 256<<20 {
		return 0
	}
	aligned := (size + 0xfff) &^ 0xfff
	const guard uint64 = 0x10000
	const mainReserve uint64 = 4 * 1024 * 1024
	m.mu.Lock()
	if pool := m.freeStacks[aligned]; len(pool) > 0 {
		base := pool[len(pool)-1]
		m.freeStacks[aligned] = pool[:len(pool)-1]
		m.mu.Unlock()
		return base
	}
	if m.thStackPtr+aligned+guard <= m.stackBase+m.stackSize-mainReserve {
		base := m.thStackPtr
		m.thStackPtr += aligned + guard
		m.mu.Unlock()
		return base
	}
	m.mu.Unlock()
	return m.Malloc(aligned)
}

// FreeThreadStack returns a completed thread's dedicated stack to its size
// class. Stacks allocated beyond the reserved stack region belong to the heap.
func (m *Memory) FreeThreadStack(base, size uint64) {
	if base-m.stackBase >= m.stackSize {
		m.Free(base)
		return
	}
	aligned := (size + 0xfff) &^ 0xfff
	m.mu.Lock()
	if m.freeStacks == nil {
		m.freeStacks = make(map[uint64][]uint64)
	}
	m.freeStacks[aligned] = append(m.freeStacks[aligned], base)
	m.mu.Unlock()
}

func (m *Memory) TLSAddr() uint64 {
	return m.tlsBase + 0x1000
}

func (m *Memory) Malloc(size uint64) uint64 {
	return m.MallocAlign(size, 16)
}

// MallocAlign allocates size bytes aligned to align (power of two, >= 16).
// The returned pointer is registered in allocs so Free/Realloc work on it directly.
func (m *Memory) MallocAlign(size, align uint64) uint64 {
	if size == 0 {
		size = 16
	}
	if size > 256<<20 {
		return 0
	}
	align = max(align, 16)
	if align&(align-1) != 0 || align > 1<<20 {
		return 0
	}
	aligned := (size + 15) &^ 15
	m.mu.Lock()
	ptr, ready := m.mallocLocked(aligned, align, false)
	m.mu.Unlock()
	if ready {
		return ptr
	}

	// Grow only between native execution quanta. Take the locks in the same
	// order as the native bridge, which holds the heap map before taking a
	// snapshot under mu. Another allocator can finish while we wait.
	m.heapMapMu.Lock()
	m.mu.Lock()
	ptr, _ = m.mallocLocked(aligned, align, true)
	m.mu.Unlock()
	m.heapMapMu.Unlock()
	return ptr
}

func (m *Memory) mallocLocked(aligned, align uint64, grow bool) (uint64, bool) {
	if align == 16 && !m.noReuse {
		if bucket := m.freeList[aligned]; len(bucket) > 0 {
			ptr := bucket[len(bucket)-1]
			m.freeList[aligned] = bucket[:len(bucket)-1]
			m.allocs[ptr] = aligned
			return ptr, true
		}
	}
	ptr := (m.heapPtr + align - 1) &^ (align - 1)
	heapEnd := m.heapBase + m.heapSize
	if aligned >= 1<<20 || align > 4096 || (m.segments == nil && m.heapPtr+aligned+align > heapEnd) {
		return m.allocLargeLocked(aligned, align), true
	}
	if m.segments != nil {
		// Never return a block split across backing slices. Try the unused
		// tails of older segments when the current one is too short.
		currentEnd := min(heapEnd, m.heapPtr+HeapSegmentSize-(m.heapPtr-m.heapBase)%HeapSegmentSize)
		advance := ptr+aligned > currentEnd
		if advance {
			if tail := m.allocHeapTail(aligned, align); tail != 0 {
				m.allocs[tail] = aligned
				return tail, true
			}
			ptr = currentEnd
			if ptr+aligned > heapEnd {
				return m.allocLargeLocked(aligned, align), true
			}
		}
		index := (ptr - m.heapBase) / HeapSegmentSize
		if m.segments[index].Load() == nil {
			if !grow {
				return 0, false
			}
			m.commitHeapSegment(index)
		}
		if advance {
			m.heapTails = append(m.heapTails, heapTail{m.heapPtr, currentEnd})
		}
	}
	m.heapPtr = ptr + aligned
	m.allocs[ptr] = aligned
	return ptr, true
}

func (m *Memory) allocLargeLocked(aligned, align uint64) uint64 {
	// Large and overflow buffers remain independently reclaimable.
	pageLen := (aligned + align + 4095) &^ 4095
	ptr := (m.largePtr + align - 1) &^ (align - 1)
	m.largePtr = ptr + pageLen + 0x1000
	m.addRegionLocked(&Region{Start: ptr, Data: make([]byte, pageLen), Name: "large-alloc"})
	m.regionGen.Add(1)
	m.allocs[ptr] = aligned
	return ptr
}

func (m *Memory) Calloc(count, size uint64) uint64 {
	if size != 0 && count > ^uint64(0)/size {
		return 0
	}
	total := count * size
	ptr := m.Malloc(total)
	if ptr != 0 && total > 0 {
		if sl, ok := m.Slice(ptr, total); ok {
			clear(sl)
		}
	}
	return ptr
}

func (m *Memory) Realloc(ptr, newSize uint64) uint64 {
	if ptr == 0 {
		return m.Malloc(newSize)
	}
	m.mu.Lock()
	oldSize := m.allocs[ptr]
	m.mu.Unlock()
	if newSize <= oldSize {
		return ptr
	}
	nptr := m.Malloc(newSize)
	if nptr == 0 {
		return 0
	}
	if oldSize > 0 {
		if src, ok := m.Slice(ptr, oldSize); ok {
			if dst, ok := m.Slice(nptr, oldSize); ok {
				copy(dst, src)
			}
		}
	}
	m.Free(ptr)
	return nptr
}

func (m *Memory) Free(ptr uint64) {
	if ptr == 0 {
		return
	}
	m.mu.Lock()
	if sz, ok := m.allocs[ptr]; ok {
		delete(m.allocs, ptr)
		if ptr >= m.largeBase {
			for i, r := range m.Regions {
				if r.Start == ptr && r.Name == "large-alloc" {
					next := make([]*Region, 0, len(m.Regions)-1)
					next = append(next, m.Regions[:i]...)
					next = append(next, m.Regions[i+1:]...)
					m.Regions = next
					m.noteUnmappedLocked(r.Start, r.Start+uint64(len(r.Data)))
					m.regionGen.Add(1)
					break
				}
			}
		} else if sz > 0 && sz <= 4*1024*1024 && len(m.freeList[sz]) < 4096 && !m.noReuse {
			m.freeList[sz] = append(m.freeList[sz], ptr)
		}
	}
	m.mu.Unlock()
}

// AllocInfo returns the recorded allocation size for ptr, or ok=false if ptr is not a live allocation base.
func (m *Memory) AllocInfo(ptr uint64) (uint64, bool) {
	m.mu.Lock()
	sz, ok := m.allocs[ptr]
	m.mu.Unlock()
	return sz, ok
}

// IsAlloc reports whether ptr is a live allocation base.
func (m *Memory) IsAlloc(ptr uint64) bool {
	_, ok := m.AllocInfo(ptr)
	return ok
}

// ContainInfo reports the mapped region containing addr (base, size, name).
func (m *Memory) ContainInfo(addr uint64) (uint64, uint64, string, bool) {
	r, _ := m.find(addr)
	if r == nil {
		return 0, 0, "", false
	}
	return r.Start, uint64(len(r.Data)), r.Name, true
}

// Unmap releases a large on-demand allocation or mmap region by base address.
// ReserveVirtual reserves a page-aligned guest virtual address range without backing physical RAM.
// Sub-ranges can later be committed on demand via Map (MAP_FIXED) or EnsureMapped (mprotect).
func (m *Memory) ReserveVirtual(size uint64) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if size == 0 {
		size = 4096
	}
	pageLen := (size + 4095) &^ 4095
	align := uint64(4096)
	if pageLen >= 1<<20 {
		align = 64 * 1024
	}
	ptr := (m.largePtr + align - 1) &^ (align - 1)
	m.largePtr = ptr + pageLen + 0x1000
	return ptr
}

// EnsureMapped commits zero-initialized physical backing for [addr, addr+size) if not yet mapped.
// Existing mapped sub-ranges are preserved by committing only the unmapped gaps.
func (m *Memory) EnsureMapped(addr, size uint64) bool {
	if addr == 0 || size == 0 || size > 64<<20 {
		return false
	}
	start := addr &^ 4095
	end := (addr + size + 4095) &^ 4095
	if end <= start {
		return false
	}
	inHeap := m.segments != nil && start < m.heapBase+m.heapSize && end > m.heapBase
	if inHeap {
		m.heapMapMu.Lock()
		defer m.heapMapMu.Unlock()
	}
	m.mu.Lock()
	if inHeap {
		m.commitHeapRange(start, end)
		if start >= m.heapBase && end <= m.heapBase+m.heapSize {
			m.mu.Unlock()
			return true
		}
	}
	type span struct{ s, e uint64 }
	occ := make([]span, 0, 8)
	for _, r := range m.Regions {
		rs, re := r.Start, r.Start+uint64(len(r.Data))
		if re <= start || rs >= end {
			continue
		}
		if rs < start {
			rs = start
		}
		if re > end {
			re = end
		}
		occ = append(occ, span{rs, re})
	}
	// Merge occupied spans.
	for i := 1; i < len(occ); i++ {
		for j := i; j > 0 && occ[j].s < occ[j-1].s; j-- {
			occ[j], occ[j-1] = occ[j-1], occ[j]
		}
	}
	merged := occ[:0]
	for _, sp := range occ {
		if n := len(merged); n > 0 && sp.s <= merged[n-1].e {
			if sp.e > merged[n-1].e {
				merged[n-1].e = sp.e
			}
		} else {
			merged = append(merged, sp)
		}
	}
	cur := start
	changed := false
	for _, sp := range merged {
		if sp.s > cur {
			r := &Region{Start: cur, Data: make([]byte, sp.s-cur), Name: "mmap-commit"}
			next := make([]*Region, len(m.Regions)+1)
			copy(next, m.Regions)
			next[len(m.Regions)] = r
			m.Regions = next
			changed = true
		}
		if sp.e > cur {
			cur = sp.e
		}
	}
	if cur < end {
		r := &Region{Start: cur, Data: make([]byte, end-cur), Name: "mmap-commit"}
		next := make([]*Region, len(m.Regions)+1)
		copy(next, m.Regions)
		next[len(m.Regions)] = r
		m.Regions = next
		changed = true
	}
	if changed {
		m.regionGen.Add(1)
	}
	m.mu.Unlock()
	return true
}

// MapExact maps [start, start+len(data)) replacing any overlapping regions
// (splitting/truncating them as needed) — POSIX MAP_FIXED semantics. In the
// segmented heap it replaces bytes in place to keep borrowed slices valid.
// It returns nil when the resulting mapping has multiple backing buffers.
func (m *Memory) MapExact(start uint64, data []byte, name string) *Region {
	end := start + uint64(len(data))
	if end < start {
		return nil
	}
	heapEnd := m.heapBase + m.heapSize
	if m.segments == nil || end <= m.heapBase || start >= heapEnd || len(data) == 0 {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.mapExactLocked(start, data, name)
	}

	m.heapMapMu.Lock()
	defer m.heapMapMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	heapStart, heapStop := max(start, m.heapBase), min(end, heapEnd)
	m.commitHeapRange(heapStart, heapStop)
	m.copyHeap(heapStart, data[heapStart-start:heapStop-start], true)
	m.noteUnmappedLocked(heapStart, heapStop)
	if start < heapStart {
		m.mapExactLocked(start, data[:heapStart-start], name)
	}
	if heapStop < end {
		m.mapExactLocked(heapStop, data[heapStop-start:], name)
	}
	if start == heapStart && end == heapStop {
		if part, ok := m.Slice(start, uint64(len(data))); ok {
			return &Region{Start: start, Data: part, Name: name}
		}
	}
	return nil
}

func (m *Memory) mapExactLocked(start uint64, data []byte, name string) *Region {
	end := start + uint64(len(data))
	r := &Region{Start: start, Data: data, Name: name}
	out := make([]*Region, 0, len(m.Regions)+2)
	for _, ex := range m.Regions {
		exEnd := ex.Start + uint64(len(ex.Data))
		if exEnd <= start || ex.Start >= end {
			out = append(out, ex)
			continue
		}
		m.noteUnmappedLocked(max(ex.Start, start), min(exEnd, end))
		if ex.Start < start {
			out = append(out, &Region{Start: ex.Start, Data: ex.Data[:start-ex.Start], Name: ex.Name, ROEnd: minU64(ex.ROEnd, start-ex.Start)})
		}
		if exEnd > end {
			off := end - ex.Start
			ro := uint64(0)
			if ex.ROEnd > off {
				ro = ex.ROEnd - off
			}
			out = append(out, &Region{Start: end, Data: ex.Data[off:], Name: ex.Name, ROEnd: ro})
		}
	}
	out = append(out, r)
	m.Regions = out
	m.regionGen.Add(1)
	return r
}

func minU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

func (m *Memory) Unmap(ptr uint64) {
	if ptr < m.largeBase {
		return
	}
	m.mu.Lock()
	delete(m.allocs, ptr)
	for i, r := range m.Regions {
		if ptr >= r.Start && ptr < r.Start+uint64(len(r.Data)) && (r.Name == "large-alloc" || r.Name == "mmap-fixed") {
			next := make([]*Region, 0, len(m.Regions)-1)
			next = append(next, m.Regions[:i]...)
			next = append(next, m.Regions[i+1:]...)
			m.Regions = next
			m.noteUnmappedLocked(r.Start, r.Start+uint64(len(r.Data)))
			m.regionGen.Add(1)
			break
		}
	}
	m.mu.Unlock()
}

// DupCString returns a writable NUL-terminated copy owned by the caller.
func (m *Memory) DupCString(s string) uint64 {
	size := uint64(len(s)) + 1
	p := m.Malloc(size)
	if p == 0 {
		return 0
	}
	dst, ok := m.Slice(p, size)
	if !ok {
		m.Free(p)
		return 0
	}
	copy(dst, s)
	dst[len(s)] = 0
	return p
}

// AllocCString interns immutable strings for the lifetime of this Memory.
// Use DupCString for APIs that transfer ownership to guest code.
func (m *Memory) AllocCString(s string) uint64 {
	m.mu.Lock()
	if p, ok := m.cstrPool[s]; ok {
		m.mu.Unlock()
		return p
	}
	m.mu.Unlock()
	p := m.DupCString(s)
	if p == 0 {
		return 0
	}
	m.mu.Lock()
	if prev, ok := m.cstrPool[s]; ok {
		m.mu.Unlock()
		m.Free(p)
		return prev
	}
	m.cstrPool[s] = p
	m.mu.Unlock()
	return p
}

func (m *Memory) find(addr uint64) (*Region, uint64) {
	// Fast path for image, heap, stack (ordered by instruction-fetch & data frequency)
	if img := m.image.Load(); img != nil && addr >= img.Start && addr < img.Start+uint64(len(img.Data)) {
		return img, addr - img.Start
	}
	if off := addr - m.heapBase; off < m.heapSize {
		if off < uint64(len(m.heapData)) {
			return m.heap, off
		}
		if r := m.segments[off/HeapSegmentSize].Load(); r != nil {
			return r, addr - r.Start
		}
		return nil, 0
	}
	if addr >= m.stackBase && addr < m.stackBase+m.stackSize {
		return m.stack, addr - m.stackBase
	}
	m.mu.Lock()
	regions := m.Regions
	m.mu.Unlock()
	for _, r := range regions {
		if addr >= r.Start && addr < r.Start+uint64(len(r.Data)) {
			return r, addr - r.Start
		}
	}
	return nil, 0
}

// CodeRegion returns the primary executable image region (if mapped at ImageBase) for fast instruction fetch.
func (m *Memory) CodeRegion() (uint64, []byte) {
	if img := m.image.Load(); img != nil {
		return img.Start, img.Data
	}
	return 0, nil
}

// CodeROEnd returns the read-only byte limit of the primary executable image region.
func (m *Memory) CodeROEnd() uint64 {
	if img := m.image.Load(); img != nil {
		return img.ROEnd
	}
	return 0
}

// SetReadOnlyPrefix sets the protection for a mapped region. Publish a new
// descriptor so CPUs holding an earlier snapshot keep valid metadata.
func (m *Memory) SetReadOnlyPrefix(region *Region, size uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.Regions {
		if r == region {
			end := min(size, uint64(len(r.Data)))
			if r.ROEnd != end {
				next := make([]*Region, len(m.Regions))
				copy(next, m.Regions)
				m.replaceRegionProtection(next, i, end)
				m.Regions = next
				m.regionGen.Add(1)
			}
			return
		}
	}
}

func (m *Memory) replaceRegionProtection(regions []*Region, i int, readOnlyEnd uint64) {
	r := regions[i]
	replacement := &Region{Start: r.Start, Data: r.Data, Name: r.Name, ROEnd: readOnlyEnd}
	regions[i] = replacement
	if m.image.Load() == r {
		m.image.Store(replacement)
	}
}

// SetWritable lifts read-only protection (ROEnd) for any mapped region overlapping [addr, addr+length).
// Used by mprotect(..., PROT_WRITE) so runtime self-decrypting ELF libraries can patch code pages.
func (m *Memory) SetWritable(addr, length uint64) {
	if length == 0 {
		return
	}
	end := addr + length
	m.mu.Lock()
	defer m.mu.Unlock()
	var next []*Region
	for i, r := range m.Regions {
		if r.ROEnd == 0 || end <= r.Start || addr >= r.Start+r.ROEnd {
			continue
		}
		if next == nil {
			next = make([]*Region, len(m.Regions))
			copy(next, m.Regions)
		}
		var readOnlyEnd uint64
		if addr > r.Start {
			readOnlyEnd = addr - r.Start
		}
		m.replaceRegionProtection(next, i, readOnlyEnd)
	}
	if next != nil {
		m.Regions = next
		m.regionGen.Add(1)
	}
}

// HeapData returns the fixed hot prefix of the heap. Cold segments appear in
// SnapshotRegions; the returned slice remains valid when the heap grows.
func (m *Memory) HeapData() []byte  { return m.heapData }
func (m *Memory) StackData() []byte { return m.stackData }

// Slice borrows a contiguous backing buffer. Malloc allocations always fit
// in one buffer. Use ReadBytes or WriteBytes for ranges spanning segments.
func (m *Memory) Slice(addr, size uint64) ([]byte, bool) {
	r, off := m.find(addr)
	if r == nil || size > uint64(len(r.Data))-off {
		return nil, false
	}
	return r.Data[off : off+size], true
}

// WritableSlice borrows a contiguous writable backing buffer, rejecting
// addresses inside a region's read-only prefix (off < r.ROEnd).
func (m *Memory) WritableSlice(addr, size uint64) ([]byte, bool) {
	r, off := m.find(addr)
	if r == nil || off < r.ROEnd || size > uint64(len(r.Data))-off {
		return nil, false
	}
	return r.Data[off : off+size], true
}

func (m *Memory) ReadBytes(addr, size uint64) []byte {
	sl, ok := m.Slice(addr, size)
	if ok {
		return bytes.Clone(sl)
	}
	if !m.heapMapped(addr, size) {
		return nil
	}
	out := make([]byte, size)
	m.copyHeap(addr, out, false)
	return out
}

func (m *Memory) WriteBytes(addr uint64, b []byte) bool {
	r, off := m.find(addr)
	if r == nil || off < r.ROEnd {
		return false
	}
	if uint64(len(b)) <= uint64(len(r.Data))-off {
		copy(r.Data[off:], b)
		return true
	}
	if !m.heapMapped(addr, uint64(len(b))) {
		return false
	}
	m.copyHeap(addr, b, true)
	return true
}

func (m *Memory) ReadCString(addr uint64) string {
	return m.ReadCStringN(addr, math.MaxUint64)
}

// ReadCStringN stops at the first NUL or after limit bytes, even across heap segments.
func (m *Memory) ReadCStringN(addr, limit uint64) string {
	b, _ := m.CStringBytes(addr, limit)
	return string(b)
}

// CStringBytes borrows a read-only view up to limit or the first NUL.
// Only strings spanning heap segments need a copy. The result reports
// whether a terminator was found, for callers that need its address.
func (m *Memory) CStringBytes(addr, limit uint64) ([]byte, bool) {
	if addr == 0 || limit == 0 {
		return nil, false
	}
	r, off := m.find(addr)
	if r == nil {
		return nil, false
	}
	part := r.Data[off:][:min(limit, uint64(len(r.Data))-off)]
	if end := bytes.IndexByte(part, 0); end >= 0 {
		return part[:end:end], true
	}
	terminated := false
	total := uint64(len(part))
	if m.segments != nil && addr-m.heapBase < m.heapSize {
		for next := addr + total; total < limit && next-m.heapBase < m.heapSize; next = addr + total {
			r := m.segments[(next-m.heapBase)/HeapSegmentSize].Load()
			if r == nil {
				break
			}
			chunk := r.Data[:min(limit-total, uint64(len(r.Data)))]
			if end := bytes.IndexByte(chunk, 0); end >= 0 {
				terminated = true
				total += uint64(end)
				break
			}
			total += uint64(len(chunk))
		}
	}
	if total == uint64(len(part)) {
		return part[:len(part):len(part)], terminated
	}
	return m.ReadBytes(addr, total), terminated
}

func (m *Memory) Read8(addr uint64) uint8 {
	if off := addr - m.heapBase; off < uint64(len(m.heapData)) {
		return m.heapData[off]
	}
	if off := addr - m.stackBase; off < m.stackSize {
		return m.stackData[off]
	}
	r, off := m.find(addr)
	if r == nil {
		return 0
	}
	return r.Data[off]
}

func (m *Memory) Read16(addr uint64) uint16 {
	if off := addr - m.heapBase; off <= uint64(len(m.heapData))-2 {
		return binary.LittleEndian.Uint16(m.heapData[off : off+2])
	}
	if off := addr - m.stackBase; off <= m.stackSize-2 {
		return binary.LittleEndian.Uint16(m.stackData[off : off+2])
	}
	r, off := m.find(addr)
	if r == nil {
		return 0
	}
	if off+2 <= uint64(len(r.Data)) {
		return binary.LittleEndian.Uint16(r.Data[off : off+2])
	}
	var buf [2]byte
	m.readHeapSplit(addr, buf[:])
	return binary.LittleEndian.Uint16(buf[:])
}

func (m *Memory) Read32(addr uint64) uint32 {
	if off := addr - m.heapBase; off <= uint64(len(m.heapData))-4 {
		return binary.LittleEndian.Uint32(m.heapData[off : off+4])
	}
	if off := addr - m.stackBase; off <= m.stackSize-4 {
		return binary.LittleEndian.Uint32(m.stackData[off : off+4])
	}
	r, off := m.find(addr)
	if r == nil {
		return 0
	}
	if off+4 <= uint64(len(r.Data)) {
		return binary.LittleEndian.Uint32(r.Data[off : off+4])
	}
	var buf [4]byte
	m.readHeapSplit(addr, buf[:])
	return binary.LittleEndian.Uint32(buf[:])
}

func (m *Memory) Read64(addr uint64) uint64 {
	if off := addr - m.heapBase; off <= uint64(len(m.heapData))-8 {
		return binary.LittleEndian.Uint64(m.heapData[off : off+8])
	}
	if off := addr - m.stackBase; off <= m.stackSize-8 {
		return binary.LittleEndian.Uint64(m.stackData[off : off+8])
	}
	r, off := m.find(addr)
	if r == nil {
		return 0
	}
	if off+8 <= uint64(len(r.Data)) {
		return binary.LittleEndian.Uint64(r.Data[off : off+8])
	}
	var buf [8]byte
	m.readHeapSplit(addr, buf[:])
	return binary.LittleEndian.Uint64(buf[:])
}

func (m *Memory) ReadF32(addr uint64) float32 {
	return math.Float32frombits(m.Read32(addr))
}

func (m *Memory) ReadF64(addr uint64) float64 {
	return math.Float64frombits(m.Read64(addr))
}

func (m *Memory) Write8(addr uint64, v uint8) {
	if off := addr - m.heapBase; off < uint64(len(m.heapData)) {
		m.heapData[off] = v
		return
	}
	if off := addr - m.stackBase; off < m.stackSize {
		m.stackData[off] = v
		return
	}
	r, off := m.find(addr)
	if r != nil && (r.ROEnd == 0 || off >= r.ROEnd) {
		r.Data[off] = v
	}
}

func (m *Memory) Write16(addr uint64, v uint16) {
	if off := addr - m.heapBase; off <= uint64(len(m.heapData))-2 {
		binary.LittleEndian.PutUint16(m.heapData[off:off+2], v)
		return
	}
	if off := addr - m.stackBase; off <= m.stackSize-2 {
		binary.LittleEndian.PutUint16(m.stackData[off:off+2], v)
		return
	}
	r, off := m.find(addr)
	if r == nil || off < r.ROEnd {
		return
	}
	if off+2 <= uint64(len(r.Data)) {
		binary.LittleEndian.PutUint16(r.Data[off:off+2], v)
	} else if m.heapMapped(addr, 2) {
		var buf [2]byte
		binary.LittleEndian.PutUint16(buf[:], v)
		m.copyHeap(addr, buf[:], true)
	}
}

func (m *Memory) Write32(addr uint64, v uint32) {
	if off := addr - m.heapBase; off <= uint64(len(m.heapData))-4 {
		binary.LittleEndian.PutUint32(m.heapData[off:off+4], v)
		return
	}
	if off := addr - m.stackBase; off <= m.stackSize-4 {
		binary.LittleEndian.PutUint32(m.stackData[off:off+4], v)
		return
	}
	r, off := m.find(addr)
	if r == nil || off < r.ROEnd {
		return
	}
	if off+4 <= uint64(len(r.Data)) {
		binary.LittleEndian.PutUint32(r.Data[off:off+4], v)
	} else if m.heapMapped(addr, 4) {
		var buf [4]byte
		binary.LittleEndian.PutUint32(buf[:], v)
		m.copyHeap(addr, buf[:], true)
	}
}

func (m *Memory) Write64(addr uint64, v uint64) {
	if off := addr - m.heapBase; off <= uint64(len(m.heapData))-8 {
		binary.LittleEndian.PutUint64(m.heapData[off:off+8], v)
		return
	}
	if off := addr - m.stackBase; off <= m.stackSize-8 {
		binary.LittleEndian.PutUint64(m.stackData[off:off+8], v)
		return
	}
	r, off := m.find(addr)
	if r == nil || off < r.ROEnd {
		return
	}
	if off+8 <= uint64(len(r.Data)) {
		binary.LittleEndian.PutUint64(r.Data[off:off+8], v)
	} else if m.heapMapped(addr, 8) {
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], v)
		m.copyHeap(addr, buf[:], true)
	}
}
