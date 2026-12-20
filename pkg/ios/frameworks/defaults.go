package frameworks

import (
	"encoding/json"
	"math"
	"time"

	"github.com/felix021/wasmany/pkg/preferences"
)

// Preserve property list types, including integer precision and nested data.
// Guest pointers are only meaningful in the runtime that allocated them.
type defaultValue struct {
	Kind    string                  `json:"t"`
	String  string                  `json:"s,omitempty"`
	Integer int64                   `json:"n,omitempty"`
	Data    []byte                  `json:"d,omitempty"`
	Items   []defaultValue          `json:"a,omitempty"`
	Fields  map[string]defaultValue `json:"m,omitempty"`
}

func (e *Env) encodeDefault(ptr uint64, depth int) (defaultValue, bool) {
	rt := e.RT
	if ptr == 0 || depth > 64 {
		return defaultValue{}, false
	}
	if rt.IsKindOfClass(ptr, rt.NSStringClass) {
		return defaultValue{Kind: "string", String: rt.GoString(ptr)}, true
	}
	if n, ok := e.ReadNSNumber(ptr); ok {
		if n.IsBool {
			return defaultValue{Kind: "bool", Integer: n.IntVal}, true
		}
		if n.IsFloat {
			return defaultValue{Kind: "double", Integer: int64(math.Float64bits(n.FltVal))}, true
		}
		return defaultValue{Kind: "integer", Integer: n.IntVal}, true
	}
	if rt.IsKindOfClass(ptr, rt.NSDataClass) {
		return defaultValue{Kind: "data", Data: e.ReadNSData(ptr)}, true
	}
	if rt.IsKindOfClass(ptr, rt.NSArrayClass) {
		items := e.ReadNSArray(ptr)
		out := defaultValue{Kind: "array", Items: make([]defaultValue, len(items))}
		for i, item := range items {
			val, ok := e.encodeDefault(item, depth+1)
			if !ok {
				return defaultValue{}, false
			}
			out.Items[i] = val
		}
		return out, true
	}
	if obj := rt.GetHostObj(ptr); obj != nil {
		switch x := obj.Data.(type) {
		case time.Time:
			return defaultValue{Kind: "date", String: x.Format(time.RFC3339Nano)}, true
		case *nsDictData:
			out := defaultValue{Kind: "dict", Fields: make(map[string]defaultValue, len(x.Keys))}
			for _, key := range x.Keys {
				val, ok := e.encodeDefault(x.Vals[key], depth+1)
				if !ok {
					return defaultValue{}, false
				}
				out.Fields[key] = val
			}
			return out, true
		}
	}
	return defaultValue{}, false
}

func (e *Env) decodeDefault(v defaultValue, depth int) uint64 {
	if depth > 64 {
		return 0
	}
	switch v.Kind {
	case "bool":
		return e.MakeNSNumberBool(v.Integer != 0)
	case "integer":
		return e.MakeNSNumberInt(v.Integer)
	case "double":
		return e.MakeNSNumberFloat(math.Float64frombits(uint64(v.Integer)))
	case "string":
		return e.RT.MakeNSString(v.String)
	case "data":
		return e.MakeNSData(v.Data)
	case "date":
		if t, err := time.Parse(time.RFC3339Nano, v.String); err == nil {
			return e.RT.AllocHostObj("NSDate", t)
		}
	case "array":
		items := make([]uint64, len(v.Items))
		for i, item := range v.Items {
			items[i] = e.decodeDefault(item, depth+1)
			if items[i] == 0 {
				return 0
			}
		}
		return e.MakeNSArray(items)
	case "dict":
		d := newNSDictData()
		for key, val := range v.Fields {
			ptr := e.decodeDefault(val, depth+1)
			if ptr == 0 {
				return 0
			}
			d.Set(key, e.RT.MakeNSString(key), ptr)
		}
		return e.RT.AllocHostObj("NSDictionary", d)
	}
	return 0
}

func (e *Env) RestorePreferences(data preferences.Snapshot) {
	for key, s := range data["standard"] {
		var val defaultValue
		if json.Unmarshal([]byte(s), &val) == nil {
			if ptr := e.decodeDefault(val, 0); ptr != 0 {
				e.UserDefaults[key] = ptr
			}
		}
	}
}

func (e *Env) setDefault(key string, ptr uint64) {
	if ptr == 0 {
		delete(e.UserDefaults, key)
		e.SavePreferences.Set("standard", key, nil)
		return
	}
	e.UserDefaults[key] = ptr
	if e.SavePreferences == nil {
		return
	}
	val, ok := e.encodeDefault(ptr, 0)
	if !ok {
		e.EmitLog("[defaults] unsupported property list value")
		return
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return
	}
	s := string(raw)
	e.SavePreferences.Set("standard", key, &s)
}

func (e *Env) defaultObject(key string) uint64 {
	if value, ok := e.UserDefaults[key].(uint64); ok {
		return value
	}
	return e.registeredDefaults[key]
}
