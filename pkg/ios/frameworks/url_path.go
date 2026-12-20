package frameworks

import (
	"net/url"
	"strings"
)

func appendURLPathComponent(base, part string, directory bool) (string, bool) {
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" {
		return "", false
	}
	escaped := u.EscapedPath()
	part = strings.Trim(part, "/")
	if part != "" {
		absolute := strings.HasPrefix(escaped, "/") || u.Host != "" || u.Scheme != ""
		escaped = strings.TrimRight(escaped, "/")
		if escaped != "" || absolute {
			escaped += "/"
		}
		escaped += (&url.URL{Path: part}).EscapedPath()
	}
	if directory && !strings.HasSuffix(escaped, "/") {
		escaped += "/"
	}
	// EscapedPath returns a validated encoding. Keep both forms so existing
	// escaped delimiters survive appending a component.
	u.Path, _ = url.PathUnescape(escaped)
	u.RawPath = escaped
	return u.String(), true
}
