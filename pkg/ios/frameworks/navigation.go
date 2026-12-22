package frameworks

import (
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func (vc *UIVCData) topChild() uint64 {
	if n := len(vc.Children); n > 0 {
		return vc.Children[n-1]
	}
	return 0
}

func (e *Env) registerNavigationController() {
	rt := e.RT
	const cls = "UINavigationController"
	rt.AddMethod(cls, "initWithRootViewController:", func(rt *objc.Runtime, self uint64, sel string) {
		if root := rt.CPU.X[2]; root != 0 && root != self && !e.isNavigationController(root) && !e.isTabBarController(root) {
			child := e.getVC(root)
			if child.NavVC == 0 && child.TabVC == 0 && child.Presenting == 0 {
				e.getVC(self).Children = []uint64{root}
				child.NavVC = self
			}
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod(cls, "loadView", func(rt *objc.Runtime, self uint64, sel string) {
		nav := e.getVC(self)
		if nav.View == 0 {
			w, h, _ := e.screenSize()
			rt.WriteRectRegs(0, 0, w, h)
			nav.View = rt.CallObjC(rt.AllocHostObj("UIView", nil), "initWithFrame:")
			e.getView(nav.View).OwnerVC = self
			if top := nav.topChild(); top != 0 {
				e.mountNavigationView(nav, top)
			}
		}
	})
	rt.AddMethod(cls, "topViewController", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getVC(self).topChild()
	})
	rt.AddMethod(cls, "visibleViewController", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getVC(self).topChild()
		if presented := e.presentedOnChain(self); presented != 0 {
			rt.CPU.X[0] = presented
		}
	})
	rt.AddMethod(cls, "viewControllers", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.MakeNSArray(e.getVC(self).Children)
	})
	for _, selector := range []string{"setViewControllers:", "setViewControllers:animated:"} {
		rt.AddMethod(cls, selector, func(rt *objc.Runtime, self uint64, sel string) {
			var animated uint64
			if sel == "setViewControllers:animated:" {
				animated = rt.CPU.X[3]
			}
			e.replaceNavigationStack(self, e.ReadNSArray(rt.CPU.X[2]), animated)
		})
	}
	rt.AddMethod(cls, "pushViewController:animated:", func(rt *objc.Runtime, self uint64, _ string) {
		nav := e.getVC(self)
		next, animated := rt.CPU.X[2], rt.CPU.X[3]
		if next == 0 || next == self || e.controllerTransition || e.getVC(next).NavVC != 0 {
			return
		}
		e.replaceNavigationStack(self, append(slices.Clone(nav.Children), next), animated)
	})
	rt.AddMethod(cls, "popViewControllerAnimated:", func(rt *objc.Runtime, self uint64, _ string) {
		stack, animated := e.getVC(self).Children, rt.CPU.X[2]
		rt.CPU.X[0] = 0
		if len(stack) > 1 && e.replaceNavigationStack(self, stack[:len(stack)-1], animated) {
			rt.CPU.X[0] = stack[len(stack)-1]
		}
	})
	for _, selector := range []string{"popToViewController:animated:", "popToRootViewControllerAnimated:"} {
		rt.AddMethod(cls, selector, func(rt *objc.Runtime, self uint64, sel string) {
			stack := e.getVC(self).Children
			index, animated := 0, rt.CPU.X[2]
			if sel == "popToViewController:animated:" {
				index, animated = slices.Index(stack, rt.CPU.X[2]), rt.CPU.X[3]
			}
			rt.CPU.X[0] = 0
			if index >= 0 && index < len(stack)-1 && e.replaceNavigationStack(self, stack[:index+1], animated) {
				rt.CPU.X[0] = e.MakeNSArray(stack[index+1:])
			}
		})
	}
	rt.AddMethod(cls, "navigationBar", func(rt *objc.Runtime, self uint64, sel string) {
		nav := e.getVC(self)
		if nav.navigationBar == 0 {
			nav.navigationBar = rt.AllocHostObj("UINavigationBar", nil)
			bar := e.getView(nav.navigationBar)
			bar.OwnerVC = self
			bar.Superview = nav.View
			e.syncNavigationBarFrame(nav)
		}
		rt.CPU.X[0] = nav.navigationBar
	})
	for _, selector := range []string{"setNavigationBarHidden:", "setNavigationBarHidden:animated:"} {
		rt.AddMethod(cls, selector, func(rt *objc.Runtime, self uint64, sel string) {
			nav := e.getVC(self)
			hidden := rt.CPU.X[2] != 0
			if nav.navigationBarHidden == hidden {
				return
			}
			nav.navigationBarHidden = hidden
			e.syncNavigationBarFrame(nav)
			if nav.View != 0 {
				navView := e.getView(nav.View)
				e.resizeControllerView(self, navView.Frame)
				e.notifySafeAreaChanges(navView)
			}
		})
	}
	rt.AddMethod(cls, "isNavigationBarHidden", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(e.getVC(self).navigationBarHidden)
	})
}

func (e *Env) mountNavigationView(nav *UIVCData, vc uint64) *UIViewNode {
	view := e.RT.CallObjC(vc, "view")
	v, container := e.getView(view), e.getView(nav.View)
	e.syncNavigationBarFrame(nav)
	contentFrame := e.navigationContentFrame(nav, [4]float64{container.Bounds[0], container.Bounds[1], container.Frame[2], container.Frame[3]})
	e.resizeControllerView(vc, contentFrame)
	e.RT.CallObjC(nav.View, "addSubview:", view)
	return v
}

func (e *Env) resizeControllerView(vc uint64, frame [4]float64) {
	if v := e.getView(e.getVCView(vc)); v != nil {
		v.Frame = frame
		v.Bounds[2], v.Bounds[3] = frame[2], frame[3]
		if e.isNavigationController(vc) {
			nav := e.getVC(vc)
			e.syncNavigationBarFrame(nav)
			childFrame := e.navigationContentFrame(nav, [4]float64{v.Bounds[0], v.Bounds[1], frame[2], frame[3]})
			e.resizeControllerView(nav.topChild(), childFrame)
		} else if e.isTabBarController(vc) {
			e.layoutTabContent(e.getVC(vc), frame)
		}
	}
}

func (e *Env) mountWindowController(window, vc uint64) {
	w := e.getView(window)
	view := e.RT.CallObjC(vc, "view")
	e.resizeControllerView(vc, [4]float64{w.Bounds[0], w.Bounds[1], w.Frame[2], w.Frame[3]})
	e.RT.CallObjC(window, "addSubview:", view)
	e.notifySafeAreaChanges(w)
}

func (e *Env) replaceNavigationStack(owner uint64, stack []uint64, animated uint64) bool {
	nav := e.getVC(owner)
	if len(stack) == 0 || e.controllerTransition || slices.Equal(stack, nav.Children) {
		return false
	}
	seen := make(map[uint64]bool, len(stack))
	for _, ptr := range stack {
		if ptr == 0 || ptr == owner || seen[ptr] || e.isNavigationController(ptr) || e.isTabBarController(ptr) {
			return false
		}
		child := e.getVC(ptr)
		if child.Presenting != 0 || child.TabVC != 0 || (child.NavVC != 0 && child.NavVC != owner) {
			return false
		}
		seen[ptr] = true
	}
	oldStack, previous := nav.Children, nav.topChild()
	if previous != 0 && !seen[previous] && e.getVC(previous).PresentedVC != 0 {
		return false
	}
	nav.Children = slices.Clone(stack)
	next := nav.topChild()
	for _, ptr := range nav.Children {
		e.getVC(ptr).NavVC = owner
	}
	unlinkOld := func() {
		for _, removed := range oldStack {
			if !seen[removed] {
				e.getVC(removed).NavVC = 0
				e.navigationMemory.removed++
			}
		}
	}
	if nav.View != 0 && previous != next {
		mount := func() {
			if view := e.getVCView(previous); view != 0 {
				e.RT.CallObjC(view, "removeFromSuperview")
			}
			if tab := nav.TabVC; tab != 0 {
				vc := e.getVC(tab)
				if vc.tabs().selected == owner && vc.View != 0 {
					e.layoutTabContent(vc, e.getView(vc.View).Frame)
				}
			}
			e.mountNavigationView(nav, next)
			e.notifySafeAreaChanges(e.getView(nav.View))
			unlinkOld()
		}
		if nav.Appeared {
			e.transitionControllers(previous, next, animated, mount)
		} else {
			mount()
		}
	} else {
		unlinkOld()
	}
	return true
}

func (e *Env) visibleNavigationController() uint64 {
	root := e.visibleControllerRoot()
	if e.isTabBarController(root) {
		root = e.getVC(root).tabs().selected
	}
	if e.isNavigationController(root) {
		return root
	}
	return 0
}

func (e *Env) canNavigateBack() bool {
	nav := e.visibleNavigationController()
	return nav != 0 && e.ActiveAlert == 0 && !e.controllerTransition && len(e.getVC(nav).Children) > 1
}

// NavigateBack uses the same lifecycle callbacks as a guest-initiated pop.
func (e *Env) NavigateBack() {
	e.beginNavigationInput()
	defer e.finishNavigationInput()
	if e.canNavigateBack() {
		e.RT.CallObjC(e.visibleNavigationController(), "popViewControllerAnimated:", 1)
		e.RT.DrainQueues(2000)
		if e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
	}
}
