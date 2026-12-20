package rt

import (
	"encoding/base64"
	"html"
	"mime"
	"net/url"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func webDocument(data []byte, contentType string) string {
	kind, params, _ := mime.ParseMediaType(contentType)
	charset := canonicalCharset(params["charset"])
	// A byte order mark takes precedence over the declared encoding.
	switch {
	case len(data) >= 3 && string(data[:3]) == "\xef\xbb\xbf":
		data, charset = data[3:], "UTF-8"
	case len(data) >= 2 && string(data[:2]) == "\xff\xfe":
		data, charset = data[2:], "UTF-16LE"
	case len(data) >= 2 && string(data[:2]) == "\xfe\xff":
		data, charset = data[2:], "UTF-16BE"
	case charset == "":
		charset = "UTF-8"
	}
	body := decodeStringBytes(data, charset)
	if kind == "text/plain" {
		return "<pre>" + html.EscapeString(body) + "</pre>"
	}
	return body
}

func webDataURL(data, kind, encoding string) string {
	if kind == "" {
		kind = "text/html"
	}
	if strings.EqualFold(encoding, "base64") {
		kind += ";base64"
	}
	return "data:" + kind + "," + data
}

func webDataDocument(raw string) (string, int32) {
	raw, _, _ = strings.Cut(raw, "#")
	kind, payload, ok := strings.Cut(raw[len("data:"):], ",")
	if !ok || len(payload) > maxWebAssetBytes*3 {
		return "", webErrorBadURL
	}
	// Unlike form values, '+' is a literal, including in base64 data.
	if decoded, err := url.PathUnescape(payload); err == nil {
		payload = decoded
	}
	var data []byte
	if strings.HasSuffix(strings.ToLower(kind), ";base64") {
		kind = kind[:len(kind)-len(";base64")]
		payload = strings.Map(func(r rune) rune {
			switch r {
			case ' ', '\t', '\r', '\n', '\f':
				return -1
			}
			return r
		}, payload)
		if base64.StdEncoding.DecodedLen(len(payload)) > maxWebAssetBytes+2 {
			return "", webErrorBadURL
		}
		enc := base64.StdEncoding
		if len(payload)%4 != 0 {
			enc = base64.RawStdEncoding
		}
		var err error
		data, err = enc.DecodeString(payload)
		if err != nil {
			return "", webErrorBadURL
		}
	} else {
		if len(payload) > maxWebAssetBytes {
			return "", webErrorBadURL
		}
		data = []byte(payload)
	}
	if len(data) > maxWebAssetBytes {
		return "", webErrorBadURL
	}
	if kind == "" || kind[0] == ';' {
		kind = "text/plain" + kind
	}
	return webDocument(data, kind), 0
}

func (e *Env) registerWebData() {
	v := e.VM
	const response = "Landroid/webkit/WebResourceResponse;"
	for method, field := range map[string]string{"getEncoding": "encoding", "getReasonPhrase": "reason"} {
		v.RegisterNative(response, method, "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return self.GetField(field), nil })
	}
	for method, field := range map[string]string{"setEncoding": "encoding", "setMimeType": "mime"} {
		v.RegisterNative(response, method, "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			self.SetField(field, args[0])
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(webViewClass, "loadData", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		raw := webDataURL(v.GoString(args[0].Ref), v.GoString(args[1].Ref), v.GoString(args[2].Ref))
		e.navigateWebPage(e.getViewNode(self), webPage{url: raw}, -1)
		return vm.NullVal(), nil
	})
}
