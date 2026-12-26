package elfjni

import (
	"encoding/binary"
	"fmt"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// Linux AArch64 seccomp-BPF & signal ABI constants.
const (
	prSetSeccomp    = 22
	prSetNoNewPrivs = 38

	seccompModeFilter     = 2
	seccompSetModeFilter  = 1
	auditArchAArch64      = 0xc00000b7
	sigBUS                = 7
	sigSEGV               = 11
	sigSYS                = 31
	sysSeccomp            = 1
	saSiginfo             = 0x4
	seccompRetActionFull  = 0xffff0000
	seccompRetDataMask    = 0x0000ffff
	seccompRetKillProcess = 0x80000000
	seccompRetKillThread  = 0x00000000
	seccompRetTrap        = 0x00030000
	seccompRetErrno       = 0x00050000
	seccompRetLog         = 0x7ffc0000
	seccompRetAllow       = 0x7fff0000
)

type sigActionEntry struct {
	Flags    uint32
	Handler  uint64
	Mask     uint64
	Restorer uint64
}

type bpfInsn struct {
	Code uint16
	JT   uint8
	JF   uint8
	K    uint32
}

// installSeccompFilter reads a Linux struct sock_fprog at fprogAddr and appends
// the BPF program to the runtime's seccomp filter chain.
func (r *Runtime) installSeccompFilter(fprogAddr uint64) error {
	if fprogAddr == 0 {
		return fmt.Errorf("null sock_fprog")
	}
	n := int(r.Mem.Read16(fprogAddr))
	filterPtr := r.Mem.Read64(fprogAddr + 8)
	if n <= 0 || n > 4096 || filterPtr == 0 {
		return fmt.Errorf("invalid sock_fprog len=%d ptr=0x%x", n, filterPtr)
	}
	prog := make([]bpfInsn, n)
	raw := r.Mem.ReadBytes(filterPtr, uint64(n*8))
	if len(raw) < n*8 {
		return fmt.Errorf("short sock_filter read")
	}
	for i := 0; i < n; i++ {
		off := i * 8
		prog[i] = bpfInsn{
			Code: binary.LittleEndian.Uint16(raw[off : off+2]),
			JT:   raw[off+2],
			JF:   raw[off+3],
			K:    binary.LittleEndian.Uint32(raw[off+4 : off+8]),
		}
	}
	r.sigMu.Lock()
	r.seccompFilters = append(r.seccompFilters, prog)
	r.sigMu.Unlock()
	return nil
}

// evalSeccomp evaluates all installed seccomp-BPF filters against the pending
// AArch64 syscall in cpu and returns the lowest-precedence SECCOMP_RET_* value.
func (r *Runtime) evalSeccomp(cpu *arm64.CPU) uint32 {
	r.sigMu.RLock()
	if len(r.seccompFilters) == 0 {
		r.sigMu.RUnlock()
		return seccompRetAllow
	}
	filters := make([][]bpfInsn, len(r.seccompFilters))
	copy(filters, r.seccompFilters)
	r.sigMu.RUnlock()

	var data [64]byte
	binary.LittleEndian.PutUint32(data[0:4], uint32(cpu.X[8])) // nr
	binary.LittleEndian.PutUint32(data[4:8], auditArchAArch64) // arch
	binary.LittleEndian.PutUint64(data[8:16], cpu.PC)          // instruction_pointer
	for i := 0; i < 6; i++ {
		binary.LittleEndian.PutUint64(data[16+i*8:24+i*8], cpu.X[i])
	}

	best := uint32(seccompRetAllow)
	for _, prog := range filters {
		res := evalClassicBPF(prog, data[:])
		if (res & seccompRetActionFull) < (best & seccompRetActionFull) {
			best = res
		}
	}
	return best
}

// evalClassicBPF executes a classic Linux cBPF program over packet/seccomp_data.
func evalClassicBPF(prog []bpfInsn, data []byte) uint32 {
	var a, x uint32
	var mem [16]uint32
	pc := 0
	for steps := 0; pc >= 0 && pc < len(prog) && steps < 65536; steps++ {
		ins := prog[pc]
		pc++
		cls := ins.Code & 0x07
		switch cls {
		case 0x00: // BPF_LD
			mode := ins.Code & 0xe0
			sz := ins.Code & 0x18
			switch mode {
			case 0x00: // BPF_IMM
				a = ins.K
			case 0x20: // BPF_ABS
				off := int(ins.K)
				switch sz {
				case 0x00: // BPF_W
					if off >= 0 && off+4 <= len(data) {
						a = binary.LittleEndian.Uint32(data[off : off+4])
					} else {
						return seccompRetKillThread
					}
				case 0x08: // BPF_H
					if off >= 0 && off+2 <= len(data) {
						a = uint32(binary.LittleEndian.Uint16(data[off : off+2]))
					} else {
						return seccompRetKillThread
					}
				case 0x10: // BPF_B
					if off >= 0 && off < len(data) {
						a = uint32(data[off])
					} else {
						return seccompRetKillThread
					}
				}
			case 0x40: // BPF_IND
				off := int(x) + int(ins.K)
				switch sz {
				case 0x00:
					if off >= 0 && off+4 <= len(data) {
						a = binary.LittleEndian.Uint32(data[off : off+4])
					} else {
						return seccompRetKillThread
					}
				case 0x08:
					if off >= 0 && off+2 <= len(data) {
						a = uint32(binary.LittleEndian.Uint16(data[off : off+2]))
					} else {
						return seccompRetKillThread
					}
				case 0x10:
					if off >= 0 && off < len(data) {
						a = uint32(data[off])
					} else {
						return seccompRetKillThread
					}
				}
			case 0x60: // BPF_MEM
				if ins.K < 16 {
					a = mem[ins.K]
				}
			case 0x80: // BPF_LEN
				a = uint32(len(data))
			}
		case 0x01: // BPF_LDX
			mode := ins.Code & 0xe0
			switch mode {
			case 0x00: // BPF_IMM
				x = ins.K
			case 0x60: // BPF_MEM
				if ins.K < 16 {
					x = mem[ins.K]
				}
			case 0x80: // BPF_LEN
				x = uint32(len(data))
			}
		case 0x02: // BPF_ST
			if ins.K < 16 {
				mem[ins.K] = a
			}
		case 0x03: // BPF_STX
			if ins.K < 16 {
				mem[ins.K] = x
			}
		case 0x04: // BPF_ALU
			var src uint32
			if (ins.Code & 0x08) != 0 {
				src = x
			} else {
				src = ins.K
			}
			switch ins.Code & 0xf0 {
			case 0x00: // ADD
				a += src
			case 0x10: // SUB
				a -= src
			case 0x20: // MUL
				a *= src
			case 0x30: // DIV
				if src == 0 {
					return seccompRetKillThread
				}
				a /= src
			case 0x40: // OR
				a |= src
			case 0x50: // AND
				a &= src
			case 0x60: // LSH
				a <<= src
			case 0x70: // RSH
				a >>= src
			case 0x80: // NEG
				a = uint32(-int32(a))
			case 0x90: // MOD
				if src == 0 {
					return seccompRetKillThread
				}
				a %= src
			case 0xa0: // XOR
				a ^= src
			}
		case 0x05: // BPF_JMP
			op := ins.Code & 0xf0
			if op == 0x00 { // BPF_JA
				pc += int(ins.K)
				continue
			}
			var rhs uint32
			if (ins.Code & 0x08) != 0 {
				rhs = x
			} else {
				rhs = ins.K
			}
			var cond bool
			switch op {
			case 0x10: // JEQ
				cond = a == rhs
			case 0x20: // JGT
				cond = a > rhs
			case 0x30: // JGE
				cond = a >= rhs
			case 0x40: // JSET
				cond = (a & rhs) != 0
			}
			if cond {
				pc += int(ins.JT)
			} else {
				pc += int(ins.JF)
			}
		case 0x06: // BPF_RET
			if (ins.Code & 0x18) == 0x10 { // BPF_A
				return a
			}
			return ins.K
		case 0x07: // BPF_MISC
			if (ins.Code & 0xf8) == 0x80 { // BPF_TXA
				a = x
			} else { // BPF_TAX
				x = a
			}
		}
	}
	return seccompRetAllow
}

// deliverSeccompSIGSYS invokes the registered SIGSYS handler with standard Linux
// AArch64 siginfo_t and ucontext_t frames and writes back any modified mcontext
// registers into cpu before resuming after the trapped SVC instruction.
func (r *Runtime) deliverSeccompSIGSYS(cpu *arm64.CPU, retData uint16) bool {
	r.sigMu.RLock()
	act, ok := r.sigActions[sigSYS]
	r.sigMu.RUnlock()
	if !ok || act.Handler <= 1 {
		return false
	}

	var info [32]byte                                          // siginfo_t for SYS_SECCOMP
	binary.LittleEndian.PutUint32(info[0:], sigSYS)            // si_signo
	binary.LittleEndian.PutUint32(info[4:], uint32(retData))   // si_errno
	binary.LittleEndian.PutUint32(info[8:], sysSeccomp)        // si_code = SYS_SECCOMP (1)
	binary.LittleEndian.PutUint64(info[16:], cpu.PC)           // _sifields._sigsys._call_addr
	binary.LittleEndian.PutUint32(info[24:], uint32(cpu.X[8])) // _sifields._sigsys._syscall
	binary.LittleEndian.PutUint32(info[28:], auditArchAArch64) // _sifields._sigsys._arch
	_, _ = r.runSignalHandler(cpu, act, sigSYS, info[:], 0, cpu.PC+4)
	return true
}

// handleFault gives a memory fault to the guest's SIGSEGV or SIGBUS handler, as the
// kernel would. The handler can repair the mapping or change the interrupted registers
// and PC; a fault nobody handles, or one inside the handler, ends the guest call.
func (r *Runtime) handleFault(cpu *arm64.CPU, fault *arm64cpp.Fault) error {
	signo, code := sigSEGV, 1 // SEGV_MAPERR, BUS_ADRALN
	switch fault.Kind {
	case arm64cpp.FaultReadOnly:
		code = 2 // SEGV_ACCERR
	case arm64cpp.FaultAlignment:
		signo = sigBUS
	}
	r.sigMu.RLock()
	act := r.sigActions[signo]
	r.sigMu.RUnlock()
	if act.Handler <= 1 {
		return fmt.Errorf("%w (LR=%#x)", fault, cpu.X[30])
	}
	var info [32]byte
	binary.LittleEndian.PutUint32(info[0:], uint32(signo))
	binary.LittleEndian.PutUint32(info[8:], uint32(code))
	binary.LittleEndian.PutUint64(info[16:], fault.Addr) // si_addr
	pc, err := r.runSignalHandler(cpu, act, signo, info[:], fault.Addr, fault.PC)
	if err != nil {
		return fmt.Errorf("%w; its handler at %#x failed: %w", fault, act.Handler, err)
	}
	cpu.PC = pc
	return nil
}

// runSignalHandler calls act.Handler on a nested CPU with siginfo_t and ucontext_t, and
// copies the registers of the ucontext_t back into cpu. It returns the PC to resume at.
func (r *Runtime) runSignalHandler(cpu *arm64.CPU, act sigActionEntry, signo int, info []byte, faultAddr, resumePC uint64) (_ uint64, err error) {
	// Allocate siginfo_t (128B) + ucontext_t (0x1200B) on a dedicated heap frame
	// (avoids colliding with the thread's active stack frame).
	const siginfoSize = 128
	const ucontextSize = 0x1200
	frameBase := r.Mem.Calloc(1, siginfoSize+ucontextSize)
	if frameBase == 0 {
		return 0, fmt.Errorf("signal %d: no memory for the frame", signo)
	}
	defer r.Mem.Free(frameBase)
	siginfoPtr := frameBase
	ucontextPtr := frameBase + siginfoSize

	r.Mem.WriteBytes(siginfoPtr, info)

	// Populate Linux AArch64 ucontext_t (uc_mcontext at +0xb0, regs[0..30] at +0xb8).
	const mctxOff = 0xb0
	const regsOff = mctxOff + 8                   // 0xb8 = 184
	r.Mem.Write64(ucontextPtr+mctxOff, faultAddr) // fault_address
	for i := 0; i < 31; i++ {
		r.Mem.Write64(ucontextPtr+regsOff+uint64(i*8), cpu.X[i])
	}
	r.Mem.Write64(ucontextPtr+regsOff+31*8, cpu.SP)   // sp (+0x1b0)
	r.Mem.Write64(ucontextPtr+regsOff+32*8, resumePC) // pc (+0x1b8)
	var pstate uint64
	if cpu.N {
		pstate |= 1 << 31
	}
	if cpu.Z {
		pstate |= 1 << 30
	}
	if cpu.C {
		pstate |= 1 << 29
	}
	if cpu.O {
		pstate |= 1 << 28
	}
	r.Mem.Write64(ucontextPtr+regsOff+33*8, pstate) // pstate (+0x1c0)

	// Run signal handler on a nested CPU sharing memory/TLS/stack space.
	const retSentinel uint64 = 0x7fff0000
	sigCPU := arm64.New(r.Mem, r.onTrap)
	sigCPU.OnSVC = r.handleLinuxSVC
	sigCPU.TLSAddr = cpu.TLSAddr
	sigCPU.ThreadID = cpu.ThreadID
	sigCPU.MaxSteps = 50_000_000
	sigCPU.SP = (cpu.SP - 0x400) &^ 0xf
	sigCPU.PC = act.Handler
	sigCPU.X[0] = uint64(signo)
	sigCPU.X[1] = siginfoPtr
	sigCPU.X[2] = ucontextPtr
	sigCPU.X[30] = retSentinel
	err = sigCPU.RunUntil(retSentinel)
	cpu.Steps += sigCPU.Steps

	// Copy modified mcontext registers back into the trapped thread's CPU state.
	for i := 0; i < 31; i++ {
		cpu.X[i] = r.Mem.Read64(ucontextPtr + regsOff + uint64(i*8))
	}
	cpu.SP = r.Mem.Read64(ucontextPtr + regsOff + 31*8)
	return r.Mem.Read64(ucontextPtr + regsOff + 32*8), err
}
