package rt

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"math"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/preferences"
)

type preferenceEditor struct {
	name    string
	clear   bool
	changes map[string]any
	order   []string
}

func (e *Env) stringSet(values []string) *vm.Object {
	items := make([]*vm.Object, len(values))
	for i, s := range values {
		items[i] = e.VM.NewString(s)
	}
	return e.VM.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: items})
}

func (e *Env) readGuestStringSet(set *vm.Object) ([]string, *vm.Object) {
	if set == nil {
		return nil, nil
	}
	if jl, ok := set.Data.(*javaList); ok && jl != nil {
		values := make([]string, len(jl.items))
		for i, o := range jl.items {
			values[i] = e.VM.GoString(o)
		}
		return values, nil
	}
	if arr, ok := set.Data.(*[]vm.Val); ok && arr != nil {
		values := make([]string, len(*arr))
		for i, item := range *arr {
			values[i] = e.VM.GoString(item.Ref)
		}
		return values, nil
	}
	items, exc := treeSetCollectionItems(e.VM, set)
	if exc != nil {
		return nil, exc
	}
	values := make([]string, len(items))
	for i, o := range items {
		values[i] = e.VM.GoString(o)
	}
	return values, nil
}

func (e *Env) sharedPreferenceMap(name string) map[string]any {
	if m, ok := e.Prefs[name]; ok {
		return m
	}
	m := make(map[string]any)
	if e.VFS != nil && name != "" && !strings.ContainsAny(name, "/\\\x00") {
		for _, candidate := range []string{
			path.Join(e.VFS.DataDir, "shared_prefs", name+".xml"),
			path.Join("shared_prefs", name+".xml"),
		} {
			if raw, ok := e.VFS.ReadFile(candidate); ok && len(raw) > 0 {
				parseAndroidPrefsXML(raw, m)
				break
			}
		}
	}
	e.Prefs[name] = m
	return m
}

func parseAndroidPrefsXML(raw []byte, dst map[string]any) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	inMap := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			if end, isEnd := tok.(xml.EndElement); isEnd && end.Name.Local == "map" {
				return
			}
			continue
		}
		if !inMap {
			if start.Name.Local == "map" {
				inMap = true
			}
			continue
		}
		var key, valAttr string
		var hasKey, hasVal bool
		for _, a := range start.Attr {
			switch a.Name.Local {
			case "name":
				key, hasKey = a.Value, true
			case "value":
				valAttr, hasVal = a.Value, true
			}
		}
		switch start.Name.Local {
		case "string":
			var body string
			if err := dec.DecodeElement(&body, &start); err == nil && hasKey {
				dst[key] = body
			}
		case "boolean":
			if hasKey && hasVal {
				if b, err := strconv.ParseBool(valAttr); err == nil {
					dst[key] = b
				}
			}
			_ = dec.Skip()
		case "int":
			if hasKey && hasVal {
				if n, err := strconv.ParseInt(valAttr, 10, 32); err == nil {
					dst[key] = int32(n)
				}
			}
			_ = dec.Skip()
		case "long":
			if hasKey && hasVal {
				if n, err := strconv.ParseInt(valAttr, 10, 64); err == nil {
					dst[key] = n
				}
			}
			_ = dec.Skip()
		case "float":
			if hasKey && hasVal {
				if f, err := strconv.ParseFloat(valAttr, 32); err == nil {
					dst[key] = float32(f)
				}
			}
			_ = dec.Skip()
		case "set":
			var values []string
			for {
				inner, err := dec.Token()
				if err != nil {
					if err == io.EOF {
						return
					}
					break
				}
				switch it := inner.(type) {
				case xml.StartElement:
					if it.Name.Local == "string" {
						var item string
						if dec.DecodeElement(&item, &it) == nil {
							values = append(values, item)
						}
					} else {
						_ = dec.Skip()
					}
				case xml.EndElement:
					if it.Name.Local == "set" {
						if hasKey {
							if values == nil {
								values = []string{}
							}
							dst[key] = values
						}
						goto nextEntry
					}
				}
			}
		default:
			_ = dec.Skip()
		}
	nextEntry:
	}
}

func (e *Env) sharedPreferencesObject(name string) *vm.Object {
	if e.prefObjects == nil {
		e.prefObjects = make(map[string]*vm.Object)
	}
	if obj := e.prefObjects[name]; obj != nil {
		return obj
	}
	_ = e.sharedPreferenceMap(name)
	obj := e.VM.NewObjectWithData("Landroid/content/SharedPreferences;", name)
	e.prefObjects[name] = obj
	return obj
}

func encodePref(x any) string {
	switch v := x.(type) {
	case string:
		return "s" + v
	case bool:
		return "b" + strconv.FormatBool(v)
	case int32:
		return "i" + strconv.FormatInt(int64(v), 10)
	case int64:
		return "l" + strconv.FormatInt(v, 10)
	case float32:
		return "f" + strconv.FormatUint(uint64(math.Float32bits(v)), 10)
	case []string:
		b, _ := json.Marshal(v)
		return "a" + string(b)
	}
	return ""
}

func decodePref(v string) any {
	if len(v) == 0 {
		return nil
	}
	s := v[1:]
	switch v[0] {
	case 's':
		return s
	case 'b':
		if x, err := strconv.ParseBool(s); err == nil {
			return x
		}
	case 'i':
		if x, err := strconv.ParseInt(s, 10, 32); err == nil {
			return int32(x)
		}
	case 'l':
		if x, err := strconv.ParseInt(s, 10, 64); err == nil {
			return x
		}
	case 'f':
		if x, err := strconv.ParseUint(s, 10, 32); err == nil {
			return math.Float32frombits(uint32(x))
		}
	case 'a':
		var values []string
		if json.Unmarshal([]byte(s), &values) == nil && values != nil {
			return values
		}
	}
	return nil
}

func (e *Env) RestorePreferences(data preferences.Snapshot) {
	for name, values := range data {
		if e.Prefs[name] == nil {
			e.Prefs[name] = make(map[string]any)
		}
		for k, s := range values {
			if x := decodePref(s); x != nil {
				e.Prefs[name][k] = x
			}
		}
	}
}

func (e *Env) registerPreferenceEditor() {
	const prefs = "Landroid/content/SharedPreferences;"
	const editor = "Landroid/content/SharedPreferences$Editor;"
	const listenerIface = "Landroid/content/SharedPreferences$OnSharedPreferenceChangeListener;"
	v := e.VM
	v.RegisterHostInterface(listenerIface)

	v.RegisterNative(prefs, "registerOnSharedPreferenceChangeListener", "("+listenerIface+")V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := args[0].Ref
		if l == nil {
			return vm.NullVal(), nil
		}
		name, _ := self.Data.(string)
		if e.prefListeners == nil {
			e.prefListeners = make(map[string][]*vm.Object)
		}
		if !slices.Contains(e.prefListeners[name], l) {
			e.prefListeners[name] = append(e.prefListeners[name], l)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(prefs, "unregisterOnSharedPreferenceChangeListener", "("+listenerIface+")V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := args[0].Ref
		if l == nil || e.prefListeners == nil {
			return vm.NullVal(), nil
		}
		name, _ := self.Data.(string)
		list := e.prefListeners[name]
		if idx := slices.Index(list, l); idx >= 0 {
			e.prefListeners[name] = slices.Delete(list, idx, idx+1)
		}
		return vm.NullVal(), nil
	})

	v.RegisterNative(prefs, "edit", "()"+editor, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData(editor, &preferenceEditor{name: name, changes: map[string]any{}})), nil
	})
	for method, typ := range map[string]string{"putString": "Ljava/lang/String;", "putBoolean": "Z", "putInt": "I", "putLong": "J", "putFloat": "F", "putStringSet": "Ljava/util/Set;", "remove": ""} {
		v.RegisterNative(editor, method, "(Ljava/lang/String;"+typ+")"+editor, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ed, ok := self.Data.(*preferenceEditor)
			if !ok {
				return vm.RefVal(self), nil
			}
			var x any
			switch method {
			case "putString":
				if args[1].Ref != nil {
					x = v.GoString(args[1].Ref)
				}
			case "putBoolean":
				x = args[1].Bool()
			case "putInt":
				x = args[1].Int()
			case "putLong":
				x = args[1].Long()
			case "putFloat":
				x = args[1].Float()
			case "putStringSet":
				if set := args[1].Ref; set != nil {
					values, exc := e.readGuestStringSet(set)
					if exc != nil {
						return vm.NullVal(), exc
					}
					x = values
				}
			}
			k := v.GoString(args[0].Ref)
			if _, seen := ed.changes[k]; !seen {
				ed.order = append(ed.order, k)
			}
			ed.changes[k] = x
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative(editor, "clear", "()"+editor, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ed, ok := self.Data.(*preferenceEditor); ok {
			ed.clear = true
		}
		return vm.RefVal(self), nil
	})
	for method, sig := range map[string]string{"apply": "()V", "commit": "()Z"} {
		v.RegisterNative(editor, method, sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ed, ok := self.Data.(*preferenceEditor)
			if !ok {
				return vm.BoolVal(false), nil
			}
			target := e.sharedPreferenceMap(ed.name)
			didClear := ed.clear
			if didClear {
				target = make(map[string]any)
				e.Prefs[ed.name] = target
			}
			edit := preferences.Edit{Scope: ed.name, Clear: didClear}
			if e.SavePreferences != nil {
				edit.Values = make(map[string]*string, len(ed.changes))
			}
			var notified []*string
			if didClear {
				notified = append(notified, nil)
			}
			for _, k := range ed.order {
				x := ed.changes[k]
				prev, existed := target[k]
				changed := false
				if x == nil {
					if existed {
						delete(target, k)
						changed = true
					}
				} else {
					if !existed || !reflect.DeepEqual(prev, x) {
						target[k] = x
						changed = true
					}
				}
				if changed {
					keyCopy := k
					notified = append(notified, &keyCopy)
				}
				if edit.Values != nil {
					if x == nil {
						edit.Values[k] = nil
					} else {
						s := encodePref(x)
						edit.Values[k] = &s
					}
				}
			}
			ed.clear = false
			clear(ed.changes)
			ed.order = ed.order[:0]
			if edit.Values != nil && (edit.Clear || len(edit.Values) > 0) {
				e.SavePreferences(edit)
			}
			if len(notified) > 0 && len(e.prefListeners[ed.name]) > 0 {
				spObj := e.sharedPreferencesObject(ed.name)
				listeners := slices.Clone(e.prefListeners[ed.name])
				for _, kp := range notified {
					var keyArg vm.Val
					if kp != nil {
						keyArg = vm.RefVal(v.NewString(*kp))
					}
					for _, l := range listeners {
						if !slices.Contains(e.prefListeners[ed.name], l) {
							continue
						}
						if _, exc := v.CallVirtual(l, "onSharedPreferenceChanged", "("+prefs+"Ljava/lang/String;)V", vm.RefVal(spObj), keyArg); exc != nil {
							return vm.NullVal(), exc
						}
					}
				}
			}
			if method == "commit" {
				return vm.BoolVal(true), nil
			}
			return vm.NullVal(), nil
		})
	}
}
