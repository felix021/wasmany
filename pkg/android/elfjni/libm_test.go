package elfjni

import (
	"math"
	"testing"
)

func TestBionicLibM(t *testing.T) {
	r, call := pthreadRuntime(t)
	for _, tc := range []struct {
		x    float64
		want int32
	}{{0, -math.MaxInt32}, {math.NaN(), math.MaxInt32}, {0.125, -3}} {
		r.CPU.SetD(0, tc.x)
		if got := int32(call("ilogb")); got != tc.want {
			t.Errorf("ilogb(%v) = %d, want %d", tc.x, got, tc.want)
		}
	}
	r.CPU.SetD(0, -0.75)
	var result float64
	if _, err := r.CPU.CallWithD0(r.symTramp["scalbn"], &result, 4); err != nil || result != -12 {
		t.Fatalf("scalbn = %g, err=%v", result, err)
	}
	r.CPU.SetD(0, math.NaN())
	r.CPU.SetD(1, 6)
	if _, err := r.CPU.CallWithD0(r.symTramp["fmin"], &result); err != nil || result != 6 {
		t.Fatalf("fmin = %g, err=%v", result, err)
	}
}
