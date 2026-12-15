package rt

import (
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
