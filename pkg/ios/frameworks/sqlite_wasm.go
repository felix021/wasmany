//go:build js

package frameworks

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"syscall/js"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type wasmSQLiteConnection struct {
	callback   js.Func
	path       string
	closing    bool
	statements int
	lastCode   int
}

type wasmSQLiteStatement struct {
	connection int
	onRow      bool
}

// RegisterSQLite bridges sqlite3_* calls to the Worker-local sql.js instance.
func (e *Env) RegisterSQLite() {
	rt := e.RT
	bridge := func() js.Value {
		return js.Global().Get("__wasmanySQLite")
	}
	connections := make(map[int]*wasmSQLiteConnection)
	statements := make(map[int]*wasmSQLiteStatement)
	writeErrors := make(map[string]bool)
	closed := false

	closeHandle := func(h int) int {
		db := connections[h]
		if db == nil {
			return sqliteOK
		}
		rc := bridge().Call("close", h).Int()
		db.lastCode = rc
		if rc == sqliteOK {
			delete(connections, h)
			if db.path != "" {
				db.callback.Release()
			}
		}
		return rc
	}
	e.closeSQLite = func() {
		closed = true
		b := bridge()
		if b.Type() == js.TypeObject {
			for stmt := range statements {
				b.Call("finalize", stmt)
			}
			for h := range connections {
				b.Call("close", h)
			}
		}
		for _, db := range connections {
			if db.path != "" {
				db.callback.Release()
			}
		}
		clear(statements)
		clear(connections)
		clear(writeErrors)
	}

	open := func(rt *objc.Runtime, useFlags bool) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		out := rt.CPU.X[1]
		rt.CPU.X[0] = sqliteMisuse
		if out == 0 {
			return
		}
		rt.Mem.Write64(out, 0)
		if closed {
			return
		}
		flags := sqliteDefaultFlags
		if useFlags {
			flags = int(rt.CPU.X[2])
		}
		switch flags & (sqliteOpenReadOnly | sqliteOpenReadWrite | sqliteOpenCreate) {
		case sqliteOpenReadOnly, sqliteOpenReadWrite, sqliteDefaultFlags:
		default:
			return
		}
		b := bridge()
		if b.Type() != js.TypeObject {
			rt.CPU.X[0] = sqliteCantOpen
			return
		}

		key := ":memory:"
		initial, onCommit := js.Null(), js.Null()
		db := &wasmSQLiteConnection{}
		memory := name == "" || name == ":memory:" || flags&sqliteOpenMemory != 0
		exists := false
		if !memory {
			key = e.VFS.clean(name)
			data, err := e.VFS.readFile(key)
			exists = err == nil
			if !exists {
				parent, dir := e.VFS.Exists(path.Dir(key))
				if !errors.Is(err, fs.ErrNotExist) || !parent || !dir || flags&sqliteOpenCreate == 0 {
					rt.CPU.X[0] = sqliteCantOpen
					return
				}
			}
			if len(data) != 0 {
				initial = js.Global().Get("Uint8Array").New(len(data))
				js.CopyBytesToJS(initial, data)
			}
			if flags&sqliteOpenReadOnly == 0 {
				db.path = key
				uint8Array := js.Global().Get("Uint8Array")
				db.callback = js.FuncOf(func(_ js.Value, args []js.Value) any {
					if len(args) != 1 || args[0].Type() != js.TypeObject || !args[0].InstanceOf(uint8Array) {
						writeErrors[key] = true
						return nil
					}
					image := args[0]
					size := image.Get("byteLength").Int()
					data := make([]byte, size)
					if js.CopyBytesToGo(data, image) != size {
						writeErrors[key] = true
						return nil
					}
					if err := e.VFS.storeFile(key, data, fileWriteOptions{notify: true, atomic: true}); err != nil {
						writeErrors[key] = true
					}
					return nil
				})
				onCommit = db.callback.Value
			}
		}

		res := b.Call("open", key, initial, onCommit, flags)
		h, rc := res.Get("handle").Int(), res.Get("rc").Int()
		if rc != sqliteOK || h == 0 {
			if db.path != "" {
				db.callback.Release()
			}
			if rc == sqliteOK {
				rc = sqliteCantOpen
			}
			rt.CPU.X[0] = uint64(rc)
			return
		}
		connections[h] = db
		// sqlite3_open creates the file even before the first transaction.
		if !memory && !exists && res.Get("isNew").Equal(js.ValueOf(true)) {
			err := e.VFS.storeFile(key, nil, fileWriteOptions{notify: true, exclusive: true})
			if err != nil && !errors.Is(err, fs.ErrExist) {
				closeHandle(h)
				rt.CPU.X[0] = sqliteCantOpen
				return
			}
		}
		rt.Mem.Write64(out, uint64(h))
		rt.CPU.X[0] = sqliteOK
	}
	rt.RegisterSymbol("_sqlite3_open", func(rt *objc.Runtime) { open(rt, false) })
	rt.RegisterSymbol("_sqlite3_open_v2", func(rt *objc.Runtime) { open(rt, true) })

	closeDB := func(rt *objc.Runtime, deferred bool) {
		h := int(rt.CPU.X[0])
		if db := connections[h]; deferred && db != nil && db.statements != 0 {
			db.closing = true
			rt.CPU.X[0] = sqliteOK
			return
		}
		rt.CPU.X[0] = uint64(closeHandle(h))
	}
	rt.RegisterSymbol("_sqlite3_close", func(rt *objc.Runtime) { closeDB(rt, false) })
	rt.RegisterSymbol("_sqlite3_close_v2", func(rt *objc.Runtime) { closeDB(rt, true) })

	setResult := func(rt *objc.Runtime, db *wasmSQLiteConnection, rc int) {
		if db != nil {
			if writeErrors[db.path] {
				if rc == sqliteOK || rc == sqliteDone {
					rc = sqliteIOError
				}
				delete(writeErrors, db.path)
			}
			db.lastCode = rc
		}
		rt.CPU.X[0] = uint64(rc)
	}
	rt.RegisterSymbol("_sqlite3_exec", func(rt *objc.Runtime) {
		h := int(rt.CPU.X[0])
		sqlStr := rt.Mem.ReadCString(rt.CPU.X[1])
		if rt.CPU.X[4] != 0 {
			rt.Mem.Write64(rt.CPU.X[4], 0)
		}
		db := connections[h]
		if db == nil || db.closing {
			setResult(rt, db, sqliteMisuse)
			return
		}
		setResult(rt, db, bridge().Call("exec", h, sqlStr).Int())
	})
	rt.RegisterSymbol("_sqlite3_prepare_v2", func(rt *objc.Runtime) {
		h := int(rt.CPU.X[0])
		sqlPtr := rt.CPU.X[1]
		nByte := int32(rt.CPU.X[2])
		outStmt := rt.CPU.X[3]
		outTail := rt.CPU.X[4]
		if outStmt != 0 {
			rt.Mem.Write64(outStmt, 0)
		}
		if outTail != 0 {
			rt.Mem.Write64(outTail, sqlPtr)
		}
		db := connections[h]
		if db == nil || db.closing || outStmt == 0 {
			setResult(rt, db, sqliteMisuse)
			return
		}
		var sqlStr string
		if nByte < 0 {
			sqlStr = rt.Mem.ReadCString(sqlPtr)
		} else {
			sqlStr, _, _ = strings.Cut(string(rt.Mem.ReadBytes(sqlPtr, uint64(nByte))), "\x00")
		}
		res := bridge().Call("prepare", h, sqlStr)
		stmt, rc := res.Get("stmt").Int(), res.Get("rc").Int()
		if rc == sqliteOK && stmt != 0 {
			db.statements++
			statements[stmt] = &wasmSQLiteStatement{connection: h}
			rt.Mem.Write64(outStmt, uint64(stmt))
		}
		if outTail != 0 {
			n := len(sqlStr)
			if consumed := res.Get("consumed"); consumed.Type() == js.TypeNumber {
				n = max(0, min(n, consumed.Int()))
			}
			rt.Mem.Write64(outTail, sqlPtr+uint64(n))
		}
		setResult(rt, db, rc)
	})
	rt.RegisterSymbol("_sqlite3_step", func(rt *objc.Runtime) {
		s := int(rt.CPU.X[0])
		stmt := statements[s]
		if stmt == nil {
			setResult(rt, nil, sqliteMisuse)
			return
		}
		rc := bridge().Call("step", s).Int()
		stmt.onRow = rc == sqliteRow
		setResult(rt, connections[stmt.connection], rc)
	})
	rt.RegisterSymbol("_sqlite3_reset", func(rt *objc.Runtime) {
		s := int(rt.CPU.X[0])
		stmt := statements[s]
		if stmt == nil {
			setResult(rt, nil, sqliteMisuse)
			return
		}
		stmt.onRow = false
		setResult(rt, connections[stmt.connection], bridge().Call("reset", s).Int())
	})
	rt.RegisterSymbol("_sqlite3_finalize", func(rt *objc.Runtime) {
		s := int(rt.CPU.X[0])
		stmt := statements[s]
		if stmt == nil {
			setResult(rt, nil, sqliteOK)
			return
		}
		rc := bridge().Call("finalize", s).Int()
		delete(statements, s)
		db := connections[stmt.connection]
		db.statements--
		setResult(rt, db, rc)
		if db.closing && db.statements == 0 {
			if closeRC := closeHandle(stmt.connection); closeRC != sqliteOK && rt.CPU.X[0] == sqliteOK {
				rt.CPU.X[0] = uint64(closeRC)
			}
		}
	})
	rt.RegisterSymbol("_sqlite3_bind_null", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindNull", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_int", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindInt", int(rt.CPU.X[0]), int(rt.CPU.X[1]), int(int32(rt.CPU.X[2]))).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_int64", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindDouble", int(rt.CPU.X[0]), int(rt.CPU.X[1]), float64(int64(rt.CPU.X[2]))).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_double", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindDouble", int(rt.CPU.X[0]), int(rt.CPU.X[1]), rt.CPU.GetD(0)).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_text", func(rt *objc.Runtime) {
		ptr := rt.CPU.X[2]
		n := int32(rt.CPU.X[3])
		if ptr == 0 {
			rt.CPU.X[0] = uint64(int64(bridge().Call("bindNull", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
			return
		}
		var s string
		if n < 0 {
			s = rt.Mem.ReadCString(ptr)
		} else {
			s = string(rt.Mem.ReadBytes(ptr, uint64(n)))
		}
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindText", int(rt.CPU.X[0]), int(rt.CPU.X[1]), s).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_blob", func(rt *objc.Runtime) {
		ptr := rt.CPU.X[2]
		n := int(int32(rt.CPU.X[3]))
		if ptr == 0 {
			rt.CPU.X[0] = uint64(int64(bridge().Call("bindNull", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
			return
		}
		if n < 0 {
			rt.CPU.X[0] = sqliteMisuse
			return
		}
		b := rt.Mem.ReadBytes(ptr, uint64(n))
		arr := js.Global().Get("Uint8Array").New(len(b))
		js.CopyBytesToJS(arr, b)
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindBlob", int(rt.CPU.X[0]), int(rt.CPU.X[1]), arr).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_parameter_count", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindParamCount", int(rt.CPU.X[0])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_bind_parameter_index", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("bindParamIndex", int(rt.CPU.X[0]), rt.Mem.ReadCString(rt.CPU.X[1])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_column_count", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("colCount", int(rt.CPU.X[0])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_data_count", func(rt *objc.Runtime) {
		s := int(rt.CPU.X[0])
		rt.CPU.X[0] = 0
		if stmt := statements[s]; stmt != nil && stmt.onRow {
			rt.CPU.X[0] = uint64(bridge().Call("colCount", s).Int())
		}
	})
	rt.RegisterSymbol("_sqlite3_column_type", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("colType", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_column_name", func(rt *objc.Runtime) {
		s := bridge().Call("colName", int(rt.CPU.X[0]), int(rt.CPU.X[1])).String()
		rt.CPU.X[0] = rt.Mem.AllocCString(s)
	})
	rt.RegisterSymbol("_sqlite3_column_int", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("colInt", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_column_int64", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("colDouble", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Float()))
	})
	rt.RegisterSymbol("_sqlite3_column_double", func(rt *objc.Runtime) {
		rt.CPU.SetD(0, bridge().Call("colDouble", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Float())
	})
	rt.RegisterSymbol("_sqlite3_column_text", func(rt *objc.Runtime) {
		v := bridge().Call("colText", int(rt.CPU.X[0]), int(rt.CPU.X[1]))
		if v.IsNull() || v.IsUndefined() {
			rt.CPU.X[0] = 0
			return
		}
		s := v.String()
		gp := rt.Mem.Malloc(uint64(len(s) + 1))
		rt.Mem.WriteBytes(gp, append([]byte(s), 0))
		rt.CPU.X[0] = gp
	})
	rt.RegisterSymbol("_sqlite3_column_blob", func(rt *objc.Runtime) {
		v := bridge().Call("colBlob", int(rt.CPU.X[0]), int(rt.CPU.X[1]))
		if v.IsNull() || v.IsUndefined() {
			rt.CPU.X[0] = 0
			return
		}
		n := v.Get("length").Int()
		if n == 0 {
			rt.CPU.X[0] = 0
			return
		}
		b := make([]byte, n)
		js.CopyBytesToGo(b, v)
		gp := rt.Mem.Malloc(uint64(n))
		rt.Mem.WriteBytes(gp, b)
		rt.CPU.X[0] = gp
	})
	rt.RegisterSymbol("_sqlite3_column_bytes", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("colBytes", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_changes", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("changes", int(rt.CPU.X[0])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_last_insert_rowid", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("lastInsertRowid", int(rt.CPU.X[0])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_errcode", func(rt *objc.Runtime) {
		db := connections[int(rt.CPU.X[0])]
		rt.CPU.X[0] = sqliteMisuse
		if db != nil {
			rt.CPU.X[0] = uint64(db.lastCode)
		}
	})
	rt.RegisterSymbol("_sqlite3_errmsg", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.AllocCString(bridge().Call("errmsg", int(rt.CPU.X[0])).String())
	})
	rt.RegisterSymbol("_sqlite3_libversion", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.AllocCString("3.45.0")
	})
	rt.RegisterSymbol("_sqlite3_threadsafe", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_sqlite3_busy_timeout", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_busy_handler", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_free", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_sqlite3_sleep", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_next_stmt", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_create_function", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_sqlite3_user_data", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
}
