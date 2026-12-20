package rt

import (
	"crypto/rand"
	"encoding/binary"
	"math"
	mrand "math/rand"
	"sync"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	javaRandomClass        = "Ljava/util/Random;"
	secureRandomClass      = "Ljava/security/SecureRandom;"
	threadLocalRandomClass = "Ljava/util/concurrent/ThreadLocalRandom;"
	javaRandomField        = "_wasmanyRandom"

	javaRandomMultiplier uint64 = 0x5deece66d
	javaRandomMask       uint64 = (1 << 48) - 1
)

// javaRandomState implements the non-cryptographic java.util.Random sequence.
type javaRandomState struct {
	mu          sync.Mutex
	seed        uint64
	gaussian    float64
	hasGaussian bool
}

func newJavaRandomState(seed uint64) *javaRandomState {
	return &javaRandomState{seed: (seed ^ javaRandomMultiplier) & javaRandomMask}
}

func (r *javaRandomState) next(bits int32) uint32 {
	r.seed = (r.seed*javaRandomMultiplier + 11) & javaRandomMask
	return uint32(r.seed >> (48 - bits))
}

func javaRandomOf(o *vm.Object) *javaRandomState {
	if state, ok := o.Data.(*javaRandomState); ok {
		return state
	}
	if carrier := o.GetField(javaRandomField).Ref; carrier != nil {
		state, _ := carrier.Data.(*javaRandomState)
		return state
	}
	return nil
}

func secureRandomBits(v *vm.VM, bits int32) (uint32, *vm.Object) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, v.NewThrowable("Ljava/security/ProviderException;", "secure random source unavailable")
	}
	return binary.BigEndian.Uint32(b[:]) >> (32 - bits), nil
}

type randomBits func(int32) (uint32, *vm.Object)

func javaRandomDouble(next randomBits) (float64, *vm.Object) {
	high, exc := next(26)
	if exc != nil {
		return 0, exc
	}
	low, exc := next(27)
	return float64(uint64(high)<<27|uint64(low)) / (1 << 53), exc
}

func javaRandomGaussian(nextDouble func() (float64, *vm.Object)) (float64, float64, *vm.Object) {
	for {
		a, exc := nextDouble()
		if exc != nil {
			return 0, 0, exc
		}
		b, exc := nextDouble()
		if exc != nil {
			return 0, 0, exc
		}
		a = 2*a - 1
		b = 2*b - 1
		s := a*a + b*b
		if s >= 1 || s == 0 {
			continue
		}
		scale := math.Sqrt(-2 * math.Log(s) / s)
		return a * scale, b * scale, nil
	}
}

func registerJavaRandom(v *vm.VM) {
	base := v.RegisterHostClass(javaRandomClass, "Ljava/lang/Object;", "Ljava/io/Serializable;")
	secure := v.RegisterHostClass(secureRandomClass, javaRandomClass)
	threadLocal := v.ResolveClass(threadLocalRandomClass)
	isSecure := func(v *vm.VM, self *vm.Object) bool {
		return v.IsAssignableFrom(self.Class, secure)
	}
	bitsFor := func(v *vm.VM, self *vm.Object) randomBits {
		if isSecure(v, self) {
			return func(bits int32) (uint32, *vm.Object) { return secureRandomBits(v, bits) }
		}
		return func(bits int32) (uint32, *vm.Object) {
			value, exc := v.CallVirtual(self, "next", "(I)I", vm.IntVal(bits))
			return uint32(value.Int()), exc
		}
	}
	for _, desc := range []string{"()V", "(J)V"} {
		v.RegisterNative(javaRandomClass, "<init>", desc, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if isSecure(v, self) || self.Class == threadLocal {
				return vm.NullVal(), nil
			}
			var seed uint64
			if len(args) == 0 {
				seed = mrand.Uint64()
			} else {
				seed = uint64(args[0].Long())
			}
			state := newJavaRandomState(seed)
			if self.Class == base {
				self.Data = state
				return vm.NullVal(), nil
			}
			self.SetField(javaRandomField, vm.RefVal(v.NewObjectWithData(javaRandomClass, state)))
			return v.CallVirtual(self, "setSeed", "(J)V", vm.LongVal(int64(seed)))
		})
	}
	v.RegisterNative(javaRandomClass, "setSeed", "(J)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if isSecure(v, self) {
			return vm.NullVal(), nil
		}
		if self.Class == threadLocal {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "ThreadLocalRandom.setSeed")
		}
		state := javaRandomOf(self)
		if state == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Random is uninitialized")
		}
		state.mu.Lock()
		state.seed = (uint64(args[0].Long()) ^ javaRandomMultiplier) & javaRandomMask
		state.hasGaussian = false
		state.mu.Unlock()
		return vm.NullVal(), nil
	})
	v.RegisterNative(javaRandomClass, "next", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bits := args[0].Int()
		if bits < 1 || bits > 32 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Random.next bits must be in [1, 32]")
		}
		if isSecure(v, self) {
			n, exc := secureRandomBits(v, bits)
			return vm.IntVal(int32(n)), exc
		}
		if self.Class == threadLocal {
			return vm.IntVal(int32(mrand.Uint32() >> (32 - bits))), nil
		}
		state := javaRandomOf(self)
		if state == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Random is uninitialized")
		}
		state.mu.Lock()
		n := state.next(bits)
		state.mu.Unlock()
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative(javaRandomClass, "nextInt", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		n, exc := bitsFor(v, self)(32)
		return vm.IntVal(int32(n)), exc
	})
	v.RegisterNative(javaRandomClass, "nextInt", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bound := args[0].Int()
		if bound <= 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "bound must be positive")
		}
		next := bitsFor(v, self)
		for {
			bits, exc := next(31)
			if exc != nil {
				return vm.NullVal(), exc
			}
			if bound&(bound-1) == 0 {
				return vm.IntVal(int32(int64(bound) * int64(bits) >> 31)), nil
			}
			remainder := int32(bits) % bound
			if int32(bits)-remainder+(bound-1) >= 0 {
				return vm.IntVal(remainder), nil
			}
		}
	})
	v.RegisterNative(javaRandomClass, "nextLong", "()J", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		next := bitsFor(v, self)
		high, exc := next(32)
		if exc != nil {
			return vm.NullVal(), exc
		}
		low, exc := next(32)
		return vm.LongVal(int64(int32(high))<<32 + int64(int32(low))), exc
	})
	v.RegisterNative(javaRandomClass, "nextBoolean", "()Z", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		n, exc := bitsFor(v, self)(1)
		return vm.BoolVal(n != 0), exc
	})
	v.RegisterNative(javaRandomClass, "nextFloat", "()F", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		n, exc := bitsFor(v, self)(24)
		return vm.FloatVal(float32(n) / (1 << 24)), exc
	})
	v.RegisterNative(javaRandomClass, "nextDouble", "()D", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		n, exc := javaRandomDouble(bitsFor(v, self))
		return vm.DoubleVal(n), exc
	})
	v.RegisterNative(javaRandomClass, "nextGaussian", "()D", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		if isSecure(v, self) {
			next := bitsFor(v, self)
			n, _, exc := javaRandomGaussian(func() (float64, *vm.Object) {
				return javaRandomDouble(next)
			})
			return vm.DoubleVal(n), exc
		}
		if self.Class != base {
			n, _, exc := javaRandomGaussian(func() (float64, *vm.Object) {
				value, exc := v.CallVirtual(self, "nextDouble", "()D")
				return value.Double(), exc
			})
			return vm.DoubleVal(n), exc
		}
		state := javaRandomOf(self)
		if state == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Random is uninitialized")
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.hasGaussian {
			state.hasGaussian = false
			return vm.DoubleVal(state.gaussian), nil
		}
		n, cached, exc := javaRandomGaussian(func() (float64, *vm.Object) {
			return javaRandomDouble(func(bits int32) (uint32, *vm.Object) { return state.next(bits), nil })
		})
		state.gaussian, state.hasGaussian = cached, true
		return vm.DoubleVal(n), exc
	})
	v.RegisterNative(javaRandomClass, "nextBytes", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		if arr == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Random.nextBytes array")
		}
		if isSecure(v, self) {
			return fillSecureRandomBytes(v, arr.Bytes())
		}
		for b := arr.Bytes(); len(b) > 0; {
			value, exc := v.CallVirtual(self, "nextInt", "()I")
			if exc != nil {
				return vm.NullVal(), exc
			}
			n := uint32(value.Int())
			k := min(len(b), 4)
			for i := range b[:k] {
				b[i] = byte(n)
				n >>= 8
			}
			b = b[k:]
		}
		return vm.NullVal(), nil
	})

	v.RegisterNative(secureRandomClass, "getInstance", "", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(secureRandomClass)), nil
	})
	v.RegisterNative(secureRandomClass, "getInstanceStrong", "()Ljava/security/SecureRandom;", func(v *vm.VM, _ *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObject(secureRandomClass)), nil
	})
	v.RegisterNative(secureRandomClass, "nextBytes", "([B)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "SecureRandom.nextBytes array")
		}
		return fillSecureRandomBytes(v, args[0].Ref.Bytes())
	})
	v.RegisterNative(secureRandomClass, "setSeed", "([B)V", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "SecureRandom.setSeed array")
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(secureRandomClass, "generateSeed", "(I)[B", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := args[0].Int()
		if n < 0 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NegativeArraySizeException;", "negative SecureRandom seed size")
		}
		array := v.NewArray("[B", int(n))
		if _, exc := fillSecureRandomBytes(v, array.Bytes()); exc != nil {
			return vm.NullVal(), exc
		}
		return vm.RefVal(array), nil
	})
}

func fillSecureRandomBytes(v *vm.VM, b []byte) (vm.Val, *vm.Object) {
	if _, err := rand.Read(b); err != nil {
		return vm.NullVal(), v.NewThrowable("Ljava/security/ProviderException;", "secure random source unavailable")
	}
	return vm.NullVal(), nil
}
