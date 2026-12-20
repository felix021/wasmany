package rt

import (
	"net/url"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	webCookieManager = "Landroid/webkit/CookieManager;"
	webValueCallback = "Landroid/webkit/ValueCallback;"
)

func (e *Env) postWebCookieResult(callback *vm.Object, success bool) {
	if callback == nil {
		return
	}
	v := e.VM
	v.PostMain(0, func() {
		result := vm.RefVal(vm.BoxValue(v, "Z", vm.BoolVal(success)))
		if _, exc := v.CallVirtual(callback, "onReceiveValue", "(Ljava/lang/Object;)V", result); exc != nil {
			v.Log("[web] CookieManager callback: %s", v.FormatException(exc))
		}
	})
}

func (e *Env) registerWebCookies() {
	v := e.VM
	v.RegisterHostClass(webCookieManager, "Ljava/lang/Object;")
	v.RegisterHostInterface(webValueCallback)
	instance := v.NewObject(webCookieManager)
	v.RegisterNative(webCookieManager, "getInstance", "()"+webCookieManager, func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(instance), nil
	})
	v.RegisterNative(webCookieManager, "getCookie", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		header := e.webCookies.LookupHeader(v.GoString(args[0].Ref))
		if header == "" {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewString(header)), nil
	})
	for _, desc := range []string{"(Ljava/lang/String;Ljava/lang/String;)V", "(Ljava/lang/String;Ljava/lang/String;" + webValueCallback + ")V"} {
		v.RegisterNative(webCookieManager, "setCookie", desc, func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ok := e.webCookies.SetLine(v.GoString(args[0].Ref), v.GoString(args[1].Ref))
			if len(args) == 3 {
				e.postWebCookieResult(args[2].Ref, ok)
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(webCookieManager, "setAcceptCookie", "(Z)V", func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.webCookies.SetEnabled(args[0].Bool())
		return vm.NullVal(), nil
	})
	v.RegisterNative(webCookieManager, "acceptCookie", "()Z", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.webCookies.Enabled()), nil
	})
	v.RegisterNative(webCookieManager, "setAcceptThirdPartyCookies", "("+webViewClass+"Z)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "WebView")
		}
		e.getViewNode(args[0].Ref).webThirdPartyCookies = args[1].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative(webCookieManager, "acceptThirdPartyCookies", "("+webViewClass+")Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "WebView")
		}
		return vm.BoolVal(e.getViewNode(args[0].Ref).webThirdPartyCookies), nil
	})
	v.RegisterNative(webCookieManager, "hasCookies", "()Z", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(len(e.webCookies.All()) != 0), nil
	})
	for _, remove := range []struct {
		name, desc  string
		sessionOnly bool
	}{
		{"removeSessionCookie", "()V", true},
		{"removeAllCookie", "()V", false},
		{"removeSessionCookies", "(" + webValueCallback + ")V", true},
		{"removeAllCookies", "(" + webValueCallback + ")V", false},
	} {
		v.RegisterNative(webCookieManager, remove.name, remove.desc, func(_ *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			changed := e.webCookies.Clear(remove.sessionOnly)
			if len(args) != 0 {
				e.postWebCookieResult(args[0].Ref, changed)
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(webCookieManager, "removeExpiredCookie", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		e.webCookies.All() // The jar discards expired entries when enumerating.
		return vm.NullVal(), nil
	})
	// The jar lives with the Android session and only handles HTTP(S).
	v.RegisterNative(webCookieManager, "flush", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative(webCookieManager, "allowFileSchemeCookies", "()Z", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative(webCookieManager, "setAcceptFileSchemeCookies", "(Z)V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
}

func (e *Env) webRequestCookiesAllowed(node *ViewNode, targetURL string, mainFrame bool) bool {
	if node == nil || node.webDestroyed || !e.webCookies.Enabled() {
		return false
	}
	target, err := url.Parse(targetURL)
	if err != nil || target.Hostname() == "" || target.Scheme != "http" && target.Scheme != "https" {
		return false
	}
	if mainFrame {
		return true
	}
	page, err := url.Parse(node.WebURL)
	if err != nil || page.Hostname() == "" || page.Scheme != "http" && page.Scheme != "https" {
		return false
	}
	return node.webThirdPartyCookies ||
		page.Scheme == target.Scheme && strings.EqualFold(page.Hostname(), target.Hostname())
}
