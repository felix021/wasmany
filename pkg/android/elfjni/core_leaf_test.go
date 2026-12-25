package elfjni

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestCoreLeafTraps(t *testing.T) {
	r := newTestELFRuntime(t)
	kind := func(name string) byte {
		leaves := r.Mem.HostLeaves()
		if leaves == nil {
			return 0
		}
		return leaves[(r.symTramp[name]-mem.ImportBase)/4]
	}
	call := func(name string) {
		if err := r.onTrap(r.CPU, r.symTramp[name]); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		r.CPU.X[i] = 0
	}
	r.TraceTraps = true
	call("memcpy")
	if kind("memcpy") != 0 {
		t.Error("a traced call has to stay in Go")
	}
	r.TraceTraps = false
	call("memcpy")
	call("malloc")
	call("strncmp")
	if got := [3]byte{kind("memcpy"), kind("malloc"), kind("strncmp")}; got != [3]byte{byte(mem.LeafMemmove), 0, byte(mem.LeafStrncmp)} {
		t.Errorf("leaf kinds %v", got)
	}
}
