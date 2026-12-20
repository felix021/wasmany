package vm

import (
	"slices"
	"testing"
)

func TestPendingTasksReleaseCallbacks(t *testing.T) {
	v := New()
	var events []int
	push := func(id int) func() { return func() { events = append(events, id) } }
	v.PostMain(30000, push(1))
	v.PostMain(0, push(2))
	v.PostBg(30000, push(3))
	v.PostBg(0, push(4))
	v.DrainBackgroundQueue()
	if !slices.Equal(events, []int{4}) {
		t.Fatal(events)
	}
	v.DrainQueues(30000)
	if !slices.Equal(events, []int{4, 2, 1, 3}) {
		t.Fatal(events)
	}
	for _, queue := range [][]PendingTask{v.MainQueue, v.BgQueue} {
		for _, item := range queue[:cap(queue)] {
			if item.Fn != nil {
				t.Fatal("drained queue retains a guest callback")
			}
		}
	}
}

func BenchmarkTaskBurst(b *testing.B) {
	v := New()
	b.ReportAllocs()
	for b.Loop() {
		for i := 0; i < 500; i++ {
			v.PostMain(0, func() {})
		}
		v.DrainQueues(0)
	}
}

func TestQueueNestedDrainAndBound(t *testing.T) {
	v := New()
	var order []int
	v.PostMain(0, func() {
		order = append(order, 1)
		v.PostMain(0, func() { order = append(order, 3) })
		v.DrainQueues(0)
		order = append(order, 4)
	})
	v.PostMain(0, func() { order = append(order, 2) })
	v.DrainQueues(0)
	if !slices.Equal(order, []int{1, 2, 3, 4}) {
		t.Fatalf("nested order %v", order)
	}
	n := 0
	for i := 0; i < 501; i++ {
		v.PostMain(0, func() { n++ })
	}
	v.DrainQueues(0)
	if n != 500 || len(v.MainQueue) != 1 {
		t.Fatalf("ran %d, left %d", n, len(v.MainQueue))
	}
	v.DrainQueues(0)
	if n != 501 || len(v.MainQueue) != 0 {
		t.Fatal("lost a callback across the drain limit")
	}
}
