package harmony

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

type arkPage struct {
	navigation         *arkNavigation
	navParent          *arkPage
	nativeSurfaces     map[uint64]*arkNativeSurface
	name               string
	id                 uint64
	renderID           uint64
	state              map[string]string
	params             pandaVal
	props              map[string]pandaVal
	env                *lexicalEnv
	method             *PandaMethod
	children           []arkChild
	closures           map[string]pandaVal
	sliders            map[string]*sliderOptions
	lists              map[string]*arkListPosition
	listKeys           map[arkRenderKey]string
	nextList           uint64
	itemActions        map[arkRenderKey]string
	nextItemAction     uint64
	dataSources        map[string]arkDataSubscription
	viewControlActions map[string]string
	viewControlValues  map[string]string
	built              bool
	boundView          bool
	shown              bool
}

type arkRoute struct {
	op, page string
	params   pandaVal
	index    int
	single   bool
	followup *arkRoute
}

func (rt *Runtime) newPage(name string, params pandaVal) *arkPage {
	rt.nextPage++
	state := maps.Clone(rt.pageStates[name])
	if state == nil {
		state = make(map[string]string)
	}
	return &arkPage{name: name, id: rt.nextPage, state: state, params: params}
}

func (rt *Runtime) activatePage(page *arkPage) {
	rt.activePage = page
	rt.CurrentPage = page.name
	rt.State = page.state
}

func (rt *Runtime) selectPage(name string) {
	if rt.activePage != nil && rt.activePage.name == name {
		return
	}
	if rt.tabPages == nil {
		rt.tabPages = make(map[string]*arkPage)
	}
	page := rt.tabPages[name]
	if page == nil {
		page = rt.newPage(name, pandaVal{})
		rt.tabPages[name] = page
	}
	rt.hidePage(rt.activePage)
	for _, frame := range rt.routeStack {
		if rt.tabPages[frame.name] != frame {
			rt.discardPage(frame)
		}
	}
	rt.routeStack = []*arkPage{page}
	rt.activatePage(page)
}

func (rt *Runtime) replaceWindowContent(name string) {
	if page := rt.activePage; len(rt.routeStack) == 1 && page != nil &&
		page.name == name && page.method == nil && !page.built {
		return
	}
	rt.hidePage(rt.activePage)
	for _, page := range rt.routeStack {
		rt.discardPage(page)
	}
	for _, page := range rt.tabPages {
		rt.discardPage(page)
	}
	page := rt.newPage(name, pandaVal{})
	rt.tabPages = map[string]*arkPage{name: page}
	rt.routeStack = []*arkPage{page}
	rt.activatePage(page)
}

func (ctx *pandaExecCtx) route(method string, args []pandaVal) pandaVal {
	rt := ctx.rt
	if rt == nil || rt.activePage == nil {
		ctx.unsupported = "router has no active page"
		return pandaVal{}
	}
	rt.managedRoutes = true
	switch method {
	case "getParams":
		return rt.activePage.params
	case "getLength":
		return pandaVal{kind: pvStr, s: strconv.Itoa(len(rt.routeStack))}
	case "getState":
		return rt.routerState(len(rt.routeStack) - 1)
	case "getStateByIndex":
		if len(args) == 1 {
			if index, ok := arkNumber(args[0], len(rt.routeStack)); ok && index > 0 {
				return rt.routerState(index - 1)
			}
		}
		return pandaVal{}
	case "getStateByUrl":
		states := emptyArray()
		if len(args) == 1 && args[0].kind == pvStr {
			url := strings.TrimPrefix(args[0].s, "/")
			for i, page := range rt.routeStack {
				if page.name == url {
					states.storeIndex(int(states.props["length"].i), rt.routerState(i))
				}
			}
		}
		return states
	case "clear":
		// Hide and removal hooks can request another change. Complete the
		// current transition before modifying the stack they are leaving.
		if rt.applyingRoute {
			rt.pendingRoute = &arkRoute{op: method}
		} else {
			rt.clearRouteHistory()
		}
		return pandaVal{}
	}
	req := arkRoute{op: method}
	if len(args) > 0 {
		if args[0].kind == pvObj {
			req.page = args[0].props["url"].asString()
			req.params = args[0].props["params"]
		} else if method == "back" && (args[0].kind == pvInt || args[0].kind == pvFloat) {
			index, ok := arkNumber(args[0], len(rt.routeStack)-1)
			if !ok || index == 0 {
				return pandaVal{}
			}
			req.index = index
			if len(args) > 1 {
				req.params = args[1]
			}
		} else {
			req.page = args[0].asString()
		}
		req.page = strings.TrimPrefix(req.page, "/")
	}
	switch method {
	case "pushUrl", "replaceUrl":
		if !slices.Contains(rt.Pages, req.page) {
			ctx.unsupported = "unknown router page " + req.page
			return pandaVal{}
		}
		// RouterMode.Single reuses the most recent matching stack entry.
		req.single = len(args) > 1 && args[1].kind == pvInt && args[1].i == 1
	case "back":
	default:
		ctx.unsupported = "unsupported router." + method
		return pandaVal{}
	}
	if pending := rt.pendingRoute; pending != nil && pending.op == "windowContent" {
		// A loadContent reaction can request navigation before the first
		// snapshot. The window content must be installed before that route.
		pending.followup = &req
	} else {
		rt.pendingRoute = &req
	}
	if method != "back" {
		promise := newPromise()
		ctx.settlePromise(promise, pandaVal{}, false)
		return promise
	}
	return pandaVal{}
}

func (rt *Runtime) routerState(index int) pandaVal {
	if index < 0 || index >= len(rt.routeStack) {
		return pandaVal{}
	}
	page := rt.routeStack[index]
	dir, name := path.Split(page.name)
	return pandaVal{kind: pvObj, props: map[string]pandaVal{
		"index": arkInt(index + 1), "name": {kind: pvStr, s: name}, "path": {kind: pvStr, s: dir},
		"params": page.params,
	}}
}

func (rt *Runtime) clearRouteHistory() {
	last := len(rt.routeStack) - 1
	if last < 1 {
		return
	}
	history := rt.routeStack[:last]
	rt.routeStack = rt.routeStack[last:]
	for i := len(history) - 1; i >= 0; i-- {
		rt.discardPage(history[i])
	}
	clear(history)
}

func (rt *Runtime) applyRoute(req arkRoute) {
	rt.applyingRoute = true
	defer func() { rt.applyingRoute = false }()
	switch req.op {
	case "clear":
		rt.clearRouteHistory()
		return
	case "windowContent":
		rt.replaceWindowContent(req.page)
		return
	}

	stack := rt.routeStack
	current := rt.activePage
	if req.op == "back" || req.single {
		target := len(stack) - 2
		if req.single {
			target++
		}
		if req.index > 0 {
			if req.index >= len(stack) {
				return
			}
			target = req.index - 1
		}
		if req.page != "" {
			for target >= 0 && stack[target].name != req.page {
				target--
			}
		}
		if target >= 0 {
			next := stack[target]
			if next != current {
				rt.hidePage(current)
				for i := len(stack) - 1; i > target; i-- {
					rt.discardPage(stack[i])
				}
			}
			if req.params.kind != pvUndef {
				next.params = req.params
			}
			clear(stack[target+1:])
			rt.routeStack = stack[:target+1]
			rt.activatePage(next)
			return
		}
		if req.op == "back" {
			return
		}
	}
	if req.op == "pushUrl" && len(stack) >= 32 {
		rt.actionDiagnostic = "router page stack limit"
		return
	}
	next := rt.newPage(req.page, req.params)
	if req.op == "replaceUrl" {
		rt.retiredPage = current
		rt.routeStack[len(stack)-1] = next
	} else {
		rt.hidePage(current)
		rt.routeStack = append(stack, next)
	}
	rt.activatePage(next)
}

func (ctx *pandaExecCtx) pageHook(page *arkPage, name string) (pandaVal, bool) {
	if page == nil || page.method == nil || ctx.unsupported != "" {
		return pandaVal{}, false
	}
	hook := page.props[name]
	if hook.fn == nil && !page.boundView {
		hook = pandaVal{kind: pvFunc, fn: componentMethod(page.method, name), props: page.props, env: page.env}
	}
	if hook.fn == nil {
		return pandaVal{}, false
	}
	result := ctx.invoke(hook, 0)
	if ctx.unsupported != "" {
		ctx.unsupported = name + ": " + ctx.unsupported
	}
	return result, true
}

func (rt *Runtime) hidePage(page *arkPage) {
	if page == nil || !page.shown {
		return
	}
	page.shown = false
	rt.cancelXComponentTouches(page)
	if page.navigation != nil {
		rt.hideDestination(page.navigation.active)
	}
	rt.runPageHook(page, "onPageHide")
	page.closures, page.itemActions, page.sliders = nil, nil, nil
	page.viewControlActions = nil
	for i := range page.children {
		page.children[i].paint = nil
	}
}

func (rt *Runtime) runPageHook(page *arkPage, name string) pandaVal {
	current := rt.activePage
	rt.activatePage(page)
	ctx := &pandaExecCtx{rt: rt}
	result, _ := ctx.pageHook(page, name)
	if ctx.unsupported != "" {
		rt.actionDiagnostic = ctx.unsupported
	}
	rt.activatePage(current)
	return result
}

func (rt *Runtime) discardPage(page *arkPage) {
	if page == nil {
		return
	}
	if rt.tabPages[page.name] == page {
		delete(rt.tabPages, page.name)
	}
	if page.navigation != nil {
		rt.discardNavigation(page.navigation)
		page.navigation = nil
	}
	rt.runPageHook(page, "aboutToDisappear")
	current := rt.activePage
	rt.activatePage(page)
	for id := range page.nativeSurfaces {
		rt.closeNativeSurface(page, id)
	}
	ctx := &pandaExecCtx{rt: rt}
	for _, child := range page.children {
		ctx.disposeComponent(child.component, true)
	}
	if ctx.unsupported != "" {
		rt.actionDiagnostic = ctx.unsupported
	}
	rt.runPageHook(page, "aboutToBeDeleted")
	ctx.releaseSubscriber(page.props)
	for group := range page.dataSources {
		ctx = &pandaExecCtx{rt: rt}
		ctx.removeListSource(page, group, 0)
		if ctx.unsupported != "" {
			rt.actionDiagnostic = ctx.unsupported
		}
	}
	// Stack reslicing can retain popped entries in its backing array.
	page.children, page.closures, page.lists, page.props, page.env, page.sliders = nil, nil, nil, nil, nil, nil
	page.listKeys, page.itemActions = nil, nil
	page.viewControlActions, page.viewControlValues = nil, nil
	page.state, page.dataSources, page.params = nil, nil, pandaVal{}
	page.navParent = nil
	rt.activatePage(current)
	delete(rt.abcStorage, page.storageKey())
}

func (page *arkPage) storageKey() string {
	return "route:" + strconv.FormatUint(page.id, 10)
}

// Runtimes retain the package browser for source previews and inspection.
// Compiled interfaces with a Router provide their own navigation.
func (rt *Runtime) hasCompiledRouter() bool {
	if rt.ABC == nil || len(rt.Pages) < 2 {
		return false
	}
	for i := range rt.ABC.Classes {
		cls := &rt.ABC.Classes[i]
		rec := cls.module.readModule(cls.moduleRecord)
		for row := rec.imports; len(row) > 0; row = row[10:] {
			link := cls.module.request(rec, row[8:], cls.module.moduleName(row[4:]))
			if link.source == "@ohos:router" || link.source == "@kit:ArkUI" && link.name == "router" {
				return true
			}
		}
		for _, m := range cls.Methods {
			if slices.Contains(m.Strings, "getRouter") {
				return true
			}
		}
	}
	return false
}
