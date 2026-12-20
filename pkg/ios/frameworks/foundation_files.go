package frameworks

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

var (
	errNonFileURL = errors.New("expected a file URL")
	errEncoding   = errors.New("cannot convert using the selected string encoding")
)

func (e *Env) sandboxDirectory(directory uint64) string {
	switch directory {
	case 5: // NSLibraryDirectory
		return e.VFS.HomeDir + "/Library"
	case 13: // NSCachesDirectory
		return e.VFS.HomeDir + "/Library/Caches"
	case 14: // NSApplicationSupportDirectory
		return e.VFS.HomeDir + "/Library/Application Support"
	default: // NSDocumentDirectory
		return e.VFS.HomeDir + "/Documents"
	}
}

func (e *Env) fileURLForPath(file string, directory bool) string {
	if !path.IsAbs(file) {
		file = path.Join(e.VFS.HomeDir, file)
	} else {
		file = path.Clean(file)
	}
	if directory && file != "/" {
		file += "/"
	}
	return (&url.URL{Scheme: "file", Path: file}).String()
}

func isFileURL(raw string) bool {
	scheme, _, ok := strings.Cut(raw, ":")
	return ok && strings.EqualFold(scheme, "file")
}

func localFileURLPath(raw string) (string, error) {
	if !isFileURL(raw) {
		return "", errNonFileURL
	}
	u, err := url.Parse(raw)
	if err != nil || !path.IsAbs(u.Path) || strings.IndexByte(u.Path, 0) >= 0 {
		return "", fs.ErrInvalid
	}
	if u.User != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
		return "", errNonFileURL
	}
	return u.Path, nil
}

func (e *Env) fileArgument(ptr uint64, isURL bool) (string, error) {
	if isURL {
		return localFileURLPath(e.urlString(ptr))
	}
	p := e.RT.GoString(ptr)
	if p == "" || strings.IndexByte(p, 0) >= 0 {
		return "", fs.ErrInvalid
	}
	return p, nil
}

func (e *Env) fileError(out uint64, err error, writing bool) {
	if out == 0 || err == nil {
		return
	}
	e.RT.Mem.Write64(out, e.makeFileError(err, writing))
}

func (e *Env) makeFileError(err error, writing bool) uint64 {
	code := int64(256) // NSFileReadUnknownError
	if writing {
		code = 512 // NSFileWriteUnknownError
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		code = 260 // NSFileReadNoSuchFileError
		if writing {
			code = 4 // NSFileNoSuchFileError
		}
	case errors.Is(err, fs.ErrPermission):
		code = 257 // NSFileReadNoPermissionError
		if writing {
			code = 513 // NSFileWriteNoPermissionError
		}
	case errors.Is(err, fs.ErrExist):
		code = 516 // NSFileWriteFileExistsError
	case errors.Is(err, errNonFileURL):
		code = 262 // NSFileReadUnsupportedSchemeError
		if writing {
			code = 518 // NSFileWriteUnsupportedSchemeError
		}
	case errors.Is(err, errEncoding):
		code = 261 // NSFileReadInapplicableStringEncodingError
		if writing {
			code = 517 // NSFileWriteInapplicableStringEncodingError
		}
	}
	return e.MakeNSError("NSCocoaErrorDomain", code, err.Error())
}

func stringFileBytes(s string, encoding uint64) ([]byte, error) {
	switch encoding {
	case 4: // NSUTF8StringEncoding
		if utf8.ValidString(s) {
			return []byte(s), nil
		}
	case 1, 5: // ASCII and ISO Latin 1
		var maxRune rune = 0x7f
		if encoding == 5 {
			maxRune = 0xff
		}
		b := make([]byte, 0, len(s))
		for _, r := range s {
			if r > maxRune {
				return nil, errEncoding
			}
			b = append(b, byte(r))
		}
		return b, nil
	case 10, 0x90000100, 0x94000100: // UTF-16, UTF-16BE, UTF-16LE
		var order binary.ByteOrder = binary.LittleEndian
		if encoding == 0x90000100 {
			order = binary.BigEndian
		}
		units := utf16.Encode([]rune(s))
		b := make([]byte, 0, 2*len(units)+2)
		if encoding == 10 {
			b = append(b, 0xff, 0xfe)
		}
		for _, u := range units {
			var buf [2]byte
			order.PutUint16(buf[:], u)
			b = append(b, buf[:]...)
		}
		return b, nil
	}
	return nil, errEncoding
}

func stringFromFileBytes(b []byte, encoding uint64) (string, error) {
	switch encoding {
	case 4: // NSUTF8StringEncoding
		b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
		if utf8.Valid(b) {
			return string(b), nil
		}
	case 1: // NSASCIIStringEncoding
		for _, c := range b {
			if c > 0x7f {
				return "", errEncoding
			}
		}
		return string(b), nil
	case 5: // NSISOLatin1StringEncoding
		runes := make([]rune, len(b))
		for i, c := range b {
			runes[i] = rune(c)
		}
		return string(runes), nil
	case 10, 0x90000100, 0x94000100: // UTF-16, UTF-16BE, UTF-16LE
		var order binary.ByteOrder = binary.BigEndian
		if encoding == 0x94000100 || (encoding == 10 && bytes.HasPrefix(b, []byte{0xff, 0xfe})) {
			order = binary.LittleEndian
		}
		if encoding == 10 && len(b) >= 2 && order.Uint16(b) == 0xfeff {
			b = b[2:]
		}
		if len(b)%2 != 0 {
			return "", errEncoding
		}
		units := make([]uint16, len(b)/2)
		for i := range units {
			units[i] = order.Uint16(b[i*2:])
		}
		return string(utf16.Decode(units)), nil
	}
	return "", errEncoding
}

func (e *Env) registerNSStringFiles(setString func(uint64, string) uint64) {
	rt := e.RT
	for _, kind := range []string{"File", "URL"} {
		from := "WithContentsOf" + kind + ":encoding:error:"
		read := func(ptr, encoding, out uint64) (string, error) {
			p, err := e.fileArgument(ptr, kind == "URL")
			var s string
			if err == nil {
				var b []byte
				b, err = e.VFS.readFile(p)
				if err == nil {
					s, err = stringFromFileBytes(b, encoding)
				}
			}
			e.fileError(out, err, false)
			return s, err
		}
		rt.AddClassMethod("NSString", "string"+from, func(rt *objc.Runtime, self uint64, _ string) {
			s, err := read(rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4])
			rt.CPU.X[0] = 0
			if err == nil {
				rt.CPU.X[0] = setString(rt.AllocInstance(rt.ClassByAddr[self]), s)
			}
		})
		rt.AddMethod("NSString", "init"+from, func(rt *objc.Runtime, self uint64, _ string) {
			s, err := read(rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4])
			rt.CPU.X[0] = 0
			if err == nil {
				rt.CPU.X[0] = setString(self, s)
			}
		})
		rt.AddMethod("NSString", "writeTo"+kind+":atomically:encoding:error:", func(rt *objc.Runtime, self uint64, _ string) {
			p, err := e.fileArgument(rt.CPU.X[2], kind == "URL")
			if err == nil {
				var b []byte
				b, err = stringFileBytes(rt.GoString(self), rt.CPU.X[4])
				if err == nil {
					err = e.VFS.storeFile(p, b, fileWriteOptions{notify: true, atomic: rt.CPU.X[3] != 0})
				}
			}
			e.fileError(rt.CPU.X[5], err, true)
			rt.CPU.X[0] = boolInt(err == nil)
		})
	}
}

func (e *Env) registerNSDataFiles() {
	rt := e.RT
	for _, kind := range []string{"File", "URL"} {
		from := "WithContentsOf" + kind + ":"
		read := func(ptr uint64) ([]byte, error) {
			if kind == "URL" {
				u := e.urlString(ptr)
				if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
					resp := e.HTTPFetch("GET", u, nil, nil)
					if resp.Err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
						return resp.Body, nil
					}
					return nil, fs.ErrNotExist
				}
			}
			p, err := e.fileArgument(ptr, kind == "URL")
			if err != nil {
				return nil, err
			}
			return e.VFS.readFile(p)
		}
		if kind == "URL" {
			rt.RegisterSymbol("_$s10Foundation4DataV10contentsOf7optionsAcA3URLVh_So20NSDataReadingOptionsVtKcfC", func(rt *objc.Runtime) {
				b, err := read(rt.Mem.Read64(rt.CPU.X[0]))
				if err != nil {
					rt.CPU.X[0], rt.CPU.X[1] = 0, 0
					rt.CPU.X[21] = e.makeFileError(err, false)
					return
				}
				rt.CPU.X[21] = 0
				e.returnSwiftData(b, 0)
			})
		}
		for _, opts := range []string{"", "options:error:"} {
			rt.AddClassMethod("NSData", "data"+from+opts, func(rt *objc.Runtime, self uint64, _ string) {
				b, err := read(rt.CPU.X[2])
				rt.CPU.X[0] = 0
				if err == nil {
					obj := rt.AllocInstance(rt.ClassByAddr[self])
					rt.EnsureHostObj(obj).Data = &nsDataBuf{Bytes: b}
					rt.CPU.X[0] = obj
				} else if opts != "" {
					e.fileError(rt.CPU.X[4], err, false)
				}
			})
			rt.AddMethod("NSData", "init"+from+opts, func(rt *objc.Runtime, self uint64, _ string) {
				b, err := read(rt.CPU.X[2])
				rt.CPU.X[0] = 0
				if err == nil {
					rt.EnsureHostObj(self).Data = &nsDataBuf{Bytes: b}
					rt.CPU.X[0] = self
				} else if opts != "" {
					e.fileError(rt.CPU.X[4], err, false)
				}
			})
		}
		for _, opts := range []string{"atomically:", "options:error:"} {
			rt.AddMethod("NSData", "writeTo"+kind+":"+opts, func(rt *objc.Runtime, self uint64, _ string) {
				p, err := e.fileArgument(rt.CPU.X[2], kind == "URL")
				if err == nil {
					value := rt.CPU.X[3]
					exclusive := opts == "options:error:" && value&2 != 0
					err = e.VFS.storeFile(p, bytes.Clone(e.ReadNSData(self)), fileWriteOptions{
						notify: true, atomic: value&1 != 0, exclusive: exclusive,
					})
				}
				if opts == "options:error:" {
					e.fileError(rt.CPU.X[4], err, true)
				}
				rt.CPU.X[0] = boolInt(err == nil)
			})
		}
	}
}

func (e *Env) registerFileManagerOperations() {
	rt := e.RT
	const cls = "NSFileManager"
	for _, kind := range []string{"Path", "URL"} {
		readPath := func(ptr uint64) (string, error) { return e.fileArgument(ptr, kind == "URL") }
		rt.AddMethod(cls, "createDirectoryAt"+kind+":withIntermediateDirectories:attributes:error:", func(rt *objc.Runtime, self uint64, _ string) {
			p, err := readPath(rt.CPU.X[2])
			if err == nil {
				err = e.VFS.makeDir(p, rt.CPU.X[3] != 0, true)
			}
			e.fileError(rt.CPU.X[5], err, true)
			rt.CPU.X[0] = boolInt(err == nil)
		})
		rt.AddMethod(cls, "removeItemAt"+kind+":error:", func(rt *objc.Runtime, self uint64, _ string) {
			p, err := readPath(rt.CPU.X[2])
			if err == nil {
				err = e.VFS.removeItem(p, true)
			}
			e.fileError(rt.CPU.X[3], err, true)
			rt.CPU.X[0] = boolInt(err == nil)
		})
		for _, action := range []string{"move", "copy"} {
			rt.AddMethod(cls, action+"ItemAt"+kind+":to"+kind+":error:", func(rt *objc.Runtime, self uint64, sel string) {
				src, err := readPath(rt.CPU.X[2])
				if err == nil {
					var dst string
					dst, err = readPath(rt.CPU.X[3])
					if err == nil && action == "move" {
						err = e.VFS.moveItem(src, dst)
					} else if err == nil {
						err = e.VFS.copyItem(src, dst)
					}
				}
				e.fileError(rt.CPU.X[4], err, true)
				rt.CPU.X[0] = boolInt(err == nil)
			})
		}
	}
	rt.AddMethod(cls, "createFileAtPath:contents:attributes:", func(rt *objc.Runtime, self uint64, _ string) {
		p, err := e.fileArgument(rt.CPU.X[2], false)
		if err == nil {
			err = e.VFS.storeFile(p, bytes.Clone(e.ReadNSData(rt.CPU.X[3])), fileWriteOptions{notify: true})
		}
		rt.CPU.X[0] = boolInt(err == nil)
	})
	rt.AddMethod(cls, "contentsAtPath:", func(rt *objc.Runtime, self uint64, _ string) {
		b, err := e.VFS.readFile(rt.GoString(rt.CPU.X[2]))
		rt.CPU.X[0] = 0
		if err == nil {
			rt.CPU.X[0] = rt.AllocHostObj("NSData", &nsDataBuf{Bytes: b})
		}
	})
	rt.AddMethod(cls, "contentsOfDirectoryAtPath:error:", func(rt *objc.Runtime, self uint64, _ string) {
		p := rt.GoString(rt.CPU.X[2])
		names, err := e.VFS.listDir(p)
		rt.CPU.X[0] = 0
		if err != nil {
			e.fileError(rt.CPU.X[3], err, false)
			return
		}
		items := make([]uint64, len(names))
		for i, n := range names {
			items[i] = rt.MakeNSString(n)
		}
		rt.CPU.X[0] = e.MakeNSArray(items)
	})
}
