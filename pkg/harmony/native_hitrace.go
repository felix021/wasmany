package harmony

import (
	"context"
	"runtime/trace"
	"strconv"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	nativeHiTraceLibrary = "libhitrace_ndk.z.so"
	nativeHiTraceNameMax = 256
	nativeHiTraceDepth   = 32
	nativeHiTraceAsync   = 128
)

var nativeHiTraceCalls = map[string]bool{
	"OH_HiTrace_StartTrace":       true,
	"OH_HiTrace_FinishTrace":      true,
	"OH_HiTrace_StartAsyncTrace":  true,
	"OH_HiTrace_FinishAsyncTrace": true,
}

type nativeHiTraceFrame struct {
	owner *nativeModule
	ctx   context.Context
	task  *trace.Task
}

type nativeHiTraceStack struct {
	frames  []nativeHiTraceFrame
	skipped int
}

type nativeHiTraceKey struct {
	name string
	id   int32
}

type nativeHiTraceState struct {
	main  nativeHiTraceStack
	async map[nativeHiTraceKey]nativeHiTraceFrame
}

func (m *nativeModule) hiTraceCall(name string, c *arm64.CPU) {
	state := &m.rt.nativeHiTrace
	stack := &state.main
	if thread := m.pthreads.active; thread != nil {
		stack = &thread.hiTrace
	}
	if name == "OH_HiTrace_FinishTrace" {
		stack.finish()
		return
	}
	enabled := trace.IsEnabled()
	if !enabled && (name != "OH_HiTrace_FinishAsyncTrace" || len(state.async) == 0) {
		if name == "OH_HiTrace_StartTrace" && (len(stack.frames) != 0 || stack.skipped != 0) {
			stack.skipped++
		}
		return
	}
	label, terminated := c.Mem.CStringBytes(c.X[0], nativeHiTraceNameMax)
	if !terminated || len(label) == 0 {
		// FinishTrace has no label. Consume its matching end without popping the parent.
		if name == "OH_HiTrace_StartTrace" && (len(stack.frames) != 0 || stack.skipped != 0) {
			stack.skipped++
		}
		return
	}
	key := nativeHiTraceKey{name: string(label), id: int32(c.X[1])}
	switch name {
	case "OH_HiTrace_StartTrace":
		if stack.skipped != 0 || len(stack.frames) == nativeHiTraceDepth {
			stack.skipped++
			return
		}
		parent := context.Background()
		if n := len(stack.frames); n != 0 {
			parent = stack.frames[n-1].ctx
		}
		stack.frames = append(stack.frames, m.startHiTrace(parent, key.name, "OH_HiTrace"))
	case "OH_HiTrace_StartAsyncTrace":
		if len(state.async) >= nativeHiTraceAsync || state.async[key].task != nil {
			return
		}
		frame := m.startHiTrace(context.Background(), key.name, "OH_HiTrace async")
		trace.Log(frame.ctx, "task ID", strconv.FormatInt(int64(key.id), 10))
		if state.async == nil {
			state.async = make(map[nativeHiTraceKey]nativeHiTraceFrame)
		}
		state.async[key] = frame
	case "OH_HiTrace_FinishAsyncTrace":
		if frame, ok := state.async[key]; ok {
			frame.task.End()
			delete(state.async, key)
		}
	}
}

func (m *nativeModule) startHiTrace(parent context.Context, label, kind string) nativeHiTraceFrame {
	ctx, task := trace.NewTask(parent, kind)
	trace.Log(ctx, "name", label)
	return nativeHiTraceFrame{owner: m, ctx: ctx, task: task}
}

func (s *nativeHiTraceStack) finish() {
	if s.skipped > 0 {
		s.skipped--
		return
	}
	if n := len(s.frames); n != 0 {
		s.frames[n-1].task.End()
		s.frames[n-1] = nativeHiTraceFrame{}
		s.frames = s.frames[:n-1]
	}
}

func (s *nativeHiTraceStack) close() {
	s.skipped = 0
	for len(s.frames) > 0 {
		s.finish()
	}
	s.frames = nil
}

func (m *nativeModule) closeHiTrace() {
	state := &m.rt.nativeHiTrace
	stack := &state.main
	frames := stack.frames
	for i := len(frames) - 1; i >= 0; i-- {
		if frames[i].owner == m {
			frames[i].task.End()
		}
	}
	stack.frames = frames[:0]
	for _, frame := range frames {
		if frame.owner != m {
			stack.frames = append(stack.frames, frame)
		}
	}
	clear(frames[len(stack.frames):])
	if len(stack.frames) == 0 {
		stack.close()
	}
	for key, frame := range state.async {
		if frame.owner == m {
			frame.task.End()
			delete(state.async, key)
		}
	}
}
