package arm64cpp

import (
	"cmp"
	"fmt"
	"log"
	"os"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

// FaultMode says what the C++ tiers do about guest accesses to memory that is not
// mapped or not writable. It covers guest instructions only: Go implementations of
// library functions and the Go interpreter behave as with FaultOff.
type FaultMode uint32

const (
	FaultOff    FaultMode = iota // reads give 0, writes are dropped
	FaultAudit                   // the same, and each site is logged once and counted
	FaultStrict                  // the instruction does not execute; see Fault
)

func (m FaultMode) String() string {
	switch m {
	case FaultAudit:
		return "audit"
	case FaultStrict:
		return "strict"
	}
	return "off"
}

func ParseFaultMode(s string) (FaultMode, error) {
	switch s {
	case "", "off":
		return FaultOff, nil
	case "audit":
		return FaultAudit, nil
	case "strict":
		return FaultStrict, nil
	}
	return FaultOff, fmt.Errorf("arm64: unknown fault mode %q (want off, audit or strict)", s)
}

const (
	maxFaultSites  = 32 // WASMANY_FAULT_SITES
	maxLoggedSites = 64
)

type faultSite struct {
	pc, addr    uint64
	info, count uint32
}

var currentFaultMode atomic.Uint32

func init() {
	mode, err := ParseFaultMode(os.Getenv("WASMANY_FAULT_MODE"))
	if err != nil {
		log.Print(err)
	}
	SetFaultMode(mode)
}

// SetFaultMode applies to every guest from its next quantum on. The initial mode comes
// from the environment variable WASMANY_FAULT_MODE, on js/wasm from
// globalThis.__wasmanyFaultMode.
func SetFaultMode(mode FaultMode) {
	if mode > FaultStrict {
		mode = FaultOff
	}
	currentFaultMode.Store(uint32(mode))
}

func CurrentFaultMode() FaultMode { return FaultMode(currentFaultMode.Load()) }

type FaultKind uint32

const (
	FaultUnmapped  FaultKind = 1
	FaultReadOnly  FaultKind = 2
	FaultAlignment FaultKind = 3 // exclusive or atomic access across a 16-byte boundary
)

// Fault is a guest access that a real device would answer with SIGSEGV, or SIGBUS for
// FaultAlignment. The guest's registers are those before the instruction at PC.
type Fault struct {
	PC, Addr uint64 // Addr is the first byte that could not be accessed
	Size     uint32
	Write    bool
	Kind     FaultKind
	Where    string // PC as region+offset
}

func newFault(m *mem.Memory, pc, addr uint64, info uint32) Fault {
	f := Fault{PC: pc, Addr: addr, Size: info & 0xff, Write: info&(1<<8) != 0, Kind: FaultKind(info >> 16)}
	if start, _, name, ok := m.ContainInfo(pc); ok {
		f.Where = fmt.Sprintf("%s+%#x", name, pc-start)
	}
	return f
}

func (f *Fault) Error() string {
	signal, access, why := "SIGSEGV", "read of", "unmapped"
	if f.Write {
		access = "write to"
	}
	switch f.Kind {
	case FaultReadOnly:
		why = "read-only"
	case FaultAlignment:
		signal, access, why = "SIGBUS", "atomic access to", "misaligned"
	}
	return fmt.Sprintf("%s: %d-byte %s %s address %#x at PC=%#x (%s)", signal, f.Size, access, why, f.Addr, f.PC, f.Where)
}

// Fault describes why Run returned ExitMemMiss.
func (ctx *ExecContext) Fault(m *mem.Memory) *Fault {
	f := newFault(m, ctx.State.PC, ctx.Mem.FaultAddr, ctx.Mem.FaultInfo)
	return &f
}

// FaultSite is an instruction that faulted Count times under FaultAudit. Addr is that
// of the first time.
type FaultSite struct {
	Fault
	Count uint64
}

type siteKey struct {
	space uint32
	pc    uint64
}

var faults struct {
	sync.Mutex
	total uint64
	sites map[siteKey]*FaultSite
}

// FaultReport returns what FaultAudit has seen since the last ResetFaultReport, the most
// frequent site first. total also counts sites dropped because a quantum had too many.
func FaultReport() (sites []FaultSite, total uint64) {
	faults.Lock()
	defer faults.Unlock()
	for _, s := range faults.sites {
		sites = append(sites, *s)
	}
	slices.SortFunc(sites, func(a, b FaultSite) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.PC, b.PC))
	})
	return sites, faults.total
}

func ResetFaultReport() {
	faults.Lock()
	defer faults.Unlock()
	faults.sites, faults.total = nil, 0
}

func (ctx *ExecContext) collectFaults(m *mem.Memory) {
	mm := &ctx.Mem
	if mm.FaultTotal == 0 {
		return
	}
	faults.Lock()
	defer faults.Unlock()
	if faults.sites == nil {
		faults.sites = map[siteKey]*FaultSite{}
	}
	faults.total += uint64(mm.FaultTotal)
	for _, s := range mm.faultSites[:mm.faultSiteLen] {
		key := siteKey{m.ID(), s.pc}
		site := faults.sites[key]
		if site == nil {
			if len(faults.sites) >= 1024 {
				continue
			}
			site = &FaultSite{Fault: newFault(m, s.pc, s.addr, s.info)}
			faults.sites[key] = site
			if n := len(faults.sites); n <= maxLoggedSites {
				log.Printf("[fault-audit] %v", &site.Fault)
			} else if n == maxLoggedSites+1 {
				log.Print("[fault-audit] more sites, not logged")
			}
		}
		site.Count += uint64(s.count)
	}
	mm.FaultTotal, mm.faultSiteLen = 0, 0
}
