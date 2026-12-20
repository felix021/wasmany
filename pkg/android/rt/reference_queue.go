package rt

import (
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// Queue state belongs to a guest object and is protected by the VM lock.
// Only the notification channel is accessed while the lock is released.
type referenceQueue struct {
	refs    []*vm.Object
	changed chan struct{}
}

func queueFor(o *vm.Object) *referenceQueue {
	q, _ := o.Data.(*referenceQueue)
	if q == nil {
		q = &referenceQueue{}
		o.Data = q
	}
	return q
}

func enqueueReference(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
	owner := self.GetField("_queue").Ref
	if owner == nil {
		return vm.BoolVal(false), nil
	}
	q := queueFor(owner)
	self.SetField("_queue", vm.NullVal())
	self.SetField("_enqueued", vm.BoolVal(true))
	self.SetField("referent", vm.NullVal())
	q.refs = append(q.refs, self)
	if q.changed != nil {
		close(q.changed)
		q.changed = nil
	}
	return vm.BoolVal(true), nil
}

func (q *referenceQueue) poll() vm.Val {
	if len(q.refs) == 0 {
		return vm.NullVal()
	}
	ref := q.refs[0]
	q.refs[0] = nil
	q.refs = q.refs[1:]
	ref.SetField("_enqueued", vm.BoolVal(false))
	return vm.RefVal(ref)
}

func removeReference(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
	var ms int64
	if len(args) > 0 {
		ms = args[0].Long()
	}
	if ms < 0 {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "negative timeout")
	}
	q := queueFor(self)
	if len(q.refs) > 0 {
		return q.poll(), nil
	}
	var timeout <-chan time.Time
	if ms > 0 {
		const maxMS = int64((1<<63 - 1) / time.Millisecond)
		timer := time.NewTimer(time.Duration(min(ms, maxMS)) * time.Millisecond)
		defer timer.Stop()
		timeout = timer.C
	}
	for len(q.refs) == 0 {
		if q.changed == nil {
			q.changed = make(chan struct{})
		}
		changed := q.changed
		var closed, expired bool
		v.YieldGIL(func() {
			select {
			case <-changed:
			case <-timeout:
				expired = true
			case <-v.Done:
				closed = true
			}
		})
		if closed {
			return vm.NullVal(), v.NewThrowable("Lwasmany/internal/ParkYield;", "vm closed")
		}
		if expired {
			return vm.NullVal(), nil
		}
	}
	return q.poll(), nil
}
