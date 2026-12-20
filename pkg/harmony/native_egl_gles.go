package harmony

import (
	"encoding/binary"
	"image"
	"math"

	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	glOutOfMemory        = 0x0505
	glInvalidFramebuffer = 0x0506
	glDepthBufferBit     = 0x0100
	glStencilBufferBit   = 0x0400
)

var nativeGLESCalls = map[string]bool{
	"glClearColor": true, "glClear": true, "glScissor": true, "glViewport": true,
	"glEnable": true, "glDisable": true, "glIsEnabled": true, "glColorMask": true,
	"glPixelStorei": true, "glReadPixels": true, "glGetError": true, "glGetString": true,
	"glGetIntegerv": true, "glFlush": true, "glFinish": true,
}

type nativeGLESState struct {
	error             uint32
	color             [4]byte
	mask              [4]bool
	viewport, scissor [4]int32
	scissored         bool
	pack              int32
}

func (st *nativeGLESState) fail(code uint32) {
	if st.error == 0 {
		st.error = code
	}
}

func (m *nativeModule) glesCall(name string, c *arm64.CPU) {
	e, x := &m.egl, &c.X
	if e.current == nil {
		switch name {
		case "glGetError":
			x[0], e.noContextError = uint64(e.noContextError), 0
		default:
			e.noContextError = gpu.GL_INVALID_OPERATION
			x[0] = 0
		}
		return
	}
	st := &e.current.gl
	switch name {
	case "glClearColor":
		for i := range st.color {
			v := float64(c.GetS(uint32(i)))
			if math.IsNaN(v) {
				v = 0
			}
			st.color[i] = byte(math.Round(min(max(v, 0), 1) * 255))
		}
	case "glClear":
		m.clearGLES(st, uint32(x[0]))
	case "glScissor", "glViewport":
		rect := [4]int32{int32(x[0]), int32(x[1]), int32(x[2]), int32(x[3])}
		if rect[2] < 0 || rect[3] < 0 {
			st.fail(gpu.GL_INVALID_VALUE)
		} else if name == "glScissor" {
			st.scissor = rect
		} else {
			rect[2], rect[3] = min(rect[2], eglMaxDimension), min(rect[3], eglMaxDimension)
			st.viewport = rect
		}
	case "glEnable", "glDisable", "glIsEnabled":
		cap := uint32(x[0])
		x[0] = 0
		if cap != gpu.GL_SCISSOR_TEST {
			st.fail(gpu.GL_INVALID_ENUM)
		} else if name == "glIsEnabled" {
			if st.scissored {
				x[0] = 1
			}
		} else {
			st.scissored = name == "glEnable"
		}
	case "glColorMask":
		for i := range st.mask {
			st.mask[i] = byte(x[i]) != 0
		}
	case "glPixelStorei":
		if uint32(x[0]) != gpu.GL_PACK_ALIGNMENT {
			st.fail(gpu.GL_INVALID_ENUM)
		} else {
			switch value := int32(x[1]); value {
			case 1, 2, 4, 8:
				st.pack = value
			default:
				st.fail(gpu.GL_INVALID_VALUE)
			}
		}
	case "glReadPixels":
		m.readGLESPixels(st, c)
	case "glGetError":
		x[0], st.error = uint64(st.error), 0
	case "glGetString":
		param := uint32(x[0])
		x[0] = 0
		var s string
		switch param {
		case gpu.GL_VENDOR:
			s = "WasmAny"
		case gpu.GL_RENDERER:
			s = "WasmAny RGBA8 framebuffer"
		case gpu.GL_VERSION:
			s = eglStringValues[3+e.current.version]
		case gpu.GL_EXTENSIONS:
		default:
			st.fail(gpu.GL_INVALID_ENUM)
			return
		}
		x[0] = m.eglString(s)
	case "glGetIntegerv":
		var vals [4]int32
		n := 1
		switch uint32(x[0]) {
		case gpu.GL_PACK_ALIGNMENT:
			vals[0] = st.pack
		case gpu.GL_VIEWPORT:
			vals, n = st.viewport, 4
		case gpu.GL_SCISSOR_BOX:
			vals, n = st.scissor, 4
		case gpu.GL_MAX_VIEWPORT_DIMS:
			vals, n = [4]int32{eglMaxDimension, eglMaxDimension}, 2
		case gpu.GL_RED_BITS, gpu.GL_GREEN_BITS, gpu.GL_BLUE_BITS, gpu.GL_ALPHA_BITS:
			vals[0] = 8
		case gpu.GL_DEPTH_BITS, gpu.GL_STENCIL_BITS, gpu.GL_FRAMEBUFFER_BINDING, gpu.GL_NUM_EXTENSIONS:
		default:
			st.fail(gpu.GL_INVALID_ENUM)
			return
		}
		var out [16]byte
		for i, v := range vals[:n] {
			binary.LittleEndian.PutUint32(out[i*4:], uint32(v))
		}
		if !c.Mem.WriteBytes(x[1], out[:n*4]) {
			st.fail(gpu.GL_INVALID_VALUE)
		}
	case "glFlush", "glFinish":
		// All supported GLES commands execute synchronously into CPU memory.
	}
}

func (m *nativeModule) clearGLES(st *nativeGLESState, bits uint32) {
	if bits & ^uint32(gpu.GL_COLOR_BUFFER_BIT|glDepthBufferBit|glStencilBufferBit) != 0 {
		st.fail(gpu.GL_INVALID_VALUE)
		return
	}
	surface := m.egl.draw
	if surface == nil {
		st.fail(glInvalidFramebuffer)
		return
	}
	if bits&gpu.GL_COLOR_BUFFER_BIT == 0 {
		return
	}
	if !m.resizeEGLWindow(surface) {
		st.fail(glOutOfMemory)
		return
	}
	bounds := image.Rect(0, 0, surface.width, surface.height)
	area := bounds
	if st.scissored {
		x, y := int(st.scissor[0]), int(st.scissor[1])
		right, top := x+int(st.scissor[2]), y+int(st.scissor[3])
		area = image.Rect(x, surface.height-top, right, surface.height-y).Intersect(bounds)
	}
	if area.Empty() {
		return
	}
	work := uint64(area.Dx() * area.Dy() * 4)
	if work > windowMaxWork-m.window.work {
		st.fail(glOutOfMemory)
		return
	}
	m.window.work += work
	if st.mask == [4]bool{true, true, true, true} {
		row := surface.pixels[(area.Min.Y*surface.width+area.Min.X)*4 : (area.Min.Y*surface.width+area.Max.X)*4]
		copy(row, st.color[:])
		for filled := 4; filled < len(row); filled *= 2 {
			copy(row[filled:], row[:filled])
		}
		for y := area.Min.Y + 1; y < area.Max.Y; y++ {
			copy(surface.pixels[(y*surface.width+area.Min.X)*4:], row)
		}
		return
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		row := surface.pixels[(y*surface.width+area.Min.X)*4 : (y*surface.width+area.Max.X)*4]
		for i := 0; i < len(row); i += 4 {
			for channel, enabled := range st.mask {
				if enabled {
					row[i+channel] = st.color[channel]
				}
			}
		}
	}
}

func (m *nativeModule) readGLESPixels(st *nativeGLESState, c *arm64.CPU) {
	x := &c.X
	if uint32(x[4]) != gpu.GL_RGBA || uint32(x[5]) != gpu.GL_UNSIGNED_BYTE {
		st.fail(gpu.GL_INVALID_ENUM)
		return
	}
	width, height := int64(int32(x[2])), int64(int32(x[3]))
	if width < 0 || height < 0 {
		st.fail(gpu.GL_INVALID_VALUE)
		return
	}
	if width == 0 || height == 0 {
		return
	}
	surface := m.egl.read
	if surface == nil {
		st.fail(glInvalidFramebuffer)
		return
	}
	if !m.resizeEGLWindow(surface) {
		st.fail(glOutOfMemory)
		return
	}
	rowBytes := width * 4
	stride := (rowBytes + int64(st.pack) - 1) &^ (int64(st.pack) - 1)
	if height > windowMaxBytes/stride {
		st.fail(glOutOfMemory)
		return
	}
	size := uint64(stride*(height-1) + rowBytes)
	if size > windowMaxWork-m.window.work {
		st.fail(glOutOfMemory)
		return
	}
	if _, ok := c.Mem.Slice(x[6], size); !ok {
		st.fail(gpu.GL_INVALID_VALUE)
		return
	}
	left, bottom := int64(int32(x[0])), int64(int32(x[1]))
	minX, maxX := max(left, 0), min(left+width, int64(surface.width))
	var blank []byte
	for row := int64(0); row < height; row++ {
		y := int64(surface.height) - 1 - (bottom + row)
		var pixels []byte
		if y >= 0 && y < int64(surface.height) && minX < maxX {
			offset := y * int64(surface.width) * 4
			src := surface.pixels[offset+minX*4 : offset+maxX*4]
			if maxX-minX == width {
				pixels = src
			} else {
				if blank == nil {
					blank = make([]byte, rowBytes)
				}
				copy(blank[(minX-left)*4:], src)
				pixels = blank
			}
		} else {
			if blank == nil {
				blank = make([]byte, rowBytes)
			}
			pixels = blank
		}
		if !c.Mem.WriteBytes(x[6]+uint64(row*stride), pixels) {
			st.fail(gpu.GL_INVALID_VALUE)
			return
		}
		clear(blank)
	}
	m.window.work += size
}
