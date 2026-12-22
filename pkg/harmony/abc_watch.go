package harmony

import "strings"

const maxArkWatchDepth = 16

type arkWatchEntry struct {
	propName string
	handler  pandaVal
	method   string
}

type arkObjectObserver struct {
	prop  pandaVal
	owner pandaVal
	key   string
}

func newObservedPropertyWrapper(rt *Runtime, kind string, args []pandaVal) pandaVal {
	var val, owner, key pandaVal
	if len(args) > 0 {
		val = args[0]
	}
	if len(args) > 1 {
		owner = args[1]
	}
	if len(args) > 2 {
		key = args[2]
	}
	props := map[string]pandaVal{
		"__value":    val,
		"__propKind": {kind: pvStr, s: kind},
	}
	if key.kind == pvStr && key.s != "" {
		props["__key"] = key
	}
	if owner.kind == pvObj && owner.props != nil {
		props["__owner"] = owner
	}
	prop := pandaVal{kind: pvObj, s: "property", props: props}
	if isObjectObservedPropertyKind(kind) {
		bindObjectObserver(rt, prop, val)
	}
	return prop
}

func isObjectObservedPropertyKind(kind string) bool {
	switch kind {
	case "ObservedPropertyObjectPU",
		"SynchedPropertyObjectOneWayPU",
		"SynchedPropertyObjectTwoWayPU",
		"SynchedPropertyNesedObjectPU",
		"SynchedPropertyNestedObjectPU":
		return true
	}
	return false
}

func bindObjectObserver(rt *Runtime, prop, target pandaVal) {
	if rt == nil || prop.props == nil {
		return
	}
	unbindObjectObserver(rt, prop)
	if target.kind != pvObj || target.props == nil {
		return
	}
	id := target.identity()
	if id == 0 {
		return
	}
	if rt.abcObjectLinks == nil {
		rt.abcObjectLinks = make(map[uintptr][]arkObjectObserver)
	}
	prop.props["__observedTarget"] = pandaVal{kind: pvInt, i: int64(id)}
	owner := prop.props["__owner"]
	key := prop.props["__key"].s
	rt.abcObjectLinks[id] = append(rt.abcObjectLinks[id], arkObjectObserver{
		prop:  prop,
		owner: owner,
		key:   key,
	})
}

func unbindObjectObserver(rt *Runtime, prop pandaVal) {
	if rt == nil || prop.props == nil || len(rt.abcObjectLinks) == 0 {
		return
	}
	prev, ok := prop.props["__observedTarget"]
	if !ok || prev.kind != pvInt || prev.i == 0 {
		return
	}
	id := uintptr(prev.i)
	delete(prop.props, "__observedTarget")
	list := rt.abcObjectLinks[id]
	if len(list) == 0 {
		return
	}
	propID := prop.identity()
	keep := list[:0]
	for _, item := range list {
		if item.prop.identity() != propID {
			keep = append(keep, item)
		}
	}
	if len(keep) == 0 {
		delete(rt.abcObjectLinks, id)
	} else {
		rt.abcObjectLinks[id] = keep
	}
}

func releaseOwnerObjectObservers(rt *Runtime, ownerProps map[string]pandaVal) {
	if rt == nil || ownerProps == nil {
		return
	}
	ownerID := (pandaVal{props: ownerProps}).identity()
	if ownerID == 0 {
		return
	}
	delete(rt.abcWatches, ownerID)
	for targetID, list := range rt.abcObjectLinks {
		keep := list[:0]
		for _, item := range list {
			if item.owner.identity() != ownerID {
				keep = append(keep, item)
			}
		}
		if len(keep) == 0 {
			delete(rt.abcObjectLinks, targetID)
		} else {
			rt.abcObjectLinks[targetID] = keep
		}
	}
}

// declareWatch registers an ArkTS @Watch callback on a ViewPU instance or property wrapper.
func (ctx *pandaExecCtx) declareWatch(ownerProps map[string]pandaVal, args []pandaVal) pandaVal {
	if ctx.rt == nil || len(args) < 2 {
		return pandaVal{}
	}
	propArg := args[0]
	cbArg := args[1]
	var propName string
	switch {
	case propArg.kind == pvObj && propArg.s == "property":
		propName = propArg.props["__key"].s
		if o := propArg.props["__owner"]; o.kind == pvObj && o.props != nil {
			ownerProps = o.props
		}
	case propArg.kind == pvStr:
		propName = strings.TrimPrefix(propArg.s, "__")
	}
	if propName == "" || ownerProps == nil {
		return pandaVal{}
	}
	var entry arkWatchEntry
	entry.propName = propName
	switch cbArg.kind {
	case pvStr:
		if cbArg.s == "" {
			return pandaVal{}
		}
		entry.method = cbArg.s
	case pvFunc:
		if cbArg.fn == nil {
			return pandaVal{}
		}
		entry.handler = cbArg
	default:
		return pandaVal{}
	}
	ownerID := (pandaVal{props: ownerProps}).identity()
	if ownerID == 0 {
		return pandaVal{}
	}
	if ctx.rt.abcWatches == nil {
		ctx.rt.abcWatches = make(map[uintptr][]arkWatchEntry)
	}
	for _, existing := range ctx.rt.abcWatches[ownerID] {
		if existing.propName == entry.propName && existing.method == entry.method && existing.handler.fn == entry.handler.fn {
			return pandaVal{}
		}
	}
	ctx.rt.abcWatches[ownerID] = append(ctx.rt.abcWatches[ownerID], entry)
	return pandaVal{}
}

func (ctx *pandaExecCtx) propertyWrapperCall(recv pandaVal, meth string, args []pandaVal, depth int) pandaVal {
	switch meth {
	case "", "get", "getUnmonitored":
		return readObservedProperty(recv)
	case "set", "reset", "setObject":
		if len(args) == 0 {
			return pandaVal{kind: pvUndef}
		}
		next := args[0]
		prev := readObservedProperty(recv)
		changed := !sameArkWatchValue(prev, next)
		ctx.writeStorageValue(recv, next)
		kind := recv.props["__propKind"].s
		if isObjectObservedPropertyKind(kind) || meth == "setObject" {
			bindObjectObserver(ctx.rt, recv, next)
		}
		key := recv.props["__key"].s
		owner := recv.props["__owner"]
		ownerProps := ctx.thisProps
		if owner.kind == pvObj && owner.props != nil {
			ownerProps = owner.props
		}
		if key != "" {
			ctx.publishPageState(ownerProps, key, next)
		}
		if changed {
			ctx.notifyPropertyWatches(recv, ownerProps, key, depth)
		}
		return pandaVal{kind: pvUndef}
	case "declareWatch":
		if len(args) >= 1 {
			ownerProps := ctx.thisProps
			if o := recv.props["__owner"]; o.kind == pvObj && o.props != nil {
				ownerProps = o.props
			}
			ctx.declareWatch(ownerProps, []pandaVal{recv, args[0]})
		}
		return pandaVal{kind: pvUndef}
	case "aboutToBeDeleted":
		unbindObjectObserver(ctx.rt, recv)
		return pandaVal{kind: pvUndef}
	case "info":
		return recv.props["__key"]
	}
	return pandaVal{kind: pvUndef}
}

func sameArkWatchValue(a, b pandaVal) bool {
	if a.kind != b.kind {
		if (a.kind == pvInt || a.kind == pvFloat) && (b.kind == pvInt || b.kind == pvFloat) {
			na, _ := a.asNumber()
			nb, _ := b.asNumber()
			return na == nb
		}
		return false
	}
	switch a.kind {
	case pvUndef, pvNull:
		return true
	case pvBool, pvInt:
		return a.i == b.i
	case pvFloat:
		na, _ := a.asNumber()
		nb, _ := b.asNumber()
		return na == nb
	case pvStr:
		return a.s == b.s
	default:
		idA, idB := a.identity(), b.identity()
		return idA != 0 && idA == idB
	}
}

func (ctx *pandaExecCtx) notifyPropertyWatches(prop pandaVal, ownerProps map[string]pandaVal, propName string, depth int) {
	if ctx.rt == nil || ctx.unsupported != "" {
		return
	}
	if ownerProps != nil && propName != "" {
		ctx.fireOwnerWatch(ownerProps, propName, depth)
	}
	// If prop is a shared AppStorage / LocalStorage link, also notify any ViewPU instances holding this link!
	if prop.kind == pvObj && prop.s == "property" && len(ctx.rt.abcWatches) > 0 {
		propID := prop.identity()
		if propID != 0 {
			ctx.notifyLinkedStorageWatches(propID, ownerProps, depth)
		}
	}
}

func (ctx *pandaExecCtx) notifyLinkedStorageWatches(propID uintptr, skipOwner map[string]pandaVal, depth int) {
	rt := ctx.rt
	if rt == nil {
		return
	}
	skipID := (pandaVal{props: skipOwner}).identity()
	checkProps := func(viewProps map[string]pandaVal) {
		if viewProps == nil {
			return
		}
		vid := (pandaVal{props: viewProps}).identity()
		if vid == 0 || vid == skipID || len(rt.abcWatches[vid]) == 0 {
			return
		}
		for k, v := range viewProps {
			if v.kind != pvObj || v.s != "property" {
				continue
			}
			src := v.props["__source"]
			if v.identity() == propID || (src.kind == pvObj && src.identity() == propID) {
				name := strings.TrimPrefix(k, "__")
				if keyProp := v.props["__key"]; keyProp.kind == pvStr && keyProp.s != "" {
					name = keyProp.s
				}
				ctx.fireOwnerWatch(viewProps, name, depth)
			}
		}
	}
	if rt.activePage != nil {
		checkProps(rt.activePage.props)
		for _, ch := range rt.activePage.children {
			checkProps(ch.component.props)
		}
	}
}

func (ctx *pandaExecCtx) fireOwnerWatch(ownerProps map[string]pandaVal, propName string, depth int) {
	if ctx.rt == nil || ownerProps == nil || propName == "" || ctx.unsupported != "" {
		return
	}
	ownerID := (pandaVal{props: ownerProps}).identity()
	entries := ctx.rt.abcWatches[ownerID]
	if len(entries) == 0 {
		return
	}
	if ctx.watchDepth >= maxArkWatchDepth {
		ctx.unsupported = "@Watch recursion limit"
		return
	}
	ctx.watchDepth++
	defer func() { ctx.watchDepth-- }()
	if ctx.rt != nil {
		ctx.rt.invalidateArkSnapshot()
	}
	ctx.viewDirty = true

	snapshot := append([]arkWatchEntry(nil), entries...)
	arg := pandaVal{kind: pvStr, s: propName}
	for _, entry := range snapshot {
		if entry.propName != propName || ctx.unsupported != "" {
			continue
		}
		fn := entry.handler
		if fn.fn == nil && entry.method != "" {
			fn = resolveOwnerMethod(ctx.rt, ownerProps, entry.method)
		}
		if fn.fn == nil {
			continue
		}
		fn.props = ownerProps
		prevProps := ctx.thisProps
		ctx.thisProps = ownerProps
		ctx.invoke(fn, depth+1, arg)
		ctx.thisProps = prevProps
	}
}

func resolveOwnerMethod(rt *Runtime, ownerProps map[string]pandaVal, methodName string) pandaVal {
	if fn := ownerProps[methodName]; fn.kind == pvFunc && fn.fn != nil {
		return fn
	}
	if rt != nil && rt.activePage != nil {
		if (pandaVal{props: rt.activePage.props}).identity() == (pandaVal{props: ownerProps}).identity() && rt.activePage.method != nil {
			if m := componentMethod(rt.activePage.method, methodName); m != nil {
				return pandaVal{kind: pvFunc, fn: m, props: ownerProps, env: rt.activePage.env}
			}
		}
		for _, ch := range rt.activePage.children {
			if (pandaVal{props: ch.component.props}).identity() == (pandaVal{props: ownerProps}).identity() {
				if m := componentMethod(ch.component.fn, methodName); m != nil {
					return pandaVal{kind: pvFunc, fn: m, props: ownerProps, env: ch.component.env}
				}
			}
		}
	}
	return pandaVal{}
}

func (ctx *pandaExecCtx) notifyObservedObjectMutated(target pandaVal, field string, depth int) {
	if ctx.rt == nil || len(ctx.rt.abcObjectLinks) == 0 || strings.HasPrefix(field, "__") {
		return
	}
	id := target.identity()
	if id == 0 {
		return
	}
	observers := ctx.rt.abcObjectLinks[id]
	if len(observers) == 0 {
		return
	}
	ctx.viewDirty = true
	ctx.rt.invalidateArkSnapshot()
	snapshot := append([]arkObjectObserver(nil), observers...)
	for _, obs := range snapshot {
		if obs.prop.props != nil {
			obs.prop.props["__version"] = pandaVal{kind: pvInt, i: obs.prop.props["__version"].i + 1}
		}
		if obs.owner.props != nil && obs.key != "" {
			ctx.fireOwnerWatch(obs.owner.props, obs.key, depth)
		}
	}
}
