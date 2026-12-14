package elfjni

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// LoadedELF holds a mapped 64-bit AArch64 ELF shared object.
type LoadedELF struct {
	Name      string
	Base      uint64
	End       uint64
	Symbols   map[string]uint64
	InitFuncs []uint64
}

const (
	rAArch64Abs64    = 257
	rAArch64GlobDat  = 1025
	rAArch64JumpSlot = 1026
	rAArch64Relative = 1027
)

func (r *Runtime) LoadLibrary(name string, data []byte) error {
	ef, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("parse ELF %s: %w", name, err)
	}
	defer ef.Close()
	if ef.Class != elf.ELFCLASS64 || ef.Machine != elf.EM_AARCH64 {
		return fmt.Errorf("ELF %s is not AArch64 64-bit (class=%v machine=%v)", name, ef.Class, ef.Machine)
	}

	// Compute total virtual span of PT_LOAD segments
	var minVaddr, maxVaddr uint64 = ^uint64(0), 0
	for _, p := range ef.Progs {
		if p.Type != elf.PT_LOAD {
			continue
		}
		if p.Vaddr < minVaddr {
			minVaddr = p.Vaddr
		}
		if end := p.Vaddr + p.Memsz; end > maxVaddr {
			maxVaddr = end
		}
	}
	if minVaddr == ^uint64(0) {
		return fmt.Errorf("ELF %s has no PT_LOAD segments", name)
	}
	minAligned := minVaddr &^ 0xfff
	span := ((maxVaddr - minAligned) + 0xffff) &^ 0xffff

	base := r.nextLoadBase
	r.nextLoadBase = (base + span + 0x100000) &^ 0xfffff

	image := make([]byte, span)
	for _, p := range ef.Progs {
		if p.Type != elf.PT_LOAD {
			continue
		}
		dstOff := p.Vaddr - minAligned
		if p.Filesz > 0 {
			if p.Off+p.Filesz > uint64(len(data)) {
				return fmt.Errorf("ELF %s PT_LOAD out of bounds", name)
			}
			copy(image[dstOff:dstOff+p.Filesz], data[p.Off:p.Off+p.Filesz])
		}
		// Remainder up to Memsz (.bss) is already zero-initialized by make([]byte, span)
	}
	r.Mem.Map(base, image, "elf:"+name)
	bias := base - minAligned

	mod := &LoadedELF{
		Name:    name,
		Base:    base,
		End:     base + span,
		Symbols: make(map[string]uint64),
	}

	// Parse dynamic symbols
	dynsyms, _ := ef.DynamicSymbols()
	// Note: debug/elf DynamicSymbols() omits index 0 (STN_UNDEF), so symIndex i (i>=1) is dynsyms[i-1]!
	for _, s := range dynsyms {
		if s.Section != elf.SHN_UNDEF && s.Name != "" {
			va := bias + s.Value
			mod.Symbols[s.Name] = va
			// Export global/weak definitions
			bind := elf.ST_BIND(s.Info)
			if bind == elf.STB_GLOBAL || bind == elf.STB_WEAK {
				if _, exists := r.ExportSyms[s.Name]; !exists || bind == elf.STB_GLOBAL {
					r.ExportSyms[s.Name] = va
				}
			}
		}
	}

	// Resolve symbol by dynsym index (1-based into dynsyms)
	resolveSym := func(symIdx uint32) (uint64, string) {
		if symIdx == 0 || int(symIdx-1) >= len(dynsyms) {
			return 0, ""
		}
		s := dynsyms[symIdx-1]
		if s.Section != elf.SHN_UNDEF {
			return bias + s.Value, s.Name
		}
		if va, ok := r.ExportSyms[s.Name]; ok {
			return va, s.Name
		}
		return r.resolveImport(s.Name), s.Name
	}

	// Apply all SHT_RELA sections (.rela.dyn, .rela.plt)
	var relCount, globCount, jmpCount int
	for _, sec := range ef.Sections {
		if sec.Type != elf.SHT_RELA {
			continue
		}
		raw, err := sec.Data()
		if err != nil {
			continue
		}
		for off := 0; off+24 <= len(raw); off += 24 {
			rOffset := binary.LittleEndian.Uint64(raw[off:])
			rInfo := binary.LittleEndian.Uint64(raw[off+8:])
			rAddend := int64(binary.LittleEndian.Uint64(raw[off+16:]))
			rType := uint32(rInfo & 0xffffffff)
			rSym := uint32(rInfo >> 32)
			targetVA := bias + rOffset

			switch rType {
			case rAArch64Relative:
				val := uint64(int64(bias) + rAddend)
				r.Mem.Write64(targetVA, val)
				relCount++
			case rAArch64GlobDat:
				sv, _ := resolveSym(rSym)
				r.Mem.Write64(targetVA, uint64(int64(sv)+rAddend))
				globCount++
			case rAArch64JumpSlot:
				sv, _ := resolveSym(rSym)
				r.Mem.Write64(targetVA, sv)
				jmpCount++
			case rAArch64Abs64:
				sv, _ := resolveSym(rSym)
				r.Mem.Write64(targetVA, uint64(int64(sv)+rAddend))
				globCount++
			}
		}
	}

	// Parse .init_array
	if initSec := ef.Section(".init_array"); initSec != nil {
		if raw, err := initSec.Data(); err == nil {
			for off := 0; off+8 <= len(raw); off += 8 {
				// After relocations, read the relocated pointer directly from guest memory!
				va := bias + initSec.Addr + uint64(off)
				fn := r.Mem.Read64(va)
				if fn != 0 && fn != ^uint64(0) {
					mod.InitFuncs = append(mod.InitFuncs, fn)
				}
			}
		}
	}

	r.mu.Lock()
	r.LoadedLibs[name] = mod
	r.mu.Unlock()

	r.log("[elf] Mapped %s at 0x%x..0x%x (syms=%d rel=%d glob=%d plt=%d init=%d)",
		name, mod.Base, mod.End, len(mod.Symbols), relCount, globCount, jmpCount, len(mod.InitFuncs))

	// Run .init_array constructors
	for i, fn := range mod.InitFuncs {
		if _, err := r.CPU.Call(fn); err != nil {
			r.log("[elf] init_array[%d] (0x%x) err: %v", i, fn, err)
		}
	}

	// Call JNI_OnLoad(JavaVM*, NULL) if exported
	if onLoad, ok := mod.Symbols["JNI_OnLoad"]; ok {
		r.log("[elf] Calling JNI_OnLoad at 0x%x", onLoad)
		ver, err := r.CPU.Call(onLoad, r.javaVMPtr, 0)
		if err != nil {
			r.log("[elf] JNI_OnLoad err: %v", err)
		} else {
			r.log("[elf] JNI_OnLoad returned 0x%x", ver)
		}
	}

	return nil
}

// resolveImport returns a guest address (data VA or trampoline VA) for an external symbol.
func (r *Runtime) resolveImport(name string) uint64 {
	// Data symbols
	switch name {
	case "environ":
		return r.environAddr
	case "stderr":
		return r.stderrAddr
	case "__sF":
		return r.sFAddr
	}
	if addr, ok := r.symTramp[name]; ok {
		return addr
	}
	// Strip symbol version if any
	clean := name
	if idx := strings.IndexByte(clean, '@'); idx >= 0 {
		clean = clean[:idx]
		if addr, ok := r.symTramp[clean]; ok {
			return addr
		}
	}
	// Allocate an unimplemented stub trampoline so traps identify the symbol name!
	addr := r.allocTrap(name, func(cpu *arm64.CPU) error {
		if !r.unimplLogged[name] {
			r.unimplLogged[name] = true
			r.log("[elf-unimpl] %s (LR=0x%x X0=0x%x X1=0x%x X2=0x%x)", name, cpu.X[30], cpu.X[0], cpu.X[1], cpu.X[2])
		}
		cpu.X[0] = 0
		return nil
	})
	r.symTramp[name] = addr
	return addr
}
