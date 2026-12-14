//go:build !js && !cgo

package arm64cpp

import "github.com/felix021/wasmany/pkg/ios/mem"

// Available returns false when built without cgo (pure-Go fallback).
func Available() bool { return false }

// Run is unused when Available() is false.
func Run(ctx *ExecContext, m *mem.Memory, maxSteps uint64) uint32 {
	return ExitUnhandledIns
}
