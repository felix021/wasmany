package rt

import (
	"html"
	"maps"
	"net/url"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	webViewClass       = "Landroid/webkit/WebView;"
	webViewClientClass = "Landroid/webkit/WebViewClient;"
	webErrorClass      = "Landroid/webkit/WebResourceError;"
	webErrorRequest    = "(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;Landroid/webkit/WebResourceError;)V"
	webErrorLegacy     = "(Landroid/webkit/WebView;ILjava/lang/String;Ljava/lang/String;)V"
	webPageStarted     = "(Landroid/webkit/WebView;Ljava/lang/String;Landroid/graphics/Bitmap;)V"
	webPageFinished    = "(Landroid/webkit/WebView;Ljava/lang/String;)V"

	webErrorBadURL       int32 = -12
	webErrorFileNotFound int32 = -14
)

func (e *Env) webViewFile(raw string) (string, int32) {
	p, code := webFilePath(raw, false)
	if code != 0 {
		return "", code
	}
	if asset, ok := strings.CutPrefix(p, webAssetRoot); ok {
		if data, found := e.readWebAsset("assets/" + asset); found {
			return webDocument(data, "text/html"), 0
		}
		return "", webErrorFileNotFound
	}
	if e.VFS != nil {
		if data, found := e.VFS.ReadFileView(p); found {
			return webDocument(data, "text/html"), 0
		}
	}
	return "", webErrorFileNotFound
}

func (e *Env) setWebNavigationPage(node *ViewNode, pageURL, base, html string) {
	node.WebURL, node.WebBaseURL, node.WebHTML = pageURL, base, html
	node.webSnapshot = nil
	node.webBindings = maps.Clone(node.webInterfaces)
	e.WebJSInterfaces = node.webBindings
	e.ActiveWebView = node.Obj
	e.ActiveWebClient = node.Obj.GetField("_wvc").Ref
	e.ActiveWebURL, e.ActiveWebHTML = pageURL, html
	if overlay := e.PresentedActivity; overlay != nil {
		overlay.WebURL, overlay.WebHTML = pageURL, html
	}
}

func (e *Env) queueWebNavigation(node *ViewNode, raw string, errorCode int32) {
	view := node.Obj
	client := view.GetField("_wvc").Ref
	if client == nil {
		return
	}
	generation := node.webNavigation
	current := func() bool {
		return node.webNavigation == generation && view.GetField("_wvc").Ref == client
	}
	v := e.VM
	v.PostMain(0, func() {
		if !current() {
			return
		}
		viewArg, urlArg := vm.RefVal(view), vm.RefVal(v.NewString(raw))
		_, _ = v.CallVirtual(client, "onPageStarted", webPageStarted, viewArg, urlArg, vm.NullVal())
		if !current() {
			return
		}
		if errorCode != 0 {
			notifyWebFileError(v, client, view, raw, errorCode)
			return
		}
		_, _ = v.CallVirtual(client, "onPageFinished", webPageFinished, viewArg, urlArg)
	})
}

func notifyWebFileError(v *vm.VM, client, view *vm.Object, raw string, code int32) {
	description := "net::ERR_FILE_NOT_FOUND"
	if code == webErrorBadURL {
		description = "net::ERR_INVALID_URL"
	}
	req := v.NewObject("Landroid/webkit/WebResourceRequest;")
	req.SetField("url", vm.RefVal(v.NewObjectWithData("Landroid/net/Uri;", raw)))
	req.SetField("method", vm.RefVal(v.NewString("GET")))
	req.SetField("headers", vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", &javaMap{})))
	req.SetField("mainFrame", vm.BoolVal(true))
	failure := v.NewObject(webErrorClass)
	failure.SetField("code", vm.IntVal(code))
	failure.SetField("description", vm.RefVal(v.NewString(description)))
	_, _ = v.CallVirtual(client, "onReceivedError", webErrorRequest, vm.RefVal(view), vm.RefVal(req), vm.RefVal(failure))
}

func (e *Env) registerWebViewNavigation() {
	v := e.VM
	v.RegisterHostClass(webErrorClass, "Ljava/lang/Object;")
	v.RegisterNative(webErrorClass, "getErrorCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("code"), nil
	})
	v.RegisterNative(webErrorClass, "getDescription", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("description"), nil
	})
	// The platform request overload delegates to the legacy URL overload.
	v.RegisterNative(webViewClientClass, "shouldInterceptRequest", "(Landroid/webkit/WebView;Ljava/lang/String;)Landroid/webkit/WebResourceResponse;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(webViewClientClass, "shouldInterceptRequest", "(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u, exc := v.CallVirtual(args[1].Ref.GetField("url").Ref, "toString", "()Ljava/lang/String;")
		if exc != nil {
			return vm.NullVal(), exc
		}
		return v.CallVirtual(self, "shouldInterceptRequest", "(Landroid/webkit/WebView;Ljava/lang/String;)Landroid/webkit/WebResourceResponse;", args[0], u)
	})
	v.RegisterNative(webViewClientClass, "onReceivedError", webErrorLegacy, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(webViewClientClass, "onReceivedError", webErrorRequest, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if request, failure := args[1].Ref, args[2].Ref; request != nil && failure != nil && request.GetField("mainFrame").Bool() {
			u, _ := v.CallVirtual(request.GetField("url").Ref, "toString", "()Ljava/lang/String;")
			return v.CallVirtual(self, "onReceivedError", webErrorLegacy, args[0], failure.GetField("code"), failure.GetField("description"), u)
		}
		return vm.NullVal(), nil
	})
	for _, name := range []string{"stopLoading", "destroy"} {
		v.RegisterNative(webViewClass, name, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			node := e.getViewNode(self)
			node.webNavigation++
			if name == "destroy" {
				node.webDestroyed = true
				node.webCallbacks = nil
				node.webBindings = nil
				node.webHistory, node.webSnapshot, node.webInterfaces = nil, nil, nil
				node.WebURL, node.WebHTML, node.WebBaseURL = "", "", ""
				self.SetField("_wvc", vm.NullVal())
				self.SetField("_wcc", vm.NullVal())
				if e.ActiveWebView == self {
					e.ActiveWebView, e.ActiveWebClient, e.WebJSInterfaces = nil, nil, nil
					e.ActiveWebURL, e.ActiveWebHTML = "", ""
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(webViewClass, "loadUrl", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.NullVal(), nil
		}
		u := v.GoString(args[0].Ref)
		if script, ok := strings.CutPrefix(u, "javascript:"); ok {
			e.evaluateWebScript(self, script, nil)
			return vm.NullVal(), nil
		}

		e.navigateWebPage(e.getViewNode(self), webPage{url: u}, -1)
		return vm.NullVal(), nil
	})
	v.RegisterNative(webViewClass, "loadDataWithBaseURL", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := v.GoString(args[0].Ref)
		if base == "" {
			base = "about:blank"
		}
		data, kind := v.GoString(args[1].Ref), v.GoString(args[2].Ref)
		if len(base) >= 5 && strings.EqualFold(base[:5], "data:") {
			e.navigateWebPage(e.getViewNode(self), webPage{url: webDataURL(data, kind, v.GoString(args[3].Ref))}, -1)
			return vm.NullVal(), nil
		}
		if strings.EqualFold(strings.TrimSpace(strings.SplitN(kind, ";", 2)[0]), "text/plain") {
			data = "<pre>" + html.EscapeString(data) + "</pre>"
		}
		e.navigateWebPage(e.getViewNode(self), webPage{url: base, data: data, inline: true, historyURL: v.GoString(args[4].Ref)}, -1)
		return vm.NullVal(), nil
	})
	e.registerWebData()
	e.registerWebHistory()
}

// A client may issue another navigation while intercepting a request. Only
// the winning navigation commits its page, history and visible revision.
func (e *Env) navigateWebPage(node *ViewNode, page webPage, index int) {
	if node.webDestroyed {
		return
	}
	node.webNavigation++
	generation := node.webNavigation
	u := page.url
	node.WebURL, node.WebBaseURL, node.WebHTML = u, "", ""
	client := node.Obj.GetField("_wvc").Ref
	var document, base string
	var intercepted bool
	var errorCode int32
	if page.inline {
		document, base = page.data, u
	} else if len(u) >= 5 && strings.EqualFold(u[:5], "data:") {
		document, errorCode = webDataDocument(u)
	} else if len(u) >= len("file:") && strings.EqualFold(u[:len("file:")], "file:") {
		document, errorCode = e.webViewFile(u)
	} else if parsed, err := url.Parse(u); err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https") && client != nil {
		if st, mime, _, data, handled := e.interceptWebRequest(node.Obj, client, u, "GET", nil, true, true); handled {
			intercepted = true
			document = webDocument(data, mime)
			if document == "" {
				// An empty response must not fall through to a host network request.
				document = "<html></html>"
			}
			e.VM.Log("[web] Intercepted main frame %s -> status=%d mime=%s len=%dB", u, st, mime, len(data))
		}
	}
	if node.webNavigation != generation {
		return
	}
	if node.webHistory == nil {
		node.webHistory = &webHistory{}
	}
	if index < 0 {
		node.webHistory.push(page)
	} else if node.webHistory.valid(index) && node.webHistory.pages[index] == page {
		node.webHistory.index = index
	}
	node.webIntercepted = intercepted
	node.webCallbacks = nil
	node.webRevision = generation
	e.setWebNavigationPage(node, u, base, document)
	if len(u) >= 5 && strings.EqualFold(u[:5], "data:") {
		e.VM.Log("[web] WebView data document html=%dB", len(document))
	} else {
		e.VM.Log("[web] WebView.loadUrl(%s) html=%dB", u, len(document))
	}
	e.queueWebNavigation(node, u, errorCode)
}

func (e *Env) evaluateWebScript(view *vm.Object, script string, callback *vm.Object) {
	n := e.getViewNode(view)
	if n.webDestroyed {
		return
	}
	if script != "" && n.webRevision != 0 && e.OnEvaluateJS != nil {
		var request uint64
		if callback != nil && len(n.webCallbacks) < 128 {
			if n.webCallbacks == nil {
				n.webCallbacks = make(map[uint64]*vm.Object)
			}
			e.webEvalSeq++
			request = e.webEvalSeq
			n.webCallbacks[request] = callback
		}
		e.OnEvaluateJS(script, n.ID, n.webRevision, request)
		if request != 0 {
			return
		}
	} else if script != "" {
		if e.OnDocumentJS != nil {
			if n.webRevision != 0 {
				e.OnDocumentJS(script, n.ID, n.webRevision)
			}
		} else if e.OnEvalJS != nil {
			e.OnEvalJS(script)
		}
	}
	// A host without a result channel can still run the side effects.
	if callback != nil {
		e.postWebValue(n, callback, "null")
	}
}

func (e *Env) postWebValue(n *ViewNode, callback *vm.Object, value string) {
	revision := n.webRevision
	e.VM.PostMain(0, func() {
		if n.webDestroyed || n.webRevision != revision {
			return
		}
		_, exc := e.VM.CallVirtual(callback, "onReceiveValue", "(Ljava/lang/Object;)V", vm.RefVal(e.VM.NewString(value)))
		if exc != nil {
			e.VM.Log("[web] ValueCallback: %s", e.VM.FormatException(exc))
		}
	})
}

// CompleteWebEvaluation consumes one reply from the originating document.
func (e *Env) CompleteWebEvaluation(id, revision, request uint64, value string) bool {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	n := e.webDocument(id, revision)
	if n == nil || n.webCallbacks[request] == nil {
		return false
	}
	callback := n.webCallbacks[request]
	delete(n.webCallbacks, request)
	e.postWebValue(n, callback, value)
	return true
}
