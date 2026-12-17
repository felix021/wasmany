package dex

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Clean-room Protobuf wire decoder & encoder for Android App Bundle (.aab)
// aapt.pb.XmlNode (base/manifest/AndroidManifest.xml, base/res/**/*.xml) and
// aapt.pb.ResourceTable (base/resources.pb), plus binary AXML encoder.

const (
	pbWireVarint = 0
	pbWire64Bit  = 1
	pbWireBytes  = 2
	pbWire32Bit  = 5
)

func pbReadVarint(b []byte, pos *int) (uint64, bool) {
	var x uint64
	var s uint
	for *pos < len(b) {
		c := b[*pos]
		*pos++
		if c < 0x80 {
			if s >= 64 || (s == 63 && c > 1) {
				return 0, false
			}
			return x | uint64(c)<<s, true
		}
		x |= uint64(c&0x7f) << s
		s += 7
		if s >= 64 {
			return 0, false
		}
	}
	return 0, false
}

func pbReadField(b []byte, pos *int) (fieldNum int, wireType int, val uint64, sub []byte, ok bool) {
	tag, ok := pbReadVarint(b, pos)
	if !ok || tag == 0 {
		return 0, 0, 0, nil, false
	}
	fieldNum = int(tag >> 3)
	wireType = int(tag & 7)
	switch wireType {
	case pbWireVarint:
		v, vok := pbReadVarint(b, pos)
		return fieldNum, wireType, v, nil, vok
	case pbWire64Bit:
		if *pos+8 > len(b) {
			return 0, 0, 0, nil, false
		}
		v := binary.LittleEndian.Uint64(b[*pos : *pos+8])
		*pos += 8
		return fieldNum, wireType, v, nil, true
	case pbWireBytes:
		l, lok := pbReadVarint(b, pos)
		if !lok || l > uint64(len(b)-*pos) {
			return 0, 0, 0, nil, false
		}
		n := int(l)
		s := b[*pos : *pos+n]
		*pos += n
		return fieldNum, wireType, 0, s, true
	case pbWire32Bit:
		if *pos+4 > len(b) {
			return 0, 0, 0, nil, false
		}
		v := uint64(binary.LittleEndian.Uint32(b[*pos : *pos+4]))
		*pos += 4
		return fieldNum, wireType, v, nil, true
	default:
		return 0, 0, 0, nil, false
	}
}

type pbParsedItem struct {
	DataType uint8
	Data     uint32
	StrVal   string
	HasValue bool
	Array    []pbParsedItem
}

func parsePBStringMsg(b []byte) string {
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if fn == 1 && wt == pbWireBytes {
			return string(sub)
		}
	}
	return ""
}

func parsePBReference(b []byte) (refType uint32, id uint32, name string) {
	pos := 0
	for pos < len(b) {
		fn, wt, val, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		switch {
		case fn == 1 && wt == pbWireVarint:
			refType = uint32(val)
		case fn == 2 && wt == pbWireVarint:
			id = uint32(val)
		case fn == 3 && wt == pbWireBytes:
			name = string(sub)
		}
	}
	return
}

func parsePBPrimitive(b []byte) (dtype uint8, data uint32, strVal string) {
	pos := 0
	for pos < len(b) {
		fn, wt, val, _, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		switch fn {
		case 1: // null_value
			return 0x00, 0, ""
		case 2: // empty_value
			return 0x01, 1, ""
		case 3: // float_value (fixed32)
			if wt == pbWire32Bit {
				f := math.Float32frombits(uint32(val))
				return 0x04, uint32(val), fmt.Sprintf("%g", f)
			}
		case 6: // int_decimal_value (varint)
			if wt == pbWireVarint {
				iv := int32(val)
				return 0x10, uint32(iv), fmt.Sprintf("%d", iv)
			}
		case 7: // int_hexadecimal_value (varint)
			if wt == pbWireVarint {
				return 0x11, uint32(val), fmt.Sprintf("0x%x", uint32(val))
			}
		case 8: // boolean_value (varint)
			if wt == pbWireVarint {
				if val != 0 {
					return 0x12, 0xffffffff, "true"
				}
				return 0x12, 0, "false"
			}
		case 9: // color_argb8_value
			if wt == pbWireVarint {
				return 0x1c, uint32(val), fmt.Sprintf("#%08x", uint32(val))
			}
		case 10: // color_rgb8_value
			if wt == pbWireVarint {
				return 0x1d, uint32(val), fmt.Sprintf("#%06x", uint32(val)&0xffffff)
			}
		case 11: // color_argb4_value
			if wt == pbWireVarint {
				return 0x1e, uint32(val), fmt.Sprintf("#%08x", uint32(val))
			}
		case 12: // color_rgb4_value
			if wt == pbWireVarint {
				return 0x1f, uint32(val), fmt.Sprintf("#%06x", uint32(val)&0xffffff)
			}
		case 13: // dimension_value
			if wt == pbWireVarint {
				return 0x05, uint32(val), ""
			}
		case 14: // fraction_value
			if wt == pbWireVarint {
				return 0x06, uint32(val), ""
			}
		}
	}
	return 0, 0, ""
}

func parsePBItem(b []byte) pbParsedItem {
	pos := 0
	var out pbParsedItem
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 1: // Reference
			rt, id, name := parsePBReference(sub)
			if rt == 1 {
				out.DataType = 0x02 // TYPE_ATTRIBUTE
			} else {
				out.DataType = 0x01 // TYPE_REFERENCE
			}
			out.Data = id
			if name != "" {
				if rt == 1 {
					out.StrVal = "?" + name
				} else {
					out.StrVal = "@" + name
				}
			}
			out.HasValue = true
		case 2, 3, 4: // String, RawString, StyledString
			out.DataType = 0x03 // TYPE_STRING
			out.StrVal = parsePBStringMsg(sub)
			out.HasValue = true
		case 5: // FileReference (field 1 = path)
			out.DataType = 0x03
			out.StrVal = parsePBStringMsg(sub)
			out.HasValue = true
		case 6: // Id
			out.DataType = 0x10
			out.Data = 0
			out.HasValue = true
		case 7: // Primitive
			dt, dv, sv := parsePBPrimitive(sub)
			out.DataType = dt
			out.Data = dv
			out.StrVal = sv
			out.HasValue = true
		}
	}
	return out
}

// ParseProtoXML parses an AAB protobuf-encoded XmlNode (aapt.pb.XmlNode) into *XMLNode.
func ParseProtoXML(data []byte) (*XMLNode, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty protobuf XML")
	}
	node, ok := parsePBXmlNode(data)
	if !ok || node == nil || node.Tag == "" {
		return nil, fmt.Errorf("not a valid aapt.pb.XmlNode")
	}
	return node, nil
}

func parsePBXmlNode(b []byte) (*XMLNode, bool) {
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			return nil, false
		}
		if fn == 1 && wt == pbWireBytes {
			return parsePBXmlElement(sub)
		}
	}
	return nil, false
}

func parsePBXmlElement(b []byte) (*XMLNode, bool) {
	node := &XMLNode{
		Attrs: make(map[string]XMLAttr),
	}
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			return nil, false
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 3: // name
			node.Tag = string(sub)
		case 4: // attribute
			attr := parsePBXmlAttribute(sub)
			if attr.Name != "" {
				node.Attrs[attr.Name] = attr
			}
		case 5: // child XmlNode
			if ch, cok := parsePBXmlNode(sub); cok && ch != nil && ch.Tag != "" {
				node.Children = append(node.Children, ch)
			}
		}
	}
	if node.Tag == "" {
		return nil, false
	}
	return node, true
}

func parsePBXmlAttribute(b []byte) XMLAttr {
	var attr XMLAttr
	var hasCompiled bool
	pos := 0
	for pos < len(b) {
		fn, wt, val, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		switch {
		case fn == 1 && wt == pbWireBytes:
			attr.Namespace = string(sub)
		case fn == 2 && wt == pbWireBytes:
			attr.Name = string(sub)
		case fn == 3 && wt == pbWireBytes:
			attr.RawValue = string(sub)
		case fn == 5 && wt == pbWireVarint:
			attr.ResID = uint32(val)
		case fn == 6 && wt == pbWireBytes:
			it := parsePBItem(sub)
			if it.HasValue {
				hasCompiled = true
				attr.DataType = it.DataType
				attr.Data = it.Data
				if attr.RawValue == "" && it.StrVal != "" {
					attr.RawValue = it.StrVal
				}
			}
		}
	}
	if !hasCompiled && attr.RawValue != "" {
		attr.DataType = 0x03 // TYPE_STRING
	}
	return attr
}

func parsePBSubUint32(b []byte) uint32 {
	pos := 0
	for pos < len(b) {
		fn, wt, val, _, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if fn == 1 && wt == pbWireVarint {
			return uint32(val)
		}
	}
	return 0
}

func isDefaultPBConfig(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	pos := 0
	for pos < len(b) {
		_, _, val, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if val != 0 || len(sub) != 0 {
			return false
		}
	}
	return true
}

// ParseProtoARSC parses an AAB base/resources.pb (aapt.pb.ResourceTable) into *ResourceTable.
func ParseProtoARSC(data []byte) (*ResourceTable, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty resources.pb")
	}
	rt := &ResourceTable{
		ByID:   make(map[uint32]ResEntry),
		ByName: make(map[string]uint32),
	}
	pos := 0
	foundPkg := false
	for pos < len(data) {
		fn, wt, _, sub, ok := pbReadField(data, &pos)
		if !ok {
			return nil, fmt.Errorf("malformed resources.pb at offset %d", pos)
		}
		if fn == 2 && wt == pbWireBytes {
			foundPkg = true
			parsePBPackage(sub, rt)
		}
	}
	if !foundPkg {
		return nil, fmt.Errorf("no Package entries found in resources.pb")
	}
	return rt, nil
}

func parsePBPackage(b []byte, rt *ResourceTable) {
	pkgID := uint32(0x7f)
	var typeSubs [][]byte
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 1: // PackageId
			if id := parsePBSubUint32(sub); id != 0 {
				pkgID = id
			}
		case 3: // Type
			typeSubs = append(typeSubs, sub)
		}
	}
	for idx, ts := range typeSubs {
		parsePBType(ts, pkgID, uint32(idx+1), rt)
	}
}

func parsePBType(b []byte, pkgID uint32, fallbackTypeID uint32, rt *ResourceTable) {
	typeID := fallbackTypeID
	var typeName string
	var entrySubs [][]byte
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 1: // TypeId
			if id := parsePBSubUint32(sub); id != 0 {
				typeID = id
			}
		case 2: // name
			typeName = string(sub)
		case 3: // Entry
			entrySubs = append(entrySubs, sub)
		}
	}
	for idx, es := range entrySubs {
		parsePBEntry(es, pkgID, typeID, typeName, uint32(idx), rt)
	}
}

func parsePBEntry(b []byte, pkgID, typeID uint32, typeName string, fallbackEntryID uint32, rt *ResourceTable) {
	entryID := fallbackEntryID
	hasEntryID := false
	var entryName string
	var cfgSubs [][]byte
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 1: // EntryId
			entryID = parsePBSubUint32(sub)
			hasEntryID = true
		case 2: // name
			entryName = string(sub)
		case 6: // ConfigValue
			cfgSubs = append(cfgSubs, sub)
		}
	}
	_ = hasEntryID
	resID := ((pkgID & 0xff) << 24) | ((typeID & 0xff) << 16) | (entryID & 0xffff)
	if typeName != "" && entryName != "" {
		rt.ByName[typeName+"/"+entryName] = resID
	}

	var chosen ResEntry
	chosenSet := false
	chosenDefault := false

	for _, cs := range cfgSubs {
		isDef := true
		var valSub []byte
		cpos := 0
		for cpos < len(cs) {
			fn, wt, _, sub, ok := pbReadField(cs, &cpos)
			if !ok {
				break
			}
			if wt != pbWireBytes {
				continue
			}
			switch fn {
			case 1:
				isDef = isDefaultPBConfig(sub)
			case 2:
				valSub = sub
			}
		}
		if len(valSub) == 0 {
			continue
		}
		it := parsePBValue(valSub)
		ent := ResEntry{
			ID:       resID,
			TypeName: typeName,
			Name:     entryName,
			DataType: it.DataType,
			Data:     it.Data,
			StrVal:   it.StrVal,
		}
		for _, ai := range it.Array {
			ent.Array = append(ent.Array, ResEntry{DataType: ai.DataType, Data: ai.Data, StrVal: ai.StrVal})
		}
		if !chosenSet || (isDef && !chosenDefault) || (chosen.StrVal == "" && ent.StrVal != "") {
			chosen = ent
			chosenSet = true
			if isDef {
				chosenDefault = true
			}
		}
	}
	if !chosenSet {
		chosen = ResEntry{
			ID:       resID,
			TypeName: typeName,
			Name:     entryName,
		}
	}
	rt.ByID[resID] = chosen
}

func parsePBValue(b []byte) pbParsedItem {
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 4: // Item
			return parsePBItem(sub)
		case 5: // CompoundValue (extract first array/plural item if present)
			return parsePBCompoundValue(sub)
		}
	}
	return pbParsedItem{}
}

func parsePBCompoundValue(b []byte) pbParsedItem {
	pos := 0
	for pos < len(b) {
		fn, wt, _, sub, ok := pbReadField(b, &pos)
		if !ok {
			break
		}
		if wt != pbWireBytes {
			continue
		}
		switch fn {
		case 4: // Array -> Element (field 1) -> Item (field 3)
			var items []pbParsedItem
			apos := 0
			for apos < len(sub) {
				afn, awt, _, asub, aok := pbReadField(sub, &apos)
				if !aok {
					break
				}
				if afn == 1 && awt == pbWireBytes {
					epos := 0
					for epos < len(asub) {
						efn, ewt, _, esub, eok := pbReadField(asub, &epos)
						if !eok {
							break
						}
						if efn == 3 && ewt == pbWireBytes {
							items = append(items, parsePBItem(esub))
						}
					}
				}
			}
			if len(items) > 0 {
				return pbParsedItem{HasValue: true, DataType: items[0].DataType, Data: items[0].Data, StrVal: items[0].StrVal, Array: items}
			}
		case 5: // Plural -> Entry (field 1) -> Item (field 4)
			ppos := 0
			for ppos < len(sub) {
				pfn, pwt, _, psub, pok := pbReadField(sub, &ppos)
				if !pok {
					break
				}
				if pfn == 1 && pwt == pbWireBytes {
					epos := 0
					for epos < len(psub) {
						efn, ewt, _, esub, eok := pbReadField(psub, &epos)
						if !eok {
							break
						}
						if efn == 4 && ewt == pbWireBytes {
							return parsePBItem(esub)
						}
					}
				}
			}
		}
	}
	return pbParsedItem{HasValue: true}
}

// EncodeAXML serializes an *XMLNode tree into standard Android Binary XML (AXML) format
// so converted .aab -> .apk packages have valid binary AndroidManifest.xml and res/*.xml
// readable by both WasmAny's Go runtime and browser JS metadata/icon inspectors.
func EncodeAXML(root *XMLNode) []byte {
	if root == nil {
		return nil
	}
	type strSlot struct {
		s     string
		resID uint32
	}
	var resAttrSlots []strSlot
	resAttrIdx := map[string]int{}
	otherSet := map[string]bool{}

	var collect func(n *XMLNode)
	collect = func(n *XMLNode) {
		if n == nil {
			return
		}
		otherSet[n.Tag] = true
		for _, a := range n.Attrs {
			if a.ResID != 0 {
				key := fmt.Sprintf("%08x:%s", a.ResID, a.Name)
				if _, ok := resAttrIdx[key]; !ok {
					resAttrIdx[key] = len(resAttrSlots)
					resAttrSlots = append(resAttrSlots, strSlot{s: a.Name, resID: a.ResID})
				}
			} else if a.Name != "" {
				otherSet[a.Name] = true
			}
			if a.Namespace != "" {
				otherSet[a.Namespace] = true
			}
			if a.RawValue != "" {
				otherSet[a.RawValue] = true
			}
		}
		for _, ch := range n.Children {
			collect(ch)
		}
	}
	collect(root)

	sort.Slice(resAttrSlots, func(i, j int) bool {
		if resAttrSlots[i].resID != resAttrSlots[j].resID {
			return resAttrSlots[i].resID < resAttrSlots[j].resID
		}
		return resAttrSlots[i].s < resAttrSlots[j].s
	})

	var pool []string
	var resIDs []uint32
	attrLookup := map[string]int32{}
	strLookup := map[string]int32{}

	for _, sl := range resAttrSlots {
		idx := int32(len(pool))
		pool = append(pool, sl.s)
		resIDs = append(resIDs, sl.resID)
		attrLookup[fmt.Sprintf("%08x:%s", sl.resID, sl.s)] = idx
		if _, exists := strLookup[sl.s]; !exists {
			strLookup[sl.s] = idx
		}
	}

	var others []string
	for s := range otherSet {
		if _, exists := strLookup[s]; !exists {
			others = append(others, s)
		}
	}
	sort.Strings(others)
	for _, s := range others {
		strLookup[s] = int32(len(pool))
		pool = append(pool, s)
	}

	idxOf := func(s string) int32 {
		if s == "" {
			return -1
		}
		if v, ok := strLookup[s]; ok {
			return v
		}
		return -1
	}

	// Build UTF-8 ResStringPool_header (type 0x0001, hdrSize 28, flags 0x100 = UTF8_FLAG)
	var strData bytes.Buffer
	offsets := make([]uint32, len(pool))
	for i, s := range pool {
		offsets[i] = uint32(strData.Len())
		u16Len := len([]rune(s))
		if u16Len >= 0x80 {
			strData.WriteByte(byte(0x80 | ((u16Len >> 8) & 0x7f)))
			strData.WriteByte(byte(u16Len & 0xff))
		} else {
			strData.WriteByte(byte(u16Len))
		}
		bLen := len(s)
		if bLen >= 0x80 {
			strData.WriteByte(byte(0x80 | ((bLen >> 8) & 0x7f)))
			strData.WriteByte(byte(bLen & 0xff))
		} else {
			strData.WriteByte(byte(bLen))
		}
		strData.WriteString(s)
		strData.WriteByte(0)
	}
	for strData.Len()%4 != 0 {
		strData.WriteByte(0)
	}

	var spChunk bytes.Buffer
	strStart := uint32(28 + len(pool)*4)
	spSize := strStart + uint32(strData.Len())
	_ = binary.Write(&spChunk, binary.LittleEndian, uint16(resStringPoolType))
	_ = binary.Write(&spChunk, binary.LittleEndian, uint16(28))
	_ = binary.Write(&spChunk, binary.LittleEndian, spSize)
	_ = binary.Write(&spChunk, binary.LittleEndian, uint32(len(pool)))
	_ = binary.Write(&spChunk, binary.LittleEndian, uint32(0))    // styleCount
	_ = binary.Write(&spChunk, binary.LittleEndian, uint32(1<<8)) // UTF8_FLAG
	_ = binary.Write(&spChunk, binary.LittleEndian, strStart)     // stringsStart
	_ = binary.Write(&spChunk, binary.LittleEndian, uint32(0))    // stylesStart
	for _, off := range offsets {
		_ = binary.Write(&spChunk, binary.LittleEndian, off)
	}
	spChunk.Write(strData.Bytes())

	// Build XMLResourceMap chunk (0x0180)
	var rmChunk bytes.Buffer
	if len(resIDs) > 0 {
		rmSize := uint32(8 + len(resIDs)*4)
		_ = binary.Write(&rmChunk, binary.LittleEndian, uint16(resXMLResourceMap))
		_ = binary.Write(&rmChunk, binary.LittleEndian, uint16(8))
		_ = binary.Write(&rmChunk, binary.LittleEndian, rmSize)
		for _, rid := range resIDs {
			_ = binary.Write(&rmChunk, binary.LittleEndian, rid)
		}
	}

	// Build StartElement (0x0102) & EndElement (0x0103) chunks
	var elemChunks bytes.Buffer
	var emitNode func(n *XMLNode)
	emitNode = func(n *XMLNode) {
		attrNames := make([]string, 0, len(n.Attrs))
		for k := range n.Attrs {
			attrNames = append(attrNames, k)
		}
		sort.Strings(attrNames)

		attrCount := uint16(len(attrNames))
		chunkSize := uint32(16 + 20 + uint32(attrCount)*20)
		nsIdx := int32(-1)
		nameIdx := idxOf(n.Tag)

		// ResXMLTree_node header (16 bytes)
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(resXMLStartElem))
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(16))
		_ = binary.Write(&elemChunks, binary.LittleEndian, chunkSize)
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint32(1))          // lineNumber
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint32(0xffffffff)) // comment

		// ResXMLTree_attrExt (20 bytes)
		_ = binary.Write(&elemChunks, binary.LittleEndian, nsIdx)
		_ = binary.Write(&elemChunks, binary.LittleEndian, nameIdx)
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(20)) // attributeStart
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(20)) // attributeSize
		_ = binary.Write(&elemChunks, binary.LittleEndian, attrCount)
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(0)) // idIndex
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(0)) // classIndex
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(0)) // styleIndex

		for _, k := range attrNames {
			a := n.Attrs[k]
			aNs := idxOf(a.Namespace)
			var aName int32
			if a.ResID != 0 {
				aName = attrLookup[fmt.Sprintf("%08x:%s", a.ResID, a.Name)]
			} else {
				aName = idxOf(a.Name)
			}
			rawIdx := idxOf(a.RawValue)
			dt := a.DataType
			dv := a.Data
			if dt == 0 && a.RawValue != "" {
				dt = 0x03
				dv = uint32(rawIdx)
			} else if dt == 0x03 && rawIdx >= 0 {
				dv = uint32(rawIdx)
			}
			_ = binary.Write(&elemChunks, binary.LittleEndian, aNs)
			_ = binary.Write(&elemChunks, binary.LittleEndian, aName)
			_ = binary.Write(&elemChunks, binary.LittleEndian, rawIdx)
			_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(8)) // typedValue.size
			elemChunks.WriteByte(0)                                       // res0
			elemChunks.WriteByte(dt)                                      // dataType
			_ = binary.Write(&elemChunks, binary.LittleEndian, dv)        // data
		}

		for _, ch := range n.Children {
			emitNode(ch)
		}

		// EndElement (24 bytes)
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(resXMLEndElem))
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint16(16))
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint32(24))
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint32(1))
		_ = binary.Write(&elemChunks, binary.LittleEndian, uint32(0xffffffff))
		_ = binary.Write(&elemChunks, binary.LittleEndian, nsIdx)
		_ = binary.Write(&elemChunks, binary.LittleEndian, nameIdx)
	}
	emitNode(root)

	totalSize := uint32(8 + spChunk.Len() + rmChunk.Len() + elemChunks.Len())
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(resXMLType))
	_ = binary.Write(&out, binary.LittleEndian, uint16(8))
	_ = binary.Write(&out, binary.LittleEndian, totalSize)
	out.Write(spChunk.Bytes())
	out.Write(rmChunk.Bytes())
	out.Write(elemChunks.Bytes())
	return out.Bytes()
}

// IsLikelyProtoXML quickly checks if data is an AAB protobuf XmlNode rather than binary AXML or plain text XML.
func IsLikelyProtoXML(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	if binary.LittleEndian.Uint16(data[0:2]) == resXMLType {
		return false
	}
	trimmed := strings.TrimSpace(string(data[:min(len(data), 32)]))
	if strings.HasPrefix(trimmed, "<") {
		return false
	}
	// Field 1 (XmlElement), wire type 2 (length-delimited) -> tag byte 0x0a
	return data[0] == 0x0a
}
