package rt

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

// Shared NIO typed buffer backing for ByteBuffer / FloatBuffer / ShortBuffer / IntBuffer
type nioTypedBuf struct {
	raw     []byte // underlying byte slice (shared across asFloatBuffer/asShortBuffer/asIntBuffer!)
	pos     int    // element index
	lim     int    // element limit
	cap     int    // element capacity
	elemSz  int    // 1, 2, or 4 bytes per element
	little  bool
	direct  bool       // true for direct / JNI-backed buffers
	byteArr *vm.Object // optional Java [B backing array
}

// bindDirectArray wraps a JNI NewDirectByteBuffer Data slice ([]byte) into a
// nioTypedBuf so all standard ByteBuffer/Buffer natives work on it.
func bindDirectArray(o *vm.Object) *nioTypedBuf {
	if o == nil {
		return nil
	}
	if tb, ok := o.Data.(*nioTypedBuf); ok && tb != nil {
		return tb
	}
	if raw, ok := o.Data.([]byte); ok && raw != nil {
		limit := len(raw)
		if capField := int(o.GetField("_cap").Long()); capField > 0 && capField <= len(raw) {
			limit = capField
		}
		tb := &nioTypedBuf{raw: raw, lim: limit, cap: len(raw), elemSz: 1, direct: true}
		o.Data = tb
		return tb
	}
	return nil
}

func (b *nioTypedBuf) remainingBytes() []byte {
	if b == nil || len(b.raw) == 0 {
		return nil
	}
	start := b.pos * b.elemSz
	end := b.lim * b.elemSz
	if start < 0 {
		start = 0
	}
	if end > len(b.raw) {
		end = len(b.raw)
	}
	if start >= end {
		return nil
	}
	return b.raw[start:end]
}

func extractNIOBytes(o *vm.Object) []byte {
	if o == nil {
		return nil
	}
	if tb, ok := o.Data.(*nioTypedBuf); ok && tb != nil {
		return tb.remainingBytes()
	}
	// Fallback: check byte array field/accessor on ByteBuffer created in jdk_util_io.go
	if arr := o.GetField("_arr").Ref; arr != nil && len(arr.Bytes()) > 0 {
		return arr.Bytes()
	}
	return nil
}

type paintState struct {
	Color       uint32
	Style       int32 // 0=FILL, 1=STROKE, 2=FILL_AND_STROKE
	StrokeWidth float32
	TextSize    float32
	TextAlign   uint8 // 0=LEFT, 1=CENTER, 2=RIGHT
	Bold        bool
	Alpha       uint8
	Filter      *vm.Object
	Flags       int32
	Cap, Join   uint8
	Miter       float32 // 0 = the platform default
}

type bitmapData struct {
	W, H  int32
	RGBA  []byte
	GPUID uint32
}

type pathData struct {
	Verbs         []gpu.PathVerb
	fillType      uint8
	canonicalFill bool // Non-overlapping contours oriented for Canvas2D winding fill.
}

type motionEventData struct {
	Action    int32
	PointerID int32
	X, Y      float32
	EventTime int64
	DownTime  int64
	MetaState int32
}

type javaMemReader struct {
	bufs map[uint64][]byte
}

func (m *javaMemReader) ReadBytes(addr uint64, n int) ([]byte, error) {
	if b, ok := m.bufs[addr]; ok {
		if n <= len(b) {
			return b[:n], nil
		}
		return b, nil
	}
	return nil, nil
}

func isSubclassDesc(cls *vm.Class, want string) bool {
	for c := cls; c != nil; c = c.Super {
		if c.Descriptor == want {
			return true
		}
	}
	return false
}

func (e *Env) trackGraphicView(view *vm.Object) {
	if view == nil || view.Class == nil {
		return
	}
	// Check if view overrides View.onDraw(Canvas)
	if m := e.VM.LookupVirtual(view.Class, "onDraw", "(Landroid/graphics/Canvas;)V"); m != nil && m.Code != nil {
		e.ActiveCustomView = view
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
	}
	if isSubclassDesc(view.Class, "Landroid/opengl/GLSurfaceView;") {
		e.ActiveGLView = view
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
	}
	if isSubclassDesc(view.Class, "Landroid/view/SurfaceView;") {
		e.ActiveSurfaceView = view
	}
}

// NotifySurfaceReady kicks initial GLSurfaceView / custom View onDraw after Activity.onResume.
func (e *Env) NotifySurfaceReady() {
	if e.ActiveGLRenderer != nil && !e.GLSurfaceReady {
		e.GLSurfaceReady = true
		cfg := e.VM.NewObject("Ljavax/microedition/khronos/egl/EGLConfig;")
		gl10 := e.VM.NewObject("Ljavax/microedition/khronos/opengles/GL10;")
		_, _ = e.VM.CallVirtual(e.ActiveGLRenderer, "onSurfaceCreated",
			"(Ljavax/microedition/khronos/opengles/GL10;Ljavax/microedition/khronos/egl/EGLConfig;)V",
			vm.RefVal(gl10), vm.RefVal(cfg))
		_, _ = e.VM.CallVirtual(e.ActiveGLRenderer, "onSurfaceChanged",
			"(Ljavax/microedition/khronos/opengles/GL10;II)V",
			vm.RefVal(gl10), vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight))
		_, _ = e.VM.CallVirtual(e.ActiveGLRenderer, "onDrawFrame",
			"(Ljavax/microedition/khronos/opengles/GL10;)V", vm.RefVal(gl10))
		e.GLES.SwapBuffers()
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
	}
	if e.ActiveCustomView != nil {
		e.drawCustomView(e.ActiveCustomView)
	}
}

func (e *Env) drawCustomView(view *vm.Object) {
	if view == nil {
		return
	}
	e.Canvas2D.Resize(e.SurfaceWidth, e.SurfaceHeight)
	canvas := e.VM.NewObjectWithData("Landroid/graphics/Canvas;", e.Canvas2D)
	if _, exc := e.VM.CallVirtual(view, "onDraw", "(Landroid/graphics/Canvas;)V", vm.RefVal(canvas)); exc != nil {
		e.VM.Log("[canvas] onDraw exc: %s", e.VM.FormatException(exc))
	}
	e.Canvas2D.Present()
}

// TickVSync advances one 60/120Hz animation frame across Choreographer, GLSurfaceView,
// custom Canvas Views, and native AChoreographer/NativeActivity hooks.
func (e *Env) TickVSync(tsMs float64) {
	// 1. Fire native AChoreographer / NativeActivity frame hooks
	if e.NativeVSyncHook != nil {
		e.NativeVSyncHook(tsMs)
	}

	e.VM.LockGIL()
	defer e.VM.UnlockGIL()

	start := time.Now()
	frame := e.beginWindowFrame()
	if len(e.animationTasks) > 0 {
		e.runAnimationTasks(start)
	}
	e.computeScrollFrame()
	if len(e.propertyRuns) > 0 {
		e.tickProperties(start)
	}
	fired := e.runFrameCallbacks(start)
	if frame != nil {
		frame.animation = time.Since(start)
	}

	// 3. Drain main-thread Handler runnables (e.g. game loops using postDelayed)
	e.VM.DrainQueues(256)

	draw := e.ActiveGLRenderer != nil || e.ActiveCustomView != nil && e.ActiveCustomView.GetField("_dirty").Bool()
	if frame != nil {
		if e.NeedLayout {
			e.LayoutIfNeeded()
		}
		frame.drawStart = time.Now()
		defer func() {
			if e.finishWindowFrame(frame, start, draw || fired) {
				e.VM.DrainQueues(0)
			}
		}()
	}

	// 4. Drive GLSurfaceView.Renderer.onDrawFrame()
	if e.ActiveGLRenderer != nil {
		if !e.GLSurfaceReady {
			e.NotifySurfaceReady()
			return
		}
		gl10 := e.VM.NewObject("Ljavax/microedition/khronos/opengles/GL10;")
		if _, exc := e.VM.CallVirtual(e.ActiveGLRenderer, "onDrawFrame",
			"(Ljavax/microedition/khronos/opengles/GL10;)V", vm.RefVal(gl10)); exc != nil {
			e.VM.Log("[glsurface] onDrawFrame exc: %s", e.VM.FormatException(exc))
		}
		e.GLES.SwapBuffers()
	}

	// 5. Redraw custom View if invalidated
	if e.ActiveCustomView != nil && e.ActiveCustomView.GetField("_dirty").Bool() {
		e.ActiveCustomView.SetField("_dirty", vm.BoolVal(false))
		e.drawCustomView(e.ActiveCustomView)
	}
}

// DispatchTouch delivers a pointer event to native AInputQueue and Java View/Activity handlers.
func (e *Env) DispatchTouch(action, pointerID int32, x, y float32) {
	if e.NativeTouchHook != nil {
		e.NativeTouchHook(action, pointerID, x, y)
	}
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	me := e.VM.NewObjectWithData("Landroid/view/MotionEvent;", &motionEventData{
		Action:    action,
		PointerID: pointerID,
		X:         x,
		Y:         y,
		EventTime: time.Since(e.StartTime).Milliseconds(),
	})
	handled := false
	for _, target := range []*vm.Object{e.ActiveGLView, e.ActiveSurfaceView, e.ActiveCustomView} {
		if target == nil {
			continue
		}
		if l := target.GetField("_touchListener").Ref; l != nil {
			r, _ := e.VM.CallVirtual(l, "onTouch", "(Landroid/view/View;Landroid/view/MotionEvent;)Z", vm.RefVal(target), vm.RefVal(me))
			if r.Bool() {
				handled = true
				break
			}
		}
		r, _ := e.VM.CallVirtual(target, "onTouchEvent", "(Landroid/view/MotionEvent;)Z", vm.RefVal(me))
		if r.Bool() {
			handled = true
			break
		}
	}
	if !handled && e.TopAct != nil {
		_, _ = e.VM.CallVirtual(e.TopAct, "onTouchEvent", "(Landroid/view/MotionEvent;)Z", vm.RefVal(me))
	}
}

func (e *Env) RegisterAndroidGraphics() {
	v := e.VM
	e.registerNIOGameBuffers()
	e.registerJavaGLES()
	e.registerCanvas2DAndViews()
	e.registerInputAndAudio()

	// Ensure android.app.NativeActivity host class exists
	v.RegisterHostClass("Landroid/app/NativeActivity;", "Landroid/app/Activity;")
}

func (e *Env) registerNIOGameBuffers() {
	v := e.VM
	v.RegisterHostClass("Ljava/nio/DirectByteBuffer;", "Ljava/nio/ByteBuffer;")
	v.RegisterHostClass("Ljava/nio/FloatBuffer;", "Ljava/nio/Buffer;")
	v.RegisterHostClass("Ljava/nio/ShortBuffer;", "Ljava/nio/Buffer;")
	v.RegisterHostClass("Ljava/nio/IntBuffer;", "Ljava/nio/Buffer;")
	v.RegisterHostClass("Ljava/nio/LongBuffer;", "Ljava/nio/Buffer;")
	v.RegisterHostClass("Ljava/nio/DoubleBuffer;", "Ljava/nio/Buffer;")

	newDirect := func(n int) *vm.Object {
		if n < 0 {
			n = 0
		}
		var addr uint64
		var raw []byte
		if e.AllocGuestMem != nil {
			addr, raw = e.AllocGuestMem(n)
		} else {
			raw = make([]byte, n)
		}
		tb := &nioTypedBuf{raw: raw, lim: len(raw), cap: len(raw), elemSz: 1, little: false, direct: true}
		if len(raw) < n {
			tb.lim = len(raw)
			tb.cap = len(raw)
		} else if len(raw) > n {
			tb.raw = raw[:n]
			tb.lim = n
			tb.cap = n
		}
		obj := v.NewObjectWithData("Ljava/nio/DirectByteBuffer;", tb)
		obj.SetField("_addr", vm.LongVal(int64(addr)))
		obj.SetField("_cap", vm.LongVal(int64(tb.cap)))
		return obj
	}
	getBufRaw := func(o *vm.Object) (raw []byte, pos, lim, capN *int, little bool) {
		if o == nil {
			return nil, nil, nil, nil, false
		}
		if tb := bindDirectArray(o); tb != nil {
			return tb.raw, &tb.pos, &tb.lim, &tb.cap, tb.little
		}
		if bb, ok := o.Data.(*byteBuf); ok && bb != nil {
			var b []byte
			if bb.arr != nil {
				b = bb.arr.Bytes()
			}
			isLit := false
			if bb.order != nil {
				if s, ok2 := bb.order.Data.(string); ok2 && s == "LITTLE_ENDIAN" {
					isLit = true
				}
			}
			return b, &bb.pos, &bb.lim, &bb.cap, isLit
		}
		return nil, nil, nil, nil, false
	}

	v.RegisterNative("Ljava/nio/ByteBuffer;", "allocateDirect", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newDirect(int(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "order", "(Ljava/nio/ByteOrder;)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		isLit := false
		if args[0].Ref != nil {
			if s, ok2 := args[0].Ref.Data.(string); ok2 && s == "LITTLE_ENDIAN" {
				isLit = true
			}
		}
		if tb := bindDirectArray(self); tb != nil {
			tb.little = isLit
		} else if bb, ok := self.Data.(*byteBuf); ok && bb != nil {
			bb.order = args[0].Ref
		}
		return vm.RefVal(self), nil
	})
	isDirectBuf := func(o *vm.Object) bool {
		if o == nil {
			return false
		}
		if o.Class != nil && strings.Contains(o.Class.Descriptor, "DirectByteBuffer") {
			return true
		}
		if tb := bindDirectArray(o); tb != nil {
			return tb.direct
		}
		if o.Class != nil && strings.Contains(o.Class.Descriptor, "MappedByteBuffer") {
			return true
		}
		return false
	}
	regIsDirect := func(cls string) {
		v.RegisterNative(cls, "isDirect", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(isDirectBuf(self)), nil
		})
	}
	regIsDirect("Ljava/nio/Buffer;")
	regIsDirect("Ljava/nio/ByteBuffer;")
	regIsDirect("Ljava/nio/MappedByteBuffer;")
	v.RegisterNative("Ljava/nio/ByteBuffer;", "hasArray", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if bb, ok := self.Data.(*byteBuf); ok && bb != nil {
			return vm.BoolVal(bb.arr != nil), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "array", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if bb, ok := self.Data.(*byteBuf); ok && bb != nil {
			return vm.RefVal(bb.arr), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "order", "()Ljava/nio/ByteOrder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, _, _, _, lit := getBufRaw(self)
		if lit {
			return v.GetStaticField("Ljava/nio/ByteOrder;", "LITTLE_ENDIAN"), nil
		}
		return v.GetStaticField("Ljava/nio/ByteOrder;", "BIG_ENDIAN"), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "asFloatBuffer", "()Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw == nil {
			raw = make([]byte, 0)
		}
		sub := raw
		if pos != nil && lim != nil && *pos >= 0 && *lim <= len(raw) && *pos <= *lim {
			sub = raw[*pos:*lim]
		}
		cnt := len(sub) / 4
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/FloatBuffer;", &nioTypedBuf{
			raw: sub, lim: cnt, cap: cnt, elemSz: 4, little: lit,
		})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "asShortBuffer", "()Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw == nil {
			raw = make([]byte, 0)
		}
		sub := raw
		if pos != nil && lim != nil && *pos >= 0 && *lim <= len(raw) && *pos <= *lim {
			sub = raw[*pos:*lim]
		}
		cnt := len(sub) / 2
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ShortBuffer;", &nioTypedBuf{
			raw: sub, lim: cnt, cap: cnt, elemSz: 2, little: lit,
		})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "asIntBuffer", "()Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw == nil {
			raw = make([]byte, 0)
		}
		sub := raw
		if pos != nil && lim != nil && *pos >= 0 && *lim <= len(raw) && *pos <= *lim {
			sub = raw[*pos:*lim]
		}
		cnt := len(sub) / 4
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/IntBuffer;", &nioTypedBuf{
			raw: sub, lim: cnt, cap: cnt, elemSz: 4, little: lit,
		})), nil
	})

	// Common Buffer methods for both nioTypedBuf and byteBuf
	v.RegisterNative("Ljava/nio/Buffer;", "position", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, _, _, _ := getBufRaw(self); pos != nil {
			return vm.IntVal(int32(*pos)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "position", "(I)Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, _, _, _ := getBufRaw(self); pos != nil {
			*pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "limit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, lim, _, _ := getBufRaw(self); lim != nil {
			return vm.IntVal(int32(*lim)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "limit", "(I)Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, _, _ := getBufRaw(self); lim != nil {
			*lim = int(args[0].Int())
			if *pos > *lim {
				*pos = *lim
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "remaining", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, _, _ := getBufRaw(self); pos != nil && lim != nil {
			rem := *lim - *pos
			if rem < 0 {
				rem = 0
			}
			return vm.IntVal(int32(rem)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "hasRemaining", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, _, _ := getBufRaw(self); pos != nil && lim != nil {
			return vm.BoolVal(*pos < *lim), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "flip", "()Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, _, _ := getBufRaw(self); pos != nil && lim != nil {
			*lim = *pos
			*pos = 0
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "rewind", "()Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, _, _, _ := getBufRaw(self); pos != nil {
			*pos = 0
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "clear", "()Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, capN, _ := getBufRaw(self); pos != nil && lim != nil && capN != nil {
			*pos = 0
			*lim = *capN
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "capacity", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, _, capN, _ := getBufRaw(self); capN != nil {
			return vm.IntVal(int32(*capN)), nil
		}
		return vm.IntVal(0), nil
	})

	// FloatBuffer
	v.RegisterNative("Ljava/nio/FloatBuffer;", "allocate", "(I)Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/FloatBuffer;", &nioTypedBuf{raw: make([]byte, n*4), lim: n, cap: n, elemSz: 4, little: true})), nil
	})
	v.RegisterNative("Ljava/nio/FloatBuffer;", "wrap", "([F)Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		n := 0
		if arr != nil {
			n = arr.Len()
		}
		raw := make([]byte, n*4)
		for i := 0; i < n; i++ {
			binary.LittleEndian.PutUint32(raw[i*4:i*4+4], uint32(arr.Ints()[i]))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/FloatBuffer;", &nioTypedBuf{raw: raw, lim: n, cap: n, elemSz: 4, little: true})), nil
	})
	v.RegisterNative("Ljava/nio/FloatBuffer;", "put", "([F)Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim; i++ {
				binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:tb.pos*4+4], uint32(arr.Ints()[i]))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/FloatBuffer;", "put", "(F)Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		if tb != nil && tb.pos < tb.lim {
			binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:tb.pos*4+4], math.Float32bits(args[0].Float()))
			tb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/FloatBuffer;", "position", "(I)Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/FloatBuffer;", "position", "(I)Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/FloatBuffer;", "get", "([F)Ljava/nio/FloatBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim && (tb.pos+1)*4 <= len(tb.raw); i++ {
				var u uint32
				if tb.little {
					u = binary.LittleEndian.Uint32(tb.raw[tb.pos*4:])
				} else {
					u = binary.BigEndian.Uint32(tb.raw[tb.pos*4:])
				}
				arr.Ints()[i] = int64(int32(u))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	// LongBuffer
	v.RegisterNative("Ljava/nio/ByteBuffer;", "asLongBuffer", "()Ljava/nio/LongBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw == nil {
			raw = make([]byte, 0)
		}
		sub := raw
		if pos != nil && lim != nil && *pos >= 0 && *lim <= len(raw) && *pos <= *lim {
			sub = raw[*pos:*lim]
		}
		cnt := len(sub) / 8
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/LongBuffer;", &nioTypedBuf{raw: sub, lim: cnt, cap: cnt, elemSz: 8, little: lit})), nil
	})
	v.RegisterNative("Ljava/nio/LongBuffer;", "get", "([J)Ljava/nio/LongBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim && (tb.pos+1)*8 <= len(tb.raw); i++ {
				var u uint64
				if tb.little {
					u = binary.LittleEndian.Uint64(tb.raw[tb.pos*8:])
				} else {
					u = binary.BigEndian.Uint64(tb.raw[tb.pos*8:])
				}
				arr.Ints()[i] = int64(u)
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	// DoubleBuffer
	v.RegisterNative("Ljava/nio/ByteBuffer;", "asDoubleBuffer", "()Ljava/nio/DoubleBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw == nil {
			raw = make([]byte, 0)
		}
		sub := raw
		if pos != nil && lim != nil && *pos >= 0 && *lim <= len(raw) && *pos <= *lim {
			sub = raw[*pos:*lim]
		}
		cnt := len(sub) / 8
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/DoubleBuffer;", &nioTypedBuf{raw: sub, lim: cnt, cap: cnt, elemSz: 8, little: lit})), nil
	})
	v.RegisterNative("Ljava/nio/DoubleBuffer;", "get", "([D)Ljava/nio/DoubleBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim && (tb.pos+1)*8 <= len(tb.raw); i++ {
				var u uint64
				if tb.little {
					u = binary.LittleEndian.Uint64(tb.raw[tb.pos*8:])
				} else {
					u = binary.BigEndian.Uint64(tb.raw[tb.pos*8:])
				}
				arr.Ints()[i] = int64(u)
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})

	// ShortBuffer
	v.RegisterNative("Ljava/nio/ShortBuffer;", "put", "([S)Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim; i++ {
				binary.LittleEndian.PutUint16(tb.raw[tb.pos*2:tb.pos*2+2], uint16(arr.Ints()[i]))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "put", "([SII)Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		off := int(args[1].Int())
		n := int(args[2].Int())
		if tb != nil && arr != nil && off >= 0 {
			for i := 0; i < n && off+i < arr.Len() && tb.pos < tb.lim; i++ {
				binary.LittleEndian.PutUint16(tb.raw[tb.pos*2:tb.pos*2+2], uint16(arr.Ints()[off+i]))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "put", "(S)Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil && tb.pos < tb.lim {
			binary.LittleEndian.PutUint16(tb.raw[tb.pos*2:tb.pos*2+2], uint16(args[0].Int()))
			tb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "put", "(IS)Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil && idx >= 0 && idx*2+2 <= len(tb.raw) {
			binary.LittleEndian.PutUint16(tb.raw[idx*2:idx*2+2], uint16(args[1].Int()))
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "get", "(I)S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil && idx >= 0 && idx*2+2 <= len(tb.raw) {
			return vm.IntVal(int32(int16(binary.LittleEndian.Uint16(tb.raw[idx*2 : idx*2+2])))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "get", "([S)Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim && (tb.pos+1)*2 <= len(tb.raw); i++ {
				var u uint16
				if tb.little {
					u = binary.LittleEndian.Uint16(tb.raw[tb.pos*2:])
				} else {
					u = binary.BigEndian.Uint16(tb.raw[tb.pos*2:])
				}
				arr.Ints()[i] = int64(int16(u))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "position", "(I)Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ShortBuffer;", "position", "(I)Ljava/nio/ShortBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})

	// IntBuffer
	v.RegisterNative("Ljava/nio/IntBuffer;", "allocate", "(I)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			n = 0
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/IntBuffer;", &nioTypedBuf{raw: make([]byte, n*4), lim: n, cap: n, elemSz: 4, little: true})), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "put", "([I)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim; i++ {
				binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:tb.pos*4+4], uint32(arr.Ints()[i]))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "put", "(I)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		if tb != nil && tb.pos < tb.lim && (tb.pos+1)*4 <= len(tb.raw) {
			if tb.little {
				binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:], uint32(args[0].Int()))
			} else {
				binary.BigEndian.PutUint32(tb.raw[tb.pos*4:], uint32(args[0].Int()))
			}
			tb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "put", "(II)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		idx := int(args[0].Int())
		if tb != nil && idx >= 0 && (idx+1)*4 <= len(tb.raw) {
			if tb.little {
				binary.LittleEndian.PutUint32(tb.raw[idx*4:], uint32(args[1].Int()))
			} else {
				binary.BigEndian.PutUint32(tb.raw[idx*4:], uint32(args[1].Int()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "get", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		if tb != nil && tb.pos < tb.lim && (tb.pos+1)*4 <= len(tb.raw) {
			var u uint32
			if tb.little {
				u = binary.LittleEndian.Uint32(tb.raw[tb.pos*4:])
			} else {
				u = binary.BigEndian.Uint32(tb.raw[tb.pos*4:])
			}
			tb.pos++
			return vm.IntVal(int32(u)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "get", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		idx := int(args[0].Int())
		if tb != nil && idx >= 0 && (idx+1)*4 <= len(tb.raw) {
			if tb.little {
				return vm.IntVal(int32(binary.LittleEndian.Uint32(tb.raw[idx*4:]))), nil
			}
			return vm.IntVal(int32(binary.BigEndian.Uint32(tb.raw[idx*4:]))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "get", "([I)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tb, _ := self.Data.(*nioTypedBuf)
		arr := args[0].Ref
		if tb != nil && arr != nil {
			for i := 0; i < arr.Len() && tb.pos < tb.lim && (tb.pos+1)*4 <= len(tb.raw); i++ {
				var u uint32
				if tb.little {
					u = binary.LittleEndian.Uint32(tb.raw[tb.pos*4:])
				} else {
					u = binary.BigEndian.Uint32(tb.raw[tb.pos*4:])
				}
				arr.Ints()[i] = int64(int32(u))
				tb.pos++
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "position", "(I)Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "position", "(I)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/IntBuffer;", "limit", "(I)Ljava/nio/IntBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tb, ok := self.Data.(*nioTypedBuf); ok && tb != nil {
			tb.lim = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	// Unified ByteBuffer read/write/position/limit methods for both nioTypedBuf and byteBuf
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "()B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, _ := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos < *lim && *pos < len(raw) {
			b := int8(raw[*pos])
			*pos++
			return vm.IntVal(int32(b)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "(I)B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, _ := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx < len(raw) {
			return vm.IntVal(int32(int8(raw[idx]))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, _ := getBufRaw(self)
		dst := args[0].Ref
		if raw != nil && dst != nil && pos != nil && lim != nil && *pos <= *lim && *lim <= len(raw) {
			n := copy(dst.Bytes(), raw[*pos:*lim])
			*pos += n
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "([BII)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, _ := getBufRaw(self)
		dst := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if raw != nil && dst != nil && pos != nil && lim != nil && off >= 0 && ln >= 0 && off+ln <= len(dst.Bytes()) && *pos+ln <= *lim && *pos+ln <= len(raw) {
			copy(dst.Bytes()[off:off+ln], raw[*pos:*pos+ln])
			*pos += ln
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getChar", "()C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+2 <= *lim && *pos+2 <= len(raw) {
			var u uint16
			if lit {
				u = binary.LittleEndian.Uint16(raw[*pos:])
			} else {
				u = binary.BigEndian.Uint16(raw[*pos:])
			}
			*pos += 2
			return vm.IntVal(int32(u)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getChar", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+2 <= len(raw) {
			var u uint16
			if lit {
				u = binary.LittleEndian.Uint16(raw[idx:])
			} else {
				u = binary.BigEndian.Uint16(raw[idx:])
			}
			return vm.IntVal(int32(u)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putChar", "(C)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+2 <= *lim && *pos+2 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint16(raw[*pos:], uint16(args[0].Int()))
			} else {
				binary.BigEndian.PutUint16(raw[*pos:], uint16(args[0].Int()))
			}
			*pos += 2
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putChar", "(IC)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+2 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint16(raw[idx:], uint16(args[1].Int()))
			} else {
				binary.BigEndian.PutUint16(raw[idx:], uint16(args[1].Int()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getShort", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+2 <= *lim && *pos+2 <= len(raw) {
			var u uint16
			if lit {
				u = binary.LittleEndian.Uint16(raw[*pos:])
			} else {
				u = binary.BigEndian.Uint16(raw[*pos:])
			}
			*pos += 2
			return vm.IntVal(int32(int16(u))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getShort", "(I)S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+2 <= len(raw) {
			var u uint16
			if lit {
				u = binary.LittleEndian.Uint16(raw[idx:])
			} else {
				u = binary.BigEndian.Uint16(raw[idx:])
			}
			return vm.IntVal(int32(int16(u))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+4 <= *lim && *pos+4 <= len(raw) {
			var u uint32
			if lit {
				u = binary.LittleEndian.Uint32(raw[*pos:])
			} else {
				u = binary.BigEndian.Uint32(raw[*pos:])
			}
			*pos += 4
			return vm.IntVal(int32(u)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getInt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+4 <= len(raw) {
			var u uint32
			if lit {
				u = binary.LittleEndian.Uint32(raw[idx:])
			} else {
				u = binary.BigEndian.Uint32(raw[idx:])
			}
			return vm.IntVal(int32(u)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+8 <= *lim && *pos+8 <= len(raw) {
			var u uint64
			if lit {
				u = binary.LittleEndian.Uint64(raw[*pos:])
			} else {
				u = binary.BigEndian.Uint64(raw[*pos:])
			}
			*pos += 8
			return vm.LongVal(int64(u)), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getLong", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+8 <= len(raw) {
			var u uint64
			if lit {
				u = binary.LittleEndian.Uint64(raw[idx:])
			} else {
				u = binary.BigEndian.Uint64(raw[idx:])
			}
			return vm.LongVal(int64(u)), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getFloat", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+4 <= *lim && *pos+4 <= len(raw) {
			var u uint32
			if lit {
				u = binary.LittleEndian.Uint32(raw[*pos:])
			} else {
				u = binary.BigEndian.Uint32(raw[*pos:])
			}
			*pos += 4
			return vm.FloatVal(math.Float32frombits(u)), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getFloat", "(I)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+4 <= len(raw) {
			var u uint32
			if lit {
				u = binary.LittleEndian.Uint32(raw[idx:])
			} else {
				u = binary.BigEndian.Uint32(raw[idx:])
			}
			return vm.FloatVal(math.Float32frombits(u)), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getDouble", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+8 <= *lim && *pos+8 <= len(raw) {
			var u uint64
			if lit {
				u = binary.LittleEndian.Uint64(raw[*pos:])
			} else {
				u = binary.BigEndian.Uint64(raw[*pos:])
			}
			*pos += 8
			return vm.DoubleVal(math.Float64frombits(u)), nil
		}
		return vm.DoubleVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getDouble", "(I)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+8 <= len(raw) {
			var u uint64
			if lit {
				u = binary.LittleEndian.Uint64(raw[idx:])
			} else {
				u = binary.BigEndian.Uint64(raw[idx:])
			}
			return vm.DoubleVal(math.Float64frombits(u)), nil
		}
		return vm.DoubleVal(0), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "(B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, _ := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos < *lim && *pos < len(raw) {
			raw[*pos] = byte(args[0].Int())
			*pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "(IB)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, _ := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx < len(raw) {
			raw[idx] = byte(args[1].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, _ := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && args[0].Ref != nil && *pos <= *lim && *lim <= len(raw) {
			n := copy(raw[*pos:*lim], args[0].Ref.Bytes())
			*pos += n
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "([BII)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, _ := getBufRaw(self)
		src := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		if raw != nil && src != nil && pos != nil && lim != nil && off >= 0 && ln >= 0 && off+ln <= len(src.Bytes()) && *pos+ln <= *lim && *pos+ln <= len(raw) {
			copy(raw[*pos:*pos+ln], src.Bytes()[off:off+ln])
			*pos += ln
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putShort", "(S)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+2 <= *lim && *pos+2 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint16(raw[*pos:], uint16(args[0].Int()))
			} else {
				binary.BigEndian.PutUint16(raw[*pos:], uint16(args[0].Int()))
			}
			*pos += 2
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putShort", "(IS)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+2 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint16(raw[idx:], uint16(args[1].Int()))
			} else {
				binary.BigEndian.PutUint16(raw[idx:], uint16(args[1].Int()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putInt", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+4 <= *lim && *pos+4 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint32(raw[*pos:], uint32(args[0].Int()))
			} else {
				binary.BigEndian.PutUint32(raw[*pos:], uint32(args[0].Int()))
			}
			*pos += 4
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putInt", "(II)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+4 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint32(raw[idx:], uint32(args[1].Int()))
			} else {
				binary.BigEndian.PutUint32(raw[idx:], uint32(args[1].Int()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putLong", "(J)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+8 <= *lim && *pos+8 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint64(raw[*pos:], uint64(args[0].Long()))
			} else {
				binary.BigEndian.PutUint64(raw[*pos:], uint64(args[0].Long()))
			}
			*pos += 8
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putLong", "(IJ)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+8 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint64(raw[idx:], uint64(args[1].Long()))
			} else {
				binary.BigEndian.PutUint64(raw[idx:], uint64(args[1].Long()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putFloat", "(F)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+4 <= *lim && *pos+4 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint32(raw[*pos:], math.Float32bits(args[0].Float()))
			} else {
				binary.BigEndian.PutUint32(raw[*pos:], math.Float32bits(args[0].Float()))
			}
			*pos += 4
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putFloat", "(IF)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+4 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint32(raw[idx:], math.Float32bits(args[1].Float()))
			} else {
				binary.BigEndian.PutUint32(raw[idx:], math.Float32bits(args[1].Float()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putDouble", "(D)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		if raw != nil && pos != nil && lim != nil && *pos+8 <= *lim && *pos+8 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint64(raw[*pos:], math.Float64bits(args[0].Double()))
			} else {
				binary.BigEndian.PutUint64(raw[*pos:], math.Float64bits(args[0].Double()))
			}
			*pos += 8
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putDouble", "(ID)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _, _, _, lit := getBufRaw(self)
		idx := int(args[0].Int())
		if raw != nil && idx >= 0 && idx+8 <= len(raw) {
			if lit {
				binary.LittleEndian.PutUint64(raw[idx:], math.Float64bits(args[1].Double()))
			} else {
				binary.BigEndian.PutUint64(raw[idx:], math.Float64bits(args[1].Double()))
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "position", "(I)Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, _, _, _ := getBufRaw(self); pos != nil {
			*pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "position", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, _, _, _ := getBufRaw(self); pos != nil {
			*pos = int(args[0].Int())
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "limit", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, _, _ := getBufRaw(self); lim != nil {
			*lim = int(args[0].Int())
			if *pos > *lim {
				*pos = *lim
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "flip", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, _, _ := getBufRaw(self); pos != nil && lim != nil {
			*lim = *pos
			*pos = 0
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "rewind", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, _, _, _ := getBufRaw(self); pos != nil {
			*pos = 0
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "clear", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, pos, lim, capN, _ := getBufRaw(self); pos != nil && lim != nil && capN != nil {
			*pos = 0
			*lim = *capN
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "slice", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, _, lit := getBufRaw(self)
		var sub []byte
		if raw != nil && pos != nil && lim != nil && *pos >= 0 && *lim <= len(raw) && *pos <= *lim {
			sub = raw[*pos:*lim]
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &nioTypedBuf{raw: sub, lim: len(sub), cap: len(sub), elemSz: 1, little: lit})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "duplicate", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, pos, lim, capN, lit := getBufRaw(self)
		p, l, c := 0, len(raw), len(raw)
		if pos != nil {
			p = *pos
		}
		if lim != nil {
			l = *lim
		}
		if capN != nil {
			c = *capN
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &nioTypedBuf{raw: raw, pos: p, lim: l, cap: c, elemSz: 1, little: lit})), nil
	})
	bbRemainingSlice := func(o *vm.Object) ([]byte, bool) {
		if o == nil || o.Class == nil || !v.IsAssignableFrom(o.Class, v.ResolveClass("Ljava/nio/ByteBuffer;")) {
			return nil, false
		}
		raw, pos, lim, _, _ := getBufRaw(o)
		p, l := 0, len(raw)
		if pos != nil {
			p = *pos
		}
		if lim != nil {
			l = *lim
		}
		if p < 0 {
			p = 0
		}
		if l > len(raw) {
			l = len(raw)
		}
		if p > l {
			p = l
		}
		return raw[p:l], true
	}
	v.RegisterNative("Ljava/nio/ByteBuffer;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == args[0].Ref {
			return vm.BoolVal(true), nil
		}
		a, okA := bbRemainingSlice(self)
		b, okB := bbRemainingSlice(args[0].Ref)
		if !okA || !okB {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(bytes.Equal(a, b)), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, _ := bbRemainingSlice(self)
		h := int32(1)
		for _, c := range a {
			h = 31*h + int32(int8(c))
		}
		return vm.IntVal(h), nil
	})
	bbCompare := func(v *vm.VM, self *vm.Object, other *vm.Object) (vm.Val, *vm.Object) {
		if other == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/NullPointerException;", "ByteBuffer.compareTo(null)")
		}
		a, _ := bbRemainingSlice(self)
		b, okB := bbRemainingSlice(other)
		if !okB {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ClassCastException;", "not a ByteBuffer")
		}
		n := len(a)
		if len(b) < n {
			n = len(b)
		}
		for i := 0; i < n; i++ {
			if a[i] != b[i] {
				return vm.IntVal(int32(int8(a[i])) - int32(int8(b[i]))), nil
			}
		}
		return vm.IntVal(int32(len(a) - len(b))), nil
	}
	v.RegisterNative("Ljava/nio/ByteBuffer;", "compareTo", "(Ljava/nio/ByteBuffer;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return bbCompare(v, self, args[0].Ref)
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "compareTo", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return bbCompare(v, self, args[0].Ref)
	})
}

func (e *Env) registerJavaGLES() {
	v := e.VM
	v.RegisterHostClass("Ljavax/microedition/khronos/egl/EGLConfig;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/microedition/khronos/opengles/GL10;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/opengl/GLSurfaceView;", "Landroid/view/SurfaceView;")
	v.RegisterHostClass("Landroid/opengl/GLSurfaceView$Renderer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/opengl/GLES20;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/opengl/GLES30;", "Landroid/opengl/GLES20;")
	v.RegisterHostClass("Landroid/opengl/GLUtils;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/opengl/Matrix;", "Ljava/lang/Object;")

	// GLSurfaceView
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "<init>", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.ActiveGLView = self
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.ActiveGLView = self
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "setEGLContextClientVersion", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "setEGLConfigChooser", "(IIIIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "setPreserveEGLContextOnPause", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "setRenderMode", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "requestRender", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "onResume", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "onPause", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "queueEvent", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r := args[0].Ref; r != nil {
			v.PostMain(0, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/GLSurfaceView;", "setRenderer", "(Landroid/opengl/GLSurfaceView$Renderer;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.ActiveGLView = self
		e.ActiveGLRenderer = args[0].Ref
		e.GLSurfaceReady = false
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
		return vm.NullVal(), nil
	})

	// Synthetic client-array address map for Java Buffer pointers passed to glVertexAttribPointer / glDrawElements
	jMem := &javaMemReader{bufs: make(map[uint64][]byte)}
	nextJavaPtr := uint64(0x90000000)
	regJavaBuf := func(o *vm.Object) uint64 {
		b := extractNIOBytes(o)
		if len(b) == 0 {
			return 0
		}
		addr := nextJavaPtr
		nextJavaPtr += 0x10000
		jMem.bufs[addr] = b
		return addr
	}

	shaderTypes := make(map[uint32]uint32)

	// GLES20 / GLES30 static methods
	regGL := func(name, desc string, fn vm.NativeFunc) {
		v.RegisterNative("Landroid/opengl/GLES20;", name, desc, fn)
		v.RegisterNative("Landroid/opengl/GLES30;", name, desc, fn)
	}

	regGL("glViewport", "(IIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Viewport(a[0].Int(), a[1].Int(), a[2].Int(), a[3].Int())
		return vm.NullVal(), nil
	})
	regGL("glScissor", "(IIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Scissor(a[0].Int(), a[1].Int(), a[2].Int(), a[3].Int())
		return vm.NullVal(), nil
	})
	regGL("glClearColor", "(FFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.ClearColor(a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float())
		return vm.NullVal(), nil
	})
	regGL("glClearDepthf", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.ClearDepthf(a[0].Float())
		return vm.NullVal(), nil
	})
	regGL("glClear", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Clear(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glEnable", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Enable(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glDisable", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Disable(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glBlendFunc", "(II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.BlendFunc(uint32(a[0].Int()), uint32(a[1].Int()))
		return vm.NullVal(), nil
	})
	regGL("glBlendFuncSeparate", "(IIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.BlendFuncSeparate(uint32(a[0].Int()), uint32(a[1].Int()), uint32(a[2].Int()), uint32(a[3].Int()))
		return vm.NullVal(), nil
	})
	regGL("glDepthFunc", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DepthFunc(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glDepthMask", "(Z)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DepthMask(a[0].Bool())
		return vm.NullVal(), nil
	})
	regGL("glCullFace", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.CullFace(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glFrontFace", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.FrontFace(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	glIntParam := func(pname int32) int32 {
		switch pname {
		case 0x0D33: // GL_MAX_TEXTURE_SIZE
			return 4096
		case 0x8872, 0x8B4D, 0x8B4C: // GL_MAX_TEXTURE_IMAGE_UNITS / COMBINED / VERTEX
			return 16
		case 0x8869: // GL_MAX_VERTEX_ATTRIBS
			return 16
		case 0x8DFB: // GL_MAX_VERTEX_UNIFORM_VECTORS
			return 256
		case 0x8DFD: // GL_MAX_FRAGMENT_UNIFORM_VECTORS
			return 256
		case 0x8DFC: // GL_MAX_VARYING_VECTORS
			return 16
		case 0x84E8: // GL_MAX_RENDERBUFFER_SIZE
			return 4096
		case 0x851C: // GL_MAX_CUBE_MAP_TEXTURE_SIZE
			return 4096
		case 0x0D52, 0x0D53, 0x0D54, 0x0D55: // R/G/B/A bits
			return 8
		case 0x0D56: // GL_DEPTH_BITS
			return 24
		case 0x0D57: // GL_STENCIL_BITS
			return 8
		case 0x80A9: // GL_SAMPLES
			return 0
		default:
			return 1
		}
	}
	regGL("glGetIntegerv", "(ILjava/nio/IntBuffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		val := glIntParam(a[0].Int())
		if a[1].Ref != nil {
			if tb, ok := a[1].Ref.Data.(*nioTypedBuf); ok && tb != nil && (tb.pos+1)*4 <= len(tb.raw) {
				if tb.little {
					binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:], uint32(val))
				} else {
					binary.BigEndian.PutUint32(tb.raw[tb.pos*4:], uint32(val))
				}
			}
		}
		return vm.NullVal(), nil
	})
	regGL("glGetIntegerv", "(I[II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		val := glIntParam(a[0].Int())
		if arr := a[1].Ref; arr != nil {
			off := int(a[2].Int())
			if off >= 0 && off < len(arr.Ints()) {
				arr.Ints()[off] = int64(val)
			}
		}
		return vm.NullVal(), nil
	})
	regGL("glCreateShader", "(I)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		typ := uint32(a[0].Int())
		id := e.GLES.CreateShader(typ)
		shaderTypes[id] = typ
		return vm.IntVal(int32(id)), nil
	})
	regGL("glDeleteShader", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DeleteShader(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glShaderSource", "(ILjava/lang/String;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		id := uint32(a[0].Int())
		e.GLES.ShaderSource(id, v.GoString(a[1].Ref), shaderTypes[id])
		return vm.NullVal(), nil
	})
	regGL("glCompileShader", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.CompileShader(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glGetShaderiv", "(II[II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		res := e.GLES.GetShaderiv(uint32(a[0].Int()), uint32(a[1].Int()))
		if arr := a[2].Ref; arr != nil && int(a[3].Int()) < len(arr.Ints()) {
			arr.Ints()[a[3].Int()] = int64(res)
		}
		return vm.NullVal(), nil
	})
	regGL("glGetShaderiv", "(IILjava/nio/IntBuffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		res := e.GLES.GetShaderiv(uint32(a[0].Int()), uint32(a[1].Int()))
		if buf := a[2].Ref; buf != nil {
			if tb, ok := buf.Data.(*nioTypedBuf); ok && tb != nil && tb.pos*4+4 <= len(tb.raw) {
				binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:tb.pos*4+4], uint32(res))
			}
		}
		return vm.NullVal(), nil
	})
	regGL("glGetShaderInfoLog", "(I)Ljava/lang/String;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.GLES.GetShaderInfoLog(uint32(a[0].Int())))), nil
	})
	regGL("glCreateProgram", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(e.GLES.CreateProgram())), nil
	})
	regGL("glDeleteProgram", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DeleteProgram(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glAttachShader", "(II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.AttachShader(uint32(a[0].Int()), uint32(a[1].Int()))
		return vm.NullVal(), nil
	})
	regGL("glLinkProgram", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.LinkProgram(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glGetProgramiv", "(II[II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		res := e.GLES.GetProgramiv(uint32(a[0].Int()), uint32(a[1].Int()))
		if arr := a[2].Ref; arr != nil && int(a[3].Int()) < len(arr.Ints()) {
			arr.Ints()[a[3].Int()] = int64(res)
		}
		return vm.NullVal(), nil
	})
	regGL("glGetProgramiv", "(IILjava/nio/IntBuffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		res := e.GLES.GetProgramiv(uint32(a[0].Int()), uint32(a[1].Int()))
		if buf := a[2].Ref; buf != nil {
			if tb, ok := buf.Data.(*nioTypedBuf); ok && tb != nil && tb.pos*4+4 <= len(tb.raw) {
				binary.LittleEndian.PutUint32(tb.raw[tb.pos*4:tb.pos*4+4], uint32(res))
			}
		}
		return vm.NullVal(), nil
	})
	regGL("glUseProgram", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.UseProgram(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glBindAttribLocation", "(IILjava/lang/String;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.BindAttribLocation(uint32(a[0].Int()), uint32(a[1].Int()), v.GoString(a[2].Ref))
		return vm.NullVal(), nil
	})
	regGL("glGetAttribLocation", "(ILjava/lang/String;)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(e.GLES.GetAttribLocation(uint32(a[0].Int()), v.GoString(a[1].Ref))), nil
	})
	regGL("glGetUniformLocation", "(ILjava/lang/String;)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(e.GLES.GetUniformLocation(uint32(a[0].Int()), v.GoString(a[1].Ref))), nil
	})
	regGL("glGetActiveAttrib", "(III[II[II[II[BI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[3].Ref != nil && int(a[4].Int()) < len(a[3].Ref.Ints()) {
			a[3].Ref.Ints()[a[4].Int()] = 0
		}
		return vm.NullVal(), nil
	})
	regGL("glGetActiveUniform", "(III[II[II[II[BI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[3].Ref != nil && int(a[4].Int()) < len(a[3].Ref.Ints()) {
			a[3].Ref.Ints()[a[4].Int()] = 0
		}
		return vm.NullVal(), nil
	})
	regGL("glUniform1i", "(II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Uniform1i(a[0].Int(), a[1].Int())
		return vm.NullVal(), nil
	})
	regGL("glUniform1f", "(IF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Uniform1f(a[0].Int(), a[1].Float())
		return vm.NullVal(), nil
	})
	regGL("glUniform2f", "(IFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Uniform2f(a[0].Int(), a[1].Float(), a[2].Float())
		return vm.NullVal(), nil
	})
	regGL("glUniform3f", "(IFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Uniform3f(a[0].Int(), a[1].Float(), a[2].Float(), a[3].Float())
		return vm.NullVal(), nil
	})
	regGL("glUniform4f", "(IFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Uniform4f(a[0].Int(), a[1].Float(), a[2].Float(), a[3].Float(), a[4].Float())
		return vm.NullVal(), nil
	})
	floatArrBytes := func(arr *vm.Object, off, count int) []byte {
		if arr == nil || off < 0 || off+count > len(arr.Ints()) {
			return nil
		}
		raw := make([]byte, count*4)
		for i := 0; i < count; i++ {
			binary.LittleEndian.PutUint32(raw[i*4:i*4+4], uint32(arr.Ints()[off+i]))
		}
		return raw
	}
	regGL("glUniform4fv", "(II[FI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.UniformVecBytes(gpu.OpUniform4fv, a[0].Int(), floatArrBytes(a[2].Ref, int(a[3].Int()), int(a[1].Int())*4))
		return vm.NullVal(), nil
	})
	regGL("glUniformMatrix4fv", "(IIZ[FI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.UniformMatrixBytes(gpu.OpUniformMatrix4fv, a[0].Int(), a[2].Bool(), floatArrBytes(a[3].Ref, int(a[4].Int()), int(a[1].Int())*16))
		return vm.NullVal(), nil
	})
	regGL("glUniformMatrix3fv", "(IIZ[FI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.UniformMatrixBytes(gpu.OpUniformMatrix3fv, a[0].Int(), a[2].Bool(), floatArrBytes(a[3].Ref, int(a[4].Int()), int(a[1].Int())*9))
		return vm.NullVal(), nil
	})
	regGL("glGenBuffers", "(I[II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		n := int(a[0].Int())
		ids := e.GLES.GenBuffers(n)
		if arr := a[1].Ref; arr != nil {
			off := int(a[2].Int())
			for i := 0; i < n && off+i < len(arr.Ints()); i++ {
				arr.Ints()[off+i] = int64(ids[i])
			}
		}
		return vm.NullVal(), nil
	})
	regGL("glBindBuffer", "(II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.BindBuffer(uint32(a[0].Int()), uint32(a[1].Int()))
		return vm.NullVal(), nil
	})
	regGL("glBufferData", "(IILjava/nio/Buffer;I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.BufferData(uint32(a[0].Int()), int(a[1].Int()), extractNIOBytes(a[2].Ref), uint32(a[3].Int()))
		return vm.NullVal(), nil
	})
	regGL("glBufferSubData", "(IIILjava/nio/Buffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		data := extractNIOBytes(a[3].Ref)
		sz := int(a[2].Int())
		if sz < len(data) {
			data = data[:sz]
		}
		e.GLES.BufferSubData(uint32(a[0].Int()), int(a[1].Int()), data)
		return vm.NullVal(), nil
	})
	regGL("glEnableVertexAttribArray", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.EnableVertexAttribArray(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glDisableVertexAttribArray", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DisableVertexAttribArray(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glVertexAttribPointer", "(IIIZII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.VertexAttribPointer(uint32(a[0].Int()), a[1].Int(), uint32(a[2].Int()), a[3].Bool(), a[4].Int(), uint64(uint32(a[5].Int())))
		return vm.NullVal(), nil
	})
	regGL("glVertexAttribPointer", "(IIIZILjava/nio/Buffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		addr := regJavaBuf(a[5].Ref)
		e.GLES.VertexAttribPointer(uint32(a[0].Int()), a[1].Int(), uint32(a[2].Int()), a[3].Bool(), a[4].Int(), addr)
		return vm.NullVal(), nil
	})
	regGL("glDrawArrays", "(III)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DrawArrays(uint32(a[0].Int()), a[1].Int(), a[2].Int(), jMem)
		return vm.NullVal(), nil
	})
	regGL("glDrawElements", "(IIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.DrawElements(uint32(a[0].Int()), a[1].Int(), uint32(a[2].Int()), uint64(uint32(a[3].Int())), jMem)
		return vm.NullVal(), nil
	})
	regGL("glDrawElements", "(IIILjava/nio/Buffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		addr := regJavaBuf(a[3].Ref)
		e.GLES.DrawElements(uint32(a[0].Int()), a[1].Int(), uint32(a[2].Int()), addr, jMem)
		return vm.NullVal(), nil
	})
	regGL("glGenTextures", "(I[II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		n := int(a[0].Int())
		ids := e.GLES.GenTextures(n)
		if arr := a[1].Ref; arr != nil {
			off := int(a[2].Int())
			for i := 0; i < n && off+i < len(arr.Ints()); i++ {
				arr.Ints()[off+i] = int64(ids[i])
			}
		}
		return vm.NullVal(), nil
	})
	regGL("glActiveTexture", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.ActiveTexture(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glBindTexture", "(II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.BindTexture(uint32(a[0].Int()), uint32(a[1].Int()))
		return vm.NullVal(), nil
	})
	regGL("glTexParameteri", "(III)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.TexParameteri(uint32(a[0].Int()), uint32(a[1].Int()), a[2].Int())
		return vm.NullVal(), nil
	})
	regGL("glTexImage2D", "(IIIIIIIILjava/nio/Buffer;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.TexImage2D(uint32(a[0].Int()), a[1].Int(), uint32(a[2].Int()), a[3].Int(), a[4].Int(), a[5].Int(), uint32(a[6].Int()), uint32(a[7].Int()), extractNIOBytes(a[8].Ref))
		return vm.NullVal(), nil
	})
	regGL("glGenerateMipmap", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.GenerateMipmap(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	regGL("glGetError", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(e.GLES.GetError())), nil
	})
	regGL("glGetString", "(I)Ljava/lang/String;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.GLES.GetString(uint32(a[0].Int())))), nil
	})

	// GLUtils.texImage2D(target, level, bitmap, border)
	v.RegisterNative("Landroid/opengl/GLUtils;", "texImage2D", "(IILandroid/graphics/Bitmap;I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[2].Ref != nil {
			if bd, ok := a[2].Ref.Data.(*bitmapData); ok && bd != nil && len(bd.RGBA) > 0 {
				e.GLES.TexImage2D(uint32(a[0].Int()), a[1].Int(), gpu.GL_RGBA, bd.W, bd.H, a[3].Int(), gpu.GL_RGBA, gpu.GL_UNSIGNED_BYTE, bd.RGBA)
			}
		}
		return vm.NullVal(), nil
	})

	// android.opengl.Matrix helpers (setIdentityM, perspectiveM, frustumM, setLookAtM, multiplyMM, rotateM, translateM, scaleM)
	getF := func(arr *vm.Object, idx int) float32 {
		if arr == nil || idx < 0 || idx >= len(arr.Ints()) {
			return 0
		}
		return math.Float32frombits(uint32(arr.Ints()[idx]))
	}
	setF := func(arr *vm.Object, idx int, val float32) {
		if arr != nil && idx >= 0 && idx < len(arr.Ints()) {
			arr.Ints()[idx] = int64(int32(math.Float32bits(val)))
		}
	}
	v.RegisterNative("Landroid/opengl/Matrix;", "setIdentityM", "([FI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		arr, off := a[0].Ref, int(a[1].Int())
		for i := 0; i < 16; i++ {
			setF(arr, off+i, 0)
		}
		for i := 0; i < 16; i += 5 {
			setF(arr, off+i, 1)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "perspectiveM", "([FIFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		fovy, aspect, zNear, zFar := float64(a[2].Float()), float64(a[3].Float()), float64(a[4].Float()), float64(a[5].Float())
		f := 1.0 / math.Tan(fovy*(math.Pi/360.0))
		rangeRecip := 1.0 / (zNear - zFar)
		for i := 0; i < 16; i++ {
			setF(m, off+i, 0)
		}
		setF(m, off+0, float32(f/aspect))
		setF(m, off+5, float32(f))
		setF(m, off+10, float32((zFar+zNear)*rangeRecip))
		setF(m, off+11, -1)
		setF(m, off+14, float32(2*zFar*zNear*rangeRecip))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "setLookAtM", "([FIFFFFFFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		eyeX, eyeY, eyeZ := float64(a[2].Float()), float64(a[3].Float()), float64(a[4].Float())
		cX, cY, cZ := float64(a[5].Float()), float64(a[6].Float()), float64(a[7].Float())
		upX, upY, upZ := float64(a[8].Float()), float64(a[9].Float()), float64(a[10].Float())
		fx, fy, fz := cX-eyeX, cY-eyeY, cZ-eyeZ
		rlf := 1.0 / math.Sqrt(fx*fx+fy*fy+fz*fz)
		fx, fy, fz = fx*rlf, fy*rlf, fz*rlf
		sx, sy, sz := fy*upZ-fz*upY, fz*upX-fx*upZ, fx*upY-fy*upX
		rls := 1.0 / math.Sqrt(sx*sx+sy*sy+sz*sz)
		sx, sy, sz = sx*rls, sy*rls, sz*rls
		ux, uy, uz := sy*fz-sz*fy, sz*fx-sx*fz, sx*fy-sy*fx
		res := [16]float64{
			sx, ux, -fx, 0,
			sy, uy, -fy, 0,
			sz, uz, -fz, 0,
			-(sx*eyeX + sy*eyeY + sz*eyeZ), -(ux*eyeX + uy*eyeY + uz*eyeZ), (fx*eyeX + fy*eyeY + fz*eyeZ), 1,
		}
		for i := 0; i < 16; i++ {
			setF(m, off+i, float32(res[i]))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "multiplyMM", "([FI[FI[FI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		r, ro := a[0].Ref, int(a[1].Int())
		lhs, lo := a[2].Ref, int(a[3].Int())
		rhs, rro := a[4].Ref, int(a[5].Int())
		var tmp [16]float32
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				var sum float32
				for k := 0; k < 4; k++ {
					sum += getF(lhs, lo+k*4+j) * getF(rhs, rro+i*4+k)
				}
				tmp[i*4+j] = sum
			}
		}
		for i := 0; i < 16; i++ {
			setF(r, ro+i, tmp[i])
		}
		return vm.NullVal(), nil
	})
	makeRotMat := func(deg, x, y, z float64) [16]float32 {
		rad := deg * math.Pi / 180.0
		l := math.Sqrt(x*x + y*y + z*z)
		if l > 0 {
			x, y, z = x/l, y/l, z/l
		}
		c, sn := math.Cos(rad), math.Sin(rad)
		nc := 1.0 - c
		return [16]float32{
			float32(x*x*nc + c), float32(y*x*nc + z*sn), float32(z*x*nc - y*sn), 0,
			float32(x*y*nc - z*sn), float32(y*y*nc + c), float32(z*y*nc + x*sn), 0,
			float32(x*z*nc + y*sn), float32(y*z*nc - x*sn), float32(z*z*nc + c), 0,
			0, 0, 0, 1,
		}
	}
	mulMat4Arr := func(dst *vm.Object, doff int, lhs *vm.Object, loff int, rhs [16]float32) {
		var tmp [16]float32
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				var sum float32
				for k := 0; k < 4; k++ {
					sum += getF(lhs, loff+k*4+j) * rhs[i*4+k]
				}
				tmp[i*4+j] = sum
			}
		}
		for i := 0; i < 16; i++ {
			setF(dst, doff+i, tmp[i])
		}
	}
	v.RegisterNative("Landroid/opengl/Matrix;", "setRotateM", "([FIFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		mat := makeRotMat(float64(a[2].Float()), float64(a[3].Float()), float64(a[4].Float()), float64(a[5].Float()))
		for i := 0; i < 16; i++ {
			setF(m, off+i, mat[i])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "rotateM", "([FIFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		rot := makeRotMat(float64(a[2].Float()), float64(a[3].Float()), float64(a[4].Float()), float64(a[5].Float()))
		mulMat4Arr(m, off, m, off, rot)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "rotateM", "([FI[FIFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		rot := makeRotMat(float64(a[4].Float()), float64(a[5].Float()), float64(a[6].Float()), float64(a[7].Float()))
		mulMat4Arr(a[0].Ref, int(a[1].Int()), a[2].Ref, int(a[3].Int()), rot)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "translateM", "([FIFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		tx, ty, tz := a[2].Float(), a[3].Float(), a[4].Float()
		for i := 0; i < 4; i++ {
			setF(m, off+12+i, getF(m, off+12+i)+getF(m, off+i)*tx+getF(m, off+4+i)*ty+getF(m, off+8+i)*tz)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "translateM", "([FI[FIFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		dst, doff, src, soff := a[0].Ref, int(a[1].Int()), a[2].Ref, int(a[3].Int())
		tx, ty, tz := a[4].Float(), a[5].Float(), a[6].Float()
		for i := 0; i < 12; i++ {
			setF(dst, doff+i, getF(src, soff+i))
		}
		for i := 0; i < 4; i++ {
			setF(dst, doff+12+i, getF(src, soff+12+i)+getF(src, soff+i)*tx+getF(src, soff+4+i)*ty+getF(src, soff+8+i)*tz)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "scaleM", "([FIFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		sx, sy, sz := a[2].Float(), a[3].Float(), a[4].Float()
		for i := 0; i < 4; i++ {
			setF(m, off+i, getF(m, off+i)*sx)
			setF(m, off+4+i, getF(m, off+4+i)*sy)
			setF(m, off+8+i, getF(m, off+8+i)*sz)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "scaleM", "([FI[FIFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		dst, doff, src, soff := a[0].Ref, int(a[1].Int()), a[2].Ref, int(a[3].Int())
		sx, sy, sz := a[4].Float(), a[5].Float(), a[6].Float()
		for i := 0; i < 4; i++ {
			setF(dst, doff+i, getF(src, soff+i)*sx)
			setF(dst, doff+4+i, getF(src, soff+4+i)*sy)
			setF(dst, doff+8+i, getF(src, soff+8+i)*sz)
			setF(dst, doff+12+i, getF(src, soff+12+i))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "orthoM", "([FIFFFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		l, r, b, t, n, f := float64(a[2].Float()), float64(a[3].Float()), float64(a[4].Float()), float64(a[5].Float()), float64(a[6].Float()), float64(a[7].Float())
		for i := 0; i < 16; i++ {
			setF(m, off+i, 0)
		}
		setF(m, off+0, float32(2/(r-l)))
		setF(m, off+5, float32(2/(t-b)))
		setF(m, off+10, float32(-2/(f-n)))
		setF(m, off+12, float32(-(r+l)/(r-l)))
		setF(m, off+13, float32(-(t+b)/(t-b)))
		setF(m, off+14, float32(-(f+n)/(f-n)))
		setF(m, off+15, 1)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/opengl/Matrix;", "frustumM", "([FIFFFFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m, off := a[0].Ref, int(a[1].Int())
		l, r, b, t, n, f := float64(a[2].Float()), float64(a[3].Float()), float64(a[4].Float()), float64(a[5].Float()), float64(a[6].Float()), float64(a[7].Float())
		for i := 0; i < 16; i++ {
			setF(m, off+i, 0)
		}
		setF(m, off+0, float32(2*n/(r-l)))
		setF(m, off+5, float32(2*n/(t-b)))
		setF(m, off+8, float32((r+l)/(r-l)))
		setF(m, off+9, float32((t+b)/(t-b)))
		setF(m, off+10, float32(-(f+n)/(f-n)))
		setF(m, off+11, -1)
		setF(m, off+14, float32(-2*f*n/(f-n)))
		return vm.NullVal(), nil
	})
}

func (e *Env) registerCanvas2DAndViews() {
	v := e.VM

	// Paint & Style & Align
	v.RegisterHostClass("Landroid/graphics/Paint;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/text/TextPaint;", "Landroid/graphics/Paint;")
	v.RegisterHostClass("Landroid/graphics/Paint$Style;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/graphics/Paint$Align;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/graphics/Paint$Style;", "FILL", "Landroid/graphics/Paint$Style;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Paint$Style;", int32(0))))
	v.RegisterStaticField("Landroid/graphics/Paint$Style;", "STROKE", "Landroid/graphics/Paint$Style;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Paint$Style;", int32(1))))
	v.RegisterStaticField("Landroid/graphics/Paint$Style;", "FILL_AND_STROKE", "Landroid/graphics/Paint$Style;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Paint$Style;", int32(2))))
	v.RegisterStaticField("Landroid/graphics/Paint$Align;", "LEFT", "Landroid/graphics/Paint$Align;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Paint$Align;", uint8(0))))
	v.RegisterStaticField("Landroid/graphics/Paint$Align;", "CENTER", "Landroid/graphics/Paint$Align;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Paint$Align;", uint8(1))))
	v.RegisterStaticField("Landroid/graphics/Paint$Align;", "RIGHT", "Landroid/graphics/Paint$Align;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Paint$Align;", uint8(2))))

	getPaint := func(o *vm.Object) *paintState {
		if o == nil {
			return &paintState{Color: 0xFFFFFFFF, TextSize: 16, StrokeWidth: 1, Alpha: 255}
		}
		if ps, ok := o.Data.(*paintState); ok && ps != nil {
			return ps
		}
		ps := &paintState{Color: 0xFF000000, TextSize: 16, StrokeWidth: 1, Alpha: 255}
		o.Data = ps
		return ps
	}
	v.RegisterNative("Landroid/graphics/Paint;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { getPaint(s); return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/Paint;", "<init>", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { getPaint(s); return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/Paint;", "setColor", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(s)
		p.Color = uint32(a[0].Int())
		p.Alpha = uint8(p.Color >> 24)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setARGB", "(IIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(s)
		p.Alpha = uint8(a[0].Int())
		p.Color = uint32(p.Alpha)<<24 | uint32(a[1].Int()&0xff)<<16 | uint32(a[2].Int()&0xff)<<8 | uint32(a[3].Int()&0xff)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setAlpha", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(s)
		p.Alpha = uint8(a[0].Int() & 0xFF)
		p.Color = (uint32(p.Alpha) << 24) | (p.Color & 0x00FFFFFF)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setAntiAlias", "(Z)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/Paint;", "setStyle", "(Landroid/graphics/Paint$Style;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil {
			if st, ok := a[0].Ref.Data.(int32); ok {
				getPaint(s).Style = st
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setStrokeWidth", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getPaint(s).StrokeWidth = a[0].Float()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getStrokeWidth", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(getPaint(s).StrokeWidth), nil
	})
	registerPorterDuffColorFilter(v)
	v.RegisterNative("Landroid/graphics/Paint;", "setColorFilter", "(Landroid/graphics/ColorFilter;)Landroid/graphics/ColorFilter;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getPaint(s).Filter = a[0].Ref
		return a[0], nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getColorFilter", "()Landroid/graphics/ColorFilter;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getPaint(s).Filter), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setTextSize", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getPaint(s).TextSize = a[0].Float()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getTextSize", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(getPaint(s).TextSize), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setTextAlign", "(Landroid/graphics/Paint$Align;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil {
			if al, ok := a[0].Ref.Data.(uint8); ok {
				getPaint(s).TextAlign = al
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setFakeBoldText", "(Z)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getPaint(s).Bold = a[0].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setTypeface", "(Landroid/graphics/Typeface;)Landroid/graphics/Typeface;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_typeface", a[0])
		if a[0].Ref != nil {
			if name, ok := a[0].Ref.Data.(string); ok && strings.Contains(name, "bold") {
				getPaint(s).Bold = true
			}
		}
		return a[0], nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getTypeface", "()Landroid/graphics/Typeface;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if tf := s.GetField("_typeface").Ref; tf != nil {
			return vm.RefVal(tf), nil
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "sans")), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "isFakeBoldText", "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getPaint(s).Bold), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setLetterSpacing", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_letterSpacing", a[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getLetterSpacing", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return s.GetField("_letterSpacing"), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setTextSkewX", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_skewX", a[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getTextSkewX", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return s.GetField("_skewX"), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "setShadowLayer", "(FFFI)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "clearShadowLayer", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/graphics/Paint$FontMetricsInt;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/graphics/Paint$FontMetrics;", "Ljava/lang/Object;")
	fillFontMetricsInt := func(s, fmi *vm.Object) int32 {
		sz := getPaint(s).TextSize
		if sz <= 0 {
			sz = 38.0
		}
		ascent := -int32(math.Round(float64(sz) * 0.93))
		descent := int32(math.Round(float64(sz) * 0.24))
		top := -int32(math.Round(float64(sz) * 1.06))
		bottom := int32(math.Round(float64(sz) * 0.28))
		if fmi != nil {
			fmi.SetField("top", vm.IntVal(top))
			fmi.SetField("ascent", vm.IntVal(ascent))
			fmi.SetField("descent", vm.IntVal(descent))
			fmi.SetField("bottom", vm.IntVal(bottom))
			fmi.SetField("leading", vm.IntVal(0))
		}
		return descent - ascent
	}
	v.RegisterNative("Landroid/graphics/Paint;", "getFontMetricsInt", "(Landroid/graphics/Paint$FontMetricsInt;)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(fillFontMetricsInt(s, a[0].Ref)), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getFontMetricsInt", "()Landroid/graphics/Paint$FontMetricsInt;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		fmi := v.NewObject("Landroid/graphics/Paint$FontMetricsInt;")
		fillFontMetricsInt(s, fmi)
		return vm.RefVal(fmi), nil
	})
	fillFontMetrics := func(s, fm *vm.Object) float32 {
		sz := getPaint(s).TextSize
		if sz <= 0 {
			sz = 38.0
		}
		ascent := -sz * 0.93
		descent := sz * 0.24
		if fm != nil {
			fm.SetField("top", vm.FloatVal(-sz*1.06))
			fm.SetField("ascent", vm.FloatVal(ascent))
			fm.SetField("descent", vm.FloatVal(descent))
			fm.SetField("bottom", vm.FloatVal(sz*0.28))
			fm.SetField("leading", vm.FloatVal(0))
		}
		return descent - ascent
	}
	v.RegisterNative("Landroid/graphics/Paint;", "getFontMetrics", "(Landroid/graphics/Paint$FontMetrics;)F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(fillFontMetrics(s, a[0].Ref)), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "getFontMetrics", "()Landroid/graphics/Paint$FontMetrics;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		fm := v.NewObject("Landroid/graphics/Paint$FontMetrics;")
		fillFontMetrics(s, fm)
		return vm.RefVal(fm), nil
	})
	v.RegisterNative("Landroid/graphics/Paint;", "measureText", "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		sz := getPaint(s).TextSize
		if sz <= 0 {
			sz = 38.0
		}
		if len(a) == 0 || a[0].Ref == nil {
			return vm.FloatVal(0), nil
		}
		var n int
		if len(a) >= 3 && a[0].Ref.Class != nil && a[0].Ref.Class.Descriptor == "[C" {
			ln := int(a[2].Int())
			if ln > 0 {
				n = ln
			}
		} else {
			runes := []rune(v.GoString(a[0].Ref))
			if len(a) >= 3 {
				st, en := int(a[1].Int()), int(a[2].Int())
				if st >= 0 && en >= st && en <= len(runes) {
					runes = runes[st:en]
				}
			}
			n = len(runes)
		}
		return vm.FloatVal(float32(n) * sz * 0.55), nil
	})

	// RectF & Path
	v.RegisterHostClass("Landroid/graphics/RectF;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/RectF;", "<init>", "(FFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("left", a[0])
		s.SetField("top", a[1])
		s.SetField("right", a[2])
		s.SetField("bottom", a[3])
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/graphics/Path;", "Ljava/lang/Object;")
	getPath := func(o *vm.Object) *pathData {
		if pd, ok := o.Data.(*pathData); ok && pd != nil {
			return pd
		}
		pd := &pathData{}
		o.Data = pd
		return pd
	}
	registerPathGeometry(v, getPath)
	registerImageFormat(v)
	v.RegisterNative("Landroid/graphics/Path;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { getPath(s); return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/Path;", "reset", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(s)
		p.Verbs = nil
		p.canonicalFill = false
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Path;", "moveTo", "(FF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(s)
		p.appendPath(gpu.PathVerb{Op: 0, Args: [6]float32{a[0].Float(), a[1].Float()}})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Path;", "lineTo", "(FF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(s)
		p.startDrawingContour()
		p.appendPath(gpu.PathVerb{Op: 1, Args: [6]float32{a[0].Float(), a[1].Float()}})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Path;", "quadTo", "(FFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(s)
		p.startDrawingContour()
		p.appendPath(gpu.PathVerb{Op: 2, Args: [6]float32{a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float()}})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Path;", "close", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(s)
		p.appendPath(gpu.PathVerb{Op: 4})
		return vm.NullVal(), nil
	})

	// Real PNG/JPEG/GIF Bitmap & BitmapFactory decoding
	decodeImageToBitmap := func(raw []byte) *vm.Object {
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return v.NewObjectWithData("Landroid/graphics/Bitmap;", &bitmapData{W: 1, H: 1, RGBA: []byte{255, 255, 255, 255}})
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		rgba := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r, g, bl, al := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				p := (y*w + x) * 4
				rgba[p+0] = byte(r >> 8)
				rgba[p+1] = byte(g >> 8)
				rgba[p+2] = byte(bl >> 8)
				rgba[p+3] = byte(al >> 8)
			}
		}
		return v.NewObjectWithData("Landroid/graphics/Bitmap;", &bitmapData{W: int32(w), H: int32(h), RGBA: rgba})
	}
	v.RegisterHostClass("Landroid/graphics/Bitmap$Config;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/graphics/Bitmap$Config;", "ARGB_8888", "Landroid/graphics/Bitmap$Config;", vm.RefVal(v.NewObject("Landroid/graphics/Bitmap$Config;")))
	v.RegisterNative("Landroid/graphics/Bitmap;", "createBitmap", "(IILandroid/graphics/Bitmap$Config;)Landroid/graphics/Bitmap;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		w, h := a[0].Int(), a[1].Int()
		if w <= 0 {
			w = 1
		}
		if h <= 0 {
			h = 1
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/graphics/Bitmap;", &bitmapData{W: w, H: h, RGBA: make([]byte, int(w*h*4))})), nil
	})
	v.RegisterNative("Landroid/graphics/Bitmap;", "getWidth", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if bd, ok := s.Data.(*bitmapData); ok && bd != nil {
			return vm.IntVal(bd.W), nil
		}
		return vm.IntVal(128), nil
	})
	v.RegisterNative("Landroid/graphics/Bitmap;", "getHeight", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if bd, ok := s.Data.(*bitmapData); ok && bd != nil {
			return vm.IntVal(bd.H), nil
		}
		return vm.IntVal(128), nil
	})
	v.RegisterNative("Landroid/graphics/Bitmap;", "setPixel", "(III)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if bd, ok := s.Data.(*bitmapData); ok && bd != nil {
			x, y, argb := int(a[0].Int()), int(a[1].Int()), uint32(a[2].Int())
			if x >= 0 && x < int(bd.W) && y >= 0 && y < int(bd.H) {
				p := (y*int(bd.W) + x) * 4
				bd.RGBA[p+0] = byte(argb >> 16)
				bd.RGBA[p+1] = byte(argb >> 8)
				bd.RGBA[p+2] = byte(argb)
				bd.RGBA[p+3] = byte(argb >> 24)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Bitmap;", "recycle", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/graphics/BitmapFactory;", "decodeByteArray", "([BII)Landroid/graphics/Bitmap;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		arr := a[0].Ref
		off, ln := int(a[1].Int()), int(a[2].Int())
		if arr != nil && off >= 0 && off+ln <= len(arr.Bytes()) {
			return vm.RefVal(decodeImageToBitmap(arr.Bytes()[off : off+ln])), nil
		}
		return vm.NullVal(), nil
	})

	// android.graphics.Canvas -> pkg/gpu.Canvas2D
	v.RegisterHostClass("Landroid/graphics/Canvas;", "Ljava/lang/Object;")
	getC2D := func(o *vm.Object) *gpu.Canvas2D {
		if o != nil {
			if c, ok := o.Data.(*gpu.Canvas2D); ok && c != nil {
				return c
			}
		}
		return e.Canvas2D
	}
	v.RegisterNative("Landroid/graphics/drawable/ColorDrawable;", "draw", "(Landroid/graphics/Canvas;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		bounds := s.GetField("_bounds").Ref
		left, top := bounds.GetField("left").Int(), bounds.GetField("top").Int()
		width := bounds.GetField("right").Int() - left
		height := bounds.GetField("bottom").Int() - top
		color := uint32(s.GetField("_color").Int())
		if tint := s.GetField("_drawableTint").Ref; tint != nil {
			tintColor := uint32(tint.GetField("_color").Int())
			alpha := ((tintColor >> 24) * (color >> 24)) / 255
			color = alpha<<24 | tintColor&0x00ffffff
		}
		if width > 0 && height > 0 && color>>24 != 0 {
			getC2D(a[0].Ref).DrawRect(float32(left), float32(top), float32(width), float32(height), color, false, 0)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "getWidth", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getC2D(s).Width), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "getHeight", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getC2D(s).Height), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawColor", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getC2D(s).Clear(uint32(a[0].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawRGB", "(III)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		argb := uint32(0xFF000000) | (uint32(a[0].Int()&0xFF) << 16) | (uint32(a[1].Int()&0xFF) << 8) | uint32(a[2].Int()&0xFF)
		getC2D(s).Clear(argb)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "save", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		c := getC2D(s)
		n := c.SaveCount()
		c.Save()
		return vm.IntVal(n), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "restore", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getC2D(s).Restore()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "translate", "(FF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getC2D(s).Translate(a[0].Float(), a[1].Float())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "scale", "(FF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getC2D(s).Scale(a[0].Float(), a[1].Float())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "rotate", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getC2D(s).Rotate(a[0].Float() * math.Pi / 180.0)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawRect", "(FFFFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[4].Ref)
		l, top, r, bot := a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float()
		strokeCanvas(getC2D(s), p).DrawRect(l, top, r-l, bot-top, p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawRoundRect", "(FFFFFFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[6].Ref)
		l, top, r, bot := a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float()
		getC2D(s).DrawRoundRect(l, top, r-l, bot-top, a[4].Float(), a[5].Float(), p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawRoundRect", "(Landroid/graphics/RectF;FFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[3].Ref)
		l, top, r, bot := rectEdges(a[0].Ref)
		getC2D(s).DrawRoundRect(l, top, r-l, bot-top, a[1].Float(), a[2].Float(), p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawCircle", "(FFFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[3].Ref)
		getC2D(s).DrawCircle(a[0].Float(), a[1].Float(), a[2].Float(), p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawOval", "(FFFFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[4].Ref)
		l, top, r, bot := a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float()
		getC2D(s).DrawOval(l, top, r-l, bot-top, p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawLine", "(FFFFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[4].Ref)
		strokeCanvas(getC2D(s), p).DrawLine(a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float(), p.drawColor(), p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawText", "(Ljava/lang/String;FFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(a[3].Ref)
		getC2D(s).DrawText(v.GoString(a[0].Ref), a[1].Float(), a[2].Float(), p.TextSize, p.drawColor(), p.TextAlign, p.Bold)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawPath", "(Landroid/graphics/Path;Landroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil {
			p := getPaint(a[1].Ref)
			path := getPath(a[0].Ref)
			verbs := path.Verbs
			if p.Style != 1 && (path.fillType > pathEvenOdd || path.fillType == pathEvenOdd && !path.canonicalFill) {
				var ok bool
				verbs, ok = booleanPath(path, &pathData{}, pathUnion)
				if !ok {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "Canvas path fill exceeds supported complexity or uses inverse fill")
				}
			}
			strokeCanvas(getC2D(s), p).DrawPath(verbs, p.drawColor(), p.Style == 1, p.StrokeWidth)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/graphics/Canvas;", "drawBitmap", "(Landroid/graphics/Bitmap;FFLandroid/graphics/Paint;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil {
			if bd, ok := a[0].Ref.Data.(*bitmapData); ok && bd != nil {
				c2d := getC2D(s)
				if bd.GPUID == 0 {
					bd.GPUID = c2d.UploadBitmap(bd.W, bd.H, bd.RGBA)
				}
				c2d.DrawBitmap(bd.GPUID, 0, 0, float32(bd.W), float32(bd.H), a[1].Float(), a[2].Float(), float32(bd.W), float32(bd.H), 1.0)
			}
		}
		return vm.NullVal(), nil
	})

	registerCanvasExtras(v, getC2D, getPaint, getPath)

	// SurfaceHolder.lockCanvas / unlockCanvasAndPost -> Canvas2D
	v.RegisterNative("Landroid/view/SurfaceHolder;", "lockCanvas", "()Landroid/graphics/Canvas;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.Canvas2D.Resize(e.SurfaceWidth, e.SurfaceHeight)
		return vm.RefVal(v.NewObjectWithData("Landroid/graphics/Canvas;", e.Canvas2D)), nil
	})
	v.RegisterNative("Landroid/view/SurfaceHolder;", "unlockCanvasAndPost", "(Landroid/graphics/Canvas;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.Canvas2D.Present()
		return vm.NullVal(), nil
	})

	// View.invalidate / postInvalidate / getWidth / getHeight / setOnTouchListener
	v.RegisterNative("Landroid/view/View;", "invalidate", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_dirty", vm.BoolVal(true))
		if e.OnNeedVSync != nil && s == e.ActiveCustomView {
			e.OnNeedVSync()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "postInvalidate", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_dirty", vm.BoolVal(true))
		if e.OnNeedVSync != nil && s == e.ActiveCustomView {
			e.OnNeedVSync()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getWidth", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if r, l := s.GetField("_r").Int(), s.GetField("_l").Int(); r > l {
			return vm.IntVal(r - l), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getHeight", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if b, t := s.GetField("_b").Int(), s.GetField("_t").Int(); b > t {
			return vm.IntVal(b - t), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "setOnTouchListener", "(Landroid/view/View$OnTouchListener;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_touchListener", a[0])
		return vm.NullVal(), nil
	})

}

func (e *Env) registerInputAndAudio() {
	v := e.VM

	// MotionEvent & KeyEvent
	v.RegisterHostClass("Landroid/view/MotionEvent;", "Ljava/lang/Object;")
	const motion = "Landroid/view/MotionEvent;"
	v.RegisterNative(motion, "obtain", "(JJIFFI)"+motion, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		data := &motionEventData{DownTime: a[0].Long(), EventTime: a[1].Long(), Action: a[2].Int(), X: a[3].Float(), Y: a[4].Float(), MetaState: a[5].Int()}
		return vm.RefVal(v.NewObjectWithData(motion, data)), nil
	})
	v.RegisterNative(motion, "obtain", "("+motion+")"+motion, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil {
			if src, ok := a[0].Ref.Data.(*motionEventData); ok {
				data := *src
				return vm.RefVal(v.NewObjectWithData(motion, &data)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(motion, "recycle", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { s.Data = nil; return vm.NullVal(), nil })
	for _, method := range []string{"getDownTime", "getEventTime", "getMetaState"} {
		sig := "()J"
		if method == "getMetaState" {
			sig = "()I"
		}
		v.RegisterNative(motion, method, sig, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if me, ok := s.Data.(*motionEventData); ok {
				switch method {
				case "getDownTime":
					return vm.LongVal(me.DownTime), nil
				case "getMetaState":
					return vm.IntVal(me.MetaState), nil
				}
				return vm.LongVal(me.EventTime), nil
			}
			return vm.LongVal(0), nil
		})
	}
	v.RegisterNative("Landroid/view/MotionEvent;", "getAction", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.IntVal(me.Action), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/view/MotionEvent;", "getActionMasked", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.IntVal(me.Action & 0xFF), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/view/MotionEvent;", "getX", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.FloatVal(me.X), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Landroid/view/MotionEvent;", "getY", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.FloatVal(me.Y), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Landroid/view/MotionEvent;", "getX", "(I)F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.FloatVal(me.X), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Landroid/view/MotionEvent;", "getY", "(I)F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.FloatVal(me.Y), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Landroid/view/MotionEvent;", "getPointerCount", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/view/MotionEvent;", "getPointerId", "(I)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if me, ok := s.Data.(*motionEventData); ok && me != nil {
			return vm.IntVal(me.PointerID), nil
		}
		return vm.IntVal(0), nil
	})

	e.registerKeyEvents()

	// android.media.AudioAttributes / AudioFormat / PlaybackParams / AudioTrack -> pkg/gpu.AudioBridge
	v.RegisterHostClass("Landroid/media/AudioAttributes;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioAttributes$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/AudioAttributes$Builder;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, am := range []string{"setUsage", "setContentType", "setFlags", "setLegacyStreamType"} {
		v.RegisterNative("Landroid/media/AudioAttributes$Builder;", am, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(s), nil
		})
	}
	v.RegisterNative("Landroid/media/AudioAttributes$Builder;", "build", "()Landroid/media/AudioAttributes;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/media/AudioAttributes;")), nil
	})

	v.RegisterHostClass("Landroid/media/AudioFormat;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioFormat$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/AudioFormat$Builder;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_sr", vm.IntVal(44100))
		s.SetField("_ch", vm.IntVal(1))
		s.SetField("_enc", vm.IntVal(2)) // ENCODING_PCM_16BIT
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioFormat$Builder;", "setEncoding", "(I)Landroid/media/AudioFormat$Builder;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_enc", a[0])
		return vm.RefVal(s), nil
	})
	v.RegisterNative("Landroid/media/AudioFormat$Builder;", "setSampleRate", "(I)Landroid/media/AudioFormat$Builder;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_sr", a[0])
		return vm.RefVal(s), nil
	})
	v.RegisterNative("Landroid/media/AudioFormat$Builder;", "setChannelMask", "(I)Landroid/media/AudioFormat$Builder;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ch := int32(1)
		if a[0].Int() == 12 {
			ch = 2
		}
		s.SetField("_ch", vm.IntVal(ch))
		return vm.RefVal(s), nil
	})
	v.RegisterNative("Landroid/media/AudioFormat$Builder;", "build", "()Landroid/media/AudioFormat;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		af := v.NewObject("Landroid/media/AudioFormat;")
		af.SetField("_sr", s.GetField("_sr"))
		af.SetField("_ch", s.GetField("_ch"))
		af.SetField("_enc", s.GetField("_enc"))
		return vm.RefVal(af), nil
	})

	v.RegisterHostClass("Landroid/media/PlaybackParams;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/PlaybackParams;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_speed", vm.FloatVal(1.0))
		s.SetField("_pitch", vm.FloatVal(1.0))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/PlaybackParams;", "setSpeed", "(F)Landroid/media/PlaybackParams;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_speed", a[0])
		return vm.RefVal(s), nil
	})
	v.RegisterNative("Landroid/media/PlaybackParams;", "getSpeed", "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return s.GetField("_speed"), nil
	})
	v.RegisterNative("Landroid/media/PlaybackParams;", "setPitch", "(F)Landroid/media/PlaybackParams;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_pitch", a[0])
		return vm.RefVal(s), nil
	})

	v.RegisterHostClass("Landroid/media/AudioTrack;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioTrack$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/AudioTrack$Builder;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.Data = newTrack(44100, 1, 2)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack$Builder;", "setAudioAttributes", "(Landroid/media/AudioAttributes;)Landroid/media/AudioTrack$Builder;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(s), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack$Builder;", "setAudioFormat", "(Landroid/media/AudioFormat;)Landroid/media/AudioTrack$Builder;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if cfg, ok := s.Data.(*audioTrackCfg); ok && cfg != nil && a[0].Ref != nil {
			cfg.applyFormat(a[0].Ref)
		}
		return vm.RefVal(s), nil
	})
	for _, tm := range []string{"setTransferMode", "setSessionId", "setPerformanceMode"} {
		v.RegisterNative("Landroid/media/AudioTrack$Builder;", tm, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(s), nil
		})
	}
	v.RegisterNative("Landroid/media/AudioTrack$Builder;", "setBufferSizeInBytes", "(I)Landroid/media/AudioTrack$Builder;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if size := int(a[0].Int()); size > 0 {
			if cfg, _ := s.Data.(*audioTrackCfg); cfg != nil {
				cfg.bufferBytes = size
			}
		}
		return vm.RefVal(s), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack$Builder;", "build", "()Landroid/media/AudioTrack;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		cfg := newTrack(44100, 1, 2)
		if src, ok := s.Data.(*audioTrackCfg); ok && src != nil {
			cfg = newTrack(src.sampleRate, src.channels, src.encoding)
			cfg.bufferBytes = src.bufferBytes
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/media/AudioTrack;", cfg)), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack;", "getMinBufferSize", "(III)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(4096), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack;", "<init>", "(IIIIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		sr := int(a[1].Int())
		if sr <= 0 {
			sr = 44100
		}
		ch := 1
		if a[2].Int() == 12 { // CHANNEL_OUT_STEREO
			ch = 2
		}
		cfg := newTrack(sr, ch, int(a[3].Int()))
		if size := int(a[4].Int()); size > 0 {
			cfg.bufferBytes = size
		}
		s.Data = cfg
		return vm.NullVal(), nil
	})
	e.registerTrackState()
	v.RegisterNative("Landroid/media/AudioTrack;", "getAudioSessionId", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack;", "getSampleRate", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if cfg, ok := s.Data.(*audioTrackCfg); ok && cfg != nil && cfg.sampleRate > 0 {
			return vm.IntVal(int32(cfg.sampleRate)), nil
		}
		return vm.IntVal(44100), nil
	})
	e.registerTrackWrites()
	v.RegisterNative("Landroid/media/AudioTrack;", "<init>", "(Landroid/media/AudioAttributes;Landroid/media/AudioFormat;III)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		cfg := newTrack(44100, 2, 2)
		cfg.applyFormat(a[1].Ref)
		if size := int(a[2].Int()); size > 0 {
			cfg.bufferBytes = size
		}
		s.Data = cfg
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/AudioTrack;", "setPlaybackParams", "(Landroid/media/PlaybackParams;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if cfg, ok := s.Data.(*audioTrackCfg); ok && cfg != nil && a[0].Ref != nil {
			cfg.mu.Lock()
			defer cfg.mu.Unlock()
			if sp := a[0].Ref.GetField("_speed").Float(); sp > 0 && !cfg.released {
				cfg.speed = sp
			}
		}
		return vm.NullVal(), nil
	})
	// javax.microedition.khronos.egl.* (EGL10 — used by libGDX, GLSurfaceView, etc.)
	v.RegisterHostClass("Ljavax/microedition/khronos/egl/EGLContext;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/microedition/khronos/egl/EGLDisplay;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/microedition/khronos/egl/EGLSurface;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/microedition/khronos/egl/EGLConfig;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "Ljava/lang/Object;", "Ljavax/microedition/khronos/egl/EGL10;", "Ljavax/microedition/khronos/egl/EGL11;", "Ljavax/microedition/khronos/egl/EGL;")
	egl10Obj := v.NewObject("Ljavax/microedition/khronos/egl/WasmAnyEGL10;")
	eglDispObj := v.NewObject("Ljavax/microedition/khronos/egl/EGLDisplay;")
	eglCtxObj := v.NewObject("Ljavax/microedition/khronos/egl/EGLContext;")
	eglSurfObj := v.NewObject("Ljavax/microedition/khronos/egl/EGLSurface;")
	eglCfgObj := v.NewObject("Ljavax/microedition/khronos/egl/EGLConfig;")
	v.RegisterStaticField("Ljavax/microedition/khronos/egl/EGL10;", "EGL_DEFAULT_DISPLAY", "Ljava/lang/Object;", vm.RefVal(eglDispObj))
	v.RegisterStaticField("Ljavax/microedition/khronos/egl/EGL10;", "EGL_NO_DISPLAY", "Ljavax/microedition/khronos/egl/EGLDisplay;", vm.RefVal(v.NewObject("Ljavax/microedition/khronos/egl/EGLDisplay;")))
	v.RegisterStaticField("Ljavax/microedition/khronos/egl/EGL10;", "EGL_NO_CONTEXT", "Ljavax/microedition/khronos/egl/EGLContext;", vm.RefVal(v.NewObject("Ljavax/microedition/khronos/egl/EGLContext;")))
	v.RegisterStaticField("Ljavax/microedition/khronos/egl/EGL10;", "EGL_NO_SURFACE", "Ljavax/microedition/khronos/egl/EGLSurface;", vm.RefVal(v.NewObject("Ljavax/microedition/khronos/egl/EGLSurface;")))
	v.RegisterNative("Ljavax/microedition/khronos/egl/EGLContext;", "getEGL", "()Ljavax/microedition/khronos/egl/EGL;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(egl10Obj), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/EGLContext;", "getGL", "()Ljavax/microedition/khronos/opengles/GL;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/microedition/khronos/opengles/GL10;")), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglGetDisplay", "(Ljava/lang/Object;)Ljavax/microedition/khronos/egl/EGLDisplay;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(eglDispObj), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglInitialize", "(Ljavax/microedition/khronos/egl/EGLDisplay;[I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if len(a) >= 2 && a[1].Ref != nil && len(a[1].Ref.Ints()) >= 2 {
			a[1].Ref.Ints()[0] = 1
			a[1].Ref.Ints()[1] = 4
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglChooseConfig", "(Ljavax/microedition/khronos/egl/EGLDisplay;[I[Ljavax/microedition/khronos/egl/EGLConfig;I[I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if len(a) >= 3 && a[2].Ref != nil && len(a[2].Ref.Refs()) > 0 {
			a[2].Ref.Refs()[0] = eglCfgObj
		}
		if len(a) >= 5 && a[4].Ref != nil && len(a[4].Ref.Ints()) > 0 {
			a[4].Ref.Ints()[0] = 1
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglGetConfigAttrib", "(Ljavax/microedition/khronos/egl/EGLDisplay;Ljavax/microedition/khronos/egl/EGLConfig;I[I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if len(a) >= 4 && a[3].Ref != nil && len(a[3].Ref.Ints()) > 0 {
			switch a[2].Int() {
			case 0x3024, 0x3023, 0x3022, 0x3021: // R, G, B, A size
				a[3].Ref.Ints()[0] = 8
			case 0x3025: // DEPTH_SIZE
				a[3].Ref.Ints()[0] = 24
			case 0x3026: // STENCIL_SIZE
				a[3].Ref.Ints()[0] = 8
			case 0x3040: // RENDERABLE_TYPE
				a[3].Ref.Ints()[0] = 4 // EGL_OPENGL_ES2_BIT
			default:
				a[3].Ref.Ints()[0] = 0
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglCreateContext", "(Ljavax/microedition/khronos/egl/EGLDisplay;Ljavax/microedition/khronos/egl/EGLConfig;Ljavax/microedition/khronos/egl/EGLContext;[I)Ljavax/microedition/khronos/egl/EGLContext;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(eglCtxObj), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglCreateWindowSurface", "(Ljavax/microedition/khronos/egl/EGLDisplay;Ljavax/microedition/khronos/egl/EGLConfig;Ljava/lang/Object;[I)Ljavax/microedition/khronos/egl/EGLSurface;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(eglSurfObj), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglMakeCurrent", "(Ljavax/microedition/khronos/egl/EGLDisplay;Ljavax/microedition/khronos/egl/EGLSurface;Ljavax/microedition/khronos/egl/EGLSurface;Ljavax/microedition/khronos/egl/EGLContext;)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglSwapBuffers", "(Ljavax/microedition/khronos/egl/EGLDisplay;Ljavax/microedition/khronos/egl/EGLSurface;)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.GLES.Flush()
		return vm.BoolVal(true), nil
	})
	for _, em := range []string{"eglDestroyContext", "eglDestroySurface", "eglTerminate"} {
		v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", em, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglGetError", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0x3000), nil // EGL_SUCCESS
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglGetCurrentContext", "()Ljavax/microedition/khronos/egl/EGLContext;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(eglCtxObj), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglGetCurrentDisplay", "()Ljavax/microedition/khronos/egl/EGLDisplay;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(eglDispObj), nil
	})
	v.RegisterNative("Ljavax/microedition/khronos/egl/WasmAnyEGL10;", "eglGetCurrentSurface", "(I)Ljavax/microedition/khronos/egl/EGLSurface;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(eglSurfObj), nil
	})
	// javax.microedition.khronos.opengles.GL10 basic queries/viewport delegating to GLES20
	v.RegisterHostClass("Ljavax/microedition/khronos/opengles/GL10;", "Ljava/lang/Object;", "Ljavax/microedition/khronos/opengles/GL;")
	v.RegisterNative("Ljavax/microedition/khronos/opengles/GL10;", "glGetString", "(I)Ljava/lang/String;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallStatic("Landroid/opengl/GLES20;", "glGetString", "(I)Ljava/lang/String;", a[0])
	})
	v.RegisterNative("Ljavax/microedition/khronos/opengles/GL10;", "glViewport", "(IIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallStatic("Landroid/opengl/GLES20;", "glViewport", "(IIII)V", a[0], a[1], a[2], a[3])
	})
	v.RegisterNative("Ljavax/microedition/khronos/opengles/GL10;", "glClearColor", "(FFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallStatic("Landroid/opengl/GLES20;", "glClearColor", "(FFFF)V", a[0], a[1], a[2], a[3])
	})
	v.RegisterNative("Ljavax/microedition/khronos/opengles/GL10;", "glClear", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallStatic("Landroid/opengl/GLES20;", "glClear", "(I)V", a[0])
	})
	for _, m := range []string{"setEGLContextFactory", "setEGLConfigChooser", "setPreserveEGLContextOnPause"} {
		v.RegisterNative("Landroid/opengl/GLSurfaceView;", m, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	// SoundPool & SoundPool$Builder
	v.RegisterHostClass("Landroid/media/SoundPool;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/SoundPool$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/SoundPool;", "<init>", "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/media/SoundPool$Builder;", "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, sm := range []string{"setAudioAttributes", "setMaxStreams"} {
		v.RegisterNative("Landroid/media/SoundPool$Builder;", sm, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(s), nil })
	}
	v.RegisterNative("Landroid/media/SoundPool$Builder;", "build", "()Landroid/media/SoundPool;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/media/SoundPool;")), nil
	})
	for _, sm := range []string{"load", "play"} {
		v.RegisterNative("Landroid/media/SoundPool;", sm, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	}
	for _, sm := range []string{"pause", "resume", "stop", "autoPause", "autoResume", "release", "unload", "setVolume", "setLoop", "setRate", "setPriority", "setOnLoadCompleteListener"} {
		v.RegisterNative("Landroid/media/SoundPool;", sm, "", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
}
