package harmony

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeDrawingCalls = map[string]bool{
	"OH_Drawing_BitmapCreate": true, "OH_Drawing_BitmapDestroy": true, "OH_Drawing_BitmapBuild": true,
	"OH_Drawing_BitmapGetWidth": true, "OH_Drawing_BitmapGetHeight": true, "OH_Drawing_BitmapGetPixels": true,
	"OH_Drawing_CanvasCreate": true, "OH_Drawing_CanvasDestroy": true, "OH_Drawing_CanvasBind": true,
	"OH_Drawing_CanvasClear": true, "OH_Drawing_CanvasDrawRect": true,
	"OH_Drawing_CanvasAttachBrush": true, "OH_Drawing_CanvasDetachBrush": true,
	"OH_Drawing_BrushCreate": true, "OH_Drawing_BrushDestroy": true,
	"OH_Drawing_BrushSetColor": true, "OH_Drawing_BrushGetColor": true,
	"OH_Drawing_BrushSetAntiAlias": true, "OH_Drawing_BrushIsAntiAlias": true,
	"OH_Drawing_RectCreate": true, "OH_Drawing_RectDestroy": true,
	"OH_Drawing_ColorSetArgb": true,
}

const (
	maxDrawingObjects = 512
	maxBitmapBytes    = 16 << 20
	maxDrawingWork    = 64 << 20
	drawingPixelsBase = 0x800000000

	drawingRGBA     = 4
	drawingBGRA     = 5
	drawingOpaque   = 1
	drawingPremul   = 2
	drawingUnpremul = 3
)

type nativeDrawingState struct {
	objects   map[uint64]any
	next      uint64
	nextPixel uint64
	bytes     uint64
	work      uint64
}

type drawingBitmap struct {
	width, height int
	format, alpha uint32
	addr          uint64
	pixels        []byte
}

type drawingBrush struct {
	color uint32
	aa    bool
}

type drawingRect struct {
	left, top, right, bottom float64
}

type drawingCanvas struct {
	bitmap uint64
	brush  drawingBrush
}

func (d *nativeDrawingState) add(object any) (uint64, error) {
	if len(d.objects) >= maxDrawingObjects {
		return 0, fmt.Errorf("drawing object limit exceeded")
	}
	if d.objects == nil {
		d.objects = make(map[uint64]any)
	}
	d.next += 16
	d.objects[d.next] = object
	return d.next, nil
}

func (m *nativeModule) freeDrawingBitmap(b *drawingBitmap) {
	if b.addr != 0 {
		m.cpu.Mem.Unmap(b.addr)
		n := uint64(len(b.pixels))
		m.drawing.bytes -= n
		m.rt.nativeBytes -= n
	}
	*b = drawingBitmap{}
}

func (m *nativeModule) buildDrawingBitmap(c *arm64.CPU, b *drawingBitmap) error {
	raw, ok := c.Mem.Slice(c.X[3], 8)
	if !ok {
		return fmt.Errorf("invalid bitmap format pointer")
	}
	format := binary.LittleEndian.Uint32(raw)
	alpha := binary.LittleEndian.Uint32(raw[4:])
	if format != drawingRGBA && format != drawingBGRA || alpha < drawingOpaque || alpha > drawingUnpremul {
		return fmt.Errorf("unsupported bitmap format (color %d, alpha %d)", format, alpha)
	}
	w, h := uint64(uint32(c.X[1])), uint64(uint32(c.X[2]))
	if w == 0 || h == 0 || w > maxBitmapBytes/4/h {
		return fmt.Errorf("invalid bitmap dimensions or bitmap memory limit exceeded")
	}
	n := w * h * 4
	if n > maxNativeBytes-(m.rt.nativeBytes-uint64(len(b.pixels))) {
		return fmt.Errorf("native memory limit exceeded")
	}
	if err := m.drawing.charge(n); err != nil {
		return err
	}
	m.freeDrawingBitmap(b)
	d := &m.drawing
	if d.nextPixel == 0 {
		d.nextPixel = drawingPixelsBase
	}
	b.width, b.height, b.format, b.alpha = int(w), int(h), format, alpha
	b.addr, b.pixels = d.nextPixel, make([]byte, n)
	d.nextPixel += (n + 4095) &^ 4095
	// Each buffer lives in a reclaimable guest mapping above the import trampolines.
	c.Mem.Map(b.addr, b.pixels, "mmap-fixed")
	d.bytes += n
	m.rt.nativeBytes += n
	return nil
}

func (d *nativeDrawingState) charge(n uint64) error {
	if n > maxDrawingWork-d.work {
		return fmt.Errorf("drawing work limit exceeded")
	}
	d.work += n
	return nil
}

func (m *nativeModule) draw(name string, c *arm64.CPU) error {
	d, x := &m.drawing, &c.X
	var err error
	switch name {
	case "OH_Drawing_BitmapCreate":
		x[0], err = d.add(&drawingBitmap{})
	case "OH_Drawing_CanvasCreate":
		x[0], err = d.add(&drawingCanvas{brush: drawingBrush{color: 0xff000000, aa: true}})
	case "OH_Drawing_BrushCreate":
		x[0], err = d.add(&drawingBrush{color: 0xff000000})
	case "OH_Drawing_RectCreate":
		r := drawingRect{float64(c.GetS(0)), float64(c.GetS(1)), float64(c.GetS(2)), float64(c.GetS(3))}
		x[0], err = d.add(&r)
	case "OH_Drawing_ColorSetArgb":
		x[0] = uint64(byte(x[0]))<<24 | uint64(byte(x[1]))<<16 | uint64(byte(x[2]))<<8 | uint64(byte(x[3]))
	default:
		handle := x[0]
		switch obj := d.objects[handle].(type) {
		case *drawingBitmap:
			switch name {
			case "OH_Drawing_BitmapDestroy":
				m.freeDrawingBitmap(obj)
				delete(d.objects, handle)
			case "OH_Drawing_BitmapBuild":
				return m.buildDrawingBitmap(c, obj)
			case "OH_Drawing_BitmapGetWidth":
				x[0] = uint64(obj.width)
			case "OH_Drawing_BitmapGetHeight":
				x[0] = uint64(obj.height)
			case "OH_Drawing_BitmapGetPixels":
				x[0] = obj.addr
			default:
				return fmt.Errorf("invalid drawing object type")
			}
		case *drawingBrush:
			switch name {
			case "OH_Drawing_BrushDestroy":
				delete(d.objects, handle)
			case "OH_Drawing_BrushSetColor":
				obj.color = uint32(x[1])
			case "OH_Drawing_BrushGetColor":
				x[0] = uint64(obj.color)
			case "OH_Drawing_BrushSetAntiAlias":
				obj.aa = byte(x[1]) != 0
			case "OH_Drawing_BrushIsAntiAlias":
				x[0] = 0
				if obj.aa {
					x[0] = 1
				}
			default:
				return fmt.Errorf("invalid drawing object type")
			}
		case *drawingRect:
			if name != "OH_Drawing_RectDestroy" {
				return fmt.Errorf("invalid drawing object type")
			}
			delete(d.objects, handle)
		case *drawingCanvas:
			if name == "OH_Drawing_CanvasDestroy" {
				delete(d.objects, handle)
				return nil
			}
			return m.drawOnCanvas(name, obj, x[1])
		default:
			return fmt.Errorf("invalid or destroyed drawing object")
		}
	}
	return err
}

func (m *nativeModule) drawOnCanvas(name string, canvas *drawingCanvas, arg uint64) error {
	d := &m.drawing
	switch name {
	case "OH_Drawing_CanvasBind":
		b, ok := d.objects[arg].(*drawingBitmap)
		if !ok || b.addr == 0 {
			return fmt.Errorf("expected an initialized drawing bitmap")
		}
		canvas.bitmap = arg
	case "OH_Drawing_CanvasAttachBrush":
		brush, ok := d.objects[arg].(*drawingBrush)
		if !ok {
			return fmt.Errorf("invalid drawing brush")
		}
		canvas.brush = *brush
	case "OH_Drawing_CanvasDetachBrush":
		canvas.brush = drawingBrush{color: 0xff000000, aa: true}
	case "OH_Drawing_CanvasClear", "OH_Drawing_CanvasDrawRect":
		b, ok := d.objects[canvas.bitmap].(*drawingBitmap)
		if !ok || b.addr == 0 {
			return fmt.Errorf("drawing canvas has no live bitmap")
		}
		if name == "OH_Drawing_CanvasClear" {
			if err := d.charge(uint64(len(b.pixels))); err != nil {
				return err
			}
			pixel := b.color(uint32(arg))
			b.fill(0, 0, b.width, b.height, b.encode(pixel))
			return nil
		}
		r, ok := d.objects[arg].(*drawingRect)
		if !ok {
			return fmt.Errorf("invalid drawing rectangle")
		}
		return d.rect(b, *r, canvas.brush)
	default:
		return fmt.Errorf("invalid drawing object type")
	}
	return nil
}

// color splits the API's ARGB integer into the bitmap's byte order.
func (b *drawingBitmap) color(argb uint32) [4]int {
	r, g, bl, a := int(byte(argb>>16)), int(byte(argb>>8)), int(byte(argb)), int(argb>>24)
	if b.format == drawingBGRA {
		r, bl = bl, r
	}
	return [4]int{r, g, bl, a}
}

func (b *drawingBitmap) encode(color [4]int) uint32 {
	switch b.alpha {
	case drawingOpaque:
		color[3] = 255
	case drawingPremul:
		for i := 0; i < 3; i++ {
			color[i] = (color[i]*color[3] + 127) / 255
		}
	}
	return uint32(color[0] | color[1]<<8 | color[2]<<16 | color[3]<<24)
}

func (b *drawingBitmap) fill(x0, y0, x1, y1 int, color uint32) {
	for y := y0; y < y1; y++ {
		row := b.pixels[(y*b.width+x0)*4 : (y*b.width+x1)*4]
		for x := 0; x < len(row); x += 4 {
			binary.LittleEndian.PutUint32(row[x:], color)
		}
	}
}

func (d *nativeDrawingState) rect(b *drawingBitmap, r drawingRect, brush drawingBrush) error {
	if math.IsNaN(r.left) || math.IsNaN(r.top) || math.IsNaN(r.right) || math.IsNaN(r.bottom) {
		return fmt.Errorf("invalid rectangle coordinates")
	}
	r.left = max(0, r.left)
	r.top = max(0, r.top)
	r.right = min(float64(b.width), r.right)
	r.bottom = min(float64(b.height), r.bottom)
	if r.left >= r.right || r.top >= r.bottom || brush.color>>24 == 0 {
		return nil
	}
	var x0, y0, x1, y1 int
	if brush.aa {
		x0, y0, x1, y1 = int(r.left), int(r.top), int(math.Ceil(r.right)), int(math.Ceil(r.bottom))
	} else {
		x0, y0 = int(math.Floor(r.left+0.5)), int(math.Floor(r.top+0.5))
		x1, y1 = int(math.Floor(r.right+0.5)), int(math.Floor(r.bottom+0.5))
	}
	if err := d.charge(uint64((x1-x0)*(y1-y0)) * 4); err != nil {
		return err
	}
	color := b.color(brush.color)
	fractional := brush.aa && (r.left != float64(x0) || r.top != float64(y0) ||
		r.right != float64(x1) || r.bottom != float64(y1))
	if color[3] == 255 && !fractional {
		b.fill(x0, y0, x1, y1, b.encode(color))
		return nil
	}
	for y := y0; y < y1; y++ {
		row := b.pixels[(y*b.width+x0)*4 : (y*b.width+x1)*4]
		for x := x0; x < x1; x++ {
			a := color[3]
			if fractional {
				w := min(float64(x+1), r.right) - max(float64(x), r.left)
				h := min(float64(y+1), r.bottom) - max(float64(y), r.top)
				a = int(float64(a)*w*h + 0.5)
			}
			b.blend(row[(x-x0)*4:], color, a)
		}
	}
	return nil
}

func (b *drawingBitmap) blend(dst []byte, src [4]int, a int) {
	if a == 0 {
		return
	}
	inv := 255 - a
	dstA := int(dst[3])
	if b.alpha == drawingUnpremul {
		weightedDst := dstA * inv
		outA := a*255 + weightedDst
		for i := 0; i < 3; i++ {
			dst[i] = byte((src[i]*a*255 + int(dst[i])*weightedDst + outA/2) / outA)
		}
	} else {
		for i := 0; i < 3; i++ {
			dst[i] = byte((src[i]*a + int(dst[i])*inv + 127) / 255)
		}
	}
	dst[3] = byte(a + (dstA*inv+127)/255)
	if b.alpha == drawingOpaque {
		dst[3] = 255
	}
}
