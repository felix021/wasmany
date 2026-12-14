package rt

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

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
		url     string
		method  string
		headers map[string]string
		reqBody bytes.Buffer
		fetched bool
		resp    HTTPResponse
	}
	v.RegisterHostClass("Ljava/net/URLConnection;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/net/HttpURLConnection;", "Ljava/net/URLConnection;")
	v.RegisterHostClass("Ljavax/net/ssl/HttpsURLConnection;", "Ljava/net/HttpURLConnection;")

	// javax.net.ssl & java.net.ProxySelector / SocketFactory (used by bundled OkHttpClient)
	v.RegisterHostClass("Ljava/net/ProxySelector;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/net/ProxySelector;", "getDefault", "()Ljava/net/ProxySelector;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/net/ProxySelector;")), nil
	})
	v.RegisterHostClass("Ljavax/net/SocketFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/net/SocketFactory;", "getDefault", "()Ljavax/net/SocketFactory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljavax/net/SocketFactory;")), nil
	})
	v.RegisterHostClass("Ljavax/net/ssl/SSLSocketFactory;", "Ljavax/net/SocketFactory;")
	v.RegisterHostClass("Ljavax/net/ssl/TrustManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/net/ssl/X509TrustManager;", "Ljava/lang/Object;", "Ljavax/net/ssl/TrustManager;")
	v.RegisterNative("Ljavax/net/ssl/X509TrustManager;", "getAcceptedIssuers", "()[Ljava/security/cert/X509Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Ljava/security/cert/X509Certificate;", 0)), nil
	})
	v.RegisterHostClass("Ljava/util/logging/Logger;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/logging/Logger;", "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Ljava/util/logging/Logger;")), nil
	})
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
		arr.ArrRef[0] = v.NewObject("Ljavax/net/ssl/X509TrustManager;")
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
	v.RegisterHostClass("Ljava/security/Provider;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/Provider;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("AndroidOpenSSL")), nil
	})
	v.RegisterHostClass("Ljava/security/Security;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/Security;", "getProviders", "()[Ljava/security/Provider;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/security/Provider;", 1)
		arr.ArrRef[0] = v.NewObject("Ljava/security/Provider;")
		return vm.RefVal(arr), nil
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

	ensureFetched := func(cs *connState) *vm.Object {
		if cs.fetched {
			if cs.resp.Err != nil {
				return v.NewThrowable("Ljava/io/IOException;", cs.resp.Err.Error())
			}
			return nil
		}
		cs.fetched = true
		v.Log("[net] %s %s", cs.method, cs.url)
		cs.resp = e.HTTPFetch(cs.method, cs.url, cs.headers, cs.reqBody.Bytes())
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
	v.RegisterNative("Ljava/net/HttpURLConnection;", "setRequestMethod", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cs, ok := self.Data.(*connState); ok {
			cs.method = v.GoString(args[0].Ref)
		}
		return vm.NullVal(), nil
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
	for _, bm := range []string{"connectTimeout", "readTimeout", "writeTimeout", "callTimeout", "pingInterval", "retryOnConnectionFailure", "followRedirects", "addInterceptor", "protocols", "dispatcher", "connectionPool", "eventListener", "dns"} {
		v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", bm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Lokhttp3/OkHttpClient$Builder;", "build", "()Lokhttp3/OkHttpClient;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Lokhttp3/OkHttpClient;")), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/OkHttpClient;", "newBuilder", "()Lokhttp3/OkHttpClient$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Lokhttp3/OkHttpClient$Builder;")), nil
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
	v.RegisterNative("Lokhttp3/WasmAnyResponseBody;", "string", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewString(string(b))), nil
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
		hr := e.HTTPFetch(r.method, r.url, r.headers, r.body)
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
			hr := e.HTTPFetch(r.method, r.url, r.headers, r.body)
			if cb == nil {
				return
			}
			if hr.Err != nil {
				_, _ = v.CallVirtual(cb, "onFailure", "(Lokhttp3/Call;Ljava/io/IOException;)V",
					vm.RefVal(callObj), vm.RefVal(v.NewThrowable("Ljava/io/IOException;", hr.Err.Error())))
				return
			}
			v.Log("[okhttp] %d %s (%d bytes)", hr.StatusCode, r.url, len(hr.Body))
			_, _ = v.CallVirtual(cb, "onResponse", "(Lokhttp3/Call;Lokhttp3/Response;)V",
				vm.RefVal(callObj), vm.RefVal(makeOkResp(r, hr)))
		})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lokhttp3/WasmAnyCall;", "cancel", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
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
			return nil
		case bool:
			return vm.BoxValue(v, "Z", vm.BoolVal(val))
		case float64:
			if val == float64(int64(val)) {
				if val >= -2147483648 && val <= 2147483647 {
					return vm.BoxValue(v, "I", vm.IntVal(int32(val)))
				}
				return vm.BoxValue(v, "J", vm.LongVal(int64(val)))
			}
			return vm.BoxValue(v, "D", vm.DoubleVal(val))
		case int64:
			return vm.BoxValue(v, "J", vm.LongVal(val))
		case int:
			return vm.BoxValue(v, "I", vm.IntVal(int32(val)))
		case string:
			return v.NewString(val)
		case map[string]any:
			return v.NewObjectWithData("Lorg/json/JSONObject;", val)
		case []any:
			return v.NewObjectWithData("Lorg/json/JSONArray;", &val)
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
			return float64(vm.UnboxValue("I", o).Int())
		case "Ljava/lang/Long;":
			return float64(vm.UnboxValue("J", o).Long())
		case "Ljava/lang/Float;":
			return float64(vm.UnboxValue("F", o).Float())
		case "Ljava/lang/Double;":
			return vm.UnboxValue("D", o).Double()
		case "Lorg/json/JSONObject;":
			if m, ok := o.Data.(map[string]any); ok {
				return m
			}
			return map[string]any{}
		case "Lorg/json/JSONArray;":
			if sp, ok := o.Data.(*[]any); ok && sp != nil {
				return *sp
			}
			return []any{}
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

	toNum := func(val any) (float64, bool) {
		switch x := val.(type) {
		case float64:
			return x, true
		case int64:
			return float64(x), true
		case int:
			return float64(x), true
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				return f, true
			}
		case bool:
			if x {
				return 1, true
			}
			return 0, true
		}
		return 0, false
	}
	toStr := func(val any) string {
		switch x := val.(type) {
		case nil:
			return ""
		case string:
			return x
		case float64:
			if x == float64(int64(x)) {
				return strconv.FormatInt(int64(x), 10)
			}
			return strconv.FormatFloat(x, 'g', -1, 64)
		case bool:
			if x {
				return "true"
			}
			return "false"
		case map[string]any, []any:
			b, _ := json.Marshal(x)
			return string(b)
		default:
			return fmt.Sprint(x)
		}
	}

	// JSONObject constructors & methods
	v.RegisterNative("Lorg/json/JSONObject;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = make(map[string]any)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw := strings.TrimSpace(v.GoString(args[0].Ref))
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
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
		asMap(self)[v.GoString(args[0].Ref)] = float64(args[1].Int())
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;J)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		asMap(self)[v.GoString(args[0].Ref)] = float64(args[1].Long())
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "put", "(Ljava/lang/String;D)Lorg/json/JSONObject;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		asMap(self)[v.GoString(args[0].Ref)] = args[1].Double()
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
		old := asMap(self)[k]
		delete(asMap(self), k)
		return vm.RefVal(goToJSONVal(old)), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "opt", "(Ljava/lang/String;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(goToJSONVal(asMap(self)[v.GoString(args[0].Ref)])), nil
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
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.LongVal(int64(n)), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optLong", "(Ljava/lang/String;J)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.LongVal(int64(n)), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getLong", "(Ljava/lang/String;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if n, ok := toNum(asMap(self)[k]); ok {
			return vm.LongVal(int64(n)), nil
		}
		return vm.LongVal(0), v.NewThrowable("Lorg/json/JSONException;", "No long for "+k)
	})
	v.RegisterNative("Lorg/json/JSONObject;", "optDouble", "(Ljava/lang/String;)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if n, ok := toNum(asMap(self)[v.GoString(args[0].Ref)]); ok {
			return vm.DoubleVal(n), nil
		}
		return vm.DoubleVal(0), nil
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
		if sub, ok := asMap(self)[v.GoString(args[0].Ref)].([]any); ok {
			return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", &sub)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONObject;", "getJSONArray", "(Ljava/lang/String;)Lorg/json/JSONArray;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		k := v.GoString(args[0].Ref)
		if sub, ok := asMap(self)[k].([]any); ok {
			return vm.RefVal(v.NewObjectWithData("Lorg/json/JSONArray;", &sub)), nil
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

	// JSONArray
	v.RegisterNative("Lorg/json/JSONArray;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := make([]any, 0)
		self.Data = &s
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/json/JSONArray;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw := strings.TrimSpace(v.GoString(args[0].Ref))
		var s []any
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			return vm.NullVal(), v.NewThrowable("Lorg/json/JSONException;", "invalid JSONArray")
		}
		self.Data = &s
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
		*sp = append(*sp, float64(args[0].Int()))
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
}

// org.xmlpull.v1.XmlPullParser + android.util.Xml
type xmlEvent struct {
	kind  int32 // 0=START_DOC, 1=END_DOC, 2=START_TAG, 3=END_TAG, 4=TEXT
	name  string
	text  string
	attrs map[string]string
}

type xmlPullState struct {
	events []xmlEvent
	pos    int
}

func tokenizeXML(r io.Reader) []xmlEvent {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	events := []xmlEvent{{kind: 0}}
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			attrs := make(map[string]string, len(t.Attr))
			for _, a := range t.Attr {
				attrs[a.Name.Local] = a.Value
			}
			events = append(events, xmlEvent{kind: 2, name: t.Name.Local, attrs: attrs})
		case xml.EndElement:
			events = append(events, xmlEvent{kind: 3, name: t.Name.Local})
		case xml.CharData:
			s := string(t)
			if len(s) > 0 {
				events = append(events, xmlEvent{kind: 4, text: s})
			}
		}
	}
	events = append(events, xmlEvent{kind: 1})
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
		if args[0].Ref != nil {
			if s, ok := args[0].Ref.Data.(interface{ Read([]byte) (int, error) }); ok {
				self.Data = &xmlPullState{events: tokenizeXML(s), pos: 0}
				return vm.NullVal(), nil
			}
			// Check our inStream wrapper
			type hasR interface{}
			_ = hasR(nil)
			// Use reflection-free check via type assertion on struct field not exported; read via InputStream
		}
		// Fallback: read via StringReader/InputStream
		if args[0].Ref != nil {
			// inStream is in same package rt!
			type readerHolder interface{ Read([]byte) (int, error) }
			if rh, ok := args[0].Ref.Data.(readerHolder); ok {
				self.Data = &xmlPullState{events: tokenizeXML(rh), pos: 0}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "setInput", "(Ljava/io/InputStream;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if rh, ok := args[0].Ref.Data.(io.Reader); ok {
				self.Data = &xmlPullState{events: tokenizeXML(rh), pos: 0}
			}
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
	v.RegisterNative("Lorg/xmlpull/v1/XmlPullParser;", "next", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*xmlPullState)
		if st == nil {
			return vm.IntVal(1), nil
		}
		if st.pos+1 < len(st.events) {
			st.pos++
		}
		return vm.IntVal(st.events[st.pos].kind), nil
	})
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
		if val, ok := st.events[st.pos].attrs[v.GoString(args[1].Ref)]; ok {
			return vm.RefVal(v.NewString(val)), nil
		}
		return vm.NullVal(), nil
	})
}
