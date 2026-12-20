package frameworks

import (
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestSDKStackSpacing(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_STACK_SPACING_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_STACK_SPACING_IPA to an IPA built by mobile/tests/stack-spacing/ios/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	root := e.ExportUI().Root
	for _, step := range []struct {
		action                        string
		headline, caption, body, h, w float64
		edges, hidden, defaultGap     bool
	}{
		{"", 0, 38, 106, 40, 270, false, false, false},
		{"Toggle baselines", 0, 63, 131, 40, 270, true, false, false},
		{"Toggle baselines", 0, 38, 106, 40, 270, false, false, false},
		{"Narrow column", 0, 38, 106, 60, 86, false, false, false},
		{"Caption baseline gap", 0, 38, 126.6, 60, 86, false, false, false},
		{"Hide caption", 0, 0, 41.9, 60, 86, false, true, false},
		{"Move headline", 84.7, 0, 126.6, 60, 86, false, false, false},
		{"Reset headline gap", 84.7, 0, 122.6, 60, 86, false, false, true},
		{"System column gap", 84.7, 0, 117.7, 60, 86, false, false, true},
	} {
		if step.action != "" {
			button, _ := findTaskNode(root, "UIButton", step.action)
			if button == nil || !e.TapView(button.Ptr) {
				t.Fatalf("could not tap %q", step.action)
			}
			root = e.ExportUI().Root
		}
		captionStatus, mode, gap := fmt.Sprintf("%.1f", step.caption), "Baselines", "38"
		if step.hidden {
			captionStatus = "hidden"
		}
		if step.edges {
			mode = "Edges"
		}
		if step.defaultGap {
			gap = "default"
		}
		for _, status := range []string{
			fmt.Sprintf("Headline %.1f  Caption %s  Body %.1f %.1f", step.headline, captionStatus, step.body, step.h),
			fmt.Sprintf("%s  Headline gap %s", mode, gap),
		} {
			if node, _ := findTaskNode(root, "UILabel", status); node == nil {
				t.Fatalf("after %q, missing SDK status %q", step.action, status)
			}
		}
		headline, _ := findTaskNode(root, "UILabel", "Headline")
		body, _ := findTaskNode(root, "UILabel", "First line\nNext")
		caption, _ := findTaskNode(root, "UILabel", "Caption end")
		if headline == nil || body == nil || caption == nil ||
			math.Abs(headline.Y-step.headline) > 1e-7 || math.Abs(body.Y-step.body) > 1e-7 ||
			body.H != step.h || body.W != step.w {
			t.Fatalf("after %q, unexpected headline or body geometry: headline=%+v, body=%+v", step.action, headline, body)
		}
		container := e.getView(e.getView(caption.Ptr).Superview)
		if container.Hidden != step.hidden || (!step.hidden && math.Abs(container.Frame[1]-step.caption) > 1e-7) {
			t.Fatalf("after %q, caption hidden=%v, frame=%v", step.action, container.Hidden, container.Frame)
		}
	}
}

func TestStackCustomSpacingTracksVisibleArrangedViews(t *testing.T) {
	e, _, a, b := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	stack := rt.AllocHostObj("UIStackView", nil)
	c := rt.AllocHostObj("UIView", nil)
	outside := rt.AllocHostObj("UIView", nil)
	rt.WriteRectRegs(0, 0, 116, 40)
	msg(stack, "setFrame:")
	msg(stack, "setDistribution:", 1)
	msg(stack, "setBaselineRelativeArrangement:", 1) // Ignored on a horizontal axis.
	rt.CPU.SetD(0, 10)
	msg(stack, "setSpacing:")
	for _, ptr := range []uint64{a, b, c} {
		msg(stack, "addArrangedSubview:", ptr)
	}
	custom := func(ptr uint64, gap float64) {
		rt.CPU.SetD(0, gap)
		msg(stack, "setCustomSpacing:afterView:", ptr)
	}
	gap := func(ptr uint64) float64 {
		return rt.CallCGFloat(stack, "customSpacingAfterView:", ptr)
	}
	check := func(ptr uint64, x, width float64) {
		t.Helper()
		frame := e.getView(ptr).Frame
		if math.Abs(frame[0]-x) > 1e-7 || math.Abs(frame[2]-width) > 1e-7 {
			t.Fatalf("view %#x has frame %v, want x=%v width=%v", ptr, frame, x, width)
		}
	}
	custom(a, 18)
	custom(b, stackSpacingSystem)
	custom(outside, 99)
	if gap(a) != 18 || gap(b) != stackSpacingSystem || gap(c) != stackSpacingDefault || gap(outside) != stackSpacingDefault {
		t.Fatal("getters did not preserve numeric and symbolic overrides")
	}
	e.layoutTree(e.getView(stack))
	check(a, 0, 30)
	check(b, 48, 30)
	check(c, 86, 30)
	msg(a, "setHidden:", 1)
	e.layoutTree(e.getView(stack))
	check(b, 0, 54)
	check(c, 62, 54)
	msg(a, "setHidden:", 0)
	msg(stack, "insertArrangedSubview:atIndex:", a, 1)
	e.layoutTree(e.getView(stack))
	check(b, 0, 30)
	check(a, 38, 30)
	check(c, 86, 30)
	if gap(a) != 18 {
		t.Fatal("moving an arranged view lost its custom gap")
	}
	msg(stack, "removeArrangedSubview:", a)
	if gap(a) != stackSpacingDefault || e.getView(a).Superview != stack {
		t.Fatal("removing an arrangement should clear the spacing and keep the subview")
	}
	msg(stack, "insertArrangedSubview:atIndex:", a, 0)
	custom(a, -4)
	e.layoutTree(e.getView(stack))
	check(b, (116-8+4)/3.0-4, (116-8+4)/3.0)
	msg(a, "removeFromSuperview")
	if gap(a) != stackSpacingDefault {
		t.Fatal("removing the view did not clear its overrides")
	}
	rt.CPU.SetD(0, stackSpacingDefault)
	msg(stack, "setSpacing:")
	if rt.CallCGFloat(stack, "spacing") != 0 {
		t.Fatal("UseDefault as stack spacing must resolve to zero")
	}
}

func TestVerticalStackFitsBaselineIntervals(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	stack := rt.AllocHostObj("UIStackView", nil)
	a := rt.AllocHostObj("UILabel", nil)
	b := rt.AllocHostObj("UILabel", nil)
	for _, ptr := range []uint64{a, b} {
		msg(ptr, "setText:", rt.MakeNSString("Text"))
		msg(stack, "addArrangedSubview:", ptr)
	}
	msg(stack, "setAxis:", 1)
	msg(stack, "setDistribution:", 1)
	msg(stack, "setBaselineRelativeArrangement:", 1)
	if msg(stack, "isBaselineRelativeArrangement") != 1 {
		t.Fatal("baseline relative setter was ignored")
	}
	rt.CPU.SetD(0, 30)
	msg(stack, "setSpacing:")
	for _, height := range []float64{90, 110, 90} {
		rt.WriteRectRegs(0, 0, 100, height)
		msg(stack, "setFrame:")
		e.layoutTree(e.getView(stack))
		want := height - 30
		if got := e.getView(a).Frame; got != [4]float64{0, 0, 100, want} {
			t.Fatalf("stack height %v gave top view frame %v", height, got)
		}
		if got := e.getView(b).Frame; got != [4]float64{0, 30, 100, want} {
			t.Fatalf("stack height %v gave bottom view frame %v", height, got)
		}
	}
}

func TestVerticalStackKeepsIntrinsicCacheUntilInvalidated(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	rt.RegisterHostClass("StackSizingView", "UIView")
	measurements, height := 0, 24.0
	rt.AddMethod("StackSizingView", "intrinsicContentSize", func(rt *objc.Runtime, self uint64, _ string) {
		measurements++
		rt.CPU.SetD(0, 50)
		rt.CPU.SetD(1, height)
	})
	stack := rt.AllocHostObj("UIStackView", nil)
	box := rt.AllocHostObj("StackSizingView", nil)
	label := rt.AllocHostObj("UILabel", nil)
	spacer := rt.AllocHostObj("UIView", nil)
	msg(label, "setText:", rt.MakeNSString("Below the custom view"))
	for _, ptr := range []uint64{box, label, spacer} {
		msg(stack, "addArrangedSubview:", ptr)
	}
	msg(stack, "setAxis:", 1)
	msg(stack, "setBaselineRelativeArrangement:", 1)
	rt.CPU.SetD(0, 30)
	msg(stack, "setSpacing:")
	rt.WriteRectRegs(0, 0, 170, 180)
	msg(stack, "setFrame:")
	column := e.getView(stack)
	for range 4 {
		e.layoutTree(column)
	}
	if measurements != 1 {
		t.Fatalf("unchanged layouts measured intrinsic size %d times", measurements)
	}
	initialY := e.getView(label).Frame[1]
	height = 40
	msg(box, "invalidateIntrinsicContentSize")
	for range 4 {
		e.layoutTree(column)
	}
	if measurements != 2 || math.Abs(e.getView(label).Frame[1]-initialY-16) > 1e-7 {
		t.Fatalf("invalidation measured %d times, following label y=%v (was %v)", measurements, e.getView(label).Frame[1], initialY)
	}
}

func TestVerticalStackFitsMovingForwardedBaseline(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	stack := rt.AllocHostObj("UIStackView", nil)
	rt.RegisterHostClass("ReviewBaselineWrapper", "UIView")
	label := rt.AllocHostObj("UILabel", nil)
	rt.AddMethod("ReviewBaselineWrapper", "viewForLastBaselineLayout", func(rt *objc.Runtime, self uint64, _ string) { rt.CPU.X[0] = label })
	wrapper := rt.AllocHostObj("ReviewBaselineWrapper", nil)
	other := rt.AllocHostObj("UILabel", nil)
	msg(label, "setText:", rt.MakeNSString("Top"))
	msg(other, "setText:", rt.MakeNSString("Bottom"))
	msg(wrapper, "addSubview:", label)
	msg(label, "setTranslatesAutoresizingMaskIntoConstraints:", 0)
	rt.CPU.SetD(0, 10)
	msg(msg(msg(label, "heightAnchor"), "constraintEqualToConstant:"), "setActive:", 1)
	msg(msg(msg(label, "bottomAnchor"), "constraintEqualToAnchor:", msg(wrapper, "bottomAnchor")), "setActive:", 1)
	rt.WriteRectRegs(0, 0, 100, 20)
	msg(wrapper, "setFrame:")
	msg(stack, "addArrangedSubview:", wrapper)
	msg(stack, "addArrangedSubview:", other)
	msg(stack, "setAxis:", 1)
	msg(stack, "setDistribution:", 1)
	msg(stack, "setBaselineRelativeArrangement:", 1)
	rt.CPU.SetD(0, 30)
	msg(stack, "setSpacing:")
	rt.WriteRectRegs(0, 0, 100, 90)
	msg(stack, "setFrame:")
	e.layoutTree(e.getView(stack))
	a, l, b := e.getView(wrapper).Frame, e.getView(label).Frame, e.getView(other).Frame
	if math.Abs(b[1]+b[3]-90) > 1e-7 {
		t.Fatalf("equal-height children do not fill stack: wrapper=%v its bottom-aligned label=%v second label=%v stack height=90", a, l, b)
	}
}

func TestVerticalStackIgnoresCustomGapAfterLastView(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	stack := rt.AllocHostObj("UIStackView", nil)
	a := rt.AllocHostObj("UILabel", nil)
	b := rt.AllocHostObj("UILabel", nil)
	msg(a, "setText:", rt.MakeNSString("First\nSecond"))
	msg(a, "setNumberOfLines:", 0)
	msg(b, "setText:", rt.MakeNSString("Third"))
	for _, ptr := range []uint64{a, b} {
		msg(stack, "addArrangedSubview:", ptr)
	}
	msg(stack, "setAxis:", 1)
	msg(stack, "setDistribution:", 2)
	msg(stack, "setBaselineRelativeArrangement:", 1)
	rt.CPU.SetD(0, stackSpacingSystem)
	msg(stack, "setSpacing:")
	rt.WriteRectRegs(0, 0, 100, 90)
	msg(stack, "setFrame:")
	e.layoutTree(e.getView(stack))
	before := e.getView(a).Frame
	rt.CPU.SetD(0, 30)
	msg(stack, "setCustomSpacing:afterView:", b)
	e.layoutTree(e.getView(stack))
	if after := e.getView(a).Frame; before != after {
		t.Fatalf("custom gap after last arranged view alters earlier geometry, before=%v after=%v", before, after)
	}
}
