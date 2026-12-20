package rt

import "github.com/felix021/wasmany/pkg/android/vm"

type activityResult struct {
	requestCode, resultCode vm.Val
	data                    vm.Val
}

func (e *Env) registerActivityResults() {
	const activity = "Landroid/app/Activity;"
	v := e.VM
	v.RegisterStaticField(activity, "RESULT_OK", "I", vm.IntVal(-1))
	v.RegisterStaticField(activity, "RESULT_CANCELED", "I", vm.IntVal(0))
	v.RegisterNative(activity, "onActivityResult", "(IILandroid/content/Intent;)V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, desc := range []string{"(I)V", "(ILandroid/content/Intent;)V"} {
		v.RegisterNative(activity, "setResult", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("_activityResultCode", args[0])
			self.SetField("_activityResultData", vm.NullVal())
			if len(args) == 2 {
				self.SetField("_activityResultData", args[1])
			}
			return vm.NullVal(), nil
		})
	}
	for _, desc := range []string{"(Landroid/content/Intent;I)V", "(Landroid/content/Intent;ILandroid/os/Bundle;)V"} {
		v.RegisterNative(activity, "startActivityForResult", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			object := args[0].Ref
			if object == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Activity intent")
			}
			if intent, _ := object.Data.(*intentData); intent != nil {
				switch {
				case intent.comp != "":
					e.launchActivity(object, intent.comp, self, args[1].Int())
					return vm.NullVal(), nil
				case intent.action == requestRole:
					e.requestSMSRole(self, args[1], v.GoString(intent.extras[roleNameExtra].Ref))
					return vm.NullVal(), nil
				}
			}
			if len(args) == 3 {
				return v.CallVirtual(self, "startActivity", "(Landroid/content/Intent;Landroid/os/Bundle;)V", args[0], args[2])
			}
			return v.CallVirtual(self, "startActivity", "(Landroid/content/Intent;)V", args[0])
		})
	}
}

func (e *Env) queueActivityResult(finished *vm.Object) {
	target := finished.GetField("_activityResultTarget").Ref
	e.enqueueActivityResult(target, activityResult{
		requestCode: finished.GetField("_activityRequestCode"),
		resultCode:  vm.IntVal(finished.GetField("_activityResultCode").Int()),
		data:        finished.GetField("_activityResultData"),
	})
}

func (e *Env) enqueueActivityResult(target *vm.Object, result activityResult) {
	if target == nil || target.GetField("_finishing").Bool() || target.GetField("_destroyed").Bool() || result.requestCode.Int() < 0 {
		return
	}
	if e.activityResults == nil {
		e.activityResults = make(map[*vm.Object][]activityResult)
	}
	e.activityResults[target] = append(e.activityResults[target], result)
}

func (e *Env) deliverActivityResults(target *vm.Object) {
	for e.TopAct == target && !target.GetField("_finishing").Bool() {
		results := e.activityResults[target]
		if len(results) == 0 {
			return
		}
		result := results[0]
		if len(results) == 1 {
			delete(e.activityResults, target)
		} else {
			results[0] = activityResult{}
			e.activityResults[target] = results[1:]
		}
		e.activityLifecycle(target, "onActivityResult", "(IILandroid/content/Intent;)V", result.requestCode, result.resultCode, result.data)
	}
}
