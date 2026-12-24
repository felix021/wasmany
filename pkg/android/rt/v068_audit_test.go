package rt

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestV068H5NullSemanticsAndDefaultStringReturn(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	// Register a synthetic non-host DTO class with nullable List & Map fields.
	dtoCls := v.ResolveClass("Lcom/example/NullableDto;")
	dtoCls.IsStub = false
	dtoCls.Super = v.ResolveClass("Ljava/lang/Object;")
	if dtoCls.FieldDefs == nil {
		dtoCls.FieldDefs = make(map[string]*vm.Field)
	}
	dtoCls.FieldDefs["items"] = &vm.Field{Class: dtoCls, Name: "items", Type: "Ljava/util/List;"}
	dtoCls.FieldDefs["attrs"] = &vm.Field{Class: dtoCls, Name: "attrs", Type: "Ljava/util/Map;"}

	unsafeObj := v.GetStaticField("Lsun/misc/Unsafe;", "theUnsafe").Ref
	allocated, exc := v.CallVirtual(unsafeObj, "allocateInstance", "(Ljava/lang/Class;)Ljava/lang/Object;", vm.RefVal(v.ClassObject(dtoCls)))
	if exc != nil || allocated.Ref == nil {
		t.Fatalf("Unsafe.allocateInstance failed: %s", v.FormatException(exc))
	}
	if allocated.Ref.GetField("items").Ref != nil || allocated.Ref.GetField("attrs").Ref != nil {
		t.Fatalf("H5 failed: Unsafe.allocateInstance pre-populated nullable collection fields: items=%v attrs=%v",
			allocated.Ref.GetField("items").Ref, allocated.Ref.GetField("attrs").Ref)
	}

	// Missing String stub method must return "" (empty string), never a 32-char dummy hex token.
	missingRes, exc := v.CallVirtual(allocated.Ref, "unimplementedLabel", "()Ljava/lang/String;")
	if exc != nil {
		t.Fatalf("missing String stub threw: %s", v.FormatException(exc))
	}
	if got := v.GoString(missingRes.Ref); got != "" {
		t.Fatalf("missing String stub returned %q, want empty string \"\"", got)
	}
}

func TestV068H6EnsureStubClassExtendsAndActivityAssignability(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	// Obfuscated stub intermediate superclass packed out by packer (Super initially Ljava/lang/Object;),
	// repaired at link time before any instance layout is published.
	packedBase := v.ResolveClass("Lo/a1b2;")
	leafAct := &vm.Class{
		Descriptor: "Lo/c3d4;",
		SuperName:  packedBase.Descriptor,
		Super:      packedBase,
		IsHost:     false,
		IsStub:     false,
		InitState:  0,
		FieldDefs:  make(map[string]*vm.Field),
		Methods:    make(map[string]*vm.Method),
	}
	v.Classes[leafAct.Descriptor] = leafAct
	actCls := v.ResolveClass("Landroid/app/Activity;")

	// Concurrent IsAssignableFrom calls during EnsureStubClassExtends must be race-free under -race.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = v.IsAssignableFrom(leafAct, actCls)
			}
		}()
	}
	if !v.EnsureStubClassExtends(leafAct, actCls) {
		t.Fatal("EnsureStubClassExtends returned false for stub ancestor")
	}
	wg.Wait()
	if !v.IsAssignableFrom(leafAct, actCls) {
		t.Fatal("IsAssignableFrom(leafAct, Activity) must be true after EnsureStubClassExtends")
	}
	if v.IsAssignableFrom(actCls, leafAct) {
		t.Fatal("IsAssignableFrom(Activity, leafAct) must be false (sub vs super order)")
	}
}

func TestV068H7SyntheticCertValidDERAndStrictCertificateFactory(t *testing.T) {
	cert, err := x509.ParseCertificate(syntheticFallbackCertDER)
	if err != nil || cert == nil {
		t.Fatalf("H7 failed: x509.ParseCertificate(syntheticFallbackCertDER) err=%v", err)
	}

	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	cfVal, exc := v.CallStatic("Ljava/security/cert/CertificateFactory;", "getInstance",
		"(Ljava/lang/String;)Ljava/security/cert/CertificateFactory;", vm.RefVal(v.NewString("X.509")))
	if exc != nil || cfVal.Ref == nil {
		t.Fatalf("CertificateFactory.getInstance: %s", v.FormatException(exc))
	}

	// Null, empty, and malformed inputs must throw CertificateException.
	if _, exc := v.CallVirtual(cfVal.Ref, "generateCertificate", "(Ljava/io/InputStream;)Ljava/security/cert/Certificate;", vm.NullVal()); exc == nil {
		t.Fatal("expected CertificateException on null InputStream")
	}
	for _, bad := range [][]byte{{}, {0x30, 0x03, 0xff}} {
		bais := v.NewObject("Ljava/io/ByteArrayInputStream;")
		_, _ = v.CallVirtual(bais, "<init>", "([B)V", vm.RefVal(v.NewByteArray(bad)))
		if _, exc := v.CallVirtual(cfVal.Ref, "generateCertificate", "(Ljava/io/InputStream;)Ljava/security/cert/Certificate;", vm.RefVal(bais)); exc == nil {
			t.Fatalf("expected CertificateException on invalid bytes len=%d", len(bad))
		}
	}

	// Valid DER succeeds.
	goodStream := v.NewObject("Ljava/io/ByteArrayInputStream;")
	_, _ = v.CallVirtual(goodStream, "<init>", "([B)V", vm.RefVal(v.NewByteArray(syntheticFallbackCertDER)))
	genCert, exc := v.CallVirtual(cfVal.Ref, "generateCertificate", "(Ljava/io/InputStream;)Ljava/security/cert/Certificate;", vm.RefVal(goodStream))
	if exc != nil || genCert.Ref == nil {
		t.Fatalf("generateCertificate on valid DER failed: %s", v.FormatException(exc))
	}
}

func TestV068H8MessageFormatSinglePassAndH9UnsafeBooleanArray(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	// H8a: self-referential "{0}" -> "{0}" must not loop infinitely.
	args1 := v.NewArray("[Ljava/lang/Object;", 1)
	args1.Refs()[0] = v.NewString("{0}")
	res1, exc := v.CallStatic("Ljava/text/MessageFormat;", "format",
		"(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;",
		vm.RefVal(v.NewString("val={0} literal='{0}' ''ok''")), vm.RefVal(args1))
	if exc != nil {
		t.Fatalf("MessageFormat.format exc=%s", v.FormatException(exc))
	}
	if got := v.GoString(res1.Ref); got != "val={0} literal={0} 'ok'" {
		t.Fatalf("H8a MessageFormat.format = %q, want %q", got, "val={0} literal={0} 'ok'")
	}

	// H8b: "{10} {1}" multi-digit index must not collide with "{1}".
	args11 := v.NewArray("[Ljava/lang/Object;", 11)
	for i := 0; i < 11; i++ {
		args11.Refs()[i] = v.NewString("")
	}
	args11.Refs()[1] = v.NewString("ONE")
	args11.Refs()[10] = v.NewString("TEN")
	res2, exc := v.CallStatic("Ljava/text/MessageFormat;", "format",
		"(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;",
		vm.RefVal(v.NewString("{10}-{1,text}")), vm.RefVal(args11))
	if exc != nil || v.GoString(res2.Ref) != "TEN-ONE" {
		t.Fatalf("H8b MessageFormat.format(\"{10}-{1,text}\") = %q, exc=%s", v.GoString(res2.Ref), v.FormatException(exc))
	}

	// H9: sun.misc.Unsafe.putBoolean / getBoolean on boolean[] ([Z).
	unsafeObj := v.GetStaticField("Lsun/misc/Unsafe;", "theUnsafe").Ref
	zArr := v.NewArray("[Z", 4)
	zCls := v.ClassObject(v.ResolveClass("[Z"))
	baseVal, _ := v.CallVirtual(unsafeObj, "arrayBaseOffset", "(Ljava/lang/Class;)I", vm.RefVal(zCls))
	scaleVal, _ := v.CallVirtual(unsafeObj, "arrayIndexScale", "(Ljava/lang/Class;)I", vm.RefVal(zCls))
	idx2Off := int64(baseVal.Int()) + 2*int64(scaleVal.Int())

	_, exc = v.CallVirtual(unsafeObj, "putBoolean", "(Ljava/lang/Object;JZ)V", vm.RefVal(zArr), vm.LongVal(idx2Off), vm.BoolVal(true))
	if exc != nil {
		t.Fatalf("Unsafe.putBoolean exc=%s", v.FormatException(exc))
	}
	gotBool, exc := v.CallVirtual(unsafeObj, "getBoolean", "(Ljava/lang/Object;J)Z", vm.RefVal(zArr), vm.LongVal(idx2Off))
	if exc != nil || !gotBool.Bool() {
		t.Fatalf("H9 failed: Unsafe.getBoolean([Z, idx=2) = %v, want true (bytes=%v)", gotBool.Bool(), zArr.Bytes())
	}
	gotZero, _ := v.CallVirtual(unsafeObj, "getBoolean", "(Ljava/lang/Object;J)Z", vm.RefVal(zArr), vm.LongVal(int64(baseVal.Int())))
	if gotZero.Bool() {
		t.Fatal("H9 failed: untouched boolean[0] reported true")
	}
}

func TestV068H10ReentrantLockOwnershipAndConditionTimeoutSignal(t *testing.T) {
	v := vm.New()
	defer v.Close()
	_ = NewEnv(v, NewVFS(""))

	lock := v.NewObject("Ljava/util/concurrent/locks/ReentrantLock;")
	_, _ = v.CallVirtual(lock, "<init>", "()V")
	if locked, _ := v.CallVirtual(lock, "isLocked", "()Z"); locked.Bool() {
		t.Fatal("fresh ReentrantLock must not be locked")
	}
	if hc, _ := v.CallVirtual(lock, "getHoldCount", "()I"); hc.Int() != 0 {
		t.Fatalf("fresh ReentrantLock holdCount = %d, want 0", hc.Int())
	}

	_, _ = v.CallVirtual(lock, "lock", "()V")
	_, _ = v.CallVirtual(lock, "lock", "()V")
	if hc, _ := v.CallVirtual(lock, "getHoldCount", "()I"); hc.Int() != 2 {
		t.Fatalf("reentrant holdCount = %d, want 2", hc.Int())
	}
	if held, _ := v.CallVirtual(lock, "isHeldByCurrentThread", "()Z"); !held.Bool() {
		t.Fatal("isHeldByCurrentThread must be true on owning thread")
	}

	// Second goroutine must observe isHeldByCurrentThread == false and tryLock() == false.
	otherTried := make(chan bool, 1)
	go func() {
		v.LockGIL()
		defer v.UnlockGIL()
		if held, _ := v.CallVirtual(lock, "isHeldByCurrentThread", "()Z"); held.Bool() {
			otherTried <- true
			return
		}
		ok, _ := v.CallVirtual(lock, "tryLock", "()Z")
		otherTried <- ok.Bool()
	}()
	v.YieldGIL(func() {
		if got := <-otherTried; got {
			t.Errorf("H10 failed: contending goroutine acquired held ReentrantLock via tryLock")
		}
	})
	_, _ = v.CallVirtual(lock, "unlock", "()V") // holdCount -> 1

	condVal, exc := v.CallVirtual(lock, "newCondition", "()Ljava/util/concurrent/locks/Condition;")
	if exc != nil || condVal.Ref == nil {
		t.Fatalf("newCondition failed: %s", v.FormatException(exc))
	}
	msUnit := v.GetStaticField("Ljava/util/concurrent/TimeUnit;", "MILLISECONDS")

	// Timeout without signal MUST return false (breaking `while (!ready && cond.await(...))` loops).
	t0 := time.Now()
	timedRes, exc := v.CallVirtual(condVal.Ref, "await", "(JLjava/util/concurrent/TimeUnit;)Z", vm.LongVal(25), msUnit)
	if exc != nil || timedRes.Bool() {
		t.Fatalf("H10 failed: un-signaled Condition.await(25ms) returned %v (exc=%s), want false", timedRes.Bool(), v.FormatException(exc))
	}
	if time.Since(t0) < 15*time.Millisecond {
		t.Fatalf("Condition.await(25ms) returned prematurely in %v", time.Since(t0))
	}
	remNanos, _ := v.CallVirtual(condVal.Ref, "awaitNanos", "(J)J", vm.LongVal(10_000_000))
	if remNanos.Long() > 0 {
		t.Fatalf("un-signaled Condition.awaitNanos returned %d, want <= 0", remNanos.Long())
	}

	// Signal from another goroutine while awaiting MUST wake immediately and return true.
	go func() {
		time.Sleep(25 * time.Millisecond)
		v.LockGIL()
		defer v.UnlockGIL()
		_, _ = v.CallVirtual(lock, "lock", "()V")
		_, _ = v.CallVirtual(condVal.Ref, "signal", "()V")
		_, _ = v.CallVirtual(lock, "unlock", "()V")
	}()
	sigRes, exc := v.CallVirtual(condVal.Ref, "await", "(JLjava/util/concurrent/TimeUnit;)Z", vm.LongVal(2000), msUnit)
	if exc != nil || !sigRes.Bool() {
		t.Fatalf("H10 failed: signaled Condition.await returned %v, exc=%s", sigRes.Bool(), v.FormatException(exc))
	}
	_, _ = v.CallVirtual(lock, "unlock", "()V")
	if locked, _ := v.CallVirtual(lock, "isLocked", "()Z"); locked.Bool() {
		t.Fatal("ReentrantLock remained locked after final unlock")
	}
}

func TestV068H11KeyFactoryGetKeySpecAndMediumFixes(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	// H11: KeyFactory.getKeySpec for RSAPublicKeySpec, X509EncodedKeySpec, PKCS8EncodedKeySpec, and KeyInfo.
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey: %v", err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey: %v", err)
	}

	kfVal, exc := v.CallStatic("Ljava/security/KeyFactory;", "getInstance",
		"(Ljava/lang/String;)Ljava/security/KeyFactory;", vm.RefVal(v.NewString("RSA")))
	if exc != nil || kfVal.Ref == nil {
		t.Fatalf("KeyFactory.getInstance: %s", v.FormatException(exc))
	}
	x509In := v.NewObject("Ljava/security/spec/X509EncodedKeySpec;")
	_, _ = v.CallVirtual(x509In, "<init>", "([B)V", vm.RefVal(v.NewByteArray(spki)))
	pubKeyVal, exc := v.CallVirtual(kfVal.Ref, "generatePublic", "(Ljava/security/spec/KeySpec;)Ljava/security/PublicKey;", vm.RefVal(x509In))
	if exc != nil || pubKeyVal.Ref == nil {
		t.Fatalf("generatePublic: %s", v.FormatException(exc))
	}

	rsaPubSpecCls := v.ClassObject(v.ResolveClass("Ljava/security/spec/RSAPublicKeySpec;"))
	gotRSASpec, exc := v.CallVirtual(kfVal.Ref, "getKeySpec",
		"(Ljava/security/Key;Ljava/lang/Class;)Ljava/security/spec/KeySpec;", pubKeyVal, vm.RefVal(rsaPubSpecCls))
	if exc != nil || gotRSASpec.Ref == nil || gotRSASpec.Ref.Class.Descriptor != "Ljava/security/spec/RSAPublicKeySpec;" {
		t.Fatalf("H11 failed: getKeySpec(RSAPublicKeySpec) = %v, exc=%s", gotRSASpec.Ref, v.FormatException(exc))
	}
	modVal, _ := v.CallVirtual(gotRSASpec.Ref, "getModulus", "()Ljava/math/BigInteger;")
	if modVal.Ref == nil {
		t.Fatal("RSAPublicKeySpec.getModulus() returned null")
	}

	x509SpecCls := v.ClassObject(v.ResolveClass("Ljava/security/spec/X509EncodedKeySpec;"))
	gotX509Spec, exc := v.CallVirtual(kfVal.Ref, "getKeySpec",
		"(Ljava/security/Key;Ljava/lang/Class;)Ljava/security/spec/KeySpec;", pubKeyVal, vm.RefVal(x509SpecCls))
	if exc != nil || gotX509Spec.Ref == nil || gotX509Spec.Ref.Class.Descriptor != "Ljava/security/spec/X509EncodedKeySpec;" {
		t.Fatalf("H11 failed: getKeySpec(X509EncodedKeySpec) = %v, exc=%s", gotX509Spec.Ref, v.FormatException(exc))
	}

	p8In := v.NewObject("Ljava/security/spec/PKCS8EncodedKeySpec;")
	_, _ = v.CallVirtual(p8In, "<init>", "([B)V", vm.RefVal(v.NewByteArray(pkcs8)))
	privKeyVal, exc := v.CallVirtual(kfVal.Ref, "generatePrivate", "(Ljava/security/spec/KeySpec;)Ljava/security/PrivateKey;", vm.RefVal(p8In))
	if exc != nil || privKeyVal.Ref == nil {
		t.Fatalf("generatePrivate: %s", v.FormatException(exc))
	}
	keyInfoCls := v.ClassObject(v.ResolveClass("Landroid/security/keystore/KeyInfo;"))
	gotKeyInfo, exc := v.CallVirtual(kfVal.Ref, "getKeySpec",
		"(Ljava/security/Key;Ljava/lang/Class;)Ljava/security/spec/KeySpec;", privKeyVal, vm.RefVal(keyInfoCls))
	if exc != nil || gotKeyInfo.Ref == nil || gotKeyInfo.Ref.Class.Descriptor != "Landroid/security/keystore/KeyInfo;" {
		t.Fatalf("getKeySpec(KeyInfo) = %v, exc=%s", gotKeyInfo.Ref, v.FormatException(exc))
	}

	// Medium: Instant epoch 0, negative Instant floor/nano, dotless SSS pattern, strict DateTimeParseException.
	inst0, _ := v.CallStatic("Ljava/time/Instant;", "ofEpochMilli", "(J)Ljava/time/Instant;", vm.LongVal(0))
	s0, _ := v.CallVirtual(inst0.Ref, "toString", "()Ljava/lang/String;")
	if v.GoString(s0.Ref) != "1970-01-01T00:00:00Z" {
		t.Fatalf("Instant.ofEpochMilli(0).toString() = %q, want 1970-01-01T00:00:00Z", v.GoString(s0.Ref))
	}
	instNeg, _ := v.CallStatic("Ljava/time/Instant;", "ofEpochMilli", "(J)Ljava/time/Instant;", vm.LongVal(-1500))
	secNeg, _ := v.CallVirtual(instNeg.Ref, "getEpochSecond", "()J")
	nanoNeg, _ := v.CallVirtual(instNeg.Ref, "getNano", "()I")
	if secNeg.Long() != -2 || nanoNeg.Int() != 500_000_000 {
		t.Fatalf("Instant.ofEpochMilli(-1500) = (sec=%d, nano=%d), want (-2, 500000000)", secNeg.Long(), nanoNeg.Int())
	}
	if _, exc := v.CallStatic("Ljava/time/Instant;", "parse", "(Ljava/lang/CharSequence;)Ljava/time/Instant;", vm.RefVal(v.NewString("not-a-timestamp"))); exc == nil {
		t.Fatal("expected DateTimeParseException on invalid Instant.parse input")
	}
	dtf, _ := v.CallStatic("Ljava/time/format/DateTimeFormatter;", "ofPattern", "(Ljava/lang/String;)Ljava/time/format/DateTimeFormatter;",
		vm.RefVal(v.NewString("yyyyMMddHHmmssSSS")))
	ldt, _ := v.CallStatic("Ljava/time/LocalDateTime;", "of", "(IIIIIII)Ljava/time/LocalDateTime;",
		vm.IntVal(2026), vm.IntVal(5), vm.IntVal(6), vm.IntVal(7), vm.IntVal(8), vm.IntVal(9), vm.IntVal(42_000_000))
	fmtRes, exc := v.CallVirtual(ldt.Ref, "format", "(Ljava/time/format/DateTimeFormatter;)Ljava/lang/String;", dtf)
	if exc != nil || v.GoString(fmtRes.Ref) != "20260506070809042" {
		t.Fatalf("dotless SSS format = %q, exc=%s", v.GoString(fmtRes.Ref), v.FormatException(exc))
	}

	// Medium: ConcurrentHashMap.keySet() live view, Set.of(byte[]), Character.isLetter.
	chm := v.NewObject("Ljava/util/concurrent/ConcurrentHashMap;")
	_, _ = v.CallVirtual(chm, "<init>", "()V")
	_, _ = v.CallVirtual(chm, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("a")), vm.RefVal(v.NewString("1")))
	ksView, _ := v.CallVirtual(chm, "keySet", "()Ljava/util/Set;")
	_, _ = v.CallVirtual(ksView.Ref, "remove", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("a")))
	if sz, _ := v.CallVirtual(chm, "size", "()I"); sz.Int() != 0 {
		t.Fatalf("ConcurrentHashMap.keySet().remove did not mutate backing map (size=%d)", sz.Int())
	}

	rawBytes := v.NewByteArray([]byte{1, 2, 3})
	setOfBytes, exc := v.CallStatic("Ljava/util/Set;", "of", "(Ljava/lang/Object;)Ljava/util/Set;", vm.RefVal(rawBytes))
	if exc != nil || setOfBytes.Ref == nil {
		t.Fatalf("Set.of(byte[]) failed: %s", v.FormatException(exc))
	}
	if sz, _ := v.CallVirtual(setOfBytes.Ref, "size", "()I"); sz.Int() != 1 {
		t.Fatalf("Set.of(byte[]) size = %d, want 1", sz.Int())
	}
	if euroLetter, _ := v.CallStatic("Ljava/lang/Character;", "isLetter", "(I)Z", vm.IntVal(0x20AC)); euroLetter.Bool() {
		t.Fatal("Character.isLetter('€') must be false")
	}
	if hanLetter, _ := v.CallStatic("Ljava/lang/Character;", "isLetter", "(I)Z", vm.IntVal('中')); !hanLetter.Bool() {
		t.Fatal("Character.isLetter('中') must be true")
	}

	// Medium: PreferHTTPBridge routes java.net.Socket HTTP traffic via Env.HTTPFetch instead of DialTCP.
	var dialHits, fetchHits atomic.Int32
	e.PreferHTTPBridge = true
	e.DialTCP = func(host string, port int) (io.ReadWriteCloser, error) {
		dialHits.Add(1)
		return nil, io.EOF
	}
	e.HTTPFetch = func(method, url string, headers map[string]string, body []byte) HTTPResponse {
		fetchHits.Add(1)
		return HTTPResponse{StatusCode: 200, Headers: map[string]string{"Content-Type": "text/plain"}, Body: []byte("mock-ok")}
	}
	sock := v.NewObject("Ljava/net/Socket;")
	if _, exc := v.CallVirtual(sock, "<init>", "(Ljava/lang/String;I)V", vm.RefVal(v.NewString("api.example.com")), vm.IntVal(80)); exc != nil {
		t.Fatalf("Socket.<init>(80) exc=%s", v.FormatException(exc))
	}
	outVal, _ := v.CallVirtual(sock, "getOutputStream", "()Ljava/io/OutputStream;")
	inVal, _ := v.CallVirtual(sock, "getInputStream", "()Ljava/io/InputStream;")
	reqWire := v.NewByteArray([]byte("GET /ping HTTP/1.1\r\nHost: api.example.com\r\n\r\n"))
	_, _ = v.CallVirtual(outVal.Ref, "write", "([B)V", vm.RefVal(reqWire))
	respBuf := v.NewByteArray(make([]byte, 256))
	nVal, _ := v.CallVirtual(inVal.Ref, "read", "([B)I", vm.RefVal(respBuf))
	if dialHits.Load() != 0 || fetchHits.Load() != 1 || nVal.Int() <= 0 || !strings.Contains(string(respBuf.Bytes()[:nVal.Int()]), "mock-ok") {
		t.Fatalf("PreferHTTPBridge socket routing failed: dialHits=%d fetchHits=%d resp=%q",
			dialHits.Load(), fetchHits.Load(), string(respBuf.Bytes()[:max(0, int(nVal.Int()))]))
	}
}

func TestV068FinalFixupCollectionsLocksAndSQLDate(t *testing.T) {
	v := vm.New()
	defer v.Close()
	e := NewEnv(v, NewVFS(""))

	// 1. Blocker regression: DEX (non-host) subclass of concrete ArrayList must retain elements.
	subListCls := v.ResolveClass("Lcom/example/MyArrayList;")
	subListCls.IsStub = false
	subListCls.IsHost = false
	subListCls.Super = v.ResolveClass("Ljava/util/ArrayList;")
	subObj := v.NewObject("Lcom/example/MyArrayList;")
	if _, exc := v.CallVirtual(subObj, "<init>", "()V"); exc != nil {
		t.Fatalf("MyArrayList.<init> exc=%s", v.FormatException(exc))
	}
	_, _ = v.CallVirtual(subObj, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("alpha")))
	_, _ = v.CallVirtual(subObj, "add", "(Ljava/lang/Object;)Z", vm.RefVal(v.NewString("beta")))
	if sz, _ := v.CallVirtual(subObj, "size", "()I"); sz.Int() != 2 {
		t.Fatalf("DEX subclass of ArrayList lost elements: size=%d, want 2", sz.Int())
	}

	// 2. High #7 regression: new ArrayList<>(chm.keySet()) must copy all keys from KeySetView.
	chm := v.NewObject("Ljava/util/concurrent/ConcurrentHashMap;")
	_, _ = v.CallVirtual(chm, "<init>", "()V")
	_, _ = v.CallVirtual(chm, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("k1")), vm.RefVal(v.NewString("v1")))
	_, _ = v.CallVirtual(chm, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", vm.RefVal(v.NewString("k2")), vm.RefVal(v.NewString("v2")))
	ksVal, _ := v.CallVirtual(chm, "keySet", "()Ljava/util/concurrent/ConcurrentHashMap$KeySetView;")
	copied := v.NewObject("Ljava/util/ArrayList;")
	_, _ = v.CallVirtual(copied, "<init>", "(Ljava/util/Collection;)V", ksVal)
	if sz, _ := v.CallVirtual(copied, "size", "()I"); sz.Int() != 2 {
		t.Fatalf("new ArrayList<>(chm.keySet()) size=%d, want 2", sz.Int())
	}

	// 3. High #9 regression: ReentrantReadWriteLock allows concurrent readers and blocks writer until readers unlock;
	// StampedLock instances are isolated and optimistic read invalidates on write.
	rwObj := v.NewObject("Ljava/util/concurrent/locks/ReentrantReadWriteLock;")
	_, _ = v.CallVirtual(rwObj, "<init>", "()V")
	rlObj, _ := v.CallVirtual(rwObj, "readLock", "()Ljava/util/concurrent/locks/ReentrantReadWriteLock$ReadLock;")
	wlObj, _ := v.CallVirtual(rwObj, "writeLock", "()Ljava/util/concurrent/locks/ReentrantReadWriteLock$WriteLock;")
	_, _ = v.CallVirtual(rlObj.Ref, "lock", "()V")
	_, _ = v.CallVirtual(rlObj.Ref, "lock", "()V")
	if rc, _ := v.CallVirtual(rwObj, "getReadLockCount", "()I"); rc.Int() != 2 {
		t.Fatalf("getReadLockCount=%d, want 2", rc.Int())
	}
	otherReaderOK := make(chan bool, 1)
	otherWriterBlocked := make(chan bool, 1)
	go func() {
		ok1, _ := v.CallVirtual(rlObj.Ref, "tryLock", "()Z")
		if ok1.Bool() {
			_, _ = v.CallVirtual(rlObj.Ref, "unlock", "()V")
		}
		otherReaderOK <- ok1.Bool()
		okW, _ := v.CallVirtual(wlObj.Ref, "tryLock", "()Z")
		otherWriterBlocked <- !okW.Bool()
	}()
	if !<-otherReaderOK {
		t.Fatal("ReentrantReadWriteLock must allow concurrent reader from another goroutine")
	}
	if !<-otherWriterBlocked {
		t.Fatal("ReentrantReadWriteLock writeLock must fail while reader holds readLock")
	}
	_, _ = v.CallVirtual(rlObj.Ref, "unlock", "()V")
	_, _ = v.CallVirtual(rlObj.Ref, "unlock", "()V")
	if okW, _ := v.CallVirtual(wlObj.Ref, "tryLock", "()Z"); !okW.Bool() {
		t.Fatal("ReentrantReadWriteLock writeLock should succeed once all readers unlock")
	}
	_, _ = v.CallVirtual(wlObj.Ref, "unlock", "()V")

	sl1 := v.NewObject("Ljava/util/concurrent/locks/StampedLock;")
	sl2 := v.NewObject("Ljava/util/concurrent/locks/StampedLock;")
	_, _ = v.CallVirtual(sl1, "<init>", "()V")
	_, _ = v.CallVirtual(sl2, "<init>", "()V")
	opt, _ := v.CallVirtual(sl1, "tryOptimisticRead", "()J")
	if valid, _ := v.CallVirtual(sl1, "validate", "(J)Z", opt); !valid.Bool() {
		t.Fatal("StampedLock optimistic read should validate before write")
	}
	ws, _ := v.CallVirtual(sl1, "writeLock", "()J")
	if valid, _ := v.CallVirtual(sl1, "validate", "(J)Z", opt); valid.Bool() {
		t.Fatal("StampedLock optimistic read must fail validation after write")
	}
	if sl2Opt, _ := v.CallVirtual(sl2, "tryOptimisticRead", "()J"); sl2Opt.Long() == 0 {
		t.Fatal("independent StampedLock instances must not share lock state")
	}
	_, _ = v.CallVirtual(sl1, "unlockWrite", "(J)V", ws)

	// 4. Medium: java.sql.Date.<init>(J) sets self.Data so inherited Date.getTime() returns timestamp.
	sd := v.NewObject("Ljava/sql/Date;")
	_, _ = v.CallVirtual(sd, "<init>", "(J)V", vm.LongVal(1700000000000))
	if gt, _ := v.CallVirtual(sd, "getTime", "()J"); gt.Long() != 1700000000000 {
		t.Fatalf("java.sql.Date.getTime()=%d, want 1700000000000", gt.Long())
	}

	// 5. Medium: Android VFS ListEntries/ListDir include MountLazyReadOnly entries.
	e.VFS.MountLazyReadOnly("/data/app/test/lib/arm64/libbig.so", func() ([]byte, bool) {
		return []byte("elf"), true
	})
	names := e.VFS.ListDir("/data/app/test/lib/arm64")
	if len(names) != 1 || names[0] != "libbig.so" {
		t.Fatalf("ListDir missing lazy file: got %v", names)
	}
}
