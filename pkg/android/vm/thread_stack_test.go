package vm

import "testing"

func TestGuestStackOrder(t *testing.T) {
	v := New()
	method := func(cls, name string) *Method { return &Method{Class: v.ResolveClass(cls), Name: name} }
	target := method("Ljava/lang/Thread;", "getStackTrace")
	target.Descriptor = "()[Ljava/lang/StackTraceElement;"
	target.Native = func(*VM, *Object, []Val) (Val, *Object) { return NullVal(), nil }
	target.initFastMeta()
	if !target.threadTrace {
		t.Fatal("stack trace call not recognized")
	}
	caller := method("Lexample/Caller;", "run")
	parent := method("Lexample/Parent;", "outer")
	for _, trace := range []Val{v.threadStack(target, caller, []dexCallFrame{{m: parent}}, nil), v.threadStack(target, nil, nil, []*Method{parent, caller})} {
		frames := trace.Ref.Refs()
		if len(frames) != 3 || v.GoString(frames[0].GetField("methodName").Ref) != "getStackTrace" || v.GoString(frames[1].GetField("declaringClass").Ref) != "example.Caller" || v.GoString(frames[2].GetField("methodName").Ref) != "outer" {
			t.Fatal("wrong guest stack")
		}
	}
}
