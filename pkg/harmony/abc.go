package harmony

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

// PandaFile represents a parsed HarmonyOS ArkCompiler Panda bytecode file (.abc).
type PandaFile struct {
	Version    [4]uint8
	FileSize   uint32
	NumClasses uint32
	Classes    []PandaClass
	Pages      []string
	Imports    []string
}

type PandaClass struct {
	Name       string
	CleanName  string
	Offset     uint32
	NumFields  int
	NumMethods int
	Methods    []PandaMethod
}

type PandaMethod struct {
	Name       string
	CodeOffset uint32
	NumVRegs   int
	NumArgs    int
	CodeSize   int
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
	pf := &PandaFile{}
	copy(pf.Version[:], data[12:16])
	pf.FileSize = binary.LittleEndian.Uint32(data[16:20])
	foreignOff := binary.LittleEndian.Uint32(data[20:24])
	foreignSz := binary.LittleEndian.Uint32(data[24:28])
	pf.NumClasses = binary.LittleEndian.Uint32(data[28:32])
	classIdxOff := binary.LittleEndian.Uint32(data[32:36])
	numIndexes := binary.LittleEndian.Uint32(data[52:56])
	indexSecOff := binary.LittleEndian.Uint32(data[56:60])

	var regions []pandaIdxRegion
	if numIndexes > 0 && numIndexes < 4096 && int(indexSecOff)+int(numIndexes)*40 <= len(data) {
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

	resolveEntityIdx := func(callerOff uint32, idx uint16) uint32 {
		for _, rg := range regions {
			if callerOff >= rg.start && callerOff < rg.end {
				if uint32(idx) < rg.methodCount {
					pos := int(rg.methodOff) + int(idx)*4
					if pos+4 <= len(data) {
						return binary.LittleEndian.Uint32(data[pos : pos+4])
					}
				}
			}
		}
		if len(regions) > 0 && uint32(idx) < regions[0].methodCount {
			pos := int(regions[0].methodOff) + int(idx)*4
			if pos+4 <= len(data) {
				return binary.LittleEndian.Uint32(data[pos : pos+4])
			}
		}
		return 0
	}

	seenPages := make(map[string]bool)
	seenImports := make(map[string]bool)

	maxCls := int(min(pf.NumClasses, 2048))
	for i := 0; i < maxCls; i++ {
		entPos := int(classIdxOff) + i*4
		if entPos+4 > len(data) {
			break
		}
		coff := binary.LittleEndian.Uint32(data[entPos : entPos+4])
		if coff >= uint32(len(data)) || (foreignSz > 0 && coff >= foreignOff && coff < foreignOff+foreignSz) {
			continue
		}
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

		p += 4 // super_class_off
		_, p = readULEB128(data, p) // access_flags
		numFields, p := readULEB128(data, p)
		numMethods, p := readULEB128(data, p)

		cls := PandaClass{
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

		if shouldDecodeMethods && p < len(data) {
			// Skip class tagged values until 0x00
			for p < len(data) {
				tag := data[p]
				p++
				if tag == 0 {
					break
				}
				p += 4
			}
			// Skip fields
			for f := 0; f < int(numFields) && p+8 <= len(data); f++ {
				p += 8 // class_idx(u16) + type_idx(u16) + name_off(u32)
				_, p = readULEB128(data, p)
				for p < len(data) {
					ft := data[p]
					p++
					if ft == 0 {
						break
					}
					p += 4
				}
			}
			maxM := min(int(numMethods), 64)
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
					} else if mt >= 2 && mt <= 5 {
						p += 4
					} else {
						p++
					}
				}
				pm := PandaMethod{Name: mName, CodeOffset: codeOff}
				if codeOff > 0 && int(codeOff)+8 <= len(data) {
					vregs, qp := readULEB128(data, int(codeOff))
					args, qp := readULEB128(data, qp)
					csz, qp := readULEB128(data, qp)
					_, qp = readULEB128(data, qp) // tries_size
					pm.NumVRegs = int(vregs)
					pm.NumArgs = int(args)
					pm.CodeSize = int(csz)
					if qp+int(csz) <= len(data) && csz <= 65536 {
						pm.Strings, pm.UIOps = scanArkTSBytecode(data, data[qp:qp+int(csz)], mStart, resolveEntityIdx)
					}
				}
				cls.Methods = append(cls.Methods, pm)
			}
		}
		pf.Classes = append(pf.Classes, cls)
	}
	return pf, nil
}

var arkUIComponents = map[string]bool{
	"Column": true, "Row": true, "Stack": true, "Flex": true,
	"Tabs": true, "TabContent": true, "List": true, "ListItem": true,
	"Scroll": true, "Text": true, "Span": true, "Button": true,
	"TextInput": true, "TextArea": true, "Search": true,
	"Image": true, "Toggle": true, "Badge": true, "Divider": true,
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

	// Decode ArkTS Ecma Bytecode string/property instructions:
	// - 0x3e <id16>: lda.str (or 0x3e <off32> in older v9)
	// - 0x32 / 0x8c <ic8> <id16>: tryldglobalbyname (e.g. Column, Row, Text, Button)
	// - 0x42 <ic8> <id16>: ldobjbyname
	// - 0x44 <ic8> <id16> <vreg8>: stobjbyname
	for i := 0; i < len(ins); i++ {
		op := ins[i]
		switch op {
		case 0x3e: // lda.str
			if i+2 < len(ins) {
				idx := binary.LittleEndian.Uint16(ins[i+1 : i+3])
				if soff := resolveIdx(callerOff, idx); soff > 0 && int(soff) < len(full) {
					s, _ := readPandaString(full, int(soff))
					recordSym(s)
				}
			}
		case 0x32, 0x8c, 0x42, 0x44:
			if i+3 < len(ins) {
				idx := binary.LittleEndian.Uint16(ins[i+2 : i+4])
				if soff := resolveIdx(callerOff, idx); soff > 0 && int(soff) < len(full) {
					s, _ := readPandaString(full, int(soff))
					recordSym(s)
				}
			}
		}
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
	end := bytes.IndexByte(buf[p:], 0)
	if end < 0 {
		return "", off
	}
	// Strip MUTF-8 null encoding (0xC0 0x80) if any
	s := string(bytes.ReplaceAll(buf[p:p+end], []byte{0xc0, 0x80}, []byte{0}))
	return s, p + end + 1
}
