package harmony

import (
	"encoding/binary"
	"fmt"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const nativeImageConsumerLibrary = "libnative_image.so"

var nativeImageConsumerCalls = map[string]bool{
	"OH_NativeImage_Create":                        true,
	"OH_NativeImage_Destroy":                       true,
	"OH_NativeImage_AcquireNativeWindow":           true,
	"OH_NativeImage_GetSurfaceId":                  true,
	"OH_NativeImage_SetOnFrameAvailableListener":   true,
	"OH_NativeImage_UnsetOnFrameAvailableListener": true,
	"OH_NativeImage_AcquireNativeWindowBuffer":     true,
	"OH_NativeImage_ReleaseNativeWindowBuffer":     true,
	"OH_NativeImage_GetTransformMatrix":            true,
	"OH_NativeImage_GetTransformMatrixV2":          true,
	"OH_ConsumerSurface_Create":                    true,
	"OH_ConsumerSurface_SetDefaultSize":            true,
	"OH_ConsumerSurface_SetDefaultUsage":           true,
}

type nativeImageConsumer struct {
	handle    uint64
	surface   *arkNativeSurface
	context   uint64
	callback  uint64
	nextFrame uint64
	notifying bool
}

func (m *nativeModule) nativeImageConsumerCall(name string, c *arm64.CPU) {
	x, memory := &c.X, c.Mem
	handle := x[0]
	x[0] = windowInvalid
	switch name {
	case "OH_NativeImage_Create", "OH_ConsumerSurface_Create":
		x[0] = m.createNativeImageConsumer()
		return
	case "OH_NativeImage_Destroy":
		x[0] = 0
		if napiWritable(memory, handle, 8) {
			if consumer := m.nativeConsumers[memory.Read64(handle)]; consumer != nil && !consumer.notifying {
				m.destroyNativeImageConsumer(consumer)
				memory.Write64(handle, 0)
			}
		}
		return
	case "OH_NativeImage_AcquireNativeWindow":
		x[0] = 0
	}
	consumer := m.nativeConsumers[handle]
	if consumer == nil || consumer.notifying {
		return
	}
	win := consumer.surface.producer
	switch name {
	case "OH_NativeImage_AcquireNativeWindow":
		x[0] = win.handle
	case "OH_NativeImage_GetSurfaceId":
		if napiWritable(memory, x[1], 8) {
			memory.Write64(x[1], consumer.surface.id)
			x[0] = 0
		}
	case "OH_NativeImage_SetOnFrameAvailableListener":
		// AAPCS64 passes the two pointer fields of the by-value listener
		// separately in X1 and X2.
		if m.image != nil && m.image.callable(x[2]) {
			consumer.context, consumer.callback = x[1], x[2]
			x[0] = 0
		}
	case "OH_NativeImage_UnsetOnFrameAvailableListener":
		consumer.context, consumer.callback = 0, 0
		x[0] = 0
	case "OH_NativeImage_AcquireNativeWindowBuffer":
		if !napiWritable(memory, x[1], 8) || !napiWritable(memory, x[2], 4) {
			return
		}
		var chosen *nativeWindowBuffer
		for _, buffer := range win.buffers {
			if buffer != nil && buffer.queuedFrame != 0 && (chosen == nil || buffer.queuedFrame < chosen.queuedFrame) {
				chosen = buffer
			}
		}
		if chosen == nil {
			x[0] = windowNoBuffer
			return
		}
		chosen.queuedFrame, chosen.acquiredFrame = 0, true
		memory.Write64(x[1], chosen.handle)
		memory.Write32(x[2], ^uint32(0))
		x[0] = 0
	case "OH_NativeImage_ReleaseNativeWindowBuffer":
		if x[1] == 0 {
			return
		}
		buffer := m.window.buffers[x[1]]
		switch {
		case buffer == nil || buffer.window != win:
			x[0] = windowNotInCache
		case !buffer.acquiredFrame:
			x[0] = windowBufferState
		case int32(x[2]) != -1:
			x[0] = windowUnsupported
		default:
			buffer.acquiredFrame = false
			x[0] = 0
		}
	case "OH_NativeImage_GetTransformMatrix", "OH_NativeImage_GetTransformMatrixV2":
		// The software window producer exposes the original full buffer.
		// Its geometry has no crop, rotation or texture-coordinate transform.
		if napiWritable(memory, x[1], 64) {
			var matrix [64]byte
			for i := 0; i < 64; i += 20 {
				binary.LittleEndian.PutUint32(matrix[i:], 0x3f800000)
			}
			memory.WriteBytes(x[1], matrix[:])
			x[0] = 0
		}
	case "OH_ConsumerSurface_SetDefaultSize":
		width, height := int(int32(x[1])), int(int32(x[2]))
		cfg := win.config
		cfg.width, cfg.height = width, height
		if cfg.valid() {
			win.config = cfg
			x[0] = 0
		}
	case "OH_ConsumerSurface_SetDefaultUsage":
		if x[1]&^uint64(windowCPUUsage) == 0 {
			win.config.usage = x[1]
			x[0] = 0
		} else {
			x[0] = windowUnsupported
		}
	}
}

func (m *nativeModule) createNativeImageConsumer() uint64 {
	rt := m.rt
	if len(rt.nativeSurfaces) >= maxArkNativeSurfaces {
		return 0
	}
	rt.nextNativeSurface++
	surface := &arkNativeSurface{id: rt.nextNativeSurface}
	if rt.nativeSurfaces == nil {
		rt.nativeSurfaces = make(map[uint64]*arkNativeSurface)
	}
	rt.nativeSurfaces[surface.id] = surface
	var out [8]byte
	if m.createWindow(surface.id, out[:]) != 0 {
		delete(rt.nativeSurfaces, surface.id)
		return 0
	}
	surface.producer.componentOwned = true // The image owns the producer window.
	consumer := &nativeImageConsumer{handle: m.window.newHandle(), surface: surface}
	surface.consumer = consumer
	if m.nativeConsumers == nil {
		m.nativeConsumers = make(map[uint64]*nativeImageConsumer)
	}
	m.nativeConsumers[consumer.handle] = consumer
	return consumer.handle
}

func (m *nativeModule) destroyNativeImageConsumer(consumer *nativeImageConsumer) {
	delete(m.nativeConsumers, consumer.handle)
	delete(m.rt.nativeSurfaces, consumer.surface.id)
	if win := consumer.surface.producer; win != nil {
		m.dropWindow(win)
	}
}

func (m *nativeModule) queueNativeImageFrame(consumer *nativeImageConsumer, buffer *nativeWindowBuffer, c *arm64.CPU) {
	consumer.nextFrame++
	buffer.queuedFrame, buffer.dequeued = consumer.nextFrame, false
	if consumer.callback == 0 || consumer.notifying {
		return
	}
	consumer.notifying = true
	_, err := c.Call(consumer.callback, consumer.context)
	consumer.notifying = false
	if err != nil {
		message := fmt.Sprintf("native image frame listener: %v", err)
		if m.ctx != nil {
			m.ctx.unsupported = message
		} else {
			m.rt.actionDiagnostic = message
		}
	}
}

// An EGL back buffer is recycled by the next draw, so copy its pixels into
// the same bounded producer queue used by NativeWindow requests.
func (m *nativeModule) queueNativeImageEGLFrame(win *nativeWindow, pixels []byte, c *arm64.CPU) bool {
	work := uint64(len(pixels))
	if work > windowMaxWork-m.window.work {
		return false
	}
	var out [8]byte
	var fence [4]byte
	if m.requestWindowBuffer(win, out[:], fence[:]) != 0 {
		return false
	}
	buffer := m.window.buffers[binary.LittleEndian.Uint64(out[:])]
	if buffer.config.format == windowRGBA {
		copy(buffer.pixels, pixels)
	} else {
		for i := 0; i < len(pixels); i += 4 {
			buffer.pixels[i], buffer.pixels[i+1], buffer.pixels[i+2], buffer.pixels[i+3] =
				pixels[i+2], pixels[i+1], pixels[i], pixels[i+3]
		}
	}
	buffer.premultiplied = false
	m.window.work += work
	m.queueNativeImageFrame(win.surface.consumer, buffer, c)
	return true
}
