package rt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func (e *Env) RegisterAndroidCore() {
	v := e.VM

	// android.util.Log
	v.RegisterHostClass("Landroid/util/Log;", "Ljava/lang/Object;")
	for _, fn := range []string{"v", "d", "i", "w", "e", "wtf"} {
		lvl := strings.ToUpper(fn)
		v.RegisterNative("Landroid/util/Log;", fn, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			tag := ""
			msg := ""
			if len(args) >= 1 {
				tag = v.GoString(args[0].Ref)
			}
			if len(args) >= 2 {
				msg = v.GoString(args[1].Ref)
			}
			if len(args) >= 3 && args[2].Ref != nil {
				msg += ": " + v.GoString(args[2].Ref)
				if trace, ok := args[2].Ref.Data.([]string); ok && len(trace) > 0 {
					msg += " | at " + strings.Join(trace, " <- ")
				}
			}
			if tag != "" && !strings.HasPrefix(tag, "MBridge") && !strings.HasPrefix(tag, "MB") {
				v.Log("[%s] %s", tag, msg)
			} else if lvl == "E" {
				v.Log("[%s/%s] %s", lvl, tag, msg)
			}
			return vm.IntVal(0), nil
		})
	}
	v.RegisterNative("Landroid/util/Log;", "getStackTraceString", "(Ljava/lang/Throwable;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/util/Log;", "isLoggable", "(Ljava/lang/String;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})

	// android.util.Base64
	v.RegisterHostClass("Landroid/util/Base64;", "Ljava/lang/Object;")
	decodeB64 := func(s string, flags int32) []byte {
		s = strings.TrimSpace(s)
		s = strings.ReplaceAll(s, "\n", "")
		s = strings.ReplaceAll(s, "\r", "")
		if (flags & 8) != 0 { // URL_SAFE
			if b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "=")); err == nil {
				return b
			}
			if b, err := base64.URLEncoding.DecodeString(s); err == nil {
				return b
			}
		}
		if b, err := base64.StdEncoding.DecodeString(s); err == nil {
			return b
		}
		if b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "=")); err == nil {
			return b
		}
		return nil
	}
	encodeB64 := func(b []byte, flags int32) string {
		var s string
		if (flags & 8) != 0 {
			if (flags & 1) != 0 {
				s = base64.RawURLEncoding.EncodeToString(b)
			} else {
				s = base64.URLEncoding.EncodeToString(b)
			}
		} else {
			if (flags & 1) != 0 {
				s = base64.RawStdEncoding.EncodeToString(b)
			} else {
				s = base64.StdEncoding.EncodeToString(b)
			}
		}
		return s
	}
	v.RegisterNative("Landroid/util/Base64;", "decode", "(Ljava/lang/String;I)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray(decodeB64(v.GoString(args[0].Ref), args[1].Int()))), nil
	})
	v.RegisterNative("Landroid/util/Base64;", "decode", "([BI)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		return vm.RefVal(v.NewByteArray(decodeB64(string(args[0].Ref.ArrByte), args[1].Int()))), nil
	})
	v.RegisterNative("Landroid/util/Base64;", "encodeToString", "([BI)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(encodeB64(args[0].Ref.ArrByte, args[1].Int()))), nil
	})
	v.RegisterNative("Landroid/util/Base64;", "encode", "([BI)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		return vm.RefVal(v.NewByteArray([]byte(encodeB64(args[0].Ref.ArrByte, args[1].Int())))), nil
	})

	// android.util.DisplayMetrics, SparseArray, Pair, TypedValue
	v.RegisterHostClass("Landroid/util/DisplayMetrics;", "Ljava/lang/Object;")
	makeDM := func() *vm.Object {
		dm := v.NewObject("Landroid/util/DisplayMetrics;")
		dm.SetField("widthPixels", vm.IntVal(1080))
		dm.SetField("heightPixels", vm.IntVal(2400))
		dm.SetField("density", vm.FloatVal(2.75))
		dm.SetField("scaledDensity", vm.FloatVal(2.75))
		dm.SetField("densityDpi", vm.IntVal(440))
		dm.SetField("xdpi", vm.FloatVal(440))
		dm.SetField("ydpi", vm.FloatVal(440))
		return dm
	}
	v.RegisterNative("Landroid/util/DisplayMetrics;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("widthPixels", vm.IntVal(1080))
		self.SetField("heightPixels", vm.IntVal(2400))
		self.SetField("density", vm.FloatVal(2.75))
		self.SetField("scaledDensity", vm.FloatVal(2.75))
		self.SetField("densityDpi", vm.IntVal(440))
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/util/SparseArray;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/util/SparseArray;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]*vm.Object)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "put", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		if m == nil {
			m = make(map[int32]*vm.Object)
			self.Data = m
		}
		m[args[0].Int()] = args[1].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "get", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		return vm.RefVal(m[args[0].Int()]), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		return vm.IntVal(int32(len(m))), nil
	})
	v.RegisterHostClass("Landroid/util/TypedValue;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/util/TypedValue;", "applyDimension", "(IFLandroid/util/DisplayMetrics;)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(args[1].Float() * 2.75), nil
	})

	// android.text.TextUtils & Editable/SpannableStringBuilder
	v.RegisterHostClass("Landroid/text/TextUtils;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/text/TextUtils;", "isEmpty", "(Ljava/lang/CharSequence;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(len(v.GoString(args[0].Ref)) == 0), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "equals", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		a, b := args[0].Ref, args[1].Ref
		if a == b {
			return vm.BoolVal(true), nil
		}
		if a == nil || b == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(v.GoString(a) == v.GoString(b)), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "join", "(Ljava/lang/CharSequence;Ljava/lang/Iterable;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sep := v.GoString(args[0].Ref)
		items := e.ReadJavaList(args[1].Ref)
		parts := make([]string, len(items))
		for i, o := range items {
			parts[i] = v.GoString(o)
		}
		return vm.RefVal(v.NewString(strings.Join(parts, sep))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "join", "(Ljava/lang/CharSequence;[Ljava/lang/Object;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sep := v.GoString(args[0].Ref)
		arr := args[1].Ref
		if arr == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		parts := make([]string, arr.ArrLen)
		for i := 0; i < arr.ArrLen; i++ {
			parts[i] = v.GoString(arr.ArrRef[i])
		}
		return vm.RefVal(v.NewString(strings.Join(parts, sep))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "isDigitsOnly", "(Ljava/lang/CharSequence;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		if s == "" {
			return vm.BoolVal(false), nil
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})

	v.RegisterHostClass("Landroid/text/Editable;", "Ljava/lang/Object;", "Ljava/lang/CharSequence;")
	v.RegisterHostClass("Landroid/text/SpannableStringBuilder;", "Ljava/lang/Object;", "Landroid/text/Editable;", "Ljava/lang/CharSequence;")
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if vn, ok := self.Data.(*ViewNode); ok {
			return vm.RefVal(v.NewString(vn.Text)), nil
		}
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if vn, ok := self.Data.(*ViewNode); ok {
			return vm.IntVal(int32(len([]rune(vn.Text)))), nil
		}
		s, _ := self.Data.(string)
		return vm.IntVal(int32(len([]rune(s)))), nil
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "delete", "(II)Landroid/text/Editable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, en := int(args[0].Int()), int(args[1].Int())
		if vn, ok := self.Data.(*ViewNode); ok {
			r := []rune(vn.Text)
			if st >= 0 && en <= len(r) && st < en {
				vn.Text = string(append(r[:st:st], r[en:]...))
			}
		}
		return vm.RefVal(self), nil
	})

	// android.net.Uri
	v.RegisterHostClass("Landroid/net/Uri;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/Uri;", "parse", "(Ljava/lang/String;)Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "encode", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(url.QueryEscape(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "decode", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, err := url.QueryUnescape(v.GoString(args[0].Ref))
		if err != nil {
			s = v.GoString(args[0].Ref)
		}
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getQueryParameter", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		k := v.GoString(args[0].Ref)
		if u, err := url.Parse(raw); err == nil {
			if vals, ok := u.Query()[k]; ok && len(vals) > 0 {
				return vm.RefVal(v.NewString(vals[0])), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getHost", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil {
			return vm.RefVal(v.NewString(u.Hostname())), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil {
			return vm.RefVal(v.NewString(u.Path)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getScheme", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil {
			return vm.RefVal(v.NewString(u.Scheme)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		return vm.RefVal(v.NewString(raw)), nil
	})

	// android.net.ConnectivityManager & NetworkInfo
	v.RegisterHostClass("Landroid/net/ConnectivityManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/NetworkInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/NetworkInfo$State;", "Ljava/lang/Object;")
	connState := v.NewObject("Landroid/net/NetworkInfo$State;")
	v.RegisterStaticField("Landroid/net/NetworkInfo$State;", "CONNECTED", "Landroid/net/NetworkInfo$State;", vm.RefVal(connState))
	netInfoObj := v.NewObject("Landroid/net/NetworkInfo;")
	v.RegisterNative("Landroid/net/ConnectivityManager;", "getActiveNetworkInfo", "()Landroid/net/NetworkInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(netInfoObj), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "getNetworkInfo", "(I)Landroid/net/NetworkInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(netInfoObj), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "isConnected", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "isConnectedOrConnecting", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "isAvailable", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "getType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(1), nil // TYPE_WIFI
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "getTypeName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("WIFI")), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "getState", "()Landroid/net/NetworkInfo$State;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(connState), nil
	})

	// android.os.Build & Build$VERSION
	v.RegisterHostClass("Landroid/os/Build;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/Build$VERSION;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/os/Build$VERSION;", "SDK_INT", "I", vm.IntVal(34))
	v.RegisterStaticField("Landroid/os/Build$VERSION;", "RELEASE", "Ljava/lang/String;", vm.RefVal(v.NewString("14")))
	v.RegisterStaticField("Landroid/os/Build;", "MODEL", "Ljava/lang/String;", vm.RefVal(v.NewString("Pixel 8")))
	v.RegisterStaticField("Landroid/os/Build;", "BRAND", "Ljava/lang/String;", vm.RefVal(v.NewString("google")))
	v.RegisterStaticField("Landroid/os/Build;", "MANUFACTURER", "Ljava/lang/String;", vm.RefVal(v.NewString("Google")))
	v.RegisterStaticField("Landroid/os/Build;", "DEVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("shiba")))
	v.RegisterStaticField("Landroid/os/Build;", "PRODUCT", "Ljava/lang/String;", vm.RefVal(v.NewString("shiba")))
	v.RegisterStaticField("Landroid/os/Build;", "CPU_ABI", "Ljava/lang/String;", vm.RefVal(v.NewString("arm64-v8a")))
	abis := v.NewArray("[Ljava/lang/String;", 1)
	abis.ArrRef[0] = v.NewString("arm64-v8a")
	v.RegisterStaticField("Landroid/os/Build;", "SUPPORTED_ABIS", "[Ljava/lang/String;", vm.RefVal(abis))

	// android.os.SystemClock, Environment, Process, StatFs
	v.RegisterHostClass("Landroid/os/SystemClock;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/SystemClock;", "elapsedRealtime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Since(e.StartTime).Milliseconds() + 60_000), nil
	})
	v.RegisterNative("Landroid/os/SystemClock;", "uptimeMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Since(e.StartTime).Milliseconds() + 60_000), nil
	})

	v.RegisterHostClass("Landroid/os/Environment;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/os/Environment;", "MEDIA_MOUNTED", "Ljava/lang/String;", vm.RefVal(v.NewString("mounted")))
	v.RegisterNative("Landroid/os/Environment;", "getExternalStorageState", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("mounted")), nil
	})
	v.RegisterNative("Landroid/os/Environment;", "getExternalStorageDirectory", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", "/storage/emulated/0")), nil
	})
	v.RegisterNative("Landroid/os/Environment;", "getDataDirectory", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", "/data")), nil
	})

	v.RegisterHostClass("Landroid/os/Process;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Process;", "myPid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1000), nil })
	v.RegisterNative("Landroid/os/Process;", "myUid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(10100), nil })
	v.RegisterNative("Landroid/os/Process;", "myTid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1000), nil })

	v.RegisterHostClass("Landroid/os/StatFs;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/StatFs;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getBlockSize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(4096), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getBlockSizeLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(4096), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getAvailableBlocks", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(500000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getAvailableBlocksLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(500000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getAvailableBytes", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(2 * 1024 * 1024 * 1024), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getTotalBytes", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(8 * 1024 * 1024 * 1024), nil })

	// android.os.BaseBundle & android.os.Bundle
	v.RegisterHostClass("Landroid/os/BaseBundle;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/Bundle;", "Landroid/os/BaseBundle;")
	getBundle := func(o *vm.Object) map[string]vm.Val {
		if o == nil {
			return map[string]vm.Val{}
		}
		if m, ok := o.Data.(map[string]vm.Val); ok && m != nil {
			return m
		}
		m := make(map[string]vm.Val)
		o.Data = m
		return m
	}
	v.RegisterNative("Landroid/os/BaseBundle;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]vm.Val)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]vm.Val)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "putString", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getString", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getBundle(self)[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok && val.Ref != nil {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "putInt", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getInt", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getInt", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "putBoolean", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getBoolean", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getBoolean", "(Ljava/lang/String;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "containsKey", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := getBundle(self)[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "keySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var ks []*vm.Object
		for k := range getBundle(self) {
			ks = append(ks, v.NewString(k))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: ks})), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "get", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "putSerializable", "(Ljava/lang/String;Ljava/io/Serializable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "getSerializable", "(Ljava/lang/String;)Ljava/io/Serializable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getBundle(self)[v.GoString(args[0].Ref)], nil
	})

	// android.os.Looper, Handler, Message, HandlerThread
	v.RegisterHostClass("Landroid/os/Looper;", "Ljava/lang/Object;")
	mainLooper := v.NewObject("Landroid/os/Looper;")
	v.RegisterNative("Landroid/os/Looper;", "getMainLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "myLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "getThread", "()Ljava/lang/Thread;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.MainThread), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "prepare", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Looper;", "loop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterHostClass("Landroid/os/HandlerThread;", "Ljava/lang/Thread;")
	v.RegisterNative("Landroid/os/HandlerThread;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/HandlerThread;", "getLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "getLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})

	v.RegisterHostClass("Landroid/os/Message;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Message;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Message;", "obtain", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		if len(args) >= 2 {
			m.SetField("what", args[1])
		}
		if len(args) >= 3 {
			m.SetField("obj", args[2])
		}
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Landroid/os/Message;", "getData", "()Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := self.GetField("data").Ref
		if b == nil {
			b = v.NewObjectWithData("Landroid/os/Bundle;", map[string]vm.Val{})
			self.SetField("data", vm.RefVal(b))
		}
		return vm.RefVal(b), nil
	})
	v.RegisterNative("Landroid/os/Message;", "setData", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("data", args[0])
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Landroid/os/Handler;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Handler;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "createAsync", "(Landroid/os/Looper;)Landroid/os/Handler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/Handler;")), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "createAsync", "(Landroid/os/Looper;Landroid/os/Handler$Callback;)Landroid/os/Handler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/Handler;")), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "obtainMessage", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		if len(args) >= 1 {
			m.SetField("what", args[0])
		}
		if len(args) >= 2 {
			m.SetField("obj", args[1])
		}
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "post", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			v.PostMain(0, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "postDelayed", "(Ljava/lang/Runnable;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		delay := args[1].Long()
		if r != nil {
			v.PostMain(delay, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.BoolVal(true), nil
	})
	sendMsg := func(h, msg *vm.Object, delay int64) {
		if h == nil || msg == nil {
			return
		}
		v.PostMain(delay, func() {
			_, _ = v.CallVirtual(h, "handleMessage", "(Landroid/os/Message;)V", vm.RefVal(msg))
		})
	}
	v.RegisterNative("Landroid/os/Handler;", "sendMessage", "(Landroid/os/Message;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sendMsg(self, args[0].Ref, 0)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "sendMessageDelayed", "(Landroid/os/Message;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sendMsg(self, args[0].Ref, args[1].Long())
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "sendEmptyMessage", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		m.SetField("what", args[0])
		sendMsg(self, m, 0)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "sendEmptyMessageDelayed", "(IJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		m.SetField("what", args[0])
		sendMsg(self, m, args[1].Long())
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "handleMessage", "(Landroid/os/Message;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, m := range []string{"removeCallbacks", "removeMessages", "removeCallbacksAndMessages"} {
		v.RegisterNative("Landroid/os/Handler;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// android.content.Intent, IntentFilter, SharedPreferences, PackageManager, Resources, AssetManager
	v.RegisterHostClass("Landroid/content/Intent;", "Ljava/lang/Object;")
	type intentData struct {
		action string
		comp   string // target class descriptor
		data   string // URI string (e.g. ACTION_VIEW https://... or market://...)
		extras map[string]vm.Val
	}
	getIntent := func(o *vm.Object) *intentData {
		if o == nil {
			return &intentData{extras: map[string]vm.Val{}}
		}
		if id, ok := o.Data.(*intentData); ok && id != nil {
			return id
		}
		id := &intentData{extras: map[string]vm.Val{}}
		o.Data = id
		return id
	}
	v.RegisterNative("Landroid/content/Intent;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &intentData{extras: map[string]vm.Val{}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &intentData{action: v.GoString(args[0].Ref), extras: map[string]vm.Val{}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "<init>", "(Ljava/lang/String;Landroid/net/Uri;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		uriStr := ""
		if args[1].Ref != nil {
			if s, ok := args[1].Ref.Data.(string); ok {
				uriStr = s
			} else {
				uriStr = v.GoString(args[1].Ref)
			}
		}
		self.Data = &intentData{action: v.GoString(args[0].Ref), data: uriStr, extras: map[string]vm.Val{}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setData", "(Landroid/net/Uri;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if s, ok := args[0].Ref.Data.(string); ok {
				getIntent(self).data = s
			} else {
				getIntent(self).data = v.GoString(args[0].Ref)
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getDataString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getIntent(self).data)), nil
	})
	v.RegisterHostClass("Landroid/content/ComponentName;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/ComponentName;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("pkg", args[0])
		self.SetField("cls", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ComponentName;", "getClassName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("cls"), nil
	})
	v.RegisterNative("Landroid/content/ComponentName;", "getPackageName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getComponent", "()Landroid/content/ComponentName;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := getIntent(self)
		if id.comp == "" {
			return vm.NullVal(), nil
		}
		cn := v.NewObject("Landroid/content/ComponentName;")
		cn.SetField("cls", vm.RefVal(v.NewString(vm.DescriptorToClassName(id.comp))))
		return vm.RefVal(cn), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "<init>", "(Landroid/content/Context;Ljava/lang/Class;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		comp := ""
		if args[1].Ref != nil {
			if c, ok := args[1].Ref.Data.(*vm.Class); ok {
				comp = c.Descriptor
			}
		}
		self.Data = &intentData{comp: comp, extras: map[string]vm.Val{}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setClass", "(Landroid/content/Context;Ljava/lang/Class;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			if c, ok := args[1].Ref.Data.(*vm.Class); ok {
				getIntent(self).comp = c.Descriptor
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setClassName", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).comp = vm.ClassNameToDescriptor(v.GoString(args[1].Ref))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setClassName", "(Landroid/content/Context;Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).comp = vm.ClassNameToDescriptor(v.GoString(args[1].Ref))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putExtra", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			k := v.GoString(args[0].Ref)
			getIntent(self).extras[k] = args[1]
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putExtras", "(Landroid/os/Bundle;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			for k, val := range getBundle(args[0].Ref) {
				getIntent(self).extras[k] = val
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getIntent(self).extras[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getBooleanExtra", "(Ljava/lang/String;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getIntent(self).extras[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getIntExtra", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getIntent(self).extras[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getSerializableExtra", "(Ljava/lang/String;)Ljava/io/Serializable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getIntent(self).extras[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getParcelableExtra", "(Ljava/lang/String;)Landroid/os/Parcelable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getIntent(self).extras[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getExtras", "()Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := v.NewObjectWithData("Landroid/os/Bundle;", getIntent(self).extras)
		return vm.RefVal(b), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "addFlags", "(I)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setFlags", "(I)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setAction", "(Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).action = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getAction", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(getIntent(self).action)), nil
	})

	// SharedPreferences
	v.RegisterHostClass("Landroid/content/SharedPreferences;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/SharedPreferences$Editor;", "Ljava/lang/Object;")
	getPref := func(name string) map[string]any {
		if m, ok := e.Prefs[name]; ok {
			return m
		}
		m := make(map[string]any)
		e.Prefs[name] = m
		return m
	}
	v.RegisterNative("Landroid/content/SharedPreferences;", "getString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if val, ok := getPref(name)[v.GoString(args[0].Ref)]; ok {
			if s, ok2 := val.(string); ok2 {
				return vm.RefVal(v.NewString(s)), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "getBoolean", "(Ljava/lang/String;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if val, ok := getPref(name)[v.GoString(args[0].Ref)]; ok {
			if b, ok2 := val.(bool); ok2 {
				return vm.BoolVal(b), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "getInt", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if val, ok := getPref(name)[v.GoString(args[0].Ref)]; ok {
			if n, ok2 := val.(int64); ok2 {
				return vm.IntVal(int32(n)), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "getLong", "(Ljava/lang/String;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if val, ok := getPref(name)[v.GoString(args[0].Ref)]; ok {
			if n, ok2 := val.(int64); ok2 {
				return vm.LongVal(n), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "getFloat", "(Ljava/lang/String;F)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if val, ok := getPref(name)[v.GoString(args[0].Ref)]; ok {
			if f, ok2 := val.(float32); ok2 {
				return vm.FloatVal(f), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "getAll", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		hm := v.NewObject("Ljava/util/HashMap;")
		_, _ = v.CallVirtual(hm, "<init>", "()V")
		for k, val := range getPref(name) {
			var vo *vm.Object
			switch x := val.(type) {
			case string:
				vo = v.NewString(x)
			case bool:
				vo = vm.BoxValue(v, "Z", vm.BoolVal(x))
			case int32:
				vo = vm.BoxValue(v, "I", vm.IntVal(x))
			case int64:
				vo = vm.BoxValue(v, "J", vm.LongVal(x))
			case float32:
				vo = vm.BoxValue(v, "F", vm.FloatVal(x))
			}
			if vo != nil {
				_, _ = v.CallVirtual(hm, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString(k)), vm.RefVal(vo))
			}
		}
		return vm.RefVal(hm), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "contains", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		_, ok := getPref(name)[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "edit", "()Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/SharedPreferences$Editor;", self.Data)), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "putString", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		getPref(name)[v.GoString(args[0].Ref)] = v.GoString(args[1].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "putBoolean", "(Ljava/lang/String;Z)Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		getPref(name)[v.GoString(args[0].Ref)] = args[1].Bool()
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "putInt", "(Ljava/lang/String;I)Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		getPref(name)[v.GoString(args[0].Ref)] = int64(args[1].Int())
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "putLong", "(Ljava/lang/String;J)Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		getPref(name)[v.GoString(args[0].Ref)] = args[1].Long()
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "remove", "(Ljava/lang/String;)Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		delete(getPref(name), v.GoString(args[0].Ref))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "clear", "()Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		e.Prefs[name] = map[string]any{}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "apply", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "commit", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })

	// Resources & AssetManager & Configuration & PackageManager
	v.RegisterHostClass("Landroid/os/LocaleList;", "Ljava/lang/Object;")
	defLocaleList := v.NewObjectWithData("Landroid/os/LocaleList;", "en-US")
	v.RegisterNative("Landroid/os/LocaleList;", "getDefault", "()Landroid/os/LocaleList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defLocaleList), nil
	})
	v.RegisterNative("Landroid/os/LocaleList;", "forLanguageTags", "(Ljava/lang/String;)Landroid/os/LocaleList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tags := v.GoString(args[0].Ref)
		if tags == "" {
			tags = "en-US"
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/os/LocaleList;", tags)), nil
	})
	v.RegisterNative("Landroid/os/LocaleList;", "toLanguageTags", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if s == "" {
			s = "en-US"
		}
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/os/LocaleList;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/os/LocaleList;", "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/os/LocaleList;", "get", "(I)Ljava/util/Locale;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.GetStaticField("Ljava/util/Locale;", "US"), nil
	})

	v.RegisterHostClass("Landroid/content/res/Configuration;", "Ljava/lang/Object;")
	cfgObj := v.NewObject("Landroid/content/res/Configuration;")
	cfgObj.SetField("orientation", vm.IntVal(1)) // PORTRAIT
	cfgObj.SetField("locale", vm.RefVal(v.GetStaticField("Ljava/util/Locale;", "US").Ref))
	cfgObj.SetField("screenWidthDp", vm.IntVal(390))
	cfgObj.SetField("screenHeightDp", vm.IntVal(844))
	cfgObj.SetField("smallestScreenWidthDp", vm.IntVal(390))
	cfgObj.SetField("densityDpi", vm.IntVal(440))
	cfgObj.SetField("uiMode", vm.IntVal(0x21)) // UI_MODE_NIGHT_YES | UI_MODE_TYPE_NORMAL
	v.RegisterNative("Landroid/content/res/Configuration;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("orientation", vm.IntVal(1))
		self.SetField("locale", vm.RefVal(v.GetStaticField("Ljava/util/Locale;", "US").Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "getLocales", "()Landroid/os/LocaleList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ll := self.GetField("_locales").Ref; ll != nil {
			return vm.RefVal(ll), nil
		}
		return vm.RefVal(defLocaleList), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "setLocales", "(Landroid/os/LocaleList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_locales", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "setLocale", "(Ljava/util/Locale;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("locale", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "setTo", "(Landroid/content/res/Configuration;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			for k, fv := range args[0].Ref.Fields {
				self.SetField(k, fv)
			}
		}
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Landroid/content/res/AssetManager;", "Ljava/lang/Object;")
	amObj := v.NewObject("Landroid/content/res/AssetManager;")
	v.RegisterNative("Landroid/content/res/AssetManager;", "open", "(Ljava/lang/String;)Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := "assets/" + strings.TrimLeft(v.GoString(args[0].Ref), "/")
		b, ok := e.APKFiles[p]
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", p)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(b)})), nil
	})
	v.RegisterNative("Landroid/content/res/AssetManager;", "list", "(Ljava/lang/String;)[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		prefix := "assets/" + strings.Trim(v.GoString(args[0].Ref), "/")
		if prefix != "assets/" {
			prefix += "/"
		}
		seen := map[string]bool{}
		var out []string
		for k := range e.APKFiles {
			if strings.HasPrefix(k, prefix) {
				rest := strings.TrimPrefix(k, prefix)
				if rest != "" {
					n := strings.SplitN(rest, "/", 2)[0]
					if !seen[n] {
						seen[n] = true
						out = append(out, n)
					}
				}
			}
		}
		arr := v.NewArray("[Ljava/lang/String;", len(out))
		for i, n := range out {
			arr.ArrRef[i] = v.NewString(n)
		}
		return vm.RefVal(arr), nil
	})

	v.RegisterHostClass("Landroid/content/res/Resources;", "Ljava/lang/Object;")
	resObj := v.NewObject("Landroid/content/res/Resources;")
	v.RegisterNative("Landroid/content/res/Resources;", "getSystem", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(resObj), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDisplayMetrics", "()Landroid/util/DisplayMetrics;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeDM()), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getConfiguration", "()Landroid/content/res/Configuration;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(cfgObj), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getAssets", "()Landroid/content/res/AssetManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(amObj), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getIdentifier", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		defType := v.GoString(args[1].Ref)
		if e.ResTable != nil {
			if id, ok := e.ResTable.ByName[defType+"/"+name]; ok {
				return vm.IntVal(int32(id)), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getColor", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[uint32(args[0].Int())]; ok {
				return vm.IntVal(int32(ent.Data)), nil
			}
		}
		return vm.IntVal(-0x00F38F07), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && e.ResTable != nil {
			id := uint32(args[0].Int())
			if ent, ok := e.ResTable.ByID[id]; ok && ent.StrVal != "" {
				return vm.RefVal(v.NewString(ent.StrVal)), nil
			}
			v.Log("[res] getString(0x%x) MISS", id)
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDrawable", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/graphics/drawable/ColorDrawable;")), nil
	})

	// PackageManager & PackageInfo & ApplicationInfo
	v.RegisterHostClass("Landroid/content/pm/PackageManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/PackageInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ApplicationInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ActivityInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ProviderInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/ContentProvider;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/ContentProvider;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/ContentProvider;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.AppObj != nil {
			return vm.RefVal(e.AppObj), nil
		}
		return vm.RefVal(v.NewObject("Landroid/content/Context;")), nil
	})
	v.RegisterHostClass("Landroid/os/Trace;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Trace;", "beginSection", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Trace;", "endSection", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Trace;", "isEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })

	// Android KeyStore / KeyGenParameterSpec / KeyGenerator (in-memory software keystore)
	v.RegisterHostClass("Landroid/security/keystore/KeyGenParameterSpec;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "<init>", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("alias", args[0])
		self.SetField("purposes", args[1])
		self.SetField("keySize", vm.IntVal(256))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "setBlockModes", "([Ljava/lang/String;)Landroid/security/keystore/KeyGenParameterSpec$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("blockModes", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "setEncryptionPaddings", "([Ljava/lang/String;)Landroid/security/keystore/KeyGenParameterSpec$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("paddings", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "setKeySize", "(I)Landroid/security/keystore/KeyGenParameterSpec$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("keySize", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "setRandomizedEncryptionRequired", "(Z)Landroid/security/keystore/KeyGenParameterSpec$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "setUserAuthenticationRequired", "(Z)Landroid/security/keystore/KeyGenParameterSpec$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("authReq", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "build", "()Landroid/security/keystore/KeyGenParameterSpec;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		spec := v.NewObject("Landroid/security/keystore/KeyGenParameterSpec;")
		spec.SetField("alias", self.GetField("alias"))
		spec.SetField("purposes", self.GetField("purposes"))
		spec.SetField("keySize", self.GetField("keySize"))
		spec.SetField("blockModes", self.GetField("blockModes"))
		spec.SetField("paddings", self.GetField("paddings"))
		spec.SetField("authReq", self.GetField("authReq"))
		return vm.RefVal(spec), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "getKeystoreAlias", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("alias"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "getPurposes", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("purposes"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "getKeySize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("keySize"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "getBlockModes", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("blockModes"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "getEncryptionPaddings", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("paddings"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "isUserAuthenticationRequired", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("authReq"), nil
	})
	v.RegisterNative("Landroid/security/keystore/KeyGenParameterSpec;", "getUserAuthenticationValidityDurationSeconds", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})

	ksEntries := map[string]*vm.Object{}
	v.RegisterHostClass("Ljava/security/KeyStore;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/security/KeyStore$SecretKeyEntry;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/SecretKey;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/KeyGenerator;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/KeyStore;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/security/KeyStore;")), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "load", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Ljava/security/KeyStore;", "containsAlias", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := ksEntries[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "getKey", "(Ljava/lang/String;[C)Ljava/security/Key;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(ksEntries[v.GoString(args[0].Ref)]), nil
	})
	v.RegisterNative("Ljava/security/KeyStore;", "deleteEntry", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(ksEntries, v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/KeyGenerator;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/crypto/KeyGenerator;")), nil
	})
	v.RegisterNative("Ljavax/crypto/KeyGenerator;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("spec", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/KeyGenerator;", "generateKey", "()Ljavax/crypto/SecretKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		keyBytes := make([]byte, 32)
		for i := range keyBytes {
			keyBytes[i] = byte(i*7 + 0x5a)
		}
		k := v.NewObjectWithData("Ljavax/crypto/spec/SecretKeySpec;", keyBytes)
		if spec := self.GetField("spec").Ref; spec != nil {
			alias := v.GoString(spec.GetField("alias").Ref)
			if alias != "" {
				ksEntries[alias] = k
			}
		}
		return vm.RefVal(k), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getProviderInfo", "(Landroid/content/ComponentName;I)Landroid/content/pm/ProviderInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pi := v.NewObject("Landroid/content/pm/ProviderInfo;")
		md := map[string]vm.Val{}
		var wantCls string
		if cn := args[0].Ref; cn != nil {
			wantCls = v.GoString(cn.GetField("cls").Ref)
		}
		for _, p := range e.Providers {
			if wantCls == "" || p.Name == wantCls {
				for k, val := range p.MetaData {
					md[k] = vm.RefVal(v.NewString(val))
				}
			}
		}
		b := v.NewObjectWithData("Landroid/os/Bundle;", md)
		pi.SetField("metaData", vm.RefVal(b))
		return vm.RefVal(pi), nil
	})
	pmObj := v.NewObject("Landroid/content/pm/PackageManager;")
	appInfo := v.NewObject("Landroid/content/pm/ApplicationInfo;")
	appInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	appInfo.SetField("targetSdkVersion", vm.IntVal(34))
	appInfo.SetField("dataDir", vm.RefVal(v.NewString(e.VFS.DataDir)))
	actInfo := v.NewObject("Landroid/content/pm/ActivityInfo;")
	actInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	actInfo.SetField("name", vm.RefVal(v.NewString(e.PkgName+".MainActivity")))
	actInfo.SetField("applicationInfo", vm.RefVal(appInfo))
	pkgInfo := v.NewObject("Landroid/content/pm/PackageInfo;")
	pkgInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	pkgInfo.SetField("versionName", vm.RefVal(v.NewString("0.4.7")))
	pkgInfo.SetField("versionCode", vm.IntVal(47))
	pkgInfo.SetField("applicationInfo", vm.RefVal(appInfo))
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(pkgInfo), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getApplicationInfo", "(Ljava/lang/String;I)Landroid/content/pm/ApplicationInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(appInfo), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getActivityInfo", "(Landroid/content/ComponentName;I)Landroid/content/pm/ActivityInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(actInfo), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getApplicationLabel", "(Landroid/content/pm/ApplicationInfo;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "checkPermission", "(Ljava/lang/String;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil // PERMISSION_GRANTED
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "queryIntentActivities", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "hasSystemFeature", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			feat := v.GoString(args[0].Ref)
			switch feat {
			case "android.hardware.touchscreen", "android.hardware.touchscreen.multitouch", "android.hardware.screen.portrait", "android.hardware.opengles.aep":
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})

	// android.content.Context & ContextWrapper
	v.RegisterHostClass("Landroid/content/Context;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/ContextWrapper;", "Landroid/content/Context;")
	v.RegisterStaticField("Landroid/content/Context;", "ACTIVITY_SERVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("activity")))
	v.RegisterStaticField("Landroid/content/Context;", "CONNECTIVITY_SERVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("connectivity")))
	v.RegisterStaticField("Landroid/content/Context;", "WINDOW_SERVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("window")))
	v.RegisterStaticField("Landroid/content/Context;", "AUDIO_SERVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("audio")))
	v.RegisterStaticField("Landroid/content/Context;", "TELEPHONY_SERVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("phone")))
	v.RegisterStaticField("Landroid/content/Context;", "LAYOUT_INFLATER_SERVICE", "Ljava/lang/String;", vm.RefVal(v.NewString("layout_inflater")))
	v.RegisterStaticField("Landroid/content/Context;", "MODE_PRIVATE", "I", vm.IntVal(0))
	v.RegisterStaticField("Landroid/content/Context;", "RECEIVER_EXPORTED", "I", vm.IntVal(2))

	v.RegisterNative("Landroid/content/Context;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/Context;", "getApplicationContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.AppObj != nil {
			return vm.RefVal(e.AppObj), nil
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getPackageName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getPackageManager", "()Landroid/content/pm/PackageManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(pmObj), nil
	})
	v.RegisterHostClass("Landroid/content/res/TypedArray;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/res/Resources$Theme;", "Ljava/lang/Object;")
	themeObj := v.NewObject("Landroid/content/res/Resources$Theme;")
	newTypedArray := func(args []vm.Val) *vm.Object {
		var attrs []int64
		for _, a := range args {
			if a.Ref != nil && a.Ref.ArrInt != nil {
				attrs = a.Ref.ArrInt
				break
			}
		}
		return v.NewObjectWithData("Landroid/content/res/TypedArray;", attrs)
	}
	typedAttrName := func(self *vm.Object, idx int) (uint32, string) {
		attrs, _ := self.Data.([]int64)
		if idx < 0 || idx >= len(attrs) {
			return 0, ""
		}
		id := uint32(attrs[idx])
		if e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[id]; ok {
				return id, ent.Name
			}
		}
		return id, ""
	}
	v.RegisterNative("Landroid/content/res/TypedArray;", "hasValue", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id, name := typedAttrName(self, int(args[0].Int()))
		if name == "windowActionBar" || name == "windowNoTitle" || id == 0x01010056 {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getBoolean", "(IZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id, name := typedAttrName(self, int(args[0].Int()))
		if name == "windowNoTitle" || id == 0x01010056 {
			return vm.BoolVal(true), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getInt", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getInteger", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getColor", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDimension", "(IF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDimensionPixelSize", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDimensionPixelOffset", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getResourceId", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getFloat", "(IF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getText", "(I)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDrawable", "(I)Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getIndexCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "recycle", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/Resources$Theme;", "obtainStyledAttributes", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newTypedArray(args)), nil
	})
	v.RegisterNative("Landroid/content/res/Resources$Theme;", "resolveAttribute", "(ILandroid/util/TypedValue;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/res/Resources$Theme;", "applyStyle", "(IZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/Context;", "obtainStyledAttributes", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newTypedArray(args)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getTheme", "()Landroid/content/res/Resources$Theme;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(themeObj), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getApplicationInfo", "()Landroid/content/pm/ApplicationInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(appInfo), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getResources", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(resObj), nil
	})
	v.RegisterNative("Landroid/content/Context;", "createConfigurationContext", "(Landroid/content/res/Configuration;)Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getAssets", "()Landroid/content/res/AssetManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(amObj), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(v.ClassObject(self.Class), "getClassLoader", "()Ljava/lang/ClassLoader;")
	})
	v.RegisterNative("Landroid/content/Context;", "getColor", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(resObj, "getColor", "(I)I", args[0])
	})
	v.RegisterNative("Landroid/content/Context;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(resObj, "getString", "(I)Ljava/lang/String;", args[0])
	})
	v.RegisterNative("Landroid/content/Context;", "getDataDir", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.VFS.MkdirAll(e.VFS.DataDir)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", e.VFS.DataDir)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getNoBackupFilesDir", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.DataDir + "/no_backup"
		e.VFS.MkdirAll(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getCodeCacheDir", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.VFS.DataDir + "/code_cache"
		e.VFS.MkdirAll(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getFilesDir", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", e.VFS.DataDir+"/files")), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getCacheDir", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", e.VFS.DataDir+"/cache")), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getDir", "(Ljava/lang/String;I)Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		p := e.VFS.DataDir + "/app_" + name
		e.VFS.MkdirAll(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getExternalFilesDir", "(Ljava/lang/String;)Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sub := v.GoString(args[0].Ref)
		p := "/storage/emulated/0/Android/data/" + e.PkgName + "/files"
		if sub != "" {
			p += "/" + sub
		}
		e.VFS.MkdirAll(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getExternalCacheDir", "()Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := "/storage/emulated/0/Android/data/" + e.PkgName + "/cache"
		e.VFS.MkdirAll(p)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", p)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getDatabasePath", "(Ljava/lang/String;)Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", e.VFS.DataDir+"/databases/"+v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/SharedPreferences;", v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getMainLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})
	v.RegisterNative("Landroid/content/Context;", "checkCallingOrSelfPermission", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/content/Context;", "checkSelfPermission", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		switch v.GoString(args[0].Ref) {
		case "connectivity":
			return vm.RefVal(v.NewObject("Landroid/net/ConnectivityManager;")), nil
		case "window":
			return vm.RefVal(v.NewObject("Landroid/view/WindowManager;")), nil
		case "audio":
			return vm.RefVal(v.NewObject("Landroid/media/AudioManager;")), nil
		case "activity":
			return vm.RefVal(v.NewObject("Landroid/app/ActivityManager;")), nil
		case "layout_inflater":
			return vm.RefVal(v.NewObject("Landroid/view/LayoutInflater;")), nil
		case "display":
			return vm.RefVal(v.NewObject("Landroid/hardware/display/DisplayManager;")), nil
		case "phone":
			return vm.RefVal(v.NewObject("Landroid/telephony/TelephonyManager;")), nil
		case "usb":
			return vm.RefVal(v.NewObject("Landroid/hardware/usb/UsbManager;")), nil
		case "input_method":
			return vm.RefVal(v.NewObject("Landroid/view/inputmethod/InputMethodManager;")), nil
		default:
			return vm.RefVal(v.NewObject("Ljava/lang/Object;")), nil
		}
	})
	v.RegisterHostClass("Landroid/hardware/usb/UsbManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/hardware/usb/UsbManager;", "getDeviceList", "()Ljava/util/HashMap;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hm := v.NewObject("Ljava/util/HashMap;")
		_, _ = v.CallVirtual(hm, "<init>", "()V")
		return vm.RefVal(hm), nil
	})
	v.RegisterHostClass("Landroid/view/inputmethod/InputMethodManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/inputmethod/InputMethodManager;", "getEnabledInputMethodList", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		al := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(al, "<init>", "()V")
		return vm.RefVal(al), nil
	})
	v.RegisterNative("Landroid/content/Context;", "startActivity", "(Landroid/content/Intent;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if id := getIntent(args[0].Ref); id != nil {
			if id.comp == "" && id.data != "" {
				v.Log("[intent] openURL: %s (action=%s)", id.data, id.action)
				if e.OnOpenURL != nil {
					e.OnOpenURL(id.data)
				}
				return vm.NullVal(), nil
			}
			for k, ev := range id.extras {
				v.Log("[intent-extra] %s = %v (ref=%v)", k, ev.I, v.GoString(ev.Ref))
			}
		}
		e.LaunchActivityIntent(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Context;", "startActivity", "(Landroid/content/Intent;Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if id := getIntent(args[0].Ref); id != nil && id.comp == "" && id.data != "" {
			v.Log("[intent] openURL: %s (action=%s)", id.data, id.action)
			if e.OnOpenURL != nil {
				e.OnOpenURL(id.data)
			}
			return vm.NullVal(), nil
		}
		e.LaunchActivityIntent(args[0].Ref)
		return vm.NullVal(), nil
	})
	for _, m := range []string{"registerReceiver", "unregisterReceiver", "sendBroadcast", "getContentResolver", "getClassLoader"} {
		v.RegisterNative("Landroid/content/Context;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if m == "getContentResolver" {
				return vm.RefVal(v.NewObject("Landroid/content/ContentResolver;")), nil
			}
			return vm.NullVal(), nil
		})
	}

	v.RegisterHostClass("Landroid/hardware/display/DisplayManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/hardware/display/DisplayManager;", "getDisplays", "()[Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Landroid/view/Display;", 1)
		arr.ArrRef[0] = v.NewObject("Landroid/view/Display;")
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/hardware/display/DisplayManager;", "getDisplay", "(I)Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/Display;")), nil
	})

	// android.graphics.{Color, Typeface, Bitmap, BitmapFactory, Rect}
	v.RegisterHostClass("Landroid/graphics/Color;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/Color;", "parseColor", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c, ok := dex.ParseColorString(v.GoString(args[0].Ref)); ok {
			return vm.IntVal(int32(c)), nil
		}
		return vm.IntVal(-0x01000000), nil
	})
	v.RegisterNative("Landroid/graphics/Color;", "argb", "(IIII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := (uint32(args[0].Int())&0xff)<<24 | (uint32(args[1].Int())&0xff)<<16 | (uint32(args[2].Int())&0xff)<<8 | (uint32(args[3].Int()) & 0xff)
		return vm.IntVal(int32(c)), nil
	})
	v.RegisterNative("Landroid/graphics/Color;", "rgb", "(III)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := uint32(0xFF000000) | (uint32(args[0].Int())&0xff)<<16 | (uint32(args[1].Int())&0xff)<<8 | (uint32(args[2].Int()) & 0xff)
		return vm.IntVal(int32(c)), nil
	})
	v.RegisterHostClass("Landroid/graphics/Typeface;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/graphics/Typeface;", "DEFAULT", "Landroid/graphics/Typeface;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "sans")))
	v.RegisterStaticField("Landroid/graphics/Typeface;", "DEFAULT_BOLD", "Landroid/graphics/Typeface;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "bold")))
	v.RegisterStaticField("Landroid/graphics/Typeface;", "MONOSPACE", "Landroid/graphics/Typeface;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "mono")))

	v.RegisterHostClass("Landroid/graphics/Bitmap;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/Bitmap;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(128), nil })
	v.RegisterNative("Landroid/graphics/Bitmap;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(128), nil })
	v.RegisterNative("Landroid/graphics/Bitmap;", "isRecycled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterHostClass("Landroid/graphics/BitmapFactory;", "Ljava/lang/Object;")
	for _, m := range []string{"decodeFile", "decodeStream", "decodeByteArray", "decodeResource"} {
		v.RegisterNative("Landroid/graphics/BitmapFactory;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObject("Landroid/graphics/Bitmap;")), nil
		})
	}
	v.RegisterHostClass("Landroid/graphics/Rect;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/Rect;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 4 {
			self.SetField("left", args[0])
			self.SetField("top", args[1])
			self.SetField("right", args[2])
			self.SetField("bottom", args[3])
		}
		return vm.NullVal(), nil
	})

	// Settings$Secure, ActivityManager, TelephonyManager
	v.RegisterHostClass("Landroid/provider/Settings$Secure;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/provider/Settings$Secure;", "getString", "(Landroid/content/ContentResolver;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if v.GoString(args[1].Ref) == "android_id" {
			return vm.RefVal(v.NewString("wasmany123456789")), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterHostClass("Landroid/app/ActivityManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/ActivityManager;", "clearApplicationUserData", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		v.Log("[runtime] Application user data cleared")
		e.Prefs = map[string]map[string]any{}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/ActivityManager;", "getMemoryInfo", "(Landroid/app/ActivityManager$MemoryInfo;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			args[0].Ref.SetField("availMem", vm.LongVal(2*1024*1024*1024))
			args[0].Ref.SetField("totalMem", vm.LongVal(4*1024*1024*1024))
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/telephony/TelephonyManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkOperator", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("310260")), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(13), nil // LTE
	})

	// Suppress fmt unused warning
	_ = fmt.Sprint
}
