package rt

import (
	"bytes"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func nioTestStatic(t *testing.T, v *vm.VM, class, name, sig string, args ...vm.Val) vm.Val {
	t.Helper()
	value, ex := v.CallStatic(class, name, sig, args...)
	if ex != nil {
		t.Fatalf("%s.%s: %s", class, name, v.FormatException(ex))
	}
	return value
}

func nioTestCall(t *testing.T, v *vm.VM, object vm.Val, name, sig string, args ...vm.Val) vm.Val {
	t.Helper()
	value, ex := v.CallVirtual(object.Ref, name, sig, args...)
	if ex != nil {
		t.Fatalf("%s: %s", name, v.FormatException(ex))
	}
	return value
}

func nioTestBytes(t *testing.T, v *vm.VM, data []byte) vm.Val {
	t.Helper()
	return nioTestStatic(t, v, nioByteClass, "wrap", "([B)"+nioByteClass, vm.RefVal(v.NewByteArray(data)))
}

func nioTestChars(t *testing.T, v *vm.VM, data []uint16) vm.Val {
	t.Helper()
	arr := v.NewArray("[C", len(data))
	for i, unit := range data {
		arr.Ints()[i] = int64(unit)
	}
	return nioTestStatic(t, v, nioCharClass, "wrap", "([C)"+nioCharClass, vm.RefVal(arr))
}

func nioTestCharset(t *testing.T, v *vm.VM, name string) vm.Val {
	t.Helper()
	return nioTestStatic(t, v, javaCharsetClass, "forName", "(Ljava/lang/String;)"+javaCharsetClass, vm.RefVal(v.NewString(name)))
}

func nioTestStatus(t *testing.T, v *vm.VM, actual vm.Val, want string) {
	t.Helper()
	if text := v.GoString(nioTestCall(t, v, actual, "toString", "()Ljava/lang/String;").Ref); text != want {
		t.Fatalf("coder result = %s, want %s", text, want)
	}
}

func TestNIOCharsetNamesAndConveniencePaths(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	for _, tc := range []struct {
		name, alias, field string
		bytes              []byte
		text               string
	}{
		{"UTF-8", "uTf8", "UTF_8", []byte{0x41, 0xc3, 0xa9, 0xf0, 0x9f, 0x99, 0x82}, "Aé🙂"},
		{"ISO-8859-1", "csISOLatin1", "ISO_8859_1", []byte{0x41, 0xe9, '?'}, "Aé?"},
		{"US-ASCII", "ANSI_X3.4-1968", "US_ASCII", []byte{0x41, '?', '?'}, "A??"},
		{"UTF-16", "UnicodeBig", "UTF_16", []byte{0xfe, 0xff, 0, 0x41, 0, 0xe9, 0xd8, 0x3d, 0xde, 0x42}, "Aé🙂"},
		{"UTF-16LE", "UnicodeLittleUnmarked", "UTF_16LE", []byte{0x41, 0, 0xe9, 0, 0x3d, 0xd8, 0x42, 0xde}, "Aé🙂"},
		{"UTF-16BE", "ISO-10646-UCS-2", "UTF_16BE", []byte{0, 0x41, 0, 0xe9, 0xd8, 0x3d, 0xde, 0x42}, "Aé🙂"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := nioTestCharset(t, v, tc.alias)
			want := v.GetStaticField("Ljava/nio/charset/StandardCharsets;", tc.field)
			if cs.Ref != want.Ref || cs.Ref.Data != tc.name || !nioTestStatic(t, v, javaCharsetClass, "isSupported", "(Ljava/lang/String;)Z", vm.RefVal(v.NewString(tc.alias))).Bool() {
				t.Fatalf("alias %q resolved to the wrong object: %v", tc.alias, cs.Ref)
			}
			if name := v.GoString(nioTestCall(t, v, cs, "name", "()Ljava/lang/String;").Ref); name != tc.name {
				t.Fatalf("name = %s, want %s", name, tc.name)
			}
			arg := vm.RefVal(v.NewString("Aé🙂"))
			out := nioTestCall(t, v, cs, "encode", "(Ljava/lang/String;)"+nioByteClass, arg)
			data, pos, lim, ok := nioByteBuffer(out.Ref)
			if !ok || *pos != 0 || !bytes.Equal(data[*pos:*lim], tc.bytes) {
				t.Fatalf("encode = % x, want % x", data, tc.bytes)
			}
			decoded := nioTestCall(t, v, cs, "decode", "("+nioByteClass+")"+nioCharClass, out)
			if text := v.GoString(nioTestCall(t, v, decoded, "toString", "()Ljava/lang/String;").Ref); text != tc.text || *pos != *lim {
				t.Fatalf("decode = %q at input position %d, want %q", text, *pos, tc.text)
			}

			encoder := nioTestCall(t, v, cs, "newEncoder", "()"+nioEncoderClass)
			decoder := nioTestCall(t, v, cs, "newDecoder", "()"+nioDecoderClass)
			if nioTestCall(t, v, encoder, "charset", "()"+javaCharsetClass).Ref != cs.Ref ||
				nioTestCall(t, v, decoder, "charset", "()"+javaCharsetClass).Ref != cs.Ref {
				t.Fatal("coder lost its Charset object")
			}
			if canEncode := nioTestCall(t, v, encoder, "canEncode", "(C)Z", vm.IntVal('é')).Bool(); canEncode != (tc.name != "US-ASCII") {
				t.Fatalf("%s.canEncode('é') = %v", tc.name, canEncode)
			}
			nioTestCall(t, v, encoder, "onUnmappableCharacter", "("+nioActionClass+")"+nioEncoderClass,
				v.GetStaticField(nioActionClass, "REPLACE"))
			source := nioTestStatic(t, v, nioCharClass, "wrap", "(Ljava/lang/CharSequence;)"+nioCharClass, arg)
			viaEncoder := nioTestCall(t, v, encoder, "encode", "("+nioCharClass+")"+nioByteClass, source)
			data, pos, lim, ok = nioByteBuffer(viaEncoder.Ref)
			if !ok || !bytes.Equal(data[*pos:*lim], tc.bytes) {
				t.Fatalf("encoder = % x, want % x", data, tc.bytes)
			}
			viaDecoder := nioTestCall(t, v, decoder, "decode", "("+nioByteClass+")"+nioCharClass, viaEncoder)
			if text := v.GoString(nioTestCall(t, v, viaDecoder, "toString", "()Ljava/lang/String;").Ref); text != tc.text {
				t.Fatalf("decoder = %q, want %q", text, tc.text)
			}
		})
	}
	utf8 := nioTestCharset(t, v, "UTF-8")
	if got := nioTestStatic(t, v, javaCharsetClass, "defaultCharset", "()"+javaCharsetClass); got.Ref != utf8.Ref {
		t.Fatal("default Charset is not the StandardCharsets UTF-8 object")
	}
	for _, tc := range []struct {
		name string
		arg  vm.Val
		want string
	}{
		{"unsupported", vm.RefVal(v.NewString("x-wasmany-unknown")), "Ljava/nio/charset/UnsupportedCharsetException;"},
		{"illegal", vm.RefVal(v.NewString(" UTF-8")), "Ljava/nio/charset/IllegalCharsetNameException;"},
		{"null", vm.NullVal(), "Ljava/lang/IllegalArgumentException;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ex := v.CallStatic(javaCharsetClass, "forName", "(Ljava/lang/String;)"+javaCharsetClass, tc.arg)
			if ex == nil || ex.Class.Descriptor != tc.want {
				t.Fatalf("forName exception = %s, want %s", v.FormatException(ex), tc.want)
			}
			value, supportedErr := v.CallStatic(javaCharsetClass, "isSupported", "(Ljava/lang/String;)Z", tc.arg)
			if value.Bool() || tc.name == "unsupported" && supportedErr != nil || tc.name != "unsupported" &&
				(supportedErr == nil || supportedErr.Class.Descriptor != tc.want) {
				t.Fatalf("isSupported returned %v, %s", value.Bool(), v.FormatException(supportedErr))
			}
		})
	}
}

func TestNIOCharsetEncoderErrorActionsAndStreaming(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	cs := nioTestCharset(t, v, "US-ASCII")
	encoder := nioTestCall(t, v, cs, "newEncoder", "()"+nioEncoderClass)
	in := nioTestChars(t, v, []uint16{'A', 0xd83d, 0xde42, 'B'})
	out := nioTestStatic(t, v, nioByteClass, "allocate", "(I)"+nioByteClass, vm.IntVal(4))
	encode := "(" + nioCharClass + nioByteClass + "Z)" + nioResultClass
	result := nioTestCall(t, v, encoder, "encode", encode, in, out, vm.BoolVal(true))
	nioTestStatus(t, v, result, "UNMAPPABLE[2]")
	if remaining := nioTestCall(t, v, in, "remaining", "()I").Int(); remaining != 3 {
		t.Fatalf("unmappable surrogate pair was consumed: %d remaining", remaining)
	}
	_, ex := v.CallVirtual(result.Ref, "throwException", "()V")
	if ex == nil || ex.Class.Descriptor != "Ljava/nio/charset/UnmappableCharacterException;" ||
		nioTestCall(t, v, vm.RefVal(ex), "getInputLength", "()I").Int() != 2 {
		t.Fatalf("throwException = %s", v.FormatException(ex))
	}
	nioTestCall(t, v, encoder, "onUnmappableCharacter", "("+nioActionClass+")"+nioEncoderClass,
		v.GetStaticField(nioActionClass, "REPLACE"))
	nioTestCall(t, v, encoder, "replaceWith", "([B)"+nioEncoderClass, vm.RefVal(v.NewByteArray([]byte{'!'})))
	nioTestStatus(t, v, nioTestCall(t, v, encoder, "encode", encode, in, out, vm.BoolVal(true)), "UNDERFLOW")
	data, pos, _, _ := nioByteBuffer(out.Ref)
	if string(data[:*pos]) != "A!B" {
		t.Fatalf("encoded = %q", data[:*pos])
	}
	nioTestStatus(t, v, nioTestCall(t, v, encoder, "flush", "("+nioByteClass+")"+nioResultClass, out), "UNDERFLOW")
	if _, ex = v.CallVirtual(encoder.Ref, "encode", encode, in, out, vm.BoolVal(true)); ex == nil ||
		ex.Class.Descriptor != "Ljava/lang/IllegalStateException;" {
		t.Fatalf("encode after flush = %s", v.FormatException(ex))
	}

	encoder = nioTestCall(t, v, nioTestCharset(t, v, "UTF-16"), "newEncoder", "()"+nioEncoderClass)
	in = nioTestChars(t, v, []uint16{'A'})
	bom := nioTestStatic(t, v, nioByteClass, "allocate", "(I)"+nioByteClass, vm.IntVal(2))
	nioTestStatus(t, v, nioTestCall(t, v, encoder, "encode", encode, in, bom, vm.BoolVal(false)), "OVERFLOW")
	data, pos, _, _ = nioByteBuffer(bom.Ref)
	if !bytes.Equal(data[:*pos], []byte{0xfe, 0xff}) || nioTestCall(t, v, in, "position", "()I").Int() != 0 {
		t.Fatalf("BOM overflow consumed text or emitted incorrect prefix: % x", data[:*pos])
	}
	next := nioTestStatic(t, v, nioByteClass, "allocate", "(I)"+nioByteClass, vm.IntVal(2))
	nioTestStatus(t, v, nioTestCall(t, v, encoder, "encode", encode, in, next, vm.BoolVal(true)), "UNDERFLOW")
	data, pos, _, _ = nioByteBuffer(next.Ref)
	if !bytes.Equal(data[:*pos], []byte{0, 'A'}) {
		t.Fatalf("resume emitted an extra BOM: % x", data[:*pos])
	}
}

func TestNIOCharsetDecoderErrorActionsAndStreaming(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	cs := nioTestCharset(t, v, "UTF-8")
	decoder := nioTestCall(t, v, cs, "newDecoder", "()"+nioDecoderClass)
	decode := "(" + nioByteClass + nioCharClass + "Z)" + nioResultClass
	partial := nioTestBytes(t, v, []byte{'A', 0xe2, 0x82})
	out := nioTestStatic(t, v, nioCharClass, "allocate", "(I)"+nioCharClass, vm.IntVal(8))
	nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, partial, out, vm.BoolVal(false)), "UNDERFLOW")
	_, pos, _, _ := nioByteBuffer(partial.Ref)
	if *pos != 1 {
		t.Fatalf("incomplete UTF-8 input advanced to %d", *pos)
	}
	nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, partial, out, vm.BoolVal(true)), "MALFORMED[2]")
	if *pos != 1 {
		t.Fatalf("REPORT consumed malformed input: %d", *pos)
	}
	if _, ex := v.CallVirtual(decoder.Ref, "decode", "("+nioByteClass+")"+nioCharClass, partial); ex == nil ||
		ex.Class.Descriptor != "Ljava/nio/charset/MalformedInputException;" {
		t.Fatalf("one-shot REPORT = %s", v.FormatException(ex))
	}
	nioTestCall(t, v, decoder, "onMalformedInput", "("+nioActionClass+")"+nioDecoderClass,
		v.GetStaticField(nioActionClass, "IGNORE"))
	partial = nioTestBytes(t, v, []byte{0xed, 0xa0, 0x80, 'X'})
	res := nioTestCall(t, v, decoder, "decode", "("+nioByteClass+")"+nioCharClass, partial)
	if text := v.GoString(nioTestCall(t, v, res, "toString", "()Ljava/lang/String;").Ref); text != "X" {
		t.Fatalf("IGNORE did not consume the full malformed UTF-8 sequence: %q", text)
	}

	decoder = nioTestCall(t, v, nioTestCharset(t, v, "UTF-16"), "newDecoder", "()"+nioDecoderClass)
	small := nioTestStatic(t, v, nioCharClass, "allocate", "(I)"+nioCharClass, vm.IntVal(1))
	emoji := nioTestBytes(t, v, []byte{0xff, 0xfe, 0x3d, 0xd8, 0x42, 0xde})
	nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, emoji, small, vm.BoolVal(false)), "OVERFLOW")
	_, pos, _, _ = nioByteBuffer(emoji.Ref)
	if *pos != 2 {
		t.Fatalf("UTF-16 consumed data beyond the BOM: %d", *pos)
	}
	big := nioTestStatic(t, v, nioCharClass, "allocate", "(I)"+nioCharClass, vm.IntVal(2))
	nioTestStatus(t, v, nioTestCall(t, v, decoder, "decode", decode, emoji, big, vm.BoolVal(true)), "UNDERFLOW")
	nioTestCall(t, v, big, "flip", "()"+nioCharClass)
	if text := v.GoString(nioTestCall(t, v, big, "toString", "()Ljava/lang/String;").Ref); text != "🙂" {
		t.Fatalf("UTF-16LE after overflow decoded %q", text)
	}
	nioTestCall(t, v, decoder, "reset", "()"+nioDecoderClass)
	withoutBOM := nioTestBytes(t, v, []byte{0, 'J'})
	res = nioTestCall(t, v, decoder, "decode", "("+nioByteClass+")"+nioCharClass, withoutBOM)
	if text := v.GoString(nioTestCall(t, v, res, "toString", "()Ljava/lang/String;").Ref); text != "J" {
		t.Fatalf("reset retained little-endian state: %q", text)
	}
}
