package harmony

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const gestureMovePayload = `{"offsetX":36.5,"offsetY":2,"velocityX":8,"velocityY":6,"timestamp":200000000,"fingerList":[{"id":1,"localX":36.5,"globalX":51.5}]}`

func compiledGestureHAP(t testing.TB) []byte {
	t.Helper()
	file := os.Getenv("WASMANY_GESTURES_HAP")
	if file == "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("Python 3 is required to assemble the ArkTS gestures HAP")
		}
		file = filepath.Join(t.TempDir(), "arkgestures.hap")
		if out, err := exec.Command(python, "../../mobile/tests/gestures/harmony/build_hap.py", file).CombinedOutput(); err != nil {
			t.Fatalf("assemble ArkTS gestures HAP: %v %s", err, out)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledArkGestures(t *testing.T) {
	rt, err := NewRuntime(compiledGestureHAP(t), "arkgestures.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	node := func(ui UIExport, text string) *HarmonyNode {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("ABC view: %s %s", ui.RenderMode, ui.Diagnostic)
		}
		n := findTaskNode(&ui.Root, "Text", text)
		if n == nil {
			t.Fatalf("missing %q", text)
		}
		return n
	}
	tap, hold, pan := node(ui, "Double tap here"), node(ui, "Hold here"), node(ui, "Pan here")
	if tap.Tap == nil || tap.Tap.Count != 2 || tap.Tap.Fingers != 1 || tap.Tap.DistanceThreshold != 20 ||
		hold.LongPress == nil || hold.LongPress.Duration != 180 || !hold.LongPress.Repeat ||
		pan.Pan == nil || pan.Pan.Direction != 3 || pan.Pan.Distance != 10 || pan.Pan.Fingers != 1 {
		t.Fatalf("wrong gesture options: %v %v %v", tap.Tap, hold.LongPress, pan.Pan)
	}
	tapAction := tap.Gestures["tap"]
	tap.Tap.Count, hold.LongPress.Duration, pan.Pan.Distance = 10, 1, 1000
	copy := rt.ExportUI()
	if node(copy, "Double tap here").Tap.Count != 2 || node(copy, "Hold here").LongPress.Duration != 180 || node(copy, "Pan here").Pan.Distance != 10 {
		t.Fatal("public gesture options alias the runtime tree")
	}
	for _, step := range []struct{ action, payload, key, want string }{
		{tapAction, `{"x":7.25,"source":1,"sourceTool":7,"fingerList":[{"id":1,"localX":7.25}]}`, "taps", "1"},
		{hold.Gestures["longPress"], `{}`, "holds", "1"},
		{hold.Gestures["longPress"], `{"repeat":true}`, "repeats", "1"},
		{hold.Gestures["longPress"], `{"repeat":true}`, "repeats", "2"},
		{hold.Gestures["longPressEnd"], `{}`, "holdEnds", "1"},
		{hold.Gestures["longPressCancel"], ``, "holdCancels", "1"},
		{pan.Gestures["start"], gestureMovePayload, "panStarts", "1"},
		{pan.Gestures["update"], gestureMovePayload, "panUpdates", "1"},
		{pan.Gestures["end"], gestureMovePayload, "panEnds", "1"},
		{pan.Gestures["cancel"], `{"offsetX":18}`, "lastX", "18"},
	} {
		if step.action == "" {
			t.Fatalf("missing callback for %s", step.key)
		}
		ui = rt.DispatchAction(step.action, step.payload)
		if ui.Diagnostic != "" || ui.State[step.key] != step.want {
			t.Fatalf("%s=%q want=%q, diagnostic=%q", step.key, ui.State[step.key], step.want, ui.Diagnostic)
		}
	}
	if ui.State["tapMouse"] != "true" || ui.State["tapFingers"] != "1" || ui.State["tapX"] != "7.25" || ui.State["panCancels"] != "1" {
		t.Fatalf("incorrect gesture payload translation: %v", ui.State)
	}
	oldExtra := node(ui, "Extra tap").Gestures["tap"]
	toggle := findTaskNode(&ui.Root, "Button", "Toggle extra").Action
	ui = rt.DispatchAction(toggle, "")
	if findTaskNode(&ui.Root, "Text", "Extra tap") != nil || node(ui, "Double tap here").Gestures["tap"] != tapAction {
		t.Fatal("conditional gesture removal disturbed an unrelated target")
	}
	renders := rt.activePage.renderID
	ui = rt.DispatchAction(oldExtra, `{}`)
	ui = rt.DispatchAction(tapAction, `{"repeat":"false"}`)
	if ui.State["taps"] != "1" || rt.activePage.renderID != renders {
		t.Fatal("stale or malformed action changed the UI or executed a build")
	}
	ui = rt.DispatchAction(toggle, "")
	if node(ui, "Extra tap").Gestures["tap"] == oldExtra {
		t.Fatal("remounted gesture reused a retired action")
	}
	rt.SetBackgrounded(true)
	rt.ApplyAction(tapAction, `{}`)
	rt.SetBackgrounded(false)
	ui = rt.ExportUI()
	if ui.State["taps"] != "1" || node(ui, "Double tap here").Gestures["tap"] == tapAction {
		t.Fatal("hidden page retained an active gesture")
	}
}

func TestGestureEventProperties(t *testing.T) {
	event, ok := gestureArgument(`{"x":5,"y":9,"windowX":0,"displayY":70,"velocityX":8,"velocityY":6,"pressure":0.5,"source":2,"sourceTool":1,"repeat":true,"fingerList":[{"id":4,"localX":6,"globalY":10,"displayY":70}]}`)
	p := event.props
	finger := p["fingerInfos"].props["0"].props
	if !ok || p["globalX"].floatValue() != 0 || p["localY"].floatValue() != 9 || p["displayY"].floatValue() != 70 ||
		p["velocity"].floatValue() != 10 || p["pressure"].floatValue() != 0.5 || !p["repeat"].truthy() ||
		p["source"].i != 2 || finger["id"].i != 4 || finger["windowY"].floatValue() != 10 {
		t.Fatalf("unexpected gesture event: %v", event)
	}
	for _, bad := range []string{`null`, `{"offsetX":"bad"}`, `{"fingerList":[{},{},{},{},{},{},{},{},{},{},{}]}`} {
		if _, ok := gestureArgument(bad); ok {
			t.Fatalf("accepted malformed gesture: %s", bad)
		}
	}
}

func BenchmarkArkGestureDispatch(b *testing.B) {
	hap := compiledGestureHAP(b)
	for _, test := range []struct{ name, payload string }{{"valid", gestureMovePayload}, {"malformed", `{"offsetX":"bad"}`}} {
		b.Run(test.name, func(b *testing.B) {
			rt, err := NewRuntime(hap, "arkgestures.hap")
			if err != nil {
				b.Fatal(err)
			}
			ui := rt.ExportUI()
			pan := findTaskNode(&ui.Root, "Text", "Pan here")
			if pan == nil || pan.Gestures["update"] == "" {
				b.Fatalf("gesture sample failed: %s %s", ui.RenderMode, ui.Diagnostic)
			}
			var dst []byte
			b.ReportAllocs()
			for b.Loop() {
				rt.ApplyAction(pan.Gestures["update"], test.payload)
				dst, err = rt.AppendUIJSON(dst[:0])
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
