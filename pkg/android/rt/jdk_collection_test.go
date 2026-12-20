package rt

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func callCollectionInterface(v *vm.VM, receiver *vm.Object, name, desc string, args ...vm.Val) (vm.Val, *vm.Object) {
	params, ret := vm.ParseMethodParams(desc)
	inputs := uint16(len(args) + 1)
	regs := uint16(1)
	for i := uint16(1); i < inputs; i++ {
		regs |= (i + 1) << (4 * i)
	}
	invoke := (inputs << 12) | 0x72
	file := &dex.File{Methods: []dex.MethodID{{Class: "Ljava/util/Collection;", Name: name, Descriptor: desc}}}
	method := &vm.Method{
		Class: receiver.Class, Name: "callCollection", Descriptor: desc, Params: params, ReturnType: ret, Dex: file,
		Code: &dex.CodeItem{RegistersSize: inputs + 1, InsSize: inputs, Insns: []uint16{
			invoke, 0, regs, 0x000a, 0x000f,
		}},
	}
	return v.ExecMethod(method, receiver, args)
}

func TestCollectionInterfaceUsesAbstractSequentialListSize(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	const size = "()I"
	const cls = "Ltest/SequentialList;"
	const throwing = "Ltest/ThrowingSequentialList;"
	v.LoadDex(&dex.File{Classes: []*dex.ClassDef{
		{Descriptor: cls, SuperClass: "Ljava/util/AbstractSequentialList;", VirtualMethods: []dex.EncodedMethod{{
			ID:   dex.MethodID{Class: cls, Name: "size", Descriptor: size, Proto: dex.Proto{ReturnType: "I"}},
			Code: &dex.CodeItem{RegistersSize: 1, InsSize: 1, Insns: []uint16{0x0012, 0x000f}}, // const/4 v0, 0; return v0
		}}},
		{Descriptor: throwing, SuperClass: "Ljava/util/AbstractSequentialList;", VirtualMethods: []dex.EncodedMethod{{
			ID:   dex.MethodID{Class: throwing, Name: "size", Descriptor: size, Proto: dex.Proto{ReturnType: "I"}},
			Code: &dex.CodeItem{RegistersSize: 1, InsSize: 1, Insns: []uint16{0x0012, 0x0027}}, // const/4 v0, 0; throw v0
		}}},
	}})
	if value, exc := callCollectionInterface(v, v.NewObject(cls), "isEmpty", "()Z"); exc != nil || !value.Bool() {
		t.Errorf("empty sequential list returned %v, exception %v", value, exc)
	}
	if _, exc := callCollectionInterface(v, v.NewObject(throwing), "isEmpty", "()Z"); exc == nil || exc.Class.Descriptor != "Ljava/lang/NullPointerException;" {
		t.Errorf("isEmpty should propagate size() exception, got %v", exc)
	}
}

func TestCollectionRemoveIfUsesTreeSetIterator(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	set := v.NewObject(treeSetClass)
	v.CallVirtual(set, "<init>", "()V")
	for _, s := range []string{"b", "a", "c"} {
		v.CallVirtual(set, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString(s)))
	}
	const pred = "Ltest/Predicate;"
	v.RegisterHostClass(pred, "Ljava/lang/Object;", "Ljava/util/function/Predicate;")
	v.RegisterNative(pred, "test", "(Ljava/lang/Object;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(v.GoString(args[0].Ref) != "b"), nil
	})
	changed, exc := callCollectionInterface(v, set, "removeIf", "(Ljava/util/function/Predicate;)Z", vm.RefVal(v.NewObject(pred)))
	items := e.ReadJavaList(set)
	got := make([]string, len(items))
	for i, item := range items {
		got[i] = v.GoString(item)
	}
	if exc != nil || !changed.Bool() || !slices.Equal(got, []string{"b"}) {
		t.Fatalf("removeIf: changed=%v set=%v exception=%v", changed, got, exc)
	}
}

func TestCollectionCopiesDescendingTreeSet(t *testing.T) {
	v, e := newTestAndroidEnv(t)
	set := v.NewObject(treeSetClass)
	v.CallVirtual(set, "<init>", "()V")
	items := v.NewArray("[Ljava/lang/Object;", 3)
	items.Refs()[0], items.Refs()[1], items.Refs()[2] = v.NewString("a"), v.NewString("c"), v.NewString("b")
	const addAll = "(Ljava/util/Collection;[Ljava/lang/Object;)Z"
	for _, want := range []bool{true, false} {
		changed, exc := v.CallStatic("Ljava/util/Collections;", "addAll", addAll, vm.RefVal(set), vm.RefVal(items))
		if exc != nil || changed.Bool() != want {
			t.Fatalf("Collections.addAll returned %v with exception %v, want %t", changed, exc, want)
		}
	}
	view, exc := v.CallVirtual(set, "descendingSet", "()Ljava/util/NavigableSet;")
	if exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	list := v.NewObject("Ljava/util/ArrayList;")
	if _, exc := v.CallVirtual(list, "<init>", "(Ljava/util/Collection;)V", view); exc != nil {
		t.Fatal(v.FormatException(exc))
	}
	expected := []*vm.Object{items.Refs()[1], items.Refs()[2], items.Refs()[0]}
	if got := e.ReadJavaList(list); !slices.Equal(got, expected) {
		t.Fatalf("ArrayList copied %v from descending TreeSet, want %v", got, expected)
	}
}
