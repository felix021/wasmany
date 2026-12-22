//go:build js && wasm

package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"syscall/js"
	"testing"

	"github.com/felix021/wasmany/pkg/netbus"
)

func TestBrowserLoopbackHTTP(t *testing.T) {
	global := js.Global()
	original := global.Get("fetch")
	calls := 0
	trap := js.FuncOf(func(this js.Value, args []js.Value) any {
		calls++
		return global.Get("Promise").Call("reject", global.Get("Error").New("unexpected browser fetch"))
	})
	global.Set("fetch", trap)
	defer func() {
		global.Set("fetch", original)
		trap.Release()
		if calls != 0 {
			t.Errorf("host fetch called %d times", calls)
		}
	}()
	d := netbus.NewDefaultDialer("")
	for _, host := range []string{"localhost", "127.0.0.1", "127.0.0.2", "[::1]", "0.0.0.0"} {
		t.Run(host, func(t *testing.T) {
			ln, err := d.ListenTCP(0)
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			done := make(chan error, 1)
			go func() {
				c, _, _, err := ln.Accept()
				if err != nil {
					done <- err
					return
				}
				defer c.Close()
				r, err := http.ReadRequest(bufio.NewReader(c))
				if err != nil {
					done <- err
					return
				}
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != "hello" || r.Method != "POST" || r.RequestURI != "/probe?q=%23" || r.Header.Get("X-Probe") != "guest" || r.Header.Get("Authorization") != "" {
					done <- fmt.Errorf("unexpected local request")
					return
				}
				_, err = io.WriteString(c, "HTTP/1.1 201 Created\r\nX-Reply: local\r\nTransfer-Encoding: chunked\r\n\r\n2\r\nOK\r\n1\r\n!\r\n0\r\n\r\n")
				done <- err
			}()
			target := "http://" + host + ":" + strconv.Itoa(ln.Port()) + "/probe?q=%23#ignore"
			r := browserFetch(target, "POST", map[string]string{"X-Probe": "guest"}, []byte("hello"), "https://example.invalid", "/api/fetch?url=", "not-for-guest", nil)
			if r.err != nil || r.statusCode != 201 || string(r.body) != "OK!" || r.headers["X-Reply"] != "local" {
				t.Fatalf("unexpected local response: %d %v", r.statusCode, r.err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLocalHTTPRejectsUnsupportedTargets(t *testing.T) {
	for _, raw := range []string{"https://localhost/", "http://example.invalid/", "http://localhost:0/", "http://localhost:65536/", "http://user@localhost/"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if r := loopbackHTTP(u, "GET", nil, nil); r.err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestBrowserFetchStringError(t *testing.T) {
	global := js.Global()
	original := global.Get("fetch")
	trap := js.FuncOf(func(this js.Value, args []js.Value) any {
		return global.Get("Promise").Call("reject", "offline")
	})
	global.Set("fetch", trap)
	defer func() { global.Set("fetch", original); trap.Release() }()
	r := browserFetch("https://example.invalid/", "GET", nil, nil, "", "/api/fetch?url=", "", nil)
	if r.err == nil || r.err.Error() != "offline" {
		t.Fatal("did not propagate rejected fetch")
	}
}

func TestBrowserFetchBlocksRelativeAndSchemeRelativeBypass(t *testing.T) {
	global := js.Global()
	original := global.Get("fetch")
	calls := 0
	trap := js.FuncOf(func(this js.Value, args []js.Value) any {
		calls++
		return global.Get("Promise").Call("reject", global.Get("Error").New("unexpected host fetch"))
	})
	global.Set("fetch", trap)
	defer func() {
		global.Set("fetch", original)
		trap.Release()
		if calls != 0 {
			t.Errorf("host fetch called %d times for blocked URLs", calls)
		}
	}()
	for _, blocked := range []string{"/api/net-policy", "/api/fetch?url=http://127.0.0.1/", "file:///etc/passwd", "javascript:alert(1)"} {
		if r := browserFetch(blocked, "GET", nil, nil, "https://example.invalid", "/api/fetch?url=", "secret", nil); r.err == nil {
			t.Errorf("expected error for %q, got status=%d", blocked, r.statusCode)
		}
	}
	// Scheme-relative loopback must route through loopbackHTTP, never host fetch.
	r := browserFetch("//127.0.0.1:1/probe", "GET", nil, nil, "https://example.invalid", "/api/fetch?url=", "secret", nil)
	if r.err == nil {
		t.Fatalf("expected connection error on closed loopback port, got status=%d", r.statusCode)
	}
}
