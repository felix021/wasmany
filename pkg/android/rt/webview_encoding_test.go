package rt

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestWebViewEncodedData(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	view := v.NewObject(webViewClass)
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	load := func(data, kind, encoding string) {
		callWebTest(t, v, view, "loadData", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", str(data), str(kind), str(encoding))
	}
	load("%3Cb%3EA+B%20%23%3C/b%3E", "text/html", "UTF-8")
	if e.ActiveWebHTML != "<b>A+B #</b>" {
		t.Fatalf("percent decoding: %q", e.ActiveWebHTML)
	}
	load(base64.StdEncoding.EncodeToString([]byte("<b>caf\xe9</b>")), "text/plain;charset=iso-8859-1", "base64")
	want := "<pre>&lt;b&gt;café&lt;/b&gt;</pre>"
	if e.ActiveWebHTML != want {
		t.Fatalf("base64 plaintext: %q", e.ActiveWebHTML)
	}
	callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", str("data:text/html,%E4%B8%AD%25#section"))
	if e.ActiveWebHTML != "中%" {
		t.Fatal(e.ActiveWebHTML)
	}
	callWebTest(t, v, view, "goBack", "()V")
	if e.ActiveWebHTML != want {
		t.Fatalf("history: %q", e.ActiveWebHTML)
	}
	callWebTest(t, v, view, "loadDataWithBaseURL", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", str("https://docs.example.invalid/"), str("A%20B"), str("text/html"), str("base64"), vm.NullVal())
	if e.ActiveWebHTML != "A%20B" {
		t.Fatal("non-data base decoded literal content")
	}
}

func TestWebViewResponseEncoding(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	v.RegisterHostClass(webTestClient, webViewClientClass)
	view := attachWebTestClient(t, e)
	const page = "https://docs.example.invalid/"
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	v.RegisterNative(webTestClient, "shouldInterceptRequest", "(Landroid/webkit/WebView;Ljava/lang/String;)Landroid/webkit/WebResourceResponse;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		obj := v.NewObject("Landroid/webkit/WebResourceResponse;")
		callWebTest(t, v, obj, "setMimeType", "(Ljava/lang/String;)V", str("text/html"))
		callWebTest(t, v, obj, "setEncoding", "(Ljava/lang/String;)V", str("UTF-16LE"))
		if x := callWebTest(t, v, obj, "getEncoding", "()Ljava/lang/String;"); v.GoString(x.Ref) != "UTF-16LE" {
			t.Fatal("encoding missing")
		}
		obj.SetField("data", vm.RefVal(v.NewObjectWithData("Ljava/io/InputStream;", &ioInStream{r: strings.NewReader("A\x00\x2d\x4e")})))
		return vm.RefVal(obj), nil
	})
	callWebTest(t, v, view, "loadUrl", "(Ljava/lang/String;)V", str(page))
	if e.ActiveWebHTML != "A中" {
		t.Fatalf("main response: %q", e.ActiveWebHTML)
	}
	n := e.getViewNode(view)
	_, mime, _, data, ok := e.InterceptWebResource(n.ID, n.webRevision, page+"raw", "GET", nil)
	if !ok || !strings.Contains(mime, "UTF-16LE") || string(data) != "A\x00\x2d\x4e" {
		t.Fatalf("binary response changed: %s %x", mime, data)
	}
}

func TestWebViewDataCharsetAndBounds(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		code      int32
	}{
		{"data:text/html;charset=GB2312,%D6%D0%CE%C4", "中文", 0},
		{"data:text/html;charset=GBK,%FD%93", "龘", 0},
		{"data:text/html;charset=GBK,%EF%BB%BF%E4%B8%AD", "中", 0},
		{"data:text/html;base64,5Lit5paH", "中文", 0},
		{"data:text/html;base64,invalid!", "", webErrorBadURL},
		{"data:text/html", "", webErrorBadURL},
	} {
		if got, code := webDataDocument(tc.raw); got != tc.want || code != tc.code {
			t.Errorf("%s = %q %d", tc.raw, got, code)
		}
	}
}
