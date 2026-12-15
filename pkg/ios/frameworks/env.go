package frameworks

import (
	"bytes"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

type HTTPResponse struct {
	StatusCode int
	Headers    map[string]string
	Body       []byte
	Err        error
}

type HTTPFetchFunc func(method, url string, headers map[string]string, body []byte) HTTPResponse

type Env struct {
	RT             *objc.Runtime
	VFS            *VFS
	HTTPFetch      HTTPFetchFunc
	BundleID       string
	AppName        string
	ExecutableName string
	AppVersion     string
	BuildNumber    string
	ProcessArgs    []string

	// Shared runtime state
	UserDefaults  map[string]any
	Clipboard     string
	Notifications map[string][]notifObserver
	App             uint64
	AppDelegate     uint64
	KeyWindow       uint64
	RootVC          uint64
	PresentedVC     uint64
	ActiveAlert     uint64
	ActivePlayer    uint64
	ActiveVideoURL  string
	VideoEnded      bool
	ActiveWebView   uint64
	ActiveWebURL    string
	ActiveWebHTML   string
	ActiveWebBase   string

	// UI events callback (for Wasm browser bridge)
	OnUIUpdate  func()
	OnOpenURL   func(url string)
	OnPlayVideo func(url string, playerPtr uint64)
	OnLoadWeb   func(url string, html string, baseURL string, webViewPtr uint64)
	OnEvalJS    func(script string)
	OnLog       func(line string)
	OnNeedVSync func()

	// WKWebView scheme handlers & user content controllers
	wkSchemeHandlers map[uint64]map[string]uint64
	wkUserContent    map[uint64]*wkUserContentData
	webIpcMu         sync.Mutex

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

	// Hardware & Sensor Simulator
	HW         *hwsim.State
	motionMgrs []*iosMotionState
	locMgrs    []uint64

	// Open files (stdio FILE*)
	mu        sync.Mutex
	openFiles map[uint64]*openFile
	nextFD    uint64
	errnoAddr uint64
	tlsMap    map[uint64]uint64

	// Queues & dispatch
	MainQueueAddr uint64
	NextQueueID   uint64
	Timers        []*NSTimerData
	PumpThreads   func(maxRounds int)
	RunLoopReady  func()
}

type NSTimerData struct {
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

type openFile struct {
	Path   string
	Mode   string
	Buf    []byte
	Pos    int
	Dirty  bool
	EOF    bool
	Closed bool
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
	client := &http.Client{Timeout: 120 * time.Second}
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
	return e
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

func (e *Env) TickTimers() {
	list := append([]*NSTimerData(nil), e.Timers...)
	for _, td := range list {
		if td.Valid && td.Interval <= 10.0 {
			e.fireTimer(td)
		}
	}
	e.RT.DrainQueues(2000)
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
}
