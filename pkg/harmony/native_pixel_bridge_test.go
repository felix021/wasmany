package harmony

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCompiledNativePixelBridge(t *testing.T) {
	path := os.Getenv("WASMANY_NATIVE_PIXEL_BRIDGE_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_PIXEL_BRIDGE_HAP to test the SDK guest")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", "../../mobile/tests/nativepixelbridge/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build PixelMap bridge HAP: %v %s", err, out)
		}
		path = filepath.Join(dir, "native-pixel-bridge.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	start := func() (*Runtime, UIExport) {
		t.Helper()
		rt, err := NewRuntime(hap, "native-pixel-bridge.hap")
		if err != nil {
			t.Fatal(err)
		}
		ui := rt.ExportUI()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.State["shared"] != "204" || ui.State["arkPixel"] != "204" || ui.State["width"] != "4" {
			t.Fatalf("PixelMap bridge startup = %s %s %v", ui.RenderMode, ui.Diagnostic, ui.State)
		}
		return rt, ui
	}
	rt, ui := start()
	producer, consumer := rt.native["libpixel_producer.so"], rt.native["libpixel_consumer.so"]
	base := uint64(len(producer.image.data) + len(consumer.image.data))
	if producer.window.bytes != 48 || consumer.window.bytes != 0 || rt.nativeBytes != base+48 ||
		len(rt.pixelBridge.objects) != 2 || len(consumer.window.storage) != 1 {
		t.Fatal("cross-module conversion copied or leaked the backing")
	}
	for _, object := range rt.pixelBridge.objects {
		if object.storage.allPixelMapLocks != 0 || object.storage.pixelMapAddr != 0 {
			t.Fatal("the final unaccess retained a native mapping")
		}
	}
	for _, storage := range consumer.window.storage {
		if storage.pixelMapAddr != 0 || storage.pixelMapLocks != 0 || storage.mapAddr != 0 {
			t.Fatal("consumer mapping survived the final unaccess")
		}
	}

	so := rt.Files["libs/arm64-v8a/libpixel_consumer.so"]
	for _, tc := range []struct{ old, replacement, diagnostic string }{
		{"libpixelmap_ndk.z.so", "libm.so" + strings.Repeat("\x00", len("libpixelmap_ndk.z.so")-len("libm.so")), "requires " + nativeLegacyPixelMapLibrary},
		{"OH_PixelMap_GetIsEditable", "OH_PixelMap_GetIsReadable", "unavailable " + nativeLegacyPixelMapLibrary},
	} {
		changed := bytes.ReplaceAll(so, []byte(tc.old), []byte(tc.replacement))
		if bytes.Equal(changed, so) {
			t.Fatalf("SDK guest is missing %s", tc.old)
		}
		if _, err := linkNative(changed, maxNativeBytes); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Fatalf("%s diagnostic: %v", tc.old, err)
		}
	}
	other, otherUI := start()
	button := findTaskNode(&ui.Root, "Button", "Release PixelMaps")
	if button == nil {
		t.Fatal("missing Release PixelMaps")
	}
	ui = rt.DispatchAction(button.Action, "")
	if ui.Diagnostic != "" || ui.State["disposed"] != "201" || rt.nativeBytes != base ||
		len(rt.pixelBridge.objects)+len(producer.window.storage)+len(consumer.window.storage) != 0 ||
		len(producer.nativeImage.legacyPixelMaps)+len(consumer.nativeImage.legacyPixelMaps)+len(consumer.nativeImage.pixelMaps) != 0 {
		t.Fatalf("release did not reclaim the transferred image: %+v, native bytes %d, base %d", ui.State, rt.nativeBytes, base)
	}
	if other.nativeBytes != base+48 || other.ExportUI().State["disposed"] != otherUI.State["disposed"] {
		t.Fatal("release affected a different runtime")
	}
}

func TestPixelMapBridgeAddressLifetimeAndCollection(t *testing.T) {
	owner, out, _ := newNapiRefModule(t)
	viewer, viewerOut, _ := newNapiRefModule(t)
	viewer.rt = owner.rt
	mapped := func(module *nativeModule, addr uint64) bool {
		_, ok := module.cpu.Mem.Slice(addr, 4)
		return ok
	}
	storage := owner.allocNativeBuffer(nativeWindowConfig{width: 4, height: 3, format: windowRGBA, usage: 3}, 0)
	value := owner.rt.newArkPixelMap(&nativePixelMap{storage: storage})
	legacy := owner.borrowLegacyPixelMap(owner.rt.liveArkPixelMap(value))
	other := viewer.borrowLegacyPixelMap(owner.rt.liveArkPixelMap(value))
	if owner.legacyPixelAccess(true, legacy, out) != 0 || viewer.legacyPixelAccess(true, other, viewerOut) != 0 {
		t.Fatal("could not lock PixelMap")
	}
	ownerAddr := owner.cpu.Mem.Read64(out)
	viewerAddr := viewer.cpu.Mem.Read64(viewerOut)
	owner.cpu.Mem.Write32(ownerAddr, 123)
	if got := viewer.cpu.Mem.Read32(viewerAddr); got != 123 || ownerAddr == 0 || viewerAddr == 0 {
		t.Fatalf("other module's mapping reads %d", got)
	}
	if owner.legacyPixelAccess(false, legacy, 0) != 0 || mapped(owner, ownerAddr) ||
		!mapped(viewer, viewerAddr) || storage.allPixelMapLocks != 1 {
		t.Fatal("unlock affected a mapping owned by another module")
	}
	ctx := &pandaExecCtx{rt: owner.rt}
	ctx.arkPixelMapCall("release", value, nil)
	if owner.rt.liveArkPixelMap(value) == nil {
		t.Fatal("JS PixelMap released while a different module still held a lock")
	}
	if viewer.legacyPixelAccess(false, other, 0) != 0 || mapped(viewer, viewerAddr) {
		t.Fatal("last unaccess retained its mapping")
	}
	value = pandaVal{}
	for deadline := time.Now().Add(time.Second); len(owner.rt.pixelBridge.objects) > 0 && time.Now().Before(deadline); {
		runtime.GC()
		time.Sleep(time.Millisecond)
		owner.rt.reapArkPixelMaps()
	}
	if len(owner.rt.pixelBridge.objects)+len(owner.nativeImage.legacyPixelMaps)+len(viewer.nativeImage.legacyPixelMaps) != 0 ||
		owner.rt.nativeBytes != 0 || len(owner.window.storage)+len(viewer.window.storage) != 0 {
		t.Fatal("unreachable ArkTS PixelMap retained borrowed handles or pixel storage")
	}
}

func TestPixelMapBridgeBudget(t *testing.T) {
	m, scratch, _ := newNapiRefModule(t)
	c := m.cpu
	info, data, out := scratch, scratch+24, scratch+40
	c.Mem.Write32(info, 2)
	c.Mem.Write32(info+4, 2)
	c.Mem.Write32(info+8, pixelMapRGBA)
	c.X[0], c.X[1], c.X[2], c.X[3], c.X[4] = napiEnv, info, data, 16, out
	m.rt.nativeBytes = maxNativeBytes - 15
	if got := m.legacyPixelMapResult("OH_PixelMap_CreatePixelMap", c); got != legacyImageNoMemory ||
		m.rt.nativeBytes != maxNativeBytes-15 || len(m.window.storage) != 0 || c.Mem.Read64(out) != 0 {
		t.Fatalf("legacy creation over budget = %d, %d bytes", got, m.rt.nativeBytes)
	}
	m.rt.nativeBytes = 0
	if got := m.legacyPixelMapResult("OH_PixelMap_CreatePixelMap", c); got != 0 || m.rt.nativeBytes != 16 {
		t.Fatalf("legacy creation under budget = %d, %d bytes", got, m.rt.nativeBytes)
	}
}

func TestPixelMapBridgeRetainsBackingAfterOriginFails(t *testing.T) {
	owner, _, _ := newNapiRefModule(t)
	viewer, out, _ := newNapiRefModule(t)
	viewer.rt = owner.rt
	owner.image = &nativeImage{data: make([]byte, 1024)}
	owner.rt.nativeBytes = uint64(len(owner.image.data))
	storage := owner.allocNativeBuffer(nativeWindowConfig{width: 2, height: 2, format: windowRGBA, usage: 3}, 0)
	object := owner.rt.newArkPixelMap(&nativePixelMap{storage: storage})
	copy(storage.pixels, []byte{7, 8, 9, 10})
	id := viewer.handle(object)
	c := viewer.cpu
	c.X[0], c.X[1], c.X[2] = napiEnv, id, out
	if status := viewer.convertPixelMapNapi("ConvertPixelmapNativeFromNapi", c); status != 0 {
		t.Fatalf("native conversion returned %d", status)
	}
	view := c.Mem.Read64(out)
	owner.releaseFailedStart()
	if owner.rt.nativeBytes != 16 {
		t.Fatalf("native bytes after failed start = %d", owner.rt.nativeBytes)
	}
	ctx := &pandaExecCtx{rt: owner.rt}
	ctx.arkPixelMapCall("release", object, nil)
	c.X[0], c.X[1] = view, out
	if status := viewer.pixelMapCall("AccessPixels", c); status != 0 || c.Mem.Read32(c.Mem.Read64(out)) != 0x0a090807 {
		t.Fatal("failed origin invalidated pixel storage held by a different module")
	}
	if viewer.pixelMapCall("UnaccessPixels", c) != 0 || viewer.pixelMapCall("Release", c) != 0 ||
		owner.rt.nativeBytes != 0 || len(owner.window.storage)+len(viewer.window.storage) != 0 {
		t.Fatal("last retained native view failed to release an obsolete origin")
	}
}
