package gpu

import (
	"encoding/binary"
	"math"
)

// Binary GPU command opcodes shared 1:1 with web/runtime/gpu-webgl2.js.
// Every command starts with uint16 opcode (LE), followed by fixed little-endian fields
// and optional length-prefixed payloads (uint32 byteLen + raw bytes).
const (
	OpNop uint16 = 0

	// Viewport, Scissor, Clear, State
	OpViewport             uint16 = 1  // i32 x, y, w, h
	OpScissor              uint16 = 2  // i32 x, y, w, h
	OpClearColor           uint16 = 3  // f32 r, g, b, a
	OpClearDepthf          uint16 = 4  // f32 d
	OpClearStencil         uint16 = 5  // i32 s
	OpClear                uint16 = 6  // u32 mask
	OpEnable               uint16 = 7  // u32 cap
	OpDisable              uint16 = 8  // u32 cap
	OpBlendFunc            uint16 = 9  // u32 sfactor, dfactor
	OpBlendFuncSeparate    uint16 = 10 // u32 srcRGB, dstRGB, srcA, dstA
	OpBlendEquation        uint16 = 11 // u32 mode
	OpBlendEquationSep     uint16 = 12 // u32 modeRGB, modeAlpha
	OpBlendColor           uint16 = 13 // f32 r, g, b, a
	OpDepthFunc            uint16 = 14 // u32 fn
	OpDepthMask            uint16 = 15 // u8 flag
	OpDepthRangef          uint16 = 16 // f32 n, f
	OpColorMask            uint16 = 17 // u8 r, g, b, a
	OpCullFace             uint16 = 18 // u32 mode
	OpFrontFace            uint16 = 19 // u32 mode
	OpLineWidth            uint16 = 20 // f32 w
	OpPolygonOffset        uint16 = 21 // f32 factor, units
	OpStencilFunc          uint16 = 22 // u32 fn, i32 ref, u32 mask
	OpStencilFuncSeparate  uint16 = 23 // u32 face, fn, i32 ref, u32 mask
	OpStencilOp            uint16 = 24 // u32 fail, zfail, zpass
	OpStencilOpSeparate    uint16 = 25 // u32 face, fail, zfail, zpass
	OpStencilMask          uint16 = 26 // u32 mask
	OpStencilMaskSeparate  uint16 = 27 // u32 face, u32 mask
	OpPixelStorei          uint16 = 28 // u32 pname, i32 param
	OpHint                 uint16 = 29 // u32 target, mode
	OpSampleCoverage       uint16 = 30 // f32 value, u8 invert

	// Buffers
	OpCreateBuffer       uint16 = 40 // u32 id
	OpDeleteBuffer       uint16 = 41 // u32 id
	OpBindBuffer         uint16 = 42 // u32 target, u32 id
	OpBufferData         uint16 = 43 // u32 target, u32 size, u32 usage, u8 hasData, [bytes]
	OpBufferSubData      uint16 = 44 // u32 target, u32 offset, bytes
	OpBindBufferBase     uint16 = 45 // u32 target, u32 index, u32 id
	OpBindBufferRange    uint16 = 46 // u32 target, u32 index, u32 id, u32 offset, u32 size
	OpCopyBufferSubData  uint16 = 47 // u32 readTarget, writeTarget, readOff, writeOff, size

	// Shaders & Programs
	OpCreateShader        uint16 = 60 // u32 id, u32 type
	OpDeleteShader        uint16 = 61 // u32 id
	OpShaderSource        uint16 = 62 // u32 id, string src
	OpCompileShader       uint16 = 63 // u32 id
	OpCreateProgram       uint16 = 64 // u32 id
	OpDeleteProgram       uint16 = 65 // u32 id
	OpAttachShader        uint16 = 66 // u32 prog, u32 shader
	OpDetachShader        uint16 = 67 // u32 prog, u32 shader
	OpLinkProgram         uint16 = 68 // u32 prog
	OpUseProgram          uint16 = 69 // u32 prog
	OpBindAttribLocation  uint16 = 70 // u32 prog, u32 index, string name
	OpUniformBlockBinding uint16 = 71 // u32 prog, u32 blockIdx, u32 binding

	// Uniforms (loc is i32 mapped ID from SyncGetUniformLocation)
	OpUniform1i        uint16 = 80 // i32 loc, i32 v0
	OpUniform2i        uint16 = 81 // i32 loc, i32 v0, v1
	OpUniform3i        uint16 = 82 // i32 loc, i32 v0, v1, v2
	OpUniform4i        uint16 = 83 // i32 loc, i32 v0, v1, v2, v3
	OpUniform1f        uint16 = 84 // i32 loc, f32 v0
	OpUniform2f        uint16 = 85 // i32 loc, f32 v0, v1
	OpUniform3f        uint16 = 86 // i32 loc, f32 v0, v1, v2
	OpUniform4f        uint16 = 87 // i32 loc, f32 v0, v1, v2, v3
	OpUniform1iv       uint16 = 88 // i32 loc, bytes (i32[])
	OpUniform2iv       uint16 = 89 // i32 loc, bytes (i32[])
	OpUniform3iv       uint16 = 90 // i32 loc, bytes (i32[])
	OpUniform4iv       uint16 = 91 // i32 loc, bytes (i32[])
	OpUniform1fv       uint16 = 92 // i32 loc, bytes (f32[])
	OpUniform2fv       uint16 = 93 // i32 loc, bytes (f32[])
	OpUniform3fv       uint16 = 94 // i32 loc, bytes (f32[])
	OpUniform4fv       uint16 = 95 // i32 loc, bytes (f32[])
	OpUniformMatrix2fv uint16 = 96 // i32 loc, u8 transpose, bytes (f32[])
	OpUniformMatrix3fv uint16 = 97 // i32 loc, u8 transpose, bytes (f32[])
	OpUniformMatrix4fv uint16 = 98 // i32 loc, u8 transpose, bytes (f32[])
	OpUniform1ui       uint16 = 99 // i32 loc, u32 v0
	OpUniform1uiv      uint16 = 100 // i32 loc, bytes (u32[])

	// Vertex Arrays & Attributes
	OpCreateVertexArray     uint16 = 110 // u32 id
	OpDeleteVertexArray     uint16 = 111 // u32 id
	OpBindVertexArray       uint16 = 112 // u32 id
	OpEnableVertexAttrib    uint16 = 113 // u32 index
	OpDisableVertexAttrib   uint16 = 114 // u32 index
	OpVertexAttribPointer   uint16 = 115 // u32 idx, i32 size, u32 type, u8 norm, i32 stride, u32 offset
	OpVertexAttribIPointer  uint16 = 116 // u32 idx, i32 size, u32 type, i32 stride, u32 offset
	OpVertexAttribDivisor   uint16 = 117 // u32 idx, u32 divisor
	OpVertexAttrib1f        uint16 = 118 // u32 idx, f32 x
	OpVertexAttrib2f        uint16 = 119 // u32 idx, f32 x, y
	OpVertexAttrib3f        uint16 = 120 // u32 idx, f32 x, y, z
	OpVertexAttrib4f        uint16 = 121 // u32 idx, f32 x, y, z, w

	// Draw Calls
	OpDrawArrays            uint16 = 130 // u32 mode, i32 first, i32 count
	OpDrawElements          uint16 = 131 // u32 mode, i32 count, u32 type, u32 offset
	OpDrawArraysInstanced   uint16 = 132 // u32 mode, i32 first, i32 count, i32 instances
	OpDrawElementsInstanced uint16 = 133 // u32 mode, i32 count, u32 type, u32 offset, i32 instances
	OpDrawRangeElements     uint16 = 134 // u32 mode, u32 start, u32 end, i32 count, u32 type, u32 offset

	// Textures & Samplers
	OpCreateTexture        uint16 = 140 // u32 id
	OpDeleteTexture        uint16 = 141 // u32 id
	OpActiveTexture        uint16 = 142 // u32 unit
	OpBindTexture          uint16 = 143 // u32 target, u32 id
	OpTexParameteri        uint16 = 144 // u32 target, pname, i32 param
	OpTexParameterf        uint16 = 145 // u32 target, pname, f32 param
	OpTexImage2D           uint16 = 146 // u32 target, i32 level, u32 internalFmt, i32 w, h, border, u32 fmt, typ, u8 hasData, [bytes]
	OpTexSubImage2D        uint16 = 147 // u32 target, i32 level, xoff, yoff, w, h, u32 fmt, typ, bytes
	OpTexStorage2D         uint16 = 148 // u32 target, i32 levels, u32 internalFmt, i32 w, h
	OpTexImage3D           uint16 = 149 // u32 target, i32 level, u32 internalFmt, i32 w, h, d, border, u32 fmt, typ, u8 hasData, [bytes]
	OpTexSubImage3D        uint16 = 150 // u32 target, i32 level, xoff, yoff, zoff, w, h, d, u32 fmt, typ, bytes
	OpTexStorage3D         uint16 = 151 // u32 target, i32 levels, u32 internalFmt, i32 w, h, d
	OpCompressedTexImage2D uint16 = 152 // u32 target, i32 level, u32 internalFmt, i32 w, h, border, bytes
	OpCompressedTexSub2D   uint16 = 153 // u32 target, i32 level, xoff, yoff, w, h, u32 fmt, bytes
	OpCopyTexImage2D       uint16 = 154 // u32 target, i32 level, u32 internalFmt, i32 x, y, w, h, border
	OpCopyTexSubImage2D    uint16 = 155 // u32 target, i32 level, xoff, yoff, x, y, w, h
	OpGenerateMipmap       uint16 = 156 // u32 target
	OpCreateSampler        uint16 = 157 // u32 id
	OpDeleteSampler        uint16 = 158 // u32 id
	OpBindSampler          uint16 = 159 // u32 unit, u32 id
	OpSamplerParameteri    uint16 = 160 // u32 id, u32 pname, i32 param
	OpSamplerParameterf    uint16 = 161 // u32 id, u32 pname, f32 param

	// Framebuffers & Renderbuffers
	OpCreateFramebuffer      uint16 = 170 // u32 id
	OpDeleteFramebuffer      uint16 = 171 // u32 id
	OpBindFramebuffer        uint16 = 172 // u32 target, u32 id
	OpFramebufferTexture2D   uint16 = 173 // u32 target, attachment, textarget, texId, i32 level
	OpFramebufferTextureLayer uint16 = 174 // u32 target, attachment, texId, i32 level, layer
	OpFramebufferRenderbuffer uint16 = 175 // u32 target, attachment, rbTarget, rbId
	OpCreateRenderbuffer     uint16 = 176 // u32 id
	OpDeleteRenderbuffer     uint16 = 177 // u32 id
	OpBindRenderbuffer       uint16 = 178 // u32 target, u32 id
	OpRenderbufferStorage    uint16 = 179 // u32 target, u32 internalFmt, i32 w, h
	OpRenderbufferStorageMS  uint16 = 180 // u32 target, i32 samples, u32 internalFmt, i32 w, h
	OpDrawBuffers            uint16 = 181 // u32 count, u32[] bufs
	OpReadBuffer             uint16 = 182 // u32 src
	OpBlitFramebuffer        uint16 = 183 // i32 sx0,sy0,sx1,sy1,dx0,dy0,dx1,dy1, u32 mask, filter
	OpInvalidateFramebuffer  uint16 = 184 // u32 target, u32 count, u32[] attachments
	OpClearBufferfv          uint16 = 185 // u32 buf, i32 drawbuf, bytes (f32[])
	OpClearBufferiv          uint16 = 186 // u32 buf, i32 drawbuf, bytes (i32[])
	OpClearBufferuiv         uint16 = 187 // u32 buf, i32 drawbuf, bytes (u32[])
	OpClearBufferfi          uint16 = 188 // u32 buf, i32 drawbuf, f32 depth, i32 stencil

	// Direct RGBA pixel blit (ANativeWindow_lock/unlockAndPost software framebuffer)
	OpBlitRGBA uint16 = 200 // i32 w, h, bytes (RGBA8888)

	// Frame presentation & flush markers
	OpFlush       uint16 = 210
	OpFinish      uint16 = 211
	OpSwapBuffers uint16 = 212 // i32 w, h
	OpResize      uint16 = 213 // i32 w, h
)

// Synchronous query opcodes passed to Sink.Flush when a return value is required.
// Only used at initialization / resource-loading time, never in hot 60 FPS loops.
const (
	SyncNone                   uint16 = 0
	SyncGetUniformLocation     uint16 = 1 // args: [progId], str payload -> returns i32 loc (or -1)
	SyncGetAttribLocation      uint16 = 2 // args: [progId], str payload -> returns i32 loc (or -1)
	SyncGetUniformBlockIndex   uint16 = 3 // args: [progId], str payload -> returns i32 idx (or -1)
	SyncGetShaderiv            uint16 = 4 // args: [shaderId, pname] -> returns i32
	SyncGetProgramiv           uint16 = 5 // args: [progId, pname] -> returns i32
	SyncGetShaderInfoLog       uint16 = 6 // args: [shaderId] -> returns string bytes
	SyncGetProgramInfoLog      uint16 = 7 // args: [progId] -> returns string bytes
	SyncCheckFramebufferStatus uint16 = 8 // args: [target] -> returns i32 status
	SyncGetError               uint16 = 9 // args: [] -> returns i32 error
	SyncReadPixels             uint16 = 10 // args: [x, y, w, h, fmt, typ] -> returns pixel bytes
	SyncGetCaps                uint16 = 11 // args: [] -> returns JSON capabilities
)

// Standard OpenGL ES 2.0 / 3.0 constants used across pkg/gpu and platform bridges.
const (
	GL_FALSE = 0
	GL_TRUE  = 1

	GL_NO_ERROR          = 0
	GL_INVALID_ENUM      = 0x0500
	GL_INVALID_VALUE     = 0x0501
	GL_INVALID_OPERATION = 0x0502

	GL_DEPTH_BUFFER_BIT   = 0x0100
	GL_STENCIL_BUFFER_BIT = 0x0400
	GL_COLOR_BUFFER_BIT   = 0x4000

	GL_POINTS         = 0x0000
	GL_LINES          = 0x0001
	GL_LINE_LOOP      = 0x0002
	GL_LINE_STRIP     = 0x0003
	GL_TRIANGLES      = 0x0004
	GL_TRIANGLE_STRIP = 0x0005
	GL_TRIANGLE_FAN   = 0x0006

	GL_BYTE           = 0x1400
	GL_UNSIGNED_BYTE  = 0x1401
	GL_SHORT          = 0x1402
	GL_UNSIGNED_SHORT = 0x1403
	GL_INT            = 0x1404
	GL_UNSIGNED_INT   = 0x1405
	GL_FLOAT          = 0x1406
	GL_HALF_FLOAT     = 0x140B
	GL_FIXED          = 0x140C

	GL_ARRAY_BUFFER         = 0x8892
	GL_ELEMENT_ARRAY_BUFFER = 0x8893
	GL_UNIFORM_BUFFER       = 0x8A11
	GL_COPY_READ_BUFFER     = 0x8F36
	GL_COPY_WRITE_BUFFER    = 0x8F37
	GL_PIXEL_PACK_BUFFER    = 0x88EB
	GL_PIXEL_UNPACK_BUFFER  = 0x88EC

	GL_STREAM_DRAW  = 0x88E0
	GL_STATIC_DRAW  = 0x88E4
	GL_DYNAMIC_DRAW = 0x88E8

	GL_FRAGMENT_SHADER = 0x8B30
	GL_VERTEX_SHADER   = 0x8B31

	GL_COMPILE_STATUS  = 0x8B81
	GL_LINK_STATUS     = 0x8B82
	GL_VALIDATE_STATUS = 0x8B83
	GL_INFO_LOG_LENGTH = 0x8B84

	GL_VENDOR                   = 0x1F00
	GL_RENDERER                 = 0x1F01
	GL_VERSION                  = 0x1F02
	GL_EXTENSIONS               = 0x1F03
	GL_SHADING_LANGUAGE_VERSION = 0x8B8C

	GL_TEXTURE_2D                  = 0x0DE1
	GL_TEXTURE_3D                  = 0x806F
	GL_TEXTURE_2D_ARRAY            = 0x8C1A
	GL_TEXTURE_CUBE_MAP            = 0x8513
	GL_TEXTURE_CUBE_MAP_POSITIVE_X = 0x8515
	GL_TEXTURE0                    = 0x84C0

	GL_DEPTH_COMPONENT  = 0x1902
	GL_ALPHA            = 0x1906
	GL_RGB              = 0x1907
	GL_RGBA             = 0x1908
	GL_LUMINANCE        = 0x1909
	GL_LUMINANCE_ALPHA  = 0x190A
	GL_RED              = 0x1903
	GL_RG               = 0x8227
	GL_R8               = 0x8229
	GL_RG8              = 0x822B
	GL_RGB8             = 0x8051
	GL_RGBA8            = 0x8058
	GL_SRGB8            = 0x8C41
	GL_SRGB8_ALPHA8     = 0x8C43
	GL_RGBA16F          = 0x881A
	GL_RGBA32F          = 0x8814
	GL_DEPTH_COMPONENT16 = 0x81A5
	GL_DEPTH_COMPONENT24 = 0x81A6
	GL_DEPTH24_STENCIL8  = 0x88F0

	GL_UNSIGNED_SHORT_4_4_4_4 = 0x8033
	GL_UNSIGNED_SHORT_5_5_5_1 = 0x8034
	GL_UNSIGNED_SHORT_5_6_5   = 0x8363

	// Compressed texture formats
	GL_ETC1_RGB8_OES                          = 0x8D64
	GL_COMPRESSED_RGB8_ETC2                   = 0x9274
	GL_COMPRESSED_SRGB8_ETC2                  = 0x9275
	GL_COMPRESSED_RGB8_PUNCHTHROUGH_ALPHA1_ETC2 = 0x9276
	GL_COMPRESSED_RGBA8_ETC2_EAC              = 0x9278

	GL_FRAMEBUFFER          = 0x8D40
	GL_READ_FRAMEBUFFER     = 0x8CA8
	GL_DRAW_FRAMEBUFFER     = 0x8CA9
	GL_RENDERBUFFER         = 0x8D41
	GL_FRAMEBUFFER_COMPLETE = 0x8CD5

	GL_UNPACK_ALIGNMENT = 0x0CF5
	GL_PACK_ALIGNMENT   = 0x0D05

	GL_MAX_TEXTURE_SIZE               = 0x0D33
	GL_MAX_CUBE_MAP_TEXTURE_SIZE      = 0x851C
	GL_MAX_VIEWPORT_DIMS              = 0x0D3A
	GL_MAX_VERTEX_ATTRIBS             = 0x8869
	GL_MAX_VERTEX_UNIFORM_VECTORS     = 0x8DFB
	GL_MAX_VARYING_VECTORS            = 0x8DFC
	GL_MAX_COMBINED_TEXTURE_IMAGE_UNITS = 0x8B4D
	GL_MAX_VERTEX_TEXTURE_IMAGE_UNITS = 0x8B4C
	GL_MAX_TEXTURE_IMAGE_UNITS        = 0x8872
	GL_MAX_FRAGMENT_UNIFORM_VECTORS   = 0x8DFD
	GL_MAX_RENDERBUFFER_SIZE          = 0x84E8
	GL_MAX_COLOR_ATTACHMENTS          = 0x8CDF
	GL_MAX_DRAW_BUFFERS               = 0x8824
	GL_MAX_SAMPLES                    = 0x8D57
	GL_MAX_UNIFORM_BUFFER_BINDINGS    = 0x8A2F
	GL_MAX_UNIFORM_BLOCK_SIZE         = 0x8A30
	GL_UNIFORM_BUFFER_OFFSET_ALIGNMENT = 0x8A34
	GL_NUM_EXTENSIONS                 = 0x821D
	GL_NUM_COMPRESSED_TEXTURE_FORMATS = 0x86A2
	GL_COMPRESSED_TEXTURE_FORMATS     = 0x86A3
	GL_MAJOR_VERSION                  = 0x821B
	GL_MINOR_VERSION                  = 0x821C
	GL_SUBPIXEL_BITS                  = 0x0D50
	GL_RED_BITS                       = 0x0D52
	GL_GREEN_BITS                     = 0x0D53
	GL_BLUE_BITS                      = 0x0D54
	GL_ALPHA_BITS                     = 0x0D55
	GL_DEPTH_BITS                     = 0x0D56
	GL_STENCIL_BITS                   = 0x0D57
	GL_VIEWPORT                       = 0x0BA2
	GL_SCISSOR_BOX                    = 0x0C10
	GL_CURRENT_PROGRAM                = 0x8B8D
	GL_FRAMEBUFFER_BINDING            = 0x8CA6
	GL_RENDERBUFFER_BINDING           = 0x8CA7
	GL_ARRAY_BUFFER_BINDING           = 0x8894
	GL_ELEMENT_ARRAY_BUFFER_BINDING   = 0x8895
	GL_VERTEX_ARRAY_BINDING           = 0x85B5
	GL_ACTIVE_TEXTURE                 = 0x84E0
	GL_TEXTURE_BINDING_2D             = 0x8069

	GL_DEPTH_TEST   = 0x0B71
	GL_BLEND        = 0x0BE2
	GL_CULL_FACE    = 0x0B44
	GL_SCISSOR_TEST = 0x0C11
	GL_STENCIL_TEST = 0x0B90

	GL_MAP_READ_BIT              = 0x0001
	GL_MAP_WRITE_BIT             = 0x0002
	GL_MAP_INVALIDATE_RANGE_BIT  = 0x0004
	GL_MAP_INVALIDATE_BUFFER_BIT = 0x0008
	GL_MAP_FLUSH_EXPLICIT_BIT    = 0x0010
	GL_MAP_UNSYNCHRONIZED_BIT    = 0x0020
)

// CmdWriter appends compact little-endian GPU commands into a reusable byte slice.
type CmdWriter struct {
	Buf []byte
}

func (w *CmdWriter) Reset() {
	w.Buf = w.Buf[:0]
}

func (w *CmdWriter) Len() int {
	return len(w.Buf)
}

func (w *CmdWriter) Op(op uint16) {
	w.Buf = binary.LittleEndian.AppendUint16(w.Buf, op)
}

func (w *CmdWriter) U8(v uint8) {
	w.Buf = append(w.Buf, v)
}

func (w *CmdWriter) Bool(v bool) {
	if v {
		w.Buf = append(w.Buf, 1)
	} else {
		w.Buf = append(w.Buf, 0)
	}
}

func (w *CmdWriter) U16(v uint16) {
	w.Buf = binary.LittleEndian.AppendUint16(w.Buf, v)
}

func (w *CmdWriter) U32(v uint32) {
	w.Buf = binary.LittleEndian.AppendUint32(w.Buf, v)
}

func (w *CmdWriter) I32(v int32) {
	w.Buf = binary.LittleEndian.AppendUint32(w.Buf, uint32(v))
}

func (w *CmdWriter) F32(v float32) {
	w.Buf = binary.LittleEndian.AppendUint32(w.Buf, math.Float32bits(v))
}

func (w *CmdWriter) Bytes(b []byte) {
	w.U32(uint32(len(b)))
	w.Buf = append(w.Buf, b...)
}

func (w *CmdWriter) String(s string) {
	w.U32(uint32(len(s)))
	w.Buf = append(w.Buf, s...)
}
