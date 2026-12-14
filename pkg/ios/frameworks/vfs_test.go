package frameworks

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"testing"
)

func TestParseInfoPlistXMLAndBinary(t *testing.T) {
	xmlPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>com.example.demo</string>
	<key>CFBundleExecutable</key>
	<string>DemoBin</string>
	<key>CFBundleDisplayName</key>
	<string>Demo App</string>
	<key>CFBundleShortVersionString</key>
	<string>2.3.4</string>
	<key>CFBundleVersion</key>
	<string>42</string>
</dict>
</plist>`

	got := parseInfoPlistStrings([]byte(xmlPlist))
	if got["CFBundleIdentifier"] != "com.example.demo" || got["CFBundleExecutable"] != "DemoBin" || got["CFBundleDisplayName"] != "Demo App" || got["CFBundleShortVersionString"] != "2.3.4" || got["CFBundleVersion"] != "42" {
		t.Fatalf("XML plist mismatch: %+v", got)
	}

	// Build a minimal valid bplist00 with { "CFBundleIdentifier": "com.example.bin", "CFBundleExecutable": "BinExec" }
	var bp bytes.Buffer
	bp.WriteString("bplist00")
	offsets := make([]byte, 5)
	// obj 0: dict(2) -> keys [1, 2], vals [3, 4]
	offsets[0] = byte(bp.Len())
	bp.Write([]byte{0xd2, 1, 2, 3, 4})
	writeStr := func(idx int, s string) {
		offsets[idx] = byte(bp.Len())
		if len(s) < 15 {
			bp.WriteByte(0x50 | byte(len(s)))
		} else {
			bp.WriteByte(0x5f)
			bp.WriteByte(0x10)
			bp.WriteByte(byte(len(s)))
		}
		bp.WriteString(s)
	}
	writeStr(1, "CFBundleIdentifier")
	writeStr(2, "CFBundleExecutable")
	writeStr(3, "com.example.bin")
	writeStr(4, "BinExec")
	offTable := uint64(bp.Len())
	bp.Write(offsets)
	var trailer [32]byte
	trailer[6] = 1 // offset size
	trailer[7] = 1 // ref size
	binary.BigEndian.PutUint64(trailer[8:16], 5)
	binary.BigEndian.PutUint64(trailer[16:24], 0)
	binary.BigEndian.PutUint64(trailer[24:32], offTable)
	bp.Write(trailer[:])

	gotBin := parseInfoPlistStrings(bp.Bytes())
	if gotBin["CFBundleIdentifier"] != "com.example.bin" || gotBin["CFBundleExecutable"] != "BinExec" {
		t.Fatalf("bplist00 mismatch: %+v", gotBin)
	}

	// End-to-end MountIPA reading CFBundleExecutable different from .app dir name
	var ipa bytes.Buffer
	zw := zip.NewWriter(&ipa)
	w1, _ := zw.Create("Payload/Runner.app/Info.plist")
	_, _ = w1.Write(bp.Bytes())
	w2, _ := zw.Create("Payload/Runner.app/BinExec")
	_, _ = w2.Write([]byte{0xcf, 0xfa, 0xed, 0xfe})
	_ = zw.Close()

	vfs := NewVFS("")
	macho, execName, err := vfs.MountIPA(ipa.Bytes())
	if err != nil {
		t.Fatalf("MountIPA failed: %v", err)
	}
	if execName != "BinExec" || len(macho) != 4 {
		t.Fatalf("MountIPA execName=%q len(macho)=%d", execName, len(macho))
	}
	if vfs.InfoPlist["CFBundleIdentifier"] != "com.example.bin" {
		t.Fatalf("MountIPA InfoPlist mismatch: %+v", vfs.InfoPlist)
	}
}
