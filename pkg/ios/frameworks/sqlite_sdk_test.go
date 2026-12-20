package frameworks

import (
	"archive/zip"
	"bytes"
	"os"
	"path"
	"testing"
)

func readSQLiteSDKIPA(t *testing.T) []byte {
	t.Helper()
	p := os.Getenv("WASMANY_IOS_SQLITE_IPA")
	if p == "" {
		t.Skip("set WASMANY_IOS_SQLITE_IPA to the IPA built by mobile/tests/database/ios/build.sh")
	}
	app, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func sqliteSDKAssertStatus(t *testing.T, e *Env, want string) {
	t.Helper()
	if got := e.ExportUI().Root.Children[0].Text; got != want {
		t.Fatalf("SQLite sample status %q, want %q", got, want)
	}
}

func sqliteSDKSave(t *testing.T, e *Env) string {
	t.Helper()
	sqliteSDKAssertStatus(t, e, "Fresh database")
	button, _ := findTaskNode(e.ExportUI().Root, "UIButton", "Save records")
	if button == nil || !e.TapView(button.Ptr) {
		t.Fatal("failed to tap Save records")
	}
	sqliteSDKAssertStatus(t, e, "Saved 1 record, rollback OK")
	p := e.VFS.HomeDir + "/Library/Application Support/records.sqlite"
	if data, ok := e.VFS.ReadFile(p); !ok || !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
		t.Fatalf("VFS did not contain a SQLite image at %q (%d bytes)", p, len(data))
	}
	return p
}

func sqliteSymbol(t *testing.T, e *Env, name string, args ...uint64) uint64 {
	t.Helper()
	rt := e.RT
	f := rt.SymbolHandlers["_sqlite3_"+name]
	if f == nil {
		t.Fatalf("missing sqlite3_%s shim", name)
	}
	for i, arg := range args {
		rt.CPU.X[i] = arg
	}
	f(rt)
	return rt.CPU.X[0]
}

func testSQLiteCloseV2(t *testing.T, e *Env) uint64 {
	t.Helper()
	mem := e.RT.Mem
	out := mem.Calloc(1, 8)
	if rc := sqliteSymbol(t, e, "open_v2", mem.AllocCString(":memory:"), out, sqliteDefaultFlags, 0); rc != sqliteOK {
		t.Fatalf("sqlite3_open_v2() = %d", rc)
	}
	db := mem.Read64(out)
	stmtOut := mem.Calloc(1, 8)
	tail := mem.Calloc(1, 8)
	sql := mem.AllocCString("SELECT 42")
	if rc := sqliteSymbol(t, e, "prepare_v2", db, sql, 10, stmtOut, tail); rc != sqliteOK || mem.Read64(tail) != sql+9 {
		t.Fatalf("prepare via explicit byte count rc=%d tail=%#x", rc, mem.Read64(tail))
	}
	stmt := mem.Read64(stmtOut)
	if rc := sqliteSymbol(t, e, "close_v2", db); rc != sqliteOK {
		t.Fatalf("sqlite3_close_v2() = %d", rc)
	}
	if rc := sqliteSymbol(t, e, "step", stmt); rc != sqliteRow {
		t.Fatalf("existing statement unusable after sqlite3_close_v2: %d", rc)
	}
	if val := sqliteSymbol(t, e, "column_int", stmt, 0); val != 42 {
		t.Fatalf("sqlite3_column_int() = %d", val)
	}
	if rc := sqliteSymbol(t, e, "finalize", stmt); rc != sqliteOK {
		t.Fatalf("sqlite3_finalize() = %d", rc)
	}
	return db
}

func testSQLiteCopyPackagedDatabase(t *testing.T, storage *VFS) {
	t.Helper()
	e, _, _, _ := layoutScene()
	e.VFS = storage
	t.Cleanup(e.CloseSQLite)
	rt, v := e.RT, e.VFS
	mem := rt.Mem
	open := func(filename string, flags uint64) uint64 {
		t.Helper()
		out := mem.Calloc(1, 8)
		if rc := sqliteSymbol(t, e, "open_v2", mem.AllocCString(filename), out, flags, 0); rc != sqliteOK {
			t.Fatalf("open %q: %d", filename, rc)
		}
		return mem.Read64(out)
	}
	seed := path.Join(v.HomeDir, "seed.db")
	db := open(seed, sqliteDefaultFlags)
	sql := mem.AllocCString("CREATE TABLE entries (value INTEGER); INSERT INTO entries VALUES (42)")
	if rc := sqliteSymbol(t, e, "exec", db, sql, 0, 0, 0); rc != sqliteOK {
		t.Fatalf("seed database: %d", rc)
	}
	if rc := sqliteSymbol(t, e, "close", db); rc != sqliteOK {
		t.Fatalf("close seed: %d", rc)
	}
	image, ok := v.ReadFile(seed)
	if !ok || len(image) == 0 {
		t.Fatal("seed database missing")
	}

	const subdir = "packs #1"
	const resource = "entries"
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	entry, err := zw.Create("Payload/Test.app/" + subdir + "/" + resource + ".db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(image); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.MountIPA(archive.Bytes()); err != nil {
		t.Fatal(err)
	}
	msg, str := rt.CallObjC, rt.MakeNSString
	bundle := msg(rt.Classes["NSBundle"].Addr, "mainBundle")
	filename := path.Join(v.BundleDir, subdir, resource+".db")
	got := msg(bundle, "pathForResource:ofType:inDirectory:", str(resource), str("db"), str(subdir))
	if rt.GoString(got) != filename {
		t.Fatalf("resource path = %q, want %q", rt.GoString(got), filename)
	}
	if msg(bundle, "URLForResource:withExtension:subdirectory:", str(resource), str("db"), str("missing")) != 0 {
		t.Fatal("resource found in missing subdirectory")
	}
	url := msg(bundle, "URLForResource:withExtension:subdirectory:", str(resource), str("db"), str(subdir))
	dst := path.Join(v.HomeDir, "Documents", resource+".db")
	fm := msg(rt.Classes["NSFileManager"].Addr, "defaultManager")
	destURL := msg(rt.Classes["NSURL"].Addr, "fileURLWithPath:", str(dst))
	if msg(fm, "copyItemAtURL:toURL:error:", url, destURL, 0) != 1 {
		t.Fatal("copying packaged database failed")
	}

	for _, name := range []string{filename, dst} {
		db = open(name, sqliteOpenReadOnly)
		out := mem.Calloc(1, 8)
		if rc := sqliteSymbol(t, e, "prepare_v2", db, mem.AllocCString("SELECT value FROM entries"), ^uint64(0), out, 0); rc != sqliteOK {
			t.Fatalf("query %q: %d", name, rc)
		}
		stmt := mem.Read64(out)
		if rc := sqliteSymbol(t, e, "step", stmt); rc != sqliteRow {
			t.Fatalf("read %q: %d", name, rc)
		}
		if value := sqliteSymbol(t, e, "column_int", stmt, 0); value != 42 {
			t.Fatalf("value from %q = %d", name, value)
		}
		sqliteSymbol(t, e, "finalize", stmt)
		sqliteSymbol(t, e, "close", db)
	}
}
