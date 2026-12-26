package elfjni

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

// In strict mode a guest's SIGSEGV handler sees the fault and decides how to go on.
func TestSegvHandler(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("C++ engine unavailable")
	}
	old := arm64cpp.CurrentFaultMode()
	arm64cpp.SetFaultMode(arm64cpp.FaultStrict)
	defer arm64cpp.SetFaultMode(old)
	r := newTestELFRuntime(t)
	defer r.Close()

	code := []uint32{
		// fn:
		0xf9400000, // ldr x0, [x0]
		0x91000400, // add x0, x0, #1
		0xd65f03c0, // ret
		// handler(signo, info, ucontext): x0 = si_addr + si_code, then skip the instruction
		0xf9400823, // ldr x3, [x1, #16]
		0xb9400824, // ldr w4, [x1, #8]
		0x8b040063, // add x3, x3, x4
		0xf9005c43, // str x3, [x2, #184]
		0xf940dc43, // ldr x3, [x2, #440]
		0x91001063, // add x3, x3, #4
		0xf900dc43, // str x3, [x2, #440]
		0xd65f03c0, // ret
		// broken handler:
		0xf940001f, // ldr xzr, [x0]
		0xd65f03c0, // ret
	}
	const base = mem.LargeBase + 1<<24
	raw := make([]byte, 4096)
	for i, w := range code {
		binary.LittleEndian.PutUint32(raw[4*i:], w)
	}
	r.Mem.Map(base, raw, "test")

	call := func() (uint64, error) { return r.CPU.Call(base, 0x1230) }
	var fault *arm64cpp.Fault
	if _, err := call(); !errors.As(err, &fault) || fault.Addr != 0x1230 {
		t.Errorf("without a handler: %v", err)
	}
	r.sigActions[sigSEGV] = sigActionEntry{Flags: saSiginfo, Handler: base + 12}
	if got, err := call(); err != nil || got != 0x1230+1+1 {
		t.Errorf("with a handler: %#x, %v", got, err)
	}
	r.sigActions[sigSEGV] = sigActionEntry{Flags: saSiginfo, Handler: base + 44}
	if _, err := call(); !errors.As(err, &fault) {
		t.Errorf("with a handler that faults: %v", err)
	}
}
