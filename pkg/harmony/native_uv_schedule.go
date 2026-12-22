package harmony

import "fmt"

type nativeUVSchedule struct {
	pending []*nativeUVLoop
	spare   []*nativeUVLoop
}

func (rt *Runtime) scheduleNativeUV(loop *nativeUVLoop) {
	if loop.managed && loop.ready() && !loop.queued {
		loop.queued = true
		rt.nativeUV.pending = append(rt.nativeUV.pending, loop)
	}
}

func (rt *Runtime) hasPendingManagedUVTimers() bool {
	for _, m := range rt.native {
		if m.failure != nil {
			continue
		}
		for _, loop := range m.uv.loops {
			if loop.managed && loop.hasActiveTimers() {
				return true
			}
		}
	}
	return false
}

func (rt *Runtime) wakeDueManagedUVTimers() {
	for _, m := range rt.native {
		if m.failure != nil {
			continue
		}
		for _, loop := range m.uv.loops {
			if loop.managed && loop.ready() {
				rt.scheduleNativeUV(loop)
			}
		}
	}
}

func (rt *Runtime) unscheduleNativeUV(loop *nativeUVLoop) {
	if !loop.queued {
		return
	}
	q := rt.nativeUV.pending
	for i, pending := range q {
		if pending == loop {
			copy(q[i:], q[i+1:])
			q[len(q)-1] = nil
			rt.nativeUV.pending = q[:len(q)-1]
			break
		}
	}
	loop.queued = false
}

func (rt *Runtime) runReadyNativeUV() (bool, uint64) {
	rt.wakeDueManagedUVTimers()
	state := &rt.nativeUV
	batch := state.pending
	state.pending, state.spare = state.spare[:0], nil
	defer func() {
		clear(batch)
		state.spare = batch[:0]
	}()
	for _, loop := range batch {
		loop.queued = false
	}
	ran := false
	var steps uint64
	for _, loop := range batch {
		m := loop.module
		if m.failure != nil || !loop.ready() || m.uv.loops[loop.addr] != loop {
			continue
		}
		if steps >= maxNativeSteps {
			rt.scheduleNativeUV(loop)
			continue
		}
		if !ran {
			ran = true
			rt.actionDiagnostic = ""
			rt.invalidateArkSnapshot()
		}
		ctx := &pandaExecCtx{rt: rt, nativeSteps: steps, trackViewWrites: true}
		leave := m.enterCall(ctx, 0)
		err := m.runUVLoop(loop, uvRunNowait, true)
		leave()
		steps = ctx.nativeSteps
		if err != nil || ctx.unsupported != "" {
			if err == nil {
				err = fmt.Errorf("%s", ctx.unsupported)
			}
			rt.actionDiagnostic = fmt.Sprintf("native libuv %s: %v", m.name, err)
		}
	}
	return ran, steps
}
