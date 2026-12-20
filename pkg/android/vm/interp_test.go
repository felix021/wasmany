package vm

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
)

func TestRecursiveInterpreterStackLimit(t *testing.T) {
	v := New()
	v.TraceMethods = true
	fa := newFrameArena()
	fa.depth = 1024
	m := &Method{Class: v.ResolveClass("Ljava/lang/Object;"), Name: "recursive", Code: &dex.CodeItem{RegistersSize: 1}}
	_, exc := v.execMethodArena(m, nil, nil, fa)
	if exc == nil || exc.Class.Descriptor != "Ljava/lang/StackOverflowError;" || fa.top != 0 {
		t.Fatalf("expected guest stack overflow and restored registers, got %v, top=%d", exc, fa.top)
	}
}

func TestInvokeSuperUsesCallingClassForSharedMethodID(t *testing.T) {
	for _, tc := range []struct {
		name string
		slow bool
	}{{"fast", false}, {"slow", true}} {
		t.Run(tc.name, func(t *testing.T) {
			v := New()
			v.TraceMethods = tc.slow
			v.LogFunc = func(string) {}
			const base = "Ltest/SuperBase;"
			const parent = "Ltest/SuperParent;"
			const first = "Ltest/First;"
			const second = "Ltest/Second;"
			v.RegisterHostClass(base, "Ljava/lang/Object;")
			v.RegisterHostClass(parent, base)
			v.RegisterHostClass(first, base)
			v.RegisterHostClass(second, parent)
			v.RegisterNative(base, "ready", "()I", func(*VM, *Object, []Val) (Val, *Object) { return IntVal(1), nil })
			v.RegisterNative(parent, "ready", "()I", func(*VM, *Object, []Val) (Val, *Object) { return IntVal(2), nil })

			file := &dex.File{Methods: []dex.MethodID{{Class: base, Name: "ready", Descriptor: "()I"}}}
			warm := v.NewObject(first)
			other := v.NewObject(second)
			call := func(receiver *Object, invoke uint16, want int32) {
				t.Helper()
				method := &Method{
					Class: receiver.Class, Name: "callParent", Descriptor: "()I", ReturnType: "I", Dex: file,
					Code: &dex.CodeItem{
						RegistersSize: 2, InsSize: 1,
						// Both invoke formats pass v1 as the receiver of method 0.
						Insns: []uint16{invoke, 0, 1, 0x000a, 0x000f},
					},
				}
				value, ex := v.ExecMethod(method, receiver, nil)
				if ex != nil || value.Int() != want {
					t.Fatalf("%s super returned %d, want %d (exception %v)", receiver.Class.Descriptor, value.Int(), want, ex)
				}
			}
			call(warm, 0x106f, 1)
			call(other, 0x0175, 2)
			call(warm, 0x106f, 1)
		})
	}
}
