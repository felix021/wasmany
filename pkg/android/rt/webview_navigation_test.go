package rt

import (
	"reflect"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const webTestClient = "Lorg/example/WebTestClient;"

func callWebTest(t *testing.T, v *vm.VM, o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
	t.Helper()
	value, exc := v.CallVirtual(o, name, desc, args...)
	if exc != nil {
		t.Fatalf("%s: %s", name, v.FormatException(exc))
	}
	return value
}

func attachWebTestClient(t *testing.T, e *Env) *vm.Object {
	t.Helper()
	v := e.VM
	view := v.NewObject(webViewClass)
	callWebTest(t, v, view, "setWebViewClient", "(Landroid/webkit/WebViewClient;)V", vm.RefVal(v.NewObject(webTestClient)))
	return view
}

func TestWebViewLocalNavigation(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	v := e.VM
	v.RegisterHostClass(webTestClient, webViewClientClass)
	var events []string
	v.RegisterNative(webTestClient, "onPageStarted", webPageStarted, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		events = append(events, "started "+v.GoString(args[1].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative(webTestClient, "onPageFinished", webPageFinished, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		events = append(events, "finished "+v.GoString(args[1].Ref))
		return vm.NullVal(), nil
	})
	var errorCode int32
	v.RegisterNative(webTestClient, "onReceivedError", webErrorRequest, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		request, err := args[1].Ref, args[2].Ref
		uri := callWebTest(t, v, request, "getUrl", "()Landroid/net/Uri;").Ref
		raw := callWebTest(t, v, uri, "toString", "()Ljava/lang/String;")
		code := callWebTest(t, v, err, "getErrorCode", "()I")
		description := callWebTest(t, v, err, "getDescription", "()Ljava/lang/CharSequence;")
		if !callWebTest(t, v, request, "isForMainFrame", "()Z").Bool() || !strings.HasPrefix(v.GoString(description.Ref), "net::ERR_") {
			t.Fatal("missing main-frame metadata on load failure")
		}
		errorCode = code.Int()
		events = append(events, "error "+v.GoString(raw.Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative(webTestClient, "onReceivedError", webErrorLegacy, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		t.Fatal("modern onReceivedError override was delivered twice")
		return vm.NullVal(), nil
	})
	view := attachWebTestClient(t, e)
	e.RootView = e.getViewNode(view)
	e.PresentedActivity = &ActivityPresentation{}
	e.APKFiles["assets/site A+#?.html"] = []byte("<p>asset</p>")
	e.APKFiles["assets/blank.html"] = []byte{}
	if err := e.VFS.WriteFile("/data/local/café%20.html", []byte("<p>vfs</p>")); err != nil {
		t.Fatal(err)
	}
	if err := e.VFS.WriteFile("/data/local/vfs-only.html", []byte("<p>outside assets</p>")); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		url, html string
		code      int32
	}{
		{"file:///android_asset/dir/../site%20A%2B%23%3F.html?view=basic#heading", "<p>asset</p>", 0},
		{"FILE://LOCALHOST/data/local/caf%C3%A9%2520.html?tab=1#é", "<p>vfs</p>", 0},
		{"file:///android_asset/absent.html?view=basic#heading", "", webErrorFileNotFound},
		{"file:////android_asset/blank.html#ok", "", 0},
		{"file:///android_asset/../data/local/vfs-only.html", "", webErrorFileNotFound},
		{"file:/data/local/caf%C3%A9%2520.html?tab=2#ok", "<p>vfs</p>", 0},
		{"https://example.invalid/remote", "", 0},
		{"file:///data/local/not%ZZvalid.html", "", webErrorBadURL},
		{"file://example.invalid/data/local/vfs-only.html", "", webErrorBadURL},
		{"file:///data/local/empty%00suffix", "", webErrorBadURL},
		{"file:///data/local/not-there.html", "", webErrorFileNotFound},
	} {
		t.Run(tc.url, func(t *testing.T) {
			errorCode = 0
			events = nil
			callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(tc.url)))
			snapshot := e.ExportUI()
			if snapshot.Root.WebHTML != tc.html || snapshot.Root.WebURL != tc.url ||
				snapshot.WebView.HTML != tc.html || snapshot.WebView.URL != tc.url ||
				snapshot.Overlay.WebHTML != tc.html || snapshot.Overlay.WebURL != tc.url {
				t.Fatalf("snapshot did not publish the current document: root=(%q,%q) active=(%q,%q) overlay=(%q,%q)",
					snapshot.Root.WebURL, snapshot.Root.WebHTML, snapshot.WebView.URL, snapshot.WebView.HTML, snapshot.Overlay.WebURL, snapshot.Overlay.WebHTML)
			}
			if len(events) != 0 {
				t.Fatalf("callbacks were synchronous: %q", events)
			}
			v.DrainQueues(0)
			last := "finished "
			if tc.code != 0 {
				last = "error "
			}
			want := []string{"started " + tc.url, last + tc.url}
			if !reflect.DeepEqual(events, want) || errorCode != tc.code {
				t.Fatalf("events=%q error=%d, want %q error=%d", events, errorCode, want, tc.code)
			}
		})
	}
}

func TestWebViewPendingNavigationCallbacks(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	v := e.VM
	v.RegisterHostClass(webTestClient, webViewClientClass)
	e.APKFiles["assets/one.html"] = []byte("one")
	e.APKFiles["assets/two.html"] = []byte("two")

	const one = "file:///android_asset/one.html"
	const two = "file:///android_asset/two.html"
	const missing = "file:///android_asset/missing.html"
	const recovery = "file:///android_asset/recovery.html"
	load := func(view *vm.Object, url string) {
		t.Helper()
		callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(url)))
	}
	var events []string
	v.RegisterNative(webTestClient, "onPageStarted", webPageStarted, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := v.GoString(args[1].Ref)
		events = append(events, "started "+u)
		if u == recovery {
			load(args[0].Ref, two)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(webTestClient, "onPageFinished", webPageFinished, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		events = append(events, "finished "+v.GoString(args[1].Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative(webTestClient, "onReceivedError", webErrorLegacy, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Int() != webErrorFileNotFound || v.GoString(args[2].Ref) != "net::ERR_FILE_NOT_FOUND" {
			t.Fatal("legacy client did not receive the original file error")
		}
		events = append(events, "error "+v.GoString(args[3].Ref))
		return vm.NullVal(), nil
	})
	view := attachWebTestClient(t, e)
	assertEvents := func(want ...string) {
		t.Helper()
		v.DrainQueues(0)
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("callbacks got %q, want %q", events, want)
		}
		events = nil
	}
	load(view, one)
	load(view, missing)
	assertEvents("started "+missing, "error "+missing)

	load(view, missing)
	load(view, two)
	assertEvents("started "+two, "finished "+two)

	load(view, one)
	load(view, one)
	assertEvents("started "+one, "finished "+one)

	load(view, recovery)
	assertEvents("started "+recovery, "started "+two, "finished "+two)

	load(view, missing)
	callWebTest(t, v, view, "loadDataWithBaseURL", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V",
		vm.RefVal(v.NewString("https://example.invalid/base/")), vm.RefVal(v.NewString("<p>inline</p>")), vm.NullVal(), vm.NullVal(), vm.NullVal())
	assertEvents("started https://example.invalid/base/", "finished https://example.invalid/base/")
	if url := callWebTest(t, v, view, "getUrl", "()Ljava/lang/String;"); v.GoString(url.Ref) != "https://example.invalid/base/" {
		t.Fatal("inline document left previous file URL")
	}

	load(view, missing)
	callWebTest(t, v, view, "stopLoading", "()V")
	assertEvents()
	load(view, one)
	callWebTest(t, v, view, "destroy", "()V")
	assertEvents()

	load(view, one)
	assertEvents()
	view = attachWebTestClient(t, e)
	other := attachWebTestClient(t, e)
	load(view, one)
	load(other, two)
	assertEvents("started "+one, "finished "+one, "started "+two, "finished "+two)
}

func TestWebViewNavigationPreservesNetworkInterceptionAndJS(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	v := e.VM
	v.RegisterHostClass(webTestClient, webViewClientClass)
	view := attachWebTestClient(t, e)
	const remote = "https://appassets.androidplatform.net/index.html"
	var intercepted int
	v.RegisterNative(webTestClient, "shouldInterceptRequest", "(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			intercepted++
			u := callWebTest(t, v, view, "getUrl", "()Ljava/lang/String;")
			if args[0].Ref != view || !args[1].Ref.GetField("mainFrame").Bool() ||
				v.GoString(args[1].Ref.GetField("method").Ref) != "GET" || v.GoString(u.Ref) != remote {
				t.Fatal("network request changed")
			}
			obj := v.NewObject("Landroid/webkit/WebResourceResponse;")
			stream := v.NewObjectWithData("Ljava/io/InputStream;", &ioInStream{r: strings.NewReader("<p>intercepted</p>")})
			obj.SetField("data", vm.RefVal(stream))
			return vm.RefVal(obj), nil
		})
	callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(remote)))
	script := ""
	e.OnEvalJS = func(s string) { script = s }
	callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("javascript:document.title")))
	if intercepted != 1 || script != "document.title" || e.ActiveWebURL != remote || e.ActiveWebHTML != "<p>intercepted</p>" {
		t.Fatalf("interception=%d js=%q url=%q body=%q", intercepted, script, e.ActiveWebURL, e.ActiveWebHTML)
	}
}

func TestWebClientLegacyAndEmptyDocument(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	v := e.VM
	v.RegisterHostClass(webTestClient, webViewClientClass)
	view := attachWebTestClient(t, e)
	const origin = "https://local.example.invalid/docs/"
	var urls []string
	v.RegisterNative(webTestClient, "shouldInterceptRequest", "(Landroid/webkit/WebView;Ljava/lang/String;)Landroid/webkit/WebResourceResponse;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		urls = append(urls, v.GoString(args[1].Ref))
		return vm.RefVal(v.NewObject("Landroid/webkit/WebResourceResponse;")), nil
	})
	for _, u := range []string{"file:///android_asset/missing.html", origin} {
		callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(u)))
	}
	if !reflect.DeepEqual(urls, []string{origin}) || e.ActiveWebHTML == "" {
		t.Fatalf("unexpected callbacks %v or empty intercepted page %q", urls, e.ActiveWebHTML)
	}
}

func TestWebResourceRevisionAndClose(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	v := e.VM
	v.RegisterHostClass(webTestClient, webViewClientClass)
	view := attachWebTestClient(t, e)
	const origin = "https://reader.example.invalid/"
	const reader = "Lorg/example/Stream;"
	v.RegisterHostClass(reader, "Ljava/io/InputStream;")
	closed, calls := 0, 0
	v.RegisterNative(reader, "close", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		closed++
		return vm.NullVal(), nil
	})
	v.RegisterNative(webTestClient, "shouldInterceptRequest", "(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		calls++
		obj := v.NewObject("Landroid/webkit/WebResourceResponse;")
		obj.SetField("data", vm.RefVal(v.NewObjectWithData(reader, &ioInStream{r: strings.NewReader("hello")})))
		if calls == 4 {
			callWebTest(t, v, view, "destroy", "()V")
		}
		return vm.RefVal(obj), nil
	})
	callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(origin)))
	n := e.getViewNode(view)
	rev := n.webRevision
	read := func(revision uint64) bool {
		_, _, _, data, ok := e.InterceptWebResource(n.ID, revision, origin+"local.js", "GET", nil)
		if ok && string(data) != "hello" {
			t.Fatal("bad body")
		}
		return ok
	}
	if !read(rev) {
		t.Fatal("current document rejected")
	}
	callWebTest(t, v, view, "reload", "()V")
	if read(rev) || calls != 3 {
		t.Fatal("dispatched a stale request")
	}
	if read(n.webRevision) || read(n.webRevision) || closed != 4 || calls != 4 {
		t.Fatalf("destroy or stream close failed: calls=%d closed=%d", calls, closed)
	}
}
