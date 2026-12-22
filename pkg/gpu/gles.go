package gpu

import (
	"encoding/binary"
	"encoding/json"
	"sync"
)

// Sink executes a batched binary GLES command buffer and optional synchronous query.
type Sink interface {
	Flush(cmdBytes []byte, syncOp uint16, syncArgs []int32, syncStr string) (int32, []byte)
}

// GuestMemReader provides zero-dependency access to guest ARM64 memory for
// client-side vertex/index array streaming and glMapBufferRange shadow buffers.
type GuestMemReader interface {
	ReadBytes(addr uint64, n int) ([]byte, error)
}

// Capabilities reported by the host WebGL2 GPU (or headless defaults).
type Caps struct {
	MaxTextureSize      int32    `json:"maxTextureSize"`
	MaxCubeMapSize      int32    `json:"maxCubeMapSize"`
	MaxRenderbufferSize int32    `json:"maxRenderbufferSize"`
	MaxVertexAttribs    int32    `json:"maxVertexAttribs"`
	MaxTexImageUnits    int32    `json:"maxTexImageUnits"`
	MaxCombinedTexUnits int32    `json:"maxCombinedTexUnits"`
	MaxDrawBuffers      int32    `json:"maxDrawBuffers"`
	MaxSamples          int32    `json:"maxSamples"`
	HasETC              bool     `json:"hasETC"`
	HasASTC             bool     `json:"hasASTC"`
	HasS3TC             bool     `json:"hasS3TC"`
	Renderer            string   `json:"renderer"`
	Vendor              string   `json:"vendor"`
	Extensions          []string `json:"extensions"`
	Offscreen           bool     `json:"offscreen"`
}

func defaultCaps() Caps {
	return Caps{
		MaxTextureSize:      4096,
		MaxCubeMapSize:      4096,
		MaxRenderbufferSize: 4096,
		MaxVertexAttribs:    16,
		MaxTexImageUnits:    16,
		MaxCombinedTexUnits: 32,
		MaxDrawBuffers:      8,
		MaxSamples:          4,
		Renderer:            "WasmAny WebGL2 GPU",
		Vendor:              "WasmAny",
		Extensions: []string{
			"GL_OES_element_index_uint",
			"GL_OES_standard_derivatives",
			"GL_OES_vertex_array_object",
			"GL_OES_texture_float",
			"GL_OES_texture_half_float",
			"GL_EXT_color_buffer_float",
			"GL_EXT_texture_filter_anisotropic",
		},
	}
}

type vertexAttribState struct {
	enabled    bool
	size       int32
	typ        uint32
	normalized bool
	stride     int32
	pointer    uint64 // byte offset if vboID != 0, or guest VA if vboID == 0
	vboID      uint32
	divisor    uint32
	isInt      bool
}

type vaoState struct {
	eboID   uint32
	attribs [16]vertexAttribState
}

type mappedBuffer struct {
	target    uint32
	bufID     uint32
	guestAddr uint64
	offset    int64
	length    int64
	access    uint32
}

const (
	streamBaseVBO uint32 = 0x7FFF0000
	streamIBO     uint32 = 0x7FFF0100
)

// GLESContext is the shared OpenGL ES 2.0 / 3.0 state machine & binary command encoder.
type GLESContext struct {
	mu   sync.Mutex
	sink Sink
	w    CmdWriter

	Width  int32
	Height int32

	nextObjID uint32
	caps      Caps
	capsReady bool

	// Tracked GL state
	currentProg   uint32
	boundVBO      uint32
	boundUBO      uint32
	boundVAO      uint32
	boundFBO      uint32
	boundRBO      uint32
	activeTexUnit uint32
	boundTex2D    [32]uint32
	viewport      [4]int32
	scissor       [4]int32
	unpackAlign   int32
	packAlign     int32
	lastErr       uint32

	vaos          map[uint32]*vaoState
	streamInited  [16]bool
	streamIBOInit bool

	// Buffer sizes (for glMapBufferRange / bounds checking)
	bufSizes map[uint32]int64
	mapped   map[uint32]*mappedBuffer // target -> mappedBuffer
	syncs    map[uint32]bool          // GLsync handles

	// Shader/Program caches (avoid round-trips inside 60 FPS loops!)
	uniformCache map[uint32]map[string]int32
	attribCache  map[uint32]map[string]int32
	uboIdxCache  map[uint32]map[string]int32

	// Telemetry
	FrameCount     uint64
	TotalDrawCalls uint64
	TotalTriangles uint64
	frameDraws     uint64
	frameTris      uint64
	LastFrameDraws uint64
	LastFrameTris  uint64
}

func NewGLESContext(sink Sink, width, height int32) *GLESContext {
	if sink == nil {
		sink = NewHeadlessSink()
	}
	if width <= 0 {
		width = 390
	}
	if height <= 0 {
		height = 734
	}
	c := &GLESContext{
		sink:         sink,
		Width:        width,
		Height:       height,
		nextObjID:    1,
		caps:         defaultCaps(),
		unpackAlign:  4,
		packAlign:    4,
		viewport:     [4]int32{0, 0, width, height},
		scissor:      [4]int32{0, 0, width, height},
		vaos:         map[uint32]*vaoState{0: {}},
		bufSizes:     make(map[uint32]int64),
		mapped:       make(map[uint32]*mappedBuffer),
		syncs:        make(map[uint32]bool),
		uniformCache: make(map[uint32]map[string]int32),
		attribCache:  make(map[uint32]map[string]int32),
		uboIdxCache:  make(map[uint32]map[string]int32),
	}
	c.w.Buf = make([]byte, 0, 64*1024)
	return c
}

func (c *GLESContext) SetSink(sink Sink) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if sink != nil {
		c.sink = sink
		c.capsReady = false
	}
}

func (c *GLESContext) QueryCaps() Caps {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.queryCapsLocked()
}

func (c *GLESContext) queryCapsLocked() Caps {
	if !c.capsReady {
		c.capsReady = true
		_, data := c.flushLocked(SyncGetCaps, nil, "")
		if len(data) > 0 {
			var got Caps
			if json.Unmarshal(data, &got) == nil && got.MaxTextureSize > 0 {
				c.caps = got
			}
		}
	}
	return c.caps
}

func (c *GLESContext) Resize(w, h int32) {
	if w <= 0 || h <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Width = w
	c.Height = h
	c.w.Op(OpResize)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *GLESContext) curVAO() *vaoState {
	v, ok := c.vaos[c.boundVAO]
	if !ok {
		v = &vaoState{}
		c.vaos[c.boundVAO] = v
	}
	return v
}

func (c *GLESContext) allocID() uint32 {
	id := c.nextObjID
	c.nextObjID++
	return id
}

func (c *GLESContext) flushLocked(syncOp uint16, syncArgs []int32, syncStr string) (int32, []byte) {
	if c.w.Len() == 0 && syncOp == SyncNone {
		return 0, nil
	}
	ret, data := c.sink.Flush(c.w.Buf, syncOp, syncArgs, syncStr)
	c.w.Reset()
	return ret, data
}

func (c *GLESContext) Flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpFlush)
	c.flushLocked(SyncNone, nil, "")
}

func (c *GLESContext) Finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpFinish)
	c.flushLocked(SyncNone, nil, "")
}

func (c *GLESContext) SwapBuffers() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpSwapBuffers)
	c.w.I32(c.Width)
	c.w.I32(c.Height)
	c.FrameCount++
	c.LastFrameDraws = c.frameDraws
	c.LastFrameTris = c.frameTris
	c.frameDraws = 0
	c.frameTris = 0
	c.flushLocked(SyncNone, nil, "")
}

// BlitRGBA presents a CPU-rendered RGBA8888 framebuffer (ANativeWindow_lock/unlockAndPost).
func (c *GLESContext) BlitRGBA(w, h int32, rgba []byte) {
	if w <= 0 || h <= 0 || len(rgba) < int(w*h*4) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlitRGBA)
	c.w.I32(w)
	c.w.I32(h)
	c.w.Bytes(rgba[:w*h*4])
	c.FrameCount++
	c.flushLocked(SyncNone, nil, "")
}

// ==================== State Commands ====================

func (c *GLESContext) Viewport(x, y, w, h int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.viewport = [4]int32{x, y, w, h}
	c.w.Op(OpViewport)
	c.w.I32(x)
	c.w.I32(y)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *GLESContext) Scissor(x, y, w, h int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scissor = [4]int32{x, y, w, h}
	c.w.Op(OpScissor)
	c.w.I32(x)
	c.w.I32(y)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *GLESContext) ClearColor(r, g, b, a float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpClearColor)
	c.w.F32(r)
	c.w.F32(g)
	c.w.F32(b)
	c.w.F32(a)
}

func (c *GLESContext) ClearDepthf(d float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpClearDepthf)
	c.w.F32(d)
}

func (c *GLESContext) ClearStencil(s int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpClearStencil)
	c.w.I32(s)
}

func (c *GLESContext) Clear(mask uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpClear)
	c.w.U32(mask)
}

func (c *GLESContext) Enable(cap uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpEnable)
	c.w.U32(cap)
}

func (c *GLESContext) Disable(cap uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDisable)
	c.w.U32(cap)
}

func (c *GLESContext) BlendFunc(sf, df uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlendFunc)
	c.w.U32(sf)
	c.w.U32(df)
}

func (c *GLESContext) BlendFuncSeparate(srcRGB, dstRGB, srcA, dstA uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlendFuncSeparate)
	c.w.U32(srcRGB)
	c.w.U32(dstRGB)
	c.w.U32(srcA)
	c.w.U32(dstA)
}

func (c *GLESContext) BlendEquation(mode uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlendEquation)
	c.w.U32(mode)
}

func (c *GLESContext) BlendEquationSeparate(modeRGB, modeA uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlendEquationSep)
	c.w.U32(modeRGB)
	c.w.U32(modeA)
}

func (c *GLESContext) BlendColor(r, g, b, a float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlendColor)
	c.w.F32(r)
	c.w.F32(g)
	c.w.F32(b)
	c.w.F32(a)
}

func (c *GLESContext) DepthFunc(fn uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDepthFunc)
	c.w.U32(fn)
}

func (c *GLESContext) DepthMask(flag bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDepthMask)
	c.w.Bool(flag)
}

func (c *GLESContext) DepthRangef(n, f float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDepthRangef)
	c.w.F32(n)
	c.w.F32(f)
}

func (c *GLESContext) ColorMask(r, g, b, a bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpColorMask)
	c.w.Bool(r)
	c.w.Bool(g)
	c.w.Bool(b)
	c.w.Bool(a)
}

func (c *GLESContext) CullFace(mode uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpCullFace)
	c.w.U32(mode)
}

func (c *GLESContext) FrontFace(mode uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpFrontFace)
	c.w.U32(mode)
}

func (c *GLESContext) LineWidth(w float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpLineWidth)
	c.w.F32(w)
}

func (c *GLESContext) PolygonOffset(factor, units float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpPolygonOffset)
	c.w.F32(factor)
	c.w.F32(units)
}

func (c *GLESContext) StencilFunc(fn uint32, ref int32, mask uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpStencilFunc)
	c.w.U32(fn)
	c.w.I32(ref)
	c.w.U32(mask)
}

func (c *GLESContext) StencilFuncSeparate(face, fn uint32, ref int32, mask uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpStencilFuncSeparate)
	c.w.U32(face)
	c.w.U32(fn)
	c.w.I32(ref)
	c.w.U32(mask)
}

func (c *GLESContext) StencilOp(fail, zfail, zpass uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpStencilOp)
	c.w.U32(fail)
	c.w.U32(zfail)
	c.w.U32(zpass)
}

func (c *GLESContext) StencilOpSeparate(face, fail, zfail, zpass uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpStencilOpSeparate)
	c.w.U32(face)
	c.w.U32(fail)
	c.w.U32(zfail)
	c.w.U32(zpass)
}

func (c *GLESContext) StencilMask(mask uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpStencilMask)
	c.w.U32(mask)
}

func (c *GLESContext) StencilMaskSeparate(face, mask uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpStencilMaskSeparate)
	c.w.U32(face)
	c.w.U32(mask)
}

func (c *GLESContext) PixelStorei(pname uint32, param int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if pname == GL_UNPACK_ALIGNMENT {
		c.unpackAlign = param
	} else if pname == GL_PACK_ALIGNMENT {
		c.packAlign = param
	}
	c.w.Op(OpPixelStorei)
	c.w.U32(pname)
	c.w.I32(param)
}

func (c *GLESContext) Hint(target, mode uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpHint)
	c.w.U32(target)
	c.w.U32(mode)
}

func (c *GLESContext) SampleCoverage(val float32, invert bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpSampleCoverage)
	c.w.F32(val)
	c.w.Bool(invert)
}

// ==================== Buffers ====================

func (c *GLESContext) GenBuffers(n int) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		id := c.allocID()
		out[i] = id
		c.w.Op(OpCreateBuffer)
		c.w.U32(id)
	}
	return out
}

func (c *GLESContext) DeleteBuffers(ids []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id == 0 {
			continue
		}
		delete(c.bufSizes, id)
		c.w.Op(OpDeleteBuffer)
		c.w.U32(id)
	}
}

func (c *GLESContext) BindBuffer(target, id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch target {
	case GL_ARRAY_BUFFER:
		c.boundVBO = id
	case GL_ELEMENT_ARRAY_BUFFER:
		c.curVAO().eboID = id
	case GL_UNIFORM_BUFFER:
		c.boundUBO = id
	}
	c.w.Op(OpBindBuffer)
	c.w.U32(target)
	c.w.U32(id)
}

func (c *GLESContext) boundBufForTarget(target uint32) uint32 {
	switch target {
	case GL_ARRAY_BUFFER:
		return c.boundVBO
	case GL_ELEMENT_ARRAY_BUFFER:
		return c.curVAO().eboID
	case GL_UNIFORM_BUFFER:
		return c.boundUBO
	}
	return 0
}

func (c *GLESContext) BufferData(target uint32, size int, data []byte, usage uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id := c.boundBufForTarget(target); id != 0 {
		c.bufSizes[id] = int64(size)
	}
	c.w.Op(OpBufferData)
	c.w.U32(target)
	c.w.U32(uint32(size))
	c.w.U32(usage)
	if len(data) > 0 {
		c.w.U8(1)
		if len(data) > size {
			data = data[:size]
		}
		c.w.Bytes(data)
	} else {
		c.w.U8(0)
	}
}

func (c *GLESContext) BufferSubData(target uint32, offset int, data []byte) {
	if len(data) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBufferSubData)
	c.w.U32(target)
	c.w.U32(uint32(offset))
	c.w.Bytes(data)
}

func (c *GLESContext) BindBufferBase(target, index, id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if target == GL_UNIFORM_BUFFER {
		c.boundUBO = id
	}
	c.w.Op(OpBindBufferBase)
	c.w.U32(target)
	c.w.U32(index)
	c.w.U32(id)
}

func (c *GLESContext) BindBufferRange(target, index, id uint32, offset, size int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if target == GL_UNIFORM_BUFFER {
		c.boundUBO = id
	}
	c.w.Op(OpBindBufferRange)
	c.w.U32(target)
	c.w.U32(index)
	c.w.U32(id)
	c.w.U32(uint32(offset))
	c.w.U32(uint32(size))
}

func (c *GLESContext) CopyBufferSubData(readT, writeT uint32, readOff, writeOff, size int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpCopyBufferSubData)
	c.w.U32(readT)
	c.w.U32(writeT)
	c.w.U32(uint32(readOff))
	c.w.U32(uint32(writeOff))
	c.w.U32(uint32(size))
}

// RegisterMapBuffer records a guest shadow buffer returned by glMapBufferRange.
func (c *GLESContext) RegisterMapBuffer(target uint32, guestAddr uint64, offset, length int64, access uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mapped[target] = &mappedBuffer{
		target:    target,
		bufID:     c.boundBufForTarget(target),
		guestAddr: guestAddr,
		offset:    offset,
		length:    length,
		access:    access,
	}
}

func (c *GLESContext) FlushMappedBufferRange(target uint32, relOff, length int64, mem GuestMemReader) {
	c.mu.Lock()
	mb, ok := c.mapped[target]
	c.mu.Unlock()
	if !ok || mem == nil || length <= 0 {
		return
	}
	data, err := mem.ReadBytes(mb.guestAddr+uint64(relOff), int(length))
	if err != nil {
		return
	}
	c.BufferSubData(target, int(mb.offset+relOff), data)
}

func (c *GLESContext) UnmapBuffer(target uint32, mem GuestMemReader) bool {
	c.mu.Lock()
	mb, ok := c.mapped[target]
	delete(c.mapped, target)
	c.mu.Unlock()
	if !ok {
		return false
	}
	if (mb.access&GL_MAP_WRITE_BIT) != 0 && (mb.access&GL_MAP_FLUSH_EXPLICIT_BIT) == 0 && mem != nil && mb.length > 0 {
		if data, err := mem.ReadBytes(mb.guestAddr, int(mb.length)); err == nil {
			c.BufferSubData(target, int(mb.offset), data)
		}
	}
	return true
}

// ==================== Shaders & Programs ====================

func (c *GLESContext) CreateShader(typ uint32) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.allocID()
	c.w.Op(OpCreateShader)
	c.w.U32(id)
	c.w.U32(typ)
	return id
}

func (c *GLESContext) DeleteShader(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDeleteShader)
	c.w.U32(id)
}

func (c *GLESContext) ShaderSource(id uint32, src string, shaderType uint32) {
	clean := SanitizeGLSL(src, shaderType)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpShaderSource)
	c.w.U32(id)
	c.w.String(clean)
}

func (c *GLESContext) CompileShader(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpCompileShader)
	c.w.U32(id)
}

func (c *GLESContext) CreateProgram() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.allocID()
	c.w.Op(OpCreateProgram)
	c.w.U32(id)
	return id
}

func (c *GLESContext) DeleteProgram(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.uniformCache, id)
	delete(c.attribCache, id)
	delete(c.uboIdxCache, id)
	c.w.Op(OpDeleteProgram)
	c.w.U32(id)
}

func (c *GLESContext) AttachShader(prog, shader uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpAttachShader)
	c.w.U32(prog)
	c.w.U32(shader)
}

func (c *GLESContext) DetachShader(prog, shader uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDetachShader)
	c.w.U32(prog)
	c.w.U32(shader)
}

func (c *GLESContext) LinkProgram(prog uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.uniformCache, prog)
	delete(c.attribCache, prog)
	delete(c.uboIdxCache, prog)
	c.w.Op(OpLinkProgram)
	c.w.U32(prog)
}

func (c *GLESContext) UseProgram(prog uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.currentProg = prog
	c.w.Op(OpUseProgram)
	c.w.U32(prog)
}

func (c *GLESContext) BindAttribLocation(prog, index uint32, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBindAttribLocation)
	c.w.U32(prog)
	c.w.U32(index)
	c.w.String(name)
}

func (c *GLESContext) UniformBlockBinding(prog, blockIdx, binding uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniformBlockBinding)
	c.w.U32(prog)
	c.w.U32(blockIdx)
	c.w.U32(binding)
}

func (c *GLESContext) GetUniformLocation(prog uint32, name string) int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.uniformCache[prog]; ok {
		if loc, hit := m[name]; hit {
			return loc
		}
	}
	loc, _ := c.flushLocked(SyncGetUniformLocation, []int32{int32(prog)}, name)
	if c.uniformCache[prog] == nil {
		c.uniformCache[prog] = make(map[string]int32)
	}
	c.uniformCache[prog][name] = loc
	return loc
}

func (c *GLESContext) GetAttribLocation(prog uint32, name string) int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.attribCache[prog]; ok {
		if loc, hit := m[name]; hit {
			return loc
		}
	}
	loc, _ := c.flushLocked(SyncGetAttribLocation, []int32{int32(prog)}, name)
	if c.attribCache[prog] == nil {
		c.attribCache[prog] = make(map[string]int32)
	}
	c.attribCache[prog][name] = loc
	return loc
}

func (c *GLESContext) GetUniformBlockIndex(prog uint32, name string) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.uboIdxCache[prog]; ok {
		if idx, hit := m[name]; hit {
			return uint32(idx)
		}
	}
	idx, _ := c.flushLocked(SyncGetUniformBlockIndex, []int32{int32(prog)}, name)
	if c.uboIdxCache[prog] == nil {
		c.uboIdxCache[prog] = make(map[string]int32)
	}
	c.uboIdxCache[prog][name] = idx
	return uint32(idx)
}

func (c *GLESContext) GetShaderiv(shader, pname uint32) int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, _ := c.flushLocked(SyncGetShaderiv, []int32{int32(shader), int32(pname)}, "")
	return v
}

func (c *GLESContext) GetProgramiv(prog, pname uint32) int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, _ := c.flushLocked(SyncGetProgramiv, []int32{int32(prog), int32(pname)}, "")
	return v
}

func (c *GLESContext) GetShaderInfoLog(shader uint32) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, data := c.flushLocked(SyncGetShaderInfoLog, []int32{int32(shader)}, "")
	return string(data)
}

func (c *GLESContext) GetProgramInfoLog(prog uint32) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, data := c.flushLocked(SyncGetProgramInfoLog, []int32{int32(prog)}, "")
	return string(data)
}

// ==================== Uniforms ====================

func (c *GLESContext) Uniform1i(loc, v0 int32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform1i)
	c.w.I32(loc)
	c.w.I32(v0)
}

func (c *GLESContext) Uniform2i(loc, v0, v1 int32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform2i)
	c.w.I32(loc)
	c.w.I32(v0)
	c.w.I32(v1)
}

func (c *GLESContext) Uniform3i(loc, v0, v1, v2 int32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform3i)
	c.w.I32(loc)
	c.w.I32(v0)
	c.w.I32(v1)
	c.w.I32(v2)
}

func (c *GLESContext) Uniform4i(loc, v0, v1, v2, v3 int32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform4i)
	c.w.I32(loc)
	c.w.I32(v0)
	c.w.I32(v1)
	c.w.I32(v2)
	c.w.I32(v3)
}

func (c *GLESContext) Uniform1f(loc int32, v0 float32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform1f)
	c.w.I32(loc)
	c.w.F32(v0)
}

func (c *GLESContext) Uniform2f(loc int32, v0, v1 float32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform2f)
	c.w.I32(loc)
	c.w.F32(v0)
	c.w.F32(v1)
}

func (c *GLESContext) Uniform3f(loc int32, v0, v1, v2 float32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform3f)
	c.w.I32(loc)
	c.w.F32(v0)
	c.w.F32(v1)
	c.w.F32(v2)
}

func (c *GLESContext) Uniform4f(loc int32, v0, v1, v2, v3 float32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform4f)
	c.w.I32(loc)
	c.w.F32(v0)
	c.w.F32(v1)
	c.w.F32(v2)
	c.w.F32(v3)
}

func (c *GLESContext) UniformVecBytes(op uint16, loc int32, raw []byte) {
	if loc < 0 || len(raw) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(op)
	c.w.I32(loc)
	c.w.Bytes(raw)
}

func (c *GLESContext) UniformMatrixBytes(op uint16, loc int32, transpose bool, raw []byte) {
	if loc < 0 || len(raw) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(op)
	c.w.I32(loc)
	c.w.Bool(transpose)
	c.w.Bytes(raw)
}

func (c *GLESContext) Uniform1ui(loc int32, v0 uint32) {
	if loc < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpUniform1ui)
	c.w.I32(loc)
	c.w.U32(v0)
}

// ==================== VAOs & Vertex Attributes ====================

func (c *GLESContext) GenVertexArrays(n int) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		id := c.allocID()
		out[i] = id
		c.vaos[id] = &vaoState{}
		c.w.Op(OpCreateVertexArray)
		c.w.U32(id)
	}
	return out
}

func (c *GLESContext) DeleteVertexArrays(ids []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id == 0 {
			continue
		}
		delete(c.vaos, id)
		if c.boundVAO == id {
			c.boundVAO = 0
		}
		c.w.Op(OpDeleteVertexArray)
		c.w.U32(id)
	}
}

func (c *GLESContext) BindVertexArray(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.boundVAO = id
	c.curVAO()
	c.w.Op(OpBindVertexArray)
	c.w.U32(id)
}

func (c *GLESContext) EnableVertexAttribArray(idx uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if idx < 16 {
		c.curVAO().attribs[idx].enabled = true
	}
	c.w.Op(OpEnableVertexAttrib)
	c.w.U32(idx)
}

func (c *GLESContext) DisableVertexAttribArray(idx uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if idx < 16 {
		c.curVAO().attribs[idx].enabled = false
	}
	c.w.Op(OpDisableVertexAttrib)
	c.w.U32(idx)
}

func (c *GLESContext) VertexAttribPointer(idx uint32, size int32, typ uint32, normalized bool, stride int32, ptr uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if idx < 16 {
		c.curVAO().attribs[idx] = vertexAttribState{
			enabled:    c.curVAO().attribs[idx].enabled,
			size:       size,
			typ:        typ,
			normalized: normalized,
			stride:     stride,
			pointer:    ptr,
			vboID:      c.boundVBO,
			divisor:    c.curVAO().attribs[idx].divisor,
			isInt:      false,
		}
	}
	// If boundVBO == 0, defer uploading client-side array until DrawArrays/DrawElements!
	if c.boundVBO != 0 {
		c.w.Op(OpVertexAttribPointer)
		c.w.U32(idx)
		c.w.I32(size)
		c.w.U32(typ)
		c.w.Bool(normalized)
		c.w.I32(stride)
		c.w.U32(uint32(ptr))
	}
}

func (c *GLESContext) VertexAttribIPointer(idx uint32, size int32, typ uint32, stride int32, ptr uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if idx < 16 {
		c.curVAO().attribs[idx] = vertexAttribState{
			enabled: c.curVAO().attribs[idx].enabled,
			size:    size,
			typ:     typ,
			stride:  stride,
			pointer: ptr,
			vboID:   c.boundVBO,
			divisor: c.curVAO().attribs[idx].divisor,
			isInt:   true,
		}
	}
	if c.boundVBO != 0 {
		c.w.Op(OpVertexAttribIPointer)
		c.w.U32(idx)
		c.w.I32(size)
		c.w.U32(typ)
		c.w.I32(stride)
		c.w.U32(uint32(ptr))
	}
}

func (c *GLESContext) VertexAttribDivisor(idx, divisor uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if idx < 16 {
		c.curVAO().attribs[idx].divisor = divisor
	}
	c.w.Op(OpVertexAttribDivisor)
	c.w.U32(idx)
	c.w.U32(divisor)
}

func (c *GLESContext) VertexAttrib4f(idx uint32, x, y, z, w float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpVertexAttrib4f)
	c.w.U32(idx)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(z)
	c.w.F32(w)
}

// ==================== Client-Side Vertex/Index Array Streaming & Draw Calls ====================

func glTypeByteSize(typ uint32) int {
	switch typ {
	case GL_BYTE, GL_UNSIGNED_BYTE:
		return 1
	case GL_SHORT, GL_UNSIGNED_SHORT, GL_HALF_FLOAT:
		return 2
	case GL_INT, GL_UNSIGNED_INT, GL_FLOAT, GL_FIXED:
		return 4
	default:
		return 4
	}
}

func countTriangles(mode uint32, count, instances int32) uint64 {
	if count <= 0 {
		return 0
	}
	if instances <= 0 {
		instances = 1
	}
	var t uint64
	switch mode {
	case GL_TRIANGLES:
		t = uint64(count / 3)
	case GL_TRIANGLE_STRIP, GL_TRIANGLE_FAN:
		if count >= 3 {
			t = uint64(count - 2)
		}
	default:
		t = uint64(count)
	}
	return t * uint64(instances)
}

func (c *GLESContext) uploadClientAttribsLocked(maxVertex int, mem GuestMemReader) bool {
	if mem == nil || maxVertex <= 0 {
		return false
	}
	vao := c.curVAO()
	touched := false
	for i := 0; i < 16; i++ {
		a := &vao.attribs[i]
		if !a.enabled || a.vboID != 0 || a.pointer == 0 {
			continue
		}
		elemSz := int(a.size) * glTypeByteSize(a.typ)
		stride := int(a.stride)
		if stride <= 0 {
			stride = elemSz
		}
		byteLen := (maxVertex-1)*stride + elemSz
		if byteLen <= 0 || byteLen > 32*1024*1024 {
			continue
		}
		data, err := mem.ReadBytes(a.pointer, byteLen)
		if err != nil {
			continue
		}
		sid := streamBaseVBO + uint32(i)
		if !c.streamInited[i] {
			c.streamInited[i] = true
			c.w.Op(OpCreateBuffer)
			c.w.U32(sid)
		}
		c.w.Op(OpBindBuffer)
		c.w.U32(GL_ARRAY_BUFFER)
		c.w.U32(sid)
		c.w.Op(OpBufferData)
		c.w.U32(GL_ARRAY_BUFFER)
		c.w.U32(uint32(len(data)))
		c.w.U32(GL_STREAM_DRAW)
		c.w.U8(1)
		c.w.Bytes(data)
		if a.isInt {
			c.w.Op(OpVertexAttribIPointer)
			c.w.U32(uint32(i))
			c.w.I32(a.size)
			c.w.U32(a.typ)
			c.w.I32(int32(stride))
			c.w.U32(0)
		} else {
			c.w.Op(OpVertexAttribPointer)
			c.w.U32(uint32(i))
			c.w.I32(a.size)
			c.w.U32(a.typ)
			c.w.Bool(a.normalized)
			c.w.I32(int32(stride))
			c.w.U32(0)
		}
		touched = true
	}
	if touched {
		c.w.Op(OpBindBuffer)
		c.w.U32(GL_ARRAY_BUFFER)
		c.w.U32(c.boundVBO)
	}
	return touched
}

func (c *GLESContext) DrawArrays(mode uint32, first, count int32, mem GuestMemReader) {
	if count <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uploadClientAttribsLocked(int(first+count), mem)
	c.w.Op(OpDrawArrays)
	c.w.U32(mode)
	c.w.I32(first)
	c.w.I32(count)
	c.frameDraws++
	c.TotalDrawCalls++
	tris := countTriangles(mode, count, 1)
	c.frameTris += tris
	c.TotalTriangles += tris
}

func (c *GLESContext) DrawArraysInstanced(mode uint32, first, count, instances int32, mem GuestMemReader) {
	if count <= 0 || instances <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uploadClientAttribsLocked(int(first+count), mem)
	c.w.Op(OpDrawArraysInstanced)
	c.w.U32(mode)
	c.w.I32(first)
	c.w.I32(count)
	c.w.I32(instances)
	c.frameDraws++
	c.TotalDrawCalls++
	tris := countTriangles(mode, count, instances)
	c.frameTris += tris
	c.TotalTriangles += tris
}

func maxIndexFromSlice(data []byte, typ uint32, count int) int {
	maxIdx := 0
	switch typ {
	case GL_UNSIGNED_BYTE:
		for i := 0; i < count && i < len(data); i++ {
			if int(data[i]) > maxIdx {
				maxIdx = int(data[i])
			}
		}
	case GL_UNSIGNED_SHORT:
		for i := 0; i < count && (i*2+2) <= len(data); i++ {
			v := int(binary.LittleEndian.Uint16(data[i*2 : i*2+2]))
			if v > maxIdx {
				maxIdx = v
			}
		}
	case GL_UNSIGNED_INT:
		for i := 0; i < count && (i*4+4) <= len(data); i++ {
			v := int(binary.LittleEndian.Uint32(data[i*4 : i*4+4]))
			if v > maxIdx {
				maxIdx = v
			}
		}
	}
	return maxIdx
}

func (c *GLESContext) DrawElements(mode uint32, count int32, typ uint32, indicesPtr uint64, mem GuestMemReader) {
	c.drawElementsCommon(mode, count, typ, indicesPtr, 1, false, mem)
}

func (c *GLESContext) DrawElementsInstanced(mode uint32, count int32, typ uint32, indicesPtr uint64, instances int32, mem GuestMemReader) {
	c.drawElementsCommon(mode, count, typ, indicesPtr, instances, true, mem)
}

func (c *GLESContext) DrawRangeElements(mode, start, end uint32, count int32, typ uint32, indicesPtr uint64, mem GuestMemReader) {
	const maxDrawElements = 1 << 20
	if count <= 0 || count > maxDrawElements {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	vao := c.curVAO()
	offset := uint32(indicesPtr)
	restoredEBO := false
	maxVert := int(count)
	if end < maxDrawElements {
		if v := int(end) + 1; v > maxVert {
			maxVert = v
		}
	}
	if vao.eboID == 0 && indicesPtr != 0 && mem != nil {
		idxSize := glTypeByteSize(typ)
		byteLen := int(count) * idxSize
		if byteLen > 0 && byteLen <= 16<<20 {
			if data, err := mem.ReadBytes(indicesPtr, byteLen); err == nil {
				if v := maxIndexFromSlice(data, typ, int(count)) + 1; v > maxVert && v <= maxDrawElements {
					maxVert = v
				}
				if !c.streamIBOInit {
					c.streamIBOInit = true
					c.w.Op(OpCreateBuffer)
					c.w.U32(streamIBO)
				}
				c.w.Op(OpBindBuffer)
				c.w.U32(GL_ELEMENT_ARRAY_BUFFER)
				c.w.U32(streamIBO)
				c.w.Op(OpBufferData)
				c.w.U32(GL_ELEMENT_ARRAY_BUFFER)
				c.w.U32(uint32(len(data)))
				c.w.U32(GL_STREAM_DRAW)
				c.w.U8(1)
				c.w.Bytes(data)
				offset = 0
				restoredEBO = true
			}
		}
	}
	c.uploadClientAttribsLocked(maxVert, mem)
	c.w.Op(OpDrawRangeElements)
	c.w.U32(mode)
	c.w.U32(start)
	c.w.U32(end)
	c.w.I32(count)
	c.w.U32(typ)
	c.w.U32(offset)
	if restoredEBO {
		c.w.Op(OpBindBuffer)
		c.w.U32(GL_ELEMENT_ARRAY_BUFFER)
		c.w.U32(0)
	}
	c.frameDraws++
	c.TotalDrawCalls++
	tris := countTriangles(mode, count, 1)
	c.frameTris += tris
	c.TotalTriangles += tris
}

func (c *GLESContext) drawElementsCommon(mode uint32, count int32, typ uint32, indicesPtr uint64, instances int32, instanced bool, mem GuestMemReader) {
	if count <= 0 || (instanced && instances <= 0) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	vao := c.curVAO()
	offset := uint32(indicesPtr)
	restoredEBO := false
	maxVert := int(count)

	if vao.eboID == 0 && indicesPtr != 0 && mem != nil {
		idxSize := glTypeByteSize(typ)
		byteLen := int(count) * idxSize
		if data, err := mem.ReadBytes(indicesPtr, byteLen); err == nil {
			maxVert = maxIndexFromSlice(data, typ, int(count)) + 1
			if !c.streamIBOInit {
				c.streamIBOInit = true
				c.w.Op(OpCreateBuffer)
				c.w.U32(streamIBO)
			}
			c.w.Op(OpBindBuffer)
			c.w.U32(GL_ELEMENT_ARRAY_BUFFER)
			c.w.U32(streamIBO)
			c.w.Op(OpBufferData)
			c.w.U32(GL_ELEMENT_ARRAY_BUFFER)
			c.w.U32(uint32(len(data)))
			c.w.U32(GL_STREAM_DRAW)
			c.w.U8(1)
			c.w.Bytes(data)
			offset = 0
			restoredEBO = true
		}
	}

	c.uploadClientAttribsLocked(maxVert, mem)

	if instanced {
		c.w.Op(OpDrawElementsInstanced)
		c.w.U32(mode)
		c.w.I32(count)
		c.w.U32(typ)
		c.w.U32(offset)
		c.w.I32(instances)
	} else {
		c.w.Op(OpDrawElements)
		c.w.U32(mode)
		c.w.I32(count)
		c.w.U32(typ)
		c.w.U32(offset)
	}

	if restoredEBO {
		c.w.Op(OpBindBuffer)
		c.w.U32(GL_ELEMENT_ARRAY_BUFFER)
		c.w.U32(0)
	}

	c.frameDraws++
	c.TotalDrawCalls++
	tris := countTriangles(mode, count, instances)
	c.frameTris += tris
	c.TotalTriangles += tris
}

// ==================== Textures & Samplers ====================

func (c *GLESContext) GenTextures(n int) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		id := c.allocID()
		out[i] = id
		c.w.Op(OpCreateTexture)
		c.w.U32(id)
	}
	return out
}

func (c *GLESContext) DeleteTextures(ids []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id == 0 {
			continue
		}
		c.w.Op(OpDeleteTexture)
		c.w.U32(id)
	}
}

func (c *GLESContext) ActiveTexture(unit uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if unit >= GL_TEXTURE0 && unit-GL_TEXTURE0 < 32 {
		c.activeTexUnit = unit - GL_TEXTURE0
	}
	c.w.Op(OpActiveTexture)
	c.w.U32(unit)
}

func (c *GLESContext) BindTexture(target, id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if target == GL_TEXTURE_2D && c.activeTexUnit < 32 {
		c.boundTex2D[c.activeTexUnit] = id
	}
	c.w.Op(OpBindTexture)
	c.w.U32(target)
	c.w.U32(id)
}

func (c *GLESContext) TexParameteri(target, pname uint32, param int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpTexParameteri)
	c.w.U32(target)
	c.w.U32(pname)
	c.w.I32(param)
}

func (c *GLESContext) TexParameterf(target, pname uint32, param float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpTexParameterf)
	c.w.U32(target)
	c.w.U32(pname)
	c.w.F32(param)
}

func (c *GLESContext) TexImage2D(target uint32, level int32, internalFmt uint32, w, h, border int32, fmt, typ uint32, pixels []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpTexImage2D)
	c.w.U32(target)
	c.w.I32(level)
	c.w.U32(internalFmt)
	c.w.I32(w)
	c.w.I32(h)
	c.w.I32(border)
	c.w.U32(fmt)
	c.w.U32(typ)
	if len(pixels) > 0 {
		c.w.U8(1)
		c.w.Bytes(pixels)
	} else {
		c.w.U8(0)
	}
}

func (c *GLESContext) TexSubImage2D(target uint32, level, xoff, yoff, w, h int32, fmt, typ uint32, pixels []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpTexSubImage2D)
	c.w.U32(target)
	c.w.I32(level)
	c.w.I32(xoff)
	c.w.I32(yoff)
	c.w.I32(w)
	c.w.I32(h)
	c.w.U32(fmt)
	c.w.U32(typ)
	c.w.Bytes(pixels)
}

func (c *GLESContext) TexStorage2D(target uint32, levels int32, internalFmt uint32, w, h int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpTexStorage2D)
	c.w.U32(target)
	c.w.I32(levels)
	c.w.U32(internalFmt)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *GLESContext) CompressedTexImage2D(target uint32, level int32, internalFmt uint32, w, h, border int32, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Software-decode ETC1/ETC2 RGB8 into RGBA8 if host GPU doesn't advertise WEBGL_compressed_texture_etc
	caps := c.queryCapsLocked()
	if !caps.HasETC && (internalFmt == GL_ETC1_RGB8_OES || internalFmt == GL_COMPRESSED_RGB8_ETC2 || internalFmt == GL_COMPRESSED_SRGB8_ETC2) {
		rgba := DecodeETC1ToRGBA(data, int(w), int(h))
		c.w.Op(OpTexImage2D)
		c.w.U32(target)
		c.w.I32(level)
		c.w.U32(GL_RGBA8)
		c.w.I32(w)
		c.w.I32(h)
		c.w.I32(0)
		c.w.U32(GL_RGBA)
		c.w.U32(GL_UNSIGNED_BYTE)
		c.w.U8(1)
		c.w.Bytes(rgba)
		return
	}
	c.w.Op(OpCompressedTexImage2D)
	c.w.U32(target)
	c.w.I32(level)
	c.w.U32(internalFmt)
	c.w.I32(w)
	c.w.I32(h)
	c.w.I32(border)
	c.w.Bytes(data)
}

func (c *GLESContext) GenerateMipmap(target uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpGenerateMipmap)
	c.w.U32(target)
}

func (c *GLESContext) GenSamplers(n int) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		id := c.allocID()
		out[i] = id
		c.w.Op(OpCreateSampler)
		c.w.U32(id)
	}
	return out
}

func (c *GLESContext) DeleteSamplers(ids []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id != 0 {
			c.w.Op(OpDeleteSampler)
			c.w.U32(id)
		}
	}
}

func (c *GLESContext) BindSampler(unit, id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBindSampler)
	c.w.U32(unit)
	c.w.U32(id)
}

func (c *GLESContext) SamplerParameteri(id, pname uint32, param int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpSamplerParameteri)
	c.w.U32(id)
	c.w.U32(pname)
	c.w.I32(param)
}

func (c *GLESContext) SamplerParameterf(id, pname uint32, param float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpSamplerParameterf)
	c.w.U32(id)
	c.w.U32(pname)
	c.w.F32(param)
}

func (c *GLESContext) SamplerParameteriv(id, pname uint32, params []int32) {
	if len(params) == 0 {
		return
	}
	c.SamplerParameteri(id, pname, params[0])
}

// ==================== Sync & Format Queries ====================

const (
	GL_ALREADY_SIGNALED = 0x911A
	GL_WAIT_FAILED      = 0x911D
)

func (c *GLESContext) FenceSync(condition, flags uint32) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.allocID()
	if c.syncs == nil {
		c.syncs = make(map[uint32]bool)
	}
	c.syncs[id] = true
	return id
}

func (c *GLESContext) DeleteSync(sync uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.syncs, sync)
}

func (c *GLESContext) IsSync(sync uint32) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return sync != 0 && c.syncs[sync]
}

func (c *GLESContext) ClientWaitSync(sync uint32, flags uint32, timeout uint64) uint32 {
	c.mu.Lock()
	ok := sync != 0 && c.syncs[sync]
	c.mu.Unlock()
	if !ok {
		return GL_WAIT_FAILED
	}
	return GL_ALREADY_SIGNALED
}

func (c *GLESContext) WaitSync(sync uint32, flags uint32, timeout uint64) {}

func (c *GLESContext) GetInternalformativ(target, internalformat, pname uint32) []int32 {
	c.mu.Lock()
	maxSamples := c.caps.MaxSamples
	c.mu.Unlock()
	switch pname {
	case 0x9380: // GL_NUM_SAMPLE_COUNTS
		return []int32{1}
	case 0x80A9, GL_MAX_SAMPLES: // GL_SAMPLES / GL_MAX_SAMPLES
		return []int32{maxSamples}
	default:
		return []int32{0}
	}
}

func (c *GLESContext) InvalidateFramebuffer(target uint32, attachments []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpInvalidateFramebuffer)
	c.w.U32(target)
	c.w.U32(uint32(len(attachments)))
	for _, a := range attachments {
		c.w.U32(a)
	}
}

func (c *GLESContext) InvalidateSubFramebuffer(target uint32, attachments []uint32, x, y, w, h int32) {
	if w <= 0 || h <= 0 {
		return
	}
	c.mu.Lock()
	fullCover := x <= 0 && y <= 0 && w >= c.viewport[2] && h >= c.viewport[3] && c.viewport[2] > 0 && c.viewport[3] > 0
	c.mu.Unlock()
	if fullCover {
		c.InvalidateFramebuffer(target, attachments)
	}
}

// ==================== Framebuffers & Renderbuffers ====================

func (c *GLESContext) GenFramebuffers(n int) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		id := c.allocID()
		out[i] = id
		c.w.Op(OpCreateFramebuffer)
		c.w.U32(id)
	}
	return out
}

func (c *GLESContext) DeleteFramebuffers(ids []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id != 0 {
			c.w.Op(OpDeleteFramebuffer)
			c.w.U32(id)
		}
	}
}

func (c *GLESContext) BindFramebuffer(target, id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.boundFBO = id
	c.w.Op(OpBindFramebuffer)
	c.w.U32(target)
	c.w.U32(id)
}

func (c *GLESContext) FramebufferTexture2D(target, attachment, textarget, texID uint32, level int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpFramebufferTexture2D)
	c.w.U32(target)
	c.w.U32(attachment)
	c.w.U32(textarget)
	c.w.U32(texID)
	c.w.I32(level)
}

func (c *GLESContext) FramebufferRenderbuffer(target, attachment, rbTarget, rbID uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpFramebufferRenderbuffer)
	c.w.U32(target)
	c.w.U32(attachment)
	c.w.U32(rbTarget)
	c.w.U32(rbID)
}

func (c *GLESContext) GenRenderbuffers(n int) []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		id := c.allocID()
		out[i] = id
		c.w.Op(OpCreateRenderbuffer)
		c.w.U32(id)
	}
	return out
}

func (c *GLESContext) DeleteRenderbuffers(ids []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id != 0 {
			c.w.Op(OpDeleteRenderbuffer)
			c.w.U32(id)
		}
	}
}

func (c *GLESContext) BindRenderbuffer(target, id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.boundRBO = id
	c.w.Op(OpBindRenderbuffer)
	c.w.U32(target)
	c.w.U32(id)
}

func (c *GLESContext) RenderbufferStorage(target, internalFmt uint32, w, h int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpRenderbufferStorage)
	c.w.U32(target)
	c.w.U32(internalFmt)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *GLESContext) RenderbufferStorageMultisample(target uint32, samples int32, internalFmt uint32, w, h int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpRenderbufferStorageMS)
	c.w.U32(target)
	c.w.I32(samples)
	c.w.U32(internalFmt)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *GLESContext) DrawBuffers(bufs []uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpDrawBuffers)
	c.w.U32(uint32(len(bufs)))
	for _, b := range bufs {
		c.w.U32(b)
	}
}

func (c *GLESContext) ReadBuffer(src uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpReadBuffer)
	c.w.U32(src)
}

func (c *GLESContext) BlitFramebuffer(sx0, sy0, sx1, sy1, dx0, dy0, dx1, dy1 int32, mask, filter uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(OpBlitFramebuffer)
	c.w.I32(sx0)
	c.w.I32(sy0)
	c.w.I32(sx1)
	c.w.I32(sy1)
	c.w.I32(dx0)
	c.w.I32(dy0)
	c.w.I32(dx1)
	c.w.I32(dy1)
	c.w.U32(mask)
	c.w.U32(filter)
}

func (c *GLESContext) CheckFramebufferStatus(target uint32) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, _ := c.flushLocked(SyncCheckFramebufferStatus, []int32{int32(target)}, "")
	if v == 0 {
		return GL_FRAMEBUFFER_COMPLETE
	}
	return uint32(v)
}

func (c *GLESContext) ReadPixels(x, y, w, h int32, fmt, typ uint32) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, data := c.flushLocked(SyncReadPixels, []int32{x, y, w, h, int32(fmt), int32(typ)}, "")
	return data
}

// ==================== Queries ====================

func (c *GLESContext) GetError() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.lastErr
	c.lastErr = GL_NO_ERROR
	return err
}

func (c *GLESContext) GetString(name uint32) string {
	caps := c.QueryCaps()
	switch name {
	case GL_VENDOR:
		return caps.Vendor
	case GL_RENDERER:
		return caps.Renderer
	case GL_VERSION:
		return "OpenGL ES 3.0 WasmAny WebGL2"
	case GL_SHADING_LANGUAGE_VERSION:
		return "OpenGL ES GLSL ES 3.00"
	case GL_EXTENSIONS:
		out := ""
		for i, ext := range caps.Extensions {
			if i > 0 {
				out += " "
			}
			out += ext
		}
		return out
	default:
		return ""
	}
}

func (c *GLESContext) GetStringi(name, idx uint32) string {
	if name == GL_EXTENSIONS {
		caps := c.QueryCaps()
		if int(idx) < len(caps.Extensions) {
			return caps.Extensions[idx]
		}
	}
	return ""
}

func (c *GLESContext) GetIntegerv(pname uint32) []int32 {
	c.mu.Lock()
	caps := c.queryCapsLocked()
	defer c.mu.Unlock()
	switch pname {
	case GL_MAJOR_VERSION:
		return []int32{3}
	case GL_MINOR_VERSION:
		return []int32{0}
	case GL_MAX_TEXTURE_SIZE:
		return []int32{caps.MaxTextureSize}
	case GL_MAX_CUBE_MAP_TEXTURE_SIZE:
		return []int32{caps.MaxCubeMapSize}
	case GL_MAX_RENDERBUFFER_SIZE:
		return []int32{caps.MaxRenderbufferSize}
	case GL_MAX_VIEWPORT_DIMS:
		return []int32{caps.MaxTextureSize, caps.MaxTextureSize}
	case GL_MAX_VERTEX_ATTRIBS:
		return []int32{caps.MaxVertexAttribs}
	case GL_MAX_VERTEX_UNIFORM_VECTORS:
		return []int32{256}
	case GL_MAX_FRAGMENT_UNIFORM_VECTORS:
		return []int32{256}
	case GL_MAX_VARYING_VECTORS:
		return []int32{16}
	case GL_MAX_TEXTURE_IMAGE_UNITS, GL_MAX_VERTEX_TEXTURE_IMAGE_UNITS:
		return []int32{caps.MaxTexImageUnits}
	case GL_MAX_COMBINED_TEXTURE_IMAGE_UNITS:
		return []int32{caps.MaxCombinedTexUnits}
	case GL_MAX_COLOR_ATTACHMENTS, GL_MAX_DRAW_BUFFERS:
		return []int32{caps.MaxDrawBuffers}
	case GL_MAX_SAMPLES:
		return []int32{caps.MaxSamples}
	case GL_MAX_UNIFORM_BUFFER_BINDINGS:
		return []int32{24}
	case GL_MAX_UNIFORM_BLOCK_SIZE:
		return []int32{65536}
	case GL_UNIFORM_BUFFER_OFFSET_ALIGNMENT:
		return []int32{256}
	case GL_NUM_EXTENSIONS:
		return []int32{int32(len(caps.Extensions))}
	case GL_NUM_COMPRESSED_TEXTURE_FORMATS:
		return []int32{2} // Always advertise ETC1 + ETC2 (hardware or software fallback!)
	case GL_COMPRESSED_TEXTURE_FORMATS:
		return []int32{GL_ETC1_RGB8_OES, GL_COMPRESSED_RGB8_ETC2}
	case GL_SUBPIXEL_BITS:
		return []int32{4}
	case GL_RED_BITS, GL_GREEN_BITS, GL_BLUE_BITS, GL_ALPHA_BITS:
		return []int32{8}
	case GL_DEPTH_BITS:
		return []int32{24}
	case GL_STENCIL_BITS:
		return []int32{8}
	case GL_VIEWPORT:
		return []int32{c.viewport[0], c.viewport[1], c.viewport[2], c.viewport[3]}
	case GL_SCISSOR_BOX:
		return []int32{c.scissor[0], c.scissor[1], c.scissor[2], c.scissor[3]}
	case GL_CURRENT_PROGRAM:
		return []int32{int32(c.currentProg)}
	case GL_FRAMEBUFFER_BINDING:
		return []int32{int32(c.boundFBO)}
	case GL_RENDERBUFFER_BINDING:
		return []int32{int32(c.boundRBO)}
	case GL_ARRAY_BUFFER_BINDING:
		return []int32{int32(c.boundVBO)}
	case GL_ELEMENT_ARRAY_BUFFER_BINDING:
		return []int32{int32(c.curVAO().eboID)}
	case GL_VERTEX_ARRAY_BINDING:
		return []int32{int32(c.boundVAO)}
	case GL_ACTIVE_TEXTURE:
		return []int32{int32(GL_TEXTURE0 + c.activeTexUnit)}
	case GL_TEXTURE_BINDING_2D:
		return []int32{int32(c.boundTex2D[c.activeTexUnit])}
	case GL_UNPACK_ALIGNMENT:
		return []int32{c.unpackAlign}
	case GL_PACK_ALIGNMENT:
		return []int32{c.packAlign}
	default:
		return []int32{0}
	}
}

// ==================== Headless Sink (CLI & Unit Tests) ====================

type HeadlessSink struct {
	mu           sync.Mutex
	Flushes      int
	TotalBytes   int
	CommandCount int
	DrawCalls    int
	Swaps        int
	nextUniform  int32
	uniforms     map[uint32]map[string]int32
	attribs      map[uint32]map[string]int32
}

func NewHeadlessSink() *HeadlessSink {
	return &HeadlessSink{
		nextUniform: 1,
		uniforms:    make(map[uint32]map[string]int32),
		attribs:     make(map[uint32]map[string]int32),
	}
}

func (h *HeadlessSink) Flush(cmdBytes []byte, syncOp uint16, syncArgs []int32, syncStr string) (int32, []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(cmdBytes) > 0 {
		h.Flushes++
		h.TotalBytes += len(cmdBytes)
		h.scanCmds(cmdBytes)
	}
	switch syncOp {
	case SyncGetUniformLocation:
		prog := uint32(syncArgs[0])
		if h.uniforms[prog] == nil {
			h.uniforms[prog] = make(map[string]int32)
		}
		if loc, ok := h.uniforms[prog][syncStr]; ok {
			return loc, nil
		}
		loc := h.nextUniform
		h.nextUniform++
		h.uniforms[prog][syncStr] = loc
		return loc, nil
	case SyncGetAttribLocation:
		prog := uint32(syncArgs[0])
		if h.attribs[prog] == nil {
			h.attribs[prog] = make(map[string]int32)
		}
		if loc, ok := h.attribs[prog][syncStr]; ok {
			return loc, nil
		}
		loc := int32(len(h.attribs[prog]))
		h.attribs[prog][syncStr] = loc
		return loc, nil
	case SyncGetUniformBlockIndex:
		return 0, nil
	case SyncGetShaderiv, SyncGetProgramiv:
		if len(syncArgs) >= 2 && syncArgs[1] == GL_INFO_LOG_LENGTH {
			return 0, nil
		}
		return GL_TRUE, nil
	case SyncGetShaderInfoLog, SyncGetProgramInfoLog:
		return 0, nil
	case SyncCheckFramebufferStatus:
		return GL_FRAMEBUFFER_COMPLETE, nil
	case SyncGetError:
		return GL_NO_ERROR, nil
	case SyncReadPixels:
		if len(syncArgs) >= 4 {
			n := int(syncArgs[2] * syncArgs[3] * 4)
			if n > 0 && n <= 16*1024*1024 {
				return int32(n), make([]byte, n)
			}
		}
		return 0, nil
	case SyncGetCaps:
		b, _ := json.Marshal(defaultCaps())
		return int32(len(b)), b
	}
	return 0, nil
}

// scanCmds walks the binary stream in headless mode to count commands, draws, and swaps.
func (h *HeadlessSink) scanCmds(buf []byte) {
	off := 0
	n := len(buf)
	readBytes := func() bool {
		if off+4 > n {
			return false
		}
		l := int(binary.LittleEndian.Uint32(buf[off : off+4]))
		off += 4 + l
		return off <= n
	}
	for off+2 <= n {
		op := binary.LittleEndian.Uint16(buf[off : off+2])
		off += 2
		h.CommandCount++
		switch op {
		case OpNop, OpFlush, OpFinish:
		case OpViewport, OpScissor, OpClearColor, OpBlendColor, OpBlendFuncSeparate, OpStencilFuncSeparate, OpStencilOpSeparate:
			off += 16
		case OpClearDepthf, OpClearStencil, OpClear, OpEnable, OpDisable, OpBlendEquation,
			OpDepthFunc, OpCullFace, OpFrontFace, OpLineWidth, OpStencilMask,
			OpCreateBuffer, OpDeleteBuffer, OpCreateShader, OpDeleteShader, OpCompileShader,
			OpCreateProgram, OpDeleteProgram, OpLinkProgram, OpUseProgram,
			OpCreateVertexArray, OpDeleteVertexArray, OpBindVertexArray,
			OpEnableVertexAttrib, OpDisableVertexAttrib, OpCreateTexture, OpDeleteTexture,
			OpActiveTexture, OpGenerateMipmap, OpCreateSampler, OpDeleteSampler,
			OpCreateFramebuffer, OpDeleteFramebuffer, OpCreateRenderbuffer, OpDeleteRenderbuffer,
			OpReadBuffer:
			off += 4
		case OpDepthMask:
			off += 1
		case OpColorMask:
			off += 4
		case OpSampleCoverage:
			off += 5
		case OpBlendFunc, OpBlendEquationSep, OpDepthRangef, OpPolygonOffset, OpStencilMaskSeparate,
			OpPixelStorei, OpHint, OpBindBuffer, OpAttachShader, OpDetachShader,
			OpUniform1i, OpUniform1f, OpUniform1ui, OpVertexAttribDivisor, OpVertexAttrib1f,
			OpBindTexture, OpBindSampler, OpBindFramebuffer, OpBindRenderbuffer,
			OpSwapBuffers, OpResize:
			off += 8
		case OpStencilFunc, OpStencilOp, OpBindBufferBase, OpUniformBlockBinding,
			OpUniform2i, OpUniform2f, OpVertexAttrib2f, OpTexParameteri, OpTexParameterf,
			OpSamplerParameteri, OpSamplerParameterf:
			off += 12
		case OpUniform3i, OpUniform3f, OpVertexAttrib3f, OpFramebufferRenderbuffer, OpRenderbufferStorage, OpClearBufferfi:
			off += 16
		case OpBindBufferRange, OpCopyBufferSubData, OpUniform4i, OpUniform4f, OpVertexAttrib4f,
			OpTexStorage2D, OpFramebufferTexture2D, OpFramebufferTextureLayer, OpRenderbufferStorageMS:
			off += 20
		case OpTexStorage3D:
			off += 24
		case OpCopyTexImage2D, OpCopyTexSubImage2D:
			off += 32
		case OpBlitFramebuffer:
			off += 40
		case OpVertexAttribPointer:
			off += 21
		case OpVertexAttribIPointer:
			off += 20
		case OpDrawArrays:
			h.DrawCalls++
			off += 12
		case OpDrawElements, OpDrawArraysInstanced:
			h.DrawCalls++
			off += 16
		case OpDrawElementsInstanced:
			h.DrawCalls++
			off += 20
		case OpDrawRangeElements:
			h.DrawCalls++
			off += 24
		case OpBufferData:
			off += 12
			if off < n {
				hasData := buf[off]
				off++
				if hasData != 0 {
					readBytes()
				}
			}
		case OpBufferSubData:
			off += 8
			readBytes()
		case OpShaderSource:
			off += 4
			readBytes()
		case OpBindAttribLocation:
			off += 8
			readBytes()
		case OpUniform1iv, OpUniform2iv, OpUniform3iv, OpUniform4iv,
			OpUniform1fv, OpUniform2fv, OpUniform3fv, OpUniform4fv, OpUniform1uiv:
			off += 4
			readBytes()
		case OpUniformMatrix2fv, OpUniformMatrix3fv, OpUniformMatrix4fv:
			off += 5
			readBytes()
		case OpTexImage2D:
			off += 32
			if off < n {
				hasData := buf[off]
				off++
				if hasData != 0 {
					readBytes()
				}
			}
		case OpTexSubImage2D:
			off += 32
			readBytes()
		case OpTexImage3D:
			off += 36
			if off < n {
				hasData := buf[off]
				off++
				if hasData != 0 {
					readBytes()
				}
			}
		case OpTexSubImage3D:
			off += 40
			readBytes()
		case OpCompressedTexImage2D:
			off += 24
			readBytes()
		case OpCompressedTexSub2D:
			off += 28
			readBytes()
		case OpDrawBuffers:
			if off+4 <= n {
				cnt := int(binary.LittleEndian.Uint32(buf[off : off+4]))
				off += 4 + cnt*4
			}
		case OpInvalidateFramebuffer:
			off += 4
			if off+4 <= n {
				cnt := int(binary.LittleEndian.Uint32(buf[off : off+4]))
				off += 4 + cnt*4
			}
		case OpClearBufferfv, OpClearBufferiv, OpClearBufferuiv:
			off += 8
			readBytes()
		case OpBlitRGBA:
			h.Swaps++
			off += 8
			readBytes()
		default:
			return
		}
		if op == OpSwapBuffers {
			h.Swaps++
		}
	}
}
