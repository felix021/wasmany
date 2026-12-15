//go:build js && wasm

package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/felix021/wasmany/pkg/android/elfjni"
	androidrt "github.com/felix021/wasmany/pkg/android/rt"
	androidvm "github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/hwsim"
	iosfw "github.com/felix021/wasmany/pkg/ios/frameworks"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

type urlRewrite struct {
	From string
	To   string
}

type unifiedSnapshot struct {
	Platform        string                `json:"platform"` // "ios" | "android"
	AppName         string                `json:"appName"`
	BundleID        string                `json:"bundleId"`
	LastVideoSource string                `json:"lastVideoSource,omitempty"`
	IOS             *iosfw.UISnapshot     `json:"ios,omitempty"`
	Android         *androidrt.UISnapshot `json:"android,omitempty"`
}

type appSession struct {
	mu              sync.Mutex
	platform        string // "ios" | "android"
	appName         string
	bundleID        string
	proxyPrefix     string
	origin          string
	authMu          sync.RWMutex
	authToken       string
	wsDialer        *elfjni.WSNetDialer
	rewrites        []urlRewrite
	lastVideoSource string
	onLog           js.Value
	onUIUpdate      js.Value
	onOpenURL       js.Value
	onEvalJS        js.Value
	onNeedVSync     js.Value
	stopCh          chan struct{}

	// iOS state
	iosMem *mem.Memory
	iosRT  *objc.Runtime
	iosVFS *iosfw.VFS
	iosEnv *iosfw.Env

	// Android state
	andVM  *androidvm.VM
	andVFS *androidrt.VFS
	andEnv *androidrt.Env
	andNat *elfjni.Runtime
}

var sess *appSession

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

func detectPackagePlatform(pkgBytes []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(pkgBytes), int64(len(pkgBytes)))
	if err != nil {
		return "", fmt.Errorf("invalid archive (expected .ipa or .apk): %w", err)
	}
	hasPayloadApp := false
	hasDexOrManifest := false
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "Payload/") && strings.Contains(f.Name, ".app/") {
			hasPayloadApp = true
		}
		if f.Name == "classes.dex" || f.Name == "AndroidManifest.xml" {
			hasDexOrManifest = true
		}
	}
	if hasPayloadApp {
		return "ios", nil
	}
	if hasDexOrManifest {
		return "android", nil
	}
	return "", fmt.Errorf("unrecognized package format: neither iOS .ipa (Payload/*.app) nor Android .apk (classes.dex)")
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
	tok = strings.TrimSpace(tok)
	s.authMu.Lock()
	s.authToken = tok
	dialer := s.wsDialer
	s.authMu.Unlock()
	if dialer != nil {
		dialer.SetAuthToken(tok)
	}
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
	if origin != "" && strings.HasPrefix(targetURL, origin+"/") {
		fetchURL = targetURL
	} else if parsedU, perr := url.Parse(targetURL); perr == nil && (parsedU.Scheme == "http" || parsedU.Scheme == "https") {
		h := strings.ToLower(parsedU.Hostname())
		isLocal := h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "::1" || strings.HasPrefix(h, "127.")
		if isLocal {
			// Loopback stays local in the browser — never bounce loopback HTTP through wasmany-server's /api/fetch.
			fetchURL = targetURL
		} else if proxyPrefix != "" {
			fetchURL = proxyPrefix + url.QueryEscape(targetURL)
			viaProxy = true
		}
	} else if proxyPrefix != "" && (strings.HasPrefix(targetURL, "http://") || strings.HasPrefix(targetURL, "https://")) {
		fetchURL = proxyPrefix + url.QueryEscape(targetURL)
		viaProxy = true
	}

	opts := js.Global().Get("Object").New()
	if method == "" {
		method = "GET"
	}
	opts.Set("method", method)
	if viaProxy && authToken != "" {
		hdrs := js.Global().Get("Object").New()
		hdrs.Set("Authorization", "Bearer "+authToken)
		if ct := headers["Content-Type"]; ct != "" && method != "GET" && method != "HEAD" {
			hdrs.Set("Content-Type", ct)
		}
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
			msg = args[0].Call("toString").String()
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
		ct := resp.Get("headers").Call("get", "content-type")
		if !ct.IsNull() && !ct.IsUndefined() {
			respHeaders["Content-Type"] = ct.String()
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
	us := &unifiedSnapshot{
		Platform:        s.platform,
		AppName:         s.appName,
		BundleID:        s.bundleID,
		LastVideoSource: s.lastVideoSource,
	}
	if s.platform == "ios" && s.iosEnv != nil {
		snap := s.iosEnv.ExportUI()
		us.IOS = &snap
	} else if s.platform == "android" && s.andEnv != nil {
		us.Android = s.andEnv.ExportUI()
	}
	b, _ := json.Marshal(us)
	return string(b)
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

func (s *appSession) emitEvalJS(script string) {
	if script != "" && s.onEvalJS.Type() == js.TypeFunction {
		s.onEvalJS.Invoke(script)
	}
}

func (s *appSession) emitNeedVSync() {
	if s.onNeedVSync.Type() == js.TypeFunction {
		s.onNeedVSync.Invoke()
	}
}

func (s *appSession) logLine(msg string) {
	if s.onLog.Type() == js.TypeFunction {
		s.onLog.Invoke(msg)
	}
}

func main() {
	sharedHW := hwsim.New()
	api := js.Global().Get("Object").New()

	// boot(pkgUint8Array, options) -> Promise<unifiedSnapshotJSON>
	api.Set("boot", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 1 {
			return makePromise(func() (any, error) { return nil, fmt.Errorf("missing package bytes") })
		}
		u8 := args[0]
		n := u8.Get("byteLength").Int()
		pkgBytes := make([]byte, n)
		js.CopyBytesToGo(pkgBytes, u8)

		proxyPrefix := "/api/fetch?url="
		origin := ""
		if loc := js.Global().Get("location"); loc.Type() == js.TypeObject {
			if orig := loc.Get("origin"); orig.Type() == js.TypeString {
				origin = orig.String()
			}
		}
		var rewrites []urlRewrite
		var processArgs []string
		var initPrefs map[string]map[string]any
		var onLog, onUI, onOpenURL, onEvalJS, onNeedVSync js.Value
		authToken := ""
		surfW, surfH := int32(760), int32(1448)

		if len(args) >= 2 && args[1].Type() == js.TypeObject {
			opts := args[1]
			if v := opts.Get("surfaceWidth"); v.Type() == js.TypeNumber && v.Int() > 0 {
				surfW = int32(v.Int())
			}
			if v := opts.Get("surfaceHeight"); v.Type() == js.TypeNumber && v.Int() > 0 {
				surfH = int32(v.Int())
			}
			if v := opts.Get("proxyPrefix"); v.Type() == js.TypeString {
				proxyPrefix = v.String()
			}
			if v := opts.Get("origin"); v.Type() == js.TypeString && v.String() != "" {
				origin = v.String()
			}
			if v := opts.Get("authToken"); v.Type() == js.TypeString {
				authToken = strings.TrimSpace(v.String())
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
			if v := opts.Get("onEvalJS"); v.Type() == js.TypeFunction {
				onEvalJS = v
			}
			if v := opts.Get("onNeedVSync"); v.Type() == js.TypeFunction {
				onNeedVSync = v
			}
			if rwArr := opts.Get("rewrites"); rwArr.Type() == js.TypeObject {
				rwLen := rwArr.Get("length").Int()
				for i := 0; i < rwLen; i++ {
					item := rwArr.Index(i)
					from := item.Get("from").String()
					to := item.Get("to").String()
					if from != "" {
						rewrites = append(rewrites, urlRewrite{From: from, To: to})
					}
				}
			}
			if paArr := opts.Get("processArgs"); paArr.Type() == js.TypeObject {
				paLen := paArr.Get("length").Int()
				for i := 0; i < paLen; i++ {
					processArgs = append(processArgs, paArr.Index(i).String())
				}
			}
			if pfStr := opts.Get("prefsJSON"); pfStr.Type() == js.TypeString && pfStr.String() != "" {
				_ = json.Unmarshal([]byte(pfStr.String()), &initPrefs)
			}
		}

		return makePromise(func() (any, error) {
			if sq := js.Global().Get("__wasmanySQLite"); sq.Type() == js.TypeObject {
				if rst := sq.Get("resetAll"); rst.Type() == js.TypeFunction {
					sq.Call("resetAll")
				}
			}

			platform, err := detectPackagePlatform(pkgBytes)
			if err != nil {
				return nil, err
			}

			if sess != nil {
				if sess.stopCh != nil {
					close(sess.stopCh)
				}
				if sess.andNat != nil {
					sess.andNat.Close()
				}
			}

			s := &appSession{
				platform:    platform,
				proxyPrefix: proxyPrefix,
				origin:      origin,
				authToken:   authToken,
				rewrites:    rewrites,
				onLog:       onLog,
				onUIUpdate:  onUI,
				onOpenURL:   onOpenURL,
				onEvalJS:    onEvalJS,
				onNeedVSync: onNeedVSync,
				stopCh:      make(chan struct{}),
			}
			gpuSink := newJSGPUSink()

			if platform == "ios" {
				m := mem.New()
				rt := objc.New(m)
				vfs := iosfw.NewVFS("")
				machoBytes, execName, err := vfs.MountIPA(pkgBytes)
				if err != nil {
					return nil, fmt.Errorf("mount ipa: %w", err)
				}
				s.iosMem = m
				s.iosRT = rt
				s.iosVFS = vfs
				s.appName = execName
				rt.LogFunc = s.logLine

				env := iosfw.NewEnv(rt, vfs)
				env.HW = sharedHW
				s.iosEnv = env
				s.bundleID = env.BundleID
				if len(processArgs) > 0 {
					env.ProcessArgs = append(env.ProcessArgs, processArgs...)
				}
				env.HTTPFetch = func(method, u string, headers map[string]string, body []byte) iosfw.HTTPResponse {
					fr := browserFetch(u, method, headers, body, origin, proxyPrefix, s.getAuthToken(), rewrites)
					if fr.err == nil && fr.statusCode >= 200 && fr.statusCode < 300 && strings.Contains(strings.ToLower(u), ".mp4") {
						s.lastVideoSource = u
					}
					return iosfw.HTTPResponse{
						StatusCode: fr.statusCode,
						Headers:    fr.headers,
						Body:       fr.body,
						Err:        fr.err,
					}
				}
				env.OnUIUpdate = s.emitUI
				env.OnOpenURL = s.emitOpenURL
				env.OnNeedVSync = s.emitNeedVSync
				env.SurfaceWidth = surfW
				env.SurfaceHeight = surfH
				env.GLES.SetSink(gpuSink)
				env.GLES.Resize(surfW, surfH)
				env.Canvas2D.SetSink(gpuSink)
				env.Canvas2D.Resize(surfW, surfH)
				env.Audio.SetSink(jsWriteAudioPCM16)

				img, err := macho.Load(machoBytes, m, rt.ResolveMachODataSymbol)
				if err != nil {
					return nil, fmt.Errorf("macho load: %w", err)
				}
				if err := rt.AttachImage(img); err != nil {
					return nil, fmt.Errorf("attach objc: %w", err)
				}
				rt.CPU.MaxSteps = 80_000_000
				rt.Log("[wasmany/ios] Mounted %s (macho=%dB, classes=%d)", execName, len(machoBytes), len(rt.Classes))
				if err := rt.RunInitAndLoad(); err != nil {
					return nil, fmt.Errorf("init/load: %w", err)
				}
				argv0 := m.AllocCString(vfs.BundleDir + "/" + execName)
				argv := m.Calloc(2, 8)
				m.Write64(argv, argv0)
				if _, err := rt.CPU.Call(img.EntryPoint, 1, argv); err != nil {
					return nil, fmt.Errorf("guest main: %w", err)
				}
				rt.Log("[wasmany/ios] Ready (%d ARM64 steps)", rt.CPU.Steps)
			} else {
				v := androidvm.New()
				v.LogFunc = s.logLine
				vfs := androidrt.NewVFS("")
				env := androidrt.NewEnv(v, vfs)
				env.HW = sharedHW
				vfs.HW = sharedHW
				env.RefreshBuildProfile()
				natRT := elfjni.New(v, env)
				natRT.EnableVSyncPacing(true)
				env.SurfaceWidth = surfW
				env.SurfaceHeight = surfH
				env.GLES.SetSink(gpuSink)
				env.GLES.Resize(surfW, surfH)
				env.Canvas2D.SetSink(gpuSink)
				env.Canvas2D.Resize(surfW, surfH)
				env.Audio.SetSink(jsWriteAudioPCM16)
				env.OnNeedVSync = s.emitNeedVSync
				if origin != "" {
					dialer := elfjni.NewWSNetDialer(origin)
					dialer.SetAuthToken(authToken)
					natRT.NetDialer = dialer
					s.wsDialer = dialer
					env.DialTCP = func(host string, port int) (io.ReadWriteCloser, error) {
						return dialer.DialTCP(host, port)
					}
				}
				env.LoadNativeLibrary = natRT.LoadFromAPK
				v.NativeFallback = natRT.InvokeJNI
				s.andVM = v
				s.andVFS = vfs
				s.andEnv = env
				s.andNat = natRT
				for k, kv := range initPrefs {
					env.Prefs[k] = kv
				}
				env.HTTPFetch = func(method, u string, headers map[string]string, body []byte) androidrt.HTTPResponse {
					fr := browserFetch(u, method, headers, body, origin, proxyPrefix, s.getAuthToken(), rewrites)
					if fr.err == nil && fr.statusCode >= 200 && fr.statusCode < 300 && strings.Contains(strings.ToLower(u), ".mp4") {
						s.lastVideoSource = u
					}
					return androidrt.HTTPResponse{
						StatusCode: fr.statusCode,
						Headers:    fr.headers,
						Body:       fr.body,
						Err:        fr.err,
					}
				}
				env.OnUIUpdate = s.emitUI
				env.OnOpenURL = s.emitOpenURL
				env.OnEvalJS = s.emitEvalJS
				if err := env.MountAPK(pkgBytes); err != nil {
					return nil, fmt.Errorf("mount apk: %w", err)
				}
				s.bundleID = env.PkgName
				s.appName = env.MainActivityClass
				if idx := strings.LastIndexByte(s.appName, '.'); idx >= 0 {
					s.appName = s.appName[idx+1:]
				}
				v.Log("[wasmany/android] Mounted %s (dex=%d, classes=%d, launcher=%s)",
					env.PkgName, len(v.DexFiles), len(v.Classes), env.MainActivityClass)
				if err := env.Boot(); err != nil {
					return nil, fmt.Errorf("boot apk: %w", err)
				}
				// Wait briefly for native ARM64 threads (e.g. Tauri/Wry) to create WebView & load initial HTML
				if len(natRT.LoadedLibs) > 0 {
					for i := 0; i < 20; i++ {
						time.Sleep(40 * time.Millisecond)
						natRT.PumpALooper()
						v.DrainQueues(200)
						if env.ActiveWebHTML != "" || env.GLES.FrameCount > 0 || env.Canvas2D.FrameCount > 0 {
							break
						}
					}
					natRT.MarkBooted()
					// Start continuous ALooper + UI queue pump for async native IPC/SSH callbacks
					go func() {
						tk := time.NewTicker(25 * time.Millisecond)
						defer tk.Stop()
						for {
							select {
							case <-tk.C:
								natRT.PumpALooper()
								v.DrainQueues(200)
							case <-s.stopCh:
								return
							}
						}
					}()
				}
				v.Log("[wasmany/android] Ready (%d Dalvik steps, %d ARM64 steps)", v.Steps, natRT.TotalARM64Steps())
			}

			sess = s
			snap := s.snapshotJSON()
			s.emitUI()
			return snap, nil
		})
	}))

	api.Set("tapView", js.FuncOf(func(this js.Value, args []js.Value) any {
		id := uint64(args[0].Float())
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" {
				sess.iosEnv.TapView(id)
			} else {
				sess.andEnv.TapView(id)
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("selectSegment", js.FuncOf(func(this js.Value, args []js.Value) any {
		id := uint64(args[0].Float())
		idx := int64(args[1].Int())
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" {
				sess.iosEnv.SelectSegment(id, idx)
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("tapDialog", js.FuncOf(func(this js.Value, args []js.Value) any {
		idx := args[0].Int()
		txt := ""
		if len(args) >= 2 && args[1].Type() == js.TypeString {
			txt = args[1].String()
		}
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" {
				sess.iosEnv.TapAlertAction(idx, txt)
			} else {
				sess.andEnv.TapDialogAction(idx, txt)
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("setClipboard", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess != nil && len(args) >= 1 {
			sess.mu.Lock()
			if sess.platform == "ios" {
				sess.iosEnv.Clipboard = args[0].String()
			} else {
				sess.andEnv.Clipboard = args[0].String()
			}
			sess.mu.Unlock()
		}
		return nil
	}))

	api.Set("videoEnded", js.FuncOf(func(this js.Value, args []js.Value) any {
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" {
				sess.iosEnv.NotifyVideoEnded()
			} else {
				sess.andEnv.NotifyVideoEnded()
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("dismissOverlay", js.FuncOf(func(this js.Value, args []js.Value) any {
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" {
				sess.iosEnv.DismissPresentedVC()
			} else {
				sess.andEnv.DismissPresentedActivity()
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("tickTimers", js.FuncOf(func(this js.Value, args []js.Value) any {
		return makePromise(func() (any, error) {
			if sess == nil {
				return "{}", nil
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" {
				sess.iosEnv.PumpSensors()
				sess.iosEnv.TickTimers()
			} else {
				sess.andEnv.PumpSensors()
				sess.andVM.DrainQueues(500)
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("readVfsFile", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 1 {
			return js.Null()
		}
		p := args[0].String()
		var data []byte
		var ok bool
		if sess.platform == "ios" {
			data, ok = sess.iosVFS.ReadFile(p)
		} else {
			data, ok = sess.andVFS.ReadFile(p)
		}
		if !ok {
			return js.Null()
		}
		u8 := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(u8, data)
		return u8
	}))

	api.Set("webInterceptRequest", js.FuncOf(func(this js.Value, args []js.Value) any {
		reqURL := ""
		method := "GET"
		headersJSON := ""
		if len(args) >= 1 {
			reqURL = args[0].String()
		}
		if len(args) >= 2 && args[1].Type() == js.TypeString && args[1].String() != "" {
			method = args[1].String()
		}
		if len(args) >= 3 && args[2].Type() == js.TypeString {
			headersJSON = args[2].String()
		}
		return makePromise(func() (any, error) {
			if sess == nil || sess.platform != "android" || sess.andEnv == nil {
				return `{"handled":false}`, nil
			}
			var hdrs map[string]string
			if headersJSON != "" {
				_ = json.Unmarshal([]byte(headersJSON), &hdrs)
			}
			st, mime, respHdrs, data, handled := sess.andEnv.InterceptWebRequest(reqURL, method, hdrs, nil, false)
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
		return makePromise(func() (any, error) {
			if sess == nil || sess.platform != "android" || sess.andEnv == nil {
				return "", fmt.Errorf("not booted")
			}
			var callArgs []string
			_ = json.Unmarshal([]byte(argsJSON), &callArgs)
			res, err := sess.andEnv.CallWebJSInterface(iface, meth, callArgs)
			if sess.andNat != nil {
				sess.andNat.PumpALooper()
			}
			sess.andVM.DrainQueues(200)
			if err != nil {
				return "", err
			}
			return res, nil
		})
	}))

	api.Set("setAuthToken", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess != nil && len(args) >= 1 && args[0].Type() == js.TypeString {
			sess.setAuthToken(args[0].String())
		}
		return nil
	}))

	api.Set("getUI", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "{}"
		}
		return sess.snapshotJSON()
	}))

	api.Set("onVSync", js.FuncOf(func(this js.Value, args []js.Value) any {
		ts := 0.0
		if len(args) >= 1 && args[0].Type() == js.TypeNumber {
			ts = args[0].Float()
		}
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, nil
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.platform == "ios" && sess.iosEnv != nil {
				sess.iosEnv.TickVSync(ts)
			} else if sess.platform == "android" && sess.andEnv != nil {
				sess.andEnv.TickVSync(ts)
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
		go func() {
			if sess.platform == "ios" && sess.iosEnv != nil {
				sess.mu.Lock()
				sess.iosEnv.DispatchTouch(action, ptrID, x, y)
				sess.mu.Unlock()
			} else if sess.platform == "android" && sess.andEnv != nil {
				sess.andEnv.DispatchTouch(action, ptrID, x, y)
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
		go func() {
			if sess.platform == "android" && sess.andEnv != nil {
				sess.andEnv.DispatchKey(action, keyCode)
			}
		}()
		return nil
	}))

	api.Set("resizeSurface", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 2 {
			return nil
		}
		w, h := int32(args[0].Int()), int32(args[1].Int())
		if sess.platform == "ios" && sess.iosEnv != nil {
			sess.iosEnv.SurfaceWidth = w
			sess.iosEnv.SurfaceHeight = h
			sess.iosEnv.GLES.Resize(w, h)
			sess.iosEnv.Canvas2D.Resize(w, h)
		} else if sess.platform == "android" && sess.andEnv != nil {
			sess.andEnv.SurfaceWidth = w
			sess.andEnv.SurfaceHeight = h
			sess.andEnv.GLES.Resize(w, h)
			sess.andEnv.Canvas2D.Resize(w, h)
		}
		return nil
	}))

	api.Set("gpuStats", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "{}"
		}
		out := map[string]any{}
		if sess.platform == "ios" && sess.iosEnv != nil {
			out["glFrames"] = sess.iosEnv.GLES.FrameCount
			out["glDraws"] = sess.iosEnv.GLES.TotalDrawCalls
			out["glTris"] = sess.iosEnv.GLES.TotalTriangles
			out["c2dFrames"] = sess.iosEnv.Canvas2D.FrameCount
			out["audioPackets"] = sess.iosEnv.Audio.Packets
		} else if sess.platform == "android" && sess.andEnv != nil {
			out["glFrames"] = sess.andEnv.GLES.FrameCount
			out["glDraws"] = sess.andEnv.GLES.TotalDrawCalls
			out["glTris"] = sess.andEnv.GLES.TotalTriangles
			out["c2dFrames"] = sess.andEnv.Canvas2D.FrameCount
			out["audioPackets"] = sess.andEnv.Audio.Packets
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
		if sess != nil && sess.platform == "android" && sess.andEnv != nil {
			sess.andEnv.RefreshBuildProfile()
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

	js.Global().Set("WasmAny", api)
	select {}
}
