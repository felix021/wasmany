package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

func (e *Env) registerTabBarItems() {
	rt := e.RT
	const item = "UITabBarItem"
	rt.AddMethod("UIViewController", "tabBarController", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.enclosingTabController(self)
	})
	rt.AddMethod("UIViewController", "tabBarItem", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getTabItem(self)
	})
	rt.AddMethod("UIViewController", "setTabBarItem:", func(rt *objc.Runtime, self uint64, _ string) {
		e.getVC(self).tabBarItem = rt.CPU.X[2]
	})
	rt.AddMethod("UIViewController", "hidesBottomBarWhenPushed", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(e.getVC(self).hidesBottomBar)
	})
	rt.AddMethod("UIViewController", "setHidesBottomBarWhenPushed:", func(rt *objc.Runtime, self uint64, _ string) {
		e.getVC(self).hidesBottomBar = rt.CPU.X[2] != 0
		owner := e.enclosingTabController(self)
		if root := e.getView(e.getVCView(owner)); root != nil {
			e.layoutTabContent(e.getVC(owner), root.Frame)
		}
	})
	for _, sel := range []string{"initWithTitle:image:tag:", "initWithTitle:image:selectedImage:"} {
		rt.AddMethod(item, sel, func(rt *objc.Runtime, self uint64, sel string) {
			tab := tabBarItem(rt, self)
			tab.title, tab.image = rt.GoString(rt.CPU.X[2]), rt.CPU.X[3]
			if sel == "initWithTitle:image:tag:" {
				tab.tag = int64(rt.CPU.X[4])
			} else {
				tab.selectedImage = rt.CPU.X[4]
			}
			rt.CPU.X[0] = self
		})
	}
	rt.AddMethod(item, "initWithTabBarSystemItem:tag:", func(rt *objc.Runtime, self uint64, _ string) {
		titles := [...]string{"More", "Favorites", "Featured", "Top Rated", "Recents", "Contacts", "History",
			"Bookmarks", "Search", "Downloads", "Most Recent", "Most Viewed"}
		tab := tabBarItem(rt, self)
		if n := rt.CPU.X[2]; n < uint64(len(titles)) {
			tab.title = titles[n]
		}
		tab.tag = int64(rt.CPU.X[3])
		rt.CPU.X[0] = self
	})
	for _, sel := range []string{"title", "setTitle:", "badgeValue", "setBadgeValue:", "isEnabled", "setEnabled:",
		"tag", "setTag:", "image", "setImage:", "selectedImage", "setSelectedImage:"} {
		rt.AddMethod(item, sel, func(rt *objc.Runtime, self uint64, sel string) {
			tab := tabBarItem(rt, self)
			switch sel {
			case "title":
				rt.CPU.X[0] = rt.MakeNSString(tab.title)
			case "setTitle:":
				tab.title = rt.GoString(rt.CPU.X[2])
			case "badgeValue":
				rt.CPU.X[0] = 0
				if tab.badge != "" {
					rt.CPU.X[0] = rt.MakeNSString(tab.badge)
				}
			case "setBadgeValue:":
				tab.badge = rt.GoString(rt.CPU.X[2])
			case "isEnabled":
				rt.CPU.X[0] = boolInt(tab.enabled)
			case "setEnabled:":
				tab.enabled = rt.CPU.X[2] != 0
			case "tag":
				rt.CPU.X[0] = uint64(tab.tag)
			case "setTag:":
				tab.tag = int64(rt.CPU.X[2])
			case "image":
				rt.CPU.X[0] = tab.image
			case "setImage:":
				tab.image = rt.CPU.X[2]
			case "selectedImage":
				rt.CPU.X[0] = tab.selectedImage
			case "setSelectedImage:":
				tab.selectedImage = rt.CPU.X[2]
			}
		})
	}
}
