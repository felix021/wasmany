package frameworks

import (
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestSDKStackBaseline(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_STACK_BASELINE_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_STACK_BASELINE_IPA to a file built by mobile/tests/stack-baseline/ios/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	root := e.ExportUI().Root
	for _, step := range []struct {
		action                         string
		titleX, titleY, titleH, titleW float64
		accessoryX, accessoryY         float64
		hidden                         bool
	}{
		{"", 0, 2.9, 20, 144, 156, 0, false},
		{"Last baseline", 0, 28.9, 20, 144, 156, 0, false},
		{"Wrap title", 0, 8.9, 40, 144, 156, 0, false},
		{"Grow title", 0, 0, 60, 144, 156, 8.9, false},
		{"Narrow row", 0, 0, 90, 80, 92, 38.9, false},
		{"Hide accessory", 0, 0, 60, 172, 0, 0, true},
		{"Reorder accessory", 92, 0, 90, 80, 0, 38.9, false},
	} {
		if step.action != "" {
			button, _ := findTaskNode(root, "UIButton", step.action)
			if button == nil || !e.TapView(button.Ptr) {
				t.Fatalf("could not tap %q", step.action)
			}
			root = e.ExportUI().Root
		}
		status := fmt.Sprintf("Title %.1f %.1f  Accessory %.1f %.1f", step.titleY, step.titleH, step.accessoryX, step.accessoryY)
		if step.hidden {
			status = fmt.Sprintf("Title %.1f %.1f  Hidden", step.titleY, step.titleH)
		}
		if node, _ := findTaskNode(root, "UILabel", status); node == nil {
			t.Fatalf("after %q, missing SDK status %q", step.action, status)
		}
		title, _ := findTaskNode(root, "UILabel", "Title")
		if title == nil {
			title, _ = findTaskNode(root, "UILabel", "First line\nNext")
		}
		if title == nil || title.X != step.titleX || title.W != step.titleW ||
			math.Abs(title.Y-step.titleY) > 1e-7 || title.H != step.titleH {
			t.Fatalf("after %q, unexpected title geometry %+v", step.action, title)
		}
		caption, _ := findTaskNode(root, "UILabel", "Caption")
		if caption == nil {
			t.Fatal("missing accessory caption")
		}
		accessory := e.getView(e.getView(caption.Ptr).Superview)
		if accessory.Hidden != step.hidden {
			t.Fatalf("after %q, accessory hidden=%v", step.action, accessory.Hidden)
		}
		if !step.hidden && (accessory.Frame[0] != step.accessoryX || math.Abs(accessory.Frame[1]-step.accessoryY) > 1e-7) {
			t.Fatalf("after %q, unexpected accessory frame %v", step.action, accessory.Frame)
		}
	}
}

func TestForwardedBaselineUsesDescendantLayout(t *testing.T) {
	e, root, wrapper, marker := layoutScene()
	rt := e.RT
	msg := rt.CallObjC

	inner := rt.AllocHostObj("UILabel", nil)
	msg(wrapper, "addSubview:", inner)
	msg(inner, "setText:", rt.MakeNSString("Caption"))
	msg(inner, "setTranslatesAutoresizingMaskIntoConstraints:", 0)
	runtimeClass := rt.RegisterHostClass("CaptionContainer", "UIView")
	rt.AddMethod(runtimeClass.Name, baselineLast, func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = inner
	})
	rt.GetHostObj(wrapper).Class = runtimeClass
	rt.Mem.Write64(wrapper, runtimeClass.Addr)

	r := e.getView(wrapper)
	r.Frame = [4]float64{28, 40, 150, 80}
	r.Bounds = [4]float64{0, 5, 150, 80}
	top := msg(inner, "topAnchor")
	rt.CPU.SetD(0, 18)
	topConstraint := msg(top, "constraintEqualToAnchor:constant:", msg(wrapper, "topAnchor"))
	msg(topConstraint, "setActive:", 1)
	rt.CPU.SetD(0, 20)
	msg(msg(msg(inner, "heightAnchor"), "constraintEqualToConstant:"), "setActive:", 1)
	msg(msg(msg(marker, "topAnchor"), "constraintEqualToAnchor:", msg(wrapper, "firstBaselineAnchor")), "setActive:", 1)

	e.layoutTree(e.getView(root))
	check := func(want float64) {
		t.Helper()
		if y := e.getView(marker).Frame[1]; math.Abs(y-want) > 1e-7 {
			t.Fatalf("forwarded marker y=%v, want %v", y, want)
		}
	}
	check(73.95)
	rt.CPU.SetD(0, 38)
	msg(topConstraint, "setConstant:")
	e.layoutTree(e.getView(root))
	check(93.95)
}

func TestStackBaselineUsesArrangedDescendants(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	horizontal := rt.AllocHostObj("UIStackView", nil)
	vertical := rt.AllocHostObj("UIStackView", nil)
	label := rt.AllocHostObj("UILabel", nil)
	upper := rt.AllocHostObj("UILabel", nil)
	lower := rt.AllocHostObj("UILabel", nil)
	msg(horizontal, "addArrangedSubview:", label)
	msg(horizontal, "addArrangedSubview:", vertical)
	msg(vertical, "setAxis:", 1)
	msg(vertical, "addArrangedSubview:", upper)
	msg(vertical, "addArrangedSubview:", lower)
	e.getView(label).Frame[3] = 20
	e.getView(vertical).Frame[3] = 80
	if got := msg(horizontal, "viewForFirstBaselineLayout"); got != upper {
		t.Fatalf("horizontal stack first baseline view %#x, want %#x", got, upper)
	}
	if got := msg(horizontal, "viewForLastBaselineLayout"); got != lower {
		t.Fatalf("horizontal stack last baseline view %#x, want %#x", got, lower)
	}
	msg(upper, "setHidden:", 1)
	if got := msg(horizontal, "viewForFirstBaselineLayout"); got != lower {
		t.Fatalf("nested vertical stack selected hidden first baseline view %#x", got)
	}
	msg(vertical, "setHidden:", 1)
	if got := msg(horizontal, "viewForFirstBaselineLayout"); got != label {
		t.Fatalf("horizontal stack selected hidden taller baseline view %#x", got)
	}
}

func TestStackFillFirstBaselineAfterCompression(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	ptr := rt.AllocHostObj("UIStackView", nil)
	title := rt.AllocHostObj("UILabel", nil)
	peer := rt.AllocHostObj("UILabel", nil)
	msg(ptr, "setAlignment:", stackFirstBaseline)
	msg(ptr, "addArrangedSubview:", title)
	msg(ptr, "addArrangedSubview:", peer)
	msg(title, "setText:", rt.MakeNSString("First line\nNext"))
	msg(title, "setNumberOfLines:", 0)
	msg(peer, "setText:", rt.MakeNSString("Go"))
	rt.CPU.SetD(0, 20)
	msg(title, "setFont:", msg(rt.Classes["UIFont"].Addr, "systemFontOfSize:"))
	rt.CPU.SetD(0, 10)
	msg(peer, "setFont:", msg(rt.Classes["UIFont"].Addr, "systemFontOfSize:"))
	rt.CPU.SetS(0, 250)
	msg(title, "setContentCompressionResistancePriority:forAxis:", 0)
	rt.WriteRectRegs(0, 0, 100, 110)
	msg(ptr, "setFrame:")

	msg(ptr, "layoutSubviews")
	if got := e.getView(title).Frame; got != [4]float64{0, 0, 88, 75} {
		t.Fatalf("compressed three-line title frame was %v", got)
	}
	if got := e.getView(peer).Frame; got != [4]float64{88, 9.75, 12, 12.5} {
		t.Fatalf("first baseline was misaligned with compressed title: %v", got)
	}
	msg(title, "setHidden:", 1)
	msg(ptr, "layoutSubviews")
	if got := e.getView(peer).Frame; got != [4]float64{0, 0, 100, 12.5} {
		t.Fatalf("hidden arranged view still influenced layout: %v", got)
	}
}
