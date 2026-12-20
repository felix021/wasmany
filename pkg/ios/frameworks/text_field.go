package frameworks

import (
	"strings"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	controlTapEvents      uint64 = 1<<0 | 1<<6 | 1<<13
	controlValueChanged   uint64 = 1 << 12
	controlEditingBegin   uint64 = 1 << 16
	controlEditingChanged uint64 = 1 << 17
	controlEditingEnd     uint64 = 1 << 18
	controlEditingOnExit  uint64 = 1 << 19
)

const (
	textDidBegin  = "UITextFieldTextDidBeginEditingNotification"
	textDidChange = "UITextFieldTextDidChangeNotification"
	textDidEnd    = "UITextFieldTextDidEndEditingNotification"
)

type textFieldData struct {
	delegate                uint64
	secure, validatingFocus bool
}

func boolInt(v bool) uint64 {
	if v {
		return 1
	}
	return 0
}

func (e *Env) registerTextField() {
	rt := e.RT
	for _, name := range []string{textDidBegin, textDidChange, textDidEnd} {
		rt.Mem.Write64(rt.AllocDataSymbol("_"+name, 8), rt.MakeNSString(name))
	}
	rt.AddMethod("UITextField", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).textField.delegate = rt.CPU.X[2]
	})
	rt.AddMethod("UITextField", "delegate", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.getView(self).textField.delegate
	})
	rt.AddMethod("UITextField", "placeholder", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.getView(self).Placeholder)
	})
	rt.AddMethod("UITextField", "setSecureTextEntry:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).textField.secure = rt.CPU.X[2] != 0
	})
	rt.AddMethod("UITextField", "isSecureTextEntry", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(e.getView(self).textField.secure)
	})
	rt.AddMethod("UITextField", "becomeFirstResponder", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(e.beginTextEditing(e.getView(self)))
	})
	rt.AddMethod("UITextField", "resignFirstResponder", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(e.endTextEditing(self, false))
	})
	for _, selector := range []string{"isFirstResponder", "isEditing"} {
		rt.AddMethod("UITextField", selector, func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = boolInt(self == e.firstResponder)
		})
	}
	rt.AddMethod("UIView", "endEditing:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(e.endEditingInView(self, rt.CPU.X[2] != 0))
	})
	rt.AddMethod("UIControl", "sendActionsForControlEvents:", func(rt *objc.Runtime, self uint64, sel string) {
		e.sendControlActions(e.getView(self), rt.CPU.X[2])
	})
}

func (e *Env) sendControlActions(v *UIViewNode, events uint64) bool {
	sent := false
	for _, t := range v.Targets {
		if t.Events&events == 0 || t.Target == 0 || t.Action == "" {
			continue
		}
		switch strings.Count(t.Action, ":") {
		case 0:
			e.RT.CallObjC(t.Target, t.Action)
		case 1:
			e.RT.CallObjC(t.Target, t.Action, v.Ptr)
		default:
			e.RT.CallObjC(t.Target, t.Action, v.Ptr, 0)
		}
		sent = true
	}
	return sent
}

func (e *Env) textFieldCanEdit(v *UIViewNode) bool {
	if v.textField == nil || !v.Enabled || !v.Editable {
		return false
	}
	for node := v; node != nil; node = e.getView(node.Superview) {
		if node.Hidden || !node.UserInteraction {
			return false
		}
		if node.Ptr == e.KeyWindow {
			return true
		}
	}
	return false
}

func (e *Env) textDelegateHas(v *UIViewNode, selector string) bool {
	return e.RT.LookupMethod(e.RT.GetObjectClass(v.textField.delegate), selector) != nil
}

func (e *Env) textFieldAllowsFocusChange(v *UIViewNode, selector string) bool {
	if v.textField.validatingFocus {
		return false
	}
	if !e.textDelegateHas(v, selector) {
		return true
	}
	v.textField.validatingFocus = true
	defer func() { v.textField.validatingFocus = false }()
	return e.RT.CallObjC(v.textField.delegate, selector, v.Ptr) != 0
}

func (e *Env) beginTextEditing(v *UIViewNode) bool {
	if e.firstResponder == v.Ptr {
		return true
	}
	if !e.textFieldCanEdit(v) || !e.textFieldAllowsFocusChange(v, "textFieldShouldBeginEditing:") {
		return false
	}
	if e.firstResponder != 0 && !e.endTextEditing(e.firstResponder, false) {
		return false
	}
	if e.firstResponder != 0 || !e.textFieldCanEdit(v) {
		return false
	}
	e.firstResponder = v.Ptr
	if e.textDelegateHas(v, "textFieldDidBeginEditing:") {
		e.RT.CallObjC(v.textField.delegate, "textFieldDidBeginEditing:", v.Ptr)
	}
	e.sendControlActions(v, controlEditingBegin)
	e.PostNotification(textDidBegin, v.Ptr, 0)
	return true
}

func (e *Env) endTextEditing(ptr uint64, force bool) bool {
	if ptr == 0 || e.firstResponder != ptr {
		return false
	}
	v := e.getView(ptr)
	if !force && !e.textFieldAllowsFocusChange(v, "textFieldShouldEndEditing:") {
		return false
	}
	if e.firstResponder != ptr {
		return true
	}
	e.firstResponder = 0
	switch {
	case e.textDelegateHas(v, "textFieldDidEndEditing:reason:"):
		e.RT.CallObjC(v.textField.delegate, "textFieldDidEndEditing:reason:", ptr, 0)
	case e.textDelegateHas(v, "textFieldDidEndEditing:"):
		e.RT.CallObjC(v.textField.delegate, "textFieldDidEndEditing:", ptr)
	}
	e.sendControlActions(v, controlEditingEnd)
	e.PostNotification(textDidEnd, ptr, 0)
	return true
}

func (e *Env) endEditingInView(root uint64, force bool) bool {
	for ptr := e.firstResponder; ptr != 0; ptr = e.getView(ptr).Superview {
		if ptr == root {
			return e.endTextEditing(e.firstResponder, force)
		}
	}
	return false
}

// textReplacement describes the changed span in NSString's UTF-16 indexing.
// Compare whole runes so a replacement never splits a surrogate pair.
func textReplacement(old, text string) (location, length uint64, replacement string) {
	start := 0
	for start < len(old) && start < len(text) {
		r, n := utf8.DecodeRuneInString(old[start:])
		if !strings.HasPrefix(text[start:], old[start:start+n]) {
			break
		}
		start += n
		location++
		if r > 0xffff {
			location++
		}
	}
	oldEnd, newEnd := len(old), len(text)
	for oldEnd > start && newEnd > start {
		_, n := utf8.DecodeLastRuneInString(old[start:oldEnd])
		if !strings.HasSuffix(text[start:newEnd], old[oldEnd-n:oldEnd]) {
			break
		}
		oldEnd -= n
		newEnd -= n
	}
	for _, r := range old[start:oldEnd] {
		length++
		if r > 0xffff {
			length++
		}
	}
	return location, length, text[start:newEnd]
}

func (e *Env) changeTextField(v *UIViewNode, text string) bool {
	if e.firstResponder != v.Ptr && (!e.beginTextEditing(v) || e.firstResponder != v.Ptr) {
		return false
	}
	if v.Text == text {
		return true
	}
	const shouldChange = "textField:shouldChangeCharactersInRange:replacementString:"
	if e.textDelegateHas(v, shouldChange) {
		start, length, replacement := textReplacement(v.Text, text)
		if e.RT.CallObjC(v.textField.delegate, shouldChange, v.Ptr, start, length, e.RT.MakeNSString(replacement)) == 0 {
			return false
		}
	}
	if e.firstResponder != v.Ptr {
		return false
	}
	v.Text = text
	e.invalidateLayoutContent(v)
	e.sendControlActions(v, controlEditingChanged)
	e.PostNotification(textDidChange, v.Ptr, 0)
	return true
}

// EditText forwards a host text field event. Change carries the entire value,
// including the empty string. Other phases ignore the text argument.
func (e *Env) EditText(viewPtr uint64, phase, text string) bool {
	obj := e.RT.GetHostObj(viewPtr)
	if obj == nil {
		return false
	}
	v, ok := obj.Data.(*UIViewNode)
	if !ok || v.textField == nil || (phase != "blur" && (!e.canInteractWithView(viewPtr) || !e.textFieldCanEdit(v))) {
		return false
	}
	var accepted bool
	switch phase {
	case "focus":
		accepted = e.beginTextEditing(v)
	case "change":
		accepted = e.changeTextField(v, text)
	case "blur":
		accepted = e.endTextEditing(viewPtr, false)
	case "return":
		const shouldReturn = "textFieldShouldReturn:"
		if e.firstResponder == viewPtr && (!e.textDelegateHas(v, shouldReturn) ||
			e.RT.CallObjC(v.textField.delegate, shouldReturn, viewPtr) != 0) {
			e.sendControlActions(v, controlEditingOnExit)
			accepted = true
		}
	default:
		return false
	}
	e.RT.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return accepted
}
