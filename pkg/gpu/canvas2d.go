package gpu

import (
	"math"
	"sync"
)

// Compact binary 2D Canvas opcodes shared 1:1 with web/runtime/gpu-canvas2d.js.
// Powers Android Canvas/SurfaceView/View.onDraw AND iOS CoreGraphics (CGContext)/CALayer.
const (
	C2DResize        uint16 = 1 // i32 w, h
	C2DClear         uint16 = 2 // u32 argb
	C2DSave          uint16 = 3
	C2DRestore       uint16 = 4
	C2DTranslate     uint16 = 5  // f32 dx, dy
	C2DScale         uint16 = 6  // f32 sx, sy
	C2DRotate        uint16 = 7  // f32 rad
	C2DClipRect      uint16 = 8  // f32 x, y, w, h
	C2DDrawRect      uint16 = 9  // f32 x, y, w, h, u32 argb, u8 style (0=fill,1=stroke), f32 strokeW
	C2DDrawRoundRect uint16 = 10 // f32 x, y, w, h, rx, ry, u32 argb, u8 style, f32 strokeW
	C2DDrawCircle    uint16 = 11 // f32 cx, cy, r, u32 argb, u8 style, f32 strokeW
	C2DDrawOval      uint16 = 12 // f32 x, y, w, h, u32 argb, u8 style, f32 strokeW
	C2DDrawLine      uint16 = 13 // f32 x0, y0, x1, y1, u32 argb, f32 strokeW
	C2DDrawArc       uint16 = 14 // f32 x, y, w, h, startDeg, sweepDeg, u8 useCenter, u32 argb, u8 style, f32 strokeW
	C2DDrawText      uint16 = 15 // f32 x, y, sizePx, u32 argb, u8 align (0=left,1=center,2=right), u8 bold, string text
	C2DUploadBitmap  uint16 = 16 // u32 bmpId, i32 w, h, bytes (RGBA8888)
	C2DDrawBitmap    uint16 = 17 // u32 bmpId, f32 sx, sy, sw, sh, dx, dy, dw, dh, f32 alpha
	C2DDrawPath      uint16 = 18 // u32 argb, u8 style, f32 strokeW, u32 verbCount, [u8 verb (0=M,1=L,2=Q,3=C,4=Z), f32...]
	C2DPresent       uint16 = 19 // end-of-frame present
	C2DConcat        uint16 = 20 // f32 a, b, c, d, e, f (Canvas2D transform() order)
	C2DStroke        uint16 = 22 // u8 cap (0=butt,1=round,2=square), u8 join (0=miter,1=round,2=bevel), f32 miterLimit
	C2DClipPath      uint16 = 21 // u8 evenOdd, u32 verbCount, verbs as in C2DDrawPath
)

// Canvas2DSink receives batched 2D Canvas command buffers (one flush per frame).
type Canvas2DSink interface {
	Flush2D(cmdBytes []byte)
}

// Canvas2D encodes Android Canvas / iOS CGContext draw calls into a binary batch.
type Canvas2D struct {
	mu           sync.Mutex
	sink         Canvas2DSink
	w            CmdWriter
	Width        int32
	Height       int32
	nextBmpID    uint32
	FrameCount   uint64
	CommandCount uint64
	parent       *Canvas2D // owner of the bitmap ids of a recorder
	state        canvasState
	stack        []canvasState
}

// canvasState mirrors what the renderer's context holds, for the callers that
// read it back (Canvas.getMatrix, getSaveCount, getClipBounds).
type canvasState struct {
	m       [6]float64 // a, b, c, d, e, f; the zero value stands for identity
	set     bool
	clip    [4]float64 // device-space bounds l, t, r, b
	clipped bool
	stroke  strokeStyle
}

// strokeStyle's zero value is butt caps and miter joins with the default limit.
type strokeStyle struct {
	cap, join uint8
	miter     float32
}

const defaultMiter = 4 // android.graphics.Paint's default

func (s *canvasState) matrix() [6]float64 {
	if !s.set {
		return [6]float64{1, 0, 0, 1, 0, 0}
	}
	return s.m
}

func (s *canvasState) concat(n [6]float64) {
	m := s.matrix()
	s.m = [6]float64{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5]}
	s.set = true
}

func mapBounds(m [6]float64, r [4]float64) [4]float64 {
	var o [4]float64
	for i, p := range [4][2]float64{{r[0], r[1]}, {r[2], r[1]}, {r[0], r[3]}, {r[2], r[3]}} {
		x, y := m[0]*p[0]+m[2]*p[1]+m[4], m[1]*p[0]+m[3]*p[1]+m[5]
		if i == 0 {
			o = [4]float64{x, y, x, y}
			continue
		}
		o = [4]float64{min(o[0], x), min(o[1], y), max(o[2], x), max(o[3], y)}
	}
	return o
}

func (s *canvasState) clipTo(l, t, r, b float64) {
	n := mapBounds(s.matrix(), [4]float64{min(l, r), min(t, b), max(l, r), max(t, b)})
	if s.clipped {
		n = [4]float64{max(n[0], s.clip[0]), max(n[1], s.clip[1]), min(n[2], s.clip[2]), min(n[3], s.clip[3])}
	}
	s.clip, s.clipped = n, true
}

// NewRecorder returns a canvas whose commands are kept for Play instead of
// being presented. Bitmaps go to c, so their ids stay valid on both.
func (c *Canvas2D) NewRecorder(width, height int32) *Canvas2D {
	return &Canvas2D{Width: width, Height: height, parent: c}
}

// Recording returns a copy of the commands, closing every save left open.
func (c *Canvas2D) Recording() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := CmdWriter{Buf: append([]byte(nil), c.w.Buf...)}
	for range c.stack {
		w.Op(C2DRestore)
	}
	return w.Buf
}

// Play appends a Recording inside its own save/restore pair.
func (c *Canvas2D) Play(commands []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DSave)
	if c.state.stroke != (strokeStyle{}) {
		c.writeStroke(strokeStyle{})
	}
	c.w.Buf = append(c.w.Buf, commands...)
	c.w.Op(C2DRestore)
	c.CommandCount++
}

// SaveCount is 1 for a canvas without open saves, as on Android.
func (c *Canvas2D) SaveCount() int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int32(len(c.stack)) + 1
}

// Matrix returns the current transform in Canvas2D order (a, b, c, d, e, f).
func (c *Canvas2D) Matrix() [6]float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.matrix()
}

// ClipBounds returns the bounds of the clip in local coordinates. It is empty
// (all zero) when nothing is visible or the transform has no inverse.
func (c *Canvas2D) ClipBounds() (l, t, r, b float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := [4]float64{0, 0, float64(c.Width), float64(c.Height)}
	if s := c.state; s.clipped {
		d = [4]float64{max(d[0], s.clip[0]), max(d[1], s.clip[1]), min(d[2], s.clip[2]), min(d[3], s.clip[3])}
	}
	m := c.state.matrix()
	det := m[0]*m[3] - m[1]*m[2]
	if d[0] >= d[2] || d[1] >= d[3] || det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return 0, 0, 0, 0
	}
	o := mapBounds([6]float64{m[3] / det, -m[1] / det, -m[2] / det, m[0] / det,
		(m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det}, d)
	return o[0], o[1], o[2], o[3]
}

// SetStroke selects caps, joins and miter limit for the following strokes. Like
// the transform it belongs to the save/restore state.
func (c *Canvas2D) SetStroke(cap, join uint8, miter float32) {
	n := strokeStyle{cap: cap, join: join, miter: miter}
	if !(miter > 0) || miter == defaultMiter || join != 0 {
		n.miter = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.stroke != n {
		c.state.stroke = n
		c.writeStroke(n)
	}
}

func (c *Canvas2D) writeStroke(n strokeStyle) {
	if n.miter <= 0 {
		n.miter = defaultMiter
	}
	c.w.Op(C2DStroke)
	c.w.U8(n.cap)
	c.w.U8(n.join)
	c.w.F32(n.miter)
}

// Concat multiplies the transform by a, b, c, d, e, f (Canvas2D order).
func (c *Canvas2D) Concat(m [6]float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DConcat)
	for _, x := range m {
		c.w.F32(float32(x))
	}
	c.state.concat(m)
	c.CommandCount++
}

// ClipPath intersects the clip with a path. The renderer clips exactly; the
// bounds reported by ClipBounds use the path's control points.
func (c *Canvas2D) ClipPath(verbs []PathVerb, evenOdd bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DClipPath)
	c.w.Bool(evenOdd)
	c.writeVerbs(verbs)
	var l, t, r, b float64
	first := true
	for _, v := range verbs {
		if v.Op > 4 {
			continue
		}
		for i := 0; i < [...]int{2, 2, 4, 6, 0}[v.Op]; i += 2 {
			x, y := float64(v.Args[i]), float64(v.Args[i+1])
			if first {
				l, t, r, b, first = x, y, x, y, false
			}
			l, t, r, b = min(l, x), min(t, y), max(r, x), max(b, y)
		}
	}
	c.state.clipTo(l, t, r, b)
	c.CommandCount++
}

func NewCanvas2D(sink Canvas2DSink, width, height int32) *Canvas2D {
	if width <= 0 {
		width = 390
	}
	if height <= 0 {
		height = 734
	}
	return &Canvas2D{
		sink:      sink,
		Width:     width,
		Height:    height,
		nextBmpID: 1,
		w:         CmdWriter{Buf: make([]byte, 0, 16*1024)},
	}
}

func (c *Canvas2D) SetSink(s Canvas2DSink) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sink = s
}

func (c *Canvas2D) Resize(w, h int32) {
	if w <= 0 || h <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if w != c.Width || h != c.Height {
		// Resizing an HTML5 canvas resets its 2D context state and stack.
		c.state = canvasState{}
		c.stack = c.stack[:0]
	}
	c.Width = w
	c.Height = h
	c.w.Op(C2DResize)
	c.w.I32(w)
	c.w.I32(h)
}

func (c *Canvas2D) Clear(argb uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DClear)
	c.w.U32(argb)
	c.CommandCount++
}

func (c *Canvas2D) Save() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DSave)
	c.stack = append(c.stack, c.state)
	c.CommandCount++
}

func (c *Canvas2D) Restore() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.stack); n > 0 {
		c.state, c.stack = c.stack[n-1], c.stack[:n-1]
	} else if c.parent != nil {
		return // must not pop a save of the canvas it is played on
	}
	c.w.Op(C2DRestore)
	c.CommandCount++
}

func (c *Canvas2D) Translate(dx, dy float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DTranslate)
	c.w.F32(dx)
	c.w.F32(dy)
	c.state.concat([6]float64{1, 0, 0, 1, float64(dx), float64(dy)})
	c.CommandCount++
}

func (c *Canvas2D) Scale(sx, sy float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DScale)
	c.w.F32(sx)
	c.w.F32(sy)
	c.state.concat([6]float64{float64(sx), 0, 0, float64(sy), 0, 0})
	c.CommandCount++
}

func (c *Canvas2D) Rotate(rad float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DRotate)
	c.w.F32(rad)
	sin, cos := math.Sincos(float64(rad))
	c.state.concat([6]float64{cos, sin, -sin, cos, 0, 0})
	c.CommandCount++
}

func (c *Canvas2D) ClipRect(x, y, w, h float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DClipRect)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(w)
	c.w.F32(h)
	c.state.clipTo(float64(x), float64(y), float64(x+w), float64(y+h))
	c.CommandCount++
}

func (c *Canvas2D) DrawRect(x, y, w, h float32, argb uint32, stroke bool, strokeW float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawRect)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(w)
	c.w.F32(h)
	c.w.U32(argb)
	c.w.Bool(stroke)
	c.w.F32(strokeW)
	c.CommandCount++
}

func (c *Canvas2D) DrawRoundRect(x, y, w, h, rx, ry float32, argb uint32, stroke bool, strokeW float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawRoundRect)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(w)
	c.w.F32(h)
	c.w.F32(rx)
	c.w.F32(ry)
	c.w.U32(argb)
	c.w.Bool(stroke)
	c.w.F32(strokeW)
	c.CommandCount++
}

func (c *Canvas2D) DrawCircle(cx, cy, r float32, argb uint32, stroke bool, strokeW float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawCircle)
	c.w.F32(cx)
	c.w.F32(cy)
	c.w.F32(r)
	c.w.U32(argb)
	c.w.Bool(stroke)
	c.w.F32(strokeW)
	c.CommandCount++
}

func (c *Canvas2D) DrawOval(x, y, w, h float32, argb uint32, stroke bool, strokeW float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawOval)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(w)
	c.w.F32(h)
	c.w.U32(argb)
	c.w.Bool(stroke)
	c.w.F32(strokeW)
	c.CommandCount++
}

func (c *Canvas2D) DrawLine(x0, y0, x1, y1 float32, argb uint32, strokeW float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawLine)
	c.w.F32(x0)
	c.w.F32(y0)
	c.w.F32(x1)
	c.w.F32(y1)
	c.w.U32(argb)
	c.w.F32(strokeW)
	c.CommandCount++
}

func (c *Canvas2D) DrawArc(x, y, w, h, startDeg, sweepDeg float32, useCenter bool, argb uint32, stroke bool, strokeW float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawArc)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(w)
	c.w.F32(h)
	c.w.F32(startDeg)
	c.w.F32(sweepDeg)
	c.w.Bool(useCenter)
	c.w.U32(argb)
	c.w.Bool(stroke)
	c.w.F32(strokeW)
	c.CommandCount++
}

func (c *Canvas2D) DrawText(text string, x, y, sizePx float32, argb uint32, align uint8, bold bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawText)
	c.w.F32(x)
	c.w.F32(y)
	c.w.F32(sizePx)
	c.w.U32(argb)
	c.w.U8(align)
	c.w.Bool(bold)
	c.w.String(text)
	c.CommandCount++
}

func (c *Canvas2D) UploadBitmap(w, h int32, rgba []byte) uint32 {
	if c.parent != nil {
		return c.parent.UploadBitmap(w, h, rgba)
	}
	if w <= 0 || h <= 0 || len(rgba) < int(w*h*4) {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextBmpID
	c.nextBmpID++
	c.w.Op(C2DUploadBitmap)
	c.w.U32(id)
	c.w.I32(w)
	c.w.I32(h)
	c.w.Bytes(rgba[:w*h*4])
	c.CommandCount++
	return id
}

func (c *Canvas2D) DrawBitmap(bmpID uint32, sx, sy, sw, sh, dx, dy, dw, dh, alpha float32) {
	if bmpID == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawBitmap)
	c.w.U32(bmpID)
	c.w.F32(sx)
	c.w.F32(sy)
	c.w.F32(sw)
	c.w.F32(sh)
	c.w.F32(dx)
	c.w.F32(dy)
	c.w.F32(dw)
	c.w.F32(dh)
	c.w.F32(alpha)
	c.CommandCount++
}

type PathVerb struct {
	Op   uint8 // 0=MoveTo(2), 1=LineTo(2), 2=QuadTo(4), 3=CubicTo(6), 4=Close(0)
	Args [6]float32
}

func (c *Canvas2D) DrawPath(verbs []PathVerb, argb uint32, stroke bool, strokeW float32) {
	if len(verbs) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DDrawPath)
	c.w.U32(argb)
	c.w.Bool(stroke)
	c.w.F32(strokeW)
	c.writeVerbs(verbs)
	c.CommandCount++
}

func (c *Canvas2D) writeVerbs(verbs []PathVerb) {
	c.w.U32(uint32(len(verbs)))
	for _, v := range verbs {
		c.w.U8(v.Op)
		switch v.Op {
		case 0, 1:
			c.w.F32(v.Args[0])
			c.w.F32(v.Args[1])
		case 2:
			for i := 0; i < 4; i++ {
				c.w.F32(v.Args[i])
			}
		case 3:
			for i := 0; i < 6; i++ {
				c.w.F32(v.Args[i])
			}
		}
	}
}

func (c *Canvas2D) Present() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.w.Len() == 0 {
		return
	}
	c.w.Op(C2DPresent)
	c.FrameCount++
	if c.sink != nil {
		c.sink.Flush2D(c.w.Buf)
	}
	c.w.Reset()
}
