package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

const (
	swiftMainActorShared = "_$sScM6sharedScMvgZ"
	swiftMainExecutor    = "_swift_task_getMainExecutor"
	swiftCurrentExecutor = "_swift_task_isCurrentExecutor"
)

func (e *Env) registerSwiftMainExecutor() {
	rt := e.RT
	mainActor := rt.Mem.Calloc(1, 16)
	rt.RegisterSymbol(swiftMainActorShared, func(rt *objc.Runtime) {
		rt.CPU.X[0] = mainActor
	})
	rt.RegisterSymbol(swiftMainExecutor, func(rt *objc.Runtime) {
		// Builtin.Executor is a two-word value. The main actor uses the
		// canonical identity and the default serial-executor implementation.
		rt.CPU.X[0], rt.CPU.X[1] = mainActor, 0
	})
	for _, name := range []string{swiftCurrentExecutor, "_swift_task_isCurrentExecutorWithFlags"} {
		rt.RegisterSymbol(name, func(rt *objc.Runtime) {
			identity, implementation := rt.CPU.X[0], rt.CPU.X[1]
			rt.CPU.X[0] = boolInt(identity != 0 && identity == mainActor && implementation == 0 && rt.IsMainExecution())
		})
	}
}
