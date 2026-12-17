package frameworks

import (
	"encoding/binary"
	"math"
	"strings"

	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

// Clean-room iOS Metal.framework & MetalKit.framework bridge translating Metal
// render pipelines, MSL shaders, buffers, textures, and render encoders onto
// WasmAny's unified zero-copy WebGL2 GPU command stream (pkg/gpu).

type mtlBufferData struct {
	GuestVA uint64
	Length  uint64
	GLBufID uint32
	Dirty   bool
}

type mtlTextureData struct {
	GLTexID uint32
	Width   int32
	Height  int32
}

type mtlLibraryData struct {
	Source string
}

type mtlFunctionData struct {
	Name   string
	Source string
}

type mtlPipelineDescData struct {
	VertexFn   uint64
	FragmentFn uint64
	VertexDesc uint64
}

type mtlPipelineStateData struct {
	GLProgID      uint32
	VS            *gpu.MSLTranspileResult
	FS            *gpu.MSLTranspileResult
	UniformFields []gpu.MSLUniformField
	Textures      []gpu.MSLTextureBinding
	VertexAttrs   []gpu.MSLVertexAttr
	VertexStride  int32
}

type mtlRenderPassDescData struct {
	ClearR, ClearG, ClearB, ClearA float32
	ClearDepth                     float32
	LoadAction                     int64 // 0=DontCare, 1=Load, 2=Clear
	HasDepth                       bool
}

type mtlEncoderData struct {
	Pipeline   *mtlPipelineStateData
	VertBufs   map[int]mtlBoundBuf
	FragBufs   map[int]mtlBoundBuf
	FragTexs   map[int]*mtlTextureData
	DepthTest  bool
	DepthWrite bool
	CullMode   uint32
}

type mtlBoundBuf struct {
	GuestVA uint64
	Offset  uint64
	Length  uint64
	Inline  []byte
	GLBufID uint32
}

type mtlVertexAttrDesc struct {
	Format      uint64
	Offset      int
	BufferIndex int
}

type mtlVertexLayoutDesc struct {
	Stride int
}

type mtlVertexDescData struct {
	Attrs   map[int]*mtlVertexAttrDesc
	Layouts map[int]*mtlVertexLayoutDesc
}

type mtlCmdBufData struct {
	Presented bool
}

type mtkViewData struct {
	Device       uint64
	Delegate     uint64
	Paused       bool
	PreferredFPS int64
	ClearR       float32
	ClearG       float32
	ClearB       float32
	ClearA       float32
	ClearDepth   float32
}

func (e *Env) RegisterMetal() {
	rt := e.RT
	gl := e.GLES
	gm := iosMemReader{m: rt.Mem}

	for _, cls := range []string{
		"MTLDevice", "MTLCommandQueue", "MTLCommandBuffer", "MTLRenderCommandEncoder",
		"MTLBuffer", "MTLTexture", "MTLTextureDescriptor", "MTLSamplerState", "MTLSamplerDescriptor",
		"MTLDepthStencilState", "MTLDepthStencilDescriptor", "MTLLibrary", "MTLFunction",
		"MTLRenderPipelineDescriptor", "MTLRenderPipelineState",
		"MTLRenderPassDescriptor", "MTLRenderPassColorAttachmentDescriptorArray",
		"MTLRenderPassColorAttachmentDescriptor", "MTLRenderPassDepthAttachmentDescriptor",
		"MTLVertexDescriptor", "MTLVertexAttributeDescriptorArray", "MTLVertexAttributeDescriptor",
		"MTLVertexBufferLayoutDescriptorArray", "MTLVertexBufferLayoutDescriptor",
		"CAMetalLayer", "CAMetalDrawable",
	} {
		rt.RegisterHostClass(cls, "NSObject")
	}
	rt.RegisterHostClass("MTKView", "UIView")

	var defaultDevice uint64
	getDevice := func() uint64 {
		if defaultDevice == 0 {
			defaultDevice = rt.AllocHostObj("MTLDevice", "WasmAny Metal->WebGL2 GPU")
		}
		return defaultDevice
	}

	rt.RegisterSymbol("_MTLCreateSystemDefaultDevice", func(rt *objc.Runtime) {
		rt.CPU.X[0] = getDevice()
	})

	// ---- MTLDevice ----
	rt.AddMethod("MTLDevice", "name", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("WasmAny Metal WebGL2 GPU")
	})
	rt.AddMethod("MTLDevice", "newCommandQueue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLCommandQueue", self)
	})
	rt.AddMethod("MTLDevice", "newBufferWithLength:options:", func(rt *objc.Runtime, self uint64, sel string) {
		n := rt.CPU.X[2]
		if n == 0 {
			n = 16
		}
		va := rt.Mem.Calloc(1, n)
		ids := gl.GenBuffers(1)
		rt.CPU.X[0] = rt.AllocHostObj("MTLBuffer", &mtlBufferData{GuestVA: va, Length: n, GLBufID: ids[0], Dirty: true})
	})
	rt.AddMethod("MTLDevice", "newBufferWithBytes:length:options:", func(rt *objc.Runtime, self uint64, sel string) {
		src := rt.CPU.X[2]
		n := rt.CPU.X[3]
		if n == 0 {
			n = 16
		}
		va := rt.Mem.Calloc(1, n)
		if src != 0 {
			data := rt.Mem.ReadBytes(src, n)
			rt.Mem.WriteBytes(va, data)
		}
		ids := gl.GenBuffers(1)
		rt.CPU.X[0] = rt.AllocHostObj("MTLBuffer", &mtlBufferData{GuestVA: va, Length: n, GLBufID: ids[0], Dirty: true})
	})
	rt.AddMethod("MTLDevice", "newTextureWithDescriptor:", func(rt *objc.Runtime, self uint64, sel string) {
		w, h := int32(256), int32(256)
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if td, ok := ho.Data.(*mtlTextureData); ok && td != nil {
				if td.Width > 0 {
					w = td.Width
				}
				if td.Height > 0 {
					h = td.Height
				}
			}
		}
		ids := gl.GenTextures(1)
		gl.BindTexture(gpu.GL_TEXTURE_2D, ids[0])
		gl.TexParameteri(gpu.GL_TEXTURE_2D, 0x2801, 0x2601) // MIN_FILTER LINEAR
		gl.TexParameteri(gpu.GL_TEXTURE_2D, 0x2800, 0x2601) // MAG_FILTER LINEAR
		gl.TexParameteri(gpu.GL_TEXTURE_2D, 0x2802, 0x812F) // WRAP_S CLAMP_TO_EDGE
		gl.TexParameteri(gpu.GL_TEXTURE_2D, 0x2803, 0x812F) // WRAP_T CLAMP_TO_EDGE
		rt.CPU.X[0] = rt.AllocHostObj("MTLTexture", &mtlTextureData{GLTexID: ids[0], Width: w, Height: h})
	})
	rt.AddMethod("MTLDevice", "newSamplerStateWithDescriptor:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLSamplerState", nil)
	})
	rt.AddMethod("MTLDevice", "newDepthStencilStateWithDescriptor:", func(rt *objc.Runtime, self uint64, sel string) {
		var depthWrite bool
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			depthWrite, _ = ho.Data.(bool)
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLDepthStencilState", depthWrite)
	})
	rt.AddMethod("MTLDevice", "newLibraryWithSource:options:error:", func(rt *objc.Runtime, self uint64, sel string) {
		src := rt.GoString(rt.CPU.X[2])
		rt.CPU.X[0] = rt.AllocHostObj("MTLLibrary", &mtlLibraryData{Source: src})
	})
	rt.AddMethod("MTLDevice", "newDefaultLibrary", func(rt *objc.Runtime, self uint64, sel string) {
		// Concatenate any bundled .metal sources inside the .ipa
		var sb strings.Builder
		if e.VFS != nil {
			for p, b := range e.VFS.Files {
				if strings.HasSuffix(p, ".metal") {
					sb.Write(b)
					sb.WriteByte('\n')
				}
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLLibrary", &mtlLibraryData{Source: sb.String()})
	})
	rt.AddMethod("MTLDevice", "newRenderPipelineStateWithDescriptor:error:", func(rt *objc.Runtime, self uint64, sel string) {
		descObj := rt.GetHostObj(rt.CPU.X[2])
		if descObj == nil {
			rt.CPU.X[0] = 0
			return
		}
		pd, _ := descObj.Data.(*mtlPipelineDescData)
		if pd == nil {
			rt.CPU.X[0] = 0
			return
		}
		var vsRes, fsRes *gpu.MSLTranspileResult
		if ho := rt.GetHostObj(pd.VertexFn); ho != nil {
			if fn, ok := ho.Data.(*mtlFunctionData); ok && fn != nil {
				res, err := gpu.TranspileMSLToGLSL(fn.Source, fn.Name)
				if err != nil {
					rt.Log("[metal] VS transpile %q error: %v", fn.Name, err)
				} else {
					vsRes = res
				}
			}
		}
		if ho := rt.GetHostObj(pd.FragmentFn); ho != nil {
			if fn, ok := ho.Data.(*mtlFunctionData); ok && fn != nil {
				res, err := gpu.TranspileMSLToGLSL(fn.Source, fn.Name)
				if err != nil {
					rt.Log("[metal] FS transpile %q error: %v", fn.Name, err)
				} else {
					fsRes = res
				}
			}
		}
		if vsRes == nil || fsRes == nil {
			rt.CPU.X[0] = 0
			return
		}
		vsID := gl.CreateShader(gpu.GL_VERTEX_SHADER)
		gl.ShaderSource(vsID, vsRes.GLSL, gpu.GL_VERTEX_SHADER)
		gl.CompileShader(vsID)
		fsID := gl.CreateShader(gpu.GL_FRAGMENT_SHADER)
		gl.ShaderSource(fsID, fsRes.GLSL, gpu.GL_FRAGMENT_SHADER)
		gl.CompileShader(fsID)
		progID := gl.CreateProgram()
		gl.AttachShader(progID, vsID)
		gl.AttachShader(progID, fsID)
		gl.LinkProgram(progID)

		st := &mtlPipelineStateData{
			GLProgID:      progID,
			VS:            vsRes,
			FS:            fsRes,
			UniformFields: append(append([]gpu.MSLUniformField(nil), vsRes.UniformFields...), fsRes.UniformFields...),
			Textures:      fsRes.TextureBindings,
			VertexAttrs:   vsRes.VertexAttributes,
		}
		// Apply explicit MTLVertexDescriptor overrides if supplied by the app/engine
		stride := 0
		if pd.VertexDesc != 0 {
			if vdObj := rt.GetHostObj(pd.VertexDesc); vdObj != nil {
				if vd, ok := vdObj.Data.(*mtlVertexDescData); ok && vd != nil {
					if lay := vd.Layouts[0]; lay != nil && lay.Stride > 0 {
						stride = lay.Stride
					}
					for i := range st.VertexAttrs {
						if ad := vd.Attrs[st.VertexAttrs[i].Location]; ad != nil {
							st.VertexAttrs[i].Offset = ad.Offset
						}
					}
				}
			}
		}
		if stride == 0 {
			// Fallback: compute vertex struct stride from transpiled attributes
			for _, va := range st.VertexAttrs {
				sz := glslAttrByteSize(va.GLSLType)
				if end := va.Offset + sz; end > stride {
					stride = end
				}
			}
		}
		st.VertexStride = int32(stride)
		rt.Log("[metal] Linked pipeline prog=%d attrs=%d uniforms=%d stride=%d", progID, len(st.VertexAttrs), len(st.UniformFields), st.VertexStride)
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPipelineState", st)
	})

	// ---- MTLBuffer ----
	rt.AddMethod("MTLBuffer", "contents", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if bd, ok := ho.Data.(*mtlBufferData); ok && bd != nil {
				bd.Dirty = true
				rt.CPU.X[0] = bd.GuestVA
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("MTLBuffer", "length", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if bd, ok := ho.Data.(*mtlBufferData); ok && bd != nil {
				rt.CPU.X[0] = bd.Length
				return
			}
		}
		rt.CPU.X[0] = 0
	})

	// ---- MTLTexture & MTLTextureDescriptor ----
	rt.AddClassMethod("MTLTextureDescriptor", "texture2DDescriptorWithPixelFormat:width:height:mipmapped:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLTextureDescriptor", &mtlTextureData{
			Width:  int32(rt.CPU.X[3]),
			Height: int32(rt.CPU.X[4]),
		})
	})
	rt.AddMethod("MTLTexture", "replaceRegion:mipmapLevel:withBytes:bytesPerRow:", func(rt *objc.Runtime, self uint64, sel string) {
		// ARM64: MTLRegion is 48 bytes (6x uint64) passed indirectly or on stack; bytes is in X[2]/X[3], bytesPerRow in X[4]
		ho := rt.GetHostObj(self)
		if ho == nil {
			return
		}
		td, _ := ho.Data.(*mtlTextureData)
		if td == nil || td.Width <= 0 || td.Height <= 0 {
			return
		}
		// On ARM64 AAPCS64, 48-byte struct (>16B) is passed by pointer in X[2]!
		// So X[2]=&region, X[3]=level, X[4]=bytes, X[5]=bytesPerRow
		lvl := int32(rt.CPU.X[3])
		bytesPtr := rt.CPU.X[4]
		if bytesPtr != 0 {
			px := rt.Mem.ReadBytes(bytesPtr, uint64(td.Width*td.Height*4))
			gl.BindTexture(gpu.GL_TEXTURE_2D, td.GLTexID)
			gl.TexImage2D(gpu.GL_TEXTURE_2D, lvl, gpu.GL_RGBA, td.Width, td.Height, 0, gpu.GL_RGBA, gpu.GL_UNSIGNED_BYTE, px)
		}
	})
	rt.AddMethod("MTLTexture", "width", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*mtlTextureData); ok && td != nil {
				rt.CPU.X[0] = uint64(td.Width)
				return
			}
		}
		rt.CPU.X[0] = uint64(e.SurfaceWidth)
	})
	rt.AddMethod("MTLTexture", "height", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*mtlTextureData); ok && td != nil {
				rt.CPU.X[0] = uint64(td.Height)
				return
			}
		}
		rt.CPU.X[0] = uint64(e.SurfaceHeight)
	})

	// ---- MTLLibrary & MTLRenderPipelineDescriptor & MTLDepthStencilDescriptor ----
	rt.AddMethod("MTLLibrary", "newFunctionWithName:", func(rt *objc.Runtime, self uint64, sel string) {
		name := rt.GoString(rt.CPU.X[2])
		src := ""
		if ho := rt.GetHostObj(self); ho != nil {
			if ld, ok := ho.Data.(*mtlLibraryData); ok && ld != nil {
				src = ld.Source
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLFunction", &mtlFunctionData{Name: name, Source: src})
	})
	getPipeDesc := func(self uint64) *mtlPipelineDescData {
		ho := rt.EnsureHostObj(self)
		if pd, ok := ho.Data.(*mtlPipelineDescData); ok && pd != nil {
			return pd
		}
		pd := &mtlPipelineDescData{}
		ho.Data = pd
		return pd
	}
	rt.AddMethod("MTLRenderPipelineDescriptor", "setVertexFunction:", func(rt *objc.Runtime, self uint64, sel string) { getPipeDesc(self).VertexFn = rt.CPU.X[2] })
	rt.AddMethod("MTLRenderPipelineDescriptor", "setFragmentFunction:", func(rt *objc.Runtime, self uint64, sel string) { getPipeDesc(self).FragmentFn = rt.CPU.X[2] })
	rt.AddMethod("MTLRenderPipelineDescriptor", "setVertexDescriptor:", func(rt *objc.Runtime, self uint64, sel string) { getPipeDesc(self).VertexDesc = rt.CPU.X[2] })

	// ---- MTLVertexDescriptor ----
	getVDesc := func(self uint64) *mtlVertexDescData {
		ho := rt.EnsureHostObj(self)
		if vd, ok := ho.Data.(*mtlVertexDescData); ok && vd != nil {
			return vd
		}
		vd := &mtlVertexDescData{
			Attrs:   make(map[int]*mtlVertexAttrDesc),
			Layouts: make(map[int]*mtlVertexLayoutDesc),
		}
		ho.Data = vd
		return vd
	}
	rt.AddClassMethod("MTLVertexDescriptor", "vertexDescriptor", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLVertexDescriptor", &mtlVertexDescData{
			Attrs:   make(map[int]*mtlVertexAttrDesc),
			Layouts: make(map[int]*mtlVertexLayoutDesc),
		})
	})
	rt.AddMethod("MTLVertexDescriptor", "attributes", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLVertexAttributeDescriptorArray", getVDesc(self))
	})
	rt.AddMethod("MTLVertexDescriptor", "layouts", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLVertexBufferLayoutDescriptorArray", getVDesc(self))
	})
	rt.AddMethod("MTLVertexAttributeDescriptorArray", "objectAtIndexedSubscript:", func(rt *objc.Runtime, self uint64, sel string) {
		idx := int(rt.CPU.X[2])
		if ho := rt.GetHostObj(self); ho != nil {
			if vd, ok := ho.Data.(*mtlVertexDescData); ok && vd != nil {
				ad := vd.Attrs[idx]
				if ad == nil {
					ad = &mtlVertexAttrDesc{}
					vd.Attrs[idx] = ad
				}
				rt.CPU.X[0] = rt.AllocHostObj("MTLVertexAttributeDescriptor", ad)
				return
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLVertexAttributeDescriptor", &mtlVertexAttrDesc{})
	})
	rt.AddMethod("MTLVertexAttributeDescriptor", "setFormat:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if ad, ok := ho.Data.(*mtlVertexAttrDesc); ok && ad != nil {
				ad.Format = rt.CPU.X[2]
			}
		}
	})
	rt.AddMethod("MTLVertexAttributeDescriptor", "setOffset:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if ad, ok := ho.Data.(*mtlVertexAttrDesc); ok && ad != nil {
				ad.Offset = int(rt.CPU.X[2])
			}
		}
	})
	rt.AddMethod("MTLVertexAttributeDescriptor", "setBufferIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if ad, ok := ho.Data.(*mtlVertexAttrDesc); ok && ad != nil {
				ad.BufferIndex = int(rt.CPU.X[2])
			}
		}
	})
	rt.AddMethod("MTLVertexBufferLayoutDescriptorArray", "objectAtIndexedSubscript:", func(rt *objc.Runtime, self uint64, sel string) {
		idx := int(rt.CPU.X[2])
		if ho := rt.GetHostObj(self); ho != nil {
			if vd, ok := ho.Data.(*mtlVertexDescData); ok && vd != nil {
				ld := vd.Layouts[idx]
				if ld == nil {
					ld = &mtlVertexLayoutDesc{}
					vd.Layouts[idx] = ld
				}
				rt.CPU.X[0] = rt.AllocHostObj("MTLVertexBufferLayoutDescriptor", ld)
				return
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLVertexBufferLayoutDescriptor", &mtlVertexLayoutDesc{})
	})
	rt.AddMethod("MTLVertexBufferLayoutDescriptor", "setStride:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if ld, ok := ho.Data.(*mtlVertexLayoutDesc); ok && ld != nil {
				ld.Stride = int(rt.CPU.X[2])
			}
		}
	})
	rt.AddMethod("MTLVertexBufferLayoutDescriptor", "setStepFunction:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("MTLVertexBufferLayoutDescriptor", "setStepRate:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("MTLRenderPipelineDescriptor", "colorAttachments", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPassColorAttachmentDescriptorArray", nil)
	})
	rt.AddMethod("MTLRenderPassColorAttachmentDescriptorArray", "objectAtIndexedSubscript:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil && ho.Data != nil {
			if ptr, ok := ho.Data.(uint64); ok && ptr != 0 {
				rt.CPU.X[0] = ptr
				return
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPassColorAttachmentDescriptor", nil)
	})
	rt.AddMethod("MTLDepthStencilDescriptor", "setDepthWriteEnabled:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = rt.CPU.X[2] != 0
	})
	rt.AddMethod("MTLDepthStencilDescriptor", "setDepthCompareFunction:", func(rt *objc.Runtime, self uint64, sel string) {})

	// ---- MTLRenderPassDescriptor ----
	getPassDesc := func(self uint64) *mtlRenderPassDescData {
		ho := rt.EnsureHostObj(self)
		if rpd, ok := ho.Data.(*mtlRenderPassDescData); ok && rpd != nil {
			return rpd
		}
		rpd := &mtlRenderPassDescData{ClearA: 1, ClearDepth: 1, LoadAction: 2}
		ho.Data = rpd
		return rpd
	}
	rt.AddClassMethod("MTLRenderPassDescriptor", "renderPassDescriptor", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPassDescriptor", &mtlRenderPassDescData{ClearA: 1, ClearDepth: 1, LoadAction: 2})
	})
	rt.AddMethod("MTLRenderPassDescriptor", "colorAttachments", func(rt *objc.Runtime, self uint64, sel string) {
		rpd := getPassDesc(self)
		att := rt.AllocHostObj("MTLRenderPassColorAttachmentDescriptor", rpd)
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPassColorAttachmentDescriptorArray", att)
	})
	rt.AddMethod("MTLRenderPassDescriptor", "depthAttachment", func(rt *objc.Runtime, self uint64, sel string) {
		rpd := getPassDesc(self)
		rpd.HasDepth = true
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPassDepthAttachmentDescriptor", rpd)
	})
	rt.AddMethod("MTLRenderPassColorAttachmentDescriptor", "setClearColor:", func(rt *objc.Runtime, self uint64, sel string) {
		// MTLClearColor = 4x double (D0..D3 on ARM64 HFA!)
		if ho := rt.GetHostObj(self); ho != nil {
			if rpd, ok := ho.Data.(*mtlRenderPassDescData); ok && rpd != nil {
				rpd.ClearR = float32(rt.CPU.GetD(0))
				rpd.ClearG = float32(rt.CPU.GetD(1))
				rpd.ClearB = float32(rt.CPU.GetD(2))
				rpd.ClearA = float32(rt.CPU.GetD(3))
			}
		}
	})
	rt.AddMethod("MTLRenderPassColorAttachmentDescriptor", "setLoadAction:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if rpd, ok := ho.Data.(*mtlRenderPassDescData); ok && rpd != nil {
				rpd.LoadAction = int64(rt.CPU.X[2])
			}
		}
	})
	rt.AddMethod("MTLRenderPassDepthAttachmentDescriptor", "setClearDepth:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if rpd, ok := ho.Data.(*mtlRenderPassDescData); ok && rpd != nil {
				rpd.ClearDepth = float32(rt.CPU.GetD(0))
			}
		}
	})

	// ---- MTLCommandQueue & MTLCommandBuffer & MTLRenderCommandEncoder ----
	rt.AddMethod("MTLCommandQueue", "commandBuffer", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLCommandBuffer", &mtlCmdBufData{})
	})
	rt.AddMethod("MTLCommandBuffer", "renderCommandEncoderWithDescriptor:", func(rt *objc.Runtime, self uint64, sel string) {
		rpd := getPassDesc(rt.CPU.X[2])
		gl.Resize(e.SurfaceWidth, e.SurfaceHeight)
		gl.Viewport(0, 0, e.SurfaceWidth, e.SurfaceHeight)
		if rpd.LoadAction == 2 { // MTLLoadActionClear
			gl.ClearColor(rpd.ClearR, rpd.ClearG, rpd.ClearB, rpd.ClearA)
			mask := uint32(gpu.GL_COLOR_BUFFER_BIT | gpu.GL_DEPTH_BUFFER_BIT)
			gl.ClearDepthf(rpd.ClearDepth)
			gl.Clear(mask)
		}
		enc := &mtlEncoderData{
			VertBufs: make(map[int]mtlBoundBuf),
			FragBufs: make(map[int]mtlBoundBuf),
			FragTexs: make(map[int]*mtlTextureData),
		}
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderCommandEncoder", enc)
	})
	rt.AddMethod("MTLCommandBuffer", "presentDrawable:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if cb, ok := ho.Data.(*mtlCmdBufData); ok && cb != nil {
				cb.Presented = true
			}
		}
	})
	rt.AddMethod("MTLCommandBuffer", "commit", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if cb, ok := ho.Data.(*mtlCmdBufData); ok && cb != nil && cb.Presented {
				gl.SwapBuffers()
				return
			}
		}
		gl.Flush()
	})

	getEnc := func(self uint64) *mtlEncoderData {
		if ho := rt.GetHostObj(self); ho != nil {
			if enc, ok := ho.Data.(*mtlEncoderData); ok && enc != nil {
				return enc
			}
		}
		return nil
	}
	rt.AddMethod("MTLRenderCommandEncoder", "setRenderPipelineState:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if enc == nil {
			return
		}
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if ps, ok := ho.Data.(*mtlPipelineStateData); ok && ps != nil {
				enc.Pipeline = ps
				gl.UseProgram(ps.GLProgID)
			}
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setDepthStencilState:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if dw, ok := ho.Data.(bool); ok {
				gl.Enable(gpu.GL_DEPTH_TEST)
				gl.DepthFunc(0x0201) // GL_LESS
				gl.DepthMask(dw)
			}
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setCullMode:", func(rt *objc.Runtime, self uint64, sel string) {
		mode := rt.CPU.X[2]
		if mode == 0 {
			gl.Disable(gpu.GL_CULL_FACE)
		} else {
			gl.Enable(gpu.GL_CULL_FACE)
			if mode == 1 {
				gl.CullFace(0x0404) // GL_FRONT
			} else {
				gl.CullFace(0x0405) // GL_BACK
			}
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setVertexBuffer:offset:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if enc == nil {
			return
		}
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if bd, ok := ho.Data.(*mtlBufferData); ok && bd != nil {
				enc.VertBufs[int(rt.CPU.X[4])] = mtlBoundBuf{
					GuestVA: bd.GuestVA, Offset: rt.CPU.X[3], Length: bd.Length, GLBufID: bd.GLBufID,
				}
			}
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setVertexBytes:length:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if enc == nil || rt.CPU.X[2] == 0 || rt.CPU.X[3] == 0 {
			return
		}
		enc.VertBufs[int(rt.CPU.X[4])] = mtlBoundBuf{
			Inline: rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3]),
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setFragmentBuffer:offset:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if enc == nil {
			return
		}
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if bd, ok := ho.Data.(*mtlBufferData); ok && bd != nil {
				enc.FragBufs[int(rt.CPU.X[4])] = mtlBoundBuf{
					GuestVA: bd.GuestVA, Offset: rt.CPU.X[3], Length: bd.Length, GLBufID: bd.GLBufID,
				}
			}
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setFragmentBytes:length:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if enc == nil || rt.CPU.X[2] == 0 || rt.CPU.X[3] == 0 {
			return
		}
		enc.FragBufs[int(rt.CPU.X[4])] = mtlBoundBuf{
			Inline: rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3]),
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setFragmentTexture:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if enc == nil {
			return
		}
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if td, ok := ho.Data.(*mtlTextureData); ok && td != nil {
				enc.FragTexs[int(rt.CPU.X[3])] = td
			}
		}
	})
	rt.AddMethod("MTLRenderCommandEncoder", "setFragmentSamplerState:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("MTLRenderCommandEncoder", "endEncoding", func(rt *objc.Runtime, self uint64, sel string) {})

	bindMetalDrawState := func(enc *mtlEncoderData) bool {
		if enc == nil || enc.Pipeline == nil {
			return false
		}
		ps := enc.Pipeline
		gl.UseProgram(ps.GLProgID)

		// 1. Upload flattened uniform buffer fields from vertex & fragment bound buffers
		for _, uf := range ps.UniformFields {
			bb, ok := enc.VertBufs[uf.BufferIndex]
			if !ok {
				bb, ok = enc.FragBufs[uf.BufferIndex]
			}
			if !ok {
				continue
			}
			var raw []byte
			if len(bb.Inline) >= uf.ByteOffset+uf.ByteSize {
				raw = bb.Inline[uf.ByteOffset : uf.ByteOffset+uf.ByteSize]
			} else if bb.GuestVA != 0 {
				raw = rt.Mem.ReadBytes(bb.GuestVA+bb.Offset+uint64(uf.ByteOffset), uint64(uf.ByteSize))
			}
			if len(raw) < uf.ByteSize {
				continue
			}
			loc := gl.GetUniformLocation(ps.GLProgID, uf.GLSLName)
			if loc < 0 {
				continue
			}
			switch uf.GLSLType {
			case "float":
				gl.Uniform1f(loc, math.Float32frombits(binary.LittleEndian.Uint32(raw[:4])))
			case "vec2":
				gl.UniformVecBytes(gpu.OpUniform2fv, loc, raw[:8])
			case "vec3":
				gl.UniformVecBytes(gpu.OpUniform3fv, loc, raw[:12])
			case "vec4":
				gl.UniformVecBytes(gpu.OpUniform4fv, loc, raw[:16])
			case "mat3":
				gl.UniformMatrixBytes(gpu.OpUniformMatrix3fv, loc, false, raw[:36])
			case "mat4":
				gl.UniformMatrixBytes(gpu.OpUniformMatrix4fv, loc, false, raw[:64])
			case "int":
				gl.Uniform1i(loc, int32(binary.LittleEndian.Uint32(raw[:4])))
			}
		}

		// 2. Bind vertex buffer(0) attributes
		if len(ps.VertexAttrs) > 0 {
			if vb, ok := enc.VertBufs[0]; ok {
				if vb.GLBufID != 0 && vb.GuestVA != 0 {
					data := rt.Mem.ReadBytes(vb.GuestVA, vb.Length)
					gl.BindBuffer(gpu.GL_ARRAY_BUFFER, vb.GLBufID)
					gl.BufferData(gpu.GL_ARRAY_BUFFER, len(data), data, gpu.GL_DYNAMIC_DRAW)
					for _, va := range ps.VertexAttrs {
						comps := glslAttrComps(va.GLSLType)
						gl.EnableVertexAttribArray(uint32(va.Location))
						gl.VertexAttribPointer(uint32(va.Location), int32(comps), gpu.GL_FLOAT, false, ps.VertexStride, vb.Offset+uint64(va.Offset))
					}
				}
			}
		}

		// 3. Bind fragment textures
		for _, tb := range ps.Textures {
			if td, ok := enc.FragTexs[tb.Index]; ok && td != nil {
				gl.ActiveTexture(gpu.GL_TEXTURE0 + uint32(tb.Index))
				gl.BindTexture(gpu.GL_TEXTURE_2D, td.GLTexID)
				loc := gl.GetUniformLocation(ps.GLProgID, tb.VarName)
				if loc >= 0 {
					gl.Uniform1i(loc, int32(tb.Index))
				}
			}
		}
		return true
	}

	mtlPrimToGL := func(p uint64) uint32 {
		switch p {
		case 0:
			return gpu.GL_POINTS
		case 1:
			return gpu.GL_LINES
		case 2:
			return gpu.GL_LINE_STRIP
		case 3:
			return gpu.GL_TRIANGLES
		case 4:
			return gpu.GL_TRIANGLE_STRIP
		default:
			return gpu.GL_TRIANGLES
		}
	}

	rt.AddMethod("MTLRenderCommandEncoder", "drawPrimitives:vertexStart:vertexCount:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if !bindMetalDrawState(enc) {
			return
		}
		gl.DrawArrays(mtlPrimToGL(rt.CPU.X[2]), int32(rt.CPU.X[3]), int32(rt.CPU.X[4]), gm)
	})
	rt.AddMethod("MTLRenderCommandEncoder", "drawPrimitives:vertexStart:vertexCount:instanceCount:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if !bindMetalDrawState(enc) {
			return
		}
		gl.DrawArraysInstanced(mtlPrimToGL(rt.CPU.X[2]), int32(rt.CPU.X[3]), int32(rt.CPU.X[4]), int32(rt.CPU.X[5]), gm)
	})
	rt.AddMethod("MTLRenderCommandEncoder", "drawIndexedPrimitives:indexCount:indexType:indexBuffer:indexBufferOffset:", func(rt *objc.Runtime, self uint64, sel string) {
		enc := getEnc(self)
		if !bindMetalDrawState(enc) {
			return
		}
		mode := mtlPrimToGL(rt.CPU.X[2])
		count := int32(rt.CPU.X[3])
		idxType := uint32(gpu.GL_UNSIGNED_SHORT)
		if rt.CPU.X[4] == 1 {
			idxType = gpu.GL_UNSIGNED_INT
		}
		if ho := rt.GetHostObj(rt.CPU.X[5]); ho != nil {
			if ib, ok := ho.Data.(*mtlBufferData); ok && ib != nil {
				data := rt.Mem.ReadBytes(ib.GuestVA, ib.Length)
				gl.BindBuffer(gpu.GL_ELEMENT_ARRAY_BUFFER, ib.GLBufID)
				gl.BufferData(gpu.GL_ELEMENT_ARRAY_BUFFER, len(data), data, gpu.GL_DYNAMIC_DRAW)
				gl.DrawElements(mode, count, idxType, rt.CPU.X[6], gm)
			}
		}
	})

	// ---- CAMetalLayer & MTKView ----
	rt.AddMethod("CAMetalLayer", "nextDrawable", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("CAMetalDrawable", nil)
	})
	rt.AddMethod("CAMetalDrawable", "texture", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("MTLTexture", &mtlTextureData{Width: e.SurfaceWidth, Height: e.SurfaceHeight})
	})

	getMTK := func(self uint64) *mtkViewData {
		if mv := e.MTKViews[self]; mv != nil {
			return mv
		}
		mv := &mtkViewData{Device: getDevice(), PreferredFPS: 60, ClearA: 1, ClearDepth: 1}
		e.MTKViews[self] = mv
		return mv
	}
	rt.AddMethod("MTKView", "initWithFrame:device:", func(rt *objc.Runtime, self uint64, sel string) {
		mv := getMTK(self)
		if rt.CPU.X[2] != 0 {
			mv.Device = rt.CPU.X[2]
		}
		e.ActiveMTKView = self
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("MTKView", "device", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = getMTK(self).Device })
	rt.AddMethod("MTKView", "setDevice:", func(rt *objc.Runtime, self uint64, sel string) {
		getMTK(self).Device = rt.CPU.X[2]
		e.ActiveMTKView = self
	})
	rt.AddMethod("MTKView", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		mv := getMTK(self)
		mv.Delegate = rt.CPU.X[2]
		e.ActiveMTKView = self
		if mv.Delegate != 0 {
			// Notify drawableSizeWillChange: and kick first frame
			rt.CPU.SetD(0, float64(e.SurfaceWidth))
			rt.CPU.SetD(1, float64(e.SurfaceHeight))
			rt.CallObjC(mv.Delegate, "mtkView:drawableSizeWillChange:", self)
			rt.CallObjC(mv.Delegate, "drawInMTKView:", self)
		}
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
	})
	rt.AddMethod("MTKView", "setClearColor:", func(rt *objc.Runtime, self uint64, sel string) {
		mv := getMTK(self)
		mv.ClearR = float32(rt.CPU.GetD(0))
		mv.ClearG = float32(rt.CPU.GetD(1))
		mv.ClearB = float32(rt.CPU.GetD(2))
		mv.ClearA = float32(rt.CPU.GetD(3))
	})
	rt.AddMethod("MTKView", "setColorPixelFormat:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("MTKView", "setDepthStencilPixelFormat:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("MTKView", "setPreferredFramesPerSecond:", func(rt *objc.Runtime, self uint64, sel string) {
		getMTK(self).PreferredFPS = int64(rt.CPU.X[2])
	})
	rt.AddMethod("MTKView", "setPaused:", func(rt *objc.Runtime, self uint64, sel string) {
		getMTK(self).Paused = rt.CPU.X[2] != 0
	})
	rt.AddMethod("MTKView", "drawableSize", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, float64(e.SurfaceWidth))
		rt.CPU.SetD(1, float64(e.SurfaceHeight))
	})
	rt.AddMethod("MTKView", "currentDrawable", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("CAMetalDrawable", nil)
	})
	rt.AddMethod("MTKView", "currentRenderPassDescriptor", func(rt *objc.Runtime, self uint64, sel string) {
		mv := getMTK(self)
		rt.CPU.X[0] = rt.AllocHostObj("MTLRenderPassDescriptor", &mtlRenderPassDescData{
			ClearR: mv.ClearR, ClearG: mv.ClearG, ClearB: mv.ClearB, ClearA: mv.ClearA,
			ClearDepth: mv.ClearDepth, LoadAction: 2, HasDepth: true,
		})
	})
}

func glslAttrComps(gt string) int {
	switch gt {
	case "float":
		return 1
	case "vec2":
		return 2
	case "vec3":
		return 3
	case "vec4":
		return 4
	default:
		return 4
	}
}

func glslAttrByteSize(gt string) int {
	switch gt {
	case "float":
		return 4
	case "vec2":
		return 8
	case "vec3", "vec4":
		return 16 // Metal SIMD float3 is 16-byte aligned
	default:
		return 16
	}
}
