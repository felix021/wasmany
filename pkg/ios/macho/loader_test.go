package macho

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestLoadRejectsFairPlayEncryptedMachO(t *testing.T) {
	// Minimal 64-bit Mach-O header + 1 LC_ENCRYPTION_INFO_64 (0x2c) with cryptid=1.
	buf := make([]byte, 32+24)
	binary.LittleEndian.PutUint32(buf[0:4], 0xfeedfacf) // MH_MAGIC_64
	binary.LittleEndian.PutUint32(buf[4:8], 0x0100000c) // CPU_TYPE_ARM64
	binary.LittleEndian.PutUint32(buf[16:20], 1)        // ncmds = 1
	binary.LittleEndian.PutUint32(buf[20:24], 24)       // sizeofcmds = 24
	binary.LittleEndian.PutUint32(buf[32:36], 0x2c)     // LC_ENCRYPTION_INFO_64
	binary.LittleEndian.PutUint32(buf[36:40], 24)       // cmdsize = 24
	binary.LittleEndian.PutUint32(buf[48:52], 1)        // cryptid = 1 (FairPlay)

	_, err := Load(buf, mem.New(), nil)
	if err == nil || !strings.Contains(err.Error(), "FairPlay DRM") {
		t.Fatalf("expected FairPlay DRM error for cryptid=1, got %v", err)
	}
}
