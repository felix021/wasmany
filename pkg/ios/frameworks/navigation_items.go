package frameworks

import (
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type navigationItemData struct {
	owner       uint64
	title       string
	left, right []uint64
}

type barButtonData struct {
	title   string
	target  uint64
	action  string
	enabled bool
}

type navigationButtonSnapshot struct {
	Ptr     uint64 `json:"ptr"`
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
}

type navigationButtonsSnapshot struct {
	Left  []navigationButtonSnapshot `json:"left,omitempty"`
	Right []navigationButtonSnapshot `json:"right,omitempty"`
}

func navigationItem(rt *objc.Runtime, ptr uint64) *navigationItemData {
	obj := rt.EnsureHostObj(ptr)
	if item, ok := obj.Data.(*navigationItemData); ok {
		return item
	}
	item := &navigationItemData{}
	obj.Data = item
	return item
}

func barButton(rt *objc.Runtime, ptr uint64) *barButtonData {
	obj := rt.EnsureHostObj(ptr)
	if item, ok := obj.Data.(*barButtonData); ok {
		return item
	}
	item := &barButtonData{enabled: true}
	obj.Data = item
	return item
}

func (e *Env) visibleNavigationItem() *navigationItemData {
	nav := e.visibleNavigationController()
	if nav == 0 || e.getVC(nav).navigationBarHidden {
		return nil
	}
	if top := e.getVC(nav).topChild(); top != 0 {
		if ptr := e.getVC(top).navigationItem; ptr != 0 {
			return navigationItem(e.RT, ptr)
		}
	}
	return nil
}

func (e *Env) navigationButtonSnapshot() *navigationButtonsSnapshot {
	item := e.visibleNavigationItem()
	if item == nil || (len(item.left) == 0 && len(item.right) == 0) {
		return nil
	}
	makeButtons := func(ids []uint64) []navigationButtonSnapshot {
		var result []navigationButtonSnapshot
		for _, id := range ids {
			button := barButton(e.RT, id)
			if button.title != "" {
				result = append(result, navigationButtonSnapshot{Ptr: id, Title: button.title, Enabled: button.enabled})
			}
		}
		return result
	}
	return &navigationButtonsSnapshot{Left: makeButtons(item.left), Right: makeButtons(item.right)}
}

func (e *Env) tapNavigationItem(ptr uint64) bool {
	if e.ActiveAlert != 0 || e.controllerTransition {
		return false
	}
	item := e.visibleNavigationItem()
	if item == nil || (!slices.Contains(item.left, ptr) && !slices.Contains(item.right, ptr)) {
		return false
	}
	rt := e.RT
	button := barButton(rt, ptr)
	if !button.enabled || button.action == "" {
		return false
	}
	target := button.target
	if target == 0 {
		target = item.owner
	}
	if rt.LookupMethod(rt.GetObjectClass(target), button.action) == nil {
		return false
	}
	rt.CallObjC(target, button.action, ptr)
	rt.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

func (e *Env) registerNavigationItems() {
	rt := e.RT
	const navItem, barItem = "UINavigationItem", "UIBarButtonItem"
	rt.AddMethod("UIViewController", "navigationItem", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		if vc.navigationItem == 0 {
			vc.navigationItem = rt.AllocHostObj(navItem, &navigationItemData{owner: self, title: vc.Title})
		}
		rt.CPU.X[0] = vc.navigationItem
	})
	rt.AddMethod(navItem, "initWithTitle:", func(rt *objc.Runtime, self uint64, _ string) {
		navigationItem(rt, self).title = rt.GoString(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod(navItem, "setTitle:", func(rt *objc.Runtime, self uint64, _ string) {
		item := navigationItem(rt, self)
		item.title = rt.GoString(rt.CPU.X[2])
		if item.owner != 0 {
			e.getVC(item.owner).Title = item.title
		}
	})
	rt.AddMethod(navItem, "title", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = rt.MakeNSString(navigationItem(rt, self).title)
	})
	for _, side := range []string{"Left", "Right"} {
		val := func(obj *navigationItemData) *[]uint64 {
			if side == "Left" {
				return &obj.left
			}
			return &obj.right
		}
		for _, suffix := range []string{":", ":animated:"} {
			rt.AddMethod(navItem, "set"+side+"BarButtonItem"+suffix, func(rt *objc.Runtime, self uint64, _ string) {
				slot := val(navigationItem(rt, self))
				*slot = nil
				if rt.CPU.X[2] != 0 {
					*slot = []uint64{rt.CPU.X[2]}
				}
			})
			rt.AddMethod(navItem, "set"+side+"BarButtonItems"+suffix, func(rt *objc.Runtime, self uint64, _ string) {
				*val(navigationItem(rt, self)) = slices.Clone(e.ReadNSArray(rt.CPU.X[2]))
			})
		}
		getter := "rightBarButtonItem"
		if side == "Left" {
			getter = "leftBarButtonItem"
		}
		rt.AddMethod(navItem, getter, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = 0
			if items := *val(navigationItem(rt, self)); len(items) != 0 {
				rt.CPU.X[0] = items[0]
			}
		})
		rt.AddMethod(navItem, getter+"s", func(rt *objc.Runtime, self uint64, _ string) {
			items := *val(navigationItem(rt, self))
			rt.CPU.X[0] = 0
			if len(items) != 0 {
				rt.CPU.X[0] = e.MakeNSArray(items)
			}
		})
	}
	rt.AddMethod(barItem, "initWithTitle:style:target:action:", func(rt *objc.Runtime, self uint64, _ string) {
		button := barButton(rt, self)
		button.title, button.target, button.action = rt.GoString(rt.CPU.X[2]), rt.CPU.X[4], rt.SelectorName(rt.CPU.X[5])
		rt.CPU.X[0] = self
	})
	rt.AddMethod(barItem, "initWithBarButtonSystemItem:target:action:", func(rt *objc.Runtime, self uint64, _ string) {
		const count = 25
		titles := [count]string{
			"Done", "Cancel", "Edit", "Save", "Add", "", "", "Compose", "Reply", "Action",
			"Organize", "Bookmarks", "Search", "Refresh", "Stop", "Camera", "Trash", "Play", "Pause",
			"Rewind", "Fast Forward", "Undo", "Redo", "Page Curl", "Close",
		}
		button := barButton(rt, self)
		if id := rt.CPU.X[2]; id < count {
			button.title = titles[id]
		}
		button.target, button.action = rt.CPU.X[3], rt.SelectorName(rt.CPU.X[4])
		rt.CPU.X[0] = self
	})
	rt.AddMethod(barItem, "setTitle:", func(rt *objc.Runtime, self uint64, _ string) {
		barButton(rt, self).title = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod(barItem, "title", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = rt.MakeNSString(barButton(rt, self).title)
	})
	rt.AddMethod(barItem, "setEnabled:", func(rt *objc.Runtime, self uint64, _ string) {
		barButton(rt, self).enabled = rt.CPU.X[2] != 0
	})
	rt.AddMethod(barItem, "isEnabled", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(barButton(rt, self).enabled)
	})
	rt.AddMethod(barItem, "setTarget:", func(rt *objc.Runtime, self uint64, _ string) {
		barButton(rt, self).target = rt.CPU.X[2]
	})
	rt.AddMethod(barItem, "setAction:", func(rt *objc.Runtime, self uint64, _ string) {
		barButton(rt, self).action = rt.SelectorName(rt.CPU.X[2])
	})
}
