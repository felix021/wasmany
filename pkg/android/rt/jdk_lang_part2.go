package rt

import (
	"fmt"
	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
	"math"
	"math/bits"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

func (e *Env) registerPrimitives() {
	v := e.VM
	// Integer
	v.RegisterHostClass("Ljava/lang/Integer;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterNative("Ljava/lang/Integer;", "compareTo", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := vm.UnboxValue("I", self).Int(), vm.UnboxValue("I", args[0].Ref).Int()
		if a < b {
			return vm.IntVal(-1), nil
		} else if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterStaticField("Ljava/lang/Integer;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("I"))))
	v.RegisterStaticField("Ljava/lang/Integer;", "MAX_VALUE", "I", vm.IntVal(math.MaxInt32))
	v.RegisterStaticField("Ljava/lang/Integer;", "MIN_VALUE", "I", vm.IntVal(math.MinInt32))
	v.RegisterNative("Ljava/lang/Integer;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("value", args[0])
		self.Data = int64(args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "valueOf", "(I)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "I", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "valueOf", "(Ljava/lang/String;)Ljava/lang/Integer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 32)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(int32(n)))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "parseInt", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 32)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "parseInt", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), int(args[1].Int()), 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(args[0].Int()), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toString", "(II)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		radix := int(args[1].Int())
		if radix < 2 || radix > 36 {
			radix = 10
		}
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(args[0].Int()), radix))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toHexString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(uint32(args[0].Int())), 16))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(vm.UnboxValue("I", self).Int()), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(vm.UnboxValue("I", self).Int())), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "floatValue", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(vm.UnboxValue("I", self).Int())), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(float64(vm.UnboxValue("I", self).Int())), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(int64(vm.UnboxValue("I", self).Int()), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Integer;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("I", self).Int() == vm.UnboxValue("I", args[0].Ref).Int()), nil
	})
	v.RegisterHostClass("Ljava/lang/Class;", "Ljava/lang/Object;", "Ljava/lang/reflect/Type;", "Ljava/lang/reflect/GenericDeclaration;", "Ljava/lang/reflect/AnnotatedElement;", "Ljava/io/Serializable;")
	v.RegisterNative("Ljava/lang/Integer;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(vm.UnboxValue("I", self).Int()), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "hashCode", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/lang/Long;", "hashCode", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint64(args[0].Long())
		return vm.IntVal(int32(x ^ (x >> 32))), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "hashCode", "(Z)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.IntVal(1231), nil
		}
		return vm.IntVal(1237), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "hashCode", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Float32bits(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "hashCode", "(D)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := math.Float64bits(args[0].Double())
		return vm.IntVal(int32(x ^ (x >> 32))), nil
	})
	v.RegisterHostClass("Landroid/os/FileObserver;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/FileObserver;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/FileObserver;", "startWatching", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/FileObserver;", "stopWatching", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "numberOfLeadingZeros", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.LeadingZeros32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "numberOfTrailingZeros", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.TrailingZeros32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "bitCount", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.OnesCount32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "highestOneBit", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint32(args[0].Int())
		if x == 0 {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(uint32(1) << (31 - bits.LeadingZeros32(x)))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "lowestOneBit", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Int()
		return vm.IntVal(x & -x), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "rotateLeft", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.RotateLeft32(uint32(args[0].Int()), int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "rotateRight", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.RotateLeft32(uint32(args[0].Int()), -int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "reverseBytes", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.ReverseBytes32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "reverse", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.Reverse32(uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "compare", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Int(), args[1].Int()
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "compareUnsigned", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := uint32(args[0].Int()), uint32(args[1].Int())
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "signum", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Int()
		if x < 0 {
			return vm.IntVal(-1), nil
		}
		if x > 0 {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toBinaryString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(uint32(args[0].Int())), 2))), nil
	})
	v.RegisterNative("Ljava/lang/Integer;", "toUnsignedString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(uint32(args[0].Int())), 10))), nil
	})

	// Long
	v.RegisterHostClass("Ljava/lang/Long;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterNative("Ljava/lang/Long;", "compareTo", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := vm.UnboxValue("J", self).Long(), vm.UnboxValue("J", args[0].Ref).Long()
		if a < b {
			return vm.IntVal(-1), nil
		} else if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterStaticField("Ljava/lang/Long;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("J"))))
	v.RegisterStaticField("Ljava/lang/Long;", "MAX_VALUE", "J", vm.LongVal(math.MaxInt64))
	v.RegisterStaticField("Ljava/lang/Long;", "MIN_VALUE", "J", vm.LongVal(math.MinInt64))
	v.RegisterNative("Ljava/lang/Long;", "<init>", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("value", args[0])
		self.Data = args[0].Long()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "valueOf", "(J)Ljava/lang/Long;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "J", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "getLong", "(Ljava/lang/String;J)Ljava/lang/Long;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "J", args[1])), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "valueOf", "(Ljava/lang/String;)Ljava/lang/Long;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.RefVal(vm.BoxValue(v, "J", vm.LongVal(n))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "parseLong", "(Ljava/lang/String;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), 10, 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "parseLong", "(Ljava/lang/String;I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n, err := strconv.ParseInt(strings.TrimSpace(v.GoString(args[0].Ref)), int(args[1].Int()), 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.LongVal(n), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toHexString", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(args[0].Long()), 16))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toString", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(args[0].Long(), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(vm.UnboxValue("J", self).Long()), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(vm.UnboxValue("J", self).Long())), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(float64(vm.UnboxValue("J", self).Long())), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatInt(vm.UnboxValue("J", self).Long(), 10))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Long;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("J", self).Long() == vm.UnboxValue("J", args[0].Ref).Long()), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint64(vm.UnboxValue("J", self).Long())
		return vm.IntVal(int32(x ^ (x >> 32))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "numberOfLeadingZeros", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.LeadingZeros64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "numberOfTrailingZeros", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.TrailingZeros64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "bitCount", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bits.OnesCount64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "highestOneBit", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := uint64(args[0].Long())
		if x == 0 {
			return vm.LongVal(0), nil
		}
		return vm.LongVal(int64(uint64(1) << (63 - bits.LeadingZeros64(x)))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "lowestOneBit", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Long()
		return vm.LongVal(x & -x), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "rotateLeft", "(JI)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.RotateLeft64(uint64(args[0].Long()), int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "rotateRight", "(JI)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.RotateLeft64(uint64(args[0].Long()), -int(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "reverseBytes", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.ReverseBytes64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "reverse", "(J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(bits.Reverse64(uint64(args[0].Long())))), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "compare", "(JJ)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Long(), args[1].Long()
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "compareUnsigned", "(JJ)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := uint64(args[0].Long()), uint64(args[1].Long())
		if a < b {
			return vm.IntVal(-1), nil
		}
		if a > b {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "signum", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := args[0].Long()
		if x < 0 {
			return vm.IntVal(-1), nil
		}
		if x > 0 {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/lang/Long;", "toBinaryString", "(J)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatUint(uint64(args[0].Long()), 2))), nil
	})

	// Float & Double
	v.RegisterHostClass("Ljava/lang/Float;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Float;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("F"))))
	v.RegisterNative("Ljava/lang/Float;", "valueOf", "(F)Ljava/lang/Float;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "F", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "parseFloat", "(Ljava/lang/String;)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, err := strconv.ParseFloat(strings.TrimSpace(v.GoString(args[0].Ref)), 32)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.FloatVal(float32(f)), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "floatValue", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.UnboxValue("F", self), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(float64(vm.UnboxValue("F", self).Float())), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(float64(vm.UnboxValue("F", self).Float()), 'g', -1, 32))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "intBitsToFloat", "(I)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(math.Float32frombits(uint32(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "floatToIntBits", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Float32bits(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "floatToRawIntBits", "(F)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(math.Float32bits(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "isNaN", "(F)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsNaN(float64(args[0].Float()))), nil
	})
	v.RegisterNative("Ljava/lang/Float;", "isInfinite", "(F)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsInf(float64(args[0].Float()), 0)), nil
	})

	v.RegisterHostClass("Ljava/lang/Double;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Double;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("D"))))
	v.RegisterNative("Ljava/lang/Double;", "doubleToLongBits", "(D)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(math.Float64bits(args[0].Double()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "doubleToRawLongBits", "(D)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(math.Float64bits(args[0].Double()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "longBitsToDouble", "(J)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.DoubleVal(math.Float64frombits(uint64(args[0].Long()))), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "valueOf", "(D)Ljava/lang/Double;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "D", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "parseDouble", "(Ljava/lang/String;)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, err := strconv.ParseFloat(strings.TrimSpace(v.GoString(args[0].Ref)), 64)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NumberFormatException;", err.Error())
		}
		return vm.DoubleVal(f), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "doubleValue", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.UnboxValue("D", self), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "floatValue", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(vm.UnboxValue("D", self).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(vm.UnboxValue("D", self).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(vm.UnboxValue("D", self).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(strconv.FormatFloat(vm.UnboxValue("D", self).Double(), 'g', -1, 64))), nil
	})
	cmpDouble := func(a, b float64) int32 {
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		aNaN, bNaN := math.IsNaN(a), math.IsNaN(b)
		if aNaN && !bNaN {
			return 1
		}
		if !aNaN && bNaN {
			return -1
		}
		return 0
	}
	v.RegisterNative("Ljava/lang/Double;", "isNaN", "(D)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsNaN(args[0].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "isNaN", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsNaN(self.GetField("value").Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "isInfinite", "(D)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsInf(args[0].Double(), 0)), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "isInfinite", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(math.IsInf(self.GetField("value").Double(), 0)), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compare", "(DD)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(cmpDouble(args[0].Double(), args[1].Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compareTo", "(Ljava/lang/Double;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(cmpDouble(vm.UnboxValue("D", self).Double(), vm.UnboxValue("D", args[0].Ref).Double())), nil
	})
	v.RegisterNative("Ljava/lang/Double;", "compareTo", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(cmpDouble(vm.UnboxValue("D", self).Double(), vm.UnboxValue("D", args[0].Ref).Double())), nil
	})

	// Boolean
	v.RegisterHostClass("Ljava/lang/Boolean;", "Ljava/lang/Object;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Boolean;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("Z"))))
	trueObj := vm.BoxValue(v, "Z", vm.BoolVal(true))
	falseObj := vm.BoxValue(v, "Z", vm.BoolVal(false))
	v.RegisterStaticField("Ljava/lang/Boolean;", "TRUE", "Ljava/lang/Boolean;", vm.RefVal(trueObj))
	v.RegisterStaticField("Ljava/lang/Boolean;", "FALSE", "Ljava/lang/Boolean;", vm.RefVal(falseObj))
	v.RegisterNative("Ljava/lang/Boolean;", "valueOf", "(Z)Ljava/lang/Boolean;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.RefVal(trueObj), nil
		}
		return vm.RefVal(falseObj), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "parseBoolean", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(strings.EqualFold(v.GoString(args[0].Ref), "true")), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "booleanValue", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.UnboxValue("Z", self), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Boolean;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("Z", self).Bool() == vm.UnboxValue("Z", args[0].Ref).Bool()), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if vm.UnboxValue("Z", self).Bool() {
			return vm.IntVal(1231), nil
		}
		return vm.IntVal(1237), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "toString", "(Z)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Bool() {
			return vm.RefVal(v.NewString("true")), nil
		}
		return vm.RefVal(v.NewString("false")), nil
	})
	v.RegisterNative("Ljava/lang/Boolean;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if vm.UnboxValue("Z", self).Bool() {
			return vm.RefVal(v.NewString("true")), nil
		}
		return vm.RefVal(v.NewString("false")), nil
	})

	// Byte / Short / Character
	v.RegisterHostClass("Ljava/lang/Byte;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Byte;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("B"))))
	v.RegisterNative("Ljava/lang/Byte;", "valueOf", "(B)Ljava/lang/Byte;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "B", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Byte;", "byteValue", "()B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(int8(vm.UnboxValue("B", self).Int()))), nil
	})

	v.RegisterHostClass("Ljava/lang/Short;", "Ljava/lang/Number;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Short;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("S"))))
	v.RegisterNative("Ljava/lang/Short;", "valueOf", "(S)Ljava/lang/Short;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "S", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Short;", "shortValue", "()S", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(int16(vm.UnboxValue("S", self).Int()))), nil
	})

	v.RegisterHostClass("Ljava/lang/Character;", "Ljava/lang/Object;", "Ljava/lang/Comparable;")
	v.RegisterStaticField("Ljava/lang/Character;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("C"))))
	v.RegisterNative("Ljava/lang/Character;", "valueOf", "(C)Ljava/lang/Character;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vm.BoxValue(v, "C", args[0])), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "charValue", "()C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(uint16(vm.UnboxValue("C", self).Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Character;" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(vm.UnboxValue("C", self).Int() == vm.UnboxValue("C", args[0].Ref).Int()), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(uint16(vm.UnboxValue("C", self).Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(string(rune(uint16(vm.UnboxValue("C", self).Int()))))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isDigit", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsDigit(rune(uint16(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isWhitespace", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsSpace(rune(uint16(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isSpaceChar", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsSpace(rune(uint16(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isJavaIdentifierPart", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := rune(uint16(args[0].Int()))
		return vm.BoolVal(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'), nil
	})
	charDigit := func(ch int32, radix int32) int32 {
		if radix < 2 || radix > 36 {
			return -1
		}
		var d int32 = -1
		switch {
		case ch >= '0' && ch <= '9':
			d = ch - '0'
		case ch >= 'a' && ch <= 'z':
			d = ch - 'a' + 10
		case ch >= 'A' && ch <= 'Z':
			d = ch - 'A' + 10
		}
		if d >= 0 && d < radix {
			return d
		}
		return -1
	}
	v.RegisterNative("Ljava/lang/Character;", "digit", "(CI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(charDigit(args[0].Int(), args[1].Int())), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "digit", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(charDigit(args[0].Int(), args[1].Int())), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "forDigit", "(II)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d, r := args[0].Int(), args[1].Int()
		if r < 2 || r > 36 || d < 0 || d >= r {
			return vm.IntVal(0), nil
		}
		if d < 10 {
			return vm.IntVal('0' + d), nil
		}
		return vm.IntVal('a' + d - 10), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "charCount", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() >= 0x10000 {
			return vm.IntVal(2), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toChars", "(I)[C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := utf16.Encode([]rune{rune(args[0].Int())})
		arr := v.NewArray("[C", len(u))
		for i, c := range u {
			arr.Ints()[i] = int64(c)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isHighSurrogate", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Int()
		return vm.BoolVal(c >= 0xD800 && c <= 0xDBFF), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLowSurrogate", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Int()
		return vm.BoolVal(c >= 0xDC00 && c <= 0xDFFF), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isSurrogate", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := args[0].Int()
		return vm.BoolVal(c >= 0xD800 && c <= 0xDFFF), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toCodePoint", "(CC)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(utf16.DecodeRune(rune(args[0].Int()), rune(args[1].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLetter", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsLetter(rune(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLetterOrDigit", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := rune(args[0].Int())
		return vm.BoolVal(unicode.IsLetter(r) || unicode.IsDigit(r)), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isUpperCase", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsUpper(rune(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "isLowerCase", "(C)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(unicode.IsLower(rune(args[0].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toLowerCase", "(C)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToLower(rune(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toUpperCase", "(C)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToUpper(rune(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toLowerCase", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToLower(rune(args[0].Int())))), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toUpperCase", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(unicode.ToUpper(rune(args[0].Int())))), nil
	})
	v.RegisterHostClass("Ljava/lang/ProcessBuilder;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/lang/ProcessBuilder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/lang/ProcessBuilder;", "redirectErrorStream", "(Z)Ljava/lang/ProcessBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/lang/ProcessBuilder;", "start", "()Ljava/lang/Process;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", "process execution unsupported in sandbox")
	})
	v.RegisterHostClass("Ljava/lang/Void;", "Ljava/lang/Object;")
	v.RegisterStaticField("Ljava/lang/Void;", "TYPE", "Ljava/lang/Class;", vm.RefVal(v.ClassObject(v.ResolveClass("V"))))
}

func (e *Env) registerReflection() {
	v := e.VM
	v.RegisterHostClass("Ljava/lang/reflect/AccessibleObject;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/reflect/Field;", "Ljava/lang/reflect/AccessibleObject;")
	v.RegisterHostClass("Ljava/lang/reflect/Proxy;", "Ljava/lang/Object;", "Ljava/io/Serializable;")
	var proxySeq int32
	v.RegisterNative("Ljava/lang/reflect/Proxy;", "newProxyInstance", "(Ljava/lang/ClassLoader;[Ljava/lang/Class;Ljava/lang/reflect/InvocationHandler;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ifaces []string
		if args[1].Ref != nil {
			for _, co := range args[1].Ref.Refs() {
				if co != nil {
					if c, ok := co.Data.(*vm.Class); ok && c != nil {
						ifaces = append(ifaces, c.Descriptor)
					}
				}
			}
		}
		proxySeq++
		proxyDesc := fmt.Sprintf("L$Proxy%d;", proxySeq)
		v.RegisterHostClass(proxyDesc, "Ljava/lang/reflect/Proxy;", ifaces...)
		obj := v.NewObjectWithData(proxyDesc, args[2].Ref)
		obj.SetField("h", args[2])
		return vm.RefVal(obj), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Proxy;", "isProxyClass", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				return vm.BoolVal(c.SuperName == "Ljava/lang/reflect/Proxy;"), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Proxy;", "getInvocationHandler", "(Ljava/lang/Object;)Ljava/lang/reflect/InvocationHandler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			return args[0].Ref.GetField("h"), nil
		}
		return vm.NullVal(), nil
	})
	runtimeAnnsToArray := func(v *vm.VM, anns []dex.Annotation) *vm.Object {
		var vis []dex.Annotation
		for _, a := range anns {
			if a.Visibility == 1 { // VISIBILITY_RUNTIME
				vis = append(vis, a)
			}
		}
		arr := v.NewArray("[Ljava/lang/annotation/Annotation;", len(vis))
		for i, a := range vis {
			arr.Refs()[i] = v.NewAnnotationObject(a)
		}
		return arr
	}
	findRuntimeAnn := func(v *vm.VM, anns []dex.Annotation, targetClsObj *vm.Object) *vm.Object {
		if targetClsObj == nil {
			return nil
		}
		tc, _ := targetClsObj.Data.(*vm.Class)
		if tc == nil {
			return nil
		}
		for _, a := range anns {
			if a.Visibility == 1 && a.Type == tc.Descriptor {
				return v.NewAnnotationObject(a)
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/reflect/Method;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(runtimeAnnsToArray(v, m.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getDeclaredAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(runtimeAnnsToArray(v, m.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.RefVal(findRuntimeAnn(v, m.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "isDefault", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m != nil && m.Class != nil && (m.Class.AccessFlags&0x0200) != 0 && (m.Code != nil || m.Native != nil) {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		return vm.BoolVal(m != nil && (m.AccessFlags&0x1000) != 0), nil
	})
	// Dalvik generic Signature -> java.lang.reflect.ParameterizedType & TypeVariable parser
	type paramTypeData struct {
		rawType *vm.Object
		args    []*vm.Object
		owner   *vm.Object
	}
	type typeVarData struct {
		name string
		decl *vm.Object
	}
	v.RegisterHostInterface("Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/ParameterizedType;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/TypeVariable;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/WildcardType;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/reflect/GenericArrayType;", "Ljava/lang/reflect/Type;")
	v.RegisterHostInterface("Ljava/lang/annotation/Annotation;")
	v.RegisterHostInterface("Ljava/lang/CharSequence;")
	v.RegisterHostInterface("Ljava/lang/Comparable;")
	v.RegisterHostInterface("Ljava/io/Serializable;")
	v.RegisterHostInterface("Ljava/io/Closeable;")
	v.RegisterHostInterface("Ljava/lang/AutoCloseable;")
	v.RegisterHostInterface("Ljava/lang/Runnable;")
	v.RegisterHostInterface("Ljava/util/concurrent/Callable;")
	v.RegisterHostClass("Ljava/lang/reflect/WasmAnyTypeVariable;", "Ljava/lang/Object;", "Ljava/lang/reflect/TypeVariable;", "Ljava/lang/reflect/Type;")
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tv, ok := self.Data.(*typeVarData); ok && tv != nil {
			return vm.RefVal(v.NewString(tv.name)), nil
		}
		return vm.RefVal(v.NewString("T")), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "getGenericDeclaration", "()Ljava/lang/reflect/GenericDeclaration;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if tv, ok := self.Data.(*typeVarData); ok && tv != nil {
			return vm.RefVal(tv.decl), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "getBounds", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/reflect/Type;", 1)
		arr.Refs()[0] = v.ClassObject(v.ResolveClass("Ljava/lang/Object;"))
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, _ := self.Data.(*typeVarData)
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		b, _ := args[0].Ref.Data.(*typeVarData)
		return vm.BoolVal(a != nil && b != nil && a.name == b.name && a.decl == b.decl), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyTypeVariable;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if a, ok := self.Data.(*typeVarData); ok && a != nil {
			var h int32
			for _, ch := range a.name {
				h = h*31 + ch
			}
			return vm.IntVal(h), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterHostClass("Ljava/lang/reflect/WasmAnyParameterizedType;", "Ljava/lang/Object;", "Ljava/lang/reflect/ParameterizedType;", "Ljava/lang/reflect/Type;")
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "getRawType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pt, ok := self.Data.(*paramTypeData); ok && pt != nil {
			return vm.RefVal(pt.rawType), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "getActualTypeArguments", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pt, ok := self.Data.(*paramTypeData); ok && pt != nil {
			arr := v.NewArray("[Ljava/lang/reflect/Type;", len(pt.args))
			copy(arr.Refs(), pt.args)
			return vm.RefVal(arr), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "getOwnerType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pt, ok := self.Data.(*paramTypeData); ok && pt != nil && pt.owner != nil {
			return vm.RefVal(pt.owner), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/WasmAnyParameterizedType;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == self {
			return vm.BoolVal(true), nil
		}
		a, _ := self.Data.(*paramTypeData)
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		b, _ := args[0].Ref.Data.(*paramTypeData)
		if a == nil || b == nil || a.rawType != b.rawType || len(a.args) != len(b.args) {
			return vm.BoolVal(false), nil
		}
		for i := range a.args {
			if a.args[i] != b.args[i] {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	extractDalvikSig := func(anns []dex.Annotation) string {
		for _, a := range anns {
			if a.Type == "Ldalvik/annotation/Signature;" && a.Elements != nil {
				if sl, ok := a.Elements["value"].([]any); ok {
					var sb strings.Builder
					for _, part := range sl {
						if s, ok2 := part.(string); ok2 {
							sb.WriteString(s)
						}
					}
					return sb.String()
				}
			}
		}
		return ""
	}
	var parseGenType func(sig string, pos int) (*vm.Object, int)
	parseGenType = func(sig string, pos int) (*vm.Object, int) {
		for pos < len(sig) && (sig[pos] == '+' || sig[pos] == '-') {
			pos++
		}
		if pos >= len(sig) {
			return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), pos
		}
		switch sig[pos] {
		case '*':
			return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), pos + 1
		case 'T':
			semi := strings.IndexByte(sig[pos:], ';')
			if semi < 0 {
				return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), len(sig)
			}
			return v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), pos + semi + 1
		case '[':
			start := pos
			for pos < len(sig) && sig[pos] == '[' {
				pos++
			}
			if pos < len(sig) && sig[pos] == 'L' {
				_, end := parseGenType(sig, pos)
				// raw array class descriptor
				rawEnd := strings.IndexAny(sig[pos:], "<;")
				if rawEnd >= 0 {
					return v.ClassObject(v.ResolveClass(sig[start:pos+rawEnd] + ";")), end
				}
				return v.ClassObject(v.ResolveClass("[Ljava/lang/Object;")), end
			}
			if pos < len(sig) {
				return v.ClassObject(v.ResolveClass(sig[start : pos+1])), pos + 1
			}
			return v.ClassObject(v.ResolveClass("[Ljava/lang/Object;")), pos
		case 'L':
			start := pos
			pos++
			for pos < len(sig) && sig[pos] != '<' && sig[pos] != ';' {
				pos++
			}
			rawDesc := sig[start:pos] + ";"
			rawObj := v.ClassObject(v.ResolveClass(rawDesc))
			if pos < len(sig) && sig[pos] == ';' {
				return rawObj, pos + 1
			}
			if pos < len(sig) && sig[pos] == '<' {
				pos++ // skip '<'
				var targs []*vm.Object
				for pos < len(sig) && sig[pos] != '>' {
					var ta *vm.Object
					ta, pos = parseGenType(sig, pos)
					targs = append(targs, ta)
				}
				if pos < len(sig) && sig[pos] == '>' {
					pos++
				}
				// handle inner class suffix .Inner<...>;
				for pos < len(sig) && sig[pos] == '.' {
					pos++
					inStart := pos
					for pos < len(sig) && sig[pos] != '<' && sig[pos] != ';' {
						pos++
					}
					rawDesc = strings.TrimSuffix(rawDesc, ";") + "$" + sig[inStart:pos] + ";"
					rawObj = v.ClassObject(v.ResolveClass(rawDesc))
					if pos < len(sig) && sig[pos] == '<' {
						pos++
						targs = nil
						for pos < len(sig) && sig[pos] != '>' {
							var ta *vm.Object
							ta, pos = parseGenType(sig, pos)
							targs = append(targs, ta)
						}
						if pos < len(sig) && sig[pos] == '>' {
							pos++
						}
					}
				}
				if pos < len(sig) && sig[pos] == ';' {
					pos++
				}
				if len(targs) > 0 {
					return v.NewObjectWithData("Ljava/lang/reflect/WasmAnyParameterizedType;", &paramTypeData{rawType: rawObj, args: targs}), pos
				}
				return rawObj, pos
			}
			return rawObj, pos
		default:
			ch := sig[pos : pos+1]
			return v.ClassObject(v.ResolveClass(ch)), pos + 1
		}
	}
	v.RegisterNative("Ljava/lang/reflect/Method;", "getGenericReturnType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.NullVal(), nil
		}
		if sig := extractDalvikSig(m.ParsedAnnotations); sig != "" {
			if closeIdx := strings.IndexByte(sig, ')'); closeIdx >= 0 && closeIdx+1 < len(sig) {
				t, _ := parseGenType(sig, closeIdx+1)
				return vm.RefVal(t), nil
			}
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(m.ReturnType))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getGenericParameterTypes", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
		}
		if sig := extractDalvikSig(m.ParsedAnnotations); sig != "" {
			if openIdx := strings.IndexByte(sig, '('); openIdx >= 0 {
				if closeIdx := strings.IndexByte(sig[openIdx:], ')'); closeIdx >= 0 {
					var pts []*vm.Object
					pos := openIdx + 1
					end := openIdx + closeIdx
					for pos < end {
						var pt *vm.Object
						pt, pos = parseGenType(sig, pos)
						pts = append(pts, pt)
					}
					if len(pts) == len(m.Params) {
						arr := v.NewArray("[Ljava/lang/reflect/Type;", len(pts))
						copy(arr.Refs(), pts)
						return vm.RefVal(arr), nil
					}
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Type;", len(m.Params))
		for i, p := range m.Params {
			arr.Refs()[i] = v.ClassObject(v.ResolveClass(p))
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getParameterAnnotations", "()[[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		n := 0
		if m != nil {
			n = len(m.Params)
		}
		arr := v.NewArray("[[Ljava/lang/annotation/Annotation;", n)
		for i := 0; i < n; i++ {
			if m != nil && i < len(m.ParamAnnotations) {
				arr.Refs()[i] = runtimeAnnsToArray(v, m.ParamAnnotations[i])
			} else {
				arr.Refs()[i] = v.NewArray("[Ljava/lang/annotation/Annotation;", 0)
			}
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterHostClass("Ljava/lang/reflect/Method;", "Ljava/lang/reflect/AccessibleObject;")
	v.RegisterHostClass("Ljava/lang/reflect/Constructor;", "Ljava/lang/reflect/AccessibleObject;")
	v.RegisterHostClass("Ljava/lang/reflect/Array;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/reflect/Modifier;", "Ljava/lang/Object;")

	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "setAccessible", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 {
			self.SetField("_accessible", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "isAccessible", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			return self.GetField("_accessible"), nil
		}
		return vm.BoolVal(false), nil
	})
	getClassFromObj := func(o *vm.Object) *vm.Class {
		if o == nil {
			return nil
		}
		c, _ := o.Data.(*vm.Class)
		return c
	}
	hasAnn := func(anns []string, want *vm.Class) bool {
		if want == nil {
			return false
		}
		for _, a := range anns {
			if a == want.Descriptor {
				return true
			}
		}
		return false
	}
	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "isAnnotationPresent", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := getClassFromObj(args[0].Ref)
		if m, ok := self.Data.(*vm.Method); ok && m != nil {
			return vm.BoolVal(hasAnn(m.Annotations, want)), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/AccessibleObject;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := getClassFromObj(args[0].Ref)
		if m, ok := self.Data.(*vm.Method); ok && m != nil && hasAnn(m.Annotations, want) {
			return vm.RefVal(v.NewObject(want.Descriptor)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAnnotationPresent", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		want := getClassFromObj(args[0].Ref)
		return vm.BoolVal(c != nil && hasAnn(c.Annotations, want)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		want := getClassFromObj(args[0].Ref)
		if c != nil && hasAnn(c.Annotations, want) {
			return vm.RefVal(v.NewObject(want.Descriptor)), nil
		}
		return vm.NullVal(), nil
	})

	// java.lang.Class
	v.RegisterNative("Ljava/lang/Class;", "forName", "(Ljava/lang/String;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		desc := vm.ClassNameToDescriptor(name)
		if !v.HasClass(desc) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassNotFoundException;", name)
		}
		cls := v.ResolveClass(desc)
		if exc := v.EnsureInit(cls); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.ClassObject(cls)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "forName", "(Ljava/lang/String;ZLjava/lang/ClassLoader;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		desc := vm.ClassNameToDescriptor(name)
		if !v.HasClass(desc) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassNotFoundException;", name)
		}
		cls := v.ResolveClass(desc)
		if args[1].Bool() {
			if exc := v.EnsureInit(cls); exc != nil {
				return vm.NullVal(), exc
			}
		}
		return vm.RefVal(v.ClassObject(cls)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "asSubclass", "(Ljava/lang/Class;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sub, sup := getClassFromObj(self), getClassFromObj(args[0].Ref)
		if sub != nil && sup != nil && v.IsAssignableFrom(sub, sup) {
			return vm.RefVal(self), nil
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassCastException;", "asSubclass")
	})
	v.RegisterNative("Ljava/lang/Class;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(vm.DescriptorToClassName(c.Descriptor))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getSimpleName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		n := vm.DescriptorToClassName(c.Descriptor)
		if idx := strings.LastIndexAny(n, ".$"); idx >= 0 {
			n = n[idx+1:]
		}
		return vm.RefVal(v.NewString(n)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getCanonicalName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.NullVal(), nil
		}
		n := strings.ReplaceAll(vm.DescriptorToClassName(c.Descriptor), "$", ".")
		return vm.RefVal(v.NewString(n)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAnonymousClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isLocalClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isArray", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && strings.HasPrefix(c.Descriptor, "[")), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getComponentType", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || !strings.HasPrefix(c.Descriptor, "[") {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(c.Descriptor[1:]))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isPrimitive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && len(c.Descriptor) == 1), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isInterface", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && (c.AccessFlags&dex.AccInterface) != 0), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getEnumConstants", "()[Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.NullVal(), nil
		}
		m := v.LookupDirectOrStatic(c.Descriptor, "values", "()["+c.Descriptor)
		if m == nil {
			return vm.NullVal(), nil
		}
		if exc := v.EnsureInit(c); exc != nil {
			return vm.NullVal(), exc
		}
		return v.ExecMethod(m, nil, nil)
	})
	v.RegisterHostClass("Ljava/lang/ClassLoader;", "Ljava/lang/Object;")
	defaultClassLoader := v.NewObject("Ljava/lang/ClassLoader;")
	v.RegisterNative("Ljava/lang/Class;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultClassLoader), nil
	})
	v.RegisterNative("Ljava/lang/ClassLoader;", "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		desc := vm.ClassNameToDescriptor(v.GoString(args[0].Ref))
		return vm.RefVal(v.ClassObject(v.ResolveClass(desc))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getSuperclass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || c.Super == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(c.Super)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAssignableFrom", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := getClassFromObj(self), getClassFromObj(args[0].Ref)
		return vm.BoolVal(v.IsAssignableFrom(b, a)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isInstance", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(v.IsAssignableFrom(args[0].Ref.Class, getClassFromObj(self))), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "cast", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return args[0], nil
	})
	v.RegisterNative("Ljava/lang/Class;", "newInstance", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/InstantiationException;", "null class")
		}
		obj := v.NewObject(c.Descriptor)
		if m := v.LookupDirectOrStatic(c.Descriptor, "<init>", "()V"); m != nil {
			if _, exc := v.ExecMethod(m, obj, nil); exc != nil {
				return vm.NullVal(), exc
			}
		}
		return vm.RefVal(obj), nil
	})

	findField := func(c *vm.Class, name string, declaredOnly bool) *vm.Field {
		for cur := c; cur != nil; cur = cur.Super {
			if f, ok := cur.FieldDefs[name]; ok {
				return f
			}
			if declaredOnly {
				break
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/Class;", "getField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		f := findField(c, name, false)
		if f == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchFieldException;", name)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Field;", f)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		f := findField(c, name, true)
		if f == nil {
			// Fallback to superclass search if obfuscated field moved up
			f = findField(c, name, false)
		}
		if f == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchFieldException;", name)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Field;", f)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getModifiers", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || c.AccessFlags == 0 {
			return vm.IntVal(1), nil // ACC_PUBLIC
		}
		return vm.IntVal(int32(c.AccessFlags)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getGenericSuperclass", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || c.Descriptor == "Ljava/lang/Object;" || c.SuperName == "" {
			return vm.NullVal(), nil
		}
		if sig := extractDalvikSig(c.ParsedAnnotations); sig != "" {
			pos := 0
			if strings.HasPrefix(sig, "<") {
				depth := 0
				for pos < len(sig) {
					if sig[pos] == '<' {
						depth++
					} else if sig[pos] == '>' {
						depth--
						if depth == 0 {
							pos++
							break
						}
					}
					pos++
				}
			}
			if pos < len(sig) && sig[pos] == 'L' {
				t, _ := parseGenType(sig, pos)
				return vm.RefVal(t), nil
			}
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(c.SuperName))), nil
	})
	makeStdTypeVars := func(c *vm.Class) []*vm.Object {
		if c == nil {
			return nil
		}
		co := v.ClassObject(c)
		switch c.Descriptor {
		case "Ljava/util/Collection;", "Ljava/util/List;", "Ljava/util/Set;", "Ljava/util/Queue;", "Ljava/util/Deque;",
			"Ljava/util/ArrayList;", "Ljava/util/LinkedList;", "Ljava/util/HashSet;", "Ljava/util/LinkedHashSet;", "Ljava/util/TreeSet;",
			"Ljava/lang/Iterable;":
			return []*vm.Object{v.NewObjectWithData("Ljava/lang/reflect/WasmAnyTypeVariable;", &typeVarData{name: "E", decl: co})}
		case "Ljava/util/Map;", "Ljava/util/HashMap;", "Ljava/util/LinkedHashMap;", "Ljava/util/TreeMap;", "Ljava/util/concurrent/ConcurrentHashMap;":
			return []*vm.Object{
				v.NewObjectWithData("Ljava/lang/reflect/WasmAnyTypeVariable;", &typeVarData{name: "K", decl: co}),
				v.NewObjectWithData("Ljava/lang/reflect/WasmAnyTypeVariable;", &typeVarData{name: "V", decl: co}),
			}
		}
		return nil
	}
	v.RegisterNative("Ljava/lang/Class;", "getGenericInterfaces", "()[Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil || len(c.Interfaces) == 0 {
			return vm.RefVal(v.NewArray("[Ljava/lang/reflect/Type;", 0)), nil
		}
		tvs := makeStdTypeVars(c)
		arr := v.NewArray("[Ljava/lang/reflect/Type;", len(c.Interfaces))
		for i, iname := range c.Interfaces {
			ic := v.ResolveClass(iname)
			ico := v.ClassObject(ic)
			if len(tvs) > 0 && (iname == "Ljava/util/Collection;" || iname == "Ljava/util/List;" || iname == "Ljava/util/Set;" || iname == "Ljava/lang/Iterable;" || iname == "Ljava/util/Map;") {
				arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/WasmAnyParameterizedType;", &paramTypeData{rawType: ico, args: tvs})
			} else {
				arr.Refs()[i] = ico
			}
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getTypeParameters", "()[Ljava/lang/reflect/TypeVariable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		tvs := makeStdTypeVars(c)
		arr := v.NewArray("[Ljava/lang/reflect/TypeVariable;", len(tvs))
		copy(arr.Refs(), tvs)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isAnonymousClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.BoolVal(false), nil
		}
		idx := strings.LastIndex(c.Descriptor, "$")
		if idx >= 0 && idx+1 < len(c.Descriptor)-1 {
			ch := c.Descriptor[idx+1]
			return vm.BoolVal(ch >= '0' && ch <= '9'), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isLocalClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isMemberClass", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c == nil {
			return vm.BoolVal(false), nil
		}
		idx := strings.LastIndex(c.Descriptor, "$")
		if idx >= 0 && idx+1 < len(c.Descriptor)-1 {
			ch := c.Descriptor[idx+1]
			return vm.BoolVal(!(ch >= '0' && ch <= '9')), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		return vm.BoolVal(c != nil && (c.AccessFlags&0x1000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getEnclosingClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c != nil {
			if idx := strings.LastIndex(c.Descriptor, "$"); idx > 0 {
				return vm.RefVal(v.ClassObject(v.ResolveClass(c.Descriptor[:idx] + ";"))), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		if c != nil {
			if idx := strings.LastIndex(c.Descriptor, "$"); idx > 0 {
				return vm.RefVal(v.ClassObject(v.ResolveClass(c.Descriptor[:idx] + ";"))), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := getClassFromObj(self); c != nil {
			return vm.RefVal(runtimeAnnsToArray(v, c.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := getClassFromObj(self); c != nil {
			return vm.RefVal(runtimeAnnsToArray(v, c.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := getClassFromObj(self); c != nil {
			return vm.RefVal(findRuntimeAnn(v, c.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredFields", "()[Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		arr := v.NewArray("[Ljava/lang/reflect/Field;", len(c.FieldOrder))
		for i, f := range c.FieldOrder {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Field;", f)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getFields", "()[Ljava/lang/reflect/Field;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var out []*vm.Object
		seen := map[string]bool{}
		for cur := getClassFromObj(self); cur != nil; cur = cur.Super {
			for _, f := range cur.FieldOrder {
				if seen[f.Name] {
					continue
				}
				seen[f.Name] = true
				out = append(out, v.NewObjectWithData("Ljava/lang/reflect/Field;", f))
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Field;", len(out))
		copy(arr.Refs(), out)
		return vm.RefVal(arr), nil
	})

	paramDescsFromClassArr := func(arr *vm.Object) []string {
		if arr == nil {
			return nil
		}
		out := make([]string, arr.Len())
		for i := 0; i < arr.Len(); i++ {
			if c := getClassFromObj(arr.Refs()[i]); c != nil {
				out[i] = c.Descriptor
			}
		}
		return out
	}
	matchMethod := func(c *vm.Class, name string, pDescs []string, declaredOnly bool) *vm.Method {
		for cur := c; cur != nil; cur = cur.Super {
			for _, m := range cur.MethodList {
				if m.Name != name || len(m.Params) != len(pDescs) {
					continue
				}
				ok := true
				for i, pd := range pDescs {
					if m.Params[i] != pd {
						ok = false
						break
					}
				}
				if ok {
					return m
				}
			}
			if declaredOnly {
				break
			}
		}
		return nil
	}

	v.RegisterNative("Ljava/lang/Class;", "getMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		pDescs := paramDescsFromClassArr(args[1].Ref)
		m := matchMethod(c, name, pDescs, false)
		if m == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.%s(%v)", c.Descriptor, name, pDescs))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Method;", m)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		name := v.GoString(args[0].Ref)
		pDescs := paramDescsFromClassArr(args[1].Ref)
		m := matchMethod(c, name, pDescs, true)
		if m == nil {
			m = matchMethod(c, name, pDescs, false)
		}
		if m == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.%s(%v)", c.Descriptor, name, pDescs))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Method;", m)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getConstructor", "([Ljava/lang/Class;)Ljava/lang/reflect/Constructor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		pDescs := paramDescsFromClassArr(args[0].Ref)
		m := matchMethod(c, "<init>", pDescs, true)
		if m == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.<init>(%v)", c.Descriptor, pDescs))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Constructor;", m)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredConstructor", "([Ljava/lang/Class;)Ljava/lang/reflect/Constructor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		pDescs := paramDescsFromClassArr(args[0].Ref)
		m := matchMethod(c, "<init>", pDescs, true)
		if m == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NoSuchMethodException;", fmt.Sprintf("%s.<init>(%v)", c.Descriptor, pDescs))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Constructor;", m)), nil
	})
	v.RegisterNative("Ljava/lang/Class;", "getDeclaredMethods", "()[Ljava/lang/reflect/Method;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(self)
		var ms []*vm.Method
		for _, m := range c.MethodList {
			if m.Name != "<init>" && m.Name != "<clinit>" {
				ms = append(ms, m)
			}
		}
		arr := v.NewArray("[Ljava/lang/reflect/Method;", len(ms))
		for i, m := range ms {
			arr.Refs()[i] = v.NewObjectWithData("Ljava/lang/reflect/Method;", m)
		}
		return vm.RefVal(arr), nil
	})

	// java.lang.reflect.Field
	v.RegisterNative("Ljava/lang/reflect/Field;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(f.Name)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getType", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(f.Type))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getGenericType", "()Ljava/lang/reflect/Type;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		if sig := extractDalvikSig(f.ParsedAnnotations); sig != "" {
			t, _ := parseGenType(sig, 0)
			return vm.RefVal(t), nil
		}
		return vm.RefVal(v.ClassObject(v.ResolveClass(f.Type))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "isSynthetic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal((f.AccessFlags & 0x1000) != 0), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getDeclaringClass", "()Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil || f.Class == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.ClassObject(f.Class)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getAnnotation", "(Ljava/lang/Class;)Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.RefVal(findRuntimeAnn(v, f.ParsedAnnotations, args[0].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "isAnnotationPresent", "(Ljava/lang/Class;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.BoolVal(findRuntimeAnn(v, f.ParsedAnnotations, args[0].Ref) != nil), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getAnnotations", "()[Ljava/lang/annotation/Annotation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*vm.Field); ok && f != nil {
			return vm.RefVal(runtimeAnnsToArray(v, f.ParsedAnnotations)), nil
		}
		return vm.RefVal(v.NewArray("[Ljava/lang/annotation/Annotation;", 0)), nil
	})
	// java.lang.reflect.Modifier
	v.RegisterHostClass("Ljava/lang/reflect/Modifier;", "Ljava/lang/Object;")
	modBits := map[string]int32{
		"isPublic":       0x0001,
		"isPrivate":      0x0002,
		"isProtected":    0x0004,
		"isStatic":       0x0008,
		"isFinal":        0x0010,
		"isSynchronized": 0x0020,
		"isVolatile":     0x0040,
		"isTransient":    0x0080,
		"isNative":       0x0100,
		"isInterface":    0x0200,
		"isAbstract":     0x0400,
		"isStrict":       0x0800,
	}
	for mn, bit := range modBits {
		b := bit
		v.RegisterNative("Ljava/lang/reflect/Modifier;", mn, "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal((args[0].Int() & b) != 0), nil
		})
	}
	v.RegisterNative("Ljava/lang/reflect/Field;", "getModifiers", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(f.AccessFlags)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		var val vm.Val
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			val = v.GetStaticField(f.Class.Descriptor, f.Name)
		} else {
			val = args[0].Ref.GetField(v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name))
		}
		return vm.RefVal(vm.BoxValue(v, f.Type, val)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "set", "(Ljava/lang/Object;Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.NullVal(), nil
		}
		val := vm.UnboxValue(f.Type, args[1].Ref)
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			v.SetStaticField(f.Class.Descriptor, f.Name, val)
		} else {
			args[0].Ref.SetField(v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name), val)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "setBoolean", "(Ljava/lang/Object;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f != nil {
			if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
				v.SetStaticField(f.Class.Descriptor, f.Name, args[1])
			} else {
				args[0].Ref.SetField(v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name), args[1])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "setInt", "(Ljava/lang/Object;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f != nil {
			if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
				v.SetStaticField(f.Class.Descriptor, f.Name, args[1])
			} else {
				args[0].Ref.SetField(v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name), args[1])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getInt", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.IntVal(0), nil
		}
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			return v.GetStaticField(f.Class.Descriptor, f.Name), nil
		}
		return args[0].Ref.GetField(v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Field;", "getBoolean", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f, _ := self.Data.(*vm.Field)
		if f == nil {
			return vm.BoolVal(false), nil
		}
		if (f.AccessFlags&dex.AccStatic) != 0 || args[0].Ref == nil {
			return v.GetStaticField(f.Class.Descriptor, f.Name), nil
		}
		return args[0].Ref.GetField(v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name)), nil
	})

	// java.lang.reflect.Method
	v.RegisterNative("Ljava/lang/reflect/Method;", "invoke", "(Ljava/lang/Object;[Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.NullVal(), nil
		}
		target := args[0].Ref
		argArr := args[1].Ref
		callArgs := make([]vm.Val, len(m.Params))
		for i, pt := range m.Params {
			if argArr != nil && i < argArr.Len() {
				callArgs[i] = vm.UnboxValue(pt, argArr.Refs()[i])
			}
		}
		var execM *vm.Method
		if m.IsStatic() {
			if exc := v.EnsureInit(m.Class); exc != nil {
				return vm.NullVal(), exc
			}
			execM = m
			target = nil
		} else {
			if target != nil {
				if vmM := v.LookupVirtual(target.Class, m.Name, m.Descriptor); vmM != nil {
					execM = vmM
				} else {
					execM = m
				}
			} else {
				execM = m
			}
		}
		res, exc := v.ExecMethod(execM, target, callArgs)
		if exc != nil {
			ite := v.NewThrowable("Ljava/lang/reflect/InvocationTargetException;", v.GoString(exc))
			ite.SetField("cause", vm.RefVal(exc))
			return vm.NullVal(), ite
		}
		if m.ReturnType == "V" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(vm.BoxValue(v, m.ReturnType, res)), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Method;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(m.Name)), nil
	})

	// java.lang.reflect.Constructor
	v.RegisterNative("Ljava/lang/reflect/Constructor;", "newInstance", "([Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(*vm.Method)
		if m == nil {
			return vm.NullVal(), nil
		}
		obj := v.NewObject(m.Class.Descriptor)
		argArr := args[0].Ref
		callArgs := make([]vm.Val, len(m.Params))
		for i, pt := range m.Params {
			if argArr != nil && i < argArr.Len() {
				callArgs[i] = vm.UnboxValue(pt, argArr.Refs()[i])
			}
		}
		if _, exc := v.ExecMethod(m, obj, callArgs); exc != nil {
			ite := v.NewThrowable("Ljava/lang/reflect/InvocationTargetException;", v.GoString(exc))
			ite.SetField("cause", vm.RefVal(exc))
			return vm.NullVal(), ite
		}
		return vm.RefVal(obj), nil
	})

	// java.lang.reflect.Array
	v.RegisterNative("Ljava/lang/reflect/Array;", "newInstance", "(Ljava/lang/Class;I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := getClassFromObj(args[0].Ref)
		if c == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/Object;", int(args[1].Int()))), nil
		}
		return vm.RefVal(v.NewArray("["+c.Descriptor, int(args[1].Int()))), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Array;", "getLength", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(args[0].Ref.Len())), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Array;", "get", "(Ljava/lang/Object;I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		idx := int(args[1].Int())
		if arr == nil || idx < 0 || idx >= arr.Len() {
			return vm.NullVal(), nil
		}
		if len(arr.Refs()) > idx {
			return vm.RefVal(arr.Refs()[idx]), nil
		}
		if len(arr.Bytes()) > idx {
			return vm.RefVal(vm.BoxValue(v, "B", vm.IntVal(int32(int8(arr.Bytes()[idx]))))), nil
		}
		if len(arr.Ints()) > idx {
			et := "I"
			if arr.Class != nil && arr.Class.ElemType != "" {
				et = arr.Class.ElemType
			}
			return vm.RefVal(vm.BoxValue(v, et, vm.Val{I: arr.Ints()[idx]})), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/reflect/Modifier;", "isStatic", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal((uint32(args[0].Int()) & dex.AccStatic) != 0), nil
	})
}

func javaFormat(v *vm.VM, fmtStr string, arr *vm.Object) string {
	var args []any
	if arr != nil {
		for i := 0; i < arr.Len(); i++ {
			o := arr.Refs()[i]
			if o == nil {
				args = append(args, "null")
				continue
			}
			switch o.Class.Descriptor {
			case "Ljava/lang/Integer;", "Ljava/lang/Long;", "Ljava/lang/Short;", "Ljava/lang/Byte;":
				args = append(args, vm.UnboxValue("J", o).Long())
			case "Ljava/lang/Float;", "Ljava/lang/Double;":
				args = append(args, vm.UnboxValue("D", o).Double())
			case "Ljava/lang/Boolean;":
				args = append(args, vm.UnboxValue("Z", o).Bool())
			default:
				args = append(args, v.GoString(o))
			}
		}
	}
	var out strings.Builder
	ai := 0
	for i := 0; i < len(fmtStr); i++ {
		if fmtStr[i] != '%' || i+1 >= len(fmtStr) {
			out.WriteByte(fmtStr[i])
			continue
		}
		if fmtStr[i+1] == '%' {
			out.WriteByte('%')
			i++
			continue
		}
		start := i
		i++
		for i < len(fmtStr) && strings.ContainsRune("-+ #0,.", rune(fmtStr[i])) || (i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9') {
			i++
		}
		if i >= len(fmtStr) {
			out.WriteString(fmtStr[start:])
			break
		}
		spec := fmtStr[i]
		var val any
		if ai < len(args) {
			val = args[ai]
			ai++
		}
		if spec == 's' || spec == 'S' {
			s := fmt.Sprint(val)
			if spec == 'S' {
				s = strings.ToUpper(s)
			}
			out.WriteString(s)
		} else {
			out.WriteString(fmt.Sprintf(fmtStr[start:i+1], val))
		}
	}
	return out.String()
}
