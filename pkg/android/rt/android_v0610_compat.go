package rt

import (
	"fmt"
	"hash"
	"html"
	"math"
	"math/big"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type breakIterState struct {
	text string
	u16  []uint16
	pos  int
}

type menuItemData struct {
	itemID       int32
	groupID      int32
	order        int32
	title        string
	visible      bool
	enabled      bool
	checkable    bool
	checked      bool
	showAsAction int32
	icon         *vm.Object
	actionView   *vm.Object
	subMenu      *vm.Object
	listener     *vm.Object
}

type menuData struct {
	items []*vm.Object
}

// RegisterAndroidV0610Compat registers standard JDK and Android framework APIs
// exercised during static initialization, UI menu inflation, text grapheme iteration,
// URI resolution, cryptography parameter handling, and multidimensional reflection.
func (e *Env) RegisterAndroidV0610Compat() {
	v := e.VM

	// 1. String.CASE_INSENSITIVE_ORDER
	const ciCompClass = "Ljava/lang/String$CaseInsensitiveComparator;"
	v.RegisterHostClass(ciCompClass, "Ljava/lang/Object;", "Ljava/util/Comparator;", "Ljava/io/Serializable;")
	v.RegisterNative(ciCompClass, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[1].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/NullPointerException;", "String comparator null argument")
		}
		a := strings.ToLower(v.GoString(args[0].Ref))
		b := strings.ToLower(v.GoString(args[1].Ref))
		return vm.IntVal(int32(strings.Compare(a, b))), nil
	})
	v.RegisterStaticField("Ljava/lang/String;", "CASE_INSENSITIVE_ORDER", "Ljava/util/Comparator;", vm.RefVal(v.NewObject(ciCompClass)))

	// 2. Multi-dimensional java.lang.reflect.Array.newInstance(Class, int[])
	v.RegisterNative("Ljava/lang/reflect/Array;", "newInstance", "(Ljava/lang/Class;[I)Ljava/lang/Object;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		clsObj, dimsObj := args[0].Ref, args[1].Ref
		if clsObj == nil || dimsObj == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Array.newInstance null argument")
		}
		rawDims := dimsObj.Ints()
		if len(rawDims) == 0 || len(rawDims) > 255 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid dimensions")
		}
		dims := make([]int, len(rawDims))
		for i, d := range rawDims {
			if d < 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NegativeArraySizeException;", strconv.FormatInt(d, 10))
			}
			dims[i] = int(d)
		}
		elemDesc := classObjDescriptor(v, clsObj)
		var allocMulti func(depth int) *vm.Object
		allocMulti = func(depth int) *vm.Object {
			arrDesc := strings.Repeat("[", len(dims)-depth) + elemDesc
			n := dims[depth]
			arr := v.NewArray(arrDesc, n)
			if depth+1 < len(dims) {
				refs := arr.Refs()
				for i := 0; i < n; i++ {
					refs[i] = allocMulti(depth + 1)
				}
			}
			return arr
		}
		return vm.RefVal(allocMulti(0)), nil
	})

	// 3. BigInteger bit inspection & manipulation
	v.RegisterNative("Ljava/math/BigInteger;", "testBit", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			return vm.BoolVal(false), v.NewThrowable("Ljava/lang/ArithmeticException;", "Negative bit address")
		}
		return vm.BoolVal(bigIntOf(self).Bit(n) != 0), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "setBit", "(I)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Negative bit address")
		}
		return vm.RefVal(newBigIntObj(v, new(big.Int).SetBit(bigIntOf(self), n, 1))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "clearBit", "(I)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "Negative bit address")
		}
		return vm.RefVal(newBigIntObj(v, new(big.Int).SetBit(bigIntOf(self), n, 0))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "getLowestSetBit", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		bi := bigIntOf(self)
		if bi.Sign() == 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(bi.TrailingZeroBits())), nil
	})

	// 4. java.util.Arrays typed copyOf / copyOfRange & primitive toString overloads
	v.RegisterNative("Ljava/util/Arrays;", "copyOf", "([Ljava/lang/Object;ILjava/lang/Class;)[Ljava/lang/Object;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src, newLen, clsObj := args[0].Ref, int(args[1].Int()), args[2].Ref
		if src == nil || clsObj == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Arrays.copyOf null argument")
		}
		if newLen < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NegativeArraySizeException;", strconv.Itoa(newLen))
		}
		arrDesc := classObjDescriptor(v, clsObj)
		if !strings.HasPrefix(arrDesc, "[") {
			arrDesc = "[Ljava/lang/Object;"
		}
		dst := v.NewArray(arrDesc, newLen)
		copy(dst.Refs(), src.Refs())
		return vm.RefVal(dst), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "copyOfRange", "([Ljava/lang/Object;IILjava/lang/Class;)[Ljava/lang/Object;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src, from, to, clsObj := args[0].Ref, int(args[1].Int()), int(args[2].Int()), args[3].Ref
		if src == nil || clsObj == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Arrays.copyOfRange null argument")
		}
		if from > to {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", fmt.Sprintf("%d > %d", from, to))
		}
		srcRefs := src.Refs()
		if from < 0 || from > len(srcRefs) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", strconv.Itoa(from))
		}
		arrDesc := classObjDescriptor(v, clsObj)
		if !strings.HasPrefix(arrDesc, "[") {
			arrDesc = "[Ljava/lang/Object;"
		}
		dst := v.NewArray(arrDesc, to-from)
		if from < len(srcRefs) {
			end := min(to, len(srcRefs))
			copy(dst.Refs(), srcRefs[from:end])
		}
		return vm.RefVal(dst), nil
	})
	for _, p := range []string{"[I", "[J", "[S", "[B", "[Z", "[C", "[F", "[D"} {
		desc := p
		v.RegisterNative("Ljava/util/Arrays;", "toString", "("+desc+")Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			arr := args[0].Ref
			if arr == nil {
				return vm.RefVal(v.NewString("null")), nil
			}
			var sb strings.Builder
			sb.WriteByte('[')
			switch desc {
			case "[B":
				bs := arr.Bytes()
				for i, b := range bs {
					if i > 0 {
						sb.WriteString(", ")
					}
					sb.WriteString(strconv.Itoa(int(int8(b))))
				}
			case "[F", "[D":
				is := arr.Ints()
				for i, iv := range is {
					if i > 0 {
						sb.WriteString(", ")
					}
					if desc == "[F" {
						sb.WriteString(strconv.FormatFloat(float64(math.Float32frombits(uint32(iv))), 'g', -1, 32))
					} else {
						sb.WriteString(strconv.FormatFloat(math.Float64frombits(uint64(iv)), 'g', -1, 64))
					}
				}
			default:
				is := arr.Ints()
				for i, iv := range is {
					if i > 0 {
						sb.WriteString(", ")
					}
					switch desc {
					case "[Z":
						if iv != 0 {
							sb.WriteString("true")
						} else {
							sb.WriteString("false")
						}
					case "[C":
						sb.WriteRune(rune(uint16(iv)))
					default:
						sb.WriteString(strconv.FormatInt(iv, 10))
					}
				}
			}
			sb.WriteByte(']')
			return vm.RefVal(v.NewString(sb.String())), nil
		})
	}

	// 5. java.util.EnumSet, Collections.nCopies, AbstractCollection.retainAll
	const enumSetClass = "Ljava/util/EnumSet;"
	v.RegisterHostClass(enumSetClass, "Ljava/util/AbstractSet;", "Ljava/lang/Cloneable;", "Ljava/io/Serializable;")
	newEnumSet := func(items []*vm.Object) *vm.Object {
		seen := make(map[*vm.Object]bool, len(items))
		var dedup []*vm.Object
		for _, it := range items {
			if it != nil && !seen[it] {
				seen[it] = true
				dedup = append(dedup, it)
			}
		}
		sort.Slice(dedup, func(i, j int) bool {
			return dedup[i].GetField("ordinal").Int() < dedup[j].GetField("ordinal").Int()
		})
		obj := v.NewObject(enumSetClass)
		obj.Data = &javaList{items: dedup, ownerObj: obj}
		return obj
	}
	enumClassValues := func(clsObj *vm.Object) []*vm.Object {
		if clsObj == nil {
			return nil
		}
		desc := classObjDescriptor(v, clsObj)
		rc := v.ResolveClass(desc)
		if rc == nil {
			return nil
		}
		if m := v.LookupVirtual(rc, "values", "()["+desc); m != nil {
			if res, exc := v.CallStatic(desc, "values", "()["+desc); exc == nil && res.Ref != nil {
				return append([]*vm.Object(nil), res.Ref.Refs()...)
			}
		}
		return nil
	}
	v.RegisterNative(enumSetClass, "noneOf", "(Ljava/lang/Class;)Ljava/util/EnumSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		es := newEnumSet(nil)
		es.SetField("_elemClass", args[0])
		return vm.RefVal(es), nil
	})
	v.RegisterNative(enumSetClass, "allOf", "(Ljava/lang/Class;)Ljava/util/EnumSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		es := newEnumSet(enumClassValues(args[0].Ref))
		es.SetField("_elemClass", args[0])
		return vm.RefVal(es), nil
	})
	v.RegisterNative(enumSetClass, "copyOf", "(Ljava/util/EnumSet;)Ljava/util/EnumSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "EnumSet.copyOf null")
		}
		var items []*vm.Object
		if jl, ok := args[0].Ref.Data.(*javaList); ok && jl != nil {
			items = jl.snapshotItems()
		}
		es := newEnumSet(items)
		es.SetField("_elemClass", args[0].Ref.GetField("_elemClass"))
		return vm.RefVal(es), nil
	})
	v.RegisterNative(enumSetClass, "copyOf", "(Ljava/util/Collection;)Ljava/util/EnumSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "EnumSet.copyOf null")
		}
		var items []*vm.Object
		if jl, ok := args[0].Ref.Data.(*javaList); ok && jl != nil {
			items = jl.snapshotItems()
		} else if arrVal, exc := v.CallVirtual(args[0].Ref, "toArray", "()[Ljava/lang/Object;"); exc == nil && arrVal.Ref != nil {
			items = append(items, arrVal.Ref.Refs()...)
		}
		return vm.RefVal(newEnumSet(items)), nil
	})
	v.RegisterNative(enumSetClass, "complementOf", "(Ljava/util/EnumSet;)Ljava/util/EnumSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "EnumSet.complementOf null")
		}
		cur := make(map[*vm.Object]bool)
		var sample *vm.Object
		if jl, ok := args[0].Ref.Data.(*javaList); ok && jl != nil {
			for _, it := range jl.snapshotItems() {
				cur[it] = true
				if sample == nil {
					sample = it
				}
			}
		}
		clsObj := args[0].Ref.GetField("_elemClass").Ref
		if clsObj == nil && sample != nil && sample.Class != nil {
			clsObj = v.ClassObject(sample.Class)
		}
		var comp []*vm.Object
		for _, cand := range enumClassValues(clsObj) {
			if !cur[cand] {
				comp = append(comp, cand)
			}
		}
		es := newEnumSet(comp)
		if clsObj != nil {
			es.SetField("_elemClass", vm.RefVal(clsObj))
		}
		return vm.RefVal(es), nil
	})
	for nArgs := 1; nArgs <= 5; nArgs++ {
		sig := "(" + strings.Repeat("Ljava/lang/Enum;", nArgs) + ")Ljava/util/EnumSet;"
		v.RegisterNative(enumSetClass, "of", sig, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			items := make([]*vm.Object, 0, len(args))
			for _, a := range args {
				items = append(items, a.Ref)
			}
			return vm.RefVal(newEnumSet(items)), nil
		})
	}
	v.RegisterNative(enumSetClass, "of", "(Ljava/lang/Enum;[Ljava/lang/Enum;)Ljava/util/EnumSet;", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		items := []*vm.Object{args[0].Ref}
		if args[1].Ref != nil {
			items = append(items, args[1].Ref.Refs()...)
		}
		return vm.RefVal(newEnumSet(items)), nil
	})
	v.RegisterNative(enumSetClass, "range", "(Ljava/lang/Enum;Ljava/lang/Enum;)Ljava/util/EnumSet;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		from, to := args[0].Ref, args[1].Ref
		if from == nil || to == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "EnumSet.range null")
		}
		lo, hi := from.GetField("ordinal").Int(), to.GetField("ordinal").Int()
		if lo > hi {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "range endpoints out of order")
		}
		var items []*vm.Object
		for _, cand := range enumClassValues(v.ClassObject(from.Class)) {
			ord := cand.GetField("ordinal").Int()
			if ord >= lo && ord <= hi {
				items = append(items, cand)
			}
		}
		if len(items) == 0 {
			items = []*vm.Object{from, to}
		}
		return vm.RefVal(newEnumSet(items)), nil
	})
	v.RegisterNative(enumSetClass, "clone", "()Ljava/util/EnumSet;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		var items []*vm.Object
		if jl, ok := self.Data.(*javaList); ok && jl != nil {
			items = jl.snapshotItems()
		}
		es := newEnumSet(items)
		es.SetField("_elemClass", self.GetField("_elemClass"))
		return vm.RefVal(es), nil
	})

	v.RegisterNative("Ljava/util/Collections;", "nCopies", "(ILjava/lang/Object;)Ljava/util/List;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "List length < 0")
		}
		items := make([]*vm.Object, n)
		for i := range items {
			items[i] = args[1].Ref
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative("Ljava/util/AbstractCollection;", "retainAll", "(Ljava/util/Collection;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		other := args[0].Ref
		if other == nil {
			return vm.BoolVal(false), v.NewThrowable("Ljava/lang/NullPointerException;", "retainAll null collection")
		}
		if jl, ok := self.Data.(*javaList); ok && jl != nil {
			snap := jl.snapshotItems()
			var kept []*vm.Object
			changed := false
			for _, it := range snap {
				cVal, _ := v.CallVirtual(other, "contains", "(Ljava/lang/Object;)Z", vm.RefVal(it))
				if cVal.Bool() {
					kept = append(kept, it)
				} else {
					changed = true
				}
			}
			if changed {
				jl.mu.Lock()
				jl.items = kept
				jl.mu.Unlock()
			}
			return vm.BoolVal(changed), nil
		}
		return vm.BoolVal(false), nil
	})

	// 6. TimeZone.getAvailableIDs, Calendar.clear/getMaximum, Locale.getISO3*, Pattern.pattern
	standardTZIDs := []string{
		"UTC", "GMT", "Etc/UTC", "Etc/GMT",
		"Asia/Singapore", "Asia/Shanghai", "Asia/Hong_Kong", "Asia/Taipei", "Asia/Tokyo",
		"Asia/Seoul", "Asia/Kuala_Lumpur", "Asia/Jakarta", "Asia/Bangkok", "Asia/Manila",
		"Asia/Ho_Chi_Minh", "Asia/Kolkata", "Asia/Calcutta", "Asia/Dubai", "Asia/Riyadh",
		"Asia/Jerusalem", "Europe/London", "Europe/Dublin", "Europe/Paris", "Europe/Berlin",
		"Europe/Madrid", "Europe/Rome", "Europe/Amsterdam", "Europe/Zurich", "Europe/Moscow",
		"Europe/Istanbul", "America/New_York", "America/Chicago", "America/Denver",
		"America/Los_Angeles", "America/Toronto", "America/Vancouver", "America/Mexico_City",
		"America/Bogota", "America/Lima", "America/Sao_Paulo", "America/Argentina/Buenos_Aires",
		"Australia/Sydney", "Australia/Melbourne", "Australia/Perth", "Pacific/Auckland",
		"Africa/Johannesburg", "Africa/Lagos", "Africa/Cairo", "Africa/Nairobi",
	}
	makeTZArray := func() *vm.Object {
		arr := v.NewArray("[Ljava/lang/String;", len(standardTZIDs))
		refs := arr.Refs()
		for i, id := range standardTZIDs {
			refs[i] = v.NewString(id)
		}
		return arr
	}
	v.RegisterNative("Ljava/util/TimeZone;", "getAvailableIDs", "()[Ljava/lang/String;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeTZArray()), nil
	})
	v.RegisterNative("Ljava/util/TimeZone;", "getAvailableIDs", "(I)[Ljava/lang/String;", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() == 0 {
			arr := v.NewArray("[Ljava/lang/String;", 2)
			arr.Refs()[0] = v.NewString("UTC")
			arr.Refs()[1] = v.NewString("GMT")
			return vm.RefVal(arr), nil
		}
		return vm.RefVal(makeTZArray()), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "clear", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_millis", vm.LongVal(0))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Calendar;", "clear", "(I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	calMax := func(field int32) int32 {
		switch field {
		case 1: // YEAR
			return 292278994
		case 2: // MONTH
			return 11
		case 3: // WEEK_OF_YEAR
			return 53
		case 4: // WEEK_OF_MONTH
			return 6
		case 5: // DAY_OF_MONTH
			return 31
		case 6: // DAY_OF_YEAR
			return 366
		case 7: // DAY_OF_WEEK
			return 7
		case 9: // AM_PM
			return 1
		case 10: // HOUR
			return 11
		case 11: // HOUR_OF_DAY
			return 23
		case 12, 13: // MINUTE, SECOND
			return 59
		case 14: // MILLISECOND
			return 999
		default:
			return 31
		}
	}
	for _, m := range []string{"getMaximum", "getActualMaximum", "getLeastMaximum"} {
		v.RegisterNative("Ljava/util/Calendar;", m, "(I)I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(calMax(args[0].Int())), nil
		})
	}
	v.RegisterNative("Ljava/util/Calendar;", "getMinimum", "(I)I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		switch args[0].Int() {
		case 1, 3, 5, 6, 7:
			return vm.IntVal(1), nil
		default:
			return vm.IntVal(0), nil
		}
	})

	iso3Langs := map[string]string{
		"en": "eng", "zh": "zho", "ms": "msa", "ta": "tam", "es": "spa", "fr": "fra",
		"de": "deu", "it": "ita", "pt": "por", "ru": "rus", "ja": "jpn", "ko": "kor",
		"ar": "ara", "hi": "hin", "id": "ind", "in": "ind", "th": "tha", "vi": "vie",
		"tr": "tur", "nl": "nld", "pl": "pol", "uk": "ukr", "he": "heb", "iw": "heb",
		"bn": "ben", "ur": "urd", "fa": "fas", "sw": "swa", "tl": "tgl", "fil": "fil",
	}
	iso3Countries := map[string]string{
		"US": "USA", "GB": "GBR", "SG": "SGP", "CN": "CHN", "TW": "TWN", "HK": "HKG",
		"MY": "MYS", "ID": "IDN", "IN": "IND", "JP": "JPN", "KR": "KOR", "AU": "AUS",
		"CA": "CAN", "DE": "DEU", "FR": "FRA", "ES": "ESP", "IT": "ITA", "BR": "BRA",
		"MX": "MEX", "RU": "RUS", "TH": "THA", "VN": "VNM", "PH": "PHL", "AE": "ARE",
		"SA": "SAU", "ZA": "ZAF", "NG": "NGA", "NZ": "NZL",
	}
	v.RegisterNative("Ljava/util/Locale;", "getISO3Language", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		langVal, _ := v.CallVirtual(self, "getLanguage", "()Ljava/lang/String;")
		lang := strings.ToLower(v.GoString(langVal.Ref))
		if iso3, ok := iso3Langs[lang]; ok {
			return vm.RefVal(v.NewString(iso3)), nil
		}
		if len(lang) == 3 {
			return vm.RefVal(v.NewString(lang)), nil
		}
		if lang == "" {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString("eng")), nil
	})
	v.RegisterNative("Ljava/util/Locale;", "getISO3Country", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		ctryVal, _ := v.CallVirtual(self, "getCountry", "()Ljava/lang/String;")
		ctry := strings.ToUpper(v.GoString(ctryVal.Ref))
		if iso3, ok := iso3Countries[ctry]; ok {
			return vm.RefVal(v.NewString(iso3)), nil
		}
		if len(ctry) == 3 {
			return vm.RefVal(v.NewString(ctry)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	for _, m := range []string{"pattern", "toString"} {
		v.RegisterNative("Ljava/util/regex/Pattern;", m, "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			if raw := self.GetField("_rawPattern").Ref; raw != nil {
				return vm.RefVal(raw), nil
			}
			if re, ok := self.Data.(*regexp.Regexp); ok && re != nil {
				return vm.RefVal(v.NewString(re.String())), nil
			}
			return vm.RefVal(v.NewString("")), nil
		})
	}

	// 7. java.text.BreakIterator
	const breakIterClass = "Ljava/text/BreakIterator;"
	v.RegisterHostClass(breakIterClass, "Ljava/lang/Object;", "Ljava/lang/Cloneable;")
	v.RegisterStaticField(breakIterClass, "DONE", "I", vm.IntVal(-1))
	getBI := func(self *vm.Object) *breakIterState {
		if st, ok := self.Data.(*breakIterState); ok && st != nil {
			return st
		}
		st := &breakIterState{}
		self.Data = st
		return st
	}
	stepNextU16 := func(u []uint16, pos int) int {
		if pos >= len(u) {
			return -1
		}
		i := pos
		if i+1 < len(u) && utf16.IsSurrogate(rune(u[i])) {
			i += 2
		} else {
			i++
		}
		// Keep variation selectors, skin-tone modifiers, combining marks, and ZWJ sequences attached.
		for i < len(u) {
			r := rune(u[i])
			step := 1
			if i+1 < len(u) && utf16.IsSurrogate(r) {
				r = utf16.DecodeRune(rune(u[i]), rune(u[i+1]))
				step = 2
			}
			if r == 0x200D { // ZWJ: include joiner + following base character
				i += step
				if i < len(u) {
					if i+1 < len(u) && utf16.IsSurrogate(rune(u[i])) {
						i += 2
					} else {
						i++
					}
				}
				continue
			}
			if (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0x1F3FB && r <= 0x1F3FF) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
				i += step
				continue
			}
			break
		}
		return i
	}
	for _, fac := range []string{"getCharacterInstance", "getWordInstance", "getLineInstance", "getSentenceInstance"} {
		v.RegisterNative(breakIterClass, fac, "()Ljava/text/BreakIterator;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObjectWithData(breakIterClass, &breakIterState{})), nil
		})
		v.RegisterNative(breakIterClass, fac, "(Ljava/util/Locale;)Ljava/text/BreakIterator;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObjectWithData(breakIterClass, &breakIterState{})), nil
		})
	}
	v.RegisterNative(breakIterClass, "setText", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		st.text = v.GoString(args[0].Ref)
		st.u16 = utf16.Encode([]rune(st.text))
		st.pos = 0
		return vm.NullVal(), nil
	})
	v.RegisterNative(breakIterClass, "setText", "(Ljava/text/CharacterIterator;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		st.text = v.GoString(args[0].Ref)
		st.u16 = utf16.Encode([]rune(st.text))
		st.pos = 0
		return vm.NullVal(), nil
	})
	v.RegisterNative(breakIterClass, "first", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		st.pos = 0
		return vm.IntVal(0), nil
	})
	v.RegisterNative(breakIterClass, "last", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		st.pos = len(st.u16)
		return vm.IntVal(int32(st.pos)), nil
	})
	v.RegisterNative(breakIterClass, "current", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getBI(self).pos)), nil
	})
	v.RegisterNative(breakIterClass, "next", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		nxt := stepNextU16(st.u16, st.pos)
		if nxt < 0 {
			st.pos = len(st.u16)
			return vm.IntVal(-1), nil
		}
		st.pos = nxt
		return vm.IntVal(int32(nxt)), nil
	})
	v.RegisterNative(breakIterClass, "next", "(I)I", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		steps := int(args[0].Int())
		for steps > 0 {
			nxt := stepNextU16(st.u16, st.pos)
			if nxt < 0 {
				st.pos = len(st.u16)
				return vm.IntVal(-1), nil
			}
			st.pos = nxt
			steps--
		}
		for steps < 0 {
			if st.pos <= 0 {
				st.pos = 0
				return vm.IntVal(-1), nil
			}
			prev := 0
			for cur := 0; cur < st.pos; {
				nxt := stepNextU16(st.u16, cur)
				if nxt < 0 || nxt >= st.pos {
					break
				}
				prev = nxt
				cur = nxt
			}
			st.pos = prev
			steps++
		}
		return vm.IntVal(int32(st.pos)), nil
	})
	v.RegisterNative(breakIterClass, "previous", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		if st.pos <= 0 {
			st.pos = 0
			return vm.IntVal(-1), nil
		}
		prev := 0
		for cur := 0; cur < st.pos; {
			nxt := stepNextU16(st.u16, cur)
			if nxt < 0 || nxt >= st.pos {
				break
			}
			prev = nxt
			cur = nxt
		}
		st.pos = prev
		return vm.IntVal(int32(prev)), nil
	})
	v.RegisterNative(breakIterClass, "following", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		off := int(args[0].Int())
		if off < 0 || off > len(st.u16) {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "offset out of bounds")
		}
		if off == len(st.u16) {
			st.pos = len(st.u16)
			return vm.IntVal(-1), nil
		}
		for cur := 0; cur <= len(st.u16); {
			nxt := stepNextU16(st.u16, cur)
			if nxt < 0 {
				st.pos = len(st.u16)
				return vm.IntVal(-1), nil
			}
			if nxt > off {
				st.pos = nxt
				return vm.IntVal(int32(nxt)), nil
			}
			cur = nxt
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative(breakIterClass, "preceding", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		off := int(args[0].Int())
		if off < 0 || off > len(st.u16) {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "offset out of bounds")
		}
		if off == 0 {
			st.pos = 0
			return vm.IntVal(-1), nil
		}
		prev := 0
		for cur := 0; cur < off; {
			nxt := stepNextU16(st.u16, cur)
			if nxt < 0 || nxt >= off {
				break
			}
			prev = nxt
			cur = nxt
		}
		st.pos = prev
		return vm.IntVal(int32(prev)), nil
	})
	v.RegisterNative(breakIterClass, "isBoundary", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getBI(self)
		off := int(args[0].Int())
		if off < 0 || off > len(st.u16) {
			return vm.BoolVal(false), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "offset out of bounds")
		}
		if off == 0 || off == len(st.u16) {
			return vm.BoolVal(true), nil
		}
		for cur := 0; cur < len(st.u16); {
			nxt := stepNextU16(st.u16, cur)
			if nxt < 0 || nxt > off {
				return vm.BoolVal(false), nil
			}
			if nxt == off {
				return vm.BoolVal(true), nil
			}
			cur = nxt
		}
		return vm.BoolVal(false), nil
	})

	// 8. StringBuilder.appendCodePoint, Float/Double.compare, Character.getDirectionality/isDefined, Cleaner
	for _, cls := range []string{"Ljava/lang/StringBuilder;", "Ljava/lang/StringBuffer;"} {
		target := cls
		v.RegisterNative(target, "appendCodePoint", "(I)"+target, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			cp := args[0].Int()
			if cp < 0 || cp > 0x10FFFF {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", strconv.Itoa(int(cp)))
			}
			sb, ok := self.Data.(*strings.Builder)
			if !ok || sb == nil {
				sb = &strings.Builder{}
				self.Data = sb
			}
			r := rune(cp)
			if !utf8.ValidRune(r) {
				r = utf8.RuneError
			}
			sb.WriteRune(r)
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Ljava/lang/Float;", "compare", "(FF)I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f1, f2 := float64(args[0].Float()), float64(args[1].Float())
		if f1 < f2 {
			return vm.IntVal(-1), nil
		}
		if f1 > f2 {
			return vm.IntVal(1), nil
		}
		b1 := math.Float32bits(args[0].Float())
		b2 := math.Float32bits(args[1].Float())
		if b1 == b2 {
			return vm.IntVal(0), nil
		}
		if math.IsNaN(f1) && math.IsNaN(f2) {
			return vm.IntVal(0), nil
		}
		if math.IsNaN(f1) {
			return vm.IntVal(1), nil
		}
		if math.IsNaN(f2) {
			return vm.IntVal(-1), nil
		}
		if int32(b1) < int32(b2) {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compare", "(DD)I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d1, d2 := args[0].Double(), args[1].Double()
		if d1 < d2 {
			return vm.IntVal(-1), nil
		}
		if d1 > d2 {
			return vm.IntVal(1), nil
		}
		b1 := math.Float64bits(d1)
		b2 := math.Float64bits(d2)
		if b1 == b2 || (math.IsNaN(d1) && math.IsNaN(d2)) {
			return vm.IntVal(0), nil
		}
		if math.IsNaN(d1) {
			return vm.IntVal(1), nil
		}
		if math.IsNaN(d2) {
			return vm.IntVal(-1), nil
		}
		if int64(b1) < int64(b2) {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(1), nil
	})
	charDir := func(cp int32) int32 {
		r := rune(cp)
		if r < 0 || r > 0x10FFFF {
			return -1
		}
		switch {
		case unicode.In(r, unicode.Arabic):
			return 2 // DIRECTIONALITY_RIGHT_TO_LEFT_ARABIC
		case unicode.In(r, unicode.Hebrew, unicode.Thaana, unicode.Syriac):
			return 1 // DIRECTIONALITY_RIGHT_TO_LEFT
		case unicode.IsDigit(r):
			return 3 // DIRECTIONALITY_EUROPEAN_NUMBER
		case unicode.IsSpace(r):
			return 12 // DIRECTIONALITY_WHITESPACE
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			return 13 // DIRECTIONALITY_OTHER_NEUTRALS
		default:
			return 0 // DIRECTIONALITY_LEFT_TO_RIGHT
		}
	}
	v.RegisterNative("Ljava/lang/Character;", "getDirectionality", "(I)B", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(charDir(args[0].Int())), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "getDirectionality", "(C)B", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(charDir(args[0].Int() & 0xffff)), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isDefined", "(I)Z", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cp := args[0].Int()
		return vm.BoolVal(cp >= 0 && cp <= 0x10FFFF && (unicode.IsGraphic(rune(cp)) || unicode.IsControl(rune(cp)) || unicode.IsSpace(rune(cp)))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isDefined", "(C)Z", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cp := args[0].Int() & 0xffff
		return vm.BoolVal(unicode.IsGraphic(rune(cp)) || unicode.IsControl(rune(cp)) || unicode.IsSpace(rune(cp))), nil
	})

	const cleanerClass = "Ljava/lang/ref/Cleaner;"
	const cleanableClass = "Ljava/lang/ref/Cleaner$Cleanable;"
	v.RegisterHostClass(cleanerClass, "Ljava/lang/Object;")
	v.RegisterHostClass(cleanableClass, "Ljava/lang/Object;")
	v.RegisterNative(cleanerClass, "create", "()Ljava/lang/ref/Cleaner;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(cleanerClass)), nil
	})
	v.RegisterNative(cleanerClass, "create", "(Ljava/util/concurrent/ThreadFactory;)Ljava/lang/ref/Cleaner;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(cleanerClass)), nil
	})
	v.RegisterNative(cleanerClass, "register", "(Ljava/lang/Object;Ljava/lang/Runnable;)Ljava/lang/ref/Cleaner$Cleanable;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := v.NewObject(cleanableClass)
		c.SetField("_action", args[1])
		return vm.RefVal(c), nil
	})
	v.RegisterNative(cleanableClass, "clean", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if act := self.GetField("_action").Ref; act != nil {
			self.SetField("_action", vm.NullVal())
			_, _ = v.CallVirtual(act, "run", "()V")
		}
		return vm.NullVal(), nil
	})

	// 9. java.security.AlgorithmParameters & MessageDigest.getDigestLength
	const algParamsClass = "Ljava/security/AlgorithmParameters;"
	v.RegisterHostClass(algParamsClass, "Ljava/lang/Object;")
	v.RegisterNative(algParamsClass, "getInstance", "", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		obj := v.NewObject(algParamsClass)
		if len(args) > 0 && args[0].Ref != nil {
			obj.SetField("_alg", args[0])
		}
		return vm.RefVal(obj), nil
	})
	v.RegisterNative(algParamsClass, "init", "", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if args[0].Ref.Class != nil && args[0].Ref.Class.Descriptor == "[B" {
				self.SetField("_encoded", args[0])
			} else {
				self.SetField("_spec", args[0])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(algParamsClass, "getParameterSpec", "(Ljava/lang/Class;)Ljava/security/spec/AlgorithmParameterSpec;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if sp := self.GetField("_spec").Ref; sp != nil {
			return vm.RefVal(sp), nil
		}
		if args[0].Ref != nil {
			desc := classObjDescriptor(v, args[0].Ref)
			if strings.HasPrefix(desc, "L") {
				return vm.RefVal(v.NewObject(desc)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(algParamsClass, "getEncoded", "", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if enc := self.GetField("_encoded").Ref; enc != nil {
			return vm.RefVal(enc), nil
		}
		return vm.RefVal(v.NewByteArray([]byte{0x05, 0x00})), nil
	})
	v.RegisterNative(algParamsClass, "getAlgorithm", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if alg := self.GetField("_alg").Ref; alg != nil {
			return vm.RefVal(alg), nil
		}
		return vm.RefVal(v.NewString("AES")), nil
	})
	v.RegisterNative(algParamsClass, "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if alg := self.GetField("_alg").Ref; alg != nil {
			return vm.RefVal(alg), nil
		}
		return vm.RefVal(v.NewString("AlgorithmParameters")), nil
	})

	v.RegisterNative("Ljava/security/MessageDigest;", "getDigestLength", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && h != nil {
			return vm.IntVal(int32(h.Size())), nil
		}
		return vm.IntVal(32), nil
	})

	// 10. sun.misc.Unsafe.getUnsafe() & Android ART THE_ONE alias (reusing jdk_util_io.go's theUnsafe)
	const unsafeClass = "Lsun/misc/Unsafe;"
	existingUnsafe := v.GetStaticField(unsafeClass, "theUnsafe").Ref
	if existingUnsafe == nil {
		existingUnsafe = v.NewObject(unsafeClass)
		v.RegisterStaticField(unsafeClass, "theUnsafe", unsafeClass, vm.RefVal(existingUnsafe))
	}
	v.RegisterStaticField(unsafeClass, "THE_ONE", unsafeClass, vm.RefVal(existingUnsafe))
	v.RegisterNative(unsafeClass, "getUnsafe", "()Lsun/misc/Unsafe;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(existingUnsafe), nil
	})

	// 11. Android Uri extras, Settings$System & ContactsContract URIs, MimeTypeMap, ParcelUuid, Bundle.EMPTY, Os.sysconf, ClipData, TextUtils
	const uriClass = "Landroid/net/Uri;"
	newUri := func(raw string) *vm.Object {
		return v.NewObjectWithData(uriClass, raw)
	}
	uriStr := func(o *vm.Object) string {
		if o == nil {
			return ""
		}
		if s, ok := o.Data.(string); ok {
			return s
		}
		res, _ := v.CallVirtual(o, "toString", "()Ljava/lang/String;")
		return v.GoString(res.Ref)
	}
	v.RegisterStaticField(uriClass, "EMPTY", uriClass, vm.RefVal(newUri("")))
	v.RegisterNative(uriClass, "withAppendedPath", "(Landroid/net/Uri;Ljava/lang/String;)Landroid/net/Uri;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Base URI is null")
		}
		base := strings.TrimRight(uriStr(args[0].Ref), "/")
		seg := strings.TrimLeft(v.GoString(args[1].Ref), "/")
		if seg == "" {
			return vm.RefVal(newUri(base)), nil
		}
		return vm.RefVal(newUri(base + "/" + seg)), nil
	})
	v.RegisterNative(uriClass, "fromFile", "(Ljava/io/File;)Landroid/net/Uri;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "file is null")
		}
		pVal, _ := v.CallVirtual(args[0].Ref, "getAbsolutePath", "()Ljava/lang/String;")
		p := v.GoString(pVal.Ref)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return vm.RefVal(newUri("file://" + p)), nil
	})
	v.RegisterNative(uriClass, "fromParts", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Landroid/net/Uri;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		scheme := v.GoString(args[0].Ref)
		ssp := v.GoString(args[1].Ref)
		frag := v.GoString(args[2].Ref)
		s := scheme + ":" + ssp
		if args[2].Ref != nil && frag != "" {
			s += "#" + frag
		}
		return vm.RefVal(newUri(s)), nil
	})
	v.RegisterNative(uriClass, "isOpaque", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		raw := uriStr(self)
		colon := strings.IndexByte(raw, ':')
		return vm.BoolVal(colon > 0 && (colon+1 >= len(raw) || raw[colon+1] != '/')), nil
	})
	v.RegisterNative(uriClass, "isHierarchical", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		raw := uriStr(self)
		colon := strings.IndexByte(raw, ':')
		return vm.BoolVal(colon < 0 || (colon+1 < len(raw) && raw[colon+1] == '/')), nil
	})
	v.RegisterNative(uriClass, "getUserInfo", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if u, err := url.Parse(uriStr(self)); err == nil && u.User != nil {
			return vm.RefVal(v.NewString(u.User.String())), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(uriClass, "getPort", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if u, err := url.Parse(uriStr(self)); err == nil && u.Port() != "" {
			if p, perr := strconv.Atoi(u.Port()); perr == nil {
				return vm.IntVal(int32(p)), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative(uriClass, "getQuery", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		raw := uriStr(self)
		if u, err := url.Parse(raw); err == nil && (u.RawQuery != "" || strings.Contains(raw, "?")) {
			q, qerr := url.QueryUnescape(u.RawQuery)
			if qerr != nil {
				q = u.RawQuery
			}
			return vm.RefVal(v.NewString(q)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(uriClass, "getEncodedQuery", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		raw := uriStr(self)
		if u, err := url.Parse(raw); err == nil && (u.RawQuery != "" || strings.Contains(raw, "?")) {
			return vm.RefVal(v.NewString(u.RawQuery)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(uriClass, "getLastPathSegment", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if u, err := url.Parse(uriStr(self)); err == nil && u.Path != "" {
			trimmed := strings.Trim(u.Path, "/")
			if trimmed == "" {
				return vm.NullVal(), nil
			}
			segs := strings.Split(trimmed, "/")
			return vm.RefVal(v.NewString(segs[len(segs)-1])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(uriClass, "getPathSegments", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		var items []*vm.Object
		if u, err := url.Parse(uriStr(self)); err == nil && u.Path != "" {
			trimmed := strings.Trim(u.Path, "/")
			if trimmed != "" {
				for _, seg := range strings.Split(trimmed, "/") {
					items = append(items, v.NewString(seg))
				}
			}
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative(uriClass, "getQueryParameterNames", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		setObj := v.NewObject("Ljava/util/LinkedHashSet;")
		var items []*vm.Object
		if u, err := url.Parse(uriStr(self)); err == nil && u.RawQuery != "" {
			seen := make(map[string]bool)
			for _, part := range strings.Split(u.RawQuery, "&") {
				if part == "" {
					continue
				}
				k := part
				if eq := strings.IndexByte(part, '='); eq >= 0 {
					k = part[:eq]
				}
				if dk, err := url.QueryUnescape(k); err == nil {
					k = dk
				}
				if !seen[k] {
					seen[k] = true
					items = append(items, v.NewString(k))
				}
			}
		}
		setObj.Data = &javaList{items: items, ownerObj: setObj}
		return vm.RefVal(setObj), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getAuthority", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		sVal, _ := v.CallVirtual(self, "toString", "()Ljava/lang/String;")
		if u, err := url.Parse(v.GoString(sVal.Ref)); err == nil && u.Host != "" {
			return vm.RefVal(v.NewString(u.Host)), nil
		}
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Landroid/provider/Settings$System;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/provider/Settings$System;", "CONTENT_URI", uriClass, vm.RefVal(newUri("content://settings/system")))
	v.RegisterStaticField("Landroid/provider/Settings$System;", "DEFAULT_NOTIFICATION_URI", uriClass, vm.RefVal(newUri("content://settings/system/notification_sound")))
	v.RegisterStaticField("Landroid/provider/Settings$System;", "DEFAULT_RINGTONE_URI", uriClass, vm.RefVal(newUri("content://settings/system/ringtone")))
	v.RegisterStaticField("Landroid/provider/Settings$System;", "DEFAULT_ALARM_ALERT_URI", uriClass, vm.RefVal(newUri("content://settings/system/alarm_alert")))

	v.RegisterHostClass("Landroid/provider/ContactsContract;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/provider/ContactsContract;", "AUTHORITY", "Ljava/lang/String;", vm.RefVal(v.NewString("com.android.contacts")))
	v.RegisterStaticField("Landroid/provider/ContactsContract;", "AUTHORITY_URI", uriClass, vm.RefVal(newUri("content://com.android.contacts")))
	for _, pair := range [][2]string{
		{"Landroid/provider/ContactsContract$Contacts;", "content://com.android.contacts/contacts"},
		{"Landroid/provider/ContactsContract$RawContacts;", "content://com.android.contacts/raw_contacts"},
		{"Landroid/provider/ContactsContract$Data;", "content://com.android.contacts/data"},
		{"Landroid/provider/ContactsContract$CommonDataKinds$Phone;", "content://com.android.contacts/data/phones"},
		{"Landroid/provider/ContactsContract$CommonDataKinds$Email;", "content://com.android.contacts/data/emails"},
		{"Landroid/provider/ContactsContract$PhoneLookup;", "content://com.android.contacts/phone_lookup"},
	} {
		v.RegisterHostClass(pair[0], "Ljava/lang/Object;")
		v.RegisterStaticField(pair[0], "CONTENT_URI", uriClass, vm.RefVal(newUri(pair[1])))
		v.RegisterStaticField(pair[0], "CONTENT_FILTER_URI", uriClass, vm.RefVal(newUri(pair[1]+"/filter")))
	}

	// MimeTypeMap
	const mimeMapClass = "Landroid/webkit/MimeTypeMap;"
	v.RegisterHostClass(mimeMapClass, "Ljava/lang/Object;")
	mimeSingleton := v.NewObject(mimeMapClass)
	extToMime := map[string]string{
		"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
		"webp": "image/webp", "bmp": "image/bmp", "svg": "image/svg+xml",
		"mp4": "video/mp4", "3gp": "video/3gpp", "webm": "video/webm", "mkv": "video/x-matroska",
		"mp3": "audio/mpeg", "m4a": "audio/mp4", "aac": "audio/aac", "ogg": "audio/ogg",
		"opus": "audio/ogg", "wav": "audio/x-wav", "amr": "audio/amr",
		"pdf": "application/pdf", "json": "application/json", "xml": "text/xml",
		"txt": "text/plain", "html": "text/html", "htm": "text/html", "csv": "text/csv",
		"zip": "application/zip", "apk": "application/vnd.android.package-archive",
		"vcf": "text/x-vcard",
	}
	mimeToExt := map[string]string{
		"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp",
		"video/mp4": "mp4", "video/3gpp": "3gp", "video/webm": "webm",
		"audio/mpeg": "mp3", "audio/mp4": "m4a", "audio/aac": "aac", "audio/ogg": "ogg",
		"audio/x-wav": "wav", "audio/wav": "wav", "application/pdf": "pdf",
		"application/json": "json", "text/plain": "txt", "text/html": "html",
		"application/zip": "zip", "text/x-vcard": "vcf",
	}
	v.RegisterNative(mimeMapClass, "getSingleton", "()Landroid/webkit/MimeTypeMap;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mimeSingleton), nil
	})
	v.RegisterNative(mimeMapClass, "getMimeTypeFromExtension", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v.GoString(args[0].Ref)), "."))
		if m, ok := extToMime[ext]; ok {
			return vm.RefVal(v.NewString(m)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(mimeMapClass, "getExtensionFromMimeType", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mt := strings.ToLower(strings.TrimSpace(v.GoString(args[0].Ref)))
		if semi := strings.IndexByte(mt, ';'); semi >= 0 {
			mt = strings.TrimSpace(mt[:semi])
		}
		if ext, ok := mimeToExt[mt]; ok {
			return vm.RefVal(v.NewString(ext)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(mimeMapClass, "hasMimeType", "(Ljava/lang/String;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := mimeToExt[strings.ToLower(strings.TrimSpace(v.GoString(args[0].Ref)))]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative(mimeMapClass, "hasExtension", "(Ljava/lang/String;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := extToMime[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v.GoString(args[0].Ref)), "."))]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative(mimeMapClass, "getFileExtensionFromUrl", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := v.GoString(args[0].Ref)
		if q := strings.IndexAny(u, "?#"); q >= 0 {
			u = u[:q]
		}
		ext := strings.TrimPrefix(path.Ext(u), ".")
		return vm.RefVal(v.NewString(ext)), nil
	})

	// ParcelUuid & Bundle.EMPTY & Os.sysconf
	const parcelUuidClass = "Landroid/os/ParcelUuid;"
	v.RegisterHostClass(parcelUuidClass, "Ljava/lang/Object;", "Landroid/os/Parcelable;")
	v.RegisterNative(parcelUuidClass, "<init>", "(Ljava/util/UUID;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_uuid", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(parcelUuidClass, "fromString", "(Ljava/lang/String;)Landroid/os/ParcelUuid;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		uVal, exc := v.CallStatic("Ljava/util/UUID;", "fromString", "(Ljava/lang/String;)Ljava/util/UUID;", args[0])
		if exc != nil {
			return vm.NullVal(), exc
		}
		pu := v.NewObject(parcelUuidClass)
		pu.SetField("_uuid", uVal)
		return vm.RefVal(pu), nil
	})
	v.RegisterNative(parcelUuidClass, "getUuid", "()Ljava/util/UUID;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_uuid"), nil
	})
	v.RegisterNative(parcelUuidClass, "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if u := self.GetField("_uuid").Ref; u != nil {
			return v.CallVirtual(u, "toString", "()Ljava/lang/String;")
		}
		return vm.RefVal(v.NewString("00000000-0000-0000-0000-000000000000")), nil
	})
	v.RegisterNative(parcelUuidClass, "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class != self.Class {
			return vm.BoolVal(false), nil
		}
		u1, u2 := self.GetField("_uuid").Ref, args[0].Ref.GetField("_uuid").Ref
		if u1 == u2 {
			return vm.BoolVal(true), nil
		}
		if u1 == nil || u2 == nil {
			return vm.BoolVal(false), nil
		}
		return v.CallVirtual(u1, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(u2))
	})
	v.RegisterNative(parcelUuidClass, "hashCode", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if u := self.GetField("_uuid").Ref; u != nil {
			return v.CallVirtual(u, "hashCode", "()I")
		}
		return vm.IntVal(0), nil
	})

	if v.GetStaticField("Landroid/os/Bundle;", "EMPTY").Ref == nil {
		emptyBundle := v.NewObject("Landroid/os/Bundle;")
		v.RegisterStaticField("Landroid/os/Bundle;", "EMPTY", "Landroid/os/Bundle;", vm.RefVal(emptyBundle))
	}
	v.RegisterHostClass("Landroid/system/Os;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/system/Os;", "sysconf", "(I)J", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		switch args[0].Int() {
		case 8, 30, 40: // _SC_PAGESIZE
			return vm.LongVal(4096), nil
		case 2, 100: // _SC_CLK_TCK
			return vm.LongVal(100), nil
		case 83, 84, 96, 97: // _SC_NPROCESSORS_CONF / ONLN
			return vm.LongVal(8), nil
		default:
			return vm.LongVal(1024), nil
		}
	})

	// ClipData, ClipData$Item, ClipDescription & ClipboardManager
	const clipDataClass = "Landroid/content/ClipData;"
	const clipItemClass = "Landroid/content/ClipData$Item;"
	const clipDescClass = "Landroid/content/ClipDescription;"
	const clipMgrClass = "Landroid/content/ClipboardManager;"
	const legacyClipMgrClass = "Landroid/text/ClipboardManager;"
	v.RegisterHostClass(clipDataClass, "Ljava/lang/Object;", "Landroid/os/Parcelable;")
	v.RegisterHostClass(clipItemClass, "Ljava/lang/Object;")
	v.RegisterHostClass(clipDescClass, "Ljava/lang/Object;", "Landroid/os/Parcelable;")
	v.RegisterHostClass(clipMgrClass, "Ljava/lang/Object;")
	v.RegisterHostClass(legacyClipMgrClass, "Ljava/lang/Object;")
	makeClipDesc := func(label vm.Val, mimes []string) *vm.Object {
		desc := v.NewObject(clipDescClass)
		desc.SetField("_label", label)
		desc.Data = mimes
		return desc
	}
	makePlainTextClip := func(label, text string) *vm.Object {
		cd := v.NewObject(clipDataClass)
		it := v.NewObject(clipItemClass)
		it.SetField("_text", vm.RefVal(v.NewString(text)))
		labelVal := vm.RefVal(v.NewString(label))
		cd.SetField("_label", labelVal)
		cd.SetField("_desc", vm.RefVal(makeClipDesc(labelVal, []string{"text/plain"})))
		cd.Data = []*vm.Object{it}
		return cd
	}
	v.RegisterNative(clipDescClass, "getLabel", "()Ljava/lang/CharSequence;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_label"), nil
	})
	v.RegisterNative(clipDescClass, "getMimeTypeCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if mimes, ok := self.Data.([]string); ok {
			return vm.IntVal(int32(len(mimes))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative(clipDescClass, "getMimeType", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if mimes, ok := self.Data.([]string); ok && idx >= 0 && idx < len(mimes) {
			return vm.RefVal(v.NewString(mimes[idx])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipDescClass, "hasMimeType", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := v.GoString(args[0].Ref)
		if mimes, ok := self.Data.([]string); ok {
			for _, m := range mimes {
				if m == want || (strings.HasSuffix(want, "/*") && strings.HasPrefix(m, strings.TrimSuffix(want, "*"))) {
					return vm.BoolVal(true), nil
				}
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative(clipItemClass, "<init>", "(Ljava/lang/CharSequence;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_text", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipItemClass, "<init>", "(Ljava/lang/CharSequence;Ljava/lang/String;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_text", args[0])
		self.SetField("_html", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipItemClass, "<init>", "(Landroid/content/Intent;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_intent", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipItemClass, "<init>", "(Landroid/net/Uri;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_uri", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipItemClass, "getText", "()Ljava/lang/CharSequence;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_text"), nil
	})
	v.RegisterNative(clipItemClass, "getHtmlText", "()Ljava/lang/String;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_html"), nil
	})
	v.RegisterNative(clipItemClass, "getIntent", "()Landroid/content/Intent;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_intent"), nil
	})
	v.RegisterNative(clipItemClass, "getUri", "()Landroid/net/Uri;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_uri"), nil
	})
	v.RegisterNative(clipItemClass, "coerceToText", "(Landroid/content/Context;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if t := self.GetField("_text"); t.Ref != nil {
			return t, nil
		}
		if u := self.GetField("_uri"); u.Ref != nil {
			if s, exc := v.CallVirtual(u.Ref, "toString", "()Ljava/lang/String;"); exc == nil && s.Ref != nil {
				return s, nil
			}
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative(clipDataClass, "newPlainText", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Landroid/content/ClipData;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd := v.NewObject(clipDataClass)
		it := v.NewObject(clipItemClass)
		it.SetField("_text", args[1])
		cd.SetField("_label", args[0])
		cd.SetField("_desc", vm.RefVal(makeClipDesc(args[0], []string{"text/plain"})))
		cd.Data = []*vm.Object{it}
		return vm.RefVal(cd), nil
	})
	v.RegisterNative(clipDataClass, "newHtmlText", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;Ljava/lang/String;)Landroid/content/ClipData;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd := v.NewObject(clipDataClass)
		it := v.NewObject(clipItemClass)
		it.SetField("_text", args[1])
		it.SetField("_html", args[2])
		cd.SetField("_label", args[0])
		cd.SetField("_desc", vm.RefVal(makeClipDesc(args[0], []string{"text/html", "text/plain"})))
		cd.Data = []*vm.Object{it}
		return vm.RefVal(cd), nil
	})
	v.RegisterNative(clipDataClass, "newIntent", "(Ljava/lang/CharSequence;Landroid/content/Intent;)Landroid/content/ClipData;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd := v.NewObject(clipDataClass)
		it := v.NewObject(clipItemClass)
		it.SetField("_intent", args[1])
		cd.SetField("_label", args[0])
		cd.SetField("_desc", vm.RefVal(makeClipDesc(args[0], []string{"text/vnd.android.intent"})))
		cd.Data = []*vm.Object{it}
		return vm.RefVal(cd), nil
	})
	v.RegisterNative(clipDataClass, "newRawUri", "(Ljava/lang/CharSequence;Landroid/net/Uri;)Landroid/content/ClipData;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd := v.NewObject(clipDataClass)
		it := v.NewObject(clipItemClass)
		it.SetField("_uri", args[1])
		cd.SetField("_label", args[0])
		cd.SetField("_desc", vm.RefVal(makeClipDesc(args[0], []string{"text/uri-list"})))
		cd.Data = []*vm.Object{it}
		return vm.RefVal(cd), nil
	})
	v.RegisterNative(clipDataClass, "addItem", "(Landroid/content/ClipData$Item;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			items, _ := self.Data.([]*vm.Object)
			self.Data = append(items, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipDataClass, "getDescription", "()Landroid/content/ClipDescription;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if d := self.GetField("_desc"); d.Ref != nil {
			return d, nil
		}
		return vm.RefVal(makeClipDesc(self.GetField("_label"), []string{"text/plain"})), nil
	})
	v.RegisterNative(clipDataClass, "getItemCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if items, ok := self.Data.([]*vm.Object); ok {
			return vm.IntVal(int32(len(items))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative(clipDataClass, "getItemAt", "(I)Landroid/content/ClipData$Item;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if items, ok := self.Data.([]*vm.Object); ok && idx >= 0 && idx < len(items) {
			return vm.RefVal(items[idx]), nil
		}
		return vm.NullVal(), nil
	})
	setClipboardText := func(text string) {
		e.SetClipboard(text)
		if e.OnClipboardWrite != nil {
			e.OnClipboardWrite(text)
		}
	}
	extractCharSeqText := func(v *vm.VM, obj *vm.Object) string {
		if obj == nil {
			return ""
		}
		if s := v.GoString(obj); s != "" || obj.Class == nil || obj.Class.Descriptor == "Ljava/lang/String;" {
			return s
		}
		if res, exc := v.CallVirtual(obj, "toString", "()Ljava/lang/String;"); exc == nil && res.Ref != nil {
			return v.GoString(res.Ref)
		}
		return ""
	}
	v.RegisterNative(clipMgrClass, "setPrimaryClip", "(Landroid/content/ClipData;)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cd := args[0].Ref
		if cd == nil {
			setClipboardText("")
			return vm.NullVal(), nil
		}
		text := ""
		if items, ok := cd.Data.([]*vm.Object); ok && len(items) > 0 && items[0] != nil {
			if tv := items[0].GetField("_text"); tv.Ref != nil {
				text = extractCharSeqText(v, tv.Ref)
			} else if uv := items[0].GetField("_uri"); uv.Ref != nil {
				text = extractCharSeqText(v, uv.Ref)
			}
		}
		setClipboardText(text)
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipMgrClass, "getPrimaryClip", "()Landroid/content/ClipData;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		clip := e.GetClipboard()
		if clip == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(makePlainTextClip("clipboard", clip)), nil
	})
	v.RegisterNative(clipMgrClass, "hasPrimaryClip", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.GetClipboard() != ""), nil
	})
	v.RegisterNative(clipMgrClass, "getPrimaryClipDescription", "()Landroid/content/ClipDescription;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if e.GetClipboard() == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(makeClipDesc(vm.RefVal(v.NewString("clipboard")), []string{"text/plain"})), nil
	})
	v.RegisterNative(clipMgrClass, "clearPrimaryClip", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		setClipboardText("")
		return vm.NullVal(), nil
	})
	for _, cls := range []string{clipMgrClass, legacyClipMgrClass} {
		v.RegisterNative(cls, "getText", "()Ljava/lang/CharSequence;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			clip := e.GetClipboard()
			if clip == "" {
				return vm.NullVal(), nil
			}
			return vm.RefVal(v.NewString(clip)), nil
		})
		v.RegisterNative(cls, "setText", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			setClipboardText(extractCharSeqText(v, args[0].Ref))
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "hasText", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(e.GetClipboard() != ""), nil
		})
	}
	v.RegisterNative(clipMgrClass, "addPrimaryClipChangedListener", "(Landroid/content/ClipboardManager$OnPrimaryClipChangedListener;)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(clipMgrClass, "removePrimaryClipChangedListener", "(Landroid/content/ClipboardManager$OnPrimaryClipChangedListener;)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// TextUtils extras (concat, split, htmlEncode, ellipsize) + Path.rLineTo + ColorMatrix.setSaturation + TransitionSet.setDuration
	v.RegisterNative("Landroid/text/TextUtils;", "concat", "([Ljava/lang/CharSequence;)Ljava/lang/CharSequence;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		var sb strings.Builder
		for _, r := range args[0].Ref.Refs() {
			if r != nil {
				sb.WriteString(v.GoString(r))
			}
		}
		return vm.RefVal(v.NewString(sb.String())), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "split", "(Ljava/lang/String;Ljava/lang/String;)[Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		if s == "" {
			return vm.RefVal(v.NewArray("[Ljava/lang/String;", 0)), nil
		}
		pat := v.GoString(args[1].Ref)
		var parts []string
		if re, err := regexp.Compile(pat); err == nil {
			parts = re.Split(s, -1)
		} else {
			parts = strings.Split(s, pat)
		}
		arr := v.NewArray("[Ljava/lang/String;", len(parts))
		for i, p := range parts {
			arr.Refs()[i] = v.NewString(p)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "htmlEncode", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(html.EscapeString(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "ellipsize", "", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			return args[0], nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/graphics/Path;", "rLineTo", "(FF)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/graphics/ColorMatrix;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/ColorMatrix;", "setSaturation", "(F)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/transition/Transition;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/transition/TransitionSet;", "Landroid/transition/Transition;")
	v.RegisterNative("Landroid/transition/TransitionSet;", "setDuration", "(J)Landroid/transition/TransitionSet;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/animation/Animator;", "setInterpolator", "(Landroid/animation/TimeInterpolator;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 {
			self.SetField("interpolator", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/Animator;", "getInterpolator", "()Landroid/animation/TimeInterpolator;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if ip := self.GetField("interpolator").Ref; ip != nil {
				return vm.RefVal(ip), nil
			}
			if ip := self.GetField("_interpolator").Ref; ip != nil {
				return vm.RefVal(ip), nil
			}
		}
		return vm.RefVal(v.NewObject("Landroid/view/animation/LinearInterpolator;")), nil
	})
	v.RegisterHostClass("Landroid/view/accessibility/AccessibilityNodeInfo$AccessibilityAction;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/accessibility/AccessibilityNodeInfo$AccessibilityAction;", "<init>", "(ILjava/lang/CharSequence;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_id", args[0])
		self.SetField("_label", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/accessibility/AccessibilityNodeInfo$AccessibilityAction;", "getId", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_id"), nil
	})

	// 12. Standard Android Host Enums (preserving any already-registered constant objects)
	ensureHostEnum := func(classDesc string, names []string) {
		enumSuper := v.ResolveClass("Ljava/lang/Enum;")
		rc := v.RegisterHostClass(classDesc, "Ljava/lang/Enum;")
		if rc != nil && enumSuper != nil {
			rc.Super = enumSuper
		}
		values := make([]*vm.Object, len(names))
		for i, name := range names {
			obj := v.GetStaticField(classDesc, name).Ref
			if obj == nil {
				obj = v.NewObject(classDesc)
			}
			if rc != nil {
				obj.Class = rc
			}
			obj.SetField("ordinal", vm.IntVal(int32(i)))
			obj.SetField("name", vm.RefVal(v.NewString(name)))
			v.RegisterStaticField(classDesc, name, classDesc, vm.RefVal(obj))
			values[i] = obj
		}
		v.RegisterNative(classDesc, "values", "()["+classDesc, func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			arr := v.NewArray("["+classDesc, len(values))
			copy(arr.Refs(), values)
			return vm.RefVal(arr), nil
		})
		v.RegisterNative(classDesc, "valueOf", "(Ljava/lang/String;)"+classDesc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "enum name is null")
			}
			want := v.GoString(args[0].Ref)
			for i, n := range names {
				if n == want {
					return vm.RefVal(values[i]), nil
				}
			}
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", want)
		})
	}

	ensureHostEnum("Landroid/util/JsonToken;", []string{
		"BEGIN_ARRAY", "END_ARRAY", "BEGIN_OBJECT", "END_OBJECT",
		"NAME", "STRING", "NUMBER", "BOOLEAN", "NULL", "END_DOCUMENT",
	})
	ensureHostEnum("Landroid/graphics/Bitmap$Config;", []string{
		"ALPHA_8", "RGB_565", "ARGB_4444", "ARGB_8888", "RGBA_F16", "HARDWARE", "RGBA_1010102",
	})
	ensureHostEnum("Landroid/graphics/Bitmap$CompressFormat;", []string{
		"JPEG", "PNG", "WEBP", "WEBP_LOSSY", "WEBP_LOSSLESS",
	})
	ensureHostEnum("Landroid/text/Layout$Alignment;", []string{
		"ALIGN_NORMAL", "ALIGN_OPPOSITE", "ALIGN_CENTER", "ALIGN_LEFT", "ALIGN_RIGHT",
	})
	ensureHostEnum("Landroid/text/TextUtils$TruncateAt;", []string{
		"START", "MIDDLE", "END", "MARQUEE", "END_SMALL",
	})
	ensureHostEnum("Landroid/graphics/Paint$Style;", []string{
		"FILL", "STROKE", "FILL_AND_STROKE",
	})
	ensureHostEnum("Landroid/graphics/Paint$Cap;", []string{
		"BUTT", "ROUND", "SQUARE",
	})
	ensureHostEnum("Landroid/graphics/Paint$Join;", []string{
		"MITER", "ROUND", "BEVEL",
	})
	ensureHostEnum("Landroid/graphics/Paint$Align;", []string{
		"LEFT", "CENTER", "RIGHT",
	})
	ensureHostEnum("Landroid/widget/ImageView$ScaleType;", []string{
		"MATRIX", "FIT_XY", "FIT_START", "FIT_CENTER", "FIT_END", "CENTER", "CENTER_CROP", "CENTER_INSIDE",
	})

	// 13. android.view.Menu, MenuItem, SubMenu, and MenuInflater
	e.registerAndroidMenus()

	// 14. UserHandle, Process.myUserHandle, UserManager serials, InstallSourceInfo, Window bar colors, AlarmManager
	const userHandleClass = "Landroid/os/UserHandle;"
	v.RegisterHostClass(userHandleClass, "Ljava/lang/Object;", "Landroid/os/Parcelable;")
	newUserHandle := func(id int32) *vm.Object {
		u := v.NewObject(userHandleClass)
		u.SetField("_id", vm.IntVal(id))
		return u
	}
	v.RegisterNative(userHandleClass, "<init>", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_id", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(userHandleClass, "myUserId", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative(userHandleClass, "getUserHandleForUid", "(I)"+userHandleClass, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newUserHandle(args[0].Int() / 100000)), nil
	})
	v.RegisterNative(userHandleClass, "getIdentifier", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_id"), nil
	})
	v.RegisterNative(userHandleClass, "hashCode", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_id"), nil
	})
	v.RegisterNative(userHandleClass, "equals", "(Ljava/lang/Object;)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		return vm.BoolVal(o != nil && o.Class == self.Class && o.GetField("_id").Int() == self.GetField("_id").Int()), nil
	})
	v.RegisterNative(userHandleClass, "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(fmt.Sprintf("UserHandle{%d}", self.GetField("_id").Int()))), nil
	})
	v.RegisterNative(userHandleClass, "describeContents", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative(userHandleClass, "writeToParcel", "(Landroid/os/Parcel;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			_, _ = v.CallVirtual(args[0].Ref, "writeInt", "(I)V", self.GetField("_id"))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Process;", "myUserHandle", "()"+userHandleClass, func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newUserHandle(0)), nil
	})
	v.RegisterNative("Landroid/os/UserManager;", "getSerialNumberForUser", "("+userHandleClass+")J", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			return vm.LongVal(int64(args[0].Ref.GetField("_id").Int())), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/os/UserManager;", "getUserForSerialNumber", "(J)"+userHandleClass, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newUserHandle(int32(args[0].Long()))), nil
	})
	v.RegisterNative("Landroid/os/UserManager;", "getUserProfiles", "()Ljava/util/List;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList([]*vm.Object{newUserHandle(0)})), nil
	})
	v.RegisterNative("Landroid/content/pm/InstallSourceInfo;", "getUpdateOwnerPackageName", "()Ljava/lang/String;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/pm/InstallSourceInfo;", "getPackageSource", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})

	v.RegisterNative("Landroid/view/Window;", "setStatusBarColor", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_statusBarColor", args[0])
		self.SetField("_hasStatusBarColor", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "getStatusBarColor", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_hasStatusBarColor").Bool() {
			return self.GetField("_statusBarColor"), nil
		}
		return vm.IntVal(-16777216), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setNavigationBarColor", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_navBarColor", args[0])
		self.SetField("_hasNavBarColor", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "getNavigationBarColor", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_hasNavBarColor").Bool() {
			return self.GetField("_navBarColor"), nil
		}
		return vm.IntVal(-16777216), nil
	})
	v.RegisterNative("Landroid/view/Window;", "getNavigationBarDividerColor", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})

	for _, am := range []string{
		"set", "setExact", "setExactAndAllowWhileIdle", "setAndAllowWhileIdle",
		"setRepeating", "setInexactRepeating", "setWindow", "setAlarmClock",
		"cancel", "cancelAll",
	} {
		v.RegisterNative("Landroid/app/AlarmManager;", am, "", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/app/AlarmManager;", "canScheduleExactAlarms", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/AlarmManager;", "getNextAlarmClock", "()Landroid/app/AlarmManager$AlarmClockInfo;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// 15. SubscriptionManager, SubscriptionInfo, TextView.setHint(int), View text direction, Activity options menu defaults, RectF geometry
	const subMgrClass = "Landroid/telephony/SubscriptionManager;"
	const subInfoClass = "Landroid/telephony/SubscriptionInfo;"
	v.RegisterHostClass(subMgrClass, "Ljava/lang/Object;")
	v.RegisterHostClass(subInfoClass, "Ljava/lang/Object;", "Landroid/os/Parcelable;")
	v.RegisterNative(subMgrClass, "from", "(Landroid/content/Context;)"+subMgrClass, func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(subMgrClass)), nil
	})
	v.RegisterNative(subMgrClass, "getActiveSubscriptionInfoList", "()Ljava/util/List;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative(subMgrClass, "getCompleteActiveSubscriptionInfoList", "()Ljava/util/List;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative(subMgrClass, "getAccessibleSubscriptionInfoList", "()Ljava/util/List;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative(subMgrClass, "getActiveSubscriptionInfoCount", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative(subMgrClass, "getActiveSubscriptionInfoCountMax", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	v.RegisterNative(subMgrClass, "getActiveSubscriptionInfo", "(I)"+subInfoClass, func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(subMgrClass, "getActiveSubscriptionInfoForSimSlotIndex", "(I)"+subInfoClass, func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, sm := range []string{
		"getDefaultSubscriptionId", "getDefaultDataSubscriptionId",
		"getDefaultSmsSubscriptionId", "getDefaultVoiceSubscriptionId",
	} {
		v.RegisterNative(subMgrClass, sm, "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(-1), nil
		})
	}
	v.RegisterNative(subMgrClass, "getPhoneNumber", "(I)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative(subInfoClass, "getNumber", "()Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative(subInfoClass, "getCountryIso", "()Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative(subInfoClass, "getSubscriptionId", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(-1), nil
	})
	v.RegisterNative(subInfoClass, "getSimSlotIndex", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getLine1Number", "()Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "createForSubscriptionId", "(I)Landroid/telephony/TelephonyManager;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})

	v.RegisterNative("Landroid/widget/TextView;", "setHint", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hint := ""
		if resID := uint32(args[0].Int()); resID != 0 && e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[resID]; ok {
				hint = ent.StrVal
			}
		}
		n := e.getViewNode(self)
		if n.Hint != hint {
			n.Hint = hint
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getHint", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.getViewNode(self).Hint)), nil
	})

	v.RegisterNative("Landroid/view/View;", "setTextDirection", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_textDirection", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getTextDirection", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_textDirection"), nil
	})
	v.RegisterNative("Landroid/view/View;", "setTextAlignment", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_textAlignment", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getTextAlignment", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_textAlignment"), nil
	})

	v.RegisterNative("Landroid/app/Activity;", "onCreateOptionsMenu", "(Landroid/view/Menu;)Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "onPrepareOptionsMenu", "(Landroid/view/Menu;)Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "onOptionsItemSelected", "(Landroid/view/MenuItem;)Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "invalidateOptionsMenu", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		e.optionsMenuGen++
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "openOptionsMenu", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "closeOptionsMenu", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	const rectFClass = "Landroid/graphics/RectF;"
	v.RegisterNative(rectFClass, "offset", "(FF)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dx, dy := args[0].Float(), args[1].Float()
		self.SetField("left", vm.FloatVal(self.GetField("left").Float()+dx))
		self.SetField("top", vm.FloatVal(self.GetField("top").Float()+dy))
		self.SetField("right", vm.FloatVal(self.GetField("right").Float()+dx))
		self.SetField("bottom", vm.FloatVal(self.GetField("bottom").Float()+dy))
		return vm.NullVal(), nil
	})
	v.RegisterNative(rectFClass, "offsetTo", "(FF)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		w := self.GetField("right").Float() - self.GetField("left").Float()
		h := self.GetField("bottom").Float() - self.GetField("top").Float()
		nl, nt := args[0].Float(), args[1].Float()
		self.SetField("left", vm.FloatVal(nl))
		self.SetField("top", vm.FloatVal(nt))
		self.SetField("right", vm.FloatVal(nl+w))
		self.SetField("bottom", vm.FloatVal(nt+h))
		return vm.NullVal(), nil
	})
	v.RegisterNative(rectFClass, "inset", "(FF)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dx, dy := args[0].Float(), args[1].Float()
		self.SetField("left", vm.FloatVal(self.GetField("left").Float()+dx))
		self.SetField("top", vm.FloatVal(self.GetField("top").Float()+dy))
		self.SetField("right", vm.FloatVal(self.GetField("right").Float()-dx))
		self.SetField("bottom", vm.FloatVal(self.GetField("bottom").Float()-dy))
		return vm.NullVal(), nil
	})
	v.RegisterNative(rectFClass, "contains", "(FF)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l, t, r, b := self.GetField("left").Float(), self.GetField("top").Float(), self.GetField("right").Float(), self.GetField("bottom").Float()
		x, y := args[0].Float(), args[1].Float()
		return vm.BoolVal(l < r && t < b && x >= l && x < r && y >= t && y < b), nil
	})
	v.RegisterNative(rectFClass, "round", "(Landroid/graphics/Rect;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if dst := args[0].Ref; dst != nil {
			dst.SetField("left", vm.IntVal(int32(math.Round(float64(self.GetField("left").Float())))))
			dst.SetField("top", vm.IntVal(int32(math.Round(float64(self.GetField("top").Float())))))
			dst.SetField("right", vm.IntVal(int32(math.Round(float64(self.GetField("right").Float())))))
			dst.SetField("bottom", vm.IntVal(int32(math.Round(float64(self.GetField("bottom").Float())))))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(rectFClass, "roundOut", "(Landroid/graphics/Rect;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if dst := args[0].Ref; dst != nil {
			dst.SetField("left", vm.IntVal(int32(math.Floor(float64(self.GetField("left").Float())))))
			dst.SetField("top", vm.IntVal(int32(math.Floor(float64(self.GetField("top").Float())))))
			dst.SetField("right", vm.IntVal(int32(math.Ceil(float64(self.GetField("right").Float())))))
			dst.SetField("bottom", vm.IntVal(int32(math.Ceil(float64(self.GetField("bottom").Float())))))
		}
		return vm.NullVal(), nil
	})

	v.RegisterNative("Landroid/widget/TextView;", "setCursorVisible", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_cursorVisible", args[0])
		self.SetField("_hasCursorVis", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "isCursorVisible", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_hasCursorVis").Bool() {
			return self.GetField("_cursorVisible"), nil
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setLinkTextColor", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_linkTextColor", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setLinkTextColor", "(Landroid/content/res/ColorStateList;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.SetField("_linkTextColor", args[0].Ref.GetField("_color"))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/EditText;", "setSelection", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_selStart", args[0])
		self.SetField("_selEnd", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/EditText;", "setSelection", "(II)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_selStart", args[0])
		self.SetField("_selEnd", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/EditText;", "selectAll", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		n := len([]rune(e.getViewNode(self).Text))
		self.SetField("_selStart", vm.IntVal(0))
		self.SetField("_selEnd", vm.IntVal(int32(n)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/EditText;", "extendSelection", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_selEnd", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "onRequestPermissionsResult", "(I[Ljava/lang/String;[I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
}

func (e *Env) registerAndroidMenus() {
	v := e.VM
	const menuClass = "Landroid/view/Menu;"
	const menuItemClass = "Landroid/view/MenuItem;"
	const subMenuClass = "Landroid/view/SubMenu;"
	const inflaterClass = "Landroid/view/MenuInflater;"

	v.RegisterHostClass(menuClass, "Ljava/lang/Object;")
	v.RegisterHostClass(menuItemClass, "Ljava/lang/Object;")
	v.RegisterHostClass(subMenuClass, menuClass)
	v.RegisterHostClass(inflaterClass, "Ljava/lang/Object;")

	getMenu := func(self *vm.Object) *menuData {
		if md, ok := self.Data.(*menuData); ok && md != nil {
			return md
		}
		md := &menuData{}
		self.Data = md
		return md
	}
	getItem := func(self *vm.Object) *menuItemData {
		if id, ok := self.Data.(*menuItemData); ok && id != nil {
			return id
		}
		id := &menuItemData{visible: true, enabled: true}
		self.Data = id
		return id
	}
	addItem := func(menuObj *vm.Object, groupID, itemID, order int32, title string) *vm.Object {
		md := getMenu(menuObj)
		it := v.NewObjectWithData(menuItemClass, &menuItemData{
			groupID: groupID,
			itemID:  itemID,
			order:   order,
			title:   title,
			visible: true,
			enabled: true,
		})
		md.items = append(md.items, it)
		return it
	}
	resString := func(resID int32) string {
		if resID != 0 && e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[uint32(resID)]; ok {
				return ent.StrVal
			}
		}
		return ""
	}

	v.RegisterNative(menuClass, "add", "(Ljava/lang/CharSequence;)Landroid/view/MenuItem;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(addItem(self, 0, 0, 0, v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative(menuClass, "add", "(I)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(addItem(self, 0, 0, 0, resString(args[0].Int()))), nil
	})
	v.RegisterNative(menuClass, "add", "(IIILjava/lang/CharSequence;)Landroid/view/MenuItem;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(addItem(self, args[0].Int(), args[1].Int(), args[2].Int(), v.GoString(args[3].Ref))), nil
	})
	v.RegisterNative(menuClass, "add", "(IIII)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(addItem(self, args[0].Int(), args[1].Int(), args[2].Int(), resString(args[3].Int()))), nil
	})
	v.RegisterNative(menuClass, "addSubMenu", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var gid, iid, ord int32
		var title string
		switch len(args) {
		case 1:
			if args[0].Ref != nil {
				title = v.GoString(args[0].Ref)
			} else {
				title = resString(args[0].Int())
			}
		case 4:
			gid, iid, ord = args[0].Int(), args[1].Int(), args[2].Int()
			if args[3].Ref != nil {
				title = v.GoString(args[3].Ref)
			} else {
				title = resString(args[3].Int())
			}
		}
		it := addItem(self, gid, iid, ord, title)
		sub := v.NewObjectWithData(subMenuClass, &menuData{})
		sub.SetField("_parentItem", vm.RefVal(it))
		getItem(it).subMenu = sub
		return vm.RefVal(sub), nil
	})
	v.RegisterNative(subMenuClass, "getItem", "()Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_parentItem"), nil
	})
	v.RegisterNative(menuClass, "findItem", "(I)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := args[0].Int()
		var search func(md *menuData) *vm.Object
		search = func(md *menuData) *vm.Object {
			if md == nil {
				return nil
			}
			for _, it := range md.items {
				d := getItem(it)
				if d.itemID == want {
					return it
				}
				if d.subMenu != nil {
					if found := search(getMenu(d.subMenu)); found != nil {
						return found
					}
				}
			}
			return nil
		}
		return vm.RefVal(search(getMenu(self))), nil
	})
	v.RegisterNative(menuClass, "size", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getMenu(self).items))), nil
	})
	v.RegisterNative(menuClass, "getItem", "(I)Landroid/view/MenuItem;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md := getMenu(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(md.items) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", strconv.Itoa(idx))
		}
		return vm.RefVal(md.items[idx]), nil
	})
	v.RegisterNative(menuClass, "clear", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		getMenu(self).items = nil
		return vm.NullVal(), nil
	})
	v.RegisterNative(menuClass, "removeItem", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		md := getMenu(self)
		want := args[0].Int()
		out := md.items[:0]
		for _, it := range md.items {
			if getItem(it).itemID != want {
				out = append(out, it)
			}
		}
		md.items = out
		return vm.NullVal(), nil
	})
	v.RegisterNative(menuClass, "setGroupVisible", "(IZ)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		gid, vis := args[0].Int(), args[1].Bool()
		for _, it := range getMenu(self).items {
			if d := getItem(it); d.groupID == gid {
				d.visible = vis
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(menuClass, "setGroupEnabled", "(IZ)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		gid, en := args[0].Int(), args[1].Bool()
		for _, it := range getMenu(self).items {
			if d := getItem(it); d.groupID == gid {
				d.enabled = en
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(menuClass, "hasVisibleItems", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		for _, it := range getMenu(self).items {
			if getItem(it).visible {
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})

	// MenuItem methods
	v.RegisterNative(menuItemClass, "getItemId", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getItem(self).itemID), nil
	})
	v.RegisterNative(menuItemClass, "getGroupId", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getItem(self).groupID), nil
	})
	v.RegisterNative(menuItemClass, "getOrder", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getItem(self).order), nil
	})
	v.RegisterNative(menuItemClass, "getTitle", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getItem(self).title)), nil
	})
	v.RegisterNative(menuItemClass, "setTitle", "(Ljava/lang/CharSequence;)Landroid/view/MenuItem;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).title = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "setTitle", "(I)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).title = resString(args[0].Int())
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "setVisible", "(Z)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).visible = args[0].Bool()
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "isVisible", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getItem(self).visible), nil
	})
	v.RegisterNative(menuItemClass, "setEnabled", "(Z)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).enabled = args[0].Bool()
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "isEnabled", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getItem(self).enabled), nil
	})
	v.RegisterNative(menuItemClass, "setCheckable", "(Z)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).checkable = args[0].Bool()
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "isCheckable", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getItem(self).checkable), nil
	})
	v.RegisterNative(menuItemClass, "setChecked", "(Z)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).checked = args[0].Bool()
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "isChecked", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getItem(self).checked), nil
	})
	v.RegisterNative(menuItemClass, "setIcon", "(I)Landroid/view/MenuItem;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() != 0 {
			getItem(self).icon = v.NewObject("Landroid/graphics/drawable/ColorDrawable;")
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "setIcon", "(Landroid/graphics/drawable/Drawable;)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).icon = args[0].Ref
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "getIcon", "()Landroid/graphics/drawable/Drawable;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getItem(self).icon), nil
	})
	v.RegisterNative(menuItemClass, "setShowAsAction", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).showAsAction = args[0].Int()
		return vm.NullVal(), nil
	})
	v.RegisterNative(menuItemClass, "setShowAsActionFlags", "(I)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).showAsAction = args[0].Int()
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "setActionView", "(Landroid/view/View;)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).actionView = args[0].Ref
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "setActionView", "(I)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() != 0 {
			if vn := e.inflateLayoutByID(uint32(args[0].Int())); vn != nil {
				getItem(self).actionView = vn.Obj
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative(menuItemClass, "getActionView", "()Landroid/view/View;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getItem(self).actionView), nil
	})
	v.RegisterNative(menuItemClass, "getSubMenu", "()Landroid/view/SubMenu;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getItem(self).subMenu), nil
	})
	v.RegisterNative(menuItemClass, "hasSubMenu", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getItem(self).subMenu != nil), nil
	})
	v.RegisterNative(menuItemClass, "setOnMenuItemClickListener", "(Landroid/view/MenuItem$OnMenuItemClickListener;)Landroid/view/MenuItem;", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getItem(self).listener = args[0].Ref
		return vm.RefVal(self), nil
	})

	// MenuInflater.<init> & inflate(int, Menu)
	v.RegisterNative(inflaterClass, "<init>", "(Landroid/content/Context;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ctx", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getMenuInflater", "()Landroid/view/MenuInflater;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		inf := v.NewObject(inflaterClass)
		inf.SetField("_ctx", vm.RefVal(self))
		return vm.RefVal(inf), nil
	})
	v.RegisterNative(inflaterClass, "inflate", "(ILandroid/view/Menu;)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		menuRes := uint32(args[0].Int())
		targetMenu := args[1].Ref
		if menuRes == 0 || targetMenu == nil || e.ResTable == nil {
			return vm.NullVal(), nil
		}
		ent, ok := e.ResTable.ByID[menuRes]
		if !ok || ent.StrVal == "" {
			return vm.NullVal(), nil
		}
		raw, ok := e.ReadAPKEntry(ent.StrVal)
		if !ok || len(raw) == 0 {
			return vm.NullVal(), nil
		}
		root, err := dex.ParseAXML(raw)
		if err != nil || root == nil {
			return vm.NullVal(), nil
		}
		attrInt := func(n *dex.XMLNode, key string) int32 {
			if a, ok := n.Attrs[key]; ok {
				return int32(a.Data)
			}
			return 0
		}
		attrStr := func(n *dex.XMLNode, key string) string {
			if a, ok := n.Attrs[key]; ok {
				if a.DataType == 0x01 && e.ResTable != nil {
					if re, rok := e.ResTable.ByID[a.Data]; rok {
						return re.StrVal
					}
				}
				return a.RawValue
			}
			return ""
		}
		var walkMenu func(node *dex.XMLNode, curMenu *vm.Object, groupID int32)
		walkMenu = func(node *dex.XMLNode, curMenu *vm.Object, groupID int32) {
			for _, ch := range node.Children {
				if ch == nil {
					continue
				}
				switch ch.Tag {
				case "group":
					gid := attrInt(ch, "id")
					walkMenu(ch, curMenu, gid)
				case "item":
					iid := attrInt(ch, "id")
					ord := attrInt(ch, "orderInCategory")
					title := attrStr(ch, "title")
					resVal, exc := v.CallVirtual(curMenu, "add", "(IIILjava/lang/CharSequence;)Landroid/view/MenuItem;",
						vm.IntVal(groupID), vm.IntVal(iid), vm.IntVal(ord), vm.RefVal(v.NewString(title)))
					if exc == nil && resVal.Ref != nil {
						if a, ok := ch.Attrs["visible"]; ok {
							_, _ = v.CallVirtual(resVal.Ref, "setVisible", "(Z)Landroid/view/MenuItem;", vm.BoolVal(a.Data != 0))
						}
						if a, ok := ch.Attrs["enabled"]; ok {
							_, _ = v.CallVirtual(resVal.Ref, "setEnabled", "(Z)Landroid/view/MenuItem;", vm.BoolVal(a.Data != 0))
						}
						if a, ok := ch.Attrs["checkable"]; ok {
							_, _ = v.CallVirtual(resVal.Ref, "setCheckable", "(Z)Landroid/view/MenuItem;", vm.BoolVal(a.Data != 0))
						}
						if a, ok := ch.Attrs["showAsAction"]; ok {
							_, _ = v.CallVirtual(resVal.Ref, "setShowAsAction", "(I)V", vm.IntVal(int32(a.Data)))
						}
					}
				case "menu":
					walkMenu(ch, curMenu, groupID)
				}
			}
		}
		walkMenu(root, targetMenu, 0)
		return vm.NullVal(), nil
	})

	// Additional runtime system & notification channel APIs
	v.RegisterNative("Ljava/lang/Thread;", "getPriority", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if p := self.GetField("_priority").Int(); p > 0 {
				return vm.IntVal(p), nil
			}
		}
		return vm.IntVal(5), nil // Thread.NORM_PRIORITY
	})
	v.RegisterNative("Ljava/lang/Thread;", "setPriority", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			p := args[0].Int()
			if p < 1 {
				p = 1
			} else if p > 10 {
				p = 10
			}
			self.SetField("_priority", vm.IntVal(p))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/UserManager;", "supportsMultipleUsers", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getExternalMediaDirs", "()[Ljava/io/File;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		dir := "/storage/emulated/0/Android/media/" + e.PkgName
		e.VFS.MkdirAllSilent(dir)
		f := v.NewObjectWithData("Ljava/io/File;", dir)
		arr := v.NewArray("[Ljava/io/File;", 1)
		arr.Refs()[0] = f
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/Context;", "grantUriPermission", "(Ljava/lang/String;Landroid/net/Uri;I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Context;", "revokeUriPermission", "(Landroid/net/Uri;I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "getAllNetworkInfo", "()[Landroid/net/NetworkInfo;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		info, _ := v.CallVirtual(self, "getActiveNetworkInfo", "()Landroid/net/NetworkInfo;")
		if info.Ref == nil {
			return vm.RefVal(v.NewArray("[Landroid/net/NetworkInfo;", 0)), nil
		}
		arr := v.NewArray("[Landroid/net/NetworkInfo;", 1)
		arr.Refs()[0] = info.Ref
		return vm.RefVal(arr), nil
	})
	v.RegisterHostInterface("Ljavax/net/ssl/SSLSessionContext;")
	const sslSessCtxImpl = "Ljavax/net/ssl/SSLSessionContext$HostImpl;"
	v.RegisterHostClass(sslSessCtxImpl, "Ljava/lang/Object;", "Ljavax/net/ssl/SSLSessionContext;")
	v.RegisterNative(sslSessCtxImpl, "setSessionTimeout", "(I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative(sslSessCtxImpl, "getSessionTimeout", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(86400), nil })
	v.RegisterNative(sslSessCtxImpl, "setSessionCacheSize", "(I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative(sslSessCtxImpl, "getSessionCacheSize", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(64), nil })
	v.RegisterNative("Ljavax/net/ssl/SSLContext;", "getClientSessionContext", "()Ljavax/net/ssl/SSLSessionContext;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(sslSessCtxImpl)), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLContext;", "getServerSessionContext", "()Ljavax/net/ssl/SSLSessionContext;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(sslSessCtxImpl)), nil
	})
	v.RegisterHostClass("Landroid/service/notification/StatusBarNotification;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/NotificationManager;", "getActiveNotifications", "()[Landroid/service/notification/StatusBarNotification;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Landroid/service/notification/StatusBarNotification;", 0)), nil
	})
	v.RegisterNative("Landroid/app/NotificationManager;", "getNotificationChannels", "()Ljava/util/List;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		lst := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(lst, "<init>", "()V")
		return vm.RefVal(lst), nil
	})
	v.RegisterNative("Landroid/app/NotificationManager;", "getNotificationChannelGroups", "()Ljava/util/List;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		lst := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(lst, "<init>", "()V")
		return vm.RefVal(lst), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "<init>", "(Ljava/lang/String;Ljava/lang/CharSequence;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("id", args[0])
		self.SetField("_id", args[0])
		self.SetField("_name", args[1])
		self.SetField("_importance", args[2])
		self.SetField("_hasImportance", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getId", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if s := self.GetField("id").Ref; s != nil {
			return vm.RefVal(s), nil
		}
		if s := self.GetField("_id").Ref; s != nil {
			return vm.RefVal(s), nil
		}
		return vm.RefVal(v.NewString("default")), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getName", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if s := self.GetField("_name").Ref; s != nil {
			return vm.RefVal(s), nil
		}
		return vm.RefVal(v.NewString("Default")), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "setName", "(Ljava/lang/CharSequence;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_name", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "setImportance", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_importance", args[0])
		self.SetField("_hasImportance", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getImportance", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_hasImportance").Bool() {
			return self.GetField("_importance"), nil
		}
		if imp := self.GetField("_importance").Int(); imp != 0 {
			return vm.IntVal(imp), nil
		}
		return vm.IntVal(3), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "setGroup", "(Ljava/lang/String;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_group", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getGroup", "()Ljava/lang/String;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_group"), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "setSound", "(Landroid/net/Uri;Landroid/media/AudioAttributes;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_sound", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getSound", "()Landroid/net/Uri;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_sound"), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "setLightColor", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_lightColor", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getLightColor", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_lightColor"), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "enableLights", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_lights", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "shouldShowLights", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_lights"), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "setVibrationPattern", "([J)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_vibPattern", args[0])
		if args[0].Ref != nil && len(args[0].Ref.Ints()) > 0 {
			self.SetField("_vibrate", vm.BoolVal(true))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "getVibrationPattern", "()[J", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_vibPattern"), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "enableVibration", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_vibrate", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/NotificationChannel;", "shouldVibrate", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_vibrate"), nil
	})
	v.RegisterHostClass("Landroid/telephony/PhoneStateListener;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/telephony/PhoneStateListener;", "<init>", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "listen", "(Landroid/telephony/PhoneStateListener;I)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// NetworkInfo$DetailedState & NetworkInfo additional getters
	const detStateClass = "Landroid/net/NetworkInfo$DetailedState;"
	v.RegisterHostClass(detStateClass, "Ljava/lang/Enum;")
	var connectedDetState *vm.Object
	for i, stName := range []string{"IDLE", "SCANNING", "CONNECTING", "AUTHENTICATING", "OBTAINING_IPADDR", "CONNECTED", "SUSPENDED", "DISCONNECTING", "DISCONNECTED", "FAILED", "BLOCKED", "VERIFYING_POOR_LINK", "CAPTIVE_PORTAL_CHECK"} {
		o := v.NewObject(detStateClass)
		o.SetField("name", vm.RefVal(v.NewString(stName)))
		o.SetField("ordinal", vm.IntVal(int32(i)))
		v.RegisterStaticField(detStateClass, stName, detStateClass, vm.RefVal(o))
		if stName == "CONNECTED" {
			connectedDetState = o
		}
	}
	v.RegisterNative("Landroid/net/NetworkInfo;", "getDetailedState", "()Landroid/net/NetworkInfo$DetailedState;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(connectedDetState), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "getReason", "()Ljava/lang/String;", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "isFailover", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/Environment;", "isExternalStorageLegacy", "()Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/Environment;", "isExternalStorageLegacy", "(Ljava/io/File;)Z", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "setDevicePropertiesAttestationIncluded", "(Z)Landroid/security/keystore/KeyGenParameterSpec$Builder;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})

	// android.net.UrlQuerySanitizer
	const uqsClass = "Landroid/net/UrlQuerySanitizer;"
	const uqsPairClass = "Landroid/net/UrlQuerySanitizer$ParameterValuePair;"
	v.RegisterHostClass(uqsClass, "Ljava/lang/Object;")
	v.RegisterHostClass(uqsPairClass, "Ljava/lang/Object;")
	parseUQS := func(self *vm.Object, raw string, isURL bool) {
		if isURL {
			if qIdx := strings.IndexByte(raw, '?'); qIdx >= 0 {
				raw = raw[qIdx+1:]
			} else {
				raw = ""
			}
		}
		if hIdx := strings.IndexByte(raw, '#'); hIdx >= 0 {
			raw = raw[:hIdx]
		}
		vals, _ := url.ParseQuery(raw)
		m := make(map[string]string, len(vals))
		for k, vs := range vals {
			if len(vs) > 0 {
				m[k] = vs[len(vs)-1]
			} else {
				m[k] = ""
			}
		}
		self.Data = m
	}
	v.RegisterNative(uqsClass, "<init>", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]string)
		return vm.NullVal(), nil
	})
	v.RegisterNative(uqsClass, "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		parseUQS(self, v.GoString(args[0].Ref), true)
		return vm.NullVal(), nil
	})
	v.RegisterNative(uqsClass, "setAllowUnregisteredParamaters", "(Z)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative(uqsClass, "parseUrl", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		parseUQS(self, v.GoString(args[0].Ref), true)
		return vm.NullVal(), nil
	})
	v.RegisterNative(uqsClass, "parseQuery", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		parseUQS(self, v.GoString(args[0].Ref), false)
		return vm.NullVal(), nil
	})
	v.RegisterNative(uqsClass, "getValue", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[string]string); ok {
			if val, exists := m[v.GoString(args[0].Ref)]; exists {
				return vm.RefVal(v.NewString(val)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(uqsClass, "hasParameter", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(map[string]string); ok {
			_, exists := m[v.GoString(args[0].Ref)]
			return vm.BoolVal(exists), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative(uqsClass, "getParameterSet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		setObj := v.NewObject("Ljava/util/LinkedHashSet;")
		_, _ = v.CallVirtual(setObj, "<init>", "()V")
		if m, ok := self.Data.(map[string]string); ok {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				_, _ = v.CallVirtual(setObj, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString(k)))
			}
		}
		return vm.RefVal(setObj), nil
	})
	v.RegisterNative(uqsClass, "getParameterList", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		lst := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(lst, "<init>", "()V")
		if m, ok := self.Data.(map[string]string); ok {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				pair := v.NewObject(uqsPairClass)
				pair.SetField("mParameter", vm.RefVal(v.NewString(k)))
				pair.SetField("mValue", vm.RefVal(v.NewString(m[k])))
				_, _ = v.CallVirtual(lst, "add", "(Ljava/lang/Object;)Z", vm.RefVal(pair))
			}
		}
		return vm.RefVal(lst), nil
	})
}

func classObjDescriptor(v *vm.VM, clsObj *vm.Object) string {
	if clsObj == nil {
		return "Ljava/lang/Object;"
	}
	if c, ok := clsObj.Data.(*vm.Class); ok && c != nil && c.Descriptor != "" {
		return c.Descriptor
	}
	if s, ok := clsObj.Data.(string); ok && s != "" {
		if strings.HasPrefix(s, "[") || (strings.HasPrefix(s, "L") && strings.HasSuffix(s, ";")) {
			return s
		}
		return "L" + strings.ReplaceAll(s, ".", "/") + ";"
	}
	nameVal, _ := v.CallVirtual(clsObj, "getName", "()Ljava/lang/String;")
	name := v.GoString(nameVal.Ref)
	switch name {
	case "boolean":
		return "Z"
	case "byte":
		return "B"
	case "char":
		return "C"
	case "short":
		return "S"
	case "int":
		return "I"
	case "long":
		return "J"
	case "float":
		return "F"
	case "double":
		return "D"
	case "void":
		return "V"
	}
	if strings.HasPrefix(name, "[") {
		return strings.ReplaceAll(name, ".", "/")
	}
	if name != "" {
		return "L" + strings.ReplaceAll(name, ".", "/") + ";"
	}
	return "Ljava/lang/Object;"
}
