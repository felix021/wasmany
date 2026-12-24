package hwsim

import (
	"encoding/binary"
	"testing"
)

func TestV068B3ProcSelfAuxvHwcapConservative(t *testing.T) {
	s := New()
	raw, ok := s.SyntheticProcFile("/proc/self/auxv")
	if !ok || len(raw) < 32 || len(raw)%16 != 0 {
		t.Fatalf("SyntheticProcFile(/proc/self/auxv) ok=%v len=%d", ok, len(raw))
	}
	foundHwcap := false
	foundNull := false
	for off := 0; off+16 <= len(raw); off += 16 {
		tag := binary.LittleEndian.Uint64(raw[off : off+8])
		val := binary.LittleEndian.Uint64(raw[off+8 : off+16])
		if tag == 16 { // AT_HWCAP
			foundHwcap = true
			if val != 0x3 {
				t.Fatalf("/proc/self/auxv AT_HWCAP = 0x%x, want 0x3 (FP|ASIMD matching bionic.go)", val)
			}
		}
		if tag == 0 && val == 0 {
			foundNull = true
			break
		}
	}
	if !foundHwcap || !foundNull {
		t.Fatalf("/proc/self/auxv missing AT_HWCAP (%v) or AT_NULL (%v)", foundHwcap, foundNull)
	}
}
