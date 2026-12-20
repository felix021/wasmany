package rt

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestClassLookupRejectsPlaceholders(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	stub := v.ResolveClass("Lorg/example/loader/Absent;")
	array := v.ResolveClass("[Lorg/example/loader/Absent;")
	if !stub.IsStub || !array.IsStub {
		t.Fatal("setup did not create interpreter placeholders")
	}
	loader, _ := v.CallStatic(javaClassLoader, "getSystemClassLoader", "()"+javaClassLoader)
	for _, name := range []string{"org.example.loader.Absent", "[Lorg.example.loader.Absent;",
		"[V", "int", "java/lang/String", "Ljava/lang/String;"} {
		arg := vm.RefVal(v.NewString(name))
		_, exc := v.CallStatic(javaClass, "forName", javaClassLookupDesc, arg)
		if exc == nil || exc.Class.Descriptor != "Ljava/lang/ClassNotFoundException;" {
			t.Errorf("Class.forName(%q) returned exception %v", name, exc)
		}
		_, exc = v.CallVirtual(loader.Ref, "loadClass", javaClassLookupDesc, arg)
		if exc == nil || exc.Class.Descriptor != "Ljava/lang/ClassNotFoundException;" {
			t.Errorf("ClassLoader.loadClass(%q) returned exception %v", name, exc)
		}
	}
	dexFile := v.NewObject("Ldalvik/system/DexFile;")
	const loadDexClass = "(Ljava/lang/String;Ljava/lang/ClassLoader;)Ljava/lang/Class;"
	value, exc := v.CallVirtual(dexFile, "loadClass", loadDexClass, vm.RefVal(v.NewString("org.example.loader.OtherMissing")), loader)
	if exc != nil || value.Ref != nil || v.Classes["Lorg/example/loader/OtherMissing;"] != nil {
		t.Fatalf("DexFile.loadClass created a missing type: %v, %v", value, exc)
	}

	for _, name := range []string{"[I", "[[Ljava.lang.String;"} {
		value, exc := v.CallStatic(javaClass, "forName", javaClassLookupDesc, vm.RefVal(v.NewString(name)))
		if exc != nil || value.Ref == nil {
			t.Fatalf("valid array %q rejected: %v, %v", name, value, exc)
		}
	}
	v.RegisterHostClass("Lorg/example/loader/Absent;", "Ljava/lang/Object;")
	value, exc = v.CallStatic(javaClass, "forName", javaClassLookupDesc, vm.RefVal(v.NewString("org.example.loader.Absent")))
	if exc != nil || value.Ref == nil || value.Ref.Data != stub {
		t.Fatalf("explicit registration did not upgrade the placeholder: %v, %v", value, exc)
	}
}

// Compile testdata/LoaderProbe.java and testdata/DynamicTarget.java separately
// using javac --release 8 and Android SDK d8. Point the environment variables
// at their respective classes.dex outputs.
func TestSDKClassLookupAndDynamicDex(t *testing.T) {
	driverPath := os.Getenv("WASMANY_LOADER_PROBE_DEX")
	payloadPath := os.Getenv("WASMANY_LOADER_PAYLOAD_DEX")
	if driverPath == "" || payloadPath == "" {
		t.Skip("set WASMANY_LOADER_PROBE_DEX and WASMANY_LOADER_PAYLOAD_DEX")
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	v, env := newTestAndroidEnv(t)
	if n := env.LoadDynamicDexBytes("loader-probe.dex", read(driverPath)); n == 0 {
		t.Fatal("failed to load SDK driver")
	}
	if result, exc := v.CallStatic("Lorg/example/loader/LoaderProbe;", "run", "()I"); exc != nil || result.Int() != 42 {
		t.Fatalf("SDK class lookup returned %d, exception %s", result.Int(), v.FormatException(exc))
	}

	const name = "org.example.loader.DynamicTarget"
	const desc = "Lorg/example/loader/DynamicTarget;"
	stub := v.ResolveClass(desc)
	className := vm.RefVal(v.NewString(name))
	if _, exc := v.CallStatic(javaClass, "forName", javaClassLookupDesc, className); exc == nil || exc.Class.Descriptor != "Ljava/lang/ClassNotFoundException;" {
		t.Fatalf("dynamic target appeared before registration: %v", exc)
	}
	payload := read(payloadPath)
	buffer := nioTestStatic(t, v, nioByteClass, "wrap", "([BII)"+nioByteClass,
		vm.RefVal(v.NewByteArray(append([]byte("prefix"), payload...))), vm.IntVal(6), vm.IntVal(int32(len(payload))))
	loader := vm.RefVal(v.NewObject("Ldalvik/system/InMemoryDexClassLoader;"))
	nioTestCall(t, v, loader, "<init>", "("+nioByteClass+javaClassLoader+")V", buffer, vm.NullVal())
	target := nioTestCall(t, v, loader, "loadClass", javaClassLookupDesc, className)
	if target.Ref.Data != stub || stub.IsStub {
		t.Fatal("dynamic registration did not upgrade the placeholder in place")
	}
	params := v.NewArray("[Ljava/lang/Class;", 1)
	params.Refs()[0] = v.ClassObject(v.ResolveClass("I"))
	ctor := nioTestCall(t, v, target, "getConstructor", "([Ljava/lang/Class;)Ljava/lang/reflect/Constructor;", vm.RefVal(params))
	args := v.NewArray("[Ljava/lang/Object;", 1)
	args.Refs()[0] = vm.BoxValue(v, "I", vm.IntVal(42))
	obj := nioTestCall(t, v, ctor, "newInstance", "([Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(args))
	if value := nioTestCall(t, v, obj, "value", "()I").Int(); value != 42 {
		t.Fatalf("loaded constructor produced %d", value)
	}
	dex := loader.Ref.GetField("pathList").Ref.GetField("dexElements").Ref.Refs()[0].GetField("dexFile").Ref
	const loadDexClass = "(Ljava/lang/String;Ljava/lang/ClassLoader;)Ljava/lang/Class;"
	if got := nioTestCall(t, v, vm.RefVal(dex), "loadClass", loadDexClass, className, loader); got.Ref != target.Ref {
		t.Fatalf("DexFile returned %v, want %v", got, target)
	}
	other := vm.RefVal(v.NewString("org.example.loader.LoaderProbe"))
	if got := nioTestCall(t, v, vm.RefVal(dex), "loadClass", loadDexClass, other, loader); got.Ref != nil {
		t.Fatalf("DexFile returned a class from a different file: %v", got)
	}
}
