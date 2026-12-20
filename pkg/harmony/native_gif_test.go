package harmony

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

func animationGIF(t *testing.T, frames int) []byte {
	t.Helper()
	palette := color.Palette{color.RGBA{}, color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	animation := &gif.GIF{Config: image.Config{ColorModel: palette, Width: 3, Height: 2}}
	rects := []image.Rectangle{image.Rect(0, 0, 3, 2), image.Rect(0, 0, 2, 1), image.Rect(1, 0, 3, 1), image.Rect(2, 1, 3, 2)}
	pixels := [][]byte{{1, 1, 0, 1, 1, 1}, {2, 0}, {2, 0}, {3}}
	disposal := []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground, gif.DisposalNone}
	for i := range frames {
		j := i % len(rects)
		frame := image.NewPaletted(rects[j], palette)
		copy(frame.Pix, pixels[j])
		animation.Image = append(animation.Image, frame)
		animation.Delay = append(animation.Delay, j+1)
		animation.Disposal = append(animation.Disposal, disposal[j])
	}
	var encoded bytes.Buffer
	if err := gif.EncodeAll(&encoded, animation); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func TestNativeGIFFrameComposition(t *testing.T) {
	m, out, _ := newNapiRefModule(t)
	c := m.cpu
	data := animationGIF(t, 4)
	buffer := c.Mem.Malloc(uint64(len(data)))
	c.Mem.WriteBytes(buffer, data)
	call := func(name string, want uint64, args ...uint64) {
		t.Helper()
		clear(c.X[:])
		copy(c.X[:], args)
		if got := m.imageStatus(name, c); got != want {
			t.Fatalf("%s = %d, want %d", name, got, want)
		}
	}
	call("OH_ImageSourceNative_CreateFromData", 0, buffer, uint64(len(data)), out)
	source := c.Mem.Read64(out)
	charged := m.rt.nativeBytes
	if charged <= uint64(len(data)) {
		t.Fatal("frame metadata was not counted in the memory budget")
	}
	c.Mem.WriteBytes(buffer, make([]byte, len(data)))
	call("OH_ImageSourceNative_GetFrameCount", 0, source, out)
	if count := c.Mem.Read32(out); count != 4 {
		t.Fatalf("frame count %d", count)
	}
	c.Mem.Write32(out, 65535)
	call("OH_ImageSourceNative_GetDelayTimeList", imageBadParameter, source, out, 3)
	if c.Mem.Read32(out) != 65535 {
		t.Fatal("short delay array was partially filled")
	}
	delay := c.Mem.Malloc(20)
	c.Mem.Write32(delay+16, 65535)
	call("OH_ImageSourceNative_GetDelayTimeList", 0, source, delay, 5)
	for i, want := range []uint32{10, 20, 30, 40, 65535} {
		if got := c.Mem.Read32(delay + uint64(i)*4); got != want {
			t.Fatalf("delay %d = %d ms, want %d", i, got, want)
		}
	}
	call("OH_DecodingOptions_Create", 0, out)
	options := c.Mem.Read64(out)
	red, green, blue, transparent := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}, color.RGBA{}
	wantPixels := [][]color.RGBA{
		{red, red, transparent, red, red, red},
		{green, red, transparent, red, red, red},
		{red, green, transparent, red, red, red},
		{red, transparent, transparent, red, red, blue},
	}
	for _, i := range []int{3, 0, 2, 1} {
		call("OH_DecodingOptions_SetIndex", 0, options, uint64(i))
		call("OH_ImageSourceNative_CreatePixelmap", 0, source, options, out)
		handle := c.Mem.Read64(out)
		pix := m.nativeImage.pixelMaps[handle]
		if pix.info.alpha != pixelAlphaPremul || pix.info.width != 3 || pix.info.height != 2 {
			t.Fatalf("frame %d info: %+v", i, pix.info)
		}
		for j, want := range wantPixels[i] {
			d := pix.storage.pixels[j*4:]
			if got := (color.RGBA{R: d[0], G: d[1], B: d[2], A: d[3]}); got != want {
				t.Fatalf("frame %d pixel %d = %v, want %v", i, j, got, want)
			}
		}
		call("OH_PixelmapNative_Release", 0, handle)
	}
	call("OH_DecodingOptions_SetIndex", 0, options, 4)
	call("OH_ImageSourceNative_CreatePixelmap", imageBadParameter, source, options, out)
	call("OH_DecodingOptions_SetIndex", 0, options, 3)
	m.rt.nativeBytes = maxNativeBytes - 128
	c.Mem.Write64(out, 0)
	call("OH_ImageSourceNative_CreatePixelmap", imageSourceAllocFailed, source, options, out)
	if c.Mem.Read64(out) != 0 || len(m.nativeImage.pixelMaps) != 0 || len(m.window.storage) != 0 {
		t.Fatal("over-budget frame decode allocated or published a pixel map")
	}
	m.rt.nativeBytes = charged
	call("OH_DecodingOptions_Release", 0, options)
	call("OH_ImageSourceNative_Release", 0, source)
	if m.rt.nativeBytes != 0 || m.nativeImage.sourceBytes != 0 {
		t.Fatal("releasing image source retained frame metadata")
	}
}

func TestNativeGIFContainerLimits(t *testing.T) {
	data := animationGIF(t, nativeGIFMaxFrames+1)
	src := &nativeImageSource{data: data, width: 3, height: 2}
	if got := src.scanGIF(maxNativeBytes); got != imageSourceTooLarge {
		t.Fatalf("too many frames: %d", got)
	}
	data = animationGIF(t, 4)
	src = &nativeImageSource{data: data, width: 3, height: 2}
	if got := src.scanGIF(3 * nativeGIFFrameBytes); got != imageSourceAllocFailed || cap(src.gifFrames) > 3 {
		t.Fatalf("over-budget GIF metadata: %d, capacity %d", got, cap(src.gifFrames))
	}
	for i := 13; i < len(data); i++ {
		src = &nativeImageSource{data: data[:i], width: 3, height: 2}
		if got := src.scanGIF(maxNativeBytes); got != imageDecodeFailed {
			t.Fatalf("truncated GIF at %d: %d", i, got)
		}
	}
}

func opaqueGIFSource(t testing.TB) *nativeImageSource {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	g := &gif.GIF{}
	for i := range 32 {
		frame := image.NewPaletted(image.Rect(0, 0, 128, 128), palette)
		for j := range frame.Pix {
			frame.Pix[j] = byte((i + j) % 2)
		}
		g.Image = append(g.Image, frame)
		g.Delay = append(g.Delay, 5)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	src := &nativeImageSource{data: buf.Bytes(), width: 128, height: 128}
	if code := src.scanGIF(maxNativeBytes); code != 0 {
		t.Fatal(code)
	}
	return src
}

func BenchmarkNativeGIFFinalOpaqueFrame(b *testing.B) {
	src := opaqueGIFSource(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		img, err := src.decodeGIF(31)
		if err != nil || color.RGBAModel.Convert(img.At(0, 0)) != (color.RGBA{255, 255, 255, 255}) {
			b.Fatal("wrong last frame", err)
		}
	}
}

func TestNativeGIFRestartFrame(t *testing.T) {
	src := opaqueGIFSource(t)
	_, first := src.gifBudget(0)
	_, last := src.gifBudget(31)
	if first != last || src.gifStart(31) != 31 {
		t.Fatalf("work first=%d last=%d", first, last)
	}
	src.gifFrames[31].transparent = true
	src.gifFrames[30].disposal = gif.DisposalPrevious
	src.gifFrames[29].rect.Max.X--
	if src.gifStart(31) != 28 || src.gifStart(30) != 30 {
		t.Fatal("prior canvas needed beyond restored frame")
	}
	src.gifFrames[30].transparent = true
	src.gifFrames[30].disposal = gif.DisposalBackground
	if src.gifStart(31) != 30 || src.gifStart(30) != 28 {
		t.Fatal("background reset applies only after frame is shown")
	}
}
