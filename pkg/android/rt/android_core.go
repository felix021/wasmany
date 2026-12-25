package rt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"math"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type intentData struct {
	action       string
	comp         string // target class descriptor
	componentPkg string
	data         string // URI string (e.g. ACTION_VIEW https://... or market://...)
	mimeType     string
	flags        int32
	categories   []string
	extras       map[string]vm.Val
	selector     *vm.Object
	clipData     *vm.Object
	sourceBounds *vm.Object
}

func (id *intentData) clone() *intentData {
	cp := &intentData{
		action:       id.action,
		comp:         id.comp,
		componentPkg: id.componentPkg,
		data:         id.data,
		mimeType:     id.mimeType,
		flags:        id.flags,
		categories:   append([]string(nil), id.categories...),
		extras:       make(map[string]vm.Val, len(id.extras)),
		selector:     id.selector,
		clipData:     id.clipData,
		sourceBounds: id.sourceBounds,
	}
	for k, v := range id.extras {
		cp.extras[k] = v
	}
	return cp
}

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
	sparseSortedKeys := func(self *vm.Object) (map[int32]*vm.Object, []int32) {
		m, _ := self.Data.(map[int32]*vm.Object)
		if len(m) == 0 {
			return m, nil
		}
		keys := make([]int32, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		return m, keys
	}
	v.RegisterNative("Landroid/util/SparseArray;", "keyAt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, keys := sparseSortedKeys(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(keys) {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("index=%d size=%d", idx, len(keys)))
		}
		return vm.IntVal(keys[idx]), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "valueAt", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, keys := sparseSortedKeys(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(keys) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("index=%d size=%d", idx, len(keys)))
		}
		return vm.RefVal(m[keys[idx]]), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "setValueAt", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, keys := sparseSortedKeys(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(keys) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("index=%d size=%d", idx, len(keys)))
		}
		m[keys[idx]] = args[1].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "removeAt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, keys := sparseSortedKeys(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(keys) {
			delete(m, keys[idx])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "indexOfKey", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, keys := sparseSortedKeys(self)
		want := args[0].Int()
		i := sort.Search(len(keys), func(i int) bool { return keys[i] >= want })
		if i < len(keys) && keys[i] == want {
			return vm.IntVal(int32(i)), nil
		}
		return vm.IntVal(^int32(i)), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "indexOfValue", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, keys := sparseSortedKeys(self)
		for i, k := range keys {
			if m[k] == args[0].Ref {
				return vm.IntVal(int32(i)), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Landroid/util/SparseArray;", "clone", "()Landroid/util/SparseArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m, _ := self.Data.(map[int32]*vm.Object)
		cp := make(map[int32]*vm.Object, len(m))
		for k, val := range m {
			cp[k] = val
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/util/SparseArray;", cp)), nil
	})
	registerSparseIntArray(v)
	e.registerTypedValues()
	registerTextRanges(v)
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
	v.RegisterHostInterface("Landroid/text/Editable;", "Ljava/lang/CharSequence;", "Ljava/lang/Appendable;")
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
	v.RegisterNative("Landroid/net/Uri;", "getAuthority", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			return vm.RefVal(v.NewString(u.Host)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getEncodedPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil {
			return vm.RefVal(v.NewString(u.EscapedPath())), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getEncodedQuery", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil && u.RawQuery != "" {
			return vm.RefVal(v.NewString(u.RawQuery)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/Uri;", "getFragment", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		if u, err := url.Parse(raw); err == nil && u.Fragment != "" {
			return vm.RefVal(v.NewString(u.Fragment)), nil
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
	const uriBuilderClass = "Landroid/net/Uri$Builder;"
	v.RegisterHostClass(uriBuilderClass, "Ljava/lang/Object;")
	v.RegisterNative(uriBuilderClass, "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &url.URL{}
		return vm.NullVal(), nil
	})
	getURIBuilder := func(o *vm.Object) *url.URL {
		u, ok := o.Data.(*url.URL)
		if !ok || u == nil {
			u = &url.URL{}
			o.Data = u
		}
		return u
	}
	v.RegisterNative("Landroid/net/Uri;", "buildUpon", "()"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw, _ := self.Data.(string)
		u, err := url.Parse(raw)
		if err != nil {
			u = &url.URL{}
		}
		return vm.RefVal(v.NewObjectWithData(uriBuilderClass, u)), nil
	})
	v.RegisterNative(uriBuilderClass, "scheme", "(Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getURIBuilder(self).Scheme = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	for _, method := range []string{"authority", "encodedAuthority"} {
		v.RegisterNative(uriBuilderClass, method, "(Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := getURIBuilder(self)
			u.Host, u.User = v.GoString(args[0].Ref), nil
			return vm.RefVal(self), nil
		})
	}
	setEncodedURIPath := func(u *url.URL, encoded string) {
		decoded, err := url.PathUnescape(encoded)
		if err != nil {
			u.Path, u.RawPath = encoded, ""
		} else {
			u.Path, u.RawPath = decoded, encoded
		}
	}
	v.RegisterNative(uriBuilderClass, "path", "(Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := getURIBuilder(self)
		u.Path, u.RawPath = v.GoString(args[0].Ref), ""
		return vm.RefVal(self), nil
	})
	v.RegisterNative(uriBuilderClass, "encodedPath", "(Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		setEncodedURIPath(getURIBuilder(self), v.GoString(args[0].Ref))
		return vm.RefVal(self), nil
	})
	for _, method := range []string{"appendPath", "appendEncodedPath"} {
		v.RegisterNative(uriBuilderClass, method, "(Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := getURIBuilder(self)
			segment := v.GoString(args[0].Ref)
			if method == "appendPath" {
				segment = url.PathEscape(segment)
			} else {
				segment = strings.TrimPrefix(segment, "/")
			}
			setEncodedURIPath(u, strings.TrimRight(u.EscapedPath(), "/")+"/"+segment)
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative(uriBuilderClass, "appendQueryParameter", "(Ljava/lang/String;Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := getURIBuilder(self)
		if u.RawQuery != "" {
			u.RawQuery += "&"
		}
		u.RawQuery += url.QueryEscape(v.GoString(args[0].Ref)) + "=" + url.QueryEscape(v.GoString(args[1].Ref))
		return vm.RefVal(self), nil
	})
	v.RegisterNative(uriBuilderClass, "clearQuery", "()"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := getURIBuilder(self)
		u.RawQuery, u.ForceQuery = "", false
		return vm.RefVal(self), nil
	})
	v.RegisterNative(uriBuilderClass, "fragment", "(Ljava/lang/String;)"+uriBuilderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := getURIBuilder(self)
		u.Fragment, u.RawFragment = v.GoString(args[0].Ref), ""
		return vm.RefVal(self), nil
	})
	v.RegisterNative(uriBuilderClass, "build", "()Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", getURIBuilder(self).String())), nil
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
	e.registerThreadClock()
	v.RegisterNative("Landroid/os/SystemClock;", "elapsedRealtime", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Since(e.StartTime).Milliseconds() + 60_000), nil
	})
	v.RegisterNative("Landroid/os/SystemClock;", "uptimeMillis", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(time.Since(e.StartTime).Milliseconds() + 60_000), nil
	})

	v.RegisterHostClass("Landroid/os/Environment;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/os/Environment;", "MEDIA_MOUNTED", "Ljava/lang/String;", vm.RefVal(v.NewString("mounted")))
	for key, dir := range map[string]string{"DCIM": "DCIM", "PICTURES": "Pictures", "MOVIES": "Movies", "MUSIC": "Music", "DOWNLOADS": "Download", "DOCUMENTS": "Documents", "ALARMS": "Alarms", "NOTIFICATIONS": "Notifications", "PODCASTS": "Podcasts", "RINGTONES": "Ringtones"} {
		v.RegisterStaticField("Landroid/os/Environment;", "DIRECTORY_"+key, "Ljava/lang/String;", vm.RefVal(v.NewString(dir)))
	}
	v.RegisterNative("Landroid/os/Environment;", "getExternalStoragePublicDirectory", "(Ljava/lang/String;)Ljava/io/File;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/io/File;", "/storage/emulated/0"+path.Clean("/"+v.GoString(args[0].Ref)))), nil
	})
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

	e.registerBundles()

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
	intentURI := func(uri *vm.Object) string {
		if uri != nil {
			if s, ok := uri.Data.(string); ok {
				return s
			}
			return v.GoString(uri)
		}
		return ""
	}
	v.RegisterNative("Landroid/content/Intent;", "setData", "(Landroid/net/Uri;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			getIntent(self).data = intentURI(args[0].Ref)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setDataAndType", "(Landroid/net/Uri;Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		intent := getIntent(self)
		intent.data = intentURI(args[0].Ref)
		intent.mimeType = v.GoString(args[1].Ref)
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
			id := getIntent(self)
			id.comp, id.componentPkg = cls, v.GoString(args[0].Ref.GetField("pkg").Ref)
		} else {
			id := getIntent(self)
			id.comp, id.componentPkg = "", ""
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
		if pkg := self.GetField("pkg"); pkg.Ref != nil {
			return pkg, nil
		}
		return vm.RefVal(v.NewString(e.PkgName)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getComponent", "()Landroid/content/ComponentName;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := getIntent(self)
		if id.comp == "" {
			return vm.NullVal(), nil
		}
		cn := v.NewObject("Landroid/content/ComponentName;")
		if id.componentPkg != "" {
			cn.SetField("pkg", vm.RefVal(v.NewString(id.componentPkg)))
		}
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
				id := getIntent(self)
				id.comp, id.componentPkg = c.Descriptor, e.PkgName
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setClassName", "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := getIntent(self)
		id.comp, id.componentPkg = vm.ClassNameToDescriptor(v.GoString(args[1].Ref)), v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setClassName", "(Landroid/content/Context;Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := getIntent(self)
		id.comp, id.componentPkg = vm.ClassNameToDescriptor(v.GoString(args[1].Ref)), e.PkgName
		return vm.RefVal(self), nil
	})
	for _, primitive := range bundlePrimitives {
		v.RegisterNative("Landroid/content/Intent;", "putExtra", "(Ljava/lang/String;"+primitive.kind+")Landroid/content/Intent;",
			func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				getIntent(self).extras[v.GoString(args[0].Ref)] = vm.RefVal(vm.BoxValue(v, primitive.kind, args[1]))
				return vm.RefVal(self), nil
			})
		v.RegisterNative("Landroid/content/Intent;", "get"+primitive.name+"Extra", "(Ljava/lang/String;"+primitive.kind+")"+primitive.kind,
			func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				if val, ok := getIntent(self).extras[v.GoString(args[0].Ref)]; ok {
					if val.Ref == nil {
						return val, nil
					}
					if val.Ref.Class.Descriptor == primitive.box {
						return vm.UnboxValue(primitive.kind, val.Ref), nil
					}
				}
				return args[1], nil
			})
	}
	v.RegisterNative("Landroid/content/Intent;", "putExtra", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			k := v.GoString(args[0].Ref)
			getIntent(self).extras[k] = bundleWrapRef(args[1])
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putParcelableArrayListExtra", "(Ljava/lang/String;Ljava/util/ArrayList;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).extras[v.GoString(args[0].Ref)] = bundleWrapRef(args[1])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getParcelableArrayListExtra", "(Ljava/lang/String;)Ljava/util/ArrayList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := bundleUnwrapVal(getIntent(self).extras[v.GoString(args[0].Ref)])
		if val.Ref != nil && !v.IsAssignableFrom(val.Ref.Class, v.ResolveClass("Ljava/util/ArrayList;")) {
			return vm.NullVal(), nil
		}
		return val, nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putExtras", "(Landroid/os/Bundle;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			for k, val := range bundleValues(args[0].Ref) {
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
		val := bundleUnwrapVal(getIntent(self).extras[v.GoString(args[0].Ref)])
		if val.Ref != nil && val.Ref.Class.Descriptor != "Ljava/lang/String;" {
			return vm.NullVal(), nil
		}
		return val, nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getBundleExtra", "(Ljava/lang/String;)Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := bundleUnwrapVal(getIntent(self).extras[v.GoString(args[0].Ref)])
		if val.Ref == nil || !v.IsAssignableFrom(val.Ref.Class, v.ResolveClass(bundleClass)) {
			return vm.NullVal(), nil
		}
		return val, nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getStringArrayListExtra", "(Ljava/lang/String;)Ljava/util/ArrayList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val := bundleUnwrapVal(getIntent(self).extras[v.GoString(args[0].Ref)])
		if val.Ref != nil && !v.IsAssignableFrom(val.Ref.Class, v.ResolveClass("Ljava/util/ArrayList;")) {
			return vm.NullVal(), nil
		}
		return val, nil
	})
	v.RegisterNative("Landroid/content/Intent;", "putStringArrayListExtra", "(Ljava/lang/String;Ljava/util/ArrayList;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).extras[v.GoString(args[0].Ref)] = bundleWrapRef(args[1])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getSerializableExtra", "(Ljava/lang/String;)Ljava/io/Serializable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return bundleUnwrapVal(getIntent(self).extras[v.GoString(args[0].Ref)]), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getParcelableExtra", "(Ljava/lang/String;)Landroid/os/Parcelable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return bundleUnwrapVal(getIntent(self).extras[v.GoString(args[0].Ref)]), nil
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
		act := getIntent(self).action
		if act == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(act)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "<init>", "(Landroid/content/Intent;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.Data = getIntent(args[0].Ref).clone()
		} else {
			self.Data = &intentData{extras: map[string]vm.Val{}}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "<init>", "(Ljava/lang/String;Landroid/net/Uri;Landroid/content/Context;Ljava/lang/Class;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := &intentData{action: v.GoString(args[0].Ref), data: intentURI(args[1].Ref), extras: map[string]vm.Val{}}
		if args[3].Ref != nil {
			if cls, ok := args[3].Ref.Data.(*vm.Class); ok && cls != nil {
				id.comp = cls.Descriptor
				id.componentPkg = e.PkgName
			}
		}
		self.Data = id
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "clone", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/content/Intent;", getIntent(self).clone())), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "cloneFilter", "()Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cp := getIntent(self).clone()
		cp.extras = map[string]vm.Val{}
		return vm.RefVal(v.NewObjectWithData("Landroid/content/Intent;", cp)), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setExtrasClassLoader", "(Ljava/lang/ClassLoader;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setSelector", "(Landroid/content/Intent;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).selector = args[0].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getSelector", "()Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getIntent(self).selector), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setClipData", "(Landroid/content/ClipData;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).clipData = args[0].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getClipData", "()Landroid/content/ClipData;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getIntent(self).clipData), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "setSourceBounds", "(Landroid/graphics/Rect;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getIntent(self).sourceBounds = args[0].Ref
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getSourceBounds", "()Landroid/graphics/Rect;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getIntent(self).sourceBounds), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "removeExtra", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(getIntent(self).extras, v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "replaceExtras", "(Landroid/os/Bundle;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := getIntent(self)
		id.extras = map[string]vm.Val{}
		if args[0].Ref != nil {
			if m, ok := args[0].Ref.Data.(map[string]vm.Val); ok {
				for k, val := range m {
					id.extras[k] = val
				}
			}
		}
		return vm.RefVal(self), nil
	})

	// SharedPreferences
	v.RegisterHostClass("Landroid/content/SharedPreferences;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/SharedPreferences$Editor;", "Ljava/lang/Object;")
	getPref := func(name string) map[string]any {
		return e.sharedPreferenceMap(name)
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
			if n, ok2 := val.(int32); ok2 {
				return vm.IntVal(n), nil
			}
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
			case []string:
				vo = e.stringSet(x)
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
	e.registerPreferenceEditor()
	v.RegisterNative("Landroid/content/SharedPreferences;", "getStringSet", "(Ljava/lang/String;Ljava/util/Set;)Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, _ := self.Data.(string)
		if values, ok := getPref(name)[v.GoString(args[0].Ref)].([]string); ok {
			return vm.RefVal(e.stringSet(values)), nil
		}
		return args[1], nil
	})

	// Resources & AssetManager & Configuration & PackageManager
	defaultLocaleList := registerLocaleList(v)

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
	v.RegisterNative("Landroid/content/res/Configuration;", "<init>", "(Landroid/content/res/Configuration;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.CopyFieldsFrom(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "getLocales", "()Landroid/os/LocaleList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ll := self.GetField("_locales").Ref; ll != nil {
			return vm.RefVal(ll), nil
		}
		return vm.RefVal(defaultLocaleList()), nil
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
	v.RegisterNative("Landroid/content/res/AssetManager;", "open", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", "")
		}
		p := "assets/" + strings.TrimLeft(v.GoString(args[0].Ref), "/")
		b, ok := e.ReadAPKEntry(p)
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
		e.ForEachAPKEntryName(func(k string) {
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
		})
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
		if cfg := self.GetField("_configuration").Ref; cfg != nil {
			return vm.RefVal(cfg), nil
		}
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
		if color, ok := e.resourceColorForMode(uint32(args[0].Int()), e.resourcesDark(self)); ok {
			return vm.IntVal(int32(color)), nil
		}
		return vm.IntVal(-0x00F38F07), nil
	})
	coerceResEntryString := func(self *vm.Object, id uint32) (string, bool) {
		dark := e.resourcesDark(self)
		for hops := 0; hops < 8; hops++ {
			ent, ok := e.ResTable.Lookup(id, dark)
			if !ok {
				return "", false
			}
			if ent.StrVal != "" {
				return ent.StrVal, true
			}
			switch ent.DataType {
			case 0x01:
				if ent.Data == 0 || ent.Data == id {
					return "", false
				}
				id = ent.Data
				continue
			case 0x03:
				return "", true
			case 0x04:
				return strconv.FormatFloat(float64(math.Float32frombits(ent.Data)), 'g', -1, 32), true
			case 0x05:
				units := [6]string{"px", "dip", "sp", "pt", "in", "mm"}
				u := int(ent.Data & 0xf)
				suf := "px"
				if u >= 0 && u < len(units) {
					suf = units[u]
				}
				return strconv.FormatFloat(complexValue(ent.Data), 'f', -1, 32) + suf, true
			case 0x06:
				suf := "%"
				if (ent.Data & 0xf) == 1 {
					suf = "%p"
				}
				return strconv.FormatFloat(complexValue(ent.Data)*100.0, 'f', -1, 32) + suf, true
			case 0x10:
				return strconv.FormatInt(int64(int32(ent.Data)), 10), true
			case 0x11:
				return fmt.Sprintf("0x%x", ent.Data), true
			case 0x12:
				if ent.Data != 0 {
					return "true", true
				}
				return "false", true
			default:
				if ent.DataType >= 0x1c && ent.DataType <= 0x1f {
					return fmt.Sprintf("#%08x", ent.Data), true
				}
				return "", false
			}
		}
		return "", false
	}
	v.RegisterNative("Landroid/content/res/Resources;", "getString", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && e.ResTable != nil {
			id := uint32(args[0].Int())
			if s, ok := coerceResEntryString(self, id); ok {
				strObj := v.NewString(s)
				if len(args) >= 2 && args[1].Ref != nil {
					if fm := v.LookupDirectOrStatic("Ljava/lang/String;", "format", "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;"); fm != nil {
						if formatted, exc := v.ExecMethod(fm, nil, []vm.Val{vm.RefVal(strObj), args[1]}); exc == nil && formatted.Ref != nil {
							return formatted, nil
						}
					}
				}
				return vm.RefVal(strObj), nil
			}
			v.Log("[res] getString(0x%x) MISS", id)
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getText", "(I)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "getString", "(I)Ljava/lang/String;", args[0])
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getText", "(ILjava/lang/CharSequence;)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.ResTable != nil {
			if s, ok := coerceResEntryString(self, uint32(args[0].Int())); ok {
				return vm.RefVal(v.NewString(s)), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDrawable", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.resourceDrawable(uint32(args[0].Int()))), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDimension", "(I)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := e.dimension(dex.XMLAttr{DataType: 1, Data: uint32(args[0].Int())}); ok {
			return vm.FloatVal(float32(n)), nil
		}
		return vm.FloatVal(16), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getDimensionPixelSize", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := e.dimension(dex.XMLAttr{DataType: 1, Data: uint32(args[0].Int())}); ok {
			return vm.IntVal(pixelSize(n)), nil
		}
		return vm.IntVal(16), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getValue", "(ILandroid/util/TypedValue;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.resolveValue(nil, dex.ResEntry{DataType: 1, Data: uint32(args[0].Int())}, args[1].Ref, args[2].Bool(), e.resourcesDark(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "updateConfiguration", "(Landroid/content/res/Configuration;Landroid/util/DisplayMetrics;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if src := args[0].Ref; src != nil {
			cfg := self.GetField("_configuration").Ref
			if cfg == nil {
				cfg = v.NewObject("Landroid/content/res/Configuration;")
				self.SetField("_configuration", vm.RefVal(cfg))
			}
			cfg.CopyFieldsFrom(src)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "openRawResource", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && e.ResTable != nil {
			id := uint32(args[0].Int())
			if ent, ok := e.ResTable.Lookup(id, e.resourcesDark(self)); ok {
				if ent.StrVal != "" {
					if data, ok2 := e.ReadAPKEntry(ent.StrVal); ok2 {
						return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(data)})), nil
					}
				}
				if ent.Name != "" {
					var match string
					for _, prefix := range []string{"res/raw/", "res/"} {
						e.ForEachAPKEntryName(func(k string) {
							if match == "" && strings.HasPrefix(k, prefix) && (k == prefix+ent.Name || strings.HasPrefix(k, prefix+ent.Name+".")) {
								match = k
							}
						})
						if match != "" {
							if data, ok2 := e.ReadAPKEntry(match); ok2 {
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
	v.RegisterNative("Landroid/content/Context;", "getPackageCodePath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("/data/app/" + e.PkgName + "/base.apk")), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getApplicationInfo", "()Landroid/content/pm/ApplicationInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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
			e.populatePackageSignatures(pi)
			return vm.RefVal(pi), nil
		}
		pkgInfo.SetField("packageName", appInfo.GetField("packageName"))
		if e.VersionName != "" {
			pkgInfo.SetField("versionName", vm.RefVal(v.NewString(e.VersionName)))
		}
		if e.VersionCode > 0 {
			pkgInfo.SetField("versionCode", vm.IntVal(e.VersionCode))
		}
		e.populatePackageSignatures(pkgInfo)
		return vm.RefVal(pkgInfo), nil
	})
	for _, arg := range []string{"Ljava/lang/String;", "Landroid/content/pm/ApplicationInfo;"} {
		v.RegisterNative("Landroid/content/pm/PackageManager;", "getResourcesForApplication", "("+arg+")Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			pkg := args[0].Ref
			if arg == "Landroid/content/pm/ApplicationInfo;" && pkg != nil {
				pkg = pkg.GetField("packageName").Ref
			}
			name := v.GoString(pkg)
			if name != e.PkgName && !isInstalledSystemPkg(name) {
				return vm.NullVal(), v.NewThrowable("Landroid/content/pm/PackageManager$NameNotFoundException;", name)
			}
			return vm.RefVal(resObj), nil
		})
	}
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

	v.RegisterNative("Ljava/util/BitSet;", "valueOf", "([B)Ljava/util/BitSet;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bs := v.NewObject("Ljava/util/BitSet;")
		bits := make(map[int]bool)
		if len(args) > 0 && args[0].Ref != nil {
			for bi, b := range args[0].Ref.Bytes() {
				for bit := 0; bit < 8; bit++ {
					if (b & (1 << uint(bit))) != 0 {
						bits[bi*8+bit] = true
					}
				}
			}
		}
		bs.Data = bits
		return vm.RefVal(bs), nil
	})
	// android.content.Context, ContextWrapper & ContextThemeWrapper
	v.RegisterHostClass("Landroid/content/Context;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/ContextWrapper;", "Landroid/content/Context;")
	v.RegisterHostClass("Landroid/view/ContextThemeWrapper;", "Landroid/content/ContextWrapper;")
	v.RegisterNative("Landroid/content/ContextWrapper;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("mBase", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ContextThemeWrapper;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("mBase", args[0])
		}
		if self != nil && len(args) > 1 {
			self.SetField("mThemeResource", args[1])
		}
		return vm.NullVal(), nil
	})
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
	e.registerThemes()
	type typedArrayState struct {
		attrs          []int64
		xmlByID        map[uint32]dex.XMLAttr
		xmlByNm        map[string]dex.XMLAttr
		indices        []int
		noTitleIdxPlus int
	}
	newTypedArray := func(ctxOrTheme *vm.Object, args []vm.Val) *vm.Object {
		st := &typedArrayState{}
		var xmlAttrs map[string]dex.XMLAttr
		hasAttrSet := false
		for _, a := range args {
			if a.Ref == nil {
				continue
			}
			if a.Ref.Ints() != nil && st.attrs == nil {
				st.attrs = a.Ref.Ints()
			} else if !hasAttrSet {
				xmlAttrs = currentAttributes(a.Ref)
				hasAttrSet = true
			}
		}
		if len(xmlAttrs) > 0 {
			xmlAttrs = e.expandStyledAttrs(ctxOrTheme, xmlAttrs)
		}
		var defStyleAttr, defStyleRes uint32
		if len(args) == 2 && args[0].Ref == nil && args[0].Int() != 0 {
			defStyleRes = uint32(args[0].Int())
		} else if len(args) >= 4 {
			defStyleAttr = uint32(args[2].Int())
			defStyleRes = uint32(args[3].Int())
		}
		if (defStyleAttr != 0 || defStyleRes != 0) && e.ResTable != nil {
			tObj := e.contextTheme(ctxOrTheme)
			th := themeOf(tObj)
			night := e.displayDark()
			if tObj != nil {
				night = e.resourcesDark(tObj.GetField("_resources").Ref)
			}
			sID := defStyleRes
			if defStyleAttr != 0 && len(th) > 0 {
				if it, ok := th[defStyleAttr]; ok && it.Data != 0 {
					rDT, resolvedID, _ := resolveThemeAttrChain(th, it.DataType, it.Data, it.StrVal)
					if (rDT == 1 || rDT == 0) && resolvedID != 0 {
						sID = resolvedID
					}
				}
			}
			if sID != 0 {
				vals := themeValues{}
				e.applyStyle(vals, sID, true, night)
				if len(vals) > 0 {
					merged := make(map[string]dex.XMLAttr, len(xmlAttrs)+len(vals))
					presentIDs := make(map[uint32]bool, len(xmlAttrs))
					for k, v := range xmlAttrs {
						merged[k] = v
						if v.ResID != 0 {
							presentIDs[v.ResID] = true
						}
					}
					attrIDs := make([]uint32, 0, len(vals))
					for attrID := range vals {
						attrIDs = append(attrIDs, attrID)
					}
					slices.Sort(attrIDs)
					for _, attrID := range attrIDs {
						if presentIDs[attrID] {
							continue
						}
						item := vals[attrID]
						name := e.attrNameForID(attrID)
						mapKey := name
						if ex, exists := merged[mapKey]; exists {
							if ex.ResID == 0 || ex.ResID == attrID {
								continue
							}
							mapKey = fmt.Sprintf("%s@0x%08x", name, attrID)
						}
						dt, d, rv := resolveThemeAttrChain(th, item.DataType, item.Data, item.StrVal)
						merged[mapKey] = dex.XMLAttr{Name: name, ResID: attrID, RawValue: rv, DataType: dt, Data: d}
						presentIDs[attrID] = true
					}
					xmlAttrs = merged
				}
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
		idx := int(args[0].Int())
		id, name, _, found := typedAttrLookup(self, idx)
		if found || name == "windowActionBar" || name == "windowNoTitle" || id == 0x01010056 {
			return vm.BoolVal(true), nil
		}
		if st, _ := self.Data.(*typedArrayState); st != nil && idx >= 0 && idx < len(st.attrs) {
			// Theme-level obtainStyledAttributes(int[] attrs) has no XML AttributeSet (st.xmlByID == nil):
			// AppCompatDelegate checks AppCompatTheme (>=80 attrs) and Material ThemeEnforcement.checkTheme checks 1-2 theme attrs (e.g. colorPrimary / colorPrimaryVariant).
			if st.xmlByID == nil && (len(st.attrs) <= 4 || (len(st.attrs) >= 80 && (uint32(st.attrs[0])>>24) == 0x01)) {
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getBoolean", "(IZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		id, name, xa, found := typedAttrLookup(self, idx)
		if found {
			return vm.BoolVal(xa.Data != 0), nil
		}
		if name == "windowNoTitle" || id == 0x01010056 {
			return vm.BoolVal(true), nil
		}
		if st, _ := self.Data.(*typedArrayState); st != nil && len(st.attrs) >= 80 && (uint32(st.attrs[0])>>24) == 0x01 && (id>>24) == 0x7f {
			if st.noTitleIdxPlus == 0 {
				st.noTitleIdxPlus = idx + 1
			}
			if st.noTitleIdxPlus == idx+1 {
				return vm.BoolVal(true), nil
			}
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
				if ent, ok := e.displayResource(xa.Data); ok && ent.DataType >= 0x1c && ent.DataType <= 0x1f {
					return vm.IntVal(int32(ent.Data)), nil
				}
			}
		}
		return args[1], nil
	})
	for _, name := range []string{"getDimension", "getDimensionPixelSize", "getDimensionPixelOffset", "getLayoutDimension", "getFloat"} {
		sig := "(II)I"
		if name == "getDimension" || name == "getFloat" {
			sig = "(IF)F"
		}
		v.RegisterNative("Landroid/content/res/TypedArray;", name, sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			_, _, attr, found := typedAttrLookup(self, int(args[0].Int()))
			if !found {
				return args[1], nil
			}
			if name == "getFloat" {
				attr = e.resolveDimensionAttr(attr)
				switch attr.DataType {
				case 4:
					return vm.FloatVal(math.Float32frombits(attr.Data)), nil
				case 0x10, 0x11:
					return vm.FloatVal(float32(int32(attr.Data))), nil
				}
				return args[1], nil
			}
			value, ok := e.dimension(attr)
			if !ok {
				return args[1], nil
			}
			switch name {
			case "getDimension":
				return vm.FloatVal(float32(value)), nil
			case "getDimensionPixelOffset":
				return vm.IntVal(int32(value)), nil
			default:
				return vm.IntVal(pixelSize(value)), nil
			}
		})
	}
	v.RegisterNative("Landroid/content/res/TypedArray;", "getFraction", "(IIIF)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, attr, ok := typedAttrLookup(self, int(args[0].Int())); ok {
			if value := e.resolveDimensionAttr(attr); value.DataType == 6 {
				return vm.FloatVal(complexFraction(value.Data, float32(args[1].Int()), float32(args[2].Int()))), nil
			}
		}
		return args[3], nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getResourceId", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found && xa.DataType == 0x01 && xa.Data != 0 {
			return vm.IntVal(int32(xa.Data)), nil
		}
		return args[1], nil
	})

	v.RegisterNative("Landroid/content/res/TypedArray;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			if xa.RawValue != "" {
				return vm.RefVal(v.NewString(xa.RawValue)), nil
			}
			if xa.DataType == 0x01 && e.ResTable != nil {
				if ent, ok := e.displayResource(xa.Data); ok && ent.StrVal != "" {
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
				if ent, ok := e.displayResource(xa.Data); ok && ent.StrVal != "" {
					return vm.RefVal(v.NewString(ent.StrVal)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "getDrawable", "(I)Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, _, a, ok := typedAttrLookup(self, int(args[0].Int())); ok && a.DataType == 1 {
			return vm.RefVal(e.resourceDrawable(a.Data)), nil
		}
		return vm.NullVal(), nil
	})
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
		return vm.RefVal(e.resourceDrawable(uint32(args[0].Int()))), nil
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
	v.RegisterNative("Landroid/content/res/TypedArray;", "peekValue", "(I)Landroid/util/TypedValue;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tv := v.NewObject("Landroid/util/TypedValue;")
		if id, _, xa, found := typedAttrLookup(self, int(args[0].Int())); found {
			tv.SetField("type", vm.IntVal(int32(xa.DataType)))
			tv.SetField("data", vm.IntVal(int32(xa.Data)))
			tv.SetField("resourceId", vm.IntVal(int32(id)))
			return vm.RefVal(tv), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "getLayoutDirection", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/content/res/TypedArray;", "recycle", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/TypedArray;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/res/Resources$Theme;", "obtainStyledAttributes", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newTypedArray(self, args)), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "newTheme", "()Landroid/content/res/Resources$Theme;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		theme := v.NewObject("Landroid/content/res/Resources$Theme;")
		theme.SetField("_resources", vm.RefVal(self))
		return vm.RefVal(theme), nil
	})
	v.RegisterNative("Landroid/content/res/Resources$Theme;", "getResources", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if res := self.GetField("_resources").Ref; res != nil {
			return vm.RefVal(res), nil
		}
		return vm.RefVal(resObj), nil
	})
	v.RegisterNative("Landroid/content/res/Resources$Theme;", "rebase", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/content/Context;", "obtainStyledAttributes", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newTypedArray(self, args)), nil
	})
	v.RegisterNative("Landroid/view/ContextThemeWrapper;", "applyOverrideConfiguration", "(Landroid/content/res/Configuration;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil && self.GetField("_resources").Ref == nil {
			cp := v.NewObject("Landroid/content/res/Configuration;")
			cp.CopyFieldsFrom(args[0].Ref)
			self.SetField("_overrideConfig", vm.RefVal(cp))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getResources", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if res := self.GetField("_resources").Ref; res != nil {
			return vm.RefVal(res), nil
		}
		baseRes := resObj
		if base := self.GetField("mBase").Ref; base != nil && base != self {
			if br, ex := v.CallVirtual(base, "getResources", "()Landroid/content/res/Resources;"); ex == nil && br.Ref != nil {
				baseRes = br.Ref
			}
		}
		if ov := self.GetField("_overrideConfig").Ref; ov != nil {
			merged := v.NewObject("Landroid/content/res/Configuration;")
			if bc, ex := v.CallVirtual(baseRes, "getConfiguration", "()Landroid/content/res/Configuration;"); ex == nil && bc.Ref != nil {
				merged.CopyFieldsFrom(bc.Ref)
			}
			_, _ = v.CallVirtual(merged, "updateFrom", "(Landroid/content/res/Configuration;)I", vm.RefVal(ov))
			r := v.NewObject("Landroid/content/res/Resources;")
			r.SetField("_configuration", vm.RefVal(merged))
			self.SetField("_resources", vm.RefVal(r))
			return vm.RefVal(r), nil
		}
		return vm.RefVal(baseRes), nil
	})
	v.RegisterNative("Landroid/content/Context;", "createConfigurationContext", "(Landroid/content/res/Configuration;)Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		// Wrappers can call createConfigurationContext from getResources.
		// Returning the wrapper itself would recursively re-enter that override.
		ctx := v.NewObject("Landroid/content/Context;")
		res := v.NewObject("Landroid/content/res/Resources;")
		cfg := v.NewObject("Landroid/content/res/Configuration;")
		cfg.CopyFieldsFrom(args[0].Ref)
		res.SetField("_configuration", vm.RefVal(cfg))
		ctx.SetField("_resources", vm.RefVal(res))
		return vm.RefVal(ctx), nil
	})
	v.RegisterNative("Landroid/content/Context;", "createDisplayContext", "(Landroid/view/Display;)Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ctx := v.NewObject("Landroid/content/Context;")
		ctx.SetField("_resources", vm.RefVal(resObj))
		return vm.RefVal(ctx), nil
	})
	v.RegisterNative("Landroid/content/Context;", "createWindowContext", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ctx := v.NewObject("Landroid/content/Context;")
		ctx.SetField("_resources", vm.RefVal(resObj))
		return vm.RefVal(ctx), nil
	})
	v.RegisterNative("Landroid/content/Context;", "createAttributionContext", "(Ljava/lang/String;)Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ctx := v.NewObject("Landroid/content/Context;")
		ctx.SetField("_resources", vm.RefVal(resObj))
		return vm.RefVal(ctx), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getAssets", "()Landroid/content/res/AssetManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(amObj), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(v.ClassObject(self.Class), "getClassLoader", "()Ljava/lang/ClassLoader;")
	})
	v.RegisterNative("Landroid/content/Context;", "getColor", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, ex := v.CallVirtual(self, "getResources", "()Landroid/content/res/Resources;")
		if ex != nil {
			return vm.NullVal(), ex
		}
		return v.CallVirtual(res.Ref, "getColor", "(I)I", args[0])
	})
	v.RegisterNative("Landroid/content/Context;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, ex := v.CallVirtual(self, "getResources", "()Landroid/content/res/Resources;")
		if ex != nil {
			return vm.NullVal(), ex
		}
		return v.CallVirtual(res.Ref, "getString", "(I)Ljava/lang/String;", args[0])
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
	v.RegisterNative("Landroid/content/Context;", "databaseList", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		raw := e.VFS.ListDir(e.VFS.DataDir + "/databases")
		var names []string
		for _, name := range raw {
			if strings.HasSuffix(name, "-journal") || strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") {
				continue
			}
			names = append(names, name)
		}
		arr := v.NewArray("[Ljava/lang/String;", len(names))
		for i, name := range names {
			arr.Refs()[i] = v.NewString(name)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/Context;", "fileList", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		names := e.VFS.ListDir(e.VFS.DataDir + "/files")
		arr := v.NewArray("[Ljava/lang/String;", len(names))
		for i, name := range names {
			arr.Refs()[i] = v.NewString(name)
		}
		return vm.RefVal(arr), nil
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
		return vm.RefVal(e.sharedPreferencesObject(v.GoString(args[0].Ref))), nil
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
			return vm.RefVal(e.inflater(self)), nil
		case "display":
			return vm.RefVal(v.NewObject("Landroid/hardware/display/DisplayManager;")), nil
		case "phone":
			return vm.RefVal(v.NewObject("Landroid/telephony/TelephonyManager;")), nil
		case "role":
			return vm.RefVal(v.NewObject(roleManagerClass)), nil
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
	for _, desc := range []string{"(Landroid/content/Intent;)V", "(Landroid/content/Intent;Landroid/os/Bundle;)V"} {
		v.RegisterNative("Landroid/content/Context;", "startActivity", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			intent := getIntent(args[0].Ref)
			if intent.comp == "" && intent.data != "" {
				v.Log("[intent] openURL: %s (action=%s)", intent.data, intent.action)
				if e.OnOpenURL != nil {
					e.OnOpenURL(intent.data)
				}
			} else {
				e.launchActivityFrom(args[0].Ref, intent.comp, self, nil, -1)
			}
			return vm.NullVal(), nil
		})
	}
	for _, desc := range []string{"([Landroid/content/Intent;)V", "([Landroid/content/Intent;Landroid/os/Bundle;)V"} {
		v.RegisterNative("Landroid/content/Context;", "startActivities", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref != nil {
				for _, it := range args[0].Ref.Refs() {
					if it != nil {
						_, _ = v.CallVirtual(self, "startActivity", "(Landroid/content/Intent;)V", vm.RefVal(it))
					}
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterHostClass("Landroid/app/ActivityOptions;", "Ljava/lang/Object;")
	for _, mk := range []string{"makeBasic", "makeCustomAnimation", "makeScaleUpAnimation", "makeClipRevealAnimation", "makeThumbnailScaleUpAnimation", "makeSceneTransitionAnimation", "makeTaskLaunchBehind"} {
		v.RegisterNative("Landroid/app/ActivityOptions;", mk, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewObject("Landroid/app/ActivityOptions;")), nil
		})
	}
	for _, st := range []string{"setShareIdentityEnabled", "setPendingIntentBackgroundActivityStartMode", "setPendingIntentCreatorBackgroundActivityStartMode", "setSplashScreenStyle", "setLaunchBounds", "setLaunchDisplayId", "setLockTaskEnabled"} {
		v.RegisterNative("Landroid/app/ActivityOptions;", st, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/app/ActivityOptions;", "update", "(Landroid/app/ActivityOptions;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/ActivityOptions;", "toBundle", "()Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/os/Bundle;", map[string]vm.Val{})), nil
	})
	v.RegisterHostClass("Landroid/app/BroadcastOptions;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/BroadcastOptions;", "makeBasic", "()Landroid/app/BroadcastOptions;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/app/BroadcastOptions;")), nil
	})
	v.RegisterNative("Landroid/app/BroadcastOptions;", "fromBundle", "(Landroid/os/Bundle;)Landroid/app/BroadcastOptions;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/app/BroadcastOptions;")), nil
	})
	for _, bst := range []string{"setShareIdentityEnabled", "setTemporaryAppAllowlist", "setDeferralPolicy", "setDeliveryGroupPolicy", "setDeliveryGroupMatchingKey", "recordResponseEventWhileInBackground"} {
		v.RegisterNative("Landroid/app/BroadcastOptions;", bst, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/app/BroadcastOptions;", "toBundle", "()Landroid/os/Bundle;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/os/Bundle;", map[string]vm.Val{})), nil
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
	v.RegisterStaticField("Landroid/graphics/Typeface;", "SANS_SERIF", "Landroid/graphics/Typeface;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "sans-serif")))
	v.RegisterStaticField("Landroid/graphics/Typeface;", "SERIF", "Landroid/graphics/Typeface;", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Typeface;", "serif")))
	v.RegisterNative("Landroid/graphics/Typeface;", "create", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := "sans-serif"
		if len(args) > 0 && args[0].Ref != nil {
			if s, ok := args[0].Ref.Data.(string); ok && s != "" {
				name = s
			}
		}
		tfo := v.NewObjectWithData("Landroid/graphics/Typeface;", name)
		if len(args) > 1 {
			tfo.SetField("_style", args[1])
		}
		return vm.RefVal(tfo), nil
	})
	v.RegisterNative("Landroid/graphics/Typeface;", "defaultFromStyle", "(I)Landroid/graphics/Typeface;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tfo := v.NewObjectWithData("Landroid/graphics/Typeface;", "sans")
		tfo.SetField("_style", args[0])
		return vm.RefVal(tfo), nil
	})
	v.RegisterNative("Landroid/graphics/Typeface;", "getStyle", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_style"), nil
	})
	v.RegisterNative("Landroid/graphics/Typeface;", "isBold", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal((self.GetField("_style").Int() & 1) != 0), nil
	})
	v.RegisterNative("Landroid/graphics/Typeface;", "isItalic", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal((self.GetField("_style").Int() & 2) != 0), nil
	})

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
	v.RegisterNative("Landroid/view/ContextThemeWrapper;", "attachBaseContext", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("mBase", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "attachBaseContext", "(Landroid/content/Context;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("mBase", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/ContextWrapper;", "getBaseContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if b := self.GetField("mBase").Ref; b != nil {
				return vm.RefVal(b), nil
			}
		}
		if e.AppObj != nil {
			return vm.RefVal(e.AppObj), nil
		}
		return vm.RefVal(self), nil
	})

	// android.os.Parcel, android.os.IBinder, android.os.ServiceManager (standard Binder IPC primitives)
	e.registerParcel()
	v.RegisterHostClass("Landroid/os/IBinder;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/os/Binder;", "Ljava/lang/Object;", "Landroid/os/IBinder;")
	v.RegisterHostClass("Landroid/os/BinderProxy;", "Landroid/os/Binder;", "Landroid/os/IBinder;")
	v.RegisterNative("Landroid/os/Binder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/os/Binder;", "attachInterface", "(Landroid/os/IInterface;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			self.SetField("mOwner", args[0])
			self.SetField("mDescriptor", args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/Binder;", "queryLocalInterface", "(Ljava/lang/String;)Landroid/os/IInterface;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("mOwner"), nil
	})
	v.RegisterHostClass("Landroid/content/AttributionSource;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/Context;", "getAttributionSource", "()Landroid/content/AttributionSource;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/content/AttributionSource;")), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "setDataDirectorySuffix", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/sqlite/SQLiteDatabase;", "setMaxSqlCacheSize", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/app/Fragment;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/Fragment;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/View;", "computeFitSystemWindows", "(Landroid/graphics/Rect;Landroid/graphics/Rect;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/os/IBinder;", "transact", "(ILandroid/os/Parcel;Landroid/os/Parcel;I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterHostClass("Landroid/os/ServiceManager;", "Ljava/lang/Object;")
	stdSystemServices := map[string]bool{
		"accessibility": true, "account": true, "activity": true, "activity_task": true, "ActivityTaskManager": true,
		"alarm": true, "android.security.keystore": true, "android.system.keystore2.IKeystoreService/default": true,
		"appops": true, "ashmem": true, "audio": true, "autofill": true, "battery": true, "batteryproperties": true,
		"batterystats": true, "biometric": true, "blob_store": true, "bluetooth_manager": true, "camera": true,
		"clipboard": true, "companiondevice": true, "connectivity": true, "content": true, "cpuinfo": true,
		"credential": true, "crossprofileapps": true, "dbinfo": true, "device_config": true, "device_identifiers": true,
		"device_policy": true, "deviceidle": true, "devicestoragemonitor": true, "diskstats": true, "display": true,
		"dreams": true, "dropbox": true, "ethernet": true, "face": true, "fingerprint": true, "font": true,
		"game": true, "gfxinfo": true, "gpu": true, "grammatical_inflection": true, "graphicsstats": true,
		"hardware_properties": true, "healthconnect": true, "incident": true, "input": true, "input_method": true,
		"iphonesubinfo": true, "ipsec": true, "isms": true, "isub": true, "jobscheduler": true, "keystore": true,
		"launcherapps": true, "locale": true, "location": true, "lock_settings": true, "media.audio_flinger": true,
		"media.camera": true, "media.extractor": true, "media.metrics": true, "media.player": true,
		"media.resource_manager": true, "media_communication": true, "media_projection": true, "media_router": true,
		"media_session": true, "meminfo": true, "midi": true, "mount": true, "netd": true, "netpolicy": true,
		"netstats": true, "network_management": true, "network_score": true, "network_stack": true, "nfc": true,
		"notification": true, "overlay": true, "package": true, "package_native": true, "people": true,
		"performance_hint": true, "permission": true, "permission_checker": true, "permissionmgr": true,
		"phone": true, "platform_compat": true, "power": true, "powerstats": true, "print": true, "processinfo": true,
		"procstats": true, "recovery": true, "restrictions": true, "role": true, "rollback": true,
		"scheduling_policy": true, "sdk_sandbox": true, "search": true, "sec_key_att_app_id_provider": true,
		"secure_element": true, "security": true, "sensitive_content_protection_service": true,
		"sensor_privacy": true, "sensorservice": true, "serial": true, "servicediscovery": true,
		"settings": true, "shortcut": true, "simphonebook": true, "slice": true, "soundtrigger": true,
		"stats": true, "statscompanion": true, "statusbar": true, "storaged": true, "storagestats": true,
		"SurfaceFlinger": true, "tare": true, "telecom": true, "telephony.registry": true, "telephony_ims": true,
		"testharness": true, "textclassification": true, "textservices": true, "texttospeech": true,
		"thermalservice": true, "time_detector": true, "time_zone_detector": true, "translation": true,
		"trust": true, "tv_input": true, "uimode": true, "updatelock": true, "uri_grants": true,
		"usagestats": true, "usb": true, "user": true, "uwb": true, "vibrator": true, "vibrator_manager": true,
		"virtualdevice": true, "voiceinteraction": true, "vold": true, "vpn_management": true,
		"vrmanager": true, "wallpaper": true, "webviewupdate": true, "wifi": true, "wifiaware": true,
		"wifip2p": true, "wifirtt": true, "window": true,
	}
	svcLookup := func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		svc := ""
		if len(args) > 0 {
			svc = v.GoString(args[0].Ref)
		}
		ok := stdSystemServices[svc]
		if v.TraceExceptions {
			v.Log("[svc-mgr] getService(%q) -> %v", svc, ok)
		}
		if !ok {
			return vm.NullVal(), nil
		}
		bp := v.NewObjectWithData("Landroid/os/BinderProxy;", svc)
		return vm.RefVal(bp), nil
	}
	v.RegisterNative("Landroid/os/ServiceManager;", "getService", "(Ljava/lang/String;)Landroid/os/IBinder;", svcLookup)
	v.RegisterNative("Landroid/os/ServiceManager;", "checkService", "(Ljava/lang/String;)Landroid/os/IBinder;", svcLookup)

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
			e.setActiveThread(bgThread)
			res, exc := v.CallVirtual(task, "doInBackground", "([Ljava/lang/Object;)Ljava/lang/Object;", params)
			e.setActiveThread(prev)
			if exc != nil && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
				v.Log("[asynctask-exc] %s.doInBackground: %s", task.Class.Descriptor, v.FormatException(exc))
			}
			task.SetField("_result", res)
			task.SetField("_done", vm.BoolVal(true))
			task.SetField("_status", vm.RefVal(asyncFinished))
			v.PostMain(0, func() {
				prevMain := e.ActiveThread
				e.setActiveThread(e.MainThread)
				defer func() { e.setActiveThread(prevMain) }()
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

	e.registerActivityThreadAndDexLoaders(appInfo)

	// Suppress fmt unused warning
	_ = fmt.Sprint
}
