//go:build js && wasm

package frameworks

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"syscall/js"
	"testing"
)

func loadSQLiteWasm(t *testing.T) js.Value {
	t.Helper()
	dir := os.Getenv("WASMANY_SQLITE_RUNTIME_DIR")
	if dir == "" {
		t.Skip("set WASMANY_SQLITE_RUNTIME_DIR to the absolute path of web/runtime")
	}
	bin, err := os.Open(filepath.Join(dir, "sql-wasm.wasm.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer bin.Close()
	zr, err := gzip.NewReader(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	wasm, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	binary := js.Global().Get("Uint8Array").New(len(wasm))
	js.CopyBytesToJS(binary, wasm)
	config := js.Global().Get("Object").New()
	config.Set("wasmBinary", binary)
	require := js.Global().Get("require")
	require.Invoke(filepath.Join(dir, "sqlite-bridge.js"))
	initSQL := require.Invoke(filepath.Join(dir, "sql-wasm.js"))
	type result struct {
		value js.Value
		err   string
	}
	done := make(chan result, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- result{value: args[0]}
		return nil
	})
	defer resolve.Release()
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- result{err: args[0].Get("message").String()}
		return nil
	})
	defer reject.Release()
	initSQL.Invoke(config).Call("then", resolve, reject)
	res := <-done
	if res.err != "" {
		t.Fatal(res.err)
	}
	return res.value
}

func TestSDKSQLiteWasmReopen(t *testing.T) {
	app := readSQLiteSDKIPA(t)
	module := loadSQLiteWasm(t)
	global := js.Global()
	createBridge := global.Get("createWasmAnySQLiteBridge")

	bridge := createBridge.Invoke(module)
	global.Set("__wasmanySQLite", bridge)
	vfs := NewVFS("")
	files := make(map[string][]byte)
	var dbWrites int
	vfs.OnChange = func(op, name string, data []byte) {
		if op == "write" {
			files[name] = bytes.Clone(data)
			dbWrites++
		}
	}
	first := bootSDKIPAWithVFS(t, app, nil, vfs)
	p := sqliteSDKSave(t, first)
	if !bytes.HasPrefix(files[p], []byte("SQLite format 3\x00")) || dbWrites != 2 {
		t.Fatalf("expected only file creation and one committed image, found %d writes (%d bytes)", dbWrites, len(files[p]))
	}
	first.CloseSQLite()
	bridge.Call("resetAll")

	newBridge := createBridge.Invoke(module)
	global.Set("__wasmanySQLite", newBridge)
	restored := NewVFS("")
	for p, data := range files {
		restored.WriteFileSilent(p, data)
	}
	second := bootSDKIPAWithVFS(t, app, nil, restored)
	t.Cleanup(second.CloseSQLite)
	sqliteSDKAssertStatus(t, second, "Restored 1 record: café")
	db := testSQLiteCloseV2(t, second)
	if rc := newBridge.Call("exec", int(db), "SELECT 1").Int(); rc == sqliteOK {
		t.Fatal("finalizing the last statement left the deferred close handle open")
	}
}

func TestSQLiteWasmOpenFlagsAndCallbackLifetime(t *testing.T) {
	module := loadSQLiteWasm(t)
	bridge := js.Global().Get("createWasmAnySQLiteBridge").Invoke(module)
	js.Global().Set("__wasmanySQLite", bridge)
	e, _, _, _ := layoutScene()
	t.Cleanup(e.CloseSQLite)
	vfs := e.VFS
	mem := e.RT.Mem
	out := mem.Calloc(1, 8)
	p := vfs.HomeDir + "/Documents/flags.sqlite"
	name := mem.AllocCString(p)
	if rc := sqliteSymbol(t, e, "open_v2", name, out, sqliteOpenReadOnly, 0); rc != sqliteCantOpen || mem.Read64(out) != 0 {
		t.Fatalf("read-only open created missing file: rc=%d handle=%d", rc, mem.Read64(out))
	}
	if rc := sqliteSymbol(t, e, "open", name, out); rc != sqliteOK {
		t.Fatalf("writable open rc=%d", rc)
	}
	first := mem.Read64(out)
	if rc := sqliteSymbol(t, e, "open", name, out); rc != sqliteOK {
		t.Fatalf("second writable open rc=%d", rc)
	}
	second := mem.Read64(out)
	if rc := sqliteSymbol(t, e, "close", first); rc != sqliteOK {
		t.Fatalf("first close rc=%d", rc)
	}
	if rc := sqliteSymbol(t, e, "exec", second, mem.AllocCString("CREATE TABLE test(v)"), 0, 0, 0); rc != sqliteOK {
		t.Fatalf("commit through remaining handle rc=%d", rc)
	}
	if b, ok := vfs.ReadFile(p); !ok || !bytes.HasPrefix(b, []byte("SQLite format 3\x00")) {
		t.Fatal("closing one handle silenced the other handle's VFS callback")
	}
	if rc := sqliteSymbol(t, e, "exec", second,
		mem.AllocCString("PRAGMA journal_mode=WAL; BEGIN; INSERT INTO test VALUES(7); COMMIT"), 0, 0, 0); rc != sqliteOK {
		t.Fatalf("WAL commit rc=%d", rc)
	}
	if rc := sqliteSymbol(t, e, "open_v2", name, out, sqliteOpenReadOnly, 0); rc != sqliteOK {
		t.Fatalf("read-only reopen rc=%d", rc)
	}
	readOnly := mem.Read64(out)
	stmtOut := mem.Calloc(1, 8)
	if rc := sqliteSymbol(t, e, "prepare_v2", readOnly, mem.AllocCString("SELECT v FROM test"), ^uint64(0), stmtOut, 0); rc != sqliteOK {
		t.Fatalf("prepare readonly WAL image rc=%d", rc)
	}
	stmt := mem.Read64(stmtOut)
	if rc := sqliteSymbol(t, e, "step", stmt); rc != sqliteRow || sqliteSymbol(t, e, "column_int", stmt, 0) != 7 {
		t.Fatalf("readonly snapshot missed WAL commit, step rc=%d", rc)
	}
	sqliteSymbol(t, e, "finalize", stmt)
	if rc := sqliteSymbol(t, e, "exec", readOnly, mem.AllocCString("INSERT INTO test VALUES(1)"), 0, 0, 0); rc != 8 {
		t.Fatalf("write through read-only connection returned %d", rc)
	}
	e.CloseSQLite()
	for _, h := range []uint64{second, readOnly} {
		if rc := bridge.Call("exec", int(h), "SELECT 1").Int(); rc == sqliteOK {
			t.Fatal("Env.CloseSQLite left an open bridge handle")
		}
	}
}

func TestSQLiteCopyPackagedDatabase(t *testing.T) {
	module := loadSQLiteWasm(t)
	previous := js.Global().Get("__wasmanySQLite")
	defer js.Global().Set("__wasmanySQLite", previous)
	js.Global().Set("__wasmanySQLite", js.Global().Get("createWasmAnySQLiteBridge").Invoke(module))
	testSQLiteCopyPackagedDatabase(t, NewVFS(""))
}
