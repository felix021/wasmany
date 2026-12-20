package frameworks

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestSwiftMainExecutorUsesDispatchAndThreadContext(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	rt.SymbolHandlers[swiftMainExecutor](rt)
	identity := rt.CPU.X[0]
	check := func(wantMain bool) {
		t.Helper()
		for _, fn := range []string{swiftCurrentExecutor, "_swift_task_isCurrentExecutorWithFlags"} {
			rt.CPU.X[0], rt.CPU.X[1] = identity, 0
			rt.SymbolHandlers[fn](rt)
			if (rt.CPU.X[0] != 0) != wantMain {
				t.Fatalf("%s main = %v, want %v", fn, rt.CPU.X[0] != 0, wantMain)
			}
		}
		rt.SymbolHandlers["_pthread_main_np"](rt)
		thread := rt.Classes["NSThread"].Addr
		gotPthread := rt.CPU.X[0] != 0
		gotThread := rt.CallObjC(thread, "isMainThread") != 0
		gotCurrent := rt.CallObjC(rt.CallObjC(thread, "currentThread"), "isMainThread") != 0
		if gotPthread != wantMain || gotThread != wantMain || gotCurrent != wantMain {
			t.Fatalf("inconsistent thread context, pthread=%t class=%t instance=%t, want %t", gotPthread, gotThread, gotCurrent, wantMain)
		}
	}
	check(true)
	rt.CPU.X[0], rt.CPU.X[1] = identity, 1
	rt.SymbolHandlers[swiftCurrentExecutor](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatal("an unrelated executor implementation passed as MainActor")
	}
	rt.CPU.X[0], rt.CPU.X[1] = identity+16, 0
	rt.SymbolHandlers[swiftCurrentExecutor](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatal("an unrelated executor identity passed as MainActor")
	}
	rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{Fn: func() {
		check(false)
		rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{Fn: func() { check(true) }})
		rt.DrainQueues(1)
		check(false)
	}})
	rt.DrainQueues(1)
	check(true)
	rt.CPU.ThreadID = 0x2001
	check(false)
}

func TestBundleResourceURLUsesMountedDirectory(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	p := e.VFS.BundleDir + "/Nested data #1.bundle"
	child := p + "/Support file.txt"
	e.VFS.WriteFile(child, []byte("packaged"))
	const bundleClass = "NSBundle"
	bundle := rt.CallObjC(rt.Classes[bundleClass].Addr, "bundleWithPath:", rt.MakeNSString(p))
	resource := rt.CallObjC(bundle, "resourceURL")
	if got := rt.GoString(rt.CallObjC(resource, "path")); got != p {
		t.Fatalf("resource URL path = %q, want %q", got, p)
	}
	if got := e.urlString(resource); got == "" || got == "file://"+p {
		t.Fatal("Bundle resource URL did not percent encode spaces and the hash")
	}
	manager := rt.CallObjC(rt.Classes["NSFileManager"].Addr, "defaultManager")
	if rt.CallObjC(manager, "fileExistsAtPath:", rt.MakeNSString(child)) == 0 {
		t.Fatal("existing mounted Bundle resource was hidden")
	}
}

func TestSDKSwiftExecutor(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_SWIFT_EXECUTOR_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_SWIFT_EXECUTOR_IPA to the IPA built by mobile/tests/swift-executor/ios/build.sh")
	}
	ipa, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, ipa, nil)
	s := e.ExportUI()
	if node, _ := findTaskNode(s.Root, "UILabel", "Swift executor passed"); node == nil {
		t.Fatal("the SDK sample did not pass its resource URL and main/background checks")
	}
}
