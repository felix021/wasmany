package frameworks

import "testing"

func BenchmarkStackLayout(b *testing.B) {
	for _, setup := range []struct {
		name      string
		alignment uint64
		count     int
	}{
		{"center", 3, 8},
		{"firstBaseline", 2, 8},
		{"firstBaseline64", 2, 64},
	} {
		b.Run(setup.name, func(b *testing.B) {
			e, root, _, _ := layoutScene()
			rt := e.RT
			ptr := rt.AllocHostObj("UIStackView", nil)
			rt.WriteRectRegs(0, 0, float64(setup.count)*80, 80)
			rt.CallObjC(ptr, "setFrame:")
			rt.CallObjC(ptr, "setAlignment:", setup.alignment)
			rt.CallObjC(root, "addSubview:", ptr)
			text := rt.MakeNSString("Title")
			for range setup.count {
				label := rt.AllocHostObj("UILabel", nil)
				rt.CallObjC(label, "setText:", text)
				rt.CallObjC(ptr, "addArrangedSubview:", label)
			}
			window := e.getView(root)
			e.layoutTree(window)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				e.layoutTree(window)
			}
		})
	}
}
