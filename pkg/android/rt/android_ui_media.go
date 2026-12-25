package rt

import (
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type ViewNode struct {
	direction            uint8
	relativePadding      bool
	explicitID           bool
	attached             bool
	layoutRequested      bool
	forceLayoutEpoch     uint32
	measuredPass         uint64
	lastMeasureWS        int32
	lastMeasureHS        int32
	guestScroll          bool
	guestScrolling       bool
	verticalScroll       bool
	scrollContentLaidOut bool
	clipPaddingDisabled  bool
	pendingScrollY       *int32
	customLayout         bool
	list                 *listViewState
	listRow              *listRow
	recycledRowToken     uint64
	transform            *viewTransform
	box                  childBox
	ID                   uint64
	ResID                uint32
	ResName              string
	Tag                  string // Android class name / XML tag
	Obj                  *vm.Object
	Parent               *ViewNode
	Children             []*ViewNode
	Orientation          string // "vertical" | "horizontal"
	Text                 string
	Hint                 string
	TextColor            string
	BgColor              string
	BgResName            string
	BgImage              string
	SrcImage             string
	LayoutResID          uint32
	InflatedID           uint32
	TextSizeSp           float64
	Bold                 bool
	Monospace            bool
	Gravity              string
	Visibility           int32 // 0=VISIBLE, 4=INVISIBLE, 8=GONE
	Enabled              bool
	Clickable            bool
	clickDisabled        bool
	focusedSelf          bool
	focusability         uint8
	focusedChild         *ViewNode
	Weight               float64
	OnClick              *vm.Object
	TextWatchers         []*vm.Object
	layoutListeners      []*vm.Object
	xmlAttrs             map[string]dex.XMLAttr
	WebURL               string
	WebHTML              string
	WebBaseURL           string
	webNavigation        uint64
	webDestroyed         bool
	webIntercepted       bool
	webThirdPartyCookies bool
	webRevision          uint64
	webCallbacks         map[uint64]*vm.Object
	webHistory           *webHistory
	webInterfaces        map[string]*vm.Object
	webBindings          map[string]*vm.Object
	webUserAgent         string
	webSnapshot          *UIWebViewSnap
	VideoURL             string
}

type DialogAction struct {
	Label    string
	Which    int32
	Listener *vm.Object
	ViewNode *ViewNode
}

type DialogState struct {
	id          uint64
	inputs      []*ViewNode
	onAction    func(int32)
	Title       string
	Message     string
	ContentView *ViewNode
	InputView   *ViewNode
	Actions     []DialogAction
	DialogObj   *vm.Object
}

// JSON snapshot structs exported to browser DOM
type UINodeSnap struct {
	RowToken    uint64         `json:"rowToken,omitempty"`
	Scrollable  bool           `json:"scrollable,omitempty"`
	Transform   *viewTransform `json:"transform,omitempty"`
	Viewport    *[2]int32      `json:"viewport,omitempty"`
	Frame       *[4]int32      `json:"frame,omitempty"`
	Clip        *[4]int32      `json:"clip,omitempty"`
	Layout      *viewStyle     `json:"layout,omitempty"`
	ID          uint64         `json:"id"`
	ResID       uint32         `json:"resId,omitempty"`
	ResName     string         `json:"resName,omitempty"`
	Tag         string         `json:"tag"`
	Orientation string         `json:"orientation,omitempty"`
	Text        string         `json:"text,omitempty"`
	Hint        string         `json:"hint,omitempty"`
	TextColor   string         `json:"textColor,omitempty"`
	BgColor     string         `json:"bgColor,omitempty"`
	BgResName   string         `json:"bgResName,omitempty"`
	BgImage     string         `json:"bgImage,omitempty"`
	SrcImage    string         `json:"srcImage,omitempty"`
	TextSize    float64        `json:"textSize,omitempty"`
	Bold        bool           `json:"bold,omitempty"`
	Monospace   bool           `json:"monospace,omitempty"`
	Visibility  int32          `json:"visibility"`
	Enabled     bool           `json:"enabled"`
	Clickable   bool           `json:"clickable,omitempty"`
	Weight      float64        `json:"weight,omitempty"`
	WebURL      string         `json:"webUrl,omitempty"`
	WebHTML     string         `json:"webHtml,omitempty"`
	WebHandled  bool           `json:"webIntercepted,omitempty"`
	WebRevision uint64         `json:"webRevision,omitempty"`
	WebBridge   *UIWebBridge   `json:"webBridge,omitempty"`
	Children    []*UINodeSnap  `json:"children,omitempty"`
}

type UIDialogInput struct {
	Hint        string `json:"hint,omitempty"`
	InitialText string `json:"initialText,omitempty"`
	Secure      bool   `json:"secure,omitempty"`
	Multiline   bool   `json:"multiline,omitempty"`
}

func (e *Env) showDialog(ds *DialogState) {
	e.dialogSerial++
	ds.id = e.dialogSerial
	e.ActiveDialog = ds
}

type UIDialogSnap struct {
	ActionStyles []string        `json:"actionStyles,omitempty"`
	DialogID     uint64          `json:"dialogId"`
	Inputs       []UIDialogInput `json:"inputs,omitempty"`
	Title        string          `json:"title"`
	Message      string          `json:"message,omitempty"`
	BodyText     string          `json:"bodyText,omitempty"`
	HasInput     bool            `json:"hasInput"`
	Multiline    bool            `json:"multiline,omitempty"`
	Hint         string          `json:"hint,omitempty"`
	InitialText  string          `json:"initialText,omitempty"`
	Actions      []string        `json:"actions"`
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
	ViewID      uint64 `json:"viewId,omitempty"`
	WebHandled  bool   `json:"webIntercepted,omitempty"`
	WebRevision uint64 `json:"webRevision,omitempty"`
	URL         string `json:"url"`
	HTML        string `json:"html,omitempty"`
	UIWebBridge
}

type UIWebBridge struct {
	JSInterfaces []string                  `json:"jsInterfaces,omitempty"`
	JSSyncValues map[string]map[string]any `json:"jsSyncValues,omitempty"`
	UserAgent    string                    `json:"userAgent,omitempty"`
}

type UISnapshot struct {
	DarkMode      bool           `json:"darkMode,omitempty"`
	CanGoBack     bool           `json:"canGoBack,omitempty"`
	Root          *UINodeSnap    `json:"root"`
	ScrollPending bool           `json:"scrollPending,omitempty"`
	Dialog        *UIDialogSnap  `json:"dialog,omitempty"`
	Toast         string         `json:"toast,omitempty"`
	Overlay       *UIOverlaySnap `json:"overlay,omitempty"`
	WebView       *UIWebViewSnap `json:"webView,omitempty"`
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
		ID:             uint64(o.ID),
		Tag:            tag,
		Obj:            o,
		Enabled:        true,
		verticalScroll: isVerticalScrollContainer(o.Class),
	}
	if tag == "LinearLayout" || e.VM.IsAssignableFrom(o.Class, e.VM.ResolveClass("Landroid/widget/LinearLayout;")) {
		vn.Orientation = "horizontal"
	}
	o.Data = vn
	return vn
}

func (e *Env) resolveStringRes(id uint32) string {
	if e.ResTable != nil {
		if ent, ok := e.displayResource(id); ok && ent.StrVal != "" {
			return ent.StrVal
		}
	}
	switch id {
	case 0x0104000a, 0x01040013:
		return "OK"
	case 0x01040000, 0x01040009:
		return "Cancel"
	}
	return ""
}

func (e *Env) RegisterAndroidUIMedia() {
	v := e.VM

	// Application & Activity
	v.RegisterHostClass("Landroid/app/Application;", "Landroid/content/ContextWrapper;")
	v.RegisterHostClass("Landroid/app/Activity;", "Landroid/content/ContextWrapper;")
	e.registerActivityRecreation()
	v.RegisterHostClass("Landroid/app/Dialog;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/app/AlertDialog;", "Landroid/app/Dialog;")
	v.RegisterHostClass("Landroid/app/AlertDialog$Builder;", "Ljava/lang/Object;")

	v.RegisterNative("Landroid/app/Application;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Application;", "onCreate", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Application;", "registerActivityLifecycleCallbacks", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })

	v.RegisterNative("Landroid/app/Activity;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onCreate", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/Activity;", "onPostCreate", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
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
		if self.GetField("_intentNull").Bool() {
			return vm.NullVal(), nil
		}
		if it := self.GetField("_intent").Ref; it != nil {
			return vm.RefVal(it), nil
		}
		it := v.NewObject("Landroid/content/Intent;")
		_, _ = v.CallVirtual(it, "<init>", "()V")
		self.SetField("_intent", vm.RefVal(it))
		return vm.RefVal(it), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "setIntent", "(Landroid/content/Intent;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_intent", args[0])
		self.SetField("_intentNull", vm.BoolVal(args[0].Ref == nil))
		return vm.NullVal(), nil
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
		root := e.inflateWith(resID, e.inflater(self), nil)
		if root != nil {
			self.SetField("_contentView", vm.RefVal(root.Obj))
			attachToWindowContent(self, root)
			if e.TopAct == nil || self == e.TopAct {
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
			if e.TopAct == nil || self == e.TopAct {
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
			if e.TopAct == nil || self == e.TopAct {
				e.RootView = vn
			}
			e.trackGraphicView(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	for _, reqCls := range []string{"Landroid/app/Activity;", "Landroid/view/View;", "Landroid/app/Dialog;", "Landroid/view/Window;"} {
		v.RegisterNative(reqCls, "requireViewById", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			found, exc := v.CallVirtual(self, "findViewById", "(I)Landroid/view/View;", args[0])
			if exc != nil {
				return vm.NullVal(), exc
			}
			if found.Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", fmt.Sprintf("ID 0x%x does not reference a View", uint32(args[0].Int())))
			}
			return found, nil
		})
	}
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
		return vm.BoolVal(self.GetField("_finishing").Bool() || self.GetField("_destroyed").Bool()), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "isChild", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "hasWindowFocus", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		focused := self != nil && !self.GetField("_finishing").Bool() && !self.GetField("_destroyed").Bool() &&
			(e.TopAct == nil || e.TopAct == self)
		return vm.BoolVal(focused), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "setTitle", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_title", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "setTitle", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s, exc := v.CallVirtual(self, "getString", "(I)Ljava/lang/String;", args[0]); exc == nil && s.Ref != nil {
			self.SetField("_title", s)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getTitle", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if t := self.GetField("_title").Ref; t != nil {
			return vm.RefVal(t), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "finish", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.finishActivity(self)
		return vm.NullVal(), nil
	})
	e.registerActivityTasks()
	v.RegisterNative("Landroid/app/Activity;", "onBackPressed", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == e.TopAct && e.foregroundTask.Launcher && self.Class.Descriptor == e.foregroundTask.Base &&
			len(e.activityStack) == 0 && e.moveActivityTaskToBack(self, false) {
			return vm.NullVal(), nil
		}
		return v.CallVirtual(self, "finish", "()V")
	})
	v.RegisterNative("Landroid/app/Activity;", "onRestart", "()V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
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
	v.RegisterHostInterface("Landroid/window/OnBackInvokedCallback;")
	v.RegisterHostInterface("Landroid/window/OnBackAnimationCallback;", "Landroid/window/OnBackInvokedCallback;")
	v.RegisterHostInterface("Landroid/window/OnBackInvokedDispatcher;")
	getFragMap := func(fm *vm.Object) map[string]*vm.Object {
		if fm == nil {
			return nil
		}
		if m, ok := fm.Data.(map[string]*vm.Object); ok && m != nil {
			return m
		}
		m := make(map[string]*vm.Object)
		fm.Data = m
		return m
	}
	v.RegisterNative("Landroid/app/FragmentManager;", "findFragmentByTag", "(Ljava/lang/String;)Landroid/app/Fragment;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			if f := getFragMap(self)[v.GoString(args[0].Ref)]; f != nil {
				return vm.RefVal(f), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/FragmentManager;", "beginTransaction", "()Landroid/app/FragmentTransaction;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ft := v.NewObject("Landroid/app/FragmentTransaction;")
		ft.SetField("_fm", vm.RefVal(self))
		return vm.RefVal(ft), nil
	})
	v.RegisterNative("Landroid/app/FragmentManager;", "executePendingTransactions", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	addFragToTx := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fm := self.GetField("_fm").Ref
		var frag *vm.Object
		var tag string
		if len(args) == 2 && args[0].Ref != nil {
			frag = args[0].Ref
			tag = v.GoString(args[1].Ref)
		} else if len(args) >= 3 && args[1].Ref != nil {
			frag = args[1].Ref
			tag = v.GoString(args[2].Ref)
		}
		if fm != nil && frag != nil && tag != "" {
			getFragMap(fm)[tag] = frag
		}
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Landroid/app/FragmentTransaction;", "add", "", addFragToTx)
	v.RegisterNative("Landroid/app/FragmentTransaction;", "replace", "", addFragToTx)
	v.RegisterNative("Landroid/app/FragmentTransaction;", "commit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/app/FragmentTransaction;", "commitAllowingStateLoss", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getFragmentManager", "()Landroid/app/FragmentManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		fm := self.GetField("_fragMgr").Ref
		if fm == nil {
			fm = v.NewObjectWithData("Landroid/app/FragmentManager;", make(map[string]*vm.Object))
			self.SetField("_fragMgr", vm.RefVal(fm))
		}
		return vm.RefVal(fm), nil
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
			ds.collectInputs(ds.ContentView)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setPositiveButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Actions = append(ds.Actions, DialogAction{Label: v.GoString(args[0].Ref), Which: -1, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	for _, m := range []string{"setCancelable", "setOnKeyListener", "setIcon", "setInverseBackgroundForced", "setRecycleOnMeasureEnabled"} {
		v.RegisterNative("Landroid/app/AlertDialog$Builder;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if e.TopAct != nil {
			return vm.RefVal(e.TopAct), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setTitle", "(I)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok && len(args) > 0 {
			ds.Title = e.resolveStringRes(uint32(args[0].Int()))
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setMessage", "(I)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok && len(args) > 0 {
			ds.Message = e.resolveStringRes(uint32(args[0].Int()))
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNeutralButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Actions = append(ds.Actions, DialogAction{Label: v.GoString(args[0].Ref), Which: -3, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setPositiveButton", "(ILandroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			lbl := e.resolveStringRes(uint32(args[0].Int()))
			if lbl == "" {
				lbl = "OK"
			}
			ds.Actions = append(ds.Actions, DialogAction{Label: lbl, Which: -1, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNegativeButton", "(ILandroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			lbl := e.resolveStringRes(uint32(args[0].Int()))
			if lbl == "" {
				lbl = "Cancel"
			}
			ds.Actions = append(ds.Actions, DialogAction{Label: lbl, Which: -2, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	for _, dm := range []string{"setCancelable", "setCanceledOnTouchOutside", "setOnKeyListener"} {
		v.RegisterNative("Landroid/app/Dialog;", dm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setNegativeButton", "(Ljava/lang/CharSequence;Landroid/content/DialogInterface$OnClickListener;)Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ds, ok := self.Data.(*DialogState); ok {
			ds.Actions = append(ds.Actions, DialogAction{Label: v.GoString(args[0].Ref), Which: -2, Listener: args[1].Ref})
		}
		return vm.RefVal(self), nil
	})
	for _, name := range []string{"Cancel", "Dismiss", "Show"} {
		field := "_" + strings.ToLower(name) + "Listener"
		param := "(Landroid/content/DialogInterface$On" + name + "Listener;)"
		v.RegisterNative("Landroid/app/Dialog;", "setOn"+name+"Listener", param+"V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField(field, args[0])
			return vm.NullVal(), nil
		})
		if name != "Show" {
			v.RegisterNative("Landroid/app/AlertDialog$Builder;", "setOn"+name+"Listener", param+"Landroid/app/AlertDialog$Builder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				self.SetField(field, args[0])
				return vm.RefVal(self), nil
			})
		}
	}
	for _, method := range []string{"create", "show"} {
		v.RegisterNative("Landroid/app/AlertDialog$Builder;", method, "()Landroid/app/AlertDialog;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			var state DialogState
			if ds, ok := self.Data.(*DialogState); ok {
				state = *ds
				state.Actions = slices.Clone(ds.Actions)
			}
			dialog := v.NewObjectWithData("Landroid/app/AlertDialog;", &state)
			state.DialogObj = dialog
			for _, field := range []string{"_cancelListener", "_dismissListener"} {
				dialog.SetField(field, self.GetField(field))
			}
			if method == "show" {
				if _, ex := v.CallVirtual(dialog, "show", "()V"); ex != nil {
					return vm.NullVal(), ex
				}
			}
			return vm.RefVal(dialog), nil
		})
	}
	postDialogListener := func(dialog *vm.Object, name string) {
		if listener := dialog.GetField("_" + strings.ToLower(name) + "Listener").Ref; listener != nil {
			v.PostMain(0, func() {
				if _, ex := v.CallVirtual(listener, "on"+name, "(Landroid/content/DialogInterface;)V", vm.RefVal(dialog)); ex != nil {
					v.Log("[dialog-exc] on%s: %s", name, v.FormatException(ex))
				}
			})
		}
	}
	v.RegisterNative("Landroid/app/Dialog;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil && len(args) > 0 && args[0].Ref != nil {
			self.SetField("_context", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "getOnBackInvokedDispatcher", "()Landroid/window/OnBackInvokedDispatcher;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/window/OnBackInvokedDispatcher;")), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "onContentChanged", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getElevation", "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(0), nil
	})
	e.registerViewConfiguration()
	v.RegisterNative("Landroid/app/Dialog;", "onCreate", "(Landroid/os/Bundle;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "onStart", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "onStop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "setContentView", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			if root := e.inflateLayoutByID(uint32(args[0].Int())); root != nil {
				self.SetField("_contentView", vm.RefVal(root.Obj))
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "findViewById", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			want := uint32(args[0].Int())
			if cv := self.GetField("_contentView").Ref; cv != nil {
				if hit := findNodeByResID(e.getViewNode(cv), want); hit != nil {
					return vm.RefVal(hit.Obj), nil
				}
			}
			if w := self.GetField("_window").Ref; w != nil {
				if found, exc := v.CallVirtual(w, "findViewById", "(I)Landroid/view/View;", args[0]); exc == nil && found.Ref != nil {
					return found, nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "show", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_showing").Bool() {
			return vm.NullVal(), nil
		}
		if !self.GetField("_created").Bool() {
			self.SetField("_created", vm.BoolVal(true))
			if _, exc := v.CallVirtual(self, "onCreate", "(Landroid/os/Bundle;)V", vm.NullVal()); exc != nil {
				v.Log("[dialog-exc] %s.onCreate: %s", self.Class.Descriptor, v.FormatException(exc))
			}
		}
		_, _ = v.CallVirtual(self, "onStart", "()V")
		self.SetField("_showing", vm.BoolVal(true))
		if ds, ok := self.Data.(*DialogState); ok {
			e.showDialog(ds)
		}
		if e.ActiveDialog == nil && self != nil && self.Class != nil {
			// AppCompat / Material AlertDialog (e.g. androidx.appcompat.app.AlertDialog / R8-obfuscated Lf/f;)
			// stores title, message, and (-1/-2/-3) button Messages on its AlertController instance field.
			for c := self.Class; c != nil && e.ActiveDialog == nil; c = c.Super {
				for _, fd := range c.FieldOrder {
					ctrl := self.GetField(c.Descriptor + "." + fd.Name).Ref
					if ctrl == nil {
						ctrl = self.GetField(fd.Name).Ref
					}
					if ctrl == nil || ctrl.Class == nil || ctrl.Class.IsHost {
						continue
					}
					hasWin := false
					msgCount := 0
					for _, cfd := range ctrl.Class.FieldOrder {
						if cfd.Type == "Landroid/view/Window;" {
							hasWin = true
						} else if cfd.Type == "Landroid/os/Message;" {
							msgCount++
						}
					}
					if !hasWin || msgCount < 2 {
						continue
					}
					synth := &DialogState{DialogObj: self}
					var headerStrs []string
					lastCharSeq := ""
					seenMsgField := false
					btnIdx := 0
					for _, cfd := range ctrl.Class.FieldOrder {
						fv := ctrl.GetField(ctrl.Class.Descriptor + "." + cfd.Name).Ref
						if fv == nil {
							fv = ctrl.GetField(cfd.Name).Ref
						}
						if cfd.Type == "Ljava/lang/CharSequence;" || cfd.Type == "Ljava/lang/String;" {
							txt := ""
							if fv != nil {
								txt = v.GoString(fv)
							}
							lastCharSeq = txt
							if !seenMsgField && cfd.Type != "Landroid/widget/Button;" {
								headerStrs = append(headerStrs, txt)
							}
						} else if cfd.Type == "Landroid/widget/Button;" {
							seenMsgField = true
							lastCharSeq = ""
						} else if cfd.Type == "Landroid/os/Message;" {
							seenMsgField = true
							btnIdx++
							defWhich := int32(-btnIdx)
							if strings.TrimSpace(lastCharSeq) != "" || fv != nil {
								lbl := strings.TrimSpace(lastCharSeq)
								if lbl == "" {
									if defWhich == -1 {
										lbl = "OK"
									} else if defWhich == -2 {
										lbl = "Cancel"
									}
								}
								var listener *vm.Object
								which := defWhich
								if fv != nil {
									if w := fv.GetField("what").Int(); w != 0 {
										which = w
									}
									listener = fv.GetField("obj").Ref
								}
								if lbl != "" {
									synth.Actions = append(synth.Actions, DialogAction{
										Label:    lbl,
										Which:    which,
										Listener: listener,
									})
								}
							}
							lastCharSeq = ""
						}
					}
					if len(headerStrs) > 0 {
						synth.Title = headerStrs[0]
					}
					if len(headerStrs) > 1 {
						synth.Message = headerStrs[1]
					}
					if len(synth.Actions) > 0 || synth.Title != "" || synth.Message != "" {
						if len(synth.Actions) == 0 {
							synth.Actions = []DialogAction{{Label: "OK", Which: -1}}
						}
						e.showDialog(synth)
					}
				}
			}
		}
		cv := self.GetField("_contentView").Ref
		if cv == nil {
			if w := self.GetField("_window").Ref; w != nil {
				cv = w.GetField("_decor").Ref
			}
		}
		if cv != nil {
			dvn := e.getViewNode(cv)
			if e.ActiveDialog == nil && dvn != nil {
				synth := &DialogState{DialogObj: self}
				btnCls := v.ResolveClass("Landroid/widget/Button;")
				var texts []string
				var scanDlg func(n *ViewNode)
				scanDlg = func(n *ViewNode) {
					if n == nil || n.Visibility == 8 {
						return
					}
					ltag := strings.ToLower(n.Tag)
					isBtn := (strings.Contains(ltag, "button") && !strings.Contains(ltag, "layout")) ||
						(n.Obj != nil && btnCls != nil && v.IsAssignableFrom(n.Obj.Class, btnCls))
					if isBtn && strings.TrimSpace(n.Text) != "" {
						synth.Actions = append(synth.Actions, DialogAction{
							Label:    strings.TrimSpace(n.Text),
							ViewNode: n,
						})
						return
					}
					if n.Tag != "EditText" && strings.TrimSpace(n.Text) != "" {
						texts = append(texts, strings.TrimSpace(n.Text))
					}
					for _, ch := range n.Children {
						scanDlg(ch)
					}
				}
				scanDlg(dvn)
				synth.collectInputs(dvn)
				if len(texts) > 0 {
					synth.Title = texts[0]
					if len(texts) > 1 {
						synth.Message = strings.Join(texts[1:], "\n")
					}
				}
				if len(synth.Actions) > 0 || synth.Title != "" || synth.Message != "" {
					if len(synth.Actions) == 0 {
						synth.Actions = []DialogAction{{Label: "OK"}}
					}
					e.showDialog(synth)
				}
			}
			if e.ActiveWebHTML == "" && e.ActiveWebURL == "" {
				if e.RootView != nil && e.RootView != dvn && self.GetField("_prevRoot").Ref == nil {
					self.SetField("_prevRoot", vm.RefVal(e.RootView.Obj))
				}
				e.RootView = dvn
			}
			v.Log("[ui] Dialog shown: %s (synth=%v)", self.Class.Descriptor, e.ActiveDialog != nil)
		}
		postDialogListener(self, "Show")
		if e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
		return vm.NullVal(), nil
	})
	dismissDialog := func(v *vm.VM, self *vm.Object) {
		if !self.GetField("_showing").Bool() && !self.GetField("_hidden").Bool() {
			return
		}
		self.SetField("_hidden", vm.BoolVal(false))
		self.SetField("_showing", vm.BoolVal(false))
		_, _ = v.CallVirtual(self, "onStop", "()V")
		if ds := e.ActiveDialog; ds != nil && ds.DialogObj == self {
			e.ActiveDialog = nil
		}
		cv := self.GetField("_contentView").Ref
		if cv == nil {
			if w := self.GetField("_window").Ref; w != nil {
				cv = w.GetField("_decor").Ref
			}
		}
		if cv != nil && e.RootView == e.getViewNode(cv) {
			if prev := self.GetField("_prevRoot").Ref; prev != nil {
				e.RootView = e.getViewNode(prev)
			} else if e.TopAct != nil {
				if acv := e.TopAct.GetField("_contentView").Ref; acv != nil {
					e.RootView = e.getViewNode(acv)
				} else {
					e.RootView = nil
				}
			} else {
				e.RootView = nil
			}
		}
		self.SetField("_prevRoot", vm.NullVal())
		postDialogListener(self, "Dismiss")
		if e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
	}
	v.RegisterNative("Landroid/app/Dialog;", "dismiss", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dismissDialog(v, self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "cancel", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_showing").Bool() || self.GetField("_hidden").Bool() {
			postDialogListener(self, "Cancel")
		}
		dismissDialog(v, self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "isShowing", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_showing"), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "setOwnerActivity", "(Landroid/app/Activity;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_owner", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "getOwnerActivity", "()Landroid/app/Activity;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if owner := self.GetField("_owner").Ref; owner != nil {
			return vm.RefVal(owner), nil
		}
		if e.TopAct != nil {
			return vm.RefVal(e.TopAct), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Dialog;", "hide", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if !self.GetField("_showing").Bool() {
			return vm.NullVal(), nil
		}
		self.SetField("_hidden", vm.BoolVal(true))
		if ds := e.ActiveDialog; ds != nil && ds.DialogObj == self {
			e.ActiveDialog = nil
		}
		self.SetField("_showing", vm.BoolVal(false))
		return vm.NullVal(), nil
	})

	// Window, WindowManager, Display, LayoutInflater
	v.RegisterHostClass("Landroid/app/ActionBar;", "Ljava/lang/Object;")
	for _, abm := range []string{"setTitle", "setSubtitle", "setDisplayHomeAsUpEnabled", "setDisplayShowHomeEnabled", "setDisplayShowTitleEnabled", "setDisplayUseLogoEnabled", "setHomeButtonEnabled", "setBackgroundDrawable", "setIcon", "setLogo", "setElevation", "show", "hide", "setHomeAsUpIndicator", "setCustomView", "setNavigationMode"} {
		v.RegisterNative("Landroid/app/ActionBar;", abm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative("Landroid/app/ActionBar;", "getTitle", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/app/ActionBar;", "getSubtitle", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/app/ActionBar;", "isShowing", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/app/Activity;", "getActionBar", "()Landroid/app/ActionBar;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ab := self.GetField("_actionBar").Ref; ab != nil {
			return vm.RefVal(ab), nil
		}
		ab := v.NewObject("Landroid/app/ActionBar;")
		self.SetField("_actionBar", vm.RefVal(ab))
		return vm.RefVal(ab), nil
	})
	v.RegisterHostClass("Landroid/view/Choreographer;", "Ljava/lang/Object;")
	choreoObj := v.NewObject("Landroid/view/Choreographer;")
	v.RegisterNative("Landroid/view/Choreographer;", "getInstance", "()Landroid/view/Choreographer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(choreoObj), nil
	})
	e.registerFrameCallbacks()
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
		win.SetField("_windowContent", vm.RefVal(content))
		return dv
	}
	v.RegisterNative("Landroid/view/Window;", "getDecorView", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(ensureDecor(self)), nil
	})
	v.RegisterNative("Landroid/view/Window;", "peekDecorView", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(ensureDecor(self)), nil
	})
	// startActivity may finish synchronously before the launcher's onPostCreate
	// installs its own decor. Only the foreground window can publish its tree.
	installContent := func(win *vm.Object, root *ViewNode) {
		ensureDecor(win)
		content := e.getViewNode(win.GetField("_windowContent").Ref)
		if root != content {
			for _, old := range content.Children {
				old.Parent = nil
			}
			root.Parent = content
			content.Children = []*ViewNode{root}
		}
		if win.GetField("_isDialog").Int() != 0 {
			if cb := win.GetField("_callback").Ref; cb != nil {
				cb.SetField("_contentView", vm.RefVal(root.Obj))
			}
			return
		}
		act := win.GetField("_act").Ref
		if act != nil {
			act.SetField("_contentView", vm.RefVal(root.Obj))
			if e.TopAct != nil && act != e.TopAct {
				return
			}
		}
		e.RootView = root
		e.NeedLayout = true
	}
	v.RegisterNative("Landroid/view/Window;", "setContentView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			installContent(self, e.getViewNode(args[0].Ref))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setContentView", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if root := e.inflateLayoutByID(uint32(args[0].Int())); root != nil {
			installContent(self, root)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "findViewById", "(I)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		id := uint32(args[0].Int())
		dv := ensureDecor(self)
		if found := findNodeByResID(e.getViewNode(dv), id); found != nil {
			return vm.RefVal(found.Obj), nil
		}
		if cb := self.GetField("_callback").Ref; cb != nil {
			if cv := cb.GetField("_contentView").Ref; cv != nil {
				if found := findNodeByResID(e.getViewNode(cv), id); found != nil {
					return vm.RefVal(found.Obj), nil
				}
			}
		}
		if self.GetField("_isDialog").Int() == 0 {
			if found := findNodeByResID(e.RootView, id); found != nil {
				return vm.RefVal(found.Obj), nil
			}
		} else if id != 0 && e.ResTable != nil {
			if ent, ok := e.ResTable.ByID[id]; ok {
				switch ent.Name {
				case "parentPanel", "topPanel", "contentPanel", "buttonPanel", "customPanel", "custom",
					"scrollView", "title_template", "textSpacerNoTitle", "textSpacerNoButtons", "titleDividerNoCustom", "alertTitle":
					clsDesc := "Landroid/widget/LinearLayout;"
					if ent.Name == "alertTitle" {
						clsDesc = "Landroid/widget/TextView;"
					} else if ent.Name == "scrollView" {
						clsDesc = "Landroid/widget/ScrollView;"
					}
					panel := v.NewObject(clsDesc)
					pn := e.getViewNode(panel)
					pn.ResID = id
					pn.ResName = ent.Name
					dn := e.getViewNode(dv)
					pn.Parent = dn
					dn.Children = append(dn.Children, pn)
					return vm.RefVal(panel), nil
				}
			}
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
	v.RegisterHostInterface("Landroid/view/Window$Callback;")
	v.RegisterHostInterface("Landroid/content/DialogInterface;")
	v.RegisterHostInterface("Landroid/view/KeyEvent$Callback;")
	v.RegisterHostClass("Landroid/app/Dialog;", "Ljava/lang/Object;", "Landroid/content/DialogInterface;", "Landroid/view/Window$Callback;", "Landroid/view/KeyEvent$Callback;")
	v.RegisterNative("Landroid/view/Window;", "getCallback", "()Landroid/view/Window$Callback;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_callback"), nil
	})
	v.RegisterNative("Landroid/view/Window;", "setCallback", "(Landroid/view/Window$Callback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_callback", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Window;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if act := self.GetField("_act").Ref; act != nil {
			return vm.RefVal(act), nil
		}
		if e.TopAct != nil {
			return vm.RefVal(e.TopAct), nil
		}
		if e.MainAct != nil {
			return vm.RefVal(e.MainAct), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/view/Window;", "requestFeature", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	for _, wm := range []string{"setDecorFitsSystemWindows", "setStatusBarColor", "setNavigationBarColor", "setNavigationBarDividerColor", "setStatusBarContrastEnforced", "setNavigationBarContrastEnforced", "setFlags", "addFlags", "clearFlags", "getEnterTransition", "setEnterTransition", "getExitTransition", "setExitTransition", "getReturnTransition", "setReturnTransition", "getReenterTransition", "setReenterTransition"} {
		v.RegisterNative("Landroid/view/Window;", wm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterHostClass("Landroid/view/WindowInsets$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/WindowInsets$Builder;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, bm := range []string{"setInsets", "setInsetsIgnoringVisibility", "setSystemWindowInsets", "setStableInsets", "setTappableElementInsets", "setSystemGestureInsets", "setMandatorySystemGestureInsets", "setDisplayCutout", "setRoundedCorner", "setVisible"} {
		v.RegisterNative("Landroid/view/WindowInsets$Builder;", bm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/view/WindowInsets$Builder;", "build", "()Landroid/view/WindowInsets;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/WindowInsets;")), nil
	})
	v.RegisterHostClass("Landroid/view/WindowInsets;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/view/WindowInsets;", "CONSUMED", "Landroid/view/WindowInsets;", vm.RefVal(v.NewObject("Landroid/view/WindowInsets;")))
	for _, wim := range []string{"consumeDisplayCutout", "consumeSystemWindowInsets", "consumeStableInsets", "inset", "replaceSystemWindowInsets"} {
		v.RegisterNative("Landroid/view/WindowInsets;", wim, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}
	v.RegisterNative("Landroid/view/Window;", "isActive", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/Window;", "getWindowManager", "()Landroid/view/WindowManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if wm := self.GetField("_wm").Ref; wm != nil {
			return vm.RefVal(wm), nil
		}
		act := self.GetField("_act").Ref
		if act == nil {
			act = e.TopAct
		}
		if act == nil {
			act = e.MainAct
		}
		var wm *vm.Object
		if act != nil {
			wm = act.GetField("_wm").Ref
		}
		if wm == nil {
			wm = v.NewObject("Landroid/view/WindowManager;")
			if act != nil {
				act.SetField("_wm", vm.RefVal(wm))
			}
		}
		if act != nil {
			wm.SetField("_act", vm.RefVal(act))
		}
		self.SetField("_wm", vm.RefVal(wm))
		return vm.RefVal(wm), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "setOnHierarchyChangeListener", "(Landroid/view/ViewGroup$OnHierarchyChangeListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "indexOfChild", "(Landroid/view/View;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			vn := e.getViewNode(self)
			for i, ch := range vn.Children {
				if ch != nil && ch.Obj == args[0].Ref {
					return vm.IntVal(int32(i)), nil
				}
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterHostClass("Landroid/text/method/MovementMethod;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/text/method/LinkMovementMethod;", "Landroid/text/method/MovementMethod;")
	linkMovement := v.NewObject("Landroid/text/method/LinkMovementMethod;")
	v.RegisterNative("Landroid/text/method/LinkMovementMethod;", "getInstance", "()Landroid/text/method/MovementMethod;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(linkMovement), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setMovementMethod", "(Landroid/text/method/MovementMethod;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/text/SpannableString;", "Ljava/lang/Object;", "Landroid/text/Spannable;", "Ljava/lang/CharSequence;")
	v.RegisterNative("Landroid/text/SpannableString;", "<init>", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			self.Data = v.GoString(args[0].Ref)
		} else {
			self.Data = ""
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "valueOf", "(Ljava/lang/CharSequence;)Landroid/text/SpannableString;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s := ""
		if len(args) > 0 && args[0].Ref != nil {
			s = v.GoString(args[0].Ref)
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/text/SpannableString;", s)), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.RefVal(v.NewString(s)), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		return vm.IntVal(int32(len([]rune(s)))), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "charAt", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		rs := []rune(s)
		i := int(args[0].Int())
		if i >= 0 && i < len(rs) {
			return vm.IntVal(int32(rs[i])), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "subSequence", "(II)Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		s, _ := self.Data.(string)
		rs := []rune(s)
		a, b := int(args[0].Int()), int(args[1].Int())
		if a < 0 {
			a = 0
		}
		if b > len(rs) {
			b = len(rs)
		}
		if a > b {
			a = b
		}
		return vm.RefVal(v.NewString(string(rs[a:b]))), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "setSpan", "(Ljava/lang/Object;III)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/text/SpannableString;", "removeSpan", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	e.registerTextSpansAndAnimations()
	v.RegisterHostClass("Landroid/database/Observable;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/database/Observable;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		al := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(al, "<init>", "()V")
		self.SetField("mObservers", vm.RefVal(al))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/Observable;", "registerObserver", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		al := self.GetField("mObservers").Ref
		if al == nil {
			al = v.NewObject("Ljava/util/ArrayList;")
			_, _ = v.CallVirtual(al, "<init>", "()V")
			self.SetField("mObservers", vm.RefVal(al))
		}
		if len(args) > 0 && args[0].Ref != nil {
			_, _ = v.CallVirtual(al, "add", "(Ljava/lang/Object;)Z", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/Observable;", "unregisterObserver", "(Ljava/lang/Object;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if al := self.GetField("mObservers").Ref; al != nil && len(args) > 0 && args[0].Ref != nil {
			_, _ = v.CallVirtual(al, "remove", "(Ljava/lang/Object;)Z", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/database/Observable;", "unregisterAll", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if al := self.GetField("mObservers").Ref; al != nil {
			_, _ = v.CallVirtual(al, "clear", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/database/DataSetObservable;", "Landroid/database/Observable;")
	for _, method := range []string{"notifyChanged", "notifyInvalidated"} {
		v.RegisterNative("Landroid/database/DataSetObservable;", method, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			al := self.GetField("mObservers").Ref
			if al == nil {
				return vm.NullVal(), nil
			}
			if jl, ok := al.Data.(*javaList); ok && jl != nil {
				jl.mu.RLock()
				observers := slices.Clone(jl.items)
				jl.mu.RUnlock()
				callback := "onChanged"
				if method == "notifyInvalidated" {
					callback = "onInvalidated"
				}
				for _, observer := range slices.Backward(observers) {
					if observer != nil {
						if _, ex := v.CallVirtual(observer, callback, "()V"); ex != nil {
							return vm.NullVal(), ex
						}
					}
				}
			}
			return vm.NullVal(), nil
		})
	}
	var nextGenViewID int32 = 100000
	v.RegisterNative("Landroid/view/View;", "generateViewId", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		nextGenViewID++
		return vm.IntVal(nextGenViewID), nil
	})
	v.RegisterNative("Landroid/view/View;", "removeCallbacks", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.animationTasks = slices.DeleteFunc(e.animationTasks, func(t animationTask) bool { return t.owner == self && t.run == args[0].Ref })
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setOnEditorActionListener", "(Landroid/widget/TextView$OnEditorActionListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_editorActionListener", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setCustomInsertionActionModeCallback", "(Landroid/view/ActionMode$Callback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setCustomSelectionActionModeCallback", "(Landroid/view/ActionMode$Callback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/ImageView;", "setImageTintList", "(Landroid/content/res/ColorStateList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	e.registerScrollers()
	v.RegisterHostClass("Landroid/view/WindowManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/Display;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/WindowManager;", "getDefaultDisplay", "()Landroid/view/Display;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/Display;")), nil
	})
	v.RegisterHostClass("Landroid/view/WindowMetrics;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/WindowMetrics;", "getBounds", "()Landroid/graphics/Rect;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := v.NewObject("Landroid/graphics/Rect;")
		r.SetField("right", vm.IntVal(1080))
		r.SetField("bottom", vm.IntVal(2400))
		return vm.RefVal(r), nil
	})
	v.RegisterNative("Landroid/view/WindowManager;", "getCurrentWindowMetrics", "()Landroid/view/WindowMetrics;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/view/WindowMetrics;")), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getMetrics", "(Landroid/util/DisplayMetrics;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if dm := args[0].Ref; dm != nil {
			dm.SetField("widthPixels", vm.IntVal(1080))
			dm.SetField("heightPixels", vm.IntVal(2400))
			dm.SetField("density", vm.FloatVal(2.75))
			dm.SetField("scaledDensity", vm.FloatVal(2.75))
			dm.SetField("densityDpi", vm.IntVal(440))
			dm.SetField("xdpi", vm.FloatVal(440))
			dm.SetField("ydpi", vm.FloatVal(440))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getRealMetrics", "(Landroid/util/DisplayMetrics;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if dm := args[0].Ref; dm != nil {
			dm.SetField("widthPixels", vm.IntVal(1080))
			dm.SetField("heightPixels", vm.IntVal(2400))
			dm.SetField("density", vm.FloatVal(2.75))
			dm.SetField("scaledDensity", vm.FloatVal(2.75))
			dm.SetField("densityDpi", vm.IntVal(440))
			dm.SetField("xdpi", vm.FloatVal(440))
			dm.SetField("ydpi", vm.FloatVal(440))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1080), nil })
	v.RegisterNative("Landroid/view/Display;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(2400), nil })
	v.RegisterNative("Landroid/view/Display;", "getRealSize", "(Landroid/graphics/Point;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			args[0].Ref.SetField("x", vm.IntVal(1080))
			args[0].Ref.SetField("y", vm.IntVal(2400))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getSize", "(Landroid/graphics/Point;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			args[0].Ref.SetField("x", vm.IntVal(1080))
			args[0].Ref.SetField("y", vm.IntVal(2400))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/Display;", "getRotation", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Landroid/view/Display;", "getDisplayId", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })

	v.RegisterHostClass("Landroid/view/LayoutInflater;", "Ljava/lang/Object;")
	e.registerInflaterFactory()
	v.RegisterNative("Landroid/view/LayoutInflater;", "from", "(Landroid/content/Context;)Landroid/view/LayoutInflater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.inflater(args[0].Ref)), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "cloneInContext", "(Landroid/content/Context;)Landroid/view/LayoutInflater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		li := v.NewObject("Landroid/view/LayoutInflater;")
		li.SetField("mFactory2", self.GetField("mFactory2"))
		li.SetField("mFactory", self.GetField("mFactory"))
		li.SetField("mPrivateFactory", self.GetField("mPrivateFactory"))
		if len(args) > 0 {
			li.SetField("mContext", args[0])
		}
		return vm.RefVal(li), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := self.GetField("mContext").Ref; c != nil {
			return vm.RefVal(c), nil
		}
		if e.TopAct != nil {
			return vm.RefVal(e.TopAct), nil
		}
		return vm.RefVal(e.AppObj), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "getFactory", "()Landroid/view/LayoutInflater$Factory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("mFactory"), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "getFactory2", "()Landroid/view/LayoutInflater$Factory2;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("mFactory2"), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "setFactory", "(Landroid/view/LayoutInflater$Factory;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("mFactory", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "setFactory2", "(Landroid/view/LayoutInflater$Factory2;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("mFactory2", args[0])
			self.SetField("mFactory", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/widget/ExpandableListView;", "Landroid/widget/ListView;")
	const packedPositionNull = 0x00000000ffffffff
	v.RegisterNative("Landroid/widget/ExpandableListView;", "getPackedPositionForGroup", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(int64(args[0].Int()&0x7fffffff) << 32), nil
	})
	v.RegisterNative("Landroid/widget/ExpandableListView;", "getPackedPositionForChild", "(II)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal((-1 << 63) | (int64(args[0].Int()) << 32) | int64(uint32(args[1].Int()))), nil
	})
	v.RegisterNative("Landroid/widget/ExpandableListView;", "getPackedPositionChild", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := uint64(args[0].Long())
		if (p & 0x8000000000000000) == 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(p & 0xFFFFFFFF)), nil
	})
	v.RegisterNative("Landroid/widget/ExpandableListView;", "getPackedPositionGroup", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := uint64(args[0].Long())
		if p == packedPositionNull {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32((p & 0x7FFFFFFF00000000) >> 32)), nil
	})
	v.RegisterNative("Landroid/widget/ExpandableListView;", "getPackedPositionType", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := uint64(args[0].Long())
		if p == packedPositionNull {
			return vm.IntVal(2), nil // PACKED_POSITION_TYPE_NULL
		}
		if (p & 0x8000000000000000) != 0 {
			return vm.IntVal(1), nil // PACKED_POSITION_TYPE_CHILD
		}
		return vm.IntVal(0), nil // PACKED_POSITION_TYPE_GROUP
	})

	v.RegisterNative("Landroid/widget/ImageView;", "setImageDrawable", "(Landroid/graphics/drawable/Drawable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_drawable", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTextAppearance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, prop := range []string{"Rotation", "RotationX", "RotationY", "PivotX", "PivotY", "TranslationX", "TranslationY", "TranslationZ"} {
		field := "m" + prop
		v.RegisterNative("Landroid/view/View;", "set"+prop, "(F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField(field, args[0])
			return vm.NullVal(), nil
		})
		v.RegisterNative("Landroid/view/View;", "get"+prop, "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField(field), nil
		})
	}
	for _, prop := range []string{"ScaleX", "ScaleY"} {
		field := "m" + prop
		v.RegisterNative("Landroid/view/View;", "set"+prop, "(F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField(field, args[0])
			return vm.NullVal(), nil
		})
		v.RegisterNative("Landroid/view/View;", "get"+prop, "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			val := self.GetField(field)
			if val.Int() == 0 {
				return vm.FloatVal(1.0), nil
			}
			return val, nil
		})
	}
	v.RegisterHostClass("Landroid/view/ViewGroup$MarginLayoutParams;", "Landroid/view/ViewGroup$LayoutParams;")
	v.RegisterNative("Landroid/view/ViewGroup$MarginLayoutParams;", "setMargins", "(IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("leftMargin", args[0])
		self.SetField("topMargin", args[1])
		self.SetField("rightMargin", args[2])
		self.SetField("bottomMargin", args[3])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "getLayoutInflater", "()Landroid/view/LayoutInflater;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.inflater(self)), nil
	})
	// CountDownTimer
	type cdtState struct {
		totalMs    int64
		intervalMs int64
		cancelled  bool
	}
	v.RegisterHostClass("Landroid/os/CountDownTimer;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/os/CountDownTimer;", "<init>", "(JJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &cdtState{totalMs: args[0].Long(), intervalMs: args[1].Long()}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/os/CountDownTimer;", "start", "()Landroid/os/CountDownTimer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*cdtState)
		if st == nil {
			st = &cdtState{totalMs: 100, intervalMs: 100}
			self.Data = st
		}
		st.cancelled = false
		delay := st.totalMs
		if delay < 0 {
			delay = 0
		}
		v.PostMain(delay, func() {
			if st.cancelled {
				return
			}
			_, _ = v.CallVirtual(self, "onFinish", "()V")
		})
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/os/CountDownTimer;", "cancel", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*cdtState); ok && st != nil {
			st.cancelled = true
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/util/AttributeSet;", "Ljava/lang/Object;")
	attrOrdered := func(self *vm.Object) []dex.XMLAttr {
		attrs := currentAttributes(self)
		if len(attrs) == 0 {
			return nil
		}
		out := make([]dex.XMLAttr, 0, len(attrs))
		for _, a := range attrs {
			out = append(out, a)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].ResID != out[j].ResID {
				return out[i].ResID < out[j].ResID
			}
			return out[i].Name < out[j].Name
		})
		return out
	}
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		return vm.IntVal(int32(len(attrs))), nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeName", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := attrOrdered(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) {
			return vm.RefVal(v.NewString(list[idx].Name)), nil
		}
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeNameResource", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := attrOrdered(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) {
			return vm.IntVal(int32(list[idx].ResID)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeValue", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		list := attrOrdered(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(list) {
			if list[idx].RawValue != "" {
				return vm.RefVal(v.NewString(list[idx].RawValue)), nil
			}
			return vm.RefVal(v.NewString(fmt.Sprintf("%d", list[idx].Data))), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeValue", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		name := v.GoString(args[1].Ref)
		if a, ok := attrs[name]; ok {
			if a.RawValue != "" {
				return vm.RefVal(v.NewString(a.RawValue)), nil
			}
			if a.DataType == 0x01 && e.ResTable != nil {
				if ent, ok2 := e.displayResource(a.Data); ok2 && ent.StrVal != "" {
					return vm.RefVal(v.NewString(ent.StrVal)), nil
				}
			}
			return vm.RefVal(v.NewString(fmt.Sprintf("%d", a.Data))), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeResourceValue", "(Ljava/lang/String;Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs[v.GoString(args[1].Ref)]; ok && a.Data != 0 {
			return vm.IntVal(int32(a.Data)), nil
		}
		return args[2], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeIntValue", "(Ljava/lang/String;Ljava/lang/String;I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs[v.GoString(args[1].Ref)]; ok {
			return vm.IntVal(int32(a.Data)), nil
		}
		return args[2], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeBooleanValue", "(Ljava/lang/String;Ljava/lang/String;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs[v.GoString(args[1].Ref)]; ok {
			return vm.BoolVal(a.Data != 0), nil
		}
		return args[2], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getAttributeFloatValue", "(Ljava/lang/String;Ljava/lang/String;F)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs[v.GoString(args[1].Ref)]; ok {
			return vm.FloatVal(float32(a.Data)), nil
		}
		return args[2], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getIdAttributeResourceValue", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs["id"]; ok && a.Data != 0 {
			return vm.IntVal(int32(a.Data)), nil
		}
		return args[0], nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getStyleAttribute", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs["style"]; ok && a.Data != 0 {
			return vm.IntVal(int32(a.Data)), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/util/AttributeSet;", "getClassAttribute", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		attrs := currentAttributes(self)
		if a, ok := attrs["class"]; ok && a.RawValue != "" {
			return vm.RefVal(v.NewString(a.RawValue)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "inflate", "(Landroid/content/Context;ILandroid/view/ViewGroup;)Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 3 {
			if node := e.inflateWith(uint32(args[1].Int()), e.inflater(args[0].Ref), args[2].Ref); node != nil {
				if len(args) >= 3 && args[2].Ref != nil {
					p := e.getViewNode(args[2].Ref)
					if node.Tag == "merge" {
						for _, ch := range node.Children {
							ch.Parent = nil
							e.attachChildView(p, ch)
						}
					} else {
						e.attachChildView(p, node)
					}
					return vm.RefVal(args[2].Ref), nil
				}
				return vm.RefVal(node.Obj), nil
			}
		}
		return vm.RefVal(v.NewObject("Landroid/widget/FrameLayout;")), nil
	})
	v.RegisterNative("Landroid/view/LayoutInflater;", "inflate", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) >= 2 {
			if node := e.inflateWith(uint32(args[0].Int()), self, args[1].Ref); node != nil {
				if len(args) >= 2 && args[1].Ref != nil {
					attach := len(args) < 3 || args[2].Bool()
					if attach {
						p := e.getViewNode(args[1].Ref)
						if node.Tag == "merge" {
							for _, ch := range node.Children {
								ch.Parent = nil
								e.attachChildView(p, ch)
							}
						} else {
							e.attachChildView(p, node)
						}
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
	v.RegisterHostClass("Landroid/widget/ViewAnimator;", "Landroid/widget/FrameLayout;")
	v.RegisterHostClass("Landroid/widget/ViewFlipper;", "Landroid/widget/ViewAnimator;")
	v.RegisterHostClass("Landroid/widget/RadioGroup;", "Landroid/widget/LinearLayout;")
	v.RegisterHostClass("Landroid/widget/ListView;", "Landroid/widget/AbsListView;")
	v.RegisterHostClass("Landroid/widget/GridView;", "Landroid/widget/AbsListView;")
	v.RegisterHostClass("Landroid/widget/AdapterView;", "Landroid/view/ViewGroup;")
	v.RegisterHostClass("Landroid/widget/Space;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/FrameLayout$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;")
	v.RegisterHostClass("Landroid/widget/RelativeLayout;", "Landroid/view/ViewGroup;")
	v.RegisterHostClass("Landroid/widget/RelativeLayout$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;")
	v.RegisterHostClass("Landroid/widget/ScrollView;", "Landroid/widget/FrameLayout;")
	v.RegisterHostClass("Landroid/widget/HorizontalScrollView;", "Landroid/widget/FrameLayout;")
	v.RegisterHostClass("Landroid/widget/TextView;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/TextView$BufferType;", "Ljava/lang/Enum;")
	v.RegisterHostClass("Landroid/widget/EditText;", "Landroid/widget/TextView;")
	v.RegisterHostClass("Landroid/widget/Button;", "Landroid/widget/TextView;")
	v.RegisterHostClass("Landroid/widget/CompoundButton;", "Landroid/widget/Button;")
	v.RegisterHostClass("Landroid/widget/Switch;", "Landroid/widget/CompoundButton;")
	v.RegisterHostClass("Landroid/widget/CheckBox;", "Landroid/widget/CompoundButton;")
	v.RegisterHostClass("Landroid/widget/RadioButton;", "Landroid/widget/CompoundButton;")
	v.RegisterHostClass("Landroid/widget/ToggleButton;", "Landroid/widget/CompoundButton;")
	v.RegisterHostClass("Landroid/widget/ImageView;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/widget/ImageButton;", "Landroid/widget/ImageView;")
	v.RegisterHostClass("Landroid/view/ViewStub;", "Landroid/view/View;")
	v.RegisterNative("Landroid/widget/ImageView;", "setImageResource", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_drawable", vm.RefVal(e.resourceDrawable(uint32(args[0].Int()))))
		vn := e.getViewNode(self)
		if e.ResTable != nil {
			if ent, ok := e.displayResource(uint32(args[0].Int())); ok {
				if uri := e.resolveDrawableDataURI(ent.Name); uri != "" {
					vn.SrcImage = uri
					if e.OnUIUpdate != nil && e.RootView != nil {
						e.OnUIUpdate()
					}
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "setLayoutResource", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).LayoutResID = uint32(args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterHostInterface("Landroid/view/ViewStub$OnInflateListener;")
	v.RegisterNative("Landroid/view/ViewStub;", "setInflatedId", "(I)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).InflatedID = uint32(args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "getInflatedId", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		id := e.getViewNode(self).InflatedID
		if id == 0 {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(id)), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "getLayoutResource", "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(e.getViewNode(self).LayoutResID)), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "setLayoutInflater", "(Landroid/view/LayoutInflater;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_inflater", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "setOnInflateListener", "(Landroid/view/ViewStub$OnInflateListener;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_inflateListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "setVisibility", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		vis := args[0].Int()
		if inf := self.GetField("_inflatedView").Ref; inf != nil {
			return v.CallVirtual(inf, "setVisibility", "(I)V", args[0])
		}
		vn := e.getViewNode(self)
		vn.Visibility = vis
		if vis == 0 || vis == 4 {
			_, exc := v.CallVirtual(self, "inflate", "()Landroid/view/View;")
			return vm.NullVal(), exc
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewStub;", "inflate", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if inf := self.GetField("_inflatedView").Ref; inf != nil {
			return vm.RefVal(inf), nil
		}
		vn := e.getViewNode(self)
		if vn.LayoutResID == 0 {
			return vm.NullVal(), nil
		}
		parent := vn.Parent
		var parentObj *vm.Object
		if parent != nil {
			parentObj = parent.Obj
		}
		li := self.GetField("_inflater").Ref
		if li == nil {
			li = e.inflater(self.GetField("mContext").Ref)
		}
		ivn := e.inflateWith(vn.LayoutResID, li, parentObj)
		if ivn == nil {
			return vm.NullVal(), nil
		}
		// Record _inflatedView before mutating parent so reentrant setVisibility/inflate cannot double-inflate.
		self.SetField("_inflatedView", vm.RefVal(ivn.Obj))
		if vn.InflatedID != 0 && vn.InflatedID != 0xffffffff {
			ivn.ResID = vn.InflatedID
			ivn.explicitID = true
			if e.ResTable != nil {
				if ent, ok := e.displayResource(vn.InflatedID); ok && ent.Name != "" {
					ivn.ResName = ent.Name
				}
			}
		}
		stubLP := self.GetField("_lp").Ref
		if stubLP != nil {
			ivn.Obj.SetField("_lp", vm.RefVal(stubLP))
			e.resolveLayoutParams(ivn)
		}
		if parent != nil {
			idx := -1
			for i, ch := range parent.Children {
				if ch == vn {
					idx = i
					break
				}
			}
			if parentObj != nil {
				_, _ = v.CallVirtual(parentObj, "removeView", "(Landroid/view/View;)V", vm.RefVal(self))
				if stubLP != nil {
					_, _ = v.CallVirtual(parentObj, "addView", "(Landroid/view/View;ILandroid/view/ViewGroup$LayoutParams;)V", vm.RefVal(ivn.Obj), vm.IntVal(int32(idx)), vm.RefVal(stubLP))
				} else {
					_, _ = v.CallVirtual(parentObj, "addView", "(Landroid/view/View;I)V", vm.RefVal(ivn.Obj), vm.IntVal(int32(idx)))
				}
			}
			ivn.Parent = parent
			present := false
			for _, ch := range parent.Children {
				if ch == ivn {
					present = true
					break
				}
			}
			if !present {
				if idx >= 0 && idx <= len(parent.Children) {
					parent.Children = append(parent.Children, nil)
					copy(parent.Children[idx+1:], parent.Children[idx:])
					parent.Children[idx] = ivn
				} else {
					parent.Children = append(parent.Children, ivn)
				}
			}
		}
		e.NeedLayout = true
		if l := self.GetField("_inflateListener").Ref; l != nil {
			_, _ = v.CallVirtual(l, "onInflate", "(Landroid/view/ViewStub;Landroid/view/View;)V", vm.RefVal(self), vm.RefVal(ivn.Obj))
		}
		if e.OnUIUpdate != nil && e.RootView != nil {
			e.OnUIUpdate()
		}
		return vm.RefVal(ivn.Obj), nil
	})
	v.RegisterHostClass("Landroid/widget/Spinner;", "Landroid/view/ViewGroup;")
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
		node := e.getViewNode(self)
		if len(args) > 0 && args[0].Ref != nil {
			self.SetField("_viewContext", args[0])
		}
		if len(args) > 1 {
			attrs := currentAttributes(args[1].Ref)
			if id := attrs["id"].Data; id != 0 {
				// DEX View subclasses can inspect the ID immediately after super().
				node.ResID = id
			}
		}
		return vm.NullVal(), nil
	})
	e.registerViewInput()
	v.RegisterNative("Landroid/view/View;", "setContentDescription", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_contentDesc", args[0])
		vn := e.getViewNode(self)
		if vn.Text == "" && args[0].Ref != nil {
			vn.Text = v.GoString(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getContentDescription", "()Ljava/lang/CharSequence;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_contentDesc"), nil
	})
	v.RegisterNative("Landroid/widget/CompoundButton;", "setChecked", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_checked", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/CompoundButton;", "isChecked", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_checked"), nil
	})
	v.RegisterNative("Landroid/widget/CompoundButton;", "setOnCheckedChangeListener", "(Landroid/widget/CompoundButton$OnCheckedChangeListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_checkListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setVisibility", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		if n.Visibility != args[0].Int() {
			n.Visibility = args[0].Int()
			e.requestViewLayout(n)
		}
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
	v.RegisterNative("Landroid/view/View;", "isPressed", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/view/View;", "setBackgroundColor", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.setViewBackground(self, e.colorDrawable(args[0].Int()))
		vn := e.getViewNode(self)
		vn.BgColor, vn.BgImage, vn.BgResName = dex.DecodeColor(uint32(args[0].Int())), "", ""
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setBackgroundResource", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.setViewBackground(self, e.resourceDrawable(uint32(args[0].Int())))
		vn := e.getViewNode(self)
		vn.BgColor, vn.BgImage, vn.BgResName = "", "", ""
		if e.ResTable != nil {
			if ent, ok := e.displayResource(uint32(args[0].Int())); ok {
				vn.BgResName = ent.Name
				if ent.TypeName == "color" {
					if color, ok := e.resourceColor(ent.ID); ok {
						vn.BgColor = dex.DecodeColor(color)
					}
				} else if uri := e.resolveDrawableDataURI(ent.Name); uri != "" {
					vn.BgImage = uri
				}
			}
		}
		return vm.NullVal(), nil
	})
	viewContext := func(self *vm.Object) *vm.Object {
		if ctx := self.GetField("_viewContext").Ref; ctx != nil {
			return ctx
		}
		if e.TopAct != nil {
			return e.TopAct
		}
		if e.MainAct != nil {
			return e.MainAct
		}
		return e.AppObj
	}
	v.RegisterNative("Landroid/view/View;", "getContext", "()Landroid/content/Context;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(viewContext(self)), nil
	})
	v.RegisterNative("Landroid/view/View;", "getResources", "()Landroid/content/res/Resources;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ctx := viewContext(self); ctx != nil {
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
				if p.Obj != nil && p.Obj.Class != nil && p.Obj.Class.Descriptor != "" {
					cand := strings.TrimSuffix(p.Obj.Class.Descriptor, ";") + "$LayoutParams;"
					if v.IsAssignableFrom(v.ResolveClass(cand), v.ResolveClass("Landroid/view/ViewGroup$LayoutParams;")) {
						lpCls = cand
					}
				}
				if lpCls == "Landroid/widget/FrameLayout$LayoutParams;" {
					switch {
					case strings.Contains(p.Tag, "ConstraintLayout"):
						lpCls = "Landroidx/constraintlayout/widget/ConstraintLayout$LayoutParams;"
					case strings.Contains(p.Tag, "CoordinatorLayout"):
						lpCls = "Landroidx/coordinatorlayout/widget/CoordinatorLayout$LayoutParams;"
					case p.Tag == "LinearLayout":
						lpCls = "Landroid/widget/LinearLayout$LayoutParams;"
					case p.Tag == "RelativeLayout":
						lpCls = "Landroid/widget/RelativeLayout$LayoutParams;"
					}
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
		n := e.getViewNode(self)
		e.resolveLayoutParams(n)
		e.requestViewLayout(n)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setId", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		n.explicitID = true
		n.ResID = uint32(args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getId", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		id := n.ResID
		if id == 0 && !n.explicitID {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(int32(id)), nil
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
	v.RegisterNative("Landroid/view/View;", "setScrollContainer", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/widget/TextView;", "getTransformationMethod", "()Landroid/text/method/TransformationMethod;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_transformMethod"), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTransformationMethod", "(Landroid/text/method/TransformationMethod;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_transformMethod", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getFilters", "()[Landroid/text/InputFilter;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f := self.GetField("_filters").Ref; f != nil {
			return vm.RefVal(f), nil
		}
		return vm.RefVal(v.NewArray("[Landroid/text/InputFilter;", 0)), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setFilters", "([Landroid/text/InputFilter;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_filters", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "addTextChangedListener", "(Landroid/text/TextWatcher;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			vn := e.getViewNode(self)
			for _, w := range vn.TextWatchers {
				if w == args[0].Ref {
					return vm.NullVal(), nil
				}
			}
			vn.TextWatchers = append(vn.TextWatchers, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "removeTextChangedListener", "(Landroid/text/TextWatcher;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			vn := e.getViewNode(self)
			out := vn.TextWatchers[:0]
			for _, w := range vn.TextWatchers {
				if w != args[0].Ref {
					out = append(out, w)
				}
			}
			vn.TextWatchers = out
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setEditableFactory", "(Landroid/text/Editable$Factory;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getKeyListener", "()Landroid/text/method/KeyListener;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getInputType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_inputType").Int()), nil
	})
	v.RegisterHostClass("Landroid/text/Editable$Factory;", "Ljava/lang/Object;")
	defaultEditableFactory := v.NewObject("Landroid/text/Editable$Factory;")
	v.RegisterNative("Landroid/text/Editable$Factory;", "getInstance", "()Landroid/text/Editable$Factory;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(defaultEditableFactory), nil
	})
	v.RegisterNative("Landroid/text/Editable$Factory;", "newEditable", "(Ljava/lang/CharSequence;)Landroid/text/Editable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := v.NewObject("Landroid/text/SpannableStringBuilder;")
		if len(args) > 0 && args[0].Ref != nil {
			o.Data = v.GoString(args[0].Ref)
		}
		return vm.RefVal(o), nil
	})
	v.RegisterHostClass("Landroid/content/res/ColorStateList;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/content/res/ColorStateList;", "valueOf", "(I)Landroid/content/res/ColorStateList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := v.NewObject("Landroid/content/res/ColorStateList;")
		o.SetField("_color", args[0])
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Landroid/content/res/ColorStateList;", "getDefaultColor", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_color").Int()), nil
	})
	v.RegisterNative("Landroid/content/res/ColorStateList;", "getColorForState", "([II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if c := self.GetField("_color").Int(); c != 0 {
			return vm.IntVal(c), nil
		}
		if len(args) >= 2 {
			return args[1], nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setImeOptions", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/View;", "setClipToOutline", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/View;", "setElevation", "(F)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	windowTokenObj := v.NewObjectWithData("Landroid/os/BinderProxy;", "window-token")
	v.RegisterNative("Landroid/view/View;", "getWindowToken", "()Landroid/os/IBinder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(windowTokenObj), nil
	})
	v.RegisterNative("Landroid/view/View;", "getApplicationWindowToken", "()Landroid/os/IBinder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(windowTokenObj), nil
	})
	v.RegisterNative("Landroid/view/View;", "getScrollX", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_scrollX"), nil
	})
	v.RegisterNative("Landroid/view/View;", "getScrollY", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_scrollY"), nil
	})
	v.RegisterNative("Landroid/view/View;", "setClickable", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		n.Clickable = args[0].Bool()
		n.clickDisabled = !n.Clickable
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "isClickable", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).handlesClick()), nil
	})
	for _, name := range []string{"setBackground", "setBackgroundDrawable"} {
		v.RegisterNative("Landroid/view/View;", name, "(Landroid/graphics/drawable/Drawable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			vn := e.getViewNode(self)
			vn.BgColor, vn.BgImage, vn.BgResName = "", "", ""
			e.setViewBackground(self, args[0].Ref)
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/View;", "getBackground", "()Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_background"), nil
	})
	v.RegisterNative("Landroid/view/View;", "setSaveFromParentEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/View;", "getImportantForAccessibility", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_impA11y").Int()), nil
	})
	v.RegisterNative("Landroid/view/View;", "setImportantForAccessibility", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_impA11y", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getImportantForAutofill", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_impAutofill").Int()), nil
	})
	v.RegisterNative("Landroid/view/View;", "setImportantForAutofill", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_impAutofill", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setAccessibilityDelegate", "(Landroid/view/View$AccessibilityDelegate;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_a11yDelegate", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getOverScrollMode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_overScrollMode").Int()), nil
	})
	v.RegisterNative("Landroid/view/View;", "setOverScrollMode", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_overScrollMode", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getSystemUiVisibility", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_sysUiVis").Int()), nil
	})
	v.RegisterNative("Landroid/view/View;", "setSystemUiVisibility", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_sysUiVis", args[0])
		return vm.NullVal(), nil
	})
	for name, sig := range map[string]string{"postOnAnimation": "(Ljava/lang/Runnable;)V", "postOnAnimationDelayed": "(Ljava/lang/Runnable;J)V"} {
		v.RegisterNative("Landroid/view/View;", name, sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if r := args[0].Ref; r != nil {
				var due time.Time
				if len(args) > 1 {
					due = time.Now().Add(time.Duration(args[1].Long()) * time.Millisecond)
				}
				e.animationTasks = append(e.animationTasks, animationTask{due, self, r})
			}
			return vm.NullVal(), nil
		})
	}
	for i, m := range []string{"getPaddingLeft", "getPaddingTop", "getPaddingRight", "getPaddingBottom", "getPaddingStart", "getPaddingEnd"} {
		key := paddingKeys[[6]int{0, 1, 2, 3, 0, 2}[i]]
		v.RegisterNative("Landroid/view/View;", m, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if i >= 4 && e.getViewNode(self).layoutDirection() == 1 {
				return self.GetField(paddingKeys[2*(5-i)]), nil
			}
			return vm.IntVal(self.GetField(key).Int()), nil
		})
	}
	for _, m := range []string{"setPadding", "setPaddingRelative"} {
		v.RegisterNative("Landroid/view/View;", m, "(IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			n := e.getViewNode(self)
			n.relativePadding = m == "setPaddingRelative"
			rtl := n.relativePadding && n.layoutDirection() == 1
			if n.relativePadding {
				self.SetField("_padStart", args[0])
				self.SetField("_padEnd", args[2])
				self.SetField("_padHasStart", vm.BoolVal(true))
				self.SetField("_padHasEnd", vm.BoolVal(true))
			}
			changed := false
			for i, key := range paddingKeys {
				j := i
				if rtl && (i == 0 || i == 2) {
					j = 2 - i
				}
				if self.GetField(key).Int() != args[j].Int() {
					self.SetField(key, args[j])
					changed = true
				}
			}
			if changed {
				e.requestViewLayout(n)
			}
			return vm.NullVal(), nil
		})
	}
	for _, m := range []string{"requestLayout", "invalidate", "setAlpha", "addOnAttachStateChangeListener", "removeOnAttachStateChangeListener", "getLocationOnScreen", "getLocationInWindow", "setWillNotDraw", "setOnApplyWindowInsetsListener", "requestApplyInsets", "setForeground"} {
		v.RegisterNative("Landroid/view/View;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if m == "requestLayout" {
				e.NeedLayout = true
			}
			return vm.NullVal(), nil
		})
	}

	for _, prop := range []string{"IndeterminateDrawable", "ProgressDrawable"} {
		v.RegisterNative("Landroid/widget/ProgressBar;", "set"+prop, "(Landroid/graphics/drawable/Drawable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("_"+prop, args[0])
			return vm.NullVal(), nil
		})
		v.RegisterNative("Landroid/widget/ProgressBar;", "get"+prop, "()Landroid/graphics/drawable/Drawable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("_" + prop), nil
		})
	}
	// ViewGroup
	v.RegisterNative("Landroid/view/ViewGroup;", "addView", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		e.trackFlutterView(self)
		e.trackFlutterView(args[0].Ref)
		p := e.getViewNode(self)
		ch := e.getViewNode(args[0].Ref)
		ch.Parent = p
		for _, existing := range p.Children {
			if existing == ch {
				return vm.NullVal(), nil
			}
		}
		idx := -1
		if len(args) >= 2 && args[1].Ref == nil {
			idx = int(args[1].Int())
		}
		if idx >= 0 && idx < len(p.Children) {
			p.Children = append(p.Children, nil)
			copy(p.Children[idx+1:], p.Children[idx:])
			p.Children[idx] = ch
		} else {
			p.Children = append(p.Children, ch)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "removeView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			removeChildNode(e, self, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "removeViewAt", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.getViewNode(self)
		i := int(args[0].Int())
		if i >= 0 && i < len(p.Children) {
			removeChildNode(e, self, p.Children[i].Obj)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "removeAllViews", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.getViewNode(self)
		children := p.Children
		p.Children = nil
		for _, ch := range children {
			ch.Parent = nil
			e.setViewWindow(ch, false)
			e.childChanged(p, ch, false)
		}
		e.NeedLayout = true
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
	v.RegisterNative("Landroid/view/ViewGroup;", "setDescendantFocusability", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_descFocus", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getDescendantFocusability", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("_descFocus").Int()), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "setChildrenDrawingOrderEnabled", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_childDrawOrder", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "isChildrenDrawingOrderEnabled", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_childDrawOrder").Bool()), nil
	})
	for _, m := range []string{"setClipChildren", "setMotionEventSplittingEnabled"} {
		v.RegisterNative("Landroid/view/ViewGroup;", m, "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/widget/LinearLayout;", "setOrientation", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		orient := "horizontal"
		if args[0].Int() == 1 {
			orient = "vertical"
		}
		if n.Orientation != orient {
			n.Orientation = orient
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})

	for _, lpCls := range []string{"Landroid/view/ViewGroup$LayoutParams;", "Landroid/view/ViewGroup$MarginLayoutParams;", "Landroid/widget/LinearLayout$LayoutParams;", "Landroid/widget/FrameLayout$LayoutParams;", "Landroid/widget/RelativeLayout$LayoutParams;", "Landroid/widget/AbsListView$LayoutParams;"} {
		v.RegisterNative(lpCls, "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if len(args) == 1 && args[0].Ref != nil {
				src := args[0].Ref
				self.SetField("width", src.GetField("width"))
				self.SetField("height", src.GetField("height"))
				for _, mk := range marginKeys {
					self.SetField(mk, src.GetField(mk))
				}
			} else if len(args) >= 2 && args[0].Ref == nil {
				self.SetField("width", args[0])
				self.SetField("height", args[1])
				if lpCls == "Landroid/widget/LinearLayout$LayoutParams;" && len(args) == 3 {
					self.SetField("weight", args[2])
				}
			}
			return vm.NullVal(), nil
		})
	}

	// TextView & EditText
	v.RegisterNative("Landroid/widget/TextView;", "setText", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		before := n.Text
		if len(args) > 0 {
			if args[0].Ref != nil {
				n.Text = v.GoString(args[0].Ref)
			} else if e.ResTable != nil {
				if ent, ok := e.displayResource(uint32(args[0].Int())); ok {
					n.Text = ent.StrVal
				}
			}
		}
		if n.Text != before {
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "append", "(Ljava/lang/CharSequence;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		before := n.Text
		n.Text += v.GoString(args[0].Ref)
		if n.Text != before {
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getPaint", "()Landroid/text/TextPaint;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if p := self.GetField("_paint").Ref; p != nil {
			return vm.RefVal(p), nil
		}
		p := v.NewObject("Landroid/text/TextPaint;")
		self.SetField("_paint", vm.RefVal(p))
		return vm.RefVal(p), nil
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
		n := e.getViewNode(self)
		hint := v.GoString(args[0].Ref)
		if n.Hint != hint {
			n.Hint = hint
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTextColor", "(Landroid/content/res/ColorStateList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			e.getViewNode(self).TextColor = dex.DecodeColor(uint32(args[0].Ref.GetField("_color").Int()))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTextColor", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).TextColor = dex.DecodeColor(uint32(args[0].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTextSize", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		sz := n.TextSizeSp
		if len(args) == 1 {
			sz = float64(args[0].Float())
		} else if len(args) >= 2 {
			sz = float64(args[1].Float()) * unitScale(uint32(args[0].Int())) / displayDensity
		}
		if n.TextSizeSp != sz {
			n.TextSizeSp = sz
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setTypeface", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		if len(args) > 0 && args[0].Ref != nil {
			if s, ok := args[0].Ref.Data.(string); ok && s == "mono" {
				n.Monospace = true
			}
		}
		if len(args) >= 2 {
			n.Bold = (args[1].Int() & 1) != 0
		}
		e.requestViewLayout(n)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setInputType", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_inputType", args[0])
		}
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setGravity", "setEllipsize", "setSingleLine", "setAutoSizeTextTypeWithDefaults", "setAutoSizeTextTypeUniformWithConfiguration", "setAutoSizeTextTypeUniformWithPresetSizes", "setCompoundDrawableTintMode"} {
		v.RegisterNative("Landroid/widget/TextView;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/widget/TextView;", "setAllCaps", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_allCaps", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "isAllCaps", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_allCaps").Bool()), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "setCompoundDrawableTintList", "(Landroid/content/res/ColorStateList;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_compoundTint", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getCompoundDrawableTintList", "()Landroid/content/res/ColorStateList;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_compoundTint"), nil
	})
	v.RegisterNative("Landroid/widget/TextView;", "getCompoundDrawableTintMode", "()Landroid/graphics/PorterDuff$Mode;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	for _, pair := range []struct {
		set, get, fld string
		def           int32
	}{
		{"setMaxWidth", "getMaxWidth", "_maxWidth", 0x7fffffff},
		{"setMinWidth", "getMinWidth", "_minWidth", 0},
		{"setMaxHeight", "getMaxHeight", "_maxHeight", 0x7fffffff},
		{"setMinHeight", "getMinHeight", "_minHeight", 0},
		{"setMaxLines", "getMaxLines", "_maxLines", 0x7fffffff},
		{"setMinLines", "getMinLines", "_minLines", 0},
	} {
		p := pair
		v.RegisterNative("Landroid/widget/TextView;", p.set, "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField(p.fld, args[0])
			self.SetField(p.fld+"_set", vm.BoolVal(true))
			e.requestViewLayout(e.getViewNode(self))
			return vm.NullVal(), nil
		})
		v.RegisterNative("Landroid/widget/TextView;", p.get, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if self.GetField(p.fld + "_set").Bool() {
				return self.GetField(p.fld), nil
			}
			return vm.IntVal(p.def), nil
		})
	}
	v.RegisterNative("Landroid/widget/TextView;", "getAutoSizeTextType", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	for _, asg := range []string{"getAutoSizeStepGranularity", "getAutoSizeMinTextSize", "getAutoSizeMaxTextSize"} {
		v.RegisterNative("Landroid/widget/TextView;", asg, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.IntVal(-1), nil
		})
	}
	v.RegisterNative("Landroid/widget/TextView;", "getAutoSizeTextAvailableSizes", "()[I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[I", 0)), nil
	})
	for _, padGetter := range []struct {
		name string
		idx  int
	}{
		{"getCompoundPaddingLeft", 0}, {"getCompoundPaddingStart", 0}, {"getTotalPaddingLeft", 0},
		{"getCompoundPaddingTop", 1}, {"getTotalPaddingTop", 1}, {"getExtendedPaddingTop", 1},
		{"getCompoundPaddingRight", 2}, {"getCompoundPaddingEnd", 2}, {"getTotalPaddingRight", 2},
		{"getCompoundPaddingBottom", 3}, {"getTotalPaddingBottom", 3}, {"getExtendedPaddingBottom", 3},
	} {
		pg := padGetter
		v.RegisterNative("Landroid/widget/TextView;", pg.name, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ins := insets(self, paddingKeys)
			return vm.IntVal(ins[pg.idx]), nil
		})
	}
	for _, vmName := range []string{"setStateListAnimator", "invalidateOutline", "setOutlineProvider"} {
		v.RegisterNative("Landroid/view/View;", vmName, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/View;", "getStateListAnimator", "()Landroid/animation/StateListAnimator;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getOutlineProvider", "()Landroid/view/ViewOutlineProvider;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setClipToOutline", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_clipOutline", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getClipToOutline", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_clipOutline").Bool()), nil
	})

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
	v.RegisterHostClass("Landroid/webkit/WebResourceRequest;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/webkit/WebResourceResponse;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/webkit/WebView;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).Tag = "WebView"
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
			node := e.getViewNode(self)
			if node.webInterfaces == nil {
				node.webInterfaces = make(map[string]*vm.Object)
			}
			node.webInterfaces[name] = args[0].Ref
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
	const defaultAndroidWebViewUA = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
	v.RegisterNative("Landroid/webkit/WebView;", "getSettings", "()Landroid/webkit/WebSettings;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if s := self.GetField("_settings").Ref; s != nil {
			if s.GetField("_webView").Ref == nil {
				s.SetField("_webView", vm.RefVal(self))
			}
			return vm.RefVal(s), nil
		}
		s := v.NewObject("Landroid/webkit/WebSettings;")
		s.SetField("_webView", vm.RefVal(self))
		self.SetField("_settings", vm.RefVal(s))
		return vm.RefVal(s), nil
	})
	v.RegisterNative(webViewClass, "removeJavascriptInterface", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(e.getViewNode(self).webInterfaces, v.GoString(args[0].Ref))
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setDownloadListener", "setLayerType", "setVerticalScrollBarEnabled", "setHorizontalScrollBarEnabled", "setScrollBarStyle"} {
		v.RegisterNative("Landroid/webkit/WebView;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative("Landroid/webkit/WebView;", "getTitle", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("")), nil
	})
	v.RegisterNative("Landroid/webkit/WebView;", "getCurrentWebViewPackage", "()Landroid/content/pm/PackageInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pi := v.NewObject("Landroid/content/pm/PackageInfo;")
		pi.SetField("packageName", vm.RefVal(v.NewString("com.google.android.webview")))
		pi.SetField("versionName", vm.RefVal(v.NewString("126.0.6478.122")))
		return vm.RefVal(pi), nil
	})
	v.RegisterNative("Landroid/webkit/WebSettings;", "getDefaultUserAgent", "(Landroid/content/Context;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(defaultAndroidWebViewUA)), nil
	})
	v.RegisterNative("Landroid/webkit/WebSettings;", "getUserAgentString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if uaObj := self.GetField("_ua").Ref; uaObj != nil {
				if ua := v.GoString(uaObj); ua != "" {
					return vm.RefVal(uaObj), nil
				}
			}
		}
		return vm.RefVal(v.NewString(defaultAndroidWebViewUA)), nil
	})
	v.RegisterNative("Landroid/webkit/WebSettings;", "setUserAgentString", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil {
			return vm.NullVal(), nil
		}
		ua := ""
		if len(args) > 0 && args[0].Ref != nil {
			ua = strings.TrimSpace(v.GoString(args[0].Ref))
		}
		if ua == "" {
			self.SetField("_ua", vm.NullVal())
		} else {
			self.SetField("_ua", vm.RefVal(v.NewString(ua)))
		}
		if wvObj := self.GetField("_webView").Ref; wvObj != nil {
			n := e.getViewNode(wvObj)
			n.webUserAgent = ua
			n.webSnapshot = nil
		}
		return vm.NullVal(), nil
	})
	for _, m := range []string{"onPageStarted", "onPageFinished"} {
		v.RegisterNative("Landroid/webkit/WebViewClient;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	for _, ws := range []string{
		"setJavaScriptEnabled", "setDomStorageEnabled", "setCacheMode", "setAllowFileAccess",
		"setAllowContentAccess", "setAllowUniversalAccessFromFileURLs", "setAllowFileAccessFromFileURLs",
		"setMediaPlaybackRequiresUserGesture", "setMixedContentMode",
		"setUseWideViewPort", "setLoadWithOverviewMode", "setSupportZoom", "setBuiltInZoomControls",
		"setDisplayZoomControls", "setDatabaseEnabled", "setAppCacheEnabled", "setJavaScriptCanOpenWindowsAutomatically",
		"setSupportMultipleWindows", "setSavePassword", "setGeolocationEnabled", "setLayoutAlgorithm",
		"setTextZoom", "setVerticalScrollBarEnabled", "setHorizontalScrollBarEnabled", "setScrollBarStyle",
		"setWebContentsDebuggingEnabled", "setDisplayZoomControls", "setBlockNetworkImage",
	} {
		v.RegisterNative("Landroid/webkit/WebSettings;", ws, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/webkit/WebView;", "setWebViewClient", "(Landroid/webkit/WebViewClient;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_wvc", args[0])
		if e.ActiveWebView == self {
			e.ActiveWebClient = args[0].Ref
		}
		return vm.NullVal(), nil
	})
	e.registerWebViewNavigation()
	for _, name := range []string{"getUrl", "getOriginalUrl"} {
		v.RegisterNative(webViewClass, name, "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			u := e.getViewNode(self).WebURL
			if u == "" {
				return vm.NullVal(), nil
			}
			return vm.RefVal(v.NewString(u)), nil
		})
	}
	v.RegisterNative("Landroid/webkit/WebView;", "evaluateJavascript", "(Ljava/lang/String;Landroid/webkit/ValueCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		script := v.GoString(args[0].Ref)
		var callback *vm.Object
		if len(args) > 1 {
			callback = args[1].Ref
		}
		e.evaluateWebScript(self, script, callback)
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/webkit/CookieSyncManager;", "Ljava/lang/Object;")
	cookieSyncObj := v.NewObject("Landroid/webkit/CookieSyncManager;")
	v.RegisterNative("Landroid/webkit/CookieSyncManager;", "createInstance", "(Landroid/content/Context;)Landroid/webkit/CookieSyncManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(cookieSyncObj), nil
	})
	v.RegisterNative("Landroid/webkit/CookieSyncManager;", "getInstance", "()Landroid/webkit/CookieSyncManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(cookieSyncObj), nil
	})
	for _, m := range []string{"startSync", "stopSync", "sync", "resetSync"} {
		v.RegisterNative("Landroid/webkit/CookieSyncManager;", m, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	e.registerWebCookies()

	// SurfaceView, SurfaceHolder, TextureView, SurfaceTexture, Surface
	v.RegisterHostClass("Landroid/graphics/SurfaceTexture;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/graphics/SurfaceTexture;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, stm := range []string{"setDefaultBufferSize", "updateTexImage", "getTransformMatrix", "setOnFrameAvailableListener", "release", "detachFromGLContext", "attachToGLContext"} {
		v.RegisterNative("Landroid/graphics/SurfaceTexture;", stm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterHostClass("Landroid/view/Surface;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/Surface;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/view/Surface;", "release", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterHostClass("Landroid/view/SurfaceHolder;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/view/SurfaceView;", "Landroid/view/View;")
	v.RegisterHostClass("Landroid/view/TextureView;", "Landroid/view/View;")
	v.RegisterNative("Landroid/view/TextureView;", "getSurfaceTexture", "()Landroid/graphics/SurfaceTexture;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := self.GetField("_surfaceTexture").Ref
		if st == nil {
			st = v.NewObject("Landroid/graphics/SurfaceTexture;")
			self.SetField("_surfaceTexture", vm.RefVal(st))
		}
		return vm.RefVal(st), nil
	})
	v.RegisterNative("Landroid/view/TextureView;", "isAvailable", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/TextureView;", "setSurfaceTextureListener", "(Landroid/view/TextureView$SurfaceTextureListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l := args[0].Ref
		if self.GetField("_stListener").Ref == l {
			return vm.NullVal(), nil
		}
		self.SetField("_stListener", args[0])
		self.SetField("_stAvailSent", vm.BoolVal(false))
		self.SetField("_stSizeSent", vm.BoolVal(false))
		if l != nil {
			st := self.GetField("_surfaceTexture").Ref
			if st == nil {
				st = v.NewObject("Landroid/graphics/SurfaceTexture;")
				self.SetField("_surfaceTexture", vm.RefVal(st))
			}
			e.TextureListeners = append(e.TextureListeners, self)
			e.surfacePending.Store(true)
			v.PostMain(0, func() {
				if self.GetField("_stListener").Ref != l || self.GetField("_stAvailSent").Bool() {
					return
				}
				self.SetField("_stAvailSent", vm.BoolVal(true))
				_, _ = v.CallVirtual(l, "onSurfaceTextureAvailable", "(Landroid/graphics/SurfaceTexture;II)V",
					vm.RefVal(st), vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight))
			})
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/TextureView;", "setTransform", "(Landroid/graphics/Matrix;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/SurfaceView;", "getHolder", "()Landroid/view/SurfaceHolder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		h := self.GetField("_holder").Ref
		if h == nil {
			h = v.NewObject("Landroid/view/SurfaceHolder;")
			h.SetField("_surface", vm.RefVal(v.NewObject("Landroid/view/Surface;")))
			h.SetField("_owner", vm.RefVal(self))
			self.SetField("_holder", vm.RefVal(h))
		}
		return vm.RefVal(h), nil
	})
	v.RegisterNative("Landroid/view/SurfaceHolder;", "getSurface", "()Landroid/view/Surface;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_surface"), nil
	})
	for _, method := range []string{"addCallback", "removeCallback"} {
		v.RegisterNative("Landroid/view/SurfaceHolder;", method, "(Landroid/view/SurfaceHolder$Callback;)V", func(v *vm.VM, h *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			cb := args[0].Ref
			if cb == nil {
				return vm.NullVal(), nil
			}
			listeners, _ := h.Data.(map[*vm.Object]*surfaceListener)
			if method == "removeCallback" {
				if listener := listeners[cb]; listener != nil {
					listener.removed = true
					delete(listeners, cb)
				}
				return vm.NullVal(), nil
			}
			if listeners[cb] != nil {
				return vm.NullVal(), nil
			}
			if listeners == nil {
				listeners = make(map[*vm.Object]*surfaceListener)
				h.Data = listeners
			}
			listener := &surfaceListener{holder: h, callback: cb}
			listeners[cb] = listener
			v.PostMain(0, func() {
				if listener.removed {
					return
				}
				if _, ex := v.CallVirtual(cb, "surfaceCreated", "(Landroid/view/SurfaceHolder;)V", vm.RefVal(h)); ex != nil {
					v.Log("[surface] surfaceCreated exc: %s", v.FormatException(ex))
					return
				}
				if !listener.removed {
					e.pendingSurfaces = append(e.pendingSurfaces, listener)
					e.surfacePending.Store(true)
				}
			})
			return vm.NullVal(), nil
		})
	}
	for _, sm := range []string{"setType", "setKeepScreenOn", "setFormat", "setFixedSize"} {
		v.RegisterNative("Landroid/view/SurfaceHolder;", sm, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/view/Surface;", "isValid", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})

	// PopupWindow base implementation (used by guide overlays such as HomeNewGuideView)
	v.RegisterHostClass("Landroid/widget/PopupWindow;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/widget/PopupWindow;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_showing", vm.BoolVal(false))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/PopupWindow;", "setContentView", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_contentView", args[0])
		return vm.NullVal(), nil
	})
	for _, pm := range []string{"setWidth", "setHeight", "setFocusable", "setOutsideTouchable", "setClippingEnabled", "setTouchable", "setSoftInputMode", "setAnimationStyle", "setElevation"} {
		m := pm
		v.RegisterNative("Landroid/widget/PopupWindow;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("_"+m, args[0])
			return vm.NullVal(), nil
		})
	}
	for _, pm := range []string{"setBackgroundDrawable", "setOnDismissListener", "setAttachedInDecor", "setLayoutInScreenEnabled", "setIsClippedToScreen", "setWindowLayoutMode"} {
		m := pm
		v.RegisterNative("Landroid/widget/PopupWindow;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField("_"+m, args[0])
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Landroid/widget/PopupWindow;", "showAtLocation", "(Landroid/view/View;III)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_showing", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/PopupWindow;", "showAsDropDown", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_showing", vm.BoolVal(true))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/PopupWindow;", "dismiss", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_showing", vm.BoolVal(false))
		if l := self.GetField("_setOnDismissListener").Ref; l != nil {
			_, _ = v.CallVirtual(l, "onDismiss", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/PopupWindow;", "isShowing", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_showing"), nil
	})
	v.RegisterNative("Landroid/widget/PopupWindow;", "getContentView", "()Landroid/view/View;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_contentView"), nil
	})
	for _, st := range []string{"getWidth", "getHeight"} {
		m := st
		v.RegisterNative("Landroid/widget/PopupWindow;", m, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("_" + m), nil
		})
	}

	// MediaPlayer, VideoView & AudioManager
	v.RegisterHostClass("Landroid/media/MediaPlayer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioManager;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioAttributes;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/media/AudioAttributes$Builder;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/AudioAttributes$Builder;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	for _, am := range []string{"setUsage", "setContentType", "setLegacyStreamType", "setFlags"} {
		v.RegisterNative("Landroid/media/AudioAttributes$Builder;", am, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.RefVal(self), nil })
	}
	v.RegisterNative("Landroid/media/AudioAttributes$Builder;", "build", "()Landroid/media/AudioAttributes;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/media/AudioAttributes;")), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_durMs", vm.IntVal(15000))
		self.SetField("_posMs", vm.IntVal(0))
		return vm.NullVal(), nil
	})
	resolveMediaSrc := func(args []vm.Val) string {
		if len(args) == 0 {
			return ""
		}
		// setDataSource(FileDescriptor) or setDataSource(FileDescriptor, long offset, long length)
		if args[0].Ref != nil && args[0].Ref.Class != nil && args[0].Ref.Class.Descriptor == "Ljava/io/FileDescriptor;" {
			if p, ok := args[0].Ref.Data.(string); ok {
				return p
			}
		}
		// setDataSource(String pathOrUrl)
		if len(args) == 1 {
			return v.GoString(args[0].Ref)
		}
		// setDataSource(Context, Uri) or setDataSource(Context, Uri, Map)
		if args[1].Ref != nil {
			return v.GoString(args[1].Ref)
		}
		return v.GoString(args[0].Ref)
	}
	v.RegisterNative("Landroid/media/MediaPlayer;", "setDataSource", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src := resolveMediaSrc(args)
		self.SetField("_src", vm.RefVal(v.NewString(src)))
		v.Log("[media] MediaPlayer.setDataSource(%s)", src)
		return vm.NullVal(), nil
	})
	firePrepared := func(mp *vm.Object, async bool) {
		run := func() {
			if vs := mp.GetField("_vsizeListener").Ref; vs != nil {
				_, _ = v.CallVirtual(vs, "onVideoSizeChanged", "(Landroid/media/MediaPlayer;II)V", vm.RefVal(mp), vm.IntVal(720), vm.IntVal(1280))
			}
			if l := mp.GetField("_prepListener").Ref; l != nil {
				_, _ = v.CallVirtual(l, "onPrepared", "(Landroid/media/MediaPlayer;)V", vm.RefVal(mp))
			}
		}
		if async {
			v.PostMain(0, run)
		} else {
			run()
		}
	}
	v.RegisterNative("Landroid/media/MediaPlayer;", "prepare", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		firePrepared(self, false)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "prepareAsync", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		firePrepared(self, true)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src := v.GoString(self.GetField("_src").Ref)
		self.SetField("_playing", vm.BoolVal(true))
		self.SetField("_startMs", vm.LongVal(time.Now().UnixMilli()-int64(self.GetField("_posMs").Int())))
		v.Log("[media] MediaPlayer.start(%s)", src)
		if src != "" {
			if e.PresentedActivity == nil {
				actCls := ""
				if e.TopAct != nil && e.TopAct.Class != nil {
					actCls = vm.DescriptorToClassName(e.TopAct.Class.Descriptor)
				}
				e.PresentedActivity = &ActivityPresentation{
					ActivityClass: actCls,
					ActivityObj:   e.TopAct,
				}
			}
			e.PresentedActivity.VideoURL = src
			e.PresentedActivity.VideoEnded = false
			e.PresentedActivity.MediaPlayer = self
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "pause", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_playing").Bool() {
			el := time.Now().UnixMilli() - self.GetField("_startMs").Long()
			if el < 0 {
				el = 0
			}
			self.SetField("_posMs", vm.IntVal(int32(el)))
		}
		self.SetField("_playing", vm.BoolVal(false))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "stop", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_playing", vm.BoolVal(false))
		self.SetField("_posMs", vm.IntVal(0))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_playing", vm.BoolVal(false))
		self.SetField("_posMs", vm.IntVal(0))
		self.SetField("_src", vm.NullVal())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "release", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_playing", vm.BoolVal(false))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "seekTo", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			pos := args[0].Int()
			if pos == 0 && args[0].Long() > 0 {
				pos = int32(args[0].Long())
			}
			self.SetField("_posMs", vm.IntVal(pos))
			self.SetField("_startMs", vm.LongVal(time.Now().UnixMilli()-int64(pos)))
			if sl := self.GetField("_seekListener").Ref; sl != nil {
				mp := self
				v.PostMain(0, func() { _, _ = v.CallVirtual(sl, "onSeekComplete", "(Landroid/media/MediaPlayer;)V", vm.RefVal(mp)) })
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "getCurrentPosition", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self.GetField("_playing").Bool() {
			el := time.Now().UnixMilli() - self.GetField("_startMs").Long()
			dur := int64(self.GetField("_durMs").Int())
			if dur <= 0 {
				dur = 15000
			}
			if el < 0 {
				el = 0
			}
			if el > dur {
				el = dur
			}
			return vm.IntVal(int32(el)), nil
		}
		return self.GetField("_posMs"), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "getDuration", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if d := self.GetField("_durMs").Int(); d > 0 {
			return vm.IntVal(d), nil
		}
		return vm.IntVal(15000), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "getVideoWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(720), nil })
	v.RegisterNative("Landroid/media/MediaPlayer;", "getVideoHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1280), nil })
	v.RegisterNative("Landroid/media/MediaPlayer;", "isPlaying", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_playing"), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setLooping", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_looping", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "isLooping", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_looping"), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setOnPreparedListener", "(Landroid/media/MediaPlayer$OnPreparedListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_prepListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_compListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setOnVideoSizeChangedListener", "(Landroid/media/MediaPlayer$OnVideoSizeChangedListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_vsizeListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaPlayer;", "setOnSeekCompleteListener", "(Landroid/media/MediaPlayer$OnSeekCompleteListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_seekListener", args[0])
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setDisplay", "setSurface", "setVolume", "setAudioStreamType", "setAudioAttributes", "setScreenOnWhilePlaying", "setWakeMode", "setOnErrorListener", "setOnInfoListener", "setOnBufferingUpdateListener", "setPlaybackParams"} {
		v.RegisterNative("Landroid/media/MediaPlayer;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.NullVal(), nil
		})
	}

	// ---- android.media.MediaFormat / MediaCodecInfo / MediaCodec ----
	type mediaFormatData struct {
		mu   sync.RWMutex
		vals map[string]any
	}
	getMF := func(o *vm.Object) *mediaFormatData {
		if o != nil {
			if mf, ok := o.Data.(*mediaFormatData); ok && mf != nil {
				return mf
			}
		}
		mf := &mediaFormatData{vals: make(map[string]any)}
		if o != nil {
			o.Data = mf
		}
		return mf
	}
	v.RegisterHostClass("Landroid/media/MediaFormat;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_MIME", "Ljava/lang/String;", vm.RefVal(v.NewString("mime")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_WIDTH", "Ljava/lang/String;", vm.RefVal(v.NewString("width")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_HEIGHT", "Ljava/lang/String;", vm.RefVal(v.NewString("height")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_MAX_INPUT_SIZE", "Ljava/lang/String;", vm.RefVal(v.NewString("max-input-size")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_LOW_LATENCY", "Ljava/lang/String;", vm.RefVal(v.NewString("low-latency")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_SAMPLE_RATE", "Ljava/lang/String;", vm.RefVal(v.NewString("sample-rate")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_CHANNEL_COUNT", "Ljava/lang/String;", vm.RefVal(v.NewString("channel-count")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_BIT_RATE", "Ljava/lang/String;", vm.RefVal(v.NewString("bitrate")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_FRAME_RATE", "Ljava/lang/String;", vm.RefVal(v.NewString("frame-rate")))
	v.RegisterStaticField("Landroid/media/MediaFormat;", "KEY_COLOR_FORMAT", "Ljava/lang/String;", vm.RefVal(v.NewString("color-format")))
	v.RegisterNative("Landroid/media/MediaFormat;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getMF(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "createVideoFormat", "(Ljava/lang/String;II)Landroid/media/MediaFormat;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := v.NewObject("Landroid/media/MediaFormat;")
		mf := getMF(o)
		mf.vals["mime"] = v.GoString(args[0].Ref)
		mf.vals["width"] = args[1].Int()
		mf.vals["height"] = args[2].Int()
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "createAudioFormat", "(Ljava/lang/String;II)Landroid/media/MediaFormat;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := v.NewObject("Landroid/media/MediaFormat;")
		mf := getMF(o)
		mf.vals["mime"] = v.GoString(args[0].Ref)
		mf.vals["sample-rate"] = args[1].Int()
		mf.vals["channel-count"] = args[2].Int()
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "setInteger", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.Lock()
		mf.vals[v.GoString(args[0].Ref)] = args[1].Int()
		mf.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "getInteger", "(Ljava/lang/String;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.RLock()
		val := mf.vals[v.GoString(args[0].Ref)]
		mf.mu.RUnlock()
		if n, ok := val.(int32); ok {
			return vm.IntVal(n), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "setString", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.Lock()
		mf.vals[v.GoString(args[0].Ref)] = v.GoString(args[1].Ref)
		mf.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "getString", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.RLock()
		val := mf.vals[v.GoString(args[0].Ref)]
		mf.mu.RUnlock()
		if s, ok := val.(string); ok {
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "setByteBuffer", "(Ljava/lang/String;Ljava/nio/ByteBuffer;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.Lock()
		mf.vals[v.GoString(args[0].Ref)] = args[1].Ref
		mf.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "getByteBuffer", "(Ljava/lang/String;)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.RLock()
		val := mf.vals[v.GoString(args[0].Ref)]
		mf.mu.RUnlock()
		if o, ok := val.(*vm.Object); ok {
			return vm.RefVal(o), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaFormat;", "containsKey", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mf := getMF(self)
		mf.mu.RLock()
		_, ok := mf.vals[v.GoString(args[0].Ref)]
		mf.mu.RUnlock()
		return vm.BoolVal(ok), nil
	})

	// android.util.Range & android.util.SparseBooleanArray
	v.RegisterHostClass("Landroid/util/Range;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/util/Range;", "<init>", "(Ljava/lang/Comparable;Ljava/lang/Comparable;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_lo", args[0])
		self.SetField("_hi", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/Range;", "create", "(Ljava/lang/Comparable;Ljava/lang/Comparable;)Landroid/util/Range;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r := v.NewObject("Landroid/util/Range;")
		r.SetField("_lo", args[0])
		r.SetField("_hi", args[1])
		return vm.RefVal(r), nil
	})
	v.RegisterNative("Landroid/util/Range;", "getLower", "()Ljava/lang/Comparable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_lo"), nil
	})
	v.RegisterNative("Landroid/util/Range;", "getUpper", "()Ljava/lang/Comparable;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_hi"), nil
	})
	v.RegisterNative("Landroid/util/Range;", "contains", "(Ljava/lang/Comparable;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	newIntRange := func(lo, hi int32) *vm.Object {
		r := v.NewObject("Landroid/util/Range;")
		loObj := v.NewObject("Ljava/lang/Integer;")
		loObj.SetField("value", vm.IntVal(lo))
		hiObj := v.NewObject("Ljava/lang/Integer;")
		hiObj.SetField("value", vm.IntVal(hi))
		r.SetField("_lo", vm.RefVal(loObj))
		r.SetField("_hi", vm.RefVal(hiObj))
		return r
	}

	v.RegisterHostClass("Landroid/util/SparseBooleanArray;", "Ljava/lang/Object;")
	getSBA := func(o *vm.Object) map[int32]bool {
		if m, ok := o.Data.(map[int32]bool); ok {
			return m
		}
		m := map[int32]bool{}
		o.Data = m
		return m
	}
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = map[int32]bool{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "put", "(IZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getSBA(self)[args[0].Int()] = args[1].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "get", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getSBA(self)[args[0].Int()]), nil
	})
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "get", "(IZ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if val, ok := getSBA(self)[args[0].Int()]; ok {
			return vm.BoolVal(val), nil
		}
		return args[1], nil
	})
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "delete", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		delete(getSBA(self), args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = map[int32]bool{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/SparseBooleanArray;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(getSBA(self)))), nil
	})

	type codecDesc struct {
		name      string
		mime      string
		isEncoder bool
		profiles  [][2]int32
	}
	standardCodecs := []codecDesc{
		{
			name: "OMX.google.h264.decoder", mime: "video/avc",
			profiles: [][2]int32{{1, 65536}, {2, 65536}, {8, 65536}}, // Baseline, Main, High @ Level 5.2
		},
		{
			name: "OMX.google.hevc.decoder", mime: "video/hevc",
			profiles: [][2]int32{{1, 65536}, {2, 65536}},
		},
		{
			name: "OMX.google.vp8.decoder", mime: "video/x-vnd.on2.vp8",
			profiles: [][2]int32{{1, 8}},
		},
		{
			name: "OMX.google.vp9.decoder", mime: "video/x-vnd.on2.vp9",
			profiles: [][2]int32{{1, 4096}, {2, 4096}},
		},
		{
			name: "OMX.google.aac.decoder", mime: "audio/mp4a-latm",
			profiles: [][2]int32{{2, 0}, {5, 0}, {29, 0}}, // AAC LC / HE-AAC
		},
		{
			name: "OMX.google.mp3.decoder", mime: "audio/mpeg",
		},
		{
			name: "OMX.google.opus.decoder", mime: "audio/opus",
		},
		{
			name: "OMX.google.vorbis.decoder", mime: "audio/vorbis",
		},
		{
			name: "OMX.google.raw.decoder", mime: "audio/raw",
		},
	}

	v.RegisterHostClass("Landroid/media/MediaCodecInfo$CodecProfileLevel;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecProfileLevel;", "AVCProfileBaseline", "I", vm.IntVal(1))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecProfileLevel;", "AVCProfileMain", "I", vm.IntVal(2))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecProfileLevel;", "AVCProfileHigh", "I", vm.IntVal(8))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecProfileLevel;", "AVCLevel52", "I", vm.IntVal(65536))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecProfileLevel;", "AACObjectLC", "I", vm.IntVal(2))

	v.RegisterHostClass("Landroid/media/MediaCodecInfo$VideoCapabilities;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "isSizeSupported", "(II)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		w, h := args[0].Int(), args[1].Int()
		return vm.BoolVal(w > 0 && h > 0 && w <= 4096 && h <= 4096), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "areSizeAndRateSupported", "(IID)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		w, h := args[0].Int(), args[1].Int()
		return vm.BoolVal(w > 0 && h > 0 && w <= 4096 && h <= 4096), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "getSupportedWidths", "()Landroid/util/Range;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newIntRange(16, 4096)), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "getSupportedHeights", "()Landroid/util/Range;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newIntRange(16, 4096)), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "getWidthAlignment", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(2), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "getHeightAlignment", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(2), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$VideoCapabilities;", "getBitrateRange", "()Landroid/util/Range;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newIntRange(1, 100000000)), nil
	})

	v.RegisterHostClass("Landroid/media/MediaCodecInfo$AudioCapabilities;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaCodecInfo$AudioCapabilities;", "isSampleRateSupported", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		sr := args[0].Int()
		return vm.BoolVal(sr >= 8000 && sr <= 192000), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$AudioCapabilities;", "getMaxInputChannelCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(8), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$AudioCapabilities;", "getBitrateRange", "()Landroid/util/Range;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newIntRange(1, 2000000)), nil
	})

	v.RegisterHostClass("Landroid/media/MediaCodecInfo$CodecCapabilities;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecCapabilities;", "FEATURE_LowLatency", "Ljava/lang/String;", vm.RefVal(v.NewString("low-latency")))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecCapabilities;", "FEATURE_AdaptivePlayback", "Ljava/lang/String;", vm.RefVal(v.NewString("adaptive-playback")))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecCapabilities;", "FEATURE_SecurePlayback", "Ljava/lang/String;", vm.RefVal(v.NewString("secure-playback")))
	v.RegisterStaticField("Landroid/media/MediaCodecInfo$CodecCapabilities;", "FEATURE_TunneledPlayback", "Ljava/lang/String;", vm.RefVal(v.NewString("tunneled-playback")))
	v.RegisterNative("Landroid/media/MediaCodecInfo$CodecCapabilities;", "isFeatureSupported", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		feat := v.GoString(args[0].Ref)
		if feat == "secure-playback" || feat == "tunneled-playback" {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$CodecCapabilities;", "isFeatureRequired", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$CodecCapabilities;", "getVideoCapabilities", "()Landroid/media/MediaCodecInfo$VideoCapabilities;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/media/MediaCodecInfo$VideoCapabilities;")), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$CodecCapabilities;", "getAudioCapabilities", "()Landroid/media/MediaCodecInfo$AudioCapabilities;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/media/MediaCodecInfo$AudioCapabilities;")), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo$CodecCapabilities;", "getMimeType", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(string); ok && m != "" {
			return vm.RefVal(v.NewString(m)), nil
		}
		return vm.RefVal(v.NewString("video/avc")), nil
	})

	newCodecCaps := func(cd codecDesc) *vm.Object {
		caps := v.NewObjectWithData("Landroid/media/MediaCodecInfo$CodecCapabilities;", cd.mime)
		plArr := v.NewArray("[Landroid/media/MediaCodecInfo$CodecProfileLevel;", len(cd.profiles))
		for i, pl := range cd.profiles {
			o := v.NewObject("Landroid/media/MediaCodecInfo$CodecProfileLevel;")
			o.SetField("profile", vm.IntVal(pl[0]))
			o.SetField("level", vm.IntVal(pl[1]))
			plArr.Refs()[i] = o
		}
		caps.SetField("profileLevels", vm.RefVal(plArr))
		cfArr := v.NewArray("[I", 2)
		cfArr.Ints()[0] = 21         // COLOR_FormatYUV420SemiPlanar
		cfArr.Ints()[1] = 2130708361 // COLOR_FormatSurface
		caps.SetField("colorFormats", vm.RefVal(cfArr))
		return caps
	}

	v.RegisterHostClass("Landroid/media/MediaCodecInfo;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "getCapabilitiesForType", "(Ljava/lang/String;)Landroid/media/MediaCodecInfo$CodecCapabilities;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cd, ok := self.Data.(codecDesc); ok {
			return vm.RefVal(newCodecCaps(cd)), nil
		}
		return vm.RefVal(newCodecCaps(standardCodecs[0])), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cd, ok := self.Data.(codecDesc); ok {
			return vm.RefVal(v.NewString(cd.name)), nil
		}
		return vm.RefVal(v.NewString("OMX.google.h264.decoder")), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "isEncoder", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if cd, ok := self.Data.(codecDesc); ok {
			return vm.BoolVal(cd.isEncoder), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "getSupportedTypes", "()[Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[Ljava/lang/String;", 1)
		mime := "video/avc"
		if cd, ok := self.Data.(codecDesc); ok {
			mime = cd.mime
		}
		arr.Refs()[0] = v.NewString(mime)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "isHardwareAccelerated", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "isSoftwareOnly", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecInfo;", "isVendor", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})

	buildCodecInfoArray := func() *vm.Object {
		arr := v.NewArray("[Landroid/media/MediaCodecInfo;", len(standardCodecs))
		for i, cd := range standardCodecs {
			arr.Refs()[i] = v.NewObjectWithData("Landroid/media/MediaCodecInfo;", cd)
		}
		return arr
	}
	v.RegisterHostClass("Landroid/media/MediaCodecList;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/media/MediaCodecList;", "REGULAR_CODECS", "I", vm.IntVal(0))
	v.RegisterStaticField("Landroid/media/MediaCodecList;", "ALL_CODECS", "I", vm.IntVal(1))
	v.RegisterNative("Landroid/media/MediaCodecList;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecList;", "getCodecInfos", "()[Landroid/media/MediaCodecInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(buildCodecInfoArray()), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecList;", "getCodecCount", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(standardCodecs))), nil
	})
	v.RegisterNative("Landroid/media/MediaCodecList;", "getCodecInfoAt", "(I)Landroid/media/MediaCodecInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(standardCodecs) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewObjectWithData("Landroid/media/MediaCodecInfo;", standardCodecs[idx])), nil
	})

	type mediaCodecPkt struct {
		idx    int32
		offset int32
		size   int32
		pts    int64
		flags  int32
	}
	type mediaCodecState struct {
		mu         sync.Mutex
		mime       string
		codecName  string
		isEncoder  bool
		hasSurface bool
		width      int32
		height     int32
		formatObj  *vm.Object
		inBufs     []*vm.Object
		freeIn     chan int32
		outQ       chan mediaCodecPkt
		closed     chan struct{}
		closeOnce  sync.Once
		frameCount int64
		totalBytes int64
		sentOutFmt bool
	}
	inferMimeFromName := func(name string) string {
		ln := strings.ToLower(name)
		switch {
		case strings.Contains(ln, "h264") || strings.Contains(ln, "avc"):
			return "video/avc"
		case strings.Contains(ln, "hevc") || strings.Contains(ln, "h265"):
			return "video/hevc"
		case strings.Contains(ln, "vp8"):
			return "video/x-vnd.on2.vp8"
		case strings.Contains(ln, "vp9"):
			return "video/x-vnd.on2.vp9"
		case strings.Contains(ln, "aac"):
			return "audio/mp4a-latm"
		case strings.Contains(ln, "mp3"):
			return "audio/mpeg"
		case strings.Contains(ln, "opus"):
			return "audio/opus"
		default:
			return name
		}
	}
	newMediaCodec := func(mime, codecName string, isEnc bool) *vm.Object {
		const nBufs = 4
		st := &mediaCodecState{
			mime:      mime,
			codecName: codecName,
			isEncoder: isEnc,
			inBufs:    make([]*vm.Object, nBufs),
			freeIn:    make(chan int32, nBufs),
			outQ:      make(chan mediaCodecPkt, 32),
			closed:    make(chan struct{}),
		}
		for i := 0; i < nBufs; i++ {
			arr := v.NewByteArray(make([]byte, 2*1024*1024))
			bb, _ := v.CallStatic("Ljava/nio/ByteBuffer;", "wrap", "([B)Ljava/nio/ByteBuffer;", vm.RefVal(arr))
			st.inBufs[i] = bb.Ref
			st.freeIn <- int32(i)
		}
		return v.NewObjectWithData("Landroid/media/MediaCodec;", st)
	}
	getMC := func(o *vm.Object) *mediaCodecState {
		if o != nil {
			if st, ok := o.Data.(*mediaCodecState); ok {
				return st
			}
		}
		return nil
	}
	v.RegisterHostClass("Landroid/media/MediaCodec$BufferInfo;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/media/MediaCodec$BufferInfo;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Landroid/media/MediaCodec;", "Ljava/lang/Object;")
	v.RegisterStaticField("Landroid/media/MediaCodec;", "BUFFER_FLAG_CODEC_CONFIG", "I", vm.IntVal(2))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "BUFFER_FLAG_END_OF_STREAM", "I", vm.IntVal(4))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "BUFFER_FLAG_KEY_FRAME", "I", vm.IntVal(1))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "INFO_TRY_AGAIN_LATER", "I", vm.IntVal(-1))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "INFO_OUTPUT_FORMAT_CHANGED", "I", vm.IntVal(-2))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "INFO_OUTPUT_BUFFERS_CHANGED", "I", vm.IntVal(-3))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "VIDEO_SCALING_MODE_SCALE_TO_FIT", "I", vm.IntVal(1))
	v.RegisterStaticField("Landroid/media/MediaCodec;", "VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING", "I", vm.IntVal(2))
	v.RegisterNative("Landroid/media/MediaCodec;", "createDecoderByType", "(Ljava/lang/String;)Landroid/media/MediaCodec;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.GoString(args[0].Ref)
		return vm.RefVal(newMediaCodec(m, "", false)), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "createEncoderByType", "(Ljava/lang/String;)Landroid/media/MediaCodec;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := v.GoString(args[0].Ref)
		return vm.RefVal(newMediaCodec(m, "", true)), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "createByCodecName", "(Ljava/lang/String;)Landroid/media/MediaCodec;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(args[0].Ref)
		isEnc := strings.Contains(strings.ToLower(name), "encoder")
		return vm.RefVal(newMediaCodec(inferMimeFromName(name), name, isEnc)), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "getCodecInfo", "()Landroid/media/MediaCodecInfo;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Landroid/media/MediaCodecInfo;", standardCodecs[0])), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "configure", "(Landroid/media/MediaFormat;Landroid/view/Surface;Landroid/media/MediaCrypto;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := getMC(self); st != nil {
			if len(args) >= 2 && args[1].Ref != nil {
				st.hasSurface = true
			}
			if len(args) >= 4 && (args[3].Int()&1) != 0 {
				st.isEncoder = true
			}
			if args[0].Ref != nil {
				st.formatObj = args[0].Ref
				mf := getMF(args[0].Ref)
				mf.mu.RLock()
				if m, ok := mf.vals["mime"].(string); ok && m != "" {
					st.mime = m
				}
				if w, ok := mf.vals["width"].(int32); ok {
					st.width = w
				}
				if h, ok := mf.vals["height"].(int32); ok {
					st.height = h
				}
				mf.mu.RUnlock()
			}
			v.Log("[mediacodec] configure(%s, %dx%d, surface=%v, enc=%v)", st.mime, st.width, st.height, st.hasSurface, st.isEncoder)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "setOutputSurface", "(Landroid/view/Surface;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := getMC(self); st != nil && len(args) > 0 && args[0].Ref != nil {
			st.hasSurface = true
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "setVideoScalingMode", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "getOutputFormat", "()Landroid/media/MediaFormat;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := getMC(self); st != nil {
			out := v.NewObject("Landroid/media/MediaFormat;")
			outMF := getMF(out)
			outMF.mu.Lock()
			if st.formatObj != nil {
				inMF := getMF(st.formatObj)
				inMF.mu.RLock()
				for k, val := range inMF.vals {
					outMF.vals[k] = val
				}
				inMF.mu.RUnlock()
			}
			if !st.isEncoder && strings.HasPrefix(st.mime, "audio/") {
				outMF.vals["mime"] = "audio/raw"
				outMF.vals["pcm-encoding"] = int32(2) // AudioFormat.ENCODING_PCM_16BIT
				if _, ok := outMF.vals["sample-rate"]; !ok {
					outMF.vals["sample-rate"] = int32(44100)
				}
				if _, ok := outMF.vals["channel-count"]; !ok {
					outMF.vals["channel-count"] = int32(2)
				}
			}
			outMF.mu.Unlock()
			return vm.RefVal(out), nil
		}
		return vm.RefVal(v.NewObject("Landroid/media/MediaFormat;")), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "getInputBuffers", "()[Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st == nil {
			return vm.RefVal(v.NewArray("[Ljava/nio/ByteBuffer;", 0)), nil
		}
		arr := v.NewArray("[Ljava/nio/ByteBuffer;", len(st.inBufs))
		copy(arr.Refs(), st.inBufs)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "getOutputBuffers", "()[Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st == nil {
			return vm.RefVal(v.NewArray("[Ljava/nio/ByteBuffer;", 0)), nil
		}
		arr := v.NewArray("[Ljava/nio/ByteBuffer;", len(st.inBufs))
		copy(arr.Refs(), st.inBufs)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := getMC(self); st != nil && !st.isEncoder && strings.HasPrefix(st.mime, "video/") && st.hasSurface {
			if ok, isDir := e.VFS.Exists(e.LastOpenedVideoPath); e.LastOpenedVideoPath != "" && ok && !isDir {
				v.Log("[mediacodec] Presenting video decoder surface -> %s (%s %dx%d)", e.LastOpenedVideoPath, st.mime, st.width, st.height)
				if e.PresentedActivity == nil {
					actCls := ""
					if e.TopAct != nil && e.TopAct.Class != nil {
						actCls = vm.DescriptorToClassName(e.TopAct.Class.Descriptor)
					}
					e.PresentedActivity = &ActivityPresentation{
						ActivityClass: actCls,
						ActivityObj:   e.TopAct,
					}
				}
				e.PresentedActivity.VideoURL = e.LastOpenedVideoPath
				e.PresentedActivity.VideoEnded = false
				if e.OnUIUpdate != nil {
					e.OnUIUpdate()
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "flush", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := getMC(self); st != nil {
			for {
				select {
				case pkt := <-st.outQ:
					select {
					case st.freeIn <- pkt.idx:
					default:
					}
				default:
					return vm.NullVal(), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	stopMC := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st := getMC(self); st != nil {
			st.closeOnce.Do(func() { close(st.closed) })
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative("Landroid/media/MediaCodec;", "stop", "()V", stopMC)
	v.RegisterNative("Landroid/media/MediaCodec;", "release", "()V", stopMC)
	v.RegisterNative("Landroid/media/MediaCodec;", "dequeueInputBuffer", "(J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st == nil {
			return vm.IntVal(-1), nil
		}
		timeoutUs := args[0].Long()
		idx := int32(-1)
		v.YieldGIL(func() {
			if timeoutUs == 0 {
				select {
				case idx = <-st.freeIn:
				default:
				}
				return
			}
			if timeoutUs < 0 {
				select {
				case idx = <-st.freeIn:
				case <-st.closed:
				case <-v.Done:
				}
				return
			}
			t := time.NewTimer(time.Duration(timeoutUs) * time.Microsecond)
			defer t.Stop()
			select {
			case idx = <-st.freeIn:
			case <-t.C:
			case <-st.closed:
			case <-v.Done:
			}
		})
		return vm.IntVal(idx), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "getInputBuffer", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		idx := int(args[0].Int())
		if st == nil || idx < 0 || idx >= len(st.inBufs) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(st.inBufs[idx]), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "queueInputBuffer", "(IIIJI)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st == nil {
			return vm.NullVal(), nil
		}
		pkt := mediaCodecPkt{
			idx:    args[0].Int(),
			offset: args[1].Int(),
			size:   args[2].Int(),
			pts:    args[3].Long(),
			flags:  args[4].Int(),
		}
		st.mu.Lock()
		st.frameCount++
		st.totalBytes += int64(pkt.size)
		fc := st.frameCount
		tb := st.totalBytes
		st.mu.Unlock()
		if fc == 1 || fc == 2 || fc%30 == 0 {
			v.Log("[mediacodec] %s %dx%d frame #%d (size=%dB total=%dB pts=%d flags=%d)", st.mime, st.width, st.height, fc, pkt.size, tb, pkt.pts, pkt.flags)
		}
		select {
		case st.outQ <- pkt:
		default:
			// Drop oldest if output queue is full and recycle buffer
			select {
			case old := <-st.outQ:
				select {
				case st.freeIn <- old.idx:
				default:
				}
			default:
			}
			select {
			case st.outQ <- pkt:
			default:
				select {
				case st.freeIn <- pkt.idx:
				default:
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "dequeueOutputBuffer", "(Landroid/media/MediaCodec$BufferInfo;J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st == nil {
			return vm.IntVal(-1), nil
		}
		st.mu.Lock()
		if !st.sentOutFmt && st.frameCount > 0 {
			st.sentOutFmt = true
			st.mu.Unlock()
			return vm.IntVal(-2), nil // INFO_OUTPUT_FORMAT_CHANGED
		}
		st.mu.Unlock()
		info := args[0].Ref
		timeoutUs := args[1].Long()
		var pkt mediaCodecPkt
		got := false
		v.YieldGIL(func() {
			if timeoutUs == 0 {
				select {
				case pkt = <-st.outQ:
					got = true
				default:
				}
				return
			}
			if timeoutUs < 0 {
				select {
				case pkt = <-st.outQ:
					got = true
				case <-st.closed:
				case <-v.Done:
				}
				return
			}
			t := time.NewTimer(time.Duration(timeoutUs) * time.Microsecond)
			defer t.Stop()
			select {
			case pkt = <-st.outQ:
				got = true
			case <-t.C:
			case <-st.closed:
			case <-v.Done:
			}
		})
		if !got {
			return vm.IntVal(-1), nil
		}
		if info != nil {
			info.SetField("offset", vm.IntVal(pkt.offset))
			info.SetField("size", vm.IntVal(pkt.size))
			info.SetField("presentationTimeUs", vm.LongVal(pkt.pts))
			info.SetField("flags", vm.IntVal(pkt.flags))
		}
		return vm.IntVal(pkt.idx), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "getOutputBuffer", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		idx := int(args[0].Int())
		if st == nil || idx < 0 || idx >= len(st.inBufs) {
			return vm.NullVal(), nil
		}
		return vm.RefVal(st.inBufs[idx]), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "releaseOutputBuffer", "(IZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st != nil {
			select {
			case st.freeIn <- args[0].Int():
			default:
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/media/MediaCodec;", "releaseOutputBuffer", "(IJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := getMC(self)
		if st != nil {
			select {
			case st.freeIn <- args[0].Int():
			default:
			}
		}
		return vm.NullVal(), nil
	})

	// VideoView standard wrapper
	getVVMP := func(vv *vm.Object) *vm.Object {
		mp := vv.GetField("_mp").Ref
		if mp == nil {
			mp = v.NewObject("Landroid/media/MediaPlayer;")
			_, _ = v.CallVirtual(mp, "<init>", "()V")
			vv.SetField("_mp", vm.RefVal(mp))
		}
		return mp
	}
	v.RegisterNative("Landroid/widget/VideoView;", "setVideoPath", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mp := getVVMP(self)
		mp.SetField("_src", args[0])
		firePrepared(mp, true)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/VideoView;", "setVideoURI", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mp := getVVMP(self)
		if len(args) > 0 {
			mp.SetField("_src", vm.RefVal(v.NewString(v.GoString(args[0].Ref))))
		}
		firePrepared(mp, true)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/VideoView;", "start", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "start", "()V")
	})
	v.RegisterNative("Landroid/widget/VideoView;", "pause", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "pause", "()V")
	})
	v.RegisterNative("Landroid/widget/VideoView;", "stopPlayback", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "stop", "()V")
	})
	v.RegisterNative("Landroid/widget/VideoView;", "seekTo", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "seekTo", "(I)V", args[0])
	})
	v.RegisterNative("Landroid/widget/VideoView;", "isPlaying", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "isPlaying", "()Z")
	})
	v.RegisterNative("Landroid/widget/VideoView;", "getDuration", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "getDuration", "()I")
	})
	v.RegisterNative("Landroid/widget/VideoView;", "getCurrentPosition", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(getVVMP(self), "getCurrentPosition", "()I")
	})
	v.RegisterNative("Landroid/widget/VideoView;", "setOnPreparedListener", "(Landroid/media/MediaPlayer$OnPreparedListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getVVMP(self).SetField("_prepListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/widget/VideoView;", "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getVVMP(self).SetField("_compListener", args[0])
		return vm.NullVal(), nil
	})
	for _, m := range []string{"setOnErrorListener", "setMediaController", "requestFocus", "resume", "suspend"} {
		v.RegisterNative("Landroid/widget/VideoView;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}

	v.RegisterNative("Landroid/media/AudioManager;", "getStreamVolume", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(7), nil })
	v.RegisterNative("Landroid/media/AudioManager;", "getStreamMaxVolume", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(15), nil })
	v.RegisterNative("Landroid/media/AudioManager;", "requestAudioFocus", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/media/AudioManager;", "abandonAudioFocus", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/media/AudioManager;", "getRingerMode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(2), nil })
}

func (e *Env) inflater(ctx *vm.Object) *vm.Object {
	if ctx == nil {
		ctx = e.TopAct
	}
	if ctx == nil {
		ctx = e.MainAct
	}
	if ctx == nil {
		ctx = e.AppObj
	}
	if ctx != nil {
		if li := ctx.GetField("_inflater").Ref; li != nil {
			return li
		}
	}
	li := e.VM.NewObject("Landroid/view/LayoutInflater;")
	if ctx != nil {
		li.SetField("mContext", vm.RefVal(ctx))
		if e.VM.IsAssignableFrom(ctx.Class, e.VM.ResolveClass("Landroid/app/Activity;")) {
			li.SetField("mPrivateFactory", vm.RefVal(ctx))
		}
		ctx.SetField("_inflater", vm.RefVal(li))
	}
	return li
}

func (e *Env) inflateLayoutByID(resID uint32) *ViewNode {
	return e.inflateWith(resID, e.inflater(nil), nil)
}

func (e *Env) inflateWith(resID uint32, li, parent *vm.Object) *ViewNode {
	if resID == 0x01090003 { // android.R.layout.simple_list_item_1
		return e.inflateSimpleListItem()
	}
	if e.ResTable == nil {
		return nil
	}
	ent, ok := e.displayResource(resID)
	if !ok || ent.StrVal == "" {
		return nil
	}
	// Only the parsed XML is shared. Constructors, listeners and view state
	// belong to a fresh hierarchy on each inflation.
	name := ent.StrVal
	if e.inflating[name] {
		return nil
	}
	xmlRoot := e.resourceXML(name)
	if xmlRoot == nil {
		return nil
	}
	e.inflating[name] = true
	defer delete(e.inflating, name)
	root := e.buildXML(xmlRoot, li, parent)
	if root != nil && parent != nil && root.Tag != "merge" {
		rAttrs := root.xmlAttrs
		if rAttrs == nil {
			rAttrs = e.expandStyledAttrs(li.GetField("mContext").Ref, xmlRoot.Attrs)
		}
		e.xmlLayoutParams(e.getViewNode(parent), root, rAttrs)
	}
	return root
}

func (e *Env) buildViewFromXML(xn *dex.XMLNode) *ViewNode {
	return e.buildXML(xn, e.inflater(nil), nil)
}
func (e *Env) buildXML(xn *dex.XMLNode, li, parent *vm.Object) *ViewNode {
	if xn.Tag == "view" { // <view class="pkg.Name"> names its class in an attribute
		if name := xn.Attrs["class"].RawValue; name != "" {
			named := *xn // the parsed tree is shared between inflations
			named.Tag = name
			xn = &named
		}
	}
	if xn.Tag == "include" {
		incAttrs := e.expandStyledAttrs(li.GetField("mContext").Ref, xn.Attrs)
		if la, ok := incAttrs["layout"]; ok && la.Data != 0 {
			if inc := e.inflateWith(la.Data, li, parent); inc != nil {
				if inc.Tag != "merge" {
					merged := make(map[string]dex.XMLAttr, len(inc.xmlAttrs)+len(incAttrs))
					for k, vAttr := range inc.xmlAttrs {
						merged[k] = vAttr
					}
					hasIncludeLayout := false
					for k, vAttr := range incAttrs {
						if strings.HasPrefix(k, "layout_") {
							merged[k] = vAttr
							hasIncludeLayout = true
						}
					}
					if idAttr, ok2 := incAttrs["id"]; ok2 && idAttr.Data != 0 && idAttr.Data != 0xffffffff {
						merged["id"] = idAttr
						inc.ResID = idAttr.Data
						inc.explicitID = true
						if e.ResTable != nil {
							if ent, ok3 := e.ResTable.ByID[idAttr.Data]; ok3 {
								inc.ResName = ent.Name
							}
						}
					}
					if visAttr, ok2 := incAttrs["visibility"]; ok2 {
						merged["visibility"] = visAttr
						switch {
						case visAttr.Data == 2 || visAttr.RawValue == "gone":
							inc.Visibility = 8
						case visAttr.Data == 1 || visAttr.RawValue == "invisible":
							inc.Visibility = 4
						default:
							inc.Visibility = 0
						}
					}
					if wAttr, ok2 := incAttrs["layout_weight"]; ok2 {
						weight := float64(int32(wAttr.Data))
						if wAttr.DataType == 4 {
							weight = float64(math.Float32frombits(wAttr.Data))
						}
						if weight >= 0 && !math.IsNaN(weight) && !math.IsInf(weight, 0) {
							inc.Weight = weight
						}
					}
					inc.xmlAttrs = merged
					if parent != nil && hasIncludeLayout {
						e.xmlLayoutParams(e.getViewNode(parent), inc, inc.xmlAttrs)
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
	case "ViewStub":
		clsDesc = "Landroid/view/ViewStub;"
	case "ViewFlipper":
		clsDesc = "Landroid/widget/ViewFlipper;"
	case "ViewAnimator":
		clsDesc = "Landroid/widget/ViewAnimator;"
	case "Space":
		clsDesc = "Landroid/widget/Space;"
	case "RadioGroup":
		clsDesc = "Landroid/widget/RadioGroup;"
	case "Switch":
		clsDesc = "Landroid/widget/Switch;"
	case "CheckBox":
		clsDesc = "Landroid/widget/CheckBox;"
	case "RadioButton":
		clsDesc = "Landroid/widget/RadioButton;"
	case "ToggleButton":
		clsDesc = "Landroid/widget/ToggleButton;"
	case "ListView":
		clsDesc = "Landroid/widget/ListView;"
	case "GridView":
		clsDesc = "Landroid/widget/GridView;"
	case "ProgressBar":
		clsDesc = "Landroid/widget/ProgressBar;"
	case "WebView":
		clsDesc = "Landroid/webkit/WebView;"
	case "SurfaceView":
		clsDesc = "Landroid/view/SurfaceView;"
	case "TextureView":
		clsDesc = "Landroid/view/TextureView;"
	case "VideoView":
		clsDesc = "Landroid/widget/VideoView;"
	default:
		if strings.Contains(xn.Tag, ".") {
			clsDesc = vm.ClassNameToDescriptor(xn.Tag)
		} else if xn.Tag != "merge" {
			for _, pkg := range []string{"widget", "webkit", "app", "view"} { // PhoneLayoutInflater's search order
				if d := "Landroid/" + pkg + "/" + xn.Tag + ";"; !e.VM.ResolveClass(d).IsStub {
					clsDesc = d
					break
				}
			}
		}
	}
	ctx := li.GetField("mContext").Ref
	effAttrs := e.expandStyledAttrs(ctx, xn.Attrs)
	var obj *vm.Object
	if xn.Tag != "merge" && (li.GetField("mFactory").Ref != nil || li.GetField("mPrivateFactory").Ref != nil) {
		attrs := e.VM.NewObjectWithData("Landroid/util/AttributeSet;", effAttrs)
		result, ex := e.callInflaterFactory(li, parent, xn.Tag, attrs)
		if ex != nil {
			e.VM.Log("[inflate] onCreateView %s: %s", xn.Tag, e.VM.FormatException(ex))
		}
		obj = result.Ref
	}
	constructed := obj != nil
	if !constructed {
		obj = e.VM.NewObject(clsDesc)
	}
	vn := e.getViewNode(obj)
	vn.Tag = xn.Tag
	vn.xmlAttrs = effAttrs
	if ctx != nil {
		obj.SetField("mContext", vm.RefVal(ctx))
	}
	if xn.Tag == "LinearLayout" {
		vn.Orientation = "horizontal"
	}
	// Invoke custom View constructor <init>(Context, AttributeSet) or <init>(Context) for DEX-defined views
	if !constructed && strings.Contains(xn.Tag, ".") {
		if m := e.VM.LookupDirectOrStatic(clsDesc, "<init>", "(Landroid/content/Context;Landroid/util/AttributeSet;)V"); m != nil {
			attrObj := e.VM.NewObjectWithData("Landroid/util/AttributeSet;", effAttrs)
			if _, exc := e.VM.ExecMethod(m, obj, []vm.Val{vm.RefVal(ctx), vm.RefVal(attrObj)}); exc != nil {
				e.VM.Log("[inflate] %s.%s: %s", m.Class.Descriptor, m.Name, e.VM.FormatException(exc))
			}
		} else if m := e.VM.LookupDirectOrStatic(clsDesc, "<init>", "(Landroid/content/Context;)V"); m != nil {
			if _, exc := e.VM.ExecMethod(m, obj, []vm.Val{vm.RefVal(ctx)}); exc != nil {
				e.VM.Log("[inflate] %s.%s: %s", m.Class.Descriptor, m.Name, e.VM.FormatException(exc))
			}
		}
	}

	if a, ok := effAttrs["tag"]; ok {
		tagStr := a.RawValue
		if tagStr == "" && a.DataType == 0x01 && e.ResTable != nil {
			if ent, ok2 := e.displayResource(a.Data); ok2 {
				tagStr = ent.StrVal
			}
		}
		if tagStr != "" {
			obj.SetField("_tag", vm.RefVal(e.VM.NewString(tagStr)))
		}
	}
	if a, ok := effAttrs["layoutDirection"]; ok && a.Data <= 1 {
		vn.direction = uint8(a.Data + 1)
	}
	if a, ok := effAttrs["id"]; ok && a.Data != 0 {
		vn.ResID = a.Data
		if e.ResTable != nil {
			if ent, ok2 := e.displayResource(a.Data); ok2 {
				vn.ResName = ent.Name
			}
		}
	}
	if a, ok := effAttrs["orientation"]; ok {
		if a.Data == 1 || a.RawValue == "vertical" {
			vn.Orientation = "vertical"
		} else {
			vn.Orientation = "horizontal"
		}
	}
	if a, ok := effAttrs["text"]; ok {
		if a.RawValue != "" {
			vn.Text = a.RawValue
		} else if a.DataType == 0x01 && e.ResTable != nil {
			if ent, ok2 := e.displayResource(a.Data); ok2 {
				vn.Text = ent.StrVal
			}
		}
	}
	if a, ok := effAttrs["textColor"]; ok {
		if a.DataType == 0x01 && e.ResTable != nil {
			if color, ok2 := e.resourceColor(a.Data); ok2 {
				vn.TextColor = dex.DecodeColor(color)
			}
		} else if a.DataType >= 0x1c && a.DataType <= 0x1f {
			vn.TextColor = dex.DecodeColor(a.Data)
		}
	}
	if a, ok := effAttrs["hint"]; ok {
		if a.RawValue != "" {
			vn.Hint = a.RawValue
		} else if a.DataType == 0x01 && e.ResTable != nil {
			if ent, ok2 := e.displayResource(a.Data); ok2 {
				vn.Hint = ent.StrVal
			}
		}
	}
	if a, ok := effAttrs["layout"]; ok && a.Data != 0 {
		vn.LayoutResID = a.Data
	}
	if a, ok := effAttrs["inflatedId"]; ok && a.Data != 0 && a.Data != 0xffffffff {
		vn.InflatedID = a.Data
	}
	if a, ok := effAttrs["background"]; ok {
		if a.DataType == 0x01 && e.ResTable != nil {
			e.setViewBackground(obj, e.resourceDrawable(a.Data))
			if ent, ok2 := e.displayResource(a.Data); ok2 {
				vn.BgResName = ent.Name
				if ent.TypeName == "color" {
					if color, ok := e.resourceColor(ent.ID); ok {
						vn.BgColor = dex.DecodeColor(color)
					}
				} else if ent.TypeName == "drawable" || ent.TypeName == "mipmap" {
					vn.BgImage = e.resolveDrawableDataURI(ent.Name)
				}
			}
		} else if a.DataType >= 0x1c && a.DataType <= 0x1f {
			vn.BgColor = dex.DecodeColor(a.Data)
			e.setViewBackground(obj, e.colorDrawable(int32(a.Data)))
		}
	}
	for _, srcAttr := range []string{"src", "srcCompat"} {
		if a, ok := effAttrs[srcAttr]; ok && a.DataType == 0x01 && e.ResTable != nil {
			obj.SetField("_drawable", vm.RefVal(e.resourceDrawable(a.Data)))
			if ent, ok2 := e.displayResource(a.Data); ok2 {
				if uri := e.resolveDrawableDataURI(ent.Name); uri != "" {
					vn.SrcImage = uri
					break
				}
			}
		}
	}
	if xn.Tag == "ViewStub" {
		vn.Visibility = 8
	}
	if a, ok := effAttrs["visibility"]; ok {
		if a.Data == 2 || a.RawValue == "gone" {
			vn.Visibility = 8
		} else if a.Data == 1 || a.RawValue == "invisible" {
			vn.Visibility = 4
		}
	}
	if a, ok := effAttrs["textStyle"]; ok && (a.Data&1) != 0 {
		vn.Bold = true
	}
	if a, ok := effAttrs["typeface"]; ok && a.Data == 3 {
		vn.Monospace = true
	}
	if a, ok := effAttrs["fillViewport"]; ok {
		fv := a.Data != 0 || strings.EqualFold(a.RawValue, "true")
		if obj.Class != nil {
			if m := e.VM.LookupVirtual(obj.Class, "setFillViewport", "(Z)V"); m != nil {
				_, _ = e.VM.ExecMethod(m, obj, []vm.Val{vm.BoolVal(fv)})
			} else {
				obj.SetField("_fillViewport", vm.BoolVal(fv))
			}
		} else {
			obj.SetField("_fillViewport", vm.BoolVal(fv))
		}
	}
	if a, ok := effAttrs["layout_weight"]; ok && a.Data != 0 {
		weight := float64(a.Data)
		if a.DataType == 4 {
			weight = float64(math.Float32frombits(a.Data))
		}
		if weight > 0 && !math.IsInf(weight, 0) {
			vn.Weight = weight
		}
	}

	if len(effAttrs) > 0 {
		e.readInsets(effAttrs, "padding", obj, paddingKeys)
		if n, ok := e.dimension(effAttrs["textSize"]); ok {
			vn.TextSizeSp = n / displayDensity
		}
	}
	// A merge tag contributes no container. The destination supplies the
	// Factory2 parent and the LayoutParams type for each child.
	effective := vn
	if xn.Tag == "merge" && parent != nil {
		effective = e.getViewNode(parent)
	}
	for _, ch := range xn.Children {
		cv := e.buildXML(ch, li, effective.Obj)
		if cv == nil {
			continue
		}
		if cv.Tag == "merge" {
			for _, mch := range cv.Children {
				if mch != nil {
					mch.Parent = nil
					e.attachChildView(vn, mch)
				}
			}
			continue
		}
		cAttrs := cv.xmlAttrs
		if cAttrs == nil {
			cAttrs = e.expandStyledAttrs(ctx, ch.Attrs)
		}
		e.xmlLayoutParams(effective, cv, cAttrs)
		e.attachChildView(vn, cv)
	}
	if constructed || strings.Contains(xn.Tag, ".") {
		if m := e.VM.LookupVirtual(obj.Class, "onFinishInflate", "()V"); m != nil {
			if _, exc := e.VM.ExecMethod(m, obj, nil); exc != nil {
				e.VM.Log("[inflate] %s.%s: %s", m.Class.Descriptor, m.Name, e.VM.FormatException(exc))
			}
		}
	}
	return vn
}

func (e *Env) attachChildView(p, cv *ViewNode) {
	if p == nil || cv == nil {
		return
	}
	if p.Obj != nil && p.Obj.Class != nil && cv.Obj != nil {
		if m := e.VM.LookupVirtual(p.Obj.Class, "addView", "(Landroid/view/View;ILandroid/view/ViewGroup$LayoutParams;)V"); m != nil && m.Native == nil {
			lp := cv.Obj.GetField("_lp").Ref
			if lp == nil {
				lp = e.layoutParamsForGroup(p)
			}
			if lp == nil {
				lp = e.VM.NewObject("Landroid/view/ViewGroup$LayoutParams;")
				lp.SetField("width", vm.IntVal(-1))
				lp.SetField("height", vm.IntVal(-2))
			}
			if _, exc := e.VM.ExecMethod(m, p.Obj, []vm.Val{vm.RefVal(cv.Obj), vm.IntVal(-1), vm.RefVal(lp)}); exc != nil {
				e.VM.Log("[inflate] %s.%s: %s", m.Class.Descriptor, m.Name, e.VM.FormatException(exc))
			}
		}
	}
	// Walk up cv's ancestor chain to ensure cv (or its wrapper container like TextInputLayout.inputFrame)
	// is actually attached under p.
	top := cv
	for hops := 0; hops < 16 && top.Parent != nil; hops++ {
		if top.Parent == p {
			return
		}
		top = top.Parent
	}
	if top != p {
		top.Parent = p
		for _, existing := range p.Children {
			if existing == top {
				return
			}
		}
		p.Children = append(p.Children, top)
		e.adoptChildFocus(top)
		e.childChanged(p, top, true)
	}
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

func (ds *DialogState) collectInputs(root *ViewNode) {
	ds.InputView = nil
	ds.inputs = nil
	var collect func(*ViewNode)
	collect = func(n *ViewNode) {
		if n == nil || n.Visibility != 0 {
			return
		}
		if n.Tag == "EditText" {
			if ds.InputView == nil {
				ds.InputView = n
			}
			ds.inputs = append(ds.inputs, n)
			return
		}
		for _, ch := range n.Children {
			collect(ch)
		}
	}
	collect(root)
}

// resolveDrawableDataURI resolves an Android drawable/mipmap resource name to a cached
// data:image/*;base64 URI from the APK's res/ entries (png/webp/jpg).
func (e *Env) resolveDrawableDataURI(resName string) string {
	if resName == "" || len(e.APKFiles) == 0 {
		return ""
	}
	night := e.displayDark()
	key := resName
	if night {
		key = "night/" + resName
	}
	if e.drawableURICache != nil {
		if cached, ok := e.drawableURICache[key]; ok {
			return cached
		}
	}
	bestScore := -1
	var bestBytes []byte
	var bestMime string
	for p, raw := range e.APKFiles {
		if len(raw) == 0 || len(raw) > 256*1024 {
			continue
		}
		if !strings.HasPrefix(p, "res/drawable") && !strings.HasPrefix(p, "res/mipmap") {
			continue
		}
		slash := strings.LastIndexByte(p, '/')
		if slash < 0 {
			continue
		}
		fname := p[slash+1:]
		dot := strings.LastIndexByte(fname, '.')
		if dot <= 0 {
			continue
		}
		base := fname[:dot]
		if base != resName {
			continue
		}
		ext := strings.ToLower(fname[dot+1:])
		var mime string
		switch ext {
		case "png":
			mime = "image/png"
		case "webp":
			mime = "image/webp"
		case "jpg", "jpeg":
			mime = "image/jpeg"
		default:
			continue
		}
		score := 1
		switch {
		case strings.Contains(p, "xxhdpi"):
			score = 5
		case strings.Contains(p, "xhdpi"):
			score = 4
		case strings.Contains(p, "xxxhdpi"):
			score = 3
		case strings.Contains(p, "hdpi"):
			score = 2
		}
		qualifiers := p[:slash] + "-"
		if strings.Contains(qualifiers, "-night-") {
			if !night {
				continue
			}
			score += 8
		} else if strings.Contains(qualifiers, "-notnight-") {
			if night {
				continue
			}
			score += 8
		}
		if score > bestScore {
			bestScore = score
			bestBytes = raw
			bestMime = mime
		}
	}
	uri := ""
	if len(bestBytes) > 0 && bestMime != "" {
		uri = "data:" + bestMime + ";base64," + base64.StdEncoding.EncodeToString(bestBytes)
	}
	if e.drawableURICache == nil {
		e.drawableURICache = make(map[string]string)
	}
	e.drawableURICache[key] = uri
	return uri
}

// ExportUI exports the live Android view hierarchy, active dialog, and fullscreen overlay as JSON.
func (e *Env) ExportUI() *UISnapshot {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	var walk func(*ViewNode, *viewportClip) *UINodeSnap
	walk = func(n *ViewNode, inherited *viewportClip) *UINodeSnap {
		if n == nil {
			return nil
		}
		sn := &UINodeSnap{
			Layout:      n.layoutStyle(),
			ID:          n.ID,
			ResID:       n.ResID,
			ResName:     n.ResName,
			Tag:         n.Tag,
			Orientation: n.Orientation,
			Text:        n.Text,
			Hint:        n.Hint,
			TextColor:   n.TextColor,
			BgColor:     e.viewBackgroundColor(n),
			BgResName:   n.BgResName,
			BgImage:     n.BgImage,
			SrcImage:    n.SrcImage,
			TextSize:    n.TextSizeSp,
			Bold:        n.Bold,
			Monospace:   n.Monospace,
			Visibility:  n.Visibility,
			Enabled:     n.Enabled,
			Clickable:   n.handlesClick() || n.listItemClickable(),
			Weight:      n.Weight,
			WebURL:      n.WebURL,
			WebHTML:     n.WebHTML,
			WebRevision: n.webRevision,
			WebHandled:  n.webIntercepted,
		}
		if len(n.webBindings) > 0 && n.Obj != e.ActiveWebView {
			sn.WebBridge = &e.webViewSnapshot(n).UIWebBridge
		}
		sn.RowToken = n.inputRowToken()
		if t := n.transform; t != nil && *t != (viewTransform{1, 0, 0}) {
			transform := *t
			sn.Transform = &transform
		}
		w, h, sx, sy, placed := n.guestViewport()
		clipDescendants := inherited != nil || n.verticalScroll
		if !placed && inherited != nil && len(n.Children) > 0 && n.Obj != nil {
			_, _, w, h = n.guestFrame()
			sx, sy = n.Obj.GetField("_scrollX").Int(), n.Obj.GetField("_scrollY").Int()
			placed = w > 0 && h > 0
		}
		var clip viewportClip
		if placed {
			sn.Viewport = &[2]int32{w, h}
			sn.Scrollable = n.enabledScroll()
			clip = n.scrollViewportClip(w, h)
			if inherited != nil {
				clip = clip.intersect(*inherited)
			}
		}
		for _, ch := range n.Children {
			if !placed || ch.Visibility == 8 && !clipDescendants {
				sn.Children = append(sn.Children, walk(ch, nil))
				continue
			}
			if ch.Obj == nil || ch.Visibility == 8 {
				continue
			}
			x, y, cw, chh := ch.guestFrame()
			x -= sx
			y -= sy
			frame := viewportClip{x, y, x + cw, y + chh}
			visible := clip.intersect(frame)
			if visible.empty() {
				continue
			}
			var childClip *viewportClip
			if clipDescendants {
				local := visible.shift(-x, -y)
				childClip = &local
			}
			child := walk(ch, childClip)
			child.Frame = &[4]int32{x, y, cw, chh}
			if clipDescendants && visible != frame {
				child.Clip = &[4]int32{visible.left - x, visible.top - y, x + cw - visible.right, y + chh - visible.bottom}
			}
			sn.Children = append(sn.Children, child)
		}
		return sn
	}
	snap := &UISnapshot{
		DarkMode:      e.displayDark(),
		ScrollPending: len(e.scrollPending) > 0 || len(e.propertyRuns) > 0 || len(e.animationTasks) > 0,
		Root:          walk(e.RootView, nil),
		CanGoBack:     e.canGoBackActivity(),
		Toast:         e.LastToast,
	}
	if e.ActiveDialog != nil {
		ds := e.ActiveDialog
		dl := &UIDialogSnap{
			DialogID: ds.id,
			Title:    ds.Title,
			Message:  ds.Message,
			HasInput: ds.InputView != nil,
		}
		if ds.InputView != nil {
			dl.Hint = ds.InputView.Hint
			dl.InitialText = ds.InputView.Text
			dl.Multiline = strings.Contains(ds.Title, "粘贴") || strings.Contains(strings.ToLower(ds.Title), "paste")
			for _, field := range ds.inputs {
				var flags int32
				if field.Obj != nil {
					flags = field.Obj.GetField("_inputType").Int()
				}
				// Text password, web password, and numeric password.
				variation := flags & 0xfff
				secure := variation == 0x81 || variation == 0xe1 || variation == 0x12
				dl.Inputs = append(dl.Inputs, UIDialogInput{Hint: field.Hint, InitialText: field.Text, Secure: secure, Multiline: !secure && (flags&0x20000 != 0 || (len(ds.inputs) == 1 && dl.Multiline))})
			}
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
			style := ""
			switch a.Which {
			case -1:
				style = "default"
			case -2:
				style = "cancel"
			case -3:
				style = "neutral"
			}
			dl.ActionStyles = append(dl.ActionStyles, style)
		}
		snap.Dialog = dl
	}
	if pa := e.PresentedActivity; pa != nil && (pa.VideoURL != "" || pa.WebURL != "" || pa.WebHTML != "" || len(pa.Texts) > 0) {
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
		if e.ActiveWebView != nil {
			if n, ok := e.ActiveWebView.Data.(*ViewNode); ok && n != nil {
				snap.WebView = e.webViewSnapshot(n)
			}
		}
		if snap.WebView == nil {
			snap.WebView = &UIWebViewSnap{
				URL:         e.ActiveWebURL,
				HTML:        e.ActiveWebHTML,
				UIWebBridge: UIWebBridge{UserAgent: "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"},
			}
			e.snapshotInterfaces(snap.WebView, e.WebJSInterfaces)
		}
	}
	if snap.Root != nil && e.activityHasOptionsMenuLocked() {
		e.injectOverflowMenuButton(snap.Root)
	}
	return snap
}

const syntheticOverflowMenuID = uint64(0x7fffffff00000001)

func (e *Env) collectVisibleOptionsMenuItemsLocked() []*vm.Object {
	act := e.TopAct
	if act == nil || act.Class == nil {
		return nil
	}
	m := e.VM.LookupVirtual(act.Class, "onCreateOptionsMenu", "(Landroid/view/Menu;)Z")
	if m == nil || m.Code == nil {
		return nil
	}
	menuObj := e.VM.NewObject("Landroid/view/Menu;")
	_, exc1 := e.VM.CallVirtual(act, "onCreateOptionsMenu", "(Landroid/view/Menu;)Z", vm.RefVal(menuObj))
	if exc1 != nil {
		return nil
	}
	_, _ = e.VM.CallVirtual(act, "onPrepareOptionsMenu", "(Landroid/view/Menu;)Z", vm.RefVal(menuObj))
	md, _ := menuObj.Data.(*menuData)
	if md == nil || len(md.items) == 0 {
		return nil
	}
	var out []*vm.Object
	for _, it := range md.items {
		if it == nil {
			continue
		}
		if d, ok := it.Data.(*menuItemData); ok && d != nil && d.visible && strings.TrimSpace(d.title) != "" {
			out = append(out, it)
		}
	}
	return out
}

func (e *Env) activityHasOptionsMenuLocked() bool {
	act := e.TopAct
	if act == nil || act.Class == nil {
		return false
	}
	if e.optionsMenuGen == 0 {
		e.optionsMenuGen = 1
	}
	if e.optionsMenuAct == act && e.optionsMenuChecked == e.optionsMenuGen {
		return e.optionsMenuAvailable
	}
	e.optionsMenuAct = act
	e.optionsMenuChecked = e.optionsMenuGen
	e.optionsMenuAvailable = len(e.collectVisibleOptionsMenuItemsLocked()) > 0
	return e.optionsMenuAvailable
}

func (e *Env) injectOverflowMenuButton(root *UINodeSnap) {
	var toolbar *UINodeSnap
	var findToolbar func(n *UINodeSnap)
	findToolbar = func(n *UINodeSnap) {
		if n == nil || n.Visibility == 8 || toolbar != nil {
			return
		}
		if strings.HasSuffix(n.Tag, "Toolbar") {
			toolbar = n
			return
		}
		for _, c := range n.Children {
			findToolbar(c)
		}
	}
	findToolbar(root)
	target := toolbar
	if target == nil {
		target = root
	}
	for _, c := range target.Children {
		if c != nil && c.ID == syntheticOverflowMenuID {
			return
		}
	}
	tbW := e.SurfaceWidth
	tbH := int32(154)
	if target.Frame != nil && target.Frame[2] > 0 {
		tbW = target.Frame[2]
		if target.Frame[3] > 0 && target != root {
			tbH = target.Frame[3]
		}
	} else if target.Viewport != nil && target.Viewport[0] > 0 {
		tbW = target.Viewport[0]
	}
	if tbW <= 0 {
		tbW = 760
	}
	btnW, btnH := int32(96), min(int32(112), max(int32(72), tbH-20))
	btnX := max(int32(0), tbW-btnW-12)
	btnY := max(int32(0), (tbH-btnH)/2)
	fg := "#1e293b"
	if e.displayDark() {
		fg = "#e2e8f0"
	}
	target.Children = append(target.Children, &UINodeSnap{
		ID:        syntheticOverflowMenuID,
		ResName:   "action_overflow_menu",
		Tag:       "Button",
		Text:      "⋮",
		TextColor: fg,
		TextSize:  18,
		Bold:      true,
		Enabled:   true,
		Clickable: true,
		Frame:     &[4]int32{btnX, btnY, btnW, btnH},
	})
}

func (e *Env) openOptionsMenuDialogLocked() bool {
	act := e.TopAct
	items := e.collectVisibleOptionsMenuItemsLocked()
	if act == nil || len(items) == 0 {
		return false
	}
	actions := make([]DialogAction, 0, len(items)+1)
	for i, it := range items {
		d, _ := it.Data.(*menuItemData)
		actions = append(actions, DialogAction{
			Label: d.title,
			Which: int32(i),
		})
	}
	actions = append(actions, DialogAction{
		Label: "Cancel",
		Which: -2,
	})
	e.showDialog(&DialogState{
		Title:   "Menu",
		Actions: actions,
		onAction: func(which int32) {
			if which < 0 || int(which) >= len(items) {
				return
			}
			chosen := items[int(which)]
			if d, ok := chosen.Data.(*menuItemData); ok && d != nil && d.listener != nil {
				handled, exc := e.VM.CallVirtual(d.listener, "onMenuItemClick", "(Landroid/view/MenuItem;)Z", vm.RefVal(chosen))
				if exc != nil {
					e.VM.Log("[menu] onMenuItemClick exc: %s", e.VM.FormatException(exc))
					return
				}
				if handled.Bool() {
					return
				}
			}
			if _, exc := e.VM.CallVirtual(act, "onOptionsItemSelected", "(Landroid/view/MenuItem;)Z", vm.RefVal(chosen)); exc != nil {
				e.VM.Log("[menu] onOptionsItemSelected exc: %s", e.VM.FormatException(exc))
			}
		},
	})
	return true
}

// Cache getters per document. Exporting a sibling must not invoke them again.
func (e *Env) webViewSnapshot(n *ViewNode) *UIWebViewSnap {
	if n.webSnapshot != nil {
		return n.webSnapshot
	}
	ua := n.webUserAgent
	if ua == "" {
		ua = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
	}
	wv := &UIWebViewSnap{
		URL:         n.WebURL,
		HTML:        n.WebHTML,
		ViewID:      n.ID,
		WebRevision: n.webRevision,
		WebHandled:  n.webIntercepted,
		UIWebBridge: UIWebBridge{UserAgent: ua},
	}
	n.webSnapshot = wv
	e.snapshotInterfaces(wv, n.webBindings)
	return wv
}

func (e *Env) snapshotInterfaces(wv *UIWebViewSnap, interfaces map[string]*vm.Object) {
	if len(interfaces) == 0 {
		return
	}
	wv.JSSyncValues = make(map[string]map[string]any, len(interfaces))
	for k, obj := range interfaces {
		wv.JSInterfaces = append(wv.JSInterfaces, k)
		if obj != nil && obj.Class != nil {
			vals := map[string]any{}
			for cur := obj.Class; cur != nil; cur = cur.Super {
				for _, m := range cur.MethodList {
					if len(m.Params) != 0 || m.ReturnType == "V" {
						continue
					}
					if !webInterfaceMethod(m) {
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
	slices.Sort(wv.JSInterfaces)
}

// InterceptWebRequest invokes the active WebViewClient.shouldInterceptRequest(webView, req)
// so virtual app origins (e.g. http://tauri.localhost/...) serve real guest assets and IPC.
func (e *Env) InterceptWebRequest(targetURL, method string, headers map[string]string, body []byte, mainFrame bool) (status int, mime string, respHeaders map[string]string, data []byte, handled bool) {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	return e.interceptWebRequest(e.ActiveWebView, e.ActiveWebClient, targetURL, method, headers, mainFrame, true)
}

// InterceptWebResource binds a document's async requests to its original
// WebView. A navigation or destroy invalidates the previous revision.
func (e *Env) InterceptWebResource(id, revision uint64, targetURL, method string, headers map[string]string) (int, string, map[string]string, []byte, bool) {
	return e.InterceptWebResourceWithCredentials(id, revision, targetURL, method, headers, true)
}

// InterceptWebResourceWithCredentials excludes automatic cookies when the
// document requests credential-free interception.
func (e *Env) InterceptWebResourceWithCredentials(id, revision uint64, targetURL, method string, headers map[string]string, allowCookies bool) (int, string, map[string]string, []byte, bool) {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	n := findNodeByID(e.RootView, id)
	if n == nil && e.ActiveWebView != nil {
		if active, ok := e.ActiveWebView.Data.(*ViewNode); ok && active != nil && active.ID == id {
			n = active
		}
	}
	if n == nil || n.Obj == nil || !n.webIntercepted || revision == 0 || n.webNavigation != revision || n.webRevision != revision {
		return 0, "", nil, nil, false
	}
	client := n.Obj.GetField("_wvc").Ref
	st, mime, hdrs, data, ok := e.interceptWebRequest(n.Obj, client, targetURL, method, headers, false, allowCookies)
	if n.webNavigation != revision || n.Obj.GetField("_wvc").Ref != client {
		return 0, "", nil, nil, false
	}
	return st, mime, hdrs, data, ok
}

func (e *Env) interceptWebRequest(view, client *vm.Object, targetURL, method string, headers map[string]string, mainFrame, allowCookies bool) (status int, mime string, respHeaders map[string]string, data []byte, handled bool) {
	if client == nil || view == nil {
		return 0, "", nil, nil, false
	}
	if method == "" {
		method = "GET"
	}
	node, _ := view.Data.(*ViewNode)
	canUseCookies := allowCookies && e.webRequestCookiesAllowed(node, targetURL, mainFrame)
	var cookieLines []string
	if canUseCookies {
		navigation := node.webNavigation
		defer func() {
			if !node.webDestroyed && node.webNavigation == navigation && view.GetField("_wvc").Ref == client &&
				e.webRequestCookiesAllowed(node, targetURL, mainFrame) {
				for _, line := range cookieLines {
					e.webCookies.SetLine(targetURL, line)
				}
			}
		}()
	}
	req := e.VM.NewObject("Landroid/webkit/WebResourceRequest;")
	uriObj := e.VM.NewObjectWithData("Landroid/net/Uri;", targetURL)
	req.SetField("url", vm.RefVal(uriObj))
	req.SetField("method", vm.RefVal(e.VM.NewString(method)))
	req.SetField("mainFrame", vm.BoolVal(mainFrame))
	hm := &javaMap{}
	for k, val := range headers {
		if name := strings.TrimSpace(k); !strings.EqualFold(name, "Cookie") && !strings.EqualFold(name, "Cookie2") {
			hm.put(e.VM, e.VM.NewString(k), e.VM.NewString(val))
		}
	}
	if canUseCookies {
		if header := e.webCookies.Header(targetURL); header != "" {
			hm.put(e.VM, e.VM.NewString("Cookie"), e.VM.NewString(header))
		}
	}
	req.SetField("headers", vm.RefVal(e.VM.NewObjectWithData("Ljava/util/HashMap;", hm)))

	res, exc := e.VM.CallVirtual(client, "shouldInterceptRequest",
		"(Landroid/webkit/WebView;Landroid/webkit/WebResourceRequest;)Landroid/webkit/WebResourceResponse;",
		vm.RefVal(view), vm.RefVal(req))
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
	if charset := canonicalCharset(e.VM.GoString(res.Ref.GetField("encoding").Ref)); charset != "" && mime != "" && !strings.Contains(strings.ToLower(mime), "charset=") {
		mime += "; charset=" + charset
	}
	respHeaders = make(map[string]string)
	var responseCookieLines []string
	if hdrObj := res.Ref.GetField("headers").Ref; hdrObj != nil {
		if m, ok := hdrObj.Data.(*javaMap); ok && m != nil {
			m.mu.RLock()
			entries := slices.Clone(m.entries)
			m.mu.RUnlock()
			for _, ent := range entries {
				key, value := e.VM.GoString(ent.key), e.VM.GoString(ent.val)
				switch name := strings.ToLower(strings.TrimSpace(key)); name {
				case "set-cookie":
					responseCookieLines = append(responseCookieLines, value)
				case "set-cookie2":
					// Obsolete versioned cookies must also stay out of host responses.
				default:
					respHeaders[key] = value
				}
			}
		}
	}
	if isObj := res.Ref.GetField("data").Ref; isObj != nil {
		defer e.VM.CallVirtual(isObj, "close", "()V")
		if st, ok := isObj.Data.(*ioInStream); ok && st != nil && st.r != nil {
			var err error
			data, err = io.ReadAll(io.LimitReader(st.r, maxWebAssetBytes+1))
			if err != nil || len(data) > maxWebAssetBytes {
				return 500, "", nil, nil, true
			}
		} else {
			buf := e.VM.NewArray("[B", 16384)
			for {
				n, rExc := e.VM.CallVirtual(isObj, "read", "([B)I", vm.RefVal(buf))
				count := int(n.Int())
				if rExc != nil || count < -1 || count > len(buf.Bytes()) || len(data)+count > maxWebAssetBytes {
					return 500, "", nil, nil, true
				}
				if count <= 0 {
					break
				}
				data = append(data, buf.Bytes()[:count]...)
			}
		}
	}
	cookieLines = responseCookieLines
	return status, mime, respHeaders, data, true
}

func webInterfaceMethod(m *vm.Method) bool {
	return (m.Native != nil || m.AccessFlags&1 != 0) && slices.Contains(m.Annotations, "Landroid/webkit/JavascriptInterface;")
}

func (e *Env) webDocument(id, revision uint64) *ViewNode {
	n := findNodeByID(e.RootView, id)
	if n == nil && e.RootView == nil && e.ActiveWebView != nil {
		n, _ = e.ActiveWebView.Data.(*ViewNode)
	}
	if n != nil && n.ID == id && revision != 0 && n.webRevision == revision && !n.webDestroyed {
		return n
	}
	return nil
}

// CallDocumentInterface rejects queued calls from a detached document.
func (e *Env) CallDocumentInterface(id, revision uint64, iface, method string, args []string) (string, error) {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	if n := e.webDocument(id, revision); n != nil {
		return e.callWebInterface(n.webBindings[iface], iface, method, args)
	}
	return "", fmt.Errorf("WebView document has changed")
}

// CallWebJSInterface invokes a @JavascriptInterface method exposed on WebView (e.g. ipc.postMessage).
func (e *Env) CallWebJSInterface(iface, method string, args []string) (string, error) {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	return e.callWebInterface(e.WebJSInterfaces[iface], iface, method, args)
}

func (e *Env) callWebInterface(obj *vm.Object, iface, method string, args []string) (string, error) {
	if obj == nil {
		return "", fmt.Errorf("JS interface %q not registered", iface)
	}
	var target *vm.Method
	for cur := obj.Class; cur != nil && target == nil; cur = cur.Super {
		for _, m := range cur.MethodList {
			if m.Name == method && len(m.Params) == len(args) && webInterfaceMethod(m) {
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

func (e *Env) fireTextWatchers(vn *ViewNode, prev, next string) {
	if vn == nil || len(vn.TextWatchers) == 0 {
		return
	}
	watchers := append([]*vm.Object(nil), vn.TextWatchers...)
	prevObj := e.VM.NewString(prev)
	nextObj := e.VM.NewString(next)
	editable := e.VM.NewObjectWithData("Landroid/text/SpannableStringBuilder;", vn)
	for _, w := range watchers {
		if w == nil {
			continue
		}
		_, _ = e.VM.CallVirtual(w, "beforeTextChanged", "(Ljava/lang/CharSequence;III)V",
			vm.RefVal(prevObj), vm.IntVal(0), vm.IntVal(int32(len(prev))), vm.IntVal(int32(len(next))))
		_, _ = e.VM.CallVirtual(w, "onTextChanged", "(Ljava/lang/CharSequence;III)V",
			vm.RefVal(nextObj), vm.IntVal(0), vm.IntVal(int32(len(prev))), vm.IntVal(int32(len(next))))
		_, _ = e.VM.CallVirtual(w, "afterTextChanged", "(Landroid/text/Editable;)V", vm.RefVal(editable))
	}
}

func (e *Env) SetViewText(viewID uint64, text string) bool {
	return e.setViewText(viewID, text, 0, false)
}

// SetViewTextWithRowToken rejects delayed input for a recycled row.
func (e *Env) SetViewTextWithRowToken(viewID uint64, text string, token uint64) bool {
	return e.setViewText(viewID, text, token, true)
}

// The host can synchronously publish this frame before the input RPC
// returns. Measure updated children before exposing their new content.
func (e *Env) publishInputFrame() {
	if e.OnUIUpdate != nil {
		e.LayoutIfNeeded()
		e.OnUIUpdate()
	}
}

func (e *Env) setViewText(viewID uint64, text string, token uint64, checkRowToken bool) bool {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	vn := findNodeByID(e.RootView, viewID)
	if vn == nil || !vn.visibleWithinVerticalScroll() || checkRowToken && !validRowToken(vn.containingInputRow(), token) {
		return false
	}
	prev := vn.Text
	vn.Text = text
	e.fireTextWatchers(vn, prev, text)
	e.VM.DrainQueues(1000)
	e.publishInputFrame()
	return true
}

func (e *Env) TapView(viewID uint64) bool {
	return e.tapView(viewID, 0, false)
}

// TapViewWithRowToken rejects stale input after a list has recycled a View.
func (e *Env) TapViewWithRowToken(viewID, token uint64) bool {
	return e.tapView(viewID, token, true)
}

func (n *ViewNode) handlesClick() bool {
	return n.Clickable || (n.OnClick != nil && !n.clickDisabled)
}

func (e *Env) tapView(viewID, token uint64, checkRowToken bool) bool {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	if viewID == syntheticOverflowMenuID {
		if !e.openOptionsMenuDialogLocked() {
			return false
		}
		e.publishInputFrame()
		return true
	}
	n := findNodeByID(e.RootView, viewID)
	if n == nil || !n.Enabled || !n.visibleWithinVerticalScroll() {
		return false
	}
	if checkRowToken && !validRowToken(n.containingInputRow(), token) {
		return false
	}

	var exc *vm.Object
	if n.handlesClick() {
		_, exc = e.VM.CallVirtual(n.Obj, "performClick", "()Z")
	} else if row := n.containingListRow(); row != nil {
		var tapped bool
		tapped, exc = e.tapListItem(row)
		if !tapped && exc == nil {
			return false
		}
	} else {
		return false
	}
	if exc != nil {
		e.VM.Log("[ui] onClick exc: %s", e.VM.FormatException(exc))
	}
	e.VM.DrainQueues(2000)
	e.publishInputFrame()
	return true
}

func (e *Env) TapDialogAction(idx int, inputText string) bool {
	return e.SubmitDialog(0, idx, []string{inputText})
}

// SubmitDialog verifies the presentation before delivering edits and the action.
func (e *Env) SubmitDialog(id uint64, idx int, values []string) bool {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	ds := e.ActiveDialog
	if ds == nil || (id != 0 && id != ds.id) || idx < 0 || idx >= len(ds.Actions) {
		return false
	}
	act := ds.Actions[idx]
	e.ActiveDialog = nil
	for i, field := range ds.inputs {
		if i >= len(values) {
			break
		}
		if prev := field.Text; prev != values[i] {
			field.Text = values[i]
			e.fireTextWatchers(field, prev, field.Text)
		}
	}
	if len(ds.inputs) == 0 && ds.InputView != nil && len(values) > 0 {
		ds.InputView.Text = values[0]
	}
	if ds.onAction != nil {
		ds.onAction(act.Which)
	} else if act.ViewNode != nil && act.ViewNode.Obj != nil {
		if act.ViewNode.OnClick != nil {
			_, exc := e.VM.CallVirtual(act.ViewNode.OnClick, "onClick", "(Landroid/view/View;)V", vm.RefVal(act.ViewNode.Obj))
			if exc != nil {
				e.VM.Log("[ui] dialog view onClick exc: %s", e.VM.FormatException(exc))
			}
		} else {
			_, _ = e.VM.CallVirtual(act.ViewNode.Obj, "performClick", "()Z")
		}
	} else if act.Listener != nil {
		_, exc := e.VM.CallVirtual(act.Listener, "onClick", "(Landroid/content/DialogInterface;I)V",
			vm.RefVal(ds.DialogObj), vm.IntVal(act.Which))
		if exc != nil {
			e.VM.Log("[ui] dialog onClick exc: %s", e.VM.FormatException(exc))
		}
	}
	if ds.DialogObj != nil && ds.DialogObj.GetField("_showing").Bool() && e.ActiveDialog != ds {
		_, _ = e.VM.CallVirtual(ds.DialogObj, "dismiss", "()V")
	}
	e.VM.DrainQueues(2000)
	e.publishInputFrame()
	return true
}

func (e *Env) NotifyVideoEnded() {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	pa := e.PresentedActivity
	if pa == nil || pa.VideoEnded {
		return
	}
	pa.VideoEnded = true
	if mp := pa.MediaPlayer; mp != nil {
		mp.SetField("_playing", vm.BoolVal(false))
		if l := mp.GetField("_compListener").Ref; l != nil {
			_, _ = e.VM.CallVirtual(l, "onCompletion", "(Landroid/media/MediaPlayer;)V", vm.RefVal(mp))
		}
	}
	e.VM.DrainQueues(2000)
	e.publishInputFrame()
}

func (e *Env) DismissPresentedActivity() {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	pa := e.PresentedActivity
	if pa == nil {
		return
	}
	if pa.ActivityObj != nil && pa.ActivityObj == e.TopAct && e.canGoBackActivity() {
		e.finishActivity(pa.ActivityObj)
		e.VM.DrainQueues(2000)
		return
	}
	e.PresentedActivity = nil
	e.publishInputFrame()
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
