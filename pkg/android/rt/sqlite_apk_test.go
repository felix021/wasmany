//go:build cgo && !js

package rt

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestSQLiteOpenHelperAPK(t *testing.T) {
	path := os.Getenv("WASMANY_DATABASE_APK")
	if path == "" {
		t.Skip("set WASMANY_DATABASE_APK to the APK built by mobile/tests/database/android")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	boot := func(t *testing.T, restored []byte) *Env {
		t.Helper()
		v := vm.New()
		v.LogFunc = func(line string) {
			if strings.Contains(line, " exc:") || strings.Contains(line, "[activity] ") {
				t.Error(line)
			} else {
				t.Log(line)
			}
		}
		e := NewEnv(v, NewVFS(t.TempDir()))
		if err := e.MountAPK(apk); err != nil {
			t.Fatal(err)
		}
		if restored != nil {
			if err := e.VFS.WriteFileSilent(e.VFS.DataDir+"/databases/journal.db", restored); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		return e
	}
	require := func(t *testing.T, e *Env, text string) *UINodeSnap {
		t.Helper()
		if s := e.ExportUI(); s.Root != nil {
			for _, n := range s.Root.Children {
				if n.Text == text {
					return n
				}
			}
		}
		t.Fatalf("missing label %q", text)
		return nil
	}
	tap := func(t *testing.T, e *Env, label string) {
		t.Helper()
		n := require(t, e, label)
		if !e.TapViewWithRowToken(n.ID, n.RowToken) {
			t.Fatalf("click %q rejected", label)
		}
		e.LayoutIfNeeded()
	}
	e := boot(t, nil)
	require(t, e, "V1 rows 0 creates 1 upgrades 0")
	tap(t, e, "Commit")
	require(t, e, "V1 rows 1 creates 1 upgrades 0")
	tap(t, e, "Rollback")
	require(t, e, "V1 rows 1 creates 1 upgrades 0")
	tap(t, e, "Upgrade")
	require(t, e, "V2 rows 1 creates 1 upgrades 1")
	tap(t, e, "Reopen")
	require(t, e, "V2 rows 1 creates 1 upgrades 1")
	tap(t, e, "Fail upgrade")
	require(t, e, "Failure rolled back. V2 rows 1 creates 1 upgrades 1")
	tap(t, e, "Memory")
	require(t, e, "Memory isolated. V2 rows 1 creates 1 upgrades 1")
	saved, ok := e.VFS.ReadFile(e.VFS.DataDir + "/databases/journal.db")
	if !ok || !bytes.HasPrefix(saved, []byte("SQLite format 3\x00")) {
		t.Fatal("commits did not produce a SQLite database file")
	}
	fresh := boot(t, saved)
	require(t, fresh, "V2 rows 1 creates 1 upgrades 1")
	tap(t, fresh, "Commit")
	require(t, fresh, "V2 rows 2 creates 1 upgrades 1")
	require(t, e, "Memory isolated. V2 rows 1 creates 1 upgrades 1")
}
