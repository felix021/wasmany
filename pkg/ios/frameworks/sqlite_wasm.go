//go:build js

package frameworks

import (
	"syscall/js"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

// RegisterSQLite bridges all sqlite3_* C calls to window.__wasmanySQLite (backed by sql.js Wasm in the browser).
func (e *Env) RegisterSQLite() {
	rt := e.RT
	bridge := func() js.Value {
		return js.Global().Get("__wasmanySQLite")
	}

	rt.RegisterSymbol("_sqlite3_open", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		outPtr := rt.CPU.X[1]
		res := bridge().Call("open", p)
		h := uint64(res.Get("handle").Int())
		rc := res.Get("rc").Int()
		if outPtr != 0 {
			rt.Mem.Write64(outPtr, h)
		}
		rt.CPU.X[0] = uint64(int64(rc))
	})
	rt.RegisterSymbol("_sqlite3_open_v2", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		outPtr := rt.CPU.X[1]
		res := bridge().Call("open", p)
		h := uint64(res.Get("handle").Int())
		rc := res.Get("rc").Int()
		if outPtr != 0 {
			rt.Mem.Write64(outPtr, h)
		}
		rt.CPU.X[0] = uint64(int64(rc))
	})
	rt.RegisterSymbol("_sqlite3_close", func(rt *objc.Runtime) {
		rc := bridge().Call("close", int(rt.CPU.X[0])).Int()
		rt.CPU.X[0] = uint64(int64(rc))
	})
	rt.RegisterSymbol("_sqlite3_exec", func(rt *objc.Runtime) {
		sqlStr := rt.Mem.ReadCString(rt.CPU.X[1])
		rc := bridge().Call("exec", int(rt.CPU.X[0]), sqlStr).Int()
		if rt.CPU.X[4] != 0 {
			rt.Mem.Write64(rt.CPU.X[4], 0)
		}
		rt.CPU.X[0] = uint64(int64(rc))
	})
	rt.RegisterSymbol("_sqlite3_prepare_v2", func(rt *objc.Runtime) {
		sqlPtr := rt.CPU.X[1]
		nByte := int32(rt.CPU.X[2])
		outStmt := rt.CPU.X[3]
		outTail := rt.CPU.X[4]
		var sqlStr string
		if nByte < 0 {
			sqlStr = rt.Mem.ReadCString(sqlPtr)
		} else {
			sqlStr = string(rt.Mem.ReadBytes(sqlPtr, uint64(nByte)))
		}
		res := bridge().Call("prepare", int(rt.CPU.X[0]), sqlStr)
		if outStmt != 0 {
			rt.Mem.Write64(outStmt, uint64(res.Get("stmt").Int()))
		}
		if outTail != 0 {
			rt.Mem.Write64(outTail, sqlPtr+uint64(len(sqlStr)))
		}
		rt.CPU.X[0] = uint64(int64(res.Get("rc").Int()))
	})
	rt.RegisterSymbol("_sqlite3_step", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("step", int(rt.CPU.X[0])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_reset", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("reset", int(rt.CPU.X[0])).Int()))
	})
	rt.RegisterSymbol("_sqlite3_finalize", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(int64(bridge().Call("finalize", int(rt.CPU.X[0])).Int()))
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
		if ptr == 0 || n <= 0 {
			rt.CPU.X[0] = uint64(int64(bridge().Call("bindNull", int(rt.CPU.X[0]), int(rt.CPU.X[1])).Int()))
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
		rt.CPU.X[0] = uint64(int64(bridge().Call("colCount", int(rt.CPU.X[0])).Int()))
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
	rt.RegisterSymbol("_sqlite3_errcode", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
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
