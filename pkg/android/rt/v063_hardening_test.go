package rt

import (
	"math"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestV063ConfigurationEqualsAndDiff(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	newCfg := func() *vm.Object {
		c := v.NewObject("Landroid/content/res/Configuration;")
		_, exc := v.CallVirtual(c, "<init>", "()V")
		if exc != nil {
			t.Fatalf("Configuration.<init>: %s", v.FormatException(exc))
		}
		c.SetField("screenWidthDp", vm.IntVal(390))
		c.SetField("screenHeightDp", vm.IntVal(844))
		c.SetField("smallestScreenWidthDp", vm.IntVal(390))
		c.SetField("densityDpi", vm.IntVal(440))
		c.SetField("fontScale", vm.FloatVal(1.0))
		return c
	}

	c1, c2 := newCfg(), newCfg()
	if eq, _ := v.CallVirtual(c1, "equals", "(Landroid/content/res/Configuration;)Z", vm.RefVal(c2)); !eq.Bool() {
		t.Fatal("expected identical Configurations to be equal")
	}
	if eqObj, _ := v.CallVirtual(c1, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("not-a-config"))); eqObj.Bool() {
		t.Fatal("Configuration.equals(Object) returned true for String")
	}

	// NaN fontScale must equal NaN fontScale via Float32bits (M5)
	cNan1, cNan2 := newCfg(), newCfg()
	cNan1.SetField("fontScale", vm.FloatVal(float32(math.NaN())))
	cNan2.SetField("fontScale", vm.FloatVal(float32(math.NaN())))
	if eq, _ := v.CallVirtual(cNan1, "equals", "(Landroid/content/res/Configuration;)Z", vm.RefVal(cNan2)); !eq.Bool() {
		t.Fatal("expected NaN fontScale Configurations to compare equal")
	}

	// LocaleList value equality (M5): two distinct LocaleList instances with same tags must compare equal
	ll1, _ := v.CallStatic(localeListClass, "forLanguageTags", "(Ljava/lang/String;)"+localeListClass, vm.RefVal(v.NewString("en-US,zh-CN")))
	ll2, _ := v.CallStatic(localeListClass, "forLanguageTags", "(Ljava/lang/String;)"+localeListClass, vm.RefVal(v.NewString("en-US,zh-CN")))
	ll3, _ := v.CallStatic(localeListClass, "forLanguageTags", "(Ljava/lang/String;)"+localeListClass, vm.RefVal(v.NewString("ja-JP")))
	c1.SetField("_locales", ll1)
	c2.SetField("_locales", ll2)
	if eq, _ := v.CallVirtual(c1, "equals", "(Landroid/content/res/Configuration;)Z", vm.RefVal(c2)); !eq.Bool() {
		t.Fatal("Configurations with distinct LocaleList instances of identical tags must compare equal")
	}
	c2.SetField("_locales", ll3)
	if eq, _ := v.CallVirtual(c1, "equals", "(Landroid/content/res/Configuration;)Z", vm.RefVal(c2)); eq.Bool() {
		t.Fatal("Configurations with different LocaleList tags must not compare equal")
	}
	c2.SetField("_locales", ll2)

	// AOSP diff(delta) skips 0/unset fields in delta while equals() still detects them (M5)
	partialDelta := v.NewObject("Landroid/content/res/Configuration;")
	_, _ = v.CallVirtual(partialDelta, "<init>", "()V")
	partialDelta.SetField("fontScale", vm.FloatVal(0)) // unset
	partialDelta.SetField("orientation", vm.IntVal(2)) // only orientation set in delta
	if d, _ := v.CallVirtual(c1, "diff", "(Landroid/content/res/Configuration;)I", vm.RefVal(partialDelta)); d.Int() != 0x0080 {
		t.Fatalf("diff(partialDelta) = 0x%x, want 0x0080 (unset 0 fields in delta must be skipped)", d.Int())
	}
	if eq, _ := v.CallVirtual(c1, "equals", "(Landroid/content/res/Configuration;)Z", vm.RefVal(partialDelta)); eq.Bool() {
		t.Fatal("equals(partialDelta) must be false when fields are 0 vs non-zero")
	}

	// Mutate uiMode (night -> day), orientation (portrait -> landscape), and fontScale
	c2.SetField("uiMode", vm.IntVal(0x11))
	c2.SetField("orientation", vm.IntVal(2))
	c2.SetField("fontScale", vm.FloatVal(1.25))
	if eq, _ := v.CallVirtual(c1, "equals", "(Landroid/content/res/Configuration;)Z", vm.RefVal(c2)); eq.Bool() {
		t.Fatal("expected modified Configuration to not equal baseline")
	}
	diffRes, exc := v.CallVirtual(c1, "diff", "(Landroid/content/res/Configuration;)I", vm.RefVal(c2))
	if exc != nil {
		t.Fatalf("Configuration.diff exc: %s", v.FormatException(exc))
	}
	wantMask := int32(0x0200 | 0x0080 | 0x40000000)
	if diffRes.Int() != wantMask {
		t.Fatalf("Configuration.diff = 0x%x, want 0x%x", diffRes.Int(), wantMask)
	}
}

func TestV063ViewPropertyAnimatorSafetyAndDurationClamp(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	// Unattached ViewPropertyAnimator (view == nil) + tickProperties must NEVER panic (F5)
	anim := v.NewObject("Landroid/view/ViewPropertyAnimator;")
	if _, exc := v.CallVirtual(anim, "alpha", "(F)Landroid/view/ViewPropertyAnimator;", vm.FloatVal(0.5)); exc != nil {
		t.Fatalf("alpha exc: %s", v.FormatException(exc))
	}
	e.tickProperties(time.Now())
	// Even if a nil-view animator were forced into propertyRuns with non-zero mask, tickProperties must safely evict it
	p := anim.Data.(*propertyAnimator)
	p.mask = 1
	if e.propertyRuns == nil {
		e.propertyRuns = make(map[*propertyAnimator]*propertyRun)
	}
	e.propertyRuns[p] = nil
	e.tickProperties(time.Now())
	if _, stillPresent := e.propertyRuns[p]; stillPresent {
		t.Fatal("expected nil-view propertyAnimator to be evicted from propertyRuns")
	}

	if _, exc := v.CallVirtual(anim, "setDuration", "(J)Landroid/view/ViewPropertyAnimator;", vm.LongVal(math.MaxInt64)); exc != nil {
		t.Fatalf("setDuration exc: %s", v.FormatException(exc))
	}
	if p.duration <= 0 {
		t.Fatalf("setDuration(Long.MAX_VALUE) overflowed to non-positive duration %v", p.duration)
	}
	if _, exc := v.CallVirtual(anim, "start", "()V"); exc != nil {
		t.Fatalf("start exc: %s", v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(anim, "cancel", "()V"); exc != nil {
		t.Fatalf("cancel exc: %s", v.FormatException(exc))
	}

	// M1: Calling anim.start() redundantly while an animation is already running (p.mask == 0) must NOT delete the live run!
	viewObj := v.NewObject("Landroid/view/View;")
	if _, exc := v.CallVirtual(viewObj, "<init>", "()V"); exc != nil {
		t.Fatalf("View.<init>: %s", v.FormatException(exc))
	}
	animRes, exc := v.CallVirtual(viewObj, "animate", "()Landroid/view/ViewPropertyAnimator;")
	if exc != nil || animRes.Ref == nil {
		t.Fatalf("View.animate: %v", exc)
	}
	attachedAnim := animRes.Ref
	_, _ = v.CallVirtual(attachedAnim, "alpha", "(F)Landroid/view/ViewPropertyAnimator;", vm.FloatVal(0.25))
	_, _ = v.CallVirtual(attachedAnim, "setDuration", "(J)Landroid/view/ViewPropertyAnimator;", vm.LongVal(200))
	_, _ = v.CallVirtual(attachedAnim, "start", "()V")
	attachedPA := attachedAnim.Data.(*propertyAnimator)
	if e.propertyRuns[attachedPA] == nil {
		t.Fatal("expected running propertyRun after initial start()")
	}
	// Redundant start() with no new property mutations (mask == 0) must keep the run alive!
	_, _ = v.CallVirtual(attachedAnim, "start", "()V")
	if e.propertyRuns[attachedPA] == nil {
		t.Fatal("redundant start() deleted an active running propertyRun")
	}
	e.tickProperties(time.Now().Add(300 * time.Millisecond))
	if got := attachedPA.view.transform[0]; math.Abs(float64(got-0.25)) > 0.01 {
		t.Fatalf("after redundant start() and tick, alpha = %v, want 0.25", got)
	}
}

func TestV063BundleIntentAndStateCodecNullIsolation(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(t.TempDir()))

	b := v.NewObject("Landroid/os/Bundle;")
	_, _ = v.CallVirtual(b, "<init>", "()V")
	k := v.NewString("nullable_key")
	_, _ = v.CallVirtual(b, "putString", "(Ljava/lang/String;Ljava/lang/String;)V", vm.RefVal(k), vm.NullVal())

	if has, _ := v.CallVirtual(b, "containsKey", "(Ljava/lang/String;)Z", vm.RefVal(k)); !has.Bool() {
		t.Fatal("containsKey should be true after putString(k, null)")
	}
	if s, _ := v.CallVirtual(b, "getString", "(Ljava/lang/String;)Ljava/lang/String;", vm.RefVal(k)); s.Ref != nil {
		t.Fatalf("getString(k) expected null, got %v", v.GoString(s.Ref))
	}
	// F4(1): getBundle on a null String entry must return real nil, NEVER bundleNullSentinel!
	if gb, _ := v.CallVirtual(b, "getBundle", "(Ljava/lang/String;)Landroid/os/Bundle;", vm.RefVal(k)); gb.Ref != nil {
		t.Fatalf("getBundle(k) leaked %s instead of nil", gb.Ref.Class.Descriptor)
	}
	if iv, _ := v.CallVirtual(b, "getInt", "(Ljava/lang/String;I)I", vm.RefVal(k), vm.IntVal(42)); iv.Int() != 42 {
		t.Fatalf("getInt(k, 42) = %d, want 42", iv.Int())
	}
	if bv, _ := v.CallVirtual(b, "getBoolean", "(Ljava/lang/String;Z)Z", vm.RefVal(k), vm.BoolVal(true)); !bv.Bool() {
		t.Fatal("getBoolean(k, true) = false, want true")
	}

	// F4(1): putBundle(kb, null) must also preserve default on getInt(kb, 42) and return nil on getBundle(kb)
	kb := v.NewString("null_bundle")
	_, _ = v.CallVirtual(b, "putBundle", "(Ljava/lang/String;Landroid/os/Bundle;)V", vm.RefVal(kb), vm.NullVal())
	if iv, _ := v.CallVirtual(b, "getInt", "(Ljava/lang/String;I)I", vm.RefVal(kb), vm.IntVal(42)); iv.Int() != 42 {
		t.Fatalf("after putBundle(null), getInt = %d, want 42", iv.Int())
	}
	if gb, _ := v.CallVirtual(b, "getBundle", "(Ljava/lang/String;)Landroid/os/Bundle;", vm.RefVal(kb)); gb.Ref != nil {
		t.Fatalf("after putBundle(null), getBundle leaked %v", gb.Ref)
	}

	// F4(2): Intent.putExtras(b) + direct Intent.putExtra(null) / primitive 0 must never leak bundleNullSentinel!
	intent := v.NewObject("Landroid/content/Intent;")
	_, _ = v.CallVirtual(intent, "<init>", "()V")
	_, _ = v.CallVirtual(intent, "putExtras", "(Landroid/os/Bundle;)Landroid/content/Intent;", vm.RefVal(b))
	kZero := v.NewString("zero_int")
	_, _ = v.CallVirtual(intent, "putExtra", "(Ljava/lang/String;I)Landroid/content/Intent;", vm.RefVal(kZero), vm.IntVal(0))
	kDirectNull := v.NewString("direct_null")
	_, _ = v.CallVirtual(intent, "putExtra", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/Intent;", vm.RefVal(kDirectNull), vm.NullVal())

	if zv, _ := v.CallVirtual(intent, "getIntExtra", "(Ljava/lang/String;I)I", vm.RefVal(kZero), vm.IntVal(77)); zv.Int() != 0 {
		t.Fatalf("getIntExtra(zero_int, 77) = %d, want 0", zv.Int())
	}
	if nv, _ := v.CallVirtual(intent, "getIntExtra", "(Ljava/lang/String;I)I", vm.RefVal(kDirectNull), vm.IntVal(77)); nv.Int() != 77 {
		t.Fatalf("getIntExtra(direct_null, 77) = %d, want 77", nv.Int())
	}
	for _, getter := range [][2]string{
		{"getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;"},
		{"getBundleExtra", "(Ljava/lang/String;)Landroid/os/Bundle;"},
		{"getStringArrayListExtra", "(Ljava/lang/String;)Ljava/util/ArrayList;"},
		{"getParcelableArrayListExtra", "(Ljava/lang/String;)Ljava/util/ArrayList;"},
		{"getSerializableExtra", "(Ljava/lang/String;)Ljava/io/Serializable;"},
		{"getParcelableExtra", "(Ljava/lang/String;)Landroid/os/Parcelable;"},
	} {
		for _, keyObj := range []*vm.Object{k, kb, kDirectNull} {
			res, exc := v.CallVirtual(intent, getter[0], getter[1], vm.RefVal(keyObj))
			if exc != nil || res.Ref != nil {
				t.Fatalf("Intent.%s(%s) leaked %v (exc=%v)", getter[0], v.GoString(keyObj), res.Ref, exc)
			}
		}
	}

	// F4(3): activityStateCodec round-trip with null inside ArrayList, String[], SparseArray, and Bundle
	listObj := e.NewJavaList([]*vm.Object{v.NewString("first"), nil})
	strArr := v.NewArray("[Ljava/lang/String;", 2)
	strArr.Refs()[0] = v.NewString("elem0")
	strArr.Refs()[1] = nil
	sparse := v.NewObjectWithData("Landroid/util/SparseArray;", map[int32]*vm.Object{1: nil, 2: v.NewString("two")})

	_, _ = v.CallVirtual(b, "putStringArrayList", "(Ljava/lang/String;Ljava/util/ArrayList;)V", vm.RefVal(v.NewString("list")), vm.RefVal(listObj))
	_, _ = v.CallVirtual(b, "putStringArray", "(Ljava/lang/String;[Ljava/lang/String;)V", vm.RefVal(v.NewString("arr")), vm.RefVal(strArr))
	_, _ = v.CallVirtual(b, "putSparseParcelableArray", "(Ljava/lang/String;Landroid/util/SparseArray;)V", vm.RefVal(v.NewString("sparse")), vm.RefVal(sparse))

	codec := &activityStateCodec{e: e, active: make(map[*vm.Object]bool)}
	saved, err := codec.save(vm.RefVal(b), 0)
	if err != nil {
		t.Fatalf("codec.save: %v", err)
	}
	restored, err := codec.restore(saved, 0)
	if err != nil {
		t.Fatalf("codec.restore: %v", err)
	}
	rb := restored.Ref
	if iv, _ := v.CallVirtual(rb, "getInt", "(Ljava/lang/String;I)I", vm.RefVal(k), vm.IntVal(99)); iv.Int() != 99 {
		t.Fatalf("after state restore, getInt(k, 99) = %d, want 99", iv.Int())
	}
	rList, _ := v.CallVirtual(rb, "getStringArrayList", "(Ljava/lang/String;)Ljava/util/ArrayList;", vm.RefVal(v.NewString("list")))
	if items := rList.Ref.Data.(*javaList).items; len(items) != 2 || items[1] != nil {
		t.Fatalf("restored ArrayList null element leaked %v", items[1])
	}
	rArr, _ := v.CallVirtual(rb, "getStringArray", "(Ljava/lang/String;)[Ljava/lang/String;", vm.RefVal(v.NewString("arr")))
	if refs := rArr.Ref.Refs(); len(refs) != 2 || refs[1] != nil {
		t.Fatalf("restored String[] null element leaked %v", refs[1])
	}
	rSparse, _ := v.CallVirtual(rb, "getSparseParcelableArray", "(Ljava/lang/String;)Landroid/util/SparseArray;", vm.RefVal(v.NewString("sparse")))
	if sm := rSparse.Ref.Data.(map[int32]*vm.Object); sm[1] != nil {
		t.Fatalf("restored SparseArray null element leaked %v", sm[1])
	}

	// M4: Activity.onRestoreInstanceState with explicit null android:viewHierarchyState must unwrap bundleNullSentinel safely.
	act := v.NewObject("Landroid/app/Activity;")
	rootView := v.NewObject("Landroid/view/View;")
	_, _ = v.CallVirtual(rootView, "<init>", "()V")
	act.SetField("_contentView", vm.RefVal(rootView))
	nullState := v.NewObject("Landroid/os/Bundle;")
	_, _ = v.CallVirtual(nullState, "<init>", "()V")
	_, _ = v.CallVirtual(nullState, "putBundle", "(Ljava/lang/String;Landroid/os/Bundle;)V",
		vm.RefVal(v.NewString("android:viewHierarchyState")), vm.NullVal())
	if _, exc := v.CallVirtual(act, "onRestoreInstanceState", "(Landroid/os/Bundle;)V", vm.RefVal(nullState)); exc != nil {
		t.Fatalf("onRestoreInstanceState with null hierarchy bundle failed: %s", v.FormatException(exc))
	}
}

func TestV063CharBufferReadOnlyEnforcement(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	roRes, exc := v.CallStatic("Ljava/nio/CharBuffer;", "wrap", "(Ljava/lang/CharSequence;)Ljava/nio/CharBuffer;", vm.RefVal(v.NewString("hello")))
	if exc != nil || roRes.Ref == nil {
		t.Fatalf("CharBuffer.wrap(CharSequence): %v", exc)
	}
	ro := roRes.Ref
	checkRO := func(method, desc string, args ...vm.Val) {
		t.Helper()
		_, ex := v.CallVirtual(ro, method, desc, args...)
		if ex == nil || ex.Class.Descriptor != "Ljava/nio/ReadOnlyBufferException;" {
			t.Fatalf("%s%s expected ReadOnlyBufferException, got %v", method, desc, ex)
		}
	}
	checkRO("put", "(C)Ljava/nio/CharBuffer;", vm.IntVal('x'))
	checkRO("put", "(IC)Ljava/nio/CharBuffer;", vm.IntVal(0), vm.IntVal('x'))
	checkRO("put", "(Ljava/lang/String;)Ljava/nio/CharBuffer;", vm.RefVal(v.NewString("ab")))
	// M9: out-of-bounds offset on readOnly buffer must throw ReadOnlyBufferException first!
	checkRO("put", "([CII)Ljava/nio/CharBuffer;", vm.RefVal(v.NewArray("[C", 2)), vm.IntVal(-1), vm.IntVal(5))
	checkRO("compact", "()Ljava/nio/CharBuffer;")
	checkRO("array", "()[C")
	checkRO("arrayOffset", "()I")
}

func TestV063ParcelUnmarshallPositionAndStringFastPath(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	p1Res, _ := v.CallStatic("Landroid/os/Parcel;", "obtain", "()Landroid/os/Parcel;")
	p1 := p1Res.Ref
	_, _ = v.CallVirtual(p1, "writeInt", "(I)V", vm.IntVal(777))
	_, _ = v.CallVirtual(p1, "writeString", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("ascii_fast_path")))
	_, _ = v.CallVirtual(p1, "writeString", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("中文BMP")))
	surr := v.NewString("x")
	surr.SetUTF16([]uint16{0xd800, 'z'})
	_, _ = v.CallVirtual(p1, "writeString", "(Ljava/lang/String;)V", vm.RefVal(surr))

	bytesRes, exc := v.CallVirtual(p1, "marshall", "()[B")
	if exc != nil {
		t.Fatalf("marshall: %s", v.FormatException(exc))
	}

	p2Res, _ := v.CallStatic("Landroid/os/Parcel;", "obtain", "()Landroid/os/Parcel;")
	p2 := p2Res.Ref
	_, exc = v.CallVirtual(p2, "unmarshall", "([BII)V", bytesRes, vm.IntVal(0), vm.IntVal(int32(bytesRes.Ref.Len())))
	if exc != nil {
		t.Fatalf("unmarshall: %s", v.FormatException(exc))
	}
	if pos, _ := v.CallVirtual(p2, "dataPosition", "()I"); pos.Int() != 0 {
		t.Fatalf("unmarshall left dataPosition = %d, want 0", pos.Int())
	}
	if iv, _ := v.CallVirtual(p2, "readInt", "()I"); iv.Int() != 777 {
		t.Fatalf("readInt immediately after unmarshall = %d, want 777", iv.Int())
	}
	s1, _ := v.CallVirtual(p2, "readString", "()Ljava/lang/String;")
	if v.GoString(s1.Ref) != "ascii_fast_path" || s1.Ref.GetUTF16() != nil {
		t.Fatalf("ASCII string unexpected state: %q utf16=%v", v.GoString(s1.Ref), s1.Ref.GetUTF16())
	}
	s2, _ := v.CallVirtual(p2, "readString", "()Ljava/lang/String;")
	if v.GoString(s2.Ref) != "中文BMP" || s2.Ref.GetUTF16() != nil {
		t.Fatalf("BMP UTF-8 string unexpected extra UTF16 allocation: %q utf16=%v", v.GoString(s2.Ref), s2.Ref.GetUTF16())
	}
	s3, _ := v.CallVirtual(p2, "readString", "()Ljava/lang/String;")
	if u := s3.Ref.GetUTF16(); len(u) != 2 || u[0] != 0xd800 || u[1] != 'z' {
		t.Fatalf("unpaired surrogate failed to preserve UTF16 units: %v", u)
	}
}

func TestV063DeleteDatabaseEvictsPoolAndProtectsDirectories(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(t.TempDir()))
	defer e.CloseSQLite()
	exists := func(path string) bool { ok, _ := e.VFS.Exists(path); return ok }

	// M8: deleteSQLiteDatabase must refuse to delete a directory!
	dirPath := "/data/data/app/databases/keep_dir"
	e.VFS.MkdirAll(dirPath)
	e.VFS.WriteFile(dirPath+"/child.txt", []byte("safe"))
	if e.deleteSQLiteDatabase(dirPath) {
		t.Fatal("deleteSQLiteDatabase returned true on a directory")
	}
	if !exists(dirPath+"/child.txt") {
		t.Fatal("deleteSQLiteDatabase removed contents of a directory")
	}

	ctx := e.AppObj
	if ctx == nil {
		ctx = v.NewObject("Landroid/app/Application;")
	}
	dbName := v.NewString("app_cache.db")
	fRes, exc := v.CallVirtual(ctx, "getDatabasePath", "(Ljava/lang/String;)Ljava/io/File;", vm.RefVal(dbName))
	if exc != nil || fRes.Ref == nil {
		t.Fatalf("getDatabasePath: %v", exc)
	}
	dbFile := fRes.Ref
	dbPath, _ := dbFile.Data.(string)

	// Open two pooled handles to the same DB with an active transaction on one so Close() encounters multi-user state (M8)
	dbObjRes, exc := v.CallStatic("Landroid/database/sqlite/SQLiteDatabase;", "openOrCreateDatabase",
		"(Ljava/io/File;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;",
		vm.RefVal(dbFile), vm.NullVal())
	if exc != nil || dbObjRes.Ref == nil {
		t.Fatalf("openOrCreateDatabase: %s", v.FormatException(exc))
	}
	_, _ = v.CallStatic("Landroid/database/sqlite/SQLiteDatabase;", "openOrCreateDatabase",
		"(Ljava/io/File;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;",
		vm.RefVal(dbFile), vm.NullVal())
	_, exc = v.CallVirtual(dbObjRes.Ref, "execSQL", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT)")))
	if exc != nil {
		t.Fatalf("execSQL CREATE: %s", v.FormatException(exc))
	}
	e.VFS.WriteFile(dbPath, []byte("sqlite-main"))
	e.VFS.WriteFile(dbPath+"-wal", []byte("wal"))
	e.VFS.WriteFile(dbPath+"-shm", []byte("shm"))

	delRes, exc := v.CallVirtual(ctx, "deleteDatabase", "(Ljava/lang/String;)Z", vm.RefVal(dbName))
	if exc != nil || !delRes.Bool() {
		t.Fatalf("Context.deleteDatabase returned %v exc=%v", delRes.Bool(), exc)
	}
	if exists(dbPath) || exists(dbPath+"-wal") || exists(dbPath+"-shm") {
		t.Fatal("Context.deleteDatabase left database or WAL/SHM files in VFS")
	}
	if e.sqliteDBs != nil && e.sqliteDBs.files[e.VFS.Norm(dbPath)] != nil {
		t.Fatal("Context.deleteDatabase did not evict pooled sqliteConnection")
	}
	for db := range e.sqliteDBs.databases {
		if db.path == e.VFS.Norm(dbPath) {
			t.Fatal("Context.deleteDatabase left stale sqliteDatabase handle in pool.databases")
		}
	}

	dbObj2, exc := v.CallStatic("Landroid/database/sqlite/SQLiteDatabase;", "openOrCreateDatabase",
		"(Ljava/io/File;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;",
		vm.RefVal(dbFile), vm.NullVal())
	if exc != nil || dbObj2.Ref == nil {
		t.Fatalf("re-open after delete: %s", v.FormatException(exc))
	}
	_, exc = v.CallVirtual(dbObj2.Ref, "execSQL", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("CREATE TABLE items (id INTEGER PRIMARY KEY)")))
	if exc != nil {
		t.Fatalf("expected clean DB after deleteDatabase, but CREATE TABLE items failed: %s", v.FormatException(exc))
	}
}
