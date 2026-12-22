package vm

import (
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
)

func TestClassScopeIsolatesSameDescriptorWithoutSnapshotRebuild(t *testing.T) {
	v := New()
	defer v.Close()

	// Seed baseline global snapshot.
	v.RegisterHostInterface("Ltest/Contract;")
	v.LoadDex(&dex.File{
		Name: "base.dex",
		Classes: []*dex.ClassDef{
			{
				Descriptor: "Ltest/AppOnly;",
				SuperClass: "Ljava/lang/Object;",
			},
		},
	})
	snapBefore := v.classSnap.Load()
	if snapBefore == nil {
		t.Fatal("expected initial class snapshot")
	}

	loaderA := v.NewObject("Ljava/lang/Object;")
	loaderB := v.NewObject("Ljava/lang/Object;")
	scopeA := NewClassScope(loaderA, nil, true, false)
	scopeB := NewClassScope(loaderB, nil, true, false)

	makePluginDex := func(name string, tag int64) *dex.File {
		return &dex.File{
			Name: name,
			Classes: []*dex.ClassDef{
				{
					Descriptor: "Ltest/Plugin;",
					SuperClass: "Ljava/lang/Object;",
					Interfaces: []string{"Ltest/Contract;"},
					StaticFields: []dex.EncodedField{
						{
							ID:          dex.FieldID{Class: "Ltest/Plugin;", Name: "TAG", Type: "I"},
							AccessFlags: dex.AccPublic | dex.AccStatic,
							StaticVal:   tag,
						},
					},
				},
			},
		}
	}

	loadedA := v.LoadDexInScope(scopeA, []*dex.File{makePluginDex("a.dex", 11)}, true)
	loadedB := v.LoadDexInScope(scopeB, []*dex.File{makePluginDex("b.dex", 22)}, true)
	if len(loadedA) != 1 || len(loadedB) != 1 {
		t.Fatalf("loaded counts = %d, %d", len(loadedA), len(loadedB))
	}
	if v.classSnap.Load() != snapBefore {
		t.Fatal("child ClassScope load rebuilt global class snapshot")
	}
	if v.FindDefinedClass("Ltest/Plugin;") != nil {
		t.Fatal("scoped class leaked into bootstrap/app namespace")
	}

	clsA := v.ResolveClassInScope(scopeA, "Ltest/Plugin;")
	clsB := v.ResolveClassInScope(scopeB, "Ltest/Plugin;")
	if clsA == clsB {
		t.Fatal("sibling scopes resolved identical *Class pointer")
	}
	if clsA.LoaderObject() != loaderA || clsB.LoaderObject() != loaderB {
		t.Fatal("wrong class loader association")
	}
	if v.ClassObject(clsA) == v.ClassObject(clsB) {
		t.Fatal("sibling scopes shared java.lang.Class mirror")
	}
	if v.IsAssignableFrom(clsA, clsB) || v.IsAssignableFrom(clsB, clsA) {
		t.Fatal("distinct loader classes with same descriptor treated as assignable")
	}
	contract := v.ResolveClass("Ltest/Contract;")
	if !v.IsAssignableFrom(clsA, contract) || !v.IsAssignableFrom(clsB, contract) {
		t.Fatal("scoped classes lost shared parent interface assignability")
	}

	arrA := v.ResolveClassInScope(scopeA, "[Ltest/Plugin;")
	arrB := v.ResolveClassInScope(scopeB, "[Ltest/Plugin;")
	objArr := v.ResolveClass("[Ljava/lang/Object;")
	if arrA == arrB || v.IsAssignableFrom(arrA, arrB) {
		t.Fatal("scoped array types collided across loaders")
	}
	if !v.IsAssignableFrom(arrA, objArr) {
		t.Fatal("scoped array must be assignable to Object[]")
	}
	// Shared bootstrap array types must stay identical across scopes.
	if v.ResolveClassInScope(scopeA, "[Ljava/lang/String;") != v.ResolveClass("[Ljava/lang/String;") {
		t.Fatal("bootstrap String[] duplicated in child scope")
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			v.LockGIL()
			defer v.UnlockGIL()
			if got := v.GetStaticFieldOfClass(clsA, "TAG").Int(); got != 11 {
				t.Errorf("clsA TAG = %d, want 11", got)
			}
		}()
		go func() {
			defer wg.Done()
			v.LockGIL()
			defer v.UnlockGIL()
			if got := v.GetStaticFieldOfClass(clsB, "TAG").Int(); got != 22 {
				t.Errorf("clsB TAG = %d, want 22", got)
			}
		}()
	}
	wg.Wait()
}

func TestClassScopeClaimGlobalPlaceholderInvalidatesCaches(t *testing.T) {
	v := New()
	defer v.Close()

	// Resolve an optional class globally before any child ClassLoader defines it.
	// This creates a stub and populates both classSnap and clsPtrCache.
	stub := v.ResolveClass("Ltest/LatePlugin;")
	v.mu.Lock()
	v.publishClassSnapshotLocked()
	v.mu.Unlock()
	if got := v.ResolveClass("Ltest/LatePlugin;"); got != stub {
		t.Fatalf("expected cached global stub, got %p vs %p", got, stub)
	}

	// Claim the placeholder into an isolated ClassLoader scope.
	loader := v.NewObject("Ljava/lang/Object;")
	scope := NewClassScope(loader, nil, true, false)
	v.LoadDexInScope(scope, []*dex.File{{
		Name: "late.dex",
		Classes: []*dex.ClassDef{{
			Descriptor: "Ltest/LatePlugin;",
			SuperClass: "Ljava/lang/Object;",
		}},
	}}, false)

	scopedCls := v.ResolveClassInScope(scope, "Ltest/LatePlugin;")
	if scopedCls == nil || scopedCls.IsStub || scopedCls.Scope != scope {
		t.Fatalf("expected real scoped class, got %+v", scopedCls)
	}
	// Global ResolveClass must no longer return the private scoped *Class via clsPtrCache/classSnap.
	globalAfter := v.ResolveClass("Ltest/LatePlugin;")
	if globalAfter == scopedCls {
		t.Fatal("global ResolveClass returned private scoped *Class after claimGlobalPlaceholder")
	}
	if globalAfter.Scope != nil {
		t.Fatalf("global ResolveClass returned non-nil Scope: %+v", globalAfter.Scope)
	}
}
