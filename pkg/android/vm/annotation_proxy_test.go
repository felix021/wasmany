package vm

import (
	"fmt"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
)

func TestAnnotationProxyReuse(t *testing.T) {
	v := New()
	v.RegisterHostClass("Ljava/lang/Object;", "")
	snap := v.classSnap.Load()
	ann := dex.Annotation{Type: "Lsample/Marker;"}
	first := v.NewAnnotationObject(ann)
	for i := 0; i < 50; i++ {
		next := v.NewAnnotationObject(ann)
		if next == first || next.Class != first.Class || !next.Class.IsAnnotationProxy || len(next.Class.Interfaces) != 2 {
			t.Fatalf("proxy class should be shared without duplicating interfaces: %v", next.Class.Interfaces)
		}
	}
	if v.classSnap.Load() != snap || !v.HasClass(first.Class.Descriptor) || v.ResolveClass(first.Class.Descriptor) != first.Class {
		t.Fatal("proxy must be discoverable without rebuilding the DEX class table")
	}
}

func BenchmarkAnnotationProxyLargeDex(b *testing.B) {
	v := New()
	for i := 0; i < 51000; i++ {
		name := fmt.Sprintf("Lsample/Item%d;", i)
		v.Classes[name] = &Class{Descriptor: name}
	}
	v.publishClassSnapshotLocked()
	ann := dex.Annotation{Type: "Lsample/Marker;"}
	v.NewAnnotationObject(ann)
	b.ReportAllocs()
	for b.Loop() {
		v.NewAnnotationObject(ann)
	}
}

func TestIncrementalClassRegistration(t *testing.T) {
	v := New()
	v.RegisterHostClass("LSample;", "Ljava/lang/Object;")
	v.publishClassSnapshotLocked()
	snap := v.classSnap.Load()
	base := v.ResolveClass("LSample;")
	child := v.RegisterHostClass("LChild;", "LSample;")
	v.RegisterNative("LLate;", "run", "()V", func(*VM, *Object, []Val) (Val, *Object) { return IntVal(1), nil })
	if v.classSnap.Load() != snap {
		t.Fatal("incremental registration rebuilt the full class index")
	}
	if !v.HasClass("LLate;") || v.ResolveClass("LLate;").Methods["run()V"] == nil || v.ResolveClass("LChild;") != child || child.Super != base {
		t.Fatal("incremental class lookup failed")
	}
	v.RegisterHostClass("LSample;", "LParent;")
	if c := v.ResolveClass("LSample;"); c != base || c.Super == nil || c.Super.Descriptor != "LParent;" {
		t.Fatal("stale cached superclass")
	}
}
