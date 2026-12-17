//go:build js && wasm && !wasmany_ios

package main

import (
	"fmt"
	"io"
	"strings"
	"time"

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

func (s *appSession) setAndroidAuthToken(tok string) {
	s.authMu.RLock()
	dialer := s.android.wsDialer
	s.authMu.RUnlock()
	if dialer != nil {
		dialer.SetAuthToken(tok)
	}
}

func (s *appSession) closeAndroid() {
	if s.android.nat != nil {
		s.android.nat.Close()
	}
}

func (s *appSession) bootAndroid(pkgBytes []byte, bopts bootOptions, sharedHW *hwsim.State, gpuSink *jsGPUSink) error {
	v := androidvm.New()
	v.LogFunc = s.logLine
	vfs := androidrt.NewVFS("")
	vfs.OnChange = s.emitVFSChange
	env := androidrt.NewEnv(v, vfs)
	env.HW = sharedHW
	vfs.HW = sharedHW
	env.RefreshBuildProfile()
	natRT := elfjni.New(v, env)
	natRT.EnableVSyncPacing(true)
	env.SurfaceWidth = bopts.surfW
	env.SurfaceHeight = bopts.surfH
	env.GLES.SetSink(gpuSink)
	env.GLES.Resize(bopts.surfW, bopts.surfH)
	env.Canvas2D.SetSink(gpuSink)
	env.Canvas2D.Resize(bopts.surfW, bopts.surfH)
	env.Audio.SetSink(jsWriteAudioPCM16)
	env.OnNeedVSync = s.emitNeedVSync
	if bopts.origin != "" {
		dialer := elfjni.NewWSNetDialer(bopts.origin)
		dialer.SetAuthToken(bopts.authToken)
		natRT.NetDialer = dialer
		s.android.wsDialer = dialer
		env.DialTCP = func(host string, port int) (io.ReadWriteCloser, error) {
			return dialer.DialTCP(host, port)
		}
	}
	env.LoadNativeLibrary = natRT.LoadFromAPK
	v.NativeFallback = natRT.InvokeJNI
	s.android.vm = v
	s.android.vfs = vfs
	s.android.env = env
	s.android.nat = natRT
	for k, kv := range bopts.initPrefs {
		env.Prefs[k] = kv
	}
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
	env.OnEvalJS = s.emitEvalJS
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
	s.appName = env.MainActivityClass
	if idx := strings.LastIndexByte(s.appName, '.'); idx >= 0 {
		s.appName = s.appName[idx+1:]
	}
	v.Log("[wasmany/android] Mounted %s (dex=%d, classes=%d, launcher=%s)",
		env.PkgName, len(v.DexFiles), len(v.Classes), env.MainActivityClass)
	if err := env.Boot(); err != nil {
		return fmt.Errorf("boot apk: %w", err)
	}
	// Wait briefly for native ARM64 threads (e.g. Tauri/Wry) to create WebView & load initial HTML
	if len(natRT.LoadedLibs) > 0 {
		for i := 0; i < 20; i++ {
			time.Sleep(40 * time.Millisecond)
			natRT.PumpALooper()
			v.DrainQueues(200)
			env.LayoutIfNeeded()
			if env.ActiveWebHTML != "" || env.GLES.FrameCount > 0 || env.Canvas2D.FrameCount > 0 {
				break
			}
		}
		natRT.MarkBooted()
		// Start continuous ALooper + UI queue pump for async native IPC/SSH callbacks
		go func() {
			tk := time.NewTicker(25 * time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-tk.C:
					natRT.PumpALooper()
					v.DrainQueues(200)
					env.LayoutIfNeeded()
				case <-s.stopCh:
					return
				}
			}
		}()
	}
	v.Log("[wasmany/android] Ready (%d Dalvik steps, %d ARM64 steps)", v.Steps, natRT.TotalARM64Steps())
	return nil
}

func (s *appSession) exportAndroidUI() any {
	if s.android.env == nil {
		return nil
	}
	return s.android.env.ExportUI()
}

func (s *appSession) tapViewAndroid(id uint64) {
	if s.android.env != nil {
		s.android.env.TapView(id)
	}
}

func (s *appSession) setViewTextAndroid(id uint64, text string) {
	if s.android.env != nil {
		s.android.env.SetViewText(id, text)
	}
}

func (s *appSession) tapDialogAndroid(idx int, txt string) {
	if s.android.env != nil {
		s.android.env.TapDialogAction(idx, txt)
	}
}

func (s *appSession) setClipboardAndroid(v string) {
	if s.android.env != nil {
		s.android.env.Clipboard = v
	}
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
	s.android.vfs.MkdirAll(p)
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

func (s *appSession) webInterceptAndroid(reqURL, method string, hdrs map[string]string) (int, string, map[string]string, []byte, bool) {
	if s.android.env == nil {
		return 0, "", nil, nil, false
	}
	return s.android.env.InterceptWebRequest(reqURL, method, hdrs, nil, false)
}

func (s *appSession) webCallJSInterfaceAndroid(iface, meth string, callArgs []string) (string, error) {
	if s.android.env == nil {
		return "", fmt.Errorf("not booted")
	}
	res, err := s.android.env.CallWebJSInterface(iface, meth, callArgs)
	if s.android.nat != nil {
		s.android.nat.PumpALooper()
	}
	if s.android.vm != nil {
		s.android.vm.DrainQueues(200)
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

func (s *appSession) sendKeyAndroid(action, keyCode int32) {
	if s.android.env != nil {
		s.android.env.DispatchKey(action, keyCode)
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
	if s.android.env != nil {
		out["glFrames"] = s.android.env.GLES.FrameCount
		out["glDraws"] = s.android.env.GLES.TotalDrawCalls
		out["glTris"] = s.android.env.GLES.TotalTriangles
		out["c2dFrames"] = s.android.env.Canvas2D.FrameCount
		out["audioPackets"] = s.android.env.Audio.Packets
	}
}

func (s *appSession) refreshBuildProfileAndroid() {
	if s.android.env != nil {
		s.android.env.RefreshBuildProfile()
	}
}
