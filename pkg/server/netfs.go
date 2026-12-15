package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NetMountConfig describes a user-configured SMB (Samba) or NFS network share mount.
type NetMountConfig struct {
	ID         string `json:"id"`
	Name       string `json:"name"`               // mount folder name under /mnt/<name>
	Protocol   string `json:"protocol"`           // "smb" | "nfs"
	Host       string `json:"host"`               // hostname or IP (supports Tailnet IPs)
	Port       int    `json:"port,omitempty"`     // default 445 (smb) / 2049 (nfs)
	Share      string `json:"share"`              // SMB share name or NFS export path (/export/...)
	Username   string `json:"username,omitempty"` // SMB username (empty = guest)
	Password   string `json:"password,omitempty"`
	Domain     string `json:"domain,omitempty"`   // SMB workgroup/domain
	NFSVersion string `json:"nfsVersion,omitempty"`
	MountPort  int    `json:"mountPort,omitempty"` // optional override for NFSv3 MOUNTD port
	ReadOnly   bool   `json:"readOnly,omitempty"`
}

type NetFSEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime,omitempty"`
}

type NetFSTestResult struct {
	OK       bool   `json:"ok"`
	Protocol string `json:"protocol"`
	Target   string `json:"target"`
	Detail   string `json:"detail"`
	RttMs    int64  `json:"rttMs"`
	Error    string `json:"error,omitempty"`
}

// NetFSManager manages SMB (Samba) and NFS network mounts for WasmAny OS File Manager & Terminal.
type NetFSManager struct {
	mu           sync.RWMutex
	mounts       map[string]NetMountConfig
	policy       *NetPolicy
	tsMgr        *TailscaleManager
	smbclientBin string
}

func NewNetFSManager(policy *NetPolicy, tsMgr *TailscaleManager) *NetFSManager {
	smbBin, _ := exec.LookPath("smbclient")
	return &NetFSManager{
		mounts:       map[string]NetMountConfig{},
		policy:       policy,
		tsMgr:        tsMgr,
		smbclientBin: smbBin,
	}
}

func sanitizeMountName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, "/")
	s = strings.ReplaceAll(s, "\\", "-")
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, "..", "")
	if s == "" {
		s = "share"
	}
	return s
}

func normalizeMountPath(p string) string {
	cleaned := path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
	if cleaned == "." {
		return "/"
	}
	return cleaned
}

func (m *NetFSManager) dialHost(ctx context.Context, host string, port int) (net.Conn, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if m.tsMgr != nil && m.tsMgr.ShouldRoute(host) {
		return m.tsMgr.DialContext(ctx, "tcp", addr)
	}
	if m.policy != nil {
		ip, err := m.policy.ResolveAndValidate(ctx, "tcp", host, port)
		if err != nil {
			return nil, err
		}
		addr = net.JoinHostPort(ip.String(), strconv.Itoa(port))
	}
	d := &net.Dialer{Timeout: 8 * time.Second}
	return d.DialContext(ctx, "tcp", addr)
}

func (m *NetFSManager) AddMount(cfg NetMountConfig) (NetMountConfig, error) {
	cfg.Protocol = strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if cfg.Protocol != "smb" && cfg.Protocol != "nfs" {
		return cfg, fmt.Errorf("unsupported protocol %q (expected smb or nfs)", cfg.Protocol)
	}
	cfg.Host = strings.TrimSpace(cfg.Host)
	if cfg.Host == "" {
		return cfg, errors.New("host is required")
	}
	cfg.Share = strings.TrimSpace(cfg.Share)
	if cfg.Share == "" {
		return cfg, errors.New("share / export path is required")
	}
	if cfg.Port <= 0 {
		if cfg.Protocol == "smb" {
			cfg.Port = 445
		} else {
			cfg.Port = 2049
		}
	}
	if cfg.Name == "" {
		base := strings.Trim(cfg.Share, "/")
		if idx := strings.LastIndex(base, "/"); idx >= 0 {
			base = base[idx+1:]
		}
		cfg.Name = sanitizeMountName(base)
	} else {
		cfg.Name = sanitizeMountName(cfg.Name)
	}
	if cfg.ID == "" {
		cfg.ID = fmt.Sprintf("%s-%s-%d", cfg.Protocol, cfg.Name, time.Now().UnixNano()%100000)
	}
	m.mu.Lock()
	if prev, ok := m.mounts[cfg.ID]; ok && cfg.Password == "********" {
		cfg.Password = prev.Password
	}
	m.mounts[cfg.ID] = cfg
	m.mu.Unlock()
	return cfg, nil
}

func (m *NetFSManager) RemoveMount(id string) {
	m.mu.Lock()
	delete(m.mounts, id)
	m.mu.Unlock()
}

func (m *NetFSManager) ListMounts() []NetMountConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]NetMountConfig, 0, len(m.mounts))
	for _, c := range m.mounts {
		if c.Password != "" {
			c.Password = "********"
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (m *NetFSManager) getMount(id string) (NetMountConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.mounts[id]
	return c, ok
}

// ==================== Native SMB2 Negotiate Probe + smbclient Operations ====================

func probeSMB2Dialect(ctx context.Context, dial func(context.Context, string, int) (net.Conn, error), host string, port int) (string, time.Duration, error) {
	t0 := time.Now()
	conn, err := dial(ctx, host, port)
	if err != nil {
		return "", time.Since(t0), err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(6 * time.Second))

	// Construct SMB2 NEGOTIATE request (RFC / MS-SMB2 2.2.3)
	dialects := []uint16{0x0202, 0x0210, 0x0300, 0x0302, 0x0311}
	bodyLen := 36 + len(dialects)*2
	pktLen := 64 + bodyLen
	buf := make([]byte, 4+pktLen)
	// NetBIOS Session Service 4-byte framing
	buf[0] = 0x00
	buf[1] = byte((pktLen >> 16) & 0xff)
	buf[2] = byte((pktLen >> 8) & 0xff)
	buf[3] = byte(pktLen & 0xff)
	// SMB2 Header (64 bytes)
	copy(buf[4:8], []byte{0xFE, 'S', 'M', 'B'})
	binary.LittleEndian.PutUint16(buf[8:10], 64)  // StructureSize
	binary.LittleEndian.PutUint16(buf[16:18], 0)  // Command: NEGOTIATE (0)
	binary.LittleEndian.PutUint16(buf[18:20], 1)  // CreditRequest
	// Negotiate Request Body (offset 68)
	b := buf[68:]
	binary.LittleEndian.PutUint16(b[0:2], 36) // StructureSize
	binary.LittleEndian.PutUint16(b[2:4], uint16(len(dialects)))
	binary.LittleEndian.PutUint16(b[4:6], 0x0001) // SecurityMode: signing enabled
	for i, d := range dialects {
		binary.LittleEndian.PutUint16(b[36+i*2:38+i*2], d)
	}
	if _, err := conn.Write(buf); err != nil {
		return "", time.Since(t0), err
	}
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return "", time.Since(t0), err
	}
	respLen := int(hdr[1])<<16 | int(hdr[2])<<8 | int(hdr[3])
	if respLen < 68 || respLen > 65536 {
		return "", time.Since(t0), fmt.Errorf("unexpected SMB2 response length %d", respLen)
	}
	resp := make([]byte, respLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return "", time.Since(t0), err
	}
	if !bytes.Equal(resp[0:4], []byte{0xFE, 'S', 'M', 'B'}) {
		return "", time.Since(t0), errors.New("server did not return SMB2 magic")
	}
	dialect := binary.LittleEndian.Uint16(resp[68:70])
	dName := fmt.Sprintf("SMB 0x%04x", dialect)
	switch dialect {
	case 0x0202:
		dName = "SMB 2.0.2"
	case 0x0210:
		dName = "SMB 2.1"
	case 0x0300:
		dName = "SMB 3.0"
	case 0x0302:
		dName = "SMB 3.0.2"
	case 0x0311:
		dName = "SMB 3.1.1"
	}
	return dName, time.Since(t0), nil
}

func (m *NetFSManager) runSMBClient(ctx context.Context, cfg NetMountConfig, smbCmd string) (string, error) {
	if m.smbclientBin == "" {
		return "", errors.New("smbclient not installed on wasmany-server host (install samba-client / smbclient for full SMB file access)")
	}
	share := strings.Trim(strings.ReplaceAll(cfg.Share, "\\", "/"), "/")
	unc := fmt.Sprintf("//%s/%s", cfg.Host, share)
	args := []string{unc, "-p", strconv.Itoa(cfg.Port), "-c", smbCmd}
	if cfg.Domain != "" {
		args = append(args, "-W", cfg.Domain)
	}
	if cfg.Username == "" {
		args = append(args, "-N")
	} else {
		args = append(args, "-U", cfg.Username+"%"+cfg.Password)
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, m.smbclientBin, args...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("smbclient failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func smbEscapePath(p string) string {
	clean := normalizeMountPath(p)
	rel := strings.TrimPrefix(clean, "/")
	rel = strings.ReplaceAll(rel, "/", "\\")
	rel = strings.ReplaceAll(rel, `"`, "")
	return rel
}

func parseSMBDirOutput(out, basePath string) []NetFSEntry {
	var entries []NetFSEntry
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "  ") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ".") && (strings.HasPrefix(trimmed, ". ") || strings.HasPrefix(trimmed, ".. ")) {
			continue
		}
		// Standard smbclient ls format: "  filename    A    12345  Mon Dec 14 12:00:00 2026"
		fields := strings.Fields(trimmed)
		if len(fields) < 7 {
			continue
		}
		// Last 5 tokens are date/time ("Mon Dec 14 12:00:00 2026"), preceding token is size, preceding is attrs
		sizeIdx := len(fields) - 6
		attrIdx := sizeIdx - 1
		if attrIdx < 1 {
			continue
		}
		sizeVal, err := strconv.ParseInt(fields[sizeIdx], 10, 64)
		if err != nil {
			continue
		}
		attrs := fields[attrIdx]
		name := strings.Join(fields[:attrIdx], " ")
		if name == "." || name == ".." || name == "" {
			continue
		}
		isDir := strings.Contains(attrs, "D")
		fullPath := path.Join(basePath, name)
		entries = append(entries, NetFSEntry{Name: name, Path: fullPath, IsDir: isDir, Size: sizeVal})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

// ==================== Native Pure-Go NFSv3 / ONC-RPC Client (RFC 1813 + RFC 1831) ====================

func xdrWriteUint32(b *bytes.Buffer, v uint32) {
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], v)
	b.Write(tmp[:])
}

func xdrWriteOpaque(b *bytes.Buffer, data []byte) {
	xdrWriteUint32(b, uint32(len(data)))
	b.Write(data)
	if pad := (4 - len(data)%4) % 4; pad > 0 {
		b.Write(make([]byte, pad))
	}
}

func xdrWriteString(b *bytes.Buffer, s string) { xdrWriteOpaque(b, []byte(s)) }

func xdrReadUint32(r *bytes.Reader) (uint32, error) {
	var tmp [4]byte
	if _, err := io.ReadFull(r, tmp[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(tmp[:]), nil
}

func xdrReadUint64(r *bytes.Reader) (uint64, error) {
	var tmp [8]byte
	if _, err := io.ReadFull(r, tmp[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(tmp[:]), nil
}

func xdrReadOpaque(r *bytes.Reader) ([]byte, error) {
	n, err := xdrReadUint32(r)
	if err != nil {
		return nil, err
	}
	if n > 8<<20 {
		return nil, fmt.Errorf("xdr opaque too large: %d", n)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	if pad := (4 - int(n)%4) % 4; pad > 0 {
		_, _ = io.CopyN(io.Discard, r, int64(pad))
	}
	return data, nil
}

func xdrSkipPostOpAttr(r *bytes.Reader) (uint32, uint64, error) {
	hasAttr, err := xdrReadUint32(r)
	if err != nil || hasAttr == 0 {
		return 0, 0, err
	}
	// fattr3 is 84 bytes: type(4), mode(4), nlink(4), uid(4), gid(4), size(8), used(8), rdev(8), fsid(8), fileid(8), atime(8), mtime(8), ctime(8)
	ftype, err := xdrReadUint32(r)
	if err != nil {
		return 0, 0, err
	}
	_, _ = io.CopyN(io.Discard, r, 16) // mode, nlink, uid, gid
	size, err := xdrReadUint64(r)
	if err != nil {
		return 0, 0, err
	}
	_, _ = io.CopyN(io.Discard, r, 56) // remaining fattr3 fields
	return ftype, size, nil
}

func oncRPCCall(ctx context.Context, dial func(context.Context, string, int) (net.Conn, error), host string, port int, prog, vers, proc uint32, args []byte) ([]byte, error) {
	conn, err := dial(ctx, host, port)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))

	var msg bytes.Buffer
	xid := uint32(time.Now().UnixNano() & 0x7fffffff)
	xdrWriteUint32(&msg, xid)
	xdrWriteUint32(&msg, 0) // CALL
	xdrWriteUint32(&msg, 2) // RPC version 2
	xdrWriteUint32(&msg, prog)
	xdrWriteUint32(&msg, vers)
	xdrWriteUint32(&msg, proc)
	// AUTH_UNIX (flavor 1) with uid=0/gid=0
	var auth bytes.Buffer
	xdrWriteUint32(&auth, uint32(time.Now().Unix()))
	xdrWriteString(&auth, "wasmany")
	xdrWriteUint32(&auth, 0)
	xdrWriteUint32(&auth, 0)
	xdrWriteUint32(&auth, 0)
	xdrWriteUint32(&msg, 1) // AUTH_UNIX
	xdrWriteOpaque(&msg, auth.Bytes())
	xdrWriteUint32(&msg, 0) // AUTH_NONE verifier
	xdrWriteUint32(&msg, 0)
	msg.Write(args)

	payload := msg.Bytes()
	var frame bytes.Buffer
	xdrWriteUint32(&frame, 0x80000000|uint32(len(payload)))
	frame.Write(payload)
	if _, err := conn.Write(frame.Bytes()); err != nil {
		return nil, err
	}

	// Read fragmented TCP record marking reply
	var reply bytes.Buffer
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return nil, err
		}
		mark := binary.BigEndian.Uint32(hdr[:])
		last := (mark & 0x80000000) != 0
		fragLen := int(mark & 0x7fffffff)
		if fragLen > 16<<20 {
			return nil, fmt.Errorf("rpc reply too large: %d", fragLen)
		}
		if _, err := io.CopyN(&reply, conn, int64(fragLen)); err != nil {
			return nil, err
		}
		if last {
			break
		}
	}

	rr := bytes.NewReader(reply.Bytes())
	_, _ = xdrReadUint32(rr) // xid
	mtype, err := xdrReadUint32(rr)
	if err != nil || mtype != 1 {
		return nil, errors.New("invalid ONC-RPC reply")
	}
	rstat, err := xdrReadUint32(rr)
	if err != nil || rstat != 0 {
		return nil, fmt.Errorf("ONC-RPC call rejected (stat=%d)", rstat)
	}
	_, _ = xdrReadUint32(rr) // verf flavor
	_, _ = xdrReadOpaque(rr) // verf body
	astat, err := xdrReadUint32(rr)
	if err != nil || astat != 0 {
		return nil, fmt.Errorf("ONC-RPC accept error (stat=%d)", astat)
	}
	rem, _ := io.ReadAll(rr)
	return rem, nil
}

func (m *NetFSManager) nfsMountRootFH(ctx context.Context, cfg NetMountConfig) ([]byte, error) {
	mountPort := cfg.MountPort
	if mountPort <= 0 {
		// Query Portmapper (prog=100000, vers=2, proc=3 GETPORT) for MOUNTv3 (100005, vers=3, proto=6 TCP)
		var pmArgs bytes.Buffer
		xdrWriteUint32(&pmArgs, 100005)
		xdrWriteUint32(&pmArgs, 3)
		xdrWriteUint32(&pmArgs, 6)
		xdrWriteUint32(&pmArgs, 0)
		if out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, 111, 100000, 2, 3, pmArgs.Bytes()); err == nil && len(out) >= 4 {
			if p := int(binary.BigEndian.Uint32(out[:4])); p > 0 {
				mountPort = p
			}
		}
	}
	if mountPort <= 0 {
		mountPort = cfg.Port
	}
	var mntArgs bytes.Buffer
	xdrWriteString(&mntArgs, cfg.Share)
	out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, mountPort, 100005, 3, 1, mntArgs.Bytes())
	if err != nil {
		return nil, err
	}
	rr := bytes.NewReader(out)
	st, err := xdrReadUint32(rr)
	if err != nil {
		return nil, err
	}
	if st != 0 {
		return nil, fmt.Errorf("NFS MOUNT %q failed (status=%d)", cfg.Share, st)
	}
	return xdrReadOpaque(rr)
}

func (m *NetFSManager) nfsLookupPath(ctx context.Context, cfg NetMountConfig, rootFH []byte, relPath string) ([]byte, error) {
	clean := normalizeMountPath(relPath)
	if clean == "/" {
		return rootFH, nil
	}
	fh := rootFH
	for _, seg := range strings.Split(strings.TrimPrefix(clean, "/"), "/") {
		if seg == "" {
			continue
		}
		var args bytes.Buffer
		xdrWriteOpaque(&args, fh)
		xdrWriteString(&args, seg)
		out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 3, args.Bytes())
		if err != nil {
			return nil, err
		}
		rr := bytes.NewReader(out)
		st, err := xdrReadUint32(rr)
		if err != nil || st != 0 {
			return nil, fmt.Errorf("NFS LOOKUP %q failed (status=%d)", seg, st)
		}
		fh, err = xdrReadOpaque(rr)
		if err != nil {
			return nil, err
		}
	}
	return fh, nil
}

func (m *NetFSManager) nfsListDir(ctx context.Context, cfg NetMountConfig, dirPath string) ([]NetFSEntry, error) {
	rootFH, err := m.nfsMountRootFH(ctx, cfg)
	if err != nil {
		return nil, err
	}
	dirFH, err := m.nfsLookupPath(ctx, cfg, rootFH, dirPath)
	if err != nil {
		return nil, err
	}
	var args bytes.Buffer
	xdrWriteOpaque(&args, dirFH)
	xdrWriteUint32(&args, 0) // cookie hi
	xdrWriteUint32(&args, 0) // cookie lo
	args.Write(make([]byte, 8)) // cookieverf
	xdrWriteUint32(&args, 32768) // dircount
	xdrWriteUint32(&args, 65536) // maxcount
	out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 17, args.Bytes()) // READDIRPLUS
	if err != nil {
		return nil, err
	}
	rr := bytes.NewReader(out)
	st, err := xdrReadUint32(rr)
	if err != nil || st != 0 {
		return nil, fmt.Errorf("NFS READDIRPLUS failed (status=%d)", st)
	}
	_, _, _ = xdrSkipPostOpAttr(rr)
	_, _ = io.CopyN(io.Discard, rr, 8) // cookieverf

	base := normalizeMountPath(dirPath)
	var entries []NetFSEntry
	for {
		hasNext, err := xdrReadUint32(rr)
		if err != nil || hasNext == 0 {
			break
		}
		_, _ = xdrReadUint64(rr) // fileid
		nameBytes, err := xdrReadOpaque(rr)
		if err != nil {
			break
		}
		_, _ = xdrReadUint64(rr) // cookie
		ftype, size, _ := xdrSkipPostOpAttr(rr)
		hasFH, _ := xdrReadUint32(rr)
		if hasFH != 0 {
			_, _ = xdrReadOpaque(rr)
		}
		name := string(nameBytes)
		if name == "." || name == ".." || name == "" {
			continue
		}
		entries = append(entries, NetFSEntry{
			Name:  name,
			Path:  path.Join(base, name),
			IsDir: ftype == 2, // NF3DIR
			Size:  int64(size),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

func (m *NetFSManager) nfsReadFile(ctx context.Context, cfg NetMountConfig, filePath string) ([]byte, error) {
	rootFH, err := m.nfsMountRootFH(ctx, cfg)
	if err != nil {
		return nil, err
	}
	fh, err := m.nfsLookupPath(ctx, cfg, rootFH, filePath)
	if err != nil {
		return nil, err
	}
	var full bytes.Buffer
	var offset uint64
	for offset < 32<<20 {
		var args bytes.Buffer
		xdrWriteOpaque(&args, fh)
		var offBuf [8]byte
		binary.BigEndian.PutUint64(offBuf[:], offset)
		args.Write(offBuf[:])
		xdrWriteUint32(&args, 65536)
		out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 6, args.Bytes())
		if err != nil {
			return nil, err
		}
		rr := bytes.NewReader(out)
		st, err := xdrReadUint32(rr)
		if err != nil || st != 0 {
			return nil, fmt.Errorf("NFS READ failed (status=%d)", st)
		}
		_, _, _ = xdrSkipPostOpAttr(rr)
		_, _ = xdrReadUint32(rr) // count
		eof, _ := xdrReadUint32(rr)
		chunk, err := xdrReadOpaque(rr)
		if err != nil {
			return nil, err
		}
		full.Write(chunk)
		offset += uint64(len(chunk))
		if eof != 0 || len(chunk) == 0 {
			break
		}
	}
	return full.Bytes(), nil
}

// ==================== High-Level Operations & HTTP Routes ====================

func (m *NetFSManager) TestMount(ctx context.Context, cfg NetMountConfig) NetFSTestResult {
	proto := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	port := cfg.Port
	if port <= 0 {
		if proto == "smb" {
			port = 445
		} else {
			port = 2049
		}
	}
	res := NetFSTestResult{
		Protocol: proto,
		Target:   net.JoinHostPort(cfg.Host, strconv.Itoa(port)),
	}
	t0 := time.Now()
	if proto == "smb" {
		dialect, dur, err := probeSMB2Dialect(ctx, m.dialHost, cfg.Host, port)
		res.RttMs = dur.Milliseconds()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.OK = true
		res.Detail = fmt.Sprintf("%s reachable (smbclient=%v)", dialect, m.smbclientBin != "")
		return res
	}
	if proto == "nfs" {
		// NFSv3 NULL probe (proc 0) + optional MOUNT check
		_, err := oncRPCCall(ctx, m.dialHost, cfg.Host, port, 100003, 3, 0, nil)
		res.RttMs = time.Since(t0).Milliseconds()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.OK = true
		res.Detail = "NFSv3 RPC NULL OK"
		if cfg.Share != "" {
			if _, merr := m.nfsMountRootFH(ctx, cfg); merr == nil {
				res.Detail = fmt.Sprintf("NFSv3 MOUNT %s OK", cfg.Share)
			} else {
				res.Detail = fmt.Sprintf("NFSv3 RPC OK (mount check: %v)", merr)
			}
		}
		return res
	}
	res.Error = "unsupported protocol: " + proto
	return res
}

func (m *NetFSManager) List(ctx context.Context, id, p string) ([]NetFSEntry, error) {
	cfg, ok := m.getMount(id)
	if !ok {
		return nil, fmt.Errorf("mount %q not found", id)
	}
	clean := normalizeMountPath(p)
	if cfg.Protocol == "nfs" {
		return m.nfsListDir(ctx, cfg, clean)
	}
	rel := smbEscapePath(clean)
	cmd := "ls"
	if rel != "" {
		cmd = fmt.Sprintf(`cd "%s"; ls`, rel)
	}
	out, err := m.runSMBClient(ctx, cfg, cmd)
	if err != nil {
		return nil, err
	}
	return parseSMBDirOutput(out, clean), nil
}

func (m *NetFSManager) Read(ctx context.Context, id, p string) ([]byte, error) {
	cfg, ok := m.getMount(id)
	if !ok {
		return nil, fmt.Errorf("mount %q not found", id)
	}
	clean := normalizeMountPath(p)
	if cfg.Protocol == "nfs" {
		return m.nfsReadFile(ctx, cfg, clean)
	}
	tmp, err := os.CreateTemp("", "wasmany-smb-read-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	rel := smbEscapePath(clean)
	if _, err := m.runSMBClient(ctx, cfg, fmt.Sprintf(`get "%s" "%s"`, rel, tmpPath)); err != nil {
		return nil, err
	}
	return os.ReadFile(tmpPath)
}

func (m *NetFSManager) Write(ctx context.Context, id, p string, data []byte) error {
	cfg, ok := m.getMount(id)
	if !ok {
		return fmt.Errorf("mount %q not found", id)
	}
	if cfg.ReadOnly {
		return errors.New("mount is read-only")
	}
	clean := normalizeMountPath(p)
	if cfg.Protocol == "smb" {
		tmp, err := os.CreateTemp("", "wasmany-smb-write-*")
		if err != nil {
			return err
		}
		tmpPath := tmp.Name()
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return err
		}
		_ = tmp.Close()
		defer os.Remove(tmpPath)
		rel := smbEscapePath(clean)
		_, err = m.runSMBClient(ctx, cfg, fmt.Sprintf(`put "%s" "%s"`, tmpPath, rel))
		return err
	}
	// NFSv3 CREATE + WRITE
	rootFH, err := m.nfsMountRootFH(ctx, cfg)
	if err != nil {
		return err
	}
	parentFH, err := m.nfsLookupPath(ctx, cfg, rootFH, path.Dir(clean))
	if err != nil {
		return err
	}
	var cr bytes.Buffer
	xdrWriteOpaque(&cr, parentFH)
	xdrWriteString(&cr, path.Base(clean))
	xdrWriteUint32(&cr, 0) // UNCHECKED
	// sattr3: mode=0644, rest unset
	xdrWriteUint32(&cr, 1)
	xdrWriteUint32(&cr, 0644)
	for i := 0; i < 5; i++ {
		xdrWriteUint32(&cr, 0)
	}
	out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 8, cr.Bytes())
	if err != nil {
		return err
	}
	rr := bytes.NewReader(out)
	st, err := xdrReadUint32(rr)
	if err != nil || st != 0 {
		return fmt.Errorf("NFS CREATE failed (status=%d)", st)
	}
	hasFH, _ := xdrReadUint32(rr)
	if hasFH == 0 {
		return errors.New("NFS CREATE returned no file handle")
	}
	fh, err := xdrReadOpaque(rr)
	if err != nil {
		return err
	}
	var wr bytes.Buffer
	xdrWriteOpaque(&wr, fh)
	wr.Write(make([]byte, 8)) // offset 0
	xdrWriteUint32(&wr, uint32(len(data)))
	xdrWriteUint32(&wr, 2) // FILE_SYNC
	xdrWriteOpaque(&wr, data)
	wout, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 7, wr.Bytes())
	if err != nil {
		return err
	}
	wst, err := xdrReadUint32(bytes.NewReader(wout))
	if err != nil || wst != 0 {
		return fmt.Errorf("NFS WRITE failed (status=%d)", wst)
	}
	return nil
}

func (m *NetFSManager) Mkdir(ctx context.Context, id, p string) error {
	cfg, ok := m.getMount(id)
	if !ok {
		return fmt.Errorf("mount %q not found", id)
	}
	if cfg.ReadOnly {
		return errors.New("mount is read-only")
	}
	clean := normalizeMountPath(p)
	if cfg.Protocol == "smb" {
		_, err := m.runSMBClient(ctx, cfg, fmt.Sprintf(`mkdir "%s"`, smbEscapePath(clean)))
		return err
	}
	rootFH, err := m.nfsMountRootFH(ctx, cfg)
	if err != nil {
		return err
	}
	parentFH, err := m.nfsLookupPath(ctx, cfg, rootFH, path.Dir(clean))
	if err != nil {
		return err
	}
	var mk bytes.Buffer
	xdrWriteOpaque(&mk, parentFH)
	xdrWriteString(&mk, path.Base(clean))
	xdrWriteUint32(&mk, 1)
	xdrWriteUint32(&mk, 0755)
	for i := 0; i < 5; i++ {
		xdrWriteUint32(&mk, 0)
	}
	out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 9, mk.Bytes())
	if err != nil {
		return err
	}
	st, err := xdrReadUint32(bytes.NewReader(out))
	if err != nil || st != 0 {
		return fmt.Errorf("NFS MKDIR failed (status=%d)", st)
	}
	return nil
}

func (m *NetFSManager) Delete(ctx context.Context, id, p string) error {
	cfg, ok := m.getMount(id)
	if !ok {
		return fmt.Errorf("mount %q not found", id)
	}
	if cfg.ReadOnly {
		return errors.New("mount is read-only")
	}
	clean := normalizeMountPath(p)
	if cfg.Protocol == "smb" {
		rel := smbEscapePath(clean)
		if _, err := m.runSMBClient(ctx, cfg, fmt.Sprintf(`del "%s"`, rel)); err != nil {
			_, err2 := m.runSMBClient(ctx, cfg, fmt.Sprintf(`rmdir "%s"`, rel))
			return err2
		}
		return nil
	}
	rootFH, err := m.nfsMountRootFH(ctx, cfg)
	if err != nil {
		return err
	}
	parentFH, err := m.nfsLookupPath(ctx, cfg, rootFH, path.Dir(clean))
	if err != nil {
		return err
	}
	var rm bytes.Buffer
	xdrWriteOpaque(&rm, parentFH)
	xdrWriteString(&rm, path.Base(clean))
	out, err := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 12, rm.Bytes())
	if err == nil {
		if st, _ := xdrReadUint32(bytes.NewReader(out)); st == 0 {
			return nil
		}
	}
	// Try RMDIR (proc 13)
	out2, err2 := oncRPCCall(ctx, m.dialHost, cfg.Host, cfg.Port, 100003, 3, 13, rm.Bytes())
	if err2 != nil {
		return err2
	}
	st2, _ := xdrReadUint32(bytes.NewReader(out2))
	if st2 != 0 {
		return fmt.Errorf("NFS REMOVE/RMDIR failed (status=%d)", st2)
	}
	return nil
}

func (m *NetFSManager) RegisterRoutes(mux *http.ServeMux, auth *AuthManager, setCORS func(http.ResponseWriter, *http.Request) bool) {
	authorize := func(w http.ResponseWriter, r *http.Request) bool {
		if auth != nil {
			if _, status, msg := auth.AuthorizeRelay(r); status != 0 {
				http.Error(w, msg, status)
				return false
			}
		}
		return true
	}

	mux.HandleFunc("/api/netfs/mounts", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mounts":         m.ListMounts(),
				"hasSmbclient":   m.smbclientBin != "",
				"hasNativeNfsV3": true,
			})
		case http.MethodPost:
			var cfg NetMountConfig
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&cfg); err != nil {
				http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
				return
			}
			saved, err := m.AddMount(cfg)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if saved.Password != "" {
				saved.Password = "********"
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(saved)
		case http.MethodDelete:
			id := strings.TrimSpace(r.URL.Query().Get("id"))
			if id == "" {
				http.Error(w, "id required", http.StatusBadRequest)
				return
			}
			m.RemoveMount(id)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/netfs/test", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var cfg NetMountConfig
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&cfg); err != nil {
			http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
			return
		}
		res := m.TestMount(r.Context(), cfg)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("/api/netfs/list", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		id := r.URL.Query().Get("id")
		p := r.URL.Query().Get("path")
		entries, err := m.List(r.Context(), id, p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"entries": entries})
	})

	mux.HandleFunc("/api/netfs/read", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		id := r.URL.Query().Get("id")
		p := r.URL.Query().Get("path")
		data, err := m.Read(r.Context(), id, p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if ct := contentTypeForExt(strings.ToLower(filepath.Ext(p))); ct != "" {
			w.Header().Set("Content-Type", ct)
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	mux.HandleFunc("/api/netfs/write", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := r.URL.Query().Get("id")
		p := r.URL.Query().Get("path")
		data, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := m.Write(r.Context(), id, p, data); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/netfs/mkdir", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := r.URL.Query().Get("id")
		p := r.URL.Query().Get("path")
		if err := m.Mkdir(r.Context(), id, p); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/netfs/delete", func(w http.ResponseWriter, r *http.Request) {
		if setCORS(w, r) {
			return
		}
		if !authorize(w, r) {
			return
		}
		if r.Method != http.MethodDelete && r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := r.URL.Query().Get("id")
		p := r.URL.Query().Get("path")
		if err := m.Delete(r.Context(), id, p); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
}
