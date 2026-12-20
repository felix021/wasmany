package harmony

import (
	"encoding/json"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/preferences"
)

const (
	arkPreferencesPrefix = "preferences:"
	maxPreferenceKey     = 1024
	maxPreferenceValue   = 16 << 20
	maxPreferenceBytes   = 64 << 20
	maxPreferenceFiles   = 64
	maxPreferenceEntries = 8192
)

type arkPreferenceStore struct {
	handle         pandaVal
	committed      map[string]string
	pending        map[string]string // an empty string denotes a deletion
	clear          bool
	entries        int
	committedBytes int
	pendingBytes   int
}

func validPreferenceName(v pandaVal) bool {
	return v.kind == pvStr && len(v.s) > 0 && len(v.s) <= 255 && !strings.ContainsAny(v.s, "/\x00") && utf8.ValidString(v.s)
}

func validPreferenceKey(v pandaVal) bool {
	return v.kind == pvStr && len(v.s) > 0 && len(v.s) <= maxPreferenceKey && utf8.ValidString(v.s)
}

func preferenceEntryBytes(key, raw string) int { return 32 + len(key) + len(raw) }

func (rt *Runtime) restoreArkPreferences(data preferences.Snapshot) {
	rt.preferenceStores, rt.preferenceBytes = nil, 0
	for scope, values := range data {
		name, ok := strings.CutPrefix(scope, arkPreferencesPrefix)
		if !ok || !validPreferenceName(pandaVal{kind: pvStr, s: name}) || len(rt.preferenceStores) >= maxPreferenceFiles {
			continue
		}
		store := rt.newPreferenceStore(name)
		for key, raw := range values {
			size := preferenceEntryBytes(key, raw)
			if len(store.committed) >= maxPreferenceEntries || rt.preferenceBytes+size > maxPreferenceBytes ||
				!validPreferenceKey(pandaVal{kind: pvStr, s: key}) {
				continue
			}
			if _, ok := decodePreferenceValue(raw); ok {
				store.committed[key] = raw
				store.committedBytes += size
				store.entries++
				rt.preferenceBytes += size
			}
		}
	}
}

func (rt *Runtime) newPreferenceStore(name string) *arkPreferenceStore {
	if rt.preferenceStores == nil {
		rt.preferenceStores = make(map[string]*arkPreferenceStore)
	}
	store := &arkPreferenceStore{
		handle:    pandaVal{kind: pvObj, s: "ArkPreferences", props: map[string]pandaVal{"name": {kind: pvStr, s: name}}},
		committed: make(map[string]string),
	}
	rt.preferenceStores[name] = store
	return store
}

func (ctx *pandaExecCtx) preferencesModule(method string, args []pandaVal) pandaVal {
	if method != "getPreferences" && method != "getPreferencesSync" {
		ctx.unsupported = "unsupported preferences." + method
		return pandaVal{}
	}
	sync := method == "getPreferencesSync"
	args, callback := arkCallback(args, sync)
	if ctx.rt == nil || len(args) != 2 || args[0].kind != pvObj || args[0].props == nil {
		return ctx.hostResult("preferences."+method, sync, callback, pandaVal{}, 401, "expected application context and store options")
	}
	name := args[1]
	if options := args[1]; options.kind == pvObj {
		name = options.props["name"]
		if group := options.props["dataGroupId"]; group.kind > pvNull && (group.kind != pvStr || group.s != "") {
			return ctx.hostResult("preferences."+method, sync, callback, pandaVal{}, 15501002, "application group preferences are unsupported")
		}
		if storage := options.props["storageType"]; storage.kind > pvNull && (storage.kind != pvInt || storage.i != 0) {
			return ctx.hostResult("preferences."+method, sync, callback, pandaVal{}, 801, "unsupported preferences storage type")
		}
	}
	if !validPreferenceName(name) {
		return ctx.hostResult("preferences."+method, sync, callback, pandaVal{}, 401, "invalid store name")
	}
	store := ctx.rt.preferenceStores[name.s]
	if store == nil {
		if len(ctx.rt.preferenceStores) >= maxPreferenceFiles {
			return ctx.hostResult("preferences."+method, sync, callback, pandaVal{}, 15500000, "preference store limit")
		}
		store = ctx.rt.newPreferenceStore(name.s)
	}
	return ctx.hostResult("preferences."+method, sync, callback, store.handle, 0, "")
}

func (ctx *pandaExecCtx) preferencesCall(receiver pandaVal, method string, args []pandaVal) pandaVal {
	name := receiver.props["name"].s
	if ctx.rt == nil {
		ctx.unsupported = "preferences method requires an active runtime"
		return pandaVal{}
	}
	store := ctx.rt.preferenceStores[name]
	if store == nil || store.handle.identity() != receiver.identity() {
		ctx.unsupported = "preferences method requires its store receiver"
		return pandaVal{}
	}
	op := strings.TrimSuffix(method, "Sync")
	sync := op != method
	args, callback := arkCallback(args, sync)
	result := func(val pandaVal) pandaVal { return ctx.hostResult("preferences."+method, sync, callback, val, 0, "") }
	fail := func(code int64, message string) pandaVal {
		return ctx.hostResult("preferences."+method, sync, callback, pandaVal{}, code, message)
	}
	if callback.kind == pvFunc && len(ctx.jobs) >= 256 {
		ctx.unsupported = "preferences callback job limit"
		return pandaVal{}
	}
	switch op {
	case "get", "put", "has", "delete":
		want := 1
		if op == "get" || op == "put" {
			want = 2
		}
		if len(args) != want || !validPreferenceKey(args[0]) {
			return fail(401, "invalid preference key or argument count")
		}
		key := args[0].s
		switch op {
		case "get":
			def := args[1]
			if preferenceValueKind(def) == pvUndef {
				return fail(401, "invalid default preference value")
			}
			if val, ok := decodePreferenceValue(store.value(key)); ok && preferenceValueKind(val) == preferenceValueKind(def) {
				return result(val)
			}
			return result(def)
		case "has":
			return result(pandaBool(store.value(key) != ""))
		case "put":
			raw, ok := encodePreferenceValue(args[1])
			if !ok {
				return fail(401, "invalid or oversized preference value")
			}
			if !ctx.rt.stagePreference(store, key, raw) {
				return fail(15500000, "preference storage limit")
			}
		case "delete":
			ctx.rt.stagePreference(store, key, "")
		}
	case "flush", "clear", "getAll":
		if len(args) != 0 {
			return fail(401, "unexpected arguments")
		}
		switch op {
		case "flush":
			ctx.rt.flushPreferences(name, store)
		case "clear":
			ctx.rt.preferenceBytes -= store.pendingBytes
			store.pending, store.pendingBytes, store.entries = nil, 0, 0
			store.clear = len(store.committed) > 0
		case "getAll":
			values := make(map[string]pandaVal)
			if !store.clear {
				for key, raw := range store.committed {
					if _, staged := store.pending[key]; !staged {
						values[key], _ = decodePreferenceValue(raw)
					}
				}
			}
			for key, raw := range store.pending {
				if raw != "" {
					values[key], _ = decodePreferenceValue(raw)
				}
			}
			return result(pandaVal{kind: pvObj, props: values})
		}
	default:
		ctx.unsupported = "unsupported preferences." + method
		return pandaVal{}
	}
	return result(pandaVal{})
}

func (store *arkPreferenceStore) value(key string) string {
	if raw, found := store.pending[key]; found {
		return raw
	}
	if store.clear {
		return ""
	}
	return store.committed[key]
}

func (rt *Runtime) stagePreference(store *arkPreferenceStore, key, raw string) bool {
	old := store.value(key)
	if old == raw {
		return true
	}
	if old == "" && store.entries >= maxPreferenceEntries {
		return false
	}
	base := store.committed[key]
	if store.clear {
		base = ""
	}
	previous, staged := store.pending[key]
	delta := 0
	if staged {
		delta -= preferenceEntryBytes(key, previous)
	}
	if raw == base {
		delete(store.pending, key)
	} else {
		delta += preferenceEntryBytes(key, raw)
		if raw != "" && rt.preferenceBytes+delta > maxPreferenceBytes {
			return false
		}
		if store.pending == nil {
			store.pending = make(map[string]string)
		}
		store.pending[key] = raw
	}
	if old == "" {
		store.entries++
	} else if raw == "" {
		store.entries--
	}
	store.pendingBytes += delta
	rt.preferenceBytes += delta
	return true
}

func (rt *Runtime) flushPreferences(name string, store *arkPreferenceStore) {
	if !store.clear && len(store.pending) == 0 {
		return
	}
	if store.clear && maps.Equal(store.committed, store.pending) {
		rt.preferenceBytes -= store.pendingBytes
		store.clear, store.pending, store.pendingBytes = false, nil, 0
		return
	}
	edit := preferences.Edit{Scope: arkPreferencesPrefix + name, Clear: store.clear, Values: make(map[string]*string, len(store.pending))}
	rt.preferenceBytes -= store.committedBytes + store.pendingBytes
	if store.clear {
		clear(store.committed)
		store.committedBytes = 0
	}
	for key, raw := range store.pending {
		if previous, exists := store.committed[key]; exists {
			store.committedBytes -= preferenceEntryBytes(key, previous)
		}
		if raw == "" {
			delete(store.committed, key)
			edit.Values[key] = nil
		} else {
			store.committed[key] = raw
			store.committedBytes += preferenceEntryBytes(key, raw)
			edit.Values[key] = &raw
		}
	}
	store.clear, store.pending, store.pendingBytes = false, nil, 0
	rt.preferenceBytes += store.committedBytes
	if rt.SavePreferences != nil {
		rt.SavePreferences(edit)
	}
}

// JavaScript numbers keep their type across Panda integer and float storage.
func preferenceValueKind(v pandaVal) pandaValKind {
	switch v.kind {
	case pvInt, pvFloat:
		return pvInt
	case pvStr:
		if utf8.ValidString(v.s) && len(v.s) <= maxPreferenceValue {
			return pvStr
		}
	case pvBool, pvNull:
		return v.kind
	case pvObj:
		if v.s == "" || v.s == "array" {
			return pvObj
		}
	}
	return pvUndef
}

func encodePreferenceValue(value pandaVal) (string, bool) {
	kind := preferenceValueKind(value)
	if kind == pvUndef || kind == pvNull {
		return "", false
	}
	remaining := maxPreferenceValue
	data, ok := persistentJSON(value, &remaining, 0)
	if !ok {
		return "", false
	}
	raw, err := json.Marshal(data)
	return string(raw), err == nil && len(raw) <= maxPreferenceValue
}

func decodePreferenceValue(raw string) (pandaVal, bool) {
	value, ok := decodeStoredValue(raw, maxPreferenceValue)
	return value, ok && preferenceValueKind(value) != pvUndef
}
