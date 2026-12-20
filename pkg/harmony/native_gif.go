package harmony

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"io"
)

const (
	nativeGIFMaxFrames  = 1024
	nativeGIFFrameBytes = 64 // Retained Go metadata per frame, including padding.
)

type nativeGIFFrame struct {
	rect                image.Rectangle
	start, end, control int
	delay               uint16
	disposal            byte
	transparent         bool
}

func gifColorTableSize(flags byte) int {
	if flags&0x80 == 0 {
		return 0
	}
	return 3 << (1 + (flags & 7))
}

// Read the GIF container without inflating frame pixels. Offsets let the
// standard library decode a single frame at a time using the original header.
func (src *nativeImageSource) scanGIF(metadataBudget uint64) uint64 {
	data := src.data
	le := binary.LittleEndian
	if len(data) < 13 {
		return imageDecodeFailed
	}
	src.gifHeader = 13 + gifColorTableSize(data[10])
	capacity := int(min(nativeGIFMaxFrames, metadataBudget/nativeGIFFrameBytes))
	pos := src.gifHeader
	control := 0
	skipBlocks := func() bool {
		for pos < len(data) {
			n := int(data[pos])
			pos++
			if n == 0 {
				return true
			}
			pos += n
		}
		return false
	}
	for pos < len(data) {
		start := pos
		block := data[pos]
		pos++
		switch block {
		case 0x3b: // Trailer.
			if len(src.gifFrames) != 0 {
				return 0
			}
			return imageDecodeFailed
		case 0x21: // Extension.
			if pos == len(data) {
				return imageDecodeFailed
			}
			label := data[pos]
			pos++
			if label == 0xf9 {
				if len(data)-pos < 6 || data[pos] != 4 || data[pos+5] != 0 {
					return imageDecodeFailed
				}
				control = start
			}
			if !skipBlocks() {
				return imageDecodeFailed
			}
			if label == 0x01 { // A plain-text rendering block consumes its graphic control.
				control = 0
			}
		case 0x2c: // Image descriptor.
			if len(data)-pos < 9 {
				return imageDecodeFailed
			}
			x, y := int(le.Uint16(data[pos:])), int(le.Uint16(data[pos+2:]))
			w, h := int(le.Uint16(data[pos+4:])), int(le.Uint16(data[pos+6:]))
			if w == 0 || h == 0 || x+w > src.width || y+h > src.height {
				return imageDecodeFailed
			}
			pos += 9 + gifColorTableSize(data[pos+8])
			if pos >= len(data) || data[pos] < 2 || data[pos] > 8 {
				return imageDecodeFailed
			}
			pos++ // LZW minimum code size.
			if !skipBlocks() {
				return imageDecodeFailed
			}
			if len(src.gifFrames) >= nativeGIFMaxFrames {
				return imageSourceTooLarge
			}
			if len(src.gifFrames) >= capacity {
				return imageSourceAllocFailed
			}
			if len(src.gifFrames) == cap(src.gifFrames) {
				next := make([]nativeGIFFrame, len(src.gifFrames), min(capacity, max(1, cap(src.gifFrames)*2)))
				copy(next, src.gifFrames)
				src.gifFrames = next
			}
			frame := nativeGIFFrame{rect: image.Rect(x, y, x+w, y+h), start: start, end: pos, control: control}
			if control != 0 {
				flags := data[control+3]
				frame.delay = le.Uint16(data[control+4:])
				frame.disposal, frame.transparent = (flags>>2)&7, flags&1 != 0
			}
			src.gifFrames = append(src.gifFrames, frame)
			control = 0
		default:
			return imageDecodeFailed
		}
	}
	return imageDecodeFailed
}

// A full opaque frame replaces every prior pixel unless it is disposed
// back to the previous canvas before the requested frame is shown.
func (src *nativeImageSource) gifStart(index uint32) int {
	bounds := image.Rect(0, 0, src.width, src.height)
	for i := int(index); i > 0; i-- {
		frame := src.gifFrames[i]
		if frame.rect != bounds {
			continue
		}
		if i < int(index) {
			if frame.disposal == gif.DisposalPrevious {
				continue
			}
			if frame.disposal == gif.DisposalBackground {
				return i
			}
		}
		if !frame.transparent {
			return i
		}
	}
	return 0
}

func (src *nativeImageSource) gifBudget(index uint32) (scratch, work uint64) {
	var maxPixels uint64
	for i := src.gifStart(index); i <= int(index); i++ {
		frame := src.gifFrames[i]
		pixels := uint64(frame.rect.Dx() * frame.rect.Dy())
		if i < int(index) && frame.disposal == gif.DisposalPrevious {
			continue
		}
		work += pixels * 4
		if i == int(index) || frame.disposal != gif.DisposalBackground {
			maxPixels = max(maxPixels, pixels)
			work += uint64(frame.end-frame.start) + (8 << 10)
		}
	}
	// The paletted frame and an interlacing copy can coexist with the canvas.
	return uint64(src.width*src.height)*4 + maxPixels*2, work
}

func (src *nativeImageSource) decodeGIF(index uint32) (image.Image, error) {
	header := src.data[:src.gifHeader]
	canvas := image.NewRGBA(image.Rect(0, 0, src.width, src.height))
	var background color.RGBA
	if off := 13 + 3*int(header[11]); off+3 <= len(header) {
		background = color.RGBA{R: header[off], G: header[off+1], B: header[off+2], A: 255}
	}
	if !src.gifFrames[0].transparent && background.A != 0 {
		draw.Draw(canvas, canvas.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	}
	for i := src.gifStart(index); i <= int(index); i++ {
		frame := src.gifFrames[i]
		if i < int(index) {
			// Previous restores the canvas as it was before this frame.
			// Background leaves only the background in the updated rectangle.
			switch frame.disposal {
			case gif.DisposalPrevious:
				continue
			case gif.DisposalBackground:
				fill := background
				if frame.transparent {
					fill = color.RGBA{}
				}
				draw.Draw(canvas, frame.rect, image.NewUniform(fill), image.Point{}, draw.Src)
				continue
			}
		}
		var control []byte
		if frame.control != 0 {
			control = src.data[frame.control : frame.control+8]
		}
		img, err := gif.Decode(io.MultiReader(bytes.NewReader(header), bytes.NewReader(control), bytes.NewReader(src.data[frame.start:frame.end])))
		if err != nil {
			return nil, err
		}
		draw.Draw(canvas, frame.rect, img, frame.rect.Min, draw.Over)
	}
	return canvas, nil
}
