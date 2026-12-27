package frameworks

import (
	"encoding/binary"
	"fmt"
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestWindowSceneClassHierarchyAndFallbackConnectedScene(t *testing.T) {
	e, window, _, _ := layoutScene()
	rt := e.RT
	e.App = rt.AllocHostObj("UIApplication", nil)

	if e.windowScene != 0 {
		t.Fatalf("expected initial e.windowScene == 0, got 0x%x", e.windowScene)
	}
	scenes := rt.CallObjC(e.App, "connectedScenes")
	if cnt := rt.CallObjC(scenes, "count"); cnt != 1 {
		t.Fatalf("connectedScenes.count = %d, want 1", cnt)
	}
	ws := rt.CallObjC(scenes, "anyObject")
	if ws == 0 {
		t.Fatal("expected non-nil UIWindowScene in connectedScenes")
	}
	if !rt.IsKindOfClass(ws, rt.Classes["UIWindowScene"]) || !rt.IsKindOfClass(ws, rt.Classes["UIScene"]) {
		t.Fatal("UIWindowScene must inherit from UIScene")
	}
	if got := rt.CallObjC(ws, "keyWindow"); got != window {
		t.Fatalf("UIWindowScene.keyWindow = 0x%x, want 0x%x", got, window)
	}
	wins := e.ReadNSArray(rt.CallObjC(ws, "windows"))
	if len(wins) != 1 || wins[0] != window {
		t.Fatalf("UIWindowScene.windows = %v, want [0x%x]", wins, window)
	}
	if got := rt.CallObjC(window, "windowScene"); got != ws {
		t.Fatalf("UIWindow.windowScene = 0x%x, want 0x%x", got, ws)
	}
	if got := rt.CallObjC(window, "isKeyWindow"); got != 1 {
		t.Fatalf("UIWindow.isKeyWindow = %d, want 1", got)
	}
}

func TestConcurrentIOSClipboardLeafLock(t *testing.T) {
	e, _, _, _ := layoutScene()
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		id := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				e.SetClipboard(fmt.Sprintf("ios-clip-%d-%d", id, i))
			}
		}()
	}
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = e.GetClipboard()
			}
		}()
	}
	wg.Wait()

	pb := e.RT.CallObjC(e.RT.Classes["UIPasteboard"].Addr, "generalPasteboard")
	e.RT.CallObjC(pb, "setString:", e.RT.MakeNSString("ssh-ed25519 AAAAC3NzaTestKey"))
	if got := e.GetClipboard(); got != "ssh-ed25519 AAAAC3NzaTestKey" {
		t.Fatalf("GetClipboard() = %q", got)
	}
	ns := e.RT.CallObjC(pb, "string")
	if got := e.RT.GoString(ns); got != "ssh-ed25519 AAAAC3NzaTestKey" {
		t.Fatalf("UIPasteboard.string = %q", got)
	}
}

func TestCooperativeWorkerToWorkerPthreadJoinAndExit(t *testing.T) {
	m := mem.New()
	code := make([]byte, 4096)
	childInsns := []uint32{
		0xaa0003f0, // MOV X16, X0
		0xd2800f60, // MOVZ X0, #0x7b
		0xd61f0200, // BR X16 -> _pthread_exit(0x7b)
	}
	joinerInsns := []uint32{
		0xa9be7bfd, // STP X29, X30, [SP, #-32]!
		0xf9000bf3, // STR X19, [SP, #16]
		0xaa0003f3, // MOV X19, X0
		0xf9400260, // LDR X0, [X19, #0]
		0xf9400a61, // LDR X1, [X19, #16]
		0xf9400670, // LDR X16, [X19, #8]
		0xd63f0200, // BLR X16 -> _pthread_join(childTID, &joinedRet)
		0xf9000e60, // STR X0, [X19, #24]
		0xf9400bf3, // LDR X19, [SP, #16]
		0xa8c27bfd, // LDP X29, X30, [SP], #32
		0xd2800000, // MOVZ X0, #0
		0xd65f03c0, // RET
	}
	for i, op := range childInsns {
		binary.LittleEndian.PutUint32(code[i*4:], op)
	}
	for i, op := range joinerInsns {
		binary.LittleEndian.PutUint32(code[256+i*4:], op)
	}
	m.Map(mem.ImageBase, code, "image")
	childFn := uint64(mem.ImageBase)
	joinerFn := uint64(mem.ImageBase + 256)

	rt := objc.New(m)
	e := NewEnv(rt, NewVFS(""))

	img := &macho.Image{
		Sections:   map[string]macho.Section{},
		ImportByID: map[uint32]*macho.ImportSym{},
	}
	for i, name := range []string{"_pthread_join", "_pthread_exit"} {
		sym := &macho.ImportSym{Name: name, ID: uint32(i)}
		img.Imports = append(img.Imports, sym)
		img.ImportByID[uint32(i)] = sym
	}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	joinStubPC := uint64(mem.ImportBase + 0*4)
	exitStubPC := uint64(mem.ImportBase + 1*4)

	tidSlot := m.Calloc(2, 8)
	ctrl := m.Calloc(8, 8)
	retSlot := ctrl + 32
	errSlot := ctrl + 24
	m.Write64(errSlot, 0xdeadbeef)

	rt.CPU.X[0] = tidSlot
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = joinerFn
	rt.CPU.X[3] = ctrl
	rt.SymbolHandlers["_pthread_create"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("pthread_create(joiner) = %d", rt.CPU.X[0])
	}
	joinerTID := m.Read64(tidSlot)

	rt.CPU.X[0] = tidSlot + 8
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = childFn
	rt.CPU.X[3] = exitStubPC
	rt.SymbolHandlers["_pthread_create"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("pthread_create(child) = %d", rt.CPU.X[0])
	}
	childTID := m.Read64(tidSlot + 8)

	m.Write64(ctrl+0, childTID)
	m.Write64(ctrl+8, joinStubPC)
	m.Write64(ctrl+16, retSlot)

	for i := 0; i < 8; i++ {
		e.PumpThreads(2)
	}

	rt.CPU.X[0] = joinerTID
	rt.CPU.X[1] = 0
	rt.SymbolHandlers["_pthread_join"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("main pthread_join(joiner) = %d", rt.CPU.X[0])
	}
	if gotErr := m.Read64(errSlot); gotErr != 0 {
		t.Fatalf("worker pthread_join returned %d, want 0", gotErr)
	}
	if gotRet := m.Read64(retSlot); gotRet != 0x7b {
		t.Fatalf("worker pthread_join harvested 0x%x, want 0x7b", gotRet)
	}

	spawn := func(fn, arg uint64) uint64 {
		t.Helper()
		rt.CPU.X[0] = tidSlot
		rt.CPU.X[1] = 0
		rt.CPU.X[2] = fn
		rt.CPU.X[3] = arg
		rt.SymbolHandlers["_pthread_create"](rt)
		if rt.CPU.X[0] != 0 {
			t.Fatalf("pthread_create = %d", rt.CPU.X[0])
		}
		return m.Read64(tidSlot)
	}
	originalJoin := rt.SymbolHandlers["_pthread_join"]
	joinMain := func(tid uint64) uint64 {
		rt.CPU.X[0] = tid
		rt.CPU.X[1] = 0
		originalJoin(rt)
		return rt.CPU.X[0]
	}

	t.Run("nested join preserves actual child steps", func(t *testing.T) {
		defer func() { rt.RegisterSymbol("_pthread_join", originalJoin) }()
		child := spawn(childFn, exitStubPC)
		parent := spawn(joinStubPC, child)
		var nestedSteps uint64
		var nestedResult uint64
		calls := 0
		rt.RegisterSymbol("_pthread_join", v0614WrapJoin(originalJoin, func(run func()) {
			calls++
			depth := rt.CPU.CallDepth
			rt.CPU.CallDepth = 1
			before := rt.CPU.Steps
			run()
			nestedSteps = rt.CPU.Steps - before
			nestedResult = rt.CPU.X[0]
			rt.CPU.CallDepth = depth
		}))
		if result := joinMain(parent); result != 0 {
			t.Fatalf("main join = %d", result)
		}
		if calls != 1 || nestedResult != 0 {
			t.Fatalf("nested join calls=%d result=%d", calls, nestedResult)
		}
		if nestedSteps == 0 || nestedSteps >= 4_000_000 {
			t.Fatalf("nested join charged %d steps, want actual child execution", nestedSteps)
		}
	})

	t.Run("mutual join remains parked", func(t *testing.T) {
		defer func() { rt.RegisterSymbol("_pthread_join", originalJoin) }()
		first := spawn(joinStubPC, 0)
		second := spawn(joinStubPC, first)
		calls := 0
		rt.RegisterSymbol("_pthread_join", v0614WrapJoin(originalJoin, func(run func()) {
			calls++
			if rt.CPU.X[0] == 0 {
				rt.CPU.X[0] = second
			}
			run()
		}))
		if result := joinMain(first); result != 11 {
			t.Fatalf("mutual join = %d, want EDEADLK", result)
		}
		if calls != 2 {
			t.Fatalf("mutual join ran %d times, want one attempt per worker", calls)
		}
		before := rt.CPU.Steps
		if result := joinMain(second); result != 11 {
			t.Fatalf("second mutual join = %d, want EDEADLK", result)
		}
		if calls != 2 || rt.CPU.Steps != before {
			t.Fatalf("joining a parked worker retried it without a wakeup: calls=%d steps=%d", calls, rt.CPU.Steps-before)
		}
	})
}

func v0614WrapJoin[T any](join func(T), around func(func())) func(T) {
	return func(runtime T) {
		around(func() { join(runtime) })
	}
}
