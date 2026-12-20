//go:build !js && cgo

package rt

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int bind_text_copy(sqlite3_stmt *s, int idx, const char *str, int n) {
    return sqlite3_bind_text(s, idx, str, n, SQLITE_TRANSIENT);
}
static int bind_blob_copy(sqlite3_stmt *s, int idx, const void *buf, int n) {
    return sqlite3_bind_blob(s, idx, buf, n, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"fmt"
	"os"
	"sync"
	"unsafe"
)

type nativeSQLiteDB struct {
	mu   sync.Mutex
	db   *C.sqlite3
	vfs  *VFS
	path string
	host string
}

func (e *Env) openSQLiteBackend(guestPath string) (sqlDBHandle, bool, error) {
	host := sqliteMemoryPath
	isNew := true
	if guestPath != sqliteMemoryPath {
		if e.VFS.RootDir == "" {
			return nil, false, fmt.Errorf("native file SQLite requires a VFS root")
		}
		host = e.VFS.HostPath(guestPath)
		if info, err := os.Stat(host); err == nil {
			isNew = info.Size() == 0
		} else if os.IsNotExist(err) {
			if data, ok := e.VFS.ReadFileView(guestPath); ok && len(data) != 0 {
				if err := os.WriteFile(host, data, 0600); err != nil {
					return nil, false, err
				}
				isNew = false
			}
		} else {
			return nil, false, err
		}
	}
	cpath := C.CString(host)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	rc := C.sqlite3_open(cpath, &db)
	if rc != C.SQLITE_OK {
		msg := C.GoString(C.sqlite3_errmsg(db))
		if db != nil {
			C.sqlite3_close(db)
		}
		return nil, false, fmt.Errorf("open SQLite database: %s (%d)", msg, int(rc))
	}
	ndb := &nativeSQLiteDB{db: db}
	if guestPath != sqliteMemoryPath {
		ndb.vfs, ndb.path, ndb.host = e.VFS, guestPath, host
		e.VFS.RegisterSyncer(guestPath, ndb.sync)
	}
	return ndb, isNew, nil
}

func (n *nativeSQLiteDB) sync() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.db != nil && C.sqlite3_get_autocommit(n.db) != 0 {
		// Merge committed WAL pages before exposing a standalone image.
		var log, checkpointed C.int
		if C.sqlite3_wal_checkpoint_v2(n.db, nil, C.SQLITE_CHECKPOINT_PASSIVE, &log, &checkpointed) == C.SQLITE_OK && log == checkpointed {
			n.refreshVFS()
		}
	}
}

func (n *nativeSQLiteDB) refreshVFS() {
	if data, err := os.ReadFile(n.host); err == nil {
		n.vfs.setFileView(n.path, data, false)
	}
}

func bindNativeArgs(stmt *C.sqlite3_stmt, args []any) {
	for i, a := range args {
		idx := C.int(i + 1)
		switch x := a.(type) {
		case nil:
			C.sqlite3_bind_null(stmt, idx)
		case int64:
			C.sqlite3_bind_int64(stmt, idx, C.sqlite3_int64(x))
		case int32:
			C.sqlite3_bind_int(stmt, idx, C.int(x))
		case int:
			C.sqlite3_bind_int64(stmt, idx, C.sqlite3_int64(x))
		case float64:
			C.sqlite3_bind_double(stmt, idx, C.double(x))
		case string:
			cs := C.CString(x)
			C.bind_text_copy(stmt, idx, cs, C.int(len(x)))
			C.free(unsafe.Pointer(cs))
		case []byte:
			if len(x) == 0 {
				C.sqlite3_bind_zeroblob(stmt, idx, 0)
			} else {
				C.bind_blob_copy(stmt, idx, unsafe.Pointer(&x[0]), C.int(len(x)))
			}
		default:
			s := fmt.Sprint(x)
			cs := C.CString(s)
			C.bind_text_copy(stmt, idx, cs, C.int(len(s)))
			C.free(unsafe.Pointer(cs))
		}
	}
}

func (n *nativeSQLiteDB) Exec(sqlStr string, args []any) (int64, int64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.db == nil {
		return 0, -1, errSQLiteClosed
	}
	csql := C.CString(sqlStr)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(n.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return 0, -1, fmt.Errorf("sqlite prepare: %s", C.GoString(C.sqlite3_errmsg(n.db)))
	}
	if stmt == nil {
		return 0, -1, nil
	}
	bindNativeArgs(stmt, args)
	rc := C.sqlite3_step(stmt)
	for rc == C.SQLITE_ROW {
		rc = C.sqlite3_step(stmt)
	}
	if rc != C.SQLITE_DONE {
		err := fmt.Errorf("sqlite step: %s", C.GoString(C.sqlite3_errmsg(n.db)))
		C.sqlite3_finalize(stmt)
		return 0, -1, err
	}
	if rc := C.sqlite3_finalize(stmt); rc != C.SQLITE_OK {
		return 0, -1, fmt.Errorf("sqlite finalize: %s", C.GoString(C.sqlite3_errmsg(n.db)))
	}
	return int64(C.sqlite3_changes(n.db)), int64(C.sqlite3_last_insert_rowid(n.db)), nil
}

func (n *nativeSQLiteDB) Query(sqlStr string, args []any) (*sqlQueryResult, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.db == nil {
		return nil, errSQLiteClosed
	}
	csql := C.CString(sqlStr)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(n.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("sqlite prepare: %s (sql=%s)", C.GoString(C.sqlite3_errmsg(n.db)), sqlStr)
	}
	if stmt == nil {
		return &sqlQueryResult{}, nil
	}
	defer C.sqlite3_finalize(stmt)
	bindNativeArgs(stmt, args)
	colCnt := int(C.sqlite3_column_count(stmt))
	cols := make([]string, colCnt)
	for i := 0; i < colCnt; i++ {
		cols[i] = C.GoString(C.sqlite3_column_name(stmt, C.int(i)))
	}
	var rows [][]any
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, fmt.Errorf("sqlite step: %s", C.GoString(C.sqlite3_errmsg(n.db)))
		}
		row := make([]any, colCnt)
		for i := 0; i < colCnt; i++ {
			t := C.sqlite3_column_type(stmt, C.int(i))
			switch t {
			case C.SQLITE_NULL:
				row[i] = nil
			case C.SQLITE_INTEGER:
				row[i] = int64(C.sqlite3_column_int64(stmt, C.int(i)))
			case C.SQLITE_FLOAT:
				row[i] = float64(C.sqlite3_column_double(stmt, C.int(i)))
			case C.SQLITE_BLOB:
				p := C.sqlite3_column_blob(stmt, C.int(i))
				ln := C.sqlite3_column_bytes(stmt, C.int(i))
				if p != nil && ln > 0 {
					row[i] = C.GoBytes(p, ln)
				} else {
					row[i] = []byte{}
				}
			default:
				p := (*C.char)(unsafe.Pointer(C.sqlite3_column_text(stmt, C.int(i))))
				ln := C.sqlite3_column_bytes(stmt, C.int(i))
				if p != nil {
					row[i] = C.GoStringN(p, ln)
				} else {
					row[i] = ""
				}
			}
		}
		rows = append(rows, row)
	}
	return &sqlQueryResult{Columns: cols, Rows: rows}, nil
}

func (n *nativeSQLiteDB) Close() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.db == nil {
		return nil
	}
	if rc := C.sqlite3_close(n.db); rc != C.SQLITE_OK {
		return fmt.Errorf("close SQLite database: %s", C.GoString(C.sqlite3_errmsg(n.db)))
	}
	n.db = nil
	if n.vfs != nil {
		n.vfs.UnregisterSyncer(n.path)
		n.refreshVFS()
	}
	return nil
}
