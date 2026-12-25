package elfjni

import "github.com/felix021/wasmany/pkg/ios/mem"

const (
	mmapPage      = 4096
	mmapFixed     = 0x10
	mmapRegion    = "mmap-fixed" // recognized by Memory.Unmap
	mmapCommit    = "mmap-commit"
	mmapCommitMax = 64 << 20
	mmapAllocMax  = 256 << 20
)

type mmapSpan struct {
	start, end uint64
}

// Small mmap allocations share the segmented malloc heap. The CPU maps
// whole heap segments, so holes here only affect mmap bookkeeping. Removing
// the last live subrange returns the allocation to the heap.
type mmapBacking struct {
	raw, end uint64
	live     []mmapSpan
}

func mmapLength(length uint64) uint64 {
	if length > ^uint64(0)-(mmapPage-1) {
		return 0
	}
	return (length + mmapPage - 1) &^ (mmapPage - 1)
}

func isMmapRegion(region *mem.Region) bool {
	return region.Name == mmapRegion || region.Name == mmapCommit
}

func (r *Runtime) guestMmap(addr, length uint64, prot, flags uint32, fd int32, offset int64) (uint64, int32) {
	size := mmapLength(length)
	if size == 0 {
		return 0, errEINVAL
	}
	fixed := flags&mmapFixed != 0
	if fixed && (addr == 0 || addr&(mmapPage-1) != 0 || addr+size <= addr) {
		return 0, errEINVAL
	}
	if fixed && addr+size > mem.ImportBase {
		return 0, errENOMEM
	}

	r.mmapMu.Lock()
	defer r.mmapMu.Unlock()

	// Reserve huge address cages without committing backing up front.
	virtual := fd < 0 && (prot == 0 || size > mmapCommitMax)
	if !fixed && virtual {
		return r.reserveMmap(size)
	}

	if size > mmapAllocMax && !virtual {
		return 0, errENOMEM
	}
	var data []byte
	switch {
	case fixed && addr < mem.LargeBase:
		// Allow self-unpacking ELF segments (e.g. UPX / custom loaders) in [ImageBase..HeapBase)
		// as well as subranges of existing heap mmapBackings.
		for base, mapping := range r.mmapBackings {
			if addr >= base && addr+size <= mapping.end {
				data, _ = r.Mem.Slice(addr, size)
				clear(data)
				mapping.add(addr, addr+size)
				r.Mem.InvalidateCode(addr, addr+size)
				break
			}
		}
		if data == nil && addr >= mem.ImageBase && addr+size <= mem.HeapBase {
			r.Mem.SetWritable(addr, size)
			if sl, ok := r.Mem.Slice(addr, size); ok {
				data = sl
				clear(data)
				r.Mem.InvalidateCode(addr, addr+size)
			} else {
				data = make([]byte, size)
				r.Mem.MapExact(addr, data, mmapRegion)
			}
		}
		if data == nil {
			return 0, errENOMEM
		}
	case fixed:
		_, regions := r.Mem.SnapshotRegions()
		for _, region := range regions {
			if addr < region.Start+uint64(len(region.Data)) && addr+size > region.Start && !isMmapRegion(region) {
				return 0, errENOMEM
			}
		}
		if virtual {
			r.unmapMmapRegions(regions, addr, addr+size)
			return addr, 0
		}
		data = make([]byte, size)
	default:
		var errno int32
		addr, data, errno = r.allocateMmap(size)
		if errno != 0 {
			return 0, errno
		}
	}

	if fd >= 0 {
		if f := r.getFD(fd); f != nil {
			f.mu.Lock()
			if offset >= 0 && offset < int64(len(f.Data)) {
				copy(data[:length], f.Data[offset:])
			}
			f.mu.Unlock()
		}
	}
	if fixed && addr >= mem.LargeBase {
		r.Mem.MapExact(addr, data, mmapRegion)
	}
	return addr, 0
}

// Called with mmapMu held. Virtual addresses for these mappings share the
// demand arena with malloc, below host symbol trampolines.
func (r *Runtime) reserveMmap(size uint64) (uint64, int32) {
	if size > mem.ImportBase-mem.LargeBase {
		return 0, errENOMEM
	}
	addr := r.Mem.ReserveVirtual(size)
	if addr < mem.LargeBase || addr > mem.ImportBase-size {
		return 0, errENOMEM
	}
	return addr, 0
}

func (r *Runtime) allocateMmap(size uint64) (uint64, []byte, int32) {
	if size+mmapPage >= 1<<20 {
		addr, errno := r.reserveMmap(size)
		if errno != 0 {
			return 0, nil, errno
		}
		data := make([]byte, size)
		r.Mem.Map(addr, data, mmapRegion)
		return addr, data, 0
	}

	// Preserve the fast heap path for frequent small mappings without
	// using a slot in the ARM64 engine's fixed extra-region table.
	raw := r.Mem.Calloc(1, size+mmapPage)
	if raw == 0 {
		return 0, nil, errENOMEM
	}
	addr := (raw + mmapPage - 1) &^ (mmapPage - 1)
	data, _ := r.Mem.Slice(addr, size)
	if raw >= mem.LargeBase {
		// The shared heap is full. Publish a standalone mmap region.
		r.Mem.Free(raw)
		r.Mem.Map(addr, data, mmapRegion)
	} else {
		if r.mmapBackings == nil {
			r.mmapBackings = make(map[uint64]*mmapBacking)
		}
		r.mmapBackings[addr] = &mmapBacking{raw: raw, end: addr + size, live: []mmapSpan{{addr, addr + size}}}
	}
	return addr, data, 0
}

func (r *Runtime) guestMremap(oldAddr, oldSize, newSize uint64) (uint64, int32) {
	oldAligned := mmapLength(oldSize)
	size := mmapLength(newSize)
	if oldAddr == 0 || oldAddr&(mmapPage-1) != 0 || oldAligned == 0 || size == 0 {
		return 0, errEINVAL
	}
	if size > mmapAllocMax {
		return 0, errENOMEM
	}
	copyLen := min(oldSize, newSize)
	r.mmapMu.Lock()
	defer r.mmapMu.Unlock()

	if copyLen > 0 {
		if _, ok := r.Mem.Slice(oldAddr, copyLen); !ok {
			return 0, errEINVAL
		}
	}
	addr, dst, errno := r.allocateMmap(size)
	if errno != 0 {
		return 0, errno
	}
	if copyLen > 0 {
		src, ok := r.Mem.Slice(oldAddr, copyLen)
		if !ok {
			_ = r.guestMunmapLocked(addr, size)
			return 0, errEINVAL
		}
		copy(dst, src)
	}
	if oldAddr != addr {
		_ = r.guestMunmapLocked(oldAddr, oldSize)
	}
	return addr, 0
}

// add merges a fixed remap back into the heap backing's live subranges.
func (m *mmapBacking) add(start, end uint64) {
	merged := make([]mmapSpan, 0, len(m.live)+1)
	for _, span := range m.live {
		switch {
		case span.end < start:
			merged = append(merged, span)
		case span.start > end:
			merged = append(merged, mmapSpan{start, end})
			start, end = span.start, span.end
		default:
			start, end = min(start, span.start), max(end, span.end)
		}
	}
	m.live = append(merged, mmapSpan{start, end})
}

func (m *mmapBacking) remove(start, end uint64) {
	// The common case releases the whole backing in one operation.
	if len(m.live) == 1 && start <= m.live[0].start && end >= m.live[0].end {
		m.live = nil
		return
	}
	remaining := make([]mmapSpan, 0, len(m.live)+1)
	for _, span := range m.live {
		if span.start < start {
			remaining = append(remaining, mmapSpan{span.start, min(span.end, start)})
		}
		if span.end > end {
			remaining = append(remaining, mmapSpan{max(span.start, end), span.end})
		}
	}
	m.live = remaining
}

// guestMunmap is shared by libc and direct SVC. Unmapped pages within the
// range are allowed, and storage owned by malloc, JNI or ELF stays intact.
func (r *Runtime) guestMunmap(addr, length uint64) int32 {
	r.mmapMu.Lock()
	defer r.mmapMu.Unlock()
	return r.guestMunmapLocked(addr, length)
}

func (r *Runtime) guestMunmapLocked(addr, length uint64) int32 {
	size := mmapLength(length)
	end := addr + size
	if addr&(mmapPage-1) != 0 || size == 0 || end <= addr {
		return errEINVAL
	}

	if addr < mem.LargeBase {
		if mapping := r.mmapBackings[addr]; mapping != nil && mapping.end == end {
			delete(r.mmapBackings, addr)
			r.Mem.Free(mapping.raw)
		} else {
			for base, mapping := range r.mmapBackings {
				if addr >= mapping.end || end <= base {
					continue
				}
				mapping.remove(addr, end)
				if len(mapping.live) == 0 {
					delete(r.mmapBackings, base)
					r.Mem.Free(mapping.raw)
				}
			}
		}
	}
	if end > mem.LargeBase {
		_, regions := r.Mem.SnapshotRegions()
		r.unmapMmapRegions(regions, addr, end)
	}
	return 0
}

func (r *Runtime) unmapMmapRegions(regions []*mem.Region, start, end uint64) {
	for _, region := range regions {
		if !isMmapRegion(region) || region.Start < mem.LargeBase {
			continue
		}
		lo := max(start, region.Start)
		hi := min(end, region.Start+uint64(len(region.Data)))
		if lo >= hi {
			continue
		}
		if lo != region.Start || hi-lo != uint64(len(region.Data)) || region.Name != mmapRegion {
			// Isolate precisely the pages being removed. The surviving
			// ranges continue to alias their original bytes, even when an
			// ARM64 CPU still holds the previous region snapshot.
			r.Mem.MapExact(lo, region.Data[lo-region.Start:hi-region.Start], mmapRegion)
		}
		r.Mem.Unmap(lo)
	}
}

func (r *Runtime) guestMprotect(addr, length uint64, prot uint32) {
	r.mmapMu.Lock()
	defer r.mmapMu.Unlock()
	if prot&3 != 0 && length > 0 && length <= mmapCommitMax {
		r.Mem.EnsureMapped(addr, length)
	}
	if prot&2 != 0 {
		r.Mem.SetWritable(addr, length)
	}
}
