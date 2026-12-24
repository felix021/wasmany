package frameworks

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestWebInterceptRequestAsyncSchemeTaskCompletion(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	// Register a mock WKURLSchemeHandler whose response arrives after >120 pump
	// iterations (via delayed AsyncQueue dispatch), simulating Tauri's async IPC.
	const handlerClass = "TestAsyncSchemeHandler"
	rt.AddMethod(handlerClass, "webView:startURLSchemeTask:", func(rt *objc.Runtime, self uint64, sel string) {
		task := rt.CPU.X[3]
		rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{
			Due: time.Now().Add(450 * time.Millisecond),
			Fn: func() {
				if ho := rt.HostObjs[task]; ho != nil {
					if td, ok := ho.Data.(*schemeTaskData); ok {
						td.status = 200
						td.mime = "application/json"
						td.body = append(td.body, []byte(`{"ok":true}`)...)
						td.done = true
					}
				}
			},
		})
	})

	cfg := rt.AllocHostObj("WKWebViewConfiguration", nil)
	handler := rt.AllocHostObj(handlerClass, nil)
	env.wkSchemeHandlers[cfg] = map[string]uint64{"ipc": handler}
	wv := rt.AllocHostObj("WKWebView", nil)
	rt.EnsureHostObj(wv).Props["configuration"] = cfg
	env.ActiveWebView = wv

	status, mime, _, body, handled := env.WebInterceptRequest("ipc://localhost/ping", "POST", nil, nil)
	if !handled {
		t.Fatal("expected WebInterceptRequest to handle ipc:// scheme")
	}
	if status != 200 || mime != "application/json" || string(body) != `{"ok":true}` {
		t.Fatalf("got status=%d mime=%q body=%q, want 200 application/json {\"ok\":true}", status, mime, string(body))
	}
}

func TestWebInterceptRequestDidFailWithErrorReturnsJSONError(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	const handlerClass = "TestFailSchemeHandler"
	rt.AddMethod(handlerClass, "webView:startURLSchemeTask:", func(rt *objc.Runtime, self uint64, sel string) {
		task := rt.CPU.X[3]
		errObj := env.MakeNSError("TestDomain", 42, "scheme failure reason")
		rt.CallObjC(task, "didFailWithError:", errObj)
	})

	cfg := rt.AllocHostObj("WKWebViewConfiguration", nil)
	handler := rt.AllocHostObj(handlerClass, nil)
	env.wkSchemeHandlers[cfg] = map[string]uint64{"ipc": handler}
	wv := rt.AllocHostObj("WKWebView", nil)
	rt.EnsureHostObj(wv).Props["configuration"] = cfg
	env.ActiveWebView = wv

	status, mime, hdrs, body, handled := env.WebInterceptRequest("ipc://localhost/fail", "POST", nil, nil)
	if !handled {
		t.Fatal("expected handled=true")
	}
	if status != 500 || mime != "application/json" || hdrs["Content-Type"] != "application/json" {
		t.Fatalf("expected 500 application/json, got status=%d mime=%q hdrs=%v", status, mime, hdrs)
	}
	var msg string
	if err := json.Unmarshal(body, &msg); err != nil || !strings.Contains(msg, "scheme failure reason") {
		t.Fatalf("expected JSON error string containing reason, got %q (err=%v)", string(body), err)
	}
}

func TestIOSWKWebViewUserAgentSnapshotAndAppName(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	cfg := rt.AllocHostObj("WKWebViewConfiguration", nil)
	rt.CallObjC(cfg, "setApplicationNameForUserAgent:", rt.MakeNSString("TestApp/3.1"))
	env.wkSchemeHandlers[cfg] = map[string]uint64{"ipc": rt.AllocHostObj("NSObject", nil)}

	wv := rt.AllocHostObj("WKWebView", nil)
	rt.EnsureHostObj(wv).Props["configuration"] = cfg
	vn := env.getView(wv)
	vn.WebURL = "tauri://localhost/index.html"
	vn.WebHTML = "<html><body>ok</body></html>"
	env.ActiveWebView = wv
	env.ActiveWebURL = vn.WebURL
	env.ActiveWebHTML = vn.WebHTML

	snap := env.ExportActiveWebView()
	if snap == nil || !strings.Contains(snap.UserAgent, "iPhone") || !strings.HasSuffix(snap.UserAgent, "TestApp/3.1") {
		t.Fatalf("expected iPhone UA suffixed with TestApp/3.1, got %+v", snap)
	}

	rt.CallObjC(wv, "setCustomUserAgent:", rt.MakeNSString("CustomWKUA/9.0"))
	snap2 := env.ExportActiveWebView()
	if snap2 == nil || snap2.UserAgent != "CustomWKUA/9.0" {
		t.Fatalf("expected customUserAgent override, got %+v", snap2)
	}
}
