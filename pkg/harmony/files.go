package harmony

import (
	"bytes"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// DataDir is the root of a Harmony application's private, persistent files.
const DataDir = "/data/storage/el2/base"

const (
	arkFilesDir = DataDir + "/files"
	arkCacheDir = DataDir + "/cache"
	arkTempDir  = DataDir + "/temp"

	maxArkFileBytes = 64 << 20
	maxArkFSBytes   = 128 << 20
	maxArkFiles     = 8192
	maxArkFDs       = 256
)

const (
	arkWriteOnly = 0o1
	arkReadWrite = 0o2
	arkCreate    = 0o100
	arkTruncate  = 0o1000
	arkAppend    = 0o2000
	arkDirectory = 0o200000
)

type arkFileError int64

const (
	arkFileOK       arkFileError = 0
	arkFileBadArg   arkFileError = 401
	arkFileNotFound arkFileError = 13900002
	arkFileBadFD    arkFileError = 13900008
	arkFileDenied   arkFileError = 13900012
	arkFileExists   arkFileError = 13900015
	arkFileNotDir   arkFileError = 13900018
	arkFileIsDir    arkFileError = 13900019
	arkFileInvalid  arkFileError = 13900020
	arkFileTooMany  arkFileError = 13900022
	arkFileTooLarge arkFileError = 13900024
	arkFileNoSpace  arkFileError = 13900025
)

var arkFileMessages = map[arkFileError]string{
	arkFileBadArg: "Invalid parameters", arkFileNotFound: "No such file or directory",
	arkFileBadFD: "Bad file descriptor", arkFileDenied: "Permission denied", arkFileExists: "File exists",
	arkFileNotDir: "Not a directory", arkFileIsDir: "Is a directory", arkFileInvalid: "Invalid argument",
	arkFileTooMany: "Too many open files", arkFileTooLarge: "File too large", arkFileNoSpace: "No space left",
}

// FileEntry describes an immediate child of a guest directory.
type FileEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int    `json:"size"`
}

type arkFileNode struct {
	data []byte
	dir  bool
	refs int
}

type arkFileHandle struct {
	node *arkFileNode
	path string
	mode int
	pos  int
}

type arkFileChange struct {
	op, path string
	data     []byte
}

// File state is runtime-local. The lock is separate from the VM so a host
// file notification can inspect the sandbox without reentering the guest.
type arkFiles struct {
	mu     sync.Mutex
	nodes  map[string]*arkFileNode
	fds    map[int64]*arkFileHandle
	nextFD int64
	bytes  int // retained file storage, including unlinked open files
}

func (fs *arkFiles) initLocked() {
	if fs.nodes == nil {
		fs.nodes = make(map[string]*arkFileNode)
		for _, dir := range []string{DataDir, arkFilesDir, arkCacheDir, arkTempDir, DataDir + "/preferences"} {
			fs.nodes[dir] = &arkFileNode{dir: true}
		}
	}
}

func arkFilePath(name string) (string, arkFileError) {
	if len(name) > 4096 {
		return "", arkFileBadArg
	}
	if strings.HasPrefix(name, "file://") {
		uri, err := url.Parse(name)
		if err != nil || uri.Host != "" || uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" {
			return "", arkFileDenied
		}
		name = uri.Path
	}
	if name == "" || name != strings.TrimSpace(name) || strings.ContainsAny(name, "\\\x00") || !utf8.ValidString(name) {
		return "", arkFileBadArg
	}
	if !path.IsAbs(name) {
		return "", arkFileDenied
	}
	clean := path.Clean(name)
	if clean != DataDir && !strings.HasPrefix(clean, DataDir+"/") {
		return "", arkFileDenied
	}
	return clean, arkFileOK
}

func (fs *arkFiles) missingDirs(dir string, recursive bool) ([]string, arkFileError) {
	var missing []string
	for fs.nodes[dir] == nil {
		parent := path.Dir(dir)
		if parent == dir {
			return nil, arkFileDenied
		}
		missing = append(missing, dir)
		dir = parent
	}
	if !fs.nodes[dir].dir {
		return nil, arkFileNotDir
	}
	if !recursive && len(missing) != 0 {
		return nil, arkFileNotFound
	}
	return missing, arkFileOK
}

func (fs *arkFiles) mkdir(dir string, recursive bool) (bool, arkFileError) {
	if node := fs.nodes[dir]; node != nil {
		if node.dir && recursive {
			return false, arkFileOK
		}
		return false, arkFileExists
	}
	missing, err := fs.missingDirs(path.Dir(dir), recursive)
	if err != arkFileOK {
		return false, err
	}
	if len(fs.nodes)+len(missing)+1 > maxArkFiles {
		return false, arkFileNoSpace
	}
	for _, p := range missing {
		fs.nodes[p] = &arkFileNode{dir: true}
	}
	fs.nodes[dir] = &arkFileNode{dir: true}
	return true, arkFileOK
}

func (fs *arkFiles) node(name string) (*arkFileNode, arkFileError) {
	if node := fs.nodes[name]; node != nil {
		return node, arkFileOK
	}
	_, err := fs.missingDirs(path.Dir(name), false)
	if err == arkFileOK {
		err = arkFileNotFound
	}
	return nil, err
}

func (fs *arkFiles) resize(node *arkFileNode, size int) arkFileError {
	if size < 0 || size > maxArkFileBytes {
		return arkFileTooLarge
	}
	oldLen, oldCap := len(node.data), cap(node.data)
	if size == 0 {
		node.data = nil
		fs.bytes -= oldCap
		return arkFileOK
	}
	if size > oldCap || size < oldCap/2 {
		capacity := size
		if size > oldCap {
			capacity = max(size, min(maxArkFileBytes, oldCap*2))
		}
		if fs.bytes+capacity-oldCap > maxArkFSBytes {
			capacity = size
			if fs.bytes+capacity-oldCap > maxArkFSBytes {
				return arkFileNoSpace
			}
		}
		data := make([]byte, size, capacity)
		copy(data, node.data)
		node.data = data
		fs.bytes += capacity - oldCap
	} else {
		node.data = node.data[:size]
		if size > oldLen {
			clear(node.data[oldLen:])
		}
	}
	return arkFileOK
}

func (fs *arkFiles) open(name string, mode int) (int64, arkFileChange, arkFileError) {
	const validMode = arkWriteOnly | arkReadWrite | arkCreate | arkTruncate | arkAppend | arkDirectory
	access := mode & 3
	if mode & ^validMode != 0 || access == 3 || mode&arkDirectory != 0 && access != 0 {
		return 0, arkFileChange{}, arkFileBadArg
	}
	if len(fs.fds) >= maxArkFDs {
		return 0, arkFileChange{}, arkFileTooMany
	}
	node, err := fs.node(name)
	var change arkFileChange
	if err != arkFileOK {
		if err != arkFileNotFound || mode&arkCreate == 0 || mode&arkDirectory != 0 {
			return 0, change, err
		}
		if _, err = fs.missingDirs(path.Dir(name), false); err != arkFileOK {
			return 0, change, err
		}
		if len(fs.nodes) >= maxArkFiles {
			return 0, change, arkFileNoSpace
		}
		node = &arkFileNode{}
		fs.nodes[name] = node
		change = arkFileChange{op: "write", path: name}
	}
	if node.dir && access != 0 {
		return 0, arkFileChange{}, arkFileIsDir
	}
	if !node.dir && mode&arkDirectory != 0 {
		return 0, arkFileChange{}, arkFileNotDir
	}
	if !node.dir && access != 0 && mode&arkTruncate != 0 && len(node.data) != 0 {
		_ = fs.resize(node, 0)
		change = arkFileChange{op: "write", path: name}
	}
	if fs.fds == nil {
		fs.fds = make(map[int64]*arkFileHandle)
		fs.nextFD = 2
	}
	fs.nextFD++
	fs.fds[fs.nextFD] = &arkFileHandle{node: node, path: name, mode: mode}
	node.refs++
	return fs.nextFD, change, arkFileOK
}

func (fs *arkFiles) close(fd int64) arkFileError {
	file := fs.fds[fd]
	if file == nil {
		return arkFileBadFD
	}
	delete(fs.fds, fd)
	file.node.refs--
	if fs.nodes[file.path] != file.node && file.node.refs == 0 {
		fs.bytes -= cap(file.node.data)
	}
	return arkFileOK
}

func (fs *arkFiles) remove(name string, recursive bool) arkFileError {
	if name == DataDir {
		return arkFileDenied
	}
	node, err := fs.node(name)
	if err != arkFileOK {
		return err
	}
	if node.dir && !recursive {
		return arkFileIsDir
	}
	fs.unlink(name, node)
	if node.dir {
		prefix := name + "/"
		for p, child := range fs.nodes {
			if strings.HasPrefix(p, prefix) {
				fs.unlink(p, child)
			}
		}
	}
	return arkFileOK
}

func (fs *arkFiles) unlink(name string, node *arkFileNode) {
	delete(fs.nodes, name)
	if node.refs == 0 {
		fs.bytes -= cap(node.data)
	}
}

func (fs *arkFiles) list(dir string, recursive bool) ([]FileEntry, arkFileError) {
	node, err := fs.node(dir)
	if err != arkFileOK {
		return nil, err
	}
	if !node.dir {
		return nil, arkFileNotDir
	}
	entries := make([]FileEntry, 0)
	for name, child := range fs.nodes {
		rel, match := strings.CutPrefix(name, dir+"/")
		if match && (recursive || !strings.Contains(rel, "/")) {
			if recursive {
				rel = "/" + rel
			}
			entries = append(entries, FileEntry{Name: rel, Path: name, IsDir: child.dir, Size: len(child.data)})
		}
	}
	slices.SortFunc(entries, func(a, b FileEntry) int { return strings.Compare(a.Name, b.Name) })
	return entries, arkFileOK
}

// MkdirAllSilent restores a host directory without publishing a file change.
func (rt *Runtime) MkdirAllSilent(name string) bool {
	name, err := arkFilePath(name)
	if err != arkFileOK {
		return false
	}
	fs := &rt.files
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.initLocked()
	_, err = fs.mkdir(name, true)
	return err == arkFileOK
}

// WriteFileSilent restores a host file and copies the supplied bytes.
func (rt *Runtime) WriteFileSilent(name string, data []byte) bool {
	name, err := arkFilePath(name)
	if err != arkFileOK {
		return false
	}
	fs := &rt.files
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.initLocked()
	node := fs.nodes[name]
	if node == nil {
		missing, err := fs.missingDirs(path.Dir(name), true)
		if err != arkFileOK || len(fs.nodes)+len(missing)+1 > maxArkFiles {
			return false
		}
		node = &arkFileNode{}
		if fs.resize(node, len(data)) != arkFileOK {
			return false
		}
		for _, p := range missing {
			fs.nodes[p] = &arkFileNode{dir: true}
		}
		fs.nodes[name] = node
	} else if node.dir || fs.resize(node, len(data)) != arkFileOK {
		return false
	}
	copy(node.data, data)
	return true
}

// RemoveSilent removes a host path and its children without emitting an echo.
func (rt *Runtime) RemoveSilent(name string) bool {
	name, err := arkFilePath(name)
	if err != arkFileOK {
		return false
	}
	fs := &rt.files
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.initLocked()
	err = fs.remove(name, true)
	return err == arkFileOK || err == arkFileNotFound
}

// ReadFile returns an independent copy of a file in the guest sandbox.
func (rt *Runtime) ReadFile(name string) ([]byte, bool) {
	name, err := arkFilePath(name)
	if err != arkFileOK {
		return nil, false
	}
	fs := &rt.files
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.initLocked()
	node := fs.nodes[name]
	if node == nil || node.dir {
		return nil, false
	}
	return bytes.Clone(node.data), true
}

// ListFiles returns the immediate sandbox children for host inspection.
func (rt *Runtime) ListFiles(name string) []FileEntry {
	if name == "" || name == "/" {
		name = DataDir
	}
	name, err := arkFilePath(name)
	if err != arkFileOK {
		return []FileEntry{}
	}
	fs := &rt.files
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.initLocked()
	entries, err := fs.list(name, false)
	if err != arkFileOK {
		return []FileEntry{}
	}
	return entries
}
