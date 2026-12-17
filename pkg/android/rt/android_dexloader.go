package rt

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

// extractByteBufferRaw extracts raw bytes from a Java ByteBuffer (heap nioTypedBuf,
// JNI NewDirectByteBuffer backed by live guest memory slice, or backing byte[]).
func extractByteBufferRaw(obj *vm.Object) []byte {
	if obj == nil {
		return nil
	}
	if b, ok := obj.Data.([]byte); ok && len(b) > 0 {
		return b
	}
	if tb, ok := obj.Data.(*nioTypedBuf); ok && tb != nil && len(tb.raw) > 0 {
		start := tb.pos * tb.elemSz
		end := tb.lim * tb.elemSz
		if end <= 0 || end > len(tb.raw) {
			end = len(tb.raw)
		}
		if start < 0 || start >= end {
			start = 0
		}
		return tb.raw[start:end]
	}
	if arr := obj.GetField("hb").Ref; arr != nil && len(arr.Bytes()) > 0 {
		return arr.Bytes()
	}
	return nil
}

// LoadDynamicDexBytes parses raw DEX bytes (or a ZIP/APK/JAR containing classes*.dex)
// and loads all newly discovered classes live into the Dalvik VM.
func (e *Env) LoadDynamicDexBytes(label string, raw []byte) int {
	return e.loadDynamicDexInternal(label, raw, nil)
}

// LoadDynamicDexBytesLive parses raw DEX bytes and attaches liveBacking so that in-place
// native code_item decryption in guest memory is observed immediately on method execution.
func (e *Env) LoadDynamicDexBytesLive(label string, liveBacking []byte) int {
	return e.loadDynamicDexInternal(label, liveBacking, liveBacking)
}

func (e *Env) loadDynamicDexInternal(label string, raw []byte, liveBacking []byte) int {
	if len(raw) < 32 {
		return 0
	}
	// Copy header/metadata for safe parsing while optionally keeping liveBacking for code_item refresh.
	copied := make([]byte, len(raw))
	copy(copied, raw)

	// Direct DEX magic ("dex\n035\0".."dex\n041\0")
	if len(copied) >= 112 && copied[0] == 'd' && copied[1] == 'e' && copied[2] == 'x' && copied[3] == '\n' {
		before := len(e.VM.Classes)
		var df *dex.File
		var err error
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					err = fmt.Errorf("panic parsing dex: %v", rec)
				}
			}()
			df, err = dex.Parse(label, copied)
		}()
		if err != nil {
			e.VM.Log("[dex-dynamic] parse %s err: %v", label, err)
			return 0
		}
		if len(liveBacking) >= len(copied) {
			df.LiveBacking = liveBacking
		}
		e.VM.LoadDex(df)
		added := len(e.VM.Classes) - before
		firstCls := ""
		if len(df.Classes) > 0 {
			firstCls = df.Classes[0].Descriptor
		}
		e.VM.Log("[dex-dynamic] Loaded %s (%dB, %d classes, first=%s, +%d new, total=%d)", label, len(copied), len(df.Classes), firstCls, added, len(e.VM.Classes))
		return len(df.Classes)
	}

	// ZIP / APK / JAR archive containing classes*.dex
	if len(copied) >= 4 && copied[0] == 'P' && copied[1] == 'K' {
		zr, err := zip.NewReader(bytes.NewReader(copied), int64(len(copied)))
		if err != nil {
			return 0
		}
		var names []string
		files := map[string][]byte{}
		for _, f := range zr.File {
			if strings.HasSuffix(f.Name, ".dex") {
				rc, oerr := f.Open()
				if oerr != nil {
					continue
				}
				b, _ := io.ReadAll(rc)
				rc.Close()
				names = append(names, f.Name)
				files[f.Name] = b
			}
		}
		sort.Strings(names)
		total := 0
		for _, n := range names {
			total += e.LoadDynamicDexBytes(label+":"+n, files[n])
		}
		return total
	}
	return 0
}

// registerActivityThreadAndDexLoaders registers standard Android ActivityThread, ContextImpl,
// and dalvik.system.* dynamic DEX loading classes (InMemoryDexClassLoader, DexClassLoader,
// PathClassLoader, BaseDexClassLoader, DexPathList, DexFile) wired directly to VM.LoadDex.
func (e *Env) registerActivityThreadAndDexLoaders() {
	v := e.VM

	// android.app.ContextImpl (extends android.content.Context so getPackageManager, getFilesDir, etc. work)
	ctxImplCls := v.RegisterHostClass("Landroid/app/ContextImpl;", "Landroid/content/Context;")
	actThreadCls := v.RegisterHostClass("Landroid/app/ActivityThread;", "Ljava/lang/Object;")
	loadedApkCls := v.RegisterHostClass("Landroid/app/LoadedApk;", "Ljava/lang/Object;")
	declareField := func(c *vm.Class, name, typ string) {
		if c == nil {
			return
		}
		if c.FieldDefs == nil {
			c.FieldDefs = make(map[string]*vm.Field)
		}
		if _, ok := c.FieldDefs[name]; !ok {
			f := &vm.Field{Class: c, Name: name, Type: typ}
			c.FieldDefs[name] = f
			c.FieldOrder = append(c.FieldOrder, f)
		}
	}
	declareField(ctxImplCls, "mMainThread", "Landroid/app/ActivityThread;")
	declareField(ctxImplCls, "mPackageInfo", "Landroid/app/LoadedApk;")
	declareField(ctxImplCls, "mOuterContext", "Landroid/content/Context;")
	declareField(loadedApkCls, "mApplication", "Landroid/app/Application;")
	declareField(loadedApkCls, "mApplicationInfo", "Landroid/content/pm/ApplicationInfo;")
	declareField(loadedApkCls, "mClassLoader", "Ljava/lang/ClassLoader;")
	appBindCls := v.RegisterHostClass("Landroid/app/ActivityThread$AppBindData;", "Ljava/lang/Object;")
	declareField(appBindCls, "info", "Landroid/app/LoadedApk;")
	declareField(appBindCls, "appInfo", "Landroid/content/pm/ApplicationInfo;")
	declareField(actThreadCls, "mInitialApplication", "Landroid/app/Application;")
	declareField(actThreadCls, "mAllApplications", "Ljava/util/ArrayList;")
	declareField(actThreadCls, "mProviderMap", "Ljava/util/Map;")
	declareField(actThreadCls, "mBoundApplication", "Landroid/app/ActivityThread$AppBindData;")

	actThread := v.NewObject("Landroid/app/ActivityThread;")
	loadedApk := v.NewObject("Landroid/app/LoadedApk;")
	appInfoObj := v.NewObject("Landroid/content/pm/ApplicationInfo;")
	appInfoObj.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	appInfoObj.SetField("className", vm.RefVal(v.NewString(e.AppClassName)))
	appInfoObj.SetField("dataDir", vm.RefVal(v.NewString("/data/user/0/"+e.PkgName)))
	appInfoObj.SetField("sourceDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/base.apk")))
	appInfoObj.SetField("publicSourceDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/base.apk")))
	appInfoObj.SetField("nativeLibraryDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/lib/arm64")))
	loadedApk.SetField("mApplicationInfo", vm.RefVal(appInfoObj))
	appBind := v.NewObject("Landroid/app/ActivityThread$AppBindData;")
	appBind.SetField("info", vm.RefVal(loadedApk))
	appBind.SetField("appInfo", vm.RefVal(appInfoObj))
	sysCtx := v.NewObject("Landroid/app/ContextImpl;")
	sysCtx.SetField("mMainThread", vm.RefVal(actThread))
	sysCtx.SetField("mPackageInfo", vm.RefVal(loadedApk))
	allApps := v.NewObjectWithData("Ljava/util/ArrayList;", &[]vm.Val{})
	provMap := v.NewObjectWithData("Ljava/util/HashMap;", map[string]vm.Val{})
	actThread.SetField("mAllApplications", vm.RefVal(allApps))
	actThread.SetField("mProviderMap", vm.RefVal(provMap))
	actThread.SetField("mBoundApplication", vm.RefVal(appBind))
	e.BaseCtx = sysCtx
	e.ActThread = actThread
	e.LoadedApk = loadedApk

	v.RegisterNative("Landroid/app/ContextImpl;", "setOuterContext", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("mOuterContext", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Application;", "attach", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("mBase", args[0])
			if abm := v.LookupVirtual(self.Class, "attachBaseContext", "(Landroid/content/Context;)V"); abm != nil {
				_, exc := v.ExecMethod(abm, self, args[:1])
				return vm.NullVal(), exc
			}
		}
		return vm.NullVal(), nil
	})

	v.RegisterNative("Landroid/app/ActivityThread;", "currentActivityThread", "()Landroid/app/ActivityThread;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.AppObj != nil && actThread.GetField("mInitialApplication").Ref == nil {
			actThread.SetField("mInitialApplication", vm.RefVal(e.AppObj))
		}
		return vm.RefVal(actThread), nil
	})
	v.RegisterNative("Landroid/app/ActivityThread;", "currentApplication", "()Landroid/app/Application;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cur := actThread.GetField("mInitialApplication").Ref; cur != nil {
			return vm.RefVal(cur), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/app/ActivityThread;", "getApplication", "()Landroid/app/Application;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cur := actThread.GetField("mInitialApplication").Ref; cur != nil {
			return vm.RefVal(cur), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/app/ActivityThread;", "currentPackageName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/app/ActivityThread;", "currentProcessName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/app/ActivityThread;", "getSystemContext", "()Landroid/app/ContextImpl;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(sysCtx), nil
	})
	v.RegisterNative("Landroid/app/ActivityThread;", "getPackageManager", "()Landroid/content/pm/IPackageManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/content/pm/PackageManager;")), nil
	})
	v.RegisterNative("Landroid/app/LoadedApk;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(v.ClassObject(v.ResolveClass("Ljava/lang/Object;")), "getClassLoader", "()Ljava/lang/ClassLoader;")
	})
	_ = loadedApk

	// dalvik.system.* dynamic DEX & ClassLoader stack
	v.RegisterHostClass("Ldalvik/system/DexPathList$Element;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ldalvik/system/DexPathList;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ldalvik/system/DexFile;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ldalvik/system/BaseDexClassLoader;", "Ljava/lang/ClassLoader;")
	v.RegisterHostClass("Ldalvik/system/PathClassLoader;", "Ldalvik/system/BaseDexClassLoader;")
	v.RegisterHostClass("Ldalvik/system/DexClassLoader;", "Ldalvik/system/BaseDexClassLoader;")
	v.RegisterHostClass("Ldalvik/system/InMemoryDexClassLoader;", "Ldalvik/system/BaseDexClassLoader;")

	makePathList := func(elems []*vm.Object) *vm.Object {
		pl := v.NewObject("Ldalvik/system/DexPathList;")
		arr := v.NewArray("[Ldalvik/system/DexPathList$Element;", len(elems))
		copy(arr.Refs(), elems)
		pl.SetField("dexElements", vm.RefVal(arr))
		return pl
	}
	makeDexElem := func(dexFileObj *vm.Object) *vm.Object {
		el := v.NewObject("Ldalvik/system/DexPathList$Element;")
		el.SetField("dexFile", vm.RefVal(dexFileObj))
		return el
	}
	dynSeq := 0
	loadFromBufferObj := func(bb *vm.Object) *vm.Object {
		dynSeq++
		raw := extractByteBufferRaw(bb)
		dfObj := v.NewObject("Ldalvik/system/DexFile;")
		var dexAddr, dexSize uint64
		if bb != nil {
			dexAddr = uint64(bb.GetField("_addr").Long())
			dexSize = uint64(bb.GetField("_cap").Long())
		}
		if dexSize == 0 {
			dexSize = uint64(len(raw))
		}
		cookie := v.NewArray("[J", 2)
		cookie.Ints()[0] = 0
		if e.AllocArtDexFile != nil {
			cookie.Ints()[1] = int64(e.AllocArtDexFile(dexAddr, dexSize))
		} else {
			cookie.Ints()[1] = int64(0x7f80220000 + uint64(dynSeq)*0x100)
		}
		dfObj.SetField("mCookie", vm.RefVal(cookie))
		if len(raw) > 0 {
			e.LoadDynamicDexBytes(fmt.Sprintf("inmem_%d.dex", dynSeq), raw)
		}
		return dfObj
	}
	loadFromPath := func(p string) *vm.Object {
		dfObj := v.NewObject("Ldalvik/system/DexFile;")
		if p == "" || e.VFS == nil {
			return dfObj
		}
		for _, part := range strings.Split(p, ":") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if data, ok := e.VFS.ReadFile(part); ok && len(data) > 0 {
				e.LoadDynamicDexBytes(part, data)
			}
		}
		return dfObj
	}

	// Ensure ClassLoader.pathList is always populated for reflective dexElements injection
	v.RegisterNative("Ldalvik/system/BaseDexClassLoader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil && args[0].Ref.Class.Descriptor == "Ljava/lang/String;" {
			elems = append(elems, makeDexElem(loadFromPath(v.GoString(args[0].Ref))))
		}
		self.SetField("pathList", vm.RefVal(makePathList(elems)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/PathClassLoader;", "findLibrary", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/PathClassLoader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			elems = append(elems, makeDexElem(loadFromPath(v.GoString(args[0].Ref))))
		}
		self.SetField("pathList", vm.RefVal(makePathList(elems)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexClassLoader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			elems = append(elems, makeDexElem(loadFromPath(v.GoString(args[0].Ref))))
		}
		self.SetField("pathList", vm.RefVal(makePathList(elems)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/InMemoryDexClassLoader;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			arg0 := args[0].Ref
			if strings.HasPrefix(arg0.Class.Descriptor, "[") {
				for _, bb := range arg0.Refs() {
					if bb != nil {
						elems = append(elems, makeDexElem(loadFromBufferObj(bb)))
					}
				}
			} else {
				elems = append(elems, makeDexElem(loadFromBufferObj(arg0)))
			}
		}
		self.SetField("pathList", vm.RefVal(makePathList(elems)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexPathList;", "makeInMemoryDexElements", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			for _, bb := range args[0].Ref.Refs() {
				if bb != nil {
					elems = append(elems, makeDexElem(loadFromBufferObj(bb)))
				}
			}
		}
		arr := v.NewArray("[Ldalvik/system/DexPathList$Element;", len(elems))
		copy(arr.Refs(), elems)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ldalvik/system/DexPathList;", "makeDexElements", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			if list, ok := args[0].Ref.Data.([]*vm.Object); ok {
				for _, fObj := range list {
					if fObj != nil {
						if fp, ok2 := fObj.Data.(string); ok2 && fp != "" {
							elems = append(elems, makeDexElem(loadFromPath(fp)))
						}
					}
				}
			}
		}
		arr := v.NewArray("[Ldalvik/system/DexPathList$Element;", len(elems))
		copy(arr.Refs(), elems)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ldalvik/system/DexPathList$Element;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		for _, a := range args {
			if a.Ref != nil && a.Ref.Class.Descriptor == "Ldalvik/system/DexFile;" {
				self.SetField("dexFile", a)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if args[0].Ref.Class.Descriptor == "Ljava/lang/String;" {
				loadFromPath(v.GoString(args[0].Ref))
			} else if fp, ok := args[0].Ref.Data.(string); ok {
				loadFromPath(fp)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "loadDex", "(Ljava/lang/String;Ljava/lang/String;I)Ldalvik/system/DexFile;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if len(args) > 0 && args[0].Ref != nil {
			p = v.GoString(args[0].Ref)
		}
		return vm.RefVal(loadFromPath(p)), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "loadClass", "(Ljava/lang/String;Ljava/lang/ClassLoader;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			name := v.GoString(args[0].Ref)
			cls := v.ResolveClass(vm.ClassNameToDescriptor(name))
			return vm.RefVal(v.ClassObject(cls)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// Upgrade the default app ClassLoader to a real PathClassLoader with pathList.dexElements
	// pointing at /data/app/<pkg>/base.apk (matches Android ART PathClassLoader layout).
	apkPath := "/data/app/" + e.PkgName + "/base.apk"
	apkFileObj := v.NewObjectWithData("Ljava/io/File;", apkPath)
	apkFileObj.SetField("path", vm.RefVal(v.NewString(apkPath)))
	baseDexFile := v.NewObject("Ldalvik/system/DexFile;")
	baseDexFile.SetField("mFileName", vm.RefVal(v.NewString(apkPath)))
	cookieArr := v.NewArray("[J", 2)
	cookieArr.Ints()[0] = 0x7f80210000
	cookieArr.Ints()[1] = 0x7f80211000
	baseDexFile.SetField("mCookie", vm.RefVal(cookieArr))
	baseElem := makeDexElem(baseDexFile)
	baseElem.SetField("path", vm.RefVal(apkFileObj))
	baseElem.SetField("file", vm.RefVal(apkFileObj))
	appCL := v.NewObject("Ldalvik/system/PathClassLoader;")
	appCL.SetField("pathList", vm.RefVal(makePathList([]*vm.Object{baseElem})))
	v.RegisterNative("Ljava/lang/Class;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(appCL), nil
	})
	v.RegisterNative("Ljava/lang/ClassLoader;", "getSystemClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(appCL), nil
	})
	loadedApk.SetField("mClassLoader", vm.RefVal(appCL))

	// dalvik.system.VMRuntime (used by hidden-API / ART inspection utilities)
	v.RegisterHostClass("Ldalvik/system/VMRuntime;", "Ljava/lang/Object;")
	vmRtObj := v.NewObject("Ldalvik/system/VMRuntime;")
	v.RegisterNative("Ldalvik/system/VMRuntime;", "getRuntime", "()Ldalvik/system/VMRuntime;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(vmRtObj), nil
	})
	v.RegisterNative("Ldalvik/system/VMRuntime;", "setHiddenApiExemptions", "([Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/VMRuntime;", "is64Bit", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ldalvik/system/VMRuntime;", "vmInstructionSet", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("arm64")), nil
	})
	v.RegisterNative("Landroid/content/Context;", "bindService", "(Landroid/content/Intent;Landroid/content/ServiceConnection;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/Context;", "deleteDatabase", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
}
