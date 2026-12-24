package macho

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

type Section struct {
	SegName string
	Name    string
	Addr    uint64
	Size    uint64
	Offset  uint32
}

type ImportSym struct {
	ID         uint32
	Name       string
	LibOrdinal int
	LibName    string
	Weak       bool
	Trampoline uint64
}

type Image struct {
	BaseAddr    uint64
	EntryPoint  uint64
	Sections    map[string]Section
	Dylibs      []string
	Imports     []*ImportSym
	ImportByID  map[uint32]*ImportSym
	ImportBySym map[string]*ImportSym
	InitFuncs   []uint64
}

type segInfo struct {
	name    string
	vmaddr  uint64
	vmsize  uint64
	fileoff uint64
	fsize   uint64
}

func cstr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

func sliceBoundsOK(off, sz, total uint64) bool {
	return off <= total && sz <= total-off
}

// unwrapARM64Slice extracts the CPU_TYPE_ARM64 (0x0100000c) slice when data is a Fat/Universal Mach-O.
func unwrapARM64Slice(data []byte) ([]byte, error) {
	if len(data) < 8 {
		return data, nil
	}
	magicBE := binary.BigEndian.Uint32(data[0:4])
	if magicBE != 0xcafebabe && magicBE != 0xcafebabf {
		return data, nil
	}
	narch := uint64(binary.BigEndian.Uint32(data[4:8]))
	total := uint64(len(data))
	const cpuTypeARM64 = 0x0100000c
	const maxFatArches = 64
	if narch > maxFatArches {
		return nil, fmt.Errorf("fat Mach-O nfat_arch (%d) exceeds limit", narch)
	}
	if magicBE == 0xcafebabe {
		if !sliceBoundsOK(8, narch*20, total) {
			return nil, fmt.Errorf("truncated fat Mach-O header")
		}
		for i := uint64(0); i < narch; i++ {
			base := 8 + i*20
			cputype := binary.BigEndian.Uint32(data[base : base+4])
			off := uint64(binary.BigEndian.Uint32(data[base+8 : base+12]))
			sz := uint64(binary.BigEndian.Uint32(data[base+12 : base+16]))
			if cputype == cpuTypeARM64 {
				if !sliceBoundsOK(off, sz, total) {
					return nil, fmt.Errorf("fat32 arm64 slice out of bounds")
				}
				return data[off : off+sz], nil
			}
		}
	} else {
		if !sliceBoundsOK(8, narch*32, total) {
			return nil, fmt.Errorf("truncated fat64 Mach-O header")
		}
		for i := uint64(0); i < narch; i++ {
			base := 8 + i*32
			cputype := binary.BigEndian.Uint32(data[base : base+4])
			off := binary.BigEndian.Uint64(data[base+8 : base+16])
			sz := binary.BigEndian.Uint64(data[base+16 : base+24])
			if cputype == cpuTypeARM64 {
				if !sliceBoundsOK(off, sz, total) {
					return nil, fmt.Errorf("fat64 arm64 slice out of bounds")
				}
				return data[off : off+sz], nil
			}
		}
	}
	return nil, fmt.Errorf("fat Mach-O contains no arm64 slice")
}

// Load parses an ARM64 Mach-O binary, maps segments into m, resolves LC_DYLD_CHAINED_FIXUPS
// or LC_DYLD_INFO / LC_DYLD_INFO_ONLY rebase & bind streams, and assigns trampoline addresses
// for every external symbol.
func Load(data []byte, m *mem.Memory, resolveData func(sym *ImportSym) (uint64, bool)) (*Image, error) {
	var err error
	data, err = unwrapARM64Slice(data)
	if err != nil {
		return nil, err
	}
	if len(data) < 32 {
		return nil, fmt.Errorf("macho too small")
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != 0xfeedfacf {
		return nil, fmt.Errorf("unsupported Mach-O magic: 0x%x (expected 0xfeedfacf arm64)", magic)
	}
	ncmds := binary.LittleEndian.Uint32(data[16:20])
	sizeofcmds := uint64(binary.LittleEndian.Uint32(data[20:24]))
	total := uint64(len(data))
	if !sliceBoundsOK(32, sizeofcmds, total) {
		return nil, fmt.Errorf("macho load commands exceed file size (%d > %d)", 32+sizeofcmds, total)
	}
	cmdEnd := 32 + sizeofcmds

	img := &Image{
		BaseAddr:    mem.ImageBase,
		Sections:    make(map[string]Section),
		ImportByID:  make(map[uint32]*ImportSym),
		ImportBySym: make(map[string]*ImportSym),
	}

	// First scan __TEXT vmaddr to compute ASLR slide if __TEXT starts at 0 (e.g. MH_DYLIB / PIE)
	var slide uint64
	scanPos := uint64(32)
	for i := uint32(0); i < ncmds; i++ {
		if !sliceBoundsOK(scanPos, 8, cmdEnd) {
			return nil, fmt.Errorf("truncated Mach-O load command %d", i)
		}
		cmd := binary.LittleEndian.Uint32(data[scanPos : scanPos+4])
		cmdsize := uint64(binary.LittleEndian.Uint32(data[scanPos+4 : scanPos+8]))
		if cmdsize < 8 || !sliceBoundsOK(scanPos, cmdsize, cmdEnd) {
			return nil, fmt.Errorf("malformed Mach-O load command %d (size=%d)", i, cmdsize)
		}
		if cmd == 0x19 {
			if cmdsize < 72 {
				return nil, fmt.Errorf("truncated LC_SEGMENT_64 command (%d bytes)", cmdsize)
			}
			name := cstr(data[scanPos+8 : scanPos+24])
			vmaddr := binary.LittleEndian.Uint64(data[scanPos+24 : scanPos+32])
			if name == "__TEXT" {
				if vmaddr == 0 {
					slide = mem.ImageBase
				}
				break
			}
		}
		scanPos += cmdsize
	}

	var segs []segInfo
	var entryOff uint64
	var hasEntryOff bool
	var unixThreadPC uint64
	var cfOff, cfSize uint32
	var hasDyldInfo bool
	var rebaseOff, rebaseSize uint32
	var bindOff, bindSize uint32
	var weakBindOff, weakBindSize uint32
	var lazyBindOff, lazyBindSize uint32

	const maxSegmentVMSize = 512 << 20
	pos := uint64(32)
	for i := uint32(0); i < ncmds; i++ {
		if !sliceBoundsOK(pos, 8, cmdEnd) {
			return nil, fmt.Errorf("truncated Mach-O load command %d", i)
		}
		cmd := binary.LittleEndian.Uint32(data[pos : pos+4])
		cmdsize := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		if cmdsize < 8 || !sliceBoundsOK(pos, cmdsize, cmdEnd) {
			return nil, fmt.Errorf("malformed Mach-O load command %d (size=%d)", i, cmdsize)
		}
		cmdLimit := pos + cmdsize
		switch cmd {
		case 0x19: // LC_SEGMENT_64
			if cmdsize < 72 {
				return nil, fmt.Errorf("truncated LC_SEGMENT_64")
			}
			name := cstr(data[pos+8 : pos+24])
			vmaddr := binary.LittleEndian.Uint64(data[pos+24 : pos+32])
			vmsize := binary.LittleEndian.Uint64(data[pos+32 : pos+40])
			fileoff := binary.LittleEndian.Uint64(data[pos+40 : pos+48])
			fsize := binary.LittleEndian.Uint64(data[pos+48 : pos+56])
			nsects := uint64(binary.LittleEndian.Uint32(data[pos+64 : pos+68]))
			if !sliceBoundsOK(pos+72, nsects*80, cmdLimit) {
				return nil, fmt.Errorf("LC_SEGMENT_64 %s section table exceeds command size", name)
			}
			if name != "__PAGEZERO" {
				if vmsize > maxSegmentVMSize {
					return nil, fmt.Errorf("segment %s vmsize 0x%x exceeds limit", name, vmsize)
				}
				if fsize > 0 && !sliceBoundsOK(fileoff, fsize, total) {
					return nil, fmt.Errorf("segment %s file range out of bounds", name)
				}
				vmaddr += slide
			}
			segs = append(segs, segInfo{name, vmaddr, vmsize, fileoff, fsize})
			if name == "__TEXT" {
				img.BaseAddr = vmaddr
			}
			if name != "__PAGEZERO" && vmsize > 0 {
				buf := make([]byte, vmsize)
				if fsize > 0 {
					n := fsize
					if n > vmsize {
						n = vmsize
					}
					copy(buf, data[fileoff:fileoff+n])
				}
				m.Map(vmaddr, buf, name)
			}
			spos := pos + 72
			for s := uint64(0); s < nsects; s++ {
				scName := cstr(data[spos : spos+16])
				sgName := cstr(data[spos+16 : spos+32])
				addr := binary.LittleEndian.Uint64(data[spos+32:spos+40]) + slide
				size := binary.LittleEndian.Uint64(data[spos+40 : spos+48])
				off := binary.LittleEndian.Uint32(data[spos+48 : spos+52])
				img.Sections[sgName+","+scName] = Section{
					SegName: sgName, Name: scName, Addr: addr, Size: size, Offset: off,
				}
				spos += 80
			}
		case 0x21, 0x2c: // LC_ENCRYPTION_INFO / LC_ENCRYPTION_INFO_64
			minSz := uint64(20)
			if cmd == 0x2c {
				minSz = 24
			}
			if cmdsize < minSz {
				return nil, fmt.Errorf("truncated LC_ENCRYPTION_INFO")
			}
			cryptid := binary.LittleEndian.Uint32(data[pos+16 : pos+20])
			if cryptid != 0 {
				return nil, fmt.Errorf("FairPlay DRM encrypted IPA (cryptid=%d): App Store binary __TEXT is hardware-encrypted and cannot run outside iOS. Please provide a decrypted IPA (cryptid=0)", cryptid)
			}
		case 0x80000028: // LC_MAIN
			if cmdsize < 24 {
				return nil, fmt.Errorf("truncated LC_MAIN")
			}
			entryOff = binary.LittleEndian.Uint64(data[pos+8 : pos+16])
			hasEntryOff = true
		case 0x05: // LC_UNIXTHREAD (ARM_THREAD_STATE64: flavor=6, count=68, x0..x28, fp, lr, sp, pc at pos+16+32*8)
			if cmdsize >= 16+33*8 {
				flavor := binary.LittleEndian.Uint32(data[pos+8 : pos+12])
				if flavor == 6 {
					unixThreadPC = binary.LittleEndian.Uint64(data[pos+16+32*8:pos+16+33*8]) + slide
				}
			}
		case 0x80000034: // LC_DYLD_CHAINED_FIXUPS
			if cmdsize < 16 {
				return nil, fmt.Errorf("truncated LC_DYLD_CHAINED_FIXUPS command")
			}
			cfOff = binary.LittleEndian.Uint32(data[pos+8 : pos+12])
			cfSize = binary.LittleEndian.Uint32(data[pos+12 : pos+16])
		case 0x22, 0x80000022: // LC_DYLD_INFO / LC_DYLD_INFO_ONLY
			if cmdsize < 48 {
				return nil, fmt.Errorf("truncated LC_DYLD_INFO command")
			}
			hasDyldInfo = true
			rebaseOff = binary.LittleEndian.Uint32(data[pos+8 : pos+12])
			rebaseSize = binary.LittleEndian.Uint32(data[pos+12 : pos+16])
			bindOff = binary.LittleEndian.Uint32(data[pos+16 : pos+20])
			bindSize = binary.LittleEndian.Uint32(data[pos+20 : pos+24])
			weakBindOff = binary.LittleEndian.Uint32(data[pos+24 : pos+28])
			weakBindSize = binary.LittleEndian.Uint32(data[pos+28 : pos+32])
			lazyBindOff = binary.LittleEndian.Uint32(data[pos+32 : pos+36])
			lazyBindSize = binary.LittleEndian.Uint32(data[pos+36 : pos+40])
		case 0x0c, 0x80000018, 0x18, 0x8000001f: // LC_LOAD_DYLIB / WEAK / REEXPORT / UPWARD
			if cmdsize < 24 {
				return nil, fmt.Errorf("truncated LC_LOAD_DYLIB command")
			}
			so := uint64(binary.LittleEndian.Uint32(data[pos+8 : pos+12]))
			if so >= 12 && so < cmdsize {
				img.Dylibs = append(img.Dylibs, cstr(data[pos+so:cmdLimit]))
			}
		}
		pos = cmdLimit
	}

	if hasEntryOff {
		img.EntryPoint = img.BaseAddr + entryOff
	} else if unixThreadPC != 0 {
		img.EntryPoint = unixThreadPC
	} else {
		img.EntryPoint = img.BaseAddr
	}

	if cfOff != 0 && cfSize != 0 {
		if err := applyChainedFixups(data, cfOff, cfSize, slide, img, m, resolveData); err != nil {
			return nil, err
		}
	} else if hasDyldInfo {
		if err := applyDyldInfo(data, segs, slide, rebaseOff, rebaseSize, bindOff, bindSize, weakBindOff, weakBindSize, lazyBindOff, lazyBindSize, img, m, resolveData); err != nil {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("missing LC_DYLD_CHAINED_FIXUPS or LC_DYLD_INFO_ONLY")
	}

	// Parse __TEXT,__init_offsets or __DATA/__DATA_CONST,__mod_init_func AFTER rebasing
	if sec, ok := img.Sections["__TEXT,__init_offsets"]; ok && sec.Size <= maxSegmentVMSize {
		for o := uint64(0); o+4 <= sec.Size; o += 4 {
			rel := m.Read32(sec.Addr + o)
			img.InitFuncs = append(img.InitFuncs, img.BaseAddr+uint64(rel))
		}
	} else {
		for _, secName := range []string{"__DATA_CONST,__mod_init_func", "__DATA,__mod_init_func"} {
			if sec, ok := img.Sections[secName]; ok && sec.Size <= maxSegmentVMSize {
				for o := uint64(0); o+8 <= sec.Size; o += 8 {
					fn := m.Read64(sec.Addr + o)
					if fn != 0 {
						img.InitFuncs = append(img.InitFuncs, fn)
					}
				}
			}
		}
	}

	return img, nil
}

func internImport(img *Image, symName string, libOrd int, weak bool) *ImportSym {
	if existing, ok := img.ImportBySym[symName]; ok {
		return existing
	}
	libName := ""
	if libOrd > 0 && libOrd <= len(img.Dylibs) {
		parts := strings.Split(img.Dylibs[libOrd-1], "/")
		libName = parts[len(parts)-1]
	}
	id := uint32(len(img.Imports))
	sym := &ImportSym{
		ID:         id,
		Name:       symName,
		LibOrdinal: libOrd,
		LibName:    libName,
		Weak:       weak,
		Trampoline: mem.ImportBase + uint64(id)*4,
	}
	img.Imports = append(img.Imports, sym)
	img.ImportByID[id] = sym
	img.ImportBySym[symName] = sym
	return sym
}

func applyChainedFixups(data []byte, cfOff, cfSize uint32, slide uint64, img *Image, m *mem.Memory, resolveData func(sym *ImportSym) (uint64, bool)) error {
	if cfSize < 28 || !sliceBoundsOK(uint64(cfOff), uint64(cfSize), uint64(len(data))) {
		return fmt.Errorf("truncated LC_DYLD_CHAINED_FIXUPS")
	}
	cf := data[cfOff : uint64(cfOff)+uint64(cfSize)]
	cfLen := uint64(len(cf))
	startsOff := uint64(binary.LittleEndian.Uint32(cf[4:8]))
	impOff := uint64(binary.LittleEndian.Uint32(cf[8:12]))
	symOff := uint64(binary.LittleEndian.Uint32(cf[12:16]))
	impCnt := uint64(binary.LittleEndian.Uint32(cf[16:20]))
	impFmt := binary.LittleEndian.Uint32(cf[20:24])

	var impEntrySz uint64
	switch impFmt {
	case 1:
		impEntrySz = 4
	case 2:
		impEntrySz = 8
	case 3:
		impEntrySz = 16
	default:
		return fmt.Errorf("unsupported chained import format %d", impFmt)
	}
	if impCnt > 1_000_000 || !sliceBoundsOK(impOff, impCnt*impEntrySz, cfLen) {
		return fmt.Errorf("chained imports table out of bounds (count=%d)", impCnt)
	}

	impAddends := make([]int64, impCnt)
	for i := uint64(0); i < impCnt; i++ {
		var libOrd int
		var weak bool
		var nameOff uint64
		var addend int64
		entryBase := impOff + i*impEntrySz
		switch impFmt {
		case 1: // DYLD_CHAINED_IMPORT (4 bytes)
			w := binary.LittleEndian.Uint32(cf[entryBase : entryBase+4])
			libOrd = int(int8(w & 0xff))
			weak = ((w >> 8) & 1) != 0
			nameOff = uint64((w >> 9) & 0x7fffff)
		case 2: // DYLD_CHAINED_IMPORT_ADDEND (8 bytes)
			w := binary.LittleEndian.Uint32(cf[entryBase : entryBase+4])
			libOrd = int(int8(w & 0xff))
			weak = ((w >> 8) & 1) != 0
			nameOff = uint64((w >> 9) & 0x7fffff)
			addend = int64(int32(binary.LittleEndian.Uint32(cf[entryBase+4 : entryBase+8])))
		case 3: // DYLD_CHAINED_IMPORT_ADDEND64 (16 bytes)
			w := binary.LittleEndian.Uint64(cf[entryBase : entryBase+8])
			libOrd = int(int16(w & 0xffff))
			weak = ((w >> 16) & 1) != 0
			nameOff = (w >> 32) & 0xffffffff
			addend = int64(binary.LittleEndian.Uint64(cf[entryBase+8 : entryBase+16]))
		}
		impAddends[i] = addend
		symName := ""
		if sliceBoundsOK(symOff, nameOff, cfLen) && symOff+nameOff < cfLen {
			symName = cstr(cf[symOff+nameOff:])
		}
		libName := ""
		if libOrd > 0 && libOrd <= len(img.Dylibs) {
			parts := strings.Split(img.Dylibs[libOrd-1], "/")
			libName = parts[len(parts)-1]
		}
		id := uint32(i)
		sym := &ImportSym{
			ID:         id,
			Name:       symName,
			LibOrdinal: libOrd,
			LibName:    libName,
			Weak:       weak,
			Trampoline: mem.ImportBase + i*4,
		}
		img.Imports = append(img.Imports, sym)
		img.ImportByID[id] = sym
		img.ImportBySym[symName] = sym
	}

	resolveOrd := func(ordinal uint32, inlineAddend int64) uint64 {
		sym := img.ImportByID[ordinal]
		if sym == nil {
			return 0
		}
		val := sym.Trampoline
		if resolveData != nil {
			if custom, ok := resolveData(sym); ok {
				val = custom
			}
		}
		totalAddend := inlineAddend
		if uint64(ordinal) < uint64(len(impAddends)) {
			totalAddend += impAddends[ordinal]
		}
		return uint64(int64(val) + totalAddend)
	}

	walkChain := func(cur, pageLimit uint64, ptrFmt uint16) error {
		maxSteps := (pageLimit-cur)/4 + 2
		for step := uint64(0); step < maxSteps; step++ {
			raw := m.Read64(cur)
			var next uint64
			switch ptrFmt {
			case 6: // DYLD_CHAINED_PTR_64_OFFSET
				isBind := (raw >> 63) & 1
				next = ((raw >> 51) & 0xfff) * 4
				if isBind == 1 {
					ordinal := uint32(raw & 0xffffff)
					addend := int64((raw >> 24) & 0xff) // unsigned 8-bit addend
					m.Write64(cur, resolveOrd(ordinal, addend))
				} else {
					target := raw & 0xfffffffff
					high8 := ((raw >> 36) & 0xff) << 56
					m.Write64(cur, (img.BaseAddr+target)|high8)
				}
			case 2: // DYLD_CHAINED_PTR_64
				isBind := (raw >> 63) & 1
				next = ((raw >> 51) & 0xfff) * 4
				if isBind == 1 {
					ordinal := uint32(raw & 0xffffff)
					addend := int64((raw >> 24) & 0xff) // unsigned 8-bit addend
					m.Write64(cur, resolveOrd(ordinal, addend))
				} else {
					target := raw & 0xfffffffff
					high8 := ((raw >> 36) & 0xff) << 56
					m.Write64(cur, (target+slide)|high8)
				}
			case 1, 7, 12: // DYLD_CHAINED_PTR_ARM64E / USERLAND / USERLAND24 (8-byte stride)
				isAuth := (raw >> 63) & 1
				isBind := (raw >> 62) & 1
				next = ((raw >> 51) & 0x7ff) * 8
				if isBind == 1 {
					var ordinal uint32
					if ptrFmt == 12 {
						ordinal = uint32(raw & 0xffffff)
					} else {
						ordinal = uint32(raw & 0xffff)
					}
					var addend int64
					if isAuth == 0 {
						a19 := int64((raw >> 32) & 0x7ffff)
						if (a19 & 0x40000) != 0 {
							a19 |= ^int64(0x7ffff)
						}
						addend = a19
					}
					m.Write64(cur, resolveOrd(ordinal, addend))
				} else if isAuth == 1 {
					target := raw & 0xffffffff
					m.Write64(cur, img.BaseAddr+target)
				} else {
					target := raw & 0x7ffffffffff
					high8 := ((raw >> 43) & 0xff) << 56
					if ptrFmt == 1 {
						m.Write64(cur, (target+slide)|high8)
					} else {
						m.Write64(cur, (img.BaseAddr+target)|high8)
					}
				}
			default:
				return fmt.Errorf("unsupported pointer format %d", ptrFmt)
			}
			if next == 0 {
				return nil
			}
			cur += next
			if cur >= pageLimit {
				return fmt.Errorf("chained fixup pointer stepped outside page")
			}
		}
		return fmt.Errorf("chained fixup cycle detected")
	}

	if !sliceBoundsOK(startsOff, 4, cfLen) {
		return fmt.Errorf("chained starts_in_image out of bounds")
	}
	segCount := uint64(binary.LittleEndian.Uint32(cf[startsOff : startsOff+4]))
	if segCount > 4096 || !sliceBoundsOK(startsOff+4, segCount*4, cfLen) {
		return fmt.Errorf("chained starts_in_image seg_count out of bounds (%d)", segCount)
	}
	for si := uint64(0); si < segCount; si++ {
		so := uint64(binary.LittleEndian.Uint32(cf[startsOff+4+si*4 : startsOff+8+si*4]))
		if so == 0 {
			continue
		}
		if !sliceBoundsOK(startsOff, so, cfLen) {
			return fmt.Errorf("chained starts_in_segment offset out of bounds")
		}
		p := startsOff + so
		if !sliceBoundsOK(p, 22, cfLen) {
			return fmt.Errorf("truncated dyld_chained_starts_in_segment")
		}
		segStructSize := uint64(binary.LittleEndian.Uint32(cf[p : p+4]))
		pageSize := uint64(binary.LittleEndian.Uint16(cf[p+4 : p+6]))
		ptrFmt := binary.LittleEndian.Uint16(cf[p+6 : p+8])
		segOff := binary.LittleEndian.Uint64(cf[p+8 : p+16])
		pageCnt := uint64(binary.LittleEndian.Uint16(cf[p+20 : p+22]))
		if pageSize == 0 || !sliceBoundsOK(p+22, pageCnt*2, cfLen) {
			return fmt.Errorf("invalid dyld_chained_starts_in_segment page table")
		}
		segTableLimit := cfLen
		if segStructSize >= 22 && sliceBoundsOK(p, segStructSize, cfLen) {
			segTableLimit = p + segStructSize
		}

		for pi := uint64(0); pi < pageCnt; pi++ {
			pageStart := binary.LittleEndian.Uint16(cf[p+22+pi*2 : p+24+pi*2])
			if pageStart == 0xFFFF {
				continue
			}
			pageBase := img.BaseAddr + segOff + pi*pageSize
			pageLimit := pageBase + pageSize
			if (pageStart & 0x8000) != 0 { // DYLD_CHAINED_PTR_START_MULTI
				ovIdx := uint64(pageStart & 0x7fff)
				for guard := uint64(0); guard < 1024; guard++ {
					entryOff := p + 22 + (ovIdx+guard)*2
					if !sliceBoundsOK(entryOff, 2, segTableLimit) {
						return fmt.Errorf("chained multi-start overflow index out of bounds")
					}
					sub := binary.LittleEndian.Uint16(cf[entryOff : entryOff+2])
					subOff := uint64(sub & 0x7fff)
					if subOff >= pageSize {
						return fmt.Errorf("chained multi-start offset %d >= pageSize %d", subOff, pageSize)
					}
					if err := walkChain(pageBase+subOff, pageLimit, ptrFmt); err != nil {
						return err
					}
					if (sub & 0x8000) != 0 {
						break
					}
				}
				continue
			}
			if uint64(pageStart) >= pageSize {
				return fmt.Errorf("chained page_start %d >= pageSize %d", pageStart, pageSize)
			}
			if err := walkChain(pageBase+uint64(pageStart), pageLimit, ptrFmt); err != nil {
				return err
			}
		}
	}
	return nil
}

func readULEB128(b []byte, pos *int) (uint64, bool) {
	var res uint64
	var shift uint
	for *pos < len(b) {
		c := b[*pos]
		*pos++
		if shift >= 64 {
			return 0, false
		}
		res |= uint64(c&0x7f) << shift
		if (c & 0x80) == 0 {
			return res, true
		}
		shift += 7
	}
	return 0, false
}

func readSLEB128(b []byte, pos *int) (int64, bool) {
	var res int64
	var shift uint
	for *pos < len(b) {
		c := b[*pos]
		*pos++
		if shift >= 64 {
			return 0, false
		}
		res |= int64(c&0x7f) << shift
		shift += 7
		if (c & 0x80) == 0 {
			if shift < 64 && (c&0x40) != 0 {
				res |= -1 << shift
			}
			return res, true
		}
	}
	return 0, false
}

type dyldBindMode int

const (
	dyldBindNormal dyldBindMode = iota
	dyldBindLazy
	dyldBindWeak
)

func applyDyldInfo(data []byte, segs []segInfo, slide uint64, rebaseOff, rebaseSize, bindOff, bindSize, weakOff, weakSize, lazyOff, lazySize uint32, img *Image, m *mem.Memory, resolveData func(sym *ImportSym) (uint64, bool)) error {
	total := uint64(len(data))
	checkSlot := func(segIdx int, segOff uint64) (uint64, uint64, error) {
		if segIdx < 0 || segIdx >= len(segs) {
			return 0, 0, fmt.Errorf("dyld opcode segment index %d out of range", segIdx)
		}
		sg := segs[segIdx]
		if sg.name == "__PAGEZERO" || sg.vmsize == 0 || sg.vmsize > (512<<20) {
			return 0, 0, fmt.Errorf("dyld opcode targets unmapped segment %s", sg.name)
		}
		if !sliceBoundsOK(segOff, 8, sg.vmsize) {
			return 0, 0, fmt.Errorf("dyld opcode offset 0x%x out of bounds for segment %s (size 0x%x)", segOff, sg.name, sg.vmsize)
		}
		return sg.vmaddr + segOff, sg.vmsize, nil
	}

	// 1. Rebase stream (only needs work when slide != 0)
	if rebaseOff != 0 && rebaseSize != 0 {
		if !sliceBoundsOK(uint64(rebaseOff), uint64(rebaseSize), total) {
			return fmt.Errorf("truncated rebase stream")
		}
		if slide != 0 {
			rb := data[rebaseOff : uint64(rebaseOff)+uint64(rebaseSize)]
			pos := 0
			segIdx := 0
			var segOff uint64
			done := false
			for !done && pos < len(rb) {
				op := rb[pos] & 0xf0
				imm := rb[pos] & 0x0f
				pos++
				switch op {
				case 0x00: // REBASE_OPCODE_DONE
					done = true
				case 0x10: // REBASE_OPCODE_SET_TYPE_IMM
				case 0x20: // REBASE_OPCODE_SET_SEGMENT_AND_OFFSET_ULEB
					segIdx = int(imm)
					v, ok := readULEB128(rb, &pos)
					if !ok {
						return fmt.Errorf("malformed ULEB128 in rebase stream")
					}
					segOff = v
				case 0x30: // REBASE_OPCODE_ADD_ADDR_ULEB
					v, ok := readULEB128(rb, &pos)
					if !ok {
						return fmt.Errorf("malformed ULEB128 in rebase stream")
					}
					segOff += v
				case 0x40: // REBASE_OPCODE_ADD_ADDR_IMM_SCALED
					segOff += uint64(imm) * 8
				case 0x50: // REBASE_OPCODE_DO_REBASE_IMM_TIMES
					for k := byte(0); k < imm; k++ {
						addr, _, err := checkSlot(segIdx, segOff)
						if err != nil {
							return err
						}
						m.Write64(addr, m.Read64(addr)+slide)
						segOff += 8
					}
				case 0x60: // REBASE_OPCODE_DO_REBASE_ULEB_TIMES
					cnt, ok := readULEB128(rb, &pos)
					if !ok {
						return fmt.Errorf("malformed ULEB128 count in rebase stream")
					}
					if cnt > 0 {
						_, segLim, err := checkSlot(segIdx, segOff)
						if err != nil || cnt > (segLim-segOff)/8 {
							return fmt.Errorf("rebase repeat count %d exceeds segment bounds", cnt)
						}
						for k := uint64(0); k < cnt; k++ {
							addr := segs[segIdx].vmaddr + segOff
							m.Write64(addr, m.Read64(addr)+slide)
							segOff += 8
						}
					}
				case 0x70: // REBASE_OPCODE_DO_REBASE_ADD_ADDR_ULEB
					delta, ok := readULEB128(rb, &pos)
					if !ok {
						return fmt.Errorf("malformed ULEB128 delta in rebase stream")
					}
					addr, _, err := checkSlot(segIdx, segOff)
					if err != nil {
						return err
					}
					m.Write64(addr, m.Read64(addr)+slide)
					segOff += delta + 8
				case 0x80: // REBASE_OPCODE_DO_REBASE_ULEB_TIMES_SKIPPING_ULEB
					cnt, ok1 := readULEB128(rb, &pos)
					skip, ok2 := readULEB128(rb, &pos)
					if !ok1 || !ok2 {
						return fmt.Errorf("malformed ULEB128 in rebase skip stream")
					}
					stride := skip + 8
					if stride < 8 {
						return fmt.Errorf("rebase stride overflow")
					}
					if cnt > 0 {
						_, segLim, err := checkSlot(segIdx, segOff)
						if err != nil || (cnt-1) > (segLim-segOff-8)/stride {
							return fmt.Errorf("rebase skip count %d exceeds segment bounds", cnt)
						}
						for k := uint64(0); k < cnt; k++ {
							addr := segs[segIdx].vmaddr + segOff
							m.Write64(addr, m.Read64(addr)+slide)
							segOff += stride
						}
					}
				}
			}
		}
	}

	// 2. Bind, Lazy-Bind, and Weak-Bind opcode streams
	runBindStream := func(off, sz uint32, mode dyldBindMode) error {
		if off == 0 || sz == 0 {
			return nil
		}
		if !sliceBoundsOK(uint64(off), uint64(sz), total) {
			return fmt.Errorf("truncated bind stream")
		}
		bs := data[off : uint64(off)+uint64(sz)]
		pos := 0
		segIdx := 0
		var segOff uint64
		var libOrd int
		var symName string
		var weak bool
		var nonWeakDef bool
		var addend int64
		doBind := func() error {
			if symName == "" || (mode == dyldBindWeak && nonWeakDef) {
				return nil
			}
			targetAddr, _, err := checkSlot(segIdx, segOff)
			if err != nil {
				return err
			}
			if mode == dyldBindWeak {
				// Preserve already-rebased in-image weak definitions (C++ vtables, RTTI, inline templates)
				// unless the host explicitly overrides a known external data symbol.
				existing := m.Read64(targetAddr)
				if existing != 0 {
					if resolveData == nil {
						return nil
					}
					probe := &ImportSym{Name: symName, LibOrdinal: libOrd, Weak: true}
					custom, hasCustom := resolveData(probe)
					if !hasCustom {
						return nil
					}
					m.Write64(targetAddr, uint64(int64(custom)+addend))
					return nil
				}
			}
			sym := internImport(img, symName, libOrd, weak || mode == dyldBindWeak)
			val := sym.Trampoline
			if resolveData != nil {
				if custom, ok := resolveData(sym); ok {
					val = custom
				}
			}
			m.Write64(targetAddr, uint64(int64(val)+addend))
			return nil
		}
		for pos < len(bs) {
			op := bs[pos] & 0xf0
			imm := bs[pos] & 0x0f
			pos++
			switch op {
			case 0x00: // BIND_OPCODE_DONE
				if mode != dyldBindLazy {
					return nil
				}
				addend = 0
			case 0x10: // BIND_OPCODE_SET_DYLIB_ORDINAL_IMM
				libOrd = int(imm)
			case 0x20: // BIND_OPCODE_SET_DYLIB_ORDINAL_ULEB
				v, ok := readULEB128(bs, &pos)
				if !ok {
					return fmt.Errorf("malformed dylib ordinal ULEB128")
				}
				libOrd = int(v)
			case 0x30: // BIND_OPCODE_SET_DYLIB_SPECIAL_IMM
				if imm == 0 {
					libOrd = 0
				} else {
					libOrd = int(int8(0xf0 | imm))
				}
			case 0x40: // BIND_OPCODE_SET_SYMBOL_TRAILING_FLAGS_IMM
				weak = (imm & 0x1) != 0
				nonWeakDef = (imm & 0x8) != 0
				start := pos
				for pos < len(bs) && bs[pos] != 0 {
					pos++
				}
				symName = string(bs[start:pos])
				if pos < len(bs) {
					pos++
				}
			case 0x50: // BIND_OPCODE_SET_TYPE_IMM
			case 0x60: // BIND_OPCODE_SET_ADDEND_SLEB
				v, ok := readSLEB128(bs, &pos)
				if !ok {
					return fmt.Errorf("malformed bind addend SLEB128")
				}
				addend = v
			case 0x70: // BIND_OPCODE_SET_SEGMENT_AND_OFFSET_ULEB
				segIdx = int(imm)
				v, ok := readULEB128(bs, &pos)
				if !ok {
					return fmt.Errorf("malformed bind segment offset ULEB128")
				}
				segOff = v
			case 0x80: // BIND_OPCODE_ADD_ADDR_ULEB
				v, ok := readULEB128(bs, &pos)
				if !ok {
					return fmt.Errorf("malformed bind addr delta ULEB128")
				}
				segOff += v
			case 0x90: // BIND_OPCODE_DO_BIND
				if err := doBind(); err != nil {
					return err
				}
				segOff += 8
			case 0xA0: // BIND_OPCODE_DO_BIND_ADD_ADDR_ULEB
				delta, ok := readULEB128(bs, &pos)
				if !ok {
					return fmt.Errorf("malformed bind post-delta ULEB128")
				}
				if err := doBind(); err != nil {
					return err
				}
				segOff += delta + 8
			case 0xB0: // BIND_OPCODE_DO_BIND_ADD_ADDR_IMM_SCALED
				if err := doBind(); err != nil {
					return err
				}
				segOff += uint64(imm)*8 + 8
			case 0xC0: // BIND_OPCODE_DO_BIND_ULEB_TIMES_SKIPPING_ULEB
				cnt, ok1 := readULEB128(bs, &pos)
				skip, ok2 := readULEB128(bs, &pos)
				if !ok1 || !ok2 {
					return fmt.Errorf("malformed bind repeat ULEB128")
				}
				stride := skip + 8
				if stride < 8 {
					return fmt.Errorf("bind stride overflow")
				}
				if cnt > 0 {
					_, segLim, err := checkSlot(segIdx, segOff)
					if err != nil || (cnt-1) > (segLim-segOff-8)/stride {
						return fmt.Errorf("bind repeat count %d exceeds segment bounds", cnt)
					}
					for k := uint64(0); k < cnt; k++ {
						if err := doBind(); err != nil {
							return err
						}
						segOff += stride
					}
				}
			}
		}
		return nil
	}

	if err := runBindStream(bindOff, bindSize, dyldBindNormal); err != nil {
		return err
	}
	if err := runBindStream(lazyOff, lazySize, dyldBindLazy); err != nil {
		return err
	}
	if err := runBindStream(weakOff, weakSize, dyldBindWeak); err != nil {
		return err
	}
	return nil
}
