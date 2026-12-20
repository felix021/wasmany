package rt

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestDialogPresentationAndListeners(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const builder = "Landroid/app/AlertDialog$Builder;"
	const listener = "Lorg/example/Listener;"
	v.RegisterHostClass(listener, "Ljava/lang/Object;")
	var events []string
	for _, name := range []string{"onShow", "onCancel", "onDismiss"} {
		v.RegisterNative(listener, name, "(Landroid/content/DialogInterface;)V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			events = append(events, name)
			return vm.NullVal(), nil
		})
	}
	call := func(self *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		value, ex := v.CallVirtual(self, name, desc, args...)
		if ex != nil {
			t.Fatal(name, v.FormatException(ex))
		}
		return value
	}
	b := v.NewObject(builder)
	call(b, "<init>", "(Landroid/content/Context;)V", vm.NullVal())
	l := vm.RefVal(v.NewObject(listener))
	call(b, "setOnCancelListener", "(Landroid/content/DialogInterface$OnCancelListener;)"+builder, l)
	call(b, "setOnDismissListener", "(Landroid/content/DialogInterface$OnDismissListener;)"+builder, l)
	call(b, "setPositiveButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)"+builder, vm.RefVal(v.NewString("OK")), vm.NullVal())
	one := call(b, "show", "()Landroid/app/AlertDialog;").Ref
	first := e.ExportUI().Dialog.DialogID
	if !call(one, "isShowing", "()Z").Bool() {
		t.Fatal("builder dialog should be showing")
	}
	two := call(b, "create", "()Landroid/app/AlertDialog;").Ref
	if e.ActiveDialog.DialogObj != one {
		t.Fatal("creating a second dialog changed the visible presentation")
	}
	call(two, "setOnShowListener", "(Landroid/content/DialogInterface$OnShowListener;)V", l)
	call(two, "show", "()V")
	second := e.ExportUI().Dialog.DialogID
	call(one, "dismiss", "()V")
	v.DrainQueues(0)
	if second == first || e.ActiveDialog == nil || e.ActiveDialog.DialogObj != two || e.SubmitDialog(first, 0, nil) {
		t.Fatal("old dialog replaced or submitted new dialog")
	}
	call(two, "cancel", "()V")
	call(two, "dismiss", "()V")
	v.DrainQueues(0)
	if !slices.Equal(events, []string{"onShow", "onDismiss", "onCancel", "onDismiss"}) {
		t.Fatalf("events: %q", events)
	}
	events = nil
	call(two, "show", "()V")
	if e.SubmitDialog(second, 0, nil) || !e.SubmitDialog(e.ExportUI().Dialog.DialogID, 0, nil) {
		t.Fatal("wrong presentation consumed the tap")
	}
	if !slices.Equal(events, []string{"onShow", "onDismiss"}) || call(two, "isShowing", "()Z").Bool() {
		t.Fatalf("action dismissal: %q", events)
	}
}
