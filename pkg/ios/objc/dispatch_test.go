package objc

import (
	"testing"
	"time"
)

func TestDispatchDeadlines(t *testing.T) {
	now := time.Now()
	var order string
	task := func(label string, d time.Duration) DispatchTask {
		return DispatchTask{Due: now.Add(d), Fn: func() { order += label }}
	}
	rt := &Runtime{MainQueue: []DispatchTask{task("late", 10*time.Second), task("now", 0)}, AsyncQueue: []DispatchTask{task("soon", time.Millisecond)}}
	for _, tt := range []struct {
		elapsed time.Duration
		count   int
		want    string
	}{
		{0, 1, "now"}, {time.Microsecond, 0, "now"}, {time.Millisecond, 1, "nowsoon"}, {10 * time.Second, 1, "nowsoonlate"}, {time.Minute, 0, "nowsoonlate"},
	} {
		if n := rt.drainQueuesAt(5, now.Add(tt.elapsed)); n != tt.count || order != tt.want {
			t.Fatalf("%v ran %d got %s", tt.elapsed, n, order)
		}
	}
}
