package rt

import (
	"fmt"
	"io"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type ViewNode struct {
	ID          uint64
	ResID       uint32
	ResName     string
	Tag         string // Android class name / XML tag
	Obj         *vm.Object
	Parent      *ViewNode
	Children    []*ViewNode
	Orientation string // "vertical" | "horizontal"
	Text        string
	Hint        string
	TextColor   string
	BgColor     string
	BgResName   string
	TextSizeSp  float64
	Bold        bool
	Monospace   bool
	Gravity     string
	Visibility  int32 // 0=VISIBLE, 4=INVISIBLE, 8=GONE
	Enabled     bool
	Clickable   bool
	Weight      float64
	OnClick     *vm.Object
	WebURL      string
	WebHTML     string
	WebBaseURL  string
	VideoURL    string
}

type DialogAction struct {
	Label    string
	Which    int32
	Listener *vm.Object
}

type DialogState struct {
	Title       string
	Message     string
	ContentView *ViewNode
	InputView   *ViewNode
	Actions     []DialogAction
	DialogObj   *vm.Object
}

// JSON snapshot structs exported to browser DOM
type UINodeSnap struct {
	ID          uint64        `json:"id"`
	ResID       uint32        `json:"resId,omitempty"`
	ResName     string        `json:"resName,omitempty"`
	Tag         string        `json:"tag"`
	Orientation string        `json:"orientation,omitempty"`
	Text        string        `json:"text,omitempty"`
	Hint        string        `json:"hint,omitempty"`
	TextColor   string        `json:"textColor,omitempty"`
	BgColor     string        `json:"bgColor,omitempty"`
	BgResName   string        `json:"bgResName,omitempty"`
	TextSize    float64       `json:"textSize,omitempty"`
	Bold        bool          `json:"bold,omitempty"`
	Monospace   bool          `json:"monospace,omitempty"`
	Visibility  int32         `json:"visibility"`
	Enabled     bool          `json:"enabled"`
	Clickable   bool          `json:"clickable,omitempty"`
	Weight      float64       `json:"weight,omitempty"`
	WebURL      string        `json:"webUrl,omitempty"`
	WebHTML     string        `json:"webHtml,omitempty"`
	Children    []*UINodeSnap `json:"children,omitempty"`
}

type UIDialogSnap struct {
	Title       string   `json:"title"`
	Message     string   `json:"message,omitempty"`
	BodyText    string   `json:"bodyText,omitempty"`
	HasInput    bool     `json:"hasInput"`
	Multiline   bool     `json:"multiline,omitempty"`
	Hint        string   `json:"hint,omitempty"`
	InitialText string   `json:"initialText,omitempty"`
	Actions     []string `json:"actions"`
}

type UIOverlaySnap struct {
	ActivityClass string   `json:"activityClass"`
	VideoURL      string   `json:"videoUrl,omitempty"`
	VideoEnded    bool     `json:"videoEnded"`
	WebURL        string   `json:"webUrl,omitempty"`
	WebHTML       string   `json:"webHtml,omitempty"`
	Texts         []string `json:"texts,omitempty"`
}

type UIWebViewSnap struct {
	URL          string                    `json:"url"`
	HTML         string                    `json:"html,omitempty"`
	JSInterfaces []string                  `json:"jsInterfaces,omitempty"`
	JSSyncValues map[string]map[string]any `json:"jsSyncValues,omitempty"`
}

type UISnapshot struct {
	Root    *UINodeSnap    `json:"root"`
	Dialog  *UIDialogSnap  `json:"dialog,omitempty"`
	Toast   string         `json:"toast,omitempty"`
	Overlay *UIOverlaySnap `json:"overlay,omitempty"`
	WebView *UIWebViewSnap `json:"webView,omitempty"`
}

func (e *Env) getViewNode(o *vm.Object) *ViewNode {
	if o == nil {
		return nil
	}
	if vn, ok := o.Data.(*ViewNode); ok && vn != nil {
		return vn
	}
	tag := "View"
	if o.Class != nil {
		n := vm.DescriptorToClassName(o.Class.Descriptor)
		if idx := strings.LastIndexByte(n, '.'); idx >= 0 {
			tag = n[idx+1:]
		} else {
			tag = n
		}
	}
	vn := &ViewNode{
		ID:      o.ID,
		Tag:     tag,
		Obj:     o,
		Enabled: true,
	}
	o.Data = vn
	return vn
}

func (e *Env) RegisterAndroidUIMedia() {
	v := e.VM

	// Application & Activity
	v.RegisterHostClass("Landroid/app/Application;", "Landroid/content/ContextWrapper;")
	v.RegisterHostClass("Landroid/app/Activity;", "Landroid/content/ContextWrapper;")
	v.RegisterHostClass("Landroid/app/Dialog;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/app/AlertDialog;", "Landroid/app/Dialog;")
	v.RegisterHostClass("Landroid/app/AlertDialog$Builder;", "Ljava/lang/Object;")

	v.RegisterNative("Landroid/app/Application;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Application;", "onCreate", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Application;", "registerActivityLifecycleCallbacks", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })

	v.RegisterNative("Landroid/app/Activity;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onCreate", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onStart", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onResume", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onPause", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onStop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onDestroy", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onNewIntent", "(Landroid/content/Intent;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "getApplication", "()Landroid/app/Application;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getIntent", "()Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if it := self.GetField("_intent").Ref; it != nil {
			return vm.RefVal(it), nil
		}
		it := v.NewObject("Landroid/content/Intent;")
		_, _ = v.CallVirtual(it, "<init>", "()V")
		self.SetField("_intent", vm.RefVal(it))
		return vm.RefVal(it), nil
	})
	attachToWindowContent := func(act *vm.Object, child *ViewNode) {
		if act == nil || child == nil {
			return
		}
		if wVal, exc := v.CallVirtual(act, "getWindow", "()Landroid/view/Window;"); exc == nil && wVal.Ref != nil {
			if cVal, exc2 := v.CallVirtual(wVal.Ref, "findViewById", "(I)Landroid/view/View;", vm.IntVal(0x01020002)); exc2 == nil && cVal.Ref != nil && cVal.Ref != child.Obj {
				cNode := e.getViewNode(cVal.Ref)
				child.Parent = cNode
				cNode.Children = []*ViewNode{child}
			}
		}
	}
	v.RegisterNative("Landroid/app/Activity;", "setContentView", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		resID := uint32(args[0].Int())
		root := e.inflateLayoutByID(resID)
		if root != nil {
			self.SetField("_contentView", vm.RefVal(root.Obj))
			attachToWindowContent(self, root)
			if self == e.MainAct || e.RootView == nil {
				e.RootView = root
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "setContentView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_contentView", args[0])
		if args[0].Ref != nil {
			vn := e.getViewNode(args[0].Ref)
			attachToWindowContent(self, vn)
			if self == e.MainAct || e.RootView == nil {
				e.RootView = vn
			}
			e.trackGraphicView(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "setContentView", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_contentView", args[0])
		if args[0].Ref != nil {
			if len(args) > 1 && args[1].Ref != nil {
				args[0].Ref.SetField("_lp", args[1])
			}
			vn := e.getViewNode(args[0].Ref)
			attachToWindowContent(self, vn)
			if self == e.MainAct || e.RootView == nil {
				e.RootView = vn
			}
			e.trackGraphicView(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "findViewById", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		want := uint32(args[0].Int())
		var root *ViewNode
		if cv := self.GetField("_contentView").Ref; cv != nil {
			root = e.getViewNode(cv)
		} else {
			root = e.RootView
		}
		if hit := findNodeByResID(root, want); hit != nil {
			return vm.RefVal(hit.Obj), nil
		}
		// Match Android's Activity.findViewById -> getWindow().findViewById(id)
		// so android.R.id.content (0x01020002) is always reachable even before setContentView().
		if wVal, exc := v.CallVirtual(self, "getWindow", "()Landroid/view/Window;"); exc == nil && wVal.Ref != nil {
			if found, exc2 := v.CallVirtual(wVal.Ref, "findViewById", "(I)Landroid/view/View;", args[0]); exc2 == nil && found.Ref != nil {
				return found, nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "runOnUiThread", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			v.PostMain(0, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "isFinishing", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_finishing"), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "isDestroyed", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_finishing"), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "finish", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_finishing", vm.BoolVal(true))
		if e.PresentedActivity != nil && e.PresentedActivity.ActivityObj == self {
			e.PresentedActivity = nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getWindow", "()Landroid/view/Window;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		w := self.GetField("_window").Ref
		if w == nil {
			w = v.NewObject("Landroid/view/Window;")
			w.SetField("_act", vm.RefVal(self))
			w.SetField("_callback", vm.RefVal(self))
			self.SetField("_window", vm.RefVal(w))
		}
		return vm.RefVal(w), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getWindowManager", "()Landroid/view/WindowManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		wm := self.GetField("_wm").Ref
		if wm == nil {
			wm = v.NewObject("Landroid/view/WindowManager;")
			wm.SetField("_act", vm.RefVal(self))
			self.SetField("_wm", vm.RefVal(wm))
		}
		return vm.RefVal(wm), nil
	})
	v.RegisterHostClass("Landroid/app/FragmentManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/app/FragmentTransaction;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/window/OnBackInvokedDispatcher;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/FragmentManager;", "findFragmentByTag", "(Ljava/lang/String;)Landroid/app/Fragment;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/FragmentManager;", "beginTransaction", "()Landroid/app/FragmentTransaction;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/app/FragmentTransaction;")), nil
	})
	v.RegisterNative("Landroid/app/FragmentManager;", "executePendingTransactions", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/app/FragmentTransaction;", "add", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/FragmentTransaction;", "commit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/app/FragmentTransaction;", "commitAllowingStateLoss", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getFragmentManager", "()Landroid/app/FragmentManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/app/FragmentManager;")), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getComponentName", "()Landroid/content/ComponentName;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cn := v.NewObject("Landroid/content/ComponentName;")
		cn.SetField("pkg", vm.RefVal(v.NewString(e.PkgName)))
		cn.SetField("cls", vm.RefVal(v.NewString(vm.DescriptorToClassName(self.Class.Descriptor))))
		return vm.RefVal(cn), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getLocalClassName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cn := vm.DescriptorToClassName(self.Class.Descriptor)
		prefix := e.PkgName + "."
		if strings.HasPrefix(cn, prefix) {
			cn = strings.TrimPrefix(cn, prefix)
		}
		return vm.RefVal(v.NewString(cn)), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/window/OnBackInvokedDispatcher;")), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "registerActivityLifecycleCallbacks", "(Landroid/app/Application$ActivityLifecycleCallbacks;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cb := args[0].Ref; cb != nil {
			list, _ := self.Data.([]*vm.Object)
			self.Data = append(list, cb)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Application;", "registerActivityLifecycleCallbacks", "(Landroid/app/Application$ActivityLifecycleCallbacks;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cb := args[0].Ref; cb != nil {
			list, _ := self.Data.([]*vm.Object)
			self.Data = append(list, cb)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/window/OnBackInvokedDispatcher;", "registerOnBackInvokedCallback", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/window/OnBackInvokedDispatcher;", "unregisterOnBackInvokedCallback", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, m := range []string{"requestWindowFeature", "setRequestedOrientation", "overridePendingTransition"} {
		v.RegisterNative("Landroid/app/Activity;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}

	// AlertDialog & Builder
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &DialogState{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setTitle", "(Ljava/lang/CharSequence;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Title = v.GoString(args[0].Ref)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setMessage", "(Ljava/lang/CharSequence;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Message = v.GoString(args[0].Ref)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setView", "(Landroid/view/View;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok && args[0].Ref != nil {
			ds.ContentView = e.getViewNode(args[0].Ref)
			ds.InputView = findFirstEditText(ds.ContentView)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setPositiveButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Actions = append(ds.Actions, DialogAction{Label: v.GoString(args[0].Ref), Which: -1, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNegativeButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Actions = append(ds.Actions, DialogAction{Label: v.GoString(args[0].Ref), Which: -2, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "create", "()Landroid/app/AlertDialog;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := v.NewObjectWithData("Landroid/app/AlertDialog;", self.Data)
		if ds, ok := self.Data.(*DialogState); ok {
			ds.DialogObj = d
		}
		return vm.RefVal(d), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "show", "()Landroid/app/AlertDialog;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		d := v.NewObjectWithData("Landroid/app/AlertDialog;", self.Data)
		if ds, ok := self.Data.(*DialogState); ok {
			ds.DialogObj = d
			e.ActiveDialog = ds
			v.Log("[ui] AlertDialog shown: %q", ds.Title)
		}
		return vm.RefVal(d), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "show", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			e.ActiveDialog = ds
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "dismiss", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.ActiveDialog = nil
		return vm.NullVal(), nil
	})

	// Window, WindowManager, Display, LayoutInflater
	v.RegisterHostClass("Landroid/view/Choreographer;", "Ljava/lang/Object;")
	choreoObj := v.NewObject("Landroid/view/Choreographer;")
	v.RegisterNative("Landroid/view/Choreographer;", "getInstance", "()Landroid/view/Choreographer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(choreoObj), nil
	})
	v.RegisterNative("Landroid/view/Choreographer;", "postFrameCallback", "(Landroid/view/Choreographer$FrameCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/view/WindowInsetsController;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/WindowInsetsController;", "setSystemBarsAppearance", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/WindowInsetsController;", "setSystemBarsBehavior", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/WindowInsetsController;", "show", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/WindowInsetsController;", "hide", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterHostClass("Landroid/view/Window;", "Ljava/lang/Object;")
	ensureDecor := func(win *vm.Object) *vm.Object {
		if dv := win.GetField("_decor").Ref; dv != nil {
			return dv
		}
		dv := v.NewObject("Landroid/widget/FrameLayout;")
		dvn := e.getViewNode(dv)
		content := v.NewObject("Landroid/widget/FrameLayout;")
		cvn := e.getViewNode(content)
		cvn.ResID = 0x01020002 // android.R.id.content
		cvn.ResName = "content"
		cvn.Parent = dvn
		dvn.Children = append(dvn.Children, cvn)
		win.SetField("_decor", vm.RefVal(dv))
		return dv
	}
	v.RegisterNative("Landroid/view/Window;", "getDecorView", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(ensureDecor(self)), nil
	})
	v.RegisterNative("Landroid/view/Window;", "peekDecorView", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(ensureDecor(self)), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setContentView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("_decor", args[0])
			e.RootView = e.getViewNode(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setContentView", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if root := e.inflateLayoutByID(uint32(args[0].Int())); root != nil {
			self.SetField("_decor", vm.RefVal(root.Obj))
			e.RootView = root
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "findViewById", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := uint32(args[0].Int())
		dv := ensureDecor(self)
		if found := findNodeByResID(e.getViewNode(dv), id); found != nil {
			return vm.RefVal(found.Obj), nil
		}
		if found := findNodeByResID(e.RootView, id); found != nil {
			return vm.RefVal(found.Obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "getInsetsController", "()Landroid/view/WindowInsetsController;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/WindowInsetsController;")), nil
	})
	v.RegisterHostClass("Landroid/view/WindowManager$LayoutParams;", "Landroid/view/ViewGroup$LayoutParams;")
	v.RegisterNative("Landroid/view/Window;", "getAttributes", "()Landroid/view/WindowManager$LayoutParams;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lp := self.GetField("_attrs").Ref
		if lp == nil {
			lp = v.NewObject("Landroid/view/WindowManager$LayoutParams;")
			self.SetField("_attrs", vm.RefVal(lp))
		}
		return vm.RefVal(lp), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setAttributes", "(Landroid/view/WindowManager$LayoutParams;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_attrs", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/view/Window$Callback;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/Window;", "getCallback", "()Landroid/view/Window$Callback;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_callback"), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setCallback", "(Landroid/view/Window$Callback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_callback", args[0])
		return vm.NullVal(), nil
	})
	for _, wm := range []string{"setDecorFitsSystemWindows", "setStatusBarColor", "setNavigationBarColor", "setStatusBarContrastEnforced", "setNavigationBarContrastEnforced", "setFlags", "addFlags", "clearFlags"} {
		v.RegisterNative("Landroid/view/Window;", wm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterHostClass("Landroid/view/WindowManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/Display;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/WindowManager;", "getDefaultDisplay", "()Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/Display;")), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getMetrics", "(Landroid/util/DisplayMetrics;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if dm := args[0].Ref; dm != nil {
			dm.SetField("widthPixels", vm.IntVal(1080))
			dm.SetField("heightPixels", vm.IntVal(2400))
			dm.SetField("density", vm.FloatVal(2.75))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getRealMetrics", "(Landroid/util/DisplayMetrics;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if dm := args[0].Ref; dm != nil {
			dm.SetField("widthPixels", vm.IntVal(1080))
			dm.SetField("heightPixels", vm.IntVal(2400))
			dm.SetField("density", vm.FloatVal(2.75))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1080), nil })
	v.RegisterNative("Landroid/view/Display;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(2400), nil })
	v.RegisterNative("Landroid/view/Display;", "getRotation", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })

	v.RegisterHostClass("Landroid/view/LayoutInflater;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/LayoutInflater;", "from", "(Landroid/content/Context;)Landroid/view/LayoutInflater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/LayoutInflater;")), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "inflate", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 1 {
			if node := e.inflateLayoutByID(uint32(args[0].Int())); node != nil {
				if len(args) >= 2 && args[1].Ref != nil {
					attach := len(args) < 3 || args[2].Bool()
					if attach {
						p := e.getViewNode(args[1].Ref)
						node.Parent = p
						p.Children = append(p.Children, node)
						return vm.RefVal(args[1].Ref), nil
					}
				}
				return vm.RefVal(node.Obj), nil
			}
		}
		return vm.RefVal(v.NewObject("Landroid/widget/FrameLayout;")), nil
	})

	// View, ViewGroup, LayoutParams, Widgets
	v.RegisterHostClass("Landroid/view/View;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/ViewGroup;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/view/ViewGroup$LayoutParams;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/ViewGroup$MarginLayoutParams;", "Landroid/view/ViewGroup$LayoutParams;")
	v.RegisterHostClass("Landroid/widget/LinearLayout;", "Landroid/view/ViewGroup;")
	v.RegisterHostClass("Landroid/widget/LinearLayout$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;")
	v.RegisterHostClass("Landroid/widget/FrameLayout;", "Landroid/view/ViewGroup;")
	v.RegisterHostClass("Landroid/widget/FrameLayout$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;")
	v.RegisterHostClass("Landroid/widget/RelativeLayout;", "Landroid/view/ViewGroup;")
	v.RegisterHostClass("Landroid/widget/RelativeLayout$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;")
	v.RegisterHostClass("Landroid/widget/ScrollView;", "Landroid/widget/FrameLayout;")
	v.RegisterHostClass("Landroid/widget/HorizontalScrollView;", "Landroid/widget/FrameLayout;")
	v.RegisterHostClass("Landroid/widget/TextView;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/TextView$BufferType;", "Ljava/lang/Enum;")
	v.RegisterHostClass("Landroid/widget/EditText;", "Landroid/widget/TextView;")
	v.RegisterHostClass("Landroid/widget/Button;", "Landroid/widget/TextView;")
	v.RegisterHostClass("Landroid/widget/ImageView;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/ProgressBar;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/VideoView;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/Toast;", "Ljava/lang/Object;")

	v.RegisterStaticField("Landroid/view/View;", "VISIBLE", "I", vm.IntVal(0))
	v.RegisterStaticField("Landroid/view/View;", "INVISIBLE", "I", vm.IntVal(4))
	v.RegisterStaticField("Landroid/view/View;", "GONE", "I", vm.IntVal(8))
	v.RegisterStaticField("Landroid/widget/LinearLayout;", "HORIZONTAL", "I", vm.IntVal(0))
	v.RegisterStaticField("Landroid/widget/LinearLayout;", "VERTICAL", "I", vm.IntVal(1))
	v.RegisterStaticField("Landroid/widget/TextView$BufferType;", "EDITABLE", "Landroid/widget/TextView$BufferType;", vm.RefVal(v.NewObject("Landroid/widget/TextView$BufferType;")))
	v.RegisterStaticField("Landroid/widget/TextView$BufferType;", "NORMAL", "Landroid/widget/TextView$BufferType;", vm.RefVal(v.NewObject("Landroid/widget/TextView$BufferType;")))

	v.RegisterNative("Landroid/view/View;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setOnClickListener", "(Landroid/view/View$OnClickListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vn := e.getViewNode(self)
		vn.OnClick = args[0].Ref
		vn.Clickable = args[0].Ref != nil
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "performClick", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vn := e.getViewNode(self)
		if vn.OnClick != nil {
			_, _ = v.CallVirtual(vn.OnClick, "onClick", "(Landroid/view/View;)V", vm.RefVal(self))
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/view/View;", "setVisibility", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).Visibility = args[0].Int()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getVisibility", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(e.getViewNode(self).Visibility), nil
	})
	v.RegisterNative("Landroid/view/View;", "isShown", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).Visibility == 0), nil
	})
	v.RegisterNative("Landroid/view/View;", "setEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vn := e.getViewNode(self)
		en := args[0].Bool()
		if vn.Enabled != en {
			vn.Enabled = en
			if e.OnUIUpdate != nil && e.RootView != nil {
				e.OnUIUpdate()
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "isEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).Enabled), nil
	})
	v.RegisterNative("Landroid/view/View;", "setBackgroundColor", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).BgColor = dex.DecodeColor(uint32(args[0].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setBackgroundResource", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vn := e.getViewNode(self)
		if e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[uint32(args[0].Int())]; ok {
				vn.BgResName = ent.Name
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.MainAct != nil {
			return vm.RefVal(e.MainAct), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/view/View;", "getResources", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ctx := e.MainAct
		if ctx == nil {
			ctx = e.AppObj
		}
		if ctx != nil {
			return v.CallVirtual(ctx, "getResources", "()Landroid/content/res/Resources;")
		}
		return vm.RefVal(v.NewObject("Landroid/content/res/Resources;")), nil
	})
	v.RegisterNative("Landroid/view/View;", "getParent", "()Landroid/view/ViewParent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if p := e.getViewNode(self).Parent; p != nil {
			return vm.RefVal(p.Obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "findViewById", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if hit := findNodeByResID(e.getViewNode(self), uint32(args[0].Int())); hit != nil {
			return vm.RefVal(hit.Obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "post", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			v.PostMain(0, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/View;", "postDelayed", "(Ljava/lang/Runnable;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := args[0].Ref
		if r != nil {
			v.PostMain(args[1].Long(), func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/View;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(880), nil })
	v.RegisterNative("Landroid/view/View;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(140), nil })
	v.RegisterNative("Landroid/view/View;", "getMeasuredWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(880), nil })
	v.RegisterNative("Landroid/view/View;", "getMeasuredHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(140), nil })
	v.RegisterNative("Landroid/view/View;", "getGlobalVisibleRect", "(Landroid/graphics/Rect;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r := args[0].Ref; r != nil {
			r.SetField("left", vm.IntVal(0))
			r.SetField("top", vm.IntVal(0))
			r.SetField("right", vm.IntVal(880))
			r.SetField("bottom", vm.IntVal(140))
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/View;", "getLocalVisibleRect", "(Landroid/graphics/Rect;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r := args[0].Ref; r != nil {
			r.SetField("left", vm.IntVal(0))
			r.SetField("top", vm.IntVal(0))
			r.SetField("right", vm.IntVal(880))
			r.SetField("bottom", vm.IntVal(140))
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/View;", "isAttachedToWindow", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/view/View;", "getAlpha", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.FloatVal(1.0), nil })
	v.RegisterNative("Landroid/view/View;", "getLayoutParams", "()Landroid/view/ViewGroup$LayoutParams;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lp := self.GetField("_lp").Ref
		if lp == nil {
			lpCls := "Landroid/widget/FrameLayout$LayoutParams;"
			if p := e.getViewNode(self).Parent; p != nil {
				switch p.Tag {
				case "LinearLayout":
					lpCls = "Landroid/widget/LinearLayout$LayoutParams;"
				case "RelativeLayout":
					lpCls = "Landroid/widget/RelativeLayout$LayoutParams;"
				}
			}
			lp = v.NewObject(lpCls)
			lp.SetField("width", vm.IntVal(-1))
			lp.SetField("height", vm.IntVal(-1))
			self.SetField("_lp", vm.RefVal(lp))
		}
		return vm.RefVal(lp), nil
	})
	v.RegisterNative("Landroid/view/View;", "setLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_lp", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setId", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).ResID = uint32(args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getId", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(e.getViewNode(self).ResID)), nil
	})
	v.RegisterHostClass("Landroid/view/ViewTreeObserver;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/ViewTreeObserver;", "isAlive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	for _, m := range []string{
		"addOnPreDrawListener", "removeOnPreDrawListener",
		"addOnGlobalLayoutListener", "removeOnGlobalLayoutListener",
		"addOnWindowFocusChangeListener", "removeOnWindowFocusChangeListener",
		"addOnDrawListener", "removeOnDrawListener",
		"addOnScrollChangedListener", "removeOnScrollChangedListener",
		"addOnTouchModeChangeListener", "removeOnTouchModeChangeListener",
		"addOnGlobalFocusChangeListener", "removeOnGlobalFocusChangeListener",
		"dispatchOnPreDraw", "dispatchOnGlobalLayout",
	} {
		v.RegisterNative("Landroid/view/ViewTreeObserver;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/View;", "getViewTreeObserver", "()Landroid/view/ViewTreeObserver;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vto := self.GetField("_vto").Ref
		if vto == nil {
			vto = v.NewObject("Landroid/view/ViewTreeObserver;")
			self.SetField("_vto", vm.RefVal(vto))
		}
		return vm.RefVal(vto), nil
	})
	v.RegisterNative("Landroid/view/View;", "getRootView", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur := e.getViewNode(self)
		for cur.Parent != nil {
			cur = cur.Parent
		}
		return vm.RefVal(cur.Obj), nil
	})
	v.RegisterNative("Landroid/view/View;", "getTag", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField(fmt.Sprintf("_tag_%d", args[0].Int())), nil
	})
	v.RegisterNative("Landroid/view/View;", "setTag", "(ILjava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField(fmt.Sprintf("_tag_%d", args[0].Int()), args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getTag", "()Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_tag"), nil
	})
	v.RegisterNative("Landroid/view/View;", "setTag", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_tag", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "isLaidOut", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/view/View;", "getSystemUiVisibility", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_sysUiVis").Int()), nil
	})
	v.RegisterNative("Landroid/view/View;", "setSystemUiVisibility", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_sysUiVis", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "postOnAnimation", "(Ljava/lang/Runnable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			r := args[0].Ref
			v.PostMain(0, func() { _, _ = v.CallVirtual(r, "run", "()V") })
		}
		return vm.NullVal(), nil
	})
	for _, m := range []string{"getPaddingLeft", "getPaddingTop", "getPaddingRight", "getPaddingBottom", "getPaddingStart", "getPaddingEnd"} {
		v.RegisterNative("Landroid/view/View;", m, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(0), nil
		})
	}
	for _, m := range []string{"setPadding", "setClickable", "setFocusable", "requestLayout", "invalidate", "setAlpha", "addOnAttachStateChangeListener", "removeOnAttachStateChangeListener", "getLocationOnScreen", "getLocationInWindow", "setWillNotDraw", "setOnApplyWindowInsetsListener", "requestApplyInsets", "setForeground"} {
		v.RegisterNative("Landroid/view/View;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// ViewGroup
	v.RegisterNative("Landroid/view/ViewGroup;", "addView", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			p := e.getViewNode(self)
			ch := e.getViewNode(args[0].Ref)
			ch.Parent = p
			p.Children = append(p.Children, ch)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "removeView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			p := e.getViewNode(self)
			ch := e.getViewNode(args[0].Ref)
			out := p.Children[:0]
			for _, c := range p.Children {
				if c != ch {
					out = append(out, c)
				}
			}
			p.Children = out
			ch.Parent = nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "removeAllViews", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.getViewNode(self)
		p.Children = nil
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(e.getViewNode(self).Children))), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildAt", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.getViewNode(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(p.Children) {
			return vm.RefVal(p.Children[idx].Obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/LinearLayout;", "setOrientation", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Int() == 1 {
			e.getViewNode(self).Orientation = "vertical"
		} else {
			e.getViewNode(self).Orientation = "horizontal"
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/ScrollView;", "fullScroll", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	for _, lpCls := range []string{"Landroid/view/ViewGroup$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;", "Landroid/widget/LinearLayout$LayoutParams;", "Landroid/widget/FrameLayout$LayoutParams;", "Landroid/widget/RelativeLayout$LayoutParams;"} {
		v.RegisterNative(lpCls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) >= 2 {
				self.SetField("width", args[0])
				self.SetField("height", args[1])
			}
			return vm.NullVal(), nil
		})
	}

	// TextView & EditText
	v.RegisterNative("Landroid/widget/TextView;", "setText", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			if args[0].Ref != nil {
				e.getViewNode(self).Text = v.GoString(args[0].Ref)
			} else if e.ResTable != nil {
				if ent, ok := e.ResTable.ByID[uint32(args[0].Int())]; ok {
					e.getViewNode(self).Text = ent.StrVal
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "append", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).Text += v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getText", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(e.getViewNode(self).Text)), nil
	})
	v.RegisterNative("Landroid/widget/EditText;", "getText", "()Landroid/text/Editable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/text/SpannableStringBuilder;", e.getViewNode(self))), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getEditableText", "()Landroid/text/Editable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/text/SpannableStringBuilder;", e.getViewNode(self))), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setHint", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).Hint = v.GoString(args[0].Ref)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTextColor", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).TextColor = dex.DecodeColor(uint32(args[0].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTextSize", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 1 {
			e.getViewNode(self).TextSizeSp = float64(args[0].Float())
		} else if len(args) >= 2 {
			e.getViewNode(self).TextSizeSp = float64(args[1].Float())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTypeface", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if s, ok := args[0].Ref.Data.(string); ok && s == "mono" {
				e.getViewNode(self).Monospace = true
			}
		}
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setGravity", "setMinLines", "setInputType", "setMaxLines", "setEllipsize", "setSingleLine"} {
		v.RegisterNative("Landroid/widget/TextView;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// Toast
	v.RegisterNative("Landroid/widget/Toast;", "makeText", "(Landroid/content/Context;Ljava/lang/CharSequence;I)Landroid/widget/Toast;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/widget/Toast;", v.GoString(args[1].Ref))), nil
	})
	v.RegisterNative("Landroid/widget/Toast;", "show", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		e.LastToast = s
		v.Log("[toast] %s", s)
		return vm.NullVal(), nil
	})

	// URLUtil
	v.RegisterHostClass("Landroid/webkit/URLUtil;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/webkit/URLUtil;", "isValidUrl", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := strings.ToLower(strings.TrimSpace(v.GoString(args[0].Ref)))
		return vm.BoolVal(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "file://")), nil
	})
	v.RegisterNative("Landroid/webkit/URLUtil;", "isNetworkUrl", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := strings.ToLower(strings.TrimSpace(v.GoString(args[0].Ref)))
		return vm.BoolVal(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")), nil
	})
	v.RegisterNative("Landroid/webkit/URLUtil;", "isHttpUrl", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := strings.ToLower(strings.TrimSpace(v.GoString(args[0].Ref)))
		return vm.BoolVal(strings.HasPrefix(u, "http://")), nil
	})
	v.RegisterNative("Landroid/webkit/URLUtil;", "isHttpsUrl", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := strings.ToLower(strings.TrimSpace(v.GoString(args[0].Ref)))
		return vm.BoolVal(strings.HasPrefix(u, "https://")), nil
	})

	// WebView & WebSettings & WebResourceRequest & WebResourceResponse & CookieManager
	v.RegisterHostClass("Landroid/webkit/WebView;", "Landroid/widget/FrameLayout;")
	v.RegisterHostClass("Landroid/webkit/WebSettings;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/webkit/WebViewClient;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/webkit/WebChromeClient;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/webkit/CookieManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/webkit/WebResourceRequest;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/webkit/WebResourceResponse;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/webkit/WebView;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).Tag = "WebView"
		e.ActiveWebView = self
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "getWebViewClassLoader", "()Ljava/lang/ClassLoader;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(v.ClassObject(v.ResolveClass("Landroid/webkit/WebView;")), "getClassLoader", "()Ljava/lang/ClassLoader;")
	})
	v.RegisterNative("Landroid/webkit/WebView;", "setWebChromeClient", "(Landroid/webkit/WebChromeClient;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_wcc", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "addJavascriptInterface", "(Ljava/lang/Object;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[1].Ref)
		if args[0].Ref != nil && name != "" {
			e.WebJSInterfaces[name] = args[0].Ref
			v.Log("[web] WebView.addJavascriptInterface(%s -> %s)", name, args[0].Ref.Class.Descriptor)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceRequest;", "getUrl", "()Landroid/net/Uri;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("url"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceRequest;", "getMethod", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("method"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceRequest;", "getRequestHeaders", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("headers"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceRequest;", "isForMainFrame", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("mainFrame"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceRequest;", "hasGesture", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceRequest;", "isRedirect", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "<init>", "(Ljava/lang/String;Ljava/lang/String;Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("mime", args[0])
		self.SetField("encoding", args[1])
		self.SetField("data", args[2])
		self.SetField("status", vm.IntVal(200))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "<init>", "(Ljava/lang/String;Ljava/lang/String;ILjava/lang/String;Ljava/util/Map;Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("mime", args[0])
		self.SetField("encoding", args[1])
		self.SetField("status", args[2])
		self.SetField("reason", args[3])
		self.SetField("headers", args[4])
		self.SetField("data", args[5])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "setStatusCodeAndReasonPhrase", "(ILjava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("status", args[0])
		self.SetField("reason", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "setResponseHeaders", "(Ljava/util/Map;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("headers", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "setData", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("data", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "getStatusCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("status"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "getMimeType", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("mime"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "getResponseHeaders", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("headers"), nil
	})
	v.RegisterNative("Landroid/webkit/WebResourceResponse;", "getData", "()Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("data"), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "getSettings", "()Landroid/webkit/WebSettings;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/webkit/WebSettings;")), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "getCurrentWebViewPackage", "()Landroid/content/pm/PackageInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pi := v.NewObject("Landroid/content/pm/PackageInfo;")
		pi.SetField("packageName", vm.RefVal(v.NewString("com.google.android.webview")))
		pi.SetField("versionName", vm.RefVal(v.NewString("126.0.6478.122")))
		return vm.RefVal(pi), nil
	})
	v.RegisterNative("Landroid/webkit/WebSettings;", "getDefaultUserAgent", "(Landroid/content/Context;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36")), nil
	})
	v.RegisterNative("Landroid/webkit/WebSettings;", "getUserAgentString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36")), nil
	})
	for _, ws := range []string{
		"setJavaScriptEnabled", "setDomStorageEnabled", "setCacheMode", "setAllowFileAccess",
		"setAllowContentAccess", "setAllowUniversalAccessFromFileURLs", "setAllowFileAccessFromFileURLs",
		"setMediaPlaybackRequiresUserGesture", "setMixedContentMode", "setUserAgentString",
		"setUseWideViewPort", "setLoadWithOverviewMode", "setSupportZoom", "setBuiltInZoomControls",
		"setDisplayZoomControls", "setDatabaseEnabled", "setAppCacheEnabled", "setJavaScriptCanOpenWindowsAutomatically",
		"setSupportMultipleWindows", "setSavePassword", "setGeolocationEnabled", "setLayoutAlgorithm",
	} {
		v.RegisterNative("Landroid/webkit/WebSettings;", ws, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/webkit/WebView;", "setWebViewClient", "(Landroid/webkit/WebViewClient;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_wvc", args[0])
		e.ActiveWebView = self
		e.ActiveWebClient = args[0].Ref
		return vm.NullVal(), nil
	})
	finishWebLoad := func(self *vm.Object, u string) {
		wvc := self.GetField("_wvc").Ref
		if wvc != nil {
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(wvc, "onPageStarted", "(Landroid/webkit/WebView;Ljava/lang/String;Landroid/graphics/Bitmap;)V",
					vm.RefVal(self), vm.RefVal(v.NewString(u)), vm.NullVal())
				_, _ = v.CallVirtual(wvc, "onPageFinished", "(Landroid/webkit/WebView;Ljava/lang/String;)V",
					vm.RefVal(self), vm.RefVal(v.NewString(u)))
			})
		}
	}
	v.RegisterNative("Landroid/webkit/WebView;", "loadUrl", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.NullVal(), nil
		}
		u := v.GoString(args[0].Ref)
		if strings.HasPrefix(u, "javascript:") {
			if e.OnEvalJS != nil {
				e.OnEvalJS(strings.TrimPrefix(u, "javascript:"))
			}
			return vm.NullVal(), nil
		}
		vn := e.getViewNode(self)
		vn.WebURL = u
		if strings.HasPrefix(u, "file://") {
			p := strings.TrimPrefix(u, "file://")
			for strings.HasPrefix(p, "//") {
				p = p[1:]
			}
			if strings.HasPrefix(p, "/android_asset/") {
				assetKey := "assets/" + strings.TrimPrefix(p, "/android_asset/")
				if b, ok := e.APKFiles[assetKey]; ok {
					vn.WebHTML = string(b)
				}
			} else if b, ok := e.VFS.ReadFile(p); ok {
				vn.WebHTML = string(b)
			}
		} else if e.ActiveWebClient != nil && (strings.Contains(u, "tauri.localhost") || strings.Contains(u, "appassets.androidplatform.net")) {
			if st, mime, _, data, handled := e.InterceptWebRequest(u, "GET", nil, nil, true); handled && len(data) > 0 {
				vn.WebHTML = string(data)
				v.Log("[web] Intercepted main frame %s -> status=%d mime=%s len=%dB", u, st, mime, len(data))
			}
		}
		e.ActiveWebView = self
		e.ActiveWebURL = u
		e.ActiveWebHTML = vn.WebHTML
		if e.PresentedActivity != nil {
			e.PresentedActivity.WebURL = u
			if vn.WebHTML != "" {
				e.PresentedActivity.WebHTML = vn.WebHTML
			}
		}
		v.Log("[web] WebView.loadUrl(%s) html=%dB", u, len(vn.WebHTML))
		finishWebLoad(self, u)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "loadDataWithBaseURL", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		base := v.GoString(args[0].Ref)
		html := v.GoString(args[1].Ref)
		vn := e.getViewNode(self)
		vn.WebBaseURL = base
		vn.WebHTML = html
		e.ActiveWebHTML = html
		e.ActiveWebURL = base
		if e.PresentedActivity != nil {
			e.PresentedActivity.WebHTML = html
			if base != "" {
				e.PresentedActivity.WebURL = base
			}
		}
		v.Log("[web] WebView.loadDataWithBaseURL(%s, %dB)", base, len(html))
		finishWebLoad(self, base)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "getUrl", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := e.getViewNode(self).WebURL
		if u == "" {
			u = e.ActiveWebURL
		}
		return vm.RefVal(v.NewString(u)), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "getOriginalUrl", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := e.getViewNode(self).WebURL
		if u == "" {
			u = e.ActiveWebURL
		}
		return vm.RefVal(v.NewString(u)), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "canGoBack", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "evaluateJavascript", "(Ljava/lang/String;Landroid/webkit/ValueCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		script := v.GoString(args[0].Ref)
		if script != "" && e.OnEvalJS != nil {
			e.OnEvalJS(script)
		}
		if len(args) > 1 && args[1].Ref != nil {
			cb := args[1].Ref
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(cb, "onReceiveValue", "(Ljava/lang/Object;)V", vm.RefVal(v.NewString("null")))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/webkit/CookieManager;", "getInstance", "()Landroid/webkit/CookieManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/webkit/CookieManager;")), nil
	})

	// SurfaceView, SurfaceHolder, Surface (used by MBridge PlayerView / SimpleExoPlayer!)
	v.RegisterHostClass("Landroid/view/Surface;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/SurfaceHolder;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/SurfaceView;", "Landroid/view/View;")
	v.RegisterNative("Landroid/view/SurfaceView;", "getHolder", "()Landroid/view/SurfaceHolder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		h := self.GetField("_holder").Ref
		if h == nil {
			h = v.NewObject("Landroid/view/SurfaceHolder;")
			h.SetField("_surface", vm.RefVal(v.NewObject("Landroid/view/Surface;")))
			self.SetField("_holder", vm.RefVal(h))
		}
		return vm.RefVal(h), nil
	})
	v.RegisterNative("Landroid/view/SurfaceHolder;", "getSurface", "()Landroid/view/Surface;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_surface"), nil
	})
	v.RegisterNative("Landroid/view/SurfaceHolder;", "addCallback", "(Landroid/view/SurfaceHolder$Callback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := args[0].Ref
		h := self
		if cb != nil {
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(cb, "surfaceCreated", "(Landroid/view/SurfaceHolder;)V", vm.RefVal(h))
				_, _ = v.CallVirtual(cb, "surfaceChanged", "(Landroid/view/SurfaceHolder;III)V",
					vm.RefVal(h), vm.IntVal(0), vm.IntVal(1080), vm.IntVal(2400))
			})
		}
		return vm.NullVal(), nil
	})
	for _, sm := range []string{"setType", "setKeepScreenOn", "removeCallback", "setFormat", "setFixedSize"} {
		v.RegisterNative("Landroid/view/SurfaceHolder;", sm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/Surface;", "isValid", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})

	// MediaPlayer & AudioManager
	v.RegisterHostClass("Landroid/media/MediaPlayer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaPlayer;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/media/MediaPlayer;", "setDataSource", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 1 {
			self.SetField("_src", args[0])
		} else if len(args) >= 2 {
			self.SetField("_src", args[1])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "prepareAsync", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if l := self.GetField("_prepListener").Ref; l != nil {
			mp := self
			v.PostMain(0, func() {
				_, _ = v.CallVirtual(l, "onPrepared", "(Landroid/media/MediaPlayer;)V", vm.RefVal(mp))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src := v.GoString(self.GetField("_src").Ref)
		v.Log("[media] MediaPlayer.start(%s)", src)
		if e.PresentedActivity != nil {
			e.PresentedActivity.VideoURL = src
			e.PresentedActivity.MediaPlayer = self
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setOnPreparedListener", "(Landroid/media/MediaPlayer$OnPreparedListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_prepListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_compListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "getDuration", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(10000), nil })
	v.RegisterNative("Landroid/media/MediaPlayer;", "isPlaying", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(true), nil })
	v.RegisterNative("Landroid/media/AudioManager;", "getStreamVolume", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(7), nil })
	v.RegisterNative("Landroid/media/AudioManager;", "getStreamMaxVolume", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(15), nil })
}

func (e *Env) inflateLayoutByID(resID uint32) *ViewNode {
	if e.ResTable == nil {
		return nil
	}
	ent, ok := e.ResTable.ByID[resID]
	if !ok || ent.StrVal == "" {
		return nil
	}
	b, ok := e.APKFiles[ent.StrVal]
	if !ok {
		return nil
	}
	xmlRoot, err := dex.ParseAXML(b)
	if err != nil || xmlRoot == nil {
		return nil
	}
	return e.buildViewFromXML(xmlRoot)
}

func (e *Env) buildViewFromXML(xn *dex.XMLNode) *ViewNode {
	if xn.Tag == "include" {
		if la, ok := xn.Attrs["layout"]; ok && la.Data != 0 {
			if inc := e.inflateLayoutByID(la.Data); inc != nil {
				if idAttr, ok2 := xn.Attrs["id"]; ok2 && idAttr.Data != 0 {
					inc.ResID = idAttr.Data
					if e.ResTable != nil {
						if ent, ok3 := e.ResTable.ByID[idAttr.Data]; ok3 {
							inc.ResName = ent.Name
						}
					}
				}
				return inc
			}
		}
	}
	clsDesc := "Landroid/view/View;"
	switch xn.Tag {
	case "LinearLayout":
		clsDesc = "Landroid/widget/LinearLayout;"
	case "FrameLayout":
		clsDesc = "Landroid/widget/FrameLayout;"
	case "RelativeLayout":
		clsDesc = "Landroid/widget/RelativeLayout;"
	case "ScrollView":
		clsDesc = "Landroid/widget/ScrollView;"
	case "HorizontalScrollView":
		clsDesc = "Landroid/widget/HorizontalScrollView;"
	case "TextView":
		clsDesc = "Landroid/widget/TextView;"
	case "EditText":
		clsDesc = "Landroid/widget/EditText;"
	case "Button":
		clsDesc = "Landroid/widget/Button;"
	case "ImageView":
		clsDesc = "Landroid/widget/ImageView;"
	case "ProgressBar":
		clsDesc = "Landroid/widget/ProgressBar;"
	case "WebView":
		clsDesc = "Landroid/webkit/WebView;"
	case "SurfaceView":
		clsDesc = "Landroid/view/SurfaceView;"
	case "VideoView":
		clsDesc = "Landroid/widget/VideoView;"
	default:
		if strings.Contains(xn.Tag, ".") {
			clsDesc = vm.ClassNameToDescriptor(xn.Tag)
		}
	}
	obj := e.VM.NewObject(clsDesc)
	vn := e.getViewNode(obj)
	vn.Tag = xn.Tag
	if xn.Tag == "LinearLayout" {
		vn.Orientation = "horizontal"
	}
	// Invoke custom View constructor <init>(Context, AttributeSet) or <init>(Context) for DEX-defined views (e.g. MBTempContainer, MBridgeVideoView)
	if strings.Contains(xn.Tag, ".") {
		ctx := e.TopAct
		if ctx == nil {
			ctx = e.MainAct
		}
		if ctx == nil {
			ctx = e.AppObj
		}
		if m := e.VM.LookupDirectOrStatic(clsDesc, "<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;)V"); m != nil {
			_, _ = e.VM.ExecMethod(m, obj, []vm.Val{vm.RefVal(ctx), vm.NullVal()})
		} else if m := e.VM.LookupDirectOrStatic(clsDesc, "<init>", "(Landroid/content/Context;)V"); m != nil {
			_, _ = e.VM.ExecMethod(m, obj, []vm.Val{vm.RefVal(ctx)})
		}
	}

	if a, ok := xn.Attrs["id"]; ok && a.Data != 0 {
		vn.ResID = a.Data
		if e.ResTable != nil {
			if ent, ok2 := e.ResTable.ByID[a.Data]; ok2 {
				vn.ResName = ent.Name
			}
		}
	}
	if a, ok := xn.Attrs["orientation"]; ok {
		if a.Data == 1 || a.RawValue == "vertical" {
			vn.Orientation = "vertical"
		} else {
			vn.Orientation = "horizontal"
		}
	}
	if a, ok := xn.Attrs["text"]; ok {
		if a.RawValue != "" {
			vn.Text = a.RawValue
		} else if a.DataType == 0x01 && e.ResTable != nil {
			if ent, ok2 := e.ResTable.ByID[a.Data]; ok2 {
				vn.Text = ent.StrVal
			}
		}
	}
	if a, ok := xn.Attrs["textColor"]; ok {
		if a.DataType == 0x01 && e.ResTable != nil {
			if ent, ok2 := e.ResTable.ByID[a.Data]; ok2 {
				vn.TextColor = dex.DecodeColor(ent.Data)
			}
		} else if a.DataType >= 0x1c && a.DataType <= 0x1f {
			vn.TextColor = dex.DecodeColor(a.Data)
		}
	}
	if a, ok := xn.Attrs["background"]; ok {
		if a.DataType == 0x01 && e.ResTable != nil {
			if ent, ok2 := e.ResTable.ByID[a.Data]; ok2 {
				vn.BgResName = ent.Name
				if ent.TypeName == "color" {
					vn.BgColor = dex.DecodeColor(ent.Data)
				}
			}
		} else if a.DataType >= 0x1c && a.DataType <= 0x1f {
			vn.BgColor = dex.DecodeColor(a.Data)
		}
	}
	if a, ok := xn.Attrs["visibility"]; ok {
		if a.Data == 2 || a.RawValue == "gone" {
			vn.Visibility = 8
		} else if a.Data == 1 || a.RawValue == "invisible" {
			vn.Visibility = 4
		}
	}
	if a, ok := xn.Attrs["textStyle"]; ok && (a.Data&1) != 0 {
		vn.Bold = true
	}
	if a, ok := xn.Attrs["typeface"]; ok && a.Data == 3 {
		vn.Monospace = true
	}
	if a, ok := xn.Attrs["layout_weight"]; ok && a.Data != 0 {
		vn.Weight = 1
	}

	for _, ch := range xn.Children {
		cv := e.buildViewFromXML(ch)
		cv.Parent = vn
		vn.Children = append(vn.Children, cv)
	}
	if strings.Contains(xn.Tag, ".") {
		if m := e.VM.LookupVirtual(obj.Class, "onFinishInflate", "()V"); m != nil {
			_, _ = e.VM.ExecMethod(m, obj, nil)
		}
	}
	return vn
}

func findNodeByResID(n *ViewNode, id uint32) *ViewNode {
	if n == nil || id == 0 {
		return nil
	}
	if n.ResID == id {
		return n
	}
	for _, ch := range n.Children {
		if hit := findNodeByResID(ch, id); hit != nil {
			return hit
		}
	}
	return nil
}

func findNodeByID(n *ViewNode, id uint64) *ViewNode {
	if n == nil {
		return nil
	}
	if n.ID == id {
		return n
	}
	for _, ch := range n.Children {
		if hit := findNodeByID(ch, id); hit != nil {
			return hit
		}
	}
	return nil
}

func findFirstEditText(n *ViewNode) *ViewNode {
	if n == nil {
		return nil
	}
	if n.Tag == "EditText" {
		return n
	}
	for _, ch := range n.Children {
		if hit := findFirstEditText(ch); hit != nil {
			return hit
		}
	}
	return nil
}

// LaunchActivityIntent runs a launched secondary Activity (e.g., fullscreen media or detail view).
func (e *Env) LaunchActivityIntent(intentObj *vm.Object) {
	comp := ""
	if intentObj != nil {
		if m, ok := intentObj.Data.(interface{}); ok {
			_ = m
		}
	}
	// Read component class from Intent via reflection/type check
	clsName := ""
	if intentObj != nil {
		// intentData is private in android_core.go, same package!
		type hasComp interface{}
		_ = hasComp(nil)
	}
	// Access intentData directly? Better: store comp in field too! Let's check intentObj.Data via helper.
	if intentObj != nil {
		comp = fmt.Sprintf("%v", intentObj.Data)
		if idx := strings.Index(comp, " L"); idx >= 0 {
			rest := comp[idx+1:]
			if semi := strings.IndexByte(rest, ';'); semi >= 0 {
				clsName = rest[:semi+1]
			}
		}
	}
	if clsName == "" {
		return
	}
	e.VM.Log("[activity] startActivity(%s)", clsName)
	actObj := e.VM.NewObject(clsName)
	actObj.SetField("_intent", vm.RefVal(intentObj))
	e.TopAct = actObj
	e.PresentedActivity = &ActivityPresentation{
		ActivityClass: vm.DescriptorToClassName(clsName),
		ActivityObj:   actObj,
	}
	if initM := e.VM.LookupDirectOrStatic(clsName, "<init>", "()V"); initM != nil {
		_, _ = e.VM.ExecMethod(initM, actObj, nil)
	}
	if onCreate := e.VM.LookupVirtual(actObj.Class, "onCreate", "(Landroid/os/Bundle;)V"); onCreate != nil {
		_, exc := e.VM.ExecMethod(onCreate, actObj, []vm.Val{vm.NullVal()})
		if exc != nil {
			e.VM.Log("[activity] onCreate exc: %s", e.VM.FormatException(exc))
		}
	}
	if onResume := e.VM.LookupVirtual(actObj.Class, "onResume", "()V"); onResume != nil {
		_, _ = e.VM.ExecMethod(onResume, actObj, nil)
	}
	e.VM.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}

// ExportUI exports the live Android view hierarchy, active dialog, and fullscreen overlay as JSON.
func (e *Env) ExportUI() *UISnapshot {
	var walk func(*ViewNode) *UINodeSnap
	walk = func(n *ViewNode) *UINodeSnap {
		if n == nil {
			return nil
		}
		sn := &UINodeSnap{
			ID:          n.ID,
			ResID:       n.ResID,
			ResName:     n.ResName,
			Tag:         n.Tag,
			Orientation: n.Orientation,
			Text:        n.Text,
			Hint:        n.Hint,
			TextColor:   n.TextColor,
			BgColor:     n.BgColor,
			BgResName:   n.BgResName,
			TextSize:    n.TextSizeSp,
			Bold:        n.Bold,
			Monospace:   n.Monospace,
			Visibility:  n.Visibility,
			Enabled:     n.Enabled,
			Clickable:   n.Clickable || n.OnClick != nil,
			Weight:      n.Weight,
			WebURL:      n.WebURL,
			WebHTML:     n.WebHTML,
		}
		for _, ch := range n.Children {
			sn.Children = append(sn.Children, walk(ch))
		}
		return sn
	}
	snap := &UISnapshot{
		Root:  walk(e.RootView),
		Toast: e.LastToast,
	}
	if e.ActiveDialog != nil {
		ds := e.ActiveDialog
		dl := &UIDialogSnap{
			Title:    ds.Title,
			Message:  ds.Message,
			HasInput: ds.InputView != nil,
		}
		if ds.InputView != nil {
			dl.Hint = ds.InputView.Hint
			dl.InitialText = ds.InputView.Text
			dl.Multiline = strings.Contains(ds.Title, "粘贴") || strings.Contains(strings.ToLower(ds.Title), "paste")
		} else if ds.ContentView != nil {
			// Extract TextView body for custom content dialogs
			var collect func(*ViewNode)
			collect = func(n *ViewNode) {
				if n == nil {
					return
				}
				if n.Text != "" {
					if dl.BodyText != "" {
						dl.BodyText += "\n"
					}
					dl.BodyText += n.Text
				}
				for _, c := range n.Children {
					collect(c)
				}
			}
			collect(ds.ContentView)
		}
		for _, a := range ds.Actions {
			dl.Actions = append(dl.Actions, a.Label)
		}
		snap.Dialog = dl
	}
	if e.PresentedActivity != nil {
		pa := e.PresentedActivity
		snap.Overlay = &UIOverlaySnap{
			ActivityClass: pa.ActivityClass,
			VideoURL:      pa.VideoURL,
			VideoEnded:    pa.VideoEnded,
			WebURL:        pa.WebURL,
			WebHTML:       pa.WebHTML,
			Texts:         pa.Texts,
		}
	}
	if e.ActiveWebURL != "" || e.ActiveWebHTML != "" {
		wv := &UIWebViewSnap{
			URL:          e.ActiveWebURL,
			HTML:         e.ActiveWebHTML,
			JSSyncValues: make(map[string]map[string]any),
		}
		for k, obj := range e.WebJSInterfaces {
			wv.JSInterfaces = append(wv.JSInterfaces, k)
			if obj != nil && obj.Class != nil {
				vals := map[string]any{}
				for cur := obj.Class; cur != nil; cur = cur.Super {
					for _, m := range cur.MethodList {
						if len(m.Params) != 0 || m.ReturnType == "V" {
							continue
						}
						isJSIface := false
						for _, ann := range m.Annotations {
							if ann == "Landroid/webkit/JavascriptInterface;" {
								isJSIface = true
								break
							}
						}
						if !isJSIface {
							continue
						}
						res, exc := e.VM.ExecMethod(m, obj, nil)
						if exc != nil {
							continue
						}
						switch m.ReturnType {
						case "Z":
							vals[m.Name] = res.Bool()
						case "I", "S", "B", "C":
							vals[m.Name] = res.Int()
						case "J":
							vals[m.Name] = res.Long()
						case "F":
							vals[m.Name] = res.Float()
						case "D":
							vals[m.Name] = res.Double()
						default:
							vals[m.Name] = e.VM.GoString(res.Ref)
						}
					}
				}
				if len(vals) > 0 {
					wv.JSSyncValues[k] = vals
				}
			}
		}
		snap.WebView = wv
	}
	return snap
}

// InterceptWebRequest invokes the active WebViewClient.shouldInterceptRequest(webView, req)
// so virtual app origins (e.g. http://tauri.localhost/...) serve real guest assets and IPC.
func (e *Env) InterceptWebRequest(targetURL, method string, headers map[string]string, body []byte, mainFrame bool) (status int, mime string, respHeaders map[string]string, data []byte, handled bool) {
	if e.ActiveWebClient == nil || e.ActiveWebView == nil {
		return 0, "", nil, nil, false
	}
	if method == "" {
		method = "GET"
	}
	req := e.VM.NewObject("Landroid/webkit/WebResourceRequest;")
	uriObj := e.VM.NewObjectWithData("Landroid/net/Uri;", targetURL)
	req.SetField("url", vm.RefVal(uriObj))
	req.SetField("method", vm.RefVal(e.VM.NewString(method)))
	req.SetField("mainFrame", vm.BoolVal(mainFrame))
	hm := &javaMap{}
	for k, val := range headers {
		hm.put(e.VM, e.VM.NewString(k), e.VM.NewString(val))
	}
	req.SetField("headers", vm.RefVal(e.VM.NewObjectWithData("Ljava/util/HashMap;", hm)))

	res, exc := e.VM.CallVirtual(e.ActiveWebClient, "shouldInterceptRequest",
		"(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;",
		vm.RefVal(e.ActiveWebView), vm.RefVal(req))
	if exc != nil {
		e.VM.Log("[web] shouldInterceptRequest(%s) exc: %s", targetURL, e.VM.FormatException(exc))
		return 0, "", nil, nil, false
	}
	if res.Ref == nil {
		return 0, "", nil, nil, false
	}
	status = int(res.Ref.GetField("status").Int())
	if status == 0 {
		status = 200
	}
	mime = e.VM.GoString(res.Ref.GetField("mime").Ref)
	respHeaders = make(map[string]string)
	if hdrObj := res.Ref.GetField("headers").Ref; hdrObj != nil {
		if m, ok := hdrObj.Data.(*javaMap); ok && m != nil {
			m.mu.RLock()
			for _, ent := range m.entries {
				respHeaders[e.VM.GoString(ent.key)] = e.VM.GoString(ent.val)
			}
			m.mu.RUnlock()
		}
	}
	if isObj := res.Ref.GetField("data").Ref; isObj != nil {
		if st, ok := isObj.Data.(*ioInStream); ok && st != nil && st.r != nil {
			data, _ = io.ReadAll(st.r)
		} else {
			// Fallback: read via InputStream.read([B)I
			buf := e.VM.NewArray("[B", 16384)
			var out []byte
			for {
				n, rExc := e.VM.CallVirtual(isObj, "read", "([B)I", vm.RefVal(buf))
				if rExc != nil || n.Int() <= 0 {
					break
				}
				out = append(out, buf.ArrByte[:n.Int()]...)
			}
			data = out
		}
	}
	return status, mime, respHeaders, data, true
}

// CallWebJSInterface invokes a @JavascriptInterface method exposed on WebView (e.g. ipc.postMessage).
func (e *Env) CallWebJSInterface(iface, method string, args []string) (string, error) {
	obj := e.WebJSInterfaces[iface]
	if obj == nil {
		return "", fmt.Errorf("JS interface %q not registered", iface)
	}
	var target *vm.Method
	for cur := obj.Class; cur != nil && target == nil; cur = cur.Super {
		for _, m := range cur.MethodList {
			if m.Name == method && len(m.Params) == len(args) {
				target = m
				break
			}
		}
	}
	if target == nil {
		return "", fmt.Errorf("JS interface method %s.%s(%d args) not found", iface, method, len(args))
	}
	vargs := make([]vm.Val, len(args))
	for i, a := range args {
		switch target.Params[i] {
		case "I":
			var n int32
			fmt.Sscanf(a, "%d", &n)
			vargs[i] = vm.IntVal(n)
		case "J":
			var n int64
			fmt.Sscanf(a, "%d", &n)
			vargs[i] = vm.LongVal(n)
		case "Z":
			vargs[i] = vm.BoolVal(a == "true" || a == "1")
		default:
			vargs[i] = vm.RefVal(e.VM.NewString(a))
		}
	}
	res, exc := e.VM.ExecMethod(target, obj, vargs)
	if exc != nil {
		return "", fmt.Errorf("%s", e.VM.GoString(exc))
	}
	switch target.ReturnType {
	case "V":
		return "", nil
	case "Z":
		if res.Bool() {
			return "true", nil
		}
		return "false", nil
	case "I":
		return fmt.Sprintf("%d", res.Int()), nil
	case "J":
		return fmt.Sprintf("%d", res.Long()), nil
	default:
		if res.Ref == nil {
			return "", nil
		}
		return e.VM.GoString(res.Ref), nil
	}
}

func (e *Env) TapView(viewID uint64) bool {
	vn := findNodeByID(e.RootView, viewID)
	if vn == nil || !vn.Enabled || vn.OnClick == nil {
		return false
	}
	_, exc := e.VM.CallVirtual(vn.OnClick, "onClick", "(Landroid/view/View;)V", vm.RefVal(vn.Obj))
	if exc != nil {
		e.VM.Log("[ui] onClick exc: %s", e.VM.FormatException(exc))
	}
	e.VM.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

func (e *Env) TapDialogAction(idx int, inputText string) bool {
	ds := e.ActiveDialog
	if ds == nil || idx < 0 || idx >= len(ds.Actions) {
		return false
	}
	if ds.InputView != nil && inputText != "" {
		ds.InputView.Text = inputText
	}
	act := ds.Actions[idx]
	e.ActiveDialog = nil
	if act.Listener != nil {
		_, exc := e.VM.CallVirtual(act.Listener, "onClick", "(Landroid/content/DialogInterface;I)V",
			vm.RefVal(ds.DialogObj), vm.IntVal(act.Which))
		if exc != nil {
			e.VM.Log("[ui] dialog onClick exc: %s", e.VM.FormatException(exc))
		}
	}
	e.VM.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

func (e *Env) NotifyVideoEnded() {
	pa := e.PresentedActivity
	if pa == nil || pa.VideoEnded {
		return
	}
	pa.VideoEnded = true
	if mp := pa.MediaPlayer; mp != nil {
		if l := mp.GetField("_compListener").Ref; l != nil {
			_, _ = e.VM.CallVirtual(l, "onCompletion", "(Landroid/media/MediaPlayer;)V", vm.RefVal(mp))
		}
	}
	e.VM.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}

func (e *Env) DismissPresentedActivity() {
	pa := e.PresentedActivity
	if pa == nil {
		return
	}
	act := pa.ActivityObj
	e.PresentedActivity = nil
	e.TopAct = e.MainAct
	if act != nil {
		// Trigger onDestroy so the presented Activity releases resources cleanly
		if m := e.VM.LookupVirtual(act.Class, "onDestroy", "()V"); m != nil {
			_, _ = e.VM.ExecMethod(m, act, nil)
		}
	}
	e.VM.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}

func (e *Env) FindViewByResName(name string) *ViewNode {
	var walk func(*ViewNode) *ViewNode
	walk = func(n *ViewNode) *ViewNode {
		if n == nil {
			return nil
		}
		if n.ResName == name {
			return n
		}
		for _, ch := range n.Children {
			if hit := walk(ch); hit != nil {
				return hit
			}
		}
		return nil
	}
	return walk(e.RootView)
}
