package harmony

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/preferences"
)

// RestorePreferences supplies the installation snapshot before guest startup.
func (rt *Runtime) RestorePreferences(data preferences.Snapshot) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.invalidateArkSnapshot()
	rt.savedProperties = maps.Clone(data["persistent"])
	rt.restoreArkPreferences(data)
}

func (ctx *pandaExecCtx) persistentStorage(method string, args []pandaVal) pandaVal {
	if ctx.rt == nil || len(args) == 0 || args[0].kind != pvStr {
		ctx.unsupported = "invalid PersistentStorage." + method
		return pandaVal{}
	}
	rt, key := ctx.rt, args[0].s
	store := rt.propertyStore("")
	link, exists := store[key]
	switch method {
	case "persistProp":
		if len(args) < 2 || args[1].kind == pvUndef || args[1].kind == pvNull {
			ctx.unsupported = "invalid persistProp default"
			break
		}
		if link.props["__persistent"].kind == pvStr {
			break
		}
		if !exists {
			value := args[1]
			if raw, ok := rt.savedProperties[key]; ok {
				if saved, ok := decodePersistentValue(raw); ok {
					value = saved
				}
			}
			link = pandaVal{kind: pvObj, s: "property", props: map[string]pandaVal{"__value": value}}
			store[key] = link
		}
		link.props["__persistent"] = args[0]
		ctx.persistValue(link, link.props["__value"])
	case "deleteProp":
		if link.props["__persistent"].kind == pvStr {
			delete(link.props, "__persistent")
			delete(rt.savedProperties, key)
			rt.SavePreferences.Set("persistent", key, nil)
		}
	default:
		ctx.unsupported = "unsupported PersistentStorage." + method
	}
	return pandaVal{}
}

const maxPersistentBytes = 1 << 20

func (ctx *pandaExecCtx) persistValue(link, value pandaVal) bool {
	key := link.props["__persistent"]
	if key.kind != pvStr || ctx.rt == nil {
		return true
	}
	remaining := maxPersistentBytes
	v, ok := persistentJSON(value, &remaining, 0)
	b, err := json.Marshal(v)
	if !ok || err != nil || len(b) > maxPersistentBytes {
		ctx.unsupported = "invalid or oversized persistent property value"
		return false
	}
	rt := ctx.rt
	raw := string(b)
	if rt.savedProperties == nil {
		rt.savedProperties = make(map[string]string)
	}
	if rt.savedProperties[key.s] != raw {
		rt.savedProperties[key.s] = raw
		rt.SavePreferences.Set("persistent", key.s, &raw)
	}
	return true
}

func persistentJSON(v pandaVal, remaining *int, depth int) (any, bool) {
	*remaining -= 16 + len(v.s)
	if depth > 32 || *remaining < 0 {
		return nil, false
	}
	switch v.kind {
	case pvStr:
		return v.s, true
	case pvBool:
		return v.truthy(), true
	case pvInt, pvFloat:
		return json.Number(v.asString()), true
	case pvNull:
		return nil, true
	case pvObj:
		switch v.s {
		case "array":
			length := v.props["length"].i
			if length < 0 || length > 8192 {
				return nil, false
			}
			out := make([]any, length)
			for i := range out {
				item := v.props[strconv.Itoa(i)]
				if item.kind == pvUndef {
					continue
				}
				elem, ok := persistentJSON(item, remaining, depth+1)
				if !ok {
					return nil, false
				}
				out[i] = elem
			}
			return out, true
		case "":
			out := make(map[string]any)
			for key, item := range v.props {
				*remaining -= len(key)
				if *remaining < 0 {
					return nil, false
				}
				if item.kind == pvUndef {
					continue
				}
				elem, ok := persistentJSON(item, remaining, depth+1)
				if !ok {
					return nil, false
				}
				out[key] = elem
			}
			return out, true
		}
	}
	return nil, false
}

func decodePersistentValue(raw string) (pandaVal, bool) {
	return decodeStoredValue(raw, maxPersistentBytes)
}

func decodeStoredValue(raw string, limit int) (pandaVal, bool) {
	if len(raw) > limit || !json.Valid([]byte(raw)) {
		return pandaVal{}, false
	}
	var data any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if d.Decode(&data) != nil {
		return pandaVal{}, false
	}
	return readPersistentJSON(data, &limit, 0)
}

func readPersistentJSON(data any, remaining *int, depth int) (pandaVal, bool) {
	*remaining -= 16
	if depth > 32 || *remaining < 0 {
		return pandaVal{}, false
	}
	switch v := data.(type) {
	case string:
		*remaining -= len(v)
		return pandaVal{kind: pvStr, s: v}, *remaining >= 0
	case bool:
		return pandaBool(v), true
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return pandaVal{kind: pvInt, i: i}, true
		}
		f, err := v.Float64()
		return pandaFloat(f), err == nil
	case map[string]any:
		result := pandaVal{kind: pvObj, props: make(map[string]pandaVal)}
		for key, elem := range v {
			*remaining -= len(key)
			if item, ok := readPersistentJSON(elem, remaining, depth+1); ok {
				result.props[key] = item
			} else {
				return pandaVal{}, false
			}
		}
		return result, true
	case []any:
		if len(v) > 8192 {
			return pandaVal{}, false
		}
		result := emptyArray()
		for i, elem := range v {
			if item, ok := readPersistentJSON(elem, remaining, depth+1); ok {
				result.storeIndex(i, item)
			} else {
				return pandaVal{}, false
			}
		}
		return result, true
	case nil:
		return pandaVal{kind: pvNull}, true
	}
	return pandaVal{}, false
}
