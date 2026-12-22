package harmony

import (
	"encoding/binary"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeBufferCalls = map[string]bool{
	"OH_NativeBuffer_Alloc":                  true,
	"OH_NativeBuffer_Reference":              true,
	"OH_NativeBuffer_Unreference":            true,
	"OH_NativeBuffer_GetConfig":              true,
	"OH_NativeBuffer_Map":                    true,
	"OH_NativeBuffer_Unmap":                  true,
	"OH_NativeBuffer_GetSeqNum":              true,
	"OH_NativeBuffer_FromNativeWindowBuffer": true,
}

const (
	nativeBufferConfigSize = 20
	nativeBufferCPURead    = 1 << 0
)

// Pixel storage can outlive either public wrapper. Map and BufferHandle use
// separate guest addresses, so Unmap revokes CPU access through Map without
// changing the producer's mapping or copying the pixels.
type nativeBufferStorage struct {
	owner            *nativeModule
	imported         *nativeBufferStorage
	pixelMapAddr     uint64
	pixelMapLocks    uint32
	allPixelMapLocks uint32 // All module views, kept on the original storage.
	config           nativeWindowConfig
	pixels           []byte
	handle           uint64
	mapAddr          uint64
	seq              uint32
	nativeRefs       uint32
	windowRefs       uint32
	pixelRefs        uint32
	premultiplied    bool
	mapDepth         uint32
	attached         *nativeWindowBuffer
}

func (m *nativeModule) bufferCall(name string, c *arm64.CPU) {
	x, w := &c.X, &m.window
	if name == "OH_NativeBuffer_Alloc" {
		address := x[0]
		x[0] = 0
		raw, ok := c.Mem.Slice(address, nativeBufferConfigSize)
		if !ok {
			return
		}
		le := binary.LittleEndian
		cfg := nativeWindowConfig{width: int(int32(le.Uint32(raw))), height: int(int32(le.Uint32(raw[4:]))),
			format: int(le.Uint32(raw[8:])), usage: uint64(le.Uint32(raw[12:]))}
		stride := int32(le.Uint32(raw[16:]))
		if !cfg.valid() || stride != 0 && int(stride) != cfg.width*4 {
			return
		}
		if storage := m.allocNativeBuffer(cfg, 0); storage != nil {
			storage.nativeRefs = 1
			x[0] = storage.handle
		}
		return
	}
	if name == "OH_NativeBuffer_FromNativeWindowBuffer" {
		buffer := w.buffers[x[0]]
		x[0] = windowInvalid
		if out, ok := c.Mem.WritableSlice(x[1], 8); ok && buffer != nil {
			// Conversion borrows the backing object from the window buffer.
			binary.LittleEndian.PutUint64(out, buffer.nativeBufferStorage.handle)
			x[0] = 0
		}
		return
	}
	storage := w.storage[x[0]]
	x[0] = windowInvalid
	if name == "OH_NativeBuffer_GetSeqNum" {
		x[0] = 0
		if storage != nil {
			x[0] = uint64(storage.seq)
		}
		return
	}
	if storage == nil {
		return
	}
	switch name {
	case "OH_NativeBuffer_Reference":
		if storage.nativeRefs >= 65536 {
			x[0] = windowMemoryError
			return
		}
		storage.nativeRefs++
	case "OH_NativeBuffer_Unreference":
		if storage.nativeRefs == 0 {
			return
		}
		storage.nativeRefs--
		m.releaseNativeBuffer(storage)
	case "OH_NativeBuffer_GetConfig":
		out, ok := c.Mem.WritableSlice(x[1], nativeBufferConfigSize)
		if !ok {
			return
		}
		le, cfg := binary.LittleEndian, storage.config
		le.PutUint32(out, uint32(cfg.width))
		le.PutUint32(out[4:], uint32(cfg.height))
		le.PutUint32(out[8:], uint32(cfg.format))
		le.PutUint32(out[12:], uint32(cfg.usage))
		le.PutUint32(out[16:], uint32(cfg.width*4))
	case "OH_NativeBuffer_Map":
		out, ok := c.Mem.WritableSlice(x[1], 8)
		if !ok {
			return
		}
		if storage.config.usage&nativeBufferCPURead == 0 {
			x[0] = windowUnsupported
			return
		}
		if storage.mapDepth >= 65536 {
			x[0] = windowMemoryError
			return
		}
		if storage.mapDepth == 0 {
			storage.mapAddr = m.mapNativeWindowBytes(storage.pixels)
			if storage.mapAddr == 0 {
				x[0] = windowMemoryError
				return
			}
		}
		storage.mapDepth++
		binary.LittleEndian.PutUint64(out, storage.mapAddr)
	case "OH_NativeBuffer_Unmap":
		if storage.mapDepth == 0 {
			x[0] = windowBufferState
			return
		}
		storage.mapDepth--
		if storage.mapDepth == 0 {
			m.cpu.Mem.Unmap(storage.mapAddr)
			storage.mapAddr = 0
		}
	}
	x[0] = 0
}

func (m *nativeModule) allocNativeBuffer(cfg nativeWindowConfig, overhead uint64) *nativeBufferStorage {
	w := &m.window
	n := uint64(cfg.width * cfg.height * 4)
	if len(w.storage) >= windowMaxObjects || n+overhead > maxNativeBytes-m.rt.nativeBytes ||
		m.rt.nextNativeBufferSeq == ^uint32(0) {
		return nil
	}
	if w.storage == nil {
		w.storage = make(map[uint64]*nativeBufferStorage)
	}
	m.rt.nextNativeBufferSeq++
	storage := &nativeBufferStorage{owner: m, config: cfg, pixels: make([]byte, n),
		handle: w.newHandle(), seq: m.rt.nextNativeBufferSeq}
	w.storage[storage.handle] = storage
	w.bytes += n
	m.rt.nativeBytes += n
	return storage
}

func (m *nativeModule) releaseNativeBuffer(storage *nativeBufferStorage) {
	if storage.nativeRefs != 0 || storage.windowRefs != 0 || storage.pixelRefs != 0 {
		return
	}
	if m.cpu != nil {
		m.cpu.Mem.Unmap(storage.mapAddr)
	}
	delete(m.window.storage, storage.handle)
	if owner := storage.imported; owner != nil {
		owner.pixelRefs--
		owner.owner.releaseNativeBuffer(owner)
		return
	}
	n := uint64(len(storage.pixels))
	m.window.bytes -= n
	m.rt.nativeBytes -= n
}

func (s *nativeBufferStorage) original() *nativeBufferStorage {
	if s.imported != nil {
		return s.imported
	}
	return s
}

// Import the same backing in another module's guest address space. Guest
// handles and mappings are local; the physical pixels and sequence are shared.
func (m *nativeModule) importPixelBuffer(src *nativeBufferStorage) *nativeBufferStorage {
	origin := src.original()
	if origin.owner == m {
		return origin
	}
	for _, existing := range m.window.storage {
		if existing.imported == origin {
			return existing
		}
	}
	w := &m.window
	if len(w.storage) >= windowMaxObjects {
		return nil
	}
	if w.storage == nil {
		w.storage = make(map[uint64]*nativeBufferStorage)
	}
	buffer := &nativeBufferStorage{
		owner: m, imported: origin, config: origin.config, pixels: origin.pixels,
		handle: w.newHandle(), seq: origin.seq, premultiplied: origin.premultiplied,
	}
	origin.pixelRefs++
	w.storage[buffer.handle] = buffer
	return buffer
}
