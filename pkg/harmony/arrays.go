package harmony

import (
	"math"
	"reflect"
	"strconv"
)

func emptyArray() pandaVal {
	return pandaVal{kind: pvObj, s: "array", props: map[string]pandaVal{"length": {kind: pvInt}}}
}

func (v pandaVal) storeIndex(index int, value pandaVal) bool {
	if v.isTypedArray() {
		return v.storeTypedElement(index, value)
	}
	if v.kind != pvObj || v.props == nil || index < 0 {
		return false
	}
	v.props[strconv.Itoa(index)] = value
	if v.s == "array" && int64(index) >= v.props["length"].i {
		v.props["length"] = pandaVal{kind: pvInt, i: int64(index) + 1}
	}
	return true
}

func (ctx *pandaExecCtx) renderEach(args []pandaVal, depth int) {
	if len(args) < 3 || args[2].kind != pvFunc {
		ctx.unsupported = "ForEach item builder"
		return
	}
	items := args[1]
	// Some compiled properties resolve to their getter method.
	if items.kind == pvFunc {
		items = ctx.invoke(items, depth)
		if ctx.unsupported != "" {
			ctx.unsupported = "ForEach data source: " + ctx.unsupported
			return
		}
	}
	length := items.props["length"]
	if items.kind != pvObj || items.s != "array" || length.kind != pvInt || length.i < 0 || length.i > 8192 {
		ctx.unsupported = "ForEach requires an array within the execution limit"
		return
	}
	var key pandaVal
	if len(args) > 3 {
		key = args[3]
	}
	ctx.renderItems(ctx.repeatGroup(), int(length.i), args[2], key, false, func(i int) pandaVal {
		return items.props[strconv.Itoa(i)]
	}, depth)
}

// The property map is shared by copies of the same object. Functions
// share a receiver but have distinct own-property maps.
func (v pandaVal) identity() uintptr {
	fields := v.props
	if v.kind == pvFunc {
		fields = v.members
	}
	return reflect.ValueOf(fields).Pointer()
}

func (ctx *pandaExecCtx) collectionCall(obj pandaVal, method string, args []pandaVal) pandaVal {
	if ctx.trackViewWrites {
		switch method {
		case "add", "push", "pop", "splice", "clear", "delete", "set":
			ctx.viewDirty = true
		}
	}
	props := obj.props
	switch obj.s {
	case "array", "List", "ArrayList":
		n := props["length"].i
		switch method {
		case "add", "push":
			for _, v := range args {
				props[strconv.FormatInt(n, 10)] = v
				n++
			}
			props["length"] = pandaVal{kind: pvInt, i: n}
			if method == "add" {
				return pandaBool(true)
			}
			return props["length"]
		case "indexOf", "splice":
			if n < 0 || n > 8192 {
				ctx.unsupported = "Array." + method + " execution limit"
				return pandaVal{}
			}
			if method == "splice" {
				return spliceArray(obj, int(n), args)
			}
			if len(args) > 0 {
				start := 0
				if len(args) > 1 {
					start = arrayRelativeIndex(args[1], int(n))
				}
				for i := start; i < int(n); i++ {
					if item, found := props[strconv.Itoa(i)]; found && arraySearchEqual(item, args[0]) {
						return pandaVal{kind: pvInt, i: int64(i)}
					}
				}
			}
			return pandaVal{kind: pvInt, i: -1}
		case "get":
			if len(args) == 1 && args[0].kind == pvInt {
				return props[args[0].asString()]
			}
		case "pop":
			if n == 0 {
				return pandaVal{}
			}
			key := strconv.FormatInt(n-1, 10)
			value := props[key]
			delete(props, key)
			props["length"] = pandaVal{kind: pvInt, i: n - 1}
			return value
		case "clear":
			clear(props)
			props["length"] = pandaVal{kind: pvInt}
			return pandaVal{}
		}
	case "Map", "HashMap", "Set":
		field := "size"
		if obj.s == "HashMap" {
			field = "length"
		}
		if method == "clear" {
			if obj.s == "Set" {
				// During iteration, subsequent additions must follow the current position.
				if obj.members["iterating"].i == 0 {
					clear(obj.members)
				} else {
					for key := range obj.members {
						if key != "next" && key != "iterating" {
							delete(obj.members, key)
						}
					}
				}
			}
			clear(props)
			props[field] = pandaVal{kind: pvInt}
			return pandaVal{}
		}
		if len(args) == 0 {
			break
		}
		k := args[0]
		key := k.typeName() + ":" + k.asString()
		if k.kind > pvStr {
			identity := k.identity()
			if identity == 0 {
				break
			}
			// Keep object keys alive for the lifetime of the entry, even when
			// the value is the last other reference to the object.
			key = "ref:" + strconv.FormatUint(uint64(identity), 16)
		} else if k.kind == pvFloat && k.floatValue() == 0 {
			key = "number:0"
		}
		value, ok := props[key]
		size := props[field]
		if obj.s == "Set" {
			switch method {
			case "add":
				if !ok {
					next := obj.members["next"].i
					obj.members[strconv.FormatInt(next, 10)] = k
					obj.members["next"] = pandaVal{kind: pvInt, i: next + 1}
					props[key] = pandaVal{kind: pvInt, i: next}
					size.i++
					props[field] = size
				}
				return obj
			case "has":
				return pandaBool(ok)
			case "delete":
				if ok {
					delete(obj.members, value.asString())
					delete(props, key)
					size.i--
					props[field] = size
				}
				return pandaBool(ok)
			default:
				ctx.unsupported = "unsupported Set." + method
				return pandaVal{}
			}
		}
		switch method {
		case "get":
			return value
		case "has", "hasKey":
			return pandaBool(ok)
		case "set":
			if len(args) < 2 {
				break
			}
			if !ok {
				size.i++
				props[field] = size
			}
			if k.kind > pvStr {
				props["key:"+key] = k
			}
			props[key] = args[1]
			return obj
		case "delete", "remove":
			if ok {
				delete(props, key)
				delete(props, "key:"+key)
				size.i--
				props[field] = size
			}
			if method == "remove" {
				return value
			}
			return pandaBool(ok)
		}
	}
	ctx.unsupported = "unsupported collection call " + obj.s + "." + method
	return pandaVal{}
}

// Iteration captures the initial length but reads elements on demand, so a
// callback can replace or delete a later element without extending the loop.
func (ctx *pandaExecCtx) arrayCallback(array pandaVal, method string, args []pandaVal, depth int) pandaVal {
	length := array.props["length"]
	if length.kind != pvInt || length.i < 0 || length.i > 8192 || len(args) == 0 || args[0].kind != pvFunc {
		ctx.unsupported = "invalid Array." + method + " arguments"
		return pandaVal{}
	}
	fn := args[0]
	var result pandaVal
	if method == "map" || method == "filter" {
		result = emptyArray()
	}
	if method == "map" {
		result.props["length"] = length
	}
	if len(args) > 1 && args[1].kind == pvObj && method != "reduce" {
		fn.props = args[1].props
	}
	seeded := false
	if method == "reduce" && len(args) > 1 {
		result = args[1]
		seeded = true
	}
	for i := 0; i < int(length.i); i++ {
		item, ok := array.props[strconv.Itoa(i)]
		if !ok && method != "find" && method != "findIndex" {
			continue
		}
		index := pandaVal{kind: pvInt, i: int64(i)}
		if method == "reduce" {
			if !seeded {
				result = item
				seeded = true
				continue
			}
			result = ctx.invoke(fn, depth, result, item, index, array)
			if ctx.unsupported != "" {
				return pandaVal{}
			}
			continue
		}
		v := ctx.invoke(fn, depth, item, index, array)
		if ctx.unsupported != "" {
			return pandaVal{}
		}
		switch method {
		case "filter":
			if v.truthy() {
				result.storeIndex(int(result.props["length"].i), item)
			}
		case "map":
			result.storeIndex(i, v)
		case "some":
			if v.truthy() {
				return pandaBool(true)
			}
		case "every":
			if !v.truthy() {
				return pandaBool(false)
			}
		case "find":
			if v.truthy() {
				return item
			}
		case "findIndex":
			if v.truthy() {
				return index
			}
		}
	}
	switch method {
	case "some", "every":
		return pandaBool(method == "every")
	case "findIndex":
		return pandaVal{kind: pvInt, i: -1}
	case "reduce":
		if !seeded {
			ctx.unsupported = "empty Array.reduce without initial value"
		}
	}
	return result
}

func arrayRelativeIndex(value pandaVal, length int) int {
	n, _ := value.asNumber()
	if math.IsNaN(n) {
		return 0
	}
	n = math.Trunc(n)
	if n < 0 {
		return int(max(0, n+float64(length)))
	}
	return int(min(n, float64(length)))
}

func arraySearchEqual(a, b pandaVal) bool {
	if (a.kind == pvInt || a.kind == pvFloat) && (b.kind == pvInt || b.kind == pvFloat) {
		x, _ := a.asNumber()
		y, _ := b.asNumber()
		return x == y
	}
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case pvObj, pvClass, pvFunc, pvPromise, pvNative:
		return a.identity() != 0 && a.identity() == b.identity()
	default:
		return a.s == b.s && a.i == b.i
	}
}

func spliceArray(array pandaVal, length int, args []pandaVal) pandaVal {
	removed := emptyArray()
	if len(args) == 0 {
		return removed
	}
	start := arrayRelativeIndex(args[0], length)
	count := length - start
	if len(args) > 1 {
		n, _ := args[1].asNumber()
		if math.IsNaN(n) {
			n = 0
		}
		count = int(max(0, min(n, float64(count))))
	}
	props := array.props
	for i := 0; i < count; i++ {
		if value, exists := props[strconv.Itoa(start+i)]; exists {
			removed.storeIndex(i, value)
		}
	}
	removed.props["length"] = pandaVal{kind: pvInt, i: int64(count)}
	insert := args[min(len(args), 2):]
	delta := len(insert) - count
	move := func(i int) {
		target := strconv.Itoa(i + delta)
		if item, exists := props[strconv.Itoa(i)]; exists {
			props[target] = item
		} else {
			delete(props, target)
		}
	}
	if delta > 0 {
		for i := length - 1; i >= start+count; i-- {
			move(i)
		}
	} else if delta < 0 {
		for i := start + count; i < length; i++ {
			move(i)
		}
		for i := length + delta; i < length; i++ {
			delete(props, strconv.Itoa(i))
		}
	}
	for i, item := range insert {
		props[strconv.Itoa(start+i)] = item
	}
	props["length"] = pandaVal{kind: pvInt, i: int64(length + delta)}
	return removed
}

// Keep insertion order even when a callback deletes and re-adds a value.
func (ctx *pandaExecCtx) setForEach(set pandaVal, args []pandaVal, depth int) pandaVal {
	if len(args) == 0 || args[0].kind != pvFunc {
		ctx.unsupported = "invalid Set.forEach callback"
		return pandaVal{}
	}
	fn := args[0]
	if len(args) > 1 && args[1].kind == pvObj {
		fn.props = args[1].props
	}
	entries := set.members
	level := entries["iterating"]
	entries["iterating"] = pandaVal{kind: pvInt, i: level.i + 1}
	defer func() { entries["iterating"] = level }()
	for i := int64(0); i < entries["next"].i && ctx.unsupported == ""; i++ {
		if i >= 8192 {
			ctx.unsupported = "Set.forEach execution limit"
			break
		}
		if v, ok := entries[strconv.FormatInt(i, 10)]; ok {
			ctx.invoke(fn, depth, v, v, set)
		}
	}
	return pandaVal{}
}
