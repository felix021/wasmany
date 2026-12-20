package frameworks

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"regexp"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type urlReqData struct {
	URL             uint64
	Method          string
	Headers         map[string]string
	Body            uint64
	Timeout         float64
	CachePolicy     uint64
	SkipCookies     bool
	MainDocumentURL uint64
}

func (r *urlReqData) clone() *urlReqData {
	copy := *r
	copy.Headers = maps.Clone(r.Headers)
	return &copy
}

type urlRespData struct {
	URL        uint64
	StatusCode int64
	Headers    map[string]string
	MIMEType   string
	Expected   int64
}

type urlSessionData struct {
	Config   urlCookieConfig
	Delegate uint64
	Queue    uint64
}

type urlTaskData struct {
	Session       *urlSessionData
	SessionPtr    uint64
	Request       uint64
	Response      uint64
	Error         uint64
	IsDownload    bool
	Completion    uint64
	State         int64 // 0=running, 1=suspended, 2=canceling, 3=completed
	TaskID        uint64
	BytesReceived int64
	BytesExpected int64
}

type xmlParserData struct {
	Bytes    []byte
	Delegate uint64
	Aborted  bool
}

func (e *Env) registerNetworkAndXML() {
	rt := e.RT

	rt.RegisterHostClass("NSURLRequest", "NSObject")
	rt.RegisterHostClass("NSMutableURLRequest", "NSURLRequest")
	rt.RegisterHostClass("NSURLResponse", "NSObject")
	rt.RegisterHostClass("NSHTTPURLResponse", "NSURLResponse")
	rt.RegisterHostClass("NSURLSessionConfiguration", "NSObject")
	rt.RegisterHostClass("NSURLSession", "NSObject")
	rt.RegisterHostClass("NSURLSessionTask", "NSObject")
	rt.RegisterHostClass("NSURLSessionDataTask", "NSURLSessionTask")
	rt.RegisterHostClass("NSURLSessionDownloadTask", "NSURLSessionTask")
	rt.RegisterHostClass("NSURLSessionUploadTask", "NSURLSessionDataTask")
	rt.RegisterHostClass("NSURLCache", "NSObject")
	rt.RegisterHostClass("NSURLConnection", "NSObject")
	rt.RegisterHostClass("NSURLCredential", "NSObject")
	rt.RegisterHostClass("NSURLSessionTaskMetrics", "NSObject")
	rt.RegisterHostClass("NSURLSessionTaskTransactionMetrics", "NSObject")
	rt.RegisterHostClass("NSXMLParser", "NSObject")

	sharedCookieStorage := e.registerHTTPCookies()

	// NSURLRequest / NSMutableURLRequest
	getReq := func(self uint64) *urlReqData {
		ho := rt.EnsureHostObj(self)
		if r, ok := ho.Data.(*urlReqData); ok {
			return r
		}
		r := &urlReqData{Method: "GET", Headers: make(map[string]string), Timeout: 30}
		ho.Data = r
		return r
	}
	reqWithURL := func(rt *objc.Runtime, self uint64, sel string) {
		cls := "NSURLRequest"
		if self == rt.Classes["NSMutableURLRequest"].Addr {
			cls = "NSMutableURLRequest"
		}
		r := &urlReqData{URL: rt.CPU.X[2], Method: "GET", Headers: make(map[string]string), Timeout: 30}
		if sel == "requestWithURL:cachePolicy:timeoutInterval:" {
			r.CachePolicy = rt.CPU.X[3]
			r.Timeout = rt.CPU.GetD(0)
		}
		rt.CPU.X[0] = rt.AllocHostObj(cls, r)
	}
	rt.AddClassMethod("NSURLRequest", "requestWithURL:", reqWithURL)
	rt.AddClassMethod("NSURLRequest", "requestWithURL:cachePolicy:timeoutInterval:", reqWithURL)
	rt.AddMethod("NSURLRequest", "initWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		r := getReq(self)
		r.URL = rt.CPU.X[2]
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSURLRequest", "initWithURL:cachePolicy:timeoutInterval:", func(rt *objc.Runtime, self uint64, sel string) {
		r := getReq(self)
		r.URL = rt.CPU.X[2]
		r.CachePolicy = rt.CPU.X[3]
		r.Timeout = rt.CPU.GetD(0)
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSURLRequest", "URL", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getReq(self).URL
	})
	rt.AddMethod("NSURLRequest", "cachePolicy", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getReq(self).CachePolicy
	})
	rt.AddMethod("NSURLRequest", "timeoutInterval", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, getReq(self).Timeout)
	})
	rt.AddMethod("NSURLRequest", "HTTPMethod", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(getReq(self).Method)
	})
	rt.AddMethod("NSURLRequest", "HTTPShouldHandleCookies", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(!getReq(self).SkipCookies)
	})
	rt.AddMethod("NSMutableURLRequest", "setHTTPShouldHandleCookies:", func(rt *objc.Runtime, self uint64, _ string) {
		getReq(self).SkipCookies = rt.CPU.X[2] == 0
	})
	rt.AddMethod("NSURLRequest", "mainDocumentURL", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = getReq(self).MainDocumentURL
	})
	rt.AddMethod("NSMutableURLRequest", "setMainDocumentURL:", func(rt *objc.Runtime, self uint64, _ string) {
		getReq(self).MainDocumentURL = rt.CPU.X[2]
	})
	rt.AddMethod("NSURLRequest", "HTTPBody", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getReq(self).Body
	})
	rt.AddMethod("NSURLRequest", "allHTTPHeaderFields", func(rt *objc.Runtime, self uint64, sel string) {
		m := make(map[string]uint64)
		for k, v := range getReq(self).Headers {
			m[k] = rt.MakeNSString(v)
		}
		rt.CPU.X[0] = e.MakeNSDictionary(m)
	})
	rt.AddMethod("NSURLRequest", "valueForHTTPHeaderField:", func(rt *objc.Runtime, self uint64, sel string) {
		k := rt.GoString(rt.CPU.X[2])
		hdrs := getReq(self).Headers
		if v, ok := hdrs[k]; ok {
			rt.CPU.X[0] = rt.MakeNSString(v)
			return
		}
		for hk, hv := range hdrs {
			if strings.EqualFold(hk, k) {
				rt.CPU.X[0] = rt.MakeNSString(hv)
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSURLRequest", "mutableCopy", func(rt *objc.Runtime, self uint64, sel string) {
		request := getReq(self).clone()
		if request.Headers == nil {
			request.Headers = make(map[string]string)
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSMutableURLRequest", request)
	})
	rt.AddMethod("NSMutableURLRequest", "setURL:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).URL = rt.CPU.X[2]
	})
	rt.AddMethod("NSMutableURLRequest", "setHTTPMethod:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).Method = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSMutableURLRequest", "setHTTPBody:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).Body = rt.CPU.X[2]
	})
	rt.AddMethod("NSMutableURLRequest", "setValue:forHTTPHeaderField:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).Headers[rt.GoString(rt.CPU.X[3])] = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSMutableURLRequest", "addValue:forHTTPHeaderField:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).Headers[rt.GoString(rt.CPU.X[3])] = rt.GoString(rt.CPU.X[2])
	})
	rt.AddMethod("NSMutableURLRequest", "setAllHTTPHeaderFields:", func(rt *objc.Runtime, self uint64, sel string) {
		d := rt.CPU.X[2]
		if ho := rt.GetHostObj(d); ho != nil {
			if dd, ok := ho.Data.(*nsDictData); ok {
				r := getReq(self)
				for _, k := range dd.Keys {
					r.Headers[k] = rt.GoString(dd.Vals[k])
				}
			}
		}
	})
	rt.AddMethod("NSMutableURLRequest", "setTimeoutInterval:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).Timeout = rt.CPU.GetD(0)
	})
	rt.AddMethod("NSMutableURLRequest", "setCachePolicy:", func(rt *objc.Runtime, self uint64, sel string) {
		getReq(self).CachePolicy = rt.CPU.X[2]
	})
	rt.AddMethod("NSURLRequest", "HTTPBodyStream", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
	})

	// NSURLResponse / NSHTTPURLResponse
	getResp := func(self uint64) *urlRespData {
		ho := rt.EnsureHostObj(self)
		if r, ok := ho.Data.(*urlRespData); ok {
			return r
		}
		r := &urlRespData{StatusCode: 200, Headers: make(map[string]string)}
		ho.Data = r
		return r
	}
	rt.AddMethod("NSURLResponse", "initWithURL:MIMEType:expectedContentLength:textEncodingName:", func(rt *objc.Runtime, self uint64, sel string) {
		r := getResp(self)
		r.URL = rt.CPU.X[2]
		r.MIMEType = rt.GoString(rt.CPU.X[3])
		r.Expected = int64(rt.CPU.X[4])
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSHTTPURLResponse", "initWithURL:statusCode:HTTPVersion:headerFields:", func(rt *objc.Runtime, self uint64, sel string) {
		r := getResp(self)
		r.URL = rt.CPU.X[2]
		r.StatusCode = int64(rt.CPU.X[3])
		if hdrsPtr := rt.CPU.X[5]; hdrsPtr != 0 {
			if ho := rt.HostObjs[hdrsPtr]; ho != nil {
				switch m := ho.Data.(type) {
				case *nsDictData:
					for k, v := range m.Vals {
						r.Headers[k] = rt.GoString(v)
					}
				case map[string]uint64:
					for k, v := range m {
						r.Headers[k] = rt.GoString(v)
					}
				}
			}
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSURLResponse", "URL", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = getResp(self).URL
	})
	rt.AddMethod("NSURLResponse", "MIMEType", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.MakeNSString(getResp(self).MIMEType)
	})
	rt.AddMethod("NSURLResponse", "expectedContentLength", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(getResp(self).Expected)
	})
	rt.AddMethod("NSHTTPURLResponse", "statusCode", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(getResp(self).StatusCode)
	})
	rt.AddMethod("NSHTTPURLResponse", "allHeaderFields", func(rt *objc.Runtime, self uint64, sel string) {
		m := make(map[string]uint64)
		for k, v := range getResp(self).Headers {
			m[k] = rt.MakeNSString(v)
		}
		rt.CPU.X[0] = e.MakeNSDictionary(m)
	})
	rt.AddMethod("NSHTTPURLResponse", "valueForHTTPHeaderField:", func(rt *objc.Runtime, self uint64, sel string) {
		k := rt.GoString(rt.CPU.X[2])
		hdrs := getResp(self).Headers
		if v, ok := hdrs[k]; ok {
			rt.CPU.X[0] = rt.MakeNSString(v)
			return
		}
		for hk, hv := range hdrs {
			if strings.EqualFold(hk, k) {
				rt.CPU.X[0] = rt.MakeNSString(hv)
				return
			}
		}
		rt.CPU.X[0] = 0
	})

	// NSURLSessionConfiguration
	defaultCookieConfig := urlCookieConfig{storage: sharedCookieStorage}
	getCookieConfig := e.registerURLCookieConfig(defaultCookieConfig)
	for _, s := range []string{
		"setTimeoutIntervalForRequest:", "setTimeoutIntervalForResource:",
		"setHTTPAdditionalHeaders:", "setURLCache:", "setRequestCachePolicy:",
		"setAllowsCellularAccess:", "setHTTPMaximumConnectionsPerHost:",
	} {
		rt.AddMethod("NSURLSessionConfiguration", s, func(rt *objc.Runtime, self uint64, sel string) {})
	}

	// NSURLSession
	var taskSeq uint64 = 1
	sharedSession := rt.AllocHostObj("NSURLSession", &urlSessionData{Config: defaultCookieConfig})
	rt.AddClassMethod("NSURLSession", "sharedSession", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = sharedSession
	})
	rt.AddClassMethod("NSURLSession", "sessionWithConfiguration:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSURLSession", &urlSessionData{Config: *getCookieConfig(rt.CPU.X[2])})
	})
	rt.AddClassMethod("NSURLSession", "sessionWithConfiguration:delegate:delegateQueue:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.AllocHostObj("NSURLSession", &urlSessionData{
			Config:   *getCookieConfig(rt.CPU.X[2]),
			Delegate: rt.CPU.X[3],
			Queue:    rt.CPU.X[4],
		})
	})

	rt.AddMethod("NSURLSession", "configuration", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		if obj := rt.GetHostObj(self); obj != nil {
			if session, ok := obj.Data.(*urlSessionData); ok {
				config := session.Config
				rt.CPU.X[0] = rt.AllocHostObj("NSURLSessionConfiguration", &config)
			}
		}
	})

	makeTask := func(sessionPtr uint64, reqPtr uint64, isDownload bool, compBlock uint64) uint64 {
		var sd *urlSessionData
		if ho := rt.GetHostObj(sessionPtr); ho != nil {
			sd, _ = ho.Data.(*urlSessionData)
		}
		if sd == nil {
			sd = &urlSessionData{Config: defaultCookieConfig}
		}
		cls := "NSURLSessionDataTask"
		if isDownload {
			cls = "NSURLSessionDownloadTask"
		}
		taskSeq++
		td := &urlTaskData{
			Session:    sd,
			SessionPtr: sessionPtr,
			Request:    reqPtr,
			IsDownload: isDownload,
			Completion: rt.CopyBlock(compBlock),
			State:      1, // suspended
			TaskID:     taskSeq,
		}
		return rt.AllocHostObj(cls, td)
	}

	rt.AddMethod("NSURLSession", "dataTaskWithRequest:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeTask(self, rt.CPU.X[2], false, 0)
	})
	rt.AddMethod("NSURLSession", "dataTaskWithRequest:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeTask(self, rt.CPU.X[2], false, rt.CPU.X[3])
	})
	rt.AddMethod("NSURLSession", "dataTaskWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		req := rt.AllocHostObj("NSURLRequest", &urlReqData{URL: rt.CPU.X[2], Method: "GET", Headers: map[string]string{}})
		rt.CPU.X[0] = makeTask(self, req, false, 0)
	})
	rt.AddMethod("NSURLSession", "dataTaskWithURL:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		req := rt.AllocHostObj("NSURLRequest", &urlReqData{URL: rt.CPU.X[2], Method: "GET", Headers: map[string]string{}})
		rt.CPU.X[0] = makeTask(self, req, false, rt.CPU.X[3])
	})
	rt.AddMethod("NSURLSession", "downloadTaskWithRequest:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeTask(self, rt.CPU.X[2], true, 0)
	})
	rt.AddMethod("NSURLSession", "downloadTaskWithRequest:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeTask(self, rt.CPU.X[2], true, rt.CPU.X[3])
	})
	rt.AddMethod("NSURLSession", "downloadTaskWithURL:", func(rt *objc.Runtime, self uint64, sel string) {
		req := rt.AllocHostObj("NSURLRequest", &urlReqData{URL: rt.CPU.X[2], Method: "GET", Headers: map[string]string{}})
		rt.CPU.X[0] = makeTask(self, req, true, 0)
	})
	rt.AddMethod("NSURLSession", "downloadTaskWithURL:completionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		req := rt.AllocHostObj("NSURLRequest", &urlReqData{URL: rt.CPU.X[2], Method: "GET", Headers: map[string]string{}})
		rt.CPU.X[0] = makeTask(self, req, true, rt.CPU.X[3])
	})
	rt.AddMethod("NSURLSession", "finishTasksAndInvalidate", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSURLSession", "invalidateAndCancel", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSURLSession", "getTasksWithCompletionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		if cb := rt.CopyBlock(rt.CPU.X[2]); cb != 0 {
			empty := e.MakeNSArray(nil)
			rt.InvokeBlock(cb, empty, empty, empty)
		}
	})
	rt.AddMethod("NSURLSession", "getAllTasksWithCompletionHandler:", func(rt *objc.Runtime, self uint64, sel string) {
		if cb := rt.CopyBlock(rt.CPU.X[2]); cb != 0 {
			rt.InvokeBlock(cb, e.MakeNSArray(nil))
		}
	})
	rt.AddMethod("NSURLSessionTask", "setTaskDescription:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["taskDescription"] = rt.CPU.X[2]
	})
	rt.AddMethod("NSURLSessionTask", "taskDescription", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.EnsureHostObj(self).Props["taskDescription"]
	})
	rt.AddMethod("NSMutableURLRequest", "setHTTPShouldUsePipelining:", func(rt *objc.Runtime, self uint64, sel string) {})

	// NSURLSessionTask
	getTask := func(self uint64) *urlTaskData {
		if ho := rt.GetHostObj(self); ho != nil {
			if td, ok := ho.Data.(*urlTaskData); ok {
				return td
			}
		}
		return nil
	}
	rt.AddMethod("NSURLSessionTask", "originalRequest", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = td.Request
		}
	})
	rt.AddMethod("NSURLSessionTask", "currentRequest", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = td.Request
		}
	})
	rt.AddMethod("NSURLSessionTask", "response", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = td.Response
		}
	})
	rt.AddMethod("NSURLSessionTask", "error", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = td.Error
		}
	})
	rt.AddMethod("NSURLSessionTask", "state", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = uint64(td.State)
		}
	})
	rt.AddMethod("NSURLSessionTask", "taskIdentifier", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = td.TaskID
		}
	})
	rt.AddMethod("NSURLSessionTask", "countOfBytesReceived", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = uint64(td.BytesReceived)
		}
	})
	rt.AddMethod("NSURLSessionTask", "countOfBytesExpectedToReceive", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			rt.CPU.X[0] = uint64(td.BytesExpected)
		}
	})
	rt.AddMethod("NSURLSessionTask", "cancel", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			td.State = 2
		}
	})
	rt.AddMethod("NSURLSessionTask", "suspend", func(rt *objc.Runtime, self uint64, sel string) {
		if td := getTask(self); td != nil {
			td.State = 1
		}
	})
	rt.AddMethod("NSURLSessionTask", "resume", func(rt *objc.Runtime, self uint64, sel string) {
		td := getTask(self)
		if td == nil {
			return
		}
		td.State = 0
		taskPtr := self
		// Schedule on AsyncQueue so current call finishes cleanly before HTTP callback fires!
		rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{
			Fn: func() {
				e.executeURLTask(taskPtr, td)
			},
		})
	})

	// NSURLCache
	sharedCache := rt.AllocHostObj("NSURLCache", nil)
	rt.AddClassMethod("NSURLCache", "sharedURLCache", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = sharedCache
	})
	rt.AddMethod("NSURLCache", "removeAllCachedResponses", func(rt *objc.Runtime, self uint64, sel string) {})

	// NSXMLParser (streaming XML parser)
	rt.AddMethod("NSXMLParser", "initWithData:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Data = &xmlParserData{Bytes: e.ReadNSData(rt.CPU.X[2])}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSXMLParser", "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.EnsureHostObj(self)
		if xp, ok := ho.Data.(*xmlParserData); ok {
			xp.Delegate = rt.CPU.X[2]
		}
	})
	rt.AddMethod("NSXMLParser", "setShouldResolveExternalEntities:", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("NSXMLParser", "delegate", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if xp, ok := ho.Data.(*xmlParserData); ok {
				rt.CPU.X[0] = xp.Delegate
			}
		}
	})
	rt.AddMethod("NSXMLParser", "abortParsing", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if xp, ok := ho.Data.(*xmlParserData); ok {
				xp.Aborted = true
			}
		}
	})
	rt.AddMethod("NSXMLParser", "parse", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.GetHostObj(self)
		if ho == nil {
			rt.CPU.X[0] = 0
			return
		}
		xp, ok := ho.Data.(*xmlParserData)
		if !ok || xp.Delegate == 0 {
			rt.CPU.X[0] = 0
			return
		}
		del := xp.Delegate
		hasSel := func(s string) bool {
			cls := rt.GetObjectClass(del)
			return cls != nil && rt.LookupMethod(cls, s) != nil
		}
		if hasSel("parserDidStartDocument:") {
			rt.CallObjC(del, "parserDidStartDocument:", self)
		}
		dec := xml.NewDecoder(bytes.NewReader(xp.Bytes))
		dec.Strict = false
		for !xp.Aborted {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				rt.CPU.X[0] = 0
				return
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if hasSel("parser:didStartElement:namespaceURI:qualifiedName:attributes:") {
					attrs := make(map[string]uint64, len(t.Attr))
					for _, a := range t.Attr {
						attrs[a.Name.Local] = rt.MakeNSString(a.Value)
					}
					rt.CallObjC(del, "parser:didStartElement:namespaceURI:qualifiedName:attributes:",
						self,
						rt.MakeNSString(t.Name.Local),
						rt.MakeNSString(t.Name.Space),
						rt.MakeNSString(t.Name.Local),
						e.MakeNSDictionary(attrs),
					)
				}
			case xml.CharData:
				if len(t) > 0 && hasSel("parser:foundCharacters:") {
					rt.CallObjC(del, "parser:foundCharacters:", self, rt.MakeNSString(string(t)))
				}
			case xml.EndElement:
				if hasSel("parser:didEndElement:namespaceURI:qualifiedName:") {
					rt.CallObjC(del, "parser:didEndElement:namespaceURI:qualifiedName:",
						self,
						rt.MakeNSString(t.Name.Local),
						rt.MakeNSString(t.Name.Space),
						rt.MakeNSString(t.Name.Local),
					)
				}
			}
		}
		if hasSel("parserDidEndDocument:") {
			rt.CallObjC(del, "parserDidEndDocument:", self)
		}
		rt.CPU.X[0] = 1
	})

	// NSRegularExpression
	rt.AddClassMethod("NSRegularExpression", "regularExpressionWithPattern:options:error:", func(rt *objc.Runtime, self uint64, sel string) {
		pat := rt.GoString(rt.CPU.X[2])
		opts := rt.CPU.X[3]
		if (opts & 1) != 0 {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSRegularExpression", re)
	})
	rt.AddMethod("NSRegularExpression", "matchesInString:options:range:", func(rt *objc.Runtime, self uint64, sel string) {
		ho := rt.GetHostObj(self)
		if ho == nil {
			rt.CPU.X[0] = e.MakeNSArray(nil)
			return
		}
		re, ok := ho.Data.(*regexp.Regexp)
		if !ok {
			rt.CPU.X[0] = e.MakeNSArray(nil)
			return
		}
		s := rt.GoString(rt.CPU.X[2])
		locs := re.FindAllStringSubmatchIndex(s, -1)
		items := make([]uint64, 0, len(locs))
		for _, m := range locs {
			items = append(items, rt.AllocHostObj("NSTextCheckingResult", m))
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
	rt.AddMethod("NSRegularExpression", "firstMatchInString:options:range:", func(rt *objc.Runtime, self uint64, sel string) {
		arr := rt.CallObjC(self, "matchesInString:options:range:", rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4], rt.CPU.X[5])
		rt.CPU.X[0] = rt.CallObjC(arr, "firstObject")
	})
	rt.AddMethod("NSRegularExpression", "stringByReplacingMatchesInString:options:range:withTemplate:", func(rt *objc.Runtime, self uint64, sel string) {
		s := rt.GoString(rt.CPU.X[2])
		tmpl := rt.GoString(rt.CPU.X[6])
		if ho := rt.GetHostObj(self); ho != nil {
			if re, ok := ho.Data.(*regexp.Regexp); ok {
				rt.CPU.X[0] = rt.MakeNSString(re.ReplaceAllString(s, tmpl))
				return
			}
		}
		rt.CPU.X[0] = rt.MakeNSString(s)
	})
	rt.AddMethod("NSTextCheckingResult", "range", func(rt *objc.Runtime, self uint64, sel string) {
		if ho := rt.GetHostObj(self); ho != nil {
			if m, ok := ho.Data.([]int); ok && len(m) >= 2 {
				rt.CPU.X[0] = uint64(m[0])
				rt.CPU.X[1] = uint64(m[1] - m[0])
				return
			}
		}
		rt.CPU.X[0], rt.CPU.X[1] = NSNotFound, 0
	})
	rt.AddMethod("NSTextCheckingResult", "rangeAtIndex:", func(rt *objc.Runtime, self uint64, sel string) {
		idx := int(rt.CPU.X[2])
		if ho := rt.GetHostObj(self); ho != nil {
			if m, ok := ho.Data.([]int); ok && idx*2+1 < len(m) && m[idx*2] >= 0 {
				rt.CPU.X[0] = uint64(m[idx*2])
				rt.CPU.X[1] = uint64(m[idx*2+1] - m[idx*2])
				return
			}
		}
		rt.CPU.X[0], rt.CPU.X[1] = NSNotFound, 0
	})
}

func (e *Env) executeURLTask(taskPtr uint64, td *urlTaskData) {
	rt := e.RT
	var req *urlReqData
	if ho := rt.GetHostObj(td.Request); ho != nil {
		req, _ = ho.Data.(*urlReqData)
	}
	if req == nil {
		return
	}
	targetURL := e.urlString(req.URL)
	var body []byte
	if req.Body != 0 {
		body = e.ReadNSData(req.Body)
	}
	rt.Log("[net] %s %s", req.Method, targetURL)

	// Allow external HTTP/HTTPS requests to fail cleanly on timeout without hanging
	// Actually, let HTTPFetch run (with fast timeout) or short-circuit known non-essential analytics if needed.
	resp := e.fetchURLTaskWithCookies(req, td.Session.Config, targetURL, body)
	td.State = 3 // completed

	if resp.Err != nil {
		rt.Log("[net] ERR %s: %v", targetURL, resp.Err)
		td.Error = e.MakeNSError("NSURLErrorDomain", -1004, resp.Err.Error())
		if td.Completion != 0 {
			rt.InvokeBlock(td.Completion, 0, 0, td.Error)
		} else if td.Session.Delegate != 0 {
			del := td.Session.Delegate
			cls := rt.GetObjectClass(del)
			if cls != nil && rt.LookupMethod(cls, "URLSession:task:didCompleteWithError:") != nil {
				rt.CallObjC(del, "URLSession:task:didCompleteWithError:", td.SessionPtr, taskPtr, td.Error)
			}
		}
		return
	}

	rt.Log("[net] %d %s (%d bytes)", resp.StatusCode, targetURL, len(resp.Body))
	mime := resp.Headers["Content-Type"]
	if mime == "" {
		mime = "application/octet-stream"
	}
	responseURL := req.URL
	if resp.URL != "" && resp.URL != targetURL {
		responseURL = rt.AllocHostObj("NSURL", resp.URL)
	}
	httpResp := rt.AllocHostObj("NSHTTPURLResponse", &urlRespData{
		URL:        responseURL,
		StatusCode: int64(resp.StatusCode),
		Headers:    resp.Headers,
		MIMEType:   strings.Split(mime, ";")[0],
		Expected:   int64(len(resp.Body)),
	})
	td.Response = httpResp
	td.BytesExpected = int64(len(resp.Body))
	td.BytesReceived = int64(len(resp.Body))

	if td.IsDownload {
		tmpPath := fmt.Sprintf("%s/tmp/dl_%d.bin", e.VFS.HomeDir, td.TaskID)
		e.VFS.WriteFile(tmpPath, resp.Body)
		locURL := rt.AllocHostObj("NSURL", "file://"+tmpPath)
		if td.Completion != 0 {
			rt.InvokeBlock(td.Completion, locURL, httpResp, 0)
			return
		}
		if del := td.Session.Delegate; del != 0 {
			cls := rt.GetObjectClass(del)
			if cls != nil && rt.LookupMethod(cls, "URLSession:downloadTask:didFinishDownloadingToURL:") != nil {
				rt.CallObjC(del, "URLSession:downloadTask:didFinishDownloadingToURL:", td.SessionPtr, taskPtr, locURL)
			}
			if cls != nil && rt.LookupMethod(cls, "URLSession:task:didCompleteWithError:") != nil {
				rt.CallObjC(del, "URLSession:task:didCompleteWithError:", td.SessionPtr, taskPtr, 0)
			}
		}
		return
	}

	dataObj := e.MakeNSData(resp.Body)
	if td.Completion != 0 {
		rt.InvokeBlock(td.Completion, dataObj, httpResp, 0)
		return
	}
	if del := td.Session.Delegate; del != 0 {
		cls := rt.GetObjectClass(del)
		if cls != nil && rt.LookupMethod(cls, "URLSession:dataTask:didReceiveResponse:completionHandler:") != nil {
			rt.CallObjC(del, "URLSession:dataTask:didReceiveResponse:completionHandler:", td.SessionPtr, taskPtr, httpResp, 0)
		}
		if cls != nil && rt.LookupMethod(cls, "URLSession:dataTask:didReceiveData:") != nil {
			rt.CallObjC(del, "URLSession:dataTask:didReceiveData:", td.SessionPtr, taskPtr, dataObj)
		}
		if cls != nil && rt.LookupMethod(cls, "URLSession:task:didCompleteWithError:") != nil {
			rt.CallObjC(del, "URLSession:task:didCompleteWithError:", td.SessionPtr, taskPtr, 0)
		}
	}
}
