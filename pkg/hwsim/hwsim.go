package hwsim

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
	"sync"
	"time"
)

// DeviceProfile describes a realistic physical Android / iOS device identity.
type DeviceProfile struct {
	// Android identity
	Brand          string `json:"brand"`
	Manufacturer   string `json:"manufacturer"`
	Model          string `json:"model"`
	Device         string `json:"device"`
	Product        string `json:"product"`
	Hardware       string `json:"hardware"`
	Board          string `json:"board"`
	Fingerprint    string `json:"fingerprint"`
	BuildTags      string `json:"buildTags"`
	BuildType      string `json:"buildType"`
	BuildID        string `json:"buildId"`
	AndroidVersion string `json:"androidVersion"`
	SDKInt         int    `json:"sdkInt"`
	SecurityPatch  string `json:"securityPatch"`
	Bootloader     string `json:"bootloader"`
	RadioVersion   string `json:"radioVersion"`
	AndroidID      string `json:"androidId"`
	IMEI           string `json:"imei"`
	IMSI           string `json:"imsi"`
	GAID           string `json:"gaid"`
	CarrierName    string `json:"carrierName"`
	SimOperator    string `json:"simOperator"`
	CountryISO     string `json:"countryIso"`
	Language       string `json:"language"`
	Timezone       string `json:"timezone"`

	// iOS identity
	IOSModel         string `json:"iosModel"`
	IOSMachine       string `json:"iosMachine"`
	IOSVersion       string `json:"iosVersion"`
	IOSDeviceName    string `json:"iosDeviceName"`
	IDFA             string `json:"idfa"`
	IDFV             string `json:"idfv"`
	IOSCarrier       string `json:"iosCarrier"`
	IOSMCC           string `json:"iosMcc"`
	IOSMNC           string `json:"iosMnc"`

	// WiFi & Network
	WifiSSID      string `json:"wifiSsid"`
	WifiBSSID     string `json:"wifiBssid"`
	WifiIP        string `json:"wifiIp"`
	WifiLinkSpeed int    `json:"wifiLinkSpeed"`
	WifiRSSI      int    `json:"wifiRssi"`

	// Clean non-rooted / non-emulator security posture
	HideRootAndEmulator bool   `json:"hideRootAndEmulator"`
	BatteryPct          int    `json:"batteryPct"`
	Charging            bool   `json:"charging"`
	ColorScheme         string `json:"colorScheme,omitempty"` // "dark" | "light"
}

// LocationState describes simulated or passed-through GPS coordinates.
type LocationState struct {
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	Altitude       float64 `json:"altitude"`
	Accuracy       float32 `json:"accuracy"`
	Speed          float32 `json:"speed"`
	Bearing        float32 `json:"bearing"`
	EnableGPSDrift bool    `json:"enableGpsDrift"`
	Passthrough    bool    `json:"passthrough"`
}

// MotionConfig controls simulated orientation/sensors and natural human-hand micro-jitter.
type MotionConfig struct {
	PitchDeg         float64 `json:"pitchDeg"`         // -180..180 (portrait handheld ~ +62 deg)
	RollDeg          float64 `json:"rollDeg"`          // -180..180
	YawDeg           float64 `json:"yawDeg"`           // 0..360 (compass heading)
	HandJitter       bool    `json:"handJitter"`       // realistic human hand micro-tremor
	JitterAmplitude  float64 `json:"jitterAmplitude"`  // 0.0..3.0 (1.0 = realistic handheld)
	LightLux         float32 `json:"lightLux"`         // ambient light sensor (lux)
	ProximityNear    bool    `json:"proximityNear"`    // true => 0 cm, false => 5 cm
	Passthrough      bool    `json:"passthrough"`      // true => use external real sensor readings
	ShakeUntilUnixMs int64   `json:"shakeUntilUnixMs"` // transient shake impulse
}

// MediaConfig controls Camera & Microphone simulation vs physical hardware capture.
type MediaConfig struct {
	CameraMode    string `json:"cameraMode"`    // "simulated" | "physical" | "custom"
	MicMode       string `json:"micMode"`       // "simulated" | "physical" | "custom"
	CameraFacing  string `json:"cameraFacing"`  // "back" | "front"
	CameraWidth   int    `json:"cameraWidth"`
	CameraHeight  int    `json:"cameraHeight"`
	MicSampleRate int    `json:"micSampleRate"`
	MicToneHz     float64 `json:"micToneHz"`
}

// SensorSample is a single point-in-time reading of all standard motion & environment sensors.
type SensorSample struct {
	TimestampNs int64      `json:"timestampNs"`
	Accel       [3]float32 `json:"accel"`       // m/s^2 (includes gravity + tremor)
	Gravity     [3]float32 `json:"gravity"`     // m/s^2
	LinearAccel [3]float32 `json:"linearAccel"` // m/s^2
	Gyro        [3]float32 `json:"gyro"`        // rad/s
	Magnet      [3]float32 `json:"magnet"`      // uT
	RotationVec [4]float32 `json:"rotationVec"` // quaternion (x, y, z, w)
	Orientation [3]float32 `json:"orientation"` // azimuth(deg), pitch(deg), roll(deg)
	LightLux    float32    `json:"lightLux"`
	ProximityCm float32    `json:"proximityCm"`
	PressureHPa float32    `json:"pressureHpa"`
}

// Config is the full JSON-serializable snapshot shared with the UI control panel and mobile shells.
type Config struct {
	Device   DeviceProfile `json:"device"`
	Location LocationState `json:"location"`
	Motion   MotionConfig  `json:"motion"`
	Media    MediaConfig   `json:"media"`
}

// ProcMapEntry records a loaded shared library mapping for /proc/self/maps.
type ProcMapEntry struct {
	Start  uint64
	End    uint64
	Offset uint64
	Perms  string
	Path   string
}

// State holds live thread-safe hardware/device simulation state plus optional real hardware feeds.
type State struct {
	mu       sync.RWMutex
	cfg      Config
	startAt  time.Time
	appPkg   string
	procMaps []ProcMapEntry

	// External real sensor passthrough (populated by browser DeviceMotion or native Android/iOS host)
	extSensorValid bool
	extSensor      SensorSample

	// External camera JPEG/RGBA frame & microphone PCM16 ring buffer (from webcam/custom file/native shell)
	cameraJPEG   []byte
	cameraRGBA   []byte
	cameraW      int
	cameraH      int
	micPCM16     []int16
	micReadPos   int
	micPhase     float64
	frameCounter uint64
}

// DefaultConfig returns a realistic, clean, non-rooted flagship Android + iOS hardware profile.
func DefaultConfig() Config {
	return Config{
		Device: DeviceProfile{
			Brand:               "google",
			Manufacturer:        "Google",
			Model:               "Pixel 8 Pro",
			Device:              "husky",
			Product:             "husky",
			Hardware:            "husky",
			Board:               "husky",
			Fingerprint:         "google/husky/husky:14/AP2A.240805.005/12025142:user/release-keys",
			BuildTags:           "release-keys",
			BuildType:           "user",
			BuildID:             "AP2A.240805.005",
			AndroidVersion:      "14",
			SDKInt:              34,
			SecurityPatch:       "2024-08-05",
			Bootloader:          "ripcurrent-14.4-11805411",
			RadioVersion:        "g5300q-240308-240528-B-11898727",
			AndroidID:           "9f3a8c21e4b760d5",
			IMEI:                "358240051111110",
			IMSI:                "525010123456789",
			GAID:                "38400000-8cf0-11bd-b23e-10b96e40000d",
			CarrierName:         "Singtel",
			SimOperator:         "52501",
			CountryISO:          "sg",
			Language:            "en-SG",
			Timezone:            "Asia/Singapore",
			IOSModel:            "iPhone",
			IOSMachine:          "iPhone16,1",
			IOSVersion:          "17.6.1",
			IOSDeviceName:       "iPhone",
			IDFA:                "A1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D",
			IDFV:                "7E8F9A0B-1C2D-4E3F-9A8B-7C6D5E4F3A2B",
			IOSCarrier:          "Singtel",
			IOSMCC:              "525",
			IOSMNC:              "01",
			WifiSSID:            "HomeWiFi-5G",
			WifiBSSID:           "a4:2b:8c:19:4e:f2",
			WifiIP:              "192.168.1.108",
			WifiLinkSpeed:       866,
			WifiRSSI:            -52,
			HideRootAndEmulator: true,
			BatteryPct:          87,
			Charging:            false,
			ColorScheme:         "dark",
		},
		Location: LocationState{
			Latitude:       1.2834, // Marina Bay, Singapore
			Longitude:      103.8607,
			Altitude:       15.0,
			Accuracy:       6.5,
			Speed:          0.0,
			Bearing:        0.0,
			EnableGPSDrift: true,
			Passthrough:    false,
		},
		Motion: MotionConfig{
			PitchDeg:        58.0, // Natural handheld portrait viewing angle
			RollDeg:         -1.8,
			YawDeg:          124.0,
			HandJitter:      true,
			JitterAmplitude: 1.0,
			LightLux:        320.0,
			ProximityNear:   false,
			Passthrough:     false,
		},
		Media: MediaConfig{
			CameraMode:    "simulated",
			MicMode:       "simulated",
			CameraFacing:  "back",
			CameraWidth:   640,
			CameraHeight:  480,
			MicSampleRate: 16000,
			MicToneHz:     440.0,
		},
	}
}

func New() *State {
	return &State{
		cfg:     DefaultConfig(),
		startAt: time.Now(),
	}
}

func (s *State) SetAppPackage(pkg string) {
	s.mu.Lock()
	s.appPkg = pkg
	s.mu.Unlock()
}

func (s *State) AppPackage() string {
	s.mu.RLock()
	p := s.appPkg
	s.mu.RUnlock()
	if p == "" {
		return "app.wasmany.sandbox"
	}
	return p
}

// AddProcMap registers a loaded ELF/shared-library memory region in /proc/self/maps.
func (s *State) AddProcMap(start, end uint64, perms, path string) {
	s.AddProcMapWithOffset(start, end, 0, perms, path)
}

// AddProcMapWithOffset registers a loaded ELF PT_LOAD memory region with its file offset in /proc/self/maps.
func (s *State) AddProcMapWithOffset(start, end, offset uint64, perms, path string) {
	if end <= start || path == "" {
		return
	}
	if perms == "" {
		perms = "r-xp"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.procMaps {
		if s.procMaps[i].Start == start && s.procMaps[i].Path == path {
			s.procMaps[i].End = end
			s.procMaps[i].Offset = offset
			s.procMaps[i].Perms = perms
			return
		}
	}
	s.procMaps = append(s.procMaps, ProcMapEntry{
		Start:  start,
		End:    end,
		Offset: offset,
		Perms:  perms,
		Path:   path,
	})
}

func (s *State) GetConfig() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *State) SetConfig(c Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Device.Brand != "" {
		s.cfg.Device = c.Device
	}
	s.cfg.Location = c.Location
	s.cfg.Motion = c.Motion
	if c.Media.CameraWidth <= 0 {
		c.Media.CameraWidth = 640
	}
	if c.Media.CameraHeight <= 0 {
		c.Media.CameraHeight = 480
	}
	if c.Media.MicSampleRate <= 0 {
		c.Media.MicSampleRate = 16000
	}
	if c.Media.CameraMode == "" {
		c.Media.CameraMode = "simulated"
	}
	if c.Media.MicMode == "" {
		c.Media.MicMode = "simulated"
	}
	s.cfg.Media = c.Media
}

// UpdatePartial merges non-zero/provided sections from a JSON update.
func (s *State) UpdateDevice(d DeviceProfile) {
	s.mu.Lock()
	if d.ColorScheme == "" {
		d.ColorScheme = s.cfg.Device.ColorScheme
	}
	if d.ColorScheme == "" {
		d.ColorScheme = "dark"
	}
	s.cfg.Device = d
	s.mu.Unlock()
}

// IsDarkMode returns true when the simulated OS color scheme is dark (default).
func (s *State) IsDarkMode() bool {
	if s == nil {
		return true
	}
	s.mu.RLock()
	cs := s.cfg.Device.ColorScheme
	s.mu.RUnlock()
	return !strings.EqualFold(strings.TrimSpace(cs), "light")
}

func (s *State) UpdateLocation(loc LocationState) {
	s.mu.Lock()
	s.cfg.Location = loc
	s.mu.Unlock()
}

func (s *State) UpdateMotion(m MotionConfig) {
	s.mu.Lock()
	s.cfg.Motion = m
	s.mu.Unlock()
}

func (s *State) UpdateMedia(m MediaConfig) {
	s.mu.Lock()
	if m.CameraWidth <= 0 {
		m.CameraWidth = s.cfg.Media.CameraWidth
	}
	if m.CameraHeight <= 0 {
		m.CameraHeight = s.cfg.Media.CameraHeight
	}
	if m.MicSampleRate <= 0 {
		m.MicSampleRate = s.cfg.Media.MicSampleRate
	}
	s.cfg.Media = m
	s.mu.Unlock()
}

// TriggerShake injects a realistic 650ms handheld shake gesture.
func (s *State) TriggerShake() {
	s.mu.Lock()
	s.cfg.Motion.ShakeUntilUnixMs = time.Now().Add(650 * time.Millisecond).UnixMilli()
	s.mu.Unlock()
}

// PushHardwareSensor ingests real sensor readings from browser DeviceMotion/Orientation or native mobile shells.
func (s *State) PushHardwareSensor(sample SensorSample) {
	s.mu.Lock()
	if sample.TimestampNs == 0 {
		sample.TimestampNs = time.Now().UnixNano()
	}
	s.extSensor = sample
	s.extSensorValid = true
	s.mu.Unlock()
}

// PushCameraFrame ingests a live frame (JPEG and/or RGBA) from webcam, custom video, or native camera passthrough.
func (s *State) PushCameraFrame(jpegBytes, rgbaBytes []byte, width, height int) {
	s.mu.Lock()
	if len(jpegBytes) > 0 {
		s.cameraJPEG = append(s.cameraJPEG[:0], jpegBytes...)
	}
	if len(rgbaBytes) > 0 {
		s.cameraRGBA = append(s.cameraRGBA[:0], rgbaBytes...)
	}
	if width > 0 && height > 0 {
		s.cameraW = width
		s.cameraH = height
	}
	s.mu.Unlock()
}

// PushMicPCM16 appends live PCM16 mono audio samples from microphone or custom audio file.
func (s *State) PushMicPCM16(samples []int16) {
	if len(samples) == 0 {
		return
	}
	s.mu.Lock()
	// Keep at most ~2 seconds buffered (32000 samples @ 16kHz)
	const maxBuf = 48000
	s.micPCM16 = append(s.micPCM16, samples...)
	if len(s.micPCM16) > maxBuf {
		drop := len(s.micPCM16) - maxBuf
		s.micPCM16 = s.micPCM16[drop:]
		s.micReadPos -= drop
		if s.micReadPos < 0 {
			s.micReadPos = 0
		}
	}
	s.mu.Unlock()
}

// SampleLocation returns current GPS coordinates with optional realistic handheld GPS drift.
func (s *State) SampleLocation(now time.Time) LocationState {
	s.mu.RLock()
	loc := s.cfg.Location
	t := now.Sub(s.startAt).Seconds()
	s.mu.RUnlock()

	if loc.EnableGPSDrift && !loc.Passthrough {
		// Realistic ~1.5m wandering GPS drift (multi-frequency slow oscillation)
		dLat := 0.000008*math.Sin(t*0.17) + 0.000005*math.Cos(t*0.41+1.1)
		dLng := 0.000009*math.Cos(t*0.13+0.7) + 0.000004*math.Sin(t*0.37)
		loc.Latitude += dLat
		loc.Longitude += dLng
		loc.Altitude += 0.35 * math.Sin(t*0.11)
		acc := loc.Accuracy + float32(0.8*math.Sin(t*0.23))
		if acc < 3.0 {
			acc = 3.0
		}
		loc.Accuracy = acc
	}
	return loc
}

// SampleSensors returns physically plausible accelerometer, gyroscope, gravity, magnetometer,
// rotation vector, light, proximity, and pressure readings with realistic human-hand tremor.
func (s *State) SampleSensors(now time.Time) SensorSample {
	s.mu.RLock()
	m := s.cfg.Motion
	extOk := s.extSensorValid
	ext := s.extSensor
	t := now.Sub(s.startAt).Seconds()
	s.mu.RUnlock()

	if m.Passthrough && extOk {
		ext.TimestampNs = now.UnixNano()
		return ext
	}

	amp := m.JitterAmplitude
	if !m.HandJitter {
		amp = 0
	} else if amp <= 0 {
		amp = 1.0
	}

	// Physiological handheld micro-motion:
	// - Breathing / posture drift (~0.28Hz - 0.75Hz)
	// - Natural wrist sway (~1.9Hz - 2.7Hz)
	// - Physiological hand tremor (~7.4Hz - 11.3Hz)
	pitchJitterDeg := amp * (0.45*math.Sin(t*1.76) + 0.22*math.Sin(t*4.91+0.8) + 0.08*math.Sin(t*47.2+1.3))
	rollJitterDeg := amp * (0.38*math.Cos(t*1.43+0.4) + 0.19*math.Sin(t*5.63+2.1) + 0.07*math.Cos(t*53.8+0.5))
	yawJitterDeg := amp * (0.30*math.Sin(t*1.12+1.7) + 0.14*math.Cos(t*3.87+0.3))

	pitchRad := (m.PitchDeg + pitchJitterDeg) * math.Pi / 180.0
	rollRad := (m.RollDeg + rollJitterDeg) * math.Pi / 180.0
	yawRad := (m.YawDeg + yawJitterDeg) * math.Pi / 180.0

	const g = 9.80665
	// Device frame gravity (Android convention: X right, Y up, Z out of screen)
	gx := -g * math.Sin(rollRad) * math.Cos(pitchRad)
	gy := g * math.Sin(pitchRad)
	gz := g * math.Cos(pitchRad) * math.Cos(rollRad)

	// Linear acceleration micro-tremor (m/s^2)
	linX := amp * (0.032*math.Sin(t*14.7+0.2) + 0.021*math.Cos(t*31.3+1.4) + 0.015*math.Sin(t*68.1))
	linY := amp * (0.035*math.Cos(t*12.9+0.9) + 0.024*math.Sin(t*29.1+2.2) + 0.014*math.Cos(t*71.4))
	linZ := amp * (0.041*math.Sin(t*16.2+1.8) + 0.026*math.Cos(t*34.7+0.5) + 0.018*math.Sin(t*62.9))

	// Angular velocity (rad/s) = approximate derivative of handheld tremor
	gyroX := amp * (0.014*math.Cos(t*1.76) + 0.019*math.Cos(t*4.91+0.8) + 0.012*math.Cos(t*47.2+1.3))
	gyroY := amp * (-0.012*math.Sin(t*1.43+0.4) + 0.018*math.Cos(t*5.63+2.1) - 0.011*math.Sin(t*53.8+0.5))
	gyroZ := amp * (0.009*math.Cos(t*1.12+1.7) - 0.010*math.Sin(t*3.87+0.3) + 0.007*math.Sin(t*39.4))

	// Active shake gesture impulse
	if m.ShakeUntilUnixMs > now.UnixMilli() {
		shakePhase := t * 28.0
		linX += 11.5 * math.Sin(shakePhase)
		linY += 7.2 * math.Cos(shakePhase*1.15)
		linZ += 5.4 * math.Sin(shakePhase*0.85+0.7)
		gyroX += 3.2 * math.Cos(shakePhase)
		gyroY += 4.1 * math.Sin(shakePhase*1.2)
		gyroZ += 2.6 * math.Cos(shakePhase*0.9)
	}

	// Geomagnetic field (~44 uT) rotated roughly into device frame
	magX := 22.0*math.Sin(yawRad) + amp*0.18*math.Sin(t*3.1)
	magY := 28.0*math.Cos(yawRad)*math.Cos(pitchRad) + 34.0*math.Sin(pitchRad) + amp*0.16*math.Cos(t*2.7)
	magZ := -34.0*math.Cos(pitchRad) + 18.0*math.Sin(pitchRad) + amp*0.21*math.Sin(t*3.9)

	// Euler -> Quaternion (x, y, z, w)
	cy, sy := math.Cos(yawRad*0.5), math.Sin(yawRad*0.5)
	cp, sp := math.Cos(pitchRad*0.5), math.Sin(pitchRad*0.5)
	cr, sr := math.Cos(rollRad*0.5), math.Sin(rollRad*0.5)
	qw := cr*cp*cy + sr*sp*sy
	qx := sr*cp*cy - cr*sp*sy
	qy := cr*sp*cy + sr*cp*sy
	qz := cr*cp*sy - sr*sp*cy

	prox := float32(5.0)
	if m.ProximityNear {
		prox = 0.0
	}
	lux := m.LightLux
	if lux <= 0 {
		lux = 320.0
	}
	lux += float32(amp * 2.5 * math.Sin(t*0.9))
	if lux < 0 {
		lux = 0
	}

	return SensorSample{
		TimestampNs: now.UnixNano(),
		Accel:       [3]float32{float32(gx + linX), float32(gy + linY), float32(gz + linZ)},
		Gravity:     [3]float32{float32(gx), float32(gy), float32(gz)},
		LinearAccel: [3]float32{float32(linX), float32(linY), float32(linZ)},
		Gyro:        [3]float32{float32(gyroX), float32(gyroY), float32(gyroZ)},
		Magnet:      [3]float32{float32(magX), float32(magY), float32(magZ)},
		RotationVec: [4]float32{float32(qx), float32(qy), float32(qz), float32(qw)},
		Orientation: [3]float32{float32(m.YawDeg + yawJitterDeg), float32(m.PitchDeg + pitchJitterDeg), float32(m.RollDeg + rollJitterDeg)},
		LightLux:    lux,
		ProximityCm: prox,
		PressureHPa: float32(1013.25 + 0.04*math.Sin(t*0.2)),
	}
}

// CaptureCameraJPEG returns the latest physical/custom JPEG frame, or synthesizes a dynamic test-pattern JPEG.
func (s *State) CaptureCameraJPEG() []byte {
	s.mu.Lock()
	mode := s.cfg.Media.CameraMode
	w, h := s.cfg.Media.CameraWidth, s.cfg.Media.CameraHeight
	if w <= 0 {
		w = 320
	}
	if h <= 0 {
		h = 240
	}
	if mode != "simulated" && len(s.cameraJPEG) > 0 {
		cp := make([]byte, len(s.cameraJPEG))
		copy(cp, s.cameraJPEG)
		s.mu.Unlock()
		return cp
	}
	s.frameCounter++
	fc := s.frameCounter
	facing := s.cfg.Media.CameraFacing
	s.mu.Unlock()

	if w > 640 {
		w = 640
	}
	if h > 480 {
		h = 480
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bars := [7]color.RGBA{
		{235, 235, 235, 255},
		{235, 235, 16, 255},
		{16, 235, 235, 255},
		{16, 235, 16, 255},
		{235, 16, 235, 255},
		{235, 16, 16, 255},
		{16, 16, 235, 255},
	}
	shift := int((fc * 7) % uint64(w))
	if facing == "front" {
		shift = w - shift
	}
	barW := w / len(bars)
	if barW < 1 {
		barW = 1
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := bars[((x+shift)/barW)%len(bars)]
			// Subtle moving scanline + center crosshair target
			if (y+int(fc*3))%32 == 0 {
				c.R = uint8(int(c.R) * 3 / 4)
				c.G = uint8(int(c.G) * 3 / 4)
				c.B = uint8(int(c.B) * 3 / 4)
			}
			dx, dy := x-w/2, y-h/2
			if dx*dx+dy*dy < 26*26 && dx*dx+dy*dy > 20*20 {
				c = color.RGBA{255, 255, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 78})
	return buf.Bytes()
}

// ReadMicPCM16 fills dst with PCM16 mono samples (from physical/custom stream if present, else synthetic waveform).
func (s *State) ReadMicPCM16(dst []int16) int {
	if len(dst) == 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Media.MicMode != "simulated" && s.micReadPos < len(s.micPCM16) {
		n := copy(dst, s.micPCM16[s.micReadPos:])
		s.micReadPos += n
		if s.micReadPos >= len(s.micPCM16) {
			s.micPCM16 = s.micPCM16[:0]
			s.micReadPos = 0
		}
		if n == len(dst) {
			return n
		}
		// Pad remainder with quiet ambient noise floor
		for i := n; i < len(dst); i++ {
			dst[i] = int16(18 * math.Sin(s.micPhase*0.3))
			s.micPhase += 0.17
		}
		return len(dst)
	}

	sr := float64(s.cfg.Media.MicSampleRate)
	if sr <= 0 {
		sr = 16000
	}
	freq := s.cfg.Media.MicToneHz
	if freq <= 0 {
		freq = 440.0
	}
	step := 2.0 * math.Pi * freq / sr
	for i := range dst {
		// Voice-like modulated gentle tone + ambient room floor
		env := 0.35 + 0.25*math.Sin(s.micPhase*0.008)
		sample := env*2600.0*math.Sin(s.micPhase) + 600.0*math.Sin(s.micPhase*2.0) + 24.0*math.Sin(s.micPhase*7.3)
		dst[i] = int16(sample)
		s.micPhase += step
	}
	if s.micPhase > 1e9 {
		s.micPhase = math.Mod(s.micPhase, 2*math.Pi)
	}
	return len(dst)
}

// ReadMicBytes fills dst with little-endian PCM16 bytes.
func (s *State) ReadMicBytes(dst []byte) int {
	nSamples := len(dst) / 2
	if nSamples <= 0 {
		return 0
	}
	tmp := make([]int16, nSamples)
	got := s.ReadMicPCM16(tmp)
	for i := 0; i < got; i++ {
		binary.LittleEndian.PutUint16(dst[i*2:], uint16(tmp[i]))
	}
	return got * 2
}

// AndroidSystemProperty returns realistic clean Android system properties consistent with DeviceProfile.
func (s *State) AndroidSystemProperty(key string) (string, bool) {
	d := s.GetConfig().Device
	switch key {
	case "ro.build.version.release", "ro.build.version.release_or_codename":
		return d.AndroidVersion, true
	case "ro.build.version.sdk":
		return intToStr(d.SDKInt), true
	case "ro.build.version.security_patch":
		return d.SecurityPatch, true
	case "ro.build.id", "ro.build.display.id":
		return d.BuildID, true
	case "ro.build.fingerprint", "ro.vendor.build.fingerprint", "ro.system.build.fingerprint", "ro.bootimage.build.fingerprint":
		return d.Fingerprint, true
	case "ro.build.tags":
		return d.BuildTags, true
	case "ro.build.type":
		return d.BuildType, true
	case "ro.product.brand", "ro.product.system.brand", "ro.product.vendor.brand":
		return d.Brand, true
	case "ro.product.manufacturer", "ro.product.system.manufacturer", "ro.product.vendor.manufacturer":
		return d.Manufacturer, true
	case "ro.product.model", "ro.product.system.model", "ro.product.vendor.model":
		return d.Model, true
	case "ro.product.device", "ro.product.system.device", "ro.product.vendor.device":
		return d.Device, true
	case "ro.product.name", "ro.product.system.name":
		return d.Product, true
	case "ro.hardware", "ro.boot.hardware":
		return d.Hardware, true
	case "ro.hardware.egl", "ro.hardware.vulkan":
		return "mali", true
	case "ro.board.platform":
		return d.Board, true
	case "ro.opengles.version":
		return "196610", true
	case "ro.product.board":
		return d.Board, true
	case "ro.bootloader", "ro.boot.bootloader":
		return d.Bootloader, true
	case "gsm.version.baseband":
		return d.RadioVersion, true
	case "ro.product.cpu.abi":
		return "arm64-v8a", true
	case "ro.product.cpu.abilist":
		return "arm64-v8a,armeabi-v7a,armeabi", true
	case "ro.product.cpu.abilist64":
		return "arm64-v8a", true
	case "ro.product.cpu.abilist32":
		return "armeabi-v7a,armeabi", true
	case "persist.sys.timezone":
		return d.Timezone, true
	case "persist.sys.locale", "ro.product.locale":
		return d.Language, true
	case "gsm.operator.alpha", "gsm.sim.operator.alpha":
		return d.CarrierName, true
	case "gsm.operator.numeric", "gsm.sim.operator.numeric":
		return d.SimOperator, true
	case "gsm.operator.iso-country", "gsm.sim.operator.iso-country":
		return d.CountryISO, true
	case "gsm.sim.state":
		return "READY", true
	// Security / Anti-Root / Anti-Emulator clean properties
	case "ro.debuggable":
		return "0", true
	case "ro.secure":
		return "1", true
	case "ro.adb.secure":
		return "1", true
	// Note: ro.kernel.qemu, ro.boot.qemu, init.svc.qemu-props, and ro.hardware.virtual_device
	// are intentionally omitted on physical Android hardware (__system_property_find == NULL, len == 0).
	case "ro.boot.verifiedbootstate":
		return "green", true
	case "ro.boot.flash.locked":
		return "1", true
	case "ro.boot.vbmeta.device_state":
		return "locked", true
	case "ro.boot.warranty_bit", "ro.warranty_bit":
		return "0", true
	case "service.adb.root", "persist.sys.usb.config":
		if key == "service.adb.root" {
			return "0", true
		}
		return "none", true
	case "ro.crypto.state":
		return "encrypted", true
	case "ro.crypto.type":
		return "file", true
	}
	return "", false
}

// IsSensitiveRootOrEmulatorPath returns true if a path is commonly probed by root/jailbreak/emulator/hook detectors.
func IsSensitiveRootOrEmulatorPath(p string) bool {
	lp := strings.ToLower(p)
	for _, needle := range []string{
		"/su", "superuser", "magisk", "busybox", "xposed", "edxposed", "lsposed",
		"frida", "substrate", "cydia", "sileo", "zebra", "substitute", "ellekit",
		"qemu_pipe", "qemu-props", "goldfish", "ranchu", "genymotion", "nox", "bluestacks",
		"/etc/apt", "/private/var/lib/apt", "/usr/sbin/sshd", "/bin/bash",
		"/system/app/superuser", "/sbin/.magisk", "/data/adb/magisk", "/data/adb/ksu",
	} {
		if strings.Contains(lp, needle) {
			return true
		}
	}
	return false
}

// SyntheticProcFile returns realistic clean Linux /proc and /system/build.prop files for native/Java probes.
func (s *State) SyntheticProcFile(p string) ([]byte, bool) {
	d := s.GetConfig().Device
	// Normalize /proc/<pid>/<leaf> -> /proc/self/<leaf> and /proc/self/task/<tid>/<leaf>
	taskTid := "4821"
	if strings.HasPrefix(p, "/proc/") {
		rest := p[len("/proc/"):]
		if slash := strings.IndexByte(rest, '/'); slash > 0 {
			pidPart := rest[:slash]
			allDigits := true
			for i := 0; i < len(pidPart); i++ {
				if pidPart[i] < '0' || pidPart[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				p = "/proc/self/" + rest[slash+1:]
			}
		}
	}
	if strings.HasPrefix(p, "/proc/self/task/") {
		rest := p[len("/proc/self/task/"):]
		if slash := strings.IndexByte(rest, '/'); slash > 0 {
			tidPart := rest[:slash]
			allDigits := true
			for i := 0; i < len(tidPart); i++ {
				if tidPart[i] < '0' || tidPart[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				taskTid = tidPart
				p = "/proc/self/" + rest[slash+1:]
			}
		}
	}
	switch p {
	case "/proc/self/stat", "/proc/thread-self/stat":
		procName := s.AppPackage()
		if procName == "" {
			procName = "app_process64"
		}
		if len(procName) > 15 {
			procName = procName[len(procName)-15:]
		}
		// Standard 52-field Linux /proc/[pid]/stat line (state='R', ppid=1024, pgrp=1024, session=0, tpgid=-1, starttime=420 < uptime).
		return []byte(taskTid + " (" + procName + ") R 1024 1024 0 0 -1 1077936448 1240 0 8 0 42 12 0 0 20 0 12 0 420 1610612736 32768 18446744073709551615 1 1 0 0 0 0 0 4096 1098907648 0 0 0 17 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n"), true
	case "/proc/uptime":
		return []byte("18.42 64.10\n"), true
	case "/proc/self/wchan", "/proc/thread-self/wchan":
		return []byte("0\n"), true
	case "/proc/self/comm", "/proc/thread-self/comm":
		procName := s.AppPackage()
		if procName == "" {
			procName = "app_process64"
		}
		if len(procName) > 15 {
			procName = procName[len(procName)-15:]
		}
		return []byte(procName + "\n"), true
	case "/proc/self/auxv":
		// 64-bit little-endian Elf64_auxv_t pairs: AT_PAGESZ(6)=4096, AT_HWCAP(16)=0x3 (FP|ASIMD), AT_CLKTCK(17)=100, AT_SECURE(23)=0, AT_NULL(0)=0
		var aux [80]byte
		put64 := func(off int, v uint64) {
			for i := 0; i < 8; i++ {
				aux[off+i] = byte(v >> (8 * i))
			}
		}
		put64(0, 6); put64(8, 4096)
		put64(16, 16); put64(24, 0x3)
		put64(32, 17); put64(40, 100)
		put64(48, 23); put64(56, 0)
		put64(64, 0); put64(72, 0)
		return aux[:], true
	case "/proc/self/status", "/proc/thread-self/status":
		procName := s.AppPackage()
		if len(procName) > 15 {
			procName = procName[len(procName)-15:]
		}
		return []byte("Name:\t" + procName + "\nUmask:\t0077\nState:\tR (running)\nTgid:\t4821\nPid:\t4821\nPPid:\t1024\nTracerPid:\t0\nUid:\t10214\t10214\t10214\t10214\nGid:\t10214\t10214\t10214\t10214\nFDSize:\t256\nThreads:\t12\nSeccomp:\t2\n"), true
	case "/proc/self/maps":
		var b strings.Builder
		b.WriteString("70000000-70400000 r--p 00000000 fc:00 1001 /system/framework/arm64/boot.art\n")
		s.mu.RLock()
		pathInode := make(map[string]int)
		nextInode := 1010
		for _, m := range s.procMaps {
			ino, ok := pathInode[m.Path]
			if !ok {
				ino = nextInode
				nextInode++
				pathInode[m.Path] = ino
			}
			fmt.Fprintf(&b, "%x-%x %s %08x fc:00 %d %s\n", m.Start, m.End, m.Perms, m.Offset, ino, m.Path)
		}
		s.mu.RUnlock()
		b.WriteString("200000000-2f0000000 rw-p 00000000 00:00 0 [anon:scudo:primary]\n")
		b.WriteString("300000000-302000000 rw-p 00000000 00:00 0 [stack]\n")
		b.WriteString("7f80000000-7f80100000 r-xp 00000000 fc:00 1002 /apex/com.android.runtime/lib64/bionic/libc.so\n")
		b.WriteString("7f80100000-7f80120000 rw-p 00100000 fc:00 1002 /apex/com.android.runtime/lib64/bionic/libc.so\n")
		b.WriteString("7f80200000-7f80240000 r-xp 00000000 fc:00 1003 /system/lib64/libart.so\n")
		b.WriteString("7f80240000-7f80280000 rw-p 00040000 fc:00 1003 /system/lib64/libart.so\n")
		b.WriteString("7f80300000-7f80303000 r-xp 00000000 fc:00 1004 /apex/com.android.art/lib64/libdexfile.so\n")
		b.WriteString("7f80303000-7f80304000 rw-p 00003000 fc:00 1004 /apex/com.android.art/lib64/libdexfile.so\n")
		b.WriteString("7f80400000-7f80430000 r-xp 00000000 fc:00 1005 /system/bin/linker64\n")
		b.WriteString("7f80430000-7f80440000 rw-p 00030000 fc:00 1005 /system/bin/linker64\n")
		return []byte(b.String()), true
	case "/proc/self/exe":
		// Minimal valid 64-bit AArch64 ELF header (ELFCLASS64=2, ELFDATA2LSB=1, EM_AARCH64=0xB7)
		var hdr [64]byte
		copy(hdr[:8], []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0})
		hdr[16] = 3    // ET_DYN
		hdr[18] = 0xb7 // EM_AARCH64
		hdr[20] = 1
		hdr[52] = 64
		return hdr[:], true
	case "/proc/self/cmdline":
		return []byte(s.AppPackage() + "\x00"), true
	case "/proc/net/route", "/proc/self/net/route":
		return []byte(
			"Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
				"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
				"wlan0\t0001A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n",
		), true
	case "/proc/self/mountinfo":
		pkg := s.AppPackage()
		if pkg == "" {
			pkg = "com.android.shell"
		}
		// Android Zygote creates a slave mount namespace (MS_SLAVE|MS_REC) before forking
		// every app process, so app /proc/self/mountinfo entries carry master:N propagation tags.
		return []byte(
			"19 1 0:4 / /proc rw,relatime master:1 - proc proc rw,gid=3009,hidepid=2\n" +
				"20 1 0:20 / /sys rw,seclabel,relatime master:2 - sysfs sysfs rw\n" +
				"21 1 0:5 / /dev rw,seclabel,nosuid,relatime master:3 - tmpfs tmpfs rw,mode=755\n" +
				"22 1 253:0 / / ro,seclabel,relatime master:4 - ext4 /dev/block/dm-0 ro\n" +
				"23 22 253:1 / /system ro,seclabel,relatime master:5 - erofs /dev/block/dm-1 ro\n" +
				"24 22 253:2 / /system_ext ro,seclabel,relatime master:6 - erofs /dev/block/dm-2 ro\n" +
				"25 22 253:3 / /product ro,seclabel,relatime master:7 - erofs /dev/block/dm-3 ro\n" +
				"26 22 253:4 / /vendor ro,seclabel,relatime master:8 - erofs /dev/block/dm-4 ro\n" +
				"27 22 0:30 / /apex rw,nosuid,nodev,noexec,relatime master:9 - tmpfs tmpfs rw,mode=755\n" +
				"28 22 253:5 / /data rw,seclabel,nosuid,nodev,noatime master:10 - f2fs /dev/block/sda18 rw\n" +
				"29 28 0:31 / /data/data rw,nosuid,nodev,noexec,relatime master:11 - tmpfs tmpfs rw,seclabel,mode=751\n" +
				"30 29 253:5 /data/" + pkg + " /data/data/" + pkg + " rw,seclabel,nosuid,nodev,noatime master:10 - f2fs /dev/block/sda18 rw\n" +
				"31 28 0:32 / /data/user/0 rw,nosuid,nodev,noexec,relatime master:12 - tmpfs tmpfs rw,seclabel,mode=751\n" +
				"32 31 253:5 /user/0/" + pkg + " /data/user/0/" + pkg + " rw,seclabel,nosuid,nodev,noatime master:10 - f2fs /dev/block/sda18 rw\n" +
				"33 22 0:65 / /storage/emulated rw,nosuid,nodev,noexec,noatime master:13 - fuse /dev/fuse rw,user_id=0,group_id=0\n",
		), true
	case "/proc/mounts":
		return []byte(
			"/dev/block/dm-0 / ext4 ro,seclabel,relatime 0 0\n" +
				"/dev/block/dm-1 /vendor ext4 ro,seclabel,relatime 0 0\n" +
				"/dev/block/sda18 /data f2fs rw,seclabel,nosuid,nodev,noatime 0 0\n" +
				"proc /proc proc rw,relatime,gid=3009,hidepid=2 0 0\n" +
				"sysfs /sys sysfs rw,seclabel,relatime 0 0\n" +
				"tmpfs /dev tmpfs rw,seclabel,nosuid,relatime,mode=755 0 0\n" +
				"/dev/fuse /storage/emulated fuse rw,nosuid,nodev,noexec,noatime 0 0\n",
		), true
	case "/proc/cpuinfo":
		// List only what every engine runs; the Go interpreter has no FP16.
		return []byte("processor\t: 0\nBogoMIPS\t: 49.15\nFeatures\t: fp asimd evtstrm aes pmull sha1 sha2 crc32 atomics cpuid asimdrdm lrcpc dcpop asimddp\nCPU implementer\t: 0x41\nCPU architecture: 8\nCPU variant\t: 0x1\nCPU part\t: 0xd46\nCPU revision\t: 0\nHardware\t: " + d.Hardware + "\n"), true
	case "/proc/version":
		return []byte("Linux version 6.1.75-android14-11-g2a8f4c1 (build-user@build-host) (Android (10087095, +pgo, +bolt, +lto, -mlgo) clang version 17.0.2) #1 SMP PREEMPT Thu Aug  1 12:00:00 UTC 2024\n"), true
	case "/proc/meminfo":
		return []byte("MemTotal:       12288000 kB\nMemFree:         3412000 kB\nMemAvailable:    7840000 kB\nBuffers:          124000 kB\nCached:          4120000 kB\n"), true
	case "/system/build.prop":
		var b strings.Builder
		for _, k := range []string{
			"ro.build.id", "ro.build.version.release", "ro.build.version.sdk",
			"ro.build.version.security_patch", "ro.build.fingerprint", "ro.build.tags",
			"ro.build.type", "ro.product.brand", "ro.product.manufacturer",
			"ro.product.model", "ro.product.device", "ro.product.name",
			"ro.hardware", "ro.product.board", "ro.debuggable", "ro.secure",
		} {
			if val, ok := s.AndroidSystemProperty(k); ok {
				b.WriteString(k + "=" + val + "\n")
			}
		}
		return []byte(b.String()), true
	}
	return nil, false
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
