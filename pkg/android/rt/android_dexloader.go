package rt

import (
	"bytes"
	"fmt"
	"path"
	"strings"
	"sync"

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
	if raw, pos, lim, ok := nioByteBuffer(obj); ok {
		return raw[*pos:*lim]
	}
	if arr := obj.GetField("hb").Ref; arr != nil && len(arr.Bytes()) > 0 {
		return arr.Bytes()
	}
	return nil
}

// LoadDynamicDexBytes parses raw DEX bytes (or a ZIP/APK/JAR containing classes*.dex)
// and loads all newly discovered classes live into the Dalvik VM.
func (e *Env) LoadDynamicDexBytes(label string, raw []byte) int {
	return len(e.loadDynamicDexScoped(label, raw, nil, nil, false))
}

// LoadDynamicDexBytesLive parses raw DEX bytes and attaches liveBacking so that in-place
// native code_item decryption in guest memory is observed immediately on method execution.
func (e *Env) LoadDynamicDexBytesLive(label string, liveBacking []byte) int {
	return len(e.loadDynamicDexScoped(label, liveBacking, liveBacking, nil, false))
}

func (e *Env) loadDynamicDexScoped(label string, raw []byte, liveBacking []byte, scope *vm.ClassScope, keepExisting bool) []*vm.Class {
	if len(raw) < 32 {
		return nil
	}
	// Copy raw DEX metadata while optionally retaining live code backing.
	if len(raw) >= 112 && bytes.HasPrefix(raw, []byte("dex\n")) {
		copied := bytes.Clone(raw)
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
			return nil
		}
		if len(liveBacking) >= len(copied) {
			df.LiveBacking = liveBacking
		}
		count := len(df.Classes)
		first := ""
		if count != 0 {
			first = df.Classes[0].Descriptor
		}
		loaded := e.VM.LoadDexInScope(scope, []*dex.File{df}, keepExisting)
		e.applySingleProcessFrameworkHooks()
		e.VM.Log("[dex-dynamic] Loaded %s (%dB, %d classes, first=%s)", label, len(copied), count, first)
		return loaded
	}

	if len(raw) <= maxDexPathBytes && bytes.HasPrefix(raw, []byte("PK")) {
		files, err := parseDexClassPathFile(label, raw)
		if err != nil {
			e.VM.Log("[dex-dynamic] parse %s err: %v", label, err)
			return nil
		}
		return e.VM.LoadDexInScope(scope, files, keepExisting)
	}
	return nil
}

// Context, PackageManager and ActivityThread share one ApplicationInfo. Refresh
// these objects in place after parsing the manifest, before running guest code.
func (e *Env) refreshMountedApplication() {
	v := e.VM
	app := e.LoadedApk.GetField("mApplicationInfo").Ref
	pkg := vm.RefVal(v.NewString(e.PkgName))
	app.SetField("packageName", pkg)
	app.SetField("processName", pkg)
	app.SetField("className", vm.RefVal(v.NewString(e.AppClassName)))
	app.SetField("uid", vm.IntVal(10214))
	app.SetField("targetSdkVersion", vm.IntVal(34))
	app.SetField("minSdkVersion", vm.IntVal(24))
	app.SetField("enabled", vm.BoolVal(true))
	app.SetField("dataDir", vm.RefVal(v.NewString(e.VFS.DataDir)))
	app.SetField("nativeLibraryDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/lib/arm64")))
	app.SetField("primaryCpuAbi", vm.RefVal(v.NewString("arm64-v8a")))
	apkPath := "/data/app/" + e.PkgName + "/base.apk"
	source := vm.RefVal(v.NewString(apkPath))
	app.SetField("sourceDir", source)
	app.SetField("publicSourceDir", source)
	var splits *vm.Object
	if len(e.SplitAPKPaths) > 0 {
		splits = v.NewArray("[Ljava/lang/String;", len(e.SplitAPKPaths))
		for i, p := range e.SplitAPKPaths {
			splits.Refs()[i] = v.NewString(p)
		}
	}
	app.SetField("splitSourceDirs", vm.RefVal(splits))
	app.SetField("splitPublicSourceDirs", vm.RefVal(splits))
	loader := e.LoadedApk.GetField("mClassLoader").Ref
	base := loader.GetField("pathList").Ref.GetField("dexElements").Ref.Refs()[0]
	file := v.NewObjectWithData("Ljava/io/File;", apkPath)
	file.SetField("path", source)
	base.SetField("path", vm.RefVal(file))
	base.SetField("file", vm.RefVal(file))
	base.GetField("dexFile").Ref.SetField("mFileName", source)
}

// registerActivityThreadAndDexLoaders registers standard Android ActivityThread, ContextImpl,
// and dalvik.system.* dynamic DEX loading classes (InMemoryDexClassLoader, DexClassLoader,
// PathClassLoader, BaseDexClassLoader, DexPathList, DexFile) wired directly to VM.LoadDex.
func (e *Env) registerActivityThreadAndDexLoaders(appInfoObj *vm.Object) {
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
	loadedApk.SetField("mApplicationInfo", vm.RefVal(appInfoObj))
	appBind := v.NewObject("Landroid/app/ActivityThread$AppBindData;")
	appBind.SetField("info", vm.RefVal(loadedApk))
	appBind.SetField("appInfo", vm.RefVal(appInfoObj))
	sysCtx := v.NewObject("Landroid/app/ContextImpl;")
	sysCtx.SetField("mMainThread", vm.RefVal(actThread))
	sysCtx.SetField("mPackageInfo", vm.RefVal(loadedApk))
	allApps := v.NewObjectWithData("Ljava/util/ArrayList;", &[]vm.Val{})
	provMap := v.NewObjectWithData("Ljava/util/HashMap;", map[string]vm.Val{})
	v.RegisterHostClass("Landroid/app/Instrumentation;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/Instrumentation;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	instrObj := v.NewObject("Landroid/app/Instrumentation;")
	actThread.SetField("mInstrumentation", vm.RefVal(instrObj))
	actThread.SetField("mAllApplications", vm.RefVal(allApps))
	actThread.SetField("mProviderMap", vm.RefVal(provMap))
	actThread.SetField("mBoundApplication", vm.RefVal(appBind))
	v.RegisterNative("Landroid/app/ActivityThread;", "getInstrumentation", "()Landroid/app/Instrumentation;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cur := actThread.GetField("mInstrumentation").Ref; cur != nil {
			return vm.RefVal(cur), nil
		}
		return vm.RefVal(instrObj), nil
	})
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
	var loaderMu sync.RWMutex
	loaderScopes := make(map[*vm.Object]*vm.ClassScope)
	var dynSeq int64
	type dexFileRecord struct {
		defs  map[string]*vm.Class
		scope *vm.ClassScope
	}
	// The app loader exists before MountAPK establishes the package name.
	appCL := v.NewObject("Ldalvik/system/PathClassLoader;")

	var scopeForLoader func(loader *vm.Object) *vm.ClassScope
	scopeForLoader = func(loader *vm.Object) *vm.ClassScope {
		if loader == nil || loader == appCL {
			return nil
		}
		loaderMu.RLock()
		existing := loaderScopes[loader]
		loaderMu.RUnlock()
		if existing != nil {
			return existing
		}
		parentObj := loader.GetField(javaClassParent).Ref
		var parentScope *vm.ClassScope
		delegateApp := false
		if parentObj == appCL {
			delegateApp = true
		} else if parentObj != nil && parentObj != loader {
			parentScope = scopeForLoader(parentObj)
			if parentScope != nil {
				// Propagate app delegation from parent chain.
				for cur := parentObj; cur != nil; cur = cur.GetField(javaClassParent).Ref {
					if cur == appCL {
						delegateApp = true
						break
					}
					if cur.GetField(javaClassParent).Ref == cur {
						break
					}
				}
			}
		}
		customLoad := false
		if loader.Class != nil && !loader.Class.IsHost {
			if m := v.LookupVirtual(loader.Class, "loadClass", javaClassLookupDesc); m != nil && m.Code != nil {
				customLoad = true
			}
		}
		created := vm.NewClassScope(loader, parentScope, delegateApp, customLoad)
		loaderMu.Lock()
		if s := loaderScopes[loader]; s != nil {
			loaderMu.Unlock()
			return s
		}
		loaderScopes[loader] = created
		loaderMu.Unlock()
		return created
	}

	loadFromBufferObj := func(bb *vm.Object, owner *vm.Object) *vm.Object {
		loaderMu.Lock()
		dynSeq++
		seq := dynSeq
		loaderMu.Unlock()
		raw := extractByteBufferRaw(bb)
		var scope *vm.ClassScope
		if owner != nil {
			scope = scopeForLoader(owner)
		} else {
			scope = vm.NewClassScope(nil, nil, true, false)
		}
		rec := &dexFileRecord{defs: make(map[string]*vm.Class), scope: scope}
		dfObj := v.NewObjectWithData("Ldalvik/system/DexFile;", rec)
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
			cookie.Ints()[1] = int64(0x7f80220000 + uint64(seq)*0x100)
		}
		dfObj.SetField("mCookie", vm.RefVal(cookie))
		if len(raw) > 0 {
			for _, cls := range e.loadDynamicDexScoped(fmt.Sprintf("inmem_%d.dex", seq), raw, nil, scope, true) {
				rec.defs[cls.Descriptor] = cls
			}
		}
		return dfObj
	}

	loadFromPath := func(p string, owner *vm.Object) (*vm.Object, error) {
		data, err := readVFSClassPathFile(e.VFS, p)
		if err != nil {
			return nil, err
		}
		files, err := parseDexClassPathFile(p, data)
		if err != nil {
			return nil, err
		}
		var scope *vm.ClassScope
		if owner != nil {
			scope = scopeForLoader(owner)
		} else {
			scope = vm.NewClassScope(nil, nil, true, false)
		}
		rec := &dexFileRecord{defs: make(map[string]*vm.Class), scope: scope}
		for _, cls := range v.LoadDexInScope(scope, files, true) {
			rec.defs[cls.Descriptor] = cls
		}
		df := v.NewObjectWithData("Ldalvik/system/DexFile;", rec)
		df.SetField("mFileName", vm.RefVal(v.NewString(p)))
		return df, nil
	}
	dexPathError := func(p string, err error) *vm.Object {
		return v.NewThrowable("Ljava/io/IOException;", fmt.Sprintf("%s: %v", p, err))
	}
	makeFileElement := func(p string, df *vm.Object) *vm.Object {
		el := makeDexElem(df)
		file := v.NewObjectWithData("Ljava/io/File;", p)
		file.SetField("path", vm.RefVal(v.NewString(p)))
		el.SetField("path", vm.RefVal(file))
		el.SetField("file", vm.RefVal(file))
		return el
	}
	lookupDexFile := func(df *vm.Object, desc string, loader *vm.Object) *vm.Class {
		if df == nil {
			return nil
		}
		if rec, ok := df.Data.(*dexFileRecord); ok && rec != nil {
			cls := rec.defs[desc]
			if cls != nil && loader != nil {
				if rec.scope != nil && rec.scope.Owner() == nil {
					var parentScope *vm.ClassScope
					delegateApp := false
					if lScope := scopeForLoader(loader); lScope != nil {
						parentScope = lScope
					} else if loader == appCL {
						delegateApp = true
					}
					rec.scope.BindOwner(loader, parentScope, delegateApp, false)
				}
				if !cls.HasLoader() || cls.LoaderObject() == nil {
					cls.SetLoader(loader)
				}
				if lScope := scopeForLoader(loader); lScope != nil {
					lScope.RecordLoaded(cls)
				}
			}
			return cls
		}
		cls := v.FindDefinedClass(desc)
		if df.Data == nil && cls != nil {
			if cls.HasLoader() && cls.LoaderObject() != appCL {
				return nil
			}
		}
		return cls
	}
	libraryPath := func(self *vm.Object) string {
		if self == appCL {
			return "/data/app/" + e.PkgName + "/lib/arm64"
		}
		return v.GoString(self.GetField("_librarySearchPath").Ref)
	}
	const baseLoader = "Ldalvik/system/BaseDexClassLoader;"
	v.RegisterNative(baseLoader, "getLdLibraryPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(libraryPath(self))), nil
	})
	v.RegisterNative(baseLoader, "findLibrary", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "libname is null")
		}
		name := v.GoString(args[0].Ref)
		if e.VFS == nil || strings.ContainsAny(name, "/\x00") {
			return vm.NullVal(), nil
		}
		for dir := range strings.SplitSeq(libraryPath(self), ":") {
			if dir == "" {
				continue
			}
			file := path.Join(dir, "lib"+name+".so")
			if exists, isDir := e.VFS.Exists(file); exists && !isDir {
				return vm.RefVal(v.NewString(file)), nil
			}
		}
		return vm.NullVal(), nil
	})
	setLibraryPath := func(self *vm.Object, args []vm.Val, index int) {
		// Short overloads end with the parent ClassLoader, without a search path.
		if len(args) > index+1 {
			self.SetField("_librarySearchPath", args[index])
		}
	}
	for class, index := range map[string]int{baseLoader: 2, "Ldalvik/system/PathClassLoader;": 1, "Ldalvik/system/DexClassLoader;": 2} {
		v.RegisterNative(class, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 0 || args[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "dexPath")
			}
			setLibraryPath(self, args, index)
			self.SetField(javaClassParent, args[len(args)-1])
			_ = scopeForLoader(self)
			var elems, failures []*vm.Object
			for p := range strings.SplitSeq(v.GoString(args[0].Ref), ":") {
				if p == "" {
					continue
				}
				if e.VFS != nil {
					p = e.VFS.Norm(p)
				}
				df, err := loadFromPath(p, self)
				if err != nil {
					failures = append(failures, dexPathError(p, err))
					continue
				}
				elems = append(elems, makeFileElement(p, df))
			}
			pl := makePathList(elems)
			if len(failures) != 0 {
				arr := v.NewArray("[Ljava/io/IOException;", len(failures))
				copy(arr.Refs(), failures)
				pl.SetField("dexElementsSuppressedExceptions", vm.RefVal(arr))
			}
			self.SetField("pathList", vm.RefVal(pl))
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(baseLoader, "findClass", javaClassLookupDesc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "class name")
		}
		name := v.GoString(args[0].Ref)
		desc := javaClassDescriptor(name, false)
		if self == appCL {
			cls := v.FindDefinedClass(desc)
			if cls != nil && (!cls.HasLoader() || cls.LoaderObject() == appCL) {
				return vm.RefVal(v.ClassObject(cls)), nil
			}
		}
		pl := self.GetField("pathList").Ref
		if pl != nil {
			if elements := pl.GetField("dexElements").Ref; elements != nil {
				for _, element := range elements.Refs() {
					if element == nil {
						continue
					}
					df := element.GetField("dexFile").Ref
					if df == nil || df.Data == nil {
						continue
					}
					if cls := lookupDexFile(df, desc, self); cls != nil {
						return vm.RefVal(v.ClassObject(cls)), nil
					}
				}
			}
		}
		missing := classLookupMissing(v, name)
		if pl != nil {
			if failed := pl.GetField("dexElementsSuppressedExceptions").Ref; failed != nil && len(failed.Refs()) != 0 {
				missing.SetField("cause", vm.RefVal(failed.Refs()[0]))
			}
		}
		return vm.NullVal(), missing
	})
	inMemInitFn := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		setLibraryPath(self, args, 1)
		if len(args) > 1 {
			self.SetField(javaClassParent, args[len(args)-1])
		}
		_ = scopeForLoader(self)
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			arg0 := args[0].Ref
			if strings.HasPrefix(arg0.Class.Descriptor, "[") {
				for _, bb := range arg0.Refs() {
					if bb != nil {
						elems = append(elems, makeDexElem(loadFromBufferObj(bb, self)))
					}
				}
			} else {
				elems = append(elems, makeDexElem(loadFromBufferObj(arg0, self)))
			}
		}
		self.SetField("pathList", vm.RefVal(makePathList(elems)))
		return vm.NullVal(), nil
	}
	for _, sig := range []string{
		"([Ljava/nio/ByteBuffer;Ljava/lang/ClassLoader;)V",
		"([Ljava/nio/ByteBuffer;Ljava/lang/String;Ljava/lang/ClassLoader;)V",
		"(Ljava/nio/ByteBuffer;Ljava/lang/ClassLoader;)V",
		"(Ljava/nio/ByteBuffer;Ljava/lang/String;Ljava/lang/ClassLoader;)V",
		"",
	} {
		v.RegisterNative("Ldalvik/system/InMemoryDexClassLoader;", "<init>", sig, inMemInitFn)
	}
	v.RegisterNative("Ldalvik/system/DexPathList;", "makeInMemoryDexElements", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			for _, bb := range args[0].Ref.Refs() {
				if bb != nil {
					elems = append(elems, makeDexElem(loadFromBufferObj(bb, nil)))
				}
			}
		}
		arr := v.NewArray("[Ldalvik/system/DexPathList$Element;", len(elems))
		copy(arr.Refs(), elems)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ldalvik/system/DexPathList;", "makeDexElements", "", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var elems []*vm.Object
		if len(args) > 0 && args[0].Ref != nil {
			files, ok := args[0].Ref.Data.([]*vm.Object)
			if !ok {
				files = e.ReadJavaList(args[0].Ref)
			}
			for _, file := range files {
				if file == nil {
					continue
				}
				p, _ := file.Data.(string)
				if p == "" {
					p = v.GoString(file.GetField("path").Ref)
				}
				if e.VFS != nil {
					p = e.VFS.Norm(p)
				}
				df, err := loadFromPath(p, nil)
				if err == nil {
					elems = append(elems, makeFileElement(p, df))
				} else if len(args) > 2 && args[2].Ref != nil {
					v.CallVirtual(args[2].Ref, "add", "(Ljava/lang/Object;)Z", vm.RefVal(dexPathError(p, err)))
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
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "dex file")
		}
		p, _ := args[0].Ref.Data.(string)
		if p == "" {
			p = v.GoString(args[0].Ref.GetField("path").Ref)
		}
		df, err := loadFromPath(p, nil)
		if err != nil {
			return vm.NullVal(), dexPathError(p, err)
		}
		self.Data = df.Data
		self.SetField("mFileName", df.GetField("mFileName"))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "loadDex", "(Ljava/lang/String;Ljava/lang/String;I)Ldalvik/system/DexFile;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "dex file")
		}
		p := v.GoString(args[0].Ref)
		df, err := loadFromPath(p, nil)
		if err != nil {
			return vm.NullVal(), dexPathError(p, err)
		}
		return vm.RefVal(df), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "loadClass", "(Ljava/lang/String;Ljava/lang/ClassLoader;)Ljava/lang/Class;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			name := v.GoString(args[0].Ref)
			desc := javaClassDescriptor(strings.ReplaceAll(name, "/", "."), false)
			cls := lookupDexFile(self, desc, args[1].Ref)
			return vm.RefVal(v.ClassObject(cls)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ldalvik/system/DexFile;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// Upgrade the default app ClassLoader to a real PathClassLoader with pathList.dexElements
	// pointing at /data/app/<pkg>/base.apk (matches Android ART PathClassLoader layout).
	baseDexFile := v.NewObject("Ldalvik/system/DexFile;")
	cookieArr := v.NewArray("[J", 2)
	cookieArr.Ints()[0] = 0x7f80210000
	cookieArr.Ints()[1] = 0x7f80211000
	baseDexFile.SetField("mCookie", vm.RefVal(cookieArr))
	baseElem := makeDexElem(baseDexFile)
	appCL.SetField("pathList", vm.RefVal(makePathList([]*vm.Object{baseElem})))
	v.RegisterNative("Ljava/lang/Class;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cls, _ := self.Data.(*vm.Class); cls != nil {
			if cls.HasLoader() {
				return vm.RefVal(cls.LoaderObject()), nil
			}
		}
		return vm.RefVal(appCL), nil
	})
	v.RegisterNative("Ljava/lang/ClassLoader;", "getSystemClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(appCL), nil
	})
	loadedApk.SetField("mClassLoader", vm.RefVal(appCL))
	e.refreshMountedApplication()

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
	e.registerLocalServices()
	v.RegisterNative("Landroid/content/Context;", "deleteDatabase", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		name := v.GoString(args[0].Ref)
		if name == "" {
			return vm.BoolVal(false), nil
		}
		dbPath := name
		if !strings.HasPrefix(name, "/") {
			if self != nil {
				if fVal, exc := v.CallVirtual(self, "getDatabasePath", "(Ljava/lang/String;)Ljava/io/File;", args[0]); exc == nil && fVal.Ref != nil {
					if s, ok := fVal.Ref.Data.(string); ok && s != "" {
						dbPath = s
					} else if pVal, exc2 := v.CallVirtual(fVal.Ref, "getPath", "()Ljava/lang/String;"); exc2 == nil && pVal.Ref != nil {
						dbPath = v.GoString(pVal.Ref)
					}
				}
			}
			if !strings.HasPrefix(dbPath, "/") {
				dbPath = e.VFS.DataDir + "/databases/" + name
			}
		}
		return vm.BoolVal(e.deleteSQLiteDatabase(dbPath)), nil
	})
}

// applySingleProcessFrameworkHooks configures cross-platform runtimes (such as Apache Weex)
// that default to vfork+execve helper processes on Android to use their built-in in-process
// JS engine mode inside the single-process WebAssembly sandbox.
func (e *Env) applySingleProcessFrameworkHooks() {
	if e == nil || e.VM == nil {
		return
	}
	v := e.VM
	for _, wxCls := range []string{
		"Lcom/taobao/weex/bridge/WXParams;",
		"Lorg/apache/weex/bridge/WXParams;",
	} {
		if cls := v.FindDefinedClass(wxCls); cls != nil && !cls.IsStub {
			v.RegisterNative(wxCls, "getUseSingleProcess", "()Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
				return vm.RefVal(v.NewString("true")), nil
			})
		}
	}
}
