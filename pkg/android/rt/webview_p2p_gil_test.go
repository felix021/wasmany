package rt

import (
	"bytes"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestAndroidWebInterceptYieldGILAllowsConcurrentDrainQueuesAndFastIPC(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	root := e.getViewNode(v.NewObject("Landroid/widget/LinearLayout;"))
	e.RootView = root

	wv := v.NewObject(webViewClass)
	root.Children = append(root.Children, e.getViewNode(wv))
	e.ActiveWebView = wv

	const clientCls = "Lorg/example/RustWebViewClient;"
	v.RegisterHostClass(clientCls, "Landroid/webkit/WebViewClient;")

	uiChannelDelivered := make(chan struct{})
	v.RegisterNative(clientCls, "shouldInterceptRequest",
		"(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			req := args[1].Ref
			uri := req.GetField("url").Ref
			rawURL, _ := uri.Data.(string)

			makeResp := func(body string) vm.Val {
				resp := v.NewObject("Landroid/webkit/WebResourceResponse;")
				resp.SetField("status", vm.IntVal(200))
				resp.SetField("mime", vm.RefVal(v.NewString("application/json")))
				inObj := v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader([]byte(body))})
				resp.SetField("data", vm.RefVal(inObj))
				return vm.RefVal(resp)
			}

			if rawURL == "http://tauri.localhost/index.html" {
				return makeResp("<html><body>guest-app</body></html>"), nil
			}
			if rawURL == "http://ipc.localhost/p2p_close" {
				return makeResp("null"), nil
			}

			// Simulate Tauri Rust JNI p2p_start posting an on_event Channel callback
			// to the Android main UI queue and blocking inside YieldGIL until the
			// main looper drains it and concurrent IPC stays responsive.
			v.PostMain(0, func() {
				close(uiChannelDelivered)
			})
			v.YieldGIL(func() {
				<-uiChannelDelivered
				time.Sleep(15 * time.Millisecond)
			})
			return makeResp(`{"signalBlob":"v1:android-ice"}`), nil
		})

	client := v.NewObject(clientCls)
	callWebTest(t, v, wv, "setWebViewClient", "(Landroid/webkit/WebViewClient;)V", vm.RefVal(client))
	e.APKFiles["assets/index.html"] = []byte("<html><body>guest-app</body></html>")
	callWebTest(t, v, wv, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("http://tauri.localhost/index.html")))

	node := e.getViewNode(wv)
	rev := node.webRevision

	type interceptRes struct {
		status int
		body   string
		ok     bool
	}
	slowCh := make(chan interceptRes, 1)
	go func() {
		st, _, _, data, ok := e.InterceptWebResourceWithCredentials(node.ID, rev, "http://ipc.localhost/p2p_start", "POST", nil, true)
		slowCh <- interceptRes{status: st, body: string(data), ok: ok}
	}()

	// Wait briefly for p2p_start to enter YieldGIL, then verify:
	// 1) concurrent p2p_close completes immediately without blocking;
	// 2) pumpAndroidALooper's DrainQueues + ExportUI acquire the yielded GIL and run the posted UI callback!
	time.Sleep(10 * time.Millisecond)

	fastStart := time.Now()
	fst, _, _, fdata, fok := e.InterceptWebResourceWithCredentials(node.ID, rev, "http://ipc.localhost/p2p_close", "POST", nil, true)
	if !fok || fst != 200 || string(fdata) != "null" {
		t.Fatalf("concurrent p2p_close failed: ok=%v status=%d body=%q", fok, fst, string(fdata))
	}
	if elapsed := time.Since(fastStart); elapsed > 250*time.Millisecond {
		t.Fatalf("concurrent p2p_close blocked for %v", elapsed)
	}

	v.DrainQueues(24)
	_ = e.ExportUI()

	select {
	case sr := <-slowCh:
		if !sr.ok || sr.status != 200 || sr.body != `{"signalBlob":"v1:android-ice"}` {
			t.Fatalf("p2p_start returned unexpected result: %+v", sr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("p2p_start deadlocked waiting on GIL / DrainQueues")
	}
}
