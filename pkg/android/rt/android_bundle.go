package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const bundleClass = "Landroid/os/Bundle;"

// bundleNullSentinel distinguishes an explicit null reference inserted via putString/putParcelable/etc.
// from an unboxed raw primitive value (Ref == nil) inserted by legacy host callers.
var bundleNullSentinel = &vm.Object{Class: &vm.Class{Descriptor: "Lwasmany/internal/BundleNull;"}}

func bundleWrapRef(val vm.Val) vm.Val {
	if val.Ref == nil {
		return vm.RefVal(bundleNullSentinel)
	}
	return val
}

func bundleUnwrapVal(val vm.Val) vm.Val {
	if val.Ref == bundleNullSentinel {
		return vm.NullVal()
	}
	return val
}

var bundlePrimitives = [...]struct{ name, kind, box string }{
	{"Boolean", "Z", "Ljava/lang/Boolean;"},
	{"Byte", "B", "Ljava/lang/Byte;"},
	{"Char", "C", "Ljava/lang/Character;"},
	{"Short", "S", "Ljava/lang/Short;"},
	{"Int", "I", "Ljava/lang/Integer;"},
	{"Long", "J", "Ljava/lang/Long;"},
	{"Float", "F", "Ljava/lang/Float;"},
	{"Double", "D", "Ljava/lang/Double;"},
}

func bundlePrimitiveKind(box string) string {
	for _, p := range bundlePrimitives {
		if p.box == box {
			return p.kind
		}
	}
	return ""
}

func bundleValues(o *vm.Object) map[string]vm.Val {
	if o == nil {
		return nil
	}
	if m, ok := o.Data.(map[string]vm.Val); ok && m != nil {
		return m
	}
	m := make(map[string]vm.Val)
	o.Data = m
	return m
}

func (e *Env) registerBundles() {
	v := e.VM
	const base = "Landroid/os/BaseBundle;"
	const str = "Ljava/lang/String;"
	const parcelable = "Landroid/os/Parcelable;"
	v.RegisterHostInterface(parcelable)
	v.RegisterHostClass(base, "Ljava/lang/Object;")
	v.RegisterHostClass(bundleClass, base, parcelable)
	v.RegisterHostClass("Landroid/os/PersistableBundle;", base, parcelable)
	initEmpty := func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]vm.Val)
		return vm.NullVal(), nil
	}
	v.RegisterNative(base, "<init>", "", initEmpty)
	v.RegisterNative(bundleClass, "<init>", "", initEmpty)
	v.RegisterNative(bundleClass, "<init>", "("+bundleClass+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dst := make(map[string]vm.Val)
		for key, value := range bundleValues(args[0].Ref) {
			dst[key] = value
		}
		self.Data = dst
		self.SetField("_classLoader", args[0].Ref.GetField("_classLoader"))
		return vm.NullVal(), nil
	})
	v.RegisterNative(bundleClass, "putAll", "("+bundleClass+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dst := bundleValues(self)
		for key, value := range bundleValues(args[0].Ref) {
			dst[key] = value
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(bundleClass, "setClassLoader", "(Ljava/lang/ClassLoader;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_classLoader", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(bundleClass, "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_classLoader"), nil
	})
	v.RegisterNative(base, "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(len(bundleValues(self)) == 0), nil
	})
	v.RegisterNative(base, "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(bundleValues(self)))), nil
	})
	v.RegisterNative(base, "remove", "("+str+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(bundleValues(self), v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative(base, "clear", "()V", initEmpty)
	v.RegisterNative(base, "containsKey", "("+str+")Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := bundleValues(self)[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative(base, "keySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		keys := make([]*vm.Object, 0, len(bundleValues(self)))
		for key := range bundleValues(self) {
			keys = append(keys, v.NewString(key))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: keys})), nil
	})
	v.RegisterNative(base, "get", "("+str+")Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return bundleUnwrapVal(bundleValues(self)[v.GoString(args[0].Ref)]), nil
	})
	for _, p := range bundlePrimitives {
		v.RegisterNative(base, "put"+p.name, "("+str+p.kind+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			bundleValues(self)[v.GoString(args[0].Ref)] = vm.RefVal(vm.BoxValue(v, p.kind, args[1]))
			return vm.NullVal(), nil
		})
		get := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			val, ok := bundleValues(self)[v.GoString(args[0].Ref)]
			if ok {
				if val.Ref == nil { // Legacy host-created Bundles, including Intent extras.
					return val, nil
				}
				if val.Ref.Class.Descriptor == p.box {
					return vm.UnboxValue(p.kind, val.Ref), nil
				}
			}
			if len(args) > 1 {
				return args[1], nil
			}
			return vm.NullVal(), nil
		}
		v.RegisterNative(base, "get"+p.name, "("+str+")"+p.kind, get)
		v.RegisterNative(base, "get"+p.name, "("+str+p.kind+")"+p.kind, get)
	}
	for _, entry := range [...]struct{ owner, name, desc string }{
		{base, "String", str}, {base, "StringArray", "[" + str},
		{base, "BooleanArray", "[Z"}, {base, "IntArray", "[I"}, {base, "LongArray", "[J"}, {base, "DoubleArray", "[D"},
		{bundleClass, "ByteArray", "[B"}, {bundleClass, "CharArray", "[C"}, {bundleClass, "ShortArray", "[S"}, {bundleClass, "FloatArray", "[F"},
		{bundleClass, "StringArrayList", "Ljava/util/ArrayList;"},
		{bundleClass, "IntegerArrayList", "Ljava/util/ArrayList;"},
		{bundleClass, "ParcelableArrayList", "Ljava/util/ArrayList;"},
		{bundleClass, "SparseParcelableArray", "Landroid/util/SparseArray;"},
		{bundleClass, "Serializable", "Ljava/io/Serializable;"},
		{bundleClass, "Parcelable", parcelable}, {bundleClass, "ParcelableArray", "[" + parcelable},
	} {
		v.RegisterNative(entry.owner, "put"+entry.name, "("+str+entry.desc+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			bundleValues(self)[v.GoString(args[0].Ref)] = bundleWrapRef(args[1])
			return vm.NullVal(), nil
		})
		v.RegisterNative(entry.owner, "get"+entry.name, "("+str+")"+entry.desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			val := bundleUnwrapVal(bundleValues(self)[v.GoString(args[0].Ref)])
			if val.Ref != nil && (entry.desc == str || entry.desc[0] == '[') &&
				!v.IsAssignableFrom(val.Ref.Class, v.ResolveClass(entry.desc)) {
				return vm.NullVal(), nil
			}
			return val, nil
		})
	}
	v.RegisterNative(base, "getString", "("+str+str+")"+str, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val := bundleValues(self)[v.GoString(args[0].Ref)]; val.Ref != nil && val.Ref.Class.Descriptor == str {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative(bundleClass, "getParcelable", "("+str+"Ljava/lang/Class;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Parcelable class")
		}
		class, _ := args[1].Ref.Data.(*vm.Class)
		val := bundleUnwrapVal(bundleValues(self)[v.GoString(args[0].Ref)])
		if val.Ref == nil || class == nil || !v.IsAssignableFrom(val.Ref.Class, class) {
			return vm.NullVal(), nil
		}
		return val, nil
	})
}
