package rt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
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
			if tag != "" && (lvl == "I" || lvl == "W" || lvl == "E" || lvl == "WTF" || os.Getenv("WASMANY_DEBUG_LOG") != "") {
				v.Log("[%s] %s", tag, msg)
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
	v.RegisterNative("Landroid/util/Log;", "println", "(ILjava/lang/String;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 3 {
			v.Log("[%s] %s", v.GoString(args[1].Ref), v.GoString(args[2].Ref))
		}
		return vm.IntVal(0), nil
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
		return vm.RefVal(v.NewByteArray(decodeB64(string(args[0].Ref.Bytes()), args[1].Int()))), nil
	})
	v.RegisterNative("Landroid/util/Base64;", "encodeToString", "([BI)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(encodeB64(args[0].Ref.Bytes(), args[1].Int()))), nil
	})
	v.RegisterNative("Landroid/util/Base64;", "encode", "([BI)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		return vm.RefVal(v.NewByteArray([]byte(encodeB64(args[0].Ref.Bytes(), args[1].Int())))), nil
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
		self.SetField("xdpi", vm.FloatVal(440))
		self.SetField("ydpi", vm.FloatVal(440))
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
	v.RegisterNative("Landroid/util/SparseArray;", "append", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		if m == nil {
			m = make(map[int32]*vm.Object)
			self.Data = m
		}
		m[args[0].Int()] = args[1].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "remove", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, _ := self.Data.(map[int32]*vm.Object); m != nil {
			delete(m, args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "delete", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, _ := self.Data.(map[int32]*vm.Object); m != nil {
			delete(m, args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]*vm.Object)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "get", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		return vm.RefVal(m[args[0].Int()]), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "get", "(ILjava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		if val, ok := m[args[0].Int()]; ok && val != nil {
			return vm.RefVal(val), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		return vm.IntVal(int32(len(m))), nil
	})
	v.RegisterHostClass("Landroid/util/SparseIntArray;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/util/SparseIntArray;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]int32)
		return vm.NullVal(), nil
	})
	for _, m := range []string{"put", "append"} {
		v.RegisterNative("Landroid/util/SparseIntArray;", m, "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			mp, _ := self.Data.(map[int32]int32)
			if mp == nil {
				mp = make(map[int32]int32)
				self.Data = mp
			}
			mp[args[0].Int()] = args[1].Int()
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/util/SparseIntArray;", "get", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mp, _ := self.Data.(map[int32]int32)
		return vm.IntVal(mp[args[0].Int()]), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "get", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mp, _ := self.Data.(map[int32]int32)
		if val, ok := mp[args[0].Int()]; ok {
			return vm.IntVal(val), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "delete", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if mp, _ := self.Data.(map[int32]int32); mp != nil {
			delete(mp, args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[int32]int32)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseIntArray;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mp, _ := self.Data.(map[int32]int32)
		return vm.IntVal(int32(len(mp))), nil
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
	v.RegisterNative("Landroid/text/TextUtils;", "indexOf", "(Ljava/lang/CharSequence;CI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		ch := rune(args[1].Int())
		start := int(args[2].Int())
		if start < 0 {
			start = 0
		}
		if start >= len(s) {
			return vm.IntVal(-1), nil
		}
		idx := strings.IndexRune(s[start:], ch)
		if idx < 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(start + idx)), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "indexOf", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(strings.Index(v.GoString(args[0].Ref), v.GoString(args[1].Ref)))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "indexOf", "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		sub := v.GoString(args[1].Ref)
		start := int(args[2].Int())
		if start < 0 {
			start = 0
		}
		if start > len(s) {
			return vm.IntVal(-1), nil
		}
		idx := strings.Index(s[start:], sub)
		if idx < 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(start + idx)), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "lastIndexOf", "(Ljava/lang/CharSequence;C)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(strings.LastIndex(v.GoString(args[0].Ref), string(rune(args[1].Int()))))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "lastIndexOf", "(Ljava/lang/CharSequence;CI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		last := int(args[2].Int())
		if last >= len(s) {
			last = len(s) - 1
		}
		if last < 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(strings.LastIndex(s[:last+1], string(rune(args[1].Int()))))), nil
	})
	v.RegisterNative("Landroid/text/TextUtils;", "lastIndexOf", "(Ljava/lang/CharSequence;CII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := v.GoString(args[0].Ref)
		start := int(args[2].Int())
		last := int(args[3].Int())
		if start < 0 {
			start = 0
		}
		if last >= len(s) {
			last = len(s) - 1
		}
		if start > last {
			return vm.IntVal(-1), nil
		}
		idx := strings.LastIndex(s[start:last+1], string(rune(args[1].Int())))
		if idx < 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(start + idx)), nil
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
		parts := make([]string, arr.Len())
		for i := 0; i < arr.Len(); i++ {
			parts[i] = v.GoString(arr.Refs()[i])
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
		} else if s, ok := self.Data.(string); ok {
			r := []rune(s)
			if st >= 0 && en <= len(r) && st < en {
				self.Data = string(append(r[:st:st], r[en:]...))
			}
		}
		return vm.RefVal(self), nil
	})
	appendSSB := func(v *vm.VM, self *vm.Object, s string) (vm.Val, *vm.Object) {
		if vn, ok := self.Data.(*ViewNode); ok {
			vn.Text += s
		} else if cur, ok := self.Data.(string); ok {
			self.Data = cur + s
		} else {
			self.Data = s
		}
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "append", "(Ljava/lang/CharSequence;)Landroid/text/SpannableStringBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return appendSSB(v, self, v.GoString(args[0].Ref))
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "append", "(Ljava/lang/String;)Landroid/text/SpannableStringBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return appendSSB(v, self, v.GoString(args[0].Ref))
	})
	v.RegisterNative("Landroid/text/SpannableStringBuilder;", "append", "(C)Landroid/text/SpannableStringBuilder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return appendSSB(v, self, string(rune(uint16(args[0].Int()))))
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
	type uriBuilderState struct {
		scheme, authority, path, fragment string
		query                             url.Values
	}
	v.RegisterHostClass("Landroid/net/Uri$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/Uri$Builder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &uriBuilderState{query: url.Values{}}
		return vm.NullVal(), nil
	})
	getUB := func(o *vm.Object) *uriBuilderState {
		if st, ok := o.Data.(*uriBuilderState); ok && st != nil {
			return st
		}
		st := &uriBuilderState{query: url.Values{}}
		o.Data = st
		return st
	}
	v.RegisterNative("Landroid/net/Uri;", "buildUpon", "()Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		st := &uriBuilderState{query: url.Values{}}
		if u, err := url.Parse(raw); err == nil {
			st.scheme = u.Scheme
			st.authority = u.Host
			st.path = u.Path
			st.fragment = u.Fragment
			st.query = u.Query()
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri$Builder;", st)), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "scheme", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getUB(self).scheme = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	for _, am := range []string{"authority", "encodedAuthority"} {
		v.RegisterNative("Landroid/net/Uri$Builder;", am, "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getUB(self).authority = v.GoString(args[0].Ref)
			return vm.RefVal(self), nil
		})
	}
	for _, pm := range []string{"path", "encodedPath"} {
		v.RegisterNative("Landroid/net/Uri$Builder;", pm, "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			getUB(self).path = v.GoString(args[0].Ref)
			return vm.RefVal(self), nil
		})
	}
	for _, apm := range []string{"appendPath", "appendEncodedPath"} {
		v.RegisterNative("Landroid/net/Uri$Builder;", apm, "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			st := getUB(self)
			seg := strings.TrimPrefix(v.GoString(args[0].Ref), "/")
			st.path = strings.TrimRight(st.path, "/") + "/" + seg
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/net/Uri$Builder;", "appendQueryParameter", "(Ljava/lang/String;Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getUB(self).query.Add(v.GoString(args[0].Ref), v.GoString(args[1].Ref))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "clearQuery", "()Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getUB(self).query = url.Values{}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "fragment", "(Ljava/lang/String;)Landroid/net/Uri$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getUB(self).fragment = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/net/Uri$Builder;", "build", "()Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getUB(self)
		u := &url.URL{Scheme: st.scheme, Host: st.authority, Path: st.path, RawQuery: st.query.Encode(), Fragment: st.fragment}
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", u.String())), nil
	})

	// android.accounts.AccountManager
	v.RegisterHostClass("Landroid/accounts/Account;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/accounts/AccountManager;", "Ljava/lang/Object;")
	acctMgrObj := v.NewObject("Landroid/accounts/AccountManager;")
	v.RegisterNative("Landroid/accounts/AccountManager;", "get", "(Landroid/content/Context;)Landroid/accounts/AccountManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(acctMgrObj), nil
	})
	v.RegisterNative("Landroid/accounts/AccountManager;", "getAccounts", "()[Landroid/accounts/Account;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Landroid/accounts/Account;", 0)), nil
	})
	v.RegisterNative("Landroid/accounts/AccountManager;", "getAccountsByType", "(Ljava/lang/String;)[Landroid/accounts/Account;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Landroid/accounts/Account;", 0)), nil
	})
	v.RegisterNative("Landroid/accounts/AccountManager;", "peekAuthToken", "(Landroid/accounts/Account;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/accounts/AccountManager;", "getUserData", "(Landroid/accounts/Account;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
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
	v.RegisterNative("Landroid/net/NetworkInfo;", "getSubtype", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "getSubtypeName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterHostClass("Landroid/net/Network;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/NetworkCapabilities;", "Ljava/lang/Object;")
	activeNetObj := v.NewObject("Landroid/net/Network;")
	netCapsObj := v.NewObject("Landroid/net/NetworkCapabilities;")
	v.RegisterNative("Landroid/net/ConnectivityManager;", "getActiveNetwork", "()Landroid/net/Network;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(activeNetObj), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "getNetworkCapabilities", "(Landroid/net/Network;)Landroid/net/NetworkCapabilities;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(netCapsObj), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "isActiveNetworkMetered", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterHostClass("Landroid/net/NetworkRequest;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/net/NetworkRequest$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/NetworkRequest$Builder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, nbm := range []string{"addCapability", "removeCapability", "addTransportType", "removeTransportType"} {
		v.RegisterNative("Landroid/net/NetworkRequest$Builder;", nbm, "(I)Landroid/net/NetworkRequest$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/net/NetworkRequest$Builder;", "build", "()Landroid/net/NetworkRequest;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/net/NetworkRequest;")), nil
	})
	v.RegisterHostClass("Landroid/net/ConnectivityManager$NetworkCallback;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/net/ConnectivityManager$NetworkCallback;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/net/ConnectivityManager$NetworkCallback;", "onAvailable", "(Landroid/net/Network;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/net/ConnectivityManager$NetworkCallback;", "onCapabilitiesChanged", "(Landroid/net/Network;Landroid/net/NetworkCapabilities;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/net/ConnectivityManager$NetworkCallback;", "onLost", "(Landroid/net/Network;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	regNetCb := func(v *vm.VM, cb *vm.Object) {
		if cb != nil {
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(cb, "onAvailable", "(Landroid/net/Network;)V", vm.RefVal(activeNetObj))
				_, _ = v.CallVirtual(cb, "onCapabilitiesChanged", "(Landroid/net/Network;Landroid/net/NetworkCapabilities;)V", vm.RefVal(activeNetObj), vm.RefVal(netCapsObj))
			})
		}
	}
	v.RegisterNative("Landroid/net/ConnectivityManager;", "registerNetworkCallback", "(Landroid/net/NetworkRequest;Landroid/net/ConnectivityManager$NetworkCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		regNetCb(v, args[1].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "registerDefaultNetworkCallback", "(Landroid/net/ConnectivityManager$NetworkCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		regNetCb(v, args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "unregisterNetworkCallback", "(Landroid/net/ConnectivityManager$NetworkCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/NetworkCapabilities;", "hasTransport", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		// TRANSPORT_WIFI = 1, TRANSPORT_VPN = 4 (false for anti-VPN/banking checks)
		return vm.BoolVal(args[0].Int() == 1), nil
	})
	v.RegisterNative("Landroid/net/NetworkCapabilities;", "hasCapability", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		switch args[0].Int() {
		case 12, 13, 14, 15, 16: // INTERNET, NOT_RESTRICTED, TRUSTED, NOT_VPN, VALIDATED
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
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
	abis.Refs()[0] = v.NewString("arm64-v8a")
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
	v.RegisterNative("Landroid/os/Process;", "myPid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(4821), nil })
	v.RegisterNative("Landroid/os/Process;", "myUid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(10214), nil })
	v.RegisterNative("Landroid/os/Process;", "myTid", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1000), nil })
	v.RegisterNative("Landroid/os/Process;", "setThreadPriority", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Process;", "getThreadPriority", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/os/Process;", "is64Bit", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })

	v.RegisterHostClass("Landroid/os/StatFs;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/StatFs;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getBlockSize", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(4096), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getBlockSizeLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(4096), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getAvailableBlocks", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(500000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getAvailableBlocksLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(500000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getAvailableBytes", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(2 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Landroid/os/StatFs;", "getTotalBytes", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(8 * 1024 * 1024 * 1024), nil
	})
	v.RegisterNative("Landroid/os/StatFs;", "getBlockCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(2000000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getBlockCountLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(2000000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getFreeBlocks", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(500000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getFreeBlocksLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.LongVal(500000), nil })
	v.RegisterNative("Landroid/os/StatFs;", "getFreeBytes", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(2 * 1024 * 1024 * 1024), nil
	})

	// android.os.BaseBundle & android.os.Bundle
	v.RegisterHostClass("Landroid/os/BaseBundle;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/Bundle;", "Landroid/os/BaseBundle;")
	v.RegisterHostClass("Landroid/os/PersistableBundle;", "Landroid/os/BaseBundle;")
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
	v.RegisterNative("Landroid/os/BaseBundle;", "putLong", "(Ljava/lang/String;J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getLong", "(Ljava/lang/String;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getLong", "(Ljava/lang/String;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "putDouble", "(Ljava/lang/String;D)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "getDouble", "(Ljava/lang/String;D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getBundle(self)[v.GoString(args[0].Ref)]; ok {
			return val, nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(len(getBundle(self)) == 0), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getBundle(self)))), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "remove", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(getBundle(self), v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/BaseBundle;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]vm.Val)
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
	v.RegisterNative("Landroid/os/Bundle;", "getParcelable", "(Ljava/lang/String;Ljava/lang/Class;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getBundle(self)[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "getParcelable", "(Ljava/lang/String;)Landroid/os/Parcelable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getBundle(self)[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "putParcelable", "(Ljava/lang/String;Landroid/os/Parcelable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "putStringArrayList", "(Ljava/lang/String;Ljava/util/ArrayList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBundle(self)[v.GoString(args[0].Ref)] = args[1]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Bundle;", "getStringArrayList", "(Ljava/lang/String;)Ljava/util/ArrayList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getBundle(self)[v.GoString(args[0].Ref)], nil
	})

	// android.os.Looper, Handler, Message, HandlerThread
	v.RegisterHostClass("Landroid/os/Looper;", "Ljava/lang/Object;")
	mainLooper := v.NewObject("Landroid/os/Looper;")
	threadLoopers := map[*vm.Object]*vm.Object{}
	var looperMu sync.Mutex
	v.RegisterNative("Landroid/os/Looper;", "getMainLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "myLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.ActiveThread == nil || e.ActiveThread == e.MainThread {
			return vm.RefVal(mainLooper), nil
		}
		looperMu.Lock()
		lp := threadLoopers[e.ActiveThread]
		looperMu.Unlock()
		return vm.RefVal(lp), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "getThread", "()Ljava/lang/Thread;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != mainLooper && self != nil {
			if th, ok := self.Data.(*vm.Object); ok && th != nil {
				return vm.RefVal(th), nil
			}
		}
		return vm.RefVal(e.MainThread), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "prepare", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.ActiveThread != nil && e.ActiveThread != e.MainThread {
			looperMu.Lock()
			if threadLoopers[e.ActiveThread] == nil {
				threadLoopers[e.ActiveThread] = v.NewObjectWithData("Landroid/os/Looper;", e.ActiveThread)
			}
			looperMu.Unlock()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "loop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Looper;", "quit", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Looper;", "quitSafely", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterHostClass("Landroid/os/MessageQueue;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/MessageQueue$IdleHandler;", "Ljava/lang/Object;")
	mainQueue := v.NewObject("Landroid/os/MessageQueue;")
	v.RegisterNative("Landroid/os/Looper;", "getQueue", "()Landroid/os/MessageQueue;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainQueue), nil
	})
	v.RegisterNative("Landroid/os/Looper;", "myQueue", "()Landroid/os/MessageQueue;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainQueue), nil
	})
	v.RegisterNative("Landroid/os/MessageQueue;", "addIdleHandler", "(Landroid/os/MessageQueue$IdleHandler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			h := args[0].Ref
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(h, "queueIdle", "()Z")
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/MessageQueue;", "removeIdleHandler", "(Landroid/os/MessageQueue$IdleHandler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/MessageQueue;", "isIdle", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterHostClass("Landroid/os/HandlerThread;", "Ljava/lang/Thread;")
	v.RegisterNative("Landroid/os/HandlerThread;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/HandlerThread;", "getLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		looperMu.Lock()
		lp := threadLoopers[self]
		if lp == nil {
			lp = v.NewObjectWithData("Landroid/os/Looper;", self)
			threadLoopers[self] = lp
		}
		looperMu.Unlock()
		return vm.RefVal(lp), nil
	})
	v.RegisterNative("Landroid/os/HandlerThread;", "quit", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/HandlerThread;", "quitSafely", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "getLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})

	v.RegisterHostClass("Landroid/os/ConditionVariable;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/ConditionVariable;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_open", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/ConditionVariable;", "open", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_open", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/ConditionVariable;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_open", vm.BoolVal(false))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/ConditionVariable;", "block", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			return vm.BoolVal(true), nil
		}
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Landroid/os/Message;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Message;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Message;", "obtain", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		if len(args) == 1 && args[0].Ref != nil {
			if args[0].Ref.Class != nil && args[0].Ref.Class.Descriptor == "Landroid/os/Message;" {
				orig := args[0].Ref
				for _, f := range []string{"what", "arg1", "arg2", "obj", "target", "callback", "data"} {
					m.SetField(f, orig.GetField(f))
				}
				return vm.RefVal(m), nil
			}
			m.SetField("target", args[0])
			return vm.RefVal(m), nil
		}
		if len(args) >= 1 && args[0].Ref != nil {
			m.SetField("target", args[0])
		}
		if len(args) == 2 {
			if args[1].Ref != nil {
				m.SetField("callback", args[1])
			} else {
				m.SetField("what", args[1])
			}
		} else if len(args) == 3 {
			m.SetField("what", args[1])
			m.SetField("obj", args[2])
		} else if len(args) == 4 {
			m.SetField("what", args[1])
			m.SetField("arg1", args[2])
			m.SetField("arg2", args[3])
		} else if len(args) >= 5 {
			m.SetField("what", args[1])
			m.SetField("arg1", args[2])
			m.SetField("arg2", args[3])
			m.SetField("obj", args[4])
		}
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Landroid/os/Message;", "sendToTarget", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if target := self.GetField("target").Ref; target != nil {
			_, exc := v.CallVirtual(target, "sendMessage", "(Landroid/os/Message;)Z", vm.RefVal(self))
			return vm.NullVal(), exc
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Message;", "getTarget", "()Landroid/os/Handler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("target"), nil
	})
	v.RegisterNative("Landroid/os/Message;", "setTarget", "(Landroid/os/Handler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("target", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Message;", "copyFrom", "(Landroid/os/Message;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if orig := args[0].Ref; orig != nil {
			for _, f := range []string{"what", "arg1", "arg2", "obj", "data"} {
				self.SetField(f, orig.GetField(f))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Message;", "recycle", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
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

	type handlerState struct {
		cb        *vm.Object
		pending   map[int32]int
		cancelled map[int32]uint64
		seq       uint64
	}
	getHS := func(h *vm.Object) *handlerState {
		if hs, ok := h.Data.(*handlerState); ok && hs != nil {
			return hs
		}
		hs := &handlerState{pending: map[int32]int{}, cancelled: map[int32]uint64{}}
		h.Data = hs
		return hs
	}
	v.RegisterHostClass("Landroid/os/Handler;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Handler;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hs := getHS(self)
		for _, a := range args {
			if a.Ref != nil && a.Ref.Class != nil && a.Ref.Class.Descriptor != "Landroid/os/Looper;" {
				hs.cb = a.Ref
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "createAsync", "(Landroid/os/Looper;)Landroid/os/Handler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/os/Handler;")), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "createAsync", "(Landroid/os/Looper;Landroid/os/Handler$Callback;)Landroid/os/Handler;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		h := v.NewObject("Landroid/os/Handler;")
		getHS(h).cb = args[1].Ref
		return vm.RefVal(h), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "obtainMessage", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		m.SetField("target", vm.RefVal(self))
		if len(args) >= 1 {
			m.SetField("what", args[0])
		}
		if len(args) == 2 {
			m.SetField("obj", args[1])
		} else if len(args) >= 3 {
			m.SetField("arg1", args[1])
			m.SetField("arg2", args[2])
			if len(args) >= 4 {
				m.SetField("obj", args[3])
			}
		}
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "post", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			v.PostMain(0, func() {
				if _, exc := v.CallVirtual(r, "run", "()V"); exc != nil {
					v.Log("[handler-exc] %s", v.FormatException(exc))
				}
			})
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "postAtFrontOfQueue", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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
			v.PostMain(delay, func() {
				if _, exc := v.CallVirtual(r, "run", "()V"); exc != nil {
					v.Log("[handler-exc] %s", v.FormatException(exc))
				}
			})
		}
		return vm.BoolVal(true), nil
	})
	sendMsg := func(h, msg *vm.Object, delay int64) {
		if h == nil || msg == nil {
			return
		}
		hs := getHS(h)
		what := msg.GetField("what").Int()
		hs.seq++
		gen := hs.seq
		hs.pending[what]++
		v.PostMain(delay, func() {
			if hs.pending[what] > 0 {
				hs.pending[what]--
				if hs.pending[what] == 0 {
					delete(hs.pending, what)
				}
			}
			if cut, ok := hs.cancelled[what]; ok && gen <= cut {
				return
			}
			if cb := msg.GetField("callback").Ref; cb != nil {
				if _, exc := v.CallVirtual(cb, "run", "()V"); exc != nil {
					v.Log("[handler-msg-cb-exc] %s", v.FormatException(exc))
				}
				return
			}
			if hs.cb != nil {
				handled, exc := v.CallVirtual(hs.cb, "handleMessage", "(Landroid/os/Message;)Z", vm.RefVal(msg))
				if exc == nil && handled.Bool() {
					return
				}
			}
			if _, exc := v.CallVirtual(h, "handleMessage", "(Landroid/os/Message;)V", vm.RefVal(msg)); exc != nil {
				v.Log("[handler-msg-exc] %s: %s", h.Class.Descriptor, v.FormatException(exc))
			}
		})
	}
	v.RegisterNative("Landroid/os/Handler;", "sendMessage", "(Landroid/os/Message;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sendMsg(self, args[0].Ref, 0)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "sendMessageAtFrontOfQueue", "(Landroid/os/Message;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sendMsg(self, args[0].Ref, 0)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "sendMessageDelayed", "(Landroid/os/Message;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sendMsg(self, args[0].Ref, args[1].Long())
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "sendMessageAtTime", "(Landroid/os/Message;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		nowUptime := time.Since(e.StartTime).Milliseconds() + 60_000
		delay := args[1].Long() - nowUptime
		if delay < 0 {
			delay = 0
		}
		sendMsg(self, args[0].Ref, delay)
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
	v.RegisterNative("Landroid/os/Handler;", "sendEmptyMessageAtTime", "(IJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Landroid/os/Message;")
		m.SetField("what", args[0])
		nowUptime := time.Since(e.StartTime).Milliseconds() + 60_000
		delay := args[1].Long() - nowUptime
		if delay < 0 {
			delay = 0
		}
		sendMsg(self, m, delay)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "hasMessages", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			return vm.BoolVal(getHS(self).pending[args[0].Int()] > 0), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "hasCallbacks", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "handleMessage", "(Landroid/os/Message;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "removeMessages", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			hs := getHS(self)
			what := args[0].Int()
			delete(hs.pending, what)
			hs.cancelled[what] = hs.seq
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "removeCallbacks", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Handler;", "removeCallbacksAndMessages", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hs := getHS(self)
		for what := range hs.pending {
			hs.cancelled[what] = hs.seq
		}
		hs.pending = map[int32]int{}
		return vm.NullVal(), nil
	})

	// android.content.Intent, IntentFilter, SharedPreferences, PackageManager, Resources, AssetManager
	v.RegisterHostClass("Landroid/content/Intent;", "Ljava/lang/Object;")
	type intentData struct {
		action     string
		comp       string // target class descriptor
		data       string // URI string (e.g. ACTION_VIEW https://... or market://...)
		mimeType   string
		flags      int32
		categories []string
		extras     map[string]vm.Val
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
	v.RegisterNative("Landroid/content/Intent;", "getData", "()Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getIntent(self).data
		if d == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", d)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setComponent", "(Landroid/content/ComponentName;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			cls := v.GoString(args[0].Ref.GetField("cls").Ref)
			if cls != "" && !strings.HasPrefix(cls, "L") {
				cls = "L" + strings.ReplaceAll(cls, ".", "/") + ";"
			}
			getIntent(self).comp = cls
		}
		return vm.RefVal(self), nil
	})
	v.RegisterHostClass("Landroid/content/ComponentName;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/ComponentName;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("pkg", args[0])
		self.SetField("cls", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ComponentName;", "<init>", "(Landroid/content/Context;Ljava/lang/Class;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("pkg", vm.RefVal(v.NewString(e.PkgName)))
		clsName := ""
		if args[1].Ref != nil {
			if c, ok := args[1].Ref.Data.(*vm.Class); ok && c != nil {
				clsName = vm.DescriptorToClassName(c.Descriptor)
			}
		}
		self.SetField("cls", vm.RefVal(v.NewString(clsName)))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ComponentName;", "<init>", "(Landroid/content/Context;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("pkg", vm.RefVal(v.NewString(e.PkgName)))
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
	v.RegisterNative("Landroid/content/Intent;", "putParcelableArrayListExtra", "(Ljava/lang/String;Ljava/util/ArrayList;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).extras[v.GoString(args[0].Ref)] = args[1]
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getParcelableArrayListExtra", "(Ljava/lang/String;)Ljava/util/ArrayList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getIntent(self).extras[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putExtras", "(Landroid/os/Bundle;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			for k, val := range getBundle(args[0].Ref) {
				getIntent(self).extras[k] = val
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "hasExtra", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, exists := getIntent(self).extras[v.GoString(args[0].Ref)]
		return vm.BoolVal(exists), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getIntent(self).extras[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getStringArrayListExtra", "(Ljava/lang/String;)Ljava/util/ArrayList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return getIntent(self).extras[v.GoString(args[0].Ref)], nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putStringArrayListExtra", "(Ljava/lang/String;Ljava/util/ArrayList;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).extras[v.GoString(args[0].Ref)] = args[1]
		return vm.RefVal(self), nil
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
	v.RegisterNative("Landroid/content/Intent;", "getLongExtra", "(Ljava/lang/String;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getIntent(self).extras[v.GoString(args[0].Ref)]; ok {
			return vm.LongVal(val.Long()), nil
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
		getIntent(self).flags |= args[0].Int()
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setFlags", "(I)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).flags = args[0].Int()
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getFlags", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getIntent(self).flags), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setType", "(Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).mimeType = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getType", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mt := getIntent(self).mimeType
		if mt == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(mt)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "resolveTypeIfNeeded", "(Landroid/content/ContentResolver;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mt := getIntent(self).mimeType
		if mt == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(mt)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getScheme", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := getIntent(self).data
		if idx := strings.Index(d, ":"); idx > 0 {
			return vm.RefVal(v.NewString(d[:idx])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "addCategory", "(Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := getIntent(self)
		cat := v.GoString(args[0].Ref)
		for _, c := range id.categories {
			if c == cat {
				return vm.RefVal(self), nil
			}
		}
		id.categories = append(id.categories, cat)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getCategories", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cats := getIntent(self).categories
		if len(cats) == 0 {
			return vm.NullVal(), nil
		}
		items := make([]*vm.Object, len(cats))
		for i, c := range cats {
			items[i] = v.NewString(c)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: items})), nil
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
	v.RegisterNative("Landroid/content/SharedPreferences$Editor;", "putStringSet", "(Ljava/lang/String;Ljava/util/Set;)Landroid/content/SharedPreferences$Editor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		getPref(name)[v.GoString(args[0].Ref)] = args[1].Ref
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/SharedPreferences;", "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if val, ok := getPref(name)[v.GoString(args[0].Ref)].(*vm.Object); ok && val != nil {
			return vm.RefVal(val), nil
		}
		return args[1], nil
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

	uiModeVal := func() int32 {
		if e.HW != nil && !e.HW.IsDarkMode() {
			return 0x11 // UI_MODE_NIGHT_NO | UI_MODE_TYPE_NORMAL
		}
		return 0x21 // UI_MODE_NIGHT_YES | UI_MODE_TYPE_NORMAL
	}
	v.RegisterHostClass("Landroid/content/res/Configuration;", "Ljava/lang/Object;")
	cfgObj := v.NewObject("Landroid/content/res/Configuration;")
	cfgObj.SetField("orientation", vm.IntVal(1)) // PORTRAIT
	cfgObj.SetField("locale", vm.RefVal(v.GetStaticField("Ljava/util/Locale;", "US").Ref))
	cfgObj.SetField("screenWidthDp", vm.IntVal(390))
	cfgObj.SetField("screenHeightDp", vm.IntVal(844))
	cfgObj.SetField("smallestScreenWidthDp", vm.IntVal(390))
	cfgObj.SetField("densityDpi", vm.IntVal(440))
	cfgObj.SetField("uiMode", vm.IntVal(uiModeVal()))
	v.RegisterNative("Landroid/content/res/Configuration;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("orientation", vm.IntVal(1))
		self.SetField("locale", vm.RefVal(v.GetStaticField("Ljava/util/Locale;", "US").Ref))
		self.SetField("uiMode", vm.IntVal(uiModeVal()))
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
			self.CopyFieldsFrom(args[0].Ref)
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
			arr.Refs()[i] = v.NewString(n)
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
		cfgObj.SetField("uiMode", vm.IntVal(uiModeVal()))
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
	v.RegisterNative("Landroid/content/res/Resources;", "getDimension", "(I)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(16), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDimensionPixelSize", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(16), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getValue", "(ILandroid/util/TypedValue;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "updateConfiguration", "(Landroid/content/res/Configuration;Landroid/util/DisplayMetrics;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "openRawResource", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && e.ResTable != nil {
			id := uint32(args[0].Int())
			if ent, ok := e.ResTable.ByID[id]; ok {
				if ent.StrVal != "" {
					if data, ok2 := e.APKFiles[ent.StrVal]; ok2 {
						return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(data)})), nil
					}
				}
				if ent.Name != "" {
					for _, prefix := range []string{"res/raw/", "res/"} {
						for k, data := range e.APKFiles {
							if strings.HasPrefix(k, prefix) && (k == prefix+ent.Name || strings.HasPrefix(k, prefix+ent.Name+".")) {
								return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(data)})), nil
							}
						}
					}
				}
			}
		}
		return vm.NullVal(), v.NewThrowable("Landroid/content/res/Resources$NotFoundException;", "raw resource not found")
	})
	v.RegisterNative("Landroid/content/Context;", "isRestricted", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/Context;", "moveSharedPreferencesFrom", "(Landroid/content/Context;Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterHostClass("Landroid/content/UriMatcher;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/UriMatcher;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_code", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/UriMatcher;", "addURI", "(Ljava/lang/String;Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/UriMatcher;", "match", "(Landroid/net/Uri;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(-1), nil
	})

	// PackageManager & PackageInfo & ApplicationInfo
	v.RegisterHostClass("Landroid/content/pm/PackageManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/PackageInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ApplicationInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ActivityInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/ProviderInfo;", "Ljava/lang/Object;")
	e.registerPackageSignatureClasses()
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
	v.RegisterHostClass("Landroid/content/pm/ServiceInfo;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/PackageManager$NameNotFoundException;", "Ljava/lang/Exception;")
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getServiceInfo", "(Landroid/content/ComponentName;I)Landroid/content/pm/ServiceInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		si := v.NewObject("Landroid/content/pm/ServiceInfo;")
		md := map[string]vm.Val{}
		var wantCls string
		if cn := args[0].Ref; cn != nil {
			wantCls = v.GoString(cn.GetField("cls").Ref)
		}
		for _, s := range e.Services {
			if wantCls == "" || s.Name == wantCls {
				for k, val := range s.MetaData {
					md[k] = vm.RefVal(v.NewString(val))
				}
			}
		}
		b := v.NewObjectWithData("Landroid/os/Bundle;", md)
		si.SetField("metaData", vm.RefVal(b))
		si.SetField("name", vm.RefVal(v.NewString(wantCls)))
		si.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		return vm.RefVal(si), nil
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
	appInfo.SetField("uid", vm.IntVal(10214))
	appInfo.SetField("dataDir", vm.RefVal(v.NewString(e.VFS.DataDir)))
	v.RegisterNative("Landroid/content/Context;", "getPackageCodePath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("/data/app/" + e.PkgName + "/base.apk")), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getApplicationInfo", "()Landroid/content/pm/ApplicationInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		apkPath := "/data/app/" + e.PkgName + "/base.apk"
		appInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("processName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("uid", vm.IntVal(10214))
		appInfo.SetField("targetSdkVersion", vm.IntVal(34))
		appInfo.SetField("minSdkVersion", vm.IntVal(24))
		appInfo.SetField("enabled", vm.BoolVal(true))
		appInfo.SetField("dataDir", vm.RefVal(v.NewString(e.VFS.DataDir)))
		appInfo.SetField("sourceDir", vm.RefVal(v.NewString(apkPath)))
		appInfo.SetField("publicSourceDir", vm.RefVal(v.NewString(apkPath)))
		appInfo.SetField("nativeLibraryDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/lib/arm64")))
		return vm.RefVal(appInfo), nil
	})
	actInfo := v.NewObject("Landroid/content/pm/ActivityInfo;")
	actInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	actInfo.SetField("name", vm.RefVal(v.NewString(e.PkgName+".MainActivity")))
	actInfo.SetField("applicationInfo", vm.RefVal(appInfo))
	pkgInfo := v.NewObject("Landroid/content/pm/PackageInfo;")
	pkgInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	pkgInfo.SetField("versionName", vm.RefVal(v.NewString("0.4.7")))
	pkgInfo.SetField("versionCode", vm.IntVal(47))
	pkgInfo.SetField("applicationInfo", vm.RefVal(appInfo))
	isInstalledSystemPkg := func(pkg string) bool {
		switch pkg {
		case "android",
			"com.android.vending",
			"com.google.android.gms",
			"com.google.android.gsf",
			"com.google.android.webview",
			"com.android.chrome",
			"com.android.settings",
			"com.android.systemui",
			"com.android.providers.settings",
			"com.android.providers.media",
			"com.android.providers.downloads",
			"com.google.android.packageinstaller",
			"com.android.packageinstaller",
			"com.google.android.ext.services",
			"com.android.webview":
			return true
		}
		return false
	}
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		wantPkg := v.GoString(args[0].Ref)
		if wantPkg != "" && wantPkg != e.PkgName {
			if !isInstalledSystemPkg(wantPkg) {
				return vm.NullVal(), v.NewThrowable("Landroid/content/pm/PackageManager$NameNotFoundException;", wantPkg)
			}
			pi := v.NewObject("Landroid/content/pm/PackageInfo;")
			pi.SetField("packageName", vm.RefVal(v.NewString(wantPkg)))
			pi.SetField("versionName", vm.RefVal(v.NewString("41.2.21-31")))
			pi.SetField("versionCode", vm.IntVal(84122100))
			ai := v.NewObject("Landroid/content/pm/ApplicationInfo;")
			ai.SetField("packageName", vm.RefVal(v.NewString(wantPkg)))
			ai.SetField("uid", vm.IntVal(10088))
			ai.SetField("flags", vm.IntVal(1)) // FLAG_SYSTEM
			ai.SetField("enabled", vm.BoolVal(true))
			ai.SetField("sourceDir", vm.RefVal(v.NewString("/system/priv-app/"+wantPkg+"/base.apk")))
			ai.SetField("publicSourceDir", vm.RefVal(v.NewString("/system/priv-app/"+wantPkg+"/base.apk")))
			pi.SetField("applicationInfo", vm.RefVal(ai))
			return vm.RefVal(pi), nil
		}
		apkPath := "/data/app/" + e.PkgName + "/base.apk"
		pkgInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("processName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("uid", vm.IntVal(10214))
		appInfo.SetField("targetSdkVersion", vm.IntVal(34))
		appInfo.SetField("minSdkVersion", vm.IntVal(24))
		appInfo.SetField("enabled", vm.BoolVal(true))
		appInfo.SetField("dataDir", vm.RefVal(v.NewString(e.VFS.DataDir)))
		appInfo.SetField("sourceDir", vm.RefVal(v.NewString(apkPath)))
		appInfo.SetField("publicSourceDir", vm.RefVal(v.NewString(apkPath)))
		appInfo.SetField("nativeLibraryDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/lib/arm64")))
		if e.VersionName != "" {
			pkgInfo.SetField("versionName", vm.RefVal(v.NewString(e.VersionName)))
		}
		if e.VersionCode > 0 {
			pkgInfo.SetField("versionCode", vm.IntVal(e.VersionCode))
		}
		e.populatePackageSignatures(pkgInfo)
		return vm.RefVal(pkgInfo), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getApplicationInfo", "(Ljava/lang/String;I)Landroid/content/pm/ApplicationInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		wantPkg := v.GoString(args[0].Ref)
		if wantPkg != "" && wantPkg != e.PkgName {
			if !isInstalledSystemPkg(wantPkg) {
				return vm.NullVal(), v.NewThrowable("Landroid/content/pm/PackageManager$NameNotFoundException;", wantPkg)
			}
			ai := v.NewObject("Landroid/content/pm/ApplicationInfo;")
			ai.SetField("packageName", vm.RefVal(v.NewString(wantPkg)))
			ai.SetField("uid", vm.IntVal(10088))
			ai.SetField("flags", vm.IntVal(1))
			ai.SetField("enabled", vm.BoolVal(true))
			ai.SetField("sourceDir", vm.RefVal(v.NewString("/system/priv-app/"+wantPkg+"/base.apk")))
			ai.SetField("publicSourceDir", vm.RefVal(v.NewString("/system/priv-app/"+wantPkg+"/base.apk")))
			return vm.RefVal(ai), nil
		}
		apkPath := "/data/app/" + e.PkgName + "/base.apk"
		appInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("processName", vm.RefVal(v.NewString(e.PkgName)))
		appInfo.SetField("uid", vm.IntVal(10214))
		appInfo.SetField("targetSdkVersion", vm.IntVal(34))
		appInfo.SetField("minSdkVersion", vm.IntVal(24))
		appInfo.SetField("enabled", vm.BoolVal(true))
		appInfo.SetField("dataDir", vm.RefVal(v.NewString(e.VFS.DataDir)))
		appInfo.SetField("sourceDir", vm.RefVal(v.NewString(apkPath)))
		appInfo.SetField("publicSourceDir", vm.RefVal(v.NewString(apkPath)))
		appInfo.SetField("nativeLibraryDir", vm.RefVal(v.NewString("/data/app/"+e.PkgName+"/lib/arm64")))
		md := make(map[string]vm.Val, len(e.AppMetaData))
		for k, val := range e.AppMetaData {
			switch tv := val.(type) {
			case string:
				md[k] = vm.RefVal(v.NewString(tv))
			case int32:
				md[k] = vm.IntVal(tv)
			case bool:
				md[k] = vm.BoolVal(tv)
			}
		}
		appInfo.SetField("metaData", vm.RefVal(v.NewObjectWithData("Landroid/os/Bundle;", md)))
		return vm.RefVal(appInfo), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getActivityInfo", "(Landroid/content/ComponentName;I)Landroid/content/pm/ActivityInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		actInfo.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
		return vm.RefVal(actInfo), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "resolveActivity", "(Landroid/content/Intent;I)Landroid/content/pm/ResolveInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getApplicationLabel", "(Landroid/content/pm/ApplicationInfo;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageItemInfo;", "loadLabel", "(Landroid/content/pm/PackageManager;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if name := v.GoString(self.GetField("packageName").Ref); name != "" {
				return vm.RefVal(v.NewString(name)), nil
			}
		}
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/pm/ApplicationInfo;", "loadLabel", "(Landroid/content/pm/PackageManager;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if name := v.GoString(self.GetField("packageName").Ref); name != "" {
				return vm.RefVal(v.NewString(name)), nil
			}
		}
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "checkPermission", "(Ljava/lang/String;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil // PERMISSION_GRANTED
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "getComponentEnabledSetting", "(Landroid/content/ComponentName;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil // COMPONENT_ENABLED_STATE_DEFAULT
	})
	v.RegisterNative("Landroid/content/pm/PackageManager;", "setComponentEnabledSetting", "(Landroid/content/ComponentName;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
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
	type typedArrayState struct {
		attrs   []int64
		xmlByID map[uint32]dex.XMLAttr
		xmlByNm map[string]dex.XMLAttr
		indices []int
	}
	newTypedArray := func(args []vm.Val) *vm.Object {
		st := &typedArrayState{}
		var xmlAttrs map[string]dex.XMLAttr
		for _, a := range args {
			if a.Ref == nil {
				continue
			}
			if a.Ref.Ints() != nil && st.attrs == nil {
				st.attrs = a.Ref.Ints()
			} else if xm, ok := a.Ref.Data.(map[string]dex.XMLAttr); ok && xmlAttrs == nil {
				xmlAttrs = xm
			}
		}
		if len(xmlAttrs) > 0 {
			st.xmlByID = make(map[uint32]dex.XMLAttr, len(xmlAttrs))
			st.xmlByNm = xmlAttrs
			for _, xa := range xmlAttrs {
				if xa.ResID != 0 {
					st.xmlByID[xa.ResID] = xa
				}
			}
			for i, rawID := range st.attrs {
				id := uint32(rawID)
				if _, ok := st.xmlByID[id]; ok {
					st.indices = append(st.indices, i)
					continue
				}
				if e.ResTable != nil {
					if ent, ok := e.ResTable.ByID[id]; ok && ent.Name != "" {
						if _, ok2 := st.xmlByNm[ent.Name]; ok2 {
							st.indices = append(st.indices, i)
						}
					}
				}
			}
		}
		return v.NewObjectWithData("Landroid/content/res/TypedArray;", st)
	}
	typedAttrLookup := func(self *vm.Object, idx int) (uint32, string, dex.XMLAttr, bool) {
		st, _ := self.Data.(*typedArrayState)
		if st == nil || idx < 0 || idx >= len(st.attrs) {
			return 0, "", dex.XMLAttr{}, false
		}
		id := uint32(st.attrs[idx])
		name := ""
		if e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[id]; ok {
				name = ent.Name
			}
		}
		if xa, ok := st.xmlByID[id]; ok {
			return id, name, xa, true
		}
		if name != "" {
			if xa, ok := st.xmlByNm[name]; ok {
				return id, name, xa, true
			}
		}
		return id, name, dex.XMLAttr{}, false
	}
	v.RegisterNative("Landroid/content/res/TypedArray;", "hasValue", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id, name, _, found := typedAttrLookup(self, int(args[0].Int()))
		if found || name == "windowActionBar" || name == "windowNoTitle" || id == 0x01010056 {
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getBoolean", "(IZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id, name, xa, found := typedAttrLookup(self, int(args[0].Int()))
		if found {
			return vm.BoolVal(xa.Data != 0), nil
		}
		if name == "windowNoTitle" || id == 0x01010056 {
			return vm.BoolVal(true), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getInt", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			return vm.IntVal(int32(xa.Data)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getInteger", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			return vm.IntVal(int32(xa.Data)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getColor", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			if xa.DataType >= 0x1c && xa.DataType <= 0x1f {
				return vm.IntVal(int32(xa.Data)), nil
			}
			if xa.DataType == 0x01 && e.ResTable != nil {
				if ent, ok := e.ResTable.ByID[xa.Data]; ok && ent.DataType >= 0x1c && ent.DataType <= 0x1f {
					return vm.IntVal(int32(ent.Data)), nil
				}
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDimension", "(IF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDimensionPixelSize", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDimensionPixelOffset", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getResourceId", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found && xa.DataType == 0x01 && xa.Data != 0 {
			return vm.IntVal(int32(xa.Data)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getFloat", "(IF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return args[1], nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			if xa.RawValue != "" {
				return vm.RefVal(v.NewString(xa.RawValue)), nil
			}
			if xa.DataType == 0x01 && e.ResTable != nil {
				if ent, ok := e.ResTable.ByID[xa.Data]; ok && ent.StrVal != "" {
					return vm.RefVal(v.NewString(ent.StrVal)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getText", "(I)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			if xa.RawValue != "" {
				return vm.RefVal(v.NewString(xa.RawValue)), nil
			}
			if xa.DataType == 0x01 && e.ResTable != nil {
				if ent, ok := e.ResTable.ByID[xa.Data]; ok && ent.StrVal != "" {
					return vm.RefVal(v.NewString(ent.StrVal)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDrawable", "(I)Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "getColorStateList", "(I)Landroid/content/res/ColorStateList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := int32(-1)
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			if xa.DataType >= 0x1c && xa.DataType <= 0x1f {
				c = int32(xa.Data)
			}
		}
		o := v.NewObject("Landroid/content/res/ColorStateList;")
		o.SetField("_color", vm.IntVal(c))
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getResourceEntryName", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[uint32(args[0].Int())]; ok && ent.Name != "" {
				return vm.RefVal(v.NewString(ent.Name)), nil
			}
		}
		return vm.RefVal(v.NewString(fmt.Sprintf("res_%x", uint32(args[0].Int())))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getDrawable", "(I)Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := v.NewObject("Landroid/graphics/drawable/ColorDrawable;")
		if len(args) > 0 {
			d.SetField("_resId", args[0])
		}
		return vm.RefVal(d), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getResources", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(resObj), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getIndexCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*typedArrayState)
		if st == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(len(st.indices))), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getIndex", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*typedArrayState)
		i := int(args[0].Int())
		if st != nil && i >= 0 && i < len(st.indices) {
			return vm.IntVal(int32(st.indices[i])), nil
		}
		return vm.IntVal(0), nil
	})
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
	v.RegisterNative("Landroid/content/Context;", "getFileStreamPath", "(Ljava/lang/String;)Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", e.VFS.DataDir+"/files/"+name)), nil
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
	v.RegisterNative("Landroid/content/Context;", "getExternalFilesDirs", "(Ljava/lang/String;)[Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sub := v.GoString(args[0].Ref)
		p := e.VFS.DataDir + "/external_files"
		if sub != "" {
			p += "/" + sub
		}
		arr := v.NewArray("[Ljava/io/File;", 1)
		arr.Refs()[0] = v.NewObjectWithData("Ljava/io/File;", p)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getSharedPreferences", "(Ljava/lang/String;I)Landroid/content/SharedPreferences;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/SharedPreferences;", v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getMainLooper", "()Landroid/os/Looper;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainLooper), nil
	})
	v.RegisterHostClass("Landroid/os/WasmAnyMainExecutor;", "Ljava/lang/Object;", "Ljava/util/concurrent/Executor;")
	v.RegisterNative("Landroid/os/WasmAnyMainExecutor;", "execute", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			r := args[0].Ref
			v.PostMain(0, func() {
				_, exc := v.CallVirtual(r, "run", "()V")
				if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
					v.Log("[main-exec-exc] %s: %s", r.Class.Descriptor, v.FormatException(exc))
				}
			})
		}
		return vm.NullVal(), nil
	})
	mainExecutor := v.NewObject("Landroid/os/WasmAnyMainExecutor;")
	v.RegisterNative("Landroid/content/Context;", "getMainExecutor", "()Ljava/util/concurrent/Executor;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(mainExecutor), nil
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
	v.RegisterNative("Landroid/view/inputmethod/InputMethodManager;", "hideSoftInputFromWindow", "(Landroid/os/IBinder;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/inputmethod/InputMethodManager;", "showSoftInput", "(Landroid/view/View;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterHostClass("Landroid/support/v4/content/ContextCompat;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/support/v4/content/ContextCompat;", "checkSelfPermission", "(Landroid/content/Context;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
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
	// BroadcastReceiver & IntentFilter in-process delivery
	type bcastReg struct {
		receiver *vm.Object
		actions  map[string]bool
	}
	var bcastMu sync.Mutex
	type intentFilterData struct {
		actions    []string
		actionSet  map[string]bool
		categories []string
	}
	getFilter := func(o *vm.Object) *intentFilterData {
		if o == nil {
			return &intentFilterData{actionSet: map[string]bool{}}
		}
		if f, ok := o.Data.(*intentFilterData); ok && f != nil {
			return f
		}
		f := &intentFilterData{actionSet: map[string]bool{}}
		o.Data = f
		return f
	}
	addFilterAction := func(f *intentFilterData, act string) {
		if act != "" && !f.actionSet[act] {
			f.actionSet[act] = true
			f.actions = append(f.actions, act)
		}
	}
	var bcastRegs []bcastReg
	v.RegisterHostClass("Landroid/content/IntentFilter;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/IntentFilter;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := &intentFilterData{actionSet: map[string]bool{}}
		if len(args) >= 1 && args[0].Ref != nil {
			if src, ok := args[0].Ref.Data.(*intentFilterData); ok && src != nil {
				for _, a := range src.actions {
					addFilterAction(f, a)
				}
				f.categories = append(f.categories, src.categories...)
			} else {
				addFilterAction(f, v.GoString(args[0].Ref))
			}
		}
		self.Data = f
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "addAction", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addFilterAction(getFilter(self), v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "hasAction", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getFilter(self).actionSet[v.GoString(args[0].Ref)]), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "matchAction", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getFilter(self).actionSet[v.GoString(args[0].Ref)]), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "countActions", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getFilter(self).actions))), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "getAction", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := getFilter(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(f.actions) {
			return vm.RefVal(v.NewString(f.actions[idx])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "match", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Landroid/net/Uri;Ljava/util/Set;Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := getFilter(self)
		act := v.GoString(args[0].Ref)
		if act != "" && !f.actionSet[act] {
			return vm.IntVal(-3), nil // NO_MATCH_ACTION
		}
		return vm.IntVal(0x00100000), nil // MATCH_CATEGORY_EMPTY
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "addCategory", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := getFilter(self)
		f.categories = append(f.categories, v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "countCategories", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getFilter(self).categories))), nil
	})
	v.RegisterNative("Landroid/content/IntentFilter;", "getCategory", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		f := getFilter(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(f.categories) {
			return vm.RefVal(v.NewString(f.categories[idx])), nil
		}
		return vm.NullVal(), nil
	})
	for _, fm := range []string{"addDataScheme", "addDataAuthority", "addDataPath", "setPriority"} {
		v.RegisterNative("Landroid/content/IntentFilter;", fm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterHostClass("Landroid/content/BroadcastReceiver;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/BroadcastReceiver;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/Context;", "registerReceiver", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 && args[0].Ref != nil {
			acts := map[string]bool{}
			if args[1].Ref != nil {
				if f, ok := args[1].Ref.Data.(*intentFilterData); ok && f != nil {
					for k := range f.actionSet {
						acts[k] = true
					}
				}
			}
			bcastMu.Lock()
			bcastRegs = append(bcastRegs, bcastReg{receiver: args[0].Ref, actions: acts})
			bcastMu.Unlock()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Context;", "unregisterReceiver", "(Landroid/content/BroadcastReceiver;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bcastMu.Lock()
		out := bcastRegs[:0]
		for _, r := range bcastRegs {
			if r.receiver != args[0].Ref {
				out = append(out, r)
			}
		}
		bcastRegs = out
		bcastMu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Context;", "sendBroadcast", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 && args[0].Ref != nil {
			intent := args[0].Ref
			act := getIntent(intent).action
			bcastMu.Lock()
			regs := append([]bcastReg(nil), bcastRegs...)
			bcastMu.Unlock()
			for _, r := range regs {
				if len(r.actions) == 0 || r.actions[act] {
					rc := r.receiver
					v.PostMain(0, func() {
						_, _ = v.CallVirtual(rc, "onReceive", "(Landroid/content/Context;Landroid/content/Intent;)V", vm.RefVal(self), vm.RefVal(intent))
					})
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "requestPermissions", "([Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		perms := args[0].Ref
		reqCode := args[1]
		n := 0
		if perms != nil {
			n = perms.Len()
		}
		res := v.NewArray("[I", n)
		// 0 = PackageManager.PERMISSION_GRANTED
		v.PostMain(0, func() {
			_, _ = v.CallVirtual(self, "onRequestPermissionsResult", "(I[Ljava/lang/String;[I)V", reqCode, vm.RefVal(perms), vm.RefVal(res))
		})
		return vm.NullVal(), nil
	})
	for _, m := range []string{"getContentResolver", "getClassLoader"} {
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
		arr.Refs()[0] = v.NewObject("Landroid/view/Display;")
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/hardware/display/DisplayManager;", "getDisplay", "(I)Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/Display;")), nil
	})
	v.RegisterNative("Landroid/hardware/display/DisplayManager;", "registerDisplayListener", "(Landroid/hardware/display/DisplayManager$DisplayListener;Landroid/os/Handler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/hardware/display/DisplayManager;", "unregisterDisplayListener", "(Landroid/hardware/display/DisplayManager$DisplayListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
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
	v.RegisterNative("Landroid/graphics/Color;", "alpha", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32((uint32(args[0].Int()) >> 24) & 0xff)), nil
	})
	v.RegisterNative("Landroid/graphics/Color;", "red", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32((uint32(args[0].Int()) >> 16) & 0xff)), nil
	})
	v.RegisterNative("Landroid/graphics/Color;", "green", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32((uint32(args[0].Int()) >> 8) & 0xff)), nil
	})
	v.RegisterNative("Landroid/graphics/Color;", "blue", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(uint32(args[0].Int()) & 0xff)), nil
	})
	v.RegisterNative("Landroid/os/Process;", "getElapsedCpuTime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(150), nil
	})
	type b64OutState struct {
		out   *vm.Object
		flags int32
		buf   []byte
	}
	v.RegisterHostClass("Landroid/util/Base64OutputStream;", "Ljava/io/FilterOutputStream;")
	v.RegisterNative("Landroid/util/Base64OutputStream;", "<init>", "(Ljava/io/OutputStream;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &b64OutState{out: args[0].Ref, flags: args[1].Int()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/Base64OutputStream;", "<init>", "(Ljava/io/OutputStream;IZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &b64OutState{out: args[0].Ref, flags: args[1].Int()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/Base64OutputStream;", "write", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*b64OutState); ok {
			st.buf = append(st.buf, byte(args[0].Int()))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/Base64OutputStream;", "write", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*b64OutState); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			src := args[0].Ref.Bytes()
			if off >= 0 && ln > 0 && off+ln <= len(src) {
				for i := 0; i < ln; i++ {
					st.buf = append(st.buf, byte(src[off+i]))
				}
			}
		}
		return vm.NullVal(), nil
	})
	flushB64Out := func(v *vm.VM, st *b64OutState, closeOut bool) *vm.Object {
		if st == nil {
			return nil
		}
		if len(st.buf) > 0 && st.out != nil {
			enc := base64.StdEncoding
			if (st.flags & 8) != 0 { // URL_SAFE
				enc = base64.URLEncoding
			}
			if (st.flags & 1) != 0 { // NO_PADDING
				enc = enc.WithPadding(base64.NoPadding)
			}
			outStr := enc.EncodeToString(st.buf)
			st.buf = nil
			arr := v.NewByteArray([]byte(outStr))
			if _, exc := v.CallVirtual(st.out, "write", "([BII)V", vm.RefVal(arr), vm.IntVal(0), vm.IntVal(int32(len(outStr)))); exc != nil {
				return exc
			}
		}
		if closeOut && st.out != nil {
			_, exc := v.CallVirtual(st.out, "close", "()V")
			return exc
		}
		return nil
	}
	v.RegisterNative("Landroid/util/Base64OutputStream;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*b64OutState)
		return vm.NullVal(), flushB64Out(v, st, false)
	})
	v.RegisterNative("Landroid/util/Base64OutputStream;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*b64OutState)
		return vm.NullVal(), flushB64Out(v, st, true)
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

	// Settings$Secure / Settings$Global / Settings$System, TrafficStats, IntentFilter, ActivityManager, TelephonyManager
	v.RegisterHostClass("Landroid/net/TrafficStats;", "Ljava/lang/Object;")
	for _, tm := range []string{"setThreadStatsTag", "clearThreadStatsTag", "getThreadStatsTag", "tagSocket", "untagSocket", "tagDatagramSocket", "untagDatagramSocket", "incrementOperationCount"} {
		v.RegisterNative("Landroid/net/TrafficStats;", tm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(0), nil
		})
	}
	v.RegisterHostClass("Landroid/provider/Settings$Secure;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/provider/Settings$Global;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/provider/Settings$System;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/provider/Settings$Secure;", "getString", "(Landroid/content/ContentResolver;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if v.GoString(args[1].Ref) == "android_id" {
			return vm.RefVal(v.NewString("wasmany123456789")), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	for _, sc := range []string{"Landroid/provider/Settings$Secure;", "Landroid/provider/Settings$Global;", "Landroid/provider/Settings$System;"} {
		v.RegisterNative(sc, "getInt", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) >= 3 {
				return args[2], nil
			}
			return vm.IntVal(0), nil
		})
		v.RegisterNative(sc, "getLong", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) >= 3 {
				return args[2], nil
			}
			return vm.LongVal(0), nil
		})
		v.RegisterNative(sc, "getFloat", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) >= 3 {
				return args[2], nil
			}
			return vm.FloatVal(0), nil
		})
		if sc != "Landroid/provider/Settings$Secure;" {
			v.RegisterNative(sc, "getString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				return vm.RefVal(v.NewString("")), nil
			})
		}
	}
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
	v.RegisterNative("Landroid/app/ActivityManager;", "getHistoricalProcessExitReasons", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterHostClass("Landroid/telephony/TelephonyManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkOperator", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("310260")), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getSimOperator", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("310260")), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkOperatorName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("WasmAny Carrier")), nil
	})
	v.RegisterNative("Landroid/telephony/TelephonyManager;", "getNetworkType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(13), nil // LTE
	})

	// Application.attachBaseContext & ContextWrapper.attachBaseContext
	v.RegisterNative("Landroid/content/ContextWrapper;", "attachBaseContext", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("mBase", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Application;", "attachBaseContext", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("mBase", args[0])
		}
		return vm.NullVal(), nil
	})

	// android.os.Parcel, android.os.IBinder, android.os.ServiceManager (standard Binder IPC primitives)
	type parcelBuf struct {
		items []any
		pos   int
	}
	v.RegisterHostClass("Landroid/os/Parcel;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/Parcel;", "obtain", "()Landroid/os/Parcel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/os/Parcel;", &parcelBuf{})), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "recycle", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "writeInterfaceToken", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			pb.items = append(pb.items, v.GoString(args[0].Ref))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "writeString", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			pb.items = append(pb.items, v.GoString(args[0].Ref))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "writeInt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			pb.items = append(pb.items, args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "writeLong", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			pb.items = append(pb.items, args[0].Long())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "writeByte", "(B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			pb.items = append(pb.items, args[0].Int())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "writeBundle", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			pb.items = append(pb.items, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "marshall", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray([]byte{})), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "readException", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "readInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && pb.pos < len(pb.items) {
			it := pb.items[pb.pos]
			pb.pos++
			if iv, ok2 := it.(int32); ok2 {
				return vm.IntVal(iv), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "readLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && pb.pos < len(pb.items) {
			it := pb.items[pb.pos]
			pb.pos++
			if lv, ok2 := it.(int64); ok2 {
				return vm.LongVal(lv), nil
			}
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "readString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && pb.pos < len(pb.items) {
			it := pb.items[pb.pos]
			pb.pos++
			if sv, ok2 := it.(string); ok2 {
				return vm.RefVal(v.NewString(sv)), nil
			}
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/os/Parcel;", "setDataPosition", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if pb, ok := self.Data.(*parcelBuf); ok && len(args) > 0 {
			p := int(args[0].Int())
			if p < 0 {
				p = 0
			}
			pb.pos = p
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/os/IBinder;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/BinderProxy;", "Landroid/os/IBinder;")
	v.RegisterNative("Landroid/os/IBinder;", "transact", "(ILandroid/os/Parcel;Landroid/os/Parcel;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterHostClass("Landroid/os/ServiceManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/ServiceManager;", "getService", "(Ljava/lang/String;)Landroid/os/IBinder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		svc := ""
		if len(args) > 0 {
			svc = v.GoString(args[0].Ref)
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/os/BinderProxy;", svc)), nil
	})

	// android.os.AsyncTask
	v.RegisterHostClass("Landroid/os/AsyncTask$Status;", "Ljava/lang/Enum;")
	asyncPending := v.NewObject("Landroid/os/AsyncTask$Status;")
	asyncPending.SetField("name", vm.RefVal(v.NewString("PENDING")))
	asyncPending.SetField("ordinal", vm.IntVal(0))
	asyncRunning := v.NewObject("Landroid/os/AsyncTask$Status;")
	asyncRunning.SetField("name", vm.RefVal(v.NewString("RUNNING")))
	asyncRunning.SetField("ordinal", vm.IntVal(1))
	asyncFinished := v.NewObject("Landroid/os/AsyncTask$Status;")
	asyncFinished.SetField("name", vm.RefVal(v.NewString("FINISHED")))
	asyncFinished.SetField("ordinal", vm.IntVal(2))
	v.RegisterStaticField("Landroid/os/AsyncTask$Status;", "PENDING", "Landroid/os/AsyncTask$Status;", vm.RefVal(asyncPending))
	v.RegisterStaticField("Landroid/os/AsyncTask$Status;", "RUNNING", "Landroid/os/AsyncTask$Status;", vm.RefVal(asyncRunning))
	v.RegisterStaticField("Landroid/os/AsyncTask$Status;", "FINISHED", "Landroid/os/AsyncTask$Status;", vm.RefVal(asyncFinished))

	v.RegisterHostClass("Landroid/os/AsyncTask;", "Ljava/lang/Object;")
	asyncPoolExec := v.NewObject("Ljava/util/concurrent/ThreadPoolExecutor;")
	asyncSerialExec := v.NewObject("Ljava/util/concurrent/ThreadPoolExecutor;")
	v.RegisterStaticField("Landroid/os/AsyncTask;", "THREAD_POOL_EXECUTOR", "Ljava/util/concurrent/Executor;", vm.RefVal(asyncPoolExec))
	v.RegisterStaticField("Landroid/os/AsyncTask;", "SERIAL_EXECUTOR", "Ljava/util/concurrent/Executor;", vm.RefVal(asyncSerialExec))
	v.RegisterNative("Landroid/os/AsyncTask;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_status", vm.RefVal(asyncPending))
		self.SetField("_cancelled", vm.BoolVal(false))
		return vm.NullVal(), nil
	})
	for _, noop := range []string{"onPreExecute", "onPostExecute", "onProgressUpdate", "onCancelled"} {
		v.RegisterNative("Landroid/os/AsyncTask;", noop, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/os/AsyncTask;", "doInBackground", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	runAsyncTask := func(v *vm.VM, task *vm.Object, params vm.Val) {
		if task == nil {
			return
		}
		task.SetField("_status", vm.RefVal(asyncRunning))
		_, _ = v.CallVirtual(task, "onPreExecute", "()V")
		if params.Ref == nil {
			params = vm.RefVal(v.NewArray("[Ljava/lang/Object;", 0))
		}
		bgThread := v.NewObject("Ljava/lang/Thread;")
		bgThread.SetField("name", vm.RefVal(v.NewString("AsyncTask")))
		work := func() {
			prev := e.ActiveThread
			e.ActiveThread = bgThread
			res, exc := v.CallVirtual(task, "doInBackground", "([Ljava/lang/Object;)Ljava/lang/Object;", params)
			e.ActiveThread = prev
			if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
				v.Log("[asynctask-exc] %s.doInBackground: %s", task.Class.Descriptor, v.FormatException(exc))
			}
			task.SetField("_result", res)
			task.SetField("_done", vm.BoolVal(true))
			task.SetField("_status", vm.RefVal(asyncFinished))
			v.PostMain(0, func() {
				prevMain := e.ActiveThread
				e.ActiveThread = e.MainThread
				defer func() { e.ActiveThread = prevMain }()
				if task.GetField("_cancelled").Bool() {
					_, _ = v.CallVirtual(task, "onCancelled", "(Ljava/lang/Object;)V", res)
					_, _ = v.CallVirtual(task, "onCancelled", "()V")
				} else {
					_, exc2 := v.CallVirtual(task, "onPostExecute", "(Ljava/lang/Object;)V", res)
					if exc2 != nil {
						v.Log("[asynctask-exc] %s.onPostExecute: %s", task.Class.Descriptor, v.FormatException(exc2))
					}
				}
			})
		}
		if !v.SpawnThread(work) {
			v.PostBg(0, work)
		}
	}
	v.RegisterNative("Landroid/os/AsyncTask;", "execute", "([Ljava/lang/Object;)Landroid/os/AsyncTask;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var p vm.Val
		if len(args) > 0 {
			p = args[0]
		}
		runAsyncTask(v, self, p)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "execute", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			r := args[0].Ref
			work := func() { _, _ = v.CallVirtual(r, "run", "()V") }
			if !v.SpawnThread(work) {
				v.PostBg(0, work)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "executeOnExecutor", "(Ljava/util/concurrent/Executor;[Ljava/lang/Object;)Landroid/os/AsyncTask;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var p vm.Val
		if len(args) > 1 {
			p = args[1]
		}
		runAsyncTask(v, self, p)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "publishProgress", "([Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var p vm.Val
		if len(args) > 0 {
			p = args[0]
		}
		v.PostMain(0, func() {
			_, _ = v.CallVirtual(self, "onProgressUpdate", "([Ljava/lang/Object;)V", p)
		})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "cancel", "(Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_cancelled", vm.BoolVal(true))
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "isCancelled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_cancelled"), nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "getStatus", "()Landroid/os/AsyncTask$Status;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := self.GetField("_status")
		if st.Ref == nil {
			return vm.RefVal(asyncPending), nil
		}
		return st, nil
	})
	v.RegisterNative("Landroid/os/AsyncTask;", "get", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_result"), nil
	})

	// android.text.format.DateFormat
	v.RegisterHostClass("Landroid/text/format/DateFormat;", "Ljava/lang/Object;")
	formatAndroidDate := func(pattern string, t time.Time) string {
		r := strings.NewReplacer(
			"yyyy", "2006", "yy", "06",
			"MM", "01", "dd", "02",
			"HH", "15", "kk", "15", "hh", "03",
			"mm", "04", "ss", "05", "SSS", "000",
		)
		return t.Format(r.Replace(pattern))
	}
	v.RegisterNative("Landroid/text/format/DateFormat;", "format", "(Ljava/lang/CharSequence;Ljava/util/Date;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pat := v.GoString(args[0].Ref)
		t := time.Now()
		if len(args) > 1 && args[1].Ref != nil {
			ms := args[1].Ref.GetField("time").Long()
			if ms != 0 {
				t = time.UnixMilli(ms)
			}
		}
		return vm.RefVal(v.NewString(formatAndroidDate(pat, t))), nil
	})
	v.RegisterNative("Landroid/text/format/DateFormat;", "format", "(Ljava/lang/CharSequence;J)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pat := v.GoString(args[0].Ref)
		return vm.RefVal(v.NewString(formatAndroidDate(pat, time.UnixMilli(args[1].Long())))), nil
	})
	v.RegisterNative("Landroid/text/format/DateFormat;", "is24HourFormat", "(Landroid/content/Context;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})

	// android.animation.ValueAnimator & Animator
	noopAnim := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil }
	v.RegisterHostClass("Landroid/animation/Animator;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/animation/ValueAnimator;", "Landroid/animation/Animator;")
	v.RegisterNative("Landroid/animation/ValueAnimator;", "areAnimatorsEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "setRepeatCount", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("repeatCount", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "getRepeatCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("repeatCount"), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "setDuration", "(J)Landroid/animation/ValueAnimator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("duration", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "setStartDelay", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("startDelay", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "setInterpolator", "(Landroid/animation/TimeInterpolator;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("interpolator", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "end", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "cancel", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "isRunning", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "isStarted", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "addUpdateListener", "(Landroid/animation/ValueAnimator$AnimatorUpdateListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "removeUpdateListener", "(Landroid/animation/ValueAnimator$AnimatorUpdateListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "removeAllUpdateListeners", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "addListener", "(Landroid/animation/Animator$AnimatorListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "removeListener", "(Landroid/animation/Animator$AnimatorListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "removeAllListeners", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "ofFloat", "([F)Landroid/animation/ValueAnimator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/animation/ValueAnimator;")), nil
	})
	v.RegisterNative("Landroid/animation/ValueAnimator;", "ofInt", "([I)Landroid/animation/ValueAnimator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/animation/ValueAnimator;")), nil
	})
	v.RegisterNative("Landroid/animation/Animator;", "start", "()V", noopAnim)
	v.RegisterNative("Landroid/animation/Animator;", "end", "()V", noopAnim)
	v.RegisterNative("Landroid/animation/Animator;", "cancel", "()V", noopAnim)
	v.RegisterNative("Landroid/animation/Animator;", "setDuration", "(J)Landroid/animation/Animator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/animation/Animator;", "addListener", "(Landroid/animation/Animator$AnimatorListener;)V", noopAnim)
	v.RegisterNative("Landroid/animation/Animator;", "removeListener", "(Landroid/animation/Animator$AnimatorListener;)V", noopAnim)
	v.RegisterHostClass("Landroid/animation/ObjectAnimator;", "Landroid/animation/ValueAnimator;")
	v.RegisterHostClass("Landroid/animation/TimeAnimator;", "Landroid/animation/ValueAnimator;")
	v.RegisterNative("Landroid/animation/ObjectAnimator;", "ofFloat", "(Ljava/lang/Object;Landroid/util/Property;[F)Landroid/animation/ObjectAnimator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/animation/ObjectAnimator;")), nil
	})
	v.RegisterNative("Landroid/animation/ObjectAnimator;", "ofInt", "(Ljava/lang/Object;Landroid/util/Property;[I)Landroid/animation/ObjectAnimator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/animation/ObjectAnimator;")), nil
	})

	e.registerActivityThreadAndDexLoaders()

	// Suppress fmt unused warning
	_ = fmt.Sprint
}
