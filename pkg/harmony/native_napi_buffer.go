package harmony

import (
	"runtime"
	"sync"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	napiBufferBase      = 0x610000000000
	napiBufferEnd       = 0x620000000000
	maxNapiBufferBytes  = 32 << 20
	maxNapiBufferStores = 512
	maxNapiBufferMaps   = 1024
)

// A cleanup can keep the accounting alive without rooting Runtime and its
// live ArkTS objects.
type napiBufferArena struct {
	mu                      sync.Mutex
	next                    uint64
	bytes, stores, mappings int
}

type napiBufferBacking struct {
	arena *napiBufferArena
	size  int
	maps  map[*mem.Memory]uint64
}

func releaseNapiBuffer(backing *napiBufferBacking) {
	arena := backing.arena
	arena.mu.Lock()
	defer arena.mu.Unlock()
	for memory, addr := range backing.maps {
		memory.Unmap(addr)
	}
	arena.mappings -= len(backing.maps)
	arena.bytes -= backing.size
	arena.stores--
}

// Each module has its own guest address map. Exposing an ArkTS ArrayBuffer to
// another module maps the same bytes into that module without copying.
func (m *nativeModule) mapNapiBuffer(buffer *arkByteBuffer, mapData bool) (uint64, bool) {
	mapData = mapData && len(buffer.data) > 0
	if m.rt.napiBuffers == nil {
		m.rt.napiBuffers = &napiBufferArena{next: napiBufferBase}
	}
	arena := m.rt.napiBuffers
	memory := m.cpu.Mem
	arena.mu.Lock()
	defer arena.mu.Unlock()
	backing := buffer.native
	if backing != nil && backing.arena != arena {
		return 0, false
	}
	if backing != nil && mapData {
		if addr := backing.maps[memory]; addr != 0 {
			return addr, true
		}
	}
	span, addr := uint64(0), arena.next
	if mapData {
		span = napiBufferSpan(len(buffer.data))
		if !arena.canMap(span) {
			return 0, false
		}
	}
	if backing == nil {
		if arena.stores >= maxNapiBufferStores || len(buffer.data) > maxNapiBufferBytes-arena.bytes {
			return 0, false
		}
		backing = &napiBufferBacking{arena: arena, size: len(buffer.data)}
		buffer.native = backing
		arena.bytes += len(buffer.data)
		arena.stores++
		runtime.AddCleanup(buffer, releaseNapiBuffer, backing)
	}
	if !mapData {
		return 0, true
	}
	memory.Map(addr, buffer.data, "mmap-fixed")
	if backing.maps == nil {
		backing.maps = make(map[*mem.Memory]uint64)
	}
	backing.maps[memory] = addr
	arena.next += span
	arena.mappings++
	return addr, true
}

func napiWritable(memory *mem.Memory, ptr, size uint64) bool {
	if ptr == 0 {
		return false
	}
	_, ok := memory.Slice(ptr, size)
	return ok && memory.WriteBytes(ptr, nil)
}

func napiOptional(memory *mem.Memory, ptr, size uint64) bool {
	return ptr == 0 || napiWritable(memory, ptr, size)
}

func (m *nativeModule) napiBuffer(name string, c *arm64.CPU, v pandaVal, valid bool) uint64 {
	x, memory := &c.X, c.Mem
	if name == "napi_create_arraybuffer" {
		if x[1] > maxArkBufferBytes || !napiOptional(memory, x[2], 8) || !napiWritable(memory, x[3], 8) {
			return napiInvalidArg
		}
		if !m.canAllocateNapiBuffer(int(x[1]), x[2] != 0) {
			return napiGenericFailure
		}
		value := newArkArrayBuffer(make([]byte, int(x[1])))
		addr, ok := m.mapNapiBuffer(value.byteBuffer(), x[2] != 0)
		if !ok {
			return napiGenericFailure
		}
		if x[2] != 0 {
			memory.Write64(x[2], addr)
		}
		memory.Write64(x[3], m.handle(value))
		return 0
	}
	if name == "napi_create_dataview" {
		array, found := m.value(x[2])
		if !found || !napiWritable(memory, x[4], 8) {
			return napiInvalidArg
		}
		if !array.isArrayBuffer() {
			return napiArrayBufferExpected
		}
		size := uint64(len(array.byteBuffer().data))
		if x[3] > size || x[1] > size-x[3] {
			return napiInvalidArg
		}
		memory.Write64(x[4], m.handle(newArkDataView(array, int(x[1]), int(x[3]))))
		return 0
	}
	if name == "napi_create_typedarray" {
		array, found := m.value(x[3])
		kind := uint32(x[1])
		if !found || kind >= uint32(len(arkTypedArrayTypes)) || !napiWritable(memory, x[5], 8) {
			return napiInvalidArg
		}
		if !array.isArrayBuffer() {
			return napiArrayBufferExpected
		}
		size, step := uint64(len(array.byteBuffer().data)), uint64(arkTypedArrayTypes[kind].size)
		if x[4] > size || x[4]%step != 0 || x[2] > (size-x[4])/step {
			return napiInvalidArg
		}
		memory.Write64(x[5], m.handle(newArkTypedArray(array, int(kind), int(x[2]), int(x[4]))))
		return 0
	}
	if !valid {
		return napiInvalidArg
	}
	switch name {
	case "napi_is_arraybuffer", "napi_is_typedarray", "napi_is_dataview":
		if !napiWritable(memory, x[2], 1) {
			return napiInvalidArg
		}
		match := name == "napi_is_arraybuffer" && v.isArrayBuffer() ||
			name == "napi_is_typedarray" && v.isTypedArray() ||
			name == "napi_is_dataview" && v.isDataView()
		memory.Write8(x[2], byte(pandaBool(match).i))
	case "napi_get_dataview_info":
		if !v.isDataView() {
			return napiInvalidArg
		}
		for _, ptr := range x[2:6] {
			if !napiOptional(memory, ptr, 8) {
				return napiInvalidArg
			}
		}
		dv := v.byteBuffer().dataView
		if x[3] != 0 {
			backing := dv.buffer.byteBuffer()
			addr, ok := m.mapNapiBuffer(backing, true)
			if !ok {
				return napiGenericFailure
			}
			if addr != 0 {
				addr += uint64(dv.offset)
			}
			memory.Write64(x[3], addr)
		}
		if x[2] != 0 {
			memory.Write64(x[2], uint64(dv.length))
		}
		if x[4] != 0 {
			memory.Write64(x[4], m.handle(dv.buffer))
		}
		if x[5] != 0 {
			memory.Write64(x[5], uint64(dv.offset))
		}
	case "napi_get_arraybuffer_info":
		if !v.isArrayBuffer() {
			return napiArrayBufferExpected
		}
		if !napiOptional(memory, x[2], 8) || !napiOptional(memory, x[3], 8) {
			return napiInvalidArg
		}
		if x[2] != 0 {
			addr, ok := m.mapNapiBuffer(v.byteBuffer(), true)
			if !ok {
				return napiGenericFailure
			}
			memory.Write64(x[2], addr)
		}
		if x[3] != 0 {
			memory.Write64(x[3], uint64(len(v.byteBuffer().data)))
		}
	case "napi_get_typedarray_info":
		if !v.isTypedArray() || !napiOptional(memory, x[2], 4) {
			return napiInvalidArg
		}
		for _, ptr := range x[3:7] {
			if !napiOptional(memory, ptr, 8) {
				return napiInvalidArg
			}
		}
		view := v.byteBuffer().view
		if x[4] != 0 {
			addr, ok := m.mapNapiBuffer(view.buffer.byteBuffer(), true)
			if !ok {
				return napiGenericFailure
			}
			memory.Write64(x[4], addr+uint64(view.offset))
		}
		if x[2] != 0 {
			memory.Write32(x[2], uint32(view.kind))
		}
		if x[3] != 0 {
			memory.Write64(x[3], uint64(view.count))
		}
		if x[5] != 0 {
			memory.Write64(x[5], m.handle(view.buffer))
		}
		if x[6] != 0 {
			memory.Write64(x[6], uint64(view.offset))
		}
	}
	return 0
}

func napiBufferSpan(size int) uint64 { return (uint64(size) + 4095) &^ 4095 }

func (a *napiBufferArena) canMap(span uint64) bool {
	return a.mappings < maxNapiBufferMaps && a.next < napiBufferEnd && span <= napiBufferEnd-a.next
}

func (m *nativeModule) canAllocateNapiBuffer(size int, mapData bool) bool {
	if m.rt.napiBuffers == nil {
		return true
	}
	arena := m.rt.napiBuffers
	arena.mu.Lock()
	defer arena.mu.Unlock()
	return arena.stores < maxNapiBufferStores && size <= maxNapiBufferBytes-arena.bytes &&
		(!mapData || size == 0 || arena.canMap(napiBufferSpan(size)))
}
