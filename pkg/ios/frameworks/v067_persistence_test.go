package frameworks

import (
	"archive/zip"
	"bytes"
	"path"
	"sync"
	"sync/atomic"
	"testing"

	"encoding/binary"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func writeGuestCString(m *mem.Memory, s string) uint64 {
	ptr := m.Calloc(1, uint64(len(s)+1))
	m.WriteBytes(ptr, []byte(s))
	return ptr
}

func TestV067KeychainReloadAfterDeferredRestore(t *testing.T) {
	// Boot #1: write an item into Security Keychain and snapshot VFS files.
	vfs1 := NewVFS("")
	m1 := mem.New()
	rt1 := objc.New(m1)
	rt1.CPU = arm64.New(m1, nil)
	env1 := NewEnv(rt1, vfs1)

	addDict := env1.MakeNSDictionary(map[string]uint64{
		"class":  rt1.MakeNSString("genp"),
		"svce":   rt1.MakeNSString("com.example.devices"),
		"acct":   rt1.MakeNSString("device-01"),
		"labl":   rt1.MakeNSString("Primary Device"),
		"v_Data": env1.MakeNSData([]byte(`{"id":"dev-01","host":"192.0.2.10"}`)),
	})
	rt1.CPU.X[0] = addDict
	rt1.CPU.X[1] = 0
	rt1.SymbolHandlers["_SecItemAdd"](rt1)
	if rt1.CPU.X[0] != 0 {
		t.Fatalf("Boot #1 SecItemAdd failed: %d", int32(rt1.CPU.X[0]))
	}
	snap := vfs1.SnapshotFiles()

	// Boot #2: construct Env BEFORE restoring VFS snapshot (matching Wasm session boot order),
	// then restore files into VFS and invoke ReloadKeychain().
	vfs2 := NewVFS("")
	m2 := mem.New()
	rt2 := objc.New(m2)
	rt2.CPU = arm64.New(m2, nil)
	env2 := NewEnv(rt2, vfs2)

	for p, data := range snap {
		vfs2.WriteFileSilent(p, data)
	}
	if env2.ReloadKeychain == nil {
		t.Fatal("env2.ReloadKeychain is nil")
	}
	env2.ReloadKeychain()

	queryDict := env2.MakeNSDictionary(map[string]uint64{
		"class": rt2.MakeNSString("genp"),
		"svce":  rt2.MakeNSString("com.example.devices"),
		"acct":  rt2.MakeNSString("device-01"),
	})
	outPtr := m2.Calloc(1, 8)
	rt2.CPU.X[0] = queryDict
	rt2.CPU.X[1] = outPtr
	rt2.SymbolHandlers["_SecItemCopyMatching"](rt2)
	if rt2.CPU.X[0] != 0 {
		t.Fatalf("Boot #2 SecItemCopyMatching failed after ReloadKeychain: %d", int32(rt2.CPU.X[0]))
	}
	got := string(env2.ReadNSData(m2.Read64(outPtr)))
	if got != `{"id":"dev-01","host":"192.0.2.10"}` {
		t.Fatalf("Boot #2 restored Keychain payload = %q", got)
	}
}

func TestV067FlushOpenFilesAndLazyIPAMount(t *testing.T) {
	xmlPlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.example.lazy</string>
<key>CFBundleExecutable</key><string>LazyApp</string>
</dict></plist>`
	bigAsset := bytes.Repeat([]byte("A1B2C3D4"), 40*1024) // 320 KiB > 256 KiB

	var ipa bytes.Buffer
	zw := zip.NewWriter(&ipa)
	w1, _ := zw.Create("Payload/LazyApp.app/Info.plist")
	_, _ = w1.Write([]byte(xmlPlist))
	w2, _ := zw.Create("Payload/LazyApp.app/LazyApp")
	_, _ = w2.Write([]byte{0xcf, 0xfa, 0xed, 0xfe})
	w3, _ := zw.Create("Payload/LazyApp.app/Assets.car")
	_, _ = w3.Write(bigAsset)
	_ = zw.Close()

	vfs := NewVFS("")
	if _, execName, err := vfs.MountIPA(ipa.Bytes()); err != nil || execName != "LazyApp" {
		t.Fatalf("MountIPA failed: exec=%q err=%v", execName, err)
	}
	assetPath := path.Join(vfs.BundleDir, "Assets.car")
	if _, eager := vfs.Files[assetPath]; eager {
		t.Fatalf("expected >256 KiB Assets.car to mount lazily, found eager entry in vfs.Files")
	}
	// StatSize must report exact size without decompressing into vfs.Files!
	sz, ok := vfs.StatSize(assetPath)
	if !ok || sz != int64(len(bigAsset)) {
		t.Fatalf("StatSize(%q) = (%d, %v), want (%d, true)", assetPath, sz, ok, len(bigAsset))
	}
	if _, eager := vfs.Files[assetPath]; eager {
		t.Fatalf("StatSize unexpectedly materialized lazy file %q", assetPath)
	}

	exists, isDir := vfs.Exists(assetPath)
	if !exists || isDir {
		t.Fatalf("Exists(%q) = (%v, %v), want (true, false)", assetPath, exists, isDir)
	}
	readBack, ok := vfs.ReadFile(assetPath)
	if !ok || !bytes.Equal(readBack, bigAsset) {
		t.Fatalf("lazy ReadFile(%q) ok=%v len=%d want=%d", assetPath, ok, len(readBack), len(bigAsset))
	}

	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	env := NewEnv(rt, vfs)

	targetPath := path.Join(vfs.HomeDir, "Documents", "devices_state.json")
	cPath := writeGuestCString(m, targetPath)
	cMode := writeGuestCString(m, "wb")
	rt.CPU.X[0] = cPath
	rt.CPU.X[1] = cMode
	rt.SymbolHandlers["_fopen"](rt)
	fp := rt.CPU.X[0]
	if fp == 0 {
		t.Fatal("_fopen returned NULL")
	}
	payload := []byte(`{"devices":[{"name":"edge-node"}]}`)
	bufPtr := m.Calloc(1, uint64(len(payload)))
	m.WriteBytes(bufPtr, payload)
	rt.CPU.X[0] = bufPtr
	rt.CPU.X[1] = 1
	rt.CPU.X[2] = uint64(len(payload))
	rt.CPU.X[3] = fp
	rt.SymbolHandlers["_fwrite"](rt)

	env.FlushOpenFiles()
	saved, ok := vfs.ReadFile(targetPath)
	if !ok || !bytes.Equal(saved, payload) {
		t.Fatalf("FlushOpenFiles persisted %q (ok=%v), want %q", string(saved), ok, string(payload))
	}
}

func TestV068B5LazyVFSRenameAndCopySingleAndDirectoryBothModes(t *testing.T) {
	lazyPayload1 := bytes.Repeat([]byte("LAZYFILE_ONE_123"), 20*1024) // 320 KiB
	lazyPayload2 := bytes.Repeat([]byte("LAZYFILE_TWO_456"), 20*1024) // 320 KiB

	for _, useHostRoot := range []bool{false, true} {
		name := "wasm"
		root := ""
		if useHostRoot {
			name = "hostroot"
			root = t.TempDir()
		}
		t.Run(name, func(t *testing.T) {
			v := NewVFS(root)
			srcSingle := path.Join(v.HomeDir, "Documents", "single.bin")
			copiedSingle := path.Join(v.HomeDir, "Documents", "single_copy.bin")
			movedSingle := path.Join(v.HomeDir, "Documents", "single_moved.bin")

			srcDir := path.Join(v.HomeDir, "Documents", "pack")
			v.MkdirAllSilent(path.Join(srcDir, "sub"))
			if v.lazyFiles == nil {
				v.lazyFiles = make(map[string]func() ([]byte, error))
			}
			if v.lazySizes == nil {
				v.lazySizes = make(map[string]int)
			}
			cSingle := v.clean(srcSingle)
			cNested := v.clean(path.Join(srcDir, "sub", "nested.bin"))
			v.lazyFiles[cSingle] = func() ([]byte, error) {
				return append([]byte(nil), lazyPayload1...), nil
			}
			v.lazySizes[cSingle] = len(lazyPayload1)
			v.lazyFiles[cNested] = func() ([]byte, error) {
				return append([]byte(nil), lazyPayload2...), nil
			}
			v.lazySizes[cNested] = len(lazyPayload2)

			if err := v.copyItem(srcSingle, copiedSingle); err != nil {
				t.Fatalf("copyItem single lazy failed: %v", err)
			}
			if got, ok := v.ReadFile(copiedSingle); !ok || !bytes.Equal(got, lazyPayload1) {
				t.Fatalf("copied single lazy mismatch: ok=%v len=%d", ok, len(got))
			}

			if err := v.moveItem(srcSingle, movedSingle); err != nil {
				t.Fatalf("moveItem single lazy failed: %v", err)
			}
			if ex, _ := v.Exists(srcSingle); ex {
				t.Fatal("moved source lazy file still exists")
			}
			if got, ok := v.ReadFile(movedSingle); !ok || !bytes.Equal(got, lazyPayload1) {
				t.Fatalf("moved single lazy mismatch: ok=%v len=%d", ok, len(got))
			}

			copiedDir := path.Join(v.HomeDir, "Documents", "pack_copy")
			if err := v.copyItem(srcDir, copiedDir); err != nil {
				t.Fatalf("copyItem lazy directory failed: %v", err)
			}
			if got, ok := v.ReadFile(path.Join(copiedDir, "sub", "nested.bin")); !ok || !bytes.Equal(got, lazyPayload2) {
				t.Fatalf("copied directory lazy descendant mismatch: ok=%v len=%d", ok, len(got))
			}

			movedDir := path.Join(v.HomeDir, "Documents", "pack_moved")
			if err := v.moveItem(srcDir, movedDir); err != nil {
				t.Fatalf("moveItem lazy directory failed: %v", err)
			}
			if ex, _ := v.Exists(path.Join(srcDir, "sub", "nested.bin")); ex {
				t.Fatal("source directory lazy descendant still exists after Rename")
			}
			if got, ok := v.ReadFile(path.Join(movedDir, "sub", "nested.bin")); !ok || !bytes.Equal(got, lazyPayload2) {
				t.Fatalf("moved directory lazy descendant mismatch: ok=%v len=%d", ok, len(got))
			}
		})
	}
}

func TestV068B6ConcurrentFwriteAndFlushOpenFilesRaceFree(t *testing.T) {
	vfs := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	env := NewEnv(rt, vfs)

	target := path.Join(vfs.HomeDir, "Documents", "race_stdio.bin")
	rt.CPU.X[0] = writeGuestCString(m, target)
	rt.CPU.X[1] = writeGuestCString(m, "wb")
	rt.SymbolHandlers["_fopen"](rt)
	fp := rt.CPU.X[0]
	if fp == 0 {
		t.Fatal("_fopen returned NULL")
	}

	chunk := bytes.Repeat([]byte("Z"), 64)
	chunkPtr := m.Calloc(1, uint64(len(chunk)))
	m.WriteBytes(chunkPtr, chunk)

	var stop atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			env.FlushOpenFiles()
		}
	}()

	const writes = 120
	for i := 0; i < writes; i++ {
		rt.CPU.X[0] = chunkPtr
		rt.CPU.X[1] = 1
		rt.CPU.X[2] = uint64(len(chunk))
		rt.CPU.X[3] = fp
		rt.SymbolHandlers["_fwrite"](rt)
	}
	stop.Store(true)
	wg.Wait()
	rt.CPU.X[0] = fp
	rt.SymbolHandlers["_fclose"](rt)

	finalBytes, ok := vfs.ReadFile(target)
	if !ok || len(finalBytes) != writes*len(chunk) {
		t.Fatalf("B6 race test persisted len=%d (ok=%v), want %d", len(finalBytes), ok, writes*len(chunk))
	}
}

func TestV068H12CxaGuardAcquireReleaseAbortStateMachine(t *testing.T) {
	vfs := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, vfs)

	// Guest worker: int worker(struct { uint64 guard, outRet, acqTramp; } *ctx)
	// Calls ___cxa_guard_acquire(ctx->guard) and writes (ret + 100) into *ctx->outRet so we know when it completed.
	insns := []uint32{
		0xA9BE7BFD, // stp x29, x30, [sp, #-32]!
		0xF9000BE0, // str x0, [sp, #16]
		0xF9400809, // ldr x9, [x0, #16] (acqTramp)
		0xF9400000, // ldr x0, [x0, #0]  (guardPtr)
		0xD63F0120, // blr x9
		0xF9400BE2, // ldr x2, [sp, #16]
		0xF9400442, // ldr x2, [x2, #8]  (outRetPtr)
		0x91019000, // add x0, x0, #100
		0xF9000040, // str x0, [x2, #0]
		0xD2800000, // movz x0, #0
		0xA8C27BFD, // ldp x29, x30, [sp], #32
		0xD65F03C0, // ret
	}
	code := make([]byte, 4096)
	for i, w := range insns {
		binary.LittleEndian.PutUint32(code[i*4:], w)
	}
	m.Map(uint64(0x1_0000_0000), code, "code")
	img := &macho.Image{
		Sections: map[string]macho.Section{},
		ImportByID: map[uint32]*macho.ImportSym{
			1: {Name: "___cxa_guard_acquire", LibName: "libc++abi.dylib"},
		},
	}
	if err := rt.AttachImage(img); err != nil {
		t.Fatalf("AttachImage: %v", err)
	}
	rt.CPU.DisableCpp = true

	guardPtr := m.Calloc(1, 8)
	// 1. Main thread acquires guard -> returns 1 and sets in-progress byte at guardPtr+1.
	rt.CPU.X[0] = guardPtr
	rt.SymbolHandlers["___cxa_guard_acquire"](rt)
	if rt.CPU.X[0] != 1 || m.Read8(guardPtr+1) != 1 {
		t.Fatalf("initial ___cxa_guard_acquire = %d (byte1=%d), want 1 (byte1=1)", rt.CPU.X[0], m.Read8(guardPtr+1))
	}

	// 2. Abort clears guard so a retry acquires cleanly.
	rt.CPU.X[0] = guardPtr
	rt.SymbolHandlers["___cxa_guard_abort"](rt)
	if m.Read8(guardPtr) != 0 || m.Read8(guardPtr+1) != 0 {
		t.Fatal("___cxa_guard_abort did not clear guard bytes")
	}

	// 3. Main thread re-acquires guard (in-progress), then a cooperative pthread contends on the SAME guard!
	rt.CPU.X[0] = guardPtr
	rt.SymbolHandlers["___cxa_guard_acquire"](rt)
	if rt.CPU.X[0] != 1 {
		t.Fatalf("re-acquire after abort = %d, want 1", rt.CPU.X[0])
	}

	outRetPtr := m.Calloc(1, 8)
	ctxPtr := m.Calloc(3, 8)
	m.Write64(ctxPtr+0, guardPtr)
	m.Write64(ctxPtr+8, outRetPtr)
	m.Write64(ctxPtr+16, uint64(mem.ImportBase+1*4))
	tidPtr := m.Calloc(1, 8)
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3] = tidPtr, 0, uint64(0x1_0000_0000), ctxPtr
	rt.SymbolHandlers["_pthread_create"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("_pthread_create = %d", rt.CPU.X[0])
	}

	// While main still holds guard in-progress, pumping threads MUST park the worker (outRet stays 0 — zero double-init!).
	env.PumpThreads(4)
	if got := m.Read64(outRetPtr); got != 0 {
		t.Fatalf("H12 failed: contending pthread progressed while guard was in-progress (outRet=%d)", got)
	}

	// Release guard on main thread -> wakes parked contender, which sees byte0==1 and returns 0 (stored as 0+100 = 100)!
	rt.CPU.X[0] = guardPtr
	rt.SymbolHandlers["___cxa_guard_release"](rt)
	env.PumpThreads(4)
	if got := m.Read64(outRetPtr); got != 100 {
		t.Fatalf("H12 failed: woken contender returned %d (expected 100 => acquire=0)", got)
	}
}

func TestV068H13WKWebViewEvaluateJSRoutingErrorAndUserAgentMatch(t *testing.T) {
	vfs := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	env := NewEnv(rt, vfs)

	var lastViewID, lastRev, lastReq uint64
	var lastScript string
	env.OnEvaluateJS = func(script string, viewID, revision, reqID uint64) {
		lastScript = script
		lastViewID = viewID
		lastRev = revision
		lastReq = reqID
	}

	makeBlock := func(fn func(val, errObj uint64)) uint64 {
		blk := m.Calloc(1, 32)
		m.Write64(blk+0, rt.GlobalBlockClass.Addr)
		imp := rt.HostFunction(func(rt *objc.Runtime) {
			fn(rt.CPU.X[1], rt.CPU.X[2])
			rt.CPU.X[0] = 0
		})
		m.Write64(blk+16, imp)
		return blk
	}
	if err := rt.AttachImage(&macho.Image{
		Sections:   map[string]macho.Section{},
		ImportByID: map[uint32]*macho.ImportSym{},
	}); err != nil {
		t.Fatalf("AttachImage: %v", err)
	}

	wv := rt.CallObjC(rt.CallObjC(rt.Classes["WKWebView"].Addr, "alloc"), "init")
	_ = rt.CallObjC(wv, "loadHTMLString:baseURL:", rt.MakeNSString("<html><body>hi</body></html>"), 0)

	// 1. Multi-statement script containing "navigator.userAgent" must NOT be short-circuited!
	var gotVal, gotErr uint64
	cb1 := makeBlock(func(val, errObj uint64) {
		gotVal = val
		gotErr = errObj
	})
	_ = rt.CallObjC(wv, "evaluateJavaScript:completionHandler:",
		rt.MakeNSString("window.__probe = navigator.userAgent.length; window.__probe"), cb1)
	if lastReq == 0 || lastViewID != wv || lastRev == 0 {
		t.Fatalf("H13 failed: expected real (viewID=%d, rev>0, reqID>0), got (%d, %d, %d)", wv, lastViewID, lastRev, lastReq)
	}
	if lastScript == "" {
		t.Fatal("OnEvaluateJS did not receive multi-statement navigator.userAgent script")
	}

	// Deliver a JS evaluation error and confirm NSError* is passed to completionHandler.
	if !env.CompleteWebEvaluation(lastViewID, lastRev, lastReq, "null", "ReferenceError: missingSym is not defined") {
		t.Fatal("CompleteWebEvaluation returned false")
	}
	env.TickTimers()
	if gotVal != 0 || gotErr == 0 {
		t.Fatalf("H13 failed: JS error should pass (nil, NSError*), got (val=0x%x, err=0x%x)", gotVal, gotErr)
	}

	// 2. Navigation cancels stale pending evaluateJavaScript requests with NSError!
	var navCancelledErr uint64
	cb2 := makeBlock(func(_ uint64, errObj uint64) {
		navCancelledErr = errObj
	})
	_ = rt.CallObjC(wv, "evaluateJavaScript:completionHandler:", rt.MakeNSString("1 + 1"), cb2)
	prevRev := lastRev
	_ = rt.CallObjC(wv, "loadHTMLString:baseURL:", rt.MakeNSString("<html><body>page2</body></html>"), 0)
	env.TickTimers()
	if navCancelledErr == 0 {
		t.Fatal("H13 failed: new navigation did not cancel pending evaluateJavaScript with NSError")
	}
	if eView := env.getView(wv); eView.WebRevision <= prevRev {
		t.Fatalf("expected WebRevision to increment on navigation (was %d, now %d)", prevRev, eView.WebRevision)
	}
}

func TestV068H14KeychainLabelUpdateEmptyServiceFilterAndAgrpPersistence(t *testing.T) {
	vfs1 := NewVFS("")
	m1 := mem.New()
	rt1 := objc.New(m1)
	rt1.CPU = arm64.New(m1, nil)
	env1 := NewEnv(rt1, vfs1)

	// 1. Insert default-service item ("default::") and verify query with explicit empty svce:"" does NOT match "default"!
	rt1.CPU.X[0] = env1.MakeNSDictionary(map[string]uint64{
		"class":  rt1.MakeNSString("genp"),
		"v_Data": env1.MakeNSData([]byte("default-svc-secret")),
	})
	rt1.CPU.X[1] = 0
	rt1.SymbolHandlers["_SecItemAdd"](rt1)
	if rt1.CPU.X[0] != 0 {
		t.Fatalf("SecItemAdd default service failed: %d", int32(rt1.CPU.X[0]))
	}

	outPtr := m1.Calloc(1, 8)
	rt1.CPU.X[0] = env1.MakeNSDictionary(map[string]uint64{
		"class":  rt1.MakeNSString("genp"),
		"svce":   rt1.MakeNSString(""),
		"r_Data": rt1.AllocHostObj("NSNumber", float64(1)),
	})
	rt1.CPU.X[1] = outPtr
	rt1.SymbolHandlers["_SecItemCopyMatching"](rt1)
	if int32(rt1.CPU.X[0]) != -25300 { // errSecItemNotFound
		t.Fatalf("H14 failed: query {svce:\"\"} matched default service item (status=%d, want -25300)", int32(rt1.CPU.X[0]))
	}

	// 2. Add item with agrp + labl, re-add with different labl, then update labl + v_Data via SecItemUpdate:
	// verify mutable labl never creates duplicate keys and agrp survives restart!
	rt1.CPU.X[0] = env1.MakeNSDictionary(map[string]uint64{
		"class":  rt1.MakeNSString("genp"),
		"agrp":   rt1.MakeNSString("team.shared.group"),
		"svce":   rt1.MakeNSString("auth"),
		"acct":   rt1.MakeNSString("token"),
		"labl":   rt1.MakeNSString("Old Label"),
		"v_Data": env1.MakeNSData([]byte("v1-token")),
	})
	rt1.CPU.X[1] = 0
	rt1.SymbolHandlers["_SecItemAdd"](rt1)
	if rt1.CPU.X[0] != 0 {
		t.Fatalf("SecItemAdd agrp item failed: %d", int32(rt1.CPU.X[0]))
	}

	// Re-adding same (cls, agrp, svce, acct) with a different labl must replace in-place (zero stale duplicate entries for "Old Label")!
	rt1.CPU.X[0] = env1.MakeNSDictionary(map[string]uint64{
		"class":  rt1.MakeNSString("genp"),
		"agrp":   rt1.MakeNSString("team.shared.group"),
		"svce":   rt1.MakeNSString("auth"),
		"acct":   rt1.MakeNSString("token"),
		"labl":   rt1.MakeNSString("Intermediate Label"),
		"v_Data": env1.MakeNSData([]byte("v1b-token")),
	})
	rt1.CPU.X[1] = 0
	rt1.SymbolHandlers["_SecItemAdd"](rt1)
	if rt1.CPU.X[0] != 0 {
		t.Fatalf("SecItemAdd same primary key failed: %d", int32(rt1.CPU.X[0]))
	}
	rt1.CPU.X[0] = env1.MakeNSDictionary(map[string]uint64{
		"class": rt1.MakeNSString("genp"),
		"agrp":  rt1.MakeNSString("team.shared.group"),
		"svce":  rt1.MakeNSString("auth"),
		"acct":  rt1.MakeNSString("token"),
		"labl":  rt1.MakeNSString("Old Label"),
	})
	rt1.CPU.X[1] = outPtr
	rt1.SymbolHandlers["_SecItemCopyMatching"](rt1)
	if int32(rt1.CPU.X[0]) != -25300 {
		t.Fatalf("H14 failed: stale duplicate entry with Old Label remained in Keychain (status=%d)", int32(rt1.CPU.X[0]))
	}

	// SecItemUpdate mutating labl and v_Data
	rt1.CPU.X[0] = env1.MakeNSDictionary(map[string]uint64{
		"class": rt1.MakeNSString("genp"),
		"agrp":  rt1.MakeNSString("team.shared.group"),
		"svce":  rt1.MakeNSString("auth"),
		"acct":  rt1.MakeNSString("token"),
	})
	rt1.CPU.X[1] = env1.MakeNSDictionary(map[string]uint64{
		"labl":   rt1.MakeNSString("Updated Label"),
		"v_Data": env1.MakeNSData([]byte("v2-fresh-token")),
	})
	rt1.SymbolHandlers["_SecItemUpdate"](rt1)
	if rt1.CPU.X[0] != 0 {
		t.Fatalf("SecItemUpdate failed: %d", int32(rt1.CPU.X[0]))
	}

	// Snapshot & reboot into fresh Env, then query specifically by agrp!
	snap := vfs1.SnapshotFiles()
	vfs2 := NewVFS("")
	for p, b := range snap {
		vfs2.WriteFileSilent(p, b)
	}
	m2 := mem.New()
	rt2 := objc.New(m2)
	rt2.CPU = arm64.New(m2, nil)
	env2 := NewEnv(rt2, vfs2)
	env2.ReloadKeychain()

	out2 := m2.Calloc(1, 8)
	rt2.CPU.X[0] = env2.MakeNSDictionary(map[string]uint64{
		"class":  rt2.MakeNSString("genp"),
		"agrp":   rt2.MakeNSString("team.shared.group"),
		"svce":   rt2.MakeNSString("auth"),
		"acct":   rt2.MakeNSString("token"),
		"r_Data": rt2.AllocHostObj("NSNumber", float64(1)),
	})
	rt2.CPU.X[1] = out2
	rt2.SymbolHandlers["_SecItemCopyMatching"](rt2)
	if rt2.CPU.X[0] != 0 {
		t.Fatalf("H14 failed: agrp lost across restart (SecItemCopyMatching=%d)", int32(rt2.CPU.X[0]))
	}
	if got := string(env2.ReadNSData(m2.Read64(out2))); got != "v2-fresh-token" {
		t.Fatalf("H14 failed: restored secret = %q, want \"v2-fresh-token\"", got)
	}
}

func TestV068H16SwiftABIBoxSizeGenericMetadataAndErrorWitness(t *testing.T) {
	vfs := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	_ = NewEnv(rt, vfs)

	// 1. _swift_allocBox with >112B VWT payload (512 bytes, 32-byte alignment) must not overflow into next heap chunk.
	vwt := m.Calloc(1, 128)
	m.Write64(vwt+0x40, 512) // size = 512
	m.Write64(vwt+0x48, 512) // stride = 512
	m.Write32(vwt+0x50, 31)  // alignMask = 31 (32-byte alignment)
	rawMeta := m.Calloc(1, 64)
	meta := rawMeta + 16
	m.Write64(meta-8, vwt)

	rt.CPU.X[0] = meta
	rt.SymbolHandlers["_swift_allocBox"](rt)
	box := rt.CPU.X[0]
	proj := rt.CPU.X[1]
	canary := m.Calloc(1, 32)
	m.Write64(canary, 0xcafebabe12345678)

	if proj == 0 || proj&31 != 0 {
		t.Fatalf("_swift_allocBox payload pointer 0x%x not 32-byte aligned", proj)
	}
	// Write all 512 bytes into projected box payload and verify canary is untouched!
	m.WriteBytes(proj, bytes.Repeat([]byte{0xee}, 512))
	if got := m.Read64(canary); got != 0xcafebabe12345678 {
		t.Fatalf("H16 failed: _swift_allocBox 512B write corrupted adjacent heap canary (0x%x)", got)
	}
	rt.CPU.X[0] = box
	rt.SymbolHandlers["_swift_projectBox"](rt)
	if rt.CPU.X[0] != proj {
		t.Fatalf("_swift_projectBox = 0x%x, want 0x%x", rt.CPU.X[0], proj)
	}

	// 2. _swift_allocateGenericClassMetadata must include -8 VWT prefix and write Description at +64 (0x40), not +80.
	desc := m.Calloc(1, 64)
	rt.CPU.X[0] = desc
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = 0
	rt.SymbolHandlers["_swift_allocateGenericClassMetadata"](rt)
	clsMeta := rt.CPU.X[0]
	if m.Read64(clsMeta-8) == 0 {
		t.Fatal("H16 failed: _swift_allocateGenericClassMetadata missing VWT at *(meta - 8)")
	}
	if m.Read64(clsMeta+64) != desc {
		t.Fatalf("H16 failed: ClassMetadata.Description at +64 = 0x%x, want 0x%x", m.Read64(clsMeta+64), desc)
	}
	if m.Read64(clsMeta+80) != 0 {
		t.Fatalf("H16 failed: vtable/generic slot at +80 was clobbered: 0x%x", m.Read64(clsMeta+80))
	}

	// 3. _swift_getGenericMetadata memoizes by (descriptor, args...) without colliding distinct generic args.
	m.Write32(desc+0, 0x80|16) // generic Class descriptor
	m.Write16(desc+52, 1)      // NumParams = 1 at +52
	argsA := m.Calloc(1, 16)
	argsB := m.Calloc(1, 16)
	m.Write64(argsA, 0x100004000)
	m.Write64(argsB, 0x100008000)
	rt.CPU.X[0] = 0
	rt.CPU.X[1] = argsA
	rt.CPU.X[2] = desc
	rt.SymbolHandlers["_swift_getGenericMetadata"](rt)
	g1 := rt.CPU.X[0]

	rt.CPU.X[0] = 0
	rt.CPU.X[1] = argsA
	rt.CPU.X[2] = desc
	rt.SymbolHandlers["_swift_getGenericMetadata"](rt)
	g2 := rt.CPU.X[0]
	if g1 == 0 || g1 != g2 {
		t.Fatalf("H16 failed: _swift_getGenericMetadata not memoized (0x%x vs 0x%x)", g1, g2)
	}

	rt.CPU.X[0] = 0
	rt.CPU.X[1] = argsB
	rt.CPU.X[2] = desc
	rt.SymbolHandlers["_swift_getGenericMetadata"](rt)
	g3 := rt.CPU.X[0]
	if g3 == 0 || g3 == g1 {
		t.Fatalf("H16 failed: _swift_getGenericMetadata collided distinct type args (0x%x vs 0x%x)", g3, g1)
	}

	// Verify Keychain DataSymbols exports exist for all Security.framework attributes.
	for _, sym := range []string{
		"_kSecAttrAccessGroup", "_kSecAttrLabel", "_kSecAttrServer", "_kSecAttrGeneric",
		"_kSecClassInternetPassword", "_kSecReturnAttributes", "_kSecMatchLimit", "_kSecMatchLimitAll", "_kSecMatchLimitOne",
	} {
		if rt.DataSymbols[sym] == 0 {
			t.Fatalf("H14 failed: missing Security.framework DataSymbol %s", sym)
		}
	}

	// 4. _swift_getErrorValue writes valid non-zero witness table of function pointers at outTriple+16.
	errTriple := m.Calloc(1, 32)
	rt.CPU.X[0] = rt.MakeNSString("err")
	rt.CPU.X[1] = m.Calloc(1, 16)
	rt.CPU.X[2] = errTriple
	rt.SymbolHandlers["_swift_getErrorValue"](rt)
	wt := m.Read64(errTriple + 16)
	wtMeta := m.Read64(errTriple + 8)
	if wt == 0 || wt == wtMeta || m.Read64(wt) == 0 {
		t.Fatalf("H16 failed: _swift_getErrorValue witness table invalid: wt=0x%x meta=0x%x slot0=0x%x", wt, wtMeta, m.Read64(wt))
	}
}
