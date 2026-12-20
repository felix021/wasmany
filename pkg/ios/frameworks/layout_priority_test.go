package frameworks

import (
	"math"
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestPriorityBoundsKeepSlackAvailable(t *testing.T) {
	solver := priorityLayoutSolver{
		basis: make(layoutBasis, 2), working: make(layoutBasis, 2),
		values: []float64{80, 100}, trial: make([]float64, 2),
	}
	solver.basis.insert(layoutRow{map[int]float64{0: 1, 1: 1}, 180})
	solver.apply(prioritizedLayoutRow{layoutRow{map[int]float64{0: 1}, 100}, 900, 1})
	if math.Abs(solver.values[0]-100) > layoutTolerance {
		t.Fatalf("did not enforce stronger minimum: %v", solver.values)
	}
	solver.apply(prioritizedLayoutRow{layoutRow{map[int]float64{0: 1}, 140}, 850, -1})
	solver.apply(prioritizedLayoutRow{layoutRow{map[int]float64{1: 1}, 50}, 500, -1})
	if math.Abs(solver.values[0]-130) > layoutTolerance || math.Abs(solver.values[1]-50) > layoutTolerance {
		t.Fatalf("first minimum was incorrectly frozen as an equality: %v", solver.values)
	}
	solver.apply(prioritizedLayoutRow{layoutRow{map[int]float64{1: 1}, 20}, 400, 0})
	if math.Abs(solver.values[0]-140) > layoutTolerance || math.Abs(solver.values[1]-40) > layoutTolerance {
		t.Fatalf("weaker equality did not stop at stronger maximum: %v", solver.values)
	}
}

func TestUIKitContentPrioritySelectors(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	label := rt.AllocHostObj("UILabel", nil)
	rt.CallObjC(label, "setText:", rt.MakeNSString("Title"))
	if got := rt.CallCGSize(label, "intrinsicContentSize"); got[0] <= 0 || got[1] <= 0 {
		t.Fatalf("UILabel should have intrinsic dimensions: %v", got)
	}
	rt.CPU.SetS(0, 835.5)
	rt.CallObjC(label, "setContentCompressionResistancePriority:forAxis:", 1)
	v := e.getView(label)
	if v.compression(0) != 750 || v.compression(1) != 835.5 || v.hugging(1) != 250 {
		t.Fatalf("setting vertical compression changed the wrong priority: %+v", v.contentLayout)
	}
}

func TestUIKitLabelContentChangesReflow(t *testing.T) {
	e, root, _, _ := layoutScene()
	rt := e.RT
	left, right := rt.AllocHostObj("UILabel", nil), rt.AllocHostObj("UILabel", nil)
	for _, label := range []uint64{left, right} {
		rt.WriteRectRegs(0, 0, 15, 28)
		rt.CallObjC(label, "initWithFrame:")
		rt.CallObjC(label, "setTranslatesAutoresizingMaskIntoConstraints:", 0)
		rt.CallObjC(root, "addSubview:", label)
	}
	rt.CallObjC(left, "setText:", rt.MakeNSString("Item"))
	rt.CallObjC(right, "setText:", rt.MakeNSString("Price"))
	for _, priority := range []struct {
		view     uint64
		selector string
		priority float32
	}{
		{left, "setContentHuggingPriority:forAxis:", 800},
		{right, "setContentHuggingPriority:forAxis:", 200},
		{left, "setContentCompressionResistancePriority:forAxis:", 900},
		{right, "setContentCompressionResistancePriority:forAxis:", 300},
	} {
		rt.CPU.SetS(0, priority.priority)
		rt.CallObjC(priority.view, priority.selector, 0)
	}
	edge := func(from uint64, a string, to uint64, b string, gap float64) uint64 {
		first, second := rt.CallObjC(from, a+"Anchor"), rt.CallObjC(to, b+"Anchor")
		rt.CPU.SetD(0, gap)
		return rt.CallObjC(first, "constraintEqualToAnchor:constant:", second)
	}
	rt.CallObjC(rt.Classes["NSLayoutConstraint"].Addr, "activateConstraints:", e.MakeNSArray([]uint64{
		edge(left, "leading", root, "leading", 20), edge(right, "leading", left, "trailing", 8),
		edge(right, "trailing", root, "trailing", -20),
	}))
	check := func(wantWidth float64) {
		t.Helper()
		rt.CallObjC(root, "layoutIfNeeded")
		a, b := e.getView(left).Frame, e.getView(right).Frame
		if math.Abs(a[2]-wantWidth) > 0.0001 || math.Abs(b[0]-a[0]-a[2]-8) > 0.0001 || math.Abs(b[0]+b[2]-380) > 0.0001 {
			t.Fatalf("title frame %v and detail frame %v for width %v", a, b, wantWidth)
		}
	}
	check(40.8)
	rt.CallObjC(right, "setText:", rt.MakeNSString("A much longer detail that exceeds the space available in the row"))
	check(40.8)
	rt.CPU.SetD(0, 34)
	font := rt.CallObjC(rt.Classes["UIFont"].Addr, "systemFontOfSize:")
	rt.CallObjC(left, "setFont:", font)
	check(81.6)
}

func TestIntrinsicContentCacheRespectsManualInvalidation(t *testing.T) {
	e, root, _, _ := layoutScene()
	rt := e.RT
	rt.RegisterHostClass("IntrinsicSizeProbe", "UIView")
	width, calls := 40.0, 0
	rt.AddMethod("IntrinsicSizeProbe", "intrinsicContentSize", func(rt *objc.Runtime, _ uint64, _ string) {
		calls++
		rt.CPU.SetD(0, width)
		rt.CPU.SetD(1, 20)
	})
	child := rt.AllocHostObj("IntrinsicSizeProbe", nil)
	rt.CallObjC(root, "addSubview:", child)
	rt.CallObjC(child, "setTranslatesAutoresizingMaskIntoConstraints:", 0)
	left, right := rt.CallObjC(child, "leadingAnchor"), rt.CallObjC(root, "leadingAnchor")
	constraint := rt.CallObjC(left, "constraintEqualToAnchor:", right)
	rt.CallObjC(constraint, "setActive:", 1)
	container := e.getView(root)
	e.layoutTree(container)
	cache := container.layout
	for range 8 {
		e.layoutTree(container)
	}
	if got := e.getView(child).Frame[2]; got != 40 || calls != 1 {
		t.Fatalf("cached passes produced width %v after %d intrinsic measurements", got, calls)
	}

	width = 72
	rt.CallObjC(child, "invalidateIntrinsicContentSize")
	e.layoutTree(container)
	if got := e.getView(child).Frame[2]; got != width || calls != 2 || container.layout != cache {
		t.Fatalf("manual invalidation produced width %v after %d measurements or rebuilt the scope", got, calls)
	}
}

func sdkLayoutPriority(t testing.TB) *Env {
	t.Helper()
	filename := os.Getenv("WASMANY_IOS_LAYOUT_PRIORITY_IPA")
	if filename == "" {
		t.Skip("set WASMANY_IOS_LAYOUT_PRIORITY_IPA to an IPA built by mobile/tests/layout-priority/ios/build.sh")
	}
	ipa, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	return bootSDKIPA(t, ipa, nil)
}

func TestSDKLayoutContentPriorities(t *testing.T) {
	e := sdkLayoutPriority(t)
	verify := func(status string, leftText string, rowLeft, rowRight, stackLeft, stackRight float64) *UISnapshotNode {
		t.Helper()
		root := e.ExportUI().Root
		if root == nil {
			t.Fatal("missing layout window")
		}
		if label, _ := findTaskNode(root, "UILabel", status); label == nil {
			if actual, _ := findTaskNode(root, "UILabel", ""); actual != nil {
				t.Fatalf("actual SDK layout %q, want %q", actual.Text, status)
			}
			t.Fatalf("missing SDK status %q", status)
		}
		var sizes [4]float64
		for i, y := range []float64{80, 136} {
			row := root.Children[i+1]
			if row.Y != y || len(row.Children) != 2 || row.Children[0].Text != leftText ||
				math.Abs(row.Children[1].X-row.Children[0].W-8) > 0.0001 {
				t.Fatalf("layout row %d did not preserve its content and spacing: %+v", i, row)
			}
			sizes[2*i], sizes[2*i+1] = row.Children[0].W, row.Children[1].W
		}
		for i, want := range [4]float64{rowLeft, rowRight, stackLeft, stackRight} {
			if math.Abs(sizes[i]-want) > 0.0001 {
				t.Fatalf("SDK geometry %v differs from status %q", sizes, status)
			}
		}
		return root
	}
	tap := func(root *UISnapshotNode, name string) {
		t.Helper()
		button, _ := findTaskNode(root, "UIButton", name)
		if button == nil || !e.TapView(button.Ptr) {
			t.Fatalf("cannot tap %q", name)
		}
	}
	root := verify("Row 162/70  Stack 162/70", "Left", 162, 70, 162, 70)
	tap(root, "Grow content")
	root = verify("Row 110/70  Stack 110/70", "Left expands", 110, 70, 110, 70)
	tap(root, "Swap priority")
	root = verify("Row 140/40  Stack 140/40", "Left expands", 140, 40, 140, 40)
	tap(root, "Raise width rule")
	verify("Row 130/50  Stack 140/40", "Left expands", 130, 50, 140, 40)
}

func BenchmarkSDKLayoutContentPriorities(b *testing.B) {
	e := sdkLayoutPriority(b)
	root := e.getView(e.KeyWindow)
	b.ReportAllocs()
	for b.Loop() {
		e.layoutTree(root)
	}
}
