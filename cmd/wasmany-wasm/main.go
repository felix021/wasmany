//go:build js && wasm

package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/felix021/wasmany/pkg/hwsim"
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
	fileName    string
	surfW       int32
	surfH       int32
	logicalW    float64
	logicalH    float64
	screenScale float64
	proxyPrefix string
	origin      string
	authToken   string
	rewrites    []urlRewrite
	processArgs []string
	initPrefs   map[string]map[string]any
	splits      []splitPackage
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
	Harmony         any    `json:"harmony,omitempty"`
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
	rewrites        []urlRewrite
	lastVideoSource string
	onLog           js.Value
	onUIUpdate      js.Value
	onOpenURL       js.Value
	onEvalJS        js.Value
	onNeedVSync     js.Value
	onVFSChange     js.Value
	stopCh          chan struct{}

	ios     iosSessionState
	android androidSessionState
	extra   extraSessionState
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
	tok = strings.TrimSpace(tok)
	s.authMu.Lock()
	s.authToken = tok
	s.authMu.Unlock()
	s.setAndroidAuthToken(tok)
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
		var onLog, onUI, onOpenURL, onEvalJS, onNeedVSync, onVFSChange js.Value

		if len(args) >= 2 && args[1].Type() == js.TypeObject {
			opts := args[1]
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
			if sq := js.Global().Get("__wasmanySQLite"); sq.Type() == js.TypeObject {
				if rst := sq.Get("resetAll"); rst.Type() == js.TypeFunction {
					sq.Call("resetAll")
				}
			}

			platform, err := detectPackagePlatform(pkgBytes, bopts.fileName)
			if err != nil {
				return nil, err
			}

			if sess != nil {
				if sess.stopCh != nil {
					close(sess.stopCh)
				}
				sess.closeAndroid()
			}

			s := &appSession{
				platform:    platform,
				proxyPrefix: bopts.proxyPrefix,
				origin:      bopts.origin,
				authToken:   bopts.authToken,
				rewrites:    bopts.rewrites,
				onLog:       onLog,
				onUIUpdate:  onUI,
				onOpenURL:   onOpenURL,
				onEvalJS:    onEvalJS,
				onNeedVSync: onNeedVSync,
				onVFSChange: onVFSChange,
				stopCh:      make(chan struct{}),
			}
			gpuSink := newJSGPUSink()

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
				sess.tapViewIOS(id)
			} else if sess.platform == "android" {
				sess.tapViewAndroid(id)
			} else {
				sess.tapViewExtra(id)
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("setViewText", js.FuncOf(func(this js.Value, args []js.Value) any {
		id := uint64(args[0].Float())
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
			if sess.platform != "ios" {
				sess.setViewTextAndroid(id, txt)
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
				sess.selectSegmentIOS(id, idx)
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
				sess.tapDialogIOS(idx, txt)
			} else {
				sess.tapDialogAndroid(idx, txt)
			}
			return sess.snapshotJSON(), nil
		})
	}))

	api.Set("setClipboard", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess != nil && len(args) >= 1 {
			sess.mu.Lock()
			if sess.platform == "ios" {
				sess.setClipboardIOS(args[0].String())
			} else {
				sess.setClipboardAndroid(args[0].String())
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
				sess.videoEndedIOS()
			} else {
				sess.videoEndedAndroid()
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
				sess.dismissOverlayIOS()
			} else {
				sess.dismissOverlayAndroid()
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
				sess.tickTimersIOS()
			} else if sess.platform == "android" {
				sess.tickTimersAndroid()
			} else {
				sess.tickTimersExtra()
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
			data, ok = sess.readVfsFileIOS(p)
		} else {
			data, ok = sess.readVfsFileAndroid(p)
		}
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
		if sess.platform == "ios" {
			out = sess.listVfsIOS(dir)
		} else if sess.platform == "android" {
			out = sess.listVfsAndroid(dir)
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
		if sess.platform == "ios" {
			return sess.writeVfsFileIOS(p, data)
		}
		return sess.writeVfsFileAndroid(p, data)
	}))

	api.Set("mkdirVfs", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 1 {
			return false
		}
		p := args[0].String()
		if sess.platform == "ios" {
			return sess.mkdirVfsIOS(p)
		}
		return sess.mkdirVfsAndroid(p)
	}))

	api.Set("deleteVfsPath", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil || len(args) < 1 {
			return false
		}
		p := args[0].String()
		if sess.platform == "ios" {
			return sess.deleteVfsPathIOS(p)
		}
		return sess.deleteVfsPathAndroid(p)
	}))

	api.Set("getVfsInfo", js.FuncOf(func(this js.Value, args []js.Value) any {
		if sess == nil {
			return "{}"
		}
		var info map[string]any
		if sess.platform == "ios" {
			info = sess.getVfsInfoIOS()
		} else {
			info = sess.getVfsInfoAndroid()
		}
		b, _ := json.Marshal(info)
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
				st, mime, respHdrs, data, handled = sess.webInterceptAndroid(reqURL, method, hdrs)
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
			if sess == nil {
				return "", fmt.Errorf("not booted")
			}
			if sess.platform == "ios" {
				return sess.webCallJSInterfaceIOS(iface, meth, argsJSON)
			}
			if sess.platform != "android" {
				return "", fmt.Errorf("not booted")
			}
			var callArgs []string
			_ = json.Unmarshal([]byte(argsJSON), &callArgs)
			return sess.webCallJSInterfaceAndroid(iface, meth, callArgs)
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
			if sess.platform == "ios" {
				sess.onVSyncIOS(ts)
			} else if sess.platform == "android" {
				sess.onVSyncAndroid(ts)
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
			if sess.platform == "ios" {
				sess.mu.Lock()
				sess.sendTouchIOS(action, ptrID, x, y)
				sess.mu.Unlock()
			} else if sess.platform == "android" {
				sess.sendTouchAndroid(action, ptrID, x, y)
			} else {
				sess.mu.Lock()
				sess.sendTouchExtra(action, x, y)
				sess.mu.Unlock()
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
			if sess.platform == "android" {
				sess.sendKeyAndroid(action, keyCode)
			} else {
				sess.mu.Lock()
				sess.sendKeyExtra(action, keyCode)
				sess.mu.Unlock()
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
		if sess != nil && sess.platform == "android" {
			sess.refreshBuildProfileAndroid()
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
		return makePromise(func() (any, error) {
			if sess == nil {
				return nil, fmt.Errorf("not booted")
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			sess.harmonyActionExtra(act, val)
			return sess.snapshotJSON(), nil
		})
	}))

	js.Global().Set("WasmAny", api)
	select {}
}
