package dex

import (
	"encoding/binary"
	"testing"
)

func TestVersionedResourceSelection(t *testing.T) {
	var config [64]byte
	binary.LittleEndian.PutUint32(config[:], 64)
	variant := func(sdk uint16) ResEntry {
		binary.LittleEndian.PutUint16(config[24:], sdk)
		rank, ok := resourceVariant(config[:], 34)
		if ok != (sdk <= 34) {
			t.Fatalf("sdk %d eligible %v", sdk, ok)
		}
		return ResEntry{StrVal: "file", sdkRank: rank}
	}
	base, v1, v30 := variant(0), variant(1), variant(30)
	variant(35)
	config[12] = 2 // landscape
	land := variant(32)
	if !v1.preferredTo(base) || !v30.preferredTo(v1) || v1.preferredTo(v30) || land.preferredTo(base) {
		t.Fatal("incorrect resource preference")
	}
	table := ResourceTable{ByID: map[uint32]ResEntry{1: base}}
	table.MergeFrom(&ResourceTable{ByID: map[uint32]ResEntry{1: v30}})
	if table.ByID[1].sdkRank != 31 {
		t.Fatal("split version ignored")
	}
}

func TestNightResourceSelectionAcrossSplits(t *testing.T) {
	var config [64]byte
	entry := func(mode byte, version uint16, name string) ResEntry {
		config[29] = mode
		binary.LittleEndian.PutUint16(config[24:], version)
		rank, ok := resourceVariant(config[:], 34)
		if !ok || rank != version+1 {
			t.Fatalf("mode %#x version %d rank %d eligible %v", mode, version, rank, ok)
		}
		return ResEntry{StrVal: name, sdkRank: rank}
	}
	base := entry(0, 34, "default")
	table := ResourceTable{ByID: map[uint32]ResEntry{1: base, 2: base}}
	table.MergeFrom(&ResourceTable{
		day:   map[uint32]ResEntry{1: entry(0x10, 8, "day")},
		night: map[uint32]ResEntry{1: entry(0x20, 29, "night"), 2: {StrVal: "landscape"}, 3: entry(0x20, 8, "only")},
	})
	table.MergeFrom(&ResourceTable{night: map[uint32]ResEntry{1: entry(0x20, 8, "old")}})
	for _, test := range []struct {
		id    uint32
		night bool
		want  string
	}{
		{1, true, "night"}, {1, false, "day"}, {2, true, "default"}, {3, false, ""}, {3, true, "only"},
	} {
		if got, ok := table.Lookup(test.id, test.night); got.StrVal != test.want || ok != (test.want != "") {
			t.Fatalf("lookup %+v got %q, %v", test, got.StrVal, ok)
		}
	}
}
