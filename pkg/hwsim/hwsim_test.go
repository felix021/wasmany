package hwsim

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"time"
)

func TestSensorHumanTremorAndShake(t *testing.T) {
	s := New()
	t0 := time.Unix(1735689600, 0)
	s1 := s.SampleSensors(t0)
	s2 := s.SampleSensors(t0.Add(237 * time.Millisecond))

	// Gravity magnitude near 9.81 m/s^2
	gMag := math.Sqrt(float64(s1.Accel[0]*s1.Accel[0] + s1.Accel[1]*s1.Accel[1] + s1.Accel[2]*s1.Accel[2]))
	if gMag < 8.5 || gMag > 11.2 {
		t.Fatalf("unexpected accel magnitude: %.3f (sample=%v)", gMag, s1.Accel)
	}
	// Realistic handheld jitter must produce subtle non-zero variation across time
	if s1.Accel == s2.Accel && s1.Gyro == s2.Gyro {
		t.Fatalf("expected realistic hand tremor jitter between timestamps, got identical %v / %v", s1.Accel, s1.Gyro)
	}

	// Shake impulse should noticeably spike acceleration
	s.TriggerShake()
	shaken := s.SampleSensors(time.Now().Add(40 * time.Millisecond))
	shakenMag := math.Sqrt(float64(shaken.Accel[0]*shaken.Accel[0] + shaken.Accel[1]*shaken.Accel[1] + shaken.Accel[2]*shaken.Accel[2]))
	if shakenMag <= gMag+0.5 {
		t.Fatalf("expected TriggerShake to boost accel magnitude (base=%.3f shaken=%.3f)", gMag, shakenMag)
	}
}

func TestLocationAndMediaSimulation(t *testing.T) {
	s := New()
	t0 := time.Unix(1735689600, 0)
	loc1 := s.SampleLocation(t0)
	loc2 := s.SampleLocation(t0.Add(1500 * time.Millisecond))
	if loc1.Latitude == 0 && loc1.Longitude == 0 {
		t.Fatalf("expected realistic default GPS coordinates, got 0,0")
	}
	if loc1.Latitude == loc2.Latitude && loc1.Longitude == loc2.Longitude {
		t.Fatalf("expected subtle GPS drift between samples")
	}

	// Synthetic camera JPEG must have valid SOI/EOI markers
	jpg := s.CaptureCameraJPEG()
	if len(jpg) < 100 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		t.Fatalf("expected valid synthetic JPEG, got len=%d", len(jpg))
	}
	// Synthetic microphone PCM16 tone should have non-zero waveform
	pcm := make([]int16, 256)
	n := s.ReadMicPCM16(pcm)
	if n != 256 {
		t.Fatalf("expected 256 samples, got %d", n)
	}
	var peak int
	for _, v := range pcm {
		if av := int(math.Abs(float64(v))); av > peak {
			peak = av
		}
	}
	if peak < 100 {
		t.Fatalf("expected non-silent synthetic mic PCM, peak=%d", peak)
	}
}

func TestDeviceStealthAndProcFiles(t *testing.T) {
	s := New()
	s.SetAppPackage("com.example.banking")

	// Anti-root / anti-emulator path filtering
	for _, bad := range []string{"/system/bin/su", "/system/xbin/su", "/sbin/magisk", "/dev/qemu_pipe", "/vendor/bin/qemu-props"} {
		if !IsSensitiveRootOrEmulatorPath(bad) {
			t.Errorf("expected %q to be classified as sensitive root/emulator path", bad)
		}
	}
	for _, good := range []string{"/", "/sys", "/etc", "/system/bin", "/storage/emulated/0", "/data/user/0/com.example.banking/files"} {
		if IsSensitiveRootOrEmulatorPath(good) {
			t.Errorf("expected normal path %q not to be flagged as root/emulator", good)
		}
	}

	// Standard Android system properties
	for k, want := range map[string]string{
		"ro.build.tags":      "release-keys",
		"ro.debuggable":      "0",
		"ro.secure":          "1",
		"ro.hardware.egl":    "mali",
		"ro.product.cpu.abi": "arm64-v8a",
	} {
		got, ok := s.AndroidSystemProperty(k)
		if !ok || got != want {
			t.Errorf("prop %q = (%q, %v), want (%q, true)", k, got, ok, want)
		}
	}

	// /proc/self/mountinfo must use proper Linux mountinfo format with " - " separator
	mi, ok := s.SyntheticProcFile("/proc/self/mountinfo")
	if !ok || !bytes.Contains(mi, []byte(" - ext4 ")) || !bytes.Contains(mi, []byte(" - sysfs ")) {
		t.Fatalf("unexpected /proc/self/mountinfo content: %s", string(mi))
	}
	// /proc/mounts must use 6-field fstab format
	m, ok := s.SyntheticProcFile("/proc/mounts")
	if !ok || strings.Contains(string(m), " - ") || !bytes.Contains(m, []byte("sysfs /sys sysfs")) {
		t.Fatalf("unexpected /proc/mounts content: %s", string(m))
	}
}
