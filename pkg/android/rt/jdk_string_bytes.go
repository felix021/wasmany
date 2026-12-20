package rt

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// The String constructors replace malformed input once per malformed
// subsequence. Go's range loop replaces each byte of a truncated sequence.
func decodeStringBytes(b []byte, charset string) string {
	if charset == "UTF-8" && utf8.Valid(b) {
		return string(b)
	}
	if charset == "GB2312" || charset == "GBK" {
		return decodeGBString(b, charset == "GB2312")
	}
	if charset == "US-ASCII" || charset == "ISO-8859-1" {
		for i, c := range b {
			if c < 128 {
				continue
			}
			var out strings.Builder
			out.Grow(len(b))
			out.Write(b[:i])
			for _, v := range b[i:] {
				if charset == "US-ASCII" && v >= 128 {
					out.WriteRune(utf8.RuneError)
				} else {
					out.WriteRune(rune(v))
				}
			}
			return out.String()
		}
		return string(b)
	}
	coder := nioCharsetCoder{name: charset, malformed: "REPLACE", unmappable: "REPLACE", replacementChars: []uint16{0xfffd}}
	coder.reset()
	var out strings.Builder
	out.Grow(len(b) / 2)
	pos := 0
	coder.decode(b, &pos, true, func(u []uint16) bool {
		r := rune(u[0])
		if len(u) == 2 {
			r = utf16.DecodeRune(r, rune(u[1]))
		}
		out.WriteRune(r)
		return true
	})
	return out.String()
}

func encodeStringBytes(s, charset string) []byte {
	if charset == "UTF-8" || len(s) == 0 {
		return []byte(s)
	}
	if charset == "US-ASCII" || charset == "ISO-8859-1" {
		limit := rune(255)
		if charset == "US-ASCII" {
			limit = 127
		}
		b := make([]byte, 0, len(s))
		for _, r := range s {
			if r > limit {
				r = '?'
			}
			b = append(b, byte(r))
		}
		return b
	}
	if charset == "GB2312" || charset == "GBK" {
		b := make([]byte, 0, len(s))
		var encoded [2]byte
		for _, r := range s {
			n := gbEncodeRune(encoded[:], r, charset == "GB2312")
			if n == 0 {
				b = append(b, '?')
			} else {
				b = append(b, encoded[:n]...)
			}
		}
		return b
	}
	var order binary.AppendByteOrder = binary.BigEndian
	if charset == "UTF-16LE" {
		order = binary.LittleEndian
	}
	b := make([]byte, 0, 2*len(s)+2)
	if charset == "UTF-16" {
		b = append(b, 0xfe, 0xff)
	}
	for _, r := range s {
		if r >= 0x10000 {
			hi, lo := utf16.EncodeRune(r)
			b = order.AppendUint16(b, uint16(hi))
			r = lo
		}
		b = order.AppendUint16(b, uint16(r))
	}
	return b
}

// The deprecated high-byte overloads combine the low eight bits of hibyte
// with each unsigned input byte. No character-set conversion is involved.
func registerStringArrays(v *vm.VM) {
	const cls = "Ljava/lang/String;"
	invalid := func(v *vm.VM) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/StringIndexOutOfBoundsException;", "invalid array range")
	}
	null := func(v *vm.VM) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null string input")
	}
	units := func(self *vm.Object, u []uint16) {
		self.Data = string(utf16.Decode(u))
		for _, c := range u {
			if utf16.IsSurrogate(rune(c)) {
				self.SetUTF16(u)
				break
			}
		}
	}
	for _, desc := range []string{"([B)V", "([BII)V", "([BI)V", "([BIII)V", "([BLjava/lang/String;)V", "([BIILjava/lang/String;)V", "([BLjava/nio/charset/Charset;)V", "([BIILjava/nio/charset/Charset;)V", "([C)V", "([CII)V", "([III)V"} {
		high := desc == "([BI)V" || desc == "([BIII)V"
		named := strings.Contains(desc, "L")
		v.RegisterNative(cls, "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			a := args[0].Ref
			if a == nil {
				return null(v)
			}
			off, count := 0, a.Len()
			if len(args) >= 3 {
				i := 1
				if high {
					i++
				}
				off, count = int(args[i].Int()), int(args[i+1].Int())
				if off < 0 || count < 0 || off > a.Len()-count {
					return invalid(v)
				}
			}
			if high {
				b := a.Bytes()[off : off+count]
				hi := uint16(args[1].Int()) << 8
				if hi == 0 {
					self.Data = decodeStringBytes(b, "ISO-8859-1")
				} else {
					u := make([]uint16, count)
					for i, c := range b {
						u[i] = hi | uint16(c)
					}
					units(self, u)
				}
				return vm.NullVal(), nil
			}
			if desc[2] == 'C' || desc[2] == 'I' {
				u := make([]uint16, 0, count)
				for _, n := range a.Ints()[off : off+count] {
					if desc[2] == 'I' {
						if n < 0 || n > utf8.MaxRune {
							return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid Unicode code point")
						}
						if n >= 0x10000 {
							hi, lo := utf16.EncodeRune(rune(n))
							u = append(u, uint16(hi), uint16(lo))
							continue
						}
					}
					u = append(u, uint16(n))
				}
				units(self, u)
				return vm.NullVal(), nil
			}
			charset := "UTF-8"
			if named {
				arg := args[len(args)-1].Ref
				if arg == nil {
					return null(v)
				}
				name := v.GoString(arg)
				charset = canonicalCharset(name)
				if charset == "" {
					return vm.NullVal(), v.NewThrowable("Ljava/io/UnsupportedEncodingException;", name)
				}
			}
			self.Data = decodeStringBytes(a.Bytes()[off:off+count], charset)
			return vm.NullVal(), nil
		})
	}
	for _, desc := range []string{"()[B", "(Ljava/lang/String;)[B", "(Ljava/nio/charset/Charset;)[B"} {
		v.RegisterNative(cls, "getBytes", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			charset := "UTF-8"
			if len(args) > 0 {
				if args[0].Ref == nil {
					return null(v)
				}
				name := v.GoString(args[0].Ref)
				charset = canonicalCharset(name)
				if charset == "" {
					return vm.NullVal(), v.NewThrowable("Ljava/io/UnsupportedEncodingException;", name)
				}
			}
			s, _ := self.Data.(string)
			if charset == "UTF-8" {
				if src := self.GetUTF16(); len(src) > 0 {
					// Unpaired UTF-16 code units have the Java encoder's
					// replacement byte '?', distinct from an actual U+FFFD.
					var out strings.Builder
					out.Grow(len(s))
					for i := 0; i < len(src); i++ {
						c := rune(src[i])
						if utf16.IsSurrogate(c) {
							if i+1 < len(src) {
								if r := utf16.DecodeRune(c, rune(src[i+1])); r != utf8.RuneError {
									out.WriteRune(r)
									i++
									continue
								}
							}
							c = '?'
						}
						out.WriteRune(c)
					}
					s = out.String()
				}
				return vm.RefVal(v.NewByteArray([]byte(s))), nil
			}
			return vm.RefVal(v.NewByteArray(encodeStringBytes(s, charset))), nil
		})
	}
}
