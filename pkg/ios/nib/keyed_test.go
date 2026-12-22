package nib

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
	"unicode/utf16"
)

type bplistTestWriter struct {
	objects [][]byte
}

func (w *bplistTestWriter) addNull() int {
	return w.addRaw([]byte{0x00})
}

func (w *bplistTestWriter) addBool(v bool) int {
	if v {
		return w.addRaw([]byte{0x09})
	}
	return w.addRaw([]byte{0x08})
}

func (w *bplistTestWriter) addInt(v int64) int {
	var buf [9]byte
	buf[0] = 0x13
	binary.BigEndian.PutUint64(buf[1:], uint64(v))
	return w.addRaw(buf[:])
}

func (w *bplistTestWriter) addDouble(v float64) int {
	var buf [9]byte
	buf[0] = 0x23
	binary.BigEndian.PutUint64(buf[1:], math.Float64bits(v))
	return w.addRaw(buf[:])
}

func (w *bplistTestWriter) addUID(uid int) int {
	return w.addRaw([]byte{0x81, byte(uid >> 8), byte(uid)})
}

func (w *bplistTestWriter) addData(b []byte) int {
	out := w.lenHeader(0x40, len(b))
	out = append(out, b...)
	return w.addRaw(out)
}

func (w *bplistTestWriter) addString(s string) int {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		out := w.lenHeader(0x50, len(s))
		out = append(out, s...)
		return w.addRaw(out)
	}
	u16 := utf16.Encode([]rune(s))
	out := w.lenHeader(0x60, len(u16))
	for _, u := range u16 {
		out = append(out, byte(u>>8), byte(u))
	}
	return w.addRaw(out)
}

func (w *bplistTestWriter) addArray(refs ...int) int {
	out := w.lenHeader(0xa0, len(refs))
	for _, r := range refs {
		out = append(out, byte(r>>8), byte(r))
	}
	return w.addRaw(out)
}

func (w *bplistTestWriter) addDict(pairs ...int) int {
	n := len(pairs) / 2
	out := w.lenHeader(0xd0, n)
	for i := 0; i < n; i++ {
		k := pairs[i*2]
		out = append(out, byte(k>>8), byte(k))
	}
	for i := 0; i < n; i++ {
		v := pairs[i*2+1]
		out = append(out, byte(v>>8), byte(v))
	}
	return w.addRaw(out)
}

func (w *bplistTestWriter) lenHeader(kind byte, n int) []byte {
	if n < 0x0f {
		return []byte{kind | byte(n)}
	}
	return []byte{kind | 0x0f, 0x11, byte(n >> 8), byte(n)}
}

func (w *bplistTestWriter) addRaw(b []byte) int {
	idx := len(w.objects)
	w.objects = append(w.objects, b)
	return idx
}

func (w *bplistTestWriter) bytes(top int) []byte {
	out := []byte("bplist00")
	offsets := make([]int, len(w.objects))
	for i, obj := range w.objects {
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
	trailer[6] = 4 // 4-byte offsets
	trailer[7] = 2 // 2-byte object refs
	binary.BigEndian.PutUint64(trailer[8:16], uint64(len(w.objects)))
	binary.BigEndian.PutUint64(trailer[16:24], uint64(top))
	binary.BigEndian.PutUint64(trailer[24:32], uint64(offStart))
	out = append(out, trailer[:]...)
	return out
}

func TestDecodeKeyedArchiverBPlistNib(t *testing.T) {
	var w bplistTestWriter
	kClass := w.addString("$class")
	kClassname := w.addString("$classname")
	kClasses := w.addString("$classes")
	kNSObjects := w.addString("NS.objects")

	makeClass := func(names ...string) int {
		nameRefs := make([]int, len(names))
		for i, n := range names {
			nameRefs[i] = w.addString(n)
		}
		return w.addDict(
			kClassname, nameRefs[0],
			kClasses, w.addArray(nameRefs...),
		)
	}

	clsNSObject := makeClass("NSObject")
	clsNSArray := makeClass("NSArray", "NSObject")
	clsNSValue := makeClass("NSValue", "NSObject")
	clsUIColor := makeClass("UIColor", "NSObject")
	clsUILabel := makeClass("UILabel", "UIView", "UIResponder", "NSObject")
	clsUIView := makeClass("UIView", "UIResponder", "NSObject")
	clsSwapper := makeClass("UIClassSwapper", "NSObject")
	clsOutlet := makeClass("UIRuntimeOutletConnection", "UIRuntimeConnection", "NSObject")
	clsProxy := makeClass("UIProxyObject", "NSObject")

	// Build $objects table:
	// 0: "$null"
	// 1: root container
	// 2: File's Owner proxy
	// 3: CustomView (UIClassSwapper -> UIView)
	// 4: Title UILabel (UTF-16 CJK text + NSRGB color)
	// 5: subviews NSArray [4]
	// 6: topLevelObjects NSArray [2, 3]
	// 7: allObjects NSArray [2, 3, 4]
	// 8: outlet connection (owner.view -> 3)
	// 9: connections NSArray [8]
	// 10: NSValue rect for label bounds
	objs := make([]int, 11)
	objs[0] = w.addString("$null")

	objs[10] = w.addDict(
		kClass, w.addUID(11),
		w.addString("NS.rectval"), w.addString("{{0, 0}, {280, 32}}"),
	)
	objs[4] = w.addDict(
		kClass, w.addUID(14),
		w.addString("UIBounds"), w.addUID(10),
		w.addString("UICenter"), w.addString("{150, 24}"),
		w.addString("UIText"), w.addString("区头标题 Header"),
		w.addString("UITag"), w.addInt(42),
		w.addString("UIHidden"), w.addBool(false),
		w.addString("UIAlpha"), w.addDouble(0.9),
		w.addString("UITextColor"), w.addUID(18),
	)
	objs[5] = w.addDict(
		kClass, w.addUID(12),
		kNSObjects, w.addArray(w.addUID(4)),
	)
	objs[3] = w.addDict(
		kClass, w.addUID(16),
		w.addString("UIClassName"), w.addString("LegacyHeaderView"),
		w.addString("UIOriginalClassName"), w.addString("UIView"),
		w.addString("UIBounds"), w.addString("{{0, 0}, {320, 48}}"),
		w.addString("UICenter"), w.addString("{160, 24}"),
		w.addString("UISubviews"), w.addUID(5),
	)
	objs[2] = w.addDict(
		kClass, w.addUID(17),
		w.addString("UIProxiedObjectIdentifier"), w.addString("IBFilesOwner"),
	)
	objs[6] = w.addDict(
		kClass, w.addUID(12),
		kNSObjects, w.addArray(w.addUID(2), w.addUID(3)),
	)
	objs[7] = w.addDict(
		kClass, w.addUID(12),
		kNSObjects, w.addArray(w.addUID(2), w.addUID(3), w.addUID(4)),
	)
	objs[8] = w.addDict(
		kClass, w.addUID(15),
		w.addString("UISource"), w.addUID(2),
		w.addString("UIDestination"), w.addUID(3),
		w.addString("UILabel"), w.addString("view"),
	)
	objs[9] = w.addDict(
		kClass, w.addUID(12),
		kNSObjects, w.addArray(w.addUID(8)),
	)
	objs[1] = w.addDict(
		kClass, w.addUID(13),
		w.addString("UINibTopLevelObjectsKey"), w.addUID(6),
		w.addString("UINibObjectsKey"), w.addUID(7),
		w.addString("UINibConnectionsKey"), w.addUID(9),
	)

	colorObj := w.addDict(
		kClass, w.addUID(19),
		w.addString("NSRGB"), w.addData([]byte("0.25 0.5 0.75\x00")),
		w.addString("UIAlpha"), w.addDouble(1.0),
	)

	// Append class descriptors & color at UIDs 11..19:
	allUIDs := []int{
		objs[0], objs[1], objs[2], objs[3], objs[4],
		objs[5], objs[6], objs[7], objs[8], objs[9],
		objs[10],
		clsNSValue,  // 11
		clsNSArray,  // 12
		clsNSObject, // 13
		clsUILabel,  // 14
		clsOutlet,   // 15
		clsSwapper,  // 16
		clsProxy,    // 17
		colorObj,    // 18
		clsUIColor,  // 19
		clsUIView,   // 20
	}

	top := w.addDict(
		w.addString("$version"), w.addInt(100000),
		w.addString("$archiver"), w.addString("NSKeyedArchiver"),
		w.addString("$objects"), w.addArray(allUIDs...),
		w.addString("$top"), w.addDict(w.addString("root"), w.addUID(1)),
	)

	raw := w.bytes(top)
	archive, err := Decode(raw)
	if err != nil {
		t.Fatalf("Decode bplist00 failed: %v", err)
	}

	get := func(v Value) Object {
		t.Helper()
		idx, ok := v.Object()
		if !ok {
			t.Fatalf("key %q is not an object reference (%+v)", v.Key, v)
		}
		return archive.Objects[idx]
	}

	topArr := get(archive.Objects[0].Value("UINibTopLevelObjectsKey"))
	var classes []string
	var custom Object
	for _, f := range topArr.Values {
		obj := get(f)
		classes = append(classes, obj.Class)
		if obj.Class == "UIClassSwapper" {
			custom = obj
		}
	}
	if !slices.Equal(classes, []string{"UIProxyObject", "UIClassSwapper"}) {
		t.Fatalf("top level classes = %v", classes)
	}
	var rect [4]float64
	if !custom.Value("UIBounds").Geometry(rect[:]) || rect != [4]float64{0, 0, 320, 48} {
		t.Fatalf("custom view bounds = %v", rect)
	}
	subs := get(custom.Value("UISubviews"))
	if len(subs.Values) != 1 {
		t.Fatalf("subviews count = %d", len(subs.Values))
	}
	label := get(subs.Values[0])
	if label.Class != "UILabel" || label.Value("UITag").Int() != 42 {
		t.Fatalf("unexpected label object %+v", label)
	}
	if got := string(get(label.Value("UIText")).Value("NS.bytes").Data); got != "区头标题 Header" {
		t.Fatalf("UTF-16 label text = %q", got)
	}
	if !label.Value("UIBounds").Geometry(rect[:]) || rect != [4]float64{0, 0, 280, 32} {
		t.Fatalf("NSValue rect bounds = %v", rect)
	}
	color := get(label.Value("UITextColor"))
	if color.Value("UIRed").Number() != 0.25 || color.Value("UIGreen").Number() != 0.5 || color.Value("UIBlue").Number() != 0.75 {
		t.Fatalf("NSRGB color = %+v", color)
	}

	for _, cut := range []int{0, 8, 39, len(raw) / 2, len(raw) - 5} {
		if _, err := Decode(raw[:cut]); err == nil {
			t.Fatalf("accepted truncated bplist00 (%d bytes)", cut)
		}
	}
}

func TestDecodeKeyedArchiveBlocksDAGBlowupAndDeepNesting(t *testing.T) {
	// 1) Exponential DAG of nested arrays: A0=[1], A1=[A0,A0], ..., A28=[A27,A27].
	// Without array memoization this would attempt 2^28 allocations and OOM.
	var w bplistTestWriter
	leaf := w.addArray(w.addInt(1))
	cur := leaf
	for i := 0; i < 28; i++ {
		cur = w.addArray(cur, cur)
	}
	rootDict := w.addDict(
		w.addString("$class"), w.addUID(2),
		w.addString("dag"), cur,
	)
	clsDict := w.addDict(w.addString("$classname"), w.addString("NSObject"))
	top := w.addDict(
		w.addString("$version"), w.addInt(100000),
		w.addString("$archiver"), w.addString("NSKeyedArchiver"),
		w.addString("$objects"), w.addArray(w.addString("$null"), rootDict, clsDict),
		w.addString("$top"), w.addDict(w.addString("root"), w.addUID(1)),
	)
	archive, err := Decode(w.bytes(top))
	if err != nil {
		t.Fatalf("Decode DAG bplist00 failed: %v", err)
	}
	if len(archive.Objects) > 100 {
		t.Fatalf("DAG array memoization failed: produced %d objects", len(archive.Objects))
	}

	// 2) Deeply nested single-element array chain exceeding maxBPlistDepth (128).
	var w2 bplistTestWriter
	deep := w2.addInt(7)
	for i := 0; i < 200; i++ {
		deep = w2.addArray(deep)
	}
	top2 := w2.addDict(
		w2.addString("$version"), w2.addInt(100000),
		w2.addString("$archiver"), w2.addString("NSKeyedArchiver"),
		w2.addString("$objects"), w2.addArray(w2.addString("$null"), deep),
		w2.addString("$top"), w2.addDict(w2.addString("root"), w2.addUID(1)),
	)
	if _, err := Decode(w2.bytes(top2)); err == nil {
		t.Fatal("expected depth-limit error for 200-deep nested bplist00 array")
	}
}
