package frameworks

const (
	sqliteOK       = 0
	sqliteIOError  = 10
	sqliteCantOpen = 14
	sqliteMisuse   = 21
	sqliteRow      = 100
	sqliteDone     = 101

	sqliteOpenReadOnly  = 1
	sqliteOpenReadWrite = 2
	sqliteOpenCreate    = 4
	sqliteOpenMemory    = 0x80
	sqliteDefaultFlags  = sqliteOpenReadWrite | sqliteOpenCreate
)

// CloseSQLite releases the connection and statement resources of a stopped guest.
func (e *Env) CloseSQLite() {
	if closeAll := e.closeSQLite; closeAll != nil {
		e.closeSQLite = nil
		closeAll()
	}
}
