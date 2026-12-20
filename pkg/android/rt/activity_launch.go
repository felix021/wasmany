package rt

import (
	"slices"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	activityFlagSingleTop      = 0x20000000
	activityFlagClearTop       = 0x04000000
	activityFlagReorderToFront = 0x00020000
)

const (
	activityLaunchSingleTop  = 1
	activityLaunchSingleTask = 2
)

type activityLaunchInfo struct {
	affinity string
	mode     uint32
}

func (e *Env) readActivityLaunchMode(descriptor string, node *dex.XMLNode) {
	if node.Tag != "activity" {
		return
	}
	info := activityLaunchInfo{affinity: e.defaultTaskAffinity}
	if affinity, known := node.Attrs["taskAffinity"]; known {
		info.affinity = affinity.RawValue
	}
	mode := node.Attrs["launchMode"]
	switch {
	case mode.RawValue == "singleTop":
		info.mode = activityLaunchSingleTop
	case mode.RawValue == "singleTask":
		info.mode = activityLaunchSingleTask
	case mode.DataType == 0x10 || mode.DataType == 0x11:
		info.mode = mode.Data
	}
	if e.activityLaunchModes == nil {
		e.activityLaunchModes = make(map[string]activityLaunchInfo)
	}
	e.activityLaunchModes[descriptor] = info
}

func (e *Env) componentLaunchInfo(descriptor string) activityLaunchInfo {
	if info, known := e.activityLaunchModes[descriptor]; known {
		return info
	}
	return activityLaunchInfo{affinity: e.defaultTaskAffinity}
}

// launchInExistingActivity handles launch flags that select a record in the
// current task, including replacement of a standard CLEAR_TOP target.
func (e *Env) launchInExistingActivity(intent *vm.Object, descriptor string, flags int32, resultTo *vm.Object, request int32) bool {
	top := e.TopAct
	if top == nil {
		return false
	}
	target := top
	if top.Class.Descriptor != descriptor || top.GetField("_finishing").Bool() {
		if flags&(activityFlagClearTop|activityFlagReorderToFront) == 0 {
			return false
		}
		target = nil
		for i := len(e.activityStack) - 1; i >= 0; i-- {
			act := e.activityStack[i].activity
			if act.Class.Descriptor == descriptor && !act.GetField("_finishing").Bool() {
				target = act
				break
			}
		}
		if target == nil {
			return false
		}
	}

	singleTop := flags&activityFlagSingleTop != 0 || e.componentLaunchInfo(descriptor).mode == activityLaunchSingleTop
	clear := flags&activityFlagClearTop != 0
	reorder := flags&activityFlagReorderToFront != 0
	if !clear && !reorder && (!singleTop || (resultTo != nil && request >= 0)) {
		return false
	}

	e.pauseActivity(top)
	if e.TopAct != top {
		return true
	}
	targetIndex := len(e.activityStack)
	current := e.captureActivityScreen()
	if target != top {
		targetIndex = slices.IndexFunc(e.activityStack, func(screen activityScreen) bool { return screen.activity == target })
		if targetIndex < 0 || target.GetField("_finishing").Bool() {
			return true
		}
		current = e.activityStack[targetIndex]
	}

	switch {
	case clear:
		e.clearTaskAbove(current, targetIndex, singleTop, intent, resultTo, request)
	case reorder && top != target:
		e.activityStack = slices.Delete(e.activityStack, targetIndex, targetIndex+1)
		e.activityStack = append(e.activityStack, e.captureActivityScreen())
		e.restoreActivityScreen(current)
		e.enqueueNewActivityIntent(target, intent, resultTo, request)
		e.resumeActivity(target)
		if e.TopAct != top {
			e.stopActivity(top)
		}
	default:
		e.enqueueNewActivityIntent(target, intent, resultTo, request)
		e.resumeActivity(target)
	}
	return true
}

func (e *Env) clearTaskAbove(screen activityScreen, index int, reuse bool, intent, resultTo *vm.Object, request int32) {
	top := e.TopAct
	removed := make([]*vm.Object, 0, len(e.activityStack)-index+1)
	if top != screen.activity || !reuse {
		removed = append(removed, top)
	}
	for i := len(e.activityStack) - 1; i >= index; i-- {
		act := e.activityStack[i].activity
		if act != screen.activity || !reuse {
			removed = append(removed, act)
		}
	}
	for _, act := range removed {
		if !act.GetField("_finishing").Bool() {
			act.SetField("_activityResultCode", vm.IntVal(0))
			act.SetField("_activityResultData", vm.NullVal())
			act.SetField("_finishing", vm.BoolVal(true))
		}
	}
	clear(e.activityStack[index:])
	e.activityStack = e.activityStack[:index]
	next := screen.activity
	if reuse {
		e.restoreActivityScreen(screen)
		e.enqueueNewActivityIntent(next, intent, resultTo, request)
	} else {
		next = e.newTaskActivity(intent, screen.activity.Class.Descriptor, resultTo, request)
	}

	for _, act := range removed {
		e.queueActivityResult(act)
	}
	if !reuse {
		e.initializeActivity(next, vm.NullVal())
	}
	e.resumeActivity(next)
	for _, act := range removed {
		e.destroyTaskActivity(act)
	}
}

func (e *Env) enqueueNewActivityIntent(target, intent, resultTo *vm.Object, request int32) {
	if e.activityIntents == nil {
		e.activityIntents = make(map[*vm.Object][]vm.Val)
	}
	e.activityIntents[target] = append(e.activityIntents[target], vm.RefVal(intent))
	// A new request cannot replace the existing record's result recipient.
	e.enqueueActivityResult(resultTo, activityResult{requestCode: vm.IntVal(request)})
}

func (e *Env) deliverActivityIntents(target *vm.Object) {
	if len(e.activityIntents[target]) == 0 {
		return
	}
	target.SetField("_deliveringIntents", vm.BoolVal(true))
	defer target.SetField("_deliveringIntents", vm.BoolVal(false))
	for e.TopAct == target && !e.backgrounded && !target.GetField("_finishing").Bool() {
		intents := e.activityIntents[target]
		if len(intents) == 0 {
			return
		}
		intent := intents[0]
		if len(intents) == 1 {
			delete(e.activityIntents, target)
		} else {
			intents[0] = vm.NullVal()
			e.activityIntents[target] = intents[1:]
		}
		e.activityLifecycle(target, "onNewIntent", "(Landroid/content/Intent;)V", intent)
	}
}
