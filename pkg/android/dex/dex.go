package dex

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

// Access flags
const (
	AccPublic       = 0x0001
	AccPrivate      = 0x0002
	AccProtected    = 0x0004
	AccStatic       = 0x0008
	AccFinal        = 0x0010
	AccSynchronized = 0x0020
	AccBridge       = 0x0040
	AccVarargs      = 0x0080
	AccNative       = 0x0100
	AccInterface    = 0x0200
	AccAbstract     = 0x0400
	AccConstructor  = 0x10000
)

type Proto struct {
	Shorty     string
	ReturnType string
	Params     []string
	Descriptor string // e.g. "(Ljava/lang/String;I)V"
}

type FieldID struct {
	Class       string
	Type        string
	Name        string
	ResolvedKey string
}

type MethodID struct {
	Class      string
	Name       string
	Proto      Proto
	Descriptor string
}

type TryItem struct {
	StartAddr  uint32
	InsnCount  uint16
	HandlerOff uint16
	Handlers   []CatchHandler
	CatchAll   int32 // -1 if none
}

type CatchHandler struct {
	Type string
	Addr uint32
}

type CodeItem struct {
	CodeOff       uint32
	RegistersSize uint16
	InsSize       uint16
	OutsSize      uint16
	Insns         []uint16
	Tries         []TryItem
}

type Annotation struct {
	Visibility uint8
	Type       string
	Elements   map[string]any
}

type EncodedField struct {
	ID                FieldID
	AccessFlags       uint32
	StaticVal         any // nil, int64, float64, string, TypeRef
	ParsedAnnotations []Annotation
}

type TypeRef string

type FieldRef struct {
	Class string
	Name  string
	Type  string
}

type MethodRef struct {
	Class      string
	Name       string
	Descriptor string
}

type EnumRef struct {
	Type string
	Name string
}

type EncodedMethod struct {
	ID                MethodID
	AccessFlags       uint32
	Code              *CodeItem
	Dex               *File
	Annotations       []string
	ParsedAnnotations []Annotation
	ParamAnnotations  [][]Annotation
}

type ClassDef struct {
	Descriptor        string // e.g. "Lcom/example/app/MainActivity;"
	AccessFlags       uint32
	SuperClass        string
	Interfaces        []string
	SourceFile        string
	Annotations       []string
	ParsedAnnotations []Annotation
	StaticFields      []EncodedField
	InstanceFields    []EncodedField
	DirectMethods     []EncodedMethod
	VirtualMethods    []EncodedMethod
	Dex               *File
}

type File struct {
	Name         string
	Data         []byte
	LiveBacking  []byte // Optional live guest-memory backing slice for in-place code_item decryption
	Strings      []string
	StringsUTF16 map[uint32][]uint16
	Types        []string
	Protos       []Proto
	Fields       []FieldID
	Methods      []MethodID
	Classes      []*ClassDef
}

func u32(b []byte, off uint32) uint32 {
	return binary.LittleEndian.Uint32(b[off : off+4])
}

func u16(b []byte, off uint32) uint16 {
	return binary.LittleEndian.Uint16(b[off : off+2])
}

func readULEB128(b []byte, pos uint32) (uint32, uint32) {
	var res uint32
	var shift uint
	for {
		c := b[pos]
		pos++
		res |= uint32(c&0x7f) << shift
		if (c & 0x80) == 0 {
			break
		}
		shift += 7
	}
	return res, pos
}

func readSLEB128(b []byte, pos uint32) (int32, uint32) {
	var res int32
	var shift uint
	var c byte
	for {
		c = b[pos]
		pos++
		res |= int32(c&0x7f) << shift
		shift += 7
		if (c & 0x80) == 0 {
			break
		}
	}
	if shift < 32 && (c&0x40) != 0 {
		res |= ^int32(0) << shift
	}
	return res, pos
}

func decodeMUTF8WithUTF16(b []byte) (string, []uint16) {
	// Fast path for pure ASCII
	ascii := true
	for _, c := range b {
		if c >= 0x80 || c == 0 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b), nil
	}
	var out []rune
	var u16 []uint16
	hasSurrogate := false
	i := 0
	for i < len(b) {
		a := b[i]
		i++
		if a == 0 {
			break
		}
		if a < 0x80 {
			out = append(out, rune(a))
			u16 = append(u16, uint16(a))
		} else if (a & 0xe0) == 0xc0 {
			if i >= len(b) {
				break
			}
			c := b[i]
			i++
			r := rune(a&0x1f)<<6 | rune(c&0x3f)
			out = append(out, r)
			u16 = append(u16, uint16(r))
		} else if (a & 0xf0) == 0xe0 {
			if i+1 >= len(b) {
				break
			}
			c := b[i]
			d := b[i+1]
			i += 2
			r := rune(a&0x0f)<<12 | rune(c&0x3f)<<6 | rune(d&0x3f)
			u16 = append(u16, uint16(r))
			// Combine valid UTF-16 surrogate pairs for Go UTF-8 display string,
			// while keeping raw UTF-16 code units exact (critical for unpaired surrogates).
			if r >= 0xD800 && r <= 0xDBFF && i+2 < len(b) && (b[i]&0xf0) == 0xe0 {
				r2 := rune(b[i]&0x0f)<<12 | rune(b[i+1]&0x3f)<<6 | rune(b[i+2]&0x3f)
				if r2 >= 0xDC00 && r2 <= 0xDFFF {
					i += 3
					u16 = append(u16, uint16(r2))
					cp := 0x10000 + ((r - 0xD800) << 10) + (r2 - 0xDC00)
					out = append(out, cp)
					continue
				}
			}
			if r >= 0xD800 && r <= 0xDFFF {
				hasSurrogate = true
			}
			out = append(out, r)
		} else {
			out = append(out, rune(a))
			u16 = append(u16, uint16(a))
		}
	}
	if hasSurrogate {
		return string(out), u16
	}
	return string(out), nil
}

func Parse(name string, data []byte) (*File, error) {
	if len(data) < 112 || string(data[:4]) != "dex\n" {
		return nil, fmt.Errorf("%s: invalid dex magic", name)
	}
	f := &File{Name: name, Data: data}

	strSize := u32(data, 56)
	strOff := u32(data, 60)
	typeSize := u32(data, 64)
	typeOff := u32(data, 68)
	protoSize := u32(data, 72)
	protoOff := u32(data, 76)
	fieldSize := u32(data, 80)
	fieldOff := u32(data, 84)
	methSize := u32(data, 88)
	methOff := u32(data, 92)
	clsSize := u32(data, 96)
	clsOff := u32(data, 100)

	// 1. Strings
	f.Strings = make([]string, strSize)
	for i := uint32(0); i < strSize; i++ {
		sOff := u32(data, strOff+i*4)
		_, pos := readULEB128(data, sOff)
		end := pos
		for int(end) < len(data) && data[end] != 0 {
			end++
		}
		s, u16 := decodeMUTF8WithUTF16(data[pos:end])
		f.Strings[i] = s
		if u16 != nil {
			if f.StringsUTF16 == nil {
				f.StringsUTF16 = make(map[uint32][]uint16)
			}
			f.StringsUTF16[i] = u16
		}
	}

	// 2. Types
	f.Types = make([]string, typeSize)
	for i := uint32(0); i < typeSize; i++ {
		idx := u32(data, typeOff+i*4)
		f.Types[i] = f.Strings[idx]
	}

	// 3. Protos
	f.Protos = make([]Proto, protoSize)
	for i := uint32(0); i < protoSize; i++ {
		base := protoOff + i*12
		shortyIdx := u32(data, base)
		retIdx := u32(data, base+4)
		paramOff := u32(data, base+8)
		var params []string
		if paramOff != 0 {
			pCount := u32(data, paramOff)
			params = make([]string, pCount)
			for j := uint32(0); j < pCount; j++ {
				tIdx := u16(data, paramOff+4+j*2)
				params[j] = f.Types[tIdx]
			}
		}
		var sb strings.Builder
		sb.WriteByte('(')
		for _, p := range params {
			sb.WriteString(p)
		}
		sb.WriteByte(')')
		sb.WriteString(f.Types[retIdx])
		f.Protos[i] = Proto{
			Shorty:     f.Strings[shortyIdx],
			ReturnType: f.Types[retIdx],
			Params:     params,
			Descriptor: sb.String(),
		}
	}

	// 4. Fields
	f.Fields = make([]FieldID, fieldSize)
	for i := uint32(0); i < fieldSize; i++ {
		base := fieldOff + i*8
		cIdx := u16(data, base)
		tIdx := u16(data, base+2)
		nIdx := u32(data, base+4)
		f.Fields[i] = FieldID{
			Class: f.Types[cIdx],
			Type:  f.Types[tIdx],
			Name:  f.Strings[nIdx],
		}
	}

	// 5. Methods
	f.Methods = make([]MethodID, methSize)
	for i := uint32(0); i < methSize; i++ {
		base := methOff + i*8
		cIdx := u16(data, base)
		pIdx := u16(data, base+2)
		nIdx := u32(data, base+4)
		f.Methods[i] = MethodID{
			Class:      f.Types[cIdx],
			Name:       f.Strings[nIdx],
			Proto:      f.Protos[pIdx],
			Descriptor: f.Protos[pIdx].Descriptor,
		}
	}

	// 6. Classes
	f.Classes = make([]*ClassDef, clsSize)
	for i := uint32(0); i < clsSize; i++ {
		base := clsOff + i*32
		clsIdx := u32(data, base)
		acc := u32(data, base+4)
		superIdx := u32(data, base+8)
		ifaceOff := u32(data, base+12)
		srcIdx := u32(data, base+16)
		annotationsOff := u32(data, base+20)
		clsDataOff := u32(data, base+24)
		staticValsOff := u32(data, base+28)

		cd := &ClassDef{
			Descriptor:  f.Types[clsIdx],
			AccessFlags: acc,
			Dex:         f,
		}
		var fieldAnns map[uint32][]Annotation
		var methAnns map[uint32][]string
		var methParsedAnns map[uint32][]Annotation
		var paramAnns map[uint32][][]Annotation
		if annotationsOff != 0 && int(annotationsOff+16) <= len(data) {
			classAnnOff := u32(data, annotationsOff)
			fieldsSz := u32(data, annotationsOff+4)
			methsSz := u32(data, annotationsOff+8)
			paramsSz := u32(data, annotationsOff+12)
			if classAnnOff != 0 {
				cd.ParsedAnnotations = f.parseAnnotationSetFull(classAnnOff)
				cd.Annotations = annTypes(cd.ParsedAnnotations)
			}
			if fieldsSz > 0 {
				fieldAnns = make(map[uint32][]Annotation, fieldsSz)
				fp := annotationsOff + 16
				for j := uint32(0); j < fieldsSz && int(fp+8) <= len(data); j++ {
					fidx := u32(data, fp)
					foff := u32(data, fp+4)
					fp += 8
					if foff != 0 {
						fieldAnns[fidx] = f.parseAnnotationSetFull(foff)
					}
				}
			}
			if methsSz > 0 {
				methAnns = make(map[uint32][]string, methsSz)
				methParsedAnns = make(map[uint32][]Annotation, methsSz)
				mp := annotationsOff + 16 + fieldsSz*8
				for j := uint32(0); j < methsSz && int(mp+8) <= len(data); j++ {
					midx := u32(data, mp)
					moff := u32(data, mp+4)
					mp += 8
					if moff != 0 {
						pa := f.parseAnnotationSetFull(moff)
						methParsedAnns[midx] = pa
						methAnns[midx] = annTypes(pa)
					}
				}
			}
			if paramsSz > 0 {
				paramAnns = make(map[uint32][][]Annotation, paramsSz)
				pp := annotationsOff + 16 + fieldsSz*8 + methsSz*8
				for j := uint32(0); j < paramsSz && int(pp+8) <= len(data); j++ {
					midx := u32(data, pp)
					poff := u32(data, pp+4)
					pp += 8
					if poff != 0 {
						paramAnns[midx] = f.parseParamAnnotationList(poff)
					}
				}
			}
		}
		if superIdx != 0xFFFFFFFF && superIdx < typeSize {
			cd.SuperClass = f.Types[superIdx]
		}
		if srcIdx != 0xFFFFFFFF && srcIdx < strSize {
			cd.SourceFile = f.Strings[srcIdx]
		}
		if ifaceOff != 0 {
			ic := u32(data, ifaceOff)
			cd.Interfaces = make([]string, ic)
			for j := uint32(0); j < ic; j++ {
				cd.Interfaces[j] = f.Types[u16(data, ifaceOff+4+j*2)]
			}
		}

		var staticVals []any
		if staticValsOff != 0 {
			staticVals = f.parseEncodedArray(staticValsOff)
		}

		if clsDataOff != 0 {
			pos := clsDataOff
			sfCount, pos := readULEB128(data, pos)
			ifCount, pos := readULEB128(data, pos)
			dmCount, pos := readULEB128(data, pos)
			vmCount, pos := readULEB128(data, pos)

			cd.StaticFields = make([]EncodedField, sfCount)
			var idx uint32
			for j := uint32(0); j < sfCount; j++ {
				var diff, flags uint32
				diff, pos = readULEB128(data, pos)
				flags, pos = readULEB128(data, pos)
				idx += diff
				ef := EncodedField{ID: f.Fields[idx], AccessFlags: flags, ParsedAnnotations: fieldAnns[idx]}
				if int(j) < len(staticVals) {
					ef.StaticVal = staticVals[j]
				}
				cd.StaticFields[j] = ef
			}

			cd.InstanceFields = make([]EncodedField, ifCount)
			idx = 0
			for j := uint32(0); j < ifCount; j++ {
				var diff, flags uint32
				diff, pos = readULEB128(data, pos)
				flags, pos = readULEB128(data, pos)
				idx += diff
				cd.InstanceFields[j] = EncodedField{ID: f.Fields[idx], AccessFlags: flags, ParsedAnnotations: fieldAnns[idx]}
			}

			cd.DirectMethods = make([]EncodedMethod, dmCount)
			idx = 0
			for j := uint32(0); j < dmCount; j++ {
				var diff, flags, codeOff uint32
				diff, pos = readULEB128(data, pos)
				flags, pos = readULEB128(data, pos)
				codeOff, pos = readULEB128(data, pos)
				idx += diff
				em := EncodedMethod{ID: f.Methods[idx], AccessFlags: flags, Dex: f, Annotations: methAnns[idx], ParsedAnnotations: methParsedAnns[idx], ParamAnnotations: paramAnns[idx]}
				if codeOff != 0 {
					em.Code = f.parseCodeItem(codeOff)
				}
				cd.DirectMethods[j] = em
			}

			cd.VirtualMethods = make([]EncodedMethod, vmCount)
			idx = 0
			for j := uint32(0); j < vmCount; j++ {
				var diff, flags, codeOff uint32
				diff, pos = readULEB128(data, pos)
				flags, pos = readULEB128(data, pos)
				codeOff, pos = readULEB128(data, pos)
				idx += diff
				em := EncodedMethod{ID: f.Methods[idx], AccessFlags: flags, Dex: f, Annotations: methAnns[idx], ParsedAnnotations: methParsedAnns[idx], ParamAnnotations: paramAnns[idx]}
				if codeOff != 0 {
					em.Code = f.parseCodeItem(codeOff)
				}
				cd.VirtualMethods[j] = em
			}
		}

		f.Classes[i] = cd
	}

	return f, nil
}

func annTypes(anns []Annotation) []string {
	if len(anns) == 0 {
		return nil
	}
	out := make([]string, len(anns))
	for i, a := range anns {
		out[i] = a.Type
	}
	return out
}

func (f *File) parseAnnotationSetFull(off uint32) []Annotation {
	d := f.Data
	if off == 0 || int(off+4) > len(d) {
		return nil
	}
	cnt := u32(d, off)
	out := make([]Annotation, 0, cnt)
	for i := uint32(0); i < cnt && int(off+4+i*4+4) <= len(d); i++ {
		itemOff := u32(d, off+4+i*4)
		if itemOff == 0 || int(itemOff+2) >= len(d) {
			continue
		}
		vis := d[itemOff]
		tIdx, pos := readULEB128(d, itemOff+1)
		if int(tIdx) >= len(f.Types) {
			continue
		}
		elemCnt, pos := readULEB128(d, pos)
		var elems map[string]any
		if elemCnt > 0 && elemCnt < 256 {
			elems = make(map[string]any, elemCnt)
			for e := uint32(0); e < elemCnt && int(pos) < len(d); e++ {
				nameIdx, p2 := readULEB128(d, pos)
				val, p3 := f.parseEncodedValue(p2)
				pos = p3
				if int(nameIdx) < len(f.Strings) {
					elems[f.Strings[nameIdx]] = val
				}
			}
		}
		out = append(out, Annotation{Visibility: vis, Type: f.Types[tIdx], Elements: elems})
	}
	return out
}

func (f *File) parseParamAnnotationList(off uint32) [][]Annotation {
	d := f.Data
	if off == 0 || int(off+4) > len(d) {
		return nil
	}
	cnt := u32(d, off)
	if cnt > 256 {
		return nil
	}
	out := make([][]Annotation, cnt)
	for i := uint32(0); i < cnt && int(off+4+i*4+4) <= len(d); i++ {
		setOff := u32(d, off+4+i*4)
		if setOff != 0 {
			out[i] = f.parseAnnotationSetFull(setOff)
		}
	}
	return out
}

func (f *File) parseCodeItem(off uint32) *CodeItem {
	d := f.Data
	regs := u16(d, off)
	ins := u16(d, off+2)
	outs := u16(d, off+4)
	triesSize := u16(d, off+6)
	insnsSize := u32(d, off+12)

	ci := &CodeItem{
		CodeOff:       off,
		RegistersSize: regs,
		InsSize:       ins,
		OutsSize:      outs,
		Insns:         make([]uint16, insnsSize),
	}
	insnStart := off + 16
	for i := uint32(0); i < insnsSize; i++ {
		ci.Insns[i] = u16(d, insnStart+i*2)
	}
	if triesSize > 0 {
		triesOff := insnStart + insnsSize*2
		if (insnsSize & 1) == 1 {
			triesOff += 2 // padding
		}
		handlersBase := triesOff + uint32(triesSize)*8
		ci.Tries = make([]TryItem, triesSize)
		for i := uint16(0); i < triesSize; i++ {
			tb := triesOff + uint32(i)*8
			ti := TryItem{
				StartAddr:  u32(d, tb),
				InsnCount:  u16(d, tb+4),
				HandlerOff: u16(d, tb+6),
				CatchAll:   -1,
			}
			hpos := handlersBase + uint32(ti.HandlerOff)
			sz, hpos := readSLEB128(d, hpos)
			absSz := sz
			if absSz < 0 {
				absSz = -absSz
			}
			for j := int32(0); j < absSz; j++ {
				var tIdx, addr uint32
				tIdx, hpos = readULEB128(d, hpos)
				addr, hpos = readULEB128(d, hpos)
				ti.Handlers = append(ti.Handlers, CatchHandler{
					Type: f.Types[tIdx],
					Addr: addr,
				})
			}
			if sz <= 0 {
				var catchAll uint32
				catchAll, _ = readULEB128(d, hpos)
				ti.CatchAll = int32(catchAll)
			}
			ci.Tries[i] = ti
		}
	}
	return ci
}

// RefreshCodeItem reloads a method's bytecode from LiveBacking when native code
// (such as an Android code-extracting packer) decrypts or patches code_item.insns in place.
func (f *File) RefreshCodeItem(ci *CodeItem) {
	if f == nil || len(f.LiveBacking) == 0 || ci == nil || ci.CodeOff == 0 {
		return
	}
	d := f.LiveBacking
	off := ci.CodeOff
	if int(off+16) > len(d) {
		return
	}
	insnsSize := u32(d, off+12)
	insnStart := off + 16
	if insnsSize == 0 || int(insnStart+insnsSize*2) > len(d) {
		return
	}
	// Fast path: check first and second code units before reloading
	if len(ci.Insns) == int(insnsSize) {
		same := u16(d, insnStart) == ci.Insns[0]
		if same && insnsSize > 1 {
			same = u16(d, insnStart+2) == ci.Insns[1]
		}
		if same && insnsSize > 4 {
			same = u16(d, insnStart+(insnsSize-1)*2) == ci.Insns[insnsSize-1]
		}
		if same {
			return
		}
	}
	ci.RegistersSize = u16(d, off)
	ci.InsSize = u16(d, off+2)
	ci.OutsSize = u16(d, off+4)
	if len(ci.Insns) != int(insnsSize) {
		ci.Insns = make([]uint16, insnsSize)
	}
	for i := uint32(0); i < insnsSize; i++ {
		ci.Insns[i] = u16(d, insnStart+i*2)
	}
}

func (f *File) parseEncodedArray(off uint32) []any {
	d := f.Data
	cnt, pos := readULEB128(d, off)
	out := make([]any, cnt)
	for i := uint32(0); i < cnt; i++ {
		var v any
		v, pos = f.parseEncodedValue(pos)
		out[i] = v
	}
	return out
}

func readSignedVal(d []byte, pos uint32, n uint32) (int64, uint32) {
	var v uint64
	for i := uint32(0); i < n; i++ {
		v |= uint64(d[pos+i]) << (i * 8)
	}
	// Sign extend
	shift := (8 - n) * 8
	sv := int64(v<<shift) >> shift
	return sv, pos + n
}

func readUnsignedVal(d []byte, pos uint32, n uint32) (uint64, uint32) {
	var v uint64
	for i := uint32(0); i < n; i++ {
		v |= uint64(d[pos+i]) << (i * 8)
	}
	return v, pos + n
}

func readRightZeroFloat(d []byte, pos uint32, n uint32, total uint32) (uint64, uint32) {
	var v uint64
	for i := uint32(0); i < n; i++ {
		v |= uint64(d[pos+i]) << ((total - n + i) * 8)
	}
	return v, pos + n
}

func (f *File) parseEncodedValue(pos uint32) (any, uint32) {
	d := f.Data
	hdr := d[pos]
	pos++
	vtype := hdr & 0x1f
	varg := uint32(hdr >> 5)
	switch vtype {
	case 0x00: // BYTE
		v, p := readSignedVal(d, pos, varg+1)
		return v, p
	case 0x02: // SHORT
		v, p := readSignedVal(d, pos, varg+1)
		return v, p
	case 0x03: // CHAR
		v, p := readUnsignedVal(d, pos, varg+1)
		return int64(v), p
	case 0x04: // INT
		v, p := readSignedVal(d, pos, varg+1)
		return v, p
	case 0x06: // LONG
		v, p := readSignedVal(d, pos, varg+1)
		return v, p
	case 0x10: // FLOAT
		bits, p := readRightZeroFloat(d, pos, varg+1, 4)
		return float64(math.Float32frombits(uint32(bits))), p
	case 0x11: // DOUBLE
		bits, p := readRightZeroFloat(d, pos, varg+1, 8)
		return math.Float64frombits(bits), p
	case 0x17: // STRING
		idx, p := readUnsignedVal(d, pos, varg+1)
		return f.Strings[idx], p
	case 0x18: // TYPE
		idx, p := readUnsignedVal(d, pos, varg+1)
		return TypeRef(f.Types[idx]), p
	case 0x19: // FIELD
		idx, p := readUnsignedVal(d, pos, varg+1)
		if int(idx) < len(f.Fields) {
			fld := f.Fields[idx]
			return FieldRef{Class: fld.Class, Name: fld.Name, Type: fld.Type}, p
		}
		return nil, p
	case 0x1a: // METHOD
		idx, p := readUnsignedVal(d, pos, varg+1)
		if int(idx) < len(f.Methods) {
			m := f.Methods[idx]
			return MethodRef{Class: m.Class, Name: m.Name, Descriptor: m.Descriptor}, p
		}
		return nil, p
	case 0x1b: // ENUM
		idx, p := readUnsignedVal(d, pos, varg+1)
		if int(idx) < len(f.Fields) {
			fld := f.Fields[idx]
			return EnumRef{Type: fld.Class, Name: fld.Name}, p
		}
		return nil, p
	case 0x1c: // ARRAY
		cnt, p := readULEB128(d, pos)
		arr := make([]any, cnt)
		for i := uint32(0); i < cnt; i++ {
			arr[i], p = f.parseEncodedValue(p)
		}
		return arr, p
	case 0x1d: // ANNOTATION
		tIdx, p := readULEB128(d, pos)
		sz, p := readULEB128(d, p)
		var elems map[string]any
		if sz > 0 && sz < 256 {
			elems = make(map[string]any, sz)
		}
		for i := uint32(0); i < sz; i++ {
			var nameIdx uint32
			var val any
			nameIdx, p = readULEB128(d, p)
			val, p = f.parseEncodedValue(p)
			if elems != nil && int(nameIdx) < len(f.Strings) {
				elems[f.Strings[nameIdx]] = val
			}
		}
		tName := ""
		if int(tIdx) < len(f.Types) {
			tName = f.Types[tIdx]
		}
		return Annotation{Visibility: 1, Type: tName, Elements: elems}, p
	case 0x1e: // NULL
		return nil, pos
	case 0x1f: // BOOLEAN
		return int64(varg), pos
	default:
		_, p := readUnsignedVal(d, pos, varg+1)
		return nil, p
	}
}
