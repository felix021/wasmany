//go:build js

package rt

import (
	"fmt"
	"syscall/js"
)

type wasmSQLiteDB struct {
	handle int
}

var wasmOpenedPaths = map[string]int{}

func (e *Env) openSQLiteBackend(guestPath string) (sqlDBHandle, bool, error) {
	bridge := js.Global().Get("__wasmanySQLite")
	isNew := true
	if h, ok := wasmOpenedPaths[guestPath]; ok {
		return &wasmSQLiteDB{handle: h}, false, nil
	}
	res := bridge.Call("open", guestPath)
	rc := res.Get("rc").Int()
	if rc != 0 {
		return nil, false, fmt.Errorf("sql.js open failed rc=%d", rc)
	}
	h := res.Get("handle").Int()
	wasmOpenedPaths[guestPath] = h
	return &wasmSQLiteDB{handle: h}, isNew, nil
}

func bindWasmArgs(bridge js.Value, stmt int, args []any) {
	for i, a := range args {
		idx := i + 1
		switch x := a.(type) {
		case nil:
			bridge.Call("bindNull", stmt, idx)
		case int64:
			bridge.Call("bindDouble", stmt, idx, float64(x))
		case int32:
			bridge.Call("bindInt", stmt, idx, int(x))
		case int:
			bridge.Call("bindInt", stmt, idx, x)
		case float64:
			bridge.Call("bindDouble", stmt, idx, x)
		case string:
			bridge.Call("bindText", stmt, idx, x)
		case []byte:
			u8 := js.Global().Get("Uint8Array").New(len(x))
			js.CopyBytesToJS(u8, x)
			bridge.Call("bindBlob", stmt, idx, u8)
		default:
			bridge.Call("bindText", stmt, idx, fmt.Sprint(x))
		}
	}
}

func (w *wasmSQLiteDB) Exec(sqlStr string, args []any) (int64, int64, error) {
	bridge := js.Global().Get("__wasmanySQLite")
	res := bridge.Call("prepare", w.handle, sqlStr)
	if res.Get("rc").Int() != 0 {
		return 0, -1, fmt.Errorf("sqlite prepare: %s", bridge.Call("errmsg", w.handle).String())
	}
	stmt := res.Get("stmt").Int()
	defer bridge.Call("finalize", stmt)
	bindWasmArgs(bridge, stmt, args)
	rc := bridge.Call("step", stmt).Int()
	if rc != 101 && rc != 100 {
		return 0, -1, fmt.Errorf("sqlite step rc=%d: %s", rc, bridge.Call("errmsg", w.handle).String())
	}
	ch := int64(bridge.Call("changes", w.handle).Int())
	rid := int64(bridge.Call("lastInsertRowid", w.handle).Float())
	return ch, rid, nil
}

func (w *wasmSQLiteDB) Query(sqlStr string, args []any) (*sqlQueryResult, error) {
	bridge := js.Global().Get("__wasmanySQLite")
	res := bridge.Call("prepare", w.handle, sqlStr)
	if res.Get("rc").Int() != 0 {
		return nil, fmt.Errorf("sqlite prepare: %s", bridge.Call("errmsg", w.handle).String())
	}
	stmt := res.Get("stmt").Int()
	defer bridge.Call("finalize", stmt)
	bindWasmArgs(bridge, stmt, args)
	colCnt := bridge.Call("colCount", stmt).Int()
	cols := make([]string, colCnt)
	for i := 0; i < colCnt; i++ {
		cols[i] = bridge.Call("colName", stmt, i).String()
	}
	var rows [][]any
	for {
		rc := bridge.Call("step", stmt).Int()
		if rc == 101 {
			break
		}
		if rc != 100 {
			return nil, fmt.Errorf("sqlite step rc=%d: %s", rc, bridge.Call("errmsg", w.handle).String())
		}
		if len(cols) == 0 {
			colCnt = bridge.Call("colCount", stmt).Int()
			cols = make([]string, colCnt)
			for i := 0; i < colCnt; i++ {
				cols[i] = bridge.Call("colName", stmt, i).String()
			}
		}
		row := make([]any, colCnt)
		for i := 0; i < colCnt; i++ {
			t := bridge.Call("colType", stmt, i).Int()
			switch t {
			case 5:
				row[i] = nil
			case 1:
				row[i] = int64(bridge.Call("colDouble", stmt, i).Float())
			case 2:
				row[i] = bridge.Call("colDouble", stmt, i).Float()
			case 4:
				u8 := bridge.Call("colBlob", stmt, i)
				if !u8.IsNull() && !u8.IsUndefined() {
					b := make([]byte, u8.Get("length").Int())
					js.CopyBytesToGo(b, u8)
					row[i] = b
				} else {
					row[i] = []byte{}
				}
			default:
				tv := bridge.Call("colText", stmt, i)
				if tv.IsNull() || tv.IsUndefined() {
					row[i] = nil
				} else {
					row[i] = tv.String()
				}
			}
		}
		rows = append(rows, row)
	}
	return &sqlQueryResult{Columns: cols, Rows: rows}, nil
}

func (w *wasmSQLiteDB) Close() error { return nil }
