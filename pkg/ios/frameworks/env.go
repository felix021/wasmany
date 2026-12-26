package frameworks

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/internal/guestcookie"
	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/ios/objc"
	"github.com/felix021/wasmany/pkg/netbus"
	"github.com/felix021/wasmany/pkg/preferences"
)

type HTTPResponse struct {
	StatusCode int
	Headers    map[string]string
	SetCookies []string
	URL        string
	Body       []byte
	Err        error
}

type HTTPFetchFunc func(method, url string, headers map[string]string, body []byte) HTTPResponse

type Env struct {
	RT          *objc.Runtime
	VFS         *VFS
	closeSQLite func()
	HTTPFetch   HTTPFetchFunc
	// DisableAutomaticCookies is set by transports that cannot safely bind
	// redirects and response headers to the guest's URL.
	DisableAutomaticCookies bool
	localCookies            guestcookie.Jar
	BundleID                string
	AppName                 string
	ExecutableName          string
	AppVersion              string
	BuildNumber             string
	ProcessArgs             []string

	// Shared runtime state
	UserDefaults       map[string]any
	registeredDefaults map[string]uint64
	SavePreferences    preferences.Save
	clipMu             sync.RWMutex
	Clipboard          string
	Notifications      map[string][]notifObserver
	App                uint64
	AppDelegate        uint64
	appState           uint64
	windowScene        uint64
	defaultWindowScene uint64
	sceneDelegate      uint64
	KeyWindow          uint64
	firstResponder     uint64
	RootVC             uint64
	PresentedVC        uint64
	ActiveAlert        uint64
	alertSerial        uint64
	OnAwaitAlert       func()
	OnAwaitIPC         func()
	Stopped            atomic.Bool
	ActivePlayer       uint64
	ActiveVideoURL     string
	VideoEnded         bool
	ActiveWebView      uint64
	ActiveWebURL       string
	ActiveWebHTML      string
	ActiveWebBase      string

	navigationMemory     navigationMemory
	windowVisible        bool
	controllerTransition bool

	// UI events callback (for Wasm browser bridge)
	OnUIUpdate       func()
	OnOpenURL        func(url string)
	OnClipboardWrite func(text string)
	OnPlayVideo func(url string, playerPtr uint64)
	OnLoadWeb      func(url string, html string, baseURL string, webViewPtr uint64)
	OnEvalJS       func(script string)
	OnEvaluateJS   func(script string, viewID, revision, reqID uint64)
	OnLog          func(line string)
	OnNeedVSync    func()
	ReloadKeychain func()
	FlushOpenFiles func()

	// WKWebView scheme handlers, user content controllers & async JS eval callbacks
	wkSchemeHandlers  map[uint64]map[string]uint64
	wkUserContent     map[uint64]*wkUserContentData
	webEvalMu         sync.Mutex
	nextWebEvalID     uint64
	pendingWebEvals   map[uint64]pendingWebEval
	wkCustomUserAgent map[uint64]string
	wkAppNameForUA    map[uint64]string

	// Hardware Graphics & Audio Backends
	GLES          *gpu.GLESContext
	Canvas2D      *gpu.Canvas2D
	Audio         *gpu.AudioBridge
	SurfaceWidth  int32
	SurfaceHeight int32
	LogicalWidth  float64
	LogicalHeight float64
	ScreenScale   float64
	DisplayLinks  []*CADisplayLinkData
	ActiveMTKView uint64
	ActiveGLKView uint64
	MTKViews      map[uint64]*mtkViewData
	GLKViews      map[uint64]*glkViewData
	LastVSyncSec  float64

	activeViewTouches map[int32]activeViewTouch

	// Hardware & Sensor Simulator
	HW         *hwsim.State
	motionMgrs []*iosMotionState
	locMgrs    []uint64

	// Open files (stdio FILE*) & anonymous/file mmap tracking
	mu         sync.Mutex
	openFiles  map[uint64]*openFile
	nextFD     uint64
	errnoAddr  uint64
	tlsMap     map[uint64]uint64
	mmapMu     sync.Mutex
	mmapAllocs map[uint64]*darwinMmapAlloc

	// POSIX FDs & Darwin BSD Networking
	NetDialer    netbus.Dialer
	posixMu      sync.Mutex
	posixFDs     map[int32]*darwinFD
	nextPosixFD  int32
	dnsMu        sync.Mutex
	dnsHostIP    map[string]uint32
	dnsIPHost    map[uint32]string
	nextSynthIP  uint32
	nextEphPort  int
	activeNetOps int32

	// Queues & dispatch
	MainQueueAddr     uint64
	NextQueueID       uint64
	Timers            []*NSTimerData
	PumpThreads       func(maxRounds int) bool
	ParkCurrentWorker func(cond uint64)
	WakeWorkers       func(cond uint64, all bool)
	RunLoopReady      func()
	WithRunLoopCycle  func(fn func())
	PollCFTimers      func(now time.Time) bool
}

func (e *Env) runInRunLoopCycle(fn func()) {
	if fn == nil {
		return
	}
	if e != nil && e.WithRunLoopCycle != nil {
		e.WithRunLoopCycle(fn)
		return
	}
	fn()
}

type NSTimerData struct {
	due      time.Time
	Ptr      uint64
	Interval float64
	Repeats  bool
	Target   uint64
	Selector string
	Block    uint64
	Valid    bool
}

type notifObserver struct {
	Observer uint64
	Selector string
	Object   uint64
	Block    uint64
}

type pendingWebEval struct {
	cb       uint64
	viewID   uint64
	revision uint64
}

type openFile struct {
	Path   string
	Mode   string
	Buf    []byte
	Pos    int
	Dirty  bool
	EOF    bool
	Closed bool
}

func stripURLFetchRedirectCookies(next *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	// Headers were chosen for the original URL only. A redirect can
	// change the cookie's path, scheme, or host scope.
	next.Header.Del("Cookie")
	return nil
}

func DefaultHTTPFetch(method, url string, headers map[string]string, body []byte) HTTPResponse {
	if method == "" {
		method = "GET"
	}
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return HTTPResponse{Err: err}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 120 * time.Second, CheckRedirect: stripURLFetchRedirectCookies}
	resp, err := client.Do(req)
	if err != nil {
		return HTTPResponse{Err: err}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	hdrs := make(map[string]string)
	for k, v := range resp.Header {
		if len(v) > 0 {
			hdrs[k] = v[0]
		}
	}
	return HTTPResponse{
		StatusCode: resp.StatusCode,
		Headers:    hdrs,
		SetCookies: resp.Header.Values("Set-Cookie"),
		URL:        resp.Request.URL.String(),
		Body:       b,
		Err:        err,
	}
}

func NewEnv(rt *objc.Runtime, vfs *VFS) *Env {
	bundleID := "app.wasmany.sandbox"
	appName := "App"
	execName := "App"
	appVer := "1.0.0"
	buildNum := "1"
	if vfs != nil && len(vfs.InfoPlist) > 0 {
		if v := vfs.InfoPlist["CFBundleIdentifier"]; v != "" {
			bundleID = v
		}
		if v := vfs.InfoPlist["CFBundleExecutable"]; v != "" {
			execName = v
			appName = v
		}
		if v := vfs.InfoPlist["CFBundleDisplayName"]; v != "" {
			appName = v
		} else if v := vfs.InfoPlist["CFBundleName"]; v != "" {
			appName = v
		}
		if v := vfs.InfoPlist["CFBundleShortVersionString"]; v != "" {
			appVer = v
		}
		if v := vfs.InfoPlist["CFBundleVersion"]; v != "" {
			buildNum = v
		}
	}
	e := &Env{
		RT:             rt,
		VFS:            vfs,
		HW:             hwsim.New(),
		HTTPFetch:      DefaultHTTPFetch,
		BundleID:       bundleID,
		AppName:        appName,
		ExecutableName: execName,
		AppVersion:     appVer,
		BuildNumber:    buildNum,
		UserDefaults:   make(map[string]any),
		Notifications:  make(map[string][]notifObserver),
		openFiles:      make(map[uint64]*openFile),
		nextFD:         0x60000100,
		tlsMap:         make(map[uint64]uint64),
		NextQueueID:    1,
		SurfaceWidth:   760,
		SurfaceHeight:  1448,
		GLES:           gpu.NewGLESContext(nil, 760, 1448),
		Canvas2D:       gpu.NewCanvas2D(nil, 760, 1448),
		Audio:          gpu.NewAudioBridge(nil),
		MTKViews:       make(map[uint64]*mtkViewData),
		GLKViews:       make(map[uint64]*glkViewData),
	}
	e.RegisterLibSystem()
	e.RegisterSQLite()
	e.RegisterFoundation()
	e.RegisterUIKit()
	e.RegisterMediaAndMisc()
	e.RegisterGLESAndDisplay()
	e.RegisterMetal()
	e.RegisterHardwareAndSensors()
	e.registerDataConstants()
	rt.OnAttachImage = e.RegisterGuestPluginBridges
	return e
}

// SetClipboard updates UIPasteboard backing text under a leaf lock without touching session locks.
func (e *Env) SetClipboard(text string) {
	if e == nil {
		return
	}
	e.clipMu.Lock()
	e.Clipboard = text
	e.clipMu.Unlock()
}

// GetClipboard reads UIPasteboard backing text under a leaf lock.
func (e *Env) GetClipboard() string {
	if e == nil {
		return ""
	}
	e.clipMu.RLock()
	defer e.clipMu.RUnlock()
	return e.Clipboard
}

func (e *Env) EmitLog(line string) {
	e.RT.Log("%s", line)
	if e.OnLog != nil {
		e.OnLog(line)
	}
}

func (e *Env) fireTimer(td *NSTimerData) {
	if !td.Valid {
		return
	}
	if !td.Repeats {
		td.Valid = false
	}
	if td.Block != 0 {
		e.RT.InvokeBlock(td.Block, td.Ptr)
	} else if td.Target != 0 && td.Selector != "" {
		e.RT.CallObjC(td.Target, td.Selector, td.Ptr)
	}
}

func (e *Env) scheduleTimer(td *NSTimerData, now time.Time) {
	if !td.Valid || !td.due.IsZero() {
		return
	}
	td.due = now.Add(td.period())
	e.Timers = append(e.Timers, td)
}

func (td *NSTimerData) period() time.Duration {
	if td.Interval >= float64(1<<63-1)/float64(time.Second) {
		return 1<<63 - 1
	}
	return max(time.Millisecond, time.Duration(td.Interval*float64(time.Second)))
}

func (e *Env) TickTimers() { e.tickTimers(time.Now()) }

func (e *Env) fireDueTimers(now time.Time) bool {
	hasDue := false
	hasInvalid := false
	for _, td := range e.Timers {
		if !td.Valid {
			hasInvalid = true
		} else if !now.Before(td.due) {
			hasDue = true
		}
	}
	worked := false
	if hasDue {
		worked = e.fireDueTimersActive(now)
	} else if hasInvalid {
		live := e.Timers[:0]
		for _, td := range e.Timers {
			if td.Valid {
				live = append(live, td)
			}
		}
		clear(e.Timers[len(live):])
		e.Timers = live
	}
	if e.PollCFTimers != nil && e.PollCFTimers(now) {
		worked = true
	}
	return worked
}

func (e *Env) fireDueTimersActive(now time.Time) bool {
	worked := false
	e.runInRunLoopCycle(func() {
		// Callbacks may invalidate a later timer or append a new one. Only visit
		// the original set, then compact the live list including new additions.
		for _, td := range e.Timers {
			if !td.Valid || now.Before(td.due) {
				continue
			}
			if td.Repeats {
				period := td.period()
				td.due = now.Add(period - now.Sub(td.due)%period)
			}
			e.fireTimer(td)
			worked = true
		}
		live := e.Timers[:0]
		for _, td := range e.Timers {
			if td.Valid {
				live = append(live, td)
			}
		}
		clear(e.Timers[len(live):])
		e.Timers = live
	})
	return worked
}

func (e *Env) tickTimers(now time.Time) {
	worked := e.fireDueTimers(now)
	if e.PumpThreads != nil && e.PumpThreads(2) {
		worked = true
	}
	if e.RT.DrainQueues(2000) > 0 {
		worked = true
	}
	if worked && e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}
