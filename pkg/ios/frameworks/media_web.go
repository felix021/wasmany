package frameworks

import (
	"strings"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type avPlayerData struct {
	CurrentItem uint64
	Rate        float32
	Muted       bool
	Volume      float32
}

type avPlayerItemData struct {
	URL      string
	Asset    uint64
	Duration float64
	Status   int64
}

type avPlayerLayerData struct {
	Player uint64
}

func (e *Env) playerURL(playerPtr uint64) string {
	if playerPtr == 0 {
		return ""
	}
	if ho := e.RT.GetHostObj(playerPtr); ho != nil {
		if pd, ok := ho.Data.(*avPlayerData); ok && pd.CurrentItem != 0 {
			if iho := e.RT.GetHostObj(pd.CurrentItem); iho != nil {
				if id, ok2 := iho.Data.(*avPlayerItemData); ok2 {
					return id.URL
				}
			}
		}
	}
	return ""
}

func (e *Env) RegisterMediaAndMisc() {
	rt := e.RT

	// AVFoundation & AVFAudio
	rt.RegisterHostClass("AVURLAsset", "NSObject")
	rt.RegisterHostClass("AVPlayerItem", "NSObject")
	rt.RegisterHostClass("AVPlayer", "NSObject")
	rt.RegisterHostClass("AVPlayerLayer", "CALayer")
	rt.RegisterHostClass("AVAudioSession", "NSObject")

	// WebKit
	rt.RegisterHostClass("WKWebViewConfiguration", "NSObject")
	rt.RegisterHostClass("WKWebsiteDataStore", "NSObject")
	rt.RegisterHostClass("WKPreferences", "NSObject")
	rt.RegisterHostClass("WKWebpagePreferences", "NSObject")
	rt.RegisterHostClass("WKUserContentController", "NSObject")
	rt.RegisterHostClass("WKUserScript", "NSObject")
	rt.RegisterHostClass("WKContentWorld", "NSObject")
	rt.RegisterHostClass("WKNavigation", "NSObject")
	rt.RegisterHostClass("WKScriptMessage", "NSObject")
	rt.RegisterHostClass("WKURLSchemeTask", "NSObject")
	rt.RegisterHostClass("WKWebView", "UIView")

	// Other system frameworks
	rt.RegisterHostClass("ASIdentifierManager", "NSObject")
	rt.RegisterHostClass("CTTelephonyNetworkInfo", "NSObject")
	rt.RegisterHostClass("CMMotionManager", "NSObject")
	rt.RegisterHostClass("JSContext", "NSObject")
	rt.RegisterHostClass("SFSafariViewController", "UIViewController")
	rt.RegisterHostClass("SKStoreProductViewController", "UIViewController")
	rt.RegisterHostClass("SKOverlay", "NSObject")
	rt.RegisterHostClass("SKOverlayAppConfiguration", "NSObject")
	rt.RegisterHostClass("SKAdImpression", "NSObject")

	// String constants
	setStrSym := func(sym, val string) {
		p := rt.AllocDataSymbol(sym, 8)
		rt.Mem.Write64(p, rt.MakeNSString(val))
	}
	for _, s := range []string{
		"AVLayerVideoGravityResize", "AVLayerVideoGravityResizeAspect", "AVLayerVideoGravityResizeAspectFill",
		"AVPlayerItemDidPlayToEndTimeNotification",
		"AVAudioSessionCategoryAmbient", "AVAudioSessionCategorySoloAmbient",
		"AVAudioSessionInterruptionNotification", "AVAudioSessionInterruptionTypeKey",
		"AVAudioSessionRouteChangeNotification", "AVAudioSessionRouteChangeReasonKey",
		"CTRadioAccessTechnologyCDMA1x", "CTRadioAccessTechnologyCDMAEVDORev0",
		"CTRadioAccessTechnologyCDMAEVDORevA", "CTRadioAccessTechnologyCDMAEVDORevB",
		"CTRadioAccessTechnologyEdge", "CTRadioAccessTechnologyGPRS",
		"CTRadioAccessTechnologyHSDPA", "CTRadioAccessTechnologyHSUPA",
		"CTRadioAccessTechnologyLTE", "CTRadioAccessTechnologyWCDMA",
		"CTRadioAccessTechnologyeHRPD",
		"kUTTagClassFilenameExtension", "kUTTagClassMIMEType",
		"kCFNetworkProxiesHTTPProxy", "kCFStreamNetworkServiceType",
		"kCFStreamNetworkServiceTypeBackground", "kCFStreamPropertySSLSettings",
		"kCFStreamSSLAllowsAnyRoot", "kCFStreamSSLAllowsExpiredCertificates",
		"kCFStreamSSLAllowsExpiredRoots", "kCFStreamSSLCertificates",
		"kCFStreamSSLIsServer", "kCFStreamSSLLevel", "kCFStreamSSLPeerName",
		"kCFStreamSSLValidatesCertificateChain",
		"SKStoreProductParameterITunesItemIdentifier",
		"SKStoreProductParameterAdNetworkIdentifier",
		"SKStoreProductParameterAdNetworkCampaignIdentifier",
		"SKStoreProductParameterAdNetworkNonce",
		"SKStoreProductParameterAdNetworkTimestamp",
		"SKStoreProductParameterAdNetworkAttributionSignature",
		"SKStoreProductParameterAdNetworkSourceAppStoreIdentifier",
		"SKStoreProductParameterAdNetworkVersion",
		"SKStoreProductParameterCustomProductPageIdentifier",
	} {
		setStrSym("_"+s, s)
	}
	rt.AllocDataSymbol("_kCMTimeZero", 24)

	// CoreMedia CMTime: struct { int64 value; int32 timescale; uint32 flags; int64 epoch; } (24 bytes = X0, X1, X2)
	rt.RegisterSymbol("_CMTimeMake", func(rt *objc.Runtime) {
		val := rt.CPU.X[0]
		ts := uint32(rt.CPU.X[1])
		rt.CPU.X[0] = val
		rt.CPU.X[1] = uint64(ts) | (1 << 32) // valid flag
		rt.CPU.X[2] = 0
	})
	rt.RegisterSymbol("_CMTimeMakeWithSeconds", func(rt *objc.Runtime) {
		sec := rt.CPU.GetD(0)
		ts := uint32(rt.CPU.X[0])
		if ts == 0 {
			ts = 600
		}
		rt.CPU.X[0] = uint64(int64(sec * float64(ts)))
		rt.CPU.X[1] = uint64(ts) | (1 << 32)
		rt.CPU.X[2] = 0
	})
	rt.RegisterSymbol("_CMTimeGetSeconds", func(rt *objc.Runtime) {
		val := int64(rt.CPU.X[0])
		ts := int32(rt.CPU.X[1] & 0xffffffff)
		if ts == 0 {
			rt.CPU.SetD(0, 0)
		} else {
			rt.CPU.SetD(0, float64(val)/float64(ts))
		}
	})

	// SystemConfiguration reachability (always report reachable via WiFi!)
	rt.RegisterSymbol("_SCNetworkReachabilityCreateWithName", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_SCNetworkReachabilityCreateWithAddress", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_SCNetworkReachabilityGetFlags", func(rt *objc.Runtime) {
		if rt.CPU.X[1] != 0 {
			rt.Mem.Write32(rt.CPU.X[1], 2) // kSCNetworkReachabilityFlagsReachable
		}
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_SCNetworkReachabilitySetCallback", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_SCNetworkReachabilityScheduleWithRunLoop", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_SCNetworkReachabilityUnscheduleFromRunLoop", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_CFNetworkCopySystemProxySettings", func(rt *objc.Runtime) { rt.CPU.X[0] = e.MakeNSDictionary(nil) })
	rt.RegisterSymbol("_UTTypeCreatePreferredIdentifierForTag", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.MakeNSString("public.data") })
	rt.RegisterSymbol("_UTTypeCopyPreferredTagWithClass", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.MakeNSString("application/octet-stream") })

	// AVURLAsset
	rt.AddClassMethod("AVURLAsset", "URLAssetWithURL:options:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVURLAsset", e.urlString(rt.CPU.X[2]))
	})
	rt.AddMethod("AVURLAsset", "initWithURL:options:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = e.urlString(rt.CPU.X[2])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("AVURLAsset", "URL", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if s, ok := ho.Data.(string); ok {
				rt.CPU.X[0] = rt.AllocHostObj("NSURL", s)
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("AVURLAsset", "duration", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 10 * 600 // 10 seconds
		rt.CPU.X[1] = 600 | (1 << 32)
		rt.CPU.X[2] = 0
	})

	// AVPlayerItem
	rt.AddClassMethod("AVPlayerItem", "playerItemWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVPlayerItem", &avPlayerItemData{URL: e.urlString(rt.CPU.X[2]), Duration: 10.0, Status: 1})
	})
	rt.AddClassMethod("AVPlayerItem", "playerItemWithAsset:", func(rt *objc.Runtime, self uint64, sel string) {
		u := ""
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			u, _ = ho.Data.(string)
		}
		rt.CPU.X[0] = rt.AllocHostObj("AVPlayerItem", &avPlayerItemData{URL: u, Asset: rt.CPU.X[2], Duration: 10.0, Status: 1})
	})
	rt.AddMethod("AVPlayerItem", "initWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &avPlayerItemData{URL: e.urlString(rt.CPU.X[2]), Duration: 10.0, Status: 1}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("AVPlayerItem", "initWithAsset:", func(rt *objc.Runtime, self uint64, sel string) {
		u := ""
		if ho := rt.GetHostObj(rt.CPU.X[2]); ho != nil {
			u, _ = ho.Data.(string)
		}
		rt.EnsureHostObj(self).Data = &avPlayerItemData{URL: u, Asset: rt.CPU.X[2], Duration: 10.0, Status: 1}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("AVPlayerItem", "status", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 }) // ReadyToPlay
	rt.AddMethod("AVPlayerItem", "duration", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 10 * 600
		rt.CPU.X[1] = 600 | (1 << 32)
		rt.CPU.X[2] = 0
	})
	rt.AddMethod("AVPlayerItem", "currentTime", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
		rt.CPU.X[1] = 600 | (1 << 32)
		rt.CPU.X[2] = 0
	})

	// AVPlayer
	getPlayer := func(self uint64) *avPlayerData {
		ho := rt.EnsureHostObj(self)
		if pd, ok := ho.Data.(*avPlayerData); ok {
			return pd
		}
		pd := &avPlayerData{Volume: 1.0}
		ho.Data = pd
		return pd
	}
	rt.AddClassMethod("AVPlayer", "playerWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		item := rt.AllocHostObj("AVPlayerItem", &avPlayerItemData{URL: e.urlString(rt.CPU.X[2]), Duration: 10.0, Status: 1})
		rt.CPU.X[0] = rt.AllocHostObj("AVPlayer", &avPlayerData{CurrentItem: item, Volume: 1.0})
	})
	rt.AddClassMethod("AVPlayer", "playerWithPlayerItem:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVPlayer", &avPlayerData{CurrentItem: rt.CPU.X[2], Volume: 1.0})
	})
	rt.AddMethod("AVPlayer", "initWithPlayerItem:", func(rt *objc.Runtime, self uint64, sel string) {
		getPlayer(self).CurrentItem = rt.CPU.X[2]
		rt.CPU.X[0] = self
	})
	rt.AddMethod("AVPlayer", "initWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		getPlayer(self).CurrentItem = rt.AllocHostObj("AVPlayerItem", &avPlayerItemData{URL: e.urlString(rt.CPU.X[2]), Duration: 10.0, Status: 1})
		rt.CPU.X[0] = self
	})
	rt.AddMethod("AVPlayer", "replaceCurrentItemWithPlayerItem:", func(rt *objc.Runtime, self uint64, sel string) {
		getPlayer(self).CurrentItem = rt.CPU.X[2]
	})
	rt.AddMethod("AVPlayer", "currentItem", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getPlayer(self).CurrentItem
	})
	rt.AddMethod("AVPlayer", "play", func(rt *objc.Runtime, self uint64, sel string) {
		pd := getPlayer(self)
		pd.Rate = 1.0
		e.ActivePlayer = self
		e.VideoEnded = false
		u := e.playerURL(self)
		e.ActiveVideoURL = u
		rt.Log("[av] AVPlayer play: %s", u)
		if e.OnPlayVideo != nil {
			e.OnPlayVideo(u, self)
		}
		if e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
	})
	rt.AddMethod("AVPlayer", "pause", func(rt *objc.Runtime, self uint64, sel string) {
		getPlayer(self).Rate = 0
	})
	rt.AddMethod("AVPlayer", "rate", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetS(0, getPlayer(self).Rate)
	})
	rt.AddMethod("AVPlayer", "setMuted:", func(rt *objc.Runtime, self uint64, sel string) {
		getPlayer(self).Muted = rt.CPU.X[2] != 0
	})
	rt.AddMethod("AVPlayer", "isMuted", func(rt *objc.Runtime, self uint64, sel string) {
		if getPlayer(self).Muted {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("AVPlayer", "setVolume:", func(rt *objc.Runtime, self uint64, sel string) {
		getPlayer(self).Volume = rt.CPU.GetS(0)
	})
	rt.AddMethod("AVPlayer", "volume", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetS(0, getPlayer(self).Volume)
	})
	rt.AddMethod("AVPlayer", "addPeriodicTimeObserverForInterval:queue:usingBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSObject", "timeObserver")
	})
	rt.AddMethod("AVPlayer", "removeTimeObserver:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("AVPlayer", "seekToTime:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("AVPlayer", "seekToTime:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		if cb := rt.CPU.X[2]; cb != 0 {
			rt.InvokeBlock(cb, 1)
		}
	})

	// AVPlayerLayer
	rt.AddClassMethod("AVPlayerLayer", "playerLayerWithPlayer:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("AVPlayerLayer", &avPlayerLayerData{Player: rt.CPU.X[2]})
	})
	rt.AddMethod("AVPlayerLayer", "setVideoGravity:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("AVPlayerLayer", "setPlayer:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &avPlayerLayerData{Player: rt.CPU.X[2]}
	})

	// AVAudioSession
	audioSess := rt.AllocHostObj("AVAudioSession", nil)
	rt.AddClassMethod("AVAudioSession", "sharedInstance", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = audioSess
	})
	rt.AddMethod("AVAudioSession", "outputVolume", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.SetS(0, 0.8) })
	rt.AddMethod("AVAudioSession", "setCategory:error:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("AVAudioSession", "setCategory:withOptions:error:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("AVAudioSession", "setActive:error:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.RegisterHostClass("AVAudioSessionRouteDescription", "NSObject")
	rt.RegisterHostClass("AVAudioSessionPortDescription", "NSObject")
	portDesc := rt.AllocHostObj("AVAudioSessionPortDescription", nil)
	rt.AddMethod("AVAudioSessionPortDescription", "portType", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("Speaker")
	})
	routeDesc := rt.AllocHostObj("AVAudioSessionRouteDescription", nil)
	rt.AddMethod("AVAudioSessionRouteDescription", "outputs", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray([]uint64{portDesc})
	})
	rt.AddMethod("AVAudioSessionRouteDescription", "inputs", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(nil)
	})
	rt.AddMethod("AVAudioSession", "currentRoute", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = routeDesc
	})
	rt.RegisterHostClass("CTCarrier", "NSObject")
	carrierObj := rt.AllocHostObj("CTCarrier", nil)
	rt.AddMethod("CTCarrier", "carrierName", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("WasmAny") })
	rt.AddMethod("CTCarrier", "mobileCountryCode", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("310") })
	rt.AddMethod("CTCarrier", "mobileNetworkCode", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("260") })
	rt.AddMethod("CTCarrier", "isoCountryCode", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.MakeNSString("us") })
	rt.AddMethod("CTTelephonyNetworkInfo", "subscriberCellularProvider", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = carrierObj
	})

	// WKWebView & WebKit configuration / custom URL scheme handler support
	defaultDataStore := rt.AllocHostObj("WKWebsiteDataStore", nil)
	rt.AddClassMethod("WKWebsiteDataStore", "defaultDataStore", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = defaultDataStore
	})
	rt.AddClassMethod("WKWebsiteDataStore", "nonPersistentDataStore", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("WKWebsiteDataStore", nil)
	})
	rt.AddMethod("WKWebsiteDataStore", "httpCookieStore", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSObject", nil)
	})
	rt.AddMethod("WKPreferences", "setJavaScriptEnabled:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKPreferences", "setJavaScriptCanOpenWindowsAutomatically:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKPreferences", "setFraudulentWebsiteWarningEnabled:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKPreferences", "setElementFullscreenEnabled:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebpagePreferences", "setAllowsContentJavaScript:", func(rt *objc.Runtime, self uint64, sel string) {})

	schemeHandlers := map[uint64]map[string]uint64{} // configPtr -> scheme -> handlerPtr
	type schemeTaskData struct {
		req  uint64
		body []byte
	}
	rt.AddMethod("WKURLSchemeTask", "request", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if td, ok := ho.Data.(*schemeTaskData); ok {
				rt.CPU.X[0] = td.req
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("WKURLSchemeTask", "didReceiveResponse:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKURLSchemeTask", "didReceiveData:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if td, ok := ho.Data.(*schemeTaskData); ok {
				if b := e.ReadNSData(rt.CPU.X[2]); len(b) > 0 {
					td.body = append(td.body, b...)
				}
			}
		}
	})
	rt.AddMethod("WKURLSchemeTask", "didFinish", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKURLSchemeTask", "didFailWithError:", func(rt *objc.Runtime, self uint64, sel string) {})

	rt.AddMethod("WKWebViewConfiguration", "userContentController", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if ho.Props["ucc"] == 0 {
			ho.Props["ucc"] = rt.AllocHostObj("WKUserContentController", nil)
		}
		rt.CPU.X[0] = ho.Props["ucc"]
	})
	rt.AddMethod("WKWebViewConfiguration", "preferences", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if ho.Props["prefs"] == 0 {
			ho.Props["prefs"] = rt.AllocHostObj("WKPreferences", nil)
		}
		rt.CPU.X[0] = ho.Props["prefs"]
	})
	rt.AddMethod("WKWebViewConfiguration", "defaultWebpagePreferences", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if ho.Props["pagePrefs"] == 0 {
			ho.Props["pagePrefs"] = rt.AllocHostObj("WKWebpagePreferences", nil)
		}
		rt.CPU.X[0] = ho.Props["pagePrefs"]
	})
	rt.AddMethod("WKWebViewConfiguration", "websiteDataStore", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if ho.Props["dataStore"] == 0 {
			ho.Props["dataStore"] = defaultDataStore
		}
		rt.CPU.X[0] = ho.Props["dataStore"]
	})
	rt.AddMethod("WKWebViewConfiguration", "setWebsiteDataStore:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["dataStore"] = rt.CPU.X[2]
	})
	rt.AddMethod("WKWebViewConfiguration", "setURLSchemeHandler:forURLScheme:", func(rt *objc.Runtime, self uint64, sel string) {
		handler := rt.CPU.X[2]
		scheme := strings.ToLower(rt.GoString(rt.CPU.X[3]))
		if scheme != "" && handler != 0 {
			if schemeHandlers[self] == nil {
				schemeHandlers[self] = map[string]uint64{}
			}
			schemeHandlers[self][scheme] = handler
			rt.Log("[web] WKWebViewConfiguration setURLSchemeHandler(%s://)", scheme)
		}
	})
	for _, s := range []string{
		"setAllowsInlineMediaPlayback:", "setMediaTypesRequiringUserActionForPlayback:",
		"setUserContentController:", "setPreferences:", "setAllowsPictureInPictureMediaPlayback:",
		"setDefaultWebpagePreferences:", "setApplicationNameForUserAgent:",
		"setSuppressesIncrementalRendering:", "setLimitsNavigationsToAppBoundDomains:",
		"setDataDetectorTypes:",
	} {
		rt.AddMethod("WKWebViewConfiguration", s, func(rt *objc.Runtime, self uint64, sel string) {})
	}
	rt.AddMethod("WKUserContentController", "addUserScript:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKUserContentController", "addScriptMessageHandler:name:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKUserContentController", "addScriptMessageHandler:contentWorld:name:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKUserContentController", "removeScriptMessageHandlerForName:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKUserScript", "initWithSource:injectionTime:forMainFrameOnly:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("WKUserScript", "initWithSource:injectionTime:forMainFrameOnly:inContentWorld:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddClassMethod("WKContentWorld", "pageWorld", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("WKContentWorld", nil)
	})
	rt.AddClassMethod("WKContentWorld", "defaultClientWorld", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("WKContentWorld", nil)
	})

	rt.AddMethod("WKWebView", "initWithFrame:configuration:", func(rt *objc.Runtime, self uint64, sel string) {
		vn := e.getView(self)
		x, y, w, h := rt.ReadRectRegs()
		vn.Frame = [4]float64{x, y, w, h}
		vn.Bounds = [4]float64{0, 0, w, h}
		if rt.CPU.X[2] != 0 {
			rt.EnsureHostObj(self).Props["configuration"] = rt.CPU.X[2]
		}
		e.ActiveWebView = self
		rt.CPU.X[0] = self
	})
	rt.AddMethod("WKWebView", "configuration", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		cfg := ho.Props["configuration"]
		if cfg == 0 {
			cfg = rt.AllocHostObj("WKWebViewConfiguration", nil)
			ho.Props["configuration"] = cfg
		}
		rt.CPU.X[0] = cfg
	})
	rt.AddMethod("WKWebView", "setNavigationDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["navigationDelegate"] = rt.CPU.X[2]
	})
	rt.AddMethod("WKWebView", "navigationDelegate", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.EnsureHostObj(self).Props["navigationDelegate"]
	})
	rt.AddMethod("WKWebView", "setUIDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["UIDelegate"] = rt.CPU.X[2]
	})
	rt.AddMethod("WKWebView", "scrollView", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("UIScrollView", nil)
	})
	rt.AddMethod("WKWebView", "setOpaque:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebView", "setAllowsLinkPreview:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebView", "setAllowsBackForwardNavigationGestures:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebView", "setCustomUserAgent:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebView", "setInspectable:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebView", "loadRequest:", func(rt *objc.Runtime, self uint64, sel string) {
		req := rt.CPU.X[2]
		u := ""
		if urlObj := rt.CallObjC(req, "URL"); urlObj != 0 {
			u = e.urlString(urlObj)
		}
		vn := e.getView(self)
		vn.WebURL = u
		vn.WebHTML = ""
		if strings.HasPrefix(u, "file://") {
			if b, ok := e.VFS.ReadFile(strings.TrimPrefix(u, "file://")); ok {
				vn.WebHTML = string(b)
			}
		} else if idx := strings.Index(u, "://"); idx > 0 {
			scheme := strings.ToLower(u[:idx])
			cfg := rt.EnsureHostObj(self).Props["configuration"]
			if m := schemeHandlers[cfg]; m != nil {
				if handler := m[scheme]; handler != 0 {
					td := &schemeTaskData{req: req}
					task := rt.AllocHostObj("WKURLSchemeTask", td)
					rt.CallObjC(handler, "webView:startURLSchemeTask:", self, task)
					rt.DrainQueues(500)
					if len(td.body) > 0 {
						vn.WebHTML = string(td.body)
						rt.Log("[web] WKURLSchemeHandler(%s://) served %d bytes", scheme, len(td.body))
					}
				}
			}
		}
		e.ActiveWebView = self
		e.ActiveWebURL = u
		e.ActiveWebHTML = vn.WebHTML
		e.ActiveWebBase = ""
		rt.Log("[web] WKWebView loadRequest: %s", u)
		if e.OnLoadWeb != nil {
			e.OnLoadWeb(u, vn.WebHTML, "", self)
		}
		nav := rt.AllocHostObj("WKNavigation", u)
		e.fireWebViewDidFinish(self, nav)
		rt.CPU.X[0] = nav
	})
	rt.AddMethod("WKWebView", "loadHTMLString:baseURL:", func(rt *objc.Runtime, self uint64, sel string) {
		html := rt.GoString(rt.CPU.X[2])
		base := e.urlString(rt.CPU.X[3])
		vn := e.getView(self)
		vn.WebHTML = html
		vn.WebBaseURL = base
		vn.WebURL = ""
		e.ActiveWebView = self
		e.ActiveWebURL = ""
		e.ActiveWebHTML = html
		e.ActiveWebBase = base
		rt.Log("[web] WKWebView loadHTMLString (%d bytes, base=%s)", len(html), base)
		if e.OnLoadWeb != nil {
			e.OnLoadWeb("", html, base, self)
		}
		nav := rt.AllocHostObj("WKNavigation", base)
		e.fireWebViewDidFinish(self, nav)
		rt.CPU.X[0] = nav
	})
	rt.AddMethod("WKWebView", "loadFileURL:allowingReadAccessToURL:", func(rt *objc.Runtime, self uint64, sel string) {
		u := e.urlString(rt.CPU.X[2])
		vn := e.getView(self)
		vn.WebURL = u
		if b, ok := e.VFS.ReadFile(strings.TrimPrefix(u, "file://")); ok {
			vn.WebHTML = string(b)
		}
		e.ActiveWebView = self
		e.ActiveWebURL = u
		e.ActiveWebHTML = vn.WebHTML
		e.ActiveWebBase = ""
		rt.Log("[web] WKWebView loadFileURL: %s (%d bytes)", u, len(vn.WebHTML))
		if e.OnLoadWeb != nil {
			e.OnLoadWeb(u, vn.WebHTML, "", self)
		}
		nav := rt.AllocHostObj("WKNavigation", u)
		e.fireWebViewDidFinish(self, nav)
		rt.CPU.X[0] = nav
	})
	rt.AddMethod("WKWebView", "evaluateJavaScript:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		jsStr := rt.GoString(rt.CPU.X[2])
		cb := rt.CopyBlock(rt.CPU.X[3])
		if strings.Contains(jsStr, "navigator.userAgent") {
			if cb != 0 {
				rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
					Fn: func() {
						rt.InvokeBlock(cb, rt.MakeNSString("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148"), 0)
					},
				})
			}
			return
		}
		if cb != 0 {
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
				Fn: func() { rt.InvokeBlock(cb, 0, 0) },
			})
		}
	})
	rt.AddMethod("WKWebView", "stopLoading", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("WKWebView", "URL", func(rt *objc.Runtime, self uint64, sel string) {
		u := e.getView(self).WebURL
		if u != "" {
			rt.CPU.X[0] = rt.AllocHostObj("NSURL", u)
		}
	})

	// ASIdentifierManager
	asMgr := rt.AllocHostObj("ASIdentifierManager", nil)
	rt.AddClassMethod("ASIdentifierManager", "sharedManager", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = asMgr
	})
	rt.AddMethod("ASIdentifierManager", "isAdvertisingTrackingEnabled", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("ASIdentifierManager", "advertisingIdentifier", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSUUID", "00000000-0000-0000-0000-000000000000")
	})

	// CTTelephonyNetworkInfo
	rt.AddMethod("CTTelephonyNetworkInfo", "currentRadioAccessTechnology", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString("CTRadioAccessTechnologyLTE")
	})
	rt.AddMethod("CTTelephonyNetworkInfo", "serviceCurrentRadioAccessTechnology", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSDictionary(map[string]uint64{"0": rt.MakeNSString("CTRadioAccessTechnologyLTE")})
	})

	// SKStoreProductViewController
	rt.AddMethod("SKStoreProductViewController", "loadProductWithParameters:completionBlock:", func(rt *objc.Runtime, self uint64, sel string) {
		cb := rt.CopyBlock(rt.CPU.X[3])
		if cb != 0 {
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
				Fn: func() { rt.InvokeBlock(cb, 1, 0) },
			})
		}
	})
	rt.AddMethod("SKStoreProductViewController", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {})
}

func (e *Env) fireWebViewDidFinish(webView, nav uint64) {
	del := e.RT.EnsureHostObj(webView).Props["navigationDelegate"]
	if del == 0 {
		return
	}
	cls := e.RT.GetObjectClass(del)
	if cls == nil {
		return
	}
	e.RT.MainQueue = append(e.RT.MainQueue, objc.DispatchTask{
		Fn: func() {
			if e.RT.LookupMethod(cls, "webView:didFinishNavigation:") != nil {
				e.RT.CallObjC(del, "webView:didFinishNavigation:", webView, nav)
			}
		},
	})
}

// NotifyVideoEnded fires AVPlayerItemDidPlayToEndTimeNotification to registered observers.
func (e *Env) NotifyVideoEnded() {
	if e.ActivePlayer == 0 {
		return
	}
	e.VideoEnded = true
	if ho := e.RT.GetHostObj(e.ActivePlayer); ho != nil {
		if pd, ok := ho.Data.(*avPlayerData); ok && pd.CurrentItem != 0 {
			e.PostNotification("AVPlayerItemDidPlayToEndTimeNotification", pd.CurrentItem, 0)
			e.RT.DrainQueues(2000)
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
		}
	}
}
