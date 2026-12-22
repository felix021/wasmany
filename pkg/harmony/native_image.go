package harmony

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	nativeImageSourceLibrary = "libimage_source.so"
	nativePixelMapLibrary    = "libpixelmap.so"
	nativeImageHandleBase    = 0x6a0000000000
	nativeImageMaxObjects    = 128

	imageBadParameter         = 401
	imageUnsupportedMIME      = 7700102
	imageSourceTooLarge       = 7700103
	imageUnsupportedAllocator = 7700201
	imageUnsupportedOptions   = 7700203
	imageDecodeFailed         = 7700301
	imageSourceAllocFailed    = 7700302
	imageAllocFailed          = 7600301
	imageLockFailed           = 7600303

	pixelMapRGBA     = 3
	pixelMapBGRA     = 4
	pixelAlphaOpaque = 1
	pixelAlphaPremul = 2
)

var nativeImageSourceCalls = map[string]bool{
	"OH_ImageSourceNative_CreateFromData":               true,
	"OH_ImageSourceNative_CreatePixelmap":               true,
	"OH_ImageSourceNative_CreatePixelmapUsingAllocator": true,
	"OH_ImageSourceNative_GetImageInfo":                 true,
	"OH_ImageSourceNative_GetFrameCount":                true,
	"OH_ImageSourceNative_GetDelayTimeList":             true,
	"OH_ImageSourceNative_Release":                      true,
	"OH_ImageSourceInfo_Create":                         true,
	"OH_ImageSourceInfo_GetWidth":                       true,
	"OH_ImageSourceInfo_GetHeight":                      true,
	"OH_ImageSourceInfo_GetDynamicRange":                true,
	"OH_ImageSourceInfo_Release":                        true,
	"OH_DecodingOptions_Create":                         true,
	"OH_DecodingOptions_SetPixelFormat":                 true,
	"OH_DecodingOptions_GetPixelFormat":                 true,
	"OH_DecodingOptions_SetIndex":                       true,
	"OH_DecodingOptions_GetIndex":                       true,
	"OH_DecodingOptions_SetDesiredSize":                 true,
	"OH_DecodingOptions_GetDesiredSize":                 true,
	"OH_DecodingOptions_SetDesiredDynamicRange":         true,
	"OH_DecodingOptions_GetDesiredDynamicRange":         true,
	"OH_DecodingOptions_Release":                        true,
}

var nativePixelMapCalls = map[string]bool{
	"OH_PixelmapNative_ConvertPixelmapNativeToNapi":   true,
	"OH_PixelmapNative_ConvertPixelmapNativeFromNapi": true,
	"OH_PixelmapNative_GetImageInfo":                  true,
	"OH_PixelmapNative_GetNativeBuffer":               true,
	"OH_PixelmapNative_GetByteCount":                  true,
	"OH_PixelmapNative_GetAllocationByteCount":        true,
	"OH_PixelmapNative_ReadPixels":                    true,
	"OH_PixelmapNative_AccessPixels":                  true,
	"OH_PixelmapNative_UnaccessPixels":                true,
	"OH_PixelmapNative_Release":                       true,
	"OH_PixelmapImageInfo_Create":                     true,
	"OH_PixelmapImageInfo_GetWidth":                   true,
	"OH_PixelmapImageInfo_GetHeight":                  true,
	"OH_PixelmapImageInfo_GetRowStride":               true,
	"OH_PixelmapImageInfo_GetPixelFormat":             true,
	"OH_PixelmapImageInfo_GetAlphaType":               true,
	"OH_PixelmapImageInfo_GetDynamicRange":            true,
	"OH_PixelmapImageInfo_Release":                    true,
}

type nativeImageState struct {
	next, sourceBytes     uint64
	sources               map[uint64]*nativeImageSource
	options               map[uint64]*nativeImageOptions
	sourceInfo, pixelInfo map[uint64]*nativeImageInfo
	pixelMaps             map[uint64]*nativePixelMap
	legacyPixelMaps       map[uint64]*nativeLegacyPixelMap
}

type nativeImageSource struct {
	data          []byte
	width, height int
	format        string
	pngPixelBytes uint64
	gifHeader     int
	gifFrames     []nativeGIFFrame
}

func (src *nativeImageSource) frameCount() uint32 {
	return uint32(max(1, len(src.gifFrames)))
}

func (src *nativeImageSource) byteSize() uint64 {
	return uint64(len(src.data)) + uint64(cap(src.gifFrames))*nativeGIFFrameBytes
}

type nativeImageOptions struct {
	width, height, index, format, dynamicRange uint32
}

type nativeImageInfo struct {
	width, height, stride, format, alpha uint32
}

type nativePixelMap struct {
	storage  *nativeBufferStorage
	info     nativeImageInfo
	locks    uint32
	editable bool
}

func (s *nativeImageState) newHandle() uint64 {
	if len(s.sources)+len(s.options)+len(s.sourceInfo)+len(s.pixelInfo)+len(s.pixelMaps)+len(s.legacyPixelMaps) >= nativeImageMaxObjects {
		return 0
	}
	s.next += 16
	return nativeImageHandleBase + s.next
}

func writeImagePointer(mem *mem.Memory, addr, value uint64) bool {
	var out [8]byte
	binary.LittleEndian.PutUint64(out[:], value)
	return mem.WriteBytes(addr, out[:])
}

func writeImageValue(mem *mem.Memory, addr uint64, value uint32) bool {
	var out [4]byte
	binary.LittleEndian.PutUint32(out[:], value)
	return mem.WriteBytes(addr, out[:])
}

func (m *nativeModule) imageCall(name string, c *arm64.CPU) {
	c.X[0] = m.imageStatus(name, c)
}

func (m *nativeModule) imageStatus(name string, c *arm64.CPU) uint64 {
	s, x := &m.nativeImage, &c.X
	switch name {
	case "OH_ImageSourceNative_CreateFromData":
		return m.createImageSource(c)
	case "OH_ImageSourceNative_CreatePixelmap", "OH_ImageSourceNative_CreatePixelmapUsingAllocator":
		return m.decodePixelMap(name, c)
	}
	if suffix, ok := strings.CutPrefix(name, "OH_DecodingOptions_"); ok {
		return m.imageOptionsCall(suffix, c)
	}
	if suffix, ok := strings.CutPrefix(name, "OH_ImageSourceInfo_"); ok {
		return m.imageInfoCall(suffix, c, &s.sourceInfo)
	}
	if suffix, ok := strings.CutPrefix(name, "OH_PixelmapImageInfo_"); ok {
		return m.imageInfoCall(suffix, c, &s.pixelInfo)
	}
	if suffix, ok := strings.CutPrefix(name, "OH_PixelmapNative_"); ok {
		return m.pixelMapCall(suffix, c)
	}
	source := s.sources[x[0]]
	if source == nil {
		return imageBadParameter
	}
	switch name {
	case "OH_ImageSourceNative_GetFrameCount":
		if !writeImageValue(c.Mem, x[1], source.frameCount()) {
			return imageBadParameter
		}
	case "OH_ImageSourceNative_GetDelayTimeList":
		count := uint64(len(source.gifFrames))
		if count == 0 {
			return imageUnsupportedOptions
		}
		if x[2] < count || !napiWritable(c.Mem, x[1], count*4) {
			return imageBadParameter
		}
		for i, frame := range source.gifFrames {
			c.Mem.Write32(x[1]+uint64(i)*4, uint32(frame.delay)*10)
		}
	case "OH_ImageSourceNative_GetImageInfo":
		info := s.sourceInfo[x[2]]
		if uint32(x[1]) >= source.frameCount() || info == nil {
			return imageBadParameter
		}
		*info = nativeImageInfo{width: uint32(source.width), height: uint32(source.height)}
	case "OH_ImageSourceNative_Release":
		size := source.byteSize()
		m.rt.nativeBytes -= size
		s.sourceBytes -= size
		delete(s.sources, x[0])
	}
	return 0
}

func (m *nativeModule) imageOptionsCall(name string, c *arm64.CPU) uint64 {
	s, x := &m.nativeImage, &c.X
	if name == "Create" {
		h := s.newHandle()
		if h == 0 {
			return imageAllocFailed
		}
		if !writeImagePointer(c.Mem, x[0], h) {
			return imageBadParameter
		}
		if s.options == nil {
			s.options = make(map[uint64]*nativeImageOptions)
		}
		s.options[h] = &nativeImageOptions{}
		return 0
	}
	o := s.options[x[0]]
	if o == nil {
		return imageBadParameter
	}
	var value uint32
	switch name {
	case "SetPixelFormat":
		o.format = uint32(x[1])
	case "SetIndex":
		o.index = uint32(x[1])
	case "SetDesiredDynamicRange":
		if uint32(x[1]) > 2 {
			return imageBadParameter
		}
		o.dynamicRange = uint32(x[1])
	case "SetDesiredSize":
		buf, ok := c.Mem.Slice(x[1], 8)
		if !ok {
			return imageBadParameter
		}
		o.width, o.height = binary.LittleEndian.Uint32(buf), binary.LittleEndian.Uint32(buf[4:])
	case "GetDesiredSize":
		var buf [8]byte
		binary.LittleEndian.PutUint32(buf[:], o.width)
		binary.LittleEndian.PutUint32(buf[4:], o.height)
		if !c.Mem.WriteBytes(x[1], buf[:]) {
			return imageBadParameter
		}
	case "Release":
		delete(s.options, x[0])
	case "GetPixelFormat", "GetIndex", "GetDesiredDynamicRange":
		switch name {
		case "GetPixelFormat":
			value = o.format
		case "GetIndex":
			value = o.index
		case "GetDesiredDynamicRange":
			value = o.dynamicRange
		}
		if !writeImageValue(c.Mem, x[1], value) {
			return imageBadParameter
		}
	}
	return 0
}

func (m *nativeModule) imageInfoCall(name string, c *arm64.CPU, table *map[uint64]*nativeImageInfo) uint64 {
	x := &c.X
	if name == "Create" {
		h := m.nativeImage.newHandle()
		if h == 0 {
			return imageAllocFailed
		}
		if !writeImagePointer(c.Mem, x[0], h) {
			return imageBadParameter
		}
		if *table == nil {
			*table = make(map[uint64]*nativeImageInfo)
		}
		(*table)[h] = &nativeImageInfo{}
		return 0
	}
	info := (*table)[x[0]]
	if info == nil {
		return imageBadParameter
	}
	var value uint32
	switch name {
	case "Release":
		delete(*table, x[0])
		return 0
	case "GetWidth":
		value = info.width
	case "GetHeight":
		value = info.height
	case "GetRowStride":
		value = info.stride
	case "GetPixelFormat":
		value = info.format
	case "GetAlphaType":
		value = info.alpha
	case "GetDynamicRange":
		if !c.Mem.WriteBytes(x[1], []byte{0}) {
			return imageBadParameter
		}
		return 0 // This decoder produces SDR only.
	}
	if !writeImageValue(c.Mem, x[1], value) {
		return imageBadParameter
	}
	return 0
}

func (m *nativeModule) createImageSource(c *arm64.CPU) uint64 {
	x, s := &c.X, &m.nativeImage
	size := x[1]
	if x[0] == 0 || size == 0 || x[2] == 0 {
		return imageBadParameter
	}
	if size > windowMaxBytes {
		return imageSourceTooLarge
	}
	if size > maxNativeBytes-m.rt.nativeBytes || size > windowMaxWork-m.window.work {
		return imageSourceAllocFailed
	}
	data, borrowed := c.Mem.Slice(x[0], size)
	if !borrowed {
		data = c.Mem.ReadBytes(x[0], size)
		if data == nil {
			return imageBadParameter
		}
	}
	m.window.work += size
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if format != "png" && format != "jpeg" && format != "gif" {
		return imageUnsupportedMIME
	}
	if err != nil {
		return imageDecodeFailed
	}
	if !validImageDimensions(int64(config.Width), int64(config.Height)) {
		return imageSourceTooLarge
	}
	src := &nativeImageSource{data: data, width: config.Width, height: config.Height, format: format, pngPixelBytes: 4}
	if format == "gif" {
		if status := src.scanGIF(maxNativeBytes - m.rt.nativeBytes - size); status != 0 {
			return status
		}
		size = src.byteSize()
	}
	if config.ColorModel == color.RGBA64Model || config.ColorModel == color.NRGBA64Model {
		src.pngPixelBytes = 8
	}
	h := s.newHandle()
	if h == 0 {
		return imageSourceAllocFailed
	}
	if borrowed {
		src.data = bytes.Clone(data)
	}
	if !writeImagePointer(c.Mem, x[2], h) {
		return imageBadParameter
	}
	if s.sources == nil {
		s.sources = make(map[uint64]*nativeImageSource)
	}
	s.sources[h] = src
	m.rt.nativeBytes += size
	s.sourceBytes += size
	return 0
}

func validImageDimensions(w, h int64) bool {
	return w > 0 && h > 0 && w <= windowMaxBytes/4/h
}

func (m *nativeModule) decodePixelMap(name string, c *arm64.CPU) uint64 {
	x, state := &c.X, &m.nativeImage
	src := state.sources[x[0]]
	opt := state.options[x[1]]
	dst := x[2]
	if name == "OH_ImageSourceNative_CreatePixelmapUsingAllocator" {
		if uint32(x[2]) > 1 {
			return imageUnsupportedAllocator
		}
		dst = x[3]
	}
	if src == nil || x[1] != 0 && opt == nil || dst == 0 {
		return imageBadParameter
	}
	var config nativeImageOptions
	if opt != nil {
		config = *opt
	}
	if config.index >= src.frameCount() {
		return imageBadParameter
	}
	if config.dynamicRange == 2 || config.format != 0 && config.format != pixelMapRGBA && config.format != pixelMapBGRA {
		return imageUnsupportedOptions
	}
	width, height := int64(config.width), int64(config.height)
	switch {
	case width == 0 && height == 0:
		width, height = int64(src.width), int64(src.height)
	case width == 0:
		width = max(1, (height*int64(src.width)+int64(src.height/2))/int64(src.height))
	case height == 0:
		height = max(1, (width*int64(src.height)+int64(src.width/2))/int64(src.width))
	}
	if !validImageDimensions(width, height) {
		return imageSourceTooLarge
	}
	sourcePixels := uint64(src.width * src.height)
	targetBytes := uint64(width * height * 4)
	// Include the codec's work buffers. Progressive JPEG coefficients can use
	// more memory than the resulting pixels, especially for 4:4:4 inputs.
	scratch := sourcePixels*src.pngPixelBytes*3/2 + uint64(src.width)*16
	if src.format == "jpeg" {
		paddedWidth, paddedHeight := uint64((src.width+31)&^31), uint64((src.height+31)&^31)
		scratch = paddedWidth * paddedHeight * 24
	}
	decodeWork := uint64(len(src.data))
	if src.format == "gif" {
		scratch, decodeWork = src.gifBudget(config.index)
	}
	scratch += 64 << 10 // Codec input, color tables and fixed scratch.

	if width != int64(src.width) || height != int64(src.height) {
		scratch += sourcePixels * 4
	}
	work := scratch + targetBytes + decodeWork
	if targetBytes+scratch > maxNativeBytes-m.rt.nativeBytes || work > windowMaxWork-m.window.work {
		return imageSourceAllocFailed
	}
	h := state.newHandle()
	if h == 0 {
		return imageSourceAllocFailed
	}
	m.window.work += work
	var img image.Image
	var err error
	if src.format == "gif" {
		img, err = src.decodeGIF(config.index)
	} else {
		img, _, err = image.Decode(bytes.NewReader(src.data))
	}
	if err != nil || img.Bounds().Dx() != src.width || img.Bounds().Dy() != src.height {
		return imageDecodeFailed
	}
	format := windowRGBA
	if config.format == pixelMapBGRA {
		format = windowBGRA
	} else {
		config.format = pixelMapRGBA
	}
	storage := m.allocNativeBuffer(nativeWindowConfig{width: int(width), height: int(height), format: format, usage: 3}, 0)
	if storage == nil {
		return imageSourceAllocFailed
	}
	pix := &nativePixelMap{storage: storage, info: nativeImageInfo{
		width: uint32(width), height: uint32(height), stride: uint32(width * 4), format: config.format, alpha: pixelAlphaOpaque,
	}}
	copyDecodedImage(storage.pixels, int(width), int(height), img)
	for i := 0; i < len(storage.pixels); i += 4 {
		if storage.pixels[i+3] != 255 {
			pix.info.alpha = pixelAlphaPremul
		}
		if format == windowBGRA {
			storage.pixels[i], storage.pixels[i+2] = storage.pixels[i+2], storage.pixels[i]
		}
	}
	if !writeImagePointer(c.Mem, dst, h) {
		m.releaseNativeBuffer(storage)
		return imageBadParameter
	}
	storage.premultiplied = pix.info.alpha == pixelAlphaPremul
	storage.pixelRefs++
	if state.pixelMaps == nil {
		state.pixelMaps = make(map[uint64]*nativePixelMap)
	}
	state.pixelMaps[h] = pix
	return 0
}

func copyDecodedImage(pixels []byte, width, height int, src image.Image) {
	bounds := src.Bounds()
	if bounds.Dx() == width && bounds.Dy() == height {
		dst := &image.RGBA{Pix: pixels, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
		draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
		return
	}
	w, h := bounds.Dx(), bounds.Dy()
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)
	for y := 0; y < height; y++ {
		row := rgba.Pix[(y*h/height)*w*4:]
		for x := 0; x < width; x++ {
			in := (x * w / width) * 4
			copy(pixels[(y*width+x)*4:], row[in:in+4])
		}
	}
}

func (m *nativeModule) pixelMapCall(name string, c *arm64.CPU) uint64 {
	s, x := &m.nativeImage, &c.X
	if name == "ConvertPixelmapNativeToNapi" || name == "ConvertPixelmapNativeFromNapi" {
		return m.convertPixelMapNapi(name, c)
	}
	pix := s.pixelMaps[x[0]]
	if pix == nil {
		return imageBadParameter
	}
	switch name {
	case "GetNativeBuffer":
		// A PixelMap owns its software buffer. Borrowers can retain it with
		// the standard OH_NativeBuffer_Reference API.
		if !writeImagePointer(c.Mem, x[1], pix.storage.handle) {
			return imageBadParameter
		}
	case "GetImageInfo":
		if info := s.pixelInfo[x[1]]; info != nil {
			*info = pix.info
		} else {
			return imageBadParameter
		}
	case "GetByteCount", "GetAllocationByteCount":
		if !writeImageValue(c.Mem, x[1], uint32(len(pix.storage.pixels))) {
			return imageBadParameter
		}
	case "ReadPixels":
		size := uint64(len(pix.storage.pixels))
		length, ok := c.Mem.WritableSlice(x[2], 8)
		if !ok || binary.LittleEndian.Uint64(length) < size {
			return imageBadParameter
		}
		if size > windowMaxWork-m.window.work {
			return imageAllocFailed
		}
		if !c.Mem.WriteBytes(x[1], pix.storage.pixels) || !writeImagePointer(c.Mem, x[2], size) {
			return imageBadParameter
		}
		m.window.work += size
	case "AccessPixels":
		return m.accessPixelMap(pix, x[1])
	case "UnaccessPixels":
		if pix.locks == 0 {
			return imageLockFailed
		}
		m.unlockPixelMap(pix, 1)
	case "Release":
		if pix.locks != 0 {
			return imageBadParameter
		}
		m.releasePixelMap(x[0], pix)
	}
	return 0
}

func (m *nativeModule) accessPixelMap(pix *nativePixelMap, out uint64) uint64 {
	if !napiWritable(m.cpu.Mem, out, 8) {
		return imageBadParameter
	}
	buffer := pix.storage
	if buffer.pixelMapLocks >= 65536 {
		return imageLockFailed
	}
	if buffer.pixelMapLocks == 0 {
		buffer.pixelMapAddr = m.mapNativeWindowBytes(buffer.pixels)
		if buffer.pixelMapAddr == 0 {
			return imageLockFailed
		}
	}
	m.cpu.Mem.Write64(out, buffer.pixelMapAddr)
	pix.locks++
	buffer.pixelMapLocks++
	buffer.original().allPixelMapLocks++
	return 0
}

func (m *nativeModule) unlockPixelMap(pix *nativePixelMap, locks uint32) {
	if locks == 0 {
		return
	}
	buffer := pix.storage
	pix.locks -= locks
	buffer.pixelMapLocks -= locks
	buffer.original().allPixelMapLocks -= locks
	if buffer.pixelMapLocks == 0 {
		m.cpu.Mem.Unmap(buffer.pixelMapAddr)
		buffer.pixelMapAddr = 0
	}
}

func (m *nativeModule) freePixelMapView(pix *nativePixelMap) {
	m.unlockPixelMap(pix, pix.locks)
	pix.storage.pixelRefs--
	m.releaseNativeBuffer(pix.storage)
}

func (m *nativeModule) releasePixelMap(handle uint64, pix *nativePixelMap) {
	m.freePixelMapView(pix)
	delete(m.nativeImage.pixelMaps, handle)
}

func (m *nativeModule) releaseImageState() {
	for handle, legacy := range m.nativeImage.legacyPixelMaps {
		m.releaseLegacyPixelMap(handle, legacy)
	}
	for h, pix := range m.nativeImage.pixelMaps {
		m.releasePixelMap(h, pix)
	}
	m.rt.nativeBytes -= m.nativeImage.sourceBytes
	m.nativeImage = nativeImageState{}
}
