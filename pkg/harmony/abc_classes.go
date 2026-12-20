package harmony

import "encoding/binary"

// A class literal contains name, method and parameter-count triples followed
// by the number of instance methods. The remaining methods are static.
func (pf *PandaFile) defineClass(ctor, off uint32, env *lexicalEnv, base pandaVal) (pandaVal, bool) {
	fn := pf.findMethodByOffset(ctor)
	if fn == nil || off == 0 || uint64(off)+9 > uint64(len(pf.RawData)) {
		return pandaVal{}, false
	}
	b := pf.RawData[off:]
	u32 := binary.LittleEndian.Uint32
	count := u32(b)
	if count < 2 || (count-2)%6 != 0 || count > 16384 {
		return pandaVal{}, false
	}
	n := int((count - 2) / 6)
	b = b[4:]
	if len(b) < n*13+5 || b[n*13] != 2 {
		return pandaVal{}, false
	}
	instance := int(u32(b[n*13+1:]))
	if instance > n {
		return pandaVal{}, false
	}
	proto := pandaVal{kind: pvObj, props: map[string]pandaVal{}}
	cls := pandaVal{kind: pvClass, fn: fn, env: env, s: fn.Name, props: map[string]pandaVal{"prototype": proto}}
	if base.kind == pvClass || base.kind == pvArkComp && base.s == "ViewPU" {
		cls.members = map[string]pandaVal{"super": base}
	}
	if base.kind == pvClass {
		for key, m := range base.props["prototype"].props {
			proto.props[key] = m
		}
	}
	for i := 0; i < n; i++ {
		if b[0] != 5 || b[5] != 6 || b[10] != 9 {
			return pandaVal{}, false
		}
		key := pf.moduleName(b[1:])
		method := pf.findMethodByOffset(u32(b[6:]))
		if key == "" || method == nil {
			return pandaVal{}, false
		}
		target := cls.props
		if i < instance {
			target = proto.props
		}
		target[key] = pandaVal{kind: pvFunc, s: "method", fn: method, env: env, props: target, members: map[string]pandaVal{}}
		b = b[13:]
	}
	return cls, true
}

func extendsView(value pandaVal) bool {
	for i := 0; i < maxArkCallDepth; i++ {
		base := value.members["super"]
		if base.kind == pvArkComp {
			return base.s == "ViewPU"
		}
		if base.kind != pvClass {
			break
		}
		value = base
	}
	return false
}

func (ctx *pandaExecCtx) newClassInstance(cls pandaVal, args []pandaVal, depth int) pandaVal {
	obj := pandaVal{kind: pvObj, fn: cls.fn, members: cls.members, props: map[string]pandaVal{}}
	copyPrototype(obj.props, cls)
	result := ctx.callConstructor(cls, obj.props, args, depth)
	if result.kind == pvObj && result.s != "this" {
		return result
	}
	return obj
}

func copyPrototype(props map[string]pandaVal, cls pandaVal) {
	for key, m := range cls.props["prototype"].props {
		if m.kind == pvFunc {
			m.props = props
		}
		props[key] = m
	}
}

func (ctx *pandaExecCtx) callConstructor(cls pandaVal, props map[string]pandaVal, args []pandaVal, depth int) pandaVal {
	previous, base := ctx.constructor, ctx.superClass
	ctx.constructor, ctx.superClass = cls.fn, cls.members["super"]
	cls.props, cls.s = props, "method"
	result := ctx.invoke(cls, depth, args...)
	ctx.constructor, ctx.superClass = previous, base
	return result
}

// Method decorators receive a copy of the descriptor and can replace the
// method before Object.defineProperty writes it back to the prototype.
func (ctx *pandaExecCtx) objectProperty(method string, args []pandaVal) pandaVal {
	if len(args) < 2 || args[1].kind != pvStr {
		ctx.unsupported = "invalid Object." + method + " arguments"
		return pandaVal{}
	}
	target, key := args[0], args[1].s
	props := target.props
	if target.kind == pvFunc {
		props = target.members
	}
	if props == nil {
		ctx.unsupported = "missing Object." + method + " target"
		return pandaVal{}
	}
	if method == "getOwnPropertyDescriptor" {
		value, ok := props[key]
		if !ok {
			return pandaVal{}
		}
		if value.kind == pvAccessor {
			return pandaVal{kind: pvObj, props: map[string]pandaVal{"get": value.props["get"], "set": value.props["set"], "configurable": pandaBool(true), "enumerable": pandaBool(false)}}
		}
		return pandaVal{kind: pvObj, props: map[string]pandaVal{"value": value, "configurable": pandaBool(true), "writable": pandaBool(true), "enumerable": pandaBool(value.kind != pvFunc)}}
	}
	if len(args) == 3 {
		desc := args[2].props
		if (desc["get"].kind == pvFunc || desc["set"].kind == pvFunc) && defineAccessor(target, key, desc["get"], desc["set"]) {
			return target
		}
		if value, ok := args[2].props["value"]; ok {
			props[key] = value
			return target
		}
	}
	ctx.unsupported = "unsupported property descriptor"
	return pandaVal{}
}

// Ark emits separate definitions for each half of an accessor pair.
func defineAccessor(target pandaVal, key string, get, set pandaVal) bool {
	if target.props == nil || get.kind != pvUndef && get.kind != pvFunc || set.kind != pvUndef && set.kind != pvFunc {
		return false
	}
	old := target.props[key]
	if old.kind == pvAccessor {
		if get.kind == pvUndef {
			get = old.props["get"]
		}
		if set.kind == pvUndef {
			set = old.props["set"]
		}
	}
	target.props[key] = pandaVal{kind: pvAccessor, props: map[string]pandaVal{"get": get, "set": set}}
	return true
}

func (ctx *pandaExecCtx) readProperty(receiver, value pandaVal, depth int) pandaVal {
	if value.kind != pvAccessor {
		return value
	}
	get := value.props["get"]
	if get.kind == pvUndef {
		return pandaVal{}
	}
	get.props = receiver.props
	return ctx.invoke(get, depth)
}

func (ctx *pandaExecCtx) setAccessor(receiver pandaVal, key string, value pandaVal, depth int) bool {
	desc := receiver.props[key]
	if desc.kind != pvAccessor {
		return false
	}
	set := desc.props["set"]
	if set.kind == pvUndef {
		ctx.unsupported = "write to read-only property " + key
		return true
	}
	set.props = receiver.props
	ctx.invoke(set, depth, value)
	return true
}
