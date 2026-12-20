package rt

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestAndroidInputEventsAPK(t *testing.T) {
	path := os.Getenv("WASMANY_INPUT_EVENTS_APK")
	if path == "" {
		t.Skip("set WASMANY_INPUT_EVENTS_APK to the APK from mobile/tests/input-events")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	v.LogFunc = func(msg string) { t.Log(msg) }
	e := NewEnv(v, NewVFS(""))
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	var find func(*UINodeSnap, string) *UINodeSnap
	find = func(n *UINodeSnap, label string) *UINodeSnap {
		if n == nil || n.Text == label {
			return n
		}
		for _, child := range n.Children {
			if result := find(child, label); result != nil {
				return result
			}
		}
		return nil
	}
	text := func(label string) *UINodeSnap {
		t.Helper()
		root := e.ExportUI().Root
		if n := find(root, label); n != nil {
			return n
		}
		if root != nil {
			for _, child := range root.Children {
				t.Logf("visible %s %q", child.Tag, child.Text)
			}
		}
		t.Fatalf("screen missing %q", label)
		return nil
	}
	tap := func(label string) {
		t.Helper()
		if n := text(label); !e.TapView(n.ID) {
			t.Fatalf("tap %q rejected", label)
		}
	}
	text("Input checks passed")
	tap("Click me")
	text("Click 1")
	tap("Remove click")
	text("Listener removed")
	tap("Click me")
	text("Listener removed")
	tap("Focus keys")
	text("Keys focused")
	type hostKey struct{ action, code, meta, repeat int32 }
	var native hostKey
	e.NativeKeyWithMetaHook = func(a, c, m, r int32) { native = hostKey{a, c, m, r} }
	e.NativeKeyHook = func(a, c int32) { t.Error("legacy hook also received event") }
	if !e.DispatchKeyWithMeta(keyDown, 29, 0x40, 0) {
		t.Fatal("view listener did not consume key down")
	}
	if native != (hostKey{keyDown, 29, metaShift | 0x40, 0}) {
		t.Fatalf("native key down = %+v", native)
	}
	text("Key KEYCODE_A DOWN SHIFT (0)")
	firstDown := e.keyDownTimes[29]
	if !e.DispatchKeyWithMeta(keyDown, 29, metaShift, 1) || e.keyDownTimes[29] != firstDown {
		t.Fatal("repeating down did not preserve the original key down")
	}
	text("Key KEYCODE_A DOWN SHIFT (1)")
	if !e.DispatchKeyWithMeta(keyUp, 29, metaShift, 0) || len(e.keyDownTimes) != 0 {
		t.Fatal("view listener did not consume key up or release timing state")
	}
	text("Key KEYCODE_A UP SHIFT (0)")
	if !e.DispatchKeyWithMeta(keyDown, 30, 0, 0) || !e.DispatchKeyWithMeta(keyUp, 30, 0, 0) {
		t.Fatal("unhandled view event did not reach the Activity callback")
	}
	text("Activity KEYCODE_B UP NONE (0)")
}

func TestKeyMetadataAndDeadCharacters(t *testing.T) {
	v := vm.New()
	for code, name := range keyCodeNames {
		if name != "" && (keyCodeName(int32(code)) != name || keyCodeByName(name) != int32(code)) {
			t.Fatalf("key code %d did not round trip %q", code, name)
		}
	}
	for _, s := range []string{"", "KEYCODE_65535", "4294967325", "-4", "a", " 29"} {
		if code := keyCodeByName(s); code != 0 {
			t.Errorf("%q unexpectedly mapped to %d", s, code)
		}
	}
	if got := normalizedMeta(metaLegacyCapsLock | metaLegacyAltLock | metaLegacySymLock | metaSelecting | metaShiftSides | 0x2000 | 0x40000); got != metaCapsLock|metaAlt|metaSym|metaShift|metaShiftSides|metaCtrl|0x2000|metaMeta|0x40000 {
		t.Errorf("normalized state = %#x", got)
	}
	for _, tt := range []struct {
		state, request  int32
		result, invalid bool
	}{
		{metaShift | 0x40, metaShift, true, false}, {metaShift | 0x40, 0x40, true, false},
		{metaShift | 0x80, 0x40, false, false}, {metaShift | metaAlt, metaShift, false, false},
		{metaCapsLock, 0, true, false}, {metaShift, metaCapsLock, false, true},
		{metaShift | 0x40, metaShift | 0x40, false, true}, {0, 1 << 28, false, false},
	} {
		value, ex := hasKeyModifiers(v, tt.state, tt.request)
		if value.Bool() != tt.result || (ex != nil) != tt.invalid {
			t.Errorf("state %#x request %#x -> %v, %v", tt.state, tt.request, value.Bool(), ex)
		}
	}
	for _, tt := range []struct{ accent, base, result rune }{
		{'\x60', 'E', 'È'}, {'´', 'é', '\x00'}, {'´', 'e', 'é'}, {'~', 'n', 'ñ'},
		{'^', ' ', '^'}, {'´', '´', '´'}, {'-', 'O', 'Ø'}, {'ˇ', 'c', 'č'},
		{'´', 'α', 'ά'}, {'.', 'â', 'ậ'}, {'X', 'p', 0},
	} {
		if got := combineDeadKey(tt.accent, tt.base); got != tt.result {
			t.Errorf("dead key (%q,%q) = %q, want %q", tt.accent, tt.base, got, tt.result)
		}
	}
	if keyUnicode(29, metaCapsLock|metaShift) != 'a' || keyUnicode(8, metaShift) != '!' || keyUnicode(144, metaNumLock) != '0' {
		t.Fatal("US keyboard modifier translation did not match")
	}
}

func TestViewConfigurationContextDensity(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	const context = "Ltest/MetricsContext;"
	v.RegisterHostClass(context, "Landroid/content/Context;")
	dm := v.NewObject("Landroid/util/DisplayMetrics;")
	dm.SetField("density", vm.FloatVal(1.5))
	dm.SetField("widthPixels", vm.IntVal(600))
	dm.SetField("heightPixels", vm.IntVal(1000))
	res := v.NewObject("Ltest/DisplayResources;")
	v.RegisterNative(context, "getResources", "()Landroid/content/res/Resources;", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(res), nil
	})
	v.RegisterNative("Ltest/DisplayResources;", "getDisplayMetrics", "()Landroid/util/DisplayMetrics;", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(dm), nil
	})
	cfg := v.NewObject("Landroid/content/res/Configuration;")
	cfg.SetField("screenLayout", vm.IntVal(4))
	v.RegisterNative("Ltest/DisplayResources;", "getConfiguration", "()Landroid/content/res/Configuration;", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(cfg), nil
	})
	get := func() *vm.Object {
		t.Helper()
		got, ex := v.CallStatic(viewConfigurationClass, "get", "(Landroid/content/Context;)"+viewConfigurationClass, vm.RefVal(v.NewObject(context)))
		if ex != nil || got.Ref == nil {
			t.Fatalf("get: %v", ex)
		}
		return got.Ref
	}
	config := get()
	for name, want := range map[string]int32{
		"getScaledTouchSlop": 12, "getScaledPagingTouchSlop": 24, "getScaledEdgeSlop": 27,
		"getScaledDoubleTapSlop": 225, "getScaledMaximumDrawingCacheSize": 2400000,
		"getScaledMaximumFlingVelocity": 12000,
	} {
		if got, ex := v.CallVirtual(config, name, "()I"); ex != nil || got.Int() != want {
			t.Errorf("%s = %d, want %d, exception %v", name, got.Int(), want, ex)
		}
	}
	if get() != config {
		t.Fatal("unchanged display configuration was rebuilt")
	}
	dm.SetField("density", vm.FloatVal(2))
	if next := get(); next == config {
		t.Fatal("density change did not update configuration")
	}
	if d, ex := v.CallStatic(viewConfigurationClass, "getGlobalActionKeyTimeout", "()J"); ex != nil || d.Long() != 500 {
		t.Fatalf("global action timeout = %d, exception %v", d.Long(), ex)
	}
}

func BenchmarkAndroidKeyMetadata(b *testing.B) {
	b.ReportAllocs()
	var value int32
	for i := 0; i < b.N; i++ {
		value = keyCodeByName("KEYCODE_DPAD_CENTER") + normalizedMeta(metaShiftSides|0x40000) + combineDeadKey('´', 'e')
	}
	if value == 0 {
		b.Fatal("metadata unexpectedly missing")
	}
}

func TestKeyEventDispatcherTracking(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	const callback = "Ltest/KeyCallback;"
	const state = "Landroid/view/KeyEvent$DispatcherState;"
	v.RegisterHostClass(callback, "Ljava/lang/Object;", "Landroid/view/KeyEvent$Callback;")
	var longPresses int
	v.RegisterNative(callback, "onKeyDown", keyCallbackSignature, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		_, ex := v.CallVirtual(a[1].Ref, "startTracking", "()V")
		return vm.BoolVal(true), ex
	})
	v.RegisterNative(callback, "onKeyUp", keyCallbackSignature, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		d := getKeyEvent(a[1].Ref)
		if d.flags&(keyFlagTracking|keyFlagCanceled) != keyFlagTracking|keyFlagCanceled {
			t.Errorf("tracked long press release flags = %#x", d.flags)
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative(callback, "onKeyLongPress", keyCallbackSignature, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		longPresses++
		return vm.BoolVal(true), nil
	})
	listener, dispatcher := v.NewObject(callback), v.NewObject(state)
	send := func(event *keyEventData) {
		t.Helper()
		key := v.NewObjectWithData(keyEventClass, event)
		got, ex := v.CallVirtual(key, "dispatch", "(Landroid/view/KeyEvent$Callback;"+state+"Ljava/lang/Object;)Z",
			vm.RefVal(listener), vm.RefVal(dispatcher), vm.RefVal(listener))
		if ex != nil || !got.Bool() {
			t.Fatalf("dispatch %d: %v, %v", event.Action, got, ex)
		}
	}
	send(&keyEventData{Action: keyDown, KeyCode: 29})
	send(&keyEventData{Action: keyDown, KeyCode: 29, repeat: 1, flags: keyFlagLongPress})
	send(&keyEventData{Action: keyUp, KeyCode: 29})
	if longPresses != 1 {
		t.Fatalf("onKeyLongPress calls = %d", longPresses)
	}
}

func TestViewFocusDoesNotRetainDetachedChild(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	root := v.NewObject("Landroid/widget/LinearLayout;")
	container := v.NewObject("Landroid/widget/LinearLayout;")
	child := v.NewObject("Landroid/widget/TextView;")
	addChildNode(e, root, container, -1, nil)
	addChildNode(e, container, child, -1, nil)
	if _, ex := v.CallVirtual(child, "setFocusable", "(Z)V", vm.BoolVal(true)); ex != nil {
		t.Fatal(ex)
	}
	if focused, ex := v.CallVirtual(child, "requestFocus", "()Z"); ex != nil || !focused.Bool() {
		t.Fatal("requestFocus failed", ex)
	}
	if got := e.getViewNode(root).keyboardFocus(); got != e.getViewNode(child) {
		t.Fatal("focus did not reach root")
	}
	removeChildNode(e, container, child)
	if n := e.getViewNode(root); n.focusedChild != nil || n.keyboardFocus() != nil {
		t.Fatal("detached child left an active focus chain")
	}
}
