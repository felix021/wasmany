//go:build js && wasm && !wasmany_ios

package main

import (
	"fmt"
	"io"
	"strings"
	"syscall/js"
	"time"

	"github.com/felix021/wasmany/internal/guesttime"
	"github.com/felix021/wasmany/pkg/android/elfjni"
	androidrt "github.com/felix021/wasmany/pkg/android/rt"
	androidvm "github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/hwsim"
)

type androidSessionState struct {
	vm       *androidvm.VM
	vfs      *androidrt.VFS
	env      *androidrt.Env
	nat      *elfjni.Runtime
	wsDialer *elfjni.WSNetDialer
}

// setAndroidAuthToken must be called with s.authMu held.
func (s *appSession) setAndroidAuthToken(tok string) {
	if dialer := s.android.wsDialer; dialer != nil {
		dialer.SetAuthToken(tok)
	}
}

func (s *appSession) closeAndroid() {
	if s.android.vm != nil {
		s.android.vm.Close()
	}
	if s.android.nat != nil {
		s.android.nat.Close()
	}
}

func (s *appSession) bootAndroid(pkgBytes []byte, bopts bootOptions, sharedHW *hwsim.State, gpuSink *jsGPUSink) error {
	v := androidvm.New()
	v.LogFunc = s.logLine
	vfs := androidrt.NewVFS("")
	env := androidrt.NewEnv(v, vfs)
	env.HW = sharedHW
	vfs.HW = sharedHW
	env.RefreshBuildProfile()
	natRT := elfjni.NewLazy(v, env)
	natRT.YieldLooper = yieldAndroidLooper
	s.android.nat = natRT
	natRT.EnableVSyncPacing(true)
	env.SurfaceWidth = bopts.surfW
	env.SurfaceHeight = bopts.surfH
	env.GLES.SetSink(gpuSink)
	env.GLES.Resize(bopts.surfW, bopts.surfH)
	env.Canvas2D.SetSink(gpuSink)
	env.Canvas2D.Resize(bopts.surfW, bopts.surfH)
	env.Audio.SetSink(jsWriteAudioPCM16)
	env.OnNeedVSync = s.emitNeedVSync
	env.OnJavaFrame = s.emitJavaFrame
	if bopts.origin != "" {
		dialer := elfjni.NewWSNetDialer(bopts.origin)
		s.authMu.Lock()
		tok := s.authToken
		if tok == "" {
			tok = bopts.authToken
		}
		dialer.SetAuthToken(tok)
		s.android.wsDialer = dialer
		s.authMu.Unlock()
		natRT.NetDialer = dialer
		env.DialTCP = func(host string, port int) (io.ReadWriteCloser, error) {
			return dialer.DialTCP(host, port)
		}
	}
	env.LoadNativeLibrary = natRT.LoadFromAPK
	v.NativeFallback = natRT.InvokeJNI
	s.android.vm = v
	s.android.vfs = vfs
	s.android.env = env
	s.setBackgrounded = env.SetBackgrounded
	env.OnAwaitDialog = s.awaitDialog
	for k, kv := range bopts.initPrefs {
		env.Prefs[k] = kv
	}
	env.RestorePreferences(bopts.savedPrefs)
	env.SavePreferences = bopts.savePrefs
	env.HTTPFetch = func(method, u string, headers map[string]string, body []byte) androidrt.HTTPResponse {
		fr := browserFetch(u, method, headers, body, bopts.origin, bopts.proxyPrefix, s.getAuthToken(), bopts.rewrites)
		if fr.err == nil && fr.statusCode >= 200 && fr.statusCode < 300 && strings.Contains(strings.ToLower(u), ".mp4") {
			s.lastVideoSource = u
		}
		return androidrt.HTTPResponse{
			StatusCode: fr.statusCode,
			Headers:    fr.headers,
			Body:       fr.body,
			Err:        fr.err,
		}
	}
	env.OnUIUpdate = s.emitUI
	env.OnOpenURL = s.emitOpenURL
	env.OnClipboardWrite = s.emitClipboardWrite
	if s.onEvalJS.Type() == js.TypeFunction {
		env.OnEvaluateJS = func(script string, viewID, revision, request uint64) {
			s.onEvalJS.Invoke(script, float64(viewID), float64(revision), float64(request))
		}
	}
	if len(bopts.splits) > 0 {
		splits := make([]androidrt.SplitAPK, 0, len(bopts.splits))
		for _, sp := range bopts.splits {
			splits = append(splits, androidrt.SplitAPK{Name: sp.Name, Bytes: sp.Bytes})
		}
		if err := env.MountAPKWithSplits(pkgBytes, splits); err != nil {
			return fmt.Errorf("mount split apk: %w", err)
		}
	} else {
		if err := env.MountAPK(pkgBytes); err != nil {
			return fmt.Errorf("mount apk: %w", err)
		}
	}
	s.bundleID = env.PkgName
	s.files = sessionFiles{
		info: s.getVfsInfoAndroid(), read: s.readVfsFileAndroid, list: s.listVfsAndroid,
		mkdir: s.mkdirVfsAndroid, write: s.writeVfsFileAndroid, remove: s.deleteVfsPathAndroid,
	}
	s.closeSQLite = func() { env.CloseSQLite() }
	if err := bopts.restoreFiles(s.files); err != nil {
		return err
	}
	vfs.OnChange = s.emitVFSChange
	s.appName = env.MainActivityClass
	if idx := strings.LastIndexByte(s.appName, '.'); idx >= 0 {
		s.appName = s.appName[idx+1:]
	}
	v.Log("[wasmany/android] Mounted %s (dex=%d, classes=%d, launcher=%s)",
		env.PkgName, len(v.DexFiles), len(v.Classes), env.MainActivityClass)
	// Interactive browser sessions run with unlimited step budget so large multi-DEX
	// boot sequences and concurrent background worker threads never abort UI lifecycle transitions.
	v.MaxSteps = 0
	boot := env.Boot
	if bopts.activityState != nil {
		boot = func() error { return env.BootWithActivityState(bopts.activityState) }
	}
	if err := boot(); err != nil {
		return fmt.Errorf("boot apk: %w", err)
	}
	// Wait briefly for native ARM64 threads (e.g. Tauri/Wry) to create WebView & load initial HTML
	if natRT.HasLoadedLibraries() && natRT.TotalARM64Steps() > 0 {
		for i := 0; i < 20; i++ {
			time.Sleep(40 * time.Millisecond)
			natRT.PumpALooper()
			v.DrainQueues(64)
			env.LayoutIfNeeded()
			if env.ActiveWebHTML != "" || env.GLES.FrameCount > 0 || env.Canvas2D.FrameCount > 0 {
				break
			}
		}
	}
	natRT.MarkBooted()
	go s.pumpAndroidALooper()
	v.Log("[wasmany/android] Ready (%d Dalvik steps, %d ARM64 steps)", v.Steps, natRT.TotalARM64Steps())
	return nil
}

func yieldAndroidLooper() {
	guesttime.Sleep(time.Millisecond, nil)
}

func (s *appSession) pumpAndroidALooper() {
	nat, v, env := s.android.nat, s.android.vm, s.android.env
	select {
	case <-nat.Ready():
	case <-s.stopCh:
		return
	}
	// Keep the initial delay used to let the Worker boot promise settle, even
	// when native code is first loaded from a later UI callback.
	select {
	case <-time.After(150 * time.Millisecond):
	case <-s.stopCh:
		return
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			yieldAndroidLooper()
			nat.PumpALooper()
			// DrainQueues and LayoutIfNeeded synchronize on the reentrant VM GIL,
			// so UI/evaluateJavascript callbacks posted while a JNI WebView request
			// (e.g. p2p_start) yields the GIL are serviced without deadlocking on s.mu.
			s.mu.Lock()
			active := s == sess && !s.backgrounded
			s.mu.Unlock()
			if active {
				v.LockGIL()
				if env.ActiveWebHTML != "" {
					v.DrainQueues(24)
					env.LayoutIfNeeded()
				}
				v.UnlockGIL()
			}
		case <-s.stopCh:
			return
		}
	}
}

func (s *appSession) exportAndroidUI() any {
	if s.android.env == nil {
		return nil
	}
	return s.android.env.ExportUI()
}

func (s *appSession) scrollViewByAndroid(id uint64, dx, dy int32) bool {
	return s.android.env != nil && s.android.env.ScrollViewBy(id, dx, dy)
}

func (s *appSession) backAndroid() {
	if s.android.env != nil && s.android.env.Back() {
		s.android.env.LayoutIfNeeded()
	}
}

func (s *appSession) tapViewAndroid(id, rowToken uint64) {
	if s.android.env != nil && s.android.env.TapViewWithRowToken(id, rowToken) {
		s.android.env.LayoutIfNeeded()
	}
}

func (s *appSession) setViewTextAndroid(id uint64, text string, rowToken uint64) {
	if s.android.env != nil {
		s.android.env.SetViewTextWithRowToken(id, text, rowToken)
	}
}

func (s *appSession) tapDialogAndroid(id uint64, idx int, values []string) bool {
	if s.android.env == nil || !s.android.env.SubmitDialog(id, idx, values) {
		return false
	}
	if s.android.nat != nil {
		s.android.nat.PumpALooper()
	}
	if s.android.vm != nil {
		s.android.vm.DrainQueues(500)
	}
	return true
}

func (s *appSession) setClipboardAndroid(v string) {
	if s.android.env != nil {
		s.android.env.SetClipboard(v)
	}
}

func (s *appSession) tryGetAndroidUI() (any, bool) {
	if s.android.env == nil || s.android.vm == nil {
		return nil, false
	}
	if !s.android.vm.TryLockGIL() {
		return nil, false
	}
	defer s.android.vm.UnlockGIL()
	return s.android.env.ExportUI(), true
}

func (s *appSession) videoEndedAndroid() {
	if s.android.env != nil {
		s.android.env.NotifyVideoEnded()
	}
}

func (s *appSession) dismissOverlayAndroid() {
	if s.android.env != nil {
		s.android.env.DismissPresentedActivity()
	}
}

func (s *appSession) tickTimersAndroid() {
	if s.android.env != nil {
		s.android.env.PumpSensors()
	}
	if s.android.vm != nil {
		s.android.vm.DrainQueues(500)
	}
	if s.android.env != nil {
		s.android.env.LayoutIfNeeded()
		s.android.env.TickVSync(float64(time.Now().UnixNano()) / 1e6)
		// Animation completion callbacks can remove views or request layout.
		s.android.env.LayoutIfNeeded()
	}
}

func (s *appSession) readVfsFileAndroid(p string) ([]byte, bool) {
	if s.android.vfs == nil {
		return nil, false
	}
	return s.android.vfs.ReadFile(p)
}

func (s *appSession) listVfsAndroid(dir string) any {
	if s.android.vfs == nil {
		return []androidrt.VFSEntry{}
	}
	return s.android.vfs.ListEntries(dir)
}

func (s *appSession) writeVfsFileAndroid(p string, data []byte) bool {
	if s.android.vfs == nil {
		return false
	}
	return s.android.vfs.WriteFileSilent(p, data) == nil
}

func (s *appSession) mkdirVfsAndroid(p string) bool {
	if s.android.vfs == nil {
		return false
	}
	s.android.vfs.MkdirAllSilent(p)
	return true
}

func (s *appSession) deleteVfsPathAndroid(p string) bool {
	if s.android.vfs == nil {
		return false
	}
	return s.android.vfs.RemoveSilent(p)
}

func (s *appSession) getVfsInfoAndroid() map[string]any {
	dataDir := "/data/user/0/" + s.bundleID
	if s.android.vfs != nil && s.android.vfs.DataDir != "" {
		dataDir = s.android.vfs.DataDir
	}
	return map[string]any{
		"platform":  "android",
		"bundleId":  s.bundleID,
		"dataDir":   dataDir,
		"bundleDir": "/data/app/" + s.bundleID,
	}
}

func (s *appSession) webInterceptAndroid(reqURL, method string, hdrs map[string]string, viewID, revision uint64, allowCookies bool) (int, string, map[string]string, []byte, bool) {
	s.mu.Lock()
	if s != sess || s.android.env == nil {
		s.mu.Unlock()
		return 0, "", nil, nil, false
	}
	env := s.android.env
	s.mu.Unlock()

	if viewID != 0 || revision != 0 {
		return env.InterceptWebResourceWithCredentials(viewID, revision, reqURL, method, hdrs, allowCookies)
	}
	return env.InterceptWebRequest(reqURL, method, hdrs, nil, false)
}

func (s *appSession) webEvaluationResult(viewID, revision, request uint64, value string) bool {
	s.mu.Lock()
	if s != sess || s.android.env == nil || s.android.vm == nil {
		s.mu.Unlock()
		return false
	}
	env := s.android.env
	v := s.android.vm
	s.mu.Unlock()

	if !env.CompleteWebEvaluation(viewID, revision, request, value) {
		return false
	}
	v.DrainQueues(0)
	return true
}

func (s *appSession) webCallJSInterfaceAndroid(iface, meth string, callArgs []string, viewID, revision uint64) (string, error) {
	s.mu.Lock()
	if s != sess {
		s.mu.Unlock()
		return "", fmt.Errorf("session closed")
	}
	if s.android.env == nil {
		s.mu.Unlock()
		return "", fmt.Errorf("not booted")
	}
	env := s.android.env
	nat := s.android.nat
	v := s.android.vm
	s.mu.Unlock()

	var res string
	var err error
	if viewID != 0 || revision != 0 {
		res, err = env.CallDocumentInterface(viewID, revision, iface, meth, callArgs)
	} else {
		res, err = env.CallWebJSInterface(iface, meth, callArgs)
	}
	if nat != nil {
		nat.PumpALooper()
	}
	if v != nil {
		v.DrainQueues(200)
	}
	if err != nil {
		return "", err
	}
	return res, nil
}

func (s *appSession) onVSyncAndroid(ts float64) {
	if s.android.env != nil {
		s.android.env.TickVSync(ts)
	}
}

func (s *appSession) sendTouchAndroid(action, ptrID int32, x, y float32) {
	if s.android.env != nil {
		s.android.env.DispatchTouch(action, ptrID, x, y)
	}
}

func (s *appSession) sendKeyAndroid(action, keyCode, meta, repeat int32, layout bool) {
	if s.android.env != nil {
		s.android.env.DispatchKeyWithMeta(action, keyCode, meta, repeat)
		if layout {
			s.android.env.LayoutIfNeeded()
		}
	}
}

func (s *appSession) resizeSurfaceAndroid(w, h int32) {
	if s.android.env != nil {
		s.android.env.SurfaceWidth = w
		s.android.env.SurfaceHeight = h
		s.android.env.GLES.Resize(w, h)
		s.android.env.Canvas2D.Resize(w, h)
	}
}

func (s *appSession) gpuStatsAndroid(out map[string]any) {
	if s.android.nat != nil {
		out["arm64Initialized"] = s.android.nat.Initialized()
		out["arm64Steps"] = s.android.nat.TotalARM64Steps()
	}
	if s.android.env != nil {
		out["glFrames"] = s.android.env.GLES.FrameCount
		out["glDraws"] = s.android.env.GLES.TotalDrawCalls
		out["glTris"] = s.android.env.GLES.TotalTriangles
		out["c2dFrames"] = s.android.env.Canvas2D.FrameCount
		out["audioPackets"] = s.android.env.Audio.Packets
	}
}

func (s *appSession) refreshBuildProfileAndroid() {
	env, machine := s.android.env, s.android.vm
	if env == nil || machine == nil || machine.IsClosed() {
		return
	}
	machine.LockGIL()
	defer machine.UnlockGIL()
	sessMu.RLock()
	defer sessMu.RUnlock()
	if sess != s || machine.IsClosed() {
		return
	}
	env.RefreshBuildProfile()
}

func (s *appSession) saveActivityState() ([]byte, error) {
	return s.android.env.SaveActivityState()
}

func (s *appSession) readWebAsset(url string) ([]byte, bool) {
	if s.android.env == nil {
		return nil, false
	}
	return s.android.env.ReadWebAsset(url)
}
