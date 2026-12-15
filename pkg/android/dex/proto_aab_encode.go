package dex

import (
	"bytes"
	"encoding/binary"
	"sort"
)

// Protobuf wire encoders for aapt.pb.XmlNode and aapt.pb.ResourceTable
// enabling clean-room APK -> AAB packaging and round-trip AAB testing.

func pbAppendVarint(buf *bytes.Buffer, v uint64) {
	for v >= 0x80 {
		buf.WriteByte(byte(v) | 0x80)
		v >>= 7
	}
	buf.WriteByte(byte(v))
}

func pbAppendTag(buf *bytes.Buffer, fieldNum int, wireType int) {
	pbAppendVarint(buf, uint64(fieldNum<<3|wireType))
}

func pbAppendBytesField(buf *bytes.Buffer, fieldNum int, data []byte) {
	pbAppendTag(buf, fieldNum, pbWireBytes)
	pbAppendVarint(buf, uint64(len(data)))
	buf.Write(data)
}

func pbAppendStringField(buf *bytes.Buffer, fieldNum int, s string) {
	if s == "" {
		return
	}
	pbAppendBytesField(buf, fieldNum, []byte(s))
}

func pbAppendUint32Field(buf *bytes.Buffer, fieldNum int, v uint32) {
	if v == 0 {
		return
	}
	pbAppendTag(buf, fieldNum, pbWireVarint)
	pbAppendVarint(buf, uint64(v))
}

func pbEncodeSubUint32(v uint32) []byte {
	var b bytes.Buffer
	pbAppendTag(&b, 1, pbWireVarint)
	pbAppendVarint(&b, uint64(v))
	return b.Bytes()
}

func pbEncodeItem(dtype uint8, data uint32, strVal string) []byte {
	var item bytes.Buffer
	switch dtype {
	case 0x01, 0x02: // TYPE_REFERENCE, TYPE_ATTRIBUTE
		var ref bytes.Buffer
		if dtype == 0x02 {
			pbAppendUint32Field(&ref, 1, 1) // ATTRIBUTE
		}
		pbAppendUint32Field(&ref, 2, data)
		if len(strVal) > 1 && (strVal[0] == '@' || strVal[0] == '?') {
			pbAppendStringField(&ref, 3, strVal[1:])
		}
		pbAppendBytesField(&item, 1, ref.Bytes())
	case 0x03: // TYPE_STRING
		var sm bytes.Buffer
		pbAppendTag(&sm, 1, pbWireBytes)
		pbAppendVarint(&sm, uint64(len(strVal)))
		sm.WriteString(strVal)
		pbAppendBytesField(&item, 2, sm.Bytes())
	case 0x04: // TYPE_FLOAT
		var pm bytes.Buffer
		pbAppendTag(&pm, 3, pbWire32Bit)
		var f4 [4]byte
		binary.LittleEndian.PutUint32(f4[:], data)
		pm.Write(f4[:])
		pbAppendBytesField(&item, 7, pm.Bytes())
	case 0x05: // TYPE_DIMENSION
		var pm bytes.Buffer
		pbAppendTag(&pm, 13, pbWireVarint)
		pbAppendVarint(&pm, uint64(data))
		pbAppendBytesField(&item, 7, pm.Bytes())
	case 0x06: // TYPE_FRACTION
		var pm bytes.Buffer
		pbAppendTag(&pm, 14, pbWireVarint)
		pbAppendVarint(&pm, uint64(data))
		pbAppendBytesField(&item, 7, pm.Bytes())
	case 0x10: // TYPE_INT_DEC
		var pm bytes.Buffer
		pbAppendTag(&pm, 6, pbWireVarint)
		pbAppendVarint(&pm, uint64(int64(int32(data))))
		pbAppendBytesField(&item, 7, pm.Bytes())
	case 0x11: // TYPE_INT_HEX
		var pm bytes.Buffer
		pbAppendTag(&pm, 7, pbWireVarint)
		pbAppendVarint(&pm, uint64(data))
		pbAppendBytesField(&item, 7, pm.Bytes())
	case 0x12: // TYPE_INT_BOOLEAN
		var pm bytes.Buffer
		pbAppendTag(&pm, 8, pbWireVarint)
		if data != 0 {
			pbAppendVarint(&pm, 1)
		} else {
			pbAppendVarint(&pm, 0)
		}
		pbAppendBytesField(&item, 7, pm.Bytes())
	case 0x1c, 0x1d, 0x1e, 0x1f: // COLOR_*
		var pm bytes.Buffer
		fn := 9 + int(dtype-0x1c)
		pbAppendTag(&pm, fn, pbWireVarint)
		pbAppendVarint(&pm, uint64(data))
		pbAppendBytesField(&item, 7, pm.Bytes())
	default:
		if strVal != "" {
			var sm bytes.Buffer
			pbAppendStringField(&sm, 1, strVal)
			pbAppendBytesField(&item, 2, sm.Bytes())
		}
	}
	return item.Bytes()
}

// EncodeProtoXML serializes an *XMLNode tree into aapt.pb.XmlNode protobuf bytes.
func EncodeProtoXML(n *XMLNode) []byte {
	if n == nil {
		return nil
	}
	var elem bytes.Buffer
	pbAppendStringField(&elem, 3, n.Tag)

	keys := make([]string, 0, len(n.Attrs))
	for k := range n.Attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a := n.Attrs[k]
		var ab bytes.Buffer
		pbAppendStringField(&ab, 1, a.Namespace)
		pbAppendStringField(&ab, 2, a.Name)
		pbAppendStringField(&ab, 3, a.RawValue)
		pbAppendUint32Field(&ab, 5, a.ResID)
		if a.DataType != 0 && a.DataType != 0x03 {
			if it := pbEncodeItem(a.DataType, a.Data, a.RawValue); len(it) > 0 {
				pbAppendBytesField(&ab, 6, it)
			}
		}
		pbAppendBytesField(&elem, 4, ab.Bytes())
	}
	for _, ch := range n.Children {
		if cb := EncodeProtoXML(ch); len(cb) > 0 {
			pbAppendBytesField(&elem, 5, cb)
		}
	}

	var node bytes.Buffer
	pbAppendBytesField(&node, 1, elem.Bytes())
	return node.Bytes()
}

// EncodeProtoARSC serializes a *ResourceTable into aapt.pb.ResourceTable (resources.pb) bytes.
func EncodeProtoARSC(rt *ResourceTable, pkgName string) []byte {
	if rt == nil {
		rt = &ResourceTable{}
	}
	// Group entries by pkgID -> typeID -> entries
	type typeBucket struct {
		typeID   uint32
		typeName string
		entries  []ResEntry
	}
	pkgTypes := map[uint32]map[uint32]*typeBucket{}
	for id, ent := range rt.ByID {
		pid := (id >> 24) & 0xff
		if pid == 0 {
			pid = 0x7f
		}
		tid := (id >> 16) & 0xff
		if tid == 0 {
			tid = 1
		}
		if pkgTypes[pid] == nil {
			pkgTypes[pid] = map[uint32]*typeBucket{}
		}
		tb := pkgTypes[pid][tid]
		if tb == nil {
			tb = &typeBucket{typeID: tid, typeName: ent.TypeName}
			pkgTypes[pid][tid] = tb
		}
		if tb.typeName == "" && ent.TypeName != "" {
			tb.typeName = ent.TypeName
		}
		tb.entries = append(tb.entries, ent)
	}
	if len(pkgTypes) == 0 {
		pkgTypes[0x7f] = map[uint32]*typeBucket{}
	}

	var pids []int
	for pid := range pkgTypes {
		pids = append(pids, int(pid))
	}
	sort.Ints(pids)

	var table bytes.Buffer
	for _, pidInt := range pids {
		pid := uint32(pidInt)
		var pkgBuf bytes.Buffer
		pbAppendBytesField(&pkgBuf, 1, pbEncodeSubUint32(pid))
		if pkgName != "" {
			pbAppendStringField(&pkgBuf, 2, pkgName)
		}
		var tids []int
		for tid := range pkgTypes[pid] {
			tids = append(tids, int(tid))
		}
		sort.Ints(tids)
		for _, tidInt := range tids {
			tb := pkgTypes[pid][uint32(tidInt)]
			sort.Slice(tb.entries, func(i, j int) bool { return tb.entries[i].ID < tb.entries[j].ID })
			var typeBuf bytes.Buffer
			pbAppendBytesField(&typeBuf, 1, pbEncodeSubUint32(tb.typeID))
			pbAppendStringField(&typeBuf, 2, tb.typeName)
			for _, ent := range tb.entries {
				var entBuf bytes.Buffer
				pbAppendBytesField(&entBuf, 1, pbEncodeSubUint32(ent.ID&0xffff))
				pbAppendStringField(&entBuf, 2, ent.Name)

				var valBuf bytes.Buffer
				dt := ent.DataType
				if dt == 0 && ent.StrVal != "" {
					dt = 0x03
				}
				if it := pbEncodeItem(dt, ent.Data, ent.StrVal); len(it) > 0 {
					pbAppendBytesField(&valBuf, 4, it)
				}
				var cfgVal bytes.Buffer
				pbAppendBytesField(&cfgVal, 1, nil) // default Configuration{}
				pbAppendBytesField(&cfgVal, 2, valBuf.Bytes())
				pbAppendBytesField(&entBuf, 6, cfgVal.Bytes())

				pbAppendBytesField(&typeBuf, 3, entBuf.Bytes())
			}
			pbAppendBytesField(&pkgBuf, 3, typeBuf.Bytes())
		}
		pbAppendBytesField(&table, 2, pkgBuf.Bytes())
	}
	return table.Bytes()
}
