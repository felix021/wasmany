package frameworks

import (
	"path"
	"strings"
	"testing"
)

func TestBundleFileURLRoundTrip(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	msg, str := rt.CallObjC, rt.MakeNSString
	bundlePath := path.Join(e.VFS.BundleDir, "data #1% 文.bundle")
	const name = "page %20 # 中文"
	const leaf = name + ".html"
	const page = "<p>packaged file URL</p>"
	fullPath := path.Join(bundlePath, leaf)
	e.VFS.WriteFile(fullPath, []byte(page))
	bundle := msg(rt.Classes["NSBundle"].Addr, "bundleWithPath:", str(bundlePath))
	base := msg(bundle, "resourceURL")
	resource := msg(bundle, "URLForResource:withExtension:", str(name), str("html"))
	urlClass := rt.Classes["NSURL"].Addr
	for selector, reference := range map[string]uint64{
		"Bundle URLForResource":              resource,
		"NSURL fileURLWithPath":              msg(urlClass, "fileURLWithPath:", str(fullPath)),
		"NSURL fileURLWithPath:isDirectory:": msg(urlClass, "fileURLWithPath:isDirectory:", str(fullPath), 0),
		"NSURL initFileURLWithPath:":         msg(msg(urlClass, "alloc"), "initFileURLWithPath:", str(fullPath)),
		"NSURL URLByAppendingPathComponent:": msg(base, "URLByAppendingPathComponent:", str(leaf)),
	} {
		t.Run(selector, func(t *testing.T) {
			raw := e.urlString(reference)
			if !strings.HasSuffix(raw, "/page%20%2520%20%23%20%E4%B8%AD%E6%96%87.html") {
				t.Fatalf("escaped NSURL = %q", raw)
			}
			if got := rt.GoString(msg(reference, "path")); got != fullPath {
				t.Fatalf("NSURL.path = %q, want %q", got, fullPath)
			}
			if got := rt.GoString(msg(reference, "lastPathComponent")); got != leaf {
				t.Fatalf("NSURL.lastPathComponent = %q, want %q", got, leaf)
			}
			data := msg(rt.Classes["NSData"].Addr, "dataWithContentsOfURL:options:error:", reference, 0, 0)
			if got := string(e.ReadNSData(data)); got != page {
				t.Fatalf("NSData read %q", got)
			}
		})
	}
	relative := msg(urlClass, "fileURLWithPath:", str(leaf))
	if got := rt.GoString(msg(relative, "path")); got != path.Join(e.VFS.HomeDir, leaf) {
		t.Fatalf("relative NSURL.path = %q", got)
	}
	if raw := e.urlString(base); !strings.HasSuffix(raw, "/data%20%231%25%20%E6%96%87.bundle/") {
		t.Fatalf("bundle directory URL = %q", raw)
	}
	web := rt.AllocHostObj("WKWebView", nil)
	requestClass := rt.Classes["NSURLRequest"].Addr
	navigate := func(selector string, location uint64, want string) {
		t.Helper()
		switch selector {
		case "loadRequest:":
			msg(web, selector, msg(requestClass, "requestWithURL:", location))
		case "loadFileURL:allowingReadAccessToURL:":
			msg(web, selector, location, base)
		}
		if e.ActiveWebURL != e.urlString(location) || e.ActiveWebHTML != want || e.getView(web).WebHTML != want {
			t.Fatalf("%s url=%q html=%q want=%q", selector, e.ActiveWebURL, e.ActiveWebHTML, want)
		}
	}
	fromString := func(raw string) uint64 { return msg(urlClass, "URLWithString:", str(raw)) }
	escapedPath := strings.TrimPrefix(e.urlString(resource), "file://")
	qualified := "FILE://LOCALHOST" + escapedPath + "?x=1#fragment"
	foreign := fromString("file://remote.invalid" + escapedPath)
	if data := msg(rt.Classes["NSData"].Addr, "dataWithContentsOfURL:options:error:", foreign, 0, 0); data != 0 {
		t.Fatal("NSData opened a file URL with a remote authority")
	}
	missing := msg(base, "URLByAppendingPathComponent:", str("missing.html"))
	for _, selector := range []string{"loadRequest:", "loadFileURL:allowingReadAccessToURL:"} {
		navigate(selector, resource, page)
		navigate(selector, missing, "")
		navigate(selector, fromString(qualified), page)
		navigate(selector, foreign, "")
		navigate(selector, fromString("file:///invalid%ZZ"), "")
	}
}

func TestAppendURLPathPreservesBaseEscapes(t *testing.T) {
	raw, ok := appendURLPathComponent("https://example.invalid/encoded%2F?x=1#tag", "space %#", true)
	if want := "https://example.invalid/encoded%2F/space%20%25%23/?x=1#tag"; !ok || raw != want {
		t.Fatalf("appended URL = %q, want %q", raw, want)
	}
}
