package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestWebViewBridgeLifecycle(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const bridge = "Lorg/example/Bridge;"
	c := v.RegisterHostClass(bridge, "Ljava/lang/Object;")
	calls := 0
	v.RegisterNative(bridge, "label", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		calls++
		return vm.RefVal(v.NewString(self.Data.(string))), nil
	})
	c.Methods["label()Ljava/lang/String;"].Annotations = []string{"Landroid/webkit/JavascriptInterface;"}
	v.RegisterNative(bridge, "hidden", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		t.Fatal("unannotated method reached")
		return vm.NullVal(), nil
	})
	first, second := v.NewObject(webViewClass), v.NewObject(webViewClass)
	name := vm.RefVal(v.NewString("bridge"))
	add := func(view *vm.Object, label string) {
		callWebTest(t, v, view, "addJavascriptInterface", "(Ljava/lang/Object;Ljava/lang/String;)V", vm.RefVal(v.NewObjectWithData(bridge, label)), name)
	}
	load := func(view *vm.Object) {
		callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("file:///android_asset/page.html")))
	}
	e.APKFiles["assets/page.html"] = []byte("<p>Ready</p>")
	add(first, "one")
	add(second, "two")
	load(first)
	for range 5 {
		if got := e.ExportUI().WebView.JSSyncValues["bridge"]["label"]; got != "one" {
			t.Fatalf("wrong bridge %v", got)
		}
	}
	n := e.getViewNode(first)
	old := n.webRevision
	if calls != 1 {
		t.Fatalf("snapshot repeated getter %d times", calls)
	}
	if _, err := e.CallWebJSInterface("bridge", "hidden", nil); err == nil {
		t.Fatal("no error for hidden method")
	}
	callWebTest(t, v, first, "removeJavascriptInterface", "(Ljava/lang/String;)V", name)
	if len(e.ExportUI().WebView.JSInterfaces) != 1 {
		t.Fatal("removed from already loaded page")
	}
	load(first)
	if len(e.ExportUI().WebView.JSInterfaces) != 0 {
		t.Fatal("removed interface exposed after reload")
	}
	if _, err := e.CallDocumentInterface(n.ID, old, "bridge", "label", nil); err == nil {
		t.Fatal("accepted an expired document")
	}
	load(second)
	if _, err := e.CallDocumentInterface(n.ID, e.getViewNode(second).webRevision, "bridge", "label", nil); err == nil {
		t.Fatal("called a different view's bridge")
	}
	if got := e.ExportUI().WebView.JSSyncValues["bridge"]["label"]; got != "two" {
		t.Fatalf("lost second view: %v", got)
	}
	callWebTest(t, v, second, "destroy", "()V")
	if e.ExportUI().WebView != nil || len(e.WebJSInterfaces) > 0 {
		t.Fatal("destroy retained web content")
	}
}

func TestWebViewSiblingInterfaces(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	const bridge = "Lorg/example/Inline;"
	class := v.RegisterHostClass(bridge, "Ljava/lang/Object;")
	calls := 0
	v.RegisterNative(bridge, "owner", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		calls++
		return vm.RefVal(v.NewString(self.Data.(string))), nil
	})
	class.Methods["owner()Ljava/lang/String;"].Annotations = []string{"Landroid/webkit/JavascriptInterface;"}
	root := e.getViewNode(v.NewObject("Landroid/widget/LinearLayout;"))
	e.RootView = root
	mount := func(label string) *ViewNode {
		view := v.NewObject(webViewClass)
		n := e.getViewNode(view)
		root.Children = append(root.Children, n)
		callWebTest(t, v, view, "addJavascriptInterface", "(Ljava/lang/Object;Ljava/lang/String;)V", vm.RefVal(v.NewObjectWithData(bridge, label)), vm.RefVal(v.NewString("same")))
		callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("data:text/html,body")))
		return n
	}
	a, b := mount("left"), mount("right")
	for range 4 {
		snap := e.ExportUI()
		if snap.Root.Children[0].WebBridge.JSSyncValues["same"]["owner"] != "left" || snap.WebView.JSSyncValues["same"]["owner"] != "right" {
			t.Fatal("wrong bridge")
		}
	}
	if calls != 2 {
		t.Fatalf("getters called %d times", calls)
	}
	callWebTest(t, v, a.Obj, "removeJavascriptInterface", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("same")))
	if label, err := e.CallDocumentInterface(a.ID, a.webRevision, "same", "owner", nil); err != nil || label != "left" {
		t.Fatal(label, err)
	}
	replies := 0
	e.OnDocumentJS = func(script string, id, revision uint64) {
		if id != a.ID || revision != a.webRevision || script != "document.title" {
			t.Error("incorrect script target")
		}
		replies++
	}
	eval := func() {
		callWebTest(t, v, a.Obj, "evaluateJavascript", "(Ljava/lang/String;Landroid/webkit/ValueCallback;)V", vm.RefVal(v.NewString("document.title")), vm.NullVal())
	}
	eval()
	callWebTest(t, v, a.Obj, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("javascript:document.title")))
	old := a.webRevision
	callWebTest(t, v, a.Obj, "reload", "()V")
	if _, err := e.CallDocumentInterface(a.ID, old, "same", "owner", nil); err == nil {
		t.Fatal("expired document accepted")
	}
	if _, err := e.CallDocumentInterface(a.ID, a.webRevision, "same", "owner", nil); err == nil {
		t.Fatal("reload kept removed bridge")
	}
	root.Children = root.Children[:1]
	if _, err := e.CallDocumentInterface(b.ID, b.webRevision, "same", "owner", nil); err == nil {
		t.Fatal("detached document accepted")
	}
	callWebTest(t, v, a.Obj, "destroy", "()V")
	eval()
	if replies != 2 {
		t.Errorf("got %d script calls", replies)
	}
}

func TestWebViewEvaluationReplies(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	const typ = "Lorg/example/Result;"
	v.RegisterHostClass(typ, "Ljava/lang/Object;")
	var values []string
	v.RegisterNative(typ, "onReceiveValue", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		values = append(values, self.Data.(string)+"="+v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	view := v.NewObject(webViewClass)
	n := e.getViewNode(view)
	e.RootView = n
	callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("data:text/html,test")))
	var last uint64
	e.OnEvaluateJS = func(script string, id, rev, req uint64) {
		if id != n.ID || rev != n.webRevision || script != "document.title" {
			t.Fatal("wrong target")
		}
		last = req
	}
	evaluate := func(label string) uint64 {
		callWebTest(t, v, view, "evaluateJavascript", "(Ljava/lang/String;Landroid/webkit/ValueCallback;)V", vm.RefVal(v.NewString("document.title")), vm.RefVal(v.NewObjectWithData(typ, label)))
		return last
	}
	a, b := evaluate("a"), evaluate("b")
	rev := n.webRevision
	if a == 0 || a == b || e.CompleteWebEvaluation(n.ID+1, rev, b, "bad") || e.CompleteWebEvaluation(n.ID, rev+1, b, "bad") {
		t.Fatal("incorrect request identity")
	}
	if !e.CompleteWebEvaluation(n.ID, rev, b, `"文档"`) || e.CompleteWebEvaluation(n.ID, rev, b, "again") || !e.CompleteWebEvaluation(n.ID, rev, a, "42") || len(values) != 0 {
		t.Fatal("callbacks must be queued once")
	}
	v.DrainQueues(0)
	if len(values) != 2 || values[0] != `b="文档"` || values[1] != "a=42" {
		t.Fatal(values)
	}
	pending, queued := evaluate("pending"), evaluate("queued")
	if !e.CompleteWebEvaluation(n.ID, rev, queued, "1") {
		t.Fatal("missing callback")
	}
	callWebTest(t, v, view, "reload", "()V")
	v.DrainQueues(0)
	if len(values) != 2 || len(n.webCallbacks) != 0 || e.CompleteWebEvaluation(n.ID, rev, pending, "1") {
		t.Fatal("callback survived navigation")
	}
	for range 128 {
		evaluate("pending")
	}
	if evaluate("overflow") != 0 || len(n.webCallbacks) != 128 {
		t.Fatal("missing pending limit")
	}
	v.DrainQueues(0)
	if len(values) != 3 || values[2] != "overflow=null" {
		t.Fatal(values)
	}
	callWebTest(t, v, view, "destroy", "()V")
	if len(n.webCallbacks) != 0 {
		t.Fatal("destroy retained callbacks")
	}
}
