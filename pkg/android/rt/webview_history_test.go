package rt

import (
	"strconv"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestWebViewIndependentHistory(t *testing.T) {
	e := NewEnv(vm.New(), NewVFS(""))
	v := e.VM
	a, b := v.NewObject(webViewClass), v.NewObject(webViewClass)
	call := func(name, desc string, args ...vm.Val) vm.Val {
		return callWebTest(t, v, a, name, desc, args...)
	}
	load := func(page string) {
		call("loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("file:///android_asset/"+page)))
	}
	for _, page := range []string{"A", "B", "C"} {
		e.APKFiles["assets/"+page] = []byte(page)
	}
	load("A")
	load("B")
	load("B")
	if !call("canGoBack", "()Z").Bool() || call("canGoBackOrForward", "(I)Z", vm.IntVal(-2)).Bool() {
		t.Fatal("reloading the same URL should keep one entry")
	}
	if callWebTest(t, v, b, "getUrl", "()Ljava/lang/String;").Ref != nil || callWebTest(t, v, b, "canGoBack", "()Z").Bool() {
		t.Fatal("another WebView leaked its state")
	}
	copy := call("copyBackForwardList", "()Landroid/webkit/WebBackForwardList;").Ref
	call("goBack", "()V")
	if !call("canGoForward", "()Z").Bool() || e.ActiveWebHTML != "A" {
		t.Fatal("back")
	}
	e.APKFiles["assets/B"] = []byte("updated")
	call("goForward", "()V")
	if e.ActiveWebHTML != "updated" {
		t.Fatal("stale file")
	}
	call("goBack", "()V")
	load("C")
	if call("canGoForward", "()Z").Bool() {
		t.Fatal("stale forward branch")
	}
	item := callWebTest(t, v, copy, "getCurrentItem", "()Landroid/webkit/WebHistoryItem;").Ref
	if got := v.GoString(callWebTest(t, v, item, "getUrl", "()Ljava/lang/String;").Ref); got != "file:///android_asset/B" {
		t.Fatalf("history snapshot changed: %q", got)
	}
	call("loadDataWithBaseURL", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", vm.RefVal(v.NewString("https://example.invalid/")), vm.RefVal(v.NewString("inline")), vm.NullVal(), vm.NullVal(), vm.NullVal())
	call("goBackOrForward", "(I)V", vm.IntVal(-2))
	if e.ActiveWebHTML != "A" {
		t.Fatal("jump")
	}
	call("goBackOrForward", "(I)V", vm.IntVal(2))
	if e.ActiveWebHTML != "inline" {
		t.Fatal("lost inline document")
	}
	call("clearHistory", "()V")
	if call("canGoBack", "()Z").Bool() || e.ActiveWebHTML != "inline" {
		t.Fatal("clear")
	}
}

func TestWebViewHistoryRetention(t *testing.T) {
	var h webHistory
	for i := 0; i < 1000; i++ {
		h.push(webPage{url: strconv.Itoa(i)})
	}
	if len(h.pages) != 50 || h.index != 49 || h.pages[0].url != "950" {
		t.Fatalf("window %d, index %d", len(h.pages), h.index)
	}
	h.index = 1
	h.push(webPage{url: "branch"})
	for _, p := range h.pages[len(h.pages):cap(h.pages)] {
		if p != (webPage{}) {
			t.Fatal("old forward branch retained")
		}
	}
	data := strings.Repeat("x", 1<<20)
	for i := 0; i < 100; i++ {
		h.push(webPage{data: data, inline: true})
	}
	if len(h.pages) != 32 || h.index != 31 {
		t.Fatal("unbounded inline history")
	}
}
