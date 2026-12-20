package rt

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func webCookieManagerForTest(t *testing.T, e *Env) *vm.Object {
	t.Helper()
	got, exc := e.VM.CallStatic(webCookieManager, "getInstance", "()"+webCookieManager)
	if got.Ref == nil || exc != nil {
		t.Fatalf("CookieManager.getInstance: %v, %v", got, exc)
	}
	return got.Ref
}

func TestWebCookieManagerSessionAndCallbacks(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	manager := webCookieManagerForTest(t, e)
	if webCookieManagerForTest(t, e) != manager {
		t.Fatal("CookieManager singleton changed within the session")
	}
	const callbackClass = "Ltest/WebCookieCallback;"
	v.RegisterHostClass(callbackClass, "Ljava/lang/Object;", webValueCallback)
	var callbacks []bool
	v.RegisterNative(callbackClass, "onReceiveValue", "(Ljava/lang/Object;)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[0].Ref.Class.Descriptor != "Ljava/lang/Boolean;" {
			t.Errorf("CookieManager callback did not receive a boxed Boolean: %v", args[0])
		}
		if e.ActiveThread != e.MainThread {
			t.Error("CookieManager callback was not dispatched on the guest main queue")
		}
		callbacks = append(callbacks, vm.UnboxValue("Z", args[0].Ref).Bool())
		return vm.NullVal(), nil
	})
	callback := vm.RefVal(v.NewObject(callbackClass))
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	const target = "https://web.example.invalid/account/home"
	get := func(raw string) string {
		return v.GoString(callWebTest(t, v, manager, "getCookie", "(Ljava/lang/String;)Ljava/lang/String;", str(raw)).Ref)
	}
	const set = "(Ljava/lang/String;Ljava/lang/String;)V"
	const asyncSet = "(Ljava/lang/String;Ljava/lang/String;" + webValueCallback + ")V"
	const asyncDelete = "(" + webValueCallback + ")V"
	callWebTest(t, v, manager, "setCookie", asyncSet, str(target), str("session=open; Path=/account; Secure"), callback)
	callWebTest(t, v, manager, "setCookie", set, str(target), str("remember=yes; Path=/; Max-Age=3600; HttpOnly"))
	if len(callbacks) != 0 {
		t.Fatal("setCookie callback ran inline")
	}
	v.DrainQueues(0)
	if !slices.Equal(callbacks, []bool{true}) ||
		get(target) != "session=open; remember=yes" ||
		get("http://web.example.invalid/account/home") != "remember=yes" ||
		get("https://web.example.invalid/accounting/home") != "remember=yes" {
		t.Fatalf("unexpected cookies or callback: %q, %v", get(target), callbacks)
	}

	callWebTest(t, v, manager, "setAcceptCookie", "(Z)V", vm.BoolVal(false))
	if callWebTest(t, v, manager, "acceptCookie", "()Z").Bool() || get(target) != "session=open; remember=yes" {
		t.Fatal("disabling automatic cookies should preserve readable entries")
	}
	callWebTest(t, v, manager, "setCookie", asyncSet, str(target), str("disabled=bad"), callback)
	v.DrainQueues(0)
	if !slices.Equal(callbacks, []bool{true, false}) || strings.Contains(get(target), "disabled=") {
		t.Fatalf("disabled setCookie = %q, %v", get(target), callbacks)
	}
	callWebTest(t, v, manager, "setAcceptCookie", "(Z)V", vm.BoolVal(true))
	callWebTest(t, v, manager, "removeSessionCookies", asyncDelete, callback)
	callWebTest(t, v, manager, "removeSessionCookies", asyncDelete, callback)
	if get(target) != "remember=yes" || len(callbacks) != 2 {
		t.Fatal("session removal removed a persistent entry or invoked callback inline")
	}
	v.DrainQueues(0)
	if !slices.Equal(callbacks, []bool{true, false, true, false}) {
		t.Fatalf("session removal callbacks = %v", callbacks)
	}

	_, other := newTestAndroidEnv(t)
	if mgr := webCookieManagerForTest(t, other); mgr == manager ||
		callWebTest(t, other.VM, mgr, "hasCookies", "()Z").Bool() {
		t.Fatal("cookie store leaked to another Android session")
	}
	callWebTest(t, v, manager, "removeAllCookies", asyncDelete, callback)
	v.DrainQueues(0)
	if !callbacks[len(callbacks)-1] || callWebTest(t, v, manager, "getCookie", "(Ljava/lang/String;)Ljava/lang/String;", str(target)).Ref != nil {
		t.Fatalf("removeAllCookies left entries or reported failure: %v", callbacks)
	}
}

func TestWebCookieInterceptionScopeAndCredentials(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	v.RegisterHostClass(webTestClient, webViewClientClass)
	view := attachWebTestClient(t, e)
	other := attachWebTestClient(t, e)
	manager := webCookieManagerForTest(t, e)
	const top = "https://main.example.invalid/app/"
	const third = "https://third.example.invalid/frame"
	e.webCookies.SetLine(top, "main=stored; Path=/")
	e.webCookies.SetLine(third, "third=stored; Path=/")
	var observed []string
	v.RegisterNative(webTestClient, "shouldInterceptRequest",
		"(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;",
		func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			req := args[1].Ref
			raw := v.GoString(req.GetField("url").Ref)
			headers := req.GetField("headers").Ref.Data.(*javaMap)
			for _, name := range []string{"cOoKiE", "Cookie2"} {
				if val, _ := headers.get(v, v.NewString(name)); val != nil {
					t.Errorf("forwarded untrusted %s", name)
				}
			}
			cookie, _ := headers.get(v, v.NewString("Cookie"))
			observed = append(observed, v.GoString(cookie))
			response := v.NewObject("Landroid/webkit/WebResourceResponse;")
			m := &javaMap{}
			m.put(v, v.NewString("sEt-CoOkIe"), v.NewString("received="+strings.TrimPrefix(raw[strings.LastIndex(raw, "/"):], "/")+"; Path=/"))
			m.put(v, v.NewString("Set-Cookie2"), v.NewString("obsolete=never"))
			m.put(v, v.NewString("x-not-cookie"), v.NewString("visible"))
			if strings.HasSuffix(raw, "/redirect") {
				response.SetField("status", vm.IntVal(302))
				m.put(v, v.NewString("Location"), v.NewString(third))
			}
			response.SetField("headers", vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", m)))
			if strings.HasSuffix(raw, "/stale") {
				callWebTest(t, v, args[0].Ref, "destroy", "()V")
			}
			return vm.RefVal(response), nil
		})
	load := func(view *vm.Object) {
		callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(top+"page")))
	}
	load(other)
	load(view)
	callWebTest(t, v, manager, "setAcceptThirdPartyCookies", "("+webViewClass+"Z)V", vm.RefVal(view), vm.BoolVal(false))
	if callWebTest(t, v, manager, "acceptThirdPartyCookies", "("+webViewClass+")Z", vm.RefVal(other)).Bool() {
		t.Fatal("another WebView accepted third-party cookies by default")
	}

	req := func(target string, allow, handled bool) {
		t.Helper()
		n := e.getViewNode(view)
		_, _, headers, _, ok := e.InterceptWebResourceWithCredentials(n.ID, n.webRevision, target, "GET",
			map[string]string{"cOoKiE": "host=private", "Cookie2": "obsolete=private"}, allow)
		if ok != handled {
			t.Fatalf("handled %s = %t, want %t", target, ok, handled)
		}
		if ok {
			for name := range headers {
				if strings.EqualFold(name, "Set-Cookie") || strings.EqualFold(name, "Set-Cookie2") {
					t.Fatalf("cookie headers leaked to host: %v", headers)
				}
			}
			if headers["x-not-cookie"] != "visible" {
				t.Fatalf("unrelated response header was lost: %v", headers)
			}
		}
	}
	req(top+"omit", false, true)
	if observed[len(observed)-1] != "" || e.webCookies.Header(top) != "main=stored; received=page" {
		t.Fatalf("credential-free response modified cookie state: %v", observed)
	}
	req(third, true, true)
	if observed[len(observed)-1] != "" || e.webCookies.Header(third) != "third=stored" {
		t.Fatal("third-party block did not apply in both directions")
	}
	callWebTest(t, v, manager, "setAcceptThirdPartyCookies", "("+webViewClass+"Z)V", vm.RefVal(view), vm.BoolVal(true))
	if callWebTest(t, v, manager, "acceptThirdPartyCookies", "("+webViewClass+")Z", vm.RefVal(other)).Bool() {
		t.Fatal("third-party acceptance leaked to another WebView")
	}
	req(third, true, true)
	if observed[len(observed)-1] != "third=stored" || e.webCookies.Header(third) != "third=stored; received=frame" {
		t.Fatal("third-party policy did not enable both directions")
	}
	req(top+"own", true, true)
	if observed[len(observed)-1] != "main=stored; received=page" || e.webCookies.Header(top) != "main=stored; received=own" {
		t.Fatalf("first-party cookies did not round trip: %v", observed)
	}
	req(top+"redirect", true, true)
	if e.webCookies.Header(top) != "main=stored; received=redirect" ||
		e.webCookies.Header(third) != "third=stored; received=frame" {
		t.Fatal("redirect response cookies were not bound to the response origin")
	}
	req(top+"stale", true, false)
	if e.webCookies.Header(top) != "main=stored; received=redirect" {
		t.Fatal("discarded WebView response modified the cookie store")
	}
}

func TestSDKWebClientCookies(t *testing.T) {
	name := os.Getenv("WASMANY_WEBCLIENT_APK")
	if name == "" {
		t.Skip("set WASMANY_WEBCLIENT_APK to the APK built with ANDROID_GUEST=webclient")
	}
	apk, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	_, e := newTestAndroidEnv(t)
	e.HTTPFetch = func(string, string, map[string]string, []byte) HTTPResponse {
		t.Error("SDK sample attempted a host network request")
		return HTTPResponse{}
	}
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	const base = "https://docs.example.invalid/article/"
	if e.ActiveWebView == nil {
		t.Fatal("SDK sample did not lay out a WebView")
	}
	view, _ := e.ActiveWebView.Data.(*ViewNode)
	if view == nil || !view.webIntercepted {
		t.Fatal("SDK WebView main-frame request missed the guest interceptor")
	}
	get := func(path string, allow bool) (int, string) {
		t.Helper()
		code, _, headers, data, ok := e.InterceptWebResourceWithCredentials(view.ID, view.webRevision,
			base+path, "GET", map[string]string{"x-test": "ok"}, allow)
		if !ok {
			t.Fatalf("SDK interceptor did not handle %s", path)
		}
		for name := range headers {
			if strings.EqualFold(name, "Set-Cookie") {
				t.Fatalf("host saw response cookie from %s", path)
			}
		}
		return code, string(data)
	}
	if code, body := get("omit", false); code != 200 || body != "omitted" {
		t.Fatalf("credential-free SDK response = %d %q", code, body)
	}
	if code, body := get("data?v=1", true); code != 201 || body != "内容" {
		t.Fatalf("credentialed SDK response = %d %q", code, body)
	}
	if code, body := get("cookie-check", true); code != 200 || body != "ok" {
		t.Fatalf("SDK cookie check = %d %q", code, body)
	}
}
