//go:build js && wasm && wasmany_android

package main

import (
	"fmt"

	"github.com/felix021/wasmany/pkg/hwsim"
)

type iosSessionState struct{}

func (s *appSession) setIOSAuthToken(tok string) {}

func (s *appSession) bootIOS(pkgBytes []byte, bopts bootOptions, sharedHW *hwsim.State, gpuSink *jsGPUSink) error {
	return fmt.Errorf("iOS runtime is not included in wasmany-android.wasm")
}

func (s *appSession) exportIOSUI() any                           { return nil }
func (s *appSession) scrollIOSView(id uint64, x, y float64) bool { return false }
func (s *appSession) scrollTableIOS(id uint64, y float64) bool   { return false }
func (s *appSession) backIOS()                                   {}

func (s *appSession) editTextIOS(id uint64, phase, text string) {}

func (s *appSession) tapViewIOS(id, path uint64)                                     {}
func (s *appSession) selectSegmentIOS(id uint64, idx int64)                          {}
func (s *appSession) tapDialogIOS(id uint64, idx int, values []string) bool          { return false }
func (s *appSession) setClipboardIOS(v string)                                       {}
func (s *appSession) videoEndedIOS()                                                 {}
func (s *appSession) dismissOverlayIOS()                                             {}
func (s *appSession) tickTimersIOS()                                                 {}
func (s *appSession) onVSyncIOS(ts float64)                                          {}
func (s *appSession) sendTouchIOS(action, ptrID int32, x, y float32)                 {}
func (s *appSession) resizeSurfaceIOS(w, h int32, logicalW, logicalH, scale float64) {}
func (s *appSession) gpuStatsIOS(out map[string]any)                                 {}
func (s *appSession) webInterceptIOS(reqURL, method string, headers map[string]string, body []byte) (int, string, map[string]string, []byte, bool) {
	return 0, "", nil, nil, false
}
func (s *appSession) webCallJSInterfaceIOS(iface, meth, rawArgsJSON string) (string, error) {
	return "", fmt.Errorf("iOS runtime not included")
}

func (s *appSession) webEvaluationResultIOS(viewID, revision, request uint64, value, errMsg string) bool { return false }
func (s *appSession) flushOpenFilesIOS()                                       {}
