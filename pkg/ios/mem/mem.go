package mem

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
)

const (
	ImageBase   uint64 = 0x100000000
	HeapBase    uint64 = 0x200000000
	HeapSize    uint64 = 128 * 1024 * 1024 // 128 MiB guest heap
	LargeBase   uint64 = 0x220000000       // On-demand large malloc/mmap arena (reclaimed on Free/Unmap)
	StackBase   uint64 = 0x300000000
	StackSize   uint64 = 16 * 1024 * 1024 // 16 MiB guest stack region (top 4 MiB main stack + 12 MiB isolated pthread stacks)
	TLSBase     uint64 = 0x310000000
	TLSSize     uint64 = 64 * 1024
	ImportBase  uint64 = 0x700000000 // Host C/dyld symbol trampolines (4B stride)
	ObjCImpBase uint64 = 0x710000000 // Host ObjC method IMP trampolines (4B stride)
	ObjCClsBase uint64 = 0x720000000 // Host ObjC Class object region
	ObjCClsSize uint64 = 2 * 1024 * 1024
	SentinelRet uint64 = 0x7FFF00000 // Return sentinel for CallGuest()
)

type Region struct {
	Start uint64
	Data  []byte
	Name  string
	ROEnd uint64 // bytes [0..ROEnd) are read-only (e.g. ELF PT_LOAD R-X code/rodata)
}

type Memory struct {
	mu        sync.Mutex
	AtomicMu  sync.Mutex
	Regions   []*Region
	regionGen atomic.Uint32
	heap      *Region
	heapData  []byte
	stack     *Region
	stackData []byte
	image     *Region
	heapPtr    uint64
	largePtr   uint64
	thStackPtr uint64
	allocs      map[uint64]uint64   // ptr -> aligned size
	freeList  map[uint64][]uint64 // aligned size -> reusable ptrs
	tls       *Region
	cstrPool  map[string]uint64
}

func New() *Memory {
	m := &Memory{
		allocs:   make(map[uint64]uint64),
		freeList: make(map[uint64][]uint64),
		cstrPool: make(map[string]uint64),
	}
	m.heap = m.Map(HeapBase, make([]byte, HeapSize), "heap")
	m.heapData = m.heap.Data
	m.heapPtr = HeapBase + 0x1000
	m.largePtr = LargeBase
	m.stack = m.Map(StackBase, make([]byte, StackSize), "stack")
	m.stackData = m.stack.Data
	m.thStackPtr = StackBase + 0x10000 // leave 64 KiB guard at bottom of StackBase
	m.tls = m.Map(TLSBase, make([]byte, TLSSize), "tls")
	m.Map(ObjCClsBase, make([]byte, ObjCClsSize), "objc_host_cls")
	return m
}

func (m *Memory) Map(start uint64, data []byte, name string) *Region {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := &Region{Start: start, Data: data, Name: name}
	next := make([]*Region, len(m.Regions)+1)
	copy(next, m.Regions)
	next[len(m.Regions)] = r
	m.Regions = next
	if start == ImageBase && m.image == nil {
		m.image = r
	}
	m.regionGen.Add(1)
	return r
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
	return StackBase + StackSize - 0x1000
}

// AllocThreadStack allocates an isolated guest stack inside StackBase (below the
// 4 MiB main-thread stack) with a 64 KiB guard gap, keeping thread stacks completely
// separate from malloc/free heap memory while still hitting the C++ fast stack path.
func (m *Memory) AllocThreadStack(size uint64) uint64 {
	aligned := (size + 0xfff) &^ 0xfff
	const guard uint64 = 0x10000
	const mainReserve uint64 = 4 * 1024 * 1024
	m.mu.Lock()
	if m.thStackPtr+aligned+guard <= StackBase+StackSize-mainReserve {
		base := m.thStackPtr
		m.thStackPtr += aligned + guard
		m.mu.Unlock()
		return base
	}
	m.mu.Unlock()
	return m.Malloc(aligned)
}

func (m *Memory) TLSAddr() uint64 {
	return TLSBase + 0x1000
}

func (m *Memory) Malloc(size uint64) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if size == 0 {
		size = 16
	}
	if size > 256<<20 {
		return 0
	}
	aligned := (size + 15) &^ 15
	if bucket := m.freeList[aligned]; len(bucket) > 0 {
		ptr := bucket[len(bucket)-1]
		m.freeList[aligned] = bucket[:len(bucket)-1]
		m.allocs[ptr] = aligned
		return ptr
	}
	if aligned >= 1<<20 || m.heapPtr+aligned > HeapBase+HeapSize {
		// Allocate large or overflow buffers as independent reclaimable regions
		pageLen := (aligned + 4095) &^ 4095
		ptr := (m.largePtr + 4095) &^ 4095
		m.largePtr = ptr + pageLen + 0x1000
		next := make([]*Region, len(m.Regions)+1)
		copy(next, m.Regions)
		next[len(m.Regions)] = &Region{
			Start: ptr,
			Data:  make([]byte, pageLen),
			Name:  "large-alloc",
		}
		m.Regions = next
		m.regionGen.Add(1)
		m.allocs[ptr] = pageLen
		return ptr
	}
	ptr := m.heapPtr
	m.heapPtr += aligned
	m.allocs[ptr] = aligned
	return ptr
}

func (m *Memory) Calloc(count, size uint64) uint64 {
	total := count * size
	ptr := m.Malloc(total)
	if total > 0 {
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
	if oldSize > 0 {
		if src, ok := m.Slice(ptr, oldSize); ok {
			if dst, ok := m.Slice(nptr, oldSize); ok {
				copy(dst, src)
			}
		}
	}
	return nptr
}

func (m *Memory) Free(ptr uint64) {
	if ptr == 0 {
		return
	}
	m.mu.Lock()
	if sz, ok := m.allocs[ptr]; ok {
		delete(m.allocs, ptr)
		if ptr >= LargeBase {
			for i, r := range m.Regions {
				if r.Start == ptr && r.Name == "large-alloc" {
					next := make([]*Region, 0, len(m.Regions)-1)
					next = append(next, m.Regions[:i]...)
					next = append(next, m.Regions[i+1:]...)
					m.Regions = next
					m.regionGen.Add(1)
					break
				}
			}
		} else if sz > 0 && sz <= 4*1024*1024 && len(m.freeList[sz]) < 4096 {
			m.freeList[sz] = append(m.freeList[sz], ptr)
		}
	}
	m.mu.Unlock()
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
func (m *Memory) EnsureMapped(addr, size uint64) bool {
	if addr == 0 || size == 0 || size > 64<<20 {
		return false
	}
	if _, ok := m.Slice(addr, size); ok {
		return true
	}
	start := addr &^ 4095
	end := (addr + size + 4095) &^ 4095
	m.Map(start, make([]byte, end-start), "mmap-commit")
	return true
}

func (m *Memory) Unmap(ptr uint64) {
	if ptr < LargeBase {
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
			m.regionGen.Add(1)
			break
		}
	}
	m.mu.Unlock()
}

func (m *Memory) AllocCString(s string) uint64 {
	m.mu.Lock()
	if p, ok := m.cstrPool[s]; ok {
		m.mu.Unlock()
		return p
	}
	m.mu.Unlock()
	p := m.Malloc(uint64(len(s) + 1))
	m.WriteBytes(p, append([]byte(s), 0))
	m.mu.Lock()
	m.cstrPool[s] = p
	m.mu.Unlock()
	return p
}

func (m *Memory) find(addr uint64) (*Region, uint64) {
	// Fast path for image, heap, stack (ordered by instruction-fetch & data frequency)
	if img := m.image; img != nil && addr >= img.Start && addr < img.Start+uint64(len(img.Data)) {
		return img, addr - img.Start
	}
	if addr >= HeapBase && addr < HeapBase+HeapSize {
		return m.heap, addr - HeapBase
	}
	if addr >= StackBase && addr < StackBase+StackSize {
		return m.stack, addr - StackBase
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
	if img := m.image; img != nil {
		return img.Start, img.Data
	}
	return 0, nil
}

// CodeROEnd returns the read-only byte limit of the primary executable image region.
func (m *Memory) CodeROEnd() uint64 {
	if img := m.image; img != nil {
		return img.ROEnd
	}
	return 0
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
	for _, r := range m.Regions {
		if r.ROEnd == 0 {
			continue
		}
		rStart := r.Start
		rROEnd := r.Start + r.ROEnd
		if end > rStart && addr < rROEnd {
			if addr <= rStart {
				r.ROEnd = 0
			} else if off := addr - rStart; off < r.ROEnd {
				r.ROEnd = off
			}
			m.regionGen.Add(1)
		}
	}
}

func (m *Memory) HeapData() []byte  { return m.heapData }
func (m *Memory) StackData() []byte { return m.stackData }

func (m *Memory) Slice(addr, size uint64) ([]byte, bool) {
	r, off := m.find(addr)
	if r == nil || off+size > uint64(len(r.Data)) {
		return nil, false
	}
	return r.Data[off : off+size], true
}

func (m *Memory) ReadBytes(addr, size uint64) []byte {
	sl, ok := m.Slice(addr, size)
	if !ok {
		return nil
	}
	out := make([]byte, size)
	copy(out, sl)
	return out
}

func (m *Memory) WriteBytes(addr uint64, b []byte) bool {
	r, off := m.find(addr)
	if r == nil || off+uint64(len(b)) > uint64(len(r.Data)) {
		return false
	}
	if r.ROEnd > 0 && off < r.ROEnd {
		return false
	}
	copy(r.Data[off:off+uint64(len(b))], b)
	return true
}

func (m *Memory) ReadCString(addr uint64) string {
	if addr == 0 {
		return ""
	}
	r, off := m.find(addr)
	if r == nil {
		return ""
	}
	end := off
	limit := uint64(len(r.Data))
	for end < limit && r.Data[end] != 0 {
		end++
	}
	return string(r.Data[off:end])
}

func (m *Memory) Read8(addr uint64) uint8 {
	if off := addr - HeapBase; off < HeapSize {
		return m.heapData[off]
	}
	if off := addr - StackBase; off < StackSize {
		return m.stackData[off]
	}
	r, off := m.find(addr)
	if r == nil {
		return 0
	}
	return r.Data[off]
}

func (m *Memory) Read16(addr uint64) uint16 {
	if off := addr - HeapBase; off <= HeapSize-2 {
		return binary.LittleEndian.Uint16(m.heapData[off : off+2])
	}
	if off := addr - StackBase; off <= StackSize-2 {
		return binary.LittleEndian.Uint16(m.stackData[off : off+2])
	}
	r, off := m.find(addr)
	if r == nil || off+2 > uint64(len(r.Data)) {
		return 0
	}
	return binary.LittleEndian.Uint16(r.Data[off : off+2])
}

func (m *Memory) Read32(addr uint64) uint32 {
	if off := addr - HeapBase; off <= HeapSize-4 {
		return binary.LittleEndian.Uint32(m.heapData[off : off+4])
	}
	if off := addr - StackBase; off <= StackSize-4 {
		return binary.LittleEndian.Uint32(m.stackData[off : off+4])
	}
	r, off := m.find(addr)
	if r == nil || off+4 > uint64(len(r.Data)) {
		return 0
	}
	return binary.LittleEndian.Uint32(r.Data[off : off+4])
}

func (m *Memory) Read64(addr uint64) uint64 {
	if off := addr - HeapBase; off <= HeapSize-8 {
		return binary.LittleEndian.Uint64(m.heapData[off : off+8])
	}
	if off := addr - StackBase; off <= StackSize-8 {
		return binary.LittleEndian.Uint64(m.stackData[off : off+8])
	}
	r, off := m.find(addr)
	if r == nil || off+8 > uint64(len(r.Data)) {
		return 0
	}
	return binary.LittleEndian.Uint64(r.Data[off : off+8])
}

func (m *Memory) ReadF32(addr uint64) float32 {
	return math.Float32frombits(m.Read32(addr))
}

func (m *Memory) ReadF64(addr uint64) float64 {
	return math.Float64frombits(m.Read64(addr))
}

func (m *Memory) Write8(addr uint64, v uint8) {
	if off := addr - HeapBase; off < HeapSize {
		m.heapData[off] = v
		return
	}
	if off := addr - StackBase; off < StackSize {
		m.stackData[off] = v
		return
	}
	r, off := m.find(addr)
	if r != nil && (r.ROEnd == 0 || off >= r.ROEnd) {
		r.Data[off] = v
	}
}

func (m *Memory) Write16(addr uint64, v uint16) {
	if off := addr - HeapBase; off <= HeapSize-2 {
		binary.LittleEndian.PutUint16(m.heapData[off:off+2], v)
		return
	}
	if off := addr - StackBase; off <= StackSize-2 {
		binary.LittleEndian.PutUint16(m.stackData[off:off+2], v)
		return
	}
	r, off := m.find(addr)
	if r != nil && off+2 <= uint64(len(r.Data)) && (r.ROEnd == 0 || off >= r.ROEnd) {
		binary.LittleEndian.PutUint16(r.Data[off:off+2], v)
	}
}

func (m *Memory) Write32(addr uint64, v uint32) {
	if off := addr - HeapBase; off <= HeapSize-4 {
		binary.LittleEndian.PutUint32(m.heapData[off:off+4], v)
		return
	}
	if off := addr - StackBase; off <= StackSize-4 {
		binary.LittleEndian.PutUint32(m.stackData[off:off+4], v)
		return
	}
	r, off := m.find(addr)
	if r != nil && off+4 <= uint64(len(r.Data)) && (r.ROEnd == 0 || off >= r.ROEnd) {
		binary.LittleEndian.PutUint32(r.Data[off:off+4], v)
	}
}

func (m *Memory) Write64(addr uint64, v uint64) {
	if off := addr - HeapBase; off <= HeapSize-8 {
		binary.LittleEndian.PutUint64(m.heapData[off:off+8], v)
		return
	}
	if off := addr - StackBase; off <= StackSize-8 {
		binary.LittleEndian.PutUint64(m.stackData[off:off+8], v)
		return
	}
	r, off := m.find(addr)
	if r != nil && off+8 <= uint64(len(r.Data)) && (r.ROEnd == 0 || off >= r.ROEnd) {
		binary.LittleEndian.PutUint64(r.Data[off:off+8], v)
	}
}
