//go:build js && wasm && (wasmany_ios || wasmany_android)

package main

import "fmt"

type extraSessionState struct{}

func (s *appSession) setExtraAuthToken(tok string) {}

func detectExtraPlatform(pkgBytes []byte, fileName string) string {
	return ""
}

func (s *appSession) bootExtra(platform string, pkgBytes []byte, bopts bootOptions, gpuSink *jsGPUSink) error {
	return fmt.Errorf("platform %s requires unified wasmany.wasm runtime", platform)
}

func (s *appSession) populateExtraSnapshot(us *unifiedSnapshot) {}
func (s *appSession) snapshotHarmonyJSON() string               { return "{}" }
func (s *appSession) getHarmonyJSON() string                    { return "{}" }
func (s *appSession) tapViewExtra(id uint64)                    {}
func (s *appSession) tickTimersExtra()                          {}
func (s *appSession) sendTouchExtra(action int32, x, y float32) {}
func (s *appSession) sendKeyExtra(action, keyCode int32)        {}
func (s *appSession) sendStdinExtra(input string)               {}
func (s *appSession) startHarmonyVSync()                        {}
func (s *appSession) onVSyncHarmony(ts float64)                 {}
func (s *appSession) harmonyActionExtra(action, value string)   {}
func (s *appSession) listVfsExtra(dir string) any               { return []any{} }
