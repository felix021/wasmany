package frameworks

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type wkUserScriptData struct {
	Source        string
	InjectionTime int64 // 0=AtDocumentStart, 1=AtDocumentEnd
	MainFrameOnly bool
}

type wkUserContentData struct {
	Scripts  []*wkUserScriptData
	Handlers map[string]uint64
}

type wkScriptMessageData struct {
	Name      string
	Body      uint64
	WebView   uint64
	FrameInfo uint64
}

type wkFrameInfoData struct {
	MainFrame      bool
	Request        uint64
	SecurityOrigin uint64
}

type wkSecurityOriginData struct {
	Protocol string
	Host     string
	Port     int64
}

const defaultIOSWKWebViewUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148"

type schemeTaskData struct {
	req     uint64
	status  int
	mime    string
	headers map[string]string
	body    []byte
	done    bool
	failErr string
}

type UIWebUserScript struct {
	Source        string `json:"source"`
	InjectionTime int64  `json:"injectionTime"`
}

type UIWebViewSnap struct {
	ViewID          uint64            `json:"viewId,omitempty"`
	WebRevision     uint64            `json:"webRevision,omitempty"`
	URL             string            `json:"url"`
	HTML            string            `json:"html,omitempty"`
	UserAgent       string            `json:"userAgent,omitempty"`
	UserScripts     []UIWebUserScript `json:"userScripts,omitempty"`
	MessageHandlers []string          `json:"messageHandlers,omitempty"`
	CustomSchemes   []string          `json:"customSchemes,omitempty"`
}

func (e *Env) effectiveWebViewUserAgent(webView uint64) string {
	if webView != 0 && e.wkCustomUserAgent != nil && e.wkCustomUserAgent[webView] != "" {
		return e.wkCustomUserAgent[webView]
	}
	if webView != 0 && e.RT != nil && e.wkAppNameForUA != nil {
		if ho := e.RT.GetHostObj(webView); ho != nil {
			if cfg := ho.Props["configuration"]; cfg != 0 {
				if appName := strings.TrimSpace(e.wkAppNameForUA[cfg]); appName != "" {
					return defaultIOSWKWebViewUA + " " + appName
				}
			}
		}
	}
	return defaultIOSWKWebViewUA
}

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
	rt.RegisterHostClass("WKFrameInfo", "NSObject")
	rt.RegisterHostClass("WKSecurityOrigin", "NSObject")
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

	if e.wkSchemeHandlers == nil {
		e.wkSchemeHandlers = map[uint64]map[string]uint64{}
	}
	if e.wkUserContent == nil {
		e.wkUserContent = map[uint64]*wkUserContentData{}
	}
	getUCCData := func(uccPtr uint64) *wkUserContentData {
		if d, ok := e.wkUserContent[uccPtr]; ok {
			return d
		}
		d := &wkUserContentData{Handlers: map[string]uint64{}}
		e.wkUserContent[uccPtr] = d
		return d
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
	rt.AddMethod("WKURLSchemeTask", "didReceiveResponse:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if td, ok := ho.Data.(*schemeTaskData); ok {
				if respHo := rt.HostObjs[rt.CPU.X[2]]; respHo != nil {
					if r, ok := respHo.Data.(*urlRespData); ok {
						if r.StatusCode > 0 {
							td.status = int(r.StatusCode)
						}
						if r.MIMEType != "" {
							td.mime = r.MIMEType
						}
						if td.headers == nil {
							td.headers = map[string]string{}
						}
						for k, v := range r.Headers {
							td.headers[k] = v
							if strings.EqualFold(k, "content-type") && td.mime == "" {
								td.mime = v
							}
						}
					}
				}
			}
		}
	})
	rt.AddMethod("WKURLSchemeTask", "didReceiveData:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if td, ok := ho.Data.(*schemeTaskData); ok {
				if b := e.ReadNSData(rt.CPU.X[2]); len(b) > 0 {
					td.body = append(td.body, b...)
				}
			}
		}
	})
	rt.AddMethod("WKURLSchemeTask", "didFinish", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if td, ok := ho.Data.(*schemeTaskData); ok {
				td.done = true
			}
		}
	})
	rt.AddMethod("WKURLSchemeTask", "didFailWithError:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if td, ok := ho.Data.(*schemeTaskData); ok {
				errMsg := "URL scheme task failed"
				if errPtr := rt.CPU.X[2]; errPtr != 0 {
					if descPtr := rt.CallObjC(errPtr, "localizedDescription"); descPtr != 0 {
						if s := strings.TrimSpace(rt.GoString(descPtr)); s != "" {
							errMsg = s
						}
					}
				}
				td.failErr = errMsg
				td.done = true
			}
		}
	})

	rt.AddMethod("WKScriptMessage", "name", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if m, ok := ho.Data.(*wkScriptMessageData); ok {
				rt.CPU.X[0] = rt.MakeNSString(m.Name)
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString("")
	})
	rt.AddMethod("WKScriptMessage", "body", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if m, ok := ho.Data.(*wkScriptMessageData); ok {
				rt.CPU.X[0] = m.Body
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("WKScriptMessage", "webView", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if m, ok := ho.Data.(*wkScriptMessageData); ok {
				rt.CPU.X[0] = m.WebView
				return
			}
		}
		rt.CPU.X[0] = e.ActiveWebView
	})
	rt.AddMethod("WKScriptMessage", "frameInfo", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if m, ok := ho.Data.(*wkScriptMessageData); ok {
				rt.CPU.X[0] = m.FrameInfo
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("WKFrameInfo", "isMainFrame", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if fi, ok := ho.Data.(*wkFrameInfoData); ok && fi.MainFrame {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("WKFrameInfo", "request", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if fi, ok := ho.Data.(*wkFrameInfoData); ok {
				rt.CPU.X[0] = fi.Request
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("WKFrameInfo", "securityOrigin", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if fi, ok := ho.Data.(*wkFrameInfoData); ok {
				rt.CPU.X[0] = fi.SecurityOrigin
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("WKSecurityOrigin", "protocol", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if so, ok := ho.Data.(*wkSecurityOriginData); ok {
				rt.CPU.X[0] = rt.MakeNSString(so.Protocol)
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString("tauri")
	})
	rt.AddMethod("WKSecurityOrigin", "host", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if so, ok := ho.Data.(*wkSecurityOriginData); ok {
				rt.CPU.X[0] = rt.MakeNSString(so.Host)
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString("localhost")
	})
	rt.AddMethod("WKSecurityOrigin", "port", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[self]; ho != nil {
			if so, ok := ho.Data.(*wkSecurityOriginData); ok {
				rt.CPU.X[0] = uint64(so.Port)
				return
			}
		}
		rt.CPU.X[0] = 0
	})

	rt.AddMethod("WKWebViewConfiguration", "userContentController", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if ho.Props["ucc"] == 0 {
			ho.Props["ucc"] = rt.AllocHostObj("WKUserContentController", nil)
		}
		rt.CPU.X[0] = ho.Props["ucc"]
	})
	rt.AddMethod("WKWebViewConfiguration", "setUserContentController:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["ucc"] = rt.CPU.X[2]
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
			if e.wkSchemeHandlers[self] == nil {
				e.wkSchemeHandlers[self] = map[string]uint64{}
			}
			e.wkSchemeHandlers[self][scheme] = handler
			rt.Log("[web] WKWebViewConfiguration setURLSchemeHandler(%s://)", scheme)
		}
	})
	rt.AddMethod("WKWebViewConfiguration", "setApplicationNameForUserAgent:", func(rt *objc.Runtime, self uint64, sel string) {
		if e.wkAppNameForUA == nil {
			e.wkAppNameForUA = make(map[uint64]string)
		}
		e.wkAppNameForUA[self] = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("WKWebViewConfiguration", "applicationNameForUserAgent", func(rt *objc.Runtime, self uint64, sel string) {
		if e.wkAppNameForUA != nil && e.wkAppNameForUA[self] != "" {
			rt.CPU.X[0] = rt.MakeNSString(e.wkAppNameForUA[self])
			return
		}
		rt.CPU.X[0] = 0
	})
	for _, s := range []string{
		"setAllowsInlineMediaPlayback:", "setMediaTypesRequiringUserActionForPlayback:",
		"setPreferences:", "setAllowsPictureInPictureMediaPlayback:",
		"setDefaultWebpagePreferences:",
		"setSuppressesIncrementalRendering:", "setLimitsNavigationsToAppBoundDomains:",
		"setDataDetectorTypes:",
	} {
		rt.AddMethod("WKWebViewConfiguration", s, func(rt *objc.Runtime, self uint64, sel string) {})
	}
	rt.AddMethod("WKUserContentController", "addUserScript:", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.HostObjs[rt.CPU.X[2]]; ho != nil {
			if sd, ok := ho.Data.(*wkUserScriptData); ok && sd.Source != "" {
				d := getUCCData(self)
				d.Scripts = append(d.Scripts, sd)
			}
		}
	})
	rt.AddMethod("WKUserContentController", "addScriptMessageHandler:name:", func(rt *objc.Runtime, self uint64, sel string) {
		handler := rt.CPU.X[2]
		name := rt.GoString(rt.CPU.X[3])
		if name != "" && handler != 0 {
			getUCCData(self).Handlers[name] = handler
			rt.Log("[web] WKUserContentController addScriptMessageHandler(%s)", name)
		}
	})
	rt.AddMethod("WKUserContentController", "addScriptMessageHandler:contentWorld:name:", func(rt *objc.Runtime, self uint64, sel string) {
		handler := rt.CPU.X[2]
		name := rt.GoString(rt.CPU.X[4])
		if name != "" && handler != 0 {
			getUCCData(self).Handlers[name] = handler
			rt.Log("[web] WKUserContentController addScriptMessageHandler(%s, world)", name)
		}
	})
	rt.AddMethod("WKUserContentController", "removeScriptMessageHandlerForName:", func(rt *objc.Runtime, self uint64, sel string) {
		name := rt.GoString(rt.CPU.X[2])
		delete(getUCCData(self).Handlers, name)
	})
	rt.AddMethod("WKUserScript", "initWithSource:injectionTime:forMainFrameOnly:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &wkUserScriptData{
			Source:        rt.GoString(rt.CPU.X[2]),
			InjectionTime: int64(rt.CPU.X[3]),
			MainFrameOnly: rt.CPU.X[4] != 0,
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("WKUserScript", "initWithSource:injectionTime:forMainFrameOnly:inContentWorld:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &wkUserScriptData{
			Source:        rt.GoString(rt.CPU.X[2]),
			InjectionTime: int64(rt.CPU.X[3]),
			MainFrameOnly: rt.CPU.X[4] != 0,
		}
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
		del := rt.CPU.X[2]
		ho := rt.EnsureHostObj(self)
		ho.Props["navigationDelegate"] = del
		if del != 0 && ho.Props["pendingNav"] != 0 {
			nav := ho.Props["pendingNav"]
			ho.Props["pendingNav"] = 0
			e.fireWebViewDidFinish(self, nav)
		}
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
	rt.AddMethod("WKWebView", "setInspectable:", func(rt *objc.Runtime, self uint64, sel string) {})
	bumpWebRevision := func(viewPtr uint64, vn *UIViewNode) {
		vn.WebRevision++
		e.cancelPendingWebEvalsForView(viewPtr)
	}
	rt.AddMethod("WKWebView", "loadRequest:", func(rt *objc.Runtime, self uint64, sel string) {
		req := rt.CPU.X[2]
		u := e.urlString(rt.CallObjC(req, "URL"))
		vn := e.getView(self)
		bumpWebRevision(self, vn)
		vn.WebURL = u
		vn.WebHTML = ""
		if isFileURL(u) {
			vn.WebHTML = e.webFileHTML(u)
		} else if idx := strings.Index(u, "://"); idx > 0 {
			scheme := strings.ToLower(u[:idx])
			cfg := rt.EnsureHostObj(self).Props["configuration"]
			if m := e.wkSchemeHandlers[cfg]; m != nil {
				if handler := m[scheme]; handler != 0 {
					td := &schemeTaskData{req: req, status: 200, headers: map[string]string{}}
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
		bumpWebRevision(self, vn)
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
		bumpWebRevision(self, vn)
		vn.WebURL = u
		vn.WebHTML = e.webFileHTML(u)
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
		trimmedExpr := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(jsStr), ";"))
		if trimmedExpr == "navigator.userAgent" || trimmedExpr == "window.navigator.userAgent" {
			ua := e.effectiveWebViewUserAgent(self)
			if cb != 0 {
				rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
					Fn: func() {
						rt.InvokeBlock(cb, rt.MakeNSString(ua), 0)
					},
				})
			}
			return
		}
		vn := e.getView(self)
		hasDoc := vn.WebHTML != "" || vn.WebURL != "" || (self == e.ActiveWebView && (e.ActiveWebHTML != "" || e.ActiveWebURL != ""))
		if jsStr != "" && hasDoc && e.OnEvaluateJS != nil {
			if vn.WebRevision == 0 {
				vn.WebRevision = 1
			}
			var reqID uint64
			if cb != 0 {
				e.webEvalMu.Lock()
				if e.pendingWebEvals == nil {
					e.pendingWebEvals = make(map[uint64]pendingWebEval)
				}
				// Bound pending map against leaked/unmounted iframes
				if len(e.pendingWebEvals) >= 256 {
					var oldestID uint64
					for id := range e.pendingWebEvals {
						if oldestID == 0 || id < oldestID {
							oldestID = id
						}
					}
					if oldestID != 0 {
						oldCB := e.pendingWebEvals[oldestID].cb
						delete(e.pendingWebEvals, oldestID)
						if oldCB != 0 {
							errObj := e.MakeNSError("WKErrorDomain", 5, "JavaScript evaluation queue overflow")
							rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
								Fn: func() { rt.InvokeBlock(oldCB, 0, errObj) },
							})
						}
					}
				}
				e.nextWebEvalID++
				reqID = e.nextWebEvalID
				e.pendingWebEvals[reqID] = pendingWebEval{cb: cb, viewID: self, revision: vn.WebRevision}
				e.webEvalMu.Unlock()
			}
			e.OnEvaluateJS(jsStr, self, vn.WebRevision, reqID)
			return
		}
		if jsStr != "" && hasDoc && e.OnEvalJS != nil {
			e.OnEvalJS(jsStr)
		}
		if cb != 0 {
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{
				Fn: func() { rt.InvokeBlock(cb, 0, 0) },
			})
		}
	})
	rt.AddMethod("WKWebView", "setCustomUserAgent:", func(rt *objc.Runtime, self uint64, sel string) {
		if e.wkCustomUserAgent == nil {
			e.wkCustomUserAgent = make(map[uint64]string)
		}
		e.wkCustomUserAgent[self] = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("WKWebView", "customUserAgent", func(rt *objc.Runtime, self uint64, sel string) {
		if e.wkCustomUserAgent != nil && e.wkCustomUserAgent[self] != "" {
			rt.CPU.X[0] = rt.MakeNSString(e.wkCustomUserAgent[self])
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("WKWebView", "title", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(e.AppName)
	})
	rt.AddMethod("WKWebView", "isLoading", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("WKWebView", "estimatedProgress", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.SetD(0, 1.0) })
	rt.AddMethod("WKWebView", "canGoBack", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("WKWebView", "canGoForward", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	rt.AddMethod("WKWebView", "reload", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("WKNavigation", e.getView(self).WebURL)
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

func (e *Env) webFileHTML(rawURL string) string {
	if p, err := localFileURLPath(rawURL); err == nil {
		if data, ok := e.VFS.ReadFile(p); ok {
			return string(data)
		}
	}
	return ""
}

func (e *Env) fireWebViewDidFinish(webView, nav uint64) {
	ho := e.RT.EnsureHostObj(webView)
	del := ho.Props["navigationDelegate"]
	if del == 0 {
		ho.Props["pendingNav"] = nav
		return
	}
	cls := e.RT.GetObjectClass(del)
	if cls == nil {
		return
	}
	e.RT.MainQueue = append(e.RT.MainQueue, objc.DispatchTask{
		Fn: func() {
			if e.RT.LookupMethod(cls, "webView:didStartProvisionalNavigation:") != nil {
				e.RT.CallObjC(del, "webView:didStartProvisionalNavigation:", webView, nav)
			}
			if e.RT.LookupMethod(cls, "webView:didCommitNavigation:") != nil {
				e.RT.CallObjC(del, "webView:didCommitNavigation:", webView, nav)
			}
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

func (e *Env) activeWebUCC() (uint64, *wkUserContentData) {
	if e.ActiveWebView == 0 || e.RT == nil {
		return 0, nil
	}
	cfg := e.RT.EnsureHostObj(e.ActiveWebView).Props["configuration"]
	if cfg == 0 {
		return 0, nil
	}
	ucc := e.RT.EnsureHostObj(cfg).Props["ucc"]
	if ucc == 0 {
		return 0, nil
	}
	return ucc, e.wkUserContent[ucc]
}

// ExportActiveWebView returns full interactive WebView metadata when the active WKWebView
// uses user scripts, script message handlers, or custom URL schemes (e.g. Tauri/Wry/Capacitor).
func (e *Env) ExportActiveWebView() *UIWebViewSnap {
	if e.ActiveWebView == 0 || e.RT == nil || e.PresentedVC != 0 {
		return nil
	}
	vn := e.getView(e.ActiveWebView)
	html := vn.WebHTML
	if html == "" {
		html = e.ActiveWebHTML
	}
	rawURL := vn.WebURL
	if rawURL == "" {
		rawURL = e.ActiveWebURL
	}
	if html == "" && rawURL == "" {
		return nil
	}
	_, ucc := e.activeWebUCC()
	cfg := e.RT.EnsureHostObj(e.ActiveWebView).Props["configuration"]
	schemesMap := e.wkSchemeHandlers[cfg]

	hasScripts := ucc != nil && len(ucc.Scripts) > 0
	hasHandlers := ucc != nil && len(ucc.Handlers) > 0
	hasSchemes := len(schemesMap) > 0
	if !hasScripts && !hasHandlers && !hasSchemes {
		return nil
	}
	if vn.WebRevision == 0 {
		vn.WebRevision = 1
	}
	snap := &UIWebViewSnap{
		ViewID:      e.ActiveWebView,
		WebRevision: vn.WebRevision,
		URL:         rawURL,
		HTML:        html,
		UserAgent:   e.effectiveWebViewUserAgent(e.ActiveWebView),
	}
	if ucc != nil {
		for _, sc := range ucc.Scripts {
			snap.UserScripts = append(snap.UserScripts, UIWebUserScript{
				Source:        sc.Source,
				InjectionTime: sc.InjectionTime,
			})
		}
		for name := range ucc.Handlers {
			snap.MessageHandlers = append(snap.MessageHandlers, name)
		}
		sort.Strings(snap.MessageHandlers)
	}
	for sc := range schemesMap {
		snap.CustomSchemes = append(snap.CustomSchemes, sc)
	}
	sort.Strings(snap.CustomSchemes)
	return snap
}

func (e *Env) goValToNSObj(v any) uint64 {
	rt := e.RT
	switch x := v.(type) {
	case nil:
		return 0
	case string:
		return rt.MakeNSString(x)
	case bool:
		if x {
			return rt.AllocHostObj("NSNumber", float64(1))
		}
		return rt.AllocHostObj("NSNumber", float64(0))
	case float64:
		return rt.AllocHostObj("NSNumber", x)
	case []any:
		arr := make([]uint64, 0, len(x))
		for _, it := range x {
			arr = append(arr, e.goValToNSObj(it))
		}
		return e.MakeNSArray(arr)
	case map[string]any:
		m := make(map[string]uint64, len(x))
		for k, it := range x {
			m[k] = e.goValToNSObj(it)
		}
		return e.MakeNSDictionary(m)
	default:
		return rt.MakeNSString(fmt.Sprint(x))
	}
}

func (e *Env) cancelPendingWebEvalsForView(viewID uint64) {
	if e == nil || e.RT == nil {
		return
	}
	var stale []uint64
	e.webEvalMu.Lock()
	for id, ent := range e.pendingWebEvals {
		if ent.viewID == viewID {
			stale = append(stale, ent.cb)
			delete(e.pendingWebEvals, id)
		}
	}
	e.webEvalMu.Unlock()
	for _, cb := range stale {
		if cb != 0 {
			c := cb
			errObj := e.MakeNSError("WKErrorDomain", 3, "JavaScript evaluation cancelled by navigation")
			e.RT.MainQueue = append(e.RT.MainQueue, objc.DispatchTask{
				Fn: func() { e.RT.InvokeBlock(c, 0, errObj) },
			})
		}
	}
}

// CompleteWebEvaluation delivers the serialized JS result or error for a pending WKWebView evaluateJavaScript call.
func (e *Env) CompleteWebEvaluation(viewID, revision, reqID uint64, jsonVal, errMsg string) bool {
	if e == nil || e.RT == nil || reqID == 0 {
		return false
	}
	e.webEvalMu.Lock()
	ent, ok := e.pendingWebEvals[reqID]
	if !ok || (viewID != 0 && ent.viewID != 0 && ent.viewID != viewID) || (revision != 0 && ent.revision != 0 && ent.revision != revision) {
		e.webEvalMu.Unlock()
		return false
	}
	delete(e.pendingWebEvals, reqID)
	e.webEvalMu.Unlock()
	if ent.cb == 0 {
		return false
	}
	if errMsg != "" {
		nsErr := e.MakeNSError("WKErrorDomain", 4, errMsg)
		e.RT.InvokeBlock(ent.cb, 0, nsErr)
		e.RT.DrainQueues(64)
		return true
	}
	var nsVal uint64
	trimmed := strings.TrimSpace(jsonVal)
	if trimmed != "" && trimmed != "null" && trimmed != "undefined" {
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil && parsed != nil {
			nsVal = e.goValToNSObj(parsed)
		} else {
			nsVal = e.RT.MakeNSString(jsonVal)
		}
	}
	e.RT.InvokeBlock(ent.cb, nsVal, 0)
	e.RT.DrainQueues(64)
	return true
}

// WebInterceptRequest dispatches a custom-scheme fetch from the browser iframe to WKURLSchemeHandler.
// Serialization is owned by the session lock (s.mu), avoiding nested webIpcMu AB-BA lock inversion across OnAwaitIPC.
func (e *Env) WebInterceptRequest(rawURL, method string, headers map[string]string, body []byte) (int, string, map[string]string, []byte, bool) {
	if e.ActiveWebView == 0 || e.RT == nil {
		return 0, "", nil, nil, false
	}
	idx := strings.Index(rawURL, "://")
	if idx <= 0 {
		return 0, "", nil, nil, false
	}
	scheme := strings.ToLower(rawURL[:idx])
	cfg := e.RT.EnsureHostObj(e.ActiveWebView).Props["configuration"]
	m := e.wkSchemeHandlers[cfg]
	if m == nil {
		return 0, "", nil, nil, false
	}
	handler := m[scheme]
	if handler == 0 {
		return 0, "", nil, nil, false
	}
	if method == "" {
		method = "GET"
	}
	hdrCopy := map[string]string{}
	hasOrigin := false
	for k, v := range headers {
		hdrCopy[k] = v
		if strings.EqualFold(k, "origin") {
			hasOrigin = true
		}
	}
	if !hasOrigin && e.ActiveWebURL != "" {
		if pu, err := url.Parse(e.ActiveWebURL); err == nil && pu.Scheme != "" && pu.Host != "" {
			hdrCopy["Origin"] = pu.Scheme + "://" + pu.Host
		}
	}
	urlObj := e.RT.AllocHostObj("NSURL", rawURL)
	var bodyObj uint64
	if len(body) > 0 {
		bodyObj = e.MakeNSData(body)
	}
	req := e.RT.AllocHostObj("NSMutableURLRequest", &urlReqData{
		URL:     urlObj,
		Method:  strings.ToUpper(method),
		Headers: hdrCopy,
		Body:    bodyObj,
	})
	td := &schemeTaskData{req: req, status: 200, headers: map[string]string{}}
	task := e.RT.AllocHostObj("WKURLSchemeTask", td)
	e.runInRunLoopCycle(func() {
		e.RT.CallObjC(handler, "webView:startURLSchemeTask:", e.ActiveWebView, task)
	})
	// Tauri's iOS IPC handler answers asynchronously. ACL/argument rejections
	// come back inside the fast pump window, while async command results only
	// land once the guest runtime polls the command future (often past 120
	// iterations). Keep pumping until didFinish/didFailWithError (or a short
	// grace window once response bytes have arrived) up to a bounded deadline.
	deadline := time.Now().Add(30 * time.Second)
	var bodyGrace time.Time
	var lastUIUpdate time.Time
	for i := 0; !td.done && !e.Stopped.Load() && time.Now().Before(deadline); i++ {
		now := time.Now()
		worked := e.fireDueTimers(now)
		if e.PumpThreads != nil && e.PumpThreads(2) {
			worked = true
		}
		if e.RT.DrainQueues(200) > 0 {
			worked = true
		}
		if worked && e.OnUIUpdate != nil && (lastUIUpdate.IsZero() || now.Sub(lastUIUpdate) >= 16*time.Millisecond) {
			lastUIUpdate = now
			e.OnUIUpdate()
		}
		if td.done {
			break
		}
		if len(td.body) > 0 {
			if bodyGrace.IsZero() {
				bodyGrace = time.Now().Add(100 * time.Millisecond)
			} else if time.Now().After(bodyGrace) {
				break
			}
		}
		if e.ActiveAlert != 0 {
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
			alertDeadline := time.Now().Add(5 * time.Minute)
			for !td.done && !e.Stopped.Load() && e.ActiveAlert != 0 && time.Now().Before(alertDeadline) {
				if e.OnAwaitAlert != nil {
					e.OnAwaitAlert()
				} else {
					time.Sleep(25 * time.Millisecond)
				}
				if e.Stopped.Load() {
					break
				}
				e.TickTimers()
				e.RT.DrainQueues(200)
				if e.PumpThreads != nil {
					e.PumpThreads(2)
				}
				e.RT.DrainQueues(200)
			}
			// Interactive user confirmation dwell time must not consume the post-approval IPC deadline.
			deadline = time.Now().Add(30 * time.Second)
			if td.done || e.Stopped.Load() {
				break
			}
		}
		if !td.done && !e.Stopped.Load() && i >= 2 {
			if e.OnAwaitIPC != nil {
				e.OnAwaitIPC()
			} else {
				time.Sleep(3 * time.Millisecond)
			}
			if e.Stopped.Load() {
				break
			}
		}
	}
	if td.failErr != "" && len(td.body) == 0 && td.mime == "" {
		td.status = 500
		td.mime = "application/json"
		if td.headers == nil {
			td.headers = map[string]string{}
		}
		td.headers["Content-Type"] = "application/json"
		td.body, _ = json.Marshal(td.failErr)
	} else if !td.done && len(td.body) == 0 && td.mime == "" {
		td.status = 504
		td.mime = "application/json"
		if td.headers == nil {
			td.headers = map[string]string{}
		}
		td.headers["Content-Type"] = "application/json"
		td.body, _ = json.Marshal("iOS WebView request timed out")
		e.RT.Log("[web] WKURLSchemeHandler TIMEOUT (%s %s)", method, rawURL)
	}
	if td.status == 0 {
		td.status = 200
	}
	if td.status >= 400 {
		e.RT.Log("[web] WKURLSchemeHandler(%s %s) -> status=%d mime=%q body=%dB (%q)", method, rawURL, td.status, td.mime, len(td.body), string(td.body))
	} else {
		e.RT.Log("[web] WKURLSchemeHandler(%s %s) -> status=%d mime=%q body=%dB", method, rawURL, td.status, td.mime, len(td.body))
	}
	return td.status, td.mime, td.headers, td.body, true
}

// WebCallScriptMessageHandler forwards window.webkit.messageHandlers.<name>.postMessage(body)
// from the browser iframe to the registered guest WKScriptMessageHandler.
func (e *Env) WebCallScriptMessageHandler(name string, rawArgsJSON string) (string, error) {
	if e.ActiveWebView == 0 || e.RT == nil {
		return "", fmt.Errorf("no active WKWebView")
	}
	uccPtr, ucc := e.activeWebUCC()
	if ucc == nil {
		return "", fmt.Errorf("no WKUserContentController")
	}
	handler := ucc.Handlers[name]
	if handler == 0 {
		return "", fmt.Errorf("no WKScriptMessageHandler for %q", name)
	}
	var rawArgs []json.RawMessage
	_ = json.Unmarshal([]byte(rawArgsJSON), &rawArgs)
	var bodyObj uint64
	if len(rawArgs) > 0 {
		var val any
		if err := json.Unmarshal(rawArgs[0], &val); err == nil {
			bodyObj = e.goValToNSObj(val)
		} else {
			bodyObj = e.RT.MakeNSString(string(rawArgs[0]))
		}
	}
	curURL := e.ActiveWebURL
	if curURL == "" {
		curURL = "tauri://localhost/"
	}
	proto, host := "tauri", "localhost"
	var port int64
	if pu, err := url.Parse(curURL); err == nil {
		if pu.Scheme != "" {
			proto = pu.Scheme
		}
		if pu.Hostname() != "" {
			host = pu.Hostname()
		}
		if ps := pu.Port(); ps != "" {
			if p, err := strconv.ParseInt(ps, 10, 64); err == nil {
				port = p
			}
		}
	}
	urlObj := e.RT.AllocHostObj("NSURL", curURL)
	reqObj := e.RT.AllocHostObj("NSURLRequest", &urlReqData{URL: urlObj, Method: "GET", Headers: map[string]string{}})
	secOrigin := e.RT.AllocHostObj("WKSecurityOrigin", &wkSecurityOriginData{Protocol: proto, Host: host, Port: port})
	frameInfo := e.RT.AllocHostObj("WKFrameInfo", &wkFrameInfoData{MainFrame: true, Request: reqObj, SecurityOrigin: secOrigin})
	msgObj := e.RT.AllocHostObj("WKScriptMessage", &wkScriptMessageData{
		Name:      name,
		Body:      bodyObj,
		WebView:   e.ActiveWebView,
		FrameInfo: frameInfo,
	})
	e.RT.CallObjC(handler, "userContentController:didReceiveScriptMessage:", uccPtr, msgObj)
	for i := 0; i < 8; i++ {
		e.RT.DrainQueues(200)
		if e.PumpThreads != nil {
			e.PumpThreads(4)
		}
	}
	return "", nil
}
