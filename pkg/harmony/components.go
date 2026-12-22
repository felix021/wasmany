package harmony

import (
	"maps"
	"strconv"
	"strings"
)

func (v pandaVal) typeName() string {
	switch v.kind {
	case pvUndef:
		return "undefined"
	case pvBool:
		return "boolean"
	case pvInt, pvFloat:
		return "number"
	case pvBigInt:
		return "bigint"
	case pvStr:
		return "string"
	case pvNative, pvBuiltin, pvFunc, pvBind, pvComponent, pvClass:
		return "function"
	default:
		return "object"
	}
}

func (ctx *pandaExecCtx) construct(constructor pandaVal, args []pandaVal, depth int) pandaVal {
	if constructor.kind == pvFunc && constructor.fn != nil {
		constructor.props = constructor.members
		return ctx.newClassInstance(constructor, args, depth)
	}
	if constructor.kind == pvClass {
		if ctx.building && extendsView(constructor) {
			render := constructor.props["prototype"].props["initialRender"]
			if render.kind == pvFunc && render.fn != nil {
				component := pandaVal{kind: pvComponent, s: constructor.s, fn: render.fn, env: render.env}
				return ctx.constructComponent(component, constructor, args, depth)
			}
		}
		return ctx.newClassInstance(constructor, args, depth)
	}
	if constructor.kind == pvArkComp {
		switch constructor.s {
		case "Error", "TypeError", "RangeError", "ReferenceError", "SyntaxError":
			var message string
			if len(args) > 0 {
				message = args[0].asString()
			}
			return pandaVal{kind: pvObj, s: "error", props: map[string]pandaVal{"name": {kind: pvStr, s: constructor.s}, "message": {kind: pvStr, s: message}}}
		case "ArrayBuffer", "Uint8Array":
			return ctx.newByteBuffer(constructor.s, args)
		case "DataView":
			return ctx.constructDataView(args)
		case "XComponentController":
			if len(args) == 0 {
				return pandaVal{kind: pvObj, s: constructor.s, props: make(map[string]pandaVal), members: make(map[string]pandaVal)}
			}
		case "NavPathStack":
			if len(args) == 0 {
				return newArkNavStack()
			}
		case "Scroller":
			if len(args) == 0 {
				return pandaVal{kind: pvObj, s: "Scroller", props: map[string]pandaVal{}}
			}
		case "Array", "List", "ArrayList":
			if len(args) == 0 {
				v := emptyArray()
				if constructor.s != "Array" {
					v.s = constructor.s
				}
				return ctx.trackNapiReference(v)
			}
		case "Promise":
			if len(args) > 0 && args[0].kind == pvFunc {
				promise := newPromise()
				ctx.invoke(args[0], depth, pandaVal{kind: pvBuiltin, s: "resolvePromise", props: promise.props}, pandaVal{kind: pvBuiltin, s: "rejectPromise", props: promise.props})
				return promise
			}
		case "Set":
			if len(args) == 0 || args[0].kind == pvNull || args[0].kind == pvUndef || args[0].s == "array" && args[0].kind == pvObj {
				set := pandaVal{kind: pvObj, s: "Set", props: map[string]pandaVal{"size": {kind: pvInt}}, members: map[string]pandaVal{}}
				if len(args) > 0 && args[0].kind == pvObj {
					n := args[0].props["length"].i
					if n < 0 || n > 8192 {
						ctx.unsupported = "invalid Set input length"
						return pandaVal{}
					}
					for i := int64(0); i < n && ctx.unsupported == ""; i++ {
						ctx.collectionCall(set, "add", []pandaVal{args[0].props[strconv.FormatInt(i, 10)]})
					}
				}
				return set
			}
		case "Map", "HashMap":
			if len(args) == 0 {
				field := "size"
				if constructor.s == "HashMap" {
					field = "length"
				}
				return pandaVal{kind: pvObj, s: constructor.s, props: map[string]pandaVal{field: {kind: pvInt}}}
			}
		case "ObservedPropertySimplePU", "ObservedPropertyObjectPU",
			"SynchedPropertySimpleOneWayPU", "SynchedPropertyObjectOneWayPU",
			"SynchedPropertySimpleTwoWayPU", "SynchedPropertyObjectTwoWayPU",
			"SynchedPropertyNesedObjectPU", "SynchedPropertyNestedObjectPU":
			if len(args) >= 1 {
				return newObservedPropertyWrapper(ctx.rt, constructor.s, args)
			}
		case "PanGestureOptions":
			fields := make(map[string]pandaVal)
			if len(args) == 0 || len(args) == 1 && args[0].kind == pvUndef {
				return pandaVal{kind: pvObj, s: constructor.s, props: fields}
			}
			if len(args) == 1 && args[0].kind == pvObj {
				maps.Copy(fields, args[0].props)
				return pandaVal{kind: pvObj, s: constructor.s, props: fields}
			}
		}
	}
	if constructor.kind != pvComponent || constructor.fn == nil {
		ctx.unsupported = "unsupported constructor " + constructor.s
		return pandaVal{}
	}
	return ctx.constructComponent(constructor, constructor.members["class"], args, depth)
}

func (ctx *pandaExecCtx) constructComponent(constructor, cls pandaVal, args []pandaVal, depth int) pandaVal {
	key := arkChildKey{render: constructor.fn, name: constructor.s, owner: ctx.viewOwner, branch: ctx.branchScope}
	var item pandaVal
	if scope := ctx.repeatItem; scope != nil {
		key.item = scope.path()
		item = scope.value
	}
	if ctx.constructSite.method != nil {
		key.site = ctx.constructSite
		if ctx.childOccurrences == nil {
			ctx.childOccurrences = make(map[arkChildKey]int)
		}
		ordinal := ctx.childOccurrences[key]
		ctx.childOccurrences[key] = ordinal + 1
		key.position = ordinal
	} else if scope := ctx.repeatItem; scope != nil {
		key.position = scope.nextChild
		scope.nextChild++
	} else {
		key.element, key.position = ctx.elements, len(ctx.children)
	}
	var params pandaVal
	if len(args) >= 2 {
		params = args[1]
	}
	if ctx.previousIndex == nil && len(ctx.previous) > 0 {
		ctx.previousIndex = make(map[arkChildKey]int, len(ctx.previous))
		for i, previous := range ctx.previous {
			ctx.previousIndex[previous.key] = i
		}
	}
	if pos, ok := ctx.previousIndex[key]; ok {
		if ctx.reusedChildren == nil {
			ctx.reusedChildren = make(map[int]bool)
		}
		ctx.reusedChildren[pos] = true
		previous := ctx.previous[pos]
		previous.item = item
		previous.retained, previous.mounted = true, false
		if len(args) >= 2 && !sameComponentParams(previous.params, params) {
			ctx.componentMethod(previous.component, "updateStateVars", depth, params)
			previous.params = rememberComponentParams(params)
		}
		ctx.children = append(ctx.children, previous)
		component := previous.component
		component.reused = true
		return component
	}
	child := constructor
	child.props = map[string]pandaVal{}
	if cls.kind == pvClass {
		child.members = cls.members
		copyPrototype(child.props, cls)
		ctx.callConstructor(cls, child.props, args, depth)
	} else {
		copyPrototype(child.props, constructor)
	}
	ctx.children = append(ctx.children, arkChild{key: key, component: child, item: item, params: rememberComponentParams(params)})
	if cls.kind == pvClass {
		return child
	}
	render := child.fn
	if render.module != nil && render.classIndex >= 0 && render.classIndex < len(render.module.Classes) {
		methods := render.module.Classes[render.classIndex].Methods
		for i := range methods {
			m := &methods[i]
			if m.Name != child.s && !strings.HasSuffix(m.Name, "#"+child.s) {
				continue
			}
			prev := ctx.constructor
			ctx.constructor = m
			ctx.invoke(pandaVal{kind: pvFunc, fn: m, props: child.props, env: child.env}, depth, args...)
			ctx.constructor = prev
			return child
		}
	}
	if len(args) >= 2 {
		for k, v := range args[1].props {
			child.props[k] = v
		}
	}
	return child
}

type arkConstructSite struct {
	method *PandaMethod
	pc     int
}

type arkChildKey struct {
	render             *PandaMethod
	site               arkConstructSite
	name, item, branch string
	owner              int64
	element, position  int
}

type arkChild struct {
	key       arkChildKey
	component pandaVal
	item      pandaVal // keeps a default-key object live while its component is retained
	params    pandaVal
	paint     *arkViewPaint
	retained  bool // reused from the preceding materialized tree
	mounted   bool
}

// Generated parameter records are recreated on each declarative build. A
// scalar-only snapshot lets pure replays skip updateStateVars, while objects
// and callbacks still flow through because their observable data may change.
func sameComponentParams(previous, current pandaVal) bool {
	if previous.kind != current.kind {
		return false
	}
	if current.kind == pvObj {
		return previous.props != nil && maps.EqualFunc(previous.props, current.props, sameComponentScalar)
	}
	return sameComponentScalar(previous, current)
}

func sameComponentScalar(a, b pandaVal) bool {
	return a.kind == b.kind && a.kind <= pvStr && a.s == b.s && a.i == b.i
}

func rememberComponentParams(value pandaVal) pandaVal {
	if value.kind == pvObj {
		for _, item := range value.props {
			if item.kind > pvStr {
				return pandaVal{}
			}
		}
		return pandaVal{kind: pvObj, props: maps.Clone(value.props)}
	}
	if value.kind <= pvStr {
		return value
	}
	return pandaVal{}
}

func componentMethod(render *PandaMethod, name string) *PandaMethod {
	if render == nil || render.module == nil || render.classIndex < 0 || render.classIndex >= len(render.module.Classes) {
		return nil
	}
	methods := render.module.Classes[render.classIndex].Methods
	for i := range methods {
		m := &methods[i]
		if m.Name == name || strings.HasSuffix(m.Name, "#"+name) {
			return m
		}
	}
	return nil
}

func (ctx *pandaExecCtx) componentMethod(child pandaVal, name string, depth int, args ...pandaVal) {
	if ctx.unsupported != "" {
		return
	}
	hook := child.props[name]
	if hook.kind != pvFunc && !extendsView(child) {
		hook = pandaVal{kind: pvFunc, fn: componentMethod(child.fn, name), props: child.props, env: child.env}
	}
	if hook.fn != nil {
		ctx.invoke(hook, depth, args...)
		if ctx.unsupported != "" && !strings.HasPrefix(ctx.unsupported, name+" ") {
			ctx.unsupported = name + ": " + ctx.unsupported
		}
	}
}

func (ctx *pandaExecCtx) disappearPreviousChildren() {
	for i, child := range ctx.previous {
		if !ctx.reusedChildren[i] {
			ctx.disposeComponent(child.component, true)
		}
	}
}

func (ctx *pandaExecCtx) markComponentMounted(child pandaVal) int {
	id := child.identity()
	for i := len(ctx.children) - 1; i >= 0; i-- {
		if ctx.children[i].component.identity() == id {
			ctx.children[i].mounted = true
			return i
		}
	}
	return -1
}

func (ctx *pandaExecCtx) discardFailedChildren() {
	for _, child := range ctx.children {
		if !child.retained {
			ctx.disposeComponent(child.component, child.mounted)
		}
	}
}

func (ctx *pandaExecCtx) collectMountedChildren() {
	mounted := ctx.children[:0]
	for _, child := range ctx.children {
		if child.mounted {
			mounted = append(mounted, child)
		} else {
			ctx.disposeComponent(child.component, child.retained)
		}
	}
	clear(ctx.children[len(mounted):])
	ctx.children = mounted
}

func (ctx *pandaExecCtx) disposeComponent(child pandaVal, mounted bool) {
	prior := ctx.unsupported
	ctx.unsupported = ""
	if mounted {
		ctx.componentMethod(child, "aboutToDisappear", 0)
	}
	disappear := ctx.unsupported
	ctx.unsupported = ""
	ctx.componentMethod(child, "aboutToBeDeleted", 0)
	ctx.releaseSubscriber(child.props)
	if prior != "" {
		ctx.unsupported = prior
	} else if disappear != "" {
		ctx.unsupported = disappear
	}
}
