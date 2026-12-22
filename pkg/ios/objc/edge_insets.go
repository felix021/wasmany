package objc

// CallUIEdgeInsets invokes a method returning four 64-bit CGFloats (top, left,
// bottom, right) in D0..D3 according to the ARM64 HFA calling convention.
func (rt *Runtime) CallUIEdgeInsets(obj uint64, sel string, args ...uint64) [4]float64 {
	var result [4]float64
	rt.callObjC(obj, sel, result[:], args...)
	return result
}
