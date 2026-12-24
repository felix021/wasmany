package rt

import (
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestV067PrimitiveArrayInvariantsAndJavaTime(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	// 1. JVM specification: primitive arrays (byte[], int[]) are NOT assignable to Object[],
	// while reference arrays (String[]) ARE assignable to Object[], and both implement Serializable/Cloneable.
	objArr := v.ResolveClass("[Ljava/lang/Object;")
	if v.IsAssignableFrom(v.ResolveClass("[B"), objArr) {
		t.Fatal("byte[] must not be assignable to Object[]")
	}
	if v.IsAssignableFrom(v.ResolveClass("[I"), objArr) {
		t.Fatal("int[] must not be assignable to Object[]")
	}
	if !v.IsAssignableFrom(v.ResolveClass("[Ljava/lang/String;"), objArr) {
		t.Fatal("String[] must be assignable to Object[]")
	}
	if !v.IsAssignableFrom(v.ResolveClass("[B"), v.ResolveClass("Ljava/io/Serializable;")) {
		t.Fatal("byte[] must implement Serializable")
	}

	// 2. java.time.LocalDateTime + DateTimeFormatter.ofPattern + Duration
	ldt, exc := v.CallStatic("Ljava/time/LocalDateTime;", "of", "(IIIIII)Ljava/time/LocalDateTime;",
		vm.IntVal(2026), vm.IntVal(12), vm.IntVal(24), vm.IntVal(9), vm.IntVal(15), vm.IntVal(30))
	if exc != nil || ldt.Ref == nil {
		t.Fatalf("LocalDateTime.of failed: %s", v.FormatException(exc))
	}
	fmtObj, exc := v.CallStatic("Ljava/time/format/DateTimeFormatter;", "ofPattern",
		"(Ljava/lang/String;)Ljava/time/format/DateTimeFormatter;", vm.RefVal(v.NewString("yyyy-MM-dd HH:mm:ss")))
	if exc != nil || fmtObj.Ref == nil {
		t.Fatalf("DateTimeFormatter.ofPattern failed: %s", v.FormatException(exc))
	}
	formatted, exc := v.CallVirtual(ldt.Ref, "format", "(Ljava/time/format/DateTimeFormatter;)Ljava/lang/String;", fmtObj)
	if exc != nil || v.GoString(formatted.Ref) != "2026-12-24 09:15:30" {
		t.Fatalf("LocalDateTime.format = %q, exc=%s", v.GoString(formatted.Ref), v.FormatException(exc))
	}
	dur, exc := v.CallStatic("Ljava/time/Duration;", "ofSeconds", "(J)Ljava/time/Duration;", vm.LongVal(95))
	if exc != nil || dur.Ref == nil {
		t.Fatalf("Duration.ofSeconds failed: %s", v.FormatException(exc))
	}
	ms, exc := v.CallVirtual(dur.Ref, "toMillis", "()J")
	if exc != nil || ms.Long() != 95000 {
		t.Fatalf("Duration.toMillis = %d, want 95000", ms.Long())
	}

	// 3. ReentrantReadWriteLock, ConcurrentHashMap.newKeySet, ArraySet, LongSparseArray, Context.databaseList
	rwl := v.NewObject("Ljava/util/concurrent/locks/ReentrantReadWriteLock;")
	_, _ = v.CallVirtual(rwl, "<init>", "()V")
	if !v.IsAssignableFrom(rwl.Class, v.ResolveClass("Ljava/util/concurrent/locks/ReadWriteLock;")) {
		t.Fatal("ReentrantReadWriteLock must implement ReadWriteLock")
	}
	rl, exc := v.CallVirtual(rwl, "readLock", "()Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;")
	if exc != nil || rl.Ref == nil || !v.IsAssignableFrom(rl.Ref.Class, v.ResolveClass("Ljava/util/concurrent/locks/Lock;")) {
		t.Fatalf("ReentrantReadWriteLock.readLock invalid: %v exc=%s", rl, v.FormatException(exc))
	}
	_, _ = v.CallVirtual(rl.Ref, "lock", "()V")
	_, _ = v.CallVirtual(rl.Ref, "unlock", "()V")

	ks, exc := v.CallStatic("Ljava/util/concurrent/ConcurrentHashMap;", "newKeySet", "()Ljava/util/concurrent/ConcurrentHashMap$KeySetView;")
	if exc != nil || ks.Ref == nil {
		t.Fatalf("ConcurrentHashMap.newKeySet failed: %s", v.FormatException(exc))
	}
	_, _ = v.CallVirtual(ks.Ref, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("k1")))
	sz, _ := v.CallVirtual(ks.Ref, "size", "()I")
	if sz.Int() != 1 {
		t.Fatalf("KeySetView.size = %d, want 1", sz.Int())
	}

	aset := v.NewObject("Landroid/util/ArraySet;")
	_, _ = v.CallVirtual(aset, "<init>", "()V")
	_, _ = v.CallVirtual(aset, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("alpha")))
	_, _ = v.CallVirtual(aset, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("alpha")))
	_, _ = v.CallVirtual(aset, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("beta")))
	asz, _ := v.CallVirtual(aset, "size", "()I")
	v1, _ := v.CallVirtual(aset, "valueAt", "(I)Ljava/lang/Object;", vm.IntVal(1))
	if asz.Int() != 2 || v.GoString(v1.Ref) != "beta" {
		t.Fatalf("ArraySet size=%d valueAt(1)=%q", asz.Int(), v.GoString(v1.Ref))
	}

	lsa := v.NewObject("Landroid/util/LongSparseArray;")
	_, _ = v.CallVirtual(lsa, "<init>", "()V")
	_, _ = v.CallVirtual(lsa, "put", "(JLjava/lang/Object;)V", vm.LongVal(1001), vm.RefVal(v.NewString("row-1")))
	lval, _ := v.CallVirtual(lsa, "get", "(J)Ljava/lang/Object;", vm.LongVal(1001))
	if v.GoString(lval.Ref) != "row-1" {
		t.Fatalf("LongSparseArray.get(1001) = %q", v.GoString(lval.Ref))
	}

	_ = e.VFS.WriteFile(e.VFS.DataDir+"/databases/cache.db", []byte("sqlite"))
	_ = e.VFS.WriteFile(e.VFS.DataDir+"/databases/cache.db-wal", []byte("wal"))
	ctx := e.AppObj
	if ctx == nil {
		ctx = v.NewObject("Landroid/app/Application;")
	}
	dbs, exc := v.CallVirtual(ctx, "databaseList", "()[Ljava/lang/String;")
	if exc != nil || dbs.Ref == nil || dbs.Ref.Len() != 1 || v.GoString(dbs.Ref.Refs()[0]) != "cache.db" {
		t.Fatalf("Context.databaseList unexpected: ref=%v exc=%s", dbs.Ref, v.FormatException(exc))
	}

	// 4. Thread-safe sun.misc.Unsafe field offset registration & access across goroutines
	unsafeObj := v.GetStaticField("Lsun/misc/Unsafe;", "theUnsafe").Ref
	if unsafeObj == nil {
		t.Fatal("Unsafe.theUnsafe is nil")
	}
	pairCls := v.ResolveClass("Landroid/util/Pair;")
	pairClsObj := v.ClassObject(pairCls)
	firstFld, exc := v.CallVirtual(pairClsObj, "getField", "(Ljava/lang/String;)Ljava/lang/reflect/Field;", vm.RefVal(v.NewString("first")))
	if exc != nil || firstFld.Ref == nil {
		// Pair fields are dynamic on host class; register a synthetic Field handle to test Unsafe concurrency.
		firstFld = vm.RefVal(v.NewObjectWithData("Ljava/lang/reflect/Field;", &vm.Field{Class: pairCls, Name: "first", Type: "Ljava/lang/Object;"}))
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			pObj := v.NewObject("Landroid/util/Pair;")
			offVal, _ := v.CallVirtual(unsafeObj, "objectFieldOffset", "(Ljava/lang/reflect/Field;)J", firstFld)
			valStr := v.NewString("ok")
			_, _ = v.CallVirtual(unsafeObj, "putObject", "(Ljava/lang/Object;JLjava/lang/Object;)V", vm.RefVal(pObj), offVal, vm.RefVal(valStr))
			gotVal, _ := v.CallVirtual(unsafeObj, "getObject", "(Ljava/lang/Object;J)Ljava/lang/Object;", vm.RefVal(pObj), offVal)
			if gotVal.Ref != valStr {
				t.Errorf("goroutine %d Unsafe.getObject mismatch", id)
			}
		}(g)
	}
	wg.Wait()
}
