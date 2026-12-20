package vm

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
)

func TestFailingClassDoesNotPublishStaticCell(t *testing.T) {
	v := New()
	defer v.Close()
	const name = "Ltest/BrokenClass;"
	cls := v.RegisterHostClass(name, "Ljava/lang/Object;")
	cls.InitState = 0
	v.RegisterStaticField(name, "value", "I", IntVal(0))
	file := &dex.File{Fields: []dex.FieldID{{Class: name, Name: "value", Type: "I"}}}
	var field resolvedField
	calls := 0
	v.RegisterNative(name, "<clinit>", "()V", func(v *VM, _ *Object, _ []Val) (Val, *Object) {
		calls++
		cell, exc := v.resolveDexStaticField(file, 0, &field)
		if exc != nil || cell == nil {
			t.Errorf("reentrant field resolution: %v, %v", cell, exc)
		} else {
			*cell = IntVal(42)
		}
		if field.staticCell != nil {
			t.Error("initializer published a cache entry before succeeding")
		}
		return NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "broken")
	})
	if exc := v.EnsureInit(cls); exc == nil || exc.Class.Descriptor != "Ljava/lang/ExceptionInInitializerError;" {
		t.Fatalf("first initializer exception = %v", exc)
	}
	if _, exc := v.resolveDexStaticField(file, 0, &field); exc == nil || exc.Class.Descriptor != "Ljava/lang/NoClassDefFoundError;" {
		t.Fatalf("access after failed initializer = %v", exc)
	}
	if field.staticCell != nil || calls != 1 {
		t.Fatalf("failed class cached a field or ran again: field=%v initializations=%d", field.staticCell, calls)
	}
}

func TestClassInitializationWaitsWithoutVMGlobalLock(t *testing.T) {
	v := New()
	defer v.Close()
	const name = "Ltest/WaitForInit;"
	cls := v.RegisterHostClass(name, "Ljava/lang/Object;")
	cls.InitState = 0
	enter := make(chan struct{})
	release := make(chan struct{})
	v.RegisterNative(name, "<clinit>", "()V", func(v *VM, _ *Object, _ []Val) (Val, *Object) {
		if exc := v.EnsureInit(cls); exc != nil {
			t.Errorf("initializer reentry: %v", exc)
		}
		v.YieldGIL(func() {
			close(enter)
			<-release
		})
		return NullVal(), v.NewThrowable("Ljava/lang/LinkageError;", "broken")
	})
	first := make(chan *Object, 1)
	go func() {
		v.LockGIL()
		defer v.UnlockGIL()
		first <- v.EnsureInit(cls)
	}()
	<-enter
	waiting := make(chan struct{})
	second := make(chan *Object, 1)
	go func() {
		v.LockGIL()
		defer v.UnlockGIL()
		close(waiting)
		second <- v.EnsureInit(cls)
	}()
	<-waiting
	v.LockGIL() // the second thread must reach EnsureInit and yield the GIL
	select {
	case exc := <-second:
		v.UnlockGIL()
		close(release)
		<-first
		t.Fatalf("thread entered a class still being initialized: %v", exc)
	default:
		v.UnlockGIL()
	}
	close(release)
	if exc := <-first; exc == nil || exc.Class.Descriptor != "Ljava/lang/LinkageError;" {
		t.Errorf("first Error was not preserved: %v", exc)
	}
	if exc := <-second; exc == nil || exc.Class.Descriptor != "Ljava/lang/NoClassDefFoundError;" {
		t.Errorf("waiting thread exception = %v", exc)
	}
}

func TestClassInitializationPanicCompletesWaitRecord(t *testing.T) {
	v := New()
	defer v.Close()
	const name = "Ltest/PanicInInit;"
	cls := v.RegisterHostClass(name, "Ljava/lang/Object;")
	cls.InitState = 0
	v.RegisterNative(name, "<clinit>", "()V", func(*VM, *Object, []Val) (Val, *Object) {
		panic("host panic")
	})
	func() {
		defer func() {
			if got := recover(); got != "host panic" {
				t.Errorf("initializer panic = %v", got)
			}
		}()
		v.EnsureInit(cls)
	}()
	if exc := v.EnsureInit(cls); exc == nil || exc.Class.Descriptor != "Ljava/lang/NoClassDefFoundError;" {
		t.Fatalf("access after initializer panic = %v", exc)
	}
}
