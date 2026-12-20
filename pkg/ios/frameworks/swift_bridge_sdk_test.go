package frameworks

import (
	"os"
	"testing"
)

func TestSDKSwiftCollectionBridge(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_SWIFT_BRIDGE_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_SWIFT_BRIDGE_IPA to the IPA built by mobile/tests/swift-bridge/ios/build.sh")
	}
	ipa, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, ipa, nil)
	s := e.ExportUI()
	if node, _ := findTaskNode(s.Root, "UILabel", "Swift bridge passed"); node == nil {
		t.Fatalf("SDK bridge block did not finish: %+v", s.Root)
	}
	if exists, directory := e.VFS.Exists(e.VFS.HomeDir + "/Documents/Swift 桥接 #1"); !exists || !directory {
		t.Fatal("Swift URL did not create the decoded directory")
	}
}
