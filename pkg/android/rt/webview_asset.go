package rt

import (
	"archive/zip"
	"hash/crc32"
	"io"
	"net/url"
	"path"
	"strings"
)

const (
	webAssetRoot     = "/android_asset/"
	maxWebAssetBytes = 32 << 20
)

// webFilePath decodes the URL path once. Queries and fragments belong to the
// document URL, not its file name.
func webFilePath(raw string, assetsOnly bool) (string, int32) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Opaque != "" ||
		!strings.HasPrefix(u.Path, "/") || u.User != nil ||
		(u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || strings.IndexByte(u.Path, 0) >= 0 {
		return "", webErrorBadURL
	}
	if strings.HasSuffix(u.Path, "/") {
		return "", webErrorFileNotFound
	}
	assetPath := strings.HasPrefix(strings.TrimLeft(u.Path, "/"), webAssetRoot[1:])
	p := path.Clean(u.Path)
	// A request into the APK asset namespace must not fall through to VFS.
	if p == "/android_asset" || (assetPath && !strings.HasPrefix(p, webAssetRoot)) ||
		(assetsOnly && (!assetPath || u.OmitHost)) {
		return "", webErrorFileNotFound
	}
	return p, 0
}

// ReadWebAsset reads an APK or split entry addressed by a file:// URL in
// /android_asset/. It returns the original binary bytes, which callers must
// treat as read-only. Empty entries return ok=true.
func (e *Env) ReadWebAsset(rawURL string) ([]byte, bool) {
	p, code := webFilePath(rawURL, true)
	name, ok := strings.CutPrefix(p, webAssetRoot)
	if code != 0 || !ok {
		return nil, false
	}
	return e.readWebAsset("assets/" + name)
}

// deferWebAsset keeps entry metadata pointing at the already mounted APK
// bytes. Reading an asset does not retain its decoded bytes in APKFiles.
func (e *Env) deferWebAsset(f *zip.File) {
	if e.lazyWebAssets == nil {
		e.lazyWebAssets = make(map[string]*zip.File)
	}
	delete(e.APKFiles, f.Name)
	e.lazyWebAssets[f.Name] = f
}

func (e *Env) deferAPKEntry(f *zip.File) {
	if e.lazyAPKEntries == nil {
		e.lazyAPKEntries = make(map[string]*zip.File)
	}
	delete(e.APKFiles, f.Name)
	e.lazyAPKEntries[f.Name] = f
}

const maxAPKEntryBytes = 256 << 20

// ReadAPKEntry returns the bytes of any APK or split-APK entry (eager or deferred).
func (e *Env) ReadAPKEntry(name string) ([]byte, bool) {
	if data, ok := e.APKFiles[name]; ok {
		return data, true
	}
	f := e.lazyAPKEntries[name]
	if f == nil {
		f = e.lazyWebAssets[name]
	}
	if f == nil || f.UncompressedSize64 > maxAPKEntryBytes {
		return nil, false
	}
	rc, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()
	data := make([]byte, int(f.UncompressedSize64))
	if _, err := io.ReadFull(rc, data); err != nil {
		return nil, false
	}
	var extra [1]byte
	if n, err := rc.Read(extra[:]); n != 0 || err != io.EOF {
		return nil, false
	}
	if f.CRC32 == 0 && crc32.ChecksumIEEE(data) != 0 {
		return nil, false
	}
	return data, true
}

func (e *Env) HasAPKEntry(name string) bool {
	if _, ok := e.APKFiles[name]; ok {
		return true
	}
	return e.lazyAPKEntries[name] != nil || e.lazyWebAssets[name] != nil
}

func (e *Env) ForEachAPKEntryName(fn func(string)) {
	for k := range e.APKFiles {
		fn(k)
	}
	for k := range e.lazyAPKEntries {
		if _, ok := e.APKFiles[k]; !ok {
			fn(k)
		}
	}
	for k := range e.lazyWebAssets {
		if _, ok := e.APKFiles[k]; !ok && e.lazyAPKEntries[k] == nil {
			fn(k)
		}
	}
}

func (e *Env) readWebAsset(file string) ([]byte, bool) {
	if data, ok := e.APKFiles[file]; ok {
		if len(data) <= maxWebAssetBytes {
			return data, true
		}
		return nil, false
	}
	f := e.lazyWebAssets[file]
	if f == nil || f.UncompressedSize64 > maxWebAssetBytes {
		return nil, false
	}
	rc, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()
	data := make([]byte, int(f.UncompressedSize64))
	if _, err := io.ReadFull(rc, data); err != nil {
		return nil, false
	}
	// Read EOF to validate ZIP's checksum and reject excess decoded bytes.
	var extra [1]byte
	if n, err := rc.Read(extra[:]); n != 0 || err != io.EOF {
		return nil, false
	}
	// archive/zip may skip CRC validation when the header contains zero.
	if f.CRC32 == 0 && crc32.ChecksumIEEE(data) != 0 {
		return nil, false
	}
	return data, true
}
