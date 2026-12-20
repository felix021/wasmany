package rt

import (
	"os"
	"testing"
)

// Compile testdata/InitFailureProbe.java with javac --release 8 and Android
// SDK d8, then point WASMANY_INITSTATE_DEX at the resulting classes.dex.
func TestSDKClassInitializationFailure(t *testing.T) {
	name := os.Getenv("WASMANY_INITSTATE_DEX")
	if name == "" {
		t.Skip("set WASMANY_INITSTATE_DEX")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, slow := range []bool{false, true} {
		mode := "fast"
		if slow {
			mode = "slow"
		}
		t.Run(mode, func(t *testing.T) {
			v, env := newTestAndroidEnv(t)
			v.TraceMethods = slow
			v.LogFunc = func(string) {}
			if env.LoadDynamicDexBytes("init-failure.dex", data) == 0 {
				t.Fatal("could not register the SDK DEX")
			}
			const probe = "Lorg/example/initstate/InitFailureProbe;"
			result, exc := v.CallStatic(probe, "run", "()I")
			if exc != nil || result.Int() != 42 {
				t.Fatalf("initialization sample returned %d, exception %s", result.Int(), v.FormatException(exc))
			}
		})
	}
}
