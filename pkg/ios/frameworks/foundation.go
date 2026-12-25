package frameworks

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

const NSNotFound uint64 = 0x7fffffffffffffff

type nsArrayData struct {
	Items []uint64
}

type nsDictData struct {
	Keys   []string
	KeyObj map[string]uint64
	Vals   map[string]uint64
}

type nsDataBuf struct {
	Bytes   []byte
	GuestPt uint64
}

type nsNumberVal struct {
	IsFloat bool
	IsBool  bool
	IntVal  int64
	FltVal  float64
}

type nsValueBox struct {
	Kind string // "rect","size","point","range","ptr"
	F    [4]float64
	U    [2]uint64
}

func (e *Env) RegisterFoundation() {
	rt := e.RT

	// Register core Foundation classes
	rt.NSStringClass = rt.RegisterHostClass("NSString", "NSObject")
	rt.RegisterHostClass("NSMutableString", "NSString")
	cfStrCls := rt.RegisterHostClass("__NSCFConstantString", "NSString")
	rt.DataSymbols["___CFConstantStringClassReference"] = cfStrCls.Addr

	rt.NSNumberClass = rt.RegisterHostClass("NSNumber", "NSValue")
	rt.RegisterHostClass("NSValue", "NSObject")
	rt.RegisterHostClass("NSConstantIntegerNumber", "NSNumber")
	rt.RegisterHostClass("NSConstantDoubleNumber", "NSNumber")
	rt.RegisterHostClass("NSNull", "NSObject")

	rt.NSArrayClass = rt.RegisterHostClass("NSArray", "NSObject")
	rt.RegisterHostClass("NSConstantArray", "NSArray")
	rt.RegisterHostClass("NSMutableArray", "NSArray")

	rt.NSDictionaryClass = rt.RegisterHostClass("NSDictionary", "NSObject")
	rt.RegisterHostClass("NSMutableDictionary", "NSDictionary")

	rt.RegisterHostClass("NSSet", "NSObject")
	rt.RegisterHostClass("NSMutableSet", "NSSet")
	rt.RegisterHostClass("NSOrderedSet", "NSObject")

	rt.NSDataClass = rt.RegisterHostClass("NSData", "NSObject")
	rt.RegisterHostClass("NSMutableData", "NSData")

	rt.RegisterHostClass("NSURL", "NSObject")
	rt.RegisterHostClass("NSURLComponents", "NSObject")
	rt.RegisterHostClass("NSJSONSerialization", "NSObject")
	rt.RegisterHostClass("NSPropertyListSerialization", "NSObject")
	rt.RegisterHostClass("NSDate", "NSObject")
	rt.RegisterHostClass("NSDateFormatter", "NSObject")
	rt.RegisterHostClass("NSCalendar", "NSObject")
	rt.RegisterHostClass("NSDateComponents", "NSObject")
	rt.RegisterHostClass("NSTimeZone", "NSObject")
	rt.RegisterHostClass("NSLocale", "NSObject")
	rt.RegisterHostClass("NSUUID", "NSObject")
	rt.RegisterHostClass("NSCharacterSet", "NSObject")
	rt.RegisterHostClass("NSMutableCharacterSet", "NSCharacterSet")
	rt.RegisterHostClass("NSRegularExpression", "NSObject")
	rt.RegisterHostClass("NSTextCheckingResult", "NSObject")
	rt.RegisterHostClass("NSFileManager", "NSObject")
	rt.RegisterHostClass("NSFileHandle", "NSObject")
	rt.RegisterHostClass("NSUserDefaults", "NSObject")
	rt.RegisterHostClass("NSBundle", "NSObject")
	rt.RegisterHostClass("NSNotification", "NSObject")
	rt.RegisterHostClass("NSNotificationCenter", "NSObject")
	rt.RegisterHostClass("NSTimer", "NSObject")
	rt.RegisterHostClass("NSRunLoop", "NSObject")
	rt.RegisterHostClass("NSError", "NSObject")
	rt.RegisterHostClass("NSException", "NSObject")
	rt.RegisterHostClass("NSLock", "NSObject")
	rt.RegisterHostClass("NSThread", "NSObject")
	rt.RegisterHostClass("NSOperation", "NSObject")
	rt.RegisterHostClass("NSOperationQueue", "NSObject")
	rt.RegisterHostClass("NSProcessInfo", "NSObject")
	rt.RegisterHostClass("NSCache", "NSObject")
	rt.RegisterHostClass("NSMapTable", "NSObject")
	rt.RegisterHostClass("NSHashTable", "NSObject")
	rt.RegisterHostClass("NSPointerArray", "NSObject")
	rt.RegisterHostClass("NSIndexSet", "NSObject")
	rt.RegisterHostClass("NSScanner", "NSObject")
	rt.RegisterHostClass("NSSortDescriptor", "NSObject")
	rt.RegisterHostClass("NSNumberFormatter", "NSObject")
	rt.RegisterHostClass("NSAttributedString", "NSObject")
	rt.RegisterHostClass("NSMutableAttributedString", "NSAttributedString")
	rt.RegisterHostClass("NSInvocation", "NSObject")
	rt.RegisterHostClass("NSMachPort", "NSObject")
	rt.RegisterHostClass("NSProxy", "NSObject")
	rt.RegisterHostClass("NSInputStream", "NSObject")
	rt.RegisterHostClass("NSOutputStream", "NSObject")

	// Global singletons & constant symbols
	rt.NSNullPtr = rt.AllocHostObj("NSNull", nil)
	rt.EmptyArrayPtr = rt.AllocHostObj("NSArray", &nsArrayData{})
	rt.EmptyDictPtr = rt.AllocHostObj("NSDictionary", newNSDictData())
	rt.CFBoolTruePtr = e.MakeNSNumberBool(true)
	rt.CFBoolFalsePtr = e.MakeNSNumberBool(false)
	rt.BoxIntFunc = e.MakeNSNumberInt
	rt.BoxFloatFunc = e.MakeNSNumberFloat
	rt.BoxBoolFunc = e.MakeNSNumberBool

	// Pointer-to-pointer globals (Mach-O GOT / data pointers)
	setPtrSym := func(sym string, val uint64) {
		p := rt.AllocDataSymbol(sym, 8)
		rt.Mem.Write64(p, val)
	}
	setStrSym := func(sym, val string) {
		setPtrSym(sym, rt.MakeNSString(val))
	}

	setPtrSym("___NSArray0__", rt.EmptyArrayPtr)
	setPtrSym("___NSDictionary0__", rt.EmptyDictPtr)
	rt.DataSymbols["___NSDictionary0__struct"] = rt.EmptyDictPtr
	setPtrSym("_kCFBooleanTrue", rt.CFBoolTruePtr)
	setPtrSym("_kCFBooleanFalse", rt.CFBoolFalsePtr)
	setPtrSym("_kCFAllocatorDefault", 0)

	fVer := rt.AllocDataSymbol("_NSFoundationVersionNumber", 8)
	rt.Mem.Write64(fVer, math.Float64bits(2048.14))
	txUnk := rt.AllocDataSymbol("_NSURLSessionTransferSizeUnknown", 8)
	rt.Mem.Write64(txUnk, ^uint64(0))

	for sym, val := range map[string]string{
		"_NSDefaultRunLoopMode":                     "kCFRunLoopDefaultMode",
		"_NSRunLoopCommonModes":                     "kCFRunLoopCommonModes",
		"_kCFRunLoopDefaultMode":                    "kCFRunLoopDefaultMode",
		"_kCFRunLoopCommonModes":                    "kCFRunLoopCommonModes",
		"_NSCalendarIdentifierGregorian":            "gregorian",
		"_NSLocaleCountryCode":                      "kCFLocaleCountryCodeKey",
		"_NSInternalInconsistencyException":         "NSInternalInconsistencyException",
		"_NSCocoaErrorDomain":                       "NSCocoaErrorDomain",
		"_NSPOSIXErrorDomain":                       "NSPOSIXErrorDomain",
		"_NSURLErrorDomain":                         "NSURLErrorDomain",
		"_NSLocalizedDescriptionKey":                "NSLocalizedDescription",
		"_NSLocalizedFailureReasonErrorKey":         "NSLocalizedFailureReason",
		"_NSLocalizedRecoverySuggestionErrorKey":    "NSLocalizedRecoverySuggestion",
		"_NSUnderlyingErrorKey":                     "NSUnderlyingError",
		"_NSURLErrorFailingURLErrorKey":             "NSErrorFailingURLKey",
		"_NSURLErrorFailingURLStringErrorKey":       "NSErrorFailingURLStringKey",
		"_NSURLAuthenticationMethodServerTrust":     "NSURLAuthenticationMethodServerTrust",
		"_NSFileSize":                               "NSFileSize",
		"_NSFileCreationDate":                       "NSFileCreationDate",
		"_NSFileModificationDate":                   "NSFileModificationDate",
		"_NSFilePosixPermissions":                   "NSFilePosixPermissions",
		"_NSFileSystemFreeSize":                     "NSFileSystemFreeSize",
		"_NSKeyValueChangeNewKey":                   "new",
		"_NSURLContentModificationDateKey":          "NSURLContentModificationDateKey",
		"_NSURLFileAllocatedSizeKey":                "NSURLFileAllocatedSizeKey",
		"_NSURLIsDirectoryKey":                      "NSURLIsDirectoryKey",
		"_NSURLIsExcludedFromBackupKey":             "NSURLIsExcludedFromBackupKey",
		"_NSURLIsRegularFileKey":                    "NSURLIsRegularFileKey",
		"_NSURLTotalFileAllocatedSizeKey":           "NSURLTotalFileAllocatedSizeKey",
		"_kCFBundleIdentifierKey":                   "CFBundleIdentifier",
		"_kCFBundleVersionKey":                      "CFBundleVersion",
		"_kCFBundleExecutableKey":                   "CFBundleExecutable",
		"_kCFStreamPropertyShouldCloseNativeSocket": "kCFStreamPropertyShouldCloseNativeSocket",
	} {
		setStrSym(sym, val)
	}

	e.registerFoundationCFunctions()
	e.registerNSString()
	e.registerNSNumberAndValue()
	e.registerCollections()
	e.registerNSDataAndJSON()
	e.registerURLDateMisc()
	e.registerNetworkAndXML()
}

func newNSDictData() *nsDictData {
	return &nsDictData{
		KeyObj: make(map[string]uint64),
		Vals:   make(map[string]uint64),
	}
}

func (d *nsDictData) Set(keyStr string, keyObj, val uint64) {
	if _, ok := d.Vals[keyStr]; !ok {
		d.Keys = append(d.Keys, keyStr)
	}
	d.KeyObj[keyStr] = keyObj
	d.Vals[keyStr] = val
}

func (d *nsDictData) Delete(keyStr string) {
	if _, ok := d.Vals[keyStr]; !ok {
		return
	}
	delete(d.Vals, keyStr)
	delete(d.KeyObj, keyStr)
	for i, k := range d.Keys {
		if k == keyStr {
			d.Keys = append(d.Keys[:i], d.Keys[i+1:]...)
			break
		}
	}
}

func (e *Env) MakeNSNumberInt(v int64) uint64 {
	return e.RT.AllocHostObj("NSNumber", &nsNumberVal{IntVal: v, FltVal: float64(v)})
}

func (e *Env) MakeNSNumberFloat(v float64) uint64 {
	return e.RT.AllocHostObj("NSNumber", &nsNumberVal{IsFloat: true, IntVal: int64(v), FltVal: v})
}

func (e *Env) MakeNSNumberBool(v bool) uint64 {
	iv := int64(0)
	if v {
		iv = 1
	}
	return e.RT.AllocHostObj("NSNumber", &nsNumberVal{IsBool: true, IntVal: iv, FltVal: float64(iv)})
}

func (e *Env) ReadNSNumber(ptr uint64) (nsNumberVal, bool) {
	if ptr == 0 {
		return nsNumberVal{}, false
	}
	if ho := e.RT.GetHostObj(ptr); ho != nil {
		if nv, ok := ho.Data.(*nsNumberVal); ok {
			return *nv, true
		}
	}
	// Check compiled Mach-O constant numbers (__objc_intobj / __objc_doubleobj)
	cls := e.RT.GetObjectClass(ptr)
	if cls != nil {
		if cls.Name == "NSConstantIntegerNumber" {
			v := int64(e.RT.Mem.Read64(ptr + 16))
			enc := e.RT.Mem.ReadCString(e.RT.Mem.Read64(ptr + 8))
			return nsNumberVal{IsBool: enc == "B" || enc == "c", IntVal: v, FltVal: float64(v)}, true
		}
		if cls.Name == "NSConstantDoubleNumber" {
			f := e.RT.Mem.ReadF64(ptr + 8)
			return nsNumberVal{IsFloat: true, IntVal: int64(f), FltVal: f}, true
		}
	}
	return nsNumberVal{}, false
}

func (e *Env) ReadNSArray(ptr uint64) []uint64 {
	if ptr == 0 {
		return nil
	}
	if ho := e.RT.GetHostObj(ptr); ho != nil {
		if ad, ok := ho.Data.(*nsArrayData); ok {
			return ad.Items
		}
	}
	// Compiled NSConstantArray: +0 isa, +8 count, +16 uint64* objects
	cls := e.RT.GetObjectClass(ptr)
	if cls != nil && cls.Name == "NSConstantArray" {
		cnt := e.RT.Mem.Read64(ptr + 8)
		arrPtr := e.RT.Mem.Read64(ptr + 16)
		items := make([]uint64, cnt)
		for i := uint64(0); i < cnt; i++ {
			items[i] = e.RT.Mem.Read64(arrPtr + i*8)
		}
		return items
	}
	return nil
}

func (e *Env) MakeNSArray(items []uint64) uint64 {
	cp := make([]uint64, len(items))
	copy(cp, items)
	return e.RT.AllocHostObj("NSArray", &nsArrayData{Items: cp})
}

func (e *Env) MakeNSMutableArray(items []uint64) uint64 {
	cp := make([]uint64, len(items))
	copy(cp, items)
	return e.RT.AllocHostObj("NSMutableArray", &nsArrayData{Items: cp})
}

func (e *Env) MakeNSDictionary(m map[string]uint64) uint64 {
	d := newNSDictData()
	for k, v := range m {
		d.Set(k, e.RT.MakeNSString(k), v)
	}
	return e.RT.AllocHostObj("NSDictionary", d)
}

func (e *Env) MakeNSData(b []byte) uint64 {
	cp := make([]byte, len(b))
	copy(cp, b)
	return e.RT.AllocHostObj("NSData", &nsDataBuf{Bytes: cp})
}

func (e *Env) ReadNSData(ptr uint64) []byte {
	if ptr == 0 {
		return nil
	}
	if ho := e.RT.GetHostObj(ptr); ho != nil {
		if db, ok := ho.Data.(*nsDataBuf); ok {
			if db.GuestPt != 0 && len(db.Bytes) > 0 {
				// Sync back in case guest mutated mutableBytes
				if cur := e.RT.Mem.ReadBytes(db.GuestPt, uint64(len(db.Bytes))); cur != nil {
					copy(db.Bytes, cur)
				}
			}
			return db.Bytes
		}
	}
	return nil
}

func (e *Env) registerFoundationCFunctions() {
	rt := e.RT
	rt.RegisterSymbol("_NSLog", func(rt *objc.Runtime) {
		fmtStr := rt.GoString(rt.CPU.X[0])
		out := rt.FormatObjCString(fmtStr, rt.CPU.SP)
		e.EmitLog(out)
	})
	rt.RegisterSymbol("_NSClassFromString", func(rt *objc.Runtime) {
		name := rt.GoString(rt.CPU.X[0])
		if cls, ok := rt.Classes[name]; ok {
			rt.CPU.X[0] = cls.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_NSSelectorFromString", func(rt *objc.Runtime) {
		name := rt.GoString(rt.CPU.X[0])
		if name == "" {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.RegisterSelector(name)
	})
	rt.RegisterSymbol("_NSStringFromClass", func(rt *objc.Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		if cls != nil {
			rt.CPU.X[0] = rt.MakeNSString(cls.Name)
		} else {
			rt.CPU.X[0] = rt.MakeNSString("")
		}
	})
	rt.RegisterSymbol("_NSStringFromSelector", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.MakeNSString(rt.SelectorName(rt.CPU.X[0]))
	})
	rt.RegisterSymbol("_NSHomeDirectory", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.MakeNSString(e.VFS.HomeDir)
	})
	rt.RegisterSymbol("_NSTemporaryDirectory", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.MakeNSString(e.VFS.HomeDir + "/tmp/")
	})
	rt.RegisterSymbol("_NSSearchPathForDirectoriesInDomains", func(rt *objc.Runtime) {
		p := e.sandboxDirectory(rt.CPU.X[0])
		e.VFS.MkdirAll(p)
		rt.CPU.X[0] = e.MakeNSArray([]uint64{rt.MakeNSString(p)})
	})
	rt.RegisterSymbol("_NSGetUncaughtExceptionHandler", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_NSSetUncaughtExceptionHandler", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_CFURLCreateStringByAddingPercentEscapes", func(rt *objc.Runtime) {
		s := rt.GoString(rt.CPU.X[1])
		rt.CPU.X[0] = rt.MakeNSString(url.QueryEscape(s))
	})
	rt.RegisterSymbol("_CFURLCreateWithFileSystemPath", func(rt *objc.Runtime) {
		p := rt.GoString(rt.CPU.X[1])
		rt.CPU.X[0] = rt.AllocHostObj("NSURL", e.fileURLForPath(p, rt.CPU.X[3] != 0))
	})
	rt.RegisterSymbol("_CFRunLoopGetMain", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_CFRunLoopGetCurrent", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_CFRunLoopCopyAllModes", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MakeNSArray([]uint64{rt.MakeNSString("kCFRunLoopDefaultMode")})
	})
	rt.RegisterSymbol("_CFRunLoopContainsTimer", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	type cfRunLoopObserver struct {
		activities uint64
		repeats    bool
		order      int64
		cb         uint64
		info       uint64
		valid      bool
	}
	var cfObservers []*cfRunLoopObserver
	cfObserverByPtr := map[uint64]*cfRunLoopObserver{}
	type cfRunLoopSource struct {
		info     uint64
		perform  uint64
		valid    bool
		signaled bool
	}
	var cfSourceList []*cfRunLoopSource
	cfSources := map[uint64]*cfRunLoopSource{}
	type cfRunLoopTimer struct {
		ptr   uint64
		cb    uint64
		info  uint64
		valid bool
		armed bool
		due   time.Time
	}
	var cfTimerList []*cfRunLoopTimer
	cfTimers := map[uint64]*cfRunLoopTimer{}
	var cfBlocks []uint64
	cfRunLoopStarted := false
	cfWaiting := false
	cfCycleDepth := 0
	cfWakePending := false
	fireCFObservers := func(act uint64) {
		// Sort observers by ascending order (matching Apple CFRunLoopObserver dispatch order)
		list := make([]*cfRunLoopObserver, 0, len(cfObservers))
		for _, obs := range cfObservers {
			if obs.valid && obs.cb != 0 && (obs.activities&act) != 0 {
				list = append(list, obs)
			}
		}
		for i := 1; i < len(list); i++ {
			for j := i; j > 0 && list[j].order < list[j-1].order; j-- {
				list[j], list[j-1] = list[j-1], list[j]
			}
		}
		for _, obs := range list {
			if obs.valid && obs.cb != 0 {
				_, _ = rt.CPU.Call(obs.cb, 0, act, obs.info)
				if !obs.repeats {
					obs.valid = false
				}
			}
		}
	}
	drainDueCFTimers := func(now time.Time) bool {
		ran := false
		for _, tm := range cfTimerList {
			if tm.valid && tm.armed && tm.cb != 0 && !now.Before(tm.due) {
				tm.armed = false
				_, _ = rt.CPU.Call(tm.cb, tm.ptr, tm.info)
				ran = true
			}
		}
		return ran
	}
	drainSignaledCFSources := func() bool {
		ran := false
		for _, src := range cfSourceList {
			if src.valid && src.signaled && src.perform != 0 {
				src.signaled = false
				_, _ = rt.CPU.Call(src.perform, src.info)
				ran = true
			}
		}
		for len(cfBlocks) > 0 {
			blk := cfBlocks[0]
			cfBlocks = cfBlocks[1:]
			if blk != 0 {
				rt.InvokeBlock(blk)
				ran = true
			}
		}
		return ran
	}
	hasPendingCFWork := func(now time.Time) bool {
		for _, tm := range cfTimerList {
			if tm.valid && tm.armed && tm.cb != 0 && !now.Before(tm.due) {
				return true
			}
		}
		for _, src := range cfSourceList {
			if src.valid && src.signaled && src.perform != 0 {
				return true
			}
		}
		return len(cfBlocks) > 0
	}
	var scheduleCFWake func()
	// WithRunLoopCycle brackets any main-thread guest callback in a true Apple
	// CFRunLoop wake pass (AfterWaiting -> BeforeTimers -> BeforeSources -> work ->
	// BeforeWaiting), preventing frameworks like Rust tao/wry from observing
	// callbacks while their AppState is still in Waiting.
	e.WithRunLoopCycle = func(fn func()) {
		if !cfRunLoopStarted {
			if fn != nil {
				fn()
			}
			return
		}
		if cfCycleDepth > 0 {
			cfCycleDepth++
			defer func() { cfCycleDepth-- }()
			if fn != nil {
				fn()
			}
			return
		}
		cfCycleDepth = 1
		defer func() {
			if cfRunLoopStarted && !cfWaiting {
				cfWaiting = true
				fireCFObservers(0x20)
			}
			cfCycleDepth = 0
		}()
		if cfWaiting {
			cfWaiting = false
			fireCFObservers(0x40)
		}
		fireCFObservers(0x02)
		drainDueCFTimers(time.Now())
		fireCFObservers(0x04)
		if fn != nil {
			fn()
		}
		drainSignaledCFSources()
		for pass := 0; pass < 16 && hasPendingCFWork(time.Now()); pass++ {
			fireCFObservers(0x02)
			drainDueCFTimers(time.Now())
			fireCFObservers(0x04)
			drainSignaledCFSources()
		}
		if hasPendingCFWork(time.Now()) {
			scheduleCFWake()
		}
	}
	rt.OnMainQueueDispatch = e.WithRunLoopCycle
	scheduleCFWake = func() {
		if !cfRunLoopStarted {
			if cfWakePending {
				return
			}
			cfWakePending = true
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
				Fn: func() {
					cfWakePending = false
					drainDueCFTimers(time.Now())
					drainSignaledCFSources()
				},
			})
			return
		}
		if cfWakePending {
			return
		}
		cfWakePending = true
		rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
			Fn: func() {
				cfWakePending = false
				e.WithRunLoopCycle(nil)
			},
		})
	}
	e.PollCFTimers = func(now time.Time) bool {
		for _, tm := range cfTimerList {
			if tm.valid && tm.armed && tm.cb != 0 && !now.Before(tm.due) {
				e.WithRunLoopCycle(nil)
				return true
			}
		}
		return false
	}
	e.RunLoopReady = func() {
		if cfRunLoopStarted {
			return
		}
		cfRunLoopStarted = true
		// Transition from initial active launch pass into Waiting (kCFRunLoopBeforeWaiting = 0x20)
		cfCycleDepth = 1
		cfWaiting = true
		fireCFObservers(0x20)
		cfCycleDepth = 0
	}
	rt.RegisterSymbol("_CFRunLoopObserverCreate", func(rt *objc.Runtime) {
		e.navigationMemory.opaque = true // callback context lives in a Go closure
		// CFRunLoopObserverCreate(alloc=X0, activities=X1, repeats=X2, order=X3, callout=X4, context=X5)
		obsPtr := rt.Mem.Calloc(1, 32)
		var info uint64
		if ctxPtr := rt.CPU.X[5]; ctxPtr != 0 {
			info = rt.Mem.Read64(ctxPtr + 0x08)
		}
		obs := &cfRunLoopObserver{
			activities: rt.CPU.X[1],
			repeats:    rt.CPU.X[2] != 0,
			order:      int64(rt.CPU.X[3]),
			cb:         rt.CPU.X[4],
			info:       info,
			valid:      true,
		}
		cfObserverByPtr[obsPtr] = obs
		rt.CPU.X[0] = obsPtr
	})
	rt.RegisterSymbol("_CFRunLoopAddObserver", func(rt *objc.Runtime) {
		if obs, ok := cfObserverByPtr[rt.CPU.X[1]]; ok {
			for _, existing := range cfObservers {
				if existing == obs {
					return
				}
			}
			cfObservers = append(cfObservers, obs)
		}
	})
	rt.RegisterSymbol("_CFRunLoopObserverInvalidate", func(rt *objc.Runtime) {
		if obs, ok := cfObserverByPtr[rt.CPU.X[0]]; ok {
			obs.valid = false
		}
	})
	rt.RegisterSymbol("_CFRunLoopWakeUp", func(rt *objc.Runtime) {
		if !cfRunLoopStarted || (len(cfObservers) == 0 && !hasPendingCFWork(time.Now())) {
			return
		}
		scheduleCFWake()
	})
	rt.RegisterSymbol("_CFRunLoopSourceCreate", func(rt *objc.Runtime) {
		e.navigationMemory.opaque = true // callback context lives in a Go closure
		// CFRunLoopSourceCreate(allocator=X0, order=X1, context=X2)
		srcPtr := rt.Mem.Calloc(1, 32)
		ctxPtr := rt.CPU.X[2]
		if ctxPtr != 0 {
			info := rt.Mem.Read64(ctxPtr + 0x08)
			perform := rt.Mem.Read64(ctxPtr + 0x48)
			src := &cfRunLoopSource{info: info, perform: perform, valid: true}
			cfSources[srcPtr] = src
			cfSourceList = append(cfSourceList, src)
		}
		rt.CPU.X[0] = srcPtr
	})
	rt.RegisterSymbol("_CFRunLoopSourceSignal", func(rt *objc.Runtime) {
		srcPtr := rt.CPU.X[0]
		if src, ok := cfSources[srcPtr]; ok && src.valid && src.perform != 0 {
			src.signaled = true
			scheduleCFWake()
		}
	})
	rt.RegisterSymbol("_CFRunLoopSourceInvalidate", func(rt *objc.Runtime) {
		if src, ok := cfSources[rt.CPU.X[0]]; ok {
			src.valid = false
			src.signaled = false
		}
	})
	rt.RegisterSymbol("_CFRunLoopPerformBlock", func(rt *objc.Runtime) {
		block := rt.CopyBlock(rt.CPU.X[2])
		if block != 0 {
			cfBlocks = append(cfBlocks, block)
			scheduleCFWake()
		}
	})
	rt.RegisterSymbol("_CFRunLoopTimerCreate", func(rt *objc.Runtime) {
		e.navigationMemory.opaque = true // callback context lives in a Go closure
		ptr := rt.Mem.Calloc(1, 32)
		var info uint64
		if ctx := rt.CPU.X[4]; ctx != 0 {
			info = rt.Mem.Read64(ctx + 0x08)
		}
		tm := &cfRunLoopTimer{ptr: ptr, cb: rt.CPU.X[3], info: info, valid: true}
		cfTimers[ptr] = tm
		cfTimerList = append(cfTimerList, tm)
		rt.CPU.X[0] = ptr
	})
	rt.RegisterSymbol("_CFRunLoopTimerSetNextFireDate", func(rt *objc.Runtime) {
		ptr := rt.CPU.X[0]
		fireDate := math.Float64frombits(rt.CPU.V[0][0])
		now := time.Now()
		nowCFAbs := float64(now.UnixNano())/1e9 - 978307200.0
		if tm, ok := cfTimers[ptr]; ok && tm.valid && tm.cb != 0 {
			deltaSec := fireDate - nowCFAbs
			if deltaSec <= 0.25 {
				tm.armed = true
				tm.due = now
				scheduleCFWake()
			} else if deltaSec < 86400*365 {
				tm.armed = true
				tm.due = now.Add(time.Duration(deltaSec * float64(time.Second)))
			} else {
				// Distant future (e.g. CFAbsoluteTimeGetCurrent() + 1e10) disarms the timer.
				tm.armed = false
			}
		}
	})
	rt.RegisterSymbol("_CFRunLoopTimerInvalidate", func(rt *objc.Runtime) {
		if tm, ok := cfTimers[rt.CPU.X[0]]; ok {
			tm.valid = false
			tm.armed = false
		}
	})
	for _, sym := range []string{
		"_CFRunLoopRemoveObserver",
		"_CFRunLoopAddSource", "_CFRunLoopRemoveSource", "_CFRunLoopStop",
		"_CFRunLoopAddTimer", "_CFRunLoopRemoveTimer",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {})
	}
	rt.RegisterSymbol("_CFRunLoopRunInMode", func(rt *objc.Runtime) { rt.CPU.X[0] = 2 }) // kCFRunLoopRunStopped
	cfCreateBytes := func(rt *objc.Runtime) {
		ptr, n := rt.CPU.X[1], rt.CPU.X[2]
		if ptr == 0 || n == 0 || n > 1<<20 {
			rt.CPU.X[0] = rt.MakeNSString("")
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(string(rt.Mem.ReadBytes(ptr, n)))
	}
	rt.RegisterSymbol("_CFStringCreateWithBytes", cfCreateBytes)
	rt.RegisterSymbol("_CFStringCreateWithBytesNoCopy", cfCreateBytes)
	cfCreateCStr := func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.MakeNSString(rt.Mem.ReadCString(rt.CPU.X[1]))
	}
	rt.RegisterSymbol("_CFStringCreateWithCString", cfCreateCStr)
	rt.RegisterSymbol("_CFStringCreateWithCStringNoCopy", cfCreateCStr)
	rt.RegisterSymbol("_CFStringGetLength", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(len(rt.GoString(rt.CPU.X[0])))
	})
	rt.RegisterSymbol("_CFStringGetCStringPtr", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.AllocCString(rt.GoString(rt.CPU.X[0]))
	})
	rt.RegisterSymbol("_CFStringGetCString", func(rt *objc.Runtime) {
		s := rt.GoString(rt.CPU.X[0])
		buf, maxLen := rt.CPU.X[1], rt.CPU.X[2]
		if buf == 0 || maxLen == 0 || uint64(len(s)+1) > maxLen {
			rt.CPU.X[0] = 0
			return
		}
		_ = rt.Mem.WriteBytes(buf, append([]byte(s), 0))
		rt.CPU.X[0] = 1
	})
	rt.AllocDataSymbol("_kCFTypeDictionaryKeyCallBacks", 64)
	rt.AllocDataSymbol("_kCFTypeDictionaryValueCallBacks", 64)
	rt.AllocDataSymbol("_kCFTypeArrayCallBacks", 64)
	rt.RegisterSymbol("_CFDictionaryCreate", func(rt *objc.Runtime) {
		keysPtr, valsPtr, num := rt.CPU.X[1], rt.CPU.X[2], int(int64(rt.CPU.X[3]))
		m := map[string]uint64{}
		if num > 0 && num < 4096 && keysPtr != 0 && valsPtr != 0 {
			for i := 0; i < num; i++ {
				k := rt.Mem.Read64(keysPtr + uint64(i)*8)
				v := rt.Mem.Read64(valsPtr + uint64(i)*8)
				ks := rt.GoString(k)
				if ks == "" {
					ks = fmt.Sprintf("ptr:0x%x", k)
				}
				m[ks] = v
			}
		}
		rt.CPU.X[0] = e.MakeNSDictionary(m)
	})
	rt.RegisterSymbol("_CFDictionaryCreateMutable", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MakeNSDictionary(map[string]uint64{})
	})
	rt.RegisterSymbol("_CFDictionarySetValue", func(rt *objc.Runtime) {
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			ks := rt.GoString(rt.CPU.X[1])
			if ks == "" {
				ks = fmt.Sprintf("ptr:0x%x", rt.CPU.X[1])
			}
			if d, ok := ho.Data.(*nsDictData); ok && d != nil {
				d.Set(ks, rt.CPU.X[1], rt.CPU.X[2])
			} else if m, ok := ho.Data.(map[string]uint64); ok {
				m[ks] = rt.CPU.X[2]
			}
		}
	})
	rt.RegisterSymbol("_CFDictionaryGetValue", func(rt *objc.Runtime) {
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			ks := rt.GoString(rt.CPU.X[1])
			if ks == "" {
				ks = fmt.Sprintf("ptr:0x%x", rt.CPU.X[1])
			}
			if d, ok := ho.Data.(*nsDictData); ok && d != nil {
				rt.CPU.X[0] = d.Vals[ks]
				return
			}
			if m, ok := ho.Data.(map[string]uint64); ok {
				rt.CPU.X[0] = m[ks]
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_CFDictionaryGetCount", func(rt *objc.Runtime) {
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok && d != nil {
				rt.CPU.X[0] = uint64(len(d.Vals))
				return
			}
			if m, ok := ho.Data.(map[string]uint64); ok {
				rt.CPU.X[0] = uint64(len(m))
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_CFArrayCreate", func(rt *objc.Runtime) {
		valsPtr, num := rt.CPU.X[1], int(int64(rt.CPU.X[2]))
		var items []uint64
		if num > 0 && num < 4096 && valsPtr != 0 {
			for i := 0; i < num; i++ {
				items = append(items, rt.Mem.Read64(valsPtr+uint64(i)*8))
			}
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.RegisterSymbol("_CFArrayGetCount", func(rt *objc.Runtime) {
		if items := e.ReadNSArray(rt.CPU.X[0]); items != nil {
			rt.CPU.X[0] = uint64(len(items))
			return
		}
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			if arr, ok := ho.Data.(*[]uint64); ok {
				rt.CPU.X[0] = uint64(len(*arr))
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_CFArrayGetValueAtIndex", func(rt *objc.Runtime) {
		idx := int(int64(rt.CPU.X[1]))
		if items := e.ReadNSArray(rt.CPU.X[0]); idx >= 0 && idx < len(items) {
			rt.CPU.X[0] = items[idx]
			return
		}
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			if arr, ok := ho.Data.(*[]uint64); ok && idx >= 0 && idx < len(*arr) {
				rt.CPU.X[0] = (*arr)[idx]
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_CFDataCreate", func(rt *objc.Runtime) {
		ptr, n := rt.CPU.X[1], rt.CPU.X[2]
		if ptr == 0 || n == 0 || n > 64<<20 {
			rt.CPU.X[0] = e.MakeNSData(nil)
			return
		}
		rt.CPU.X[0] = e.MakeNSData(rt.Mem.ReadBytes(ptr, n))
	})
	emptyCFDataPtr := rt.Mem.Calloc(1, 8)
	rt.RegisterSymbol("_CFDataGetBytePtr", func(rt *objc.Runtime) {
		dPtr := rt.CPU.X[0]
		if ho := rt.GetHostObj(dPtr); ho != nil {
			if db, ok := ho.Data.(*nsDataBuf); ok && db != nil {
				if len(db.Bytes) == 0 {
					rt.CPU.X[0] = emptyCFDataPtr
					return
				}
				if db.GuestPt == 0 {
					db.GuestPt = rt.Mem.Calloc(1, uint64(len(db.Bytes)))
					_ = rt.Mem.WriteBytes(db.GuestPt, db.Bytes)
				}
				rt.CPU.X[0] = db.GuestPt
				return
			}
			if b, ok := ho.Data.([]byte); ok {
				if len(b) == 0 {
					rt.CPU.X[0] = emptyCFDataPtr
					return
				}
				p := rt.Mem.Calloc(1, uint64(len(b)))
				_ = rt.Mem.WriteBytes(p, b)
				rt.CPU.X[0] = p
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_CFDataGetLength", func(rt *objc.Runtime) {
		dPtr := rt.CPU.X[0]
		if b := e.ReadNSData(dPtr); b != nil {
			rt.CPU.X[0] = uint64(len(b))
			return
		}
		if ho := rt.GetHostObj(dPtr); ho != nil {
			if b, ok := ho.Data.([]byte); ok {
				rt.CPU.X[0] = uint64(len(b))
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_CFStringConvertIANACharSetNameToEncoding", func(rt *objc.Runtime) { rt.CPU.X[0] = 0x08000100 })
	rt.RegisterSymbol("_CFStringConvertEncodingToNSStringEncoding", func(rt *objc.Runtime) { rt.CPU.X[0] = 4 }) // NSUTF8StringEncoding
	rt.RegisterSymbol("_CFStringTransform", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
}

func (e *Env) registerNSString() {
	rt := e.RT

	// Class methods
	rt.AddClassMethod("NSString", "string", func(rt *objc.Runtime, self uint64, sel string) {
		if self == rt.Classes["NSMutableString"].Addr {
			rt.CPU.X[0] = rt.AllocHostObj("NSMutableString", &strings.Builder{})
			return
		}
		rt.CPU.X[0] = rt.MakeNSString("")
	})
	rt.AddClassMethod("NSString", "stringWithUTF8String:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.Mem.ReadCString(rt.CPU.X[2]))
	})
	rt.AddClassMethod("NSString", "stringWithCString:encoding:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.Mem.ReadCString(rt.CPU.X[2]))
	})
	rt.AddClassMethod("NSString", "stringWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(rt.CPU.X[2])
		if self == rt.Classes["NSMutableString"].Addr {
			var sb strings.Builder
			sb.WriteString(s)
			rt.CPU.X[0] = rt.AllocHostObj("NSMutableString", &sb)
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(s)
	})
	rt.AddClassMethod("NSString", "stringWithFormat:", func(rt *objc.Runtime, self uint64, sel string) {
		fmtStr := rt.GoString(rt.CPU.X[2])
		out := rt.FormatObjCString(fmtStr, rt.CPU.SP)
		if self == rt.Classes["NSMutableString"].Addr {
			var sb strings.Builder
			sb.WriteString(out)
			rt.CPU.X[0] = rt.AllocHostObj("NSMutableString", &sb)
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(out)
	})

	// Init methods
	setStr := func(self uint64, s string) uint64 {
		ho := rt.EnsureHostObj(self)
		if ho.Class != nil && ho.Class.Name == "NSMutableString" {
			var sb strings.Builder
			sb.WriteString(s)
			ho.Data = &sb
		} else {
			ho.Data = s
		}
		return self
	}
	e.registerNSStringFiles(setStr)
	rt.AddMethod("NSString", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = setStr(self, "")
	})
	rt.AddMethod("NSString", "initWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = setStr(self, rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSString", "initWithUTF8String:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = setStr(self, rt.Mem.ReadCString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSString", "initWithCString:encoding:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = setStr(self, rt.Mem.ReadCString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSString", "initWithData:encoding:", func(rt *objc.Runtime, self uint64, sel string) {
		b := e.ReadNSData(rt.CPU.X[2])
		rt.CPU.X[0] = setStr(self, string(b))
	})
	rt.AddMethod("NSString", "initWithBytes:length:encoding:", func(rt *objc.Runtime, self uint64, sel string) {
		b := rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3])
		rt.CPU.X[0] = setStr(self, string(b))
	})
	rt.AddMethod("NSString", "initWithFormat:", func(rt *objc.Runtime, self uint64, sel string) {
		out := rt.FormatObjCString(rt.GoString(rt.CPU.X[2]), rt.CPU.SP)
		rt.CPU.X[0] = setStr(self, out)
	})

	// Crucial! ViewController.m:146 calls [sels[i] stringValue] on NSString!
	rt.AddMethod("NSString", "stringValue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSString", "description", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSString", "copy", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.GoString(self))
	})
	rt.AddMethod("NSString", "copyWithZone:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.GoString(self))
	})
	rt.AddMethod("NSString", "mutableCopy", func(rt *objc.Runtime, self uint64, sel string) {
		var sb strings.Builder
		sb.WriteString(rt.GoString(self))
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableString", &sb)
	})
	rt.AddMethod("NSString", "mutableCopyWithZone:", func(rt *objc.Runtime, self uint64, sel string) {
		var sb strings.Builder
		sb.WriteString(rt.GoString(self))
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableString", &sb)
	})

	// UTF8 / Length / Indexing
	rt.AddMethod("NSString", "UTF8String", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.Mem.AllocCString(rt.GoString(self))
	})
	rt.AddMethod("NSString", "fileSystemRepresentation", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.Mem.AllocCString(rt.GoString(self))
	})
	rt.AddMethod("NSString", "cStringUsingEncoding:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.Mem.AllocCString(rt.GoString(self))
	})
	rt.AddMethod("NSString", "length", func(rt *objc.Runtime, self uint64, sel string) {
		// UTF-16 code unit count (matching Foundation NSString.length!)
		s := rt.GoString(self)
		n := 0
		for _, r := range s {
			if r > 0xffff {
				n += 2
			} else {
				n++
			}
		}
		rt.CPU.X[0] = uint64(n)
	})
	rt.AddMethod("NSString", "lengthOfBytesUsingEncoding:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "characterAtIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		runes := []rune(rt.GoString(self))
		idx := int(rt.CPU.X[2])
		if idx >= 0 && idx < len(runes) {
			rt.CPU.X[0] = uint64(runes[idx])
		} else {
			rt.CPU.X[0] = 0
		}
	})

	// Comparison & Search
	rt.AddMethod("NSString", "isEqualToString:", func(rt *objc.Runtime, self uint64, sel string) {
		if rt.CPU.X[2] != 0 && rt.GoString(self) == rt.GoString(rt.CPU.X[2]) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSString", "isEqual:", func(rt *objc.Runtime, self uint64, sel string) {
		other := rt.CPU.X[2]
		if other == self {
			rt.CPU.X[0] = 1
			return
		}
		if other != 0 && rt.IsKindOfClass(other, rt.NSStringClass) && rt.GoString(self) == rt.GoString(other) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSString", "hash", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(self)
		var h uint64 = 1469598103934665603
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		rt.CPU.X[0] = h
	})
	rt.AddMethod("NSString", "compare:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(int64(strings.Compare(rt.GoString(self), rt.GoString(rt.CPU.X[2]))))
	})
	rt.AddMethod("NSString", "caseInsensitiveCompare:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(int64(strings.Compare(strings.ToLower(rt.GoString(self)), strings.ToLower(rt.GoString(rt.CPU.X[2])))))
	})
	rt.AddMethod("NSString", "compare:options:", func(rt *objc.Runtime, self uint64, sel string) {
		a, b := rt.GoString(self), rt.GoString(rt.CPU.X[2])
		if (rt.CPU.X[3] & 1) != 0 { // NSCaseInsensitiveSearch
			a, b = strings.ToLower(a), strings.ToLower(b)
		}
		rt.CPU.X[0] = uint64(int64(strings.Compare(a, b)))
	})
	rt.AddMethod("NSString", "hasPrefix:", func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GoString(rt.CPU.X[2])
		if p != "" && strings.HasPrefix(rt.GoString(self), p) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSString", "hasSuffix:", func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GoString(rt.CPU.X[2])
		if p != "" && strings.HasSuffix(rt.GoString(self), p) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSString", "containsString:", func(rt *objc.Runtime, self uint64, sel string) {
		sub := rt.GoString(rt.CPU.X[2])
		if sub != "" && strings.Contains(rt.GoString(self), sub) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rangeOfStr := func(rt *objc.Runtime, self uint64, sub string, opts uint64) {
		s := rt.GoString(self)
		if sub == "" {
			rt.CPU.X[0] = NSNotFound
			rt.CPU.X[1] = 0
			return
		}
		sCmp, subCmp := s, sub
		if (opts & 1) != 0 { // NSCaseInsensitiveSearch
			sCmp, subCmp = strings.ToLower(s), strings.ToLower(sub)
		}
		var idx int
		if (opts & 4) != 0 { // NSBackwardsSearch
			idx = strings.LastIndex(sCmp, subCmp)
		} else {
			idx = strings.Index(sCmp, subCmp)
		}
		if idx < 0 {
			rt.CPU.X[0] = NSNotFound
			rt.CPU.X[1] = 0
			return
		}
		// Convert byte index to rune/UTF-16 index
		runeIdx := len([]rune(sCmp[:idx]))
		runeLen := len([]rune(subCmp))
		rt.CPU.X[0] = uint64(runeIdx)
		rt.CPU.X[1] = uint64(runeLen)
	}
	rt.AddMethod("NSString", "rangeOfString:", func(rt *objc.Runtime, self uint64, sel string) {
		rangeOfStr(rt, self, rt.GoString(rt.CPU.X[2]), 0)
	})
	rt.AddMethod("NSString", "rangeOfString:options:", func(rt *objc.Runtime, self uint64, sel string) {
		rangeOfStr(rt, self, rt.GoString(rt.CPU.X[2]), rt.CPU.X[3])
	})
	rt.AddMethod("NSString", "rangeOfString:options:range:", func(rt *objc.Runtime, self uint64, sel string) {
		rangeOfStr(rt, self, rt.GoString(rt.CPU.X[2]), rt.CPU.X[3])
	})
	rt.AddMethod("NSString", "rangeOfComposedCharacterSequencesForRange:", func(rt *objc.Runtime, self uint64, sel string) {
		runes := []rune(rt.GoString(self))
		loc := int(rt.CPU.X[2])
		length := int(rt.CPU.X[3])
		if loc < 0 {
			loc = 0
		}
		if loc > len(runes) {
			loc = len(runes)
		}
		if length < 0 {
			length = 0
		}
		if loc+length > len(runes) {
			length = len(runes) - loc
		}
		rt.CPU.X[0] = uint64(loc)
		rt.CPU.X[1] = uint64(length)
	})

	// Substring & Transforms
	rt.AddMethod("NSString", "substringFromIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		runes := []rune(rt.GoString(self))
		idx := int(rt.CPU.X[2])
		if idx < 0 {
			idx = 0
		}
		if idx >= len(runes) {
			rt.CPU.X[0] = rt.MakeNSString("")
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(string(runes[idx:]))
	})
	rt.AddMethod("NSString", "substringToIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		runes := []rune(rt.GoString(self))
		idx := int(rt.CPU.X[2])
		if idx < 0 {
			idx = 0
		}
		if idx > len(runes) {
			idx = len(runes)
		}
		rt.CPU.X[0] = rt.MakeNSString(string(runes[:idx]))
	})
	rt.AddMethod("NSString", "substringWithRange:", func(rt *objc.Runtime, self uint64, sel string) {
		runes := []rune(rt.GoString(self))
		loc, length := int(rt.CPU.X[2]), int(rt.CPU.X[3])
		if loc < 0 || loc >= len(runes) || length <= 0 {
			rt.CPU.X[0] = rt.MakeNSString("")
			return
		}
		end := loc + length
		if end > len(runes) {
			end = len(runes)
		}
		rt.CPU.X[0] = rt.MakeNSString(string(runes[loc:end]))
	})
	rt.AddMethod("NSString", "lowercaseString", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(strings.ToLower(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "uppercaseString", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(strings.ToUpper(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "stringByAppendingString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.GoString(self) + rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSString", "stringByAppendingFormat:", func(rt *objc.Runtime, self uint64, sel string) {
		add := rt.FormatObjCString(rt.GoString(rt.CPU.X[2]), rt.CPU.SP)
		rt.CPU.X[0] = rt.MakeNSString(rt.GoString(self) + add)
	})
	rt.AddMethod("NSString", "stringByAppendingPathComponent:", func(rt *objc.Runtime, self uint64, sel string) {
		a, b := rt.GoString(self), rt.GoString(rt.CPU.X[2])
		if a == "" {
			rt.CPU.X[0] = rt.MakeNSString(b)
		} else if b == "" {
			rt.CPU.X[0] = rt.MakeNSString(a)
		} else {
			rt.CPU.X[0] = rt.MakeNSString(strings.TrimRight(a, "/") + "/" + strings.TrimLeft(b, "/"))
		}
	})
	rt.AddMethod("NSString", "stringByAppendingPathExtension:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.GoString(self) + "." + rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSString", "stringByDeletingLastPathComponent", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(path.Dir(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "stringByDeletingPathExtension", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(self)
		ext := path.Ext(s)
		rt.CPU.X[0] = rt.MakeNSString(strings.TrimSuffix(s, ext))
	})
	rt.AddMethod("NSString", "lastPathComponent", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(path.Base(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "pathExtension", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(strings.TrimPrefix(path.Ext(rt.GoString(self)), "."))
	})
	rt.AddMethod("NSString", "stringByStandardizingPath", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(path.Clean(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "stringByReplacingOccurrencesOfString:withString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(strings.ReplaceAll(rt.GoString(self), rt.GoString(rt.CPU.X[2]), rt.GoString(rt.CPU.X[3])))
	})
	rt.AddMethod("NSString", "stringByReplacingOccurrencesOfString:withString:options:range:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(self)
		target := rt.GoString(rt.CPU.X[2])
		repl := rt.GoString(rt.CPU.X[3])
		opts := rt.CPU.X[4]
		if (opts & 1024) != 0 { // NSRegularExpressionSearch
			if re, err := regexp.Compile(target); err == nil {
				rt.CPU.X[0] = rt.MakeNSString(re.ReplaceAllString(s, repl))
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString(strings.ReplaceAll(s, target, repl))
	})
	rt.AddMethod("NSString", "stringByTrimmingCharactersInSet:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(self)
		cs := ""
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if str, ok := ho.Data.(string); ok {
				cs = str
			}
		}
		if cs == "" || cs == "whitespaceAndNewline" || cs == "whitespace" {
			rt.CPU.X[0] = rt.MakeNSString(strings.TrimSpace(s))
		} else {
			rt.CPU.X[0] = rt.MakeNSString(strings.Trim(s, cs))
		}
	})
	rt.AddMethod("NSString", "stringByAddingPercentEncodingWithAllowedCharacters:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(self)
		rt.CPU.X[0] = rt.MakeNSString(url.QueryEscape(s))
	})
	rt.AddMethod("NSString", "stringByAddingPercentEscapesUsingEncoding:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(self)
		rt.CPU.X[0] = rt.MakeNSString(strings.ReplaceAll(s, " ", "%20"))
	})
	rt.AddMethod("NSString", "stringByRemovingPercentEncoding", func(rt *objc.Runtime, self uint64, sel string) {
		u, err := url.QueryUnescape(rt.GoString(self))
		if err != nil {
			u = rt.GoString(self)
		}
		rt.CPU.X[0] = rt.MakeNSString(u)
	})
	rt.AddMethod("NSString", "componentsSeparatedByString:", func(rt *objc.Runtime, self uint64, sel string) {
		parts := strings.Split(rt.GoString(self), rt.GoString(rt.CPU.X[2]))
		items := make([]uint64, len(parts))
		for i, p := range parts {
			items[i] = rt.MakeNSString(p)
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSString", "componentsSeparatedByCharactersInSet:", func(rt *objc.Runtime, self uint64, sel string) {
		parts := strings.FieldsFunc(rt.GoString(self), unicode.IsSpace)
		items := make([]uint64, len(parts))
		for i, p := range parts {
			items[i] = rt.MakeNSString(p)
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSString", "dataUsingEncoding:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSData([]byte(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "dataUsingEncoding:allowLossyConversion:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSData([]byte(rt.GoString(self)))
	})

	// Numeric conversions
	parseFloatPrefix := func(s string) float64 {
		s = strings.TrimSpace(s)
		i := 0
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		seenDot := false
		for i < len(s) {
			if s[i] >= '0' && s[i] <= '9' {
				i++
			} else if s[i] == '.' && !seenDot {
				seenDot = true
				i++
			} else {
				break
			}
		}
		f, _ := strconv.ParseFloat(s[:i], 64)
		return f
	}
	rt.AddMethod("NSString", "intValue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(int64(int32(parseFloatPrefix(rt.GoString(self)))))
	})
	rt.AddMethod("NSString", "integerValue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(int64(parseFloatPrefix(rt.GoString(self))))
	})
	rt.AddMethod("NSString", "longLongValue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(int64(parseFloatPrefix(rt.GoString(self))))
	})
	rt.AddMethod("NSString", "doubleValue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, parseFloatPrefix(rt.GoString(self)))
	})
	rt.AddMethod("NSString", "floatValue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetS(0, float32(parseFloatPrefix(rt.GoString(self))))
	})
	rt.AddMethod("NSString", "boolValue", func(rt *objc.Runtime, self uint64, sel string) {
		s := strings.TrimSpace(rt.GoString(self))
		if len(s) > 0 && strings.ContainsRune("YyTt123456789", rune(s[0])) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})

	// NSMutableString
	getSB := func(self uint64) *strings.Builder {
		ho := rt.EnsureHostObj(self)
		if sb, ok := ho.Data.(*strings.Builder); ok {
			return sb
		}
		sb := &strings.Builder{}
		if s, ok := ho.Data.(string); ok {
			sb.WriteString(s)
		}
		ho.Data = sb
		return sb
	}
	rt.AddClassMethod("NSMutableString", "stringWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableString", &strings.Builder{})
	})
	rt.AddMethod("NSMutableString", "initWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &strings.Builder{}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSMutableString", "appendString:", func(rt *objc.Runtime, self uint64, sel string) {
		getSB(self).WriteString(rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSMutableString", "appendFormat:", func(rt *objc.Runtime, self uint64, sel string) {
		getSB(self).WriteString(rt.FormatObjCString(rt.GoString(rt.CPU.X[2]), rt.CPU.SP))
	})
	rt.AddMethod("NSMutableString", "setString:", func(rt *objc.Runtime, self uint64, sel string) {
		sb := getSB(self)
		sb.Reset()
		sb.WriteString(rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSMutableString", "replaceOccurrencesOfString:withString:options:range:", func(rt *objc.Runtime, self uint64, sel string) {
		sb := getSB(self)
		cur := sb.String()
		rep := strings.ReplaceAll(cur, rt.GoString(rt.CPU.X[2]), rt.GoString(rt.CPU.X[3]))
		sb.Reset()
		sb.WriteString(rep)
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSMutableString", "deleteCharactersInRange:", func(rt *objc.Runtime, self uint64, sel string) {
		sb := getSB(self)
		runes := []rune(sb.String())
		loc, length := int(rt.CPU.X[2]), int(rt.CPU.X[3])
		if loc >= 0 && loc < len(runes) {
			end := loc + length
			if end > len(runes) {
				end = len(runes)
			}
			sb.Reset()
			sb.WriteString(string(runes[:loc]) + string(runes[end:]))
		}
	})
}

func (e *Env) registerNSNumberAndValue() {
	rt := e.RT
	rt.AddClassMethod("NSNull", "null", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.NSNullPtr
	})
	rt.AddClassMethod("NSNumber", "numberWithBool:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSNumberBool(rt.CPU.X[2] != 0)
	})
	rt.AddClassMethod("NSNumber", "numberWithInt:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSNumberInt(int64(int32(rt.CPU.X[2])))
	})
	rt.AddClassMethod("NSNumber", "numberWithShort:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSNumberInt(int64(int16(rt.CPU.X[2])))
	})
	rt.AddClassMethod("NSNumber", "numberWithChar:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSNumberInt(int64(int8(rt.CPU.X[2])))
	})
	for _, m := range []string{
		"numberWithInteger:", "numberWithLong:", "numberWithLongLong:",
		"numberWithUnsignedInt:", "numberWithUnsignedInteger:", "numberWithUnsignedLong:", "numberWithUnsignedLongLong:",
	} {
		rt.AddClassMethod("NSNumber", m, func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = e.MakeNSNumberInt(int64(rt.CPU.X[2]))
		})
	}
	rt.AddClassMethod("NSNumber", "numberWithDouble:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSNumberFloat(rt.CPU.GetD(0))
	})
	rt.AddClassMethod("NSNumber", "numberWithFloat:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSNumberFloat(float64(rt.CPU.GetS(0)))
	})
	rt.AddMethod("NSNumber", "initWithInt:", func(rt *objc.Runtime, self uint64, sel string) {
		v := int64(int32(rt.CPU.X[2]))
		rt.EnsureHostObj(self).Data = &nsNumberVal{IntVal: v, FltVal: float64(v)}
		rt.CPU.X[0] = self
	})
	for _, im := range []string{"initWithInteger:", "initWithLong:", "initWithLongLong:", "initWithUnsignedInt:", "initWithUnsignedInteger:", "initWithUnsignedLong:", "initWithUnsignedLongLong:", "initWithChar:", "initWithShort:"} {
		rt.AddMethod("NSNumber", im, func(rt *objc.Runtime, self uint64, sel string) {
			v := int64(rt.CPU.X[2])
			rt.EnsureHostObj(self).Data = &nsNumberVal{IntVal: v, FltVal: float64(v)}
			rt.CPU.X[0] = self
		})
	}
	rt.AddMethod("NSNumber", "initWithBool:", func(rt *objc.Runtime, self uint64, sel string) {
		v := int64(0)
		if rt.CPU.X[2] != 0 {
			v = 1
		}
		rt.EnsureHostObj(self).Data = &nsNumberVal{IsBool: true, IntVal: v, FltVal: float64(v)}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSNumber", "initWithDouble:", func(rt *objc.Runtime, self uint64, sel string) {
		f := rt.CPU.GetD(0)
		rt.EnsureHostObj(self).Data = &nsNumberVal{IsFloat: true, IntVal: int64(f), FltVal: f}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSNumber", "initWithFloat:", func(rt *objc.Runtime, self uint64, sel string) {
		f := float64(rt.CPU.GetS(0))
		rt.EnsureHostObj(self).Data = &nsNumberVal{IsFloat: true, IntVal: int64(f), FltVal: f}
		rt.CPU.X[0] = self
	})

	rt.AddMethod("NSNumber", "boolValue", func(rt *objc.Runtime, self uint64, sel string) {
		nv, _ := e.ReadNSNumber(self)
		if nv.IntVal != 0 || nv.FltVal != 0 {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	for _, m := range []string{
		"intValue", "integerValue", "longValue", "longLongValue",
		"unsignedIntValue", "unsignedIntegerValue", "unsignedLongValue", "unsignedLongLongValue",
		"charValue", "shortValue",
	} {
		rt.AddMethod("NSNumber", m, func(rt *objc.Runtime, self uint64, sel string) {
			nv, _ := e.ReadNSNumber(self)
			rt.CPU.X[0] = uint64(nv.IntVal)
		})
	}
	rt.AddMethod("NSNumber", "doubleValue", func(rt *objc.Runtime, self uint64, sel string) {
		nv, _ := e.ReadNSNumber(self)
		rt.CPU.SetD(0, nv.FltVal)
	})
	rt.AddMethod("NSNumber", "floatValue", func(rt *objc.Runtime, self uint64, sel string) {
		nv, _ := e.ReadNSNumber(self)
		rt.CPU.SetS(0, float32(nv.FltVal))
	})
	rt.AddMethod("NSNumber", "stringValue", func(rt *objc.Runtime, self uint64, sel string) {
		nv, _ := e.ReadNSNumber(self)
		if nv.IsFloat {
			rt.CPU.X[0] = rt.MakeNSString(strconv.FormatFloat(nv.FltVal, 'g', -1, 64))
		} else {
			rt.CPU.X[0] = rt.MakeNSString(strconv.FormatInt(nv.IntVal, 10))
		}
	})
	rt.AddMethod("NSNumber", "description", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(self, "stringValue")
	})
	rt.AddMethod("NSNumber", "isEqualToNumber:", func(rt *objc.Runtime, self uint64, sel string) {
		a, okA := e.ReadNSNumber(self)
		b, okB := e.ReadNSNumber(rt.CPU.X[2])
		if okA && okB && a.FltVal == b.FltVal {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSNumber", "isEqual:", func(rt *objc.Runtime, self uint64, sel string) {
		if self == rt.CPU.X[2] {
			rt.CPU.X[0] = 1
			return
		}
		a, okA := e.ReadNSNumber(self)
		b, okB := e.ReadNSNumber(rt.CPU.X[2])
		if okA && okB && a.FltVal == b.FltVal {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSNumber", "compare:", func(rt *objc.Runtime, self uint64, sel string) {
		a, _ := e.ReadNSNumber(self)
		b, _ := e.ReadNSNumber(rt.CPU.X[2])
		if a.FltVal < b.FltVal {
			rt.CPU.X[0] = ^uint64(0)
		} else if a.FltVal > b.FltVal {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSNumber", "objCType", func(rt *objc.Runtime, self uint64, sel string) {
		nv, _ := e.ReadNSNumber(self)
		if nv.IsFloat {
			rt.CPU.X[0] = rt.Mem.AllocCString("d")
		} else {
			rt.CPU.X[0] = rt.Mem.AllocCString("q")
		}
	})

	// NSValue
	rt.AddClassMethod("NSValue", "valueWithCGRect:", func(rt *objc.Runtime, self uint64, sel string) {
		x, y, w, h := rt.ReadRectRegs()
		rt.CPU.X[0] = rt.AllocHostObj("NSValue", &nsValueBox{Kind: "rect", F: [4]float64{x, y, w, h}})
	})
	rt.AddClassMethod("NSValue", "valueWithCGSize:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSValue", &nsValueBox{Kind: "size", F: [4]float64{rt.CPU.GetD(0), rt.CPU.GetD(1)}})
	})
	rt.AddClassMethod("NSValue", "valueWithCGPoint:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSValue", &nsValueBox{Kind: "point", F: [4]float64{rt.CPU.GetD(0), rt.CPU.GetD(1)}})
	})
	rt.AddClassMethod("NSValue", "valueWithRange:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSValue", &nsValueBox{Kind: "range", U: [2]uint64{rt.CPU.X[2], rt.CPU.X[3]}})
	})
	rt.AddClassMethod("NSValue", "valueWithPointer:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSValue", &nsValueBox{Kind: "ptr", U: [2]uint64{rt.CPU.X[2]}})
	})
	rt.AddClassMethod("NSValue", "valueWithNonretainedObject:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSValue", &nsValueBox{Kind: "ptr", U: [2]uint64{rt.CPU.X[2]}})
	})
	rt.AddMethod("NSValue", "nonretainedObjectValue", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(*nsValueBox); ok {
				rt.CPU.X[0] = b.U[0]
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSValue", "CGRectValue", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(*nsValueBox); ok {
				rt.WriteRectRegs(b.F[0], b.F[1], b.F[2], b.F[3])
				return
			}
		}
		rt.WriteRectRegs(0, 0, 0, 0)
	})
	rt.AddMethod("NSValue", "CGSizeValue", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(*nsValueBox); ok {
				rt.CPU.SetD(0, b.F[0])
				rt.CPU.SetD(1, b.F[1])
				return
			}
		}
		rt.CPU.SetD(0, 0)
		rt.CPU.SetD(1, 0)
	})
	rt.AddMethod("NSValue", "CGPointValue", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(*nsValueBox); ok {
				rt.CPU.SetD(0, b.F[0])
				rt.CPU.SetD(1, b.F[1])
				return
			}
		}
		rt.CPU.SetD(0, 0)
		rt.CPU.SetD(1, 0)
	})
	rt.AddMethod("NSValue", "rangeValue", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(*nsValueBox); ok {
				rt.CPU.X[0] = b.U[0]
				rt.CPU.X[1] = b.U[1]
				return
			}
		}
		rt.CPU.X[0], rt.CPU.X[1] = 0, 0
	})
	rt.AddMethod("NSValue", "pointerValue", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if b, ok := ho.Data.(*nsValueBox); ok {
				rt.CPU.X[0] = b.U[0]
				return
			}
		}
		rt.CPU.X[0] = 0
	})
}

func (e *Env) registerCollections() {
	rt := e.RT

	// Fast enumeration helper (NSFastEnumerationState: +0 state, +8 itemsPtr, +16 mutationsPtr)
	var mutGuardAddr = rt.AllocDataSymbol("__ns_fast_enum_mut", 8)
	fastEnum := func(rt *objc.Runtime, items []uint64) {
		statePtr, bufPtr, bufLen := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		state := rt.Mem.Read64(statePtr)
		if state >= uint64(len(items)) {
			rt.CPU.X[0] = 0
			return
		}
		cnt := uint64(len(items)) - state
		if cnt > bufLen {
			cnt = bufLen
		}
		for i := uint64(0); i < cnt; i++ {
			rt.Mem.Write64(bufPtr+i*8, items[state+i])
		}
		rt.Mem.Write64(statePtr+0, state+cnt)
		rt.Mem.Write64(statePtr+8, bufPtr)
		rt.Mem.Write64(statePtr+16, mutGuardAddr)
		rt.CPU.X[0] = cnt
	}

	// NSArray & NSMutableArray
	isMutArr := func(clsAddr uint64) bool {
		return clsAddr == rt.Classes["NSMutableArray"].Addr
	}
	makeArrFor := func(clsAddr uint64, items []uint64) uint64 {
		if isMutArr(clsAddr) {
			return e.MakeNSMutableArray(items)
		}
		return e.MakeNSArray(items)
	}
	rt.AddClassMethod("NSArray", "array", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeArrFor(self, nil)
	})
	rt.AddClassMethod("NSArray", "arrayWithObject:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeArrFor(self, []uint64{rt.CPU.X[2]})
	})
	rt.AddClassMethod("NSArray", "arrayWithObjects:count:", func(rt *objc.Runtime, self uint64, sel string) {
		arrPtr, cnt := rt.CPU.X[2], rt.CPU.X[3]
		items := make([]uint64, cnt)
		for i := uint64(0); i < cnt; i++ {
			items[i] = rt.Mem.Read64(arrPtr + i*8)
		}
		rt.CPU.X[0] = makeArrFor(self, items)
	})
	rt.AddClassMethod("NSArray", "arrayWithObjects:", func(rt *objc.Runtime, self uint64, sel string) {
		var items []uint64
		if first := rt.CPU.X[2]; first != 0 {
			items = append(items, first)
			for slot := uint64(0); slot < 128; slot++ {
				v := rt.Mem.Read64(rt.CPU.SP + slot*8)
				if v == 0 {
					break
				}
				items = append(items, v)
			}
		}
		rt.CPU.X[0] = makeArrFor(self, items)
	})
	rt.AddClassMethod("NSArray", "arrayWithArray:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeArrFor(self, e.ReadNSArray(rt.CPU.X[2]))
	})
	rt.AddClassMethod("NSMutableArray", "arrayWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSMutableArray(nil)
	})

	rt.AddMethod("NSArray", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsArrayData{}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSArray", "initWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsArrayData{}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSArray", "initWithArray:", func(rt *objc.Runtime, self uint64, sel string) {
		items := e.ReadNSArray(rt.CPU.X[2])
		cp := make([]uint64, len(items))
		copy(cp, items)
		rt.EnsureHostObj(self).Data = &nsArrayData{Items: cp}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSArray", "initWithObjects:count:", func(rt *objc.Runtime, self uint64, sel string) {
		arrPtr, cnt := rt.CPU.X[2], rt.CPU.X[3]
		items := make([]uint64, cnt)
		for i := uint64(0); i < cnt; i++ {
			items[i] = rt.Mem.Read64(arrPtr + i*8)
		}
		rt.EnsureHostObj(self).Data = &nsArrayData{Items: items}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSArray", "count", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(e.ReadNSArray(self)))
	})
	getIdx := func(rt *objc.Runtime, self uint64, sel string) {
		items := e.ReadNSArray(self)
		idx := int(rt.CPU.X[2])
		if idx >= 0 && idx < len(items) {
			rt.CPU.X[0] = items[idx]
		} else {
			rt.CPU.X[0] = 0
		}
	}
	rt.AddMethod("NSArray", "objectAtIndex:", getIdx)
	rt.AddMethod("NSArray", "objectAtIndexedSubscript:", getIdx)
	rt.AddMethod("NSArray", "firstObject", func(rt *objc.Runtime, self uint64, sel string) {
		items := e.ReadNSArray(self)
		if len(items) > 0 {
			rt.CPU.X[0] = items[0]
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSArray", "lastObject", func(rt *objc.Runtime, self uint64, sel string) {
		items := e.ReadNSArray(self)
		if len(items) > 0 {
			rt.CPU.X[0] = items[len(items)-1]
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSArray", "isEqualToArray:", func(rt *objc.Runtime, self uint64, sel string) {
		other := rt.CPU.X[2]
		if self == other {
			rt.CPU.X[0] = 1
			return
		}
		if other == 0 {
			rt.CPU.X[0] = 0
			return
		}
		a := e.ReadNSArray(self)
		b := e.ReadNSArray(other)
		if len(a) != len(b) {
			rt.CPU.X[0] = 0
			return
		}
		for i := range a {
			if a[i] != b[i] && rt.CallObjC(a[i], "isEqual:", b[i]) == 0 {
				rt.CPU.X[0] = 0
				return
			}
		}
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSArray", "containsObject:", func(rt *objc.Runtime, self uint64, sel string) {
		target := rt.CPU.X[2]
		for _, it := range e.ReadNSArray(self) {
			if it == target || rt.CallObjC(it, "isEqual:", target) != 0 {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSArray", "indexOfObject:", func(rt *objc.Runtime, self uint64, sel string) {
		target := rt.CPU.X[2]
		for i, it := range e.ReadNSArray(self) {
			if it == target || rt.CallObjC(it, "isEqual:", target) != 0 {
				rt.CPU.X[0] = uint64(i)
				return
			}
		}
		rt.CPU.X[0] = NSNotFound
	})
	rt.AddMethod("NSArray", "componentsJoinedByString:", func(rt *objc.Runtime, self uint64, sel string) {
		sep := rt.GoString(rt.CPU.X[2])
		items := e.ReadNSArray(self)
		parts := make([]string, len(items))
		for i, it := range items {
			parts[i] = rt.GoString(rt.CallObjC(it, "description"))
		}
		rt.CPU.X[0] = rt.MakeNSString(strings.Join(parts, sep))
	})
	rt.AddMethod("NSArray", "countByEnumeratingWithState:objects:count:", func(rt *objc.Runtime, self uint64, sel string) {
		fastEnum(rt, e.ReadNSArray(self))
	})
	rt.AddMethod("NSArray", "enumerateObjectsUsingBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		block := rt.CPU.X[2]
		stopPtr := rt.Mem.Calloc(1, 8)
		for i, it := range e.ReadNSArray(self) {
			rt.InvokeBlock(block, it, uint64(i), stopPtr)
			if rt.Mem.Read8(stopPtr) != 0 {
				break
			}
		}
	})
	rt.AddMethod("NSArray", "arrayByAddingObject:", func(rt *objc.Runtime, self uint64, sel string) {
		items := append(append([]uint64(nil), e.ReadNSArray(self)...), rt.CPU.X[2])
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSArray", "copy", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.ReadNSArray(self))
	})
	rt.AddMethod("NSArray", "copyWithZone:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.ReadNSArray(self))
	})
	rt.AddMethod("NSArray", "mutableCopy", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSMutableArray(e.ReadNSArray(self))
	})
	rt.AddMethod("NSArray", "mutableCopyWithZone:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSMutableArray(e.ReadNSArray(self))
	})
	rt.AddMethod("NSArray", "valueForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		keyPtr := rt.CPU.X[2]
		key := rt.GoString(keyPtr)
		items := e.ReadNSArray(self)
		if key == "@count" {
			rt.CPU.X[0] = e.MakeNSNumberInt(int64(len(items)))
			return
		}
		out := make([]uint64, len(items))
		for i, it := range items {
			v := rt.CallObjC(it, "valueForKey:", keyPtr)
			if v == 0 {
				v = rt.NSNullPtr
			}
			out[i] = v
		}
		rt.CPU.X[0] = e.MakeNSArray(out)
	})

	getMutArr := func(self uint64) *nsArrayData {
		ho := rt.EnsureHostObj(self)
		if ad, ok := ho.Data.(*nsArrayData); ok {
			return ad
		}
		ad := &nsArrayData{}
		ho.Data = ad
		return ad
	}
	rt.AddMethod("NSMutableArray", "addObject:", func(rt *objc.Runtime, self uint64, sel string) {
		if rt.CPU.X[2] != 0 {
			ad := getMutArr(self)
			ad.Items = append(ad.Items, rt.CPU.X[2])
		}
	})
	rt.AddMethod("NSMutableArray", "addObjectsFromArray:", func(rt *objc.Runtime, self uint64, sel string) {
		ad := getMutArr(self)
		ad.Items = append(ad.Items, e.ReadNSArray(rt.CPU.X[2])...)
	})
	rt.AddMethod("NSMutableArray", "insertObject:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		obj, idx := rt.CPU.X[2], int(rt.CPU.X[3])
		ad := getMutArr(self)
		if idx < 0 {
			idx = 0
		}
		if idx >= len(ad.Items) {
			ad.Items = append(ad.Items, obj)
		} else {
			ad.Items = append(ad.Items[:idx], append([]uint64{obj}, ad.Items[idx:]...)...)
		}
	})
	rt.AddMethod("NSMutableArray", "replaceObjectAtIndex:withObject:", func(rt *objc.Runtime, self uint64, sel string) {
		idx, obj := int(rt.CPU.X[2]), rt.CPU.X[3]
		ad := getMutArr(self)
		if idx >= 0 && idx < len(ad.Items) {
			ad.Items[idx] = obj
		}
	})
	rt.AddMethod("NSMutableArray", "setObject:atIndexedSubscript:", func(rt *objc.Runtime, self uint64, sel string) {
		obj, idx := rt.CPU.X[2], int(rt.CPU.X[3])
		ad := getMutArr(self)
		if idx >= 0 && idx < len(ad.Items) {
			ad.Items[idx] = obj
		} else if idx == len(ad.Items) {
			ad.Items = append(ad.Items, obj)
		}
	})
	rt.AddMethod("NSMutableArray", "removeObject:", func(rt *objc.Runtime, self uint64, sel string) {
		target := rt.CPU.X[2]
		ad := getMutArr(self)
		out := ad.Items[:0]
		for _, it := range ad.Items {
			if it != target && rt.CallObjC(it, "isEqual:", target) == 0 {
				out = append(out, it)
			}
		}
		ad.Items = out
	})
	rt.AddMethod("NSMutableArray", "removeObjectIdenticalTo:", func(rt *objc.Runtime, self uint64, sel string) {
		target := rt.CPU.X[2]
		ad := getMutArr(self)
		out := ad.Items[:0]
		for _, it := range ad.Items {
			if it != target {
				out = append(out, it)
			}
		}
		ad.Items = out
	})
	rt.AddMethod("NSMutableArray", "removeObjectAtIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		idx := int(rt.CPU.X[2])
		ad := getMutArr(self)
		if idx >= 0 && idx < len(ad.Items) {
			ad.Items = append(ad.Items[:idx], ad.Items[idx+1:]...)
		}
	})
	rt.AddMethod("NSMutableArray", "removeLastObject", func(rt *objc.Runtime, self uint64, sel string) {
		ad := getMutArr(self)
		if len(ad.Items) > 0 {
			ad.Items = ad.Items[:len(ad.Items)-1]
		}
	})
	rt.AddMethod("NSMutableArray", "removeAllObjects", func(rt *objc.Runtime, self uint64, sel string) {
		getMutArr(self).Items = nil
	})

	// NSDictionary & NSMutableDictionary
	dictKeyStr := func(k uint64) string {
		if obj := rt.GetHostObj(k); obj != nil {
			if path, ok := obj.Data.(tableIndex); ok {
				// Keep immutable index paths distinct from Unicode string keys.
				return fmt.Sprintf("\xffNSIndexPath:%d:%d", path.section, path.row)
			}
		}
		if s := rt.GoString(k); s != "" || rt.IsKindOfClass(k, rt.NSStringClass) {
			return s
		}
		return fmt.Sprintf("__obj_0x%x", k)
	}
	getDict := func(self uint64) *nsDictData {
		if self == 0 {
			return newNSDictData()
		}
		ho := rt.EnsureHostObj(self)
		if d, ok := ho.Data.(*nsDictData); ok {
			return d
		}
		d := newNSDictData()
		ho.Data = d
		return d
	}
	isMutDict := func(clsAddr uint64) bool {
		return clsAddr == rt.Classes["NSMutableDictionary"].Addr
	}
	allocDictFor := func(clsAddr uint64, d *nsDictData) uint64 {
		if isMutDict(clsAddr) {
			return rt.AllocHostObj("NSMutableDictionary", d)
		}
		return rt.AllocHostObj("NSDictionary", d)
	}

	rt.AddClassMethod("NSDictionary", "dictionary", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = allocDictFor(self, newNSDictData())
	})
	rt.AddClassMethod("NSDictionary", "dictionaryWithObject:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		d := newNSDictData()
		if rt.CPU.X[2] != 0 && rt.CPU.X[3] != 0 {
			d.Set(dictKeyStr(rt.CPU.X[3]), rt.CPU.X[3], rt.CPU.X[2])
		}
		rt.CPU.X[0] = allocDictFor(self, d)
	})
	rt.AddClassMethod("NSDictionary", "dictionaryWithObjectsAndKeys:", func(rt *objc.Runtime, self uint64, sel string) {
		d := newNSDictData()
		if firstVal := rt.CPU.X[2]; firstVal != 0 {
			firstKey := rt.Mem.Read64(rt.CPU.SP)
			if firstKey != 0 {
				d.Set(dictKeyStr(firstKey), firstKey, firstVal)
			}
			for slot := uint64(1); slot < 1024; slot += 2 {
				val := rt.Mem.Read64(rt.CPU.SP + slot*8)
				if val == 0 {
					break
				}
				key := rt.Mem.Read64(rt.CPU.SP + (slot+1)*8)
				if key == 0 {
					break
				}
				d.Set(dictKeyStr(key), key, val)
			}
		}
		rt.CPU.X[0] = allocDictFor(self, d)
	})
	rt.AddClassMethod("NSDictionary", "dictionaryWithObjects:forKeys:count:", func(rt *objc.Runtime, self uint64, sel string) {
		valsPtr, keysPtr, cnt := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		d := newNSDictData()
		for i := uint64(0); i < cnt; i++ {
			v := rt.Mem.Read64(valsPtr + i*8)
			k := rt.Mem.Read64(keysPtr + i*8)
			if k != 0 && v != 0 {
				d.Set(dictKeyStr(k), k, v)
			}
		}
		rt.CPU.X[0] = allocDictFor(self, d)
	})
	rt.AddClassMethod("NSDictionary", "dictionaryWithDictionary:", func(rt *objc.Runtime, self uint64, sel string) {
		src := getDict(rt.CPU.X[2])
		d := newNSDictData()
		for _, ks := range src.Keys {
			d.Set(ks, src.KeyObj[ks], src.Vals[ks])
		}
		rt.CPU.X[0] = allocDictFor(self, d)
	})
	rt.AddClassMethod("NSDictionary", "dictionaryWithContentsOfFile:", func(rt *objc.Runtime, self uint64, sel string) {
		b, ok := e.VFS.ReadFile(rt.GoString(rt.CPU.X[2]))
		if !ok {
			rt.CPU.X[0] = 0
			return
		}
		// Try JSON or simple plist
		if obj, err := e.jsonBytesToObjC(b); err == nil && obj != 0 {
			rt.CPU.X[0] = obj
			return
		}
		rt.CPU.X[0] = allocDictFor(self, newNSDictData())
	})
	rt.AddClassMethod("NSMutableDictionary", "dictionaryWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableDictionary", newNSDictData())
	})

	rt.AddMethod("NSDictionary", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = newNSDictData()
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSDictionary", "initWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = newNSDictData()
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSDictionary", "initWithDictionary:", func(rt *objc.Runtime, self uint64, sel string) {
		src := getDict(rt.CPU.X[2])
		d := newNSDictData()
		for _, ks := range src.Keys {
			d.Set(ks, src.KeyObj[ks], src.Vals[ks])
		}
		rt.EnsureHostObj(self).Data = d
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSDictionary", "initWithObjects:forKeys:count:", func(rt *objc.Runtime, self uint64, sel string) {
		valsPtr, keysPtr, cnt := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		d := newNSDictData()
		for i := uint64(0); i < cnt; i++ {
			v := rt.Mem.Read64(valsPtr + i*8)
			k := rt.Mem.Read64(keysPtr + i*8)
			if k != 0 && v != 0 {
				d.Set(dictKeyStr(k), k, v)
			}
		}
		rt.EnsureHostObj(self).Data = d
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSDictionary", "count", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(getDict(self).Keys))
	})
	dictGet := func(rt *objc.Runtime, self uint64, sel string) {
		k := rt.CPU.X[2]
		if k == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = getDict(self).Vals[dictKeyStr(k)]
	}
	rt.AddMethod("NSDictionary", "objectForKey:", dictGet)
	rt.AddMethod("NSDictionary", "objectForKeyedSubscript:", dictGet)
	rt.AddMethod("NSDictionary", "valueForKey:", dictGet)
	rt.AddMethod("NSDictionary", "allKeys", func(rt *objc.Runtime, self uint64, sel string) {
		d := getDict(self)
		items := make([]uint64, len(d.Keys))
		for i, ks := range d.Keys {
			items[i] = d.KeyObj[ks]
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSDictionary", "allValues", func(rt *objc.Runtime, self uint64, sel string) {
		d := getDict(self)
		items := make([]uint64, len(d.Keys))
		for i, ks := range d.Keys {
			items[i] = d.Vals[ks]
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSDictionary", "countByEnumeratingWithState:objects:count:", func(rt *objc.Runtime, self uint64, sel string) {
		d := getDict(self)
		items := make([]uint64, len(d.Keys))
		for i, ks := range d.Keys {
			items[i] = d.KeyObj[ks]
		}
		fastEnum(rt, items)
	})
	rt.AddMethod("NSDictionary", "enumerateKeysAndObjectsUsingBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		d := getDict(self)
		block := rt.CPU.X[2]
		stopPtr := rt.Mem.Calloc(1, 8)
		keys := append([]string(nil), d.Keys...)
		for _, ks := range keys {
			rt.InvokeBlock(block, d.KeyObj[ks], d.Vals[ks], stopPtr)
			if rt.Mem.Read8(stopPtr) != 0 {
				break
			}
		}
	})
	rt.AddMethod("NSDictionary", "writeToFile:atomically:", func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GoString(rt.CPU.X[2])
		if b, err := json.Marshal(e.objcToGo(self)); err == nil {
			e.VFS.WriteFile(p, b)
			rt.CPU.X[0] = 1
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSDictionary", "fileSize", func(rt *objc.Runtime, self uint64, sel string) {
		if v := getDict(self).Vals["NSFileSize"]; v != 0 {
			nv, _ := e.ReadNSNumber(v)
			rt.CPU.X[0] = uint64(nv.IntVal)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSDictionary", "fileModificationDate", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getDict(self).Vals["NSFileModificationDate"]
	})
	rt.AddMethod("NSDictionary", "copy", func(rt *objc.Runtime, self uint64, sel string) {
		src := getDict(self)
		d := newNSDictData()
		for _, ks := range src.Keys {
			d.Set(ks, src.KeyObj[ks], src.Vals[ks])
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSDictionary", d)
	})
	rt.AddMethod("NSDictionary", "copyWithZone:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(self, "copy")
	})
	rt.AddMethod("NSDictionary", "mutableCopy", func(rt *objc.Runtime, self uint64, sel string) {
		src := getDict(self)
		d := newNSDictData()
		for _, ks := range src.Keys {
			d.Set(ks, src.KeyObj[ks], src.Vals[ks])
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableDictionary", d)
	})
	rt.AddMethod("NSDictionary", "mutableCopyWithZone:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(self, "mutableCopy")
	})

	dictSet := func(rt *objc.Runtime, self uint64, sel string) {
		val, key := rt.CPU.X[2], rt.CPU.X[3]
		if key == 0 {
			return
		}
		d := getDict(self)
		if val == 0 {
			d.Delete(dictKeyStr(key))
		} else {
			d.Set(dictKeyStr(key), key, val)
		}
	}
	rt.AddMethod("NSMutableDictionary", "setObject:forKey:", dictSet)
	rt.AddMethod("NSMutableDictionary", "setObject:forKeyedSubscript:", dictSet)
	rt.AddMethod("NSMutableDictionary", "setValue:forKey:", dictSet)
	rt.AddMethod("NSMutableDictionary", "removeObjectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		if rt.CPU.X[2] != 0 {
			getDict(self).Delete(dictKeyStr(rt.CPU.X[2]))
		}
	})
	rt.AddMethod("NSMutableDictionary", "removeAllObjects", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = newNSDictData()
	})
	rt.AddMethod("NSMutableDictionary", "addEntriesFromDictionary:", func(rt *objc.Runtime, self uint64, sel string) {
		dst := getDict(self)
		src := getDict(rt.CPU.X[2])
		for _, ks := range src.Keys {
			dst.Set(ks, src.KeyObj[ks], src.Vals[ks])
		}
	})

	// NSSet & NSMutableSet
	rt.AddClassMethod("NSSet", "set", func(rt *objc.Runtime, self uint64, sel string) {
		cls := "NSSet"
		if self == rt.Classes["NSMutableSet"].Addr {
			cls = "NSMutableSet"
		}
		rt.CPU.X[0] = rt.AllocHostObj(cls, &nsArrayData{})
	})
	rt.AddClassMethod("NSSet", "setWithArray:", func(rt *objc.Runtime, self uint64, sel string) {
		cls := "NSSet"
		if self == rt.Classes["NSMutableSet"].Addr {
			cls = "NSMutableSet"
		}
		items := append([]uint64(nil), e.ReadNSArray(rt.CPU.X[2])...)
		rt.CPU.X[0] = rt.AllocHostObj(cls, &nsArrayData{Items: items})
	})
	rt.AddClassMethod("NSSet", "setWithObject:", func(rt *objc.Runtime, self uint64, sel string) {
		cls := "NSSet"
		if self == rt.Classes["NSMutableSet"].Addr {
			cls = "NSMutableSet"
		}
		rt.CPU.X[0] = rt.AllocHostObj(cls, &nsArrayData{Items: []uint64{rt.CPU.X[2]}})
	})
	rt.AddClassMethod("NSSet", "setWithObjects:", func(rt *objc.Runtime, self uint64, sel string) {
		cls := "NSSet"
		if self == rt.Classes["NSMutableSet"].Addr {
			cls = "NSMutableSet"
		}
		var items []uint64
		if first := rt.CPU.X[2]; first != 0 {
			items = append(items, first)
			for slot := uint64(0); slot < 128; slot++ {
				v := rt.Mem.Read64(rt.CPU.SP + slot*8)
				if v == 0 {
					break
				}
				items = append(items, v)
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj(cls, &nsArrayData{Items: items})
	})
	rt.AddMethod("NSArray", "sortedArrayUsingDescriptors:", func(rt *objc.Runtime, self uint64, sel string) {
		items := append([]uint64(nil), e.ReadNSArray(self)...)
		descs := e.ReadNSArray(rt.CPU.X[2])
		if len(descs) > 0 && len(items) > 1 {
			key := ""
			asc := true
			if ho := rt.GetHostObj(descs[0]); ho != nil {
				if m, ok := ho.Data.(map[string]any); ok {
					key, _ = m["key"].(string)
					if a, ok2 := m["asc"].(bool); ok2 {
						asc = a
					}
				}
			}
			if key != "" {
				sort.SliceStable(items, func(i, j int) bool {
					vi := rt.CallObjC(items[i], "valueForKey:", rt.MakeNSString(key))
					vj := rt.CallObjC(items[j], "valueForKey:", rt.MakeNSString(key))
					si, sj := rt.GoString(vi), rt.GoString(vj)
					if asc {
						return si < sj
					}
					return si > sj
				})
			}
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSArray", "sortedArrayUsingSelector:", func(rt *objc.Runtime, self uint64, sel string) {
		items := append([]uint64(nil), e.ReadNSArray(self)...)
		cmpSel := rt.Mem.ReadCString(rt.CPU.X[2])
		if cmpSel != "" && len(items) > 1 {
			sort.SliceStable(items, func(i, j int) bool {
				r := int64(rt.CallObjC(items[i], cmpSel, items[j]))
				return r < 0
			})
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddClassMethod("NSSortDescriptor", "sortDescriptorWithKey:ascending:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSSortDescriptor", map[string]any{"key": rt.GoString(rt.CPU.X[2]), "asc": rt.CPU.X[3] != 0})
	})
	rt.AddClassMethod("NSSortDescriptor", "sortDescriptorWithKey:ascending:selector:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSSortDescriptor", map[string]any{"key": rt.GoString(rt.CPU.X[2]), "asc": rt.CPU.X[3] != 0})
	})
	e.registerNSIndexSet()
	rt.AddClassMethod("NSPointerArray", "weakObjectsPointerArray", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSPointerArray", &nsArrayData{})
	})
	rt.AddClassMethod("NSPointerArray", "strongObjectsPointerArray", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSPointerArray", &nsArrayData{})
	})
	rt.AddMethod("NSPointerArray", "addPointer:", func(rt *objc.Runtime, self uint64, sel string) {
		ad := getMutArr(self)
		ad.Items = append(ad.Items, rt.CPU.X[2])
	})
	rt.AddMethod("NSPointerArray", "allObjects", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.ReadNSArray(self))
	})
	rt.AddMethod("NSPointerArray", "count", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(e.ReadNSArray(self)))
	})
	rt.AddMethod("NSPointerArray", "compact", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddClassMethod("NSMutableSet", "setWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableSet", &nsArrayData{})
	})
	rt.AddMethod("NSSet", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsArrayData{}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSSet", "count", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(e.ReadNSArray(self)))
	})
	rt.AddMethod("NSSet", "allObjects", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.ReadNSArray(self))
	})
	rt.AddMethod("NSSet", "anyObject", func(rt *objc.Runtime, self uint64, sel string) {
		items := e.ReadNSArray(self)
		if len(items) > 0 {
			rt.CPU.X[0] = items[0]
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSSet", "containsObject:", func(rt *objc.Runtime, self uint64, sel string) {
		target := rt.CPU.X[2]
		for _, it := range e.ReadNSArray(self) {
			if it == target || rt.CallObjC(it, "isEqual:", target) != 0 {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSSet", "countByEnumeratingWithState:objects:count:", func(rt *objc.Runtime, self uint64, sel string) {
		fastEnum(rt, e.ReadNSArray(self))
	})
	rt.AddMethod("NSMutableSet", "addObject:", func(rt *objc.Runtime, self uint64, sel string) {
		ad := getMutArr(self)
		target := rt.CPU.X[2]
		for _, it := range ad.Items {
			if it == target || rt.CallObjC(it, "isEqual:", target) != 0 {
				return
			}
		}
		ad.Items = append(ad.Items, target)
	})
	rt.AddMethod("NSMutableSet", "removeObject:", func(rt *objc.Runtime, self uint64, sel string) {
		ad := getMutArr(self)
		target := rt.CPU.X[2]
		out := ad.Items[:0]
		for _, it := range ad.Items {
			if it != target && rt.CallObjC(it, "isEqual:", target) == 0 {
				out = append(out, it)
			}
		}
		ad.Items = out
	})
	rt.AddMethod("NSMutableSet", "removeAllObjects", func(rt *objc.Runtime, self uint64, sel string) {
		getMutArr(self).Items = nil
	})
	e.registerCollectionEnumerators()
}

func (e *Env) objcToGo(ptr uint64) any {
	if ptr == 0 || ptr == e.RT.NSNullPtr {
		return nil
	}
	if e.RT.IsKindOfClass(ptr, e.RT.NSStringClass) {
		return e.RT.GoString(ptr)
	}
	if nv, ok := e.ReadNSNumber(ptr); ok {
		if nv.IsBool {
			return nv.IntVal != 0
		}
		if nv.IsFloat {
			return nv.FltVal
		}
		return nv.IntVal
	}
	if e.RT.IsKindOfClass(ptr, e.RT.NSArrayClass) {
		items := e.ReadNSArray(ptr)
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = e.objcToGo(it)
		}
		return out
	}
	if e.RT.IsKindOfClass(ptr, e.RT.NSDictionaryClass) {
		ho := e.RT.GetHostObj(ptr)
		out := make(map[string]any)
		if ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok {
				for _, ks := range d.Keys {
					out[ks] = e.objcToGo(d.Vals[ks])
				}
			}
		}
		return out
	}
	return e.RT.GoString(e.RT.CallObjC(ptr, "description"))
}

func (e *Env) goToObjC(v any, mutable bool) uint64 {
	switch val := v.(type) {
	case nil:
		return e.RT.NSNullPtr
	case bool:
		return e.MakeNSNumberBool(val)
	case float64:
		if math.Trunc(val) == val && val >= -9007199254740992 && val <= 9007199254740992 {
			return e.MakeNSNumberInt(int64(val))
		}
		return e.MakeNSNumberFloat(val)
	case json.Number:
		if i, err := val.Int64(); err == nil {
			return e.MakeNSNumberInt(i)
		}
		if f, err := val.Float64(); err == nil {
			return e.MakeNSNumberFloat(f)
		}
		return e.MakeNSNumberInt(0)
	case string:
		return e.RT.MakeNSString(val)
	case []any:
		items := make([]uint64, len(val))
		for i, it := range val {
			items[i] = e.goToObjC(it, mutable)
		}
		if mutable {
			return e.MakeNSMutableArray(items)
		}
		return e.MakeNSArray(items)
	case map[string]any:
		d := newNSDictData()
		for k, it := range val {
			d.Set(k, e.RT.MakeNSString(k), e.goToObjC(it, mutable))
		}
		if mutable {
			return e.RT.AllocHostObj("NSMutableDictionary", d)
		}
		return e.RT.AllocHostObj("NSDictionary", d)
	}
	return 0
}

func (e *Env) jsonBytesToObjC(b []byte) (uint64, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return 0, err
	}
	return e.goToObjC(v, true), nil
}

func (e *Env) registerNSDataAndJSON() {
	rt := e.RT

	getBuf := func(self uint64) *nsDataBuf {
		ho := rt.EnsureHostObj(self)
		if db, ok := ho.Data.(*nsDataBuf); ok {
			return db
		}
		db := &nsDataBuf{}
		ho.Data = db
		return db
	}
	ensureGuestPtr := func(db *nsDataBuf) uint64 {
		if len(db.Bytes) == 0 {
			return 0
		}
		if db.GuestPt == 0 {
			db.GuestPt = rt.Mem.Malloc(uint64(len(db.Bytes)))
			rt.Mem.WriteBytes(db.GuestPt, db.Bytes)
		}
		return db.GuestPt
	}

	rt.AddClassMethod("NSData", "data", func(rt *objc.Runtime, self uint64, sel string) {
		cls := "NSData"
		if self == rt.Classes["NSMutableData"].Addr {
			cls = "NSMutableData"
		}
		rt.CPU.X[0] = rt.AllocHostObj(cls, &nsDataBuf{})
	})
	rt.AddClassMethod("NSData", "dataWithBytes:length:", func(rt *objc.Runtime, self uint64, sel string) {
		b := rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3])
		cls := "NSData"
		if self == rt.Classes["NSMutableData"].Addr {
			cls = "NSMutableData"
		}
		rt.CPU.X[0] = rt.AllocHostObj(cls, &nsDataBuf{Bytes: b})
	})
	rt.AddClassMethod("NSData", "dataWithBytesNoCopy:length:freeWhenDone:", func(rt *objc.Runtime, self uint64, sel string) {
		b := rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3])
		rt.CPU.X[0] = e.MakeNSData(b)
	})
	rt.AddClassMethod("NSData", "dataWithData:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSData(e.ReadNSData(rt.CPU.X[2]))
	})
	e.registerNSDataFiles()
	rt.AddClassMethod("NSMutableData", "dataWithLength:", func(rt *objc.Runtime, self uint64, sel string) {
		n := rt.CPU.X[2]
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableData", &nsDataBuf{Bytes: make([]byte, n)})
	})
	rt.AddClassMethod("NSMutableData", "dataWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableData", &nsDataBuf{})
	})

	rt.AddMethod("NSData", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsDataBuf{}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSData", "initWithCapacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsDataBuf{}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSData", "initWithLength:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsDataBuf{Bytes: make([]byte, rt.CPU.X[2])}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSData", "initWithBytes:length:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &nsDataBuf{Bytes: rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3])}
		rt.CPU.X[0] = self
	})
	for _, s := range []string{"initWithBytesNoCopy:length:", "initWithBytesNoCopy:length:freeWhenDone:", "initWithBytesNoCopy:length:deallocator:"} {
		rt.AddMethod("NSData", s, func(rt *objc.Runtime, self uint64, sel string) {
			rt.EnsureHostObj(self).Data = &nsDataBuf{Bytes: rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3])}
			rt.CPU.X[0] = self
		})
	}
	rt.AddMethod("NSData", "initWithBase64EncodedString:options:", func(rt *objc.Runtime, self uint64, sel string) {
		s := strings.TrimSpace(rt.GoString(rt.CPU.X[2]))
		s = strings.ReplaceAll(s, "\n", "")
		s = strings.ReplaceAll(s, "\r", "")
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(s)
		}
		if err != nil {
			rt.CPU.X[0] = 0
			return
		}
		rt.EnsureHostObj(self).Data = &nsDataBuf{Bytes: b}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSData", "base64EncodedStringWithOptions:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(base64.StdEncoding.EncodeToString(e.ReadNSData(self)))
	})
	rt.AddMethod("NSData", "base64EncodedDataWithOptions:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSData([]byte(base64.StdEncoding.EncodeToString(e.ReadNSData(self))))
	})
	rt.AddMethod("NSData", "bytes", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = ensureGuestPtr(getBuf(self))
	})
	rt.AddMethod("NSData", "mutableBytes", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = ensureGuestPtr(getBuf(self))
	})
	rt.AddMethod("NSData", "length", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(getBuf(self).Bytes))
	})
	rt.AddMethod("NSData", "subdataWithRange:", func(rt *objc.Runtime, self uint64, sel string) {
		b := e.ReadNSData(self)
		loc, l := int(rt.CPU.X[2]), int(rt.CPU.X[3])
		if loc < 0 || loc >= len(b) || l <= 0 {
			rt.CPU.X[0] = e.MakeNSData(nil)
			return
		}
		end := loc + l
		if end > len(b) {
			end = len(b)
		}
		rt.CPU.X[0] = e.MakeNSData(b[loc:end])
	})
	rt.AddMethod("NSData", "getBytes:length:", func(rt *objc.Runtime, self uint64, sel string) {
		b := e.ReadNSData(self)
		n := int(rt.CPU.X[3])
		if n > len(b) {
			n = len(b)
		}
		if n > 0 {
			rt.Mem.WriteBytes(rt.CPU.X[2], b[:n])
		}
	})
	rt.AddMethod("NSMutableData", "appendBytes:length:", func(rt *objc.Runtime, self uint64, sel string) {
		db := getBuf(self)
		db.Bytes = append(db.Bytes, rt.Mem.ReadBytes(rt.CPU.X[2], rt.CPU.X[3])...)
		db.GuestPt = 0
	})
	rt.AddMethod("NSMutableData", "appendData:", func(rt *objc.Runtime, self uint64, sel string) {
		db := getBuf(self)
		db.Bytes = append(db.Bytes, e.ReadNSData(rt.CPU.X[2])...)
		db.GuestPt = 0
	})
	rt.AddMethod("NSMutableData", "setLength:", func(rt *objc.Runtime, self uint64, sel string) {
		db := getBuf(self)
		n := int(rt.CPU.X[2])
		if n <= len(db.Bytes) {
			db.Bytes = db.Bytes[:n]
		} else {
			nb := make([]byte, n)
			copy(nb, db.Bytes)
			db.Bytes = nb
		}
		db.GuestPt = 0
	})

	// NSJSONSerialization
	rt.AddClassMethod("NSJSONSerialization", "JSONObjectWithData:options:error:", func(rt *objc.Runtime, self uint64, sel string) {
		b := e.ReadNSData(rt.CPU.X[2])
		errOut := rt.CPU.X[4]
		obj, err := e.jsonBytesToObjC(b)
		if err != nil {
			if errOut != 0 {
				rt.Mem.Write64(errOut, e.MakeNSError("NSCocoaErrorDomain", 3840, err.Error()))
			}
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = obj
	})
	rt.AddClassMethod("NSJSONSerialization", "dataWithJSONObject:options:error:", func(rt *objc.Runtime, self uint64, sel string) {
		val := e.objcToGo(rt.CPU.X[2])
		opts := rt.CPU.X[3]
		errOut := rt.CPU.X[4]
		var b []byte
		var err error
		if (opts & 1) != 0 {
			b, err = json.MarshalIndent(val, "", "  ")
		} else {
			b, err = json.Marshal(val)
		}
		if err != nil {
			if errOut != 0 {
				rt.Mem.Write64(errOut, e.MakeNSError("NSCocoaErrorDomain", 3840, err.Error()))
			}
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = e.MakeNSData(b)
	})
	rt.AddClassMethod("NSJSONSerialization", "isValidJSONObject:", func(rt *objc.Runtime, self uint64, sel string) {
		obj := rt.CPU.X[2]
		if rt.IsKindOfClass(obj, rt.NSArrayClass) || rt.IsKindOfClass(obj, rt.NSDictionaryClass) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
}

func (e *Env) MakeNSError(domain string, code int64, desc string) uint64 {
	errObj := e.RT.AllocHostObj("NSError", map[string]any{
		"domain": domain,
		"code":   code,
		"desc":   desc,
	})
	return errObj
}

func (e *Env) urlString(ptr uint64) string {
	if ptr == 0 {
		return ""
	}
	if ho := e.RT.GetHostObj(ptr); ho != nil {
		if s, ok := ho.Data.(string); ok {
			return s
		}
	}
	return e.RT.GoString(ptr)
}

func (e *Env) registerURLDateMisc() {
	rt := e.RT

	// NSURL
	rt.AddClassMethod("NSURL", "URLWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(rt.CPU.X[2])
		if s == "" {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSURL", s)
	})
	rt.AddClassMethod("NSURL", "URLWithString:relativeToURL:", func(rt *objc.Runtime, self uint64, sel string) {
		rel := rt.GoString(rt.CPU.X[2])
		base := e.urlString(rt.CPU.X[3])
		if bu, err := url.Parse(base); err == nil {
			if ru, err2 := bu.Parse(rel); err2 == nil {
				rt.CPU.X[0] = rt.AllocHostObj("NSURL", ru.String())
				return
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSURL", rel)
	})
	initFileURL := func(rt *objc.Runtime, self uint64, sel string) {
		file := rt.GoString(rt.CPU.X[2])
		isDirectory := rt.CPU.X[3] != 0
		if sel == "fileURLWithPath:" || sel == "initFileURLWithPath:" {
			_, isDirectory = e.VFS.Exists(file)
			isDirectory = isDirectory || strings.HasSuffix(file, "/")
		}
		rawURL := e.fileURLForPath(file, isDirectory)
		if sel == "initFileURLWithPath:" || sel == "initFileURLWithPath:isDirectory:" {
			rt.EnsureHostObj(self).Data = rawURL
			rt.CPU.X[0] = self
			return
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSURL", rawURL)
	}
	rt.AddClassMethod("NSURL", "fileURLWithPath:", initFileURL)
	rt.AddClassMethod("NSURL", "fileURLWithPath:isDirectory:", initFileURL)
	rt.AddMethod("NSURL", "initFileURLWithPath:", initFileURL)
	rt.AddMethod("NSURL", "initFileURLWithPath:isDirectory:", initFileURL)
	rt.AddMethod("NSURL", "initWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = rt.GoString(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSURL", "absoluteString", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.urlString(self))
	})
	rt.AddMethod("NSURL", "description", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.urlString(self))
	})
	rt.AddMethod("NSURL", "scheme", func(rt *objc.Runtime, self uint64, sel string) {
		if u, err := url.Parse(e.urlString(self)); err == nil && u.Scheme != "" {
			rt.CPU.X[0] = rt.MakeNSString(u.Scheme)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSURL", "host", func(rt *objc.Runtime, self uint64, sel string) {
		if u, err := url.Parse(e.urlString(self)); err == nil && u.Hostname() != "" {
			rt.CPU.X[0] = rt.MakeNSString(u.Hostname())
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSURL", "path", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.urlString(self)
		if u, err := url.Parse(s); err == nil {
			p := u.Path
			if isFileURL(s) && len(p) > 1 {
				p = strings.TrimRight(p, "/")
			}
			rt.CPU.X[0] = rt.MakeNSString(p)
			return
		}
		rt.CPU.X[0] = rt.MakeNSString("")
	})
	rt.AddMethod("NSURL", "query", func(rt *objc.Runtime, self uint64, sel string) {
		if u, err := url.Parse(e.urlString(self)); err == nil && u.RawQuery != "" {
			rt.CPU.X[0] = rt.MakeNSString(u.RawQuery)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSURL", "lastPathComponent", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.urlString(self)
		if u, err := url.Parse(s); err == nil {
			rt.CPU.X[0] = rt.MakeNSString(path.Base(u.Path))
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(path.Base(s))
	})
	rt.AddMethod("NSURL", "pathExtension", func(rt *objc.Runtime, self uint64, sel string) {
		s := e.urlString(self)
		if u, err := url.Parse(s); err == nil {
			rt.CPU.X[0] = rt.MakeNSString(strings.TrimPrefix(path.Ext(u.Path), "."))
			return
		}
		rt.CPU.X[0] = rt.MakeNSString("")
	})
	rt.AddMethod("NSURL", "isFileURL", func(rt *objc.Runtime, self uint64, sel string) {
		if isFileURL(e.urlString(self)) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	appendComponent := func(rt *objc.Runtime, self uint64, sel string) {
		part := rt.GoString(rt.CPU.X[2])
		directory := strings.HasSuffix(part, "/")
		if sel == "URLByAppendingPathComponent:isDirectory:" {
			directory = rt.CPU.X[3] != 0
		}
		rt.CPU.X[0] = 0
		if appended, ok := appendURLPathComponent(e.urlString(self), part, directory); ok {
			rt.CPU.X[0] = rt.AllocHostObj("NSURL", appended)
		}
	}
	rt.AddMethod("NSURL", "URLByAppendingPathComponent:", appendComponent)
	rt.AddMethod("NSURL", "URLByAppendingPathComponent:isDirectory:", appendComponent)
	rt.AddMethod("NSURL", "setResourceValue:forKey:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSURL", "resourceValuesForKeys:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSDictionary(nil)
	})

	// NSURLComponents
	parseURLComp := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			return &url.URL{}
		}
		return u
	}
	getURLComp := func(self uint64) *url.URL {
		ho := rt.EnsureHostObj(self)
		if u, ok := ho.Data.(*url.URL); ok {
			return u
		}
		u := &url.URL{}
		ho.Data = u
		return u
	}
	rt.AddClassMethod("NSURLComponents", "componentsWithURL:resolvingAgainstBaseURL:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSURLComponents", parseURLComp(e.urlString(rt.CPU.X[2])))
	})
	rt.AddClassMethod("NSURLComponents", "componentsWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSURLComponents", parseURLComp(rt.GoString(rt.CPU.X[2])))
	})
	rt.AddMethod("NSURLComponents", "initWithURL:resolvingAgainstBaseURL:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = parseURLComp(e.urlString(rt.CPU.X[2]))
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSURLComponents", "initWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = parseURLComp(rt.GoString(rt.CPU.X[2]))
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSURLComponents", "URL", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSURL", getURLComp(self).String())
	})
	rt.AddMethod("NSURLComponents", "string", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(getURLComp(self).String())
	})
	rt.AddMethod("NSURLComponents", "scheme", func(rt *objc.Runtime, self uint64, sel string) {
		if s := getURLComp(self).Scheme; s != "" {
			rt.CPU.X[0] = rt.MakeNSString(s)
		}
	})
	rt.AddMethod("NSURLComponents", "host", func(rt *objc.Runtime, self uint64, sel string) {
		if h := getURLComp(self).Hostname(); h != "" {
			rt.CPU.X[0] = rt.MakeNSString(h)
		}
	})
	rt.AddMethod("NSURLComponents", "path", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(getURLComp(self).Path)
	})
	rt.AddMethod("NSURLComponents", "query", func(rt *objc.Runtime, self uint64, sel string) {
		if q := getURLComp(self).RawQuery; q != "" {
			rt.CPU.X[0] = rt.MakeNSString(q)
		}
	})
	rt.AddMethod("NSURLComponents", "setHost:", func(rt *objc.Runtime, self uint64, sel string) {
		getURLComp(self).Host = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSURLComponents", "setScheme:", func(rt *objc.Runtime, self uint64, sel string) {
		getURLComp(self).Scheme = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSURLComponents", "setPath:", func(rt *objc.Runtime, self uint64, sel string) {
		getURLComp(self).Path = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSURLComponents", "setQuery:", func(rt *objc.Runtime, self uint64, sel string) {
		getURLComp(self).RawQuery = rt.GoString(rt.CPU.X[2])
	})

	// NSDate
	makeDate := func(t time.Time) uint64 {
		return rt.AllocHostObj("NSDate", t)
	}
	getDate := func(ptr uint64) time.Time {
		if ho := rt.GetHostObj(ptr); ho != nil {
			if t, ok := ho.Data.(time.Time); ok {
				return t
			}
		}
		return time.Now()
	}
	rt.AddClassMethod("NSDate", "date", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeDate(time.Now())
	})
	rt.AddClassMethod("NSDate", "dateWithTimeIntervalSince1970:", func(rt *objc.Runtime, self uint64, sel string) {
		sec := rt.CPU.GetD(0)
		rt.CPU.X[0] = makeDate(time.Unix(int64(sec), int64((sec-math.Floor(sec))*1e9)))
	})
	rt.AddClassMethod("NSDate", "dateWithTimeIntervalSinceNow:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeDate(time.Now().Add(time.Duration(rt.CPU.GetD(0) * float64(time.Second))))
	})
	rt.AddClassMethod("NSDate", "distantFuture", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeDate(time.Date(4001, 1, 1, 0, 0, 0, 0, time.UTC))
	})
	rt.AddMethod("NSDate", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = time.Now()
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSDate", "timeIntervalSince1970", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, float64(getDate(self).UnixNano())/1e9)
	})
	rt.AddMethod("NSDate", "timeIntervalSinceNow", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, time.Until(getDate(self)).Seconds())
	})
	rt.AddMethod("NSDate", "timeIntervalSinceDate:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, getDate(self).Sub(getDate(rt.CPU.X[2])).Seconds())
	})
	rt.AddMethod("NSDate", "compare:", func(rt *objc.Runtime, self uint64, sel string) {
		a, b := getDate(self), getDate(rt.CPU.X[2])
		if a.Before(b) {
			rt.CPU.X[0] = ^uint64(0)
		} else if a.After(b) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})

	// NSDateFormatter
	rt.AddMethod("NSDateFormatter", "setDateFormat:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSDateFormatter", "stringFromDate:", func(rt *objc.Runtime, self uint64, sel string) {
		t := getDate(rt.CPU.X[2])
		rt.CPU.X[0] = rt.MakeNSString(t.Format("2006-01-02 15:04:05"))
	})
	rt.AddMethod("NSDateFormatter", "dateFromString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeDate(time.Now())
	})
	rt.AddMethod("NSDateFormatter", "setTimeZone:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSDateFormatter", "setLocale:", func(rt *objc.Runtime, self uint64, sel string) {})

	// NSLocale, NSTimeZone, NSUUID, NSCharacterSet, NSProcessInfo
	rt.AddClassMethod("NSLocale", "currentLocale", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSLocale", "en_US")
	})
	rt.AddClassMethod("NSLocale", "autoupdatingCurrentLocale", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSLocale", "en_US")
	})
	rt.AddClassMethod("NSLocale", "preferredLanguages", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray([]uint64{rt.MakeNSString("en-US")})
	})
	rt.AddClassMethod("NSLocale", "localeWithLocaleIdentifier:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSLocale", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSLocale", "localeIdentifier", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("en_US")
	})
	rt.AddMethod("NSLocale", "countryCode", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("US")
	})
	rt.AddMethod("NSLocale", "languageCode", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("en")
	})
	rt.AddMethod("NSLocale", "objectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("US")
	})

	rt.AddClassMethod("NSTimeZone", "localTimeZone", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSTimeZone", "UTC")
	})
	rt.AddClassMethod("NSTimeZone", "systemTimeZone", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSTimeZone", "UTC")
	})
	rt.AddClassMethod("NSTimeZone", "timeZoneWithAbbreviation:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSTimeZone", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSTimeZone", "name", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("Asia/Shanghai")
	})
	rt.AddMethod("NSTimeZone", "abbreviation", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("GMT+8")
	})
	rt.AddMethod("NSTimeZone", "secondsFromGMT", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 28800
	})

	rt.AddClassMethod("NSUUID", "UUID", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSUUID", "00000000-1111-2222-3333-444455556666")
	})
	rt.AddMethod("NSUUID", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = "00000000-1111-2222-3333-444455556666"
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSUUID", "initWithUUIDString:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(rt.CPU.X[2])
		if s == "" {
			rt.CPU.X[0] = 0
			return
		}
		rt.EnsureHostObj(self).Data = s
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSUUID", "UUIDString", func(rt *objc.Runtime, self uint64, sel string) {
		s := "00000000-1111-2222-3333-444455556666"
		if ho := rt.GetHostObj(self); ho != nil {
			if str, ok := ho.Data.(string); ok && str != "" {
				s = str
			}
		}
		rt.CPU.X[0] = rt.MakeNSString(s)
	})

	rt.AddClassMethod("NSCharacterSet", "whitespaceAndNewlineCharacterSet", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSCharacterSet", "whitespaceAndNewline")
	})
	rt.AddClassMethod("NSCharacterSet", "whitespaceCharacterSet", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSCharacterSet", "whitespace")
	})
	rt.AddClassMethod("NSCharacterSet", "URLQueryAllowedCharacterSet", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSCharacterSet", "urlQuery")
	})
	rt.AddClassMethod("NSCharacterSet", "characterSetWithCharactersInString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSCharacterSet", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("NSCharacterSet", "mutableCopy", func(rt *objc.Runtime, self uint64, sel string) {
		var s string
		if ho := rt.GetHostObj(self); ho != nil {
			s, _ = ho.Data.(string)
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableCharacterSet", s)
	})
	rt.AddMethod("NSCharacterSet", "removeCharactersInString:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.GetHostObj(self)
		if ho == nil {
			return
		}
		cur, _ := ho.Data.(string)
		rem := rt.GoString(rt.CPU.X[2])
		if rem != "" {
			var b strings.Builder
			for _, r := range cur {
				if !strings.ContainsRune(rem, r) {
					b.WriteRune(r)
				}
			}
			ho.Data = b.String()
		}
	})
	rt.AddMethod("NSCharacterSet", "addCharactersInString:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.GetHostObj(self)
		if ho == nil {
			return
		}
		cur, _ := ho.Data.(string)
		add := rt.GoString(rt.CPU.X[2])
		ho.Data = cur + add
	})

	// NSFileManager
	fmSingleton := rt.AllocHostObj("NSFileManager", nil)
	rt.AddClassMethod("NSFileManager", "defaultManager", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = fmSingleton
	})
	fileExists := func(p string) (bool, bool) {
		if e.HW != nil && e.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(p) {
			// A name inside the mounted bundle is an application resource,
			// even when a substring happens to match a device-level probe.
			clean := e.VFS.clean(p)
			bundle := e.VFS.BundleDir
			if clean != bundle && !strings.HasPrefix(clean, bundle+"/") {
				return false, false
			}
		}
		return e.VFS.Exists(p)
	}
	rt.AddMethod("NSFileManager", "fileExistsAtPath:", func(rt *objc.Runtime, self uint64, _ string) {
		ok, _ := fileExists(rt.GoString(rt.CPU.X[2]))
		rt.CPU.X[0] = boolInt(ok)
	})
	rt.AddMethod("NSFileManager", "fileExistsAtPath:isDirectory:", func(rt *objc.Runtime, self uint64, _ string) {
		ok, isDir := fileExists(rt.GoString(rt.CPU.X[2]))
		if rt.CPU.X[3] != 0 {
			rt.Mem.Write8(rt.CPU.X[3], uint8(boolInt(isDir)))
		}
		rt.CPU.X[0] = boolInt(ok)
	})
	e.registerFileManagerOperations()
	rt.AddMethod("NSFileManager", "attributesOfItemAtPath:error:", func(rt *objc.Runtime, self uint64, sel string) {
		sz, _ := e.VFS.StatSize(rt.GoString(rt.CPU.X[2]))
		rt.CPU.X[0] = e.MakeNSDictionary(map[string]uint64{
			"NSFileSize":             e.MakeNSNumberInt(sz),
			"NSFileModificationDate": makeDate(time.Now()),
			"NSFileCreationDate":     makeDate(time.Now()),
		})
	})
	rt.AddMethod("NSFileManager", "attributesOfFileSystemForPath:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSDictionary(map[string]uint64{
			"NSFileSystemFreeSize": e.MakeNSNumberInt(32 * 1024 * 1024 * 1024),
		})
	})
	rt.AddMethod("NSFileManager", "URLsForDirectory:inDomains:", func(rt *objc.Runtime, self uint64, sel string) {
		p := e.sandboxDirectory(rt.CPU.X[2])
		rt.CPU.X[0] = e.MakeNSArray([]uint64{rt.AllocHostObj("NSURL", e.fileURLForPath(p, true))})
	})
	rt.RegisterHostClass("NSDirectoryEnumerator", "NSObject")
	type dirEnumData struct {
		items []uint64
		pos   int
	}
	rt.AddMethod("NSDirectoryEnumerator", "nextObject", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if de, ok := ho.Data.(*dirEnumData); ok && de.pos < len(de.items) {
				rt.CPU.X[0] = de.items[de.pos]
				de.pos++
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSDirectoryEnumerator", "countByEnumeratingWithState:objects:count:", func(rt *objc.Runtime, self uint64, sel string) {
		statePtr, stackBuf, bufLen := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		if ho := rt.GetHostObj(self); ho != nil {
			if de, ok := ho.Data.(*dirEnumData); ok {
				state := rt.Mem.Read64(statePtr)
				if int(state) >= len(de.items) {
					rt.CPU.X[0] = 0
					return
				}
				rem := uint64(len(de.items)) - state
				if rem > bufLen {
					rem = bufLen
				}
				for i := uint64(0); i < rem; i++ {
					rt.Mem.Write64(stackBuf+i*8, de.items[state+i])
				}
				rt.Mem.Write64(statePtr+0, state+rem)
				rt.Mem.Write64(statePtr+8, stackBuf)
				rt.Mem.Write64(statePtr+16, statePtr+24)
				rt.CPU.X[0] = rem
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSFileManager", "enumeratorAtURL:includingPropertiesForKeys:options:errorHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		dirPath, err := e.fileArgument(rt.CPU.X[2], true)
		if err != nil {
			rt.CPU.X[0] = 0
			return
		}
		names := e.VFS.ListDir(dirPath)
		items := make([]uint64, 0, len(names))
		for _, n := range names {
			p := strings.TrimRight(dirPath, "/") + "/" + n
			items = append(items, rt.AllocHostObj("NSURL", e.fileURLForPath(p, false)))
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSDirectoryEnumerator", &dirEnumData{items: items})
	})
	rt.AddMethod("NSURL", "setResourceValues:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSURL", "setResourceValue:forKey:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})

	// NSFileHandle (used by streaming download tasks and file I/O to read/write VFS)
	type fhData struct {
		Path string
		Buf  []byte
		Pos  int
	}
	openFH := func(p string, create bool) uint64 {
		b, ok := e.VFS.ReadFile(p)
		if !ok {
			if !create {
				return 0
			}
			b = nil
			e.VFS.WriteFile(p, b)
		}
		return rt.AllocHostObj("NSFileHandle", &fhData{Path: p, Buf: b})
	}
	rt.AddClassMethod("NSFileHandle", "fileHandleForWritingAtPath:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = openFH(rt.GoString(rt.CPU.X[2]), true)
	})
	rt.AddClassMethod("NSFileHandle", "fileHandleForUpdatingAtPath:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = openFH(rt.GoString(rt.CPU.X[2]), true)
	})
	rt.AddClassMethod("NSFileHandle", "fileHandleForReadingAtPath:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = openFH(rt.GoString(rt.CPU.X[2]), false)
	})
	getFH := func(self uint64) *fhData {
		if ho := rt.GetHostObj(self); ho != nil {
			if f, ok := ho.Data.(*fhData); ok {
				return f
			}
		}
		return nil
	}
	rt.AddMethod("NSFileHandle", "seekToEndOfFile", func(rt *objc.Runtime, self uint64, sel string) {
		if f := getFH(self); f != nil {
			f.Pos = len(f.Buf)
			rt.CPU.X[0] = uint64(f.Pos)
		}
	})
	rt.AddMethod("NSFileHandle", "seekToFileOffset:", func(rt *objc.Runtime, self uint64, sel string) {
		if f := getFH(self); f != nil {
			f.Pos = int(rt.CPU.X[2])
			if f.Pos < 0 {
				f.Pos = 0
			}
		}
	})
	rt.AddMethod("NSFileHandle", "offsetInFile", func(rt *objc.Runtime, self uint64, sel string) {
		if f := getFH(self); f != nil {
			rt.CPU.X[0] = uint64(f.Pos)
		}
	})
	rt.AddMethod("NSFileHandle", "writeData:", func(rt *objc.Runtime, self uint64, sel string) {
		f := getFH(self)
		if f == nil {
			return
		}
		chunk := e.ReadNSData(rt.CPU.X[2])
		end := f.Pos + len(chunk)
		if end > len(f.Buf) {
			nb := make([]byte, end)
			copy(nb, f.Buf)
			f.Buf = nb
		}
		copy(f.Buf[f.Pos:], chunk)
		f.Pos = end
		e.VFS.WriteFile(f.Path, f.Buf)
	})
	rt.AddMethod("NSFileHandle", "writeData:error:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "writeData:", rt.CPU.X[2])
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSFileHandle", "seekToEndReturningOffset:error:", func(rt *objc.Runtime, self uint64, sel string) {
		off := rt.CallObjC(self, "seekToEndOfFile")
		if rt.CPU.X[2] != 0 {
			rt.Mem.Write64(rt.CPU.X[2], off)
		}
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSFileHandle", "closeAndReturnError:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "closeFile")
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSFileHandle", "readDataToEndOfFile", func(rt *objc.Runtime, self uint64, sel string) {
		f := getFH(self)
		if f == nil || f.Pos >= len(f.Buf) {
			rt.CPU.X[0] = e.MakeNSData(nil)
			return
		}
		out := f.Buf[f.Pos:]
		f.Pos = len(f.Buf)
		rt.CPU.X[0] = e.MakeNSData(out)
	})
	rt.AddMethod("NSFileHandle", "readDataOfLength:", func(rt *objc.Runtime, self uint64, sel string) {
		f := getFH(self)
		n := int(rt.CPU.X[2])
		if f == nil || f.Pos >= len(f.Buf) || n <= 0 {
			rt.CPU.X[0] = e.MakeNSData(nil)
			return
		}
		end := f.Pos + n
		if end > len(f.Buf) {
			end = len(f.Buf)
		}
		out := f.Buf[f.Pos:end]
		f.Pos = end
		rt.CPU.X[0] = e.MakeNSData(out)
	})
	rt.AddMethod("NSFileHandle", "truncateFileAtOffset:", func(rt *objc.Runtime, self uint64, sel string) {
		if f := getFH(self); f != nil {
			off := int(rt.CPU.X[2])
			if off < len(f.Buf) {
				f.Buf = f.Buf[:off]
			}
			if f.Pos > len(f.Buf) {
				f.Pos = len(f.Buf)
			}
			e.VFS.WriteFile(f.Path, f.Buf)
		}
	})
	rt.AddMethod("NSFileHandle", "synchronizeFile", func(rt *objc.Runtime, self uint64, sel string) {
		if f := getFH(self); f != nil {
			e.VFS.WriteFile(f.Path, f.Buf)
		}
	})
	rt.AddMethod("NSFileHandle", "closeFile", func(rt *objc.Runtime, self uint64, sel string) {})

	// NSUserDefaults
	udSingleton := rt.AllocHostObj("NSUserDefaults", nil)
	rt.AddClassMethod("NSUserDefaults", "standardUserDefaults", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = udSingleton
	})
	rt.AddMethod("NSUserDefaults", "setObject:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		e.setDefault(rt.GoString(rt.CPU.X[3]), rt.CPU.X[2])
	})
	rt.AddMethod("NSUserDefaults", "registerDefaults:", func(rt *objc.Runtime, self uint64, sel string) {
		if obj := rt.GetHostObj(rt.CPU.X[2]); obj != nil {
			if d, ok := obj.Data.(*nsDictData); ok {
				if e.registeredDefaults == nil {
					e.registeredDefaults = make(map[string]uint64)
				}
				for _, k := range d.Keys {
					e.registeredDefaults[k] = d.Vals[k]
				}
			}
		}
	})
	rt.AddMethod("NSUserDefaults", "dictionaryRepresentation", func(rt *objc.Runtime, self uint64, sel string) {
		values := make(map[string]uint64, len(e.UserDefaults)+len(e.registeredDefaults))
		for k, ptr := range e.registeredDefaults {
			values[k] = ptr
		}
		for k := range e.UserDefaults {
			values[k] = e.defaultObject(k)
		}
		rt.CPU.X[0] = e.MakeNSDictionary(values)
	})
	for _, selector := range []string{"objectForKey:", "dataForKey:", "arrayForKey:", "dictionaryForKey:", "stringArrayForKey:"} {
		rt.AddMethod("NSUserDefaults", selector, func(rt *objc.Runtime, self uint64, sel string) {
			ptr := e.defaultObject(rt.GoString(rt.CPU.X[2]))
			rt.CPU.X[0] = 0
			switch selector {
			case "dataForKey:":
				if !rt.IsKindOfClass(ptr, rt.NSDataClass) {
					return
				}
			case "arrayForKey:", "stringArrayForKey:":
				if !rt.IsKindOfClass(ptr, rt.NSArrayClass) {
					return
				}
				if selector == "stringArrayForKey:" {
					for _, item := range e.ReadNSArray(ptr) {
						if !rt.IsKindOfClass(item, rt.NSStringClass) {
							return
						}
					}
				}
			case "dictionaryForKey:":
				if !rt.IsKindOfClass(ptr, rt.NSDictionaryClass) {
					return
				}
			}
			rt.CPU.X[0] = ptr
		})
	}
	rt.AddMethod("NSUserDefaults", "stringForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		ptr := e.defaultObject(rt.GoString(rt.CPU.X[2]))
		if _, ok := e.ReadNSNumber(ptr); ok {
			ptr = rt.CallObjC(ptr, "stringValue")
		} else if !rt.IsKindOfClass(ptr, rt.NSStringClass) {
			ptr = 0
		}
		rt.CPU.X[0] = ptr
	})
	for _, selector := range []string{"boolForKey:", "integerForKey:", "floatForKey:", "doubleForKey:"} {
		rt.AddMethod("NSUserDefaults", selector, func(rt *objc.Runtime, self uint64, sel string) {
			ptr := e.defaultObject(rt.GoString(rt.CPU.X[2]))
			n, _ := e.ReadNSNumber(ptr)
			if rt.IsKindOfClass(ptr, rt.NSStringClass) {
				s := strings.TrimSpace(rt.GoString(ptr))
				n.FltVal, _ = strconv.ParseFloat(s, 64)
				n.IntVal = int64(n.FltVal)
				if i, err := strconv.ParseInt(s, 10, 64); err == nil {
					n.IntVal = i
				}
				if selector == "boolForKey:" && len(s) > 0 && strings.ContainsAny(s[:1], "YyTt") {
					n.IntVal = 1
				}
			}
			switch selector {
			case "boolForKey:":
				rt.CPU.X[0] = 0
				if n.IntVal != 0 || n.FltVal != 0 {
					rt.CPU.X[0] = 1
				}
			case "integerForKey:":
				rt.CPU.X[0] = uint64(n.IntVal)
			case "doubleForKey:":
				rt.CPU.SetD(0, n.FltVal)
			case "floatForKey:":
				rt.CPU.SetS(0, float32(n.FltVal))
			}
		})
	}
	rt.AddMethod("NSUserDefaults", "setBool:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		e.setDefault(rt.GoString(rt.CPU.X[3]), e.MakeNSNumberBool(rt.CPU.X[2] != 0))
	})
	rt.AddMethod("NSUserDefaults", "setInteger:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		e.setDefault(rt.GoString(rt.CPU.X[3]), e.MakeNSNumberInt(int64(rt.CPU.X[2])))
	})
	rt.AddMethod("NSUserDefaults", "setDouble:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		e.setDefault(rt.GoString(rt.CPU.X[2]), e.MakeNSNumberFloat(rt.CPU.GetD(0)))
	})
	rt.AddMethod("NSUserDefaults", "setFloat:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		e.setDefault(rt.GoString(rt.CPU.X[2]), e.MakeNSNumberFloat(float64(rt.CPU.GetS(0))))
	})
	rt.AddMethod("NSUserDefaults", "removeObjectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		e.setDefault(rt.GoString(rt.CPU.X[2]), 0)
	})
	rt.AddMethod("NSUserDefaults", "synchronize", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })

	// NSBundle
	mainBundle := rt.AllocHostObj("NSBundle", e.VFS.BundleDir)
	rt.AddClassMethod("NSBundle", "mainBundle", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = mainBundle
	})
	rt.AddClassMethod("NSBundle", "bundleWithIdentifier:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = mainBundle
	})
	rt.AddMethod("NSBundle", "unload", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddClassMethod("NSBundle", "bundleForClass:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = mainBundle
	})
	rt.AddClassMethod("NSBundle", "bundleWithPath:", func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GoString(rt.CPU.X[2])
		if ok, _ := e.VFS.Exists(p); ok {
			rt.CPU.X[0] = rt.AllocHostObj("NSBundle", p)
			return
		}
		rt.CPU.X[0] = mainBundle
	})
	bundlePath := func(self uint64) string {
		if ho := rt.GetHostObj(self); ho != nil {
			if s, ok := ho.Data.(string); ok && s != "" {
				return s
			}
		}
		return e.VFS.BundleDir
	}
	rt.AddMethod("NSBundle", "bundlePath", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(bundlePath(self))
	})
	rt.AddMethod("NSBundle", "resourcePath", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(bundlePath(self))
	})
	rt.AddMethod("NSBundle", "resourceURL", func(rt *objc.Runtime, self uint64, _ string) {
		p := bundlePath(self)
		rt.CPU.X[0] = 0
		if p != "" {
			rt.CPU.X[0] = rt.AllocHostObj("NSURL", e.fileURLForPath(p, true))
		}
	})
	rt.AddMethod("NSBundle", "bundleIdentifier", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.BundleID)
	})
	rt.AddMethod("NSBundle", "infoDictionary", func(rt *objc.Runtime, self uint64, sel string) {
		info := make(map[string]uint64)
		if e.VFS != nil {
			for k, val := range e.VFS.InfoPlist {
				info[k] = rt.MakeNSString(val)
			}
		}
		info["CFBundleIdentifier"] = rt.MakeNSString(e.BundleID)
		info["CFBundleShortVersionString"] = rt.MakeNSString(e.AppVersion)
		info["CFBundleVersion"] = rt.MakeNSString(e.BuildNumber)
		info["CFBundleExecutable"] = rt.MakeNSString(e.ExecutableName)
		info["CFBundleName"] = rt.MakeNSString(e.AppName)
		rt.CPU.X[0] = e.MakeNSDictionary(info)
	})
	rt.AddMethod("NSBundle", "objectForInfoDictionaryKey:", func(rt *objc.Runtime, self uint64, sel string) {
		d := rt.CallObjC(self, "infoDictionary")
		rt.CPU.X[0] = rt.CallObjC(d, "objectForKey:", rt.CPU.X[2])
	})
	bundleResource := func(self uint64, subdirectory string) (string, bool, bool) {
		name := rt.GoString(rt.CPU.X[2])
		if ext := rt.GoString(rt.CPU.X[3]); ext != "" {
			name += "." + ext
		}
		full := path.Join(bundlePath(self), subdirectory, name)
		exists, isDir := e.VFS.Exists(full)
		return full, exists, isDir
	}
	registerBundleResource := func(selector string, hasSubdirectory, returnsURL bool) {
		rt.AddMethod("NSBundle", selector, func(rt *objc.Runtime, self uint64, _ string) {
			subdirectory := ""
			if hasSubdirectory {
				subdirectory = rt.GoString(rt.CPU.X[4])
			}
			full, exists, isDir := bundleResource(self, subdirectory)
			switch {
			case !exists:
				rt.CPU.X[0] = 0
			case returnsURL:
				rt.CPU.X[0] = rt.AllocHostObj("NSURL", e.fileURLForPath(full, isDir))
			default:
				rt.CPU.X[0] = rt.MakeNSString(full)
			}
		})
	}
	registerBundleResource("pathForResource:ofType:", false, false)
	registerBundleResource("pathForResource:ofType:inDirectory:", true, false)
	registerBundleResource("URLForResource:withExtension:", false, true)
	registerBundleResource("URLForResource:withExtension:subdirectory:", true, true)
	rt.AddMethod("NSBundle", "localizedStringForKey:value:table:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CPU.X[2]
	})

	// NSNotificationCenter
	ncSingleton := rt.AllocHostObj("NSNotificationCenter", nil)
	rt.AddClassMethod("NSNotificationCenter", "defaultCenter", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = ncSingleton
	})
	rt.AddMethod("NSNotificationCenter", "addObserver:selector:name:object:", func(rt *objc.Runtime, self uint64, sel string) {
		obs, sPtr, namePtr, obj := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4], rt.CPU.X[5]
		name := rt.GoString(namePtr)
		e.Notifications[name] = append(e.Notifications[name], notifObserver{
			Observer: obs,
			Selector: rt.SelectorName(sPtr),
			Object:   obj,
		})
	})
	rt.AddMethod("NSNotificationCenter", "addObserverForName:object:queue:usingBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		name := rt.GoString(rt.CPU.X[2])
		obj := rt.CPU.X[3]
		block := rt.CopyBlock(rt.CPU.X[5])
		token := rt.AllocHostObj("NSObject", name)
		e.Notifications[name] = append(e.Notifications[name], notifObserver{
			Observer: token,
			Object:   obj,
			Block:    block,
		})
		rt.CPU.X[0] = token
	})
	rt.AddMethod("NSNotificationCenter", "removeObserver:", func(rt *objc.Runtime, self uint64, sel string) {
		obs := rt.CPU.X[2]
		for name, list := range e.Notifications {
			out := list[:0]
			for _, it := range list {
				if it.Observer != obs {
					out = append(out, it)
				}
			}
			e.Notifications[name] = out
		}
	})
	rt.AddMethod("NSNotificationCenter", "removeObserver:name:object:", func(rt *objc.Runtime, self uint64, sel string) {
		obs := rt.CPU.X[2]
		name := rt.GoString(rt.CPU.X[3])
		if list, ok := e.Notifications[name]; ok {
			out := list[:0]
			for _, it := range list {
				if it.Observer != obs {
					out = append(out, it)
				}
			}
			e.Notifications[name] = out
		}
	})
	rt.AddMethod("NSNotificationCenter", "postNotificationName:object:", func(rt *objc.Runtime, self uint64, sel string) {
		e.PostNotification(rt.GoString(rt.CPU.X[2]), rt.CPU.X[3], 0)
	})
	rt.AddMethod("NSNotificationCenter", "postNotificationName:object:userInfo:", func(rt *objc.Runtime, self uint64, sel string) {
		e.PostNotification(rt.GoString(rt.CPU.X[2]), rt.CPU.X[3], rt.CPU.X[4])
	})
	rt.AddMethod("NSNotification", "name", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			rt.CPU.X[0] = ho.Props["name"]
		}
	})
	rt.AddMethod("NSNotification", "object", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			rt.CPU.X[0] = ho.Props["object"]
		}
	})
	rt.AddMethod("NSNotification", "userInfo", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			rt.CPU.X[0] = ho.Props["userInfo"]
		}
	})

	// NSError
	rt.AddClassMethod("NSError", "errorWithDomain:code:userInfo:", func(rt *objc.Runtime, self uint64, sel string) {
		dom := rt.GoString(rt.CPU.X[2])
		code := int64(rt.CPU.X[3])
		ui := rt.CPU.X[4]
		desc := ""
		if ui != 0 {
			desc = rt.GoString(rt.CallObjC(ui, "objectForKey:", rt.MakeNSString("NSLocalizedDescription")))
		}
		errObj := e.MakeNSError(dom, code, desc)
		rt.EnsureHostObj(errObj).Props["userInfo"] = ui
		rt.CPU.X[0] = errObj
	})
	rt.AddMethod("NSError", "domain", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if m, ok := ho.Data.(map[string]any); ok {
				rt.CPU.X[0] = rt.MakeNSString(m["domain"].(string))
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString("NSError")
	})
	rt.AddMethod("NSError", "code", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if m, ok := ho.Data.(map[string]any); ok {
				rt.CPU.X[0] = uint64(m["code"].(int64))
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSError", "localizedDescription", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if m, ok := ho.Data.(map[string]any); ok {
				rt.CPU.X[0] = rt.MakeNSString(m["desc"].(string))
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString("error")
	})
	rt.AddMethod("NSError", "description", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(self, "localizedDescription")
	})
	rt.AddMethod("NSError", "userInfo", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil && ho.Props["userInfo"] != 0 {
			rt.CPU.X[0] = ho.Props["userInfo"]
			return
		}
		rt.CPU.X[0] = e.MakeNSDictionary(nil)
	})

	// NSThread, NSLock, NSOperationQueue, NSRunLoop, NSTimer, NSCache, NSProcessInfo
	mainThread := rt.AllocHostObj("NSThread", true)
	rt.AddClassMethod("NSThread", "isMainThread", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(rt.IsMainExecution())
	})
	rt.AddClassMethod("NSThread", "currentThread", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = mainThread
		if !rt.IsMainExecution() {
			rt.CPU.X[0] = rt.AllocHostObj("NSThread", false)
		}
	})
	rt.AddClassMethod("NSThread", "mainThread", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = mainThread
	})
	rt.AddMethod("NSThread", "isMainThread", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(self == mainThread)
	})

	rt.AddMethod("NSLock", "lock", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSLock", "unlock", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSLock", "tryLock", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("NSLock", "setName:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSLock", "name", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("NSLock") })

	mainOpQ := rt.AllocHostObj("NSOperationQueue", "main")
	rt.AddClassMethod("NSOperationQueue", "mainQueue", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = mainOpQ
	})
	rt.AddMethod("NSOperationQueue", "addOperationWithBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		block := rt.CopyBlock(rt.CPU.X[2])
		rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{Block: block})
	})
	getOpQueueOps := func(self uint64) *nsArrayData {
		ho := rt.EnsureHostObj(self)
		if ad, ok := ho.Data.(*nsArrayData); ok {
			return ad
		}
		ad := &nsArrayData{}
		ho.Data = ad
		return ad
	}
	rt.AddMethod("NSOperationQueue", "addOperation:", func(rt *objc.Runtime, self uint64, sel string) {
		op := rt.CPU.X[2]
		ad := getOpQueueOps(self)
		ad.Items = append(ad.Items, op)
		rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
			Fn: func() { rt.CallObjC(op, "start") },
		})
	})
	rt.AddMethod("NSOperationQueue", "operations", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(getOpQueueOps(self).Items)
	})
	rt.AddMethod("NSOperationQueue", "operationCount", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(getOpQueueOps(self).Items))
	})
	rt.AddMethod("NSOperation", "setCompletionBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["completionBlock"] = rt.CopyBlock(rt.CPU.X[2])
	})
	rt.AddMethod("NSOperation", "completionBlock", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.EnsureHostObj(self).Props["completionBlock"]
	})
	rt.AddMethod("NSOperation", "isCancelled", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("NSOperation", "isExecuting", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("NSOperation", "isFinished", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("NSOperation", "cancel", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSOperation", "start", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "main")
		if cb := rt.EnsureHostObj(self).Props["completionBlock"]; cb != 0 {
			rt.EnsureHostObj(self).Props["completionBlock"] = 0
			rt.InvokeBlock(cb)
		}
	})
	rt.AddMethod("NSOperation", "didChangeValueForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		key := rt.GoString(rt.CPU.X[2])
		if key == "isFinished" || key == "finished" {
			if rt.CallObjC(self, "isFinished") != 0 {
				ho := rt.EnsureHostObj(self)
				if cb := ho.Props["completionBlock"]; cb != 0 {
					ho.Props["completionBlock"] = 0
					rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{Block: cb})
				}
			}
		}
	})
	rt.AddMethod("NSOperation", "main", func(rt *objc.Runtime, self uint64, sel string) {})

	rt.AddMethod("NSOperationQueue", "setMaxConcurrentOperationCount:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["maxConc"] = rt.CPU.X[2]
	})
	rt.AddMethod("NSOperationQueue", "maxConcurrentOperationCount", func(rt *objc.Runtime, self uint64, sel string) {
		v := rt.EnsureHostObj(self).Props["maxConc"]
		if v == 0 {
			v = 4
		}
		rt.CPU.X[0] = v
	})
	rt.AddMethod("NSOperationQueue", "setName:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSOperationQueue", "cancelAllOperations", func(rt *objc.Runtime, self uint64, sel string) {})

	rt.AddClassMethod("NSRunLoop", "mainRunLoop", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSRunLoop", "main")
	})
	rt.AddClassMethod("NSRunLoop", "currentRunLoop", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSRunLoop", "current")
	})
	rt.AddMethod("NSRunLoop", "addTimer:forMode:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			if td, ok := ho.Data.(*NSTimerData); ok {
				e.scheduleTimer(td, time.Now())
			}
		}
	})

	rt.AddClassMethod("NSTimer", "scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:", func(rt *objc.Runtime, self uint64, sel string) {
		td := &NSTimerData{
			Interval: rt.CPU.GetD(0),
			Target:   rt.CPU.X[2],
			Selector: rt.SelectorName(rt.CPU.X[3]),
			Repeats:  rt.CPU.X[5] != 0,
			Valid:    true,
		}
		t := rt.AllocHostObj("NSTimer", td)
		td.Ptr = t
		e.scheduleTimer(td, time.Now())
		rt.CPU.X[0] = t
	})
	rt.AddClassMethod("NSTimer", "scheduledTimerWithTimeInterval:repeats:block:", func(rt *objc.Runtime, self uint64, sel string) {
		td := &NSTimerData{
			Interval: rt.CPU.GetD(0),
			Repeats:  rt.CPU.X[2] != 0,
			Block:    rt.CopyBlock(rt.CPU.X[3]),
			Valid:    true,
		}
		t := rt.AllocHostObj("NSTimer", td)
		td.Ptr = t
		e.scheduleTimer(td, time.Now())
		rt.CPU.X[0] = t
	})
	rt.AddClassMethod("NSTimer", "timerWithTimeInterval:target:selector:userInfo:repeats:", func(rt *objc.Runtime, self uint64, sel string) {
		td := &NSTimerData{
			Interval: rt.CPU.GetD(0),
			Target:   rt.CPU.X[2],
			Selector: rt.SelectorName(rt.CPU.X[3]),
			Repeats:  rt.CPU.X[5] != 0,
			Valid:    true,
		}
		t := rt.AllocHostObj("NSTimer", td)
		td.Ptr = t
		rt.CPU.X[0] = t
	})
	rt.AddMethod("NSTimer", "invalidate", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*NSTimerData); ok {
				td.Valid = false
			}
		}
	})
	rt.AddMethod("NSTimer", "isValid", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*NSTimerData); ok && td.Valid {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSTimer", "fire", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*NSTimerData); ok && td.Valid {
				e.fireTimer(td)
			}
		}
	})

	rt.AddMethod("NSCache", "init", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = newNSDictData()
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSCache", "objectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		d, ok := ho.Data.(*nsDictData)
		if !ok {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = d.Vals[rt.GoString(rt.CPU.X[2])]
	})
	rt.AddMethod("NSCache", "setObject:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		d, ok := ho.Data.(*nsDictData)
		if !ok {
			d = newNSDictData()
			ho.Data = d
		}
		d.Set(rt.GoString(rt.CPU.X[3]), rt.CPU.X[3], rt.CPU.X[2])
	})
	rt.AddMethod("NSCache", "setObject:forKey:cost:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "setObject:forKey:", rt.CPU.X[2], rt.CPU.X[3])
	})
	rt.AddMethod("NSCache", "removeObjectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok {
				d.Delete(rt.GoString(rt.CPU.X[2]))
			}
		}
	})
	rt.AddMethod("NSCache", "removeAllObjects", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = newNSDictData()
	})

	// NSMapTable
	for _, mtSel := range []string{"weakToWeakObjectsMapTable", "strongToStrongObjectsMapTable", "weakToStrongObjectsMapTable", "strongToWeakObjectsMapTable", "mapTableWithKeyOptions:valueOptions:"} {
		rt.AddClassMethod("NSMapTable", mtSel, func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = rt.AllocHostObj("NSMapTable", newNSDictData())
		})
	}
	rt.AddMethod("NSMapTable", "initWithKeyOptions:valueOptions:capacity:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = newNSDictData()
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSMapTable", "objectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok {
				rt.CPU.X[0] = d.Vals[fmt.Sprintf("k_%x", rt.CPU.X[2])]
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSMapTable", "setObject:forKey:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		d, ok := ho.Data.(*nsDictData)
		if !ok {
			d = newNSDictData()
			ho.Data = d
		}
		ks := fmt.Sprintf("k_%x", rt.CPU.X[3])
		d.Set(ks, rt.CPU.X[3], rt.CPU.X[2])
	})
	rt.AddMethod("NSMapTable", "removeObjectForKey:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok {
				d.Delete(fmt.Sprintf("k_%x", rt.CPU.X[2]))
			}
		}
	})

	procInfo := rt.AllocHostObj("NSProcessInfo", nil)
	rt.AddClassMethod("NSProcessInfo", "processInfo", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = procInfo
	})
	rt.AddMethod("NSProcessInfo", "operatingSystemVersion", func(rt *objc.Runtime, self uint64, sel string) {
		_, version := e.systemVersion()
		// ARM64 returns this 24-byte structure indirectly through X8.
		for i, n := range version {
			if dst := rt.CPU.X[8]; dst != 0 {
				rt.Mem.Write64(dst+uint64(i)*8, uint64(n))
			}
			rt.CPU.X[i] = uint64(n)
		}
	})
	rt.AddMethod("NSProcessInfo", "isOperatingSystemAtLeastVersion:", func(rt *objc.Runtime, self uint64, sel string) {
		// The argument is also indirect because it exceeds 16 bytes.
		ptr := rt.CPU.X[2]
		rt.CPU.X[0] = 0
		if _, ok := rt.Mem.Slice(ptr, 24); ok && e.iosAtLeast(iosVersion{
			int64(rt.Mem.Read64(ptr)), int64(rt.Mem.Read64(ptr+8)), int64(rt.Mem.Read64(ptr+16)),
		}) {
			rt.CPU.X[0] = 1
		}
	})
	rt.AddMethod("NSProcessInfo", "operatingSystemVersionString", func(rt *objc.Runtime, self uint64, sel string) {
		version, _ := e.systemVersion()
		rt.CPU.X[0] = rt.MakeNSString("Version " + version)
	})
	rt.AddMethod("NSProcessInfo", "physicalMemory", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 6 * 1024 * 1024 * 1024
	})
	rt.AddMethod("NSProcessInfo", "systemUptime", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 3600.0)
	})
	rt.AddMethod("NSProcessInfo", "environment", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSDictionary(nil)
	})
	rt.AddMethod("NSProcessInfo", "arguments", func(rt *objc.Runtime, self uint64, sel string) {
		args := []uint64{rt.MakeNSString(e.ExecutableName)}
		for _, a := range e.ProcessArgs {
			args = append(args, rt.MakeNSString(a))
		}
		rt.CPU.X[0] = e.MakeNSArray(args)
	})
	rt.AddMethod("NSProcessInfo", "isMacCatalystApp", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSProcessInfo", "isiOSAppOnMac", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSProcessInfo", "isLowPowerModeEnabled", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
	})

	// NSAttributedString
	rt.AddMethod("NSAttributedString", "initWithString:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = rt.GoString(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSAttributedString", "initWithString:attributes:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = rt.GoString(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSAttributedString", "string", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(rt.GoString(self))
	})
	rt.AddMethod("NSAttributedString", "length", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len([]rune(rt.GoString(self))))
	})
}

func (e *Env) PostNotification(name string, obj uint64, userInfo uint64) {
	notif := e.RT.AllocHostObj("NSNotification", name)
	ho := e.RT.EnsureHostObj(notif)
	ho.Props["name"] = e.RT.MakeNSString(name)
	ho.Props["object"] = obj
	ho.Props["userInfo"] = userInfo
	list := append([]notifObserver(nil), e.Notifications[name]...)
	for _, ob := range list {
		if ob.Object != 0 && obj != 0 && ob.Object != obj {
			continue
		}
		if ob.Block != 0 {
			e.RT.InvokeBlock(ob.Block, notif)
		} else if ob.Observer != 0 && ob.Selector != "" {
			e.RT.CallObjC(ob.Observer, ob.Selector, notif)
		}
	}
}
