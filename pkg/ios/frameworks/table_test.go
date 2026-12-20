package frameworks

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type tableScene struct {
	*Env
	ptr                     uint64
	count, requests, reused int
	selected                tableIndex
}

func newTableScene() *tableScene {
	e, root, _, _ := layoutScene()
	rt := e.RT
	s := &tableScene{Env: e, count: 5000}
	rt.RegisterHostClass("Rows", "UITableViewController")
	rt.RegisterHostClass("TestCell", "UITableViewCell")
	key := rt.MakeNSString("reuse")
	rt.AddMethod("Rows", "numberOfSectionsInTableView:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 3 })
	rt.AddMethod("Rows", "tableView:numberOfRowsInSection:", func(rt *objc.Runtime, self uint64, sel string) {
		if rt.CPU.X[3] == 1 {
			rt.CPU.X[0] = 0
		} else {
			rt.CPU.X[0] = uint64(s.count)
		}
	})
	rt.AddMethod("Rows", "tableView:cellForRowAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.requests++
		rt.CPU.X[0] = rt.CallObjC(rt.CPU.X[2], "dequeueReusableCellWithIdentifier:forIndexPath:", key, rt.CPU.X[3])
	})
	rt.AddMethod("TestCell", "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { s.reused++ })
	rt.AddMethod("Rows", "tableView:didSelectRowAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.selected = rt.GetHostObj(rt.CPU.X[3]).Data.(tableIndex)
	})
	vc := rt.CallObjC(rt.AllocHostObj("Rows", nil), "initWithStyle:", 0)
	s.ptr = rt.CallObjC(vc, "tableView")
	rt.CPU.SetD(0, 44)
	rt.CallObjC(s.ptr, "setRowHeight:")
	rt.WriteRectRegs(0, 0, 320, 220)
	rt.CallObjC(s.ptr, "setFrame:")
	rt.CallObjC(s.ptr, "registerClass:forCellReuseIdentifier:", rt.Classes["TestCell"].Addr, key)
	rt.CallObjC(root, "addSubview:", s.ptr)
	rt.CallObjC(s.ptr, "reloadData")
	return s
}

func TestTableReuseAndSelection(t *testing.T) {
	s := newTableScene()
	rt := s.RT
	table := s.getView(s.ptr).table
	if s.requests != 7 || table.total() != 10000 {
		t.Fatalf("initial %d / %d", s.requests, table.total())
	}
	old := table.rows[0]
	path := table.path(rt, 0)
	s.ExportUI()
	if s.requests != 7 {
		t.Fatal("unchanged export rebuilt rows")
	}
	if !s.ScrollTable(s.ptr, 5000*44) || s.requests != 16 || s.reused != 7 || len(table.rows) != 9 {
		t.Fatalf("jump requests=%d reuse=%d rows=%d", s.requests, s.reused, len(table.rows))
	}
	if s.TapTableRow(old, path) {
		t.Fatal("stale tap reached recycled cell")
	}
	p := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForRow:inSection:", 2, 2)
	cell := rt.CallObjC(s.ptr, "cellForRowAtIndexPath:", p)
	if cell == 0 || !s.TapTableRow(cell, table.path(rt, 5002)) || s.selected != (tableIndex{2, 2}) {
		t.Fatalf("selection %+v", s.selected)
	}
	if n := len(s.ReadNSArray(rt.CallObjC(s.ptr, "visibleCells"))); n != 5 {
		t.Fatalf("visible=%d", n)
	}
	s.ScrollTable(s.ptr, 5001*44)
	if s.requests != 17 || s.reused != 8 {
		t.Fatal("one row scroll should rebind only one cell")
	}
	if s.ScrollTable(s.ptr, math.NaN()) || s.ScrollTable(0, 0) {
		t.Fatal("invalid scroll accepted")
	}
	s.count = 1
	rt.CallObjC(s.ptr, "reloadData")
	if table.offset != 0 || len(table.rows) != 2 || table.selected != 0 {
		t.Fatal("stale rows or invalid offset after shrink")
	}
	rt.CallObjC(s.ptr, "setDataSource:", 0)
	if len(s.ExportUI().Root.Children[0].Children) != 0 {
		t.Fatal("old rows still attached")
	}
}

func BenchmarkTableScroll(b *testing.B) {
	s := newTableScene()
	s.ScrollTable(s.ptr, 5000*44)
	s.ScrollTable(s.ptr, 5001*44)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, float64(5000+i%2)*44)
	}
}

func variableTable() (*tableScene, *int) {
	s := newTableScene()
	rt := s.RT
	calls := 0
	rt.AddMethod("Rows", heightSelector, func(rt *objc.Runtime, self uint64, sel string) {
		calls++
		p := rt.GetHostObj(rt.CPU.X[3]).Data.(tableIndex)
		rt.CPU.SetD(0, 32+32*float64(p.row%2))
	})
	rt.CallObjC(s.ptr, "reloadData")
	return s, &calls
}

func TestTableEstimatedHeights(t *testing.T) {
	s, calls := variableTable()
	v := s.getView(s.ptr)
	list := v.table
	rt := s.RT
	if *calls != 7 || list.extent() != 440012 {
		t.Fatalf("calls %d extent %v", *calls, list.extent())
	}
	rt.CPU.SetD(0, 77)
	s.ScrollTable(s.ptr, 220012)
	if *calls != 16 || list.offset != 220020 || rt.CPU.GetD(0) != 77 {
		t.Fatalf("calls %d offset %v d0 %v", *calls, list.offset, rt.CPU.GetD(0))
	}
	if n := len(s.ReadNSArray(rt.CallObjC(s.ptr, "visibleCells"))); n != 5 {
		t.Fatalf("visible %d", n)
	}
	s.ExportUI()
	if *calls != 16 {
		t.Fatal("remeasured on export")
	}
	for pos := 1; pos <= 3; pos++ {
		i := pos*1000 + 1
		rt.CallObjC(s.ptr, "scrollToRowAtIndexPath:atScrollPosition:animated:", list.path(rt, i), uint64(pos), 0)
		row := s.getView(list.rows[i])
		if row.Frame[1]-list.offset != float64(pos-1)*78 || row.Frame[3] != 64 {
			t.Fatalf("position %d, frame %v, offset %v", pos, row.Frame, list.offset)
		}
	}
	if *calls > 60 {
		t.Fatalf("jump measured skipped rows: %d", *calls)
	}
	s.ScrollTable(s.ptr, 1e9)
	if list.offset+220 != list.extent() || s.getView(list.rows[9999]).Frame[1]+64 != list.extent() {
		t.Fatal("bottom not anchored")
	}
	before := *calls
	rt.WriteRectRegs(0, 0, 280, 220)
	rt.CallObjC(s.ptr, "setFrame:")
	s.layoutTable(v)
	if *calls == before {
		t.Fatal("stale height cache after resize")
	}
	rt.CallObjC(s.ptr, "setDelegate:", 0)
	s.layoutTable(v)
	if list.heights != nil || list.extent() != 440000 {
		t.Fatal("stale delegate")
	}
}

func TestTableExactHeights(t *testing.T) {
	s, calls := variableTable()
	rt := s.RT
	list := s.getView(s.ptr).table
	s.count = 101
	*calls = 0
	rt.CPU.SetD(0, 0)
	rt.CallObjC(s.ptr, "setEstimatedRowHeight:")
	rt.CallObjC(s.ptr, "reloadData")
	if *calls != 202 || list.extent() != 9664 {
		t.Fatalf("calls %d extent %v", *calls, list.extent())
	}
	y := 0.0
	for i := 0; i < 202; i++ {
		size := 32 + 32*float64(i%101%2)
		if list.heights.index(y) != i || list.heights.index(y+size-0.5) != i || list.heights.top(i) != y {
			t.Fatalf("row %d y %v", i, y)
		}
		y += size
	}
	if list.heights.index(y) != 202 {
		t.Fatal("end")
	}
	s.count = 0
	rt.CallObjC(s.ptr, "reloadData")
	if list.heights != nil || list.extent() != 0 || len(list.rows) != 0 {
		t.Fatal("stale measurements after reload")
	}
}

func BenchmarkTableVariableScroll(b *testing.B) {
	s, _ := variableTable()
	s.ScrollTable(s.ptr, 220012)
	s.ScrollTable(s.ptr, 220052)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, float64(220020+i%2*32))
	}
}

func TestTableHiddenRows(t *testing.T) {
	s := newTableScene()
	rt := s.RT
	s.count = 4
	rt.AddMethod("Rows", heightSelector, func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GetHostObj(rt.CPU.X[3]).Data.(tableIndex)
		if p.row%2 == 0 {
			rt.CPU.SetD(0, 0)
		} else {
			rt.CPU.SetD(0, 37.5)
		}
	})
	rt.CallObjC(s.ptr, "reloadData")
	list := s.getView(s.ptr).table
	if list.extent() != 150 || len(list.rows) != 4 || list.rows[0] != 0 || s.getView(list.rows[5]).Frame[1] != 75 {
		t.Fatalf("hidden rows %v extent %v", list.rows, list.extent())
	}
}

func automaticTable() *tableScene {
	s := newTableScene()
	rt := s.RT
	key := rt.MakeNSString("reuse")
	text := rt.MakeNSString("一二三四五六七八九十")
	rt.CPU.SetD(0, 16)
	font := rt.CallObjC(rt.Classes["UIFont"].Addr, "systemFontOfSize:")
	rt.AddMethod("Rows", "tableView:cellForRowAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		table, path := rt.CPU.X[2], rt.CPU.X[3]
		s.requests++
		cell := rt.CallObjC(table, "dequeueReusableCellWithIdentifier:forIndexPath:", key, path)
		content := rt.CallObjC(cell, "contentView")
		var label uint64
		if children := s.getView(content).Subviews; len(children) > 0 {
			label = children[0]
		} else {
			label = rt.AllocHostObj("UILabel", nil)
			rt.CallObjC(content, "addSubview:", label)
			rt.CallObjC(label, "setNumberOfLines:", 0)
			rt.CallObjC(label, "setFont:", font)
			for _, a := range []struct {
				name string
				n    float64
			}{{"leadingAnchor", 10}, {"trailingAnchor", -10}, {"topAnchor", 6}, {"bottomAnchor", -6}} {
				start, end := rt.CallObjC(label, a.name), rt.CallObjC(content, a.name)
				rt.CPU.SetD(0, a.n)
				rt.CallObjC(rt.CallObjC(start, "constraintEqualToAnchor:constant:", end), "setActive:", 1)
			}
		}
		rt.CallObjC(label, "setText:", text)
		rt.CPU.X[0] = cell
	})
	rt.CPU.SetD(0, -1)
	rt.CallObjC(s.ptr, "setRowHeight:")
	s.requests, s.reused = 0, 0
	rt.CallObjC(s.ptr, "reloadData")
	return s
}

func TestTableAutomaticContent(t *testing.T) {
	s := automaticTable()
	rt := s.RT
	msg := rt.CallObjC
	v := s.getView(s.ptr)
	list := v.table
	row := func(i int) *UIViewNode { return s.getView(list.rows[i]) }
	if s.requests != 9 || row(0).Frame[3] != 32 {
		t.Fatalf("requests %d first height %v", s.requests, row(0).Frame)
	}
	label := s.getView(row(0).cell.content).Subviews[0]
	msg(label, "setText:", rt.MakeNSString("one\ntwo\nthree"))
	s.ExportUI()
	if row(0).Frame[3] != 72 || row(1).Frame[1] != 72 || s.requests != 9 {
		t.Fatal("visible edit did not resize", row(0).Frame, row(1).Frame, s.requests)
	}
	msg(label, "setNumberOfLines:", 2)
	s.ExportUI()
	if row(0).Frame[3] != 52 {
		t.Fatal("line cap", row(0).Frame)
	}
	rt.WriteRectRegs(0, 0, 100, 220)
	msg(s.ptr, "setFrame:")
	s.ExportUI()
	if row(1).Frame[3] != 52 {
		t.Fatal("width change", row(1).Frame)
	}
	before := s.requests
	s.ScrollTable(s.ptr, list.heights.top(5000))
	if row(5000).Frame[1] != list.offset || s.requests-before > 10 || len(list.heights.measured) > 25 {
		t.Fatal("jump", list.offset, row(5000).Frame, s.requests, len(list.heights.measured))
	}
	s.ScrollTable(s.ptr, 1e9)
	if row(9999).Frame[1]+row(9999).Frame[3] != list.offset+220 {
		t.Fatal("bottom alignment")
	}
	msg(s.ptr, "scrollToRowAtIndexPath:atScrollPosition:animated:", list.path(rt, 3010), 2, 0)
	if row(3010).Frame[1]-list.offset != 84 {
		t.Fatal("center alignment", row(3010).Frame, list.offset)
	}
	before = s.requests
	s.ExportUI()
	s.ExportUI()
	if s.requests != before {
		t.Fatal("unchanged export rebound cells")
	}
}

func TestTableMixedAutomaticAndExact(t *testing.T) {
	s := automaticTable()
	rt := s.RT
	rt.AddMethod("Rows", heightSelector, func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GetHostObj(rt.CPU.X[3]).Data.(tableIndex)
		rt.CPU.SetD(0, []float64{-1, 0, 60}[p.row%3])
	})
	s.requests = 0
	rt.CPU.SetD(0, 0)
	rt.CallObjC(s.ptr, "setEstimatedRowHeight:")
	rt.CallObjC(s.ptr, "reloadData")
	list := s.getView(s.ptr).table
	if list.rows[1] != 0 || list.heights.measured[0] != 32 || list.heights.measured[2] != 60 || s.requests > 10 {
		t.Fatal("mixed heights", s.requests, list.heights.measured[0], list.heights.measured[2])
	}
}

func BenchmarkTableAutomaticScroll(b *testing.B) {
	s := automaticTable()
	s.ScrollTable(s.ptr, 160000)
	y := s.getView(s.ptr).table.offset
	s.ScrollTable(s.ptr, y+32)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, y+float64(i%2)*32)
	}
}
