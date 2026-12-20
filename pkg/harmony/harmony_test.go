package harmony

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func buildTestHPAArchive(t *testing.T) []byte {
	t.Helper()
	// Build inner entry.hap with JSON5 module.json5, Panda .abc header, and reactive .ets page
	var innerBuf bytes.Buffer
	izw := zip.NewWriter(&innerBuf)

	modJSON5 := `// HarmonyOS Stage Model JSON5 Manifest
{
  app: {
    bundleName: 'org.openharmony.wasmany.counter',
    vendor: 'OpenHarmony Community',
    versionCode: 1000200,
    versionName: '1.2.0',
    targetAPIVersion: 12,
    label: '鸿蒙计数器 HPA',
  },
  module: {
    name: 'entry',
    type: 'entry',
    mainElement: 'EntryAbility',
    virtualMachine: 'ark12.0.2.0',
    requestPermissions: [
      { name: 'ohos.permission.INTERNET' },
    ],
  },
}`
	f1, _ := izw.Create("module.json5")
	_, _ = f1.Write([]byte(modJSON5))

	f2, _ := izw.Create("resources/base/profile/main_pages.json")
	_, _ = f2.Write([]byte(`{ "src": ["pages/Index"] }`))

	etsPage := `
import promptAction from '@ohos.promptAction';
@Entry
@Component
struct Index {
  @State count: number = 0;
  @State note: string = 'Hello OpenHarmony';

  build() {
    Column() {
      Text(` + "`计数器当前值: ${this.count}`" + `)
      TextInput({ placeholder: '输入备注', text: this.note })
      Button('点击 +1').onClick(() => { this.count++; promptAction.showToast({ message: '计数已递增' }); })
    }
  }
}`
	f3, _ := izw.Create("ets/pages/Index.ets")
	_, _ = f3.Write([]byte(etsPage))

	// Minimal valid Panda .abc module header ("PANDA\0\0\0")
	abc := make([]byte, 64)
	copy(abc[0:8], "PANDA\x00\x00\x00")
	copy(abc[12:16], []byte{12, 0, 2, 0})
	binary.LittleEndian.PutUint32(abc[16:20], 64)
	f4, _ := izw.Create("ets/modules.abc")
	_, _ = f4.Write(abc)
	_ = izw.Close()

	// Wrap inside outer .hpa enterprise/multi-HAP package with pack.info + entry.hap
	var outerBuf bytes.Buffer
	ozw := zip.NewWriter(&outerBuf)
	fp, _ := ozw.Create("pack.info")
	_, _ = fp.Write([]byte(`{"summary":{"app":{"bundleName":"org.openharmony.wasmany.counter"}}}`))
	fh, _ := ozw.Create("entry-default.hap")
	_, _ = fh.Write(innerBuf.Bytes())
	_ = ozw.Close()
	return outerBuf.Bytes()
}

func TestHarmonyHPAJSON5AndReactiveArkUI(t *testing.T) {
	hpaBytes := buildTestHPAArchive(t)
	if !IsHarmonyPackage(hpaBytes) {
		t.Fatalf("expected .hpa archive to be recognized by IsHarmonyPackage")
	}
	rt, err := NewRuntime(hpaBytes, "counter.hpa")
	if err != nil {
		t.Fatalf("NewRuntime(counter.hpa): %v", err)
	}
	ui := rt.ExportUI()
	if ui.PackageFormat != "hpa" || ui.BundleName != "org.openharmony.wasmany.counter" || ui.AppName != "鸿蒙计数器 HPA" {
		t.Fatalf("unexpected HPA metadata: %+v", ui)
	}
	if ui.State["count"] != "0" {
		t.Fatalf("expected initial @State count=0, got %q", ui.State["count"])
	}
	ui2 := rt.DispatchAction("ets_btn_Index_0", "")
	if ui2.State["count"] != "1" || !strings.Contains(ui2.Toast, "计数已递增") {
		t.Fatalf("expected reactive @State count=1 and toast after button click, got state=%v toast=%q", ui2.State, ui2.Toast)
	}
}

func packageFiles(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRouteProfileAndPageState(t *testing.T) {
	data := packageFiles(t, map[string][]byte{
		"module.json":                        []byte(`{"module":{"pages":"$profile:routes"}}`),
		"resources/base/profile/routes.json": []byte(`{"src":["pages/Main","pages/Detail"]}`),
		"ets/pages/Main.ets": []byte(`@State note: string = 'main';
 Text('Title')
 TextInput({ placeholder: 'Value', text: this.note })
 Button('Clear').onClick(() => { this.note = ''; })`),
		"ets/pages/Detail.ets": []byte(`@State note: string = 'detail';
 Text(this.note)`),
	})
	rt, err := NewRuntime(data, "sample.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "ets" || ui.CurrentPage != "pages/Main" || ui.State["note"] != "main" {
		t.Fatalf("wrong initial page %+v", ui)
	}
	kids := ui.Root.Children[1].Children
	if kids[0].Type != "Text" || kids[1].Type != "TextInput" || kids[2].Type != "Button" {
		t.Fatal("reordered form")
	}
	rt.ApplyAction(kids[1].Action, "edited")
	if got := rt.DispatchAction("page:pages/Detail", "").State["note"]; got != "detail" {
		t.Fatalf("state leaked: %q", got)
	}
	if got := rt.DispatchAction("page:pages/Main", "").State["note"]; got != "edited" {
		t.Fatalf("edit lost: %q", got)
	}
	if got := rt.DispatchAction(kids[2].Action, "").State["note"]; got != "" {
		t.Fatalf("clear failed: %q", got)
	}
}

func TestUnsupportedPageReportsInspection(t *testing.T) {
	rt, err := NewRuntime(packageFiles(t, map[string][]byte{"module.json": []byte("{}")}), "empty.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "inspector" || ui.Diagnostic == "" || len(ui.Root.Children) != 1 || ui.Root.Children[0].Children[0].Type != "Text" {
		t.Fatalf("unexpected inspector %+v", ui)
	}
}

func TestIndependentABCModules(t *testing.T) {
	first := bytes.ReplaceAll(buildMinimalCompiledABC(), []byte("pages/Index"), []byte("pages/Other"))
	second := buildMinimalCompiledABC()
	data := packageFiles(t, map[string][]byte{"ets/a.abc": first, "ets/b.abc": second, "module.json": []byte("{}")})
	rt, err := NewRuntime(data, "multi.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || ui.State["count"] != "10" || ui.ABCClassCount != 2 {
		t.Fatalf("incorrect module %+v", ui)
	}
	if got := rt.DispatchAction("abc_btn_1", "").State["count"]; got != "11" {
		t.Fatalf("wrong closure %q", got)
	}
}

func TestPandaInstructionBounds(t *testing.T) {
	ctx := &pandaExecCtx{}
	ctx.execPandaMethod(&PandaMethod{Code: []byte{0x60, 255, 0x4d, 0x80}}, 0)
	ctx.execPandaMethod(&PandaMethod{Code: []byte{0xff, 0x62, 1, 0, 0, 0}}, 0)
	if ctx.unsupported == "" {
		t.Fatal("unknown opcode silently skipped")
	}
}

func TestStoredPackageIntegrity(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.CreateHeader(&zip.FileHeader{Name: "libs/arm64-v8a/libexample.so", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	elf := make([]byte, 1024)
	copy(elf, "\x7fELF\x02\x01")
	elf[18] = 183
	f.Write(elf)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	file := zr.File[0]
	off, err := file.DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	b, err := readPackageEntry(file, storedPackage(zr, data))
	if err != nil || len(b) != len(elf) || &b[0] != &data[off] || cap(b) != len(b) {
		t.Fatal("expected a bounded slice", err)
	}
	rt := Runtime{Files: map[string][]byte{file.Name: b}}
	diagnose := func() string {
		ctx := &pandaExecCtx{rt: &rt}
		ctx.nativeExport(&moduleExport{native: "@app:example/entry/example", name: "default"})
		return ctx.unsupported
	}
	if !strings.Contains(diagnose(), "native module libexample.so") {
		t.Fatal(diagnose())
	}
	data[off]++
	if _, err := readPackageEntry(file, data); err != zip.ErrChecksum {
		t.Fatal("expected checksum error", err)
	}
	rt = Runtime{Files: make(map[string][]byte)}
	rt.Files[file.Name] = []byte("version https://git-lfs.github.com/spec/v1\n")
	if !strings.Contains(diagnose(), "Git LFS pointer") {
		t.Fatal(diagnose())
	}
}
