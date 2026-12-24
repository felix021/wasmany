package rt

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"time"
	"encoding/binary"
	"encoding/hex"
	"strings"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// extractAPKSigningCerts extracts X.509 DER signing certificates from an APK.
// It parses APK Signature Scheme v2 / v3 / v3.1 blocks first and falls back to
// v1 JAR signature blocks (META-INF/*.RSA, *.DSA, *.EC).
func extractAPKSigningCerts(apkBytes []byte, apkFiles map[string][]byte) [][]byte {
	if certs := extractAPKSigningBlockCerts(apkBytes); len(certs) > 0 {
		return certs
	}
	return extractV1Certs(apkFiles)
}

func extractAPKSigningBlockCerts(apk []byte) [][]byte {
	// 1. Locate ZIP End of Central Directory (EOCD: 0x06054b50)
	if len(apk) < 22 {
		return nil
	}
	minOff := len(apk) - 22 - 65535
	if minOff < 0 {
		minOff = 0
	}
	eocdOff := -1
	for off := len(apk) - 22; off >= minOff; off-- {
		if apk[off] == 0x50 && apk[off+1] == 0x4b && apk[off+2] == 0x05 && apk[off+3] == 0x06 {
			commentLen := int(binary.LittleEndian.Uint16(apk[off+20 : off+22]))
			if off+22+commentLen == len(apk) {
				eocdOff = off
				break
			}
		}
	}
	if eocdOff < 0 {
		return nil
	}
	cdOff := int(binary.LittleEndian.Uint32(apk[eocdOff+16 : eocdOff+20]))
	if cdOff < 32 || cdOff > eocdOff {
		return nil
	}
	// 2. Verify "APK Sig Block 42" magic immediately preceding Central Directory
	const sigMagic = "APK Sig Block 42"
	if string(apk[cdOff-16:cdOff]) != sigMagic {
		return nil
	}
	blockSize := binary.LittleEndian.Uint64(apk[cdOff-24 : cdOff-16])
	if blockSize < 24 || blockSize > uint64(cdOff-8) {
		return nil
	}
	blockStart := cdOff - int(blockSize) - 8
	if blockStart < 0 {
		return nil
	}
	leadingSize := binary.LittleEndian.Uint64(apk[blockStart : blockStart+8])
	if leadingSize != blockSize {
		return nil
	}

	// 3. Scan ID-value pairs for v3 (0xf05368c0), v3.1 (0x1b93ad61), or v2 (0x7109871a)
	var v2Certs, v3Certs [][]byte
	pos := blockStart + 8
	end := cdOff - 24
	for pos+12 <= end {
		pairLen := binary.LittleEndian.Uint64(apk[pos : pos+8])
		if pairLen < 4 || uint64(pos)+8+pairLen > uint64(end) {
			break
		}
		id := binary.LittleEndian.Uint32(apk[pos+8 : pos+12])
		val := apk[pos+12 : pos+8+int(pairLen)]
		pos += 8 + int(pairLen)
		switch id {
		case 0x7109871a: // APK Signature Scheme v2
			v2Certs = parseAPKSchemeSigners(val)
		case 0xf05368c0, 0x1b93ad61: // APK Signature Scheme v3 / v3.1
			if cs := parseAPKSchemeSigners(val); len(cs) > 0 {
				v3Certs = cs
			}
		}
	}
	if len(v3Certs) > 0 {
		return v3Certs
	}
	return v2Certs
}

func parseAPKSchemeSigners(val []byte) [][]byte {
	signersSeq, ok := readLenPrefixed(val, 0)
	if !ok {
		return nil
	}
	var out [][]byte
	off := 0
	for off+4 <= len(signersSeq) {
		signer, ok := readLenPrefixed(signersSeq, off)
		if !ok {
			break
		}
		off += 4 + len(signer)
		signedData, ok := readLenPrefixed(signer, 0)
		if !ok {
			continue
		}
		// signedData = digests (len-prefixed) | certificates (len-prefixed) | ...
		digests, ok := readLenPrefixed(signedData, 0)
		if !ok {
			continue
		}
		certsSeq, ok := readLenPrefixed(signedData, 4+len(digests))
		if !ok {
			continue
		}
		coff := 0
		for coff+4 <= len(certsSeq) {
			cert, ok := readLenPrefixed(certsSeq, coff)
			if !ok {
				break
			}
			coff += 4 + len(cert)
			if len(cert) > 0 {
				cp := make([]byte, len(cert))
				copy(cp, cert)
				out = append(out, cp)
			}
		}
	}
	return out
}

func readLenPrefixed(buf []byte, off int) ([]byte, bool) {
	if off < 0 || off+4 > len(buf) {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(buf[off : off+4]))
	if n < 0 || off+4+n > len(buf) {
		return nil, false
	}
	return buf[off+4 : off+4+n], true
}

func extractV1Certs(apkFiles map[string][]byte) [][]byte {
	for name, data := range apkFiles {
		up := strings.ToUpper(name)
		if !strings.HasPrefix(up, "META-INF/") {
			continue
		}
		if !strings.HasSuffix(up, ".RSA") && !strings.HasSuffix(up, ".DSA") && !strings.HasSuffix(up, ".EC") {
			continue
		}
		// Scan PKCS#7 SignedData DER for embedded X.509 certificate SEQUENCEs
		for i := 0; i+4 < len(data); i++ {
			if data[i] != 0x30 || data[i+1] != 0x82 {
				continue
			}
			seqLen := int(data[i+2])<<8 | int(data[i+3])
			total := 4 + seqLen
			if seqLen < 128 || i+total > len(data) {
				continue
			}
			cand := data[i : i+total]
			if _, err := x509.ParseCertificate(cand); err == nil {
				cp := make([]byte, len(cand))
				copy(cp, cand)
				return [][]byte{cp}
			}
		}
	}
	return nil
}

func (e *Env) registerPackageSignatureClasses() {
	v := e.VM
	v.RegisterHostClass("Landroid/content/pm/Signature;", "Ljava/lang/Object;")
	v.RegisterHostClass("Landroid/content/pm/SigningInfo;", "Ljava/lang/Object;")

	v.RegisterNative("Landroid/content/pm/Signature;", "<init>", "([B)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if arr := args[0].Ref; arr != nil && arr.Bytes() != nil {
			cp := make([]byte, len(arr.Bytes()))
			copy(cp, arr.Bytes())
			self.Data = cp
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/pm/Signature;", "<init>", "(Ljava/lang/String;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if raw, err := hex.DecodeString(v.GoString(args[0].Ref)); err == nil {
			self.Data = raw
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/content/pm/Signature;", "toByteArray", "()[B", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewByteArray(b)), nil
	})
	v.RegisterNative("Landroid/content/pm/Signature;", "toCharsString", "()Ljava/lang/String;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		return vm.RefVal(v.NewString(hex.EncodeToString(b))), nil
	})
	v.RegisterNative("Landroid/content/pm/Signature;", "toChars", "()[C", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		s := hex.EncodeToString(b)
		arr := v.NewArray("[C", len(s))
		for i := 0; i < len(s); i++ {
			arr.Ints()[i] = int64(s[i])
		}
		return vm.RefVal(arr), nil
	})
	v.RegisterNative("Landroid/content/pm/Signature;", "hashCode", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		b, _ := self.Data.([]byte)
		var h int32 = 1
		for _, c := range b {
			h = 31*h + int32(int8(c))
		}
		return vm.IntVal(h), nil
	})
	v.RegisterNative("Landroid/content/pm/Signature;", "equals", "(Ljava/lang/Object;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		other := args[0].Ref
		if other == nil {
			return vm.BoolVal(false), nil
		}
		a, _ := self.Data.([]byte)
		b, _ := other.Data.([]byte)
		return vm.BoolVal(bytes.Equal(a, b)), nil
	})

	makeSigArray := func(certs [][]byte) *vm.Object {
		arr := v.NewArray("[Landroid/content/pm/Signature;", len(certs))
		for i, cert := range certs {
			cp := make([]byte, len(cert))
			copy(cp, cert)
			sig := v.NewObjectWithData("Landroid/content/pm/Signature;", cp)
			arr.Refs()[i] = sig
		}
		return arr
	}
	v.RegisterNative("Landroid/content/pm/SigningInfo;", "getApkContentsSigners", "()[Landroid/content/pm/Signature;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		certs, _ := self.Data.([][]byte)
		return vm.RefVal(makeSigArray(certs)), nil
	})
	v.RegisterNative("Landroid/content/pm/SigningInfo;", "getSigningCertificateHistory", "()[Landroid/content/pm/Signature;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		certs, _ := self.Data.([][]byte)
		return vm.RefVal(makeSigArray(certs)), nil
	})
	v.RegisterNative("Landroid/content/pm/SigningInfo;", "hasMultipleSigners", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		certs, _ := self.Data.([][]byte)
		return vm.BoolVal(len(certs) > 1), nil
	})
	v.RegisterNative("Landroid/content/pm/SigningInfo;", "hasPastSigningCertificates", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		certs, _ := self.Data.([][]byte)
		return vm.BoolVal(len(certs) > 0), nil
	})
}

// syntheticFallbackCertDER is a deterministic self-signed X.509 v3 DER certificate used when
// synthetic system packages (e.g. com.google.android.gms) or unsigned test APKs query SigningInfo.
var syntheticFallbackCertDER = mustBuildSyntheticFallbackCertDER()

func mustBuildSyntheticFallbackCertDER() []byte {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(0x41 + i)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Android"},
		NotBefore:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2034, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(bytes.NewReader(seed), tmpl, tmpl, priv.Public(), priv)
	if err != nil {
		panic(err)
	}
	return der
}

func (e *Env) populatePackageSignatures(pi *vm.Object) {
	if pi == nil {
		return
	}
	certs := e.SigningCerts
	if len(certs) == 0 {
		certs = [][]byte{syntheticFallbackCertDER}
	}
	arr := e.VM.NewArray("[Landroid/content/pm/Signature;", len(certs))
	for i, cert := range certs {
		cp := make([]byte, len(cert))
		copy(cp, cert)
		arr.Refs()[i] = e.VM.NewObjectWithData("Landroid/content/pm/Signature;", cp)
	}
	pi.SetField("signatures", vm.RefVal(arr))
	pi.SetField("signingInfo", vm.RefVal(e.VM.NewObjectWithData("Landroid/content/pm/SigningInfo;", certs)))
}
