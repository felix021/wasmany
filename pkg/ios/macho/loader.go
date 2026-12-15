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

func cstr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// Load parses an ARM64 Mach-O binary, maps segments into m, resolves LC_DYLD_CHAINED_FIXUPS,
// and assigns trampoline addresses for every external symbol.
// resolveExternal allows overriding the bound pointer value (e.g., for _OBJC_CLASS_$_* or data symbols).
func Load(data []byte, m *mem.Memory, resolveData func(sym *ImportSym) (uint64, bool)) (*Image, error) {
	if len(data) < 32 {
		return nil, fmt.Errorf("macho too small")
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != 0xfeedfacf {
		return nil, fmt.Errorf("unsupported Mach-O magic: 0x%x (expected 0xfeedfacf arm64)", magic)
	}
	ncmds := binary.LittleEndian.Uint32(data[16:20])

	img := &Image{
		BaseAddr:    mem.ImageBase,
		Sections:    make(map[string]Section),
		ImportByID:  make(map[uint32]*ImportSym),
		ImportBySym: make(map[string]*ImportSym),
	}

	type segInfo struct {
		name    string
		vmaddr  uint64
		vmsize  uint64
		fileoff uint64
		fsize   uint64
	}
	var segs []segInfo
	var entryOff uint64
	var cfOff, cfSize uint32

	pos := uint32(32)
	for i := uint32(0); i < ncmds; i++ {
		cmd := binary.LittleEndian.Uint32(data[pos : pos+4])
		cmdsize := binary.LittleEndian.Uint32(data[pos+4 : pos+8])
		switch cmd {
		case 0x19: // LC_SEGMENT_64
			name := cstr(data[pos+8 : pos+24])
			vmaddr := binary.LittleEndian.Uint64(data[pos+24 : pos+32])
			vmsize := binary.LittleEndian.Uint64(data[pos+32 : pos+40])
			fileoff := binary.LittleEndian.Uint64(data[pos+40 : pos+48])
			fsize := binary.LittleEndian.Uint64(data[pos+48 : pos+56])
			nsects := binary.LittleEndian.Uint32(data[pos+64 : pos+68])
			segs = append(segs, segInfo{name, vmaddr, vmsize, fileoff, fsize})
			if name == "__TEXT" {
				img.BaseAddr = vmaddr
			}
			if name != "__PAGEZERO" && vmsize > 0 {
				buf := make([]byte, vmsize)
				if fsize > 0 && fileoff+fsize <= uint64(len(data)) {
					copy(buf, data[fileoff:fileoff+fsize])
				}
				m.Map(vmaddr, buf, name)
			}
			spos := pos + 72
			for s := uint32(0); s < nsects; s++ {
				scName := cstr(data[spos : spos+16])
				sgName := cstr(data[spos+16 : spos+32])
				addr := binary.LittleEndian.Uint64(data[spos+32 : spos+40])
				size := binary.LittleEndian.Uint64(data[spos+40 : spos+48])
				off := binary.LittleEndian.Uint32(data[spos+48 : spos+52])
				img.Sections[sgName+","+scName] = Section{
					SegName: sgName, Name: scName, Addr: addr, Size: size, Offset: off,
				}
				spos += 80
			}
		case 0x21, 0x2c: // LC_ENCRYPTION_INFO / LC_ENCRYPTION_INFO_64
			if int(pos)+20 <= len(data) {
				cryptid := binary.LittleEndian.Uint32(data[pos+16 : pos+20])
				if cryptid != 0 {
					return nil, fmt.Errorf("FairPlay DRM encrypted IPA (cryptid=%d): App Store binary __TEXT is hardware-encrypted and cannot run outside iOS. Please provide a decrypted IPA (cryptid=0)", cryptid)
				}
			}
		case 0x80000028: // LC_MAIN
			entryOff = binary.LittleEndian.Uint64(data[pos+8 : pos+16])
		case 0x80000034: // LC_DYLD_CHAINED_FIXUPS
			cfOff = binary.LittleEndian.Uint32(data[pos+8 : pos+12])
			cfSize = binary.LittleEndian.Uint32(data[pos+12 : pos+16])
		case 0x0c, 0x80000018, 0x18, 0x8000001f: // LC_LOAD_DYLIB / WEAK / REEXPORT
			so := binary.LittleEndian.Uint32(data[pos+8 : pos+12])
			if pos+so < pos+cmdsize {
				img.Dylibs = append(img.Dylibs, cstr(data[pos+so:pos+cmdsize]))
			}
		}
		pos += cmdsize
	}

	img.EntryPoint = img.BaseAddr + entryOff

	// Parse __TEXT,__init_offsets if present
	if sec, ok := img.Sections["__TEXT,__init_offsets"]; ok {
		for o := uint64(0); o+4 <= sec.Size; o += 4 {
			rel := m.Read32(sec.Addr + o)
			img.InitFuncs = append(img.InitFuncs, img.BaseAddr+uint64(rel))
		}
	}

	if cfOff == 0 || cfSize == 0 {
		return nil, fmt.Errorf("missing LC_DYLD_CHAINED_FIXUPS")
	}

	// Apply LC_DYLD_CHAINED_FIXUPS
	cf := data[cfOff : cfOff+cfSize]
	startsOff := binary.LittleEndian.Uint32(cf[4:8])
	impOff := binary.LittleEndian.Uint32(cf[8:12])
	symOff := binary.LittleEndian.Uint32(cf[12:16])
	impCnt := binary.LittleEndian.Uint32(cf[16:20])
	impFmt := binary.LittleEndian.Uint32(cf[20:24])

	for i := uint32(0); i < impCnt; i++ {
		var libOrd int
		var weak bool
		var nameOff uint32
		switch impFmt {
		case 1: // DYLD_CHAINED_IMPORT
			w := binary.LittleEndian.Uint32(cf[impOff+i*4 : impOff+i*4+4])
			libOrd = int(int8(w & 0xff))
			weak = ((w >> 8) & 1) != 0
			nameOff = (w >> 9) & 0x7fffff
		case 2: // DYLD_CHAINED_IMPORT_ADDEND
			w := binary.LittleEndian.Uint32(cf[impOff+i*8 : impOff+i*8+4])
			libOrd = int(int8(w & 0xff))
			weak = ((w >> 8) & 1) != 0
			nameOff = (w >> 9) & 0x7fffff
		default:
			return nil, fmt.Errorf("unsupported chained import format %d", impFmt)
		}
		symName := cstr(cf[symOff+nameOff:])
		libName := ""
		if libOrd > 0 && libOrd <= len(img.Dylibs) {
			parts := strings.Split(img.Dylibs[libOrd-1], "/")
			libName = parts[len(parts)-1]
		}
		sym := &ImportSym{
			ID:         i,
			Name:       symName,
			LibOrdinal: libOrd,
			LibName:    libName,
			Weak:       weak,
			Trampoline: mem.ImportBase + uint64(i)*4,
		}
		img.Imports = append(img.Imports, sym)
		img.ImportByID[i] = sym
		img.ImportBySym[symName] = sym
	}

	// Walk segments & pages in dyld_chained_starts_in_image
	segCount := binary.LittleEndian.Uint32(cf[startsOff : startsOff+4])
	for si := uint32(0); si < segCount; si++ {
		so := binary.LittleEndian.Uint32(cf[startsOff+4+si*4 : startsOff+8+si*4])
		if so == 0 {
			continue
		}
		p := startsOff + so
		pageSize := uint64(binary.LittleEndian.Uint16(cf[p+4 : p+6]))
		ptrFmt := binary.LittleEndian.Uint16(cf[p+6 : p+8])
		segOff := binary.LittleEndian.Uint64(cf[p+8 : p+16])
		pageCnt := binary.LittleEndian.Uint16(cf[p+20 : p+22])

		for pi := uint16(0); pi < pageCnt; pi++ {
			pageStart := binary.LittleEndian.Uint16(cf[p+22+uint32(pi)*2 : p+24+uint32(pi)*2])
			if pageStart == 0xFFFF {
				continue
			}
			cur := img.BaseAddr + segOff + uint64(pi)*pageSize + uint64(pageStart)
			for {
				raw := m.Read64(cur)
				var next uint64
				switch ptrFmt {
				case 6: // DYLD_CHAINED_PTR_64_OFFSET
					isBind := (raw >> 63) & 1
					next = ((raw >> 51) & 0xfff) * 4
					if isBind == 1 {
						ordinal := uint32(raw & 0xffffff)
						addend := int64(int8((raw >> 24) & 0xff))
						sym := img.ImportByID[ordinal]
						val := sym.Trampoline
						if resolveData != nil {
							if custom, ok := resolveData(sym); ok {
								val = custom
							}
						}
						m.Write64(cur, uint64(int64(val)+addend))
					} else {
						target := raw & 0xfffffffff // 36-bit offset from __TEXT
						m.Write64(cur, img.BaseAddr+target)
					}
				case 2: // DYLD_CHAINED_PTR_64
					isBind := (raw >> 63) & 1
					next = ((raw >> 51) & 0xfff) * 4
					if isBind == 1 {
						ordinal := uint32(raw & 0xffffff)
						addend := int64(int8((raw >> 24) & 0xff))
						sym := img.ImportByID[ordinal]
						val := sym.Trampoline
						if resolveData != nil {
							if custom, ok := resolveData(sym); ok {
								val = custom
							}
						}
						m.Write64(cur, uint64(int64(val)+addend))
					} else {
						target := raw & 0xfffffffff
						m.Write64(cur, target)
					}
				default:
					return nil, fmt.Errorf("unsupported pointer format %d", ptrFmt)
				}
				if next == 0 {
					break
				}
				cur += next
			}
		}
	}

	return img, nil
}
