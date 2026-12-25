package mem

// HostLeaf names a host function that needs only registers and guest memory. The C++
// core runs a trampoline marked with one itself, unless an operand is unmapped, read
// only, split over regions or over 1 MiB long; then the host handler is called as usual.
type HostLeaf byte

// Mirrors WasmAnyHostLeaf in pkg/cpu/arm64cpp/arm64_abi.h.
const (
	LeafNone    HostLeaf = iota
	LeafReturn           // returns its first argument
	LeafMemmove          // also memcpy
	LeafMemset
	LeafBzero
	LeafMemcmp // like the string functions, returns -1, 0 or 1
	LeafMemchr
	LeafStrlen
	LeafStrcmp
	LeafStrncmp
)

const maxHostLeaves = 16384

// SetHostLeaf marks the trampoline at addr. The runtimes do this when their handler
// runs for the first time, so what was never called, or is being traced, stays in Go.
func (m *Memory) SetHostLeaf(addr uint64, kind HostLeaf) {
	i := (addr - ImportBase) / 4
	if i >= maxHostLeaves || addr%4 != 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hostLeaves == nil {
		m.hostLeaves = make([]byte, maxHostLeaves)
		m.regionGen.Add(1) // the engine reads the table's address with the memory map
	}
	if m.hostLeaves[i] != byte(kind) {
		m.hostLeaves[i] = byte(kind)
	}
}

// ClearHostLeaves sends every trampoline to its Go handler again.
func (m *Memory) ClearHostLeaves() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.hostLeaves)
}

// HostLeaves returns the table indexed by (address - ImportBase) / 4, or nil.
func (m *Memory) HostLeaves() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hostLeaves
}
