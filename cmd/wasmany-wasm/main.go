//go:build js && wasm

package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/felix021/wasmany/internal/guesttime"
	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/netbus"
	"github.com/felix021/wasmany/pkg/preferences"
)

type urlRewrite struct {
	From string
	To   string
}

type splitPackage struct {
	Name  string
	Bytes []byte
}

type bootOptions struct {
	loadFiles     js.Value
	activityState []byte
	fileName      string
	surfW         int32
	surfH         int32
	logicalW      float64
	logicalH      float64
	screenScale   float64
	proxyPrefix   string
	origin        string
	authToken     string
	rewrites      []urlRewrite
	processArgs   []string
	savedPrefs    preferences.Snapshot
	savePrefs     preferences.Save
	initPrefs     map[string]map[string]any
	splits        []splitPackage
}

type unifiedSnapshot struct {
	Platform        string `json:"platform"` // "ios" | "android"
	AppName         string `json:"appName"`
	BundleID        string `json:"bundleId"`
	LastVideoSource string `json:"lastVideoSource,omitempty"`
	IOS             any    `json:"ios,omitempty"`
	Android         any    `json:"android,omitempty"`
	Linux           any    `json:"linux,omitempty"`
	Win32           any    `json:"win32,omitempty"`
}

// Bind the current platform's file operations after its package has mounted.
// Host writes are silent so a restored file cannot trigger a write back to the host.
type sessionFiles struct {
	info   map[string]any
	read   func(string) ([]byte, bool)
	list   func(string) any
	write  func(string, []byte) bool
	mkdir  func(string) bool
	remove func(string) bool
}

type appSession struct {
	files            sessionFiles
	closeSQLite      func()
	backgrounded     bool
	bgMu             sync.Mutex
	setBackgrounded  func(bool)
	dialogActions    chan func()
	bootDone         chan struct{}
	mu               sync.Mutex
	platform         string // "ios" | "android"
	appName          string
	bundleID         string
	proxyPrefix      string
	origin           string
	authMu           sync.RWMutex
	authToken        string
	rewrites         []urlRewrite
	lastVideoSource  string
	lastSnapshot     atomic.Pointer[string]
	onLog            js.Value
	onUIUpdate       js.Value
	onOpenURL        js.Value
	onClipboardWrite js.Value
	onEvalJS         js.Value
	onNeedVSync      js.Value
	onVFSChange      js.Value
	stopCh           chan struct{}

	ios     iosSessionState
	android androidSessionState
	extra   extraSessionState
}

var (
	sessMu sync.RWMutex
	sess   *appSession
)

func currentSession() *appSession {
	sessMu.RLock()
	defer sessMu.RUnlock()
	return sess
}

func setCurrentSession(s *appSession) {
	sessMu.Lock()
	sess = s
	sessMu.Unlock()
}

// Only dialog clicks may enter a suspended mobile boot.
var bootingSession *appSession

func makePromise(fn func() (any, error)) js.Value {
	handler := js.FuncOf(func(this js.Value, args []js.Value) any {
		resolve, reject := args[0], args[1]
		go func() {
			val, err := fn()
			if err != nil {
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
				return
			}
			resolve.Invoke(val)
		}()
		return nil
	})
	p := js.Global().Get("Promise").New(handler)
	handler.Release()
	return p
}

// Capture the destination before queueing an input RPC. A visibility
// change or a new boot can win the session lock while this event waits.
func inputPromise(apply func(*appSession) error) js.Value {
	s := sess
	return makePromise(func() (any, error) {
		if s == nil {
			return nil, fmt.Errorf("not booted")
		}
		if s.platform == "android" {
			s.mu.Lock()
			inactive := s != sess || s.backgrounded
			s.mu.Unlock()
			if inactive {
				return "{}", nil
			}
			if err := apply(s); err != nil {
				return nil, err
			}
			return s.snapshotJSON(), nil
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s != sess || s.backgrounded {
			return "{}", nil
		}
		if err := apply(s); err != nil {
			return nil, err
		}
		return s.snapshotJSON(), nil
	})
}

func detectPackagePlatform(pkgBytes []byte, fileName string) (string, error) {
	if zr, err := zip.NewReader(bytes.NewReader(pkgBytes), int64(len(pkgBytes))); err == nil {
		hasPayloadApp := false
		hasDexOrManifest := false
		for _, f := range zr.File {
			if strings.HasPrefix(f.Name, "Payload/") && strings.Contains(f.Name, ".app/") {
				hasPayloadApp = true
			}
			if f.Name == "classes.dex" || f.Name == "AndroidManifest.xml" ||
				f.Name == "base/manifest/AndroidManifest.xml" || f.Name == "BundleConfig.pb" ||
				strings.HasSuffix(strings.ToLower(f.Name), ".apk") {
				hasDexOrManifest = true
			}
		}
		if hasPayloadApp {
			return "ios", nil
		}
		if hasDexOrManifest {
			return "android", nil
		}
	}
	if extPlat := detectExtraPlatform(pkgBytes, fileName); extPlat != "" {
		return extPlat, nil
	}
	return "", fmt.Errorf("unrecognized binary/package format (%s)", fileName)
}

type fetchResult struct {
	statusCode int
	headers    map[string]string
	body       []byte
	err        error
}

func (s *appSession) getAuthToken() string {
	s.authMu.RLock()
	tok := s.authToken
	s.authMu.RUnlock()
	return tok
}

func (s *appSession) setAuthToken(tok string) {
	if s == nil {
		return
	}
	tok = strings.TrimSpace(tok)
	s.authMu.Lock()
	s.authToken = tok
	s.setAndroidAuthToken(tok)
	s.setIOSAuthToken(tok)
	s.setExtraAuthToken(tok)
	s.authMu.Unlock()
}

func applyGlobalAuthToken(tok string) {
	s1 := sess
	s2 := bootingSession
	if s1 != nil {
		s1.setAuthToken(tok)
	}
	if s2 != nil && s2 != s1 {
		s2.setAuthToken(tok)
	}
}

func webResourceResult(status int, mime string, headers map[string]string, data []byte) map[string]any {
	out := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(out, data)
	h, _ := json.Marshal(headers)
	return map[string]any{"status": status, "mime": mime, "headersJSON": string(h), "bytes": out}
}

func browserFetch(targetURL, method string, headers map[string]string, body []byte, origin, proxyPrefix, authToken string, rewrites []urlRewrite) fetchResult {
	for _, rw := range rewrites {
		if rw.From != "" && strings.HasPrefix(targetURL, rw.From) {
			targetURL = rw.To + strings.TrimPrefix(targetURL, rw.From)
			break
		}
	}

	fetchURL := targetURL
	viaProxy := false
	parsed, err := url.Parse(targetURL)
	if err != nil {
		return fetchResult{err: err}
	}
	if parsed.Scheme == "" {
		if parsed.Host != "" {
			// Scheme-relative URL (e.g. //127.0.0.1:8080/...) must still go
			// through loopback isolation and NetPolicy relay checks.
			parsed.Scheme = "https"
			if netbus.IsLoopbackHost(parsed.Hostname()) {
				parsed.Scheme = "http"
			}
			targetURL = parsed.String()
			fetchURL = targetURL
		} else {
			return fetchResult{err: fmt.Errorf("relative URL not allowed in guest fetch: %q", targetURL)}
		}
	}
	if parsed.Scheme == "http" || parsed.Scheme == "https" {
		if netbus.IsLoopbackHost(parsed.Hostname()) {
			return loopbackHTTP(parsed, method, headers, body)
		}
		if proxyPrefix != "" && !(origin != "" && strings.HasPrefix(targetURL, origin+"/")) {
			fetchURL = proxyPrefix + url.QueryEscape(targetURL)
			viaProxy = true
		}
	} else {
		return fetchResult{err: fmt.Errorf("unsupported URL scheme: %q", parsed.Scheme)}
	}

	opts := js.Global().Get("Object").New()
	if method == "" {
		method = "GET"
	}
	opts.Set("method", method)
	hdrs := js.Global().Get("Object").New()
	hasHdrs := false
	if viaProxy {
		if authToken != "" {
			hdrs.Set("Authorization", "Bearer "+authToken)
			hasHdrs = true
		}
		if len(headers) > 0 {
			if jb, jerr := json.Marshal(headers); jerr == nil && len(jb) <= 32768 {
				hdrs.Set("X-WasmAny-Headers", string(jb))
				hasHdrs = true
			}
			for k, val := range headers {
				if strings.EqualFold(k, "Content-Type") && val != "" && method != "GET" && method != "HEAD" {
					hdrs.Set("Content-Type", val)
					hasHdrs = true
					break
				}
			}
		}
	} else if len(headers) > 0 {
		for k, val := range headers {
			kl := strings.ToLower(strings.TrimSpace(k))
			if kl == "" || kl == "host" || kl == "connection" || kl == "content-length" || kl == "user-agent" || kl == "origin" || kl == "referer" || kl == "cookie" || kl == "accept-encoding" || kl == "content-encoding" {
				continue
			}
			hdrs.Set(k, val)
			hasHdrs = true
		}
	}
	if hasHdrs {
		opts.Set("headers", hdrs)
	}
	if len(body) > 0 && method != "GET" && method != "HEAD" {
		arr := js.Global().Get("Uint8Array").New(len(body))
		js.CopyBytesToJS(arr, body)
		opts.Set("body", arr)
	}

	ch := make(chan fetchResult, 1)
	var onResp, onBuf, onErr js.Func
	statusCode := 200
	respHeaders := map[string]string{}

	onErr = js.FuncOf(func(this js.Value, args []js.Value) any {
		msg := "fetch error"
		if len(args) > 0 && !args[0].IsUndefined() && !args[0].IsNull() {
			msg = js.Global().Get("String").Invoke(args[0]).String()
		}
		ch <- fetchResult{err: fmt.Errorf("%s", msg)}
		return nil
	})
	onBuf = js.FuncOf(func(this js.Value, args []js.Value) any {
		u8 := js.Global().Get("Uint8Array").New(args[0])
		n := u8.Get("byteLength").Int()
		data := make([]byte, n)
		if n > 0 {
			js.CopyBytesToGo(data, u8)
		}
		ch <- fetchResult{statusCode: statusCode, headers: respHeaders, body: data}
		return nil
	})
	onResp = js.FuncOf(func(this js.Value, args []js.Value) any {
		resp := args[0]
		statusCode = resp.Get("status").Int()
		hdrObj := resp.Get("headers")
		if rawHdrs := hdrObj.Call("get", "x-wasmany-resp-headers"); !rawHdrs.IsNull() && !rawHdrs.IsUndefined() {
			var parsed map[string]string
			if json.Unmarshal([]byte(rawHdrs.String()), &parsed) == nil {
				for k, val := range parsed {
					respHeaders[k] = val
				}
			}
		}
		ct := hdrObj.Call("get", "content-type")
		if !ct.IsNull() && !ct.IsUndefined() {
			if _, ok := respHeaders["Content-Type"]; !ok {
				respHeaders["Content-Type"] = ct.String()
			}
		}
		resp.Call("arrayBuffer").Call("then", onBuf, onErr)
		return nil
	})

	js.Global().Call("fetch", fetchURL, opts).Call("then", onResp, onErr)
	res := <-ch
	onResp.Release()
	onBuf.Release()
	onErr.Release()
	return res
}

func (s *appSession) snapshotJSON() string {
	if s.platform == "harmony" {
		return s.snapshotHarmonyJSON()
	}
	us := &unifiedSnapshot{
		Platform:        s.platform,
		AppName:         s.appName,
		BundleID:        s.bundleID,
		LastVideoSource: s.lastVideoSource,
	}
	if s.platform == "ios" {
		us.IOS = s.exportIOSUI()
	} else if s.platform == "android" {
		us.Android = s.exportAndroidUI()
	} else {
		s.populateExtraSnapshot(us)
	}
	b, _ := json.Marshal(us)
	wire := string(b)
	s.lastSnapshot.Store(&wire)
	return wire
}

// getSnapshotNonBlocking avoids blocking syscall/js.handleEvent on s.mu or the
// Android VM GIL while a guest turn is suspended in guesttime.Yield/Sleep.
func (s *appSession) getSnapshotNonBlocking() string {
	if s.platform == "harmony" {
		var wire string
		guesttime.Sync(func() { wire = s.getHarmonyJSON() })
		return wire
	}
	if s.platform == "android" {
		if ui, ok := s.tryGetAndroidUI(); ok {
			us := &unifiedSnapshot{
				Platform:        s.platform,
				AppName:         s.appName,
				BundleID:        s.bundleID,
				LastVideoSource: s.lastVideoSource,
				Android:         ui,
			}
			b, _ := json.Marshal(us)
			wire := string(b)
			s.lastSnapshot.Store(&wire)
			return wire
		}
	} else if s.mu.TryLock() {
		defer s.mu.Unlock()
		return s.snapshotJSON()
	}
	if pub := s.lastSnapshot.Load(); pub != nil {
		return *pub
	}
	return "{}"
}

func (s *appSession) awaitDialog() {
	select {
	case action := <-s.dialogActions:
		action()
	case <-time.After(25 * time.Millisecond):
	}
}

func (s *appSession) emitUI() {
	if s.onUIUpdate.Type() == js.TypeFunction {
		s.onUIUpdate.Invoke(s.snapshotJSON())
	}
}

func (s *appSession) emitOpenURL(u string) {
	if u != "" && s.onOpenURL.Type() == js.TypeFunction {
		s.onOpenURL.Invoke(u)
	}
}

func (s *appSession) emitClipboardWrite(text string) {
	if s.onClipboardWrite.Type() == js.TypeFunction {
		s.onClipboardWrite.Invoke(text)
	}
}

func (s *appSession) emitEvalJS(script string) {
	if script != "" && s.onEvalJS.Type() == js.TypeFunction {
		s.onEvalJS.Invoke(script)
	}
}

func (s *appSession) emitEvalJSRequest(script string, viewID, revision, request uint64) {
	if script != "" && s.onEvalJS.Type() == js.TypeFunction {
		s.onEvalJS.Invoke(script, float64(viewID), float64(revision), float64(request))
	}
}

func (s *appSession) emitJavaFrame(delayMs int64) {
	if s.onNeedVSync.Type() == js.TypeFunction {
		s.onNeedVSync.Invoke(float64(delayMs))
	}
}

func (s *appSession) emitNeedVSync() {
	if s.onNeedVSync.Type() == js.TypeFunction {
		s.onNeedVSync.Invoke()
	}
}

func (s *appSession) emitVFSChange(op, p string, data []byte) {
	if s.onVFSChange.Type() != js.TypeFunction {
		return
	}
	if len(data) > 0 {
		u8 := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(u8, data)
		s.onVFSChange.Invoke(op, p, u8)
	} else {
		s.onVFSChange.Invoke(op, p, js.Null())
	}
}

func (s *appSession) logLine(msg string) {
	if s.onLog.Type() == js.TypeFunction {
		s.onLog.Invoke(msg)
	}
}

func (s *appSession) shutdown() {
	close(s.stopCh)
	s.closeAndroid()
	s.mu.Lock()
	if s.closeSQLite != nil {
		s.closeSQLite()
	}
	s.mu.Unlock()
}

func main() {
	// Proactively pace Go 1.24 GC below wasm32's 2 GiB linear memory ceiling for multi-DEX apps.
	debug.SetMemoryLimit(1300 << 20)
	debug.SetGCPercent(60)
	sharedHW := hwsim.New()
	api := js.Global().Get("Object").New()

	// boot(pkgUint8Array, options) -> Promise<unifiedSnapshotJSON>
	var booting bool
	api.Set("boot", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 {
			return makePromise(func() (any, error) { return nil, fmt.Errorf("missing package bytes") })
		}
		u8 := args[0]
		n := u8.Get("byteLength").Int()
		pkgBytes := make([]byte, n)
		js.CopyBytesToGo(pkgBytes, u8)

		bopts := bootOptions{
			surfW:       760,
			surfH:       1448,
			proxyPrefix: "/api/fetch?url=",
		}
		if loc := js.Global().Get("location"); loc.Type() == js.TypeObject {
			if orig := loc.Get("origin"); orig.Type() == js.TypeString {
				bopts.origin = orig.String()
			}
		}
		var onLog, onUI, onOpenURL, onClipboardWrite, onEvalJS, onNeedVSync, onVFSChange js.Value

		if len(args) >= 2 && args[1].Type() == js.TypeObject {
			opts := args[1]
			bopts.loadFiles = opts.Get("loadFiles")
			if state := opts.Get("activityState"); !state.IsUndefined() && !state.IsNull() {
				// Enforce the Android snapshot limit before allocating Wasm memory.
				if !state.InstanceOf(js.Global().Get("Uint8Array")) || state.Get("byteLength").Float() > 1<<20 {
					return makePromise(func() (any, error) {
						return nil, fmt.Errorf("activityState must be a Uint8Array of at most 1 MiB")
					})
				}
				bopts.activityState = make([]byte, state.Get("byteLength").Int())
				js.CopyBytesToGo(bopts.activityState, state)
			}
			if v := opts.Get("fileName"); v.Type() == js.TypeString {
				bopts.fileName = v.String()
			}
			if v := opts.Get("surfaceWidth"); v.Type() == js.TypeNumber && v.Int() > 0 {
				bopts.surfW = int32(v.Int())
			}
			if v := opts.Get("surfaceHeight"); v.Type() == js.TypeNumber && v.Int() > 0 {
				bopts.surfH = int32(v.Int())
			}
			if v := opts.Get("logicalWidth"); v.Type() == js.TypeNumber && v.Float() > 0 {
				bopts.logicalW = v.Float()
			}
			if v := opts.Get("logicalHeight"); v.Type() == js.TypeNumber && v.Float() > 0 {
				bopts.logicalH = v.Float()
			}
			if v := opts.Get("screenScale"); v.Type() == js.TypeNumber && v.Float() >= 1 {
				bopts.screenScale = v.Float()
			}
			if v := opts.Get("proxyPrefix"); v.Type() == js.TypeString {
				bopts.proxyPrefix = v.String()
			}
			if v := opts.Get("origin"); v.Type() == js.TypeString && v.String() != "" {
				bopts.origin = v.String()
			}
			if v := opts.Get("authToken"); v.Type() == js.TypeString {
				bopts.authToken = strings.TrimSpace(v.String())
			}
			if v := opts.Get("onLog"); v.Type() == js.TypeFunction {
				onLog = v
			}
			if v := opts.Get("onUIUpdate"); v.Type() == js.TypeFunction {
				onUI = v
			}
			if v := opts.Get("onOpenURL"); v.Type() == js.TypeFunction {
				onOpenURL = v
			}
			if v := opts.Get("onClipboardWrite"); v.Type() == js.TypeFunction {
				onClipboardWrite = v
			}
			if v := opts.Get("onEvalJS"); v.Type() == js.TypeFunction {
				onEvalJS = v
			}
			if v := opts.Get("onNeedVSync"); v.Type() == js.TypeFunction {
				onNeedVSync = v
			}
			if v := opts.Get("onVFSChange"); v.Type() == js.TypeFunction {
				onVFSChange = v
			}
			if rwArr := opts.Get("rewrites"); rwArr.Type() == js.TypeObject {
				rwLen := rwArr.Get("length").Int()
				for i := 0; i < rwLen; i++ {
					item := rwArr.Index(i)
					from := item.Get("from").String()
					to := item.Get("to").String()
					if from != "" {
						bopts.rewrites = append(bopts.rewrites, urlRewrite{From: from, To: to})
					}
				}
			}
			if paArr := opts.Get("processArgs"); paArr.Type() == js.TypeObject {
				paLen := paArr.Get("length").Int()
				for i := 0; i < paLen; i++ {
					bopts.processArgs = append(bopts.processArgs, paArr.Index(i).String())
				}
			}
			if saved := opts.Get("savedPreferences"); saved.Type() == js.TypeString && saved.String() != "" {
				if err := json.Unmarshal([]byte(saved.String()), &bopts.savedPrefs); err != nil {
					bopts.savedPrefs = nil
				}
			}
			if save := opts.Get("savePreferences"); save.Type() == js.TypeFunction {
				bopts.savePrefs = func(edit preferences.Edit) {
					if raw, err := json.Marshal(edit); err == nil {
						save.Invoke(string(raw))
					}
				}
			}
			if pfStr := opts.Get("prefsJSON"); pfStr.Type() == js.TypeString && pfStr.String() != "" {
				_ = json.Unmarshal([]byte(pfStr.String()), &bopts.initPrefs)
			}
			if spArr := opts.Get("splits"); spArr.Type() == js.TypeObject {
				spLen := spArr.Get("length").Int()
				for i := 0; i < spLen; i++ {
					item := spArr.Index(i)
					var spName string
					var spU8 js.Value
					if item.InstanceOf(js.Global().Get("Uint8Array")) {
						spU8 = item
					} else if item.Type() == js.TypeObject {
						if nv := item.Get("name"); nv.Type() == js.TypeString {
							spName = nv.String()
						}
						spU8 = item.Get("bytes")
					}
					if spU8.Type() == js.TypeObject {
						sn := spU8.Get("byteLength").Int()
						if sn > 0 {
							sb := make([]byte, sn)
							js.CopyBytesToGo(sb, spU8)
							bopts.splits = append(bopts.splits, splitPackage{Name: spName, Bytes: sb})
						}
					}
				}
			}
		}

		return makePromise(func() (any, error) {
			if booting {
				return nil, fmt.Errorf("another boot is already in progress")
			}
			booting = true
			defer func() { booting = false }()
			platform, err := detectPackagePlatform(pkgBytes, bopts.fileName)
			if err != nil {
				return nil, err
			}

			if old := currentSession(); old != nil {
				setCurrentSession(nil)
				old.shutdown()
			}
			if sq := js.Global().Get("__wasmanySQLite"); sq.Type() == js.TypeObject {
				if rst := sq.Get("resetAll"); rst.Type() == js.TypeFunction {
					sq.Call("resetAll")
				}
			}

			s := &appSession{
				platform:         platform,
				proxyPrefix:      bopts.proxyPrefix,
				origin:           bopts.origin,
				authToken:        bopts.authToken,
				rewrites:         bopts.rewrites,
				onLog:            onLog,
				onUIUpdate:       onUI,
				onOpenURL:        onOpenURL,
				onClipboardWrite: onClipboardWrite,
				onEvalJS:         onEvalJS,
				onNeedVSync:      onNeedVSync,
				onVFSChange:      onVFSChange,
				stopCh:           make(chan struct{}),
			}
			defer func() {
				if currentSession() != s {
					s.shutdown()
				}
			}()
			gpuSink := newJSGPUSink()

			if platform == "android" || platform == "ios" {
				s.dialogActions = make(chan func())
				s.bootDone = make(chan struct{})
				bootingSession = s
				defer func() {
					bootingSession = nil
					close(s.bootDone)
				}()
			}
			if platform == "ios" {
				if err := s.bootIOS(pkgBytes, bopts, sharedHW, gpuSink); err != nil {
					return nil, err
				}
			} else if platform == "android" {
				if err := s.bootAndroid(pkgBytes, bopts, sharedHW, gpuSink); err != nil {
					return nil, err
				}
			} else {
				if err := s.bootExtra(platform, pkgBytes, bopts, gpuSink); err != nil {
					return nil, err
				}
			}

			var snap string
			if platform == "harmony" {
				// Publish the fully encoded initial view before callbacks
				// can request synchronous UI while an action is running.
				snap = s.snapshotJSON()
				setCurrentSession(s)
			} else {
				setCurrentSession(s)
				snap = s.snapshotJSON()
			}
			if s.onUIUpdate.Type() == js.TypeFunction {
				s.onUIUpdate.Invoke(snap)
			}
			if s.platform == "harmony" {
				s.startHarmonyVSync()
			}
			return snap, nil
		})
	}))

	api.Set("scrollViewBy", js.FuncOf(func(this js.Value, args []js.Value) any {
		id, dx, dy := uint64(args[0].Float()), int32(args[1].Int()), int32(args[2].Int())
		return inputPromise(func(s *appSession) error {
			if s.platform != "android" || !s.scrollViewByAndroid(id, dx, dy) {
				return fmt.Errorf("inactive scroll view")
			}
			return nil
		})
	}))
	api.Set("scrollIOSView", js.FuncOf(func(this js.Value, args []js.Value) any {
		id, x, y := uint64(args[0].Float()), args[1].Float(), args[2].Float()
		return inputPromise(func(s *appSession) error {
			if s.platform != "ios" || !s.scrollIOSView(id, x, y) {
				return fmt.Errorf("inactive iOS scroll view")
			}
			return nil
		})
	}))
	api.Set("scrollTable", js.FuncOf(func(this js.Value, args []js.Value) any {
		id, y := uint64(args[0].Float()), args[1].Float()
		return inputPromise(func(s *appSession) error {
			if s.platform != "ios" || !s.scrollTableIOS(id, y) {
				return fmt.Errorf("unknown table")
			}
			return nil
		})
	}))
	api.Set("tapView", js.FuncOf(func(this js.Value, args []js.Value) any {
		id := uint64(args[0].Float())
		var path uint64
		if len(args) > 1 && args[1].Type() == js.TypeNumber {
			path = uint64(args[1].Float())
		}
		return inputPromise(func(s *appSession) error {
			if s.platform == "ios" {
				s.tapViewIOS(id, path)
			} else if s.platform == "android" {
				s.tapViewAndroid(id, path)
			} else {
				s.tapViewExtra(id)
			}
			return nil
		})
	}))

	api.Set("setViewText", js.FuncOf(func(this js.Value, args []js.Value) any {
		id := uint64(args[0].Float())
		txt := ""
		if len(args) >= 2 && args[1].Type() == js.TypeString {
			txt = args[1].String()
		}
		phase := "change"
		if len(args) > 3 && args[3].Type() == js.TypeString {
			phase = args[3].String()
		}
		var rowToken uint64
		if len(args) > 2 && args[2].Type() == js.TypeNumber {
			rowToken = uint64(args[2].Float())
		}
		return inputPromise(func(s *appSession) error {
			if s.platform == "ios" {
				s.editTextIOS(id, phase, txt)
			} else if s.platform == "android" {
				s.setViewTextAndroid(id, txt, rowToken)
			}
			return nil
		})
	}))

	api.Set("selectSegment", js.FuncOf(func(this js.Value, args []js.Value) any {
		id := uint64(args[0].Float())
		idx := int64(args[1].Int())
		return inputPromise(func(s *appSession) error {
			if s.platform == "ios" {
				s.selectSegmentIOS(id, idx)
			}
			return nil
		})
	}))

	api.Set("tapDialog", js.FuncOf(func(this js.Value, args []js.Value) any {
		idx := args[0].Int()
		var id uint64
		var values []string
		if len(args) > 1 && args[1].Type() == js.TypeString {
			values = []string{args[1].String()}
		}
		if len(args) > 2 && args[2].Type() == js.TypeNumber {
			id = uint64(args[2].Float())
		}
		if len(args) > 3 && js.Global().Get("Array").Call("isArray", args[3]).Bool() {
			values = make([]string, args[3].Length())
			for i := range values {
				values[i] = args[3].Index(i).String()
			}
		}
		s := bootingSession
		if s == nil {
			s = sess
		}
		return makePromise(func() (any, error) {
			if s == nil {
				return nil, fmt.Errorf("not booted")
			}
			if s.dialogActions == nil {
				return nil, fmt.Errorf("dialogs unavailable")
			}
			// The VM may be waiting inside boot or an RPC that owns mu.
			// Deliver the tap on that stack, preserving VM and lock ownership.
			done := make(chan string, 1)
			tap := func() string {
				if (s != sess && s != bootingSession) || s.backgrounded {
					return "{}"
				}
				var ok bool
				if s.platform == "ios" {
					ok = s.tapDialogIOS(id, idx, values)
				} else {
					ok = s.tapDialogAndroid(id, idx, values)
				}
				if !ok {
					return "{}"
				}
				return s.snapshotJSON()
			}
			action := func() { done <- tap() }
			select {
			case s.dialogActions <- action:
				return <-done, nil
			case <-s.bootDone:
			}
			if s != sess {
				return nil, fmt.Errorf("session unavailable")
			}
			if s.platform == "android" {
				tm := time.NewTimer(50 * time.Millisecond)
				select {
				case s.dialogActions <- action:
					tm.Stop()
					return <-done, nil
				case <-tm.C:
				}
				s.mu.Lock()
				inactive := (s != sess && s != bootingSession) || s.backgrounded
				s.mu.Unlock()
				if inactive || !s.tapDialogAndroid(id, idx, values) {
					return "{}", nil
				}
				return s.snapshotJSON(), nil
			}
			for !s.mu.TryLock() {
				select {
				case s.dialogActions <- action:
					return <-done, nil
				case <-time.After(25 * time.Millisecond):
				}
			}
			defer s.mu.Unlock()
			return tap(), nil
		})
	}))

	api.Set("setClipboard", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 {
			return nil
		}
		s, text := sess, args[0].String()
		// Write through the per-Env leaf lock so clipboard updates neither block
		// behind a long-running session/VM lock nor race with background threads.
		if s != nil {
			if s.platform == "ios" {
				s.setClipboardIOS(text)
			} else {
				s.setClipboardAndroid(text)
			}
		}
		return makePromise(func() (any, error) {
			return nil, nil
		})
	}))

	api.Set("videoEnded", js.FuncOf(func(this js.Value, args []js.Value) any {
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			s := sess
			if s == nil {
				return nil, fmt.Errorf("not booted")
			}
			if s.platform == "android" {
				s.videoEndedAndroid()
				return s.snapshotJSON(), nil
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.platform == "ios" {
				s.videoEndedIOS()
			} else {
				s.videoEndedAndroid()
			}
			return s.snapshotJSON(), nil
		})
	}))

	api.Set("navigateBack", js.FuncOf(func(this js.Value, args []js.Value) any {
		return inputPromise(func(s *appSession) error {
			switch s.platform {
			case "android":
				s.backAndroid()
			case "ios":
				s.backIOS()
			}
			return nil
		})
	}))

	api.Set("dismissOverlay", js.FuncOf(func(this js.Value, args []js.Value) any {
		return inputPromise(func(s *appSession) error {
			if s.platform == "ios" {
				s.dismissOverlayIOS()
			} else {
				s.dismissOverlayAndroid()
			}
			return nil
		})
	}))

	api.Set("setBackgrounded", js.FuncOf(func(this js.Value, args []js.Value) any {
		hidden := len(args) > 0 && args[0].Bool()
		var edits [][2]string
		if hidden && len(args) > 1 {
			edits = harmonyEdits(args[1])
		}
		s := sess
		return makePromise(func() (any, error) {
			if s == nil || s.setBackgrounded == nil {
				return "{}", nil
			}
			if s.platform == "android" {
				s.bgMu.Lock()
				defer s.bgMu.Unlock()
				s.mu.Lock()
				if s.backgrounded == hidden {
					s.mu.Unlock()
					return "{}", nil
				}
				s.backgrounded = hidden
				s.mu.Unlock()
				s.setBackgrounded(hidden)
				if hidden {
					return "{}", nil
				}
				return s.snapshotJSON(), nil
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.backgrounded == hidden {
				return "{}", nil
			}
			for _, edit := range edits {
				s.harmonyActionExtra(edit[0], edit[1])
			}
			s.backgrounded = hidden
			s.setBackgrounded(hidden)
			// Do not lay out an invisible page. Resume returns a fresh snapshot.
			if hidden {
				return "{}", nil
			}
			return s.snapshotJSON(), nil
		})
	}))
	api.Set("tickTimers", js.FuncOf(func(this js.Value, args []js.Value) any {
		return makePromise(func() (any, error) {
			if sess == nil {
				return "{}", nil
			}
			s := sess
			if s == nil {
				return "{}", nil
			}
			if s.platform == "android" {
				s.mu.Lock()
				inactive := s != sess || s.backgrounded
				s.mu.Unlock()
				if inactive {
					return "{}", nil
				}
				s.tickTimersAndroid()
				return s.snapshotJSON(), nil
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s != sess || s.backgrounded {
				return "{}", nil
			}
			if s.platform == "ios" {
				s.tickTimersIOS()
			} else {
				s.tickTimersExtra()
			}
			return s.snapshotJSON(), nil
		})
	}))

	// Transfer WebView resource bodies directly. Large scripts and images
	// should not pass through base64 or a second JSON representation.
	api.Set("readLocalHTTP", js.FuncOf(func(this js.Value, args []js.Value) any {
		s := sess
		if s == nil || len(args) != 4 {
			return nil
		}
		target, method, raw := args[0].String(), args[1].String(), args[2].String()
		var body []byte
		if !args[3].IsNull() && !args[3].IsUndefined() {
			n := args[3].Get("byteLength").Int()
			if n < 0 || n > 32<<20 {
				return nil
			}
			body = make([]byte, n)
			js.CopyBytesToGo(body, args[3])
		}
		// No session lock while waiting for the guest's own event loop.
		return makePromise(func() (any, error) {
			u, err := url.Parse(target)
			if err != nil {
				return nil, err
			}
			var headers map[string]string
			if raw != "" {
				if err := json.Unmarshal([]byte(raw), &headers); err != nil {
					return nil, err
				}
			}
			res := loopbackHTTP(u, method, headers, body)
			if res.err != nil {
				return nil, res.err
			}
			if s != sess {
				return nil, nil
			}
			result := webResourceResult(res.statusCode, res.headers["Content-Type"], res.headers, res.body)
			result["statusText"] = http.StatusText(res.statusCode)
			return result, nil
		})
	}))
	api.Set("readWebResource", js.FuncOf(func(this js.Value, args []js.Value) any {
		s := sess
		if s == nil || s.platform != "android" || len(args) < 5 || len(args) > 6 {
			return nil
		}
		viewID, revision := uint64(args[0].Float()), uint64(args[1].Float())
		target, method, raw := args[2].String(), args[3].String(), args[4].String()
		allowCookies := len(args) == 5 || args[5].Truthy()
		return makePromise(func() (any, error) {
			var headers map[string]string
			if raw != "" {
				if err := json.Unmarshal([]byte(raw), &headers); err != nil {
					return nil, err
				}
			}
			st, mime, hdrs, data, ok := s.webInterceptAndroid(target, method, headers, viewID, revision, allowCookies)
			if !ok || sess != s {
				return nil, nil
			}
			return webResourceResult(st, mime, hdrs, data), nil
		})
	}))
	api.Set("readWebAsset", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || sess.platform != "android" || len(args) == 0 {
			return js.Null()
		}
		data, ok := sess.readWebAsset(args[0].String())
		if !ok {
			return js.Null()
		}
		out := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(out, data)
		return out
	}))
	api.Set("readVfsFile", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 1 {
			return js.Null()
		}
		p := args[0].String()
		if sess.files.read == nil {
			return js.Null()
		}
		data, ok := sess.files.read(p)
		if !ok {
			return js.Null()
		}
		u8 := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(u8, data)
		return u8
	}))

	api.Set("listVfs", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "[]"
		}
		dir := "/"
		if len(args) >= 1 && args[0].Type() == js.TypeString && args[0].String() != "" {
			dir = args[0].String()
		}
		var out any
		if sess.files.list != nil {
			out = sess.files.list(dir)
		} else {
			out = sess.listVfsExtra(dir)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}))

	api.Set("writeVfsFile", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 2 {
			return false
		}
		p := args[0].String()
		u8 := args[1]
		var data []byte
		if u8.Type() == js.TypeObject && !u8.IsNull() && !u8.IsUndefined() {
			n := u8.Get("byteLength").Int()
			if n > 0 {
				data = make([]byte, n)
				js.CopyBytesToGo(data, u8)
			}
		}
		return sess.files.write != nil && sess.files.write(p, data)
	}))

	api.Set("mkdirVfs", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 1 {
			return false
		}
		p := args[0].String()
		return sess.files.mkdir != nil && sess.files.mkdir(p)
	}))

	api.Set("deleteVfsPath", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 1 {
			return false
		}
		p := args[0].String()
		return sess.files.remove != nil && sess.files.remove(p)
	}))

	api.Set("saveActivityState", js.FuncOf(func(this js.Value, args []js.Value) any {
		return makePromise(func() (any, error) {
			s := sess
			if s == nil {
				return js.Global().Get("Uint8Array").New(0), nil
			}
			if s.platform != "android" {
				if s.platform == "ios" {
					s.flushOpenFilesIOS()
				}
				return js.Global().Get("Uint8Array").New(0), nil
			}
			state, err := s.saveActivityState()
			if err != nil {
				return nil, err
			}
			out := js.Global().Get("Uint8Array").New(len(state))
			js.CopyBytesToJS(out, state)
			return out, nil
		})
	}))
	api.Set("getVfsInfo", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "{}"
		}
		if sess.files.info == nil {
			return "{}"
		}
		b, _ := json.Marshal(sess.files.info)
		return string(b)
	}))

	api.Set("webInterceptRequest", js.FuncOf(func(this js.Value, args []js.Value) any {
		reqURL := ""
		method := "GET"
		headersJSON := ""
		bodyBase64 := ""
		if len(args) >= 1 {
			reqURL = args[0].String()
		}
		if len(args) >= 2 && args[1].Type() == js.TypeString && args[1].String() != "" {
			method = args[1].String()
		}
		if len(args) >= 3 && args[2].Type() == js.TypeString {
			headersJSON = args[2].String()
		}
		if len(args) >= 4 && args[3].Type() == js.TypeString {
			bodyBase64 = args[3].String()
		}
		return makePromise(func() (any, error) {
			if sess == nil {
				return `{"handled":false}`, nil
			}
			var hdrs map[string]string
			if headersJSON != "" {
				_ = json.Unmarshal([]byte(headersJSON), &hdrs)
			}
			var body []byte
			if bodyBase64 != "" {
				body, _ = base64.StdEncoding.DecodeString(bodyBase64)
			}
			var st int
			var mime string
			var respHdrs map[string]string
			var data []byte
			var handled bool
			if sess.platform == "ios" {
				st, mime, respHdrs, data, handled = sess.webInterceptIOS(reqURL, method, hdrs, body)
			} else if sess.platform == "android" {
				st, mime, respHdrs, data, handled = sess.webInterceptAndroid(reqURL, method, hdrs, 0, 0, true)
			}
			out, _ := json.Marshal(map[string]any{
				"handled":    handled,
				"status":     st,
				"mime":       mime,
				"headers":    respHdrs,
				"bodyBase64": base64.StdEncoding.EncodeToString(data),
			})
			return string(out), nil
		})
	}))

	api.Set("webEvaluationResult", js.FuncOf(func(this js.Value, args []js.Value) any {
		s := sess
		waitBoot := false
		if s == nil && bootingSession != nil {
			s = bootingSession
			waitBoot = true
		}
		if s == nil || len(args) < 4 || args[0].Type() != js.TypeNumber || args[1].Type() != js.TypeNumber || args[2].Type() != js.TypeNumber || args[3].Type() != js.TypeString {
			return false
		}
		viewID, revision, request, value := uint64(args[0].Float()), uint64(args[1].Float()), uint64(args[2].Float()), args[3].String()
		errMsg := ""
		if len(args) >= 5 && args[4].Type() == js.TypeString {
			errMsg = args[4].String()
		}
		if s.platform != "ios" && s.platform != "android" {
			return false
		}
		return makePromise(func() (any, error) {
			if waitBoot && s.bootDone != nil {
				select {
				case <-s.bootDone:
				case <-s.stopCh:
					return false, nil
				}
			}
			if s != sess {
				return false, nil
			}
			if s.platform == "ios" {
				return s.webEvaluationResultIOS(viewID, revision, request, value, errMsg), nil
			}
			return s.webEvaluationResult(viewID, revision, request, value), nil
		})
	}))

	api.Set("webCallJSInterface", js.FuncOf(func(this js.Value, args []js.Value) any {
		iface, meth, argsJSON := "", "", "[]"
		if len(args) >= 1 {
			iface = args[0].String()
		}
		if len(args) >= 2 {
			meth = args[1].String()
		}
		if len(args) >= 3 && args[2].Type() == js.TypeString {
			argsJSON = args[2].String()
		}
		var viewID, revision uint64
		if len(args) >= 5 && args[3].Type() == js.TypeNumber && args[4].Type() == js.TypeNumber {
			viewID, revision = uint64(args[3].Float()), uint64(args[4].Float())
		}
		s := sess
		return makePromise(func() (any, error) {
			if s == nil || s != sess {
				return "", fmt.Errorf("not booted")
			}
			if s.platform == "ios" {
				return s.webCallJSInterfaceIOS(iface, meth, argsJSON)
			}
			if s.platform != "android" {
				return "", fmt.Errorf("not booted")
			}
			var callArgs []string
			_ = json.Unmarshal([]byte(argsJSON), &callArgs)
			return s.webCallJSInterfaceAndroid(iface, meth, callArgs, viewID, revision)
		})
	}))

	api.Set("setAuthToken", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) >= 1 && args[0].Type() == js.TypeString {
			applyGlobalAuthToken(args[0].String())
		}
		return nil
	}))

	api.Set("getUI", js.FuncOf(func(this js.Value, args []js.Value) any {
		s := sess
		if s == nil {
			return "{}"
		}
		return s.getSnapshotNonBlocking()
	}))

	api.Set("onVSync", js.FuncOf(func(this js.Value, args []js.Value) any {
		ts := 0.0
		if len(args) >= 1 && args[0].Type() == js.TypeNumber {
			ts = args[0].Float()
		}
		javaFrame := len(args) > 1 && args[1].Type() == js.TypeBoolean && args[1].Bool()
		s := sess
		return makePromise(func() (any, error) {
			if s == nil {
				return nil, nil
			}
			if s.platform == "android" {
				s.mu.Lock()
				inactive := s != sess || s.backgrounded
				s.mu.Unlock()
				if inactive {
					return nil, nil
				}
				s.onVSyncAndroid(ts)
				if javaFrame {
					return s.snapshotJSON(), nil
				}
				return nil, nil
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s != sess || s.backgrounded {
				return nil, nil
			}
			switch s.platform {
			case "ios":
				s.onVSyncIOS(ts)
			case "harmony":
				s.onVSyncHarmony(ts)
			}
			return nil, nil
		})
	}))

	api.Set("sendTouch", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 4 {
			return nil
		}
		action := int32(args[0].Int())
		ptrID := int32(args[1].Int())
		x := float32(args[2].Float())
		y := float32(args[3].Float())
		s := sess
		go func() {
			if s != sess || (s.backgrounded && action != 3) {
				return
			}
			if s.platform == "ios" {
				s.mu.Lock()
				if s == sess && (!s.backgrounded || action == 3) {
					s.sendTouchIOS(action, ptrID, x, y)
				}
				s.mu.Unlock()
			} else if s.platform == "android" {
				s.sendTouchAndroid(action, ptrID, x, y)
			} else {
				s.mu.Lock()
				if s == sess && (!s.backgrounded || action == 3) {
					s.sendTouchExtra(action, x, y)
				}
				s.mu.Unlock()
			}
		}()
		return nil
	}))

	api.Set("sendKey", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 2 {
			return nil
		}
		action := int32(args[0].Int())
		keyCode := int32(args[1].Int())
		var meta, repeat int32
		if len(args) >= 4 {
			meta, repeat = int32(args[2].Int()), int32(args[3].Int())
		}
		// Ordinary views need the updated hierarchy after Java dispatch.
		// GPU stages consume the key directly without a full snapshot.
		if len(args) >= 5 && args[4].Truthy() && sess.platform == "android" {
			return inputPromise(func(s *appSession) error {
				s.sendKeyAndroid(action, keyCode, meta, repeat, true)
				return nil
			})
		}
		s := sess
		go func() {
			if s != sess || s.backgrounded {
				return
			}
			if s.platform == "android" {
				s.sendKeyAndroid(action, keyCode, meta, repeat, false)
			} else {
				s.mu.Lock()
				if s == sess && !s.backgrounded {
					s.sendKeyExtra(action, keyCode)
				}
				s.mu.Unlock()
			}
		}()
		return nil
	}))

	api.Set("resizeSurface", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 2 {
			return nil
		}
		w, h := int32(args[0].Int()), int32(args[1].Int())
		var logicalW, logicalH, scale float64
		if len(args) >= 4 && args[2].Type() == js.TypeNumber && args[3].Type() == js.TypeNumber {
			logicalW = args[2].Float()
			logicalH = args[3].Float()
		}
		if len(args) >= 5 && args[4].Type() == js.TypeNumber {
			scale = args[4].Float()
		}
		if sess.platform == "ios" {
			go func() {
				sess.mu.Lock()
				defer sess.mu.Unlock()
				sess.resizeSurfaceIOS(w, h, logicalW, logicalH, scale)
			}()
		} else if sess.platform == "android" {
			sess.resizeSurfaceAndroid(w, h)
		}
		return nil
	}))

	api.Set("gpuStats", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "{}"
		}
		out := map[string]any{}
		if sess.platform == "ios" {
			sess.gpuStatsIOS(out)
		} else if sess.platform == "android" {
			sess.gpuStatsAndroid(out)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}))

	api.Set("getHWConfig", js.FuncOf(func(this js.Value, args []js.Value) any {
		b, _ := json.Marshal(sharedHW.GetConfig())
		return string(b)
	}))

	api.Set("setHWConfig", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 || args[0].Type() != js.TypeString {
			return false
		}
		var cfg hwsim.Config
		if err := json.Unmarshal([]byte(args[0].String()), &cfg); err != nil {
			return false
		}
		sharedHW.SetConfig(cfg)
		if s := currentSession(); s != nil && s.platform == "android" {
			go func() {
				if currentSession() == s {
					s.refreshBuildProfileAndroid()
				}
			}()
		}
		return true
	}))

	api.Set("triggerShake", js.FuncOf(func(this js.Value, args []js.Value) any {
		sharedHW.TriggerShake()
		return true
	}))

	api.Set("pushHardwareSensor", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 || args[0].Type() != js.TypeString {
			return false
		}
		var sample hwsim.SensorSample
		if err := json.Unmarshal([]byte(args[0].String()), &sample); err != nil {
			return false
		}
		sharedHW.PushHardwareSensor(sample)
		return true
	}))

	api.Set("pushCameraFrame", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 {
			return false
		}
		u8 := args[0]
		n := u8.Get("byteLength").Int()
		if n <= 0 {
			return false
		}
		buf := make([]byte, n)
		js.CopyBytesToGo(buf, u8)
		w, h := 640, 480
		if len(args) >= 3 {
			w, h = args[1].Int(), args[2].Int()
		}
		sharedHW.PushCameraFrame(buf, nil, w, h)
		return true
	}))

	api.Set("pushMicPCM16", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 {
			return false
		}
		u8 := args[0]
		n := u8.Get("byteLength").Int()
		if n < 2 {
			return false
		}
		raw := make([]byte, n)
		js.CopyBytesToGo(raw, u8)
		samples := make([]int16, n/2)
		for i := range samples {
			samples[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
		}
		sharedHW.PushMicPCM16(samples)
		return true
	}))

	api.Set("sampleSensors", js.FuncOf(func(this js.Value, args []js.Value) any {
		now := time.Now()
		out := map[string]any{
			"sensor":   sharedHW.SampleSensors(now),
			"location": sharedHW.SampleLocation(now),
			"media":    sharedHW.GetConfig().Media,
		}
		b, _ := json.Marshal(out)
		return string(b)
	}))

	api.Set("sendStdin", js.FuncOf(func(this js.Value, args []js.Value) any {
		txt := ""
		if len(args) >= 1 {
			txt = args[0].String()
		}
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			sess.sendStdinExtra(txt)
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("harmonyAction", js.FuncOf(func(this js.Value, args []js.Value) any {
		act, val := "", ""
		if len(args) >= 1 {
			act = args[0].String()
		}
		if len(args) >= 2 && args[1].Type() == js.TypeString {
			val = args[1].String()
		}
		var edits [][2]string
		if len(args) > 2 {
			edits = harmonyEdits(args[2])
		}
		s := sess
		return makePromise(func() (any, error) {
			if s == nil {
				return nil, fmt.Errorf("not booted")
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, edit := range edits {
				s.harmonyActionExtra(edit[0], edit[1])
			}
			s.harmonyActionExtra(act, val)
			return s.snapshotJSON(), nil
		})
	}))

	js.Global().Set("WasmAny", api)
	select {}
}

func harmonyEdits(value js.Value) [][2]string {
	// Apply pending edits in form order before taking one snapshot.
	var edits [][2]string
	if js.Global().Get("Array").Call("isArray", value).Bool() {
		n := value.Length()
		for i := 0; i < n; i++ {
			pair := value.Index(i)
			if !js.Global().Get("Array").Call("isArray", pair).Bool() || pair.Length() != 2 {
				continue
			}
			key := pair.Index(0).String()
			if strings.HasPrefix(key, "input:") {
				edits = append(edits, [2]string{key, pair.Index(1).String()})
			}
		}
	}
	return edits
}

// Request the installation's files once the package identity is known, before guest code runs.
func (b bootOptions) restoreFiles(files sessionFiles) error {
	if b.loadFiles.Type() != js.TypeFunction {
		return nil
	}
	ready := make(chan js.Value, 1)
	done := js.FuncOf(func(this js.Value, args []js.Value) any { ready <- args[0]; return nil })
	defer done.Release()
	b.loadFiles.Invoke(files.info, done)
	msg := <-ready
	if err := msg.Get("error"); err.Type() == js.TypeString {
		return fmt.Errorf("load app files: %s", err.String())
	}
	entries := msg.Get("entries")
	nextYield := time.Now().Add(8 * time.Millisecond)
	for i, n := 0, entries.Length(); i < n; i++ {
		if time.Now().After(nextYield) {
			time.Sleep(time.Millisecond)
			nextYield = time.Now().Add(8 * time.Millisecond)
		}
		e := entries.Index(i)
		path := e.Get("path").String()
		if data := e.Get("bytes"); data.Type() == js.TypeObject {
			buf := make([]byte, data.Get("byteLength").Int())
			js.CopyBytesToGo(buf, data)
			if !files.write(path, buf) {
				return fmt.Errorf("restore file %q", path)
			}
		} else if !files.mkdir(path) {
			return fmt.Errorf("restore directory %q", path)
		}
	}
	return nil
}
