package vm

// The fast interpreter already keeps a local stack. Walk it only on request,
// while the active arena is available, without retaining guest frames globally.
func (v *VM) threadStack(target, current *Method, stack []dexCallFrame, slow []*Method) Val {
	count := 1 + len(stack) + len(slow)
	if current != nil {
		count++
	}
	arr := v.NewArray("[Ljava/lang/StackTraceElement;", count)
	refs := arr.Refs()
	i := 0
	add := func(m *Method) {
		o := v.NewObject("Ljava/lang/StackTraceElement;")
		o.SetField("declaringClass", RefVal(v.NewString(DescriptorToClassName(m.Class.Descriptor))))
		o.SetField("methodName", RefVal(v.NewString(m.Name)))
		o.SetField("lineNumber", IntVal(-1))
		refs[i] = o
		i++
	}
	add(target)
	if current != nil {
		add(current)
	}
	for j := len(stack) - 1; j >= 0; j-- {
		add(stack[j].m)
	}
	for j := len(slow) - 1; j >= 0; j-- {
		add(slow[j])
	}
	return RefVal(arr)
}
