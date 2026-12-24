package rt

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"hash"
	"hash/adler32"
	"io"
	"strings"
	"sync"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// The ZIP directory needs random access. Reuse the remaining range of
// memory-backed streams instead of copying the entire APK into a new slice.
func zipReaderForStream(r io.Reader) (*zip.Reader, error) {
	for {
		switch src := r.(type) {
		case *ioInStream:
			if src == nil || src.r == nil {
				return nil, io.EOF
			}
			r = src.r
		case *vfsFileReader:
			b, ok := src.vfs.ReadFileView(src.path)
			if !ok || src.pos >= len(b) {
				return nil, io.EOF
			}
			b = b[src.pos:]
			src.pos += len(b)
			return zip.NewReader(bytes.NewReader(b), int64(len(b)))
		case *bytes.Reader:
			n := int64(src.Len())
			section := io.NewSectionReader(src, src.Size()-n, n)
			_, _ = src.Seek(0, io.SeekEnd)
			return zip.NewReader(section, n)
		default:
			b, err := io.ReadAll(r)
			if err != nil {
				return nil, err
			}
			return zip.NewReader(bytes.NewReader(b), int64(len(b)))
		}
	}
}

type zipInputStream struct {
	zr    *zip.Reader
	idx   int
	entry *zip.File
	cur   io.ReadCloser
}

func (s *zipInputStream) closeEntry() {
	if s.cur != nil {
		_ = s.cur.Close()
		s.cur = nil
	}
	s.entry = nil
}

func (s *zipInputStream) Close() error {
	s.closeEntry()
	s.zr = nil
	return nil
}

func (s *zipInputStream) Read(p []byte) (int, error) {
	if s.entry == nil {
		return 0, io.EOF
	}
	if s.cur == nil {
		rc, err := s.entry.Open()
		if err != nil {
			return 0, err
		}
		s.cur = rc
	}
	return s.cur.Read(p)
}

// Shared file-channel state usable by RandomAccessFile, FileInputStream, and FileOutputStream.
type rafState struct {
	readOnly   bool
	path       string
	buf        []byte
	pos        int64
	dirty      bool
	dirtyBytes int
}

func (r *rafState) writeAt(e *Env, pos int64, src []byte) {
	if r == nil || r.readOnly || len(src) == 0 {
		return
	}
	if pos < 0 {
		pos = 0
	}
	need := int(pos) + len(src)
	if need > cap(r.buf) {
		newCap := cap(r.buf) * 2
		if newCap < need {
			newCap = need
		}
		if newCap < 8192 {
			newCap = 8192
		}
		nb := make([]byte, need, newCap)
		copy(nb, r.buf)
		r.buf = nb
	} else if need > len(r.buf) {
		oldLen := len(r.buf)
		r.buf = r.buf[:need]
		if int(pos) > oldLen {
			clear(r.buf[oldLen:pos])
		}
	}
	copy(r.buf[pos:], src)
	r.dirty = true
	r.dirtyBytes += len(src)
	if r.dirtyBytes >= 512*1024 {
		r.syncToVFS(e)
	}
}

func (r *rafState) syncToVFS(e *Env) {
	if r != nil && r.path != "" && r.dirty {
		_ = e.VFS.WriteFile(r.path, r.buf)
		r.dirty = false
		r.dirtyBytes = 0
	}
}

// rafOutWriter adapts a shared *rafState to io.Writer / Flush / io.Closer so
// FileOutputStream(raf.getFD()) and BufferedOutputStream(fos) write directly
// at r.pos, advance r.pos, and flush back to VFS.
type rafOutWriter struct {
	r *rafState
	e *Env
}

func (w *rafOutWriter) Write(p []byte) (int, error) {
	if w.r == nil {
		return len(p), nil
	}
	if w.r.readOnly {
		return 0, io.ErrClosedPipe
	}
	w.r.writeAt(w.e, w.r.pos, p)
	w.r.pos += int64(len(p))
	return len(p), nil
}

func (w *rafOutWriter) Flush() error {
	if w.r != nil {
		w.r.syncToVFS(w.e)
	}
	return nil
}

func (w *rafOutWriter) Close() error {
	if w.r != nil {
		w.r.syncToVFS(w.e)
	}
	return nil
}

type byteBuf struct {
	arr   *vm.Object
	pos   int
	lim   int
	cap   int
	mark  int
	order *vm.Object
}

// inflaterState backs java.util.zip.Inflater (both zlib-wrapped and raw deflate nowrap=true,
// required by Okio's GzipSource / InflaterSource used in OkHttp).
type inflaterState struct {
	nowrap   bool
	inBuf    []byte
	inOff    int
	outBuf   []byte
	outOff   int
	finished bool
	totalIn  int64
	totalOut int64
	zr       io.ReadCloser
}

func (inf *inflaterState) reset() {
	if inf.zr != nil {
		_ = inf.zr.Close()
		inf.zr = nil
	}
	inf.inBuf = nil
	inf.inOff = 0
	inf.outBuf = nil
	inf.outOff = 0
	inf.finished = false
	inf.totalIn = 0
	inf.totalOut = 0
}

func (inf *inflaterState) setInput(b []byte) {
	cp := make([]byte, len(b))
	copy(cp, b)
	inf.inBuf = cp
	inf.inOff = 0
	inf.outBuf = nil
	inf.outOff = 0
	if inf.zr != nil {
		_ = inf.zr.Close()
		inf.zr = nil
	}
}

func (inf *inflaterState) inflate(dst []byte) (int, error) {
	if inf.outOff < len(inf.outBuf) {
		n := copy(dst, inf.outBuf[inf.outOff:])
		inf.outOff += n
		inf.totalOut += int64(n)
		return n, nil
	}
	if inf.inOff >= len(inf.inBuf) {
		return 0, nil
	}
	rem := inf.inBuf[inf.inOff:]
	var r io.ReadCloser
	var err error
	if inf.nowrap {
		r = flate.NewReader(bytes.NewReader(rem))
	} else {
		r, err = zlib.NewReader(bytes.NewReader(rem))
		if err != nil {
			// Fallback to raw deflate if header was omitted
			r = flate.NewReader(bytes.NewReader(rem))
			err = nil
		}
	}
	defer r.Close()
	all, rerr := io.ReadAll(r)
	if len(all) == 0 && rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return 0, rerr
	}
	inf.totalIn += int64(len(rem))
	inf.inOff = len(inf.inBuf)
	inf.outBuf = all
	inf.outOff = 0
	if rerr == nil || rerr == io.EOF {
		inf.finished = true
	}
	n := copy(dst, inf.outBuf[inf.outOff:])
	inf.outOff += n
	inf.totalOut += int64(n)
	return n, nil
}

type deflaterState struct {
	nowrap   bool
	level    int
	inBuf    []byte
	outBuf   []byte
	outOff   int
	finFlag  bool
	finished bool
}

func (e *Env) registerNIOZipAndSyncExtras() {
	v := e.VM

	// ---- java.nio.channels.FileChannel & FileLock ----
	type fileLockEntry struct {
		path   string
		ch     *vm.Object
		pos    int64
		size   int64
		shared bool
		valid  bool
	}
	var fileLockMu sync.Mutex
	fileLocksByPath := map[string][]*fileLockEntry{}
	releaseChannelLocks := func(ch *vm.Object) {
		fileLockMu.Lock()
		defer fileLockMu.Unlock()
		for p, lks := range fileLocksByPath {
			kept := lks[:0]
			for _, lk := range lks {
				if lk.ch == ch {
					lk.valid = false
					continue
				}
				kept = append(kept, lk)
			}
			if len(kept) == 0 {
				delete(fileLocksByPath, p)
			} else {
				fileLocksByPath[p] = kept
			}
		}
	}
	acquireFileLock := func(ch *vm.Object, pos, size int64, shared bool) *fileLockEntry {
		r, _ := ch.Data.(*rafState)
		p := ""
		if r != nil {
			p = r.path
		}
		fileLockMu.Lock()
		defer fileLockMu.Unlock()
		if p != "" {
			for _, existing := range fileLocksByPath[p] {
				if !existing.valid || existing.ch == ch {
					continue
				}
				if !shared || !existing.shared {
					return nil
				}
			}
		}
		ent := &fileLockEntry{path: p, ch: ch, pos: pos, size: size, shared: shared, valid: true}
		if p != "" {
			fileLocksByPath[p] = append(fileLocksByPath[p], ent)
		}
		return ent
	}
	v.RegisterHostClass("Ljava/nio/channels/Channel;", "Ljava/lang/Object;", "Ljava/io/Closeable;", "Ljava/lang/AutoCloseable;")
	v.RegisterHostClass("Ljava/nio/channels/ReadableByteChannel;", "Ljava/lang/Object;", "Ljava/nio/channels/Channel;")
	v.RegisterHostClass("Ljava/nio/channels/WritableByteChannel;", "Ljava/lang/Object;", "Ljava/nio/channels/Channel;")
	v.RegisterHostClass("Ljava/nio/channels/ByteChannel;", "Ljava/lang/Object;", "Ljava/nio/channels/ReadableByteChannel;", "Ljava/nio/channels/WritableByteChannel;")
	v.RegisterHostClass("Ljava/nio/channels/SeekableByteChannel;", "Ljava/lang/Object;", "Ljava/nio/channels/ByteChannel;")
	v.RegisterHostClass("Ljava/nio/channels/NonWritableChannelException;", "Ljava/lang/IllegalStateException;")
	v.RegisterHostClass("Ljava/nio/channels/FileChannel;", "Ljava/lang/Object;", "Ljava/nio/channels/SeekableByteChannel;", "Ljava/nio/channels/ByteChannel;", "Ljava/io/Closeable;")
	v.RegisterHostClass("Ljava/nio/channels/FileLock;", "Ljava/lang/Object;", "Ljava/lang/AutoCloseable;")
	v.RegisterNative("Ljava/nio/channels/FileLock;", "isValid", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if lk, ok := self.Data.(*fileLockEntry); ok && lk != nil {
			fileLockMu.Lock()
			valid := lk.valid
			fileLockMu.Unlock()
			return vm.BoolVal(valid), nil
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileLock;", "isShared", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if lk, ok := self.Data.(*fileLockEntry); ok && lk != nil {
			return vm.BoolVal(lk.shared), nil
		}
		return vm.BoolVal(false), nil
	})
	releaseOneLock := func(self *vm.Object) {
		if lk, ok := self.Data.(*fileLockEntry); ok && lk != nil {
			fileLockMu.Lock()
			lk.valid = false
			if lk.path != "" {
				lks := fileLocksByPath[lk.path]
				kept := lks[:0]
				for _, x := range lks {
					if x != lk {
						kept = append(kept, x)
					}
				}
				if len(kept) == 0 {
					delete(fileLocksByPath, lk.path)
				} else {
					fileLocksByPath[lk.path] = kept
				}
			}
			fileLockMu.Unlock()
		}
	}
	v.RegisterNative("Ljava/nio/channels/FileLock;", "release", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		releaseOneLock(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileLock;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		releaseOneLock(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileLock;", "channel", "()Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if lk, ok := self.Data.(*fileLockEntry); ok && lk != nil && lk.ch != nil {
			return vm.RefVal(lk.ch), nil
		}
		return vm.NullVal(), nil
	})

	fcReadAt := func(r *rafState, bbObj *vm.Object, atPos int64, advance bool) int32 {
		if r == nil || bbObj == nil {
			return -1
		}
		if atPos >= int64(len(r.buf)) {
			return -1
		}
		if bb, ok := bbObj.Data.(*byteBuf); ok && bb != nil && bb.arr != nil {
			n := copy(bb.arr.Bytes()[bb.pos:bb.lim], r.buf[atPos:])
			bb.pos += n
			if advance {
				r.pos += int64(n)
			}
			return int32(n)
		}
		if tb, ok := bbObj.Data.(*nioTypedBuf); ok && tb != nil {
			n := copy(tb.raw[tb.pos:tb.lim], r.buf[atPos:])
			tb.pos += n
			if advance {
				r.pos += int64(n)
			}
			return int32(n)
		}
		return -1
	}
	fcWriteAt := func(r *rafState, bbObj *vm.Object, atPos int64, advance bool) int32 {
		if r == nil || bbObj == nil {
			return 0
		}
		var src []byte
		if bb, ok := bbObj.Data.(*byteBuf); ok && bb != nil && bb.arr != nil {
			src = bb.arr.Bytes()[bb.pos:bb.lim]
			bb.pos = bb.lim
		} else if tb, ok := bbObj.Data.(*nioTypedBuf); ok && tb != nil {
			src = tb.raw[tb.pos:tb.lim]
			tb.pos = tb.lim
		}
		if len(src) == 0 {
			return 0
		}
		r.writeAt(e, atPos, src)
		if advance {
			r.pos += int64(len(src))
		}
		return int32(len(src))
	}

	v.RegisterNative("Ljava/nio/channels/FileChannel;", "read", "(Ljava/nio/ByteBuffer;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*rafState)
		if r == nil {
			return vm.IntVal(-1), nil
		}
		return vm.IntVal(fcReadAt(r, args[0].Ref, r.pos, true)), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "read", "(Ljava/nio/ByteBuffer;J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*rafState)
		return vm.IntVal(fcReadAt(r, args[0].Ref, args[1].Long(), false)), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "write", "(Ljava/nio/ByteBuffer;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*rafState)
		if r != nil && r.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/channels/NonWritableChannelException;", "file opened for reading")
		}
		if r == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(fcWriteAt(r, args[0].Ref, r.pos, true)), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "write", "(Ljava/nio/ByteBuffer;J)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		r, _ := self.Data.(*rafState)
		if r != nil && r.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/channels/NonWritableChannelException;", "file opened for reading")
		}
		return vm.IntVal(fcWriteAt(r, args[0].Ref, args[1].Long(), false)), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "position", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r != nil {
			return vm.LongVal(r.pos), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "position", "(J)Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r != nil {
			r.pos = args[0].Long()
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "size", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r != nil {
			return vm.LongVal(int64(len(r.buf))), nil
		}
		return vm.LongVal(0), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "truncate", "(J)Ljava/nio/channels/FileChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r != nil {
			if r != nil && r.readOnly {
				return vm.NullVal(), v.NewThrowable("Ljava/nio/channels/NonWritableChannelException;", "file opened for reading")
			}
			sz := int(args[0].Long())
			if sz < 0 {
				sz = 0
			}
			if sz < len(r.buf) {
				r.buf = r.buf[:sz]
			}
			if r.pos > int64(sz) {
				r.pos = int64(sz)
			}
			r.dirty = true
			r.syncToVFS(e)
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "force", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, ok := self.Data.(*rafState); ok && r != nil {
			r.syncToVFS(e)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "isOpen", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(!self.GetField("_closed").Bool()), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_closed", vm.BoolVal(true))
		releaseChannelLocks(self)
		if r, ok := self.Data.(*rafState); ok && r != nil {
			r.syncToVFS(e)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "tryLock", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var pos, sz int64
		shared := false
		if len(args) >= 3 {
			pos, sz, shared = args[0].Long(), args[1].Long(), args[2].Bool()
		}
		ent := acquireFileLock(self, pos, sz, shared)
		if ent == nil {
			return vm.NullVal(), nil
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileLock;", ent)), nil
	})
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "lock", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		var pos, sz int64
		shared := false
		if len(args) >= 3 {
			pos, sz, shared = args[0].Long(), args[1].Long(), args[2].Bool()
		}
		ent := acquireFileLock(self, pos, sz, shared)
		if ent == nil {
			ent = &fileLockEntry{ch: self, pos: pos, size: sz, shared: shared, valid: true}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileLock;", ent)), nil
	})
	v.RegisterHostClass("Ljava/nio/MappedByteBuffer;", "Ljava/nio/ByteBuffer;")
	v.RegisterHostClass("Ljava/nio/channels/FileChannel$MapMode;", "Ljava/lang/Object;")
	for _, mm := range []string{"READ_ONLY", "READ_WRITE", "PRIVATE"} {
		v.RegisterStaticField("Ljava/nio/channels/FileChannel$MapMode;", mm, "Ljava/nio/channels/FileChannel$MapMode;", vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/FileChannel$MapMode;", mm)))
	}
	v.RegisterNative("Ljava/nio/channels/FileChannel;", "map", "(Ljava/nio/channels/FileChannel$MapMode;JJ)Ljava/nio/MappedByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		pos, sz := int(args[1].Long()), int(args[2].Long())
		if sz < 0 {
			sz = 0
		}
		arr := v.NewArray("[B", sz)
		if r, ok := self.Data.(*rafState); ok && r != nil && pos >= 0 && pos < len(r.buf) {
			copy(arr.Bytes(), r.buf[pos:])
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/MappedByteBuffer;", &byteBuf{arr: arr, pos: 0, lim: sz, cap: sz})), nil
	})
	for _, m := range []string{"force", "load", "isLoaded"} {
		v.RegisterNative("Ljava/nio/MappedByteBuffer;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(self), nil
		})
	}

	// ---- java.util.zip.Inflater / Deflater / InflaterInputStream / GZIPOutputStream / Adler32 / ZipFile / ZipInputStream ----
	v.RegisterHostClass("Ljava/util/zip/DataFormatException;", "Ljava/lang/Exception;")
	v.RegisterHostClass("Ljava/util/zip/ZipException;", "Ljava/io/IOException;")
	v.RegisterHostClass("Ljava/util/zip/Inflater;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/zip/Inflater;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &inflaterState{}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "<init>", "(Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = &inflaterState{nowrap: args[0].Bool()}
		return vm.NullVal(), nil
	})
	getInf := func(o *vm.Object) *inflaterState {
		if s, ok := o.Data.(*inflaterState); ok && s != nil {
			return s
		}
		s := &inflaterState{}
		o.Data = s
		return s
	}
	v.RegisterNative("Ljava/util/zip/Inflater;", "setInput", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			getInf(self).setInput(args[0].Ref.Bytes())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "setInput", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && off+ln <= len(b) {
				getInf(self).setInput(b[off : off+ln])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "inflate", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		n, err := getInf(self).inflate(args[0].Ref.Bytes())
		if err != nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/util/zip/DataFormatException;", err.Error())
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "inflate", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		b := args[0].Ref.Bytes()
		if off < 0 || ln <= 0 || off+ln > len(b) {
			return vm.IntVal(0), nil
		}
		n, err := getInf(self).inflate(b[off : off+ln])
		if err != nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/util/zip/DataFormatException;", err.Error())
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "needsInput", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		inf := getInf(self)
		return vm.BoolVal(inf.outOff >= len(inf.outBuf) && inf.inOff >= len(inf.inBuf)), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "needsDictionary", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "finished", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		inf := getInf(self)
		return vm.BoolVal(inf.finished && inf.outOff >= len(inf.outBuf)), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "getRemaining", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		inf := getInf(self)
		rem := len(inf.inBuf) - inf.inOff
		if rem < 0 {
			rem = 0
		}
		return vm.IntVal(int32(rem)), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "getBytesRead", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(getInf(self).totalIn), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "getBytesWritten", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(getInf(self).totalOut), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getInf(self).reset()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Inflater;", "end", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getInf(self).reset()
		return vm.NullVal(), nil
	})

	// Deflater
	v.RegisterHostClass("Ljava/util/zip/Deflater;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/zip/Deflater;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ds := &deflaterState{level: flate.DefaultCompression}
		if len(args) >= 1 {
			ds.level = int(args[0].Int())
		}
		if len(args) >= 2 {
			ds.nowrap = args[1].Bool()
		}
		self.Data = ds
		return vm.NullVal(), nil
	})
	getDef := func(o *vm.Object) *deflaterState {
		if s, ok := o.Data.(*deflaterState); ok && s != nil {
			return s
		}
		s := &deflaterState{level: flate.DefaultCompression}
		o.Data = s
		return s
	}
	v.RegisterNative("Ljava/util/zip/Deflater;", "setInput", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			ds := getDef(self)
			ds.inBuf = append(ds.inBuf, args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "setInput", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && off+ln <= len(b) {
				ds := getDef(self)
				ds.inBuf = append(ds.inBuf, b[off:off+ln]...)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "finish", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getDef(self).finFlag = true
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "finished", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ds := getDef(self)
		return vm.BoolVal(ds.finished && ds.outOff >= len(ds.outBuf)), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "needsInput", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ds := getDef(self)
		return vm.BoolVal(len(ds.inBuf) == 0 && !ds.finFlag), nil
	})
	deflateInto := func(ds *deflaterState, dst []byte) int {
		if ds.outOff >= len(ds.outBuf) && (len(ds.inBuf) > 0 || ds.finFlag) && !ds.finished {
			var out bytes.Buffer
			if ds.nowrap {
				fw, _ := flate.NewWriter(&out, ds.level)
				_, _ = fw.Write(ds.inBuf)
				_ = fw.Close()
			} else {
				zw, _ := zlib.NewWriterLevel(&out, ds.level)
				_, _ = zw.Write(ds.inBuf)
				_ = zw.Close()
			}
			ds.inBuf = nil
			ds.outBuf = out.Bytes()
			ds.outOff = 0
			if ds.finFlag {
				ds.finished = true
			}
		}
		if ds.outOff < len(ds.outBuf) {
			n := copy(dst, ds.outBuf[ds.outOff:])
			ds.outOff += n
			return n
		}
		return 0
	}
	v.RegisterNative("Ljava/util/zip/Deflater;", "deflate", "([B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(deflateInto(getDef(self), args[0].Ref.Bytes()))), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "deflate", "([BII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		b := args[0].Ref.Bytes()
		if off < 0 || ln <= 0 || off+ln > len(b) {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(deflateInto(getDef(self), b[off:off+ln]))), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "deflate", "([BIII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		b := args[0].Ref.Bytes()
		if off < 0 || ln <= 0 || off+ln > len(b) {
			return vm.IntVal(0), nil
		}
		return vm.IntVal(int32(deflateInto(getDef(self), b[off:off+ln]))), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ds := getDef(self)
		ds.inBuf, ds.outBuf, ds.outOff, ds.finFlag, ds.finished = nil, nil, 0, false, false
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Deflater;", "end", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// GZIPOutputStream & InflaterInputStream
	v.RegisterHostClass("Ljava/util/zip/GZIPOutputStream;", "Ljava/io/OutputStream;")
	v.RegisterNative("Ljava/util/zip/GZIPOutputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if w, ok := args[0].Ref.Data.(io.Writer); ok {
				self.Data = gzip.NewWriter(w)
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/GZIPOutputStream;", "finish", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if gw, ok := self.Data.(*gzip.Writer); ok {
			_ = gw.Close()
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljava/util/zip/InflaterInputStream;", "Ljava/io/InputStream;")
	v.RegisterNative("Ljava/util/zip/InflaterInputStream;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			if r, ok := args[0].Ref.Data.(io.Reader); ok {
				if zr, err := zlib.NewReader(r); err == nil {
					self.Data = zr
				} else {
					self.Data = flate.NewReader(r)
				}
			}
		}
		return vm.NullVal(), nil
	})

	// Adler32
	v.RegisterHostClass("Ljava/util/zip/Adler32;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/zip/Adler32;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = adler32.New()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Adler32;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash32); ok && args[0].Ref != nil {
			_, _ = h.Write(args[0].Ref.Bytes())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Adler32;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash32); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				_, _ = h.Write(args[0].Ref.Bytes()[off : off+ln])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/Adler32;", "getValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash32); ok {
			return vm.LongVal(int64(h.Sum32())), nil
		}
		return vm.LongVal(1), nil
	})
	v.RegisterNative("Ljava/util/zip/Adler32;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash32); ok {
			h.Reset()
		}
		return vm.NullVal(), nil
	})

	// ZipEntry, ZipFile, ZipInputStream
	v.RegisterHostClass("Ljava/util/zip/ZipEntry;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_name", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "getName", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if zf, ok := self.Data.(*zip.File); ok && zf != nil {
			return vm.RefVal(v.NewString(zf.Name)), nil
		}
		return self.GetField("_name"), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "isDirectory", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if zf, ok := self.Data.(*zip.File); ok && zf != nil {
			return vm.BoolVal(strings.HasSuffix(zf.Name, "/")), nil
		}
		return vm.BoolVal(strings.HasSuffix(v.GoString(self.GetField("_name").Ref), "/")), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "getSize", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if zf, ok := self.Data.(*zip.File); ok && zf != nil {
			return vm.LongVal(int64(zf.UncompressedSize64)), nil
		}
		return vm.LongVal(0), nil
	})

	v.RegisterHostClass("Ljava/util/zip/ZipFile;", "Ljava/lang/Object;", "Ljava/io/Closeable;")
	openZip := func(p string) (*zip.Reader, error) {
		b, ok := e.VFS.ReadFileView(p)
		if !ok {
			return nil, io.ErrUnexpectedEOF
		}
		return zip.NewReader(bytes.NewReader(b), int64(len(b)))
	}
	v.RegisterNative("Ljava/util/zip/ZipFile;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		zr, err := openZip(v.GoString(args[0].Ref))
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
		}
		self.Data = zr
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipFile;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		zr, err := openZip(p)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
		}
		self.Data = zr
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipFile;", "getEntry", "(Ljava/lang/String;)Ljava/util/zip/ZipEntry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		zr, _ := self.Data.(*zip.Reader)
		want := v.GoString(args[0].Ref)
		if zr != nil {
			for _, f := range zr.File {
				if f.Name == want {
					return vm.RefVal(v.NewObjectWithData("Ljava/util/zip/ZipEntry;", f)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipFile;", "entries", "()Ljava/util/Enumeration;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		zr, _ := self.Data.(*zip.Reader)
		var items []*vm.Object
		if zr != nil {
			for _, f := range zr.File {
				items = append(items, v.NewObjectWithData("Ljava/util/zip/ZipEntry;", f))
			}
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/SimpleIterator;", &javaIter{items: items})), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipFile;", "getInputStream", "(Ljava/util/zip/ZipEntry;)Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if zf, ok := args[0].Ref.Data.(*zip.File); ok && zf != nil {
				rc, err := zf.Open()
				if err != nil {
					return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
				}
				b, _ := io.ReadAll(rc)
				_ = rc.Close()
				return vm.RefVal(v.NewObjectWithData("Ljava/io/ByteArrayInputStream;", &ioInStream{r: bytes.NewReader(b)})), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipFile;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// java.util.jar.JarFile / JarEntry (subclass of ZipFile / ZipEntry)
	v.RegisterHostClass("Ljava/util/jar/JarEntry;", "Ljava/util/zip/ZipEntry;")
	v.RegisterNative("Ljava/util/jar/JarEntry;", "getCertificates", "()[Ljava/security/cert/Certificate;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self != nil {
			if zf, ok := self.Data.(*zip.File); ok && zf != nil && strings.HasPrefix(strings.ToUpper(zf.Name), "META-INF/") {
				return vm.NullVal(), nil
			}
		}
		if len(e.SigningCerts) == 0 {
			return vm.NullVal(), nil
		}
		arr := v.NewArray("[Ljava/security/cert/Certificate;", len(e.SigningCerts))
		for i, der := range e.SigningCerts {
			arr.Refs()[i] = e.newAPKCertObject(der)
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterHostClass("Ljava/util/jar/JarFile;", "Ljava/util/zip/ZipFile;")
	initJarFile := func(v *vm.VM, self *vm.Object, path string) (vm.Val, *vm.Object) {
		zr, err := openZip(path)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/io/IOException;", err.Error())
		}
		self.Data = zr
		return vm.NullVal(), nil
	}
	v.RegisterNative("Ljava/util/jar/JarFile;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return initJarFile(v, self, v.GoString(args[0].Ref))
	})
	v.RegisterNative("Ljava/util/jar/JarFile;", "<init>", "(Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return initJarFile(v, self, v.GoString(args[0].Ref))
	})
	v.RegisterNative("Ljava/util/jar/JarFile;", "<init>", "(Ljava/io/File;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		return initJarFile(v, self, p)
	})
	v.RegisterNative("Ljava/util/jar/JarFile;", "<init>", "(Ljava/io/File;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		return initJarFile(v, self, p)
	})
	v.RegisterNative("Ljava/util/jar/JarFile;", "<init>", "(Ljava/io/File;ZI)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := ""
		if args[0].Ref != nil {
			p, _ = args[0].Ref.Data.(string)
		}
		return initJarFile(v, self, p)
	})
	v.RegisterNative("Ljava/util/jar/JarFile;", "getJarEntry", "(Ljava/lang/String;)Ljava/util/jar/JarEntry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		zr, _ := self.Data.(*zip.Reader)
		want := v.GoString(args[0].Ref)
		if zr != nil {
			for _, f := range zr.File {
				if f.Name == want {
					return vm.RefVal(v.NewObjectWithData("Ljava/util/jar/JarEntry;", f)), nil
				}
			}
		}
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Ljava/util/zip/ZipInputStream;", "Ljava/io/InputStream;")
	v.RegisterNative("Ljava/util/zip/ZipInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if r, ok := args[0].Ref.Data.(io.Reader); ok {
				if zr, err := zipReaderForStream(r); err == nil {
					self.Data = &zipInputStream{zr: zr, idx: -1}
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipInputStream;", "getNextEntry", "()Ljava/util/zip/ZipEntry;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		zs, _ := self.Data.(*zipInputStream)
		if zs == nil || zs.zr == nil {
			return vm.NullVal(), nil
		}
		zs.closeEntry()
		zs.idx++
		if zs.idx >= len(zs.zr.File) {
			return vm.NullVal(), nil
		}
		f := zs.zr.File[zs.idx]
		zs.entry = f
		return vm.RefVal(v.NewObjectWithData("Ljava/util/zip/ZipEntry;", f)), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipInputStream;", "closeEntry", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if zs, ok := self.Data.(*zipInputStream); ok && zs != nil {
			zs.closeEntry()
		}
		return vm.NullVal(), nil
	})

	// ---- javax.crypto.Mac & java.security.SecureRandom ----
	type macState struct {
		alg string
		h   hash.Hash
	}
	v.RegisterHostClass("Ljavax/crypto/Mac;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/Mac;", "getInstance", "(Ljava/lang/String;)Ljavax/crypto/Mac;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljavax/crypto/Mac;", &macState{alg: v.GoString(args[0].Ref)})), nil
	})
	v.RegisterNative("Ljavax/crypto/Mac;", "init", "(Ljava/security/Key;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ms, _ := self.Data.(*macState)
		if ms == nil {
			return vm.NullVal(), nil
		}
		var key []byte
		if args[0].Ref != nil {
			key, _ = args[0].Ref.Data.([]byte)
		}
		up := strings.ToUpper(strings.ReplaceAll(ms.alg, "-", ""))
		switch {
		case strings.Contains(up, "SHA512"):
			ms.h = hmac.New(sha512.New, key)
		case strings.Contains(up, "SHA256"):
			ms.h = hmac.New(sha256.New, key)
		case strings.Contains(up, "SHA1"):
			ms.h = hmac.New(sha1.New, key)
		default:
			ms.h = hmac.New(md5.New, key)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/Mac;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ms, ok := self.Data.(*macState); ok && ms != nil && ms.h != nil && args[0].Ref != nil {
			_, _ = ms.h.Write(args[0].Ref.Bytes())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/Mac;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ms, ok := self.Data.(*macState); ok && ms != nil && ms.h != nil && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				_, _ = ms.h.Write(args[0].Ref.Bytes()[off : off+ln])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/Mac;", "doFinal", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ms, ok := self.Data.(*macState); ok && ms != nil && ms.h != nil {
			sum := ms.h.Sum(nil)
			ms.h.Reset()
			return vm.RefVal(v.NewByteArray(sum)), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljavax/crypto/Mac;", "doFinal", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if ms, ok := self.Data.(*macState); ok && ms != nil && ms.h != nil {
			if args[0].Ref != nil {
				_, _ = ms.h.Write(args[0].Ref.Bytes())
			}
			sum := ms.h.Sum(nil)
			ms.h.Reset()
			return vm.RefVal(v.NewByteArray(sum)), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})

	// java.security.SecureRandom
	v.RegisterHostClass("Ljava/security/SecureRandom;", "Ljava/util/Random;")
	v.RegisterNative("Ljava/security/SecureRandom;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/SecureRandom;", "nextBytes", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			_, _ = rand.Read(args[0].Ref.Bytes())
		}
		return vm.NullVal(), nil
	})

	// ---- Atomic*FieldUpdater (used heavily by OkHttp, Okio, Kotlin Coroutines, RxJava) ----
	for _, cls := range []string{
		"Ljava/util/concurrent/atomic/AtomicReferenceFieldUpdater;",
		"Ljava/util/concurrent/atomic/AtomicIntegerFieldUpdater;",
		"Ljava/util/concurrent/atomic/AtomicLongFieldUpdater;",
	} {
		c := cls
		v.RegisterHostClass(c, "Ljava/lang/Object;")
		v.RegisterNative(c, "newUpdater", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fieldName := ""
			if len(args) > 0 {
				fieldName = v.GoString(args[len(args)-1].Ref)
			}
			return vm.RefVal(v.NewObjectWithData(c, fieldName)), nil
		})
		v.RegisterNative(c, "get", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) > 0 && args[0].Ref != nil {
				return args[0].Ref.GetField(fn), nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(c, "set", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 2 && args[0].Ref != nil {
				args[0].Ref.SetField(fn, args[1])
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(c, "lazySet", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 2 && args[0].Ref != nil {
				args[0].Ref.SetField(fn, args[1])
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(c, "compareAndSet", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 3 && args[0].Ref != nil {
				cur := args[0].Ref.GetField(fn)
				eq := false
				if strings.Contains(c, "Reference") {
					eq = cur.Ref == args[1].Ref
				} else if strings.Contains(c, "Long") {
					eq = cur.Long() == args[1].Long()
				} else {
					eq = cur.Int() == args[1].Int()
				}
				if eq {
					args[0].Ref.SetField(fn, args[2])
					return vm.BoolVal(true), nil
				}
			}
			return vm.BoolVal(false), nil
		})
		v.RegisterNative(c, "getAndSet", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 2 && args[0].Ref != nil {
				old := args[0].Ref.GetField(fn)
				args[0].Ref.SetField(fn, args[1])
				return old, nil
			}
			return vm.NullVal(), nil
		})
		v.RegisterNative(c, "incrementAndGet", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 1 && args[0].Ref != nil {
				if strings.Contains(c, "Long") {
					nv := args[0].Ref.GetField(fn).Long() + 1
					args[0].Ref.SetField(fn, vm.LongVal(nv))
					return vm.LongVal(nv), nil
				}
				nv := args[0].Ref.GetField(fn).Int() + 1
				args[0].Ref.SetField(fn, vm.IntVal(nv))
				return vm.IntVal(nv), nil
			}
			return vm.IntVal(0), nil
		})
		v.RegisterNative(c, "getAndIncrement", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 1 && args[0].Ref != nil {
				if strings.Contains(c, "Long") {
					old := args[0].Ref.GetField(fn).Long()
					args[0].Ref.SetField(fn, vm.LongVal(old+1))
					return vm.LongVal(old), nil
				}
				old := args[0].Ref.GetField(fn).Int()
				args[0].Ref.SetField(fn, vm.IntVal(old+1))
				return vm.IntVal(old), nil
			}
			return vm.IntVal(0), nil
		})
		v.RegisterNative(c, "decrementAndGet", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			fn, _ := self.Data.(string)
			if len(args) >= 1 && args[0].Ref != nil {
				if strings.Contains(c, "Long") {
					nv := args[0].Ref.GetField(fn).Long() - 1
					args[0].Ref.SetField(fn, vm.LongVal(nv))
					return vm.LongVal(nv), nil
				}
				nv := args[0].Ref.GetField(fn).Int() - 1
				args[0].Ref.SetField(fn, vm.IntVal(nv))
				return vm.IntVal(nv), nil
			}
			return vm.IntVal(0), nil
		})
	}

	// ---- Semaphore & Condition ----
	v.RegisterHostClass("Ljava/util/concurrent/Semaphore;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/Semaphore;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_permits", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Semaphore;", "availablePermits", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_permits"), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Semaphore;", "tryAcquire", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := self.GetField("_permits").Int()
		if p > 0 {
			self.SetField("_permits", vm.IntVal(p-1))
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Semaphore;", "acquire", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dec := int32(1)
		if len(args) > 0 {
			dec = args[0].Int()
		}
		p := self.GetField("_permits").Int()
		if p >= dec {
			self.SetField("_permits", vm.IntVal(p-dec))
		} else {
			self.SetField("_permits", vm.IntVal(0))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Semaphore;", "acquireUninterruptibly", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dec := int32(1)
		if len(args) > 0 {
			dec = args[0].Int()
		}
		p := self.GetField("_permits").Int()
		if p >= dec {
			self.SetField("_permits", vm.IntVal(p-dec))
		} else {
			self.SetField("_permits", vm.IntVal(0))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/Semaphore;", "release", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		inc := int32(1)
		if len(args) > 0 {
			inc = args[0].Int()
		}
		self.SetField("_permits", vm.IntVal(self.GetField("_permits").Int()+inc))
		return vm.NullVal(), nil
	})

	v.RegisterHostClass("Ljava/util/concurrent/locks/Condition;", "Ljava/lang/Object;")
	for _, m := range []string{"await", "awaitUninterruptibly", "awaitNanos", "awaitUntil", "signal", "signalAll"} {
		v.RegisterNative("Ljava/util/concurrent/locks/Condition;", m, "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(true), nil
		})
	}
}
