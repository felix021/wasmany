package rt

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func gbTestBytes(t *testing.T, text string) []byte {
	t.Helper()
	b, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestGBCharsetsStringAndNIO(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	const stringClass = "Ljava/lang/String;"
	// Captured with String.getBytes(Charset) and new String(bytes, Charset)
	// in OpenJDK 21. The two encodings differ even on some GB2312 byte pairs.
	const input = "ASCII\x00你好，世界中文·・—―龘€🙂"
	for _, tc := range []struct {
		name, alias, encoded, decoded string
	}{
		{"GB2312", "eUc_Cn", "415343494900c4e3bac3a3accac0bde7d6d0cec43fa1a43fa1aa3f3f3f", "ASCII\x00你好，世界中文?・?―???"},
		{"GBK", "wInDoWs-936", "415343494900c4e3bac3a3accac0bde7d6d0cec4a1a43fa1aaa844fd93a2e33f", "ASCII\x00你好，世界中文·?—―龘€?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := nioTestCharset(t, v, tc.name)
			if alias := nioTestCharset(t, v, tc.alias); alias.Ref != cs.Ref {
				t.Fatal("alias resolved to a different Charset object")
			}
			alias := vm.RefVal(v.NewString(tc.alias))
			if !nioTestStatic(t, v, javaCharsetClass, "isSupported", "(Ljava/lang/String;)Z", alias).Bool() {
				t.Fatal("isSupported rejected the alias")
			}
			want := gbTestBytes(t, tc.encoded)
			src := vm.RefVal(v.NewString(input))
			for _, arg := range []struct {
				class string
				value vm.Val
			}{{stringClass, alias}, {javaCharsetClass, cs}} {
				out := nioTestCall(t, v, src, "getBytes", "("+arg.class+")[B", arg.value)
				if !bytes.Equal(out.Ref.Bytes(), want) {
					t.Fatalf("String.getBytes(%s) = %x, want %x", arg.class, out.Ref.Bytes(), want)
				}
				raw := vm.RefVal(v.NewByteArray(append([]byte{7}, want...)))
				dest := vm.RefVal(v.NewObject(stringClass))
				nioTestCall(t, v, dest, "<init>", "([BII"+arg.class+")V", raw, vm.IntVal(1), vm.IntVal(int32(len(want))), arg.value)
				if got := v.GoString(dest.Ref); got != tc.decoded {
					t.Fatalf("String constructor = %q, want %q", got, tc.decoded)
				}
			}
			for _, src := range []struct {
				class string
				value vm.Val
			}{
				{stringClass, src},
				{nioCharClass, nioTestStatic(t, v, nioCharClass, "wrap", "(Ljava/lang/CharSequence;)"+nioCharClass, src)},
			} {
				out := nioTestCall(t, v, cs, "encode", "("+src.class+")"+nioByteClass, src.value)
				raw, pos, lim, ok := nioByteBuffer(out.Ref)
				if !ok || !bytes.Equal(raw[*pos:*lim], want) {
					t.Fatalf("Charset.encode(%s) = %x, want %x", src.class, raw, want)
				}
				decoded := nioTestCall(t, v, cs, "decode", "("+nioByteClass+")"+nioCharClass, out)
				if got := v.GoString(nioTestCall(t, v, decoded, "toString", "()Ljava/lang/String;").Ref); got != tc.decoded {
					t.Fatalf("Charset.decode = %q, want %q", got, tc.decoded)
				}
			}
		})
	}
}

func TestGBCharsetInvalidAndStreamingInput(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	for _, tc := range []struct {
		name, input, report, replacement string
	}{
		{"GB2312", "81ff", "MALFORMED[1]", "��"},
		{"GB2312", "a1ff41", "UNMAPPABLE[2]", "�A"},
		{"GB2312", "d7fe41", "UNMAPPABLE[2]", "�A"},
		{"GB2312", "a12041", "MALFORMED[1]", "� A"},
		{"GBK", "81ff", "UNMAPPABLE[2]", "�"},
		{"GBK", "817f", "MALFORMED[1]", "�\x7f"},
		{"GBK", "d7fe41", "UNDERFLOW", "\ue814A"},
	} {
		t.Run(tc.name+"/"+tc.input, func(t *testing.T) {
			input := gbTestBytes(t, tc.input)
			if got := decodeStringBytes(input, tc.name); got != tc.replacement {
				t.Fatalf("replacement decode = %q, want %q", got, tc.replacement)
			}
			cs := nioTestCharset(t, v, tc.name)
			decoder := nioTestCall(t, v, cs, "newDecoder", "()"+nioDecoderClass)
			decode := "(" + nioByteClass + nioCharClass + "Z)" + nioResultClass
			in := nioTestBytes(t, v, input)
			out := nioTestStatic(t, v, nioCharClass, "allocate", "(I)"+nioCharClass, vm.IntVal(4))
			nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, in, out, vm.BoolVal(true)), tc.report)
			_, pos, lim, _ := nioByteBuffer(in.Ref)
			if tc.report != "UNDERFLOW" && *pos != 0 || tc.report == "UNDERFLOW" && *pos != *lim {
				t.Fatalf("unexpected source buffer position %d/%d", *pos, *lim)
			}
		})
	}

	cs := nioTestCharset(t, v, "GB2312")
	decoder := nioTestCall(t, v, cs, "newDecoder", "()"+nioDecoderClass)
	decode := "(" + nioByteClass + nioCharClass + "Z)" + nioResultClass
	in := nioTestBytes(t, v, []byte{0xc4, 0xe3})
	_, pos, lim, _ := nioByteBuffer(in.Ref)
	*lim = 1
	out := nioTestStatic(t, v, nioCharClass, "allocate", "(I)"+nioCharClass, vm.IntVal(1))
	nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, in, out, vm.BoolVal(false)), "UNDERFLOW")
	if *pos != 0 {
		t.Fatalf("split lead byte was consumed: %d", *pos)
	}
	*lim = 2
	nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, in, out, vm.BoolVal(true)), "UNDERFLOW")
	nioTestCall(t, v, out, "flip", "()"+nioCharClass)
	if got := v.GoString(nioTestCall(t, v, out, "toString", "()Ljava/lang/String;").Ref); got != "你" {
		t.Fatalf("streaming decode = %q", got)
	}

	encoder := nioTestCall(t, v, cs, "newEncoder", "()"+nioEncoderClass)
	src := nioTestChars(t, v, []uint16{'你'})
	encode := "(" + nioCharClass + nioByteClass + "Z)" + nioResultClass
	small := nioTestStatic(t, v, nioByteClass, "allocate", "(I)"+nioByteClass, vm.IntVal(1))
	nioTestStatus(t, v, nioTestCall(t, v, encoder, "encode", encode, src, small, vm.BoolVal(false)), "OVERFLOW")
	if got := nioTestCall(t, v, src, "position", "()I").Int(); got != 0 {
		t.Fatalf("overflow consumed input at position %d", got)
	}
}

func BenchmarkGBCharsets(b *testing.B) {
	text := strings.Repeat("WasmAny 中文字符转换", 100)
	for _, charset := range []string{"GB2312", "GBK"} {
		data := encodeStringBytes(text, charset)
		b.Run(charset+"/encode", func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for range b.N {
				encodeStringBytes(text, charset)
			}
		})
		b.Run(charset+"/decode", func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for range b.N {
				decodeStringBytes(data, charset)
			}
		})
	}
}
