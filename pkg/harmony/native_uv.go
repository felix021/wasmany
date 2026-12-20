package harmony

import (
	"encoding/binary"
	"fmt"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	nativeUVLibrary = "libuv.so"

	// OpenHarmony's arm64 libuv SDK public structure layout.
	uvLoopSize   = 848
	uvHandleSize = 96
	uvAsyncSize  = 128
	uvAsyncType  = 1

	uvMaxLoops    = 32
	uvMaxHandles  = 256
	uvMaxRounds   = 256
	uvDefaultAddr = 0x600000000000
	uvNapiAddr    = 0x600000001000
	uvStringsAddr = 0x600000002000

	uvRunDefault = 0
	uvRunOnce    = 1
	uvRunNowait  = 2

	uvClosing = 1 << 0
	uvClosed  = 1 << 1
	uvActive  = 1 << 2
	uvRef     = 1 << 3

	uvEINVAL    int32 = -22
	uvEBUSY     int32 = -16
	uvENOMEM    int32 = -12
	uvECANCELED int32 = -125
)

var nativeUVCalls = map[string]bool{
	"uv_loop_init": true, "uv_loop_close": true, "uv_loop_alive": true,
	"uv_run": true, "uv_stop": true, "uv_default_loop": true,
	"uv_async_init": true, "uv_async_send": true, "uv_close": true,
	"uv_ref": true, "uv_unref": true, "uv_has_ref": true,
	"uv_is_active": true, "uv_is_closing": true,
	"uv_loop_size": true, "uv_handle_size": true,
	"uv_handle_get_data": true, "uv_handle_set_data": true, "uv_handle_get_loop": true, "uv_handle_get_type": true,
	"uv_loop_get_data": true, "uv_loop_set_data": true,
	"uv_backend_fd": true, "uv_backend_timeout": true,
	"uv_strerror": true,
}

type nativeUVState struct {
	loops   map[uint64]*nativeUVLoop
	handles map[uint64]*nativeUVHandle
	running bool
	strings uint64
}

type nativeUVLoop struct {
	module                *nativeModule
	addr                  uint64
	owned, managed        bool
	stop, running, queued bool
	handles, referenced   int
	async, spareAsync     []*nativeUVHandle
	closing, spareClosing []*nativeUVHandle
}

type nativeUVHandle struct {
	loop                 *nativeUVLoop
	addr, callback, done uint64
	flags                uint32
	pending              bool
}

func (l *nativeUVLoop) alive() bool {
	return l.referenced != 0 || len(l.closing) != 0
}

func (l *nativeUVLoop) ready() bool {
	return len(l.async) != 0 || len(l.closing) != 0
}

func uvResult(c *arm64.CPU, n int32) {
	c.X[0] = uint64(int64(n))
}

func (m *nativeModule) getNapiUVLoop(c *arm64.CPU) {
	env, out := c.X[0], c.X[1]
	c.X[0] = 1 // napi_invalid_arg
	if _, ok := c.Mem.Slice(out, 8); env != napiEnv || out == 0 || !ok {
		return
	}
	loop := m.getOwnedUVLoop(uvNapiAddr, true)
	if loop == nil {
		c.X[0] = 9 // napi_generic_failure
		return
	}
	var ptr [8]byte
	binary.LittleEndian.PutUint64(ptr[:], loop.addr)
	if c.Mem.WriteBytes(out, ptr[:]) {
		c.X[0] = 0
	}
}

func (m *nativeModule) getOwnedUVLoop(addr uint64, managed bool) *nativeUVLoop {
	if loop := m.uv.loops[addr]; loop != nil {
		return loop
	}
	if uvLoopSize > maxNativeBytes-m.rt.nativeBytes || len(m.uv.loops) >= uvMaxLoops {
		return nil
	}
	m.cpu.Mem.Map(addr, make([]byte, uvLoopSize), "libuv loop")
	loop, errno := m.initUVLoop(addr)
	if errno != 0 {
		m.cpu.Mem.Unmap(addr)
		return nil
	}
	loop.owned, loop.managed = true, managed
	m.rt.nativeBytes += uvLoopSize
	return loop
}

func (m *nativeModule) initUVLoop(addr uint64) (*nativeUVLoop, int32) {
	if addr == 0 || addr%8 != 0 {
		return nil, uvEINVAL
	}
	if m.uvRangeBusy(addr, uvLoopSize) {
		return nil, uvEBUSY
	}
	if len(m.uv.loops) >= uvMaxLoops {
		return nil, uvENOMEM
	}
	var buf [uvLoopSize]byte
	binary.LittleEndian.PutUint64(buf[:], m.cpu.Mem.Read64(addr)) // Preserve loop.data.
	binary.LittleEndian.PutUint32(buf[64:], ^uint32(0))           // No backend fd.
	if !m.cpu.Mem.WriteBytes(addr, buf[:]) {
		return nil, uvEINVAL
	}
	loop := &nativeUVLoop{module: m, addr: addr}
	if m.uv.loops == nil {
		m.uv.loops = make(map[uint64]*nativeUVLoop)
	}
	m.uv.loops[addr] = loop
	return loop, 0
}

func (m *nativeModule) uvRangeBusy(addr, size uint64) bool {
	for base := range m.uv.loops {
		if addr < base+uvLoopSize && base < addr+size {
			return true
		}
	}
	for base := range m.uv.handles {
		if addr < base+uvAsyncSize && base < addr+size {
			return true
		}
	}
	return false
}

func (m *nativeModule) initUVAsync(loop *nativeUVLoop, addr, cb uint64) int32 {
	if loop == nil || addr == 0 || addr%8 != 0 || cb != 0 && !m.image.callable(cb) {
		return uvEINVAL
	}
	if m.uvRangeBusy(addr, uvAsyncSize) {
		return uvEBUSY
	}
	if len(m.uv.handles) >= uvMaxHandles {
		return uvENOMEM
	}
	var buf [uvAsyncSize]byte
	le := binary.LittleEndian
	le.PutUint64(buf[:], m.cpu.Mem.Read64(addr)) // Preserve handle.data.
	le.PutUint64(buf[8:], loop.addr)
	le.PutUint32(buf[16:], uvAsyncType)
	le.PutUint32(buf[88:], uvActive|uvRef)
	le.PutUint64(buf[96:], cb)
	if !m.cpu.Mem.WriteBytes(addr, buf[:]) {
		return uvEINVAL
	}
	if m.uv.handles == nil {
		m.uv.handles = make(map[uint64]*nativeUVHandle)
	}
	m.uv.handles[addr] = &nativeUVHandle{loop: loop, addr: addr, callback: cb, flags: uvActive | uvRef}
	loop.handles++
	loop.adjustRefs(1)
	return 0
}

func (l *nativeUVLoop) adjustRefs(delta int) {
	l.referenced += delta
	l.module.cpu.Mem.Write32(l.addr+8, uint32(l.referenced))
}

func (h *nativeUVHandle) flagsToGuest() {
	h.loop.module.cpu.Mem.Write32(h.addr+88, h.flags)
}

func (m *nativeModule) closeUVLoop(loop *nativeUVLoop) {
	m.rt.unscheduleNativeUV(loop)
	delete(m.uv.loops, loop.addr)
	if loop.owned {
		m.cpu.Mem.Unmap(loop.addr)
		m.rt.nativeBytes -= uvLoopSize
	}
}

func (m *nativeModule) releaseUV() {
	for _, loop := range m.uv.loops {
		m.closeUVLoop(loop)
	}
	if m.uv.strings != 0 {
		m.cpu.Mem.Unmap(uvStringsAddr)
		m.rt.nativeBytes -= m.uv.strings
	}
	m.uv = nativeUVState{}
}

func (m *nativeModule) uvCall(name string, c *arm64.CPU) error {
	x := &c.X
	addr := x[0]
	loop, handle := m.uv.loops[addr], m.uv.handles[addr]
	switch name {
	case "uv_default_loop":
		x[0] = 0
		if loop := m.getOwnedUVLoop(uvDefaultAddr, false); loop != nil {
			x[0] = loop.addr
		}
	case "uv_loop_init":
		_, errno := m.initUVLoop(addr)
		uvResult(c, errno)
	case "uv_loop_close":
		if loop == nil {
			uvResult(c, uvEINVAL)
		} else if loop.handles != 0 || loop.running || loop.managed {
			uvResult(c, uvEBUSY)
		} else {
			m.closeUVLoop(loop)
			x[0] = 0
		}
	case "uv_loop_alive":
		x[0] = 0
		if loop != nil && loop.alive() {
			x[0] = 1
		}
	case "uv_run":
		mode := int32(x[1])
		if loop == nil || mode < uvRunDefault || mode > uvRunNowait {
			uvResult(c, uvEINVAL)
		} else if m.uv.running {
			uvResult(c, uvEBUSY)
		} else {
			err := m.runUVLoop(loop, mode, false)
			x[0] = 0
			if loop.alive() {
				x[0] = 1
			}
			return err
		}
	case "uv_stop":
		if loop != nil {
			loop.stop = true
			c.Mem.Write32(addr+48, 1)
		}
	case "uv_async_init":
		uvResult(c, m.initUVAsync(loop, x[1], x[2]))
	case "uv_async_send":
		if handle == nil {
			uvResult(c, uvEINVAL)
		} else if handle.flags&uvClosing != 0 {
			uvResult(c, uvECANCELED)
		} else {
			if !handle.pending {
				handle.pending = true
				c.Mem.Write32(addr+120, 1)
				handle.loop.async = append(handle.loop.async, handle)
				m.rt.scheduleNativeUV(handle.loop)
			}
			x[0] = 0
		}
	case "uv_close":
		if handle != nil && handle.flags&uvClosing == 0 && (x[1] == 0 || m.image.callable(x[1])) {
			if handle.flags&uvRef != 0 {
				handle.loop.adjustRefs(-1)
			}
			handle.flags = handle.flags&^uvActive | uvClosing
			handle.flagsToGuest()
			handle.done = x[1]
			handle.loop.closing = append(handle.loop.closing, handle)
			m.rt.scheduleNativeUV(handle.loop)
		}
	case "uv_ref", "uv_unref":
		if handle != nil && handle.flags&uvClosing == 0 {
			if name == "uv_ref" && handle.flags&uvRef == 0 {
				handle.flags |= uvRef
				handle.loop.adjustRefs(1)
			} else if name == "uv_unref" && handle.flags&uvRef != 0 {
				handle.flags &^= uvRef
				handle.loop.adjustRefs(-1)
			}
			handle.flagsToGuest()
		}
	case "uv_has_ref", "uv_is_active", "uv_is_closing":
		var flags uint32
		if handle != nil {
			flags = handle.flags
		} else if name == "uv_is_closing" && c.Mem.Read32(addr+16) == uvAsyncType {
			flags = c.Mem.Read32(addr + 88)
		}
		x[0] = 0
		if name == "uv_has_ref" && flags&uvRef != 0 || name == "uv_is_active" && flags&uvActive != 0 ||
			name == "uv_is_closing" && flags&(uvClosing|uvClosed) != 0 {
			x[0] = 1
		}
	case "uv_loop_size":
		x[0] = uvLoopSize
	case "uv_handle_size":
		x[0] = ^uint64(0)
		if int32(addr) == uvAsyncType {
			x[0] = uvAsyncSize
		} else if int32(addr) == 5 { // UV_HANDLE
			x[0] = uvHandleSize
		}
	case "uv_handle_get_data", "uv_loop_get_data":
		x[0] = 0
		if handle != nil || loop != nil || name == "uv_handle_get_data" && c.Mem.Read32(addr+16) == uvAsyncType {
			x[0] = c.Mem.Read64(addr)
		}
	case "uv_handle_set_data", "uv_loop_set_data":
		if handle != nil || loop != nil || name == "uv_handle_set_data" && c.Mem.Read32(addr+16) == uvAsyncType {
			c.Mem.Write64(addr, x[1])
		}
	case "uv_handle_get_loop":
		x[0] = 0
		if handle != nil {
			x[0] = handle.loop.addr
		} else if c.Mem.Read32(addr+16) == uvAsyncType {
			x[0] = c.Mem.Read64(addr + 8)
		}
	case "uv_handle_get_type":
		x[0] = 0
		if handle != nil || c.Mem.Read32(addr+16) == uvAsyncType {
			x[0] = uvAsyncType
		}
	case "uv_backend_fd":
		uvResult(c, -1)
	case "uv_backend_timeout":
		x[0] = 0
		if loop != nil && loop.alive() && !loop.ready() && !loop.stop {
			uvResult(c, -1)
		}
	case "uv_strerror":
		x[0] = m.uvStrError(int32(addr))
	}
	return nil
}

func (m *nativeModule) runUVLoop(loop *nativeUVLoop, mode int32, host bool) error {
	m.uv.running, loop.running = true, true
	defer func() {
		m.uv.running, loop.running, loop.stop = false, false, false
		m.cpu.Mem.Write32(loop.addr+48, 0)
		m.rt.unscheduleNativeUV(loop)
		m.rt.scheduleNativeUV(loop)
	}()
	for round := 0; round < uvMaxRounds && !loop.stop && loop.ready() && (host || loop.alive()); round++ {
		if err := m.runUVIteration(loop); err != nil {
			// A trapped guest callback cannot be retried safely.
			m.clearUVWork(loop)
			return err
		}
		if mode != uvRunDefault {
			break
		}
	}
	return nil
}

func (m *nativeModule) runUVIteration(loop *nativeUVLoop) error {
	async := loop.async
	loop.async, loop.spareAsync = loop.spareAsync[:0], nil
	defer func() {
		clear(async)
		loop.spareAsync = async[:0]
	}()
	for i, h := range async {
		if m.uv.handles[h.addr] != h {
			continue
		}
		h.pending = false
		m.cpu.Mem.Write32(h.addr+120, 0)
		if h.flags&uvClosing == 0 && h.callback != 0 {
			if _, err := m.callGuest(h.callback, h.addr); err != nil {
				// Clear pending state on the rest of the detached batch.
				for _, event := range async[i+1:] {
					if m.uv.handles[event.addr] == event {
						event.pending = false
						m.cpu.Mem.Write32(event.addr+120, 0)
					}
				}
				return fmt.Errorf("uv_async callback: %w", err)
			}
		}
	}
	closing := loop.closing
	loop.closing, loop.spareClosing = loop.spareClosing[:0], nil
	defer func() {
		clear(closing)
		loop.spareClosing = closing[:0]
	}()
	for i, h := range closing {
		m.finishUVHandle(h)
		if h.done != 0 {
			if _, err := m.callGuest(h.done, h.addr); err != nil {
				for _, remaining := range closing[i+1:] {
					m.finishUVHandle(remaining)
				}
				return fmt.Errorf("uv_close callback: %w", err)
			}
		}
	}
	return nil
}

func (m *nativeModule) finishUVHandle(h *nativeUVHandle) {
	h.flags = uvClosing | uvClosed
	h.flagsToGuest()
	m.cpu.Mem.Write32(h.addr+120, 0)
	h.loop.handles--
	delete(m.uv.handles, h.addr)
}

func (m *nativeModule) clearUVWork(loop *nativeUVLoop) {
	for _, h := range loop.async {
		if m.uv.handles[h.addr] == h {
			h.pending = false
			m.cpu.Mem.Write32(h.addr+120, 0)
		}
	}
	for _, h := range loop.closing {
		m.finishUVHandle(h)
	}
	clear(loop.async)
	clear(loop.closing)
	loop.async, loop.closing = loop.async[:0], loop.closing[:0]
}

var uvErrorText = [...]struct {
	code int32
	text string
}{
	{uvEINVAL, "invalid argument"},
	{uvEBUSY, "resource busy or locked"},
	{uvENOMEM, "not enough memory"},
	{uvECANCELED, "operation canceled"},
	{-38, "function not implemented"},
	{-11, "resource temporarily unavailable"},
	{-9, "bad file descriptor"},
	{-4095, "end of file"},
	{0, "Unknown system error"},
}

func (m *nativeModule) uvStrError(code int32) uint64 {
	var offset, total uint64
	found := false
	for _, item := range uvErrorText {
		if item.code == code || item.code == 0 && !found {
			offset, found = total, true
		}
		total += uint64(len(item.text) + 1)
	}
	if m.uv.strings == 0 {
		if total > maxNativeBytes-m.rt.nativeBytes {
			return 0
		}
		data := make([]byte, 0, total)
		for _, item := range uvErrorText {
			data = append(data, item.text...)
			data = append(data, 0)
		}
		m.cpu.Mem.Map(uvStringsAddr, data, "libuv error strings").ROEnd = total
		m.uv.strings = total
		m.rt.nativeBytes += total
	}
	return uvStringsAddr + offset
}
