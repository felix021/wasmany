package harmony

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nativeRawFileHAP(t *testing.T) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_RAWFILE_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_RAWFILE_HAP to test the rawfile ABI")
		}
		dir := t.TempDir()
		if output, err := exec.Command("bash", "../../mobile/tests/nativerawfile/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build rawfile HAP: %v %s", err, output)
		}
		path = filepath.Join(dir, "native-rawfile.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestCompiledNativeRawFile(t *testing.T) {
	hap := nativeRawFileHAP(t)
	rt, err := NewRuntime(hap, "native-rawfile.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/librawfile_demo.so"]
	bad := bytes.ReplaceAll(so, []byte("OH_ResourceManager_GetRawFileOffset64"), []byte("OH_ResourceManager_GetRawFileBanana64"))
	if _, err := linkNative(bad, maxNativeBytes); err == nil ||
		!strings.Contains(err.Error(), "unavailable librawfile.z.so symbol \"OH_ResourceManager_GetRawFileBanana64\"") {
		t.Fatal("unsupported rawfile import was not diagnosed", err)
	}
	replacement := make([]byte, len(rawFileLibrary))
	copy(replacement, "libc.so")
	bad = bytes.ReplaceAll(so, []byte(rawFileLibrary), replacement)
	if _, err := linkNative(bad, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires librawfile.z.so") {
		t.Fatal("rawfile import accepted without declaring the library", err)
	}

	ui := rt.ExportUI()
	checkRawFileMarker(t, ui, "42")
	m := rt.native["librawfile_demo.so"]
	checkReleased := func() {
		t.Helper()
		if len(m.rawfile.files)+len(m.rawfile.managers)+len(m.rawfile.dirs) != 0 ||
			rt.nativeBytes != uint64(len(m.image.data)) {
			t.Fatalf("rawfile handles or backing memory leaked, native bytes %d", rt.nativeBytes)
		}
	}
	checkReleased()
	if _, loaded := rt.Files["resources/rawfile/data/large.bin"]; loaded {
		t.Fatal("rawfile asset was loaded at startup")
	}
	asset := rt.rawArchive.files["data/large.bin"]
	if asset.entry == nil || asset.data != nil || asset.users != 0 {
		t.Fatal("closed asset retained or eagerly read its large bytes")
	}
	h1, h2 := m.openRawFile(asset, true), m.openRawFile(asset, true)
	if h1 == 0 || h2 == 0 || h1 == h2 || asset.users != 2 || rt.nativeBytes != uint64(len(asset.data)+len(m.image.data)) {
		t.Fatal("simultaneous opens did not share one backing buffer")
	}
	m.closeRawFile(h1, m.rawfile.files[h1])
	if asset.data == nil || asset.users != 1 {
		t.Fatal("closing one handle invalidated another handle's backing store")
	}
	m.closeRawFile(h2, m.rawfile.files[h2])
	if asset.data != nil || asset.users != 0 {
		t.Fatal("last handle retained a lazily decompressed asset")
	}
	checkReleased()

	button := findTaskNode(&ui.Root, "Button", "Read rawfiles")
	if button == nil {
		t.Fatal("missing native probe action")
	}
	for range 3 {
		ui = rt.DispatchAction(button.Action, "")
		checkRawFileMarker(t, ui, "42")
		checkReleased()
	}

	poison := rawTestZIP(t, map[string][]byte{
		"module.json": []byte(`{"module":{"name":"feature","type":"feature"}}`),
		"resources/rawfile/other-module/secret.bin": []byte("feature resource"),
	})
	bundle := rawTestZIP(t, map[string][]byte{
		"resources/rawfile/data/blob.bin": []byte("outer package collision"),
		"entry.hap":                       hap,
		"feature.hap":                     poison,
	})
	other, err := NewRuntime(bundle, "native-rawfile.hpa")
	if err != nil {
		t.Fatal(err)
	}
	checkRawFileMarker(t, other.ExportUI(), "42")
	if other.rawArchive.files["other-module/secret.bin"] != nil || other.rawArchive.files["data/large.bin"] == asset {
		t.Fatal("rawfile index was shared across modules or runtime instances")
	}
	m.ctx = &pandaExecCtx{rt: rt}
	h := m.handle(other.rawResourceManager())
	m.cpu.X[0], m.cpu.X[1] = napiEnv, h
	m.rawFileCall("OH_ResourceManager_InitNativeResourceManager", m.cpu)
	if m.cpu.X[0] != 0 {
		t.Fatal("native resource manager accepted a foreign runtime context")
	}
	m.handles = m.handles[:0]
	m.ctx = nil
}

func checkRawFileMarker(t *testing.T, ui UIExport, marker string) {
	t.Helper()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.State["marker"] != marker ||
		findTaskNode(&ui.Root, "Text", "Rawfile marker: "+marker) == nil {
		t.Fatalf("rawfile SDK probe did not render its file marker: %s %s %v", ui.RenderMode, ui.Diagnostic, ui.State)
	}
}

func rawTestZIP(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
