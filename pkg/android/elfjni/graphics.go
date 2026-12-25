package elfjni

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/internal/arm64math"
	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type memReaderAdapter struct{ m *mem.Memory }

func (a memReaderAdapter) ReadBytes(addr uint64, n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	return a.m.ReadBytes(addr, uint64(n)), nil
}

type ndkAsset struct {
	data    []byte
	pos     int64
	bufAddr uint64
}

type ndkAssetDir struct {
	names []string
	idx   int
}

type ndkInputEvent struct {
	typ                    int32 // 1=KEY, 2=MOTION
	action                 int32
	pointerID              int32
	keyCode                int32
	metaState, repeatCount int32
	x, y                   float32
	eventTime              int64
}

type choreoCallback struct {
	fn   uint64
	data uint64
}

type ndkGfxState struct {
	mu           sync.Mutex
	shaderTypes  map[uint32]uint32
	strCache     map[string]uint64
	nextHandle   uint64
	assets       map[uint64]*ndkAsset
	assetDirs    map[uint64]*ndkAssetDir
	windowAddr   uint64
	winLockBuf   uint64
	winLockW     int32
	winLockH     int32
	eglDisplay   uint64
	eglSurface   uint64
	eglContext   uint64
	eglConfig    uint64
	eglErr       int32
	inputQueue   uint64
	inputPipeR   int32
	inputPipeW   int32
	inputEvents  []*ndkInputEvent
	eventAddrs   map[uint64]*ndkInputEvent
	choreoCbs    []choreoCallback
	vsyncCh      chan struct{}
	nativeActPtr uint64
	nativeCbsPtr uint64
	dlHandles    map[uint64]string
	nextDlHandle uint64
}

// EnableVSyncPacing turns on browser requestAnimationFrame pacing inside eglSwapBuffers.
func (r *Runtime) EnableVSyncPacing(enabled bool) {
	r.vsyncPacing.Store(enabled)
}

func (r *Runtime) initGraphicsAndGameNDK() {
	g := &ndkGfxState{
		shaderTypes:  make(map[uint32]uint32),
		strCache:     make(map[string]uint64),
		nextHandle:   0x55000000,
		assets:       make(map[uint64]*ndkAsset),
		assetDirs:    make(map[uint64]*ndkAssetDir),
		eventAddrs:   make(map[uint64]*ndkInputEvent),
		vsyncCh:      make(chan struct{}, 2),
		dlHandles:    make(map[uint64]string),
		nextDlHandle: 0x60000000,
		eglDisplay:   0x1001,
		eglConfig:    0x2001,
		eglSurface:   0x3001,
		eglContext:   0x4001,
		eglErr:       0x3000, // EGL_SUCCESS
	}
	g.windowAddr = r.Mem.Calloc(1, 64)
	g.inputQueue = r.Mem.Calloc(1, 64)

	// Create wakeable pipe for AInputQueue -> ALooper notifications
	pR := &VFSFile{Kind: "pipe_r"}
	pW := &VFSFile{Kind: "pipe_w", Peer: pR}
	pR.Peer = pW
	r.fdMu.Lock()
	g.inputPipeR = r.nextFD
	r.nextFD++
	g.inputPipeW = r.nextFD
	r.nextFD++
	r.fds[g.inputPipeR] = pR
	r.fds[g.inputPipeW] = pW
	r.fdMu.Unlock()

	r.gfx = g

	r.registerDLAndLibM()
	r.registerEGL()
	r.registerGLES()
	r.registerAndroidNDK()
	r.registerOpenSLES()
}

func (r *Runtime) allocCStringCached(s string) uint64 {
	r.gfx.mu.Lock()
	defer r.gfx.mu.Unlock()
	if va, ok := r.gfx.strCache[s]; ok {
		return va
	}
	va := r.Mem.AllocCString(s)
	r.gfx.strCache[s] = va
	return va
}

func (r *Runtime) argU64(cpu *arm64.CPU, idx int) uint64 {
	if idx < 8 {
		return cpu.X[idx]
	}
	return r.Mem.Read64(cpu.SP + uint64(idx-8)*8)
}

func (r *Runtime) argU32(cpu *arm64.CPU, idx int) uint32 {
	return uint32(r.argU64(cpu, idx))
}

func (r *Runtime) argI32(cpu *arm64.CPU, idx int) int32 {
	return int32(r.argU64(cpu, idx))
}

func (r *Runtime) onNativeVSync(tsMs float64) {
	if !r.Initialized() || r.isClosed() {
		return
	}
	g := r.gfx
	// Wake any background render thread blocked in eglSwapBuffers
	select {
	case g.vsyncCh <- struct{}{}:
	default:
	}

	// Execute any AChoreographer frame callbacks on the main CPU
	g.mu.Lock()
	cbs := append([]choreoCallback(nil), g.choreoCbs...)
	g.choreoCbs = g.choreoCbs[:0]
	g.mu.Unlock()
	if len(cbs) > 0 {
		nanos := uint64(int64(tsMs * 1e6))
		r.mainCPUMu.Lock()
		for _, cb := range cbs {
			if cb.fn != 0 {
				_, _, _ = r.callARM64On(r.CPU, cb.fn, []uint64{nanos, cb.data}, nil)
			}
		}
		r.mainCPUMu.Unlock()
	}
}

func (r *Runtime) pushNativeTouch(action, pointerID int32, x, y float32) {
	if !r.Initialized() || r.isClosed() {
		return
	}
	r.pushInputEvent(&ndkInputEvent{
		typ:       2, // AINPUT_EVENT_TYPE_MOTION
		action:    action,
		pointerID: pointerID,
		x:         x,
		y:         y,
		eventTime: time.Since(r.Env.StartTime).Nanoseconds(),
	})
}

func (r *Runtime) pushNativeKey(action, keyCode int32) {
	r.pushNativeKeyWithMeta(action, keyCode, 0, 0)
}

func (r *Runtime) pushNativeKeyWithMeta(action, keyCode, metaState, repeatCount int32) {
	if !r.Initialized() || r.isClosed() {
		return
	}
	r.pushInputEvent(&ndkInputEvent{
		typ:         1, // AINPUT_EVENT_TYPE_KEY
		action:      action,
		keyCode:     keyCode,
		metaState:   metaState,
		repeatCount: repeatCount,
		eventTime:   time.Since(r.Env.StartTime).Nanoseconds(),
	})
}

func (r *Runtime) pushInputEvent(ev *ndkInputEvent) {
	g := r.gfx
	if g == nil {
		return
	}
	g.mu.Lock()
	if len(g.inputEvents) < 256 {
		g.inputEvents = append(g.inputEvents, ev)
	}
	g.mu.Unlock()

	// Write 1 byte into inputPipeW to wake ALooper_pollAll / pollOnce immediately
	r.fdMu.Lock()
	pR := r.fds[g.inputPipeR]
	r.fdMu.Unlock()
	if pR != nil {
		pR.mu.Lock()
		pR.Buf = append(pR.Buf, 1)
		pR.mu.Unlock()
		r.signalIO()
	}
}

// BootNativeActivity loads an android.app.NativeActivity shared library and invokes
// ANativeActivity_onCreate + standard Android lifecycle callbacks (onStart/onResume/onInputQueueCreated/onNativeWindowCreated).
func (r *Runtime) BootNativeActivity(libName string) error {
	if err := r.LoadFromAPK(libName); err != nil {
		return fmt.Errorf("load native activity lib %q: %w", libName, err)
	}
	r.mu.Lock()
	onCreateVA := r.ExportSyms["ANativeActivity_onCreate"]
	r.mu.Unlock()
	if onCreateVA == 0 {
		return fmt.Errorf("lib%s.so does not export ANativeActivity_onCreate", libName)
	}

	g := r.gfx
	cbsPtr := r.Mem.Calloc(1, 16*8) // ANativeActivityCallbacks (16 fn ptrs)
	actPtr := r.Mem.Calloc(1, 128)  // ANativeActivity struct (64-bit)
	intPath := r.Mem.AllocCString("/data/data/" + r.Env.PkgName + "/files")
	extPath := r.Mem.AllocCString("/data/data/" + r.Env.PkgName + "/external")
	obbPath := r.Mem.AllocCString("/data/data/" + r.Env.PkgName + "/obb")
	assetMgrPtr := r.Mem.Calloc(1, 32)

	// Populate ANativeActivity (official NDK android/native_activity.h 64-bit layout):
	// 0x00: callbacks, 0x08: vm, 0x10: env, 0x18: clazz, 0x20: internalDataPath,
	// 0x28: externalDataPath, 0x30: sdkVersion, 0x38: instance, 0x40: assetManager, 0x48: obbPath
	r.Mem.Write64(actPtr+0x00, cbsPtr)
	r.Mem.Write64(actPtr+0x08, r.javaVMPtr)
	r.Mem.Write64(actPtr+0x10, r.jniEnvPtr)
	r.Mem.Write64(actPtr+0x18, r.allocHandle(r.Env.MainAct))
	r.Mem.Write64(actPtr+0x20, intPath)
	r.Mem.Write64(actPtr+0x28, extPath)
	r.Mem.Write32(actPtr+0x30, 34)
	r.Mem.Write64(actPtr+0x38, 0)
	r.Mem.Write64(actPtr+0x40, assetMgrPtr)
	r.Mem.Write64(actPtr+0x48, obbPath)

	g.nativeActPtr = actPtr
	g.nativeCbsPtr = cbsPtr

	r.VM.Log("[ndk] Booting NativeActivity lib=%s ANativeActivity_onCreate=0x%x", libName, onCreateVA)
	r.mainCPUMu.Lock()
	_, _, err := r.callARM64On(r.CPU, onCreateVA, []uint64{actPtr, 0, 0}, nil)
	r.mainCPUMu.Unlock()
	if err != nil {
		return fmt.Errorf("ANativeActivity_onCreate: %w", err)
	}

	readCb := func(i uint64) uint64 {
		return r.Mem.Read64(cbsPtr + i*8)
	}
	fireCb := func(name string, fn uint64, args ...uint64) {
		if fn == 0 {
			return
		}
		r.VM.Log("[ndk] NativeActivity.%s(0x%x)", name, fn)
		r.mainCPUMu.Lock()
		_, _, cbErr := r.callARM64On(r.CPU, fn, args, nil)
		r.mainCPUMu.Unlock()
		if cbErr != nil {
			r.VM.Log("[ndk] %s err: %v", name, cbErr)
		}
	}

	fireCb("onStart", readCb(0), actPtr)
	fireCb("onResume", readCb(1), actPtr)
	fireCb("onInputQueueCreated", readCb(11), actPtr, g.inputQueue)
	fireCb("onNativeWindowCreated", readCb(7), actPtr, g.windowAddr)
	fireCb("onWindowFocusChanged", readCb(6), actPtr, 1)

	if r.Env.OnNeedVSync != nil {
		r.Env.OnNeedVSync()
	}
	// Give newly spawned render thread a brief slice to initialize EGL & draw frame 0
	time.Sleep(15 * time.Millisecond)
	return nil
}

// ==================== dlopen + Complete libm ====================

func (r *Runtime) registerDLAndLibM() {
	r.regSym("atoi", func(cpu *arm64.CPU) error {
		s := strings.TrimSpace(r.Mem.ReadCString(cpu.X[0]))
		v, _ := strconv.ParseInt(strings.Fields(s + " 0")[0], 10, 32)
		cpu.X[0] = uint64(int64(int32(v)))
		return nil
	})
	r.regSym("atol", func(cpu *arm64.CPU) error {
		s := strings.TrimSpace(r.Mem.ReadCString(cpu.X[0]))
		v, _ := strconv.ParseInt(strings.Fields(s + " 0")[0], 10, 64)
		cpu.X[0] = uint64(v)
		return nil
	})
	r.regSym("atoll", func(cpu *arm64.CPU) error {
		s := strings.TrimSpace(r.Mem.ReadCString(cpu.X[0]))
		v, _ := strconv.ParseInt(strings.Fields(s + " 0")[0], 10, 64)
		cpu.X[0] = uint64(v)
		return nil
	})
	r.regSym("atof", func(cpu *arm64.CPU) error {
		s := strings.TrimSpace(r.Mem.ReadCString(cpu.X[0]))
		v, _ := strconv.ParseFloat(strings.Fields(s + " 0")[0], 64)
		cpu.SetD(0, v)
		return nil
	})
	r.regSym("strtof", func(cpu *arm64.CPU) error {
		s := strings.TrimSpace(r.Mem.ReadCString(cpu.X[0]))
		v, _ := strconv.ParseFloat(strings.Fields(s + " 0")[0], 32)
		if cpu.X[1] != 0 {
			r.Mem.Write64(cpu.X[1], cpu.X[0]+uint64(len(s)))
		}
		cpu.SetS(0, float32(v))
		return nil
	})
	dlopenImpl := func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[0])
		low := strings.ToLower(name)
		// Gracefully report no Vulkan so engines (Unity, Godot 4, SDL2) automatically select OpenGL ES 3.0!
		if strings.Contains(low, "vulkan") {
			cpu.X[0] = 0
			return nil
		}
		// Known host-bridged & synthetic Android system libraries
		if name == "" || strings.Contains(low, "libegl") || strings.Contains(low, "libgles") ||
			strings.Contains(low, "libandroid") || strings.Contains(low, "libopensles") ||
			strings.Contains(low, "libaaudio") || strings.Contains(low, "liblog") ||
			strings.Contains(low, "libm.") || strings.Contains(low, "libz.") ||
			strings.Contains(low, "libc.") || strings.Contains(low, "libc++.") ||
			strings.Contains(low, "libdl.") || strings.Contains(low, "libmediandk") ||
			strings.Contains(low, "libart.") || strings.Contains(low, "libartbase.") ||
			strings.Contains(low, "libdexfile") || strings.Contains(low, "linker64") ||
			strings.Contains(low, "libstdc++") || strings.Contains(low, "libcutils.") ||
			strings.Contains(low, "libutils.") || strings.Contains(low, "libbase.") ||
			strings.Contains(low, "libbinder") || strings.Contains(low, "libselinux.") ||
			strings.Contains(low, "libnativehelper.") || strings.Contains(low, "libnativewindow.") ||
			strings.Contains(low, "libjavacore.") || strings.Contains(low, "libopenjdk.") ||
			strings.Contains(low, "libjnigraphics.") || strings.Contains(low, "libsqlite.") ||
			strings.Contains(low, "libcrypto.") || strings.Contains(low, "libssl.") ||
			strings.Contains(low, "libicuuc.") || strings.Contains(low, "libicui18n.") ||
			strings.Contains(low, "libcamera2ndk.") || strings.Contains(low, "libneuralnetworks.") {
			r.gfx.mu.Lock()
			h := r.gfx.nextDlHandle
			r.gfx.nextDlHandle++
			r.gfx.dlHandles[h] = name
			r.gfx.mu.Unlock()
			cpu.X[0] = h
			return nil
		}
		base := name
		if idx := strings.LastIndexByte(base, '/'); idx >= 0 {
			base = base[idx+1:]
		}
		base = strings.TrimPrefix(base, "lib")
		base = strings.TrimSuffix(base, ".so")
		r.mu.Lock()
		_, alreadyLoaded := r.LoadedLibs[base]
		r.mu.Unlock()
		if alreadyLoaded || r.loadFromAPKWithCPU(base, cpu) == nil {
			r.gfx.mu.Lock()
			h := r.gfx.nextDlHandle
			r.gfx.nextDlHandle++
			r.gfx.dlHandles[h] = name
			r.gfx.mu.Unlock()
			cpu.X[0] = h
			return nil
		}
		if r.TraceTraps {
			r.log("[dlopen-miss] %q (flags=0x%x LR=0x%x)", name, cpu.X[1], cpu.X[30])
		}
		cpu.X[0] = 0
		return nil
	}
	r.regSym("dlopen", dlopenImpl)
	r.regSym("android_dlopen_ext", dlopenImpl)
	r.regSym("__loader_dlopen", dlopenImpl)
	r.regSym("__dl__Z8__dlopenPKciPKv", dlopenImpl)
	r.regSym("__loader_android_dlopen_ext", dlopenImpl)
	r.regSym("__dl__Z9do_dlopenPKciPK17android_dlextinfoPv", dlopenImpl)
	r.regSym("__dl__Z9do_dlopenPKciPK17android_dlextinfoPKv", dlopenImpl)
	r.regSym("__dl__ZL10dlopen_extPKciPK17android_dlextinfoPv", dlopenImpl)
	r.regSym("__dl__ZL10dlopen_extPKciPK17android_dlextinfoPKv", dlopenImpl)
	r.regSym("dlclose", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("dlerror", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })

	arm64math.Register(func(name string, fn func(*arm64.CPU)) {
		r.regLeaf(name, func(cpu *arm64.CPU) error {
			fn(cpu)
			return nil
		})
	}, -math.MaxInt32, math.MaxInt32)
	arm64math.RegisterFenv(func(name string, fn func(*arm64.CPU)) {
		r.regLeaf(name, func(cpu *arm64.CPU) error {
			fn(cpu)
			return nil
		})
	}, arm64math.LinuxFenv)

	r.regSym("sincosf", func(cpu *arm64.CPU) error {
		x := float64(cpu.GetS(0))
		s, c := math.Sincos(x)
		if cpu.X[0] != 0 {
			r.Mem.Write32(cpu.X[0], math.Float32bits(float32(s)))
		}
		if cpu.X[1] != 0 {
			r.Mem.Write32(cpu.X[1], math.Float32bits(float32(c)))
		}
		return nil
	})
	r.regSym("sincos", func(cpu *arm64.CPU) error {
		s, c := math.Sincos(cpu.GetD(0))
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], math.Float64bits(s))
		}
		if cpu.X[1] != 0 {
			r.Mem.Write64(cpu.X[1], math.Float64bits(c))
		}
		return nil
	})

}

// ==================== libEGL.so ====================

func (r *Runtime) registerEGL() {
	g := r.gfx
	r.regSym("eglGetDisplay", func(cpu *arm64.CPU) error { cpu.X[0] = g.eglDisplay; return nil })
	r.regSym("eglInitialize", func(cpu *arm64.CPU) error {
		if cpu.X[1] != 0 {
			r.Mem.Write32(cpu.X[1], 1) // major = 1
		}
		if cpu.X[2] != 0 {
			r.Mem.Write32(cpu.X[2], 5) // minor = 5
		}
		cpu.X[0] = 1
		return nil
	})
	r.regSym("eglTerminate", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("eglBindAPI", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("eglGetError", func(cpu *arm64.CPU) error { cpu.X[0] = uint64(g.eglErr); g.eglErr = 0x3000; return nil })
	r.regSym("eglQueryString", func(cpu *arm64.CPU) error {
		switch uint32(cpu.X[1]) {
		case 0x3053: // EGL_VENDOR
			cpu.X[0] = r.allocCStringCached("WasmAny")
		case 0x3054: // EGL_VERSION
			cpu.X[0] = r.allocCStringCached("1.5 WasmAny")
		case 0x3055: // EGL_EXTENSIONS
			cpu.X[0] = r.allocCStringCached("EGL_KHR_create_context EGL_KHR_surfaceless_context EGL_KHR_gl_colorspace")
		case 0x308D: // EGL_CLIENT_APIS
			cpu.X[0] = r.allocCStringCached("OpenGL_ES")
		default:
			cpu.X[0] = r.allocCStringCached("")
		}
		return nil
	})
	chooseCfg := func(cpu *arm64.CPU) error {
		configsPtr := cpu.X[2]
		cfgSize := int32(cpu.X[3])
		numCfgPtr := cpu.X[4]
		if configsPtr != 0 && cfgSize > 0 {
			r.Mem.Write64(configsPtr, g.eglConfig)
		}
		if numCfgPtr != 0 {
			r.Mem.Write32(numCfgPtr, 1)
		}
		cpu.X[0] = 1
		return nil
	}
	r.regSym("eglChooseConfig", chooseCfg)
	r.regSym("eglGetConfigs", func(cpu *arm64.CPU) error {
		if cpu.X[1] != 0 && int32(cpu.X[2]) > 0 {
			r.Mem.Write64(cpu.X[1], g.eglConfig)
		}
		if cpu.X[3] != 0 {
			r.Mem.Write32(cpu.X[3], 1)
		}
		cpu.X[0] = 1
		return nil
	})
	r.regSym("eglGetConfigAttrib", func(cpu *arm64.CPU) error {
		attr := uint32(cpu.X[2])
		out := cpu.X[3]
		var val int32
		switch attr {
		case 0x3020: // EGL_BUFFER_SIZE
			val = 32
		case 0x3021, 0x3022, 0x3023, 0x3024: // A, B, G, R
			val = 8
		case 0x3025: // EGL_DEPTH_SIZE
			val = 24
		case 0x3026: // EGL_STENCIL_SIZE
			val = 8
		case 0x3028: // EGL_CONFIG_ID
			val = 1
		case 0x302E: // EGL_NATIVE_VISUAL_ID (AHARDWAREBUFFER_FORMAT_R8G8B8A8_UNORM = 1)
			val = 1
		case 0x3033: // EGL_SURFACE_TYPE
			val = 0x0005 // WINDOW_BIT | PBUFFER_BIT
		case 0x3040: // EGL_RENDERABLE_TYPE
			val = 0x0044 // ES2 | ES3
		default:
			val = 0
		}
		if out != 0 {
			r.Mem.Write32(out, uint32(val))
		}
		cpu.X[0] = 1
		return nil
	})
	r.regSym("eglCreateWindowSurface", func(cpu *arm64.CPU) error {
		r.Env.GLES.Resize(r.Env.SurfaceWidth, r.Env.SurfaceHeight)
		cpu.X[0] = g.eglSurface
		return nil
	})
	r.regSym("eglCreatePbufferSurface", func(cpu *arm64.CPU) error { cpu.X[0] = g.eglSurface + 1; return nil })
	r.regSym("eglDestroySurface", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("eglCreateContext", func(cpu *arm64.CPU) error { cpu.X[0] = g.eglContext; return nil })
	r.regSym("eglDestroyContext", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("eglMakeCurrent", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("eglSwapInterval", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("eglGetCurrentContext", func(cpu *arm64.CPU) error { cpu.X[0] = g.eglContext; return nil })
	r.regSym("eglGetCurrentDisplay", func(cpu *arm64.CPU) error { cpu.X[0] = g.eglDisplay; return nil })
	r.regSym("eglGetCurrentSurface", func(cpu *arm64.CPU) error { cpu.X[0] = g.eglSurface; return nil })
	r.regSym("eglQuerySurface", func(cpu *arm64.CPU) error {
		attr := uint32(cpu.X[2])
		out := cpu.X[3]
		var val int32
		switch attr {
		case 0x3057: // EGL_WIDTH
			val = r.Env.SurfaceWidth
		case 0x3056: // EGL_HEIGHT
			val = r.Env.SurfaceHeight
		}
		if out != 0 {
			r.Mem.Write32(out, uint32(val))
		}
		cpu.X[0] = 1
		return nil
	})
	r.regSym("eglSwapBuffers", func(cpu *arm64.CPU) error {
		r.Env.GLES.SwapBuffers()
		// Pace background game render threads cleanly to browser requestAnimationFrame VSync!
		if r.vsyncPacing.Load() && cpu.ThreadID != 1000 {
			if r.Env.OnNeedVSync != nil {
				r.Env.OnNeedVSync()
			}
			select {
			case <-g.vsyncCh:
			case <-r.closedCh:
			case <-time.After(20 * time.Millisecond):
			}
		}
		cpu.X[0] = 1
		return nil
	})
	r.regSym("eglGetProcAddress", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[0])
		r.mu.Lock()
		va := r.symTramp[name]
		if va == 0 {
			// Handle OES/EXT/ANGLE aliases transparently (e.g. glBindVertexArrayOES -> glBindVertexArray)
			for _, suf := range []string{"OES", "EXT", "ANGLE", "KHR"} {
				if strings.HasSuffix(name, suf) {
					if baseVA := r.symTramp[strings.TrimSuffix(name, suf)]; baseVA != 0 {
						va = baseVA
						break
					}
				}
			}
		}
		r.mu.Unlock()
		cpu.X[0] = va
		return nil
	})
}

// ==================== libGLESv2.so & libGLESv3.so ====================

func (r *Runtime) registerGLES() {
	gl := r.Env.GLES
	g := r.gfx

	// State
	r.regSym("glViewport", func(c *arm64.CPU) error {
		gl.Viewport(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3))
		return nil
	})
	r.regSym("glScissor", func(c *arm64.CPU) error {
		gl.Scissor(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3))
		return nil
	})
	r.regSym("glClearColor", func(c *arm64.CPU) error { gl.ClearColor(c.GetS(0), c.GetS(1), c.GetS(2), c.GetS(3)); return nil })
	r.regSym("glClearDepthf", func(c *arm64.CPU) error { gl.ClearDepthf(c.GetS(0)); return nil })
	r.regSym("glClearStencil", func(c *arm64.CPU) error { gl.ClearStencil(r.argI32(c, 0)); return nil })
	r.regSym("glClear", func(c *arm64.CPU) error { gl.Clear(r.argU32(c, 0)); return nil })
	r.regSym("glEnable", func(c *arm64.CPU) error { gl.Enable(r.argU32(c, 0)); return nil })
	r.regSym("glDisable", func(c *arm64.CPU) error { gl.Disable(r.argU32(c, 0)); return nil })
	r.regSym("glBlendFunc", func(c *arm64.CPU) error { gl.BlendFunc(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glBlendFuncSeparate", func(c *arm64.CPU) error {
		gl.BlendFuncSeparate(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2), r.argU32(c, 3))
		return nil
	})
	r.regSym("glBlendEquation", func(c *arm64.CPU) error { gl.BlendEquation(r.argU32(c, 0)); return nil })
	r.regSym("glBlendEquationSeparate", func(c *arm64.CPU) error { gl.BlendEquationSeparate(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glBlendColor", func(c *arm64.CPU) error { gl.BlendColor(c.GetS(0), c.GetS(1), c.GetS(2), c.GetS(3)); return nil })
	r.regSym("glDepthFunc", func(c *arm64.CPU) error { gl.DepthFunc(r.argU32(c, 0)); return nil })
	r.regSym("glDepthMask", func(c *arm64.CPU) error { gl.DepthMask(r.argU32(c, 0) != 0); return nil })
	r.regSym("glDepthRangef", func(c *arm64.CPU) error { gl.DepthRangef(c.GetS(0), c.GetS(1)); return nil })
	r.regSym("glColorMask", func(c *arm64.CPU) error {
		gl.ColorMask(r.argU32(c, 0) != 0, r.argU32(c, 1) != 0, r.argU32(c, 2) != 0, r.argU32(c, 3) != 0)
		return nil
	})
	r.regSym("glCullFace", func(c *arm64.CPU) error { gl.CullFace(r.argU32(c, 0)); return nil })
	r.regSym("glFrontFace", func(c *arm64.CPU) error { gl.FrontFace(r.argU32(c, 0)); return nil })
	r.regSym("glLineWidth", func(c *arm64.CPU) error { gl.LineWidth(c.GetS(0)); return nil })
	r.regSym("glPolygonOffset", func(c *arm64.CPU) error { gl.PolygonOffset(c.GetS(0), c.GetS(1)); return nil })
	r.regSym("glStencilFunc", func(c *arm64.CPU) error { gl.StencilFunc(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2)); return nil })
	r.regSym("glStencilFuncSeparate", func(c *arm64.CPU) error {
		gl.StencilFuncSeparate(r.argU32(c, 0), r.argU32(c, 1), r.argI32(c, 2), r.argU32(c, 3))
		return nil
	})
	r.regSym("glStencilOp", func(c *arm64.CPU) error { gl.StencilOp(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2)); return nil })
	r.regSym("glStencilOpSeparate", func(c *arm64.CPU) error {
		gl.StencilOpSeparate(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2), r.argU32(c, 3))
		return nil
	})
	r.regSym("glStencilMask", func(c *arm64.CPU) error { gl.StencilMask(r.argU32(c, 0)); return nil })
	r.regSym("glStencilMaskSeparate", func(c *arm64.CPU) error { gl.StencilMaskSeparate(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glPixelStorei", func(c *arm64.CPU) error { gl.PixelStorei(r.argU32(c, 0), r.argI32(c, 1)); return nil })
	r.regSym("glHint", func(c *arm64.CPU) error { gl.Hint(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glSampleCoverage", func(c *arm64.CPU) error { gl.SampleCoverage(c.GetS(0), r.argU32(c, 0) != 0); return nil })
	r.regSym("glFlush", func(c *arm64.CPU) error { gl.Flush(); return nil })
	r.regSym("glFinish", func(c *arm64.CPU) error { gl.Finish(); return nil })

	// Helper to read/write uint32 ID arrays in guest memory
	writeIDs := func(ptr uint64, ids []uint32) {
		if ptr == 0 {
			return
		}
		for i, id := range ids {
			r.Mem.Write32(ptr+uint64(i)*4, id)
		}
	}
	readIDs := func(n int, ptr uint64) []uint32 {
		if n <= 0 || ptr == 0 {
			return nil
		}
		out := make([]uint32, n)
		for i := 0; i < n; i++ {
			out[i] = r.Mem.Read32(ptr + uint64(i)*4)
		}
		return out
	}
	gm := memReaderAdapter{m: r.Mem}

	// Buffers
	r.regSym("glGenBuffers", func(c *arm64.CPU) error { writeIDs(c.X[1], gl.GenBuffers(int(r.argI32(c, 0)))); return nil })
	r.regSym("glDeleteBuffers", func(c *arm64.CPU) error { gl.DeleteBuffers(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glBindBuffer", func(c *arm64.CPU) error { gl.BindBuffer(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glBufferData", func(c *arm64.CPU) error {
		sz := int(c.X[1])
		var data []byte
		if c.X[2] != 0 && sz > 0 {
			data = r.Mem.ReadBytes(c.X[2], uint64(sz))
		}
		gl.BufferData(r.argU32(c, 0), sz, data, r.argU32(c, 3))
		return nil
	})
	r.regSym("glBufferSubData", func(c *arm64.CPU) error {
		sz := int(c.X[2])
		if c.X[3] != 0 && sz > 0 {
			gl.BufferSubData(r.argU32(c, 0), int(c.X[1]), r.Mem.ReadBytes(c.X[3], uint64(sz)))
		}
		return nil
	})
	r.regSym("glBindBufferBase", func(c *arm64.CPU) error {
		gl.BindBufferBase(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2))
		return nil
	})
	r.regSym("glBindBufferRange", func(c *arm64.CPU) error {
		gl.BindBufferRange(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2), int(c.X[3]), int(c.X[4]))
		return nil
	})
	r.regSym("glCopyBufferSubData", func(c *arm64.CPU) error {
		gl.CopyBufferSubData(r.argU32(c, 0), r.argU32(c, 1), int(c.X[2]), int(c.X[3]), int(c.X[4]))
		return nil
	})
	r.regSym("glMapBufferRange", func(c *arm64.CPU) error {
		target := r.argU32(c, 0)
		offset := int64(c.X[1])
		length := int64(c.X[2])
		access := r.argU32(c, 3)
		if length <= 0 {
			c.X[0] = 0
			return nil
		}
		va := r.Mem.Calloc(1, uint64(length))
		gl.RegisterMapBuffer(target, va, offset, length, access)
		c.X[0] = va
		return nil
	})
	r.regSym("glFlushMappedBufferRange", func(c *arm64.CPU) error {
		gl.FlushMappedBufferRange(r.argU32(c, 0), int64(c.X[1]), int64(c.X[2]), gm)
		return nil
	})
	r.regSym("glUnmapBuffer", func(c *arm64.CPU) error {
		if gl.UnmapBuffer(r.argU32(c, 0), gm) {
			c.X[0] = 1
		} else {
			c.X[0] = 0
		}
		return nil
	})

	// Shaders & Programs
	r.regSym("glCreateShader", func(c *arm64.CPU) error {
		typ := r.argU32(c, 0)
		id := gl.CreateShader(typ)
		g.mu.Lock()
		g.shaderTypes[id] = typ
		g.mu.Unlock()
		c.X[0] = uint64(id)
		return nil
	})
	r.regSym("glDeleteShader", func(c *arm64.CPU) error { gl.DeleteShader(r.argU32(c, 0)); return nil })
	r.regSym("glShaderSource", func(c *arm64.CPU) error {
		id := r.argU32(c, 0)
		count := int(r.argI32(c, 1))
		strArrPtr := c.X[2]
		lenArrPtr := c.X[3]
		var sb strings.Builder
		for i := 0; i < count; i++ {
			sp := r.Mem.Read64(strArrPtr + uint64(i)*8)
			if sp == 0 {
				continue
			}
			var l int32 = -1
			if lenArrPtr != 0 {
				l = int32(r.Mem.Read32(lenArrPtr + uint64(i)*4))
			}
			if l >= 0 {
				sb.Write(r.Mem.ReadBytes(sp, uint64(l)))
			} else {
				sb.WriteString(r.Mem.ReadCString(sp))
			}
		}
		g.mu.Lock()
		typ := g.shaderTypes[id]
		g.mu.Unlock()
		gl.ShaderSource(id, sb.String(), typ)
		return nil
	})
	r.regSym("glCompileShader", func(c *arm64.CPU) error { gl.CompileShader(r.argU32(c, 0)); return nil })
	r.regSym("glGetShaderiv", func(c *arm64.CPU) error {
		v := gl.GetShaderiv(r.argU32(c, 0), r.argU32(c, 1))
		if c.X[2] != 0 {
			r.Mem.Write32(c.X[2], uint32(v))
		}
		return nil
	})
	r.regSym("glGetShaderInfoLog", func(c *arm64.CPU) error {
		log := gl.GetShaderInfoLog(r.argU32(c, 0))
		maxLen := int(r.argI32(c, 1))
		if maxLen > 0 && c.X[3] != 0 {
			if len(log) >= maxLen {
				log = log[:maxLen-1]
			}
			_ = r.Mem.WriteBytes(c.X[3], append([]byte(log), 0))
		}
		if c.X[2] != 0 {
			r.Mem.Write32(c.X[2], uint32(len(log)))
		}
		return nil
	})
	r.regSym("glCreateProgram", func(c *arm64.CPU) error { c.X[0] = uint64(gl.CreateProgram()); return nil })
	r.regSym("glDeleteProgram", func(c *arm64.CPU) error { gl.DeleteProgram(r.argU32(c, 0)); return nil })
	r.regSym("glAttachShader", func(c *arm64.CPU) error { gl.AttachShader(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glDetachShader", func(c *arm64.CPU) error { gl.DetachShader(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glLinkProgram", func(c *arm64.CPU) error { gl.LinkProgram(r.argU32(c, 0)); return nil })
	r.regSym("glValidateProgram", func(c *arm64.CPU) error { return nil })
	r.regSym("glUseProgram", func(c *arm64.CPU) error { gl.UseProgram(r.argU32(c, 0)); return nil })
	r.regSym("glGetProgramiv", func(c *arm64.CPU) error {
		v := gl.GetProgramiv(r.argU32(c, 0), r.argU32(c, 1))
		if c.X[2] != 0 {
			r.Mem.Write32(c.X[2], uint32(v))
		}
		return nil
	})
	r.regSym("glGetProgramInfoLog", func(c *arm64.CPU) error {
		log := gl.GetProgramInfoLog(r.argU32(c, 0))
		maxLen := int(r.argI32(c, 1))
		if maxLen > 0 && c.X[3] != 0 {
			if len(log) >= maxLen {
				log = log[:maxLen-1]
			}
			_ = r.Mem.WriteBytes(c.X[3], append([]byte(log), 0))
		}
		if c.X[2] != 0 {
			r.Mem.Write32(c.X[2], uint32(len(log)))
		}
		return nil
	})
	r.regSym("glBindAttribLocation", func(c *arm64.CPU) error {
		gl.BindAttribLocation(r.argU32(c, 0), r.argU32(c, 1), r.Mem.ReadCString(c.X[2]))
		return nil
	})
	r.regSym("glGetAttribLocation", func(c *arm64.CPU) error {
		c.X[0] = uint64(int64(gl.GetAttribLocation(r.argU32(c, 0), r.Mem.ReadCString(c.X[1]))))
		return nil
	})
	r.regSym("glGetUniformLocation", func(c *arm64.CPU) error {
		c.X[0] = uint64(int64(gl.GetUniformLocation(r.argU32(c, 0), r.Mem.ReadCString(c.X[1]))))
		return nil
	})
	r.regSym("glGetUniformBlockIndex", func(c *arm64.CPU) error {
		c.X[0] = uint64(gl.GetUniformBlockIndex(r.argU32(c, 0), r.Mem.ReadCString(c.X[1])))
		return nil
	})
	r.regSym("glUniformBlockBinding", func(c *arm64.CPU) error {
		gl.UniformBlockBinding(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2))
		return nil
	})

	// Uniforms
	r.regSym("glUniform1i", func(c *arm64.CPU) error { gl.Uniform1i(r.argI32(c, 0), r.argI32(c, 1)); return nil })
	r.regSym("glUniform2i", func(c *arm64.CPU) error { gl.Uniform2i(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2)); return nil })
	r.regSym("glUniform3i", func(c *arm64.CPU) error {
		gl.Uniform3i(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3))
		return nil
	})
	r.regSym("glUniform4i", func(c *arm64.CPU) error {
		gl.Uniform4i(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3), r.argI32(c, 4))
		return nil
	})
	r.regSym("glUniform1ui", func(c *arm64.CPU) error { gl.Uniform1ui(r.argI32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glUniform1f", func(c *arm64.CPU) error { gl.Uniform1f(r.argI32(c, 0), c.GetS(0)); return nil })
	r.regSym("glUniform2f", func(c *arm64.CPU) error { gl.Uniform2f(r.argI32(c, 0), c.GetS(0), c.GetS(1)); return nil })
	r.regSym("glUniform3f", func(c *arm64.CPU) error { gl.Uniform3f(r.argI32(c, 0), c.GetS(0), c.GetS(1), c.GetS(2)); return nil })
	r.regSym("glUniform4f", func(c *arm64.CPU) error {
		gl.Uniform4f(r.argI32(c, 0), c.GetS(0), c.GetS(1), c.GetS(2), c.GetS(3))
		return nil
	})
	regUV := func(name string, op uint16, comps int) {
		r.regSym(name, func(c *arm64.CPU) error {
			cnt := int(r.argI32(c, 1))
			if cnt > 0 && c.X[2] != 0 {
				gl.UniformVecBytes(op, r.argI32(c, 0), r.Mem.ReadBytes(c.X[2], uint64(cnt*comps*4)))
			}
			return nil
		})
	}
	regUV("glUniform1iv", gpu.OpUniform1iv, 1)
	regUV("glUniform2iv", gpu.OpUniform2iv, 2)
	regUV("glUniform3iv", gpu.OpUniform3iv, 3)
	regUV("glUniform4iv", gpu.OpUniform4iv, 4)
	regUV("glUniform1fv", gpu.OpUniform1fv, 1)
	regUV("glUniform2fv", gpu.OpUniform2fv, 2)
	regUV("glUniform3fv", gpu.OpUniform3fv, 3)
	regUV("glUniform4fv", gpu.OpUniform4fv, 4)
	regUV("glUniform1uiv", gpu.OpUniform1uiv, 1)
	regUM := func(name string, op uint16, comps int) {
		r.regSym(name, func(c *arm64.CPU) error {
			cnt := int(r.argI32(c, 1))
			if cnt > 0 && c.X[3] != 0 {
				gl.UniformMatrixBytes(op, r.argI32(c, 0), r.argU32(c, 2) != 0, r.Mem.ReadBytes(c.X[3], uint64(cnt*comps*4)))
			}
			return nil
		})
	}
	regUM("glUniformMatrix2fv", gpu.OpUniformMatrix2fv, 4)
	regUM("glUniformMatrix3fv", gpu.OpUniformMatrix3fv, 9)
	regUM("glUniformMatrix4fv", gpu.OpUniformMatrix4fv, 16)

	// VAOs & Vertex Attributes
	r.regSym("glGenVertexArrays", func(c *arm64.CPU) error { writeIDs(c.X[1], gl.GenVertexArrays(int(r.argI32(c, 0)))); return nil })
	r.regSym("glDeleteVertexArrays", func(c *arm64.CPU) error { gl.DeleteVertexArrays(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glBindVertexArray", func(c *arm64.CPU) error { gl.BindVertexArray(r.argU32(c, 0)); return nil })
	r.regSym("glEnableVertexAttribArray", func(c *arm64.CPU) error { gl.EnableVertexAttribArray(r.argU32(c, 0)); return nil })
	r.regSym("glDisableVertexAttribArray", func(c *arm64.CPU) error { gl.DisableVertexAttribArray(r.argU32(c, 0)); return nil })
	r.regSym("glVertexAttribPointer", func(c *arm64.CPU) error {
		gl.VertexAttribPointer(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), r.argU32(c, 3) != 0, r.argI32(c, 4), c.X[5])
		return nil
	})
	r.regSym("glVertexAttribIPointer", func(c *arm64.CPU) error {
		gl.VertexAttribIPointer(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), r.argI32(c, 3), c.X[4])
		return nil
	})
	r.regSym("glVertexAttribDivisor", func(c *arm64.CPU) error { gl.VertexAttribDivisor(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glVertexAttrib4f", func(c *arm64.CPU) error {
		gl.VertexAttrib4f(r.argU32(c, 0), c.GetS(0), c.GetS(1), c.GetS(2), c.GetS(3))
		return nil
	})

	// Draw Calls
	r.regSym("glDrawArrays", func(c *arm64.CPU) error {
		gl.DrawArrays(r.argU32(c, 0), r.argI32(c, 1), r.argI32(c, 2), gm)
		return nil
	})
	r.regSym("glDrawElements", func(c *arm64.CPU) error {
		gl.DrawElements(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), c.X[3], gm)
		return nil
	})
	r.regSym("glDrawArraysInstanced", func(c *arm64.CPU) error {
		gl.DrawArraysInstanced(r.argU32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3), gm)
		return nil
	})
	r.regSym("glDrawElementsInstanced", func(c *arm64.CPU) error {
		gl.DrawElementsInstanced(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), c.X[3], r.argI32(c, 4), gm)
		return nil
	})

	// Textures & Samplers
	r.regSym("glGenTextures", func(c *arm64.CPU) error { writeIDs(c.X[1], gl.GenTextures(int(r.argI32(c, 0)))); return nil })
	r.regSym("glDeleteTextures", func(c *arm64.CPU) error { gl.DeleteTextures(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glActiveTexture", func(c *arm64.CPU) error { gl.ActiveTexture(r.argU32(c, 0)); return nil })
	r.regSym("glBindTexture", func(c *arm64.CPU) error { gl.BindTexture(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glTexParameteri", func(c *arm64.CPU) error { gl.TexParameteri(r.argU32(c, 0), r.argU32(c, 1), r.argI32(c, 2)); return nil })
	r.regSym("glTexParameterf", func(c *arm64.CPU) error { gl.TexParameterf(r.argU32(c, 0), r.argU32(c, 1), c.GetS(0)); return nil })
	r.regSym("glGenerateMipmap", func(c *arm64.CPU) error { gl.GenerateMipmap(r.argU32(c, 0)); return nil })
	r.regSym("glTexStorage2D", func(c *arm64.CPU) error {
		gl.TexStorage2D(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), r.argI32(c, 3), r.argI32(c, 4))
		return nil
	})
	r.regSym("glTexImage2D", func(c *arm64.CPU) error {
		target := r.argU32(c, 0)
		level := r.argI32(c, 1)
		ifmt := r.argU32(c, 2)
		w := r.argI32(c, 3)
		h := r.argI32(c, 4)
		border := r.argI32(c, 5)
		fmtv := r.argU32(c, 6)
		typ := r.argU32(c, 7)
		pixelsPtr := r.argU64(c, 8)
		var px []byte
		if pixelsPtr != 0 && w > 0 && h > 0 {
			byteLen := estimateTexBytes(int(w), int(h), fmtv, typ)
			px = r.Mem.ReadBytes(pixelsPtr, uint64(byteLen))
		}
		gl.TexImage2D(target, level, ifmt, w, h, border, fmtv, typ, px)
		return nil
	})
	r.regSym("glTexSubImage2D", func(c *arm64.CPU) error {
		target := r.argU32(c, 0)
		level := r.argI32(c, 1)
		xo := r.argI32(c, 2)
		yo := r.argI32(c, 3)
		w := r.argI32(c, 4)
		h := r.argI32(c, 5)
		fmtv := r.argU32(c, 6)
		typ := r.argU32(c, 7)
		pixelsPtr := r.argU64(c, 8)
		if pixelsPtr != 0 && w > 0 && h > 0 {
			byteLen := estimateTexBytes(int(w), int(h), fmtv, typ)
			gl.TexSubImage2D(target, level, xo, yo, w, h, fmtv, typ, r.Mem.ReadBytes(pixelsPtr, uint64(byteLen)))
		}
		return nil
	})
	r.regSym("glCompressedTexImage2D", func(c *arm64.CPU) error {
		imgSz := int(r.argI32(c, 6))
		dataPtr := r.argU64(c, 7)
		var data []byte
		if dataPtr != 0 && imgSz > 0 {
			data = r.Mem.ReadBytes(dataPtr, uint64(imgSz))
		}
		gl.CompressedTexImage2D(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), r.argI32(c, 3), r.argI32(c, 4), r.argI32(c, 5), data)
		return nil
	})
	r.regSym("glGenSamplers", func(c *arm64.CPU) error { writeIDs(c.X[1], gl.GenSamplers(int(r.argI32(c, 0)))); return nil })
	r.regSym("glDeleteSamplers", func(c *arm64.CPU) error { gl.DeleteSamplers(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glBindSampler", func(c *arm64.CPU) error { gl.BindSampler(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glSamplerParameteri", func(c *arm64.CPU) error {
		gl.SamplerParameteri(r.argU32(c, 0), r.argU32(c, 1), r.argI32(c, 2))
		return nil
	})
	r.regSym("glSamplerParameterf", func(c *arm64.CPU) error { gl.SamplerParameterf(r.argU32(c, 0), r.argU32(c, 1), c.GetS(0)); return nil })

	// Framebuffers & Renderbuffers
	r.regSym("glGenFramebuffers", func(c *arm64.CPU) error { writeIDs(c.X[1], gl.GenFramebuffers(int(r.argI32(c, 0)))); return nil })
	r.regSym("glDeleteFramebuffers", func(c *arm64.CPU) error { gl.DeleteFramebuffers(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glBindFramebuffer", func(c *arm64.CPU) error { gl.BindFramebuffer(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glFramebufferTexture2D", func(c *arm64.CPU) error {
		gl.FramebufferTexture2D(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2), r.argU32(c, 3), r.argI32(c, 4))
		return nil
	})
	r.regSym("glFramebufferRenderbuffer", func(c *arm64.CPU) error {
		gl.FramebufferRenderbuffer(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2), r.argU32(c, 3))
		return nil
	})
	r.regSym("glCheckFramebufferStatus", func(c *arm64.CPU) error { c.X[0] = uint64(gl.CheckFramebufferStatus(r.argU32(c, 0))); return nil })
	r.regSym("glGenRenderbuffers", func(c *arm64.CPU) error { writeIDs(c.X[1], gl.GenRenderbuffers(int(r.argI32(c, 0)))); return nil })
	r.regSym("glDeleteRenderbuffers", func(c *arm64.CPU) error { gl.DeleteRenderbuffers(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glBindRenderbuffer", func(c *arm64.CPU) error { gl.BindRenderbuffer(r.argU32(c, 0), r.argU32(c, 1)); return nil })
	r.regSym("glRenderbufferStorage", func(c *arm64.CPU) error {
		gl.RenderbufferStorage(r.argU32(c, 0), r.argU32(c, 1), r.argI32(c, 2), r.argI32(c, 3))
		return nil
	})
	r.regSym("glRenderbufferStorageMultisample", func(c *arm64.CPU) error {
		gl.RenderbufferStorageMultisample(r.argU32(c, 0), r.argI32(c, 1), r.argU32(c, 2), r.argI32(c, 3), r.argI32(c, 4))
		return nil
	})
	r.regSym("glDrawBuffers", func(c *arm64.CPU) error { gl.DrawBuffers(readIDs(int(r.argI32(c, 0)), c.X[1])); return nil })
	r.regSym("glReadBuffer", func(c *arm64.CPU) error { gl.ReadBuffer(r.argU32(c, 0)); return nil })
	r.regSym("glBlitFramebuffer", func(c *arm64.CPU) error {
		gl.BlitFramebuffer(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3), r.argI32(c, 4), r.argI32(c, 5), r.argI32(c, 6), r.argI32(c, 7), r.argU32(c, 8), r.argU32(c, 9))
		return nil
	})
	r.regSym("glReadPixels", func(c *arm64.CPU) error {
		px := gl.ReadPixels(r.argI32(c, 0), r.argI32(c, 1), r.argI32(c, 2), r.argI32(c, 3), r.argU32(c, 4), r.argU32(c, 5))
		if c.X[6] != 0 && len(px) > 0 {
			_ = r.Mem.WriteBytes(c.X[6], px)
		}
		return nil
	})

	// GLES 3.0 / 3.1 extras (Skia GrContext & Flutter engine initialization)
	r.regSym("glDrawRangeElements", func(c *arm64.CPU) error {
		gl.DrawRangeElements(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2), r.argI32(c, 3), r.argU32(c, 4), c.X[5], gm)
		return nil
	})
	r.regSym("glSamplerParameteriv", func(c *arm64.CPU) error {
		paramsPtr := c.X[2]
		if paramsPtr == 0 {
			return nil
		}
		pname := r.argU32(c, 1)
		cnt := 1
		if pname == 0x1004 { // GL_TEXTURE_BORDER_COLOR
			cnt = 4
		}
		params := make([]int32, cnt)
		for i := 0; i < cnt; i++ {
			params[i] = int32(r.Mem.Read32(paramsPtr + uint64(i)*4))
		}
		gl.SamplerParameteriv(r.argU32(c, 0), pname, params)
		return nil
	})
	r.regSym("glFenceSync", func(c *arm64.CPU) error {
		c.X[0] = uint64(gl.FenceSync(r.argU32(c, 0), r.argU32(c, 1)))
		return nil
	})
	r.regSym("glDeleteSync", func(c *arm64.CPU) error { gl.DeleteSync(r.argU32(c, 0)); return nil })
	r.regSym("glIsSync", func(c *arm64.CPU) error { c.X[0] = boolU64(gl.IsSync(r.argU32(c, 0))); return nil })
	r.regSym("glClientWaitSync", func(c *arm64.CPU) error {
		c.X[0] = uint64(gl.ClientWaitSync(r.argU32(c, 0), r.argU32(c, 1), c.X[2]))
		return nil
	})
	r.regSym("glWaitSync", func(c *arm64.CPU) error { gl.WaitSync(r.argU32(c, 0), r.argU32(c, 1), c.X[2]); return nil })
	r.regSym("glGetInternalformativ", func(c *arm64.CPU) error {
		vals := gl.GetInternalformativ(r.argU32(c, 0), r.argU32(c, 1), r.argU32(c, 2))
		bufSize := int(r.argI32(c, 3))
		if c.X[4] != 0 && bufSize > 0 {
			for i, v := range vals {
				if i >= bufSize {
					break
				}
				r.Mem.Write32(c.X[4]+uint64(i)*4, uint32(v))
			}
		}
		return nil
	})
	r.regSym("glGetProgramBinary", func(c *arm64.CPU) error {
		// Program binaries are not supported; report zero length.
		if c.X[3] != 0 {
			r.Mem.Write32(c.X[3], 0)
		}
		if c.X[4] != 0 {
			r.Mem.Write32(c.X[4], 0)
		}
		return nil
	})
	r.regSym("glProgramBinary", func(c *arm64.CPU) error { return nil })
	r.regSym("glProgramParameteri", func(c *arm64.CPU) error { return nil })
	r.regSym("glInvalidateFramebuffer", func(c *arm64.CPU) error {
		gl.InvalidateFramebuffer(r.argU32(c, 0), readIDs(int(r.argI32(c, 1)), c.X[2]))
		return nil
	})
	r.regSym("glInvalidateSubFramebuffer", func(c *arm64.CPU) error {
		gl.InvalidateSubFramebuffer(r.argU32(c, 0), readIDs(int(r.argI32(c, 1)), c.X[2]), r.argI32(c, 3), r.argI32(c, 4), r.argI32(c, 5), r.argI32(c, 6))
		return nil
	})

	r.regSym("glGetShaderPrecisionFormat", func(c *arm64.CPU) error {
		// void glGetShaderPrecisionFormat(GLenum shadertype, GLenum precisiontype, GLint *range, GLint *precision)
		precType := r.argU32(c, 1)
		rngLo, rngHi, prec := uint32(127), uint32(127), uint32(23) // IEEE-754 float32
		if precType >= 0x8DF3 && precType <= 0x8DF5 {               // GL_LOW_INT..GL_HIGH_INT
			rngLo, rngHi, prec = 31, 30, 0
		}
		if c.X[2] != 0 {
			r.Mem.Write32(c.X[2], rngLo)
			r.Mem.Write32(c.X[2]+4, rngHi)
		}
		if c.X[3] != 0 {
			r.Mem.Write32(c.X[3], prec)
		}
		return nil
	})
	// Queries
	r.regSym("glGetError", func(c *arm64.CPU) error { c.X[0] = uint64(gl.GetError()); return nil })
	r.regSym("glGetString", func(c *arm64.CPU) error { c.X[0] = r.allocCStringCached(gl.GetString(r.argU32(c, 0))); return nil })
	r.regSym("glGetStringi", func(c *arm64.CPU) error {
		c.X[0] = r.allocCStringCached(gl.GetStringi(r.argU32(c, 0), r.argU32(c, 1)))
		return nil
	})
	r.regSym("glGetIntegerv", func(c *arm64.CPU) error {
		vals := gl.GetIntegerv(r.argU32(c, 0))
		if c.X[1] != 0 {
			for i, v := range vals {
				r.Mem.Write32(c.X[1]+uint64(i)*4, uint32(v))
			}
		}
		return nil
	})
	r.regSym("glGetFloatv", func(c *arm64.CPU) error {
		vals := gl.GetIntegerv(r.argU32(c, 0))
		if c.X[1] != 0 {
			for i, v := range vals {
				r.Mem.Write32(c.X[1]+uint64(i)*4, math.Float32bits(float32(v)))
			}
		}
		return nil
	})
	r.regSym("glGetBooleanv", func(c *arm64.CPU) error {
		vals := gl.GetIntegerv(r.argU32(c, 0))
		if c.X[1] != 0 && len(vals) > 0 {
			b := byte(0)
			if vals[0] != 0 {
				b = 1
			}
			r.Mem.Write8(c.X[1], b)
		}
		return nil
	})
	r.regSym("glIsBuffer", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
	r.regSym("glIsTexture", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
	r.regSym("glIsProgram", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
	r.regSym("glIsShader", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
	r.regSym("glIsFramebuffer", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
	r.regSym("glIsRenderbuffer", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
	r.regSym("glIsVertexArray", func(c *arm64.CPU) error { c.X[0] = boolU64(c.X[0] != 0); return nil })
}

func boolU64(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

func estimateTexBytes(w, h int, fmtv, typ uint32) int {
	if typ == gpu.GL_UNSIGNED_SHORT_5_6_5 || typ == gpu.GL_UNSIGNED_SHORT_4_4_4_4 || typ == gpu.GL_UNSIGNED_SHORT_5_5_5_1 {
		return w * h * 2
	}
	comps := 4
	switch fmtv {
	case gpu.GL_ALPHA, gpu.GL_LUMINANCE, gpu.GL_RED, gpu.GL_DEPTH_COMPONENT:
		comps = 1
	case gpu.GL_LUMINANCE_ALPHA, gpu.GL_RG:
		comps = 2
	case gpu.GL_RGB:
		comps = 3
	case gpu.GL_RGBA:
		comps = 4
	}
	bpc := 1
	switch typ {
	case gpu.GL_HALF_FLOAT, gpu.GL_UNSIGNED_SHORT, gpu.GL_SHORT:
		bpc = 2
	case gpu.GL_FLOAT, gpu.GL_UNSIGNED_INT, gpu.GL_INT:
		bpc = 4
	}
	return w * h * comps * bpc
}

// ==================== libandroid.so (ANativeWindow, AAssetManager, AInputQueue, AChoreographer, AConfiguration) ====================

func (r *Runtime) registerAndroidNDK() {
	g := r.gfx

	// ANativeWindow
	r.regSym("ANativeWindow_fromSurface", func(c *arm64.CPU) error { c.X[0] = g.windowAddr; return nil })
	r.regSym("ANativeWindow_acquire", func(c *arm64.CPU) error { return nil })
	r.regSym("ANativeWindow_release", func(c *arm64.CPU) error { return nil })
	r.regSym("ANativeWindow_getWidth", func(c *arm64.CPU) error { c.X[0] = uint64(r.Env.SurfaceWidth); return nil })
	r.regSym("ANativeWindow_getHeight", func(c *arm64.CPU) error { c.X[0] = uint64(r.Env.SurfaceHeight); return nil })
	r.regSym("ANativeWindow_getFormat", func(c *arm64.CPU) error { c.X[0] = 1; return nil }) // WINDOW_FORMAT_RGBA_8888
	r.regSym("ANativeWindow_setBuffersGeometry", func(c *arm64.CPU) error {
		w, h := r.argI32(c, 1), r.argI32(c, 2)
		if w > 0 && h > 0 {
			r.Env.SurfaceWidth = w
			r.Env.SurfaceHeight = h
			r.Env.GLES.Resize(w, h)
		}
		c.X[0] = 0
		return nil
	})
	r.regSym("ANativeWindow_lock", func(c *arm64.CPU) error {
		outBufPtr := c.X[1]
		w, h := r.Env.SurfaceWidth, r.Env.SurfaceHeight
		if g.winLockBuf == 0 || g.winLockW != w || g.winLockH != h {
			g.winLockBuf = r.Mem.Calloc(1, uint64(w*h*4))
			g.winLockW, g.winLockH = w, h
		}
		if outBufPtr != 0 {
			// struct ANativeWindow_Buffer { int32 width, height, stride, format; void* bits; uint32 reserved[6]; }
			r.Mem.Write32(outBufPtr+0, uint32(w))
			r.Mem.Write32(outBufPtr+4, uint32(h))
			r.Mem.Write32(outBufPtr+8, uint32(w))
			r.Mem.Write32(outBufPtr+12, 1) // RGBA_8888
			r.Mem.Write64(outBufPtr+16, g.winLockBuf)
		}
		c.X[0] = 0
		return nil
	})
	r.regSym("ANativeWindow_unlockAndPost", func(c *arm64.CPU) error {
		if g.winLockBuf != 0 && g.winLockW > 0 && g.winLockH > 0 {
			px := r.Mem.ReadBytes(g.winLockBuf, uint64(g.winLockW*g.winLockH*4))
			r.Env.GLES.BlitRGBA(g.winLockW, g.winLockH, px)
		}
		c.X[0] = 0
		return nil
	})

	// AAssetManager & AAsset (reads directly from APK assets/)
	r.regSym("AAssetManager_fromJava", func(c *arm64.CPU) error { c.X[0] = 0x54000001; return nil })
	r.regSym("AAssetManager_open", func(c *arm64.CPU) error {
		rel := strings.TrimPrefix(r.Mem.ReadCString(c.X[1]), "/")
		data, ok := r.Env.ReadAPKEntry("assets/" + rel)
		if !ok {
			data, ok = r.Env.ReadAPKEntry(rel)
		}
		if !ok {
			c.X[0] = 0
			return nil
		}
		g.mu.Lock()
		h := g.nextHandle
		g.nextHandle++
		g.assets[h] = &ndkAsset{data: data}
		g.mu.Unlock()
		c.X[0] = h
		return nil
	})
	r.regSym("AAssetManager_openDir", func(c *arm64.CPU) error {
		dir := strings.Trim(r.Mem.ReadCString(c.X[1]), "/")
		prefix := "assets/"
		if dir != "" {
			prefix += dir + "/"
		}
		seen := make(map[string]bool)
		var names []string
		r.Env.ForEachAPKEntryName(func(k string) {
			if strings.HasPrefix(k, prefix) {
				rest := strings.TrimPrefix(k, prefix)
				if slash := strings.IndexByte(rest, '/'); slash < 0 && rest != "" && !seen[rest] {
					seen[rest] = true
					names = append(names, rest)
				}
			}
		})
		sort.Strings(names)
		g.mu.Lock()
		h := g.nextHandle
		g.nextHandle++
		g.assetDirs[h] = &ndkAssetDir{names: names}
		g.mu.Unlock()
		c.X[0] = h
		return nil
	})
	r.regSym("AAssetDir_getNextFileName", func(c *arm64.CPU) error {
		g.mu.Lock()
		d := g.assetDirs[c.X[0]]
		var nm string
		if d != nil && d.idx < len(d.names) {
			nm = d.names[d.idx]
			d.idx++
		}
		g.mu.Unlock()
		if nm == "" {
			c.X[0] = 0
		} else {
			c.X[0] = r.allocCStringCached(nm)
		}
		return nil
	})
	r.regSym("AAssetDir_rewind", func(c *arm64.CPU) error {
		g.mu.Lock()
		if d := g.assetDirs[c.X[0]]; d != nil {
			d.idx = 0
		}
		g.mu.Unlock()
		return nil
	})
	r.regSym("AAssetDir_close", func(c *arm64.CPU) error {
		g.mu.Lock()
		delete(g.assetDirs, c.X[0])
		g.mu.Unlock()
		return nil
	})
	r.regSym("AAsset_read", func(c *arm64.CPU) error {
		g.mu.Lock()
		a := g.assets[c.X[0]]
		g.mu.Unlock()
		if a == nil {
			c.X[0] = ^uint64(0)
			return nil
		}
		cnt := int64(c.X[2])
		rem := int64(len(a.data)) - a.pos
		if cnt > rem {
			cnt = rem
		}
		if cnt > 0 && c.X[1] != 0 {
			_ = r.Mem.WriteBytes(c.X[1], a.data[a.pos:a.pos+cnt])
			a.pos += cnt
		}
		c.X[0] = uint64(cnt)
		return nil
	})
	seekAsset := func(c *arm64.CPU) error {
		g.mu.Lock()
		a := g.assets[c.X[0]]
		g.mu.Unlock()
		if a == nil {
			c.X[0] = ^uint64(0)
			return nil
		}
		off := int64(c.X[1])
		whence := int32(c.X[2])
		var np int64
		switch whence {
		case 0:
			np = off
		case 1:
			np = a.pos + off
		case 2:
			np = int64(len(a.data)) + off
		}
		if np < 0 {
			np = 0
		}
		if np > int64(len(a.data)) {
			np = int64(len(a.data))
		}
		a.pos = np
		c.X[0] = uint64(np)
		return nil
	}
	r.regSym("AAsset_seek", seekAsset)
	r.regSym("AAsset_seek64", seekAsset)
	getLen := func(c *arm64.CPU) error {
		g.mu.Lock()
		a := g.assets[c.X[0]]
		g.mu.Unlock()
		if a == nil {
			c.X[0] = 0
		} else {
			c.X[0] = uint64(len(a.data))
		}
		return nil
	}
	r.regSym("AAsset_getLength", getLen)
	r.regSym("AAsset_getLength64", getLen)
	getRem := func(c *arm64.CPU) error {
		g.mu.Lock()
		a := g.assets[c.X[0]]
		g.mu.Unlock()
		if a == nil {
			c.X[0] = 0
		} else {
			c.X[0] = uint64(int64(len(a.data)) - a.pos)
		}
		return nil
	}
	r.regSym("AAsset_getRemainingLength", getRem)
	r.regSym("AAsset_getRemainingLength64", getRem)
	r.regSym("AAsset_getBuffer", func(c *arm64.CPU) error {
		g.mu.Lock()
		a := g.assets[c.X[0]]
		g.mu.Unlock()
		if a == nil {
			c.X[0] = 0
			return nil
		}
		if a.bufAddr == 0 && len(a.data) > 0 {
			a.bufAddr = r.Mem.Calloc(1, uint64(len(a.data)+1))
			_ = r.Mem.WriteBytes(a.bufAddr, a.data)
		}
		c.X[0] = a.bufAddr
		return nil
	})
	r.regSym("AAsset_close", func(c *arm64.CPU) error {
		g.mu.Lock()
		delete(g.assets, c.X[0])
		g.mu.Unlock()
		return nil
	})

	// AInputQueue & AInputEvent / AMotionEvent / AKeyEvent
	r.regSym("AInputQueue_attachLooper", func(c *arm64.CPU) error {
		looper := c.X[1]
		ident := int32(c.X[2])
		cb := c.X[3]
		data := c.X[4]
		r.looperMu.Lock()
		r.looperFds[g.inputPipeR] = looperWatch{looper: looper, fd: g.inputPipeR, ident: ident, events: 1, cb: cb, data: data}
		r.looperMu.Unlock()
		return nil
	})
	r.regSym("AInputQueue_detachLooper", func(c *arm64.CPU) error {
		r.looperMu.Lock()
		delete(r.looperFds, g.inputPipeR)
		r.looperMu.Unlock()
		return nil
	})
	r.regSym("AInputQueue_hasEvents", func(c *arm64.CPU) error {
		g.mu.Lock()
		has := len(g.inputEvents) > 0
		g.mu.Unlock()
		c.X[0] = boolU64(has)
		return nil
	})
	r.regSym("AInputQueue_getEvent", func(c *arm64.CPU) error {
		g.mu.Lock()
		if len(g.inputEvents) == 0 {
			g.mu.Unlock()
			c.X[0] = ^uint64(10) // -11 (EAGAIN)
			return nil
		}
		ev := g.inputEvents[0]
		g.inputEvents = g.inputEvents[1:]
		h := g.nextHandle
		g.nextHandle++
		g.eventAddrs[h] = ev
		g.mu.Unlock()

		// Drain wake byte from inputPipeR
		r.fdMu.Lock()
		pR := r.fds[g.inputPipeR]
		r.fdMu.Unlock()
		if pR != nil {
			pR.mu.Lock()
			if len(pR.Buf) > 0 {
				pR.Buf = pR.Buf[1:]
			}
			pR.mu.Unlock()
		}
		if c.X[1] != 0 {
			r.Mem.Write64(c.X[1], h)
		}
		c.X[0] = 0
		return nil
	})
	r.regSym("AInputQueue_preDispatchEvent", func(c *arm64.CPU) error { c.X[0] = 0; return nil })
	r.regSym("AInputQueue_finishEvent", func(c *arm64.CPU) error {
		g.mu.Lock()
		delete(g.eventAddrs, c.X[1])
		g.mu.Unlock()
		return nil
	})
	getEv := func(h uint64) *ndkInputEvent {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.eventAddrs[h]
	}
	r.regSym("AInputEvent_getType", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.X[0] = uint64(ev.typ)
		} else {
			c.X[0] = 0
		}
		return nil
	})
	r.regLeaf("AInputEvent_getSource", func(c *arm64.CPU) error {
		ev := getEv(c.X[0])
		c.X[0] = 0
		if ev != nil {
			if ev.typ == 1 {
				c.X[0] = 0x101 // AINPUT_SOURCE_KEYBOARD
			} else {
				c.X[0] = 0x1002 // AINPUT_SOURCE_TOUCHSCREEN
			}
		}
		return nil
	})
	r.regSym("AMotionEvent_getAction", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.X[0] = uint64(ev.action)
		}
		return nil
	})
	r.regSym("AMotionEvent_getPointerCount", func(c *arm64.CPU) error { c.X[0] = 1; return nil })
	r.regSym("AMotionEvent_getPointerId", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.X[0] = uint64(ev.pointerID)
		}
		return nil
	})
	r.regSym("AMotionEvent_getX", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.SetS(0, ev.x)
		}
		return nil
	})
	r.regSym("AMotionEvent_getY", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.SetS(0, ev.y)
		}
		return nil
	})
	r.regSym("AMotionEvent_getRawX", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.SetS(0, ev.x)
		}
		return nil
	})
	r.regSym("AMotionEvent_getRawY", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.SetS(0, ev.y)
		}
		return nil
	})
	r.regSym("AMotionEvent_getEventTime", func(c *arm64.CPU) error {
		if ev := getEv(c.X[0]); ev != nil {
			c.X[0] = uint64(ev.eventTime)
		}
		return nil
	})
	keyValue := func(name string, read func(*ndkInputEvent) uint64) {
		r.regLeaf(name, func(c *arm64.CPU) error {
			ev := getEv(c.X[0])
			c.X[0] = 0
			if ev != nil && ev.typ == 1 {
				c.X[0] = read(ev)
			}
			return nil
		})
	}
	keyValue("AKeyEvent_getAction", func(ev *ndkInputEvent) uint64 { return uint64(ev.action) })
	keyValue("AKeyEvent_getKeyCode", func(ev *ndkInputEvent) uint64 { return uint64(ev.keyCode) })
	keyValue("AKeyEvent_getMetaState", func(ev *ndkInputEvent) uint64 { return uint64(ev.metaState) })
	keyValue("AKeyEvent_getRepeatCount", func(ev *ndkInputEvent) uint64 { return uint64(ev.repeatCount) })
	keyValue("AKeyEvent_getEventTime", func(ev *ndkInputEvent) uint64 { return uint64(ev.eventTime) })

	// AChoreographer
	r.regSym("AChoreographer_getInstance", func(c *arm64.CPU) error { c.X[0] = 0x54000010; return nil })
	postChoreo := func(c *arm64.CPU) error {
		g.mu.Lock()
		g.choreoCbs = append(g.choreoCbs, choreoCallback{fn: c.X[1], data: c.X[2]})
		g.mu.Unlock()
		if r.Env.OnNeedVSync != nil {
			r.Env.OnNeedVSync()
		}
		return nil
	}
	r.regSym("AChoreographer_postFrameCallback", postChoreo)
	r.regSym("AChoreographer_postFrameCallback64", postChoreo)
	r.regSym("AChoreographer_postFrameCallbackDelayed", postChoreo)
	r.regSym("AChoreographer_postFrameCallbackDelayed64", postChoreo)

	// AConfiguration
	r.regSym("AConfiguration_new", func(c *arm64.CPU) error { c.X[0] = r.Mem.Calloc(1, 32); return nil })
	r.regSym("AConfiguration_delete", func(c *arm64.CPU) error { return nil })
	r.regSym("AConfiguration_fromAssetManager", func(c *arm64.CPU) error { return nil })
	r.regSym("AConfiguration_copy", func(c *arm64.CPU) error { return nil })
	r.regSym("AConfiguration_getLanguage", func(c *arm64.CPU) error {
		if c.X[1] != 0 {
			_ = r.Mem.WriteBytes(c.X[1], []byte{'e', 'n'})
		}
		return nil
	})
	r.regSym("AConfiguration_getCountry", func(c *arm64.CPU) error {
		if c.X[1] != 0 {
			_ = r.Mem.WriteBytes(c.X[1], []byte{'U', 'S'})
		}
		return nil
	})
	r.regSym("AConfiguration_getDensity", func(c *arm64.CPU) error { c.X[0] = 320; return nil })
	r.regSym("AConfiguration_getOrientation", func(c *arm64.CPU) error { c.X[0] = 1; return nil }) // PORTRAIT
	r.regSym("AConfiguration_getSdkVersion", func(c *arm64.CPU) error { c.X[0] = 34; return nil })
	r.regSym("AConfiguration_getScreenWidthDp", func(c *arm64.CPU) error { c.X[0] = 390; return nil })
	r.regSym("AConfiguration_getScreenHeightDp", func(c *arm64.CPU) error { c.X[0] = 734; return nil })
}

// ==================== libOpenSLES.so (PCM Game Audio) ====================

func (r *Runtime) registerOpenSLES() {
	regTramp := func(name string, fn TrapFunc) uint64 {
		r.regSym(name, fn)
		return r.symTramp[name]
	}
	// Minimal OpenSL ES COM vtable so native games using OpenSL ES BufferQueue play real PCM audio!
	slOK := func(c *arm64.CPU) error { c.X[0] = 0; return nil }
	okTramp := regTramp("_sl_ok", slOK)

	var bqCallback uint64
	var bqCtx uint64
	var slSampleRate = 44100
	var slChannels = 2

	// Build SLAndroidSimpleBufferQueueItf vtable:
	// [0] Enqueue, [1] Clear, [2] GetState, [3] RegisterCallback
	bqVtbl := r.Mem.Calloc(1, 8*8)
	bqObj := r.Mem.Calloc(1, 8)
	r.Mem.Write64(bqObj, bqVtbl)
	enqTramp := regTramp("_sl_bq_enqueue", func(c *arm64.CPU) error {
		bufPtr := c.X[1]
		sz := int(c.X[2])
		if bufPtr != 0 && sz >= 2 {
			raw := r.Mem.ReadBytes(bufPtr, uint64(sz))
			n := len(raw) / 2
			pcm := make([]int16, n)
			for i := 0; i < n; i++ {
				pcm[i] = int16(binary.LittleEndian.Uint16(raw[i*2 : i*2+2]))
			}
			r.Env.Audio.WritePCM16(slSampleRate, slChannels, pcm)
		}
		c.X[0] = 0
		return nil
	})
	regCbTramp := regTramp("_sl_bq_regcb", func(c *arm64.CPU) error {
		bqCallback = c.X[1]
		bqCtx = c.X[2]
		_ = bqCallback
		_ = bqCtx
		c.X[0] = 0
		return nil
	})
	r.Mem.Write64(bqVtbl+0, enqTramp)
	r.Mem.Write64(bqVtbl+8, okTramp)
	r.Mem.Write64(bqVtbl+16, okTramp)
	r.Mem.Write64(bqVtbl+24, regCbTramp)

	// Build SLObjectItf / SLEngineItf / SLPlayItf stub vtables (all slots default to SL_RESULT_SUCCESS)
	mkStubObj := func(slots int) (uint64, uint64) {
		vt := r.Mem.Calloc(1, uint64(slots*8))
		for i := 0; i < slots; i++ {
			r.Mem.Write64(vt+uint64(i)*8, okTramp)
		}
		obj := r.Mem.Calloc(1, 8)
		r.Mem.Write64(obj, vt)
		return obj, vt
	}
	playObj, _ := mkStubObj(16)
	engItfObj, engItfVt := mkStubObj(24)
	outMixObj, _ := mkStubObj(12)
	playerObj, playerVt := mkStubObj(12)
	engObj, engVt := mkStubObj(12)

	// SLObjectItf::GetInterface (slot 3) returns the appropriate interface object!
	getIfTramp := regTramp("_sl_get_interface", func(c *arm64.CPU) error {
		self := c.X[0]
		outPtr := c.X[2]
		if outPtr != 0 {
			switch self {
			case engObj:
				r.Mem.Write64(outPtr, engItfObj)
			case playerObj:
				// Check IID pointer or default to bqObj / playObj
				iid := c.X[1]
				if iid == r.symTramp["SL_IID_ANDROIDSIMPLEBUFFERQUEUE"] || iid == r.symTramp["SL_IID_BUFFERQUEUE"] {
					r.Mem.Write64(outPtr, bqObj)
				} else {
					r.Mem.Write64(outPtr, playObj)
				}
			default:
				r.Mem.Write64(outPtr, playObj)
			}
		}
		c.X[0] = 0
		return nil
	})
	r.Mem.Write64(engVt+24, getIfTramp)
	r.Mem.Write64(playerVt+24, getIfTramp)

	// SLEngineItf::CreateAudioPlayer (slot 2) & CreateOutputMix (slot 4)
	r.Mem.Write64(engItfVt+16, regTramp("_sl_create_player", func(c *arm64.CPU) error {
		if c.X[1] != 0 {
			r.Mem.Write64(c.X[1], playerObj)
		}
		c.X[0] = 0
		return nil
	}))
	r.Mem.Write64(engItfVt+32, regTramp("_sl_create_outmix", func(c *arm64.CPU) error {
		if c.X[1] != 0 {
			r.Mem.Write64(c.X[1], outMixObj)
		}
		c.X[0] = 0
		return nil
	}))

	// Export SL_IID_* global symbols
	for _, iidName := range []string{"SL_IID_ENGINE", "SL_IID_PLAY", "SL_IID_BUFFERQUEUE", "SL_IID_ANDROIDSIMPLEBUFFERQUEUE", "SL_IID_VOLUME", "SL_IID_OUTPUTMIX"} {
		va := r.Mem.Calloc(1, 16)
		r.mu.Lock()
		r.symTramp[iidName] = va
		r.ExportSyms[iidName] = va
		r.mu.Unlock()
	}

	r.regSym("slCreateEngine", func(c *arm64.CPU) error {
		if c.X[0] != 0 {
			r.Mem.Write64(c.X[0], engObj)
		}
		c.X[0] = 0
		return nil
	})
}
