package arm64

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type TrapHandler func(cpu *CPU, pc uint64) error

type CPU struct {
	// progressSteps MUST remain first for 64-bit atomic alignment on 32-bit GOARCH=wasm;
	// plain uint64 keeps CPU value-copyable for cooperative thread state snapshots.
	progressSteps uint64
	X             [31]uint64 // X0..X30
	SP            uint64
	PC            uint64
	V             [32][2]uint64 // V0..V31 (low 64, high 64)
	N, Z, C, O    bool          // NZCV flags (O = V overflow)
	Mem           *mem.Memory
	TLSAddr       uint64
	ThreadID      uint64
	OnTrap        TrapHandler
	OnSVC         func(cpu *CPU, imm16 uint32) error
	Steps         uint64
	MaxSteps      uint64
	CallDepth     int

	// Per-CPU exclusive monitor for LL/SC (LDXR/STXR)
	exclValid bool
	exclAddr  uint64
	exclVal    uint64
	exclVal2   uint64
	lastCntvct uint64

	// C++ Tier-1 / Tier-2 DBT acceleration state
	DisableCpp bool
	cppCtx     *arm64cpp.ExecContext
}

const MainThreadID = 1000

func New(m *mem.Memory, onTrap TrapHandler) *CPU {
	return &CPU{
		SP:       m.StackTop(),
		Mem:      m,
		TLSAddr:  m.TLSAddr(),
		ThreadID: MainThreadID,
		OnTrap:   onTrap,
		MaxSteps: 50_000_000,
	}
}

func (c *CPU) getX(r uint32) uint64 {
	if r == 31 {
		return 0
	}
	return c.X[r]
}

func (c *CPU) setX(r uint32, v uint64) {
	if r != 31 {
		c.X[r] = v
	}
}

func (c *CPU) getXSP(r uint32) uint64 {
	if r == 31 {
		return c.SP
	}
	return c.X[r]
}

func (c *CPU) setXSP(r uint32, v uint64) {
	if r == 31 {
		c.SP = v
	} else {
		c.X[r] = v
	}
}

func (c *CPU) GetD(r uint32) float64 { return math.Float64frombits(c.V[r][0]) }
func (c *CPU) SetD(r uint32, v float64) {
	c.V[r][0] = math.Float64bits(v)
	c.V[r][1] = 0
}
func (c *CPU) GetS(r uint32) float32 { return math.Float32frombits(uint32(c.V[r][0])) }
func (c *CPU) SetS(r uint32, v float32) {
	c.V[r][0] = uint64(math.Float32bits(v))
	c.V[r][1] = 0
}

// Call invokes a guest ARM64 function at targetPC with up to 8 integer args and returns X0.
// Supports arbitrary nesting (host -> guest -> host -> guest).
func (c *CPU) Call(targetPC uint64, args ...uint64) (uint64, error) {
	return c.CallWithFloatResult(targetPC, nil, args...)
}

// CallWithD0 optionally captures D0 before restoring the caller.
func (c *CPU) CallWithD0(targetPC uint64, d0 *float64, args ...uint64) (uint64, error) {
	if d0 == nil {
		return c.CallWithFloatResult(targetPC, nil, args...)
	}
	var result [1]float64
	ret, err := c.CallWithFloatResult(targetPC, result[:], args...)
	if targetPC != 0 && err == nil {
		*d0 = result[0]
	}
	return ret, err
}

// CallWithFloatResult captures up to four doubles from D0–D3 before restoring
// the caller. ARM64 returns homogeneous aggregates such as CGSize this way.
func (c *CPU) CallWithFloatResult(targetPC uint64, result []float64, args ...uint64) (uint64, error) {
	if targetPC == 0 {
		return 0, nil
	}
	// Save callee-visible & return state
	savedX := c.X
	savedSP := c.SP
	savedPC := c.PC
	savedV := c.V
	savedN, savedZ, savedC, savedO := c.N, c.Z, c.C, c.O
	savedExclValid, savedExclAddr, savedExclVal, savedExclVal2 := c.ExclState()

	// Align stack to 16 bytes
	c.SP = (c.SP - 16) &^ 15
	for i := 0; i < len(args) && i < 8; i++ {
		c.X[i] = args[i]
	}
	c.X[30] = mem.SentinelRet
	c.PC = targetPC
	c.CallDepth++
	defer func() { c.CallDepth-- }()

	err := c.RunUntil(mem.SentinelRet)
	ret := c.X[0]
	if err == nil {
		for i := range result[:min(len(result), 4)] {
			result[i] = c.GetD(uint32(i))
		}
	}

	// Restore caller context (caller expects X0..X7 clobbered only if it wants ret, which we return)
	c.X = savedX
	c.SP = savedSP
	c.PC = savedPC
	c.V = savedV
	c.N, c.Z, c.C, c.O = savedN, savedZ, savedC, savedO
	c.SetExclState(savedExclValid, savedExclAddr, savedExclVal, savedExclVal2)
	return ret, err
}

// ExclState returns the per-CPU LL/SC exclusive monitor state.
// ProgressSteps returns a monotonically increasing per-CPU progress counter updated across
// guest instruction quanta, host traps, and SVCs (safe for cross-goroutine liveness checks).
func (c *CPU) ProgressSteps() uint64 {
	if c == nil {
		return 0
	}
	return atomic.LoadUint64(&c.progressSteps)
}

// BumpProgress records forward execution progress on this CPU from a trap or syscall handler.
func (c *CPU) BumpProgress() {
	if c != nil {
		atomic.AddUint64(&c.progressSteps, 1)
	}
}

func (c *CPU) ExclState() (bool, uint64, uint64, uint64) {
	return c.exclValid, c.exclAddr, c.exclVal, c.exclVal2
}

// SetExclState restores a previously saved LL/SC exclusive monitor state.
func (c *CPU) SetExclState(valid bool, addr, val, val2 uint64) {
	c.exclValid, c.exclAddr, c.exclVal, c.exclVal2 = valid, addr, val, val2
}

func (c *CPU) syncToCpp(st *arm64cpp.CPUState, stopPC uint64) {
	st.X = c.X
	st.SP = c.SP
	st.PC = c.PC
	if c.TLSAddr != 0 {
		st.TPIDR = c.TLSAddr
	} else {
		st.TPIDR = c.Mem.TLSAddr()
	}
	var nzcv uint32
	if c.N {
		nzcv |= 1 << 31
	}
	if c.Z {
		nzcv |= 1 << 30
	}
	if c.C {
		nzcv |= 1 << 29
	}
	if c.O {
		nzcv |= 1 << 28
	}
	st.NZCV = nzcv
	if c.exclValid {
		st.ExclValid = 1
	} else {
		st.ExclValid = 0
	}
	st.Steps = c.Steps
	st.SentinelPC = stopPC
	for i := 0; i < 32; i++ {
		st.VLo[i] = c.V[i][0]
		st.VHi[i] = c.V[i][1]
	}
	st.ExclAddr = c.exclAddr
	st.ExclVal = c.exclVal
	st.ExclVal2 = c.exclVal2
	st.LastCntvct = c.lastCntvct
}

func (c *CPU) syncFromCpp(st *arm64cpp.CPUState) {
	c.X = st.X
	c.SP = st.SP
	c.PC = st.PC
	c.N = (st.NZCV & (1 << 31)) != 0
	c.Z = (st.NZCV & (1 << 30)) != 0
	c.C = (st.NZCV & (1 << 29)) != 0
	c.O = (st.NZCV & (1 << 28)) != 0
	c.exclValid = st.ExclValid != 0
	if st.Steps != c.Steps {
		atomic.AddUint64(&c.progressSteps, 1)
	}
	c.Steps = st.Steps
	for i := 0; i < 32; i++ {
		c.V[i][0] = st.VLo[i]
		c.V[i][1] = st.VHi[i]
	}
	c.exclAddr = st.ExclAddr
	c.exclVal = st.ExclVal
	c.exclVal2 = st.ExclVal2
	if st.LastCntvct > c.lastCntvct {
		c.lastCntvct = st.LastCntvct
	}
}

func (c *CPU) btChain() string {
	fp := c.X[29]
	parts := make([]string, 0, 16)
	seen := map[uint64]bool{}
	for i := 0; i < 20 && fp != 0 && !seen[fp]; i++ {
		seen[fp] = true
		next := c.Mem.Read64(fp)
		lr := c.Mem.Read64(fp + 8)
		if lr != 0 {
			parts = append(parts, fmt.Sprintf("0x%x", lr))
		}
		if next <= fp {
			break
		}
		fp = next
	}
	return strings.Join(parts, ",")
}

func (c *CPU) runUntilCpp(stopPC uint64) error {
	if c.cppCtx == nil {
		c.cppCtx = &arm64cpp.ExecContext{}
	}
	ctx := c.cppCtx
	defaultQuantum := uint64(2_000_000)
	if runtime.GOOS == "js" {
		defaultQuantum = 500_000
	}
	const maxTrampBeforeYield uint64 = 1024
	yieldNow := func() {
		if runtime.GOOS == "js" {
			time.Sleep(time.Millisecond)
		} else {
			runtime.Gosched()
		}
	}
	lastYieldSteps := c.Steps
	trampSinceYield := uint64(0)
	for c.PC != stopPC {
		if c.PC >= mem.ImportBase {
			if c.OnTrap == nil {
				return fmt.Errorf("trap at 0x%x with nil handler", c.PC)
			}
			atomic.AddUint64(&c.progressSteps, 1)
			prevPC := c.PC
			if err := c.OnTrap(c, c.PC); err != nil {
				return err
			}
			if c.PC == prevPC {
				c.PC = c.X[30]
			}
			trampSinceYield++
			if c.Steps-lastYieldSteps >= defaultQuantum || trampSinceYield >= maxTrampBeforeYield {
				lastYieldSteps = c.Steps
				trampSinceYield = 0
				yieldNow()
			}
			continue
		}
		if c.MaxSteps > 0 && c.Steps >= c.MaxSteps {
			return fmt.Errorf("step limit exceeded (%d) at PC=0x%x", c.MaxSteps, c.PC)
		}
		quantum := defaultQuantum
		if c.MaxSteps > 0 {
			rem := c.MaxSteps - c.Steps
			if rem < quantum {
				quantum = rem
			}
		}

		c.syncToCpp(&ctx.State, stopPC)
		reason := arm64cpp.Run(ctx, c.Mem, quantum)
		c.syncFromCpp(&ctx.State)

		switch reason {
		case arm64cpp.ExitRetSentinel:
			return nil
		case arm64cpp.ExitTrampoline:
			continue
		case arm64cpp.ExitStepBudget:
			if c.PC != stopPC && c.PC < mem.ImportBase && c.MaxSteps > 0 && c.Steps >= c.MaxSteps {
				return fmt.Errorf("step limit exceeded (%d) at PC=0x%x", c.MaxSteps, c.PC)
			}
			lastYieldSteps = c.Steps
			trampSinceYield = 0
			yieldNow()
		case arm64cpp.ExitUnhandledIns, arm64cpp.ExitSVC:
			ins := ctx.State.LastIns
			c.Steps++
			atomic.AddUint64(&c.progressSteps, 1)
			nextPC := c.PC + 4
			if err := c.exec(ins, &nextPC); err != nil {
				return fmt.Errorf("PC=0x%x ins=0x%08x (LR=0x%x): %w", c.PC, ins, c.X[30], err)
			}
			c.PC = nextPC
			if c.Steps-lastYieldSteps >= defaultQuantum {
				lastYieldSteps = c.Steps
				trampSinceYield = 0
				yieldNow()
			}
		case arm64cpp.ExitFault:
			savedLR := c.Mem.Read64(c.X[29] + 8)
			var callerIns uint32
			if c.X[30] >= 4 {
				callerIns = c.Mem.Read32(c.X[30] - 4)
			}
			return fmt.Errorf("executed zero instruction at PC=0x%x (LR=0x%x callerIns=0x%08x FP=0x%x savedLR=0x%x BT=[%s] X0=0x%x X1=0x%x X8=0x%x X19=0x%x [X19]=0x%x X20=0x%x)",
				c.PC, c.X[30], callerIns, c.X[29], savedLR, c.btChain(), c.X[0], c.X[1], c.X[8], c.X[19], c.Mem.Read64(c.X[19]), c.X[20])
		default:
			return fmt.Errorf("C++ engine exited with reason=%d at PC=0x%x ins=0x%08x", reason, c.PC, ctx.State.LastIns)
		}
	}
	return nil
}

func (c *CPU) RunUntil(stopPC uint64) error {
	if !c.DisableCpp && arm64cpp.Available() {
		return c.runUntilCpp(stopPC)
	}
	codeStart, codeData := c.Mem.CodeRegion()
	codeEnd := codeStart + uint64(len(codeData))
	heapData := c.Mem.HeapData()
	stackData := c.Mem.StackData()
	trampSinceYield := uint64(0)
	for c.PC != stopPC {
		if c.PC >= mem.ImportBase {
			if c.OnTrap == nil {
				return fmt.Errorf("trap at 0x%x with nil handler", c.PC)
			}
			atomic.AddUint64(&c.progressSteps, 1)
			prevPC := c.PC
			if err := c.OnTrap(c, c.PC); err != nil {
				return err
			}
			// If trap handler didn't manually change PC, return via LR (X30)
			if c.PC == prevPC {
				c.PC = c.X[30]
			}
			trampSinceYield++
			if trampSinceYield >= 1024 {
				trampSinceYield = 0
				if runtime.GOOS == "js" {
					time.Sleep(time.Millisecond)
				} else {
					runtime.Gosched()
				}
			}
			continue
		}
		c.Steps++
		if (c.Steps & 0x3fff) == 0 {
			atomic.AddUint64(&c.progressSteps, 1)
		}
		if (c.Steps & 0x3ffff) == 0 {
			if runtime.GOOS == "js" && (c.Steps&0xfffff) == 0 {
				time.Sleep(time.Millisecond)
			} else {
				runtime.Gosched()
			}
		}
		if c.MaxSteps > 0 && c.Steps > c.MaxSteps {
			return fmt.Errorf("step limit exceeded (%d) at PC=0x%x", c.MaxSteps, c.PC)
		}
		var ins uint32
		if c.PC >= codeStart && c.PC+4 <= codeEnd {
			off := c.PC - codeStart
			ins = binary.LittleEndian.Uint32(codeData[off : off+4])
		} else {
			ins = c.Mem.Read32(c.PC)
		}
		if ins == 0 {
			savedLR := c.Mem.Read64(c.X[29] + 8)
			return fmt.Errorf("executed zero instruction at PC=0x%x (LR=0x%x FP=0x%x savedLR=0x%x BT=[%s] X0=0x%x X1=0x%x)", c.PC, c.X[30], c.X[29], savedLR, c.btChain(), c.X[0], c.X[1])
		}

		// Inline fast paths for the hottest ARM64 scalar instructions (avoids nested Go/Wasm call frames)
		switch {
		case ins == 0xd65f03c0: // RET (X30)
			c.PC = c.X[30]
			continue
		case (ins & 0xff000010) == 0x54000000: // B.cond
			if c.cond(ins & 0xf) {
				imm19 := int64(int32(ins<<8)>>13) << 2
				c.PC = uint64(int64(c.PC) + imm19)
			} else {
				c.PC += 4
			}
			continue
		case (ins & 0x7e000000) == 0x34000000: // CBZ / CBNZ
			rt := ins & 31
			var v uint64
			if rt < 31 {
				v = c.X[rt]
			}
			if (ins >> 31) == 0 {
				v = uint64(uint32(v))
			}
			if ((ins >> 24) & 1) == 0 {
				if v == 0 {
					c.PC = uint64(int64(c.PC) + (int64(int32(ins<<8)>>13) << 2))
					continue
				}
			} else if v != 0 {
				c.PC = uint64(int64(c.PC) + (int64(int32(ins<<8)>>13) << 2))
				continue
			}
			c.PC += 4
			continue
		case (ins & 0x7c000000) == 0x14000000: // B / BL
			if (ins >> 31) != 0 {
				c.X[30] = c.PC + 4
			}
			imm26 := int64(int32(ins<<6)>>6) << 2
			c.PC = uint64(int64(c.PC) + imm26)
			continue
		case (ins & 0x7fe0ffe0) == 0x2a0003e0: // MOV Rd, Rm (ORR Rd, XZR, Rm, LSL #0)
			rm := (ins >> 16) & 31
			rd := ins & 31
			var v uint64
			if rm < 31 {
				v = c.X[rm]
			}
			if (ins >> 31) == 0 {
				v = uint64(uint32(v))
			}
			if rd < 31 {
				c.X[rd] = v
			}
			c.PC += 4
			continue
		case (ins & 0x3f800000) == 0x39000000: // LDR/STR unsigned immediate (isV=0, opc=0 or 1)
			size := (ins >> 30) & 3
			opc := (ins >> 22) & 3
			rn := (ins >> 5) & 31
			rt := ins & 31
			var base uint64
			if rn == 31 {
				base = c.SP
			} else {
				base = c.X[rn]
			}
			addr := base + (uint64((ins>>10)&0xfff) << size)
			if opc == 0 { // STR
				var v uint64
				if rt < 31 {
					v = c.X[rt]
				}
				if off := addr - mem.HeapBase; off <= uint64(len(heapData))-8 {
					switch size {
					case 0:
						heapData[off] = uint8(v)
					case 1:
						binary.LittleEndian.PutUint16(heapData[off:off+2], uint16(v))
					case 2:
						binary.LittleEndian.PutUint32(heapData[off:off+4], uint32(v))
					case 3:
						binary.LittleEndian.PutUint64(heapData[off:off+8], v)
					}
				} else if off := addr - mem.StackBase; off <= uint64(len(stackData))-8 {
					switch size {
					case 0:
						stackData[off] = uint8(v)
					case 1:
						binary.LittleEndian.PutUint16(stackData[off:off+2], uint16(v))
					case 2:
						binary.LittleEndian.PutUint32(stackData[off:off+4], uint32(v))
					case 3:
						binary.LittleEndian.PutUint64(stackData[off:off+8], v)
					}
				} else {
					c.writeSized(addr, size, v)
				}
			} else { // LDR
				var v uint64
				if off := addr - mem.HeapBase; off <= uint64(len(heapData))-8 {
					switch size {
					case 0:
						v = uint64(heapData[off])
					case 1:
						v = uint64(binary.LittleEndian.Uint16(heapData[off : off+2]))
					case 2:
						v = uint64(binary.LittleEndian.Uint32(heapData[off : off+4]))
					case 3:
						v = binary.LittleEndian.Uint64(heapData[off : off+8])
					}
				} else if off := addr - mem.StackBase; off <= uint64(len(stackData))-8 {
					switch size {
					case 0:
						v = uint64(stackData[off])
					case 1:
						v = uint64(binary.LittleEndian.Uint16(stackData[off : off+2]))
					case 2:
						v = uint64(binary.LittleEndian.Uint32(stackData[off : off+4]))
					case 3:
						v = binary.LittleEndian.Uint64(stackData[off : off+8])
					}
				} else {
					v = c.readSized(addr, size)
				}
				if rt < 31 {
					c.X[rt] = v
				}
			}
			c.PC += 4
			continue
		case (ins & 0xffa00c00) == 0x38000400: // LDRB/STRB post-index (e.g. ldrb w12, [x0], #1)
			rn := (ins >> 5) & 31
			rt := ins & 31
			var base uint64
			if rn == 31 {
				base = c.SP
			} else {
				base = c.X[rn]
			}
			imm9 := int64(int32((ins>>12)&0x1ff)<<23) >> 23
			if ((ins >> 22) & 1) != 0 { // LDRB
				var v uint64
				if off := base - mem.HeapBase; off < uint64(len(heapData)) {
					v = uint64(heapData[off])
				} else if off := base - mem.StackBase; off < uint64(len(stackData)) {
					v = uint64(stackData[off])
				} else {
					v = uint64(c.Mem.Read8(base))
				}
				if rt < 31 {
					c.X[rt] = v
				}
			} else { // STRB
				var v uint8
				if rt < 31 {
					v = uint8(c.X[rt])
				}
				if off := base - mem.HeapBase; off < uint64(len(heapData)) {
					heapData[off] = v
				} else if off := base - mem.StackBase; off < uint64(len(stackData)) {
					stackData[off] = v
				} else {
					c.Mem.Write8(base, v)
				}
			}
			wb := uint64(int64(base) + imm9)
			if rn == 31 {
				c.SP = wb
			} else {
				c.X[rn] = wb
			}
			c.PC += 4
			continue
		case (ins & 0xffa0fc00) == 0x38206800: // LDRB/STRB [Xn, Xm] (LSL #0, opt=011)
			rn := (ins >> 5) & 31
			rm := (ins >> 16) & 31
			rt := ins & 31
			var base, idx uint64
			if rn == 31 {
				base = c.SP
			} else {
				base = c.X[rn]
			}
			if rm < 31 {
				idx = c.X[rm]
			}
			addr := base + idx
			if ((ins >> 22) & 1) != 0 { // LDRB
				var v uint64
				if off := addr - mem.HeapBase; off < uint64(len(heapData)) {
					v = uint64(heapData[off])
				} else if off := addr - mem.StackBase; off < uint64(len(stackData)) {
					v = uint64(stackData[off])
				} else {
					v = uint64(c.Mem.Read8(addr))
				}
				if rt < 31 {
					c.X[rt] = v
				}
			} else { // STRB
				var v uint8
				if rt < 31 {
					v = uint8(c.X[rt])
				}
				if off := addr - mem.HeapBase; off < uint64(len(heapData)) {
					heapData[off] = v
				} else if off := addr - mem.StackBase; off < uint64(len(stackData)) {
					stackData[off] = v
				} else {
					c.Mem.Write8(addr, v)
				}
			}
			c.PC += 4
			continue
		case (ins & 0x3f800000) == 0x11000000: // ADD/SUB imm (no flags)
			sf := (ins >> 31) != 0
			isSub := ((ins >> 30) & 1) != 0
			imm := uint64((ins >> 10) & 0xfff)
			if ((ins >> 22) & 1) != 0 {
				imm <<= 12
			}
			rn := (ins >> 5) & 31
			rd := ins & 31
			var a uint64
			if rn == 31 {
				a = c.SP
			} else {
				a = c.X[rn]
			}
			var res uint64
			if isSub {
				res = a - imm
			} else {
				res = a + imm
			}
			if !sf {
				res = uint64(uint32(res))
			}
			if rd == 31 {
				c.SP = res
			} else {
				c.X[rd] = res
			}
			c.PC += 4
			continue
		case (ins & 0x3f800000) == 0x31000000: // ADDS/SUBS/CMP/CMN imm
			sf := (ins >> 31) != 0
			isSub := ((ins >> 30) & 1) != 0
			imm := uint64((ins >> 10) & 0xfff)
			if ((ins >> 22) & 1) != 0 {
				imm <<= 12
			}
			rn := (ins >> 5) & 31
			rd := ins & 31
			var a uint64
			if rn == 31 {
				a = c.SP
			} else {
				a = c.X[rn]
			}
			var res uint64
			if isSub {
				res = c.subWithFlags(a, imm, sf, true)
			} else {
				res = c.addWithFlags(a, imm, 0, sf, true)
			}
			if rd < 31 {
				c.X[rd] = res
			}
			c.PC += 4
			continue
		case (ins & 0x3fe0fc00) == 0x0b000000: // ADD/SUB reg (no flags, LSL #0)
			sf := (ins >> 31) != 0
			isSub := ((ins >> 30) & 1) != 0
			rm := (ins >> 16) & 31
			rn := (ins >> 5) & 31
			rd := ins & 31
			var a, b uint64
			if rn < 31 {
				a = c.X[rn]
			}
			if rm < 31 {
				b = c.X[rm]
			}
			var res uint64
			if isSub {
				res = a - b
			} else {
				res = a + b
			}
			if !sf {
				res = uint64(uint32(res))
			}
			if rd < 31 {
				c.X[rd] = res
			}
			c.PC += 4
			continue
		}

		nextPC := c.PC + 4
		if err := c.exec(ins, &nextPC); err != nil {
			return fmt.Errorf("PC=0x%x ins=0x%08x (LR=0x%x): %w", c.PC, ins, c.X[30], err)
		}
		c.PC = nextPC
	}
	return nil
}

func sext(v uint64, n uint) int64 {
	shift := 64 - n
	return int64(v<<shift) >> shift
}

func (c *CPU) cond(cc uint32) bool {
	var r bool
	switch cc >> 1 {
	case 0:
		r = c.Z // EQ / NE
	case 1:
		r = c.C // CS / CC
	case 2:
		r = c.N // MI / PL
	case 3:
		r = c.O // VS / VC
	case 4:
		r = c.C && !c.Z // HI / LS
	case 5:
		r = c.N == c.O // GE / LT
	case 6:
		r = !c.Z && (c.N == c.O) // GT / LE
	case 7:
		return true // AL / NV
	}
	if cc&1 != 0 {
		return !r
	}
	return r
}

func (c *CPU) addWithFlags(a, b uint64, carry uint64, sf bool, setFlags bool) uint64 {
	if sf {
		sum := a + b + carry
		if setFlags {
			c.N = (sum >> 63) != 0
			c.Z = sum == 0
			// unsigned carry: a + b + carry >= 2^64
			sum1, c1 := bits.Add64(a, b, 0)
			_, c2 := bits.Add64(sum1, carry, 0)
			c.C = (c1 | c2) != 0
			// signed overflow
			c.O = ((^(a ^ b)) & (a ^ sum) >> 63) != 0
		}
		return sum
	}
	a32, b32 := uint32(a), uint32(b)
	s64 := uint64(a32) + uint64(b32) + carry
	res := uint32(s64)
	if setFlags {
		c.N = (res >> 31) != 0
		c.Z = res == 0
		c.C = (s64 >> 32) != 0
		c.O = ((^(a32 ^ b32)) & (a32 ^ res) >> 31) != 0
	}
	return uint64(res)
}

func (c *CPU) subWithFlags(a, b uint64, sf bool, setFlags bool) uint64 {
	if sf {
		return c.addWithFlags(a, ^b, 1, true, setFlags)
	}
	return c.addWithFlags(a&0xffffffff, (^b)&0xffffffff, 1, false, setFlags)
}

func decodeBitmasks(n, imms, immr uint32, sf bool) (uint64, bool) {
	length := 31 - bits.LeadingZeros32((n<<6)|((^imms)&0x3f))
	if length < 1 {
		return 0, false
	}
	esize := uint32(1) << length
	levels := esize - 1
	s := imms & levels
	r := immr & levels
	if s == levels {
		return 0, false
	}
	welem := (uint64(1) << (s + 1)) - 1
	// rotate right by r within esize bits
	var elem uint64
	if r == 0 {
		elem = welem
	} else {
		elem = (welem >> r) | ((welem << (esize - r)) & ((uint64(1) << esize) - 1))
	}
	var out uint64
	width := uint32(32)
	if sf {
		width = 64
	}
	for off := uint32(0); off < width; off += esize {
		out |= elem << off
	}
	return out, true
}

func shiftVal(v uint64, stype, amt uint32, sf bool) uint64 {
	if !sf {
		v32 := uint32(v)
		switch stype {
		case 0:
			return uint64(v32 << amt)
		case 1:
			return uint64(v32 >> amt)
		case 2:
			return uint64(uint32(int32(v32) >> amt))
		case 3:
			return uint64(bits.RotateLeft32(v32, -int(amt)))
		}
	}
	switch stype {
	case 0:
		return v << amt
	case 1:
		return v >> amt
	case 2:
		return uint64(int64(v) >> amt)
	case 3:
		return bits.RotateLeft64(v, -int(amt))
	}
	return v
}

func extendVal(v uint64, opt, shift uint32, sf bool) uint64 {
	var e uint64
	switch opt {
	case 0:
		e = uint64(uint8(v))
	case 1:
		e = uint64(uint16(v))
	case 2:
		e = uint64(uint32(v))
	case 3:
		e = v
	case 4:
		e = uint64(int64(int8(v)))
	case 5:
		e = uint64(int64(int16(v)))
	case 6:
		e = uint64(int64(int32(v)))
	case 7:
		e = v
	}
	e <<= shift
	if !sf {
		return uint64(uint32(e))
	}
	return e
}

func (c *CPU) exec(ins uint32, nextPC *uint64) error {
	op0 := (ins >> 25) & 0xf

	// 1. Data Processing -- Immediate: op0 == 100x (8 or 9)
	if (op0 & 0xe) == 0x8 {
		return c.execDPImm(ins)
	}
	// 2. Branches, Exception, System: op0 == 101x (10 or 11)
	if (op0 & 0xe) == 0xa {
		return c.execBranchSys(ins, nextPC)
	}
	// 3. Loads and Stores: op0 == x1x0 (4, 6, 12, 14)
	if (op0 & 0x5) == 0x4 {
		return c.execLoadStore(ins)
	}
	// 4. Data Processing -- Register: op0 == x101 (5 or 13)
	if (op0 & 0x7) == 0x5 {
		return c.execDPReg(ins)
	}
	// 5. Data Processing -- Scalar FP & SIMD: op0 == x111 (7 or 15)
	if (op0 & 0x7) == 0x7 {
		return c.execFPSIMD(ins)
	}
	return fmt.Errorf("unhandled top-level op0=0x%x", op0)
}

func (c *CPU) execDPImm(ins uint32) error {
	op0 := (ins >> 23) & 0x7
	sf := (ins >> 31) != 0
	rd := ins & 31
	rn := (ins >> 5) & 31

	switch op0 {
	case 0, 1: // PC-rel addressing ADR / ADRP
		immlo := uint64((ins >> 29) & 3)
		immhi := uint64((ins >> 5) & 0x7ffff)
		imm := sext((immhi<<2)|immlo, 21)
		if sf { // ADRP
			c.setX(rd, uint64(int64(c.PC&^0xfff)+(imm<<12)))
		} else { // ADR
			c.setX(rd, uint64(int64(c.PC)+imm))
		}
		return nil

	case 2, 3: // Add/subtract immediate (op0=2), Add/sub imm with tags (3)
		isSub := ((ins >> 30) & 1) != 0
		setFlags := ((ins >> 29) & 1) != 0
		sh := (ins >> 22) & 1
		imm := uint64((ins >> 10) & 0xfff)
		if sh != 0 {
			imm <<= 12
		}
		a := c.getXSP(rn)
		var res uint64
		if isSub {
			res = c.subWithFlags(a, imm, sf, setFlags)
		} else {
			res = c.addWithFlags(a, imm, 0, sf, setFlags)
		}
		if setFlags {
			c.setX(rd, res)
		} else {
			c.setXSP(rd, res)
		}
		return nil

	case 4: // Logical immediate
		opc := (ins >> 29) & 3
		n := (ins >> 22) & 1
		immr := (ins >> 16) & 0x3f
		imms := (ins >> 10) & 0x3f
		imm, ok := decodeBitmasks(n, imms, immr, sf)
		if !ok {
			return fmt.Errorf("invalid logical imm")
		}
		a := c.getX(rn)
		if !sf {
			a = uint64(uint32(a))
		}
		var res uint64
		switch opc {
		case 0:
			res = a & imm
		case 1:
			res = a | imm
		case 2:
			res = a ^ imm
		case 3:
			res = a & imm
			if sf {
				c.N = (res >> 63) != 0
			} else {
				c.N = (uint32(res) >> 31) != 0
			}
			c.Z = res == 0
			c.C = false
			c.O = false
			c.setX(rd, res)
			return nil
		}
		if !sf {
			res = uint64(uint32(res))
		}
		c.setXSP(rd, res)
		return nil

	case 5: // Move wide immediate (MOVN, MOVZ, MOVK)
		opc := (ins >> 29) & 3
		hw := uint((ins >> 21) & 3)
		imm16 := uint64((ins >> 5) & 0xffff)
		shift := hw * 16
		var res uint64
		switch opc {
		case 0: // MOVN
			res = ^(imm16 << shift)
		case 2: // MOVZ
			res = imm16 << shift
		case 3: // MOVK
			cur := c.getX(rd)
			mask := uint64(0xffff) << shift
			res = (cur &^ mask) | (imm16 << shift)
		default:
			return fmt.Errorf("invalid move wide opc=%d", opc)
		}
		if !sf {
			res = uint64(uint32(res))
		}
		c.setX(rd, res)
		return nil

	case 6: // Bitfield (SBFM, BFM, UBFM)
		opc := (ins >> 29) & 3
		immr := uint((ins >> 16) & 0x3f)
		imms := uint((ins >> 10) & 0x3f)
		src := c.getX(rn)
		width := uint(32)
		maskAll := uint64(0xffffffff)
		if sf {
			width = 64
			maskAll = ^uint64(0)
		}
		src &= maskAll
		dst := c.getX(rd) & maskAll

		var res uint64
		if imms >= immr {
			// Extract bits [immr..imms] to [0..imms-immr]
			bw := imms - immr + 1
			var fieldMask uint64
			if bw == 64 {
				fieldMask = ^uint64(0)
			} else {
				fieldMask = (uint64(1) << bw) - 1
			}
			val := (src >> immr) & fieldMask
			switch opc {
			case 0: // SBFM
				if (val>>(bw-1))&1 != 0 && bw < 64 {
					val |= ^fieldMask
				}
				res = val & maskAll
			case 1: // BFM
				res = (dst &^ fieldMask) | val
			case 2: // UBFM
				res = val
			}
		} else {
			// Shift left by (width - immr), width = imms + 1
			bw := imms + 1
			sh := width - immr
			var fieldMask uint64
			if bw == 64 {
				fieldMask = ^uint64(0)
			} else {
				fieldMask = (uint64(1) << bw) - 1
			}
			val := (src & fieldMask) << sh
			switch opc {
			case 0: // SBFM
				top := sh + bw
				if ((src>>(bw-1))&1) != 0 && top < 64 {
					val |= ^((uint64(1) << top) - 1)
				}
				res = val & maskAll
			case 1: // BFM
				res = (dst &^ (fieldMask << sh)) | val
			case 2: // UBFM
				res = val & maskAll
			}
		}
		c.setX(rd, res)
		return nil

	case 7: // Extract (EXTR)
		rm := (ins >> 16) & 31
		imms := uint((ins >> 10) & 0x3f)
		a := c.getX(rn)
		b := c.getX(rm)
		var res uint64
		if sf {
			if imms == 0 {
				res = b
			} else {
				res = (b >> imms) | (a << (64 - imms))
			}
		} else {
			a32, b32 := uint32(a), uint32(b)
			if imms == 0 {
				res = uint64(b32)
			} else {
				res = uint64((b32 >> imms) | (a32 << (32 - imms)))
			}
		}
		c.setX(rd, res)
		return nil
	}
	return fmt.Errorf("unhandled DPImm op0=%d", op0)
}

func (c *CPU) execBranchSys(ins uint32, nextPC *uint64) error {
	// Unconditional branch immediate: B (0x14000000), BL (0x94000000)
	if (ins & 0x7c000000) == 0x14000000 {
		imm26 := sext(uint64(ins&0x03ffffff), 26) << 2
		if (ins >> 31) != 0 { // BL
			c.X[30] = c.PC + 4
		}
		*nextPC = uint64(int64(c.PC) + imm26)
		return nil
	}
	// Compare and branch immediate: CBZ / CBNZ
	if (ins & 0x7e000000) == 0x34000000 {
		sf := (ins >> 31) != 0
		isNZ := ((ins >> 24) & 1) != 0
		rt := ins & 31
		v := c.getX(rt)
		if !sf {
			v = uint64(uint32(v))
		}
		if (v != 0) == isNZ {
			imm19 := sext(uint64((ins>>5)&0x7ffff), 19) << 2
			*nextPC = uint64(int64(c.PC) + imm19)
		}
		return nil
	}
	// Test and branch immediate: TBZ / TBNZ
	if (ins & 0x7e000000) == 0x36000000 {
		b5 := (ins >> 31) & 1
		b40 := (ins >> 19) & 0x1f
		bit := (b5 << 5) | b40
		isNZ := ((ins >> 24) & 1) != 0
		rt := ins & 31
		v := (c.getX(rt) >> bit) & 1
		if (v != 0) == isNZ {
			imm14 := sext(uint64((ins>>5)&0x3fff), 14) << 2
			*nextPC = uint64(int64(c.PC) + imm14)
		}
		return nil
	}
	// Conditional branch immediate: B.cond
	if (ins & 0xff000010) == 0x54000000 {
		cc := ins & 0xf
		if c.cond(cc) {
			imm19 := sext(uint64((ins>>5)&0x7ffff), 19) << 2
			*nextPC = uint64(int64(c.PC) + imm19)
		}
		return nil
	}
	// Unconditional branch register: BR / BLR / RET / RETAA / RETAB
	if (ins & 0xfe000000) == 0xd6000000 {
		opc := (ins >> 21) & 0xf
		rn := (ins >> 5) & 31
		switch opc {
		case 0: // BR
			*nextPC = c.getX(rn)
			return nil
		case 1: // BLR
			target := c.getX(rn)
			c.X[30] = c.PC + 4
			*nextPC = target
			return nil
		case 2: // RET
			*nextPC = c.getX(rn)
			return nil
		case 8, 9: // BRAA/BRAB/BLRAA/BLRAB (no PAC on arm64)
			target := c.getX(rn)
			if opc == 9 {
				c.X[30] = c.PC + 4
			}
			*nextPC = target
			return nil
		}
		// RETAA / RETAB
		if (ins & 0xfffffbff) == 0xd65f0bff {
			*nextPC = c.X[30]
			return nil
		}
	}
	// System instructions (NOP, HINT, barriers, MRS/MSR)
	if (ins & 0xffc00000) == 0xd5000000 {
		if ins == 0xd5033f5f { // CLREX
			c.exclValid = false
			return nil
		}
		// MRS (L=1)
		if (ins & 0xfff00000) == 0xd5300000 {
			rt := ins & 31
			sysreg := (ins >> 5) & 0x7fff
			// TPIDRRO_EL0 (0x5e83) or TPIDR_EL0 (0x5e82)
			if sysreg == 0x5e83 || sysreg == 0x5e82 {
				if c.TLSAddr != 0 {
					c.setX(rt, c.TLSAddr)
				} else {
					c.setX(rt, c.Mem.TLSAddr())
				}
				return nil
			}
			switch sysreg {
			case 0x5a10: // NZCV
				var nzcv uint64
				if c.N {
					nzcv |= 1 << 31
				}
				if c.Z {
					nzcv |= 1 << 30
				}
				if c.C {
					nzcv |= 1 << 29
				}
				if c.O {
					nzcv |= 1 << 28
				}
				c.setX(rt, nzcv)
				return nil
			case 0x5f00: // CNTFRQ_EL0 (1 GHz -> 1 tick = 1 ns)
				c.setX(rt, 1_000_000_000)
				return nil
			case 0x5f01, 0x5f02, 0x5f05, 0x5f06: // CNTPCT_EL0 / CNTVCT_EL0 / CNTPCTSS_EL0 / CNTVCTSS_EL0
				c.lastCntvct = nextCntvct(c.lastCntvct)
				c.setX(rt, c.lastCntvct)
				return nil
			case 0x5807: // DCZID_EL0 (64-byte block size, DZP=0)
				c.setX(rt, 0x04)
				return nil
			case 0x5801: // CTR_EL0 (IDC=1, DIC=0, ERG=4, CWG=4, DminLine=4, IminLine=4)
				c.setX(rt, 0x9444c004)
				return nil
			}
			c.setX(rt, 0)
			return nil
		}
		if (ins & 0xffffffe0) == 0xd50b7420 { // DC ZVA, Xt
			base := c.getX(ins&31) &^ 63
			for off := uint64(0); off < 64; off += 8 {
				c.Mem.Write64(base+off, 0)
			}
			return nil
		}
		// MSR register (L=0)
		if (ins & 0xfff00000) == 0xd5100000 {
			rt := ins & 31
			sysreg := (ins >> 5) & 0x7fff
			val := c.getX(rt)
			if sysreg == 0x5a10 { // NZCV
				c.N = (val & (1 << 31)) != 0
				c.Z = (val & (1 << 30)) != 0
				c.C = (val & (1 << 29)) != 0
				c.O = (val & (1 << 28)) != 0
			} else if sysreg == 0x5e82 { // TPIDR_EL0
				c.TLSAddr = val
			}
			return nil
		}
		// Hints / Barriers / other MSR -> no-op
		return nil
	}
	// Exception generation (BRK / SVC)
	if (ins & 0xff000000) == 0xd4000000 {
		opc := (ins >> 21) & 7
		imm16 := (ins >> 5) & 0xffff
		if opc == 0 && c.OnSVC != nil { // SVC #imm16
			return c.OnSVC(c, imm16)
		}
		if opc == 1 { // BRK
			return fmt.Errorf("guest BRK #0x%x", imm16)
		}
		return fmt.Errorf("guest SVC/HVC opc=%d imm=0x%x", opc, imm16)
	}
	return fmt.Errorf("unhandled branch/sys ins=0x%08x", ins)
}

func (c *CPU) execLoadStore(ins uint32) error {
	op0 := (ins >> 28) & 0xf
	op1 := (ins >> 26) & 1
	op2 := (ins >> 23) & 3
	rt := ins & 31
	rn := (ins >> 5) & 31

	// 1. Load literal: op0 = xx01, op2 = 0x -> (ins & 0x3b000000) == 0x18000000
	if (ins & 0x3b000000) == 0x18000000 {
		opc := (ins >> 30) & 3
		v := (ins >> 26) & 1
		imm19 := sext(uint64((ins>>5)&0x7ffff), 19) << 2
		addr := uint64(int64(c.PC) + imm19)
		if v == 1 {
			switch opc {
			case 0:
				c.V[rt][0] = uint64(c.Mem.Read32(addr))
				c.V[rt][1] = 0
			case 1:
				c.V[rt][0] = c.Mem.Read64(addr)
				c.V[rt][1] = 0
			case 2:
				c.V[rt][0] = c.Mem.Read64(addr)
				c.V[rt][1] = c.Mem.Read64(addr + 8)
			}
			return nil
		}
		switch opc {
		case 0:
			c.setX(rt, uint64(c.Mem.Read32(addr)))
		case 1:
			c.setX(rt, c.Mem.Read64(addr))
		case 2:
			c.setX(rt, uint64(int64(int32(c.Mem.Read32(addr)))))
		case 3: // PRFM
		}
		return nil
	}

	// 2. Load/Store Pair (LDP / STP / LDNP / STNP): (ins & 0x3a000000) == 0x28000000
	if (ins & 0x3a000000) == 0x28000000 {
		opc := (ins >> 30) & 3
		isV := (ins >> 26) & 1
		mode := (ins >> 23) & 3 // 0=NP, 1=post, 2=signed, 3=pre
		isLoad := ((ins >> 22) & 1) != 0
		imm7 := sext(uint64((ins>>15)&0x7f), 7)
		rt2 := (ins >> 10) & 31
		base := c.getXSP(rn)

		var scale uint
		if isV == 1 {
			scale = uint(2 + opc) // 4, 8, 16
		} else {
			scale = 2
			if opc == 2 {
				scale = 3
			}
		}
		off := imm7 << scale
		addr := base
		if mode != 1 {
			addr = uint64(int64(base) + off)
		}
		size := uint64(1) << scale

		if isV == 1 {
			if isLoad {
				c.loadFP(rt, addr, scale)
				c.loadFP(rt2, addr+size, scale)
			} else {
				c.storeFP(rt, addr, scale)
				c.storeFP(rt2, addr+size, scale)
			}
		} else {
			if isLoad {
				switch opc {
				case 0:
					c.setX(rt, uint64(c.Mem.Read32(addr)))
					c.setX(rt2, uint64(c.Mem.Read32(addr+4)))
				case 1: // LDPSW
					c.setX(rt, uint64(int64(int32(c.Mem.Read32(addr)))))
					c.setX(rt2, uint64(int64(int32(c.Mem.Read32(addr+4)))))
				case 2:
					c.setX(rt, c.Mem.Read64(addr))
					c.setX(rt2, c.Mem.Read64(addr+8))
				}
			} else {
				if opc == 2 {
					c.Mem.Write64(addr, c.getX(rt))
					c.Mem.Write64(addr+8, c.getX(rt2))
				} else {
					c.Mem.Write32(addr, uint32(c.getX(rt)))
					c.Mem.Write32(addr+4, uint32(c.getX(rt2)))
				}
			}
		}
		if mode == 1 || mode == 3 {
			c.setXSP(rn, uint64(int64(base)+off))
		}
		return nil
	}

	// 3. Load/Store register (unsigned imm, unscaled, pre/post, reg offset, atomics): (ins & 0x3b000000) == 0x38000000 or 0x39000000
	if (ins & 0x3a000000) == 0x38000000 {
		size := (ins >> 30) & 3
		isV := (ins >> 26) & 1
		opc := (ins >> 22) & 3
		base := c.getXSP(rn)

		// Atomic memory operations (LDADD, SWP, LDCLR, LDSET, CAS etc.) when op2 == 0 and bit 21 == 1 and bits 11:10 == 00
		if isV == 0 && ((ins>>24)&1) == 0 && ((ins>>21)&1) == 1 && ((ins>>10)&3) == 0 {
			return c.execAtomic(ins)
		}

		var addr uint64
		var writeback bool
		var wbVal uint64

		if ((ins >> 24) & 1) == 1 {
			// Unsigned immediate
			imm12 := uint64((ins >> 10) & 0xfff)
			scale := uint(size)
			if isV == 1 && (opc&2) != 0 {
				scale = 4 // 128-bit Q
			}
			addr = base + (imm12 << scale)
		} else if ((ins>>21)&1) == 1 && ((ins>>10)&3) == 2 {
			// Register offset
			rm := (ins >> 16) & 31
			opt := (ins >> 13) & 7
			s := (ins >> 12) & 1
			scale := uint32(size)
			if isV == 1 && (opc&2) != 0 {
				scale = 4
			}
			sh := uint32(0)
			if s != 0 {
				sh = scale
			}
			off := extendVal(c.getX(rm), opt, sh, true)
			addr = base + off
		} else {
			// Unscaled (0), post-index (1), pre-index (3)
			sub := (ins >> 10) & 3
			imm9 := sext(uint64((ins>>12)&0x1ff), 9)
			switch sub {
			case 0, 2: // LDUR / STUR / LDTR / STTR
				addr = uint64(int64(base) + imm9)
			case 1: // Post-index
				addr = base
				writeback = true
				wbVal = uint64(int64(base) + imm9)
			case 3: // Pre-index
				addr = uint64(int64(base) + imm9)
				writeback = true
				wbVal = addr
			}
		}

		if isV == 1 {
			scale := uint(size)
			if (opc & 2) != 0 {
				scale = 4
			}
			if (opc & 1) != 0 {
				c.loadFP(rt, addr, scale)
			} else {
				c.storeFP(rt, addr, scale)
			}
		} else {
			if err := c.doMemReg(size, opc, rt, addr); err != nil {
				return err
			}
		}
		if writeback {
			c.setXSP(rn, wbVal)
		}
		return nil
	}

	// 4. Load/Store exclusive & ordered (LDXR/STXR/LDAXR/STLXR/LDAR/STLR/CAS): op0=xx00, op1=0, op2=0 or 1
	if op1 == 0 && (op0&3) == 0 && op2 <= 1 {
		return c.execExclusive(ins)
	}

	// 5. Advanced SIMD load/store single/multiple structures (LD1/ST1 etc.)
	if (ins&0xbf000000) == 0x0c000000 || (ins&0xbf000000) == 0x0d000000 {
		return c.execSIMDLoadStore(ins)
	}

	return fmt.Errorf("unhandled LoadStore ins=0x%08x (op0=%x op1=%x op2=%x)", ins, op0, op1, op2)
}

func (c *CPU) loadFP(rt uint32, addr uint64, scale uint) {
	switch scale {
	case 0:
		c.V[rt][0] = uint64(c.Mem.Read8(addr))
		c.V[rt][1] = 0
	case 1:
		c.V[rt][0] = uint64(c.Mem.Read16(addr))
		c.V[rt][1] = 0
	case 2:
		c.V[rt][0] = uint64(c.Mem.Read32(addr))
		c.V[rt][1] = 0
	case 3:
		c.V[rt][0] = c.Mem.Read64(addr)
		c.V[rt][1] = 0
	case 4:
		c.V[rt][0] = c.Mem.Read64(addr)
		c.V[rt][1] = c.Mem.Read64(addr + 8)
	}
}

func (c *CPU) storeFP(rt uint32, addr uint64, scale uint) {
	switch scale {
	case 0:
		c.Mem.Write8(addr, uint8(c.V[rt][0]))
	case 1:
		c.Mem.Write16(addr, uint16(c.V[rt][0]))
	case 2:
		c.Mem.Write32(addr, uint32(c.V[rt][0]))
	case 3:
		c.Mem.Write64(addr, c.V[rt][0])
	case 4:
		c.Mem.Write64(addr, c.V[rt][0])
		c.Mem.Write64(addr+8, c.V[rt][1])
	}
}

func (c *CPU) doMemReg(size, opc, rt uint32, addr uint64) error {
	switch opc {
	case 0: // STR
		v := c.getX(rt)
		switch size {
		case 0:
			c.Mem.Write8(addr, uint8(v))
		case 1:
			c.Mem.Write16(addr, uint16(v))
		case 2:
			c.Mem.Write32(addr, uint32(v))
		case 3:
			c.Mem.Write64(addr, v)
		}
	case 1: // LDR unsigned
		switch size {
		case 0:
			c.setX(rt, uint64(c.Mem.Read8(addr)))
		case 1:
			c.setX(rt, uint64(c.Mem.Read16(addr)))
		case 2:
			c.setX(rt, uint64(c.Mem.Read32(addr)))
		case 3:
			c.setX(rt, c.Mem.Read64(addr))
		}
	case 2: // LDRS 64-bit / PRFM
		switch size {
		case 0:
			c.setX(rt, uint64(int64(int8(c.Mem.Read8(addr)))))
		case 1:
			c.setX(rt, uint64(int64(int16(c.Mem.Read16(addr)))))
		case 2:
			c.setX(rt, uint64(int64(int32(c.Mem.Read32(addr)))))
		case 3: // PRFM -> no-op
		}
	case 3: // LDRS 32-bit
		switch size {
		case 0:
			c.setX(rt, uint64(uint32(int32(int8(c.Mem.Read8(addr))))))
		case 1:
			c.setX(rt, uint64(uint32(int32(int16(c.Mem.Read16(addr))))))
		}
	}
	return nil
}

func (c *CPU) readSized(addr uint64, size uint32) uint64 {
	switch size {
	case 0:
		return uint64(c.Mem.Read8(addr))
	case 1:
		return uint64(c.Mem.Read16(addr))
	case 2:
		return uint64(c.Mem.Read32(addr))
	default:
		return c.Mem.Read64(addr)
	}
}

func (c *CPU) writeSized(addr uint64, size uint32, v uint64) {
	switch size {
	case 0:
		c.Mem.Write8(addr, uint8(v))
	case 1:
		c.Mem.Write16(addr, uint16(v))
	case 2:
		c.Mem.Write32(addr, uint32(v))
	default:
		c.Mem.Write64(addr, v)
	}
}

func (c *CPU) execAtomic(ins uint32) error {
	size := (ins >> 30) & 3
	rs := (ins >> 16) & 31
	opc := (ins >> 12) & 0xf
	rn := (ins >> 5) & 31
	rt := ins & 31
	addr := c.getXSP(rn)
	if (ins & 0x3ffffc00) == 0x38bfc000 { // LDAPR / LDAPRB / LDAPRH (FEAT_LRCPC)
		c.Mem.AtomicMu.Lock()
		v := c.readSized(addr, size)
		c.Mem.AtomicMu.Unlock()
		c.setX(rt, v)
		return nil
	}
	c.Mem.AtomicMu.Lock()
	old := c.readSized(addr, size)
	val := c.getX(rs)
	esize := uint(8 << size)
	var mask uint64 = ^uint64(0)
	if esize < 64 {
		mask = (uint64(1) << esize) - 1
	}
	oldM := old & mask
	valM := val & mask
	signExt := func(v uint64) int64 {
		sh := 64 - esize
		return int64(v<<sh) >> sh
	}
	var nv uint64
	switch opc {
	case 0: // LDADD
		nv = oldM + valM
	case 1: // LDCLR
		nv = oldM &^ valM
	case 2: // LDEOR
		nv = oldM ^ valM
	case 3: // LDSET
		nv = oldM | valM
	case 4: // LDSMAX
		if signExt(oldM) >= signExt(valM) {
			nv = oldM
		} else {
			nv = valM
		}
	case 5: // LDSMIN
		if signExt(oldM) <= signExt(valM) {
			nv = oldM
		} else {
			nv = valM
		}
	case 6: // LDUMAX
		if oldM >= valM {
			nv = oldM
		} else {
			nv = valM
		}
	case 7: // LDUMIN
		if oldM <= valM {
			nv = oldM
		} else {
			nv = valM
		}
	case 8: // SWP
		nv = valM
	default:
		c.Mem.AtomicMu.Unlock()
		return fmt.Errorf("unhandled atomic opc=%d", opc)
	}
	c.writeSized(addr, size, nv)
	c.Mem.AtomicMu.Unlock()
	c.setX(rt, oldM)
	return nil
}

func (c *CPU) execExclusive(ins uint32) error {
	size := (ins >> 30) & 3
	o2 := (ins >> 23) & 1
	L := (ins >> 22) & 1
	o1 := (ins >> 21) & 1
	rs := (ins >> 16) & 31
	rt2 := (ins >> 10) & 31
	rn := (ins >> 5) & 31
	rt := ins & 31
	addr := c.getXSP(rn)

	c.Mem.AtomicMu.Lock()
	defer c.Mem.AtomicMu.Unlock()

	// CAS / CASA / CASL / CASAL / CASB / CASH: (ins & 0x3fa07c00) == 0x08a07c00 (o2=1, o1=1, rt2=31)
	if o2 == 1 && o1 == 1 && ((ins>>24)&1) == 0 && ((ins>>25)&7) == 4 && rt2 == 31 {
		old := c.readSized(addr, size)
		cmp := c.getX(rs)
		mask := uint64(0xffffffffffffffff)
		if size < 3 {
			mask = (uint64(1) << (8 << size)) - 1
		}
		if (old & mask) == (cmp & mask) {
			c.writeSized(addr, size, c.getX(rt))
		}
		c.setX(rs, old&mask)
		return nil
	}
	// CASP / CASPA / CASPL / CASPAL: (ins & 0xbfa07c00) == 0x08207c00 (bit31=0, o2=0, o1=1, rt2=31)
	if (ins>>31) == 0 && o2 == 0 && o1 == 1 && ((ins>>24)&1) == 0 && ((ins>>25)&7) == 4 && rt2 == 31 {
		if (rs&1) != 0 || (rt&1) != 0 {
			return fmt.Errorf("unallocated CASP odd register rs=%d rt=%d", rs, rt)
		}
		if (size & 1) == 1 {
			old0 := c.Mem.Read64(addr)
			old1 := c.Mem.Read64(addr + 8)
			if old0 == c.getX(rs) && old1 == c.getX(rs+1) {
				c.Mem.Write64(addr, c.getX(rt))
				c.Mem.Write64(addr+8, c.getX(rt+1))
			}
			c.setX(rs, old0)
			c.setX(rs+1, old1)
		} else {
			old0 := uint64(c.Mem.Read32(addr))
			old1 := uint64(c.Mem.Read32(addr + 4))
			if uint32(old0) == uint32(c.getX(rs)) && uint32(old1) == uint32(c.getX(rs+1)) {
				c.Mem.Write32(addr, uint32(c.getX(rt)))
				c.Mem.Write32(addr+4, uint32(c.getX(rt+1)))
			}
			c.setX(rs, old0)
			c.setX(rs+1, old1)
		}
		return nil
	}
	// LDXP / STXP / LDAXP / STLXP (bit31=1, o1=1, o2=0)
	if (ins>>31) == 1 && o1 == 1 && o2 == 0 {
		step := uint64(4)
		if size == 3 {
			step = 8
		}
		if L == 1 {
			v1 := c.readSized(addr, size)
			v2 := c.readSized(addr+step, size)
			c.exclValid = true
			c.exclAddr = addr
			c.exclVal = v1
			c.exclVal2 = v2
			c.setX(rt, v1)
			c.setX(rt2, v2)
		} else {
			if c.exclValid && c.exclAddr == addr && c.readSized(addr, size) == c.exclVal && c.readSized(addr+step, size) == c.exclVal2 {
				c.writeSized(addr, size, c.getX(rt))
				c.writeSized(addr+step, size, c.getX(rt2))
				c.setX(rs, 0) // success
			} else {
				c.setX(rs, 1) // retry
			}
			c.exclValid = false
		}
		return nil
	}
	// LDXR / STXR / LDAR / STLR / LDAXR / STLXR
	if L == 1 {
		v := c.readSized(addr, size)
		if o2 == 0 { // LDXR / LDAXR sets exclusive monitor
			c.exclValid = true
			c.exclAddr = addr
			c.exclVal = v
		}
		c.setX(rt, v)
	} else {
		if o2 == 0 { // STXR / STLXR checks exclusive monitor
			if c.exclValid && c.exclAddr == addr && c.readSized(addr, size) == c.exclVal {
				c.writeSized(addr, size, c.getX(rt))
				c.setX(rs, 0) // success
			} else {
				c.setX(rs, 1) // retry
			}
			c.exclValid = false
		} else { // STLR
			c.writeSized(addr, size, c.getX(rt))
		}
	}
	return nil
}

func (c *CPU) execSIMDLoadStore(ins uint32) error {
	q := (ins >> 30) & 1
	isLoad := ((ins >> 22) & 1) != 0
	rn := (ins >> 5) & 31
	rt := ins & 31
	addr := c.getXSP(rn)
	bytes := uint64(8)
	if q == 1 {
		bytes = 16
	}
	// Multiple structures LD1..LD4 / ST1..ST4 (bit 24 == 0)
	if ((ins >> 24) & 1) == 0 {
		opcode := (ins >> 12) & 0xf
		size := (ins >> 10) & 3
		rpt, selem := 0, 0
		switch opcode {
		case 0x0:
			rpt, selem = 1, 4
		case 0x2:
			rpt, selem = 4, 1
		case 0x4:
			rpt, selem = 1, 3
		case 0x6:
			rpt, selem = 3, 1
		case 0x7:
			rpt, selem = 1, 1
		case 0x8:
			rpt, selem = 1, 2
		case 0xa:
			rpt, selem = 2, 1
		default:
			return fmt.Errorf("unhandled SIMD multiple load/store 0x%08x", ins)
		}
		cur := addr
		if selem == 1 {
			for i := 0; i < rpt; i++ {
				r := (rt + uint32(i)) & 31
				if isLoad {
					c.V[r][0] = c.Mem.Read64(cur)
					if q == 1 {
						c.V[r][1] = c.Mem.Read64(cur + 8)
					} else {
						c.V[r][1] = 0
					}
				} else {
					c.Mem.Write64(cur, c.V[r][0])
					if q == 1 {
						c.Mem.Write64(cur+8, c.V[r][1])
					}
				}
				cur += bytes
			}
		} else {
			esize := uint(8 << size)
			ebytes := uint64(1) << size
			elems := uint(bytes*8) / esize
			var mask uint64 = ^uint64(0)
			if esize < 64 {
				mask = (uint64(1) << esize) - 1
			}
			if isLoad {
				var out [4][2]uint64
				for e := uint(0); e < elems; e++ {
					bitOff := e * esize
					for s := 0; s < selem; s++ {
						val := c.readSized(cur, size) & mask
						if bitOff < 64 {
							out[s][0] |= val << bitOff
						} else {
							out[s][1] |= val << (bitOff - 64)
						}
						cur += ebytes
					}
				}
				for s := 0; s < selem; s++ {
					r := (rt + uint32(s)) & 31
					c.V[r][0] = out[s][0]
					c.V[r][1] = out[s][1]
				}
			} else {
				for e := uint(0); e < elems; e++ {
					bitOff := e * esize
					for s := 0; s < selem; s++ {
						r := (rt + uint32(s)) & 31
						var val uint64
						if bitOff < 64 {
							val = (c.V[r][0] >> bitOff) & mask
						} else {
							val = (c.V[r][1] >> (bitOff - 64)) & mask
						}
						c.writeSized(cur, size, val)
						cur += ebytes
					}
				}
			}
		}
		// Post-index if bit 23 == 1
		if ((ins >> 23) & 1) == 1 {
			rm := (ins >> 16) & 31
			if rm == 31 {
				c.setXSP(rn, cur)
			} else {
				c.setXSP(rn, addr+c.getX(rm))
			}
		}
		return nil
	}
	// Single structure LD1..LD4 / ST1..ST4 / LD1R..LD4R (bit 24 == 1)
	if ((ins >> 24) & 1) == 1 {
		rBit := (ins >> 21) & 1
		opcode := (ins >> 13) & 7
		sBit := (ins >> 12) & 1
		size := (ins >> 10) & 3
		selem := int(((opcode&1)<<1)|rBit) + 1
		if opcode == 6 || opcode == 7 { // LD1R..LD4R (load & replicate)
			if !isLoad {
				return fmt.Errorf("unhandled SIMD load/store 0x%08x", ins)
			}
			scale := size
			esize := uint(8 << scale)
			cur := addr
			for i := 0; i < selem; i++ {
				reg := (rt + uint32(i)) & 31
				elem := c.readSized(cur, scale)
				var rep uint64
				for o := uint(0); o < 64; o += esize {
					rep |= elem << o
				}
				c.V[reg][0] = rep
				if q == 1 {
					c.V[reg][1] = rep
				} else {
					c.V[reg][1] = 0
				}
				cur += uint64(1) << scale
			}
			if ((ins >> 23) & 1) == 1 {
				rm := (ins >> 16) & 31
				if rm == 31 {
					c.setXSP(rn, cur)
				} else {
					c.setXSP(rn, addr+c.getX(rm))
				}
			}
			return nil
		}
		var scale uint32
		var idx uint
		switch opcode >> 1 {
		case 0: // 8-bit B
			scale = 0
			idx = uint((q << 3) | (sBit << 2) | size)
		case 1: // 16-bit H
			scale = 1
			idx = uint((q << 2) | (sBit << 1) | (size >> 1))
		case 2: // 32-bit S or 64-bit D
			if (size & 1) == 0 {
				scale = 2
				idx = uint((q << 1) | sBit)
			} else {
				scale = 3
				idx = uint(q)
			}
		default:
			return fmt.Errorf("unhandled SIMD load/store 0x%08x", ins)
		}
		esize := uint(8 << scale)
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		bitOff := idx * esize
		cur := addr
		for i := 0; i < selem; i++ {
			reg := (rt + uint32(i)) & 31
			if isLoad {
				val := c.readSized(cur, scale) & mask
				if bitOff < 64 {
					c.V[reg][0] = (c.V[reg][0] &^ (mask << bitOff)) | (val << bitOff)
				} else {
					bo := bitOff - 64
					c.V[reg][1] = (c.V[reg][1] &^ (mask << bo)) | (val << bo)
				}
			} else {
				var val uint64
				if bitOff < 64 {
					val = (c.V[reg][0] >> bitOff) & mask
				} else {
					val = (c.V[reg][1] >> (bitOff - 64)) & mask
				}
				c.writeSized(cur, scale, val)
			}
			cur += uint64(1) << scale
		}
		if ((ins >> 23) & 1) == 1 {
			rm := (ins >> 16) & 31
			if rm == 31 {
				c.setXSP(rn, cur)
			} else {
				c.setXSP(rn, addr+c.getX(rm))
			}
		}
		return nil
	}
	return fmt.Errorf("unhandled SIMD load/store 0x%08x", ins)
}

func (c *CPU) execDPReg(ins uint32) error {
	sf := (ins >> 31) != 0
	op1 := (ins >> 28) & 1
	op2 := (ins >> 21) & 0xf
	rd := ins & 31
	rn := (ins >> 5) & 31
	rm := (ins >> 16) & 31

	// Logical shifted register: op1=0, op2[3]=0 (0..7)
	if op1 == 0 && (op2&8) == 0 {
		opc := (ins >> 29) & 3
		stype := (ins >> 22) & 3
		N := (ins >> 21) & 1
		imm6 := (ins >> 10) & 0x3f
		a := c.getX(rn)
		b := shiftVal(c.getX(rm), stype, imm6, sf)
		if !sf {
			a = uint64(uint32(a))
			b = uint64(uint32(b))
		}
		if N == 1 {
			b = ^b
			if !sf {
				b = uint64(uint32(b))
			}
		}
		var res uint64
		switch opc {
		case 0:
			res = a & b
		case 1:
			res = a | b
		case 2:
			res = a ^ b
		case 3:
			res = a & b
			if sf {
				c.N = (res >> 63) != 0
			} else {
				c.N = (uint32(res) >> 31) != 0
			}
			c.Z = res == 0
			c.C = false
			c.O = false
		}
		if !sf {
			res = uint64(uint32(res))
		}
		c.setX(rd, res)
		return nil
	}

	// Add/subtract shifted register: op1=0, op2[3]=1, bit21=0
	if op1 == 0 && (op2&9) == 8 {
		isSub := ((ins >> 30) & 1) != 0
		setFlags := ((ins >> 29) & 1) != 0
		stype := (ins >> 22) & 3
		imm6 := (ins >> 10) & 0x3f
		a := c.getX(rn)
		b := shiftVal(c.getX(rm), stype, imm6, sf)
		var res uint64
		if isSub {
			res = c.subWithFlags(a, b, sf, setFlags)
		} else {
			res = c.addWithFlags(a, b, 0, sf, setFlags)
		}
		c.setX(rd, res)
		return nil
	}

	// Add/subtract extended register: op1=0, op2[3]=1, bit21=1
	if op1 == 0 && (op2&9) == 9 {
		isSub := ((ins >> 30) & 1) != 0
		setFlags := ((ins >> 29) & 1) != 0
		opt := (ins >> 13) & 7
		imm3 := (ins >> 10) & 7
		a := c.getXSP(rn)
		b := extendVal(c.getX(rm), opt, imm3, sf)
		var res uint64
		if isSub {
			res = c.subWithFlags(a, b, sf, setFlags)
		} else {
			res = c.addWithFlags(a, b, 0, sf, setFlags)
		}
		if setFlags {
			c.setX(rd, res)
		} else {
			c.setXSP(rd, res)
		}
		return nil
	}

	// op1 == 1: ADC/SBC, CCMP, CSEL, 2-src (DIV/shift), 1-src (CLZ/REV), 3-src (MADD/MSUB)
	if op1 == 1 {
		// Data-processing (3 source): op2[3] == 1
		if (op2 & 8) != 0 {
			op31 := (ins >> 21) & 7
			o0 := (ins >> 15) & 1
			ra := (ins >> 10) & 31
			a := c.getX(rn)
			b := c.getX(rm)
			acc := c.getX(ra)
			var res uint64
			switch op31 {
			case 0: // MADD / MSUB
				if o0 == 0 {
					res = acc + a*b
				} else {
					res = acc - a*b
				}
				if !sf {
					res = uint64(uint32(res))
				}
			case 1: // SMADDL / SMSUBL
				p := int64(int32(a)) * int64(int32(b))
				if o0 == 0 {
					res = uint64(int64(acc) + p)
				} else {
					res = uint64(int64(acc) - p)
				}
			case 2: // SMULH
				hi, _ := bits.Mul64(a, b)
				if int64(a) < 0 {
					hi -= b
				}
				if int64(b) < 0 {
					hi -= a
				}
				res = hi
			case 5: // UMADDL / UMSUBL
				p := uint64(uint32(a)) * uint64(uint32(b))
				if o0 == 0 {
					res = acc + p
				} else {
					res = acc - p
				}
			case 6: // UMULH
				hi, _ := bits.Mul64(a, b)
				res = hi
			default:
				return fmt.Errorf("unhandled 3-src op31=%d", op31)
			}
			c.setX(rd, res)
			return nil
		}

		// Conditional select (CSEL, CSINC, CSINV, CSNEG): op2 == 4 (0100)
		if op2 == 4 {
			cc := (ins >> 12) & 0xf
			op := (ins >> 30) & 1
			op2b := (ins >> 10) & 3
			var res uint64
			if c.cond(cc) {
				res = c.getX(rn)
			} else {
				res = c.getX(rm)
				if op == 1 {
					res = ^res
				}
				if op2b == 1 {
					res++
				}
			}
			if !sf {
				res = uint64(uint32(res))
			}
			c.setX(rd, res)
			return nil
		}

		// Conditional compare (CCMN / CCMP reg or imm): op2 == 2 (0010)
		if op2 == 2 {
			isSub := ((ins >> 30) & 1) != 0
			cc := (ins >> 12) & 0xf
			nzcv := ins & 0xf
			isImm := ((ins >> 11) & 1) != 0
			if c.cond(cc) {
				a := c.getX(rn)
				var b uint64
				if isImm {
					b = uint64(rm)
				} else {
					b = c.getX(rm)
				}
				if isSub {
					c.subWithFlags(a, b, sf, true)
				} else {
					c.addWithFlags(a, b, 0, sf, true)
				}
			} else {
				c.N = (nzcv & 8) != 0
				c.Z = (nzcv & 4) != 0
				c.C = (nzcv & 2) != 0
				c.O = (nzcv & 1) != 0
			}
			return nil
		}

		// Add/sub with carry (ADC/SBC): op2 == 0
		if op2 == 0 {
			isSub := ((ins >> 30) & 1) != 0
			setFlags := ((ins >> 29) & 1) != 0
			carry := uint64(0)
			if c.C {
				carry = 1
			}
			a := c.getX(rn)
			b := c.getX(rm)
			if isSub {
				b = ^b
				if !sf {
					b &= 0xffffffff
				}
			}
			res := c.addWithFlags(a, b, carry, sf, setFlags)
			c.setX(rd, res)
			return nil
		}

		// Data-processing 2-source & 1-source: op2 == 6 (0110)
		if op2 == 6 {
			s := (ins >> 29) & 1
			opc := (ins >> 10) & 0x3f
			if (ins>>30)&1 == 1 && s == 0 { // 1-source
				a := c.getX(rn)
				if !sf {
					a = uint64(uint32(a))
				}
				var res uint64
				switch opc {
				case 0: // RBIT
					if sf {
						res = bits.Reverse64(a)
					} else {
						res = uint64(bits.Reverse32(uint32(a)))
					}
				case 1: // REV16
					res = ((a & 0x00ff00ff00ff00ff) << 8) | ((a & 0xff00ff00ff00ff00) >> 8)
					if !sf {
						res = uint64(uint32(res))
					}
				case 2: // REV32 / REV(32)
					lo := uint64(bits.ReverseBytes32(uint32(a)))
					hi := uint64(bits.ReverseBytes32(uint32(a >> 32)))
					if sf {
						res = lo | (hi << 32)
					} else {
						res = lo
					}
				case 3: // REV (64)
					res = bits.ReverseBytes64(a)
				case 4: // CLZ
					if sf {
						res = uint64(bits.LeadingZeros64(a))
					} else {
						res = uint64(bits.LeadingZeros32(uint32(a)))
					}
				case 5: // CLS
					if sf {
						if int64(a) < 0 {
							a = ^a
						}
						res = uint64(bits.LeadingZeros64(a) - 1)
					} else {
						v32 := uint32(a)
						if int32(v32) < 0 {
							v32 = ^v32
						}
						res = uint64(bits.LeadingZeros32(v32) - 1)
					}
				default:
					return fmt.Errorf("unhandled 1-src opc=%d", opc)
				}
				c.setX(rd, res)
				return nil
			}
			// 2-source (UDIV, SDIV, LSLV, LSRV, ASRV, RORV)
			a := c.getX(rn)
			b := c.getX(rm)
			var res uint64
			switch opc {
			case 2: // UDIV
				if sf {
					if b != 0 {
						res = a / b
					}
				} else {
					if uint32(b) != 0 {
						res = uint64(uint32(a) / uint32(b))
					}
				}
			case 3: // SDIV
				if sf {
					sb := int64(b)
					if sb == 0 {
						res = 0
					} else if int64(a) == math.MinInt64 && sb == -1 {
						res = 1 << 63
					} else {
						res = uint64(int64(a) / sb)
					}
				} else {
					sa, sb := int32(a), int32(b)
					if sb == 0 {
						res = 0
					} else if sa == math.MinInt32 && sb == -1 {
						res = uint64(uint32(sa))
					} else {
						res = uint64(uint32(sa / sb))
					}
				}
			case 8: // LSLV
				if sf {
					res = a << (b & 63)
				} else {
					res = uint64(uint32(a) << (b & 31))
				}
			case 9: // LSRV
				if sf {
					res = a >> (b & 63)
				} else {
					res = uint64(uint32(a) >> (b & 31))
				}
			case 10: // ASRV
				if sf {
					res = uint64(int64(a) >> (b & 63))
				} else {
					res = uint64(uint32(int32(a) >> (b & 31)))
				}
			case 11: // RORV
				if sf {
					res = bits.RotateLeft64(a, -int(b&63))
				} else {
					res = uint64(bits.RotateLeft32(uint32(a), -int(b&31)))
				}
			case 16, 17, 18, 19, 20, 21, 22, 23: // CRC32{,C}{B,H,W,X}
				sz := int(opc & 3)
				if (sz == 3) != sf {
					return fmt.Errorf("unallocated CRC32 sf=%v sz=%d", sf, sz)
				}
				poly := uint32(0xEDB88320)
				if opc >= 20 {
					poly = 0x82F63B78
				}
				res = uint64(crc32Step(uint32(a), b, 1<<sz, poly))
			default:
				return fmt.Errorf("unhandled 2-src opc=%d", opc)
			}
			c.setX(rd, res)
			return nil
		}
	}

	return fmt.Errorf("unhandled DPReg ins=0x%08x (op1=%d op2=%d)", ins, op1, op2)
}

func (c *CPU) execFPSIMD(ins uint32) error {
	rd := ins & 31
	rn := (ins >> 5) & 31
	rm := (ins >> 16) & 31

	// Conversion between FP and fixed-point: (ins & 0x5f200000) == 0x1e000000
	if (ins & 0x5f200000) == 0x1e000000 {
		sf := (ins >> 31) != 0
		ftype := (ins >> 22) & 3
		opcode := (ins >> 16) & 7
		scale := 64 - int((ins>>10)&0x3f)
		switch opcode {
		case 2, 3: // SCVTF / UCVTF fixed-point
			raw := c.getX(rn)
			var f float64
			if opcode == 2 {
				if sf {
					f = math.Ldexp(float64(int64(raw)), -scale)
				} else {
					f = math.Ldexp(float64(int32(raw)), -scale)
				}
			} else {
				if sf {
					f = math.Ldexp(float64(raw), -scale)
				} else {
					f = math.Ldexp(float64(uint32(raw)), -scale)
				}
			}
			if ftype == 1 {
				c.SetD(rd, f)
			} else {
				c.SetS(rd, float32(f))
			}
			return nil
		case 0, 1: // FCVTZS / FCVTZU fixed-point
			var f float64
			if ftype == 1 {
				f = c.GetD(rn)
			} else {
				f = float64(c.GetS(rn))
			}
			f = math.Trunc(math.Ldexp(f, scale))
			if opcode == 0 {
				if sf {
					c.setX(rd, fpSatI64(f))
				} else {
					c.setX(rd, fpSatI32(f))
				}
			} else {
				if sf {
					c.setX(rd, fpSatU64(f))
				} else {
					c.setX(rd, fpSatU32(f))
				}
			}
			return nil
		}
	}

	// Conversion between FP and integer / FMOV GPR<->FP: (ins & 0x5f20fc00) == 0x1e200000
	if (ins & 0x5f200000) == 0x1e200000 {
		sf := (ins >> 31) != 0
		ftype := (ins >> 22) & 3 // 0=S, 1=D
		rmode := (ins >> 19) & 3
		opcode := (ins >> 16) & 7

		// Floating-point data-processing (1-source): bit 21=1, bit 14..10=10000 (0x10)
		if ((ins>>21)&1) == 1 && (ins&0x00007c00) == 0x00004000 && ((ins>>31)&1) == 0 {
			opc := (ins >> 15) & 0x3f
			if ftype == 1 { // double
				v := c.GetD(rn)
				switch opc {
				case 0:
					c.SetD(rd, v) // FMOV
				case 1:
					c.SetD(rd, math.Abs(v))
				case 2:
					c.SetD(rd, -v)
				case 3:
					c.SetD(rd, math.Sqrt(v))
				case 4: // FCVT S<-D
					c.SetS(rd, float32(v))
				case 7: // FCVT H<-D
					c.V[rd][0] = uint64(fp64ToFp16Bits(c.V[rn][0]))
					c.V[rd][1] = 0
				case 8:
					c.SetD(rd, math.RoundToEven(v))
				case 9:
					c.SetD(rd, math.Ceil(v))
				case 10:
					c.SetD(rd, math.Floor(v))
				case 11:
					c.SetD(rd, math.Trunc(v))
				case 12:
					c.SetD(rd, math.Round(v))
				case 14, 15: // FRINTX / FRINTI
					c.SetD(rd, math.RoundToEven(v))
				default:
					return fmt.Errorf("unhandled FP 1-src D opc=%d", opc)
				}
				return nil
			}
			if ftype == 0 { // single
				v := float64(c.GetS(rn))
				switch opc {
				case 0:
					c.SetS(rd, float32(v))
				case 1:
					c.SetS(rd, float32(math.Abs(v)))
				case 2:
					c.SetS(rd, float32(-v))
				case 3:
					c.SetS(rd, float32(math.Sqrt(v)))
				case 5: // FCVT D<-S
					c.SetD(rd, v)
				case 7: // FCVT H<-S
					c.V[rd][0] = uint64(fp32ToFp16Bits(uint32(c.V[rn][0])))
					c.V[rd][1] = 0
				case 8:
					c.SetS(rd, float32(math.RoundToEven(v)))
				case 9:
					c.SetS(rd, float32(math.Ceil(v)))
				case 10:
					c.SetS(rd, float32(math.Floor(v)))
				case 11:
					c.SetS(rd, float32(math.Trunc(v)))
				case 12:
					c.SetS(rd, float32(math.Round(v)))
				case 14, 15: // FRINTX / FRINTI
					c.SetS(rd, float32(math.RoundToEven(v)))
				default:
					return fmt.Errorf("unhandled FP 1-src S opc=%d", opc)
				}
				return nil
			}
			if ftype == 3 {
				h := uint16(c.V[rn][0])
				switch opc {
				case 0:
					c.V[rd][0], c.V[rd][1] = uint64(h), 0
				case 1:
					c.V[rd][0], c.V[rd][1] = uint64(h&0x7fff), 0
				case 2:
					c.V[rd][0], c.V[rd][1] = uint64(h^0x8000), 0
				case 4: // FCVT S<-H
					c.V[rd][0], c.V[rd][1] = uint64(fp16ToFp32Bits(h)), 0
				case 5: // FCVT D<-H
					c.V[rd][0], c.V[rd][1] = fp16ToFp64Bits(h), 0
				default:
					return fmt.Errorf("unhandled FP 1-src H opc=%d", opc)
				}
				return nil
			}
		}
		if (ins & 0xfffffc00) == 0x1e7e0000 { // FJCVTZS Wd, Dn
			val, exact := fjcvtzs(c.V[rn][0])
			c.setX(rd, uint64(val))
			c.N, c.Z, c.C, c.O = false, exact, false, false
			return nil
		}

		// FP Compare: (ins & 0x7f20fc00) == 0x1e202000
		if (ins & 0x7f20fc07) == 0x1e202000 {
			opc2 := (ins >> 3) & 3
			var a, b float64
			if ftype == 1 {
				a = c.GetD(rn)
				if (opc2 & 1) == 0 {
					b = c.GetD(rm)
				}
			} else {
				a = float64(c.GetS(rn))
				if (opc2 & 1) == 0 {
					b = float64(c.GetS(rm))
				}
			}
			if math.IsNaN(a) || math.IsNaN(b) {
				c.N, c.Z, c.C, c.O = false, false, true, true
			} else if a == b {
				c.N, c.Z, c.C, c.O = false, true, true, false
			} else if a < b {
				c.N, c.Z, c.C, c.O = true, false, false, false
			} else {
				c.N, c.Z, c.C, c.O = false, false, true, false
			}
			return nil
		}

		// FP Immediate (FMOV imm8): (ins & 0x7f201fe0) == 0x1e201000
		if (ins & 0x7f201fe0) == 0x1e201000 {
			imm8 := (ins >> 13) & 0xff
			v := decodeFPImm8(imm8)
			if ftype == 1 {
				c.SetD(rd, v)
			} else {
				c.SetS(rd, float32(v))
			}
			return nil
		}

		// FP Conditional Compare (FCCMP / FCCMPE): (ins & 0x7f200c00) == 0x1e200400
		if (ins & 0x7f200c00) == 0x1e200400 {
			cc := (ins >> 12) & 0xf
			nzcv := ins & 0xf
			if c.cond(cc) {
				var a, b float64
				if ftype == 1 {
					a, b = c.GetD(rn), c.GetD(rm)
				} else {
					a, b = float64(c.GetS(rn)), float64(c.GetS(rm))
				}
				if math.IsNaN(a) || math.IsNaN(b) {
					c.N, c.Z, c.C, c.O = false, false, true, true
				} else if a == b {
					c.N, c.Z, c.C, c.O = false, true, true, false
				} else if a < b {
					c.N, c.Z, c.C, c.O = true, false, false, false
				} else {
					c.N, c.Z, c.C, c.O = false, false, true, false
				}
			} else {
				c.N = (nzcv & 8) != 0
				c.Z = (nzcv & 4) != 0
				c.C = (nzcv & 2) != 0
				c.O = (nzcv & 1) != 0
			}
			return nil
		}

		// FP Conditional select (FCSEL): (ins & 0x7f200c00) == 0x1e200c00
		if (ins & 0x7f200c00) == 0x1e200c00 {
			cc := (ins >> 12) & 0xf
			src := rm
			if c.cond(cc) {
				src = rn
			}
			if ftype == 1 {
				c.SetD(rd, c.GetD(src))
			} else {
				c.SetS(rd, c.GetS(src))
			}
			return nil
		}

		// FP 2-source (FMUL, FDIV, FADD, FSUB, FMAX, FMIN, FMAXNM, FMINNM): (ins & 0x7f200c00) == 0x1e200800
		if (ins & 0x7f200c00) == 0x1e200800 {
			opc := (ins >> 12) & 0xf
			var a, b, r float64
			if ftype == 1 {
				a, b = c.GetD(rn), c.GetD(rm)
			} else {
				a, b = float64(c.GetS(rn)), float64(c.GetS(rm))
			}
			switch opc {
			case 0:
				r = a * b
			case 1:
				r = a / b
			case 2:
				r = a + b
			case 3:
				r = a - b
			case 4, 6:
				r = math.Max(a, b)
			case 5, 7:
				r = math.Min(a, b)
			case 8:
				r = -(a * b)
			default:
				return fmt.Errorf("unhandled FP 2-src opc=%d", opc)
			}
			if ftype == 1 {
				c.SetD(rd, r)
			} else {
				c.SetS(rd, float32(r))
			}
			return nil
		}

		// FP <-> Integer conversion & FMOV GPR<->FP: (ins & 0x5f20fc00) == 0x1e200000
		if (ins & 0x5f20fc00) == 0x1e200000 {
			// FMOV Xd, Vn.D[1] (0x9eae0000) and FMOV Vd.D[1], Xn (0x9eaf0000): sf=1, ftype=2, rmode=1, opcode=6/7
			if ftype == 2 {
				if sf && rmode == 1 && opcode == 6 {
					c.setX(rd, c.V[rn][1])
					return nil
				}
				if sf && rmode == 1 && opcode == 7 {
					c.V[rd][1] = c.getX(rn)
					return nil
				}
				return fmt.Errorf("unhandled FP<->Int ftype=2 ins=0x%08x", ins)
			}
			switch opcode {
			case 0, 1: // FCVTNS/FCVTPS/FCVTMS/FCVTZS (signed=0, unsigned=1)
				var f float64
				if ftype == 1 {
					f = c.GetD(rn)
				} else if ftype == 0 {
					f = float64(c.GetS(rn))
				} else {
					f = math.Float64frombits(fp16ToFp64Bits(uint16(c.V[rn][0])))
				}
				switch rmode {
				case 0:
					f = math.RoundToEven(f)
				case 1:
					f = math.Ceil(f)
				case 2:
					f = math.Floor(f)
				case 3:
					f = math.Trunc(f)
				}
				if opcode == 0 {
					if sf {
						c.setX(rd, fpSatI64(f))
					} else {
						c.setX(rd, fpSatI32(f))
					}
				} else {
					if sf {
						c.setX(rd, fpSatU64(f))
					} else {
						c.setX(rd, fpSatU32(f))
					}
				}
				return nil
			case 4, 5: // FCVTAS (4) / FCVTAU (5) - round ties away from zero
				if rmode != 0 {
					return fmt.Errorf("unhandled FP<->Int opcode=%d rmode=%d", opcode, rmode)
				}
				var f float64
				if ftype == 1 {
					f = c.GetD(rn)
				} else {
					f = float64(c.GetS(rn))
				}
				f = math.Round(f)
				if opcode == 4 {
					if sf {
						if math.IsNaN(f) {
							c.setX(rd, 0)
						} else if f >= 9223372036854775808.0 {
							c.setX(rd, 0x7fffffffffffffff)
						} else if f <= -9223372036854775808.0 {
							c.setX(rd, 0x8000000000000000)
						} else {
							c.setX(rd, uint64(int64(f)))
						}
					} else {
						if math.IsNaN(f) {
							c.setX(rd, 0)
						} else if f >= 2147483647.0 {
							c.setX(rd, 0x7fffffff)
						} else if f <= -2147483648.0 {
							c.setX(rd, 0x80000000)
						} else {
							c.setX(rd, uint64(uint32(int32(f))))
						}
					}
				} else {
					if sf {
						if math.IsNaN(f) || f <= 0 {
							c.setX(rd, 0)
						} else if f >= 18446744073709551616.0 {
							c.setX(rd, 0xffffffffffffffff)
						} else {
							c.setX(rd, uint64(f))
						}
					} else {
						if math.IsNaN(f) || f <= 0 {
							c.setX(rd, 0)
						} else if f >= 4294967295.0 {
							c.setX(rd, 0xffffffff)
						} else {
							c.setX(rd, uint64(uint32(f)))
						}
					}
				}
				return nil
			case 2, 3: // SCVTF (2) / UCVTF (3)
				raw := c.getX(rn)
				var f float64
				if opcode == 2 {
					if sf {
						f = float64(int64(raw))
					} else {
						f = float64(int32(raw))
					}
				} else {
					if sf {
						f = float64(raw)
					} else {
						f = float64(uint32(raw))
					}
				}
				if ftype == 1 {
					c.SetD(rd, f)
				} else {
					c.SetS(rd, float32(f))
				}
				return nil
			case 6: // FMOV GPR <- FP
				if rmode != 0 {
					return fmt.Errorf("unallocated FMOV rmode=%d", rmode)
				}
				if ftype == 1 {
					c.setX(rd, c.V[rn][0])
				} else if ftype == 0 {
					c.setX(rd, uint64(uint32(c.V[rn][0])))
				} else {
					c.setX(rd, uint64(uint16(c.V[rn][0])))
				}
				return nil
			case 7: // FMOV FP <- GPR
				if rmode != 0 {
					return fmt.Errorf("unallocated FMOV rmode=%d", rmode)
				}
				if ftype == 1 {
					c.V[rd][0] = c.getX(rn)
					c.V[rd][1] = 0
				} else if ftype == 0 {
					c.V[rd][0] = uint64(uint32(c.getX(rn)))
					c.V[rd][1] = 0
				} else {
					c.V[rd][0] = uint64(uint16(c.getX(rn)))
					c.V[rd][1] = 0
				}
				return nil
			}
		}
	}

	// FP 3-source (FMADD/FMSUB/FNMADD/FNMSUB): (ins & 0x7f000000) == 0x1f000000
	if (ins & 0x7f000000) == 0x1f000000 {
		ftype := (ins >> 22) & 3
		o1 := (ins >> 21) & 1
		o0 := (ins >> 15) & 1
		ra := (ins >> 10) & 31
		var a, b, acc float64
		if ftype == 1 {
			a, b, acc = c.GetD(rn), c.GetD(rm), c.GetD(ra)
		} else {
			a, b, acc = float64(c.GetS(rn)), float64(c.GetS(rm)), float64(c.GetS(ra))
		}
		var r float64
		if o0 == 0 {
			r = acc + a*b
		} else {
			r = acc - a*b
		}
		if o1 == 1 {
			r = -r
		}
		if ftype == 1 {
			c.SetD(rd, r)
		} else {
			c.SetS(rd, float32(r))
		}
		return nil
	}

	// Advanced SIMD scalar FCVTN{S,U} / FCVTP{S,U} / FCVTM{S,U} / FCVTZ{S,U} / FCVTA{S,U}
	if (ins&0x5f3ffc00) == 0x5e21a800 || (ins&0x5f3ffc00) == 0x5e21b800 || (ins&0x5fbffc00) == 0x5e21c800 {
		u := (ins >> 29) & 1
		sz := (ins >> 22) & 1
		hi := (ins >> 23) & 1
		op := (ins >> 12) & 0x1f
		var f float64
		if sz == 1 {
			f = c.GetD(rn)
		} else {
			f = float64(c.GetS(rn))
		}
		switch {
		case op == 0x1a && hi == 0:
			f = math.RoundToEven(f)
		case op == 0x1a && hi == 1:
			f = math.Ceil(f)
		case op == 0x1b && hi == 0:
			f = math.Floor(f)
		case op == 0x1b && hi == 1:
			f = math.Trunc(f)
		case op == 0x1c && hi == 0:
			f = math.Round(f)
		}
		if sz == 1 {
			if u == 0 {
				c.V[rd][0] = fpSatI64(f)
			} else {
				c.V[rd][0] = fpSatU64(f)
			}
		} else {
			if u == 0 {
				c.V[rd][0] = fpSatI32(f)
			} else {
				c.V[rd][0] = fpSatU32(f)
			}
		}
		c.V[rd][1] = 0
		return nil
	}

	// Advanced SIMD modified immediate (MOVI / MVNI / ORR imm / BIC imm / FMOV vector imm): immh == 0
	if (ins & 0x9ff80c00) == 0x0f000400 {
		q := (ins >> 30) & 1
		op := (ins >> 29) & 1
		cmode := (ins >> 12) & 0xf
		abc := uint64((ins >> 16) & 7)
		defgh := uint64((ins >> 5) & 0x1f)
		imm8 := (abc << 5) | defgh

		// Compute 64-bit replicated immediate pattern
		var val uint64
		kind := "mov" // "mov", "mvn", "orr", "bic"
		switch {
		case (cmode & 0x9) == 0x0: // 0xx0: 32-bit shifted left by (cmode>>1)*8
			sh := uint((cmode >> 1) * 8)
			w := (imm8 << sh) & 0xffffffff
			val = w | (w << 32)
			if op == 1 {
				kind = "mvn"
			}
		case (cmode & 0x9) == 0x1: // 0xx1: 32-bit ORR (op=0) or BIC (op=1)
			sh := uint((cmode >> 1) * 8)
			w := (imm8 << sh) & 0xffffffff
			val = w | (w << 32)
			if op == 0 {
				kind = "orr"
			} else {
				kind = "bic"
			}
		case (cmode & 0xd) == 0x8: // 10x0: 16-bit shifted left by ((cmode>>1)&1)*8
			sh := uint(((cmode >> 1) & 1) * 8)
			h := (imm8 << sh) & 0xffff
			val = h | (h << 16) | (h << 32) | (h << 48)
			if op == 1 {
				kind = "mvn"
			}
		case (cmode & 0xd) == 0x9: // 10x1: 16-bit ORR (op=0) or BIC (op=1)
			sh := uint(((cmode >> 1) & 1) * 8)
			h := (imm8 << sh) & 0xffff
			val = h | (h << 16) | (h << 32) | (h << 48)
			if op == 0 {
				kind = "orr"
			} else {
				kind = "bic"
			}
		case (cmode & 0xe) == 0xc: // 110x: 32-bit shifting ones
			sh := uint(((cmode & 1) + 1) * 8)
			w := ((imm8 << sh) | ((uint64(1) << sh) - 1)) & 0xffffffff
			val = w | (w << 32)
			if op == 1 {
				kind = "mvn"
			}
		case cmode == 0xe && op == 0: // 8-bit replicated
			for i := 0; i < 8; i++ {
				val |= imm8 << (i * 8)
			}
		case cmode == 0xe && op == 1: // 64-bit bitmask
			for i := 0; i < 8; i++ {
				if (imm8>>i)&1 != 0 {
					val |= uint64(0xff) << (i * 8)
				}
			}
		case cmode == 0xf: // FMOV vector
			if op == 0 {
				f := float32(decodeFPImm8(uint32(imm8)))
				w := uint64(math.Float32bits(f))
				val = w | (w << 32)
			} else {
				val = math.Float64bits(decodeFPImm8(uint32(imm8)))
			}
		}
		applyModImm := func(cur uint64) uint64 {
			switch kind {
			case "mvn":
				return ^val
			case "orr":
				return cur | val
			case "bic":
				return cur &^ val
			default:
				return val
			}
		}
		c.V[rd][0] = applyModImm(c.V[rd][0])
		if q == 1 {
			c.V[rd][1] = applyModImm(c.V[rd][1])
		} else {
			c.V[rd][1] = 0
		}
		return nil
	}
	// Advanced SIMD shift by immediate (vector: bit28=0, scalar: bit30=1, bit28=1).
	// Per ARMv8-A, scalar SHL/SSHR/USHR/SRSHR/URSHR/SSRA/USRA/SRSRA/URSRA/SLI/SRI
	// operate on 64-bit Dd/Dn (immh=1xxx) and zero-extend the result to 128 bits (V[rd][1]=0).
	if (((ins & 0x9f800400) == 0x0f000400) || ((ins & 0xdf800400) == 0x5f000400)) && ((ins>>19)&0xf) != 0 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		immh := (ins >> 19) & 0xf
		immb := (ins >> 16) & 7
		opcode := (ins >> 11) & 0x1f
		imm7 := (immh << 3) | immb
		scalar := (ins>>28)&1 == 1

		var esize uint
		switch {
		case (immh & 8) != 0:
			esize = 64
		case (immh & 4) != 0:
			esize = 32
		case (immh & 2) != 0:
			esize = 16
		default:
			esize = 8
		}
		lsh := uint(imm7) - esize
		rsh := 2*esize - uint(imm7)

		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		signExt := func(v uint64) int64 {
			sh := 64 - esize
			return int64(v<<sh) >> sh
		}

		if !scalar && opcode == 0x14 && esize < 64 { // SSHLL(2) (u=0) / USHLL(2) (u=1)
			srcWord := c.V[rn][0]
			if q == 1 {
				srcWord = c.V[rn][1]
			}
			dstEsize := esize * 2
			var dstMask uint64 = ^uint64(0)
			if dstEsize < 64 {
				dstMask = (uint64(1) << dstEsize) - 1
			}
			lanes := uint(64) / esize
			var out [2]uint64
			for l := uint(0); l < lanes; l++ {
				elem := (srcWord >> (l * esize)) & mask
				var wide uint64
				if u == 0 {
					wide = uint64(signExt(elem)) & dstMask
				} else {
					wide = elem
				}
				wide = (wide << lsh) & dstMask
				bitPos := l * dstEsize
				if bitPos < 64 {
					out[0] |= wide << bitPos
				} else {
					out[1] |= wide << (bitPos - 64)
				}
			}
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
		if !scalar && opcode == 0x10 && u == 0 && esize < 64 { // SHRN(2)
			srcEsize := esize * 2
			var srcMask uint64 = ^uint64(0)
			if srcEsize < 64 {
				srcMask = (uint64(1) << srcEsize) - 1
			}
			lanes := uint(64) / esize
			var packed uint64
			for l := uint(0); l < lanes; l++ {
				bitPos := l * srcEsize
				var elem uint64
				if bitPos < 64 {
					elem = (c.V[rn][0] >> bitPos) & srcMask
				} else {
					elem = (c.V[rn][1] >> (bitPos - 64)) & srcMask
				}
				narrow := (elem >> rsh) & mask
				packed |= narrow << (l * esize)
			}
			if q == 0 {
				c.V[rd][0] = packed
				c.V[rd][1] = 0
			} else {
				c.V[rd][1] = packed
			}
			return nil
		}
		if (!scalar || esize == 64) && (opcode == 0x00 || opcode == 0x02 || opcode == 0x04 || opcode == 0x06 || opcode == 0x0a || (opcode == 0x08 && u == 1)) {
			words := 1
			if q == 1 && !scalar {
				words = 2
			}
			lanes := uint(64) / esize
			var out [2]uint64
			shrElem := func(a uint64, round bool) uint64 {
				var rndBit uint64
				if round && rsh > 0 && rsh <= esize {
					rndBit = (a >> (rsh - 1)) & 1
				}
				if u == 0 {
					sa := signExt(a)
					var shifted int64
					if rsh >= esize {
						if sa < 0 {
							shifted = -1
						}
					} else {
						shifted = sa >> rsh
					}
					return uint64(shifted+int64(rndBit)) & mask
				}
				var shifted uint64
				if rsh < esize {
					shifted = a >> rsh
				}
				return (shifted + rndBit) & mask
			}
			for w := 0; w < words; w++ {
				var res uint64
				for l := uint(0); l < lanes; l++ {
					sh := l * esize
					a := (c.V[rn][w] >> sh) & mask
					d := (c.V[rd][w] >> sh) & mask
					var r uint64
					switch opcode {
					case 0x00: // SSHR (u=0) / USHR (u=1)
						r = shrElem(a, false)
					case 0x02: // SSRA (u=0) / USRA (u=1)
						r = (d + shrElem(a, false)) & mask
					case 0x04: // SRSHR (u=0) / URSHR (u=1)
						r = shrElem(a, true)
					case 0x06: // SRSRA (u=0) / URSRA (u=1)
						r = (d + shrElem(a, true)) & mask
					case 0x0a: // SHL (u=0) / SLI (u=1)
						if u == 0 {
							r = (a << lsh) & mask
						} else {
							loMask := (uint64(1) << lsh) - 1
							r = ((a << lsh) | (d & loMask)) & mask
						}
					case 0x08: // SRI (u=1)
						hiKeep := mask &^ ((uint64(1) << (esize - rsh)) - 1)
						r = ((a >> rsh) | (d & hiKeep)) & mask
					}
					res |= (r & mask) << sh
				}
				out[w] = res
			}
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
	}
	// DUP Vd, Rn (0x0e000c00) / INS Vd[idx], Rn (0x4e001c00) / UMOV Rd, Vn[idx] (0x0e003c00)
	if (ins & 0x9fe0fc00) == 0x0e000c00 { // DUP general
		q := (ins >> 30) & 1
		imm5 := (ins >> 16) & 0x1f
		tz := bits.TrailingZeros32(imm5)
		if tz > 3 || (q == 0 && tz == 3) {
			return fmt.Errorf("unallocated DUP imm5=%d", imm5)
		}
		v := c.getX(rn)
		var out uint64
		switch tz {
		case 0: // B
			b := v & 0xff
			for i := 0; i < 8; i++ {
				out |= b << (i * 8)
			}
		case 1: // H
			h := v & 0xffff
			for i := 0; i < 4; i++ {
				out |= h << (i * 16)
			}
		case 2: // S
			s := v & 0xffffffff
			out = s | (s << 32)
		default: // D
			out = v
		}
		c.V[rd][0] = out
		if q == 1 {
			c.V[rd][1] = out
		} else {
			c.V[rd][1] = 0
		}
		return nil
	}
	if (ins & 0xbfe0fc00) == 0x0e002c00 { // SMOV Rd, Vn.Ts[idx]
		q := (ins >> 30) & 1
		imm5 := (ins >> 16) & 0x1f
		tz := bits.TrailingZeros32(imm5)
		if tz > 2 || (q == 0 && tz == 2) {
			return fmt.Errorf("unallocated SMOV imm5=%d q=%d", imm5, q)
		}
		idx := imm5 >> (tz + 1)
		esize := uint(8 << tz)
		bitOff := uint(idx) * esize
		var word uint64
		if bitOff < 64 {
			word = c.V[rn][0] >> bitOff
		} else {
			word = c.V[rn][1] >> (bitOff - 64)
		}
		sval := int64(word<<(64-esize)) >> (64 - esize)
		if q == 1 {
			c.setX(rd, uint64(sval))
		} else {
			c.setX(rd, uint64(uint32(sval)))
		}
		return nil
	}
	if (ins & 0xbfe0fc00) == 0x0e003c00 { // UMOV / MOV (from element)
		imm5 := (ins >> 16) & 0x1f
		tz := bits.TrailingZeros32(imm5)
		if tz > 3 {
			return fmt.Errorf("unallocated UMOV imm5=%d", imm5)
		}
		idx := imm5 >> (tz + 1)
		bitOff := idx * (8 << tz)
		var word uint64
		if bitOff < 64 {
			word = c.V[rn][0] >> bitOff
		} else {
			word = c.V[rn][1] >> (bitOff - 64)
		}
		if tz < 3 {
			word &= (uint64(1) << (8 << tz)) - 1
		}
		c.setX(rd, word)
		return nil
	}
	if (ins & 0xffe0fc00) == 0x4e001c00 { // INS (general)
		imm5 := (ins >> 16) & 0x1f
		tz := bits.TrailingZeros32(imm5)
		if tz > 3 {
			return fmt.Errorf("unallocated INS imm5=%d", imm5)
		}
		idx := imm5 >> (tz + 1)
		esize := uint(8 << tz)
		bitOff := uint(idx) * esize
		v := c.getX(rn)
		var mask uint64
		if esize == 64 {
			mask = ^uint64(0)
		} else {
			mask = (uint64(1) << esize) - 1
		}
		if bitOff < 64 {
			c.V[rd][0] = (c.V[rd][0] &^ (mask << bitOff)) | ((v & mask) << bitOff)
		} else {
			bo := bitOff - 64
			c.V[rd][1] = (c.V[rd][1] &^ (mask << bo)) | ((v & mask) << bo)
		}
		return nil
	}
	// INS (element): 0110 1110 000 imm5(5) 0 imm4(4) 1 Rn Rd (must precede DUP!)
	if (ins & 0xffe08400) == 0x6e000400 {
		imm5 := (ins >> 16) & 0x1f
		imm4 := (ins >> 11) & 0xf
		tz := bits.TrailingZeros32(imm5)
		if tz > 3 {
			return fmt.Errorf("unallocated INS elem imm5=%d", imm5)
		}
		dstIdx := imm5 >> (tz + 1)
		srcIdx := imm4 >> tz
		esize := uint(8 << tz)
		srcBit := uint(srcIdx) * esize
		dstBit := uint(dstIdx) * esize
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		var elem uint64
		if srcBit < 64 {
			elem = (c.V[rn][0] >> srcBit) & mask
		} else {
			elem = (c.V[rn][1] >> (srcBit - 64)) & mask
		}
		if dstBit < 64 {
			c.V[rd][0] = (c.V[rd][0] &^ (mask << dstBit)) | (elem << dstBit)
		} else {
			bo := dstBit - 64
			c.V[rd][1] = (c.V[rd][1] &^ (mask << bo)) | (elem << bo)
		}
		return nil
	}
	// DUP (scalar): 0101 1110 000 imm5(5) 000001 Rn Rd (e.g. MOV Dd, Vn.D[idx])
	if (ins & 0xffe0fc00) == 0x5e000400 {
		imm5 := (ins >> 16) & 0x1f
		tz := bits.TrailingZeros32(imm5)
		if tz > 3 {
			return fmt.Errorf("unallocated DUP scalar imm5=%d", imm5)
		}
		idx := imm5 >> (tz + 1)
		esize := uint(8 << tz)
		bitOff := uint(idx) * esize
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		var elem uint64
		if bitOff < 64 {
			elem = (c.V[rn][0] >> bitOff) & mask
		} else {
			elem = (c.V[rn][1] >> (bitOff - 64)) & mask
		}
		c.V[rd][0] = elem
		c.V[rd][1] = 0
		return nil
	}
	// DUP element (0x0e000400 / 0x4e000400, bit 29 == 0)
	if (ins & 0xbfe0fc00) == 0x0e000400 {
		q := (ins >> 30) & 1
		imm5 := (ins >> 16) & 0x1f
		tz := bits.TrailingZeros32(imm5)
		if tz > 3 || (q == 0 && tz == 3) {
			return fmt.Errorf("unallocated DUP elem imm5=%d", imm5)
		}
		idx := imm5 >> (tz + 1)
		bitOff := uint(idx) * uint(8<<tz)
		var elem uint64
		if bitOff < 64 {
			elem = c.V[rn][0] >> bitOff
		} else {
			elem = c.V[rn][1] >> (bitOff - 64)
		}
		esize := uint(8 << tz)
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		elem &= mask
		var out uint64
		for o := uint(0); o < 64; o += esize {
			out |= elem << o
		}
		c.V[rd][0] = out
		if q == 1 {
			c.V[rd][1] = out
		} else {
			c.V[rd][1] = 0
		}
		return nil
	}

	// Advanced SIMD table lookup: TBL / TBX (0 Q 001110 000 Rm 0 len op 00 Rn Rd)
	// Note: bit 29 is 0 for TBL/TBX? Wait: 0x0e000000 (bit 29=0) vs 0x6e004001 (bit 29=1 -> bit 30=1, bit 29=1 -> 0110 1110!)
	// Actually: 0 Q 001110000 Rm 0 len op 00 Rn Rd -> TBL is 0x0e000000; 0x6e004001 has bit30=1, bit29=1 -> UZP/TRN/ZIP or EXT!
	// Wait: let's check exact encoding of 0x6e004001:
	// 0110 1110 0000 0000 0100 0000 0000 0001
	// bit31=0, Q=1, U=1, 01110, size=00, 0, Rm=00000, 010000, Rn=00000, Rd=00001 -> PMULL / EXT / RBIT / REV?
	// Let's decode: bits 23:22=00, bit21=0, bits 15:10=010000 -> Advanced SIMD permute: UZP1/TRN1/ZIP1/UZP2/TRN2/ZIP2 or EXT (0x2e000000) or TBL (0x0e000000)!
	// WAIT: 0 Q 1 01110 op2(2) 0 Rm(5) 0 imm4(4) 0 Rn(5) Rd(5) -> EXT has bits 31:24 = 0x2e/0x6e, bits 23:21 = 000, bits 15:11 = imm4<<1 | 0, bit10=0!
	// YES! 0x6e004001 = 0110 1110 000 00000 0 1000 0 00000 00001 -> EXT V1.16B, V0.16B, V0.16B, #8 !!
	if (ins & 0xbfe08400) == 0x2e000000 { // EXT Vd, Vn, Vm, #imm4
		q := (ins >> 30) & 1
		imm4 := int((ins >> 11) & 0xf)
		var buf [32]byte
		if q == 0 {
			for i := 0; i < 8; i++ {
				buf[i] = byte(c.V[rn][0] >> (i * 8))
				buf[8+i] = byte(c.V[rm][0] >> (i * 8))
			}
			var lo uint64
			for i := 0; i < 8; i++ {
				lo |= uint64(buf[(imm4&7)+i]) << (i * 8)
			}
			c.V[rd][0] = lo
			c.V[rd][1] = 0
		} else {
			for i := 0; i < 8; i++ {
				buf[i] = byte(c.V[rn][0] >> (i * 8))
				buf[8+i] = byte(c.V[rn][1] >> (i * 8))
				buf[16+i] = byte(c.V[rm][0] >> (i * 8))
				buf[24+i] = byte(c.V[rm][1] >> (i * 8))
			}
			var lo, hi uint64
			for i := 0; i < 8; i++ {
				lo |= uint64(buf[imm4+i]) << (i * 8)
				hi |= uint64(buf[imm4+8+i]) << (i * 8)
			}
			c.V[rd][0] = lo
			c.V[rd][1] = hi
		}
		return nil
	}
	if (ins & 0xbfe09c00) == 0x0e000000 { // TBL / TBX
		q := (ins >> 30) & 1
		nregs := int((ins>>13)&3) + 1
		isTbx := ((ins >> 12) & 1) != 0
		var table [64]byte
		for r := 0; r < nregs; r++ {
			reg := (rn + uint32(r)) & 31
			for i := 0; i < 8; i++ {
				table[r*16+i] = byte(c.V[reg][0] >> (i * 8))
				table[r*16+8+i] = byte(c.V[reg][1] >> (i * 8))
			}
		}
		limit := nregs * 16
		bytesOut := 8
		if q == 1 {
			bytesOut = 16
		}
		var out [16]byte
		if isTbx {
			for i := 0; i < 8; i++ {
				out[i] = byte(c.V[rd][0] >> (i * 8))
				out[8+i] = byte(c.V[rd][1] >> (i * 8))
			}
		}
		for i := 0; i < bytesOut; i++ {
			var idx int
			if i < 8 {
				idx = int(byte(c.V[rm][0] >> (i * 8)))
			} else {
				idx = int(byte(c.V[rm][1] >> ((i - 8) * 8)))
			}
			if idx < limit {
				out[i] = table[idx]
			}
		}
		var lo, hi uint64
		for i := 0; i < 8; i++ {
			lo |= uint64(out[i]) << (i * 8)
			hi |= uint64(out[8+i]) << (i * 8)
		}
		c.V[rd][0] = lo
		if q == 1 {
			c.V[rd][1] = hi
		} else {
			c.V[rd][1] = 0
		}
		return nil
	}

	// ADDP Dd, Vn.2D (scalar pairtransfer_app add): 0101 1110 1111 0001 1011 10 Rn Rd
	if (ins & 0xfffffc00) == 0x5ef1b800 {
		c.V[rd][0] = c.V[rn][0] + c.V[rn][1]
		c.V[rd][1] = 0
		return nil
	}

	// Advanced SIMD across lanes (SMAXV/UMAXV/SMINV/UMINV/ADDV): (ins & 0x9f3e0c00) == 0x0e300800
	if (ins & 0x9f3e0c00) == 0x0e300800 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		op := (ins >> 12) & 0x1f
		esize := uint(8 << size)
		lanesPerWord := uint(64) / esize
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		signExt := func(v uint64) int64 {
			sh := 64 - esize
			return int64(v<<sh) >> sh
		}
		words := 1
		if q == 1 {
			words = 2
		}
		var vals []uint64
		for w := 0; w < words; w++ {
			for l := uint(0); l < lanesPerWord; l++ {
				vals = append(vals, (c.V[rn][w]>>(l*esize))&mask)
			}
		}
		matched := true
		var acc uint64
		outMask := mask
		switch {
		case op == 0x03 && u == 1: // UADDLV (widening unsigned add across lanes)
			for _, v := range vals {
				acc += v
			}
			if esize*2 < 64 {
				outMask = (uint64(1) << (esize * 2)) - 1
			} else {
				outMask = ^uint64(0)
			}
		case op == 0x03 && u == 0: // SADDLV (widening signed add across lanes)
			var sacc int64
			for _, v := range vals {
				sacc += signExt(v)
			}
			acc = uint64(sacc)
			if esize*2 < 64 {
				outMask = (uint64(1) << (esize * 2)) - 1
			} else {
				outMask = ^uint64(0)
			}
		case op == 0x0a && u == 1: // UMAXV
			acc = vals[0]
			for _, v := range vals[1:] {
				if v > acc {
					acc = v
				}
			}
		case op == 0x0a && u == 0: // SMAXV
			sacc := signExt(vals[0])
			for _, v := range vals[1:] {
				if sv := signExt(v); sv > sacc {
					sacc = sv
				}
			}
			acc = uint64(sacc) & mask
		case op == 0x1a && u == 1: // UMINV
			acc = vals[0]
			for _, v := range vals[1:] {
				if v < acc {
					acc = v
				}
			}
		case op == 0x1a && u == 0: // SMINV
			sacc := signExt(vals[0])
			for _, v := range vals[1:] {
				if sv := signExt(v); sv < sacc {
					sacc = sv
				}
			}
			acc = uint64(sacc) & mask
		case op == 0x1b && u == 0: // ADDV
			for _, v := range vals {
				acc = (acc + v) & mask
			}
		case (op == 0x0c || op == 0x0f) && u == 1 && q == 1 && (size == 0 || size == 2): // FMAXNMV / FMINNMV / FMAXV / FMINV (.4S)
			var fvals [4]float32
			fvals[0] = math.Float32frombits(uint32(c.V[rn][0]))
			fvals[1] = math.Float32frombits(uint32(c.V[rn][0] >> 32))
			fvals[2] = math.Float32frombits(uint32(c.V[rn][1]))
			fvals[3] = math.Float32frombits(uint32(c.V[rn][1] >> 32))
			isMin := size == 2
			ignoreNaN := op == 0x0c
			res := fvals[0]
			for i := 1; i < 4; i++ {
				fv := fvals[i]
				if ignoreNaN {
					if math.IsNaN(float64(res)) {
						res = fv
						continue
					}
					if math.IsNaN(float64(fv)) {
						continue
					}
				} else if math.IsNaN(float64(res)) || math.IsNaN(float64(fv)) {
					res = float32(math.NaN())
					break
				}
				if isMin {
					if fv < res || (fv == 0 && res == 0 && math.Signbit(float64(fv))) {
						res = fv
					}
				} else {
					if fv > res || (fv == 0 && res == 0 && !math.Signbit(float64(fv))) {
						res = fv
					}
				}
			}
			c.V[rd][0] = uint64(math.Float32bits(res))
			c.V[rd][1] = 0
			return nil
		default:
			matched = false
		}
		if matched {
			c.V[rd][0] = acc & outMask
			c.V[rd][1] = 0
			return nil
		}
	}

	// Advanced SIMD two-register miscellaneous (CMGT/CMGE/CMEQ/CMLE/CMLT #0, NOT, CNT, ABS, NEG, REV, RBIT, CLZ)
	if (ins & 0x9f3e0c00) == 0x0e200800 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		op := (ins >> 12) & 0x1f
		// Narrowing extract: XTN/XTN2 (u=0,op=0x12), SQXTUN/SQXTUN2 (u=1,op=0x12), SQXTN/SQXTN2 (u=0,op=0x14), UQXTN/UQXTN2 (u=1,op=0x14)
		if (op == 0x12 || op == 0x14) && size <= 2 {
			dstBits := uint(8 << size)
			srcBits := dstBits * 2
			lanes := uint(64) / dstBits // 8, 4, or 2 lanes -> always produces 64 bits
			dstMask := (uint64(1) << dstBits) - 1
			var srcMask uint64 = ^uint64(0)
			if srcBits < 64 {
				srcMask = (uint64(1) << srcBits) - 1
			}
			minS := -(int64(1) << (dstBits - 1))
			maxS := (int64(1) << (dstBits - 1)) - 1
			var out uint64
			for l := uint(0); l < lanes; l++ {
				bitOff := l * srcBits
				w := bitOff / 64
				inOff := bitOff % 64
				raw := (c.V[rn][w] >> inOff) & srcMask
				var v uint64
				switch {
				case op == 0x12 && u == 0: // XTN / XTN2
					v = raw & dstMask
				case op == 0x12 && u == 1: // SQXTUN / SQXTUN2 (signed -> unsigned sat)
					sv := int64(raw<<(64-srcBits)) >> (64 - srcBits)
					if sv < 0 {
						v = 0
					} else if uint64(sv) > dstMask {
						v = dstMask
					} else {
						v = uint64(sv)
					}
				case op == 0x14 && u == 0: // SQXTN / SQXTN2 (signed -> signed sat)
					sv := int64(raw<<(64-srcBits)) >> (64 - srcBits)
					if sv < minS {
						sv = minS
					} else if sv > maxS {
						sv = maxS
					}
					v = uint64(sv) & dstMask
				case op == 0x14 && u == 1: // UQXTN / UQXTN2 (unsigned -> unsigned sat)
					if raw > dstMask {
						v = dstMask
					} else {
						v = raw
					}
				}
				out |= (v & dstMask) << (l * dstBits)
			}
			if q == 1 {
				c.V[rd][1] = out
			} else {
				c.V[rd][0] = out
				c.V[rd][1] = 0
			}
			return nil
		}
		if op == 0x13 && u == 1 && size <= 2 { // SHLL / SHLL2
			src := c.V[rn][q]
			esize := uint(8 << size)
			dstEsize := esize * 2
			laneCnt := uint(64) / esize
			mask := (uint64(1) << esize) - 1
			var lo, hi uint64
			for l := uint(0); l < laneCnt; l++ {
				v := ((src >> (l * esize)) & mask) << esize
				bp := l * dstEsize
				if bp < 64 {
					lo |= v << bp
				} else {
					hi |= v << (bp - 64)
				}
			}
			c.V[rd] = [2]uint64{lo, hi}
			return nil
		}
		if op == 0x16 && size <= 1 { // FCVTN / FCVTN2 & FCVTXN / FCVTXN2
			if u == 0 && size == 0 {
				var packed uint64
				for i := uint(0); i < 4; i++ {
					w := c.V[rn][i/2]
					s := uint32(w >> ((i % 2) * 32))
					packed |= uint64(fp32ToFp16Bits(s)) << (i * 16)
				}
				if q == 1 {
					c.V[rd][1] = packed
				} else {
					c.V[rd][0], c.V[rd][1] = packed, 0
				}
				return nil
			}
			if size == 1 {
				var f0, f1 uint32
				if u == 1 {
					f0 = fp64ToFp32RoundOddBits(c.V[rn][0])
					f1 = fp64ToFp32RoundOddBits(c.V[rn][1])
				} else {
					f0 = math.Float32bits(float32(math.Float64frombits(c.V[rn][0])))
					f1 = math.Float32bits(float32(math.Float64frombits(c.V[rn][1])))
				}
				packed := uint64(f0) | (uint64(f1) << 32)
				if q == 1 {
					c.V[rd][1] = packed
				} else {
					c.V[rd][0], c.V[rd][1] = packed, 0
				}
				return nil
			}
		}
		if op == 0x17 && u == 0 && size <= 1 { // FCVTL / FCVTL2
			src := c.V[rn][q]
			if size == 0 {
				s0 := uint64(fp16ToFp32Bits(uint16(src))) | (uint64(fp16ToFp32Bits(uint16(src>>16))) << 32)
				s1 := uint64(fp16ToFp32Bits(uint16(src>>32))) | (uint64(fp16ToFp32Bits(uint16(src>>48))) << 32)
				c.V[rd] = [2]uint64{s0, s1}
			} else {
				c.V[rd][0] = math.Float64bits(float64(math.Float32frombits(uint32(src))))
				c.V[rd][1] = math.Float64bits(float64(math.Float32frombits(uint32(src >> 32))))
			}
			return nil
		}
		// Bittransfer_app NOT / RBIT (size=00, op=0x05)
		if (op == 0x00 && size <= 2) || (op == 0x01 && u == 0 && size == 0) { // REV64 (u=0,op=0) / REV32 (u=1,op=0) / REV16 (u=0,op=1)
			containerBits := uint(64)
			if op == 0x00 && u == 1 {
				containerBits = 32
			} else if op == 0x01 {
				containerBits = 16
			}
			esize := uint(8 << size)
			if esize < containerBits {
				mask := (uint64(1) << esize) - 1
				elemsPerCont := containerBits / esize
				contsPerWord := uint(64) / containerBits
				revWord := func(w uint64) uint64 {
					var out uint64
					for ci := uint(0); ci < contsPerWord; ci++ {
						base := ci * containerBits
						for ei := uint(0); ei < elemsPerCont; ei++ {
							elem := (w >> (base + ei*esize)) & mask
							out |= elem << (base + (elemsPerCont-1-ei)*esize)
						}
					}
					return out
				}
				c.V[rd][0] = revWord(c.V[rn][0])
				if q == 1 {
					c.V[rd][1] = revWord(c.V[rn][1])
				} else {
					c.V[rd][1] = 0
				}
				return nil
			}
		}
		if op == 0x05 && u == 1 && size == 0 { // NOT (MVN)
			c.V[rd][0] = ^c.V[rn][0]
			if q == 1 {
				c.V[rd][1] = ^c.V[rn][1]
			} else {
				c.V[rd][1] = 0
			}
			return nil
		}
		if op == 0x05 && u == 1 && size == 1 { // RBIT
			revBytes := func(w uint64) uint64 {
				var out uint64
				for i := 0; i < 8; i++ {
					b := byte(w >> (i * 8))
					out |= uint64(bits.Reverse8(b)) << (i * 8)
				}
				return out
			}
			c.V[rd][0] = revBytes(c.V[rn][0])
			if q == 1 {
				c.V[rd][1] = revBytes(c.V[rn][1])
			} else {
				c.V[rd][1] = 0
			}
			return nil
		}
		if op == 0x05 && u == 0 && size == 0 { // CNT
			cntBytes := func(w uint64) uint64 {
				var out uint64
				for i := 0; i < 8; i++ {
					b := byte(w >> (i * 8))
					out |= uint64(bits.OnesCount8(b)) << (i * 8)
				}
				return out
			}
			c.V[rd][0] = cntBytes(c.V[rn][0])
			if q == 1 {
				c.V[rd][1] = cntBytes(c.V[rn][1])
			} else {
				c.V[rd][1] = 0
			}
			return nil
		}
		if (op == 0x02 || op == 0x06) && size <= 2 { // SADDLP/UADDLP (0x02) & SADALP/UADALP (0x06)
			esize := uint(8 << size)
			dstEsize := esize * 2
			mask := (uint64(1) << esize) - 1
			var dstMask uint64 = ^uint64(0)
			if dstEsize < 64 {
				dstMask = (uint64(1) << dstEsize) - 1
			}
			signExt := func(v uint64) int64 {
				sh := 64 - esize
				return int64(v<<sh) >> sh
			}
			words := 1
			if q == 1 {
				words = 2
			}
			pairsPerWord := uint(64) / dstEsize
			var out [2]uint64
			for w := 0; w < words; w++ {
				var res uint64
				for p := uint(0); p < pairsPerWord; p++ {
					a := (c.V[rn][w] >> (2 * p * esize)) & mask
					b := (c.V[rn][w] >> ((2*p + 1) * esize)) & mask
					var sum uint64
					if u == 0 {
						sum = uint64(signExt(a)+signExt(b)) & dstMask
					} else {
						sum = (a + b) & dstMask
					}
					if op == 0x06 {
						prev := (c.V[rd][w] >> (p * dstEsize)) & dstMask
						sum = (sum + prev) & dstMask
					}
					res |= sum << (p * dstEsize)
				}
				out[w] = res
			}
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
		esize := uint(8 << size)
		lanes := uint(64) / esize
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		signExt := func(v uint64) int64 {
			sh := 64 - esize
			return int64(v<<sh) >> sh
		}
		laneMisc := func(a uint64) (uint64, bool) {
			sa := signExt(a)
			switch {
			case u == 0 && op == 0x08: // CMGT #0
				if sa > 0 {
					return mask, true
				}
				return 0, true
			case u == 1 && op == 0x08: // CMGE #0
				if sa >= 0 {
					return mask, true
				}
				return 0, true
			case u == 0 && op == 0x09: // CMEQ #0
				if a == 0 {
					return mask, true
				}
				return 0, true
			case u == 1 && op == 0x09: // CMLE #0
				if sa <= 0 {
					return mask, true
				}
				return 0, true
			case u == 0 && op == 0x0a: // CMLT #0
				if sa < 0 {
					return mask, true
				}
				return 0, true
			case u == 0 && op == 0x0b: // ABS
				if sa < 0 {
					return uint64(-sa) & mask, true
				}
				return a, true
			case u == 1 && op == 0x0b: // NEG
				return uint64(-sa) & mask, true
			case u == 0 && op == 0x07: // SQABS
				if sa < 0 {
					if esize == 64 && sa == math.MinInt64 {
						return 0x7fffffffffffffff, true
					}
					return satSigned(-sa, esize), true
				}
				return a, true
			case u == 1 && op == 0x07: // SQNEG
				if esize == 64 && sa == math.MinInt64 {
					return 0x7fffffffffffffff, true
				}
				return satSigned(-sa, esize), true
			case u == 0 && op == 0x04 && esize <= 32: // CLS
				v := a
				if (v & (uint64(1) << (esize - 1))) != 0 {
					v = (^v) & mask
				}
				if v == 0 {
					return uint64(esize - 1), true
				}
				return uint64(bits.LeadingZeros64(v<<(64-esize)) - 1), true
			case u == 1 && op == 0x04 && esize <= 32: // CLZ
				if a == 0 {
					return uint64(esize), true
				}
				return uint64(bits.LeadingZeros64(a << (64 - esize))), true
			}
			return 0, false
		}
		words := 1
		if q == 1 {
			words = 2
		}
		ok := true
		var out [2]uint64
		for w := 0; w < words && ok; w++ {
			var res uint64
			for l := uint(0); l < lanes; l++ {
				sh := l * esize
				a := (c.V[rn][w] >> sh) & mask
				r, matched := laneMisc(a)
				if !matched {
					ok = false
					break
				}
				res |= (r & mask) << sh
			}
			out[w] = res
		}
		if ok {
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
	}

	// Advanced SIMD three same (ADD/SUB/MUL/USHL/SSHL/CMEQ/CMTST/CMGT/CMGE/CMHI/CMHS/BSL/BIT/BIF/BIC/ORN)
	if (ins & 0x9f200400) == 0x0e200400 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		opcode := (ins >> 11) & 0x1f
		// Bittransfer_app logical ops (opcode == 0x03)
		if opcode == 0x03 {
			applyBit := func(a, b, d uint64) uint64 {
				if u == 0 {
					switch size {
					case 0:
						return a & b // AND
					case 1:
						return a &^ b // BIC
					case 2:
						return a | b // ORR
					case 3:
						return a | ^b // ORN
					}
				} else {
					switch size {
					case 0:
						return a ^ b // EOR
					case 1:
						return (d & a) | (^d & b) // BSL
					case 2:
						return (d &^ b) | (a & b) // BIT
					case 3:
						return (d & b) | (a &^ b) // BIF
					}
				}
				return 0
			}
			c.V[rd][0] = applyBit(c.V[rn][0], c.V[rm][0], c.V[rd][0])
			if q == 1 {
				c.V[rd][1] = applyBit(c.V[rn][1], c.V[rm][1], c.V[rd][1])
			} else {
				c.V[rd][1] = 0
			}
			return nil
		}
		// Advanced SIMD float 3-same (FADD/FSUB/FMUL/FDIV/FMLA/FMLS/FMAX/FMIN/FMAXNM/FMINNM on 2S/4S/2D)
		if (u == 0 && (opcode == 0x19 || opcode == 0x1a || opcode == 0x1e || opcode == 0x18)) ||
			(u == 1 && (size&2) == 0 && (opcode == 0x1b || opcode == 0x1f)) {
			isF64 := (size & 1) != 0
			hi := (size & 2) != 0
			if !isF64 || q == 1 {
				if isF64 {
					var out [2]uint64
					for p := 0; p < 2; p++ {
						a := math.Float64frombits(c.V[rn][p])
						b := math.Float64frombits(c.V[rm][p])
						d := math.Float64frombits(c.V[rd][p])
						var r float64
						switch {
						case u == 0 && opcode == 0x1a:
							if hi {
								r = a - b
							} else {
								r = a + b
							}
						case u == 1 && opcode == 0x1b:
							r = a * b
						case u == 1 && opcode == 0x1f:
							r = a / b
						case u == 0 && opcode == 0x19:
							if hi {
								r = d - a*b
							} else {
								r = d + a*b
							}
						default:
							if hi {
								r = math.Min(a, b)
							} else {
								r = math.Max(a, b)
							}
						}
						out[p] = math.Float64bits(r)
					}
					c.V[rd][0], c.V[rd][1] = out[0], out[1]
				} else {
					var out [2]uint64
					words := 1
					if q == 1 {
						words = 2
					}
					for w := 0; w < words; w++ {
						var res uint64
						for l := 0; l < 2; l++ {
							a := math.Float32frombits(uint32(c.V[rn][w] >> (l * 32)))
							b := math.Float32frombits(uint32(c.V[rm][w] >> (l * 32)))
							d := math.Float32frombits(uint32(c.V[rd][w] >> (l * 32)))
							var r float32
							switch {
							case u == 0 && opcode == 0x1a:
								if hi {
									r = a - b
								} else {
									r = a + b
								}
							case u == 1 && opcode == 0x1b:
								r = a * b
							case u == 1 && opcode == 0x1f:
								r = a / b
							case u == 0 && opcode == 0x19:
								if hi {
									r = d - a*b
								} else {
									r = d + a*b
								}
							default:
								if hi {
									r = float32(math.Min(float64(a), float64(b)))
								} else {
									r = float32(math.Max(float64(a), float64(b)))
								}
							}
							res |= uint64(math.Float32bits(r)) << (l * 32)
						}
						out[w] = res
					}
					c.V[rd][0], c.V[rd][1] = out[0], out[1]
				}
				return nil
			}
		}
		// Advanced SIMD float 3-same pairtransfer_app (FADDP/FMAXP/FMINP/FMAXNMP/FMINNMP on 2S/4S/2D)
		if u == 1 && (opcode == 0x18 || opcode == 0x1e || (opcode == 0x1a && (size&2) == 0)) {
			isF64 := (size & 1) != 0
			hi := (size & 2) != 0
			if !isF64 || q == 1 {
				pairOp := func(a, b float64) float64 {
					switch {
					case opcode == 0x1a: // FADDP
						return a + b
					case opcode == 0x18: // FMAXNMP / FMINNMP
						if math.IsNaN(a) {
							return b
						}
						if math.IsNaN(b) {
							return a
						}
						if hi {
							return math.Min(a, b)
						}
						return math.Max(a, b)
					default: // FMAXP / FMINP
						if hi {
							return math.Min(a, b)
						}
						return math.Max(a, b)
					}
				}
				if isF64 {
					r0 := pairOp(math.Float64frombits(c.V[rn][0]), math.Float64frombits(c.V[rn][1]))
					r1 := pairOp(math.Float64frombits(c.V[rm][0]), math.Float64frombits(c.V[rm][1]))
					c.V[rd][0] = math.Float64bits(r0)
					c.V[rd][1] = math.Float64bits(r1)
				} else {
					getS := func(reg uint32, idx int) float64 {
						return float64(math.Float32frombits(uint32(c.V[reg][idx>>1] >> ((idx & 1) * 32))))
					}
					if q == 0 {
						p0 := float32(pairOp(getS(rn, 0), getS(rn, 1)))
						p1 := float32(pairOp(getS(rm, 0), getS(rm, 1)))
						c.V[rd][0] = uint64(math.Float32bits(p0)) | (uint64(math.Float32bits(p1)) << 32)
						c.V[rd][1] = 0
					} else {
						p0 := float32(pairOp(getS(rn, 0), getS(rn, 1)))
						p1 := float32(pairOp(getS(rn, 2), getS(rn, 3)))
						p2 := float32(pairOp(getS(rm, 0), getS(rm, 1)))
						p3 := float32(pairOp(getS(rm, 2), getS(rm, 3)))
						c.V[rd][0] = uint64(math.Float32bits(p0)) | (uint64(math.Float32bits(p1)) << 32)
						c.V[rd][1] = uint64(math.Float32bits(p2)) | (uint64(math.Float32bits(p3)) << 32)
					}
				}
				return nil
			}
		}
		// Advanced SIMD float 3-same compare & misc (FCMEQ/FCMGE/FCMGT/FACGE/FACGT/FABD/FMULX/FRECPS/FRSQRTS on 2S/4S/2D)
		if (opcode == 0x1c && (u == 1 || (size&2) == 0)) ||
			(opcode == 0x1d && u == 1) ||
			(opcode == 0x1a && u == 1 && (size&2) != 0) ||
			(opcode == 0x1b && u == 0 && (size&2) == 0) ||
			(opcode == 0x1f && u == 0) {
			isF64 := (size & 1) != 0
			hi := (size & 2) != 0
			if !isF64 || q == 1 {
				evalOp := func(a, b float64) (uint64, bool, float64) {
					switch {
					case opcode == 0x1c && u == 0 && !hi: // FCMEQ
						if a == b {
							return ^uint64(0), true, 0
						}
						return 0, true, 0
					case opcode == 0x1c && u == 1 && !hi: // FCMGE
						if a >= b {
							return ^uint64(0), true, 0
						}
						return 0, true, 0
					case opcode == 0x1c && u == 1 && hi: // FCMGT
						if a > b {
							return ^uint64(0), true, 0
						}
						return 0, true, 0
					case opcode == 0x1d && u == 1 && !hi: // FACGE
						if math.Abs(a) >= math.Abs(b) {
							return ^uint64(0), true, 0
						}
						return 0, true, 0
					case opcode == 0x1d && u == 1 && hi: // FACGT
						if math.Abs(a) > math.Abs(b) {
							return ^uint64(0), true, 0
						}
						return 0, true, 0
					case opcode == 0x1a && u == 1 && hi: // FABD
						return 0, false, math.Abs(a - b)
					case opcode == 0x1b && u == 0 && !hi: // FMULX
						if (a == 0 && math.IsInf(b, 0)) || (math.IsInf(a, 0) && b == 0) {
							return 0, false, 2.0
						}
						return 0, false, a * b
					case opcode == 0x1f && u == 0 && !hi: // FRECPS
						return 0, false, 2.0 - a*b
					default: // FRSQRTS (opcode==0x1f && u==0 && hi)
						return 0, false, (3.0 - a*b) / 2.0
					}
				}
				if isF64 {
					var out [2]uint64
					for p := 0; p < 2; p++ {
						a := math.Float64frombits(c.V[rn][p])
						b := math.Float64frombits(c.V[rm][p])
						maskBits, isMask, fv := evalOp(a, b)
						if isMask {
							out[p] = maskBits
						} else {
							out[p] = math.Float64bits(fv)
						}
					}
					c.V[rd][0], c.V[rd][1] = out[0], out[1]
				} else {
					var out [2]uint64
					words := 1
					if q == 1 {
						words = 2
					}
					for w := 0; w < words; w++ {
						var res uint64
						for l := 0; l < 2; l++ {
							a := float64(math.Float32frombits(uint32(c.V[rn][w] >> (l * 32))))
							b := float64(math.Float32frombits(uint32(c.V[rm][w] >> (l * 32))))
							maskBits, isMask, fv := evalOp(a, b)
							var bits32 uint32
							if isMask {
								bits32 = uint32(maskBits)
							} else {
								bits32 = math.Float32bits(float32(fv))
							}
							res |= uint64(bits32) << (l * 32)
						}
						out[w] = res
					}
					c.V[rd][0], c.V[rd][1] = out[0], out[1]
				}
				return nil
			}
		}
		// Pairtransfer_app three-same ops: SMAXP/UMAXP (0x14), SMINP/UMINP (0x15), ADDP (0x17, u=0)
		if opcode == 0x14 || opcode == 0x15 || (opcode == 0x17 && u == 0) {
			esize := uint(8 << size)
			lanesPerWord := uint(64) / esize
			var mask uint64 = ^uint64(0)
			if esize < 64 {
				mask = (uint64(1) << esize) - 1
			}
			signExt := func(v uint64) int64 {
				sh := 64 - esize
				return int64(v<<sh) >> sh
			}
			words := 1
			if q == 1 {
				words = 2
			}
			// Concatenate Vn lanes followed by Vm lanes
			totalLanes := words * int(lanesPerWord)
			getElem := func(reg uint32, idx int) uint64 {
				w := idx / int(lanesPerWord)
				l := uint(idx % int(lanesPerWord))
				return (c.V[reg][w] >> (l * esize)) & mask
			}
			var out [2]uint64
			for i := 0; i < totalLanes; i++ {
				var a, b uint64
				if 2*i < totalLanes {
					a = getElem(rn, 2*i)
					b = getElem(rn, 2*i+1)
				} else {
					j := 2*i - totalLanes
					a = getElem(rm, j)
					b = getElem(rm, j+1)
				}
				var r uint64
				switch opcode {
				case 0x14: // SMAXP / UMAXP
					if u == 0 {
						if signExt(a) >= signExt(b) {
							r = a
						} else {
							r = b
						}
					} else {
						if a >= b {
							r = a
						} else {
							r = b
						}
					}
				case 0x15: // SMINP / UMINP
					if u == 0 {
						if signExt(a) <= signExt(b) {
							r = a
						} else {
							r = b
						}
					} else {
						if a <= b {
							r = a
						} else {
							r = b
						}
					}
				case 0x17: // ADDP
					r = (a + b) & mask
				}
				w := i / int(lanesPerWord)
				l := uint(i % int(lanesPerWord))
				out[w] |= (r & mask) << (l * esize)
			}
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
		// Lane-transfer_app integer operations
		esize := uint(8 << size)
		lanes := uint(64) / esize
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		signExt := func(v uint64) int64 {
			sh := 64 - esize
			return int64(v<<sh) >> sh
		}
		laneOp := func(a, b uint64) (uint64, bool) {
			switch opcode {
			case 0x08: // SSHL (u=0) / USHL (u=1)
				sh := int8(b & 0xff)
				if sh >= 0 {
					if uint(sh) >= esize {
						return 0, true
					}
					return (a << uint(sh)) & mask, true
				}
				rsh := uint(-int(sh))
				if rsh >= esize {
					if u == 0 && signExt(a) < 0 {
						return mask, true
					}
					return 0, true
				}
				if u == 0 {
					return uint64(signExt(a)>>rsh) & mask, true
				}
				return (a >> rsh) & mask, true
			case 0x10: // ADD (u=0) / SUB (u=1)
				if u == 0 {
					return (a + b) & mask, true
				}
				return (a - b) & mask, true
			case 0x00: // SHADD (u=0) / UHADD (u=1)
				if esize < 64 {
					if u == 0 {
						return uint64((signExt(a)+signExt(b))>>1) & mask, true
					}
					return ((a + b) >> 1) & mask, true
				}
			case 0x01: // SQADD (u=0) / UQADD (u=1)
				if u == 0 {
					if esize == 64 {
						sa, sb := int64(a), int64(b)
						s := sa + sb
						if (sa^s)&(sb^s) < 0 {
							if sa < 0 {
								return 0x8000000000000000, true
							}
							return 0x7fffffffffffffff, true
						}
						return uint64(s), true
					}
					return satSigned(signExt(a)+signExt(b), esize), true
				}
				if esize == 64 {
					s, carry := bits.Add64(a, b, 0)
					if carry != 0 {
						return ^uint64(0), true
					}
					return s, true
				}
				return satUnsigned(a+b, false, esize), true
			case 0x02: // SRHADD (u=0) / URHADD (u=1)
				if esize < 64 {
					if u == 0 {
						return uint64((signExt(a)+signExt(b)+1)>>1) & mask, true
					}
					return ((a + b + 1) >> 1) & mask, true
				}
			case 0x04: // SHSUB (u=0) / UHSUB (u=1)
				if esize < 64 {
					if u == 0 {
						return uint64((signExt(a)-signExt(b))>>1) & mask, true
					}
					return uint64((int64(a)-int64(b))>>1) & mask, true
				}
			case 0x05: // SQSUB (u=0) / UQSUB (u=1)
				if u == 0 {
					if esize == 64 {
						sa, sb := int64(a), int64(b)
						d := sa - sb
						if (sa^sb)&(sa^d) < 0 {
							if sa < 0 {
								return 0x8000000000000000, true
							}
							return 0x7fffffffffffffff, true
						}
						return uint64(d), true
					}
					return satSigned(signExt(a)-signExt(b), esize), true
				}
				if a < b {
					return 0, true
				}
				return (a - b) & mask, true
			case 0x0a: // SRSHL (u=0) / URSHL (u=1)
				sh := int8(b & 0xff)
				if sh >= 0 {
					if uint(sh) >= esize {
						return 0, true
					}
					return (a << uint(sh)) & mask, true
				}
				rsh := uint(-int(sh))
				if rsh > esize {
					return 0, true
				}
				if u == 0 {
					sa := signExt(a)
					if rsh == 64 {
						return 0, true
					}
					rnd := (sa >> (rsh - 1)) & 1
					return uint64((sa>>rsh)+rnd) & mask, true
				}
				if rsh == 64 {
					return a >> 63, true
				}
				rnd := (a >> (rsh - 1)) & 1
				return ((a >> rsh) + rnd) & mask, true
			case 0x0e: // SABD (u=0) / UABD (u=1)
				if esize < 64 {
					if u == 0 {
						d := signExt(a) - signExt(b)
						if d < 0 {
							d = -d
						}
						return uint64(d) & mask, true
					}
					if a >= b {
						return a - b, true
					}
					return b - a, true
				}
			case 0x13: // MUL (u=0) / PMUL (u=1, size=0)
				if u == 0 && esize < 64 {
					return (a * b) & mask, true
				}
				if u == 1 && esize == 8 {
					var p uint64
					for bit := uint(0); bit < 8; bit++ {
						if ((b >> bit) & 1) != 0 {
							p ^= a << bit
						}
					}
					return p & 0xff, true
				}
			case 0x16: // SQDMULH (u=0) / SQRDMULH (u=1)
				if esize == 16 || esize == 32 {
					sa, sb := signExt(a), signExt(b)
					minVal := -(int64(1) << (esize - 1))
					if sa == minVal && sb == minVal {
						return (uint64(1) << (esize - 1)) - 1, true
					}
					prod := 2 * sa * sb
					if u == 1 {
						prod += int64(1) << (esize - 1)
					}
					return satSigned(prod>>esize, esize), true
				}
			case 0x11: // CMTST (u=0) / CMEQ (u=1)
				cond := (a & b) != 0
				if u == 1 {
					cond = a == b
				}
				if cond {
					return mask, true
				}
				return 0, true
			case 0x06: // CMGT (u=0) / CMHI (u=1)
				cond := signExt(a) > signExt(b)
				if u == 1 {
					cond = a > b
				}
				if cond {
					return mask, true
				}
				return 0, true
			case 0x0c: // SMAX (u=0) / UMAX (u=1)
				if u == 0 {
					if signExt(a) >= signExt(b) {
						return a, true
					}
					return b, true
				}
				if a >= b {
					return a, true
				}
				return b, true
			case 0x0d: // SMIN (u=0) / UMIN (u=1)
				if u == 0 {
					if signExt(a) <= signExt(b) {
						return a, true
					}
					return b, true
				}
				if a <= b {
					return a, true
				}
				return b, true
			case 0x07: // CMGE (u=0) / CMHS (u=1)
				cond := signExt(a) >= signExt(b)
				if u == 1 {
					cond = a >= b
				}
				if cond {
					return mask, true
				}
				return 0, true
			}
			return 0, false
		}
		words := 1
		if q == 1 {
			words = 2
		}
		ok := true
		var out [2]uint64
		for w := 0; w < words && ok; w++ {
			var res uint64
			for l := uint(0); l < lanes; l++ {
				sh := l * esize
				a := (c.V[rn][w] >> sh) & mask
				b := (c.V[rm][w] >> sh) & mask
				var r uint64
				var matched bool
				if opcode == 0x12 { // MLA (u=0) / MLS (u=1)
					d := (c.V[rd][w] >> sh) & mask
					if u == 0 {
						r = (d + a*b) & mask
					} else {
						r = (d - a*b) & mask
					}
					matched = true
				} else {
					r, matched = laneOp(a, b)
				}
				if !matched {
					ok = false
					break
				}
				res |= (r & mask) << sh
			}
			out[w] = res
		}
		if ok {
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
	}

	// Advanced SIMD three different (SADDL/UADDL/SADDW/UADDW/SSUBL/USUBL/SSUBW/USUBW/SABDL/UABDL/SABAL/UABAL/SMLAL/UMLAL/SMLSL/UMLSL/SMULL/UMULL)
	if (ins & 0x9f200c00) == 0x0e200000 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		opcode := (ins >> 12) & 0xf
		if size <= 2 {
			esize := uint(8 << size)
			dstEsize := esize * 2
			lanes := uint(64) / esize
			mask := (uint64(1) << esize) - 1
			var dstMask uint64 = ^uint64(0)
			if dstEsize < 64 {
				dstMask = (uint64(1) << dstEsize) - 1
			}
			signExtN := func(v uint64) int64 {
				sh := 64 - esize
				return int64(v<<sh) >> sh
			}
			signExtW := func(v uint64) int64 {
				sh := 64 - dstEsize
				return int64(v<<sh) >> sh
			}
			srcWord := func(reg uint32) uint64 {
				if q == 1 {
					return c.V[reg][1]
				}
				return c.V[reg][0]
			}
			getWide := func(reg uint32, l uint) uint64 {
				bp := l * dstEsize
				if bp < 64 {
					return (c.V[reg][0] >> bp) & dstMask
				}
				return (c.V[reg][1] >> (bp - 64)) & dstMask
			}
			aWord := srcWord(rn)
			bWord := srcWord(rm)
			var out [2]uint64
			ok := true
			for l := uint(0); l < lanes; l++ {
				an := (aWord >> (l * esize)) & mask
				bn := (bWord >> (l * esize)) & mask
				aw := getWide(rn, l)
				dw := getWide(rd, l)
				var r uint64
				switch opcode {
				case 0x0: // SADDL / UADDL
					if u == 0 {
						r = uint64(signExtN(an) + signExtN(bn))
					} else {
						r = an + bn
					}
				case 0x1: // SADDW / UADDW
					if u == 0 {
						r = uint64(signExtW(aw) + signExtN(bn))
					} else {
						r = aw + bn
					}
				case 0x2: // SSUBL / USUBL
					if u == 0 {
						r = uint64(signExtN(an) - signExtN(bn))
					} else {
						r = an - bn
					}
				case 0x3: // SSUBW / USUBW
					if u == 0 {
						r = uint64(signExtW(aw) - signExtN(bn))
					} else {
						r = aw - bn
					}
				case 0x5, 0x7: // SABAL/UABAL (5), SABDL/UABDL (7)
					var diff uint64
					if u == 0 {
						d := signExtN(an) - signExtN(bn)
						if d < 0 {
							d = -d
						}
						diff = uint64(d)
					} else {
						if an >= bn {
							diff = an - bn
						} else {
							diff = bn - an
						}
					}
					if opcode == 0x5 {
						r = dw + diff
					} else {
						r = diff
					}
				case 0x8: // SMLAL / UMLAL
					if u == 0 {
						r = uint64(signExtW(dw) + signExtN(an)*signExtN(bn))
					} else {
						r = dw + an*bn
					}
				case 0xa: // SMLSL / UMLSL
					if u == 0 {
						r = uint64(signExtW(dw) - signExtN(an)*signExtN(bn))
					} else {
						r = dw - an*bn
					}
				case 0xc: // SMULL / UMULL
					if u == 0 {
						r = uint64(signExtN(an) * signExtN(bn))
					} else {
						r = an * bn
					}
				default:
					ok = false
				}
				if !ok {
					break
				}
				r &= dstMask
				bp := l * dstEsize
				if bp < 64 {
					out[0] |= r << bp
				} else {
					out[1] |= r << (bp - 64)
				}
			}
			if ok {
				c.V[rd][0] = out[0]
				c.V[rd][1] = out[1]
				return nil
			}
		}
	}

	// Advanced SIMD permute: UZP1 (1), TRN1 (2), ZIP1 (3), UZP2 (5), TRN2 (6), ZIP2 (7)
	if (ins & 0xbf208c00) == 0x0e000800 {
		q := (ins >> 30) & 1
		size := (ins >> 22) & 3
		opcode := (ins >> 12) & 7
		if (q == 1 || size < 3) && (opcode == 1 || opcode == 2 || opcode == 3 || opcode == 5 || opcode == 6 || opcode == 7) {
			esize := uint(8 << size)
			datasize := uint(64)
			if q == 1 {
				datasize = 128
			}
			elems := datasize / esize
			pairs := elems / 2
			var mask uint64 = ^uint64(0)
			if esize < 64 {
				mask = (uint64(1) << esize) - 1
			}
			getElem := func(reg uint32, idx uint) uint64 {
				bp := idx * esize
				if bp < 64 {
					return (c.V[reg][0] >> bp) & mask
				}
				return (c.V[reg][1] >> (bp - 64)) & mask
			}
			var out [2]uint64
			setOut := func(idx uint, val uint64) {
				bp := idx * esize
				if bp < 64 {
					out[0] |= (val & mask) << bp
				} else {
					out[1] |= (val & mask) << (bp - 64)
				}
			}
			switch opcode {
			case 1, 5: // UZP1 (part=0), UZP2 (part=1)
				part := uint(opcode >> 2)
				for e := uint(0); e < elems; e++ {
					src := 2*e + part
					if src < elems {
						setOut(e, getElem(rn, src))
					} else {
						setOut(e, getElem(rm, src-elems))
					}
				}
			case 2, 6: // TRN1 (part=0), TRN2 (part=1)
				part := uint(opcode >> 2)
				for p := uint(0); p < pairs; p++ {
					setOut(2*p, getElem(rn, 2*p+part))
					setOut(2*p+1, getElem(rm, 2*p+part))
				}
			case 3, 7: // ZIP1 (part=0), ZIP2 (part=1)
				base := uint(0)
				if opcode == 7 {
					base = pairs
				}
				for p := uint(0); p < pairs; p++ {
					setOut(2*p, getElem(rn, base+p))
					setOut(2*p+1, getElem(rm, base+p))
				}
			}
			c.V[rd][0] = out[0]
			c.V[rd][1] = out[1]
			return nil
		}
	}

	// Scalar SIMD SCVTF / UCVTF (float from int in FP reg): 01 U 11110 0 sz 100001 110110 Rn Rd
	if (ins & 0xdfbffc00) == 0x5e21d800 {
		u := (ins >> 29) & 1
		sz := (ins >> 22) & 1
		if sz == 0 {
			if u == 0 {
				c.SetS(rd, float32(int32(c.V[rn][0])))
			} else {
				c.SetS(rd, float32(uint32(c.V[rn][0])))
			}
		} else {
			if u == 0 {
				c.SetD(rd, float64(int64(c.V[rn][0])))
			} else {
				c.SetD(rd, float64(c.V[rn][0]))
			}
		}
		return nil
	}

	// Advanced SIMD scalar pairtransfer_app: ADDP (0x5eb1b800), FADDP (0x7e30d800), FMAXNMP/FMINNMP (0x7e30c800/0x7eb0c800), FMAXP/FMINP (0x7e30f800/0x7eb0f800)
	if (ins & 0xfffffc00) == 0x5eb1b800 { // ADDP Dd, Vn.2D
		c.V[rd][0] = c.V[rn][0] + c.V[rn][1]
		c.V[rd][1] = 0
		return nil
	}
	if (ins&0xff3ffc00) == 0x7e30c800 || (ins&0xffbffc00) == 0x7e30d800 || (ins&0xff3ffc00) == 0x7e30f800 {
		b23 := (ins >> 23) & 1
		sz := (ins >> 22) & 1
		op := (ins >> 12) & 0x1f
		pairOp := func(a, b float64) float64 {
			switch op {
			case 0x0d: // FADDP
				return a + b
			case 0x0c: // FMAXNMP / FMINNMP
				if math.IsNaN(a) {
					return b
				}
				if math.IsNaN(b) {
					return a
				}
				if b23 != 0 {
					return math.Min(a, b)
				}
				return math.Max(a, b)
			default: // FMAXP / FMINP
				if b23 != 0 {
					return math.Min(a, b)
				}
				return math.Max(a, b)
			}
		}
		if sz == 1 {
			r := pairOp(math.Float64frombits(c.V[rn][0]), math.Float64frombits(c.V[rn][1]))
			c.V[rd][0] = math.Float64bits(r)
		} else {
			a := float64(math.Float32frombits(uint32(c.V[rn][0])))
			b := float64(math.Float32frombits(uint32(c.V[rn][0] >> 32)))
			c.V[rd][0] = uint64(math.Float32bits(float32(pairOp(a, b))))
		}
		c.V[rd][1] = 0
		return nil
	}

	// Advanced SIMD 2-reg misc FP compare against zero (vector & scalar):
	// FCMGT (u=0,op=0x0c), FCMGE (u=1,op=0x0c), FCMEQ (u=0,op=0x0d), FCMLE (u=1,op=0x0d), FCMLT (u=0,op=0x0e)
	if (ins&0x8fbffc00) == 0x0ea0c800 || (ins&0x8fbffc00) == 0x0ea0d800 || (ins&0xafbffc00) == 0x0ea0e800 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		isScalar := ((ins >> 28) & 1) == 1
		sz := (ins >> 22) & 1
		op := (ins >> 12) & 0x1f
		cmpZero := func(f float64) bool {
			switch {
			case u == 0 && op == 0x0c: // FCMGT
				return f > 0
			case u == 1 && op == 0x0c: // FCMGE
				return f >= 0
			case u == 0 && op == 0x0d: // FCMEQ
				return f == 0
			case u == 1 && op == 0x0d: // FCMLE
				return f <= 0
			case u == 0 && op == 0x0e: // FCMLT
				return f < 0
			}
			return false
		}
		if isScalar {
			if sz == 1 {
				if cmpZero(math.Float64frombits(c.V[rn][0])) {
					c.V[rd][0] = ^uint64(0)
				} else {
					c.V[rd][0] = 0
				}
			} else {
				if cmpZero(float64(math.Float32frombits(uint32(c.V[rn][0])))) {
					c.V[rd][0] = 0xffffffff
				} else {
					c.V[rd][0] = 0
				}
			}
			c.V[rd][1] = 0
			return nil
		}
		if sz == 1 && q == 1 {
			var out [2]uint64
			for p := 0; p < 2; p++ {
				if cmpZero(math.Float64frombits(c.V[rn][p])) {
					out[p] = ^uint64(0)
				}
			}
			c.V[rd][0], c.V[rd][1] = out[0], out[1]
			return nil
		}
		if sz == 0 {
			words := 1
			if q == 1 {
				words = 2
			}
			var out [2]uint64
			for w := 0; w < words; w++ {
				var res uint64
				for l := 0; l < 2; l++ {
					f := float64(math.Float32frombits(uint32(c.V[rn][w] >> (l * 32))))
					if cmpZero(f) {
						res |= uint64(0xffffffff) << (l * 32)
					}
				}
				out[w] = res
			}
			c.V[rd][0], c.V[rd][1] = out[0], out[1]
			return nil
		}
	}

	// Advanced SIMD 2-reg misc vector FRINT{N,P,M,Z,A,X,I} and vector/scalar FRECPE/FRSQRTE
	if (ins&0x9f3ffc00) == 0x0e218800 || (ins&0x9f3ffc00) == 0x0e219800 || (ins&0x8fbffc00) == 0x0ea1d800 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		isScalar := ((ins >> 28) & 1) == 1
		b23 := (ins >> 23) & 1
		sz := (ins >> 22) & 1
		op := (ins >> 12) & 0x1f
		evalUnary := func(f float64) float64 {
			if op == 0x1d && b23 == 1 { // FRECPE / FRSQRTE
				if u == 0 {
					return 1.0 / f
				}
				return 1.0 / math.Sqrt(f)
			}
			switch {
			case u == 0 && b23 == 0 && op == 0x18: // FRINTN
				return math.RoundToEven(f)
			case u == 0 && b23 == 1 && op == 0x18: // FRINTP
				return math.Ceil(f)
			case u == 0 && b23 == 0 && op == 0x19: // FRINTM
				return math.Floor(f)
			case u == 0 && b23 == 1 && op == 0x19: // FRINTZ
				return math.Trunc(f)
			case u == 1 && b23 == 0 && op == 0x18: // FRINTA
				return math.Round(f)
			default: // FRINTX / FRINTI
				return math.RoundToEven(f)
			}
		}
		if isScalar && op == 0x1d {
			if sz == 1 {
				c.V[rd][0] = math.Float64bits(evalUnary(math.Float64frombits(c.V[rn][0])))
			} else {
				c.V[rd][0] = uint64(math.Float32bits(float32(evalUnary(float64(math.Float32frombits(uint32(c.V[rn][0])))))))
			}
			c.V[rd][1] = 0
			return nil
		}
		if !isScalar && !(u == 1 && b23 == 1 && op == 0x18) {
			if sz == 1 && q == 1 {
				c.V[rd][0] = math.Float64bits(evalUnary(math.Float64frombits(c.V[rn][0])))
				c.V[rd][1] = math.Float64bits(evalUnary(math.Float64frombits(c.V[rn][1])))
				return nil
			}
			if sz == 0 {
				words := 1
				if q == 1 {
					words = 2
				}
				var out [2]uint64
				for w := 0; w < words; w++ {
					var res uint64
					for l := 0; l < 2; l++ {
						f := float64(math.Float32frombits(uint32(c.V[rn][w] >> (l * 32))))
						res |= uint64(math.Float32bits(float32(evalUnary(f)))) << (l * 32)
					}
					out[w] = res
				}
				c.V[rd][0], c.V[rd][1] = out[0], out[1]
				return nil
			}
		}
	}

	// Advanced SIMD 2-reg misc vector float convert & unary:
	// SCVTF/UCVTF (0x0e21d800), FCVT{N,P,M,Z,A}{S,U} (0x0e21a800/0x0ea1a800/0x0e21b800/0x0ea1b800/0x0e21c800),
	// FABS (0x0ea0f800), FNEG (0x2ea0f800), FSQRT (0x2ea1f800)
	if (ins&0x9fbffc00) == 0x0e21d800 ||
		(ins&0x9f3ffc00) == 0x0e21a800 || (ins&0x9f3ffc00) == 0x0e21b800 || (ins&0x9fbffc00) == 0x0e21c800 ||
		(ins&0x9fbffc00) == 0x0ea0f800 || (ins&0xbfbffc00) == 0x2ea1f800 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		sz := (ins >> 22) & 1
		isCvtToF := (ins & 0x9fbffc00) == 0x0e21d800
		isCvtToI := (ins&0x9f3ffc00) == 0x0e21a800 || (ins&0x9f3ffc00) == 0x0e21b800 || (ins&0x9fbffc00) == 0x0e21c800
		isAbsNeg := (ins & 0x9fbffc00) == 0x0ea0f800
		isSqrt := (ins & 0xbfbffc00) == 0x2ea1f800
		roundMode := func(f float64) float64 {
			switch ins & 0x00bffc00 {
			case 0x0021a800: // FCVTNS/FCVTNU
				return math.RoundToEven(f)
			case 0x00a1a800: // FCVTPS/FCVTPU
				return math.Ceil(f)
			case 0x0021b800: // FCVTMS/FCVTMU
				return math.Floor(f)
			case 0x0021c800: // FCVTAS/FCVTAU
				return math.Round(f)
			default: // FCVTZS/FCVTZU
				return math.Trunc(f)
			}
		}
		if sz == 1 && q == 1 {
			for p := 0; p < 2; p++ {
				v := c.V[rn][p]
				var out uint64
				switch {
				case isCvtToF:
					if u == 0 {
						out = math.Float64bits(float64(int64(v)))
					} else {
						out = math.Float64bits(float64(v))
					}
				case isCvtToI:
					f := roundMode(math.Float64frombits(v))
					if u == 0 {
						if math.IsNaN(f) {
							out = 0
						} else if f >= float64(math.MaxInt64) {
							out = uint64(math.MaxInt64)
						} else if f <= float64(math.MinInt64) {
							out = 1 << 63
						} else {
							out = uint64(int64(f))
						}
					} else {
						if math.IsNaN(f) || f <= 0 {
							out = 0
						} else if f >= 18446744073709551616.0 {
							out = math.MaxUint64
						} else {
							out = uint64(f)
						}
					}
				case isAbsNeg:
					f := math.Float64frombits(v)
					if u == 0 {
						out = math.Float64bits(math.Abs(f))
					} else {
						out = math.Float64bits(-f)
					}
				case isSqrt:
					out = math.Float64bits(math.Sqrt(math.Float64frombits(v)))
				}
				c.V[rd][p] = out
			}
			return nil
		}
		if sz == 0 {
			words := 1
			if q == 1 {
				words = 2
			}
			var outW [2]uint64
			for w := 0; w < words; w++ {
				var res uint64
				for l := 0; l < 2; l++ {
					bits := uint32(c.V[rn][w] >> (l * 32))
					var ob uint32
					switch {
					case isCvtToF:
						if u == 0 {
							ob = math.Float32bits(float32(int32(bits)))
						} else {
							ob = math.Float32bits(float32(bits))
						}
					case isCvtToI:
						f := roundMode(float64(math.Float32frombits(bits)))
						if u == 0 {
							if math.IsNaN(f) {
								ob = 0
							} else if f >= float64(math.MaxInt32) {
								ob = uint32(math.MaxInt32)
							} else if f <= float64(math.MinInt32) {
								ob = 1 << 31
							} else {
								ob = uint32(int32(f))
							}
						} else {
							if math.IsNaN(f) || f <= 0 {
								ob = 0
							} else if f >= float64(math.MaxUint32) {
								ob = math.MaxUint32
							} else {
								ob = uint32(f)
							}
						}
					case isAbsNeg:
						f := math.Float32frombits(bits)
						if u == 0 {
							ob = math.Float32bits(float32(math.Abs(float64(f))))
						} else {
							ob = math.Float32bits(-f)
						}
					case isSqrt:
						ob = math.Float32bits(float32(math.Sqrt(float64(math.Float32frombits(bits)))))
					}
					res |= uint64(ob) << (l * 32)
				}
				outW[w] = res
			}
			c.V[rd][0], c.V[rd][1] = outW[0], outW[1]
			return nil
		}
	}

	// Advanced SIMD vector x indexed element: MUL (u=0,op=8), MLA (u=1,op=0), MLS (u=1,op=4), SQDMULH (u=0,op=c), SQRDMULH (u=0,op=d)
	if (ins & 0x9f000400) == 0x0f000000 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		lBit := (ins >> 21) & 1
		mBit := (ins >> 20) & 1
		rmLow := (ins >> 16) & 0xf
		opcode := (ins >> 12) & 0xf
		hBit := (ins >> 11) & 1
		// Advanced SIMD float vector x indexed element: FMUL (op=9), FMLA (op=1), FMLS (op=5)
		if u == 0 && (size == 2 || (size == 3 && q == 1)) && (opcode == 0x1 || opcode == 0x5 || opcode == 0x9) {
			vrm := (mBit << 4) | rmLow
			if size == 3 {
				b := math.Float64frombits(c.V[vrm][hBit])
				var out [2]uint64
				for p := 0; p < 2; p++ {
					a := math.Float64frombits(c.V[rn][p])
					d := math.Float64frombits(c.V[rd][p])
					var r float64
					if opcode == 0x9 {
						r = a * b
					} else if opcode == 0x1 {
						r = d + a*b
					} else {
						r = d - a*b
					}
					out[p] = math.Float64bits(r)
				}
				c.V[rd][0], c.V[rd][1] = out[0], out[1]
			} else {
				idx := (hBit << 1) | lBit
				b := math.Float32frombits(uint32(c.V[vrm][idx>>1] >> ((idx & 1) * 32)))
				var out [2]uint64
				words := 1
				if q == 1 {
					words = 2
				}
				for w := 0; w < words; w++ {
					var res uint64
					for l := 0; l < 2; l++ {
						a := math.Float32frombits(uint32(c.V[rn][w] >> (l * 32)))
						d := math.Float32frombits(uint32(c.V[rd][w] >> (l * 32)))
						var r float32
						if opcode == 0x9 {
							r = a * b
						} else if opcode == 0x1 {
							r = d + a*b
						} else {
							r = d - a*b
						}
						res |= uint64(math.Float32bits(r)) << (l * 32)
					}
					out[w] = res
				}
				c.V[rd][0], c.V[rd][1] = out[0], out[1]
			}
			return nil
		}
		if size == 1 || size == 2 {
			esize := uint(8 << size)
			mask := (uint64(1) << esize) - 1
			var vrm uint32
			var elemIdx uint
			if size == 1 {
				vrm = rmLow
				elemIdx = uint((hBit << 2) | (lBit << 1) | mBit)
			} else {
				vrm = (mBit << 4) | rmLow
				elemIdx = uint((hBit << 1) | lBit)
			}
			ebp := elemIdx * esize
			var b uint64
			if ebp < 64 {
				b = (c.V[vrm][0] >> ebp) & mask
			} else {
				b = (c.V[vrm][1] >> (ebp - 64)) & mask
			}
			signExt := func(v uint64) int64 {
				sh := 64 - esize
				return int64(v<<sh) >> sh
			}
			minS := -(int64(1) << (esize - 1))
			maxS := (int64(1) << (esize - 1)) - 1
			sb := signExt(b)
			// Long variants: SMLAL/UMLAL (op=2), SMLSL/UMLSL (op=6), SMULL/UMULL (op=a), SQDMLAL/SQDMLSL/SQDMULL (u=0, op=3/7/b)
			if opcode == 0x2 || opcode == 0x6 || opcode == 0xa || (u == 0 && (opcode == 0x3 || opcode == 0x7 || opcode == 0xb)) {
				dsize := esize * 2
				var dmask uint64 = ^uint64(0)
				if dsize < 64 {
					dmask = (uint64(1) << dsize) - 1
				}
				src := c.V[rn][q]
				lanes := uint(64) / esize
				var out [2]uint64
				for l := uint(0); l < lanes; l++ {
					a := (src >> (l * esize)) & mask
					dw := (l * dsize) / 64
					dsh := (l * dsize) % 64
					d := (c.V[rd][dw] >> dsh) & dmask
					var r uint64
					switch opcode {
					case 0x2: // SMLAL / UMLAL
						if u == 0 {
							r = uint64(int64(d) + signExt(a)*sb)
						} else {
							r = d + a*b
						}
					case 0x6: // SMLSL / UMLSL
						if u == 0 {
							r = uint64(int64(d) - signExt(a)*sb)
						} else {
							r = d - a*b
						}
					case 0xa: // SMULL / UMULL
						if u == 0 {
							r = uint64(signExt(a) * sb)
						} else {
							r = a * b
						}
					case 0x3, 0x7, 0xb: // SQDMLAL / SQDMLSL / SQDMULL
						sa := signExt(a)
						dmin := -(int64(1) << (dsize - 1))
						dmax := (int64(1) << (dsize - 1)) - 1
						prod := 2 * sa * sb
						if sa == minS && sb == minS {
							prod = dmax
						}
						var acc int64
						if opcode == 0xb {
							acc = prod
						} else {
							sd := int64(d<<(64-dsize)) >> (64 - dsize)
							if opcode == 0x3 {
								acc = sd + prod
							} else {
								acc = sd - prod
							}
						}
						if acc > dmax {
							acc = dmax
						} else if acc < dmin {
							acc = dmin
						}
						r = uint64(acc)
					}
					out[dw] |= (r & dmask) << dsh
				}
				c.V[rd][0], c.V[rd][1] = out[0], out[1]
				return nil
			}
			words := 1
			if q == 1 {
				words = 2
			}
			lanes := uint(64) / esize
			var out [2]uint64
			ok := true
			for w := 0; w < words && ok; w++ {
				var res uint64
				for l := uint(0); l < lanes; l++ {
					sh := l * esize
					a := (c.V[rn][w] >> sh) & mask
					d := (c.V[rd][w] >> sh) & mask
					var r uint64
					switch {
					case u == 1 && opcode == 0x0: // MLA
						r = (d + a*b) & mask
					case u == 1 && opcode == 0x4: // MLS
						r = (d - a*b) & mask
					case u == 0 && opcode == 0x8: // MUL
						r = (a * b) & mask
					case u == 0 && (opcode == 0xc || opcode == 0xd): // SQDMULH / SQRDMULH
						sa := signExt(a)
						if sa == minS && sb == minS {
							r = uint64(maxS) & mask
						} else {
							prod := 2 * sa * sb
							if opcode == 0xd {
								prod += int64(1) << (esize - 1)
							}
							qval := prod >> esize
							if qval > maxS {
								qval = maxS
							} else if qval < minS {
								qval = minS
							}
							r = uint64(qval) & mask
						}
					default:
						ok = false
					}
					if !ok {
						break
					}
					res |= (r & mask) << sh
				}
				out[w] = res
			}
			if ok {
				c.V[rd][0] = out[0]
				c.V[rd][1] = out[1]
				return nil
			}
		}
	}

	// Advanced SIMD scalar three-same FP: FABD / FMULX / FCMEQ / FCMGE / FCMGT / FACGE / FACGT / FRECPS / FRSQRTS
	if (ins & 0xdf200400) == 0x5e200400 {
		u := (ins >> 29) & 1
		b23 := (ins >> 23) & 1
		sz := (ins >> 22) & 1
		op := (ins >> 11) & 0x1f
		rm := (ins >> 16) & 31
		if sz == 0 {
			a := float64(math.Float32frombits(uint32(c.V[rn][0])))
			b := float64(math.Float32frombits(uint32(c.V[rm][0])))
			ok := true
			var out uint32
			switch {
			case u == 1 && b23 == 1 && op == 0x1a: // FABD (S)
				out = math.Float32bits(float32(math.Abs(a - b)))
			case u == 0 && b23 == 0 && op == 0x1b: // FMULX (S)
				if (a == 0 && math.IsInf(b, 0)) || (math.IsInf(a, 0) && b == 0) {
					out = math.Float32bits(2.0)
				} else {
					out = math.Float32bits(float32(a * b))
				}
			case u == 0 && b23 == 0 && op == 0x1c: // FCMEQ (S)
				if a == b {
					out = 0xffffffff
				}
			case u == 1 && b23 == 0 && op == 0x1c: // FCMGE (S)
				if a >= b {
					out = 0xffffffff
				}
			case u == 1 && b23 == 1 && op == 0x1c: // FCMGT (S)
				if a > b {
					out = 0xffffffff
				}
			case u == 1 && b23 == 0 && op == 0x1d: // FACGE (S)
				if math.Abs(a) >= math.Abs(b) {
					out = 0xffffffff
				}
			case u == 1 && b23 == 1 && op == 0x1d: // FACGT (S)
				if math.Abs(a) > math.Abs(b) {
					out = 0xffffffff
				}
			case u == 0 && b23 == 0 && op == 0x1f: // FRECPS (S)
				out = math.Float32bits(float32(2.0 - a*b))
			case u == 0 && b23 == 1 && op == 0x1f: // FRSQRTS (S)
				out = math.Float32bits(float32((3.0 - a*b) / 2.0))
			default:
				ok = false
			}
			if ok {
				c.V[rd][0] = uint64(out)
				c.V[rd][1] = 0
				return nil
			}
		} else {
			a := math.Float64frombits(c.V[rn][0])
			b := math.Float64frombits(c.V[rm][0])
			ok := true
			var out uint64
			switch {
			case u == 1 && b23 == 1 && op == 0x1a: // FABD (D)
				out = math.Float64bits(math.Abs(a - b))
			case u == 0 && b23 == 0 && op == 0x1b: // FMULX (D)
				if (a == 0 && math.IsInf(b, 0)) || (math.IsInf(a, 0) && b == 0) {
					out = math.Float64bits(2.0)
				} else {
					out = math.Float64bits(a * b)
				}
			case u == 0 && b23 == 0 && op == 0x1c: // FCMEQ (D)
				if a == b {
					out = ^uint64(0)
				}
			case u == 1 && b23 == 0 && op == 0x1c: // FCMGE (D)
				if a >= b {
					out = ^uint64(0)
				}
			case u == 1 && b23 == 1 && op == 0x1c: // FCMGT (D)
				if a > b {
					out = ^uint64(0)
				}
			case u == 1 && b23 == 0 && op == 0x1d: // FACGE (D)
				if math.Abs(a) >= math.Abs(b) {
					out = ^uint64(0)
				}
			case u == 1 && b23 == 1 && op == 0x1d: // FACGT (D)
				if math.Abs(a) > math.Abs(b) {
					out = ^uint64(0)
				}
			case u == 0 && b23 == 0 && op == 0x1f: // FRECPS (D)
				out = math.Float64bits(2.0 - a*b)
			case u == 0 && b23 == 1 && op == 0x1f: // FRSQRTS (D)
				out = math.Float64bits((3.0 - a*b) / 2.0)
			default:
				ok = false
			}
			if ok {
				c.V[rd][0] = out
				c.V[rd][1] = 0
				return nil
			}
		}
	}

	if c.execScalarAndExtSIMD(ins) {
		return nil
	}
	if c.execCrypto(ins) {
		return nil
	}

	return fmt.Errorf("unhandled FPSIMD ins=0x%08x", ins)
}

func decodeFPImm8(imm8 uint32) float64 {
	sign := uint64((imm8 >> 7) & 1)
	exp3 := uint64((imm8 >> 4) & 7)
	frac := uint64(imm8 & 0xf)
	// IEEE 754 double: sign(1) | exp(11) | frac(52)
	// exp = (NOT b6) : b6 repeated 8 times : b5 : b4
	b6 := (exp3 >> 2) & 1
	var exp uint64
	if b6 == 0 {
		exp = 0x400 | (exp3 & 3)
	} else {
		exp = 0x3fc | (exp3 & 3)
	}
	bits64 := (sign << 63) | (exp << 52) | (frac << 48)
	return math.Float64frombits(bits64)
}
