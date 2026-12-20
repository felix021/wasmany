package rt

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func callTestRandom(t *testing.T, v *vm.VM, o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
	t.Helper()
	value, exc := v.CallVirtual(o, name, desc, args...)
	if exc != nil {
		t.Fatalf("%s%s: %s", name, desc, v.FormatException(exc))
	}
	return value
}

func TestJavaRandomSequence(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	o := v.NewObject(javaRandomClass)
	// Produced by java.util.Random on the local JDK from the same method order.
	for i, vct := range []struct {
		seed                          int64
		first, power, arbitrary, last int32
		long                          int64
		boolean                       bool
		floatBits                     uint32
		doubleBits                    uint64
		bytes                         string
		gaussian, cached              float64
	}{
		{0, -1155484576, 13, 516548029, 1654374947, -7261648964369397258, false, 0x3f0ce970, 0x3fbdf425263e2e88, "6da712c82bcd4d554bf0b5", 0.04149657813263134, 0.1772479500434377},
		{-876543210987654321, 1957001213, 8, 365839423, 1375805406, 1037215037808332861, true, 0x3e4e4ba0, 0x3fe85af0391a4fd9, "4344395561ee27baa2d03d", -1.0209087220772806, -0.7018592689378925},
	} {
		name := "<init>"
		if i != 0 {
			name = "setSeed"
		}
		callTestRandom(t, v, o, name, "(J)V", vm.LongVal(vct.seed))
		call := func(name, desc string, args ...vm.Val) vm.Val {
			t.Helper()
			return callTestRandom(t, v, o, name, desc, args...)
		}
		if x := call("nextInt", "()I").Int(); x != vct.first {
			t.Errorf("seed %d nextInt = %d, want %d", vct.seed, x, vct.first)
		}
		if x := call("nextInt", "(I)I", vm.IntVal(16)).Int(); x != vct.power {
			t.Errorf("seed %d power-of-two bound = %d, want %d", vct.seed, x, vct.power)
		}
		if x := call("nextInt", "(I)I", vm.IntVal(1073741825)).Int(); x != vct.arbitrary {
			t.Errorf("seed %d arbitrary bound = %d, want %d", vct.seed, x, vct.arbitrary)
		}
		if x := call("nextLong", "()J").Long(); x != vct.long {
			t.Errorf("seed %d nextLong = %d, want %d", vct.seed, x, vct.long)
		}
		if x := call("nextBoolean", "()Z").Bool(); x != vct.boolean {
			t.Errorf("seed %d nextBoolean = %t, want %t", vct.seed, x, vct.boolean)
		}
		if x := math.Float32bits(call("nextFloat", "()F").Float()); x != vct.floatBits {
			t.Errorf("seed %d nextFloat bits = %08x, want %08x", vct.seed, x, vct.floatBits)
		}
		if x := math.Float64bits(call("nextDouble", "()D").Double()); x != vct.doubleBits {
			t.Errorf("seed %d nextDouble bits = %016x, want %016x", vct.seed, x, vct.doubleBits)
		}
		arr := v.NewArray("[B", 11)
		call("nextBytes", "([B)V", vm.RefVal(arr))
		if got := hex.EncodeToString(arr.Bytes()); got != vct.bytes {
			t.Errorf("seed %d bytes = %s, want %s", vct.seed, got, vct.bytes)
		}
		if x := call("nextInt", "()I").Int(); x != vct.last {
			t.Errorf("seed %d nextInt after bytes = %d, want %d", vct.seed, x, vct.last)
		}
		for _, want := range []float64{vct.gaussian, vct.cached} {
			if got := call("nextGaussian", "()D").Double(); math.Abs(got-want) > 1e-15 {
				t.Errorf("seed %d nextGaussian = %.17g, want %.17g", vct.seed, got, want)
			}
		}
	}
}

func TestJavaRandomInstanceAndArgumentBehavior(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	a := v.NewObject(javaRandomClass)
	b := v.NewObject(javaRandomClass)
	callTestRandom(t, v, a, "<init>", "(J)V", vm.LongVal(42))
	callTestRandom(t, v, b, "<init>", "(J)V", vm.LongVal(42))
	for _, invalid := range []int32{0, -5} {
		_, exc := v.CallVirtual(a, "nextInt", "(I)I", vm.IntVal(invalid))
		if exc == nil || exc.Class.Descriptor != "Ljava/lang/IllegalArgumentException;" {
			t.Fatalf("nextInt(%d) exception = %v", invalid, exc)
		}
	}
	_, exc := v.CallVirtual(a, "nextBytes", "([B)V", vm.NullVal())
	if exc == nil || exc.Class.Descriptor != "Ljava/lang/NullPointerException;" {
		t.Fatalf("nextBytes(null) exception = %v", exc)
	}
	for range 5 {
		x := callTestRandom(t, v, a, "nextLong", "()J").Long()
		y := callTestRandom(t, v, b, "nextLong", "()J").Long()
		if x != y {
			t.Fatalf("independent instances diverged: %d versus %d", x, y)
		}
	}
	first := callTestRandom(t, v, a, "nextGaussian", "()D").Double()
	callTestRandom(t, v, a, "setSeed", "(J)V", vm.LongVal(42))
	callTestRandom(t, v, b, "setSeed", "(J)V", vm.LongVal(42))
	if x, y := callTestRandom(t, v, a, "nextGaussian", "()D").Double(),
		callTestRandom(t, v, b, "nextGaussian", "()D").Double(); x != y || x == first {
		t.Fatal("setSeed did not reset Gaussian cache")
	}
}

func TestJavaRandomActivityStateRoundTrip(t *testing.T) {
	v, env := newTestAndroidEnv(t)
	o := v.NewObject(javaRandomClass)
	callTestRandom(t, v, o, "<init>", "(J)V", vm.LongVal(99))
	callTestRandom(t, v, o, "nextGaussian", "()D")
	saver := &activityStateCodec{e: env, active: make(map[*vm.Object]bool)}
	saved, err := saver.save(vm.RefVal(o), 0)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var decoded activityStateValue
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	restorer := &activityStateCodec{e: env}
	restored, err := restorer.restore(decoded, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := callTestRandom(t, v, restored.Ref, "nextGaussian", "()D").Double(),
		callTestRandom(t, v, o, "nextGaussian", "()D").Double(); got != want {
		t.Fatalf("restored Gaussian = %g, want %g", got, want)
	}
	if got, want := callTestRandom(t, v, restored.Ref, "nextLong", "()J").Long(),
		callTestRandom(t, v, o, "nextLong", "()J").Long(); got != want {
		t.Fatalf("restored nextLong = %d, want %d", got, want)
	}
	legacy, err := restorer.restore(activityStateValue{Type: "random"}, 0)
	if err != nil || legacy.Ref.Class.Descriptor != javaRandomClass {
		t.Fatalf("legacy Random restore: %v, %v", legacy, err)
	}
	callTestRandom(t, v, legacy.Ref, "nextInt", "()I")
	if _, err := restorer.restore(activityStateValue{Type: "random-state", Number: 1 << 48}, 0); err == nil {
		t.Fatal("accepted an out-of-range Random state")
	}
}

func TestSecureRandomRetainsSecureSource(t *testing.T) {
	v, _ := newTestAndroidEnv(t)
	v.RegisterHostClass("Ltest/SecureSubclass;", secureRandomClass)
	for _, class := range []string{secureRandomClass, "Ltest/SecureSubclass;"} {
		obj := v.NewObject(class)
		callTestRandom(t, v, obj, "<init>", "([B)V", vm.RefVal(v.NewByteArray([]byte{1, 2, 3})))
		var samples [2][48]byte
		for i := range samples {
			callTestRandom(t, v, obj, "setSeed", "(J)V", vm.LongVal(0))
			callTestRandom(t, v, obj, "setSeed", "([B)V", vm.RefVal(v.NewByteArray([]byte{4, 5, 6})))
			for j := 0; j < 24; j += 8 {
				value := callTestRandom(t, v, obj, "nextLong", "()J").Long()
				for k := range 8 {
					samples[i][j+k] = byte(uint64(value) >> (8 * k))
				}
			}
			buf := v.NewArray("[B", 24)
			callTestRandom(t, v, obj, "nextBytes", "([B)V", vm.RefVal(buf))
			copy(samples[i][24:], buf.Bytes())
		}
		if bytes.Equal(samples[0][:24], samples[1][:24]) || bytes.Equal(samples[0][24:], samples[1][24:]) {
			t.Errorf("%s repeated output after identical supplemental seeds", class)
		}
		if javaRandomOf(obj) != nil {
			t.Errorf("%s acquired ordinary Random state", class)
		}
	}
}
