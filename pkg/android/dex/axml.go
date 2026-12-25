package dex

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// Android binary XML (AXML) and resources.arsc parser.

const (
	resNullType         = 0x0000
	resStringPoolType   = 0x0001
	resTableType        = 0x0002
	resXMLType          = 0x0003
	resXMLStartElem     = 0x0102
	resXMLEndElem       = 0x0103
	resXMLResourceMap   = 0x0180
	resTablePackageType = 0x0200
	resTableTypeType    = 0x0201
	resTableTypeSpec    = 0x0202
)

type XMLAttr struct {
	Namespace string
	Name      string
	ResID     uint32
	RawValue  string
	DataType  uint8
	Data      uint32
}

type XMLNode struct {
	Tag      string
	Attrs    map[string]XMLAttr
	Children []*XMLNode
}

func (n *XMLNode) AttrStr(name string) string {
	if a, ok := n.Attrs[name]; ok {
		return a.RawValue
	}
	return ""
}

func (n *XMLNode) AttrInt(name string, def int32) int32 {
	if a, ok := n.Attrs[name]; ok {
		return int32(a.Data)
	}
	return def
}

func parseStringPool(data []byte, chunkStart uint32) []string {
	if int(chunkStart+28) > len(data) {
		return nil
	}
	strCount := binary.LittleEndian.Uint32(data[chunkStart+8:])
	flags := binary.LittleEndian.Uint32(data[chunkStart+16:])
	strStart := binary.LittleEndian.Uint32(data[chunkStart+20:])
	isUTF8 := (flags & (1 << 8)) != 0
	offsetsBase := chunkStart + 28
	dataBase := chunkStart + strStart

	out := make([]string, strCount)
	for i := uint32(0); i < strCount; i++ {
		if int(offsetsBase+i*4+4) > len(data) {
			break
		}
		off := binary.LittleEndian.Uint32(data[offsetsBase+i*4:])
		p := dataBase + off
		if int(p) >= len(data) {
			continue
		}
		if isUTF8 {
			// Skip UTF-16 length (1-2 bytes)
			if data[p]&0x80 != 0 {
				p += 2
			} else {
				p += 1
			}
			// Read UTF-8 byte length (1-2 bytes)
			var blen uint32
			if int(p) < len(data) && data[p]&0x80 != 0 {
				blen = uint32(data[p]&0x7f)<<8 | uint32(data[p+1])
				p += 2
			} else if int(p) < len(data) {
				blen = uint32(data[p])
				p += 1
			}
			if int(p+blen) <= len(data) {
				out[i] = string(data[p : p+blen])
			}
		} else {
			if int(p+2) > len(data) {
				continue
			}
			u16len := uint32(binary.LittleEndian.Uint16(data[p:]))
			p += 2
			if u16len&0x8000 != 0 {
				u16len = ((u16len & 0x7fff) << 16) | uint32(binary.LittleEndian.Uint16(data[p:]))
				p += 2
			}
			if int(p+u16len*2) <= len(data) {
				u := make([]uint16, u16len)
				for j := uint32(0); j < u16len; j++ {
					u[j] = binary.LittleEndian.Uint16(data[p+j*2:])
				}
				out[i] = string(utf16.Decode(u))
			}
		}
	}
	return out
}

func ParseAXML(data []byte) (*XMLNode, error) {
	if len(data) < 8 || binary.LittleEndian.Uint16(data[0:]) != resXMLType {
		if IsLikelyProtoXML(data) {
			return ParseProtoXML(data)
		}
		return nil, fmt.Errorf("invalid AXML header")
	}
	pos := uint32(8)
	var pool []string
	var resMap []uint32
	var root *XMLNode
	var stack []*XMLNode

	strAt := func(idx int32) string {
		if idx >= 0 && int(idx) < len(pool) {
			return pool[idx]
		}
		return ""
	}

	for int(pos+8) <= len(data) {
		ctype := binary.LittleEndian.Uint16(data[pos:])
		hdrSize := binary.LittleEndian.Uint16(data[pos+2:])
		csize := binary.LittleEndian.Uint32(data[pos+4:])
		if csize < 8 || int(pos+csize) > len(data) {
			break
		}
		switch ctype {
		case resStringPoolType:
			pool = parseStringPool(data, pos)
		case resXMLResourceMap:
			cnt := (csize - uint32(hdrSize)) / 4
			resMap = make([]uint32, cnt)
			for i := uint32(0); i < cnt; i++ {
				resMap[i] = binary.LittleEndian.Uint32(data[pos+uint32(hdrSize)+i*4:])
			}
		case resXMLStartElem:
			ext := pos + uint32(hdrSize)
			nameIdx := int32(binary.LittleEndian.Uint32(data[ext+4:]))
			attrStart := binary.LittleEndian.Uint16(data[ext+8:])
			attrSize := binary.LittleEndian.Uint16(data[ext+10:])
			attrCount := binary.LittleEndian.Uint16(data[ext+12:])
			node := &XMLNode{
				Tag:   strAt(nameIdx),
				Attrs: make(map[string]XMLAttr, attrCount),
			}
			ab := ext + uint32(attrStart)
			for i := uint16(0); i < attrCount; i++ {
				a := ab + uint32(i)*uint32(attrSize)
				nsIdx := int32(binary.LittleEndian.Uint32(data[a:]))
				anIdx := int32(binary.LittleEndian.Uint32(data[a+4:]))
				rawIdx := int32(binary.LittleEndian.Uint32(data[a+8:]))
				dtype := data[a+15]
				dval := binary.LittleEndian.Uint32(data[a+16:])
				aname := strAt(anIdx)
				var rid uint32
				if anIdx >= 0 && int(anIdx) < len(resMap) {
					rid = resMap[anIdx]
				}
				if aname == "" && rid != 0 {
					aname = AndroidAttrName(rid)
				}
				rawVal := strAt(rawIdx)
				if rawVal == "" && dtype == 0x03 { // TYPE_STRING
					rawVal = strAt(int32(dval))
				}
				attrKey := aname
				if attrKey == "" && rid != 0 {
					attrKey = fmt.Sprintf("@0x%08x", rid)
				} else if attrKey == "" {
					attrKey = fmt.Sprintf("@idx_%d", i)
				}
				node.Attrs[attrKey] = XMLAttr{
					Namespace: strAt(nsIdx),
					Name:      aname,
					ResID:     rid,
					RawValue:  rawVal,
					DataType:  dtype,
					Data:      dval,
				}
			}
			if len(stack) == 0 {
				root = node
			} else {
				p := stack[len(stack)-1]
				p.Children = append(p.Children, node)
			}
			stack = append(stack, node)
		case resXMLEndElem:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
		pos += csize
	}
	return root, nil
}

// ResourceTable holds parsed entries from resources.arsc.
type ResourceTable struct {
	ByID       map[uint32]ResEntry
	ByName     map[string]uint32 // "type/name" -> resID (e.g. "layout/activity_main", "id/btnInject")
	GlobalStr  []string
	day, night map[uint32]ResEntry
}

// Lookup selects an explicit night/notnight variant ahead of the default,
// without changing the table shared by different Activity contexts.
func (rt *ResourceTable) Lookup(id uint32, night bool) (ResEntry, bool) {
	if rt == nil {
		return ResEntry{}, false
	}
	entries := rt.day
	if night {
		entries = rt.night
	}
	if ent, ok := entries[id]; ok {
		if base, exists := rt.ByID[id]; ent.sdkRank == 0 && exists && base.sdkRank > 0 {
			return base, true
		}
		return ent, true
	}
	ent, ok := rt.ByID[id]
	return ent, ok
}

func addResource(entries *map[uint32]ResEntry, id uint32, entry ResEntry) {
	if *entries == nil {
		*entries = make(map[uint32]ResEntry)
	}
	if prev, exists := (*entries)[id]; !exists || entry.preferredTo(prev) {
		(*entries)[id] = entry
	}
}

// MergeFrom merges resource entries from a split APK's resources.arsc into this table.
// Non-empty string/file values from config splits (locale/DPI) enrich or override missing base values.
func (rt *ResourceTable) MergeFrom(other *ResourceTable) {
	if rt == nil || other == nil {
		return
	}
	if rt.ByID == nil {
		rt.ByID = make(map[uint32]ResEntry)
	}
	if rt.ByName == nil {
		rt.ByName = make(map[string]uint32)
	}
	for id, ent := range other.ByID {
		addResource(&rt.ByID, id, ent)
	}
	for id, ent := range other.day {
		addResource(&rt.day, id, ent)
	}
	for id, ent := range other.night {
		addResource(&rt.night, id, ent)
	}
	for k, id := range other.ByName {
		if _, exists := rt.ByName[k]; !exists {
			rt.ByName[k] = id
		}
	}
}

type ResEntry struct {
	ID       uint32
	TypeName string
	Name     string
	DataType uint8
	sdkRank  uint16
	Data     uint32
	StrVal   string
	Array    []ResEntry // elements for complex array resources (array/string-array/integer-array)
}

func ParseARSC(data []byte) (*ResourceTable, error) {
	return ParseARSCForSDK(data, 34)
}

// Android stores the minimum API level at offset 24 in ResTable_config.
// The day/night dimension is selected separately at lookup time.
func resourceVariant(config []byte, sdk int) (uint16, bool) {
	if len(config) < 28 {
		return 1, true
	}
	version := binary.LittleEndian.Uint16(config[24:])
	if int(version) > sdk {
		return 0, false
	}
	for i, b := range config {
		if i == 29 {
			b &^= 0x30
		} // uiMode, UI_MODE_NIGHT_MASK
		if i >= 4 && i != 24 && i != 25 && b != 0 {
			// Other qualifiers need locale, density, or display matching.
			// Do not rank them by SDK alone.
			return 0, true
		}
	}
	return version + 1, true
}

func (ent ResEntry) preferredTo(prev ResEntry) bool {
	if ent.sdkRank != prev.sdkRank {
		return ent.sdkRank > prev.sdkRank
	}
	return (prev.StrVal == "" && ent.StrVal != "") || (len(prev.Array) == 0 && len(ent.Array) > 0)
}

func ParseARSCForSDK(data []byte, sdk int) (*ResourceTable, error) {
	if len(data) < 12 || binary.LittleEndian.Uint16(data[0:]) != resTableType {
		if rt, err := ParseProtoARSC(data); err == nil {
			return rt, nil
		}
		return nil, fmt.Errorf("invalid ARSC header")
	}
	rt := &ResourceTable{
		ByID:   make(map[uint32]ResEntry),
		ByName: make(map[string]uint32),
	}
	hdrSize := binary.LittleEndian.Uint16(data[2:])
	pos := uint32(hdrSize)

	for int(pos+8) <= len(data) {
		ctype := binary.LittleEndian.Uint16(data[pos:])
		chdr := binary.LittleEndian.Uint16(data[pos+2:])
		csize := binary.LittleEndian.Uint32(data[pos+4:])
		if csize < 8 || int(pos+csize) > len(data) {
			break
		}
		switch ctype {
		case resStringPoolType:
			rt.GlobalStr = parseStringPool(data, pos)
		case resTablePackageType:
			pkgID := binary.LittleEndian.Uint32(data[pos+8:])
			typeStringsOff := binary.LittleEndian.Uint32(data[pos+268:])
			keyStringsOff := binary.LittleEndian.Uint32(data[pos+276:])
			var typePool, keyPool []string
			if typeStringsOff != 0 {
				typePool = parseStringPool(data, pos+typeStringsOff)
			}
			if keyStringsOff != 0 {
				keyPool = parseStringPool(data, pos+keyStringsOff)
			}
			// Walk child chunks inside package
			sub := pos + uint32(chdr)
			end := pos + csize
			for sub+8 <= end {
				st := binary.LittleEndian.Uint16(data[sub:])
				sh := binary.LittleEndian.Uint16(data[sub+2:])
				ss := binary.LittleEndian.Uint32(data[sub+4:])
				if ss < 8 || sub+ss > end {
					break
				}
				if st == resTableTypeType && sh >= 20 && uint32(sh) <= ss {
					config := data[sub+20 : sub+uint32(sh)]
					rank, compatible := resourceVariant(config, sdk)
					table := &rt.ByID
					if len(config) > 29 {
						switch config[29] & 0x30 {
						case 0x10:
							table = &rt.day
						case 0x20:
							table = &rt.night
						}
					}
					if !compatible {
						sub += ss
						continue
					}
					typeID := uint32(data[sub+8])
					typeFlags := data[sub+9]
					entryCount := binary.LittleEndian.Uint32(data[sub+12:])
					entriesStart := binary.LittleEndian.Uint32(data[sub+16:])
					offsetsStart := sub + uint32(sh)
					tName := ""
					if typeID >= 1 && int(typeID-1) < len(typePool) {
						tName = typePool[typeID-1]
					}
					type entryRef struct{ idx, off uint32 }
					var refs []entryRef
					if typeFlags&0x01 != 0 { // FLAG_SPARSE: (idx uint16, offset16 uint16)*
						for i := uint32(0); i < entryCount; i++ {
							if int(offsetsStart+i*4+4) > len(data) {
								break
							}
							idx := uint32(binary.LittleEndian.Uint16(data[offsetsStart+i*4:]))
							o16 := binary.LittleEndian.Uint16(data[offsetsStart+i*4+2:])
							if o16 == 0xFFFF {
								continue
							}
							refs = append(refs, entryRef{idx, uint32(o16) * 4})
						}
					} else if typeFlags&0x02 != 0 { // FLAG_OFFSET16
						for eIdx := uint32(0); eIdx < entryCount; eIdx++ {
							if int(offsetsStart+eIdx*2+2) > len(data) {
								break
							}
							o16 := binary.LittleEndian.Uint16(data[offsetsStart+eIdx*2:])
							if o16 == 0xFFFF {
								continue
							}
							refs = append(refs, entryRef{eIdx, uint32(o16) * 4})
						}
					} else {
						for eIdx := uint32(0); eIdx < entryCount; eIdx++ {
							if int(offsetsStart+eIdx*4+4) > len(data) {
								break
							}
							eOff := binary.LittleEndian.Uint32(data[offsetsStart+eIdx*4:])
							if eOff == 0xFFFFFFFF {
								continue
							}
							refs = append(refs, entryRef{eIdx, eOff})
						}
					}
					for _, er := range refs {
						eIdx, eOff := er.idx, er.off
						ep := sub + entriesStart + eOff
						if int(ep+8) > len(data) {
							continue
						}
						eSize := binary.LittleEndian.Uint16(data[ep:])
						eFlags := binary.LittleEndian.Uint16(data[ep+2:])
						keyIdx := binary.LittleEndian.Uint32(data[ep+4:])
						kName := ""
						if int(keyIdx) < len(keyPool) {
							kName = keyPool[keyIdx]
						}
						resID := (pkgID << 24) | (typeID << 16) | eIdx
						entry := ResEntry{
							sdkRank:  rank,
							ID:       resID,
							TypeName: tName,
							Name:     kName,
						}
						if (eFlags & 0x0001) != 0 {
							// ResTable_map_entry: parent(uint32) at ep+8, count(uint32) at ep+12, maps at ep+16 (12 bytes each).
							if int(ep+16) <= len(data) {
								if tName == "style" {
									entry.Data = binary.LittleEndian.Uint32(data[ep+8:])
								}
								count := binary.LittleEndian.Uint32(data[ep+12:])
								if count > 4096 {
									count = 4096
								}
								mp := ep + 16
								for mi := uint32(0); mi < count; mi++ {
									if int(mp+12) > len(data) {
										break
									}
									mdt := data[mp+7]
									mdata := binary.LittleEndian.Uint32(data[mp+8:])
									item := ResEntry{ID: binary.LittleEndian.Uint32(data[mp:]), DataType: mdt, Data: mdata}
									if mdt == 0x03 && int(mdata) < len(rt.GlobalStr) {
										item.StrVal = rt.GlobalStr[mdata]
									}
									entry.Array = append(entry.Array, item)
									mp += 12
								}
							}
						} else if int(ep+uint32(eSize)+8) <= len(data) {
							vp := ep + uint32(eSize)
							entry.DataType = data[vp+3]
							entry.Data = binary.LittleEndian.Uint32(data[vp+4:])
							if entry.DataType == 0x03 && int(entry.Data) < len(rt.GlobalStr) {
								entry.StrVal = rt.GlobalStr[entry.Data]
							}
						}
						// Prefer the highest compatible version within each configuration.
						addResource(table, resID, entry)
						if tName != "" && kName != "" {
							rt.ByName[tName+"/"+kName] = resID
						}
					}
				}
				sub += ss
			}
		}
		pos += csize
	}
	return rt, nil
}

// DecodeColor converts an Android ARGB uint32 to CSS rgba(...) string.
func DecodeColor(argb uint32) string {
	a := float64((argb>>24)&0xff) / 255.0
	r := (argb >> 16) & 0xff
	g := (argb >> 8) & 0xff
	b := argb & 0xff
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", r, g, b, a)
}

// ParseColorString parses "#RRGGBB" or "#AARRGGBB".
func ParseColorString(s string) (uint32, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 6 {
		var v uint32
		if _, err := fmt.Sscanf(s, "%x", &v); err == nil {
			return 0xFF000000 | v, true
		}
	} else if len(s) == 8 {
		var v uint32
		if _, err := fmt.Sscanf(s, "%x", &v); err == nil {
			return v, true
		}
	}
	return 0, false
}
