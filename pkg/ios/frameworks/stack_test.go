package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestArrangedSubviews(t *testing.T) {
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	e := NewEnv(rt, NewVFS(""))
	stack := rt.AllocHostObj("UIStackView", nil)
	a, b, c := rt.AllocHostObj("UIView", nil), rt.AllocHostObj("UIView", nil), rt.AllocHostObj("UIView", nil)
	e.KeyWindow = stack
	rt.WriteRectRegs(0, 0, 100, 220)
	rt.CallObjC(stack, "initWithFrame:")
	rt.CallObjC(stack, "addArrangedSubview:", a)
	rt.CallObjC(stack, "addArrangedSubview:", b)
	rt.CallObjC(stack, "insertArrangedSubview:atIndex:", c, 1)
	rt.CallObjC(stack, "setAxis:", 1)
	rt.CallObjC(stack, "setDistribution:", 1)
	rt.CPU.SetD(0, 5)
	rt.CallObjC(stack, "setSpacing:")
	rt.CallObjC(stack, "layoutIfNeeded")
	if e.getView(c).Frame != [4]float64{0, 75, 100, 70} {
		t.Fatalf("middle frame %v", e.getView(c).Frame)
	}
	e.getView(c).Hidden = true
	snap := e.ExportUI()
	if snap.Root.Children[1].Y != 112.5 {
		t.Fatal("hidden child occupied space")
	}
	rt.CallObjC(stack, "removeArrangedSubview:", c)
	if e.getView(c).Superview != stack {
		t.Fatal("removed view from hierarchy")
	}
	rt.CallObjC(c, "addSubview:", a)
	rt.CallObjC(b, "removeFromSuperview")
	if len(e.ReadNSArray(rt.CallObjC(stack, "arrangedSubviews"))) != 0 || len(e.getView(stack).Subviews) != 1 {
		t.Fatal("stale arranged children")
	}
}
