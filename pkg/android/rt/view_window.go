package rt

import "github.com/felix021/wasmany/pkg/android/vm"

// A temporary detach during a ViewGroup layout preserves the window.
// Only permanent removal and changes of the window root end attachment.
func (e *Env) setViewWindow(n *ViewNode, attached bool) {
	if n == nil || n.Obj == nil || n.attached == attached {
		return
	}
	n.attached = attached
	method := "onAttachedToWindow"
	if attached {
		e.assignGuestRowToken(n)
	} else {
		method = "onDetachedFromWindow"
		n.recycledRowToken = 0
		if n.listRow != nil {
			n.listRow.token = e.newListRowToken()
		}
	}
	if m := e.VM.LookupVirtual(n.Obj.Class, method, "()V"); m != nil && m.Code != nil {
		if _, ex := e.VM.ExecMethod(m, n.Obj, nil); ex != nil {
			e.VM.Log("[window] %s.%s exc: %s", n.Tag, method, e.VM.FormatException(ex))
		}
	}
	// The callback can add and remove views.
	for _, child := range n.Children {
		if child != nil && child.Parent == n {
			e.setViewWindow(child, attached)
		}
	}
}

func (e *Env) registerViewWindow() {
	v := e.VM
	const view = "Landroid/view/View;"
	var windowHandler *vm.Object // all windows run on the main looper, so they share one
	v.RegisterNative(view, "getHandler", "()Landroid/os/Handler;", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if !e.getViewNode(self).attached {
			return vm.NullVal(), nil
		}
		if windowHandler == nil {
			windowHandler = v.NewObject("Landroid/os/Handler;")
		}
		return vm.RefVal(windowHandler), nil
	})
	v.RegisterNative(view, "isAttachedToWindow", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).attached), nil
	})
	for _, name := range []string{"onAttachedToWindow", "onDetachedFromWindow"} {
		v.RegisterNative(view, name, "()V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative(view, "isLayoutRequested", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).layoutRequested), nil
	})
}
