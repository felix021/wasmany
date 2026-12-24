package frameworks

// UIApplicationState and the corresponding single-scene activation states.
const (
	appActive uint64 = iota
	appInactive
	appBackground
)

// A scene-based application receives scene callbacks instead of app delegate
// callbacks. UIApplication notifications still reach process-wide observers.
func (e *Env) visibilityCallback(sceneSelector, appSelector string) {
	delegate, selector, object := e.AppDelegate, appSelector, e.App
	if e.windowScene != 0 {
		delegate, selector, object = e.sceneDelegate, sceneSelector, e.windowScene
	}
	if delegate != 0 && selector != "" && e.RT.LookupMethod(e.RT.GetObjectClass(delegate), selector) != nil {
		e.RT.CallObjC(delegate, selector, object)
	}
}

func (e *Env) visibilityEvent(scene, app string) {
	e.visibilityCallback("scene"+app+":", "application"+app+":")
	if e.windowScene != 0 {
		e.PostNotification("UIScene"+scene+"Notification", e.windowScene, 0)
	}
	e.PostNotification("UIApplication"+app+"Notification", e.App, 0)
}

func (e *Env) becomeActive() {
	e.appState = appActive
	e.visibilityEvent("DidActivate", "DidBecomeActive")
}

// SetBackgrounded is called on the same serialized queue as UI actions.
func (e *Env) SetBackgrounded(hidden bool) {
	if hidden == (e.appState == appBackground) {
		return
	}
	e.runInRunLoopCycle(func() {
		if hidden {
			e.appState = appInactive
			e.visibilityEvent("WillDeactivate", "WillResignActive")
			e.appState = appBackground
			e.visibilityEvent("DidEnterBackground", "DidEnterBackground")
		} else {
			e.appState = appInactive
			e.visibilityEvent("WillEnterForeground", "WillEnterForeground")
			e.becomeActive()
			e.TickTimers()
		}
	})
}
