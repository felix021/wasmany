//go:build js && wasm

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/netbus"
)

// Use the same in-browser listeners as guest sockets. A normal JS fetch to
// localhost would reach the user's machine, not the guest's TCP listener.
func loopbackHTTP(u *url.URL, method string, headers map[string]string, body []byte) fetchResult {
	if u.Scheme != "http" || !netbus.IsLoopbackHost(u.Hostname()) || u.User != nil {
		return fetchResult{err: fmt.Errorf("unsupported local HTTP target")}
	}
	port := 80
	if raw := u.Port(); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || n == 0 {
			return fetchResult{err: fmt.Errorf("invalid local HTTP port")}
		}
		port = int(n)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "GET"
	}
	if method == "GET" || method == "HEAD" {
		body = nil
	}
	req, err := http.NewRequest(method, u.String(), bytes.NewReader(body))
	if err != nil {
		return fetchResult{err: err}
	}
	req.Close = true
	for k, val := range headers {
		switch strings.ToLower(k) {
		case "host", "connection", "content-length", "transfer-encoding", "accept-encoding", "upgrade", "proxy-authorization":
			continue
		}
		req.Header.Set(k, val)
	}
	conn, err := netbus.NewDefaultDialer("").DialTCP(u.Hostname(), port)
	if err != nil {
		return fetchResult{err: err}
	}
	defer conn.Close()
	timer := time.AfterFunc(30*time.Second, func() { _ = conn.Close() })
	defer timer.Stop()
	if err := req.Write(conn); err != nil {
		return fetchResult{err: err}
	}
	const maxBody = 32 << 20
	// Bound the header parse separately from the response body. The buffered
	// reader may already hold the first bytes of the body.
	limited := &io.LimitedReader{R: conn, N: 64 << 10}
	resp, err := http.ReadResponse(bufio.NewReader(limited), req)
	if err != nil {
		return fetchResult{err: err}
	}
	limited.N = maxBody + 1
	if resp.ContentLength > maxBody {
		return fetchResult{err: fmt.Errorf("local HTTP response too large")}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return fetchResult{err: err}
	}
	if len(data) > maxBody || limited.N == 0 {
		return fetchResult{err: fmt.Errorf("local HTTP response too large")}
	}
	_ = resp.Body.Close()
	result := fetchResult{statusCode: resp.StatusCode, headers: make(map[string]string, len(resp.Header)), body: data}
	for key, vals := range resp.Header {
		if len(vals) == 1 {
			result.headers[key] = vals[0]
		} else if len(vals) > 1 {
			if strings.EqualFold(key, "Set-Cookie") {
				result.headers[key] = strings.Join(vals, "\n")
			} else {
				result.headers[key] = strings.Join(vals, ", ")
			}
		}
	}
	return result
}
