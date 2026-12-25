package rt

import (
	"slices"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	activityFlagNewTask      = 0x10000000
	activityFlagMultipleTask = 0x08000000
)

type activityTaskInfo struct {
	ID       int32  `json:"id"`
	Affinity string `json:"affinity"`
	Base     string `json:"base"`
	Launcher bool   `json:"launcher,omitempty"`
}

type activityTask struct {
	info    activityTaskInfo
	screens []activityScreen // root to top, including the suspended top
}

func (e *Env) newActivityTask(descriptor string, launcher bool) activityTaskInfo {
	e.activityTaskSerial++
	return activityTaskInfo{
		ID: e.activityTaskSerial, Affinity: e.componentLaunchInfo(descriptor).affinity,
		Base: descriptor, Launcher: launcher,
	}
}

func (e *Env) ensureActivityTask() {
	if e.foregroundTask.ID != 0 || e.TopAct == nil {
		return
	}
	root := e.TopAct
	if len(e.activityStack) > 0 {
		root = e.activityStack[0].activity
	}
	e.foregroundTask = e.newActivityTask(root.Class.Descriptor, false)
	root.SetField("_taskID", vm.IntVal(e.foregroundTask.ID))
}

func (e *Env) activityTaskOf(act *vm.Object) (id int32, root bool) {
	if act == nil {
		return 0, false
	}
	if act == e.TopAct {
		return e.foregroundTask.ID, len(e.activityStack) == 0
	}
	for i, screen := range e.activityStack {
		if screen.activity == act {
			return e.foregroundTask.ID, i == 0
		}
	}
	for _, task := range e.backgroundTasks {
		for i, screen := range task.screens {
			if screen.activity == act {
				return task.info.ID, i == 0
			}
		}
	}
	return 0, false
}

func (e *Env) backgroundTaskIndex(id int32) int {
	return slices.IndexFunc(e.backgroundTasks, func(task activityTask) bool { return task.info.ID == id })
}

func (e *Env) captureForegroundTask() activityTask {
	return activityTask{
		info: e.foregroundTask, screens: append(e.activityStack, e.captureActivityScreen()),
	}
}

func (e *Env) restoreForegroundTask(task activityTask) {
	e.foregroundTask = task.info
	last := len(task.screens) - 1
	top := task.screens[last]
	task.screens[last] = activityScreen{}
	e.activityStack = task.screens[:last]
	e.restoreActivityScreen(top)
}

// switchActivityTask changes ownership of the active views. The caller
// completes the launch or return before resuming the incoming Activity.
func (e *Env) switchActivityTask(id int32, keepPrevious, moveBehind bool) (*vm.Object, bool) {
	previous := e.TopAct
	if previous != nil {
		e.pauseActivity(previous)
		if e.TopAct != previous {
			return nil, false
		}
	}
	i := e.backgroundTaskIndex(id)
	if i < 0 {
		if previous != nil && e.TopAct == previous {
			e.resumeActivity(previous)
		}
		return nil, false
	}
	next := e.backgroundTasks[i]
	e.backgroundTasks = slices.Delete(e.backgroundTasks, i, i+1)
	if keepPrevious && previous != nil {
		task := e.captureForegroundTask()
		if moveBehind {
			e.backgroundTasks = slices.Insert(e.backgroundTasks, 0, task)
		} else {
			e.backgroundTasks = append(e.backgroundTasks, task)
		}
	}
	e.restoreForegroundTask(next)
	return previous, true
}

func (e *Env) startEmptyActivityTask(descriptor string) (*vm.Object, bool) {
	previous := e.TopAct
	if previous != nil {
		e.pauseActivity(previous)
		if e.TopAct != previous {
			return nil, false
		}
		e.backgroundTasks = append(e.backgroundTasks, e.captureForegroundTask())
		if previous.GetField("_finishDeferredRoot").Bool() {
			previous.SetField("_finishDeferredRoot", vm.BoolVal(false))
			p := previous
			e.VM.PostMain(0, func() { e.completeActivityFinish(p) })
		}
	}
	e.foregroundTask = e.newActivityTask(descriptor, false)
	e.activityStack = nil
	e.TopAct, e.MainAct = nil, nil
	return previous, true
}

func (e *Env) findLaunchTask(descriptor string, info activityLaunchInfo, flags int32) (id int32, exactBase bool) {
	alike := func(screen activityScreen) bool {
		return screen.activity.Class.Descriptor == descriptor && !screen.activity.GetField("_finishing").Bool()
	}
	if info.mode == activityLaunchSingleTask {
		if e.TopAct != nil && (alike(activityScreen{activity: e.TopAct}) || slices.ContainsFunc(e.activityStack, alike)) {
			return e.foregroundTask.ID, false
		}
		for i := len(e.backgroundTasks) - 1; i >= 0; i-- {
			task := e.backgroundTasks[i]
			if slices.ContainsFunc(task.screens, alike) {
				return task.info.ID, false
			}
		}
	}
	if flags&activityFlagMultipleTask != 0 && info.mode != activityLaunchSingleTask {
		return 0, false
	}
	if e.foregroundTask.Base == descriptor {
		return e.foregroundTask.ID, true
	}
	for i := len(e.backgroundTasks) - 1; i >= 0; i-- {
		if task := e.backgroundTasks[i].info; task.Base == descriptor {
			return task.ID, true
		}
	}
	if info.affinity != "" {
		if e.foregroundTask.Affinity == info.affinity {
			return e.foregroundTask.ID, false
		}
		for i := len(e.backgroundTasks) - 1; i >= 0; i-- {
			if task := e.backgroundTasks[i].info; task.Affinity == info.affinity {
				return task.ID, false
			}
		}
	}
	return 0, false
}

func (e *Env) moveActivityTaskToBack(act *vm.Object, nonRoot bool) bool {
	id, root := e.activityTaskOf(act)
	if id == 0 || (!root && !nonRoot) {
		return false
	}
	if id != e.foregroundTask.ID {
		if i := e.backgroundTaskIndex(id); i > 0 {
			task := e.backgroundTasks[i]
			copy(e.backgroundTasks[1:i+1], e.backgroundTasks[:i])
			e.backgroundTasks[0] = task
		}
		return true
	}
	if len(e.backgroundTasks) == 0 {
		return false
	}
	next := e.backgroundTasks[len(e.backgroundTasks)-1].info.ID
	previous, ok := e.switchActivityTask(next, true, true)
	if !ok {
		return false
	}
	e.resumeActivity(e.TopAct)
	if previous != nil && e.TopAct != previous {
		e.stopActivity(previous)
	}
	e.updateActivityTaskUI()
	return true
}

func (e *Env) canGoBackActivity() bool {
	return e.TopAct != nil && (len(e.activityStack) > 0 || len(e.backgroundTasks) > 0)
}

func (e *Env) registerActivityTasks() {
	const activity = "Landroid/app/Activity;"
	v := e.VM
	v.RegisterNative(activity, "getTaskId", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		id := self.GetField("_taskID").Int()
		if id == 0 {
			id = -1
		}
		return vm.IntVal(id), nil
	})
	v.RegisterNative(activity, "isTaskRoot", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		_, root := e.activityTaskOf(self)
		return vm.BoolVal(root), nil
	})
	v.RegisterNative(activity, "moveTaskToBack", "(Z)Z", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.moveActivityTaskToBack(self, args[0].Bool())), nil
	})
	v.RegisterNative(activity, "finishAffinity", "()V", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if self == nil {
			return vm.NullVal(), nil
		}
		wantAff := e.componentLaunchInfo(self.Class.Descriptor).affinity
		taskID := self.GetField("_taskID").Int()
		if taskID != 0 && taskID == e.foregroundTask.ID {
			idx := len(e.activityStack)
			for i, sc := range e.activityStack {
				if sc.activity == self {
					idx = i
					break
				}
			}
			e.finishActivity(self)
			for i := min(idx-1, len(e.activityStack)-1); i >= 0; i-- {
				act := e.activityStack[i].activity
				if act == nil || act == self {
					continue
				}
				if e.componentLaunchInfo(act.Class.Descriptor).affinity != wantAff {
					break
				}
				e.finishActivity(act)
			}
			return vm.NullVal(), nil
		}
		for _, task := range e.backgroundTasks {
			if taskID != 0 && task.info.ID != taskID {
				continue
			}
			idx := -1
			for i, sc := range task.screens {
				if sc.activity == self {
					idx = i
					break
				}
			}
			if idx >= 0 {
				e.finishActivity(self)
				for i := idx - 1; i >= 0; i-- {
					act := task.screens[i].activity
					if act == nil || e.componentLaunchInfo(act.Class.Descriptor).affinity != wantAff {
						break
					}
					e.finishActivity(act)
				}
				return vm.NullVal(), nil
			}
		}
		e.finishActivity(self)
		return vm.NullVal(), nil
	})
}
