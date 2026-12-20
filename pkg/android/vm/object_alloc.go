package vm

import "unsafe"

// Give each Java object its own Go allocation. Sharing an allocation between
// objects makes every reference to one keep all of its neighbors (and their
// object graphs) alive. The inline storage below belongs to a single object.
func (v *VM) allocObject(c *Class) *Object {
	layout := c.layout.Load()
	if layout == nil {
		layout = c.ensureLayout()
	}
	np := min(layout.numPrims, maxObjectFieldSlots)
	nr := min(layout.numRefs, maxObjectFieldSlots)
	id := v.NextID()
	switch {
	case np == 0 && nr == 0:
		return &Object{Class: c, ID: id}
	case nr == 0 && np <= 4:
		o := new(primitiveObject)
		o.Object = Object{Class: c, ID: id, primDelta: uint16(unsafe.Offsetof(o.prims)), fastPrimCap: uint16(np)}
		return &o.Object
	case np == 0 && nr <= 4:
		o := new(referenceObject)
		o.Object = Object{Class: c, ID: id, refDelta: uint16(unsafe.Offsetof(o.refs)), refCap: uint16(nr)}
		return &o.Object
	case np <= 4 && nr <= 2:
		o := new(smallFieldObject)
		o.Object = Object{Class: c, ID: id, primDelta: uint16(unsafe.Offsetof(o.prims)), fastPrimCap: uint16(np),
			refDelta: uint16(unsafe.Offsetof(o.refs)), refCap: uint16(nr)}
		return &o.Object
	case np <= 8 && nr <= 4:
		o := new(mediumFieldObject)
		o.Object = Object{Class: c, ID: id, primDelta: uint16(unsafe.Offsetof(o.prims)), fastPrimCap: uint16(np),
			refDelta: uint16(unsafe.Offsetof(o.refs)), refCap: uint16(nr)}
		return &o.Object
	default:
		o := new(extendedFieldObject)
		if np > 0 {
			o.fields.prim = make([]int64, np)
		}
		if nr > 0 {
			o.fields.refs = make([]*Object, nr)
		}
		o.Object = Object{Class: c, ID: id, refCap: uint16(nr), extra: &o.fields}
		return &o.Object
	}
}

func (v *VM) allocRaw(c *Class) *Object {
	return &Object{Class: c, ID: v.NextID()}
}

type primitiveObject struct {
	Object
	prims [4]int64
}

type referenceObject struct {
	Object
	refs [4]*Object
}

type smallFieldObject struct {
	Object
	refs  [2]*Object
	prims [4]int64
}

type mediumFieldObject struct {
	Object
	refs  [4]*Object
	prims [8]int64
}

type extendedFieldObject struct {
	Object
	fields objectExtra
}
