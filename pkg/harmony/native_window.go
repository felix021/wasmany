package harmony

import (
	"bytes"
	"encoding/binary"
	"image"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeWindowCalls = map[string]bool{
	"OH_NativeWindow_CreateNativeWindowFromSurfaceId":          true,
	"OH_NativeWindow_DestroyNativeWindow":                      true,
	"OH_NativeWindow_GetSurfaceId":                             true,
	"OH_NativeWindow_NativeWindowHandleOpt":                    true,
	"OH_NativeWindow_NativeWindowRequestBuffer":                true,
	"OH_NativeWindow_NativeWindowFlushBuffer":                  true,
	"OH_NativeWindow_NativeWindowAbortBuffer":                  true,
	"OH_NativeWindow_GetBufferHandleFromNative":                true,
	"OH_NativeWindow_DestroyNativeWindowBuffer":                true,
	"OH_NativeWindow_NativeObjectReference":                    true,
	"OH_NativeWindow_NativeObjectUnreference":                  true,
	"OH_NativeWindow_CreateNativeWindowBufferFromNativeBuffer": true,
	"OH_NativeWindow_NativeWindowAttachBuffer":                 true,
	"OH_NativeWindow_NativeWindowDetachBuffer":                 true,
}

const (
	windowMemoryError  = 30001000
	windowInvalid      = 40001000
	windowNoBuffer     = 40601000
	windowNoConsumer   = 41202000
	windowNotInit      = 41203000
	windowBusy         = 41206000
	windowBufferState  = 41207000
	windowInCache      = 41208000
	windowQueueFull    = 41209000
	windowNotInCache   = 41210000
	windowUnsupported  = 50102000
	windowRGBA         = 12
	windowBGRA         = 20
	windowCPUUsage     = 3 | 1<<16
	windowMaxBytes     = 16 << 20
	windowMaxWork      = 64 << 20
	windowQueueSize    = 3
	windowMaxObjects   = 64
	windowHandleSize   = 64 // AArch64 BufferHandle in native_window/buffer_handle.h
	windowObjectsBase  = 0x200000000000
	windowMappingsBase = 0x100000000000
)

type nativeWindowState struct {
	windows                        map[uint64]*nativeWindow
	buffers                        map[uint64]*nativeWindowBuffer
	storage                        map[uint64]*nativeBufferStorage
	next, nextMapping, bytes, work uint64
}

type nativeWindowConfig struct {
	width, height, format int
	usage                 uint64
}

type nativeWindow struct {
	module         *nativeModule
	surface        *arkNativeSurface
	handle         uint64
	refs           uint32
	config         nativeWindowConfig
	componentOwned bool
	buffers        [windowQueueSize]*nativeWindowBuffer
}

type nativeWindowBuffer struct {
	*nativeBufferStorage
	window        *nativeWindow
	surfaceID     uint64
	handle        uint64
	addr          uint64
	pixelAddr     uint64
	external      bool
	refs          uint32
	slot          int
	dequeued      bool
	queuedFrame   uint64
	acquiredFrame bool
}

func (cfg nativeWindowConfig) valid() bool {
	return cfg.width > 0 && cfg.height > 0 && cfg.width <= windowMaxBytes/4/cfg.height &&
		(cfg.format == windowRGBA || cfg.format == windowBGRA) && cfg.usage&^uint64(windowCPUUsage) == 0
}

func (w *nativeWindowState) newHandle() uint64 {
	w.next += 16
	return windowObjectsBase + w.next
}

func (m *nativeModule) windowCall(name string, c *arm64.CPU) {
	x := &c.X
	w := &m.window
	handle := x[0]
	x[0] = windowInvalid
	switch name {
	case "OH_NativeWindow_CreateNativeWindowFromSurfaceId":
		if out, ok := c.Mem.WritableSlice(x[1], 8); ok {
			x[0] = m.createWindow(handle, out)
		}
	case "OH_NativeWindow_DestroyNativeWindow", "OH_NativeWindow_DestroyNativeWindowBuffer",
		"OH_NativeWindow_NativeObjectReference", "OH_NativeWindow_NativeObjectUnreference":
		x[0] = m.windowReference(name, handle)
	case "OH_NativeWindow_CreateNativeWindowBufferFromNativeBuffer":
		x[0] = 0
		if storage := w.storage[handle]; storage != nil {
			if buffer := m.wrapWindowBuffer(storage); buffer != nil {
				buffer.external = true
				x[0] = buffer.handle
			}
		}
	case "OH_NativeWindow_GetBufferHandleFromNative":
		x[0] = 0
		if buffer := w.buffers[handle]; buffer != nil {
			x[0] = buffer.addr
		}
	default:
		win := w.windows[handle]
		if win == nil {
			return
		}
		if m.rt.nativeSurfaces[win.surface.id] == nil {
			x[0] = windowNoConsumer
			return
		}
		switch name {
		case "OH_NativeWindow_GetSurfaceId":
			if out, ok := c.Mem.WritableSlice(x[1], 8); ok {
				binary.LittleEndian.PutUint64(out, win.surface.id)
				x[0] = 0
			}
		case "OH_NativeWindow_NativeWindowHandleOpt":
			x[0] = windowOption(win, c)
		case "OH_NativeWindow_NativeWindowRequestBuffer":
			out, ok := c.Mem.WritableSlice(x[1], 8)
			fence, valid := c.Mem.WritableSlice(x[2], 4)
			if ok && valid {
				x[0] = m.requestWindowBuffer(win, out, fence)
			}
		case "OH_NativeWindow_NativeWindowAttachBuffer":
			x[0] = m.attachWindowBuffer(win, w.buffers[x[1]])
		case "OH_NativeWindow_NativeWindowDetachBuffer":
			buffer := w.buffers[x[1]]
			if buffer == nil || buffer.window != win || buffer.queuedFrame != 0 || buffer.acquiredFrame {
				x[0] = windowNotInCache
			} else {
				m.detachWindowBuffer(buffer)
				x[0] = 0
			}
		case "OH_NativeWindow_NativeWindowAbortBuffer", "OH_NativeWindow_NativeWindowFlushBuffer":
			buffer := w.buffers[x[1]]
			if buffer == nil || buffer.window != win || !buffer.dequeued {
				x[0] = windowBufferState
			} else if name == "OH_NativeWindow_NativeWindowAbortBuffer" {
				buffer.dequeued = false
				x[0] = 0
			} else if int32(x[2]) != -1 {
				x[0] = windowUnsupported
			} else {
				x[0] = m.flushWindowBuffer(win, buffer, c)
			}
		}
	}
}

func (m *nativeModule) createWindow(id uint64, out []byte) uint64 {
	if surface := m.rt.nativeSurfaces[id]; surface != nil {
		win := surface.producer
		if win != nil {
			if win.module != m || win.refs >= 65536 {
				return windowBusy
			}
			win.refs++
		} else {
			w := &m.window
			if len(w.windows) >= windowMaxObjects {
				return windowMemoryError
			}
			if w.windows == nil {
				w.windows = make(map[uint64]*nativeWindow)
			}
			win = &nativeWindow{module: m, surface: surface, handle: w.newHandle(), refs: 1,
				config: nativeWindowConfig{format: windowRGBA, usage: 3}}
			w.windows[win.handle] = win
			surface.producer = win
		}
		binary.LittleEndian.PutUint64(out, win.handle)
		return 0
	}
	return windowNoConsumer
}

func (m *nativeModule) windowReference(name string, handle uint64) uint64 {
	w := &m.window
	increase := name == "OH_NativeWindow_NativeObjectReference"
	if win := w.windows[handle]; win != nil && name != "OH_NativeWindow_DestroyNativeWindowBuffer" {
		if increase {
			if win.refs >= 65536 {
				return windowMemoryError
			}
			win.refs++
		} else {
			if win.componentOwned && win.refs == 1 {
				return windowInvalid
			}
			win.refs--
			if win.refs == 0 {
				m.dropWindow(win)
			}
		}
		return 0
	}
	if buffer := w.buffers[handle]; buffer != nil && name != "OH_NativeWindow_DestroyNativeWindow" {
		if increase {
			if buffer.refs >= 65536 {
				return windowMemoryError
			}
			buffer.refs++
		} else {
			if buffer.refs == 1 && buffer.window != nil && buffer.window.surface.consumer != nil {
				return windowBufferState
			}
			buffer.refs--
			if buffer.refs == 0 {
				m.freeWindowBuffer(buffer)
			}
		}
		return 0
	}
	return windowInvalid
}

func (m *nativeModule) dropWindow(win *nativeWindow) {
	delete(m.window.windows, win.handle)
	m.loseEGLWindow(win)
	win.surface.producer = nil
	for _, buffer := range win.buffers {
		if buffer != nil {
			m.detachWindowBuffer(buffer)
		}
	}
}

func (m *nativeModule) detachWindowBuffer(buffer *nativeWindowBuffer) {
	buffer.window.buffers[buffer.slot] = nil
	buffer.window, buffer.dequeued, buffer.attached = nil, false, nil
	buffer.queuedFrame, buffer.acquiredFrame = 0, false
	if buffer.external {
		buffer.surfaceID = 0
	}
	buffer.refs--
	if buffer.refs == 0 {
		m.freeWindowBuffer(buffer)
	}
}

func (m *nativeModule) freeWindowBuffer(buffer *nativeWindowBuffer) {
	if buffer.window != nil {
		buffer.window.buffers[buffer.slot] = nil
		buffer.attached = nil
	}
	m.cpu.Mem.Unmap(buffer.addr)
	m.cpu.Mem.Unmap(buffer.pixelAddr)
	m.window.bytes -= windowHandleSize
	m.rt.nativeBytes -= windowHandleSize
	delete(m.window.buffers, buffer.handle)
	buffer.windowRefs--
	m.releaseNativeBuffer(buffer.nativeBufferStorage)
}

func (m *nativeModule) mapNativeWindowBytes(raw []byte) uint64 {
	w := &m.window
	if w.nextMapping == 0 {
		w.nextMapping = windowMappingsBase
	}
	addr := w.nextMapping
	span := (uint64(len(raw)) + 4095) &^ 4095
	if addr >= windowObjectsBase-span {
		return 0
	}
	w.nextMapping += span
	m.cpu.Mem.Map(addr, raw, "mmap-fixed")
	return addr
}

func (m *nativeModule) wrapWindowBuffer(storage *nativeBufferStorage) *nativeWindowBuffer {
	w := &m.window
	if windowHandleSize > maxNativeBytes-m.rt.nativeBytes || len(w.buffers) >= windowMaxObjects {
		return nil
	}
	pixelAddr := m.mapNativeWindowBytes(storage.pixels)
	if pixelAddr == 0 {
		return nil
	}
	cfg := storage.config
	raw := make([]byte, windowHandleSize)
	le := binary.LittleEndian
	le.PutUint32(raw[0:], ^uint32(0)) // Software buffers have no fd.
	le.PutUint32(raw[4:], uint32(cfg.width))
	le.PutUint32(raw[8:], uint32(cfg.width*4))
	le.PutUint32(raw[12:], uint32(cfg.height))
	le.PutUint32(raw[16:], uint32(len(storage.pixels)))
	le.PutUint32(raw[20:], uint32(cfg.format))
	le.PutUint64(raw[24:], cfg.usage)
	le.PutUint64(raw[32:], pixelAddr)
	addr := m.mapNativeWindowBytes(raw)
	if addr == 0 {
		m.cpu.Mem.Unmap(pixelAddr)
		return nil
	}
	if w.buffers == nil {
		w.buffers = make(map[uint64]*nativeWindowBuffer)
	}
	buffer := &nativeWindowBuffer{nativeBufferStorage: storage, handle: w.newHandle(),
		addr: addr, pixelAddr: pixelAddr, refs: 1}
	storage.windowRefs++
	w.buffers[buffer.handle] = buffer
	w.bytes += windowHandleSize
	m.rt.nativeBytes += windowHandleSize
	return buffer
}

func (m *nativeModule) enqueueWindowBuffer(win *nativeWindow, buffer *nativeWindowBuffer, slot int) {
	buffer.window, buffer.slot, buffer.surfaceID = win, slot, win.surface.id
	buffer.attached, buffer.dequeued = buffer, true
	win.buffers[slot] = buffer
}

func (m *nativeModule) attachWindowBuffer(win *nativeWindow, buffer *nativeWindowBuffer) uint64 {
	if buffer == nil {
		return windowInvalid
	}
	if buffer.attached != nil {
		return windowInCache
	}
	if buffer.refs >= 65536 {
		return windowMemoryError
	}
	for i, queued := range win.buffers {
		if queued == nil {
			buffer.refs++ // The queue owns a reference in addition to the caller.
			m.enqueueWindowBuffer(win, buffer, i)
			return 0
		}
	}
	return windowQueueFull
}

func windowOption(win *nativeWindow, c *arm64.CPU) uint64 {
	x := &c.X
	cfg := &win.config
	put := func(value int) uint64 {
		out, ok := c.Mem.WritableSlice(x[2], 4)
		if !ok {
			return windowInvalid
		}
		binary.LittleEndian.PutUint32(out, uint32(value))
		return 0
	}
	switch uint32(x[1]) {
	case 0: // SET_BUFFER_GEOMETRY
		width, height := int(int32(x[2])), int(int32(x[3]))
		if width <= 0 || height <= 0 || width > windowMaxBytes/4/height {
			return windowInvalid
		}
		cfg.width, cfg.height = width, height
	case 1: // GET_BUFFER_GEOMETRY takes height, then width.
		height, hOK := c.Mem.WritableSlice(x[2], 4)
		width, wOK := c.Mem.WritableSlice(x[3], 4)
		if !hOK || !wOK {
			return windowInvalid
		}
		binary.LittleEndian.PutUint32(height, uint32(cfg.height))
		binary.LittleEndian.PutUint32(width, uint32(cfg.width))
	case 2: // GET_FORMAT
		return put(cfg.format)
	case 3: // SET_FORMAT
		format := uint32(x[2])
		if format != windowRGBA && format != windowBGRA {
			return windowUnsupported
		}
		cfg.format = int(format)
	case 4: // GET_USAGE
		out, ok := c.Mem.WritableSlice(x[2], 8)
		if !ok {
			return windowInvalid
		}
		binary.LittleEndian.PutUint64(out, cfg.usage)
	case 5: // SET_USAGE
		if x[2]&^uint64(windowCPUUsage) != 0 {
			return windowUnsupported
		}
		cfg.usage = x[2]
	case 7: // GET_STRIDE
		return put(cfg.width * 4)
	case 17: // GET_BUFFERQUEUE_SIZE
		return put(windowQueueSize)
	default:
		return windowUnsupported
	}
	return 0
}

func (m *nativeModule) requestWindowBuffer(win *nativeWindow, out, fence []byte) uint64 {
	cfg := win.config
	if cfg.width == 0 || cfg.height == 0 {
		return windowNotInit
	}
	var chosen *nativeWindowBuffer
	free := -1
	for i, buffer := range win.buffers {
		if buffer == nil {
			if free < 0 {
				free = i
			}
			continue
		}
		if buffer.dequeued || buffer.queuedFrame != 0 || buffer.acquiredFrame {
			continue
		}
		if buffer.config == cfg && chosen == nil {
			chosen = buffer
		} else if buffer.config != cfg {
			m.detachWindowBuffer(buffer)
			if free < 0 {
				free = i
			}
		}
	}
	if chosen == nil {
		if free < 0 {
			return windowNoBuffer
		}
		storage := m.allocNativeBuffer(cfg, windowHandleSize)
		if storage == nil {
			return windowMemoryError
		}
		chosen = m.wrapWindowBuffer(storage)
		if chosen == nil {
			m.releaseNativeBuffer(storage)
			return windowMemoryError
		}
		m.enqueueWindowBuffer(win, chosen, free)
	}
	chosen.dequeued = true
	binary.LittleEndian.PutUint64(out, chosen.handle)
	binary.LittleEndian.PutUint32(fence, ^uint32(0))
	return 0
}

func (m *nativeModule) flushWindowBuffer(win *nativeWindow, buffer *nativeWindowBuffer, c *arm64.CPU) uint64 {
	region, count := c.X[3], int32(c.X[4])
	var rects []byte
	if region != 0 && count != 0 {
		if count < 0 || count > 64 {
			return windowInvalid
		}
		var ok bool
		if rects, ok = c.Mem.Slice(region, uint64(count)*16); !ok {
			return windowInvalid
		}
	}
	surface, cfg := win.surface, buffer.config
	if rec := surface.imageReceiver; rec != nil {
		rec.enqueueWindowBuffer(buffer, c)
		return 0
	}
	if consumer := surface.consumer; consumer != nil {
		m.queueNativeImageFrame(consumer, buffer, c)
		return 0
	}
	bounds := image.Rect(0, 0, cfg.width, cfg.height)
	rebuild := surface.frame == nil || surface.frame.Rect != bounds
	if rebuild || len(rects) == 0 {
		rects = nil
	}
	var dirty [64]image.Rectangle
	regions := dirty[:1]
	regions[0] = bounds
	work := uint64(len(buffer.pixels))
	if len(rects) > 0 {
		dirty[0] = image.Rectangle{}
		regions, work = dirty[:count], 0
		for i := range regions {
			row := rects[i*16:]
			x := int64(int32(binary.LittleEndian.Uint32(row)))
			y := int64(int32(binary.LittleEndian.Uint32(row[4:])))
			w := int64(int32(binary.LittleEndian.Uint32(row[8:])))
			h := int64(int32(binary.LittleEndian.Uint32(row[12:])))
			if w <= 0 || h <= 0 {
				continue
			}
			x1 := x + w
			y1 := y + h
			r := image.Rect(int(max(x, 0)), int(max(y, 0)), int(min(x1, int64(cfg.width))), int(min(y1, int64(cfg.height))))
			r = r.Intersect(bounds)
			if x < int64(cfg.width) && y < int64(cfg.height) && x1 > 0 && y1 > 0 {
				regions[i] = r
				work += uint64(r.Dx() * r.Dy() * 4)
			}
		}
	}
	status := m.presentWindowPixels(surface, cfg, buffer.pixels, regions, work, buffer.premultiplied)
	if status == 0 {
		buffer.dequeued = false
	}
	return status
}

func (m *nativeModule) presentWindowPixels(surface *arkNativeSurface, cfg nativeWindowConfig, pixels []byte, regions []image.Rectangle, work uint64, premultiplied bool) uint64 {
	bounds := image.Rect(0, 0, cfg.width, cfg.height)
	rebuild := surface.frame == nil || surface.frame.Rect != bounds
	if work > windowMaxWork-m.window.work {
		return windowMemoryError
	}
	if rebuild {
		var existing uint64
		if surface.frame != nil {
			existing = uint64(len(surface.frame.Pix))
		}
		if uint64(len(pixels)) > maxNativeBytes-m.rt.nativeBytes+existing+uint64(len(surface.src)) {
			return windowMemoryError
		}
		m.rt.nativeBytes += uint64(len(pixels))
		m.rt.nativeBytes -= existing
		surface.frame = image.NewNRGBA(bounds)
	}
	m.window.work += work
	changed := rebuild
	for _, r := range regions {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			start, end := (y*cfg.width+r.Min.X)*4, (y*cfg.width+r.Max.X)*4
			dst, src := surface.frame.Pix[start:end], pixels[start:end]
			if cfg.format == windowRGBA && !premultiplied {
				if !changed && bytes.Equal(dst, src) {
					continue
				}
				changed = true
				copy(dst, src)
			} else {
				for i := 0; i < len(dst); i += 4 {
					r, g, b, a := src[i], src[i+1], src[i+2], src[i+3]
					if cfg.format == windowBGRA {
						r, b = b, r
					}
					if premultiplied && a != 255 {
						r = straightImageComponent(r, a)
						g = straightImageComponent(g, a)
						b = straightImageComponent(b, a)
					}
					changed = changed || dst[i] != r || dst[i+1] != g || dst[i+2] != b || dst[i+3] != a
					dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, a
				}
			}
		}
	}
	if changed {
		m.rt.nativeBytes -= uint64(len(surface.src))
		surface.src = ""
		m.rt.invalidateArkSnapshot()
	}
	return 0
}

func straightImageComponent(value, alpha byte) byte {
	if alpha == 0 {
		return 0
	}
	return byte(min(255, (uint32(value)*255+uint32(alpha)/2)/uint32(alpha)))
}
