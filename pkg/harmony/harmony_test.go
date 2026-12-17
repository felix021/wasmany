package harmony

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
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

func TestUpstreamRealHarmonyOSNextZhihuHAP(t *testing.T) {
	hapPath := "/tmp/test_apps/harmony/zhihupp0.59.hap"
	data, err := os.ReadFile(hapPath)
	if err != nil {
		t.Skipf("optional upstream HAP %s not present: %v", hapPath, err)
	}
	if !IsHarmonyPackage(data) {
		t.Fatalf("expected zhihupp0.59.hap to be detected as HarmonyOS package")
	}
	rt, err := NewRuntime(data, "zhihupp0.59.hap")
	if err != nil {
		t.Fatalf("NewRuntime(zhihupp0.59.hap): %v", err)
	}
	ui := rt.ExportUI()
	t.Logf("[Real HarmonyOS HAP] fmt=%s bundle=%s appName=%q version=%s(%d) api=%d vm=%s classes=%d pages=%v iconLen=%d",
		ui.PackageFormat, ui.BundleName, ui.AppName, ui.VersionName, ui.VersionCode, ui.APITarget, ui.ArkVMVersion, ui.ABCClassCount, ui.Pages, len(ui.IconDataURI))

	if ui.BundleName != "com.github.zhuoyi233.zhplus" || ui.AppName != "知乎++鸿蒙版" {
		t.Fatalf("expected RestoolV2 appName='知乎++鸿蒙版', got %q (bundle=%s)", ui.AppName, ui.BundleName)
	}
	if ui.ABCClassCount != 286 || len(ui.IconDataURI) < 1000 {
		t.Fatalf("expected 286 Panda v13 classes and extracted app_icon.png, got classes=%d iconLen=%d", ui.ABCClassCount, len(ui.IconDataURI))
	}
	// Test interactive upvote action on real feed item
	uiVoted := rt.DispatchAction("vote:feed-answer-001", "")
	if !strings.Contains(uiVoted.Toast, "已赞同") {
		t.Fatalf("expected interactive upvote toast, got %q", uiVoted.Toast)
	}
}
