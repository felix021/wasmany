package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/elfjni"
	androidrt "github.com/felix021/wasmany/pkg/android/rt"
	androidvm "github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/harmony"
	iosfw "github.com/felix021/wasmany/pkg/ios/frameworks"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
	"github.com/felix021/wasmany/pkg/linux"
	"github.com/felix021/wasmany/pkg/win32"
)

func detectPlatform(b []byte, fileName string) (string, error) {
	if linux.IsLinuxBinary(b) {
		return "linux", nil
	}
	if win32.IsWindowsBinary(b) {
		return "win32", nil
	}
	if androidrt.IsAABArchive(b) {
		return "android", nil
	}
	if harmony.IsHarmonyPackage(b) {
		return "harmony", nil
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", fmt.Errorf("unknown binary/package format (expected .ipa, .apk, .aab, .hap/.hpa, x86 ELF, or Win32/64 .exe)")
	}
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "Payload/") && strings.Contains(f.Name, ".app/") {
			return "ios", nil
		}
		if f.Name == "classes.dex" || f.Name == "AndroidManifest.xml" ||
			f.Name == "base/manifest/AndroidManifest.xml" || strings.HasSuffix(strings.ToLower(f.Name), ".apk") {
			return "android", nil
		}
	}
	return "", fmt.Errorf("unknown archive format")
}

func main() {
	appPath := flag.String("app", "", "Path to .ipa, .apk, .aab, .hap/.hpa, x86/x86_64 ELF, or Win32/Win64 .exe")
	splitsArg := flag.String("splits", "", "Optional comma-separated split .apk paths")
	procArgs := flag.String("args", "", "Optional space-separated process arguments for Linux / Windows executables")
	imports := flag.Bool("harmony-imports", false, "Report ARM64 library and symbol coverage for a Harmony package without booting")
	dumpUI := flag.Bool("ui", false, "Print full UI JSON snapshot after boot")
	dumpVFS := flag.Bool("vfs", false, "List VFS files and sizes after boot")
	traceExc := flag.Bool("trace-exc", false, "Log caught Dalvik exceptions")
	traceSVC := flag.Bool("trace-svc", false, "Log native ARM64 SVC #0 syscalls")
	traceTraps := flag.Bool("trace-traps", false, "Log native ARM64 Bionic/JNI trap calls")
	traceHTTP := flag.Bool("trace-http", false, "Log guest HTTP/TCP network requests")
	traceFilter := flag.String("trace-filter", "", "Log Dalvik method calls matching class substring")
	rewriteArg := flag.String("rewrite", "", "Optional comma-separated URL prefix rewrites: https://api.example.com=http://127.0.0.1:18080")
	mockServerArg := flag.String("mock-server", "", "Optional catch-all mock HTTP server base URL (forwards full target URL via X-WasmAny-Target-URL)")
	tapDialogArg := flag.Int("tap-dialog", -1, "Optional post-boot dialog button index to click (e.g. 1 for Agree)")
	profile := flag.Bool("profile", false, "Print top Dalvik methods by step count")
	vfsDir := flag.String("vfs-dir", "", "Optional host directory to use as Android VFS root")
	jsCall := flag.String("js-call", "", "Optional post-boot WebView JS bridge call: iface.method:arg")
	prefArg := flag.String("pref", "", "Optional SharedPreferences seed: prefName:key=value")
	tapText := flag.String("tap-text", "", "Optional post-boot UI tap on clickable view containing text")
	waitMs := flag.Int("wait", 500, "Post-boot event loop wait duration in milliseconds")
	flag.Parse()

	if *appPath == "" {
		fmt.Fprintln(os.Stderr, "Usage: wasmany-cli -app <path/to/app> [-args '...'] [-ui]")
		os.Exit(2)
	}
	var pkgBytes []byte
	var splitAPKs []androidrt.SplitAPK
	fi, err := os.Stat(*appPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stat app: %v\n", err)
		os.Exit(1)
	}
	if fi.IsDir() {
		entries, derr := os.ReadDir(*appPath)
		if derr != nil {
			fmt.Fprintf(os.Stderr, "read dir: %v\n", derr)
			os.Exit(1)
		}
		var apkPaths []string
		for _, ent := range entries {
			if !ent.IsDir() && strings.HasSuffix(strings.ToLower(ent.Name()), ".apk") {
				apkPaths = append(apkPaths, filepath.Join(*appPath, ent.Name()))
			}
		}
		sort.Strings(apkPaths)
		if len(apkPaths) == 0 {
			fmt.Fprintf(os.Stderr, "no .apk files found in directory %s\n", *appPath)
			os.Exit(1)
		}
		basePath := ""
		for _, p := range apkPaths {
			bn := strings.ToLower(filepath.Base(p))
			if bn == "base.apk" || (!strings.HasPrefix(bn, "split_") && !strings.HasPrefix(bn, "config.") && basePath == "") {
				basePath = p
			}
		}
		if basePath == "" {
			basePath = apkPaths[0]
		}
		pkgBytes, err = os.ReadFile(basePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read base apk: %v\n", err)
			os.Exit(1)
		}
		for _, p := range apkPaths {
			if p == basePath {
				continue
			}
			sb, serr := os.ReadFile(p)
			if serr != nil {
				fmt.Fprintf(os.Stderr, "read split %s: %v\n", p, serr)
				os.Exit(1)
			}
			splitAPKs = append(splitAPKs, androidrt.SplitAPK{Name: filepath.Base(p), Bytes: sb})
		}
	} else {
		pkgBytes, err = os.ReadFile(*appPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read app: %v\n", err)
			os.Exit(1)
		}
	}
	if *splitsArg != "" {
		for _, sp := range strings.Split(*splitsArg, ",") {
			sp = strings.TrimSpace(sp)
			if sp == "" {
				continue
			}
			sb, serr := os.ReadFile(sp)
			if serr != nil {
				fmt.Fprintf(os.Stderr, "read split %s: %v\n", sp, serr)
				os.Exit(1)
			}
			splitAPKs = append(splitAPKs, androidrt.SplitAPK{Name: filepath.Base(sp), Bytes: sb})
		}
	}
	baseName := filepath.Base(*appPath)
	platform, err := detectPlatform(pkgBytes, baseName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "detect platform: %v\n", err)
		os.Exit(1)
	}

	if *imports {
		if platform != "harmony" {
			fmt.Fprintln(os.Stderr, "-harmony-imports requires a Harmony package")
			os.Exit(2)
		}
		report, err := harmony.InspectNativeImports(pkgBytes)
		if err == nil {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			err = enc.Encode(report)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "inspect Harmony native imports: %v\n", err)
			os.Exit(1)
		}
		return
	}

	var extraArgs []string
	if strings.TrimSpace(*procArgs) != "" {
		extraArgs = strings.Fields(*procArgs)
	}

	switch platform {
	case "linux":
		argv := append([]string{baseName}, extraArgs...)
		rt, err := linux.NewRuntime(pkgBytes, baseName, argv, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "linux load: %v\n", err)
			os.Exit(1)
		}
		if err := rt.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "linux run: %v\n", err)
			os.Exit(1)
		}
		ui := rt.ExportUI()
		fmt.Printf("[wasmany-cli] Executed Linux %s binary %s (exit=%d, %d x86 steps)\n", ui.Arch, baseName, ui.ExitCode, ui.Steps)
		if ui.Stdout != "" {
			fmt.Print(ui.Stdout)
			if !strings.HasSuffix(ui.Stdout, "\n") {
				fmt.Println()
			}
		}
		if *dumpUI {
			b, _ := json.MarshalIndent(ui, "", "  ")
			fmt.Println(string(b))
		}
		return

	case "win32":
		var argv []string
		if len(extraArgs) > 0 {
			argv = append([]string{baseName}, extraArgs...)
		}
		rt, err := win32.NewRuntime(pkgBytes, baseName, argv)
		if err != nil {
			fmt.Fprintf(os.Stderr, "win32 load: %v\n", err)
			os.Exit(1)
		}
		if err := rt.Boot(); err != nil {
			fmt.Fprintf(os.Stderr, "win32 boot: %v\n", err)
			os.Exit(1)
		}
		ui := rt.ExportUI()
		fmt.Printf("[wasmany-cli] Executed Windows %s (%s / api=%s) %q (frames=%d, exit=%d, %d x86 steps)\n",
			ui.Arch, ui.Subsystem, ui.GraphicsAPI, ui.WindowTitle, ui.FrameCount, ui.ExitCode, ui.Steps)
		if ui.Stdout != "" {
			fmt.Print(ui.Stdout)
			if !strings.HasSuffix(ui.Stdout, "\n") {
				fmt.Println()
			}
		}
		if *dumpUI {
			ui.FrameDataURI = ""
			b, _ := json.MarshalIndent(ui, "", "  ")
			fmt.Println(string(b))
		}
		return

	case "harmony":
		rt, err := harmony.NewRuntime(pkgBytes, baseName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "harmony load: %v\n", err)
			os.Exit(1)
		}
		ui := rt.ExportUI()
		fmt.Printf("[wasmany-cli] HarmonyOS %s %s (%s, %s, %d Panda classes, %d pages, mode=%s)\n",
			strings.ToUpper(ui.PackageFormat), ui.BundleName, ui.AppName, ui.ArkVMVersion, ui.ABCClassCount, len(ui.Pages), ui.RenderMode)
		if *dumpUI {
			ui.IconDataURI = ""
			b, _ := json.MarshalIndent(ui, "", "  ")
			fmt.Println(string(b))
		}
		return
	}

	tmpDir, err := os.MkdirTemp("", "wasmany-cli-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "mkdtemp: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	if platform == "ios" {
		m := mem.New()
		rt := objc.New(m)
		vfsRoot := tmpDir
		if *vfsDir != "" {
			vfsRoot = *vfsDir
		}
		vfs := iosfw.NewVFS(vfsRoot)
		machoBytes, execName, err := vfs.MountIPA(pkgBytes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mount ipa: %v\n", err)
			os.Exit(1)
		}
		env := iosfw.NewEnv(rt, vfs)
		if env.ReloadKeychain != nil {
			env.ReloadKeychain()
		}
		var iosRewrites [][2]string
		if *rewriteArg != "" {
			for _, pair := range strings.Split(*rewriteArg, ",") {
				if eq := strings.IndexByte(pair, '='); eq > 0 {
					iosRewrites = append(iosRewrites, [2]string{strings.TrimSpace(pair[:eq]), strings.TrimSpace(pair[eq+1:])})
				}
			}
		}
		iosMockURL, merr := parseCLIMockServerURL(*mockServerArg)
		if merr != nil {
			fmt.Fprintf(os.Stderr, "invalid -mock-server: %v\n", merr)
			os.Exit(1)
		}
		iosHTTPCli := newCLIHTTPClient(iosMockURL != nil)
		env.HTTPFetch = func(method, u string, headers map[string]string, body []byte) iosfw.HTTPResponse {
			target := u
			rewritten := false
			for _, rw := range iosRewrites {
				if strings.HasPrefix(target, rw[0]) {
					target = rw[1] + target[len(rw[0]):]
					rewritten = true
					break
				}
			}
			routedToMock := false
			if !rewritten && iosMockURL != nil {
				if mt, ok := rewriteURLToMock(u, iosMockURL); ok {
					target = mt
					routedToMock = true
				}
			}
			if *traceHTTP {
				fmt.Printf("[http-fetch] %s %s -> %s (body=%d)\n", method, u, target, len(body))
			}
			req, rerr := http.NewRequest(method, target, bytes.NewReader(body))
			if rerr != nil {
				return iosfw.HTTPResponse{Err: rerr}
			}
			for k, hv := range headers {
				if strings.EqualFold(strings.TrimSpace(k), "X-WasmAny-Target-URL") {
					continue
				}
				req.Header.Set(k, hv)
			}
			if routedToMock {
				req.Header.Set("X-WasmAny-Target-URL", u)
			}
			resp, derr := iosHTTPCli.Do(req)
			if derr != nil {
				if *traceHTTP {
					fmt.Printf("[http-fetch-err] %s %s: %v\n", method, u, derr)
				}
				return iosfw.HTTPResponse{Err: derr}
			}
			defer resp.Body.Close()
			rb, _ := io.ReadAll(resp.Body)
			rh := make(map[string]string, len(resp.Header))
			for k, vals := range resp.Header {
				if len(vals) > 0 {
					rh[k] = vals[0]
				}
			}
			if *traceHTTP {
				fmt.Printf("[http-fetch-ok] %s %s -> status=%d bytes=%d\n", method, u, resp.StatusCode, len(rb))
			}
			return iosfw.HTTPResponse{StatusCode: resp.StatusCode, Headers: rh, Body: rb}
		}
		img, err := macho.Load(machoBytes, m, rt.ResolveMachODataSymbol)
		if err != nil {
			fmt.Fprintf(os.Stderr, "macho load: %v\n", err)
			os.Exit(1)
		}
		if err := rt.AttachImage(img); err != nil {
			fmt.Fprintf(os.Stderr, "attach objc: %v\n", err)
			os.Exit(1)
		}
		rt.CPU.MaxSteps = 80_000_000
		if err := rt.RunInitAndLoad(); err != nil {
			fmt.Fprintf(os.Stderr, "init/load: %v\n", err)
			os.Exit(1)
		}
		argv0 := m.AllocCString(vfs.BundleDir + "/" + execName)
		argv := m.Calloc(2, 8)
		m.Write64(argv, argv0)
		if _, err := rt.CPU.Call(img.EntryPoint, 1, argv); err != nil {
			fmt.Fprintf(os.Stderr, "guest main: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("[wasmany-cli] Booted iOS app %s (%d classes, %d ARM64 steps)\n", execName, len(rt.Classes), rt.CPU.Steps)
		if env.RunLoopReady != nil {
			env.RunLoopReady()
		}
		deadline := time.Now().Add(time.Duration(*waitMs) * time.Millisecond)
		iosAlertTapped := false
		for time.Now().Before(deadline) {
			time.Sleep(min(30*time.Millisecond, time.Until(deadline)))
			env.TickTimers()
			if !iosAlertTapped && *tapDialogArg >= 0 {
				if uiSnap := env.ExportUI(); uiSnap.Alert != nil {
					fmt.Printf("[wasmany-cli] Tapping iOS alert id=%d action=%d (%q)\n", uiSnap.Alert.DialogID, *tapDialogArg, uiSnap.Alert.Title)
					if env.SubmitAlert(uiSnap.Alert.DialogID, *tapDialogArg, nil) {
						iosAlertTapped = true
						env.TickTimers()
					}
				}
			}
		}
		if env.FlushOpenFiles != nil {
			env.FlushOpenFiles()
		}
		if *dumpVFS {
			for p, data := range vfs.SnapshotFiles() {
				fmt.Printf("[vfs] %s (%d bytes)\n", p, len(data))
			}
		}
		if *dumpUI {
			b, _ := json.MarshalIndent(env.ExportUI(), "", "  ")
			fmt.Println(string(b))
		}
	} else {
		v := androidvm.New()
		v.TraceExceptions = *traceExc
		v.TraceFilter = *traceFilter
		if *profile {
			v.Profile = make(map[string]uint64)
		}
		vfsRoot := tmpDir
		if *vfsDir != "" {
			vfsRoot = *vfsDir
		}
		vfs := androidrt.NewVFS(vfsRoot)
		env := androidrt.NewEnv(v, vfs)
		natRT := elfjni.NewLazy(v, env)
		natRT.TraceSVC = *traceSVC
		natRT.TraceTraps = *traceTraps
		natRT.NetDialer = elfjni.DirectNetDialer{}
		env.DialTCP = func(host string, port int) (io.ReadWriteCloser, error) {
			if *traceHTTP {
				fmt.Printf("[http-tcp] dial %s:%d\n", host, port)
			}
			return elfjni.DirectNetDialer{}.DialTCP(host, port)
		}
		var rewrites [][2]string
		if *rewriteArg != "" {
			for _, pair := range strings.Split(*rewriteArg, ",") {
				if eq := strings.IndexByte(pair, '='); eq > 0 {
					rewrites = append(rewrites, [2]string{strings.TrimSpace(pair[:eq]), strings.TrimSpace(pair[eq+1:])})
				}
			}
		}
		mockURL, merr := parseCLIMockServerURL(*mockServerArg)
		if merr != nil {
			fmt.Fprintf(os.Stderr, "invalid -mock-server: %v\n", merr)
			os.Exit(1)
		}
		env.PreferHTTPBridge = mockURL != nil
		httpCli := newCLIHTTPClient(mockURL != nil)
		env.HTTPFetch = func(method, u string, headers map[string]string, body []byte) androidrt.HTTPResponse {
			target := u
			rewritten := false
			for _, rw := range rewrites {
				if strings.HasPrefix(target, rw[0]) {
					target = rw[1] + target[len(rw[0]):]
					rewritten = true
					break
				}
			}
			routedToMock := false
			if !rewritten && mockURL != nil {
				if mt, ok := rewriteURLToMock(u, mockURL); ok {
					target = mt
					routedToMock = true
				}
			}
			if *traceHTTP {
				fmt.Printf("[http-fetch] %s %s -> %s (body=%d)\n", method, u, target, len(body))
			}
			req, rerr := http.NewRequest(method, target, bytes.NewReader(body))
			if rerr != nil {
				return androidrt.HTTPResponse{Err: rerr}
			}
			for k, hv := range headers {
				if strings.EqualFold(strings.TrimSpace(k), "X-WasmAny-Target-URL") {
					continue
				}
				req.Header.Set(k, hv)
			}
			if routedToMock {
				req.Header.Set("X-WasmAny-Target-URL", u)
			}
			resp, derr := httpCli.Do(req)
			if derr != nil {
				if *traceHTTP {
					fmt.Printf("[http-fetch-err] %s %s: %v\n", method, u, derr)
				}
				return androidrt.HTTPResponse{Err: derr}
			}
			defer resp.Body.Close()
			rb, _ := io.ReadAll(resp.Body)
			rh := make(map[string]string, len(resp.Header))
			for k, vals := range resp.Header {
				if len(vals) > 0 {
					rh[k] = vals[0]
				}
			}
			if *traceHTTP {
				fmt.Printf("[http-fetch-ok] %s %s -> status=%d bytes=%d\n", method, u, resp.StatusCode, len(rb))
			}
			return androidrt.HTTPResponse{StatusCode: resp.StatusCode, Headers: rh, Body: rb}
		}
		defer natRT.Close()
		env.LoadNativeLibrary = natRT.LoadFromAPK
		v.NativeFallback = natRT.InvokeJNI
		var mountErr error
		if len(splitAPKs) > 0 {
			mountErr = env.MountAPKWithSplits(pkgBytes, splitAPKs)
		} else {
			mountErr = env.MountAPK(pkgBytes)
		}
		if mountErr != nil {
			fmt.Fprintf(os.Stderr, "mount apk/aab: %v\n", mountErr)
			os.Exit(1)
		}
		if *prefArg != "" {
			if c := strings.IndexByte(*prefArg, ':'); c > 0 {
				pName := (*prefArg)[:c]
				rest := (*prefArg)[c+1:]
				if eq := strings.IndexByte(rest, '='); eq > 0 {
					if env.Prefs[pName] == nil {
						env.Prefs[pName] = make(map[string]any)
					}
					env.Prefs[pName][rest[:eq]] = rest[eq+1:]
				}
			}
		}
		if err := env.Boot(); err != nil {
			fmt.Fprintf(os.Stderr, "boot apk/aab: %v\n", err)
			os.Exit(1)
		}
		advanceAndroidStepBudget := func(extra uint64) {
			v.LockGIL()
			v.MaxSteps = v.Steps + extra
			v.UnlockGIL()
		}
		advanceAndroidStepBudget(200_000_000)
		iters := *waitMs / 50
		if iters < 1 {
			iters = 1
		}
		jsCalled := false
		var findByText func(n *androidrt.ViewNode, sub string) uint64
		findByText = func(n *androidrt.ViewNode, sub string) uint64 {
			if n == nil {
				return 0
			}
			if n.OnClick != nil && strings.Contains(n.Text, sub) {
				return n.ID
			}
			for _, ch := range n.Children {
				if id := findByText(ch, sub); id != 0 {
					return id
				}
			}
			return 0
		}
		var tapSteps []string
		if *tapText != "" {
			for _, part := range strings.Split(*tapText, ",") {
				if p := strings.TrimSpace(part); p != "" {
					tapSteps = append(tapSteps, p)
				}
			}
		}
		tapIdx := 0
		nextTapIter := 6
		dialogTapped := false
		for i := 0; i < iters; i++ {
			time.Sleep(50 * time.Millisecond)
			natRT.PumpALooper()
			v.DrainQueues(200)
			env.LayoutIfNeeded()
			env.TickVSync(float64(time.Now().UnixNano()) / 1e6)
			if !dialogTapped && *tapDialogArg >= 0 && i >= 6 {
				if uiSnap := env.ExportUI(); uiSnap.Dialog != nil {
					fmt.Printf("[wasmany-cli] Tapping dialog id=%d action=%d (%q)\n", uiSnap.Dialog.DialogID, *tapDialogArg, uiSnap.Dialog.Title)
					if env.SubmitDialog(uiSnap.Dialog.DialogID, *tapDialogArg, nil) {
						dialogTapped = true
						natRT.PumpALooper()
						v.DrainQueues(500)
						env.LayoutIfNeeded()
					}
				}
			}
			if tapIdx < len(tapSteps) && i >= nextTapIter {
				if id := findByText(env.RootView, tapSteps[tapIdx]); id != 0 {
					fmt.Printf("[wasmany-cli] Tapping view id=%d matching %q\n", id, tapSteps[tapIdx])
					advanceAndroidStepBudget(200_000_000)
					env.TapView(id)
					tapIdx++
					nextTapIter = i + 80
				}
			}
			if !jsCalled && *jsCall != "" && i >= 15 {
				jsCalled = true
				if colon := strings.IndexByte(*jsCall, ':'); colon > 0 {
					target := (*jsCall)[:colon]
					argStr := (*jsCall)[colon+1:]
					if dot := strings.IndexByte(target, '.'); dot > 0 {
						iface, method := target[:dot], target[dot+1:]
						if obj := env.WebJSInterfaces[iface]; obj != nil {
							var targetM *androidvm.Method
							for cur := obj.Class; cur != nil && targetM == nil; cur = cur.Super {
								for _, mm := range cur.MethodList {
									if mm.Name == method && (len(mm.Params) == 1 || len(mm.Params) == 2) {
										targetM = mm
										break
									}
								}
							}
							if targetM == nil {
								fmt.Printf("[wasmany-cli] JS bridge %s.%s not found\n", iface, method)
							} else if len(targetM.Params) == 2 {
								parts := strings.SplitN(argStr, "\x1f", 2)
								if len(parts) == 1 {
									parts = append(parts, "")
								}
								fmt.Printf("[wasmany-cli] Calling JS bridge %s.%s(%s, %s)\n", iface, method, parts[0], parts[1])
								_, exc := v.ExecMethod(targetM, obj, []androidvm.Val{androidvm.RefVal(v.NewString(parts[0])), androidvm.RefVal(v.NewString(parts[1]))})
								if exc != nil {
									fmt.Printf("[wasmany-cli] JS bridge exc: %s\n", v.FormatException(exc))
								}
							} else {
								fmt.Printf("[wasmany-cli] Calling JS bridge %s.%s(%s)\n", iface, method, argStr)
								_, exc := v.ExecMethod(targetM, obj, []androidvm.Val{androidvm.RefVal(v.NewString(argStr))})
								if exc != nil {
									fmt.Printf("[wasmany-cli] JS bridge exc: %s\n", v.FormatException(exc))
								}
							}
						} else {
							fmt.Printf("[wasmany-cli] JS bridge %q not registered\n", iface)
						}
					}
				}
			}
		}
		actSummary := env.MainActivityClass
		if env.TopAct != nil && env.TopAct.Class != nil {
			topName := androidvm.DescriptorToClassName(env.TopAct.Class.Descriptor)
			if topName != "" && topName != env.MainActivityClass {
				actSummary = env.MainActivityClass + " -> " + topName
			}
		}
		fmt.Printf("[wasmany-cli] Booted Android app %s / %s (%d DEX, %d classes, %d Dalvik steps, %d ARM64 steps)\n",
			env.PkgName, actSummary, len(v.DexFiles), len(v.Classes), v.Steps, natRT.TotalARM64Steps())
		v.Close()
		if *profile {
			type kv struct {
				k string
				n uint64
			}
			var arr []kv
			for k, n := range v.Profile {
				arr = append(arr, kv{k, n})
			}
			sort.Slice(arr, func(i, j int) bool { return arr[i].n > arr[j].n })
			for i := 0; i < len(arr) && i < 25; i++ {
				fmt.Printf("[prof] %10d %s\n", arr[i].n, arr[i].k)
			}
		}
		if *dumpVFS {
			for p, data := range vfs.SnapshotFiles() {
				fmt.Printf("[vfs] %s (%d bytes)\n", p, len(data))
			}
		}
		if *dumpUI {
			b, _ := json.MarshalIndent(env.ExportUI(), "", "  ")
			fmt.Println(string(b))
		}
	}
}

func parseCLIMockServerURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("expected http(s)://host[:port], got %q", raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	return u, nil
}

func newCLIHTTPClient(mockMode bool) *http.Client {
	cli := &http.Client{Timeout: 8 * time.Second}
	if mockMode {
		cli.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return cli
}

func rewriteURLToMock(rawTarget string, mockBase *url.URL) (string, bool) {
	if mockBase == nil {
		return rawTarget, false
	}
	tu, err := url.Parse(strings.TrimSpace(rawTarget))
	if err != nil || (!strings.EqualFold(tu.Scheme, "http") && !strings.EqualFold(tu.Scheme, "https")) || tu.Host == "" {
		return rawTarget, false
	}
	baseStr := strings.TrimRight(mockBase.String(), "/")
	reqURI := tu.RequestURI()
	if reqURI == "" || !strings.HasPrefix(reqURI, "/") {
		reqURI = "/" + reqURI
	}
	return baseStr + reqURI, true
}
