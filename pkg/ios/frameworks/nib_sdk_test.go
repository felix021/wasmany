package frameworks

import (
	"os"
	"testing"
)

func sdkNib(tb testing.TB) *Env {
	tb.Helper()
	path := os.Getenv("WASMANY_IOS_NIB_IPA")
	if path == "" {
		tb.Skip("set WASMANY_IOS_NIB_IPA to the IPA built by mobile/tests/nib/ios/build.sh")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return bootSDKIPA(tb, data, nil)
}

func TestSDKListNibRegistration(t *testing.T) {
	e := sdkNib(t)
	rt := e.RT
	screen := func(status, row, item string) (*UISnapshotNode, *UISnapshotNode, *UISnapshotNode) {
		t.Helper()
		s := e.ExportUI()
		if got, _ := findTaskNode(s.Root, "UILabel", status); got == nil {
			for _, child := range s.Root.Children {
				t.Logf("%s: %q (%d children)", child.Class, child.Text, len(child.Children))
			}
			t.Fatalf("missing %q", status)
		}
		_, tableRow := findTaskNode(s.Root, "UILabel", row)
		_, gridRow := findTaskNode(s.Root, "UILabel", item)
		if tableRow == nil || gridRow == nil || tableRow.Class != "SDCTextFieldCell" || gridRow.Class != "SDCActionCell" {
			t.Fatalf("missing %q/%q; table row %+v; grid row %+v", row, item, tableRow, gridRow)
		}
		return s.Root, tableRow, gridRow
	}
	root, tableRow, gridRow := screen("Nib ready", "Nib row 0", "Nib item 0")
	table, _ := findTaskNode(root, "UITableView", "")
	grid, _ := findTaskNode(root, "UICollectionView", "")
	source := e.getView(table.Ptr).table.source
	if faults := rt.CallObjC(source, "lifecycleErrors"); faults != 0 {
		t.Fatalf("invalid outlets, coder calls or awakening: %d", faults)
	}
	tableOutlets := rt.CallObjC(tableRow.Ptr, "textFieldContainer")
	gridOutlet := rt.CallObjC(gridRow.Ptr, "titleLabel")
	if tableOutlets == 0 || gridOutlet == 0 || tableOutlets == gridOutlet ||
		e.getView(tableRow.Ptr).cell.content == 0 || e.getView(gridRow.Ptr).cell.content == 0 {
		t.Fatal("nib did not bind separate instances and content views")
	}
	jump, _ := findTaskNode(root, "UIButton", "Jump")
	if jump == nil || !e.TapView(jump.Ptr) {
		t.Fatal("cannot tap Jump")
	}
	root, tableRow, gridRow = screen("Jumped with nib reuse", "Nib row 8000", "Nib item 6000")
	if !e.TapTableRow(tableRow.Ptr, tableRow.TableRow) || !e.TapTableRow(gridRow.Ptr, gridRow.TableRow) {
		t.Fatal("reused nib cells did not accept selection")
	}
	screen("Selected item 6000", "Nib row 8000", "Nib item 6000")

	for i := range 60 {
		e.ScrollTable(table.Ptr, float64(i*577*42))
		e.ScrollTable(grid.Ptr, float64(i*389*50))
	}
	if a, b := rt.CallObjC(source, "tableDecodes"), rt.CallObjC(source, "gridDecodes"); a > 9 || b > 17 {
		t.Fatalf("cold nib instances grew with scrolling: table %d, collection %d", a, b)
	}
	if faults := rt.CallObjC(source, "lifecycleErrors"); faults != 0 {
		t.Fatalf("nib connection or lifecycle failures after 60 jumps: %d", faults)
	}

	// The newer on-disk archive and the NSData factory use the same decoder.
	file := e.VFS.BundleDir + "/ActionCell.nib/objects-12.3+.nib"
	data, ok := e.VFS.ReadFile(file)
	if !ok {
		t.Fatal("missing current variant")
	}
	nibObject := rt.CallObjC(rt.Classes["UINib"].Addr, "nibWithData:bundle:", e.MakeNSData(data), 0)
	views := e.ReadNSArray(rt.CallObjC(nibObject, "instantiateWithOwner:options:", 0, 0))
	if len(views) != 1 || views[0] == gridRow.Ptr || rt.CallObjC(views[0], "titleLabel") == 0 {
		t.Fatal("NSData nib failed to instantiate an independent view")
	}
}

func BenchmarkSDKNibListWarmScroll(b *testing.B) {
	e := sdkNib(b)
	root := e.ExportUI().Root
	table, _ := findTaskNode(root, "UITableView", "")
	grid, _ := findTaskNode(root, "UICollectionView", "")
	e.ScrollTable(table.Ptr, 400)
	e.ScrollTable(grid.Ptr, 400)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		offset := float64(400 + i%2*600)
		e.ScrollTable(table.Ptr, offset)
		e.ScrollTable(grid.Ptr, offset)
	}
}
