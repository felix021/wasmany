package frameworks

import (
	"fmt"
	"testing"
)

func BenchmarkVerticalStackSpacing(b *testing.B) {
	for _, count := range []int{8, 64} {
		for _, mode := range []string{"edges", "custom", "baselines"} {
			b.Run(fmt.Sprintf("%s/%d", mode, count), func(b *testing.B) {
				e, _, _, _ := layoutScene()
				rt := e.RT
				ptr := rt.AllocHostObj("UIStackView", nil)
				rt.WriteRectRegs(0, 0, 140, float64(count)*54)
				rt.CallObjC(ptr, "setFrame:")
				rt.CallObjC(ptr, "setAxis:", 1)
				rt.CPU.SetD(0, 32)
				rt.CallObjC(ptr, "setSpacing:")
				if mode == "baselines" {
					rt.CallObjC(ptr, "setBaselineRelativeArrangement:", 1)
				}
				text := rt.MakeNSString("First line\nNext")
				for i := range count {
					label := rt.AllocHostObj("UILabel", nil)
					rt.CallObjC(label, "setText:", text)
					rt.CallObjC(label, "setNumberOfLines:", 0)
					rt.CallObjC(ptr, "addArrangedSubview:", label)
					if mode != "edges" && i%3 == 0 {
						rt.CPU.SetD(0, 35)
						rt.CallObjC(ptr, "setCustomSpacing:afterView:", label)
					}
				}
				stack := e.getView(ptr)
				e.layoutTree(stack)
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					e.layoutTree(stack)
				}
			})
		}
	}
}
