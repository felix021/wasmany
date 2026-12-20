package rt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestNativeLibraryPaths(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const loader = "Ljava/lang/ClassLoader;"
	const str = "Ljava/lang/String;"
	stringVal := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	call := func(o *vm.Object, name, sig string, args ...vm.Val) vm.Val {
		t.Helper()
		val, ex := v.CallVirtual(o, name, sig, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return val
	}
	cl, ex := v.CallStatic(loader, "getSystemClassLoader", "()"+loader)
	if ex != nil || cl.Ref == nil {
		t.Fatal("no system loader")
	}
	// The package name changes at APK mount time, after loader registration.
	e.PkgName = "org.example.libpath"
	const dir = "/data/app/org.example.libpath/lib/arm64"
	e.VFS.MountReadOnly(dir+"/libdemo.so", []byte("demo"))
	e.VFS.MkdirAll(dir + "/libdirectory.so")
	check := func(obj *vm.Object, paths, want string) {
		t.Helper()
		got := call(obj, "getLdLibraryPath", "()"+str)
		if got.Ref == nil || v.GoString(got.Ref) != paths {
			t.Errorf("%s library path = %q want %q", obj.Class.Descriptor, v.GoString(got.Ref), paths)
		}
		find := func(name string) *vm.Object { return call(obj, "findLibrary", "("+str+")"+str, stringVal(name)).Ref }
		if p := find("demo"); (p == nil) != (want == "") || v.GoString(p) != want {
			t.Errorf("found %q want %q", v.GoString(p), want)
		}
		for _, name := range []string{"missing", "directory", "../demo", "a/../../libdemo", "demo\x00"} {
			if find(name) != nil {
				t.Errorf("unexpected hit for %q", name)
			}
		}
	}
	check(cl.Ref, dir, dir+"/libdemo.so")
	method := call(v.ClassObject(cl.Ref.Class), "getMethod", "(Ljava/lang/String;[Ljava/lang/Class;)Ljava/lang/reflect/Method;", stringVal("getLdLibraryPath"), vm.RefVal(v.NewArray("[Ljava/lang/Class;", 0)))
	if method.Ref == nil {
		t.Fatal("library path unavailable via reflection")
	}
	e.VFS.MountReadOnly("/custom/libdemo.so", []byte("custom"))
	for _, typ := range []string{"PathClassLoader", "DexClassLoader", "InMemoryDexClassLoader"} {
		o := v.NewObject("Ldalvik/system/" + typ + ";")
		args := []vm.Val{stringVal(""), stringVal("/missing:/custom:" + dir), cl}
		sig := str + str + loader
		if typ == "DexClassLoader" {
			args = append([]vm.Val{stringVal("")}, args...)
			sig = str + sig
		}
		if typ == "InMemoryDexClassLoader" {
			args[0] = vm.RefVal(v.NewArray("[Ljava/nio/ByteBuffer;", 0))
			sig = "[Ljava/nio/ByteBuffer;" + str + loader
		}
		call(o, "<init>", "("+sig+")V", args...)
		check(o, "/missing:/custom:"+dir, "/custom/libdemo.so")
	}
	child := v.NewObject("Ldalvik/system/PathClassLoader;")
	call(child, "<init>", "("+str+loader+")V", stringVal(""), cl)
	check(child, "", "")
}

func TestMountedLoaderMetadata(t *testing.T) {
	dir := os.Getenv("WASMANY_LAZYJNI_SPLITS")
	if dir == "" {
		t.Skip("pass the split directory produced by mobile/tests/lazyjni/build.sh")
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	loader := e.LoadedApk.GetField("mClassLoader").Ref
	bound := e.ActThread.GetField("mBoundApplication").Ref.GetField("appInfo").Ref
	const split = "split_config.arm64_v8a.apk"
	if err := e.MountAPKWithSplits(read("base.apk"), []SplitAPK{{Name: split, Bytes: read(split)}}); err != nil {
		t.Fatal(err)
	}
	const base = "/data/app/org.example.lazyjni/"
	ctx, ex := v.CallVirtual(e.BaseCtx, "getApplicationInfo", "()Landroid/content/pm/ApplicationInfo;")
	if ex != nil || ctx.Ref != bound || bound != e.LoadedApk.GetField("mApplicationInfo").Ref {
		t.Error("context and loader disagree on application metadata")
	}
	for key, want := range map[string]string{"packageName": "org.example.lazyjni", "sourceDir": base + "base.apk", "nativeLibraryDir": base + "lib/arm64", "dataDir": e.VFS.DataDir} {
		if got := v.GoString(bound.GetField(key).Ref); got != want {
			t.Errorf("%s=%q want %q", key, got, want)
		}
	}
	for _, key := range []string{"splitSourceDirs", "splitPublicSourceDirs"} {
		arr := bound.GetField(key).Ref
		if arr == nil || arr.Len() != 1 || v.GoString(arr.Refs()[0]) != base+split {
			t.Errorf("missing %s", key)
		}
	}
	elem := loader.GetField("pathList").Ref.GetField("dexElements").Ref.Refs()[0]
	if v.GoString(elem.GetField("dexFile").Ref.GetField("mFileName").Ref) != base+"base.apk" || elem.GetField("file").Ref.Data != base+"base.apk" {
		t.Error("stale DEX file path")
	}
}

func BenchmarkContextApplicationInfo(b *testing.B) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	b.ReportAllocs()
	for b.Loop() {
		res, ex := v.CallVirtual(e.BaseCtx, "getApplicationInfo", "()Landroid/content/pm/ApplicationInfo;")
		if ex != nil || res.Ref == nil {
			b.Fatal("no info")
		}
	}
}
