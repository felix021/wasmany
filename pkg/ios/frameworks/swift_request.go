package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

func swiftURLRequestData(rt *objc.Runtime, object uint64) *urlReqData {
	if host := rt.GetHostObj(object); host != nil {
		if request, ok := host.Data.(*urlReqData); ok {
			return request
		}
	}
	return &urlReqData{Method: "GET", Timeout: 60}
}

func (e *Env) registerSwiftURLRequestBridge(meta uint64) {
	const request = "_$s10Foundation10URLRequestV"
	rt := e.RT
	rt.RegisterSymbol(request+"Ma", func(rt *objc.Runtime) {
		rt.CPU.X[0], rt.CPU.X[1] = meta, 0
	})
	rt.RegisterSymbol(request+"3url11cachePolicy15timeoutIntervalAcA3URLV_So017NSURLRequestCacheE0VSdtcfC", func(rt *objc.Runtime) {
		value := &urlReqData{
			URL:         rt.Mem.Read64(rt.CPU.X[0]),
			Method:      "GET",
			Timeout:     rt.CPU.GetD(0),
			CachePolicy: rt.CPU.X[1],
		}
		writeSwiftBridgedReference(rt, rt.CPU.X[8], rt.AllocHostObj("NSURLRequest", value))
	})
	rt.RegisterSymbol(request+"19_bridgeToObjectiveCSo12NSURLRequestCyF", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Read64(rt.CPU.X[20])
	})
	rt.RegisterSymbol(request+"36_unconditionallyBridgeFromObjectiveCyACSo12NSURLRequestCSgFZ", func(rt *objc.Runtime) {
		object := rt.CPU.X[0]
		if object == 0 || rt.IsKindOfClass(object, rt.Classes["NSMutableURLRequest"]) {
			value := swiftURLRequestData(rt, object).clone()
			object = rt.AllocHostObj("NSURLRequest", value)
		}
		writeSwiftBridgedReference(rt, rt.CPU.X[8], object)
	})
	rt.RegisterSymbol(request+"3urlAA3URLVSgvg", func(rt *objc.Runtime) {
		value := swiftURLRequestData(rt, rt.Mem.Read64(rt.CPU.X[20]))
		writeSwiftOptionalURL(rt, rt.CPU.X[8], value.URL)
	})
	rt.RegisterSymbol(request+"11cachePolicySo017NSURLRequestCacheD0Vvg", func(rt *objc.Runtime) {
		value := swiftURLRequestData(rt, rt.Mem.Read64(rt.CPU.X[20]))
		rt.CPU.X[0] = value.CachePolicy
	})
	rt.RegisterSymbol(request+"15timeoutIntervalSdvg", func(rt *objc.Runtime) {
		value := swiftURLRequestData(rt, rt.Mem.Read64(rt.CPU.X[20]))
		rt.CPU.SetD(0, value.Timeout)
	})
	rt.RegisterSymbol(request+"15timeoutIntervalSdvs", func(rt *objc.Runtime) {
		self := rt.CPU.X[20]
		// Copies of the Swift value initially share an immutable NSURLRequest.
		// Mutation replaces the reference in this copy.
		value := *swiftURLRequestData(rt, rt.Mem.Read64(self))
		value.Timeout = rt.CPU.GetD(0)
		writeSwiftBridgedReference(rt, self, rt.AllocHostObj("NSURLRequest", &value))
	})
}
