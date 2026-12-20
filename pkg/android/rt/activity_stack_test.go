package rt

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestAndroidActivityStackRestoresPreviousScreen(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const activity = "Landroid/app/Activity;"
	const editor = "Ltest/Editor;"
	const preview = "Ltest/Preview;"
	v.RegisterHostClass(editor, activity)
	v.RegisterHostClass(preview, activity)
	var destroyed []string
	for _, class := range []string{editor, preview} {
		v.RegisterNative(class, "onCreate", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			view := v.NewObject("Landroid/widget/TextView;")
			e.getViewNode(view).Text = class
			return v.CallVirtual(self, "setContentView", "(Landroid/view/View;)V", vm.RefVal(view))
		})
		v.RegisterNative(class, "onDestroy", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
			destroyed = append(destroyed, class)
			return vm.NullVal(), nil
		})
	}
	main := v.NewObject(activity)
	mainView := v.NewObject("Landroid/widget/TextView;")
	e.MainAct, e.TopAct = main, main
	_, _ = v.CallVirtual(main, "setContentView", "(Landroid/view/View;)V", vm.RefVal(mainView))
	e.ActiveWebURL = "about:blank"
	e.LayoutIfNeeded()

	launch := func(class string) *vm.Object {
		t.Helper()
		intent := v.NewObject("Landroid/content/Intent;")
		_, ex := v.CallVirtual(intent, "<init>", "(Landroid/content/Context;Ljava/lang/Class;)V",
			vm.RefVal(e.TopAct), vm.RefVal(v.ClassObject(v.ResolveClass(class))))
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		e.LaunchActivityIntent(intent)
		snap := e.ExportUI()
		if snap.Root.Text != class || !snap.CanGoBack || snap.Overlay != nil || snap.WebView != nil {
			t.Fatalf("wrong visible screen for %s", class)
		}
		return e.TopAct
	}
	middle := launch(editor)
	front := launch(preview)
	_, _ = v.CallVirtual(middle, "finish", "()V")
	v.DrainQueues(2000)
	if e.TopAct != front || !slices.Equal(destroyed, []string{editor}) {
		t.Fatalf("finishing the background editor changed the current screen: %v", destroyed)
	}
	if !e.Back() || e.TopAct != main || e.RootView.Obj != mainView || e.ExportUI().CanGoBack {
		t.Fatal("back failed to restore the original Activity and View")
	}
	if e.ActiveWebURL != "about:blank" || !slices.Equal(destroyed, []string{editor, preview}) {
		t.Fatalf("restored web URL %q, destroyed Activities %v", e.ActiveWebURL, destroyed)
	}
}

func TestAndroidActivityResultDeliveredBeforeResume(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const activity = "Landroid/app/Activity;"
	const parent = "Ltest/ResultParent;"
	const child = "Ltest/ResultChild;"
	const intentClass = "Landroid/content/Intent;"
	v.RegisterHostClass(parent, activity)
	v.RegisterHostClass(child, activity)
	var events []string
	resultIntent := v.NewObject(intentClass)
	wantCode := int32(8)
	var wantData = resultIntent
	v.RegisterNative(parent, "onActivityResult", "(IILandroid/content/Intent;)V", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() != 1705 || args[1].Int() != wantCode || args[2].Ref != wantData {
			t.Fatalf("wrong Activity result: %d / %d / %v", args[0].Int(), args[1].Int(), args[2].Ref)
		}
		events = append(events, "result")
		return vm.NullVal(), nil
	})
	v.RegisterNative(parent, "onResume", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		events = append(events, "resume")
		return vm.NullVal(), nil
	})
	main := v.NewObject(parent)
	e.MainAct, e.TopAct = main, main
	call := func(object *vm.Object, method, desc string, args ...vm.Val) {
		t.Helper()
		if _, ex := v.CallVirtual(object, method, desc, args...); ex != nil {
			t.Fatal(v.FormatException(ex))
		}
	}
	start := func() {
		t.Helper()
		target := v.NewObject(intentClass)
		call(target, "<init>", "(Landroid/content/Context;Ljava/lang/Class;)V", vm.RefVal(main), vm.RefVal(v.ClassObject(v.ResolveClass(child))))
		call(main, "startActivityForResult", "(Landroid/content/Intent;ILandroid/os/Bundle;)V", vm.RefVal(target), vm.IntVal(1705), vm.NullVal())
		if e.TopAct == main {
			t.Fatal("explicit result Activity did not open")
		}
	}
	start()
	call(e.TopAct, "setResult", "(ILandroid/content/Intent;)V", vm.IntVal(wantCode), vm.RefVal(resultIntent))
	call(e.TopAct, "finish", "()V")
	v.DrainQueues(2000)
	wantCode, wantData = 0, nil
	start()
	e.Back()
	if e.TopAct != main || !slices.Equal(events, []string{"result", "resume", "result", "resume"}) {
		t.Fatalf("wrong result or resume ordering: %v", events)
	}
}
