package elfjni

import (
	"debug/elf"
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// LoadedELF holds a mapped 64-bit AArch64 ELF shared object.
type LoadedELF struct {
	Name      string
	Base      uint64
	End       uint64
	Bias      uint64
	PhdrAddr  uint64
	Phnum     uint16
	Symbols   map[string]uint64
	Needed    []string
	InitFuncs []uint64
}

const (
	rAArch64Abs64    = 257
	rAArch64GlobDat  = 1025
	rAArch64JumpSlot = 1026
	rAArch64Relative = 1027

	// Android / modern dynamic tags not always defined in older Go debug/elf
	dtAndroidRela   = 0x60000011
	dtAndroidRelaSz = 0x60000012
	dtRelr          = 36
	dtRelrSz        = 35
	dtAndroidRelr   = 0x6fffe000
	dtAndroidRelrSz = 0x6fffe001
)

type elf64Phdr struct {
	Type   elf.ProgType
	Flags  elf.ProgFlag
	Off    uint64
	Vaddr  uint64
	Paddr  uint64
	Filesz uint64
	Memsz  uint64
	Align  uint64
}

type elf64DynSym struct {
	Name  string
	Info  uint8
	Other uint8
	Shndx uint16
	Value uint64
	Size  uint64
}

// parseELF64Phdrs parses only the ELF64 header and Program Headers, matching Android
// Bionic linker64 behavior. Section headers (e_shoff / .shstrtab) are intentionally
// ignored because commercial Android packers routinely strip or corrupt them (e.g.
// setting .shstrtab to SHT_NOBITS) to break static analyzers.
func parseELF64Phdrs(data []byte) ([]elf64Phdr, error) {
	if len(data) < 64 {
		return nil, fmt.Errorf("file too short (%d bytes)", len(data))
	}
	if data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
		return nil, fmt.Errorf("invalid ELF magic")
	}
	if elf.Class(data[4]) != elf.ELFCLASS64 {
		return nil, fmt.Errorf("not ELFCLASS64 (class=%d)", data[4])
	}
	if elf.Data(data[5]) != elf.ELFDATA2LSB {
		return nil, fmt.Errorf("not little-endian ELF (data=%d)", data[5])
	}
	machine := elf.Machine(binary.LittleEndian.Uint16(data[18:20]))
	if machine != elf.EM_AARCH64 {
		return nil, fmt.Errorf("not AArch64 (machine=%v)", machine)
	}
	phoff := binary.LittleEndian.Uint64(data[32:40])
	phentsize := uint64(binary.LittleEndian.Uint16(data[54:56]))
	phnum := uint64(binary.LittleEndian.Uint16(data[56:58]))
	if phentsize < 56 || phnum == 0 || phoff+phnum*phentsize > uint64(len(data)) {
		return nil, fmt.Errorf("invalid ELF program header table (phoff=0x%x phentsize=%d phnum=%d)", phoff, phentsize, phnum)
	}
	progs := make([]elf64Phdr, 0, phnum)
	for i := uint64(0); i < phnum; i++ {
		off := phoff + i*phentsize
		progs = append(progs, elf64Phdr{
			Type:   elf.ProgType(binary.LittleEndian.Uint32(data[off : off+4])),
			Flags:  elf.ProgFlag(binary.LittleEndian.Uint32(data[off+4 : off+8])),
			Off:    binary.LittleEndian.Uint64(data[off+8 : off+16]),
			Vaddr:  binary.LittleEndian.Uint64(data[off+16 : off+24]),
			Paddr:  binary.LittleEndian.Uint64(data[off+24 : off+32]),
			Filesz: binary.LittleEndian.Uint64(data[off+32 : off+40]),
			Memsz:  binary.LittleEndian.Uint64(data[off+40 : off+48]),
			Align:  binary.LittleEndian.Uint64(data[off+48 : off+56]),
		})
	}
	return progs, nil
}

func readCStringFromSlice(buf []byte, off uint64) string {
	if off >= uint64(len(buf)) {
		return ""
	}
	end := off
	for end < uint64(len(buf)) && buf[end] != 0 {
		end++
	}
	return string(buf[off:end])
}

func readSLEB128(buf []byte, pos *int) (int64, bool) {
	var res int64
	var shift uint
	for *pos < len(buf) {
		b := buf[*pos]
		*pos++
		res |= int64(b&0x7f) << shift
		shift += 7
		if (b & 0x80) == 0 {
			if shift < 64 && (b&0x40) != 0 {
				res |= -(1 << shift)
			}
			return res, true
		}
		if shift >= 64 {
			return 0, false
		}
	}
	return 0, false
}

// decodeAndroidPackedRela decodes Android APS2 SLEB128 packed RELA relocations
// (DT_ANDROID_RELA) into standard 24-byte (r_offset, r_info, r_addend) entries.
func decodeAndroidPackedRela(raw []byte) []byte {
	if len(raw) < 4 || string(raw[:4]) != "APS2" {
		return nil
	}
	pos := 4
	numRelocs, ok := readSLEB128(raw, &pos)
	if !ok || numRelocs <= 0 || numRelocs > 2_000_000 {
		return nil
	}
	relocOffset, ok := readSLEB128(raw, &pos)
	if !ok {
		return nil
	}
	out := make([]byte, 0, int(numRelocs)*24)
	var relocAddend int64
	var remaining = numRelocs
	for remaining > 0 {
		groupSize, ok := readSLEB128(raw, &pos)
		if !ok || groupSize <= 0 {
			break
		}
		groupFlags, ok := readSLEB128(raw, &pos)
		if !ok {
			break
		}
		groupedByInfo := (groupFlags & 1) != 0
		groupedByOffsetDelta := (groupFlags & 2) != 0
		groupedByAddend := (groupFlags & 4) != 0
		hasAddend := (groupFlags & 8) != 0

		var groupOffsetDelta, groupInfo, groupAddend int64
		if groupedByOffsetDelta {
			groupOffsetDelta, ok = readSLEB128(raw, &pos)
			if !ok {
				break
			}
		}
		if groupedByInfo {
			groupInfo, ok = readSLEB128(raw, &pos)
			if !ok {
				break
			}
		}
		if groupedByAddend && hasAddend {
			d, ok := readSLEB128(raw, &pos)
			if !ok {
				break
			}
			relocAddend += d
			groupAddend = relocAddend
		}
		if !hasAddend {
			relocAddend = 0
		}

		for i := int64(0); i < groupSize && remaining > 0; i++ {
			if groupedByOffsetDelta {
				relocOffset += groupOffsetDelta
			} else {
				d, ok := readSLEB128(raw, &pos)
				if !ok {
					remaining = 0
					break
				}
				relocOffset += d
			}
			info := groupInfo
			if !groupedByInfo {
				v, ok := readSLEB128(raw, &pos)
				if !ok {
					remaining = 0
					break
				}
				info = v
			}
			var addend int64
			if hasAddend {
				if groupedByAddend {
					addend = groupAddend
				} else {
					d, ok := readSLEB128(raw, &pos)
					if !ok {
						remaining = 0
						break
					}
					relocAddend += d
					addend = relocAddend
				}
			}
			var rec [24]byte
			binary.LittleEndian.PutUint64(rec[0:8], uint64(relocOffset))
			binary.LittleEndian.PutUint64(rec[8:16], uint64(info))
			binary.LittleEndian.PutUint64(rec[16:24], uint64(addend))
			out = append(out, rec[:]...)
			remaining--
		}
	}
	return out
}

func curGoID() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	var id int64
	const pfx = "goroutine "
	i := len(pfx)
	for i < n && buf[i] >= '0' && buf[i] <= '9' {
		id = id*10 + int64(buf[i]-'0')
		i++
	}
	return id
}

func (r *Runtime) LoadLibrary(name string, data []byte) error {
	return r.loadLibraryWithCPU(name, data, nil)
}

func (r *Runtime) loadLibraryWithCPU(name string, data []byte, cpu *arm64.CPU) error {
	gid := curGoID()
	for {
		r.loadMu.Lock()
		r.mu.Lock()
		_, loaded := r.LoadedLibs[name]
		st := r.loadingLibs[name]
		r.mu.Unlock()
		if loaded {
			r.loadMu.Unlock()
			return nil
		}
		if st != nil {
			if st.owner == gid {
				r.loadMu.Unlock()
				return nil
			}
			done := st.done
			r.loadMu.Unlock()
			if r.VM != nil && r.VM.HasGIL() {
				r.VM.YieldGIL(func() { <-done })
			} else {
				<-done
			}
			continue
		}
		st = &libLoadState{owner: gid, done: make(chan struct{})}
		r.loadingLibs[name] = st
		r.loadMu.Unlock()
		err := r.loadLibraryLocked(name, data, cpu)
		r.loadMu.Lock()
		delete(r.loadingLibs, name)
		close(st.done)
		r.loadMu.Unlock()
		return err
	}
}

func (r *Runtime) loadLibraryLocked(name string, data []byte, cpu *arm64.CPU) error {
	progs, err := parseELF64Phdrs(data)
	if err != nil {
		return fmt.Errorf("parse ELF %s: %w", name, err)
	}

	// Compute total virtual span of PT_LOAD segments
	var minVaddr, maxVaddr uint64 = ^uint64(0), 0
	var dynProg *elf64Phdr
	for i := range progs {
		p := &progs[i]
		if p.Type == elf.PT_DYNAMIC && dynProg == nil {
			dynProg = p
		}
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
	for _, p := range progs {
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

	// Helper to slice virtual address ranges inside the mapped ELF image.
	vaddrSlice := func(va, sz uint64) []byte {
		if va < minAligned {
			return nil
		}
		off := va - minAligned
		if off >= uint64(len(image)) {
			return nil
		}
		if sz == 0 || off+sz > uint64(len(image)) {
			return image[off:]
		}
		return image[off : off+sz]
	}

	// Parse PT_DYNAMIC from mapped virtual memory (exact Android linker64 behavior).
	// Packers frequently desync PT_DYNAMIC.p_offset from p_vaddr; reading via p_vaddr always gets the true table.
	var (
		neededOffs    []uint64
		strtabVA      uint64
		strsz         uint64
		symtabVA      uint64
		syment        uint64 = 24
		hashVA        uint64
		gnuHashVA     uint64
		relaVA        uint64
		relasz        uint64
		jmprelVA      uint64
		pltrelsz      uint64
		androidRelaVA uint64
		androidRelaSz uint64
		relrVA        uint64
		relrSz        uint64
		initVA        uint64
		initArrayVA   uint64
		initArraySz   uint64
	)
	if dynProg != nil {
		dynBytes := vaddrSlice(dynProg.Vaddr, dynProg.Memsz)
		if len(dynBytes) < 16 && dynProg.Off+dynProg.Filesz <= uint64(len(data)) {
			dynBytes = data[dynProg.Off : dynProg.Off+dynProg.Filesz]
		}
		for off := 0; off+16 <= len(dynBytes); off += 16 {
			tag := binary.LittleEndian.Uint64(dynBytes[off : off+8])
			val := binary.LittleEndian.Uint64(dynBytes[off+8 : off+16])
			if tag == uint64(elf.DT_NULL) {
				break
			}
			switch tag {
			case uint64(elf.DT_NEEDED):
				neededOffs = append(neededOffs, val)
			case uint64(elf.DT_STRTAB):
				strtabVA = val
			case uint64(elf.DT_STRSZ):
				strsz = val
			case uint64(elf.DT_SYMTAB):
				symtabVA = val
			case uint64(elf.DT_SYMENT):
				if val >= 24 {
					syment = val
				}
			case uint64(elf.DT_HASH):
				hashVA = val
			case uint64(elf.DT_GNU_HASH):
				gnuHashVA = val
			case uint64(elf.DT_RELA):
				relaVA = val
			case uint64(elf.DT_RELASZ):
				relasz = val
			case uint64(elf.DT_JMPREL):
				jmprelVA = val
			case uint64(elf.DT_PLTRELSZ):
				pltrelsz = val
			case dtAndroidRela:
				androidRelaVA = val
			case dtAndroidRelaSz:
				androidRelaSz = val
			case dtRelr, dtAndroidRelr:
				relrVA = val
			case dtRelrSz, dtAndroidRelrSz:
				relrSz = val
			case uint64(elf.DT_INIT):
				initVA = val
			case uint64(elf.DT_INIT_ARRAY):
				initArrayVA = val
			case uint64(elf.DT_INIT_ARRAYSZ):
				initArraySz = val
			}
		}
	}

	strtab := vaddrSlice(strtabVA, strsz)

	// Recursively load bundled DT_NEEDED shared library dependencies from the APK
	// before resolving relocations (e.g., libsherpa-onnx-jni.so -> libonnxruntime.so, libc++_shared.so).
	var neededDeps []string
	if len(neededOffs) > 0 && len(strtab) > 0 {
		for _, noff := range neededOffs {
			dep := readCStringFromSlice(strtab, noff)
			if !strings.HasSuffix(dep, ".so") {
				continue
			}
			depName := strings.TrimSuffix(strings.TrimPrefix(dep, "lib"), ".so")
			if depName == "" || depName == name {
				continue
			}
			neededDeps = append(neededDeps, depName)
			if r.Env == nil {
				continue
			}
			if data, ok := r.Env.APKFiles["lib/arm64-v8a/"+dep]; ok {
				if lerr := r.loadLibraryWithCPU(depName, data, cpu); lerr != nil {
					r.log("[elf] DT_NEEDED %s load err: %v", dep, lerr)
				}
			}
		}
	}

	reg := r.Mem.Map(base, image, "elf:"+name)
	bias := base - minAligned

	// Serialize the original ELF64 program headers into guest memory so
	// dl_iterate_phdr() can hand them to the static libunwind inside the library.
	phdrAddr := r.Mem.Calloc(uint64(len(progs)), 56)
	phdrBuf := make([]byte, len(progs)*56)
	for i, p := range progs {
		off := i * 56
		binary.LittleEndian.PutUint32(phdrBuf[off:], uint32(p.Type))
		binary.LittleEndian.PutUint32(phdrBuf[off+4:], uint32(p.Flags))
		binary.LittleEndian.PutUint64(phdrBuf[off+8:], p.Off)
		binary.LittleEndian.PutUint64(phdrBuf[off+16:], p.Vaddr)
		binary.LittleEndian.PutUint64(phdrBuf[off+24:], p.Paddr)
		binary.LittleEndian.PutUint64(phdrBuf[off+32:], p.Filesz)
		binary.LittleEndian.PutUint64(phdrBuf[off+40:], p.Memsz)
		binary.LittleEndian.PutUint64(phdrBuf[off+48:], p.Align)
	}
	_ = r.Mem.WriteBytes(phdrAddr, phdrBuf)

	mod := &LoadedELF{
		Name:     name,
		Base:     base,
		End:      base + span,
		Bias:     bias,
		PhdrAddr: phdrAddr,
		Phnum:    uint16(len(progs)),
		Symbols:  make(map[string]uint64),
		Needed:   neededDeps,
	}

	// Determine dynamic symbol count from DT_HASH (exact nchain), DT_GNU_HASH, or symtab..strtab span.
	var numSyms uint64
	if hashVA != 0 {
		if hb := vaddrSlice(hashVA, 8); len(hb) >= 8 {
			numSyms = uint64(binary.LittleEndian.Uint32(hb[4:8]))
		}
	}
	if numSyms == 0 && gnuHashVA != 0 {
		if gb := vaddrSlice(gnuHashVA, 0); len(gb) >= 16 {
			nbuckets := uint64(binary.LittleEndian.Uint32(gb[0:4]))
			symoffset := uint64(binary.LittleEndian.Uint32(gb[4:8]))
			bloomSize := uint64(binary.LittleEndian.Uint32(gb[8:12]))
			bucketsOff := 16 + bloomSize*8
			chainsOff := bucketsOff + nbuckets*4
			var maxIdx uint64
			for i := uint64(0); i < nbuckets && bucketsOff+i*4+4 <= uint64(len(gb)); i++ {
				b := uint64(binary.LittleEndian.Uint32(gb[bucketsOff+i*4 : bucketsOff+i*4+4]))
				if b > maxIdx {
					maxIdx = b
				}
			}
			if maxIdx >= symoffset {
				idx := maxIdx
				for {
					co := chainsOff + (idx-symoffset)*4
					if co+4 > uint64(len(gb)) {
						break
					}
					v := binary.LittleEndian.Uint32(gb[co : co+4])
					idx++
					if (v & 1) != 0 {
						break
					}
				}
				numSyms = idx
			} else if symoffset > 0 {
				numSyms = symoffset
			}
		}
	}
	if numSyms == 0 && symtabVA != 0 && strtabVA > symtabVA {
		numSyms = (strtabVA - symtabVA) / syment
	}
	if numSyms > 500_000 {
		numSyms = 500_000
	}

	// Parse dynamic symbols directly from DT_SYMTAB (index 0 = STN_UNDEF, 1..numSyms-1 = symbols).
	var dynsyms []elf64DynSym
	if symtabVA != 0 && numSyms > 0 {
		sb := vaddrSlice(symtabVA, numSyms*syment)
		actual := uint64(len(sb)) / syment
		dynsyms = make([]elf64DynSym, actual)
		for i := uint64(0); i < actual; i++ {
			off := i * syment
			stName := uint64(binary.LittleEndian.Uint32(sb[off : off+4]))
			stInfo := sb[off+4]
			stOther := sb[off+5]
			stShndx := binary.LittleEndian.Uint16(sb[off+6 : off+8])
			stValue := binary.LittleEndian.Uint64(sb[off+8 : off+16])
			stSize := binary.LittleEndian.Uint64(sb[off+16 : off+24])
			s := elf64DynSym{
				Name:  readCStringFromSlice(strtab, stName),
				Info:  stInfo,
				Other: stOther,
				Shndx: stShndx,
				Value: stValue,
				Size:  stSize,
			}
			dynsyms[i] = s
			if i > 0 && s.Shndx != uint16(elf.SHN_UNDEF) && s.Name != "" {
				va := bias + s.Value
				mod.Symbols[s.Name] = va
				bind := elf.ST_BIND(s.Info)
				if bind == elf.STB_GLOBAL || bind == elf.STB_WEAK {
					r.mu.Lock()
					if _, exists := r.ExportSyms[s.Name]; !exists || bind == elf.STB_GLOBAL {
						r.ExportSyms[s.Name] = va
					}
					r.mu.Unlock()
				}
			}
		}
	}

	// Resolve symbol by dynsym index (direct 0-based index into DT_SYMTAB; index 0 is STN_UNDEF).
	// Falls back to reading DT_SYMTAB directly when symIdx >= len(dynsyms) (some packed ELFs
	// have DT_HASH.nchain smaller than the highest relocation symbol index).
	resolveSym := func(symIdx uint32) (uint64, string) {
		if symIdx == 0 {
			return 0, ""
		}
		var s elf64DynSym
		if int(symIdx) < len(dynsyms) {
			s = dynsyms[symIdx]
		} else if symtabVA != 0 {
			raw := vaddrSlice(symtabVA+uint64(symIdx)*syment, syment)
			if uint64(len(raw)) < syment {
				return 0, ""
			}
			stName := uint64(binary.LittleEndian.Uint32(raw[0:4]))
			s = elf64DynSym{
				Name:  readCStringFromSlice(strtab, stName),
				Info:  raw[4],
				Other: raw[5],
				Shndx: binary.LittleEndian.Uint16(raw[6:8]),
				Value: binary.LittleEndian.Uint64(raw[8:16]),
				Size:  binary.LittleEndian.Uint64(raw[16:24]),
			}
		} else {
			return 0, ""
		}
		if s.Shndx != uint16(elf.SHN_UNDEF) {
			return bias + s.Value, s.Name
		}
		// Android Bionic linker resolution order:
		// 1. Direct & transitive DT_NEEDED shared libraries
		if len(neededDeps) > 0 {
			r.mu.Lock()
			visited := make(map[string]bool, len(neededDeps))
			queue := append([]string(nil), neededDeps...)
			var foundVA uint64
			for len(queue) > 0 {
				dep := queue[0]
				queue = queue[1:]
				if visited[dep] {
					continue
				}
				visited[dep] = true
				if depMod, ok := r.LoadedLibs[dep]; ok && depMod != nil {
					if va, ok := depMod.Symbols[s.Name]; ok {
						foundVA = va
						break
					}
					for _, sub := range depMod.Needed {
						if !visited[sub] {
							queue = append(queue, sub)
						}
					}
				}
			}
			r.mu.Unlock()
			if foundVA != 0 {
				return foundVA, s.Name
			}
		}
		// 2. Host-provided Bionic / libc++abi / NDK runtime symbols (prevents unrelated
		//    RTLD_LOCAL JNI libraries that statically link libc++abi from hijacking runtime symbols).
		if va, ok := r.lookupHostSym(s.Name); ok {
			return va, s.Name
		}
		// 3. Global exports from previously loaded libraries
		r.mu.Lock()
		va, ok := r.ExportSyms[s.Name]
		r.mu.Unlock()
		if ok {
			return va, s.Name
		}
		return r.resolveImport(s.Name), s.Name
	}

	var relCount, globCount, jmpCount int
	applyRelaTable := func(raw []byte) {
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

	// Apply DT_RELA, DT_JMPREL, DT_ANDROID_RELA, and DT_RELR
	if relaVA != 0 && relasz > 0 {
		applyRelaTable(vaddrSlice(relaVA, relasz))
	}
	if jmprelVA != 0 && pltrelsz > 0 {
		applyRelaTable(vaddrSlice(jmprelVA, pltrelsz))
	}
	if androidRelaVA != 0 && androidRelaSz > 0 {
		if unpacked := decodeAndroidPackedRela(vaddrSlice(androidRelaVA, androidRelaSz)); len(unpacked) > 0 {
			applyRelaTable(unpacked)
		}
	}
	if relrVA != 0 && relrSz > 0 {
		rb := vaddrSlice(relrVA, relrSz)
		var where uint64
		for off := 0; off+8 <= len(rb); off += 8 {
			entry := binary.LittleEndian.Uint64(rb[off : off+8])
			if (entry & 1) == 0 {
				where = bias + entry
				r.Mem.Write64(where, r.Mem.Read64(where)+bias)
				where += 8
				relCount++
			} else {
				bm := entry >> 1
				for bit := uint64(0); bit < 63; bit++ {
					if (bm & (1 << bit)) != 0 {
						addr := where + bit*8
						r.Mem.Write64(addr, r.Mem.Read64(addr)+bias)
						relCount++
					}
				}
				where += 63 * 8
			}
		}
	}

	r.mu.Lock()
	r.LoadedLibs[name] = mod
	r.mu.Unlock()

	if r.Env != nil && r.Env.HW != nil {
		pkg := r.Env.PkgName
		if pkg == "" {
			pkg = r.Env.HW.AppPackage()
		}
		libFile := name
		if !strings.HasPrefix(libFile, "lib") {
			libFile = "lib" + libFile
		}
		if !strings.HasSuffix(libFile, ".so") {
			libFile += ".so"
		}
		libPath := "/data/app/" + pkg + "/lib/arm64/" + libFile
		addedSegs := 0
		for _, p := range progs {
			if p.Type != elf.PT_LOAD || p.Memsz == 0 {
				continue
			}
			segStart := (bias + p.Vaddr) &^ 0xfff
			segEnd := ((bias + p.Vaddr + p.Memsz) + 0xfff) &^ 0xfff
			segOff := p.Off &^ 0xfff
			perms := []byte("---p")
			if (p.Flags & elf.PF_R) != 0 {
				perms[0] = 'r'
			}
			if (p.Flags & elf.PF_W) != 0 {
				perms[1] = 'w'
			}
			if (p.Flags & elf.PF_X) != 0 {
				perms[2] = 'x'
			}
			r.Env.HW.AddProcMapWithOffset(segStart, segEnd, segOff, string(perms), libPath)
			addedSegs++
		}
		if addedSegs == 0 {
			r.Env.HW.AddProcMap(mod.Base, mod.End, "r-xp", libPath)
		}
		if r.Env.VFS != nil {
			r.Env.VFS.MountReadOnly(libPath, data)
		}
	}

	// Collect DT_INIT and DT_INIT_ARRAY count for logging before execution.
	initCount := int(initArraySz / 8)
	if initVA != 0 {
		initCount++
	}
	r.log("[elf] Mapped %s at 0x%x..0x%x (syms=%d rel=%d glob=%d plt=%d init=%d)",
		name, mod.Base, mod.End, len(mod.Symbols), relCount, globCount, jmpCount, initCount)

	// Run DT_INIT first (exact Android linker64 order — packed .so self-decryptors live here!)
	if cpu == nil {
		if curGoID() == r.mainGID && r.mainCPUMu.TryLock() {
			cpu = r.CPU
			defer r.mainCPUMu.Unlock()
		} else {
			cpu = r.acquireJNICPU()
			defer r.releaseJNICPU(cpu)
		}
	}
	if initVA != 0 {
		initFn := bias + initVA
		mod.InitFuncs = append(mod.InitFuncs, initFn)
		if _, _, err := r.callARM64On(cpu, initFn, nil, nil); err != nil {
			r.log("[elf] DT_INIT (0x%x) err: %v", initFn, err)
		}
	}

	// Read DT_INIT_ARRAY pointers from guest memory AFTER DT_INIT (in case DT_INIT decrypted them!)
	if initArrayVA != 0 && initArraySz >= 8 {
		for off := uint64(0); off+8 <= initArraySz; off += 8 {
			fn := r.Mem.Read64(bias + initArrayVA + off)
			if fn != 0 && fn != ^uint64(0) {
				mod.InitFuncs = append(mod.InitFuncs, fn)
				if _, _, err := r.callARM64On(cpu, fn, nil, nil); err != nil {
					r.log("[elf] init_array[%d] (0x%x) err: %v", off/8, fn, err)
				}
			}
		}
	}

	// Re-scan PT_DYNAMIC / DT_SYMTAB from live guest memory AFTER DT_INIT & DT_INIT_ARRAY:
	// self-unpacking ELF libraries (e.g. commercial packers) often decrypt .dynsym/.dynstr in DT_INIT,
	// revealing JNI_OnLoad and other exported symbols only after init completes.
	if len(mod.InitFuncs) > 0 && dynProg != nil {
		if liveDyn, ok := r.Mem.Slice(bias+dynProg.Vaddr, dynProg.Memsz); ok {
			var lStrVA, lStrSz, lSymVA, lHashVA, lGnuHashVA uint64
			lSymEnt := uint64(24)
			for off := 0; off+16 <= len(liveDyn); off += 16 {
				tag := binary.LittleEndian.Uint64(liveDyn[off : off+8])
				val := binary.LittleEndian.Uint64(liveDyn[off+8 : off+16])
				if tag == uint64(elf.DT_NULL) {
					break
				}
				switch tag {
				case uint64(elf.DT_STRTAB):
					lStrVA = val
				case uint64(elf.DT_STRSZ):
					lStrSz = val
				case uint64(elf.DT_SYMTAB):
					lSymVA = val
				case uint64(elf.DT_SYMENT):
					if val >= 24 {
						lSymEnt = val
					}
				case uint64(elf.DT_HASH):
					lHashVA = val
				case uint64(elf.DT_GNU_HASH):
					lGnuHashVA = val
				}
			}
			var lNum uint64
			if lHashVA != 0 {
				if hb, ok := r.Mem.Slice(bias+lHashVA, 8); ok {
					lNum = uint64(binary.LittleEndian.Uint32(hb[4:8]))
				}
			}
			if lNum == 0 && lGnuHashVA != 0 {
				if gb, ok := r.Mem.Slice(bias+lGnuHashVA, 16); ok {
					nb := uint64(binary.LittleEndian.Uint32(gb[0:4]))
					so := uint64(binary.LittleEndian.Uint32(gb[4:8]))
					bs := uint64(binary.LittleEndian.Uint32(gb[8:12]))
					if full, ok := r.Mem.Slice(bias+lGnuHashVA, 16+bs*8+nb*4+4096); ok {
						bo := 16 + bs*8
						co := bo + nb*4
						var mx uint64
						for i := uint64(0); i < nb && bo+i*4+4 <= uint64(len(full)); i++ {
							if b := uint64(binary.LittleEndian.Uint32(full[bo+i*4 : bo+i*4+4])); b > mx {
								mx = b
							}
						}
						if mx >= so {
							idx := mx
							for co+(idx-so)*4+4 <= uint64(len(full)) {
								v := binary.LittleEndian.Uint32(full[co+(idx-so)*4 : co+(idx-so)*4+4])
								idx++
								if (v & 1) != 0 {
									break
								}
							}
							lNum = idx
						}
					}
				}
			}
			if lNum == 0 && lSymVA != 0 && lStrVA > lSymVA {
				lNum = (lStrVA - lSymVA) / lSymEnt
			}
			if lNum > 500_000 {
				lNum = 500_000
			}
			if lSymVA != 0 && lNum > 0 && lStrVA != 0 {
				if lStr, ok := r.Mem.Slice(bias+lStrVA, lStrSz); ok {
					if lSym, ok2 := r.Mem.Slice(bias+lSymVA, lNum*lSymEnt); ok2 {
						added := 0
						for i := uint64(1); i < lNum && (i+1)*lSymEnt <= uint64(len(lSym)); i++ {
							o := i * lSymEnt
							stName := uint64(binary.LittleEndian.Uint32(lSym[o : o+4]))
							stInfo := lSym[o+4]
							stShndx := binary.LittleEndian.Uint16(lSym[o+6 : o+8])
							stVal := binary.LittleEndian.Uint64(lSym[o+8 : o+16])
							if stShndx == uint16(elf.SHN_UNDEF) {
								continue
							}
							sname := readCStringFromSlice(lStr, stName)
							if sname == "" {
								continue
							}
							va := bias + stVal
							if _, exists := mod.Symbols[sname]; !exists {
								added++
							}
							mod.Symbols[sname] = va
							bind := elf.ST_BIND(stInfo)
							if bind == elf.STB_GLOBAL || bind == elf.STB_WEAK {
								r.mu.Lock()
								if _, exists := r.ExportSyms[sname]; !exists || bind == elf.STB_GLOBAL {
									r.ExportSyms[sname] = va
								}
								r.mu.Unlock()
							}
						}
						if added > 0 {
							r.log("[elf] Post-DT_INIT rescan of %s discovered %d new symbols (total=%d)", name, added, len(mod.Symbols))
						}
					}
				}
			}
		}
	}

	// Mark leading read-only (non-writable) ELF PT_LOAD segments as read-only after init completes.
	var roEnd uint64
	for _, p := range progs {
		if p.Type == elf.PT_LOAD && (p.Flags&elf.PF_W) == 0 {
			end := (p.Vaddr - minAligned) + p.Memsz
			if end > roEnd {
				roEnd = end
			}
		}
	}
	if roEnd > 0 {
		for _, p := range progs {
			if p.Type == elf.PT_LOAD && (p.Flags&elf.PF_W) != 0 {
				wStart := p.Vaddr - minAligned
				if wStart < roEnd {
					roEnd = wStart
				}
			}
		}
		reg.ROEnd = roEnd
	}

	// Call JNI_OnLoad(JavaVM*, NULL) if exported
	if onLoad, ok := mod.Symbols["JNI_OnLoad"]; ok {
		r.log("[elf] Calling JNI_OnLoad at 0x%x", onLoad)
		ver, _, err := r.callARM64On(cpu, onLoad, []uint64{r.javaVMPtr, 0}, nil)
		r.syncArtDexFiles()
		if err != nil {
			r.log("[elf] JNI_OnLoad err: %v", err)
		} else {
			r.log("[elf] JNI_OnLoad returned 0x%x", ver)
		}
	}

	return nil
}

// lookupHostSym checks only explicitly registered host Bionic/libc/NDK runtime symbols
// (not auto-generated unimplemented stubs).
func (r *Runtime) lookupHostSym(name string) (uint64, bool) {
	switch name {
	case "environ":
		return r.environAddr, true
	case "stderr":
		return r.stderrAddr, true
	case "__sF":
		return r.sFAddr, true
	}
	r.trapMu.RLock()
	addr, ok := r.hostSyms[name]
	if !ok {
		if idx := strings.IndexByte(name, '@'); idx >= 0 {
			addr, ok = r.hostSyms[name[:idx]]
		}
	}
	r.trapMu.RUnlock()
	return addr, ok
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
	if strings.HasPrefix(clean, "_ZTH") {
		// Itanium C++ ABI thread_local dynamic-init hook (weak symbol; no-op when uninitialized)
		addr := r.allocTrap(name, func(cpu *arm64.CPU) error {
			cpu.X[0] = 0
			return nil
		})
		r.trapMu.Lock()
		r.symTramp[name] = addr
		r.trapMu.Unlock()
		return addr
	}
	// Allocate an unimplemented stub trampoline so traps identify the symbol name!
	addr := r.allocTrap(name, func(cpu *arm64.CPU) error {
		r.trapMu.Lock()
		seen := r.unimplLogged[name]
		r.unimplLogged[name] = true
		r.trapMu.Unlock()
		if !seen {
			r.log("[elf-unimpl] %s (LR=0x%x X0=0x%x X1=0x%x X2=0x%x)", name, cpu.X[30], cpu.X[0], cpu.X[1], cpu.X[2])
		}
		cpu.X[0] = 0
		return nil
	})
	r.trapMu.Lock()
	r.symTramp[name] = addr
	r.trapMu.Unlock()
	return addr
}
