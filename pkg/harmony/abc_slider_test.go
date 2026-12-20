package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCompiledArkSlider(t *testing.T) {
	path := os.Getenv("WASMANY_ARKSLIDER_HAP")
	if path == "" {
		if os.Getenv("OHOS_ETS_SDK") == "" {
			t.Skip("set OHOS_ETS_SDK or WASMANY_ARKSLIDER_HAP to test SDK-compiled ABC")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", "../../mobile/tests/arkslider/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build Slider HAP: %v %s", err, out)
		}
		path = filepath.Join(dir, "arkslider.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(hap, "arkslider.hap")
	if err != nil {
		t.Fatal(err)
	}
	check := func(ui UIExport, level, changes, mode string) *HarmonyNode {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("Slider ABC state: %s %s", ui.RenderMode, ui.Diagnostic)
		}
		for _, text := range []string{"Level: " + level, "Changes: " + changes, "Mode: " + mode} {
			if findTaskNode(&ui.Root, "Text", text) == nil {
				t.Fatalf("missing %q in state %+v; root %+v", text, ui.State, ui.Root)
			}
		}
		slider := findTaskNode(&ui.Root, "Slider", "")
		if slider == nil || slider.Slider.Label != "Volume" || slider.Slider.Min != -1 || slider.Slider.Max != 2 || slider.Slider.Step != 0.25 {
			t.Fatalf("Slider configuration: %+v", slider)
		}
		return slider
	}

	initial := rt.ExportUI()
	first := check(initial, "0.5", "0", "-1")
	action := first.Action
	if first.Slider.Value != 0.5 {
		t.Fatal("wrong initial position")
	}
	first.Slider.Min = -50
	if check(rt.ExportUI(), "0.5", "0", "-1").Slider.Min != -1 {
		t.Fatal("public snapshot shares Slider options with the runtime")
	}
	ui := rt.DispatchAction(action, "2:1.13")
	if slider := check(ui, "1.25", "1", "2"); slider.Slider.Value != 1.25 || slider.Action != action {
		t.Fatalf("normalized Slider value or action: %+v", slider)
	}
	for _, invalid := range []string{"2:1.25", "NaN", "3:+Inf", "4:0.75", "x:0.75"} {
		check(rt.DispatchAction(action, invalid), "1.25", "1", "2")
	}
	for locked, options := range rt.activePage.sliders {
		if options.Disabled {
			check(rt.DispatchAction(locked, "3:75"), "1.25", "1", "2")
			if rt.activePage.sliders[locked].Value != 0 {
				t.Fatal("disabled Slider position changed")
			}
		}
	}
	ui = rt.DispatchAction(action, "3:41")
	check(ui, "2", "2", "3")
	restore := findTaskNode(&ui.Root, "Button", "Restore defaults")
	check(rt.DispatchAction(restore.Action, ""), "0.5", "2", "3")
}
