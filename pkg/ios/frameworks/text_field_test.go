package frameworks

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestTextFieldEditing(t *testing.T) {
	e, window, parent, _ := layoutScene()
	rt := e.RT
	rt.RegisterHostClass("CustomField", "UITextField")
	rt.RegisterHostClass("FieldEvents", "NSObject")
	ptr := rt.AllocHostObj("CustomField", nil)
	target := rt.AllocHostObj("FieldEvents", nil)
	msg := rt.CallObjC
	msg(parent, "addSubview:", ptr)
	msg(ptr, "setDelegate:", target)
	msg(ptr, "setText:", rt.MakeNSString("A😀B"))
	msg(ptr, "setSecureTextEntry:", 1)

	var events []string
	for _, spec := range []struct {
		action string
		event  uint64
	}{
		{"began:", controlEditingBegin},
		{"changed:", controlEditingChanged},
		{"ended:", controlEditingEnd},
		{"exited:", controlEditingOnExit},
		{"touched:", controlTapEvents},
	} {
		rt.AddMethod("FieldEvents", spec.action, func(rt *objc.Runtime, self uint64, sel string) {
			if rt.CPU.X[2] != ptr {
				t.Fatalf("wrong sender for %s", sel)
			}
			events = append(events, sel)
		})
		msg(ptr, "addTarget:action:forControlEvents:", target, rt.RegisterSelector(spec.action), spec.event)
	}

	var start, length uint64
	var replacement string
	allowBegin, allowEnd := true, false
	rt.AddMethod("FieldEvents", "textFieldShouldBeginEditing:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(allowBegin)
	})
	rt.AddMethod("FieldEvents", "textFieldShouldEndEditing:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(allowEnd)
	})
	rt.AddMethod("FieldEvents", "textField:shouldChangeCharactersInRange:replacementString:", func(rt *objc.Runtime, self uint64, sel string) {
		start, length, replacement = rt.CPU.X[3], rt.CPU.X[4], rt.GoString(rt.CPU.X[5])
		rt.CPU.X[0] = boolInt(replacement != "blocked")
	})
	rt.AddMethod("FieldEvents", "textFieldShouldReturn:", func(rt *objc.Runtime, self uint64, sel string) {
		msg(rt.CPU.X[2], "resignFirstResponder")
		rt.CPU.X[0] = 1
	})

	allowBegin = false
	if e.EditText(ptr, "focus", "") || e.EditText(ptr, "change", "ignored") || e.firstResponder != 0 {
		t.Fatal("delegate denied editing but the field accepted focus or input")
	}
	allowBegin = true
	if !e.TapView(ptr) || !e.EditText(ptr, "focus", "") || msg(ptr, "isEditing") != 1 {
		t.Fatal("field did not become first responder")
	}
	node := e.ExportUI().Root.Children[0].Children[0]
	if node.Class != "CustomField" || !node.TextField || !node.Editable || !node.Focused || !node.SecureTextEntry {
		t.Fatalf("incorrect text field snapshot %+v", node)
	}

	if !e.EditText(ptr, "change", "A😃B") || start != 1 || length != 2 || replacement != "😃" {
		t.Fatalf("emoji replacement = {%d, %d, %q}", start, length, replacement)
	}
	if e.EditText(ptr, "change", "AblockedB") || rt.GoString(msg(ptr, "text")) != "A😃B" {
		t.Fatal("delegate rejected replacement but the text changed")
	}
	if !e.EditText(ptr, "change", "") || rt.GoString(msg(ptr, "text")) != "" {
		t.Fatal("empty string did not clear the field")
	}
	msg(ptr, "setText:", rt.MakeNSString("programmatic"))
	if e.EditText(ptr, "blur", "ignored") || e.firstResponder != ptr {
		t.Fatal("delegate denied blur but the field resigned")
	}
	allowEnd = true
	if !e.EditText(ptr, "return", "") || msg(ptr, "isFirstResponder") != 0 ||
		!slices.Equal(events, []string{"began:", "changed:", "changed:", "ended:", "exited:"}) {
		t.Fatalf("return, delegate, or target/action order: %v", events)
	}

	allowEnd = false
	if !e.EditText(ptr, "focus", "") || msg(window, "endEditing:", 1) != 1 || e.firstResponder != 0 {
		t.Fatal("forced endEditing failed")
	}
	if !e.EditText(ptr, "focus", "") {
		t.Fatal("focus before removal failed")
	}
	msg(parent, "removeFromSuperview")
	if e.firstResponder != 0 || e.EditText(ptr, "change", "detached") {
		t.Fatal("detached field retained focus or accepted input")
	}
}
