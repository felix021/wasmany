package rt

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestReadWebAssetUsesOnlyAPKAssets(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	data := []byte{0x00, 0xff, 0x41, 0x00, 0x83}
	e.APKFiles["assets/web/café%20.js"] = data
	e.APKFiles["assets/empty.css"] = []byte{}
	e.APKFiles["res/raw/local.js"] = data
	if err := e.VFS.WriteFile("/android_asset/vfs-only.js", data); err != nil {
		t.Fatal(err)
	}
	if err := e.VFS.WriteFile("/data/local/vfs-only.js", data); err != nil {
		t.Fatal(err)
	}
	for _, rawURL := range []string{
		"file:///android_asset/web/caf%C3%A9%2520.js?cache=42#section",
		"FILE://localhost/android_asset/web/sibling/../café%2520.js",
		"file:////android_asset/web/café%2520.js",
	} {
		got, ok := e.ReadWebAsset(rawURL)
		if !ok || !bytes.Equal(got, data) {
			t.Errorf("ReadWebAsset(%q) got %x, %v", rawURL, got, ok)
		}
	}
	for _, rawURL := range []string{
		"file:///android_asset/vfs-only.js",
		"file:///data/local/vfs-only.js",
		"file:///res/raw/local.js",
		"file:///android_asset/../res/raw/local.js",
		"file:///android_asset/%2e%2e/data/local/vfs-only.js",
		"file:///other/../android_asset/empty.css",
		"file:///android_assets/empty.css",
		"file:///android_asset/empty.css/",
		"file:///android_asset/",
		"file:///android_asset",
		"file:/android_asset/empty.css",
		"file://remote.invalid/android_asset/empty.css",
		"file://localhost:1234/android_asset/empty.css",
		"file://user@localhost/android_asset/empty.css",
		"https://localhost/android_asset/empty.css",
		"file:///android_asset/bad%zz",
		"file:///android_asset/a%00b",
		"data:text/html,empty",
	} {
		if got, ok := e.ReadWebAsset(rawURL); ok || got != nil {
			t.Errorf("ReadWebAsset(%q) unexpectedly returned %x, %v", rawURL, got, ok)
		}
	}
	if got, ok := e.ReadWebAsset("file:///android_asset/empty.css"); !ok || len(got) != 0 {
		t.Fatal("empty asset was reported missing")
	}
}

func makeWebAssetAPK(t *testing.T, large bool, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if large {
		buf.Grow(49 << 20)
	}
	z := zip.NewWriter(&buf)
	if large {
		w, err := z.CreateHeader(&zip.FileHeader{Name: "padding.bin", Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		padding := make([]byte, 64<<10)
		for range (48 << 20) / len(padding) {
			if _, err := w.Write(padding); err != nil {
				t.Fatal(err)
			}
		}
		files["AndroidManifest.xml"] = dex.EncodeAXML(&dex.XMLNode{
			Tag:   "manifest",
			Attrs: map[string]dex.XMLAttr{"package": {RawValue: "org.example.webasset"}},
		})
	}
	for name, data := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadWebAssetDeferredAPKAndSplitOverlay(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	lazy := bytes.Repeat([]byte("export const note = 'local';\n"), 12<<10)
	base := makeWebAssetAPK(t, true, map[string][]byte{
		"assets/large.js":   lazy,
		"assets/overlay.js": lazy,
		"assets/small.css":  []byte("body{margin:0}"),
	})
	split1 := makeWebAssetAPK(t, false, map[string][]byte{
		"assets/only-split.png": {0x00, 0xff, 0x10, 0x00},
		"assets/overlay.js":     []byte("first split"),
	})
	split2 := makeWebAssetAPK(t, false, map[string][]byte{
		"assets/overlay.js": []byte("last split"),
	})
	if err := e.MountAPKWithSplits(base, []SplitAPK{
		{Name: "feature1.apk", Bytes: split1}, {Name: "feature2.apk", Bytes: split2},
	}); err != nil {
		t.Fatal(err)
	}
	if len(e.SplitAPKPaths) != 2 || e.lazyWebAssets["assets/large.js"] == nil ||
		e.lazyWebAssets["assets/overlay.js"] != nil {
		t.Fatalf("unexpected deferred asset index or split paths: %v %v", e.lazyWebAssets, e.SplitAPKPaths)
	}
	mapped, ok := e.VFS.ReadFileView(fmt.Sprintf("/data/app/%s/base.apk", e.PkgName))
	if !ok || len(mapped) != len(base) || &mapped[0] != &base[0] {
		t.Fatal("mount did not reuse the original APK bytes")
	}
	for name, want := range map[string][]byte{
		"large.js":       lazy,
		"small.css":      []byte("body{margin:0}"),
		"overlay.js":     []byte("last split"),
		"only-split.png": {0x00, 0xff, 0x10, 0x00},
	} {
		got, ok := e.ReadWebAsset("file:///android_asset/" + name + "?v=2#load")
		if !ok || !bytes.Equal(got, want) {
			t.Errorf("%s: got length %d, ok = %v, want %d bytes", name, len(got), ok, len(want))
		}
	}
	if _, eager := e.APKFiles["assets/large.js"]; eager {
		t.Fatal("read retained a decoded copy of the deferred file")
	}
	html, code := e.webViewFile("file:///android_asset/large.js#main")
	if code != 0 || html != string(lazy) {
		t.Fatalf("main frame missed deferred asset: code=%d length=%d", code, len(html))
	}
	e.APKFiles["assets/over-limit-eager.bin"] = base
	if got, ok := e.ReadWebAsset("file:///android_asset/over-limit-eager.bin"); ok || got != nil {
		t.Fatal("large eager asset bypassed the WebView resource limit")
	}
}

func TestReadWebAssetValidatesDeferredSizeAndChecksum(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	var bin bytes.Buffer
	z := zip.NewWriter(&bin)
	for _, tc := range []struct {
		name string
		size uint64
		crc  uint32
		data string
	}{
		{"too-large", maxWebAssetBytes + 1, 0, "payload"},
		{"truncated", 8, 0, "short"},
		{"excess", 2, 0, "long"},
		{"bad-checksum", 4, 0, "data"},
		{"wrong-checksum", 4, 1, "data"},
		{"empty", 0, 0, ""},
	} {
		w, err := z.CreateRaw(&zip.FileHeader{
			Name: "assets/" + tc.name, Method: zip.Store, CRC32: tc.crc,
			UncompressedSize64: tc.size, CompressedSize64: uint64(len(tc.data)),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(tc.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	pkg, err := zip.NewReader(bytes.NewReader(bin.Bytes()), int64(bin.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range pkg.File {
		e.deferWebAsset(f)
		got, ok := e.ReadWebAsset("file:///android_asset/" + f.Name[len("assets/"):])
		if f.Name == "assets/empty" {
			if !ok || len(got) != 0 {
				t.Errorf("empty deferred entry returned %x, %v", got, ok)
			}
		} else if ok || got != nil {
			t.Errorf("%s unexpectedly returned %x, %v", f.Name, got, ok)
		}
	}
}
