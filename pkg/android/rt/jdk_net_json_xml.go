package rt

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func (e *Env) RegisterJDKNetJSONXML() {
	e.registerNetAndOkHttp()
	e.registerOrgJSON()
	e.registerXMLPull()
}

func (e *Env) registerNetAndOkHttp() {
	v := e.VM

	// java.net.URLEncoder / URLDecoder
	v.RegisterHostClass("Ljava/net/URLEncoder;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/net/URLEncoder;", "encode", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(url.QueryEscape(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterHostClass("Ljava/net/URLDecoder;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/net/URLDecoder;", "decode", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, err := url.QueryUnescape(v.GoString(args[0].Ref))
		if err != nil {
			s = v.GoString(args[0].Ref)
		}
		return vm.RefVal(v.NewString(s)), nil
	})

	// Hook generic Java sockets / TLS / IDN / InetAddress / ProxySelector before URLConnection
	e.registerJavaSocketsAndTLS()

	// java.net.URI & URL & HttpURLConnection & HttpsURLConnection
	v.RegisterHostClass("Ljava/net/URI;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/net/URI;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URI;", "create", "(Ljava/lang/String;)Ljava/net/URI;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URI;", v.GoString(args[0].Ref))), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getHost", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.Hostname())), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.Path)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljava/net/URI;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})

	type connState struct {
		url      string
		method   string
		headers  map[string]string
		reqBody  bytes.Buffer
		doOutput bool
		fetched  bool
		resp     HTTPResponse
	}
	v.RegisterHostClass("Ljava/net/URLConnection;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/net/HttpURLConnection;", "Ljava/net/URLConnection;")
	v.RegisterHostClass("Ljavax/net/ssl/HttpsURLConnection;", "Ljava/net/HttpURLConnection;")

	// javax.net.ssl & java.net.ProxySelector / SocketFactory (additional SSLContext / TrustManagerFactory / Security wiring)
	v.RegisterHostClass("Ljavax/net/SocketFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/net/SocketFactory;", "getDefault", "()Ljavax/net/SocketFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/SocketFactory;")), nil
	})
	v.RegisterHostClass("Ljavax/net/ssl/SSLSocketFactory;", "Ljavax/net/SocketFactory;")
	v.RegisterHostClass("Ljavax/net/ssl/TrustManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/net/ssl/X509TrustManager;", "Ljava/lang/Object;", "Ljavax/net/ssl/TrustManager;")
	v.RegisterHostClass("Ljavax/net/ssl/X509ExtendedTrustManager;", "Ljava/lang/Object;", "Ljavax/net/ssl/X509TrustManager;", "Ljavax/net/ssl/TrustManager;")
	for _, tmCls := range []string{"Ljavax/net/ssl/X509TrustManager;", "Ljavax/net/ssl/X509ExtendedTrustManager;"} {
		v.RegisterNative(tmCls, "getAcceptedIssuers", "()[Ljava/security/cert/X509Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewArray("[Ljava/security/cert/X509Certificate;", 0)), nil
		})
		for _, m := range []string{"checkClientTrusted", "checkServerTrusted"} {
			v.RegisterNative(tmCls, m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				return vm.NullVal(), nil
			})
		}
	}
	v.RegisterHostClass("Ljava/util/logging/Logger;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/logging/Logger;", "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/util/logging/Logger;")), nil
	})
	for _, lm := range []string{"log", "fine", "finer", "finest", "info", "warning", "severe", "setLevel", "addHandler", "setUseParentHandlers", "isLoggable"} {
		v.RegisterNative("Ljava/util/logging/Logger;", lm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(false), nil
		})
	}
	v.RegisterHostClass("Ljavax/net/ssl/TrustManagerFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/net/ssl/TrustManagerFactory;", "getDefaultAlgorithm", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("X509")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/TrustManagerFactory;", "getInstance", "(Ljava/lang/String;)Ljavax/net/ssl/TrustManagerFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/ssl/TrustManagerFactory;")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/TrustManagerFactory;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/TrustManagerFactory;", "getTrustManagers", "()[Ljavax/net/ssl/TrustManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljavax/net/ssl/TrustManager;", 1)
		arr.Refs()[0] = v.NewObject("Ljavax/net/ssl/X509ExtendedTrustManager;")
		return vm.RefVal(arr), nil
	})
	v.RegisterHostClass("Ljavax/net/ssl/SSLContext;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/net/ssl/SSLContext;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/ssl/SSLContext;")), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLContext;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/SSLContext;", "getSocketFactory", "()Ljavax/net/ssl/SSLSocketFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/ssl/SSLSocketFactory;")), nil
	})
	v.RegisterHostClass("Ljava/security/Provider;", "Ljava/util/Properties;")
	v.RegisterNative("Ljava/security/Provider;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if _, ok := self.Data.(*javaMap); !ok || self.Data == nil {
			self.Data = &javaMap{}
		}
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("_providerName", args[0])
		}
		return vm.NullVal(), nil
	})
	newBuiltInProvider := func(name string) *vm.Object {
		p := v.NewObjectWithData("Ljava/security/Provider;", &javaMap{})
		p.SetField("_providerName", vm.RefVal(v.NewString(name)))
		return p
	}
	v.RegisterHostClass("Ljava/security/Security;", "Ljava/lang/Object;")
	secProviders := []*vm.Object{
		newBuiltInProvider("AndroidOpenSSL"),
		newBuiltInProvider("BC"),
		newBuiltInProvider("AndroidKeyStore"),
		newBuiltInProvider("SunJCE"),
		newBuiltInProvider("SUN"),
	}
	providerNameOf := func(p *vm.Object) string {
		if p == nil {
			return ""
		}
		if nr := p.GetField("_providerName").Ref; nr != nil {
			return v.GoString(nr)
		}
		if s, ok := p.Data.(string); ok {
			return s
		}
		return ""
	}
	v.RegisterNative("Ljava/security/Provider;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n := providerNameOf(self); n != "" {
			return vm.RefVal(v.NewString(n)), nil
		}
		return vm.RefVal(v.NewString("AndroidOpenSSL")), nil
	})
	v.RegisterNative("Ljava/security/Security;", "getProviders", "()[Ljava/security/Provider;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/security/Provider;", len(secProviders))
		copy(arr.Refs(), secProviders)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/security/Security;", "getProvider", "(Ljava/lang/String;)Ljava/security/Provider;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		for _, p := range secProviders {
			if providerNameOf(p) == name {
				return vm.RefVal(p), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/Security;", "addProvider", "(Ljava/security/Provider;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			secProviders = append(secProviders, args[0].Ref)
			return vm.IntVal(int32(len(secProviders))), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/security/Security;", "insertProviderAt", "(Ljava/security/Provider;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			secProviders = append([]*vm.Object{args[0].Ref}, secProviders...)
			return vm.IntVal(1), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/security/Security;", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Ljava/net/URL;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/net/URL;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URL;", "openConnection", "()Ljava/net/URLConnection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if strings.HasPrefix(strings.ToLower(s), "jar:") {
			// JAR lookups stay in the owning APK. Never relay a nested URL.
			root := e.classResourceRoot()
			if strings.HasPrefix(s, root) {
				raw, _, _ := strings.Cut(s[len(root):], "#")
				if name, err := url.PathUnescape(raw); err == nil && name != "" && e.classResourceName(nil, name) == name {
					if data, ok := e.classResourceData(name); ok {
						return vm.RefVal(v.NewObjectWithData("Ljava/net/URLConnection;", &connState{url: s, method: "GET", headers: map[string]string{}, fetched: true, resp: HTTPResponse{StatusCode: 200, Body: data}})), nil
					}
				}
			}
			return vm.NullVal(), v.NewThrowable("Ljava/io/FileNotFoundException;", "missing APK resource")
		}
		cls := "Ljava/net/HttpURLConnection;"
		if strings.HasPrefix(strings.ToLower(s), "https://") {
			cls = "Ljavax/net/ssl/HttpsURLConnection;"
		}
		return vm.RefVal(v.NewObjectWithData(cls, &connState{url: s, method: "GET", headers: map[string]string{}})), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getHost", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.Hostname())), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			if u.Scheme == "jar" {
				return vm.RefVal(v.NewString(u.Opaque)), nil
			}
			return vm.RefVal(v.NewString(u.Path)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getFile", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.RequestURI())), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getProtocol", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.Scheme)), nil
		}
		return vm.RefVal(v.NewString("https")), nil
	})
	v.RegisterNative("Ljava/net/URL;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Ljava/net/URL;", "toExternalForm", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getURL", "()Ljava/net/URL;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok && cs != nil {
			return vm.RefVal(v.NewObjectWithData("Ljava/net/URL;", cs.url)), nil
		}
		return vm.NullVal(), nil
	})

	ensureFetched := func(cs *connState) *vm.Object {
		if cs.fetched {
			if cs.resp.Err != nil {
				return v.NewThrowable("Ljava/io/IOException;", cs.resp.Err.Error())
			}
			return nil
		}
		cs.fetched = true
		if (cs.method == "" || cs.method == "GET") && (cs.doOutput || cs.reqBody.Len() > 0) {
			cs.method = "POST"
		}
		v.Log("[net] %s %s", cs.method, cs.url)
		v.YieldGIL(func() {
			cs.resp = e.HTTPFetch(cs.method, cs.url, cs.headers, cs.reqBody.Bytes())
		})
		if cs.resp.Err != nil {
			v.Log("[net] ERR %s: %v", cs.url, cs.resp.Err)
			return v.NewThrowable("Ljava/io/IOException;", cs.resp.Err.Error())
		}
		v.Log("[net] %d %s (%d bytes)", cs.resp.StatusCode, cs.url, len(cs.resp.Body))
		return nil
	}

	v.RegisterNative("Ljava/net/URLConnection;", "setRequestProperty", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			cs.headers[v.GoString(args[0].Ref)] = v.GoString(args[1].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "addRequestProperty", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			cs.headers[v.GoString(args[0].Ref)] = v.GoString(args[1].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getRequestProperty", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok && args[0].Ref != nil {
			if val, exists := cs.headers[v.GoString(args[0].Ref)]; exists {
				return vm.RefVal(v.NewString(val)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getRequestProperties", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject("Ljava/util/LinkedHashMap;")
		_, _ = v.CallVirtual(m, "<init>", "()V")
		if cs, ok := self.Data.(*connState); ok {
			for k, val := range cs.headers {
				lst := v.NewObject("Ljava/util/ArrayList;")
				_, _ = v.CallVirtual(lst, "<init>", "()V")
				_, _ = v.CallVirtual(lst, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString(val)))
				_, _ = v.CallVirtual(m, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString(k)), vm.RefVal(lst))
			}
		}
		return vm.RefVal(m), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "setRequestMethod", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			cs.method = v.GoString(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "getRequestMethod", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok && cs.method != "" {
			return vm.RefVal(v.NewString(cs.method)), nil
		}
		return vm.RefVal(v.NewString("GET")), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "connect", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			return vm.NullVal(), ensureFetched(cs)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "getResponseCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			if exc := ensureFetched(cs); exc != nil {
				return vm.IntVal(0), exc
			}
			return vm.IntVal(int32(cs.resp.StatusCode)), nil
		}
		return vm.IntVal(200), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "getResponseMessage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("OK")), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getInputStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			if exc := ensureFetched(cs); exc != nil {
				return vm.NullVal(), exc
			}
			arr := v.NewByteArray(cs.resp.Body)
			is := v.NewObject("Ljava/io/ByteArrayInputStream;")
			_, _ = v.CallVirtual(is, "<init>", "([B)V", vm.RefVal(arr))
			return vm.RefVal(is), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getOutputStream", "()Ljava/io/OutputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			cs.doOutput = true
			return vm.RefVal(v.NewObjectWithData("Ljava/io/OutputStream;", &cs.reqBody)), nil
		}
		return vm.RefVal(v.NewObject("Ljava/io/ByteArrayOutputStream;")), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "getErrorStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok && cs.fetched && cs.resp.StatusCode >= 400 {
			arr := v.NewByteArray(cs.resp.Body)
			is := v.NewObject("Ljava/io/ByteArrayInputStream;")
			_, _ = v.CallVirtual(is, "<init>", "([B)V", vm.RefVal(arr))
			return vm.RefVal(is), nil
		}
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setReadTimeout", "setConnectTimeout", "setDoInput", "setUseCaches", "setAllowUserInteraction"} {
		v.RegisterNative("Ljava/net/URLConnection;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	for _, m := range []string{"setFixedLengthStreamingMode", "setChunkedStreamingMode"} {
		v.RegisterNative("Ljava/net/HttpURLConnection;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/net/URLConnection;", "setDoOutput", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok && len(args) > 0 {
			cs.doOutput = args[0].Bool()
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getDoOutput", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			return vm.BoolVal(cs.doOutput), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getContentType", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			for k, val := range cs.resp.Headers {
				if strings.EqualFold(k, "content-type") {
					return vm.RefVal(v.NewString(val)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getContentLength", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			return vm.IntVal(int32(len(cs.resp.Body))), nil
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getContentLengthLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			return vm.LongVal(int64(len(cs.resp.Body))), nil
		}
		return vm.LongVal(-1), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getHeaderField", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			want := strings.ToLower(v.GoString(args[0].Ref))
			for k, val := range cs.resp.Headers {
				if strings.ToLower(k) == want {
					return vm.RefVal(v.NewString(val)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "disconnect", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/HttpURLConnection;", "setInstanceFollowRedirects", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/HttpsURLConnection;", "setHostnameVerifier", "(Ljavax/net/ssl/HostnameVerifier;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/HttpsURLConnection;", "setSSLSocketFactory", "(Ljavax/net/ssl/SSLSocketFactory;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/HttpsURLConnection;", "setDefaultSSLSocketFactory", "(Ljavax/net/ssl/SSLSocketFactory;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/net/ssl/HttpsURLConnection;", "setDefaultHostnameVerifier", "(Ljavax/net/ssl/HostnameVerifier;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil && u.Port() != "" {
			if p, err2 := strconv.Atoi(u.Port()); err2 == nil {
				return vm.IntVal(int32(p)), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getDefaultPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if strings.HasPrefix(strings.ToLower(s), "https:") {
			return vm.IntVal(443), nil
		}
		return vm.IntVal(80), nil
	})
	v.RegisterNative("Ljava/net/URL;", "getQuery", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil && u.RawQuery != "" {
			return vm.RefVal(v.NewString(u.RawQuery)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URL;", "toURI", "()Ljava/net/URI;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URI;", s)), nil
	})
	v.RegisterNative("Ljava/net/URL;", "openConnection", "(Ljava/net/Proxy;)Ljava/net/URLConnection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(self, "openConnection", "()Ljava/net/URLConnection;")
	})
	v.RegisterNative("Ljava/net/URL;", "openStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c, exc := v.CallVirtual(self, "openConnection", "()Ljava/net/URLConnection;")
		if exc != nil || c.Ref == nil {
			return vm.NullVal(), exc
		}
		return v.CallVirtual(c.Ref, "getInputStream", "()Ljava/io/InputStream;")
	})
	v.RegisterNative("Ljava/net/URI;", "getScheme", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.Scheme)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getPort", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil && u.Port() != "" {
			if p, err2 := strconv.Atoi(u.Port()); err2 == nil {
				return vm.IntVal(int32(p)), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getRawPath", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil {
			return vm.RefVal(v.NewString(u.EscapedPath())), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getQuery", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil && u.RawQuery != "" {
			return vm.RefVal(v.NewString(u.RawQuery)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URI;", "getUserInfo", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		if u, err := url.Parse(s); err == nil && u.User != nil {
			return vm.RefVal(v.NewString(u.User.String())), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URI;", "toURL", "()Ljava/net/URL;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewObjectWithData("Ljava/net/URL;", s)), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getContentLength", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			return vm.IntVal(int32(len(cs.resp.Body))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getContentLengthLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			return vm.LongVal(int64(len(cs.resp.Body))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getHeaderField", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			want := strings.ToLower(v.GoString(args[0].Ref))
			for k, val := range cs.resp.Headers {
				if strings.ToLower(k) == want {
					return vm.RefVal(v.NewString(val)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/net/URLConnection;", "getHeaderFields", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		jm := &javaMap{}
		if cs, ok := self.Data.(*connState); ok {
			_ = ensureFetched(cs)
			for k, val := range cs.resp.Headers {
				lst := v.NewObjectWithData("Ljava/util/ArrayList;", &javaList{items: []*vm.Object{v.NewString(val)}})
				jm.entries = append(jm.entries, javaMapEntry{key: v.NewString(k), val: lst})
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", jm)), nil
	})
	for _, m := range []string{"setConnectTimeout", "setReadTimeout", "setDoInput", "setDoOutput", "setUseCaches", "setInstanceFollowRedirects", "disconnect", "setSSLSocketFactory", "setHostnameVerifier"} {
		v.RegisterNative("Ljava/net/URLConnection;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// Hook okhttp3 directly onto env.HTTPFetch so standard OkHttp requests work cleanly in Wasm without raw TLS sockets.
	type okReq struct {
		url     string
		method  string
		headers map[string]string
		body    []byte
	}
	type okResp struct {
		req  *okReq
		resp HTTPResponse
	}
	v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, bm := range []string{"connectTimeout", "readTimeout", "writeTimeout", "callTimeout", "pingInterval", "retryOnConnectionFailure", "followRedirects", "followSslRedirects", "addInterceptor", "addNetworkInterceptor", "protocols", "dispatcher", "connectionPool", "eventListener", "eventListenerFactory", "dns", "sslSocketFactory", "hostnameVerifier", "certificatePinner", "connectionSpecs", "cookieJar", "authenticator", "proxy", "proxySelector", "proxyAuthenticator", "cache", "socketFactory", "minWebSocketMessageToCompress"} {
		v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", bm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", "interceptors", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", "networkInterceptors", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", "build", "()Lokhttp3/OkHttpClient;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Lokhttp3/OkHttpClient;")), nil
	})
	v.RegisterHostClass("Lokhttp3/OkHttpClient;", "Ljava/lang/Object;", "Lokhttp3/Call$Factory;", "Lokhttp3/WebSocket$Factory;")
	v.RegisterNative("Lokhttp3/OkHttpClient;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "newBuilder", "()Lokhttp3/OkHttpClient$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Lokhttp3/OkHttpClient$Builder;")), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "cache", "()Lokhttp3/Cache;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "interceptors", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "networkInterceptors", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &okReq{method: "GET", headers: map[string]string{}}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "url", "(Ljava/lang/String;)Lokhttp3/Request$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*okReq)
		if r == nil {
			r = &okReq{method: "GET", headers: map[string]string{}}
			self.Data = r
		}
		r.url = v.GoString(args[0].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "url", "(Lokhttp3/HttpUrl;)Lokhttp3/Request$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*okReq)
		if r == nil {
			r = &okReq{method: "GET", headers: map[string]string{}}
			self.Data = r
		}
		if args[0].Ref != nil {
			if ts, exc := v.CallVirtual(args[0].Ref, "toString", "()Ljava/lang/String;"); exc == nil && ts.Ref != nil {
				r.url = v.GoString(ts.Ref)
			} else {
				r.url = v.GoString(args[0].Ref)
			}
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "method", "(Ljava/lang/String;Lokhttp3/RequestBody;)Lokhttp3/Request$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*okReq)
		if r == nil {
			r = &okReq{method: "GET", headers: map[string]string{}}
			self.Data = r
		}
		if ms := v.GoString(args[0].Ref); ms != "" {
			r.method = ms
		}
		return vm.RefVal(self), nil
	})
	for _, rbm := range []string{"headers", "tag", "removeHeader", "cacheControl", "post", "put", "delete", "patch", "head"} {
		v.RegisterNative("Lokhttp3/Request$Builder;", rbm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Lokhttp3/Request$Builder;", "header", "(Ljava/lang/String;Ljava/lang/String;)Lokhttp3/Request$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*okReq); ok {
			r.headers[v.GoString(args[0].Ref)] = v.GoString(args[1].Ref)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "addHeader", "(Ljava/lang/String;Ljava/lang/String;)Lokhttp3/Request$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*okReq); ok {
			r.headers[v.GoString(args[0].Ref)] = v.GoString(args[1].Ref)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "get", "()Lokhttp3/Request$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*okReq); ok {
			r.method = "GET"
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lokhttp3/Request$Builder;", "build", "()Lokhttp3/Request;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*okReq)
		if r == nil {
			r = &okReq{method: "GET", headers: map[string]string{}}
		}
		return vm.RefVal(v.NewObjectWithData("Lokhttp3/Request;", r)), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "newCall", "(Lokhttp3/Request;)Lokhttp3/Call;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := v.NewObject("Lokhttp3/WasmAnyCall;")
		c.SetField("req", args[0])
		return vm.RefVal(c), nil
	})
	v.RegisterHostClass("Lokhttp3/WasmAnyCall;", "Ljava/lang/Object;", "Lokhttp3/Call;")
	extractOkReq := func(reqObj *vm.Object) *okReq {
		if reqObj != nil {
			if r, ok := reqObj.Data.(*okReq); ok && r != nil {
				return r
			}
		}
		r := &okReq{method: "GET", headers: map[string]string{}}
		if reqObj == nil {
			return r
		}
		if uVal, exc := v.CallVirtual(reqObj, "url", "()Lokhttp3/HttpUrl;"); exc == nil && uVal.Ref != nil {
			r.url = v.GoString(uVal.Ref)
		}
		if mVal, exc := v.CallVirtual(reqObj, "method", "()Ljava/lang/String;"); exc == nil && mVal.Ref != nil {
			if ms := v.GoString(mVal.Ref); ms != "" {
				r.method = ms
			}
		}
		return r
	}
	makeOkResp := func(r *okReq, hr HTTPResponse) *vm.Object {
		ro := v.NewObjectWithData("Lokhttp3/WasmAnyResponse;", &okResp{req: r, resp: hr})
		return ro
	}
	v.RegisterHostClass("Lokhttp3/WasmAnyResponse;", "Lokhttp3/Response;", "Ljava/io/Closeable;")
	v.RegisterHostClass("Lokhttp3/WasmAnyResponseBody;", "Lokhttp3/ResponseBody;", "Ljava/io/Closeable;")
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "code", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if or, ok := self.Data.(*okResp); ok {
			return vm.IntVal(int32(or.resp.StatusCode)), nil
		}
		return vm.IntVal(200), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "isSuccessful", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if or, ok := self.Data.(*okResp); ok {
			return vm.BoolVal(or.resp.StatusCode >= 200 && or.resp.StatusCode < 300), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "body", "()Lokhttp3/ResponseBody;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cb := self.GetField("_customBody").Ref; cb != nil {
			return vm.RefVal(cb), nil
		}
		if or, ok := self.Data.(*okResp); ok {
			return vm.RefVal(v.NewObjectWithData("Lokhttp3/WasmAnyResponseBody;", or.resp.Body)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "header", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if or, ok := self.Data.(*okResp); ok && len(args) > 0 {
			want := strings.ToLower(v.GoString(args[0].Ref))
			for k, val := range or.resp.Headers {
				if strings.ToLower(k) == want {
					return vm.RefVal(v.NewString(val)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "message", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("OK")), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "headers", "()Lokhttp3/Headers;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		hb := v.NewObject("Lokhttp3/Headers$Builder;")
		_, _ = v.CallVirtual(hb, "<init>", "()V")
		if or, ok := self.Data.(*okResp); ok {
			for k, val := range or.resp.Headers {
				_, _ = v.CallVirtual(hb, "add", "(Ljava/lang/String;Ljava/lang/String;)Lokhttp3/Headers$Builder;", vm.RefVal(v.NewString(k)), vm.RefVal(v.NewString(val)))
			}
		}
		res, exc := v.CallVirtual(hb, "build", "()Lokhttp3/Headers;")
		if exc == nil && res.Ref != nil {
			return res, nil
		}
		return vm.RefVal(v.NewObject("Lokhttp3/Headers;")), nil
	})
	v.RegisterHostClass("Lokhttp3/WasmAnyResponseBuilder;", "Lokhttp3/Response$Builder;")
	v.RegisterNative("Lokhttp3/WasmAnyResponse;", "newBuilder", "()Lokhttp3/Response$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := v.NewObjectWithData("Lokhttp3/WasmAnyResponseBuilder;", self.Data)
		b.SetField("_orig", vm.RefVal(self))
		return vm.RefVal(b), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBuilder;", "body", "(Lokhttp3/ResponseBody;)Lokhttp3/Response$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_body", args[0])
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBuilder;", "build", "()Lokhttp3/Response;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ro := v.NewObjectWithData("Lokhttp3/WasmAnyResponse;", self.Data)
		if b := self.GetField("_body").Ref; b != nil {
			ro.SetField("_customBody", vm.RefVal(b))
		}
		return vm.RefVal(ro), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "string", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewString(string(b))), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "charStream", "()Ljava/io/Reader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		sr := v.NewObject("Ljava/io/StringReader;")
		_, _ = v.CallVirtual(sr, "<init>", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(string(b))))
		return vm.RefVal(sr), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "contentType", "()Lokhttp3/MediaType;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "source", "()Lokio/BufferedSource;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		buf := v.NewObject("Lokio/Buffer;")
		_, _ = v.CallVirtual(buf, "<init>", "()V")
		if len(b) > 0 {
			_, _ = v.CallVirtual(buf, "write", "([B)Lokio/Buffer;", vm.RefVal(v.NewByteArray(b)))
		}
		return vm.RefVal(buf), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "bytes", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "byteStream", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		is := v.NewObject("Ljava/io/ByteArrayInputStream;")
		_, _ = v.CallVirtual(is, "<init>", "([B)V", vm.RefVal(v.NewByteArray(b)))
		return vm.RefVal(is), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "contentLength", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.LongVal(int64(len(b))), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "execute", "()Lokhttp3/Response;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := extractOkReq(self.GetField("req").Ref)
		v.Log("[okhttp] %s %s", r.method, r.url)
		var hr HTTPResponse
		v.YieldGIL(func() {
			hr = e.HTTPFetch(r.method, r.url, r.headers, r.body)
		})
		if hr.Err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", hr.Err.Error())
		}
		v.Log("[okhttp] %d %s (%d bytes)", hr.StatusCode, r.url, len(hr.Body))
		return vm.RefVal(makeOkResp(r, hr)), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "enqueue", "(Lokhttp3/Callback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := args[0].Ref
		callObj := self
		v.PostBg(0, func() {
			r := extractOkReq(callObj.GetField("req").Ref)
			v.Log("[okhttp] %s %s", r.method, r.url)
			var hr HTTPResponse
			v.YieldGIL(func() {
				hr = e.HTTPFetch(r.method, r.url, r.headers, r.body)
			})
			if cb == nil {
				return
			}
			if hr.Err != nil {
				_, _ = v.CallVirtual(cb, "onFailure", "(Lokhttp3/Call;Ljava/io/IOException;)V",
					vm.RefVal(callObj), vm.RefVal(v.NewThrowable("Ljava/io/IOException;", hr.Err.Error())))
				return
			}
			v.Log("[okhttp] %d %s (%d bytes)", hr.StatusCode, r.url, len(hr.Body))
			if _, exc := v.CallVirtual(cb, "onResponse", "(Lokhttp3/Call;Lokhttp3/Response;)V",
				vm.RefVal(callObj), vm.RefVal(makeOkResp(r, hr))); exc != nil {
				v.Log("[okhttp-cb-exc] %s", v.FormatException(exc))
			}
		})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "cancel", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_canceled", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "isCanceled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self != nil && self.GetField("_canceled").Bool()), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "isExecuted", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self != nil && self.GetField("_executed").Bool()), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "request", "()Lokhttp3/Request;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			return self.GetField("req"), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "clone", "()Lokhttp3/Call;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := v.NewObject("Lokhttp3/WasmAnyCall;")
		if self != nil {
			c.SetField("req", self.GetField("req"))
		}
		return vm.RefVal(c), nil
	})
}

func (e *Env) registerOrgJSON() {
	v := e.VM
	v.RegisterHostClass("Lorg/json/JSONObject;", "Ljava/lang/Object;")
	v.RegisterHostClass("Lorg/json/JSONArray;", "Ljava/lang/Object;")
	nullObj := v.NewObject("Ljava/lang/Object;")
	v.RegisterStaticField("Lorg/json/JSONObject;", "NULL", "Ljava/lang/Object;", vm.RefVal(nullObj))

	var goToJSONVal func(any) *vm.Object
	var jsonObjToGo func(*vm.Object) any

	goToJSONVal = func(x any) *vm.Object {
		switch val := x.(type) {
		case nil:
			return nullObj
		case bool:
			return vm.BoxValue(v, "Z", vm.BoolVal(val))
		case float64:
			if !math.IsNaN(val) && !math.IsInf(val, 0) && val >= -9007199254740992 && val <= 9007199254740992 && val == float64(int64(val)) {
				if val >= -2147483648 && val <= 2147483647 {
					return vm.BoxValue(v, "I", vm.IntVal(int32(val)))
				}
				return vm.BoxValue(v, "J", vm.LongVal(int64(val)))
			}
			return vm.BoxValue(v, "D", vm.DoubleVal(val))
		case int64:
			return vm.BoxValue(v, "J", vm.LongVal(val))
		case int32:
			return vm.BoxValue(v, "I", vm.IntVal(val))
		case int:
			return vm.BoxValue(v, "I", vm.IntVal(int32(val)))
		case string:
			return v.NewString(val)
		case map[string]any:
			return v.NewObjectWithData("Lorg/json/JSONObject;", val)
		case *[]any:
			if val == nil {
				s := make([]any, 0)
				val = &s
			}
			return v.NewObjectWithData("Lorg/json/JSONArray;", val)
		case []any:
			s := val
			return v.NewObjectWithData("Lorg/json/JSONArray;", &s)
		default:
			return v.NewString(fmt.Sprint(val))
		}
	}

	jsonObjToGo = func(o *vm.Object) any {
		if o == nil || o == nullObj {
			return nil
		}
		if o.Class == nil {
			return nil
		}
		switch o.Class.Descriptor {
		case "Ljava/lang/String;":
			return v.GoString(o)
		case "Ljava/lang/Boolean;":
			return vm.UnboxValue("Z", o).Bool()
		case "Ljava/lang/Integer;", "Ljava/lang/Short;", "Ljava/lang/Byte;":
			return int(vm.UnboxValue("I", o).Int())
		case "Ljava/lang/Long;":
			return vm.UnboxValue("J", o).Long()
		case "Ljava/lang/Float;":
			return float64(vm.UnboxValue("F", o).Float())
		case "Ljava/lang/Double;":
			return vm.UnboxValue("D", o).Double()
		case "Lorg/json/JSONObject;":
			if m, ok := o.Data.(map[string]any); ok && m != nil {
				return m
			}
			m := make(map[string]any)
			o.Data = m
			return m
		case "Lorg/json/JSONArray;":
			if sp, ok := o.Data.(*[]any); ok && sp != nil {
				return sp
			}
			s := make([]any, 0)
			o.Data = &s
			return &s
		default:
			return v.GoString(o)
		}
	}

	asMap := func(self *vm.Object) map[string]any {
		if m, ok := self.Data.(map[string]any); ok && m != nil {
			return m
		}
		m := make(map[string]any)
		self.Data = m
		return m
	}
	asSlice := func(self *vm.Object) *[]any {
		if sp, ok := self.Data.(*[]any); ok && sp != nil {
			return sp
		}
		s := make([]any, 0)
		self.Data = &s
		return &s
	}

	validJSONFloat := func(f float64) bool {
		return !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	toNum := func(val any) (float64, bool) {
		switch x := val.(type) {
		case float64:
			if !validJSONFloat(x) {
				return 0, false
			}
			return x, true
		case int64:
			return float64(x), true
		case int32:
			return float64(x), true
		case int:
			return float64(x), true
		case json.Number:
			if f, err := x.Float64(); err == nil && validJSONFloat(f) {
				return f, true
			}
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && validJSONFloat(f) {
				return f, true
			}
		}
		return 0, false
	}
	toLong := func(val any) (int64, bool) {
		switch x := val.(type) {
		case int64:
			return x, true
		case int32:
			return int64(x), true
		case int:
			return int64(x), true
		case json.Number:
			if iv, err := x.Int64(); err == nil {
				return iv, true
			}
			if f, err := x.Float64(); err == nil && validJSONFloat(f) {
				return int64(f), true
			}
		case float64:
			if !validJSONFloat(x) {
				return 0, false
			}
			return int64(x), true
		case string:
			s := strings.TrimSpace(x)
			if iv, err := strconv.ParseInt(s, 10, 64); err == nil {
				return iv, true
			}
			if f, err := strconv.ParseFloat(s, 64); err == nil && validJSONFloat(f) {
				return int64(f), true
			}
		}
		return 0, false
	}
	toStr := func(val any) string {
		switch x := val.(type) {
		case nil:
			return "null"
		case string:
			return x
		case int64:
			return strconv.FormatInt(x, 10)
		case int32:
			return strconv.FormatInt(int64(x), 10)
		case int:
			return strconv.Itoa(x)
		case float64:
			if validJSONFloat(x) && x >= -9007199254740992 && x <= 9007199254740992 && x == float64(int64(x)) {
				return strconv.FormatInt(int64(x), 10)
			}
			return strconv.FormatFloat(x, 'g', -1, 64)
		case bool:
			if x {
				return "true"
			}
			return "false"
		case map[string]any, []any, *[]any:
			b, _ := json.Marshal(x)
			return string(b)
		default:
			return fmt.Sprint(x)
		}
	}
	decodeJSONStrict := func(raw string) (any, error) {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var val any
		if err := dec.Decode(&val); err != nil {
			return nil, err
		}
		return normalizeJSONNumbers(val), nil
	}

	// JSONObject constructors & methods
	v.RegisterNative("Lorg/json/JSONObject;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]any)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "null JSON string")
		}
		raw := strings.TrimSpace(v.GoString(args[0].Ref))
		val, err := decodeJSONStrict(raw)
		m, ok := val.(map[string]any)
		if err != nil || !ok || m == nil {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "invalid JSONObject: "+fmt.Sprint(err))
		}
		self.Data = m
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "<init>", "(Ljava/util/Map;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := make(map[string]any)
		if args[0].Ref != nil {
			if jm, ok := args[0].Ref.Data.(*javaMap); ok {
				for _, ent := range jm.entries {
					m[v.GoString(ent.key)] = jsonObjToGo(ent.val)
				}
			}
		}
		self.Data = m
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "has", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := asMap(self)[v.GoString(args[0].Ref)]
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "isNull", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val, ok := asMap(self)[v.GoString(args[0].Ref)]
		return vm.BoolVal(!ok || val == nil), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(asMap(self)))), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "keys", "()Ljava/util/Iterator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := asMap(self)
		ks := make([]*vm.Object, 0, len(m))
		for k := range m {
			ks = append(ks, v.NewString(k))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: ks})), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;Ljava/lang/Object;)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		asMap(self)[v.GoString(args[0].Ref)] = jsonObjToGo(args[1].Ref)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;I)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		asMap(self)[v.GoString(args[0].Ref)] = int(args[1].Int())
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;J)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		asMap(self)[v.GoString(args[0].Ref)] = args[1].Long()
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;D)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := args[1].Double()
		if !validJSONFloat(d) {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "Forbidden numeric value")
		}
		asMap(self)[v.GoString(args[0].Ref)] = d
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;Z)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		asMap(self)[v.GoString(args[0].Ref)] = args[1].Bool()
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "putOpt", "(Ljava/lang/String;Ljava/lang/Object;)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil && args[1].Ref != nil {
			asMap(self)[v.GoString(args[0].Ref)] = jsonObjToGo(args[1].Ref)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "remove", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		m := asMap(self)
		old, ok := m[k]
		if !ok {
			return vm.NullVal(), nil
		}
		delete(m, k)
		return vm.RefVal(goToJSONVal(old)), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "opt", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val, ok := asMap(self)[v.GoString(args[0].Ref)]
		if !ok {
			return vm.NullVal(), nil
		}
		return vm.RefVal(goToJSONVal(val)), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "get", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		val, ok := asMap(self)[k]
		if !ok {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "No value for "+k)
		}
		return vm.RefVal(goToJSONVal(val)), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optString", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val, ok := asMap(self)[v.GoString(args[0].Ref)]
		if !ok || val == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		return vm.RefVal(v.NewString(toStr(val))), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optString", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		val, ok := asMap(self)[v.GoString(args[0].Ref)]
		if !ok || val == nil {
			return args[1], nil
		}
		return vm.RefVal(v.NewString(toStr(val))), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getString", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		val, ok := asMap(self)[k]
		if !ok || val == nil {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "No string for "+k)
		}
		return vm.RefVal(v.NewString(toStr(val))), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optInt", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optInt", "(Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.IntVal(int32(n)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getInt", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if n, ok := toNum(asMap(self)[k]); ok {
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(0), v.NewThrowable("Lorg/json/JSONException;", "No int for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optLong", "(Ljava/lang/String;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toLong(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.LongVal(n), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optLong", "(Ljava/lang/String;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toLong(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.LongVal(n), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getLong", "(Ljava/lang/String;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if n, ok := toLong(asMap(self)[k]); ok {
			return vm.LongVal(n), nil
		}
		return vm.LongVal(0), v.NewThrowable("Lorg/json/JSONException;", "No long for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getDouble", "(Ljava/lang/String;)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if n, ok := toNum(asMap(self)[k]); ok {
			return vm.DoubleVal(n), nil
		}
		return vm.DoubleVal(0), v.NewThrowable("Lorg/json/JSONException;", "No double for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optDouble", "(Ljava/lang/String;)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.DoubleVal(n), nil
		}
		return vm.DoubleVal(math.NaN()), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optDouble", "(Ljava/lang/String;D)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.DoubleVal(n), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optBoolean", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, ok := asMap(self)[v.GoString(args[0].Ref)].(bool); ok {
			return vm.BoolVal(b), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optBoolean", "(Ljava/lang/String;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, ok := asMap(self)[v.GoString(args[0].Ref)].(bool); ok {
			return vm.BoolVal(b), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getBoolean", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if b, ok := asMap(self)[k].(bool); ok {
			return vm.BoolVal(b), nil
		}
		return vm.BoolVal(false), v.NewThrowable("Lorg/json/JSONException;", "No boolean for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if sub, ok := asMap(self)[v.GoString(args[0].Ref)].(map[string]any); ok {
			return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONObject;", sub)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getJSONObject", "(Ljava/lang/String;)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if sub, ok := asMap(self)[k].(map[string]any); ok {
			return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONObject;", sub)), nil
		}
		return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "No JSONObject for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		m := asMap(self)
		switch sub := m[k].(type) {
		case *[]any:
			if sub != nil {
				return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", sub)), nil
			}
		case []any:
			sp := &sub
			m[k] = sp
			return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", sp)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		m := asMap(self)
		switch sub := m[k].(type) {
		case *[]any:
			if sub != nil {
				return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", sub)), nil
			}
		case []any:
			sp := &sub
			m[k] = sp
			return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", sp)), nil
		}
		return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "No JSONArray for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := json.Marshal(asMap(self))
		return vm.RefVal(v.NewString(string(b))), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		indent := strings.Repeat(" ", int(args[0].Int()))
		b, _ := json.MarshalIndent(asMap(self), "", indent)
		return vm.RefVal(v.NewString(string(b))), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "quote", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(v.NewString("null")), nil
		}
		b, _ := json.Marshal(v.GoString(args[0].Ref))
		return vm.RefVal(v.NewString(string(b))), nil
	})

	// JSONArray
	v.RegisterNative("Lorg/json/JSONArray;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := make([]any, 0)
		self.Data = &s
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "null JSON string")
		}
		raw := strings.TrimSpace(v.GoString(args[0].Ref))
		val, err := decodeJSONStrict(raw)
		sp, ok := val.(*[]any)
		if err != nil || !ok || sp == nil {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "invalid JSONArray")
		}
		self.Data = sp
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(*asSlice(self)))), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "put", "(Ljava/lang/Object;)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sp := asSlice(self)
		*sp = append(*sp, jsonObjToGo(args[0].Ref))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "put", "(I)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sp := asSlice(self)
		*sp = append(*sp, int(args[0].Int()))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "put", "(J)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sp := asSlice(self)
		*sp = append(*sp, args[0].Long())
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "put", "(D)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := args[0].Double()
		if !validJSONFloat(d) {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "Forbidden numeric value")
		}
		sp := asSlice(self)
		*sp = append(*sp, d)
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "put", "(Z)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sp := asSlice(self)
		*sp = append(*sp, args[0].Bool())
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "opt", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := *asSlice(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(s) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(goToJSONVal(s[idx])), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "get", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := *asSlice(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(s) {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "index out of range")
		}
		return vm.RefVal(goToJSONVal(s[idx])), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optJSONObject", "(I)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := *asSlice(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(s) {
			if m, ok := s[idx].(map[string]any); ok {
				return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONObject;", m)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getJSONObject", "(I)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := *asSlice(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(s) {
			if m, ok := s[idx].(map[string]any); ok {
				return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONObject;", m)), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "no JSONObject at index")
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := *asSlice(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(s) {
			return vm.RefVal(v.NewString(toStr(s[idx]))), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := *asSlice(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(s) {
			return vm.RefVal(v.NewString(toStr(s[idx]))), nil
		}
		return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "no string at index")
	})
	v.RegisterNative("Lorg/json/JSONArray;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := json.Marshal(*asSlice(self))
		return vm.RefVal(v.NewString(string(b))), nil
	})
	jsonArrElem := func(self *vm.Object, idx int) (any, bool) {
		s := *asSlice(self)
		if idx < 0 || idx >= len(s) || s[idx] == nil {
			return nil, false
		}
		return s[idx], true
	}
	jsonToFloat := func(val any) (float64, bool) {
		return toNum(val)
	}
	jsonToBool := func(val any) (bool, bool) {
		switch tv := val.(type) {
		case bool:
			return tv, true
		case string:
			if strings.EqualFold(tv, "true") {
				return true, true
			}
			if strings.EqualFold(tv, "false") {
				return false, true
			}
		}
		return false, false
	}
	v.RegisterNative("Lorg/json/JSONArray;", "isNull", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		_, ok := jsonArrElem(self, int(args[0].Int()))
		return vm.BoolVal(!ok), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getInt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if f, ok2 := jsonToFloat(val); ok2 {
				return vm.IntVal(int32(f)), nil
			}
		}
		return vm.IntVal(0), v.NewThrowable("Lorg/json/JSONException;", "not an int")
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optInt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if f, ok2 := jsonToFloat(val); ok2 {
				return vm.IntVal(int32(f)), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optInt", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if f, ok2 := jsonToFloat(val); ok2 {
				return vm.IntVal(int32(f)), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getLong", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if n, ok2 := toLong(val); ok2 {
				return vm.LongVal(n), nil
			}
		}
		return vm.LongVal(0), v.NewThrowable("Lorg/json/JSONException;", "not a long")
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optLong", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if n, ok2 := toLong(val); ok2 {
				return vm.LongVal(n), nil
			}
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optLong", "(IJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if n, ok2 := toLong(val); ok2 {
				return vm.LongVal(n), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getDouble", "(I)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if f, ok2 := jsonToFloat(val); ok2 {
				return vm.DoubleVal(f), nil
			}
		}
		return vm.DoubleVal(0), v.NewThrowable("Lorg/json/JSONException;", "not a double")
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optDouble", "(I)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if f, ok2 := jsonToFloat(val); ok2 {
				return vm.DoubleVal(f), nil
			}
		}
		return vm.DoubleVal(math.NaN()), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optDouble", "(ID)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if f, ok2 := jsonToFloat(val); ok2 {
				return vm.DoubleVal(f), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getBoolean", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if b, ok2 := jsonToBool(val); ok2 {
				return vm.BoolVal(b), nil
			}
		}
		return vm.BoolVal(false), v.NewThrowable("Lorg/json/JSONException;", "not a boolean")
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optBoolean", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if b, ok2 := jsonToBool(val); ok2 {
				return vm.BoolVal(b), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optBoolean", "(IZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := jsonArrElem(self, int(args[0].Int())); ok {
			if b, ok2 := jsonToBool(val); ok2 {
				return vm.BoolVal(b), nil
			}
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "optJSONArray", "(I)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		sp := asSlice(self)
		if idx >= 0 && idx < len(*sp) && (*sp)[idx] != nil {
			switch sub := (*sp)[idx].(type) {
			case *[]any:
				if sub != nil {
					return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", sub)), nil
				}
			case []any:
				child := &sub
				(*sp)[idx] = child
				return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", child)), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "getJSONArray", "(I)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		sp := asSlice(self)
		if idx >= 0 && idx < len(*sp) && (*sp)[idx] != nil {
			switch sub := (*sp)[idx].(type) {
			case *[]any:
				if sub != nil {
					return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", sub)), nil
				}
			case []any:
				child := &sub
				(*sp)[idx] = child
				return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", child)), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "not a JSONArray")
	})

	// org.json.JSONTokener (UTF-16 code unit indexing + surrogate-pair decoding)
	type jsonTokState struct {
		src string
		u16 []uint16
		pos int
	}
	v.RegisterHostClass("Lorg/json/JSONTokener;", "Ljava/lang/Object;")
	v.RegisterNative("Lorg/json/JSONTokener;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := ""
		if args[0].Ref != nil {
			s = v.GoString(args[0].Ref)
		}
		self.Data = &jsonTokState{src: s, u16: utf16.Encode([]rune(s))}
		return vm.NullVal(), nil
	})
	getTok := func(self *vm.Object) *jsonTokState {
		if st, ok := self.Data.(*jsonTokState); ok && st != nil {
			return st
		}
		st := &jsonTokState{}
		self.Data = st
		return st
	}
	nextCleanChar := func(st *jsonTokState) (uint16, bool) {
		for st.pos < len(st.u16) {
			c := st.u16[st.pos]
			st.pos++
			switch c {
			case '/':
				if st.pos >= len(st.u16) {
					return '/', true
				}
				switch st.u16[st.pos] {
				case '*':
					st.pos++
					closed := false
					for st.pos+1 < len(st.u16) {
						if st.u16[st.pos] == '*' && st.u16[st.pos+1] == '/' {
							st.pos += 2
							closed = true
							break
						}
						st.pos++
					}
					if !closed {
						st.pos = len(st.u16)
						return 0, false
					}
				case '/':
					st.pos++
					for st.pos < len(st.u16) && st.u16[st.pos] != '\n' && st.u16[st.pos] != '\r' {
						st.pos++
					}
				default:
					return '/', true
				}
			case '#':
				for st.pos < len(st.u16) && st.u16[st.pos] != '\n' && st.u16[st.pos] != '\r' {
					st.pos++
				}
			default:
				if c > ' ' {
					return c, true
				}
			}
		}
		return 0, true
	}
	readTokString := func(st *jsonTokState, quote uint16) (string, *vm.Object) {
		outU16 := make([]uint16, 0, 32)
		for st.pos < len(st.u16) {
			c := st.u16[st.pos]
			st.pos++
			if c == quote {
				return string(utf16.Decode(outU16)), nil
			}
			if c == '\n' || c == '\r' {
				return "", v.NewThrowable("Lorg/json/JSONException;", "Unterminated string")
			}
			if c == '\\' {
				if st.pos >= len(st.u16) {
					return "", v.NewThrowable("Lorg/json/JSONException;", "Unterminated escape")
				}
				esc := st.u16[st.pos]
				st.pos++
				switch esc {
				case 'b':
					outU16 = append(outU16, '\b')
				case 't':
					outU16 = append(outU16, '\t')
				case 'n':
					outU16 = append(outU16, '\n')
				case 'f':
					outU16 = append(outU16, '\f')
				case 'r':
					outU16 = append(outU16, '\r')
				case 'u':
					if st.pos+4 > len(st.u16) {
						return "", v.NewThrowable("Lorg/json/JSONException;", "Invalid unicode escape")
					}
					hexStr := string(utf16.Decode(st.u16[st.pos : st.pos+4]))
					u, err := strconv.ParseUint(hexStr, 16, 16)
					if err != nil {
						return "", v.NewThrowable("Lorg/json/JSONException;", "Invalid unicode escape")
					}
					st.pos += 4
					outU16 = append(outU16, uint16(u))
				default:
					outU16 = append(outU16, esc)
				}
				continue
			}
			outU16 = append(outU16, c)
		}
		return "", v.NewThrowable("Lorg/json/JSONException;", "Unterminated string")
	}
	v.RegisterNative("Lorg/json/JSONTokener;", "nextValue", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		ch, ok := nextCleanChar(st)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "Unclosed comment")
		}
		if ch == 0 {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "End of input")
		}
		if ch == '"' || ch == '\'' {
			s, exc := readTokString(st, ch)
			if exc != nil {
				return vm.NullVal(), exc
			}
			return vm.RefVal(v.NewString(s)), nil
		}
		st.pos--
		i := st.pos
		tail := string(utf16.Decode(st.u16[i:]))
		dec := json.NewDecoder(strings.NewReader(tail))
		dec.UseNumber()
		var val any
		if err := dec.Decode(&val); err != nil {
			st.pos = i
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", err.Error())
		}
		consumedBytes := int(dec.InputOffset())
		if consumedBytes > len(tail) {
			consumedBytes = len(tail)
		}
		st.pos = i + len(utf16.Encode([]rune(tail[:consumedBytes])))
		val = normalizeJSONNumbers(val)
		return vm.RefVal(goToJSONVal(val)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "more", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		return vm.BoolVal(st.pos < len(st.u16)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "back", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		if st.pos > 0 {
			st.pos--
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "nextClean", "()C", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		ch, ok := nextCleanChar(st)
		if !ok {
			return vm.IntVal(0), v.NewThrowable("Lorg/json/JSONException;", "Unclosed comment")
		}
		return vm.IntVal(int32(ch)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "next", "()C", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		if st.pos >= len(st.u16) {
			return vm.IntVal(0), nil
		}
		c := st.u16[st.pos]
		st.pos++
		return vm.IntVal(int32(c)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "next", "(C)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		want := uint16(args[0].Int())
		var got uint16
		if st.pos < len(st.u16) {
			got = st.u16[st.pos]
			st.pos++
		}
		if got != want {
			return vm.IntVal(0), v.NewThrowable("Lorg/json/JSONException;", "Expected char mismatch")
		}
		return vm.IntVal(int32(got)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "next", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		n := int(args[0].Int())
		if n < 0 || st.pos+n > len(st.u16) {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "Out of bounds")
		}
		sub := string(utf16.Decode(st.u16[st.pos : st.pos+n]))
		st.pos += n
		return vm.RefVal(v.NewString(sub)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "nextString", "(C)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		s, exc := readTokString(st, uint16(args[0].Int()))
		if exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "nextTo", "(C)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		delim := uint16(args[0].Int())
		start := st.pos
		for st.pos < len(st.u16) {
			c := st.u16[st.pos]
			if c == delim || c == '\n' || c == '\r' {
				break
			}
			st.pos++
		}
		return vm.RefVal(v.NewString(strings.TrimSpace(string(utf16.Decode(st.u16[start:st.pos]))))), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "nextTo", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "excluded is null")
		}
		exclU16 := utf16.Encode([]rune(v.GoString(args[0].Ref)))
		st := getTok(self)
		start := st.pos
		for st.pos < len(st.u16) {
			c := st.u16[st.pos]
			if c == '\n' || c == '\r' {
				break
			}
			hit := false
			for _, ex := range exclU16 {
				if c == ex {
					hit = true
					break
				}
			}
			if hit {
				break
			}
			st.pos++
		}
		return vm.RefVal(v.NewString(strings.TrimSpace(string(utf16.Decode(st.u16[start:st.pos]))))), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "skipPast", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		thruU16 := utf16.Encode([]rune(v.GoString(args[0].Ref)))
		if len(thruU16) == 0 {
			return vm.NullVal(), nil
		}
		for i := st.pos; i+len(thruU16) <= len(st.u16); i++ {
			match := true
			for j := range thruU16 {
				if st.u16[i+j] != thruU16[j] {
					match = false
					break
				}
			}
			if match {
				st.pos = i + len(thruU16)
				return vm.NullVal(), nil
			}
		}
		st.pos = len(st.u16)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "syntaxError", "(Ljava/lang/String;)Lorg/json/JSONException;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		return vm.RefVal(v.NewThrowable("Lorg/json/JSONException;", fmt.Sprintf("%s at character %d", v.GoString(args[0].Ref), st.pos))), nil
	})
	v.RegisterNative("Lorg/json/JSONTokener;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st := getTok(self)
		return vm.RefVal(v.NewString(fmt.Sprintf(" at character %d of %s", st.pos, st.src))), nil
	})
}

func normalizeJSONNumbers(val any) any {
	switch x := val.(type) {
	case json.Number:
		if iv, err := x.Int64(); err == nil {
			if iv >= math.MinInt32 && iv <= math.MaxInt32 {
				return int(iv)
			}
			return iv
		}
		if fv, err := x.Float64(); err == nil {
			return fv
		}
		return x.String()
	case []any:
		for i := range x {
			x[i] = normalizeJSONNumbers(x[i])
		}
		s := x
		return &s
	case *[]any:
		if x != nil {
			for i := range *x {
				(*x)[i] = normalizeJSONNumbers((*x)[i])
			}
		}
		return x
	case map[string]any:
		for k, v := range x {
			x[k] = normalizeJSONNumbers(v)
		}
		return x
	default:
		return val
	}
}

// org.xmlpull.v1.XmlPullParser + android.util.Xml
type xmlEvent struct {
	typed     map[string]dex.XMLAttr
	depth     int32
	kind      int32 // 0=START_DOC, 1=END_DOC, 2=START_TAG, 3=END_TAG, 4=TEXT
	ns        string
	name      string
	text      string
	attrs     map[string]string
	attrOrder [][2]string
	attrNS    []string
}

type xmlPullState struct {
	events []xmlEvent
	pos    int
}

func tokenizeXML(r io.Reader) []xmlEvent {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	events := []xmlEvent{{kind: 0, depth: 0}}
	var depth int32
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			attrs := make(map[string]string, len(t.Attr))
			order := make([][2]string, 0, len(t.Attr))
			nsList := make([]string, 0, len(t.Attr))
			for _, a := range t.Attr {
				if a.Name.Local == "xmlns" || a.Name.Space == "xmlns" {
					continue
				}
				attrs[a.Name.Local] = a.Value
				if a.Name.Space != "" {
					attrs[a.Name.Space+"|"+a.Name.Local] = a.Value
				}
				order = append(order, [2]string{a.Name.Local, a.Value})
				nsList = append(nsList, a.Name.Space)
			}
			events = append(events, xmlEvent{kind: 2, depth: depth, ns: t.Name.Space, name: t.Name.Local, attrs: attrs, attrOrder: order, attrNS: nsList})
		case xml.EndElement:
			events = append(events, xmlEvent{kind: 3, depth: depth, ns: t.Name.Space, name: t.Name.Local})
			if depth > 0 {
				depth--
			}
		case xml.CharData:
			s := string(t)
			if len(s) > 0 {
				events = append(events, xmlEvent{kind: 4, depth: depth, text: s})
			}
		}
	}
	events = append(events, xmlEvent{kind: 1, depth: 0})
	return events
}

func (e *Env) registerXMLPull() {
	v := e.VM
	v.RegisterHostClass("Lorg/xmlpull/v1/XmlPullParser;", "Ljava/lang/Object;")
	v.RegisterHostClass("Lorg/xmlpull/v1/XmlPullParserFactory;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/util/Xml;", "Ljava/lang/Object;")

	newParser := func() *vm.Object {
		return v.NewObjectWithData("Lorg/xmlpull/v1/XmlPullParser;", &xmlPullState{
			events: []xmlEvent{{kind: 0}, {kind: 1}},
			pos:    0,
		})
	}
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParserFactory;", "newInstance", "()Lorg/xmlpull/v1/XmlPullParserFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Lorg/xmlpull/v1/XmlPullParserFactory;")), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParserFactory;", "setNamespaceAware", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParserFactory;", "newPullParser", "()Lorg/xmlpull/v1/XmlPullParser;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newParser()), nil
	})
	v.RegisterNative("Landroid/util/Xml;", "newPullParser", "()Lorg/xmlpull/v1/XmlPullParser;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newParser()), nil
	})

	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "setFeature", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "setInput", "(Ljava/io/Reader;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		rdr := args[0].Ref
		if rdr != nil {
			if rh, ok := rdr.Data.(io.Reader); ok {
				self.Data = &xmlPullState{events: tokenizeXML(rh), pos: 0}
				return vm.NullVal(), nil
			}
			cbuf := v.NewArray("[C", 4096)
			var sb strings.Builder
			for iter := 0; iter < 4096; iter++ {
				n, exc := v.CallVirtual(rdr, "read", "([C)I", vm.RefVal(cbuf))
				if exc != nil || n.Int() <= 0 {
					break
				}
				chars := cbuf.Ints()[:n.Int()]
				for _, ch := range chars {
					sb.WriteRune(rune(uint16(ch)))
				}
			}
			self.Data = &xmlPullState{events: tokenizeXML(strings.NewReader(sb.String())), pos: 0}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "setInput", "(Ljava/io/InputStream;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		is := args[0].Ref
		if is != nil {
			if rh, ok := is.Data.(io.Reader); ok {
				self.Data = &xmlPullState{events: tokenizeXML(rh), pos: 0}
				return vm.NullVal(), nil
			}
			bbuf := v.NewArray("[B", 4096)
			var raw bytes.Buffer
			for iter := 0; iter < 4096; iter++ {
				n, exc := v.CallVirtual(is, "read", "([B)I", vm.RefVal(bbuf))
				if exc != nil || n.Int() <= 0 {
					break
				}
				raw.Write(bbuf.Bytes()[:n.Int()])
			}
			self.Data = &xmlPullState{events: tokenizeXML(&raw), pos: 0}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getEventType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.IntVal(1), nil
		}
		return vm.IntVal(st.events[st.pos].kind), nil
	})
	next := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil {
			return vm.IntVal(1), nil
		}
		if st.pos+1 < len(st.events) {
			st.pos++
		}
		return vm.IntVal(st.events[st.pos].kind), nil
	}
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "next", "()I", next)
	// The events hold no comments, processing instructions or DOCTYPE, and CDATA
	// is plain text, so the token stream is the event stream.
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "nextToken", "()I", next)
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "nextText", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil {
			return vm.RefVal(v.NewString("")), nil
		}
		var sb strings.Builder
		for st.pos+1 < len(st.events) {
			st.pos++
			ev := st.events[st.pos]
			if ev.kind == 4 {
				sb.WriteString(ev.text)
			} else if ev.kind == 3 || ev.kind == 1 {
				break
			}
		}
		return vm.RefVal(v.NewString(sb.String())), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(st.events[st.pos].name)), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getText", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(st.events[st.pos].text)), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getAttributeValue", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.NullVal(), nil
		}
		name := v.GoString(args[1].Ref)
		if args[0].Ref != nil {
			if ns := v.GoString(args[0].Ref); ns != "" {
				if val, ok := st.events[st.pos].attrs[ns+"|"+name]; ok {
					return vm.RefVal(v.NewString(val)), nil
				}
			}
		}
		if val, ok := st.events[st.pos].attrs[name]; ok {
			return vm.RefVal(v.NewString(val)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getDepth", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(st.events[st.pos].depth), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getAttributeCount", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil || st.pos >= len(st.events) || st.events[st.pos].kind != 2 {
			return vm.IntVal(-1), nil
		}
		ev := st.events[st.pos]
		if ev.attrOrder != nil {
			return vm.IntVal(int32(len(ev.attrOrder))), nil
		}
		return vm.IntVal(int32(len(ev.typed))), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getAttributeName", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		idx := int(args[0].Int())
		if st != nil && st.pos < len(st.events) && idx >= 0 && idx < len(st.events[st.pos].attrOrder) {
			return vm.RefVal(v.NewString(st.events[st.pos].attrOrder[idx][0])), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getAttributeValue", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		idx := int(args[0].Int())
		if st != nil && st.pos < len(st.events) && idx >= 0 && idx < len(st.events[st.pos].attrOrder) {
			return vm.RefVal(v.NewString(st.events[st.pos].attrOrder[idx][1])), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getAttributeNamespace", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		idx := int(args[0].Int())
		if st != nil && st.pos < len(st.events) && idx >= 0 && idx < len(st.events[st.pos].attrNS) {
			return vm.RefVal(v.NewString(st.events[st.pos].attrNS[idx])), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "getNamespace", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st != nil && st.pos < len(st.events) {
			return vm.RefVal(v.NewString(st.events[st.pos].ns)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "isEmptyElementTag", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st != nil && st.pos+1 < len(st.events) && st.events[st.pos].kind == 2 {
			next := st.events[st.pos+1]
			return vm.BoolVal(next.kind == 3 && next.name == st.events[st.pos].name && next.depth == st.events[st.pos].depth), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterHostClass("Lorg/xmlpull/v1/XmlPullParserException;", "Ljava/lang/Exception;")
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "nextTag", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil {
			return vm.IntVal(1), v.NewThrowable("Lorg/xmlpull/v1/XmlPullParserException;", "parser not initialized")
		}
		if st.pos+1 < len(st.events) {
			st.pos++
		}
		for st.pos < len(st.events) && st.events[st.pos].kind == 4 && strings.TrimSpace(st.events[st.pos].text) == "" {
			if st.pos+1 >= len(st.events) {
				break
			}
			st.pos++
		}
		k := st.events[st.pos].kind
		if k != 2 && k != 3 {
			return vm.IntVal(k), v.NewThrowable("Lorg/xmlpull/v1/XmlPullParserException;", fmt.Sprintf("expected START_TAG or END_TAG, got %d", k))
		}
		return vm.IntVal(k), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "require", "(ILjava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		var ev xmlEvent
		if st != nil && st.pos < len(st.events) {
			ev = st.events[st.pos]
		} else {
			ev = xmlEvent{kind: 1}
		}
		wantType := args[0].Int()
		if ev.kind != wantType {
			return vm.NullVal(), v.NewThrowable("Lorg/xmlpull/v1/XmlPullParserException;", fmt.Sprintf("expected event %d, got %d", wantType, ev.kind))
		}
		if args[1].Ref != nil {
			wantNS := v.GoString(args[1].Ref)
			if wantNS != ev.ns {
				return vm.NullVal(), v.NewThrowable("Lorg/xmlpull/v1/XmlPullParserException;", fmt.Sprintf("expected namespace %q, got %q", wantNS, ev.ns))
			}
		}
		if args[2].Ref != nil {
			wantName := v.GoString(args[2].Ref)
			if wantName != ev.name {
				return vm.NullVal(), v.NewThrowable("Lorg/xmlpull/v1/XmlPullParserException;", fmt.Sprintf("expected name %q, got %q", wantName, ev.name))
			}
		}
		return vm.NullVal(), nil
	})

	// android.util.JsonReader + android.util.JsonToken
	v.RegisterHostClass("Landroid/util/JsonToken;", "Ljava/lang/Enum;")
	jTokNames := []string{"BEGIN_ARRAY", "END_ARRAY", "BEGIN_OBJECT", "END_OBJECT", "NAME", "STRING", "NUMBER", "BOOLEAN", "NULL", "END_DOCUMENT"}
	jTokMap := make(map[string]*vm.Object)
	for i, nm := range jTokNames {
		o := v.NewObject("Landroid/util/JsonToken;")
		o.SetField("name", vm.RefVal(v.NewString(nm)))
		o.SetField("ordinal", vm.IntVal(int32(i)))
		v.RegisterStaticField("Landroid/util/JsonToken;", nm, "Landroid/util/JsonToken;", vm.RefVal(o))
		jTokMap[nm] = o
	}
	type jrFrame struct {
		isObj bool
		keys  []string
		obj   map[string]any
		arr   []any
		idx   int
		atKey bool
	}
	type jrState struct {
		stack []*jrFrame
		root  any
		ready bool
	}
	v.RegisterHostClass("Landroid/util/JsonReader;", "Ljava/lang/Object;", "Ljava/io/Closeable;")
	v.RegisterNative("Landroid/util/JsonReader;", "<init>", "(Ljava/io/Reader;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var raw string
		if rdr := args[0].Ref; rdr != nil {
			// Read entire Reader via read([C)I loop or underlying buffer
			buf := v.NewArray("[C", 4096)
			var sb strings.Builder
			for iter := 0; iter < 1024; iter++ {
				n, exc := v.CallVirtual(rdr, "read", "([C)I", vm.RefVal(buf))
				if exc != nil || n.Int() <= 0 {
					break
				}
				for i := 0; i < int(n.Int()); i++ {
					sb.WriteRune(rune(buf.Ints()[i]))
				}
			}
			raw = sb.String()
		}
		var parsed any
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			self.Data = &jrState{root: parsed, ready: true}
		} else {
			self.Data = &jrState{}
		}
		return vm.NullVal(), nil
	})
	jrPeekVal := func(st *jrState) (any, bool, bool) {
		if st == nil {
			return nil, false, false
		}
		if len(st.stack) == 0 {
			if !st.ready {
				return nil, false, false
			}
			return st.root, false, true
		}
		top := st.stack[len(st.stack)-1]
		if top.isObj {
			if top.idx >= len(top.keys) {
				return nil, false, false
			}
			if top.atKey {
				return top.keys[top.idx], true, true
			}
			return top.obj[top.keys[top.idx]], false, true
		}
		if top.idx >= len(top.arr) {
			return nil, false, false
		}
		return top.arr[top.idx], false, true
	}
	jrConsumeVal := func(st *jrState) any {
		val, _, ok := jrPeekVal(st)
		if !ok {
			return nil
		}
		if len(st.stack) == 0 {
			st.ready = false
			return val
		}
		top := st.stack[len(st.stack)-1]
		if top.isObj {
			if top.atKey {
				top.atKey = false
			} else {
				top.idx++
				top.atKey = true
			}
		} else {
			top.idx++
		}
		return val
	}
	v.RegisterNative("Landroid/util/JsonReader;", "beginObject", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val := jrConsumeVal(st)
		m, _ := val.(map[string]any)
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		if st != nil {
			st.stack = append(st.stack, &jrFrame{isObj: true, keys: keys, obj: m, atKey: true})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "endObject", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, _ := self.Data.(*jrState); st != nil && len(st.stack) > 0 {
			st.stack = st.stack[:len(st.stack)-1]
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "beginArray", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val := jrConsumeVal(st)
		arr, _ := val.([]any)
		if st != nil {
			st.stack = append(st.stack, &jrFrame{isObj: false, arr: arr})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "endArray", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, _ := self.Data.(*jrState); st != nil && len(st.stack) > 0 {
			st.stack = st.stack[:len(st.stack)-1]
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "hasNext", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		_, _, ok := jrPeekVal(st)
		return vm.BoolVal(ok), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "peek", "()Landroid/util/JsonToken;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val, isKey, ok := jrPeekVal(st)
		if !ok {
			if st != nil && len(st.stack) > 0 {
				if st.stack[len(st.stack)-1].isObj {
					return vm.RefVal(jTokMap["END_OBJECT"]), nil
				}
				return vm.RefVal(jTokMap["END_ARRAY"]), nil
			}
			return vm.RefVal(jTokMap["END_DOCUMENT"]), nil
		}
		if isKey {
			return vm.RefVal(jTokMap["NAME"]), nil
		}
		switch val.(type) {
		case nil:
			return vm.RefVal(jTokMap["NULL"]), nil
		case bool:
			return vm.RefVal(jTokMap["BOOLEAN"]), nil
		case float64:
			return vm.RefVal(jTokMap["NUMBER"]), nil
		case string:
			return vm.RefVal(jTokMap["STRING"]), nil
		case map[string]any:
			return vm.RefVal(jTokMap["BEGIN_OBJECT"]), nil
		case []any:
			return vm.RefVal(jTokMap["BEGIN_ARRAY"]), nil
		default:
			return vm.RefVal(jTokMap["NULL"]), nil
		}
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		s, _ := jrConsumeVal(st).(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val := jrConsumeVal(st)
		if s, ok := val.(string); ok {
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.RefVal(v.NewString(fmt.Sprintf("%v", val))), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextLong", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val := jrConsumeVal(st)
		switch x := val.(type) {
		case float64:
			return vm.LongVal(int64(x)), nil
		case string:
			n, _ := strconv.ParseInt(x, 10, 64)
			return vm.LongVal(n), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val := jrConsumeVal(st)
		switch x := val.(type) {
		case float64:
			return vm.IntVal(int32(x)), nil
		case string:
			n, _ := strconv.ParseInt(x, 10, 32)
			return vm.IntVal(int32(n)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextDouble", "()D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		val := jrConsumeVal(st)
		switch x := val.(type) {
		case float64:
			return vm.DoubleVal(x), nil
		case string:
			f, _ := strconv.ParseFloat(x, 64)
			return vm.DoubleVal(f), nil
		}
		return vm.DoubleVal(0), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextBoolean", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		b, _ := jrConsumeVal(st).(bool)
		return vm.BoolVal(b), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "nextNull", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		jrConsumeVal(st)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "skipValue", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*jrState)
		jrConsumeVal(st)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/JsonReader;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
}

// Xml.asAttributeSet is a live view of the pull parser. TypedArray takes
// its own snapshot of the current tag when obtainStyledAttributes runs.
func currentAttributes(o *vm.Object) map[string]dex.XMLAttr {
	// Programmatic View constructors often pass a null AttributeSet.
	if o == nil {
		return nil
	}
	switch data := o.Data.(type) {
	case map[string]dex.XMLAttr:
		return data
	case *xmlPullState:
		if data == nil || data.pos < 0 || data.pos >= len(data.events) {
			return nil
		}
		ev := data.events[data.pos]
		if ev.typed != nil {
			return ev.typed
		}
		attrs := make(map[string]dex.XMLAttr, len(ev.attrs))
		for k, v := range ev.attrs {
			attrs[k] = dex.XMLAttr{Name: k, RawValue: v, DataType: 3}
		}
		return attrs
	}
	return nil
}
