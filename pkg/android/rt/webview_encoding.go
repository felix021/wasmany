package rt

import (
	"bytes"
	"encoding/base64"
	"html"
	"mime"
	"net/url"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const maxHTMLCharsetPrescanBytes = 1024

// sniffHTMLCharset performs a bounded 1024-byte HTML meta prescan when neither
// a byte-order mark nor a Content-Type header specifies the encoding.
func sniffHTMLCharset(data []byte) string {
	if len(data) > maxHTMLCharsetPrescanBytes {
		data = data[:maxHTMLCharsetPrescanBytes]
	}
	i := 0
	for i < len(data) {
		lt := bytes.IndexByte(data[i:], '<')
		if lt < 0 {
			break
		}
		i += lt + 1
		if i >= len(data) {
			break
		}
		if bytes.HasPrefix(data[i:], []byte("!--")) {
			end := bytes.Index(data[i+3:], []byte("-->"))
			if end < 0 {
				break
			}
			i += 3 + end + 3
			continue
		}
		if i+4 <= len(data) && strings.EqualFold(string(data[i:i+4]), "meta") &&
			(i+4 == len(data) || isHTMLSpaceOrSlash(data[i+4])) {
			i += 4
			var gotPragma bool
			var needPragma *bool
			var found string
			for i < len(data) {
				for i < len(data) && (isHTMLSpace(data[i]) || data[i] == '/') {
					i++
				}
				if i >= len(data) || data[i] == '>' {
					if i < len(data) {
						i++
					}
					break
				}
				attrStart := i
				for i < len(data) && data[i] != '=' && data[i] != '>' && !isHTMLSpaceOrSlash(data[i]) {
					i++
				}
				attrName := strings.ToLower(string(data[attrStart:i]))
				for i < len(data) && isHTMLSpace(data[i]) {
					i++
				}
				var attrVal string
				if i < len(data) && data[i] == '=' {
					i++
					for i < len(data) && isHTMLSpace(data[i]) {
						i++
					}
					if i < len(data) && (data[i] == '"' || data[i] == '\'') {
						q := data[i]
						i++
						valStart := i
						for i < len(data) && data[i] != q {
							i++
						}
						attrVal = string(data[valStart:i])
						if i < len(data) {
							i++
						}
					} else {
						valStart := i
						for i < len(data) && !isHTMLSpace(data[i]) && data[i] != '>' {
							i++
						}
						attrVal = string(data[valStart:i])
					}
				}
				switch attrName {
				case "http-equiv":
					if strings.EqualFold(strings.TrimSpace(attrVal), "content-type") {
						gotPragma = true
					}
				case "charset":
					if found == "" {
						if cs := canonicalCharset(attrVal); cs != "" {
							found = cs
							f := false
							needPragma = &f
						}
					}
				case "content":
					if found == "" {
						if cs := extractMetaContentCharset(attrVal); cs != "" {
							found = cs
							t := true
							needPragma = &t
						}
					}
				}
			}
			if found != "" && needPragma != nil && (!*needPragma || gotPragma) {
				if found == "UTF-16" || found == "UTF-16LE" || found == "UTF-16BE" {
					return "UTF-8"
				}
				return found
			}
			continue
		}
		for i < len(data) && data[i] != '>' {
			i++
		}
		if i < len(data) {
			i++
		}
	}
	return ""
}

func extractMetaContentCharset(raw string) string {
	if _, params, err := mime.ParseMediaType(raw); err == nil {
		if cs := canonicalCharset(params["charset"]); cs != "" {
			return cs
		}
	}
	lower := strings.ToLower(raw)
	idx := strings.Index(lower, "charset")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(raw[idx+len("charset"):])
	if !strings.HasPrefix(rest, "=") {
		return ""
	}
	rest = strings.TrimSpace(rest[1:])
	if len(rest) > 0 && (rest[0] == '"' || rest[0] == '\'') {
		q := rest[0]
		rest = rest[1:]
		end := strings.IndexByte(rest, q)
		if end < 0 {
			return ""
		}
		return canonicalCharset(rest[:end])
	}
	for end := 0; end < len(rest); end++ {
		if isHTMLSpace(rest[end]) || rest[end] == ';' {
			return canonicalCharset(rest[:end])
		}
	}
	return canonicalCharset(rest)
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isHTMLSpaceOrSlash(b byte) bool {
	return isHTMLSpace(b) || b == '/'
}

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
		if kind == "" || kind == "text/html" || kind == "application/xhtml+xml" {
			charset = sniffHTMLCharset(data)
		}
		if charset == "" {
			charset = "UTF-8"
		}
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
