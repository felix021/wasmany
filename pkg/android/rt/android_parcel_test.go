package rt

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestParcelBinary(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	obtain := func() *vm.Object {
		x, ex := v.CallStatic(parcelClass, "obtain", "()"+parcelClass)
		if ex != nil || x.Ref == nil {
			t.Fatal("obtain")
		}
		return x.Ref
	}
	p := obtain()
	call := func(name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		x, ex := v.CallVirtual(p, name, desc, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return x
	}
	call("writeInt", "(I)V", vm.IntVal(-1))
	call("writeString", "(Ljava/lang/String;)V", vm.RefVal(v.NewString("A😀")))
	call("writeString", "(Ljava/lang/String;)V", vm.NullVal())
	call("writeLong", "(J)V", vm.LongVal(0x102030405060708))
	payload := v.NewByteArray([]byte{0, 1, 2, 3, 4})
	call("writeByteArray", "([BII)V", vm.RefVal(payload), vm.IntVal(1), vm.IntVal(3))
	payload.Bytes()[1] = 99
	if n := call("dataPosition", "()I").Int(); n != 36 {
		t.Fatalf("byte position %d", n)
	}
	call("setDataPosition", "(I)V", vm.IntVal(0))
	call("writeInt", "(I)V", vm.IntVal(36))
	wire := call("marshall", "()[B").Ref.Bytes()
	expected, _ := hex.DecodeString("240000000300000041003dd800de0000ffffffff08070605040302010300000001020300")
	if !bytes.Equal(wire, expected) {
		t.Fatalf("wire %x", wire)
	}
	input := v.NewByteArray(append([]byte{1, 2}, wire...))
	p = obtain()
	call("unmarshall", "([BII)V", vm.RefVal(input), vm.IntVal(2), vm.IntVal(36))
	clear(input.Bytes())
	call("setDataPosition", "(I)V", vm.IntVal(0))
	if call("dataSize", "()I").Int() != 36 || call("readInt", "()I").Int() != 36 || v.GoString(call("readString", "()Ljava/lang/String;").Ref) != "A😀" || call("readString", "()Ljava/lang/String;").Ref != nil || call("readLong", "()J").Long() != 0x102030405060708 || !bytes.Equal(call("createByteArray", "()[B").Ref.Bytes(), []byte{1, 2, 3}) || call("dataAvail", "()I").Int() != 0 {
		t.Fatal("readback")
	}
	if _, ex := v.CallVirtual(p, "unmarshall", "([BII)V", vm.RefVal(input), vm.IntVal(1), vm.IntVal(1<<30)); ex == nil {
		t.Fatal("invalid input accepted")
	}
	if call("dataSize", "()I").Int() != 36 {
		t.Fatal("invalid input changed parcel")
	}
	call("recycle", "()V")
	if call("dataSize", "()I").Int() != 0 {
		t.Fatal("recycle retained data")
	}
}

func BenchmarkParcelByteRange(b *testing.B) {
	var p parcelBuf
	block := make([]byte, 64<<10)
	b.SetBytes(int64(len(block)))
	b.ReportAllocs()
	for b.Loop() {
		p.pos = 0
		p.putBytes(block)
		p.pos = 0
		if raw, ok := p.getBytes(); !ok || len(raw) != len(block) {
			b.Fatal("readback")
		}
	}
}
