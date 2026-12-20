package rt

import (
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestNarrowIntegerParsing(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	const byteClass = "Ljava/lang/Byte;"
	const shortClass = "Ljava/lang/Short;"
	const invalid = "Ljava/lang/NumberFormatException;"
	for _, test := range []struct {
		name, class, method, sig, input string
		radix                           int32
		want                            int32
		exception                       string
		null                            bool
	}{
		{name: "byte plus", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: "+127", want: 127},
		{name: "byte overflow", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: "128", exception: invalid},
		{name: "byte underflow", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: "-129", exception: invalid},
		{name: "byte empty", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", exception: invalid},
		{name: "byte sign", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: "+", exception: invalid},
		{name: "byte whitespace", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: " 7", exception: invalid},
		{name: "byte digit", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;I)B", input: "2", radix: 2, exception: invalid},
		{name: "byte radix", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;I)B", input: "7", radix: 1, exception: invalid},
		{name: "byte zero radix", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;I)B", input: "7", radix: 0, exception: invalid},
		{name: "byte base 36", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;I)B", input: "Z", radix: 36, want: 35},
		{name: "byte huge", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: strings.Repeat("9", 128), exception: invalid},
		{name: "byte null", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", null: true, exception: invalid},
		{name: "byte unicode", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: "١٢٧", want: 127},
		{name: "byte supplementary digit", class: byteClass, method: "parseByte", sig: "(Ljava/lang/String;)B", input: "𝟙", exception: invalid},
		{name: "byte decode min", class: byteClass, method: "decode", sig: "(Ljava/lang/String;)Ljava/lang/Byte;", input: "-0x80", want: -128},
		{name: "byte decode octal", class: byteClass, method: "decode", sig: "(Ljava/lang/String;)Ljava/lang/Byte;", input: "0177", want: 127},
		{name: "byte decode sign", class: byteClass, method: "decode", sig: "(Ljava/lang/String;)Ljava/lang/Byte;", input: "0x-1", exception: invalid},
		{name: "byte decode null", class: byteClass, method: "decode", sig: "(Ljava/lang/String;)Ljava/lang/Byte;", null: true, exception: "Ljava/lang/NullPointerException;"},
		{name: "byte boxed radix", class: byteClass, method: "valueOf", sig: "(Ljava/lang/String;I)Ljava/lang/Byte;", input: "111", radix: 2, want: 7},
		{name: "short decimal", class: shortClass, method: "parseShort", sig: "(Ljava/lang/String;)S", input: "-32768", want: -32768},
		{name: "short overflow", class: shortClass, method: "parseShort", sig: "(Ljava/lang/String;I)S", input: "8000", radix: 16, exception: invalid},
		{name: "short radix min", class: shortClass, method: "parseShort", sig: "(Ljava/lang/String;I)S", input: "-8000", radix: 16, want: -32768},
		{name: "short fullwidth", class: shortClass, method: "parseShort", sig: "(Ljava/lang/String;I)S", input: "ＦＦ", radix: 16, want: 255},
		{name: "short decode", class: shortClass, method: "decode", sig: "(Ljava/lang/String;)Ljava/lang/Short;", input: "+#7fff", want: 32767},
		{name: "short boxed decimal", class: shortClass, method: "valueOf", sig: "(Ljava/lang/String;)Ljava/lang/Short;", input: "-1000", want: -1000},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := vm.NullVal()
			if !test.null {
				value = vm.RefVal(v.NewString(test.input))
			}
			args := []vm.Val{value}
			if strings.HasPrefix(test.sig, "(Ljava/lang/String;I)") {
				args = append(args, vm.IntVal(test.radix))
			}
			result, ex := v.CallStatic(test.class, test.method, test.sig, args...)
			if test.exception != "" {
				if ex == nil || ex.Class.Descriptor != test.exception {
					t.Fatalf("expected %s, got %v and %v", test.exception, result, ex)
				}
				return
			}
			if ex != nil {
				t.Fatal(v.FormatException(ex))
			}
			if test.method != "parseByte" && test.method != "parseShort" {
				if result.Ref == nil || result.Ref.Class.Descriptor != test.class {
					t.Fatalf("wrong boxed result: %v", result)
				}
				result = vm.UnboxValue("I", result.Ref)
			}
			if result.Int() != test.want {
				t.Fatalf("got %d, want %d", result.Int(), test.want)
			}
		})
	}
}

func TestNarrowIntegerWrappers(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	static := func(class, method, sig string, args ...vm.Val) vm.Val {
		t.Helper()
		value, ex := v.CallStatic(class, method, sig, args...)
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return value
	}
	virtual := func(receiver *vm.Object, method, sig string, args ...vm.Val) vm.Val {
		t.Helper()
		value, ex := v.CallVirtual(receiver, method, sig, args...)
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return value
	}
	const b = "Ljava/lang/Byte;"
	const s = "Ljava/lang/Short;"
	b1 := static(b, "valueOf", "(B)"+b, vm.IntVal(-128)).Ref
	b2 := static(b, "decode", "(Ljava/lang/String;)"+b, vm.RefVal(v.NewString("-0x80"))).Ref
	if b1 == nil || b1 != b2 {
		t.Error("Byte factories did not share the caching range")
	}
	s1 := static(s, "valueOf", "(S)"+s, vm.IntVal(127)).Ref
	s2 := static(s, "valueOf", "(Ljava/lang/String;)"+s, vm.RefVal(v.NewString("127"))).Ref
	if s1 == nil || s1 != s2 {
		t.Error("Short factories did not share the caching range")
	}
	if got := static(b, "compare", "(BB)I", vm.IntVal(-128), vm.IntVal(127)).Int(); got != -255 {
		t.Errorf("Byte.compare = %d", got)
	}
	if got := static(s, "compareUnsigned", "(SS)I", vm.IntVal(-1), vm.IntVal(1)).Int(); got != 65534 {
		t.Errorf("Short.compareUnsigned = %d", got)
	}
	for _, test := range []struct {
		class, sig string
		want       int64
	}{{b, "(B)J", 255}, {s, "(S)J", 65535}} {
		if got := static(test.class, "toUnsignedLong", test.sig, vm.IntVal(-1)).Long(); got != test.want {
			t.Errorf("%s unsigned long = %d", test.class, got)
		}
	}
	if got := static(s, "reverseBytes", "(S)S", vm.IntVal(0xff)).Int(); got != -256 {
		t.Errorf("Short.reverseBytes = %d", got)
	}
	constructed := v.NewObject(s)
	virtual(constructed, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("-32768")))
	if got := virtual(constructed, "doubleValue", "()D").Double(); got != -32768 {
		t.Errorf("Short constructor/doubleValue = %v", got)
	}
	if text := v.GoString(virtual(constructed, "toString", "()Ljava/lang/String;").Ref); text != "-32768" {
		t.Errorf("Short.toString = %q", text)
	}
	if text := v.GoString(static(b, "toString", "(B)Ljava/lang/String;", vm.IntVal(-128)).Ref); text != "-128" {
		t.Errorf("Byte.toString = %q", text)
	}
	if text := v.GoString(static("Ljava/lang/String;", "valueOf", "(Ljava/lang/Object;)Ljava/lang/String;", vm.RefVal(constructed)).Ref); text != "-32768" {
		t.Errorf("boxing in String.valueOf produced %q", text)
	}
	if v.GetStaticField(b, "MIN_VALUE").Int() != -128 || v.GetStaticField(b, "SIZE").Int() != 8 ||
		v.GetStaticField(s, "MAX_VALUE").Int() != 32767 || v.GetStaticField(s, "BYTES").Int() != 2 {
		t.Error("wrapper constants are missing or have the wrong values")
	}
	if virtual(constructed, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b1)).Bool() ||
		virtual(constructed, "hashCode", "()I").Int() != -32768 ||
		virtual(constructed, "compareTo", "(Ljava/lang/Object;)I", vm.RefVal(s1)).Int() != -32895 {
		t.Error("unexpected equality, hash or Comparable bridge")
	}
	if got := virtual(static(s, "valueOf", "(S)"+s, vm.IntVal(254)).Ref, "byteValue", "()B").Int(); got != -2 {
		t.Errorf("Short.byteValue did not narrow to a signed byte: %d", got)
	}
	for _, test := range []struct {
		value vm.Val
		want  string
	}{{vm.NullVal(), "Ljava/lang/NullPointerException;"}, {vm.RefVal(b1), "Ljava/lang/ClassCastException;"}} {
		_, ex := v.CallVirtual(constructed, "compareTo", "(Ljava/lang/Object;)I", test.value)
		if ex == nil || ex.Class.Descriptor != test.want {
			t.Errorf("Comparable bridge expected %s, got %v", test.want, ex)
		}
	}
}
