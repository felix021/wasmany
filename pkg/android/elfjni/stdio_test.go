package elfjni

import (
	"testing"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

func TestStdioReadAndSeek(t *testing.T) {
	r, call := pthreadRuntime(t)
	p := r.Mem.AllocCString("/data/stream")
	if err := r.Env.VFS.WriteFile("/data/stream", []byte("abcde")); err != nil {
		t.Fatal("write")
	}
	fp := call("fopen", p, r.Mem.AllocCString("rb"))
	if fp == 0 {
		t.Fatal("open")
	}
	buf := r.Mem.Calloc(1, 16)
	if n := call("fread", buf, 2, 3, fp); n != 2 || r.Mem.ReadCString(buf) != "abcde" || call("ftell", fp) != 5 || call("feof", fp) == 0 {
		t.Fatalf("partial final item: n=%d data=%q pos=%d eof=%d", n, r.Mem.ReadCString(buf), call("ftell", fp), call("feof", fp))
	}
	for _, seek := range [][2]uint64{{^uint64(0), 0}, {1, 3}, {1<<63 - 1, 1}} {
		if call("fseek", fp, seek[0], seek[1]) == 0 || call("ftell", fp) != 5 || call("feof", fp) == 0 {
			t.Fatal("invalid seek changed stream state", seek)
		}
	}
	if call("fseek", fp, ^uint64(1), 2) != 0 || call("feof", fp) != 0 || call("fread", buf, 1, 2, fp) != 2 || call("feof", fp) != 0 {
		t.Fatal("exact read set EOF")
	}
	if call("fread", buf, 1, 1, fp) != 0 || call("feof", fp) == 0 {
		t.Fatal("past EOF")
	}
	call("rewind", fp)
	if call("fread", buf, 1<<63, 2, fp) != 0 || call("ferror", fp) == 0 || call("ftell", fp) != 0 {
		t.Fatal("overflow not rejected")
	}
	call("clearerr", fp)
	if call("ferror", fp) != 0 || call("feof", fp) != 0 {
		t.Fatal("clearerr")
	}
	call("fclose", fp)
}

func TestNestedNativeCPU(t *testing.T) {
	r, _ := pthreadRuntime(t)
	cpu := r.CPU
	inner := r.allocTrap("callback", func(other *arm64.CPU) error {
		if r.currentNativeCPU() != other {
			t.Error("nested CPU not installed")
		}
		return nil
	})
	outer := r.allocTrap("outer", func(c *arm64.CPU) error {
		if r.currentNativeCPU() != c {
			t.Error("lost outer CPU")
		}
		if err := r.onTrap(c, r.symTramp["strlen"]); err != nil {
			return err
		}
		if err := r.onTrap(arm64.New(r.Mem, r.onTrap), inner); err != nil {
			return err
		}
		if r.currentNativeCPU() != c {
			t.Error("outer CPU not restored")
		}
		return nil
	})
	cpu.X[0] = r.Mem.AllocCString("hello")
	if err := r.onTrap(cpu, outer); err != nil || r.currentNativeCPU() != nil {
		t.Fatal("trap context leak", err)
	}
}

func BenchmarkNativeStream(b *testing.B) {
	v := vm.New()
	r := New(v, rt.NewEnv(v, rt.NewVFS("")))
	b.Cleanup(r.Close)
	fp := r.Mem.Calloc(1, 16)
	file := &VFSFile{Data: make([]byte, 4096)}
	r.Mem.Write32(fp, uint32(r.allocFD(file)))
	buf := r.Mem.Malloc(16)
	pc := r.symTramp["fread"]
	c := r.CPU
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%1024 == 0 {
			file.Offset = 0
		}
		c.X[0], c.X[1], c.X[2], c.X[3] = buf, 4, 1, fp
		if err := r.onTrap(c, pc); err != nil || c.X[0] != 1 {
			b.Fatal(err)
		}
	}
}

func TestOwnedCStringResults(t *testing.T) {
	r, call := pthreadRuntime(t)
	for _, name := range []string{"strdup", "strndup", "realpath"} {
		t.Run(name, func(t *testing.T) {
			input := r.Mem.AllocCString("/data/shared")
			n := uint64(0)
			if name == "strndup" {
				n = 12
			}
			a, b := call(name, input, n), call(name, input, n)
			if a == 0 || b == 0 || a == b || a == input || b == input {
				t.Fatalf("aliased buffers: src=%x a=%x b=%x", input, a, b)
			}
			want := r.Mem.ReadCString(b)
			r.Mem.Write8(a, '!')
			call("free", a)
			if r.Mem.IsAlloc(a) || !r.Mem.IsAlloc(b) || r.Mem.ReadCString(b) != want || r.Mem.ReadCString(input) != "/data/shared" {
				t.Fatal("mutating/freeing a changed a separate result")
			}
			call("free", b)
		})
	}
}

func TestStreamOwnershipAndAppend(t *testing.T) {
	r, call := pthreadRuntime(t)
	p := r.Mem.AllocCString("/data/append")
	if call("fopen", p, r.Mem.AllocCString("r+")) != 0 {
		t.Fatal("r+ created missing file")
	}
	fp := call("fopen", p, r.Mem.AllocCString("a+"))
	src := r.Mem.AllocCString("abc")
	if fp == 0 || call("fwrite", src, 1, 3, fp) != 3 {
		t.Fatal("write")
	}
	call("rewind", fp)
	if call("fwrite", src, 1, 2, fp) != 2 || call("ftell", fp) != 5 {
		t.Fatal("append after rewind")
	}
	call("fclose", fp)
	if r.Mem.IsAlloc(fp) {
		t.Fatal("FILE leaked")
	}
	fp = call("fopen", p, r.Mem.AllocCString("rb"))
	if call("fwrite", src, 1, 1, fp) != 0 || call("ferror", fp) == 0 {
		t.Fatal("writing read-only stream succeeded")
	}
	call("fclose", fp)
	if data, ok := r.Env.VFS.ReadFile("/data/append"); !ok || string(data) != "abcab" {
		t.Fatalf("file contents=%q", data)
	}
}

func TestAddressResultLifetime(t *testing.T) {
	r, call := pthreadRuntime(t)
	src := r.Mem.AllocCString("localhost")
	out := r.Mem.Calloc(1, 8)
	if call("getaddrinfo", src, 0, 0, out) != 0 {
		t.Fatal("local address")
	}
	ai := r.Mem.Read64(out)
	addr, canon := r.Mem.Read64(ai+32), r.Mem.Read64(ai+24)
	if canon == src || r.Mem.ReadCString(canon) != "localhost" || r.Mem.Read16(addr) != afInet {
		t.Fatal("invalid address data")
	}
	call("freeaddrinfo", ai)
	if r.Mem.IsAlloc(ai) || r.Mem.IsAlloc(addr) || r.Mem.IsAlloc(canon) || !r.Mem.IsAlloc(src) {
		t.Fatal("invalid address result lifetime")
	}
}
