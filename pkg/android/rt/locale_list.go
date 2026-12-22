package rt

import (
	"strings"
	"sync"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const localeListClass = "Landroid/os/LocaleList;"

type localeListValue struct {
	locales []*vm.Object
	tags    string
}

func localeListOf(obj *vm.Object) localeListValue {
	if obj != nil {
		data, _ := obj.Data.(localeListValue)
		return data
	}
	return localeListValue{}
}

func makeLocaleList(locales []*vm.Object) localeListValue {
	var data localeListValue
	if len(locales) == 1 {
		data.locales = append(data.locales, locales[0])
		data.tags = localeOf(locales[0]).languageTag()
		return data
	}
	var tags strings.Builder
	seen := make(map[localeValue]bool, len(locales))
	for _, locale := range locales {
		value := localeOf(locale)
		if seen[value] {
			continue
		}
		seen[value] = true
		if len(data.locales) > 0 {
			tags.WriteByte(',')
		}
		tags.WriteString(value.languageTag())
		data.locales = append(data.locales, locale)
	}
	data.tags = tags.String()
	return data
}

func registerLocaleList(v *vm.VM) func() *vm.Object {
	v.RegisterHostClass(localeListClass, "Ljava/lang/Object;")
	empty := v.NewObject(localeListClass)
	var defaultLock sync.Mutex
	var previous, defaultList *vm.Object
	getDefault := func() *vm.Object {
		value, _ := v.CallStatic(localeClass, "getDefault", "()"+localeClass)
		defaultLock.Lock()
		defer defaultLock.Unlock()
		if defaultList == nil || previous != value.Ref {
			previous = value.Ref
			defaultList = v.NewObjectWithData(localeListClass, makeLocaleList([]*vm.Object{previous}))
		}
		return defaultList
	}
	for _, name := range []string{"getDefault", "getAdjustedDefault"} {
		v.RegisterNative(localeListClass, name, "()"+localeListClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(getDefault()), nil
		})
	}
	v.RegisterNative(localeListClass, "getEmptyLocaleList", "()"+localeListClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(empty), nil
	})
	v.RegisterNative(localeListClass, "<init>", "(["+localeClass+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		array := args[0].Ref
		if array == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "locale list")
		}
		locales, _ := array.Data.([]*vm.Object)
		for _, obj := range locales {
			if obj == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "locale list element")
			}
		}
		self.Data = makeLocaleList(locales)
		return vm.NullVal(), nil
	})
	v.RegisterNative(localeListClass, "forLanguageTags", "(Ljava/lang/String;)"+localeListClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tags := v.GoString(args[0].Ref)
		if tags == "" {
			return vm.RefVal(empty), nil
		}
		parts := strings.Split(tags, ",")
		locales := make([]*vm.Object, 0, len(parts))
		for _, tag := range parts {
			locales = append(locales, newLocale(v, parseLocaleTag(tag)))
		}
		return vm.RefVal(v.NewObjectWithData(localeListClass, makeLocaleList(locales))), nil
	})
	v.RegisterNative(localeListClass, "toLanguageTags", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(localeListOf(self).tags)), nil
	})
	v.RegisterNative(localeListClass, "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("[" + localeListOf(self).tags + "]")), nil
	})
	v.RegisterNative(localeListClass, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		if self == args[0].Ref {
			return vm.BoolVal(true), nil
		}
		if args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != localeListClass {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(localeListOf(self).tags == localeListOf(args[0].Ref).tags), nil
	})
	v.RegisterNative(localeListClass, "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var h int32
		for i := 0; i < len(localeListOf(self).tags); i++ {
			h = 31*h + int32(localeListOf(self).tags[i])
		}
		return vm.IntVal(h), nil
	})
	v.RegisterNative(localeListClass, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(localeListOf(self).locales))), nil
	})
	v.RegisterNative(localeListClass, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(len(localeListOf(self).locales) == 0), nil
	})
	v.RegisterNative(localeListClass, "get", "(I)"+localeClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		locales := localeListOf(self).locales
		i := int(args[0].Int())
		if i < 0 || i >= len(locales) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(locales[i]), nil
	})
	v.RegisterNative(localeListClass, "indexOf", "("+localeClass+")I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if target := args[0].Ref; target != nil {
			value := localeOf(target)
			for i, locale := range localeListOf(self).locales {
				if localeOf(locale) == value {
					return vm.IntVal(int32(i)), nil
				}
			}
		}
		return vm.IntVal(-1), nil
	})
	return getDefault
}
