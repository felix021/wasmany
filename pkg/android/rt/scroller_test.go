package rt

import (
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestScrollFrames(t *testing.T) {
	start := time.Now()
	s := scrollState{start: [2]int32{16, 0}, final: [2]int32{0, 80}, began: start, duration: time.Second, running: true}
	if !s.advance(start.Add(time.Second/2)) || s.current != [2]int32{2, 70} {
		t.Fatal(s)
	}
	if !s.advance(start.Add(2*time.Second)) || s.current != s.final || s.running || s.advance(start.Add(3*time.Second)) {
		t.Fatal(s)
	}
}

func TestViewportClipsOnlySnapshot(t *testing.T) {
	e := rowLayout()
	n := e.inflateLayoutByID(1)
	e.RootView = n
	n.Children = n.Children[:2]
	n.customLayout = true
	n.Obj.SetField("_r", vm.IntVal(100))
	n.Obj.SetField("_b", vm.IntVal(80))
	for i, ch := range n.Children {
		ch.Obj.SetField("_l", vm.IntVal(int32(i*100)))
		ch.Obj.SetField("_r", vm.IntVal(int32(i*100+100)))
		ch.Obj.SetField("_b", vm.IntVal(80))
	}
	for _, x := range []int32{0, 50, 100, 0} {
		if _, ex := e.VM.CallVirtual(n.Obj, "scrollTo", "(II)V", vm.IntVal(x), vm.IntVal(0)); ex != nil {
			t.Fatal(ex)
		}
		children := e.ExportUI().Root.Children
		if x == 50 {
			if len(children) != 2 || children[0].Frame[0] != -50 || children[1].Frame[0] != 50 {
				t.Fatal(children)
			}
		} else if len(children) != 1 || children[0].ID != n.Children[x/100].ID || children[0].Frame[0] != 0 {
			t.Fatal(children)
		}
	}
}
