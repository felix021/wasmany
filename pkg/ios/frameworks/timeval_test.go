package frameworks

import (
	"testing"
	"time"
)

func TestDarwinTimeval(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	tv := rt.Mem.Calloc(1, 32)
	rt.Mem.Write32(tv+12, 0xdeadbeef)
	rt.Mem.Write64(tv+16, ^uint64(0))
	rt.CPU.X[0], rt.CPU.X[1] = tv, tv+16
	start := time.Now().UnixMicro()
	rt.SymbolHandlers["_gettimeofday"](rt)
	end := time.Now().UnixMicro()
	us := rt.Mem.Read32(tv + 8)
	got := int64(rt.Mem.Read64(tv))*1000000 + int64(us)
	if rt.CPU.X[0] != 0 || us >= 1000000 || got < start || got > end || rt.Mem.Read32(tv+12) != 0xdeadbeef || rt.Mem.Read64(tv+16) != 0 {
		t.Fatalf("invalid timeval %d, expected [%d,%d]", got, start, end)
	}
}
