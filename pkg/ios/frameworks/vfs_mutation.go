package frameworks

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

var (
	errFileIsDirectory  = errors.New("is a directory")
	errFileNotDirectory = errors.New("not a directory")
)

// fileType is called with the VFS map locked. Host-backed VFS uses the disk as
// the source of truth because native guest libraries can update files there.
func (v *VFS) fileType(clean string) (bool, error) {
	if v.HostRoot != "" {
		info, err := os.Stat(v.HostPath(clean))
		if err == nil {
			return info.IsDir(), nil
		}
		if _, ok := v.lazyFiles[clean]; ok {
			return false, nil
		}
		return false, err
	}
	if _, ok := v.Files[clean]; ok {
		return false, nil
	}
	if _, ok := v.lazyFiles[clean]; ok {
		return false, nil
	}
	if v.Dirs[clean] {
		return true, nil
	}
	return false, fs.ErrNotExist
}

func (v *VFS) MkdirAll(guestPath string) {
	_ = v.makeDir(guestPath, true, true)
}

func (v *VFS) MkdirAllSilent(guestPath string) {
	_ = v.makeDir(guestPath, true, false)
}

func (v *VFS) makeDir(guestPath string, intermediate, notify bool) error {
	if guestPath == "" {
		return fs.ErrInvalid
	}
	c := v.clean(guestPath)
	v.changeMu.Lock()
	defer v.changeMu.Unlock()
	v.mu.Lock()
	created, err := v.makeDirLocked(c, intermediate)
	v.mu.Unlock()
	if created && notify && v.OnChange != nil {
		v.OnChange("mkdir", c, nil)
	}
	return err
}

func (v *VFS) makeDirLocked(clean string, intermediate bool) (bool, error) {
	isDir, err := v.fileType(clean)
	if err == nil {
		if isDir {
			return false, nil
		}
		return false, fs.ErrExist
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if v.HostRoot != "" {
		if intermediate || clean == "/" {
			err = os.MkdirAll(v.HostPath(clean), 0755)
		} else {
			err = os.Mkdir(v.HostPath(clean), 0755)
		}
		if err != nil {
			return false, err
		}
		for p := clean; !v.Dirs[p]; p = path.Dir(p) {
			v.Dirs[p] = true
			if p == "/" {
				break
			}
		}
		return true, nil
	}
	if clean != "/" {
		parent := path.Dir(clean)
		if intermediate {
			if _, err := v.makeDirLocked(parent, true); err != nil {
				return false, err
			}
		} else if err := v.requireDirectory(parent); err != nil {
			return false, err
		}
	}
	v.Dirs[clean] = true
	return true, nil
}

func (v *VFS) requireDirectory(clean string) error {
	isDir, err := v.fileType(clean)
	if err == nil && !isDir {
		return errFileNotDirectory
	}
	return err
}

type fileWriteOptions struct {
	parents, notify   bool
	atomic, exclusive bool
}

func (v *VFS) WriteFile(guestPath string, data []byte) {
	_ = v.storeFile(guestPath, bytes.Clone(data), fileWriteOptions{parents: true, notify: true})
}

func (v *VFS) WriteFileSilent(guestPath string, data []byte) {
	_ = v.storeFile(guestPath, bytes.Clone(data), fileWriteOptions{parents: true})
}

// storeFile takes ownership of its input. After publishing it, VFS never
// mutates the buffer.
func (v *VFS) storeFile(guestPath string, data []byte, opts fileWriteOptions) error {
	if guestPath == "" {
		return fs.ErrInvalid
	}
	c := v.clean(guestPath)
	v.changeMu.Lock()
	defer v.changeMu.Unlock()
	v.mu.Lock()
	err := v.writeLocked(c, data, opts)
	v.mu.Unlock()
	if err == nil && opts.notify && v.OnChange != nil {
		v.OnChange("write", c, data)
	}
	return err
}

func (v *VFS) writeLocked(c string, data []byte, opts fileWriteOptions) error {
	isDir, err := v.fileType(c)
	if err == nil {
		if opts.exclusive {
			return fs.ErrExist
		}
		if isDir {
			return errFileIsDirectory
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	parent := path.Dir(c)
	if opts.parents {
		if _, err := v.makeDirLocked(parent, true); err != nil {
			return err
		}
	} else if err := v.requireDirectory(parent); err != nil {
		return err
	}
	if v.HostRoot != "" {
		if err := writeHostFile(v.HostPath(c), data, opts); err != nil {
			return err
		}
	}
	v.Files[c] = data
	delete(v.lazyFiles, c)
	delete(v.lazySizes, c)
	return nil
}

func writeHostFile(dst string, data []byte, opts fileWriteOptions) error {
	if !opts.atomic && !opts.exclusive {
		return os.WriteFile(dst, data, 0644)
	}
	var file *os.File
	var err error
	if opts.atomic {
		file, err = os.CreateTemp(filepath.Dir(dst), ".wasmany-write-*")
	} else {
		file, err = os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	}
	if err != nil {
		return err
	}
	staged := file.Name()
	if opts.atomic {
		defer os.Remove(staged)
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		if !opts.atomic && opts.exclusive {
			_ = os.Remove(staged)
		}
		return err
	}
	if !opts.atomic {
		return nil
	}
	if opts.exclusive {
		return os.Link(staged, dst)
	}
	return os.Rename(staged, dst)
}

func (v *VFS) Remove(guestPath string) bool {
	err := v.removeItem(guestPath, true)
	return err == nil || errors.Is(err, fs.ErrNotExist)
}

func (v *VFS) RemoveSilent(guestPath string) bool {
	err := v.removeItem(guestPath, false)
	return err == nil || errors.Is(err, fs.ErrNotExist)
}

func (v *VFS) removeItem(guestPath string, notify bool) error {
	c := v.clean(guestPath)
	if c == "/" {
		return fs.ErrInvalid
	}
	v.changeMu.Lock()
	defer v.changeMu.Unlock()
	v.mu.Lock()
	err := v.removeLocked(c)
	v.mu.Unlock()
	if err == nil && notify && v.OnChange != nil {
		v.OnChange("remove", c, nil)
	}
	return err
}

func (v *VFS) removeLocked(c string) error {
	isDir, err := v.fileType(c)
	if err != nil {
		return err
	}
	if v.HostRoot != "" {
		if err := os.RemoveAll(v.HostPath(c)); err != nil {
			return err
		}
	}
	delete(v.Files, c)
	delete(v.lazyFiles, c)
	delete(v.lazySizes, c)
	if isDir {
		delete(v.Dirs, c)
		prefix := c + "/"
		for p := range v.Files {
			if strings.HasPrefix(p, prefix) {
				delete(v.Files, p)
			}
		}
		for p := range v.lazyFiles {
			if strings.HasPrefix(p, prefix) {
				delete(v.lazyFiles, p)
				delete(v.lazySizes, p)
			}
		}
		for p := range v.Dirs {
			if strings.HasPrefix(p, prefix) {
				delete(v.Dirs, p)
			}
		}
	}
	return nil
}

type vfsChange struct {
	op, path string
	data     []byte
}

func (v *VFS) moveItem(from, to string) error {
	return v.transferItem(from, to, true)
}

func (v *VFS) copyItem(from, to string) error {
	return v.transferItem(from, to, false)
}

func (v *VFS) transferItem(from, to string, move bool) error {
	if from == "" || to == "" {
		return fs.ErrInvalid
	}
	src, dst := v.clean(from), v.clean(to)
	if src == "/" || dst == "/" || strings.HasPrefix(dst, src+"/") {
		return fs.ErrInvalid
	}
	v.changeMu.Lock()
	defer v.changeMu.Unlock()
	v.mu.Lock()
	changes, err := v.transferLocked(src, dst, move)
	v.mu.Unlock()
	if err == nil && v.OnChange != nil {
		for _, change := range changes {
			v.OnChange(change.op, change.path, change.data)
		}
		if move {
			v.OnChange("remove", src, nil)
		}
	}
	return err
}

func (v *VFS) materializeLazySubtreeLocked(src string, isDir bool) error {
	type lazyItem struct {
		p  string
		fn func() ([]byte, error)
	}
	var targets []lazyItem
	if !isDir {
		if fn := v.lazyFiles[src]; fn != nil {
			targets = append(targets, lazyItem{p: src, fn: fn})
		}
	} else {
		prefix := src + "/"
		for p, fn := range v.lazyFiles {
			if strings.HasPrefix(p, prefix) && fn != nil {
				targets = append(targets, lazyItem{p: p, fn: fn})
			}
		}
	}
	for _, item := range targets {
		b, err := item.fn()
		if err != nil {
			return err
		}
		if v.HostRoot != "" {
			hp := v.HostPath(item.p)
			if err := os.MkdirAll(filepath.Dir(hp), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(hp, b, 0644); err != nil {
				return err
			}
		}
		v.Files[item.p] = b
		delete(v.lazyFiles, item.p)
		delete(v.lazySizes, item.p)
	}
	return nil
}

func (v *VFS) transferLocked(src, dst string, move bool) ([]vfsChange, error) {
	isDir, err := v.fileType(src)
	if err != nil {
		return nil, err
	}
	if _, err := v.fileType(dst); err == nil {
		return nil, fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := v.requireDirectory(path.Dir(dst)); err != nil {
		return nil, err
	}
	if err := v.materializeLazySubtreeLocked(src, isDir); err != nil {
		return nil, err
	}

	if !move && v.HostRoot != "" {
		changes, err := hostTransferChanges(v.HostPath(src), dst)
		if err != nil {
			return nil, err
		}
		for i, ch := range changes {
			if ch.op == "mkdir" {
				err = os.Mkdir(v.HostPath(ch.path), 0755)
			} else {
				err = writeHostFile(v.HostPath(ch.path), ch.data, fileWriteOptions{exclusive: true})
			}
			if err != nil {
				// Roll back only entries created by this copy.
				for k := i - 1; k >= 0; k-- {
					_ = os.Remove(v.HostPath(changes[k].path))
				}
				return nil, err
			}
		}
		for _, ch := range changes {
			if ch.op == "mkdir" {
				v.Dirs[ch.path] = true
			} else {
				v.Files[ch.path] = ch.data
			}
		}
		return changes, nil
	}

	var changes []vfsChange
	if v.HostRoot != "" {
		if v.OnChange != nil {
			changes, err = hostTransferChanges(v.HostPath(src), dst)
			if err != nil {
				return nil, err
			}
		}
		if err := os.Rename(v.HostPath(src), v.HostPath(dst)); err != nil {
			return nil, err
		}
	}
	if !isDir {
		b, ok := v.Files[src]
		if move {
			delete(v.Files, src)
		}
		if ok {
			v.Files[dst] = b
		}
		if v.HostRoot == "" && v.OnChange != nil {
			changes = []vfsChange{{"write", dst, b}}
		}
		return changes, nil
	}

	// Published in-memory contents are immutable. Both names can share a
	// buffer until a writer replaces one of them.
	prefix := src + "/"
	for p, b := range v.Files {
		if strings.HasPrefix(p, prefix) {
			target := dst + p[len(src):]
			if move {
				delete(v.Files, p)
			}
			v.Files[target] = b
			if v.HostRoot == "" && v.OnChange != nil {
				changes = append(changes, vfsChange{"write", target, b})
			}
		}
	}
	if move {
		delete(v.Dirs, src)
	}
	v.Dirs[dst] = true
	for p := range v.Dirs {
		if strings.HasPrefix(p, prefix) {
			target := dst + p[len(src):]
			if move {
				delete(v.Dirs, p)
			}
			v.Dirs[target] = true
			if v.HostRoot == "" && v.OnChange != nil {
				changes = append(changes, vfsChange{"mkdir", target, nil})
			}
		}
	}
	if v.HostRoot == "" && v.OnChange != nil {
		changes = append(changes, vfsChange{"mkdir", dst, nil})
		sort.Slice(changes, func(i, j int) bool { return changes[i].path < changes[j].path })
	}
	return changes, nil
}

func hostTransferChanges(src, dst string) ([]vfsChange, error) {
	var changes []vfsChange
	err := filepath.WalkDir(src, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := dst + filepath.ToSlash(p[len(src):])
		if entry.IsDir() {
			changes = append(changes, vfsChange{"mkdir", target, nil})
			return nil
		}
		if !entry.Type().IsRegular() {
			return fs.ErrInvalid
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		changes = append(changes, vfsChange{"write", target, b})
		return nil
	})
	return changes, err
}
