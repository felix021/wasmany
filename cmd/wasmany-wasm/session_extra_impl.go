//go:build js && wasm && !wasmany_ios && !wasmany_android

package main

import (
	"fmt"
	"path"
	"strings"

	"github.com/felix021/wasmany/pkg/harmony"
	"github.com/felix021/wasmany/pkg/linux"
	"github.com/felix021/wasmany/pkg/vbox"
	"github.com/felix021/wasmany/pkg/win32"
)

type extraSessionState struct {
	linuxRT   *linux.Runtime
	win32RT   *win32.Runtime
	harmonyRT *harmony.Runtime
	vboxInfo  *vbox.ApplianceInfo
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
	if vbox.IsVirtualBoxArtifact(fileName, pkgBytes) {
		return "vbox"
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
		ui := rt.ExportUI()
		s.appName = ui.AppName
		s.bundleID = ui.BundleName
		s.extra.harmonyRT = rt
		s.logLine(fmt.Sprintf("[harmony] booted %s (%s, %s, %d Panda classes)",
			ui.AppName, ui.BundleName, ui.ArkVMVersion, ui.ABCClassCount))
		return nil

	case "vbox":
		info, err := vbox.InspectAppliance(path.Base(fileName), pkgBytes)
		if err != nil {
			return err
		}
		s.appName = info.Name
		s.bundleID = "vbox." + info.Kind + "." + strings.ToLower(info.Name)
		s.extra.vboxInfo = info
		s.logLine(fmt.Sprintf("[vbox] inspected %s (%s, bootable=%v, gui=%v)", info.Name, info.OSType, info.BootableX86, info.HasGUIExt))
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
	case "harmony":
		if s.extra.harmonyRT != nil {
			us.Harmony = s.extra.harmonyRT.ExportUI()
		}
	case "vbox":
		if s.extra.vboxInfo != nil {
			us.VBox = s.extra.vboxInfo
		}
	}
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
		s.extra.linuxRT.SendStdin(input)
		_ = s.extra.linuxRT.Run()
	}
}

func (s *appSession) harmonyActionExtra(action, value string) {
	if s.platform == "harmony" && s.extra.harmonyRT != nil {
		s.extra.harmonyRT.DispatchAction(action, value)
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
