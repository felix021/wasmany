package rt

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestAABProtobufRoundTripAndMount(t *testing.T) {
	manifest := &dex.XMLNode{
		Tag: "manifest",
		Attrs: map[string]dex.XMLAttr{
			"package": {
				Name:     "package",
				RawValue: "org.wasmany.aabdemo",
				DataType: 0x03,
			},
			"versionName": {
				Namespace: "http://schemas.android.com/apk/res/android",
				Name:      "versionName",
				ResID:     0x0101021c,
				RawValue:  "2.4.0",
				DataType:  0x03,
			},
			"versionCode": {
				Namespace: "http://schemas.android.com/apk/res/android",
				Name:      "versionCode",
				ResID:     0x0101021b,
				RawValue:  "24",
				DataType:  0x10,
				Data:      24,
			},
		},
		Children: []*dex.XMLNode{
			{
				Tag: "application",
				Attrs: map[string]dex.XMLAttr{
					"label": {
						Namespace: "http://schemas.android.com/apk/res/android",
						Name:      "label",
						ResID:     0x01010001,
						DataType:  0x01,
						Data:      0x7f010000,
					},
				},
				Children: []*dex.XMLNode{
					{
						Tag: "activity",
						Attrs: map[string]dex.XMLAttr{
							"name": {
								Namespace: "http://schemas.android.com/apk/res/android",
								Name:      "name",
								ResID:     0x01010003,
								RawValue:  ".MainActivity",
								DataType:  0x03,
							},
						},
					},
				},
			},
		},
	}

	pbXML := dex.EncodeProtoXML(manifest)
	if !dex.IsLikelyProtoXML(pbXML) {
		t.Fatalf("expected IsLikelyProtoXML to detect encoded protobuf XmlNode")
	}
	decodedXML, err := dex.ParseAXML(pbXML)
	if err != nil {
		t.Fatalf("ParseAXML on proto XML failed: %v", err)
	}
	if decodedXML.AttrStr("package") != "org.wasmany.aabdemo" {
		t.Fatalf("unexpected package %q", decodedXML.AttrStr("package"))
	}
	if decodedXML.AttrInt("versionCode", 0) != 24 {
		t.Fatalf("unexpected versionCode %d", decodedXML.AttrInt("versionCode", 0))
	}

	// Verify binary AXML round-trip too
	binAXML := dex.EncodeAXML(decodedXML)
	redecoded, err := dex.ParseAXML(binAXML)
	if err != nil {
		t.Fatalf("ParseAXML on re-encoded binary AXML failed: %v", err)
	}
	if redecoded.AttrStr("package") != "org.wasmany.aabdemo" || redecoded.AttrInt("versionCode", 0) != 24 {
		t.Fatalf("binary AXML roundtrip mismatch: pkg=%q vc=%d", redecoded.AttrStr("package"), redecoded.AttrInt("versionCode", 0))
	}

	resTbl := &dex.ResourceTable{
		ByID: map[uint32]dex.ResEntry{
			0x7f010000: {
				ID:       0x7f010000,
				TypeName: "string",
				Name:     "app_name",
				DataType: 0x03,
				StrVal:   "WasmAny AAB Demo",
			},
			0x7f020001: {
				ID:       0x7f020001,
				TypeName: "color",
				Name:     "accent",
				DataType: 0x1c,
				Data:     0xff38bdf8,
				StrVal:   "#ff38bdf8",
			},
		},
		ByName: map[string]uint32{
			"string/app_name": 0x7f010000,
			"color/accent":    0x7f020001,
		},
	}

	rpb := dex.EncodeProtoARSC(resTbl, "org.wasmany.aabdemo")
	parsedRT, err := dex.ParseProtoARSC(rpb)
	if err != nil {
		t.Fatalf("ParseProtoARSC failed: %v", err)
	}
	if parsedRT.ByID[0x7f010000].StrVal != "WasmAny AAB Demo" {
		t.Fatalf("unexpected string resource: %+v", parsedRT.ByID[0x7f010000])
	}
	if parsedRT.ByID[0x7f020001].Data != 0xff38bdf8 {
		t.Fatalf("unexpected color resource: %+v", parsedRT.ByID[0x7f020001])
	}

	// Build synthetic APK, convert to .aab via BuildAABFromAPK, then mount the .aab directly in Env!
	apkZip := buildTestZip(t, map[string][]byte{
		"AndroidManifest.xml": binAXML,
		"resources.pb":        rpb,
		"assets/hello.txt":    []byte("hello from aab"),
	})
	aabBytes, err := BuildAABFromAPK(apkZip, nil)
	if err != nil {
		t.Fatalf("BuildAABFromAPK failed: %v", err)
	}
	if !IsAABArchive(aabBytes) {
		t.Fatalf("expected IsAABArchive(aabBytes) == true")
	}

	v := vm.New()
	vfs := NewVFS(t.TempDir())
	env := NewEnv(v, vfs)
	if err := env.MountAPK(aabBytes); err != nil {
		t.Fatalf("MountAPK on .aab failed: %v", err)
	}
	if env.PkgName != "org.wasmany.aabdemo" {
		t.Fatalf("expected PkgName org.wasmany.aabdemo, got %q", env.PkgName)
	}
	if env.VersionCode != 24 || env.VersionName != "2.4.0" {
		t.Fatalf("unexpected version metadata: vc=%d vn=%q", env.VersionCode, env.VersionName)
	}
	if string(env.APKFiles["assets/hello.txt"]) != "hello from aab" {
		t.Fatalf("unexpected asset content %q", string(env.APKFiles["assets/hello.txt"]))
	}
	if env.ResTable == nil || env.ResTable.ByID[0x7f010000].StrVal != "WasmAny AAB Demo" {
		t.Fatalf("expected resources.pb loaded into env.ResTable, got %+v", env.ResTable)
	}
}

func buildTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
