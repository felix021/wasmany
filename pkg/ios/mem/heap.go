package mem

import "sync/atomic"

const (
	HeapSegmentSize  uint64 = 4 << 20
	HeapSegmentCount        = HeapSize / HeapSegmentSize
)

type heapSegments [HeapSegmentCount]atomic.Pointer[Region]

// LockHeapMap pins the committed heap layout across a native execution quantum.
// Acquiring it before reading the region generation prevents a concurrent
// malloc from publishing an address the native CPU's current map cannot see.
func (m *Memory) LockHeapMap() {
	if m.segments != nil {
		m.heapMapMu.RLock()
	}
}

func (m *Memory) UnlockHeapMap() {
	if m.segments != nil {
		m.heapMapMu.RUnlock()
	}
}

func (m *Memory) commitHeapSegment(index uint64) *Region {
	// The allocator lock protects this check and the region list.
	p := &m.segments[index]
	if r := p.Load(); r != nil {
		return r
	}
	r := &Region{Start: m.heapBase + index*HeapSegmentSize, Data: make([]byte, HeapSegmentSize), Name: "heap"}
	m.addRegionLocked(r)
	p.Store(r)
	m.regionGen.Add(1)
	return r
}

// commitHeapRange backs the part of [start, end) that belongs to the heap.
func (m *Memory) commitHeapRange(start, end uint64) {
	start = max(start, m.heapBase)
	end = min(end, m.heapBase+m.heapSize)
	if start >= end {
		return
	}
	for i, last := (start-m.heapBase)/HeapSegmentSize, (end-1-m.heapBase)/HeapSegmentSize; i <= last; i++ {
		m.commitHeapSegment(i)
	}
}

func (m *Memory) heapMapped(addr, size uint64) bool {
	off := addr - m.heapBase
	if m.segments == nil || off >= m.heapSize || size == 0 || size > m.heapSize-off {
		return false
	}
	for i, last := off/HeapSegmentSize, (off+size-1)/HeapSegmentSize; i <= last; i++ {
		if m.segments[i].Load() == nil {
			return false
		}
	}
	return true
}

// copyHeap is used only after checking the entire range. Heap backing never
// moves or disappears, so the checked segments remain valid through the copy.
func (m *Memory) copyHeap(addr uint64, data []byte, write bool) {
	off := addr - m.heapBase
	for len(data) > 0 {
		r := m.segments[off/HeapSegmentSize].Load()
		part := r.Data[off%HeapSegmentSize:]
		n := min(len(part), len(data))
		if write {
			copy(part, data[:n])
		} else {
			copy(data[:n], part)
		}
		off += uint64(n)
		data = data[n:]
	}
}

func (m *Memory) readHeapSplit(addr uint64, dst []byte) {
	if m.heapMapped(addr, uint64(len(dst))) {
		m.copyHeap(addr, dst, false)
	}
}

type heapTail struct{ start, end uint64 }

func (m *Memory) allocHeapTail(size, align uint64) uint64 {
	for i, tail := range m.heapTails {
		ptr := (tail.start + align - 1) &^ (align - 1)
		end := ptr + size
		if end > tail.end {
			continue
		}
		if end == tail.end {
			last := len(m.heapTails) - 1
			m.heapTails[i] = m.heapTails[last]
			m.heapTails = m.heapTails[:last]
		} else {
			m.heapTails[i].start = end
		}
		return ptr
	}
	return 0
}
