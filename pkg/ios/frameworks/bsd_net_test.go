//go:build !js

package frameworks

import (
	"encoding/binary"
	"net"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestDarwinBSDSocketKqueueAndKeychain(t *testing.T) {
	// Start a local echo TCP server
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 256)
		n, _ := conn.Read(buf)
		if n > 0 {
			_, _ = conn.Write(append([]byte("PONG:"), buf[:n]...))
		}
	}()

	vfs := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	env := NewEnv(rt, vfs)

	// 1. Verify persistent Keychain + CoreFoundation TypeID
	qDict := env.MakeNSDictionary(map[string]uint64{
		"svce":   rt.MakeNSString("org.example.mobile"),
		"acct":   rt.MakeNSString("identity_ed25519"),
		"v_Data": env.MakeNSData([]byte("secret-ed25519-seed-32bytes-xxxx")),
	})
	rt.CPU.X[0] = qDict
	rt.CPU.X[1] = 0
	rt.SymbolHandlers["_SecItemAdd"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("SecItemAdd failed: %d", rt.CPU.X[0])
	}

	outPtr := m.Calloc(1, 8)
	rt.CPU.X[0] = qDict
	rt.CPU.X[1] = outPtr
	rt.SymbolHandlers["_SecItemCopyMatching"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("SecItemCopyMatching failed: %d", rt.CPU.X[0])
	}
	resDataPtr := m.Read64(outPtr)
	rt.SymbolHandlers["_CFDataGetTypeID"](rt)
	wantTypeID := rt.CPU.X[0]
	rt.CPU.X[0] = resDataPtr
	rt.SymbolHandlers["_CFGetTypeID"](rt)
	if rt.CPU.X[0] != wantTypeID {
		t.Fatalf("CFGetTypeID mismatch: got 0x%x want 0x%x", rt.CPU.X[0], wantTypeID)
	}
	if got := string(env.ReadNSData(resDataPtr)); got != "secret-ed25519-seed-32bytes-xxxx" {
		t.Fatalf("Keychain data mismatch: %q", got)
	}
	// Verify _CFDataGetLength & _CFDataGetBytePtr work on NSData returned by _SecItemCopyMatching (Rust security-framework CFData::bytes())
	rt.CPU.X[0] = resDataPtr
	rt.SymbolHandlers["_CFDataGetLength"](rt)
	if rt.CPU.X[0] != 32 {
		t.Fatalf("_CFDataGetLength expected 32, got %d", rt.CPU.X[0])
	}
	rt.CPU.X[0] = resDataPtr
	rt.SymbolHandlers["_CFDataGetBytePtr"](rt)
	cfBytePtr := rt.CPU.X[0]
	if cfBytePtr == 0 || string(m.ReadBytes(cfBytePtr, 32)) != "secret-ed25519-seed-32bytes-xxxx" {
		t.Fatalf("_CFDataGetBytePtr mismatch: ptr=0x%x", cfBytePtr)
	}
	// Verify _CFDictionaryCreateMutable + _CFDictionarySetValue + _CFDictionaryGetValue on *nsDictData
	rt.SymbolHandlers["_CFDictionaryCreateMutable"](rt)
	mutDict := rt.CPU.X[0]
	kStr := rt.MakeNSString("v_Data")
	rt.CPU.X[0] = mutDict
	rt.CPU.X[1] = kStr
	rt.CPU.X[2] = resDataPtr
	rt.SymbolHandlers["_CFDictionarySetValue"](rt)
	rt.CPU.X[0] = mutDict
	rt.CPU.X[1] = kStr
	rt.SymbolHandlers["_CFDictionaryGetValue"](rt)
	if rt.CPU.X[0] != resDataPtr {
		t.Fatalf("_CFDictionaryGetValue mismatch: got 0x%x want 0x%x", rt.CPU.X[0], resDataPtr)
	}

	// 2. Verify case-insensitive NSURLRequest.valueForHTTPHeaderField: (Tauri ipc:// headers)
	reqObj := rt.AllocHostObj("NSMutableURLRequest", &urlReqData{
		Method: "POST",
		Headers: map[string]string{
			"tauri-invoke-key": "test-key-123",
			"tauri-callback":   "991",
		},
	})
	valPtr := rt.CallObjC(reqObj, "valueForHTTPHeaderField:", rt.MakeNSString("Tauri-Invoke-Key"))
	if got := rt.GoString(valPtr); got != "test-key-123" {
		t.Fatalf("case-insensitive header lookup failed: got %q", got)
	}

	// 3. Verify kqueue + F_DUPFD_CLOEXEC (67) + EVFILT_USER + EV_RECEIPT
	rt.SymbolHandlers["_kqueue"](rt)
	kqFD := int32(rt.CPU.X[0])
	if kqFD < 3 {
		t.Fatalf("invalid kqueue fd: %d", kqFD)
	}
	rt.CPU.X[0] = uint64(kqFD)
	rt.CPU.X[1] = 67 // Darwin F_DUPFD_CLOEXEC
	rt.CPU.X[2] = 0xdeadbeef // garbage in X2: Apple ARM64 variadic arg comes from [SP]
	m.Write64(rt.CPU.SP, 3)
	rt.SymbolHandlers["_fcntl"](rt)
	dupKQ := int32(rt.CPU.X[0])
	if dupKQ <= kqFD {
		t.Fatalf("F_DUPFD_CLOEXEC returned %d (kq=%d)", dupKQ, kqFD)
	}

	evBuf := m.Calloc(2, 32)
	// Register EVFILT_USER (-10) with EV_ADD | EV_CLEAR | EV_RECEIPT
	m.Write64(evBuf+0, 42)
	m.Write16(evBuf+8, 0xfff6) // -10 = EVFILT_USER
	m.Write16(evBuf+10, darwinEvAdd|darwinEvClear|darwinEvReceipt)
	m.Write32(evBuf+12, 0)
	m.Write64(evBuf+16, 0)
	m.Write64(evBuf+24, 0xABCD)

	rt.CPU.X[0] = uint64(dupKQ)
	rt.CPU.X[1] = evBuf
	rt.CPU.X[2] = 1
	rt.CPU.X[3] = evBuf + 32
	rt.CPU.X[4] = 1
	rt.CPU.X[5] = 0
	rt.SymbolHandlers["_kevent"](rt)
	if rt.CPU.X[0] != 1 || m.Read16(evBuf+32+10) != darwinEvError || m.Read64(evBuf+32+16) != 0 {
		t.Fatalf("EV_RECEIPT unexpected output: n=%d flags=0x%x data=%d", rt.CPU.X[0], m.Read16(evBuf+32+10), m.Read64(evBuf+32+16))
	}

	// Trigger EVFILT_USER via NOTE_TRIGGER
	m.Write16(evBuf+10, 0)
	m.Write32(evBuf+12, darwinNoteTrigger)
	rt.CPU.X[0] = uint64(dupKQ)
	rt.CPU.X[1] = evBuf
	rt.CPU.X[2] = 1
	rt.CPU.X[3] = 0
	rt.CPU.X[4] = 0
	rt.CPU.X[5] = 0
	rt.SymbolHandlers["_kevent"](rt)

	tsZero := m.Calloc(1, 16)
	rt.CPU.X[0] = uint64(kqFD)
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = 0
	rt.CPU.X[3] = evBuf + 32
	rt.CPU.X[4] = 1
	rt.CPU.X[5] = tsZero
	rt.SymbolHandlers["_kevent"](rt)
	if rt.CPU.X[0] != 1 || m.Read64(evBuf+32+0) != 42 || m.Read64(evBuf+32+24) != 0xABCD {
		t.Fatalf("EVFILT_USER wake failed: n=%d ident=%d udata=0x%x", rt.CPU.X[0], m.Read64(evBuf+32+0), m.Read64(evBuf+32+24))
	}

	// 4. Verify BSD TCP _socket + _connect + _write + _read
	rt.CPU.X[0] = darwinAFInet
	rt.CPU.X[1] = darwinSockStream
	rt.CPU.X[2] = 6
	rt.SymbolHandlers["_socket"](rt)
	sfd := int32(rt.CPU.X[0])
	if sfd < 3 {
		t.Fatalf("socket failed: %d", sfd)
	}

	sa := m.Calloc(1, 16)
	m.Write8(sa+0, 16)
	m.Write8(sa+1, darwinAFInet)
	var pbytes [2]byte
	binary.BigEndian.PutUint16(pbytes[:], uint16(port))
	_ = m.WriteBytes(sa+2, pbytes[:])
	_ = m.WriteBytes(sa+4, []byte{127, 0, 0, 1})

	rt.CPU.X[0] = uint64(sfd)
	rt.CPU.X[1] = sa
	rt.CPU.X[2] = 16
	rt.SymbolHandlers["_connect"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("connect failed: %d", int64(rt.CPU.X[0]))
	}

	tx := m.AllocCString("HELLO_DARWIN")
	rt.CPU.X[0] = uint64(sfd)
	rt.CPU.X[1] = tx
	rt.CPU.X[2] = 12
	rt.SymbolHandlers["_write"](rt)
	if rt.CPU.X[0] != 12 {
		t.Fatalf("socket write failed: %d", rt.CPU.X[0])
	}

	rx := m.Calloc(1, 64)
	rt.CPU.X[0] = uint64(sfd)
	rt.CPU.X[1] = rx
	rt.CPU.X[2] = 64
	rt.SymbolHandlers["_read"](rt)
	n := rt.CPU.X[0]
	if got := string(m.ReadBytes(rx, n)); got != "PONG:HELLO_DARWIN" {
		t.Fatalf("socket read mismatch: got %q", got)
	}
}
