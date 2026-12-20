package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestNavigationMemoryRoots(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	rt.Img = &macho.Image{}
	e.beginNavigationInput()
	newPage := func() uint64 {
		p := rt.AllocHostObj("UIViewController", nil)
		vc := e.getVC(p)
		vc.View = rt.AllocHostObj("UIView", nil)
		e.getView(vc.View).OwnerVC = p
		return p
	}
	global, heap, ivar := newPage(), newPage(), newPage()
	timer, pinned, reg, orphan := newPage(), newPage(), newPage(), newPage()
	large := rt.RegisterHostClass("LargeController", "UIViewController")
	large.InstanceSize = 64
	interior := rt.AllocHostObj("LargeController", &UIVCData{View: e.getVC(heap).View})
	oldView := e.getVC(orphan).View
	slot := rt.AllocDataSymbol("_testController", 8)
	rt.Mem.Write64(slot, global)
	buffer := rt.Mem.Calloc(2, 8)
	rt.Mem.Write64(buffer+8, heap)
	rt.Mem.Write64(buffer, interior+24)
	owner := rt.RegisterHostClass("Owner", "NSObject")
	owner.InstanceSize = 16
	instance := rt.AllocInstance(owner)
	rt.Mem.Write64(instance+8, ivar)
	e.Timers = []*NSTimerData{{Valid: true, Target: timer}}
	rt.CPU.X[19] = pinned
	rt.SymbolHandlers["_objc_retain_x19"](rt)
	rt.CPU.X[0], rt.CPU.X[19] = 0, 0
	rt.CPU.X[23] = reg
	e.collectNavigationObjects()
	if rt.GetHostObj(orphan) != nil || rt.GetHostObj(oldView) != nil || rt.Mem.IsAlloc(oldView) {
		t.Fatal("unreachable controller/view cycle survived")
	}
	if e.TapView(oldView) || rt.GetHostObj(oldView) != nil {
		t.Fatal("stale input revived a retired view")
	}
	for _, p := range []uint64{global, heap, ivar, timer, pinned, reg, interior} {
		if rt.GetHostObj(p) == nil || rt.GetHostObj(e.getVC(p).View) == nil {
			t.Fatalf("lost live controller %#x", p)
		}
	}
	rt.Mem.Write64(slot, 0)
	rt.Mem.Free(buffer)
	rt.Mem.Write64(instance+8, 0)
	e.Timers = nil
	rt.CPU.X[23] = 0
	rt.CPU.X[19] = pinned
	rt.SymbolHandlers["_objc_release_x19"](rt)
	rt.CPU.X[19] = 0
	e.collectNavigationObjects()
	for _, p := range []uint64{global, heap, ivar, timer, pinned, reg, interior} {
		if rt.GetHostObj(p) != nil {
			t.Fatalf("removed root still holds %#x", p)
		}
	}
}

func TestNavigationMemoryDefersWithOpaqueRoots(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	rt.Img = &macho.Image{}
	e.beginNavigationInput()
	message := rt.MakeNSString("pending")
	rt.MainQueue = []objc.DispatchTask{{Fn: func() { _ = rt.GoString(message) }}}
	e.collectNavigationObjects()
	if rt.GetHostObj(message) == nil {
		t.Fatal("pending callback lost its argument")
	}
	rt.MainQueue = nil
	rt.CPU.SP -= 32
	e.collectNavigationObjects()
	if rt.GetHostObj(message) == nil {
		t.Fatal("collected during a guest call")
	}
	rt.CPU.SP += 32
	rt.Mem.AllocThreadStack(4096)
	e.collectNavigationObjects()
	if rt.GetHostObj(message) == nil {
		t.Fatal("collected with an unscanned thread")
	}
}
