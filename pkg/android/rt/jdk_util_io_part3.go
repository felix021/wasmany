package rt

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"github.com/felix021/wasmany/pkg/android/vm"
	"hash"
	"hash/crc32"
	"strings"
)

func (e *Env) registerCryptoZip() {
	v := e.VM
	// java.security.MessageDigest
	v.RegisterHostClass("Ljava/security/MessageDigest;", "Ljava/lang/Object;")
	newHash := func(alg string) hash.Hash {
		switch strings.ToUpper(strings.ReplaceAll(alg, "-", "")) {
		case "SHA1":
			return sha1.New()
		case "SHA256":
			return sha256.New()
		case "SHA384":
			return sha512.New384()
		case "SHA512":
			return sha512.New()
		default:
			return md5.New()
		}
	}
	v.RegisterNative("Ljava/security/MessageDigest;", "getInstance", "(Ljava/lang/String;)Ljava/security/MessageDigest;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljava/security/MessageDigest;", newHash(v.GoString(args[0].Ref)))), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && args[0].Ref != nil {
			_, _ = h.Write(args[0].Ref.Bytes())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			_, _ = h.Write(args[0].Ref.Bytes()[off : off+ln])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "digest", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok {
			sum := h.Sum(nil)
			h.Reset()
			return vm.RefVal(v.NewByteArray(sum)), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "digest", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok {
			if args[0].Ref != nil {
				_, _ = h.Write(args[0].Ref.Bytes())
			}
			sum := h.Sum(nil)
			h.Reset()
			return vm.RefVal(v.NewByteArray(sum)), nil
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljava/security/MessageDigest;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h, ok := self.Data.(hash.Hash); ok {
			h.Reset()
		}
		return vm.NullVal(), nil
	})

	// java.math.BigInteger (commonly used for MD5 hex in Android SDKs!)
	v.RegisterHostClass("Ljava/math/BigInteger;", "Ljava/lang/Number;")
	v.RegisterNative("Ljava/math/BigInteger;", "<init>", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			self.Data = append([]byte(nil), args[1].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/math/BigInteger;", "toString", "(I)Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		if args[0].Int() == 16 {
			s := strings.TrimLeft(hex.EncodeToString(b), "0")
			if s == "" {
				s = "0"
			}
			return vm.RefVal(v.NewString(s)), nil
		}
		return vm.RefVal(v.NewString(hex.EncodeToString(b))), nil
	})

	// javax.crypto.Cipher + SecretKeySpec + IvParameterSpec + GCMParameterSpec
	v.RegisterHostClass("Ljava/security/Key;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljavax/crypto/SecretKey;", "Ljava/lang/Object;", "Ljava/security/Key;")
	v.RegisterHostClass("Ljavax/crypto/spec/SecretKeySpec;", "Ljava/lang/Object;", "Ljavax/crypto/SecretKey;", "Ljava/security/Key;")
	v.RegisterNative("Ljavax/crypto/spec/SecretKeySpec;", "<init>", "([BLjava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = append([]byte(nil), args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/SecretKeySpec;", "getEncoded", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterHostClass("Ljavax/crypto/spec/IvParameterSpec;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/spec/IvParameterSpec;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = append([]byte(nil), args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterHostClass("Ljavax/crypto/spec/GCMParameterSpec;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "<init>", "(I[B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			self.Data = append([]byte(nil), args[1].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/spec/GCMParameterSpec;", "<init>", "(I[BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[1].Ref != nil {
			off, ln := int(args[2].Int()), int(args[3].Int())
			if off >= 0 && off+ln <= len(args[1].Ref.Bytes()) {
				self.Data = append([]byte(nil), args[1].Ref.Bytes()[off:off+ln]...)
			}
		}
		return vm.NullVal(), nil
	})
	type cipherState struct {
		xform  string
		mode   int32 // 1=encrypt, 2=decrypt
		key    []byte
		rsaKey *rsaKeyObj
		iv     []byte
		aad    []byte
		buf    []byte
	}
	v.RegisterHostClass("Ljavax/crypto/Cipher;", "Ljava/lang/Object;")
	v.RegisterNative("Ljavax/crypto/Cipher;", "getInstance", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(v.NewObjectWithData("Ljavax/crypto/Cipher;", &cipherState{xform: v.GoString(args[0].Ref)})), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "init", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && len(args) >= 2 {
			cs.mode = args[0].Int()
			cs.aad = nil
			cs.buf = nil
			cs.rsaKey = nil
			cs.key = nil
			if args[1].Ref != nil {
				if rk, ok := args[1].Ref.Data.(*rsaKeyObj); ok && rk != nil {
					cs.rsaKey = rk
				} else {
					cs.key, _ = args[1].Ref.Data.([]byte)
				}
			}
			if len(args) >= 3 && args[2].Ref != nil {
				cs.iv, _ = args[2].Ref.Data.([]byte)
			} else if strings.Contains(strings.ToUpper(cs.xform), "GCM") {
				cs.iv = []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "update", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && args[0].Ref != nil {
			cs.buf = append(cs.buf, args[0].Ref.Bytes()...)
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "update", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			if off >= 0 && off+ln <= len(args[0].Ref.Bytes()) {
				cs.buf = append(cs.buf, args[0].Ref.Bytes()[off:off+ln]...)
			}
		}
		return vm.RefVal(v.NewByteArray(nil)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "getIV", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		return vm.RefVal(v.NewByteArray(cs.iv)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "getOutputSize", "(I)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		n := args[0].Int()
		if cs != nil && strings.Contains(strings.ToUpper(cs.xform), "GCM") && cs.mode == 1 {
			return vm.IntVal(n + 16), nil
		}
		return vm.IntVal(n + 16), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "updateAAD", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs != nil && args[0].Ref != nil {
			cs.aad = append(cs.aad, args[0].Ref.Bytes()...)
		}
		return vm.NullVal(), nil
	})
	runCipher := func(cs *cipherState, in []byte) ([]byte, error) {
		if len(cs.buf) > 0 {
			in = append(append([]byte(nil), cs.buf...), in...)
			cs.buf = nil
		}
		if cs.rsaKey != nil || strings.HasPrefix(strings.ToUpper(cs.xform), "RSA") {
			return rsaCipherTransform(cs.rsaKey, cs.xform, cs.mode, in)
		}
		blk, err := aes.NewCipher(cs.key)
		if err != nil {
			return in, nil
		}
		up := strings.ToUpper(cs.xform)
		if strings.Contains(up, "GCM") {
			gcm, err := cipher.NewGCM(blk)
			if err != nil {
				return in, err
			}
			iv := cs.iv
			if len(iv) != gcm.NonceSize() {
				iv = make([]byte, gcm.NonceSize())
			}
			if cs.mode == 2 {
				return gcm.Open(nil, iv, in, cs.aad)
			}
			return gcm.Seal(nil, iv, in, cs.aad), nil
		}
		if strings.Contains(up, "CTR") {
			iv := cs.iv
			if len(iv) != aes.BlockSize {
				iv = make([]byte, aes.BlockSize)
			}
			out := make([]byte, len(in))
			cipher.NewCTR(blk, iv).XORKeyStream(out, in)
			return out, nil
		}
		if strings.Contains(up, "ECB") {
			if len(in)%aes.BlockSize != 0 {
				pad := aes.BlockSize - (len(in) % aes.BlockSize)
				in = append(append([]byte(nil), in...), bytes.Repeat([]byte{byte(pad)}, pad)...)
			}
			out := make([]byte, len(in))
			for off := 0; off < len(in); off += aes.BlockSize {
				if cs.mode == 2 {
					blk.Decrypt(out[off:off+aes.BlockSize], in[off:off+aes.BlockSize])
				} else {
					blk.Encrypt(out[off:off+aes.BlockSize], in[off:off+aes.BlockSize])
				}
			}
			return out, nil
		}
		iv := cs.iv
		if len(iv) != aes.BlockSize {
			iv = make([]byte, aes.BlockSize)
		}
		noPad := strings.Contains(up, "NOPADDING")
		if cs.mode == 2 {
			if len(in)%aes.BlockSize != 0 || len(in) == 0 {
				return in, nil
			}
			out := make([]byte, len(in))
			cipher.NewCBCDecrypter(blk, iv).CryptBlocks(out, in)
			if !noPad {
				pad := int(out[len(out)-1])
				if pad > 0 && pad <= aes.BlockSize && pad <= len(out) {
					out = out[:len(out)-pad]
				}
			}
			return out, nil
		}
		src := in
		if !noPad {
			pad := aes.BlockSize - (len(in) % aes.BlockSize)
			src = append(append([]byte(nil), in...), bytes.Repeat([]byte{byte(pad)}, pad)...)
		}
		out := make([]byte, len(src))
		cipher.NewCBCEncrypter(blk, iv).CryptBlocks(out, src)
		return out, nil
	}
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		out, err := runCipher(cs, nil)
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([B)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || (len(cs.key) == 0 && cs.rsaKey == nil) {
			return args[0], nil
		}
		out, err := runCipher(cs, args[0].Ref.Bytes())
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII)[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || len(cs.key) == 0 {
			return vm.RefVal(v.NewByteArray(nil)), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		out, err := runCipher(cs, args[0].Ref.Bytes()[off:off+ln])
		if err != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		return vm.RefVal(v.NewByteArray(out)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII[B)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || args[3].Ref == nil {
			return vm.IntVal(0), nil
		}
		off, ln := int(args[1].Int()), int(args[2].Int())
		in := args[0].Ref.Bytes()[off : off+ln]
		out, err := runCipher(cs, in)
		if err != nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		n := copy(args[3].Ref.Bytes(), out)
		return vm.IntVal(int32(n)), nil
	})
	v.RegisterNative("Ljavax/crypto/Cipher;", "doFinal", "([BII[BI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cs, _ := self.Data.(*cipherState)
		if cs == nil || args[0].Ref == nil || args[3].Ref == nil {
			return vm.IntVal(0), nil
		}
		off, ln, outOff := int(args[1].Int()), int(args[2].Int()), int(args[4].Int())
		in := args[0].Ref.Bytes()[off : off+ln]
		out, err := runCipher(cs, in)
		if err != nil {
			return vm.IntVal(0), v.NewThrowable("Ljava/security/GeneralSecurityException;", err.Error())
		}
		n := copy(args[3].Ref.Bytes()[outOff:], out)
		return vm.IntVal(int32(n)), nil
	})

	// java.util.zip.{CRC32, GZIPInputStream, GZIPOutputStream}
	v.RegisterHostClass("Ljava/util/zip/CRC32;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/zip/CRC32;", "<init>", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = uint32(0)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "update", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		if args[0].Ref != nil {
			cur = crc32.Update(cur, crc32.IEEETable, args[0].Ref.Bytes())
			self.Data = cur
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "update", "([BII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		if args[0].Ref != nil {
			off, ln := int(args[1].Int()), int(args[2].Int())
			b := args[0].Ref.Bytes()
			if off >= 0 && off+ln <= len(b) {
				cur = crc32.Update(cur, crc32.IEEETable, b[off:off+ln])
				self.Data = cur
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "update", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		cur = crc32.Update(cur, crc32.IEEETable, []byte{byte(args[0].Int())})
		self.Data = cur
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "reset", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.Data = uint32(0)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Ljava/util/zip/CRC32;", "getValue", "()J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := self.Data.(uint32)
		return vm.LongVal(int64(cur)), nil
	})
	v.RegisterHostClass("Ljava/util/zip/GZIPInputStream;", "Ljava/io/InputStream;")
	v.RegisterNative("Ljava/util/zip/GZIPInputStream;", "<init>", "(Ljava/io/InputStream;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if is, ok := args[0].Ref.Data.(interface{ Read([]byte) (int, error) }); ok {
				if gr, err := gzip.NewReader(is); err == nil {
					self.Data = gr
				}
			}
		}
		return vm.NullVal(), nil
	})

	// java.nio.ByteOrder & java.nio.ByteBuffer
	v.RegisterHostClass("Ljava/nio/ByteOrder;", "Ljava/lang/Object;")
	boBig := v.NewObjectWithData("Ljava/nio/ByteOrder;", "BIG_ENDIAN")
	boLittle := v.NewObjectWithData("Ljava/nio/ByteOrder;", "LITTLE_ENDIAN")
	v.RegisterStaticField("Ljava/nio/ByteOrder;", "BIG_ENDIAN", "Ljava/nio/ByteOrder;", vm.RefVal(boBig))
	v.RegisterStaticField("Ljava/nio/ByteOrder;", "LITTLE_ENDIAN", "Ljava/nio/ByteOrder;", vm.RefVal(boLittle))
	v.RegisterNative("Ljava/nio/ByteOrder;", "nativeOrder", "()Ljava/nio/ByteOrder;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(boLittle), nil
	})

	getBB := func(o *vm.Object) *byteBuf {
		if o == nil {
			return &byteBuf{order: boBig}
		}
		if b, ok := o.Data.(*byteBuf); ok && b != nil {
			return b
		}
		b := &byteBuf{order: boBig}
		o.Data = b
		return b
	}
	v.RegisterHostClass("Ljava/nio/Buffer;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/nio/ByteBuffer;", "Ljava/nio/Buffer;")
	v.RegisterNative("Ljava/nio/ByteBuffer;", "allocate", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := int(args[0].Int())
		arr := v.NewArray("[B", n)
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, lim: n, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "wrap", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		n := 0
		if arr != nil {
			n = arr.Len()
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, lim: n, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "wrap", "([BII)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		arr := args[0].Ref
		off, ln := int(args[1].Int()), int(args[2].Int())
		n := 0
		if arr != nil {
			n = arr.Len()
		}
		return vm.RefVal(v.NewObjectWithData("Ljava/nio/ByteBuffer;", &byteBuf{arr: arr, pos: off, lim: off + ln, cap: n, order: boBig})), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "array", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(getBB(self).arr), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "hasArray", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getBB(self).arr != nil), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "arrayOffset", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(0), nil })
	v.RegisterNative("Ljava/nio/Buffer;", "position", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getBB(self).pos)), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "limit", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(getBB(self).lim)), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "remaining", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		return vm.IntVal(int32(b.lim - b.pos)), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "hasRemaining", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		return vm.BoolVal(b.pos < b.lim), nil
	})
	v.RegisterNative("Ljava/nio/Buffer;", "flip", "()Ljava/nio/Buffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		b.lim = b.pos
		b.pos = 0
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "flip", "()Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		b.lim = b.pos
		b.pos = 0
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "order", "(Ljava/nio/ByteOrder;)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		getBB(self).order = args[0].Ref
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		src := args[0].Ref
		if b.arr != nil && src != nil {
			n := copy(b.arr.Bytes()[b.pos:b.lim], src.Bytes())
			b.pos += n
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "put", "(B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr != nil && b.pos < b.lim {
			b.arr.Bytes()[b.pos] = byte(args[0].Int())
			b.pos++
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "putInt", "(I)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr != nil && b.pos+4 <= b.lim {
			u := uint32(args[0].Int())
			if b.order == boLittle {
				b.arr.Bytes()[b.pos] = byte(u)
				b.arr.Bytes()[b.pos+1] = byte(u >> 8)
				b.arr.Bytes()[b.pos+2] = byte(u >> 16)
				b.arr.Bytes()[b.pos+3] = byte(u >> 24)
			} else {
				b.arr.Bytes()[b.pos] = byte(u >> 24)
				b.arr.Bytes()[b.pos+1] = byte(u >> 16)
				b.arr.Bytes()[b.pos+2] = byte(u >> 8)
				b.arr.Bytes()[b.pos+3] = byte(u)
			}
			b.pos += 4
		}
		return vm.RefVal(self), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "getInt", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		if b.arr == nil || b.pos+4 > b.lim {
			return vm.IntVal(0), nil
		}
		var u uint32
		if b.order == boLittle {
			u = uint32(b.arr.Bytes()[b.pos]) | uint32(b.arr.Bytes()[b.pos+1])<<8 | uint32(b.arr.Bytes()[b.pos+2])<<16 | uint32(b.arr.Bytes()[b.pos+3])<<24
		} else {
			u = uint32(b.arr.Bytes()[b.pos])<<24 | uint32(b.arr.Bytes()[b.pos+1])<<16 | uint32(b.arr.Bytes()[b.pos+2])<<8 | uint32(b.arr.Bytes()[b.pos+3])
		}
		b.pos += 4
		return vm.IntVal(int32(u)), nil
	})
	v.RegisterNative("Ljava/nio/ByteBuffer;", "get", "([B)Ljava/nio/ByteBuffer;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b := getBB(self)
		dst := args[0].Ref
		if b.arr != nil && dst != nil {
			n := copy(dst.Bytes(), b.arr.Bytes()[b.pos:b.lim])
			b.pos += n
		}
		return vm.RefVal(self), nil
	})

	// java.security.AccessController & sun.misc.Unsafe (for Protobuf / Tink / EncryptedSharedPreferences)
	v.RegisterHostClass("Ljava/security/AccessController;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/security/AccessController;", "doPrivileged", "(Ljava/security/PrivilegedExceptionAction;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return v.CallVirtual(args[0].Ref, "run", "()Ljava/lang/Object;")
	})
	v.RegisterNative("Ljava/security/AccessController;", "doPrivileged", "(Ljava/security/PrivilegedAction;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		return v.CallVirtual(args[0].Ref, "run", "()Ljava/lang/Object;")
	})

	v.RegisterHostClass("Lsun/misc/Unsafe;", "Ljava/lang/Object;")
	unsafeObj := v.NewObject("Lsun/misc/Unsafe;")
	v.RegisterStaticField("Lsun/misc/Unsafe;", "theUnsafe", "Lsun/misc/Unsafe;", vm.RefVal(unsafeObj))
	var nextFieldOff int64 = 100
	fieldOffMap := map[int64]string{}
	fieldNameOff := map[string]int64{}
	v.RegisterNative("Lsun/misc/Unsafe;", "objectFieldOffset", "(Ljava/lang/reflect/Field;)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref == nil {
			return vm.LongVal(0), nil
		}
		f, _ := args[0].Ref.Data.(*vm.Field)
		if f == nil {
			return vm.LongVal(0), nil
		}
		key := f.Name
		if f.Class != nil {
			key = v.ResolveInstanceFieldKey(f.Class.Descriptor, f.Name)
		}
		if off, ok := fieldNameOff[key]; ok {
			return vm.LongVal(off), nil
		}
		off := nextFieldOff
		nextFieldOff += 8
		fieldNameOff[key] = off
		fieldOffMap[off] = key
		return vm.LongVal(off), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "arrayBaseOffset", "(Ljava/lang/Class;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(16), nil })
	v.RegisterNative("Lsun/misc/Unsafe;", "arrayIndexScale", "(Ljava/lang/Class;)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				switch c.Descriptor {
				case "[B", "[Z":
					return vm.IntVal(1), nil
				case "[S", "[C":
					return vm.IntVal(2), nil
				case "[I", "[F":
					return vm.IntVal(4), nil
				case "[J", "[D":
					return vm.IntVal(8), nil
				default:
					return vm.IntVal(8), nil
				}
			}
		}
		return vm.IntVal(1), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "allocateInstance", "(Ljava/lang/Class;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			if c, ok := args[0].Ref.Data.(*vm.Class); ok && c != nil {
				return vm.RefVal(v.NewObject(c.Descriptor)), nil
			}
		}
		return vm.NullVal(), nil
	})
	unsafeGetObj := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Refs() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Refs()) {
					return vm.RefVal(o.Refs()[idx]), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return o.GetField(fn), nil
			}
		}
		return vm.NullVal(), nil
	}
	unsafePutObj := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Refs() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Refs()) {
					o.Refs()[idx] = args[2].Ref
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetInt := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.IntVal(int32(o.Ints()[idx])), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.IntVal(o.GetField(fn).Int()), nil
			}
		}
		return vm.IntVal(0), nil
	}
	unsafePutInt := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = int64(args[2].Int())
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	unsafeGetLong := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.LongVal(o.Ints()[idx]), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.LongVal(o.GetField(fn).Long()), nil
			}
		}
		return vm.LongVal(0), nil
	}
	unsafePutLong := func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = args[2].Long()
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative("Lsun/misc/Unsafe;", "getObject", "(Ljava/lang/Object;J)Ljava/lang/Object;", unsafeGetObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "getObjectVolatile", "(Ljava/lang/Object;J)Ljava/lang/Object;", unsafeGetObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "putObject", "(Ljava/lang/Object;JLjava/lang/Object;)V", unsafePutObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "putObjectVolatile", "(Ljava/lang/Object;JLjava/lang/Object;)V", unsafePutObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "putOrderedObject", "(Ljava/lang/Object;JLjava/lang/Object;)V", unsafePutObj)
	v.RegisterNative("Lsun/misc/Unsafe;", "getInt", "(Ljava/lang/Object;J)I", unsafeGetInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "getIntVolatile", "(Ljava/lang/Object;J)I", unsafeGetInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "putInt", "(Ljava/lang/Object;JI)V", unsafePutInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "putIntVolatile", "(Ljava/lang/Object;JI)V", unsafePutInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "putOrderedInt", "(Ljava/lang/Object;JI)V", unsafePutInt)
	v.RegisterNative("Lsun/misc/Unsafe;", "getLong", "(Ljava/lang/Object;J)J", unsafeGetLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "getLongVolatile", "(Ljava/lang/Object;J)J", unsafeGetLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "putLong", "(Ljava/lang/Object;JJ)V", unsafePutLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "putLongVolatile", "(Ljava/lang/Object;JJ)V", unsafePutLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "putOrderedLong", "(Ljava/lang/Object;JJ)V", unsafePutLong)
	v.RegisterNative("Lsun/misc/Unsafe;", "compareAndSwapObject", "(Ljava/lang/Object;JLjava/lang/Object;Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetObj(v, self, args[:2])
		if cur.Ref == args[2].Ref {
			_, _ = unsafePutObj(v, self, []vm.Val{args[0], args[1], args[3]})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "compareAndSwapInt", "(Ljava/lang/Object;JII)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetInt(v, self, args[:2])
		if cur.Int() == args[2].Int() {
			_, _ = unsafePutInt(v, self, []vm.Val{args[0], args[1], args[3]})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "compareAndSwapLong", "(Ljava/lang/Object;JJJ)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetLong(v, self, args[:2])
		if cur.Long() == args[2].Long() {
			_, _ = unsafePutLong(v, self, []vm.Val{args[0], args[1], args[3]})
			return vm.BoolVal(true), nil
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getAndAddInt", "(Ljava/lang/Object;JI)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetInt(v, self, args[:2])
		_, _ = unsafePutInt(v, self, []vm.Val{args[0], args[1], vm.IntVal(cur.Int() + args[2].Int())})
		return cur, nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getAndAddLong", "(Ljava/lang/Object;JJ)J", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetLong(v, self, args[:2])
		_, _ = unsafePutLong(v, self, []vm.Val{args[0], args[1], vm.LongVal(cur.Long() + args[2].Long())})
		return cur, nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getAndSetObject", "(Ljava/lang/Object;JLjava/lang/Object;)Ljava/lang/Object;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		cur, _ := unsafeGetObj(v, self, args[:2])
		_, _ = unsafePutObj(v, self, args)
		return cur, nil
	})
	for _, fence := range []string{"loadFence", "storeFence", "fullFence"} {
		v.RegisterNative("Lsun/misc/Unsafe;", fence, "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}
	v.RegisterNative("Lsun/misc/Unsafe;", "getFloat", "(Ljava/lang/Object;J)F", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.IntVal(int32(o.Ints()[idx])), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.FloatVal(o.GetField(fn).Float()), nil
			}
		}
		return vm.FloatVal(0), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putFloat", "(Ljava/lang/Object;JF)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 4)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = int64(args[2].Int())
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getDouble", "(Ljava/lang/Object;J)D", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					return vm.LongVal(o.Ints()[idx]), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.DoubleVal(o.GetField(fn).Double()), nil
			}
		}
		return vm.DoubleVal(0), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putDouble", "(Ljava/lang/Object;JD)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			off := args[1].Long()
			if o.Ints() != nil {
				idx := int((off - 16) / 8)
				if idx >= 0 && idx < len(o.Ints()) {
					o.Ints()[idx] = args[2].Long()
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getBoolean", "(Ljava/lang/Object;J)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			if fn, ok := fieldOffMap[args[1].Long()]; ok {
				return vm.BoolVal(o.GetField(fn).Bool()), nil
			}
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putBoolean", "(Ljava/lang/Object;JZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if o := args[0].Ref; o != nil {
			if fn, ok := fieldOffMap[args[1].Long()]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "getByte", "(Ljava/lang/Object;J)B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		off := args[1].Long()
		if o != nil {
			if o.Class != nil && o.Class.Descriptor == "[B" {
				idx := int(off - 16)
				if idx >= 0 && idx < len(o.Bytes()) {
					return vm.IntVal(int32(int8(o.Bytes()[idx]))), nil
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				return vm.IntVal(int32(int8(o.GetField(fn).Int()))), nil
			}
		}
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Lsun/misc/Unsafe;", "putByte", "(Ljava/lang/Object;JB)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		o := args[0].Ref
		off := args[1].Long()
		if o != nil {
			if o.Class != nil && o.Class.Descriptor == "[B" {
				idx := int(off - 16)
				if idx >= 0 && idx < len(o.Bytes()) {
					o.Bytes()[idx] = byte(args[2].Int())
				}
			} else if fn, ok := fieldOffMap[off]; ok {
				o.SetField(fn, args[2])
			}
		}
		return vm.NullVal(), nil
	})

	// java.util.logging.{Logger, Level}
	v.RegisterHostClass("Ljava/util/logging/Level;", "Ljava/lang/Object;")
	for _, lv := range []string{"SEVERE", "WARNING", "INFO", "CONFIG", "FINE", "FINER", "FINEST", "ALL", "OFF"} {
		lo := v.NewObject("Ljava/util/logging/Level;")
		lo.SetField("name", vm.RefVal(v.NewString(lv)))
		v.RegisterStaticField("Ljava/util/logging/Level;", lv, "Ljava/util/logging/Level;", vm.RefVal(lo))
	}
	v.RegisterHostClass("Ljava/util/logging/Logger;", "Ljava/lang/Object;")
	v.RegisterNative("Ljava/util/logging/Logger;", "getLogger", "(Ljava/lang/String;)Ljava/util/logging/Logger;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lg := v.NewObject("Ljava/util/logging/Logger;")
		lg.SetField("name", args[0])
		return vm.RefVal(lg), nil
	})
	v.RegisterNative("Ljava/util/logging/Logger;", "log", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		name := v.GoString(self.GetField("name").Ref)
		msg := ""
		if len(args) >= 2 {
			msg = v.GoString(args[1].Ref)
		}
		if len(args) >= 3 && args[2].Ref != nil {
			msg += " (" + v.GoString(args[2].Ref) + ")"
		}
		v.Log("[jul/%s] %s", name, msg)
		return vm.NullVal(), nil
	})
	for _, m := range []string{"severe", "warning", "info", "fine"} {
		v.RegisterNative("Ljava/util/logging/Logger;", m, "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			v.Log("[jul/%s] %s", v.GoString(self.GetField("name").Ref), v.GoString(args[0].Ref))
			return vm.NullVal(), nil
		})
	}
}
