package harmony

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

// PandaFile represents a parsed HarmonyOS ArkCompiler Panda bytecode file (.abc).
type PandaFile struct {
	Version         [4]uint8
	FileSize        uint32
	NumClasses      uint32
	Classes         []PandaClass
	Pages           []string
	Imports         []string
	RawData         []byte
	regions         []pandaIdxRegion
	methodsByOffset map[uint32]*PandaMethod
	classesByName   map[string]int
}

func (pf *PandaFile) resolveEntity(callerOff uint32, idx uint16) uint32 {
	data := pf.RawData
	for _, rg := range pf.regions {
		if callerOff >= rg.start && callerOff < rg.end {
			if uint32(idx) < rg.methodCount {
				pos := uint64(rg.methodOff) + uint64(idx)*4
				if pos+4 <= uint64(len(data)) {
					return binary.LittleEndian.Uint32(data[pos : pos+4])
				}
			}
		}
	}
	if len(pf.regions) > 0 && uint32(idx) < pf.regions[0].methodCount {
		pos := uint64(pf.regions[0].methodOff) + uint64(idx)*4
		if pos+4 <= uint64(len(data)) {
			return binary.LittleEndian.Uint32(data[pos : pos+4])
		}
	}
	return 0
}

type PandaClass struct {
	module       *PandaFile
	body         int
	moduleRecord uint32
	decoded      bool
	Name         string
	CleanName    string
	Offset       uint32
	NumFields    int
	NumMethods   int
	Methods      []PandaMethod
}

type PandaMethod struct {
	module     *PandaFile
	classIndex int
	Name       string
	MethodOff  uint32
	CodeOffset uint32
	NumVRegs   int
	NumArgs    int
	CodeSize   int
	Code       []byte
	Strings    []string
	UIOps      []string
}

type pandaIdxRegion struct {
	start       uint32
	end         uint32
	classCount  uint32
	classOff    uint32
	methodCount uint32
	methodOff   uint32
}

// IsPandaABC checks the 8-byte "PANDA\0\0\0" header magic.
func IsPandaABC(data []byte) bool {
	return len(data) >= 60 && string(data[:8]) == "PANDA\x00\x00\x00"
}

// ParsePandaABC parses an ArkTS Panda .abc bytecode binary (supporting Ark v9..v13+).
func ParsePandaABC(data []byte) (*PandaFile, error) {
	if !IsPandaABC(data) {
		return nil, fmt.Errorf("harmony: invalid Panda .abc magic")
	}
	pf := &PandaFile{RawData: data}
	copy(pf.Version[:], data[12:16])
	pf.FileSize = binary.LittleEndian.Uint32(data[16:20])
	foreignOff := binary.LittleEndian.Uint32(data[20:24])
	foreignSz := binary.LittleEndian.Uint32(data[24:28])
	pf.NumClasses = binary.LittleEndian.Uint32(data[28:32])
	classIdxOff := binary.LittleEndian.Uint32(data[32:36])
	numIndexes := binary.LittleEndian.Uint32(data[52:56])
	indexSecOff := binary.LittleEndian.Uint32(data[56:60])

	var regions []pandaIdxRegion
	if numIndexes > 0 && numIndexes < 4096 && uint64(indexSecOff)+uint64(numIndexes)*40 <= uint64(len(data)) {
		for i := uint32(0); i < numIndexes; i++ {
			base := int(indexSecOff) + int(i)*40
			regions = append(regions, pandaIdxRegion{
				start:       binary.LittleEndian.Uint32(data[base+0 : base+4]),
				end:         binary.LittleEndian.Uint32(data[base+4 : base+8]),
				classCount:  binary.LittleEndian.Uint32(data[base+8 : base+12]),
				classOff:    binary.LittleEndian.Uint32(data[base+12 : base+16]),
				methodCount: binary.LittleEndian.Uint32(data[base+16 : base+20]),
				methodOff:   binary.LittleEndian.Uint32(data[base+20 : base+24]),
			})
		}
	}

	pf.regions = regions

	seenPages := make(map[string]bool)
	seenImports := make(map[string]bool)

	pf.classesByName = make(map[string]int)
	maxCls := int(min(pf.NumClasses, 65536))
	seenOffsets := make(map[uint32]bool)
	for i := 0; i < maxCls; i++ {
		entPos := uint64(classIdxOff) + uint64(i)*4
		if entPos+4 > uint64(len(data)) {
			break
		}
		coff := binary.LittleEndian.Uint32(data[entPos : entPos+4])
		if coff >= uint32(len(data)) || (foreignSz > 0 && coff >= foreignOff && coff < foreignOff+foreignSz) {
			continue
		}
		if seenOffsets[coff] {
			continue
		}
		seenOffsets[coff] = true
		rawName, p := readPandaString(data, int(coff))
		if rawName == "" || p+4 > len(data) {
			continue
		}
		clean := cleanPandaClassName(rawName)
		if strings.Contains(clean, "@ohos.") {
			if !seenImports[clean] {
				seenImports[clean] = true
				pf.Imports = append(pf.Imports, clean)
			}
		}
		if idx := strings.Index(clean, "pages/"); idx >= 0 {
			pg := clean[idx:]
			if !seenPages[pg] {
				seenPages[pg] = true
				pf.Pages = append(pf.Pages, pg)
			}
		}

		p += 4                      // super_class_off
		_, p = readULEB128(data, p) // access_flags
		numFields, p := readULEB128(data, p)
		numMethods, p := readULEB128(data, p)

		cls := PandaClass{
			module:     pf,
			Name:       rawName,
			CleanName:  clean,
			Offset:     coff,
			NumFields:  int(numFields),
			NumMethods: int(numMethods),
		}

		// Only decode full method bodies for UI pages, EntryAbility, or small .abc modules
		shouldDecodeMethods := pf.NumClasses <= 32 ||
			strings.Contains(clean, "pages/") ||
			strings.Contains(clean, "EntryAbility")

		cls.body = p
		idx := len(pf.Classes)
		pf.classesByName[clean] = idx
		pf.Classes = append(pf.Classes, cls)
		if shouldDecodeMethods {
			if err := pf.decodeClass(idx); err != nil {
				return nil, err
			}
		}
	}
	return pf, nil
}

// Most application classes are never reached during startup. Decode imported
// components on demand while keeping method offsets local to this ABC file.
func (pf *PandaFile) decodeClass(index int) error {
	cls := &pf.Classes[index]
	if cls.decoded {
		return nil
	}
	data, p := pf.RawData, cls.body
	// Skip class tagged values until 0x00
	for p < len(data) {
		tag := data[p]
		p++
		if tag == 0 {
			break
		}
		switch tag {
		case 1: // interfaces
			n, next := readULEB128(data, p)
			if n > uint32((len(data)-next)/2) {
				return fmt.Errorf("harmony: truncated interface list")
			}
			p = next + 2*int(n)
		case 2: // source language
			p++
		default:
			p += 4
		}
	}
	// Skip fields
	for f := 0; f < cls.NumFields && p+8 <= len(data); f++ {
		fieldOff := binary.LittleEndian.Uint32(data[p+4:])
		p += 8 // class_idx(u16) + type_idx(u16) + name_off(u32)
		_, p = readULEB128(data, p)
		for p < len(data) {
			ft := data[p]
			p++
			if ft == 0 {
				break
			}
			if ft == 1 { // signed LEB128 has the same termination bit
				_, p = readULEB128(data, p)
			} else {
				if ft == 2 && p+4 <= len(data) {
					if key, _ := readPandaString(data, int(fieldOff)); key == "moduleRecordIdx" {
						cls.moduleRecord = binary.LittleEndian.Uint32(data[p:])
					}
				}
				p += 4
			}
		}
	}
	maxM := min(cls.NumMethods, 4096)
	for m := 0; m < maxM && p+8 <= len(data); m++ {
		mStart := uint32(p)
		p += 4 // class_idx(u16) + proto_idx(u16)
		nameOff := binary.LittleEndian.Uint32(data[p : p+4])
		p += 4
		_, p = readULEB128(data, p) // access_flags
		mName, _ := readPandaString(data, int(nameOff))
		var codeOff uint32
		for p < len(data) {
			mt := data[p]
			p++
			if mt == 0 {
				break
			}
			if mt == 1 && p+4 <= len(data) {
				codeOff = binary.LittleEndian.Uint32(data[p : p+4])
				p += 4
			} else if mt == 2 { // source language
				p++
			} else {
				p += 4
			}
		}
		pm := PandaMethod{module: pf, classIndex: index, Name: mName, MethodOff: mStart, CodeOffset: codeOff}
		if codeOff > 0 && uint64(codeOff)+4 <= uint64(len(data)) {
			vregs, qp := readULEB128(data, int(codeOff))
			args, qp := readULEB128(data, qp)
			csz, qp := readULEB128(data, qp)
			_, qp = readULEB128(data, qp) // tries_size
			pm.NumVRegs = int(vregs)
			pm.NumArgs = int(args)
			pm.CodeSize = int(csz)
			if csz <= 65536 && qp+int(csz) <= len(data) {
				pm.Code = data[qp : qp+int(csz)]
				pm.Strings, pm.UIOps = scanArkTSBytecode(data, pm.Code, mStart, pf.resolveEntity)
			}
		}
		cls.Methods = append(cls.Methods, pm)
	}

	cls.decoded = true
	if pf.methodsByOffset != nil {
		for i := range cls.Methods {
			m := &cls.Methods[i]
			pf.methodsByOffset[m.MethodOff] = m
		}
	}
	return nil
}

var arkUIComponents = map[string]bool{
	"Column": true, "Row": true, "Stack": true, "Flex": true,
	"Tabs": true, "TabContent": true, "List": true, "ListItem": true,
	"Scroll": true, "Text": true, "Span": true, "Button": true,
	"TextInput": true, "TextArea": true, "Search": true,
	"Image": true, "Toggle": true, "Slider": true, "Badge": true, "Divider": true,
	"Navigation": true, "NavRouter": true,
}

func scanArkTSBytecode(full []byte, ins []byte, callerOff uint32, resolveIdx func(uint32, uint16) uint32) (strs []string, uiOps []string) {
	seenStr := make(map[string]bool)
	seenUI := make(map[string]bool)

	recordSym := func(s string) {
		if len(s) == 0 || len(s) > 160 || !isPrintableUTF8(s) {
			return
		}
		if arkUIComponents[s] {
			if !seenUI[s] {
				seenUI[s] = true
				uiOps = append(uiOps, s)
			}
			return
		}
		if !seenStr[s] && len(strs) < 24 {
			seenStr[s] = true
			strs = append(strs, s)
		}
	}

	for len(ins) > 0 {
		width := arkWidth(ins)
		if width == 0 || len(ins) < width {
			break
		}
		pos := 0
		switch ins[0] {
		case 0x3e:
			pos = 1
		case 0x3f, 0x42, 0x43, 0x49, 0x4a, 0x7a, 0xdb, 0xdc:
			pos = 2
		case 0x41, 0x8c, 0x90, 0x91, 0x93, 0x94:
			pos = 3
		}
		if pos > 0 {
			id := binary.LittleEndian.Uint16(ins[pos:])
			if off := resolveIdx(callerOff, id); off > 0 && uint64(off) < uint64(len(full)) {
				s, _ := readPandaString(full, int(off))
				recordSym(s)
			}
		}
		ins = ins[width:]
	}
	return strs, uiOps
}

func isPrintableUTF8(s string) bool {
	for _, r := range s {
		if r == '\uFFFD' || (r < 0x20 && r != '\n' && r != '\t') {
			return false
		}
	}
	return true
}

func cleanPandaClassName(raw string) string {
	s := strings.TrimPrefix(raw, "L")
	s = strings.TrimSuffix(s, ";")
	s = strings.Trim(s, "&")
	if amp := strings.IndexByte(s, '&'); amp >= 0 {
		s = s[:amp]
	}
	return s
}

func readULEB128(buf []byte, off int) (uint32, int) {
	var res uint32
	var shift uint
	for off < len(buf) && shift < 35 {
		b := buf[off]
		off++
		res |= uint32(b&0x7f) << shift
		if (b & 0x80) == 0 {
			break
		}
		shift += 7
	}
	return res, off
}

func readPandaString(buf []byte, off int) (string, int) {
	if off <= 0 || off >= len(buf) {
		return "", off
	}
	tagLen, p := readULEB128(buf, off)
	if p >= len(buf) || tagLen > 1<<20 {
		return "", off
	}
	end := bytes.IndexByte(buf[p:min(len(buf), p+1+int(tagLen>>1)*3)], 0)
	if end < 0 {
		return "", off
	}
	// Strip MUTF-8 null encoding (0xC0 0x80) if any
	s := string(bytes.ReplaceAll(buf[p:p+end], []byte{0xc0, 0x80}, []byte{0}))
	return s, p + end + 1
}
