package frameworks

import (
	"bytes"
	"testing"
)

func TestSwiftDataRepresentation(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	for _, n := range []int{0, 1, 7, 8, 9, 13, 14, 15, 16, 31, 65537} {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i*17 + 253)
		}
		object := e.MakeNSData(b)
		rt.CPU.X[0] = object
		rt.SymbolHandlers["_$s10Foundation4DataV36_unconditionallyBridgeFromObjectiveCyACSo6NSDataCSgFZ"](rt)
		lo, hi := rt.CPU.X[0], rt.CPU.X[1]
		if n <= 14 {
			if hi>>62 != 0 || int(byte(hi>>48)) != n {
				t.Fatalf("invalid inline count for %d bytes", n)
			}
		} else if hi>>62 != 1 || lo != uint64(n)<<32 {
			t.Fatalf("invalid slice bounds for %d bytes", n)
		}
		rt.SymbolHandlers["_$s10Foundation4DataV19_bridgeToObjectiveCSo6NSDataCyF"](rt)
		if !bytes.Equal(e.ReadNSData(rt.CPU.X[0]), b) {
			t.Fatalf("%d byte round trip", n)
		}
		if n > 14 {
			if rt.CPU.X[0] != object {
				t.Fatal("full slice was copied")
			}
			slice, ref := e.swiftDataBytes(uint64(n-2)<<32|1, hi)
			if ref != 0 || !bytes.Equal(slice, b[1:n-2]) {
				t.Fatal("bad slice offset")
			}
			if invalid, _ := e.swiftDataBytes(uint64(n+1)<<32, hi); invalid != nil {
				t.Fatal("invalid slice returned bytes")
			}
		}
	}
}
