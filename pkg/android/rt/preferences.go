package rt

import (
	"encoding/json"
	"math"
	"strconv"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/preferences"
)

type preferenceEditor struct {
	name    string
	clear   bool
	changes map[string]any
}

func (e *Env) stringSet(values []string) *vm.Object {
	items := make([]*vm.Object, len(values))
	for i, s := range values {
		items[i] = e.VM.NewString(s)
	}
	return e.VM.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: items})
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
	v := e.VM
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
					items := e.ReadJavaList(set)
					values := make([]string, len(items))
					for i, o := range items {
						values[i] = v.GoString(o)
					}
					x = values
				}
			}
			ed.changes[v.GoString(args[0].Ref)] = x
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
			target := e.Prefs[ed.name]
			if target == nil || ed.clear {
				target = make(map[string]any)
				e.Prefs[ed.name] = target
			}
			edit := preferences.Edit{Scope: ed.name, Clear: ed.clear}
			if e.SavePreferences != nil {
				edit.Values = make(map[string]*string, len(ed.changes))
			}
			for k, x := range ed.changes {
				if x == nil {
					delete(target, k)
				} else {
					target[k] = x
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
			if edit.Values != nil && (edit.Clear || len(edit.Values) > 0) {
				e.SavePreferences(edit)
			}
			if method == "commit" {
				return vm.BoolVal(true), nil
			}
			return vm.NullVal(), nil
		})
	}
}
