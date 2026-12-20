package harmony

import (
	"os"
	"testing"
)

func TestCompiledNativeMath(t *testing.T) {
	path := os.Getenv("WASMANY_MATH_HAP")
	if path == "" {
		t.Skip("set WASMANY_MATH_HAP to the HAP from mobile/tests/nativemath/build.sh")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(data, "native-math.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.Diagnostic != "" || ui.RenderMode != "abc" || findTaskNode(&ui.Root, "Text", "Native Math: 42") == nil {
		t.Fatalf("native math failed: %s %+v", ui.Diagnostic, ui.Root)
	}
}
