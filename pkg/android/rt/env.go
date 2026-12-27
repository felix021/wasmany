package rt

import (
	"archive/zip"
	"bytes"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/internal/guestcookie"
	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/preferences"
)

type HTTPResponse struct {
	StatusCode int
	Headers    map[string]string
	Body       []byte
	Err        error
}

type VFSEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int    `json:"size"`
}

type vfsReadOnlyMode uint8

const (
	vfsReadOnlyFile vfsReadOnlyMode = iota + 1
	vfsReadOnlyMount
)

type VFS struct {
	mu        sync.RWMutex
	RootDir   string // optional host temp dir for CLI sqlite; empty in Wasm
	DataDir   string
	Files     map[string][]byte
	lazyFiles map[string]func() ([]byte, bool)
	Dirs      map[string]bool
	modTimes  map[string]int64
	readOnly  map[string]vfsReadOnlyMode
	syncers  map[string]func()
	HW       *hwsim.State
	OnChange func(op, path string, data []byte)
}

func (v *VFS) RegisterSyncer(p string, fn func()) {
	if p == "" || fn == nil {
		return
	}
	np := v.Norm(p)
	v.mu.Lock()
	if v.syncers == nil {
		v.syncers = make(map[string]func())
	}
	v.syncers[np] = fn
	v.mu.Unlock()
}

func (v *VFS) UnregisterSyncer(p string) {
	if p == "" {
		return
	}
	np := v.Norm(p)
	v.mu.Lock()
	delete(v.syncers, np)
	v.mu.Unlock()
}

func (v *VFS) SyncPath(p string) {
	if p == "" {
		return
	}
	np := v.Norm(p)
	v.mu.RLock()
	fn := v.syncers[np]
	v.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func NewVFS(hostRoot string) *VFS {
	dataDir := "/data/user/0/app.wasmany.sandbox"
	v := &VFS{
		RootDir:  hostRoot,
		DataDir:  dataDir,
		Files:    make(map[string][]byte),
		Dirs:     make(map[string]bool),
		modTimes: make(map[string]int64),
		readOnly: make(map[string]vfsReadOnlyMode),
	}
	v.EnsurePackageDirs("app.wasmany.sandbox")
	return v
}

func (v *VFS) EnsurePackageDirs(pkg string) {
	if pkg == "" {
		pkg = "app.wasmany.sandbox"
	}
	v.DataDir = "/data/user/0/" + pkg
	for _, d := range []string{
		"/", "/proc", "/proc/self", "/sys", "/dev", "/etc", "/system", "/system/bin", "/system/etc", "/system/lib64",
		"/vendor", "/vendor/etc", "/apex", "/data", "/data/user", "/data/user/0", "/data/local/tmp",
		v.DataDir, v.DataDir + "/files", v.DataDir + "/cache",
		v.DataDir + "/databases", v.DataDir + "/shared_prefs",
		"/sdcard", "/storage/emulated/0", "/storage/self/primary",
		"/storage/emulated/0/DCIM", "/storage/emulated/0/Download", "/storage/emulated/0/Pictures",
		"/storage/emulated/0/Music", "/storage/emulated/0/Documents",
		"/storage/emulated/0/Android/data/" + pkg + "/files",
		"/storage/emulated/0/Android/data/" + pkg + "/cache",
	} {
		v.MkdirAllSilent(d)
	}
}

func (v *VFS) Norm(p string) string {
	p = strings.TrimPrefix(p, "file://")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = v.DataDir + "/" + p
	}
	return path.Clean(p)
}

func (v *VFS) HostPath(guestPath string) string {
	np := v.Norm(guestPath)
	if v.RootDir == "" {
		return np
	}
	return filepath.Join(v.RootDir, strings.TrimPrefix(np, "/"))
}

func (v *VFS) MkdirAll(p string) {
	v.mkdirAll(p, true)
}

func (v *VFS) MkdirAllSilent(p string) {
	v.mkdirAll(p, false)
}

func (v *VFS) mkdirAll(p string, notify bool) {
	v.mu.Lock()
	np := v.Norm(p)
	existed := v.Dirs[np]
	parts := strings.Split(strings.Trim(np, "/"), "/")
	cur := ""
	v.Dirs["/"] = true
	for _, pt := range parts {
		if pt == "" {
			continue
		}
		cur += "/" + pt
		v.Dirs[cur] = true
	}
	if v.RootDir != "" {
		_ = os.MkdirAll(v.HostPath(np), 0755)
	}
	cb := v.OnChange
	v.mu.Unlock()
	if notify && !existed && cb != nil {
		cb("mkdir", np, nil)
	}
}

// MountReadOnly shares an immutable byte slice at p without copying it to host disk.
func (v *VFS) MountReadOnly(p string, data []byte) {
	v.setFileView(p, data, true)
}

func deterministicMountTimeMilli(name string, data []byte) int64 {
	h := crc32.NewIEEE()
	_, _ = h.Write([]byte(name))
	if len(data) <= 131072 {
		_, _ = h.Write(data)
	} else {
		_, _ = h.Write(data[:65536])
		_, _ = h.Write(data[len(data)-65536:])
	}
	var sz [8]byte
	n := uint64(len(data))
	for i := 0; i < 8; i++ {
		sz[i] = byte(n >> (i * 8))
	}
	_, _ = h.Write(sz[:])
	// Anchor inside 2025-01-01 .. 2025-07-15 in whole seconds so File.lastModified()/1000 and stat st_mtime match.
	sec := int64(1735689600) + int64(h.Sum32()&0x00ffffff)
	return sec * 1000
}

// MountLazyReadOnly registers an on-demand read-only file loader without keeping decoded bytes in RAM.
func (v *VFS) MountLazyReadOnly(p string, loader func() ([]byte, bool)) {
	if loader == nil {
		return
	}
	np := v.Norm(p)
	v.MkdirAllSilent(path.Dir(np))
	v.mu.Lock()
	if v.lazyFiles == nil {
		v.lazyFiles = make(map[string]func() ([]byte, bool))
	}
	if v.modTimes == nil {
		v.modTimes = make(map[string]int64)
	}
	delete(v.Files, np)
	v.lazyFiles[np] = loader
	v.readOnly[np] = vfsReadOnlyMount
	v.modTimes[np] = deterministicMountTimeMilli(np, nil)
	v.mu.Unlock()
}

// setFileView stores an immutable byte slice without changing existing permissions
// unless it is an explicitly read-only mount.
func (v *VFS) setFileView(p string, data []byte, mountReadOnly bool) {
	np := v.Norm(p)
	v.MkdirAllSilent(path.Dir(np))
	v.mu.Lock()
	v.Files[np] = data[:len(data):len(data)]
	if v.modTimes == nil {
		v.modTimes = make(map[string]int64)
	}
	if mountReadOnly {
		v.readOnly[np] = vfsReadOnlyMount
		v.modTimes[np] = deterministicMountTimeMilli(np, data)
	} else if v.modTimes[np] == 0 {
		v.modTimes[np] = time.Now().UnixMilli()
	}
	v.mu.Unlock()
}

// ModTimeMilli returns the last-modified timestamp in Unix milliseconds, or 0 if path does not exist.
func (v *VFS) ModTimeMilli(p string) int64 {
	np := v.Norm(p)
	ex, _ := v.Exists(np)
	if !ex {
		return 0
	}
	v.mu.RLock()
	ts, hasModTime := v.modTimes[np]
	rootDir := v.RootDir
	v.mu.RUnlock()
	if hasModTime {
		return ts
	}
	if rootDir != "" {
		if info, err := os.Stat(v.HostPath(np)); err == nil {
			return info.ModTime().UnixMilli()
		}
	}
	return 1735689600_000
}

// SetModTimeMilli updates the last-modified timestamp of an existing non-mounted VFS path.
func (v *VFS) SetModTimeMilli(p string, ts int64) bool {
	if ts < 0 {
		return false
	}
	np := v.Norm(p)
	ex, _ := v.Exists(np)
	if !ex {
		return false
	}
	v.mu.Lock()
	if v.readOnly[np] == vfsReadOnlyMount {
		v.mu.Unlock()
		return false
	}
	if v.modTimes == nil {
		v.modTimes = make(map[string]int64)
	}
	v.modTimes[np] = ts
	rootDir := v.RootDir
	v.mu.Unlock()
	if rootDir != "" {
		tm := time.UnixMilli(ts)
		_ = os.Chtimes(v.HostPath(np), tm, tm)
	}
	return true
}

// SetWritable changes guest write permission for an existing ordinary file.
func (v *VFS) SetWritable(p string, writable bool) bool {
	np := v.Norm(p)
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.readOnly[np] == vfsReadOnlyMount {
		return false
	}
	if _, exists := v.Files[np]; !exists {
		if v.RootDir == "" || v.Dirs[np] {
			return false
		}
		info, err := os.Stat(v.HostPath(np))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	if writable {
		delete(v.readOnly, np)
	} else {
		v.readOnly[np] = vfsReadOnlyFile
	}
	return true
}

func (v *VFS) IsReadOnly(p string) bool {
	np := v.Norm(p)
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.readOnly[np] != 0
}

func (v *VFS) WriteFile(p string, data []byte) error {
	return v.writeFileInternal(p, data, true, 0644)
}

func (v *VFS) WriteFileMode(p string, data []byte, perm os.FileMode) error {
	return v.writeFileInternal(p, data, true, perm)
}

func (v *VFS) WriteFileSilent(p string, data []byte) error {
	return v.writeFileInternal(p, data, false, 0644)
}

func (v *VFS) writeFileInternal(p string, data []byte, notify bool, perm os.FileMode) error {
	np := v.Norm(p)
	v.MkdirAllSilent(path.Dir(np))
	v.mu.Lock()
	if v.readOnly[np] != 0 {
		v.mu.Unlock()
		return &os.PathError{Op: "write", Path: np, Err: os.ErrPermission}
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	v.Files[np] = cp
	if v.modTimes == nil {
		v.modTimes = make(map[string]int64)
	}
	v.modTimes[np] = time.Now().UnixMilli()
	cb := v.OnChange
	v.mu.Unlock()
	if v.RootDir != "" {
		hp := v.HostPath(np)
		dirPerm := os.FileMode(0755)
		if perm&0077 == 0 {
			dirPerm = 0700
		}
		_ = os.MkdirAll(filepath.Dir(hp), dirPerm)
		if err := os.WriteFile(hp, cp, perm); err != nil {
			return err
		}
		if perm&0077 == 0 {
			_ = os.Chmod(hp, perm)
		}
	}
	if notify && cb != nil {
		cb("write", np, cp)
	}
	return nil
}

func (v *VFS) AppendFile(p string, data []byte) error {
	np := v.Norm(p)
	if len(data) != 0 {
		v.MkdirAllSilent(path.Dir(np))
	}
	v.mu.Lock()
	if v.readOnly[np] != 0 {
		v.mu.Unlock()
		return &os.PathError{Op: "append", Path: np, Err: os.ErrPermission}
	}
	if len(data) == 0 {
		v.mu.Unlock()
		return nil
	}
	prev, exists := v.Files[np]
	if !exists && v.RootDir != "" {
		var err error
		prev, err = os.ReadFile(v.HostPath(np))
		if err != nil && !os.IsNotExist(err) {
			v.mu.Unlock()
			return err
		}
	}
	full := append(prev[:len(prev):len(prev)], data...)
	v.Files[np] = full
	if v.modTimes == nil {
		v.modTimes = make(map[string]int64)
	}
	v.modTimes[np] = time.Now().UnixMilli()
	cb := v.OnChange
	v.mu.Unlock()
	if v.RootDir != "" {
		hp := v.HostPath(np)
		_ = os.MkdirAll(filepath.Dir(hp), 0755)
		f, err := os.OpenFile(hp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return err
		}
		_, werr := f.Write(data)
		cerr := f.Close()
		if werr != nil {
			return werr
		}
		if cerr != nil {
			return cerr
		}
	}
	if cb != nil {
		cb("write", np, bytes.Clone(full))
	}
	return nil
}

// ReadFileView returns a read-only view of the file bytes without copying.
// Safe because WriteFile and AppendFile always install freshly allocated slices.
func (v *VFS) ReadFileView(p string) ([]byte, bool) {
	v.SyncPath(p)
	np := v.Norm(p)
	if v.HW != nil && v.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(np) {
		return nil, false
	}
	v.mu.RLock()
	b, ok := v.Files[np]
	lazyFn := v.lazyFiles[np]
	v.mu.RUnlock()
	if ok {
		return b, true
	}
	if lazyFn != nil {
		if lb, lok := lazyFn(); lok {
			return lb, true
		}
	}
	if np == "/proc/self/exe" || np == "/proc/4821/exe" || np == "/system/bin/app_process64" || np == "/system/bin/linker64" {
		var hdr [64]byte
		copy(hdr[:8], []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0})
		hdr[16] = 3
		hdr[18] = 0xb7
		hdr[20] = 1
		hdr[52] = 64
		return hdr[:], true
	}
	if np == "/proc/self/cmdline" || np == "/proc/4821/cmdline" {
		pkg := strings.TrimPrefix(v.DataDir, "/data/user/0/")
		if pkg == "" {
			pkg = "app.wasmany.sandbox"
		}
		return []byte(pkg + "\x00"), true
	}
	if v.HW != nil {
		if syn, ok := v.HW.SyntheticProcFile(np); ok {
			return syn, true
		}
	}
	if v.RootDir != "" {
		if fb, err := os.ReadFile(v.HostPath(np)); err == nil {
			v.mu.Lock()
			if cur, exists := v.Files[np]; exists {
				v.mu.Unlock()
				return cur, true
			}
			v.Files[np] = fb
			v.mu.Unlock()
			return fb, true
		}
	}
	return nil, false
}

func (v *VFS) ReadFile(p string) ([]byte, bool) {
	if b, ok := v.ReadFileView(p); ok {
		cp := make([]byte, len(b))
		copy(cp, b)
		return cp, true
	}
	return nil, false
}

// SnapshotFiles returns a consistent shallow copy of the VFS file map.
// Callers can safely range over the result while background threads write.
func (v *VFS) SnapshotFiles() map[string][]byte {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make(map[string][]byte, len(v.Files))
	for p, d := range v.Files {
		out[p] = d
	}
	return out
}

func (v *VFS) Exists(p string) (bool, bool) {
	v.SyncPath(p)
	np := v.Norm(p)
	if v.HW != nil && v.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(np) {
		return false, false
	}
	v.mu.RLock()
	_, isFile := v.Files[np]
	if !isFile && v.lazyFiles != nil {
		_, isFile = v.lazyFiles[np]
	}
	isDir := v.Dirs[np]
	v.mu.RUnlock()
	if isFile || np == "/proc/self/exe" || np == "/proc/4821/exe" || np == "/system/bin/app_process64" || np == "/system/bin/linker64" {
		return true, false
	}
	if isDir {
		return true, true
	}
	if v.HW != nil {
		if _, ok := v.HW.SyntheticProcFile(np); ok {
			return true, false
		}
	}
	if v.RootDir != "" {
		if st, err := os.Stat(v.HostPath(np)); err == nil {
			return true, st.IsDir()
		}
	}
	return false, false
}

func (v *VFS) Remove(p string) bool {
	return v.removeInternal(p, true)
}

func (v *VFS) RemoveSilent(p string) bool {
	return v.removeInternal(p, false)
}

func (v *VFS) removeInternal(p string, notify bool) bool {
	np := v.Norm(p)
	v.mu.Lock()
	_, existed := v.Files[np]
	existed = existed || v.readOnly[np] != 0
	isDir := v.Dirs[np]
	if !isDir && !existed && v.RootDir != "" {
		if info, err := os.Stat(v.HostPath(np)); err == nil {
			existed, isDir = true, info.IsDir()
		}
	}
	delete(v.Files, np)
	delete(v.readOnly, np)
	delete(v.modTimes, np)
	if isDir {
		existed = true
		delete(v.Dirs, np)
		prefix := strings.TrimSuffix(np, "/") + "/"
		for k := range v.Files {
			if strings.HasPrefix(k, prefix) {
				delete(v.Files, k)
			}
		}
		for k := range v.readOnly {
			if strings.HasPrefix(k, prefix) {
				delete(v.readOnly, k)
			}
		}
		for k := range v.modTimes {
			if strings.HasPrefix(k, prefix) {
				delete(v.modTimes, k)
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
	if v.RootDir != "" {
		_ = os.RemoveAll(v.HostPath(np))
	}
	if notify && existed && cb != nil {
		cb("remove", np, nil)
	}
	return existed
}

func (v *VFS) ListEntries(p string) []VFSEntry {
	np := v.Norm(p)
	prefix := np
	if prefix != "/" {
		prefix += "/"
	}
	// Sync any open writers under prefix first
	v.mu.RLock()
	var syncFns []func()
	for sp, fn := range v.syncers {
		if strings.HasPrefix(sp, prefix) || sp == np {
			syncFns = append(syncFns, fn)
		}
	}
	v.mu.RUnlock()
	for _, fn := range syncFns {
		fn()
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
	for k := range v.lazyFiles {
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
			} else if _, exists := entries[rest]; !exists {
				entries[rest] = VFSEntry{Name: rest, Path: k, IsDir: false, Size: 0}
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
	rootDir := v.RootDir
	v.mu.RUnlock()
	if rootDir != "" {
		if hostEnts, err := os.ReadDir(v.HostPath(np)); err == nil {
			for _, he := range hostEnts {
				name := he.Name()
				if _, exists := entries[name]; !exists {
					sz := 0
					if !he.IsDir() {
						if info, ierr := he.Info(); ierr == nil {
							sz = int(info.Size())
						}
					}
					entries[name] = VFSEntry{Name: name, Path: prefix + name, IsDir: he.IsDir(), Size: sz}
				}
			}
		}
	}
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

func (v *VFS) ListDir(p string) []string {
	np := v.Norm(p)
	prefix := np
	if prefix != "/" {
		prefix += "/"
	}
	seen := make(map[string]bool)
	v.mu.RLock()
	for k := range v.Files {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			if rest != "" {
				name := strings.SplitN(rest, "/", 2)[0]
				seen[name] = true
			}
		}
	}
	for k := range v.lazyFiles {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			if rest != "" {
				name := strings.SplitN(rest, "/", 2)[0]
				seen[name] = true
			}
		}
	}
	for k := range v.Dirs {
		if strings.HasPrefix(k, prefix) {
			rest := strings.TrimPrefix(k, prefix)
			if rest != "" {
				name := strings.SplitN(rest, "/", 2)[0]
				seen[name] = true
			}
		}
	}
	v.mu.RUnlock()
	if v.RootDir != "" {
		if entries, err := os.ReadDir(v.HostPath(np)); err == nil {
			for _, ent := range entries {
				seen[ent.Name()] = true
			}
		}
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type ManifestProvider struct {
	Disabled bool
	Name     string
	MetaData map[string]string
}

type Env struct {
	VM        *vm.VM
	VFS       *VFS
	HTTPFetch func(method, url string, headers map[string]string, body []byte) HTTPResponse
	StartTime time.Time

	APKFiles          map[string][]byte
	lazyWebAssets     map[string]*zip.File
	lazyAPKEntries    map[string]*zip.File
	layoutXML         map[string]*dex.XMLNode
	inflating         map[string]bool
	SplitAPKPaths     []string
	SigningCerts      [][]byte
	ResTable          *dex.ResourceTable
	PkgName           string
	AppClassName      string
	MainActivityClass string
	applicationTheme  uint32
	activityThemes    map[string]uint32
	NativeActivityLib string
	VersionName       string
	VersionCode       int32
	AppMetaData       map[string]any
	Providers         []ManifestProvider
	Services          []ManifestProvider
	localServices     map[string]*localService
	AppObj            *vm.Object
	BaseCtx           *vm.Object
	ActThread         *vm.Object
	LoadedApk         *vm.Object
	MainAct           *vm.Object
	TopAct            *vm.Object
	activityStack     []activityScreen
	backgrounded      bool
	activityResults   map[*vm.Object][]activityResult
	activityIntents   map[*vm.Object][]vm.Val
	savingTask        bool
	sqliteDBs         *sqliteConnections
	smsRoleEligible   bool
	smsRoleHeld       bool
	MainThread        *vm.Object
	ActiveThread      *vm.Object
	threadSince       time.Duration
	DialTCP           func(host string, port int) (io.ReadWriteCloser, error)
	PreferHTTPBridge  bool

	activityLaunchModes map[string]activityLaunchInfo
	defaultTaskAffinity string
	foregroundTask      activityTaskInfo
	backgroundTasks     []activityTask
	activityTaskSerial  int32

	Prefs           map[string]map[string]any
	prefObjects     map[string]*vm.Object
	prefListeners   map[string][]*vm.Object
	SavePreferences  preferences.Save
	clipMu           sync.RWMutex
	Clipboard        string
	OnClipboardWrite func(text string)
	LastToast        string
	optionsMenuAct       *vm.Object
	optionsMenuGen       uint64
	optionsMenuChecked   uint64
	optionsMenuAvailable bool

	// UI & Ad Presentation state
	RootView             *ViewNode
	attachedRoot         *ViewNode
	animationTasks       []animationTask
	ActiveDialog         *DialogState
	dialogSerial         uint64
	OnAwaitDialog        func()
	NeedLayout           bool
	LayoutBusy           bool
	DidInitialLayout     bool
	measurePass          uint64
	PresentedActivity    *ActivityPresentation
	LastOpenedVideoPath  string
	ActiveWebHTML        string
	ActiveWebURL         string
	ActiveWebView        *vm.Object
	ActiveWebClient      *vm.Object
	WebJSInterfaces      map[string]*vm.Object
	OnEvalJS             func(script string)
	OnDocumentJS         func(script string, viewID, revision uint64)
	OnEvaluateJS         func(script string, viewID, revision, request uint64)
	webEvalSeq           uint64
	webCookies           guestcookie.Jar
	OnUIUpdate           func()
	OnOpenURL            func(url string)
	OnNeedVSync          func()
	LoadNativeLibrary    func(libName string) error
	OnBootNativeActivity func(libName string) error
	OpenNativeFD         func(path string, flags int) int32
	CloseNativeFD        func(fd int32)
	AllocArtDexFile      func(dexAddr, dexSize uint64) uint64
	AllocGuestMem        func(size int) (uint64, []byte)

	// Hardware Graphics & Audio Backends
	GLES     *gpu.GLESContext
	Canvas2D *gpu.Canvas2D
	Audio    *gpu.AudioBridge

	// Active Java Graphics Views, Surfaces, Choreographer & Input
	ActiveGLView      *vm.Object
	ActiveGLRenderer  *vm.Object
	GLSurfaceReady    bool
	ActiveSurfaceView *vm.Object
	ActiveCustomView  *vm.Object
	SurfaceCallbacks  []*vm.Object
	surfacePending    atomic.Bool
	pendingSurfaces   []*surfaceListener
	frameRequests     []frameRequest
	frameScratch      []frameRequest
	frameNumber       int64
	OnJavaFrame       func(delayMs int64)
	nextListRowToken  uint64
	observedScroll    *guestScrollObservation
	scrollPending     map[*vm.Object]bool
	propertyRuns      map[*propertyAnimator]*propertyRun
	FlutterViews      []*vm.Object
	FlutterViewWidth  map[uint32]bool
	TextureListeners  []*vm.Object
	NativeVSyncHook   func(tsMs float64)
	NativeTouchHook   func(action, pointerID int32, x, y float32)
	NativeKeyHook     func(action, keyCode int32)
	SurfaceWidth      int32
	SurfaceHeight     int32

	NativeKeyWithMetaHook func(action, keyCode, metaState, repeatCount int32)
	keyDownTimes          map[int32]int64

	// Hardware & Sensor Simulator (shared device profile, GPS, motion sensors, camera, mic)
	HW             *hwsim.State
	sensorRegs     []sensorReg
	locationRegs   []locationReg
	lastLocDeliver time.Time

	// Internal SQLite & Drawable URI cache
	sqlMu            sync.Mutex
	drawableURICache map[string]string
}

type ActivityPresentation struct {
	ActivityClass string
	ActivityObj   *vm.Object
	VideoURL      string
	VideoEnded    bool
	WebURL        string
	WebHTML       string
	MediaPlayer   *vm.Object
	VideoPlayer   *vm.Object
	Texts         []string
}

func NewEnv(v *vm.VM, vfs *VFS) *Env {
	hw := hwsim.New()
	if vfs != nil {
		vfs.HW = hw
	}
	e := &Env{
		VM:               v,
		VFS:              vfs,
		HW:               hw,
		StartTime:        time.Now(),
		APKFiles:         make(map[string][]byte),
		AppMetaData:      make(map[string]any),
		PkgName:          "app.wasmany.sandbox",
		Prefs:            make(map[string]map[string]any),
		WebJSInterfaces:  make(map[string]*vm.Object),
		SurfaceWidth:     760,
		SurfaceHeight:    1448,
		FlutterViewWidth: make(map[uint32]bool),
		GLES:             gpu.NewGLESContext(nil, 760, 1448),
		Canvas2D:         gpu.NewCanvas2D(nil, 760, 1448),
		Audio:            gpu.NewAudioBridge(nil),
	}
	e.HTTPFetch = defaultHTTPFetch
	v.OnMainTask = func(fn func()) {
		prev := e.ActiveThread
		e.setActiveThread(e.MainThread)
		defer func() { e.setActiveThread(prev) }()
		fn()
	}
	v.OnYieldSave = func() any {
		saved := e.ActiveThread
		// ActiveThread is shared VM state; clear it while the GIL is
		// released so the next GIL holder does not observe another
		// goroutine's Java thread identity.
		e.setActiveThread(nil)
		return saved
	}
	v.OnYieldRestore = func(saved any) {
		if th, ok := saved.(*vm.Object); ok {
			e.setActiveThread(th)
		} else {
			e.setActiveThread(nil)
		}
	}
	e.RegisterJDKLang()
	e.RegisterJDKUtilIO()
	e.RegisterJDKNetJSONXML()
	e.RegisterSQLite()
	e.RegisterAndroidCore()
	e.RegisterAndroidUIMedia()
	e.RegisterAndroidGraphics()
	e.registerHardwareAndDevicePrimitives()
	e.registerRSACryptoAndBigInteger()
	e.registerJavaMathDecimalAndExtras()
	e.registerXMLSerializerAndShortcutExtras()
	e.RegisterAndroidV06Compat()
	e.RegisterAndroidV07Compat()
	e.RegisterAndroidV0610Compat()
	e.RegisterAndroidLayout()
	e.registerVerticalScrollViews()
	e.registerListView()
	e.registerArrayAdapter()
	e.registerActivityResults()
	e.registerViewState()
	e.registerRoleManager()
	return e
}

// SplitAPK represents an additional Android App Bundle split APK (ABI, density, locale, or feature module).
type SplitAPK struct {
	Name  string
	Bytes []byte
}

// unwrapSplitArchive checks whether archiveBytes is an .apks / .xapk / .apkm container
// (a ZIP containing inner *.apk files instead of a top-level AndroidManifest.xml).
// If so, it extracts the base APK and all split APKs cleanly.
func unwrapSplitArchive(archiveBytes []byte) (baseBytes []byte, splits []SplitAPK, isBundle bool, err error) {
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return nil, nil, false, err
	}
	if isAABZipReader(zr) {
		b, sp, aerr := ConvertAABToAPK(archiveBytes)
		if aerr != nil {
			return nil, nil, true, aerr
		}
		return b, sp, true, nil
	}
	var innerAPKs []*zip.File
	for _, f := range zr.File {
		if f.Name == "AndroidManifest.xml" {
			return archiveBytes, nil, false, nil
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".apk") && !f.FileInfo().IsDir() {
			innerAPKs = append(innerAPKs, f)
		}
	}
	if len(innerAPKs) == 0 {
		return archiveBytes, nil, false, nil
	}
	baseIdx := -1
	type loadedInner struct {
		name   string
		bytes  []byte
		isBase bool
	}
	items := make([]loadedInner, 0, len(innerAPKs))
	for i, f := range innerAPKs {
		rc, oerr := f.Open()
		if oerr != nil {
			continue
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		bn := path.Base(f.Name)
		isB := strings.EqualFold(bn, "base.apk")
		if !isB && !strings.HasPrefix(strings.ToLower(bn), "split_") && !strings.HasPrefix(strings.ToLower(bn), "config.") {
			if iz, zerr := zip.NewReader(bytes.NewReader(b), int64(len(b))); zerr == nil {
				for _, e := range iz.File {
					if e.Name == "AndroidManifest.xml" {
						if mrc, merr := e.Open(); merr == nil {
							mb, _ := io.ReadAll(mrc)
							mrc.Close()
							if root, perr := dex.ParseAXML(mb); perr == nil && root != nil {
								if _, hasSplit := root.Attrs["split"]; !hasSplit {
									isB = true
								}
							}
						}
						break
					}
				}
			}
		}
		if isB && baseIdx < 0 {
			baseIdx = len(items)
		}
		items = append(items, loadedInner{name: bn, bytes: b, isBase: isB})
		_ = i
	}
	if len(items) == 0 {
		return nil, nil, true, fmt.Errorf("bundle archive contains no readable .apk files")
	}
	if baseIdx < 0 {
		baseIdx = 0
	}
	baseBytes = items[baseIdx].bytes
	for i, it := range items {
		if i == baseIdx {
			continue
		}
		splits = append(splits, SplitAPK{Name: it.name, Bytes: it.bytes})
	}
	return baseBytes, splits, true, nil
}

// SetClipboard updates the guest clipboard under a leaf lock without touching the VM GIL.
func (e *Env) SetClipboard(text string) {
	if e == nil {
		return
	}
	e.clipMu.Lock()
	e.Clipboard = text
	e.clipMu.Unlock()
}

// GetClipboard reads the guest clipboard under a leaf lock.
func (e *Env) GetClipboard() string {
	if e == nil {
		return ""
	}
	e.clipMu.RLock()
	defer e.clipMu.RUnlock()
	return e.Clipboard
}

func (e *Env) MountAPK(apkBytes []byte) error {
	base, splits, isBundle, err := unwrapSplitArchive(apkBytes)
	if err != nil {
		return fmt.Errorf("open apk zip: %w", err)
	}
	if isBundle {
		return e.MountAPKWithSplits(base, splits)
	}
	return e.MountAPKWithSplits(apkBytes, nil)
}

func (e *Env) MountAPKWithSplits(apkBytes []byte, splits []SplitAPK) error {
	largePkg := len(apkBytes) >= 48<<20
	if largePkg {
		prevGC := debug.SetGCPercent(40)
		defer debug.SetGCPercent(prevGC)
	}
	if IsAABArchive(apkBytes) {
		convBase, convSplits, cerr := ConvertAABToAPK(apkBytes)
		if cerr != nil {
			return cerr
		}
		apkBytes = convBase
		splits = append(convSplits, splits...)
	}
	zr, err := zip.NewReader(bytes.NewReader(apkBytes), int64(len(apkBytes)))
	if err != nil {
		return fmt.Errorf("open apk zip: %w", err)
	}
	e.layoutXML = nil
	e.lazyWebAssets = nil
	e.lazyAPKEntries = nil
	v1SigFiles := make(map[string][]byte)
	var dexNames []string
	dexFiles := make(map[string]*zip.File)
	var arscFile, protoARSCFile *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(f.Name, "META-INF/") && !strings.HasPrefix(f.Name, "META-INF/services/") {
			up := strings.ToUpper(f.Name)
			if f.UncompressedSize64 <= 64*1024 && (strings.HasSuffix(up, ".RSA") || strings.HasSuffix(up, ".DSA") || strings.HasSuffix(up, ".EC")) {
				if rc, err := f.Open(); err == nil {
					if sb, rerr := io.ReadAll(rc); rerr == nil {
						v1SigFiles[f.Name] = sb
					}
					rc.Close()
				}
			}
			continue
		}
		// Skip foreign-ABI native libraries (x86/x86_64/armeabi-v7a) on arm64-v8a runtime to save hundreds of MBs in universal APKs
		if strings.HasPrefix(f.Name, "lib/") && !strings.HasPrefix(f.Name, "lib/arm64-v8a/") {
			continue
		}
		if strings.HasPrefix(f.Name, "classes") && strings.HasSuffix(f.Name, ".dex") {
			dexNames = append(dexNames, f.Name)
			dexFiles[f.Name] = f
			continue
		}
		if f.Name == "resources.arsc" {
			arscFile = f
			continue
		}
		if f.Name == "resources.pb" {
			protoARSCFile = f
			continue
		}
		// For massive APKs (>48MB), defer decompression of large non-XML assets, raw resources, and native .so libs until requested
		if largePkg && f.UncompressedSize64 > 256*1024 && f.Name != "AndroidManifest.xml" && !strings.HasSuffix(f.Name, ".xml") {
			e.deferAPKEntry(f)
			if strings.HasPrefix(f.Name, "assets/") {
				e.deferWebAsset(f)
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, readErr := io.ReadAll(rc)
		rc.Close()
		if readErr != nil && strings.HasPrefix(f.Name, "assets/") {
			continue
		}
		e.APKFiles[f.Name] = b
		delete(e.lazyWebAssets, f.Name)
		delete(e.lazyAPKEntries, f.Name)
	}
	sort.Strings(dexNames)
	parsedDexes := make([]*dex.File, 0, len(dexNames))
	for idx, dn := range dexNames {
		zf := dexFiles[dn]
		delete(dexFiles, dn)
		rc, oerr := zf.Open()
		if oerr != nil {
			return fmt.Errorf("open %s: %w", dn, oerr)
		}
		rawDex, _ := io.ReadAll(rc)
		rc.Close()
		df, err := dex.Parse(dn, rawDex)
		rawDex = nil
		if err != nil {
			return fmt.Errorf("parse %s: %w", dn, err)
		}
		parsedDexes = append(parsedDexes, df)
		if largePkg && (idx+1)%4 == 0 {
			runtime.GC()
		}
	}
	dexFiles = nil
	if len(parsedDexes) > 0 {
		e.VM.BatchLoadDex(parsedDexes)
		e.applySingleProcessFrameworkHooks()
		parsedDexes = nil
		if largePkg {
			runtime.GC()
		}
	}
	sdk := 34
	if e.HW != nil {
		if version := e.HW.GetConfig().Device.SDKInt; version > 0 {
			sdk = version
		}
	}
	if arscFile != nil {
		if rc, oerr := arscFile.Open(); oerr == nil {
			rawARSC, _ := io.ReadAll(rc)
			rc.Close()
			if rt, err := dex.ParseARSCForSDK(rawARSC, sdk); err == nil {
				e.ResTable = rt
			}
			rawARSC = nil
			if largePkg {
				runtime.GC()
			}
		}
	} else if protoARSCFile != nil {
		if rc, oerr := protoARSCFile.Open(); oerr == nil {
			rawProtoARSC, _ := io.ReadAll(rc)
			rc.Close()
			if rt, err := dex.ParseProtoARSC(rawProtoARSC); err == nil {
				e.ResTable = rt
			}
			rawProtoARSC = nil
		}
	}
	// Overlay split APKs (ABI native libs, DPI/locale resources, dynamic feature DEXes)
	var splitMounted []SplitAPK
	for idx, sp := range splits {
		if len(sp.Bytes) == 0 {
			continue
		}
		szr, serr := zip.NewReader(bytes.NewReader(sp.Bytes), int64(len(sp.Bytes)))
		if serr != nil {
			continue
		}
		spName := sp.Name
		if spName == "" {
			spName = fmt.Sprintf("split_%d.apk", idx+1)
		}
		var splitDexNames []string
		splitDexData := map[string][]byte{}
		for _, f := range szr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			// Never overwrite base AndroidManifest.xml or base META-INF signing metadata
			if f.Name == "AndroidManifest.xml" || (strings.HasPrefix(f.Name, "META-INF/") && !strings.HasPrefix(f.Name, "META-INF/services/")) {
				continue
			}
			if strings.HasPrefix(f.Name, "lib/") && !strings.HasPrefix(f.Name, "lib/arm64-v8a/") {
				continue
			}
			if (largePkg || len(sp.Bytes) >= 16<<20) && f.UncompressedSize64 > 256*1024 &&
				f.Name != "resources.arsc" && f.Name != "resources.pb" &&
				!(strings.HasPrefix(f.Name, "classes") && strings.HasSuffix(f.Name, ".dex")) &&
				!strings.HasSuffix(f.Name, ".xml") {
				e.deferAPKEntry(f)
				if strings.HasPrefix(f.Name, "assets/") {
					e.deferWebAsset(f)
				}
				continue
			}
			rc, oerr := f.Open()
			if oerr != nil {
				continue
			}
			b, readErr := io.ReadAll(rc)
			rc.Close()
			if readErr != nil && strings.HasPrefix(f.Name, "assets/") {
				continue
			}
			if f.Name == "resources.arsc" || f.Name == "resources.pb" {
				if srt, rerr := dex.ParseARSCForSDK(b, sdk); rerr == nil {
					if e.ResTable == nil {
						e.ResTable = srt
					} else {
						e.ResTable.MergeFrom(srt)
					}
				}
				continue
			}
			if strings.HasPrefix(f.Name, "classes") && strings.HasSuffix(f.Name, ".dex") {
				key := fmt.Sprintf("%s:%s", spName, f.Name)
				splitDexNames = append(splitDexNames, key)
				splitDexData[key] = b
				continue
			}
			if strings.HasPrefix(f.Name, "META-INF/services/") && len(e.APKFiles[f.Name]) > 0 {
				b = append(append(e.APKFiles[f.Name], '\n'), b...)
			}
			// Overlay lib/*, assets/*, res/* (config splits enrich base entries)
			e.APKFiles[f.Name] = b
			delete(e.lazyWebAssets, f.Name)
			delete(e.lazyAPKEntries, f.Name)
		}
		sort.Strings(splitDexNames)
		for _, dn := range splitDexNames {
			if df, derr := dex.Parse(dn, splitDexData[dn]); derr == nil {
				e.VM.LoadDex(df)
			}
		}
		splitMounted = append(splitMounted, SplitAPK{Name: spName, Bytes: sp.Bytes})
	}
	// Parse AndroidManifest.xml to auto-discover package name, Application class, and launcher Activity
	if mb, ok := e.APKFiles["AndroidManifest.xml"]; ok {
		if root, err := dex.ParseAXML(mb); err == nil && root != nil {
			e.smsRoleEligible = qualifiesForSMSRole(root)
			if pkgAttr, ok := root.Attrs["package"]; ok && pkgAttr.RawValue != "" {
				e.PkgName = pkgAttr.RawValue
				e.VFS.EnsurePackageDirs(e.PkgName)
				if e.HW != nil {
					e.HW.SetAppPackage(e.PkgName)
				}
			}
			// Mount APK bytes at standard /data/app/<pkg>/base.apk and any split APKs + merged arm64-v8a .so libs
			apkPath := "/data/app/" + e.PkgName + "/base.apk"
			e.VFS.MountReadOnly(apkPath, apkBytes)
			e.SplitAPKPaths = nil
			for _, sp := range splitMounted {
				spPath := "/data/app/" + e.PkgName + "/" + sp.Name
				e.VFS.MountReadOnly(spPath, sp.Bytes)
				e.SplitAPKPaths = append(e.SplitAPKPaths, spPath)
			}
			for fn, fb := range e.APKFiles {
				if strings.HasPrefix(fn, "lib/arm64-v8a/") && strings.HasSuffix(fn, ".so") {
					base := strings.TrimPrefix(fn, "lib/arm64-v8a/")
					e.VFS.MountReadOnly("/data/app/"+e.PkgName+"/lib/arm64/"+base, fb)
				}
			}
			for fn := range e.lazyAPKEntries {
				if strings.HasPrefix(fn, "lib/arm64-v8a/") && strings.HasSuffix(fn, ".so") {
					entryName := fn
					base := strings.TrimPrefix(fn, "lib/arm64-v8a/")
					e.VFS.MountLazyReadOnly("/data/app/"+e.PkgName+"/lib/arm64/"+base, func() ([]byte, bool) {
						return e.ReadAPKEntry(entryName)
					})
				}
			}
			sigMap := e.APKFiles
			if len(v1SigFiles) > 0 {
				sigMap = v1SigFiles
			}
			e.SigningCerts = extractAPKSigningCerts(apkBytes, sigMap)
			if vn, ok := root.Attrs["versionName"]; ok && vn.RawValue != "" {
				e.VersionName = vn.RawValue
			}
			if vc, ok := root.Attrs["versionCode"]; ok && vc.Data > 0 {
				e.VersionCode = int32(vc.Data)
			}
			resolveCls := func(raw string) string {
				if raw == "" {
					return ""
				}
				if strings.HasPrefix(raw, ".") {
					return e.PkgName + raw
				}
				if !strings.Contains(raw, ".") {
					return e.PkgName + "." + raw
				}
				return raw
			}
			var firstAct string
			for _, ch := range root.Children {
				if ch.Tag == "application" {
					e.applicationTheme = ch.Attrs["theme"].Data
					e.defaultTaskAffinity = e.PkgName
					if attr, present := ch.Attrs["taskAffinity"]; present {
						e.defaultTaskAffinity = attr.RawValue
					}
					e.activityThemes = make(map[string]uint32)
					if a, ok := ch.Attrs["name"]; ok && a.RawValue != "" {
						e.AppClassName = resolveCls(a.RawValue)
					}
					for _, ac := range ch.Children {
						if ac.Tag == "meta-data" {
							k := ac.Attrs["name"].RawValue
							va := ac.Attrs["value"]
							if k != "" {
								switch va.DataType {
								case 0x10, 0x11: // INT_DEC, INT_HEX
									e.AppMetaData[k] = int32(va.Data)
								case 0x12: // INT_BOOLEAN
									e.AppMetaData[k] = va.Data != 0
								case 0x01: // REFERENCE
									if e.ResTable != nil {
										if ent, ok := e.ResTable.ByID[va.Data]; ok {
											if ent.StrVal != "" {
												e.AppMetaData[k] = ent.StrVal
											} else {
												e.AppMetaData[k] = int32(ent.Data)
											}
										}
									}
								default:
									e.AppMetaData[k] = va.RawValue
								}
							}
							continue
						}
						if ac.Tag == "provider" || ac.Tag == "service" {
							if pa, ok := ac.Attrs["name"]; ok && pa.RawValue != "" {
								mp := ManifestProvider{
									Name:     resolveCls(pa.RawValue),
									MetaData: make(map[string]string),
								}
								for _, mc := range ac.Children {
									if mc.Tag == "meta-data" {
										k := mc.Attrs["name"].RawValue
										va := mc.Attrs["value"]
										val := va.RawValue
										if val == "" && va.DataType == 1 && e.ResTable != nil {
											if ent, ok := e.ResTable.ByID[va.Data]; ok {
												val = ent.StrVal
											}
										}
										if k != "" {
											mp.MetaData[k] = val
										}
									}
								}
								if flag, ok := ac.Attrs["enabled"]; ok {
									mp.Disabled = flag.DataType == 0x12 && flag.Data == 0 || flag.RawValue == "false"
								}
								if ac.Tag == "service" {
									e.Services = append(e.Services, mp)
								} else {
									e.Providers = append(e.Providers, mp)
								}
							}
							continue
						}
						if ac.Tag != "activity" && ac.Tag != "activity-alias" {
							continue
						}
						na, ok := ac.Attrs["name"]
						if !ok || na.RawValue == "" {
							continue
						}
						cls := resolveCls(na.RawValue)
						if ac.Tag == "activity-alias" {
							if ta, ok := ac.Attrs["targetActivity"]; ok && ta.RawValue != "" {
								cls = resolveCls(ta.RawValue)
							}
						}
						e.readActivityLaunchMode(vm.ClassNameToDescriptor(cls), ac)
						if id := ac.Attrs["theme"].Data; id != 0 {
							e.activityThemes[vm.ClassNameToDescriptor(cls)] = id
						}
						if firstAct == "" {
							firstAct = cls
						}
						isMain, isLauncher := false, false
						actLib := ""
						for _, inf := range ac.Children {
							if inf.Tag == "meta-data" {
								if inf.Attrs["name"].RawValue == "android.app.lib_name" && inf.Attrs["value"].RawValue != "" {
									actLib = inf.Attrs["value"].RawValue
								}
								continue
							}
							if inf.Tag != "intent-filter" {
								continue
							}
							for _, sub := range inf.Children {
								if sub.Tag == "action" && sub.Attrs["name"].RawValue == "android.intent.action.MAIN" {
									isMain = true
								}
								if sub.Tag == "category" && sub.Attrs["name"].RawValue == "android.intent.category.LAUNCHER" {
									isLauncher = true
								}
							}
						}
						if isMain && isLauncher {
							e.MainActivityClass = cls
							if actLib != "" {
								e.NativeActivityLib = actLib
							}
						} else if actLib != "" && e.NativeActivityLib == "" {
							e.NativeActivityLib = actLib
						}
					}
				}
			}
			if e.MainActivityClass == "" {
				e.MainActivityClass = firstAct
			}
		}
	}
	e.refreshMountedApplication()
	return nil
}

// Boot launches the APK's Application (defaulting to android.app.Application) and Launcher Activity automatically.
func (e *Env) Boot() error {
	return e.boot(nil)
}

func (e *Env) boot(snapshot []byte) error {
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()

	var state *restoredActivityTasks
	if snapshot != nil {
		restored, err := e.restoreActivityState(snapshot)
		if err != nil {
			return err
		}
		state = restored
	}
	appDesc := "Landroid/app/Application;"
	if e.AppClassName != "" {
		appDesc = vm.ClassNameToDescriptor(e.AppClassName)
	}
	e.VM.EnsureStubClassExtends(e.VM.ResolveClass(appDesc), e.VM.ResolveClass("Landroid/app/Application;"))
	appObj := e.VM.NewObject(appDesc)
	e.AppObj = appObj
	baseCtx := e.BaseCtx
	if baseCtx == nil {
		baseCtx = appObj
	}
	if e.LoadedApk != nil {
		e.LoadedApk.SetField("mApplication", vm.RefVal(appObj))
	}
	if e.ActThread != nil {
		e.ActThread.SetField("mInitialApplication", vm.RefVal(appObj))
		if listObj := e.ActThread.GetField("mAllApplications").Ref; listObj != nil {
			if sl, ok := listObj.Data.(*[]vm.Val); ok && sl != nil {
				*sl = append(*sl, vm.RefVal(appObj))
			}
		}
	}
	appObj.SetField("mBase", vm.RefVal(baseCtx))
	if initM := e.VM.LookupDirectOrStatic(appDesc, "<init>", "()V"); initM != nil {
		if _, exc := e.VM.ExecMethod(initM, appObj, nil); exc != nil {
			e.VM.Log("[boot] Application.<init> exc: %s", e.VM.FormatException(exc))
		}
	}
	if abm := e.VM.LookupVirtual(appObj.Class, "attachBaseContext", "(Landroid/content/Context;)V"); abm != nil && abm.Code != nil {
		if _, exc := e.VM.ExecMethod(abm, appObj, []vm.Val{vm.RefVal(baseCtx)}); exc != nil {
			e.VM.Log("[boot] Application.attachBaseContext exc: %s", e.VM.FormatException(exc))
		}
	}
	// Run manifest ContentProviders (e.g. androidx.startup.InitializationProvider) before Application.onCreate()
	for _, prov := range e.Providers {
		pDesc := vm.ClassNameToDescriptor(prov.Name)
		if e.VM.LookupDirectOrStatic(pDesc, "<init>", "()V") == nil {
			continue
		}
		pObj := e.VM.NewObject(pDesc)
		if initM := e.VM.LookupDirectOrStatic(pDesc, "<init>", "()V"); initM != nil {
			_, _ = e.VM.ExecMethod(initM, pObj, nil)
		}
		if _, exc := e.VM.CallVirtual(pObj, "onCreate", "()Z"); exc != nil {
			e.VM.Log("[provider] %s.onCreate exc: %s", prov.Name, e.VM.FormatException(exc))
		}
	}
	if _, exc := e.VM.CallVirtual(appObj, "onCreate", "()V"); exc != nil {
		e.VM.Log("[boot] Application.onCreate exc: %s", e.VM.FormatException(exc))
	}
	// If a wrapper Application replaced ActivityThread.mInitialApplication with the real Application, adopt it.
	if e.ActThread != nil {
		if realApp := e.ActThread.GetField("mInitialApplication").Ref; realApp != nil {
			e.AppObj = realApp
		}
	}
	// Generic delegate Application fallback: if the manifest declared a wrapper Application
	// (via standard delegate meta-data or a Protected<AppName> wrapper class) whose native hook
	// did not swap mInitialApplication, instantiate the concrete DEX Application subclass.
	if e.AppObj == appObj && e.AppClassName != "" {
		var candNames []string
		for _, mk := range []string{"DELEGATE_APPLICATION_CLASS_NAME", "APP_CLASS_NAME", "REAL_APPLICATION", "application_name"} {
			if sv, ok := e.AppMetaData[mk].(string); ok && sv != "" {
				if strings.HasPrefix(sv, ".") {
					sv = e.PkgName + sv
				}
				candNames = append(candNames, sv)
			}
		}
		if dot := strings.LastIndexByte(e.AppClassName, '.'); dot >= 0 {
			simple := e.AppClassName[dot+1:]
			if strings.HasPrefix(simple, "Protected") && len(simple) > len("Protected") {
				candNames = append(candNames, e.AppClassName[:dot+1]+strings.TrimPrefix(simple, "Protected"))
			}
		}
		appBaseCls := e.VM.ResolveClass("Landroid/app/Application;")
		for _, cn := range candNames {
			cDesc := vm.ClassNameToDescriptor(cn)
			if cDesc == appDesc {
				continue
			}
			cCls := e.VM.FindDefinedClass(cDesc)
			if cCls == nil || cCls.IsHost || cCls.IsStub || (appBaseCls != nil && !e.VM.IsAssignableFrom(cCls, appBaseCls)) {
				continue
			}
			realApp := e.VM.NewObject(cDesc)
			realApp.SetField("mBase", vm.RefVal(baseCtx))
			e.AppObj = realApp
			if e.LoadedApk != nil {
				e.LoadedApk.SetField("mApplication", vm.RefVal(realApp))
			}
			if e.ActThread != nil {
				e.ActThread.SetField("mInitialApplication", vm.RefVal(realApp))
				if listObj := e.ActThread.GetField("mAllApplications").Ref; listObj != nil {
					if sl, ok := listObj.Data.(*[]vm.Val); ok && sl != nil {
						*sl = append(*sl, vm.RefVal(realApp))
					}
				}
			}
			if initM := e.VM.LookupDirectOrStatic(cDesc, "<init>", "()V"); initM != nil {
				if _, exc := e.VM.ExecMethod(initM, realApp, nil); exc != nil {
					e.VM.Log("[boot] Delegate Application.<init> exc: %s", e.VM.FormatException(exc))
				}
			}
			if abm := e.VM.LookupVirtual(realApp.Class, "attachBaseContext", "(Landroid/content/Context;)V"); abm != nil && abm.Code != nil {
				if _, exc := e.VM.ExecMethod(abm, realApp, []vm.Val{vm.RefVal(baseCtx)}); exc != nil {
					e.VM.Log("[boot] Delegate Application.attachBaseContext exc: %s", e.VM.FormatException(exc))
				}
			}
			if _, exc := e.VM.CallVirtual(realApp, "onCreate", "()V"); exc != nil {
				e.VM.Log("[boot] Delegate Application.onCreate exc: %s", e.VM.FormatException(exc))
			}
			break
		}
	}
	e.VM.DrainQueues(100)
	if e.MainActivityClass == "" {
		return fmt.Errorf("no launcher activity found in AndroidManifest.xml")
	}
	// If this APK launches android.app.NativeActivity (or has android.app.lib_name and no DEX Activity class),
	// bootstrap the native ARM64 ANativeActivity_onCreate entrypoint directly!
	if state == nil && e.NativeActivityLib != "" && e.OnBootNativeActivity != nil {
		actDescCheck := vm.ClassNameToDescriptor(e.MainActivityClass)
		hasDexAct := e.VM.LookupDirectOrStatic(actDescCheck, "onCreate", "(Landroid/os/Bundle;)V") != nil
		if e.MainActivityClass == "android.app.NativeActivity" || !hasDexAct {
			e.MainAct = e.VM.NewObject("Landroid/app/NativeActivity;")
			e.TopAct = e.MainAct
			if err := e.OnBootNativeActivity(e.NativeActivityLib); err != nil {
				return err
			}
			e.VM.DrainQueues(2000)
			if e.OnUIUpdate != nil {
				e.OnUIUpdate()
			}
			return nil
		}
	}
	if state != nil {
		if e.TopAct != nil {
			return fmt.Errorf("application launched an activity before restoring its saved task")
		}
		act := e.activateRestoredActivityTask(state)
		if ex := e.resumeActivity(act); ex != nil {
			return fmt.Errorf("restore activity task: %s", e.VM.FormatException(ex))
		}
	} else {
		actDesc := vm.ClassNameToDescriptor(e.MainActivityClass)
		if actBase := e.VM.ResolveClass("Landroid/app/Activity;"); actBase != nil {
			if actCls := e.VM.ResolveClass(actDesc); actCls != nil && !e.VM.IsAssignableFrom(actCls, actBase) {
				e.VM.EnsureStubClassExtends(actCls, actBase)
			}
		}
		act := e.VM.NewObject(actDesc)
		e.MainAct, e.TopAct = act, act
		e.foregroundTask = e.newActivityTask(act.Class.Descriptor, true)
		act.SetField("_taskID", vm.IntVal(e.foregroundTask.ID))
		e.initializeActivity(act, vm.NullVal())
		e.resumeActivity(act)
	}
	e.VM.DrainQueues(2000)
	e.LayoutIfNeeded()
	// Kick initial GLSurfaceView / SurfaceView / custom Canvas onDraw frame if present
	e.NotifySurfaceReady()
	if e.OnUIUpdate != nil {
		e.OnUIUpdate()
	}
	return nil
}

func (e *Env) dispatchLifecycleCallbacks(act *vm.Object, method, desc string, args ...vm.Val) {
	if method == "onActivityDestroyed" {
		e.releaseServiceConnections(act, nil)
	}
	var all []*vm.Object
	if act != nil {
		if list, ok := act.Data.([]*vm.Object); ok {
			all = append(all, list...)
		}
	}
	if e.AppObj != nil {
		if list, ok := e.AppObj.Data.([]*vm.Object); ok {
			all = append(all, list...)
		}
	}
	for _, cb := range all {
		if m := e.VM.LookupVirtual(cb.Class, method, desc); m != nil && (m.Code != nil || m.Native != nil) {
			if _, exc := e.VM.ExecMethod(m, cb, args); exc != nil {
				e.VM.Log("[lifecycle] %s.%s exc: %s", cb.Class.Descriptor, method, e.VM.FormatException(exc))
			}
		}
	}
}

func (e *Env) NoteOpenedMediaFile(p string, data []byte) {
	if p == "" || len(data) < 12 {
		return
	}
	// Detect standard container magic bytes: ISO BMFF / MP4 / MOV ('ftyp' at offset 4)
	// or Matroska / WebM (EBML header 0x1A 0x45 0xDF 0xA3).
	isMP4 := data[4] == 'f' && data[5] == 't' && data[6] == 'y' && data[7] == 'p'
	isWebM := data[0] == 0x1a && data[1] == 0x45 && data[2] == 0xdf && data[3] == 0xa3
	if isMP4 || isWebM {
		e.LastOpenedVideoPath = e.VFS.Norm(p)
	}
}

func defaultHTTPFetch(method, targetURL string, headers map[string]string, body []byte) HTTPResponse {
	if method == "" {
		method = "GET"
	}
	var rdr io.Reader
	if len(body) > 0 {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, targetURL, rdr)
	if err != nil {
		return HTTPResponse{Err: err}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36")
	timeout := 30 * time.Second
	for k, val := range headers {
		req.Header.Set(k, val)
		if strings.EqualFold(k, "X-Accept-Response-Streaming") && strings.EqualFold(strings.TrimSpace(val), "true") {
			timeout = 3 * time.Second
		}
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return HTTPResponse{Err: err}
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(resp.Body)
	hdrs := make(map[string]string)
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			hdrs[k] = vals[0]
		}
	}
	return HTTPResponse{
		StatusCode: resp.StatusCode,
		Headers:    hdrs,
		Body:       rb,
		Err:        err,
	}
}
