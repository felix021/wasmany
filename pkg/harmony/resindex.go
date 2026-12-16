package harmony

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// ResourceIndex represents a parsed OpenHarmony / HarmonyOS Restool (V1 & V2) resources.index table.
type ResourceIndex struct {
	Version string
	ByID    map[uint32]ResourceEntry
	ByName  map[string]ResourceEntry // e.g. "string:app_name" or "app_name"
}

type ResourceEntry struct {
	ID     uint32
	Type   uint32
	Name   string
	Values []string
}

var restoolTypeNames = map[uint32]string{
	0:  "element",
	8:  "integer",
	9:  "string",
	10: "strarray",
	11: "intarray",
	12: "boolean",
	14: "color",
	15: "id",
	16: "theme",
	17: "plural",
	18: "float",
	19: "media",
	20: "profile",
	22: "pattern",
	23: "symbol",
}

// ParseResourceIndex parses HarmonyOS resources.index binary format (RestoolV2 & RestoolV1).
func ParseResourceIndex(data []byte) *ResourceIndex {
	ri := &ResourceIndex{
		ByID:   make(map[uint32]ResourceEntry),
		ByName: make(map[string]ResourceEntry),
	}
	if len(data) < 140 {
		return ri
	}
	verEnd := bytes.IndexByte(data[:128], 0)
	if verEnd < 0 {
		verEnd = 128
	}
	ri.Version = strings.TrimSpace(string(data[:verEnd]))

	isV2 := strings.HasPrefix(ri.Version, "RestoolV2")
	dataSecOff := int(binary.LittleEndian.Uint32(data[136:140]))

	// 1. Locate "IDSS" table in RestoolV2 (maps resId -> name, type, dataOffset)
	type idMeta struct {
		resID   uint32
		resType uint32
		dataOff uint32
		name    string
	}
	var metas []idMeta

	idssIdx := bytes.Index(data[128:min(len(data), max(140, dataSecOff+16))], []byte("IDSS"))
	if isV2 && idssIdx >= 0 {
		p := 128 + idssIdx + 4
		if p+12 <= len(data) {
			_ = binary.LittleEndian.Uint32(data[p : p+4]) // idssSize
			typeCount := int(binary.LittleEndian.Uint32(data[p+4 : p+8]))
			p += 12
			for t := 0; t < typeCount && p+12 <= len(data); t++ {
				resType := binary.LittleEndian.Uint32(data[p : p+4])
				_ = binary.LittleEndian.Uint32(data[p+4 : p+8]) // groupSize
				cnt := int(binary.LittleEndian.Uint32(data[p+8 : p+12]))
				p += 12
				for k := 0; k < cnt && p+12 <= len(data); k++ {
					resID := binary.LittleEndian.Uint32(data[p : p+4])
					dOff := binary.LittleEndian.Uint32(data[p+4 : p+8])
					nLen := int(binary.LittleEndian.Uint32(data[p+8 : p+12]))
					p += 12
					if nLen < 0 || p+nLen > len(data) {
						break
					}
					nm := strings.TrimRight(string(data[p:p+nLen]), "\x00")
					p += nLen
					metas = append(metas, idMeta{resID: resID, resType: resType, dataOff: dOff, name: nm})
				}
			}
		}

		// Read values from DATA section records in RestoolV2
		for _, m := range metas {
			doff := int(m.dataOff)
			var vals []string
			if doff >= 0 && doff+12 <= len(data) {
				recID := binary.LittleEndian.Uint32(data[doff : doff+4])
				cfgCnt := int(binary.LittleEndian.Uint32(data[doff+8 : doff+12]))
				if recID == m.resID && cfgCnt > 0 && cfgCnt <= 64 {
					q := doff + 12
					for c := 0; c < cfgCnt && q+8 <= len(data); c++ {
						valOff := int(binary.LittleEndian.Uint32(data[q+4 : q+8]))
						q += 8
						if valOff >= 0 && valOff+2 <= len(data) {
							vLen := int(binary.LittleEndian.Uint16(data[valOff : valOff+2]))
							if vLen >= 0 && valOff+2+vLen <= len(data) {
								v := strings.TrimRight(string(data[valOff+2:valOff+2+vLen]), "\x00")
								vals = append(vals, v)
							}
						}
					}
				}
			}
			ent := ResourceEntry{ID: m.resID, Type: m.resType, Name: m.name, Values: vals}
			ri.ByID[m.resID] = ent
			ri.ByName[m.name] = ent
			if tName := restoolTypeNames[m.resType]; tName != "" {
				ri.ByName[tName+":"+m.name] = ent
			}
		}
		return ri
	}

	// Fallback: RestoolV1 IDSS + record scanner
	p := 136
	for {
		idx := bytes.Index(data[p:], []byte("IDSS"))
		if idx < 0 {
			break
		}
		pos := p + idx + 4
		if pos+4 > len(data) {
			break
		}
		cnt := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		pos += 4
		for k := 0; k < cnt && pos+8 <= len(data); k++ {
			rid := binary.LittleEndian.Uint32(data[pos : pos+4])
			dOff := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
			pos += 8
			if dOff > 0 && dOff+16 <= len(data) {
				recSz := int(binary.LittleEndian.Uint32(data[dOff : dOff+4]))
				rType := binary.LittleEndian.Uint32(data[dOff+4 : dOff+8])
				if recSz > 12 && dOff+4+recSz <= len(data) {
					rec := data[dOff+12 : dOff+4+recSz]
					if len(rec) >= 2 {
						vLen := int(binary.LittleEndian.Uint16(rec[0:2]))
						if 2+vLen <= len(rec) {
							val := strings.TrimRight(string(rec[2:2+vLen]), "\x00")
							rest := rec[2+vLen:]
							nm := ""
							if len(rest) >= 2 {
								nLen := int(binary.LittleEndian.Uint16(rest[0:2]))
								if 2+nLen <= len(rest) {
									nm = strings.TrimRight(string(rest[2:2+nLen]), "\x00")
								}
							}
							ent := ResourceEntry{ID: rid, Type: rType, Name: nm, Values: []string{val}}
							ri.ByID[rid] = ent
							if nm != "" {
								ri.ByName[nm] = ent
								if tn := restoolTypeNames[rType]; tn != "" {
									ri.ByName[tn+":"+nm] = ent
								}
							}
						}
					}
				}
			}
		}
		p = pos
	}
	return ri
}

// Resolve resolves a resource ID or "$string:foo" / "$media:app_icon" reference to its primary value.
func (ri *ResourceIndex) Resolve(ref string, fallbackID uint32) string {
	if ri == nil {
		return ref
	}
	if fallbackID != 0 {
		if ent, ok := ri.ByID[fallbackID]; ok && len(ent.Values) > 0 && ent.Values[0] != "" {
			return ent.Values[0]
		}
	}
	trimmed := strings.TrimSpace(ref)
	if strings.HasPrefix(trimmed, "$") {
		key := strings.TrimPrefix(trimmed, "$")
		if ent, ok := ri.ByName[key]; ok && len(ent.Values) > 0 {
			return ent.Values[0]
		}
		if colon := strings.IndexByte(key, ':'); colon >= 0 {
			if ent, ok := ri.ByName[key[colon+1:]]; ok && len(ent.Values) > 0 {
				return ent.Values[0]
			}
		}
	}
	return ref
}
