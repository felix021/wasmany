package frameworks

import (
	"path"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/nib"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

// A compiled storyboard is a directory with one nib per scene, holding the view
// controller, and one nib per view, loaded when the controller needs its view.
type uiStoryboard struct {
	dir     string // relative to the bundle, "Main.storyboardc"
	bundle  uint64
	initial string
	nibs    map[string]string // controller identifier -> nib name
}

type segueTemplate struct {
	class, identifier, destination string
	controller                     uint64 // the source, connected by the scene's nib
}

type segueData struct {
	identifier          string
	source, destination uint64
}

func (e *Env) plistFile(name string, bundle uint64) map[string]any {
	if e.VFS == nil {
		return nil
	}
	root := e.VFS.BundleDir
	if bundle != 0 {
		if dir := e.RT.GoString(e.RT.CallObjC(bundle, "resourcePath")); dir != "" {
			root = dir
		}
	}
	for _, folder := range []string{"", "Base.lproj", "en.lproj"} {
		if data, ok := e.VFS.ReadFile(path.Join(root, folder, name)); ok {
			if v, err := nib.ParsePlist(data); err == nil {
				m, _ := v.(map[string]any)
				return m
			}
		}
	}
	return nil
}

func (e *Env) storyboard(name string, bundle uint64) uint64 {
	if name == "" || strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
		return 0
	}
	dir := name + ".storyboardc"
	info := e.plistFile(dir+"/Info.plist", bundle)
	if info == nil {
		e.RT.Log("[storyboard] %q was not found", name)
		return 0
	}
	sb := &uiStoryboard{dir: dir, bundle: bundle, nibs: map[string]string{}}
	sb.initial, _ = info["UIStoryboardDesignatedEntryPointIdentifier"].(string)
	nibs, _ := info["UIViewControllerIdentifiersToNibNames"].(map[string]any)
	for id, v := range nibs {
		if file, ok := v.(string); ok {
			sb.nibs[id] = file
		}
	}
	return e.RT.AllocHostObj("UIStoryboard", sb)
}

func (e *Env) storyboardController(ptr uint64, id string) uint64 {
	rt := e.RT
	obj := rt.GetHostObj(ptr)
	if obj == nil {
		return 0
	}
	sb, ok := obj.Data.(*uiStoryboard)
	if !ok || id == "" {
		return 0
	}
	file := sb.nibs[id]
	if file == "" {
		rt.Log("[storyboard] %s has no controller %q", sb.dir, id)
		return 0
	}
	archive, err := nib.Decode(e.readNibResource(path.Join(sb.dir, file), sb.bundle))
	if err != nil {
		rt.Log("[storyboard] %s has no usable controller %q: %v", sb.dir, id, err)
		return 0
	}
	n := e.newNibInstance(archive, 0, 0)
	n.storyboard = ptr
	for _, top := range n.instantiate() {
		// Child controllers are also top-level objects of the scene.
		if rt.IsKindOfClass(top, rt.Classes["UIViewController"]) && e.controllerParent(top) == 0 {
			return top
		}
	}
	return 0
}

func (e *Env) initialController(storyboard uint64) uint64 {
	if obj := e.RT.GetHostObj(storyboard); obj != nil {
		if sb, ok := obj.Data.(*uiStoryboard); ok {
			return e.storyboardController(storyboard, sb.initial)
		}
	}
	return 0
}

// openMainStoryboard gives owner, the app or scene delegate, a window showing the
// storyboard's first controller, as UIKit does before it calls the delegate.
func (e *Env) openMainStoryboard(name string, owner uint64) uint64 {
	rt := e.RT
	root := e.initialController(e.storyboard(name, 0))
	if root == 0 {
		return 0
	}
	window := rt.AllocHostObj("UIWindow", nil)
	rt.CallObjC(window, "initWithWindowScene:", e.windowScene)
	if owner != 0 && rt.LookupMethod(rt.GetObjectClass(owner), "setWindow:") != nil {
		rt.CallObjC(owner, "setWindow:", window)
	}
	rt.CallObjC(window, "setRootViewController:", root)
	return window
}

// sceneStoryboard returns the storyboard of the first window scene configuration.
func sceneStoryboard(info map[string]any) string {
	manifest, _ := info["UIApplicationSceneManifest"].(map[string]any)
	configs, _ := manifest["UISceneConfigurations"].(map[string]any)
	list, _ := configs["UIWindowSceneSessionRoleApplication"].([]any)
	if len(list) == 0 {
		return ""
	}
	first, _ := list[0].(map[string]any)
	name, _ := first["UISceneStoryboardFile"].(string)
	return name
}

func (e *Env) decodeController(n *nibInstance, self uint64) {
	rt, vc, obj := e.RT, e.getVC(self), n.archive.Objects[n.current]
	if n.storyboard != 0 {
		vc.storyboard = n.storyboard
		if sbHost := rt.GetHostObj(n.storyboard); sbHost != nil {
			if sb, ok := sbHost.Data.(*uiStoryboard); ok {
				if name := n.text(obj, "UINibName"); name != "" {
					vc.nibName, vc.nibBundle = path.Join(sb.dir, name), sb.bundle
				}
			}
		}
	} else if name := n.text(obj, "UINibName"); name != "" {
		vc.nibName = name
	}
	if title := n.text(obj, "UITitle"); title != "" {
		vc.Title = title
	}
	vc.viewExternals = n.field(obj, "UIExternalObjectsTableForViewLoading")
	if style := obj.Value("UIModalPresentationStyle"); style.Kind != nib.Nil {
		rt.CallObjC(self, "setModalPresentationStyle:", uint64(style.Int()))
	}
	if item := n.field(obj, "UINavigationItem"); item != 0 {
		vc.navigationItem = item
		navigationItem(rt, item).owner = self
	}
	for _, ptr := range e.ReadNSArray(n.field(obj, "UIStoryboardSegueTemplates")) {
		if host := rt.GetHostObj(ptr); host != nil {
			if segue, ok := host.Data.(*segueTemplate); ok {
				segue.controller = self
				vc.segues = append(vc.segues, ptr)
			}
		}
	}
	if view := n.field(obj, "UIView"); view != 0 {
		rt.CallObjC(self, "setView:", view)
	}
	if children := n.field(obj, "UIViewControllers"); children != 0 && (e.isNavigationController(self) || e.isTabBarController(self)) {
		rt.CallObjC(self, "setViewControllers:", children)
	}
}

func (e *Env) performSegue(template, sender uint64) {
	rt := e.RT
	host := rt.GetHostObj(template)
	if host == nil {
		return
	}
	t, ok := host.Data.(*segueTemplate)
	if !ok || t.controller == 0 {
		return
	}
	source := t.controller
	if t.class == "UIStoryboardUnwindSegueTemplate" {
		rt.Log("[storyboard] unwind segue %q is not supported", t.identifier)
		return
	}
	target := e.storyboardController(e.getVC(source).storyboard, t.destination)
	if target == 0 {
		return
	}
	segue := rt.AllocHostObj("UIStoryboardSegue", &segueData{t.identifier, source, target})
	rt.CallObjC(source, "prepareForSegue:sender:", segue, sender)
	nav := e.getVC(source).NavVC
	if strings.HasPrefix(t.class, "UIStoryboardShowSegue") && nav != 0 && !e.isNavigationController(target) {
		rt.CallObjC(nav, "pushViewController:animated:", target, 1)
		return
	}
	rt.CallObjC(source, "presentViewController:animated:completion:", target, 1, 0)
}

func (e *Env) registerStoryboards() {
	rt := e.RT
	const cls, vcClass, segueClass = "UIStoryboard", "UIViewController", "UIStoryboardSegue"
	e.checkNibClass(cls, "NSObject")
	e.checkNibClass(segueClass, "NSObject")
	rt.AddClassMethod(cls, "storyboardWithName:bundle:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.storyboard(rt.GoString(rt.CPU.X[2]), rt.CPU.X[3])
	})
	rt.AddMethod(cls, "instantiateInitialViewController", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.initialController(self)
	})
	rt.AddMethod(cls, "instantiateViewControllerWithIdentifier:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.storyboardController(self, rt.GoString(rt.CPU.X[2]))
	})

	rt.AddMethod(vcClass, "initWithCoder:", func(rt *objc.Runtime, self uint64, _ string) {
		e.getVC(self)
		if n := nibDecoder(rt, rt.CPU.X[2]); n != nil {
			e.decodeController(n, self)
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod(vcClass, "storyboard", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getVC(self).storyboard
	})
	rt.AddMethod(vcClass, "prepareForSegue:sender:", func(rt *objc.Runtime, self uint64, _ string) {})
	rt.AddMethod(vcClass, "shouldPerformSegueWithIdentifier:sender:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod(vcClass, "performSegueWithIdentifier:sender:", func(rt *objc.Runtime, self uint64, _ string) {
		id, sender := rt.GoString(rt.CPU.X[2]), rt.CPU.X[3]
		for _, ptr := range e.getVC(self).segues {
			if host := rt.GetHostObj(ptr); host != nil {
				if t, ok := host.Data.(*segueTemplate); ok && t.identifier == id {
					e.performSegue(ptr, sender)
					return
				}
			}
		}
		rt.Log("[storyboard] no segue %q", id)
	})

	for _, kind := range []string{"Show", "Presentation", "Push", "Modal", "ShowDetail", "PopoverPresentation", "Embed", "Unwind"} {
		name := "UIStoryboard" + kind + "SegueTemplate"
		e.checkNibClass(name, "NSObject")
		rt.AddMethod(name, "initWithCoder:", func(rt *objc.Runtime, self uint64, _ string) {
			if n := nibDecoder(rt, rt.CPU.X[2]); n != nil {
				obj := n.archive.Objects[n.current]
				rt.EnsureHostObj(self).Data = &segueTemplate{class: name, identifier: n.text(obj, "UIIdentifier"),
					destination: n.text(obj, "UIDestinationViewControllerIdentifier")}
			}
			rt.CPU.X[0] = self
		})
		rt.AddMethod(name, "setValue:forKey:", func(rt *objc.Runtime, self uint64, _ string) {
			if t, ok := rt.EnsureHostObj(self).Data.(*segueTemplate); ok && rt.GoString(rt.CPU.X[3]) == "viewController" {
				t.controller = rt.CPU.X[2]
			}
		})
		// Controls trigger a segue by sending perform: to its template.
		rt.AddMethod(name, "perform:", func(rt *objc.Runtime, self uint64, _ string) {
			sender := rt.CPU.X[2]
			t, ok := rt.EnsureHostObj(self).Data.(*segueTemplate)
			if ok && t.controller != 0 && rt.CallObjC(t.controller, "shouldPerformSegueWithIdentifier:sender:",
				rt.MakeNSString(t.identifier), sender)&0xff != 0 {
				e.performSegue(self, sender)
			}
		})
	}
	for _, sel := range []string{"identifier", "sourceViewController", "destinationViewController"} {
		rt.AddMethod(segueClass, sel, func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = 0
			d, ok := rt.EnsureHostObj(self).Data.(*segueData)
			switch {
			case !ok:
			case sel == "sourceViewController":
				rt.CPU.X[0] = d.source
			case sel == "destinationViewController":
				rt.CPU.X[0] = d.destination
			case d.identifier != "":
				rt.CPU.X[0] = rt.MakeNSString(d.identifier)
			}
		})
	}
}
