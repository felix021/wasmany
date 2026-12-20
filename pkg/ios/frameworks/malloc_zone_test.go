package frameworks

import (
	"os"
	"testing"
)

func TestMallocZone(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	call := func(name string, args ...uint64) uint64 {
		copy(rt.CPU.X[:], args)
		rt.SymbolHandlers["_"+name](rt)
		return rt.CPU.X[0]
	}
	z := call("malloc_default_zone")
	if z == 0 || z != call("malloc_default_zone") {
		t.Fatal("unstable default zone")
	}
	p := call("malloc_zone_memalign", z, 4096, 193)
	if p == 0 || p%4096 != 0 || call("malloc_size", p) != 208 || call("malloc_zone_from_ptr", p) != z {
		t.Fatal("invalid aligned allocation")
	}
	if call("malloc_zone_calloc", z, ^uint64(0), 8) != 0 || call("malloc_zone_realloc", z, p, ^uint64(0)) != 0 || !rt.Mem.IsAlloc(p) {
		t.Fatal("overflow or failed realloc lost allocation")
	}
	call("malloc_zone_free", z+1, p)
	if !rt.Mem.IsAlloc(p) {
		t.Fatal("wrong zone freed live block")
	}
	call("malloc_zone_free", z, p)
	if call("malloc_size", p) != 0 || call("malloc_zone_from_ptr", p) != 0 {
		t.Fatal("released block remains live")
	}
	out := rt.Mem.Calloc(1, 8)
	rt.Mem.Write64(out, 42)
	if call("posix_memalign", out, 24, 80) != 22 || call("posix_memalign", out, 16, ^uint64(0)) != 12 || rt.Mem.Read64(out) != 42 {
		t.Fatal("failed alignment modified output")
	}
}

func TestSDKMallocZone(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_HEAP_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_HEAP_IPA from IOS_GUEST=heap bash mobile/tests/anchors.sh")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, b, nil)
	s := e.ExportUI()
	if n, _ := findTaskNode(s.Root, "UILabel", "140 MiB verified"); n == nil {
		t.Fatal("SDK zone callback or heap growth failed")
	}
}
