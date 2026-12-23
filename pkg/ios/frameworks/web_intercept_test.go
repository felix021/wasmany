package frameworks

import (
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
