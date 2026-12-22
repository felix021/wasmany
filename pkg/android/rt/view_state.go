package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const (
	viewGroupClass        = "Landroid/view/ViewGroup;"
	viewStateParcelable   = "Landroid/os/Parcelable;"
	viewSaveDescriptor    = "()" + viewStateParcelable
	viewRestoreDescriptor = "(" + viewStateParcelable + ")V"
	viewStateSparse       = "Landroid/util/SparseArray;"
	viewStateContainer    = "(" + viewStateSparse + ")V"
)

func (e *Env) registerViewState() {
	v := e.VM
	const activity = "Landroid/app/Activity;"
	const textView = "Landroid/widget/TextView;"
	const absState = "Landroid/view/AbsSavedState;"
	const baseState = "Landroid/view/View$BaseSavedState;"
	const creatorInterface = "Landroid/os/Parcelable$Creator;"
	const creatorClass = "Landroid/view/AbsSavedState$Creator;"
	v.RegisterHostClass(absState, "Ljava/lang/Object;", viewStateParcelable)
	v.RegisterHostClass(baseState, absState)
	v.RegisterHostInterface(creatorInterface)
	v.RegisterHostClass(creatorClass, "Ljava/lang/Object;", creatorInterface)
	empty := vm.RefVal(v.NewObject(absState))
	creator := vm.RefVal(v.NewObject(creatorClass))
	v.RegisterStaticField(absState, "EMPTY_STATE", absState, empty)
	v.RegisterStaticField(absState, "CREATOR", creatorInterface, creator)
	v.RegisterNative(creatorClass, "createFromParcel", "("+parcelClass+")Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return empty, nil
	})
	v.RegisterNative(absState, "<init>", "("+viewStateParcelable+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != empty.Ref {
			self.SetField("_superState", a[0])
		}
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(" + parcelClass + ")V", "(" + parcelClass + "Ljava/lang/ClassLoader;)V"} {
		v.RegisterNative(absState, "<init>", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			state, ex := v.CallVirtual(a[0].Ref, "readParcelable", "(Ljava/lang/ClassLoader;)"+viewStateParcelable, vm.NullVal())
			if ex == nil {
				self.SetField("_superState", state)
			}
			return vm.NullVal(), ex
		})
	}
	v.RegisterNative(absState, "getSuperState", viewSaveDescriptor, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_superState"), nil
	})
	v.RegisterNative(absState, "writeToParcel", "("+parcelClass+"I)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(a[0].Ref, "writeParcelable", "("+viewStateParcelable+"I)V", self.GetField("_superState"), a[1])
	})
	v.RegisterNative(absState, "describeContents", "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative(viewClass, "onSaveInstanceState", viewSaveDescriptor, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return empty, nil
	})
	v.RegisterNative(viewClass, "onRestoreInstanceState", viewRestoreDescriptor, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil && a[0].Ref != empty.Ref {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "incompatible View saved state")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "setSaveEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_saveDisabled", vm.BoolVal(!a[0].Bool()))
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "isSaveEnabled", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(!self.GetField("_saveDisabled").Bool()), nil
	})
	v.RegisterNative(viewClass, "setSaveFromParentEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_saveFromParentDisabled", vm.BoolVal(!a[0].Bool()))
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "isSaveFromParentEnabled", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(!self.GetField("_saveFromParentDisabled").Bool()), nil
	})
	for _, dispatch := range [...]struct {
		name, traverse, selfOnly string
		save                     bool
	}{
		{"saveHierarchyState", "dispatchSaveInstanceState", "dispatchFreezeSelfOnly", true},
		{"restoreHierarchyState", "dispatchRestoreInstanceState", "dispatchThawSelfOnly", false},
	} {
		v.RegisterNative(viewClass, dispatch.name, viewStateContainer, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return v.CallVirtual(self, dispatch.traverse, viewStateContainer, args[0])
		})
		processSelf := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			n := e.getViewNode(self)
			if n.ResID == 0 || n.ResID == ^uint32(0) || self.GetField("_saveDisabled").Bool() {
				return vm.NullVal(), nil
			}
			key := vm.IntVal(int32(n.ResID))
			if dispatch.save {
				saved, ex := v.CallVirtual(self, "onSaveInstanceState", viewSaveDescriptor)
				if ex != nil || saved.Ref == nil || saved.Ref == empty.Ref {
					return vm.NullVal(), ex
				}
				return v.CallVirtual(args[0].Ref, "put", "(ILjava/lang/Object;)V", key, saved)
			}
			saved, ex := v.CallVirtual(args[0].Ref, "get", "(I)Ljava/lang/Object;", key)
			if ex != nil || saved.Ref == nil {
				return vm.NullVal(), ex
			}
			return v.CallVirtual(self, "onRestoreInstanceState", viewRestoreDescriptor, saved)
		}
		v.RegisterNative(viewClass, dispatch.traverse, viewStateContainer, processSelf)
		v.RegisterNative(viewGroupClass, dispatch.selfOnly, viewStateContainer, processSelf)
		v.RegisterNative(viewGroupClass, dispatch.traverse, viewStateContainer, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if _, ex := processSelf(v, self, args); ex != nil {
				return vm.NullVal(), ex
			}
			for _, child := range e.getViewNode(self).Children {
				if !child.Obj.GetField("_saveFromParentDisabled").Bool() {
					if _, ex := v.CallVirtual(child.Obj, dispatch.traverse, viewStateContainer, args[0]); ex != nil {
						return vm.NullVal(), ex
					}
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(textView, "setFreezesText", "(Z)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_freezesText", a[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(textView, "getFreezesText", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_freezesText").Bool() || isSubclassDesc(self.Class, "Landroid/widget/EditText;")), nil
	})
	v.RegisterNative(textView, "onSaveInstanceState", viewSaveDescriptor, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		freezes, ex := v.CallVirtual(self, "getFreezesText", "()Z")
		if ex != nil || !freezes.Bool() {
			return empty, ex
		}
		state := map[string]vm.Val{
			"android:text": vm.RefVal(v.NewString(e.getViewNode(self).Text)),
		}
		return vm.RefVal(v.NewObjectWithData(bundleClass, state)), nil
	})
	v.RegisterNative(textView, "onRestoreInstanceState", viewRestoreDescriptor, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		saved := a[0].Ref
		if saved == nil || saved == empty.Ref {
			return vm.NullVal(), nil
		}
		if saved.Class.Descriptor == bundleClass {
			if text := bundleValues(saved)["android:text"]; text.Ref != nil && text.Ref.Class.Descriptor == "Ljava/lang/String;" {
				return v.CallVirtual(self, "setText", "(Ljava/lang/CharSequence;)V", text)
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "incompatible TextView saved state")
	})
	const hierarchyKey = "android:viewHierarchyState"
	const viewsKey = "android:views"
	v.RegisterNative(activity, "onSaveInstanceState", activityStateCallback, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if root := self.GetField("_contentView").Ref; root != nil {
			items := make(map[int32]*vm.Object)
			container := vm.RefVal(v.NewObjectWithData(viewStateSparse, items))
			if _, ex := v.CallVirtual(root, "saveHierarchyState", viewStateContainer, container); ex != nil {
				return vm.NullVal(), ex
			}
			if len(items) != 0 {
				hierarchy := v.NewObjectWithData(bundleClass, map[string]vm.Val{viewsKey: container})
				bundleValues(args[0].Ref)[hierarchyKey] = vm.RefVal(hierarchy)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(activity, "onRestoreInstanceState", activityStateCallback, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		root := self.GetField("_contentView").Ref
		hierarchy := bundleUnwrapVal(bundleValues(args[0].Ref)[hierarchyKey]).Ref
		if root != nil && hierarchy != nil {
			if items := bundleUnwrapVal(bundleValues(hierarchy)[viewsKey]); items.Ref != nil {
				return v.CallVirtual(root, "restoreHierarchyState", viewStateContainer, items)
			}
		}
		return vm.NullVal(), nil
	})
}
