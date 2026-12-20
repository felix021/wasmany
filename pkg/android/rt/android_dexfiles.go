package rt

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
)

const (
	maxDexPathBytes      = 128 << 20
	maxDexEntryBytes     = 64 << 20
	maxExpandedDexBytes  = 128 << 20
	maxDexArchiveEntries = 16384
	maxDexFiles          = 128
)

func readVFSClassPathFile(vfs *VFS, name string) ([]byte, error) {
	if vfs == nil || name == "" || strings.ContainsRune(name, 0) {
		return nil, fmt.Errorf("invalid DEX path")
	}
	p := vfs.Norm(name)
	vfs.SyncPath(p)
	vfs.mu.RLock()
	data, exists := vfs.Files[p]
	vfs.mu.RUnlock()
	if exists {
		if len(data) > maxDexPathBytes {
			return nil, fmt.Errorf("DEX path exceeds %d bytes", maxDexPathBytes)
		}
		return data, nil
	}
	if vfs.RootDir == "" {
		return nil, os.ErrNotExist
	}
	// Persisted VFS files are readable only through the sandbox root. In
	// particular, a symlink inside the backing directory cannot escape it.
	root, err := os.OpenRoot(vfs.RootDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	relative := strings.TrimPrefix(p, "/")
	info, err := root.Stat(relative)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxDexPathBytes {
		return nil, fmt.Errorf("invalid or oversized DEX file")
	}
	f, err := root.Open(relative)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBoundedDexBytes(f, maxDexPathBytes)
}

func readBoundedDexBytes(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("DEX data exceeds %d bytes", limit)
	}
	return data, nil
}

func dexArchiveIndex(name string) int {
	if name == "classes.dex" {
		return 1
	}
	if !strings.HasPrefix(name, "classes") || !strings.HasSuffix(name, ".dex") {
		return 0
	}
	s := name[len("classes") : len(name)-len(".dex")]
	i, err := strconv.Atoi(s)
	if err != nil || i < 2 || strconv.Itoa(i) != s {
		return 0
	}
	return i
}

// Check the central directory before archive/zip allocates per-entry state.
// Android APKs and DEX JARs use ordinary single-disk ZIP at these size limits.
func validateDexZipDirectory(raw []byte) error {
	const endHeader = 22
	for i := len(raw) - endHeader; i >= max(0, len(raw)-endHeader-65535); i-- {
		if string(raw[i:i+4]) != "PK\x05\x06" || i+endHeader+int(binary.LittleEndian.Uint16(raw[i+20:])) != len(raw) {
			continue
		}
		end := raw[i:]
		count := int(binary.LittleEndian.Uint16(end[10:]))
		offset := uint64(binary.LittleEndian.Uint32(end[16:]))
		size := uint64(binary.LittleEndian.Uint32(end[12:]))
		if count > maxDexArchiveEntries || binary.LittleEndian.Uint32(end[4:]) != 0 ||
			int(binary.LittleEndian.Uint16(end[8:])) != count || offset+size != uint64(i) {
			break
		}
		dir := raw[int(offset):i]
		for j := 0; j < count; j++ {
			if len(dir) < 46 || string(dir[:4]) != "PK\x01\x02" {
				return fmt.Errorf("invalid ZIP central directory entry")
			}
			n := 46 + int(binary.LittleEndian.Uint16(dir[28:])) + int(binary.LittleEndian.Uint16(dir[30:])) +
				int(binary.LittleEndian.Uint16(dir[32:]))
			if n > len(dir) {
				return fmt.Errorf("truncated ZIP central directory entry")
			}
			dir = dir[n:]
		}
		if len(dir) == 0 {
			return nil
		}
		break
	}
	return fmt.Errorf("invalid or oversized ZIP central directory")
}

func parseClassPathDex(label string, raw []byte) (_ *dex.File, err error) {
	if len(raw) < 112 || len(raw) > maxDexEntryBytes || string(raw[:4]) != "dex\n" {
		return nil, fmt.Errorf("invalid DEX header")
	}
	fileSize := uint64(binary.LittleEndian.Uint32(raw[32:]))
	headerSize := uint64(binary.LittleEndian.Uint32(raw[36:]))
	if fileSize != uint64(len(raw)) || (headerSize != 112 && headerSize != 120) ||
		headerSize > fileSize || binary.LittleEndian.Uint32(raw[40:]) != 0x12345678 {
		return nil, fmt.Errorf("invalid DEX size or byte order")
	}
	for i, width := range []uint64{4, 4, 12, 8, 8, 32} {
		count := uint64(binary.LittleEndian.Uint32(raw[56+i*8:]))
		offset := uint64(binary.LittleEndian.Uint32(raw[60+i*8:]))
		if offset+count*width > fileSize || count != 0 && offset < headerSize {
			return nil, fmt.Errorf("DEX header table outside file")
		}
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("invalid DEX metadata: %v", p)
		}
	}()
	return dex.Parse(label, raw)
}

func parseDexClassPathFile(label string, raw []byte) ([]*dex.File, error) {
	if !bytes.HasPrefix(raw, []byte("PK")) {
		f, err := parseClassPathDex(label, raw)
		if err != nil {
			return nil, err
		}
		return []*dex.File{f}, nil
	}
	if err := validateDexZipDirectory(raw); err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	type entry struct {
		index int
		file  *zip.File
	}
	var entries []entry
	var total uint64
	for _, file := range archive.File {
		if index := dexArchiveIndex(file.Name); index != 0 {
			n := file.UncompressedSize64
			if !file.Mode().IsRegular() || len(entries) == maxDexFiles || n > maxDexEntryBytes || total+n > maxExpandedDexBytes {
				return nil, fmt.Errorf("DEX archive exceeds file or expanded size limits")
			}
			total += n
			entries = append(entries, entry{index, file})
		}
	}
	slices.SortFunc(entries, func(a, b entry) int { return a.index - b.index })
	if len(entries) == 0 || entries[0].index != 1 {
		return nil, fmt.Errorf("archive has no classes.dex")
	}
	var files []*dex.File
	for i, item := range entries {
		if i != 0 && item.index == entries[i-1].index {
			return nil, fmt.Errorf("duplicate DEX entry %s", item.file.Name)
		}
		r, err := item.file.Open()
		if err != nil {
			return nil, err
		}
		data, err := readBoundedDexBytes(r, int64(item.file.UncompressedSize64))
		r.Close()
		if err != nil {
			return nil, err
		}
		f, err := parseClassPathDex(label+":"+item.file.Name, data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", item.file.Name, err)
		}
		files = append(files, f)
	}
	return files, nil
}
