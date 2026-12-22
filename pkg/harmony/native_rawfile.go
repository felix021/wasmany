package harmony

import (
	"archive/zip"
	"encoding/binary"
	"io"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeRawFileCalls = map[string]bool{
	"OH_ResourceManager_InitNativeResourceManager":    true,
	"OH_ResourceManager_ReleaseNativeResourceManager": true,
	"OH_ResourceManager_OpenRawDir":                   true,
	"OH_ResourceManager_IsRawDir":                     true,
	"OH_ResourceManager_GetRawFileName":               true,
	"OH_ResourceManager_GetRawFileCount":              true,
	"OH_ResourceManager_CloseRawDir":                  true,
	"OH_ResourceManager_OpenRawFile":                  true,
	"OH_ResourceManager_ReadRawFile":                  true,
	"OH_ResourceManager_SeekRawFile":                  true,
	"OH_ResourceManager_GetRawFileSize":               true,
	"OH_ResourceManager_GetRawFileRemainingLength":    true,
	"OH_ResourceManager_GetRawFileOffset":             true,
	"OH_ResourceManager_CloseRawFile":                 true,
	"OH_ResourceManager_OpenRawFile64":                true,
	"OH_ResourceManager_ReadRawFile64":                true,
	"OH_ResourceManager_SeekRawFile64":                true,
	"OH_ResourceManager_GetRawFileSize64":             true,
	"OH_ResourceManager_GetRawFileRemainingLength64":  true,
	"OH_ResourceManager_GetRawFileOffset64":           true,
	"OH_ResourceManager_CloseRawFile64":               true,
	"OH_ResourceManager_GetRawFileDescriptor":         true,
	"OH_ResourceManager_GetRawFileDescriptorData":     true,
	"OH_ResourceManager_ReleaseRawFileDescriptor":     true,
	"OH_ResourceManager_GetRawFileDescriptor64":       true,
	"OH_ResourceManager_ReleaseRawFileDescriptor64":   true,
}

const (
	rawFileLibrary    = "librawfile.z.so"
	rawFilePrefix     = "resources/rawfile/"
	rawFileHandleBase = 0x400000000000
	rawDirMappingBase = 0x500000000000
	rawFileMaxPath    = 1024
	rawFileMaxHandles = 256
	rawDirMaxBytes    = 1 << 20
	rawFileMaxWork    = 2 * maxNativeBytes
)

// The main HAP's resources are indexed separately from the flattened package
// file map. Native callers cannot open code, app data, or another module's files.
type nativeRawArchive struct {
	files  map[string]*nativeRawAsset
	dirs   map[string][]string
	stored []byte
}

type nativeRawAsset struct {
	entry *zip.File
	data  []byte
	users int // Only used for lazily loaded assets.
}

func newNativeRawArchive(zr *zip.Reader, data []byte) nativeRawArchive {
	a := nativeRawArchive{stored: data}
	for _, f := range zr.File {
		name, ok := strings.CutPrefix(f.Name, rawFilePrefix)
		if !ok {
			continue
		}
		if strings.HasPrefix(name, "/") {
			continue
		}
		dir := f.FileInfo().IsDir()
		if dir {
			name = strings.TrimSuffix(name, "/")
		}
		if !validRawFilePath(name, dir) || (!dir && !f.Mode().IsRegular()) {
			continue
		}
		if a.dirs == nil {
			a.dirs = map[string][]string{"": nil}
			a.files = make(map[string]*nativeRawAsset)
		}
		parent := name
		if dir {
			parent = name
		} else {
			if a.files[name] != nil {
				continue
			}
			a.files[name] = &nativeRawAsset{entry: f}
			if i := strings.LastIndexByte(name, '/'); i >= 0 {
				parent = name[:i]
			} else {
				parent = ""
			}
			a.dirs[parent] = append(a.dirs[parent], name)
		}
		for parent != "" {
			if _, exists := a.dirs[parent]; !exists {
				a.dirs[parent] = nil
			}
			i := strings.LastIndexByte(parent, '/')
			if i < 0 {
				break
			}
			parent = parent[:i]
		}
	}
	for _, names := range a.dirs {
		sort.Strings(names)
	}
	return a
}

func validRawFilePath(name string, root bool) bool {
	if name == "" {
		return root
	}
	if len(name) > rawFileMaxPath || !utf8.ValidString(name) || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func (a *nativeRawArchive) setLoaded(entry *zip.File, data []byte) {
	name, ok := strings.CutPrefix(entry.Name, rawFilePrefix)
	if !ok {
		return
	}
	if asset := a.files[name]; asset != nil && asset.entry == entry {
		asset.entry, asset.data = nil, data
	}
}

func (a *nativeRawArchive) finishLoading() {
	for _, asset := range a.files {
		if asset.entry != nil && asset.entry.Method == zip.Store {
			return
		}
	}
	a.stored = nil
}

func hasRawArchiveManifest(zr *zip.Reader) bool {
	for _, entry := range zr.File {
		switch entry.Name {
		case "module.json", "module.json5", "config.json":
			return true
		}
	}
	return false
}

func (rt *Runtime) rawResourceManager() pandaVal {
	if rt.rawResources.props == nil {
		rt.rawResources = pandaVal{kind: pvObj, s: "ArkResourceManager", props: map[string]pandaVal{}}
	}
	return rt.rawResources
}

type nativeRawFD struct {
	asset  *nativeRawAsset
	start  int64
	length int64
	pos    int64
	wide   bool
}

type nativeRawFileState struct {
	next, mapping, work uint64
	nextFD              int32
	managers            map[uint64]bool
	files               map[uint64]*nativeRawFile
	dirs                map[uint64]*nativeRawDir
	fds                 map[int32]*nativeRawFD
}

type nativeRawFile struct {
	asset  *nativeRawAsset
	offset int64
	wide   bool
}

type nativeRawDir struct {
	addr    uint64
	offsets []uint32
	bytes   uint64
}

func (s *nativeRawFileState) newHandle() uint64 {
	if len(s.managers)+len(s.files)+len(s.dirs)+len(s.fds) >= rawFileMaxHandles {
		return 0
	}
	s.next += 16
	return rawFileHandleBase + s.next
}

func (m *nativeModule) rawFileCall(name string, c *arm64.CPU) {
	x, state := &c.X, &m.rawfile
	handle := x[0]
	x[0] = 0
	switch name {
	case "OH_ResourceManager_InitNativeResourceManager":
		obj, ok := m.value(x[1])
		if handle != napiEnv || !ok || obj.kind != pvObj || obj.identity() != m.rt.rawResourceManager().identity() {
			return
		}
		if h := state.newHandle(); h != 0 {
			if state.managers == nil {
				state.managers = make(map[uint64]bool)
			}
			state.managers[h] = true
			x[0] = h
		}
	case "OH_ResourceManager_ReleaseNativeResourceManager":
		delete(state.managers, handle)
	case "OH_ResourceManager_OpenRawDir", "OH_ResourceManager_IsRawDir",
		"OH_ResourceManager_OpenRawFile", "OH_ResourceManager_OpenRawFile64":
		if !state.managers[handle] {
			return
		}
		isDir := name == "OH_ResourceManager_OpenRawDir" || name == "OH_ResourceManager_IsRawDir"
		raw, ok := c.Mem.CStringBytes(x[1], rawFileMaxPath+1)
		if !ok {
			return
		}
		path := strings.TrimPrefix(string(raw), "rawfile/")
		if strings.HasPrefix(path, "/") {
			return
		}
		if isDir {
			path = strings.TrimSuffix(path, "/")
		}
		if !validRawFilePath(path, isDir) {
			return
		}
		if isDir {
			if names, exists := m.rt.rawArchive.dirs[path]; exists {
				if name == "OH_ResourceManager_IsRawDir" {
					x[0] = 1
				} else {
					x[0] = m.openRawDir(names)
				}
			}
		} else if asset := m.rt.rawArchive.files[path]; asset != nil {
			x[0] = m.openRawFile(asset, strings.HasSuffix(name, "64"))
		}
	case "OH_ResourceManager_GetRawFileName", "OH_ResourceManager_GetRawFileCount", "OH_ResourceManager_CloseRawDir":
		if dir := state.dirs[handle]; dir != nil {
			switch name {
			case "OH_ResourceManager_GetRawFileName":
				if i := int32(x[1]); i >= 0 && int(i) < len(dir.offsets) {
					x[0] = dir.addr + uint64(dir.offsets[i])
				}
			case "OH_ResourceManager_GetRawFileCount":
				x[0] = uint64(len(dir.offsets))
			case "OH_ResourceManager_CloseRawDir":
				m.closeRawDir(handle, dir)
			}
		}
	case "OH_ResourceManager_GetRawFileDescriptor", "OH_ResourceManager_GetRawFileDescriptorData", "OH_ResourceManager_GetRawFileDescriptor64":
		wide := strings.HasSuffix(name, "64")
		x[0] = m.getRawFileDescriptor(handle, x[1], wide, c)
	case "OH_ResourceManager_ReleaseRawFileDescriptor", "OH_ResourceManager_ReleaseRawFileDescriptor64":
		wide := strings.HasSuffix(name, "64")
		x[0] = m.releaseRawFileDescriptor(handle, wide, c)
	default:
		m.rawFileOperation(name, handle, c)
	}
}

func (m *nativeModule) openRawDir(names []string) uint64 {
	state := &m.rawfile
	h := state.newHandle()
	if h == 0 {
		return 0
	}
	var size uint64
	for _, name := range names {
		size += uint64(len(name) + 1)
		if size > rawDirMaxBytes {
			return 0
		}
	}
	total := size + uint64(len(names))*4
	if total > maxNativeBytes-m.rt.nativeBytes || total > rawFileMaxWork-state.work {
		return 0
	}
	dir := &nativeRawDir{bytes: total, offsets: make([]uint32, len(names))}
	if size != 0 {
		buf := make([]byte, size)
		var pos uint32
		for i, name := range names {
			dir.offsets[i] = pos
			pos += uint32(copy(buf[pos:], name) + 1)
		}
		aligned := (size + 4095) &^ 4095
		const maxRawDirMapping = uvDefaultAddr - rawDirMappingBase
		if aligned > maxRawDirMapping || state.mapping > maxRawDirMapping-aligned {
			return 0
		}
		dir.addr = rawDirMappingBase + state.mapping
		state.mapping += aligned
		m.cpu.Mem.Map(dir.addr, buf, "rawfile directory names").ROEnd = size
	}
	if state.dirs == nil {
		state.dirs = make(map[uint64]*nativeRawDir)
	}
	state.dirs[h] = dir
	state.work += total
	m.rt.nativeBytes += total
	return h
}

func (m *nativeModule) closeRawDir(handle uint64, dir *nativeRawDir) {
	if dir.addr != 0 {
		m.cpu.Mem.Unmap(dir.addr)
	}
	m.rt.nativeBytes -= dir.bytes
	delete(m.rawfile.dirs, handle)
}

func (m *nativeModule) openRawFile(asset *nativeRawAsset, wide bool) uint64 {
	state := &m.rawfile
	h := state.newHandle()
	if h == 0 {
		return 0
	}
	if entry := asset.entry; entry != nil {
		if asset.users == 0 {
			size := entry.UncompressedSize64
			if size > maxNativeBytes-m.rt.nativeBytes || size > rawFileMaxWork-state.work {
				return 0
			}
			state.work += size
			var data []byte
			var err error
			if entry.Method == zip.Store {
				data, err = readPackageEntry(entry, m.rt.rawArchive.stored)
			} else {
				rc, openErr := entry.Open()
				if openErr != nil {
					return 0
				}
				data = make([]byte, size)
				_, err = io.ReadFull(rc, data)
				if err == nil {
					var extra [1]byte
					if _, end := rc.Read(extra[:]); end != io.EOF {
						err = zip.ErrFormat
					}
				}
				_ = rc.Close()
			}
			if err != nil {
				return 0
			}
			asset.data = data
			m.rt.nativeBytes += size
		}
		asset.users++
	}
	if state.files == nil {
		state.files = make(map[uint64]*nativeRawFile)
	}
	state.files[h] = &nativeRawFile{asset: asset, wide: wide}
	return h
}

func (m *nativeModule) closeRawFile(handle uint64, file *nativeRawFile) {
	if asset := file.asset; asset.entry != nil {
		asset.users--
		if asset.users == 0 {
			m.rt.nativeBytes -= uint64(len(asset.data))
			asset.data = nil
		}
	}
	delete(m.rawfile.files, handle)
}

func (m *nativeModule) rawFileOperation(name string, handle uint64, c *arm64.CPU) {
	x := &c.X
	base, wide := strings.CutSuffix(name, "64")
	file := m.rawfile.files[handle]
	if base == "OH_ResourceManager_SeekRawFile" {
		x[0] = ^uint64(0)
	}
	if file == nil || file.wide != wide {
		return
	}
	data := file.asset.data
	length := int64(len(data))
	switch base {
	case "OH_ResourceManager_ReadRawFile":
		if x[2] == 0 || wide && int64(x[2]) < 0 {
			return
		}
		count := min(uint64(length-file.offset), x[2])
		if count > 0 && count <= rawFileMaxWork-m.rawfile.work &&
			c.Mem.WriteBytes(x[1], data[file.offset:file.offset+int64(count)]) {
			file.offset += int64(count)
			m.rawfile.work += count
			x[0] = count
		}
	case "OH_ResourceManager_SeekRawFile":
		var origin int64
		switch int32(x[2]) {
		case 0:
		case 1:
			origin = file.offset
		case 2:
			origin = length
		default:
			return
		}
		delta := int64(x[1])
		if delta >= -origin && delta <= length-origin {
			file.offset = origin + delta
			x[0] = 0
		}
	case "OH_ResourceManager_GetRawFileSize":
		x[0] = uint64(length)
	case "OH_ResourceManager_GetRawFileRemainingLength":
		x[0] = uint64(length - file.offset)
	case "OH_ResourceManager_GetRawFileOffset":
		x[0] = uint64(file.offset)
	case "OH_ResourceManager_CloseRawFile":
		m.closeRawFile(handle, file)
	}
}

func (m *nativeModule) retainRawAsset(asset *nativeRawAsset) {
	if asset != nil && asset.entry != nil {
		asset.users++
	}
}

func (m *nativeModule) releaseRawAsset(asset *nativeRawAsset) {
	if asset != nil && asset.entry != nil {
		asset.users--
		if asset.users == 0 {
			m.rt.nativeBytes -= uint64(len(asset.data))
			asset.data = nil
		}
	}
}

func (m *nativeModule) getRawFileDescriptor(handle, descAddr uint64, wide bool, c *arm64.CPU) uint64 {
	state := &m.rawfile
	file := state.files[handle]
	if file == nil || file.wide != wide || !napiWritable(c.Mem, descAddr, 24) {
		return 0
	}
	if len(state.managers)+len(state.files)+len(state.dirs)+len(state.fds) >= rawFileMaxHandles {
		return 0
	}
	length := int64(len(file.asset.data))
	if !wide && length > math.MaxInt32 {
		return 0
	}
	if state.nextFD < 1000 {
		state.nextFD = 1000
	}
	if state.fds == nil {
		state.fds = make(map[int32]*nativeRawFD)
	}
	fd := state.nextFD
	for state.fds[fd] != nil || fd < 1000 {
		fd++
		if fd > 1_000_000 {
			fd = 1000
		}
	}
	state.nextFD = fd + 1
	m.retainRawAsset(file.asset)
	state.fds[fd] = &nativeRawFD{
		asset:  file.asset,
		start:  0,
		length: length,
		pos:    0,
		wide:   wide,
	}
	var out [24]byte
	le := binary.LittleEndian
	le.PutUint32(out[0:4], uint32(fd))
	le.PutUint64(out[8:16], 0)
	le.PutUint64(out[16:24], uint64(length))
	if !c.Mem.WriteBytes(descAddr, out[:]) {
		m.closeRawFileFD(fd)
		return 0
	}
	return 1
}

func (m *nativeModule) releaseRawFileDescriptor(descAddr uint64, wide bool, c *arm64.CPU) uint64 {
	raw, ok := c.Mem.Slice(descAddr, 24)
	if !ok || descAddr == 0 {
		return 0
	}
	le := binary.LittleEndian
	fd := int32(le.Uint32(raw[0:4]))
	start := int64(le.Uint64(raw[8:16]))
	length := int64(le.Uint64(raw[16:24]))
	entry := m.rawfile.fds[fd]
	if entry == nil || entry.wide != wide || entry.start != start || entry.length != length {
		return 0
	}
	m.closeRawFileFD(fd)
	return 1
}

func (m *nativeModule) closeRawFileFD(fd int32) bool {
	entry := m.rawfile.fds[fd]
	if entry == nil {
		return false
	}
	delete(m.rawfile.fds, fd)
	m.releaseRawAsset(entry.asset)
	// Stop any active libuv poll handles watching this virtual descriptor.
	for _, h := range m.uv.handles {
		if h.kind == uvPollType && h.pollFD == fd && h.flags&uvActive != 0 {
			m.stopUVPoll(h)
		}
	}
	return true
}
