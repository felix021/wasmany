package harmony

import (
	"fmt"
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type nativeNapiState struct {
	scopes     []napiScope
	nextScope  uint64
	scopeFloor int
	lastStatus uint64
	pending    *pandaVal
}

type napiScope struct {
	id                 uint64
	mark               int
	escapable, escaped bool
}

// Each entry from the host owns its scopes. Reentrant callbacks may use
// parent values but cannot close the caller's scopes or consume its exception.
func (m *nativeModule) callGuest(pc uint64, args ...uint64) (uint64, error) {
	previous, pending := m.scopeFloor, m.pending
	m.scopeFloor, m.pending = len(m.scopes), nil
	ret, err := m.cpu.Call(pc, args...)
	if err == nil && m.pending != nil {
		msg := m.pending.props["message"].s
		if msg == "" {
			msg = m.pending.s
		}
		err = fmt.Errorf("guest exception: %.256s", msg)
	}
	if len(m.scopes) > m.scopeFloor {
		m.dropHandles(m.scopes[m.scopeFloor].mark)
		m.scopes = m.scopes[:m.scopeFloor]
		if err == nil {
			err = fmt.Errorf("unclosed N-API handle scope")
		}
	}
	m.scopeFloor, m.pending = previous, pending
	return ret, err
}

func (m *nativeModule) dropHandles(mark int) {
	clear(m.handles[mark:])
	m.handles = m.handles[:mark]
}

func (m *nativeModule) napiScopeCall(name string, c *arm64.CPU) uint64 {
	x, memory := &c.X, c.Mem
	switch name {
	case "napi_open_handle_scope", "napi_open_escapable_handle_scope":
		if !napiWritable(memory, x[1], 8) {
			return 1
		}
		if len(m.scopes) >= 1024 {
			return 9
		}
		m.nextScope++
		s := napiScope{id: m.nextScope, mark: len(m.handles), escapable: name == "napi_open_escapable_handle_scope"}
		// Reserve one slot in the parent so the escaped handle keeps its
		// numeric identity after the other local handles have been dropped.
		if s.escapable {
			m.handle(pandaVal{})
		}
		m.scopes = append(m.scopes, s)
		memory.Write64(x[1], s.id)
		return 0
	case "napi_get_last_error_info":
		if !napiWritable(memory, x[1], 8) {
			return 1
		}
		// ARM64 napi_extended_error_info, followed by its NUL-terminated
		// message. This slot shares the guest TLS page with errno.
		const info = mem.TLSBase + 0x120
		memory.Write64(info, 0)
		memory.Write64(info+8, 0)
		memory.Write32(info+16, 0)
		memory.Write32(info+20, uint32(m.lastStatus))
		if m.lastStatus != 0 {
			message := "N-API call failed"
			if m.lastStatus < uint64(len(napiMessages)) && napiMessages[m.lastStatus] != "" {
				message = napiMessages[m.lastStatus]
			}
			memory.WriteBytes(info+24, []byte(message+"\x00"))
			memory.Write64(info, info+24)
		}
		memory.Write64(x[1], info)
		return 0
	case "napi_is_exception_pending":
		if !napiWritable(memory, x[1], 1) {
			return 1
		}
		var b byte
		if m.pending != nil {
			b = 1
		}
		memory.Write8(x[1], b)
		return 0
	case "napi_get_and_clear_last_exception":
		if !napiWritable(memory, x[1], 8) {
			return 1
		}
		var v pandaVal
		if m.pending != nil {
			v = *m.pending
			m.pending = nil
		}
		memory.Write64(x[1], m.handle(v))
		return 0
	case "napi_throw", "napi_throw_type_error", "napi_throw_error", "napi_throw_range_error":
		if m.pending != nil {
			return 10
		}
		if name == "napi_throw" {
			v, ok := m.value(x[1])
			if !ok {
				return 1
			}
			m.pending = &v
			return 0
		}
		msg, ok := m.text(x[2], math.MaxUint64)
		if !ok {
			return 1
		}
		kind := "Error"
		if name == "napi_throw_type_error" {
			kind = "TypeError"
		}
		if name == "napi_throw_range_error" {
			kind = "RangeError"
		}
		props := map[string]pandaVal{"message": {kind: pvStr, s: msg}, "name": {kind: pvStr, s: kind}}
		if x[1] != 0 {
			code, ok := m.text(x[1], math.MaxUint64)
			if !ok {
				return 1
			}
			props["code"] = pandaVal{kind: pvStr, s: code}
		}
		m.pending = &pandaVal{kind: pvObj, props: props}
		return 0
	}
	n := len(m.scopes)
	if n <= m.scopeFloor {
		return 13
	}
	s := &m.scopes[n-1]
	if s.id != x[1] || s.escapable != (name != "napi_close_handle_scope") {
		return 13
	}
	if name == "napi_escape_handle" {
		if s.escaped {
			return 12
		}
		v, ok := m.value(x[2])
		if !ok || !napiWritable(memory, x[3], 8) {
			return 1
		}
		s.escaped = true
		m.handles[s.mark] = v
		memory.Write64(x[3], uint64(s.mark)+3)
		return 0
	}
	mark := s.mark
	if s.escaped {
		mark++
	}
	m.dropHandles(mark)
	m.scopes = m.scopes[:n-1]
	return 0
}

var napiMessages = [...]string{
	1: "Invalid argument", 2: "An object was expected", 3: "A string was expected",
	5: "A function was expected", 6: "A number was expected", 7: "A boolean was expected",
	8: "An array was expected", 9: "Generic failure", 10: "An exception is pending",
	12: "Escape called twice", 13: "Handle scope mismatch",
}
