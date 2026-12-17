//go:build !js && !cgo

package rt

import "fmt"

// stubSQLiteDB is used when the native runtime is built without cgo
// (e.g. cross-compiled wasmany-server binaries). Android SQLite calls fail
// cleanly with an explicit error instead of breaking the build.
type stubSQLiteDB struct{}

func (stubSQLiteDB) Exec(string, []any) (int64, int64, error) {
	return 0, -1, fmt.Errorf("sqlite backend unavailable (built without cgo)")
}

func (stubSQLiteDB) Query(string, []any) (*sqlQueryResult, error) {
	return nil, fmt.Errorf("sqlite backend unavailable (built without cgo)")
}

func (stubSQLiteDB) Close() error { return nil }

func (e *Env) openSQLiteBackend(guestPath string) (sqlDBHandle, bool, error) {
	return stubSQLiteDB{}, true, nil
}
