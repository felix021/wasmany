package rt

import (
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestWebViewSettingsUserAgentPropagation(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.APKFiles["assets/index.html"] = []byte("<p>Hello</p>")

	wv := v.NewObject(webViewClass)
	settingsVal := callWebTest(t, v, wv, "getSettings", "()Landroid/webkit/WebSettings;")
	settings := settingsVal.Ref
	if settings == nil {
		t.Fatal("getSettings returned nil")
	}

	// Default Android Chrome Mobile UA is exposed on WebSettings and in UI snapshot.
	defUA := v.GoString(callWebTest(t, v, settings, "getUserAgentString", "()Ljava/lang/String;").Ref)
	if !strings.Contains(defUA, "Android") || !strings.Contains(defUA, "Chrome/") {
		t.Fatalf("unexpected default Android WebView UA: %q", defUA)
	}
	callWebTest(t, v, wv, "loadUrl", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("file:///android_asset/index.html")))
	snap := e.ExportUI()
	if snap.WebView == nil || snap.WebView.UserAgent != defUA {
		t.Fatalf("expected snapshot WebView UserAgent=%q, got %+v", defUA, snap.WebView)
	}

	// setUserAgentString updates WebSettings, invalidates snapshot cache, and propagates custom UA.
	const customUA = "Mozilla/5.0 (Linux; Android 15; TestDevice) AppleWebKit/537.36 Chrome/130.0.0.0 Mobile Safari/537.36 CustomApp/1.0"
	callWebTest(t, v, settings, "setUserAgentString", "(Ljava/lang/String;)V", vm.RefVal(v.NewString(customUA)))
	if got := v.GoString(callWebTest(t, v, settings, "getUserAgentString", "()Ljava/lang/String;").Ref); got != customUA {
		t.Fatalf("getUserAgentString after set = %q, want %q", got, customUA)
	}
	snap2 := e.ExportUI()
	if snap2.WebView == nil || snap2.WebView.UserAgent != customUA {
		t.Fatalf("expected updated snapshot UserAgent=%q, got %+v", customUA, snap2.WebView)
	}

	// Clearing custom UA resets back to default Android Chrome Mobile UA.
	callWebTest(t, v, settings, "setUserAgentString", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("")))
	if got := v.GoString(callWebTest(t, v, settings, "getUserAgentString", "()Ljava/lang/String;").Ref); got != defUA {
		t.Fatalf("getUserAgentString after clear = %q, want %q", got, defUA)
	}
	snap3 := e.ExportUI()
	if snap3.WebView == nil || snap3.WebView.UserAgent != defUA {
		t.Fatalf("expected reset snapshot UserAgent=%q, got %+v", defUA, snap3.WebView)
	}
}
