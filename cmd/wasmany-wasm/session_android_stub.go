//go:build js && wasm && wasmany_ios

package main

import (
	"fmt"

	"github.com/felix021/wasmany/pkg/hwsim"
)

type androidSessionState struct{}

func (s *appSession) setAndroidAuthToken(tok string) {}
func (s *appSession) closeAndroid()                  {}

func (s *appSession) bootAndroid(pkgBytes []byte, bopts bootOptions, sharedHW *hwsim.State, gpuSink *jsGPUSink) error {
	return fmt.Errorf("Android runtime is not included in wasmany-ios.wasm")
}

func (s *appSession) exportAndroidUI() any          { return nil }
func (s *appSession) tryGetAndroidUI() (any, bool) { return nil, false }
func (s *appSession) backAndroid()         {}

func (s *appSession) tapViewAndroid(id, rowToken uint64)                         {}
func (s *appSession) setViewTextAndroid(id uint64, text string, rowToken uint64) {}
func (s *appSession) tapDialogAndroid(id uint64, idx int, values []string) bool  { return false }
func (s *appSession) setClipboardAndroid(v string)                               {}
func (s *appSession) videoEndedAndroid()                                         {}
func (s *appSession) dismissOverlayAndroid()                                     {}
func (s *appSession) tickTimersAndroid()                                         {}
func (s *appSession) webInterceptAndroid(reqURL, method string, hdrs map[string]string, viewID, revision uint64, allowCookies bool) (int, string, map[string]string, []byte, bool) {
	return 0, "", nil, nil, false
}
func (s *appSession) webEvaluationResult(viewID, revision, request uint64, value string) bool {
	return false
}

func (s *appSession) webCallJSInterfaceAndroid(iface, meth string, callArgs []string, viewID, revision uint64) (string, error) {
	return "", fmt.Errorf("Android runtime is not included in wasmany-ios.wasm")
}
func (s *appSession) onVSyncAndroid(ts float64)                                       {}
func (s *appSession) sendTouchAndroid(action, ptrID int32, x, y float32)              {}
func (s *appSession) sendKeyAndroid(action, keyCode, meta, repeat int32, layout bool) {}
func (s *appSession) resizeSurfaceAndroid(w, h int32)                                 {}
func (s *appSession) gpuStatsAndroid(out map[string]any)                              {}
func (s *appSession) refreshBuildProfileAndroid()                                     {}

func (s *appSession) scrollViewByAndroid(id uint64, dx, dy int32) bool { return false }

func (s *appSession) saveActivityState() ([]byte, error) {
	return nil, fmt.Errorf("Android runtime unavailable")
}

func (s *appSession) readWebAsset(string) ([]byte, bool) { return nil, false }
