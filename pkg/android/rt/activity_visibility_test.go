package rt

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestActivityVisibility(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const parent, child = "Ltest/Parent;", "Ltest/Child;"
	var seen []string
	for _, name := range []string{parent, child} {
		v.RegisterHostClass(name, "Landroid/app/Activity;")
		for _, method := range []string{"onPause", "onStop", "onRestart", "onStart", "onResume", "onPostResume", "onDestroy"} {
			v.RegisterNative(name, method, "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
				seen = append(seen, name+method)
				return vm.NullVal(), nil
			})
		}
	}
	e.TopAct = v.NewObject(parent)
	e.resumeActivity(e.TopAct)
	e.launchActivity(nil, child, nil, -1)
	seen = nil
	for _, hidden := range []bool{true, true, false, false} {
		e.SetBackgrounded(hidden)
	}
	if !slices.Equal(seen, []string{child + "onPause", child + "onStop", child + "onRestart", child + "onStart", child + "onResume", child + "onPostResume"}) {
		t.Fatal(seen)
	}
	seen = nil
	e.SetBackgrounded(true)
	e.finishActivity(e.TopAct)
	v.DrainQueues(20)
	if !slices.Equal(seen, []string{child + "onPause", child + "onStop", child + "onDestroy"}) {
		t.Fatal(seen)
	}
	seen = nil
	e.SetBackgrounded(false)
	if !slices.Equal(seen, []string{parent + "onRestart", parent + "onStart", parent + "onResume", parent + "onPostResume"}) {
		t.Fatal(seen)
	}
}

func TestLauncherAndChildLifecycleOrder(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.MainActivityClass = "test.Launcher"
	var seen []string
	methods := []string{"onCreate", "onStart", "onPostCreate", "onResume", "onPostResume"}
	for _, class := range []string{"Ltest/Launcher;", "Ltest/Child;"} {
		v.RegisterHostClass(class, "Landroid/app/Activity;")
		for _, method := range methods {
			descriptor := "()V"
			if method == "onCreate" || method == "onPostCreate" {
				descriptor = "(Landroid/os/Bundle;)V"
			}
			v.RegisterNative(class, method, descriptor, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
				seen = append(seen, method)
				return vm.NullVal(), nil
			})
		}
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, methods) {
		t.Errorf("launcher callbacks: %v", seen)
	}
	seen = nil
	e.launchActivity(nil, "Ltest/Child;", nil, -1)
	if !slices.Equal(seen, methods) {
		t.Errorf("child callbacks: %v", seen)
	}
	seen = nil
	e.SetBackgrounded(true)
	e.SetBackgrounded(false)
	if !slices.Equal(seen, []string{"onStart", "onResume", "onPostResume"}) {
		t.Errorf("resume callbacks: %v", seen)
	}
}

func TestActivityManifestThemeBeforeCreate(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.MainActivityClass = "test.Launcher"
	e.applicationTheme = 101
	e.activityThemes = map[string]uint32{"Ltest/Child;": 202}
	var applied []int32
	for _, class := range []string{"Ltest/Launcher;", "Ltest/Child;"} {
		v.RegisterHostClass(class, "Landroid/app/Activity;")
		v.RegisterNative(class, "setTheme", "(I)V", func(_ *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if self.GetField("mBase").Ref == nil {
				t.Error("theme applied before attach")
			}
			applied = append(applied, a[0].Int())
			self.SetField("style", a[0])
			return vm.NullVal(), nil
		})
		v.RegisterNative(class, "onCreate", "(Landroid/os/Bundle;)V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			if self.GetField("style").Int() == 0 {
				t.Errorf("%s created before setTheme", class)
			}
			return vm.NullVal(), nil
		})
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	e.launchActivity(nil, "Ltest/Child;", nil, -1)
	e.recreateActivity(e.TopAct)
	e.SetBackgrounded(true)
	e.SetBackgrounded(false)
	if !slices.Equal(applied, []int32{101, 202, 202}) {
		t.Fatalf("styles applied: %v", applied)
	}
}
