package mem

// VisitObjCRoots visits storage outside the runtime-owned Objective-C instances
// at an idle single-threaded guest boundary. An unscannable allocation or
// additional guest stack means the caller must abandon this collection.
func (m *Memory) VisitObjCRoots(sp, classEnd uint64, isObject func(uint64) bool, visit func([]byte)) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.is32 || sp != m.StackTop() || m.thStackPtr != StackBase+0x10000 {
		return false
	}
	for _, r := range m.Regions {
		switch {
		case r == m.stack:
			visit(r.Data[sp-r.Start:])
		case r.Start == ObjCClsBase:
			if classEnd-r.Start > uint64(len(r.Data)) {
				return false
			}
			visit(r.Data[:classEnd-r.Start])
		case r.Name == "heap" || r.Name == "large-alloc":
			// Scan live malloc ranges below, without treating dead objects
			// or the internals of an unreachable cycle as roots.
		case r.Name == "__TEXT" || r.Name == "__LINKEDIT":
			continue
		default:
			visit(r.Data)
		}
	}
	for ptr, size := range m.allocs {
		if isObject(ptr) {
			continue
		}
		if ptr >= LargeBase {
			found := false
			for _, r := range m.Regions {
				if r.Name == "large-alloc" && ptr >= r.Start && ptr < r.Start+uint64(len(r.Data)) {
					off := ptr - r.Start
					if size <= uint64(len(r.Data))-off {
						visit(r.Data[off : off+size])
						found = true
					}
					break
				}
			}
			if !found {
				return false
			}
			continue
		}
		if ptr-HeapBase >= HeapSize || m.segments == nil {
			return false
		}
		for size > 0 {
			off := ptr - HeapBase
			if off >= HeapSize {
				return false
			}
			r := m.segments[off/HeapSegmentSize].Load()
			if r == nil {
				return false
			}
			n := min(size, HeapSegmentSize-off%HeapSegmentSize)
			visit(r.Data[off%HeapSegmentSize:][:n])
			ptr += n
			size -= n
		}
	}
	return true
}

// Retire removes a small allocation without recycling its address. UIKit
// uses these addresses as IDs in asynchronous input messages.
func (m *Memory) Retire(ptr uint64) {
	if ptr-HeapBase >= HeapSize {
		return
	}
	m.mu.Lock()
	delete(m.allocs, ptr)
	m.mu.Unlock()
}
