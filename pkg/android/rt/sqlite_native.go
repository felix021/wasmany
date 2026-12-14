//go:build !js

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
	"sync"
	"unsafe"
)

type nativeSQLiteDB struct {
	mu sync.Mutex
	db *C.sqlite3
}

var (
	nativeDBsMu sync.Mutex
	nativeDBs   = make(map[string]*nativeSQLiteDB)
)

func (e *Env) openSQLiteBackend(guestPath string) (sqlDBHandle, bool, error) {
	hp := e.VFS.HostPath(guestPath)
	nativeDBsMu.Lock()
	defer nativeDBsMu.Unlock()
	if existing, ok := nativeDBs[hp]; ok {
		return existing, false, nil
	}
	cpath := C.CString(hp)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	rc := C.sqlite3_open(cpath, &db)
	if rc != C.SQLITE_OK {
		return nil, false, fmt.Errorf("sqlite3_open(%s): rc=%d", hp, int(rc))
	}
	ndb := &nativeSQLiteDB{db: db}
	nativeDBs[hp] = ndb
	return ndb, true, nil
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
				C.sqlite3_bind_null(stmt, idx)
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
	csql := C.CString(sqlStr)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(n.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return 0, -1, fmt.Errorf("sqlite prepare: %s (sql=%s)", C.GoString(C.sqlite3_errmsg(n.db)), sqlStr)
	}
	defer C.sqlite3_finalize(stmt)
	bindNativeArgs(stmt, args)
	rc := C.sqlite3_step(stmt)
	if rc != C.SQLITE_DONE && rc != C.SQLITE_ROW {
		return 0, -1, fmt.Errorf("sqlite step: %s (sql=%s)", C.GoString(C.sqlite3_errmsg(n.db)), sqlStr)
	}
	return int64(C.sqlite3_changes(n.db)), int64(C.sqlite3_last_insert_rowid(n.db)), nil
}

func (n *nativeSQLiteDB) Query(sqlStr string, args []any) (*sqlQueryResult, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	csql := C.CString(sqlStr)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(n.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("sqlite prepare: %s (sql=%s)", C.GoString(C.sqlite3_errmsg(n.db)), sqlStr)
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

func (n *nativeSQLiteDB) Close() error { return nil }
