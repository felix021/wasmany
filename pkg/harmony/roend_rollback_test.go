package harmony

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestHarmonyNativeShimsRejectReadOnlyOutputs(t *testing.T) {
	rt := &Runtime{
		Files:          map[string][]byte{},
		nativeSurfaces: map[uint64]*arkNativeSurface{},
	}
	c := arm64.New(mem.NewModule(), nil)
	m := &nativeModule{
		name:  "libprobe.so",
		rt:    rt,
		cpu:   c,
		image: &nativeImage{},
	}

	const roAddr = 0x55000000
	roInit := bytes.Repeat([]byte{0xA5}, 256)
	roCopy := bytes.Clone(roInit)
	r := c.Mem.Map(roAddr, roCopy, "rodata-test")
	r.ROEnd = uint64(len(roCopy))

	rwAddr := c.Mem.Malloc(256)
	surface := &arkNativeSurface{
		id: 7,
		component: &nativeXComponent{
			name:         "xcomp",
			width: 64, height: 64,
			touch:        &xcomponentTouchEvent{tool: 1},
		},
	}
	rt.nativeSurfaces[surface.id] = surface

	// Create a valid NativeWindow using writable memory first.
	c.X[0], c.X[1] = surface.id, rwAddr
	m.windowCall("OH_NativeWindow_CreateNativeWindowFromSurfaceId", c)
	if c.X[0] != 0 {
		t.Fatalf("create window failed: %d", c.X[0])
	}
	winHandle := c.Mem.Read64(rwAddr)

	// 1. OH_NativeWindow_* output pointers inside ROEnd must fail without modifying rodata.
	c.X[0], c.X[1] = surface.id, roAddr
	m.windowCall("OH_NativeWindow_CreateNativeWindowFromSurfaceId", c)
	if c.X[0] == 0 {
		t.Fatal("CreateNativeWindowFromSurfaceId accepted read-only output pointer")
	}

	c.X[0], c.X[1] = winHandle, roAddr
	m.windowCall("OH_NativeWindow_GetSurfaceId", c)
	if c.X[0] == 0 {
		t.Fatal("GetSurfaceId accepted read-only output pointer")
	}

	c.X[0], c.X[1], c.X[2], c.X[3] = winHandle, 1, roAddr, roAddr+4 // GET_BUFFER_GEOMETRY
	m.windowCall("OH_NativeWindow_NativeWindowHandleOpt", c)
	if c.X[0] == 0 {
		t.Fatal("GET_BUFFER_GEOMETRY accepted read-only output pointers")
	}

	c.X[0], c.X[1], c.X[2] = winHandle, 4, roAddr // GET_USAGE
	m.windowCall("OH_NativeWindow_NativeWindowHandleOpt", c)
	if c.X[0] == 0 {
		t.Fatal("GET_USAGE accepted read-only output pointer")
	}

	c.X[0], c.X[1], c.X[2] = winHandle, roAddr, roAddr+16
	m.windowCall("OH_NativeWindow_NativeWindowRequestBuffer", c)
	if c.X[0] == 0 {
		t.Fatal("RequestBuffer accepted read-only output pointers")
	}

	// Request a valid window buffer into rwAddr to test NativeBuffer shims.
	c.X[0], c.X[1], c.X[2], c.X[3] = winHandle, 0, 16, 16 // SET_BUFFER_GEOMETRY
	m.windowCall("OH_NativeWindow_NativeWindowHandleOpt", c)
	c.X[0], c.X[1], c.X[2] = winHandle, 5, nativeBufferCPURead // SET_USAGE
	m.windowCall("OH_NativeWindow_NativeWindowHandleOpt", c)
	c.X[0], c.X[1], c.X[2] = winHandle, rwAddr+16, rwAddr+24
	m.windowCall("OH_NativeWindow_NativeWindowRequestBuffer", c)
	if c.X[0] != 0 {
		t.Fatalf("RequestBuffer writable failed: %d", c.X[0])
	}
	winBufHandle := c.Mem.Read64(rwAddr + 16)

	// 2. Negative Region::Rect width/height must be treated as empty rather than uint32 wraparound.
	rectAddr := rwAddr + 64
	_ = binary.LittleEndian
	c.Mem.Write32(rectAddr+0, 2)
	c.Mem.Write32(rectAddr+4, 2)
	c.Mem.Write32(rectAddr+8, ^uint32(3))  // -4 width
	c.Mem.Write32(rectAddr+12, ^uint32(3)) // -4 height
	surface.frame = image.NewNRGBA(image.Rect(0, 0, 16, 16))
	bufObj := m.window.buffers[winBufHandle]
	for i := range bufObj.pixels {
		bufObj.pixels[i] = 0xff
	}
	c.X[0], c.X[1], c.X[2], c.X[3], c.X[4] = winHandle, winBufHandle, uint64(^uint32(0)), rectAddr, 1
	m.windowCall("OH_NativeWindow_NativeWindowFlushBuffer", c)
	if c.X[0] != 0 {
		t.Fatalf("FlushBuffer with negative rect failed: %d", c.X[0])
	}
	if surface.frame.NRGBAAt(4, 4).A != 0 {
		t.Fatal("negative Region::Rect width/height wrapped around and painted pixels")
	}

	// Re-request buffer for NativeBuffer ROEnd tests.
	c.X[0], c.X[1], c.X[2] = winHandle, rwAddr+16, rwAddr+24
	m.windowCall("OH_NativeWindow_NativeWindowRequestBuffer", c)
	winBufHandle = c.Mem.Read64(rwAddr + 16)

	c.X[0], c.X[1] = winBufHandle, roAddr
	m.bufferCall("OH_NativeBuffer_FromNativeWindowBuffer", c)
	if c.X[0] == 0 {
		t.Fatal("FromNativeWindowBuffer accepted read-only output pointer")
	}

	c.X[0], c.X[1] = winBufHandle, rwAddr+32
	m.bufferCall("OH_NativeBuffer_FromNativeWindowBuffer", c)
	natBufHandle := c.Mem.Read64(rwAddr + 32)

	c.X[0], c.X[1] = natBufHandle, roAddr
	m.bufferCall("OH_NativeBuffer_GetConfig", c)
	if c.X[0] == 0 {
		t.Fatal("NativeBuffer_GetConfig accepted read-only output pointer")
	}

	c.X[0], c.X[1] = natBufHandle, roAddr
	m.bufferCall("OH_NativeBuffer_Map", c)
	if c.X[0] == 0 {
		t.Fatal("NativeBuffer_Map accepted read-only output pointer")
	}

	// 3. OH_NativeVSync_GetPeriod
	nameAddr := rwAddr + 128
	c.Mem.WriteBytes(nameAddr, []byte("vs\x00"))
	c.X[0], c.X[1] = nameAddr, 2
	m.vsyncCall("OH_NativeVSync_Create", c)
	vsyncHandle := c.X[0]
	if vsyncHandle == 0 {
		t.Fatal("NativeVSync_Create failed")
	}
	c.X[0], c.X[1] = vsyncHandle, roAddr
	m.vsyncCall("OH_NativeVSync_GetPeriod", c)
	if c.X[0] == 0 {
		t.Fatal("NativeVSync_GetPeriod accepted read-only output pointer")
	}

	// 4. OH_NativeXComponent_*
	m.xcomponents = map[uint64]*arkNativeSurface{77: surface}
	c.X[0], c.X[1], c.X[2] = 77, roAddr, roAddr+32
	m.xcomponentNativeCall("OH_NativeXComponent_GetXComponentId", c)
	if c.X[0] == 0 {
		t.Fatal("GetXComponentId accepted read-only output pointers")
	}

	c.X[0], c.X[1], c.X[2], c.X[3] = 77, surface.producer.handle, roAddr, roAddr+8
	m.xcomponentNativeCall("OH_NativeXComponent_GetXComponentSize", c)
	if c.X[0] == 0 {
		t.Fatal("GetXComponentSize accepted read-only output pointers")
	}

	c.X[0], c.X[1], c.X[2] = 77, surface.producer.handle, roAddr
	m.xcomponentNativeCall("OH_NativeXComponent_GetTouchEvent", c)
	if c.X[0] == 0 {
		t.Fatal("GetTouchEvent accepted read-only output pointer")
	}

	c.X[0], c.X[1], c.X[2] = 77, 0, roAddr
	m.xcomponentNativeCall("OH_NativeXComponent_GetTouchPointToolType", c)
	if c.X[0] == 0 {
		t.Fatal("GetTouchPointToolType accepted read-only output pointer")
	}

	if !bytes.Equal(roCopy, roInit) {
		t.Fatal("read-only memory bytes were modified by Harmony native shim")
	}
}

func TestHarmonyRawDirMappingUpperBoundAndXComponentRollback(t *testing.T) {
	rt := &Runtime{
		Files:          map[string][]byte{},
		nativeSurfaces: map[uint64]*arkNativeSurface{},
	}
	c := arm64.New(mem.NewModule(), nil)
	m := &nativeModule{
		name:  "libx.so",
		rt:    rt,
		cpu:   c,
		image: &nativeImage{},
	}
	// Position state.mapping right at the uvDefaultAddr boundary; openRawDir must fail cleanly without overlapping uvDefaultAddr.
	m.rawfile.mapping = uvDefaultAddr - rawDirMappingBase
	if h := m.openRawDir([]string{"hello.txt"}); h != 0 {
		t.Fatalf("expected openRawDir to reject mapping past uvDefaultAddr, got handle %d", h)
	}
	if _, ok := c.Mem.Slice(uvDefaultAddr, 16); ok {
		t.Fatal("rawfile directory mapping overflowed into uvDefaultAddr")
	}

	// Verify bindXComponent rolls back m.xcomponents and component.module when surface already has a foreign producer.
	rt.native = map[string]*nativeModule{"libx.so": m}
	otherMod := &nativeModule{name: "libother.so", rt: rt}
	surf := &arkNativeSurface{
		id:       99,
		producer: &nativeWindow{module: otherMod, handle: 1},
		component: &nativeXComponent{
			name:             "xc",
			library:          "x",
			width: 32, height: 32,
		},
	}
	rt.nativeSurfaces[surf.id] = surf
	ctx := &pandaExecCtx{rt: rt}
	// With m.init == 0, m.initialize succeeds as empty object, then foreign producer check triggers rollback.
	if ctx.bindXComponent(surf) {
		t.Fatal("expected bindXComponent to fail on foreign producer")
	}
	if len(m.xcomponents) != 0 || surf.component.module != nil || surf.component.handle != 0 {
		t.Fatalf("bindXComponent did not roll back state: xcomponents=%d module=%v handle=%d",
			len(m.xcomponents), surf.component.module, surf.component.handle)
	}

	// Verify releaseFailedStart detaches any residual xcomponents and records failure.
	m.xcomponents = map[uint64]*arkNativeSurface{1: surf}
	surf.component.module = m
	surf.component.handle = 1
	m.failure = errors.New("init boom")
	m.releaseFailedStart()
	if len(m.xcomponents) != 0 || surf.component.module != nil || surf.component.handle != 0 {
		t.Fatal("releaseFailedStart left dangling xcomponent module reference")
	}
}

func TestV063HarmonySharedModuleXComponentSurvivalAndInitFailureCleanup(t *testing.T) {
	// Case A: Shared .so already bound to a live XComponent; failing nativeExport MUST NOT tear down the live XComponent!
	rt := &Runtime{
		Files:          map[string][]byte{},
		nativeSurfaces: map[uint64]*arkNativeSurface{},
	}
	c := arm64.New(mem.NewModule(), nil)
	m := &nativeModule{
		name:  "libshared.so",
		rt:    rt,
		cpu:   c,
		image: &nativeImage{},
		init:  0xdeadbeef00, // unmapped PC -> initialize faults
	}
	liveSurf := &arkNativeSurface{
		id: 11,
		component: &nativeXComponent{
			name:    "live_xc",
			library: "shared",
			module:  m,
			handle:  1,
		},
	}
	m.xcomponents = map[uint64]*arkNativeSurface{1: liveSurf}
	rt.native = map[string]*nativeModule{"libshared.so": m}

	ctx := &pandaExecCtx{rt: rt}
	_ = ctx.nativeExport(&moduleExport{native: "shared", name: "default"})
	if ctx.unsupported == "" {
		t.Fatal("expected nativeExport fault on unmapped init PC")
	}
	if m.failure != nil || m.cpu == nil || m.image == nil || liveSurf.component.module != m {
		t.Fatalf("nativeExport tore down live XComponent module: failure=%v cpu=%v mem=%v compMod=%v",
			m.failure, m.cpu, m.image, liveSurf.component.module)
	}

	// Case B: Fresh uninitialized .so with NO live XComponents; bindXComponent failing initialize MUST clear callbacks and release 64 MiB module!
	c2 := arm64.New(mem.NewModule(), nil)
	// Assemble tiny ARM64 init that writes a fake callback via simulated pre-dirty state then faults at unmapped 0x0.
	m2 := &nativeModule{
		name:  "libbadxc.so",
		rt:    rt,
		cpu:   c2,
		image: &nativeImage{},
		init:  0xdeadbeef00,
	}
	rt.native["libbadxc.so"] = m2
	badSurf := &arkNativeSurface{
		id: 22,
		component: &nativeXComponent{
			name:      "bad_xc",
			library:   "badxc",
			callbacks: [4]uint64{0x1111, 0x2222, 0, 0},
		},
	}
	rt.nativeSurfaces[badSurf.id] = badSurf
	ctx2 := &pandaExecCtx{rt: rt}
	if ctx2.bindXComponent(badSurf) {
		t.Fatal("expected bindXComponent to fail on faulting initialize")
	}
	if badSurf.component.callbacks != ([4]uint64{}) || badSurf.component.module != nil || len(m2.xcomponents) != 0 {
		t.Fatalf("bindXComponent left dirty callbacks/module: callbacks=%v mod=%v xcs=%d",
			badSurf.component.callbacks, badSurf.component.module, len(m2.xcomponents))
	}
	if m2.failure == nil || m2.cpu != nil || m2.image != nil {
		t.Fatalf("bindXComponent did not release failed uninitialized module: failure=%v cpu=%v mem=%v",
			m2.failure, m2.cpu, m2.image)
	}
}
