package frameworks

import (
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type presentationState struct {
	videoURL, webURL, webHTML, webBase string
	webView                            uint64
	videoEnded                         bool
}

func (e *Env) readPresentationMedia() presentationState {
	return presentationState{
		videoURL: e.ActiveVideoURL, videoEnded: e.VideoEnded,
		webURL: e.ActiveWebURL, webHTML: e.ActiveWebHTML, webBase: e.ActiveWebBase,
		webView: e.ActiveWebView,
	}
}

func (e *Env) setPresentationMedia(s presentationState) {
	e.ActiveVideoURL, e.VideoEnded = s.videoURL, s.videoEnded
	e.ActiveWebURL, e.ActiveWebHTML, e.ActiveWebBase = s.webURL, s.webHTML, s.webBase
	e.ActiveWebView = s.webView
}

func (e *Env) isNavigationController(ptr uint64) bool {
	return ptr != 0 && e.RT.IsKindOfClass(ptr, e.RT.Classes["UINavigationController"])
}

func (e *Env) isAlertController(ptr uint64) bool {
	return ptr != 0 && e.RT.IsKindOfClass(ptr, e.RT.Classes["UIAlertController"])
}

func (e *Env) activeControllerChild(ptr uint64, vc *UIVCData) uint64 {
	if vc.tab != nil {
		return vc.tab.selected
	}
	if e.isNavigationController(ptr) {
		return vc.topChild()
	}
	return 0
}

func (e *Env) controllerChain(root uint64) []uint64 {
	var chain []uint64
	for cur := root; cur != 0; cur = e.activeControllerChild(cur, e.getVC(cur)) {
		chain = append(chain, cur)
	}
	return chain
}

func (e *Env) presentedOnChain(root uint64) uint64 {
	var presented uint64
	for ptr := root; ptr != 0; {
		vc := e.getVC(ptr)
		if vc.PresentedVC != 0 {
			presented = vc.PresentedVC
		}
		ptr = e.activeControllerChild(ptr, vc)
	}
	return presented
}

func (e *Env) visibleControllerRoot() uint64 {
	if e.PresentedVC != 0 {
		return e.PresentedVC
	}
	return e.RootVC
}

func (e *Env) canInteractWithView(ptr uint64) bool {
	if e.ActiveAlert != 0 || e.RT.GetHostObj(ptr) == nil {
		return false
	}
	root := e.getVCView(e.PresentedVC)
	if root == 0 && e.RootVC != 0 {
		root = e.KeyWindow
	}
	if root == 0 {
		return true
	}
	for p := ptr; p != 0; p = e.getView(p).Superview {
		if p == root {
			return true
		}
	}
	return false
}

func (e *Env) updatePresentedControllers() {
	previous := e.ActiveAlert
	e.PresentedVC, e.ActiveAlert = 0, 0
	for root := e.RootVC; root != 0; {
		presented := e.presentedOnChain(root)
		if presented == 0 {
			return
		}
		if e.isAlertController(presented) {
			if previous != presented {
				e.alertSerial++
			}
			e.ActiveAlert = presented
			return
		}
		e.PresentedVC = presented
		root = presented
	}
}

// transitionControllers sends "will" callbacks before moving the views and
// lays out the new hierarchy before delivering "did" callbacks.
func (e *Env) transitionControllers(leaving, entering uint64, animated uint64, move func()) {
	e.controllerTransition = true
	rt := e.RT
	if entering != 0 {
		rt.CallObjC(entering, "view")
	}
	hide := e.controllerChain(leaving)
	hide = slices.DeleteFunc(hide, func(ptr uint64) bool { return !e.getVC(ptr).Appeared })
	show := e.controllerChain(entering)
	show = slices.DeleteFunc(show, func(ptr uint64) bool { return e.getVC(ptr).Appeared })
	for _, ptr := range hide {
		rt.CallObjC(ptr, "viewWillDisappear:", animated)
	}
	for _, ptr := range show {
		rt.CallObjC(ptr, "viewWillAppear:", animated)
	}
	if move != nil {
		move()
	}
	for _, ptr := range show {
		rt.CallObjC(ptr, "viewWillLayoutSubviews")
	}
	if v := e.getView(e.getVCView(entering)); v != nil && len(show) != 0 {
		e.layoutTree(v)
	}
	for i := len(show) - 1; i >= 0; i-- {
		rt.CallObjC(show[i], "viewDidLayoutSubviews")
	}
	for i := len(hide) - 1; i >= 0; i-- {
		ptr := hide[i]
		e.getVC(ptr).Appeared = false
		rt.CallObjC(ptr, "viewDidDisappear:", animated)
	}
	for _, ptr := range show {
		e.getVC(ptr).Appeared = true
	}
	e.controllerTransition = false
	for i := len(show) - 1; i >= 0; i-- {
		ptr := show[i]
		if e.getVC(ptr).Appeared {
			rt.CallObjC(ptr, "viewDidAppear:", animated)
		}
	}
}

func (e *Env) getVCView(ptr uint64) uint64 {
	if ptr == 0 {
		return 0
	}
	return e.getVC(ptr).View
}

func (e *Env) presentController(presenter, presented, animated, completion uint64) {
	if presented == 0 || presented == e.RootVC || presenter == presented || e.controllerTransition || e.ActiveAlert != 0 {
		return
	}
	visible := e.visibleControllerRoot()
	if !slices.Contains(e.controllerChain(visible), presenter) {
		return
	}
	owner, next := e.getVC(presenter), e.getVC(presented)
	if owner.PresentedVC != 0 || next.Presenting != 0 || next.NavVC != 0 || next.TabVC != 0 || slices.Contains(e.controllerChain(visible), presented) {
		return
	}
	if v := e.getView(next.View); v != nil && v.Superview != 0 {
		return
	}
	owner.PresentedVC, next.Presenting = presented, presenter
	next.presentationBase = visible
	e.updatePresentedControllers()
	if !e.isAlertController(presented) {
		next.presentationMedia = e.readPresentationMedia()
		e.setPresentationMedia(presentationState{})
		var hide uint64
		if next.modalStyle != nil && (*next.modalStyle == 0 || *next.modalStyle == 5) {
			hide = visible
		}
		e.transitionControllers(hide, presented, animated, func() {
			if view := e.getVCView(visible); view != 0 {
				e.endEditingInView(view, true)
			}
			if e.KeyWindow != 0 {
				e.mountWindowController(e.KeyWindow, presented)
			}
		})
	}
	if completion != 0 {
		e.RT.InvokeBlock(completion)
	}
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}

func (e *Env) dismissController(caller, animated, completion uint64, notify bool) bool {
	if caller == 0 || e.controllerTransition {
		return false
	}
	var modal uint64
	for ptr := caller; ptr != 0; ptr = e.controllerParent(ptr) {
		vc := e.getVC(ptr)
		if modal = e.presentedOnChain(ptr); modal != 0 {
			break
		}
		if vc.Presenting != 0 {
			modal = ptr
			break
		}
	}
	if modal == 0 {
		if completion != 0 {
			e.RT.InvokeBlock(completion)
		}
		return false
	}
	first := e.getVC(modal)
	if first.Presenting == 0 {
		return false
	}
	var stack []uint64
	for ptr := modal; ptr != 0; ptr = e.presentedOnChain(ptr) {
		stack = append(stack, ptr)
	}
	returnTo := first.presentationBase
	media := first.presentationMedia
	for i := len(stack) - 1; i >= 0; i-- {
		ptr := stack[i]
		vc := e.getVC(ptr)
		var show uint64
		if i == 0 && !e.isAlertController(ptr) {
			show = returnTo
		}
		e.transitionControllers(ptr, show, animated, func() {
			if view := vc.View; view != 0 {
				e.RT.CallObjC(view, "removeFromSuperview")
			}
			e.getVC(vc.Presenting).PresentedVC = 0
			e.navigationMemory.removed++
			vc.PresentedVC, vc.Presenting, vc.presentationBase = 0, 0, 0
			vc.presentationMedia = presentationState{}
			if i == 0 && !e.isAlertController(ptr) {
				e.setPresentationMedia(media)
			}
			e.updatePresentedControllers()
		})
	}
	if completion != 0 {
		e.RT.InvokeBlock(completion)
	}
	if notify && e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

func (e *Env) registerControllerPresentation() {
	rt := e.RT
	const cls = "UIViewController"
	rt.AddMethod(cls, "setModalPresentationStyle:", func(rt *objc.Runtime, self uint64, _ string) {
		style := int64(rt.CPU.X[2])
		e.getVC(self).modalStyle = &style
	})
	rt.AddMethod(cls, "modalPresentationStyle", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = ^uint64(1)
		if style := e.getVC(self).modalStyle; style != nil {
			rt.CPU.X[0] = uint64(*style)
		}
	})
	rt.AddMethod(cls, "presentViewController:animated:completion:", func(rt *objc.Runtime, self uint64, _ string) {
		e.presentController(self, rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4])
	})
	rt.AddMethod(cls, "dismissViewControllerAnimated:completion:", func(rt *objc.Runtime, self uint64, _ string) {
		e.dismissController(self, rt.CPU.X[2], rt.CPU.X[3], true)
	})
	for _, sel := range []string{"presentedViewController", "presentingViewController"} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = 0
			for ptr := self; ptr != 0; ptr = e.controllerParent(ptr) {
				if sel == "presentedViewController" {
					rt.CPU.X[0] = e.presentedOnChain(ptr)
				} else {
					rt.CPU.X[0] = e.getVC(ptr).Presenting
				}
				if rt.CPU.X[0] != 0 {
					break
				}
			}
		})
	}
}
