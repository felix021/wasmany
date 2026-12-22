package harmony

import "github.com/felix021/wasmany/pkg/ios/arm64"

const (
	nativeQoSLibrary = "libqos.so"
	maxQoSLevel      = 5
)

var nativeQoSCalls = map[string]bool{
	"OH_QoS_SetThreadQoS":   true,
	"OH_QoS_ResetThreadQoS": true,
	"OH_QoS_GetThreadQoS":   true,
}

func qosThreadID(c *arm64.CPU) uint64 {
	if c == nil || c.ThreadID == 0 {
		return arm64.MainThreadID
	}
	return c.ThreadID
}

func (m *nativeModule) qosCall(name string, c *arm64.CPU) {
	x := &c.X
	tid := qosThreadID(c)
	switch name {
	case "OH_QoS_SetThreadQoS":
		level := int32(x[0])
		if level < 0 || level > maxQoSLevel {
			x[0] = ^uint64(0)
			return
		}
		if m.qos == nil {
			m.qos = make(map[uint64]uint32)
		}
		m.qos[tid] = uint32(level)
		x[0] = 0
	case "OH_QoS_ResetThreadQoS":
		if m.qos != nil {
			delete(m.qos, tid)
		}
		x[0] = 0
	case "OH_QoS_GetThreadQoS":
		out := x[0]
		level, ok := m.qos[tid]
		if !ok || !napiWritable(c.Mem, out, 4) {
			x[0] = ^uint64(0)
			return
		}
		c.Mem.Write32(out, level)
		x[0] = 0
	default:
		x[0] = ^uint64(0)
	}
}

func (m *nativeModule) forgetQoSThread(threadID uint64) {
	if m.qos != nil {
		delete(m.qos, threadID)
	}
}
