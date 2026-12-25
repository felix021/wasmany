package rt

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	sqliteDatabaseClass = "Landroid/database/sqlite/SQLiteDatabase;"
	sqliteHelperClass   = "Landroid/database/sqlite/SQLiteOpenHelper;"
	sqliteMemoryPath    = ":memory:"
)

var (
	errSQLiteClosed = errors.New("database is closed")
	errSQLiteInUse  = errors.New("database is in a transaction on another connection or thread")
)

type sqliteConnections struct {
	files     map[string]*sqliteConnection
	databases map[*sqliteDatabase]struct{}
	closed    bool
}

type sqliteConnection struct {
	backend sqlDBHandle
	users   int
	owner   *sqliteDatabase
	txnDone chan struct{}
}

type sqliteTransaction struct {
	successful bool
	failed     bool
	ending     bool
	listener   *vm.Object
}

type sqliteDatabase struct {
	env    *Env
	path   string
	conn   *sqliteConnection
	thread *vm.Object
	tx     []sqliteTransaction
}

func (e *Env) sqliteThread() *vm.Object {
	if e.ActiveThread != nil {
		return e.ActiveThread
	}
	return e.MainThread
}

func (e *Env) openSQLite(pathName string) (*sqliteDatabase, error) {
	if e.sqliteDBs == nil {
		e.sqliteDBs = &sqliteConnections{
			files: make(map[string]*sqliteConnection), databases: make(map[*sqliteDatabase]struct{}),
		}
	}
	pool := e.sqliteDBs
	if pool.closed {
		return nil, errSQLiteClosed
	}
	var conn *sqliteConnection
	if pathName != sqliteMemoryPath {
		pathName = e.VFS.Norm(pathName)
		e.VFS.MkdirAllSilent(path.Dir(pathName))
		conn = pool.files[pathName]
	}
	if conn == nil {
		b, _, err := e.openSQLiteBackend(pathName)
		if err != nil {
			return nil, err
		}
		conn = &sqliteConnection{backend: b}
		if pathName != sqliteMemoryPath {
			pool.files[pathName] = conn
		}
	}
	db := &sqliteDatabase{env: e, path: pathName, conn: conn}
	conn.users++
	pool.databases[db] = struct{}{}
	return db, nil
}

func (d *sqliteDatabase) access() error {
	if d == nil {
		return errSQLiteClosed
	}
	thread := d.env.sqliteThread()
	for d.conn != nil && !d.env.sqliteDBs.closed {
		owner := d.conn.owner
		if owner == nil || owner == d && owner.thread == thread {
			return nil
		}
		if owner.thread == thread {
			// This thread cannot end its own transaction while blocked on
			// a second logical handle to the same underlying connection.
			return errSQLiteInUse
		}
		done := d.conn.txnDone
		stopped := false
		d.env.VM.YieldGIL(func() {
			select {
			case <-done:
			case <-d.env.VM.Done:
				stopped = true
			}
		})
		if stopped {
			return errSQLiteClosed
		}
	}
	return errSQLiteClosed
}

func (d *sqliteDatabase) releaseTransaction() {
	done := d.conn.txnDone
	d.conn.owner, d.conn.txnDone, d.tx, d.thread = nil, nil, nil, nil
	close(done)
}

func (d *sqliteDatabase) Exec(sql string, args []any) (int64, int64, error) {
	if err := d.access(); err != nil {
		return 0, -1, err
	}
	return d.conn.backend.Exec(sql, args)
}

func (d *sqliteDatabase) Query(sql string, args []any) (*sqlQueryResult, error) {
	if err := d.access(); err != nil {
		return nil, err
	}
	return d.conn.backend.Query(sql, args)
}

func (d *sqliteDatabase) Close() error {
	if d == nil || d.conn == nil {
		return nil
	}
	conn := d.conn
	if conn.owner == d {
		if _, _, err := conn.backend.Exec("ROLLBACK", nil); err != nil && conn.users > 1 {
			return err
		}
		d.releaseTransaction()
	}
	if conn.users == 1 {
		if err := conn.backend.Close(); err != nil {
			return err
		}
		delete(d.env.sqliteDBs.files, d.path)
	}
	conn.users--
	delete(d.env.sqliteDBs.databases, d)
	d.conn = nil
	return nil
}

// deleteSQLiteDatabase closes and evicts any pooled open connection for rawPath
// and deletes the main database file along with any SQLite sidecar files.
func (e *Env) deleteSQLiteDatabase(rawPath string) bool {
	if rawPath == "" || rawPath == sqliteMemoryPath {
		return false
	}
	norm := e.VFS.Norm(rawPath)
	if exists, isDir := e.VFS.Exists(norm); exists && isDir {
		return false
	}
	evicted := false
	if pool := e.sqliteDBs; pool != nil {
		var openHandles []*sqliteDatabase
		for db := range pool.databases {
			if db.path == norm {
				openHandles = append(openHandles, db)
			}
		}
		for _, db := range openHandles {
			_ = db.Close()
			if db.conn != nil {
				db.releaseTransaction()
				db.conn = nil
			}
			delete(pool.databases, db)
			evicted = true
		}
		if conn := pool.files[norm]; conn != nil {
			if conn.txnDone != nil {
				done := conn.txnDone
				conn.owner, conn.txnDone = nil, nil
				close(done)
			}
			_ = conn.backend.Close()
			delete(pool.files, norm)
			evicted = true
		}
	}
	removedMain := e.VFS.Remove(norm)
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		_ = e.VFS.Remove(norm + suffix)
	}
	return removedMain || evicted
}

// CloseSQLite disposes every database opened by this Env. The host should
// call it before replacing the process or resetting the SQLite bridge.
func (e *Env) CloseSQLite() error {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()

	if e.sqliteDBs == nil {
		e.sqliteDBs = &sqliteConnections{closed: true}
		return nil
	}
	e.sqliteDBs.closed = true
	var result error
	for db := range e.sqliteDBs.databases {
		if err := db.Close(); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

func (d *sqliteDatabase) version() (int32, error) {
	result, err := d.Query("PRAGMA user_version", nil)
	if err != nil {
		return 0, err
	}
	if len(result.Rows) != 1 || len(result.Rows[0]) != 1 {
		return 0, fmt.Errorf("SQLite did not return user_version")
	}
	num, ok := result.Rows[0][0].(int64)
	if !ok {
		return 0, fmt.Errorf("SQLite returned a non-integer user_version")
	}
	return int32(num), nil
}

func (d *sqliteDatabase) setVersion(version int32) error {
	_, _, err := d.Exec("PRAGMA user_version = "+strconv.FormatInt(int64(version), 10), nil)
	return err
}

func (d *sqliteDatabase) inTransaction() bool {
	return d != nil && len(d.tx) != 0 && d.thread == d.env.sqliteThread()
}

func (d *sqliteDatabase) begin(mode string) error {
	if err := d.access(); err != nil {
		return err
	}
	if len(d.tx) == 0 {
		if _, _, err := d.conn.backend.Exec(mode, nil); err != nil {
			return err
		}
		d.conn.owner, d.conn.txnDone, d.thread = d, make(chan struct{}), d.env.sqliteThread()
	} else if d.tx[len(d.tx)-1].successful {
		return errors.New("cannot begin a nested transaction after setTransactionSuccessful")
	}
	d.tx = append(d.tx, sqliteTransaction{})
	return nil
}

func (d *sqliteDatabase) markSuccessful() error {
	if !d.inTransaction() {
		return errors.New("no active transaction on this thread")
	}
	head := &d.tx[len(d.tx)-1]
	if head.successful {
		return errors.New("transaction already marked successful")
	}
	head.successful = true
	return nil
}

func (d *sqliteDatabase) end() error {
	if !d.inTransaction() {
		return errors.New("no active transaction on this thread")
	}
	n := len(d.tx) - 1
	head := d.tx[n]
	d.tx = d.tx[:n]
	successful := head.successful && !head.failed
	if n != 0 {
		if !successful {
			d.tx[n-1].failed = true
		}
		return nil
	}
	command := "ROLLBACK"
	if successful {
		command = "COMMIT"
	}
	_, _, err := d.conn.backend.Exec(command, nil)
	if err != nil && successful {
		_, _, _ = d.conn.backend.Exec("ROLLBACK", nil)
	}
	d.releaseTransaction()
	return err
}

func sqliteException(v *vm.VM, err error) *vm.Object {
	if err == nil {
		return nil
	}
	class := "Landroid/database/sqlite/SQLiteException;"
	if errors.Is(err, errSQLiteClosed) {
		class = "Ljava/lang/IllegalStateException;"
	} else if errors.Is(err, errSQLiteInUse) {
		class = "Landroid/database/sqlite/SQLiteDatabaseLockedException;"
	}
	return v.NewThrowable(class, err.Error())
}

func sqliteObjectDatabase(o *vm.Object) *sqliteDatabase {
	if o == nil {
		return nil
	}
	db, _ := o.Data.(*sqliteDatabase)
	return db
}

func (e *Env) sqliteObjectOpen(name string) (vm.Val, *vm.Object) {
	db, err := e.openSQLite(name)
	if err != nil {
		return vm.NullVal(), sqliteException(e.VM, err)
	}
	return vm.RefVal(e.VM.NewObjectWithData(sqliteDatabaseClass, db)), nil
}

func (e *Env) registerSQLiteDatabaseLifecycle() {
	v := e.VM
	const cls = sqliteDatabaseClass
	const cursorFactory = "Landroid/database/sqlite/SQLiteDatabase$CursorFactory;"
	v.RegisterNative(cls, "isOpen", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := sqliteObjectDatabase(self)
		return vm.BoolVal(db != nil && db.conn != nil), nil
	})
	v.RegisterNative(cls, "getVersion", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		version, err := sqliteObjectDatabase(self).version()
		return vm.IntVal(version), sqliteException(v, err)
	})
	v.RegisterNative(cls, "setVersion", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), sqliteException(v, sqliteObjectDatabase(self).setVersion(args[0].Int()))
	})
	v.RegisterNative(cls, "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if db := sqliteObjectDatabase(self); db != nil {
			return vm.RefVal(v.NewString(db.path)), nil
		}
		return vm.NullVal(), sqliteException(v, errSQLiteClosed)
	})
	for _, name := range []string{"inTransaction", "isDbLockedByCurrentThread"} {
		v.RegisterNative(cls, name, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(sqliteObjectDatabase(self).inTransaction()), nil
		})
	}
	v.RegisterHostInterface("Landroid/database/sqlite/SQLiteTransactionListener;")
	for _, tx := range [...]struct{ method, listenerMethod, sql string }{
		{"beginTransaction", "beginTransactionWithListener", "BEGIN EXCLUSIVE"},
		{"beginTransactionNonExclusive", "beginTransactionWithListenerNonExclusive", "BEGIN IMMEDIATE"},
	} {
		txSpec := tx
		v.RegisterNative(cls, txSpec.method, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			db := sqliteObjectDatabase(self)
			if db != nil && db.inTransaction() && db.tx[len(db.tx)-1].successful {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "transaction already marked successful")
			}
			return vm.NullVal(), sqliteException(v, db.begin(txSpec.sql))
		})
		v.RegisterNative(cls, txSpec.listenerMethod, "(Landroid/database/sqlite/SQLiteTransactionListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			db := sqliteObjectDatabase(self)
			if db != nil && db.inTransaction() && db.tx[len(db.tx)-1].successful {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "transaction already marked successful")
			}
			if err := db.begin(txSpec.sql); err != nil {
				return vm.NullVal(), sqliteException(v, err)
			}
			if listener := args[0].Ref; listener != nil {
				db.tx[len(db.tx)-1].listener = listener
				if _, exc := v.CallVirtual(listener, "onBegin", "()V"); exc != nil {
					_ = db.end()
					return vm.NullVal(), exc
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(cls, "setTransactionSuccessful", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if err := sqliteObjectDatabase(self).markSuccessful(); err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", err.Error())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "endTransaction", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := sqliteObjectDatabase(self)
		if !db.inTransaction() {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "no active transaction on this thread")
		}
		frameIdx := len(db.tx) - 1
		if db.tx[frameIdx].ending {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "transaction is already ending")
		}
		db.tx[frameIdx].ending = true
		successful := db.tx[frameIdx].successful && !db.tx[frameIdx].failed
		listener := db.tx[frameIdx].listener
		var listenerExc *vm.Object
		if listener != nil {
			if successful {
				if _, exc := v.CallVirtual(listener, "onCommit", "()V"); exc != nil {
					listenerExc = exc
					successful = false
				}
			} else {
				if _, exc := v.CallVirtual(listener, "onRollback", "()V"); exc != nil {
					listenerExc = exc
				}
			}
		}
		if db == nil || db.conn == nil || len(db.tx) <= frameIdx {
			return vm.NullVal(), listenerExc
		}
		if len(db.tx) > frameIdx+1 {
			successful = false
		}
		db.tx = db.tx[:frameIdx]
		if frameIdx != 0 {
			if !successful {
				db.tx[frameIdx-1].failed = true
			}
			return vm.NullVal(), listenerExc
		}
		command := "ROLLBACK"
		if successful {
			command = "COMMIT"
		}
		_, _, err := db.conn.backend.Exec(command, nil)
		if err != nil && successful {
			_, _, _ = db.conn.backend.Exec("ROLLBACK", nil)
		}
		db.releaseTransaction()
		if listenerExc != nil {
			return vm.NullVal(), listenerExc
		}
		return vm.NullVal(), sqliteException(v, err)
	})
	v.RegisterNative(cls, "setForeignKeyConstraintsEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := sqliteObjectDatabase(self)
		if db.inTransaction() {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "transaction in progress")
		}
		mode := "OFF"
		if args[0].Bool() {
			mode = "ON"
		}
		_, _, err := db.Exec("PRAGMA foreign_keys = "+mode, nil)
		return vm.NullVal(), sqliteException(v, err)
	})
	v.RegisterNative(cls, "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), sqliteException(v, sqliteObjectDatabase(self).Close())
	})
	for _, sig := range []string{
		"(Ljava/lang/String;" + cursorFactory + ")" + cls,
		"(Ljava/lang/String;" + cursorFactory + "Landroid/database/DatabaseErrorHandler;)" + cls,
		"(Ljava/io/File;" + cursorFactory + ")" + cls,
	} {
		v.RegisterNative(cls, "openOrCreateDatabase", sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "database path is null")
			}
			name := v.GoString(args[0].Ref)
			if strings.HasPrefix(sig, "(Ljava/io/File;") {
				filePath, ex := v.CallVirtual(args[0].Ref, "getPath", "()Ljava/lang/String;")
				if ex != nil {
					return vm.NullVal(), ex
				}
				name = v.GoString(filePath.Ref)
			}
			if name == "" {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "database path is empty")
			}
			return e.sqliteObjectOpen(name)
		})
	}
	v.RegisterNative(cls, "create", "("+cursorFactory+")"+cls, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return e.sqliteObjectOpen(sqliteMemoryPath)
	})
}
