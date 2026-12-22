package frameworks

import (
	"encoding/binary"
	"math"
	"slices"
	"sort"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func buildTestBPlistHeaderNib() []byte {
	type writer struct{ objs [][]byte }
	w := &writer{}
	addRaw := func(b []byte) int {
		idx := len(w.objs)
		w.objs = append(w.objs, b)
		return idx
	}
	lenHdr := func(kind byte, n int) []byte {
		if n < 0x0f {
			return []byte{kind | byte(n)}
		}
		return []byte{kind | 0x0f, 0x11, byte(n >> 8), byte(n)}
	}
	addStr := func(s string) int {
		out := append(lenHdr(0x50, len(s)), s...)
		return addRaw(out)
	}
	addInt := func(v int64) int {
		var b [9]byte
		b[0] = 0x13
		binary.BigEndian.PutUint64(b[1:], uint64(v))
		return addRaw(b[:])
	}
	addUID := func(u int) int {
		return addRaw([]byte{0x81, byte(u >> 8), byte(u)})
	}
	addArr := func(refs ...int) int {
		out := lenHdr(0xa0, len(refs))
		for _, r := range refs {
			out = append(out, byte(r>>8), byte(r))
		}
		return addRaw(out)
	}
	addDict := func(pairs ...int) int {
		n := len(pairs) / 2
		out := lenHdr(0xd0, n)
		for i := 0; i < n; i++ {
			out = append(out, byte(pairs[i*2]>>8), byte(pairs[i*2]))
		}
		for i := 0; i < n; i++ {
			out = append(out, byte(pairs[i*2+1]>>8), byte(pairs[i*2+1]))
		}
		return addRaw(out)
	}

	kClass := addStr("$class")
	kClassname := addStr("$classname")
	kClasses := addStr("$classes")
	kNSObjects := addStr("NS.objects")
	makeClass := func(names ...string) int {
		refs := make([]int, len(names))
		for i, n := range names {
			refs[i] = addStr(n)
		}
		return addDict(kClassname, refs[0], kClasses, addArr(refs...))
	}

	// UID table:
	// 0: "$null"
	// 1: root container
	// 2: UITableViewHeaderFooterView (UIClassSwapper -> NibBannerHeader)
	// 3: contentView (UIView)
	// 4: titleLabel (UILabel)
	// 5: contentView.subviews [4]
	// 6: header.subviews [3]
	// 7: topLevel [2]
	// 8: allObjects [2, 3, 4]
	// 9..13: classes
	uNull := addStr("$null")
	uLabel := addDict(
		kClass, addUID(12),
		addStr("UIBounds"), addStr("{{0, 0}, {280, 24}}"),
		addStr("UICenter"), addStr("{156, 18}"),
		addStr("UIText"), addStr("BPlist Header"),
		addStr("UITag"), addInt(77),
	)
	uContentSubs := addDict(kClass, addUID(10), kNSObjects, addArr(addUID(4)))
	uContent := addDict(
		kClass, addUID(11),
		addStr("UIBounds"), addStr("{{0, 0}, {320, 36}}"),
		addStr("UICenter"), addStr("{160, 18}"),
		addStr("UISubviews"), addUID(5),
	)
	uHeaderSubs := addDict(kClass, addUID(10), kNSObjects, addArr(addUID(3)))
	uHeader := addDict(
		kClass, addUID(13),
		addStr("UIClassName"), addStr("NibBannerHeader"),
		addStr("UIOriginalClassName"), addStr("UITableViewHeaderFooterView"),
		addStr("UIBounds"), addStr("{{0, 0}, {320, 36}}"),
		addStr("UICenter"), addStr("{160, 18}"),
		addStr("UISubviews"), addUID(6),
		addStr("UIContentView"), addUID(3),
		addStr("UITextLabel"), addUID(4),
	)
	uTop := addDict(kClass, addUID(10), kNSObjects, addArr(addUID(2)))
	uAll := addDict(kClass, addUID(10), kNSObjects, addArr(addUID(2), addUID(3), addUID(4)))
	uRoot := addDict(
		kClass, addUID(9),
		addStr("UINibTopLevelObjectsKey"), addUID(7),
		addStr("UINibObjectsKey"), addUID(8),
	)

	cNSObject := makeClass("NSObject")
	cNSArray := makeClass("NSArray", "NSObject")
	cUIView := makeClass("UIView", "UIResponder", "NSObject")
	cUILabel := makeClass("UILabel", "UIView", "UIResponder", "NSObject")
	cSwapper := makeClass("UIClassSwapper", "NSObject")

	uidArr := addArr(
		uNull,       // 0
		uRoot,       // 1
		uHeader,     // 2
		uContent,    // 3
		uLabel,      // 4
		uContentSubs, // 5
		uHeaderSubs, // 6
		uTop,        // 7
		uAll,        // 8
		cNSObject,   // 9
		cNSArray,    // 10
		cUIView,     // 11
		cUILabel,    // 12
		cSwapper,    // 13
	)
	top := addDict(
		addStr("$version"), addInt(100000),
		addStr("$archiver"), addStr("NSKeyedArchiver"),
		addStr("$objects"), uidArr,
		addStr("$top"), addDict(addStr("root"), addUID(1)),
	)

	out := []byte("bplist00")
	offsets := make([]int, len(w.objs))
	for i, obj := range w.objs {
		offsets[i] = len(out)
		out = append(out, obj...)
	}
	offStart := len(out)
	for _, off := range offsets {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(off))
		out = append(out, b[:]...)
	}
	var trailer [32]byte
	trailer[6] = 4
	trailer[7] = 2
	binary.BigEndian.PutUint64(trailer[8:16], uint64(len(w.objs)))
	binary.BigEndian.PutUint64(trailer[16:24], uint64(top))
	binary.BigEndian.PutUint64(trailer[24:32], uint64(offStart))
	return append(out, trailer[:]...)
}

func TestScrollViewNavigationTabOcclusionAndCallbacks(t *testing.T) {
	e, _, _, _ := layoutScene()
	e.SetLogicalViewport(390, 844, 3, false)
	rt := e.RT

	var viewHooks, vcHooks, scrollHooks int
	rt.RegisterHostClass("SafeTrackScrollView", "UIScrollView")
	rt.AddMethod("SafeTrackScrollView", "safeAreaInsetsDidChange", func(rt *objc.Runtime, self uint64, _ string) {
		viewHooks++
	})
	rt.RegisterHostClass("SafeTrackVC", "UIViewController")
	rt.AddMethod("SafeTrackVC", "viewSafeAreaInsetsDidChange", func(rt *objc.Runtime, self uint64, _ string) {
		vcHooks++
	})
	rt.AddMethod("SafeTrackVC", "scrollViewDidChangeAdjustedContentInset:", func(rt *objc.Runtime, self uint64, _ string) {
		scrollHooks++
	})

	window := rt.AllocHostObj("UIWindow", nil)
	rt.WriteRectRegs(0, 0, 390, 844)
	rt.CallObjC(window, "initWithFrame:")

	rootVC := rt.CallObjC(rt.AllocHostObj("SafeTrackVC", nil), "init")
	vcView := rt.CallObjC(rootVC, "view")
	sv := rt.AllocHostObj("SafeTrackScrollView", nil)
	rt.WriteRectRegs(0, 0, 390, 844)
	rt.CallObjC(sv, "initWithFrame:")
	rt.CPU.SetD(0, 600)
	rt.CPU.SetD(1, 1400)
	rt.CallObjC(sv, "setContentSize:")
	rt.CallObjC(sv, "setDelegate:", rootVC)
	rt.CallObjC(vcView, "addSubview:", sv)

	nav := rt.CallObjC(rt.AllocHostObj("UINavigationController", nil), "initWithRootViewController:", rootVC)
	tabs := rt.CallObjC(rt.AllocHostObj("UITabBarController", nil), "init")
	rt.CallObjC(tabs, "setViewControllers:", e.MakeNSArray([]uint64{nav}))
	rt.CallObjC(window, "setRootViewController:", tabs)
	rt.CallObjC(window, "makeKeyAndVisible")

	// Mounted inside UIWindow + visible translucent UINavigationBar (47+44=91) + visible UITabBar (49):
	gotSafe := rt.CallUIEdgeInsets(sv, "safeAreaInsets")
	gotAdj := rt.CallUIEdgeInsets(sv, "adjustedContentInset")
	wantInitial := [4]float64{91, 0, 49, 0}
	if gotSafe != wantInitial || gotAdj != wantInitial {
		t.Fatalf("initial safe=%v adjusted=%v, want %v", gotSafe, gotAdj, wantInitial)
	}
	if viewHooks == 0 || vcHooks == 0 || scrollHooks == 0 {
		t.Fatalf("expected initial mount safe area callbacks, got view=%d vc=%d scroll=%d", viewHooks, vcHooks, scrollHooks)
	}
	if yOff := e.getView(sv).Bounds[1]; yOff != -91 {
		t.Fatalf("pinned top contentOffset.y = %v, want -91", yOff)
	}

	// Hide navigation bar -> top inset drops from 91 to 47, pinned offset follows -91 -> -47.
	prevScrollHooks := scrollHooks
	rt.CallObjC(nav, "setNavigationBarHidden:animated:", 1, 0)
	if got := rt.CallUIEdgeInsets(sv, "adjustedContentInset"); got != [4]float64{47, 0, 49, 0} {
		t.Fatalf("after hiding nav bar adjusted=%v, want [47 0 49 0]", got)
	}
	if yOff := e.getView(sv).Bounds[1]; yOff != -47 || scrollHooks <= prevScrollHooks {
		t.Fatalf("after hiding nav bar offset.y=%v hooks=%d->%d", yOff, prevScrollHooks, scrollHooks)
	}
	rt.CallObjC(nav, "setNavigationBarHidden:animated:", 0, 0)

	// Set additionalSafeAreaInsets (including horizontal insets on a horizontally scrollable view).
	rt.WriteRectRegs(10, 12, 6, 16)
	rt.CallObjC(rootVC, "setAdditionalSafeAreaInsets:")
	if got := rt.CallUIEdgeInsets(sv, "adjustedContentInset"); got != [4]float64{101, 12, 55, 16} {
		t.Fatalf("with additionalSafeAreaInsets adjusted=%v, want [101 12 55 16]", got)
	}

	// Opaque navigation bar shifts child VC view below 91pt bar so top bar no longer occludes it.
	bar := rt.CallObjC(nav, "navigationBar")
	rt.CallObjC(bar, "setTranslucent:", 0)
	if f := e.getView(vcView).Frame; f[1] != 91 || f[3] != 795-91 {
		t.Fatalf("opaque nav bar child VC frame = %v, want y=91 h=%v", f, 795-91)
	}
	rt.CallObjC(bar, "setTranslucent:", 1)

	// Pushing detail controller with hidesBottomBarWhenPushed = YES removes 49pt tab bar occlusion -> 34pt home indicator.
	detailVC := rt.CallObjC(rt.AllocHostObj("SafeTrackVC", nil), "init")
	rt.CallObjC(detailVC, "setHidesBottomBarWhenPushed:", 1)
	detailView := rt.CallObjC(detailVC, "view")
	detailSV := rt.AllocHostObj("SafeTrackScrollView", nil)
	rt.WriteRectRegs(0, 0, 390, 844)
	rt.CallObjC(detailSV, "initWithFrame:")
	rt.CPU.SetD(0, 390)
	rt.CPU.SetD(1, 1200)
	rt.CallObjC(detailSV, "setContentSize:")
	rt.CallObjC(detailView, "addSubview:", detailSV)
	rt.CallObjC(nav, "pushViewController:animated:", detailVC, 0)
	if got := rt.CallUIEdgeInsets(detailSV, "adjustedContentInset"); got != [4]float64{91, 0, 34, 0} {
		t.Fatalf("hidesBottomBarWhenPushed detail adjusted=%v, want [91 0 34 0]", got)
	}
}

func TestTableViewSectionHeadersFootersAndBPlistNibReuse(t *testing.T) {
	e, root, _, _ := layoutScene()
	rt := e.RT

	// Stage a legacy bplist00 NSKeyedArchiver nib inside a .nib directory bundle (`keyedobjects.nib`).
	nibDir := e.VFS.BundleDir + "/BannerHeader.nib"
	e.VFS.MkdirAll(nibDir)
	e.VFS.WriteFile(nibDir+"/keyedobjects.nib", buildTestBPlistHeaderNib())

	rt.RegisterHostClass("NibBannerHeader", "UITableViewHeaderFooterView")
	var headerReused int
	rt.AddMethod("NibBannerHeader", "prepareForReuse", func(rt *objc.Runtime, self uint64, _ string) {
		headerReused++
	})

	rt.RegisterHostClass("SectionedTableSource", "UITableViewController")
	cellID := rt.MakeNSString("rowCell")
	clsHFID := rt.MakeNSString("clsFooter")
	nibHFID := rt.MakeNSString("nibHeader")

	var willHeaders, didEndHeaders int
	rt.AddMethod("SectionedTableSource", "numberOfSectionsInTableView:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 6
	})
	rt.AddMethod("SectionedTableSource", "tableView:numberOfRowsInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 4
	})
	rt.AddMethod("SectionedTableSource", "tableView:cellForRowAtIndexPath:", func(rt *objc.Runtime, self uint64, _ string) {
		tv, path := rt.CPU.X[2], rt.CPU.X[3]
		cell := rt.CallObjC(tv, "dequeueReusableCellWithIdentifier:forIndexPath:", cellID, path)
		p := rt.GetHostObj(path).Data.(tableIndex)
		lbl := rt.CallObjC(cell, "textLabel")
		rt.CallObjC(lbl, "setText:", rt.MakeNSString("Row"))
		_ = p
		rt.CPU.X[0] = cell
	})
	rt.AddMethod("SectionedTableSource", "tableView:titleForHeaderInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		sec := int(rt.CPU.X[3])
		if sec%2 == 0 {
			rt.CPU.X[0] = rt.MakeNSString("Title Header")
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("SectionedTableSource", "tableView:viewForHeaderInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		tv, sec := rt.CPU.X[2], int(rt.CPU.X[3])
		if sec%2 == 1 {
			hf := rt.CallObjC(tv, "dequeueReusableHeaderFooterViewWithIdentifier:", nibHFID)
			rt.CPU.X[0] = hf
			return
		}
		rt.CPU.X[0] = 0 // Fall back to titleForHeaderInSection: for even sections!
	})
	rt.AddMethod("SectionedTableSource", "tableView:heightForHeaderInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		sec := int(rt.CPU.X[3])
		if sec%2 == 1 {
			rt.CPU.SetD(0, 36)
		} else {
			rt.CPU.SetD(0, 30)
		}
	})
	rt.AddMethod("SectionedTableSource", "tableView:viewForFooterInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		tv := rt.CPU.X[2]
		hf := rt.CallObjC(tv, "dequeueReusableHeaderFooterViewWithIdentifier:", clsHFID)
		lbl := rt.CallObjC(hf, "textLabel")
		rt.CallObjC(lbl, "setText:", rt.MakeNSString("Section Footer"))
		rt.CPU.X[0] = hf
	})
	rt.AddMethod("SectionedTableSource", "tableView:heightForFooterInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.SetD(0, 20)
	})
	rt.AddMethod("SectionedTableSource", "tableView:willDisplayHeaderView:forSection:", func(rt *objc.Runtime, self uint64, _ string) {
		willHeaders++
	})
	rt.AddMethod("SectionedTableSource", "tableView:didEndDisplayingHeaderView:forSection:", func(rt *objc.Runtime, self uint64, _ string) {
		didEndHeaders++
	})

	vc := rt.CallObjC(rt.AllocHostObj("SectionedTableSource", nil), "initWithStyle:", 0) // Plain style (sticky headers)
	tv := rt.CallObjC(vc, "tableView")
	rt.CPU.SetD(0, 40)
	rt.CallObjC(tv, "setRowHeight:")
	rt.WriteRectRegs(0, 0, 320, 240)
	rt.CallObjC(tv, "setFrame:")
	rt.CallObjC(tv, "registerClass:forCellReuseIdentifier:", rt.Classes["UITableViewCell"].Addr, cellID)
	rt.CallObjC(tv, "registerClass:forHeaderFooterViewReuseIdentifier:", rt.Classes["UITableViewHeaderFooterView"].Addr, clsHFID)
	nibObj := rt.CallObjC(rt.Classes["UINib"].Addr, "nibWithNibName:bundle:", rt.MakeNSString("BannerHeader"), 0)
	rt.CallObjC(tv, "registerNib:forHeaderFooterViewReuseIdentifier:", nibObj, nibHFID)
	rt.CallObjC(root, "addSubview:", tv)
	rt.CallObjC(tv, "reloadData")

	// Section 0: header=30 (0..30), 4 rows=160 (30..190), footer=20 (190..210) => total 210
	// Section 1: header=36 (210..246), 4 rows=160 (246..406), footer=20 (406..426) => total 216
	// 3 even sections * 210 + 3 odd sections * 216 = 630 + 648 = 1278.
	table := e.getView(tv).table
	if got := table.extent(); got != 1278 {
		t.Fatalf("sectioned table extent = %v, want 1278", got)
	}
	p10 := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForRow:inSection:", 0, 1)
	if r := table.itemFrame(table.index(rt, p10), 320); r != [4]float64{0, 246, 320, 40} {
		t.Fatalf("section 1 row 0 frame = %v, want [0 246 320 40]", r)
	}

	// Verify bplist00 nib-instantiated UITableViewHeaderFooterView for section 1!
	h1 := rt.CallObjC(tv, "headerViewForSection:", 1)
	if h1 == 0 || !rt.IsKindOfClass(h1, rt.Classes["NibBannerHeader"]) {
		t.Fatalf("section 1 header view = %#x (expected NibBannerHeader)", h1)
	}
	tag77 := rt.CallObjC(h1, "viewWithTag:", 77)
	if tag77 == 0 || rt.GoString(rt.CallObjC(tag77, "text")) != "BPlist Header" {
		t.Fatalf("bplist00 header label missing or wrong text (ptr=%#x)", tag77)
	}

	// Scroll into section 0 (offset = 80) -> plain-style header 0 pins at y = 80!
	e.ScrollTable(tv, 80)
	h0 := rt.CallObjC(tv, "headerViewForSection:", 0)
	if h0 == 0 || e.getView(h0).Frame[1] != 80 {
		t.Fatalf("sticky plain header 0 frame = %v, want y=80", e.getView(h0).Frame)
	}

	// Scroll down to bottom so section 1 header recycles and section 3/5 reuses NibBannerHeader!
	e.ScrollTable(tv, 900)
	if willHeaders == 0 || didEndHeaders == 0 || headerReused == 0 {
		t.Fatalf("expected header lifecycle & reuse callbacks: will=%d didEnd=%d reused=%d", willHeaders, didEndHeaders, headerReused)
	}

	// Verify navigation memory collector traces table header/footer pools without turning opaque!
	rt.Img = &macho.Image{}
	e.beginNavigationInput()
	orphanVC := rt.CallObjC(rt.AllocHostObj("SectionedTableSource", nil), "initWithStyle:", 1)
	orphanTV := rt.CallObjC(orphanVC, "tableView")
	rt.CallObjC(orphanTV, "registerNib:forHeaderFooterViewReuseIdentifier:", nibObj, nibHFID)
	rt.CallObjC(orphanTV, "reloadData")
	_ = e.makeNSEnumerator([]uint64{rt.MakeNSString("temp")})
	rt.CPU.X = [31]uint64{}
	e.collectNavigationObjects()
	if e.navigationMemory.opaque {
		t.Fatal("navigation collector turned opaque on UITableView header/footer or NSEnumerator")
	}
	if rt.GetHostObj(orphanVC) != nil || rt.GetHostObj(orphanTV) != nil {
		t.Fatal("orphan sectioned UITableViewController was not reclaimed")
	}
}

func TestCollectionViewPerSectionFlowInsetsAndSpacing(t *testing.T) {
	e, root, _, _ := layoutScene()
	rt := e.RT

	rt.RegisterHostClass("PerSectionFlowSource", "NSObject")
	cellID := rt.MakeNSString("gridCell")
	rt.AddMethod("PerSectionFlowSource", "numberOfSectionsInCollectionView:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 2
	})
	rt.AddMethod("PerSectionFlowSource", "collectionView:numberOfItemsInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 4
	})
	rt.AddMethod("PerSectionFlowSource", "collectionView:cellForItemAtIndexPath:", func(rt *objc.Runtime, self uint64, _ string) {
		cv, path := rt.CPU.X[2], rt.CPU.X[3]
		rt.CPU.X[0] = rt.CallObjC(cv, "dequeueReusableCellWithReuseIdentifier:forIndexPath:", cellID, path)
	})
	rt.AddMethod("PerSectionFlowSource", "collectionView:layout:insetForSectionAtIndex:", func(rt *objc.Runtime, self uint64, _ string) {
		sec := rt.CPU.X[4]
		if sec == 0 {
			// width 320 - 10 - 10 = 300; item 80, gap 20 -> 3 lanes (80*3 + 20*2 = 280 <= 300, pitch = 110)
			rt.WriteRectRegs(12, 10, 18, 10)
		} else {
			// width 320 - 60 - 60 = 200; item 80, gap 30 -> 2 lanes (80*2 + 30 = 190 <= 200, pitch = 120)
			rt.WriteRectRegs(20, 60, 24, 60)
		}
	})
	rt.AddMethod("PerSectionFlowSource", "collectionView:layout:minimumLineSpacingForSectionAtIndex:", func(rt *objc.Runtime, self uint64, _ string) {
		if rt.CPU.X[4] == 0 {
			rt.CPU.SetD(0, 15)
		} else {
			rt.CPU.SetD(0, 30)
		}
	})
	rt.AddMethod("PerSectionFlowSource", "collectionView:layout:minimumInteritemSpacingForSectionAtIndex:", func(rt *objc.Runtime, self uint64, _ string) {
		if rt.CPU.X[4] == 0 {
			rt.CPU.SetD(0, 20)
		} else {
			rt.CPU.SetD(0, 30)
		}
	})

	flowPtr := rt.AllocHostObj("UICollectionViewFlowLayout", nil)
	rt.CPU.SetD(0, 80)
	rt.CPU.SetD(1, 50)
	rt.CallObjC(flowPtr, "setItemSize:")

	cv := rt.AllocHostObj("UICollectionView", nil)
	rt.WriteRectRegs(0, 0, 320, 400)
	cv = rt.CallObjC(cv, "initWithFrame:collectionViewLayout:", flowPtr)
	src := rt.AllocHostObj("PerSectionFlowSource", nil)
	rt.CallObjC(cv, "setDataSource:", src)
	rt.CallObjC(cv, "setDelegate:", src)
	rt.CallObjC(cv, "registerClass:forCellWithReuseIdentifier:", rt.Classes["UICollectionViewCell"].Addr, cellID)
	rt.CallObjC(root, "addSubview:", cv)
	rt.CallObjC(cv, "reloadData")

	table := e.getView(cv).table
	// Section 0: top=12, 2 lines of 50 with lineSpacing=15 => 12 + (50 + 15 + 50) + 18 = 145.
	// Item (0, 0): x=10, y=12; Item (0, 2): x=10+2*110=230, y=12; Item (0, 3): x=10, y=12+65=77.
	if f := table.itemFrame(0, 320); f != [4]float64{10, 12, 80, 50} {
		t.Fatalf("item (0,0) frame = %v, want [10 12 80 50]", f)
	}
	if f := table.itemFrame(2, 320); f != [4]float64{230, 12, 80, 50} {
		t.Fatalf("item (0,2) frame = %v, want [230 12 80 50]", f)
	}
	if f := table.itemFrame(3, 320); f != [4]float64{10, 77, 80, 50} {
		t.Fatalf("item (0,3) frame = %v, want [10 77 80 50]", f)
	}
	// Section 1 starts at 145 + top=20 = 165; 2 lanes (pitch = (200-80)/1 = 120), 2 lines with lineSpacing=30:
	// Item (1, 0): x=60, y=165; Item (1, 1): x=180, y=165; Item (1, 2): x=60, y=165+50+30=245.
	if f := table.itemFrame(4, 320); f != [4]float64{60, 165, 80, 50} {
		t.Fatalf("item (1,0) frame = %v, want [60 165 80 50]", f)
	}
	if f := table.itemFrame(5, 320); f != [4]float64{180, 165, 80, 50} {
		t.Fatalf("item (1,1) frame = %v, want [180 165 80 50]", f)
	}
	if f := table.itemFrame(6, 320); f != [4]float64{60, 245, 80, 50} {
		t.Fatalf("item (1,2) frame = %v, want [60 245 80 50]", f)
	}
	// Total extent = 165 + (50 + 30 + 50) + 24 = 319.
	if ext := table.extent(); ext != 319 {
		t.Fatalf("flow total extent = %v, want 319", ext)
	}
}

func TestSwiftNonEmptySetArrayBridgingAndEnumerator(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT

	// 1. Verify NSEnumerator on NSArray & NSSet
	a1 := rt.MakeNSString("alpha")
	a2 := rt.MakeNSString("beta")
	a3 := rt.MakeNSString("gamma")
	arr := e.MakeNSArray([]uint64{a1, a2, a3})
	revEnum := rt.CallObjC(arr, "reverseObjectEnumerator")
	var revGot []string
	for {
		next := rt.CallObjC(revEnum, "nextObject")
		if next == 0 {
			break
		}
		revGot = append(revGot, rt.GoString(next))
	}
	if !slices.Equal(revGot, []string{"gamma", "beta", "alpha"}) {
		t.Fatalf("reverseObjectEnumerator = %v", revGot)
	}

	nsSet := rt.CallObjC(rt.Classes["NSSet"].Addr, "setWithArray:", e.MakeNSArray([]uint64{
		rt.MakeNSString("apple"),
		rt.MakeNSString("鸿蒙与iOS桥接"),
		rt.MakeNSString("apple"), // duplicate
		rt.MakeNSString("zebra"),
	}))
	setEnum := rt.CallObjC(nsSet, "objectEnumerator")
	rem := e.ReadNSArray(rt.CallObjC(setEnum, "allObjects"))
	if len(rem) != 3 || rt.CallObjC(setEnum, "nextObject") != 0 {
		t.Fatalf("NSSet deduplicated allObjects len=%d", len(rem))
	}

	// 2. Non-empty Swift Set<String> bridge + _HashTable iteration + hash bucket probe + _bridgeToObjectiveC
	stringMeta := rt.DataSymbols[swiftStringType]
	setFromObjC := rt.SymbolHandlers[swiftSetFromObjC]
	setCondObjC := rt.SymbolHandlers[swiftSetCondObjC]
	setToObjC := rt.SymbolHandlers[swiftSetToObjC]
	startBucket := rt.SymbolHandlers[swiftStartBucket]
	nextBucket := rt.SymbolHandlers[swiftNextBucket]
	strToNS := rt.SymbolHandlers["_$sSS10FoundationE19_bridgeToObjectiveCSo8NSStringCyF"]

	rt.CPU.X[0], rt.CPU.X[1] = nsSet, stringMeta
	setFromObjC(rt)
	storage := rt.CPU.X[0]
	if storage == 0 || storage == rt.DataSymbols["__swiftEmptySetSingleton"] {
		t.Fatalf("expected non-empty __RawSetStorage, got %#x", storage)
	}
	if cnt := rt.Mem.Read64(storage + 0x10); cnt != 3 {
		t.Fatalf("bridged Set._count = %d, want 3", cnt)
	}
	scale := rt.Mem.Read8(storage + 0x20)
	buckets := uint64(1) << scale
	mask := buckets - 1
	rawElements := rt.Mem.Read64(storage + 0x30)
	wordsPtr := storage + swiftSetStorageWords

	// Iterate via _HashTable.startBucket & _HashTable.nextBucket(after:)
	var iterated []string
	rt.CPU.X[0], rt.CPU.X[1] = wordsPtr, mask
	startBucket(rt)
	for b := rt.CPU.X[0]; b < buckets; {
		slot := rawElements + b*16
		rt.CPU.X[0], rt.CPU.X[1] = rt.Mem.Read64(slot), rt.Mem.Read64(slot+8)
		strToNS(rt)
		iterated = append(iterated, rt.GoString(rt.CPU.X[0]))

		rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = b, wordsPtr, mask
		nextBucket(rt)
		b = rt.CPU.X[0]
	}
	sort.Strings(iterated)
	wantStrings := []string{"apple", "zebra", "鸿蒙与iOS桥接"}
	sort.Strings(wantStrings)
	if !slices.Equal(iterated, wantStrings) {
		t.Fatalf("iterated Swift Set<String> = %v, want %v", iterated, wantStrings)
	}

	// Verify guest Hasher(_seed: storage._seed) + String.hash(into:) + _finalize lands on occupied bucket!
	hasherPtr := rt.Mem.Calloc(1, 16)
	seedInit := rt.SymbolHandlers["_$ss6HasherV5_seedABSi_tcfC"]
	strHash := rt.SymbolHandlers["_$sSS4hash4intoys6HasherVz_tF"]
	finalize := rt.SymbolHandlers["_$ss6HasherV9_finalizeSiyF"]
	for _, target := range wantStrings {
		// Encode via a 1-item array bridge to get guest _StringGuts (lo, hi)
		one := e.MakeNSArray([]uint64{rt.MakeNSString(target)})
		rt.CPU.X[0], rt.CPU.X[1] = one, stringMeta
		rt.SymbolHandlers[swiftArrayFromObjC](rt)
		lo := rt.Mem.Read64(rt.CPU.X[0] + swiftArrayHeader)
		hi := rt.Mem.Read64(rt.CPU.X[0] + swiftArrayHeader + 8)

		rt.CPU.X[0], rt.CPU.X[8] = rt.Mem.Read64(storage+0x28), hasherPtr
		seedInit(rt)
		rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = hasherPtr, lo, hi
		strHash(rt)
		rt.CPU.X[20] = hasherPtr
		finalize(rt)
		h := rt.CPU.X[0]
		found := false
		for probe := h & mask; ; probe = (probe + 1) & mask {
			w := rt.Mem.Read64(wordsPtr + (probe/64)*8)
			if w&(uint64(1)<<(probe%64)) == 0 {
				break
			}
			slot := rawElements + probe*16
			rt.CPU.X[0], rt.CPU.X[1] = rt.Mem.Read64(slot), rt.Mem.Read64(slot+8)
			strToNS(rt)
			if rt.GoString(rt.CPU.X[0]) == target {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("guest Hasher probe did not find %q in bridged __RawSetStorage", target)
		}
	}

	// Round-trip Set<String>._bridgeToObjectiveC() -> NSSet
	rt.CPU.X[20], rt.CPU.X[0] = storage, stringMeta
	setToObjC(rt)
	backSet := rt.CPU.X[0]
	if rt.CallObjC(backSet, "isEqualToSet:", nsSet) != 1 {
		t.Fatal("Set<String>._bridgeToObjectiveC did not round-trip to equal NSSet")
	}

	// Conditional Set bridge rejects type mismatch (NSURL inside Set<String>)
	outSlot := rt.Mem.Calloc(1, 8)
	badSet := rt.CallObjC(rt.Classes["NSSet"].Addr, "setWithObject:",
		rt.CallObjC(rt.Classes["NSURL"].Addr, "fileURLWithPath:", rt.MakeNSString("/tmp/a")))
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = badSet, outSlot, stringMeta
	setCondObjC(rt)
	if rt.CPU.X[0] != 0 || rt.Mem.Read64(outSlot) != 0 {
		t.Fatal("_conditionallyBridgeFromObjectiveC accepted mismatched NSSet element")
	}

	// 3. Extended Array<Int>, Array<Double>, and Array<UIView> bridging & round-trip
	intMeta := rt.DataSymbols["_$sSiN"]
	dblMeta := rt.DataSymbols["_$sSdN"]
	arrFrom := rt.SymbolHandlers[swiftArrayFromObjC]
	arrTo := rt.SymbolHandlers[swiftArrayToObjC]

	intArr := e.MakeNSArray([]uint64{e.MakeNSNumberInt(-42), e.MakeNSNumberInt(9001)})
	rt.CPU.X[0], rt.CPU.X[1] = intArr, intMeta
	arrFrom(rt)
	intStorage := rt.CPU.X[0]
	if intStorage == 0 || int64(rt.Mem.Read64(intStorage+swiftArrayHeader)) != -42 || int64(rt.Mem.Read64(intStorage+swiftArrayHeader+8)) != 9001 {
		t.Fatalf("Array<Int> storage failed: %#x", intStorage)
	}
	rt.CPU.X[20], rt.CPU.X[0] = intStorage, intMeta
	arrTo(rt)
	backInts := e.ReadNSArray(rt.CPU.X[0])
	if len(backInts) != 2 {
		t.Fatalf("Array<Int>._bridgeToObjectiveC count = %d", len(backInts))
	}
	if nv0, _ := e.ReadNSNumber(backInts[0]); nv0.IntVal != -42 {
		t.Fatalf("Array<Int>[0] = %d, want -42", nv0.IntVal)
	}

	dblArr := e.MakeNSArray([]uint64{e.MakeNSNumberFloat(3.25), e.MakeNSNumberFloat(-12.5)})
	rt.CPU.X[0], rt.CPU.X[1] = dblArr, dblMeta
	arrFrom(rt)
	dblStorage := rt.CPU.X[0]
	if math.Float64frombits(rt.Mem.Read64(dblStorage+swiftArrayHeader)) != 3.25 {
		t.Fatal("Array<Double>[0] mismatch")
	}

	v1 := rt.AllocHostObj("UILabel", nil)
	v2 := rt.AllocHostObj("UIButton", nil)
	viewClsMeta := rt.Classes["UIView"].Addr
	rt.CPU.X[0], rt.CPU.X[1] = e.MakeNSArray([]uint64{v1, v2}), viewClsMeta
	arrFrom(rt)
	viewStorage := rt.CPU.X[0]
	if viewStorage == 0 || rt.Mem.Read64(viewStorage+swiftArrayHeader) != v1 || rt.Mem.Read64(viewStorage+swiftArrayHeader+8) != v2 {
		t.Fatal("Array<UIView> subclass bridging failed")
	}
}
