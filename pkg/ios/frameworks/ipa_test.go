package frameworks

import (
	"archive/zip"
	"bytes"
	"testing"
)

func testIPA(t testing.TB) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, err := z.CreateHeader(&zip.FileHeader{Name: "Payload/Test.app/Test", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(make([]byte, 2<<20)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func BenchmarkMountIPA(b *testing.B) {
	data := testIPA(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, _, err := NewVFS("").MountIPA(data)
		if err != nil || len(got) != 2<<20 {
			b.Fatal(err)
		}
	}
}

func TestIPAChecksumAndWriteIsolation(t *testing.T) {
	data := testIPA(t)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	off, err := z.File[0].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	data[off] ^= 1
	v := NewVFS("")
	if _, _, err = v.MountIPA(data); err == nil {
		t.Fatal("corrupt executable mounted")
	}
	b := []byte("original")
	v.WriteFile("/file", b)
	b[0] = 'X'
	if got, _ := v.ReadFile("/file"); string(got) != "original" {
		t.Fatal("caller modified VFS")
	}
}
