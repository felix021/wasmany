package rt

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestAndroidClipboardManagerRoundTripAndCallback(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	var writes []string
	e.OnClipboardWrite = func(text string) {
		writes = append(writes, text)
	}

	act := v.NewObject("Landroid/app/Activity;")
	e.TopAct = act

	focused, exc := v.CallVirtual(act, "hasWindowFocus", "()Z")
	if exc != nil || !focused.Bool() {
		t.Fatalf("Activity.hasWindowFocus() = %v, exc=%v", focused.Bool(), v.FormatException(exc))
	}

	cmVal, exc := v.CallVirtual(act, "getSystemService", "(Ljava/lang/String;)Ljava/lang/Object;", vm.RefVal(v.NewString("clipboard")))
	if exc != nil || cmVal.Ref == nil {
		t.Fatalf("getSystemService(clipboard) failed: %v", v.FormatException(exc))
	}
	cm := cmVal.Ref

	// Initially empty
	has, _ := v.CallVirtual(cm, "hasPrimaryClip", "()Z")
	if has.Bool() {
		t.Fatalf("expected hasPrimaryClip() == false initially")
	}
	primary, _ := v.CallVirtual(cm, "getPrimaryClip", "()Landroid/content/ClipData;")
	if primary.Ref != nil {
		t.Fatalf("expected getPrimaryClip() == null initially")
	}

	// ClipData.newPlainText + setPrimaryClip
	clipVal, exc := v.CallStatic("Landroid/content/ClipData;", "newPlainText",
		"(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Landroid/content/ClipData;",
		vm.RefVal(v.NewString("omt")), vm.RefVal(v.NewString("hello world")))
	if exc != nil || clipVal.Ref == nil {
		t.Fatalf("ClipData.newPlainText failed: %v", v.FormatException(exc))
	}
	if _, exc := v.CallVirtual(cm, "setPrimaryClip", "(Landroid/content/ClipData;)V", clipVal); exc != nil {
		t.Fatalf("setPrimaryClip failed: %v", v.FormatException(exc))
	}
	if e.Clipboard != "hello world" {
		t.Fatalf("env.Clipboard = %q, want %q", e.Clipboard, "hello world")
	}
	if len(writes) != 1 || writes[0] != "hello world" {
		t.Fatalf("OnClipboardWrite calls = %v, want [hello world]", writes)
	}

	// Read back via getPrimaryClip -> getItemAt(0) -> getText() / coerceToText()
	has, _ = v.CallVirtual(cm, "hasPrimaryClip", "()Z")
	if !has.Bool() {
		t.Fatalf("expected hasPrimaryClip() == true")
	}
	desc, _ := v.CallVirtual(cm, "getPrimaryClipDescription", "()Landroid/content/ClipDescription;")
	if desc.Ref == nil {
		t.Fatalf("expected non-null ClipDescription")
	}
	hasMime, _ := v.CallVirtual(desc.Ref, "hasMimeType", "(Ljava/lang/String;)Z", vm.RefVal(v.NewString("text/plain")))
	if !hasMime.Bool() {
		t.Fatalf("expected ClipDescription.hasMimeType(text/plain) == true")
	}

	gotClip, _ := v.CallVirtual(cm, "getPrimaryClip", "()Landroid/content/ClipData;")
	if gotClip.Ref == nil {
		t.Fatalf("expected non-null getPrimaryClip()")
	}
	cnt, _ := v.CallVirtual(gotClip.Ref, "getItemCount", "()I")
	if cnt.Int() != 1 {
		t.Fatalf("getItemCount() = %d, want 1", cnt.Int())
	}
	item, _ := v.CallVirtual(gotClip.Ref, "getItemAt", "(I)Landroid/content/ClipData$Item;", vm.IntVal(0))
	if item.Ref == nil {
		t.Fatalf("getItemAt(0) returned null")
	}
	txt, _ := v.CallVirtual(item.Ref, "getText", "()Ljava/lang/CharSequence;")
	if got := v.GoString(txt.Ref); got != "hello world" {
		t.Fatalf("item.getText() = %q, want %q", got, "hello world")
	}
	coerced, _ := v.CallVirtual(item.Ref, "coerceToText", "(Landroid/content/Context;)Ljava/lang/CharSequence;", vm.RefVal(act))
	if got := v.GoString(coerced.Ref); got != "hello world" {
		t.Fatalf("item.coerceToText() = %q, want %q", got, "hello world")
	}

	// Host-side update to e.Clipboard is immediately visible to getPrimaryClip/getText
	e.Clipboard = "from-host"
	legacyTxt, _ := v.CallVirtual(cm, "getText", "()Ljava/lang/CharSequence;")
	if got := v.GoString(legacyTxt.Ref); got != "from-host" {
		t.Fatalf("getText() after host update = %q, want %q", got, "from-host")
	}

	// clearPrimaryClip clears clipboard and notifies callback
	if _, exc := v.CallVirtual(cm, "clearPrimaryClip", "()V"); exc != nil {
		t.Fatalf("clearPrimaryClip failed: %v", v.FormatException(exc))
	}
	if e.Clipboard != "" || len(writes) != 2 || writes[1] != "" {
		t.Fatalf("after clearPrimaryClip: Clipboard=%q writes=%v", e.Clipboard, writes)
	}
}
