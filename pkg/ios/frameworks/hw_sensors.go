package frameworks

import (
	"bytes"
	"encoding/binary"
	"math"
	"time"

	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

type iosMotionState struct {
	accelActive   bool
	gyroActive    bool
	motionActive  bool
	accelHandler  uint64
	gyroHandler   uint64
	motionHandler uint64
}

type iosLocMgrState struct {
	delegate uint64
	updating bool
}

// RegisterHardwareAndSensors wires dynamic realistic device identity, CoreMotion, CoreLocation,
// AVFoundation camera/microphone capture, AVSpeechSynthesizer, and WiFi CNCopyCurrentNetworkInfo.
func (e *Env) RegisterHardwareAndSensors() {
	rt := e.RT

	// Dynamic UIDevice overrides backed by e.HW
	rt.AddMethod("UIDevice", "systemName", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("iOS")
	})
	rt.AddMethod("UIDevice", "systemVersion", func(rt *objc.Runtime, self uint64, sel string) {
		version, _ := e.systemVersion()
		rt.CPU.X[0] = rt.MakeNSString(version)
	})
	rt.AddMethod("UIDevice", "model", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.HW.GetConfig().Device.IOSModel)
	})
	rt.AddMethod("UIDevice", "name", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.HW.GetConfig().Device.IOSDeviceName)
	})
	rt.AddMethod("UIDevice", "identifierForVendor", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSUUID", e.HW.GetConfig().Device.IDFV)
	})
	rt.AddMethod("UIDevice", "batteryLevel", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetS(0, float32(e.HW.GetConfig().Device.BatteryPct)/100.0)
	})
	rt.AddMethod("UIDevice", "batteryState", func(rt *objc.Runtime, self uint64, sel string) {
		if e.HW.GetConfig().Device.Charging {
			rt.CPU.X[0] = 2 // UIDeviceBatteryStateCharging
		} else {
			rt.CPU.X[0] = 1 // UIDeviceBatteryStateUnplugged
		}
	})

	// Dynamic ASIdentifierManager IDFA
	rt.AddMethod("ASIdentifierManager", "advertisingIdentifier", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSUUID", e.HW.GetConfig().Device.IDFA)
	})

	// Dynamic CTCarrier
	rt.AddMethod("CTCarrier", "carrierName", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.HW.GetConfig().Device.IOSCarrier)
	})
	rt.AddMethod("CTCarrier", "mobileCountryCode", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.HW.GetConfig().Device.IOSMCC)
	})
	rt.AddMethod("CTCarrier", "mobileNetworkCode", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.HW.GetConfig().Device.IOSMNC)
	})
	rt.AddMethod("CTCarrier", "isoCountryCode", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.HW.GetConfig().Device.CountryISO)
	})

	// SystemConfiguration / CaptiveNetwork: CNCopySupportedInterfaces & CNCopyCurrentNetworkInfo
	rt.RegisterSymbol("_CNCopySupportedInterfaces", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MakeNSArray([]uint64{rt.MakeNSString("en0")})
	})
	rt.RegisterSymbol("_CNCopyCurrentNetworkInfo", func(rt *objc.Runtime) {
		d := e.HW.GetConfig().Device
		dict := newNSDictData()
		dict.Set("SSID", rt.MakeNSString("SSID"), rt.MakeNSString(d.WifiSSID))
		dict.Set("BSSID", rt.MakeNSString("BSSID"), rt.MakeNSString(d.WifiBSSID))
		rt.CPU.X[0] = rt.AllocHostObj("NSDictionary", dict)
	})

	// ==================== CoreMotion (CMMotionManager / Accel / Gyro / Attitude / DeviceMotion) ====================
	rt.RegisterHostClass("CMMotionManager", "NSObject")
	rt.RegisterHostClass("CMLogItem", "NSObject")
	rt.RegisterHostClass("CMAccelerometerData", "CMLogItem")
	rt.RegisterHostClass("CMGyroData", "CMLogItem")
	rt.RegisterHostClass("CMDeviceMotion", "CMLogItem")
	rt.RegisterHostClass("CMAttitude", "NSObject")

	getMM := func(self uint64) *iosMotionState {
		if ho := rt.GetHostObj(self); ho != nil {
			if st, ok := ho.Data.(*iosMotionState); ok && st != nil {
				return st
			}
			st := &iosMotionState{}
			ho.Data = st
			return st
		}
		return &iosMotionState{}
	}
	for _, avail := range []string{"isAccelerometerAvailable", "isGyroAvailable", "isDeviceMotionAvailable", "isMagnetometerAvailable"} {
		rt.AddMethod("CMMotionManager", avail, func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	}
	rt.AddMethod("CMMotionManager", "isAccelerometerActive", func(rt *objc.Runtime, self uint64, sel string) {
		if getMM(self).accelActive {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("CMMotionManager", "isGyroActive", func(rt *objc.Runtime, self uint64, sel string) {
		if getMM(self).gyroActive {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("CMMotionManager", "isDeviceMotionActive", func(rt *objc.Runtime, self uint64, sel string) {
		if getMM(self).motionActive {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	for _, setInt := range []string{"setAccelerometerUpdateInterval:", "setGyroUpdateInterval:", "setDeviceMotionUpdateInterval:", "setMagnetometerUpdateInterval:"} {
		rt.AddMethod("CMMotionManager", setInt, func(rt *objc.Runtime, self uint64, sel string) {})
	}
	rt.AddMethod("CMMotionManager", "startAccelerometerUpdates", func(rt *objc.Runtime, self uint64, sel string) {
		getMM(self).accelActive = true
	})
	rt.AddMethod("CMMotionManager", "startGyroUpdates", func(rt *objc.Runtime, self uint64, sel string) {
		getMM(self).gyroActive = true
	})
	rt.AddMethod("CMMotionManager", "startDeviceMotionUpdates", func(rt *objc.Runtime, self uint64, sel string) {
		getMM(self).motionActive = true
	})
	rt.AddMethod("CMMotionManager", "startAccelerometerUpdatesToQueue:withHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		st := getMM(self)
		st.accelActive = true
		st.accelHandler = rt.CPU.X[3]
		e.motionMgrs = append(e.motionMgrs, st)
	})
	rt.AddMethod("CMMotionManager", "startGyroUpdatesToQueue:withHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		st := getMM(self)
		st.gyroActive = true
		st.gyroHandler = rt.CPU.X[3]
		e.motionMgrs = append(e.motionMgrs, st)
	})
	rt.AddMethod("CMMotionManager", "startDeviceMotionUpdatesToQueue:withHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		st := getMM(self)
		st.motionActive = true
		st.motionHandler = rt.CPU.X[3]
		e.motionMgrs = append(e.motionMgrs, st)
	})
	rt.AddMethod("CMMotionManager", "stopAccelerometerUpdates", func(rt *objc.Runtime, self uint64, sel string) {
		st := getMM(self)
		st.accelActive = false
		st.accelHandler = 0
	})
	rt.AddMethod("CMMotionManager", "stopGyroUpdates", func(rt *objc.Runtime, self uint64, sel string) {
		st := getMM(self)
		st.gyroActive = false
		st.gyroHandler = 0
	})
	rt.AddMethod("CMMotionManager", "stopDeviceMotionUpdates", func(rt *objc.Runtime, self uint64, sel string) {
		st := getMM(self)
		st.motionActive = false
		st.motionHandler = 0
	})

	rt.AddMethod("CMMotionManager", "accelerometerData", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.X[0] = rt.AllocHostObj("CMAccelerometerData", s)
	})
	rt.AddMethod("CMMotionManager", "gyroData", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.X[0] = rt.AllocHostObj("CMGyroData", s)
	})
	rt.AddMethod("CMMotionManager", "deviceMotion", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.X[0] = rt.AllocHostObj("CMDeviceMotion", s)
	})

	// ARM64 HFA return: CMAcceleration / CMRotationRate = struct { double x, y, z; } -> D0, D1, D2
	rt.AddMethod("CMAccelerometerData", "acceleration", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		if ho := rt.GetHostObj(self); ho != nil {
			if ss, ok := ho.Data.(hwsim.SensorSample); ok {
				s = ss
			}
		}
		// CoreMotion reports acceleration in G's (1 G = 9.80665 m/s^2)
		rt.CPU.SetD(0, float64(s.Accel[0])/9.80665)
		rt.CPU.SetD(1, float64(s.Accel[1])/9.80665)
		rt.CPU.SetD(2, float64(s.Accel[2])/9.80665)
	})
	rt.AddMethod("CMGyroData", "rotationRate", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		if ho := rt.GetHostObj(self); ho != nil {
			if ss, ok := ho.Data.(hwsim.SensorSample); ok {
				s = ss
			}
		}
		rt.CPU.SetD(0, float64(s.Gyro[0]))
		rt.CPU.SetD(1, float64(s.Gyro[1]))
		rt.CPU.SetD(2, float64(s.Gyro[2]))
	})
	rt.AddMethod("CMDeviceMotion", "gravity", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.SetD(0, float64(s.Gravity[0])/9.80665)
		rt.CPU.SetD(1, float64(s.Gravity[1])/9.80665)
		rt.CPU.SetD(2, float64(s.Gravity[2])/9.80665)
	})
	rt.AddMethod("CMDeviceMotion", "userAcceleration", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.SetD(0, float64(s.LinearAccel[0])/9.80665)
		rt.CPU.SetD(1, float64(s.LinearAccel[1])/9.80665)
		rt.CPU.SetD(2, float64(s.LinearAccel[2])/9.80665)
	})
	rt.AddMethod("CMDeviceMotion", "rotationRate", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.SetD(0, float64(s.Gyro[0]))
		rt.CPU.SetD(1, float64(s.Gyro[1]))
		rt.CPU.SetD(2, float64(s.Gyro[2]))
	})
	rt.AddMethod("CMDeviceMotion", "attitude", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("CMAttitude", e.HW.SampleSensors(time.Now()))
	})
	rt.AddMethod("CMAttitude", "pitch", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.SetD(0, float64(s.Orientation[1])*math.Pi/180.0)
	})
	rt.AddMethod("CMAttitude", "roll", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.SetD(0, float64(s.Orientation[2])*math.Pi/180.0)
	})
	rt.AddMethod("CMAttitude", "yaw", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.HW.SampleSensors(time.Now())
		rt.CPU.SetD(0, float64(s.Orientation[0])*math.Pi/180.0)
	})

	// ==================== CoreLocation (CLLocationManager / CLLocation / CLHeading) ====================
	rt.RegisterHostClass("CLLocationManager", "NSObject")
	rt.RegisterHostClass("CLLocation", "NSObject")
	rt.RegisterHostClass("CLHeading", "NSObject")

	getLM := func(self uint64) *iosLocMgrState {
		if ho := rt.GetHostObj(self); ho != nil {
			if st, ok := ho.Data.(*iosLocMgrState); ok && st != nil {
				return st
			}
			st := &iosLocMgrState{}
			ho.Data = st
			return st
		}
		return &iosLocMgrState{}
	}
	rt.AddClassMethod("CLLocationManager", "locationServicesEnabled", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddClassMethod("CLLocationManager", "authorizationStatus", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 4 // kCLAuthorizationStatusAuthorizedWhenInUse
	})
	rt.AddMethod("CLLocationManager", "authorizationStatus", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 4
	})
	rt.AddMethod("CLLocationManager", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		getLM(self).delegate = rt.CPU.X[2]
	})
	rt.AddMethod("CLLocationManager", "delegate", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getLM(self).delegate
	})
	rt.AddMethod("CLLocationManager", "location", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("CLLocation", e.HW.SampleLocation(time.Now()))
	})
	rt.AddMethod("CLLocationManager", "startUpdatingLocation", func(rt *objc.Runtime, self uint64, sel string) {
		st := getLM(self)
		st.updating = true
		e.locMgrs = append(e.locMgrs, self)
		if st.delegate != 0 {
			locObj := rt.AllocHostObj("CLLocation", e.HW.SampleLocation(time.Now()))
			arr := e.MakeNSArray([]uint64{locObj})
			del := st.delegate
			mgr := self
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{Fn: func() {
				rt.CallObjC(del, "locationManager:didUpdateLocations:", mgr, arr)
			}})
		}
	})
	rt.AddMethod("CLLocationManager", "stopUpdatingLocation", func(rt *objc.Runtime, self uint64, sel string) {
		getLM(self).updating = false
	})
	for _, m := range []string{"requestWhenInUseAuthorization", "requestAlwaysAuthorization", "setDesiredAccuracy:", "setDistanceFilter:", "startUpdatingHeading", "stopUpdatingHeading"} {
		rt.AddMethod("CLLocationManager", m, func(rt *objc.Runtime, self uint64, sel string) {})
	}
	// CLLocationCoordinate2D = struct { double latitude, longitude; } -> D0, D1
	rt.AddMethod("CLLocation", "coordinate", func(rt *objc.Runtime, self uint64, sel string) {
		loc := e.HW.SampleLocation(time.Now())
		if ho := rt.GetHostObj(self); ho != nil {
			if l, ok := ho.Data.(hwsim.LocationState); ok {
				loc = l
			}
		}
		rt.CPU.SetD(0, loc.Latitude)
		rt.CPU.SetD(1, loc.Longitude)
	})
	rt.AddMethod("CLLocation", "altitude", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, e.HW.SampleLocation(time.Now()).Altitude)
	})
	rt.AddMethod("CLLocation", "horizontalAccuracy", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, float64(e.HW.SampleLocation(time.Now()).Accuracy))
	})
	rt.AddMethod("CLLocation", "verticalAccuracy", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 4.0)
	})
	rt.AddMethod("CLLocation", "speed", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, float64(e.HW.SampleLocation(time.Now()).Speed))
	})
	rt.AddMethod("CLLocation", "course", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, float64(e.HW.SampleLocation(time.Now()).Bearing))
	})

	// ==================== AVFoundation Camera & Microphone & Speech ====================
	rt.RegisterHostClass("AVCaptureDevice", "NSObject")
	rt.RegisterHostClass("AVCaptureDeviceInput", "NSObject")
	rt.RegisterHostClass("AVCaptureSession", "NSObject")
	rt.RegisterHostClass("AVCaptureOutput", "NSObject")
	rt.RegisterHostClass("AVCaptureVideoDataOutput", "AVCaptureOutput")
	rt.RegisterHostClass("AVCaptureAudioDataOutput", "AVCaptureOutput")
	rt.RegisterHostClass("AVCapturePhotoOutput", "AVCaptureOutput")
	rt.RegisterHostClass("AVCaptureVideoPreviewLayer", "CALayer")
	rt.RegisterHostClass("AVAudioRecorder", "NSObject")
	rt.RegisterHostClass("AVSpeechSynthesizer", "NSObject")
	rt.RegisterHostClass("AVSpeechUtterance", "NSObject")
	rt.RegisterHostClass("AVSpeechSynthesisVoice", "NSObject")

	rt.AddClassMethod("AVCaptureDevice", "authorizationStatusForMediaType:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 3 // AVAuthorizationStatusAuthorized
	})
	rt.AddClassMethod("AVCaptureDevice", "requestAccessForMediaType:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		if blk := rt.CPU.X[3]; blk != 0 {
			rt.InvokeBlock(blk, 1)
		}
	})
	rt.AddClassMethod("AVCaptureDevice", "defaultDeviceWithMediaType:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVCaptureDevice", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddClassMethod("AVCaptureDevice", "devicesWithMediaType:", func(rt *objc.Runtime, self uint64, sel string) {
		dev := rt.AllocHostObj("AVCaptureDevice", rt.GoString(rt.CPU.X[2]))
		rt.CPU.X[0] = e.MakeNSArray([]uint64{dev})
	})
	rt.AddMethod("AVCaptureDevice", "uniqueID", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("com.apple.avfoundation.avcapturedevice.built-in_video:0")
	})
	rt.AddMethod("AVCaptureDevice", "localizedName", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("Back Wide Angle Camera")
	})
	rt.AddMethod("AVCaptureDevice", "position", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1 // AVCaptureDevicePositionBack
	})
	rt.AddClassMethod("AVCaptureDeviceInput", "deviceInputWithDevice:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVCaptureDeviceInput", rt.CPU.X[2])
	})
	rt.AddMethod("AVCaptureSession", "canAddInput:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("AVCaptureSession", "canAddOutput:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("AVCaptureSession", "startRunning", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			ho.Data = true
		}
	})
	rt.AddMethod("AVCaptureSession", "stopRunning", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			ho.Data = false
		}
	})
	rt.AddMethod("AVCaptureSession", "isRunning", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(bool); ok && b {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	for _, sm := range []string{"addInput:", "addOutput:", "beginConfiguration", "commitConfiguration", "setSessionPreset:"} {
		rt.AddMethod("AVCaptureSession", sm, func(rt *objc.Runtime, self uint64, sel string) {})
	}
	rt.AddClassMethod("AVCaptureVideoPreviewLayer", "layerWithSession:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVCaptureVideoPreviewLayer", rt.CPU.X[2])
	})
	rt.AddMethod("AVAudioRecorder", "initWithURL:settings:error:", func(rt *objc.Runtime, self uint64, sel string) {
		urlStr := ""
		if u := rt.CPU.X[2]; u != 0 {
			urlStr = rt.GoString(rt.CallObjC(u, "path"))
		}
		if ho := rt.GetHostObj(self); ho != nil {
			ho.Data = urlStr
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("AVAudioRecorder", "prepareToRecord", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("AVAudioRecorder", "record", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("AVAudioRecorder", "stop", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if p, ok := ho.Data.(string); ok && p != "" {
				samples := make([]int16, 16000)
				e.HW.ReadMicPCM16(samples)
				e.VFS.WriteFile(p, encodeIOSWAV16(samples, 16000))
			}
		}
	})
	rt.AddMethod("AVAudioRecorder", "averagePowerForChannel:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetS(0, -18.5)
	})
	rt.AddMethod("AVAudioSession", "recordPermission", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0x67726e74 // 'grnt' (AVAudioSessionRecordPermissionGranted)
	})
	rt.AddMethod("AVAudioSession", "requestRecordPermission:", func(rt *objc.Runtime, self uint64, sel string) {
		if blk := rt.CPU.X[2]; blk != 0 {
			rt.InvokeBlock(blk, 1)
		}
	})

	// AVSpeechSynthesizer / AVSpeechUtterance
	rt.AddClassMethod("AVSpeechUtterance", "speechUtteranceWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVSpeechUtterance", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddClassMethod("AVSpeechSynthesisVoice", "voiceWithLanguage:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVSpeechSynthesisVoice", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("AVSpeechSynthesizer", "speakUtterance:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if txt, ok := ho.Data.(string); ok {
				e.EmitLog("[tts] AVSpeechSynthesizer: " + txt)
			}
		}
	})
	for _, sm := range []string{"stopSpeakingAtBoundary:", "pauseSpeakingAtBoundary:", "continueSpeaking", "setDelegate:"} {
		rt.AddMethod("AVSpeechSynthesizer", sm, func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	}
}

// PumpSensors delivers periodic CoreMotion / CoreLocation updates to active iOS handlers.
func (e *Env) PumpSensors() {
	if e == nil || e.RT == nil || e.HW == nil {
		return
	}
	now := time.Now()
	if len(e.motionMgrs) > 0 {
		s := e.HW.SampleSensors(now)
		for _, mm := range e.motionMgrs {
			if mm.accelActive && mm.accelHandler != 0 {
				obj := e.RT.AllocHostObj("CMAccelerometerData", s)
				e.RT.InvokeBlock(mm.accelHandler, obj, 0)
			}
			if mm.gyroActive && mm.gyroHandler != 0 {
				obj := e.RT.AllocHostObj("CMGyroData", s)
				e.RT.InvokeBlock(mm.gyroHandler, obj, 0)
			}
			if mm.motionActive && mm.motionHandler != 0 {
				obj := e.RT.AllocHostObj("CMDeviceMotion", s)
				e.RT.InvokeBlock(mm.motionHandler, obj, 0)
			}
		}
	}
}

func encodeIOSWAV16(samples []int16, sampleRate int) []byte {
	dataSize := len(samples) * 2
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	for _, s := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}
