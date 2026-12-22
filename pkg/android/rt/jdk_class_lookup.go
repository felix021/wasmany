package rt

import (
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	javaClass           = "Ljava/lang/Class;"
	javaClassLoader     = "Ljava/lang/ClassLoader;"
	javaClassLookupDesc = "(Ljava/lang/String;)Ljava/lang/Class;"
	javaClassParent     = "_wasmanyClassLoaderParent"
)

// Java reflection accepts binary names. Only Class.forName accepts array
// names, using dots inside the object component name.
func javaClassDescriptor(name string, arrays bool) string {
	if name == "" || strings.ContainsAny(name, "/\x00") {
		return ""
	}
	base := name
	rank := 0
	if name[0] == '[' {
		if !arrays {
			return ""
		}
		base = strings.TrimLeft(name, "[")
		rank = len(name) - len(base)
		if rank > 255 || len(base) == 0 {
			return ""
		}
		if len(base) == 1 {
			if strings.Contains("BCDFIJSZ", base) {
				return name
			}
			return ""
		}
		if base[0] != 'L' || base[len(base)-1] != ';' {
			return ""
		}
		base = base[1 : len(base)-1]
	}
	if base == "" || strings.ContainsAny(base, ";[") || strings.HasPrefix(base, ".") ||
		strings.HasSuffix(base, ".") || strings.Contains(base, "..") {
		return ""
	}
	return strings.Repeat("[", rank) + "L" + strings.ReplaceAll(base, ".", "/") + ";"
}

func classLookupMissing(v *vm.VM, name string) *vm.Object {
	return v.NewThrowable("Ljava/lang/ClassNotFoundException;", name)
}

func registerClassLookup(v *vm.VM) {
	v.RegisterHostClass(javaClassLoader, "Ljava/lang/Object;")
	lookup := func(v *vm.VM, name *vm.Object, arrays bool) (string, string, *vm.Object) {
		if name == nil {
			return "", "", v.NewThrowable("Ljava/lang/NullPointerException;", "class name")
		}
		text := v.GoString(name)
		desc := javaClassDescriptor(text, arrays)
		if desc == "" {
			return "", "", classLookupMissing(v, text)
		}
		return text, desc, nil
	}
	for _, desc := range []string{javaClassLookupDesc, "(Ljava/lang/String;ZLjava/lang/ClassLoader;)Ljava/lang/Class;"} {
		v.RegisterNative(javaClass, "forName", desc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			name, desc, exc := lookup(v, args[0].Ref, true)
			if exc != nil {
				return vm.NullVal(), exc
			}
			var cls *vm.Class
			loader := (*vm.Object)(nil)
			hasLoaderArg := len(args) > 1
			if hasLoaderArg {
				loader = args[2].Ref
			} else if caller := v.CallerClass(); caller != nil && caller.HasLoader() {
				loader = caller.LoaderObject()
				if loader == nil && caller.Scope != nil {
					cls = v.FindDefinedClassInScope(caller.Scope, desc)
				}
			}
			if cls == nil && loader != nil {
				component := strings.TrimLeft(desc, "[")
				if len(component) > 1 {
					arg := args[0]
					if component != desc {
						arg = vm.RefVal(v.NewString(vm.DescriptorToClassName(component)))
					}
					value, exc := v.CallVirtual(loader, "loadClass", javaClassLookupDesc, arg)
					if exc != nil {
						return vm.NullVal(), exc
					}
					if value.Ref == nil {
						return vm.NullVal(), classLookupMissing(v, name)
					}
					loaded, _ := value.Ref.Data.(*vm.Class)
					if loaded == nil || loaded.Descriptor != component {
						return vm.NullVal(), classLookupMissing(v, name)
					}
					if component == desc {
						cls = loaded
					} else {
						cls = v.ResolveClassInScope(loaded.Scope, desc)
					}
				}
			}
			if cls == nil {
				if hasLoaderArg && loader == nil {
					cls = v.FindBootstrapClass(desc)
				} else if !hasLoaderArg {
					if caller := v.CallerClass(); caller != nil && caller.HasLoader() && caller.LoaderObject() == nil {
						// Already searched caller.Scope above; do not fall through to appCL.
					} else {
						cls = v.FindDefinedClass(desc)
					}
				} else {
					cls = v.FindDefinedClass(desc)
				}
			}
			if cls == nil {
				return vm.NullVal(), classLookupMissing(v, name)
			}
			if len(args) == 1 || args[1].Bool() {
				if exc := v.EnsureInit(cls); exc != nil {
					return vm.NullVal(), exc
				}
			}
			return vm.RefVal(v.ClassObject(cls)), nil
		})
	}

	v.RegisterNative(javaClassLoader, "<init>", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		parent, exc := v.CallStatic(javaClassLoader, "getSystemClassLoader", "()"+javaClassLoader)
		if exc == nil && parent.Ref != self {
			self.SetField(javaClassParent, parent)
		}
		return vm.NullVal(), exc
	})
	v.RegisterNative(javaClassLoader, "<init>", "(Ljava/lang/ClassLoader;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField(javaClassParent, args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(javaClassLoader, "getParent", "()"+javaClassLoader, func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField(javaClassParent), nil
	})
	v.RegisterNative(javaClassLoader, "loadClass", javaClassLookupDesc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "loadClass", "(Ljava/lang/String;Z)Ljava/lang/Class;", args[0], vm.BoolVal(false))
	})
	v.RegisterNative(javaClassLoader, "loadClass", "(Ljava/lang/String;Z)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, desc, exc := lookup(v, args[0].Ref, false)
		if exc != nil {
			return vm.NullVal(), exc
		}
		if parent := self.GetField(javaClassParent).Ref; parent != nil && parent != self {
			value, exc := v.CallVirtual(parent, "loadClass", javaClassLookupDesc, args[0])
			if exc == nil && value.Ref != nil || exc != nil && !v.IsAssignableFrom(exc.Class, v.ResolveClass("Ljava/lang/ClassNotFoundException;")) {
				return value, exc
			}
		} else if cls := v.FindDefinedClass(desc); cls != nil && cls.IsHost {
			return vm.RefVal(v.ClassObject(cls)), nil
		}
		return v.CallVirtual(self, "findClass", javaClassLookupDesc, args[0])
	})
	v.RegisterNative(javaClassLoader, "findClass", javaClassLookupDesc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _, exc := lookup(v, args[0].Ref, false)
		if exc != nil {
			return vm.NullVal(), exc
		}
		return vm.NullVal(), classLookupMissing(v, name)
	})
}
