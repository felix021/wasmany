package rt

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestZipStreamEntries(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.RegisterJDKUtilIO()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"first", "second", "third"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data := append([]byte("prefix"), buf.Bytes()...)
	if err := e.VFS.WriteFile("/sample.zip", data); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*ioInStream{{r: &vfsFileReader{vfs: e.VFS, path: "/sample.zip", pos: 6}}, {r: bytes.NewReader(data[6:])}} {
		in := v.NewObjectWithData("Ljava/io/InputStream;", &ioInStream{r: r})
		z := v.NewObject("Ljava/util/zip/ZipInputStream;")
		call := func(name, desc string, args ...vm.Val) vm.Val {
			t.Helper()
			val, ex := v.CallVirtual(z, name, desc, args...)
			if ex != nil {
				t.Fatalf("%s: %v", name, ex)
			}
			return val
		}
		call("<init>", "(Ljava/io/InputStream;)V", vm.RefVal(in))
		next := func() *vm.Object { return call("getNextEntry", "()Ljava/util/zip/ZipEntry;").Ref }
		if next() == nil || z.Data.(*zipInputStream).cur != nil {
			t.Fatal("enumerating an entry opened its payload")
		}
		if next() == nil || call("read", "()I").Int() != 's' {
			t.Fatal("cannot skip first entry and read second")
		}
		call("closeEntry", "()V")
		if call("read", "()I").Int() != -1 || next() == nil {
			t.Fatal("closeEntry did not release current entry")
		}
		arr := v.NewByteArray(make([]byte, 7))
		if call("read", "([BII)I", vm.RefVal(arr), vm.IntVal(1), vm.IntVal(5)).Int() != 5 || string(arr.Bytes()[1:6]) != "third" {
			t.Fatal("bad sliced read")
		}
		call("close", "()V")
		if next() != nil || call("read", "()I").Int() != -1 {
			t.Fatal("closed stream retains archive")
		}
	}
}
