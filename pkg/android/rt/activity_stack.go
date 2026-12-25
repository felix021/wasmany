package rt

import (
	"slices"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type activityScreen struct {
	activity           *vm.Object
	root               *ViewNode
	dialog             *DialogState
	presentation       *ActivityPresentation
	webURL, webHTML    string
	webView, webClient *vm.Object
	webJSInterfaces    map[string]*vm.Object
}

func (e *Env) activityLifecycle(act *vm.Object, method, descriptor string, args ...vm.Val) *vm.Object {
	if m := e.VM.LookupVirtual(act.Class, method, descriptor); m != nil {
		if _, ex := e.VM.ExecMethod(m, act, args); ex != nil {
			e.VM.Log("[activity] %s: %s", method, e.VM.FormatException(ex))
			return ex
		}
	}
	return nil
}

// LaunchActivityIntent starts an explicitly addressed Activity in this app.
func (e *Env) LaunchActivityIntent(intent *vm.Object) {
	if intent == nil {
		return
	}
	if data, ok := intent.Data.(*intentData); ok && data != nil {
		e.launchActivity(intent, data.comp, nil, -1)
	}
}

// Preserve the actual view hierarchy, including scroll positions and input,
// while another Activity is active in the same app.
func (e *Env) launchActivity(intent *vm.Object, descriptor string, resultTo *vm.Object, request int32) {
	e.launchActivityFrom(intent, descriptor, resultTo, resultTo, request)
}

func (e *Env) launchActivityFrom(intent *vm.Object, descriptor string, source, resultTo *vm.Object, request int32) {
	if descriptor == "" {
		return
	}
	v := e.VM
	class := v.ResolveClass(descriptor)
	actBase := v.ResolveClass("Landroid/app/Activity;")
	if class != nil && actBase != nil && !v.IsAssignableFrom(class, actBase) {
		v.EnsureStubClassExtends(class, actBase)
	}
	if !v.IsAssignableFrom(class, actBase) {
		return
	}

	e.ensureActivityTask()
	info := e.componentLaunchInfo(descriptor)
	var flags int32
	if intent != nil {
		if data, ok := intent.Data.(*intentData); ok && data != nil {
			flags = data.flags
		}
	}
	var outgoing *vm.Object
	var ok bool
	var reuseTask bool
	if flags&activityFlagNewTask != 0 || info.mode == activityLaunchSingleTask {
		id, sameBase := e.findLaunchTask(descriptor, info, flags)
		if id == 0 {
			outgoing, ok = e.startEmptyActivityTask(descriptor)
			if !ok {
				return
			}
		} else if id != e.foregroundTask.ID {
			outgoing, ok = e.switchActivityTask(id, true, false)
			if !ok {
				return
			}
		}
		// A NEW_TASK launch cannot establish a result relationship.
		e.enqueueActivityResult(resultTo, activityResult{requestCode: vm.IntVal(request)})
		resultTo, request = nil, -1
		reuseTask = sameBase && info.mode != activityLaunchSingleTask && flags&(activityFlagClearTop|activityFlagReorderToFront) == 0
		if info.mode == activityLaunchSingleTask {
			flags |= activityFlagClearTop | activityFlagSingleTop
		}
	} else if id, _ := e.activityTaskOf(source); id != 0 && id != e.foregroundTask.ID {
		outgoing, ok = e.switchActivityTask(id, true, false)
		if !ok {
			return
		}
	}

	if reuseTask && e.TopAct != nil && !e.TopAct.GetField("_finishing").Bool() {
		top := e.TopAct
		if top.Class.Descriptor == descriptor && intent != nil {
			e.pauseActivity(top)
			if e.TopAct == top {
				e.enqueueNewActivityIntent(top, intent, nil, -1)
				e.resumeActivity(top)
			}
		} else if outgoing != nil {
			e.resumeActivity(top)
		}
	} else if intent == nil || !e.launchInExistingActivity(intent, descriptor, flags, resultTo, request) {
		previous := e.TopAct
		if previous != nil {
			e.pauseActivity(previous)
			if e.TopAct != previous {
				if outgoing != nil && e.TopAct != outgoing {
					e.stopActivity(outgoing)
				}
				return
			}
			e.activityStack = append(e.activityStack, e.captureActivityScreen())
			if previous.GetField("_finishDeferredRoot").Bool() {
				previous.SetField("_finishDeferredRoot", vm.BoolVal(false))
				p := previous
				e.VM.PostMain(0, func() { e.completeActivityFinish(p) })
			}
		}

		if e.foregroundTask.ID == 0 {
			e.foregroundTask = e.newActivityTask(descriptor, false)
		}
		act := e.newTaskActivity(intent, descriptor, resultTo, request)
		e.initializeActivity(act, vm.NullVal())
		e.resumeActivity(act)
		if previous != nil && e.TopAct != previous {
			e.stopActivity(previous)
		}
	}
	if outgoing != nil && e.TopAct != outgoing {
		e.stopActivity(outgoing)
	}
	e.updateActivityTaskUI()
}

func (e *Env) newTaskActivity(intent *vm.Object, descriptor string, resultTo *vm.Object, request int32) *vm.Object {
	e.VM.EnsureStubClassExtends(e.VM.ResolveClass(descriptor), e.VM.ResolveClass("Landroid/app/Activity;"))
	act := e.VM.NewObject(descriptor)
	act.SetField("_taskID", vm.IntVal(e.foregroundTask.ID))
	act.SetField("_paused", vm.BoolVal(true))
	e.activateActivity(act, len(e.activityStack) > 0)
	e.updateMainActivity()
	act.SetField("_intent", vm.RefVal(intent))
	if resultTo != nil && request >= 0 && !resultTo.GetField("_finishing").Bool() && !resultTo.GetField("_destroyed").Bool() {
		act.SetField("_activityResultTarget", vm.RefVal(resultTo))
		act.SetField("_activityRequestCode", vm.IntVal(request))
	}
	return act
}

func (e *Env) captureActivityScreen() activityScreen {
	return activityScreen{
		activity: e.TopAct, root: e.RootView, dialog: e.ActiveDialog, presentation: e.PresentedActivity,
		webURL: e.ActiveWebURL, webHTML: e.ActiveWebHTML, webView: e.ActiveWebView,
		webClient: e.ActiveWebClient, webJSInterfaces: e.WebJSInterfaces,
	}
}

func (e *Env) restoreActivityScreen(screen activityScreen) {
	if screen.activity.GetField("_restoreDeferred").Bool() {
		e.activateActivity(screen.activity, len(e.activityStack) > 0)
	} else {
		e.TopAct, e.RootView, e.ActiveDialog = screen.activity, screen.root, screen.dialog
		if content := screen.activity.GetField("_contentView").Ref; content != nil {
			e.RootView = e.getViewNode(content)
		}
		e.PresentedActivity = screen.presentation
		e.ActiveWebURL, e.ActiveWebHTML = screen.webURL, screen.webHTML
		e.ActiveWebView, e.ActiveWebClient, e.WebJSInterfaces = screen.webView, screen.webClient, screen.webJSInterfaces
		e.NeedLayout = true
	}
	e.updateMainActivity()
}

func (e *Env) updateMainActivity() {
	e.MainAct = e.TopAct
	if len(e.activityStack) > 0 {
		e.MainAct = e.activityStack[0].activity
	}
}

func (e *Env) updateActivityTaskUI() {
	e.VM.DrainQueues(2000)
	e.LayoutIfNeeded()
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}

func (e *Env) activateActivity(act *vm.Object, presented bool) {
	e.TopAct, e.RootView, e.ActiveDialog = act, nil, nil
	e.PresentedActivity = nil
	if presented {
		e.PresentedActivity = &ActivityPresentation{
			ActivityClass: vm.DescriptorToClassName(act.Class.Descriptor), ActivityObj: act,
		}
	}
	e.ActiveWebURL, e.ActiveWebHTML, e.ActiveWebView, e.ActiveWebClient = "", "", nil, nil
	e.WebJSInterfaces = make(map[string]*vm.Object)
	e.NeedLayout = true
}

func (e *Env) initializeActivity(act *vm.Object, state vm.Val) *vm.Object {
	act.SetField("_paused", vm.BoolVal(true))
	act.SetField("_creating", vm.BoolVal(true))
	defer act.SetField("_creating", vm.BoolVal(false))
	v := e.VM
	if actBase := v.ResolveClass("Landroid/app/Activity;"); act.Class != nil && actBase != nil && !v.IsAssignableFrom(act.Class, actBase) {
		v.EnsureStubClassExtends(act.Class, actBase)
	}
	if m := v.LookupDirectOrStatic(act.Class.Descriptor, "<init>", "()V"); m != nil {
		if _, ex := v.ExecMethod(m, act, nil); ex != nil {
			v.Log("[activity] <init>: %s", v.FormatException(ex))
		}
	}
	base := e.AppObj
	if base == nil {
		base = e.BaseCtx
	}
	if base != nil {
		act.SetField("mBase", vm.RefVal(base))
		e.activityLifecycle(act, "attachBaseContext", "(Landroid/content/Context;)V", vm.RefVal(base))
	}
	e.applyActivityTheme(act)
	e.dispatchLifecycleCallbacks(act, "onActivityPreCreated", "(Landroid/app/Activity;Landroid/os/Bundle;)V", vm.RefVal(act), state)
	ex := e.activityLifecycle(act, "onCreate", activityStateCallback, state)
	e.dispatchLifecycleCallbacks(act, "onActivityCreated", "(Landroid/app/Activity;Landroid/os/Bundle;)V", vm.RefVal(act), state)
	e.dispatchLifecycleCallbacks(act, "onActivityPostCreated", "(Landroid/app/Activity;Landroid/os/Bundle;)V", vm.RefVal(act), state)
	return ex
}

// SetBackgrounded delivers visibility changes to the current Activity only.
// A callback may synchronously open another Activity or queue finish().
func (e *Env) SetBackgrounded(hidden bool) {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	if e.backgrounded == hidden {
		return
	}
	e.backgrounded = hidden
	act := e.TopAct
	if act == nil {
		return
	}
	if hidden {
		e.pauseActivity(act)
		if e.TopAct == act {
			e.stopActivity(act)
		}
	} else {
		e.resumeActivity(act)
	}
	e.VM.DrainQueues(2000)
	e.LayoutIfNeeded()
}

func (e *Env) pauseActivity(act *vm.Object) {
	if act.GetField("_restoreDeferred").Bool() || act.GetField("_paused").Bool() {
		return
	}
	act.SetField("_paused", vm.BoolVal(true))
	e.activityLifecycle(act, "onPause", "()V")
	e.dispatchLifecycleCallbacks(act, "onActivityPaused", "(Landroid/app/Activity;)V", vm.RefVal(act))
}

func (e *Env) stopActivity(act *vm.Object) {
	if !act.GetField("_started").Bool() || act.GetField("_stopped").Bool() {
		return
	}
	act.SetField("_stopped", vm.BoolVal(true))
	e.activityLifecycle(act, "onStop", "()V")
	e.dispatchLifecycleCallbacks(act, "onActivityStopped", "(Landroid/app/Activity;)V", vm.RefVal(act))
}

func (e *Env) resumeActivity(act *vm.Object) *vm.Object {
	if e.TopAct != act || act.GetField("_finishing").Bool() ||
		act.GetField("_creating").Bool() || act.GetField("_deliveringIntents").Bool() {
		return nil
	}
	if e.backgrounded {
		act.SetField("_paused", vm.BoolVal(true))
		return nil
	}
	restoring := act.GetField("_restoreDeferred").Bool()
	if restoring {
		act.SetField("_restoreDeferred", vm.BoolVal(false))
		if ex := e.initializeActivity(act, act.GetField("_pendingActivityState")); ex != nil {
			return ex
		}
		if e.TopAct != act || act.GetField("_finishing").Bool() {
			return nil
		}
	}
	stopped := act.GetField("_stopped").Bool()
	if stopped {
		if ex := e.activityLifecycle(act, "onRestart", "()V"); ex != nil && restoring {
			return ex
		}
		if e.TopAct != act || act.GetField("_finishing").Bool() {
			return nil
		}
	}
	if stopped || !act.GetField("_started").Bool() {
		act.SetField("_stopped", vm.BoolVal(false))
		act.SetField("_started", vm.BoolVal(true))
		if ex := e.activityLifecycle(act, "onStart", "()V"); ex != nil && restoring {
			return ex
		}
		e.dispatchLifecycleCallbacks(act, "onActivityStarted", "(Landroid/app/Activity;)V", vm.RefVal(act))
		e.dispatchLifecycleCallbacks(act, "onActivityPostStarted", "(Landroid/app/Activity;)V", vm.RefVal(act))
		if e.TopAct != act || act.GetField("_finishing").Bool() {
			return nil
		}
	}
	// onPostCreate completes the first start only, including when creation
	// was interrupted by another Activity or the app was in the background.
	if !act.GetField("_postCreated").Bool() {
		act.SetField("_postCreated", vm.BoolVal(true))
		state := act.GetField("_pendingActivityState")
		act.SetField("_pendingActivityState", vm.NullVal())
		if state.Ref != nil {
			if ex := e.activityLifecycle(act, "onRestoreInstanceState", activityStateCallback, state); ex != nil {
				return ex
			}
			if e.TopAct != act || act.GetField("_finishing").Bool() {
				return nil
			}
		}
		if ex := e.activityLifecycle(act, "onPostCreate", "(Landroid/os/Bundle;)V", state); ex != nil && restoring {
			return ex
		}
		if e.TopAct != act || act.GetField("_finishing").Bool() {
			return nil
		}
	}
	e.deliverActivityIntents(act)
	if e.TopAct != act || act.GetField("_finishing").Bool() || e.backgrounded {
		return nil
	}
	e.deliverActivityResults(act)
	if e.TopAct != act || act.GetField("_finishing").Bool() {
		return nil
	}
	act.SetField("_paused", vm.BoolVal(false))
	if ex := e.activityLifecycle(act, "onResume", "()V"); ex != nil && restoring {
		return ex
	}
	e.dispatchLifecycleCallbacks(act, "onActivityResumed", "(Landroid/app/Activity;)V", vm.RefVal(act))
	if e.TopAct == act && !act.GetField("_finishing").Bool() {
		if ex := e.activityLifecycle(act, "onPostResume", "()V"); ex != nil && restoring {
			return ex
		}
		e.dispatchLifecycleCallbacks(act, "onActivityPostResumed", "(Landroid/app/Activity;)V", vm.RefVal(act))
	}
	return nil
}

func (e *Env) finishActivity(act *vm.Object) {
	if act.GetField("_finishing").Bool() {
		return
	}
	act.SetField("_finishing", vm.BoolVal(true))
	e.VM.PostMain(0, func() { e.completeActivityFinish(act) })
}

func (e *Env) completeActivityFinish(act *vm.Object) {
	if e.TopAct != act {
		for i := len(e.activityStack) - 1; i >= 0; i-- {
			if e.activityStack[i].activity == act {
				e.activityStack = slices.Delete(e.activityStack, i, i+1)
				e.updateMainActivity()
				e.queueActivityResult(act)
				e.destroyTaskActivity(act)
				return
			}
		}
		for i, task := range e.backgroundTasks {
			j := slices.IndexFunc(task.screens, func(screen activityScreen) bool { return screen.activity == act })
			if j < 0 {
				continue
			}
			screens := slices.Delete(task.screens, j, j+1)
			if len(screens) == 0 {
				e.backgroundTasks = slices.Delete(e.backgroundTasks, i, i+1)
			} else {
				e.backgroundTasks[i].screens = screens
			}
			e.queueActivityResult(act)
			e.destroyTaskActivity(act)
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
			return
		}
		return
	}
	if len(e.activityStack) == 0 && len(e.backgroundTasks) == 0 {
		if e.PresentedActivity != nil && e.PresentedActivity.ActivityObj == act {
			e.PresentedActivity = nil
		}
		act.SetField("_finishDeferredRoot", vm.BoolVal(true))
		return
	}

	e.pauseActivity(act)
	if e.TopAct != act {
		e.completeActivityFinish(act)
		return
	}
	if len(e.activityStack) > 0 {
		last := len(e.activityStack) - 1
		current := e.activityStack[last]
		e.activityStack = slices.Delete(e.activityStack, last, last+1)
		e.restoreActivityScreen(current)
	} else if len(e.backgroundTasks) > 0 {
		i := len(e.backgroundTasks) - 1
		next := e.backgroundTasks[i]
		e.backgroundTasks = slices.Delete(e.backgroundTasks, i, i+1)
		e.restoreForegroundTask(next)
	} else {
		return
	}
	e.queueActivityResult(act)
	e.resumeActivity(e.TopAct)

	e.destroyTaskActivity(act)
	e.LayoutIfNeeded()
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}

func (e *Env) destroyTaskActivity(act *vm.Object) {
	delete(e.activityIntents, act)
	delete(e.activityResults, act)
	if act.GetField("_restoreDeferred").Bool() || act.GetField("_destroyed").Bool() {
		return
	}
	e.stopActivity(act)
	e.activityLifecycle(act, "onDestroy", "()V")
	act.SetField("_destroyed", vm.BoolVal(true))
	e.dispatchLifecycleCallbacks(act, "onActivityDestroyed", "(Landroid/app/Activity;)V", vm.RefVal(act))
}

// Back dispatches Android's back action to the current Activity.
func (e *Env) Back() bool {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	if e.ActiveDialog != nil {
		if dialog := e.ActiveDialog.DialogObj; dialog != nil {
			e.activityLifecycle(dialog, "dismiss", "()V")
		} else {
			dialog := e.ActiveDialog
			e.ActiveDialog = nil
			if dialog.onAction != nil {
				dialog.onAction(0)
			}
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
		}
	} else if e.canGoBackActivity() && !e.TopAct.GetField("_restoreDeferred").Bool() {
		e.activityLifecycle(e.TopAct, "onBackPressed", "()V")
	} else {
		return false
	}
	e.VM.DrainQueues(2000)
	e.LayoutIfNeeded()
	return true
}
