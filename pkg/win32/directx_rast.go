package win32

import (
	"math"
	"strings"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

func dxFormatByteSize(fmtVal uint32) uint32 {
	switch fmtVal {
	case 2: // DXGI_FORMAT_R32G32B32A32_FLOAT
		return 16
	case 6: // DXGI_FORMAT_R32G32B32_FLOAT
		return 12
	case 16: // DXGI_FORMAT_R32G32_FLOAT
		return 8
	case 28, 87: // R8G8B8A8_UNORM, B8G8R8A8_UNORM
		return 4
	case 41, 42, 43: // R32_FLOAT/UINT/SINT
		return 4
	default:
		return 12
	}
}

func clampByte(f float32) byte {
	if f <= 0 {
		return 0
	}
	if f >= 1 {
		return 255
	}
	return byte(f*255.0 + 0.5)
}

func (r *Runtime) dxClearColor(cr, cg, cb, _ float32) {
	red, grn, blu := clampByte(cr), clampByte(cg), clampByte(cb)
	for i := 0; i < len(r.Framebuffer); i += 4 {
		r.Framebuffer[i+0] = red
		r.Framebuffer[i+1] = grn
		r.Framebuffer[i+2] = blu
		r.Framebuffer[i+3] = 0xff
	}
	r.fbDirty = true
}

func (r *Runtime) dxClearDepth(z float32) {
	for i := range r.DepthBuffer {
		r.DepthBuffer[i] = z
	}
}

func (r *Runtime) dxPresentFrame(c *x86.CPU) {
	r.fbDirty = true
	r.FrameCount++
	r.FlushScreen()
	if r.OnNeedVSync != nil {
		r.OnNeedVSync()
	}
	// Yield after rendering boot frame(s) so browser event loop stays 60fps interactive!
	if r.InBrowserWorker || r.FrameCount >= r.MaxFramesBoot {
		c.Halted = true
	}
}

func (r *Runtime) dxSyncConstantBuffer(addr uint64, size uint32) {
	if addr == 0 || size < 64 {
		return
	}
	var m [16]float32
	nonZero := 0
	allFinite := true
	for i := 0; i < 16; i++ {
		f := r.Mem.ReadF32(addr + uint64(i*4))
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) || math.Abs(float64(f)) > 1e6 {
			allFinite = false
			break
		}
		if f != 0 {
			nonZero++
		}
		m[i] = f
	}
	if allFinite && nonZero >= 3 {
		r.dx.cbMatrix = m
		r.dx.hasCBMatrix = true
	}
}

func xformVec4RowMajor(v [4]float32, m [16]float32) [4]float32 {
	return [4]float32{
		v[0]*m[0] + v[1]*m[4] + v[2]*m[8] + v[3]*m[12],
		v[0]*m[1] + v[1]*m[5] + v[2]*m[9] + v[3]*m[13],
		v[0]*m[2] + v[1]*m[6] + v[2]*m[10] + v[3]*m[14],
		v[0]*m[3] + v[1]*m[7] + v[2]*m[11] + v[3]*m[15],
	}
}

func xformVec4ColMajor(v [4]float32, m [16]float32) [4]float32 {
	return [4]float32{
		m[0]*v[0] + m[1]*v[1] + m[2]*v[2] + m[3]*v[3],
		m[4]*v[0] + m[5]*v[1] + m[6]*v[2] + m[7]*v[3],
		m[8]*v[0] + m[9]*v[1] + m[10]*v[2] + m[11]*v[3],
		m[12]*v[0] + m[13]*v[1] + m[14]*v[2] + m[15]*v[3],
	}
}

func (r *Runtime) dxProjectToScreen(v dxVertex, mvp [16]float32, useMat bool) (sx, sy, sz, invW float32, visible bool) {
	if v.preXform {
		w := v.w
		if w <= 0 {
			w = 1
		}
		return v.x, v.y, v.z, 1.0 / w, true
	}
	pos := [4]float32{v.x, v.y, v.z, 1.0}
	if useMat {
		// Note: HLSL column-major transposed vs DirectXMath row-major:
		// If m[3]==0 && m[7]==0 && m[11]==0 && (m[12]!=0 || m[13]!=0 || m[14]!=0), matrix is row-major;
		// if m[14]==0 && (m[11]!=0 || m[7]!=0), or m[11]==1/-1, handle both seamlessly!
		if math.Abs(float64(mvp[3])) < 1e-5 && math.Abs(float64(mvp[7])) < 1e-5 && (math.Abs(float64(mvp[11])) > 0.5 || math.Abs(float64(mvp[14])) > 0.01) {
			pos = xformVec4RowMajor(pos, mvp)
		} else if math.Abs(float64(mvp[12])) < 1e-5 && math.Abs(float64(mvp[13])) < 1e-5 && math.Abs(float64(mvp[14])) > 0.5 {
			pos = xformVec4ColMajor(pos, mvp)
		} else {
			pos = xformVec4RowMajor(pos, mvp)
		}
	}
	if pos[3] <= 0.0001 {
		return 0, 0, 0, 0, false
	}
	inv := 1.0 / pos[3]
	ndcX := pos[0] * inv
	ndcY := pos[1] * inv
	ndcZ := pos[2] * inv
	vpW := r.dx.vpW
	vpH := r.dx.vpH
	if vpW <= 0 {
		vpW = float32(r.SurfaceW)
	}
	if vpH <= 0 {
		vpH = float32(r.SurfaceH)
	}
	sx = r.dx.vpX + (ndcX*0.5+0.5)*vpW
	sy = r.dx.vpY + (0.5-ndcY*0.5)*vpH
	sz = max(0, min(1, ndcZ))
	return sx, sy, sz, inv, true
}

func (r *Runtime) dxRasterTriangle(v0, v1, v2 dxVertex, mvp [16]float32, useMat bool) {
	x0, y0, z0, _, ok0 := r.dxProjectToScreen(v0, mvp, useMat)
	x1, y1, z1, _, ok1 := r.dxProjectToScreen(v1, mvp, useMat)
	x2, y2, z2, _, ok2 := r.dxProjectToScreen(v2, mvp, useMat)
	if !ok0 || !ok1 || !ok2 {
		return
	}

	area := (x1-x0)*(y2-y0) - (y1-y0)*(x2-x0)
	if math.Abs(float64(area)) < 0.01 {
		return
	}
	// Accept both CW and CCW triangles so games with either cull mode render reliably!
	if area < 0 {
		x1, x2 = x2, x1
		y1, y2 = y2, y1
		z1, z2 = z2, z1
		v1, v2 = v2, v1
		area = -area
	}
	invArea := 1.0 / area

	minX := max(int32(0), int32(math.Floor(float64(min(x0, x1, x2)))))
	maxX := min(r.SurfaceW-1, int32(math.Ceil(float64(max(x0, x1, x2)))))
	minY := max(int32(0), int32(math.Floor(float64(min(y0, y1, y2)))))
	maxY := min(r.SurfaceH-1, int32(math.Ceil(float64(max(y0, y1, y2)))))

	tex := r.dx.activeTex
	var texBytes []byte
	if tex != nil && tex.isTex && tex.texW > 0 && tex.texH > 0 {
		texBytes, _ = r.Mem.Slice(tex.guestPtr, uint64(tex.size))
	}

	w := int(r.SurfaceW)
	for py := minY; py <= maxY; py++ {
		fy := float32(py) + 0.5
		for px := minX; px <= maxX; px++ {
			fx := float32(px) + 0.5
			w0 := ((x1-fx)*(y2-fy) - (y1-fy)*(x2-fx)) * invArea
			w1 := ((x2-fx)*(y0-fy) - (y2-fy)*(x0-fx)) * invArea
			w2 := 1.0 - w0 - w1
			if w0 < -0.0001 || w1 < -0.0001 || w2 < -0.0001 {
				continue
			}
			z := w0*z0 + w1*z1 + w2*z2
			pidx := int(py)*w + int(px)
			if z > r.DepthBuffer[pidx]+0.0001 {
				continue
			}
			r.DepthBuffer[pidx] = z

			cr := w0*v0.r + w1*v1.r + w2*v2.r
			cg := w0*v0.g + w1*v1.g + w2*v2.g
			cb := w0*v0.b + w1*v1.b + w2*v2.b

			if len(texBytes) > 0 {
				tu := w0*v0.u + w1*v1.u + w2*v2.u
				tv := w0*v0.v + w1*v1.v + w2*v2.v
				tu = tu - float32(math.Floor(float64(tu)))
				tv = tv - float32(math.Floor(float64(tv)))
				tx := min(int(tex.texW)-1, max(0, int(tu*float32(tex.texW))))
				ty := min(int(tex.texH)-1, max(0, int(tv*float32(tex.texH))))
				ti := (ty*int(tex.texW) + tx) * 4
				if ti+3 < len(texBytes) {
					cr *= float32(texBytes[ti+0]) / 255.0
					cg *= float32(texBytes[ti+1]) / 255.0
					cb *= float32(texBytes[ti+2]) / 255.0
				}
			}

			fi := pidx * 4
			r.Framebuffer[fi+0] = clampByte(cr)
			r.Framebuffer[fi+1] = clampByte(cg)
			r.Framebuffer[fi+2] = clampByte(cb)
			r.Framebuffer[fi+3] = 0xff
		}
	}
	r.fbDirty = true
}

func (r *Runtime) dxReadD3D9Vertex(addr uint64, fvf uint32, stride uint32) dxVertex {
	v := dxVertex{w: 1, r: 0.25, g: 0.75, b: 0.98, a: 1}
	off := uint64(0)
	posMask := fvf & 0x00e
	if posMask == 0x004 { // D3DFVF_XYZRHW
		v.x = r.Mem.ReadF32(addr + 0)
		v.y = r.Mem.ReadF32(addr + 4)
		v.z = r.Mem.ReadF32(addr + 8)
		v.w = r.Mem.ReadF32(addr + 12)
		v.preXform = true
		off = 16
	} else { // D3DFVF_XYZ
		v.x = r.Mem.ReadF32(addr + 0)
		v.y = r.Mem.ReadF32(addr + 4)
		v.z = r.Mem.ReadF32(addr + 8)
		off = 12
	}
	if (fvf & 0x010) != 0 { // D3DFVF_NORMAL
		off += 12
	}
	if (fvf&0x040) != 0 || (fvf == 0 && stride >= 16) { // D3DFVF_DIFFUSE
		if off+4 <= uint64(stride) || stride == 0 {
			c := r.Mem.Read32(addr + off) // 0xAARRGGBB
			v.r = float32((c>>16)&0xff) / 255.0
			v.g = float32((c>>8)&0xff) / 255.0
			v.b = float32(c&0xff) / 255.0
			v.a = float32((c>>24)&0xff) / 255.0
			off += 4
		}
	}
	if (fvf & 0xf00) != 0 { // D3DFVF_TEX1+
		v.u = r.Mem.ReadF32(addr + off)
		v.v = r.Mem.ReadF32(addr + off + 4)
	}
	return v
}

func (r *Runtime) dxDrawD3D9(vBase uint64, stride uint32, primType, startV, primCnt uint32, ibAddr uint64, ib32 bool) {
	if vBase == 0 || primCnt == 0 {
		return
	}
	if stride == 0 {
		stride = 16
	}
	mvp := identMat4()
	useMat := false
	if r.dx.d3d9HasMat {
		mvp = mulMat4(mulMat4(r.dx.d3d9World, r.dx.d3d9View), r.dx.d3d9Proj)
		useMat = true
	} else if r.dx.hasCBMatrix {
		mvp = r.dx.cbMatrix
		useMat = true
	}

	getV := func(i uint32) dxVertex {
		idx := startV + i
		if ibAddr != 0 {
			if ib32 {
				idx = r.Mem.Read32(ibAddr + uint64(i)*4)
			} else {
				idx = uint32(r.Mem.Read16(ibAddr + uint64(i)*2))
			}
		}
		return r.dxReadD3D9Vertex(vBase+uint64(idx)*uint64(stride), r.dx.d3d9FVF, stride)
	}

	switch primType {
	case 4: // D3DPT_TRIANGLELIST
		for p := uint32(0); p < primCnt; p++ {
			r.dxRasterTriangle(getV(p*3), getV(p*3+1), getV(p*3+2), mvp, useMat)
		}
	case 5: // D3DPT_TRIANGLESTRIP
		for p := uint32(0); p < primCnt; p++ {
			if p%2 == 0 {
				r.dxRasterTriangle(getV(p), getV(p+1), getV(p+2), mvp, useMat)
			} else {
				r.dxRasterTriangle(getV(p), getV(p+2), getV(p+1), mvp, useMat)
			}
		}
	case 6: // D3DPT_TRIANGLEFAN
		v0 := getV(0)
		for p := uint32(0); p < primCnt; p++ {
			r.dxRasterTriangle(v0, getV(p+1), getV(p+2), mvp, useMat)
		}
	case 2: // D3DPT_LINELIST
		for p := uint32(0); p < primCnt; p++ {
			va, vb := getV(p*2), getV(p*2+1)
			x0, y0, _, _, ok0 := r.dxProjectToScreen(va, mvp, useMat)
			x1, y1, _, _, ok1 := r.dxProjectToScreen(vb, mvp, useMat)
			if ok0 && ok1 {
				col := 0xff000000 | (uint32(clampByte(va.r)) << 16) | (uint32(clampByte(va.g)) << 8) | uint32(clampByte(va.b))
				r.drawLinePixels(r.Framebuffer, r.SurfaceW, r.SurfaceH, int32(x0), int32(y0), int32(x1), int32(y1), col)
			}
		}
	}
}

func (r *Runtime) dxReadD3D11Vertex(addr uint64, stride uint32, elems []dxInputElem, vIdx uint32) dxVertex {
	// Default pleasant procedural palette per vertex index when shader uses SV_VertexID without color attribute
	palette := [3][3]float32{{0.96, 0.35, 0.45}, {0.22, 0.85, 0.58}, {0.25, 0.65, 0.98}}
	pal := palette[vIdx%3]
	v := dxVertex{w: 1, r: pal[0], g: pal[1], b: pal[2], a: 1}
	if addr == 0 {
		// Fullscreen / procedural SV_VertexID triangle fallback!
		pts := [3][2]float32{{0.0, 0.6}, {0.6, -0.6}, {-0.6, -0.6}}
		pt := pts[vIdx%3]
		v.x, v.y = pt[0], pt[1]
		return v
	}
	if len(elems) > 0 {
		for _, el := range elems {
			p := addr + uint64(el.offset)
			switch {
			case strings.HasPrefix(el.semantic, "POS"):
				v.x = r.Mem.ReadF32(p + 0)
				v.y = r.Mem.ReadF32(p + 4)
				if dxFormatByteSize(el.format) >= 12 {
					v.z = r.Mem.ReadF32(p + 8)
				}
			case strings.HasPrefix(el.semantic, "COL"):
				if el.format == 28 || el.format == 87 { // R8G8B8A8 / B8G8R8A8
					c := r.Mem.Read32(p)
					if el.format == 87 {
						v.b = float32(c&0xff) / 255.0
						v.g = float32((c>>8)&0xff) / 255.0
						v.r = float32((c>>16)&0xff) / 255.0
					} else {
						v.r = float32(c&0xff) / 255.0
						v.g = float32((c>>8)&0xff) / 255.0
						v.b = float32((c>>16)&0xff) / 255.0
					}
				} else {
					v.r = r.Mem.ReadF32(p + 0)
					v.g = r.Mem.ReadF32(p + 4)
					v.b = r.Mem.ReadF32(p + 8)
				}
			case strings.HasPrefix(el.semantic, "TEX"):
				v.u = r.Mem.ReadF32(p + 0)
				v.v = r.Mem.ReadF32(p + 4)
			}
		}
		return v
	}

	// Heuristic layout based on vertex stride when InputLayout wasn't explicitly parsed (e.g. D3D12)
	v.x = r.Mem.ReadF32(addr + 0)
	v.y = r.Mem.ReadF32(addr + 4)
	if stride >= 12 {
		v.z = r.Mem.ReadF32(addr + 8)
	}
	if stride >= 24 { // float3 pos + float3/4 color
		cr := r.Mem.ReadF32(addr + 12)
		cg := r.Mem.ReadF32(addr + 16)
		cb := r.Mem.ReadF32(addr + 20)
		if cr >= 0 && cr <= 1.5 && cg >= 0 && cg <= 1.5 && cb >= 0 && cb <= 1.5 && (cr+cg+cb) > 0.01 {
			v.r, v.g, v.b = cr, cg, cb
		}
	} else if stride == 16 { // float3 pos + uint32 color OR float2 pos + float2 uv
		c := r.Mem.Read32(addr + 12)
		if c != 0 && c != 0x3f800000 {
			v.r = float32(c&0xff) / 255.0
			v.g = float32((c>>8)&0xff) / 255.0
			v.b = float32((c>>16)&0xff) / 255.0
		}
	}
	if stride >= 32 {
		v.u = r.Mem.ReadF32(addr + 24)
		v.v = r.Mem.ReadF32(addr + 28)
	}
	return v
}

func (r *Runtime) dxDrawD3D11Or12(count, startLoc uint32, baseV int32, indexed bool) {
	if count == 0 {
		return
	}
	elems := r.dx.layouts[r.dx.activeLayout]
	stride := r.dx.vbStride
	if stride == 0 {
		stride = 28
	}
	vBase := r.dx.vbAddr + uint64(r.dx.vbOffset)

	getV := func(i uint32) dxVertex {
		var vIdx uint32
		if indexed && r.dx.ibAddr != 0 {
			ibBase := r.dx.ibAddr + uint64(r.dx.ibOffset)
			if r.dx.ibIs32 {
				vIdx = uint32(int32(r.Mem.Read32(ibBase+uint64(startLoc+i)*4)) + baseV)
			} else {
				vIdx = uint32(int32(r.Mem.Read16(ibBase+uint64(startLoc+i)*2)) + baseV)
			}
		} else {
			vIdx = startLoc + i
		}
		if r.dx.vbAddr == 0 {
			return r.dxReadD3D11Vertex(0, 0, elems, vIdx)
		}
		return r.dxReadD3D11Vertex(vBase+uint64(vIdx)*uint64(stride), stride, elems, vIdx)
	}

	topo := r.dx.topology
	if topo == 0 {
		topo = 4
	}
	switch topo {
	case 4: // TRIANGLELIST
		for i := uint32(0); i+2 < count; i += 3 {
			r.dxRasterTriangle(getV(i), getV(i+1), getV(i+2), r.dx.cbMatrix, r.dx.hasCBMatrix)
		}
	case 5: // TRIANGLESTRIP
		for i := uint32(0); i+2 < count; i++ {
			if i%2 == 0 {
				r.dxRasterTriangle(getV(i), getV(i+1), getV(i+2), r.dx.cbMatrix, r.dx.hasCBMatrix)
			} else {
				r.dxRasterTriangle(getV(i), getV(i+2), getV(i+1), r.dx.cbMatrix, r.dx.hasCBMatrix)
			}
		}
	case 2: // LINELIST
		for i := uint32(0); i+1 < count; i += 2 {
			va, vb := getV(i), getV(i+1)
			x0, y0, _, _, ok0 := r.dxProjectToScreen(va, r.dx.cbMatrix, r.dx.hasCBMatrix)
			x1, y1, _, _, ok1 := r.dxProjectToScreen(vb, r.dx.cbMatrix, r.dx.hasCBMatrix)
			if ok0 && ok1 {
				col := 0xff000000 | (uint32(clampByte(va.r)) << 16) | (uint32(clampByte(va.g)) << 8) | uint32(clampByte(va.b))
				r.drawLinePixels(r.Framebuffer, r.SurfaceW, r.SurfaceH, int32(x0), int32(y0), int32(x1), int32(y1), col)
			}
		}
	}
}
