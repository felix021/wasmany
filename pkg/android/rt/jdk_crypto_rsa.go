package rt

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"math/big"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

type rsaKeyObj struct {
	pub  *rsa.PublicKey
	priv *rsa.PrivateKey
	der  []byte
}

func bigIntOf(o *vm.Object) *big.Int {
	if o == nil {
		return big.NewInt(0)
	}
	if bi, ok := o.Data.(*big.Int); ok && bi != nil {
		return bi
	}
	if b, ok := o.Data.([]byte); ok {
		return new(big.Int).SetBytes(b)
	}
	return big.NewInt(0)
}

func newBigIntObj(v *vm.VM, bi *big.Int) *vm.Object {
	if bi == nil {
		bi = big.NewInt(0)
	}
	return v.NewObjectWithData("Ljava/math/BigInteger;", new(big.Int).Set(bi))
}

func (e *Env) registerRSACryptoAndBigInteger() {
	v := e.VM

	// ==================== java.math.BigInteger (full math/big implementation) ====================
	v.RegisterHostClass("Ljava/math/BigInteger;", "Ljava/lang/Number;")
	v.RegisterStaticField("Ljava/math/BigInteger;", "ZERO", "Ljava/math/BigInteger;", vm.RefVal(newBigIntObj(v, big.NewInt(0))))
	v.RegisterStaticField("Ljava/math/BigInteger;", "ONE", "Ljava/math/BigInteger;", vm.RefVal(newBigIntObj(v, big.NewInt(1))))
	v.RegisterStaticField("Ljava/math/BigInteger;", "TEN", "Ljava/math/BigInteger;", vm.RefVal(newBigIntObj(v, big.NewInt(10))))

	v.RegisterNative("Ljava/math/BigInteger;", "<init>", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		signum := args[0].Int()
		var bi *big.Int
		if args[1].Ref != nil {
			bi = new(big.Int).SetBytes(args[1].Ref.Bytes())
		} else {
			bi = big.NewInt(0)
		}
		if signum < 0 {
			bi.Neg(bi)
		} else if signum == 0 {
			bi.SetInt64(0)
		}
		self.Data = bi
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil || len(args[0].Ref.Bytes()) == 0 {
			self.Data = big.NewInt(0)
			return vm.NullVal(), nil
		}
		b := args[0].Ref.Bytes()
		bi := new(big.Int).SetBytes(b)
		if (b[0] & 0x80) != 0 {
			// Two's complement negative
			twoN := new(big.Int).Lsh(big.NewInt(1), uint(len(b)*8))
			bi.Sub(bi, twoN)
		}
		self.Data = bi
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bi, ok := new(big.Int).SetString(strings.TrimSpace(v.GoString(args[0].Ref)), 10)
		if !ok {
			bi = big.NewInt(0)
		}
		self.Data = bi
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "<init>", "(Ljava/lang/String;I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bi, ok := new(big.Int).SetString(strings.TrimSpace(v.GoString(args[0].Ref)), int(args[1].Int()))
		if !ok {
			bi = big.NewInt(0)
		}
		self.Data = bi
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "valueOf", "(J)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, big.NewInt(args[0].Long()))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "setBit", "(I)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		out := new(big.Int).Set(bigIntOf(self))
		out.SetBit(out, int(args[0].Int()), 1)
		return vm.RefVal(newBigIntObj(v, out)), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "modPow", "(Ljava/math/BigInteger;Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		out := new(big.Int).Exp(bigIntOf(self), bigIntOf(args[0].Ref), bigIntOf(args[1].Ref))
		return vm.RefVal(newBigIntObj(v, out)), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "remainder", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		out := new(big.Int).Rem(bigIntOf(self), bigIntOf(args[0].Ref))
		return vm.RefVal(newBigIntObj(v, out)), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "mod", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		out := new(big.Int).Mod(bigIntOf(self), bigIntOf(args[0].Ref))
		return vm.RefVal(newBigIntObj(v, out)), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "modInverse", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		out := new(big.Int).ModInverse(bigIntOf(self), bigIntOf(args[0].Ref))
		if out == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "BigInteger not invertible")
		}
		return vm.RefVal(newBigIntObj(v, out)), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "divideAndRemainder", "(Ljava/math/BigInteger;)[Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		q, r := new(big.Int).QuoRem(bigIntOf(self), bigIntOf(args[0].Ref), new(big.Int))
		arr := v.NewArray("[Ljava/math/BigInteger;", 2)
		arr.Refs()[0] = newBigIntObj(v, q)
		arr.Refs()[1] = newBigIntObj(v, r)
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "negate", "()Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, new(big.Int).Neg(bigIntOf(self)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "add", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, new(big.Int).Add(bigIntOf(self), bigIntOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "subtract", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, new(big.Int).Sub(bigIntOf(self), bigIntOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "multiply", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, new(big.Int).Mul(bigIntOf(self), bigIntOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "divide", "(Ljava/math/BigInteger;)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, new(big.Int).Quo(bigIntOf(self), bigIntOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "intValue", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bigIntOf(self).Int64())), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "longValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(bigIntOf(self).Int64()), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "bitLength", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bigIntOf(self).BitLen())), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "signum", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bigIntOf(self).Sign())), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "abs", "()Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(newBigIntObj(v, new(big.Int).Abs(bigIntOf(self)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "shiftRight", "(I)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n >= 0 {
			return vm.RefVal(newBigIntObj(v, new(big.Int).Rsh(bigIntOf(self), uint(n)))), nil
		}
		return vm.RefVal(newBigIntObj(v, new(big.Int).Lsh(bigIntOf(self), uint(-n)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "shiftLeft", "(I)Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		if n >= 0 {
			return vm.RefVal(newBigIntObj(v, new(big.Int).Lsh(bigIntOf(self), uint(n)))), nil
		}
		return vm.RefVal(newBigIntObj(v, new(big.Int).Rsh(bigIntOf(self), uint(-n)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "compareTo", "(Ljava/math/BigInteger;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bigIntOf(self).Cmp(bigIntOf(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "toByteArray", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bi := bigIntOf(self)
		b := bi.Bytes()
		if len(b) == 0 {
			b = []byte{0}
		} else if bi.Sign() >= 0 && (b[0]&0x80) != 0 {
			b = append([]byte{0}, b...)
		}
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		radix := int(args[0].Int())
		if radix < 2 || radix > 36 {
			radix = 10
		}
		return vm.RefVal(v.NewString(bigIntOf(self).Text(radix))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "toString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewString(bigIntOf(self).Text(10))), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.BoolVal(false), nil
		}
		return vm.BoolVal(bigIntOf(self).Cmp(bigIntOf(args[0].Ref)) == 0), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "compareTo", "(Ljava/math/BigInteger;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(bigIntOf(self).Cmp(bigIntOf(args[0].Ref)))), nil
	})

	// ==================== RSA KeyPairGenerator, KeyFactory, RSAPublicKey, RSAPrivateKey ====================
	v.RegisterHostInterface("Ljava/security/interfaces/RSAKey;")
	v.RegisterHostInterface("Ljava/security/interfaces/RSAPublicKey;", "Ljava/security/PublicKey;", "Ljava/security/Key;", "Ljava/security/interfaces/RSAKey;")
	v.RegisterHostInterface("Ljava/security/interfaces/RSAPrivateKey;", "Ljava/security/PrivateKey;", "Ljava/security/Key;", "Ljava/security/interfaces/RSAKey;")
	v.RegisterHostClass("Ljava/security/WasmAnyRSAPublicKey;", "Ljava/lang/Object;", "Ljava/security/interfaces/RSAPublicKey;", "Ljava/security/PublicKey;", "Ljava/security/Key;", "Ljava/security/interfaces/RSAKey;")
	v.RegisterHostClass("Ljava/security/WasmAnyRSAPrivateKey;", "Ljava/lang/Object;", "Ljava/security/interfaces/RSAPrivateKey;", "Ljava/security/PrivateKey;", "Ljava/security/Key;", "Ljava/security/interfaces/RSAKey;")

	for _, kc := range []string{"Ljava/security/WasmAnyRSAPublicKey;", "Ljava/security/WasmAnyRSAPrivateKey;"} {
		cls := kc
		v.RegisterNative(cls, "getAlgorithm", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			return vm.RefVal(v.NewString("RSA")), nil
		})
		v.RegisterNative(cls, "getFormat", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if strings.Contains(cls, "Public") {
				return vm.RefVal(v.NewString("X.509")), nil
			}
			return vm.RefVal(v.NewString("PKCS#8")), nil
		})
		v.RegisterNative(cls, "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if rk, ok := self.Data.(*rsaKeyObj); ok && rk != nil {
				return vm.RefVal(v.NewByteArray(rk.der)), nil
			}
			return vm.RefVal(v.NewByteArray(nil)), nil
		})
		v.RegisterNative(cls, "getModulus", "()Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if rk, ok := self.Data.(*rsaKeyObj); ok && rk != nil {
				if rk.pub != nil {
					return vm.RefVal(newBigIntObj(v, rk.pub.N)), nil
				}
				if rk.priv != nil {
					return vm.RefVal(newBigIntObj(v, rk.priv.N)), nil
				}
			}
			return vm.RefVal(newBigIntObj(v, big.NewInt(0))), nil
		})
	}
	v.RegisterNative("Ljava/security/WasmAnyRSAPublicKey;", "getPublicExponent", "()Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if rk, ok := self.Data.(*rsaKeyObj); ok && rk != nil && rk.pub != nil {
			return vm.RefVal(newBigIntObj(v, big.NewInt(int64(rk.pub.E)))), nil
		}
		return vm.RefVal(newBigIntObj(v, big.NewInt(65537))), nil
	})
	v.RegisterNative("Ljava/security/WasmAnyRSAPrivateKey;", "getPrivateExponent", "()Ljava/math/BigInteger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if rk, ok := self.Data.(*rsaKeyObj); ok && rk != nil && rk.priv != nil {
			return vm.RefVal(newBigIntObj(v, rk.priv.D)), nil
		}
		return vm.RefVal(newBigIntObj(v, big.NewInt(0))), nil
	})

	// KeySpec / EncodedKeySpec / X509EncodedKeySpec / PKCS8EncodedKeySpec / RSAPublicKeySpec / RSAPrivateKeySpec / KeyFactory
	v.RegisterHostInterface("Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/EncodedKeySpec;", "Ljava/lang/Object;", "Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/X509EncodedKeySpec;", "Ljava/security/spec/EncodedKeySpec;", "Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/PKCS8EncodedKeySpec;", "Ljava/security/spec/EncodedKeySpec;", "Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/RSAPublicKeySpec;", "Ljava/lang/Object;", "Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/RSAPrivateKeySpec;", "Ljava/lang/Object;", "Ljava/security/spec/KeySpec;")
	v.RegisterNative("Ljava/security/spec/RSAPublicKeySpec;", "<init>", "(Ljava/math/BigInteger;Ljava/math/BigInteger;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_modulus", args[0])
		self.SetField("_publicExponent", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/spec/RSAPublicKeySpec;", "getModulus", "()Ljava/math/BigInteger;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_modulus"), nil
	})
	v.RegisterNative("Ljava/security/spec/RSAPublicKeySpec;", "getPublicExponent", "()Ljava/math/BigInteger;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_publicExponent"), nil
	})
	v.RegisterNative("Ljava/security/spec/RSAPrivateKeySpec;", "<init>", "(Ljava/math/BigInteger;Ljava/math/BigInteger;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_modulus", args[0])
		self.SetField("_privateExponent", args[1])
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/spec/RSAPrivateKeySpec;", "getModulus", "()Ljava/math/BigInteger;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_modulus"), nil
	})
	v.RegisterNative("Ljava/security/spec/RSAPrivateKeySpec;", "getPrivateExponent", "()Ljava/math/BigInteger;", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_privateExponent"), nil
	})
	for _, sc := range []string{"Ljava/security/spec/X509EncodedKeySpec;", "Ljava/security/spec/PKCS8EncodedKeySpec;"} {
		v.RegisterNative(sc, "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref != nil {
				self.Data = append([]byte(nil), args[0].Ref.Bytes()...)
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative("Ljava/security/spec/EncodedKeySpec;", "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterHostClass("Ljava/security/KeyFactory;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/KeyFactory;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		alg := "RSA"
		if len(args) > 0 {
			alg = v.GoString(args[0].Ref)
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/security/KeyFactory;", alg)), nil
	})
	v.RegisterNative("Ljava/security/KeyFactory;", "generatePublic", "(Ljava/security/spec/KeySpec;)Ljava/security/PublicKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "null key spec")
		}
		if args[0].Ref.Class != nil && args[0].Ref.Class.Descriptor == "Ljava/security/spec/RSAPublicKeySpec;" {
			n := bigIntOf(args[0].Ref.GetField("_modulus").Ref)
			eExp := bigIntOf(args[0].Ref.GetField("_publicExponent").Ref)
			if n.Sign() <= 0 || eExp.Sign() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "invalid RSA public key parameters")
			}
			rp := &rsa.PublicKey{N: new(big.Int).Set(n), E: int(eExp.Int64())}
			der, _ := x509.MarshalPKIXPublicKey(rp)
			return vm.RefVal(v.NewObjectWithData("Ljava/security/WasmAnyRSAPublicKey;", &rsaKeyObj{pub: rp, der: der})), nil
		}
		der, _ := args[0].Ref.Data.([]byte)
		pubAny, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", err.Error())
		}
		if rp, ok := pubAny.(*rsa.PublicKey); ok {
			return vm.RefVal(v.NewObjectWithData("Ljava/security/WasmAnyRSAPublicKey;", &rsaKeyObj{pub: rp, der: append([]byte(nil), der...)})), nil
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/security/PublicKey;", der)), nil
	})
	v.RegisterNative("Ljava/security/KeyFactory;", "generatePrivate", "(Ljava/security/spec/KeySpec;)Ljava/security/PrivateKey;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "null key spec")
		}
		if args[0].Ref.Class != nil && args[0].Ref.Class.Descriptor == "Ljava/security/spec/RSAPrivateKeySpec;" {
			n := bigIntOf(args[0].Ref.GetField("_modulus").Ref)
			d := bigIntOf(args[0].Ref.GetField("_privateExponent").Ref)
			if n.Sign() <= 0 || d.Sign() <= 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "invalid RSA private key parameters")
			}
			rp := &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: new(big.Int).Set(n), E: 65537}, D: new(big.Int).Set(d)}
			return vm.RefVal(v.NewObjectWithData("Ljava/security/WasmAnyRSAPrivateKey;", &rsaKeyObj{pub: &rp.PublicKey, priv: rp})), nil
		}
		der, _ := args[0].Ref.Data.([]byte)
		var rp *rsa.PrivateKey
		if pk8, err := x509.ParsePKCS8PrivateKey(der); err == nil {
			rp, _ = pk8.(*rsa.PrivateKey)
		} else if pk1, err2 := x509.ParsePKCS1PrivateKey(der); err2 == nil {
			rp = pk1
		} else {
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", err.Error())
		}
		if rp != nil {
			return vm.RefVal(v.NewObjectWithData("Ljava/security/WasmAnyRSAPrivateKey;", &rsaKeyObj{pub: &rp.PublicKey, priv: rp, der: append([]byte(nil), der...)})), nil
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/security/PrivateKey;", der)), nil
	})
	v.RegisterNative("Ljava/security/KeyFactory;", "getKeySpec", "(Ljava/security/Key;Ljava/lang/Class;)Ljava/security/spec/KeySpec;", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) < 2 || args[0].Ref == nil || args[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "null key or spec class")
		}
		keyObj := args[0].Ref
		c, _ := args[1].Ref.Data.(*vm.Class)
		if c == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "invalid keySpec class")
		}
		extractEncoded := func() []byte {
			if rk, ok := keyObj.Data.(*rsaKeyObj); ok && rk != nil && len(rk.der) > 0 {
				return append([]byte(nil), rk.der...)
			}
			if b, ok := keyObj.Data.([]byte); ok && len(b) > 0 {
				return append([]byte(nil), b...)
			}
			if enc, exc := v.CallVirtual(keyObj, "getEncoded", "()[B"); exc == nil && enc.Ref != nil {
				return append([]byte(nil), enc.Ref.Bytes()...)
			}
			return nil
		}
		switch c.Descriptor {
		case "Landroid/security/keystore/KeyInfo;":
			return vm.RefVal(v.NewObject("Landroid/security/keystore/KeyInfo;")), nil
		case "Ljava/security/spec/X509EncodedKeySpec;":
			der := extractEncoded()
			if len(der) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "key has no X.509 encoding")
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/security/spec/X509EncodedKeySpec;", der)), nil
		case "Ljava/security/spec/PKCS8EncodedKeySpec;":
			der := extractEncoded()
			if len(der) == 0 {
				return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "key has no PKCS#8 encoding")
			}
			return vm.RefVal(v.NewObjectWithData("Ljava/security/spec/PKCS8EncodedKeySpec;", der)), nil
		case "Ljava/security/spec/RSAPublicKeySpec;":
			var mod, exp *big.Int
			if rk, ok := keyObj.Data.(*rsaKeyObj); ok && rk != nil && rk.pub != nil {
				mod = rk.pub.N
				exp = big.NewInt(int64(rk.pub.E))
			} else if der := extractEncoded(); len(der) > 0 {
				if pubAny, err := x509.ParsePKIXPublicKey(der); err == nil {
					if rp, ok := pubAny.(*rsa.PublicKey); ok {
						mod = rp.N
						exp = big.NewInt(int64(rp.E))
					}
				}
			}
			if mod == nil || exp == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "not an RSA public key")
			}
			spec := v.NewObject("Ljava/security/spec/RSAPublicKeySpec;")
			spec.SetField("_modulus", vm.RefVal(newBigIntObj(v, mod)))
			spec.SetField("_publicExponent", vm.RefVal(newBigIntObj(v, exp)))
			return vm.RefVal(spec), nil
		case "Ljava/security/spec/RSAPrivateKeySpec;":
			var mod, privExp *big.Int
			if rk, ok := keyObj.Data.(*rsaKeyObj); ok && rk != nil && rk.priv != nil {
				mod = rk.priv.N
				privExp = rk.priv.D
			} else if der := extractEncoded(); len(der) > 0 {
				if pk8, err := x509.ParsePKCS8PrivateKey(der); err == nil {
					if rp, ok := pk8.(*rsa.PrivateKey); ok {
						mod, privExp = rp.N, rp.D
					}
				} else if pk1, err2 := x509.ParsePKCS1PrivateKey(der); err2 == nil {
					mod, privExp = pk1.N, pk1.D
				}
			}
			if mod == nil || privExp == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "not an RSA private key")
			}
			spec := v.NewObject("Ljava/security/spec/RSAPrivateKeySpec;")
			spec.SetField("_modulus", vm.RefVal(newBigIntObj(v, mod)))
			spec.SetField("_privateExponent", vm.RefVal(newBigIntObj(v, privExp)))
			return vm.RefVal(spec), nil
		default:
			if keyInfoCls := v.ResolveClass("Landroid/security/keystore/KeyInfo;"); keyInfoCls != nil && v.IsAssignableFrom(c, keyInfoCls) {
				return vm.RefVal(v.NewObject(c.Descriptor)), nil
			}
			if !c.IsHost {
				return vm.RefVal(v.NewObject(c.Descriptor)), nil
			}
			return vm.NullVal(), v.NewThrowable("Ljava/security/spec/InvalidKeySpecException;", "unsupported KeySpec: "+c.Descriptor)
		}
	})

	// Upgrade KeyPairGenerator to generate real RSA keys (and expose genKeyPair() alias)
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		alg := "RSA"
		if len(args) > 0 {
			alg = v.GoString(args[0].Ref)
		}
		kpg := v.NewObject("Ljava/security/KeyPairGenerator;")
		kpg.SetField("_alg", vm.RefVal(v.NewString(alg)))
		kpg.SetField("_bits", vm.IntVal(2048))
		return vm.RefVal(kpg), nil
	})
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "initialize", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) > 0 {
			if args[0].Ref != nil {
				alias := v.GoString(args[0].Ref.GetField("alias").Ref)
				if alias == "" {
					if s, ok := args[0].Ref.Data.(string); ok {
						alias = s
					}
				}
				if alias != "" {
					self.SetField("_alias", vm.RefVal(v.NewString(alias)))
				}
				if ks := args[0].Ref.GetField("keySize").Int(); ks >= 512 && ks <= 4096 {
					self.SetField("_bits", vm.IntVal(ks))
				}
			} else if bits := args[0].Int(); bits >= 512 && bits <= 4096 {
				self.SetField("_bits", vm.IntVal(bits))
			}
		}
		return vm.NullVal(), nil
	})
	genPair := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		bits := int(self.GetField("_bits").Int())
		if bits < 512 {
			bits = 2048
		}
		var privKey *rsa.PrivateKey
		var err error
		v.YieldGIL(func() {
			privKey, err = rsa.GenerateKey(rand.Reader, bits)
		})
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		pubDER, _ := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
		privDER, _ := x509.MarshalPKCS8PrivateKey(privKey)
		pubObj := v.NewObjectWithData("Ljava/security/WasmAnyRSAPublicKey;", &rsaKeyObj{pub: &privKey.PublicKey, der: pubDER})
		privObj := v.NewObjectWithData("Ljava/security/WasmAnyRSAPrivateKey;", &rsaKeyObj{pub: &privKey.PublicKey, priv: privKey, der: privDER})
		if alias := v.GoString(self.GetField("_alias").Ref); alias != "" {
			if ksVal, exc := v.CallStatic("Ljava/security/KeyStore;", "getInstance", "(Ljava/lang/String;)Ljava/security/KeyStore;", vm.RefVal(v.NewString("AndroidKeyStore"))); exc == nil && ksVal.Ref != nil {
				_, _ = v.CallVirtual(ksVal.Ref, "setKeyEntry", "(Ljava/lang/String;Ljava/security/Key;[C[Ljava/security/cert/Certificate;)V", vm.RefVal(v.NewString(alias)), vm.RefVal(privObj), vm.NullVal(), vm.NullVal())
			}
		}
		kp := v.NewObject("Ljava/security/KeyPair;")
		kp.SetField("_pub", vm.RefVal(pubObj))
		kp.SetField("_priv", vm.RefVal(privObj))
		return vm.RefVal(kp), nil
	}
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "generateKeyPair", "()Ljava/security/KeyPair;", genPair)
	v.RegisterNative("Ljava/security/KeyPairGenerator;", "genKeyPair", "()Ljava/security/KeyPair;", genPair)
}

func rsaCipherTransform(rk *rsaKeyObj, xform string, mode int32, in []byte) ([]byte, error) {
	if rk == nil {
		return in, nil
	}
	upperXform := strings.ToUpper(xform)
	if strings.Contains(upperXform, "PKCS1PADDING") {
		if mode == 1 && rk.pub != nil && rk.priv == nil {
			return rsa.EncryptPKCS1v15(rand.Reader, rk.pub, in)
		}
		if mode == 2 && rk.priv != nil {
			return rsa.DecryptPKCS1v15(rand.Reader, rk.priv, in)
		}
	}
	var mod *big.Int
	var exp *big.Int
	if rk.priv != nil && (mode == 1 || mode == 2) {
		// Private-key operation (e.g. ADB RSA/ECB/NoPadding signature encrypt or decrypt)
		mod = rk.priv.N
		exp = rk.priv.D
	} else if rk.pub != nil {
		mod = rk.pub.N
		exp = big.NewInt(int64(rk.pub.E))
	} else {
		return in, nil
	}
	kLen := (mod.BitLen() + 7) / 8
	m := new(big.Int).SetBytes(in)
	c := new(big.Int).Exp(m, exp, mod)
	out := make([]byte, kLen)
	cb := c.Bytes()
	if len(cb) > kLen {
		cb = cb[len(cb)-kLen:]
	}
	copy(out[kLen-len(cb):], cb)
	return out, nil
}
