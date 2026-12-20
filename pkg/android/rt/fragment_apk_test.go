package rt

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestArrayDequeDescendingIterator(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	deque := v.NewObject("Ljava/util/ArrayDeque;")
	call := func(o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		value, err := v.CallVirtual(o, name, desc, args...)
		if err != nil {
			t.Fatalf("%s: %s", name, v.FormatException(err))
		}
		return value
	}
	call(deque, "<init>", "()V")
	duplicate := v.NewString("duplicate")
	middle := v.NewString("middle")
	tail := v.NewString("tail")
	for _, item := range []*vm.Object{duplicate, middle, duplicate, tail} {
		call(deque, "add", "(Ljava/lang/Object;)Z", vm.RefVal(item))
	}
	it := call(deque, "descendingIterator", "()Ljava/util/Iterator;").Ref
	if call(it, "next", "()Ljava/lang/Object;").Ref != tail || call(it, "next", "()Ljava/lang/Object;").Ref != duplicate {
		t.Fatal("iteration does not start at the tail")
	}
	call(it, "remove", "()V")
	if call(it, "next", "()Ljava/lang/Object;").Ref != middle || call(it, "next", "()Ljava/lang/Object;").Ref != duplicate ||
		call(it, "hasNext", "()Z").Bool() {
		t.Fatal("removal affected the earlier occurrence")
	}
	if _, ex := v.CallVirtual(it, "next", "()Ljava/lang/Object;"); ex == nil || ex.Class.Descriptor != "Ljava/util/NoSuchElementException;" {
		t.Fatal("missing exhausted iterator exception")
	}
}

func TestAndroidXFragmentAPK(t *testing.T) {
	apkPath := os.Getenv("WASMANY_FRAGMENT_APK")
	if apkPath == "" {
		t.Skip("set WASMANY_FRAGMENT_APK to the APK built by mobile/tests/fragment")
	}
	apk, err := os.ReadFile(apkPath)
	if err != nil {
		t.Fatal(err)
	}
	mount := func(t *testing.T) *Env {
		t.Helper()
		v := vm.New()
		v.LogFunc = func(line string) {
			if strings.HasPrefix(line, "[activity] ") {
				t.Error(line)
			} else {
				t.Log(line)
			}
		}
		e := NewEnv(v, NewVFS(t.TempDir()))
		e.SurfaceWidth = 380
		if err := e.MountAPK(apk); err != nil {
			t.Fatal(err)
		}
		return e
	}
	boot := func(t *testing.T) *Env {
		t.Helper()
		e := mount(t)
		if err := e.Boot(); err != nil {
			t.Fatal(err)
		}
		return e
	}
	var find func(*UINodeSnap, string) *UINodeSnap
	find = func(n *UINodeSnap, want string) *UINodeSnap {
		if n == nil || n.Text == want {
			return n
		}
		for _, ch := range n.Children {
			if found := find(ch, want); found != nil {
				return found
			}
		}
		return nil
	}
	require := func(t *testing.T, e *Env, label string) *UINodeSnap {
		t.Helper()
		if found := find(e.ExportUI().Root, label); found != nil {
			return found
		}
		t.Fatalf("missing %q in %s", label, strings.TrimSuffix(e.TopAct.Class.Descriptor, ";"))
		return nil
	}
	tap := func(t *testing.T, e *Env, label string) {
		t.Helper()
		n := require(t, e, label)
		if !e.TapViewWithRowToken(n.ID, n.RowToken) {
			t.Fatalf("tap %q rejected", label)
		}
		e.LayoutIfNeeded()
	}
	t.Run("commit-and-return", func(t *testing.T) {
		e := boot(t)
		before := require(t, e, "Child resumed 1").ID
		tap(t, e, "Open cover")
		tap(t, e, "Return to fragments")
		if require(t, e, "Child resumed 2").ID != before {
			t.Fatal("cover closed but the same child view was not retained")
		}
		tap(t, e, "Replace child")
		require(t, e, "Replacement resumed 1")
	})
	t.Run("main-message-waits-for-child-attachment", func(t *testing.T) {
		e := boot(t)
		v := e.VM
		const dispatcher = "Landroidx/activity/OnBackPressedDispatcher;"
		const signature = "(Landroidx/lifecycle/LifecycleOwner;Landroidx/activity/OnBackPressedCallback;)V"
		callback := v.LookupVirtual(v.ResolveClass(dispatcher), "addCallback", signature)
		if callback == nil || callback.Code == nil {
			t.Fatal("fixture has no AndroidX lifecycle callback registration")
		}
		armed, insideRegistration, mainMessageRan := true, false, false
		v.RegisterNative(dispatcher, "addCallback", signature, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			owner := args[0].Ref
			if armed && owner != nil && owner.Class.Descriptor == "Lorg/example/fragment/Main$Child;" {
				armed = false
				// A library can wait briefly while registering its callback. A
				// main Handler's work still belongs to a later looper turn.
				v.PostMain(0, func() {
					mainMessageRan = true
					if insideRegistration {
						t.Error("main Handler reentered FragmentManager attachment")
					}
					intent := v.NewObjectWithData("Landroid/content/Intent;", &intentData{
						comp: e.TopAct.Class.Descriptor, flags: activityFlagSingleTop,
					})
					e.LaunchActivityIntent(intent)
				})
				insideRegistration = true
				if _, ex := v.CallStatic("Ljava/lang/Thread;", "sleep", "(J)V", vm.LongVal(1)); ex != nil {
					t.Fatalf("Thread.sleep: %s", v.FormatException(ex))
				}
				insideRegistration = false
			}
			return v.ExecMethod(callback, self, args)
		})
		tap(t, e, "Replace child")
		if armed || !mainMessageRan {
			t.Fatal("fixture did not exercise the queued launch during registration")
		}
		require(t, e, "Replacement resumed 2")
	})

	t.Run("xml", func(t *testing.T) {
		e := boot(t)
		require(t, e, "Child resumed 1")
		tap(t, e, "Show XML host")
		require(t, e, "Child resumed 1")
		if !strings.Contains(e.TopAct.Class.Descriptor, "XmlHost") {
			t.Fatal("did not open the XML-backed host")
		}
	})
	t.Run("configuration-contexts", func(t *testing.T) {
		e := boot(t)
		v := e.VM
		cfg := v.NewObject("Landroid/content/res/Configuration;")
		create := func(mode int32) *vm.Object {
			cfg.SetField("uiMode", vm.IntVal(mode))
			ctx, ex := v.CallVirtual(e.TopAct, "createConfigurationContext", "(Landroid/content/res/Configuration;)Landroid/content/Context;", vm.RefVal(cfg))
			if ex != nil || ctx.Ref == nil {
				t.Fatal("configuration context unavailable")
			}
			return ctx.Ref
		}
		day, night := create(0x10), create(0x20)
		for _, tc := range []struct {
			ctx  *vm.Object
			want string
		}{{day, "Day palette"}, {night, "Night palette"}, {day, "Day palette"}} {
			theme, _ := v.CallVirtual(tc.ctx, "getTheme", "()Landroid/content/res/Resources$Theme;")
			res, _ := v.CallVirtual(theme.Ref, "getResources", "()Landroid/content/res/Resources;")
			for _, obj := range []*vm.Object{tc.ctx, res.Ref} {
				got, ex := v.CallVirtual(obj, "getString", "(I)Ljava/lang/String;", vm.IntVal(int32(e.ResTable.ByName["string/scheme"])))
				if ex != nil || v.GoString(got.Ref) != tc.want {
					t.Fatalf("expected %s, got %q", tc.want, v.GoString(got.Ref))
				}
			}
		}
	})
	t.Run("appcompat-night-mode", func(t *testing.T) {
		e := boot(t)
		tap(t, e, "Open night mode")
		before := e.TopAct
		checkPalette := func(title, label, bg, fg string) {
			t.Helper()
			require(t, e, label)
			if got := e.ExportUI().DarkMode; got != (label == "Night palette") {
				t.Fatalf("dark mode for %q = %v", label, got)
			}
			n := require(t, e, title)
			if n.BgColor != bg || n.TextColor != fg {
				t.Fatalf("palette %q = %s %s", title, n.BgColor, n.TextColor)
			}
		}
		checkPalette("Night mode 16, created 1", "Day palette", "rgba(20,70,106,1.000)", "rgba(255,255,255,1.000)")
		tap(t, e, "Night mode 16, created 1")
		if before == e.TopAct {
			t.Fatal("night mode change did not recreate the Activity")
		}
		checkPalette("Night mode 32, created 2", "Night palette", "rgba(168,219,255,1.000)", "rgba(0,37,60,1.000)")
		after := e.TopAct
		tap(t, e, "Night mode 32, created 2")
		if after != e.TopAct {
			t.Fatal("reapplying the same night mode recreated the Activity")
		}
		require(t, e, "Night mode 32, created 2")
	})
	t.Run("process-restore", func(t *testing.T) {
		source := boot(t)
		tap(t, source, "Replace child")
		require(t, source, "Replacement resumed 1")
		snapshot, err := source.SaveActivityState()
		if err != nil {
			t.Fatal(err)
		}
		target := mount(t)
		if err := target.BootWithActivityState(snapshot); err != nil {
			t.Fatal(err)
		}
		require(t, target, "Replacement resumed 2")
		require(t, source, "Replacement resumed 1")
	})
	t.Run("recreate", func(t *testing.T) {
		e := boot(t)
		before := e.TopAct
		tap(t, e, "Replace child")
		oldChild := require(t, e, "Replacement resumed 1").ID
		tap(t, e, "Recreate")
		if before == e.TopAct {
			t.Fatal("Activity.recreate kept the old Activity instance")
		}
		if require(t, e, "Replacement resumed 2").ID == oldChild {
			t.Fatal("Activity.recreate kept the old child view")
		}
	})
}

func TestViewConstructorWithoutAttributes(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	view := v.NewObject("Landroid/view/View;")
	_, ex := v.CallVirtual(view, "<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;I)V", vm.RefVal(e.BaseCtx), vm.NullVal(), vm.IntVal(1))
	if ex != nil || e.getViewNode(view).ResID != 0 {
		t.Fatal("null AttributeSet should not supply an ID")
	}
}

func TestDrawableCacheFollowsConfiguration(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.APKFiles = map[string][]byte{
		"res/drawable-xxhdpi/icon.png":    {0},
		"res/drawable-notnight/icon.png":  {1},
		"res/drawable-night-v24/icon.png": {2},
	}
	cfg := v.NewObject("Landroid/content/res/Configuration;")
	res := v.NewObject("Landroid/content/res/Resources;")
	res.SetField("_configuration", vm.RefVal(cfg))
	e.TopAct = v.NewObject("Landroid/app/Activity;")
	e.TopAct.SetField("_displayResources", vm.RefVal(res))
	for _, tc := range []struct {
		mode   int32
		suffix string
	}{{16, "AQ=="}, {32, "Ag=="}, {16, "AQ=="}} {
		cfg.SetField("uiMode", vm.IntVal(tc.mode))
		if got := e.resolveDrawableDataURI("icon"); got != "data:image/png;base64,"+tc.suffix {
			t.Fatalf("uiMode %d got %q", tc.mode, got)
		}
	}
}
