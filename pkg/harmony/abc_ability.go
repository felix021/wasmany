package harmony

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// Run the Stage entry once per application. Page-only ABC files do not
// necessarily ship the ability declared by their containing package.
func (rt *Runtime) startAbility() string {
	if rt.abcStarted || rt.ABC == nil || rt.MainAbility == "" {
		return rt.abcStartError
	}
	rt.abcStarted = true
	source := rt.abilitySource
	if source == "" {
		source = rt.MainAbility
	}
	source = strings.TrimSuffix(strings.TrimSuffix(path.Clean(source), ".ets"), ".ts")
	var owner *PandaClass
	var pf *PandaFile
	for i := range rt.ABC.Classes {
		c := &rt.ABC.Classes[i]
		if c.CleanName != source && !strings.HasSuffix(c.CleanName, "/"+source) {
			continue
		}
		if !c.decoded {
			if c.module == nil {
				continue
			}
			idx, ok := c.module.classesByName[c.CleanName]
			if !ok || c.module.decodeClass(idx) != nil {
				rt.abcStartError = "invalid ability class"
				return rt.abcStartError
			}
			c = &c.module.Classes[idx]
		}
		if len(c.Methods) == 0 {
			continue
		}
		if owner != nil {
			rt.abcStartError = "ambiguous ability entry " + source
			return rt.abcStartError
		}
		owner = c
		pf = c.Methods[0].module
	}
	if owner == nil || pf == nil {
		return ""
	}
	ctx := &pandaExecCtx{rt: rt, pf: pf, closures: map[string]pandaVal{}}
	binding, _ := pf.resolveExport(moduleLink{source: owner.CleanName, name: "default"})
	if binding == nil {
		rt.abcStartError = "missing default ability export"
		return rt.abcStartError
	}
	cls := ctx.readExport(binding, 0)
	if ctx.unsupported == "" && cls.kind != pvClass {
		ctx.unsupported = "invalid ability constructor"
	}
	if ctx.unsupported == "" {
		rt.abcAbility = ctx.construct(cls, nil, 0)
		if ctx.unsupported == "" && rt.abcAbility.props == nil {
			ctx.unsupported = "invalid ability instance"
		}
	}
	if ctx.unsupported != "" {
		rt.abcStartError = rt.MainAbility + " initialization: " + ctx.unsupported
		return rt.abcStartError
	}
	str := func(s string) pandaVal { return pandaVal{kind: pvStr, s: s} }
	obj := func(fields map[string]pandaVal) pandaVal { return pandaVal{kind: pvObj, props: fields} }
	rt.abcAbility.props["context"] = rt.applicationContext()
	want := obj(map[string]pandaVal{"bundleName": str(rt.BundleName), "abilityName": str(rt.MainAbility), "moduleName": str(rt.ModuleName), "parameters": obj(map[string]pandaVal{})})
	rt.abcAbility.props["launchWant"] = want
	rt.abcAbility.props["lastRequestWant"] = want
	stage := pandaVal{kind: pvArkComp, s: "WindowStage"}
	launch := obj(map[string]pandaVal{})
	for _, call := range []struct {
		name string
		args []pandaVal
	}{
		{"onCreate", []pandaVal{want, launch}}, {"onWindowStageCreate", []pandaVal{stage}},
	} {
		if err := ctx.abilityHook(call.name, call.args...); err != "" {
			rt.abcStartError = err
			return err
		}
	}
	if !rt.backgrounded {
		rt.abcStartError = ctx.abilityHook("onForeground")
	}
	return rt.abcStartError
}

func (rt *Runtime) applicationContext() pandaVal {
	if rt.appContext.props == nil {
		str := func(s string) pandaVal { return pandaVal{kind: pvStr, s: s} }
		obj := func(fields map[string]pandaVal) pandaVal { return pandaVal{kind: pvObj, props: fields} }
		rt.appContext = obj(map[string]pandaVal{
			"abilityInfo":     obj(map[string]pandaVal{"name": str(rt.MainAbility), "bundleName": str(rt.BundleName), "moduleName": str(rt.ModuleName)}),
			"applicationInfo": obj(map[string]pandaVal{"name": str(rt.BundleName), "bundleName": str(rt.BundleName)}),
			"resourceManager": rt.rawResourceManager(),
			"config":          obj(map[string]pandaVal{"fontSizeScale": pandaFloat(1)}),
			"filesDir":        str(arkFilesDir),
			"cacheDir":        str(arkCacheDir),
			"tempDir":         str(arkTempDir),
			"preferencesDir":  str(DataDir + "/preferences"),
		})
	}
	return rt.appContext
}

func (ctx *pandaExecCtx) abilityHook(name string, args ...pandaVal) string {
	method := ctx.rt.abcAbility.props[name]
	if method.kind != pvFunc {
		return ""
	}
	result := ctx.invoke(method, 0, args...)
	if ctx.unsupported == "" && result.kind == pvPromise && result.props["status"].i == 2 {
		ctx.unsupported = "rejected lifecycle promise"
		reason := result.props["result"]
		if reason.kind == pvObj {
			reason = reason.props["message"]
		}
		if message := reason.asString(); message != "" {
			ctx.unsupported += fmt.Sprintf(": %.180s", message)
		}
	}
	if ctx.unsupported != "" {
		return ctx.rt.MainAbility + "." + name + ": " + ctx.unsupported
	}
	return ""
}

// SetBackgrounded changes the host visibility without rebuilding or
// discarding the active route. Repeated host notifications are ignored.
func (rt *Runtime) SetBackgrounded(hidden bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.backgrounded == hidden {
		return
	}
	rt.backgrounded = hidden
	rt.nativeVSync.armed, rt.nativeVSync.sample = false, false
	rt.actionDiagnostic = ""
	rt.invalidateArkSnapshot()
	ability := func(name string) {
		if rt.abcStartError == "" {
			ctx := &pandaExecCtx{rt: rt}
			if err := ctx.abilityHook(name); err != "" {
				rt.actionDiagnostic = err
			}
		}
	}
	if hidden {
		rt.hidePage(rt.activePage)
		ability("onBackground")
		return
	}
	if rt.ime.visibleSession() != 0 {
		rt.ime.session++
	}
	ability("onForeground")
	if page := rt.activePage; page != nil && page.built && !page.shown && rt.pendingRoute == nil {
		page.shown = true
		rt.runPageHook(page, "onPageShow")
	}
	rt.requestVSync()
}

func (rt *Runtime) visibleInputSession() uint64 {
	if rt.backgrounded {
		return 0
	}
	return rt.ime.visibleSession()
}

func (ctx *pandaExecCtx) windowStageCall(method string, args []pandaVal) pandaVal {
	switch method {
	case "loadContent", "loadContentByName":
		return ctx.windowLoadContent(method, args)
	case "getMainWindowSync":
		if len(args) != 0 {
			ctx.unsupported = "invalid WindowStage.getMainWindowSync arguments"
			return pandaVal{}
		}
		return ctx.rt.mainWindow()
	case "getMainWindow":
		args, callback := arkCallback(args, false)
		if len(args) != 0 {
			return ctx.windowResult(method, callback, pandaVal{}, 401, "invalid window arguments")
		}
		return ctx.windowResult(method, callback, ctx.rt.mainWindow(), 0, "")
	default:
		ctx.unsupported = "unsupported WindowStage." + method
		return pandaVal{}
	}
}

func (rt *Runtime) mainWindow() pandaVal {
	if rt.abcMainWindow.props == nil {
		rt.abcMainWindow = pandaVal{kind: pvObj, s: "ArkWindow", props: make(map[string]pandaVal)}
	}
	return rt.abcMainWindow
}

func (ctx *pandaExecCtx) windowCall(method string, args []pandaVal) pandaVal {
	switch method {
	case "loadContent", "loadContentByName":
		return ctx.windowLoadContent(method, args)
	case "isWindowShowing":
		if len(args) == 0 {
			return pandaBool(!ctx.rt.backgrounded)
		}
	}
	ctx.unsupported = "unsupported Window." + method
	return pandaVal{}
}

func (ctx *pandaExecCtx) windowLoadContent(method string, args []pandaVal) pandaVal {
	args, callback := arkCallback(args, false)
	if len(args) == 2 {
		if args[1].kind != pvUndef {
			return ctx.windowResult(method, callback, pandaVal{}, 401, "unsupported window local storage")
		}
		args = args[:1]
	}
	if len(args) != 1 || args[0].kind != pvStr || args[0].s == "" {
		return ctx.windowResult(method, callback, pandaVal{}, 401, "expected a page path or name")
	}
	page := strings.TrimPrefix(args[0].s, "/")
	if !slices.Contains(ctx.rt.Pages, page) && method == "loadContentByName" {
		name := page
		page = ""
		for _, candidate := range ctx.rt.Pages {
			if path.Base(candidate) != name {
				continue
			}
			if page != "" {
				return ctx.windowResult(method, callback, pandaVal{}, 401, "ambiguous page name "+name)
			}
			page = candidate
		}
	}
	if page == "" || !slices.Contains(ctx.rt.Pages, page) {
		return ctx.windowResult(method, callback, pandaVal{}, 401, "unknown page "+args[0].s)
	}
	// Apply the load once the current guest stack unwinds. A view may start
	// a load from within its own render or from a navigation destination.
	ctx.rt.pendingRoute = &arkRoute{op: "windowContent", page: page}
	ctx.rt.managedRoutes = true
	ctx.rt.invalidateArkSnapshot()
	return ctx.windowResult(method, callback, pandaVal{}, 0, "")
}

// The window callback overload reports success through a BusinessError
// code of zero. Run it on the same queue as promise reactions.
func (ctx *pandaExecCtx) windowResult(method string, callback, result pandaVal, code int64, message string) pandaVal {
	if callback.kind != pvFunc || code != 0 {
		return ctx.hostResult(method, false, callback, result, code, message)
	}
	if len(ctx.jobs) >= 256 {
		ctx.unsupported = method + " callback job limit"
		return pandaVal{}
	}
	status := pandaVal{kind: pvObj, props: map[string]pandaVal{"code": arkInt(0)}}
	ctx.jobs = append(ctx.jobs, &arkContinuation{receiver: callback, args: []pandaVal{status, result}, moduleDepth: ctx.moduleDepth})
	return pandaVal{}
}
