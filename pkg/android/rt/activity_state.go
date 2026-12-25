package rt

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const activityStateMaxActivities = 128

type activityStateSnapshot struct {
	Format      int                  `json:"format"`
	Package     string               `json:"package"`
	VersionCode int32                `json:"versionCode"`
	APK         string               `json:"apk"`
	Launcher    string               `json:"activity"`
	Bundle      *activityStateValue  `json:"state,omitempty"` // format 1
	Stack       []activityStateEntry `json:"stack,omitempty"`
	Task        activityTaskInfo     `json:"task,omitzero"` // format 4
	TaskSerial  int32                `json:"taskSerial,omitempty"`
	Background  []activityStateTask  `json:"backgroundTasks,omitempty"` // least to most recent
}

type activityStateTask struct {
	Info  activityTaskInfo     `json:"task"`
	Stack []activityStateEntry `json:"stack"`
}

type activityTaskCapture struct {
	info       activityTaskInfo
	activities []*vm.Object
}

type activityStateEntry struct {
	Activity     string                `json:"activity"`
	Bundle       activityStateValue    `json:"state"`
	Intent       *activityStateValue   `json:"intent,omitempty"`
	IntentNull   bool                  `json:"intentNull,omitempty"`
	NewIntents   []activityStateValue  `json:"newIntents,omitempty"`
	ResultTarget int                   `json:"resultTarget,omitempty"` // one-based Activity index across the saved tasks
	Result       activityStateResult   `json:"result,omitzero"`
	Pending      []activityStateResult `json:"pending,omitempty"`
}

type activityStateResult struct {
	Request int32               `json:"request,omitempty"`
	Code    int32               `json:"code,omitempty"`
	Intent  *activityStateValue `json:"intent,omitempty"`
}

type restoredActivityState struct {
	activity *vm.Object
	results  []activityResult
	intents  []vm.Val
}

type restoredActivityTasks struct {
	tasks   []activityTask // foreground task first
	serial  int32
	intents map[*vm.Object][]vm.Val
	results map[*vm.Object][]activityResult
}

// SaveActivityState captures the app's tasks without stopping the running app.
// The returned bytes contain no VM references.
func (e *Env) SaveActivityState() ([]byte, error) {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()

	if e.savingTask {
		return nil, fmt.Errorf("activity state capture is already running")
	}
	if e.TopAct == nil || e.MainActivityClass == "" {
		return nil, fmt.Errorf("activity state requires a running Java Activity")
	}
	e.savingTask = true
	defer func() { e.savingTask = false }()

	e.ensureActivityTask()
	e.finalizeCoveredFinishingActivities()
	capture := e.captureActivityTasks()
	serial := e.activityTaskSerial
	positions := make(map[*vm.Object]int)
	for _, task := range capture {
		for _, act := range task.activities {
			if len(positions) >= activityStateMaxActivities {
				return nil, fmt.Errorf("activity state supports at most %d Activities", activityStateMaxActivities)
			}
			if act == nil || !isStateActivity(act.Class) {
				return nil, fmt.Errorf("activity state requires Java Activity instances")
			}
			positions[act] = len(positions) + 1
		}
	}
	if !e.activityTasksStable(capture, serial) {
		return nil, fmt.Errorf("activity tasks are changing")
	}

	identity, err := e.activityStateAPKIdentity()
	if err != nil {
		return nil, err
	}
	codec := activityStateCodec{e: e, active: make(map[*vm.Object]bool)}
	state := activityStateSnapshot{
		Format: 4, Package: e.PkgName, VersionCode: e.VersionCode,
		APK: identity, Launcher: vm.ClassNameToDescriptor(e.MainActivityClass),
		Task: capture[0].info, TaskSerial: serial,
	}
	for i, task := range capture {
		stack := make([]activityStateEntry, len(task.activities))
		for j, act := range task.activities {
			entry, err := e.saveActivityEntry(&codec, act, positions)
			if err != nil {
				return nil, fmt.Errorf("saving %s: %w", act.Class.Descriptor, err)
			}
			if !e.activityTasksStable(capture, serial) {
				return nil, fmt.Errorf("activity tasks changed while saving state")
			}
			stack[j] = entry
		}
		if i == 0 {
			state.Stack = stack
		} else {
			state.Background = append(state.Background, activityStateTask{Info: task.info, Stack: stack})
		}
	}
	snapshot, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	if len(snapshot) > activityStateMaxBytes {
		return nil, fmt.Errorf("activity state exceeds %d bytes", activityStateMaxBytes)
	}
	return snapshot, nil
}

func (e *Env) captureActivityTasks() []activityTaskCapture {
	foreground := activityTaskCapture{
		info: e.foregroundTask, activities: make([]*vm.Object, 0, len(e.activityStack)+1),
	}
	for _, screen := range e.activityStack {
		foreground.activities = append(foreground.activities, screen.activity)
	}
	foreground.activities = append(foreground.activities, e.TopAct)
	tasks := make([]activityTaskCapture, 1, len(e.backgroundTasks)+1)
	tasks[0] = foreground
	for _, task := range e.backgroundTasks {
		capture := activityTaskCapture{info: task.info, activities: make([]*vm.Object, 0, len(task.screens))}
		for _, screen := range task.screens {
			capture.activities = append(capture.activities, screen.activity)
		}
		tasks = append(tasks, capture)
	}
	return tasks
}

func (e *Env) activityTasksStable(tasks []activityTaskCapture, serial int32) bool {
	if e.activityTaskSerial != serial || e.foregroundTask != tasks[0].info ||
		len(tasks[0].activities) != len(e.activityStack)+1 || len(tasks) != len(e.backgroundTasks)+1 ||
		!activityCanSave(tasks[0].activities[len(tasks[0].activities)-1], e.TopAct) {
		return false
	}
	for i, screen := range e.activityStack {
		if !activityCanSave(tasks[0].activities[i], screen.activity) {
			return false
		}
	}
	for i, parked := range e.backgroundTasks {
		saved := tasks[i+1]
		if parked.info != saved.info || len(parked.screens) != len(saved.activities) {
			return false
		}
		for j, screen := range parked.screens {
			if !activityCanSave(saved.activities[j], screen.activity) {
				return false
			}
		}
	}
	return true
}

func activityCanSave(expected, actual *vm.Object) bool {
	return expected == actual && actual != nil && !actual.GetField("_finishing").Bool() &&
		!actual.GetField("_destroyed").Bool() && !actual.GetField("_recreatePending").Bool() && !actual.GetField("_creating").Bool()
}

func (e *Env) saveActivityEntry(codec *activityStateCodec, act *vm.Object, positions map[*vm.Object]int) (activityStateEntry, error) {
	entry := activityStateEntry{Activity: act.Class.Descriptor, IntentNull: act.GetField("_intentNull").Bool()}
	state := act.GetField("_pendingActivityState")
	if !act.GetField("_restoreDeferred").Bool() {
		bundle, ex := e.captureActivityBundle(act)
		if ex != nil {
			return entry, fmt.Errorf("onSaveInstanceState: %s", e.VM.FormatException(ex))
		}
		state = bundle
	}
	var err error
	entry.Bundle, err = codec.save(state, 0)
	if err != nil {
		return entry, err
	}
	entry.Intent, err = codec.saveOptionalIntent(act.GetField("_intent"))
	if err != nil {
		return entry, err
	}
	target := act.GetField("_activityResultTarget").Ref
	if target != nil && !target.GetField("_finishing").Bool() && !target.GetField("_destroyed").Bool() {
		entry.ResultTarget = positions[target]
		if entry.ResultTarget == 0 || act == target || act.GetField("_taskID").Int() != target.GetField("_taskID").Int() {
			return entry, fmt.Errorf("invalid activity result target in task")
		}
		entry.Result.Request = act.GetField("_activityRequestCode").Int()
		entry.Result.Code = act.GetField("_activityResultCode").Int()
		entry.Result.Intent, err = codec.saveOptionalIntent(act.GetField("_activityResultData"))
		if err != nil {
			return entry, err
		}
	}
	for _, value := range e.activityIntents[act] {
		intent, err := codec.saveOptionalIntent(value)
		if err != nil {
			return entry, err
		}
		if intent == nil {
			return entry, fmt.Errorf("invalid pending activity Intent")
		}
		entry.NewIntents = append(entry.NewIntents, *intent)
	}
	for _, result := range e.activityResults[act] {
		if err := codec.visit(0, 0); err != nil {
			return entry, err
		}
		intent, err := codec.saveOptionalIntent(result.data)
		if err != nil {
			return entry, err
		}
		entry.Pending = append(entry.Pending, activityStateResult{Request: result.requestCode.Int(), Code: result.resultCode.Int(), Intent: intent})
	}
	return entry, nil
}

// BootWithActivityState restores the saved task in a fresh mounted Env.
// A failed boot should be discarded by the host.
func (e *Env) BootWithActivityState(snapshot []byte) error {
	if len(snapshot) == 0 || len(snapshot) > activityStateMaxBytes {
		return fmt.Errorf("invalid activity state size")
	}
	return e.boot(snapshot)
}

func (e *Env) restoreActivityState(snapshot []byte) (*restoredActivityTasks, error) {
	if e.AppObj != nil || e.TopAct != nil {
		return nil, fmt.Errorf("activity state requires a fresh Android environment")
	}
	var state activityStateSnapshot
	if err := json.Unmarshal(snapshot, &state); err != nil {
		return nil, fmt.Errorf("invalid activity state: %w", err)
	}
	switch state.Format {
	case 1:
		if state.Bundle == nil || len(state.Stack) != 0 || len(state.Background) != 0 {
			return nil, fmt.Errorf("invalid launcher activity state")
		}
		state.Stack = []activityStateEntry{{Activity: state.Launcher, Bundle: *state.Bundle}}
	case 2, 3, 4:
		if state.Bundle != nil || len(state.Stack) == 0 || len(state.Stack) > activityStateMaxActivities ||
			(state.Format < 4 && len(state.Background) != 0) {
			return nil, fmt.Errorf("invalid activity state stack")
		}
	default:
		return nil, fmt.Errorf("unsupported activity state format")
	}
	if e.MainActivityClass == "" || state.Package != e.PkgName || state.VersionCode != e.VersionCode ||
		state.Launcher != vm.ClassNameToDescriptor(e.MainActivityClass) {
		return nil, fmt.Errorf("activity state belongs to a different APK or launcher")
	}
	identity, err := e.activityStateAPKIdentity()
	if err != nil {
		return nil, err
	}
	if state.APK != identity {
		return nil, fmt.Errorf("activity state belongs to a different APK or split set")
	}
	if state.Format < 4 {
		base := state.Stack[0].Activity
		state.Task = activityTaskInfo{
			ID: 1, Affinity: e.componentLaunchInfo(base).affinity, Base: base, Launcher: base == state.Launcher,
		}
		state.TaskSerial = 1
	}
	tasks := append([]activityStateTask{{Info: state.Task, Stack: state.Stack}}, state.Background...)
	total, err := e.validateSavedActivityTasks(tasks, state.TaskSerial, state.Format, state.Launcher)
	if err != nil {
		return nil, err
	}
	return e.decodeActivityTasks(tasks, state.TaskSerial, total)
}

func (e *Env) validateSavedActivityTasks(tasks []activityStateTask, serial int32, format int, launcher string) (int, error) {
	seen := make(map[int32]bool, len(tasks))
	var entries []activityStateEntry
	hasLauncher := false
	for _, task := range tasks {
		info := task.Info
		start := len(entries)
		if len(task.Stack) == 0 || start+len(task.Stack) > activityStateMaxActivities ||
			info.ID <= 0 || info.ID > serial || seen[info.ID] || len(info.Base) < 3 || len(info.Base) > 1024 ||
			!isSubclassDesc(e.VM.ResolveClass(info.Base), "Landroid/app/Activity;") ||
			info.Affinity != e.componentLaunchInfo(info.Base).affinity ||
			(info.Launcher && (hasLauncher || info.Base != launcher)) {
			return 0, fmt.Errorf("invalid saved Activity task")
		}
		seen[info.ID] = true
		hasLauncher = hasLauncher || info.Launcher
		end := start + len(task.Stack)
		for j, entry := range task.Stack {
			i := len(entries)
			legacyInvalid := format < 3 && (entry.ResultTarget > j || entry.IntentNull || len(entry.NewIntents) != 0)
			wrongTask := entry.ResultTarget != 0 && entry.ResultTarget <= start
			if legacyInvalid || wrongTask || !entry.valid(i, end) || !isStateActivity(e.VM.ResolveClass(entry.Activity)) {
				return 0, fmt.Errorf("invalid saved Activity at stack index %d", i)
			}
			entries = append(entries, entry)
		}
	}
	// Reordering changes stack order without changing which instance
	// started which Activity for a result.
	for i := range entries {
		for at, steps := i, 0; entries[at].ResultTarget > 0; steps++ {
			if steps == len(entries) {
				return 0, fmt.Errorf("cyclic activity result targets")
			}
			at = entries[at].ResultTarget - 1
		}
	}
	return len(entries), nil
}

func (e *Env) decodeActivityTasks(tasks []activityStateTask, serial int32, total int) (*restoredActivityTasks, error) {
	codec := activityStateCodec{e: e}
	restored := &restoredActivityTasks{
		serial: serial, tasks: make([]activityTask, 0, len(tasks)),
	}
	instances := make([]*vm.Object, 0, total)
	for _, task := range tasks {
		out := activityTask{info: task.Info, screens: make([]activityScreen, 0, len(task.Stack))}
		for _, entry := range task.Stack {
			item, err := e.restoreActivityEntry(&codec, entry)
			if err != nil {
				return nil, fmt.Errorf("restoring %s: %w", entry.Activity, err)
			}
			act := item.activity
			act.SetField("_taskID", vm.IntVal(task.Info.ID))
			out.screens = append(out.screens, activityScreen{activity: act})
			instances = append(instances, act)
			if len(item.intents) > 0 {
				if restored.intents == nil {
					restored.intents = make(map[*vm.Object][]vm.Val)
				}
				restored.intents[act] = item.intents
			}
			if len(item.results) > 0 {
				if restored.results == nil {
					restored.results = make(map[*vm.Object][]activityResult)
				}
				restored.results[act] = item.results
			}
		}
		restored.tasks = append(restored.tasks, out)
	}
	i := 0
	for _, task := range tasks {
		for _, entry := range task.Stack {
			if entry.ResultTarget > 0 {
				instances[i].SetField("_activityResultTarget", vm.RefVal(instances[entry.ResultTarget-1]))
			}
			i++
		}
	}
	return restored, nil
}

func isStateActivity(class *vm.Class) bool {
	const abstractOrInterface = 0x400 | 0x200
	return class != nil && !class.IsStub && !class.IsHost && class.AccessFlags&abstractOrInterface == 0 &&
		isSubclassDesc(class, "Landroid/app/Activity;") && !isSubclassDesc(class, "Landroid/app/NativeActivity;")
}

func (entry activityStateEntry) valid(index, length int) bool {
	return len(entry.Activity) > 2 && len(entry.Activity) <= 1024 && entry.Activity[0] == 'L' &&
		entry.Activity[len(entry.Activity)-1] == ';' &&
		entry.Bundle.Type == "bundle" && entry.Bundle.Class == bundleClass &&
		(!entry.IntentNull || entry.Intent == nil) &&
		entry.ResultTarget >= 0 && entry.ResultTarget <= length && entry.ResultTarget != index+1 && entry.Result.Request >= 0 &&
		(entry.ResultTarget > 0 || entry.Result == (activityStateResult{}))
}

func (e *Env) restoreActivityEntry(codec *activityStateCodec, entry activityStateEntry) (restoredActivityState, error) {
	state, err := codec.restore(entry.Bundle, 0)
	if err != nil {
		return restoredActivityState{}, err
	}
	intent, err := codec.restoreOptionalIntent(entry.Intent)
	if err != nil {
		return restoredActivityState{}, err
	}
	result, err := codec.restoreOptionalIntent(entry.Result.Intent)
	if err != nil {
		return restoredActivityState{}, err
	}
	item := restoredActivityState{}
	for _, value := range entry.NewIntents {
		intent, err := codec.restoreOptionalIntent(&value)
		if err != nil {
			return item, err
		}
		item.intents = append(item.intents, intent)
	}
	for _, queued := range entry.Pending {
		if err := codec.visit(0, 0); err != nil {
			return item, err
		}
		if queued.Request < 0 {
			return item, fmt.Errorf("invalid queued activity request code")
		}
		intent, err := codec.restoreOptionalIntent(queued.Intent)
		if err != nil {
			return item, err
		}
		item.results = append(item.results, activityResult{vm.IntVal(queued.Request), vm.IntVal(queued.Code), intent})
	}

	act := e.VM.NewObject(entry.Activity)
	act.SetField("_restoreDeferred", vm.BoolVal(true))
	act.SetField("_pendingActivityState", state)
	act.SetField("_intent", intent)
	act.SetField("_intentNull", vm.BoolVal(entry.IntentNull))
	if entry.ResultTarget > 0 {
		act.SetField("_activityRequestCode", vm.IntVal(entry.Result.Request))
		act.SetField("_activityResultCode", vm.IntVal(entry.Result.Code))
		act.SetField("_activityResultData", result)
	}
	item.activity = act
	return item, nil
}

func (e *Env) activateRestoredActivityTask(state *restoredActivityTasks) *vm.Object {
	e.activityTaskSerial = state.serial
	e.activityIntents, e.activityResults = state.intents, state.results
	e.backgroundTasks = state.tasks[1:]
	e.restoreForegroundTask(state.tasks[0])
	return e.TopAct
}

func (e *Env) activityStateAPKIdentity() (string, error) {
	hash := sha256.New()
	if e.VFS == nil {
		return "", fmt.Errorf("activity state requires a mounted APK")
	}
	files := append([]string{"/data/app/" + e.PkgName + "/base.apk"}, e.SplitAPKPaths...)
	slices.Sort(files[1:])
	const chunkBytes = 8 << 20
	for _, file := range files {
		data, ok := e.VFS.ReadFileView(file)
		if !ok {
			return "", fmt.Errorf("activity state requires the mounted APK and all splits")
		}
		var length [8]byte
		binary.LittleEndian.PutUint64(length[:], uint64(len(file)))
		_, _ = hash.Write(length[:])
		_, _ = hash.Write([]byte(file))
		binary.LittleEndian.PutUint64(length[:], uint64(len(data)))
		_, _ = hash.Write(length[:])
		for len(data) > chunkBytes {
			_, _ = hash.Write(data[:chunkBytes])
			data = data[chunkBytes:]
			if runtime.GOOS == "js" {
				time.Sleep(time.Millisecond)
			}
		}
		_, _ = hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (e *Env) captureActivityBundle(act *vm.Object) (vm.Val, *vm.Object) {
	v := e.VM
	state := vm.RefVal(v.NewObjectWithData(bundleClass, make(map[string]vm.Val)))
	const saveCallback = "(Landroid/app/Activity;Landroid/os/Bundle;)V"
	e.dispatchLifecycleCallbacks(act, "onActivityPreSaveInstanceState", saveCallback, vm.RefVal(act), state)
	if _, ex := v.CallVirtual(act, "onSaveInstanceState", activityStateCallback, state); ex != nil {
		return vm.NullVal(), ex
	}
	e.dispatchLifecycleCallbacks(act, "onActivitySaveInstanceState", saveCallback, vm.RefVal(act), state)
	e.dispatchLifecycleCallbacks(act, "onActivityPostSaveInstanceState", saveCallback, vm.RefVal(act), state)
	return state, nil
}

func (e *Env) finalizeCoveredFinishingActivities() {
	var covered []*vm.Object
	for _, sc := range e.activityStack {
		if sc.activity == nil {
			continue
		}
		if sc.activity.GetField("_recreatePending").Bool() {
			sc.activity.SetField("_recreatePending", vm.BoolVal(false))
		}
		if sc.activity.GetField("_finishing").Bool() || sc.activity.GetField("_destroyed").Bool() {
			covered = append(covered, sc.activity)
		}
	}
	for _, task := range e.backgroundTasks {
		for _, sc := range task.screens {
			if sc.activity == nil {
				continue
			}
			if sc.activity.GetField("_recreatePending").Bool() {
				sc.activity.SetField("_recreatePending", vm.BoolVal(false))
			}
			if sc.activity.GetField("_finishing").Bool() || sc.activity.GetField("_destroyed").Bool() {
				covered = append(covered, sc.activity)
			}
		}
	}
	for _, act := range covered {
		e.completeActivityFinish(act)
	}
}
