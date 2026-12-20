package rt

import (
	"math"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type scrollState struct {
	start, current, final [2]int32
	began                 time.Time
	duration              time.Duration
	running               bool
}

func stateForScroll(o *vm.Object) *scrollState {
	s, _ := o.Data.(*scrollState)
	if s == nil {
		s = &scrollState{}
		o.Data = s
	}
	return s
}

func (s *scrollState) advance(now time.Time) bool {
	if !s.running {
		return false
	}
	elapsed := now.Sub(s.began)
	if elapsed >= s.duration {
		s.current = s.final
		s.running = false
		return true
	}
	// Cubic ease-out. Calculate from the start so dropped frames don't drift.
	t := 1 - float64(elapsed)/float64(s.duration)
	for i := range s.current {
		s.current[i] = int32(math.Round(float64(s.final[i]) + (float64(s.start[i])-float64(s.final[i]))*t*t*t))
	}
	return true
}

func (e *Env) registerScrollers() {
	v := e.VM
	for _, cls := range []string{"Landroid/widget/Scroller;", "Landroid/widget/OverScroller;"} {
		v.RegisterHostClass(cls, "Ljava/lang/Object;")
		v.RegisterNative(cls, "<init>", "", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			self.Data = &scrollState{}
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "startScroll", "", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			ms := int32(250)
			if len(a) > 4 {
				ms = a[4].Int()
			}
			s := stateForScroll(self)
			s.start = [2]int32{a[0].Int(), a[1].Int()}
			s.current = s.start
			s.final = [2]int32{s.start[0] + a[2].Int(), s.start[1] + a[3].Int()}
			s.began = time.Now()
			s.duration = time.Duration(ms) * time.Millisecond
			s.running = true
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "computeScrollOffset", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(stateForScroll(self).advance(time.Now())), nil
		})
		v.RegisterNative(cls, "isFinished", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(!stateForScroll(self).running), nil
		})
		v.RegisterNative(cls, "forceFinished", "(Z)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			stateForScroll(self).running = !a[0].Bool()
			return vm.NullVal(), nil
		})
		v.RegisterNative(cls, "abortAnimation", "()V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			s := stateForScroll(self)
			s.current = s.final
			s.running = false
			return vm.NullVal(), nil
		})
		for axis, suffix := range []string{"X", "Y"} {
			for _, name := range []string{"getStart", "getCurr", "getFinal"} {
				v.RegisterNative(cls, name+suffix, "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
					s := stateForScroll(self)
					p := s.current
					switch name {
					case "getStart":
						p = s.start
					case "getFinal":
						p = s.final
					}
					return vm.IntVal(p[axis]), nil
				})
			}
		}
	}
	v.RegisterNative("Landroid/view/View;", "postInvalidateOnAnimation", "", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if m := v.LookupVirtual(self.Class, "computeScroll", "()V"); m != nil && m.Code != nil {
			if e.scrollPending == nil {
				e.scrollPending = make(map[*vm.Object]bool)
			}
			e.scrollPending[self] = true
		}
		return vm.NullVal(), nil
	})
}

func (e *Env) computeScrollFrame() {
	if len(e.scrollPending) == 0 {
		return
	}
	pending := e.scrollPending
	e.scrollPending = nil
	for o := range pending {
		if _, exc := e.VM.CallVirtual(o, "computeScroll", "()V"); exc != nil {
			e.VM.Log("[layout] computeScroll exc: %s", e.VM.FormatException(exc))
		}
	}
}

// ScrollViewBy offers movement to the selected viewport first, then passes
// unconsumed movement at a known boundary to its scrollable ancestors.
func (e *Env) ScrollViewBy(id uint64, dx, dy int32) bool {
	v := e.VM
	v.LockGIL()
	defer v.UnlockGIL()
	n := findNodeByID(e.RootView, id)
	if n == nil || !n.attached || !n.verticalScroll && n.list == nil && !n.guestScroll {
		return false
	}
	for p := n; p != nil && (dx != 0 || dy != 0); p = p.Parent {
		if !p.enabledScroll() {
			continue
		}
		switch {
		case p.list != nil && dy != 0:
			if !p.canScrollList(dy) {
				continue
			}
			list := p.list
			before := list.scrollDistance
			if _, ex := v.CallVirtual(p.Obj, "scrollBy", "(II)V", vm.IntVal(0), vm.IntVal(dy)); ex != nil {
				v.Log("[layout] scrollBy exc: %s", v.FormatException(ex))
				return false
			}
			e.LayoutIfNeeded()
			if p.list != list || p.canScrollList(dy) {
				dy = 0
			} else {
				dy -= int32(list.scrollDistance - before)
			}
		case p.verticalScroll && dy != 0:
			if !p.canScrollVertical(dy) {
				continue
			}
			before := p.Obj.GetField("_scrollY").Int()
			if _, ex := v.CallVirtual(p.Obj, "scrollBy", "(II)V", vm.IntVal(0), vm.IntVal(dy)); ex != nil {
				v.Log("[layout] scrollBy exc: %s", v.FormatException(ex))
				return false
			}
			consumed := p.Obj.GetField("_scrollY").Int() - before
			dy -= max(min(0, dy), min(max(0, dy), consumed))
		case p.guestScroll:
			hasAncestor := false
			for ancestor := p.Parent; ancestor != nil; ancestor = ancestor.Parent {
				if ancestor.enabledScroll() {
					hasAncestor = true
					break
				}
			}
			var ex *vm.Object
			dx, dy, ex = e.scrollGuestWithAncestors(p, dx, dy, hasAncestor)
			if ex != nil {
				v.Log("[layout] scrollBy exc: %s", v.FormatException(ex))
				return false
			}
		}
	}
	v.DrainQueues(0)
	e.LayoutIfNeeded()
	return true
}

func (n *ViewNode) enabledScroll() bool {
	if !n.Enabled || n.Visibility != 0 {
		return false
	}
	if n.list != nil {
		return n.canScrollList(-1) || n.canScrollList(1)
	}
	if n.verticalScroll {
		return n.verticalScrollRange() > 0
	}
	return n.guestScroll
}

type animationTask struct {
	due        time.Time
	owner, run *vm.Object
}

func (e *Env) runAnimationTasks(now time.Time) {
	pending := e.animationTasks
	e.animationTasks = nil
	for _, task := range pending {
		if now.Before(task.due) {
			e.animationTasks = append(e.animationTasks, task)
			continue
		}
		if _, ex := e.VM.CallVirtual(task.run, "run", "()V"); ex != nil {
			e.VM.Log("[animation] run exc: %s", e.VM.FormatException(ex))
		}
	}
}
