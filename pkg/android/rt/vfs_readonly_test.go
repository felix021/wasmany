package rt

import (
	"errors"
	"os"
	"testing"
)

func TestVFSSetWritable(t *testing.T) {
	vfs := NewVFS("")
	peer := NewVFS("")
	file := vfs.DataDir + "/files/note"
	for _, target := range []*VFS{vfs, peer} {
		if err := target.WriteFile(file, []byte("original")); err != nil {
			t.Fatal(err)
		}
	}
	vfs.OnChange = func(op, path string, data []byte) {
		t.Errorf("unexpected change %s %s: %q", op, path, data)
	}
	if vfs.SetWritable("files/missing", false) || vfs.SetWritable("files", false) {
		t.Fatal("permissions changed for a missing file or a directory")
	}
	if !vfs.SetWritable("files/note", false) || !vfs.IsReadOnly("file://"+file) {
		t.Fatal("ordinary file did not become read-only")
	}
	for _, err := range []error{
		vfs.WriteFile(file, []byte("write")),
		vfs.WriteFileSilent(file, []byte("silent")),
		vfs.AppendFile(file, []byte("append")),
		vfs.AppendFile(file, nil),
	} {
		if !errors.Is(err, os.ErrPermission) {
			t.Errorf("write error = %v, want permission denied", err)
		}
	}
	data, ok := vfs.ReadFile(file)
	if !ok || string(data) != "original" {
		t.Fatalf("read-only file changed to %q", data)
	}
	if peer.IsReadOnly(file) {
		t.Fatal("permissions leaked into another VFS instance")
	}
	if err := peer.AppendFile(file, []byte(" peer")); err != nil {
		t.Fatal(err)
	}
	if !vfs.SetWritable(file, true) || vfs.IsReadOnly(file) {
		t.Fatal("failed to restore write permission")
	}
	vfs.OnChange = nil
	if err := vfs.AppendFile(file, []byte(" continued")); err != nil {
		t.Fatal(err)
	}
	data, ok = vfs.ReadFile(file)
	if !ok || string(data) != "original continued" {
		t.Fatalf("append after restoring write permission read back %q", data)
	}
}

func TestVFSMountReadOnlyReplacement(t *testing.T) {
	vfs := NewVFS("")
	const file = "/mounted/base.apk"
	backing := []byte("apk unchanged")
	vfs.MountReadOnly(file, backing[:3])
	view, ok := vfs.ReadFileView(file)
	if !ok || &view[0] != &backing[0] {
		t.Fatal("mount copied bytes")
	}
	if vfs.SetWritable(file, true) || !vfs.IsReadOnly(file) {
		t.Fatal("setWritable unlocked a mounted file")
	}
	if err := vfs.AppendFile(file, []byte("modified")); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("append to mount error = %v", err)
	}
	if err := vfs.WriteFile(file, nil); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("truncating a mount error = %v", err)
	}
	if string(backing) != "apk unchanged" {
		t.Fatalf("mount damaged its backing bytes: %q", backing)
	}
	vfs.MountReadOnly(file, []byte("updated"))
	if got, ok := vfs.ReadFile(file); !ok || string(got) != "updated" || !vfs.IsReadOnly(file) {
		t.Fatalf("mount replacement: data = %q, exists = %v, read-only = %v", got, ok, vfs.IsReadOnly(file))
	}
	if !vfs.RemoveSilent(file) || vfs.IsReadOnly(file) {
		t.Fatal("deleting the mount left stale permissions")
	}
	if err := vfs.WriteFile(file, []byte("new file")); err != nil {
		t.Fatal(err)
	}
}

func TestVFSReadOnlyHostFileAndDirectoryRemoval(t *testing.T) {
	vfs := NewVFS(t.TempDir())
	const file = "/tree/host-note"
	vfs.MkdirAllSilent("/tree")
	if err := os.WriteFile(vfs.HostPath(file), []byte("host"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(vfs.HostPath(file))
	if err != nil {
		t.Fatal(err)
	}
	if !vfs.SetWritable(file, false) {
		t.Fatal("file present only in the host mirror was not recognized")
	}
	if err := vfs.AppendFile(file, []byte(" denied")); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("append to read-only host file error = %v", err)
	}
	mode, err := os.Stat(vfs.HostPath(file))
	if err != nil || mode.Mode() != info.Mode() {
		t.Fatalf("host stat = %v, err = %v, original permissions = %v", mode, err, info.Mode())
	}
	if !vfs.SetWritable(file, true) {
		t.Fatal("failed to restore guest write permission")
	}
	if err := vfs.AppendFile(file, []byte(" bytes")); err != nil {
		t.Fatal(err)
	}
	if data, ok := vfs.ReadFile(file); !ok || string(data) != "host bytes" {
		t.Fatalf("append lost the preexisting bytes: %q", data)
	}
	if !vfs.SetWritable(file, false) {
		t.Fatal("failed to lock the file again")
	}
	vfs.MountReadOnly("/tree/sub/base.apk", []byte("apk"))
	if !vfs.Remove("/tree") || vfs.IsReadOnly(file) || vfs.IsReadOnly("/tree/sub/base.apk") {
		t.Fatal("directory deletion left stale permissions")
	}
	for _, path := range []string{file, "/tree/sub/base.apk"} {
		if err := vfs.WriteFile(path, []byte("recreated")); err != nil {
			t.Fatal(err)
		}
	}
	const mirrored = "/mirror/host-note"
	if err := os.Mkdir(vfs.HostPath("/mirror"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vfs.HostPath(mirrored), []byte("host"), 0600); err != nil {
		t.Fatal(err)
	}
	if !vfs.SetWritable(mirrored, false) || !vfs.Remove("/mirror") || vfs.IsReadOnly(mirrored) {
		t.Fatal("deleting a directory present only in the host mirror left stale permissions")
	}
}
