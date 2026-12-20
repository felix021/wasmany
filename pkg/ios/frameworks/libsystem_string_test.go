package frameworks

import "testing"

func TestLibSystemDuplicateStrings(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	src := rt.Mem.AllocCString("example")
	for _, tc := range []struct {
		name  string
		limit uint64
		want  string
	}{{"_strdup", 0, "example"}, {"_strndup", 3, "exa"}, {"_strndup", 0, ""}} {
		rt.CPU.X[0], rt.CPU.X[1] = src, tc.limit
		rt.SymbolHandlers[tc.name](rt)
		dst := rt.CPU.X[0]
		if dst == 0 || dst == src || rt.Mem.ReadCString(dst) != tc.want {
			t.Fatalf("invalid %s copy", tc.name)
		}
		rt.Mem.Write8(dst, '!')
		rt.SymbolHandlers["_free"](rt)
		if rt.Mem.IsAlloc(dst) || rt.Mem.ReadCString(src) != "example" {
			t.Fatal("incorrect copy lifetime")
		}
	}
}

func TestCStringSearch(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	p := rt.Mem.AllocCString("a_b_\xff\x00z")
	q := rt.Mem.AllocCString("a_c")
	for _, tc := range []struct {
		name         string
		arg, n, want uint64
	}{
		{"_strchr", '_', 0, p + 1}, {"_strrchr", '_', 0, p + 3}, {"_strchr", 0, 0, p + 5},
		{"_strrchr", 0, 0, p + 5}, {"_strchr", 0x1ff, 0, p + 4}, {"_strchr", 'z', 0, 0},
		{"_strstr", rt.Mem.AllocCString("b_"), 0, p + 2}, {"_strlen", 0, 0, 5},
		{"_strncmp", q, 2, 0}, {"_strncmp", q, 3, ^uint64(0)}, {"_strnlen", 3, 0, 3},
		{"_memchr", 'z', 6, 0}, {"_memchr", 'z', 7, p + 6},
	} {
		rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = p, tc.arg, tc.n
		rt.SymbolHandlers[tc.name](rt)
		if got := rt.CPU.X[0]; got != tc.want {
			t.Errorf("%s got %#x want %#x", tc.name, got, tc.want)
		}
	}
	if n := testing.AllocsPerRun(100, func() {
		rt.CPU.X[0], rt.CPU.X[1] = p, '_'
		rt.SymbolHandlers["_strrchr"](rt)
	}); n != 0 {
		t.Errorf("%g allocations per strrchr", n)
	}
}
