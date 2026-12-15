package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestIOSHardwareSensorsAndSpeechSynthesizer(t *testing.T) {
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, rt.OnTrap)
	vfs := NewVFS("")
	env := NewEnv(rt, vfs)
	env.RegisterFoundation()
	env.RegisterUIKit()
	env.RegisterMediaAndWeb()
	env.RegisterHardwareSensors()

	// CoreMotion: CMMotionManager accelerometer availability & live jitter data
	mmCls := rt.Classes["CMMotionManager"]
	if mmCls == nil {
		t.Fatalf("CMMotionManager class not registered")
	}
	mm := rt.AllocInstance(mmCls)
	mm = rt.CallObjC(mm, "init")
	if avail := rt.CallObjC(mm, "isAccelerometerAvailable"); avail == 0 {
		t.Fatalf("expected isAccelerometerAvailable == 1")
	}
	rt.CallObjC(mm, "startAccelerometerUpdates")
	if active := rt.CallObjC(mm, "isAccelerometerActive"); active == 0 {
		t.Fatalf("expected isAccelerometerActive == 1 after start")
	}
	accData := rt.CallObjC(mm, "accelerometerData")
	if accData == 0 {
		t.Fatalf("expected non-nil CMAccelerometerData")
	}

	// AVFoundation: AVSpeechSynthesizer speakUtterance:
	var ttsLogged bool
	env.OnLog = func(msg string) {
		if len(msg) > 0 && msg != "" {
			ttsLogged = true
		}
	}
	synthCls := rt.Classes["AVSpeechSynthesizer"]
	uttCls := rt.Classes["AVSpeechUtterance"]
	if synthCls == nil || uttCls == nil {
		t.Fatalf("AVSpeechSynthesizer / AVSpeechUtterance not registered")
	}
	utt := rt.CallObjC(uttCls.Addr, "speechUtteranceWithString:", rt.MakeNSString("Hello WasmAny"))
	synth := rt.CallObjC(rt.AllocInstance(synthCls), "init")
	rt.CallObjC(synth, "speakUtterance:", utt)
	if !ttsLogged {
		t.Fatalf("expected AVSpeechSynthesizer.speakUtterance: to emit TTS log")
	}

	// UIDevice & ASIdentifierManager (realistic IDFV / IDFA)
	devCls := rt.Classes["UIDevice"]
	curDev := rt.CallObjC(devCls.Addr, "currentDevice")
	if model := rt.GoString(rt.CallObjC(curDev, "model")); model == "" {
		t.Fatalf("expected realistic UIDevice.model")
	}
	if idfv := rt.CallObjC(curDev, "identifierForVendor"); idfv == 0 {
		t.Fatalf("expected non-nil identifierForVendor")
	}
}

func TestIOSDynamicLogicalViewportAndRelayout(t *testing.T) {
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, rt.OnTrap)
	vfs := NewVFS("")
	env := NewEnv(rt, vfs)
	env.RegisterFoundation()
	env.RegisterUIKit()

	// 1. Boot-time logical viewport (iPhone Duo Inner 626x890 @3x)
	env.SetLogicalViewport(626, 890, 3.0, false)
	screenCls := rt.Classes["UIScreen"]
	scr := rt.CallObjC(screenCls.Addr, "mainScreen")
	rt.CallObjC(scr, "bounds")
	_, _, bw, bh := rt.ReadRectRegs()
	if bw != 626 || bh != 890 {
		t.Fatalf("expected UIScreen.bounds 626x890, got %.0fx%.0f", bw, bh)
	}
	rt.CallObjC(scr, "nativeBounds")
	_, _, nw, nh := rt.ReadRectRegs()
	if nw != 1878 || nh != 2670 {
		t.Fatalf("expected UIScreen.nativeBounds 1878x2670, got %.0fx%.0f", nw, nh)
	}

	// 2. Responsive VC subclass verifying viewWillLayoutSubviews + viewDidLayoutSubviews on live resize
	willCount := 0
	didCount := 0
	uiUpdates := 0
	env.OnUIUpdate = func() { uiUpdates++ }
	rt.RegisterHostClass("TestResponsiveVC", "UIViewController")
	rt.AddMethod("TestResponsiveVC", "viewWillLayoutSubviews", func(rt *objc.Runtime, self uint64, sel string) {
		willCount++
	})
	rt.AddMethod("TestResponsiveVC", "viewDidLayoutSubviews", func(rt *objc.Runtime, self uint64, sel string) {
		didCount++
	})
	win := rt.AllocHostObj("UIWindow", nil)
	vc := rt.AllocHostObj("TestResponsiveVC", nil)
	rt.CallObjC(win, "setRootViewController:", vc)
	rt.CallObjC(win, "makeKeyAndVisible")

	// Resize to iPhone Duo Cover 466x678
	willCount, didCount, uiUpdates = 0, 0, 0
	env.SetLogicalViewport(466, 678, 3.0, true)
	if willCount != 1 || didCount != 1 || uiUpdates != 1 {
		t.Fatalf("expected relayout hooks + UIUpdate (1,1,1), got (%d,%d,%d)", willCount, didCount, uiUpdates)
	}
	snap := env.ExportUI()
	if snap.Root == nil || snap.Root.W != 466 || snap.Root.H != 678 {
		t.Fatalf("expected root snapshot 466x678 after resize, got %+v", snap.Root)
	}
}
