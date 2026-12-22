package harmony

import (
	"math"
	"weak"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// Copies of a referenceable value share this identity. Most identities have
// no saved value. The copy needed to recover a value is made on the first
// weak reference, and lives only as long as the guest object itself.
type arkObjectIdentity struct {
	value    *pandaVal
	buffer   *arkByteBuffer
	pixelMap *arkPixelMap
	imageReceiver *arkImageReceiver
	imageFrame    *arkImageFrame
}

func (v pandaVal) withNapiRefIdentity() pandaVal {
	if v.object == nil {
		v.object = &arkObjectIdentity{}
	}
	return v
}

func (ctx *pandaExecCtx) trackNapiReference(v pandaVal) pandaVal {
	if ctx.rt != nil && ctx.rt.hasNativePackages {
		return v.withNapiRefIdentity()
	}
	return v
}

func (v pandaVal) weakNapiReference() (weak.Pointer[arkObjectIdentity], bool) {
	if v.object == nil {
		return weak.Pointer[arkObjectIdentity]{}, false
	}
	if v.object.value == nil {
		v.object.value = &v
	}
	return weak.Make(v.object), true
}

type nativeNapiReference struct {
	count  uint32
	strong pandaVal
	weak   weak.Pointer[arkObjectIdentity]
}

func (r *nativeNapiReference) value() (pandaVal, bool) {
	if r.count != 0 {
		return r.strong, true
	}
	if target := r.weak.Value(); target != nil {
		return *target.value, true
	}
	return pandaVal{}, false
}

func (m *nativeModule) napiReference(name string, c *arm64.CPU, v pandaVal, valid bool) uint64 {
	x, memory := &c.X, c.Mem
	if name == "napi_create_reference" {
		if !valid || len(m.refs) >= 4096 || !napiWritable(memory, x[3], 8) {
			return napiInvalidArg
		}
		ref := &nativeNapiReference{count: uint32(x[2])}
		if ref.count != 0 {
			ref.strong = v
		} else {
			target, ok := v.weakNapiReference()
			if !ok {
				return napiGenericFailure
			}
			ref.weak = target
		}
		if m.refs == nil {
			m.refs = make(map[uint64]*nativeNapiReference)
		}
		m.nextRef++
		m.refs[m.nextRef] = ref
		memory.Write64(x[3], m.nextRef)
		return 0
	}
	ref := m.refs[x[1]]
	if ref == nil {
		return napiInvalidArg
	}
	switch name {
	case "napi_delete_reference":
		delete(m.refs, x[1])
		return 0
	case "napi_get_reference_value":
		if !napiWritable(memory, x[2], 8) {
			return napiInvalidArg
		}
		var handle uint64
		if v, alive := ref.value(); alive {
			handle = m.handle(v)
		}
		memory.Write64(x[2], handle)
		return 0
	}

	if !napiOptional(memory, x[2], 4) {
		return napiInvalidArg
	}
	switch name {
	case "napi_reference_ref":
		if ref.count == math.MaxUint32 {
			return napiGenericFailure
		}
		if v, alive := ref.value(); alive {
			ref.strong = v
			ref.count++
		}
	case "napi_reference_unref":
		if ref.count == 0 {
			return napiGenericFailure
		}
		if ref.count == 1 {
			target, ok := ref.strong.weakNapiReference()
			if !ok {
				return napiGenericFailure
			}
			ref.weak = target
			ref.strong = pandaVal{}
		}
		ref.count--
	}
	if x[2] != 0 {
		memory.Write32(x[2], ref.count)
	}
	return 0
}
