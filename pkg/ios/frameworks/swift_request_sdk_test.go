package frameworks

import (
	"os"
	"strings"
	"testing"
)

func TestSDKSwiftURLRequest(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_SWIFT_REQUEST_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_SWIFT_REQUEST_IPA to the IPA built by mobile/tests/swift-request/ios/build.sh")
	}
	ipa, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, ipa, nil)
	snapshot := e.ExportUI()
	if snapshot.Root == nil {
		t.Fatal("SDK request window did not open")
	}
	status, _ := findTaskNode(snapshot.Root, "UILabel", "")
	if status == nil {
		t.Fatal("SDK request status label is missing")
	}
	if status.Text != "Swift request passed" {
		t.Fatalf("SDK request bridge result = %q", status.Text)
	}
	if !strings.HasPrefix(e.ActiveWebURL, "file:///") || !strings.HasSuffix(e.ActiveWebURL, "/bridge%20space%20%2520%20%23%20%E4%B8%AD%E6%96%87.html") {
		t.Fatalf("WKWebView request URL = %q", e.ActiveWebURL)
	}
	if e.ActiveWebHTML != "<title>Swift bundle file URL</title>" {
		t.Fatalf("WKWebView loaded %q", e.ActiveWebHTML)
	}
}
