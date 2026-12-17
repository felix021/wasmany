package rt

import (
	"bytes"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func newTestAndroidEnv(t *testing.T) (*vm.VM, *Env) {
	t.Helper()
	v := vm.New()
	vfs := NewVFS("")
	vfs.EnsurePackageDirs("com.example.test")
	env := NewEnv(v, vfs)
	t.Cleanup(func() { v.Close() })
	return v, env
}

func TestCoreJDKAndAndroidPrimitives(t *testing.T) {
	v, _ := newTestAndroidEnv(t)

	// 1. java.net.IDN.toASCII
	res, exc := v.CallStatic("Ljava/net/IDN;", "toASCII", "(Ljava/lang/String;)Ljava/lang/String;", vm.RefVal(v.NewString("example.com")))
	if exc != nil || v.GoString(res.Ref) != "example.com" {
		t.Fatalf("IDN.toASCII failed: res=%q exc=%v", v.GoString(res.Ref), exc)
	}

	// 2. java.util.LinkedHashMap must extend java.util.HashMap
	lhm := v.NewObject("Ljava/util/LinkedHashMap;")
	_, _ = v.CallVirtual(lhm, "<init>", "()V")
	hmCls := v.ResolveClass("Ljava/util/HashMap;")
	if !v.IsAssignableFrom(lhm.Class, hmCls) {
		t.Fatalf("LinkedHashMap must be assignable to HashMap")
	}

	// 3. java.net.CookieManager / CookieStore / HttpCookie
	cm := v.NewObject("Ljava/net/CookieManager;")
	_, _ = v.CallVirtual(cm, "<init>", "()V")
	storeVal, exc := v.CallVirtual(cm, "getCookieStore", "()Ljava/net/CookieStore;")
	if exc != nil || storeVal.Ref == nil {
		t.Fatalf("CookieManager.getCookieStore failed: exc=%v", exc)
	}
	cookie := v.NewObject("Ljava/net/HttpCookie;")
	_, _ = v.CallVirtual(cookie, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", vm.RefVal(v.NewString("sid")), vm.RefVal(v.NewString("abc123")))
	_, _ = v.CallVirtual(storeVal.Ref, "add", "(Ljava/net/URI;Ljava/net/HttpCookie;)V", vm.NullVal(), vm.RefVal(cookie))
	listVal, exc := v.CallVirtual(storeVal.Ref, "getCookies", "()Ljava/util/List;")
	if exc != nil || listVal.Ref == nil {
		t.Fatalf("CookieStore.getCookies failed: exc=%v", exc)
	}
	szVal, _ := v.CallVirtual(listVal.Ref, "size", "()I")
	if szVal.Int() != 1 {
		t.Fatalf("expected 1 cookie in CookieStore, got %d", szVal.Int())
	}

	// 4. java.nio.file.Files: getOwner & unix:ino match Linux root inodes
	sysPathVal, exc := v.CallStatic("Ljava/nio/file/Paths;", "get", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/nio/file/Path;", vm.RefVal(v.NewString("/sys")), vm.NullVal())
	if exc != nil || sysPathVal.Ref == nil {
		t.Fatalf("Paths.get(/sys) failed: %v", exc)
	}
	ownerVal, exc := v.CallStatic("Ljava/nio/file/Files;", "getOwner", "(Ljava/nio/file/Path;[Ljava/nio/file/LinkOption;)Ljava/nio/file/attribute/UserPrincipal;", sysPathVal, vm.NullVal())
	if exc != nil || ownerVal.Ref == nil {
		t.Fatalf("Files.getOwner(/sys) failed: %v", exc)
	}
	ownerName, _ := v.CallVirtual(ownerVal.Ref, "getName", "()Ljava/lang/String;")
	if v.GoString(ownerName.Ref) != "root" {
		t.Fatalf("Files.getOwner(/sys) = %q, want root", v.GoString(ownerName.Ref))
	}
	inoVal, exc := v.CallStatic("Ljava/nio/file/Files;", "getAttribute", "(Ljava/nio/file/Path;Ljava/lang/String;[Ljava/nio/file/LinkOption;)Ljava/lang/Object;", sysPathVal, vm.RefVal(v.NewString("unix:ino")), vm.NullVal())
	if exc != nil || inoVal.Ref == nil || inoVal.Ref.GetField("value").Long() != 1 {
		t.Fatalf("Files.getAttribute(/sys, unix:ino) = %v, want 1", inoVal.Ref)
	}
	fkVal, exc := v.CallStatic("Ljava/nio/file/Files;", "getAttribute", "(Ljava/nio/file/Path;Ljava/lang/String;[Ljava/nio/file/LinkOption;)Ljava/lang/Object;", sysPathVal, vm.RefVal(v.NewString("fileKey")), vm.NullVal())
	if exc != nil || v.GoString(fkVal.Ref) != "(dev=14,ino=1)" {
		t.Fatalf("Files.getAttribute(/sys, fileKey) = %q (exc=%v), want (dev=14,ino=1)", v.GoString(fkVal.Ref), exc)
	}

	// 5. android.hardware.fingerprint.FingerprintManager
	fp := v.NewObject("Landroid/hardware/fingerprint/FingerprintManager;")
	hwDet, exc := v.CallVirtual(fp, "isHardwareDetected", "()Z")
	if exc != nil || !hwDet.Bool() {
		t.Fatalf("FingerprintManager.isHardwareDetected = %v (exc=%v)", hwDet.Bool(), exc)
	}

	// 6. java.util.concurrent.PriorityBlockingQueue
	pbq := v.NewObject("Ljava/util/concurrent/PriorityBlockingQueue;")
	_, _ = v.CallVirtual(pbq, "<init>", "()V")
	_, exc = v.CallVirtual(pbq, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("item1")))
	if exc != nil {
		t.Fatalf("PriorityBlockingQueue.add failed: %v", exc)
	}
	polled, exc := v.CallVirtual(pbq, "poll", "()Ljava/lang/Object;")
	if exc != nil || v.GoString(polled.Ref) != "item1" {
		t.Fatalf("PriorityBlockingQueue.poll = %q (exc=%v)", v.GoString(polled.Ref), exc)
	}
}

func TestFileOutputStreamFromRandomAccessFileFD(t *testing.T) {
	v, env := newTestAndroidEnv(t)

	targetPath := "/data/user/0/com.example.test/cache/download.bin"
	fObj := v.NewObject("Ljava/io/File;")
	_, exc := v.CallVirtual(fObj, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(targetPath)))
	if exc != nil {
		t.Fatalf("File.<init> exc=%v", exc)
	}

	// Standard resumable download pattern:
	//   raf = new RandomAccessFile(file, "rw");
	//   bos = new BufferedOutputStream(new FileOutputStream(raf.getFD()));
	raf := v.NewObject("Ljava/io/RandomAccessFile;")
	_, exc = v.CallVirtual(raf, "<init>", "(Ljava/io/File;Ljava/lang/String;)V", vm.RefVal(fObj), vm.RefVal(v.NewString("rw")))
	if exc != nil {
		t.Fatalf("RandomAccessFile.<init> exc=%v", exc)
	}
	fdVal, exc := v.CallVirtual(raf, "getFD", "()Ljava/io/FileDescriptor;")
	if exc != nil || fdVal.Ref == nil {
		t.Fatalf("RandomAccessFile.getFD exc=%v", exc)
	}
	fos := v.NewObject("Ljava/io/FileOutputStream;")
	_, exc = v.CallVirtual(fos, "<init>", "(Ljava/io/FileDescriptor;)V", fdVal)
	if exc != nil {
		t.Fatalf("FileOutputStream.<init>(FileDescriptor) exc=%v", exc)
	}
	bos := v.NewObject("Ljava/io/BufferedOutputStream;")
	_, exc = v.CallVirtual(bos, "<init>", "(Ljava/io/OutputStream;)V", vm.RefVal(fos))
	if exc != nil {
		t.Fatalf("BufferedOutputStream.<init> exc=%v", exc)
	}

	// Write chunk 1 at offset 0
	chunk1 := []byte("HELLO-WORLD-0000")
	_, exc = v.CallVirtual(bos, "write", "([BII)V", vm.RefVal(v.NewByteArray(chunk1)), vm.IntVal(0), vm.IntVal(int32(len(chunk1))))
	if exc != nil {
		t.Fatalf("bos.write chunk1 exc=%v", exc)
	}
	// Seek back to offset 12 via RandomAccessFile and overwrite tail via BufferedOutputStream
	_, exc = v.CallVirtual(raf, "seek", "(J)V", vm.LongVal(12))
	if exc != nil {
		t.Fatalf("raf.seek exc=%v", exc)
	}
	chunk2 := []byte("2026-OK!")
	_, exc = v.CallVirtual(bos, "write", "([B)V", vm.RefVal(v.NewByteArray(chunk2)))
	if exc != nil {
		t.Fatalf("bos.write chunk2 exc=%v", exc)
	}
	_, exc = v.CallVirtual(bos, "flush", "()V")
	if exc != nil {
		t.Fatalf("bos.flush exc=%v", exc)
	}
	_, exc = v.CallVirtual(fdVal.Ref, "sync", "()V")
	if exc != nil {
		t.Fatalf("fd.sync exc=%v", exc)
	}
	_, exc = v.CallVirtual(bos, "close", "()V")
	if exc != nil {
		t.Fatalf("bos.close exc=%v", exc)
	}
	_, exc = v.CallVirtual(raf, "close", "()V")
	if exc != nil {
		t.Fatalf("raf.close exc=%v", exc)
	}

	got, ok := env.VFS.ReadFile(targetPath)
	want := []byte("HELLO-WORLD-2026-OK!")
	if !ok || !bytes.Equal(got, want) {
		t.Fatalf("VFS file = %q (ok=%v), want %q", got, ok, want)
	}
	lenVal, exc := v.CallVirtual(fObj, "length", "()J")
	if exc != nil || lenVal.Long() != int64(len(want)) {
		t.Fatalf("File.length() = %d (exc=%v), want %d", lenVal.Long(), exc, len(want))
	}
}

func TestByteBufferAbsoluteAndDictionary(t *testing.T) {
	v, _ := newTestAndroidEnv(t)

	// ByteBuffer absolute putInt(II), putLong(IJ), getInt(I), getLong(I)
	bbVal, exc := v.CallStatic("Ljava/nio/ByteBuffer;", "allocate", "(I)Ljava/nio/ByteBuffer;", vm.IntVal(32))
	if exc != nil || bbVal.Ref == nil {
		t.Fatalf("ByteBuffer.allocate exc=%v", exc)
	}
	bb := bbVal.Ref
	_, exc = v.CallVirtual(bb, "putInt", "(II)Ljava/nio/ByteBuffer;", vm.IntVal(4), vm.IntVal(0x12345678))
	if exc != nil {
		t.Fatalf("ByteBuffer.putInt(II) exc=%v", exc)
	}
	_, exc = v.CallVirtual(bb, "putLong", "(IJ)Ljava/nio/ByteBuffer;", vm.IntVal(8), vm.LongVal(0x0102030405060708))
	if exc != nil {
		t.Fatalf("ByteBuffer.putLong(IJ) exc=%v", exc)
	}
	posVal, _ := v.CallVirtual(bb, "position", "()I")
	if posVal.Int() != 0 {
		t.Fatalf("absolute put modified position to %d, want 0", posVal.Int())
	}
	gotInt, exc := v.CallVirtual(bb, "getInt", "(I)I", vm.IntVal(4))
	if exc != nil || gotInt.Int() != 0x12345678 {
		t.Fatalf("ByteBuffer.getInt(4) = 0x%x (exc=%v), want 0x12345678", uint32(gotInt.Int()), exc)
	}
	gotLong, exc := v.CallVirtual(bb, "getLong", "(I)J", vm.IntVal(8))
	if exc != nil || gotLong.Long() != 0x0102030405060708 {
		t.Fatalf("ByteBuffer.getLong(8) = 0x%x (exc=%v), want 0x0102030405060708", uint64(gotLong.Long()), exc)
	}

	// java.util.Hashtable extends java.util.Dictionary and supports Dictionary.put/get
	ht := v.NewObject("Ljava/util/Hashtable;")
	_, _ = v.CallVirtual(ht, "<init>", "()V")
	dictCls := v.ResolveClass("Ljava/util/Dictionary;")
	if !v.IsAssignableFrom(ht.Class, dictCls) {
		t.Fatalf("Hashtable must be assignable to Dictionary")
	}
	dictPut := v.LookupVirtual(dictCls, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;")
	if dictPut == nil {
		t.Fatalf("Dictionary.put method not found")
	}
	prev, exc := v.ExecMethod(dictPut, ht, []vm.Val{vm.RefVal(v.NewString("k1")), vm.RefVal(v.NewString("v1"))})
	if exc != nil || prev.Ref != nil {
		t.Fatalf("Dictionary.put first call prev=%v exc=%v", prev.Ref, exc)
	}
	prev2, exc := v.ExecMethod(dictPut, ht, []vm.Val{vm.RefVal(v.NewString("k1")), vm.RefVal(v.NewString("v2"))})
	if exc != nil || v.GoString(prev2.Ref) != "v1" {
		t.Fatalf("Dictionary.put second call prev=%q exc=%v, want v1", v.GoString(prev2.Ref), exc)
	}
	gotVal, exc := v.CallVirtual(ht, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("k1")))
	if exc != nil || v.GoString(gotVal.Ref) != "v2" {
		t.Fatalf("Hashtable.get(k1) = %q (exc=%v), want v2", v.GoString(gotVal.Ref), exc)
	}
}
