package harmony

import (
	"slices"
	"strconv"
)

const arkNavStackLimit = 32

type arkNavigation struct {
	stack, builder pandaVal
	active         *arkDestination
	destinations   map[int64]*arkDestination
}

type arkDestination struct {
	surface *arkPage
	hooks   arkDestinationHooks
	ready   bool
	shown   bool
}

type arkDestinationHooks struct {
	ready, shown, hidden, back, disappear pandaVal
}

func newArkNavStack() pandaVal {
	return pandaVal{
		kind: pvObj, s: "NavPathStack", props: make(map[string]pandaVal),
		members: map[string]pandaVal{"paths": emptyArray()},
	}
}

func (ctx *pandaExecCtx) navStackCall(method string, stack pandaVal, args []pandaVal, depth int) pandaVal {
	paths := stack.members["paths"]
	if stack.s != "NavPathStack" || paths.s != "array" {
		ctx.unsupported = "invalid NavPathStack receiver"
		return pandaVal{}
	}
	size := int(paths.props["length"].i)
	switch method {
	case "size":
		return arkInt(size)
	case "getParamByIndex":
		if len(args) == 1 {
			if index, ok := arkNumber(args[0], size-1); ok {
				return paths.props[strconv.Itoa(index)].props["param"]
			}
		}
	case "pushPathByName", "pushPath":
		if size >= arkNavStackLimit {
			ctx.unsupported = "NavPathStack depth limit"
			return pandaVal{}
		}
		var name, param, onPop pandaVal
		if method == "pushPathByName" && len(args) > 0 {
			name = args[0]
			if len(args) > 1 {
				param = args[1]
			}
			if len(args) > 2 && args[2].kind == pvFunc {
				onPop = args[2]
			}
		} else if len(args) > 0 {
			name, param, onPop = args[0].props["name"], args[0].props["param"], args[0].props["onPop"]
		}
		if name.kind != pvStr || name.s == "" {
			ctx.unsupported = "NavPathStack path requires a name"
			return pandaVal{}
		}
		id := stack.members["nextPath"].i + 1
		stack.members["nextPath"] = pandaVal{kind: pvInt, i: id}
		paths.storeIndex(size, pandaVal{kind: pvObj, i: id, props: map[string]pandaVal{
			"name": name, "param": param, "onPop": onPop,
		}})
		if ctx.rt != nil {
			ctx.rt.invalidateArkSnapshot()
		}
	case "pop":
		if size == 0 {
			return pandaVal{}
		}
		key := strconv.Itoa(size - 1)
		info := paths.props[key]
		delete(paths.props, key)
		paths.props["length"] = arkInt(size - 1)
		if ctx.rt != nil {
			ctx.rt.invalidateArkSnapshot()
		}
		if callback := info.props["onPop"]; callback.kind == pvFunc && callback.fn != nil {
			var result pandaVal
			// The one-boolean overload controls animation.
			if len(args) > 0 && (len(args) > 1 || args[0].kind != pvBool) {
				result = args[0]
			}
			ctx.invoke(callback, depth, pandaVal{kind: pvObj, props: map[string]pandaVal{"info": info, "result": result}})
		}
		return info
	case "clear":
		if size > 0 {
			stack.members["paths"] = emptyArray()
			if ctx.rt != nil {
				ctx.rt.invalidateArkSnapshot()
			}
		}
	default:
		ctx.unsupported = "unsupported NavPathStack." + method
	}
	return pandaVal{}
}

func (nav *arkNavigation) top() pandaVal {
	paths := nav.stack.members["paths"]
	return paths.props[strconv.FormatInt(paths.props["length"].i-1, 10)]
}

func (ctx *pandaExecCtx) navigationComponent(comp, method string, args []pandaVal, depth int) {
	page := ctx.rt.activePage
	switch method {
	case "create":
		if comp == "Navigation" {
			if page == nil || ctx.destination != nil || ctx.navigation != nil || len(args) == 0 ||
				args[0].kind != pvObj || args[0].s != "NavPathStack" || args[0].members == nil {
				ctx.unsupported = "Navigation requires one NavPathStack on the page"
				return
			}
			nav := page.navigation
			if nav == nil || nav.stack.identity() != args[0].identity() {
				if nav != nil {
					ctx.rt.discardNavigation(nav)
				}
				nav = &arkNavigation{stack: args[0]}
			}
			page.navigation, ctx.navigation = nav, nav
			ctx.rt.managedRoutes = true
		} else {
			if ctx.destination == nil || ctx.hasNavDestination {
				ctx.unsupported = "NavDestination requires a destination builder"
				return
			}
			ctx.hasNavDestination = true
		}
		ctx.pushContainer(comp, "Column")
		if comp == "NavDestination" && len(args) > 0 && args[0].kind == pvFunc {
			ctx.invoke(args[0], depth)
		}
	case "pop":
		if len(ctx.stack) > 0 && ctx.stack[len(ctx.stack)-1].comp == comp {
			ctx.popContainer()
		}
	case "navDestination":
		if comp == "Navigation" {
			if ctx.navigation == nil || len(args) == 0 || args[0].kind != pvFunc || args[0].fn == nil {
				ctx.unsupported = "Navigation requires a destination builder"
				return
			}
			ctx.navigation.builder = args[0]
		}
	case "mode":
		if comp == "Navigation" && len(args) > 0 && (args[0].s == "NavigationMode.Split" || args[0].kind == pvInt && args[0].i == 2) {
			ctx.unsupported = "unsupported Navigation split mode"
		}
	case "title", "hideTitleBar":
		if len(ctx.stack) > 0 && len(args) > 0 {
			frame := &ctx.stack[len(ctx.stack)-1]
			if frame.comp == comp {
				if method == "title" {
					frame.node.Text = args[0].asString()
				} else {
					frame.hideNavTitle = args[0].truthy()
				}
			}
		}
	case "onReady", "onShown", "onHidden", "onBackPressed", "onDisAppear":
		if comp == "NavDestination" && ctx.destination != nil && len(args) > 0 && args[0].kind == pvFunc {
			switch method {
			case "onReady":
				ctx.navHooks.ready = args[0]
			case "onShown":
				ctx.navHooks.shown = args[0]
			case "onHidden":
				ctx.navHooks.hidden = args[0]
			case "onBackPressed":
				ctx.navHooks.back = args[0]
			case "onDisAppear":
				ctx.navHooks.disappear = args[0]
			}
		}
	}
}

func (rt *Runtime) visibleSurface() *arkPage {
	page := rt.activePage
	if page != nil && page.navigation != nil && page.navigation.active != nil {
		return page.navigation.active.surface
	}
	return page
}

func (rt *Runtime) navHook(dest *arkDestination, hook pandaVal, args ...pandaVal) (pandaVal, bool) {
	if hook.fn == nil {
		return pandaVal{}, false
	}
	page := rt.activePage
	rt.activatePage(dest.surface)
	defer rt.activatePage(page)
	ctx := &pandaExecCtx{rt: rt, trackViewWrites: true}
	result := ctx.invoke(hook, 0, args...)
	if ctx.unsupported != "" {
		rt.actionDiagnostic = ctx.unsupported
	}
	return result, ctx.viewDirty
}

func (rt *Runtime) hideDestination(dest *arkDestination) {
	if dest == nil || !dest.shown {
		return
	}
	dest.shown = false
	rt.cancelXComponentTouches(dest.surface)
	rt.navHook(dest, dest.hooks.hidden)
	dest.surface.closures, dest.surface.itemActions, dest.surface.viewControlActions, dest.surface.sliders = nil, nil, nil, nil
	for i := range dest.surface.children {
		dest.surface.children[i].paint = nil
	}
}

func (rt *Runtime) discardDestination(dest *arkDestination) {
	rt.hideDestination(dest)
	rt.navHook(dest, dest.hooks.disappear)
	rt.discardPage(dest.surface)
	dest.hooks = arkDestinationHooks{}
}

func (rt *Runtime) discardNavigation(nav *arkNavigation) {
	rt.hideDestination(nav.active)
	nav.active = nil
	rt.pruneDestinations(nav, pandaVal{})
}

func (rt *Runtime) pruneDestinations(nav *arkNavigation, paths pandaVal) {
	var liveIDs, removedIDs [arkNavStackLimit]int64
	live := liveIDs[:int(paths.props["length"].i)]
	for i := range live {
		live[i] = paths.props[strconv.Itoa(i)].i
	}
	removed := removedIDs[:0]
	for id := range nav.destinations {
		if !slices.Contains(live, id) {
			removed = append(removed, id)
		}
	}
	// Entries are appended in ID order, so release from top to bottom.
	slices.Sort(removed)
	for i := len(removed) - 1; i >= 0; i-- {
		id := removed[i]
		rt.discardDestination(nav.destinations[id])
		delete(nav.destinations, id)
	}
}

func (rt *Runtime) backNavigation(page *arkPage) bool {
	if page == nil || page.navigation == nil || page.navigation.top().i == 0 {
		return false
	}
	nav := page.navigation
	top := nav.top().i
	if dest := nav.active; dest != nil {
		result, _ := rt.navHook(dest, dest.hooks.back)
		if result.truthy() || rt.actionDiagnostic != "" || rt.pendingRoute != nil {
			return true
		}
	}
	// A back handler can itself remove the destination or push a replacement.
	if nav.top().i != top {
		return true
	}
	ctx := &pandaExecCtx{rt: rt}
	if dest := nav.active; dest != nil {
		rt.activatePage(dest.surface)
		defer rt.activatePage(page)
	}
	ctx.navStackCall("pop", nav.stack, nil, 0)
	rt.actionDiagnostic = ctx.unsupported
	return true
}

func (rt *Runtime) renderNavigation(page *arkPage) (result *pandaExecCtx, handled bool) {
	nav := page.navigation
	if nav == nil {
		return nil, false
	}
	// A lifecycle hook can mutate the stack during a render. Reconcile the
	// top before exposing new actions, with the same limit as outer routes.
	for transitions := 0; transitions < arkNavStackLimit; transitions++ {
		paths := nav.stack.members["paths"]
		top := nav.top()
		dest := nav.destinations[top.i]
		if nav.active != dest {
			rt.hideDestination(nav.active)
			nav.active = nil
		}
		rt.pruneDestinations(nav, paths)
		if nav.top().i != top.i {
			continue
		}
		if top.i == 0 {
			return nil, false
		}
		if nav.builder.fn == nil {
			rt.renderDiagnostic = "Navigation requires a destination builder"
			return nil, true
		}
		if page.built && !page.shown && !rt.backgrounded {
			page.shown = true
			rt.runPageHook(page, "onPageShow")
			if nav.top().i != top.i {
				continue
			}
		}
		if dest == nil {
			surface := rt.newPage(page.name, page.params)
			surface.boundView, surface.navParent = true, page
			surface.props = make(map[string]pandaVal)
			dest = &arkDestination{surface: surface}
			if nav.destinations == nil {
				nav.destinations = make(map[int64]*arkDestination)
			}
			nav.destinations[top.i] = dest
		}
		nav.active = dest
		result = rt.buildDestination(page, dest, nav.builder, top)
		if result == nil {
			return nil, true
		}
		if nav.top().i != top.i {
			continue
		}
		dirty := false
		if !dest.ready {
			dest.ready = true
			context := pandaVal{kind: pvObj, props: map[string]pandaVal{"pathInfo": top, "pathStack": nav.stack}}
			_, dirty = rt.navHook(dest, dest.hooks.ready, context)
		}
		if !dest.shown && !rt.backgrounded && rt.pendingRoute == nil && nav.top().i == top.i {
			dest.shown = true
			_, changed := rt.navHook(dest, dest.hooks.shown)
			dirty = dirty || changed
		}
		if nav.top().i != top.i {
			continue
		}
		// A lifecycle callback may initialize the destination's form state.
		if dirty && rt.actionDiagnostic == "" {
			result = rt.buildDestination(page, dest, nav.builder, top)
			if nav.top().i != top.i {
				continue
			}
		}
		return result, true
	}
	rt.renderDiagnostic = "NavPathStack transition limit"
	return nil, true
}

func (rt *Runtime) buildDestination(page *arkPage, dest *arkDestination, builder, top pandaVal) *pandaExecCtx {
	dest.surface.params = page.params
	rt.activatePage(dest.surface)
	defer rt.activatePage(page)
	ctx := rt.renderPandaSurface(dest.surface, dest, builder, top.props["name"], top.props["param"])
	if ctx != nil {
		dest.hooks = ctx.navHooks
	}
	return ctx
}
