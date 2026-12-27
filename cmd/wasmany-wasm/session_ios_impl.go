//go:build js && wasm && !wasmany_android

package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/hwsim"
	iosfw "github.com/felix021/wasmany/pkg/ios/frameworks"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
	"github.com/felix021/wasmany/pkg/netbus"
)

type iosSessionState struct {
	mem       *mem.Memory
	rt        *objc.Runtime
	vfs       *iosfw.VFS
	env       *iosfw.Env
	netDialer netbus.Dialer
}

// setIOSAuthToken must be called with s.authMu held.
func (s *appSession) setIOSAuthToken(tok string) {
	if dialer := s.ios.netDialer; dialer != nil {
		dialer.SetAuthToken(tok)
	}
}

func (s *appSession) bootIOS(pkgBytes []byte, bopts bootOptions, sharedHW *hwsim.State, gpuSink *jsGPUSink) error {
	m := mem.New()
	rt := objc.New(m)
	vfs := iosfw.NewVFS("")
	machoBytes, execName, err := vfs.MountIPA(pkgBytes)
	if err != nil {
		return fmt.Errorf("mount ipa: %w", err)
	}
	// Mounting the immutable bundle is not a guest write to a shared folder.
	s.ios.mem = m
	s.ios.rt = rt
	s.ios.vfs = vfs
	s.appName = execName
	rt.LogFunc = s.logLine

	env := iosfw.NewEnv(rt, vfs)
	env.RestorePreferences(bopts.savedPrefs)
	env.SavePreferences = bopts.savePrefs
	dialer := netbus.NewDefaultDialer(bopts.origin)
	s.authMu.Lock()
	tok := s.authToken
	if tok == "" {
		tok = bopts.authToken
	}
	dialer.SetAuthToken(tok)
	s.ios.netDialer = dialer
	s.authMu.Unlock()
	env.NetDialer = dialer
	env.HW = sharedHW
	s.ios.env = env
	s.bundleID = env.BundleID
	s.files = sessionFiles{
		info: s.getVfsInfoIOS(), read: s.readVfsFileIOS, list: s.listVfsIOS,
		mkdir: s.mkdirVfsIOS, write: s.writeVfsFileIOS, remove: s.deleteVfsPathIOS,
	}
	s.closeSQLite = func() {
		env.Stopped.Store(true)
		if env.FlushOpenFiles != nil {
			env.FlushOpenFiles()
		}
		env.CloseNetworking()
		env.CloseSQLite()
	}
	if err := bopts.restoreFiles(s.files); err != nil {
		return err
	}
	if env.ReloadKeychain != nil {
		env.ReloadKeychain()
	}
	vfs.OnChange = s.emitVFSChange
	if len(bopts.processArgs) > 0 {
		env.ProcessArgs = append(env.ProcessArgs, bopts.processArgs...)
	}
	// Browser rewrites and relays do not expose the final cookie origin.
	env.DisableAutomaticCookies = true
	env.HTTPFetch = func(method, u string, headers map[string]string, body []byte) iosfw.HTTPResponse {
		fr := browserFetch(u, method, headers, body, bopts.origin, bopts.proxyPrefix, s.getAuthToken(), bopts.rewrites)
		if fr.err == nil && fr.statusCode >= 200 && fr.statusCode < 300 && strings.Contains(strings.ToLower(u), ".mp4") {
			s.lastVideoSource = u
		}
		return iosfw.HTTPResponse{
			StatusCode: fr.statusCode,
			Headers:    fr.headers,
			Body:       fr.body,
			Err:        fr.err,
		}
	}
	env.OnUIUpdate = s.emitUI
	env.OnAwaitAlert = s.awaitDialog
	env.OnAwaitIPC = func() {
		s.mu.Unlock()
		tm := time.NewTimer(3 * time.Millisecond)
		select {
		case <-tm.C:
		case <-s.stopCh:
			tm.Stop()
			env.Stopped.Store(true)
		}
		s.mu.Lock()
	}
	env.OnOpenURL = s.emitOpenURL
	env.OnClipboardWrite = s.emitClipboardWrite
	env.OnEvalJS = s.emitEvalJS
	env.OnEvaluateJS = func(script string, viewID, revision, reqID uint64) {
		s.emitEvalJSRequest(script, viewID, revision, reqID)
	}
	env.OnNeedVSync = s.emitNeedVSync
	env.SurfaceWidth = bopts.surfW
	env.SurfaceHeight = bopts.surfH
	if bopts.logicalW > 0 && bopts.logicalH > 0 {
		env.SetLogicalViewport(bopts.logicalW, bopts.logicalH, bopts.screenScale, false)
	}
	env.GLES.SetSink(gpuSink)
	env.GLES.Resize(bopts.surfW, bopts.surfH)
	env.Canvas2D.SetSink(gpuSink)
	env.Canvas2D.Resize(bopts.surfW, bopts.surfH)
	env.Audio.SetSink(jsWriteAudioPCM16)

	img, err := macho.Load(machoBytes, m, rt.ResolveMachODataSymbol)
	if err != nil {
		return fmt.Errorf("macho load: %w", err)
	}
	if err := rt.AttachImage(img); err != nil {
		return fmt.Errorf("attach objc: %w", err)
	}
	rt.CPU.MaxSteps = 80_000_000
	rt.Log("[wasmany/ios] Mounted %s (macho=%dB, classes=%d)", execName, len(machoBytes), len(rt.Classes))
	if err := rt.RunInitAndLoad(); err != nil {
		return fmt.Errorf("init/load: %w", err)
	}
	argv0 := m.AllocCString(vfs.BundleDir + "/" + execName)
	argv := m.Calloc(2, 8)
	m.Write64(argv, argv0)
	if _, err := rt.CPU.Call(img.EntryPoint, 1, argv); err != nil {
		return fmt.Errorf("guest main: %w", err)
	}
	rt.Log("[wasmany/ios] Ready (%d ARM64 steps)", rt.CPU.Steps)
	// Lift boot-time step cap so post-boot interactive IPC (e.g. Tauri bundle decompression) never truncates.
	rt.CPU.MaxSteps = 0
	if env.RunLoopReady != nil {
		env.RunLoopReady()
	}
	// Start continuous Tokio/CFRunLoop/GCD pump for async native socket/IPC callbacks
	const interval = 30 * time.Millisecond
	tk := time.NewTicker(interval)
	s.setBackgrounded = func(hidden bool) {
		if hidden {
			tk.Stop()
		}
		env.SetBackgrounded(hidden)
		if !hidden {
			tk.Reset(interval)
		}
	}
	go func() {
		defer tk.Stop()
		for {
			select {
			case <-tk.C:
				s.mu.Lock()
				if !s.backgrounded {
					env.TickTimers()
				}
				s.mu.Unlock()
			case <-s.stopCh:
				return
			}
		}
	}()
	return nil
}

func (s *appSession) exportIOSUI() any {
	if s.ios.env == nil {
		return nil
	}
	snap := s.ios.env.ExportUI()
	return &snap
}

func (s *appSession) scrollIOSView(id uint64, x, y float64) bool {
	return s.ios.env != nil && s.ios.env.ScrollIOSView(id, x, y)
}

func (s *appSession) scrollTableIOS(id uint64, y float64) bool {
	return s.ios.env != nil && s.ios.env.ScrollTable(id, y)
}

func (s *appSession) backIOS() {
	if s.ios.env != nil {
		s.ios.env.NavigateBack()
	}
}

func (s *appSession) editTextIOS(id uint64, phase, text string) {
	if s.ios.env != nil {
		s.ios.env.EditText(id, phase, text)
	}
}

func (s *appSession) tapViewIOS(id, path uint64) {
	if s.ios.env != nil {
		if path == 0 {
			s.ios.env.TapView(id)
		} else {
			s.ios.env.TapTableRow(id, path)
		}
	}
}

func (s *appSession) selectSegmentIOS(id uint64, idx int64) {
	if s.ios.env != nil {
		s.ios.env.SelectSegment(id, idx)
	}
}

func (s *appSession) tapDialogIOS(id uint64, idx int, values []string) bool {
	if s.ios.env == nil || !s.ios.env.SubmitAlert(id, idx, values) {
		return false
	}
	s.ios.env.TickTimers()
	return true
}

func (s *appSession) setClipboardIOS(v string) {
	if s.ios.env != nil {
		s.ios.env.SetClipboard(v)
	}
}

func (s *appSession) videoEndedIOS() {
	if s.ios.env != nil {
		s.ios.env.NotifyVideoEnded()
	}
}

func (s *appSession) dismissOverlayIOS() {
	if s.ios.env != nil {
		s.ios.env.DismissPresentedVC()
	}
}

func (s *appSession) tickTimersIOS() {
	if s.ios.env != nil {
		s.ios.env.PumpSensors()
		s.ios.env.TickTimers()
	}
}

func (s *appSession) readVfsFileIOS(p string) ([]byte, bool) {
	if s.ios.vfs == nil {
		return nil, false
	}
	return s.ios.vfs.ReadFile(p)
}

func (s *appSession) listVfsIOS(dir string) any {
	if s.ios.vfs == nil {
		return []iosfw.VFSEntry{}
	}
	return s.ios.vfs.ListEntries(dir)
}

func (s *appSession) writeVfsFileIOS(p string, data []byte) bool {
	if s.ios.vfs == nil {
		return false
	}
	s.ios.vfs.WriteFileSilent(p, data)
	return true
}

func (s *appSession) mkdirVfsIOS(p string) bool {
	if s.ios.vfs == nil {
		return false
	}
	s.ios.vfs.MkdirAllSilent(p)
	return true
}

func (s *appSession) deleteVfsPathIOS(p string) bool {
	if s.ios.vfs == nil {
		return false
	}
	return s.ios.vfs.RemoveSilent(p)
}

func (s *appSession) getVfsInfoIOS() map[string]any {
	homeDir := "/var/mobile/Containers/Data/Application/WASMANY"
	bundleDir := "/var/containers/Bundle/Application/WASMANY"
	if s.ios.vfs != nil {
		homeDir = s.ios.vfs.HomeDir
		bundleDir = s.ios.vfs.BundleDir
	}
	return map[string]any{
		"platform":  "ios",
		"bundleId":  s.bundleID,
		"dataDir":   homeDir,
		"bundleDir": bundleDir,
	}
}

func (s *appSession) onVSyncIOS(ts float64) {
	if s.ios.env != nil {
		s.ios.env.TickVSync(ts)
	}
}

func (s *appSession) sendTouchIOS(action, ptrID int32, x, y float32) {
	if s.ios.env != nil {
		s.ios.env.DispatchTouch(action, ptrID, x, y)
	}
}

func (s *appSession) resizeSurfaceIOS(w, h int32, logicalW, logicalH, scale float64) {
	if s.ios.env != nil {
		s.ios.env.SurfaceWidth = w
		s.ios.env.SurfaceHeight = h
		s.ios.env.GLES.Resize(w, h)
		s.ios.env.Canvas2D.Resize(w, h)
		if logicalW > 0 && logicalH > 0 {
			s.ios.env.SetLogicalViewport(logicalW, logicalH, scale, true)
		}
	}
}

func (s *appSession) gpuStatsIOS(out map[string]any) {
	if s.ios.env != nil {
		out["glFrames"] = s.ios.env.GLES.FrameCount
		out["glDraws"] = s.ios.env.GLES.TotalDrawCalls
		out["glTris"] = s.ios.env.GLES.TotalTriangles
		out["c2dFrames"] = s.ios.env.Canvas2D.FrameCount
		out["audioPackets"] = s.ios.env.Audio.Packets
	}
}

func (s *appSession) webInterceptIOS(reqURL, method string, headers map[string]string, body []byte) (int, string, map[string]string, []byte, bool) {
	if s.ios.env == nil {
		return 0, "", nil, nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ios.env.WebInterceptRequest(reqURL, method, headers, body)
}

func (s *appSession) webCallJSInterfaceIOS(iface, meth, rawArgsJSON string) (string, error) {
	if s.ios.env == nil {
		return "", fmt.Errorf("iOS runtime not booted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ios.env.WebCallScriptMessageHandler(meth, rawArgsJSON)
}

func (s *appSession) webEvaluationResultIOS(viewID, revision, request uint64, value, errMsg string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if (s != sess && s != bootingSession) || s.ios.env == nil {
		return false
	}
	return s.ios.env.CompleteWebEvaluation(viewID, revision, request, value, errMsg)
}

func (s *appSession) flushOpenFilesIOS() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ios.env != nil && s.ios.env.FlushOpenFiles != nil {
		s.ios.env.FlushOpenFiles()
	}
}
