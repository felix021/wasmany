package elfjni

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// zlibByteReader implements both io.Reader and io.ByteReader so compress/flate
// consumes bytes directly without creating a 4 KiB lookahead bufio.Reader.
type zlibByteReader struct {
	readFn func([]byte) (int, error)
	unread []byte
	one    [1]byte
}

func (z *zlibByteReader) Read(p []byte) (int, error) {
	if len(z.unread) > 0 {
		n := copy(p, z.unread)
		z.unread = z.unread[n:]
		return n, nil
	}
	return z.readFn(p)
}

func (z *zlibByteReader) ReadByte() (byte, error) {
	if len(z.unread) > 0 {
		b := z.unread[0]
		z.unread = z.unread[1:]
		return b, nil
	}
	n, err := z.readFn(z.one[:])
	if n == 1 {
		return z.one[0], nil
	}
	return 0, err
}

// initZlibAndExtraBionic registers standard Android libz.so (zlib 1.2.x LP64 z_stream)
// and additional standard POSIX / Bionic C functions used by NDK libraries and unpackers.
//
// AArch64 LP64 z_stream layout (112 bytes):
//
//	0x00: const Bytef *next_in
//	0x08: uInt avail_in (4B) + 4B pad
//	0x10: uLong total_in (8B)
//	0x18: Bytef *next_out
//	0x20: uInt avail_out (4B) + 4B pad
//	0x28: uLong total_out (8B)
//	0x30: const char *msg
//	0x38: struct internal_state *state
func (r *Runtime) initZlibAndExtraBionic() {
	// Pre-allocate standard IEEE CRC32 lookup table (256 * 4 = 1024 bytes) for get_crc_table().
	crcTblAddr := r.Mem.Calloc(256, 4)
	for i := 0; i < 256; i++ {
		r.Mem.Write32(crcTblAddr+uint64(i)*4, crc32.IEEETable[i])
	}
	r.regSym("get_crc_table", func(cpu *arm64.CPU) error {
		cpu.X[0] = crcTblAddr
		return nil
	})
	r.regSym("crc32", func(cpu *arm64.CPU) error {
		crc := uint32(cpu.X[0])
		bufAddr := cpu.X[1]
		length := uint64(uint32(cpu.X[2]))
		if bufAddr == 0 {
			cpu.X[0] = 0
			return nil
		}
		if length == 0 {
			cpu.X[0] = uint64(crc)
			return nil
		}
		if b, ok := r.Mem.Slice(bufAddr, length); ok {
			cpu.X[0] = uint64(crc32.Update(crc, crc32.IEEETable, b))
		} else {
			cpu.X[0] = uint64(crc)
		}
		return nil
	})

	type zFeedReader struct {
		mu       sync.Mutex
		buf      []byte
		pos      int
		closed   bool
		needInCh chan struct{}
		hasInCh  chan struct{}
	}
	feedRead := func(f *zFeedReader, p []byte) (int, error) {
		for {
			f.mu.Lock()
			if f.pos < len(f.buf) {
				n := copy(p, f.buf[f.pos:])
				f.pos += n
				if f.pos == len(f.buf) {
					f.buf = f.buf[:0]
					f.pos = 0
				}
				f.mu.Unlock()
				return n, nil
			}
			if f.closed {
				f.mu.Unlock()
				return 0, io.EOF
			}
			f.mu.Unlock()
			select {
			case f.needInCh <- struct{}{}:
			default:
			}
			<-f.hasInCh
		}
	}
	type zFeedWrap struct {
		f *zFeedReader
	}
	_ = feedRead
	_ = zFeedWrap{}

	const maxInflateOutBuf = 512 * 1024 // 512 KiB streaming backpressure cap per z_stream
	type zStreamState struct {
		windowBits int
		isDeflate  bool
		level      int
		inBuf      []byte
		outMu      sync.Mutex
		outBuf     []byte
		outPos     int
		done       bool
		started    bool
		pausedOut  bool
		feed       *zFeedReader
		outFullCh  chan struct{}
		outSpaceCh chan struct{}
		closeCh    chan struct{}
		doneCh     chan struct{}
		closeOnce  sync.Once
	}
	closeStream := func(st *zStreamState) {
		if st == nil {
			return
		}
		st.closeOnce.Do(func() {
			if st.closeCh != nil {
				close(st.closeCh)
			}
			if st.feed != nil {
				st.feed.mu.Lock()
				st.feed.closed = true
				st.feed.mu.Unlock()
				select {
				case st.feed.hasInCh <- struct{}{}:
				default:
				}
			}
			if st.outSpaceCh != nil {
				select {
				case st.outSpaceCh <- struct{}{}:
				default:
				}
			}
		})
	}
	var zMu sync.Mutex
	zStates := map[uint64]*zStreamState{}
	r.cleanupZlib = func() {
		zMu.Lock()
		active := make([]*zStreamState, 0, len(zStates))
		for k, st := range zStates {
			active = append(active, st)
			delete(zStates, k)
		}
		zMu.Unlock()
		for _, st := range active {
			closeStream(st)
		}
	}

	initInflate := func(strmAddr uint64, wbits int) int32 {
		if strmAddr == 0 {
			return -2 // Z_STREAM_ERROR
		}
		zMu.Lock()
		if old := zStates[strmAddr]; old != nil {
			closeStream(old)
		}
		zStates[strmAddr] = &zStreamState{
			windowBits: wbits,
			feed: &zFeedReader{
				needInCh: make(chan struct{}, 1),
				hasInCh:  make(chan struct{}, 1),
			},
			outFullCh:  make(chan struct{}, 1),
			outSpaceCh: make(chan struct{}, 1),
			closeCh:    make(chan struct{}),
			doneCh:     make(chan struct{}),
		}
		zMu.Unlock()
		r.Mem.Write64(strmAddr+0x10, 0)
		r.Mem.Write64(strmAddr+0x28, 0)
		r.Mem.Write64(strmAddr+0x38, strmAddr)
		return 0 // Z_OK
	}
	r.regSym("inflateInit_", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(int64(initInflate(cpu.X[0], 15)))
		return nil
	})
	r.regSym("inflateInit2_", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(int64(initInflate(cpu.X[0], int(int32(cpu.X[1])))))
		return nil
	})
	r.regSym("inflate", func(cpu *arm64.CPU) error {
		strm := cpu.X[0]
		zMu.Lock()
		st := zStates[strm]
		zMu.Unlock()
		if st == nil {
			cpu.X[0] = ^uint64(1) // Z_STREAM_ERROR (-2)
			return nil
		}
		nextIn := r.Mem.Read64(strm + 0x00)
		availIn := uint64(r.Mem.Read32(strm + 0x08))
		totalIn := r.Mem.Read64(strm + 0x10)
		nextOut := r.Mem.Read64(strm + 0x18)
		availOut := uint64(r.Mem.Read32(strm + 0x20))
		totalOut := r.Mem.Read64(strm + 0x28)

		if availIn > 0 {
			if nextIn == 0 {
				cpu.X[0] = ^uint64(1) // Z_STREAM_ERROR (-2)
				return nil
			}
			if _, ok := r.Mem.Slice(nextIn, availIn); !ok {
				cpu.X[0] = ^uint64(2) // Z_DATA_ERROR (-3)
				return nil
			}
		}

		st.outMu.Lock()
		pendingOut := len(st.outBuf) - st.outPos
		st.outMu.Unlock()

		if !st.done && pendingOut < maxInflateOutBuf && (availIn > 0 || st.pausedOut) {
			if availIn > 0 {
				chunk, ok := r.Mem.Slice(nextIn, availIn)
				if !ok {
					cpu.X[0] = ^uint64(2) // Z_DATA_ERROR (-3)
					return nil
				}
				cp := make([]byte, len(chunk))
				copy(cp, chunk)
				st.feed.mu.Lock()
				st.feed.buf = append(st.feed.buf, cp...)
				st.feed.mu.Unlock()
			}
			// Drain stale signals before waking worker
			select {
			case <-st.feed.needInCh:
			default:
			}
			select {
			case <-st.outFullCh:
			default:
			}
			if !st.started {
				st.started = true
				wb := st.windowBits
				br := &zlibByteReader{
					readFn: func(p []byte) (int, error) { return feedRead(st.feed, p) },
				}
				go func() {
					defer close(st.doneCh)
					var rd io.ReadCloser
					var err error
					switch {
					case wb < 0:
						rd = flate.NewReader(br)
					case wb > 15:
						// Peek first 2 bytes to distinguish gzip (1f 8b) vs zlib
						b0, e0 := br.ReadByte()
						if e0 != nil {
							return
						}
						b1, e1 := br.ReadByte()
						if e1 != nil {
							return
						}
						br.unread = []byte{b0, b1}
						if b0 == 0x1f && b1 == 0x8b {
							rd, err = gzip.NewReader(br)
						} else {
							rd, err = zlib.NewReader(br)
						}
					default:
						rd, err = zlib.NewReader(br)
					}
					if err != nil || rd == nil {
						return
					}
					defer rd.Close()
					tmp := make([]byte, 32768)
					for {
						n, rerr := rd.Read(tmp)
						var curPending int
						if n > 0 {
							st.outMu.Lock()
							st.outBuf = append(st.outBuf, tmp[:n]...)
							curPending = len(st.outBuf) - st.outPos
							st.outMu.Unlock()
						}
						if rerr != nil {
							return
						}
						if curPending >= maxInflateOutBuf {
							select {
							case st.outFullCh <- struct{}{}:
							default:
							}
							select {
							case <-st.outSpaceCh:
							case <-st.closeCh:
								return
							}
						}
					}
				}()
			} else {
				if st.pausedOut {
					st.pausedOut = false
					select {
					case st.outSpaceCh <- struct{}{}:
					default:
					}
				}
				if availIn > 0 {
					select {
					case st.feed.hasInCh <- struct{}{}:
					default:
					}
				}
			}
			// Wait until worker needs more input, hits output backpressure cap, or finishes stream
			select {
			case <-st.feed.needInCh:
			case <-st.outFullCh:
				st.pausedOut = true
			case <-st.doneCh:
				st.done = true
			}
			if availIn > 0 {
				st.feed.mu.Lock()
				leftover := uint64(len(st.feed.buf) - st.feed.pos)
				// Reclaim unconsumed tail so the caller's preserved next_in..next_in+leftover
				// is not duplicated on the next inflate() call.
				st.feed.buf = st.feed.buf[:0]
				st.feed.pos = 0
				st.feed.mu.Unlock()
				var consumed uint64
				if leftover < availIn {
					consumed = availIn - leftover
				} else {
					consumed = 0
				}
				r.Mem.Write64(strm+0x00, nextIn+consumed)
				r.Mem.Write32(strm+0x08, uint32(availIn-consumed))
				r.Mem.Write64(strm+0x10, totalIn+consumed)
			}
		}

		st.outMu.Lock()
		rem := len(st.outBuf) - st.outPos
		if rem > 0 && availOut > 0 && nextOut != 0 {
			n := rem
			if uint64(n) > availOut {
				n = int(availOut)
			}
			_ = r.Mem.WriteBytes(nextOut, st.outBuf[st.outPos:st.outPos+n])
			st.outPos += n
			if st.outPos == len(st.outBuf) {
				st.outBuf = st.outBuf[:0]
				st.outPos = 0
			} else if st.outPos >= maxInflateOutBuf {
				nRem := copy(st.outBuf, st.outBuf[st.outPos:])
				st.outBuf = st.outBuf[:nRem]
				st.outPos = 0
			}
			r.Mem.Write64(strm+0x18, nextOut+uint64(n))
			r.Mem.Write32(strm+0x20, uint32(availOut-uint64(n)))
			r.Mem.Write64(strm+0x28, totalOut+uint64(n))
		}
		doneAndEmpty := st.done && st.outPos >= len(st.outBuf)
		st.outMu.Unlock()

		if doneAndEmpty {
			cpu.X[0] = 1 // Z_STREAM_END
		} else {
			cpu.X[0] = 0 // Z_OK
		}
		return nil
	})
	r.regSym("inflateEnd", func(cpu *arm64.CPU) error {
		zMu.Lock()
		st := zStates[cpu.X[0]]
		delete(zStates, cpu.X[0])
		zMu.Unlock()
		closeStream(st)
		cpu.X[0] = 0
		return nil
	})
	initDeflate := func(strmAddr uint64, level, wbits int) int32 {
		if strmAddr == 0 {
			return -2
		}
		zMu.Lock()
		old := zStates[strmAddr]
		zStates[strmAddr] = &zStreamState{windowBits: wbits, isDeflate: true, level: level}
		zMu.Unlock()
		closeStream(old)
		r.Mem.Write64(strmAddr+0x10, 0)
		r.Mem.Write64(strmAddr+0x28, 0)
		r.Mem.Write64(strmAddr+0x38, strmAddr)
		return 0
	}
	r.regSym("deflateInit_", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(int64(initDeflate(cpu.X[0], int(int32(cpu.X[1])), 15)))
		return nil
	})
	r.regSym("deflateInit2_", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(int64(initDeflate(cpu.X[0], int(int32(cpu.X[1])), int(int32(cpu.X[3])))))
		return nil
	})
	r.regSym("deflate", func(cpu *arm64.CPU) error {
		strm := cpu.X[0]
		flush := int32(cpu.X[1])
		zMu.Lock()
		st := zStates[strm]
		zMu.Unlock()
		if st == nil {
			cpu.X[0] = ^uint64(1)
			return nil
		}
		nextIn := r.Mem.Read64(strm + 0x00)
		availIn := uint64(r.Mem.Read32(strm + 0x08))
		totalIn := r.Mem.Read64(strm + 0x10)
		nextOut := r.Mem.Read64(strm + 0x18)
		availOut := uint64(r.Mem.Read32(strm + 0x20))
		totalOut := r.Mem.Read64(strm + 0x28)
		if availIn > 0 && nextIn != 0 {
			if chunk, ok := r.Mem.Slice(nextIn, availIn); ok {
				st.inBuf = append(st.inBuf, chunk...)
			}
			r.Mem.Write64(strm+0x00, nextIn+availIn)
			r.Mem.Write32(strm+0x08, 0)
			r.Mem.Write64(strm+0x10, totalIn+availIn)
		}
		if flush == 4 && !st.done { // Z_FINISH
			var buf bytes.Buffer
			if st.windowBits < 0 {
				fw, _ := flate.NewWriter(&buf, flate.DefaultCompression)
				_, _ = fw.Write(st.inBuf)
				_ = fw.Close()
			} else if st.windowBits > 15 {
				gw := gzip.NewWriter(&buf)
				_, _ = gw.Write(st.inBuf)
				_ = gw.Close()
			} else {
				zw := zlib.NewWriter(&buf)
				_, _ = zw.Write(st.inBuf)
				_ = zw.Close()
			}
			st.outBuf = buf.Bytes()
			st.outPos = 0
			st.done = true
		}
		rem := len(st.outBuf) - st.outPos
		if rem > 0 && availOut > 0 && nextOut != 0 {
			n := rem
			if uint64(n) > availOut {
				n = int(availOut)
			}
			_ = r.Mem.WriteBytes(nextOut, st.outBuf[st.outPos:st.outPos+n])
			st.outPos += n
			r.Mem.Write64(strm+0x18, nextOut+uint64(n))
			r.Mem.Write32(strm+0x20, uint32(availOut-uint64(n)))
			r.Mem.Write64(strm+0x28, totalOut+uint64(n))
		}
		if st.done && st.outPos >= len(st.outBuf) {
			cpu.X[0] = 1 // Z_STREAM_END
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("deflateEnd", func(cpu *arm64.CPU) error {
		zMu.Lock()
		delete(zStates, cpu.X[0])
		zMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("uncompress", func(cpu *arm64.CPU) error {
		const maxUncompressBytes = 64 << 20 // 64 MiB decompression bomb guard
		dst, dstLenPtr, src, srcLen := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
		if src == 0 || dst == 0 || dstLenPtr == 0 {
			cpu.X[0] = ^uint64(1)
			return nil
		}
		if _, ok := r.Mem.Slice(dstLenPtr, 8); !ok {
			cpu.X[0] = ^uint64(1)
			return nil
		}
		maxDst := r.Mem.Read64(dstLenPtr)
		limit := maxDst
		if limit > maxUncompressBytes {
			limit = maxUncompressBytes
		}
		in, ok := r.Mem.Slice(src, srcLen)
		if !ok {
			cpu.X[0] = ^uint64(2) // Z_DATA_ERROR
			return nil
		}
		zr, err := zlib.NewReader(bytes.NewReader(in))
		if err != nil {
			cpu.X[0] = ^uint64(2)
			return nil
		}
		dec, rerr := io.ReadAll(io.LimitReader(zr, int64(limit)+1))
		if uint64(len(dec)) > maxDst || uint64(len(dec)) > limit {
			_ = zr.Close()
			cpu.X[0] = ^uint64(4) // Z_BUF_ERROR (-5)
			return nil
		}
		cerr := zr.Close()
		if rerr != nil || cerr != nil {
			cpu.X[0] = ^uint64(2)
			return nil
		}
		if len(dec) > 0 && !r.Mem.WriteBytes(dst, dec) {
			cpu.X[0] = ^uint64(1)
			return nil
		}
		r.Mem.Write64(dstLenPtr, uint64(len(dec)))
		cpu.X[0] = 0
		return nil
	})

	// Additional standard Bionic/POSIX symbols commonly resolved via dlsym()
	if fn, ok := r.traps[r.symTramp["fstat"]]; ok {
		r.regSym("fstat64", fn)
	}
	if fn, ok := r.traps[r.symTramp["lstat"]]; ok {
		r.regSym("lstat64", fn)
	}
	if fn, ok := r.traps[r.symTramp["stat"]]; ok {
		r.regSym("stat64", fn)
		r.regSym("fstatat64", func(cpu *arm64.CPU) error {
			// fstatat64(dirfd, path, statbuf, flags) -> forward (path, statbuf) to stat
			orig0, orig1 := cpu.X[0], cpu.X[1]
			cpu.X[0] = orig1
			cpu.X[1] = cpu.X[2]
			err := fn(cpu)
			_ = orig0
			return err
		})
	}
	if fn, ok := r.traps[r.symTramp["strchr"]]; ok {
		r.regSym("__strchr_chk", fn)
	}
	if fn, ok := r.traps[r.symTramp["strcat"]]; ok {
		r.regSym("__strcat_chk", fn)
	}
	r.regSym("__strlcpy_chk", func(cpu *arm64.CPU) error {
		dst, src, sz := cpu.X[0], cpu.X[1], cpu.X[2]
		s := r.Mem.ReadCString(src)
		if sz > 0 {
			n := uint64(len(s))
			if n >= sz {
				n = sz - 1
			}
			_ = r.Mem.WriteBytes(dst, append([]byte(s[:n]), 0))
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("strnlen", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		maxLen := cpu.X[1]
		if uint64(len(s)) > maxLen {
			cpu.X[0] = maxLen
		} else {
			cpu.X[0] = uint64(len(s))
		}
		return nil
	})
	r.regSym("strcasestr", func(cpu *arm64.CPU) error {
		hAddr := cpu.X[0]
		h := r.Mem.ReadCString(hAddr)
		n := r.Mem.ReadCString(cpu.X[1])
		idx := strings.Index(strings.ToLower(h), strings.ToLower(n))
		if idx < 0 {
			cpu.X[0] = 0
		} else {
			cpu.X[0] = hAddr + uint64(idx)
		}
		return nil
	})
	parseFloat := func(cpu *arm64.CPU) error {
		addr, endPtr := cpu.X[0], cpu.X[1]
		s := r.Mem.ReadCString(addr)
		trimmed := strings.TrimLeft(s, " \t\n\r")
		lead := len(s) - len(trimmed)
		i := 0
		if i < len(trimmed) && (trimmed[i] == '+' || trimmed[i] == '-') {
			i++
		}
		for i < len(trimmed) && ((trimmed[i] >= '0' && trimmed[i] <= '9') || trimmed[i] == '.' || trimmed[i] == 'e' || trimmed[i] == 'E' || (i > 0 && (trimmed[i-1] == 'e' || trimmed[i-1] == 'E') && (trimmed[i] == '+' || trimmed[i] == '-'))) {
			i++
		}
		v, err := strconv.ParseFloat(trimmed[:i], 64)
		if err != nil {
			v = 0
			if endPtr != 0 {
				r.Mem.Write64(endPtr, addr)
			}
		} else if endPtr != 0 {
			r.Mem.Write64(endPtr, addr+uint64(lead+i))
		}
		cpu.SetD(0, v)
		return nil
	}
	r.regSym("strtod", parseFloat)
	r.regSym("strtold", parseFloat)
	r.regSym("fdopen", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		if r.getFD(fd) == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = 0
			return nil
		}
		fp := r.Mem.Calloc(1, 16)
		r.Mem.Write32(fp, uint32(fd))
		cpu.X[0] = fp
		return nil
	})
	r.regSym("getc", func(cpu *arm64.CPU) error {
		fp := cpu.X[0]
		if fp == 0 {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		fd := int32(r.Mem.Read32(fp))
		f := r.getFD(fd)
		if f == nil {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		if int(f.Offset) >= len(f.Data) {
			f.mu.Unlock()
			r.Mem.Write32(fp+4, 1)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		b := f.Data[f.Offset]
		f.Offset++
		f.mu.Unlock()
		cpu.X[0] = uint64(b)
		return nil
	})
	r.regSym("clearerr", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0]+4, 0)
		}
		return nil
	})
	r.regSym("puts", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(len(r.Mem.ReadCString(cpu.X[0])) + 1)
		return nil
	})
	r.regSym("putchar", func(cpu *arm64.CPU) error { return nil })
	r.regSym("remove", func(cpu *arm64.CPU) error {
		p := r.Mem.ReadCString(cpu.X[0])
		if r.Env != nil && r.Env.VFS != nil {
			r.Env.VFS.Remove(p)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_equal", func(cpu *arm64.CPU) error {
		if cpu.X[0] == cpu.X[1] {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	// POSIX unnamed semaphores (Bionic sem_t is a 4-byte unsigned count).
	// Implement true blocking semantics: Dart/Flutter task runners and worker
	// pools rely on sem_wait blocking when count reaches 0.
	var semMu sync.Mutex
	semWaiters := make(map[uint64][]chan struct{})
	removeSemWaiter := func(addr uint64, ch chan struct{}) {
		semMu.Lock()
		list := semWaiters[addr]
		for i, w := range list {
			if w == ch {
				list = append(list[:i], list[i+1:]...)
				if len(list) == 0 {
					delete(semWaiters, addr)
				} else {
					semWaiters[addr] = list
				}
				break
			}
		}
		semMu.Unlock()
	}
	r.regSym("sem_init", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		semMu.Lock()
		r.Mem.Write32(addr, uint32(cpu.X[2]))
		delete(semWaiters, addr)
		semMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sem_post", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		semMu.Lock()
		r.Mem.Write32(addr, r.Mem.Read32(addr)+1)
		var wake chan struct{}
		if list := semWaiters[addr]; len(list) > 0 {
			wake = list[0]
			if len(list) == 1 {
				delete(semWaiters, addr)
			} else {
				semWaiters[addr] = list[1:]
			}
		}
		semMu.Unlock()
		if wake != nil {
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sem_wait", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		for {
			semMu.Lock()
			if v := r.Mem.Read32(addr); v > 0 {
				r.Mem.Write32(addr, v-1)
				semMu.Unlock()
				cpu.X[0] = 0
				return nil
			}
			ch := make(chan struct{}, 1)
			semWaiters[addr] = append(semWaiters[addr], ch)
			semMu.Unlock()
			select {
			case <-ch:
			case <-r.closedCh:
				removeSemWaiter(addr, ch)
				r.setErrno(cpu, errEINTR)
				cpu.X[0] = ^uint64(0)
				return errRuntimeClosed
			}
		}
	})
	r.regSym("sem_trywait", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		semMu.Lock()
		v := r.Mem.Read32(addr)
		if v > 0 {
			r.Mem.Write32(addr, v-1)
			semMu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		semMu.Unlock()
		r.setErrno(cpu, errEAGAIN)
		cpu.X[0] = ^uint64(0)
		return nil
	})
	r.regSym("sem_destroy", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr != 0 {
			semMu.Lock()
			delete(semWaiters, addr)
			semMu.Unlock()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sem_close", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("signal", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("kill", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("getppid", func(cpu *arm64.CPU) error { cpu.X[0] = 1000; return nil })
	r.regSym("ptrace", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("setenv", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("sched_setaffinity", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("setmntent", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("getmntent", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("endmntent", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("difftime", func(cpu *arm64.CPU) error {
		cpu.SetD(0, float64(int64(cpu.X[0])-int64(cpu.X[1])))
		return nil
	})
	r.regSym("uname", func(cpu *arm64.CPU) error {
		buf := cpu.X[0]
		if buf == 0 {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		fields := [6]string{"Linux", "localhost", "5.15.137-android14-11-g6b8f3c", "#1 SMP PREEMPT", "aarch64", "(none)"}
		for i, s := range fields {
			b := make([]byte, 65)
			copy(b, s)
			_ = r.Mem.WriteBytes(buf+uint64(i)*65, b)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("inet_aton", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		dst := cpu.X[1]
		parts := strings.Split(s, ".")
		if len(parts) != 4 {
			cpu.X[0] = 0
			return nil
		}
		var b [4]byte
		for i, p := range parts {
			v, err := strconv.Atoi(p)
			if err != nil || v < 0 || v > 255 {
				cpu.X[0] = 0
				return nil
			}
			b[i] = byte(v)
		}
		if dst != 0 {
			r.Mem.Write32(dst, binary.LittleEndian.Uint32(b[:]))
		}
		cpu.X[0] = 1
		return nil
	})
	// Wide-char helpers (AArch64 wchar_t = uint32)
	r.regSym("wcslen", func(cpu *arm64.CPU) error {
		p := cpu.X[0]
		var n uint64
		for p != 0 && r.Mem.Read32(p+n*4) != 0 && n < 1<<20 {
			n++
		}
		cpu.X[0] = n
		return nil
	})
	const maxWideElems = 1 << 26 // 64M wchar_t elements (256 MiB) overflow & DoS guard
	r.regSym("wmemcpy", func(cpu *arm64.CPU) error {
		dst, src, count := cpu.X[0], cpu.X[1], cpu.X[2]
		if count > 0 && count <= maxWideElems {
			byteLen := count * 4
			if s, ok := r.Mem.Slice(src, byteLen); ok {
				if d, ok2 := r.Mem.Slice(dst, byteLen); ok2 {
					copy(d, s)
				}
			}
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("wmemmove", func(cpu *arm64.CPU) error {
		dst, src, count := cpu.X[0], cpu.X[1], cpu.X[2]
		if count > 0 && count <= maxWideElems {
			byteLen := count * 4
			if s, ok := r.Mem.Slice(src, byteLen); ok {
				if d, ok2 := r.Mem.Slice(dst, byteLen); ok2 {
					copy(d, s)
				}
			}
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("wmemset", func(cpu *arm64.CPU) error {
		dst, wc, count := cpu.X[0], uint32(cpu.X[1]), cpu.X[2]
		if count > 0 && count <= maxWideElems {
			byteLen := count * 4
			if d, ok := r.Mem.Slice(dst, byteLen); ok {
				for i := uint64(0); i < count; i++ {
					binary.LittleEndian.PutUint32(d[i*4:], wc)
				}
			}
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("wmemcmp", func(cpu *arm64.CPU) error {
		a, b, count := cpu.X[0], cpu.X[1], cpu.X[2]
		if count == 0 || count > maxWideElems {
			cpu.X[0] = 0
			return nil
		}
		byteLen := count * 4
		sa, okA := r.Mem.Slice(a, byteLen)
		sb, okB := r.Mem.Slice(b, byteLen)
		if !okA || !okB {
			cpu.X[0] = 0
			return nil
		}
		for i := uint64(0); i < count; i++ {
			va := binary.LittleEndian.Uint32(sa[i*4:])
			vb := binary.LittleEndian.Uint32(sb[i*4:])
			if va < vb {
				cpu.X[0] = ^uint64(0)
				return nil
			}
			if va > vb {
				cpu.X[0] = 1
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	// Bionic <ctype.h> tables: extern const char* _ctype_ = _C_ctype_ (257 entries: EOF at [0], 0..255 at [1..256]).
	const (
		ctypeU = 0x01
		ctypeL = 0x02
		ctypeN = 0x04
		ctypeS = 0x08
		ctypeP = 0x10
		ctypeC = 0x20
		ctypeX = 0x40
		ctypeB = 0x80
	)
	var ctypeTab [257]byte
	for c := 0; c < 256; c++ {
		var f byte
		switch {
		case c == 0x20:
			f = ctypeS | ctypeB
		case c >= 0x09 && c <= 0x0d:
			f = ctypeC | ctypeS
		case c < 0x20 || c == 0x7f:
			f = ctypeC
		case c >= '0' && c <= '9':
			f = ctypeN
		case c >= 'A' && c <= 'F':
			f = ctypeU | ctypeX
		case c >= 'G' && c <= 'Z':
			f = ctypeU
		case c >= 'a' && c <= 'f':
			f = ctypeL | ctypeX
		case c >= 'g' && c <= 'z':
			f = ctypeL
		case (c >= 0x21 && c <= 0x2f) || (c >= 0x3a && c <= 0x40) || (c >= 0x5b && c <= 0x60) || (c >= 0x7b && c <= 0x7e):
			f = ctypeP
		}
		ctypeTab[1+c] = f
	}
	r.ctypeTabAddr = r.Mem.Calloc(257, 1)
	_ = r.Mem.WriteBytes(r.ctypeTabAddr, ctypeTab[:])
	r.ctypePtrAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.ctypePtrAddr, r.ctypeTabAddr)

	tolowerTab := r.Mem.Calloc(257, 2)
	toupperTab := r.Mem.Calloc(257, 2)
	r.Mem.Write16(tolowerTab, 0xffff)
	r.Mem.Write16(toupperTab, 0xffff)
	for c := 0; c < 256; c++ {
		lc, uc := uint16(c), uint16(c)
		if c >= 'A' && c <= 'Z' {
			lc = uint16(c + ('a' - 'A'))
		} else if c >= 'a' && c <= 'z' {
			uc = uint16(c - ('a' - 'A'))
		}
		r.Mem.Write16(tolowerTab+uint64(1+c)*2, lc)
		r.Mem.Write16(toupperTab+uint64(1+c)*2, uc)
	}
	r.tolowerPtrAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.tolowerPtrAddr, tolowerTab)
	r.toupperPtrAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.toupperPtrAddr, toupperTab)

	defaultEnv := r.Mem.Calloc(1, 8)
	r.trapMu.Lock()
	r.symTramp["__fe_dfl_env"] = defaultEnv
	r.hostSyms["__fe_dfl_env"] = defaultEnv
	r.symTramp["_ctype_"] = r.ctypePtrAddr
	r.symTramp["_C_ctype_"] = r.ctypeTabAddr
	r.symTramp["_tolower_tab_"] = r.tolowerPtrAddr
	r.symTramp["_toupper_tab_"] = r.toupperPtrAddr
	r.hostSyms["_ctype_"] = r.ctypePtrAddr
	r.hostSyms["_C_ctype_"] = r.ctypeTabAddr
	r.hostSyms["_tolower_tab_"] = r.tolowerPtrAddr
	r.hostSyms["_toupper_tab_"] = r.toupperPtrAddr
	r.trapMu.Unlock()
}
