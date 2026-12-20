package rt

import "github.com/felix021/wasmany/pkg/android/vm"

type porterDuffColorFilter struct {
	color uint32
	mode  int32
}

const porterDuffSrcIn = 5

func registerPorterDuffColorFilter(v *vm.VM) {
	const filter = "Landroid/graphics/ColorFilter;"
	const porterDuff = "Landroid/graphics/PorterDuffColorFilter;"
	const mode = "Landroid/graphics/PorterDuff$Mode;"
	v.RegisterHostClass(filter, "Ljava/lang/Object;")
	v.RegisterHostClass(porterDuff, filter)
	v.RegisterHostClass(mode, "Ljava/lang/Enum;")
	for i, name := range [...]string{
		"CLEAR", "SRC", "DST", "SRC_OVER", "DST_OVER", "SRC_IN", "DST_IN", "SRC_OUT", "DST_OUT",
		"SRC_ATOP", "DST_ATOP", "XOR", "DARKEN", "LIGHTEN", "MULTIPLY", "SCREEN", "ADD", "OVERLAY",
	} {
		o := v.NewObject(mode)
		o.SetField("name", vm.RefVal(v.NewString(name)))
		o.SetField("ordinal", vm.IntVal(int32(i)))
		o.SetField("nativeInt", vm.IntVal(int32(i)))
		v.RegisterStaticField(mode, name, mode, vm.RefVal(o))
	}
	v.RegisterNative(porterDuff, "<init>", "(I"+mode+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "color filter mode")
		}
		s.Data = porterDuffColorFilter{uint32(a[0].Int()), a[1].Ref.GetField("nativeInt").Int()}
		return vm.NullVal(), nil
	})
}

func (p *paintState) drawColor() uint32 {
	if p.Filter != nil {
		if filter, ok := p.Filter.Data.(porterDuffColorFilter); ok && filter.mode == porterDuffSrcIn {
			// The filter color is the source, with the geometry's original
			// paint opacity multiplying its alpha.
			alpha := ((filter.color >> 24) * (p.Color >> 24)) / 255
			return (alpha << 24) | (filter.color & 0x00ffffff)
		}
	}
	return p.Color
}
