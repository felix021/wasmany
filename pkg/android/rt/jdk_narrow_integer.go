package rt

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func registerNarrowInteger(v *vm.VM, name, kind string, width int) {
	class := "Ljava/lang/" + name + ";"
	primitiveArg := "(" + kind + ")"
	const stringArg = "(Ljava/lang/String;)"
	const stringRadixArgs = "(Ljava/lang/String;I)"
	const stringType = "Ljava/lang/String;"
	limit := int32(1) << (width - 1)
	mask := limit*2 - 1

	v.RegisterHostClass(class, "Ljava/lang/Number;", "Ljava/lang/Comparable;", "Ljava/io/Serializable;")
	v.RegisterStaticField(class, "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass(kind))))
	v.RegisterStaticField(class, "MIN_VALUE", kind, vm.IntVal(-limit))
	v.RegisterStaticField(class, "MAX_VALUE", kind, vm.IntVal(limit-1))
	v.RegisterStaticField(class, "SIZE", "I", vm.IntVal(int32(width)))
	v.RegisterStaticField(class, "BYTES", "I", vm.IntVal(int32(width/8)))

	narrow := func(n int32) int32 {
		if width == 8 {
			return int32(int8(n))
		}
		return int32(int16(n))
	}
	intValue := func(o *vm.Object) int32 {
		return narrow(vm.UnboxValue(kind, o).Int())
	}
	var cache [256]*vm.Object
	var cacheMu sync.Mutex
	valueOf := func(n int32) vm.Val {
		n = narrow(n)
		if n < -128 || n > 127 {
			return vm.RefVal(vm.BoxValue(v, kind, vm.IntVal(n)))
		}
		cacheMu.Lock()
		i := n + 128
		if cache[i] == nil {
			cache[i] = vm.BoxValue(v, kind, vm.IntVal(n))
		}
		o := cache[i]
		cacheMu.Unlock()
		return vm.RefVal(o)
	}

	parse := func(o *vm.Object, radix int, decode bool) (int32, *vm.Object) {
		if decode && o == nil {
			return 0, v.NewThrowable("Ljava/lang/NullPointerException;", name+".decode")
		}
		text := v.GoString(o)
		if number, ok := parseNarrowInteger(text, radix, limit, decode); ok {
			return number, nil
		}
		return 0, v.NewThrowable("Ljava/lang/NumberFormatException;", fmt.Sprintf("invalid %s: %q", name, text))
	}
	setValue := func(self *vm.Object, n int32) {
		self.SetField("value", vm.IntVal(n))
		self.Data = int64(n)
	}
	v.RegisterNative(class, "<init>", primitiveArg+"V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		setValue(self, narrow(args[0].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative(class, "<init>", stringArg+"V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, ex := parse(args[0].Ref, 10, false)
		if ex == nil {
			setValue(self, n)
		}
		return vm.NullVal(), ex
	})
	v.RegisterNative(class, "valueOf", primitiveArg+class, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return valueOf(args[0].Int()), nil
	})
	for _, form := range []struct {
		method, signature string
		radixArg, decode  bool
		boxed             bool
	}{
		{method: "parse" + name, signature: stringArg + kind},
		{method: "parse" + name, signature: stringRadixArgs + kind, radixArg: true},
		{method: "valueOf", signature: stringArg + class, boxed: true},
		{method: "valueOf", signature: stringRadixArgs + class, radixArg: true, boxed: true},
		{method: "decode", signature: stringArg + class, decode: true, boxed: true},
	} {
		v.RegisterNative(class, form.method, form.signature, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			radix := 10
			if form.radixArg {
				radix = int(args[1].Int())
			}
			n, ex := parse(args[0].Ref, radix, form.decode)
			if ex != nil {
				return vm.NullVal(), ex
			}
			if form.boxed {
				return valueOf(n), nil
			}
			return vm.IntVal(n), nil
		})
	}

	for _, conversion := range []struct {
		method, sig string
		result      func(int32) vm.Val
	}{
		{"byteValue", "()B", func(n int32) vm.Val { return vm.IntVal(int32(int8(n))) }},
		{"shortValue", "()S", vm.IntVal},
		{"intValue", "()I", vm.IntVal},
		{"longValue", "()J", func(n int32) vm.Val { return vm.LongVal(int64(n)) }},
		{"floatValue", "()F", func(n int32) vm.Val { return vm.FloatVal(float32(n)) }},
		{"doubleValue", "()D", func(n int32) vm.Val { return vm.DoubleVal(float64(n)) }},
		{"hashCode", "()I", vm.IntVal},
		{"toString", "()Ljava/lang/String;", func(n int32) vm.Val { return vm.RefVal(v.NewString(strconv.FormatInt(int64(n), 10))) }},
	} {
		v.RegisterNative(class, conversion.method, conversion.sig, func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return conversion.result(intValue(self)), nil
		})
	}
	v.RegisterNative(class, "toString", primitiveArg+stringType, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(narrow(args[0].Int())), 10))), nil
	})
	v.RegisterNative(class, "hashCode", primitiveArg+"I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(narrow(args[0].Int())), nil
	})
	isWrapper := func(o *vm.Object) bool { return o != nil && o.Class != nil && o.Class.Descriptor == class }
	v.RegisterNative(class, "equals", "(Ljava/lang/Object;)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		other := args[0].Ref
		return vm.BoolVal(isWrapper(other) && intValue(self) == intValue(other)), nil
	})
	compareTo := func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		other := args[0].Ref
		if other == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", name+".compareTo")
		}
		if !isWrapper(other) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassCastException;", "expected java.lang."+name)
		}
		return vm.IntVal(intValue(self) - intValue(other)), nil
	}
	v.RegisterNative(class, "compareTo", "("+class+")I", compareTo)
	v.RegisterNative(class, "compareTo", "(Ljava/lang/Object;)I", compareTo)
	v.RegisterNative(class, "compare", "("+kind+kind+")I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(narrow(args[0].Int()) - narrow(args[1].Int())), nil
	})
	v.RegisterNative(class, "compareUnsigned", "("+kind+kind+")I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal((args[0].Int() & mask) - (args[1].Int() & mask)), nil
	})
	v.RegisterNative(class, "toUnsignedInt", primitiveArg+"I", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(args[0].Int() & mask), nil
	})
	v.RegisterNative(class, "toUnsignedLong", primitiveArg+"J", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(args[0].Int() & mask)), nil
	})
	if kind == "S" {
		v.RegisterNative(class, "reverseBytes", "(S)S", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(int32(int16(bits.ReverseBytes16(uint16(args[0].Int()))))), nil
		})
	}
}

func parseNarrowInteger(text string, radix int, limit int32, decode bool) (int32, bool) {
	if radix < 2 || radix > 36 || text == "" {
		return 0, false
	}
	negative := text[0] == '-'
	if negative || text[0] == '+' {
		text = text[1:]
	}
	if decode {
		switch {
		case strings.HasPrefix(text, "0x"), strings.HasPrefix(text, "0X"):
			radix, text = 16, text[2:]
		case strings.HasPrefix(text, "#"):
			radix, text = 16, text[1:]
		case len(text) > 1 && text[0] == '0':
			radix, text = 8, text[1:]
		}
	}
	if text == "" {
		return 0, false
	}
	if !negative {
		limit--
	}
	var number int32
	base := int32(radix)
	for _, ch := range text {
		digit := narrowIntegerDigit(ch)
		if digit < 0 || digit >= base || number > (limit-digit)/base {
			return 0, false
		}
		number = number*base + digit
	}
	if negative {
		number = -number
	}
	return number, true
}

func narrowIntegerDigit(ch rune) int32 {
	switch {
	case ch >= '0' && ch <= '9':
		return ch - '0'
	case ch >= 'A' && ch <= 'Z':
		return ch - 'A' + 10
	case ch >= 'a' && ch <= 'z':
		return ch - 'a' + 10
	case ch >= 'Ａ' && ch <= 'Ｚ':
		return ch - 'Ａ' + 10
	case ch >= 'ａ' && ch <= 'ｚ':
		return ch - 'ａ' + 10
	case ch < 0x80 || ch > 0xffff:
		// Java's parser calls Character.digit on UTF-16 code units.
		return -1
	}
	for _, r := range unicode.Digit.R16 {
		if ch < rune(r.Lo) {
			break
		}
		if ch <= rune(r.Hi) && (ch-rune(r.Lo))%rune(r.Stride) == 0 {
			return ((ch - rune(r.Lo)) / rune(r.Stride)) % 10
		}
	}
	return -1
}
