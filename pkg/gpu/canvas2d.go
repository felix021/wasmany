package gpu

import (
	"sync"
)

// Compact binary 2D Canvas opcodes shared 1:1 with web/runtime/gpu-canvas2d.js.
// Powers Android Canvas/SurfaceView/View.onDraw AND iOS CoreGraphics (CGContext)/CALayer.
const (
	C2DResize        uint16 = 1  // i32 w, h
	C2DClear         uint16 = 2  // u32 argb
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
	c.CommandCount++
}

func (c *Canvas2D) Restore() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DRestore)
	c.CommandCount++
}

func (c *Canvas2D) Translate(dx, dy float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DTranslate)
	c.w.F32(dx)
	c.w.F32(dy)
	c.CommandCount++
}

func (c *Canvas2D) Scale(sx, sy float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DScale)
	c.w.F32(sx)
	c.w.F32(sy)
	c.CommandCount++
}

func (c *Canvas2D) Rotate(rad float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.w.Op(C2DRotate)
	c.w.F32(rad)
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
	c.CommandCount++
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
