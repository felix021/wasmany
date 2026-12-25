package rt

import (
	"bytes"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestV0610CollectionValueEqualityAndHashCode(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	s1 := v.NewString("alpha")
	s2 := v.NewString("beta")
	listA := e.NewJavaList([]*vm.Object{s1, s2})
	arr := v.NewArray("[Ljava/lang/Object;", 2)
	arr.Refs()[0] = v.NewString("alpha")
	arr.Refs()[1] = v.NewString("beta")
	listBVal, exc := v.CallStatic("Ljava/util/Arrays;", "asList", "([Ljava/lang/Object;)Ljava/util/List;", vm.RefVal(arr))
	if exc != nil || listBVal.Ref == nil {
		t.Fatalf("Arrays.asList failed: %v", v.FormatException(exc))
	}
	eq, exc := v.CallVirtual(listA, "equals", "(Ljava/lang/Object;)Z", listBVal)
	if exc != nil || !eq.Bool() {
		t.Fatalf("expected List value equality true, got %v (exc=%v)", eq.Bool(), v.FormatException(exc))
	}
	hA, _ := v.CallVirtual(listA, "hashCode", "()I")
	hB, _ := v.CallVirtual(listBVal.Ref, "hashCode", "()I")
	if hA.Int() != hB.Int() {
		t.Fatalf("List hashCode mismatch: %d vs %d", hA.Int(), hB.Int())
	}

	// Set cross-implementation value equality (HashSet vs singleton Set)
	hs := v.NewObject("Ljava/util/HashSet;")
	_, _ = v.CallVirtual(hs, "<init>", "()V")
	_, _ = v.CallVirtual(hs, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("only")))
	singSet, _ := v.CallStatic("Ljava/util/Collections;", "singleton", "(Ljava/lang/Object;)Ljava/util/Set;", vm.RefVal(v.NewString("only")))
	setEq, _ := v.CallVirtual(hs, "equals", "(Ljava/lang/Object;)Z", singSet)
	if !setEq.Bool() {
		t.Fatalf("expected HashSet.equals(Collections.singleton) == true")
	}

	// Map cross-implementation value equality (HashMap vs ArrayMap)
	hm := v.NewObject("Ljava/util/HashMap;")
	_, _ = v.CallVirtual(hm, "<init>", "()V")
	_, _ = v.CallVirtual(hm, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("k")), vm.RefVal(v.NewString("v")))
	am := v.NewObject("Landroid/util/ArrayMap;")
	_, _ = v.CallVirtual(am, "<init>", "()V")
	_, _ = v.CallVirtual(am, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("k")), vm.RefVal(v.NewString("v")))
	mapEq1, _ := v.CallVirtual(hm, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(am))
	mapEq2, _ := v.CallVirtual(am, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(hm))
	if !mapEq1.Bool() || !mapEq2.Bool() {
		t.Fatalf("expected symmetric HashMap <-> ArrayMap equality, got %v / %v", mapEq1.Bool(), mapEq2.Bool())
	}
}

func TestV0610CollectionAndMapCyclesAndCustomEntrySetMap(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	// 1. Direct self-referential List equals & hashCode (B2)
	la := v.NewObject("Ljava/util/ArrayList;")
	_, _ = v.CallVirtual(la, "<init>", "()V")
	_, _ = v.CallVirtual(la, "add", "(Ljava/lang/Object;)Z", vm.RefVal(la))
	lb := v.NewObject("Ljava/util/ArrayList;")
	_, _ = v.CallVirtual(lb, "<init>", "()V")
	_, _ = v.CallVirtual(lb, "add", "(Ljava/lang/Object;)Z", vm.RefVal(lb))
	if eq, exc := v.CallVirtual(la, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(lb)); exc != nil || !eq.Bool() {
		t.Fatalf("self-referential List.equals = %v, exc=%v", eq.Bool(), v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(la, "hashCode", "()I"); exc != nil {
		t.Fatalf("self-referential List.hashCode exc=%v", v.FormatException(exc))
	}

	// 2. Mutual 2-cycle List & Map equals / hashCode (B2)
	c1 := v.NewObject("Ljava/util/ArrayList;")
	_, _ = v.CallVirtual(c1, "<init>", "()V")
	c2 := v.NewObject("Ljava/util/ArrayList;")
	_, _ = v.CallVirtual(c2, "<init>", "()V")
	_, _ = v.CallVirtual(c1, "add", "(Ljava/lang/Object;)Z", vm.RefVal(c2))
	_, _ = v.CallVirtual(c2, "add", "(Ljava/lang/Object;)Z", vm.RefVal(c1))
	if _, exc := v.CallVirtual(c1, "hashCode", "()I"); exc != nil {
		t.Fatalf("2-cycle List.hashCode exc=%v", v.FormatException(exc))
	}
	if eq, exc := v.CallVirtual(c1, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(c2)); exc != nil || !eq.Bool() {
		t.Fatalf("2-cycle List.equals = %v, exc=%v", eq.Bool(), v.FormatException(exc))
	}

	m1 := v.NewObject("Ljava/util/HashMap;")
	_, _ = v.CallVirtual(m1, "<init>", "()V")
	m2 := v.NewObject("Ljava/util/HashMap;")
	_, _ = v.CallVirtual(m2, "<init>", "()V")
	_, _ = v.CallVirtual(m1, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("peer")), vm.RefVal(m2))
	_, _ = v.CallVirtual(m2, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("peer")), vm.RefVal(m1))
	if eq, exc := v.CallVirtual(m1, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(m2)); exc != nil || !eq.Bool() {
		t.Fatalf("2-cycle Map.equals = %v, exc=%v", eq.Bool(), v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(m1, "hashCode", "()I"); exc != nil {
		t.Fatalf("2-cycle Map.hashCode exc=%v", v.FormatException(exc))
	}

	// 3. AbstractMap subclass backed only by entrySet() (no *javaMap in self.Data) (M2)
	const customMapCls = "Lcom/example/CustomEntrySetMap;"
	v.RegisterHostClass(customMapCls, "Ljava/util/AbstractMap;", "Ljava/util/Map;")
	v.RegisterNative(customMapCls, "entrySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_entries"), nil
	})
	v.RegisterNative(customMapCls, "size", "()I", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil
	})
	refHM := v.NewObject("Ljava/util/HashMap;")
	_, _ = v.CallVirtual(refHM, "<init>", "()V")
	_, _ = v.CallVirtual(refHM, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("alpha")), vm.RefVal(v.NewString("one")))
	es, _ := v.CallVirtual(refHM, "entrySet", "()Ljava/util/Set;")

	cm := v.NewObject(customMapCls)
	_, _ = v.CallVirtual(cm, "<init>", "()V") // Real DEX subclasses always invoke super() -> AbstractMap.<init>()V
	cm.SetField("_entries", es)

	if eq, exc := v.CallVirtual(refHM, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(cm)); exc != nil || !eq.Bool() {
		t.Fatalf("HashMap.equals(AbstractMap subclass) = %v, exc=%v", eq.Bool(), v.FormatException(exc))
	}
	if eq, exc := v.CallVirtual(cm, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(refHM)); exc != nil || !eq.Bool() {
		t.Fatalf("AbstractMap.equals(HashMap) = %v, exc=%v", eq.Bool(), v.FormatException(exc))
	}
	h1, _ := v.CallVirtual(refHM, "hashCode", "()I")
	h2, _ := v.CallVirtual(cm, "hashCode", "()I")
	if h1.Int() != h2.Int() {
		t.Fatalf("AbstractMap.hashCode = %d, want %d", h2.Int(), h1.Int())
	}

	// Cyclic Android ArrayMap: 1-cycle equals, 2-cycle hashCode, and mixed ArrayMap <-> HashMap cycle must not stack-overflow.
	am1 := v.NewObject("Landroid/util/ArrayMap;")
	am2 := v.NewObject("Landroid/util/ArrayMap;")
	_, _ = v.CallVirtual(am1, "<init>", "()V")
	_, _ = v.CallVirtual(am2, "<init>", "()V")
	_, _ = v.CallVirtual(am1, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("self")), vm.RefVal(am1))
	_, _ = v.CallVirtual(am2, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("self")), vm.RefVal(am2))
	if eq, exc := v.CallVirtual(am1, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(am2)); exc != nil || !eq.Bool() {
		t.Fatalf("cyclic ArrayMap.equals failed: eq=%v exc=%v", eq.Bool(), v.FormatException(exc))
	}
	amA := v.NewObject("Landroid/util/ArrayMap;")
	amB := v.NewObject("Landroid/util/ArrayMap;")
	_, _ = v.CallVirtual(amA, "<init>", "()V")
	_, _ = v.CallVirtual(amB, "<init>", "()V")
	_, _ = v.CallVirtual(amA, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("peer")), vm.RefVal(amB))
	_, _ = v.CallVirtual(amB, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("peer")), vm.RefVal(amA))
	if _, exc := v.CallVirtual(amA, "hashCode", "()I"); exc != nil {
		t.Fatalf("2-cycle ArrayMap.hashCode threw: %s", v.FormatException(exc))
	}
	hmMix := v.NewObject("Ljava/util/HashMap;")
	_, _ = v.CallVirtual(hmMix, "<init>", "()V")
	_, _ = v.CallVirtual(amA, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("hm")), vm.RefVal(hmMix))
	_, _ = v.CallVirtual(hmMix, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("am")), vm.RefVal(amA))
	if _, exc := v.CallVirtual(amA, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(hmMix)); exc != nil {
		t.Fatalf("mixed ArrayMap <-> HashMap cycle equals threw: %s", v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(amA, "hashCode", "()I"); exc != nil {
		t.Fatalf("mixed ArrayMap <-> HashMap cycle hashCode threw: %s", v.FormatException(exc))
	}
}

func TestV0610BigDecimalBoundsOverflowMathContextAndNPE(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	newBD := func(s string) *vm.Object {
		t.Helper()
		o := v.NewObject("Ljava/math/BigDecimal;")
		_, exc := v.CallVirtual(o, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(s)))
		if exc != nil {
			t.Fatalf("new BigDecimal(%q) failed: %s", s, v.FormatException(exc))
		}
		return o
	}
	halfUp := v.GetStaticField("Ljava/math/RoundingMode;", "HALF_UP").Ref
	newMC := func(prec int32, rm *vm.Object) *vm.Object {
		t.Helper()
		mc := v.NewObject("Ljava/math/MathContext;")
		_, exc := v.CallVirtual(mc, "<init>", "(ILjava/math/RoundingMode;)V", vm.IntVal(prec), vm.RefVal(rm))
		if exc != nil {
			t.Fatalf("new MathContext(%d) failed: %s", prec, v.FormatException(exc))
		}
		return mc
	}

	// B1.1: Unbounded setScale & BigInteger.pow rejected with ArithmeticException (no OOM/hang)
	one := newBD("1")
	if _, exc := v.CallVirtual(one, "setScale", "(I)Ljava/math/BigDecimal;", vm.IntVal(100_000_000)); exc == nil || exc.Class.Descriptor != "Ljava/lang/ArithmeticException;" {
		t.Fatalf("expected ArithmeticException for setScale(100_000_000), got %v", v.FormatException(exc))
	}
	biTen := v.GetStaticField("Ljava/math/BigInteger;", "TEN").Ref
	if _, exc := v.CallVirtual(biTen, "pow", "(I)Ljava/math/BigInteger;", vm.IntVal(999_999_999)); exc == nil || exc.Class.Descriptor != "Ljava/lang/ArithmeticException;" {
		t.Fatalf("expected ArithmeticException for TEN.pow(999_999_999), got %v", v.FormatException(exc))
	}

	// B1.2: scale == math.MinInt32 (no Go negative strings.Repeat panic, int64 scale overflow detected)
	minScaleVal, exc := v.CallStatic("Ljava/math/BigDecimal;", "valueOf", "(JI)Ljava/math/BigDecimal;", vm.LongVal(1), vm.IntVal(math.MinInt32))
	if exc != nil || minScaleVal.Ref == nil {
		t.Fatalf("BigDecimal.valueOf(1, MinInt32) failed: %s", v.FormatException(exc))
	}
	if sVal, exc := v.CallVirtual(minScaleVal.Ref, "toString", "()Ljava/lang/String;"); exc != nil || v.GoString(sVal.Ref) != "1E+2147483648" {
		t.Fatalf("MinInt32 scale toString() = %q, exc=%v", v.GoString(sVal.Ref), v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(minScaleVal.Ref, "toPlainString", "()Ljava/lang/String;"); exc == nil || exc.Class.Descriptor != "Ljava/lang/ArithmeticException;" {
		t.Fatalf("expected ArithmeticException on extreme toPlainString, got %v", v.FormatException(exc))
	}
	if dv, exc := v.CallVirtual(minScaleVal.Ref, "doubleValue", "()D"); exc != nil || !math.IsInf(dv.Double(), 1) {
		t.Fatalf("MinInt32 scale doubleValue() = %v, exc=%v", dv.Double(), v.FormatException(exc))
	}
	if lv, exc := v.CallVirtual(minScaleVal.Ref, "longValue", "()J"); exc != nil || lv.Long() != 0 {
		t.Fatalf("MinInt32 scale longValue() = %d (want 0 mod 2^64), exc=%v", lv.Long(), v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(minScaleVal.Ref, "movePointRight", "(I)Ljava/math/BigDecimal;", vm.IntVal(1)); exc == nil || exc.Class.Descriptor != "Ljava/lang/ArithmeticException;" {
		t.Fatalf("expected ArithmeticException on scale int32 underflow, got %v", v.FormatException(exc))
	}

	// B1.3: 1e100000000.doubleValue() parses via canonical scientific string in O(1)
	huge := newBD("1e100000000")
	if dv, exc := v.CallVirtual(huge, "doubleValue", "()D"); exc != nil || !math.IsInf(dv.Double(), 1) {
		t.Fatalf("1e100000000.doubleValue() = %v, exc=%v", dv.Double(), v.FormatException(exc))
	}

	// H6.1: MathContext significant-digit precision on divide / round / add / pow(-n)
	mc2 := newMC(2, halfUp)
	million := newBD("1000000")
	q1, exc := v.CallVirtual(one, "divide", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", vm.RefVal(million), vm.RefVal(mc2))
	if exc != nil {
		t.Fatalf("1 / 1_000_000 divide(mc2) failed: %s", v.FormatException(exc))
	}
	if cmp, _ := v.CallVirtual(q1.Ref, "compareTo", "(Ljava/math/BigDecimal;)I", vm.RefVal(newBD("0.000001"))); cmp.Int() != 0 {
		s, _ := v.CallVirtual(q1.Ref, "toString", "()Ljava/lang/String;")
		t.Fatalf("1 / 1_000_000 with mc2 = %s, want value equal to 1E-6", v.GoString(s.Ref))
	}
	threeMillion := newBD("3000000")
	q3, exc := v.CallVirtual(one, "divide", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", vm.RefVal(threeMillion), vm.RefVal(mc2))
	if exc != nil {
		t.Fatalf("1 / 3_000_000 divide(mc2) failed: %s", v.FormatException(exc))
	}
	q3Str, _ := v.CallVirtual(q3.Ref, "toString", "()Ljava/lang/String;")
	if v.GoString(q3Str.Ref) != "3.3E-7" {
		t.Fatalf("1 / 3_000_000 with mc2 = %q, want 3.3E-7", v.GoString(q3Str.Ref))
	}

	mcUnlim := v.GetStaticField("Ljava/math/MathContext;", "UNLIMITED").Ref
	if _, exc := v.CallVirtual(one, "divide", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", vm.RefVal(newBD("3")), vm.RefVal(mcUnlim)); exc == nil || exc.Class.Descriptor != "Ljava/lang/ArithmeticException;" {
		t.Fatalf("expected ArithmeticException for 1/3 with MathContext.UNLIMITED, got %v", v.FormatException(exc))
	}

	rVal, exc := v.CallVirtual(newBD("9.99"), "round", "(Ljava/math/MathContext;)Ljava/math/BigDecimal;", vm.RefVal(mc2))
	if exc != nil {
		t.Fatalf("9.99.round(mc2) failed: %s", v.FormatException(exc))
	}
	rPlain, _ := v.CallVirtual(rVal.Ref, "toPlainString", "()Ljava/lang/String;")
	if v.GoString(rPlain.Ref) != "10" {
		t.Fatalf("9.99.round(mc2).toPlainString() = %q, want 10", v.GoString(rPlain.Ref))
	}

	mc4 := newMC(4, halfUp)
	negPow, exc := v.CallVirtual(newBD("2"), "pow", "(ILjava/math/MathContext;)Ljava/math/BigDecimal;", vm.IntVal(-3), vm.RefVal(mc4))
	if exc != nil {
		t.Fatalf("2.pow(-3, mc4) failed: %s", v.FormatException(exc))
	}
	npStr, _ := v.CallVirtual(negPow.Ref, "toPlainString", "()Ljava/lang/String;")
	if v.GoString(npStr.Ref) != "0.125" {
		t.Fatalf("2.pow(-3, mc4) = %q, want 0.125", v.GoString(npStr.Ref))
	}

	// H6.2: null arguments throw NullPointerException
	for _, m := range []struct{ name, desc string }{
		{"add", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;"},
		{"divide", "(Ljava/math/BigDecimal;)Ljava/math/BigDecimal;"},
		{"compareTo", "(Ljava/math/BigDecimal;)I"},
		{"round", "(Ljava/math/MathContext;)Ljava/math/BigDecimal;"},
	} {
		_, exc := v.CallVirtual(one, m.name, m.desc, vm.NullVal())
		if exc == nil || exc.Class.Descriptor != "Ljava/lang/NullPointerException;" {
			t.Fatalf("BigDecimal.%s(null) expected NullPointerException, got %v", m.name, v.FormatException(exc))
		}
	}
}

func TestV0610CountDownLatchVMCloseAndExecutorSemantics(t *testing.T) {
	// 1. B3: CountDownLatch.await() exits in milliseconds when VM.Close() fires.
	vClose := vm.New()
	_ = NewEnv(vClose, NewVFS(""))
	latch := vClose.NewObject("Ljava/util/concurrent/CountDownLatch;")
	_, _ = vClose.CallVirtual(latch, "<init>", "(I)V", vm.IntVal(1))
	secUnit := vClose.GetStaticField("Ljava/util/concurrent/TimeUnit;", "SECONDS").Ref

	awaitDone := make(chan bool, 1)
	go func() {
		vClose.LockGIL()
		res, _ := vClose.CallVirtual(latch, "await", "(JLjava/util/concurrent/TimeUnit;)Z", vm.LongVal(30), vm.RefVal(secUnit))
		vClose.UnlockGIL()
		awaitDone <- res.Bool()
	}()
	time.Sleep(25 * time.Millisecond)
	t0 := time.Now()
	vClose.Close()
	select {
	case ok := <-awaitDone:
		if ok {
			t.Fatalf("expected CountDownLatch.await(timeout) == false on VM.Close()")
		}
		if elapsed := time.Since(t0); elapsed > 500*time.Millisecond {
			t.Fatalf("CountDownLatch.await took %v after VM.Close()", elapsed)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("CountDownLatch.await hung after VM.Close()")
	}

	// 2. H4: SingleThreadExecutor strict 1-worker FIFO even when Task 1 yields GIL AND caller calls f2.get()!
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))
	v.LockGIL()
	defer v.UnlockGIL()

	const yieldCallCls = "Lcom/example/YieldingCallable;"
	v.RegisterHostClass(yieldCallCls, "Ljava/lang/Object;", "Ljava/util/concurrent/Callable;")
	var events []string
	v.RegisterNative(yieldCallCls, "call", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		tag := v.GoString(self.GetField("_tag").Ref)
		events = append(events, tag+":start")
		if tag == "t1" {
			v.SleepGIL(40)
		}
		events = append(events, tag+":end")
		return vm.RefVal(v.NewString(tag + ":done")), nil
	})

	poolVal, _ := v.CallStatic("Ljava/util/concurrent/Executors;", "newSingleThreadExecutor", "()Ljava/util/concurrent/ExecutorService;")
	pool := poolVal.Ref
	c1 := v.NewObject(yieldCallCls)
	c1.SetField("_tag", vm.RefVal(v.NewString("t1")))
	c2 := v.NewObject(yieldCallCls)
	c2.SetField("_tag", vm.RefVal(v.NewString("t2")))

	f1, _ := v.CallVirtual(pool, "submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", vm.RefVal(c1))
	f2, _ := v.CallVirtual(pool, "submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", vm.RefVal(c2))
	// Immediately await f2 while t1 is sleeping without holding GIL: f2 MUST wait for t1 on the single worker!
	sec := v.GetStaticField("Ljava/util/concurrent/TimeUnit;", "SECONDS").Ref
	r2, exc := v.CallVirtual(f2.Ref, "get", "(JLjava/util/concurrent/TimeUnit;)Ljava/lang/Object;", vm.LongVal(2), vm.RefVal(sec))
	if exc != nil || v.GoString(r2.Ref) != "t2:done" {
		t.Fatalf("f2.get failed: got=%q exc=%v", v.GoString(r2.Ref), v.FormatException(exc))
	}
	r1, exc := v.CallVirtual(f1.Ref, "get", "()Ljava/lang/Object;")
	if exc != nil || v.GoString(r1.Ref) != "t1:done" {
		t.Fatalf("f1.get failed: %v", v.FormatException(exc))
	}
	wantEvents := "t1:start,t1:end,t2:start,t2:end"
	if got := strings.Join(events, ","); got != wantEvents {
		t.Fatalf("SingleThreadExecutor violated 1-worker FIFO across GIL yield: got %q, want %q", got, wantEvents)
	}

	// 3. H4: invokeAll executes Callable once, subsequent future.get() returns cached result without re-running!
	const onceCallCls = "Lcom/example/OnceCallable;"
	v.RegisterHostClass(onceCallCls, "Ljava/lang/Object;", "Ljava/util/concurrent/Callable;")
	var invokeCalls atomic.Int32
	v.RegisterNative(onceCallCls, "call", "()Ljava/lang/Object;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		n := invokeCalls.Add(1)
		return vm.RefVal(vm.BoxValue(v, "I", vm.IntVal(n))), nil
	})
	taskList := v.NewObject("Ljava/util/ArrayList;")
	_, _ = v.CallVirtual(taskList, "<init>", "()V")
	_, _ = v.CallVirtual(taskList, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewObject(onceCallCls)))
	futList, exc := v.CallVirtual(pool, "invokeAll", "(Ljava/util/Collection;)Ljava/util/List;", vm.RefVal(taskList))
	if exc != nil || futList.Ref == nil {
		t.Fatalf("invokeAll failed: %v", v.FormatException(exc))
	}
	fut0, _ := v.CallVirtual(futList.Ref, "get", "(I)Ljava/lang/Object;", vm.IntVal(0))
	gotVal, exc := v.CallVirtual(fut0.Ref, "get", "()Ljava/lang/Object;")
	if exc != nil || vm.UnboxValue("I", gotVal.Ref).Int() != 1 || invokeCalls.Load() != 1 {
		t.Fatalf("invokeAll + future.get ran Callable %d times (val=%v, exc=%v), want 1", invokeCalls.Load(), gotVal, v.FormatException(exc))
	}

	// 4. H4: shutdown + awaitTermination + post-shutdown RejectedExecutionException
	_, _ = v.CallVirtual(pool, "shutdown", "()V")
	if isSd, _ := v.CallVirtual(pool, "isShutdown", "()Z"); !isSd.Bool() {
		t.Fatalf("expected isShutdown() == true")
	}
	if term, _ := v.CallVirtual(pool, "awaitTermination", "(JLjava/util/concurrent/TimeUnit;)Z", vm.LongVal(2), vm.RefVal(sec)); !term.Bool() {
		t.Fatalf("expected awaitTermination() == true after workers drained")
	}
	if _, exc := v.CallVirtual(pool, "submit", "(Ljava/util/concurrent/Callable;)Ljava/util/concurrent/Future;", vm.RefVal(v.NewObject(onceCallCls))); exc == nil || exc.Class.Descriptor != "Ljava/util/concurrent/RejectedExecutionException;" {
		t.Fatalf("expected RejectedExecutionException after shutdown, got %v", v.FormatException(exc))
	}
}

func TestV0610DeterministicMountedFileModTime(t *testing.T) {
	payload := []byte("deterministic-package-archive-bytes")
	v1 := vm.New()
	defer v1.Close()
	e1 := NewEnv(v1, NewVFS(""))
	e1.VFS.MountReadOnly("/data/app/com.example.demo/base.apk", payload)

	v2 := vm.New()
	defer v2.Close()
	e2 := NewEnv(v2, NewVFS(""))
	e2.VFS.MountReadOnly("/data/app/com.example.demo/base.apk", payload)

	f1 := v1.NewObject("Ljava/io/File;")
	_, _ = v1.CallVirtual(f1, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v1.NewString("/data/app/com.example.demo/base.apk")))
	t1, _ := v1.CallVirtual(f1, "lastModified", "()J")

	f2 := v2.NewObject("Ljava/io/File;")
	_, _ = v2.CallVirtual(f2, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v2.NewString("/data/app/com.example.demo/base.apk")))
	t2, _ := v2.CallVirtual(f2, "lastModified", "()J")

	if t1.Long() <= 0 || t1.Long() != t2.Long() {
		t.Fatalf("expected stable non-zero mounted APK mtime across sessions, got %d vs %d", t1.Long(), t2.Long())
	}

	// M11-VFS: explicit SetLastModified(0), AppendFile modTimes update, and Remove cleanup
	p := "/data/user/0/com.example.demo/files/log.txt"
	_ = e1.VFS.WriteFile(p, []byte("a"))
	e1.VFS.SetModTimeMilli(p, 0)
	if got := e1.VFS.ModTimeMilli(p); got != 0 {
		t.Fatalf("expected explicit 0 mtime to be preserved, got %d", got)
	}
	_ = e1.VFS.AppendFile(p, []byte("b"))
	if got := e1.VFS.ModTimeMilli(p); got <= 0 {
		t.Fatalf("expected AppendFile to refresh ModTimeMilli > 0, got %d", got)
	}
	e1.VFS.Remove(p)
	if got := e1.VFS.ModTimeMilli(p); got != 0 {
		t.Fatalf("expected removed file ModTimeMilli == 0, got %d", got)
	}
}

func TestV0610SingleThreadExecutorFIFOAndJSONTokener(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	const taskClass = "Lcom/example/FifoTask;"
	v.RegisterHostClass(taskClass, "Ljava/lang/Object;", "Ljava/lang/Runnable;")
	var seq atomic.Int32
	order := make([]int32, 0, 12)
	latch := v.NewObject("Ljava/util/concurrent/CountDownLatch;")
	_, _ = v.CallVirtual(latch, "<init>", "(I)V", vm.IntVal(12))
	v.RegisterNative(taskClass, "run", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		id := self.GetField("_id").Int()
		got := seq.Add(1)
		if got == id {
			order = append(order, id)
		}
		_, _ = v.CallVirtual(latch, "countDown", "()V")
		return vm.NullVal(), nil
	})
	v.LockGIL()
	defer v.UnlockGIL()

	poolVal, _ := v.CallStatic("Ljava/util/concurrent/Executors;", "newSingleThreadExecutor", "()Ljava/util/concurrent/ExecutorService;")
	for i := int32(1); i <= 12; i++ {
		task := v.NewObject(taskClass)
		task.SetField("_id", vm.IntVal(i))
		_, _ = v.CallVirtual(poolVal.Ref, "execute", "(Ljava/lang/Runnable;)V", vm.RefVal(task))
	}
	_, exc := v.CallVirtual(latch, "await", "()V")
	if exc != nil || len(order) != 12 {
		t.Fatalf("SingleThreadExecutor FIFO failed: order=%v exc=%v", order, v.FormatException(exc))
	}

	// JSONTokener UTF-16 surrogate pair decoding (\uD83D\uDE00 -> U+1F600 😀) + comments (M3)
	tok := v.NewObject("Lorg/json/JSONTokener;")
	_, _ = v.CallVirtual(tok, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(`  /* comment */ "hi \uD83D\uDE00!"`)))
	vStr, exc := v.CallVirtual(tok, "nextValue", "()Ljava/lang/Object;")
	if exc != nil || v.GoString(vStr.Ref) != "hi 😀!" {
		t.Fatalf("JSONTokener surrogate pair nextValue = %q, exc=%v", v.GoString(vStr.Ref), v.FormatException(exc))
	}
}

func TestV0610JSONArrayXmlPullXmlSerializerAndKeyStorePersistence(t *testing.T) {
	sharedVFS := NewVFS("")

	// Session 1: JSON live backing + >2^53 Long precision + NaN rejection, XmlPullParser, XmlSerializer, KeyStore write
	func() {
		v := vm.New()
		defer v.Close()
		e := NewEnv(v, sharedVFS)
		e.PkgName = "com.example.app"

		// M3: JSONArray live backing slice + int64 precision + NaN rejection
		jo := v.NewObject("Lorg/json/JSONObject;")
		_, exc := v.CallVirtual(jo, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(`{"big":9007199254740993,"bad":"NaN","nested":[[10]]}`)))
		if exc != nil {
			t.Fatalf("JSONObject.<init>: %s", v.FormatException(exc))
		}
		bigL, exc := v.CallVirtual(jo, "getLong", "(Ljava/lang/String;)J", vm.RefVal(v.NewString("big")))
		if exc != nil || bigL.Long() != 9007199254740993 {
			t.Fatalf("JSONObject.getLong(>2^53) = %d, want 9007199254740993 (exc=%v)", bigL.Long(), v.FormatException(exc))
		}
		if _, exc := v.CallVirtual(jo, "getLong", "(Ljava/lang/String;)J", vm.RefVal(v.NewString("bad"))); exc == nil {
			t.Fatalf("expected JSONException for getLong(\"NaN\")")
		}
		outerArr, _ := v.CallVirtual(jo, "getJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", vm.RefVal(v.NewString("nested")))
		innerArr, _ := v.CallVirtual(outerArr.Ref, "getJSONArray", "(I)Lorg/json/JSONArray;", vm.IntVal(0))
		_, _ = v.CallVirtual(innerArr.Ref, "put", "(I)Lorg/json/JSONArray;", vm.IntVal(20))
		innerAgain, _ := v.CallVirtual(outerArr.Ref, "getJSONArray", "(I)Lorg/json/JSONArray;", vm.IntVal(0))
		innerLen, _ := v.CallVirtual(innerAgain.Ref, "length", "()I")
		if innerLen.Int() != 2 {
			t.Fatalf("JSONArray.getJSONArray returned detached copy instead of live slice: len=%d, want 2", innerLen.Int())
		}

		// M3: XmlPullParser xmlns exclusion, require(), and nextTag() non-whitespace error
		fac, _ := v.CallStatic("Lorg/xmlpull/v1/XmlPullParserFactory;", "newInstance", "()Lorg/xmlpull/v1/XmlPullParserFactory;")
		xppVal, _ := v.CallVirtual(fac.Ref, "newPullParser", "()Lorg/xmlpull/v1/XmlPullParser;")
		sr := v.NewObject("Ljava/io/StringReader;")
		_, _ = v.CallVirtual(sr, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(`<map xmlns="urn:test" xmlns:a="urn:a" version="1">  <string name="cc">65</string></map>`)))
		_, _ = v.CallVirtual(xppVal.Ref, "setInput", "(Ljava/io/Reader;)V", vm.RefVal(sr))
		nt1, exc := v.CallVirtual(xppVal.Ref, "nextTag", "()I")
		if exc != nil || nt1.Int() != 2 {
			t.Fatalf("XmlPullParser.nextTag root = %d, exc=%v", nt1.Int(), v.FormatException(exc))
		}
		if ac, _ := v.CallVirtual(xppVal.Ref, "getAttributeCount", "()I"); ac.Int() != 1 {
			t.Fatalf("expected xmlns attributes excluded from getAttributeCount (want 1, got %d)", ac.Int())
		}
		if _, exc := v.CallVirtual(xppVal.Ref, "require", "(ILjava/lang/String;Ljava/lang/String;)V", vm.IntVal(2), vm.RefVal(v.NewString("urn:test")), vm.RefVal(v.NewString("map"))); exc != nil {
			t.Fatalf("XmlPullParser.require valid failed: %s", v.FormatException(exc))
		}
		if _, exc := v.CallVirtual(xppVal.Ref, "require", "(ILjava/lang/String;Ljava/lang/String;)V", vm.IntVal(2), vm.NullVal(), vm.RefVal(v.NewString("wrong"))); exc == nil {
			t.Fatalf("expected XmlPullParserException from require() on mismatched name")
		}
		// Whitespace before <string> skipped by nextTag(); non-whitespace text inside <string> must fail nextTag()!
		if nt2, exc := v.CallVirtual(xppVal.Ref, "nextTag", "()I"); exc != nil || nt2.Int() != 2 {
			t.Fatalf("XmlPullParser.nextTag child = %d, exc=%v", nt2.Int(), v.FormatException(exc))
		}
		if _, exc := v.CallVirtual(xppVal.Ref, "nextTag", "()I"); exc == nil {
			t.Fatalf("expected XmlPullParserException when nextTag() encounters non-whitespace TEXT")
		}

		// nextToken() must reach END_DOCUMENT, or token loops never finish.
		tokens := v.NewObject("Ljava/io/StringReader;")
		_, _ = v.CallVirtual(tokens, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(`<a>x</a>`)))
		tp, _ := v.CallVirtual(fac.Ref, "newPullParser", "()Lorg/xmlpull/v1/XmlPullParser;")
		_, _ = v.CallVirtual(tp.Ref, "setInput", "(Ljava/io/Reader;)V", vm.RefVal(tokens))
		for i, want := range []int32{2, 4, 3, 1, 1} {
			if got, exc := v.CallVirtual(tp.Ref, "nextToken", "()I"); exc != nil || got.Int() != want {
				t.Fatalf("nextToken #%d = %d, want %d (exc=%v)", i, got.Int(), want, v.FormatException(exc))
			}
		}

		// M3: XmlSerializer tagOpen check, \n/\r/\t attribute escaping, and standalone parameter
		serVal, _ := v.CallStatic("Landroid/util/Xml;", "newSerializer", "()Lorg/xmlpull/v1/XmlSerializer;")
		ser := serVal.Ref
		baos := v.NewObject("Ljava/io/ByteArrayOutputStream;")
		_, _ = v.CallVirtual(baos, "<init>", "()V")
		_, _ = v.CallVirtual(ser, "setOutput", "(Ljava/io/OutputStream;Ljava/lang/String;)V", vm.RefVal(baos), vm.RefVal(v.NewString("UTF-8")))
		_, _ = v.CallVirtual(ser, "startDocument", "(Ljava/lang/String;Ljava/lang/Boolean;)V", vm.RefVal(v.NewString("UTF-8")), vm.RefVal(vm.BoxValue(v, "Z", vm.BoolVal(false))))
		if _, exc := v.CallVirtual(ser, "attribute", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", vm.NullVal(), vm.RefVal(v.NewString("k")), vm.RefVal(v.NewString("v"))); exc == nil || exc.Class.Descriptor != "Ljava/lang/IllegalStateException;" {
			t.Fatalf("expected IllegalStateException calling attribute() outside startTag, got %v", v.FormatException(exc))
		}
		_, _ = v.CallVirtual(ser, "startTag", "(Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", vm.NullVal(), vm.RefVal(v.NewString("item")))
		_, _ = v.CallVirtual(ser, "attribute", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", vm.NullVal(), vm.RefVal(v.NewString("val")), vm.RefVal(v.NewString("a\nb\rc\td\"e")))
		_, _ = v.CallVirtual(ser, "endTag", "(Ljava/lang/String;Ljava/lang/String;)Lorg/xmlpull/v1/XmlSerializer;", vm.NullVal(), vm.RefVal(v.NewString("item")))
		_, _ = v.CallVirtual(ser, "endDocument", "()V")
		xmlBytesVal, _ := v.CallVirtual(baos, "toByteArray", "()[B")
		xmlOut := string(xmlBytesVal.Ref.Bytes())
		if !strings.Contains(xmlOut, "standalone='no'") || !strings.Contains(xmlOut, `val="a&#10;b&#13;c&#9;d&quot;e"`) {
			t.Fatalf("XmlSerializer output mismatch: %s", xmlOut)
		}

		// M7: View.getMeasuredWidth / getWidth / getRight / getMeasuredState mask state bits
		view := v.NewObject("Landroid/view/View;")
		_, _ = v.CallVirtual(view, "setMeasuredDimension", "(II)V", vm.IntVal(0x01000140), vm.IntVal(0x0100009a))
		mw, _ := v.CallVirtual(view, "getMeasuredWidth", "()I")
		gw, _ := v.CallVirtual(view, "getWidth", "()I")
		gr, _ := v.CallVirtual(view, "getRight", "()I")
		gh, _ := v.CallVirtual(view, "getHeight", "()I")
		ms, _ := v.CallVirtual(view, "getMeasuredState", "()I")
		if mw.Int() != 0x140 || gw.Int() != 0x140 || gr.Int() != 0x140 || gh.Int() != 0x9a || ms.Int() != 0x01000100 {
			t.Fatalf("View MEASURED_SIZE_MASK / getMeasuredState failed: mw=0x%x gw=0x%x gr=0x%x gh=0x%x state=0x%x",
				mw.Int(), gw.Int(), gr.Int(), gh.Int(), ms.Int())
		}

		// KeyStore SecretKey + RSA KeyPair generation persisted to /data/misc/keystore/<pkg>.json (outside app filesDir)
		builder := v.NewObject("Landroid/security/keystore/KeyGenParameterSpec$Builder;")
		_, _ = v.CallVirtual(builder, "<init>", "(Ljava/lang/String;I)V", vm.RefVal(v.NewString("aes_alias")), vm.IntVal(3))
		spec, _ := v.CallVirtual(builder, "build", "()Landroid/security/keystore/KeyGenParameterSpec;")
		kg, _ := v.CallStatic("Ljavax/crypto/KeyGenerator;", "getInstance", "(Ljava/lang/String;Ljava/lang/String;)Ljavax/crypto/KeyGenerator;", vm.RefVal(v.NewString("AES")), vm.RefVal(v.NewString("AndroidKeyStore")))
		_, _ = v.CallVirtual(kg.Ref, "init", "(Ljava/security/spec/AlgorithmParameterSpec;)V", spec)
		sk1, _ := v.CallVirtual(kg.Ref, "generateKey", "()Ljavax/crypto/SecretKey;")
		enc1, _ := v.CallVirtual(sk1.Ref, "getEncoded", "()[B")
		sharedVFS.WriteFile("/tmp/sk1.bin", enc1.Ref.Bytes())

		pBuilder := v.NewObject("Landroid/security/keystore/KeyGenParameterSpec$Builder;")
		_, _ = v.CallVirtual(pBuilder, "<init>", "(Ljava/lang/String;I)V", vm.RefVal(v.NewString("rsa_alias")), vm.IntVal(12))
		pSpec, _ := v.CallVirtual(pBuilder, "build", "()Landroid/security/keystore/KeyGenParameterSpec;")
		kpg, _ := v.CallStatic("Ljava/security/KeyPairGenerator;", "getInstance", "(Ljava/lang/String;Ljava/lang/String;)Ljava/security/KeyPairGenerator;", vm.RefVal(v.NewString("RSA")), vm.RefVal(v.NewString("AndroidKeyStore")))
		_, _ = v.CallVirtual(kpg.Ref, "initialize", "(Ljava/security/spec/AlgorithmParameterSpec;)V", pSpec)
		_, _ = v.CallVirtual(kpg.Ref, "generateKeyPair", "()Ljava/security/KeyPair;")

		for _, name := range sharedVFS.ListDir("/data/user/0/com.example.app/files") {
			if strings.Contains(name, "keystore") {
				t.Fatalf("keystore file leaked into app filesDir: %s", name)
			}
		}
	}()

	// Session 2: Verify persisted RSA Certificate.getPublicKey() matches reloaded PrivateKey!
	v2 := vm.New()
	defer v2.Close()
	e2 := NewEnv(v2, sharedVFS)
	e2.PkgName = "com.example.app"
	ksVal, _ := v2.CallStatic("Ljava/security/KeyStore;", "getInstance", "(Ljava/lang/String;)Ljava/security/KeyStore;", vm.RefVal(v2.NewString("AndroidKeyStore")))
	_, _ = v2.CallVirtual(ksVal.Ref, "load", "(Ljava/security/KeyStore$LoadStoreParameter;)V", vm.NullVal())

	aesEnt, _ := v2.CallVirtual(ksVal.Ref, "getEntry", "(Ljava/lang/String;Ljava/security/KeyStore$ProtectionParameter;)Ljava/security/KeyStore$Entry;", vm.RefVal(v2.NewString("aes_alias")), vm.NullVal())
	sk2, _ := v2.CallVirtual(aesEnt.Ref, "getSecretKey", "()Ljavax/crypto/SecretKey;")
	enc2, _ := v2.CallVirtual(sk2.Ref, "getEncoded", "()[B")
	wantBytes, _ := sharedVFS.ReadFile("/tmp/sk1.bin")
	if enc2.Ref == nil || !bytes.Equal(enc2.Ref.Bytes(), wantBytes) {
		t.Fatalf("reloaded AES key bytes did not match persisted key")
	}

	rsaEnt, _ := v2.CallVirtual(ksVal.Ref, "getEntry", "(Ljava/lang/String;Ljava/security/KeyStore$ProtectionParameter;)Ljava/security/KeyStore$Entry;", vm.RefVal(v2.NewString("rsa_alias")), vm.NullVal())
	privKey, _ := v2.CallVirtual(rsaEnt.Ref, "getPrivateKey", "()Ljava/security/PrivateKey;")
	cert, _ := v2.CallVirtual(rsaEnt.Ref, "getCertificate", "()Ljava/security/cert/Certificate;")
	pubKey, _ := v2.CallVirtual(cert.Ref, "getPublicKey", "()Ljava/security/PublicKey;")

	rsaCipher, _ := v2.CallStatic("Ljavax/crypto/Cipher;", "getInstance", "(Ljava/lang/String;)Ljavax/crypto/Cipher;", vm.RefVal(v2.NewString("RSA/ECB/PKCS1Padding")))
	msg := []byte("persisted-rsa-keypair-match")
	_, exc := v2.CallVirtual(rsaCipher.Ref, "init", "(ILjava/security/Key;)V", vm.IntVal(1), pubKey)
	if exc != nil {
		t.Fatalf("RSA init(ENCRYPT, cert.getPublicKey()) failed: %s", v2.FormatException(exc))
	}
	ct, exc := v2.CallVirtual(rsaCipher.Ref, "doFinal", "([B)[B", vm.RefVal(v2.NewByteArray(msg)))
	if exc != nil {
		t.Fatalf("RSA encrypt with cert.getPublicKey() failed: %s", v2.FormatException(exc))
	}
	_, exc = v2.CallVirtual(rsaCipher.Ref, "init", "(ILjava/security/Key;)V", vm.IntVal(2), privKey)
	if exc != nil {
		t.Fatalf("RSA init(DECRYPT, privKey) failed: %s", v2.FormatException(exc))
	}
	pt, exc := v2.CallVirtual(rsaCipher.Ref, "doFinal", "([B)[B", ct)
	if exc != nil || pt.Ref == nil || !bytes.Equal(pt.Ref.Bytes(), msg) {
		t.Fatalf("reloaded cert.getPublicKey() did not match PrivateKey: pt=%q exc=%v", pt.Ref, v2.FormatException(exc))
	}

	// Switching PkgName isolates KeyStore cache
	e2.PkgName = "com.example.other"
	hasInOther, _ := v2.CallVirtual(ksVal.Ref, "containsAlias", "(Ljava/lang/String;)Z", vm.RefVal(v2.NewString("aes_alias")))
	if hasInOther.Bool() {
		t.Fatalf("expected KeyStore cache to isolate across PkgName changes")
	}
}

func TestV0610CipherModesIVGCMTagAndPKCS5Validation(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	key := make([]byte, 16)
	iv := make([]byte, 16)
	for i := range key {
		key[i] = byte(i + 1)
		iv[i] = byte(0xa0 + i)
	}
	sk := v.NewObject("Ljavax/crypto/spec/SecretKeySpec;")
	_, _ = v.CallVirtual(sk, "<init>", "([BLjava/lang/String;)V", vm.RefVal(v.NewByteArray(key)), vm.RefVal(v.NewString("AES")))
	ivSpec := v.NewObject("Ljavax/crypto/spec/IvParameterSpec;")
	_, _ = v.CallVirtual(ivSpec, "<init>", "([B)V", vm.RefVal(v.NewByteArray(iv)))
	shortIVSpec := v.NewObject("Ljavax/crypto/spec/IvParameterSpec;")
	_, _ = v.CallVirtual(shortIVSpec, "<init>", "([B)V", vm.RefVal(v.NewByteArray(iv[:12])))

	plain := []byte("short-stream-5b")
	var cfb128CT, cfb8CT []byte
	for _, xform := range []string{"AES/OFB/NoPadding", "AES/CFB/NoPadding", "AES/CFB8/NoPadding"} {
		cVal, _ := v.CallStatic("Ljavax/crypto/Cipher;", "getInstance", "(Ljava/lang/String;)Ljavax/crypto/Cipher;", vm.RefVal(v.NewString(xform)))
		// Non-16-byte IV must throw InvalidAlgorithmParameterException
		if _, exc := v.CallVirtual(cVal.Ref, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V", vm.IntVal(1), vm.RefVal(sk), vm.RefVal(shortIVSpec)); exc == nil || exc.Class.Descriptor != "Ljava/security/InvalidAlgorithmParameterException;" {
			t.Fatalf("%s expected InvalidAlgorithmParameterException on 12-byte IV, got %v", xform, v.FormatException(exc))
		}
		_, _ = v.CallVirtual(cVal.Ref, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V", vm.IntVal(1), vm.RefVal(sk), vm.RefVal(ivSpec))
		ct, exc := v.CallVirtual(cVal.Ref, "doFinal", "([B)[B", vm.RefVal(v.NewByteArray(plain)))
		if exc != nil || ct.Ref == nil || len(ct.Ref.Bytes()) != len(plain) {
			t.Fatalf("%s encrypt failed: %v", xform, v.FormatException(exc))
		}
		if xform == "AES/CFB/NoPadding" {
			cfb128CT = append([]byte(nil), ct.Ref.Bytes()...)
		} else if xform == "AES/CFB8/NoPadding" {
			cfb8CT = append([]byte(nil), ct.Ref.Bytes()...)
		}
		_, _ = v.CallVirtual(cVal.Ref, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V", vm.IntVal(2), vm.RefVal(sk), vm.RefVal(ivSpec))
		pt, exc := v.CallVirtual(cVal.Ref, "doFinal", "([B)[B", ct)
		if exc != nil || pt.Ref == nil || !bytes.Equal(pt.Ref.Bytes(), plain) {
			t.Fatalf("%s round-trip mismatch: got %q, exc=%v", xform, pt.Ref.Bytes(), v.FormatException(exc))
		}
	}
	if bytes.Equal(cfb128CT, cfb8CT) {
		t.Fatalf("expected CFB8 and CFB128 to produce distinct multi-byte ciphertexts")
	}

	// AES/GCM 96-bit tag (_tLen = 96 -> +12 bytes) and cs.aad reset after doFinal
	gcmSpec := v.NewObject("Ljavax/crypto/spec/GCMParameterSpec;")
	_, _ = v.CallVirtual(gcmSpec, "<init>", "(I[B)V", vm.IntVal(96), vm.RefVal(v.NewByteArray(iv[:12])))
	gcmVal, _ := v.CallStatic("Ljavax/crypto/Cipher;", "getInstance", "(Ljava/lang/String;)Ljavax/crypto/Cipher;", vm.RefVal(v.NewString("AES/GCM/NoPadding")))
	_, _ = v.CallVirtual(gcmVal.Ref, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V", vm.IntVal(1), vm.RefVal(sk), vm.RefVal(gcmSpec))
	_, _ = v.CallVirtual(gcmVal.Ref, "updateAAD", "([B)V", vm.RefVal(v.NewByteArray([]byte("hdr1"))))
	gcmCT, exc := v.CallVirtual(gcmVal.Ref, "doFinal", "([B)[B", vm.RefVal(v.NewByteArray(plain)))
	if exc != nil || len(gcmCT.Ref.Bytes()) != len(plain)+12 {
		t.Fatalf("GCM 96-bit tag len=%d (want %d), exc=%v", len(gcmCT.Ref.Bytes()), len(plain)+12, v.FormatException(exc))
	}
	// Second operation WITHOUT updateAAD must not inherit stale "hdr1" AAD!
	_, _ = v.CallVirtual(gcmVal.Ref, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V", vm.IntVal(1), vm.RefVal(sk), vm.RefVal(gcmSpec))
	gcmCT2, _ := v.CallVirtual(gcmVal.Ref, "doFinal", "([B)[B", vm.RefVal(v.NewByteArray(plain)))
	_, _ = v.CallVirtual(gcmVal.Ref, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V", vm.IntVal(2), vm.RefVal(sk), vm.RefVal(gcmSpec))
	gcmPT2, exc := v.CallVirtual(gcmVal.Ref, "doFinal", "([B)[B", gcmCT2)
	if exc != nil || !bytes.Equal(gcmPT2.Ref.Bytes(), plain) {
		t.Fatalf("GCM stale AAD broke subsequent doFinal: exc=%v", v.FormatException(exc))
	}

	// AES/ECB/PKCS5Padding: 16-byte aligned plaintext must pad to 32 bytes, strip back to 16, and reject corrupt padding!
	block16 := []byte("0123456789abcdef")
	ecbVal, _ := v.CallStatic("Ljavax/crypto/Cipher;", "getInstance", "(Ljava/lang/String;)Ljavax/crypto/Cipher;", vm.RefVal(v.NewString("AES/ECB/PKCS5Padding")))
	_, _ = v.CallVirtual(ecbVal.Ref, "init", "(ILjava/security/Key;)V", vm.IntVal(1), vm.RefVal(sk))
	ecbCT, exc := v.CallVirtual(ecbVal.Ref, "doFinal", "([B)[B", vm.RefVal(v.NewByteArray(block16)))
	if exc != nil || len(ecbCT.Ref.Bytes()) != 32 {
		t.Fatalf("AES/ECB/PKCS5Padding on 16B input produced %d bytes (want 32), exc=%v", len(ecbCT.Ref.Bytes()), v.FormatException(exc))
	}
	_, _ = v.CallVirtual(ecbVal.Ref, "init", "(ILjava/security/Key;)V", vm.IntVal(2), vm.RefVal(sk))
	ecbPT, exc := v.CallVirtual(ecbVal.Ref, "doFinal", "([B)[B", ecbCT)
	if exc != nil || !bytes.Equal(ecbPT.Ref.Bytes(), block16) {
		t.Fatalf("AES/ECB/PKCS5Padding decrypt mismatch: got %dB, exc=%v", len(ecbPT.Ref.Bytes()), v.FormatException(exc))
	}
	tampered := append([]byte(nil), ecbCT.Ref.Bytes()...)
	tampered[31] ^= 0xff
	if _, exc := v.CallVirtual(ecbVal.Ref, "doFinal", "([B)[B", vm.RefVal(v.NewByteArray(tampered))); exc == nil || exc.Class.Descriptor != "Ljavax/crypto/BadPaddingException;" {
		t.Fatalf("expected BadPaddingException on tampered ECB PKCS5 ciphertext, got %v", v.FormatException(exc))
	}
}

func TestV0610UIHtmlIncludeSQLiteThemeScrollViewAndLayoutFixes(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))
	e.PkgName = "com.example.ui"

	// 1. H7: Html.fromHtml with U+0130 'İ' (2-byte UTF-8 -> 3-byte lower) and data-href vs href
	spVal, exc := v.CallStatic("Landroid/text/Html;", "fromHtml", "(Ljava/lang/String;)Landroid/text/Spanned;",
		vm.RefVal(v.NewString(`<a title="İİİ" data-href="https://wrong.invalid" HREF="https://example.com/safe?x=1&amp;y=2">click</a>`)))
	if exc != nil || spVal.Ref == nil {
		t.Fatalf("Html.fromHtml failed: %v", v.FormatException(exc))
	}
	if txt := v.GoString(spVal.Ref); txt != "click" {
		t.Fatalf("Html.fromHtml text = %q, want click", txt)
	}
	urlSpanCls := v.ClassObject(v.ResolveClass("Landroid/text/style/URLSpan;"))
	spansVal, _ := v.CallVirtual(spVal.Ref, "getSpans", "(IILjava/lang/Class;)[Ljava/lang/Object;", vm.IntVal(0), vm.IntVal(5), vm.RefVal(urlSpanCls))
	if spansVal.Ref == nil || len(spansVal.Ref.Refs()) != 1 {
		t.Fatalf("expected 1 URLSpan")
	}
	gotURL, _ := v.CallVirtual(spansVal.Ref.Refs()[0], "getURL", "()Ljava/lang/String;")
	if v.GoString(gotURL.Ref) != "https://example.com/safe?x=1&y=2" {
		t.Fatalf("URLSpan.getURL() = %q", v.GoString(gotURL.Ref))
	}

	// 2. H5: Method shadowing & field mismatch round-trips
	va := v.NewObject("Landroid/animation/ValueAnimator;")
	_, _ = v.CallVirtual(va, "setRepeatCount", "(I)V", vm.IntVal(7))
	if rc, _ := v.CallVirtual(va, "getRepeatCount", "()I"); rc.Int() != 7 {
		t.Fatalf("ValueAnimator.getRepeatCount() = %d, want 7", rc.Int())
	}
	interp := v.NewObject("Landroid/view/animation/DecelerateInterpolator;")
	_, _ = v.CallVirtual(va, "setInterpolator", "(Landroid/animation/TimeInterpolator;)V", vm.RefVal(interp))
	if gotIP, _ := v.CallVirtual(va, "getInterpolator", "()Landroid/animation/TimeInterpolator;"); gotIP.Ref != interp {
		t.Fatalf("Animator.getInterpolator() did not return setInterpolator instance")
	}
	vw := v.NewObject("Landroid/view/View;")
	_, _ = v.CallVirtual(vw, "setFitsSystemWindows", "(Z)V", vm.BoolVal(true))
	if fsw, _ := v.CallVirtual(vw, "getFitsSystemWindows", "()Z"); !fsw.Bool() {
		t.Fatalf("View.getFitsSystemWindows() == false after setFitsSystemWindows(true)")
	}
	tv := v.NewObject("Landroid/widget/TextView;")
	if cv0, _ := v.CallVirtual(tv, "isCursorVisible", "()Z"); !cv0.Bool() {
		t.Fatalf("TextView.isCursorVisible() should default to true")
	}
	_, _ = v.CallVirtual(tv, "setCursorVisible", "(Z)V", vm.BoolVal(false))
	if cv1, _ := v.CallVirtual(tv, "isCursorVisible", "()Z"); cv1.Bool() {
		t.Fatalf("TextView.isCursorVisible() remained true after setCursorVisible(false)")
	}
	_, _ = v.CallVirtual(tv, "setAllCaps", "(Z)V", vm.BoolVal(true))
	_, _ = v.CallVirtual(tv, "setMaxWidth", "(I)V", vm.IntVal(444))
	if ac, _ := v.CallVirtual(tv, "isAllCaps", "()Z"); !ac.Bool() {
		t.Fatalf("TextView.isAllCaps() == false after setAllCaps(true)")
	}
	if mw, _ := v.CallVirtual(tv, "getMaxWidth", "()I"); mw.Int() != 444 {
		t.Fatalf("TextView.getMaxWidth() = %d, want 444", mw.Int())
	}

	nc := v.NewObject("Landroid/app/NotificationChannel;")
	_, _ = v.CallVirtual(nc, "<init>", "(Ljava/lang/String;Ljava/lang/CharSequence;I)V",
		vm.RefVal(v.NewString("silent_ch")), vm.RefVal(v.NewString("Silent")), vm.IntVal(0)) // IMPORTANCE_NONE == 0
	_, _ = v.CallVirtual(nc, "enableLights", "(Z)V", vm.BoolVal(true))
	_, _ = v.CallVirtual(nc, "enableVibration", "(Z)V", vm.BoolVal(true))
	ncID, _ := v.CallVirtual(nc, "getId", "()Ljava/lang/String;")
	ncImp, _ := v.CallVirtual(nc, "getImportance", "()I")
	ncL, _ := v.CallVirtual(nc, "shouldShowLights", "()Z")
	ncV, _ := v.CallVirtual(nc, "shouldVibrate", "()Z")
	if v.GoString(ncID.Ref) != "silent_ch" || ncImp.Int() != 0 || !ncL.Bool() || !ncV.Bool() {
		t.Fatalf("NotificationChannel round-trip mismatch: id=%q imp=%d lights=%v vibrate=%v",
			v.GoString(ncID.Ref), ncImp.Int(), ncL.Bool(), ncV.Bool())
	}
	nm := v.NewObject("Landroid/app/NotificationManager;")
	nmCh, _ := v.CallVirtual(nm, "getNotificationChannel", "(Ljava/lang/String;)Landroid/app/NotificationChannel;", vm.RefVal(v.NewString("fetched_ch")))
	nmChID, _ := v.CallVirtual(nmCh.Ref, "getId", "()Ljava/lang/String;")
	if v.GoString(nmChID.Ref) != "fetched_ch" {
		t.Fatalf("NotificationManager.getNotificationChannel().getId() = %q, want fetched_ch", v.GoString(nmChID.Ref))
	}

	// 3. H9: SQLiteDatabase.endTransaction reentrant close(), reentrant endTransaction(), and onCommit throw semantics
	dbVal, exc := v.CallStatic(sqliteDatabaseClass, "create", "(Landroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;", vm.NullVal())
	if exc != nil || dbVal.Ref == nil {
		t.Fatalf("SQLiteDatabase.create failed: %v", v.FormatException(exc))
	}
	dbObj := dbVal.Ref
	_, _ = v.CallVirtual(dbObj, "execSQL", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("CREATE TABLE t(x INT)")))

	const txListenerCls = "Lcom/example/TestSQLiteListener;"
	v.RegisterHostClass(txListenerCls, "Ljava/lang/Object;", "Landroid/database/sqlite/SQLiteTransactionListener;")
	var mode string
	var rollbackCalls int
	var reentrantExc *vm.Object
	v.RegisterNative(txListenerCls, "onBegin", "()V", func(_ *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(txListenerCls, "onCommit", "()V", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		switch mode {
		case "reentrant_end":
			_, reentrantExc = v.CallVirtual(dbObj, "endTransaction", "()V")
		case "throw_commit":
			return vm.NullVal(), v.NewThrowable("Ljava/lang/RuntimeException;", "commit vetoed")
		case "close_in_commit":
			_, _ = v.CallVirtual(dbObj, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(txListenerCls, "onRollback", "()V", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		rollbackCalls++
		if mode == "throw_rollback" {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/RuntimeException;", "rollback boom")
		}
		return vm.NullVal(), nil
	})
	listener := v.NewObject(txListenerCls)

	// 3a: reentrant endTransaction inside onCommit throws IllegalStateException without panicking outer endTransaction
	mode = "reentrant_end"
	_, _ = v.CallVirtual(dbObj, "beginTransactionWithListener", "(Landroid/database/sqlite/SQLiteTransactionListener;)V", vm.RefVal(listener))
	_, _ = v.CallVirtual(dbObj, "setTransactionSuccessful", "()V")
	if _, exc := v.CallVirtual(dbObj, "endTransaction", "()V"); exc != nil {
		t.Fatalf("outer endTransaction failed on guarded reentrant call: %s", v.FormatException(exc))
	}
	if reentrantExc == nil || reentrantExc.Class.Descriptor != "Ljava/lang/IllegalStateException;" {
		t.Fatalf("expected IllegalStateException on reentrant endTransaction, got %v", v.FormatException(reentrantExc))
	}

	// 3b: onCommit throws -> transaction rolls back, onRollback is NOT called, exception propagates
	mode = "throw_commit"
	rollbackCalls = 0
	_, _ = v.CallVirtual(dbObj, "beginTransactionWithListener", "(Landroid/database/sqlite/SQLiteTransactionListener;)V", vm.RefVal(listener))
	_, _ = v.CallVirtual(dbObj, "execSQL", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("INSERT INTO t VALUES(99)")))
	_, _ = v.CallVirtual(dbObj, "setTransactionSuccessful", "()V")
	if _, exc := v.CallVirtual(dbObj, "endTransaction", "()V"); exc == nil || !strings.Contains(v.FormatException(exc), "commit vetoed") {
		t.Fatalf("expected onCommit exception to propagate, got %v", v.FormatException(exc))
	}
	if rollbackCalls != 0 {
		t.Fatalf("expected onRollback NOT to be called when onCommit throws, got %d calls", rollbackCalls)
	}

	// 3c: unmarked transaction -> onRollback throws -> exception is NOT swallowed
	mode = "throw_rollback"
	_, _ = v.CallVirtual(dbObj, "beginTransactionWithListener", "(Landroid/database/sqlite/SQLiteTransactionListener;)V", vm.RefVal(listener))
	if _, exc := v.CallVirtual(dbObj, "endTransaction", "()V"); exc == nil || !strings.Contains(v.FormatException(exc), "rollback boom") {
		t.Fatalf("expected onRollback exception to propagate, got %v", v.FormatException(exc))
	}

	// 3d: onCommit calls db.close() -> zero index-out-of-range panic
	mode = "close_in_commit"
	_, _ = v.CallVirtual(dbObj, "beginTransactionWithListener", "(Landroid/database/sqlite/SQLiteTransactionListener;)V", vm.RefVal(listener))
	_, _ = v.CallVirtual(dbObj, "setTransactionSuccessful", "()V")
	if _, exc := v.CallVirtual(dbObj, "endTransaction", "()V"); exc != nil {
		t.Fatalf("endTransaction with close() inside onCommit failed: %s", v.FormatException(exc))
	}

	// 4. H10 & M8: contextTheme must NOT pollute Application / unrelated Contexts with TopAct's theme
	const attrColor uint32 = 0x7f040001
	const appStyleID uint32 = 0x7f100001
	const dialogActStyleID uint32 = 0x7f100002
	e.ResTable = &dex.ResourceTable{
		ByID: map[uint32]dex.ResEntry{
			appStyleID: {
				ID:       appStyleID,
				TypeName: "style",
				Name:     "AppTheme",
				Array:    []dex.ResEntry{{ID: attrColor, DataType: 0x1c, Data: 0xff112233}},
			},
			dialogActStyleID: {
				ID:       dialogActStyleID,
				TypeName: "style",
				Name:     "DialogTheme",
				Array:    []dex.ResEntry{{ID: attrColor, DataType: 0x1c, Data: 0xffaabbcc}},
			},
		},
	}
	e.applicationTheme = appStyleID
	const dialogActCls = "Lcom/example/DialogAct;"
	v.RegisterHostClass(dialogActCls, "Landroid/app/Activity;")
	e.activityThemes = map[string]uint32{dialogActCls: dialogActStyleID}
	e.AppObj = v.NewObject("Landroid/app/Application;")
	e.TopAct = v.NewObject(dialogActCls)

	appTheme := e.contextTheme(e.AppObj)
	tvOut := v.NewObject("Landroid/util/TypedValue;")
	_, _ = v.CallVirtual(appTheme, "resolveAttribute", "(ILandroid/util/TypedValue;Z)Z", vm.IntVal(int32(attrColor)), vm.RefVal(tvOut), vm.BoolVal(true))
	if got := uint32(tvOut.GetField("data").Int()); got != 0xff112233 {
		t.Fatalf("Application theme polluted by TopAct: got 0x%08x, want 0xff112233", got)
	}
	actTheme := e.contextTheme(e.TopAct)
	_, _ = v.CallVirtual(actTheme, "resolveAttribute", "(ILandroid/util/TypedValue;Z)Z", vm.IntVal(int32(attrColor)), vm.RefVal(tvOut), vm.BoolVal(true))
	if got := uint32(tvOut.GetField("data").Int()); got != 0xffaabbcc {
		t.Fatalf("TopAct theme = 0x%08x, want 0xffaabbcc", got)
	}

	// 5. H8: <include> overrides layout_width, layout_height, layout_marginTop, layout_weight, visibility
	const childLayoutID uint32 = 0x7f0c0010
	e.ResTable.ByID[childLayoutID] = dex.ResEntry{ID: childLayoutID, TypeName: "layout", Name: "inc_child", StrVal: "res/layout/inc_child.xml"}
	e.inflating = make(map[string]bool)
	e.layoutXML = map[string]*dex.XMLNode{
		"res/layout/inc_child.xml": {
			Tag: "TextView",
			Attrs: map[string]dex.XMLAttr{
				"layout_width":  {Name: "layout_width", DataType: 0x10, Data: 0xfffffffe},  // WRAP_CONTENT (-2)
				"layout_height": {Name: "layout_height", DataType: 0x10, Data: 0xfffffffe}, // WRAP_CONTENT (-2)
				"text":          {Name: "text", DataType: 3, RawValue: "Included"},
			},
		},
	}
	parentXML := &dex.XMLNode{
		Tag: "LinearLayout",
		Attrs: map[string]dex.XMLAttr{
			"orientation":   {Name: "orientation", DataType: 0x10, Data: 1},
			"layout_width":  {Name: "layout_width", DataType: 0x10, Data: 0xffffffff},
			"layout_height": {Name: "layout_height", DataType: 0x10, Data: 0xffffffff},
		},
		Children: []*dex.XMLNode{
			{
				Tag: "include",
				Attrs: map[string]dex.XMLAttr{
					"layout":           {Name: "layout", DataType: 1, Data: childLayoutID},
					"layout_width":     {Name: "layout_width", DataType: 5, Data: 240 << 8}, // 240px (unit=0 px)
					"layout_height":    {Name: "layout_height", DataType: 5, Data: 64 << 8}, // 64px
					"layout_marginTop": {Name: "layout_marginTop", DataType: 5, Data: 18 << 8},
					"layout_weight":    {Name: "layout_weight", DataType: 4, Data: math.Float32bits(2.5)},
					"visibility":       {Name: "visibility", DataType: 0x10, Data: 1}, // INVISIBLE -> 4
				},
			},
		},
	}
	rootNode := e.buildViewFromXML(parentXML)
	if len(rootNode.Children) != 1 {
		t.Fatalf("expected 1 child from <include>, got %d", len(rootNode.Children))
	}
	incChild := rootNode.Children[0]
	incLP := incChild.Obj.GetField("_lp").Ref
	if incLP == nil || incLP.GetField("width").Int() != 240 || incLP.GetField("height").Int() != 64 || incLP.GetField("topMargin").Int() != 18 {
		t.Fatalf("<include> layout_* overrides ignored: lp=%v w=%d h=%d topMargin=%d",
			incLP, incLP.GetField("width").Int(), incLP.GetField("height").Int(), incLP.GetField("topMargin").Int())
	}
	if incChild.Visibility != 4 || math.Abs(incChild.Weight-2.5) > 1e-5 {
		t.Fatalf("<include> visibility=%d (want 4), weight=%v (want 2.5)", incChild.Visibility, incChild.Weight)
	}

	// 6. M6: ScrollView inflated with fillViewport="true" then setFillViewport(false) stops stretching short child
	svXML := &dex.XMLNode{
		Tag: "ScrollView",
		Attrs: map[string]dex.XMLAttr{
			"fillViewport":  {Name: "fillViewport", DataType: 0x12, Data: 1, RawValue: "true"},
			"layout_width":  {Name: "layout_width", DataType: 0x10, Data: 0xffffffff},
			"layout_height": {Name: "layout_height", DataType: 0x10, Data: 0xffffffff},
		},
		Children: []*dex.XMLNode{
			{
				Tag: "FrameLayout",
				Attrs: map[string]dex.XMLAttr{
					"layout_width":  {Name: "layout_width", DataType: 0x10, Data: 0xffffffff},
					"layout_height": {Name: "layout_height", DataType: 5, Data: 50 << 8}, // 50px
				},
			},
		},
	}
	svNode := e.buildViewFromXML(svXML)
	e.layoutVerticalScrollView(svNode, 400, 600, 0)
	if h1 := svNode.Children[0].Obj.GetField("_b").Int() - svNode.Children[0].Obj.GetField("_t").Int(); h1 != 600 {
		t.Fatalf("expected fillViewport=true child height 600, got %d", h1)
	}
	_, _ = v.CallVirtual(svNode.Obj, "setFillViewport", "(Z)V", vm.BoolVal(false))
	e.layoutVerticalScrollView(svNode, 400, 600, 0)
	if h2 := svNode.Children[0].Obj.GetField("_b").Int() - svNode.Children[0].Obj.GetField("_t").Int(); h2 != 50 {
		t.Fatalf("setFillViewport(false) failed to disable XML fillViewport=true: child height=%d, want 50", h2)
	}

	// 7. M5: RelativeLayout.onMeasure accumulates layout_below + runs Pass 2 on MATCH_PARENT child
	rl := v.NewObject("Landroid/widget/RelativeLayout;")
	chA := v.NewObject("Landroid/view/View;")
	_, _ = v.CallVirtual(chA, "setId", "(I)V", vm.IntVal(101))
	lpA := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
	lpA.SetField("width", vm.IntVal(100))
	lpA.SetField("height", vm.IntVal(50))

	chB := v.NewObject("Landroid/view/View;")
	_, _ = v.CallVirtual(chB, "setId", "(I)V", vm.IntVal(102))
	lpB := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
	lpB.SetField("width", vm.IntVal(120))
	lpB.SetField("height", vm.IntVal(80))
	_, _ = v.CallVirtual(lpB, "addRule", "(II)V", vm.IntVal(below), vm.IntVal(101))

	chMatch := v.NewObject("Landroid/widget/FrameLayout;")
	lpM := v.NewObject("Landroid/widget/RelativeLayout$LayoutParams;")
	lpM.SetField("width", vm.IntVal(-1))  // MATCH_PARENT
	lpM.SetField("height", vm.IntVal(-1)) // MATCH_PARENT

	_, _ = v.CallVirtual(rl, "addView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", vm.RefVal(chA), vm.RefVal(lpA))
	_, _ = v.CallVirtual(rl, "addView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", vm.RefVal(chB), vm.RefVal(lpB))
	_, _ = v.CallVirtual(rl, "addView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", vm.RefVal(chMatch), vm.RefVal(lpM))

	atMostW := int32(400) | measureAtMost
	atMostH := int32(600) | measureAtMost
	_, _ = v.CallVirtual(rl, "measure", "(II)V", vm.IntVal(atMostW), vm.IntVal(atMostH))
	rlH, _ := v.CallVirtual(rl, "getMeasuredHeight", "()I")
	mH, _ := v.CallVirtual(chMatch, "getMeasuredHeight", "()I")
	if rlH.Int() != 130 || mH.Int() != 130 {
		t.Fatalf("RelativeLayout below + MATCH_PARENT Pass 2: rlH=%d matchChildH=%d, want 130 / 130", rlH.Int(), mH.Int())
	}

	// 8. M9: ViewStub setInflatedId(NO_ID == -1) preserves inflated layout root ID
	const stubTargetLayout uint32 = 0x7f0c0022
	e.ResTable.ByID[stubTargetLayout] = dex.ResEntry{ID: stubTargetLayout, TypeName: "layout", Name: "stub_body", StrVal: "res/layout/stub_body.xml"}
	e.layoutXML["res/layout/stub_body.xml"] = &dex.XMLNode{
		Tag: "FrameLayout",
		Attrs: map[string]dex.XMLAttr{
			"id":            {Name: "id", DataType: 1, Data: 0x7f090abc},
			"layout_width":  {Name: "layout_width", DataType: 0x10, Data: 0xffffffff},
			"layout_height": {Name: "layout_height", DataType: 0x10, Data: 0xfffffffe},
		},
	}
	stubParent := v.NewObject("Landroid/widget/FrameLayout;")
	stub := v.NewObject("Landroid/view/ViewStub;")
	_, _ = v.CallVirtual(stub, "setLayoutResource", "(I)V", vm.IntVal(int32(stubTargetLayout)))
	_, _ = v.CallVirtual(stub, "setInflatedId", "(I)V", vm.IntVal(-1)) // View.NO_ID
	_, _ = v.CallVirtual(stubParent, "addView", "(Landroid/view/View;)V", vm.RefVal(stub))
	infView, exc := v.CallVirtual(stub, "inflate", "()Landroid/view/View;")
	if exc != nil || infView.Ref == nil {
		t.Fatalf("ViewStub.inflate failed: %v", v.FormatException(exc))
	}
	if gotID, _ := v.CallVirtual(infView.Ref, "getId", "()I"); uint32(gotID.Int()) != 0x7f090abc {
		t.Fatalf("ViewStub NO_ID clobbered inflated root id: got 0x%x, want 0x7f090abc", uint32(gotID.Int()))
	}

	// 9. M4: forceLayout() inside onMeasure prevents stamping measuredPass so repeat measure in same pass re-runs onMeasure
	const forceViewCls = "Lcom/example/ForceLayoutView;"
	v.RegisterHostClass(forceViewCls, "Landroid/view/View;")
	measureCalls := 0
	v.RegisterNative(forceViewCls, "onMeasure", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		measureCalls++
		_, _ = v.CallVirtual(self, "setMeasuredDimension", "(II)V", vm.IntVal(80), vm.IntVal(40))
		if measureCalls == 1 {
			_, _ = v.CallVirtual(self, "forceLayout", "()V")
		}
		return vm.NullVal(), nil
	})
	fv := v.NewObject(forceViewCls)
	e.LayoutBusy = true
	e.measurePass = 77
	_, _ = v.CallVirtual(fv, "measure", "(II)V", vm.IntVal(100|measureExactly), vm.IntVal(50|measureExactly))
	_, _ = v.CallVirtual(fv, "measure", "(II)V", vm.IntVal(100|measureExactly), vm.IntVal(50|measureExactly))
	_, _ = v.CallVirtual(fv, "measure", "(II)V", vm.IntVal(100|measureExactly), vm.IntVal(50|measureExactly))
	e.LayoutBusy = false
	if measureCalls != 2 {
		t.Fatalf("expected 2 onMeasure calls (first invalidated by forceLayout, third cached), got %d", measureCalls)
	}
}

func TestV0610R2BigDecimalMinInt32WrapAndInvokeAllShutdown(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	halfUp := v.GetStaticField("Ljava/math/RoundingMode;", "HALF_UP").Ref
	mc4 := v.NewObject("Ljava/math/MathContext;")
	_, _ = v.CallVirtual(mc4, "<init>", "(ILjava/math/RoundingMode;)V", vm.IntVal(4), vm.RefVal(halfUp))

	// R5.1: divideWithMathContext trailing-zero strip must NOT wrap int32(math.MinInt32) to math.MaxInt32.
	const bdCls = "Ljava/math/BigDecimal;"
	bdNum, exc1 := v.CallStatic(bdCls, "valueOf", "(JI)Ljava/math/BigDecimal;", vm.LongVal(10), vm.IntVal(math.MinInt32))
	bdDen, exc2 := v.CallStatic(bdCls, "valueOf", "(JI)Ljava/math/BigDecimal;", vm.LongVal(1), vm.IntVal(2))
	if exc1 != nil || exc2 != nil {
		t.Fatalf("BigDecimal.valueOf failed: %v / %v", v.FormatException(exc1), v.FormatException(exc2))
	}
	qVal, excQ := v.CallVirtual(bdNum.Ref, "divide", "(Ljava/math/BigDecimal;Ljava/math/MathContext;)Ljava/math/BigDecimal;", bdDen, vm.RefVal(mc4))
	if excQ != nil {
		t.Fatalf("BigDecimal MinInt32 divide failed: %s", v.FormatException(excQ))
	}
	qSc, _ := v.CallVirtual(qVal.Ref, "scale", "()I")
	if qSc.Int() != math.MinInt32 {
		t.Fatalf("BigDecimal MinInt32 divide wrapped scale to %d, want %d", qSc.Int(), math.MinInt32)
	}

	// R5.2: pow(int, MathContext) with prec == math.MaxInt32 must not overflow guardPrec into negative precision.
	mcMax := v.NewObject("Ljava/math/MathContext;")
	_, _ = v.CallVirtual(mcMax, "<init>", "(ILjava/math/RoundingMode;)V", vm.IntVal(math.MaxInt32), vm.RefVal(halfUp))
	bdTwo, _ := v.CallStatic(bdCls, "valueOf", "(J)Ljava/math/BigDecimal;", vm.LongVal(2))
	powRes, excP := v.CallVirtual(bdTwo.Ref, "pow", "(ILjava/math/MathContext;)Ljava/math/BigDecimal;", vm.IntVal(3), vm.RefVal(mcMax))
	if excP != nil {
		t.Fatalf("BigDecimal.pow(3, MaxInt32) failed: %s", v.FormatException(excP))
	}
	if sVal, _ := v.CallVirtual(powRes.Ref, "toPlainString", "()Ljava/lang/String;"); v.GoString(sVal.Ref) != "8" {
		t.Fatalf("BigDecimal.pow(3, MaxInt32) = %q, want \"8\"", v.GoString(sVal.Ref))
	}

	// Polish: invokeAll on a shut-down ExecutorService must reject with RejectedExecutionException.
	poolVal, _ := v.CallStatic("Ljava/util/concurrent/Executors;", "newSingleThreadExecutor", "()Ljava/util/concurrent/ExecutorService;")
	_, _ = v.CallVirtual(poolVal.Ref, "shutdown", "()V")
	emptyList := e.NewJavaList(nil)
	if _, excIA := v.CallVirtual(poolVal.Ref, "invokeAll", "(Ljava/util/Collection;)Ljava/util/List;", vm.RefVal(emptyList)); excIA == nil || excIA.Class.Descriptor != "Ljava/util/concurrent/RejectedExecutionException;" {
		t.Fatalf("expected RejectedExecutionException for invokeAll after shutdown, got %v", v.FormatException(excIA))
	}
}
