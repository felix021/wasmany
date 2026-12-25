package rt

import (
	"archive/zip"
	"encoding/binary"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type charBufState struct {
	chars    []uint16
	arrObj   *vm.Object
	offset   int
	pos      int
	lim      int
	cap      int
	mark     int
	readOnly bool
}

func (cb *charBufState) getAt(i int) uint16 {
	if cb.arrObj != nil {
		ints := cb.arrObj.Ints()
		idx := cb.offset + i
		if idx >= 0 && idx < len(ints) {
			return uint16(ints[idx])
		}
		return 0
	}
	idx := cb.offset + i
	if idx >= 0 && idx < len(cb.chars) {
		return cb.chars[idx]
	}
	return 0
}

func (cb *charBufState) setAt(i int, ch uint16) {
	if cb.readOnly {
		return
	}
	if cb.arrObj != nil {
		ints := cb.arrObj.Ints()
		idx := cb.offset + i
		if idx >= 0 && idx < len(ints) {
			ints[idx] = int64(ch)
		}
		return
	}
	idx := cb.offset + i
	if idx >= 0 && idx < len(cb.chars) {
		cb.chars[idx] = ch
	}
}

func (cb *charBufState) remainingSlice() []uint16 {
	n := cb.lim - cb.pos
	if n <= 0 {
		return nil
	}
	out := make([]uint16, n)
	for i := 0; i < n; i++ {
		out[i] = cb.getAt(cb.pos + i)
	}
	return out
}

const (
	nioUnderflow = iota
	nioOverflow
	nioMalformed
	nioUnmappable
)

const (
	nioReset = iota
	nioCoding
	nioEnd
	nioFlushed
)

type nioCoderResult struct {
	kind, length int
}

type nioCharsetCoder struct {
	charset               *vm.Object
	name                  string
	malformed, unmappable string
	replacement           []byte
	replacementChars      []uint16
	state                 int
	marked, little        bool
}

func newNIOCharsetCoder(charset *vm.Object) *nioCharsetCoder {
	c := &nioCharsetCoder{charset: charset, name: charsetName(charset), replacement: []byte{'?'}, replacementChars: []uint16{0xfffd}}
	switch c.name {
	case "UTF-16", "UTF-16BE":
		c.replacement = []byte{0xff, 0xfd}
	case "UTF-16LE":
		c.replacement = []byte{0xfd, 0xff}
	}
	c.reset()
	return c
}

func nioCoderState(v *vm.VM, object *vm.Object) *nioCharsetCoder {
	if coder, ok := object.Data.(*nioCharsetCoder); ok && coder != nil {
		return coder
	}
	charset, _ := object.Data.(*vm.Object)
	if charset == nil {
		value, _ := v.CallStatic(javaCharsetClass, "defaultCharset", "()"+javaCharsetClass)
		charset = value.Ref
	}
	coder := newNIOCharsetCoder(charset)
	object.Data = coder
	return coder
}

func (c *nioCharsetCoder) reset() {
	c.state = nioReset
	c.marked = false
	c.little = c.name == "UTF-16LE"
}

func (c *nioCharsetCoder) begin(end bool) bool {
	if c.state == nioFlushed || c.state == nioEnd && !end {
		return false
	}
	c.state = nioCoding
	if end {
		c.state = nioEnd
	}
	return true
}

func (c *nioCharsetCoder) action(kind int) string {
	if kind == nioMalformed {
		return c.malformed
	}
	return c.unmappable
}

func (c *nioCharsetCoder) byteOrder() binary.ByteOrder {
	if c.little {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

func (c *nioCharsetCoder) coefficients(encode bool) (average, maximum float32) {
	if !encode {
		average = 1
		if strings.HasPrefix(c.name, "UTF-16") || c.name == "GB2312" || c.name == "GBK" {
			average = 0.5
		}
		return average, 1
	}
	switch c.name {
	case "UTF-8":
		return 1.1, 3
	case "UTF-16":
		return 2, 4
	case "UTF-16BE", "UTF-16LE", "GB2312", "GBK":
		return 2, 2
	default:
		return 1, 1
	}
}

func nioCharUnits(v *vm.VM, object *vm.Object) []uint16 {
	if object != nil {
		if cb, ok := object.Data.(*charBufState); ok {
			return cb.remainingSlice()
		}
		if units := object.GetUTF16(); units != nil {
			return units
		}
	}
	return utf16.Encode([]rune(v.GoString(object)))
}

func (c *nioCharsetCoder) encode(in *charBufState, end bool, emit func([]byte) bool) nioCoderResult {
	if c.name == "UTF-16" && !c.marked && in.pos < in.lim {
		if !emit([]byte{0xfe, 0xff}) {
			return nioCoderResult{kind: nioOverflow}
		}
		c.marked = true
	}
	var encoded [4]byte
	for in.pos < in.lim {
		first := in.getAt(in.pos)
		r, consumed, kind := rune(first), 1, nioUnderflow
		var second uint16
		switch {
		case first >= 0xd800 && first <= 0xdbff:
			if in.pos+1 >= in.lim {
				if !end {
					return nioCoderResult{kind: nioUnderflow}
				}
				kind = nioMalformed
			} else {
				second = in.getAt(in.pos + 1)
				if second >= 0xdc00 && second <= 0xdfff {
					r, consumed = utf16.DecodeRune(rune(first), rune(second)), 2
				} else {
					kind = nioMalformed
				}
			}
		case first >= 0xdc00 && first <= 0xdfff:
			kind = nioMalformed
		}
		n := 0
		if kind == nioUnderflow {
			switch c.name {
			case "US-ASCII", "ISO-8859-1":
				if r > 255 || c.name == "US-ASCII" && r > 127 {
					kind = nioUnmappable
				} else {
					encoded[0], n = byte(r), 1
				}
			case "GB2312", "GBK":
				n = gbEncodeRune(encoded[:], r, c.name == "GB2312")
				if n == 0 {
					kind = nioUnmappable
				}
			case "UTF-16", "UTF-16LE", "UTF-16BE":
				order := c.byteOrder()
				order.PutUint16(encoded[:], first)
				n = 2
				if consumed == 2 {
					order.PutUint16(encoded[2:], second)
					n = 4
				}
			default:
				n = utf8.EncodeRune(encoded[:], r)
			}
		}
		data := encoded[:n]
		if kind != nioUnderflow {
			switch c.action(kind) {
			case "IGNORE":
				in.pos += consumed
				continue
			case "REPLACE":
				data = c.replacement
			default:
				return nioCoderResult{kind: kind, length: consumed}
			}
		}
		if !emit(data) {
			return nioCoderResult{kind: nioOverflow}
		}
		in.pos += consumed
	}
	return nioCoderResult{kind: nioUnderflow}
}

func nioUTF8Rune(b []byte, end bool) (rune, int, int) {
	r, n := utf8.DecodeRune(b)
	if r != utf8.RuneError || n > 1 {
		return r, n, nioUnderflow
	}
	first := b[0]
	width := 0
	switch {
	case first >= 0xc2 && first <= 0xdf:
		width = 2
	case first >= 0xe0 && first <= 0xef:
		width = 3
	case first >= 0xf0 && first <= 0xf4:
		width = 4
	default:
		return 0, 1, nioMalformed
	}
	for n < width && n < len(b) && b[n]&0xc0 == 0x80 {
		if n == 1 && (first == 0xe0 && b[n] < 0xa0 || first == 0xf0 && b[n] < 0x90 || first == 0xf4 && b[n] >= 0x90) {
			break
		}
		n++
	}
	if !end && n < width && n == len(b) {
		return 0, 0, nioUnderflow
	}
	return 0, n, nioMalformed
}

func (c *nioCharsetCoder) decodeRune(b []byte, end bool) (rune, int, int) {
	switch c.name {
	case "ISO-8859-1":
		return rune(b[0]), 1, nioUnderflow
	case "US-ASCII":
		if b[0] > 127 {
			return 0, 1, nioMalformed
		}
		return rune(b[0]), 1, nioUnderflow
	case "GB2312", "GBK":
		return gbDecodeRune(b, end, c.name == "GB2312")
	case "UTF-16", "UTF-16LE", "UTF-16BE":
		order := c.byteOrder()
		if len(b) < 2 {
			if !end {
				return 0, 0, nioUnderflow
			}
			return 0, len(b), nioMalformed
		}
		first := rune(order.Uint16(b))
		if first >= 0xd800 && first <= 0xdbff {
			if len(b) < 4 {
				if !end {
					return 0, 0, nioUnderflow
				}
				return 0, len(b), nioMalformed
			}
			r := utf16.DecodeRune(first, rune(order.Uint16(b[2:])))
			if r == utf8.RuneError {
				return 0, 4, nioMalformed
			}
			return r, 4, nioUnderflow
		}
		if first >= 0xdc00 && first <= 0xdfff {
			return 0, 2, nioMalformed
		}
		return first, 2, nioUnderflow
	default:
		return nioUTF8Rune(b, end)
	}
}

func (c *nioCharsetCoder) decode(in []byte, pos *int, end bool, emit func([]uint16) bool) nioCoderResult {
	if c.name == "UTF-16" && !c.marked && len(in)-*pos >= 2 {
		switch binary.BigEndian.Uint16(in[*pos:]) {
		case 0xfeff:
			*pos += 2
		case 0xfffe:
			c.little = true
			*pos += 2
		}
		c.marked = true
	}
	var units [2]uint16
	for *pos < len(in) {
		r, consumed, kind := c.decodeRune(in[*pos:], end)
		if consumed == 0 {
			return nioCoderResult{kind: nioUnderflow}
		}
		var data []uint16
		if kind != nioUnderflow {
			switch c.action(kind) {
			case "IGNORE":
				*pos += consumed
				continue
			case "REPLACE":
				data = c.replacementChars
			default:
				return nioCoderResult{kind: kind, length: consumed}
			}
		} else if r <= 0xffff {
			units[0] = uint16(r)
			data = units[:1]
		} else {
			hi, lo := utf16.EncodeRune(r)
			units[0], units[1] = uint16(hi), uint16(lo)
			data = units[:]
		}
		if !emit(data) {
			return nioCoderResult{kind: nioOverflow}
		}
		*pos += consumed
	}
	return nioCoderResult{kind: nioUnderflow}
}

type writableChannelWriter struct {
	v  *vm.VM
	e  *Env
	ch *vm.Object
}

func (w *writableChannelWriter) Write(p []byte) (int, error) {
	if w.ch == nil || len(p) == 0 {
		return len(p), nil
	}
	if r, ok := w.ch.Data.(*rafState); ok && r != nil {
		if r.readOnly {
			return 0, io.ErrClosedPipe
		}
		r.writeAt(w.e, r.pos, p)
		r.pos += int64(len(p))
		return len(p), nil
	}
	arr := w.v.NewByteArray(p)
	bb, exc := w.v.CallStatic("Ljava/nio/ByteBuffer;", "wrap", "([B)Ljava/nio/ByteBuffer;", vm.RefVal(arr))
	if exc != nil || bb.Ref == nil {
		return 0, io.ErrShortWrite
	}
	total := 0
	for total < len(p) {
		res, wExc := w.v.CallVirtual(w.ch, "write", "(Ljava/nio/ByteBuffer;)I", bb)
		if wExc != nil {
			return total, io.ErrShortWrite
		}
		n := int(res.Int())
		if n <= 0 {
			return len(p), nil
		}
		total += n
	}
	return total, nil
}

func (w *writableChannelWriter) Flush() error {
	if w.ch != nil {
		if r, ok := w.ch.Data.(*rafState); ok && r != nil {
			r.syncToVFS(w.e)
		}
	}
	return nil
}

func (w *writableChannelWriter) Close() error {
	_ = w.Flush()
	if w.ch != nil {
		_, _ = w.v.CallVirtual(w.ch, "close", "()V")
	}
	return nil
}

type readableChannelReader struct {
	v  *vm.VM
	ch *vm.Object
}

func (r *readableChannelReader) Read(p []byte) (int, error) {
	if r.ch == nil || len(p) == 0 {
		return 0, io.EOF
	}
	if raf, ok := r.ch.Data.(*rafState); ok && raf != nil {
		if raf.pos >= int64(len(raf.buf)) {
			return 0, io.EOF
		}
		n := copy(p, raf.buf[raf.pos:])
		raf.pos += int64(n)
		return n, nil
	}
	arr := r.v.NewArray("[B", len(p))
	bb, exc := r.v.CallStatic("Ljava/nio/ByteBuffer;", "wrap", "([B)Ljava/nio/ByteBuffer;", vm.RefVal(arr))
	if exc != nil || bb.Ref == nil {
		return 0, io.EOF
	}
	res, rExc := r.v.CallVirtual(r.ch, "read", "(Ljava/nio/ByteBuffer;)I", bb)
	if rExc != nil {
		return 0, io.EOF
	}
	n := int(res.Int())
	if n < 0 {
		return 0, io.EOF
	}
	copy(p, arr.Bytes()[:n])
	return n, nil
}

func (r *readableChannelReader) Close() error {
	if r.ch != nil {
		_, _ = r.v.CallVirtual(r.ch, "close", "()V")
	}
	return nil
}

// RegisterAndroidV07Compat registers additional JDK NIO/Charset/Channels/Arrays/Lang APIs
func (e *Env) RegisterAndroidV07Compat() {
	v := e.VM

	// 1. Character.toString(char) & Character.toString(int)
	v.RegisterNative("Ljava/lang/Character;", "toString", "(C)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ch := uint16(args[0].Int())
		s := string(utf16.Decode([]uint16{ch}))
		o := v.NewString(s)
		if ch >= 0xD800 && ch <= 0xDFFF {
			o.SetUTF16([]uint16{ch})
		}
		return vm.RefVal(o), nil
	})
	v.RegisterNative("Ljava/lang/Character;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cp := rune(args[0].Int())
		if cp < 0 || cp > 0x10FFFF {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid code point")
		}
		return vm.RefVal(v.NewString(string(cp))), nil
	})

	// 2. System.setOut / setErr / setIn
	v.RegisterNative("Ljava/lang/System;", "setErr", "(Ljava/io/PrintStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			v.SetStaticField("Ljava/lang/System;", "err", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "setOut", "(Ljava/io/PrintStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			v.SetStaticField("Ljava/lang/System;", "out", args[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/lang/System;", "setIn", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 && args[0].Ref != nil {
			v.SetStaticField("Ljava/lang/System;", "in", args[0])
		}
		return vm.NullVal(), nil
	})

	// 3. Complete Arrays.fill primitive overloads ([S, [C, [F, [D)
	fillPrimRange := func(arr *vm.Object, from, to int, raw int64) *vm.Object {
		if arr == nil {
			return v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		s := arr.Ints()
		if from > to {
			return v.NewThrowable("Ljava/lang/IllegalArgumentException;", "fromIndex > toIndex")
		}
		if from < 0 || to > len(s) {
			return v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "index out of bounds")
		}
		for i := from; i < to; i++ {
			s[i] = raw
		}
		return nil
	}
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([SS)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		val := int64(int16(args[1].Int()))
		s := args[0].Ref.Ints()
		for i := range s {
			s[i] = val
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([SIIS)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), fillPrimRange(args[0].Ref, int(args[1].Int()), int(args[2].Int()), int64(int16(args[3].Int())))
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([CC)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		val := int64(uint16(args[1].Int()))
		s := args[0].Ref.Ints()
		for i := range s {
			s[i] = val
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([CIIC)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), fillPrimRange(args[0].Ref, int(args[1].Int()), int(args[2].Int()), int64(uint16(args[3].Int())))
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([FF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		val := int64(math.Float32bits(args[1].Float()))
		s := args[0].Ref.Ints()
		for i := range s {
			s[i] = val
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([FIIF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), fillPrimRange(args[0].Ref, int(args[1].Int()), int(args[2].Int()), int64(math.Float32bits(args[3].Float())))
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([DD)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		val := int64(math.Float64bits(args[1].Double()))
		s := args[0].Ref.Ints()
		for i := range s {
			s[i] = val
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Arrays;", "fill", "([DIID)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), fillPrimRange(args[0].Ref, int(args[1].Int()), int(args[2].Int()), int64(math.Float64bits(args[3].Double())))
	})

	// 4. java.nio.CharBuffer
	v.RegisterHostClass("Ljava/nio/CharBuffer;", "Ljava/nio/Buffer;",
		"Ljava/lang/Comparable;", "Ljava/lang/Appendable;", "Ljava/lang/CharSequence;", "Ljava/lang/Readable;")
	getCB := func(o *vm.Object) *charBufState {
		if o == nil {
			return &charBufState{mark: -1}
		}
		if cb, ok := o.Data.(*charBufState); ok && cb != nil {
			return cb
		}
		cb := &charBufState{mark: -1}
		o.Data = cb
		return cb
	}
	charSeqUTF16 := func(cs *vm.Object) []uint16 {
		return nioCharUnits(v, cs)
	}

	v.RegisterNative("Ljava/nio/CharBuffer;", "allocate", "(I)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "capacity < 0")
		}
		arr := v.NewArray("[C", n)
		cb := &charBufState{arrObj: arr, pos: 0, lim: n, cap: n, mark: -1}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", cb)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "wrap", "([C)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		n := len(arr.Ints())
		cb := &charBufState{arrObj: arr, pos: 0, lim: n, cap: n, mark: -1}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", cb)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "wrap", "([CII)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "array is null")
		}
		off, length := int(args[1].Int()), int(args[2].Int())
		n := len(arr.Ints())
		if off < 0 || length < 0 || off+length > n {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "wrap range out of bounds")
		}
		cb := &charBufState{arrObj: arr, pos: off, lim: off + length, cap: n, mark: -1}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", cb)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "wrap", "(Ljava/lang/CharSequence;)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "csq is null")
		}
		u := charSeqUTF16(args[0].Ref)
		cb := &charBufState{chars: u, pos: 0, lim: len(u), cap: len(u), mark: -1, readOnly: true}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", cb)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "wrap", "(Ljava/lang/CharSequence;II)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "csq is null")
		}
		u := charSeqUTF16(args[0].Ref)
		start, end := int(args[1].Int()), int(args[2].Int())
		if start < 0 || end < start || end > len(u) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "wrap range out of bounds")
		}
		cb := &charBufState{chars: u, pos: start, lim: end, cap: len(u), mark: -1, readOnly: true}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", cb)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "position", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getCB(self).pos)), nil
	})
	setCBPos := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		p := int(args[0].Int())
		if p < 0 || p > cb.lim {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid position")
		}
		cb.pos = p
		if cb.mark > p {
			cb.mark = -1
		}
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Ljava/nio/CharBuffer;", "position", "(I)Ljava/nio/Buffer;", setCBPos)
	v.RegisterNative("Ljava/nio/CharBuffer;", "position", "(I)Ljava/nio/CharBuffer;", setCBPos)
	v.RegisterNative("Ljava/nio/CharBuffer;", "limit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getCB(self).lim)), nil
	})
	setCBLim := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		l := int(args[0].Int())
		if l < 0 || l > cb.cap {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid limit")
		}
		cb.lim = l
		if cb.pos > l {
			cb.pos = l
		}
		if cb.mark > l {
			cb.mark = -1
		}
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Ljava/nio/CharBuffer;", "limit", "(I)Ljava/nio/Buffer;", setCBLim)
	v.RegisterNative("Ljava/nio/CharBuffer;", "limit", "(I)Ljava/nio/CharBuffer;", setCBLim)
	v.RegisterNative("Ljava/nio/CharBuffer;", "capacity", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getCB(self).cap)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "remaining", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		rem := cb.lim - cb.pos
		if rem < 0 {
			rem = 0
		}
		return vm.IntVal(int32(rem)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "hasRemaining", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		return vm.BoolVal(cb.pos < cb.lim), nil
	})
	cbFlip := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		cb.lim = cb.pos
		cb.pos = 0
		cb.mark = -1
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Ljava/nio/CharBuffer;", "flip", "()Ljava/nio/Buffer;", cbFlip)
	v.RegisterNative("Ljava/nio/CharBuffer;", "flip", "()Ljava/nio/CharBuffer;", cbFlip)
	cbClear := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		cb.pos = 0
		cb.lim = cb.cap
		cb.mark = -1
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Ljava/nio/CharBuffer;", "clear", "()Ljava/nio/Buffer;", cbClear)
	v.RegisterNative("Ljava/nio/CharBuffer;", "clear", "()Ljava/nio/CharBuffer;", cbClear)
	cbRewind := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		cb.pos = 0
		cb.mark = -1
		return vm.RefVal(self), nil
	}
	v.RegisterNative("Ljava/nio/CharBuffer;", "rewind", "()Ljava/nio/Buffer;", cbRewind)
	v.RegisterNative("Ljava/nio/CharBuffer;", "rewind", "()Ljava/nio/CharBuffer;", cbRewind)
	v.RegisterNative("Ljava/nio/CharBuffer;", "compact", "()Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		rem := cb.lim - cb.pos
		for i := 0; i < rem; i++ {
			cb.setAt(i, cb.getAt(cb.pos+i))
		}
		cb.pos = rem
		cb.lim = cb.cap
		cb.mark = -1
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "duplicate", "()Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		cp := *cb
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", &cp)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "slice", "()Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		rem := cb.lim - cb.pos
		if rem < 0 {
			rem = 0
		}
		sl := &charBufState{
			chars:    cb.chars,
			arrObj:   cb.arrObj,
			offset:   cb.offset + cb.pos,
			pos:      0,
			lim:      rem,
			cap:      rem,
			mark:     -1,
			readOnly: cb.readOnly,
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", sl)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "get", "()C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.pos >= cb.lim {
			return vm.IntVal(0), v.NewThrowable("Ljava/nio/BufferUnderflowException;", "")
		}
		ch := cb.getAt(cb.pos)
		cb.pos++
		return vm.IntVal(int32(ch)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "get", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= cb.lim {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "")
		}
		return vm.IntVal(int32(cb.getAt(idx))), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "get", "([C)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dst := args[0].Ref
		if dst == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		cb := getCB(self)
		ints := dst.Ints()
		if len(ints) > cb.lim-cb.pos {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/BufferUnderflowException;", "")
		}
		for i := range ints {
			ints[i] = int64(cb.getAt(cb.pos))
			cb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "get", "([CII)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		dst := args[0].Ref
		if dst == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		off, length := int(args[1].Int()), int(args[2].Int())
		ints := dst.Ints()
		if off < 0 || length < 0 || off+length > len(ints) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "")
		}
		cb := getCB(self)
		if length > cb.lim-cb.pos {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/BufferUnderflowException;", "")
		}
		for i := 0; i < length; i++ {
			ints[off+i] = int64(cb.getAt(cb.pos))
			cb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "put", "(C)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		if cb.pos >= cb.lim {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/BufferOverflowException;", "")
		}
		cb.setAt(cb.pos, uint16(args[0].Int()))
		cb.pos++
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "put", "(IC)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		idx := int(args[0].Int())
		if idx < 0 || idx >= cb.lim {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "")
		}
		cb.setAt(idx, uint16(args[1].Int()))
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "put", "(Ljava/lang/String;)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		u := charSeqUTF16(args[0].Ref)
		if len(u) > cb.lim-cb.pos {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/BufferOverflowException;", "")
		}
		for _, ch := range u {
			cb.setAt(cb.pos, ch)
			cb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "put", "([C)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		src := args[0].Ref
		if src == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		return v.CallVirtual(self, "put", "([CII)Ljava/nio/CharBuffer;", args[0], vm.IntVal(0), vm.IntVal(int32(len(src.Ints()))))
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "put", "([CII)Ljava/nio/CharBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		src := args[0].Ref
		if src == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		off, length := int(args[1].Int()), int(args[2].Int())
		ints := src.Ints()
		if off < 0 || length < 0 || off+length > len(ints) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "")
		}
		if length > cb.lim-cb.pos {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/BufferOverflowException;", "")
		}
		for i := 0; i < length; i++ {
			cb.setAt(cb.pos, uint16(ints[off+i]))
			cb.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "hasArray", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		return vm.BoolVal(!cb.readOnly && cb.arrObj != nil), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "array", "()[C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		if cb.arrObj == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "")
		}
		return vm.RefVal(cb.arrObj), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "arrayOffset", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		if cb.readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		if cb.arrObj == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "")
		}
		return vm.IntVal(int32(cb.offset)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "isReadOnly", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getCB(self).readOnly), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "isDirect", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		return vm.IntVal(int32(cb.lim - cb.pos)), nil
	})
	v.RegisterNative("Ljava/nio/CharBuffer;", "charAt", "(I)C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= cb.lim-cb.pos {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "")
		}
		return vm.IntVal(int32(cb.getAt(cb.pos + idx))), nil
	})
	cbSubSeq := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cb := getCB(self)
		start, end := int(args[0].Int()), int(args[1].Int())
		rem := cb.lim - cb.pos
		if start < 0 || end < start || end > rem {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "")
		}
		cp := *cb
		cp.pos = cb.pos + start
		cp.lim = cb.pos + end
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/CharBuffer;", &cp)), nil
	}
	v.RegisterNative("Ljava/nio/CharBuffer;", "subSequence", "(II)Ljava/nio/CharBuffer;", cbSubSeq)
	v.RegisterNative("Ljava/nio/CharBuffer;", "subSequence", "(II)Ljava/lang/CharSequence;", cbSubSeq)
	v.RegisterNative("Ljava/nio/CharBuffer;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		u := getCB(self).remainingSlice()
		return vm.RefVal(v.NewString(string(utf16.Decode(u)))), nil
	})

	// 5. java.nio.charset
	e.registerNIOCharsets(getCB)

	// 6. java.nio.channels.Channels
	v.RegisterHostInterface("Ljava/nio/channels/Channel;", "Ljava/io/Closeable;")
	v.RegisterHostInterface("Ljava/nio/channels/ReadableByteChannel;", "Ljava/nio/channels/Channel;")
	v.RegisterHostInterface("Ljava/nio/channels/WritableByteChannel;", "Ljava/nio/channels/Channel;")
	v.RegisterHostInterface("Ljava/nio/channels/ByteChannel;", "Ljava/nio/channels/ReadableByteChannel;", "Ljava/nio/channels/WritableByteChannel;")
	v.RegisterHostClass("Ljava/nio/channels/Channels;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/channels/Channels$ReadableByteChannelImpl;", "Ljava/lang/Object;", "Ljava/nio/channels/ReadableByteChannel;")
	v.RegisterHostClass("Ljava/nio/channels/Channels$WritableByteChannelImpl;", "Ljava/lang/Object;", "Ljava/nio/channels/WritableByteChannel;")

	v.RegisterNative("Ljava/nio/channels/Channels;", "newOutputStream", "(Ljava/nio/channels/WritableByteChannel;)Ljava/io/OutputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "ch is null")
		}
		w := &writableChannelWriter{v: v, e: e, ch: args[0].Ref}
		return vm.RefVal(v.NewObjectWithData("Ljava/io/OutputStream;", w)), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels;", "newInputStream", "(Ljava/nio/channels/ReadableByteChannel;)Ljava/io/InputStream;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "ch is null")
		}
		r := &readableChannelReader{v: v, ch: args[0].Ref}
		return vm.RefVal(v.NewObjectWithData("Ljava/io/InputStream;", &ioInStream{r: r})), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels;", "newChannel", "(Ljava/io/InputStream;)Ljava/nio/channels/ReadableByteChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "in is null")
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/Channels$ReadableByteChannelImpl;", args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels;", "newChannel", "(Ljava/io/OutputStream;)Ljava/nio/channels/WritableByteChannel;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "out is null")
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/channels/Channels$WritableByteChannelImpl;", args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels$ReadableByteChannelImpl;", "isOpen", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(!self.GetField("_closed").Bool()), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels$ReadableByteChannelImpl;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_closed", vm.BoolVal(true))
		if isObj, ok := self.Data.(*vm.Object); ok && isObj != nil {
			_, _ = v.CallVirtual(isObj, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels$ReadableByteChannelImpl;", "read", "(Ljava/nio/ByteBuffer;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		isObj, _ := self.Data.(*vm.Object)
		rawOut, outPos, outLim, ok := nioByteBuffer(args[0].Ref)
		if isObj == nil || !ok {
			return vm.IntVal(-1), nil
		}
		rem := *outLim - *outPos
		if rem <= 0 {
			return vm.IntVal(0), nil
		}
		tmp := v.NewArray("[B", rem)
		nRes, exc := v.CallVirtual(isObj, "read", "([B)I", vm.RefVal(tmp))
		if exc != nil {
			return vm.IntVal(-1), exc
		}
		n := int(nRes.Int())
		if n > 0 {
			copy(rawOut[*outPos:*outPos+n], tmp.Bytes()[:n])
			*outPos += n
		}
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels$WritableByteChannelImpl;", "isOpen", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(!self.GetField("_closed").Bool()), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels$WritableByteChannelImpl;", "close", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_closed", vm.BoolVal(true))
		if osObj, ok := self.Data.(*vm.Object); ok && osObj != nil {
			_, _ = v.CallVirtual(osObj, "close", "()V")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/nio/channels/Channels$WritableByteChannelImpl;", "write", "(Ljava/nio/ByteBuffer;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		osObj, _ := self.Data.(*vm.Object)
		rawIn, inPos, inLim, ok := nioByteBuffer(args[0].Ref)
		if osObj == nil || !ok {
			return vm.IntVal(0), nil
		}
		rem := *inLim - *inPos
		if rem <= 0 {
			return vm.IntVal(0), nil
		}
		arr := v.NewByteArray(rawIn[*inPos:*inLim])
		_, exc := v.CallVirtual(osObj, "write", "([BII)V", vm.RefVal(arr), vm.IntVal(0), vm.IntVal(int32(rem)))
		if exc != nil {
			return vm.IntVal(0), exc
		}
		*inPos = *inLim
		return vm.IntVal(int32(rem)), nil
	})

	// 7. ConnectivityManager.registerDefaultNetworkCallback / registerNetworkCallback / unregisterNetworkCallback
	fireNetCallback := func(cb *vm.Object) {
		if cb == nil {
			return
		}
		netObj := v.NewObject("Landroid/net/Network;")
		capsObj := v.NewObject("Landroid/net/NetworkCapabilities;")
		v.PostMain(0, func() {
			_, _ = v.CallVirtual(cb, "onAvailable", "(Landroid/net/Network;)V", vm.RefVal(netObj))
			_, _ = v.CallVirtual(cb, "onCapabilitiesChanged", "(Landroid/net/Network;Landroid/net/NetworkCapabilities;)V", vm.RefVal(netObj), vm.RefVal(capsObj))
		})
	}
	v.RegisterNative("Landroid/net/ConnectivityManager;", "registerDefaultNetworkCallback", "(Landroid/net/ConnectivityManager$NetworkCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			fireNetCallback(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "registerDefaultNetworkCallback", "(Landroid/net/ConnectivityManager$NetworkCallback;Landroid/os/Handler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			fireNetCallback(args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "registerNetworkCallback", "(Landroid/net/NetworkRequest;Landroid/net/ConnectivityManager$NetworkCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 1 {
			fireNetCallback(args[1].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "registerNetworkCallback", "(Landroid/net/NetworkRequest;Landroid/net/ConnectivityManager$NetworkCallback;Landroid/os/Handler;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 1 {
			fireNetCallback(args[1].Ref)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/net/ConnectivityManager;", "unregisterNetworkCallback", "(Landroid/net/ConnectivityManager$NetworkCallback;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// 8. android.graphics.Insets & WindowInsets$Type & WindowInsets.getInsets
	v.RegisterHostClass("Landroid/graphics/Insets;", "Ljava/lang/Object;")
	makeInsets := func(l, t, r, b int32) *vm.Object {
		o := v.NewObject("Landroid/graphics/Insets;")
		o.SetField("left", vm.IntVal(l))
		o.SetField("top", vm.IntVal(t))
		o.SetField("right", vm.IntVal(r))
		o.SetField("bottom", vm.IntVal(b))
		return o
	}
	v.RegisterStaticField("Landroid/graphics/Insets;", "NONE", "Landroid/graphics/Insets;", vm.RefVal(makeInsets(0, 0, 0, 0)))
	v.RegisterNative("Landroid/graphics/Insets;", "of", "(IIII)Landroid/graphics/Insets;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeInsets(args[0].Int(), args[1].Int(), args[2].Int(), args[3].Int())), nil
	})
	v.RegisterNative("Landroid/graphics/Insets;", "of", "(Landroid/graphics/Rect;)Landroid/graphics/Insets;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.RefVal(makeInsets(0, 0, 0, 0)), nil
		}
		rc := args[0].Ref
		return vm.RefVal(makeInsets(rc.GetField("left").Int(), rc.GetField("top").Int(), rc.GetField("right").Int(), rc.GetField("bottom").Int())), nil
	})

	v.RegisterHostClass("Landroid/view/WindowInsets$Type;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "statusBars", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "navigationBars", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(2), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "captionBar", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(4), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "ime", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(8), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "systemGestures", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(16), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "mandatorySystemGestures", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(32), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "tappableElement", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(64), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "displayCutout", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(128), nil })
	v.RegisterNative("Landroid/view/WindowInsets$Type;", "systemBars", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1 | 2 | 4), nil })

	getInsetsForMask := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(makeInsets(0, 0, 0, 0)), nil
	}
	v.RegisterNative("Landroid/view/WindowInsets;", "getInsets", "(I)Landroid/graphics/Insets;", getInsetsForMask)
	v.RegisterNative("Landroid/view/WindowInsets;", "getInsetsIgnoringVisibility", "(I)Landroid/graphics/Insets;", getInsetsForMask)
	v.RegisterNative("Landroid/view/WindowInsets;", "isVisible", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mask := args[0].Int()
		if mask == 8 { // IME hidden by default
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(true), nil
	})

	// 9. ApplicationInfo.primaryCpuAbi reflection field + System.mapLibraryName + ZipEntry.getMethod
	appInfoCls := v.ResolveClass("Landroid/content/pm/ApplicationInfo;")
	if appInfoCls != nil {
		if appInfoCls.FieldDefs == nil {
			appInfoCls.FieldDefs = make(map[string]*vm.Field)
		}
		if _, exists := appInfoCls.FieldDefs["primaryCpuAbi"]; !exists {
			fld := &vm.Field{Class: appInfoCls, Name: "primaryCpuAbi", Type: "Ljava/lang/String;", AccessFlags: dex.AccPublic}
			appInfoCls.FieldDefs["primaryCpuAbi"] = fld
			appInfoCls.FieldOrder = append(appInfoCls.FieldOrder, fld)
		}
	}
	v.RegisterNative("Ljava/lang/System;", "mapLibraryName", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "libname is null")
		}
		return vm.RefVal(v.NewString("lib" + v.GoString(args[0].Ref) + ".so")), nil
	})
	v.RegisterStaticField("Ljava/util/zip/ZipEntry;", "STORED", "I", vm.IntVal(0))
	v.RegisterStaticField("Ljava/util/zip/ZipEntry;", "DEFLATED", "I", vm.IntVal(8))
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "getMethod", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*zip.File); ok && f != nil {
			return vm.IntVal(int32(f.Method)), nil
		}
		if self.GetField("_methodSet").Bool() {
			return self.GetField("_method"), nil
		}
		return vm.IntVal(8), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "setMethod", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_methodSet", vm.BoolVal(true))
		self.SetField("_method", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "getCompressedSize", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*zip.File); ok && f != nil {
			return vm.LongVal(int64(f.CompressedSize64)), nil
		}
		return vm.LongVal(-1), nil
	})
	v.RegisterNative("Ljava/util/zip/ZipEntry;", "getCrc", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if f, ok := self.Data.(*zip.File); ok && f != nil {
			return vm.LongVal(int64(f.CRC32)), nil
		}
		return vm.LongVal(0), nil
	})

	// 10. java.util.StringTokenizer (required by BouncyCastle permission masks, legacy parsers, etc.)
	type strTokState struct {
		runes  []rune
		delims string
		retDel bool
		pos    int
	}
	isDelim := func(delims string, r rune) bool {
		return strings.ContainsRune(delims, r)
	}
	skipDelims := func(st *strTokState, start int) int {
		p := start
		if !st.retDel {
			for p < len(st.runes) && isDelim(st.delims, st.runes[p]) {
				p++
			}
		}
		return p
	}
	scanToken := func(st *strTokState, start int) int {
		p := start
		for p < len(st.runes) && !isDelim(st.delims, st.runes[p]) {
			p++
		}
		if st.retDel && start == p && p < len(st.runes) && isDelim(st.delims, st.runes[p]) {
			p++
		}
		return p
	}
	v.RegisterHostClass("Ljava/util/StringTokenizer;", "Ljava/lang/Object;", "Ljava/util/Enumeration;")
	v.RegisterNative("Ljava/util/StringTokenizer;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		self.Data = &strTokState{runes: []rune(v.GoString(args[0].Ref)), delims: " \t\n\r\f"}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/StringTokenizer;", "<init>", "(Ljava/lang/String;Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		d := " \t\n\r\f"
		if args[1].Ref != nil {
			d = v.GoString(args[1].Ref)
		}
		self.Data = &strTokState{runes: []rune(v.GoString(args[0].Ref)), delims: d}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/StringTokenizer;", "<init>", "(Ljava/lang/String;Ljava/lang/String;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "")
		}
		d := " \t\n\r\f"
		if args[1].Ref != nil {
			d = v.GoString(args[1].Ref)
		}
		self.Data = &strTokState{runes: []rune(v.GoString(args[0].Ref)), delims: d, retDel: args[2].Bool()}
		return vm.NullVal(), nil
	})
	stHasMore := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*strTokState)
		if st == nil {
			return vm.BoolVal(false), nil
		}
		st.pos = skipDelims(st, st.pos)
		return vm.BoolVal(st.pos < len(st.runes)), nil
	}
	v.RegisterNative("Ljava/util/StringTokenizer;", "hasMoreTokens", "()Z", stHasMore)
	v.RegisterNative("Ljava/util/StringTokenizer;", "hasMoreElements", "()Z", stHasMore)
	stNext := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*strTokState)
		if st == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "")
		}
		st.pos = skipDelims(st, st.pos)
		if st.pos >= len(st.runes) {
			return vm.NullVal(), v.NewThrowable("Ljava/util/NoSuchElementException;", "")
		}
		start := st.pos
		st.pos = scanToken(st, start)
		return vm.RefVal(v.NewString(string(st.runes[start:st.pos]))), nil
	}
	v.RegisterNative("Ljava/util/StringTokenizer;", "nextToken", "()Ljava/lang/String;", stNext)
	v.RegisterNative("Ljava/util/StringTokenizer;", "nextElement", "()Ljava/lang/Object;", stNext)
	v.RegisterNative("Ljava/util/StringTokenizer;", "nextToken", "(Ljava/lang/String;)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if st, ok := self.Data.(*strTokState); ok && st != nil && args[0].Ref != nil {
			st.delims = v.GoString(args[0].Ref)
		}
		return stNext(v, self, nil)
	})
	v.RegisterNative("Ljava/util/StringTokenizer;", "countTokens", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st, _ := self.Data.(*strTokState)
		if st == nil {
			return vm.IntVal(0), nil
		}
		cnt := int32(0)
		p := st.pos
		for p < len(st.runes) {
			p = skipDelims(st, p)
			if p >= len(st.runes) {
				break
			}
			p = scanToken(st, p)
			cnt++
		}
		return vm.IntVal(cnt), nil
	})

	// 11. Intent.getPackage / setPackage & Activity.onPostResume
	v.RegisterNative("Landroid/content/Intent;", "setPackage", "(Ljava/lang/String;)Landroid/content/Intent;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			self.SetField("_pkg", args[0])
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Landroid/content/Intent;", "getPackage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if p := self.GetField("_pkg").Ref; p != nil {
			return vm.RefVal(p), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/app/Activity;", "onPostResume", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})

	// 12. Hashtable & Dictionary completeness (Properties -> Hashtable -> Dictionary)
	v.RegisterNative("Ljava/util/Hashtable;", "containsKey", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		res, exc := v.CallVirtual(self, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", args[0])
		return vm.BoolVal(exc == nil && res.Ref != nil), exc
	})
	v.RegisterNative("Ljava/util/Dictionary;", "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*javaMap); ok && m != nil {
			return vm.RefVal(m.put(v, args[0].Ref, args[1].Ref)), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/Dictionary;", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if m, ok := self.Data.(*javaMap); ok && m != nil {
			val, _ := m.get(v, args[0].Ref)
			return vm.RefVal(val), nil
		}
		return vm.NullVal(), nil
	})

	// 13. android.util.ArrayMap (implements java.util.Map + keyAt/valueAt/indexOfKey)
	type arrayMapEntry struct {
		k *vm.Object
		v *vm.Object
	}
	type arrayMapState struct {
		entries []arrayMapEntry
	}
	ensureArrayMap := func(self *vm.Object) *arrayMapState {
		if self == nil {
			return &arrayMapState{}
		}
		if st, ok := self.Data.(*arrayMapState); ok && st != nil {
			return st
		}
		st := &arrayMapState{}
		self.Data = st
		return st
	}
	amEq := func(a, b *vm.Object) bool {
		if a == b {
			return true
		}
		if a == nil || b == nil {
			return false
		}
		if a.Class != nil && b.Class != nil && a.Class.Descriptor == "Ljava/lang/String;" && b.Class.Descriptor == "Ljava/lang/String;" {
			return v.GoString(a) == v.GoString(b)
		}
		res, exc := v.CallVirtual(a, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b))
		return exc == nil && res.Bool()
	}
	v.RegisterHostClass("Landroid/util/ArrayMap;", "Ljava/lang/Object;", "Ljava/util/Map;")
	v.RegisterNative("Landroid/util/ArrayMap;", "<init>", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ensureArrayMap(self)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "size", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(ensureArrayMap(self).entries))), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "isEmpty", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(len(ensureArrayMap(self).entries) == 0), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "clear", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		st.entries = st.entries[:0]
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "indexOfKey", "(Ljava/lang/Object;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		k := args[0].Ref
		for i, ent := range st.entries {
			if amEq(ent.k, k) {
				return vm.IntVal(int32(i)), nil
			}
		}
		return vm.IntVal(-1), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "containsKey", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		k := args[0].Ref
		for _, ent := range st.entries {
			if amEq(ent.k, k) {
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "containsValue", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		val := args[0].Ref
		for _, ent := range st.entries {
			if amEq(ent.v, val) {
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "get", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		k := args[0].Ref
		for _, ent := range st.entries {
			if amEq(ent.k, k) {
				return vm.RefVal(ent.v), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		k, val := args[0].Ref, args[1].Ref
		for i, ent := range st.entries {
			if amEq(ent.k, k) {
				prev := ent.v
				st.entries[i].v = val
				return vm.RefVal(prev), nil
			}
		}
		st.entries = append(st.entries, arrayMapEntry{k: k, v: val})
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "remove", "(Ljava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		k := args[0].Ref
		for i, ent := range st.entries {
			if amEq(ent.k, k) {
				prev := ent.v
				st.entries = append(st.entries[:i], st.entries[i+1:]...)
				return vm.RefVal(prev), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "removeAt", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		idx := int(args[0].Int())
		if idx < 0 || idx >= len(st.entries) {
			return vm.NullVal(), nil
		}
		prev := st.entries[idx].v
		st.entries = append(st.entries[:idx], st.entries[idx+1:]...)
		return vm.RefVal(prev), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "keyAt", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(st.entries) {
			return vm.RefVal(st.entries[idx].k), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "valueAt", "(I)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(st.entries) {
			return vm.RefVal(st.entries[idx].v), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "setValueAt", "(ILjava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		idx := int(args[0].Int())
		if idx >= 0 && idx < len(st.entries) {
			prev := st.entries[idx].v
			st.entries[idx].v = args[1].Ref
			return vm.RefVal(prev), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "keySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		items := make([]*vm.Object, 0, len(st.entries))
		for _, ent := range st.entries {
			items = append(items, ent.k)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: items})), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "values", "()Ljava/util/Collection;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		items := make([]*vm.Object, 0, len(st.entries))
		for _, ent := range st.entries {
			items = append(items, ent.v)
		}
		return vm.RefVal(e.NewJavaList(items)), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		other := args[0].Ref
		if other == self {
			return vm.BoolVal(true), nil
		}
		if other == nil || (other.Class == nil || !v.IsAssignableFrom(other.Class, v.ResolveClass("Ljava/util/Map;"))) {
			return vm.BoolVal(false), nil
		}
		seen, tooDeep, leave := enterActiveEq(self, other)
		if seen {
			return vm.BoolVal(true), nil
		}
		if tooDeep {
			return vm.BoolVal(false), nil
		}
		defer leave()
		st := ensureArrayMap(self)
		cp := append([]arrayMapEntry(nil), st.entries...)
		szVal, ex := v.CallVirtual(other, "size", "()I")
		if ex != nil || int(szVal.Int()) != len(cp) {
			return vm.BoolVal(false), nil
		}
		for _, ent := range cp {
			ov, ex1 := v.CallVirtual(other, "get", "(Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(ent.k))
			if ex1 != nil {
				return vm.BoolVal(false), nil
			}
			if ent.v == nil {
				if ov.Ref != nil {
					return vm.BoolVal(false), nil
				}
				ck, ex2 := v.CallVirtual(other, "containsKey", "(Ljava/lang/Object;)Z", vm.RefVal(ent.k))
				if ex2 != nil || !ck.Bool() {
					return vm.BoolVal(false), nil
				}
			} else if !amEq(ent.v, ov.Ref) {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		seen, leave := enterActiveHash(self)
		if seen {
			return vm.IntVal(0), nil
		}
		defer leave()
		st := ensureArrayMap(self)
		cp := append([]arrayMapEntry(nil), st.entries...)
		var h int32
		for _, ent := range cp {
			var kh, vh int32
			if ent.k != nil && ent.k != self {
				if r, ex := v.CallVirtual(ent.k, "hashCode", "()I"); ex == nil {
					kh = r.Int()
				}
			}
			if ent.v != nil && ent.v != self {
				if r, ex := v.CallVirtual(ent.v, "hashCode", "()I"); ex == nil {
					vh = r.Int()
				}
			}
			h += kh ^ vh
		}
		return vm.IntVal(h), nil
	})
	v.RegisterNative("Landroid/util/ArrayMap;", "entrySet", "()Ljava/util/Set;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		st := ensureArrayMap(self)
		items := make([]*vm.Object, 0, len(st.entries))
		for _, ent := range st.entries {
			me := v.NewObject("Ljava/util/AbstractMap$SimpleEntry;")
			me.SetField("key", vm.RefVal(ent.k))
			me.SetField("value", vm.RefVal(ent.v))
			items = append(items, me)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashSet;", &javaList{items: items})), nil
	})

	// 14. TelecomManager, JobScheduler, AccountManager, NetworkInfo.isRoaming
	v.RegisterHostClass("Landroid/telecom/TelecomManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/telecom/TelecomManager;", "isInCall", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/telecom/TelecomManager;", "isInManagedCall", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })
	v.RegisterNative("Landroid/telecom/TelecomManager;", "getDefaultDialerPackage", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString("com.google.android.dialer")), nil
	})
	v.RegisterHostClass("Landroid/app/job/JobScheduler;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/app/job/JobScheduler;", "schedule", "(Landroid/app/job/JobInfo;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(1), nil })
	v.RegisterNative("Landroid/app/job/JobScheduler;", "cancel", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/job/JobScheduler;", "cancelAll", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	v.RegisterNative("Landroid/app/job/JobScheduler;", "getAllPendingJobs", "()Ljava/util/List;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.NewJavaList(nil)), nil
	})
	v.RegisterHostClass("Landroid/accounts/AccountManager;", "Ljava/lang/Object;")
	v.RegisterNative("Landroid/accounts/AccountManager;", "get", "(Landroid/content/Context;)Landroid/accounts/AccountManager;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject("Landroid/accounts/AccountManager;")), nil
	})
	v.RegisterNative("Landroid/accounts/AccountManager;", "getAccounts", "()[Landroid/accounts/Account;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Landroid/accounts/Account;", 0)), nil
	})
	v.RegisterNative("Landroid/accounts/AccountManager;", "getAccountsByType", "(Ljava/lang/String;)[Landroid/accounts/Account;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewArray("[Landroid/accounts/Account;", 0)), nil
	})
	v.RegisterNative("Landroid/net/NetworkInfo;", "isRoaming", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.BoolVal(false), nil })

	// 15. Configuration.equals/diff & Thread.getAllStackTraces
	configRefEq := func(a, b *vm.Object) bool {
		if a == b {
			return true
		}
		if a == nil || b == nil {
			return false
		}
		res, exc := v.CallVirtual(a, "equals", "(Ljava/lang/Object;)Z", vm.RefVal(b))
		return exc == nil && res.Bool()
	}
	configDiff := func(a, delta *vm.Object) int32 {
		const (
			configLocale             = 0x0004
			configOrientation        = 0x0080
			configScreenLayout       = 0x0100
			configUIMode             = 0x0200
			configScreenSize         = 0x0400
			configSmallestScreenSize = 0x0800
			configDensity            = 0x1000
			configLayoutDirection    = 0x2000
			configFontScale          = 0x40000000
		)
		if a == delta || a == nil || delta == nil {
			return 0
		}
		var mask int32
		if df := delta.GetField("fontScale").Float(); df > 0 && math.Float32bits(a.GetField("fontScale").Float()) != math.Float32bits(df) {
			mask |= configFontScale
		}
		if do := delta.GetField("orientation").Int(); do != 0 && a.GetField("orientation").Int() != do {
			mask |= configOrientation
		}
		slA, slD := a.GetField("screenLayout").Int(), delta.GetField("screenLayout").Int()
		for _, sub := range [...]int32{0x0f, 0x30, 0x300, 0x0c} {
			if (slD&sub) != 0 && (slA&sub) != (slD&sub) {
				mask |= configScreenLayout
			}
		}
		ldA, ldD := a.GetField("layoutDirection").Int(), delta.GetField("layoutDirection").Int()
		if ((slD&0xc0) != 0 && (slA&0xc0) != (slD&0xc0)) || (ldD != 0 && ldA != ldD) {
			mask |= configLayoutDirection
		}
		uiA, uiD := a.GetField("uiMode").Int(), delta.GetField("uiMode").Int()
		if ((uiD&0x0f) != 0 && (uiA&0x0f) != (uiD&0x0f)) || ((uiD&0x30) != 0 && (uiA&0x30) != (uiD&0x30)) {
			mask |= configUIMode
		}
		wD, hD := delta.GetField("screenWidthDp").Int(), delta.GetField("screenHeightDp").Int()
		if (wD != 0 && a.GetField("screenWidthDp").Int() != wD) || (hD != 0 && a.GetField("screenHeightDp").Int() != hD) {
			mask |= configScreenSize
		}
		if swD := delta.GetField("smallestScreenWidthDp").Int(); swD != 0 && a.GetField("smallestScreenWidthDp").Int() != swD {
			mask |= configSmallestScreenSize
		}
		if dpiD := delta.GetField("densityDpi").Int(); dpiD != 0 && a.GetField("densityDpi").Int() != dpiD {
			mask |= configDensity
		}
		dLoc := delta.GetField("locale").Ref
		dList := delta.GetField("_locales").Ref
		aList := a.GetField("_locales").Ref
		if aList == nil && dList != nil {
			if al, ex := v.CallVirtual(a, "getLocales", "()Landroid/os/LocaleList;"); ex == nil {
				aList = al.Ref
			}
		}
		if (dLoc != nil && !configRefEq(a.GetField("locale").Ref, dLoc)) ||
			(dList != nil && len(localeListOf(dList).locales) > 0 && !configRefEq(aList, dList)) {
			mask |= configLocale
		}
		return mask
	}
	configEquals := func(self, other *vm.Object) bool {
		if self == other {
			return true
		}
		if self == nil || other == nil {
			return false
		}
		if !v.IsAssignableFrom(other.Class, v.ResolveClass("Landroid/content/res/Configuration;")) {
			return false
		}
		if math.Float32bits(self.GetField("fontScale").Float()) != math.Float32bits(other.GetField("fontScale").Float()) {
			return false
		}
		for _, intField := range [...]string{
			"orientation", "screenLayout", "layoutDirection", "uiMode",
			"screenWidthDp", "screenHeightDp", "smallestScreenWidthDp", "densityDpi",
		} {
			if self.GetField(intField).Int() != other.GetField(intField).Int() {
				return false
			}
		}
		return configRefEq(self.GetField("locale").Ref, other.GetField("locale").Ref) &&
			configRefEq(self.GetField("_locales").Ref, other.GetField("_locales").Ref)
	}
	v.RegisterNative("Landroid/content/res/Configuration;", "equals", "(Landroid/content/res/Configuration;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(configEquals(self, args[0].Ref)), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(configEquals(self, args[0].Ref)), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "updateFrom", "(Landroid/content/res/Configuration;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil || len(args) == 0 || args[0].Ref == nil {
			return vm.IntVal(0), nil
		}
		delta := args[0].Ref
		chg := configDiff(self, delta)
		if df := delta.GetField("fontScale").Float(); df > 0 {
			self.SetField("fontScale", vm.FloatVal(df))
		}
		if do := delta.GetField("orientation").Int(); do != 0 {
			self.SetField("orientation", vm.IntVal(do))
		}
		if slD := delta.GetField("screenLayout").Int(); slD != 0 {
			sl := self.GetField("screenLayout").Int()
			for _, sub := range [...]int32{0x0f, 0x30, 0x300, 0x0c, 0xc0} {
				if (slD & sub) != 0 {
					sl = (sl & ^sub) | (slD & sub)
				}
			}
			self.SetField("screenLayout", vm.IntVal(sl))
		}
		if ldD := delta.GetField("layoutDirection").Int(); ldD != 0 {
			self.SetField("layoutDirection", vm.IntVal(ldD))
		}
		if uiD := delta.GetField("uiMode").Int(); uiD != 0 {
			ui := self.GetField("uiMode").Int()
			if (uiD & 0x0f) != 0 {
				ui = (ui & ^int32(0x0f)) | (uiD & 0x0f)
			}
			if (uiD & 0x30) != 0 {
				ui = (ui & ^int32(0x30)) | (uiD & 0x30)
			}
			self.SetField("uiMode", vm.IntVal(ui))
		}
		if wD := delta.GetField("screenWidthDp").Int(); wD != 0 {
			self.SetField("screenWidthDp", vm.IntVal(wD))
		}
		if hD := delta.GetField("screenHeightDp").Int(); hD != 0 {
			self.SetField("screenHeightDp", vm.IntVal(hD))
		}
		if swD := delta.GetField("smallestScreenWidthDp").Int(); swD != 0 {
			self.SetField("smallestScreenWidthDp", vm.IntVal(swD))
		}
		if dpiD := delta.GetField("densityDpi").Int(); dpiD != 0 {
			self.SetField("densityDpi", vm.IntVal(dpiD))
		}
		if dLoc := delta.GetField("locale").Ref; dLoc != nil {
			self.SetField("locale", vm.RefVal(dLoc))
		}
		if dList := delta.GetField("_locales").Ref; dList != nil && len(localeListOf(dList).locales) > 0 {
			self.SetField("_locales", vm.RefVal(dList))
			self.SetField("locale", vm.RefVal(localeListOf(dList).locales[0]))
		}
		return vm.IntVal(chg), nil
	})
	v.RegisterNative("Landroid/content/res/Configuration;", "diff", "(Landroid/content/res/Configuration;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/lang/NullPointerException;", "delta must not be null")
		}
		return vm.IntVal(configDiff(self, args[0].Ref)), nil
	})
	v.RegisterNative("Ljava/lang/Thread;", "getAllStackTraces", "()Ljava/util/Map;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		m := &javaMap{}
		curRes, _ := v.CallStatic("Ljava/lang/Thread;", "currentThread", "()Ljava/lang/Thread;")
		cur := curRes.Ref
		if cur != nil {
			m.put(v, cur, v.NewArray("[Ljava/lang/StackTraceElement;", 0))
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/util/HashMap;", m)), nil
	})

	// AtomicLongArray
	v.RegisterHostClass("Ljava/util/concurrent/atomic/AtomicLongArray;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongArray;", "<init>", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := 0
		if len(args) > 0 && args[0].Int() > 0 {
			n = int(args[0].Int())
		}
		self.Data = make([]int64, n)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongArray;", "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr, ok := self.Data.([]int64); ok {
			return vm.IntVal(int32(len(arr))), nil
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongArray;", "get", "(I)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr, ok := self.Data.([]int64); ok && len(args) > 0 {
			i := int(args[0].Int())
			if i >= 0 && i < len(arr) {
				return vm.LongVal(arr[i]), nil
			}
		}
		return vm.LongVal(0), nil
	})
	for _, m := range []string{"set", "lazySet"} {
		v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongArray;", m, "(IJ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if arr, ok := self.Data.([]int64); ok && len(args) >= 2 {
				i := int(args[0].Int())
				if i >= 0 && i < len(arr) {
					arr[i] = args[1].Long()
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/util/concurrent/atomic/AtomicLongArray;", "compareAndSet", "(IJJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr, ok := self.Data.([]int64); ok && len(args) >= 3 {
			i := int(args[0].Int())
			if i >= 0 && i < len(arr) && arr[i] == args[1].Long() {
				arr[i] = args[2].Long()
				return vm.BoolVal(true), nil
			}
		}
		return vm.BoolVal(false), nil
	})
}

const (
	nioEncoderClass = "Ljava/nio/charset/CharsetEncoder;"
	nioDecoderClass = "Ljava/nio/charset/CharsetDecoder;"
	nioResultClass  = "Ljava/nio/charset/CoderResult;"
	nioActionClass  = "Ljava/nio/charset/CodingErrorAction;"
	nioCharClass    = "Ljava/nio/CharBuffer;"
	nioByteClass    = "Ljava/nio/ByteBuffer;"
)

func nioCodingException(v *vm.VM, result nioCoderResult) *vm.Object {
	switch result.kind {
	case nioUnderflow:
		return v.NewThrowable("Ljava/nio/BufferUnderflowException;", "")
	case nioOverflow:
		return v.NewThrowable("Ljava/nio/BufferOverflowException;", "")
	case nioMalformed, nioUnmappable:
		class := "Ljava/nio/charset/MalformedInputException;"
		if result.kind == nioUnmappable {
			class = "Ljava/nio/charset/UnmappableCharacterException;"
		}
		exc := v.NewThrowable(class, "Input length = "+strconv.Itoa(result.length))
		exc.SetField("inputLength", vm.IntVal(int32(result.length)))
		return exc
	default:
		return nil
	}
}

func nioByteBuffer(obj *vm.Object) (raw []byte, pos, lim *int, ok bool) {
	if obj == nil {
		return nil, nil, nil, false
	}
	switch b := obj.Data.(type) {
	case *nioTypedBuf:
		raw, pos, lim = b.raw, &b.pos, &b.lim
	case *byteBuf:
		if b.arr == nil {
			return nil, nil, nil, false
		}
		raw, pos, lim = b.arr.Bytes(), &b.pos, &b.lim
	default:
		return nil, nil, nil, false
	}
	return raw, pos, lim, *pos >= 0 && *pos <= *lim && *lim <= len(raw)
}

func makeNIOCharBuffer(v *vm.VM, u []uint16) vm.Val {
	cb := &charBufState{chars: u, lim: len(u), cap: len(u), mark: -1}
	return vm.RefVal(v.NewObjectWithData(nioCharClass, cb))
}

func wrapNIOEncoded(v *vm.VM, b []byte) (vm.Val, *vm.Object) {
	return v.CallStatic(nioByteClass, "wrap", "([B)Ljava/nio/ByteBuffer;", vm.RefVal(v.NewByteArray(b)))
}

func encodeNIOBuffer(v *vm.VM, c *nioCharsetCoder, cb *charBufState) (vm.Val, *vm.Object) {
	c.reset()
	c.begin(true)
	data := make([]byte, 0, max(0, cb.lim-cb.pos))
	result := c.encode(cb, true, func(b []byte) bool {
		data = append(data, b...)
		return true
	})
	if result.kind != nioUnderflow {
		return vm.NullVal(), nioCodingException(v, result)
	}
	c.state = nioFlushed
	return wrapNIOEncoded(v, data)
}

func (e *Env) registerNIOCharsets(getCB func(*vm.Object) *charBufState) {
	v := e.VM
	for _, name := range []string{"BufferUnderflowException", "BufferOverflowException"} {
		v.RegisterHostClass("Ljava/nio/"+name+";", "Ljava/lang/RuntimeException;")
	}
	v.RegisterHostClass("Ljava/nio/ReadOnlyBufferException;", "Ljava/lang/UnsupportedOperationException;")
	const codingException = "Ljava/nio/charset/CharacterCodingException;"
	v.RegisterHostClass(codingException, "Ljava/io/IOException;")
	for _, name := range []string{"MalformedInputException", "UnmappableCharacterException"} {
		class := "Ljava/nio/charset/" + name + ";"
		v.RegisterHostClass(class, codingException)
		v.RegisterNative(class, "getInputLength", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField("inputLength"), nil
		})
	}
	v.RegisterHostClass(nioActionClass, "Ljava/lang/Object;")
	for _, name := range []string{"IGNORE", "REPLACE", "REPORT"} {
		v.RegisterStaticField(nioActionClass, name, nioActionClass, vm.RefVal(v.NewObjectWithData(nioActionClass, name)))
	}

	v.RegisterHostClass(nioResultClass, "Ljava/lang/Object;")
	underflow := vm.RefVal(v.NewObjectWithData(nioResultClass, nioCoderResult{kind: nioUnderflow}))
	overflow := vm.RefVal(v.NewObjectWithData(nioResultClass, nioCoderResult{kind: nioOverflow}))
	v.RegisterStaticField(nioResultClass, "UNDERFLOW", nioResultClass, underflow)
	v.RegisterStaticField(nioResultClass, "OVERFLOW", nioResultClass, overflow)
	makeResult := func(v *vm.VM, result nioCoderResult) vm.Val {
		switch result.kind {
		case nioUnderflow:
			return underflow
		case nioOverflow:
			return overflow
		default:
			return vm.RefVal(v.NewObjectWithData(nioResultClass, result))
		}
	}
	for i, name := range []string{"isUnderflow", "isOverflow", "isMalformed", "isUnmappable", "isError"} {
		v.RegisterNative(nioResultClass, name, "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			result, _ := self.Data.(nioCoderResult)
			return vm.BoolVal(result.kind == i || i == 4 && result.kind >= nioMalformed), nil
		})
	}
	v.RegisterNative(nioResultClass, "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		result, _ := self.Data.(nioCoderResult)
		name := [...]string{"UNDERFLOW", "OVERFLOW", "MALFORMED", "UNMAPPABLE"}[result.kind]
		if result.kind >= nioMalformed {
			name += "[" + strconv.Itoa(result.length) + "]"
		}
		return vm.RefVal(v.NewString(name)), nil
	})
	v.RegisterNative(nioResultClass, "length", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		result, _ := self.Data.(nioCoderResult)
		if result.kind < nioMalformed {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "")
		}
		return vm.IntVal(int32(result.length)), nil
	})
	v.RegisterNative(nioResultClass, "throwException", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		result, _ := self.Data.(nioCoderResult)
		return vm.NullVal(), nioCodingException(v, result)
	})
	for i, name := range []string{"malformedForLength", "unmappableForLength"} {
		v.RegisterNative(nioResultClass, name, "(I)"+nioResultClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Int() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Non-positive length")
			}
			return makeResult(v, nioCoderResult{kind: nioMalformed + i, length: int(args[0].Int())}), nil
		})
	}

	for i, class := range []string{nioEncoderClass, nioDecoderClass} {
		encoder := i == 0
		v.RegisterHostClass(class, "Ljava/lang/Object;")
		v.RegisterNative(class, "charset", "()"+javaCharsetClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(nioCoderState(v, self).charset), nil
		})
		v.RegisterNative(class, "reset", "()"+class, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			nioCoderState(v, self).reset()
			return vm.RefVal(self), nil
		})
		for _, name := range []string{"onMalformedInput", "onUnmappableCharacter"} {
			v.RegisterNative(class, name, "("+nioActionClass+")"+class, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
				if args[0].Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Null action")
				}
				action, _ := args[0].Ref.Data.(string)
				coder := nioCoderState(v, self)
				if name == "onMalformedInput" {
					coder.malformed = action
				} else {
					coder.unmappable = action
				}
				return vm.RefVal(self), nil
			})
		}
		average, maximum, output := "averageCharsPerByte", "maxCharsPerByte", nioCharClass
		if encoder {
			average, maximum, output = "averageBytesPerChar", "maxBytesPerChar", nioByteClass
		}
		v.RegisterNative(class, average, "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			value, _ := nioCoderState(v, self).coefficients(encoder)
			return vm.FloatVal(value), nil
		})
		v.RegisterNative(class, maximum, "()F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			_, value := nioCoderState(v, self).coefficients(encoder)
			return vm.FloatVal(value), nil
		})
		v.RegisterNative(class, "flush", "("+output+")"+nioResultClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			c := nioCoderState(v, self)
			if c.state != nioEnd && c.state != nioFlushed {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Coding has not ended")
			}
			c.state = nioFlushed
			return underflow, nil
		})
	}

	v.RegisterNative(nioEncoderClass, "replaceWith", "([B)"+nioEncoderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := nioCoderState(v, self)
		var data []byte
		if args[0].Ref != nil {
			data = args[0].Ref.Bytes()
		}
		_, maxBytes := c.coefficients(true)
		if len(data) > 0 && len(data) <= int(maxBytes) {
			dec := newNIOCharsetCoder(c.charset)
			pos := 0
			if result := dec.decode(data, &pos, true, func([]uint16) bool { return true }); result.kind == nioUnderflow {
				c.replacement = append([]byte(nil), data...)
				return vm.RefVal(self), nil
			}
		}
		return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Illegal replacement")
	})
	v.RegisterNative(nioDecoderClass, "replaceWith", "(Ljava/lang/String;)"+nioDecoderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		c := nioCoderState(v, self)
		replacement := nioCharUnits(v, args[0].Ref)
		if len(replacement) != 1 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Illegal replacement")
		}
		c.replacementChars = append([]uint16(nil), replacement...)
		return vm.RefVal(self), nil
	})
	v.RegisterNative(nioEncoderClass, "replacement", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewByteArray(nioCoderState(v, self).replacement)), nil
	})
	v.RegisterNative(nioDecoderClass, "replacement", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		units := nioCoderState(v, self).replacementChars
		s := v.NewString(string(utf16.Decode(units)))
		s.SetUTF16(append([]uint16(nil), units...))
		return vm.RefVal(s), nil
	})
	for _, signature := range []string{"(C)Z", "(Ljava/lang/CharSequence;)Z"} {
		v.RegisterNative(nioEncoderClass, "canEncode", signature, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			c := nioCoderState(v, self)
			if c.state != nioReset && c.state != nioFlushed {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Coding has already started")
			}
			c.reset()
			copyCoder := *c
			copyCoder.malformed, copyCoder.unmappable = "REPORT", "REPORT"
			var units []uint16
			if signature == "(C)Z" {
				units = []uint16{uint16(args[0].Int())}
			} else {
				if args[0].Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "sequence is null")
				}
				units = nioCharUnits(v, args[0].Ref)
			}
			cb := &charBufState{chars: units, lim: len(units)}
			res := copyCoder.encode(cb, true, func([]byte) bool { return true })
			return vm.BoolVal(res.kind == nioUnderflow), nil
		})
	}

	v.RegisterNative(nioEncoderClass, "encode", "("+nioCharClass+nioByteClass+"Z)"+nioResultClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "buffer is null")
		}
		raw, pos, lim, ok := nioByteBuffer(args[1].Ref)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid output buffer")
		}
		c := nioCoderState(v, self)
		if !c.begin(args[2].Bool()) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Invalid encoding state")
		}
		result := c.encode(getCB(args[0].Ref), args[2].Bool(), func(data []byte) bool {
			if len(data) > *lim-*pos {
				return false
			}
			copy(raw[*pos:*lim], data)
			*pos += len(data)
			return true
		})
		return makeResult(v, result), nil
	})
	v.RegisterNative(nioEncoderClass, "encode", "("+nioCharClass+")"+nioByteClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "buffer is null")
		}
		return encodeNIOBuffer(v, nioCoderState(v, self), getCB(args[0].Ref))
	})
	v.RegisterNative(nioDecoderClass, "decode", "("+nioByteClass+nioCharClass+"Z)"+nioResultClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "buffer is null")
		}
		raw, pos, lim, ok := nioByteBuffer(args[0].Ref)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid input buffer")
		}
		c := nioCoderState(v, self)
		if !c.begin(args[2].Bool()) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Invalid decoding state")
		}
		cb := getCB(args[1].Ref)
		readOnly := false
		result := c.decode(raw[:*lim], pos, args[2].Bool(), func(data []uint16) bool {
			if len(data) > cb.lim-cb.pos {
				return false
			}
			if cb.readOnly {
				readOnly = true
				return false
			}
			for i, ch := range data {
				cb.setAt(cb.pos+i, ch)
			}
			cb.pos += len(data)
			return true
		})
		if readOnly {
			return vm.NullVal(), v.NewThrowable("Ljava/nio/ReadOnlyBufferException;", "")
		}
		return makeResult(v, result), nil
	})
	v.RegisterNative(nioDecoderClass, "decode", "("+nioByteClass+")"+nioCharClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "buffer is null")
		}
		raw, pos, lim, ok := nioByteBuffer(args[0].Ref)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid input buffer")
		}
		c := nioCoderState(v, self)
		c.reset()
		c.begin(true)
		u := make([]uint16, 0, *lim-*pos)
		result := c.decode(raw[:*lim], pos, true, func(data []uint16) bool {
			u = append(u, data...)
			return true
		})
		if result.kind != nioUnderflow {
			return vm.NullVal(), nioCodingException(v, result)
		}
		c.state = nioFlushed
		return makeNIOCharBuffer(v, u), nil
	})

	v.RegisterNative(javaCharsetClass, "newEncoder", "()"+nioEncoderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData(nioEncoderClass, newNIOCharsetCoder(self))), nil
	})
	v.RegisterNative(javaCharsetClass, "newDecoder", "()"+nioDecoderClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData(nioDecoderClass, newNIOCharsetCoder(self))), nil
	})
	v.RegisterNative(javaCharsetClass, "isSupported", "(Ljava/lang/String;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name, err := lookupCharsetName(v, args[0].Ref)
		return vm.BoolVal(name != ""), err
	})
	v.RegisterNative(javaCharsetClass, "encode", "("+nioCharClass+")"+nioByteClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "buffer is null")
		}
		c := newNIOCharsetCoder(self)
		c.malformed, c.unmappable = "REPLACE", "REPLACE"
		return encodeNIOBuffer(v, c, getCB(args[0].Ref))
	})
	v.RegisterNative(javaCharsetClass, "encode", "(Ljava/lang/String;)"+nioByteClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "string is null")
		}
		if units := args[0].Ref.GetUTF16(); units != nil {
			c := newNIOCharsetCoder(self)
			c.malformed, c.unmappable = "REPLACE", "REPLACE"
			return encodeNIOBuffer(v, c, &charBufState{chars: units, lim: len(units)})
		}
		return wrapNIOEncoded(v, encodeStringBytes(v.GoString(args[0].Ref), charsetName(self)))
	})
	v.RegisterNative(javaCharsetClass, "decode", "("+nioByteClass+")"+nioCharClass, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "buffer is null")
		}
		raw, pos, lim, ok := nioByteBuffer(args[0].Ref)
		if !ok {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Invalid input buffer")
		}
		u := utf16.Encode([]rune(decodeStringBytes(raw[*pos:*lim], charsetName(self))))
		*pos = *lim
		return makeNIOCharBuffer(v, u), nil
	})
}
