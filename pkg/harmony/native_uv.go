package harmony

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	nativeUVLibrary = "libuv.so"

	// OpenHarmony's arm64 libuv SDK public structure layout.
	uvLoopSize   = 848
	uvHandleSize = 96
	uvAsyncSize  = 128
	uvTimerSize  = 152
	uvPollSize   = 160

	uvAsyncType  = 1
	uvHandleType = 5
	uvPollType   = 8
	uvTimerType  = 13

	uvPollReadable    = 1
	uvPollWritable    = 2
	uvPollDisconnect  = 4
	uvPollPrioritized = 8
	uvPollMask        = uvPollReadable | uvPollWritable | uvPollDisconnect | uvPollPrioritized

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

	uvEBADF     int32 = -9
	uvENOMEM    int32 = -12
	uvEBUSY     int32 = -16
	uvEINVAL    int32 = -22
	uvECANCELED int32 = -125
)

var nativeUVCalls = map[string]bool{
	"uv_loop_init": true, "uv_loop_close": true, "uv_loop_alive": true,
	"uv_run": true, "uv_stop": true, "uv_default_loop": true,
	"uv_async_init": true, "uv_async_send": true, "uv_close": true,
	"uv_timer_init": true, "uv_timer_start": true, "uv_timer_stop": true,
	"uv_timer_again": true, "uv_timer_set_repeat": true, "uv_timer_get_repeat": true,
	"uv_now": true, "uv_update_time": true,
	"uv_poll_init": true, "uv_poll_init_socket": true, "uv_poll_start": true, "uv_poll_stop": true,
	"uv_ref": true, "uv_unref": true, "uv_has_ref": true,
	"uv_is_active": true, "uv_is_closing": true,
	"uv_loop_size": true, "uv_handle_size": true,
	"uv_handle_get_data": true, "uv_handle_set_data": true, "uv_handle_get_loop": true, "uv_handle_get_type": true,
	"uv_loop_get_data": true, "uv_loop_set_data": true,
	"uv_backend_fd": true, "uv_backend_timeout": true,
	"uv_strerror": true,
}

type nativeUVState struct {
	loops       map[uint64]*nativeUVLoop
	handles     map[uint64]*nativeUVHandle
	running     bool
	strings     uint64
	nextTimerID uint64
}

type nativeUVLoop struct {
	module                *nativeModule
	addr                  uint64
	nowMS                 uint64
	epoch                 time.Time
	owned, managed        bool
	stop, running, queued bool
	handles, referenced   int
	async, spareAsync     []*nativeUVHandle
	timers                []*nativeUVHandle
	polls                 []*nativeUVHandle
	closing, spareClosing []*nativeUVHandle
}

type nativeUVHandle struct {
	loop                 *nativeUVLoop
	addr, callback, done uint64
	size                 uint64
	kind                 uint32
	flags                uint32
	pending              bool

	// Timer state (UV_TIMER)
	dueMS    uint64
	repeatMS uint64
	startID  uint64
	everRun  bool

	// Poll state (UV_POLL)
	pollFD     int32
	pollEvents uint32
}

func isKnownUVHandleType(t uint32) bool {
	return t == uvAsyncType || t == uvTimerType || t == uvPollType
}

func (l *nativeUVLoop) alive() bool {
	return l.referenced != 0 || len(l.closing) != 0
}

func (l *nativeUVLoop) syncHostClock() {
	if l.managed && l.module != nil && l.module.rt != nil && l.module.rt.nativeVSync.timestamped {
		ns := l.module.rt.nativeVSync.lastNS
		if ns >= 0 {
			ms := uint64(ns / 1_000_000)
			if ms > l.nowMS {
				l.nowMS = ms
			}
		}
	}
}

func (l *nativeUVLoop) updateWallTime() {
	if l.managed && l.module != nil && l.module.rt != nil && l.module.rt.nativeVSync.timestamped {
		l.syncHostClock()
		return
	}
	if l.epoch.IsZero() {
		l.epoch = time.Now()
		return
	}
	elapsed := uint64(max(0, time.Since(l.epoch).Milliseconds()))
	if elapsed > l.nowMS {
		l.nowMS = elapsed
	}
}

func (l *nativeUVLoop) hasDueTimers() bool {
	l.syncHostClock()
	for _, h := range l.timers {
		if h.flags&uvActive != 0 && h.flags&uvClosing == 0 && h.dueMS <= l.nowMS {
			return true
		}
	}
	return false
}

func (l *nativeUVLoop) hasActiveTimers() bool {
	for _, h := range l.timers {
		if h.flags&uvActive != 0 && h.flags&uvClosing == 0 {
			return true
		}
	}
	return false
}

func (l *nativeUVLoop) nextTimerDeadline() (uint64, bool) {
	var best uint64
	found := false
	for _, h := range l.timers {
		if h.flags&uvActive == 0 || h.flags&uvClosing != 0 {
			continue
		}
		if !found || h.dueMS < best {
			best, found = h.dueMS, true
		}
	}
	return best, found
}

func (l *nativeUVLoop) hasReadyPolls() bool {
	for _, h := range l.polls {
		if h.flags&uvActive != 0 && h.flags&uvClosing == 0 {
			if ev, status := l.module.pollUVStatus(h); ev != 0 || status < 0 {
				return true
			}
		}
	}
	return false
}

func (l *nativeUVLoop) ready() bool {
	return len(l.async) != 0 || len(l.closing) != 0 || l.hasDueTimers() || l.hasReadyPolls()
}

func uvResult(c *arm64.CPU, n int32) {
	c.X[0] = uint64(int64(n))
}

func (m *nativeModule) getNapiUVLoop(c *arm64.CPU) {
	env, out := c.X[0], c.X[1]
	c.X[0] = 1 // napi_invalid_arg
	if _, ok := c.Mem.WritableSlice(out, 8); env != napiEnv || out == 0 || !ok {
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
	loop.syncHostClock()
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
	loop := &nativeUVLoop{module: m, addr: addr, epoch: time.Now()}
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
	for base, h := range m.uv.handles {
		hSize := h.size
		if hSize == 0 {
			hSize = uvAsyncSize
		}
		if addr < base+hSize && base < addr+size {
			return true
		}
	}
	return false
}

func (m *nativeModule) initUVBaseHandle(loop *nativeUVLoop, addr, size uint64, kind, initFlags uint32) (*nativeUVHandle, int32) {
	if loop == nil || addr == 0 || addr%8 != 0 {
		return nil, uvEINVAL
	}
	if m.uvRangeBusy(addr, size) {
		return nil, uvEBUSY
	}
	if len(m.uv.handles) >= uvMaxHandles {
		return nil, uvENOMEM
	}
	buf := make([]byte, size)
	le := binary.LittleEndian
	le.PutUint64(buf[0:8], m.cpu.Mem.Read64(addr)) // Preserve handle.data.
	le.PutUint64(buf[8:16], loop.addr)
	le.PutUint32(buf[16:20], kind)
	le.PutUint32(buf[88:92], initFlags)
	if !m.cpu.Mem.WriteBytes(addr, buf) {
		return nil, uvEINVAL
	}
	if m.uv.handles == nil {
		m.uv.handles = make(map[uint64]*nativeUVHandle)
	}
	h := &nativeUVHandle{
		loop:  loop,
		addr:  addr,
		size:  size,
		kind:  kind,
		flags: initFlags,
	}
	m.uv.handles[addr] = h
	loop.handles++
	if initFlags&(uvActive|uvRef) == (uvActive | uvRef) {
		loop.adjustRefs(1)
	}
	return h, 0
}

func (m *nativeModule) initUVAsync(loop *nativeUVLoop, addr, cb uint64) int32 {
	if cb != 0 && !m.image.callable(cb) {
		return uvEINVAL
	}
	h, errno := m.initUVBaseHandle(loop, addr, uvAsyncSize, uvAsyncType, uvActive|uvRef)
	if errno != 0 {
		return errno
	}
	h.callback = cb
	m.cpu.Mem.Write64(addr+96, cb)
	return 0
}

func (m *nativeModule) initUVTimer(loop *nativeUVLoop, addr uint64) int32 {
	// In libuv, uv_timer_init marks the handle UV_HANDLE_REF (not active until uv_timer_start).
	_, errno := m.initUVBaseHandle(loop, addr, uvTimerSize, uvTimerType, uvRef)
	return errno
}

func (m *nativeModule) startUVTimer(h *nativeUVHandle, cb, timeoutMS, repeatMS uint64) int32 {
	if h == nil || h.kind != uvTimerType || h.flags&uvClosing != 0 || cb == 0 || !m.image.callable(cb) {
		return uvEINVAL
	}
	m.stopUVTimer(h)
	h.loop.syncHostClock()
	var due uint64
	if timeoutMS > math.MaxUint64-h.loop.nowMS {
		due = math.MaxUint64
	} else {
		due = h.loop.nowMS + timeoutMS
	}
	m.uv.nextTimerID++
	h.callback = cb
	h.dueMS = due
	h.repeatMS = repeatMS
	h.startID = m.uv.nextTimerID
	h.everRun = true
	if h.flags&uvRef != 0 {
		h.loop.adjustRefs(1)
	}
	h.flags |= uvActive
	h.flagsToGuest()
	mem := m.cpu.Mem
	mem.Write64(h.addr+96, cb)
	mem.Write64(h.addr+128, due)
	mem.Write64(h.addr+136, repeatMS)
	mem.Write64(h.addr+144, h.startID)
	h.loop.timers = append(h.loop.timers, h)
	m.rt.scheduleNativeUV(h.loop)
	m.rt.requestVSync()
	return 0
}

func (m *nativeModule) stopUVTimer(h *nativeUVHandle) int32 {
	if h == nil || h.kind != uvTimerType {
		return uvEINVAL
	}
	if h.flags&uvActive != 0 {
		if h.flags&uvRef != 0 {
			h.loop.adjustRefs(-1)
		}
		h.flags &^= uvActive
		h.flagsToGuest()
	}
	timers := h.loop.timers
	for i, item := range timers {
		if item == h {
			copy(timers[i:], timers[i+1:])
			timers[len(timers)-1] = nil
			h.loop.timers = timers[:len(timers)-1]
			break
		}
	}
	return 0
}

func (m *nativeModule) initUVPoll(loop *nativeUVLoop, addr uint64, fd int32) int32 {
	if fd < 0 || m.rawfile.fds[fd] == nil {
		return uvEBADF
	}
	h, errno := m.initUVBaseHandle(loop, addr, uvPollSize, uvPollType, uvRef)
	if errno != 0 {
		return errno
	}
	h.pollFD = fd
	return 0
}

func (m *nativeModule) startUVPoll(h *nativeUVHandle, events uint32, cb uint64) int32 {
	if h == nil || h.kind != uvPollType || h.flags&uvClosing != 0 || cb == 0 || !m.image.callable(cb) || events&^uvPollMask != 0 {
		return uvEINVAL
	}
	if m.rawfile.fds[h.pollFD] == nil {
		return uvEBADF
	}
	m.stopUVPoll(h)
	if events == 0 {
		return 0
	}
	h.callback = cb
	h.pollEvents = events
	if h.flags&uvRef != 0 {
		h.loop.adjustRefs(1)
	}
	h.flags |= uvActive
	h.flagsToGuest()
	m.cpu.Mem.Write64(h.addr+96, cb)
	h.loop.polls = append(h.loop.polls, h)
	m.rt.scheduleNativeUV(h.loop)
	m.rt.requestVSync()
	return 0
}

func (m *nativeModule) stopUVPoll(h *nativeUVHandle) int32 {
	if h == nil || h.kind != uvPollType {
		return uvEINVAL
	}
	if h.flags&uvActive != 0 {
		if h.flags&uvRef != 0 {
			h.loop.adjustRefs(-1)
		}
		h.flags &^= uvActive
		h.flagsToGuest()
	}
	polls := h.loop.polls
	for i, item := range polls {
		if item == h {
			copy(polls[i:], polls[i+1:])
			polls[len(polls)-1] = nil
			h.loop.polls = polls[:len(polls)-1]
			break
		}
	}
	return 0
}

func (m *nativeModule) pollUVStatus(h *nativeUVHandle) (uint32, int32) {
	if m.rawfile.fds[h.pollFD] == nil {
		return 0, uvEBADF
	}
	// Read-only rawfile virtual descriptors are always immediately readable in POSIX poll().
	var ready uint32
	if h.pollEvents&uvPollReadable != 0 {
		ready |= uvPollReadable
	}
	return ready, 0
}

// adjustRefs maintains loop.active_handles (the count of active AND ref'd handles).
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
	case "uv_now":
		x[0] = 0
		if loop != nil {
			loop.syncHostClock()
			x[0] = loop.nowMS
		}
	case "uv_update_time":
		if loop != nil {
			loop.updateWallTime()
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
		if handle == nil || handle.kind != uvAsyncType {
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
	case "uv_timer_init":
		uvResult(c, m.initUVTimer(loop, x[1]))
	case "uv_timer_start":
		uvResult(c, m.startUVTimer(handle, x[1], x[2], x[3]))
	case "uv_timer_stop":
		uvResult(c, m.stopUVTimer(handle))
	case "uv_timer_again":
		if handle == nil || handle.kind != uvTimerType || handle.flags&uvClosing != 0 || !handle.everRun || handle.callback == 0 {
			uvResult(c, uvEINVAL)
		} else if handle.repeatMS == 0 {
			m.stopUVTimer(handle)
			x[0] = 0
		} else {
			uvResult(c, m.startUVTimer(handle, handle.callback, handle.repeatMS, handle.repeatMS))
		}
	case "uv_timer_set_repeat":
		if handle != nil && handle.kind == uvTimerType {
			handle.repeatMS = x[1]
			c.Mem.Write64(handle.addr+136, x[1])
		}
	case "uv_timer_get_repeat":
		x[0] = 0
		if handle != nil && handle.kind == uvTimerType {
			x[0] = handle.repeatMS
		}
	case "uv_poll_init", "uv_poll_init_socket":
		uvResult(c, m.initUVPoll(loop, x[1], int32(x[2])))
	case "uv_poll_start":
		uvResult(c, m.startUVPoll(handle, uint32(x[1]), x[2]))
	case "uv_poll_stop":
		uvResult(c, m.stopUVPoll(handle))
	case "uv_close":
		if handle != nil && handle.flags&uvClosing == 0 && (x[1] == 0 || m.image.callable(x[1])) {
			switch handle.kind {
			case uvTimerType:
				m.stopUVTimer(handle)
			case uvPollType:
				m.stopUVPoll(handle)
			default:
				if handle.flags&(uvActive|uvRef) == (uvActive | uvRef) {
					handle.loop.adjustRefs(-1)
				}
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
				if handle.flags&uvActive != 0 {
					handle.loop.adjustRefs(1)
				}
			} else if name == "uv_unref" && handle.flags&uvRef != 0 {
				handle.flags &^= uvRef
				if handle.flags&uvActive != 0 {
					handle.loop.adjustRefs(-1)
				}
			}
			handle.flagsToGuest()
		}
	case "uv_has_ref", "uv_is_active", "uv_is_closing":
		var flags uint32
		if handle != nil {
			flags = handle.flags
		} else if name == "uv_is_closing" && isKnownUVHandleType(c.Mem.Read32(addr+16)) {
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
		switch int32(addr) {
		case uvAsyncType:
			x[0] = uvAsyncSize
		case uvHandleType:
			x[0] = uvHandleSize
		case uvPollType:
			x[0] = uvPollSize
		case uvTimerType:
			x[0] = uvTimerSize
		}
	case "uv_handle_get_data", "uv_loop_get_data":
		x[0] = 0
		if handle != nil || loop != nil || name == "uv_handle_get_data" && isKnownUVHandleType(c.Mem.Read32(addr+16)) {
			x[0] = c.Mem.Read64(addr)
		}
	case "uv_handle_set_data", "uv_loop_set_data":
		if handle != nil || loop != nil || name == "uv_handle_set_data" && isKnownUVHandleType(c.Mem.Read32(addr+16)) {
			c.Mem.Write64(addr, x[1])
		}
	case "uv_handle_get_loop":
		x[0] = 0
		if handle != nil {
			x[0] = handle.loop.addr
		} else if isKnownUVHandleType(c.Mem.Read32(addr + 16)) {
			x[0] = c.Mem.Read64(addr + 8)
		}
	case "uv_handle_get_type":
		x[0] = 0
		if handle != nil {
			x[0] = uint64(handle.kind)
		} else if kind := c.Mem.Read32(addr + 16); isKnownUVHandleType(kind) {
			x[0] = uint64(kind)
		}
	case "uv_backend_fd":
		uvResult(c, -1)
	case "uv_backend_timeout":
		x[0] = 0
		if loop != nil && loop.alive() && !loop.ready() && !loop.stop {
			loop.syncHostClock()
			if due, ok := loop.nextTimerDeadline(); ok {
				if due <= loop.nowMS {
					x[0] = 0
				} else if diff := due - loop.nowMS; diff > math.MaxInt32 {
					x[0] = math.MaxInt32
				} else {
					x[0] = diff
				}
			} else {
				uvResult(c, -1)
			}
		}
	case "uv_strerror":
		x[0] = m.uvStrError(int32(addr))
	}
	return nil
}

func (m *nativeModule) runUVLoop(loop *nativeUVLoop, mode int32, host bool) error {
	m.uv.running, loop.running = true, true
	loop.syncHostClock()
	defer func() {
		m.uv.running, loop.running, loop.stop = false, false, false
		m.cpu.Mem.Write32(loop.addr+48, 0)
		m.rt.unscheduleNativeUV(loop)
		m.rt.scheduleNativeUV(loop)
	}()
	for round := 0; round < uvMaxRounds && !loop.stop && (host || loop.alive()); round++ {
		if !loop.ready() {
			// On a standalone manual loop, UV_RUN_ONCE / UV_RUN_DEFAULT blocks until
			// the next due timer; advance the loop's virtual clock deterministically.
			if !host && !loop.managed && mode != uvRunNowait && loop.alive() {
				if due, ok := loop.nextTimerDeadline(); ok && due > loop.nowMS {
					loop.nowMS = due
				}
			}
			if !loop.ready() {
				break
			}
		}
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
	loop.syncHostClock()

	// 1. Due timers (coalescing missed repeating periods into one firing per turn).
	if len(loop.timers) != 0 {
		dueBatch := make([]*nativeUVHandle, 0, len(loop.timers))
		var dueIDs []uint64
		for _, h := range loop.timers {
			if h.flags&uvActive != 0 && h.flags&uvClosing == 0 && h.dueMS <= loop.nowMS {
				dueBatch = append(dueBatch, h)
				dueIDs = append(dueIDs, h.startID)
			}
		}
		for idx, h := range dueBatch {
			if loop.stop {
				break
			}
			if m.uv.handles[h.addr] != h || h.flags&uvActive == 0 || h.flags&uvClosing != 0 || h.startID != dueIDs[idx] {
				continue
			}
			if h.repeatMS != 0 {
				// Coalesce missed intervals so resuming after a long pause fires once
				// and keeps the original repeat cadence beyond loop.nowMS.
				steps := (loop.nowMS-h.dueMS)/h.repeatMS + 1
				if steps > (math.MaxUint64-h.dueMS)/h.repeatMS {
					h.dueMS = math.MaxUint64
				} else {
					h.dueMS += steps * h.repeatMS
				}
				m.cpu.Mem.Write64(h.addr+128, h.dueMS)
			} else {
				m.stopUVTimer(h)
			}
			if h.callback != 0 {
				if _, err := m.callGuest(h.callback, h.addr); err != nil {
					return fmt.Errorf("uv_timer callback: %w", err)
				}
			}
		}
	}

	// 2. Async notifications.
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

	// 3. Ready FD polls.
	if len(loop.polls) != 0 && !loop.stop {
		pollBatch := append([]*nativeUVHandle(nil), loop.polls...)
		for _, h := range pollBatch {
			if loop.stop {
				break
			}
			if m.uv.handles[h.addr] != h || h.flags&uvActive == 0 || h.flags&uvClosing != 0 {
				continue
			}
			ev, status := m.pollUVStatus(h)
			if ev == 0 && status == 0 {
				continue
			}
			if status < 0 {
				m.stopUVPoll(h)
			}
			if h.callback != 0 {
				if _, err := m.callGuest(h.callback, h.addr, uint64(int64(status)), uint64(ev)); err != nil {
					return fmt.Errorf("uv_poll callback: %w", err)
				}
			}
		}
	}

	// 4. Closing handles.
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
	if h.kind == uvAsyncType {
		m.cpu.Mem.Write32(h.addr+120, 0)
	}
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
	for _, h := range append([]*nativeUVHandle(nil), loop.timers...) {
		m.stopUVTimer(h)
	}
	for _, h := range append([]*nativeUVHandle(nil), loop.polls...) {
		m.stopUVPoll(h)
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
	{uvEBADF, "bad file descriptor"},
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
