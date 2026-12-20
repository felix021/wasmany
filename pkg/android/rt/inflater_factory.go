package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const (
	inflaterClass = "Landroid/view/LayoutInflater;"
	inflateView   = "(Ljava/lang/String;Landroid/content/Context;Landroid/util/AttributeSet;)Landroid/view/View;"
	inflateChild  = "(Landroid/view/View;Ljava/lang/String;Landroid/content/Context;Landroid/util/AttributeSet;)Landroid/view/View;"
	viewCtor      = "(Landroid/content/Context;Landroid/util/AttributeSet;)V"
)

func (e *Env) registerInflaterFactory() {
	v := e.VM
	const activity = "Landroid/app/Activity;"
	v.RegisterNative(activity, "onCreateView", inflateView, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(activity, "onCreateView", inflateChild, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "onCreateView", inflateView, args[1:]...)
	})
	v.RegisterNative(inflaterClass, "createView", "(Ljava/lang/String;Ljava/lang/String;Landroid/util/AttributeSet;)Landroid/view/View;",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ctx, ex := v.CallVirtual(self, "getContext", "()Landroid/content/Context;")
			if ex != nil {
				return vm.NullVal(), ex
			}
			return e.createInflaterView(ctx, args[0], args[1], args[2])
		})
	v.RegisterNative(inflaterClass, "createView", "(Landroid/content/Context;Ljava/lang/String;Ljava/lang/String;Landroid/util/AttributeSet;)Landroid/view/View;",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return e.createInflaterView(args[0], args[1], args[2], args[3])
		})
}

func (e *Env) createInflaterView(ctx, name, prefix, attrs vm.Val) (vm.Val, *vm.Object) {
	v := e.VM
	className := v.GoString(prefix.Ref) + v.GoString(name.Ref)
	desc := vm.ClassNameToDescriptor(className)
	class := v.ResolveClass(desc)
	if class.IsStub {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassNotFoundException;", className)
	}
	if !v.IsAssignableFrom(class, v.ResolveClass("Landroid/view/View;")) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/ClassCastException;", className)
	}
	constructor := v.LookupDirectOrStatic(desc, "<init>", viewCtor)
	if !class.IsHost && (constructor == nil || constructor.Class != class) {
		return vm.NullVal(), v.NewThrowable("Landroid/view/InflateException;", "No inflater constructor for "+className)
	}
	view := v.NewObject(desc)
	if constructor != nil {
		if _, ex := v.ExecMethod(constructor, view, []vm.Val{ctx, attrs}); ex != nil {
			return vm.NullVal(), ex
		}
	}
	return vm.RefVal(view), nil
}

// The Activity is the window inflater's private factory. The public factory
// handles first refusal, then the Activity can inflate XML fragments.
func (e *Env) callInflaterFactory(li, parent *vm.Object, tag string, attrs *vm.Object) (vm.Val, *vm.Object) {
	name := vm.RefVal(e.VM.NewString(tag))
	ctx := li.GetField("mContext")
	attr := vm.RefVal(attrs)
	if factory := li.GetField("mFactory2").Ref; factory != nil {
		if view, ex := e.VM.CallVirtual(factory, "onCreateView", inflateChild, vm.RefVal(parent), name, ctx, attr); view.Ref != nil || ex != nil {
			return view, ex
		}
	} else if factory := li.GetField("mFactory").Ref; factory != nil {
		if view, ex := e.VM.CallVirtual(factory, "onCreateView", inflateView, name, ctx, attr); view.Ref != nil || ex != nil {
			return view, ex
		}
	}
	if activity := li.GetField("mPrivateFactory").Ref; activity != nil {
		return e.VM.CallVirtual(activity, "onCreateView", inflateChild, vm.RefVal(parent), name, ctx, attr)
	}
	return vm.NullVal(), nil
}
