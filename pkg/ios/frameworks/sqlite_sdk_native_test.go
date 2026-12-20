//go:build !js

package frameworks

import "testing"

func TestSDKSQLiteNativeReopen(t *testing.T) {
	app := readSQLiteSDKIPA(t)
	root := t.TempDir()
	first := bootSDKIPAWithVFS(t, app, nil, NewVFS(root))
	sqliteSDKSave(t, first)
	first.CloseSQLite()

	second := bootSDKIPAWithVFS(t, app, nil, NewVFS(root))
	t.Cleanup(second.CloseSQLite)
	sqliteSDKAssertStatus(t, second, "Restored 1 record: café")
}

func TestSQLiteNativeCloseV2(t *testing.T) {
	e, _, _, _ := layoutScene()
	t.Cleanup(e.CloseSQLite)
	testSQLiteCloseV2(t, e)
}

func TestSQLiteCopyPackagedDatabase(t *testing.T) {
	testSQLiteCopyPackagedDatabase(t, NewVFS(t.TempDir()))
}
