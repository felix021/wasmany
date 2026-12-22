//go:build js && wasm && !wasmany_ios && !wasmany_android

package main

import (
	"fmt"
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/android/elfjni"
	"github.com/felix021/wasmany/pkg/netbus"
)

type recordingDialer struct {
	mu    sync.Mutex
	token string
}

func (d *recordingDialer) DialTCP(host string, port int) (netbus.NetConn, error) { return nil, nil }
func (d *recordingDialer) ListenTCP(port int) (netbus.TCPListener, error)        { return nil, nil }
func (d *recordingDialer) OpenUDP(localPort int) (netbus.UDPConn, error)         { return nil, nil }
func (d *recordingDialer) SetAuthToken(token string) {
	d.mu.Lock()
	d.token = token
	d.mu.Unlock()
}
func (d *recordingDialer) Token() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.token
}

func TestV063LiveAuthTokenPropagatesAcrossSessions(t *testing.T) {
	iosDialer := &recordingDialer{}
	extraDialer := &recordingDialer{}
	andDialer := elfjni.NewWSNetDialer("https://example.invalid")

	s := &appSession{}
	s.android.wsDialer = andDialer
	s.ios.netDialer = iosDialer
	s.extra.netDialer = extraDialer

	s.setAuthToken("  bearer-v063-refreshed  ")
	if got := s.getAuthToken(); got != "bearer-v063-refreshed" {
		t.Fatalf("getAuthToken() = %q, want bearer-v063-refreshed", got)
	}
	if got := andDialer.AuthToken(); got != "bearer-v063-refreshed" {
		t.Fatalf("Android WSNetDialer token = %q, want bearer-v063-refreshed", got)
	}
	if got := iosDialer.Token(); got != "bearer-v063-refreshed" {
		t.Fatalf("iOS NetDialer token = %q, want bearer-v063-refreshed", got)
	}
	if got := extraDialer.Token(); got != "bearer-v063-refreshed" {
		t.Fatalf("Extra/Linux NetDialer token = %q, want bearer-v063-refreshed", got)
	}

	// Verify applyGlobalAuthToken updates BOTH sess AND bootingSession during suspended mobile boot.
	bootIOS := &recordingDialer{}
	bootExtra := &recordingDialer{}
	bootAnd := elfjni.NewWSNetDialer("https://example.invalid")
	bootSess := &appSession{}
	bootSess.android.wsDialer = bootAnd
	bootSess.ios.netDialer = bootIOS
	bootSess.extra.netDialer = bootExtra

	prevSess, prevBoot := sess, bootingSession
	sess = s
	bootingSession = bootSess
	defer func() {
		sess = prevSess
		bootingSession = prevBoot
	}()

	applyGlobalAuthToken("  boot-window-token  ")
	for label, got := range map[string]string{
		"sess.authToken":           s.getAuthToken(),
		"sess.andDialer":           andDialer.AuthToken(),
		"bootingSession.authToken": bootSess.getAuthToken(),
		"bootingSession.andDialer": bootAnd.AuthToken(),
		"bootingSession.iosDialer": bootIOS.Token(),
		"bootingSession.extDialer": bootExtra.Token(),
	} {
		if got != "boot-window-token" {
			t.Fatalf("%s = %q, want boot-window-token", label, got)
		}
	}

	// Verify concurrent setAuthToken calls serialize dialer updates cleanly without stale overwrite.
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		tok := fmt.Sprintf("concurrent-tok-%02d", i)
		go func(v string) {
			defer wg.Done()
			s.setAuthToken(v)
		}(tok)
	}
	wg.Wait()
	finalTok := s.getAuthToken()
	if andDialer.AuthToken() != finalTok || iosDialer.Token() != finalTok || extraDialer.Token() != finalTok {
		t.Fatalf("concurrent setAuthToken desynchronized dialers: sess=%q and=%q ios=%q extra=%q",
			finalTok, andDialer.AuthToken(), iosDialer.Token(), extraDialer.Token())
	}
}
