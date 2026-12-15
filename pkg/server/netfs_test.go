package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
)

func TestNetFSMountLifecycleAndSMB2Probe(t *testing.T) {
	// Start an ephemeral mock SMB2 responder on 127.0.0.1
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		hdr := make([]byte, 4)
		if _, err := io.ReadFull(conn, hdr); err != nil {
			return
		}
		reqLen := int(hdr[1])<<16 | int(hdr[2])<<8 | int(hdr[3])
		_, _ = io.CopyN(io.Discard, conn, int64(reqLen))
		// Reply with valid SMB2 NEGOTIATE response selecting dialect 0x0311 (SMB 3.1.1)
		resp := make([]byte, 4+128)
		resp[1] = 0
		resp[2] = 0
		resp[3] = 128
		copy(resp[4:8], []byte{0xFE, 'S', 'M', 'B'})
		binary.LittleEndian.PutUint16(resp[8:10], 64)
		binary.LittleEndian.PutUint16(resp[4+68:4+70], 0x0311)
		_, _ = conn.Write(resp)
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}

	mgr := NewNetFSManager(nil, nil)
	saved, err := mgr.AddMount(NetMountConfig{
		Name:     "home-nas",
		Protocol: "smb",
		Host:     host,
		Port:     port,
		Share:    "public",
		Username: "alice",
		Password: "secret",
	})
	if err != nil {
		t.Fatalf("AddMount failed: %v", err)
	}
	if len(mgr.ListMounts()) != 1 || mgr.ListMounts()[0].Password != "********" {
		t.Fatalf("expected redacted password in ListMounts")
	}

	res := mgr.TestMount(context.Background(), saved)
	if !res.OK || !bytes.Contains([]byte(res.Detail), []byte("SMB 3.1.1")) {
		t.Fatalf("expected SMB 3.1.1 probe success, got: %+v", res)
	}
	mgr.RemoveMount(saved.ID)
	if len(mgr.ListMounts()) != 0 {
		t.Fatalf("expected mount removed")
	}
}

func TestNetFSNFSv3NullProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var hdr [4]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(hdr[:]) & 0x7fffffff
		req := make([]byte, n)
		if _, err := io.ReadFull(conn, req); err != nil {
			return
		}
		xid := binary.BigEndian.Uint32(req[:4])
		var rep bytes.Buffer
		xdrWriteUint32(&rep, xid)
		xdrWriteUint32(&rep, 1) // REPLY
		xdrWriteUint32(&rep, 0) // MSG_ACCEPTED
		xdrWriteUint32(&rep, 0) // verf flavor
		xdrWriteUint32(&rep, 0) // verf len
		xdrWriteUint32(&rep, 0) // SUCCESS
		var frame bytes.Buffer
		xdrWriteUint32(&frame, 0x80000000|uint32(rep.Len()))
		frame.Write(rep.Bytes())
		_, _ = conn.Write(frame.Bytes())
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}

	mgr := NewNetFSManager(nil, nil)
	res := mgr.TestMount(context.Background(), NetMountConfig{
		Protocol: "nfs",
		Host:     host,
		Port:     port,
	})
	if !res.OK {
		t.Fatalf("expected NFSv3 RPC NULL probe success, got: %+v", res)
	}
}
