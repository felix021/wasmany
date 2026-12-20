package frameworks

import "testing"

func TestWindowBoundsSizeNavigationAndModals(t *testing.T) {
	e, window, _, _ := layoutScene()
	rt := e.RT
	e.SetLogicalViewport(340, 592, 3, false)
	newNav := func() (uint64, uint64) {
		vc := rt.AllocHostObj("UIViewController", nil)
		nav := rt.CallObjC(rt.AllocHostObj("UINavigationController", nil), "initWithRootViewController:", vc)
		return nav, vc
	}
	root, first := newNav()
	rt.CallObjC(window, "setRootViewController:", root)
	rt.CallObjC(window, "makeKeyAndVisible")
	assertSize := func(w, h float64, controllers ...uint64) {
		t.Helper()
		for _, ptr := range controllers {
			view := e.getView(e.getVC(ptr).View)
			if view == nil || view.Frame != [4]float64{0, 0, w, h} || view.Bounds[2] != w || view.Bounds[3] != h {
				t.Fatalf("controller %#x did not match its window (%g×%g): %+v", ptr, w, h, view)
			}
		}
	}
	assertSize(400, 800, root, first)
	modal, second := newNav()
	rt.CallObjC(modal, "setModalPresentationStyle:", 0)
	rt.CallObjC(first, "presentViewController:animated:completion:", modal, 0, 0)
	assertSize(400, 800, modal, second)
	e.SetLogicalViewport(320, 700, 2, true)
	assertSize(320, 700, root, first, modal, second)

	rt.CallObjC(second, "presentViewController:animated:completion:", root, 0, 0)
	if e.PresentedVC != modal {
		t.Fatal("presenting a controller already attached to the same window corrupted the chain")
	}
	replacement, _ := newNav()
	rt.CallObjC(window, "setRootViewController:", replacement)
	if e.PresentedVC != 0 || e.getVC(modal).Presenting != 0 || e.getView(e.getVC(modal).View).Superview != 0 {
		t.Fatal("replacing the root left a modal attached")
	}
}

func TestHostedAndGuestAlertReleasePresentationBeforeAction(t *testing.T) {
	e, window, _, _ := layoutScene()
	rt := e.RT
	owner := rt.AllocHostObj("UIViewController", nil)
	rt.CallObjC(window, "setRootViewController:", owner)
	rt.CallObjC(window, "makeKeyAndVisible")

	for _, hosted := range []bool{true, false} {
		didRun := false
		action := rt.AllocHostObj("UIAlertAction", &UIAlertActionData{
			Title: "OK",
			HostFn: func() {
				didRun = true
				if e.ActiveAlert != 0 || e.getVC(owner).PresentedVC != 0 {
					t.Fatal("alert still occupied its presentation while invoking its action")
				}
			},
		})
		alert := rt.AllocHostObj("UIAlertController", &UIVCData{AlertActions: []uint64{action}})
		if hosted {
			e.ActiveAlert = alert
		} else {
			rt.CallObjC(owner, "presentViewController:animated:completion:", alert, 0, 0)
		}
		if !e.TapAlertAction(0, "") || !didRun {
			t.Fatalf("hosted=%v: alert action was not delivered", hosted)
		}
	}
}
