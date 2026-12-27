package frameworks

import (
	"encoding/binary"

	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

// Navigation objects often form cycles through their views, constraints
// and action targets. Only consider objects allocated after launch and
// only at a completed host input boundary, never inside pop or dismiss.
type navigationMemory struct {
	launch  map[uint64]bool
	removed int
	opaque  bool
}

func (e *Env) beginNavigationInput() {
	// Registration-time singletons can be held in Go method closures.
	if e.RT.Img != nil && e.navigationMemory.launch == nil {
		e.navigationMemory.launch = make(map[uint64]bool, len(e.RT.HostObjs))
		for ptr := range e.RT.HostObjs {
			e.navigationMemory.launch[ptr] = true
		}
	}
}

func (e *Env) finishNavigationInput() {
	rt, state := e.RT, &e.navigationMemory
	if rt.Img == nil || state.opaque || e.controllerTransition || rt.CPU.SP != rt.Mem.StackTop() {
		return
	}
	// Batch the scan to amortize the cost of tracing guest allocations.
	if state.removed < 16 {
		return
	}
	state.removed = 0
	e.collectNavigationObjects()
}

func (e *Env) collectNavigationObjects() {
	rt := e.RT
	// Some host callbacks retain guest pointers inside Go closures. Do not
	// infer their lifetimes from the visible UIKit tree.
	if e.navigationMemory.opaque || len(rt.MainQueue) != 0 || len(rt.AsyncQueue) != 0 ||
		len(e.activeViewTouches) != 0 || len(e.wkUserContent) != 0 || len(e.wkSchemeHandlers) != 0 ||
		len(e.DisplayLinks) != 0 || len(e.motionMgrs) != 0 || len(e.locMgrs) != 0 ||
		len(e.MTKViews) != 0 || len(e.GLKViews) != 0 {
		return
	}
	candidates := make(map[uint64]*objc.HostObj, len(rt.HostObjs))
	// A guest may store the address of an ivar, not just the object base.
	// Record extra 16-byte allocation slots only for larger instances.
	interior := make(map[uint64]uint64)
	for ptr, o := range rt.HostObjs {
		if !o.Allocated || e.navigationMemory.launch[ptr] || o.Retains > 0 || o.Class == nil {
			continue
		}
		if dealloc := rt.LookupMethod(o.Class, "dealloc"); dealloc != nil && dealloc.GuestIMP != 0 {
			continue
		}
		switch o.Data.(type) {
		case *UIViewNode, *UIVCData, *uiNib, *navigationItemData, *barButtonData, *tabBarItemData, layoutAnchor, *layoutConstraint, *nsArrayData, *nsEnumeratorData, *nsDictData, *CGColorVal, *UIFontVal:
		case string:
			if o.Class.Name != "NSString" {
				continue
			}
		case uint64:
			if o.Class.Name != "UILayoutGuide" {
				continue
			}
		default:
			continue
		}
		if ptr-mem.HeapBase >= mem.HeapSize {
			return
		}
		if o.Class.InstanceSize > 16 {
			size, ok := rt.Mem.AllocInfo(ptr)
			if !ok || size < o.Class.InstanceSize {
				return
			}
		}
		for offset := uint64(16); offset < o.Class.InstanceSize; offset += 16 {
			interior[ptr+offset] = ptr
		}
		candidates[ptr] = o
	}
	if len(candidates) == 0 {
		return
	}
	work := make([]*objc.HostObj, 0, 128)
	mark := func(p uint64) {
		p &^= 15
		if base := interior[p]; base != 0 {
			p = base
		}
		if o := candidates[p]; o != nil {
			delete(candidates, p)
			work = append(work, o)
		}
	}
	scan := func(data []byte) {
		for len(data) >= 8 {
			p := binary.LittleEndian.Uint64(data)
			if p-mem.HeapBase < mem.HeapSize {
				mark(p)
			}
			data = data[8:]
		}
	}
	for p, o := range rt.HostObjs {
		if candidates[p] == nil {
			work = append(work, o)
		}
	}
	for _, p := range [...]uint64{e.App, e.AppDelegate, e.windowScene, e.defaultWindowScene, e.sceneDelegate, e.KeyWindow, e.RootVC, e.PresentedVC, e.firstResponder, e.ActiveAlert, e.ActivePlayer, e.ActiveWebView, e.ActiveMTKView, e.ActiveGLKView} {
		mark(p)
	}
	for _, p := range rt.CPU.X {
		mark(p)
	}
	for _, pair := range rt.CPU.V {
		mark(pair[0])
		mark(pair[1])
	}
	for _, p := range e.registeredDefaults {
		mark(p)
	}
	for _, p := range e.tlsMap {
		mark(p)
	}
	for _, list := range e.Notifications {
		for _, n := range list {
			mark(n.Observer)
			mark(n.Object)
			mark(n.Block)
		}
	}
	for _, t := range e.Timers {
		mark(t.Ptr)
		mark(t.Target)
		mark(t.Block)
	}
	for p, values := range rt.Assoc {
		if rt.HostObjs[p] == nil {
			for _, v := range values {
				mark(v)
			}
		}
	}
	isObject := func(p uint64) bool {
		o := rt.HostObjs[p]
		return o != nil && o.Allocated
	}
	if !rt.Mem.VisitObjCRoots(rt.CPU.SP, rt.HostRegionEnd(), isObject, scan) {
		return
	}
	for len(work) > 0 {
		o := work[len(work)-1]
		work = work[:len(work)-1]
		for _, v := range o.Props {
			mark(v)
		}
		for _, v := range rt.Assoc[o.Ptr] {
			mark(v)
		}
		if !traceNavigationData(o.Data, mark) {
			e.navigationMemory.opaque = true
			return
		}
		if o.Allocated {
			size, ok := rt.Mem.AllocInfo(o.Ptr)
			if !ok {
				return
			}
			data, ok := rt.Mem.Slice(o.Ptr, size)
			if !ok {
				return
			}
			scan(data)
		}
	}
	// A weak slot in a live allocation has already conservatively marked
	// its value. Forget registrations belonging to discarded storage.
	for loc, value := range rt.WeakRefs {
		if candidates[value] != nil {
			delete(rt.WeakRefs, loc)
		}
	}
	for p, o := range candidates {
		delete(rt.HostObjs, p)
		delete(rt.Assoc, p)
		delete(rt.CFStrings, p)
		switch o.Data.(type) {
		case *UIViewNode, *UIVCData, *barButtonData, *tabBarItemData:
			rt.Mem.Write64(p, 0)
			rt.Mem.Retire(p)
		default:
			rt.Mem.Free(p)
		}
	}
}

// Return false for opaque host state. Adding a new shim cannot silently
// turn an inaccessible strong reference into an unrooted object.
func traceNavigationData(data any, mark func(uint64)) bool {
	many := func(ps []uint64) {
		for _, p := range ps {
			mark(p)
		}
	}
	switch v := data.(type) {
	case nil, string, bool, int, int64, float64, tableIndex, *CGColorVal, *UIFontVal, *nsNumberVal, *httpCookieData, *cookieStorage:
	case uint64:
		mark(v)
	case []uint64:
		many(v)
	case *urlCookieConfig:
		mark(v.storage)
	case *urlSessionData:
		mark(v.Config.storage)
		mark(v.Delegate)
		mark(v.Queue)
	case *nsArrayData:
		many(v.Items)
	case *nsEnumeratorData:
		many(v.items)
	case *nsDictData:
		for _, p := range v.KeyObj {
			mark(p)
		}
		for _, p := range v.Vals {
			mark(p)
		}
	case *uiNib:
		mark(v.bundle)
	case *uiStoryboard:
		mark(v.bundle)
	case *segueTemplate:
		mark(v.controller)
	case *segueData:
		mark(v.source)
		mark(v.destination)
	case *UIVCData:
		mark(v.View)
		mark(v.nibBundle)
		mark(v.storyboard)
		mark(v.viewExternals)
		many(v.segues)
		mark(v.NavVC)
		mark(v.TabVC)
		mark(v.tabBarItem)
		if tab := v.tab; tab != nil {
			mark(tab.bar)
			mark(tab.delegate)
			for _, media := range tab.media {
				mark(media.webView)
			}
		}
		mark(v.PresentedVC)
		mark(v.Presenting)
		mark(v.navigationItem)
		mark(v.navigationBar)
		mark(v.presentationBase)
		mark(v.presentationMedia.webView)
		many(v.Children)
		many(v.AlertActions)
		many(v.AlertFields)
	case *tabBarItemData:
		mark(v.image)
		mark(v.selectedImage)
	case *navigationItemData:
		mark(v.owner)
		many(v.left)
		many(v.right)
	case *barButtonData:
		mark(v.target)
	case layoutAnchor:
		mark(v.view)
	case *layoutConstraint:
		mark(v.first.view)
		mark(v.second.view)
		if v.owner != nil {
			mark(v.owner.Ptr)
		}
	case *UIViewNode:
		mark(v.Ptr)
		mark(v.OwnerVC)
		mark(v.Superview)
		mark(v.safeGuide)
		mark(v.Layer)
		many(v.Subviews)
		for _, a := range v.Targets {
			mark(a.Target)
		}
		for _, c := range v.constraints {
			mark(c.ptr)
		}
		if v.stack != nil {
			many(v.stack.arranged)
		}
		if v.textField != nil {
			mark(v.textField.delegate)
		}
		if c := v.cell; c != nil {
			mark(c.reuseID)
			mark(c.nib)
			mark(c.content)
			mark(c.label)
			mark(c.detail)
			mark(c.bgView)
			mark(c.path)
		}
		if t := v.table; t != nil {
			if t.grid != nil || t.supplementary != nil {
				return false
			}
			mark(t.delegate)
			mark(t.source)
			mark(t.selected)
			for _, p := range t.nibs {
				mark(p)
			}
			for _, p := range t.hfNibs {
				mark(p)
			}
			for _, p := range t.rows {
				mark(p)
			}
			for _, p := range t.activeHeaders {
				mark(p)
			}
			for _, p := range t.activeFooters {
				mark(p)
			}
			for _, p := range t.paths {
				mark(p)
			}
			for _, ps := range t.pool {
				many(ps)
			}
			for _, ps := range t.hfPool {
				many(ps)
			}
		}
	default:
		return false
	}
	return true
}
