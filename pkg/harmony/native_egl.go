package harmony

import (
	"encoding/binary"
	"image"
	"slices"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	nativeEGLLibrary = "libEGL.so"
	eglDisplay       = 0x680000000010
	eglConfig        = 0x680000000020
	eglStringsBase   = 0x681000000000
	eglMaxObjects    = 64
	eglMaxDimension  = 4096

	eglSuccess         = 0x3000
	eglNotInit         = 0x3001
	eglBadAlloc        = 0x3003
	eglBadAttribute    = 0x3004
	eglBadConfig       = 0x3005
	eglBadContext      = 0x3006
	eglBadDisplay      = 0x3008
	eglBadMatch        = 0x3009
	eglBadWindow       = 0x300b
	eglBadParameter    = 0x300c
	eglBadSurface      = 0x300d
	eglNone            = 0x3038
	eglHeight          = 0x3056
	eglWidth           = 0x3057
	eglRead            = 0x305a
	eglDraw            = 0x3059
	eglContextMajor    = 0x3098
	eglContextMinor    = 0x30fb
	eglOpenGLESAPI     = 0x30a0
	eglBackBuffer      = 0x3084
	eglRenderBuffer    = 0x3086
	eglSwapBehavior    = 0x3093
	eglBufferDestroyed = 0x3095
)

var nativeEGLCalls = map[string]bool{
	"eglGetDisplay": true, "eglInitialize": true, "eglTerminate": true,
	"eglGetError": true, "eglBindAPI": true, "eglQueryAPI": true, "eglQueryString": true,
	"eglChooseConfig": true, "eglGetConfigs": true, "eglGetConfigAttrib": true,
	"eglCreateContext": true, "eglDestroyContext": true, "eglQueryContext": true,
	"eglCreateWindowSurface": true, "eglCreatePbufferSurface": true, "eglDestroySurface": true, "eglQuerySurface": true,
	"eglMakeCurrent": true, "eglGetCurrentContext": true, "eglGetCurrentDisplay": true, "eglGetCurrentSurface": true,
	"eglSwapBuffers": true, "eglSwapInterval": true, "eglReleaseThread": true, "eglGetProcAddress": true,
}

type nativeEGLState struct {
	display, initialized      bool
	lastError, noContextError uint32
	next                      uint64
	contexts                  map[uint64]*nativeEGLContext
	surfaces                  map[uint64]*nativeEGLSurface
	current                   *nativeEGLContext
	draw, read                *nativeEGLSurface
	strings                   map[string]uint64
	stringBytes               uint64
}

type nativeEGLContext struct {
	handle        uint64
	version       int32
	used, deleted bool
	gl            nativeGLESState
}

type nativeEGLSurface struct {
	handle        uint64
	window        *nativeWindow
	width, height int
	pixels        []byte
	deleted       bool
}

type eglAttribute struct {
	key, value int32
}

func getEGLAttribs(memory *mem.Memory, address uint64) ([32]eglAttribute, int, bool) {
	var attributes [32]eglAttribute
	if address == 0 {
		return attributes, 0, true
	}
	for i := range attributes {
		at := address + uint64(i)*8
		key, ok := memory.Slice(at, 4)
		if !ok {
			return attributes, 0, false
		}
		name := int32(binary.LittleEndian.Uint32(key))
		if name == eglNone {
			return attributes, i, true
		}
		value, ok := memory.Slice(at+4, 4)
		if !ok {
			return attributes, 0, false
		}
		attributes[i] = eglAttribute{name, int32(binary.LittleEndian.Uint32(value))}
	}
	return attributes, 0, false
}

func putEGLInt(memory *mem.Memory, ptr uint64, value int32) bool {
	var data [4]byte
	binary.LittleEndian.PutUint32(data[:], uint32(value))
	return memory.WriteBytes(ptr, data[:])
}

func (m *nativeModule) eglCall(name string, c *arm64.CPU) {
	e, x := &m.egl, &c.X
	display := x[0]
	x[0] = 0
	fail := func(code uint32) { e.lastError = code }
	switch name {
	case "eglGetError":
		x[0] = uint64(e.lastError)
		if e.lastError == 0 {
			x[0] = eglSuccess
		}
		e.lastError = 0
	case "eglGetDisplay":
		if display == 0 {
			e.display = true
			x[0] = eglDisplay
		} else {
			fail(eglBadParameter)
		}
	case "eglGetProcAddress":
		if raw, ok := c.Mem.CStringBytes(display, 128); ok {
			proc := string(raw)
			if nativeEGLCalls[proc] || nativeGLESCalls[proc] {
				i := slices.Index(m.image.imports, proc)
				if i < 0 {
					i = len(m.image.imports)
					m.image.imports = append(m.image.imports, proc)
				}
				x[0] = mem.ImportBase + uint64(i)*4
			}
		}
	case "eglGetCurrentContext":
		if e.current != nil {
			x[0] = e.current.handle
		}
	case "eglGetCurrentDisplay":
		if e.current != nil {
			x[0] = eglDisplay
		}
	case "eglGetCurrentSurface":
		var surface *nativeEGLSurface
		switch display {
		case eglDraw:
			surface = e.draw
		case eglRead:
			surface = e.read
		default:
			fail(eglBadParameter)
		}
		if surface != nil {
			x[0] = surface.handle
		}
	case "eglBindAPI":
		if display == eglOpenGLESAPI {
			x[0] = 1
		} else {
			fail(eglBadParameter)
		}
	case "eglQueryAPI":
		x[0] = eglOpenGLESAPI
	case "eglReleaseThread":
		m.bindEGL(nil, nil, nil)
		e.lastError, e.noContextError = 0, 0
		x[0] = 1
	default:
		m.eglDisplayCall(name, display, c)
	}
}

func (m *nativeModule) eglDisplayCall(name string, display uint64, c *arm64.CPU) {
	e, x := &m.egl, &c.X
	if !e.display || display != eglDisplay {
		e.lastError = eglBadDisplay
		return
	}
	switch name {
	case "eglInitialize":
		if x[1] != 0 && !putEGLInt(c.Mem, x[1], 1) || x[2] != 0 && !putEGLInt(c.Mem, x[2], 5) {
			e.lastError = eglBadParameter
			return
		}
		e.initialized, x[0] = true, 1
		return
	case "eglTerminate":
		e.initialized = false
		for _, ctx := range e.contexts {
			ctx.deleted = true
			if ctx != e.current {
				delete(e.contexts, ctx.handle)
			}
		}
		for _, s := range e.surfaces {
			s.deleted = true
			if s != e.draw && s != e.read {
				m.freeEGLSurface(s)
			}
		}
		x[0] = 1
		return
	case "eglMakeCurrent":
		if x[1] == 0 && x[2] == 0 && x[3] == 0 {
			m.bindEGL(nil, nil, nil)
			x[0] = 1
			return
		}
	}
	if !e.initialized {
		e.lastError = eglNotInit
		return
	}
	switch name {
	case "eglGetConfigs", "eglChooseConfig", "eglGetConfigAttrib":
		m.eglConfigCall(name, c)
	case "eglCreateContext", "eglDestroyContext", "eglQueryContext", "eglMakeCurrent":
		m.eglContextCall(name, c)
	case "eglCreatePbufferSurface", "eglCreateWindowSurface", "eglDestroySurface", "eglQuerySurface", "eglSwapBuffers":
		m.eglSurfaceCall(name, c)
	case "eglQueryString":
		var value string
		switch x[1] {
		case 0x3053: // EGL_VENDOR
			value = "WasmAny"
		case 0x3054: // EGL_VERSION
			value = "1.5 WasmAny"
		case 0x3055: // EGL_EXTENSIONS
		case 0x308d: // EGL_CLIENT_APIS
			value = "OpenGL_ES"
		default:
			e.lastError = eglBadParameter
			return
		}
		x[0] = m.eglString(value)
	case "eglSwapInterval":
		if e.draw == nil || e.draw.window == nil {
			e.lastError = eglBadSurface
		} else {
			// The software producer has a fixed synchronous interval (zero).
			x[0] = 1
		}
	}
}

var eglConfigAttributes = map[int32]int32{
	0x3020: 32,                                 // EGL_BUFFER_SIZE
	0x3021: 8, 0x3022: 8, 0x3023: 8, 0x3024: 8, // Alpha, blue, green, red.
	0x3025: 0, 0x3026: 0, // Depth, stencil.
	0x3027: 0x3051, // EGL_CONFIG_CAVEAT = EGL_NON_CONFORMANT_CONFIG.
	0x3028: 1,      // EGL_CONFIG_ID
	0x3029: 0,      // EGL_LEVEL
	0x302a: eglMaxDimension, 0x302b: windowMaxBytes / 4, 0x302c: eglMaxDimension,
	0x302d: 0, 0x302e: windowRGBA, 0x302f: 0, // Native renderable, visual id, visual type.
	0x3031: 0, 0x3032: 0, // Samples, sample buffers.
	0x3033: 0x0005, // EGL_WINDOW_BIT | EGL_PBUFFER_BIT
	0x3034: eglNone, 0x3035: 0, 0x3036: 0, 0x3037: 0,
	0x3039: 0, 0x303a: 0, // Bind to texture RGB/RGBA.
	0x303b: 0, 0x303c: 0, // Min/max swap interval.
	0x303d: 0,      // EGL_LUMINANCE_SIZE
	0x303e: 0,      // EGL_ALPHA_MASK_SIZE
	0x303f: 0x308e, // EGL_COLOR_BUFFER_TYPE = EGL_RGB_BUFFER
	0x3040: 0x0045, // EGL_OPENGL_ES_BIT | ES2_BIT | ES3_BIT
	0x3042: 0,      // EGL_CONFORMANT: partial software implementation.
}

func (m *nativeModule) eglConfigCall(name string, c *arm64.CPU) {
	e, x := &m.egl, &c.X
	if name == "eglGetConfigAttrib" {
		value, ok := eglConfigAttributes[int32(x[2])]
		switch {
		case x[1] != eglConfig:
			e.lastError = eglBadConfig
		case !ok:
			e.lastError = eglBadAttribute
		case !putEGLInt(c.Mem, x[3], value):
			e.lastError = eglBadParameter
		default:
			x[0] = 1
		}
		return
	}
	configs, capacity, count := x[1], int32(x[2]), x[3]
	match := true
	if name == "eglChooseConfig" {
		configs, capacity, count = x[2], int32(x[3]), x[4]
		attrs, n, ok := getEGLAttribs(c.Mem, x[1])
		if !ok {
			e.lastError = eglBadAttribute
			return
		}
		for _, a := range attrs[:n] {
			have, ok := eglConfigAttributes[a.key]
			if !ok {
				e.lastError = eglBadAttribute
				return
			}
			if a.value == -1 {
				continue
			}
			switch a.key {
			case 0x3020, 0x3021, 0x3022, 0x3023, 0x3024, 0x3025, 0x3026, 0x3031, 0x3032, 0x303d, 0x303e:
				match = match && have >= a.value
			case 0x3033, 0x3040, 0x3042:
				match = match && have&a.value == a.value
			case 0x302a, 0x302b, 0x302c, 0x302e, 0x303b, 0x303c:
				// These attributes are returned by eglGetConfigAttrib only.
				e.lastError = eglBadAttribute
				return
			default:
				match = match && have == a.value
			}
		}
	}
	var n int32
	if match && (configs == 0 || capacity > 0) {
		n = 1
	}
	if count == 0 || configs != 0 && capacity < 0 {
		e.lastError = eglBadParameter
		return
	}
	if configs != 0 && n == 1 {
		var ptr [8]byte
		binary.LittleEndian.PutUint64(ptr[:], eglConfig)
		if !c.Mem.WriteBytes(configs, ptr[:]) {
			e.lastError = eglBadParameter
			return
		}
	}
	if !putEGLInt(c.Mem, count, n) {
		e.lastError = eglBadParameter
		return
	}
	x[0] = 1
}

func (m *nativeModule) eglContextCall(name string, c *arm64.CPU) {
	e, x := &m.egl, &c.X
	switch name {
	case "eglCreateContext":
		if x[1] != eglConfig {
			e.lastError = eglBadConfig
			return
		}
		attrs, n, ok := getEGLAttribs(c.Mem, x[3])
		if !ok {
			e.lastError = eglBadAttribute
			return
		}
		var major, minor int32 = 1, 0
		for _, a := range attrs[:n] {
			switch a.key {
			case eglContextMajor:
				major = a.value
			case eglContextMinor:
				minor = a.value
			default:
				e.lastError = eglBadAttribute
				return
			}
		}
		shared := e.contexts[x[2]]
		if x[2] != 0 && (shared == nil || shared.deleted) {
			e.lastError = eglBadContext
			return
		}
		if major < 1 || major > 3 || minor != 0 {
			e.lastError = eglBadMatch
			return
		}
		if len(e.contexts) >= eglMaxObjects {
			e.lastError = eglBadAlloc
			return
		}
		e.next += 16
		handle := eglConfig + e.next
		if e.contexts == nil {
			e.contexts = make(map[uint64]*nativeEGLContext)
		}
		e.contexts[handle] = &nativeEGLContext{handle: handle, version: major, gl: nativeGLESState{pack: 4, mask: [4]bool{true, true, true, true}}}
		x[0] = handle
	case "eglDestroyContext", "eglQueryContext":
		ctx := e.contexts[x[1]]
		if ctx == nil || ctx.deleted {
			e.lastError = eglBadContext
			return
		}
		if name == "eglDestroyContext" {
			ctx.deleted = true
			if ctx != e.current {
				delete(e.contexts, ctx.handle)
			}
		} else {
			var value int32
			switch x[2] {
			case eglContextMajor:
				value = ctx.version
			case eglContextMinor:
			case 0x3028: // EGL_CONFIG_ID
				value = 1
			case 0x3097: // EGL_CONTEXT_CLIENT_TYPE
				value = eglOpenGLESAPI
			case eglRenderBuffer:
				value = eglNone
				if ctx == e.current && e.draw != nil {
					value = eglBackBuffer
				}
			default:
				e.lastError = eglBadAttribute
				return
			}
			if !putEGLInt(c.Mem, x[3], value) {
				e.lastError = eglBadParameter
				return
			}
		}
		x[0] = 1
	case "eglMakeCurrent":
		ctx := e.contexts[x[3]]
		draw, read := e.surfaces[x[1]], e.surfaces[x[2]]
		switch {
		case x[3] == 0 || x[1] == 0 || x[2] == 0:
			e.lastError = eglBadMatch
		case ctx == nil || ctx.deleted:
			e.lastError = eglBadContext
		case draw == nil || draw.deleted || read == nil || read.deleted:
			e.lastError = eglBadSurface
		case !m.resizeEGLWindow(draw) || draw != read && !m.resizeEGLWindow(read):
			e.lastError = eglBadAlloc
		default:
			m.bindEGL(ctx, draw, read)
			if !ctx.used {
				ctx.used = true
				ctx.gl.viewport = [4]int32{0, 0, int32(draw.width), int32(draw.height)}
				ctx.gl.scissor = ctx.gl.viewport
			}
			x[0] = 1
		}
	}
}

func (m *nativeModule) bindEGL(ctx *nativeEGLContext, draw, read *nativeEGLSurface) {
	e := &m.egl
	oldCtx, oldDraw, oldRead := e.current, e.draw, e.read
	e.current, e.draw, e.read = ctx, draw, read
	if oldCtx != nil && oldCtx.deleted && oldCtx != ctx {
		delete(e.contexts, oldCtx.handle)
	}
	if oldDraw != nil && oldDraw.deleted && oldDraw != draw && oldDraw != read {
		m.freeEGLSurface(oldDraw)
	}
	if oldRead != nil && oldRead != oldDraw && oldRead.deleted && oldRead != draw && oldRead != read {
		m.freeEGLSurface(oldRead)
	}
}

func (m *nativeModule) eglSurfaceCall(name string, c *arm64.CPU) {
	e, x := &m.egl, &c.X
	if name == "eglCreateWindowSurface" || name == "eglCreatePbufferSurface" {
		win, attrs := uint64(0), x[2]
		isWindow := name == "eglCreateWindowSurface"
		if isWindow {
			win, attrs = x[2], x[3]
		}
		m.createEGLSurface(c, x[1], win, attrs, isWindow)
		return
	}
	s := e.surfaces[x[1]]
	if s == nil || s.deleted && (name != "eglSwapBuffers" || s != e.draw) {
		e.lastError = eglBadSurface
		return
	}
	switch name {
	case "eglDestroySurface":
		s.deleted = true
		if s != e.draw && s != e.read {
			m.freeEGLSurface(s)
		}
	case "eglQuerySurface":
		width, height := s.width, s.height
		if s.window != nil {
			width, height = s.window.config.width, s.window.config.height
		}
		var value int32
		switch x[2] {
		case eglWidth:
			value = int32(width)
		case eglHeight:
			value = int32(height)
		case 0x3028: // EGL_CONFIG_ID
			value = 1
		case eglRenderBuffer:
			value = eglBackBuffer
		case eglSwapBehavior:
			value = eglBufferDestroyed
		default:
			e.lastError = eglBadAttribute
			return
		}
		if !putEGLInt(c.Mem, x[3], value) {
			e.lastError = eglBadParameter
			return
		}
	case "eglSwapBuffers":
		if s.window != nil {
			if s != e.draw {
				e.lastError = eglBadSurface
				return
			}
			if !m.resizeEGLWindow(s) {
				e.lastError = eglBadAlloc
				return
			}
			if consumer := s.window.surface.consumer; consumer != nil {
				if !m.queueNativeImageEGLFrame(s.window, s.pixels, c) {
					e.lastError = eglBadAlloc
					return
				}
				break
			}
			cfg := nativeWindowConfig{width: s.width, height: s.height, format: windowRGBA}
			bounds := [1]image.Rectangle{image.Rect(0, 0, s.width, s.height)}
			if status := m.presentWindowPixels(s.window.surface, cfg, s.pixels, bounds[:], uint64(len(s.pixels)), false); status != 0 {
				e.lastError = eglBadAlloc
				return
			}
		}
	}
	x[0] = 1
}

func (m *nativeModule) createEGLSurface(c *arm64.CPU, config, window, attributePtr uint64, isWindow bool) {
	e := &m.egl
	if config != eglConfig {
		e.lastError = eglBadConfig
		return
	}
	attrs, n, ok := getEGLAttribs(c.Mem, attributePtr)
	if !ok {
		e.lastError = eglBadAttribute
		return
	}
	var width, height int
	for _, a := range attrs[:n] {
		switch {
		case !isWindow && a.key == eglWidth:
			width = int(a.value)
		case !isWindow && a.key == eglHeight:
			height = int(a.value)
		case !isWindow && a.key == 0x3058 && a.value == 0: // EGL_LARGEST_PBUFFER
		case !isWindow && (a.key == 0x3080 || a.key == 0x3081) && a.value == 0x305c: // No pbuffer texturing.
		case isWindow && a.key == eglRenderBuffer && a.value == eglBackBuffer:
		default:
			e.lastError = eglBadAttribute
			return
		}
	}
	var win *nativeWindow
	if isWindow {
		win = m.window.windows[window]
		if win == nil || m.rt.nativeSurfaces[win.surface.id] != win.surface {
			e.lastError = eglBadWindow
			return
		}
		for _, surface := range e.surfaces {
			if surface.window == win {
				e.lastError = eglBadAlloc
				return
			}
		}
		width, height = win.config.width, win.config.height
		if width <= 0 || height <= 0 || win.refs >= 65536 {
			e.lastError = eglBadAlloc
			return
		}
	}
	if width < 0 || height < 0 {
		e.lastError = eglBadParameter
		return
	}
	s := &nativeEGLSurface{window: win}
	if len(e.surfaces) >= eglMaxObjects || !m.allocateEGLPixels(s, width, height) {
		e.lastError = eglBadAlloc
		return
	}
	if win != nil {
		win.refs++
	}
	e.next += 16
	s.handle = eglConfig + e.next
	if e.surfaces == nil {
		e.surfaces = make(map[uint64]*nativeEGLSurface)
	}
	e.surfaces[s.handle] = s
	c.X[0] = s.handle
}

func (m *nativeModule) allocateEGLPixels(s *nativeEGLSurface, width, height int) bool {
	if width < 0 || height < 0 || width > eglMaxDimension || height > eglMaxDimension || width*height > windowMaxBytes/4 {
		return false
	}
	size := uint64(width * height * 4)
	old := uint64(len(s.pixels))
	if size > maxNativeBytes-m.rt.nativeBytes+old {
		return false
	}
	s.width, s.height, s.pixels = width, height, make([]byte, size)
	m.rt.nativeBytes = m.rt.nativeBytes - old + size
	return true
}

func (m *nativeModule) resizeEGLWindow(s *nativeEGLSurface) bool {
	if s.window == nil {
		return true
	}
	cfg := s.window.config
	return s.width == cfg.width && s.height == cfg.height || m.allocateEGLPixels(s, cfg.width, cfg.height)
}

func (m *nativeModule) freeEGLSurface(s *nativeEGLSurface) {
	delete(m.egl.surfaces, s.handle)
	m.rt.nativeBytes -= uint64(len(s.pixels))
	s.pixels = nil
	if s.window != nil {
		m.windowReference("OH_NativeWindow_NativeObjectUnreference", s.window.handle)
		s.window = nil
	}
}

func (m *nativeModule) loseEGLWindow(win *nativeWindow) {
	for _, s := range m.egl.surfaces {
		if s.window != win {
			continue
		}
		if m.egl.draw == s {
			m.egl.draw = nil
		}
		if m.egl.read == s {
			m.egl.read = nil
		}
		s.window = nil
		m.freeEGLSurface(s)
	}
}

func (m *nativeModule) releaseEGL() {
	for _, s := range m.egl.surfaces {
		m.freeEGLSurface(s)
	}
	if m.egl.stringBytes != 0 {
		m.cpu.Mem.Unmap(eglStringsBase)
		m.rt.nativeBytes -= m.egl.stringBytes
	}
	m.egl = nativeEGLState{}
}

var eglStringValues = [...]string{"", "WasmAny", "1.5 WasmAny", "OpenGL_ES",
	"OpenGL ES-CM 1.0 WasmAny software", "OpenGL ES 2.0 WasmAny software", "OpenGL ES 3.0 WasmAny software",
	"WasmAny RGBA8 framebuffer"}

func (m *nativeModule) eglString(value string) uint64 {
	e := &m.egl
	if e.strings == nil {
		data := make([]byte, 0, 192)
		strings := make(map[string]uint64, len(eglStringValues))
		for _, s := range eglStringValues {
			strings[s] = eglStringsBase + uint64(len(data))
			data = append(data, s...)
			data = append(data, 0)
		}
		if uint64(len(data)) > maxNativeBytes-m.rt.nativeBytes {
			e.lastError = eglBadAlloc
			return 0
		}
		e.strings, e.stringBytes = strings, uint64(len(data))
		m.cpu.Mem.Map(eglStringsBase, data, "EGL/GLES strings").ROEnd = e.stringBytes
		m.rt.nativeBytes += e.stringBytes
	}
	return e.strings[value]
}
