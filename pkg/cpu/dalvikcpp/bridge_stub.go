//go:build !js && !cgo

package dalvikcpp

// Available reports false when neither cgo nor js/wasm host is active.
func Available() bool { return false }

// Run falls back to the Go Dalvik interpreter when cgo is disabled.
func Run(ctx *ExecContext, insns []uint16, maxSteps uint64) uint32 {
	return ExitUnhandled
}

// CompileDBT is unavailable without cgo.
func CompileDBT(ctx *ExecContext, insns []uint16, startPC uint32, maxInsns uint32) []byte {
	return nil
}
