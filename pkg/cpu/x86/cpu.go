package x86

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/bits"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

// Register indices matching Intel/AMD encoding
const (
	RAX = 0
	RCX = 1
	RDX = 2
	RBX = 3
	RSP = 4
	RBP = 5
	RSI = 6
	RDI = 7
	R8  = 8
	R9  = 9
	R10 = 10
	R11 = 11
	R12 = 12
	R13 = 13
	R14 = 14
	R15 = 15
)

// RFLAGS bit masks
const (
	FlagCF uint64 = 1 << 0
	FlagPF uint64 = 1 << 2
	FlagAF uint64 = 1 << 4
	FlagZF uint64 = 1 << 6
	FlagSF uint64 = 1 << 7
	FlagTF uint64 = 1 << 8
	FlagIF uint64 = 1 << 9
	FlagDF uint64 = 1 << 10
	FlagOF uint64 = 1 << 11
	FlagID uint64 = 1 << 21
)

type SyscallKind uint8

const (
	SyscallAMD64    SyscallKind = 1 // 0F 05 (syscall)
	SyscallInt80    SyscallKind = 2 // CD 80 (int 0x80)
	SyscallSysenter SyscallKind = 3 // 0F 34 (sysenter / __kernel_vsyscall)
	SyscallWinInt2E SyscallKind = 4 // CD 2E
)

var ErrProcessExited = errors.New("x86 guest exited")

// CPU implements a clean-room IA-32 (32-bit) and AMD64 (64-bit) processor with
// SSE/SSE2/SSE3/SSSE3/SSE4/AVX and x87 FPU support.
type CPU struct {
	Mem      *mem.Memory
	Mode64   bool
	Reg      [16]uint64
	RIP      uint64
	RFLAGS   uint64
	FSBase   uint64
	GSBase   uint64
	XMM      [16][32]byte // 128-bit XMM (low 16B) / 256-bit YMM
	MXCSR    uint32
	FPU      [8]float64
	FPUTop   int
	FPUSW    uint16
	FPUCW    uint16

	Steps         uint64
	MaxSteps      uint64
	YieldInterval uint64
	OnYield       func()

	Halted   bool
	Exited   bool
	ExitCode int

	SentinelRet    uint64
	TrampolineBase uint64
	TrampolineEnd  uint64
	OnTrampoline   func(cpu *CPU, addr uint64) error
	OnSyscall      func(cpu *CPU, kind SyscallKind) error
}

func New(m *mem.Memory, mode64 bool) *CPU {
	sentinel := mem.SentinelRet
	trampBase := mem.ImportBase
	if !mode64 {
		sentinel = mem.SentinelRet32
		trampBase = mem.ImportBase32
	}
	c := &CPU{
		Mem:            m,
		Mode64:         mode64,
		RFLAGS:         0x202, // IF | reserved bit 1
		MXCSR:          0x1F80,
		FPUCW:          0x037F,
		MaxSteps:       120_000_000,
		YieldInterval:  65536,
		SentinelRet:    sentinel,
		TrampolineBase: trampBase,
		TrampolineEnd:  trampBase + 0x1000000,
	}
	c.Reg[RSP] = m.StackTop()
	return c
}

// GetReg reads an 8, 16, 32, or 64-bit GPR respecting x86_64 high-byte (AH/CH/DH/BH) rules.
func (c *CPU) GetReg(idx int, bitsSize int, hasREX bool) uint64 {
	if !c.Mode64 {
		idx &= 7
	} else {
		idx &= 15
	}
	switch bitsSize {
	case 8:
		if !hasREX && idx >= 4 && idx <= 7 {
			return (c.Reg[idx-4] >> 8) & 0xff
		}
		return c.Reg[idx] & 0xff
	case 16:
		return c.Reg[idx] & 0xffff
	case 32:
		return c.Reg[idx] & 0xffffffff
	default:
		return c.Reg[idx]
	}
}

// SetReg writes an 8, 16, 32, or 64-bit GPR (32-bit writes zero-extend to 64 bits).
func (c *CPU) SetReg(idx int, bitsSize int, hasREX bool, val uint64) {
	if !c.Mode64 {
		idx &= 7
	} else {
		idx &= 15
	}
	switch bitsSize {
	case 8:
		if !hasREX && idx >= 4 && idx <= 7 {
			r := idx - 4
			c.Reg[r] = (c.Reg[r] &^ 0xff00) | ((val & 0xff) << 8)
			return
		}
		c.Reg[idx] = (c.Reg[idx] &^ 0xff) | (val & 0xff)
	case 16:
		c.Reg[idx] = (c.Reg[idx] &^ 0xffff) | (val & 0xffff)
	case 32:
		c.Reg[idx] = val & 0xffffffff
	default:
		c.Reg[idx] = val
	}
}

func (c *CPU) ReadMem(addr uint64, bitsSize int) uint64 {
	if !c.Mode64 {
		addr &= 0xffffffff
	}
	switch bitsSize {
	case 8:
		return uint64(c.Mem.Read8(addr))
	case 16:
		return uint64(c.Mem.Read16(addr))
	case 32:
		return uint64(c.Mem.Read32(addr))
	default:
		return c.Mem.Read64(addr)
	}
}

func (c *CPU) WriteMem(addr uint64, bitsSize int, val uint64) {
	if !c.Mode64 {
		addr &= 0xffffffff
	}
	switch bitsSize {
	case 8:
		c.Mem.Write8(addr, uint8(val))
	case 16:
		c.Mem.Write16(addr, uint16(val))
	case 32:
		c.Mem.Write32(addr, uint32(val))
	default:
		c.Mem.Write64(addr, val)
	}
}

func (c *CPU) Push(val uint64, bitsSize int) {
	if !c.Mode64 {
		sp := uint32(c.Reg[RSP])
		if bitsSize == 16 {
			sp -= 2
			c.Mem.Write16(uint64(sp), uint16(val))
		} else {
			sp -= 4
			c.Mem.Write32(uint64(sp), uint32(val))
		}
		c.Reg[RSP] = uint64(sp)
		return
	}
	if bitsSize == 16 {
		c.Reg[RSP] -= 2
		c.Mem.Write16(c.Reg[RSP], uint16(val))
	} else {
		c.Reg[RSP] -= 8
		c.Mem.Write64(c.Reg[RSP], val)
	}
}

func (c *CPU) Pop(bitsSize int) uint64 {
	if !c.Mode64 {
		sp := uint32(c.Reg[RSP])
		if bitsSize == 16 {
			v := uint64(c.Mem.Read16(uint64(sp)))
			c.Reg[RSP] = uint64(sp + 2)
			return v
		}
		v := uint64(c.Mem.Read32(uint64(sp)))
		c.Reg[RSP] = uint64(sp + 4)
		return v
	}
	if bitsSize == 16 {
		v := uint64(c.Mem.Read16(c.Reg[RSP]))
		c.Reg[RSP] += 2
		return v
	}
	v := c.Mem.Read64(c.Reg[RSP])
	c.Reg[RSP] += 8
	return v
}

func (c *CPU) XMMGetU64(reg int, lane int) uint64 {
	off := lane * 8
	return binary.LittleEndian.Uint64(c.XMM[reg&15][off : off+8])
}

func (c *CPU) XMMSetU64(reg int, lane int, v uint64) {
	off := lane * 8
	binary.LittleEndian.PutUint64(c.XMM[reg&15][off:off+8], v)
}

func (c *CPU) XMMGetU32(reg int, lane int) uint32 {
	off := lane * 4
	return binary.LittleEndian.Uint32(c.XMM[reg&15][off : off+4])
}

func (c *CPU) XMMSetU32(reg int, lane int, v uint32) {
	off := lane * 4
	binary.LittleEndian.PutUint32(c.XMM[reg&15][off:off+4], v)
}

func (c *CPU) XMMGetF32(reg int, lane int) float32 {
	return math.Float32frombits(c.XMMGetU32(reg, lane))
}

func (c *CPU) XMMSetF32(reg int, lane int, f float32) {
	c.XMMSetU32(reg, lane, math.Float32bits(f))
}

func (c *CPU) XMMGetF64(reg int, lane int) float64 {
	return math.Float64frombits(c.XMMGetU64(reg, lane))
}

func (c *CPU) XMMSetF64(reg int, lane int, f float64) {
	c.XMMSetU64(reg, lane, math.Float64bits(f))
}

func (c *CPU) ClearUpperYMM(reg int) {
	clear(c.XMM[reg&15][16:32])
}

func parity8(v uint8) bool {
	return bits.OnesCount8(v)%2 == 0
}

func maskForBits(bitsSize int) uint64 {
	switch bitsSize {
	case 8:
		return 0xff
	case 16:
		return 0xffff
	case 32:
		return 0xffffffff
	default:
		return ^uint64(0)
	}
}

func signBitForBits(bitsSize int) uint64 {
	switch bitsSize {
	case 8:
		return 0x80
	case 16:
		return 0x8000
	case 32:
		return 0x80000000
	default:
		return 0x8000000000000000
	}
}

func signExtend(val uint64, fromBits int) int64 {
	switch fromBits {
	case 8:
		return int64(int8(val))
	case 16:
		return int64(int16(val))
	case 32:
		return int64(int32(val))
	default:
		return int64(val)
	}
}

const arithFlagsMask = FlagCF | FlagPF | FlagAF | FlagZF | FlagSF | FlagOF

func (c *CPU) setSZP(res uint64, bitsSize int) {
	mask := maskForBits(bitsSize)
	sign := signBitForBits(bitsSize)
	r := res & mask
	var f uint64
	if r == 0 {
		f |= FlagZF
	}
	if (r & sign) != 0 {
		f |= FlagSF
	}
	if parity8(uint8(r)) {
		f |= FlagPF
	}
	c.RFLAGS = (c.RFLAGS &^ (FlagZF | FlagSF | FlagPF)) | f
}

func (c *CPU) updateFlagsAdd(a, b uint64, carry uint64, bitsSize int) uint64 {
	mask := maskForBits(bitsSize)
	sign := signBitForBits(bitsSize)
	a &= mask
	b &= mask
	var res uint64
	var cf bool
	if bitsSize == 64 {
		sum1, c1 := bits.Add64(a, b, 0)
		sum2, c2 := bits.Add64(sum1, carry, 0)
		res = sum2
		cf = (c1 + c2) != 0
	} else {
		full := a + b + carry
		res = full & mask
		cf = full > mask
	}
	of := ((^(a ^ b)) & (a ^ res) & sign) != 0
	af := ((a ^ b ^ res) & 0x10) != 0
	var f uint64
	if cf {
		f |= FlagCF
	}
	if of {
		f |= FlagOF
	}
	if af {
		f |= FlagAF
	}
	if res == 0 {
		f |= FlagZF
	}
	if (res & sign) != 0 {
		f |= FlagSF
	}
	if parity8(uint8(res)) {
		f |= FlagPF
	}
	c.RFLAGS = (c.RFLAGS &^ arithFlagsMask) | f
	return res
}

func (c *CPU) updateFlagsSub(a, b uint64, borrow uint64, bitsSize int) uint64 {
	mask := maskForBits(bitsSize)
	sign := signBitForBits(bitsSize)
	a &= mask
	b &= mask
	var res uint64
	var cf bool
	if bitsSize == 64 {
		d1, b1 := bits.Sub64(a, b, 0)
		d2, b2 := bits.Sub64(d1, borrow, 0)
		res = d2
		cf = (b1 + b2) != 0
	} else {
		res = (a - b - borrow) & mask
		cf = a < (b + borrow)
	}
	of := (((a ^ b) & (a ^ res)) & sign) != 0
	af := ((a ^ b ^ res) & 0x10) != 0
	var f uint64
	if cf {
		f |= FlagCF
	}
	if of {
		f |= FlagOF
	}
	if af {
		f |= FlagAF
	}
	if res == 0 {
		f |= FlagZF
	}
	if (res & sign) != 0 {
		f |= FlagSF
	}
	if parity8(uint8(res)) {
		f |= FlagPF
	}
	c.RFLAGS = (c.RFLAGS &^ arithFlagsMask) | f
	return res
}

func (c *CPU) updateFlagsLogic(res uint64, bitsSize int) uint64 {
	mask := maskForBits(bitsSize)
	r := res & mask
	c.RFLAGS &^= FlagCF | FlagOF | FlagAF
	c.setSZP(r, bitsSize)
	return r
}

func (c *CPU) evalCC(cc uint8) bool {
	f := c.RFLAGS
	cf := (f & FlagCF) != 0
	zf := (f & FlagZF) != 0
	sf := (f & FlagSF) != 0
	of := (f & FlagOF) != 0
	pf := (f & FlagPF) != 0
	switch cc & 0x0f {
	case 0x0: // O
		return of
	case 0x1: // NO
		return !of
	case 0x2: // B / C / NAE
		return cf
	case 0x3: // NB / NC / AE
		return !cf
	case 0x4: // E / Z
		return zf
	case 0x5: // NE / NZ
		return !zf
	case 0x6: // BE / NA
		return cf || zf
	case 0x7: // A / NBE
		return !cf && !zf
	case 0x8: // S
		return sf
	case 0x9: // NS
		return !sf
	case 0xA: // P / PE
		return pf
	case 0xB: // NP / PO
		return !pf
	case 0xC: // L / NGE
		return sf != of
	case 0xD: // GE / NL
		return sf == of
	case 0xE: // LE / NG
		return zf || (sf != of)
	case 0xF: // G / NLE
		return !zf && (sf == of)
	}
	return false
}

// Run executes instructions starting at c.RIP until Exited, Halted, SentinelRet, or error.
func (c *CPU) Run() error {
	c.Halted = false
	for !c.Halted && !c.Exited {
		if c.RIP < 0x1000 { return fmt.Errorf("x86 null instruction pointer jump (RIP=0x%x after %d steps, RSP=0x%x)", c.RIP, c.Steps, c.Reg[RSP]) }
		if c.RIP == c.SentinelRet || (!c.Mode64 && (c.RIP&0xffffffff) == (c.SentinelRet&0xffffffff)) {
			return nil
		}
		if c.RIP >= c.TrampolineBase && c.RIP < c.TrampolineEnd {
			if c.OnTrampoline == nil {
				return fmt.Errorf("x86 unmapped trampoline call at 0x%x", c.RIP)
			}
			if err := c.OnTrampoline(c, c.RIP); err != nil {
				if errors.Is(err, ErrProcessExited) {
					c.Exited = true
					return nil
				}
				return err
			}
			continue
		}
		if c.MaxSteps > 0 && c.Steps >= c.MaxSteps {
			return fmt.Errorf("x86 step limit exceeded (%d steps at RIP=0x%x)", c.Steps, c.RIP)
		}
		c.Steps++
		if c.YieldInterval > 0 && c.OnYield != nil && (c.Steps&(c.YieldInterval-1)) == 0 {
			c.OnYield()
		}
		if err := c.Step(); err != nil {
			if errors.Is(err, ErrProcessExited) {
				c.Exited = true
				return nil
			}
			return err
		}
	}
	return nil
}

// CallGuest64 invokes a guest x86_64 function using System V AMD64 ABI (RDI, RSI, RDX, RCX, R8, R9).
func (c *CPU) CallGuest64(fnAddr uint64, args ...uint64) (uint64, error) {
	savedRIP := c.RIP
	savedRSP := c.Reg[RSP]
	regOrder := [6]int{RDI, RSI, RDX, RCX, R8, R9}
	for i := 0; i < len(args) && i < 6; i++ {
		c.Reg[regOrder[i]] = args[i]
	}
	// Align RSP to 16 bytes before pushing return address
	c.Reg[RSP] &= ^uint64(0xf)
	if len(args) > 6 {
		extra := args[6:]
		if len(extra)%2 == 1 {
			c.Push(0, 64)
		}
		for i := len(extra) - 1; i >= 0; i-- {
			c.Push(extra[i], 64)
		}
	}
	c.Push(c.SentinelRet, 64)
	c.RIP = fnAddr
	err := c.Run()
	ret := c.Reg[RAX]
	c.RIP = savedRIP
	c.Reg[RSP] = savedRSP
	return ret, err
}

// CallWin64 invokes a guest Win64 function using Microsoft x64 ABI (RCX, RDX, R8, R9 + 32B shadow space).
func (c *CPU) CallWin64(fnAddr uint64, args ...uint64) (uint64, error) {
	savedRIP := c.RIP
	savedRSP := c.Reg[RSP]
	regOrder := [4]int{RCX, RDX, R8, R9}
	for i := 0; i < len(args) && i < 4; i++ {
		c.Reg[regOrder[i]] = args[i]
	}
	c.Reg[RSP] &= ^uint64(0xf)
	if len(args) > 4 {
		extra := args[4:]
		if len(extra)%2 == 1 {
			c.Push(0, 64)
		}
		for i := len(extra) - 1; i >= 0; i-- {
			c.Push(extra[i], 64)
		}
	}
	// 32-byte home / shadow space
	c.Reg[RSP] -= 32
	c.Push(c.SentinelRet, 64)
	c.RIP = fnAddr
	err := c.Run()
	ret := c.Reg[RAX]
	c.RIP = savedRIP
	c.Reg[RSP] = savedRSP
	return ret, err
}

// CallStdcall32 invokes a guest 32-bit Win32 stdcall/cdecl function ( such as WndProc ).
func (c *CPU) CallStdcall32(fnAddr uint64, args ...uint32) (uint32, error) {
	savedRIP := c.RIP
	savedRSP := c.Reg[RSP]
	for i := len(args) - 1; i >= 0; i-- {
		c.Push(uint64(args[i]), 32)
	}
	c.Push(c.SentinelRet, 32)
	c.RIP = fnAddr & 0xffffffff
	err := c.Run()
	ret := uint32(c.Reg[RAX])
	c.RIP = savedRIP
	c.Reg[RSP] = savedRSP
	return ret, err
}
