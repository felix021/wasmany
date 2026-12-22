package nib

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"
)

const (
	maxBPlistDepth  = 128
	maxKeyedObjects = 1 << 17
)

type plistSliceKey struct {
	ptr *any
	n   int
}

type plistUID uint64

type plistEntry struct {
	key string
	val any
}

type plistDict struct {
	entries []plistEntry
}

func (d plistDict) get(key string) (any, bool) {
	for _, e := range d.entries {
		if e.key == key {
			return e.val, true
		}
	}
	return nil, false
}

type bplistParser struct {
	data    []byte
	offsets []uint64
	refSize int
	cache   []any
	vis     []uint8 // 0=unseen, 1=visiting, 2=done
}

func parseBPlist(data []byte) (any, error) {
	if len(data) < 40 || string(data[:8]) != "bplist00" {
		return nil, fmt.Errorf("invalid bplist00 header")
	}
	trailer := data[len(data)-32:]
	offSize := int(trailer[6])
	refSize := int(trailer[7])
	if (offSize != 1 && offSize != 2 && offSize != 4 && offSize != 8) ||
		(refSize != 1 && refSize != 2 && refSize != 4 && refSize != 8) {
		return nil, fmt.Errorf("invalid bplist00 integer width")
	}
	numObjects := binary.BigEndian.Uint64(trailer[8:16])
	topObject := binary.BigEndian.Uint64(trailer[16:24])
	offTable := binary.BigEndian.Uint64(trailer[24:32])
	trailerPos := uint64(len(data) - 32)
	if numObjects == 0 || numObjects > 1<<18 || topObject >= numObjects || offTable < 8 || offTable >= trailerPos {
		return nil, fmt.Errorf("invalid bplist00 trailer bounds")
	}
	tableBytes := numObjects * uint64(offSize)
	if tableBytes > trailerPos-offTable {
		return nil, fmt.Errorf("truncated bplist00 offset table")
	}
	offsets := make([]uint64, int(numObjects))
	for i := range offsets {
		pos := int(offTable) + i*offSize
		off := readBigUint(data[pos : pos+offSize])
		if off < 8 || off >= offTable {
			return nil, fmt.Errorf("invalid bplist00 object %d offset", i)
		}
		offsets[i] = off
	}
	p := &bplistParser{
		data:    data[:offTable],
		offsets: offsets,
		refSize: refSize,
		cache:   make([]any, int(numObjects)),
		vis:     make([]uint8, int(numObjects)),
	}
	return p.decodeObject(int(topObject), 0)
}

func readBigUint(b []byte) uint64 {
	var v uint64
	for _, x := range b {
		v = (v << 8) | uint64(x)
	}
	return v
}

func (p *bplistParser) readCount(pos int, low uint8) (int, int, error) {
	if low != 0x0f {
		return int(low), pos, nil
	}
	if pos >= len(p.data) {
		return 0, 0, fmt.Errorf("truncated bplist00 length marker")
	}
	intMarker := p.data[pos]
	if intMarker&0xf0 != 0x10 {
		return 0, 0, fmt.Errorf("invalid bplist00 length integer marker %#x", intMarker)
	}
	nBytes := 1 << (intMarker & 0x0f)
	pos++
	if nBytes > 8 || pos+nBytes > len(p.data) {
		return 0, 0, fmt.Errorf("truncated bplist00 length integer")
	}
	count := readBigUint(p.data[pos : pos+nBytes])
	if count > uint64(len(p.data)) {
		return 0, 0, fmt.Errorf("bplist00 length exceeds archive size")
	}
	return int(count), pos + nBytes, nil
}

func (p *bplistParser) decodeObject(idx, depth int) (any, error) {
	if depth > maxBPlistDepth {
		return nil, fmt.Errorf("bplist00 nesting exceeds depth limit %d", maxBPlistDepth)
	}
	if idx < 0 || idx >= len(p.offsets) {
		return nil, fmt.Errorf("bplist00 object ref %d out of range", idx)
	}
	if p.vis[idx] == 2 {
		return p.cache[idx], nil
	}
	if p.vis[idx] == 1 {
		return nil, fmt.Errorf("bplist00 cycle at object %d", idx)
	}
	p.vis[idx] = 1
	pos := int(p.offsets[idx])
	if pos >= len(p.data) {
		return nil, fmt.Errorf("bplist00 object %d offset out of bounds", idx)
	}
	marker := p.data[pos]
	pos++
	kind, low := marker&0xf0, marker&0x0f
	var out any
	switch kind {
	case 0x00:
		switch low {
		case 0x00:
			out = nil
		case 0x08:
			out = false
		case 0x09:
			out = true
		default:
			return nil, fmt.Errorf("unsupported bplist00 singleton %#x", marker)
		}
	case 0x10:
		nBytes := 1 << low
		if nBytes > 16 || pos+nBytes > len(p.data) {
			return nil, fmt.Errorf("invalid bplist00 int size %d", nBytes)
		}
		raw := p.data[pos : pos+nBytes]
		if nBytes == 16 {
			out = int64(readBigUint(raw[8:]))
		} else {
			out = int64(readBigUint(raw))
		}
	case 0x20:
		nBytes := 1 << low
		if pos+nBytes > len(p.data) {
			return nil, fmt.Errorf("truncated bplist00 real")
		}
		switch nBytes {
		case 4:
			out = math.Float32frombits(binary.BigEndian.Uint32(p.data[pos : pos+4]))
		case 8:
			out = math.Float64frombits(binary.BigEndian.Uint64(p.data[pos : pos+8]))
		default:
			return nil, fmt.Errorf("unsupported bplist00 real width %d", nBytes)
		}
	case 0x30:
		if low != 3 || pos+8 > len(p.data) {
			return nil, fmt.Errorf("invalid bplist00 date")
		}
		out = math.Float64frombits(binary.BigEndian.Uint64(p.data[pos : pos+8]))
	case 0x40:
		count, next, err := p.readCount(pos, low)
		if err != nil || next+count > len(p.data) {
			return nil, fmt.Errorf("invalid bplist00 data")
		}
		out = bytes.Clone(p.data[next : next+count])
	case 0x50:
		count, next, err := p.readCount(pos, low)
		if err != nil || next+count > len(p.data) {
			return nil, fmt.Errorf("invalid bplist00 ASCII string")
		}
		out = string(p.data[next : next+count])
	case 0x60:
		count, next, err := p.readCount(pos, low)
		if err != nil || count > (len(p.data)-next)/2 {
			return nil, fmt.Errorf("invalid bplist00 UTF-16 string")
		}
		units := make([]uint16, count)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(p.data[next+i*2:])
		}
		out = string(utf16.Decode(units))
	case 0x80:
		nBytes := int(low) + 1
		if nBytes > 8 || pos+nBytes > len(p.data) {
			return nil, fmt.Errorf("invalid bplist00 UID")
		}
		out = plistUID(readBigUint(p.data[pos : pos+nBytes]))
	case 0xa0, 0xc0:
		count, next, err := p.readCount(pos, low)
		if err != nil || count > (len(p.data)-next)/p.refSize {
			return nil, fmt.Errorf("invalid bplist00 array")
		}
		items := make([]any, count)
		for i := 0; i < count; i++ {
			refRaw := readBigUint(p.data[next+i*p.refSize : next+(i+1)*p.refSize])
			if refRaw >= uint64(len(p.offsets)) {
				return nil, fmt.Errorf("bplist00 object ref %d out of range", refRaw)
			}
			val, err := p.decodeObject(int(refRaw), depth+1)
			if err != nil {
				return nil, err
			}
			items[i] = val
		}
		out = items
	case 0xd0:
		count, next, err := p.readCount(pos, low)
		if err != nil || count > (len(p.data)-next)/(2*p.refSize) {
			return nil, fmt.Errorf("invalid bplist00 dict")
		}
		valStart := next + count*p.refSize
		entries := make([]plistEntry, 0, count)
		for i := 0; i < count; i++ {
			kRefRaw := readBigUint(p.data[next+i*p.refSize : next+(i+1)*p.refSize])
			vRefRaw := readBigUint(p.data[valStart+i*p.refSize : valStart+(i+1)*p.refSize])
			if kRefRaw >= uint64(len(p.offsets)) || vRefRaw >= uint64(len(p.offsets)) {
				return nil, fmt.Errorf("bplist00 dict ref out of range")
			}
			kVal, err := p.decodeObject(int(kRefRaw), depth+1)
			if err != nil {
				return nil, err
			}
			ks, ok := kVal.(string)
			if !ok {
				return nil, fmt.Errorf("non-string bplist00 dict key")
			}
			vVal, err := p.decodeObject(int(vRefRaw), depth+1)
			if err != nil {
				return nil, err
			}
			entries = append(entries, plistEntry{key: ks, val: vVal})
		}
		out = plistDict{entries: entries}
	default:
		return nil, fmt.Errorf("unsupported bplist00 marker %#x", marker)
	}
	p.cache[idx] = out
	p.vis[idx] = 2
	return out, nil
}

type keyedConverter struct {
	raw      []any
	mapped   map[int]int
	arrCache map[plistSliceKey]int
	objects  []Object
	active   map[int]bool
	depth    int
}

func decodeKeyedArchive(data []byte) (*Archive, error) {
	topAny, err := parseBPlist(data)
	if err != nil {
		return nil, err
	}
	topDict, ok := topAny.(plistDict)
	if !ok {
		return nil, fmt.Errorf("NSKeyedArchiver top object is not a dictionary")
	}
	archiver, _ := topDict.get("$archiver")
	if name, _ := archiver.(string); name != "NSKeyedArchiver" {
		return nil, fmt.Errorf("unsupported keyed archiver %v", archiver)
	}
	objsAny, ok := topDict.get("$objects")
	if !ok {
		return nil, fmt.Errorf("missing NSKeyedArchiver $objects")
	}
	rawObjs, ok := objsAny.([]any)
	if !ok || len(rawObjs) < 2 {
		return nil, fmt.Errorf("empty NSKeyedArchiver $objects")
	}
	topMapAny, ok := topDict.get("$top")
	if !ok {
		return nil, fmt.Errorf("missing NSKeyedArchiver $top")
	}
	rootDict, ok := topMapAny.(plistDict)
	if !ok {
		return nil, fmt.Errorf("NSKeyedArchiver $top is not a dictionary")
	}

	c := &keyedConverter{
		raw:      rawObjs,
		mapped:   make(map[int]int, len(rawObjs)),
		arrCache: make(map[plistSliceKey]int),
		objects:  make([]Object, 1, len(rawObjs)),
		active:   make(map[int]bool),
	}

	if rootUIDAny, hasRoot := rootDict.get("root"); hasRoot {
		uid, ok := rootUIDAny.(plistUID)
		if !ok || uid == 0 || uint64(uid) >= uint64(len(rawObjs)) {
			return nil, fmt.Errorf("invalid NSKeyedArchiver root UID")
		}
		c.mapped[int(uid)] = 0
		obj, err := c.buildObject(int(uid), rawObjs[int(uid)])
		if err != nil {
			return nil, err
		}
		c.objects[0] = obj
	} else {
		obj, err := c.buildDictObject("NSObject", rootDict)
		if err != nil {
			return nil, err
		}
		c.objects[0] = obj
	}
	return &Archive{Objects: c.objects}, nil
}

func (c *keyedConverter) resolveUID(uid plistUID) (int, bool, error) {
	if uid == 0 {
		return 0, false, nil
	}
	if uint64(uid) >= uint64(len(c.raw)) {
		return 0, false, fmt.Errorf("NSKeyedArchiver UID %d out of range", uid)
	}
	u := int(uid)
	if c.raw[u] == "$null" || c.raw[u] == nil {
		return 0, false, nil
	}
	if idx, ok := c.mapped[u]; ok {
		return idx, true, nil
	}
	if len(c.objects) >= maxKeyedObjects {
		return 0, false, fmt.Errorf("NSKeyedArchiver object count exceeds limit %d", maxKeyedObjects)
	}
	idx := len(c.objects)
	c.mapped[u] = idx
	c.objects = append(c.objects, Object{})
	obj, err := c.buildObject(u, c.raw[u])
	if err != nil {
		return 0, false, err
	}
	c.objects[idx] = obj
	return idx, true, nil
}

func (c *keyedConverter) appendObject(obj Object) (int, error) {
	if len(c.objects) >= maxKeyedObjects {
		return 0, fmt.Errorf("NSKeyedArchiver object count exceeds limit %d", maxKeyedObjects)
	}
	idx := len(c.objects)
	c.objects = append(c.objects, obj)
	return idx, nil
}

func (c *keyedConverter) convertArrayObject(items []any) (int, error) {
	if len(items) > 0 {
		key := plistSliceKey{ptr: unsafe.SliceData(items), n: len(items)}
		if idx, ok := c.arrCache[key]; ok {
			return idx, nil
		}
		if c.depth >= maxBPlistDepth {
			return 0, fmt.Errorf("NSKeyedArchiver array nesting exceeds depth limit %d", maxBPlistDepth)
		}
		idx, err := c.appendObject(Object{Class: "NSArray"})
		if err != nil {
			return 0, err
		}
		c.arrCache[key] = idx
		c.depth++
		vals, err := c.arrayItemRefs(items)
		c.depth--
		if err != nil {
			return 0, err
		}
		c.objects[idx] = Object{Class: "NSArray", Values: vals}
		return idx, nil
	}
	return c.appendObject(Object{Class: "NSArray"})
}

func (c *keyedConverter) className(d plistDict) (string, []string) {
	clsRef, ok := d.get("$class")
	if !ok {
		return "NSObject", nil
	}
	uid, ok := clsRef.(plistUID)
	if !ok || int(uid) <= 0 || int(uid) >= len(c.raw) {
		return "NSObject", nil
	}
	cd, ok := c.raw[int(uid)].(plistDict)
	if !ok {
		return "NSObject", nil
	}
	name, _ := cd.get("$classname")
	clsName, _ := name.(string)
	var hierarchy []string
	if listAny, ok := cd.get("$classes"); ok {
		if list, ok := listAny.([]any); ok {
			for _, item := range list {
				if s, ok := item.(string); ok {
					hierarchy = append(hierarchy, s)
				}
			}
		}
	}
	if clsName == "" && len(hierarchy) > 0 {
		clsName = hierarchy[0]
	}
	if clsName == "" {
		clsName = "NSObject"
	}
	return clsName, hierarchy
}

func normalizeKeyedCollectionClass(clsName string, hierarchy []string) string {
	switch clsName {
	case "NSMutableSet":
		return "NSSet"
	case "NSArray", "NSMutableArray", "NSSet", "NSDictionary", "NSMutableDictionary", "NSString", "NSMutableString", "NSData", "NSMutableData":
		return clsName
	}
	for _, h := range hierarchy {
		switch h {
		case "NSMutableArray", "NSArray":
			return h
		case "NSMutableDictionary", "NSDictionary":
			return h
		case "NSMutableSet", "NSSet":
			return "NSSet"
		case "NSMutableString", "NSString":
			return h
		case "NSMutableData", "NSData":
			return h
		}
	}
	return clsName
}

func (c *keyedConverter) buildObject(uid int, raw any) (Object, error) {
	if c.depth >= maxBPlistDepth {
		return Object{}, fmt.Errorf("NSKeyedArchiver nesting exceeds depth limit %d", maxBPlistDepth)
	}
	if c.active[uid] {
		return Object{}, fmt.Errorf("NSKeyedArchiver cycle at UID %d", uid)
	}
	c.active[uid] = true
	c.depth++
	defer func() {
		c.depth--
		delete(c.active, uid)
	}()

	switch v := raw.(type) {
	case string:
		return Object{
			Class:  "NSString",
			Values: []Value{{Key: "NS.bytes", Kind: Data, Data: []byte(v)}},
		}, nil
	case []byte:
		return Object{
			Class:  "NSData",
			Values: []Value{{Key: "NS.bytes", Kind: Data, Data: v}},
		}, nil
	case bool:
		kind := False
		if v {
			kind = True
		}
		return Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.boolval", Kind: kind}},
		}, nil
	case int64:
		return Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.intval", Kind: Int64, bits: uint64(v)}},
		}, nil
	case float32:
		return Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.dblval", Kind: Float, bits: uint64(math.Float32bits(v))}},
		}, nil
	case float64:
		return Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.dblval", Kind: Double, bits: math.Float64bits(v)}},
		}, nil
	case plistDict:
		clsName, hierarchy := c.className(v)
		clsName = normalizeKeyedCollectionClass(clsName, hierarchy)
		return c.buildDictObject(clsName, v)
	default:
		return Object{}, fmt.Errorf("unsupported NSKeyedArchiver object %T", raw)
	}
}

func (c *keyedConverter) arrayItemRefs(items []any) ([]Value, error) {
	vals := make([]Value, 0, len(items))
	for _, it := range items {
		refIdx, ok, err := c.anyToObjectRef(it)
		if err != nil {
			return nil, err
		}
		if ok {
			vals = append(vals, Value{Key: "UINibEncoderEmptyKey", Kind: Reference, bits: uint64(refIdx)})
		}
	}
	return vals, nil
}

func (c *keyedConverter) anyToObjectRef(val any) (int, bool, error) {
	switch x := val.(type) {
	case nil:
		return 0, false, nil
	case plistUID:
		return c.resolveUID(x)
	case string:
		idx, err := c.appendObject(Object{
			Class:  "NSString",
			Values: []Value{{Key: "NS.bytes", Kind: Data, Data: []byte(x)}},
		})
		return idx, err == nil, err
	case []byte:
		idx, err := c.appendObject(Object{
			Class:  "NSData",
			Values: []Value{{Key: "NS.bytes", Kind: Data, Data: x}},
		})
		return idx, err == nil, err
	case bool:
		kind := False
		if x {
			kind = True
		}
		idx, err := c.appendObject(Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.boolval", Kind: kind}},
		})
		return idx, err == nil, err
	case int64:
		idx, err := c.appendObject(Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.intval", Kind: Int64, bits: uint64(x)}},
		})
		return idx, err == nil, err
	case float32:
		idx, err := c.appendObject(Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.dblval", Kind: Float, bits: uint64(math.Float32bits(x))}},
		})
		return idx, err == nil, err
	case float64:
		idx, err := c.appendObject(Object{
			Class:  "NSNumber",
			Values: []Value{{Key: "NS.dblval", Kind: Double, bits: math.Float64bits(x)}},
		})
		return idx, err == nil, err
	case []any:
		idx, err := c.convertArrayObject(x)
		return idx, err == nil, err
	default:
		return 0, false, nil
	}
}

func (c *keyedConverter) stringFromAny(val any) (string, bool) {
	switch x := val.(type) {
	case string:
		return x, true
	case []byte:
		return string(x), true
	case plistUID:
		u := int(x)
		if u > 0 && u < len(c.raw) {
			switch target := c.raw[u].(type) {
			case string:
				return target, true
			case plistDict:
				if s, ok := target.get("NS.string"); ok {
					if str, ok := s.(string); ok {
						return str, true
					}
				}
				if b, ok := target.get("NS.bytes"); ok {
					if bs, ok := b.([]byte); ok {
						return string(bs), true
					}
				}
			}
		}
	}
	return "", false
}

// parseNSGeometryString parses "{x, y}" or "{{x, y}, {w, h}}" into packed
// NIBArchive geometry bytes (marker 7 + little-endian float64s).
func parseNSGeometryString(s string) ([]byte, bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return nil, false
	}
	cleaned := strings.NewReplacer("{", " ", "}", " ", ",", " ").Replace(trimmed)
	fields := strings.Fields(cleaned)
	if len(fields) != 2 && len(fields) != 4 {
		return nil, false
	}
	out := make([]byte, 1+len(fields)*8)
	out[0] = 7
	for i, f := range fields {
		num, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
			return nil, false
		}
		binary.LittleEndian.PutUint64(out[1+i*8:], math.Float64bits(num))
	}
	return out, true
}

func (c *keyedConverter) geometryBytes(val any) ([]byte, bool) {
	switch x := val.(type) {
	case []byte:
		if len(x) == 1+2*4 || len(x) == 1+4*4 || len(x) == 1+2*8 || len(x) == 1+4*8 {
			if x[0] == 6 || x[0] == 7 {
				return x, true
			}
		}
		return parseNSGeometryString(string(x))
	case string:
		return parseNSGeometryString(x)
	case plistUID:
		u := int(x)
		if u > 0 && u < len(c.raw) {
			switch target := c.raw[u].(type) {
			case string:
				return parseNSGeometryString(target)
			case plistDict:
				for _, gk := range []string{"NS.rectval", "NS.pointval", "NS.sizeval"} {
					if gv, ok := target.get(gk); ok {
						if str, ok := c.stringFromAny(gv); ok {
							if packed, ok := parseNSGeometryString(str); ok {
								return packed, true
							}
						}
					}
				}
			}
		}
	}
	return nil, false
}

func (c *keyedConverter) buildDictObject(clsName string, d plistDict) (Object, error) {
	switch clsName {
	case "NSString", "NSMutableString":
		if bAny, ok := d.get("NS.bytes"); ok {
			if b, ok := bAny.([]byte); ok {
				return Object{Class: clsName, Values: []Value{{Key: "NS.bytes", Kind: Data, Data: b}}}, nil
			}
		}
		if sAny, ok := d.get("NS.string"); ok {
			if s, ok := c.stringFromAny(sAny); ok {
				return Object{Class: clsName, Values: []Value{{Key: "NS.bytes", Kind: Data, Data: []byte(s)}}}, nil
			}
		}
	case "NSData", "NSMutableData":
		if bAny, ok := d.get("NS.bytes"); ok {
			if b, ok := bAny.([]byte); ok {
				return Object{Class: clsName, Values: []Value{{Key: "NS.bytes", Kind: Data, Data: b}}}, nil
			}
		}
		if dAny, ok := d.get("NS.data"); ok {
			if b, ok := dAny.([]byte); ok {
				return Object{Class: clsName, Values: []Value{{Key: "NS.bytes", Kind: Data, Data: b}}}, nil
			}
		}
	case "NSArray", "NSMutableArray", "NSSet":
		if objsAny, ok := d.get("NS.objects"); ok {
			if list, ok := objsAny.([]any); ok {
				vals, err := c.arrayItemRefs(list)
				if err != nil {
					return Object{}, err
				}
				return Object{Class: clsName, Values: vals}, nil
			}
		}
		var indexed []any
		for i := 0; ; i++ {
			v, ok := d.get(fmt.Sprintf("NS.object.%d", i))
			if !ok {
				break
			}
			indexed = append(indexed, v)
		}
		vals, err := c.arrayItemRefs(indexed)
		if err != nil {
			return Object{}, err
		}
		return Object{Class: clsName, Values: vals}, nil
	case "NSDictionary", "NSMutableDictionary":
		keysAny, hasKeys := d.get("NS.keys")
		objsAny, hasObjs := d.get("NS.objects")
		if hasKeys && hasObjs {
			ks, ok1 := keysAny.([]any)
			vs, ok2 := objsAny.([]any)
			if ok1 && ok2 {
				n := min(len(ks), len(vs))
				vals := make([]Value, 0, n*2)
				for i := 0; i < n; i++ {
					kIdx, okK, err := c.anyToObjectRef(ks[i])
					if err != nil {
						return Object{}, err
					}
					vIdx, okV, err := c.anyToObjectRef(vs[i])
					if err != nil {
						return Object{}, err
					}
					if okK && okV {
						vals = append(vals,
							Value{Key: "UINibEncoderEmptyKey", Kind: Reference, bits: uint64(kIdx)},
							Value{Key: "UINibEncoderEmptyKey", Kind: Reference, bits: uint64(vIdx)},
						)
					}
				}
				return Object{Class: clsName, Values: vals}, nil
			}
		}
	}

	values := make([]Value, 0, len(d.entries))
	if clsName == "UIColor" {
		if _, hasRed := d.get("UIRed"); !hasRed {
			if rgbAny, ok := d.get("NSRGB"); ok {
				if rgbStr, ok := c.stringFromAny(rgbAny); ok {
					rgbStr = strings.TrimRight(rgbStr, "\x00")
					parts := strings.Fields(rgbStr)
					names := []string{"UIRed", "UIGreen", "UIBlue", "UIAlpha"}
					for i := 0; i < len(parts) && i < len(names); i++ {
						if f, err := strconv.ParseFloat(parts[i], 64); err == nil {
							values = append(values, Value{Key: names[i], Kind: Double, bits: math.Float64bits(f)})
						}
					}
				}
			}
		}
	}

	for _, entry := range d.entries {
		if entry.key == "$class" {
			continue
		}
		if packed, ok := c.geometryBytes(entry.val); ok {
			values = append(values, Value{Key: entry.key, Kind: Data, Data: packed})
			continue
		}
		v, err := c.encodeValue(entry.key, entry.val)
		if err != nil {
			return Object{}, err
		}
		values = append(values, v)
	}
	return Object{Class: clsName, Values: values}, nil
}

func (c *keyedConverter) encodeValue(key string, raw any) (Value, error) {
	switch x := raw.(type) {
	case nil:
		return Value{Key: key, Kind: Nil}, nil
	case bool:
		if x {
			return Value{Key: key, Kind: True}, nil
		}
		return Value{Key: key, Kind: False}, nil
	case int64:
		return Value{Key: key, Kind: Int64, bits: uint64(x)}, nil
	case float32:
		return Value{Key: key, Kind: Float, bits: uint64(math.Float32bits(x))}, nil
	case float64:
		return Value{Key: key, Kind: Double, bits: math.Float64bits(x)}, nil
	case []byte:
		return Value{Key: key, Kind: Data, Data: x}, nil
	case string:
		idx, err := c.appendObject(Object{
			Class:  "NSString",
			Values: []Value{{Key: "NS.bytes", Kind: Data, Data: []byte(x)}},
		})
		if err != nil {
			return Value{}, err
		}
		return Value{Key: key, Kind: Reference, bits: uint64(idx)}, nil
	case []any:
		idx, err := c.convertArrayObject(x)
		if err != nil {
			return Value{}, err
		}
		return Value{Key: key, Kind: Reference, bits: uint64(idx)}, nil
	case plistUID:
		if x > 0 && uint64(x) < uint64(len(c.raw)) {
			u := int(x)
			switch prim := c.raw[u].(type) {
			case bool:
				if prim {
					return Value{Key: key, Kind: True}, nil
				}
				return Value{Key: key, Kind: False}, nil
			case int64:
				return Value{Key: key, Kind: Int64, bits: uint64(prim)}, nil
			case float32:
				return Value{Key: key, Kind: Float, bits: uint64(math.Float32bits(prim))}, nil
			case float64:
				return Value{Key: key, Kind: Double, bits: math.Float64bits(prim)}, nil
			}
		}
		idx, ok, err := c.resolveUID(x)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return Value{Key: key, Kind: Nil}, nil
		}
		return Value{Key: key, Kind: Reference, bits: uint64(idx)}, nil
	default:
		return Value{Key: key, Kind: Nil}, nil
	}
}
