//go:build js && wasm && !wasmany_ios && !wasmany_android

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"sync/atomic"

	"github.com/felix021/wasmany/pkg/harmony"
	"github.com/felix021/wasmany/pkg/linux"
	"github.com/felix021/wasmany/pkg/netbus"
	"github.com/felix021/wasmany/pkg/win32"
)

type extraSessionState struct {
	linuxRT       *linux.Runtime
	netDialer     netbus.Dialer
	win32RT       *win32.Runtime
	harmonyRT     *harmony.Runtime
	harmonyBuffer []byte // JSON envelope prefix plus spare encoding capacity, guarded by appSession.mu
	harmonyDirty  bool
	harmonyJSON   atomic.Pointer[string] // last complete snapshot for synchronous getUI
}

// setExtraAuthToken must be called with s.authMu held.
func (s *appSession) setExtraAuthToken(tok string) {
	if dialer := s.extra.netDialer; dialer != nil {
		dialer.SetAuthToken(tok)
	}
}

func detectExtraPlatform(pkgBytes []byte, fileName string) string {
	if linux.IsLinuxBinary(pkgBytes) {
		return "linux"
	}
	if win32.IsWindowsBinary(pkgBytes) {
		return "win32"
	}
	if harmony.IsHarmonyPackage(pkgBytes) {
		return "harmony"
	}
	return ""
}

func (s *appSession) bootExtra(platform string, pkgBytes []byte, bopts bootOptions, gpuSink *jsGPUSink) error {
	fileName := bopts.fileName
	if fileName == "" {
		fileName = "app"
	}
	switch platform {
	case "linux":
		argv := []string{path.Base(fileName)}
		if len(bopts.processArgs) > 0 {
			argv = append(argv, bopts.processArgs...)
		}
		rt, err := linux.NewRuntime(pkgBytes, path.Base(fileName), argv, nil)
		if err != nil {
			return err
		}
		dialer := netbus.NewDefaultDialer(bopts.origin)
		s.authMu.Lock()
		dialer.SetAuthToken(s.authToken)
		s.extra.netDialer = dialer
		s.authMu.Unlock()
		rt.NetDialer = dialer
		rt.LogFunc = s.logLine
		if rt.Canvas2D != nil {
			rt.Canvas2D.SetSink(gpuSink)
		}
		if err := rt.Run(); err != nil {
			s.logLine(fmt.Sprintf("[linux] %v", err))
		}
		ui := rt.ExportUI()
		s.appName = path.Base(fileName)
		s.bundleID = "linux." + ui.Arch + "." + strings.ToLower(path.Base(fileName))
		s.extra.linuxRT = rt
		s.closeSQLite = func() {
			if s.extra.linuxRT != nil {
				s.extra.linuxRT.Close()
			}
		}
		s.logLine(fmt.Sprintf("[linux] executed %s (%s, steps=%d, exit=%d)", s.appName, ui.Arch, ui.Steps, ui.ExitCode))
		return nil

	case "win32":
		var argv []string
		if len(bopts.processArgs) > 0 {
			argv = append([]string{path.Base(fileName)}, bopts.processArgs...)
		}
		rt, err := win32.NewRuntime(pkgBytes, path.Base(fileName), argv)
		if err != nil {
			return err
		}
		rt.InBrowserWorker = true
		rt.LogFunc = s.logLine
		if err := rt.Boot(); err != nil {
			s.logLine(fmt.Sprintf("[win32] %v", err))
		}
		ui := rt.ExportUI()
		s.appName = ui.WindowTitle
		if s.appName == "" {
			s.appName = path.Base(fileName)
		}
		s.bundleID = "win32." + ui.Arch + "." + strings.ToLower(path.Base(fileName))
		s.extra.win32RT = rt
		s.logLine(fmt.Sprintf("[win32] booted %s (%s, subsys=%s, api=%s, frames=%d, steps=%d)",
			s.appName, ui.Arch, ui.Subsystem, ui.GraphicsAPI, ui.FrameCount, ui.Steps))
		return nil

	case "harmony":
		rt, err := harmony.NewRuntime(pkgBytes, path.Base(fileName))
		if err != nil {
			return err
		}
		rt.RestorePreferences(bopts.savedPrefs)
		rt.SavePreferences = bopts.savePrefs
		s.appName = rt.AppName
		s.bundleID = rt.BundleName
		s.extra.harmonyRT = rt
		s.files = sessionFiles{
			info: map[string]any{"platform": "harmony", "bundleId": s.bundleID, "dataDir": harmony.DataDir},
			read: rt.ReadFile, list: func(dir string) any { return rt.ListFiles(dir) },
			mkdir: rt.MkdirAllSilent, write: rt.WriteFileSilent, remove: rt.RemoveSilent,
		}
		if err := bopts.restoreFiles(s.files); err != nil {
			return err
		}
		rt.OnFileChange = s.emitVFSChange
		header, err := json.Marshal(unifiedSnapshot{Platform: platform, AppName: s.appName, BundleID: s.bundleID})
		if err != nil {
			return err
		}
		s.extra.harmonyBuffer = append(header[:len(header)-1], `,"harmony":`...)
		s.extra.harmonyDirty = true
		s.setBackgrounded = func(hidden bool) {
			rt.SetBackgrounded(hidden)
			s.extra.harmonyDirty = true
		}
		var classes uint32
		if rt.ABC != nil {
			classes = rt.ABC.NumClasses
		}
		s.logLine(fmt.Sprintf("[harmony] %s (%s, %s, %d Panda classes)",
			rt.AppName, rt.BundleName, rt.ArkVMVersion, classes))
		return nil
	}

	return fmt.Errorf("unsupported platform: %s", platform)
}

func (s *appSession) populateExtraSnapshot(us *unifiedSnapshot) {
	switch s.platform {
	case "linux":
		if s.extra.linuxRT != nil {
			us.Linux = s.extra.linuxRT.ExportUI()
		}
	case "win32":
		if s.extra.win32RT != nil {
			us.Win32 = s.extra.win32RT.ExportUI()
		}
	}
}

// Called with the session locked, or during boot before publishing it.
func (s *appSession) snapshotHarmonyJSON() string {
	extra := &s.extra
	if extra.harmonyRT == nil {
		return "{}"
	}
	if !extra.harmonyDirty {
		if published := extra.harmonyJSON.Load(); published != nil {
			return *published
		}
	}
	prefix := extra.harmonyBuffer
	data, err := extra.harmonyRT.AppendUIJSON(prefix)
	if err != nil {
		s.logLine(fmt.Sprintf("[harmony] encode UI snapshot: %v", err))
		return ""
	}
	data = append(data, '}')
	wire := string(data)
	// Oversized images must not permanently inflate the encoder scratch.
	if cap(data) <= 128<<10 {
		extra.harmonyBuffer = data[:len(prefix)]
	} else {
		extra.harmonyBuffer = bytes.Clone(prefix)
	}
	extra.harmonyJSON.Store(&wire)
	extra.harmonyDirty = false
	return wire
}

// Synchronous JS callbacks cannot wait for an in-flight guest action that
// may be yielding to the Worker. Use its last published immutable snapshot.
func (s *appSession) getHarmonyJSON() string {
	if s.mu.TryLock() {
		defer s.mu.Unlock()
		return s.snapshotHarmonyJSON()
	}
	if published := s.extra.harmonyJSON.Load(); published != nil {
		return *published
	}
	return "{}"
}

func (s *appSession) tapViewExtra(id uint64) {
	if s.platform == "win32" && s.extra.win32RT != nil {
		if id == 0xFFFFFFFF {
			s.extra.win32RT.DismissMessageBox()
		} else {
			s.extra.win32RT.ClickControl(id)
		}
		_ = s.extra.win32RT.StepFrame()
	}
}

func (s *appSession) tickTimersExtra() {
	if s.platform == "win32" && s.extra.win32RT != nil {
		_ = s.extra.win32RT.StepFrame()
	}
}

func (s *appSession) sendTouchExtra(action int32, x, y float32) {
	if s.platform == "win32" && s.extra.win32RT != nil {
		s.extra.win32RT.SendTouchOrMouse(action, x, y)
		_ = s.extra.win32RT.StepFrame()
		s.emitUI()
	}
}

func (s *appSession) sendKeyExtra(action, keyCode int32) {
	if s.platform == "win32" && s.extra.win32RT != nil {
		s.extra.win32RT.SendKey(action, keyCode)
		_ = s.extra.win32RT.StepFrame()
		s.emitUI()
	}
}

func (s *appSession) sendStdinExtra(input string) {
	if s.platform == "linux" && s.extra.linuxRT != nil {
		if strings.HasPrefix(input, "\x00RERUN:") {
			rest := strings.TrimPrefix(input, "\x00RERUN:")
			parts := strings.SplitN(rest, "\n", 2)
			var args []string
			for _, tok := range strings.Fields(parts[0]) {
				args = append(args, tok)
			}
			stdinVal := ""
			if len(parts) == 2 {
				stdinVal = parts[1]
			}
			if fresh, err := s.extra.linuxRT.RestartWithArgs(args, stdinVal); err == nil {
				s.extra.linuxRT = fresh
			}
			return
		}
		if s.extra.linuxRT.CPU.Exited || s.extra.linuxRT.CPU.Halted {
			if fresh, err := s.extra.linuxRT.RestartWithArgs(s.extra.linuxRT.Args[1:], input); err == nil {
				s.extra.linuxRT = fresh
			}
			return
		}
		s.extra.linuxRT.SendStdin(input)
		_ = s.extra.linuxRT.Run()
	}
}

func (s *appSession) startHarmonyVSync() {
	if rt := s.extra.harmonyRT; rt != nil {
		rt.SetVSyncNotifier(s.emitNeedVSync)
	}
}

func (s *appSession) onVSyncHarmony(ts float64) {
	if rt := s.extra.harmonyRT; rt != nil && rt.TickVSync(ts) {
		s.extra.harmonyDirty = true
		s.emitUI()
	}
}

func (s *appSession) harmonyActionExtra(action, value string) {
	if s.platform == "harmony" && s.extra.harmonyRT != nil {
		s.extra.harmonyDirty = true
		s.extra.harmonyRT.ApplyAction(action, value)
	}
}

func (s *appSession) listVfsExtra(dir string) any {
	if s.platform == "linux" && s.extra.linuxRT != nil {
		return s.extra.linuxRT.ListVFS(dir)
	}
	if s.platform == "win32" && s.extra.win32RT != nil {
		return s.extra.win32RT.ListVFS(dir)
	}
	return []any{}
}
