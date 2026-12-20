package frameworks

import (
	"slices"
	"testing"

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
