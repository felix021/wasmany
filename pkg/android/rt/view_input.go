package rt

import (
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	activityClass        = "Landroid/app/Activity;"
	keyDispatchSignature = "(" + keyEventClass + ")Z"
	keyCallbackSignature = "(I" + keyEventClass + ")Z"
)

// DispatchKey delivers Android key codes through the existing host entry point.
func (e *Env) DispatchKey(action, keyCode int32) {
	e.DispatchKeyWithMeta(action, keyCode, 0, 0)
}

// DispatchKeyWithMeta delivers physical key events to native and Java input handlers.
func (e *Env) DispatchKeyWithMeta(action, keyCode, metaState, repeatCount int32) bool {
	if action < keyDown || action > keyMultiple {
		return false
	}
	metaState = normalizedMeta(metaState)
	repeatCount = max(0, repeatCount)
	if hook := e.NativeKeyWithMetaHook; hook != nil {
		hook(action, keyCode, metaState, repeatCount)
	} else if hook := e.NativeKeyHook; hook != nil {
		hook(action, keyCode)
	}
	v := e.VM
	v.LockGIL()
	defer v.UnlockGIL()
	if e.TopAct == nil || e.backgrounded {
		return false
	}
	now := time.Since(e.StartTime).Milliseconds() + 60_000
	d := keyEventData{Action: action, KeyCode: keyCode, repeat: repeatCount,
		meta: metaState, device: -1, source: keySourceKeyboard, downTime: now, eventTime: now}
	if keyCode > 0 && keyCode < int32(len(keyCodeNames)) {
		switch action {
		case keyDown:
			if down := e.keyDownTimes[keyCode]; repeatCount > 0 && down != 0 {
				d.downTime = down
				if repeatCount == 1 {
					d.flags |= keyFlagLongPress
				}
			} else {
				if e.keyDownTimes == nil {
					e.keyDownTimes = make(map[int32]int64)
				}
				e.keyDownTimes[keyCode] = now
			}
		case keyUp:
			if down := e.keyDownTimes[keyCode]; down != 0 {
				d.downTime = down
			}
			delete(e.keyDownTimes, keyCode)
		}
	}
	event := v.NewObjectWithData(keyEventClass, &d)
	handled, ex := v.CallVirtual(e.TopAct, "dispatchKeyEvent", keyDispatchSignature, vm.RefVal(event))
	if ex != nil {
		v.Log("[ui] dispatchKeyEvent: %s", v.FormatException(ex))
	}
	v.DrainQueues(1000)
	return ex == nil && handled.Bool()
}

func dispatchKeyCallback(v *vm.VM, receiver, key *vm.Object) (vm.Val, *vm.Object) {
	ev := getKeyEvent(key)
	if ev == nil {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "KeyEvent")
	}
	code := vm.IntVal(ev.KeyCode)
	switch ev.Action {
	case keyDown:
		return v.CallVirtual(receiver, "onKeyDown", keyCallbackSignature, code, vm.RefVal(key))
	case keyUp:
		return v.CallVirtual(receiver, "onKeyUp", keyCallbackSignature, code, vm.RefVal(key))
	case keyMultiple:
		result, ex := v.CallVirtual(receiver, "onKeyMultiple", "(II"+keyEventClass+")Z", code, vm.IntVal(ev.repeat), vm.RefVal(key))
		if result.Bool() || ex != nil || ev.KeyCode == 0 {
			return result, ex
		}
		action, repeat := ev.Action, ev.repeat
		defer func() { ev.Action, ev.repeat = action, repeat }()
		ev.Action, ev.repeat = keyDown, 0
		result, ex = v.CallVirtual(receiver, "onKeyDown", keyCallbackSignature, code, vm.RefVal(key))
		if result.Bool() && ex == nil {
			ev.Action = keyUp
			_, ex = v.CallVirtual(receiver, "onKeyUp", keyCallbackSignature, code, vm.RefVal(key))
		}
		return result, ex
	}
	return vm.BoolVal(false), nil
}

func (n *ViewNode) keyboardFocus() *ViewNode {
	for n != nil {
		if n.focusedSelf {
			return n
		}
		child := n.focusedChild
		if child == nil || child.Parent != n {
			break
		}
		n = child
	}
	return nil
}

func (n *ViewNode) clearKeyboardFocus() {
	n.focusedSelf = false
	for n.Parent != nil && n.Parent.focusedChild == n {
		n.Parent.focusedChild = nil
		n = n.Parent
	}
}

func (n *ViewNode) focusable() bool {
	return n.focusability == 1 || n.focusability == 0 && (n.handlesClick() || n.Tag == "EditText")
}

func (e *Env) setKeyboardFocus(node *ViewNode) (vm.Val, *vm.Object) {
	root := node
	for {
		if root.Visibility != 0 || !root.Enabled {
			return vm.BoolVal(false), nil
		}
		if root.Parent == nil {
			break
		}
		root = root.Parent
	}
	old := root.keyboardFocus()
	if old == node {
		return vm.BoolVal(true), nil
	}
	if old != nil {
		old.clearKeyboardFocus()
	}
	wasFocused := node.focusedSelf
	node.focusedSelf = true
	for child := node; child.Parent != nil; child = child.Parent {
		child.Parent.focusedChild = child
	}
	if old != nil {
		if ex := e.notifyKeyboardFocus(old, false); ex != nil {
			return vm.BoolVal(true), ex
		}
	}
	if node.focusedSelf && !wasFocused {
		return vm.BoolVal(true), e.notifyKeyboardFocus(node, true)
	}
	return vm.BoolVal(true), nil
}

func (e *Env) adoptChildFocus(child *ViewNode) {
	if child.focusedSelf || child.focusedChild != nil {
		if focus := child.keyboardFocus(); focus != nil {
			if _, ex := e.setKeyboardFocus(focus); ex != nil {
				e.VM.Log("[ui] onFocusChange: %s", e.VM.FormatException(ex))
			}
		}
	}
}

func (e *Env) notifyKeyboardFocus(node *ViewNode, hasFocus bool) *vm.Object {
	if listener := node.Obj.GetField("_focusListener").Ref; listener != nil {
		_, ex := e.VM.CallVirtual(listener, "onFocusChange", "(Landroid/view/View;Z)V", vm.RefVal(node.Obj), vm.BoolVal(hasFocus))
		return ex
	}
	return nil
}

func (e *Env) registerViewInput() {
	v := e.VM
	v.RegisterHostInterface("Landroid/view/View$OnClickListener;")
	v.RegisterHostInterface("Landroid/view/View$OnLongClickListener;")
	v.RegisterHostInterface("Landroid/view/View$OnKeyListener;")
	v.RegisterHostInterface("Landroid/view/View$OnFocusChangeListener;")
	v.RegisterNative(viewClass, "setOnClickListener", "(Landroid/view/View$OnClickListener;)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		node := e.getViewNode(self)
		node.OnClick = a[0].Ref
		node.Clickable, node.clickDisabled = true, false
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "hasOnClickListeners", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).OnClick != nil), nil
	})
	for _, method := range []string{"performClick", "callOnClick"} {
		v.RegisterNative(viewClass, method, "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if listener := e.getViewNode(self).OnClick; listener != nil {
				_, ex := v.CallVirtual(listener, "onClick", "(Landroid/view/View;)V", vm.RefVal(self))
				return vm.BoolVal(true), ex
			}
			return vm.BoolVal(false), nil
		})
	}
	v.RegisterNative(viewClass, "setOnLongClickListener", "(Landroid/view/View$OnLongClickListener;)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_longClickListener", a[0])
		self.SetField("_longClickable", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "hasOnLongClickListeners", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_longClickListener").Ref != nil), nil
	})
	v.RegisterNative(viewClass, "setLongClickable", "(Z)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_longClickable", a[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "isLongClickable", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_longClickable").Bool()), nil
	})
	for _, sig := range []string{"()Z", "(FF)Z"} {
		v.RegisterNative(viewClass, "performLongClick", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if listener := self.GetField("_longClickListener").Ref; listener != nil {
				handled, ex := v.CallVirtual(listener, "onLongClick", "(Landroid/view/View;)Z", vm.RefVal(self))
				if handled.Bool() || ex != nil {
					return handled, ex
				}
			}
			if sig == "()Z" {
				return v.CallVirtual(self, "showContextMenu", "()Z")
			}
			return v.CallVirtual(self, "showContextMenu", "(FF)Z", a...)
		})
	}
	for _, sig := range []string{"()Z", "(FF)Z"} {
		v.RegisterNative(viewClass, "showContextMenu", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
	}
	v.RegisterNative(viewClass, "setOnKeyListener", "(Landroid/view/View$OnKeyListener;)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_keyListener", a[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "setOnFocusChangeListener", "(Landroid/view/View$OnFocusChangeListener;)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_focusListener", a[0])
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"()Z", "(I)Z", "(ILandroid/graphics/Rect;)Z"} {
		v.RegisterNative(viewClass, "requestFocus", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			n := e.getViewNode(self)
			if !n.focusable() {
				return vm.BoolVal(false), nil
			}
			return e.setKeyboardFocus(n)
		})
	}
	v.RegisterNative(viewClass, "requestFocusFromTouch", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "requestFocus", "()Z")
	})
	v.RegisterNative(viewClass, "clearFocus", "()V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if focus := e.getViewNode(self).keyboardFocus(); focus != nil {
			focus.clearKeyboardFocus()
			return vm.NullVal(), e.notifyKeyboardFocus(focus, false)
		}
		return vm.NullVal(), nil
	})
	for _, method := range []struct{ name, sig string }{
		{"setFocusable", "(Z)V"}, {"setFocusable", "(I)V"}, {"setFocusableInTouchMode", "(Z)V"},
	} {
		v.RegisterNative(viewClass, method.name, method.sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			node := e.getViewNode(self)
			switch a[0].Int() {
			case 0:
				if method.name == "setFocusableInTouchMode" {
					break
				}
				node.focusability = 2
				if node.focusedSelf {
					node.clearKeyboardFocus()
					return vm.NullVal(), e.notifyKeyboardFocus(node, false)
				}
			case 1:
				node.focusability = 1
			case 16:
				node.focusability = 0
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(viewClass, "isFocusable", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).focusable()), nil
	})
	v.RegisterNative(viewClass, "isFocused", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).focusedSelf), nil
	})
	v.RegisterNative(viewClass, "hasFocus", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).keyboardFocus() != nil), nil
	})
	v.RegisterNative(viewClass, "findFocus", "()"+viewClass, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if focus := e.getViewNode(self).keyboardFocus(); focus != nil {
			return vm.RefVal(focus.Obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getFocusedChild", "()"+viewClass, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if child := e.getViewNode(self).focusedChild; child != nil {
			return vm.RefVal(child.Obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(activityClass, "getCurrentFocus", "()"+viewClass, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if e.TopAct == self {
			if focus := e.RootView.keyboardFocus(); focus != nil {
				return vm.RefVal(focus.Obj), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(activityClass, "dispatchKeyEvent", keyDispatchSignature, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if e.TopAct == self && e.RootView.keyboardFocus() != nil {
			handled, ex := v.CallVirtual(e.RootView.Obj, "dispatchKeyEvent", keyDispatchSignature, a[0])
			if handled.Bool() || ex != nil {
				return handled, ex
			}
		}
		return dispatchKeyCallback(v, self, a[0].Ref)
	})
	v.RegisterNative(viewClass, "dispatchKeyEvent", keyDispatchSignature, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		node := e.getViewNode(self)
		if child := node.focusedChild; child != nil && child.Parent == node && child.Enabled && child.Visibility == 0 {
			return v.CallVirtual(child.Obj, "dispatchKeyEvent", keyDispatchSignature, a[0])
		}
		if event := getKeyEvent(a[0].Ref); event != nil && node.Enabled {
			if listener := self.GetField("_keyListener").Ref; listener != nil {
				handled, ex := v.CallVirtual(listener, "onKey", "(Landroid/view/View;I"+keyEventClass+")Z", vm.RefVal(self), vm.IntVal(event.KeyCode), a[0])
				if handled.Bool() || ex != nil {
					return handled, ex
				}
			}
		}
		return dispatchKeyCallback(v, self, a[0].Ref)
	})
	for _, cls := range []string{activityClass, viewClass} {
		for _, method := range []struct{ name, desc string }{
			{"onKeyDown", keyCallbackSignature}, {"onKeyUp", keyCallbackSignature},
			{"onKeyLongPress", keyCallbackSignature}, {"onKeyMultiple", "(II" + keyEventClass + ")Z"},
		} {
			v.RegisterNative(cls, method.name, method.desc, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
				if cls == activityClass && method.name == "onKeyUp" && a[0].Int() == 4 {
					event := getKeyEvent(a[1].Ref)
					if event != nil && event.flags&keyFlagCanceled == 0 {
						_, ex := v.CallVirtual(self, "onBackPressed", "()V")
						return vm.BoolVal(true), ex
					}
				}
				return vm.BoolVal(false), nil
			})
		}
	}
}
