package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestIOSUIPasteboardRoundTripAndCallback(t *testing.T) {
	m := mem.New()
	rt := objc.New(m)
	e := NewEnv(rt, NewVFS(""))
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	var writes []string
	e.OnClipboardWrite = func(text string) {
		writes = append(writes, text)
	}

	pbCls := rt.Classes["UIPasteboard"].Addr
	pb := rt.CallObjC(pbCls, "generalPasteboard")
	if pb == 0 {
		t.Fatal("generalPasteboard returned nil")
	}
	if rt.CallObjC(pb, "hasStrings") != 0 {
		t.Fatal("expected hasStrings == 0 initially")
	}

	rt.CallObjC(pb, "setString:", rt.MakeNSString("ios-copy-text"))
	if e.Clipboard != "ios-copy-text" {
		t.Fatalf("e.Clipboard = %q, want %q", e.Clipboard, "ios-copy-text")
	}
	if len(writes) != 1 || writes[0] != "ios-copy-text" {
		t.Fatalf("OnClipboardWrite calls = %v, want [ios-copy-text]", writes)
	}
	if rt.CallObjC(pb, "hasStrings") != 1 {
		t.Fatal("expected hasStrings == 1 after setString:")
	}
	got := rt.GoString(rt.CallObjC(pb, "string"))
	if got != "ios-copy-text" {
		t.Fatalf("pasteboard.string = %q, want %q", got, "ios-copy-text")
	}
	if rt.CallObjC(pb, "changeCount") != 1 {
		t.Fatalf("changeCount = %d, want 1", rt.CallObjC(pb, "changeCount"))
	}

	rt.CallObjC(pb, "setValue:forPasteboardType:", rt.MakeNSString("via-type"), rt.MakeNSString("public.utf8-plain-text"))
	if e.Clipboard != "via-type" || len(writes) != 2 || writes[1] != "via-type" {
		t.Fatalf("after setValue:forPasteboardType:: Clipboard=%q writes=%v", e.Clipboard, writes)
	}
	if rt.CallObjC(pb, "changeCount") != 2 {
		t.Fatalf("changeCount = %d, want 2", rt.CallObjC(pb, "changeCount"))
	}
}
