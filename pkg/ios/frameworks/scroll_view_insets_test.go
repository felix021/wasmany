package frameworks

import "testing"

func TestScrollViewAdjustedSafeInsets(t *testing.T) {
	e, window, _, _ := layoutScene()
	rt := e.RT
	view := rt.AllocHostObj("UIScrollView", nil)
	rt.WriteRectRegs(0, 0, 390, 800)
	rt.CallObjC(view, "initWithFrame:")
	rt.CallObjC(window, "addSubview:", view)
	rt.CPU.SetD(0, 390)
	rt.CPU.SetD(1, 900)
	rt.CallObjC(view, "setContentSize:")
	rt.WriteRectRegs(5, 7, 11, 13)
	rt.CallObjC(view, "setContentInset:")

	scroll := e.getView(view)
	check := func(behavior uint64, want scrollInsets, min, max [2]float64) {
		t.Helper()
		rt.CallObjC(view, "setContentInsetAdjustmentBehavior:", behavior)
		got := e.adjustedScrollInsets(scroll, e.scrollContentSize(scroll))
		snap := e.scrollViewSnapshot(scroll)
		if got != want || snap.Min != min || snap.Max != max {
			t.Fatalf("behavior=%d inset=%v min=%v max=%v", behavior, got, snap.Min, snap.Max)
		}
	}
	// Window height is 800; the view intersects both vertical safe areas.
	check(scrollInsetAutomatic, scrollInsets{52, 7, 45, 13}, [2]float64{-7, -52}, [2]float64{13, 145})
	check(scrollInsetNever, scrollInsets{5, 7, 11, 13}, [2]float64{-7, -5}, [2]float64{13, 111})

	// A short view intersects the top safe area. Never and scrollableAxes
	// preserve explicit insets when its content fits, while Always applies both.
	rt.WriteRectRegs(0, 30, 390, 300)
	rt.CallObjC(view, "setFrame:")
	rt.CPU.SetD(0, 100)
	rt.CPU.SetD(1, 100)
	rt.CallObjC(view, "setContentSize:")
	check(scrollInsetScrollableAxes, scrollInsets{5, 7, 11, 13}, [2]float64{-7, -5}, [2]float64{-7, -5})
	check(scrollInsetAlways, scrollInsets{22, 7, 11, 13}, [2]float64{-7, -22}, [2]float64{-7, -22})
}
