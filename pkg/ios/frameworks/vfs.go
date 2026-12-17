package frameworks

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"
)

type VFSEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int    `json:"size"`
}

// VFS provides an iOS app sandbox filesystem.
// When HostRoot != "", files are backed on disk under HostRoot (so native C libsqlite3 sees them too).
// When HostRoot == "" (e.g. js/wasm), files live purely in memory.
type VFS struct {
	mu        sync.RWMutex
	HomeDir   string // e.g. "/var/mobile/Containers/Data/Application/WASMANY"
	BundleDir string // e.g. "/var/containers/Bundle/Application/WASMANY/App.app"
	HostRoot  string // optional host OS root dir for native CLI
	Files     map[string][]byte
	Dirs      map[string]bool
	InfoPlist map[string]string
	OnChange  func(op, path string, data []byte)
}

func NewVFS(hostRoot string) *VFS {
	v := &VFS{
		HomeDir:   "/var/mobile/Containers/Data/Application/WASMANY",
		BundleDir: "/var/containers/Bundle/Application/WASMANY/App.app",
		HostRoot:  hostRoot,
		Files:     make(map[string][]byte),
		Dirs:      make(map[string]bool),
		InfoPlist: make(map[string]string),
	}
	for _, d := range []string{
		"/",
		v.HomeDir,
		v.HomeDir + "/Documents",
		v.HomeDir + "/Documents/Downloads",
		v.HomeDir + "/Library",
		v.HomeDir + "/Library/Caches",
		v.HomeDir + "/Library/Preferences",
		v.HomeDir + "/tmp",
		v.BundleDir,
	} {
		v.MkdirAll(d)
	}
	return v
}

// MountIPA extracts Payload/*.app/* from an .ipa zip into BundleDir and returns the main Mach-O bytes & executable name.
func (v *VFS) MountIPA(ipaBytes []byte) (machoBytes []byte, execName string, err error) {
	zr, err := zip.NewReader(bytes.NewReader(ipaBytes), int64(len(ipaBytes)))
	if err != nil {
		return nil, "", err
	}
	var appPrefix string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "Payload/") && strings.Contains(f.Name, ".app/") {
			idx := strings.Index(f.Name, ".app/")
			appPrefix = f.Name[:idx+5]
			break
		}
	}
	if appPrefix == "" {
		return nil, "", os.ErrNotExist
	}
	// Derive fallback app name from Payload/<AppName>.app/
	appDirName := strings.TrimSuffix(strings.TrimPrefix(appPrefix, "Payload/"), "/")
	execName = strings.TrimSuffix(appDirName, ".app")

	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, appPrefix) {
			continue
		}
		rel := strings.TrimPrefix(f.Name, appPrefix)
		if rel == "" {
			continue
		}
		guestPath := path.Join(v.BundleDir, rel)
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			v.MkdirAll(guestPath)
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(rc)
		_ = rc.Close()
		b := buf.Bytes()
		v.WriteFile(guestPath, b)
		if rel == "Info.plist" {
			for k, val := range parseInfoPlistStrings(b) {
				v.InfoPlist[k] = val
			}
		}
	}
	if cfExec := v.InfoPlist["CFBundleExecutable"]; cfExec != "" {
		execName = cfExec
	}
	if b, ok := v.Files[path.Join(v.BundleDir, execName)]; ok {
		machoBytes = b
	} else if fallback := strings.TrimSuffix(appDirName, ".app"); fallback != execName {
		if b, ok := v.Files[path.Join(v.BundleDir, fallback)]; ok {
			machoBytes = b
			execName = fallback
		}
	}
	return machoBytes, execName, nil
}

// parseInfoPlistStrings extracts top-level string key/value pairs from XML or Apple binary (bplist00) Info.plist.
func parseInfoPlistStrings(data []byte) map[string]string {
	out := make(map[string]string)
	if len(data) >= 8 && string(data[:8]) == "bplist00" {
		parseBPlist00Dict(data, out)
		return out
	}
	// XML plist
	dec := xml.NewDecoder(bytes.NewReader(data))
	var curKey string
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "dict" {
				depth++
			} else if depth == 1 && t.Name.Local == "key" {
				var k string
				if dec.DecodeElement(&k, &t) == nil {
					curKey = k
				}
			} else if depth == 1 && curKey != "" {
				if t.Name.Local == "string" {
					var val string
					if dec.DecodeElement(&val, &t) == nil {
						out[curKey] = val
					}
				}
				curKey = ""
			}
		case xml.EndElement:
			if t.Name.Local == "dict" && depth > 0 {
				depth--
			}
		}
	}
	return out
}

func parseBPlist00Dict(data []byte, out map[string]string) {
	if len(data) < 40 {
		return
	}
	trailer := data[len(data)-32:]
	offSize := int(trailer[6])
	refSize := int(trailer[7])
	numObjects := binary.BigEndian.Uint64(trailer[8:16])
	topObject := binary.BigEndian.Uint64(trailer[16:24])
	offTableStart := binary.BigEndian.Uint64(trailer[24:32])
	if offSize < 1 || offSize > 8 || refSize < 1 || refSize > 8 || numObjects == 0 || topObject >= numObjects {
		return
	}
	if offTableStart+numObjects*uint64(offSize) > uint64(len(data)-32) {
		return
	}
	readBE := func(p []byte) uint64 {
		var v uint64
		for _, b := range p {
			v = (v << 8) | uint64(b)
		}
		return v
	}
	objOffset := func(idx uint64) (uint64, bool) {
		if idx >= numObjects {
			return 0, false
		}
		pos := offTableStart + idx*uint64(offSize)
		off := readBE(data[pos : pos+uint64(offSize)])
		return off, off < offTableStart
	}
	readIntLen := func(off uint64, low byte) (uint64, uint64, bool) {
		if low != 0x0f {
			return uint64(low), off + 1, true
		}
		if off+1 >= offTableStart {
			return 0, 0, false
		}
		m := data[off+1]
		if (m & 0xf0) != 0x10 {
			return 0, 0, false
		}
		nb := uint64(1) << (m & 0x0f)
		if nb > 8 || off+2+nb > offTableStart {
			return 0, 0, false
		}
		return readBE(data[off+2 : off+2+nb]), off + 2 + nb, true
	}
	readString := func(idx uint64) (string, bool) {
		off, ok := objOffset(idx)
		if !ok {
			return "", false
		}
		marker := data[off]
		hi, lo := marker&0xf0, marker&0x0f
		n, start, ok := readIntLen(off, lo)
		if !ok {
			return "", false
		}
		if hi == 0x50 { // ASCII string
			if start+n > offTableStart {
				return "", false
			}
			return string(data[start : start+n]), true
		}
		if hi == 0x60 { // UTF-16BE string
			if start+n*2 > offTableStart {
				return "", false
			}
			u16 := make([]uint16, n)
			for i := uint64(0); i < n; i++ {
				u16[i] = binary.BigEndian.Uint16(data[start+i*2 : start+i*2+2])
			}
			return string(utf16.Decode(u16)), true
		}
		return "", false
	}
	topOff, ok := objOffset(topObject)
	if !ok {
		return
	}
	marker := data[topOff]
	if (marker & 0xf0) != 0xd0 {
		return
	}
	count, start, ok := readIntLen(topOff, marker&0x0f)
	if !ok || start+count*2*uint64(refSize) > offTableStart {
		return
	}
	for i := uint64(0); i < count; i++ {
		kPos := start + i*uint64(refSize)
		vPos := start + (count+i)*uint64(refSize)
		kIdx := readBE(data[kPos : kPos+uint64(refSize)])
		vIdx := readBE(data[vPos : vPos+uint64(refSize)])
		if k, ok := readString(kIdx); ok {
			if val, ok := readString(vIdx); ok {
				out[k] = val
			}
		}
	}
}

func (v *VFS) clean(p string) string {
	if p == "" {
		return "/"
	}
	p = strings.TrimPrefix(p, "file://")
	if !strings.HasPrefix(p, "/") {
		p = path.Join(v.HomeDir, p)
	}
	return path.Clean(p)
}

func (v *VFS) HostPath(guestPath string) string {
	c := v.clean(guestPath)
	if v.HostRoot == "" {
		return c
	}
	return filepath.Join(v.HostRoot, filepath.FromSlash(strings.TrimPrefix(c, "/")))
}

func (v *VFS) MkdirAll(guestPath string) {
	c := v.clean(guestPath)
	parts := strings.Split(strings.TrimPrefix(c, "/"), "/")
	cur := ""
	v.mu.Lock()
	v.Dirs["/"] = true
	for _, part := range parts {
		if part == "" {
			continue
		}
		cur += "/" + part
		v.Dirs[cur] = true
	}
	v.mu.Unlock()
	if v.HostRoot != "" {
		_ = os.MkdirAll(v.HostPath(c), 0755)
	}
}

func (v *VFS) WriteFile(guestPath string, data []byte) {
	v.writeFileInternal(guestPath, data, true)
}

func (v *VFS) WriteFileSilent(guestPath string, data []byte) {
	v.writeFileInternal(guestPath, data, false)
}

func (v *VFS) writeFileInternal(guestPath string, data []byte, notify bool) {
	c := v.clean(guestPath)
	v.MkdirAll(path.Dir(c))
	cp := make([]byte, len(data))
	copy(cp, data)
	v.mu.Lock()
	v.Files[c] = cp
	cb := v.OnChange
	v.mu.Unlock()
	if v.HostRoot != "" {
		hp := v.HostPath(c)
		_ = os.MkdirAll(filepath.Dir(hp), 0755)
		_ = os.WriteFile(hp, cp, 0644)
	}
	if notify && cb != nil {
		cb("write", c, cp)
	}
}

// SnapshotFiles returns a consistent shallow copy of the VFS file map.
func (v *VFS) SnapshotFiles() map[string][]byte {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make(map[string][]byte, len(v.Files))
	for p, d := range v.Files {
		out[p] = d
	}
	return out
}

func (v *VFS) ReadFile(guestPath string) ([]byte, bool) {
	c := v.clean(guestPath)
	if v.HostRoot != "" {
		if b, err := os.ReadFile(v.HostPath(c)); err == nil {
			return b, true
		}
	}
	v.mu.RLock()
	b, ok := v.Files[c]
	if !ok {
		v.mu.RUnlock()
		return nil, false
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	v.mu.RUnlock()
	return cp, true
}

func (v *VFS) Exists(guestPath string) (exists bool, isDir bool) {
	c := v.clean(guestPath)
	if v.HostRoot != "" {
		if fi, err := os.Stat(v.HostPath(c)); err == nil {
			return true, fi.IsDir()
		}
	}
	v.mu.RLock()
	_, isFile := v.Files[c]
	isD := v.Dirs[c]
	v.mu.RUnlock()
	if isFile {
		return true, false
	}
	if isD {
		return true, true
	}
	return false, false
}

func (v *VFS) Remove(guestPath string) bool {
	return v.removeInternal(guestPath, true)
}

func (v *VFS) RemoveSilent(guestPath string) bool {
	return v.removeInternal(guestPath, false)
}

func (v *VFS) removeInternal(guestPath string, notify bool) bool {
	c := v.clean(guestPath)
	v.mu.Lock()
	_, existed := v.Files[c]
	delete(v.Files, c)
	if v.Dirs[c] {
		existed = true
		delete(v.Dirs, c)
		prefix := c + "/"
		for k := range v.Files {
			if strings.HasPrefix(k, prefix) {
				delete(v.Files, k)
			}
		}
		for k := range v.Dirs {
			if strings.HasPrefix(k, prefix) {
				delete(v.Dirs, k)
			}
		}
	}
	cb := v.OnChange
	v.mu.Unlock()
	if v.HostRoot != "" {
		_ = os.RemoveAll(v.HostPath(c))
	}
	if notify && existed && cb != nil {
		cb("remove", c, nil)
	}
	return true
}

func (v *VFS) ListEntries(guestPath string) []VFSEntry {
	c := v.clean(guestPath)
	prefix := c
	if prefix != "/" {
		prefix += "/"
	}
	entries := make(map[string]VFSEntry)
	v.mu.RLock()
	for k, data := range v.Files {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			if rest == "" {
				continue
			}
			if idx := strings.IndexByte(rest, '/'); idx >= 0 {
				name := rest[:idx]
				if _, ok := entries[name]; !ok {
					entries[name] = VFSEntry{Name: name, Path: prefix + name, IsDir: true}
				}
			} else {
				entries[rest] = VFSEntry{Name: rest, Path: k, IsDir: false, Size: len(data)}
			}
		}
	}
	for k := range v.Dirs {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			if rest == "" {
				continue
			}
			name := rest
			if idx := strings.IndexByte(rest, '/'); idx >= 0 {
				name = rest[:idx]
			}
			entries[name] = VFSEntry{Name: name, Path: prefix + name, IsDir: true}
		}
	}
	v.mu.RUnlock()
	out := make([]VFSEntry, 0, len(entries))
	for _, ent := range entries {
		out = append(out, ent)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (v *VFS) ListDir(guestPath string) []string {
	c := v.clean(guestPath)
	seen := map[string]bool{}
	if v.HostRoot != "" {
		if entries, err := os.ReadDir(v.HostPath(c)); err == nil {
			for _, e := range entries {
				seen[e.Name()] = true
			}
		}
	}
	prefix := c
	if prefix != "/" {
		prefix += "/"
	}
	for f := range v.Files {
		if strings.HasPrefix(f, prefix) {
			rest := strings.TrimPrefix(f, prefix)
			if !strings.Contains(rest, "/") && rest != "" {
				seen[rest] = true
			}
		}
	}
	for d := range v.Dirs {
		if strings.HasPrefix(d, prefix) {
			rest := strings.TrimPrefix(d, prefix)
			if !strings.Contains(rest, "/") && rest != "" {
				seen[rest] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	return out
}
