//go:build !js && !cgo

package rt

import "fmt"

func (e *Env) openSQLiteBackend(guestPath string) (sqlDBHandle, bool, error) {
	return nil, false, fmt.Errorf("sqlite backend unavailable (built without cgo)")
}
