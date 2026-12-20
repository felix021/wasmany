package rt

import (
	"slices"
	"testing"
)

func TestVFSDirectoryEvents(t *testing.T) {
	vfs := NewVFS(t.TempDir())
	var events []string
	vfs.OnChange = func(op, path string, data []byte) {
		if op == "mkdir" {
			if _, dir := vfs.Exists(path); !dir || data != nil {
				t.Errorf("mkdir callback for %q before creation or with data", path)
			}
		}
		events = append(events, op+" "+path)
	}
	vfs.MkdirAll("/explicit/deep")
	vfs.MkdirAll("/explicit/deep/.")
	vfs.MkdirAllSilent("/restored/empty")
	vfs.MountReadOnly("/mounted/child", []byte("read only"))
	if err := vfs.WriteFile("/auto/write/file", []byte("text")); err != nil {
		t.Fatal(err)
	}
	if err := vfs.AppendFile("/auto/append/file", []byte("text")); err != nil {
		t.Fatal(err)
	}
	if err := vfs.WriteFileSilent("/restored/file", []byte("text")); err != nil {
		t.Fatal(err)
	}
	want := []string{"mkdir /explicit/deep", "write /auto/write/file", "write /auto/append/file"}
	if !slices.Equal(events, want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	if _, dir := vfs.Exists("/restored/empty"); !dir {
		t.Fatal("silent mkdir did not create the directory")
	}
}
