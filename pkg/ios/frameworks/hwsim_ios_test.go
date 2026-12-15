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
