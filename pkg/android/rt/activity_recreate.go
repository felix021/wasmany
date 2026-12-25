package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const activityStateCallback = "(Landroid/os/Bundle;)V"

func (e *Env) registerActivityRecreation() {
	const activity = "Landroid/app/Activity;"
	v := e.VM
	v.RegisterNative(activity, "isChangingConfigurations", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_changingConfigurations"), nil
	})
	v.RegisterNative(activity, "onRetainNonConfigurationInstance", "()Ljava/lang/Object;", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(activity, "getLastNonConfigurationInstance", "()Ljava/lang/Object;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_lastNonConfigurationInstance"), nil
	})
	v.RegisterNative(activity, "recreate", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if e.TopAct == self && !self.GetField("_recreatePending").Bool() && !self.GetField("_finishing").Bool() && !self.GetField("_inRecreate").Bool() {
			self.SetField("_recreatePending", vm.BoolVal(true))
			v.PostMain(0, func() { e.recreateActivity(self) })
		}
		return vm.NullVal(), nil
	})
}

func (e *Env) recreateActivity(old *vm.Object) {
	old.SetField("_recreatePending", vm.BoolVal(false))
	active := func() bool {
		return e.TopAct == old && !old.GetField("_finishing").Bool()
	}
	if !active() {
		return
	}
	old.SetField("_changingConfigurations", vm.BoolVal(true))
	defer func() { old.SetField("_changingConfigurations", vm.BoolVal(false)) }()
	e.pauseActivity(old)
	if !active() {
		return
	}
	e.stopActivity(old)
	if !active() {
		return
	}

	v := e.VM
	state, ex := e.captureActivityBundle(old)
	if ex != nil {
		v.Log("[activity] onSaveInstanceState: %s", v.FormatException(ex))
		if active() && !e.backgrounded {
			old.SetField("_changingConfigurations", vm.BoolVal(false))
			e.resumeActivity(old)
		}
		return
	}
	if !active() {
		return
	}
	retained, ex := v.CallVirtual(old, "onRetainNonConfigurationInstance", "()Ljava/lang/Object;")
	if ex != nil {
		v.Log("[activity] onRetainNonConfigurationInstance: %s", v.FormatException(ex))
	}
	if !active() {
		return
	}
	e.activityLifecycle(old, "onDestroy", "()V")
	old.SetField("_destroyed", vm.BoolVal(true))
	e.dispatchLifecycleCallbacks(old, "onActivityDestroyed", "(Landroid/app/Activity;)V", vm.RefVal(old))
	if !active() {
		return
	}

	fresh := v.NewObject(old.Class.Descriptor)
	if e.MainAct == old {
		e.MainAct = fresh
	}
	e.activateActivity(fresh, len(e.activityStack) > 0)
	for _, field := range []string{"_taskID", "_intent", "_intentNull", "_activityResultTarget", "_activityRequestCode", "_activityResultCode", "_activityResultData"} {
		fresh.SetField(field, old.GetField(field))
	}
	// REORDER_TO_FRONT can place a result sender below its recipient.
	for _, screen := range e.activityStack {
		if screen.activity.GetField("_activityResultTarget").Ref == old {
			screen.activity.SetField("_activityResultTarget", vm.RefVal(fresh))
		}
	}
	if results := e.activityResults[old]; len(results) > 0 {
		e.activityResults[fresh] = results
		delete(e.activityResults, old)
	}
	if intents := e.activityIntents[old]; len(intents) > 0 {
		e.activityIntents[fresh] = intents
		delete(e.activityIntents, old)
	}
	fresh.SetField("_lastNonConfigurationInstance", retained)
	fresh.SetField("_pendingActivityState", state)
	fresh.SetField("_inRecreate", vm.BoolVal(true))
	e.initializeActivity(fresh, state)
	e.resumeActivity(fresh)
	fresh.SetField("_inRecreate", vm.BoolVal(false))
	e.LayoutIfNeeded()
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}
