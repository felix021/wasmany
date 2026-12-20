package rt

import (
	"os"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestLocalServiceAPK(t *testing.T) {
	path := os.Getenv("WASMANY_LOCAL_SERVICE_APK")
	if path == "" {
		t.Skip("set WASMANY_LOCAL_SERVICE_APK to the APK built by mobile/tests/local-service")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEnv(vm.New(), NewVFS(""))
	if err = e.MountAPK(data); err != nil {
		t.Fatal(err)
	}
	if err = e.Boot(); err != nil {
		t.Fatal(err)
	}
	for _, generation := range []string{"Created 1", "Created 2"} {
		for _, step := range []struct{ label, want string }{{"Bind", "Bound 42"}, {"Unbind", "Released"}} {
			root := e.ExportUI().Root
			if root == nil || len(root.Children) != 4 {
				t.Fatal("missing controls")
			}
			for _, child := range root.Children {
				if child.Text == step.label && !e.TapView(child.ID) {
					t.Fatal("tap failed")
				}
			}
			e.VM.DrainQueues(0)
			screen := e.ExportUI().Root.Children
			if screen[0].Text != step.want || screen[1].Text != generation {
				t.Fatal(screen[0].Text, screen[1].Text)
			}
		}
		if len(e.localServices) != 0 {
			t.Fatal("unbound service leaked")
		}
	}
}

func TestLocalServiceLifetime(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const cls = "Lexample/Local;"
	const client = "Lexample/Listener;"
	const bindSig = "(" + serviceIntentType + serviceConnectionType + "I)Z"
	e.Services = []ManifestProvider{{Name: "example.Local"}}
	v.RegisterHostClass(cls, serviceType)
	v.RegisterHostClass(client, "Ljava/lang/Object;", serviceConnectionType)
	var trace []string
	var instance *vm.Object
	binder := v.NewObject("Landroid/os/Binder;")
	for method, sig := range map[string]string{"onCreate": "()V", "onStartCommand": "(" + serviceIntentType + "II)I", "onBind": "(" + serviceIntentType + ")" + serviceBinderType, "onRebind": "(" + serviceIntentType + ")V", "onUnbind": "(" + serviceIntentType + ")Z", "onDestroy": "()V"} {
		v.RegisterNative(cls, method, sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			trace = append(trace, method)
			if method == "onCreate" {
				instance = self
			}
			if method == "onBind" {
				return vm.RefVal(binder), nil
			}
			return vm.BoolVal(true), nil
		})
	}
	v.RegisterNative(client, "onServiceConnected", "("+serviceNameType+serviceBinderType+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[1].Ref != binder {
			t.Error("wrong binder")
		}
		trace = append(trace, "connected")
		return vm.NullVal(), nil
	})
	owner := v.NewObject("Landroid/app/Activity;")
	one, two := vm.RefVal(v.NewObject(client)), vm.RefVal(v.NewObject(client))
	data := &intentData{comp: cls}
	intent := vm.RefVal(v.NewObjectWithData(serviceIntentType, data))
	bind := func(c vm.Val, flags int32) bool {
		t.Helper()
		got, ex := v.CallVirtual(owner, "bindService", bindSig, intent, c, vm.IntVal(flags))
		if ex != nil {
			t.Fatal(ex)
		}
		return got.Bool()
	}
	unbind := func(c vm.Val) *vm.Object {
		_, ex := v.CallVirtual(owner, "unbindService", "("+serviceConnectionType+")V", c)
		return ex
	}
	expect := func(want ...string) {
		t.Helper()
		v.DrainQueues(0)
		if !slices.Equal(trace, want) {
			t.Fatalf("got %v want %v", trace, want)
		}
		trace = nil
	}
	data.componentPkg = "foreign"
	if bind(one, 1) || unbind(one) != nil || unbind(one) == nil {
		t.Fatal("external binding lifecycle")
	}
	data.componentPkg = ""
	e.Services[0].Disabled = true
	if bind(one, 1) {
		t.Fatal("disabled service resolved")
	}
	e.Services[0].Disabled = false
	if bind(one, 0) || !bind(one, 1) || unbind(one) != nil {
		t.Fatal("cancel before dispatch")
	}
	expect()
	if len(e.localServices) != 0 {
		t.Fatal("canceled record retained")
	}
	for i := 0; i < 2; i++ {
		if got, ex := v.CallVirtual(owner, "startService", "("+serviceIntentType+")"+serviceNameType, intent); ex != nil || got.Ref == nil {
			t.Fatal(ex)
		}
	}
	if !bind(one, 0) || !bind(two, 0) || len(trace) != 0 {
		t.Fatal("asynchronous binding")
	}
	expect("onCreate", "onStartCommand", "onStartCommand", "onBind", "connected", "connected")
	unbind(one)
	expect()
	unbind(two)
	expect("onUnbind")
	if !bind(one, 0) {
		t.Fatal("rebind failed")
	}
	expect("onRebind", "connected")
	for _, id := range []int32{1, 2} {
		got, ex := v.CallVirtual(instance, "stopSelfResult", "(I)Z", vm.IntVal(id))
		if ex != nil || got.Bool() != (id == 2) {
			t.Fatal("start ID", id, got, ex)
		}
	}
	e.dispatchLifecycleCallbacks(owner, "onActivityDestroyed", "(Landroid/app/Activity;)V", vm.RefVal(owner))
	expect("onUnbind", "onDestroy")
	if len(e.localServices) != 0 {
		t.Fatal("activity retained service")
	}
}
