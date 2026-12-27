package frameworks

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type CGColorVal struct {
	R, G, B, A float64
}

func (c CGColorVal) CSS() string {
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", int(c.R*255), int(c.G*255), int(c.B*255), c.A)
}

type UIFontVal struct {
	Name   string
	Size   float64
	Weight float64
}

type UIActionTarget struct {
	Target uint64
	Action string
	Events uint64
}

type UIViewNode struct {
	textField       *textFieldData
	table           *tableView
	scroll          *scrollView
	cell            *tableCell
	stack           *stackLayout
	constraints     []*layoutConstraint
	layout          *layoutCache
	safeGuide       uint64
	disableMask     bool
	preferred       [2]float64
	contentLayout   viewLayoutContent
	lastSafeInsets  scrollInsets
	hasSafeInsets   bool
	Ptr             uint64
	ClassName       string
	Frame           [4]float64 // x, y, w, h
	Bounds          [4]float64
	Hidden          bool
	Alpha           float64
	BgColor         *CGColorVal
	TintColor       *CGColorVal
	CornerRadius    float64
	BorderWidth     float64
	BorderColor     *CGColorVal
	Tag             int64
	Superview       uint64
	OwnerVC         uint64
	Subviews        []uint64
	Layer           uint64
	UserInteraction bool

	crossConstraints int

	// Control / specific widget fields
	Text            string
	Placeholder     string
	TextColor       *CGColorVal
	Font            *UIFontVal
	TextAlign       int64
	NumLines        int64
	Editable        bool
	Enabled         bool
	Selected        bool
	Segments        []string
	SelectedSegment int64
	Targets         []UIActionTarget
	VideoURL        string
	WebURL          string
	WebHTML         string
	WebRevision     uint64
	WebBaseURL      string
	ImageName       string
	transform       *affineTransform
}

type UIVCData struct {
	View                uint64
	Title               string
	NavVC               uint64
	TabVC               uint64
	tab                 *tabControllerData
	tabBarItem          uint64
	hidesBottomBar      bool
	PresentedVC         uint64
	Presenting          uint64
	Children            []uint64
	ViewLoaded          bool
	loadingView         bool
	nibName             string
	nibBundle           uint64
	storyboard          uint64
	segues              []uint64
	viewExternals       uint64 // objects the view's nib refers to by name
	Appeared            bool
	navigationBar       uint64
	navigationItem      uint64
	navigationBarHidden  bool
	navBarOpaque         bool
	additionalSafeInsets scrollInsets
	modalStyle           *int64
	presentationBase    uint64
	presentationMedia   presentationState
	// AlertController fields
	AlertTitle   string
	AlertMessage string
	AlertActions []uint64
	AlertFields  []uint64
}

type UIAlertActionData struct {
	Disabled bool
	Title    string
	Style    int64
	Handler  uint64
	HostFn   func()
}

// UISnapshotNode is exported as JSON to render the live iOS view hierarchy in the browser DOM.
type UISnapshotNode struct {
	Scroll          *scrollSnapshot   `json:"scroll,omitempty"`
	Collection      bool              `json:"collection,omitempty"`
	TableHorizontal bool              `json:"tableHorizontal,omitempty"`
	TableHeight     *float64          `json:"tableHeight,omitempty"`
	TableOffset     float64           `json:"tableOffset,omitempty"`
	TableRow        uint64            `json:"tableRow,omitempty"`
	ID              string            `json:"id"`
	Ptr             uint64            `json:"ptr"`
	Class           string            `json:"class"`
	X               float64           `json:"x"`
	Y               float64           `json:"y"`
	W               float64           `json:"w"`
	H               float64           `json:"h"`
	Transform       *affineTransform  `json:"transform,omitempty"`
	TouchEvents     bool              `json:"touchEvents,omitempty"`
	Hidden          bool              `json:"hidden,omitempty"`
	Alpha           float64           `json:"alpha"`
	BgColor         string            `json:"bgColor,omitempty"`
	TextColor       string            `json:"textColor,omitempty"`
	BorderColor     string            `json:"borderColor,omitempty"`
	BorderWidth     float64           `json:"borderWidth,omitempty"`
	CornerRadius    float64           `json:"cornerRadius,omitempty"`
	FontSize        float64           `json:"fontSize,omitempty"`
	FontWeight      float64           `json:"fontWeight,omitempty"`
	Text            string            `json:"text,omitempty"`
	Placeholder     string            `json:"placeholder,omitempty"`
	TextAlign       int64             `json:"textAlign,omitempty"`
	NumLines        int64             `json:"numLines,omitempty"`
	Editable        bool              `json:"editable,omitempty"`
	TextField       bool              `json:"textField,omitempty"`
	Focused         bool              `json:"focused,omitempty"`
	SecureTextEntry bool              `json:"secureTextEntry,omitempty"`
	Enabled         bool              `json:"enabled"`
	Segments        []string          `json:"segments,omitempty"`
	SelectedSegment int64             `json:"selectedSegment,omitempty"`
	HasAction       bool              `json:"hasAction,omitempty"`
	VideoURL        string            `json:"videoUrl,omitempty"`
	WebURL          string            `json:"webUrl,omitempty"`
	WebHTML         string            `json:"webHtml,omitempty"`
	WebRevision     uint64            `json:"webRevision,omitempty"`
	WebBaseURL      string            `json:"webBaseUrl,omitempty"`
	WebUserAgent    string            `json:"webUserAgent,omitempty"`
	Children        []*UISnapshotNode `json:"children,omitempty"`
}

type UIAlertInput struct {
	Hint        string `json:"hint,omitempty"`
	InitialText string `json:"initialText,omitempty"`
	Secure      bool   `json:"secure,omitempty"`
}

type UIAlertSnapshot struct {
	Disabled     []bool         `json:"disabled,omitempty"`
	ActionStyles []string       `json:"actionStyles,omitempty"`
	DialogID     uint64         `json:"dialogId"`
	Inputs       []UIAlertInput `json:"inputs,omitempty"`
	Ptr          uint64         `json:"ptr"`
	Title        string         `json:"title"`
	Message      string         `json:"message"`
	Actions      []string       `json:"actions"`
	HasText      bool           `json:"hasText"`
	Multiline    bool           `json:"multiline,omitempty"`
	Prompt       string         `json:"prompt,omitempty"`
	InitialText  string         `json:"initialText,omitempty"`
}

type UIModalOverlay struct {
	VCClass      string   `json:"vcClass"`
	IsModalSheet bool     `json:"isModalSheet,omitempty"`
	SheetTitle   string   `json:"sheetTitle,omitempty"`
	SheetBody    string   `json:"sheetBody,omitempty"`
	VideoURL     string   `json:"videoUrl,omitempty"`
	VideoEnded   bool     `json:"videoEnded"`
	WebURL       string   `json:"webUrl,omitempty"`
	WebHTML      string   `json:"webHtml,omitempty"`
	WebBaseURL   string   `json:"webBaseUrl,omitempty"`
	CardTitle    string   `json:"cardTitle,omitempty"`
	CardDesc     string   `json:"cardDesc,omitempty"`
	CardCTA      string   `json:"cardCta,omitempty"`
	Texts        []string `json:"texts,omitempty"`
}

type UISnapshot struct {
	CanGoBack           bool                       `json:"canGoBack,omitempty"`
	ModalPtr            uint64                     `json:"modalPtr,omitempty"`
	NavigationButtons   *navigationButtonsSnapshot `json:"navigationButtons,omitempty"`
	TabBar              *tabBarSnapshot            `json:"tabBar,omitempty"`
	NavigationBarHidden bool                       `json:"navigationBarHidden,omitempty"`
	Title               string                     `json:"title"`
	Root                *UISnapshotNode            `json:"root"`
	Alert               *UIAlertSnapshot           `json:"alert,omitempty"`
	Overlay             *UIModalOverlay            `json:"overlay,omitempty"`
	WebView             *UIWebViewSnap             `json:"webView,omitempty"`
}

func (e *Env) RegisterUIKit() {
	rt := e.RT

	// Register UIKit & QuartzCore classes
	rt.RegisterHostClass("UIResponder", "NSObject")
	rt.RegisterHostClass("UIApplication", "UIResponder")
	rt.RegisterHostClass("UIScene", "UIResponder")
	rt.RegisterHostClass("UIWindowScene", "UIScene")
	rt.RegisterHostClass("UISceneSession", "NSObject")
	rt.RegisterHostClass("UISceneConnectionOptions", "NSObject")
	rt.RegisterHostClass("UISceneConfiguration", "NSObject")
	rt.RegisterHostClass("UIView", "UIResponder")
	rt.RegisterHostClass("UIWindow", "UIView")
	rt.RegisterHostClass("UIControl", "UIView")
	rt.RegisterHostClass("UIButton", "UIControl")
	rt.RegisterHostClass("UILabel", "UIView")
	rt.RegisterHostClass("UISegmentedControl", "UIControl")
	rt.RegisterHostClass("UIScrollView", "UIView")
	rt.RegisterHostClass("UITextView", "UIScrollView")
	rt.RegisterHostClass("UITextField", "UIControl")
	rt.RegisterHostClass("UIImageView", "UIView")
	rt.RegisterHostClass("UIStackView", "UIView")
	rt.RegisterHostClass("UITableView", "UIScrollView")
	rt.RegisterHostClass("UITableViewCell", "UIView")
	rt.RegisterHostClass("UITableViewHeaderFooterView", "UIView")
	rt.RegisterHostClass("UICollectionView", "UIScrollView")
	rt.RegisterHostClass("UICollectionReusableView", "UIView")
	rt.RegisterHostClass("UICollectionViewCell", "UICollectionReusableView")
	rt.RegisterHostClass("UICollectionViewLayout", "NSObject")
	rt.RegisterHostClass("UICollectionViewFlowLayout", "UICollectionViewLayout")
	rt.RegisterHostClass("UIVisualEffectView", "UIView")
	rt.RegisterHostClass("UIBlurEffect", "NSObject")
	rt.RegisterHostClass("UIActivityIndicatorView", "UIView")
	rt.RegisterHostClass("UIViewController", "UIResponder")
	rt.RegisterHostClass("UINavigationController", "UIViewController")
	rt.RegisterHostClass("UITabBarController", "UIViewController")
	rt.RegisterHostClass("UITabBar", "UIView")
	rt.RegisterHostClass("UIBarItem", "NSObject")
	rt.RegisterHostClass("UITabBarItem", "UIBarItem")
	rt.RegisterHostClass("UIAlertController", "UIViewController")
	rt.RegisterHostClass("UIAlertAction", "NSObject")
	rt.RegisterHostClass("UINavigationItem", "NSObject")
	rt.RegisterHostClass("UINavigationBar", "UIView")
	rt.RegisterHostClass("UIBarButtonItem", "UIBarItem")
	rt.RegisterHostClass("UIColor", "NSObject")
	rt.RegisterHostClass("UIFont", "NSObject")
	rt.RegisterHostClass("UIImage", "NSObject")
	rt.RegisterHostClass("UIScreen", "NSObject")
	rt.RegisterHostClass("UIDevice", "NSObject")
	rt.RegisterHostClass("UIPasteboard", "NSObject")
	rt.RegisterHostClass("UIGestureRecognizer", "NSObject")
	rt.RegisterHostClass("UITapGestureRecognizer", "UIGestureRecognizer")
	rt.RegisterHostClass("UIPinchGestureRecognizer", "UIGestureRecognizer")
	rt.RegisterHostClass("UIPanGestureRecognizer", "UIGestureRecognizer")
	rt.RegisterHostClass("UISwipeGestureRecognizer", "UIGestureRecognizer")
	rt.RegisterHostClass("UILongPressGestureRecognizer", "UIGestureRecognizer")
	rt.RegisterHostClass("UIRotationGestureRecognizer", "UIGestureRecognizer")
	rt.RegisterHostClass("UIScreenEdgePanGestureRecognizer", "UIPanGestureRecognizer")
	rt.RegisterHostClass("UIActivityViewController", "UIViewController")
	rt.RegisterHostClass("UIDocumentPickerViewController", "UIViewController")
	rt.RegisterHostClass("UIImagePickerController", "UINavigationController")
	rt.RegisterHostClass("UISceneActivationRequestOptions", "NSObject")
	rt.RegisterHostClass("UISceneSessionActivationRequest", "NSObject")
	rt.RegisterHostClass("ASWebAuthenticationSession", "NSObject")
	rt.RegisterHostClass("UITraitCollection", "NSObject")
	rt.RegisterHostClass("UIBezierPath", "NSObject")
	rt.RegisterHostClass("UINib", "NSObject")
	rt.RegisterHostClass("NSTextAttachment", "NSObject")
	rt.RegisterHostClass("NSLayoutConstraint", "NSObject")
	rt.RegisterHostClass("NSLayoutAnchor", "NSObject")
	rt.RegisterHostClass("UILayoutGuide", "NSObject")

	// QuartzCore
	rt.RegisterHostClass("CALayer", "NSObject")
	rt.RegisterHostClass("CAShapeLayer", "CALayer")
	rt.RegisterHostClass("CAGradientLayer", "CALayer")
	rt.RegisterHostClass("CAReplicatorLayer", "CALayer")
	rt.RegisterHostClass("CAAnimation", "NSObject")
	rt.RegisterHostClass("CABasicAnimation", "CAAnimation")
	rt.RegisterHostClass("CAKeyframeAnimation", "CAAnimation")
	rt.RegisterHostClass("CAAnimationGroup", "CAAnimation")
	rt.RegisterHostClass("CAMediaTimingFunction", "NSObject")
	rt.RegisterHostClass("CATransaction", "NSObject")

	// Data symbols
	rt.AllocDataSymbol("_CGRectZero", 32)
	rt.AllocDataSymbol("_CGPointZero", 16)
	rt.AllocDataSymbol("_CGSizeZero", 16)
	rt.AllocDataSymbol("_UIEdgeInsetsZero", 32)
	rectNull := rt.AllocDataSymbol("_CGRectNull", 32)
	rt.Mem.Write64(rectNull, math.Float64bits(math.Inf(1)))
	rt.Mem.Write64(rectNull+8, math.Float64bits(math.Inf(1)))
	affineId := rt.AllocDataSymbol("_CGAffineTransformIdentity", 48)
	rt.Mem.Write64(affineId+0, math.Float64bits(1))
	rt.Mem.Write64(affineId+24, math.Float64bits(1))
	rt.AllocDataSymbol("_UIBackgroundTaskInvalid", 8)

	setStrSym := func(sym, val string) {
		p := rt.AllocDataSymbol(sym, 8)
		rt.Mem.Write64(p, rt.MakeNSString(val))
	}
	for _, s := range []string{
		"UIApplicationDidBecomeActiveNotification",
		"UIApplicationDidChangeStatusBarFrameNotification",
		"UIApplicationDidEnterBackgroundNotification",
		"UIApplicationDidFinishLaunchingNotification",
		"UIApplicationDidReceiveMemoryWarningNotification",
		"UIApplicationProtectedDataDidBecomeAvailable",
		"UIApplicationProtectedDataWillBecomeUnavailable",
		"UIApplicationWillEnterForegroundNotification",
		"UIApplicationWillResignActiveNotification",
		"UIApplicationWillTerminateNotification",
		"UIDeviceOrientationDidChangeNotification",
		"UISceneDidActivateNotification",
		"UISceneDidDisconnectNotification",
		"UISceneDidEnterBackgroundNotification",
		"UISceneWillConnectNotification",
		"UISceneWillDeactivateNotification",
		"UISceneWillEnterForegroundNotification",
		"UICollectionElementKindSectionFooter",
		"UICollectionElementKindSectionHeader",
		"NSFontAttributeName",
		"kCAFillModeBackwards",
		"kCAFillModeForwards",
		"kCAMediaTimingFunctionDefault",
		"kCAMediaTimingFunctionEaseIn",
		"kCAMediaTimingFunctionEaseInEaseOut",
		"kCAMediaTimingFunctionEaseOut",
		"kCAMediaTimingFunctionLinear",
	} {
		setStrSym("_"+s, s)
	}

	e.registerCoreGraphicsAndQuartz()
	e.registerAffineTransforms()
	e.registerUIKitClasses()
}

func (e *Env) registerCoreGraphicsAndQuartz() {
	rt := e.RT

	rt.RegisterSymbol("_CGRectGetWidth", func(rt *objc.Runtime) {
		_, _, w, _ := rt.ReadRectRegs()
		rt.CPU.SetD(0, math.Abs(w))
	})
	rt.RegisterSymbol("_CGRectGetHeight", func(rt *objc.Runtime) {
		_, _, _, h := rt.ReadRectRegs()
		rt.CPU.SetD(0, math.Abs(h))
	})
	rt.RegisterSymbol("_CGRectGetMinX", func(rt *objc.Runtime) {
		x, _, _, _ := rt.ReadRectRegs()
		rt.CPU.SetD(0, x)
	})
	rt.RegisterSymbol("_CGRectGetMinY", func(rt *objc.Runtime) {
		_, y, _, _ := rt.ReadRectRegs()
		rt.CPU.SetD(0, y)
	})
	rt.RegisterSymbol("_CGRectGetMidX", func(rt *objc.Runtime) {
		x, _, w, _ := rt.ReadRectRegs()
		rt.CPU.SetD(0, x+w/2)
	})
	rt.RegisterSymbol("_CGRectGetMidY", func(rt *objc.Runtime) {
		_, y, _, h := rt.ReadRectRegs()
		rt.CPU.SetD(0, y+h/2)
	})
	rt.RegisterSymbol("_CGRectIntegral", func(rt *objc.Runtime) {
		x, y, w, h := rt.ReadRectRegs()
		rt.WriteRectRegs(math.Floor(x), math.Floor(y), math.Ceil(w), math.Ceil(h))
	})
	rt.RegisterSymbol("_CGRectEqualToRect", func(rt *objc.Runtime) {
		if rt.CPU.GetD(0) == rt.CPU.GetD(4) && rt.CPU.GetD(1) == rt.CPU.GetD(5) &&
			rt.CPU.GetD(2) == rt.CPU.GetD(6) && rt.CPU.GetD(3) == rt.CPU.GetD(7) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_CGRectContainsPoint", func(rt *objc.Runtime) {
		x, y, w, h := rt.ReadRectRegs()
		px, py := rt.CPU.GetD(4), rt.CPU.GetD(5)
		if px >= x && px <= x+w && py >= y && py <= y+h {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_CGRectIntersectsRect", func(rt *objc.Runtime) {
		x1, y1, w1, h1 := rt.ReadRectRegs()
		x2, y2, w2, h2 := rt.CPU.GetD(4), rt.CPU.GetD(5), rt.CPU.GetD(6), rt.CPU.GetD(7)
		if x1 < x2+w2 && x1+w1 > x2 && y1 < y2+h2 && y1+h1 > y2 {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_CGRectIntersection", func(rt *objc.Runtime) {
		x1, y1, w1, h1 := rt.ReadRectRegs()
		x2, y2, w2, h2 := rt.CPU.GetD(4), rt.CPU.GetD(5), rt.CPU.GetD(6), rt.CPU.GetD(7)
		lx := math.Max(x1, x2)
		ty := math.Max(y1, y2)
		rx := math.Min(x1+w1, x2+w2)
		by := math.Min(y1+h1, y2+h2)
		if rx <= lx || by <= ty {
			rt.WriteRectRegs(0, 0, 0, 0)
			return
		}
		rt.WriteRectRegs(lx, ty, rx-lx, by-ty)
	})
	rt.RegisterSymbol("_NSStringFromCGRect", func(rt *objc.Runtime) {
		x, y, w, h := rt.ReadRectRegs()
		rt.CPU.X[0] = rt.MakeNSString(fmt.Sprintf("{{%g, %g}, {%g, %g}}", x, y, w, h))
	})
	rt.RegisterSymbol("_CACurrentMediaTime", func(rt *objc.Runtime) {
		rt.CPU.SetD(0, 1000.0)
	})

	// Graphics context / CG stubs
	for _, s := range []string{
		"_UIGraphicsBeginImageContext", "_UIGraphicsBeginImageContextWithOptions",
		"_UIGraphicsEndImageContext", "_UIGraphicsGetCurrentContext",
		"_CGColorSpaceCreateDeviceRGB", "_CGColorSpaceRelease", "_CGColorSpaceGetModel",
		"_CGBitmapContextCreate", "_CGBitmapContextCreateImage",
		"_CGContextRelease", "_CGContextFillRect", "_CGContextDrawImage",
		"_CGContextSetFillColorWithColor", "_CGContextSetStrokeColorWithColor",
		"_CGContextAddPath", "_CGContextAddArc", "_CGContextClip",
		"_CGContextDrawPath", "_CGContextStrokePath", "_CGContextSetLineWidth",
		"_CGContextSetLineCap", "_CGContextSetLineJoin", "_CGContextScaleCTM",
		"_CGContextTranslateCTM", "_CGContextConcatCTM", "_CGPathCreateMutable",
		"_CGPathMoveToPoint", "_CGPathAddLineToPoint", "_CGPathCloseSubpath",
		"_CGImageRelease", "_CGImageCreateCopy", "_CGImageGetWidth", "_CGImageGetHeight",
		"_CGImageGetBitsPerComponent", "_CGImageGetBitmapInfo", "_CGImageGetColorSpace",
		"_CGDataProviderCreateWithCFData", "_CGDataProviderRelease",
		"_CGImageCreateWithPNGDataProvider", "_CGImageCreateWithJPEGDataProvider",
	} {
		rt.RegisterSymbol(s, func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	}
	rt.RegisterSymbol("_UIGraphicsGetImageFromCurrentImageContext", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("UIImage", "ctx")
	})
	rt.RegisterSymbol("_UIImagePNGRepresentation", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MakeNSData([]byte{0x89, 'P', 'N', 'G'})
	})
	rt.RegisterSymbol("_UIImageJPEGRepresentation", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MakeNSData([]byte{0xff, 0xd8, 0xff})
	})

	// CALayer
	rt.AddMethod("CALayer", "setCornerRadius:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				vn.CornerRadius = rt.CPU.GetD(0)
			}
		}
	})
	rt.AddMethod("CALayer", "cornerRadius", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				rt.CPU.SetD(0, vn.CornerRadius)
				return
			}
		}
		rt.CPU.SetD(0, 0)
	})
	rt.AddMethod("CALayer", "setBorderWidth:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				vn.BorderWidth = rt.CPU.GetD(0)
			}
		}
	})
	rt.AddMethod("CALayer", "setBorderColor:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				vn.BorderColor = e.getColor(rt.CPU.X[2])
			}
		}
	})
	rt.AddMethod("CALayer", "setBackgroundColor:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				vn.BgColor = e.getColor(rt.CPU.X[2])
			}
		}
	})
	rt.AddMethod("CALayer", "setMasksToBounds:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("CALayer", "setFrame:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				x, y, w, h := rt.ReadRectRegs()
				vn.Frame = [4]float64{x, y, w, h}
				vn.preferred = [2]float64{w, h}
			}
		}
	})
	rt.AddMethod("CALayer", "frame", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				r := vn.visualFrame()
				rt.WriteRectRegs(r[0], r[1], r[2], r[3])
				return
			}
		}
		sw, sh, _ := e.screenSize()
		rt.WriteRectRegs(0, 0, sw, sh)
	})
	rt.AddMethod("CALayer", "bounds", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if vn, ok := ho.Data.(*UIViewNode); ok {
				rt.WriteRectRegs(0, 0, vn.Frame[2], vn.Frame[3])
				return
			}
		}
		sw, sh, _ := e.screenSize()
		rt.WriteRectRegs(0, 0, sw, sh)
	})
	rt.AddMethod("CALayer", "addSublayer:", func(rt *objc.Runtime, self uint64, sel string) {
		// If an AVPlayerLayer is added to a view's layer, bind video URL onto the view!
		sub := rt.CPU.X[2]
		if subHo := rt.GetHostObj(sub); subHo != nil {
			if pl, ok := subHo.Data.(*avPlayerLayerData); ok {
				if ho := rt.GetHostObj(self); ho != nil {
					if vn, ok2 := ho.Data.(*UIViewNode); ok2 {
						vn.VideoURL = e.playerURL(pl.Player)
					}
				}
			}
		}
	})
	rt.AddMethod("CALayer", "insertSublayer:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "addSublayer:", rt.CPU.X[2])
	})
	rt.AddMethod("CALayer", "removeFromSuperlayer", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("CALayer", "addAnimation:forKey:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("CALayer", "removeAllAnimations", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("CALayer", "sublayers", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(nil)
	})
}

func (e *Env) getView(ptr uint64) *UIViewNode {
	if ptr == 0 {
		return nil
	}
	ho := e.RT.EnsureHostObj(ptr)
	if vn, ok := ho.Data.(*UIViewNode); ok {
		return vn
	}
	clsName := "UIView"
	if ho.Class != nil {
		clsName = ho.Class.Name
	}
	vn := &UIViewNode{
		Ptr:             ptr,
		ClassName:       clsName,
		Alpha:           1.0,
		Enabled:         true,
		UserInteraction: true,
	}
	if clsName == "UILabel" {
		vn.NumLines = 1
		vn.UserInteraction = false
	}
	if clsName == "UIImageView" {
		vn.UserInteraction = false
	}
	if e.RT.IsKindOfClass(ptr, e.RT.Classes["UITextField"]) {
		vn.textField = &textFieldData{}
		vn.Editable = true
	}
	ho.Data = vn
	return vn
}

func (e *Env) getVC(ptr uint64) *UIVCData {
	if ptr == 0 {
		return nil
	}
	ho := e.RT.EnsureHostObj(ptr)
	if vc, ok := ho.Data.(*UIVCData); ok {
		return vc
	}
	vc := &UIVCData{}
	ho.Data = vc
	return vc
}

func (e *Env) getColor(ptr uint64) *CGColorVal {
	if ptr == 0 {
		return nil
	}
	if ho := e.RT.GetHostObj(ptr); ho != nil {
		if c, ok := ho.Data.(*CGColorVal); ok {
			return c
		}
	}
	return nil
}

func (e *Env) registerUIKitClasses() {
	rt := e.RT

	// UIApplicationMain(argc, argv, principalClassName, delegateClassName)
	runUIApplicationMain := func(rt *objc.Runtime, delName string) {
		rt.Log("[uikit] UIApplicationMain(delegate=%q)", delName)
		app := rt.AllocHostObj("UIApplication", nil)
		e.App = app
		e.appState = appInactive

		var del uint64
		if delName != "" {
			if cls := rt.Classes[delName]; cls != nil {
				del = rt.AllocInstance(cls)
				del = rt.CallObjC(del, "init")
			}
		}
		if del == 0 {
			// Fallback: locate AppDelegate class if Swift mangled module prefix differed
			for name, cls := range rt.Classes {
				if name == "AppDelegate" || strings.HasSuffix(name, ".AppDelegate") {
					del = rt.AllocInstance(cls)
					del = rt.CallObjC(del, "init")
					break
				}
			}
		}
		e.AppDelegate = del

		info := e.plistFile("Info.plist", 0)
		_, scenes := info["UIApplicationSceneManifest"]
		var mainWindow uint64
		if name, ok := info["UIMainStoryboardFile"].(string); ok && !scenes {
			mainWindow = e.openMainStoryboard(name, del)
		}

		// Invoke -[AppDelegate application:didFinishLaunchingWithOptions:]
		if del != 0 {
			rt.CallObjC(del, "application:didFinishLaunchingWithOptions:", app, 0)
		}
		if mainWindow != 0 && e.KeyWindow == mainWindow {
			rt.CallObjC(mainWindow, "makeKeyAndVisible")
		}
		// iOS 13+ UIScene lifecycle: if no KeyWindow was attached by AppDelegate,
		// connect the default UIWindowScene to any guest SceneDelegate class.
		if e.KeyWindow == 0 {
			var chosen *objc.Class
			if e.VFS != nil && e.VFS.BundleDir != "" {
				if plBytes, ok := e.VFS.ReadFile(e.VFS.BundleDir + "/Info.plist"); ok {
					plStr := string(plBytes)
					if idx := strings.Index(plStr, "UISceneDelegateClassName"); idx >= 0 {
						rest := plStr[idx:]
						if s1 := strings.Index(rest, "<string>"); s1 >= 0 {
							rest = rest[s1+8:]
							if s2 := strings.Index(rest, "</string>"); s2 > 0 {
								candName := strings.TrimSpace(rest[:s2])
								if cls := rt.Classes[candName]; cls != nil && !cls.IsHost {
									chosen = cls
								} else if dot := strings.LastIndexByte(candName, '.'); dot >= 0 {
									short := candName[dot+1:]
									var matches []string
									for n, c := range rt.Classes {
										if !c.IsHost && strings.HasSuffix(n, short) {
											matches = append(matches, n)
										}
									}
									sort.Strings(matches)
									if len(matches) > 0 {
										chosen = rt.Classes[matches[0]]
									}
								}
							}
						}
					}
				}
			}
			if chosen == nil {
				var sceneNamed, otherNamed []string
				for name, cls := range rt.Classes {
					if cls.IsHost || rt.LookupMethod(cls, "scene:willConnectToSession:options:") == nil {
						continue
					}
					if strings.Contains(name, "SceneDelegate") {
						sceneNamed = append(sceneNamed, name)
					} else {
						otherNamed = append(otherNamed, name)
					}
				}
				sort.Strings(sceneNamed)
				sort.Strings(otherNamed)
				if len(sceneNamed) > 0 {
					chosen = rt.Classes[sceneNamed[0]]
				} else if len(otherNamed) > 0 {
					chosen = rt.Classes[otherNamed[0]]
				}
			}
			if chosen != nil {
				sceneDel := rt.AllocInstance(chosen)
				sceneDel = rt.CallObjC(sceneDel, "init")
				winScene := rt.AllocHostObj("UIWindowScene", nil)
				session := rt.AllocHostObj("UISceneSession", nil)
				opts := rt.AllocHostObj("UISceneConnectionOptions", nil)
				e.windowScene, e.sceneDelegate = winScene, sceneDel
				if name := sceneStoryboard(info); name != "" {
					mainWindow = e.openMainStoryboard(name, sceneDel)
				}
				rt.CallObjC(sceneDel, "scene:willConnectToSession:options:", winScene, session, opts)
				if mainWindow != 0 && e.KeyWindow == mainWindow {
					rt.CallObjC(mainWindow, "makeKeyAndVisible")
				}
				e.visibilityCallback("sceneWillEnterForeground:", "")
				e.PostNotification("UISceneWillEnterForegroundNotification", winScene, 0)
			}
		}
		e.PostNotification("UIApplicationDidFinishLaunchingNotification", app, 0)
		e.becomeActive()
		// Drain initial startup tasks
		rt.DrainQueues(2000)
		if e.RunLoopReady != nil {
			e.RunLoopReady()
		}
		rt.DrainQueues(2000)
		if e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
		rt.CPU.X[0] = 0
		// On real iOS, UIApplicationMain never returns to main() (frameworks like Rust tao/wry
		// put unreachable!() immediately after UIApplicationMain). Jump cleanly to Call's stopPC.
		rt.CPU.X[30] = 0x7FFF_00000
	}
	rt.RegisterSymbol("_UIApplicationMain", func(rt *objc.Runtime) {
		runUIApplicationMain(rt, rt.GoString(rt.CPU.X[3]))
	})
	rt.RegisterSymbol("_$s5UIKit17UIApplicationMainys5Int32VAD_SpySpys4Int8VGGSgSSSgAJtF", func(rt *objc.Runtime) {
		// Swift UIApplicationMain(argc=X0, argv=X1, principal=(X2,X3), delegate=(X4,X5))
		delName := ""
		if ptr := rt.CPU.X[5] &^ (uint64(1) << 63); ptr != 0 {
			delName = rt.GoString(ptr)
		}
		runUIApplicationMain(rt, delName)
	})
	rt.RegisterSymbol("_$s7SwiftUI3AppPAAE4mainyyFZ", func(rt *objc.Runtime) {
		// SwiftUI.App.main() — bootstrap UIApplication + any UIApplicationDelegateAdaptor,
		// and materialize a UIWindow/UIViewController container for SwiftUI scenes.
		delName := ""
		for name := range rt.Classes {
			if strings.HasSuffix(name, "AppDelegate") && !strings.HasPrefix(name, "UI") {
				delName = name
				break
			}
		}
		runUIApplicationMain(rt, delName)
		if e.KeyWindow == 0 {
			sw, sh, _ := e.screenSize()
			winNode := &UIViewNode{
				ClassName: "UIWindow", Frame: [4]float64{0, 0, sw, sh}, Bounds: [4]float64{0, 0, sw, sh},
				Alpha: 1, BgColor: &CGColorVal{1, 1, 1, 1}, Enabled: true, UserInteraction: true,
			}
			win := rt.AllocHostObj("UIWindow", winNode)
			winNode.Ptr = win
			rootNode := &UIViewNode{
				ClassName: "UIView", Frame: [4]float64{0, 0, sw, sh}, Bounds: [4]float64{0, 0, sw, sh},
				Alpha: 1, BgColor: &CGColorVal{0.96, 0.97, 0.99, 1}, Enabled: true, UserInteraction: true,
				Superview: win,
			}
			rv := rt.AllocHostObj("UIView", rootNode)
			rootNode.Ptr = rv
			titleText := e.AppName
			if titleText == "" {
				titleText = e.ExecutableName
			}
			titleNode := &UIViewNode{
				ClassName: "UILabel", Frame: [4]float64{24, 96, sw - 48, 36}, Bounds: [4]float64{0, 0, sw - 48, 36},
				Alpha: 1, Text: titleText, TextColor: &CGColorVal{0.07, 0.09, 0.15, 1},
				Font: &UIFontVal{Name: "System", Size: 22, Weight: 700}, TextAlign: 1, Superview: rv,
			}
			titleLbl := rt.AllocHostObj("UILabel", titleNode)
			titleNode.Ptr = titleLbl
			subNode := &UIViewNode{
				ClassName: "UILabel", Frame: [4]float64{24, 144, sw - 48, 48}, Bounds: [4]float64{0, 0, sw - 48, 48},
				Alpha: 1, Text: "SwiftUI Scene (" + e.BundleID + ")", TextColor: &CGColorVal{0.42, 0.45, 0.50, 1},
				Font: &UIFontVal{Name: "System", Size: 13, Weight: 400}, TextAlign: 1, NumLines: 2, Superview: rv,
			}
			subLbl := rt.AllocHostObj("UILabel", subNode)
			subNode.Ptr = subLbl
			rootNode.Subviews = append(rootNode.Subviews, titleLbl, subLbl)
			winNode.Subviews = append(winNode.Subviews, rv)
			vc := rt.AllocHostObj("UIViewController", &UIVCData{Title: titleText, View: rv})
			rootNode.OwnerVC = vc
			e.KeyWindow = win
			e.RootVC = vc
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
		}
		rt.CPU.X[0] = 0
	})

	rt.AddClassMethod("UIView", "layerClass", func(rt *objc.Runtime, self uint64, sel string) {
		if cls := rt.Classes["CALayer"]; cls != nil {
			rt.CPU.X[0] = cls.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("UIView", "setMultipleTouchEnabled:", func(rt *objc.Runtime, self uint64, sel string) {})

	// BackgroundTasks.framework (iOS 13+ BGTaskScheduler / BGAppRefreshTaskRequest / BGProcessingTaskRequest)
	rt.RegisterHostClass("BGTaskScheduler", "NSObject")
	rt.RegisterHostClass("BGTaskRequest", "NSObject")
	rt.RegisterHostClass("BGAppRefreshTaskRequest", "BGTaskRequest")
	rt.RegisterHostClass("BGProcessingTaskRequest", "BGTaskRequest")
	rt.RegisterHostClass("BGTask", "NSObject")
	rt.RegisterHostClass("BGAppRefreshTask", "BGTask")
	rt.RegisterHostClass("BGProcessingTask", "BGTask")
	bgScheduler := rt.AllocHostObj("BGTaskScheduler", nil)
	rt.AddClassMethod("BGTaskScheduler", "sharedScheduler", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = bgScheduler
	})
	rt.AddMethod("BGTaskScheduler", "registerForTaskWithIdentifier:usingQueue:launchHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("BGTaskScheduler", "submitTaskRequest:error:", func(rt *objc.Runtime, self uint64, sel string) {
		if errPtr := rt.CPU.X[3]; errPtr != 0 {
			rt.Mem.Write64(errPtr, 0)
		}
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("BGTaskScheduler", "cancelTaskRequestWithIdentifier:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("BGTaskScheduler", "cancelAllTaskRequests", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("BGTaskScheduler", "getPendingTaskRequestsWithCompletionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		if blk := rt.CopyBlock(rt.CPU.X[2]); blk != 0 {
			emptyArr := rt.AllocHostObj("NSArray", &nsArrayData{})
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
				Fn: func() { rt.InvokeBlock(blk, emptyArr) },
			})
		}
	})
	rt.AddMethod("BGTaskRequest", "initWithIdentifier:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = rt.GoString(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("BGTaskRequest", "identifier", func(rt *objc.Runtime, self uint64, sel string) {
		var s string
		if ho := rt.GetHostObj(self); ho != nil {
			s, _ = ho.Data.(string)
		}
		rt.CPU.X[0] = rt.MakeNSString(s)
	})
	rt.AddMethod("BGTaskRequest", "setEarliestBeginDate:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("BGTaskRequest", "earliestBeginDate", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("BGProcessingTaskRequest", "setRequiresNetworkConnectivity:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("BGProcessingTaskRequest", "setRequiresExternalPower:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("BGTask", "setTaskCompletedWithSuccess:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("BGTask", "setExpirationHandler:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIView", "setNeedsDisplay", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIScreen", "coordinateSpace", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIView", "contentScaleFactor", func(rt *objc.Runtime, self uint64, sel string) {
		_, _, scale := e.screenSize()
		rt.CPU.SetD(0, scale)
	})
	rt.AddMethod("UIView", "setContentScaleFactor:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIWindow", "screen", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(rt.Classes["UIScreen"].Addr, "mainScreen")
	})
	rt.AddMethod("UIApplication", "supportsMultipleScenes", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("UIViewController", "setNeedsStatusBarAppearanceUpdate", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "setNeedsUpdateOfHomeIndicatorAutoHidden", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "setNeedsUpdateOfScreenEdgesDeferringSystemGestures", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddClassMethod("UIViewController", "attemptRotationToDeviceOrientation", func(rt *objc.Runtime, self uint64, sel string) {})
	// UIApplication (returns nil before UIApplicationMain, matching real iOS)
	rt.AddClassMethod("UIApplication", "sharedApplication", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.App
	})
	rt.AddMethod("UIApplication", "delegate", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.AppDelegate
	})
	rt.AddMethod("UIApplication", "keyWindow", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.KeyWindow
	})
	rt.AddMethod("UIApplication", "windows", func(rt *objc.Runtime, self uint64, sel string) {
		if e.KeyWindow != 0 {
			rt.CPU.X[0] = e.MakeNSArray([]uint64{e.KeyWindow})
		} else {
			rt.CPU.X[0] = e.MakeNSArray(nil)
		}
	})
	rt.AddMethod("UIApplication", "connectedScenes", func(rt *objc.Runtime, self uint64, sel string) {
		scenes := &nsArrayData{}
		if ws := e.activeWindowScene(); ws != 0 {
			scenes.Items = []uint64{ws}
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSSet", scenes)
	})
	rt.AddMethod("UIWindowScene", "windows", func(rt *objc.Runtime, self uint64, sel string) {
		if e.KeyWindow != 0 {
			rt.CPU.X[0] = e.MakeNSArray([]uint64{e.KeyWindow})
		} else {
			rt.CPU.X[0] = e.MakeNSArray(nil)
		}
	})
	rt.AddMethod("UIWindowScene", "keyWindow", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.KeyWindow
	})
	rt.AddMethod("UIWindowScene", "screen", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(rt.Classes["UIScreen"].Addr, "mainScreen")
	})
	rt.AddMethod("UIWindowScene", "interfaceOrientation", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("UIApplication", "applicationState", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = e.appState })
	rt.AddMethod("UIScene", "activationState", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = e.appState })
	rt.AddMethod("UIScene", "delegate", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = e.sceneDelegate })
	rt.AddMethod("UIApplication", "statusBarOrientation", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("UIApplication", "preferredContentSizeCategory", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("UICTContentSizeCategoryL")
	})
	rt.AddMethod("UIApplication", "statusBarFrame", func(rt *objc.Runtime, self uint64, sel string) {
		sw, _, _ := e.screenSize()
		rt.WriteRectRegs(0, 0, sw, 47)
	})
	rt.AddMethod("UIApplication", "canOpenURL:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("UIApplication", "openURL:", func(rt *objc.Runtime, self uint64, sel string) {
		u := e.urlString(rt.CPU.X[2])
		rt.Log("[uikit] openURL: %s", u)
		if u != "" && e.OnOpenURL != nil {
			e.OnOpenURL(u)
		}
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("UIApplication", "openURL:options:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		u := e.urlString(rt.CPU.X[2])
		rt.Log("[uikit] openURL: %s", u)
		if u != "" && e.OnOpenURL != nil {
			e.OnOpenURL(u)
		}
		if cb := rt.CPU.X[4]; cb != 0 {
			rt.InvokeBlock(cb, 1)
		}
	})
	rt.AddMethod("UIApplication", "beginBackgroundTaskWithExpirationHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("UIApplication", "endBackgroundTask:", func(rt *objc.Runtime, self uint64, sel string) {})

	// UIScreen (dynamic logical viewport & scale synchronized with OS window)
	mainScreen := rt.AllocHostObj("UIScreen", nil)
	rt.AddClassMethod("UIScreen", "mainScreen", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = mainScreen
	})
	rt.AddMethod("UIScreen", "bounds", func(rt *objc.Runtime, self uint64, sel string) {
		sw, sh, _ := e.screenSize()
		rt.WriteRectRegs(0, 0, sw, sh)
	})
	rt.AddMethod("UIScreen", "nativeBounds", func(rt *objc.Runtime, self uint64, sel string) {
		sw, sh, sc := e.screenSize()
		rt.WriteRectRegs(0, 0, sw*sc, sh*sc)
	})
	rt.AddMethod("UIScreen", "scale", func(rt *objc.Runtime, self uint64, sel string) {
		_, _, sc := e.screenSize()
		rt.CPU.SetD(0, sc)
	})
	rt.AddMethod("UIScreen", "nativeScale", func(rt *objc.Runtime, self uint64, sel string) {
		_, _, sc := e.screenSize()
		rt.CPU.SetD(0, sc)
	})
	rt.AddMethod("UIScreen", "brightness", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 0.8)
	})

	// UITraitCollection — reflects live WasmAny OS dark/light mode passthrough
	currentUIStyle := func() uint64 {
		if e.HW != nil && !e.HW.IsDarkMode() {
			return 1 // UIUserInterfaceStyleLight
		}
		return 2 // UIUserInterfaceStyleDark
	}
	makeTraitCollection := func(style uint64) uint64 {
		return rt.AllocHostObj("UITraitCollection", style)
	}
	rt.AddClassMethod("UITraitCollection", "currentTraitCollection", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeTraitCollection(currentUIStyle())
	})
	rt.AddClassMethod("UITraitCollection", "traitCollectionWithUserInterfaceStyle:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeTraitCollection(rt.CPU.X[2])
	})
	rt.AddMethod("UITraitCollection", "userInterfaceStyle", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if st, ok := ho.Data.(uint64); ok && st != 0 {
				rt.CPU.X[0] = st
				return
			}
		}
		rt.CPU.X[0] = currentUIStyle()
	})
	rt.AddMethod("UITraitCollection", "displayScale", func(rt *objc.Runtime, self uint64, sel string) {
		_, _, sc := e.screenSize()
		rt.CPU.SetD(0, sc)
	})
	for _, cls := range []string{"UIScreen", "UIView", "UIWindow", "UIViewController"} {
		rt.AddMethod(cls, "traitCollection", func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = makeTraitCollection(currentUIStyle())
		})
		rt.AddMethod(cls, "overrideUserInterfaceStyle", func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = currentUIStyle()
		})
		rt.AddMethod(cls, "setOverrideUserInterfaceStyle:", func(rt *objc.Runtime, self uint64, sel string) {})
	}

	// UIDevice
	curDevice := rt.AllocHostObj("UIDevice", nil)
	rt.AddClassMethod("UIDevice", "currentDevice", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = curDevice
	})
	rt.AddMethod("UIDevice", "systemName", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("iOS") })
	rt.AddMethod("UIDevice", "model", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("iPhone") })
	rt.AddMethod("UIDevice", "name", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("iPhone") })
	rt.AddMethod("UIDevice", "userInterfaceIdiom", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 }) // Phone
	rt.AddMethod("UIDevice", "orientation", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })        // Portrait
	rt.AddMethod("UIDevice", "identifierForVendor", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSUUID", "00001234-5678-9ABC-DEF0-123456789ABC")
	})
	rt.AddMethod("UIDevice", "batteryLevel", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.SetS(0, 0.95) })
	rt.AddMethod("UIDevice", "batteryState", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 2 })
	rt.AddMethod("UIDevice", "setBatteryMonitoringEnabled:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIDevice", "isBatteryMonitoringEnabled", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })

	// UIPasteboard
	pbSingleton := rt.AllocHostObj("UIPasteboard", nil)
	var pbChangeCount int64
	setPasteboardString := func(text string) {
		e.SetClipboard(text)
		pbChangeCount++
		if e.OnClipboardWrite != nil {
			e.OnClipboardWrite(text)
		}
	}
	rt.AddClassMethod("UIPasteboard", "generalPasteboard", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = pbSingleton
	})
	rt.AddMethod("UIPasteboard", "string", func(rt *objc.Runtime, self uint64, sel string) {
		clip := e.GetClipboard()
		if clip == "" {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(clip)
	})
	rt.AddMethod("UIPasteboard", "setString:", func(rt *objc.Runtime, self uint64, sel string) {
		setPasteboardString(rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("UIPasteboard", "hasStrings", func(rt *objc.Runtime, self uint64, sel string) {
		if e.GetClipboard() != "" {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("UIPasteboard", "strings", func(rt *objc.Runtime, self uint64, sel string) {
		clip := e.GetClipboard()
		if clip == "" {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = e.MakeNSArray([]uint64{rt.MakeNSString(clip)})
	})
	rt.AddMethod("UIPasteboard", "setStrings:", func(rt *objc.Runtime, self uint64, sel string) {
		if arr := e.ReadNSArray(rt.CPU.X[2]); len(arr) > 0 {
			setPasteboardString(rt.GoString(arr[0]))
		} else {
			setPasteboardString("")
		}
	})
	rt.AddMethod("UIPasteboard", "setValue:forPasteboardType:", func(rt *objc.Runtime, self uint64, sel string) {
		setPasteboardString(rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("UIPasteboard", "valueForPasteboardType:", func(rt *objc.Runtime, self uint64, sel string) {
		clip := e.GetClipboard()
		if clip == "" {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.MakeNSString(clip)
	})
	rt.AddMethod("UIPasteboard", "changeCount", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(pbChangeCount)
	})

	// UIColor
	makeColor := func(r, g, b, a float64) uint64 {
		return rt.AllocHostObj("UIColor", &CGColorVal{r, g, b, a})
	}
	rt.AddClassMethod("UIColor", "colorWithRed:green:blue:alpha:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeColor(rt.CPU.GetD(0), rt.CPU.GetD(1), rt.CPU.GetD(2), rt.CPU.GetD(3))
	})
	rt.AddClassMethod("UIColor", "colorWithWhite:alpha:", func(rt *objc.Runtime, self uint64, sel string) {
		w := rt.CPU.GetD(0)
		rt.CPU.X[0] = makeColor(w, w, w, rt.CPU.GetD(1))
	})
	namedColors := map[string][4]float64{
		"whiteColor":                     {1, 1, 1, 1},
		"blackColor":                     {0, 0, 0, 1},
		"clearColor":                     {0, 0, 0, 0},
		"redColor":                       {1, 0.23, 0.19, 1},
		"greenColor":                     {0.2, 0.78, 0.35, 1},
		"blueColor":                      {0, 0.48, 1, 1},
		"grayColor":                      {0.56, 0.56, 0.58, 1},
		"lightGrayColor":                 {0.78, 0.78, 0.8, 1},
		"darkGrayColor":                  {0.33, 0.33, 0.35, 1},
		"orangeColor":                    {1, 0.58, 0, 1},
		"yellowColor":                    {1, 0.8, 0, 1},
		"systemBackgroundColor":          {0.97, 0.97, 0.98, 1},
		"secondarySystemBackgroundColor": {0.93, 0.94, 0.96, 1},
		"tertiarySystemBackgroundColor":  {1, 1, 1, 1},
		"labelColor":                     {0.07, 0.08, 0.11, 1},
		"secondaryLabelColor":            {0.42, 0.44, 0.49, 1},
		"tertiaryLabelColor":             {0.58, 0.6, 0.65, 1},
		"systemBlueColor":                {0.05, 0.44, 0.98, 1},
		"systemGreenColor":               {0.18, 0.72, 0.36, 1},
		"systemIndigoColor":              {0.35, 0.34, 0.84, 1},
		"systemOrangeColor":              {0.95, 0.52, 0.1, 1},
		"systemRedColor":                 {0.92, 0.22, 0.22, 1},
		"systemGrayColor":                {0.55, 0.55, 0.58, 1},
		"systemGray2Color":               {0.68, 0.68, 0.70, 1},
		"systemGray3Color":               {0.78, 0.78, 0.80, 1},
		"systemGray4Color":               {0.82, 0.82, 0.84, 1},
		"systemGray5Color":               {0.89, 0.9, 0.92, 1},
		"systemGray6Color":               {0.94, 0.95, 0.97, 1},
		"separatorColor":                 {0.82, 0.84, 0.87, 1},
	}
	darkDynamicColors := map[string][4]float64{
		"systemBackgroundColor":          {0.07, 0.08, 0.11, 1},
		"secondarySystemBackgroundColor": {0.11, 0.12, 0.16, 1},
		"tertiarySystemBackgroundColor":  {0.16, 0.17, 0.22, 1},
		"labelColor":                     {0.96, 0.97, 0.99, 1},
		"secondaryLabelColor":            {0.68, 0.72, 0.79, 1},
		"tertiaryLabelColor":             {0.50, 0.54, 0.62, 1},
		"systemGray5Color":               {0.17, 0.18, 0.22, 1},
		"systemGray6Color":               {0.11, 0.12, 0.15, 1},
		"separatorColor":                 {0.24, 0.27, 0.34, 1},
	}
	for name, rgba := range namedColors {
		cLight := rgba
		cDark, hasDark := darkDynamicColors[name]
		rt.AddClassMethod("UIColor", name, func(rt *objc.Runtime, self uint64, sel string) {
			c := cLight
			if hasDark && e.HW != nil && e.HW.IsDarkMode() {
				c = cDark
			}
			rt.CPU.X[0] = makeColor(c[0], c[1], c[2], c[3])
		})
	}
	rt.AddMethod("UIColor", "CGColor", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIColor", "colorWithAlphaComponent:", func(rt *objc.Runtime, self uint64, sel string) {
		c := e.getColor(self)
		if c == nil {
			rt.CPU.X[0] = makeColor(0, 0, 0, rt.CPU.GetD(0))
			return
		}
		rt.CPU.X[0] = makeColor(c.R, c.G, c.B, rt.CPU.GetD(0))
	})

	// UIFont
	rt.AddClassMethod("UIFont", "systemFontOfSize:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIFont", &UIFontVal{Name: "system", Size: rt.CPU.GetD(0), Weight: 400})
	})
	rt.AddClassMethod("UIFont", "boldSystemFontOfSize:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIFont", &UIFontVal{Name: "system", Size: rt.CPU.GetD(0), Weight: 700})
	})
	rt.AddClassMethod("UIFont", "systemFontOfSize:weight:", func(rt *objc.Runtime, self uint64, sel string) {
		w := 400.0
		if rt.CPU.GetD(1) > 0.1 {
			w = 600
		}
		rt.CPU.X[0] = rt.AllocHostObj("UIFont", &UIFontVal{Name: "system", Size: rt.CPU.GetD(0), Weight: w})
	})
	rt.AddClassMethod("UIFont", "monospacedSystemFontOfSize:weight:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIFont", &UIFontVal{Name: "mono", Size: rt.CPU.GetD(0), Weight: 400})
	})
	rt.AddClassMethod("UIFont", "fontWithName:size:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIFont", &UIFontVal{Name: rt.GoString(rt.CPU.X[2]), Size: rt.CPU.GetD(0), Weight: 400})
	})
	rt.AddMethod("UIFont", "pointSize", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if f, ok := ho.Data.(*UIFontVal); ok {
				rt.CPU.SetD(0, f.Size)
				return
			}
		}
		rt.CPU.SetD(0, 14)
	})

	// UIImage
	rt.AddClassMethod("UIImage", "imageNamed:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIImage", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddClassMethod("UIImage", "imageWithData:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIImage", "data")
	})
	rt.AddClassMethod("UIImage", "imageWithContentsOfFile:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIImage", rt.GoString(rt.CPU.X[2]))
	})
	rt.AddMethod("UIImage", "initWithData:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = e.ReadNSData(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIImage", "initWithData:scale:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = e.ReadNSData(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIImage", "CGImage", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIImage", "scale", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 1.0)
	})
	rt.AddMethod("UIImage", "size", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 64)
		rt.CPU.SetD(1, 64)
	})

	// UIView
	rt.AddMethod("UIView", "init", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self)
		rt.WriteRectRegs(0, 0, 0, 0)
		rt.CPU.X[0] = rt.CallObjC(self, "initWithFrame:")
	})
	rt.AddMethod("UIView", "initWithFrame:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		x, y, w, h := rt.ReadRectRegs()
		vn.Frame = [4]float64{x, y, w, h}
		vn.preferred = [2]float64{w, h}
		vn.Bounds = [4]float64{0, 0, w, h}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIView", "setFrame:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		x, y, w, h := rt.ReadRectRegs()
		vn.Frame = [4]float64{x, y, w, h}
		vn.preferred = [2]float64{w, h}
		vn.Bounds[2], vn.Bounds[3] = w, h
		e.notifySafeAreaChanges(vn)
	})
	rt.AddMethod("UIView", "frame", func(rt *objc.Runtime, self uint64, sel string) {
		r := e.getView(self).visualFrame()
		rt.WriteRectRegs(r[0], r[1], r[2], r[3])
	})
	rt.AddMethod("UIView", "setBounds:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		x, y, w, h := rt.ReadRectRegs()
		vn.Frame[0] += (vn.Frame[2] - w) / 2
		vn.Frame[1] += (vn.Frame[3] - h) / 2
		vn.Frame[2], vn.Frame[3] = w, h
		vn.Bounds = [4]float64{x, y, w, h}
		e.notifySafeAreaChanges(vn)
	})
	rt.AddMethod("UIView", "bounds", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		rt.WriteRectRegs(vn.Bounds[0], vn.Bounds[1], vn.Frame[2], vn.Frame[3])
	})
	rt.AddMethod("UIView", "center", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		rt.CPU.SetD(0, vn.Frame[0]+vn.Frame[2]/2)
		rt.CPU.SetD(1, vn.Frame[1]+vn.Frame[3]/2)
	})
	rt.AddMethod("UIView", "setCenter:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		vn.Frame[0] = rt.CPU.GetD(0) - vn.Frame[2]/2
		vn.Frame[1] = rt.CPU.GetD(1) - vn.Frame[3]/2
	})
	rt.AddMethod("UIView", "setBackgroundColor:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).BgColor = e.getColor(rt.CPU.X[2])
	})
	rt.AddMethod("UIView", "backgroundColor", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("UIView", "setTintColor:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).TintColor = e.getColor(rt.CPU.X[2])
	})
	rt.AddMethod("UIView", "setHidden:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).Hidden = rt.CPU.X[2] != 0
	})
	rt.AddMethod("UIView", "isHidden", func(rt *objc.Runtime, self uint64, sel string) {
		if e.getView(self).Hidden {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("UIView", "setAlpha:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).Alpha = rt.CPU.GetD(0)
	})
	rt.AddMethod("UIView", "alpha", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, e.getView(self).Alpha)
	})
	rt.AddMethod("UIView", "setTag:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).Tag = int64(rt.CPU.X[2])
	})
	rt.AddMethod("UIView", "tag", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(e.getView(self).Tag)
	})
	rt.AddMethod("UIView", "layer", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		if vn.Layer == 0 {
			vn.Layer = rt.AllocHostObj("CALayer", vn)
		}
		rt.CPU.X[0] = vn.Layer
	})
	rt.AddMethod("UIView", "addSubview:", func(rt *objc.Runtime, self uint64, sel string) {
		sub := rt.CPU.X[2]
		if sub == 0 || sub == self {
			return
		}
		parent := e.getView(self)
		child := e.getView(sub)
		for p := self; p != 0; p = e.getView(p).Superview {
			if p == sub {
				return
			}
		}
		if child.Superview != 0 && child.Superview != self {
			e.detachChild(e.getView(child.Superview), sub)
		}
		child.Superview = self
		for _, s := range parent.Subviews {
			if s == sub {
				return
			}
		}
		parent.Subviews = append(parent.Subviews, sub)
		e.invalidateConstraints(parent)
		e.notifySafeAreaChanges(child)
	})
	rt.AddMethod("UIView", "insertSubview:atIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "addSubview:", rt.CPU.X[2])
	})
	rt.AddMethod("UIView", "insertSubview:belowSubview:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "addSubview:", rt.CPU.X[2])
	})
	rt.AddMethod("UIView", "insertSubview:aboveSubview:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CallObjC(self, "addSubview:", rt.CPU.X[2])
	})
	rt.AddMethod("UIView", "bringSubviewToFront:", func(rt *objc.Runtime, self uint64, sel string) {
		sub := rt.CPU.X[2]
		parent := e.getView(self)
		out := parent.Subviews[:0]
		found := false
		for _, s := range parent.Subviews {
			if s == sub {
				found = true
				continue
			}
			out = append(out, s)
		}
		if found {
			out = append(out, sub)
		}
		parent.Subviews = out
	})
	rt.AddMethod("UIView", "removeFromSuperview", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		var containsView func(uint64, uint64) bool
		containsView = func(root, target uint64) bool {
			if root == 0 || target == 0 {
				return false
			}
			if root == target {
				return true
			}
			for _, sub := range e.getView(root).Subviews {
				if containsView(sub, target) {
					return true
				}
			}
			return false
		}
		if e.ActiveWebView != 0 && containsView(self, e.ActiveWebView) {
			e.ActiveWebHTML = ""
			e.ActiveWebURL = ""
		}
		if vn.Superview != 0 {
			p := e.getView(vn.Superview)
			e.detachChild(p, self)
			vn.Superview = 0
		}
		e.endEditingInView(self, true)
	})
	rt.AddMethod("UIView", "nextResponder", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		if vn.OwnerVC != 0 {
			rt.CPU.X[0] = vn.OwnerVC
			return
		}
		rt.CPU.X[0] = vn.Superview
	})
	rt.AddMethod("UIView", "superview", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.getView(self).Superview
	})
	rt.AddMethod("UIView", "subviews", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.getView(self).Subviews)
	})
	rt.AddMethod("UIView", "window", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		for ptr := self; ptr != 0; ptr = e.getView(ptr).Superview {
			if rt.IsKindOfClass(ptr, rt.Classes["UIWindow"]) {
				rt.CPU.X[0] = ptr
				break
			}
		}
	})
	rt.AddMethod("UIView", "viewWithTag:", func(rt *objc.Runtime, self uint64, sel string) {
		tag := int64(rt.CPU.X[2])
		var walk func(uint64) uint64
		walk = func(p uint64) uint64 {
			vn := e.getView(p)
			if vn.Tag == tag {
				return p
			}
			for _, c := range vn.Subviews {
				if r := walk(c); r != 0 {
					return r
				}
			}
			return 0
		}
		rt.CPU.X[0] = walk(self)
	})
	e.registerViewConversion()
	e.registerViewHitTesting()
	rt.AddMethod("UIView", "setClipsToBounds:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIView", "setAutoresizingMask:", func(rt *objc.Runtime, self uint64, sel string) {})

	rt.AddMethod("UIView", "setUserInteractionEnabled:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).UserInteraction = rt.CPU.X[2] != 0
	})
	rt.AddMethod("UIView", "isUserInteractionEnabled", func(rt *objc.Runtime, self uint64, sel string) {
		if e.getView(self).UserInteraction {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("UIView", "setContentMode:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIView", "addGestureRecognizer:", func(rt *objc.Runtime, self uint64, sel string) {
		gr := rt.CPU.X[2]
		if ho := rt.GetHostObj(gr); ho != nil {
			if t, ok := ho.Data.(UIActionTarget); ok {
				vn := e.getView(self)
				vn.Targets = append(vn.Targets, t)
			}
		}
	})
	rt.AddMethod("UIGestureRecognizer", "initWithTarget:action:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = UIActionTarget{
			Target: rt.CPU.X[2],
			Action: rt.SelectorName(rt.CPU.X[3]),
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIGestureRecognizer", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIGestureRecognizer", "setEnabled:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIGestureRecognizer", "isEnabled", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("UIGestureRecognizer", "setCancelsTouchesInView:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIGestureRecognizer", "setDelaysTouchesBegan:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIGestureRecognizer", "setDelaysTouchesEnded:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIGestureRecognizer", "view", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("UIBlurEffect", "effectWithStyle:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIBlurEffect", nil)
	})
	rt.AddClassMethod("UIBlurEffect", "effectWithStyle:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIBlurEffect", nil)
	})
	rt.AddMethod("UIVisualEffectView", "initWithEffect:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self)
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIVisualEffectView", "contentView", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIActivityIndicatorView", "setActivityIndicatorViewStyle:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIActivityIndicatorView", "startAnimating", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIActivityIndicatorView", "stopAnimating", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIActivityIndicatorView", "isAnimating", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("UIView", "setNeedsLayout", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIView", "layoutIfNeeded", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		e.layoutTree(e.layoutRequestRoot(v))
		e.notifySafeAreaChanges(v)
		rt.CallObjC(self, "layoutSubviews")
	})
	rt.AddMethod("UIView", "layoutSubviews", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIView", "sizeToFit", func(rt *objc.Runtime, self uint64, sel string) {})
	e.registerConstraints()
	e.registerLayoutContent()
	rt.AddClassMethod("UIView", "animateWithDuration:animations:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.InvokeBlock(rt.CPU.X[2])
	})
	rt.AddClassMethod("UIView", "animateWithDuration:animations:completion:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.InvokeBlock(rt.CPU.X[2])
		if rt.CPU.X[3] != 0 {
			rt.InvokeBlock(rt.CPU.X[3], 1)
		}
	})
	rt.AddClassMethod("UIView", "animateWithDuration:delay:options:animations:completion:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.InvokeBlock(rt.CPU.X[3])
		if rt.CPU.X[4] != 0 {
			rt.InvokeBlock(rt.CPU.X[4], 1)
		}
	})

	// UIWindow & UIScene
	rt.AddMethod("UISceneConnectionOptions", "URLContexts", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSSet", &nsArrayData{})
	})
	rt.AddMethod("UIWindow", "initWithWindowScene:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		sw, sh, _ := e.screenSize()
		vn.Frame = [4]float64{0, 0, sw, sh}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIWindow", "setRootViewController:", func(rt *objc.Runtime, self uint64, _ string) {
		next, previous := rt.CPU.X[2], e.RootVC
		if next == previous || e.controllerTransition {
			return
		}
		e.KeyWindow = self
		v := e.getView(self)
		if v.Frame[2] == 0 {
			sw, sh, _ := e.screenSize()
			v.Frame = [4]float64{0, 0, sw, sh}
			v.Bounds = v.Frame
		}
		if presented := e.presentedOnChain(previous); presented != 0 {
			e.dismissController(previous, 0, 0, false)
		}
		e.RootVC = next
		mount := func() {
			if view := e.getVCView(previous); view != 0 {
				rt.CallObjC(view, "removeFromSuperview")
			}
			if next != 0 {
				e.mountWindowController(self, next)
			}
		}
		if e.windowVisible {
			e.transitionControllers(previous, next, 0, mount)
		} else {
			mount()
		}
	})
	rt.AddMethod("UIWindow", "rootViewController", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.RootVC
	})
	rt.AddMethod("UIWindow", "windowScene", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.activeWindowScene()
	})
	rt.AddMethod("UIWindow", "isKeyWindow", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = boolInt(self != 0 && self == e.KeyWindow)
	})
	rt.AddMethod("UIWindow", "makeKeyAndVisible", func(rt *objc.Runtime, self uint64, sel string) {
		e.KeyWindow = self
		if !e.windowVisible {
			e.windowVisible = true
			e.transitionControllers(0, e.visibleControllerRoot(), 0, nil)
		}
	})

	// UIViewController & UINavigationController
	rt.AddMethod("UIViewController", "init", func(rt *objc.Runtime, self uint64, sel string) {
		e.getVC(self)
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIViewController", "initWithNibName:bundle:", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		vc.nibName = rt.GoString(rt.CPU.X[2])
		vc.nibBundle = rt.CPU.X[3]
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIViewController", "nibName", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		if name := e.getVC(self).nibName; name != "" {
			rt.CPU.X[0] = rt.MakeNSString(path.Base(name)) // a storyboard's nibs carry its directory
		}
	})
	rt.AddMethod("UIViewController", "nibBundle", func(rt *objc.Runtime, self uint64, _ string) {
		bundle := e.getVC(self).nibBundle
		if bundle == 0 {
			bundle = rt.CallObjC(rt.Classes["NSBundle"].Addr, "mainBundle")
		}
		rt.CPU.X[0] = bundle
	})
	rt.AddMethod("UIViewController", "view", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		if !vc.ViewLoaded && !vc.loadingView {
			vc.loadingView = true
			if vc.View == 0 {
				rt.CallObjC(self, "loadView")
			}
			if vc.View == 0 {
				sw, sh, _ := e.screenSize()
				rt.WriteRectRegs(0, 0, sw, sh)
				vc.View = rt.CallObjC(rt.AllocHostObj("UIView", nil), "initWithFrame:")
			}
			e.getView(vc.View).OwnerVC = self
			vc.loadingView, vc.ViewLoaded = false, true
			rt.CallObjC(self, "viewDidLoad")
		}
		rt.CPU.X[0] = vc.View
	})
	rt.AddMethod("UIViewController", "loadViewIfNeeded", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CallObjC(self, "view")
	})
	rt.AddMethod("UIViewController", "loadView", func(rt *objc.Runtime, self uint64, _ string) {
		vc := e.getVC(self)
		if vc.View == 0 && vc.nibName != "" {
			e.loadControllerNib(self, vc)
		}
		if vc.View == 0 {
			v := rt.AllocHostObj("UIView", nil)
			vn := e.getView(v)
			sw, sh, _ := e.screenSize()
			vn.Frame = [4]float64{0, 0, sw, sh}
			vc.View = v
		}
	})
	rt.AddMethod("UIViewController", "setView:", func(rt *objc.Runtime, self uint64, sel string) {
		vc := e.getVC(self)
		vc.View = rt.CPU.X[2]
		if vc.View == 0 {
			vc.ViewLoaded = false
		} else {
			e.getView(vc.View).OwnerVC = self
		}
	})
	rt.AddMethod("UIViewController", "isViewLoaded", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(e.getVC(self).View != 0)
	})
	rt.AddMethod("UIViewController", "viewIfLoaded", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getVC(self).View
	})
	rt.AddMethod("UIViewController", "parentViewController", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.controllerParent(self)
	})
	rt.AddMethod("UIViewController", "viewDidLoad", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "viewWillAppear:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "viewDidAppear:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "viewWillDisappear:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "viewDidDisappear:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "viewWillLayoutSubviews", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "viewDidLayoutSubviews", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIViewController", "setTitle:", func(rt *objc.Runtime, self uint64, sel string) {
		vc := e.getVC(self)
		vc.Title = rt.GoString(rt.CPU.X[2])
		if vc.navigationItem != 0 {
			navigationItem(rt, vc.navigationItem).title = vc.Title
		}
		if vc.tabBarItem != 0 {
			tabBarItem(rt, vc.tabBarItem).title = vc.Title
		}
	})
	rt.AddMethod("UIViewController", "title", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.getVC(self).Title)
	})
	rt.AddMethod("UIViewController", "navigationController", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.getVC(self).NavVC
	})
	rt.AddMethod("UIViewController", "setEdgesForExtendedLayout:", func(rt *objc.Runtime, self uint64, sel string) {})
	e.registerControllerPresentation()
	e.registerNavigationController()
	e.registerNavigationItems()
	e.registerTabBarController()
	e.registerSafeAreaMethods()

	// UIAlertController / UIAlertAction
	rt.AddClassMethod("UIAlertController", "alertControllerWithTitle:message:preferredStyle:", func(rt *objc.Runtime, self uint64, sel string) {
		ac := rt.AllocHostObj("UIAlertController", &UIVCData{
			AlertTitle:   rt.GoString(rt.CPU.X[2]),
			AlertMessage: rt.GoString(rt.CPU.X[3]),
		})
		rt.CPU.X[0] = ac
	})
	rt.AddMethod("UIAlertController", "addAction:", func(rt *objc.Runtime, self uint64, sel string) {
		vc := e.getVC(self)
		vc.AlertActions = append(vc.AlertActions, rt.CPU.X[2])
	})
	rt.AddMethod("UIAlertController", "addTextFieldWithConfigurationHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		tf := rt.AllocHostObj("UITextField", nil)
		e.getView(tf)
		vc := e.getVC(self)
		vc.AlertFields = append(vc.AlertFields, tf)
		if cb := rt.CPU.X[2]; cb != 0 {
			rt.InvokeBlock(cb, tf)
		}
	})
	rt.AddMethod("UIAlertController", "textFields", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.getVC(self).AlertFields)
	})
	rt.AddClassMethod("UIAlertAction", "actionWithTitle:style:handler:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIAlertAction", &UIAlertActionData{
			Title:   rt.GoString(rt.CPU.X[2]),
			Style:   int64(rt.CPU.X[3]),
			Handler: rt.CopyBlock(rt.CPU.X[4]),
		})
	})

	rt.AddMethod("UIAlertAction", "isEnabled", func(rt *objc.Runtime, self uint64, sel string) {
		if data, ok := rt.GetHostObj(self).Data.(*UIAlertActionData); ok {
			rt.CPU.X[0] = boolInt(!data.Disabled)
		}
	})
	rt.AddMethod("UIAlertAction", "setEnabled:", func(rt *objc.Runtime, self uint64, sel string) {
		if data, ok := rt.GetHostObj(self).Data.(*UIAlertActionData); ok {
			data.Disabled = rt.CPU.X[2] == 0
		}
	})

	// UIControl
	rt.AddMethod("UIControl", "addTarget:action:forControlEvents:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		vn.Targets = append(vn.Targets, UIActionTarget{
			Target: rt.CPU.X[2],
			Action: rt.SelectorName(rt.CPU.X[3]),
			Events: rt.CPU.X[4],
		})
	})
	rt.AddMethod("UIControl", "setEnabled:", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		v.Enabled = rt.CPU.X[2] != 0
		if !v.Enabled && e.firstResponder == self {
			e.endTextEditing(self, true)
		}
	})
	rt.AddMethod("UIControl", "isEnabled", func(rt *objc.Runtime, self uint64, sel string) {
		if e.getView(self).Enabled {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("UIControl", "setSelected:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).Selected = rt.CPU.X[2] != 0
	})
	rt.AddMethod("UIControl", "isSelected", func(rt *objc.Runtime, self uint64, sel string) {
		if e.getView(self).Selected {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})

	// UIButton
	rt.AddClassMethod("UIButton", "buttonWithType:", func(rt *objc.Runtime, self uint64, sel string) {
		b := rt.AllocHostObj("UIButton", nil)
		e.getView(b)
		rt.CPU.X[0] = b
	})
	rt.AddMethod("UIButton", "setTitle:forState:", func(rt *objc.Runtime, self uint64, sel string) {
		if rt.CPU.X[3] == 0 || e.getView(self).Text == "" {
			v := e.getView(self)
			if text := rt.GoString(rt.CPU.X[2]); v.Text != text {
				v.Text = text
				e.invalidateLayoutContent(v)
			}
		}
	})
	rt.AddMethod("UIButton", "titleForState:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.getView(self).Text)
	})
	rt.AddMethod("UIButton", "currentTitle", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.getView(self).Text)
	})
	rt.AddMethod("UIButton", "setTitleColor:forState:", func(rt *objc.Runtime, self uint64, sel string) {
		if rt.CPU.X[3] == 0 {
			e.getView(self).TextColor = e.getColor(rt.CPU.X[2])
		}
	})
	rt.AddMethod("UIButton", "setImage:forState:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIButton", "setBackgroundImage:forState:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIButton", "setContentEdgeInsets:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIButton", "setContentHorizontalAlignment:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIButton", "setContentVerticalAlignment:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIButton", "titleLabel", func(rt *objc.Runtime, self uint64, sel string) {
		// Return self as label proxy so titleLabel.font = ... updates button font!
		rt.CPU.X[0] = self
	})

	// UILabel / UITextView / UITextField shared text methods
	for _, cls := range []string{"UILabel", "UITextView", "UITextField", "UIButton"} {
		rt.AddMethod(cls, "setText:", func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			if text := rt.GoString(rt.CPU.X[2]); v.Text != text {
				v.Text = text
				e.invalidateLayoutContent(v)
			}
		})
		rt.AddMethod(cls, "text", func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = rt.MakeNSString(e.getView(self).Text)
		})
		rt.AddMethod(cls, "setFont:", func(rt *objc.Runtime, self uint64, sel string) {
			if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
				if f, ok := ho.Data.(*UIFontVal); ok {
					v := e.getView(self)
					if v.Font != f {
						v.Font = f
						e.invalidateLayoutContent(v)
					}
				}
			}
		})
		rt.AddMethod(cls, "font", func(rt *objc.Runtime, self uint64, sel string) {
			f := e.getView(self).Font
			if f == nil {
				f = &UIFontVal{Name: "system", Size: 14, Weight: 400}
			}
			rt.CPU.X[0] = rt.AllocHostObj("UIFont", f)
		})
		rt.AddMethod(cls, "setTextColor:", func(rt *objc.Runtime, self uint64, sel string) {
			e.getView(self).TextColor = e.getColor(rt.CPU.X[2])
		})
		rt.AddMethod(cls, "setTextAlignment:", func(rt *objc.Runtime, self uint64, sel string) {
			e.getView(self).TextAlign = int64(rt.CPU.X[2])
		})
		rt.AddMethod(cls, "numberOfLines", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = uint64(e.getView(self).NumLines) })
		rt.AddMethod(cls, "setNumberOfLines:", func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			if lines := int64(rt.CPU.X[2]); v.NumLines != lines {
				v.NumLines = lines
				e.invalidateLayoutContent(v)
			}
		})
		rt.AddMethod(cls, "setLineBreakMode:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setAdjustsFontSizeToFitWidth:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setEditable:", func(rt *objc.Runtime, self uint64, sel string) {
			e.getView(self).Editable = rt.CPU.X[2] != 0
		})
		rt.AddMethod(cls, "setSelectable:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setPlaceholder:", func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			if text := rt.GoString(rt.CPU.X[2]); text != v.Placeholder {
				v.Placeholder = text
				e.invalidateLayoutContent(v)
			}
		})
		rt.AddMethod(cls, "setBorderStyle:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setAutocorrectionType:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setAutocapitalizationType:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setClearButtonMode:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setReturnKeyType:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setKeyboardType:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "scrollRangeToVisible:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setTextContainerInset:", func(rt *objc.Runtime, self uint64, sel string) {})
		rt.AddMethod(cls, "setAttributedText:", func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			if text := rt.GoString(rt.CallObjC(rt.CPU.X[2], "string")); text != v.Text {
				v.Text = text
				e.invalidateLayoutContent(v)
			}
		})
	}

	e.registerTextField()

	// UISegmentedControl
	rt.AddMethod("UISegmentedControl", "initWithItems:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		items := e.ReadNSArray(rt.CPU.X[2])
		vn.Segments = make([]string, len(items))
		for i, it := range items {
			vn.Segments[i] = rt.GoString(it)
		}
		vn.SelectedSegment = 0
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UISegmentedControl", "setSelectedSegmentIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self).SelectedSegment = int64(rt.CPU.X[2])
	})
	rt.AddMethod("UISegmentedControl", "selectedSegmentIndex", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(e.getView(self).SelectedSegment)
	})
	rt.AddMethod("UISegmentedControl", "numberOfSegments", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(e.getView(self).Segments))
	})
	rt.AddMethod("UISegmentedControl", "setTitleTextAttributes:forState:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UISegmentedControl", "setSelectedSegmentTintColor:", func(rt *objc.Runtime, self uint64, sel string) {})

	// UIScrollView / UIStackView / UIImageView
	rt.AddMethod("UIScrollView", "setShowsVerticalScrollIndicator:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIScrollView", "setShowsHorizontalScrollIndicator:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIScrollView", "setBounces:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIScrollView", "bounces", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("UIScrollView", "setBouncesZoom:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UIScrollView", "bouncesZoom", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("UIScrollView", "minimumZoomScale", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.V[0][0] = math.Float64bits(1.0) })
	rt.AddMethod("UIScrollView", "maximumZoomScale", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.V[0][0] = math.Float64bits(1.0) })
	rt.AddMethod("UIScrollView", "zoomScale", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.V[0][0] = math.Float64bits(1.0) })
	rt.AddMethod("UIScrollView", "pinchGestureRecognizer", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if ho.Props["pinchGR"] == 0 {
			ho.Props["pinchGR"] = rt.AllocHostObj("UIPinchGestureRecognizer", nil)
		}
		rt.CPU.X[0] = ho.Props["pinchGR"]
	})
	e.registerScrollView()
	e.registerStackView()
	e.registerTableView()
	rt.AddMethod("UIImageView", "initWithImage:", func(rt *objc.Runtime, self uint64, sel string) {
		e.getView(self)
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIImageView", "setImage:", func(rt *objc.Runtime, self uint64, sel string) {})
}

func (e *Env) screenSize() (float64, float64, float64) {
	w := e.LogicalWidth
	if w <= 0 {
		w = 390
	}
	h := e.LogicalHeight
	if h <= 0 {
		h = 844
	}
	sc := e.ScreenScale
	if sc <= 0 {
		sc = 3.0
	}
	return w, h, sc
}

// SetLogicalViewport updates the live iOS logical point dimensions & scale.
// When relayout is true, updates keyWindow + root/presented VC view frames and
// dispatches viewWillLayoutSubviews / viewDidLayoutSubviews to responsive VCs.
func (e *Env) SetLogicalViewport(w, h, scale float64, relayout bool) {
	if w < 120 {
		w = 390
	}
	if h < 120 {
		h = 844
	}
	if scale < 1.0 {
		scale = 3.0
	}
	changed := math.Abs(e.LogicalWidth-w) > 0.5 || math.Abs(e.LogicalHeight-h) > 0.5 || math.Abs(e.ScreenScale-scale) > 0.05
	e.LogicalWidth = w
	e.LogicalHeight = h
	e.ScreenScale = scale
	if !relayout || !changed || e.RT == nil {
		return
	}
	e.runInRunLoopCycle(func() {
		frame := [4]float64{0, 0, w, h}
		if e.KeyWindow != 0 {
			wn := e.getView(e.KeyWindow)
			wn.Frame = frame
			wn.Bounds[2], wn.Bounds[3] = w, h
			frame[0], frame[1] = wn.Bounds[0], wn.Bounds[1]
		}
		for root := e.RootVC; root != 0 && !e.isAlertController(root); root = e.presentedOnChain(root) {
			e.resizeControllerView(root, frame)
			chain := e.controllerChain(root)
			for _, ptr := range chain {
				if e.getVC(ptr).ViewLoaded {
					e.RT.CallObjC(ptr, "viewWillLayoutSubviews")
				}
			}
			if view := e.getView(e.getVCView(root)); view != nil {
				e.layoutTree(view)
				e.notifySafeAreaChanges(view)
			}
			for i := len(chain) - 1; i >= 0; i-- {
				if ptr := chain[i]; e.getVC(ptr).ViewLoaded {
					e.RT.CallObjC(ptr, "viewDidLayoutSubviews")
				}
			}
		}
		if e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
	})
}

// ExportUI builds a JSON-serializable snapshot of the active UIWindow tree + any presented UIAlertController.
func (e *Env) ExportUI() UISnapshot {
	snap := UISnapshot{}
	snap.CanGoBack = e.canNavigateBack()
	snap.NavigationButtons = e.navigationButtonSnapshot()
	snap.TabBar = e.tabBarSnapshot()
	snap.ModalPtr = e.getVCView(e.PresentedVC)
	for ptr := e.visibleControllerRoot(); ptr != 0; {
		vc := e.getVC(ptr)
		if vc.Title != "" {
			snap.Title = vc.Title
		}
		if e.isNavigationController(ptr) {
			snap.NavigationBarHidden = vc.navigationBarHidden
		}
		ptr = e.activeControllerChild(ptr, vc)
	}
	var walk func(uint64, *layoutCache, [2]float64, bool) *UISnapshotNode
	walk = func(ptr uint64, scope *layoutCache, origin [2]float64, laidOut bool) *UISnapshotNode {
		if ptr == 0 {
			return nil
		}
		vn := e.getView(ptr)
		if !laidOut {
			scope = e.layoutChildren(vn, scope)
			if len(vn.Subviews) != 0 &&
				((vn.stack != nil && e.stackNeedsDescendantBaselines(vn.stack)) || vn.forwardedBaselineCache(scope) != nil) {
				// These layouts need descendant frames before we can export
				// their final coordinates. Other views still lay out as we walk.
				e.layoutDescendants(vn, scope)
				laidOut = true
			}
		}
		node := &UISnapshotNode{
			ID:              fmt.Sprintf("v_%x", ptr),
			Ptr:             ptr,
			Class:           vn.ClassName,
			X:               vn.Frame[0] - origin[0],
			Y:               vn.Frame[1] - origin[1],
			W:               vn.Frame[2],
			H:               vn.Frame[3],
			Transform:       vn.transform,
			TouchEvents:     e.snapshotTouchEvents(vn),
			Hidden:          vn.Hidden,
			Alpha:           vn.Alpha,
			BorderWidth:     vn.BorderWidth,
			CornerRadius:    vn.CornerRadius,
			Text:            vn.Text,
			Placeholder:     vn.Placeholder,
			TextAlign:       vn.TextAlign,
			NumLines:        vn.NumLines,
			Editable:        vn.Editable,
			TextField:       vn.textField != nil,
			Focused:         e.firstResponder == ptr,
			Enabled:         vn.Enabled,
			Segments:        vn.Segments,
			SelectedSegment: vn.SelectedSegment,
			HasAction:       len(vn.Targets) > 0,
			VideoURL:        vn.VideoURL,
			WebURL:          vn.WebURL,
			WebHTML:         vn.WebHTML,
			WebBaseURL:      vn.WebBaseURL,
			WebRevision:     vn.WebRevision,
		}
		if vn.WebHTML != "" || vn.WebURL != "" {
			node.WebUserAgent = e.effectiveWebViewUserAgent(ptr)
		}
		if vn.textField != nil {
			node.SecureTextEntry = vn.textField.secure
		}
		if t := vn.table; t != nil {
			height := t.extent()
			node.Collection = t.grid != nil
			node.TableHorizontal = t.axis() == 0
			node.TableHeight = &height
			node.TableOffset = t.offset
		}
		if e.isOrdinaryScrollView(ptr) {
			node.Scroll = e.scrollViewSnapshot(vn)
		}
		if vn.cell != nil {
			node.TableRow = vn.cell.path
		}
		if vn.BgColor != nil {
			node.BgColor = vn.BgColor.CSS()
		}
		if vn.TextColor != nil {
			node.TextColor = vn.TextColor.CSS()
		}
		if vn.BorderColor != nil {
			node.BorderColor = vn.BorderColor.CSS()
		}
		if vn.Font != nil {
			node.FontSize = vn.Font.Size
			node.FontWeight = vn.Font.Weight
		}
		childOrigin := [2]float64{vn.Bounds[0], vn.Bounds[1]}
		if node.Scroll != nil {
			// Browser scroll containers apply the content offset themselves.
			childOrigin = [2]float64{}
		}
		for _, sub := range vn.Subviews {
			node.Children = append(node.Children, walk(sub, scope, childOrigin, laidOut))
		}
		return node
	}
	if e.KeyWindow != 0 {
		snap.Root = walk(e.KeyWindow, nil, [2]float64{}, false)
	}
	if e.ActiveAlert != 0 {
		avc := e.getVC(e.ActiveAlert)
		al := &UIAlertSnapshot{
			DialogID: e.alertSerial,
			Ptr:      e.ActiveAlert,
			Title:    avc.AlertTitle,
			Message:  avc.AlertMessage,
			HasText:  len(avc.AlertFields) > 0,
		}
		if len(avc.AlertFields) > 0 {
			tf := e.getView(avc.AlertFields[0])
			al.Prompt = tf.Placeholder
			al.InitialText = tf.Text
			for _, ptr := range avc.AlertFields {
				f := e.getView(ptr)
				al.Inputs = append(al.Inputs, UIAlertInput{Hint: f.Placeholder, InitialText: f.Text, Secure: f.textField != nil && f.textField.secure})
			}
		}
		if ho := e.RT.GetHostObj(e.ActiveAlert); ho != nil {
			if cvc := ho.Props["contentViewController"]; cvc != 0 {
				var scanTV func(uint64)
				scanTV = func(ptr uint64) {
					if ptr == 0 {
						return
					}
					vn := e.getView(ptr)
					if vn.ClassName == "UITextView" {
						al.HasText = true
						al.Multiline = true
						if vn.Text != "" {
							al.InitialText = vn.Text
						}
					}
					for _, s := range vn.Subviews {
						scanTV(s)
					}
				}
				scanTV(e.getVC(cvc).View)
			}
		}
		for _, actPtr := range avc.AlertActions {
			if ho := e.RT.GetHostObj(actPtr); ho != nil {
				if ad, ok := ho.Data.(*UIAlertActionData); ok {
					al.Actions = append(al.Actions, ad.Title)
					al.Disabled = append(al.Disabled, ad.Disabled)
					style := "default"
					switch ad.Style {
					case 1:
						style = "cancel"
					case 2:
						style = "destructive"
					}
					al.ActionStyles = append(al.ActionStyles, style)
				}
			}
		}
		snap.Alert = al
	}
	if e.PresentedVC != 0 {
		cls := e.RT.GetObjectClass(e.PresentedVC)
		vcName := "UIViewController"
		if cls != nil {
			vcName = cls.Name
		}
		ov := &UIModalOverlay{
			VCClass:    vcName,
			VideoURL:   e.ActiveVideoURL,
			VideoEnded: e.VideoEnded,
			WebURL:     e.ActiveWebURL,
			WebHTML:    e.ActiveWebHTML,
			WebBaseURL: e.ActiveWebBase,
		}
		pvc := e.getVC(e.PresentedVC)
		if vcName == "UINavigationController" && len(pvc.Children) > 0 {
			topVC := e.getVC(pvc.Children[len(pvc.Children)-1])
			ov.IsModalSheet = true
			ov.SheetTitle = topVC.Title
			if topVC.View != 0 {
				var findText func(uint64)
				findText = func(ptr uint64) {
					if ptr == 0 || ov.SheetBody != "" {
						return
					}
					vn := e.getView(ptr)
					if vn.ClassName == "UITextView" && vn.Text != "" {
						ov.SheetBody = vn.Text
						return
					}
					for _, s := range vn.Subviews {
						findText(s)
					}
				}
				findText(topVC.View)
			}
		}
		// Extract text labels & buttons inside the presented VC
		var collectTexts func(uint64)
		collectTexts = func(ptr uint64) {
			if ptr == 0 {
				return
			}
			vn := e.getView(ptr)
			if vn.Text != "" {
				ov.Texts = append(ov.Texts, vn.Text)
				if vn.ClassName == "UIButton" && ov.CardCTA == "" {
					ov.CardCTA = vn.Text
				} else if ov.CardTitle == "" {
					ov.CardTitle = vn.Text
				} else if ov.CardDesc == "" && vn.Text != ov.CardTitle {
					ov.CardDesc = vn.Text
				}
			}
			if vn.WebHTML != "" && ov.WebHTML == "" {
				ov.WebHTML = vn.WebHTML
			}
			for _, s := range vn.Subviews {
				collectTexts(s)
			}
		}
		if pvc != nil && pvc.View != 0 {
			collectTexts(pvc.View)
		}
		textOnlySheet := ov.IsModalSheet && ov.SheetBody != "" && ov.CardCTA == "" && snap.NavigationButtons == nil
		if (!ov.VideoEnded && ov.VideoURL != "") || ov.WebHTML != "" || ov.WebURL != "" || textOnlySheet {
			snap.Overlay = ov
		}
	}
	snap.WebView = e.ExportActiveWebView()
	return snap
}

// DismissPresentedVC closes the currently presented modal view controller.
func (e *Env) DismissPresentedVC() bool {
	e.beginNavigationInput()
	defer e.finishNavigationInput()
	modal := e.PresentedVC
	if e.ActiveAlert != 0 {
		modal = e.ActiveAlert
	}
	if !e.dismissController(modal, 0, 0, true) {
		return false
	}
	e.RT.DrainQueues(2000)
	return true
}

// TapView fires UIControl target-action handlers on viewPtr (e.g. UIButton touchUpInside).
func (e *Env) TapView(viewPtr uint64) bool {
	e.beginNavigationInput()
	defer e.finishNavigationInput()
	if e.RT.IsKindOfClass(viewPtr, e.RT.Classes["UITabBarItem"]) {
		return e.tapTabBarItem(viewPtr)
	}
	if e.RT.IsKindOfClass(viewPtr, e.RT.Classes["UIBarButtonItem"]) {
		return e.tapNavigationItem(viewPtr)
	}
	if !e.canInteractWithView(viewPtr) {
		return false
	}
	vn := e.getView(viewPtr)
	if vn != nil && vn.textField != nil {
		return e.EditText(viewPtr, "focus", "")
	}
	if vn != nil && vn.Enabled && vn.cell != nil && vn.cell.path != 0 && vn.Superview != 0 {
		if vn.Hidden || vn.Alpha <= 0 {
			return false
		}
		path, parent := vn.cell.path, vn.Superview
		if t := e.getView(parent).table; t != nil {
			sel := "tableView:didSelectRowAtIndexPath:"
			rt := e.RT
			if t.grid != nil {
				sel = "collectionView:didSelectItemAtIndexPath:"
				const should = "collectionView:shouldSelectItemAtIndexPath:"
				if rt.LookupMethod(rt.GetObjectClass(t.delegate), should) != nil && rt.CallObjC(t.delegate, should, parent, path) == 0 {
					return false
				}
			}
			if vn.cell.path != path || vn.Superview != parent {
				return false
			}
			if prev := t.rows[t.index(rt, t.selected)]; prev != 0 {
				e.getView(prev).Selected = false
			}
			t.selected = path
			vn.Selected = true
			if rt.LookupMethod(rt.GetObjectClass(t.delegate), sel) != nil {
				rt.CallObjC(t.delegate, sel, parent, path)
			}
			e.RT.DrainQueues(2000)
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
			return true
		}
	}
	if vn == nil || !vn.Enabled || !e.sendControlActions(vn, controlTapEvents) {
		return false
	}
	e.RT.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

// SelectSegment selects index on a UISegmentedControl and triggers UIControlEventValueChanged.
func (e *Env) SelectSegment(viewPtr uint64, index int64) bool {
	vn := e.getView(viewPtr)
	if vn == nil || !e.canInteractWithView(viewPtr) {
		return false
	}
	vn.SelectedSegment = index
	e.sendControlActions(vn, controlValueChanged)
	e.RT.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

// TapAlertAction triggers an action button on the currently presented UIAlertController.
func (e *Env) TapAlertAction(index int, inputText string) bool {
	return e.SubmitAlert(0, index, []string{inputText})
}

// SubmitAlert ignores taps intended for an earlier presentation.
func (e *Env) SubmitAlert(id uint64, index int, values []string) bool {
	if e.ActiveAlert == 0 || (id != 0 && id != e.alertSerial) {
		return false
	}
	avc := e.getVC(e.ActiveAlert)
	if index < 0 || index >= len(avc.AlertActions) {
		return false
	}
	actPtr := avc.AlertActions[index]
	if ho := e.RT.GetHostObj(actPtr); ho != nil {
		if action, ok := ho.Data.(*UIAlertActionData); ok && action.Disabled {
			return false
		}
	}
	for i, ptr := range avc.AlertFields {
		if i >= len(values) {
			break
		}
		e.getView(ptr).Text = values[i]
	}
	if len(values) > 0 && len(avc.AlertFields) == 0 {
		inputText := values[0]
		if ho := e.RT.GetHostObj(e.ActiveAlert); ho != nil {
			if cvc := ho.Props["contentViewController"]; cvc != 0 {
				var setTV func(uint64)
				setTV = func(ptr uint64) {
					if ptr == 0 {
						return
					}
					vn := e.getView(ptr)
					if vn.ClassName == "UITextView" {
						vn.Text = inputText
					}
					for _, s := range vn.Subviews {
						setTV(s)
					}
				}
				setTV(e.getVC(cvc).View)
			}
		}
	}
	alert := e.ActiveAlert
	if !e.dismissController(alert, 0, 0, false) && e.ActiveAlert == alert {
		// Some runtime dialogs have no UIKit presenter.
		e.ActiveAlert = 0
	}
	e.runInRunLoopCycle(func() {
		if ho := e.RT.GetHostObj(actPtr); ho != nil {
			if ad, ok := ho.Data.(*UIAlertActionData); ok {
				if ad.HostFn != nil {
					ad.HostFn()
				} else if ad.Handler != 0 {
					e.RT.InvokeBlock(ad.Handler, actPtr)
				}
			}
		}
		e.RT.DrainQueues(2000)
	})
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return true
}

// FindViewByText finds the first clickable UIViewNode (or any UIViewNode) whose Text contains substr.
func (e *Env) FindViewByText(substr string) *UIViewNode {
	var fallback *UIViewNode
	var found *UIViewNode
	var walk func(uint64)
	walk = func(ptr uint64) {
		if ptr == 0 || found != nil {
			return
		}
		vn := e.getView(ptr)
		if strings.Contains(vn.Text, substr) {
			if len(vn.Targets) > 0 {
				found = vn
				return
			}
			if fallback == nil {
				fallback = vn
			}
		}
		for _, s := range vn.Subviews {
			walk(s)
		}
	}
	walk(e.KeyWindow)
	if found != nil {
		return found
	}
	return fallback
}

// FindViewByClass finds the first UIViewNode matching className.
func (e *Env) FindViewByClass(className string) *UIViewNode {
	var found *UIViewNode
	var walk func(uint64)
	walk = func(ptr uint64) {
		if ptr == 0 || found != nil {
			return
		}
		vn := e.getView(ptr)
		if vn.ClassName == className {
			found = vn
			return
		}
		for _, s := range vn.Subviews {
			walk(s)
		}
	}
	walk(e.KeyWindow)
	return found
}

func (e *Env) activeWindowScene() uint64 {
	if e.windowScene != 0 {
		return e.windowScene
	}
	if e.KeyWindow == 0 || e.RT == nil {
		return 0
	}
	if e.defaultWindowScene == 0 {
		e.defaultWindowScene = e.RT.AllocHostObj("UIWindowScene", nil)
	}
	return e.defaultWindowScene
}
