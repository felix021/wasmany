package frameworks

import (
	"math"
	"testing"
)

func TestDarwinLibM(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	for _, x := range []float32{0, float32(math.NaN())} {
		rt.CPU.SetS(0, x)
		rt.SymbolHandlers["_ilogbf"](rt)
		if got := int32(rt.CPU.X[0]); got != math.MinInt32 {
			t.Errorf("ilogbf(%v) = %d", x, got)
		}
	}
	p := rt.Mem.Malloc(8)
	rt.CPU.X[0] = p
	rt.CPU.SetD(0, -4.5)
	rt.SymbolHandlers["_modf"](rt)
	if rt.CPU.GetD(0) != -0.5 || math.Float64frombits(rt.Mem.Read64(p)) != -4 {
		t.Fatal("modf split")
	}
	rt.CPU.SetS(0, 1)
	rt.CPU.SetS(1, 2)
	rt.SymbolHandlers["_nextafterf"](rt)
	if got := rt.CPU.GetS(0); got != math.Nextafter32(1, 2) {
		t.Fatalf("nextafterf = %g", got)
	}
}
