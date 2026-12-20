package harmony

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nativeDeviceInfoHAP(t testing.TB) (hap, denied []byte) {
	t.Helper()
	name := os.Getenv("WASMANY_DEVICEINFO_HAP")
	if name == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_DEVICEINFO_HAP to test the device info NDK")
		}
		dir := t.TempDir()
		if output, err := exec.Command("bash", "../../mobile/tests/devicendk/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build device info HAP: %v %s", err, output)
		}
		name = filepath.Join(dir, "device-info.hap")
	}
	hap, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("WASMANY_DEVICEINFO_DENIED_SO")
	if path == "" {
		path = filepath.Join(filepath.Dir(name), "libdeviceinfo_denied.so")
	}
	denied, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap, denied
}

func TestCompiledNativeDeviceInfo(t *testing.T) {
	t.Setenv("HOSTNAME", "regression-host-must-stay-private")
	t.Setenv("USER", "regression-user-must-stay-private")
	hap, denied := nativeDeviceInfoHAP(t)
	rt, err := NewRuntime(hap, "device-info.hap")
	if err != nil {
		t.Fatal(err)
	}
	if img, err := linkNative(denied, maxNativeBytes); img != nil || err == nil ||
		!strings.Contains(err.Error(), `unavailable libdeviceinfo_ndk.z.so symbol "OH_GetBuildHost"`) {
		t.Fatal("unsupported host provenance import must fail before library initialization", err)
	}
	library := []byte(nativeDeviceLibrary)
	replaced := make([]byte, len(library))
	copy(replaced, "libc.so")
	module := rt.Files["libs/arm64-v8a/libdeviceinfo_demo.so"]
	if img, err := linkNative(bytes.ReplaceAll(module, library, replaced), maxNativeBytes); img != nil || err == nil ||
		!strings.Contains(err.Error(), "requires "+nativeDeviceLibrary) {
		t.Fatal("device info import without its library", err)
	}

	show := func(rt *Runtime, target int) {
		t.Helper()
		ui := rt.ExportUI()
		if ui.APITarget != target || ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("profile could not render: %s %d %q", ui.RenderMode, ui.APITarget, ui.Diagnostic)
		}
		for _, label := range []string{"API: 12", "Type: phone", "ABI: arm64-v8a", "OS: WasmAny ArkTS API 12",
			"Brand: WasmAny", "Market: WasmAny Virtual Phone"} {
			if findTaskNode(&ui.Root, "Text", label) == nil {
				t.Fatalf("missing %q in SDK response", label)
			}
		}
	}
	show(rt, 22)
	otherHAP := packageFiles(t, map[string][]byte{
		"module.json":                          []byte(`{"app":{"targetAPIVersion":18},"module":{"name":"entry"}}`),
		"ets/modules.abc":                      rt.Files["ets/modules.abc"],
		"libs/arm64-v8a/libdeviceinfo_demo.so": module,
	})
	other, err := NewRuntime(otherHAP, "device-info.hap")
	if err != nil {
		t.Fatal(err)
	}
	show(other, 18)

	m := rt.native["libdeviceinfo_demo.so"]
	otherModule := other.native["libdeviceinfo_demo.so"]
	size := uint64(len(nativeDeviceInfoData))
	src, ok := m.cpu.Mem.Slice(deviceInfoBase, size)
	otherStrings, otherOK := otherModule.cpu.Mem.Slice(deviceInfoBase, size)
	if !ok || !otherOK || &src[0] == &otherStrings[0] || !bytes.Equal(src, otherStrings) {
		t.Fatal("virtual device profile is not isolated to each module")
	}
	if m.cpu.Mem.WriteBytes(deviceInfoBase, []byte("x")) {
		t.Fatal("guest device info strings should be constant")
	}
	nativeBytes := rt.nativeBytes
	if nativeBytes != uint64(len(m.image.data))+size {
		t.Fatalf("unexpected native bytes charged: %d", nativeBytes)
	}
	for i := 0; i < 20; i++ {
		ctx := &pandaExecCtx{rt: rt}
		value := ctx.callNative(m.exports.props["profile"], m.exports, nil, 0)
		if ctx.unsupported != "" || value.props["manufacturer"].s != "WasmAny" ||
			value.props["model"].s != "Virtual Phone" || value.props["api"].i != virtualDeviceAPI {
			t.Fatalf("native profile query: %s %v", ctx.unsupported, value)
		}
	}
	if rt.nativeBytes != nativeBytes || len(m.handles) != 0 || !bytes.Equal(src, nativeDeviceInfoData) {
		t.Fatal("profile queries retained guest allocations or changed constant strings")
	}
}
