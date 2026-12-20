package rt

import (
	"github.com/felix021/wasmany/pkg/android/vm"
	"testing"
)

func TestClassResourcesStayInAPK(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	e.PkgName = "org.example.resources"
	e.APKFiles["org/example/a #?.txt"] = []byte("ok")
	e.HTTPFetch = func(method, url string, headers map[string]string, body []byte) HTTPResponse {
		t.Fatalf("resource URL reached HTTP transport")
		return HTTPResponse{}
	}
	owner := v.ClassObject(v.ResolveClass("Lorg/example/Activity;"))
	loader := v.NewObject("Ljava/lang/ClassLoader;")
	call := func(o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		val, ex := v.CallVirtual(o, name, desc, args...)
		if ex != nil {
			t.Fatal(v.FormatException(ex))
		}
		return val
	}
	str := func(s string) vm.Val { return vm.RefVal(v.NewString(s)) }
	const lookup = "(Ljava/lang/String;)Ljava/net/URL;"
	const stream = "()Ljava/io/InputStream;"
	relative := call(owner, "getResource", lookup, str("a #?.txt")).Ref
	absolute := call(owner, "getResource", lookup, str("/org/example/a #?.txt")).Ref
	if relative == nil || v.GoString(relative) != v.GoString(absolute) || v.GoString(relative) != "jar:file:/data/app/org.example.resources/base.apk!/org/example/a%20%23%3F.txt" {
		t.Fatal("wrong URL", v.GoString(relative))
	}
	for _, name := range []string{"absent", "../example/a #?.txt", "/data/local/file"} {
		if call(owner, "getResource", lookup, str(name)).Ref != nil {
			t.Fatalf("visible resource %q", name)
		}
	}
	list := call(loader, "getResources", "(Ljava/lang/String;)Ljava/util/Enumeration;", str("org/example/a #?.txt")).Ref
	if !call(list, "hasMoreElements", "()Z").Bool() {
		t.Fatal("empty enumeration")
	}
	item := call(list, "nextElement", "()Ljava/lang/Object;").Ref
	if call(list, "hasMoreElements", "()Z").Bool() {
		t.Fatal("duplicate resource")
	}
	for _, in := range []*vm.Object{
		call(relative, "openStream", stream).Ref,
		call(item, "openStream", stream).Ref,
		call(owner, "getResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;", str("a #?.txt")).Ref,
	} {
		if in == nil || call(in, "read", "()I").Int() != 'o' || call(in, "read", "()I").Int() != 'k' || call(in, "read", "()I").Int() != -1 {
			t.Fatal("unexpected resource bytes")
		}
	}
	for _, url := range []string{"jar:file:/other.apk!/secret", "jar:https://example.org/other.jar!/file", e.classResourceRoot() + "../other"} {
		if _, ex := v.CallVirtual(v.NewObjectWithData("Ljava/net/URL;", url), "openStream", stream); ex == nil {
			t.Fatal("opened invalid archive URL")
		}
	}
}

func TestReflectiveIOOverloads(t *testing.T) {
	v := vm.New()
	_ = NewEnv(v, NewVFS(t.TempDir()))
	for _, tc := range []struct{ name, base string }{
		{"BufferedInputStream", "InputStream"}, {"BufferedOutputStream", "OutputStream"},
		{"BufferedReader", "Reader"}, {"BufferedWriter", "Writer"}, {"ByteArrayOutputStream", ""}, {"StringWriter", ""},
	} {
		c := v.ResolveClass("Ljava/io/" + tc.name + ";")
		for _, sized := range []bool{false, true} {
			desc := "("
			if tc.base != "" {
				desc += "Ljava/io/" + tc.base + ";"
			}
			if sized {
				desc += "I"
			}
			desc += ")V"
			if c.Methods["<init>"+desc] == nil {
				t.Errorf("missing %s%s", tc.name, desc)
			}
		}
		if c.Methods["<init>"] != nil {
			t.Fatalf("wildcard constructor for %s", tc.name)
		}
	}
	input := v.NewObject("Ljava/io/ByteArrayInputStream;")
	v.CallVirtual(input, "<init>", "([B)V", vm.RefVal(v.NewByteArray([]byte{42})))
	buf := v.NewObject("Ljava/io/BufferedInputStream;")
	if _, err := v.CallVirtual(buf, "<init>", "(Ljava/io/InputStream;I)V", vm.RefVal(input), vm.IntVal(0)); err == nil {
		t.Fatal("accepted zero capacity")
	}
	if _, err := v.CallVirtual(buf, "<init>", "(Ljava/io/InputStream;)V", vm.RefVal(input)); err != nil {
		t.Fatal(v.FormatException(err))
	}
	if n, err := v.CallVirtual(buf, "read", "()I"); err != nil || n.Int() != 42 {
		t.Fatalf("read %v: %v", n, err)
	}
}
