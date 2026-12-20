//go:build !js

package frameworks

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int my_bind_text(sqlite3_stmt *s, int idx, const char *v, int n) {
    return sqlite3_bind_text(s, idx, v, n, SQLITE_TRANSIENT);
}
static int my_bind_blob(sqlite3_stmt *s, int idx, const void *v, int n) {
    return sqlite3_bind_blob(s, idx, v, n, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"strings"
	"unsafe"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func (e *Env) RegisterSQLite() {
	rt := e.RT
	dbs := make(map[uint64]*C.sqlite3)
	stmts := make(map[uint64]*C.sqlite3_stmt)
	e.closeSQLite = func() {
		for _, stmt := range stmts {
			C.sqlite3_finalize(stmt)
		}
		for _, db := range dbs {
			C.sqlite3_close_v2(db)
		}
		clear(stmts)
		clear(dbs)
	}
	var nextHandle uint64 = 0x50000100
	allocHandle := func() uint64 {
		h := nextHandle
		nextHandle += 16
		return h
	}

	openFn := func(rt *objc.Runtime, hasFlags bool) {
		guestPath := rt.Mem.ReadCString(rt.CPU.X[0])
		outPtr := rt.CPU.X[1]
		if outPtr == 0 {
			rt.CPU.X[0] = sqliteMisuse
			return
		}
		hostPath := guestPath
		if hasFlags && rt.CPU.X[2]&sqliteOpenMemory != 0 {
			hostPath = ":memory:"
		}
		if hostPath != ":memory:" && hostPath != "" {
			if e.VFS.HostRoot == "" {
				rt.Mem.Write64(outPtr, 0)
				rt.CPU.X[0] = sqliteCantOpen
				return
			}
			hostPath = e.VFS.HostPath(hostPath)
		}
		cPath := C.CString(hostPath)
		defer C.free(unsafe.Pointer(cPath))
		var db *C.sqlite3
		var rc C.int
		if hasFlags {
			flags := C.int(rt.CPU.X[2])
			rc = C.sqlite3_open_v2(cPath, &db, flags, nil)
		} else {
			rc = C.sqlite3_open(cPath, &db)
		}
		var h uint64
		if db != nil {
			h = allocHandle()
			dbs[h] = db
		}
		rt.Mem.Write64(outPtr, h)
		rt.CPU.X[0] = uint64(int64(rc))
	}

	rt.RegisterSymbol("_sqlite3_open", func(rt *objc.Runtime) { openFn(rt, false) })
	rt.RegisterSymbol("_sqlite3_open_v2", func(rt *objc.Runtime) { openFn(rt, true) })
	closeDB := func(rt *objc.Runtime, deferred bool) {
		h := rt.CPU.X[0]
		db := dbs[h]
		rt.CPU.X[0] = sqliteOK
		if db == nil {
			return
		}
		var rc C.int
		if deferred {
			rc = C.sqlite3_close_v2(db)
		} else {
			rc = C.sqlite3_close(db)
		}
		if rc == sqliteOK {
			delete(dbs, h)
		}
		rt.CPU.X[0] = uint64(int64(rc))
	}
	rt.RegisterSymbol("_sqlite3_close", func(rt *objc.Runtime) { closeDB(rt, false) })
	rt.RegisterSymbol("_sqlite3_close_v2", func(rt *objc.Runtime) { closeDB(rt, true) })

	rt.RegisterSymbol("_sqlite3_exec", func(rt *objc.Runtime) {
		db := dbs[rt.CPU.X[0]]
		sqlStr := rt.Mem.ReadCString(rt.CPU.X[1])
		errMsgOut := rt.CPU.X[4]
		if db == nil {
			rt.CPU.X[0] = 21 // SQLITE_MISUSE
			return
		}
		cSQL := C.CString(sqlStr)
		defer C.free(unsafe.Pointer(cSQL))
		var cErr *C.char
		rc := C.sqlite3_exec(db, cSQL, nil, nil, &cErr)
		if cErr != nil {
			if errMsgOut != 0 {
				rt.Mem.Write64(errMsgOut, rt.Mem.AllocCString(C.GoString(cErr)))
			}
			C.sqlite3_free(unsafe.Pointer(cErr))
		} else if errMsgOut != 0 {
			rt.Mem.Write64(errMsgOut, 0)
		}
		rt.CPU.X[0] = uint64(int64(rc))
	})
	rt.RegisterSymbol("_sqlite3_prepare_v2", func(rt *objc.Runtime) {
		db := dbs[rt.CPU.X[0]]
		sqlPtr := rt.CPU.X[1]
		nByte := int32(rt.CPU.X[2])
		outStmt := rt.CPU.X[3]
		outTail := rt.CPU.X[4]
		if db == nil {
			rt.CPU.X[0] = 21
			return
		}
		var sqlStr string
		if nByte < 0 {
			sqlStr = rt.Mem.ReadCString(sqlPtr)
		} else {
			sqlStr = string(rt.Mem.ReadBytes(sqlPtr, uint64(nByte)))
		}
		cSQL := C.CString(sqlStr)
		defer C.free(unsafe.Pointer(cSQL))
		var stmt *C.sqlite3_stmt
		var cTail *C.char
		rc := C.sqlite3_prepare_v2(db, cSQL, C.int(len(sqlStr)), &stmt, &cTail)
		if rc != 0 && !strings.Contains(sqlStr, "SettingDB") && !strings.Contains(sqlStr, "FrequenceDB") {
			rt.Log("[sqlite] prepare ERR rc=%d msg=%s sql=%s", int(rc), C.GoString(C.sqlite3_errmsg(db)), sqlStr)
		}
		if stmt != nil {
			h := allocHandle()
			stmts[h] = stmt
			if outStmt != 0 {
				rt.Mem.Write64(outStmt, h)
			}
		} else if outStmt != 0 {
			rt.Mem.Write64(outStmt, 0)
		}
		if outTail != 0 {
			if cTail != nil {
				diff := uintptr(unsafe.Pointer(cTail)) - uintptr(unsafe.Pointer(cSQL))
				rt.Mem.Write64(outTail, sqlPtr+uint64(diff))
			} else {
				rt.Mem.Write64(outTail, 0)
			}
		}
		rt.CPU.X[0] = uint64(int64(rc))
	})
	rt.RegisterSymbol("_sqlite3_step", func(rt *objc.Runtime) {
		stmt := stmts[rt.CPU.X[0]]
		if stmt == nil {
			rt.CPU.X[0] = 21
			return
		}
		rt.CPU.X[0] = uint64(int64(C.sqlite3_step(stmt)))
	})
	rt.RegisterSymbol("_sqlite3_reset", func(rt *objc.Runtime) {
		stmt := stmts[rt.CPU.X[0]]
		if stmt == nil {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = uint64(int64(C.sqlite3_reset(stmt)))
	})
	rt.RegisterSymbol("_sqlite3_finalize", func(rt *objc.Runtime) {
		h := rt.CPU.X[0]
		if stmt, ok := stmts[h]; ok {
			rc := C.sqlite3_finalize(stmt)
			delete(stmts, h)
			rt.CPU.X[0] = uint64(int64(rc))
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sqlite3_bind_null", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_null(stmt, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_bind_int", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_int(stmt, C.int(rt.CPU.X[1]), C.int(int32(rt.CPU.X[2])))))
		}
	})
	rt.RegisterSymbol("_sqlite3_bind_int64", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_int64(stmt, C.int(rt.CPU.X[1]), C.sqlite3_int64(int64(rt.CPU.X[2])))))
		}
	})
	rt.RegisterSymbol("_sqlite3_bind_double", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_double(stmt, C.int(rt.CPU.X[1]), C.double(rt.CPU.GetD(0)))))
		}
	})
	rt.RegisterSymbol("_sqlite3_bind_text", func(rt *objc.Runtime) {
		stmt := stmts[rt.CPU.X[0]]
		idx := C.int(rt.CPU.X[1])
		ptr := rt.CPU.X[2]
		n := int32(rt.CPU.X[3])
		if stmt == nil {
			rt.CPU.X[0] = 21
			return
		}
		if ptr == 0 {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_null(stmt, idx)))
			return
		}
		var s string
		if n < 0 {
			s = rt.Mem.ReadCString(ptr)
		} else {
			s = string(rt.Mem.ReadBytes(ptr, uint64(n)))
		}
		cs := C.CString(s)
		defer C.free(unsafe.Pointer(cs))
		rt.CPU.X[0] = uint64(int64(C.my_bind_text(stmt, idx, cs, C.int(len(s)))))
	})
	rt.RegisterSymbol("_sqlite3_bind_blob", func(rt *objc.Runtime) {
		stmt := stmts[rt.CPU.X[0]]
		idx := C.int(rt.CPU.X[1])
		ptr := rt.CPU.X[2]
		n := int(int32(rt.CPU.X[3]))
		if stmt == nil {
			rt.CPU.X[0] = 21
			return
		}
		if ptr == 0 {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_null(stmt, idx)))
			return
		}
		if n == 0 {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_zeroblob(stmt, idx, 0)))
			return
		}
		if n < 0 {
			rt.CPU.X[0] = sqliteMisuse
			return
		}
		b := rt.Mem.ReadBytes(ptr, uint64(n))
		cb := C.CBytes(b)
		defer C.free(cb)
		rt.CPU.X[0] = uint64(int64(C.my_bind_blob(stmt, idx, cb, C.int(len(b)))))
	})
	rt.RegisterSymbol("_sqlite3_bind_parameter_count", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_parameter_count(stmt)))
		}
	})
	rt.RegisterSymbol("_sqlite3_bind_parameter_index", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			cs := C.CString(rt.Mem.ReadCString(rt.CPU.X[1]))
			defer C.free(unsafe.Pointer(cs))
			rt.CPU.X[0] = uint64(int64(C.sqlite3_bind_parameter_index(stmt, cs)))
		}
	})
	rt.RegisterSymbol("_sqlite3_column_count", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_column_count(stmt)))
		}
	})
	rt.RegisterSymbol("_sqlite3_data_count", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_data_count(stmt)))
		}
	})
	rt.RegisterSymbol("_sqlite3_column_type", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_column_type(stmt, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_column_name", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			p := C.sqlite3_column_name(stmt, C.int(rt.CPU.X[1]))
			if p != nil {
				rt.CPU.X[0] = rt.Mem.AllocCString(C.GoString(p))
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sqlite3_column_int", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_column_int(stmt, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_column_int64", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_column_int64(stmt, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_column_double", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.SetD(0, float64(C.sqlite3_column_double(stmt, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_column_text", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			col := C.int(rt.CPU.X[1])
			p := C.sqlite3_column_text(stmt, col)
			if p != nil {
				n := int(C.sqlite3_column_bytes(stmt, col))
				b := C.GoBytes(unsafe.Pointer(p), C.int(n))
				gp := rt.Mem.Malloc(uint64(n + 1))
				rt.Mem.WriteBytes(gp, append(b, 0))
				rt.CPU.X[0] = gp
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sqlite3_column_blob", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			col := C.int(rt.CPU.X[1])
			p := C.sqlite3_column_blob(stmt, col)
			n := int(C.sqlite3_column_bytes(stmt, col))
			if p != nil && n > 0 {
				b := C.GoBytes(p, C.int(n))
				gp := rt.Mem.Malloc(uint64(n))
				rt.Mem.WriteBytes(gp, b)
				rt.CPU.X[0] = gp
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sqlite3_column_bytes", func(rt *objc.Runtime) {
		if stmt := stmts[rt.CPU.X[0]]; stmt != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_column_bytes(stmt, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_changes", func(rt *objc.Runtime) {
		if db := dbs[rt.CPU.X[0]]; db != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_changes(db)))
		}
	})
	rt.RegisterSymbol("_sqlite3_last_insert_rowid", func(rt *objc.Runtime) {
		if db := dbs[rt.CPU.X[0]]; db != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_last_insert_rowid(db)))
		}
	})
	rt.RegisterSymbol("_sqlite3_errcode", func(rt *objc.Runtime) {
		if db := dbs[rt.CPU.X[0]]; db != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_errcode(db)))
		}
	})
	rt.RegisterSymbol("_sqlite3_errmsg", func(rt *objc.Runtime) {
		if db := dbs[rt.CPU.X[0]]; db != nil {
			rt.CPU.X[0] = rt.Mem.AllocCString(C.GoString(C.sqlite3_errmsg(db)))
			return
		}
		rt.CPU.X[0] = rt.Mem.AllocCString("no db")
	})
	rt.RegisterSymbol("_sqlite3_libversion", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.AllocCString(C.GoString(C.sqlite3_libversion()))
	})
	rt.RegisterSymbol("_sqlite3_threadsafe", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_sqlite3_busy_timeout", func(rt *objc.Runtime) {
		if db := dbs[rt.CPU.X[0]]; db != nil {
			rt.CPU.X[0] = uint64(int64(C.sqlite3_busy_timeout(db, C.int(rt.CPU.X[1]))))
		}
	})
	rt.RegisterSymbol("_sqlite3_busy_handler", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_free", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_sqlite3_sleep", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_next_stmt", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_create_function", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_user_data", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
}
