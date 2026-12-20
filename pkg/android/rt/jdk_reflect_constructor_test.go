package rt

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

// Compile testdata/ReflectConstructors.java with javac and Android SDK d8,
// then set WASMANY_REFLECT_CONSTRUCTORS_DEX to the resulting classes.dex.
func TestSDKReflectConstructors(t *testing.T) {
	name := os.Getenv("WASMANY_REFLECT_CONSTRUCTORS_DEX")
	if name == "" {
		t.Skip("set WASMANY_REFLECT_CONSTRUCTORS_DEX")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := dex.Parse("classes.dex", data)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	_ = NewEnv(v, NewVFS(t.TempDir()))
	v.LoadDex(f)
	if result, exc := v.CallStatic("Lorg/example/reflect/ReflectConstructors;", "run", "()I"); exc != nil || result.Int() != 42 {
		t.Fatalf("reflection sample result=%d, exception=%s", result.Int(), v.FormatException(exc))
	}
}
