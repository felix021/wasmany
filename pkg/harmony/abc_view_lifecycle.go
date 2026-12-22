package harmony

import "strings"

func (ctx *pandaExecCtx) subscriberID(props map[string]pandaVal) pandaVal {
	id := props["__subscriberId"]
	if id.kind != pvUndef || ctx.rt == nil || props == nil {
		return id
	}
	rt := ctx.rt
	rt.nextSubscriber++
	id = pandaVal{kind: pvInt, i: rt.nextSubscriber}
	props["__subscriberId"] = id
	if rt.abcSubscribers == nil {
		rt.abcSubscribers = make(map[int64]bool)
	}
	rt.abcSubscribers[id.i] = true
	return id
}

func (ctx *pandaExecCtx) releaseSubscriber(props map[string]pandaVal) {
	if ctx.rt == nil {
		return
	}
	id := props["__subscriberId"]
	if id.kind == pvInt {
		delete(ctx.rt.abcSubscribers, id.i)
	}
	releaseOwnerObjectObservers(ctx.rt, props)
	owner := pandaVal{props: props}.identity()
	if owner == 0 || ctx.rt.ime.listeners == nil {
		return
	}
	for event, callbacks := range ctx.rt.ime.listeners {
		keep := callbacks[:0]
		for _, fn := range callbacks {
			if (pandaVal{props: fn.props}).identity() != owner {
				keep = append(keep, fn)
			}
		}
		clear(callbacks[len(keep):])
		if len(keep) == 0 {
			delete(ctx.rt.ime.listeners, event)
		} else {
			ctx.rt.ime.listeners[event] = keep
		}
	}
}

func viewFrameworkMethod(name string) bool {
	switch name {
	case "getUIContext", "observeComponentCreation2", "observeComponentCreation", "ifElseBranchUpdateFunction",
		"forEachUpdateFunction", "createLocalStorageLink", "createLocalStorageProp", "createStorageLink", "createStorageProp",
		"declareWatch", "notifyPropertyHasChangedPU", "id__", "finalizeConstruction", "aboutToBeDeletedInternal":
		return true
	}
	return false
}

// Component fields and generated property wrappers belong to their own
// instances. Only root props may publish state to the page's snapshot.
func (ctx *pandaExecCtx) publishPageState(props map[string]pandaVal, key string, value pandaVal) {
	if ctx.rt == nil || ctx.rt.State == nil || ctx.constructor != nil || ctx.moduleDepth != 0 || strings.HasPrefix(key, "__") {
		return
	}
	page := ctx.rt.activePage
	owner := pandaVal{props: props}.identity()
	for page != nil && page.navParent != nil && owner != (pandaVal{props: page.props}).identity() {
		page = page.navParent
	}
	if page != nil && page.props != nil && owner != (pandaVal{props: page.props}).identity() {
		return
	}
	state := ctx.rt.State
	if page != nil {
		state = page.state
	}
	state[key] = value.asString()
}
