package harmony

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"path"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

// No Go pointer crosses the ABI. Each call owns its handles, and objects
// retained by the application live in the normal ArkTS property maps.
type nativeModule struct {
	nativeNapiState
	ctx             *pandaExecCtx
	rt              *Runtime
	drawing         nativeDrawingState
	window          nativeWindowState
	egl             nativeEGLState
	nativeImage     nativeImageState
	imageNDK        nativeImageNDKState
	qos             map[uint64]uint32
	nativeConsumers map[uint64]*nativeImageConsumer
	pthreads        nativePthreadState
	rawfile         nativeRawFileState
	uv              nativeUVState
	libcHeap        nativeLibcHeap
	xcomponents     map[uint64]*arkNativeSurface
	depth           int
	refs            map[uint64]*nativeNapiReference
	nextRef         uint64
	name            string
	image           *nativeImage
	cpu             *arm64.CPU
	init            uint64
	exports         pandaVal
	initialized     bool
	failure         error
	handles         []pandaVal
	recv            pandaVal
	args            []pandaVal
	data            uint64
	work            uint64

	deviceInfoBytes   uint64
	hiLogClockChecked bool
}

const (
	stackGuard     = mem.TLSBase + 0x100
	napiEnv        = 1
	napiInfo       = 2
	maxNativeBytes = 64 << 20
	maxNativeSteps = 2_000_000
	maxNativeWork  = 8 << 20
)

func (ctx *pandaExecCtx) nativeExport(binding *moduleExport) pandaVal {
	m := ctx.loadNative("lib" + path.Base(binding.native) + ".so")
	if m == nil {
		return pandaVal{}
	}
	if !m.initialized {
		var err error
		m.exports, err = m.initialize(ctx, pandaVal{kind: pvObj, props: map[string]pandaVal{}})
		if err != nil {
			if len(m.xcomponents) == 0 {
				m.failure = err
				m.releaseFailedStart()
			}
			ctx.unsupported = fmt.Sprintf("native module %s: %v", m.name, err)
			return pandaVal{}
		}
		m.initialized = true
	}
	if binding.name == "default" {
		return m.exports
	}
	v, ok := m.exports.props[binding.name]
	if !ok {
		ctx.unsupported = "missing native export " + m.name + "." + binding.name
	}
	return v
}

func (ctx *pandaExecCtx) loadNative(name string) *nativeModule {
	rt := ctx.rt
	m := rt.native[name]
	if m == nil {
		b, ok := rt.Files["libs/arm64-v8a/"+name]
		if !ok {
			ctx.unsupported = "unresolved native module " + name
			return nil
		}
		if bytes.HasPrefix(b, []byte("version https://git-lfs.github.com/spec/v1")) {
			ctx.unsupported = "missing native binary " + name + " (Git LFS pointer)"
			return nil
		}
		if len(rt.native) >= 8 || rt.nativeBytes >= maxNativeBytes {
			ctx.unsupported = "native module memory limit"
			return nil
		}
		if rt.native == nil {
			rt.native = make(map[string]*nativeModule)
		}
		m = &nativeModule{name: name, rt: rt}
		rt.native[name] = m
		m.image, m.failure = linkNative(b, maxNativeBytes-rt.nativeBytes)
		if m.failure == nil {
			rt.nativeBytes += uint64(len(m.image.data))
			m.failure = m.start()
			if m.failure != nil {
				m.releaseFailedStart()
			}
		}
	}
	if m.failure != nil {
		ctx.unsupported = fmt.Sprintf("native module %s: %v", name, m.failure)
		return nil
	}
	return m
}

func (m *nativeModule) releaseFailedStart() {
	for _, surface := range m.xcomponents {
		if surface != nil && surface.component != nil && surface.component.module == m {
			surface.component.created = false
			surface.component.module = nil
			surface.component.handle = 0
			surface.component.exports = pandaVal{}
		}
	}
	m.xcomponents = nil
	m.releasePthreads()
	m.closeHiTrace()
	m.releaseImageState()
	m.releaseImageNDKState()
	m.qos = nil
	m.releaseEGL()
	for _, consumer := range m.nativeConsumers {
		m.destroyNativeImageConsumer(consumer)
	}
	m.releaseUV()
	for fd := range m.rawfile.fds {
		m.closeRawFileFD(fd)
	}
	for handle, file := range m.rawfile.files {
		m.closeRawFile(handle, file)
	}
	for handle, dir := range m.rawfile.dirs {
		m.closeRawDir(handle, dir)
	}
	m.rawfile = nativeRawFileState{}
	m.rt.nativeVSync.forgetModule(m)
	m.rt.nativeBytes -= uint64(len(m.image.data)) + m.drawing.bytes + m.deviceInfoBytes + m.libcHeap.bytes
	m.deviceInfoBytes = 0
	m.libcHeap = nativeLibcHeap{}
	for _, window := range m.window.windows {
		window.surface.producer = nil
	}
	// A guest may have passed a PixelMap to another module during registration.
	// Preserve storage still referenced by that module after discarding local handles.
	for _, storage := range m.window.storage {
		storage.nativeRefs, storage.windowRefs = 0, 0
		m.releaseNativeBuffer(storage)
	}
	m.window = nativeWindowState{storage: m.window.storage, bytes: m.window.bytes}
	m.drawing = nativeDrawingState{}
	m.cpu = nil
	m.image = nil
	m.exports = pandaVal{}
	m.refs = nil
}

func (m *nativeModule) start() error {
	memory := mem.NewModule()
	memory.Map(mem.ImageBase, m.image.data, m.name)
	guard, _ := memory.Slice(stackGuard, 8)
	rand.Read(guard)
	m.cpu = arm64.New(memory, m.trap)
	// The plugin heap and stack are smaller than the mobile DBT arenas.
	m.cpu.DisableCpp = true
	m.cpu.MaxSteps = maxNativeSteps
	m.cpu.OnSVC = func(*arm64.CPU, uint32) error { return fmt.Errorf("system calls unavailable in native module") }
	defer func() {
		m.hiLogClockChecked = false
		clear(m.handles)
		m.handles = m.handles[:0]
		m.work = 0
		m.drawing.work = 0
		m.window.work = 0
		m.rawfile.work = 0
	}()
	for _, pc := range m.image.init {
		if !m.image.callable(pc) {
			return fmt.Errorf("invalid constructor")
		}
		if _, err := m.callGuest(pc); err != nil {
			return err
		}
	}
	if !m.image.callable(m.init) {
		return fmt.Errorf("missing N-API registration")
	}
	return nil
}

func (m *nativeModule) initialize(ctx *pandaExecCtx, exports pandaVal) (pandaVal, error) {
	if ctx.nativeSteps >= maxNativeSteps {
		return pandaVal{}, fmt.Errorf("native execution limit")
	}
	defer m.enterCall(ctx, 0)()
	exports = exports.withNapiRefIdentity()
	ret, err := m.callGuest(m.init, napiEnv, m.handle(exports))
	if err != nil {
		return pandaVal{}, err
	}
	if ret == 0 {
		return exports, nil
	}
	v, ok := m.value(ret)
	if !ok {
		return pandaVal{}, fmt.Errorf("invalid N-API exports")
	}
	return v, nil
}

func (ctx *pandaExecCtx) callNative(fn, recv pandaVal, args []pandaVal, depth int) pandaVal {
	m := ctx.rt.native[fn.s]
	if m == nil || m.failure != nil || !m.image.callable(uint64(fn.i)) {
		ctx.unsupported = "invalid native function"
		return pandaVal{}
	}
	if depth >= maxArkCallDepth || ctx.nativeSteps >= maxNativeSteps {
		ctx.unsupported = "native execution limit"
		return pandaVal{}
	}
	defer m.enterCall(ctx, depth)()
	oldRecv, oldArgs, oldData := m.recv, m.args, m.data
	m.recv, m.args, m.data = recv, args, uint64(fn.props["data"].i)
	defer func() { m.recv, m.args, m.data = oldRecv, oldArgs, oldData }()
	ret, err := m.callGuest(uint64(fn.i), napiEnv, napiInfo)
	if err != nil {
		ctx.unsupported = fmt.Sprintf("native call %s: %v", fn.s, err)
		return pandaVal{}
	}
	if ret == 0 {
		return pandaVal{}
	}
	v, ok := m.value(ret)
	if !ok {
		ctx.unsupported = "invalid N-API return handle"
	}
	return v
}

func (m *nativeModule) enterCall(ctx *pandaExecCtx, depth int) func() {
	oldCtx, oldDepth := m.ctx, m.depth
	mark := len(m.handles)
	if oldCtx == nil {
		m.rt.reapArkPixelMaps()
		m.hiLogClockChecked = false
		m.cpu.Steps = 0
		m.cpu.MaxSteps = maxNativeSteps - ctx.nativeSteps
	}
	m.ctx, m.depth = ctx, depth
	return func() {
		m.dropHandles(mark)
		m.ctx, m.depth = oldCtx, oldDepth
		if oldCtx == nil {
			ctx.nativeSteps += m.cpu.Steps
			m.work = 0
			m.drawing.work = 0
			m.window.work = 0
			m.rawfile.work = 0
		}
	}
}

func (m *nativeModule) handle(v pandaVal) uint64 {
	m.handles = append(m.handles, v)
	return uint64(len(m.handles)) + 2
}
func (m *nativeModule) value(id uint64) (pandaVal, bool) {
	if id < 3 || id-3 >= uint64(len(m.handles)) {
		return pandaVal{}, false
	}
	return m.handles[id-3], true
}

func (m *nativeModule) trap(cpu *arm64.CPU, pc uint64) error {
	if pc == pthreadOnceReturn {
		return m.finishPthreadOnce(cpu)
	}
	idx := (pc - mem.ImportBase) / 4
	if idx >= uint64(len(m.image.imports)) || pc%4 != 0 {
		return fmt.Errorf("unknown native trampoline")
	}
	name := m.image.imports[idx]
	cpu.Steps++
	if t := m.pthreads.active; t != nil {
		if cpu.Steps >= cpu.MaxSteps && !t.inCleanup {
			return errPthreadPaused
		}
		if !nativePthreadCalls[name] && !nativeLibc[name] && !nativeHiLogCalls[name] && !nativeHiTraceCalls[name] && !nativeQoSCalls[name] && name != "uv_async_send" {
			return fmt.Errorf("native pthread cannot call %s", name)
		}
	}
	full := len(m.handles) >= 8192 && name != "napi_close_handle_scope" && name != "napi_close_escapable_handle_scope"
	if cpu.Steps >= cpu.MaxSteps || full || m.work > maxNativeWork {
		return fmt.Errorf("native call budget exceeded")
	}
	if nativePthreadCalls[name] {
		return m.pthreadCall(name, cpu)
	}
	if nativeHiTraceCalls[name] {
		m.hiTraceCall(name, cpu)
		return nil
	}
	if nativeQoSCalls[name] {
		m.qosCall(name, cpu)
		return nil
	}
	if nativeImageNDKCalls[name] {
		m.imageNDKCall(name, cpu)
		return nil
	}
	if nativeLegacyPixelMapCalls[name] {
		m.legacyPixelMapCall(name, cpu)
		return nil
	}
	if nativeImageSourceCalls[name] || nativePixelMapCalls[name] {
		m.imageCall(name, cpu)
		return nil
	}
	if nativeEGLCalls[name] {
		m.eglCall(name, cpu)
		return nil
	}
	if nativeGLESCalls[name] {
		m.glesCall(name, cpu)
		return nil
	}
	if nativeUVCalls[name] {
		return m.uvCall(name, cpu)
	}
	if name == "napi_get_uv_event_loop" {
		m.getNapiUVLoop(cpu)
		m.lastStatus = cpu.X[0]
		return nil
	}
	if nativeLibc[name] {
		return m.libc(name, cpu)
	}
	if nativeHiLogCalls[name] {
		m.hiLog(name, cpu)
		return nil
	}
	if nativeDrawingCalls[name] {
		if err := m.draw(name, cpu); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
	if nativeImageConsumerCalls[name] {
		m.nativeImageConsumerCall(name, cpu)
		return nil
	}
	if nativeWindowCalls[name] {
		m.windowCall(name, cpu)
		return nil
	}
	if nativeXComponentCalls[name] {
		m.xcomponentNativeCall(name, cpu)
		return nil
	}
	if nativeRawFileCalls[name] {
		m.rawFileCall(name, cpu)
		return nil
	}
	if nativeBufferCalls[name] {
		m.bufferCall(name, cpu)
		return nil
	}
	if nativeVSyncCalls[name] {
		m.vsyncCall(name, cpu)
		return nil
	}
	if value, ok := nativeDeviceInfoValues[name]; ok {
		return m.deviceInfo(value, cpu)
	}
	if name != "napi_module_register" && cpu.X[0] != napiEnv {
		return fmt.Errorf("invalid N-API environment")
	}
	status, err := m.napi(name, cpu)
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimPrefix(name, "napi_"), err)
	}
	if name != "napi_get_last_error_info" {
		m.lastStatus = status
	}
	cpu.X[0] = status
	return nil
}
