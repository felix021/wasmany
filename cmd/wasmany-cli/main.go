package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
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
	traceFilter := flag.String("trace-filter", "", "Log Dalvik method calls matching class substring")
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
		vfs := iosfw.NewVFS(tmpDir)
		machoBytes, execName, err := vfs.MountIPA(pkgBytes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mount ipa: %v\n", err)
			os.Exit(1)
		}
		env := iosfw.NewEnv(rt, vfs)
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
		for time.Now().Before(deadline) {
			time.Sleep(min(30*time.Millisecond, time.Until(deadline)))
			env.TickTimers()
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
		natRT.NetDialer = elfjni.DirectNetDialer{}
		env.DialTCP = func(host string, port int) (io.ReadWriteCloser, error) {
			return elfjni.DirectNetDialer{}.DialTCP(host, port)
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
		for i := 0; i < iters; i++ {
			time.Sleep(50 * time.Millisecond)
			natRT.PumpALooper()
			v.DrainQueues(200)
			env.LayoutIfNeeded()
			env.TickVSync(float64(time.Now().UnixNano()) / 1e6)
			if tapIdx < len(tapSteps) && i >= nextTapIter {
				if id := findByText(env.RootView, tapSteps[tapIdx]); id != 0 {
					fmt.Printf("[wasmany-cli] Tapping view id=%d matching %q\n", id, tapSteps[tapIdx])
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
		fmt.Printf("[wasmany-cli] Booted Android app %s / %s (%d DEX, %d classes, %d Dalvik steps, %d ARM64 steps)\n",
			env.PkgName, env.MainActivityClass, len(v.DexFiles), len(v.Classes), v.Steps, natRT.TotalARM64Steps())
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
