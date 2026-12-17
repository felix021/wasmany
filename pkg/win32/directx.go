package win32

import (
	"encoding/binary"
	"strings"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

// Clean-room DirectX 9 (d3d9.dll), DXGI (dxgi.dll), DirectX 10/11 (d3d11.dll, d3dcompiler_47.dll),
// and DirectX 12 (d3d12.dll) COM Vtable & 3D/2D Software+Canvas2D Rasterizer Engine.
// Focuses on real binary ABI compatibility with Microsoft / MinGW DirectX 9-12 games.

type dxBuffer struct {
	guestPtr uint64
	size     uint32
	stride   uint32
	isTex    bool
	texW     int32
	texH     int32
}

type dxInputElem struct {
	semantic string
	offset   uint32
	format   uint32
}

type dxVertex struct {
	x, y, z, w float32
	r, g, b, a float32
	u, v       float32
	preXform   bool // D3DFVF_XYZRHW
}

type dxState struct {
	vtables map[string]uint64
	objects map[uint64]string // comObjAddr -> ifaceKind
	buffers map[uint64]*dxBuffer
	layouts map[uint64][]dxInputElem

	// Pipeline state shared across D3D9 / D3D11 / D3D12
	vpX, vpY, vpW, vpH float32
	topology           uint32 // 4=TRIANGLELIST, 5=TRIANGLESTRIP, 2=LINELIST, 3=LINESTRIP, 1=POINTLIST

	// D3D9 state
	d3d9FVF        uint32
	d3d9World      [16]float32
	d3d9View       [16]float32
	d3d9Proj       [16]float32
	d3d9HasMat     bool
	d3d9StreamBuf  uint64
	d3d9StreamOff  uint32
	d3d9StreamStr  uint32
	d3d9IndexBuf   uint64
	d3d9Index32    bool

	// D3D11 / D3D12 state
	vbAddr         uint64
	vbStride       uint32
	vbOffset       uint32
	vbSize         uint32
	ibAddr         uint64
	ibIs32         bool
	ibOffset       uint32
	activeLayout   uint64
	cbAddr         uint64
	cbSize         uint32
	hasCBMatrix    bool
	cbMatrix       [16]float32
	activeTex      *dxBuffer
	fenceValues    map[uint64]uint64
	backBufIdx     uint32
}

func identMat4() [16]float32 {
	return [16]float32{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	}
}

func mulMat4(a, b [16]float32) [16]float32 {
	var out [16]float32
	for r := 0; r < 4; r++ {
		for col := 0; col < 4; col++ {
			var s float32
			for k := 0; k < 4; k++ {
				s += a[r*4+k] * b[k*4+col]
			}
			out[r*4+col] = s
		}
	}
	return out
}

func (r *Runtime) initDirectXState() {
	r.dx = &dxState{
		vtables:     make(map[string]uint64),
		objects:     make(map[uint64]string),
		buffers:     make(map[uint64]*dxBuffer),
		layouts:     make(map[uint64][]dxInputElem),
		fenceValues: make(map[uint64]uint64),
		vpW:         float32(r.SurfaceW),
		vpH:         float32(r.SurfaceH),
		topology:    4, // D3D11_PRIMITIVE_TOPOLOGY_TRIANGLELIST
		d3d9World:   identMat4(),
		d3d9View:    identMat4(),
		d3d9Proj:    identMat4(),
		cbMatrix:    identMat4(),
	}
}

// comSlotArgCounts32 lists the number of 32-bit stack DWORDs (including `this`!) for Win32 stdcall COM methods.
// In Win64 mode, nArgs32 is unused because x64 uses caller-cleaned shadow space + `RET`.
func comMethodArgs32(iface string, slot int) int {
	// Common IUnknown: 0=QueryInterface(3), 1=AddRef(1), 2=Release(1)
	if slot == 0 {
		return 3
	}
	if slot == 1 || slot == 2 {
		return 1
	}
	switch iface {
	case "IDirect3D9":
		counts := map[int]int{4: 1, 5: 4, 6: 3, 7: 5, 8: 3, 9: 6, 10: 7, 11: 6, 12: 6, 13: 5, 14: 4, 15: 2, 16: 7}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "IDirect3DDevice9":
		counts := map[int]int{
			3: 1, 4: 1, 6: 2, 7: 2, 8: 3, 16: 2, 17: 5, 18: 5, 23: 9, 26: 7, 27: 7, 28: 9, 29: 9,
			34: 6, 35: 4, 37: 3, 38: 3, 41: 1, 42: 1, 43: 7, 44: 3, 45: 3, 47: 2, 48: 2, 49: 2,
			51: 3, 53: 3, 57: 3, 58: 3, 65: 3, 67: 4, 69: 4, 81: 4, 82: 7, 83: 5, 84: 9,
			86: 3, 87: 2, 89: 2, 91: 3, 92: 2, 94: 4, 100: 5, 104: 2, 106: 3, 107: 2, 109: 4,
		}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "IDirect3DVertexBuffer9", "IDirect3DIndexBuffer9":
		if slot == 11 {
			return 5 // Lock(this, OffsetToLock, SizeToLock, ppbData, Flags)
		}
		if slot == 12 {
			return 1 // Unlock(this)
		}
	case "IDirect3DTexture9":
		if slot == 18 {
			return 3 // GetSurfaceLevel
		}
		if slot == 19 {
			return 5 // LockRect
		}
		if slot == 20 {
			return 2 // UnlockRect
		}
	case "IDXGIFactory":
		counts := map[int]int{7: 3, 8: 3, 10: 4, 12: 3, 15: 7, 27: 3}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "IDXGIDevice":
		counts := map[int]int{6: 3, 7: 2, 12: 2, 13: 2}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "IDXGIAdapter":
		counts := map[int]int{6: 3, 7: 3, 8: 2, 10: 2}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "IDXGISwapChain":
		counts := map[int]int{8: 3, 9: 4, 10: 3, 12: 2, 13: 6, 18: 2, 22: 4, 36: 1}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D11Device":
		counts := map[int]int{
			3: 4, 5: 4, 7: 4, 8: 4, 9: 4, 10: 4, 11: 6, 12: 5, 15: 5, 18: 5,
			20: 3, 21: 3, 22: 3, 23: 3, 29: 3, 30: 4, 33: 4, 37: 1, 39: 1, 40: 2,
		}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D11DeviceContext":
		counts := map[int]int{
			7: 4, 8: 4, 9: 4, 10: 4, 11: 4, 12: 4, 13: 3, 14: 6, 15: 3, 16: 4,
			17: 2, 18: 6, 19: 4, 20: 6, 21: 5, 24: 2, 33: 4, 35: 4, 36: 3,
			43: 2, 44: 3, 45: 3, 47: 3, 48: 7, 50: 3, 53: 5, 110: 1, 111: 1,
		}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D10Blob":
		if slot == 3 || slot == 4 {
			return 1 // GetBufferPointer(this), GetBufferSize(this)
		}
	case "ID3D12Device":
		counts := map[int]int{
			7: 1, 8: 4, 9: 4, 10: 4, 11: 4, 12: 7, 13: 4, 14: 4, 15: 2, 16: 6,
			17: 3, 18: 4, 20: 4, 21: 4, 27: 8, 36: 5, 37: 1, 38: 9,
		}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D12CommandQueue":
		counts := map[int]int{10: 3, 14: 3, 15: 3, 16: 2}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D12CommandAllocator":
		if slot == 8 {
			return 1 // Reset(this)
		}
	case "ID3D12GraphicsCommandList":
		counts := map[int]int{
			9: 1, 10: 3, 11: 2, 12: 5, 13: 6, 15: 6, 16: 7, 17: 3, 20: 2, 21: 3, 22: 3,
			25: 2, 26: 3, 28: 3, 30: 2, 32: 3, 34: 4, 36: 5, 38: 3, 43: 2, 44: 4, 46: 5, 47: 7, 48: 5,
		}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D12DescriptorHeap":
		// Note: on Win32/Win64 C ABI, GetCPUDescriptorHandleForHeapStart returns D3D12_CPU_DESCRIPTOR_HANDLE (8-byte struct)!
		// In Microsoft C++ / MinGW C ABI, 8-byte struct return either returns in RAX OR takes hidden retPtr as arg 1!
		// We inspect both safely in handler!
		if slot == 9 || slot == 10 {
			return 2
		}
	case "ID3D12Resource":
		counts := map[int]int{8: 4, 9: 3, 11: 1}
		if n, ok := counts[slot]; ok {
			return n
		}
	case "ID3D12Fence":
		counts := map[int]int{8: 1, 9: 3, 10: 2}
		if n, ok := counts[slot]; ok {
			return n
		}
	}
	return 1
}

func (r *Runtime) allocCOMObject(iface string, numSlots int) uint64 {
	vtbl, ok := r.dx.vtables[iface]
	if !ok {
		ptrSz := uint64(4)
		if r.Mode64 {
			ptrSz = 8
		}
		vtbl = r.Mem.Calloc(uint64(numSlots), ptrSz)
		for i := 0; i < numSlots; i++ {
			tr := &winTrampoline{
				comIface: iface,
				comSlot:  i,
				nArgs32:  comMethodArgs32(iface, i),
			}
			tAddr := r.registerTramp(tr)
			r.writePtr(vtbl+uint64(i)*ptrSz, tAddr)
		}
		r.dx.vtables[iface] = vtbl
	}
	obj := r.Mem.Calloc(1, 64)
	r.writePtr(obj, vtbl)
	r.Mem.Write32(obj+16, 1) // refcount = 1
	r.dx.objects[obj] = iface
	return obj
}

func (r *Runtime) allocBlob(payload []byte) uint64 {
	obj := r.allocCOMObject("ID3D10Blob", 6)
	if len(payload) == 0 {
		payload = []byte("DXBC_WASMANY_BLOB")
	}
	buf := r.Mem.Malloc(uint64(len(payload)))
	r.Mem.WriteBytes(buf, payload)
	r.dx.buffers[obj] = &dxBuffer{guestPtr: buf, size: uint32(len(payload))}
	return obj
}

func (r *Runtime) buildDirectXHandler(dll, sym string) *winTrampoline {
	isDX := strings.HasPrefix(dll, "d3d9") ||
		strings.HasPrefix(dll, "d3dx9") ||
		strings.HasPrefix(dll, "dxgi") ||
		strings.HasPrefix(dll, "d3d10") ||
		strings.HasPrefix(dll, "d3d11") ||
		strings.HasPrefix(dll, "d3d12") ||
		strings.HasPrefix(dll, "d3dcompiler")
	if !isDX {
		return nil
	}

	mk := func(nArgs int, fn func(r *Runtime, c *x86.CPU) error) *winTrampoline {
		return &winTrampoline{dll: dll, name: sym, nArgs32: nArgs, fn: fn}
	}

	switch sym {
	case "Direct3DCreate9":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.GraphicsAPI = "d3d9"
			obj := r.allocCOMObject("IDirect3D9", 18)
			r.winRet(c, tr, obj)
			return nil
		})
		return tr

	case "Direct3DCreate9Ex":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			r.GraphicsAPI = "d3d9"
			outPtr := r.winArg(c, 1)
			obj := r.allocCOMObject("IDirect3D9", 22)
			if outPtr != 0 {
				r.writePtr(outPtr, obj)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "CreateDXGIFactory", "CreateDXGIFactory1":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			outPtr := r.winArg(c, 1)
			fac := r.allocCOMObject("IDXGIFactory", 36)
			if outPtr != 0 {
				r.writePtr(outPtr, fac)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "CreateDXGIFactory2":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			outPtr := r.winArg(c, 2)
			fac := r.allocCOMObject("IDXGIFactory", 36)
			if outPtr != 0 {
				r.writePtr(outPtr, fac)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3D11CreateDevice":
		var tr *winTrampoline
		tr = mk(10, func(r *Runtime, c *x86.CPU) error {
			r.GraphicsAPI = "d3d11"
			ppDevice := r.winArg(c, 7)
			pFeatOut := r.winArg(c, 8)
			ppCtx := r.winArg(c, 9)
			dev := r.allocCOMObject("ID3D11Device", 72)
			ctx := r.allocCOMObject("ID3D11DeviceContext", 148)
			if ppDevice != 0 {
				r.writePtr(ppDevice, dev)
			}
			if pFeatOut != 0 {
				r.Mem.Write32(pFeatOut, 0xb000) // D3D_FEATURE_LEVEL_11_0
			}
			if ppCtx != 0 {
				r.writePtr(ppCtx, ctx)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3D11CreateDeviceAndSwapChain":
		var tr *winTrampoline
		tr = mk(12, func(r *Runtime, c *x86.CPU) error {
			r.GraphicsAPI = "d3d11"
			pSwapDesc := r.winArg(c, 7)
			ppSwap := r.winArg(c, 8)
			ppDevice := r.winArg(c, 9)
			pFeatOut := r.winArg(c, 10)
			ppCtx := r.winArg(c, 11)
			if pSwapDesc != 0 {
				w := int32(r.Mem.Read32(pSwapDesc + 0))
				h := int32(r.Mem.Read32(pSwapDesc + 4))
				if w > 0 && h > 0 {
					r.resizeBuffers(w, h)
					r.dx.vpW, r.dx.vpH = float32(w), float32(h)
				}
			}
			swap := r.allocCOMObject("IDXGISwapChain", 48)
			dev := r.allocCOMObject("ID3D11Device", 72)
			ctx := r.allocCOMObject("ID3D11DeviceContext", 148)
			if ppSwap != 0 {
				r.writePtr(ppSwap, swap)
			}
			if ppDevice != 0 {
				r.writePtr(ppDevice, dev)
			}
			if pFeatOut != 0 {
				r.Mem.Write32(pFeatOut, 0xb000)
			}
			if ppCtx != 0 {
				r.writePtr(ppCtx, ctx)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3DCompile", "D3DCompileFromFile":
		var tr *winTrampoline
		nArgs := 11
		if sym == "D3DCompileFromFile" {
			nArgs = 9
		}
		tr = mk(nArgs, func(r *Runtime, c *x86.CPU) error {
			var ppCode, ppErr uint64
			var srcBytes []byte
			if sym == "D3DCompile" {
				pSrc := r.winArg(c, 0)
				srcLen := r.winArg(c, 1)
				if pSrc != 0 && srcLen > 0 && srcLen < 256*1024 {
					srcBytes = r.Mem.ReadBytes(pSrc, srcLen)
				}
				ppCode = r.winArg(c, 9)
				ppErr = r.winArg(c, 10)
			} else {
				pFile := r.winArg(c, 0)
				if pFile != 0 {
					fname := r.winToVFSPath(r.readWString(pFile))
					if b, ok := r.Files[fname]; ok {
						srcBytes = b
					}
				}
				ppCode = r.winArg(c, 7)
				ppErr = r.winArg(c, 8)
			}
			blob := r.allocBlob(srcBytes)
			if ppCode != 0 {
				r.writePtr(ppCode, blob)
			}
			if ppErr != 0 {
				r.writePtr(ppErr, 0)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3D12CreateDevice":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			r.GraphicsAPI = "d3d12"
			ppDev := r.winArg(c, 3)
			dev := r.allocCOMObject("ID3D12Device", 68)
			if ppDev != 0 {
				r.writePtr(ppDev, dev)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3D12SerializeRootSignature":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			ppBlob := r.winArg(c, 2)
			ppErr := r.winArg(c, 3)
			if ppBlob != 0 {
				r.writePtr(ppBlob, r.allocBlob([]byte("D3D12_ROOT_SIG")))
			}
			if ppErr != 0 {
				r.writePtr(ppErr, 0)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3D12SerializeVersionedRootSignature":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			ppBlob := r.winArg(c, 1)
			ppErr := r.winArg(c, 2)
			if ppBlob != 0 {
				r.writePtr(ppBlob, r.allocBlob([]byte("D3D12_VROOT_SIG")))
			}
			if ppErr != 0 {
				r.writePtr(ppErr, 0)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "D3D12GetDebugInterface":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			ppDbg := r.winArg(c, 1)
			if ppDbg != 0 {
				r.writePtr(ppDbg, r.allocCOMObject("ID3D12Debug", 8))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	}

	var defTr *winTrampoline
	defTr = mk(0, func(r *Runtime, c *x86.CPU) error {
		r.winRet(c, defTr, 0)
		return nil
	})
	return defTr
}

func (r *Runtime) handleCOMMethod(c *x86.CPU, tr *winTrampoline) error {
	thisPtr := r.winArg(c, 0)
	slot := tr.comSlot

	// Universal IUnknown (0: QueryInterface, 1: AddRef, 2: Release)
	switch slot {
	case 0: // QueryInterface(this, riid, ppvObject)
		riid := r.winArg(c, 1)
		ppv := r.winArg(c, 2)
		outObj := thisPtr
		if riid != 0 {
			d1 := r.Mem.Read32(riid)
			switch d1 {
			case 0x54ec77fa, 0x77db970f, 0x05008617, 0x6007896c, 0x95b4f95f: // IDXGIDevice, IDXGIDevice1..4
				outObj = r.allocCOMObject("IDXGIDevice", 24)
			case 0x2411e7e1, 0x29038f61, 0x0aa1ae0a, 0x645967a4, 0x3c8d99d1: // IDXGIAdapter, IDXGIAdapter1..4
				outObj = r.allocCOMObject("IDXGIAdapter", 24)
			case 0x7b7166ec, 0x770aae78, 0x50c83a1c, 0x25483823, 0x1bc6ea02, 0x7632e1f5, 0xc1b6694f, 0xa4966eed: // IDXGIFactory..7
				outObj = r.allocCOMObject("IDXGIFactory", 36)
			case 0x6543dbb6, 0x79cf2233: // ID3D11InfoQueue, ID3D11Debug
				outObj = r.allocCOMObject("ID3D11Debug", 48)
			}
		}
		if ppv != 0 {
			r.writePtr(ppv, outObj)
		}
		r.winRet(c, tr, 0) // S_OK
		return nil
	case 1: // AddRef(this)
		rc := r.Mem.Read32(thisPtr+16) + 1
		r.Mem.Write32(thisPtr+16, rc)
		r.winRet(c, tr, uint64(rc))
		return nil
	case 2: // Release(this)
		rc := r.Mem.Read32(thisPtr + 16)
		if rc > 0 {
			rc--
		}
		r.Mem.Write32(thisPtr+16, rc)
		r.winRet(c, tr, uint64(rc))
		return nil
	}

	switch tr.comIface {
	// ==================== DirectX 9 ====================
	case "IDirect3D9":
		switch slot {
		case 4: // GetAdapterCount
			r.winRet(c, tr, 1)
			return nil
		case 6: // GetAdapterModeCount
			r.winRet(c, tr, 1)
			return nil
		case 8: // GetAdapterDisplayMode(this, Adapter, pMode)
			pMode := r.winArg(c, 2)
			if pMode != 0 {
				r.Mem.Write32(pMode+0, uint32(r.SurfaceW))
				r.Mem.Write32(pMode+4, uint32(r.SurfaceH))
				r.Mem.Write32(pMode+8, 60)
				r.Mem.Write32(pMode+12, 22) // D3DFMT_X8R8G8B8
			}
			r.winRet(c, tr, 0)
			return nil
		case 14: // GetDeviceCaps(this, Adapter, DeviceType, pCaps)
			pCaps := r.winArg(c, 3)
			if pCaps != 0 {
				r.Mem.Write32(pCaps+48, 0x00010000) // D3DDEVCAPS_HWTRANSFORMANDLIGHT
			}
			r.winRet(c, tr, 0)
			return nil
		case 16: // CreateDevice(this, Adapter, DeviceType, hFocusWindow, BehaviorFlags, pPresentationParameters, ppReturnedDeviceInterface)
			pPP := r.winArg(c, 5)
			ppDev := r.winArg(c, 6)
			if pPP != 0 {
				bw := int32(r.Mem.Read32(pPP + 0))
				bh := int32(r.Mem.Read32(pPP + 4))
				if bw > 0 && bh > 0 {
					r.resizeBuffers(bw, bh)
					r.dx.vpW, r.dx.vpH = float32(bw), float32(bh)
				}
			}
			dev := r.allocCOMObject("IDirect3DDevice9", 120)
			if ppDev != 0 {
				r.writePtr(ppDev, dev)
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "IDirect3DDevice9":
		switch slot {
		case 4: // GetAvailableTextureMem
			r.winRet(c, tr, 512*1024*1024)
			return nil
		case 17: // Present
			r.dxPresentFrame(c)
			r.winRet(c, tr, 0)
			return nil
		case 18: // GetBackBuffer
			ppSurf := r.winArg(c, 4)
			if ppSurf != 0 {
				r.writePtr(ppSurf, r.allocCOMObject("IDirect3DSurface9", 18))
			}
			r.winRet(c, tr, 0)
			return nil
		case 23: // CreateTexture(this, Width, Height, Levels, Usage, Format, Pool, ppTexture, pSharedHandle)
			tw, th := int32(r.winArg(c, 1)), int32(r.winArg(c, 2))
			ppTex := r.winArg(c, 7)
			tex := r.allocCOMObject("IDirect3DTexture9", 23)
			sz := uint32(max(1, int(tw))*max(1, int(th))) * 4
			buf := r.Mem.Calloc(1, uint64(sz))
			r.dx.buffers[tex] = &dxBuffer{guestPtr: buf, size: sz, stride: uint32(max(1, int(tw)) * 4), isTex: true, texW: tw, texH: th}
			if ppTex != 0 {
				r.writePtr(ppTex, tex)
			}
			r.winRet(c, tr, 0)
			return nil
		case 26: // CreateVertexBuffer(this, Length, Usage, FVF, Pool, ppVertexBuffer, pSharedHandle)
			length := uint32(r.winArg(c, 1))
			fvf := uint32(r.winArg(c, 3))
			ppVB := r.winArg(c, 5)
			vb := r.allocCOMObject("IDirect3DVertexBuffer9", 15)
			r.dx.buffers[vb] = &dxBuffer{guestPtr: r.Mem.Calloc(1, uint64(max(16, int(length)))), size: length, stride: fvf}
			if ppVB != 0 {
				r.writePtr(ppVB, vb)
			}
			r.winRet(c, tr, 0)
			return nil
		case 27: // CreateIndexBuffer(this, Length, Usage, Format, Pool, ppIndexBuffer, pSharedHandle)
			length := uint32(r.winArg(c, 1))
			fmtCode := uint32(r.winArg(c, 3)) // 101=INDEX16, 102=INDEX32
			ppIB := r.winArg(c, 5)
			ib := r.allocCOMObject("IDirect3DIndexBuffer9", 15)
			r.dx.buffers[ib] = &dxBuffer{guestPtr: r.Mem.Calloc(1, uint64(max(16, int(length)))), size: length, stride: fmtCode}
			if ppIB != 0 {
				r.writePtr(ppIB, ib)
			}
			r.winRet(c, tr, 0)
			return nil
		case 43: // Clear(this, Count, pRects, Flags, Color, Z, Stencil)
			flags := uint32(r.winArg(c, 3))
			col := uint32(r.winArg(c, 4)) // D3DCOLOR is 0xAARRGGBB!
			if (flags & 1) != 0 {         // D3DCLEAR_TARGET
				r.dxClearColor(float32((col>>16)&0xff)/255.0, float32((col>>8)&0xff)/255.0, float32(col&0xff)/255.0, 1.0)
			}
			if (flags & 2) != 0 { // D3DCLEAR_ZBUFFER
				r.dxClearDepth(1.0)
			}
			r.winRet(c, tr, 0)
			return nil
		case 44: // SetTransform(this, State, pMatrix)
			state := uint32(r.winArg(c, 1))
			pMat := r.winArg(c, 2)
			if pMat != 0 {
				var m [16]float32
				for i := 0; i < 16; i++ {
					m[i] = r.Mem.ReadF32(pMat + uint64(i*4))
				}
				switch {
				case state == 2: // D3DTS_VIEW
					r.dx.d3d9View = m
					r.dx.d3d9HasMat = true
				case state == 3: // D3DTS_PROJECTION
					r.dx.d3d9Proj = m
					r.dx.d3d9HasMat = true
				case state == 256: // D3DTS_WORLD
					r.dx.d3d9World = m
					r.dx.d3d9HasMat = true
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 47: // SetViewport(this, pViewport)
			pVP := r.winArg(c, 1)
			if pVP != 0 {
				r.dx.vpX = float32(r.Mem.Read32(pVP + 0))
				r.dx.vpY = float32(r.Mem.Read32(pVP + 4))
				r.dx.vpW = float32(r.Mem.Read32(pVP + 8))
				r.dx.vpH = float32(r.Mem.Read32(pVP + 12))
			}
			r.winRet(c, tr, 0)
			return nil
		case 65: // SetTexture(this, Stage, pTexture)
			texObj := r.winArg(c, 2)
			r.dx.activeTex = r.dx.buffers[texObj]
			r.winRet(c, tr, 0)
			return nil
		case 81: // DrawPrimitive(this, PrimitiveType, StartVertex, PrimitiveCount)
			primType := uint32(r.winArg(c, 1))
			startV := uint32(r.winArg(c, 2))
			primCnt := uint32(r.winArg(c, 3))
			if b := r.dx.buffers[r.dx.d3d9StreamBuf]; b != nil {
				r.dxDrawD3D9(b.guestPtr+uint64(r.dx.d3d9StreamOff), r.dx.d3d9StreamStr, primType, startV, primCnt, 0, false)
			}
			r.winRet(c, tr, 0)
			return nil
		case 82: // DrawIndexedPrimitive(this, Type, BaseVertexIndex, MinVertexIndex, NumVertices, startIndex, primCount)
			primType := uint32(r.winArg(c, 1))
			baseV := int32(r.winArg(c, 2))
			startIdx := uint32(r.winArg(c, 5))
			primCnt := uint32(r.winArg(c, 6))
			vb := r.dx.buffers[r.dx.d3d9StreamBuf]
			ib := r.dx.buffers[r.dx.d3d9IndexBuf]
			if vb != nil && ib != nil {
				idxStride := uint32(2)
				if r.dx.d3d9Index32 {
					idxStride = 4
				}
				vBase := uint64(int64(vb.guestPtr) + int64(r.dx.d3d9StreamOff) + int64(baseV)*int64(r.dx.d3d9StreamStr))
				r.dxDrawD3D9(vBase, r.dx.d3d9StreamStr, primType, 0, primCnt, ib.guestPtr+uint64(startIdx*idxStride), r.dx.d3d9Index32)
			}
			r.winRet(c, tr, 0)
			return nil
		case 83: // DrawPrimitiveUP(this, PrimitiveType, PrimitiveCount, pVertexStreamZeroData, VertexStreamZeroStride)
			primType := uint32(r.winArg(c, 1))
			primCnt := uint32(r.winArg(c, 2))
			vPtr := r.winArg(c, 3)
			vStride := uint32(r.winArg(c, 4))
			r.dxDrawD3D9(vPtr, vStride, primType, 0, primCnt, 0, false)
			r.winRet(c, tr, 0)
			return nil
		case 89: // SetFVF(this, FVF)
			r.dx.d3d9FVF = uint32(r.winArg(c, 1))
			r.winRet(c, tr, 0)
			return nil
		case 94: // SetVertexShaderConstantF(this, StartRegister, pConstantData, Vector4fCount)
			startReg := uint32(r.winArg(c, 1))
			pData := r.winArg(c, 2)
			vecCnt := uint32(r.winArg(c, 3))
			if startReg == 0 && vecCnt >= 4 && pData != 0 {
				for i := 0; i < 16; i++ {
					r.dx.cbMatrix[i] = r.Mem.ReadF32(pData + uint64(i*4))
				}
				r.dx.hasCBMatrix = true
			}
			r.winRet(c, tr, 0)
			return nil
		case 100: // SetStreamSource(this, StreamNumber, pStreamData, OffsetInBytes, Stride)
			r.dx.d3d9StreamBuf = r.winArg(c, 2)
			r.dx.d3d9StreamOff = uint32(r.winArg(c, 3))
			r.dx.d3d9StreamStr = uint32(r.winArg(c, 4))
			r.winRet(c, tr, 0)
			return nil
		case 104: // SetIndices(this, pIndexData)
			r.dx.d3d9IndexBuf = r.winArg(c, 1)
			if b := r.dx.buffers[r.dx.d3d9IndexBuf]; b != nil {
				r.dx.d3d9Index32 = b.stride == 102
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "IDirect3DVertexBuffer9", "IDirect3DIndexBuffer9":
		if slot == 11 { // Lock(this, OffsetToLock, SizeToLock, ppbData, Flags)
			off := uint64(r.winArg(c, 1))
			ppb := r.winArg(c, 3)
			if b := r.dx.buffers[thisPtr]; b != nil && ppb != 0 {
				r.writePtr(ppb, b.guestPtr+off)
			}
		}
		r.winRet(c, tr, 0)
		return nil

	case "IDirect3DTexture9":
		switch slot {
		case 18: // GetSurfaceLevel
			ppSurf := r.winArg(c, 2)
			if ppSurf != 0 {
				r.writePtr(ppSurf, r.allocCOMObject("IDirect3DSurface9", 18))
			}
		case 19: // LockRect(this, Level, pLockedRect, pRect, Flags)
			pLR := r.winArg(c, 2)
			if b := r.dx.buffers[thisPtr]; b != nil && pLR != 0 {
				r.Mem.Write32(pLR, b.stride)
				off := uint64(4)
				if r.Mode64 {
					off = 8
				}
				r.writePtr(pLR+off, b.guestPtr)
			}
		}
		r.winRet(c, tr, 0)
		return nil

	// ==================== DXGI ====================
	case "IDXGIFactory":
		switch slot {
		case 7, 12, 27: // EnumAdapters, EnumAdapters1, EnumWarpAdapter
			idx := uint32(r.winArg(c, 1))
			ppAdapter := r.winArg(c, 2)
			if slot == 27 { // EnumWarpAdapter(this, riid, ppvAdapter)
				idx = 0
				ppAdapter = r.winArg(c, 2)
			}
			if idx > 0 {
				r.winRet(c, tr, 0x887A0002) // DXGI_ERROR_NOT_FOUND
				return nil
			}
			if ppAdapter != 0 {
				r.writePtr(ppAdapter, r.allocCOMObject("IDXGIAdapter", 16))
			}
			r.winRet(c, tr, 0)
			return nil
		case 10: // CreateSwapChain(this, pDevice, pDesc, ppSwapChain)
			pDesc := r.winArg(c, 2)
			ppSwap := r.winArg(c, 3)
			if pDesc != 0 {
				w, h := int32(r.Mem.Read32(pDesc+0)), int32(r.Mem.Read32(pDesc+4))
				if w > 0 && h > 0 {
					r.resizeBuffers(w, h)
					r.dx.vpW, r.dx.vpH = float32(w), float32(h)
				}
			}
			if ppSwap != 0 {
				r.writePtr(ppSwap, r.allocCOMObject("IDXGISwapChain", 48))
			}
			r.winRet(c, tr, 0)
			return nil
		case 15: // CreateSwapChainForHwnd(this, pDevice, hWnd, pDesc, pFullscreenDesc, pRestrictToOutput, ppSwapChain)
			pDesc := r.winArg(c, 3)
			ppSwap := r.winArg(c, 6)
			if pDesc != 0 {
				w, h := int32(r.Mem.Read32(pDesc+0)), int32(r.Mem.Read32(pDesc+4))
				if w > 0 && h > 0 {
					r.resizeBuffers(w, h)
					r.dx.vpW, r.dx.vpH = float32(w), float32(h)
				}
			}
			if ppSwap != 0 {
				r.writePtr(ppSwap, r.allocCOMObject("IDXGISwapChain", 48))
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "IDXGIDevice":
		switch slot {
		case 6: // GetParent(this, riid, ppParent) -> IDXGIAdapter
			pp := r.winArg(c, 2)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("IDXGIAdapter", 24))
			}
			r.winRet(c, tr, 0)
			return nil
		case 7: // GetAdapter(this, pAdapter) -> IDXGIAdapter
			pp := r.winArg(c, 1)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("IDXGIAdapter", 24))
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "IDXGIAdapter":
		switch slot {
		case 6: // GetParent(this, riid, ppParent) -> IDXGIFactory
			pp := r.winArg(c, 2)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("IDXGIFactory", 36))
			}
			r.winRet(c, tr, 0)
			return nil
		case 7: // EnumOutputs
			r.winRet(c, tr, 0x887A0002) // DXGI_ERROR_NOT_FOUND
			return nil
		case 8, 10: // GetDesc, GetDesc1
			pDesc := r.winArg(c, 1)
			if pDesc != 0 {
				r.Mem.WriteBytes(pDesc, encodeUTF16Z("WasmAny Virtual DirectX Adapter"))
				r.Mem.Write32(pDesc+256, 0x8086) // VendorId
				if r.Mode64 {
					r.Mem.Write64(pDesc+272, 1024*1024*1024) // DedicatedVideoMemory
				} else {
					r.Mem.Write32(pDesc+272, 1024*1024*1024)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "IDXGISwapChain":
		switch slot {
		case 8, 22: // Present, Present1
			r.dx.backBufIdx = (r.dx.backBufIdx + 1) & 1
			r.dxPresentFrame(c)
			r.winRet(c, tr, 0)
			return nil
		case 9: // GetBuffer(this, Buffer, riid, ppSurface)
			ppSurf := r.winArg(c, 3)
			if ppSurf != 0 {
				if r.GraphicsAPI == "d3d12" {
					res := r.allocCOMObject("ID3D12Resource", 16)
					r.dx.buffers[res] = &dxBuffer{guestPtr: r.Mem.Calloc(1, 64), size: uint32(r.SurfaceW * r.SurfaceH * 4)}
					r.writePtr(ppSurf, res)
				} else {
					tex := r.allocCOMObject("ID3D11Resource", 16)
					r.writePtr(ppSurf, tex)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 12, 18: // GetDesc, GetDesc1
			pDesc := r.winArg(c, 1)
			if pDesc != 0 {
				r.Mem.Write32(pDesc+0, uint32(r.SurfaceW))
				r.Mem.Write32(pDesc+4, uint32(r.SurfaceH))
			}
			r.winRet(c, tr, 0)
			return nil
		case 36: // GetCurrentBackBufferIndex
			r.winRet(c, tr, uint64(r.dx.backBufIdx))
			return nil
		}

	// ==================== ID3D10Blob ====================
	case "ID3D10Blob":
		b := r.dx.buffers[thisPtr]
		if slot == 3 { // GetBufferPointer
			if b != nil {
				r.winRet(c, tr, b.guestPtr)
			} else {
				r.winRet(c, tr, 0)
			}
			return nil
		}
		if slot == 4 { // GetBufferSize
			if b != nil {
				r.winRet(c, tr, uint64(b.size))
			} else {
				r.winRet(c, tr, 0)
			}
			return nil
		}

	// ==================== DirectX 11 ====================
	case "ID3D11Device":
		switch slot {
		case 3: // CreateBuffer(this, pDesc, pInitialData, ppBuffer)
			pDesc := r.winArg(c, 1)
			pInit := r.winArg(c, 2)
			ppBuf := r.winArg(c, 3)
			byteW := uint32(64)
			if pDesc != 0 {
				byteW = r.Mem.Read32(pDesc + 0)
				if byteW == 0 {
					byteW = 64
				}
			}
			bufObj := r.allocCOMObject("ID3D11Resource", 16)
			gptr := r.Mem.Calloc(1, uint64(byteW))
			if pInit != 0 {
				sysMem := r.readPtr(pInit)
				if sysMem != 0 {
					if initBytes := r.Mem.ReadBytes(sysMem, uint64(byteW)); len(initBytes) > 0 {
						r.Mem.WriteBytes(gptr, initBytes)
					}
				}
			}
			r.dx.buffers[bufObj] = &dxBuffer{guestPtr: gptr, size: byteW}
			if ppBuf != 0 {
				r.writePtr(ppBuf, bufObj)
			}
			r.winRet(c, tr, 0)
			return nil
		case 5: // CreateTexture2D(this, pDesc, pInitialData, ppTexture2D)
			pDesc := r.winArg(c, 1)
			pInit := r.winArg(c, 2)
			ppTex := r.winArg(c, 3)
			tw, th := int32(64), int32(64)
			if pDesc != 0 {
				tw = int32(r.Mem.Read32(pDesc + 0))
				th = int32(r.Mem.Read32(pDesc + 4))
			}
			sz := uint32(max(1, int(tw))*max(1, int(th))) * 4
			texObj := r.allocCOMObject("ID3D11Resource", 16)
			gptr := r.Mem.Calloc(1, uint64(sz))
			if pInit != 0 {
				sysMem := r.readPtr(pInit)
				if sysMem != 0 {
					if initBytes := r.Mem.ReadBytes(sysMem, uint64(sz)); len(initBytes) > 0 {
						r.Mem.WriteBytes(gptr, initBytes)
					}
				}
			}
			r.dx.buffers[texObj] = &dxBuffer{guestPtr: gptr, size: sz, stride: uint32(max(1, int(tw)) * 4), isTex: true, texW: tw, texH: th}
			if ppTex != 0 {
				r.writePtr(ppTex, texObj)
			}
			r.winRet(c, tr, 0)
			return nil
		case 7, 8, 9, 10: // CreateShaderResourceView, CreateUAV, CreateRTV, CreateDSV (this, pResource, pDesc, ppView)
			pRes := r.winArg(c, 1)
			ppView := r.winArg(c, 3)
			viewObj := r.allocCOMObject("ID3D11View", 10)
			if b := r.dx.buffers[pRes]; b != nil {
				r.dx.buffers[viewObj] = b
			}
			if ppView != 0 {
				r.writePtr(ppView, viewObj)
			}
			r.winRet(c, tr, 0)
			return nil
		case 11: // CreateInputLayout(this, pInputElementDescs, NumElements, pShaderBytecodeWithInputSignature, BytecodeLength, ppInputLayout)
			pDescs := r.winArg(c, 1)
			numElem := int(r.winArg(c, 2))
			ppLayout := r.winArg(c, 5)
			layoutObj := r.allocCOMObject("ID3D11InputLayout", 8)
			var elems []dxInputElem
			curOff := uint32(0)
			descSz := uint64(28)
			if r.Mode64 {
				descSz = 32
			}
			for i := 0; i < numElem && i < 16 && pDescs != 0; i++ {
				ep := pDescs + uint64(i)*descSz
				semName := strings.ToUpper(r.Mem.ReadCString(r.readPtr(ep)))
				var fmtVal, alignedOff uint32
				if r.Mode64 {
					fmtVal = r.Mem.Read32(ep + 12)
					alignedOff = r.Mem.Read32(ep + 20)
				} else {
					fmtVal = r.Mem.Read32(ep + 8)
					alignedOff = r.Mem.Read32(ep + 16)
				}
				if alignedOff == 0xffffffff { // D3D11_APPEND_ALIGNED_ELEMENT
					alignedOff = curOff
				}
				elems = append(elems, dxInputElem{semantic: semName, offset: alignedOff, format: fmtVal})
				curOff = alignedOff + dxFormatByteSize(fmtVal)
			}
			r.dx.layouts[layoutObj] = elems
			r.dx.activeLayout = layoutObj
			if ppLayout != 0 {
				r.writePtr(ppLayout, layoutObj)
			}
			r.winRet(c, tr, 0)
			return nil
		case 12, 15, 18: // CreateVertexShader, CreatePixelShader, CreateComputeShader (this, pBytecode, Len, pClassLinkage, ppShader)
			ppShader := r.winArg(c, 4)
			if ppShader != 0 {
				r.writePtr(ppShader, r.allocCOMObject("ID3D11Shader", 8))
			}
			r.winRet(c, tr, 0)
			return nil
		case 20, 21, 22, 23: // CreateBlendState, CreateDepthStencilState, CreateRasterizerState, CreateSamplerState
			ppState := r.winArg(c, 2)
			if ppState != 0 {
				r.writePtr(ppState, r.allocCOMObject("ID3D11State", 8))
			}
			r.winRet(c, tr, 0)
			return nil
		case 37: // GetFeatureLevel
			r.winRet(c, tr, 0xb000)
			return nil
		case 40: // GetImmediateContext(this, ppImmediateContext)
			ppCtx := r.winArg(c, 1)
			if ppCtx != 0 {
				r.writePtr(ppCtx, r.allocCOMObject("ID3D11DeviceContext", 148))
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "ID3D11DeviceContext":
		switch slot {
		case 7, 16: // VSSetConstantBuffers, PSSetConstantBuffers(this, StartSlot, NumBuffers, ppConstantBuffers)
			num := r.winArg(c, 2)
			ppCB := r.winArg(c, 3)
			if num > 0 && ppCB != 0 {
				cbObj := r.readPtr(ppCB)
				if b := r.dx.buffers[cbObj]; b != nil {
					r.dx.cbAddr = b.guestPtr
					r.dx.cbSize = b.size
					r.dxSyncConstantBuffer(b.guestPtr, b.size)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 8: // PSSetShaderResources(this, StartSlot, NumViews, ppShaderResourceViews)
			num := r.winArg(c, 2)
			ppSRV := r.winArg(c, 3)
			if num > 0 && ppSRV != 0 {
				srvObj := r.readPtr(ppSRV)
				if b := r.dx.buffers[srvObj]; b != nil && b.isTex {
					r.dx.activeTex = b
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 12: // DrawIndexed(this, IndexCount, StartIndexLocation, BaseVertexLocation)
			idxCnt := uint32(r.winArg(c, 1))
			startIdx := uint32(r.winArg(c, 2))
			baseV := int32(r.winArg(c, 3))
			r.dxDrawD3D11Or12(idxCnt, startIdx, baseV, true)
			r.winRet(c, tr, 0)
			return nil
		case 13: // Draw(this, VertexCount, StartVertexLocation)
			vCnt := uint32(r.winArg(c, 1))
			startV := uint32(r.winArg(c, 2))
			r.dxDrawD3D11Or12(vCnt, startV, 0, false)
			r.winRet(c, tr, 0)
			return nil
		case 20: // DrawIndexedInstanced(this, IndexCountPerInstance, InstanceCount, StartIndexLocation, BaseVertexLocation, StartInstanceLocation)
			idxCnt := uint32(r.winArg(c, 1))
			instCnt := uint32(r.winArg(c, 2))
			startIdx := uint32(r.winArg(c, 3))
			baseV := int32(r.winArg(c, 4))
			for i := uint32(0); i < max(1, instCnt); i++ {
				r.dxDrawD3D11Or12(idxCnt, startIdx, baseV, true)
			}
			r.winRet(c, tr, 0)
			return nil
		case 21: // DrawInstanced(this, VertexCountPerInstance, InstanceCount, StartVertexLocation, StartInstanceLocation)
			vCnt := uint32(r.winArg(c, 1))
			instCnt := uint32(r.winArg(c, 2))
			startV := uint32(r.winArg(c, 3))
			for i := uint32(0); i < max(1, instCnt); i++ {
				r.dxDrawD3D11Or12(vCnt, startV, 0, false)
			}
			r.winRet(c, tr, 0)
			return nil
		case 14: // Map(this, pResource, Subresource, MapType, MapFlags, pMappedResource)
			pRes := r.winArg(c, 1)
			pMap := r.winArg(c, 5)
			if b := r.dx.buffers[pRes]; b != nil && pMap != 0 {
				r.writePtr(pMap, b.guestPtr)
				off := uint64(4)
				if r.Mode64 {
					off = 8
				}
				pitch := b.stride
				if pitch == 0 {
					pitch = b.size
				}
				r.Mem.Write32(pMap+off, pitch)
				r.Mem.Write32(pMap+off+4, b.size)
			}
			r.winRet(c, tr, 0)
			return nil
		case 15: // Unmap(this, pResource, Subresource)
			pRes := r.winArg(c, 1)
			if b := r.dx.buffers[pRes]; b != nil && b.guestPtr == r.dx.cbAddr {
				r.dxSyncConstantBuffer(b.guestPtr, b.size)
			}
			r.winRet(c, tr, 0)
			return nil
		case 17: // IASetInputLayout(this, pInputLayout)
			r.dx.activeLayout = r.winArg(c, 1)
			r.winRet(c, tr, 0)
			return nil
		case 18: // IASetVertexBuffers(this, StartSlot, NumBuffers, ppVertexBuffers, pStrides, pOffsets)
			num := r.winArg(c, 2)
			ppVB := r.winArg(c, 3)
			pStr := r.winArg(c, 4)
			pOff := r.winArg(c, 5)
			if num > 0 && ppVB != 0 {
				vbObj := r.readPtr(ppVB)
				if b := r.dx.buffers[vbObj]; b != nil {
					r.dx.vbAddr = b.guestPtr
					r.dx.vbSize = b.size
				}
				if pStr != 0 {
					r.dx.vbStride = r.Mem.Read32(pStr)
				}
				if pOff != 0 {
					r.dx.vbOffset = r.Mem.Read32(pOff)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 19: // IASetIndexBuffer(this, pIndexBuffer, Format, Offset)
			ibObj := r.winArg(c, 1)
			fmtVal := uint32(r.winArg(c, 2)) // DXGI_FORMAT_R32_UINT=42, R16_UINT=57
			off := uint32(r.winArg(c, 3))
			if b := r.dx.buffers[ibObj]; b != nil {
				r.dx.ibAddr = b.guestPtr
			}
			r.dx.ibIs32 = fmtVal == 42
			r.dx.ibOffset = off
			r.winRet(c, tr, 0)
			return nil
		case 24: // IASetPrimitiveTopology(this, Topology)
			r.dx.topology = uint32(r.winArg(c, 1))
			r.winRet(c, tr, 0)
			return nil
		case 44: // RSSetViewports(this, NumViewports, pViewports)
			num := r.winArg(c, 1)
			pVP := r.winArg(c, 2)
			if num > 0 && pVP != 0 {
				r.dx.vpX = r.Mem.ReadF32(pVP + 0)
				r.dx.vpY = r.Mem.ReadF32(pVP + 4)
				r.dx.vpW = r.Mem.ReadF32(pVP + 8)
				r.dx.vpH = r.Mem.ReadF32(pVP + 12)
			}
			r.winRet(c, tr, 0)
			return nil
		case 48: // UpdateSubresource(this, pDstResource, DstSubresource, pDstBox, pSrcData, SrcRowPitch, SrcDepthPitch)
			pDst := r.winArg(c, 1)
			pSrc := r.winArg(c, 4)
			if b := r.dx.buffers[pDst]; b != nil && pSrc != 0 {
				if data := r.Mem.ReadBytes(pSrc, uint64(b.size)); len(data) > 0 {
					r.Mem.WriteBytes(b.guestPtr, data)
				}
				if b.guestPtr == r.dx.cbAddr {
					r.dxSyncConstantBuffer(b.guestPtr, b.size)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 50: // ClearRenderTargetView(this, pRenderTargetView, ColorRGBA)
			colPtr := r.winArg(c, 2)
			if colPtr != 0 {
				cr := r.Mem.ReadF32(colPtr + 0)
				cg := r.Mem.ReadF32(colPtr + 4)
				cb := r.Mem.ReadF32(colPtr + 8)
				ca := r.Mem.ReadF32(colPtr + 12)
				r.dxClearColor(cr, cg, cb, ca)
			}
			r.winRet(c, tr, 0)
			return nil
		case 53: // ClearDepthStencilView
			r.dxClearDepth(1.0)
			r.winRet(c, tr, 0)
			return nil
		}

	// ==================== DirectX 12 ====================
	case "ID3D12Device":
		switch slot {
		case 7: // GetNodeCount
			r.winRet(c, tr, 1)
			return nil
		case 8: // CreateCommandQueue(this, pDesc, riid, ppCommandQueue)
			pp := r.winArg(c, 3)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("ID3D12CommandQueue", 20))
			}
			r.winRet(c, tr, 0)
			return nil
		case 9: // CreateCommandAllocator(this, type, riid, ppCommandAllocator)
			pp := r.winArg(c, 3)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("ID3D12CommandAllocator", 10))
			}
			r.winRet(c, tr, 0)
			return nil
		case 10, 11: // CreateGraphicsPipelineState, CreateComputePipelineState(this, pDesc, riid, ppPipelineState)
			pDesc := r.winArg(c, 1)
			pp := r.winArg(c, 3)
			if slot == 10 && pDesc != 0 && r.Mode64 {
				// D3D12_GRAPHICS_PIPELINE_STATE_DESC InputLayout is at offset 160 (pInputElementDescs, NumElements) on Win64
				pElems := r.Mem.Read64(pDesc + 160)
				nElems := int(r.Mem.Read32(pDesc + 168))
				if pElems != 0 && nElems > 0 && nElems <= 16 {
					var elems []dxInputElem
					curOff := uint32(0)
					for i := 0; i < nElems; i++ {
						ep := pElems + uint64(i)*32
						sem := strings.ToUpper(r.Mem.ReadCString(r.Mem.Read64(ep)))
						fv := r.Mem.Read32(ep + 12)
						ao := r.Mem.Read32(ep + 20)
						if ao == 0xffffffff {
							ao = curOff
						}
						elems = append(elems, dxInputElem{semantic: sem, offset: ao, format: fv})
						curOff = ao + dxFormatByteSize(fv)
					}
					r.dx.layouts[1] = elems
					r.dx.activeLayout = 1
				}
			}
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("ID3D12PipelineState", 10))
			}
			r.winRet(c, tr, 0)
			return nil
		case 12: // CreateCommandList(this, nodeMask, type, pAllocator, pInitialState, riid, ppCommandList)
			pp := r.winArg(c, 6)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("ID3D12GraphicsCommandList", 80))
			}
			r.winRet(c, tr, 0)
			return nil
		case 14: // CreateDescriptorHeap(this, pDescriptorHeapDesc, riid, ppvHeap)
			pp := r.winArg(c, 3)
			heap := r.allocCOMObject("ID3D12DescriptorHeap", 12)
			r.dx.buffers[heap] = &dxBuffer{guestPtr: r.Mem.Calloc(1, 4096), size: 4096}
			if pp != 0 {
				r.writePtr(pp, heap)
			}
			r.winRet(c, tr, 0)
			return nil
		case 15: // GetDescriptorHandleIncrementSize
			r.winRet(c, tr, 32)
			return nil
		case 16: // CreateRootSignature(this, nodeMask, pBlobWithRootSignature, blobLengthInBytes, riid, ppvRootSignature)
			pp := r.winArg(c, 5)
			if pp != 0 {
				r.writePtr(pp, r.allocCOMObject("ID3D12RootSignature", 8))
			}
			r.winRet(c, tr, 0)
			return nil
		case 27: // CreateCommittedResource(this, pHeapProps, HeapFlags, pDesc, InitialState, pClearVal, riid, ppvResource)
			pDesc := r.winArg(c, 3)
			ppRes := r.winArg(c, 7)
			sz := uint64(65536)
			if pDesc != 0 {
				// D3D12_RESOURCE_DESC: Dimension (u32 @0), Alignment (u64 @8), Width (u64 @16), Height (u32 @24)
				w := r.Mem.Read64(pDesc + 16)
				h := uint64(r.Mem.Read32(pDesc + 24))
				if w > 0 && w <= 64<<20 {
					if h <= 1 {
						sz = w
					} else {
						sz = w * h * 4
					}
				}
			}
			resObj := r.allocCOMObject("ID3D12Resource", 16)
			gptr := r.Mem.Calloc(1, max(64, sz))
			r.dx.buffers[resObj] = &dxBuffer{guestPtr: gptr, size: uint32(sz)}
			if ppRes != 0 {
				r.writePtr(ppRes, resObj)
			}
			r.winRet(c, tr, 0)
			return nil
		case 36: // CreateFence(this, InitialValue, Flags, riid, ppFence)
			var initVal, ppFence uint64
			if r.Mode64 {
				initVal = r.winArg(c, 1)
				ppFence = r.winArg(c, 4)
			} else {
				initVal = r.winArg(c, 1) | (r.winArg(c, 2) << 32)
				ppFence = r.winArg(c, 5)
			}
			fObj := r.allocCOMObject("ID3D12Fence", 12)
			r.dx.fenceValues[fObj] = initVal
			if ppFence != 0 {
				r.writePtr(ppFence, fObj)
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "ID3D12DescriptorHeap":
		if slot == 9 || slot == 10 { // GetCPUDescriptorHandleForHeapStart / GetGPUDescriptorHandleForHeapStart
			// Note: In MSVC/MinGW C++ COM ABI, returning a struct (even 8 bytes!) passes hidden return buffer pointer as Arg 1!
			// Whereas pure C bindings sometimes declare it returning UINT64 or taking out-ptr!
			// Let's handle BOTH safely: if Arg 1 looks like a valid stack/heap writable pointer, write handle there AND return it in RAX!
			hVal := uint64(0x50000000)
			if b := r.dx.buffers[thisPtr]; b != nil {
				hVal = b.guestPtr
			}
			maybeRetPtr := r.winArg(c, 1)
			if sl, ok := r.Mem.Slice(maybeRetPtr, 8); ok && len(sl) == 8 {
				binary.LittleEndian.PutUint64(sl, hVal)
				r.winRet(c, tr, maybeRetPtr)
				return nil
			}
			r.winRet(c, tr, hVal)
			return nil
		}

	case "ID3D12Resource":
		b := r.dx.buffers[thisPtr]
		switch slot {
		case 8: // Map(this, Subresource, pRange, ppData)
			ppData := r.winArg(c, 3)
			if b != nil && ppData != 0 {
				r.writePtr(ppData, b.guestPtr)
			}
			r.winRet(c, tr, 0)
			return nil
		case 9: // Unmap
			r.winRet(c, tr, 0)
			return nil
		case 11: // GetGPUVirtualAddress
			if b != nil {
				r.winRet(c, tr, b.guestPtr)
			} else {
				r.winRet(c, tr, thisPtr)
			}
			return nil
		}

	case "ID3D12CommandQueue":
		switch slot {
		case 14: // Signal(this, pFence, Value)
			fObj := r.winArg(c, 1)
			val := r.winArg(c, 2)
			r.dx.fenceValues[fObj] = val
			r.winRet(c, tr, 0)
			return nil
		case 16: // GetTimestampFrequency
			if p := r.winArg(c, 1); p != 0 {
				r.Mem.Write64(p, 10_000_000)
			}
			r.winRet(c, tr, 0)
			return nil
		}

	case "ID3D12Fence":
		switch slot {
		case 8: // GetCompletedValue
			r.winRet(c, tr, r.dx.fenceValues[thisPtr])
			return nil
		case 10: // Signal(this, Value)
			r.dx.fenceValues[thisPtr] = r.winArg(c, 1)
			r.winRet(c, tr, 0)
			return nil
		}

	case "ID3D12GraphicsCommandList":
		switch slot {
		case 12: // DrawInstanced(this, VertexCountPerInstance, InstanceCount, StartVertexLocation, StartInstanceLocation)
			vCnt := uint32(r.winArg(c, 1))
			instCnt := uint32(r.winArg(c, 2))
			startV := uint32(r.winArg(c, 3))
			for i := uint32(0); i < max(1, instCnt); i++ {
				r.dxDrawD3D11Or12(vCnt, startV, 0, false)
			}
			r.winRet(c, tr, 0)
			return nil
		case 13: // DrawIndexedInstanced(this, IndexCountPerInstance, InstanceCount, StartIndexLocation, BaseVertexLocation, StartInstanceLocation)
			idxCnt := uint32(r.winArg(c, 1))
			instCnt := uint32(r.winArg(c, 2))
			startIdx := uint32(r.winArg(c, 3))
			baseV := int32(r.winArg(c, 4))
			for i := uint32(0); i < max(1, instCnt); i++ {
				r.dxDrawD3D11Or12(idxCnt, startIdx, baseV, true)
			}
			r.winRet(c, tr, 0)
			return nil
		case 15: // CopyBufferRegion(this, pDstBuffer, DstOffset, pSrcBuffer, SrcOffset, NumBytes)
			pDst, dstOff := r.winArg(c, 1), r.winArg(c, 2)
			pSrc, srcOff := r.winArg(c, 3), r.winArg(c, 4)
			nBytes := r.winArg(c, 5)
			bd, bs := r.dx.buffers[pDst], r.dx.buffers[pSrc]
			if bd != nil && bs != nil && nBytes > 0 {
				if data := r.Mem.ReadBytes(bs.guestPtr+srcOff, nBytes); len(data) > 0 {
					r.Mem.WriteBytes(bd.guestPtr+dstOff, data)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 17: // CopyResource(this, pDstResource, pSrcResource)
			bd, bs := r.dx.buffers[r.winArg(c, 1)], r.dx.buffers[r.winArg(c, 2)]
			if bd != nil && bs != nil {
				n := uint64(min(bd.size, bs.size))
				if data := r.Mem.ReadBytes(bs.guestPtr, n); len(data) > 0 {
					r.Mem.WriteBytes(bd.guestPtr, data)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		case 20: // IASetPrimitiveTopology
			r.dx.topology = uint32(r.winArg(c, 1))
			r.winRet(c, tr, 0)
			return nil
		case 21: // RSSetViewports(this, NumViewports, pViewports)
			num, pVP := r.winArg(c, 1), r.winArg(c, 2)
			if num > 0 && pVP != 0 {
				r.dx.vpX = r.Mem.ReadF32(pVP + 0)
				r.dx.vpY = r.Mem.ReadF32(pVP + 4)
				r.dx.vpW = r.Mem.ReadF32(pVP + 8)
				r.dx.vpH = r.Mem.ReadF32(pVP + 12)
			}
			r.winRet(c, tr, 0)
			return nil
		case 36: // SetGraphicsRoot32BitConstants(this, RootParameterIndex, Num32BitValuesToSet, pSrcData, DestOffsetIn32BitValues)
			num := r.winArg(c, 2)
			pSrc := r.winArg(c, 3)
			if num >= 16 && pSrc != 0 {
				r.dxSyncConstantBuffer(pSrc, uint32(num*4))
			}
			r.winRet(c, tr, 0)
			return nil
		case 38: // SetGraphicsRootConstantBufferView(this, RootParameterIndex, BufferLocation)
			gpuVA := r.winArg(c, 2)
			if gpuVA != 0 {
				r.dx.cbAddr = gpuVA
				r.dxSyncConstantBuffer(gpuVA, 64)
			}
			r.winRet(c, tr, 0)
			return nil
		case 43: // IASetIndexBuffer(this, pView) — D3D12_INDEX_BUFFER_VIEW: BufferLocation(u64), SizeInBytes(u32), Format(u32)
			pView := r.winArg(c, 1)
			if pView != 0 {
				r.dx.ibAddr = r.Mem.Read64(pView + 0)
				r.dx.ibOffset = 0
				r.dx.ibIs32 = r.Mem.Read32(pView+12) == 42 // DXGI_FORMAT_R32_UINT
			}
			r.winRet(c, tr, 0)
			return nil
		case 44: // IASetVertexBuffers(this, StartSlot, NumViews, pViews) — D3D12_VERTEX_BUFFER_VIEW: BufferLocation(u64), SizeInBytes(u32), StrideInBytes(u32)
			num, pViews := r.winArg(c, 2), r.winArg(c, 3)
			if num > 0 && pViews != 0 {
				r.dx.vbAddr = r.Mem.Read64(pViews + 0)
				r.dx.vbSize = r.Mem.Read32(pViews + 8)
				r.dx.vbStride = r.Mem.Read32(pViews + 12)
				r.dx.vbOffset = 0
			}
			r.winRet(c, tr, 0)
			return nil
		case 48: // ClearRenderTargetView(this, RenderTargetView, ColorRGBA, NumRects, pRects)
			// Note: RenderTargetView is D3D12_CPU_DESCRIPTOR_HANDLE (8-byte struct passed by value in RDX on Win64!)
			colPtr := r.winArg(c, 2)
			if !r.Mode64 {
				colPtr = r.winArg(c, 3)
			}
			if colPtr != 0 {
				r.dxClearColor(
					r.Mem.ReadF32(colPtr+0),
					r.Mem.ReadF32(colPtr+4),
					r.Mem.ReadF32(colPtr+8),
					r.Mem.ReadF32(colPtr+12),
				)
			}
			r.winRet(c, tr, 0)
			return nil
		case 47: // ClearDepthStencilView
			r.dxClearDepth(1.0)
			r.winRet(c, tr, 0)
			return nil
		}
	}

	r.winRet(c, tr, 0)
	return nil
}

// ==================== Software + Canvas2D 3D/2D Rasterizer Core ====================

