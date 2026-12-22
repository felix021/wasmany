package harmony

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeVSyncCalls = map[string]bool{
	"OH_NativeVSync_Create":                        true,
	"OH_NativeVSync_Destroy":                       true,
	"OH_NativeVSync_RequestFrame":                  true,
	"OH_NativeVSync_RequestFrameWithMultiCallback": true,
	"OH_NativeVSync_GetPeriod":                     true,
}

const (
	vsyncInvalid          = 40001000
	vsyncUnavailable      = 50401000
	maxVSyncInstances     = 64
	maxVSyncRequests      = 256
	nominalVSyncPeriodNS  = 16_666_667
	vsyncIdleThresholdNS  = 50_000_000
	nativeVSyncHandleBase = 0x300000000000
)

type nativeVSyncState struct {
	instances           map[uint64]*nativeVSync
	pending, spare      []nativeVSyncRequest
	notify              func()
	next                uint64
	lastNS, periodNS    int64
	armed, ticking      bool
	timestamped, sample bool
}

type nativeVSync struct {
	module      *nativeModule
	handle      uint64
	periodNS    int64
	singleIndex int // One-based slot of the replaceable single callback.
}

type nativeVSyncRequest struct {
	owner    *nativeVSync
	pc, data uint64
	single   bool
}

func (m *nativeModule) vsyncCall(name string, c *arm64.CPU) {
	rt, x := m.rt, &c.X
	v := &rt.nativeVSync
	if name == "OH_NativeVSync_Create" {
		address, length := x[0], uint64(uint32(x[1]))
		x[0] = 0
		if address == 0 || length > 256 || len(v.instances) >= maxVSyncInstances {
			return
		}
		if _, ok := c.Mem.Slice(address, length); !ok {
			return
		}
		if v.instances == nil {
			v.instances = make(map[uint64]*nativeVSync)
		}
		v.next += 16
		handle := nativeVSyncHandleBase + v.next
		v.instances[handle] = &nativeVSync{module: m, handle: handle}
		x[0] = handle
		return
	}
	owner := v.instances[x[0]]
	x[0] = vsyncInvalid
	if owner == nil || owner.module != m {
		return
	}
	switch name {
	case "OH_NativeVSync_Destroy":
		v.destroy(owner)
	case "OH_NativeVSync_GetPeriod":
		if out, ok := c.Mem.WritableSlice(x[1], 8); ok && owner.periodNS > 0 {
			binary.LittleEndian.PutUint64(out, uint64(owner.periodNS))
			x[0] = 0
		}
	case "OH_NativeVSync_RequestFrame", "OH_NativeVSync_RequestFrameWithMultiCallback":
		if !m.image.callable(x[1]) {
			return
		}
		single := name == "OH_NativeVSync_RequestFrame"
		request := nativeVSyncRequest{owner: owner, pc: x[1], data: x[2], single: single}
		if single && owner.singleIndex != 0 {
			v.pending[owner.singleIndex-1] = request
		} else {
			if len(v.pending) >= maxVSyncRequests {
				x[0] = vsyncUnavailable
				return
			}
			v.pending = append(v.pending, request)
			if single {
				owner.singleIndex = len(v.pending)
			}
		}
		x[0] = 0
	}
}

func (v *nativeVSyncState) cancel(owner *nativeVSync) {
	keep := v.pending[:0]
	for _, request := range v.pending {
		if request.owner != owner {
			keep = append(keep, request)
			if request.single {
				request.owner.singleIndex = len(keep)
			}
		}
	}
	clear(v.pending[len(keep):])
	v.pending = keep
	owner.singleIndex = 0
}

func (v *nativeVSyncState) destroy(owner *nativeVSync) {
	v.cancel(owner)
	delete(v.instances, owner.handle)
}

func (v *nativeVSyncState) forgetModule(module *nativeModule) {
	for _, owner := range v.instances {
		if owner.module == module {
			v.destroy(owner)
		}
	}
}

// SetVSyncNotifier connects the runtime to the host's one-shot frame clock.
// The notification may run under the runtime lock and must queue work only.
func (rt *Runtime) SetVSyncNotifier(notify func()) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.nativeVSync.notify = notify
	rt.nativeVSync.armed = false
	rt.requestVSync()
}

func (rt *Runtime) requestVSync() {
	v := &rt.nativeVSync
	if (len(v.pending) != 0 || len(rt.nativeUV.pending) != 0 || rt.hasPendingManagedUVTimers() || rt.hasReadyNativePthreads()) && v.notify != nil && !rt.backgrounded && !v.ticking && !v.armed {
		v.armed = true
		v.notify()
	}
}

// TickVSync delivers a host monotonic frame timestamp in milliseconds.
// Only callbacks queued before this tick run. A request made by a callback
// schedules the next frame. The result indicates a new UI snapshot is due.
func (rt *Runtime) TickVSync(timestampMS float64) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	v := &rt.nativeVSync
	if rt.backgrounded {
		return false
	}
	if len(v.pending) == 0 && len(rt.nativeUV.pending) == 0 && !rt.hasPendingManagedUVTimers() && !rt.hasReadyNativePthreads() {
		v.armed = false
		return false
	}
	ns := math.Round(timestampMS * 1e6)
	if math.IsNaN(ns) || ns < 0 || ns >= float64(math.MaxInt64) || v.timestamped && int64(ns) <= v.lastNS {
		v.armed = false
		rt.requestVSync()
		return false
	}

	timestamp := int64(ns)
	if v.sample && timestamp-v.lastNS <= vsyncIdleThresholdNS {
		v.periodNS = timestamp - v.lastNS
	}
	if v.periodNS == 0 {
		v.periodNS = nominalVSyncPeriodNS
	}
	v.sample, v.timestamped, v.lastNS = true, true, timestamp
	v.armed, v.ticking = false, true
	batch := v.pending
	v.pending, v.spare = v.spare[:0], nil
	defer func() {
		clear(batch)
		v.spare = batch[:0]
		v.ticking = false
		rt.requestVSync()
	}()
	for _, request := range batch {
		if request.single {
			request.owner.singleIndex = 0
		}
	}
	ran, steps := rt.runReadyNativeUV()
	for _, request := range batch {
		owner := request.owner
		if v.instances[owner.handle] != owner {
			continue
		}
		if steps >= maxNativeSteps {
			rt.actionDiagnostic = "native VSync execution limit"
			rt.invalidateArkSnapshot()
			return true
		}
		if !ran {
			rt.actionDiagnostic = ""
			// A raw callback may change native data consumed by the next
			// ArkUI build without making any N-API or drawing calls.
			rt.invalidateArkSnapshot()
		}
		ran = true
		owner.periodNS = v.periodNS
		ctx := &pandaExecCtx{rt: rt, nativeSteps: steps}
		err := owner.module.runVSyncCallback(ctx, request, timestamp)
		steps = ctx.nativeSteps
		if err != nil || ctx.unsupported != "" {
			if err == nil {
				err = fmt.Errorf("%s", ctx.unsupported)
			}
			v.cancel(owner)
			rt.actionDiagnostic = fmt.Sprintf("native VSync %s: %v", owner.module.name, err)
			rt.invalidateArkSnapshot()
			return true
		}
	}
	return rt.runReadyNativePthreads() || ran
}

func (m *nativeModule) runVSyncCallback(ctx *pandaExecCtx, request nativeVSyncRequest, timestamp int64) error {
	m.cpu.Steps = 0
	m.cpu.MaxSteps = maxNativeSteps - ctx.nativeSteps
	m.ctx = ctx
	defer func() {
		clear(m.handles)
		m.handles = m.handles[:0]
		m.ctx = nil
		m.work, m.drawing.work, m.window.work, m.rawfile.work = 0, 0, 0, 0
		ctx.nativeSteps += m.cpu.Steps
	}()
	_, err := m.callGuest(request.pc, uint64(timestamp), request.data)
	return err
}
