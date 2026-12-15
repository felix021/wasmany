package mem

import (
	"encoding/binary"
	"math"
	"sync"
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
	mu       sync.Mutex
	AtomicMu sync.Mutex
	Regions   []*Region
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
	is32      bool
	heapBase  uint64
	heapSize  uint64
	largeBase uint64
	stackBase uint64
	stackSize uint64
	tlsBase   uint64
}

func New() *Memory {
	m := &Memory{
		allocs:    make(map[uint64]uint64),
		freeList:  make(map[uint64][]uint64),
		cstrPool:  make(map[string]uint64),
		heapBase:  HeapBase,
		heapSize:  HeapSize,
		largeBase: LargeBase,
		stackBase: StackBase,
		stackSize: StackSize,
		tlsBase:   TLSBase,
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

// New32 allocates a 32-bit guest virtual address space (< 2 GiB) for i386 Linux and Win32 PE32 execution.
func New32() *Memory {
	m := &Memory{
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

func (m *Memory) Map(start uint64, data []byte, name string) *Region {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := &Region{Start: start, Data: data, Name: name}
	m.Regions = append(m.Regions, r)
	if (start == ImageBase || start == 0x400000 || start == 0x08048000 || start == 0x140000000) && m.image == nil {
		m.image = r
	}
	return r
}

func (m *Memory) StackTop() uint64 {
	return m.stackBase + m.stackSize - 0x1000
}

// AllocThreadStack allocates an isolated guest stack inside StackBase (below the
// 4 MiB main-thread stack) with a 64 KiB guard gap, keeping thread stacks completely
// separate from malloc/free heap memory while still hitting the C++ fast stack path.
func (m *Memory) AllocThreadStack(size uint64) uint64 {
	aligned := (size + 0xfff) &^ 0xfff
	const guard uint64 = 0x10000
	const mainReserve uint64 = 4 * 1024 * 1024
	m.mu.Lock()
	if m.thStackPtr+aligned+guard <= m.stackBase+m.stackSize-mainReserve {
		base := m.thStackPtr
		m.thStackPtr += aligned + guard
		m.mu.Unlock()
		return base
	}
	m.mu.Unlock()
	return m.Malloc(aligned)
}

func (m *Memory) TLSAddr() uint64 {
	return m.tlsBase + 0x1000
}

func (m *Memory) Malloc(size uint64) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if size == 0 {
		size = 16
	}
	aligned := (size + 15) &^ 15
	if bucket := m.freeList[aligned]; len(bucket) > 0 {
		ptr := bucket[len(bucket)-1]
		m.freeList[aligned] = bucket[:len(bucket)-1]
		m.allocs[ptr] = aligned
		return ptr
	}
	if aligned >= 1<<20 || m.heapPtr+aligned > m.heapBase+m.heapSize {
		// Allocate large or overflow buffers as independent reclaimable regions
		pageLen := (aligned + 4095) &^ 4095
		ptr := (m.largePtr + 4095) &^ 4095
		m.largePtr = ptr + pageLen + 0x1000
		m.Regions = append(m.Regions, &Region{
			Start: ptr,
			Data:  make([]byte, pageLen),
			Name:  "large-alloc",
		})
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
		if ptr >= m.largeBase {
			for i, r := range m.Regions {
				if r.Start == ptr && r.Name == "large-alloc" {
					m.Regions = append(m.Regions[:i], m.Regions[i+1:]...)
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
func (m *Memory) Unmap(ptr uint64) {
	if ptr < m.largeBase {
		return
	}
	m.mu.Lock()
	delete(m.allocs, ptr)
	for i, r := range m.Regions {
		if ptr >= r.Start && ptr < r.Start+uint64(len(r.Data)) && (r.Name == "large-alloc" || r.Name == "mmap-fixed") {
			m.Regions = append(m.Regions[:i], m.Regions[i+1:]...)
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
	if addr >= m.heapBase && addr < m.heapBase+m.heapSize {
		return m.heap, addr - m.heapBase
	}
	if addr >= m.stackBase && addr < m.stackBase+m.stackSize {
		return m.stack, addr - m.stackBase
	}
	for _, r := range m.Regions {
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
	if off := addr - m.heapBase; off < m.heapSize {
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
	if off := addr - m.heapBase; off <= m.heapSize-2 {
		return binary.LittleEndian.Uint16(m.heapData[off : off+2])
	}
	if off := addr - m.stackBase; off <= m.stackSize-2 {
		return binary.LittleEndian.Uint16(m.stackData[off : off+2])
	}
	r, off := m.find(addr)
	if r == nil || off+2 > uint64(len(r.Data)) {
		return 0
	}
	return binary.LittleEndian.Uint16(r.Data[off : off+2])
}

func (m *Memory) Read32(addr uint64) uint32 {
	if off := addr - m.heapBase; off <= m.heapSize-4 {
		return binary.LittleEndian.Uint32(m.heapData[off : off+4])
	}
	if off := addr - m.stackBase; off <= m.stackSize-4 {
		return binary.LittleEndian.Uint32(m.stackData[off : off+4])
	}
	r, off := m.find(addr)
	if r == nil || off+4 > uint64(len(r.Data)) {
		return 0
	}
	return binary.LittleEndian.Uint32(r.Data[off : off+4])
}

func (m *Memory) Read64(addr uint64) uint64 {
	if off := addr - m.heapBase; off <= m.heapSize-8 {
		return binary.LittleEndian.Uint64(m.heapData[off : off+8])
	}
	if off := addr - m.stackBase; off <= m.stackSize-8 {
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
	if off := addr - m.heapBase; off < m.heapSize {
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
	if off := addr - m.heapBase; off <= m.heapSize-2 {
		binary.LittleEndian.PutUint16(m.heapData[off:off+2], v)
		return
	}
	if off := addr - m.stackBase; off <= m.stackSize-2 {
		binary.LittleEndian.PutUint16(m.stackData[off:off+2], v)
		return
	}
	r, off := m.find(addr)
	if r != nil && off+2 <= uint64(len(r.Data)) && (r.ROEnd == 0 || off >= r.ROEnd) {
		binary.LittleEndian.PutUint16(r.Data[off:off+2], v)
	}
}

func (m *Memory) Write32(addr uint64, v uint32) {
	if off := addr - m.heapBase; off <= m.heapSize-4 {
		binary.LittleEndian.PutUint32(m.heapData[off:off+4], v)
		return
	}
	if off := addr - m.stackBase; off <= m.stackSize-4 {
		binary.LittleEndian.PutUint32(m.stackData[off:off+4], v)
		return
	}
	r, off := m.find(addr)
	if r != nil && off+4 <= uint64(len(r.Data)) && (r.ROEnd == 0 || off >= r.ROEnd) {
		binary.LittleEndian.PutUint32(r.Data[off:off+4], v)
	}
}

func (m *Memory) Write64(addr uint64, v uint64) {
	if off := addr - m.heapBase; off <= m.heapSize-8 {
		binary.LittleEndian.PutUint64(m.heapData[off:off+8], v)
		return
	}
	if off := addr - m.stackBase; off <= m.stackSize-8 {
		binary.LittleEndian.PutUint64(m.stackData[off:off+8], v)
		return
	}
	r, off := m.find(addr)
	if r != nil && off+8 <= uint64(len(r.Data)) && (r.ROEnd == 0 || off >= r.ROEnd) {
		binary.LittleEndian.PutUint64(r.Data[off:off+8], v)
	}
}
