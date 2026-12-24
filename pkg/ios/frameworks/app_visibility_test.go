package frameworks

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestSceneVisibility(t *testing.T) {
	e, window, _, _ := layoutScene()
	rt := e.RT
	rt.RegisterHostClass("TestDelegate", "NSObject")
	e.App = rt.AllocHostObj("UIApplication", nil)
	e.AppDelegate = rt.AllocHostObj("TestDelegate", nil)
	e.windowScene = rt.AllocHostObj("UIWindowScene", nil)
	e.sceneDelegate = rt.AllocHostObj("TestDelegate", nil)
	if rt.CallObjC(window, "windowScene") != e.windowScene || rt.CallObjC(e.windowScene, "delegate") != e.sceneDelegate {
		t.Fatal("missing connected scene")
	}
	var got, want []string
	for i, suffix := range []string{"WillResignActive", "DidEnterBackground", "WillEnterForeground", "DidBecomeActive"} {
		state := []uint64{1, 2, 1, 0}[i]
		method := "scene" + suffix + ":"
		rt.AddMethod("TestDelegate", "application"+suffix+":", func(*objc.Runtime, uint64, string) { t.Error("unexpected app callback") })
		rt.AddMethod("TestDelegate", method, func(rt *objc.Runtime, self uint64, sel string) {
			if self != e.sceneDelegate || rt.CPU.X[2] != e.windowScene || rt.CallObjC(e.App, "applicationState") != state || rt.CallObjC(e.windowScene, "activationState") != state {
				t.Errorf("wrong scene state at %s", sel)
			}
			got = append(got, sel)
		})
		want = append(want, method)
		sceneEvent := []string{"WillDeactivate", "DidEnterBackground", "WillEnterForeground", "DidActivate"}[i]
		for _, name := range []string{"UIScene" + sceneEvent + "Notification", "UIApplication" + suffix + "Notification"} {
			want = append(want, name)
			object := e.App
			if name == "UIScene"+sceneEvent+"Notification" {
				object = e.windowScene
			}
			e.Notifications[name] = []notifObserver{{Observer: e.AppDelegate, Selector: name, Object: object}}
			rt.AddMethod("TestDelegate", name, func(rt *objc.Runtime, self uint64, sel string) { got = append(got, sel) })
		}
	}
	for _, hidden := range []bool{false, true, true, false, false} {
		e.SetBackgrounded(hidden)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestCFRunLoopWakeCycleBracketsVisibilityAndSourceSignals(t *testing.T) {
	m := mem.New()
	rt := objc.New(m)
	e := NewEnv(rt, NewVFS(""))
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	rt.RegisterHostClass("RunLoopDelegate", "NSObject")
	e.App = rt.AllocHostObj("UIApplication", nil)
	e.AppDelegate = rt.AllocHostObj("RunLoopDelegate", nil)

	// Mimic tao's iOS AppState machine: Waiting after kCFRunLoopBeforeWaiting (0x20),
	// Processing after kCFRunLoopAfterWaiting (0x40). Any delegate or source callback
	// arriving while Waiting is a fatal state violation.
	state := "processing"
	var trace []string

	obsTrap := rt.HostFunction(func(rt *objc.Runtime) {
		act := rt.CPU.X[1]
		switch act {
		case 0x20:
			if state != "processing" {
				t.Errorf("BeforeWaiting fired in state=%s", state)
			}
			state = "waiting"
			trace = append(trace, "beforeWaiting")
		case 0x40:
			if state != "waiting" {
				t.Errorf("AfterWaiting fired in state=%s", state)
			}
			state = "processing"
			trace = append(trace, "afterWaiting")
		case 0x04:
			if state != "processing" {
				t.Errorf("BeforeSources fired in state=%s", state)
			}
			trace = append(trace, "beforeSources")
		}
	})
	srcTrap := rt.HostFunction(func(rt *objc.Runtime) {
		if state != "processing" {
			t.Errorf("CFRunLoopSource perform fired while state=%s (expected processing)", state)
		}
		trace = append(trace, "sourcePerform")
	})

	callSym := func(name string) {
		fn := rt.SymbolHandlers[name]
		if fn == nil {
			t.Fatalf("missing symbol %s", name)
		}
		fn(rt)
	}

	// Register observer for BeforeWaiting(0x20) | AfterWaiting(0x40) | BeforeSources(0x04)
	rt.CPU.X[0] = 0
	rt.CPU.X[1] = 0x20 | 0x40 | 0x04
	rt.CPU.X[2] = 1
	rt.CPU.X[3] = 0
	rt.CPU.X[4] = obsTrap
	rt.CPU.X[5] = 0
	callSym("_CFRunLoopObserverCreate")
	obsPtr := rt.CPU.X[0]
	rt.CPU.X[0] = 1
	rt.CPU.X[1] = obsPtr
	callSym("_CFRunLoopAddObserver")

	// Register a CFRunLoopSource0
	srcCtx := rt.Mem.Calloc(1, 0x60)
	rt.Mem.Write64(srcCtx+0x48, srcTrap)
	rt.CPU.X[0] = 0
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = srcCtx
	callSym("_CFRunLoopSourceCreate")
	srcPtr := rt.CPU.X[0]

	for _, sel := range []string{"applicationWillResignActive:", "applicationDidEnterBackground:", "applicationWillEnterForeground:", "applicationDidBecomeActive:"} {
		selName := sel
		rt.AddMethod("RunLoopDelegate", selName, func(rt *objc.Runtime, self uint64, sel string) {
			if state != "processing" {
				t.Errorf("%s fired while state=%s (expected processing)", selName, state)
			}
			trace = append(trace, selName)
		})
	}

	// Launch completes -> RunLoop enters Waiting.
	e.RunLoopReady()
	if state != "waiting" {
		t.Fatalf("expected waiting after RunLoopReady, got %s", state)
	}

	// 1. Visibility transitions (tab hide -> show) must bracket in AfterWaiting...BeforeWaiting.
	e.SetBackgrounded(true)
	if state != "waiting" {
		t.Fatalf("expected waiting after SetBackgrounded(true), got %s", state)
	}
	e.SetBackgrounded(false)
	if state != "waiting" {
		t.Fatalf("expected waiting after SetBackgrounded(false), got %s", state)
	}

	// 2. EventLoopProxy pattern: CFRunLoopSourceSignal followed by CFRunLoopWakeUp.
	rt.CPU.X[0] = srcPtr
	callSym("_CFRunLoopSourceSignal")
	rt.CPU.X[0] = 1
	callSym("_CFRunLoopWakeUp")
	rt.DrainQueues(20)
	if state != "waiting" {
		t.Fatalf("expected waiting after DrainQueues, got %s", state)
	}

	// 3. MainQueue dispatch task must also execute inside processing state.
	mainRan := false
	rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
		Fn: func() {
			if state != "processing" {
				t.Errorf("MainQueue task ran while state=%s", state)
			}
			mainRan = true
			trace = append(trace, "mainTask")
		},
	})
	rt.DrainQueues(20)
	if !mainRan || state != "waiting" {
		t.Fatalf("mainTask failed (ran=%v state=%s)", mainRan, state)
	}
	if !slices.Contains(trace, "sourcePerform") || !slices.Contains(trace, "applicationWillResignActive:") || !slices.Contains(trace, "applicationDidBecomeActive:") {
		t.Fatalf("incomplete trace: %v", trace)
	}
}
