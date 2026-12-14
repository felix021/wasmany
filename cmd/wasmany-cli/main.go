package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/elfjni"
	androidrt "github.com/felix021/wasmany/pkg/android/rt"
	androidvm "github.com/felix021/wasmany/pkg/android/vm"
	iosfw "github.com/felix021/wasmany/pkg/ios/frameworks"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func detectPlatform(b []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", err
	}
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "Payload/") && strings.Contains(f.Name, ".app/") {
			return "ios", nil
		}
		if f.Name == "classes.dex" || f.Name == "AndroidManifest.xml" {
			return "android", nil
		}
	}
	return "", fmt.Errorf("unknown archive format (expected .ipa or .apk)")
}

func main() {
	appPath := flag.String("app", "", "Path to .ipa or .apk file")
	dumpUI := flag.Bool("ui", false, "Print full UI JSON snapshot after boot")
	flag.Parse()

	if *appPath == "" {
		fmt.Fprintln(os.Stderr, "Usage: wasmany-cli -app <path/to/app.ipa|app.apk> [-ui]")
		os.Exit(2)
	}
	pkgBytes, err := os.ReadFile(*appPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read app: %v\n", err)
		os.Exit(1)
	}
	platform, err := detectPlatform(pkgBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "detect platform: %v\n", err)
		os.Exit(1)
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
		if *dumpUI {
			b, _ := json.MarshalIndent(env.ExportUI(), "", "  ")
			fmt.Println(string(b))
		}
	} else {
		v := androidvm.New()
		vfs := androidrt.NewVFS(tmpDir)
		env := androidrt.NewEnv(v, vfs)
		natRT := elfjni.New(v, env)
		natRT.NetDialer = elfjni.DirectNetDialer{}
		defer natRT.Close()
		env.LoadNativeLibrary = natRT.LoadFromAPK
		v.NativeFallback = natRT.InvokeJNI
		if err := env.MountAPK(pkgBytes); err != nil {
			fmt.Fprintf(os.Stderr, "mount apk: %v\n", err)
			os.Exit(1)
		}
		if err := env.Boot(); err != nil {
			fmt.Fprintf(os.Stderr, "boot apk: %v\n", err)
			os.Exit(1)
		}
		// Give background native threads (e.g. Tauri/Tokio) a moment to initialize and post UI tasks
		for i := 0; i < 10; i++ {
			time.Sleep(50 * time.Millisecond)
			natRT.PumpALooper()
			v.DrainQueues(200)
		}
		fmt.Printf("[wasmany-cli] Booted Android app %s / %s (%d DEX, %d classes, %d Dalvik steps, %d ARM64 steps)\n",
			env.PkgName, env.MainActivityClass, len(v.DexFiles), len(v.Classes), v.Steps, natRT.TotalARM64Steps())
		if *dumpUI {
			b, _ := json.MarshalIndent(env.ExportUI(), "", "  ")
			fmt.Println(string(b))
		}
	}
}
