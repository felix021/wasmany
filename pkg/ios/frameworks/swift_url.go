package frameworks

import (
	"net/url"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const swiftURLType = "_$s10Foundation3URLVMa"

// These bridged Swift structs store a Foundation reference and a reserved word
// as an opaque 16-byte value.
func writeSwiftBridgedReference(rt *objc.Runtime, dest, object uint64) {
	if dest != 0 {
		rt.Mem.Write64(dest, object)
		rt.Mem.Write64(dest+8, 0)
	}
}

func writeSwiftOptionalURL(rt *objc.Runtime, dest, object uint64) {
	writeSwiftBridgedReference(rt, dest, object)
	if dest != 0 {
		rt.Mem.Write8(dest+16, uint8(boolInt(object == 0)))
	}
}

func (e *Env) registerSwiftURLBridge(meta uint64, decode swiftStringDecoder, encode swiftStringEncoder) {
	rt := e.RT
	rt.RegisterSymbol(swiftURLType, func(rt *objc.Runtime) {
		rt.CPU.X[0], rt.CPU.X[1] = meta, 0
	})
	rt.RegisterSymbol("_$s10Foundation3URLV36_unconditionallyBridgeFromObjectiveCyACSo5NSURLCSgFZ", func(rt *objc.Runtime) {
		writeSwiftBridgedReference(rt, rt.CPU.X[8], rt.CPU.X[0])
	})
	rt.RegisterSymbol("_$s10Foundation3URLV19_bridgeToObjectiveCSo5NSURLCyF", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Read64(rt.CPU.X[20])
	})
	rt.RegisterSymbol("_$s10Foundation3URLV6stringACSgSSh_tcfC", func(rt *objc.Runtime) {
		s := decode(rt, rt.CPU.X[0], rt.CPU.X[1])
		dest := rt.CPU.X[8]
		var object uint64
		if u, err := url.Parse(s); err == nil {
			object = rt.AllocHostObj("NSURL", u.String())
		}
		writeSwiftOptionalURL(rt, dest, object)
	})
	for name, selector := range map[string]string{
		"_$s10Foundation3URLV4pathSSvg":            "path",
		"_$s10Foundation3URLV4hostSSSgvg":          "host",
		"_$s10Foundation3URLV6schemeSSSgvg":        "scheme",
		"_$s10Foundation3URLV14absoluteStringSSvg": "absoluteString",
	} {
		rt.RegisterSymbol(name, func(rt *objc.Runtime) {
			object := rt.Mem.Read64(rt.CPU.X[20])
			value := rt.CallObjC(object, selector)
			if value == 0 && (selector == "host" || selector == "scheme") {
				rt.CPU.X[0], rt.CPU.X[1] = 0, 0
			} else {
				rt.CPU.X[0], rt.CPU.X[1] = encode(rt, rt.GoString(value))
			}
		})
	}
	for _, name := range []string{
		"_$s10Foundation3URLV22appendingPathComponentyACSSF",
		"_$s10Foundation3URLV22appendingPathComponent_11isDirectoryACSS_SbtF",
	} {
		rt.RegisterSymbol(name, func(rt *objc.Runtime) {
			dest, self := rt.CPU.X[8], rt.CPU.X[20]
			part := decode(rt, rt.CPU.X[0], rt.CPU.X[1])
			directory := strings.HasSuffix(part, "/")
			if strings.Contains(name, "11isDirectory") {
				directory = rt.CPU.X[2]&1 != 0
			}
			source := rt.Mem.Read64(self)
			if appended, ok := appendURLPathComponent(e.urlString(source), part, directory); ok {
				source = rt.AllocHostObj("NSURL", appended)
			}
			writeSwiftBridgedReference(rt, dest, source)
		})
	}
}
