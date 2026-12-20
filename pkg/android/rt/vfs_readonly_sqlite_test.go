//go:build cgo && !js

package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestVFSNativeSQLiteCacheRemainsWritable(t *testing.T) {
	env := NewEnv(vm.New(), NewVFS(t.TempDir()))
	vfs := env.VFS
	path := vfs.DataDir + "/databases/cached.db"
	db, err := env.openSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.CloseSQLite() })
	if _, _, err := db.Exec("CREATE TABLE notes (id INTEGER)", nil); err != nil {
		t.Fatal(err)
	}
	if data, ok := vfs.ReadFile(path); !ok || len(data) == 0 || vfs.IsReadOnly(path) {
		t.Fatal("database snapshot was missing or read-only")
	}
	if !vfs.SetWritable(path, false) {
		t.Fatal("database snapshot could not be marked read-only")
	}
	if _, ok := vfs.ReadFile(path); !ok || !vfs.IsReadOnly(path) || !vfs.SetWritable(path, true) {
		t.Fatal("refresh changed ordinary file permissions or mounted the database")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := vfs.AppendFile(path, []byte{0}); err != nil {
		t.Fatal(err)
	}
}
