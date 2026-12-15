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
			bi = new(big.Int).SetBytes(args[1].Ref.ArrByte)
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
		if args[0].Ref == nil || len(args[0].Ref.ArrByte) == 0 {
			self.Data = big.NewInt(0)
			return vm.NullVal(), nil
		}
		b := args[0].Ref.ArrByte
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
		arr.ArrRef[0] = newBigIntObj(v, q)
		arr.ArrRef[1] = newBigIntObj(v, r)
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

	// KeySpec / EncodedKeySpec / X509EncodedKeySpec / PKCS8EncodedKeySpec / KeyFactory
	v.RegisterHostInterface("Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/EncodedKeySpec;", "Ljava/lang/Object;", "Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/X509EncodedKeySpec;", "Ljava/security/spec/EncodedKeySpec;", "Ljava/security/spec/KeySpec;")
	v.RegisterHostClass("Ljava/security/spec/PKCS8EncodedKeySpec;", "Ljava/security/spec/EncodedKeySpec;", "Ljava/security/spec/KeySpec;")
	for _, sc := range []string{"Ljava/security/spec/X509EncodedKeySpec;", "Ljava/security/spec/PKCS8EncodedKeySpec;"} {
		v.RegisterNative(sc, "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if args[0].Ref != nil {
				self.Data = append([]byte(nil), args[0].Ref.ArrByte...)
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
				if alias, ok := args[0].Ref.Data.(string); ok && alias != "" {
					self.SetField("_alias", vm.RefVal(v.NewString(alias)))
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
		privKey, err := rsa.GenerateKey(rand.Reader, bits)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		pubDER, _ := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
		privDER, _ := x509.MarshalPKCS8PrivateKey(privKey)
		pubObj := v.NewObjectWithData("Ljava/security/WasmAnyRSAPublicKey;", &rsaKeyObj{pub: &privKey.PublicKey, der: pubDER})
		privObj := v.NewObjectWithData("Ljava/security/WasmAnyRSAPrivateKey;", &rsaKeyObj{pub: &privKey.PublicKey, priv: privKey, der: privDER})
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
