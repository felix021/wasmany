package rt

import (
	"math"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// Order in snapshots is alpha, translationX, translationY.
type viewTransform [3]float32

func (n *ViewNode) properties() *viewTransform {
	if n.transform == nil {
		n.transform = &viewTransform{1, 0, 0}
	}
	return n.transform
}

type propertyAnimator struct {
	view            *ViewNode
	listener        *vm.Object
	delay, duration time.Duration
	target          viewTransform
	mask            uint8
}

type propertyRun struct {
	from, to        viewTransform
	mask            uint8
	start           time.Time
	duration        time.Duration
	listener, token *vm.Object
	started         bool
}

func (e *Env) registerPropertyAnimator() {
	v := e.VM
	const view = "Landroid/view/View;"
	const anim = "Landroid/view/ViewPropertyAnimator;"
	v.RegisterHostClass(anim, "Ljava/lang/Object;")
	v.RegisterNative(view, "animate", "()"+anim, func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		obj := o.GetField("_animator").Ref
		if obj == nil {
			obj = v.NewObject(anim)
			obj.Data = &propertyAnimator{view: e.getViewNode(o), duration: 300 * time.Millisecond}
			o.SetField("_animator", vm.RefVal(obj))
		}
		return vm.RefVal(obj), nil
	})
	for i, name := range []string{"Alpha", "TranslationX", "TranslationY"} {
		v.RegisterNative(view, "get"+name, "()F", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.FloatVal(e.getViewNode(o).properties()[i]), nil
		})
		v.RegisterNative(view, "set"+name, "(F)V", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if x := a[0].Float(); finiteProperty(x) {
				e.getViewNode(o).properties()[i] = x
			}
			return vm.NullVal(), nil
		})
		method := []string{"alpha", "translationX", "translationY"}[i]
		v.RegisterNative(anim, method, "(F)"+anim, func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			p := o.Data.(*propertyAnimator)
			if x := a[0].Float(); finiteProperty(x) {
				p.target[i] = x
				p.mask |= 1 << i
				if e.propertyRuns == nil {
					e.propertyRuns = make(map[*propertyAnimator]*propertyRun)
				}
				if _, active := e.propertyRuns[p]; !active {
					e.propertyRuns[p] = nil
				}
			}
			return vm.RefVal(o), nil
		})
	}
	for _, method := range []string{"setDuration", "setStartDelay"} {
		v.RegisterNative(anim, method, "(J)"+anim, func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			p := o.Data.(*propertyAnimator)
			t := max(time.Duration(0), time.Duration(a[0].Long())*time.Millisecond)
			if method == "setDuration" {
				p.duration = t
			} else {
				p.delay = t
			}
			return vm.RefVal(o), nil
		})
	}
	v.RegisterNative(anim, "setListener", "(Landroid/animation/Animator$AnimatorListener;)"+anim, func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		o.Data.(*propertyAnimator).listener = a[0].Ref
		return vm.RefVal(o), nil
	})
	v.RegisterNative(anim, "setInterpolator", "(Landroid/animation/TimeInterpolator;)"+anim, func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		o.SetField("interpolator", a[0])
		return vm.RefVal(o), nil
	})
	v.RegisterNative(anim, "start", "()V", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		e.beginProperties(o.Data.(*propertyAnimator), time.Now())
		return vm.NullVal(), nil
	})
	v.RegisterNative(anim, "cancel", "()V", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := o.Data.(*propertyAnimator)
		p.mask = 0
		e.stopProperties(p, true)
		return vm.NullVal(), nil
	})
}

func finiteProperty(x float32) bool { return !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0) }

func (e *Env) propertyEvent(r *propertyRun, event string) {
	if r.listener != nil {
		if _, ex := e.VM.CallVirtual(r.listener, "onAnimation"+event, "(Landroid/animation/Animator;)V", vm.RefVal(r.token)); ex != nil {
			e.VM.Log("[animation] %s exc: %s", event, e.VM.FormatException(ex))
		}
	}
}

func (e *Env) stopProperties(p *propertyAnimator, cancel bool) {
	r := e.propertyRuns[p]
	delete(e.propertyRuns, p)
	if r == nil {
		return
	}
	if !r.started {
		r.started = true
		e.propertyEvent(r, "Start")
	}
	if cancel {
		e.propertyEvent(r, "Cancel")
	}
	e.propertyEvent(r, "End")
}

func (e *Env) beginProperties(p *propertyAnimator, now time.Time) {
	if p.mask == 0 {
		return
	}
	r := &propertyRun{from: *p.view.properties(), to: p.target, mask: p.mask, start: now.Add(p.delay), duration: p.duration, listener: p.listener}
	p.mask = 0
	e.stopProperties(p, true)
	if r.listener != nil {
		r.token = e.VM.NewObject("Landroid/animation/ValueAnimator;")
	}
	e.propertyRuns[p] = r
	if p.delay == 0 {
		r.started = true
		e.propertyEvent(r, "Start")
	}
}

func (e *Env) tickProperties(now time.Time) {
	for p, r := range e.propertyRuns {
		if p.mask != 0 {
			e.beginProperties(p, now)
			r = e.propertyRuns[p]
		}
		if r == nil || now.Before(r.start) {
			continue
		}
		if !r.started {
			r.started = true
			e.propertyEvent(r, "Start")
			if e.propertyRuns[p] != r {
				continue
			}
		}
		dt := now.Sub(r.start)
		t := float32(1)
		if dt < r.duration {
			t = float32((1 - math.Cos(math.Pi*float64(dt)/float64(r.duration))) / 2)
		}
		for i, from := range r.from {
			if r.mask&(1<<i) != 0 {
				p.view.transform[i] = from*(1-t) + r.to[i]*t
			}
		}
		if dt >= r.duration {
			e.stopProperties(p, false)
		}
	}
}
