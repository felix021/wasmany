package rt

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestV07CompatAPIsAndIssue1Fixes(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	_ = e

	// 1. Character.toString(char)
	res, exc := v.CallStatic("Ljava/lang/Character;", "toString", "(C)Ljava/lang/String;", vm.IntVal('W'))
	if exc != nil || v.GoString(res.Ref) != "W" {
		t.Fatalf("Character.toString(C) failed: got=%q exc=%v", v.GoString(res.Ref), exc)
	}

	// 2. Arrays.fill([SS)V
	sarr := v.NewArray("[S", 4)
	_, exc = v.CallStatic("Ljava/util/Arrays;", "fill", "([SS)V", vm.RefVal(sarr), vm.IntVal(77))
	if exc != nil || sarr.Ints()[2] != 77 {
		t.Fatalf("Arrays.fill([SS)V failed: val=%d exc=%v", sarr.Ints()[2], exc)
	}

	// 3. Charset.newEncoder + CharBuffer.wrap(CharSequence) + Channels.newOutputStream
	cs, exc := v.CallStatic("Ljava/nio/charset/Charset;", "forName", "(Ljava/lang/String;)Ljava/nio/charset/Charset;", vm.RefVal(v.NewString("UTF-8")))
	if exc != nil || cs.Ref == nil {
		t.Fatalf("Charset.forName failed: %v", exc)
	}
	enc, exc := v.CallVirtual(cs.Ref, "newEncoder", "()Ljava/nio/charset/CharsetEncoder;")
	if exc != nil || enc.Ref == nil {
		t.Fatalf("Charset.newEncoder returned null or threw: %v", exc)
	}
	cb, exc := v.CallStatic("Ljava/nio/CharBuffer;", "wrap", "(Ljava/lang/CharSequence;)Ljava/nio/CharBuffer;", vm.RefVal(v.NewString("Sample Log OK")))
	if exc != nil || cb.Ref == nil {
		t.Fatalf("CharBuffer.wrap(CharSequence) failed: %v", exc)
	}
	bb, exc := v.CallVirtual(enc.Ref, "encode", "(Ljava/nio/CharBuffer;)Ljava/nio/ByteBuffer;", cb)
	if exc != nil || bb.Ref == nil {
		t.Fatalf("CharsetEncoder.encode failed: %v", exc)
	}

	// 4. ClassLoader.loadClass throws ClassNotFoundException on missing classes
	clRes, _ := v.CallVirtual(v.ClassObject(v.ResolveClass("Ljava/lang/String;")), "getClassLoader", "()Ljava/lang/ClassLoader;")
	_, exc = v.CallVirtual(clRes.Ref, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", vm.RefVal(v.NewString("org.example.missing.Provider$Mappings")))
	if exc == nil || exc.Class.Descriptor != "Ljava/lang/ClassNotFoundException;" {
		t.Fatalf("expected ClassNotFoundException from ClassLoader.loadClass, got %v", exc)
	}

	// 5. java.security.Provider extends java.util.Properties (Hashtable/Dictionary methods available)
	provCls := v.ResolveClass("Ljava/security/Provider;")
	propsCls := v.ResolveClass("Ljava/util/Properties;")
	if !v.IsAssignableFrom(provCls, propsCls) {
		t.Fatalf("expected java.security.Provider to extend java.util.Properties")
	}

	// 6. 256-bit KeyGenParameterSpec$Builder preserves keySize=256 (Oh My Term EncryptedSharedPreferences fix)
	bldr := v.NewObject("Landroid/security/keystore/KeyGenParameterSpec$Builder;")
	initM := v.LookupDirectOrStatic("Landroid/security/keystore/KeyGenParameterSpec$Builder;", "<init>", "(Ljava/lang/String;I)V")
	_, exc = v.ExecMethod(initM, bldr, []vm.Val{vm.RefVal(v.NewString("master_key")), vm.IntVal(3)})
	if exc != nil {
		t.Fatalf("KeyGenParameterSpec$Builder.<init>: %v", exc)
	}
	_, _ = v.CallVirtual(bldr, "setKeySize", "(I)Landroid/security/keystore/KeyGenParameterSpec$Builder;", vm.IntVal(256))
	spec, exc := v.CallVirtual(bldr, "build", "()Landroid/security/keystore/KeyGenParameterSpec;")
	if exc != nil || spec.Ref == nil {
		t.Fatalf("KeyGenParameterSpec$Builder.build: %v", exc)
	}
	ks, _ := v.CallVirtual(spec.Ref, "getKeySize", "()I")
	if ks.Int() != 256 {
		t.Fatalf("expected KeyGenParameterSpec.getKeySize() == 256, got %d", ks.Int())
	}

	// 7. ByteBuffer.equals / hashCode / compareTo on sliced/offset wrap([BII) (Tink InsecureNonceAesGcmJce IV prefix check)
	ivBytes := v.NewByteArray([]byte{0xe2, 0x35, 0xb2, 0x17, 0xef, 0x56, 0x58, 0x81, 0xfb, 0xf1, 0xe4, 0xe5})
	ctBytes := v.NewByteArray([]byte{0x01, 0x11, 0x56, 0xca, 0x11, 0xe2, 0x35, 0xb2, 0x17, 0xef, 0x56, 0x58, 0x81, 0xfb, 0xf1, 0xe4, 0xe5, 0xaa, 0xbb})
	bbIV, _ := v.CallStatic("Ljava/nio/ByteBuffer;", "wrap", "([B)Ljava/nio/ByteBuffer;", vm.RefVal(ivBytes))
	bbCT, _ := v.CallStatic("Ljava/nio/ByteBuffer;", "wrap", "([BII)Ljava/nio/ByteBuffer;", vm.RefVal(ctBytes), vm.IntVal(5), vm.IntVal(12))
	eqRes, exc := v.CallVirtual(bbIV.Ref, "equals", "(Ljava/lang/Object;)Z", bbCT)
	if exc != nil || eqRes.Int() != 1 {
		t.Fatalf("expected ByteBuffer.wrap(iv).equals(ByteBuffer.wrap(ct,5,12)) == true, got %d exc=%v", eqRes.Int(), exc)
	}
	h1, _ := v.CallVirtual(bbIV.Ref, "hashCode", "()I")
	h2, _ := v.CallVirtual(bbCT.Ref, "hashCode", "()I")
	if h1.Int() != h2.Int() {
		t.Fatalf("expected matching ByteBuffer.hashCode(), got %d vs %d", h1.Int(), h2.Int())
	}
	cmpRes, exc := v.CallVirtual(bbIV.Ref, "compareTo", "(Ljava/nio/ByteBuffer;)I", bbCT)
	if exc != nil || cmpRes.Int() != 0 {
		t.Fatalf("expected ByteBuffer.compareTo == 0, got %d exc=%v", cmpRes.Int(), exc)
	}
}

func TestAPKServiceMetadata(t *testing.T) {
	const service = "META-INF/services/java.lang.Runnable"
	archive := func(provider string) []byte {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for name, content := range map[string]string{service: provider, "META-INF/CERT.SF": "signature"} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	if err := e.MountAPKWithSplits(archive("example.First"), []SplitAPK{{Name: "feature.apk", Bytes: archive("example.Second")}}); err != nil {
		t.Fatal(err)
	}
	if got := string(e.APKFiles[service]); got != "example.First\nexample.Second" {
		t.Fatalf("service providers = %q", got)
	}
	if _, ok := e.APKFiles["META-INF/CERT.SF"]; ok {
		t.Fatal("signature metadata mounted")
	}
}

func TestApplicationResources(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.PkgName = "org.example"
	pm := v.NewObject("Landroid/content/pm/PackageManager;")
	info := v.NewObject("Landroid/content/pm/ApplicationInfo;")
	info.SetField("packageName", vm.RefVal(v.NewString(e.PkgName)))
	res, exc := v.CallVirtual(pm, "getResourcesForApplication", "(Landroid/content/pm/ApplicationInfo;)Landroid/content/res/Resources;", vm.RefVal(info))
	if exc != nil || res.Ref == nil {
		t.Fatalf("application resources missing: %v", exc)
	}
	if _, exc := v.CallVirtual(pm, "getResourcesForApplication", "(Ljava/lang/String;)Landroid/content/res/Resources;", vm.RefVal(v.NewString("org.example.absent"))); exc == nil {
		t.Fatal("unknown package should throw")
	}
}

func TestConfigurationContextHasSeparateResources(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	base := v.NewObject("Landroid/view/ContextThemeWrapper;")
	cfg := v.NewObject("Landroid/content/res/Configuration;")
	cfg.SetField("uiMode", vm.IntVal(0x11))
	ctx, exc := v.CallVirtual(base, "createConfigurationContext", "(Landroid/content/res/Configuration;)Landroid/content/Context;", vm.RefVal(cfg))
	if exc != nil || ctx.Ref == nil || ctx.Ref == base {
		t.Fatalf("configuration context must be distinct: %v", exc)
	}
	res, _ := v.CallVirtual(ctx.Ref, "getResources", "()Landroid/content/res/Resources;")
	cfg.SetField("uiMode", vm.IntVal(0x21))
	got, exc := v.CallVirtual(res.Ref, "getConfiguration", "()Landroid/content/res/Configuration;")
	if exc != nil || got.Ref == nil || got.Ref == cfg || got.Ref.GetField("uiMode").Int() != 0x11 {
		t.Fatalf("lost configuration: %v", exc)
	}
}
