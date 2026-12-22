package harmony

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// Imported functions must have an implementation before any guest code runs.
var napiCalls = map[string]bool{
	"napi_open_handle_scope":            true,
	"napi_close_handle_scope":           true,
	"napi_open_escapable_handle_scope":  true,
	"napi_close_escapable_handle_scope": true,
	"napi_escape_handle":                true,
	"napi_get_last_error_info":          true,
	"napi_is_exception_pending":         true,
	"napi_get_and_clear_last_exception": true,
	"napi_throw":                        true,
	"napi_throw_range_error":            true,

	"napi_call_function": true, "napi_create_reference": true, "napi_get_reference_value": true, "napi_delete_reference": true,
	"napi_reference_ref": true, "napi_reference_unref": true,
	"napi_module_register": true, "napi_define_properties": true, "napi_create_function": true, "napi_get_cb_info": true,
	"napi_get_undefined": true, "napi_get_null": true, "napi_typeof": true, "napi_get_boolean": true, "napi_get_value_bool": true,
	"napi_create_int32": true, "napi_create_int64": true, "napi_create_uint32": true, "napi_create_double": true,
	"napi_get_value_int32": true, "napi_get_value_int64": true, "napi_get_value_uint32": true, "napi_get_value_double": true,
	"napi_create_string_utf8": true, "napi_get_value_string_utf8": true, "napi_unwrap": true,
	"napi_create_object": true, "napi_set_named_property": true, "napi_get_named_property": true, "napi_has_named_property": true,
	"napi_create_array": true, "napi_create_array_with_length": true, "napi_get_array_length": true, "napi_is_array": true,
	"napi_get_element": true, "napi_set_element": true, "napi_throw_error": true, "napi_throw_type_error": true,
	"napi_create_arraybuffer": true, "napi_get_arraybuffer_info": true, "napi_is_arraybuffer": true,
	"napi_create_typedarray": true, "napi_get_typedarray_info": true, "napi_is_typedarray": true,
	"napi_create_dataview": true, "napi_get_dataview_info": true, "napi_is_dataview": true,
	"napi_create_bigint_int64": true, "napi_create_bigint_uint64": true, "napi_create_bigint_words": true,
	"napi_get_value_bigint_int64": true, "napi_get_value_bigint_uint64": true, "napi_get_value_bigint_words": true,
}

func (m *nativeModule) text(addr, n uint64) (string, bool) {
	const maxText = 1 << 20
	if addr == 0 {
		return "", false
	}
	if n == math.MaxUint64 {
		_, regions := m.cpu.Mem.SnapshotRegions()
		for _, r := range regions {
			off := addr - r.Start
			if off >= uint64(len(r.Data)) {
				continue
			}
			b := r.Data[off:min(uint64(len(r.Data)), off+maxText+1)]
			end := bytes.IndexByte(b, 0)
			if end < 0 {
				m.work += uint64(len(b))
				return "", false
			}
			n = uint64(end)
			break
		}
	}
	if n > maxText {
		return "", false
	}
	b, ok := m.cpu.Mem.Slice(addr, n)
	m.work += n
	return string(b), ok
}

func (m *nativeModule) function(pc, data uint64) pandaVal {
	return (pandaVal{kind: pvNative, s: m.name, i: int64(pc), props: map[string]pandaVal{"data": {kind: pvInt, i: int64(data)}}}).withNapiRefIdentity()
}

func (m *nativeModule) napi(name string, c *arm64.CPU) (uint64, error) {
	x := &c.X
	mem := c.Mem
	put := func(addr uint64, v pandaVal) (uint64, error) {
		if _, ok := mem.WritableSlice(addr, 8); !ok {
			return 1, nil
		}
		mem.Write64(addr, m.handle(v))
		return 0, nil
	}
	v, valid := m.value(x[1])
	switch name {
	case "napi_create_arraybuffer", "napi_get_arraybuffer_info", "napi_is_arraybuffer",
		"napi_create_typedarray", "napi_get_typedarray_info", "napi_is_typedarray",
		"napi_create_dataview", "napi_get_dataview_info", "napi_is_dataview":
		return m.napiBuffer(name, c, v, valid), nil
	case "napi_create_bigint_int64", "napi_create_bigint_uint64", "napi_create_bigint_words",
		"napi_get_value_bigint_int64", "napi_get_value_bigint_uint64", "napi_get_value_bigint_words":
		return m.napiBigInt(name, c, v, valid), nil
	case "napi_module_register":
		if _, ok := mem.Slice(x[0], 32); !ok || m.init != 0 || mem.Read32(x[0]) != 1 {
			return 1, fmt.Errorf("invalid module descriptor")
		}
		m.init = mem.Read64(x[0] + 16)
		return 0, nil
	case "napi_define_properties":
		if !valid || v.kind != pvObj || v.props == nil || x[2] > 256 {
			return 1, nil
		}
		if _, ok := mem.Slice(x[3], 64*x[2]); !ok {
			return 1, nil
		}
		for i := uint64(0); i < x[2]; i++ {
			p := x[3] + 64*i
			key, ok := m.text(mem.Read64(p), math.MaxUint64)
			if mem.Read64(p) == 0 {
				str, found := m.value(mem.Read64(p + 8))
				key, ok = str.s, found && str.kind == pvStr
			}
			if !ok {
				return 1, fmt.Errorf("invalid descriptor name")
			}
			if mem.Read64(p+24) != 0 || mem.Read64(p+32) != 0 {
				return 1, fmt.Errorf("native accessors unavailable")
			}
			if pc := mem.Read64(p + 16); pc != 0 {
				if !m.image.callable(pc) {
					return 1, fmt.Errorf("invalid method address")
				}
				v.props[key] = m.function(pc, mem.Read64(p+56))
			} else {
				value, found := m.value(mem.Read64(p + 40))
				if !found {
					return 1, fmt.Errorf("invalid property handle")
				}
				v.props[key] = value
			}
		}
		return 0, nil
	case "napi_create_function":
		if !m.image.callable(x[3]) {
			return 1, nil
		}
		return put(x[5], m.function(x[3], x[4]))
	case "napi_get_cb_info":
		if x[1] != napiInfo {
			return 1, nil
		}
		if x[2] != 0 {
			n := mem.Read64(x[2])
			if x[3] != 0 {
				if n > 1024 {
					return 1, nil
				}
				for i := uint64(0); i < n; i++ {
					var item pandaVal
					if i < uint64(len(m.args)) {
						item = m.args[i]
					}
					if status, _ := put(x[3]+8*i, item); status != 0 {
						return status, nil
					}
				}
			}
			mem.Write64(x[2], uint64(len(m.args)))
		} else if x[3] != 0 {
			return 1, nil
		}
		if x[4] != 0 {
			if status, _ := put(x[4], m.recv); status != 0 {
				return status, nil
			}
		}
		if x[5] != 0 {
			mem.Write64(x[5], m.data)
		}
		return 0, nil
	case "napi_call_function":
		if m.pending != nil {
			return 10, nil
		}
		fn, ok := m.value(x[2])
		if !valid || !ok || x[3] > 256 || m.ctx == nil {
			return 1, nil
		}
		if fn.kind != pvFunc && fn.kind != pvNative && fn.kind != pvBuiltin {
			return 5, nil
		}
		if x[3] > 0 {
			if _, ok := mem.Slice(x[4], x[3]*8); !ok {
				return 1, nil
			}
		}
		args := make([]pandaVal, x[3])
		for i := range args {
			args[i], ok = m.value(mem.Read64(x[4] + 8*uint64(i)))
			if !ok {
				return 1, nil
			}
		}
		result := m.ctx.dispatchArkCall(fn, v, args, m.depth+1)
		if m.ctx.unsupported != "" {
			return 1, fmt.Errorf("callback failed: %s", m.ctx.unsupported)
		}
		if x[5] == 0 {
			return 0, nil
		}
		return put(x[5], result)
	case "napi_create_reference", "napi_get_reference_value", "napi_delete_reference",
		"napi_reference_ref", "napi_reference_unref":
		return m.napiReference(name, c, v, valid), nil
	case "napi_get_undefined":
		return put(x[1], pandaVal{})
	case "napi_get_null":
		return put(x[1], pandaVal{kind: pvNull})
	case "napi_get_boolean":
		return put(x[2], pandaBool(byte(x[1]) != 0))
	case "napi_create_int32":
		return put(x[2], pandaVal{kind: pvInt, i: int64(int32(x[1]))})
	case "napi_create_uint32":
		return put(x[2], pandaVal{kind: pvInt, i: int64(uint32(x[1]))})
	case "napi_create_int64":
		return put(x[2], pandaFloat(float64(int64(x[1]))))
	case "napi_create_double":
		return put(x[1], pandaFloat(c.GetD(0)))
	case "napi_create_string_utf8":
		s, ok := m.text(x[1], x[2])
		if !ok {
			return 1, nil
		}
		return put(x[3], pandaVal{kind: pvStr, s: s})
	case "napi_create_object":
		return put(x[1], (pandaVal{kind: pvObj, props: map[string]pandaVal{}}).withNapiRefIdentity())
	case "napi_create_array":
		return put(x[1], emptyArray().withNapiRefIdentity())
	case "napi_create_array_with_length":
		if x[1] > math.MaxUint32 {
			return 1, nil
		}
		a := emptyArray()
		a.props["length"] = pandaVal{kind: pvInt, i: int64(x[1])}
		return put(x[2], a.withNapiRefIdentity())
	case "napi_open_handle_scope",
		"napi_close_handle_scope",
		"napi_open_escapable_handle_scope",
		"napi_close_escapable_handle_scope",
		"napi_escape_handle",
		"napi_get_last_error_info",
		"napi_is_exception_pending",
		"napi_get_and_clear_last_exception",
		"napi_throw",
		"napi_throw_range_error",
		"napi_throw_error",
		"napi_throw_type_error":
		return m.napiScopeCall(name, c), nil
	}
	if !valid {
		return 1, nil
	}
	switch name {
	case "napi_typeof":
		var t uint32
		switch v.kind {
		case pvUndef:
			t = 0
		case pvNull:
			t = 1
		case pvBool:
			t = 2
		case pvInt, pvFloat:
			t = 3
		case pvStr:
			t = 4
		case pvBigInt:
			t = 9
		case pvFunc, pvNative, pvBuiltin, pvClass:
			t = 7
		default:
			t = 6
		}
		mem.Write32(x[2], t)
	case "napi_get_value_bool":
		if v.kind != pvBool {
			return 7, nil
		}
		mem.Write8(x[2], byte(v.i))
	case "napi_get_value_double", "napi_get_value_int32", "napi_get_value_uint32", "napi_get_value_int64":
		if v.kind != pvInt && v.kind != pvFloat {
			return 6, nil
		}
		num, _ := v.asNumber()
		switch name {
		case "napi_get_value_double":
			mem.Write64(x[2], math.Float64bits(num))
		case "napi_get_value_int64":
			var i int64
			if !math.IsNaN(num) && !math.IsInf(num, 0) {
				if num >= math.MaxInt64 {
					i = math.MaxInt64
				} else if num <= math.MinInt64 {
					i = math.MinInt64
				} else {
					i = int64(num)
				}
			}
			mem.Write64(x[2], uint64(i))
		default:
			mem.Write32(x[2], uint32(int64(math.Mod(num, 1<<32))))
		}
	case "napi_get_value_string_utf8":
		if v.kind != pvStr {
			return 3, nil
		}
		n := uint64(len(v.s))
		if x[2] != 0 {
			if x[3] == 0 {
				n = 0
			} else {
				n = min(n, x[3]-1)
				for n > 0 && n < uint64(len(v.s)) && !utf8.RuneStart(v.s[n]) {
					n--
				}
				m.work += n
				if n > 1<<20 || !mem.WriteBytes(x[2], []byte(v.s[:n])) {
					return 1, nil
				}
				mem.Write8(x[2]+n, 0)
			}
		} else if x[4] == 0 {
			return 1, nil
		}
		if x[4] != 0 {
			mem.Write64(x[4], n)
		}
	case "napi_is_array":
		result := uint8(0)
		if v.kind == pvObj && v.s == "array" {
			result = 1
		}
		mem.Write8(x[2], result)
	case "napi_get_array_length":
		if v.kind != pvObj || v.s != "array" {
			return 8, nil
		}
		mem.Write32(x[2], uint32(v.props["length"].i))
	case "napi_get_element", "napi_set_element":
		if v.kind != pvObj || v.props == nil {
			return 2, nil
		}
		idx := uint32(x[2])
		if name == "napi_get_element" {
			if v.isTypedArray() {
				return put(x[3], v.loadTypedElement(int(idx)))
			}
			return put(x[3], v.props[strconv.FormatUint(uint64(idx), 10)])
		}
		item, ok := m.value(x[3])
		if !ok || !v.storeIndex(int(idx), item) {
			return 1, nil
		}
	case "napi_unwrap":
		if v.kind != pvNativeXComponent || v.s != m.name || m.xcomponents[uint64(v.i)] == nil {
			return 1, nil
		}
		if out, ok := mem.WritableSlice(x[2], 8); ok {
			binary.LittleEndian.PutUint64(out, uint64(v.i))
			return 0, nil
		}
		return 1, nil
	case "napi_get_named_property", "napi_set_named_property", "napi_has_named_property":
		if v.kind != pvObj || v.props == nil {
			return 2, nil
		}
		key, ok := m.text(x[2], math.MaxUint64)
		if !ok {
			return 1, nil
		}
		switch name {
		case "napi_get_named_property":
			return put(x[3], v.props[key])
		case "napi_set_named_property":
			item, ok := m.value(x[3])
			if !ok {
				return 1, nil
			}
			v.props[key] = item
		case "napi_has_named_property":
			_, exists := v.props[key]
			mem.Write8(x[3], byte(pandaBool(exists).i))
		}
	default:
		return 1, fmt.Errorf("unimplemented native operation")
	}
	return 0, nil
}
