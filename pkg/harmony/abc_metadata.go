package harmony

import "reflect"

// A reflect.Value holding a map is comparable and keeps the map alive. A raw
// address alone could be reused while metadata for an old class still exists.
type metadataKey struct {
	target      reflect.Value
	property    string
	hasProperty bool
	name        string
}

func (ctx *pandaExecCtx) metadata(method string, args []pandaVal) pandaVal {
	target := 1
	if method == "defineMetadata" {
		target = 2
	}
	if ctx.rt == nil || len(args) <= target || args[0].kind != pvStr {
		ctx.unsupported = "invalid Reflect." + method + " arguments"
		return pandaVal{}
	}
	key := metadataKey{name: args[0].s}
	if len(args) > target+1 && args[target+1].kind != pvUndef {
		if args[target+1].kind != pvStr {
			ctx.unsupported = "unsupported metadata property"
			return pandaVal{}
		}
		key.property, key.hasProperty = args[target+1].s, true
	}
	rt := ctx.rt
	obj := args[target]
	for i := 0; i < maxArkCallDepth; i++ {
		fields := obj.props
		if obj.kind == pvFunc {
			fields = obj.members
		}
		if fields == nil {
			ctx.unsupported = "invalid Reflect." + method + " target"
			return pandaVal{}
		}
		key.target = reflect.ValueOf(fields)
		value, found := rt.abcMetadata[key]
		switch method {
		case "defineMetadata":
			if rt.abcMetadata == nil {
				rt.abcMetadata = make(map[metadataKey]pandaVal)
			}
			rt.abcMetadata[key] = args[1]
			return pandaVal{}
		case "deleteMetadata":
			delete(rt.abcMetadata, key)
			return pandaBool(found)
		case "getMetadata", "hasMetadata":
			if !found && obj.kind == pvClass && obj.members["super"].kind == pvClass {
				obj = obj.members["super"]
				continue
			}
		}
		if method == "hasMetadata" || method == "hasOwnMetadata" {
			return pandaBool(found)
		}
		return value
	}
	ctx.unsupported = "metadata inheritance limit"
	return pandaVal{}
}

func (ctx *pandaExecCtx) storageProperty(method string, args []pandaVal) pandaVal {
	if ctx.rt == nil || len(args) < 2 || args[0].kind != pvStr {
		ctx.unsupported = "invalid " + method + " arguments"
		return pandaVal{}
	}
	rt := ctx.rt
	page := ""
	if method == "createLocalStorageLink" || method == "createLocalStorageProp" {
		page = rt.CurrentPage
		if rt.activePage != nil {
			page = rt.activePage.storageKey()
		}
	}
	store := rt.propertyStore(page)
	key := args[0].s
	link, ok := store[key]
	if !ok {
		link = pandaVal{kind: pvObj, s: "property", props: map[string]pandaVal{"__value": args[1]}}
		store[key] = link
	}
	link.props["__linked"] = pandaBool(true)
	if method == "createStorageProp" || method == "createLocalStorageProp" {
		return pandaVal{kind: pvObj, s: "property", props: map[string]pandaVal{"__source": link}}
	}
	return link
}

func (rt *Runtime) propertyStore(page string) map[string]pandaVal {
	if rt.abcStorage == nil {
		rt.abcStorage = map[string]map[string]pandaVal{}
	}
	store := rt.abcStorage[page]
	if store == nil {
		store = map[string]pandaVal{}
		rt.abcStorage[page] = store
	}
	return store
}

func readObservedProperty(link pandaVal) pandaVal {
	value := link.props["__value"]
	if source, ok := link.props["__source"]; ok && (value.kind == pvUndef || source.props["__version"].i != link.props["__version"].i) {
		return source.props["__value"]
	}
	return value
}

func (ctx *pandaExecCtx) writeStorageValue(link, value pandaVal) {
	if !ctx.persistValue(link, value) {
		return
	}
	link.props["__value"] = value
	ctx.viewDirty = ctx.viewDirty || ctx.trackViewWrites
	link.props["__version"] = pandaVal{kind: pvInt, i: link.props["__version"].i + 1}
	if source, ok := link.props["__source"]; ok {
		link.props["__version"] = source.props["__version"]
	}
}

func (ctx *pandaExecCtx) appStorage(method string, args []pandaVal) pandaVal {
	if ctx.rt == nil || len(args) == 0 || args[0].kind != pvStr {
		ctx.unsupported = "invalid AppStorage." + method + " arguments"
		return pandaVal{}
	}
	store := ctx.rt.propertyStore("")
	key := args[0].s
	link, ok := store[key]
	switch method {
	case "has":
		return pandaBool(ok)
	case "get":
		return link.props["__value"]
	case "set", "setOrCreate":
		if len(args) < 2 || args[1].kind == pvUndef || !ok && method == "set" {
			return pandaBool(false)
		}
		if !ok {
			link = pandaVal{kind: pvObj, s: "property", props: map[string]pandaVal{}}
			store[key] = link
		}
		prev := link.props["__value"]
		changed := !sameArkWatchValue(prev, args[1])
		ctx.writeStorageValue(link, args[1])
		if changed {
			ctx.notifyPropertyWatches(link, nil, key, 0)
		}
		if method == "set" {
			return pandaBool(true)
		}
	case "delete":
		if link.props["__linked"].truthy() || link.props["__persistent"].kind == pvStr {
			return pandaBool(false)
		}
		delete(store, key)
		return pandaBool(ok)
	default:
		ctx.unsupported = "unsupported AppStorage." + method
	}
	return pandaVal{}
}
