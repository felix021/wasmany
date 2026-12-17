package frameworks

import (
	"math"
	"strings"

	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

type iosMemReader struct{ m *mem.Memory }

func (a iosMemReader) ReadBytes(addr uint64, n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	return a.m.ReadBytes(addr, uint64(n)), nil
}

// CADisplayLinkData tracks an active 60/120Hz display refresh callback.
type CADisplayLinkData struct {
	Ptr      uint64
	Target   uint64
	Selector string
	Paused   bool
	Valid    bool
	FPS      int64
}

type uiTouchData struct {
	X, Y      float64
	PrevX     float64
	PrevY     float64
	Phase     int64 // 0=Began, 1=Moved, 2=Stationary, 3=Ended, 4=Cancelled
	TapCount  int64
	Timestamp float64
}

type glkViewData struct {
	Delegate uint64
	Context  uint64
}

// TickVSync drives one 60/120Hz display frame for CADisplayLink, MTKView, and GLKView.
func (e *Env) TickVSync(tsMs float64) {
	e.LastVSyncSec = tsMs / 1000.0

	// 1. Fire active CADisplayLink targets
	links := append([]*CADisplayLinkData(nil), e.DisplayLinks...)
	for _, dl := range links {
		if dl.Valid && !dl.Paused && dl.Target != 0 && dl.Selector != "" {
			e.RT.CallObjC(dl.Target, dl.Selector, dl.Ptr)
		}
	}

	// 2. Drive MTKView delegate drawInMTKView:
	if e.ActiveMTKView != 0 {
		if mv := e.MTKViews[e.ActiveMTKView]; mv != nil && !mv.Paused && mv.Delegate != 0 {
			e.RT.CallObjC(mv.Delegate, "drawInMTKView:", e.ActiveMTKView)
		}
	}

	// 3. Drive GLKView delegate glkView:drawInRect:
	if e.ActiveGLKView != 0 {
		if gv := e.GLKViews[e.ActiveGLKView]; gv != nil && gv.Delegate != 0 {
			e.RT.CallObjC(gv.Delegate, "glkView:drawInRect:", e.ActiveGLKView)
			e.GLES.SwapBuffers()
		}
	}

	e.RT.DrainQueues(512)
}

// DispatchTouch delivers a browser pointer event to iOS UIResponder touch handlers.
func (e *Env) DispatchTouch(action, pointerID int32, x, y float32) {
	phase := int64(0)
	sel := "touchesBegan:withEvent:"
	switch action {
	case 0:
		phase, sel = 0, "touchesBegan:withEvent:"
	case 2:
		phase, sel = 1, "touchesMoved:withEvent:"
	case 1:
		phase, sel = 3, "touchesEnded:withEvent:"
	case 3:
		phase, sel = 4, "touchesCancelled:withEvent:"
	}
	td := &uiTouchData{
		X:         float64(x),
		Y:         float64(y),
		Phase:     phase,
		TapCount:  1,
		Timestamp: e.LastVSyncSec,
	}
	touchObj := e.RT.AllocHostObj("UITouch", td)
	touchSet := e.RT.AllocHostObj("NSSet", []uint64{touchObj})
	evObj := e.RT.AllocHostObj("UIEvent", touchSet)

	// Prefer active MTKView / GLKView / RootVC
	targets := []uint64{e.ActiveMTKView, e.ActiveGLKView, e.RootVC}
	for _, tgt := range targets {
		if tgt == 0 {
			continue
		}
		cls := e.RT.GetObjectClass(tgt)
		if cls != nil && e.RT.LookupMethod(cls, sel) != nil {
			e.RT.CallObjC(tgt, sel, touchSet, evObj)
			return
		}
	}
}

func (e *Env) RegisterGLESAndDisplay() {
	rt := e.RT
	gl := e.GLES
	gm := iosMemReader{m: rt.Mem}

	// ---- CADisplayLink ----
	rt.RegisterHostClass("CADisplayLink", "NSObject")
	rt.AddClassMethod("CADisplayLink", "displayLinkWithTarget:selector:", func(rt *objc.Runtime, self uint64, sel string) {
		target := rt.CPU.X[2]
		selName := rt.SelectorName(rt.CPU.X[3])
		dl := &CADisplayLinkData{Target: target, Selector: selName, Valid: true, FPS: 60}
		ptr := rt.AllocHostObj("CADisplayLink", dl)
		dl.Ptr = ptr
		e.DisplayLinks = append(e.DisplayLinks, dl)
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
		rt.CPU.X[0] = ptr
	})
	rt.AddMethod("CADisplayLink", "addToRunLoop:forMode:", func(rt *objc.Runtime, self uint64, sel string) {
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
	})
	rt.AddMethod("CADisplayLink", "invalidate", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if dl, ok := ho.Data.(*CADisplayLinkData); ok && dl != nil {
				dl.Valid = false
			}
		}
	})
	rt.AddMethod("CADisplayLink", "setPaused:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if dl, ok := ho.Data.(*CADisplayLinkData); ok && dl != nil {
				dl.Paused = rt.CPU.X[2] != 0
			}
		}
	})
	rt.AddMethod("CADisplayLink", "isPaused", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if dl, ok := ho.Data.(*CADisplayLinkData); ok && dl != nil && dl.Paused {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("CADisplayLink", "timestamp", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, e.LastVSyncSec)
	})
	rt.AddMethod("CADisplayLink", "targetTimestamp", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, e.LastVSyncSec+1.0/60.0)
	})
	rt.AddMethod("CADisplayLink", "duration", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 1.0/60.0)
	})
	rt.AddMethod("CADisplayLink", "setPreferredFramesPerSecond:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if dl, ok := ho.Data.(*CADisplayLinkData); ok && dl != nil {
				dl.FPS = int64(rt.CPU.X[2])
			}
		}
	})

	// ---- UITouch & UIEvent ----
	rt.RegisterHostClass("UITouch", "NSObject")
	rt.RegisterHostClass("UIEvent", "NSObject")
	rt.AddMethod("UITouch", "locationInView:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*uiTouchData); ok && td != nil {
				rt.CPU.SetD(0, td.X)
				rt.CPU.SetD(1, td.Y)
				return
			}
		}
		rt.CPU.SetD(0, 0)
		rt.CPU.SetD(1, 0)
	})
	rt.AddMethod("UITouch", "previousLocationInView:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*uiTouchData); ok && td != nil {
				rt.CPU.SetD(0, td.PrevX)
				rt.CPU.SetD(1, td.PrevY)
				return
			}
		}
		rt.CPU.SetD(0, 0)
		rt.CPU.SetD(1, 0)
	})
	rt.AddMethod("UITouch", "phase", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*uiTouchData); ok && td != nil {
				rt.CPU.X[0] = uint64(td.Phase)
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("UITouch", "tapCount", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("UIEvent", "allTouches", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if s, ok := ho.Data.(uint64); ok {
				rt.CPU.X[0] = s
				return
			}
		}
		rt.CPU.X[0] = 0
	})

	// ---- EAGLContext, CAEAGLLayer, GLKView ----
	rt.RegisterHostClass("CAEAGLLayer", "CALayer")
	rt.RegisterHostClass("EAGLContext", "NSObject")
	rt.RegisterHostClass("GLKView", "UIView")
	rt.RegisterHostClass("GLKViewController", "UIViewController")

	var currentEAGL uint64
	rt.AddMethod("EAGLContext", "initWithAPI:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddClassMethod("EAGLContext", "setCurrentContext:", func(rt *objc.Runtime, self uint64, sel string) {
		currentEAGL = rt.CPU.X[2]
		rt.CPU.X[0] = 1
	})
	rt.AddClassMethod("EAGLContext", "currentContext", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = currentEAGL
	})
	rt.AddMethod("EAGLContext", "renderbufferStorage:fromDrawable:", func(rt *objc.Runtime, self uint64, sel string) {
		gl.Resize(e.SurfaceWidth, e.SurfaceHeight)
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("EAGLContext", "presentRenderbuffer:", func(rt *objc.Runtime, self uint64, sel string) {
		gl.SwapBuffers()
		rt.CPU.X[0] = 1
	})

	getGLK := func(self uint64) *glkViewData {
		if gv := e.GLKViews[self]; gv != nil {
			return gv
		}
		gv := &glkViewData{}
		e.GLKViews[self] = gv
		return gv
	}
	rt.AddMethod("GLKView", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		getGLK(self).Delegate = rt.CPU.X[2]
		e.ActiveGLKView = self
		if e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
	})
	rt.AddMethod("GLKView", "setContext:", func(rt *objc.Runtime, self uint64, sel string) {
		getGLK(self).Context = rt.CPU.X[2]
		e.ActiveGLKView = self
	})
	rt.AddMethod("GLKView", "drawableWidth", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = uint64(e.SurfaceWidth) })
	rt.AddMethod("GLKView", "drawableHeight", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = uint64(e.SurfaceHeight) })
	rt.AddMethod("GLKView", "display", func(rt *objc.Runtime, self uint64, sel string) {
		gv := getGLK(self)
		if gv.Delegate != 0 {
			rt.CallObjC(gv.Delegate, "glkView:drawInRect:", self)
			gl.SwapBuffers()
		}
	})

	// ---- CoreGraphics 2D Canvas C API ----
	var cgFillColor uint32 = 0xFFFFFFFF
	var cgStrokeColor uint32 = 0xFFFFFFFF
	var cgLineWidth float32 = 1.0
	rt.RegisterSymbol("_UIGraphicsGetCurrentContext", func(rt *objc.Runtime) { rt.CPU.X[0] = 0x77000001 })
	rt.RegisterSymbol("_CGContextSaveGState", func(rt *objc.Runtime) { e.Canvas2D.Save() })
	rt.RegisterSymbol("_CGContextRestoreGState", func(rt *objc.Runtime) { e.Canvas2D.Restore() })
	rt.RegisterSymbol("_CGContextTranslateCTM", func(rt *objc.Runtime) { e.Canvas2D.Translate(float32(rt.CPU.GetD(0)), float32(rt.CPU.GetD(1))) })
	rt.RegisterSymbol("_CGContextScaleCTM", func(rt *objc.Runtime) { e.Canvas2D.Scale(float32(rt.CPU.GetD(0)), float32(rt.CPU.GetD(1))) })
	rt.RegisterSymbol("_CGContextRotateCTM", func(rt *objc.Runtime) { e.Canvas2D.Rotate(float32(rt.CPU.GetD(0))) })
	rt.RegisterSymbol("_CGContextSetRGBFillColor", func(rt *objc.Runtime) {
		r := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(0))) * 255))
		g := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(1))) * 255))
		b := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(2))) * 255))
		a := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(3))) * 255))
		cgFillColor = (a << 24) | (r << 16) | (g << 8) | b
	})
	rt.RegisterSymbol("_CGContextSetRGBStrokeColor", func(rt *objc.Runtime) {
		r := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(0))) * 255))
		g := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(1))) * 255))
		b := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(2))) * 255))
		a := uint32(math.Round(math.Max(0, math.Min(1, rt.CPU.GetD(3))) * 255))
		cgStrokeColor = (a << 24) | (r << 16) | (g << 8) | b
	})
	rt.RegisterSymbol("_CGContextSetLineWidth", func(rt *objc.Runtime) { cgLineWidth = float32(rt.CPU.GetD(0)) })
	rt.RegisterSymbol("_CGContextFillRect", func(rt *objc.Runtime) {
		e.Canvas2D.DrawRect(float32(rt.CPU.GetD(0)), float32(rt.CPU.GetD(1)), float32(rt.CPU.GetD(2)), float32(rt.CPU.GetD(3)), cgFillColor, false, 0)
	})
	rt.RegisterSymbol("_CGContextStrokeRect", func(rt *objc.Runtime) {
		e.Canvas2D.DrawRect(float32(rt.CPU.GetD(0)), float32(rt.CPU.GetD(1)), float32(rt.CPU.GetD(2)), float32(rt.CPU.GetD(3)), cgStrokeColor, true, cgLineWidth)
	})
	rt.RegisterSymbol("_CGContextFillEllipseInRect", func(rt *objc.Runtime) {
		e.Canvas2D.DrawOval(float32(rt.CPU.GetD(0)), float32(rt.CPU.GetD(1)), float32(rt.CPU.GetD(2)), float32(rt.CPU.GetD(3)), cgFillColor, false, 0)
	})

	// ---- OpenGLES.framework C API (_gl*) ----
	argU64 := func(i int) uint64 {
		if i < 8 {
			return rt.CPU.X[i]
		}
		return rt.Mem.Read64(rt.CPU.SP + uint64(i-8)*8)
	}
	argU32 := func(i int) uint32 { return uint32(argU64(i)) }
	argI32 := func(i int) int32 { return int32(argU64(i)) }
	writeIDs := func(ptr uint64, ids []uint32) {
		if ptr == 0 {
			return
		}
		for i, id := range ids {
			rt.Mem.Write32(ptr+uint64(i)*4, id)
		}
	}
	readIDs := func(n int, ptr uint64) []uint32 {
		if n <= 0 || ptr == 0 {
			return nil
		}
		out := make([]uint32, n)
		for i := 0; i < n; i++ {
			out[i] = rt.Mem.Read32(ptr + uint64(i)*4)
		}
		return out
	}
	shaderTypes := make(map[uint32]uint32)
	strCache := make(map[string]uint64)
	cachedStr := func(s string) uint64 {
		if va, ok := strCache[s]; ok {
			return va
		}
		va := rt.Mem.AllocCString(s)
		strCache[s] = va
		return va
	}

	rt.RegisterSymbol("_glViewport", func(rt *objc.Runtime) { gl.Viewport(argI32(0), argI32(1), argI32(2), argI32(3)) })
	rt.RegisterSymbol("_glScissor", func(rt *objc.Runtime) { gl.Scissor(argI32(0), argI32(1), argI32(2), argI32(3)) })
	rt.RegisterSymbol("_glClearColor", func(rt *objc.Runtime) { gl.ClearColor(rt.CPU.GetS(0), rt.CPU.GetS(1), rt.CPU.GetS(2), rt.CPU.GetS(3)) })
	rt.RegisterSymbol("_glClearDepthf", func(rt *objc.Runtime) { gl.ClearDepthf(rt.CPU.GetS(0)) })
	rt.RegisterSymbol("_glClear", func(rt *objc.Runtime) { gl.Clear(argU32(0)) })
	rt.RegisterSymbol("_glEnable", func(rt *objc.Runtime) { gl.Enable(argU32(0)) })
	rt.RegisterSymbol("_glDisable", func(rt *objc.Runtime) { gl.Disable(argU32(0)) })
	rt.RegisterSymbol("_glBlendFunc", func(rt *objc.Runtime) { gl.BlendFunc(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glBlendFuncSeparate", func(rt *objc.Runtime) { gl.BlendFuncSeparate(argU32(0), argU32(1), argU32(2), argU32(3)) })
	rt.RegisterSymbol("_glDepthFunc", func(rt *objc.Runtime) { gl.DepthFunc(argU32(0)) })
	rt.RegisterSymbol("_glDepthMask", func(rt *objc.Runtime) { gl.DepthMask(argU32(0) != 0) })
	rt.RegisterSymbol("_glCullFace", func(rt *objc.Runtime) { gl.CullFace(argU32(0)) })
	rt.RegisterSymbol("_glFrontFace", func(rt *objc.Runtime) { gl.FrontFace(argU32(0)) })
	rt.RegisterSymbol("_glPixelStorei", func(rt *objc.Runtime) { gl.PixelStorei(argU32(0), argI32(1)) })
	rt.RegisterSymbol("_glFlush", func(rt *objc.Runtime) { gl.Flush() })
	rt.RegisterSymbol("_glFinish", func(rt *objc.Runtime) { gl.Finish() })

	rt.RegisterSymbol("_glGenBuffers", func(rt *objc.Runtime) { writeIDs(rt.CPU.X[1], gl.GenBuffers(int(argI32(0)))) })
	rt.RegisterSymbol("_glDeleteBuffers", func(rt *objc.Runtime) { gl.DeleteBuffers(readIDs(int(argI32(0)), rt.CPU.X[1])) })
	rt.RegisterSymbol("_glBindBuffer", func(rt *objc.Runtime) { gl.BindBuffer(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glBufferData", func(rt *objc.Runtime) {
		sz := int(rt.CPU.X[1])
		var data []byte
		if rt.CPU.X[2] != 0 && sz > 0 {
			data = rt.Mem.ReadBytes(rt.CPU.X[2], uint64(sz))
		}
		gl.BufferData(argU32(0), sz, data, argU32(3))
	})
	rt.RegisterSymbol("_glBufferSubData", func(rt *objc.Runtime) {
		sz := int(rt.CPU.X[2])
		if rt.CPU.X[3] != 0 && sz > 0 {
			gl.BufferSubData(argU32(0), int(rt.CPU.X[1]), rt.Mem.ReadBytes(rt.CPU.X[3], uint64(sz)))
		}
	})
	rt.RegisterSymbol("_glCreateShader", func(rt *objc.Runtime) {
		typ := argU32(0)
		id := gl.CreateShader(typ)
		shaderTypes[id] = typ
		rt.CPU.X[0] = uint64(id)
	})
	rt.RegisterSymbol("_glDeleteShader", func(rt *objc.Runtime) { gl.DeleteShader(argU32(0)) })
	rt.RegisterSymbol("_glShaderSource", func(rt *objc.Runtime) {
		id := argU32(0)
		cnt := int(argI32(1))
		strArr, lenArr := rt.CPU.X[2], rt.CPU.X[3]
		var sb strings.Builder
		for i := 0; i < cnt; i++ {
			sp := rt.Mem.Read64(strArr + uint64(i)*8)
			if sp == 0 {
				continue
			}
			l := int32(-1)
			if lenArr != 0 {
				l = int32(rt.Mem.Read32(lenArr + uint64(i)*4))
			}
			if l >= 0 {
				sb.Write(rt.Mem.ReadBytes(sp, uint64(l)))
			} else {
				sb.WriteString(rt.Mem.ReadCString(sp))
			}
		}
		gl.ShaderSource(id, sb.String(), shaderTypes[id])
	})
	rt.RegisterSymbol("_glCompileShader", func(rt *objc.Runtime) { gl.CompileShader(argU32(0)) })
	rt.RegisterSymbol("_glGetShaderiv", func(rt *objc.Runtime) {
		if rt.CPU.X[2] != 0 {
			rt.Mem.Write32(rt.CPU.X[2], uint32(gl.GetShaderiv(argU32(0), argU32(1))))
		}
	})
	rt.RegisterSymbol("_glCreateProgram", func(rt *objc.Runtime) { rt.CPU.X[0] = uint64(gl.CreateProgram()) })
	rt.RegisterSymbol("_glDeleteProgram", func(rt *objc.Runtime) { gl.DeleteProgram(argU32(0)) })
	rt.RegisterSymbol("_glAttachShader", func(rt *objc.Runtime) { gl.AttachShader(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glLinkProgram", func(rt *objc.Runtime) { gl.LinkProgram(argU32(0)) })
	rt.RegisterSymbol("_glGetProgramiv", func(rt *objc.Runtime) {
		if rt.CPU.X[2] != 0 {
			rt.Mem.Write32(rt.CPU.X[2], uint32(gl.GetProgramiv(argU32(0), argU32(1))))
		}
	})
	rt.RegisterSymbol("_glUseProgram", func(rt *objc.Runtime) { gl.UseProgram(argU32(0)) })
	rt.RegisterSymbol("_glBindAttribLocation", func(rt *objc.Runtime) { gl.BindAttribLocation(argU32(0), argU32(1), rt.Mem.ReadCString(rt.CPU.X[2])) })
	rt.RegisterSymbol("_glGetAttribLocation", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(gl.GetAttribLocation(argU32(0), rt.Mem.ReadCString(rt.CPU.X[1]))))
	})
	rt.RegisterSymbol("_glGetUniformLocation", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(gl.GetUniformLocation(argU32(0), rt.Mem.ReadCString(rt.CPU.X[1]))))
	})

	rt.RegisterSymbol("_glUniform1i", func(rt *objc.Runtime) { gl.Uniform1i(argI32(0), argI32(1)) })
	rt.RegisterSymbol("_glUniform1f", func(rt *objc.Runtime) { gl.Uniform1f(argI32(0), rt.CPU.GetS(0)) })
	rt.RegisterSymbol("_glUniform2f", func(rt *objc.Runtime) { gl.Uniform2f(argI32(0), rt.CPU.GetS(0), rt.CPU.GetS(1)) })
	rt.RegisterSymbol("_glUniform3f", func(rt *objc.Runtime) { gl.Uniform3f(argI32(0), rt.CPU.GetS(0), rt.CPU.GetS(1), rt.CPU.GetS(2)) })
	rt.RegisterSymbol("_glUniform4f", func(rt *objc.Runtime) {
		gl.Uniform4f(argI32(0), rt.CPU.GetS(0), rt.CPU.GetS(1), rt.CPU.GetS(2), rt.CPU.GetS(3))
	})
	rt.RegisterSymbol("_glUniformMatrix4fv", func(rt *objc.Runtime) {
		cnt := int(argI32(1))
		if cnt > 0 && rt.CPU.X[3] != 0 {
			gl.UniformMatrixBytes(gpu.OpUniformMatrix4fv, argI32(0), argU32(2) != 0, rt.Mem.ReadBytes(rt.CPU.X[3], uint64(cnt*64)))
		}
	})
	rt.RegisterSymbol("_glUniformMatrix3fv", func(rt *objc.Runtime) {
		cnt := int(argI32(1))
		if cnt > 0 && rt.CPU.X[3] != 0 {
			gl.UniformMatrixBytes(gpu.OpUniformMatrix3fv, argI32(0), argU32(2) != 0, rt.Mem.ReadBytes(rt.CPU.X[3], uint64(cnt*36)))
		}
	})

	rt.RegisterSymbol("_glGenVertexArrays", func(rt *objc.Runtime) { writeIDs(rt.CPU.X[1], gl.GenVertexArrays(int(argI32(0)))) })
	rt.RegisterSymbol("_glGenVertexArraysOES", func(rt *objc.Runtime) { writeIDs(rt.CPU.X[1], gl.GenVertexArrays(int(argI32(0)))) })
	rt.RegisterSymbol("_glBindVertexArray", func(rt *objc.Runtime) { gl.BindVertexArray(argU32(0)) })
	rt.RegisterSymbol("_glBindVertexArrayOES", func(rt *objc.Runtime) { gl.BindVertexArray(argU32(0)) })
	rt.RegisterSymbol("_glEnableVertexAttribArray", func(rt *objc.Runtime) { gl.EnableVertexAttribArray(argU32(0)) })
	rt.RegisterSymbol("_glDisableVertexAttribArray", func(rt *objc.Runtime) { gl.DisableVertexAttribArray(argU32(0)) })
	rt.RegisterSymbol("_glVertexAttribPointer", func(rt *objc.Runtime) {
		gl.VertexAttribPointer(argU32(0), argI32(1), argU32(2), argU32(3) != 0, argI32(4), rt.CPU.X[5])
	})
	rt.RegisterSymbol("_glVertexAttribDivisor", func(rt *objc.Runtime) { gl.VertexAttribDivisor(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glDrawArrays", func(rt *objc.Runtime) { gl.DrawArrays(argU32(0), argI32(1), argI32(2), gm) })
	rt.RegisterSymbol("_glDrawElements", func(rt *objc.Runtime) { gl.DrawElements(argU32(0), argI32(1), argU32(2), rt.CPU.X[3], gm) })
	rt.RegisterSymbol("_glDrawArraysInstanced", func(rt *objc.Runtime) { gl.DrawArraysInstanced(argU32(0), argI32(1), argI32(2), argI32(3), gm) })
	rt.RegisterSymbol("_glDrawElementsInstanced", func(rt *objc.Runtime) {
		gl.DrawElementsInstanced(argU32(0), argI32(1), argU32(2), rt.CPU.X[3], argI32(4), gm)
	})

	rt.RegisterSymbol("_glGenTextures", func(rt *objc.Runtime) { writeIDs(rt.CPU.X[1], gl.GenTextures(int(argI32(0)))) })
	rt.RegisterSymbol("_glDeleteTextures", func(rt *objc.Runtime) { gl.DeleteTextures(readIDs(int(argI32(0)), rt.CPU.X[1])) })
	rt.RegisterSymbol("_glActiveTexture", func(rt *objc.Runtime) { gl.ActiveTexture(argU32(0)) })
	rt.RegisterSymbol("_glBindTexture", func(rt *objc.Runtime) { gl.BindTexture(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glTexParameteri", func(rt *objc.Runtime) { gl.TexParameteri(argU32(0), argU32(1), argI32(2)) })
	rt.RegisterSymbol("_glGenerateMipmap", func(rt *objc.Runtime) { gl.GenerateMipmap(argU32(0)) })
	rt.RegisterSymbol("_glTexImage2D", func(rt *objc.Runtime) {
		w, h := argI32(3), argI32(4)
		pxPtr := argU64(8)
		var px []byte
		if pxPtr != 0 && w > 0 && h > 0 {
			px = rt.Mem.ReadBytes(pxPtr, uint64(w*h*4))
		}
		gl.TexImage2D(argU32(0), argI32(1), argU32(2), w, h, argI32(5), argU32(6), argU32(7), px)
	})
	rt.RegisterSymbol("_glGenFramebuffers", func(rt *objc.Runtime) { writeIDs(rt.CPU.X[1], gl.GenFramebuffers(int(argI32(0)))) })
	rt.RegisterSymbol("_glBindFramebuffer", func(rt *objc.Runtime) { gl.BindFramebuffer(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glFramebufferTexture2D", func(rt *objc.Runtime) { gl.FramebufferTexture2D(argU32(0), argU32(1), argU32(2), argU32(3), argI32(4)) })
	rt.RegisterSymbol("_glFramebufferRenderbuffer", func(rt *objc.Runtime) { gl.FramebufferRenderbuffer(argU32(0), argU32(1), argU32(2), argU32(3)) })
	rt.RegisterSymbol("_glCheckFramebufferStatus", func(rt *objc.Runtime) { rt.CPU.X[0] = uint64(gl.CheckFramebufferStatus(argU32(0))) })
	rt.RegisterSymbol("_glGenRenderbuffers", func(rt *objc.Runtime) { writeIDs(rt.CPU.X[1], gl.GenRenderbuffers(int(argI32(0)))) })
	rt.RegisterSymbol("_glBindRenderbuffer", func(rt *objc.Runtime) { gl.BindRenderbuffer(argU32(0), argU32(1)) })
	rt.RegisterSymbol("_glRenderbufferStorage", func(rt *objc.Runtime) { gl.RenderbufferStorage(argU32(0), argU32(1), argI32(2), argI32(3)) })
	rt.RegisterSymbol("_glGetError", func(rt *objc.Runtime) { rt.CPU.X[0] = uint64(gl.GetError()) })
	rt.RegisterSymbol("_glGetString", func(rt *objc.Runtime) { rt.CPU.X[0] = cachedStr(gl.GetString(argU32(0))) })
	rt.RegisterSymbol("_glGetIntegerv", func(rt *objc.Runtime) {
		vals := gl.GetIntegerv(argU32(0))
		if rt.CPU.X[1] != 0 {
			for i, v := range vals {
				rt.Mem.Write32(rt.CPU.X[1]+uint64(i)*4, uint32(v))
			}
		}
	})
}
