package frameworks

import (
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const tabBarHeight = 49

const (
	tabShouldSelect = "tabBarController:shouldSelectViewController:"
	tabDidSelect    = "tabBarController:didSelectViewController:"
)

type tabControllerData struct {
	bar, delegate uint64
	selected      uint64
	media         map[uint64]presentationState
}

type tabBarItemData struct {
	title, badge         string
	tag                  int64
	image, selectedImage uint64
	enabled              bool
}

type tabItemSnapshot struct {
	Ptr     uint64 `json:"ptr"`
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
	Badge   string `json:"badge"`
}

type tabBarSnapshot struct {
	Items         []tabItemSnapshot `json:"items"`
	SelectedIndex int               `json:"selectedIndex"`
}

func (vc *UIVCData) tabs() *tabControllerData {
	if vc.tab == nil {
		vc.tab = &tabControllerData{}
	}
	return vc.tab
}

func tabBarItem(rt *objc.Runtime, ptr uint64) *tabBarItemData {
	obj := rt.EnsureHostObj(ptr)
	if item, ok := obj.Data.(*tabBarItemData); ok {
		return item
	}
	item := &tabBarItemData{enabled: true}
	obj.Data = item
	return item
}

func (e *Env) getTabItem(ptr uint64) uint64 {
	vc := e.getVC(ptr)
	if vc.tabBarItem == 0 {
		vc.tabBarItem = e.RT.AllocHostObj("UITabBarItem", &tabBarItemData{title: vc.Title, enabled: true})
	}
	return vc.tabBarItem
}

func (e *Env) isTabBarController(ptr uint64) bool {
	return ptr != 0 && e.RT.IsKindOfClass(ptr, e.RT.Classes["UITabBarController"])
}

func (e *Env) controllerParent(ptr uint64) uint64 {
	vc := e.getVC(ptr)
	if vc.NavVC != 0 {
		return vc.NavVC
	}
	return vc.TabVC
}

func (e *Env) enclosingTabController(ptr uint64) uint64 {
	for parent := e.controllerParent(ptr); parent != 0; parent = e.controllerParent(parent) {
		if e.isTabBarController(parent) {
			return parent
		}
	}
	return 0
}

func (e *Env) visibleTabController() uint64 {
	if root := e.visibleControllerRoot(); e.isTabBarController(root) {
		return root
	}
	return 0
}

func (e *Env) tabBarHidden(vc *UIVCData) bool {
	if vc.tab == nil || vc.tab.selected == 0 {
		return true
	}
	if bar := e.getView(vc.tab.bar); bar != nil && bar.Hidden {
		return true
	}
	selected := e.getVC(vc.tab.selected)
	if e.isNavigationController(vc.tab.selected) && len(selected.Children) > 1 {
		for _, ptr := range selected.Children[1:] {
			if e.getVC(ptr).hidesBottomBar {
				return true
			}
		}
	}
	return false
}

func (e *Env) layoutTabContent(vc *UIVCData, frame [4]float64) {
	v := e.getView(vc.View)
	if v == nil {
		return
	}
	tabs := vc.tabs()
	height := frame[3]
	if !e.tabBarHidden(vc) {
		height = max(0, height-tabBarHeight)
	}
	if bar := e.getView(tabs.bar); bar != nil {
		bar.Superview = vc.View
		bar.Frame = [4]float64{v.Bounds[0], v.Bounds[1] + height, frame[2], min(tabBarHeight, frame[3])}
		bar.Bounds[2], bar.Bounds[3] = bar.Frame[2], bar.Frame[3]
	}
	e.resizeControllerView(tabs.selected, [4]float64{v.Bounds[0], v.Bounds[1], frame[2], height})
	e.notifySafeAreaChanges(v)
}

func (e *Env) mountTabController(vc *UIVCData, selected uint64) {
	if selected == 0 || vc.View == 0 {
		return
	}
	view := e.RT.CallObjC(selected, "view")
	e.layoutTabContent(vc, e.getView(vc.View).Frame)
	e.RT.CallObjC(vc.View, "addSubview:", view)
	e.notifySafeAreaChanges(e.getView(vc.View))
}

func (e *Env) changeTabSelection(owner, next, animated uint64) {
	vc := e.getVC(owner)
	state := vc.tabs()
	old := state.selected
	if next == old {
		return
	}
	if old != 0 && owner == e.visibleControllerRoot() {
		media := e.readPresentationMedia()
		if media != (presentationState{}) {
			if state.media == nil {
				state.media = make(map[uint64]presentationState)
			}
			state.media[old] = media
		} else {
			delete(state.media, old)
		}
		e.setPresentationMedia(state.media[next])
	}
	state.selected = next
	if vc.View == 0 {
		return
	}
	mount := func() {
		if view := e.getVCView(old); view != 0 {
			e.RT.CallObjC(view, "removeFromSuperview")
		}
		e.mountTabController(vc, next)
	}
	if vc.Appeared {
		e.transitionControllers(old, next, animated, mount)
	} else {
		mount()
	}
}

func (e *Env) selectTab(owner, next uint64) {
	vc := e.getVC(owner)
	if (e.controllerTransition && vc.Appeared) || e.presentedOnChain(owner) != 0 || !slices.Contains(vc.Children, next) {
		return
	}
	e.changeTabSelection(owner, next, 0)
}

func (e *Env) setTabControllers(owner uint64, controllers []uint64, animated uint64) {
	vc := e.getVC(owner)
	if (e.controllerTransition && vc.Appeared) || e.presentedOnChain(owner) != 0 || slices.Equal(vc.Children, controllers) {
		return
	}
	seen := make(map[uint64]bool, len(controllers))
	for _, ptr := range controllers {
		if ptr == 0 || ptr == owner || seen[ptr] || e.isTabBarController(ptr) {
			return
		}
		child := e.getVC(ptr)
		if child.NavVC != 0 || child.Presenting != 0 || (child.TabVC != 0 && child.TabVC != owner) {
			return
		}
		seen[ptr] = true
	}
	previous, old := vc.Children, vc.tabs().selected
	index := slices.Index(previous, old)
	next := old
	if !seen[next] {
		next = 0
		if len(controllers) != 0 {
			next = controllers[max(0, min(index, len(controllers)-1))]
		}
	}
	vc.Children = slices.Clone(controllers)
	for _, ptr := range controllers {
		e.getVC(ptr).TabVC = owner
	}
	e.changeTabSelection(owner, next, animated)
	for _, ptr := range previous {
		if !slices.Contains(vc.Children, ptr) {
			e.getVC(ptr).TabVC = 0
			delete(vc.tabs().media, ptr)
			e.navigationMemory.removed++
		}
	}
}

func (e *Env) tabBarSnapshot() *tabBarSnapshot {
	owner := e.visibleTabController()
	if owner == 0 {
		return nil
	}
	vc := e.getVC(owner)
	if e.tabBarHidden(vc) {
		return nil
	}
	snap := &tabBarSnapshot{SelectedIndex: slices.Index(vc.Children, vc.tabs().selected), Items: make([]tabItemSnapshot, 0, len(vc.Children))}
	for _, child := range vc.Children {
		p := e.getTabItem(child)
		item := tabBarItem(e.RT, p)
		snap.Items = append(snap.Items, tabItemSnapshot{Ptr: p, Title: item.title, Enabled: item.enabled, Badge: item.badge})
	}
	return snap
}

func (e *Env) tapTabBarItem(item uint64) bool {
	owner := e.visibleTabController()
	if owner == 0 || e.ActiveAlert != 0 || e.controllerTransition || e.appState == appBackground {
		return false
	}
	vc := e.getVC(owner)
	if e.tabBarHidden(vc) || !tabBarItem(e.RT, item).enabled {
		return false
	}
	var next uint64
	for _, ptr := range vc.Children {
		if e.getVC(ptr).tabBarItem == item {
			next = ptr
			break
		}
	}
	if next == 0 {
		return false
	}
	rt := e.RT
	tabs := vc.tabs()
	old := tabs.selected
	delegate := tabs.delegate
	allowed := rt.LookupMethod(rt.GetObjectClass(delegate), tabShouldSelect) == nil ||
		rt.CallObjC(delegate, tabShouldSelect, owner, next) != 0
	if allowed && old == tabs.selected && owner == e.visibleTabController() &&
		e.ActiveAlert == 0 && !e.tabBarHidden(vc) && slices.Contains(vc.Children, next) && e.getVC(next).tabBarItem == item && tabBarItem(rt, item).enabled {
		e.selectTab(owner, next)
		if tabs.selected == next && rt.LookupMethod(rt.GetObjectClass(tabs.delegate), tabDidSelect) != nil {
			rt.CallObjC(tabs.delegate, tabDidSelect, owner, next)
		}
	}
	rt.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

func (e *Env) registerTabBarController() {
	rt := e.RT
	const cls = "UITabBarController"
	rt.AddMethod(cls, "loadView", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		if vc.View == 0 {
			w, h, _ := e.screenSize()
			rt.WriteRectRegs(0, 0, w, h)
			vc.View = rt.CallObjC(rt.AllocHostObj("UIView", nil), "initWithFrame:")
			e.getView(vc.View).OwnerVC = self
			e.mountTabController(vc, vc.tabs().selected)
		}
	})
	rt.AddMethod(cls, "delegate", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getVC(self).tabs().delegate
	})
	rt.AddMethod(cls, "setDelegate:", func(rt *objc.Runtime, self uint64, _ string) {
		e.getVC(self).tabs().delegate = rt.CPU.X[2]
	})
	rt.AddMethod(cls, "viewControllers", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.MakeNSArray(e.getVC(self).Children)
	})
	for _, sel := range []string{"setViewControllers:", "setViewControllers:animated:"} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, sel string) {
			var animated uint64
			if sel == "setViewControllers:animated:" {
				animated = rt.CPU.X[3]
			}
			e.setTabControllers(self, e.ReadNSArray(rt.CPU.X[2]), animated)
		})
	}
	rt.AddMethod(cls, "selectedViewController", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getVC(self).tabs().selected
	})
	rt.AddMethod(cls, "setSelectedViewController:", func(rt *objc.Runtime, self uint64, _ string) {
		e.selectTab(self, rt.CPU.X[2])
	})
	rt.AddMethod(cls, "selectedIndex", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		rt.CPU.X[0] = ^uint64(0) >> 1
		if i := slices.Index(vc.Children, vc.tabs().selected); i >= 0 {
			rt.CPU.X[0] = uint64(i)
		}
	})
	rt.AddMethod(cls, "setSelectedIndex:", func(rt *objc.Runtime, self uint64, _ string) {
		stack := e.getVC(self).Children
		if i := rt.CPU.X[2]; i < uint64(len(stack)) {
			e.selectTab(self, stack[i])
		}
	})
	rt.AddMethod(cls, "tabBar", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		tabs := vc.tabs()
		if tabs.bar == 0 {
			tabs.bar = rt.AllocHostObj("UITabBar", nil)
			v := e.getView(tabs.bar)
			v.OwnerVC, v.Superview = self, vc.View
			if root := e.getView(vc.View); root != nil {
				e.layoutTabContent(vc, root.Frame)
			}
		}
		rt.CPU.X[0] = tabs.bar
	})
	rt.AddMethod("UITabBar", "items", func(rt *objc.Runtime, self uint64, _ string) {
		var items []uint64
		if owner := e.getView(self).OwnerVC; owner != 0 {
			for _, child := range e.getVC(owner).Children {
				items = append(items, e.getTabItem(child))
			}
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("UITabBar", "selectedItem", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		if owner := e.getView(self).OwnerVC; owner != 0 {
			if selected := e.getVC(owner).tabs().selected; selected != 0 {
				rt.CPU.X[0] = e.getTabItem(selected)
			}
		}
	})
	rt.AddMethod("UITabBar", "setHidden:", func(rt *objc.Runtime, self uint64, _ string) {
		v := e.getView(self)
		v.Hidden = rt.CPU.X[2] != 0
		if owner := v.OwnerVC; owner != 0 {
			if root := e.getView(e.getVCView(owner)); root != nil {
				e.layoutTabContent(e.getVC(owner), root.Frame)
			}
		}
	})
	e.registerTabBarItems()
}
