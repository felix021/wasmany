package frameworks

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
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
const maxEagerIPAFileBytes = 256 << 10

type VFS struct {
	mu        sync.RWMutex
	changeMu  sync.Mutex
	HomeDir   string // e.g. "/var/mobile/Containers/Data/Application/WASMANY"
	BundleDir string // e.g. "/var/containers/Bundle/Application/WASMANY/App.app"
	HostRoot  string // optional host OS root dir for native CLI
	Files     map[string][]byte
	lazyFiles map[string]func() ([]byte, error)
	lazySizes map[string]int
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
		lazyFiles: make(map[string]func() ([]byte, error)),
		lazySizes: make(map[string]int),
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
		v.MkdirAllSilent(d)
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
	// Derive fallback app name from Payload/<AppName>.app/ and parse Info.plist first
	appDirName := strings.TrimSuffix(strings.TrimPrefix(appPrefix, "Payload/"), "/")
	fallbackExec := strings.TrimSuffix(appDirName, ".app")
	execName = fallbackExec

	readZipEntry := func(zf *zip.File, rel string) ([]byte, error) {
		rc, err := zf.Open()
		if err != nil {
			return nil, fmt.Errorf("open IPA entry %q: %w", rel, err)
		}
		var buf bytes.Buffer
		buf.Grow(int(min(zf.UncompressedSize64, 16<<20)) + bytes.MinRead)
		_, err = buf.ReadFrom(rc)
		_ = rc.Close()
		if err != nil {
			return nil, fmt.Errorf("read IPA entry %q: %w", rel, err)
		}
		return buf.Bytes(), nil
	}

	for _, f := range zr.File {
		if f.Name == appPrefix+"Info.plist" {
			b, err := readZipEntry(f, "Info.plist")
			if err != nil {
				return nil, "", err
			}
			for k, val := range parseInfoPlistStrings(b) {
				v.InfoPlist[k] = val
			}
			if cfExec := v.InfoPlist["CFBundleExecutable"]; cfExec != "" {
				execName = cfExec
			}
			break
		}
	}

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
			v.MkdirAllSilent(guestPath)
			continue
		}
		eager := rel == "Info.plist" || rel == execName || rel == fallbackExec ||
			(f.UncompressedSize64 <= maxEagerIPAFileBytes && !strings.HasPrefix(rel, "PlugIns/"))
		if eager {
			b, err := readZipEntry(f, rel)
			if err != nil {
				return nil, "", err
			}
			if err := v.storeFile(guestPath, b, fileWriteOptions{parents: true}); err != nil {
				return nil, "", fmt.Errorf("store IPA entry %q: %w", rel, err)
			}
			cleanEager := v.clean(guestPath)
			v.mu.Lock()
			delete(v.lazyFiles, cleanEager)
			delete(v.lazySizes, cleanEager)
			v.mu.Unlock()
			continue
		}
		const maxLazyEntryBytes = uint64(^uint(0) >> 1)
		if f.UncompressedSize64 > maxLazyEntryBytes {
			return nil, "", fmt.Errorf("IPA entry %q exceeds addressable size (%d)", rel, f.UncompressedSize64)
		}
		// Mount >256 KiB bundle resources, frameworks, and appex PlugIns lazily on demand
		// so 200-430 MB IPAs mount instantaneously without exhausting wasm32 linear memory.
		v.MkdirAllSilent(path.Dir(guestPath))
		zf := f
		zrel := rel
		cleanPath := v.clean(guestPath)
		v.mu.Lock()
		delete(v.Files, cleanPath)
		v.lazySizes[cleanPath] = int(zf.UncompressedSize64)
		v.lazyFiles[cleanPath] = sync.OnceValues(func() ([]byte, error) {
			return readZipEntry(zf, zrel)
		})
		v.mu.Unlock()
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
	b, err := v.readFile(guestPath)
	return b, err == nil
}

// StatSize returns the byte size of a regular file without decompressing lazy IPA entries.
func (v *VFS) StatSize(guestPath string) (int64, bool) {
	if guestPath == "" {
		return 0, false
	}
	c := v.clean(guestPath)
	if v.HostRoot != "" {
		if fi, err := os.Stat(v.HostPath(c)); err == nil && !fi.IsDir() {
			return fi.Size(), true
		}
	}
	v.mu.RLock()
	if b, ok := v.Files[c]; ok {
		v.mu.RUnlock()
		return int64(len(b)), true
	}
	if sz, ok := v.lazySizes[c]; ok {
		v.mu.RUnlock()
		return int64(sz), true
	}
	v.mu.RUnlock()
	return 0, false
}

func (v *VFS) materializeLazy(c string) ([]byte, bool, error) {
	v.mu.RLock()
	fn := v.lazyFiles[c]
	v.mu.RUnlock()
	if fn == nil {
		return nil, false, nil
	}
	b, err := fn()
	if err != nil {
		return nil, true, err
	}
	v.mu.Lock()
	// Only populate if not overwritten or removed concurrently.
	if _, stillLazy := v.lazyFiles[c]; stillLazy {
		if v.HostRoot != "" {
			hp := v.HostPath(c)
			if mkErr := os.MkdirAll(filepath.Dir(hp), 0755); mkErr != nil {
				v.mu.Unlock()
				return nil, true, mkErr
			}
			if wrErr := os.WriteFile(hp, b, 0644); wrErr != nil {
				v.mu.Unlock()
				return nil, true, wrErr
			}
		}
		v.Files[c] = b
		delete(v.lazyFiles, c)
		delete(v.lazySizes, c)
	} else if cur, ok := v.Files[c]; ok {
		b = cur
	} else {
		v.mu.Unlock()
		return nil, true, os.ErrNotExist
	}
	v.mu.Unlock()
	return b, true, nil
}

func (v *VFS) readFile(guestPath string) ([]byte, error) {
	if guestPath == "" {
		return nil, os.ErrInvalid
	}
	c := v.clean(guestPath)
	if v.HostRoot != "" {
		b, err := os.ReadFile(v.HostPath(c))
		if err == nil {
			return b, nil
		}
		if lb, hadLazy, lerr := v.materializeLazy(c); hadLazy {
			if lerr != nil {
				return nil, lerr
			}
			return bytes.Clone(lb), nil
		}
		return nil, err
	}
	v.mu.RLock()
	if b, ok := v.Files[c]; ok {
		v.mu.RUnlock()
		return bytes.Clone(b), nil
	}
	isDir := v.Dirs[c]
	hasLazy := v.lazyFiles[c] != nil
	v.mu.RUnlock()
	if hasLazy {
		b, _, err := v.materializeLazy(c)
		if err != nil {
			return nil, err
		}
		return bytes.Clone(b), nil
	}
	if isDir {
		return nil, errFileIsDirectory
	}
	return nil, os.ErrNotExist
}

func (v *VFS) Exists(guestPath string) (exists bool, isDir bool) {
	if guestPath == "" {
		return false, false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	isDir, err := v.fileType(v.clean(guestPath))
	return err == nil, isDir
}

func (v *VFS) ListEntries(guestPath string) []VFSEntry {
	c := v.clean(guestPath)
	if v.HostRoot != "" {
		children, err := os.ReadDir(v.HostPath(c))
		if err != nil {
			return nil
		}
		seen := make(map[string]VFSEntry, len(children))
		for _, child := range children {
			entry := VFSEntry{Name: child.Name(), Path: path.Join(c, child.Name()), IsDir: child.IsDir()}
			if !entry.IsDir {
				if info, err := child.Info(); err == nil {
					entry.Size = int(info.Size())
				}
			}
			seen[entry.Name] = entry
		}
		prefix := c
		if prefix != "/" {
			prefix += "/"
		}
		v.mu.RLock()
		for k, sz := range v.lazySizes {
			if rest, ok := strings.CutPrefix(k, prefix); ok && rest != "" && !strings.Contains(rest, "/") {
				if _, exists := seen[rest]; !exists {
					seen[rest] = VFSEntry{Name: rest, Path: k, IsDir: false, Size: sz}
				}
			}
		}
		v.mu.RUnlock()
		out := make([]VFSEntry, 0, len(seen))
		for _, ent := range seen {
			out = append(out, ent)
		}
		sortVFSEntries(out)
		return out
	}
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
	for k, sz := range v.lazySizes {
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
			} else if _, ok := entries[rest]; !ok {
				entries[rest] = VFSEntry{Name: rest, Path: k, IsDir: false, Size: sz}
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
	sortVFSEntries(out)
	return out
}

func sortVFSEntries(entries []VFSEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
}

func (v *VFS) ListDir(guestPath string) []string {
	names, _ := v.listDir(guestPath)
	return names
}

func (v *VFS) listDir(guestPath string) ([]string, error) {
	if guestPath == "" {
		return nil, os.ErrInvalid
	}
	c := v.clean(guestPath)
	if v.HostRoot != "" {
		entries, err := os.ReadDir(v.HostPath(c))
		if err != nil {
			return nil, err
		}
		seen := make(map[string]bool, len(entries))
		out := make([]string, 0, len(entries))
		for _, entry := range entries {
			seen[entry.Name()] = true
			out = append(out, entry.Name())
		}
		prefix := c
		if prefix != "/" {
			prefix += "/"
		}
		v.mu.RLock()
		for p := range v.lazyFiles {
			if name, ok := strings.CutPrefix(p, prefix); ok && name != "" && !strings.Contains(name, "/") && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
		v.mu.RUnlock()
		sort.Strings(out)
		return out, nil
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if err := v.requireDirectory(c); err != nil {
		return nil, err
	}
	var out []string
	prefix := c
	if prefix != "/" {
		prefix += "/"
	}
	seenChild := make(map[string]bool)
	addUnique := func(p string) {
		if name, ok := strings.CutPrefix(p, prefix); ok && name != "" && !strings.Contains(name, "/") && !seenChild[name] {
			seenChild[name] = true
			out = append(out, name)
		}
	}
	for p := range v.Files {
		addUnique(p)
	}
	for p := range v.lazyFiles {
		addUnique(p)
	}
	for p := range v.Dirs {
		addUnique(p)
	}
	sort.Strings(out)
	return out, nil
}
