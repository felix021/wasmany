package main

import "testing"

func TestV068CLIMockURLParsingAndRewriting(t *testing.T) {
	if u, err := parseCLIMockServerURL(""); err != nil || u != nil {
		t.Fatalf("empty mock url should return (nil, nil), got (%v, %v)", u, err)
	}
	for _, bad := range []string{"ftp://127.0.0.1:9000", "http://", "://bad"} {
		if _, err := parseCLIMockServerURL(bad); err == nil {
			t.Fatalf("expected error for invalid mock url %q", bad)
		}
	}
	mockU, err := parseCLIMockServerURL("HTTP://127.0.0.1:18080/")
	if err != nil || mockU == nil {
		t.Fatalf("parseCLIMockServerURL failed: %v", err)
	}
	got, ok := rewriteURLToMock("HTTPS://API.EXAMPLE.COM/v2/items?limit=5", mockU)
	if !ok || got != "http://127.0.0.1:18080/v2/items?limit=5" {
		t.Fatalf("rewriteURLToMock = (%q, %v), want http://127.0.0.1:18080/v2/items?limit=5", got, ok)
	}
	gotRoot, ok := rewriteURLToMock("http://example.com", mockU)
	if !ok || gotRoot != "http://127.0.0.1:18080/" {
		t.Fatalf("rewriteURLToMock root = (%q, %v), want http://127.0.0.1:18080/", gotRoot, ok)
	}
	if _, ok := rewriteURLToMock("file:///local/path.json", mockU); ok {
		t.Fatal("non-http(s) URL must not route to mock server")
	}
}
