package harmony

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	nativeImageNDKLibrary         = "libimage_ndk.z.so"
	nativeImageReceiverNDKLibrary = "libimage_receiver_ndk.z.so"

	nativeImageNDKHandleBase = 0x6b0000000000
	maxImageNDKObjects       = 128
	maxImageReceiverCapacity = 16

	ohosImageFormatYCbCr422SP = 1000
	ohosImageFormatJPEG       = 2000

	ohosImageComponentYUVY = 1
	ohosImageComponentYUVU = 2
	ohosImageComponentYUVV = 3
	ohosImageComponentJPEG = 4
)

var nativeImageNDKCalls = map[string]bool{
	"OH_Image_InitImageNative":                  true,
	"OH_Image_ClipRect":                         true,
	"OH_Image_Size":                             true,
	"OH_Image_Format":                           true,
	"OH_Image_GetComponent":                     true,
	"OH_Image_Release":                          true,
	"OH_Image_Receiver_CreateImageReceiver":     true,
	"OH_Image_Receiver_InitImageReceiverNative": true,
	"OH_Image_Receiver_GetReceivingSurfaceId":   true,
	"OH_Image_Receiver_ReadLatestImage":         true,
	"OH_Image_Receiver_ReadNextImage":           true,
	"OH_Image_Receiver_On":                      true,
	"OH_Image_Receiver_GetSize":                 true,
	"OH_Image_Receiver_GetCapacity":             true,
	"OH_Image_Receiver_GetFormat":               true,
	"OH_Image_Receiver_Release":                 true,
}

type nativeImageNDKState struct {
	next      uint64
	images    map[uint64]*nativeNDKImageHandle
	receivers map[uint64]*nativeNDKReceiverHandle
	acquired  map[*arkImageFrame]struct{}
}

type arkImageFrame struct {
	receiver  *arkImageReceiver
	width     int32
	height    int32
	format    int32
	rowStride int32
	pixStride int32
	data      []byte
	charged   uint64
	rt        *Runtime
	activeRef int
	acquired  bool
	released  bool
}

type arkImageReceiver struct {
	id        uint64
	rt        *Runtime
	surface   *arkNativeSurface
	owner     *nativeModule
	width     int32
	height    int32
	format    int32
	capacity  int32
	queue     []*arkImageFrame
	inFlight  int32
	callbacks []nativeReceiverCallback
	notifying bool
}

type nativeReceiverCallback struct {
	module *nativeModule
	pc     uint64
}

type nativeNDKReceiverHandle struct {
	receiver *arkImageReceiver
}

type nativeNDKImageHandle struct {
	frame      *arkImageFrame
	mappedAddr uint64
}

func (s *nativeImageNDKState) newHandle() uint64 {
	if len(s.images)+len(s.receivers) >= maxImageNDKObjects {
		return 0
	}
	s.next += 16
	return nativeImageNDKHandleBase + s.next
}

func ndkBadParam() uint64 {
	return ^uint64(0) // int32_t(-1) == IMAGE_RESULT_BAD_PARAMETER
}

func (f *arkImageFrame) releaseStorage() {
	if f == nil || f.released {
		return
	}
	f.released = true
	if f.charged != 0 && f.rt != nil {
		f.rt.nativeBytes -= f.charged
		f.charged = 0
	}
	f.data = nil
	if f.acquired {
		f.acquired = false
		if f.receiver != nil && f.receiver.inFlight > 0 {
			f.receiver.inFlight--
		}
	}
}

func (m *nativeModule) imageNDKCall(name string, c *arm64.CPU) {
	c.X[0] = m.imageNDKDispatch(name, c)
}

func (m *nativeModule) imageNDKDispatch(name string, c *arm64.CPU) uint64 {
	x, mem := &c.X, c.Mem
	state := &m.imageNDK

	switch name {
	case "OH_Image_Receiver_CreateImageReceiver":
		// AAPCS64 passes 16-byte struct OhosImageReceiverInfo {width, height, format, capicity}
		// by value in X1 (width | height<<32) and X2 (format | capicity<<32), and napi_value* res in X3.
		if x[0] != napiEnv || !napiWritable(mem, x[3], 8) {
			return ndkBadParam()
		}
		width := int32(uint32(x[1]))
		height := int32(uint32(x[1] >> 32))
		format := int32(uint32(x[2]))
		capacity := int32(uint32(x[2] >> 32))
		if width <= 0 || height <= 0 || capacity <= 0 || !validImageDimensions(int64(width), int64(height)) {
			return ndkBadParam()
		}
		if capacity > maxImageReceiverCapacity {
			capacity = maxImageReceiverCapacity
		}
		rec := m.createArkImageReceiver(width, height, format, capacity)
		if rec == nil {
			return legacyImageNoMemory
		}
		val := pandaVal{
			kind:   pvObj,
			s:      "ArkImageReceiver",
			props:  map[string]pandaVal{},
			object: &arkObjectIdentity{imageReceiver: rec},
		}
		mem.Write64(x[3], m.handle(val))
		return 0

	case "OH_Image_Receiver_InitImageReceiverNative":
		if x[0] != napiEnv {
			return 0
		}
		val, ok := m.value(x[1])
		if !ok || val.kind != pvObj || val.object == nil || val.object.imageReceiver == nil {
			return 0
		}
		h := state.newHandle()
		if h == 0 {
			return 0
		}
		if state.receivers == nil {
			state.receivers = make(map[uint64]*nativeNDKReceiverHandle)
		}
		state.receivers[h] = &nativeNDKReceiverHandle{receiver: val.object.imageReceiver}
		return h

	case "OH_Image_InitImageNative":
		if x[0] != napiEnv {
			return 0
		}
		val, ok := m.value(x[1])
		if !ok || val.kind != pvObj || val.object == nil || val.object.imageFrame == nil {
			return 0
		}
		frame := val.object.imageFrame
		if frame.released {
			return 0
		}
		h := state.newHandle()
		if h == 0 {
			return 0
		}
		if state.images == nil {
			state.images = make(map[uint64]*nativeNDKImageHandle)
		}
		frame.activeRef++
		state.images[h] = &nativeNDKImageHandle{frame: frame}
		return h
	}

	if recHandle := state.receivers[x[0]]; recHandle != nil {
		rec := recHandle.receiver
		switch name {
		case "OH_Image_Receiver_GetReceivingSurfaceId":
			bufPtr, bufLen := x[1], x[2]
			if bufLen == 0 || !napiWritable(mem, bufPtr, min(bufLen, 64)) {
				return ndkBadParam()
			}
			idStr := strconv.FormatUint(rec.surface.id, 10)
			if uint64(len(idStr)+1) > bufLen {
				return ndkBadParam()
			}
			raw := append([]byte(idStr), 0)
			if !mem.WriteBytes(bufPtr, raw) {
				return ndkBadParam()
			}
			return 0

		case "OH_Image_Receiver_GetSize":
			if !napiWritable(mem, x[1], 8) {
				return ndkBadParam()
			}
			mem.Write32(x[1], uint32(rec.width))
			mem.Write32(x[1]+4, uint32(rec.height))
			return 0

		case "OH_Image_Receiver_GetCapacity":
			if !napiWritable(mem, x[1], 4) {
				return ndkBadParam()
			}
			mem.Write32(x[1], uint32(rec.capacity))
			return 0

		case "OH_Image_Receiver_GetFormat":
			if !napiWritable(mem, x[1], 4) {
				return ndkBadParam()
			}
			mem.Write32(x[1], uint32(rec.format))
			return 0

		case "OH_Image_Receiver_On":
			if x[1] == 0 || m.image == nil || !m.image.callable(x[1]) {
				return ndkBadParam()
			}
			for i := range rec.callbacks {
				if rec.callbacks[i].module == m {
					rec.callbacks[i].pc = x[1]
					return 0
				}
			}
			rec.callbacks = append(rec.callbacks, nativeReceiverCallback{module: m, pc: x[1]})
			return 0

		case "OH_Image_Receiver_ReadNextImage", "OH_Image_Receiver_ReadLatestImage":
			if !napiWritable(mem, x[1], 8) || len(rec.queue) == 0 {
				return ndkBadParam()
			}
			var frame *arkImageFrame
			if name == "OH_Image_Receiver_ReadLatestImage" {
				last := len(rec.queue) - 1
				frame = rec.queue[last]
				for i := 0; i < last; i++ {
					rec.queue[i].releaseStorage()
					rec.queue[i] = nil
				}
				rec.queue = rec.queue[:0]
			} else {
				frame = rec.queue[0]
				copy(rec.queue, rec.queue[1:])
				rec.queue[len(rec.queue)-1] = nil
				rec.queue = rec.queue[:len(rec.queue)-1]
			}
			frame.acquired = true
			rec.inFlight++
			if state.acquired == nil {
				state.acquired = make(map[*arkImageFrame]struct{})
			}
			state.acquired[frame] = struct{}{}
			val := pandaVal{
				kind:   pvObj,
				s:      "ArkImage",
				props:  map[string]pandaVal{},
				object: &arkObjectIdentity{imageFrame: frame},
			}
			mem.Write64(x[1], m.handle(val))
			return 0

		case "OH_Image_Receiver_Release":
			m.releaseImageReceiverHandle(x[0], recHandle)
			return 0
		}
		return ndkBadParam()
	}

	imgHandle := state.images[x[0]]
	if imgHandle == nil || imgHandle.frame == nil {
		return ndkBadParam()
	}
	frame := imgHandle.frame
	switch name {
	case "OH_Image_ClipRect":
		if !napiWritable(mem, x[1], 16) {
			return ndkBadParam()
		}
		mem.Write32(x[1]+0, 0)
		mem.Write32(x[1]+4, 0)
		mem.Write32(x[1]+8, uint32(frame.width))
		mem.Write32(x[1]+12, uint32(frame.height))
		return 0

	case "OH_Image_Size":
		if !napiWritable(mem, x[1], 8) {
			return ndkBadParam()
		}
		if frame.format == ohosImageFormatJPEG {
			mem.Write32(x[1]+0, uint32(len(frame.data)))
			mem.Write32(x[1]+4, 1)
		} else {
			mem.Write32(x[1]+0, uint32(frame.width))
			mem.Write32(x[1]+4, uint32(frame.height))
		}
		return 0

	case "OH_Image_Format":
		if !napiWritable(mem, x[1], 4) {
			return ndkBadParam()
		}
		mem.Write32(x[1], uint32(frame.format))
		return 0

	case "OH_Image_GetComponent":
		compType := int32(x[1])
		outPtr := x[2]
		if !napiWritable(mem, outPtr, 32) || len(frame.data) == 0 {
			return ndkBadParam()
		}
		if compType <= 0 {
			return ndkBadParam()
		}
		if imgHandle.mappedAddr == 0 {
			addr := m.mapNativeWindowBytes(frame.data)
			if addr == 0 {
				return legacyImageNoMemory
			}
			imgHandle.mappedAddr = addr
		}
		var sliceAddr = imgHandle.mappedAddr
		var byteCount = uint64(len(frame.data))
		var rowStride = frame.rowStride
		var pixStride = frame.pixStride
		if frame.format == ohosImageFormatJPEG {
			if compType != ohosImageComponentJPEG && compType != ohosImageComponentYUVY {
				return ndkBadParam()
			}
			rowStride = int32(len(frame.data))
			pixStride = 1
		}
		var comp [32]byte
		le := binary.LittleEndian
		le.PutUint64(comp[0:8], sliceAddr)
		le.PutUint64(comp[8:16], byteCount)
		le.PutUint32(comp[16:20], uint32(compType))
		le.PutUint32(comp[20:24], uint32(rowStride))
		le.PutUint32(comp[24:28], uint32(pixStride))
		if !mem.WriteBytes(outPtr, comp[:]) {
			return ndkBadParam()
		}
		return 0

	case "OH_Image_Release":
		m.releaseNDKImageHandle(x[0], imgHandle)
		return 0
	}
	return ndkBadParam()
}

func (m *nativeModule) createArkImageReceiver(width, height, format, capacity int32) *arkImageReceiver {
	rt := m.rt
	if len(rt.nativeSurfaces) >= maxArkNativeSurfaces {
		return nil
	}
	rt.nextNativeSurface++
	surface := &arkNativeSurface{id: rt.nextNativeSurface}
	if rt.nativeSurfaces == nil {
		rt.nativeSurfaces = make(map[uint64]*arkNativeSurface)
	}
	rt.nativeSurfaces[surface.id] = surface
	var out [8]byte
	if m.createWindow(surface.id, out[:]) != 0 {
		delete(rt.nativeSurfaces, surface.id)
		return nil
	}
	win := surface.producer
	win.componentOwned = true
	win.config.width = int(width)
	win.config.height = int(height)
	rec := &arkImageReceiver{
		id:       surface.id,
		rt:       rt,
		surface:  surface,
		owner:    m,
		width:    width,
		height:   height,
		format:   format,
		capacity: capacity,
	}
	surface.imageReceiver = rec
	if rt.imageReceivers == nil {
		rt.imageReceivers = make(map[uint64]*arkImageReceiver)
	}
	rt.imageReceivers[rec.id] = rec
	return rec
}

func (rec *arkImageReceiver) enqueueWindowBuffer(buf *nativeWindowBuffer, c *arm64.CPU) {
	if rec == nil || buf == nil {
		return
	}
	rt := rec.rt
	buf.dequeued = false
	// Respect receiver capacity including in-flight acquired images not yet OH_Image_Release'd.
	if int32(len(rec.queue))+rec.inFlight >= rec.capacity {
		if len(rec.queue) == 0 {
			return
		}
		oldest := rec.queue[0]
		oldest.releaseStorage()
		copy(rec.queue, rec.queue[1:])
		rec.queue[len(rec.queue)-1] = nil
		rec.queue = rec.queue[:len(rec.queue)-1]
	}
	size := uint64(len(buf.pixels))
	if size == 0 || size > maxNativeBytes-rt.nativeBytes {
		return
	}
	copied := bytes.Clone(buf.pixels)
	rt.nativeBytes += size
	frame := &arkImageFrame{
		receiver:  rec,
		width:     int32(buf.config.width),
		height:    int32(buf.config.height),
		format:    rec.format,
		rowStride: int32(buf.config.width * 4),
		pixStride: 4,
		data:      copied,
		charged:   size,
		rt:        rt,
	}
	rec.queue = append(rec.queue, frame)
	if rec.notifying || len(rec.callbacks) == 0 {
		return
	}
	rec.notifying = true
	cbs := append([]nativeReceiverCallback(nil), rec.callbacks...)
	for _, cb := range cbs {
		if cb.module == nil || cb.module.failure != nil || cb.pc == 0 {
			continue
		}
		var err error
		if cb.module.cpu == c {
			mark := len(cb.module.handles)
			_, err = c.Call(cb.pc)
			cb.module.dropHandles(mark)
		} else {
			leave := cb.module.enterCall(&pandaExecCtx{rt: rt}, 0)
			_, err = cb.module.callGuest(cb.pc)
			leave()
		}
		if err != nil {
			msg := fmt.Sprintf("image receiver callback: %v", err)
			if cb.module.ctx != nil {
				cb.module.ctx.unsupported = msg
			} else {
				rt.actionDiagnostic = msg
			}
			break
		}
	}
	rec.notifying = false
}

func (m *nativeModule) releaseNDKImageHandle(handle uint64, img *nativeNDKImageHandle) {
	if img.mappedAddr != 0 && m.cpu != nil {
		m.cpu.Mem.Unmap(img.mappedAddr)
		img.mappedAddr = 0
	}
	if frame := img.frame; frame != nil {
		frame.activeRef--
		if frame.activeRef <= 0 {
			frame.releaseStorage()
			delete(m.imageNDK.acquired, frame)
		}
		img.frame = nil
	}
	delete(m.imageNDK.images, handle)
}

func (m *nativeModule) releaseImageReceiverHandle(handle uint64, recHandle *nativeNDKReceiverHandle) {
	if rec := recHandle.receiver; rec != nil {
		keep := rec.callbacks[:0]
		for _, cb := range rec.callbacks {
			if cb.module != m {
				keep = append(keep, cb)
			}
		}
		rec.callbacks = keep
	}
	delete(m.imageNDK.receivers, handle)
}

func (m *nativeModule) releaseImageNDKState() {
	for h, img := range m.imageNDK.images {
		m.releaseNDKImageHandle(h, img)
	}
	for f := range m.imageNDK.acquired {
		f.releaseStorage()
	}
	for h, rec := range m.imageNDK.receivers {
		m.releaseImageReceiverHandle(h, rec)
	}
	if m.rt != nil {
		for id, rec := range m.rt.imageReceivers {
			if rec.owner == m {
				for _, f := range rec.queue {
					f.releaseStorage()
				}
				rec.queue = nil
				delete(m.rt.nativeSurfaces, rec.surface.id)
				if win := rec.surface.producer; win != nil {
					m.dropWindow(win)
				}
				delete(m.rt.imageReceivers, id)
			}
		}
	}
	m.imageNDK = nativeImageNDKState{}
}
