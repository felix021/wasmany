package frameworks

import "testing"

func TestSwiftEmptySetAndStartBucket(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	bridge := rt.SymbolHandlers[swiftSetFromObjC]
	start := rt.SymbolHandlers[swiftStartBucket]
	invoke := func(ptr, mask uint64) uint64 {
		rt.CPU.X[0], rt.CPU.X[1] = ptr, mask
		start(rt)
		return rt.CPU.X[0]
	}
	set := rt.CallObjC(rt.Classes["NSSet"].Addr, "set")
	for _, p := range []uint64{0, set} {
		rt.CPU.X[0] = p
		bridge(rt)
		storage := rt.CPU.X[0]
		if storage == 0 || storage != rt.DataSymbols["__swiftEmptySetSingleton"] ||
			rt.Mem.Read64(storage+0x10) != 0 || invoke(storage+0x38, 0) != 1 {
			t.Fatal("Swift cannot recognize the bridged empty Set's end index")
		}
	}
	set = rt.CallObjC(rt.Classes["NSSet"].Addr, "setWithObject:", rt.MakeNSString("value"))
	rt.CPU.X[0] = set
	bridge(rt)
	if rt.CPU.X[0] != 0 {
		t.Fatal("unsupported non-empty source silently became an empty Set")
	}
	words := rt.Mem.Calloc(2, 8)
	rt.Mem.Write64(words+8, 1<<7)
	if got := invoke(words, 127); got != 71 {
		t.Fatalf("first occupied bucket = %d, want 71", got)
	}
	rt.Mem.Write64(words, 1<<9)
	if got := invoke(words, 7); got != 8 {
		t.Fatalf("bucket beyond the table read as occupied: %d", got)
	}
	rt.Mem.Write64(words, 1<<3|1<<5)
	if got := invoke(words, 7); got != 3 {
		t.Fatalf("first occupied bucket = %d, want 3", got)
	}
}

func TestSwiftArrayBridgeAndURLValue(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	array := rt.SymbolHandlers[swiftArrayFromObjC]
	toNS := rt.SymbolHandlers["_$sSS10FoundationE19_bridgeToObjectiveCSo8NSStringCyF"]
	getURLType := rt.SymbolHandlers[swiftURLType]
	getURLType(rt)
	urlMeta := rt.CPU.X[0]
	getURLType(rt)
	if urlMeta == 0 || urlMeta != rt.CPU.X[0] {
		t.Fatal("URL type metadata did not keep a stable identity")
	}
	stringMeta := rt.DataSymbols[swiftStringType]
	path := "/data/fixture space #1"
	file := rt.CallObjC(rt.Classes["NSURL"].Addr, "fileURLWithPath:", rt.MakeNSString(path))
	checkArray := func(meta uint64, values []uint64) uint64 {
		t.Helper()
		source := e.MakeNSArray(values)
		rt.CPU.X[0], rt.CPU.X[1] = source, meta
		array(rt)
		storage := rt.CPU.X[0]
		if storage == 0 || storage == source || rt.Mem.Read64(storage+0x10) != uint64(len(values)) {
			t.Fatalf("wrong native Swift array storage %#x for %d entries", storage, len(values))
		}
		return storage
	}
	values := []string{"short", "Unicode bridge 中文文本 with spaces"}
	storage := checkArray(stringMeta, []uint64{rt.MakeNSString(values[0]), rt.MakeNSString(values[1])})
	for i, want := range values {
		p := storage + swiftArrayHeader + uint64(i)*16
		rt.CPU.X[0], rt.CPU.X[1] = rt.Mem.Read64(p), rt.Mem.Read64(p+8)
		toNS(rt)
		if got := rt.GoString(rt.CPU.X[0]); got != want {
			t.Fatalf("array entry %d = %q, want %q", i, got, want)
		}
	}
	storage = checkArray(urlMeta, []uint64{file})
	rt.CPU.X[20] = storage + swiftArrayHeader
	rt.SymbolHandlers["_$s10Foundation3URLV19_bridgeToObjectiveCSo5NSURLCyF"](rt)
	if rt.CPU.X[0] != file {
		t.Fatal("Swift URL did not bridge back to the original NSURL")
	}
	checkedPath, err := e.fileArgument(file, true)
	if checkedPath != path || err != nil {
		t.Fatalf("file URL resolved to %q, error %v", checkedPath, err)
	}
	for _, meta := range []uint64{stringMeta, urlMeta} {
		if got := checkArray(meta, nil); got != rt.DataSymbols["__swiftEmptyArrayStorage"] {
			t.Fatal("empty Array did not use canonical native storage")
		}
	}
	rt.CPU.X[0], rt.CPU.X[1] = e.MakeNSArray([]uint64{file}), stringMeta
	array(rt)
	if rt.CPU.X[0] != 0 {
		t.Fatal("a non-NSString object was silently converted to String")
	}
}
