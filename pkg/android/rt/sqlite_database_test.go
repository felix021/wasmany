//go:build cgo && !js

package rt

import (
	"errors"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestSQLiteNestedTransactionsAndClose(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(t.TempDir()))
	path := e.VFS.DataDir + "/databases/state.db"
	open := func(name string) *sqliteDatabase {
		t.Helper()
		db, err := e.openSQLite(name)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	probe := open(path)
	if version, err := probe.version(); version != 0 || err != nil {
		t.Fatalf("new database version %d: %v", version, err)
	}
	if err := probe.setVersion(7); err != nil {
		t.Fatal(err)
	}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	first, second := open(path), open(path)
	if version, err := first.version(); version != 7 || err != nil {
		t.Fatalf("reopened database version %d: %v", version, err)
	}
	if first.conn != second.conn {
		t.Fatal("named handles in the same process did not share one physical connection")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(db *sqliteDatabase, q string) {
		t.Helper()
		_, _, err := db.Exec(q, nil)
		must(err)
	}
	rows := func(db *sqliteDatabase, want int) {
		t.Helper()
		result, err := db.Query("SELECT * FROM sample", nil)
		if err != nil || len(result.Rows) != want {
			t.Fatalf("rows = %v, err %v, want %d rows", result, err, want)
		}
	}
	exec(first, "CREATE TABLE sample (id INTEGER PRIMARY KEY)")
	must(first.begin("BEGIN EXCLUSIVE"))
	exec(first, "INSERT INTO sample VALUES (1)")
	if _, err := second.Query("SELECT * FROM sample", nil); !errors.Is(err, errSQLiteInUse) {
		t.Fatalf("other handle entered transaction: %v", err)
	}
	e.ActiveThread = e.VM.NewObject("Ljava/lang/Thread;")
	if first.inTransaction() || first.markSuccessful() == nil {
		t.Fatal("other thread owned transaction")
	}
	e.ActiveThread = nil
	must(first.begin("BEGIN EXCLUSIVE"))
	exec(first, "INSERT INTO sample VALUES (2)")
	must(first.end())
	must(first.markSuccessful())
	must(first.end())
	rows(second, 0)

	must(first.begin("BEGIN IMMEDIATE"))
	must(first.begin("BEGIN IMMEDIATE"))
	exec(first, "INSERT INTO sample VALUES (3)")
	must(first.markSuccessful())
	must(first.end())
	must(first.markSuccessful())
	must(first.end())
	rows(second, 1)

	must(first.begin("BEGIN EXCLUSIVE"))
	exec(first, "INSERT INTO sample VALUES (4)")
	must(first.Close())
	rows(second, 1)
	if _, err := first.Query("SELECT * FROM sample", nil); !errors.Is(err, errSQLiteClosed) {
		t.Fatalf("closed database query: %v", err)
	}
	must(e.CloseSQLite())
	if second.conn != nil || len(e.sqliteDBs.databases) != 0 || len(e.sqliteDBs.files) != 0 {
		t.Fatal("host did not close last handle")
	}
	if _, err := e.openSQLite(path); !errors.Is(err, errSQLiteClosed) {
		t.Fatalf("disposed Env reopened a connection: %v", err)
	}
}

func TestSQLiteStatementsReportActualResults(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	value, ex := e.sqliteObjectOpen(sqliteMemoryPath)
	if ex != nil {
		t.Fatal(v.FormatException(ex))
	}
	t.Cleanup(func() { _ = e.CloseSQLite() })
	call := func(obj *vm.Object, name, sig string, args ...vm.Val) vm.Val {
		t.Helper()
		got, ex := v.CallVirtual(obj, name, sig, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return got
	}
	db := value.Ref
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	compile := func(sql string) *vm.Object {
		return call(db, "compileStatement", "(Ljava/lang/String;)Landroid/database/sqlite/SQLiteStatement;", str(sql)).Ref
	}
	call(db, "execSQL", "(Ljava/lang/String;)V", str("CREATE TABLE entries(id INTEGER PRIMARY KEY, title TEXT)"))
	insert := compile("INSERT INTO entries(id, title) VALUES (?, 'saved')")
	call(insert, "bindLong", "(IJ)V", vm.IntVal(1), vm.LongVal(42))
	if got := call(insert, "executeInsert", "()J").Long(); got != 42 {
		t.Fatalf("insert row ID %d, want 42", got)
	}
	if got := call(compile("SELECT title FROM entries"), "simpleQueryForString", "()Ljava/lang/String;"); v.GoString(got.Ref) != "saved" {
		t.Fatalf("query title %q", v.GoString(got.Ref))
	}
	if got := call(compile("SELECT count(*) FROM entries"), "simpleQueryForLong", "()J").Long(); got != 1 {
		t.Fatalf("query count %d, want 1", got)
	}
	if got := call(compile("DELETE FROM entries"), "executeUpdateDelete", "()I").Int(); got != 1 {
		t.Fatalf("deleted %d rows, want 1", got)
	}
	call(db, "close", "()V")
	if _, ex := v.CallVirtual(insert, "executeInsert", "()J"); ex == nil || ex.Class.Descriptor != "Ljava/lang/IllegalStateException;" {
		t.Fatalf("closed connection statement error %v", ex)
	}
}

func TestSQLiteOpenHelperSerializesCreation(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	t.Cleanup(func() { _ = e.CloseSQLite() })
	const helperClass = "Lexample/ConcurrentSQLiteHelper;"
	const signature = "()" + sqliteDatabaseClass
	v.RegisterHostClass(helperClass, sqliteHelperClass)
	helper := v.NewObject(helperClass)
	if _, ex := v.CallVirtual(helper, "<init>",
		"(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V",
		vm.NullVal(), vm.NullVal(), vm.NullVal(), vm.IntVal(1)); ex != nil {
		t.Fatal(v.FormatException(ex))
	}
	inCreate, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	var creates int
	v.RegisterNative(helperClass, "onCreate", "("+sqliteDatabaseClass+")V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		creates++
		if _, ex := v.CallVirtual(self, "getWritableDatabase", signature); ex == nil ||
			ex.Class.Descriptor != "Ljava/lang/IllegalStateException;" {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/AssertionError;", "recursive open should fail")
		}
		close(inCreate)
		v.YieldGIL(func() { <-release })
		_, _, err := sqliteObjectDatabase(args[0].Ref).Exec("CREATE TABLE data(id INTEGER)", nil)
		return vm.NullVal(), sqliteException(v, err)
	})
	type opened struct{ db, ex *vm.Object }
	done := make(chan opened, 2)
	start := func(name string, entered chan struct{}) {
		t.Helper()
		if !v.SpawnThread(func() {
			if entered != nil {
				close(entered)
			}
			res, ex := v.CallVirtual(helper, name, signature)
			done <- opened{res.Ref, ex}
		}) {
			t.Fatal("could not start guest thread")
		}
	}
	await := func(c <-chan struct{}) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(2 * time.Second):
			t.Fatal("guest thread did not reach database open")
		}
	}
	start("getWritableDatabase", nil)
	await(inCreate)
	second := make(chan struct{})
	start("getReadableDatabase", second)
	await(second)
	close(release)
	var first *vm.Object
	for range 2 {
		select {
		case r := <-done:
			if r.ex != nil || r.db == nil {
				t.Fatalf("concurrent open failed: %s", v.FormatException(r.ex))
			}
			if first != nil && r.db != first {
				t.Fatal("concurrent open returned a different database object")
			}
			first = r.db
		case <-time.After(2 * time.Second):
			t.Fatal("concurrent open did not finish")
		}
	}
	if creates != 1 {
		t.Fatalf("onCreate ran %d times", creates)
	}
}

func TestSQLiteJavaTransactionEntryPoints(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	t.Cleanup(func() { _ = e.CloseSQLite() })
	for _, begin := range []string{"beginTransaction", "beginTransactionNonExclusive"} {
		t.Run(begin, func(t *testing.T) {
			value, ex := e.sqliteObjectOpen(sqliteMemoryPath)
			if ex != nil {
				t.Fatal(v.FormatException(ex))
			}
			call := func(method, desc string, args ...vm.Val) vm.Val {
				t.Helper()
				result, ex := v.CallVirtual(value.Ref, method, desc, args...)
				if ex != nil {
					t.Fatalf("%s: %s", method, v.FormatException(ex))
				}
				return result
			}
			exec := func(sql string) {
				call("execSQL", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(sql)))
			}
			exec("CREATE TABLE sample (id INTEGER PRIMARY KEY)")
			call(begin, "()V")
			if !call("inTransaction", "()Z").Bool() {
				t.Fatal("Java transaction entry point did not start a real transaction")
			}
			exec("INSERT INTO sample VALUES (1)")
			call("setTransactionSuccessful", "()V")
			call("endTransaction", "()V")
			call(begin, "()V")
			exec("INSERT INTO sample VALUES (2)")
			call("endTransaction", "()V")
			res, err := sqliteObjectDatabase(value.Ref).Query("SELECT id FROM sample ORDER BY id", nil)
			if err != nil || len(res.Rows) != 1 || res.Rows[0][0] != int64(1) {
				t.Fatalf("want only committed row 1, got %v, %v", res, err)
			}
		})
	}
}

func TestSQLiteOtherThreadWaitsForCommittedRows(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	t.Cleanup(func() { _ = e.CloseSQLite() })
	v.LockGIL()
	locked := true
	defer func() {
		if locked {
			v.UnlockGIL()
		}
	}()
	db, err := e.openSQLite(sqliteMemoryPath)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		if _, _, err := db.Exec(sql, nil); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE sample (id INTEGER)")
	if err := db.begin("BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO sample VALUES (42)")

	started := make(chan struct{})
	finished := make(chan error, 1)
	if !v.SpawnThread(func() {
		prev := e.ActiveThread
		e.ActiveThread = v.NewObject("Ljava/lang/Thread;")
		defer func() { e.ActiveThread = prev }()
		close(started)
		result, err := db.Query("SELECT id FROM sample", nil)
		if err == nil && (len(result.Rows) != 1 || result.Rows[0][0] != int64(42)) {
			err = errors.New("reader did not see committed row")
		}
		finished <- err
	}) {
		t.Fatal("could not start database reader")
	}
	v.UnlockGIL()
	locked = false
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not start")
	}
	v.LockGIL()
	locked = true
	select {
	case err := <-finished:
		t.Fatalf("reader finished before the transaction ended: %v", err)
	default:
	}
	if err := db.markSuccessful(); err != nil {
		t.Fatal(err)
	}
	if err := db.end(); err != nil {
		t.Fatal(err)
	}
	v.UnlockGIL()
	locked = false
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reader was not woken after commit")
	}
}
