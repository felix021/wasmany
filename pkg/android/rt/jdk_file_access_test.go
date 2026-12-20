package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestJavaReadOnlyFilesAndChannels(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	path := e.VFS.DataDir + "/files/data"
	file := v.NewObjectWithData("Ljava/io/File;", path)
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	call := func(o *vm.Object, method, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		ret, ex := v.CallVirtual(o, method, desc, args...)
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return ret
	}
	reject := func(o *vm.Object, method, desc, kind string, args ...vm.Val) {
		t.Helper()
		if _, ex := v.CallVirtual(o, method, desc, args...); ex == nil || ex.Class.Descriptor != kind {
			t.Fatalf("expected %s for %s%s: %v", kind, method, desc, ex)
		}
	}
	if call(file, "setReadOnly", "()Z").Bool() {
		t.Fatal("changed absent file")
	}
	if err := e.VFS.WriteFile(path, []byte("original")); err != nil {
		t.Fatal(err)
	}
	if !call(file, "canWrite", "()Z").Bool() || !call(file, "setReadOnly", "()Z").Bool() || call(file, "canWrite", "()Z").Bool() {
		t.Fatal("write permission did not change")
	}
	for _, appendMode := range []bool{false, true} {
		reject(v.NewObject("Ljava/io/FileOutputStream;"), "<init>", "(Ljava/io/File;Z)V", "Ljava/io/FileNotFoundException;", vm.RefVal(file), vm.BoolVal(appendMode))
	}
	const ctor = "(Ljava/lang/String;Ljava/lang/String;)V"
	reject(v.NewObject("Ljava/io/RandomAccessFile;"), "<init>", ctor, "Ljava/io/FileNotFoundException;", str(path), str("rw"))
	reader := v.NewObject("Ljava/io/RandomAccessFile;")
	call(reader, "<init>", ctor, str(path), str("r"))
	reject(reader, "write", "(I)V", "Ljava/io/IOException;", vm.IntVal(0))
	ch := call(reader, "getChannel", "()Ljava/nio/channels/FileChannel;").Ref
	reject(ch, "truncate", "(J)Ljava/nio/channels/FileChannel;", "Ljava/nio/channels/NonWritableChannelException;", vm.LongVal(1))
	source := path + ".tmp"
	if err := e.VFS.WriteFile(source, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if call(v.NewObjectWithData("Ljava/io/File;", source), "renameTo", "(Ljava/io/File;)Z", vm.RefVal(file)).Bool() {
		t.Fatal("overwrote read-only target")
	}
	if data, ok := e.VFS.ReadFile(source); !ok || string(data) != "new" {
		t.Fatal("lost source")
	}
	if data, ok := e.VFS.ReadFile(path); !ok || string(data) != "original" {
		t.Fatal("read-only bytes changed")
	}
	if !call(file, "setWritable", "(ZZ)Z", vm.BoolVal(true), vm.BoolVal(true)).Bool() {
		t.Fatal("did not restore permission")
	}
	call(v.NewObject("Ljava/io/FileOutputStream;"), "<init>", "(Ljava/lang/String;)V", str(path))
	if data, ok := e.VFS.ReadFile(path); !ok || len(data) != 0 {
		t.Fatal("writable output not truncated")
	}
}
