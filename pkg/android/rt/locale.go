package rt

import (
	"strings"
	"sync"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	localeClass    = "Ljava/util/Locale;"
	localeCategory = "Ljava/util/Locale$Category;"
)

type localeValue struct {
	language, script, region, variant, extensions string
}

func localeOf(obj *vm.Object) localeValue {
	if obj != nil {
		value, _ := obj.Data.(localeValue)
		return value
	}
	return localeValue{}
}

func setLocale(v *vm.VM, obj *vm.Object, value localeValue) {
	obj.Data = value
	// WeekFields still reads this legacy shim field.
	if value.region != "" {
		obj.SetField("_country", vm.RefVal(v.NewString(value.region)))
	}
}

func newLocale(v *vm.VM, value localeValue) *vm.Object {
	obj := v.NewObject(localeClass)
	setLocale(v, obj, value)
	return obj
}

func localeLanguage(language string) string {
	switch strings.ToLower(language) {
	case "iw":
		return "he"
	case "ji":
		return "yi"
	case "in":
		return "id"
	default:
		return strings.ToLower(language)
	}
}

func localeLetters(s string) bool {
	for i := range len(s) {
		b := s[i] | 0x20
		if b < 'a' || b > 'z' {
			return false
		}
	}
	return len(s) != 0
}

func localeAlnum(s string) bool {
	for i := range len(s) {
		b := s[i] | 0x20
		if (b < 'a' || b > 'z') && (s[i] < '0' || s[i] > '9') {
			return false
		}
	}
	return len(s) != 0
}

func localeRegion(s string) bool {
	return len(s) == 2 && localeLetters(s) ||
		len(s) == 3 && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9' && s[2] >= '0' && s[2] <= '9'
}

func localeVariant(s string) bool {
	return len(s) <= 8 && (len(s) >= 5 || len(s) == 4 && s[0] >= '0' && s[0] <= '9') && localeAlnum(s)
}

func parseLocaleTag(tag string) localeValue {
	var value localeValue
	part, tail, _ := strings.Cut(tag, "-")
	if len(part) == 1 && strings.EqualFold(part, "x") {
		value.extensions = localeExtensions(tag)
		return value
	}
	if len(part) < 2 || len(part) > 8 || !localeLetters(part) {
		return value
	}
	if !strings.EqualFold(part, "und") {
		value.language = localeLanguage(part)
	}
	part, tail, _ = strings.Cut(tail, "-")
	if len(part) == 3 && localeLetters(part) && len(value.language) <= 3 {
		// The first extended-language subtag takes precedence over the primary one.
		value.language = localeLanguage(part)
		part, tail, _ = strings.Cut(tail, "-")
		for i := 0; i < 2 && len(part) == 3 && localeLetters(part); i++ {
			part, tail, _ = strings.Cut(tail, "-")
		}
	}
	if len(part) == 4 && localeLetters(part) {
		value.script = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		part, tail, _ = strings.Cut(tail, "-")
	}
	if localeRegion(part) {
		value.region = strings.ToUpper(part)
		part, tail, _ = strings.Cut(tail, "-")
	}
	for localeVariant(part) {
		if value.variant != "" {
			value.variant += "_"
		}
		value.variant += part
		part, tail, _ = strings.Cut(tail, "-")
	}
	if len(part) == 1 && tail != "" {
		value.extensions = localeExtensions(part + "-" + tail)
	}
	return value
}

func localeExtensions(tag string) string {
	var complete, group string
	for tag != "" {
		part, tail, _ := strings.Cut(tag, "-")
		if len(part) != 1 || !localeAlnum(part) {
			break
		}
		group = strings.ToLower(part)
		private := group == "x"
		tag = tail
		for tag != "" {
			part, tail, _ = strings.Cut(tag, "-")
			if len(part) > 8 || !localeAlnum(part) || len(part) == 1 && !private {
				break
			}
			group += "-" + strings.ToLower(part)
			tag = tail
		}
		if len(group) == 1 {
			break
		}
		if complete != "" {
			complete += "-"
		}
		complete += group
	}
	return complete
}

func (value localeValue) languageTag() string {
	tag := value.language
	if len(tag) < 2 || len(tag) > 8 || !localeLetters(tag) {
		if value.script == "" && value.region == "" && value.variant == "" && strings.HasPrefix(value.extensions, "x-") {
			return value.extensions
		}
		tag = "und"
	}
	if value.script != "" {
		tag += "-" + value.script
	}
	if localeRegion(value.region) {
		tag += "-" + value.region
	}
	for rest := value.variant; rest != ""; {
		part, tail, _ := strings.Cut(rest, "_")
		if !localeVariant(part) {
			break
		}
		tag += "-" + part
		rest = tail
	}
	if value.extensions != "" {
		tag += "-" + value.extensions
	}
	return tag
}

func (value localeValue) javaString() string {
	if value.language == "" && value.region == "" {
		return ""
	}
	s := value.language
	if value.region != "" || value.variant != "" || value.script != "" || value.extensions != "" {
		s += "_" + value.region
	}
	if value.variant != "" {
		s += "_" + value.variant
	}
	if value.script != "" || value.extensions != "" {
		s += "_#" + value.script
		if value.script != "" && value.extensions != "" {
			s += "_"
		}
		s += value.extensions
	}
	return s
}

func registerLocale(v *vm.VM) {
	v.RegisterHostClass(localeClass, "Ljava/lang/Object;")
	for _, constant := range []struct{ name, tag string }{
		{"ROOT", ""}, {"ENGLISH", "en"}, {"US", "en-US"}, {"UK", "en-GB"}, {"CANADA", "en-CA"},
		{"FRENCH", "fr"}, {"FRANCE", "fr-FR"}, {"CANADA_FRENCH", "fr-CA"},
		{"GERMAN", "de"}, {"GERMANY", "de-DE"}, {"ITALIAN", "it"}, {"ITALY", "it-IT"},
		{"JAPANESE", "ja"}, {"JAPAN", "ja-JP"}, {"KOREAN", "ko"}, {"KOREA", "ko-KR"},
		{"CHINESE", "zh"}, {"SIMPLIFIED_CHINESE", "zh-CN"}, {"TRADITIONAL_CHINESE", "zh-TW"},
	} {
		v.RegisterStaticField(localeClass, constant.name, localeClass, vm.RefVal(newLocale(v, parseLocaleTag(constant.tag))))
	}
	for name, alias := range map[string]string{"CHINA": "SIMPLIFIED_CHINESE", "PRC": "SIMPLIFIED_CHINESE", "TAIWAN": "TRADITIONAL_CHINESE"} {
		v.RegisterStaticField(localeClass, name, localeClass, v.GetStaticField(localeClass, alias))
	}
	v.RegisterHostClass(localeCategory, "Ljava/lang/Enum;")
	for i, name := range []string{"DISPLAY", "FORMAT"} {
		category := v.NewObjectWithData(localeCategory, i+1)
		category.SetField("name", vm.RefVal(v.NewString(name)))
		category.SetField("ordinal", vm.IntVal(int32(i)))
		v.RegisterStaticField(localeCategory, name, localeCategory, vm.RefVal(category))
	}
	us := v.GetStaticField(localeClass, "US").Ref
	defaults := [3]*vm.Object{us, us, us}
	var lock sync.RWMutex
	getDefault := func(category int) *vm.Object {
		lock.RLock()
		defer lock.RUnlock()
		return defaults[category]
	}
	for _, sig := range []string{"(Ljava/lang/String;)V", "(Ljava/lang/String;Ljava/lang/String;)V", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V"} {
		v.RegisterNative(localeClass, "<init>", sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			var text [3]string
			for i, arg := range args {
				if arg.Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "locale component")
				}
				text[i] = v.GoString(arg.Ref)
			}
			setLocale(v, self, localeValue{language: localeLanguage(text[0]), region: strings.ToUpper(text[1]), variant: text[2]})
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(localeClass, "getDefault", "()"+localeClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getDefault(0)), nil
	})
	v.RegisterNative(localeClass, "getDefault", "("+localeCategory+")"+localeClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "category")
		}
		i, _ := args[0].Ref.Data.(int)
		return vm.RefVal(getDefault(i)), nil
	})
	for _, sig := range []string{"(" + localeClass + ")V", "(" + localeCategory + localeClass + ")V"} {
		v.RegisterNative(localeClass, "setDefault", sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			for _, arg := range args {
				if arg.Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "default locale")
				}
			}
			lock.Lock()
			if len(args) == 1 {
				defaults = [3]*vm.Object{args[0].Ref, args[0].Ref, args[0].Ref}
			} else {
				i, _ := args[0].Ref.Data.(int)
				defaults[i] = args[1].Ref
			}
			lock.Unlock()
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(localeClass, "forLanguageTag", "(Ljava/lang/String;)"+localeClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "language tag")
		}
		return vm.RefVal(newLocale(v, parseLocaleTag(v.GoString(args[0].Ref)))), nil
	})
	for name, getter := range map[string]func(localeValue) string{
		"getLanguage": func(l localeValue) string { return l.language }, "getCountry": func(l localeValue) string { return l.region },
		"getScript": func(l localeValue) string { return l.script }, "getVariant": func(l localeValue) string { return l.variant },
		"toLanguageTag": localeValue.languageTag, "toString": localeValue.javaString,
	} {
		v.RegisterNative(localeClass, name, "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewString(getter(localeOf(self)))), nil
		})
	}
	for _, sig := range []string{"()Ljava/lang/String;", "(" + localeClass + ")Ljava/lang/String;"} {
		v.RegisterNative(localeClass, "getDisplayLanguage", sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			display := getDefault(1)
			if len(args) != 0 {
				display = args[0].Ref
				if display == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "display locale")
				}
			}
			return vm.RefVal(v.NewString(displayLanguage(localeOf(self).language, localeOf(display)))), nil
		})
	}
	v.RegisterNative(localeClass, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		other := args[0].Ref
		return vm.BoolVal(other != nil && other.Class == self.Class && localeOf(self) == localeOf(other)), nil
	})
	v.RegisterNative(localeClass, "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(localeHash(localeOf(self).languageTag())), nil
	})
}

func localeHash(text string) int32 {
	var hash int32
	for _, r := range text {
		hash = hash*31 + int32(r)
	}
	return hash
}
