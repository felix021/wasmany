package rt

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// sqlRowResult holds materialized query results for Android Cursor.
type sqlQueryResult struct {
	Columns []string
	Rows    [][]any // each cell: nil, int64, float64, string, []byte
}

type sqlDBHandle interface {
	Exec(sql string, args []any) (rowsAffected int64, lastInsertID int64, err error)
	Query(sql string, args []any) (*sqlQueryResult, error)
	Close() error
}

type cursorState struct {
	res    *sqlQueryResult
	pos    int
	closed bool
}

type cvData struct {
	m map[string]any
}

func (e *Env) RegisterSQLite() {
	v := e.VM

	// android.content.ContentValues
	v.RegisterHostClass("Landroid/content/ContentValues;", "Ljava/lang/Object;")
	getCV := func(o *vm.Object) *cvData {
		if o == nil {
			return &cvData{m: map[string]any{}}
		}
		if cv, ok := o.Data.(*cvData); ok && cv != nil {
			return cv
		}
		cv := &cvData{m: map[string]any{}}
		o.Data = cv
		return cv
	}
	v.RegisterNative("Landroid/content/ContentValues;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &cvData{m: map[string]any{}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = v.GoString(args[1].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Integer;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = int64(vm.UnboxValue("I", args[1].Ref).Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Long;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = vm.UnboxValue("J", args[1].Ref).Long()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Double;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = vm.UnboxValue("D", args[1].Ref).Double()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Float;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = float64(vm.UnboxValue("F", args[1].Ref).Float())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Boolean;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else if vm.UnboxValue("Z", args[1].Ref).Bool() {
			getCV(self).m[k] = int64(1)
		} else {
			getCV(self).m[k] = int64(0)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Byte;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = int64(vm.UnboxValue("B", args[1].Ref).Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;Ljava/lang/Short;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = int64(vm.UnboxValue("S", args[1].Ref).Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "put", "(Ljava/lang/String;[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if args[1].Ref == nil {
			getCV(self).m[k] = nil
		} else {
			getCV(self).m[k] = append([]byte(nil), args[1].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "putNull", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCV(self).m[v.GoString(args[0].Ref)] = nil
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getCV(self).m))), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "containsKey", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := getCV(self).m[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "remove", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(getCV(self).m, v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContentValues;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getCV(self).m = map[string]any{}
		return vm.NullVal(), nil
	})

	// android.database.Cursor & MatrixCursor
	v.RegisterHostInterface("Landroid/database/Cursor;", "Ljava/io/Closeable;")
	v.RegisterHostClass("Landroid/database/AbstractCursor;", "Ljava/lang/Object;", "Landroid/database/Cursor;")
	v.RegisterHostClass("Landroid/database/AbstractWindowedCursor;", "Landroid/database/AbstractCursor;")
	v.RegisterHostClass("Landroid/database/MatrixCursor;", "Landroid/database/AbstractCursor;")
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteCursor;", "Landroid/database/AbstractWindowedCursor;")

	getCur := func(o *vm.Object) *cursorState {
		if o == nil {
			return nil
		}
		cs, _ := o.Data.(*cursorState)
		return cs
	}
	cellVal := func(cs *cursorState, idx int) any {
		if cs == nil || cs.res == nil || cs.pos < 0 || cs.pos >= len(cs.res.Rows) {
			return nil
		}
		row := cs.res.Rows[cs.pos]
		if idx < 0 || idx >= len(row) {
			return nil
		}
		return row[idx]
	}

	v.RegisterNative("Landroid/database/AbstractCursor;", "getCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil || cs.res == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(len(cs.res.Rows))), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getPosition", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(cs.pos)), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "moveToFirst", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil || cs.res == nil || len(cs.res.Rows) == 0 {
			return vm.BoolVal(false), nil
		}
		cs.pos = 0
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "moveToLast", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil || cs.res == nil || len(cs.res.Rows) == 0 {
			return vm.BoolVal(false), nil
		}
		cs.pos = len(cs.res.Rows) - 1
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "moveToNext", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil || cs.res == nil {
			return vm.BoolVal(false), nil
		}
		if cs.pos+1 < len(cs.res.Rows) {
			cs.pos++
			return vm.BoolVal(true), nil
		}
		cs.pos = len(cs.res.Rows)
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "moveToPosition", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		p := int(args[0].Int())
		if cs == nil || cs.res == nil || p < 0 || p >= len(cs.res.Rows) {
			return vm.BoolVal(false), nil
		}
		cs.pos = p
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getColumnIndex", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		want := v.GoString(args[0].Ref)
		if cs != nil && cs.res != nil {
			for i, col := range cs.res.Columns {
				if col == want || strings.EqualFold(col, want) {
					return vm.IntVal(int32(i)), nil
				}
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getColumnIndexOrThrow", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, _ := v.CallVirtual(self, "getColumnIndex", "(Ljava/lang/String;)I", args[0])
		if res.Int() < 0 {
			return vm.IntVal(-1), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "no column "+v.GoString(args[0].Ref))
		}
		return res, nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getColumnCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil || cs.res == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(len(cs.res.Columns))), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getColumnName", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		i := int(args[0].Int())
		if cs != nil && cs.res != nil && i >= 0 && i < len(cs.res.Columns) {
			return vm.RefVal(v.NewString(cs.res.Columns[i])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getColumnNames", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		if cs == nil || cs.res == nil {
			return vm.RefVal(v.NewArray("[Ljava/lang/String;", 0)), nil
		}
		arr := v.NewArray("[Ljava/lang/String;", len(cs.res.Columns))
		for i, c := range cs.res.Columns {
			arr.Refs()[i] = v.NewString(c)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := cellVal(getCur(self), int(args[0].Int()))
		if val == nil {
			return vm.NullVal(), nil
		}
		switch x := val.(type) {
		case string:
			return vm.RefVal(v.NewString(x)), nil
		case []byte:
			return vm.RefVal(v.NewString(string(x))), nil
		case int64:
			return vm.RefVal(v.NewString(strconv.FormatInt(x, 10))), nil
		case float64:
			if x == float64(int64(x)) {
				return vm.RefVal(v.NewString(strconv.FormatInt(int64(x), 10))), nil
			}
			return vm.RefVal(v.NewString(strconv.FormatFloat(x, 'g', -1, 64))), nil
		default:
			return vm.RefVal(v.NewString(fmt.Sprint(x))), nil
		}
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getInt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := cellVal(getCur(self), int(args[0].Int()))
		switch x := val.(type) {
		case int64:
			return vm.IntVal(int32(x)), nil
		case float64:
			return vm.IntVal(int32(x)), nil
		case string:
			n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getLong", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := cellVal(getCur(self), int(args[0].Int()))
		switch x := val.(type) {
		case int64:
			return vm.LongVal(x), nil
		case float64:
			return vm.LongVal(int64(x)), nil
		case string:
			n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
			return vm.LongVal(n), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getDouble", "(I)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := cellVal(getCur(self), int(args[0].Int()))
		switch x := val.(type) {
		case float64:
			return vm.DoubleVal(x), nil
		case int64:
			return vm.DoubleVal(float64(x)), nil
		case string:
			f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
			return vm.DoubleVal(f), nil
		}
		return vm.DoubleVal(0), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getFloat", "(I)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := cellVal(getCur(self), int(args[0].Int()))
		switch x := val.(type) {
		case float64:
			return vm.FloatVal(float32(x)), nil
		case int64:
			return vm.FloatVal(float32(x)), nil
		case string:
			f, _ := strconv.ParseFloat(strings.TrimSpace(x), 32)
			return vm.FloatVal(float32(f)), nil
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "getBlob", "(I)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := cellVal(getCur(self), int(args[0].Int()))
		switch x := val.(type) {
		case []byte:
			return vm.RefVal(v.NewByteArray(x)), nil
		case string:
			return vm.RefVal(v.NewByteArray([]byte(x))), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "isNull", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(cellVal(getCur(self), int(args[0].Int())) == nil), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "isClosed", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs := getCur(self)
		return vm.BoolVal(cs == nil || cs.closed), nil
	})
	v.RegisterNative("Landroid/database/AbstractCursor;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs := getCur(self); cs != nil {
			cs.closed = true
		}
		return vm.NullVal(), nil
	})

	// android.database.sqlite.SQLiteDatabase
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteClosable;", "Ljava/lang/Object;", "Ljava/io/Closeable;")
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteDatabase;", "Landroid/database/sqlite/SQLiteClosable;")
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteOpenHelper;", "Ljava/lang/Object;")

	getDB := func(o *vm.Object) sqlDBHandle {
		if o == nil {
			return nil
		}
		h, _ := o.Data.(sqlDBHandle)
		return h
	}
	strArrToAny := func(o *vm.Object) []any {
		if o == nil {
			return nil
		}
		out := make([]any, o.Len())
		for i := 0; i < o.Len(); i++ {
			if o.Refs()[i] == nil {
				out[i] = nil
			} else {
				out[i] = v.GoString(o.Refs()[i])
			}
		}
		return out
	}
	objArrToAny := func(o *vm.Object) []any {
		if o == nil {
			return nil
		}
		out := make([]any, o.Len())
		for i := 0; i < o.Len(); i++ {
			el := o.Refs()[i]
			if el == nil {
				out[i] = nil
			} else if el.Class != nil && el.Class.Descriptor == "[B" {
				out[i] = el.Bytes()
			} else {
				out[i] = v.GoString(el)
			}
		}
		return out
	}

	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "execSQL", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil {
			return vm.NullVal(), nil
		}
		sqlStr := v.GoString(args[0].Ref)
		if _, _, err := db.Exec(sqlStr, nil); err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "execSQL", "(Ljava/lang/String;[Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil {
			return vm.NullVal(), nil
		}
		if _, _, err := db.Exec(v.GoString(args[0].Ref), objArrToAny(args[1].Ref)); err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		return vm.NullVal(), nil
	})
	type sqlStmtState struct {
		db   sqlDBHandle
		sql  string
		args map[int]any
	}
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteProgram;", "Landroid/database/sqlite/SQLiteClosable;")
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteStatement;", "Landroid/database/sqlite/SQLiteProgram;")
	v.RegisterHostClass("Landroid/database/sqlite/SQLiteQuery;", "Landroid/database/sqlite/SQLiteProgram;")
	v.RegisterNative("Landroid/database/sqlite/SQLiteCursor;", "<init>", "(Landroid/database/sqlite/SQLiteCursorDriver;Ljava/lang/String;Landroid/database/sqlite/SQLiteQuery;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 3 && args[2].Ref != nil {
			if st, ok := args[2].Ref.Data.(*sqlStmtState); ok {
				self.Data = st
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "rawQuery", "(Ljava/lang/String;[Ljava/lang/String;)Landroid/database/Cursor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil {
			return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: &sqlQueryResult{}, pos: -1})), nil
		}
		res, err := db.Query(v.GoString(args[0].Ref), strArrToAny(args[1].Ref))
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: res, pos: -1})), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "rawQueryWithFactory", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil || len(args) < 3 {
			return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: &sqlQueryResult{}, pos: -1})), nil
		}
		sqlStr := v.GoString(args[1].Ref)
		bindArgs := strArrToAny(args[2].Ref)
		if args[0].Ref != nil {
			st := &sqlStmtState{db: db, sql: sqlStr, args: make(map[int]any)}
			for i, a := range bindArgs {
				st.args[i+1] = a
			}
			qObj := v.NewObjectWithData("Landroid/database/sqlite/SQLiteQuery;", st)
			editTable := vm.NullVal()
			if len(args) >= 4 {
				editTable = args[3]
			}
			curVal, _ := v.CallVirtual(args[0].Ref, "newCursor",
				"(Landroid/database/sqlite/SQLiteDatabase;Landroid/database/sqlite/SQLiteCursorDriver;Ljava/lang/String;Landroid/database/sqlite/SQLiteQuery;)Landroid/database/Cursor;",
				vm.RefVal(self), vm.NullVal(), editTable, vm.RefVal(qObj))
			if len(st.args) > 0 {
				maxIdx := 0
				for k := range st.args {
					if k > maxIdx {
						maxIdx = k
					}
				}
				ordered := make([]any, 0, maxIdx)
				for i := 1; i <= maxIdx; i++ {
					ordered = append(ordered, st.args[i])
				}
				bindArgs = ordered
			}
			res, err := db.Query(sqlStr, bindArgs)
			if err != nil {
				return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
			}
			if curVal.Ref != nil {
				curVal.Ref.Data = &cursorState{res: res, pos: -1}
				return curVal, nil
			}
			return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: res, pos: -1})), nil
		}
		res, err := db.Query(sqlStr, bindArgs)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: res, pos: -1})), nil
	})

	doInsert := func(self *vm.Object, table string, cvObj *vm.Object, conflictAlg int32) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil {
			return vm.LongVal(-1), nil
		}
		cv := getCV(cvObj)
		if len(cv.m) == 0 {
			return vm.LongVal(-1), nil
		}
		cols := make([]string, 0, len(cv.m))
		phs := make([]string, 0, len(cv.m))
		vals := make([]any, 0, len(cv.m))
		for k, val := range cv.m {
			cols = append(cols, "`"+k+"`")
			phs = append(phs, "?")
			vals = append(vals, val)
		}
		verb := "INSERT"
		switch conflictAlg {
		case 4:
			verb = "INSERT OR IGNORE"
		case 5:
			verb = "INSERT OR REPLACE"
		}
		sqlStr := fmt.Sprintf("%s INTO %s (%s) VALUES (%s)", verb, table, strings.Join(cols, ","), strings.Join(phs, ","))
		_, rowID, err := db.Exec(sqlStr, vals)
		if err != nil {
			v.Log("[sqlite] insert err (%s): %v", table, err)
			return vm.LongVal(-1), nil
		}
		return vm.LongVal(rowID), nil
	}
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "insert", "(Ljava/lang/String;Ljava/lang/String;Landroid/content/ContentValues;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return doInsert(self, v.GoString(args[0].Ref), args[2].Ref, 0)
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "insertOrThrow", "(Ljava/lang/String;Ljava/lang/String;Landroid/content/ContentValues;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return doInsert(self, v.GoString(args[0].Ref), args[2].Ref, 0)
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "insertWithOnConflict", "(Ljava/lang/String;Ljava/lang/String;Landroid/content/ContentValues;I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return doInsert(self, v.GoString(args[0].Ref), args[2].Ref, args[3].Int())
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "replace", "(Ljava/lang/String;Ljava/lang/String;Landroid/content/ContentValues;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return doInsert(self, v.GoString(args[0].Ref), args[2].Ref, 5)
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "update", "(Ljava/lang/String;Landroid/content/ContentValues;Ljava/lang/String;[Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil {
			return vm.IntVal(0), nil
		}
		table := v.GoString(args[0].Ref)
		cv := getCV(args[1].Ref)
		if len(cv.m) == 0 {
			return vm.IntVal(0), nil
		}
		sets := make([]string, 0, len(cv.m))
		vals := make([]any, 0, len(cv.m))
		for k, val := range cv.m {
			sets = append(sets, "`"+k+"`=?")
			vals = append(vals, val)
		}
		sqlStr := fmt.Sprintf("UPDATE %s SET %s", table, strings.Join(sets, ","))
		if args[2].Ref != nil {
			if w := strings.TrimSpace(v.GoString(args[2].Ref)); w != "" {
				sqlStr += " WHERE " + w
			}
		}
		vals = append(vals, strArrToAny(args[3].Ref)...)
		aff, _, err := db.Exec(sqlStr, vals)
		if err != nil {
			v.Log("[sqlite] update err (%s): %v", table, err)
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(aff)), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "delete", "(Ljava/lang/String;Ljava/lang/String;[Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		db := getDB(self)
		if db == nil {
			return vm.IntVal(0), nil
		}
		sqlStr := "DELETE FROM " + v.GoString(args[0].Ref)
		if args[1].Ref != nil {
			if w := strings.TrimSpace(v.GoString(args[1].Ref)); w != "" {
				sqlStr += " WHERE " + w
			}
		}
		aff, _, err := db.Exec(sqlStr, strArrToAny(args[2].Ref))
		if err != nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(aff)), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "query", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		// Handle query(table, cols, sel, selArgs, groupBy, having, orderBy[, limit]) and query(distinct, table, ...)
		db := getDB(self)
		if db == nil {
			return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: &sqlQueryResult{}, pos: -1})), nil
		}
		off := 0
		distinct := false
		if len(args) >= 8 && args[0].Ref == nil {
			distinct = args[0].Bool()
			off = 1
		}
		table := v.GoString(args[off].Ref)
		colStr := "*"
		if off+1 < len(args) && args[off+1].Ref != nil && args[off+1].Ref.Len() > 0 {
			cols := make([]string, args[off+1].Ref.Len())
			for i := 0; i < args[off+1].Ref.Len(); i++ {
				cols[i] = v.GoString(args[off+1].Ref.Refs()[i])
			}
			colStr = strings.Join(cols, ",")
		}
		var sb strings.Builder
		sb.WriteString("SELECT ")
		if distinct {
			sb.WriteString("DISTINCT ")
		}
		sb.WriteString(colStr)
		sb.WriteString(" FROM ")
		sb.WriteString(table)
		var qArgs []any
		if off+2 < len(args) && args[off+2].Ref != nil {
			if w := strings.TrimSpace(v.GoString(args[off+2].Ref)); w != "" {
				sb.WriteString(" WHERE ")
				sb.WriteString(w)
			}
		}
		if off+3 < len(args) {
			qArgs = strArrToAny(args[off+3].Ref)
		}
		if off+4 < len(args) && args[off+4].Ref != nil {
			if gb := strings.TrimSpace(v.GoString(args[off+4].Ref)); gb != "" {
				sb.WriteString(" GROUP BY ")
				sb.WriteString(gb)
			}
		}
		if off+5 < len(args) && args[off+5].Ref != nil {
			if hv := strings.TrimSpace(v.GoString(args[off+5].Ref)); hv != "" {
				sb.WriteString(" HAVING ")
				sb.WriteString(hv)
			}
		}
		if off+6 < len(args) && args[off+6].Ref != nil {
			if ob := strings.TrimSpace(v.GoString(args[off+6].Ref)); ob != "" {
				sb.WriteString(" ORDER BY ")
				sb.WriteString(ob)
			}
		}
		if off+7 < len(args) && args[off+7].Ref != nil {
			if lm := strings.TrimSpace(v.GoString(args[off+7].Ref)); lm != "" {
				sb.WriteString(" LIMIT ")
				sb.WriteString(lm)
			}
		}
		res, err := db.Query(sb.String(), qArgs)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteCursor;", &cursorState{res: res, pos: -1})), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "isOpen", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getDB(self) != nil), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "isReadOnly", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "isWriteAheadLoggingEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "enableWriteAheadLogging", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "disableWriteAheadLogging", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "setForeignKeyConstraintsEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "yieldIfContendedSafely", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "getVersion", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ver := self.GetField("_ver").Int(); ver > 0 {
			return vm.IntVal(ver), nil
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "setVersion", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_ver", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.VFS.DataDir + "/databases/app.db")), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "inTransaction", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_inTx"), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "beginTransaction", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_inTx", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "setTransactionSuccessful", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "endTransaction", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_inTx", vm.BoolVal(false))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "openOrCreateDatabase", "(Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;)Landroid/database/sqlite/SQLiteDatabase;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := v.GoString(args[0].Ref)
		if p == "" {
			p = e.VFS.DataDir + "/databases/app.db"
		}
		h, _, err := e.openSQLiteBackend(p)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		dbObj := v.NewObjectWithData("Landroid/database/sqlite/SQLiteDatabase;", h)
		return vm.RefVal(dbObj), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "compileStatement", "(Ljava/lang/String;)Landroid/database/sqlite/SQLiteStatement;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := &sqlStmtState{db: getDB(self), sql: v.GoString(args[0].Ref), args: make(map[int]any)}
		return vm.RefVal(v.NewObjectWithData("Landroid/database/sqlite/SQLiteStatement;", st)), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteProgram;", "bindString", "(ILjava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*sqlStmtState); ok {
			st.args[int(args[0].Int())] = v.GoString(args[1].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteProgram;", "bindLong", "(IJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*sqlStmtState); ok {
			st.args[int(args[0].Int())] = args[1].Long()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteProgram;", "bindDouble", "(ID)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*sqlStmtState); ok {
			st.args[int(args[0].Int())] = args[1].Double()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteProgram;", "bindBlob", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*sqlStmtState); ok && args[1].Ref != nil {
			st.args[int(args[0].Int())] = append([]byte(nil), args[1].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteProgram;", "bindNull", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*sqlStmtState); ok {
			st.args[int(args[0].Int())] = nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteProgram;", "clearBindings", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*sqlStmtState); ok {
			st.args = make(map[int]any)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteClosable;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	execStmt := func(self *vm.Object) (int64, int64) {
		if st, ok := self.Data.(*sqlStmtState); ok && st.db != nil && st.sql != "" {
			maxIdx := 0
			for k := range st.args {
				if k > maxIdx {
					maxIdx = k
				}
			}
			var ordered []any
			for i := 1; i <= maxIdx; i++ {
				ordered = append(ordered, st.args[i])
			}
			lastID, rows, _ := st.db.Exec(st.sql, ordered)
			return lastID, rows
		}
		return 1, 1
	}
	v.RegisterNative("Landroid/database/sqlite/SQLiteStatement;", "execute", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		execStmt(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteStatement;", "executeInsert", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lastID, _ := execStmt(self)
		return vm.LongVal(lastID), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteStatement;", "executeUpdateDelete", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, rows := execStmt(self)
		return vm.IntVal(int32(rows)), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteStatement;", "simpleQueryForLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteStatement;", "simpleQueryForString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})

	// android.database.sqlite.SQLiteOpenHelper
	type helperState struct {
		name    string
		version int32
		dbObj   *vm.Object
	}
	v.RegisterNative("Landroid/database/sqlite/SQLiteOpenHelper;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := "app.db"
		ver := int32(1)
		if len(args) >= 2 && args[1].Ref != nil {
			name = v.GoString(args[1].Ref)
		}
		if len(args) >= 4 {
			ver = args[3].Int()
		}
		self.Data = &helperState{name: name, version: ver}
		return vm.NullVal(), nil
	})
	openHelperDB := func(self *vm.Object) (vm.Val, *vm.Object) {
		hs, _ := self.Data.(*helperState)
		if hs == nil {
			hs = &helperState{name: "app.db", version: 1}
			self.Data = hs
		}
		if hs.dbObj != nil {
			return vm.RefVal(hs.dbObj), nil
		}
		dbPath := hs.name
		if !strings.HasPrefix(dbPath, "/") {
			dbPath = e.VFS.DataDir + "/databases/" + hs.name
		}
		if idx := strings.LastIndexByte(dbPath, '/'); idx > 0 {
			e.VFS.MkdirAll(dbPath[:idx])
		}
		h, isNew, err := e.openSQLiteBackend(dbPath)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", err.Error())
		}
		dbObj := v.NewObjectWithData("Landroid/database/sqlite/SQLiteDatabase;", h)
		hs.dbObj = dbObj
		v.Log("[sqlite] open(%s) new=%v ver=%d", dbPath, isNew, hs.version)
		if isNew {
			if _, exc := v.CallVirtual(self, "onCreate", "(Landroid/database/sqlite/SQLiteDatabase;)V", vm.RefVal(dbObj)); exc != nil {
				v.Log("[sqlite] onCreate exc: %s", v.FormatException(exc))
			}
		}
		return vm.RefVal(dbObj), nil
	}
	v.RegisterNative("Landroid/database/sqlite/SQLiteOpenHelper;", "getWritableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return openHelperDB(self)
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteOpenHelper;", "getReadableDatabase", "()Landroid/database/sqlite/SQLiteDatabase;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return openHelperDB(self)
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteOpenHelper;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteOpenHelper;", "setWriteAheadLoggingEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteOpenHelper;", "getDatabaseName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if hs, ok := self.Data.(*helperState); ok && hs != nil && hs.name != "" {
			return vm.RefVal(v.NewString(hs.name)), nil
		}
		return vm.RefVal(v.NewString("app.db")), nil
	})
}
