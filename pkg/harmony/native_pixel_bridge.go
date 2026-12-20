package harmony

import (
	"encoding/binary"
	"runtime"
	"sync"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	nativeLegacyPixelMapLibrary = "libpixelmap_ndk.z.so"
	nativePixelMaxObjects       = 128
	pixelAlphaStraight          = 3
	legacyImageBadParam         = ^uint64(0)
	legacyImageNoMemory         = 62980102 // IMAGE_RESULT_BASE + 6.
)

var nativeLegacyPixelMapCalls = map[string]bool{
	"OH_PixelMap_CreatePixelMap":           true,
	"OH_PixelMap_CreatePixelMapWithStride": true,
	"OH_PixelMap_InitNativePixelMap":       true,
	"OH_PixelMap_GetImageInfo":             true,
	"OH_PixelMap_GetBytesNumberPerRow":     true,
	"OH_PixelMap_GetIsEditable":            true,
	"OH_PixelMap_IsSupportAlpha":           true,
	"OH_PixelMap_AccessPixels":             true,
	"OH_PixelMap_UnAccessPixels":           true,
	"OH_GetImageInfo":                      true,
	"OH_AccessPixels":                      true,
	"OH_UnAccessPixels":                    true,
}

type nativePixelBridge struct {
	next    uint64
	retired *pixelRetirement
	objects map[uint64]*arkPixelMap
}

type pixelRetirement struct {
	mu  sync.Mutex
	ids []uint64
}

type retiredPixelMap struct {
	queue *pixelRetirement
	id    uint64
}

func queuePixelRetirement(item retiredPixelMap) {
	item.queue.mu.Lock()
	item.queue.ids = append(item.queue.ids, item.id)
	item.queue.mu.Unlock()
}

// The record owns one reference. It deliberately does not retain the ArkTS
// object identity, which can be collected when ArkTS and N-API let go of it.
type arkPixelMap struct {
	id       uint64
	info     nativeImageInfo
	storage  *nativeBufferStorage
	legacy   map[*nativeModule]uint64
	editable bool
}

type nativeLegacyPixelMap struct {
	object *arkPixelMap
	view   nativePixelMap
}

func (rt *Runtime) newArkPixelMap(view *nativePixelMap) pandaVal {
	b := &rt.pixelBridge
	if len(b.objects) >= nativePixelMaxObjects {
		return pandaVal{}
	}
	if b.retired == nil {
		b.retired = &pixelRetirement{}
		b.objects = make(map[uint64]*arkPixelMap)
	}
	b.next++
	origin := view.storage.original()
	origin.pixelRefs++
	object := &arkPixelMap{id: b.next, info: view.info, storage: origin, editable: view.editable}
	b.objects[object.id] = object
	identity := &arkObjectIdentity{pixelMap: object}
	// Only a small queue and id cross into the cleanup. The GC callback cannot
	// retain the Runtime or write guest memory.
	runtime.AddCleanup(identity, queuePixelRetirement, retiredPixelMap{b.retired, object.id})
	return pandaVal{kind: pvObj, s: "ArkPixelMap", props: map[string]pandaVal{}, object: identity}
}

func (rt *Runtime) reapArkPixelMaps() {
	queue := rt.pixelBridge.retired
	if queue == nil {
		return
	}
	queue.mu.Lock()
	ids := queue.ids
	queue.ids = nil
	queue.mu.Unlock()
	for _, id := range ids {
		if object := rt.pixelBridge.objects[id]; object != nil {
			rt.releaseArkPixelMap(object)
		}
	}
}

func arkPixelMapValue(value pandaVal) *arkPixelMap {
	if value.kind == pvObj && value.object != nil {
		return value.object.pixelMap
	}
	return nil
}

func (rt *Runtime) liveArkPixelMap(value pandaVal) *arkPixelMap {
	object := arkPixelMapValue(value)
	if object == nil || rt.pixelBridge.objects[object.id] != object {
		return nil
	}
	return object
}

func (rt *Runtime) releaseArkPixelMap(object *arkPixelMap) {
	for m, handle := range object.legacy {
		m.releaseLegacyPixelMap(handle, m.nativeImage.legacyPixelMaps[handle])
	}
	storage := object.storage
	storage.pixelRefs--
	storage.owner.releaseNativeBuffer(storage)
	delete(rt.pixelBridge.objects, object.id)
	object.storage = nil
}

func (m *nativeModule) convertPixelMapNapi(name string, c *arm64.CPU) uint64 {
	x := &c.X
	if x[0] != napiEnv || !napiWritable(c.Mem, x[2], 8) {
		return imageBadParameter
	}
	if name == "ConvertPixelmapNativeToNapi" {
		view := m.nativeImage.pixelMaps[x[1]]
		if view == nil {
			return imageBadParameter
		}
		value := m.rt.newArkPixelMap(view)
		if value.kind == pvUndef {
			return imageAllocFailed
		}
		c.Mem.Write64(x[2], m.handle(value))
		return 0
	}
	value, _ := m.value(x[1])
	object := m.rt.liveArkPixelMap(value)
	if object == nil {
		return imageBadParameter
	}
	h := m.nativeImage.newHandle()
	if h == 0 {
		return imageAllocFailed
	}
	storage := m.importPixelBuffer(object.storage)
	if storage == nil {
		return imageAllocFailed
	}
	if m.nativeImage.pixelMaps == nil {
		m.nativeImage.pixelMaps = make(map[uint64]*nativePixelMap)
	}
	storage.pixelRefs++
	m.nativeImage.pixelMaps[h] = &nativePixelMap{storage: storage, info: object.info, editable: object.editable}
	c.Mem.Write64(x[2], h)
	return 0
}

func (m *nativeModule) borrowLegacyPixelMap(object *arkPixelMap) uint64 {
	if handle := object.legacy[m]; handle != 0 {
		return handle
	}
	h := m.nativeImage.newHandle()
	if h == 0 {
		return 0
	}
	storage := m.importPixelBuffer(object.storage)
	if storage == nil {
		return 0
	}
	storage.pixelRefs++
	if object.legacy == nil {
		object.legacy = make(map[*nativeModule]uint64)
	}
	if m.nativeImage.legacyPixelMaps == nil {
		m.nativeImage.legacyPixelMaps = make(map[uint64]*nativeLegacyPixelMap)
	}
	object.legacy[m] = h
	m.nativeImage.legacyPixelMaps[h] = &nativeLegacyPixelMap{
		object: object, view: nativePixelMap{storage: storage, info: object.info, editable: object.editable},
	}
	return h
}

func (m *nativeModule) releaseLegacyPixelMap(handle uint64, legacy *nativeLegacyPixelMap) {
	m.freePixelMapView(&legacy.view)
	delete(legacy.object.legacy, m)
	delete(m.nativeImage.legacyPixelMaps, handle)
}

func writeLegacyPixelInfo(memory *mem.Memory, out uint64, info nativeImageInfo) bool {
	var data [16]byte
	le := binary.LittleEndian
	le.PutUint32(data[0:], info.width)
	le.PutUint32(data[4:], info.height)
	le.PutUint32(data[8:], info.stride)
	le.PutUint32(data[12:], info.format)
	return memory.WriteBytes(out, data[:])
}

func (m *nativeModule) legacyPixelMapCall(name string, c *arm64.CPU) {
	c.X[0] = m.legacyPixelMapResult(name, c)
}

func (m *nativeModule) legacyPixelMapResult(name string, c *arm64.CPU) uint64 {
	x := &c.X
	switch name {
	case "OH_PixelMap_CreatePixelMap", "OH_PixelMap_CreatePixelMapWithStride":
		return m.createLegacyPixelMap(name, c)
	case "OH_PixelMap_InitNativePixelMap":
		if x[0] == napiEnv {
			value, _ := m.value(x[1])
			if object := m.rt.liveArkPixelMap(value); object != nil {
				return m.borrowLegacyPixelMap(object)
			}
		}
		return 0
	case "OH_GetImageInfo", "OH_AccessPixels", "OH_UnAccessPixels":
		if x[0] != napiEnv {
			return legacyImageBadParam
		}
		value, _ := m.value(x[1])
		object := m.rt.liveArkPixelMap(value)
		if object == nil {
			return legacyImageBadParam
		}
		if name == "OH_GetImageInfo" {
			if !writeLegacyPixelInfo(c.Mem, x[2], object.info) {
				return legacyImageBadParam
			}
			return 0
		}
		handle := object.legacy[m]
		if name == "OH_AccessPixels" {
			handle = m.borrowLegacyPixelMap(object)
		}
		return m.legacyPixelAccess(name == "OH_AccessPixels", handle, x[2])
	}
	legacy := m.nativeImage.legacyPixelMaps[x[0]]
	if legacy == nil {
		return legacyImageBadParam
	}
	switch name {
	case "OH_PixelMap_GetImageInfo":
		if !writeLegacyPixelInfo(c.Mem, x[1], legacy.view.info) {
			return legacyImageBadParam
		}
	case "OH_PixelMap_GetBytesNumberPerRow", "OH_PixelMap_GetIsEditable", "OH_PixelMap_IsSupportAlpha":
		var value uint32
		switch name {
		case "OH_PixelMap_GetBytesNumberPerRow":
			value = legacy.view.info.stride
		case "OH_PixelMap_GetIsEditable":
			if legacy.view.editable {
				value = 1
			}
		case "OH_PixelMap_IsSupportAlpha":
			if legacy.view.info.alpha != pixelAlphaOpaque {
				value = 1
			}
		}
		if !writeImageValue(c.Mem, x[1], value) {
			return legacyImageBadParam
		}
	case "OH_PixelMap_AccessPixels", "OH_PixelMap_UnAccessPixels":
		return m.legacyPixelAccess(name == "OH_PixelMap_AccessPixels", x[0], x[1])
	}
	return 0
}

func (m *nativeModule) legacyPixelAccess(access bool, handle, out uint64) uint64 {
	legacy := m.nativeImage.legacyPixelMaps[handle]
	if legacy == nil {
		return legacyImageBadParam
	}
	if access {
		if m.accessPixelMap(&legacy.view, out) != 0 {
			return legacyImageBadParam
		}
	} else {
		if legacy.view.locks == 0 {
			return legacyImageBadParam
		}
		m.unlockPixelMap(&legacy.view, 1)
	}
	return 0
}

func (m *nativeModule) createLegacyPixelMap(name string, c *arm64.CPU) uint64 {
	x := &c.X
	info, ok := c.Mem.Slice(x[1], 24) // AArch64 passes the by-value aggregate indirectly.
	if x[0] != napiEnv || !ok {
		return legacyImageBadParam
	}
	le := binary.LittleEndian
	width, height, format := uint64(le.Uint32(info)), uint64(le.Uint32(info[4:])), le.Uint32(info[8:])
	editable, alpha, scale := le.Uint32(info[12:]), le.Uint32(info[16:]), le.Uint32(info[20:])
	if !validImageDimensions(int64(width), int64(height)) || format != pixelMapRGBA && format != pixelMapBGRA ||
		editable > 1 || alpha > pixelAlphaStraight || scale > 1 {
		return legacyImageBadParam
	}
	stride, out := width*4, x[4]
	if name == "OH_PixelMap_CreatePixelMapWithStride" {
		stride, out = uint64(uint32(x[4])), x[5]
	}
	if stride < width*4 || stride > windowMaxBytes || !napiWritable(c.Mem, out, 8) {
		return legacyImageBadParam
	}
	bytes := (height-1)*stride + width*4
	if bytes > x[3] || bytes > windowMaxBytes {
		return legacyImageBadParam
	}
	data, ok := c.Mem.Slice(x[2], bytes)
	if !ok {
		return legacyImageBadParam
	}
	cost := width * height * 4
	if cost > windowMaxWork-m.window.work || len(m.rt.pixelBridge.objects) >= nativePixelMaxObjects {
		return legacyImageNoMemory
	}
	bufferFormat := windowRGBA
	if format == pixelMapBGRA {
		bufferFormat = windowBGRA
	}
	storage := m.allocNativeBuffer(nativeWindowConfig{width: int(width), height: int(height), format: bufferFormat, usage: 3}, 0)
	if storage == nil {
		return legacyImageNoMemory
	}
	for y := uint64(0); y < height; y++ {
		copy(storage.pixels[y*width*4:], data[y*stride:y*stride+width*4])
	}
	if alpha == 0 {
		alpha = pixelAlphaPremul
	}
	storage.premultiplied = alpha == pixelAlphaPremul
	value := m.rt.newArkPixelMap(&nativePixelMap{storage: storage, editable: editable != 0, info: nativeImageInfo{
		width: uint32(width), height: uint32(height), stride: uint32(width * 4), format: format, alpha: alpha,
	}})
	if value.kind == pvUndef {
		m.releaseNativeBuffer(storage)
		return legacyImageNoMemory
	}
	m.window.work += cost
	c.Mem.Write64(out, m.handle(value))
	return 0
}

func (ctx *pandaExecCtx) arkPixelMapCall(method string, recv pandaVal, args []pandaVal) pandaVal {
	object := ctx.rt.liveArkPixelMap(recv)
	if method == "release" && len(args) == 0 {
		if object == nil {
			return ctx.hostResult("PixelMap.release", false, pandaVal{}, pandaVal{}, 0, "")
		}
		if object.storage.allPixelMapLocks != 0 {
			return ctx.hostResult("PixelMap.release", false, pandaVal{}, pandaVal{}, imageBadParameter, "pixel map is in use")
		}
		ctx.rt.releaseArkPixelMap(object)
		return ctx.hostResult("PixelMap.release", false, pandaVal{}, pandaVal{}, 0, "")
	}
	if object == nil {
		return ctx.hostResult("PixelMap."+method, true, pandaVal{}, pandaVal{}, imageBadParameter, "pixel map was released")
	}
	switch {
	case method == "getImageInfoSync" && len(args) == 0:
		i := object.info
		size := pandaVal{kind: pvObj, props: map[string]pandaVal{"width": arkInt(int(i.width)), "height": arkInt(int(i.height))}}
		return pandaVal{kind: pvObj, props: map[string]pandaVal{
			"size": size, "pixelFormat": arkInt(int(i.format)), "alphaType": arkInt(int(i.alpha)), "stride": arkInt(int(i.stride)),
		}}
	case method == "getBytesNumberPerRow" && len(args) == 0:
		return arkInt(int(object.info.stride))
	case method == "getPixelBytesNumber" && len(args) == 0:
		return arkInt(len(object.storage.pixels))
	case method == "readPixelsToBufferSync" && len(args) == 1 && args[0].isArrayBuffer():
		dst := args[0].byteBuffer().data
		if len(dst) < len(object.storage.pixels) {
			return ctx.hostResult("PixelMap."+method, true, pandaVal{}, pandaVal{}, imageBadParameter, "pixel output buffer is too small")
		}
		copy(dst, object.storage.pixels)
		return pandaVal{}
	default:
		ctx.unsupported = "unsupported PixelMap." + method
		return pandaVal{}
	}
}
