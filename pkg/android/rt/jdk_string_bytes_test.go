package rt

import (
	"bytes"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestStringByteConstructors(t *testing.T) {
	v := vm.New()
	_ = NewEnv(v, NewVFS(t.TempDir()))
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	build := func(desc string, args ...vm.Val) *vm.Object {
		t.Helper()
		o := v.NewObject("Ljava/lang/String;")
		if _, ex := v.CallVirtual(o, "<init>", desc, args...); ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return o
	}
	data := vm.RefVal(v.NewByteArray([]byte{1, 0, 0x80, 0xff}))
	if s := v.GoString(build("([BI)V", data, vm.IntVal(0x100))); s != "\x01\x00\u0080ÿ" {
		t.Fatalf("Latin-1 high byte: %q", s)
	}
	if s := v.GoString(build("([BIII)V", data, vm.IntVal(-1), vm.IntVal(2), vm.IntVal(2))); s != "\uff80\uffff" {
		t.Fatalf("high byte range: %q", s)
	}
	raw := build("([BIII)V", data, vm.IntVal(0xd8), vm.IntVal(1), vm.IntVal(1))
	copied := build("(Ljava/lang/String;)V", vm.RefVal(raw))
	if u := copied.GetUTF16(); len(u) != 1 || u[0] != 0xd800 {
		t.Fatalf("lost unpaired surrogate: %v", u)
	}
	got, ex := v.CallVirtual(copied, "getBytes", "()[B")
	if ex != nil || !bytes.Equal(got.Ref.Bytes(), []byte{'?'}) {
		t.Fatal("unpaired surrogate encoding")
	}
	points := v.NewArray("[I", 3)
	copy(points.Ints(), []int64{0x41, 0x1f642, 0xe9})
	if s := v.GoString(build("([III)V", vm.RefVal(points), vm.IntVal(1), vm.IntVal(2))); s != "🙂é" {
		t.Fatalf("code points %q", s)
	}
	points.Ints()[1] = 0x110000
	for _, tc := range []struct {
		desc, err string
		args      []vm.Val
	}{
		{"([III)V", "IllegalArgumentException", []vm.Val{vm.RefVal(points), vm.IntVal(1), vm.IntVal(2)}},
		{"([BII)V", "StringIndexOutOfBoundsException", []vm.Val{data, vm.IntVal(1), vm.IntVal(-1)}},
		{"([BIII)V", "StringIndexOutOfBoundsException", []vm.Val{data, vm.IntVal(0), vm.IntVal(2), vm.IntVal(0x7fffffff)}},
		{"([BLjava/lang/String;)V", "NullPointerException", []vm.Val{data, vm.NullVal()}},
	} {
		_, ex := v.CallVirtual(v.NewObject("Ljava/lang/String;"), "<init>", tc.desc, tc.args...)
		if ex == nil || ex.Class.Descriptor != "Ljava/lang/"+tc.err+";" {
			t.Fatalf("%s: %v", tc.desc, ex)
		}
	}
	for _, tc := range []struct {
		name, text string
		encoded    []byte
	}{
		{"latin1", "café", []byte{'c', 'a', 'f', 0xe9}},
		{"UTF-8", "a🙂", []byte("a🙂")},
		{"US-ASCII", "ab", []byte("ab")},
		{"UTF-16", "A", []byte{0xfe, 0xff, 0, 65}},
		{"UTF-16LE", "🙂", []byte{0x3d, 0xd8, 0x42, 0xde}},
		{"UTF-16BE", "文", []byte{0x65, 0x87}},
	} {
		charset, ex := v.CallStatic("Ljava/nio/charset/Charset;", "forName", "(Ljava/lang/String;)Ljava/nio/charset/Charset;", str(tc.name))
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		b := vm.RefVal(v.NewByteArray(append([]byte{1}, tc.encoded...)))
		for _, kind := range []string{"Ljava/lang/String;", "Ljava/nio/charset/Charset;"} {
			arg := charset
			if kind == "Ljava/lang/String;" {
				arg = str(tc.name)
			}
			s := build("([BII"+kind+")V", b, vm.IntVal(1), vm.IntVal(int32(len(tc.encoded))), arg)
			if v.GoString(s) != tc.text {
				t.Fatalf("%s: %q", tc.name, v.GoString(s))
			}
			got, ex := v.CallVirtual(s, "getBytes", "("+kind+")[B", arg)
			if ex != nil || !bytes.Equal(got.Ref.Bytes(), tc.encoded) {
				t.Fatalf("round trip failed for %s %s", tc.name, kind)
			}
		}
	}
	if _, ex := v.CallVirtual(v.NewString("abc"), "getBytes", "(Ljava/lang/String;)[B", str("unsupported-charset")); ex == nil || ex.Class.Descriptor != "Ljava/io/UnsupportedEncodingException;" {
		t.Fatal("unsupported encoding accepted")
	}
}

func TestStringMalformedBytes(t *testing.T) {
	for _, tc := range []struct{ name, data, want string }{
		{"UTF-8", "\xed\xb0\x80", "�"}, {"UTF-8", "\xe1\xb2A", "�A"}, {"UTF-8", "\xf0\x98", "�"},
		{"UTF-8", "\xc0\xaf", "��"}, {"US-ASCII", "\xff\xfe", "��"}, {"UTF-16", "\xff\xfeA\x00", "A"},
		{"UTF-16BE", "\xd8\x00\x00A", "�"}, {"UTF-16LE", "A\x00B", "A�"},
	} {
		if got := decodeStringBytes([]byte(tc.data), tc.name); got != tc.want {
			t.Fatalf("%s %x: %q", tc.name, tc.data, got)
		}
	}
}

func TestIOExceptionReflectiveConstructor(t *testing.T) {
	v := vm.New()
	_ = NewEnv(v, NewVFS(t.TempDir()))
	cls := func(s string) *vm.Object { return v.ClassObject(v.ResolveClass(s)) }
	sig := v.NewArray("[Ljava/lang/Class;", 2)
	sig.Refs()[0] = cls("Ljava/lang/String;")
	sig.Refs()[1] = cls("Ljava/lang/Throwable;")
	const desc = "([Ljava/lang/Class;)Ljava/lang/reflect/Constructor;"
	ctor, ex := v.CallVirtual(cls("Ljava/io/IOException;"), "getConstructor", desc, vm.RefVal(sig))
	if ex != nil || ctor.Ref == nil {
		t.Fatalf("constructor lookup: %s", v.FormatException(ex))
	}
	args := v.NewArray("[Ljava/lang/Object;", 2)
	args.Refs()[0] = v.NewString("read failed")
	args.Refs()[1] = v.NewThrowable("Ljava/io/EOFException;", "EOF")
	result, ex := v.CallVirtual(ctor.Ref, "newInstance", "([Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(args))
	if ex != nil || result.Ref == nil || result.Ref.Class.Descriptor != "Ljava/io/IOException;" || result.Ref.GetField("detailMessage").Ref != args.Refs()[0] || result.Ref.GetField("cause").Ref != args.Refs()[1] {
		t.Fatalf("newInstance: %s", v.FormatException(ex))
	}
	if _, ex := v.CallVirtual(cls("Ljava/io/EOFException;"), "getDeclaredConstructor", desc, vm.RefVal(sig)); ex == nil {
		t.Fatal("constructors must not be inherited")
	}
}

func TestStringRangeCopies(t *testing.T) {
	v := vm.New()
	_ = NewEnv(v, NewVFS(t.TempDir()))
	s := v.NewString("xĀ🙂ÿ")
	for _, op := range []struct{ name, desc, array string }{{"getBytes", "(II[BI)V", "[B"}, {"getChars", "(II[CI)V", "[C"}} {
		out := v.NewArray(op.array, 6)
		check := func(start, end, offset int32, dst *vm.Object, want string) {
			t.Helper()
			_, ex := v.CallVirtual(s, op.name, op.desc, vm.IntVal(start), vm.IntVal(end), vm.RefVal(dst), vm.IntVal(offset))
			if ex == nil && want != "" || ex != nil && ex.Class.Descriptor != want {
				t.Fatalf("%s(%d,%d,%d) exception %v, want %s", op.name, start, end, offset, ex, want)
			}
		}
		check(1, 5, 1, out, "")
		check(5, 5, 6, out, "")
		check(2, 1, 0, out, "Ljava/lang/StringIndexOutOfBoundsException;")
		check(0, 6, 0, out, "Ljava/lang/StringIndexOutOfBoundsException;")
		check(0, 1, 0, nil, "Ljava/lang/NullPointerException;")
		for _, off := range []int32{-1, 2, 0x7fffffff} {
			check(0, 5, off, out, "Ljava/lang/ArrayIndexOutOfBoundsException;")
		}
		for i, unit := range []int64{0, 0x100, 0xd83d, 0xde42, 0xff, 0} {
			if op.array == "[B" && out.Bytes()[i] != byte(unit) || op.array == "[C" && out.Ints()[i] != unit {
				t.Errorf("%s changed unit %d", op.name, i)
			}
		}
	}
}
