package rt

import (
	"fmt"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type sqliteHelper struct {
	context *vm.Object
	name    vm.Val
	version int32
	opening bool
	dbo     *vm.Object
}

func (e *Env) registerSQLiteOpenHelper() {
	v := e.VM
	const helper = sqliteHelperClass
	const dbArg = "(" + sqliteDatabaseClass + ")V"
	const migrationArgs = "(" + sqliteDatabaseClass + "II)V"
	for _, spec := range [...]struct {
		sig     string
		version int
	}{
		{"(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;I)V", 3},
		{"(Landroid/content/Context;Ljava/lang/String;Landroid/database/sqlite/SQLiteDatabase$CursorFactory;ILandroid/database/DatabaseErrorHandler;)V", 3},
		{"(Landroid/content/Context;Ljava/lang/String;ILandroid/database/sqlite/SQLiteDatabase$OpenParams;)V", 2},
	} {
		v.RegisterNative(helper, "<init>", spec.sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			version := args[spec.version].Int()
			if version < 1 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "database version must be at least 1")
			}
			self.Data = &sqliteHelper{context: args[0].Ref, name: args[1], version: version}
			return vm.NullVal(), nil
		})
	}
	for _, method := range []string{"onConfigure", "onOpen"} {
		v.RegisterNative(helper, method, dbArg, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(helper, "onDowngrade", migrationArgs, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;",
			fmt.Sprintf("cannot downgrade database from version %d to %d", args[1].Int(), args[2].Int()))
	})
	for _, method := range []string{"getWritableDatabase", "getReadableDatabase"} {
		v.RegisterNative(helper, method, "()"+sqliteDatabaseClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			v.MonitorEnter(self)
			defer v.MonitorExit(self)
			return e.openSQLiteHelper(self)
		})
	}
	v.RegisterNative(helper, "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		v.MonitorEnter(self)
		defer v.MonitorExit(self)
		hs, _ := self.Data.(*sqliteHelper)
		if hs == nil {
			return vm.NullVal(), nil
		}
		if hs.opening {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "SQLiteOpenHelper is opening a database")
		}
		if err := sqliteObjectDatabase(hs.dbo).Close(); err != nil {
			return vm.NullVal(), sqliteException(v, err)
		}
		hs.dbo = nil
		return vm.NullVal(), nil
	})
	v.RegisterNative(helper, "getDatabaseName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if hs, _ := self.Data.(*sqliteHelper); hs != nil {
			return hs.name, nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(helper, "setWriteAheadLoggingEnabled", "(Z)V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
}

func (e *Env) openSQLiteHelper(self *vm.Object) (vm.Val, *vm.Object) {
	v := e.VM
	hs, _ := self.Data.(*sqliteHelper)
	if hs == nil || hs.opening {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "SQLiteOpenHelper initialization is unavailable")
	}
	if active := sqliteObjectDatabase(hs.dbo); active != nil && active.conn != nil {
		return vm.RefVal(hs.dbo), nil
	}
	hs.opening = true
	defer func() { hs.opening = false }()

	name := sqliteMemoryPath
	if hs.name.Ref != nil {
		name = v.GoString(hs.name.Ref)
		if name == "" {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "database name is empty")
		}
		if !strings.HasPrefix(name, "/") {
			if hs.context == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "database Context is null")
			}
			file, ex := v.CallVirtual(hs.context, "getDatabasePath", "(Ljava/lang/String;)Ljava/io/File;", hs.name)
			if ex != nil {
				return vm.NullVal(), ex
			}
			fileName, ex := v.CallVirtual(file.Ref, "getPath", "()Ljava/lang/String;")
			if ex != nil {
				return vm.NullVal(), ex
			}
			name = v.GoString(fileName.Ref)
		}
	}
	dbo, ex := e.sqliteObjectOpen(name)
	if ex != nil {
		return vm.NullVal(), ex
	}
	db := sqliteObjectDatabase(dbo.Ref)
	defer func() {
		if hs.dbo != dbo.Ref {
			_ = db.Close()
		}
	}()

	const dbArg = "(" + sqliteDatabaseClass + ")V"
	if _, ex := v.CallVirtual(self, "onConfigure", dbArg, dbo); ex != nil {
		return vm.NullVal(), ex
	}
	version, err := db.version()
	if err != nil {
		return vm.NullVal(), sqliteException(v, err)
	}
	if version != hs.version {
		if err := db.begin("BEGIN EXCLUSIVE"); err != nil {
			return vm.NullVal(), sqliteException(v, err)
		}
		// Read again inside the write transaction so another connection
		// cannot race this helper's creation or migration.
		version, err = db.version()
		if err != nil {
			return vm.NullVal(), sqliteException(v, err)
		}
		switch {
		case version == 0:
			_, ex = v.CallVirtual(self, "onCreate", dbArg, dbo)
		case version < hs.version:
			_, ex = v.CallVirtual(self, "onUpgrade", "("+sqliteDatabaseClass+"II)V", dbo, vm.IntVal(version), vm.IntVal(hs.version))
		case version > hs.version:
			_, ex = v.CallVirtual(self, "onDowngrade", "("+sqliteDatabaseClass+"II)V", dbo, vm.IntVal(version), vm.IntVal(hs.version))
		}
		if ex != nil {
			return vm.NullVal(), ex
		}
		if len(db.tx) != 1 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "schema callback left an unbalanced transaction")
		}
		if db.tx[0].failed {
			return vm.NullVal(), v.NewThrowable("Landroid/database/sqlite/SQLiteException;", "schema callback rolled back a nested transaction")
		}
		if version != hs.version {
			if err := db.setVersion(hs.version); err != nil {
				return vm.NullVal(), sqliteException(v, err)
			}
		}
		if err := db.markSuccessful(); err != nil {
			return vm.NullVal(), sqliteException(v, err)
		}
		if err := db.end(); err != nil {
			return vm.NullVal(), sqliteException(v, err)
		}
	}
	if _, ex := v.CallVirtual(self, "onOpen", dbArg, dbo); ex != nil {
		return vm.NullVal(), ex
	}
	hs.dbo = dbo.Ref
	return dbo, nil
}
