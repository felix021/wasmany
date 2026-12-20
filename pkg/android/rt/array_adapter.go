package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const arrayAdapterClass = "Landroid/widget/ArrayAdapter;"

type arrayAdapter struct {
	context, items *vm.Object
	layout, textID uint32
	notify         bool
}

func (e *Env) registerArrayAdapter() {
	v := e.VM
	v.RegisterHostClass(arrayAdapterClass, baseAdapterClass)
	for _, data := range []string{"", "Ljava/util/List;", "[Ljava/lang/Object;"} {
		for _, field := range []string{"", "I"} {
			desc := "(Landroid/content/Context;I" + field + data + ")V"
			v.RegisterNative(arrayAdapterClass, "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				a := &arrayAdapter{context: args[0].Ref, layout: uint32(args[1].Int()), notify: true}
				if field != "" {
					a.textID = uint32(args[2].Int())
				}
				if data != "" {
					a.items = args[len(args)-1].Ref
					if a.items == nil {
						return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "ArrayAdapter items")
					}
				} else {
					a.items = e.NewJavaList(nil)
				}
				self.Data = a
				return vm.NullVal(), nil
			})
		}
	}

	v.RegisterNative(arrayAdapterClass, "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self.Data.(*arrayAdapter).context), nil
	})
	v.RegisterNative(arrayAdapterClass, "getCount", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		a := self.Data.(*arrayAdapter)
		if a.items.Class.IsArray {
			return vm.IntVal(int32(len(a.items.Refs()))), nil
		}
		return v.CallVirtual(a.items, "size", "()I")
	})
	v.RegisterNative(arrayAdapterClass, "getItem", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a := self.Data.(*arrayAdapter)
		if a.items.Class.IsArray {
			items, pos := a.items.Refs(), args[0].Int()
			if pos < 0 || int(pos) >= len(items) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "ArrayAdapter position")
			}
			return vm.RefVal(items[pos]), nil
		}
		return v.CallVirtual(a.items, "get", "(I)Ljava/lang/Object;", args[0])
	})
	v.RegisterNative(arrayAdapterClass, "getItemId", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(args[0].Int())), nil
	})
	v.RegisterNative(arrayAdapterClass, "getView", adapterGetView, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a := self.Data.(*arrayAdapter)
		child := e.getViewNode(args[1].Ref)
		if child == nil {
			child = e.inflateWith(a.layout, e.inflater(a.context), args[2].Ref)
		}
		if child == nil {
			return vm.NullVal(), v.NewThrowable("Landroid/content/res/Resources$NotFoundException;", "ArrayAdapter row layout")
		}
		label := child
		if a.textID != 0 {
			label = findNodeByResID(child, a.textID)
		}
		if label == nil || !v.IsAssignableFrom(label.Obj.Class, v.ResolveClass("Landroid/widget/TextView;")) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "ArrayAdapter requires a TextView for the row label")
		}
		value, ex := v.CallVirtual(self, "getItem", "(I)Ljava/lang/Object;", args[0])
		if ex != nil {
			return vm.NullVal(), ex
		}
		if value.Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "ArrayAdapter row item")
		}
		if !v.IsAssignableFrom(value.Ref.Class, v.ResolveClass("Ljava/lang/CharSequence;")) {
			value, ex = v.CallVirtual(value.Ref, "toString", "()Ljava/lang/String;")
			if ex != nil {
				return vm.NullVal(), ex
			}
		}
		_, ex = v.CallVirtual(label.Obj, "setText", "(Ljava/lang/CharSequence;)V", value)
		return vm.RefVal(child.Obj), ex
	})
	for _, method := range []struct{ name, adapterDesc, collectionDesc string }{
		{"add", "(Ljava/lang/Object;)V", "(Ljava/lang/Object;)Z"},
		{"remove", "(Ljava/lang/Object;)V", "(Ljava/lang/Object;)Z"},
		{"insert", "(Ljava/lang/Object;I)V", "(ILjava/lang/Object;)V"},
		{"clear", "()V", "()V"},
	} {
		v.RegisterNative(arrayAdapterClass, method.name, method.adapterDesc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			a := self.Data.(*arrayAdapter)
			if a.items.Class.IsArray {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "ArrayAdapter backed by a fixed-size array")
			}
			name := method.name
			if name == "insert" {
				name = "add"
				args = []vm.Val{args[1], args[0]}
			}
			_, ex := v.CallVirtual(a.items, name, method.collectionDesc, args...)
			if ex == nil && a.notify {
				_, ex = v.CallVirtual(self, "notifyDataSetChanged", "()V")
			}
			return vm.NullVal(), ex
		})
	}
	v.RegisterNative(arrayAdapterClass, "setNotifyOnChange", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data.(*arrayAdapter).notify = args[0].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative(arrayAdapterClass, "notifyDataSetChanged", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		self.Data.(*arrayAdapter).notify = true
		return v.ExecMethod(v.LookupDirectOrStatic(baseAdapterClass, "notifyDataSetChanged", "()V"), self, nil)
	})
}

// This public Android layout is in the OS resource package, outside the APK.
func (e *Env) inflateSimpleListItem() *ViewNode {
	text := e.VM.NewObject("Landroid/widget/TextView;")
	lp := e.VM.NewObject("Landroid/widget/AbsListView$LayoutParams;")
	lp.SetField("width", vm.IntVal(-1))
	lp.SetField("height", vm.IntVal(-2))
	text.SetField("_lp", vm.RefVal(lp))
	text.SetField("_padL", vm.IntVal(pixelSize(16*displayDensity)))
	text.SetField("_padR", vm.IntVal(pixelSize(16*displayDensity)))
	text.SetField("_padT", vm.IntVal(pixelSize(14*displayDensity)))
	text.SetField("_padB", vm.IntVal(pixelSize(14*displayDensity)))
	node := e.getViewNode(text)
	node.ResID, node.ResName = 0x01020014, "text1"
	node.TextSizeSp = 16
	return node
}
