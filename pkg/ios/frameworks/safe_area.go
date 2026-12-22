package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

const (
	deviceTopSafeArea    = 47.0
	deviceBottomSafeArea = 34.0
	navBarHeight         = 44.0
)

func (e *Env) navigationBarTopSafe(navView *UIViewNode) float64 {
	if navView == nil {
		return 0
	}
	insets := e.viewSafeAreaInsets(navView)
	return insets[0]
}

func (e *Env) navigationContentFrame(nav *UIVCData, container [4]float64) [4]float64 {
	if nav == nil || nav.navigationBarHidden || !nav.navBarOpaque {
		return container
	}
	topOffset := navBarHeight
	if navView := e.getView(nav.View); navView != nil {
		topOffset += e.navigationBarTopSafe(navView)
	}
	return [4]float64{
		container[0],
		container[1] + topOffset,
		container[2],
		max(0, container[3]-topOffset),
	}
}

func (e *Env) syncNavigationBarFrame(nav *UIVCData) {
	if nav == nil || nav.navigationBar == 0 || nav.View == 0 {
		return
	}
	bar := e.getView(nav.navigationBar)
	container := e.getView(nav.View)
	if bar == nil || container == nil {
		return
	}
	top := e.navigationBarTopSafe(container)
	bar.Hidden = nav.navigationBarHidden
	bar.Frame = [4]float64{container.Bounds[0], container.Bounds[1] + top, container.Frame[2], navBarHeight}
	bar.Bounds = [4]float64{0, 0, bar.Frame[2], bar.Frame[3]}
}

func (e *Env) isInsideNavigationOrTab(view *UIViewNode) bool {
	for cur, depth := view, 0; cur != nil && depth < 128; depth++ {
		if vcPtr := cur.OwnerVC; vcPtr != 0 {
			vc := e.getVC(vcPtr)
			if vc.NavVC != 0 || vc.TabVC != 0 || e.isNavigationController(vcPtr) || e.isTabBarController(vcPtr) {
				return true
			}
		}
		if cur.Superview == 0 {
			break
		}
		cur = e.getView(cur.Superview)
	}
	return false
}

// viewSafeAreaInsets computes UIKit safeAreaInsets (top, left, bottom, right)
// for view, combining UIWindow device safe areas, UINavigationBar (44pt when
// visible and translucent), UITabBar (49pt when visible), and ancestor
// UIViewController.additionalSafeAreaInsets.
func (e *Env) viewSafeAreaInsets(view *UIViewNode) scrollInsets {
	if view == nil {
		return scrollInsets{}
	}
	var chain []*UIViewNode
	for cur, depth := view, 0; cur != nil && depth < 128; depth++ {
		chain = append(chain, cur)
		if cur.Superview == 0 {
			break
		}
		cur = e.getView(cur.Superview)
	}
	root := chain[len(chain)-1]
	inWindow := e.RT.IsKindOfClass(root.Ptr, e.RT.Classes["UIWindow"])
	if !inWindow && len(chain) == 1 && root.OwnerVC == 0 {
		return scrollInsets{}
	}

	rb := root.visualBounds()
	rootW, rootH := rb[2], rb[3]
	if rootW <= 0 {
		rootW = root.Frame[2]
	}
	if rootH <= 0 {
		rootH = root.Frame[3]
	}
	sTop, sLeft, sBottom, sRight := 0.0, 0.0, rootH, rootW
	if inWindow {
		sTop = deviceTopSafeArea
		sBottom = max(0, rootH-deviceBottomSafeArea)
	}

	for idx := len(chain) - 1; idx >= 0; idx-- {
		anc := chain[idx]
		ab := anc.visualBounds()
		ancRect := e.viewToWindow(anc.Ptr).rect(ab[0], ab[1], ab[2], ab[3])
		vcPtr := anc.OwnerVC
		if vcPtr == 0 {
			continue
		}
		vc := e.getVC(vcPtr)
		if e.isTabBarController(vcPtr) && !e.tabBarHidden(vc) {
			isBar := vc.tab != nil && vc.tab.bar != 0 && (view.Ptr == vc.tab.bar || idx > 0 && chain[idx-1].Ptr == vc.tab.bar)
			if !isBar {
				sBottom = min(sBottom, ancRect[1]+ancRect[3]-tabBarHeight)
			}
		}
		if vc.NavVC != 0 && anc.Ptr == vc.View {
			nav := e.getVC(vc.NavVC)
			if !nav.navigationBarHidden && !nav.navBarOpaque {
				navStart := ancRect[1]
				if navView := e.getView(nav.View); navView != nil {
					nb := navView.visualBounds()
					navStart = e.viewToWindow(nav.View).rect(nb[0], nb[1], nb[2], nb[3])[1]
				}
				sTop = max(sTop, max(sTop, navStart)+navBarHeight)
			}
		}
		if add := vc.additionalSafeInsets; add != (scrollInsets{}) && anc.Ptr == vc.View {
			sTop = max(sTop, max(sTop, ancRect[1])+add[0])
			sLeft = max(sLeft, max(sLeft, ancRect[0])+add[1])
			sBottom = min(sBottom, min(sBottom, ancRect[1]+ancRect[3])-add[2])
			sRight = min(sRight, min(sRight, ancRect[0]+ancRect[2])-add[3])
		}
	}

	vb := view.visualBounds()
	rect := e.viewToWindow(view.Ptr).rect(vb[0], vb[1], vb[2], vb[3])
	return scrollInsets{
		max(0, min(rect[3], sTop-rect[1])),
		max(0, min(rect[2], sLeft-rect[0])),
		max(0, min(rect[3], (rect[1]+rect[3])-sBottom)),
		max(0, min(rect[2], (rect[0]+rect[2])-sRight)),
	}
}

func (e *Env) notifySafeAreaChanges(root *UIViewNode) {
	if root == nil || e.RT == nil {
		return
	}
	rt := e.RT
	baseViewMethod := rt.LookupMethod(rt.Classes["UIView"], "safeAreaInsetsDidChange")
	baseVCMethod := rt.LookupMethod(rt.Classes["UIViewController"], "viewSafeAreaInsetsDidChange")

	var walk func(v *UIViewNode, depth int)
	walk = func(v *UIViewNode, depth int) {
		if v == nil || depth > 128 {
			return
		}
		viewMethod := rt.LookupMethod(rt.GetObjectClass(v.Ptr), "safeAreaInsetsDidChange")
		hasViewHook := viewMethod != nil && viewMethod != baseViewMethod
		hasVCHook := false
		if v.OwnerVC != 0 {
			vc := e.getVC(v.OwnerVC)
			if vc.View == v.Ptr && vc.ViewLoaded {
				vcMethod := rt.LookupMethod(rt.GetObjectClass(v.OwnerVC), "viewSafeAreaInsetsDidChange")
				hasVCHook = vcMethod != nil && vcMethod != baseVCMethod
			}
		}
		isScroll := e.isOrdinaryScrollView(v.Ptr)
		if hasViewHook || hasVCHook || isScroll || v.hasSafeInsets {
			cur := e.viewSafeAreaInsets(v)
			changed := cur != v.lastSafeInsets
			if !v.hasSafeInsets {
				changed = cur != (scrollInsets{})
			}
			v.lastSafeInsets = cur
			v.hasSafeInsets = true
			if changed {
				if hasViewHook {
					rt.CallObjC(v.Ptr, "safeAreaInsetsDidChange")
				}
				if hasVCHook {
					rt.CallObjC(v.OwnerVC, "viewSafeAreaInsetsDidChange")
				}
			}
		}
		if isScroll {
			e.reconcileScrollAdjustedInsets(v)
		}
		if len(v.Subviews) > 0 {
			children := append([]uint64(nil), v.Subviews...)
			for _, child := range children {
				walk(e.getView(child), depth+1)
			}
		}
	}
	walk(root, 0)
}

func (e *Env) registerSafeAreaMethods() {
	rt := e.RT
	rt.AddMethod("UIView", "safeAreaInsets", func(rt *objc.Runtime, self uint64, _ string) {
		i := e.viewSafeAreaInsets(e.getView(self))
		rt.WriteRectRegs(i[0], i[1], i[2], i[3])
	})
	rt.AddMethod("UIView", "safeAreaInsetsDidChange", func(rt *objc.Runtime, self uint64, _ string) {})

	rt.AddMethod("UIViewController", "additionalSafeAreaInsets", func(rt *objc.Runtime, self uint64, _ string) {
		i := e.getVC(self).additionalSafeInsets
		rt.WriteRectRegs(i[0], i[1], i[2], i[3])
	})
	rt.AddMethod("UIViewController", "setAdditionalSafeAreaInsets:", func(rt *objc.Runtime, self uint64, _ string) {
		top, left, bottom, right := rt.ReadRectRegs()
		next := scrollInsets{top, left, bottom, right}
		for _, val := range next {
			if !finiteScrollValue(val) {
				return
			}
		}
		vc := e.getVC(self)
		if vc.additionalSafeInsets == next {
			return
		}
		vc.additionalSafeInsets = next
		if vc.View != 0 {
			e.notifySafeAreaChanges(e.getView(vc.View))
		}
	})
	rt.AddMethod("UIViewController", "viewSafeAreaInsetsDidChange", func(rt *objc.Runtime, self uint64, _ string) {})

	rt.AddMethod("UINavigationBar", "isTranslucent", func(rt *objc.Runtime, self uint64, _ string) {
		bar := e.getView(self)
		if bar != nil && bar.OwnerVC != 0 {
			rt.CPU.X[0] = boolInt(!e.getVC(bar.OwnerVC).navBarOpaque)
			return
		}
		rt.CPU.X[0] = boolInt(rt.EnsureHostObj(self).Props["opaque"] == 0)
	})
	rt.AddMethod("UINavigationBar", "setTranslucent:", func(rt *objc.Runtime, self uint64, _ string) {
		opaque := rt.CPU.X[2] == 0
		rt.EnsureHostObj(self).Props["opaque"] = boolInt(opaque)
		bar := e.getView(self)
		if bar == nil || bar.OwnerVC == 0 {
			return
		}
		navPtr := bar.OwnerVC
		nav := e.getVC(navPtr)
		if nav.navBarOpaque == opaque {
			return
		}
		nav.navBarOpaque = opaque
		if nav.View != 0 {
			navView := e.getView(nav.View)
			e.resizeControllerView(navPtr, navView.Frame)
			e.notifySafeAreaChanges(navView)
		}
	})
}
