package elfjni

import (
	"testing"
)

func TestAppWritablePathAndDexFingerprint(t *testing.T) {
	if !isAppWritableAndroidPath("com.example.bank", "/data/user/0/com.example.bank/files/cache.dat") {
		t.Fatalf("expected app data path to be writable")
	}
	if isAppWritableAndroidPath("com.example.bank", "/system/bin/su") {
		t.Fatalf("expected /system path to be read-only")
	}
	if isAppWritableAndroidPath("com.example.bank", "/data/local/tmp/probe") {
		t.Fatalf("expected /data/local/tmp to be read-only")
	}

	buf := []byte("dex\n035\x00original-payload-bytes-for-fingerprint")
	h1 := dexContentFingerprint(buf)
	h2 := dexContentFingerprint(buf)
	if h1 != h2 {
		t.Fatalf("expected deterministic fingerprint")
	}
	buf[len(buf)-1] ^= 0xff
	h3 := dexContentFingerprint(buf)
	if h1 == h3 {
		t.Fatalf("expected fingerprint to change when DEX bytes are patched in place")
	}
}
