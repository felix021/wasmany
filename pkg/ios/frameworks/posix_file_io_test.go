package frameworks

import (
	"bytes"
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestDarwinPositionedFileIO(t *testing.T) {
	for _, backend := range []string{"memory", "disk"} {
		t.Run(backend, func(t *testing.T) {
			root := ""
			if backend == "disk" {
				root = t.TempDir()
			}
			checkDarwinPositionedFileIO(t, root)
		})
	}
}

func checkDarwinPositionedFileIO(t *testing.T, root string) {
	t.Helper()
	v := NewVFS(root)
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	e := NewEnv(rt, v)
	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		if fn == nil {
			t.Fatalf("missing symbol %s", name)
		}
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}
	want := func(expected uint64, name string, args ...uint64) {
		t.Helper()
		if result := call(name, args...); result != expected {
			t.Fatalf("%s%v = %d (errno %d), want %d", name, args, result, m.Read32(e.errnoAddr), expected)
		}
	}
	fail := func(errno uint32, name string, args ...uint64) {
		t.Helper()
		want(math.MaxUint64, name, args...)
		if got := m.Read32(e.errnoAddr); got != errno {
			t.Fatalf("%s%v errno = %d, want %d", name, args, got, errno)
		}
	}
	content := func(addr uint64, expected string) {
		t.Helper()
		if got := m.ReadBytes(addr, uint64(len(expected))); string(got) != expected {
			t.Fatalf("guest contents = %q, want %q", got, expected)
		}
	}

	const (
		oReadWrite = 2
		oCreate    = 0x200
	)
	p := m.AllocCString(v.HomeDir + "/journal")
	newPath := m.AllocCString(v.HomeDir + "/replacement")
	dir := call("_open", m.AllocCString(v.HomeDir), 0)
	fd := call("_open", p, oReadWrite|oCreate)
	src := m.AllocCString("abcdef")
	dst := m.Calloc(1, 32)
	want(6, "_write", fd, src, 6)
	other := call("_openat", dir, m.AllocCString("journal"), oReadWrite)
	if other == fd || other == math.MaxUint64 {
		t.Fatal("openat did not acquire an independent file descriptor")
	}
	want(0, "_lseek", other, 0, 1)
	want(6, "_lseek", fd, 0, 1)
	for _, name := range []string{"_pread", "_pread$NOCANCEL", "___pread_nocancel"} {
		want(2, name, fd, dst, 10, 4)
		content(dst, "ef")
		want(0, name, fd, dst, 5, 6)
		want(6, "_lseek", fd, 0, 1)
	}

	want(1, "_lseek", other, 1, 0)
	for _, name := range []string{"_pwrite", "_pwrite$NOCANCEL", "___pwrite_nocancel"} {
		want(2, name, other, src+3, 2, 8)
		want(1, "_lseek", other, 0, 1)
	}
	want(4, "_read", fd, dst, 4)
	content(dst, "\x00\x00de")
	want(10, "_lseek", fd, 0, 1)
	mapped := call("_mmap", 0, 10, 1, 1, fd, 0)
	content(mapped, "abcdef\x00\x00de")
	if data, _ := v.ReadFile(v.HomeDir + "/journal"); string(data) != "abcdef\x00\x00de" {
		t.Fatalf("published VFS data = %q", data)
	}

	// A shared descriptor offset belongs to the open description. Separate
	// opens and positioned calls leave it alone.
	dup := call("_dup", other)
	want(2, "_pread", dup, dst, 2, 0)
	want(1, "_lseek", other, 0, 1)
	want(1, "_write", dup, src+5, 1)
	want(2, "_lseek", other, 0, 1)
	want(10, "_lseek", fd, 0, 1)

	appendFD := call("_open", p, oReadWrite|darwinAppend)
	want(0, "_lseek", appendFD, 0, 1)
	want(1, "_pwrite", appendFD, src+2, 1, 0)
	want(0, "_lseek", appendFD, 0, 1)
	want(1, "_write", appendFD, src+1, 1)
	want(11, "_lseek", appendFD, 0, 1)
	want(0, "_close", other)
	want(11, "_pread", appendFD, dst, 11, 0)
	content(dst, "cfcdef\x00\x00deb")

	oldOffset := call("_lseek", fd, 0, 1)
	fail(darwinEINVAL, "_pread", fd, dst, 1, math.MaxUint64)
	fail(darwinEINVAL, "_pwrite", fd, src, math.MaxInt32+1, 0)
	fail(darwinEFAULT, "_pwrite", fd, 0, 1, 0)
	fail(darwinEFAULT, "_pread", fd, 0, 1, 0)
	fail(darwinEFBIG, "_pwrite", fd, src, 1, darwinMaxFileSize)
	want(0, "_pwrite", fd, 0, 0, math.MaxInt64)
	want(oldOffset, "_lseek", fd, 0, 1)
	fail(darwinEINVAL, "_lseek", fd, math.MaxUint64, 0)
	want(oldOffset, "_lseek", fd, 0, 1)
	fail(darwinEBADF, "_pread", 9999, dst, 1, 0)
	fail(darwinEBADF, "_pwrite", call("_open", p, 0), src, 1, 0)
	fail(darwinEBADF, "_pread", call("_open", p, darwinWriteOnly), dst, 1, 0)
	fail(darwinEISDIR, "_pread", dir, dst, 1, 0)
	pipe := m.Calloc(1, 8)
	want(0, "_pipe", pipe)
	fail(darwinESPIPE, "_pread", uint64(m.Read32(pipe)), dst, 1, 0)

	stat := m.Calloc(1, 2169)
	pathStat := m.Calloc(1, 2168)
	want(0, "_statfs", p, pathStat)
	for _, name := range []string{"_fstatfs", "_fstatfs$INODE64", "_fstatfs64"} {
		m.Write8(stat+2167, 0xab)
		m.Write8(stat+2168, 0xcd)
		want(0, name, dir, stat)
		if !bytes.Equal(m.ReadBytes(stat, 32), m.ReadBytes(pathStat, 32)) ||
			m.ReadCString(stat+72) != "wasmany" || m.ReadCString(stat+88) != "/" ||
			m.Read8(stat+2167) != 0 || m.Read8(stat+2168) != 0xcd {
			t.Fatalf("%s invalid Darwin struct statfs", name)
		}
	}
	fail(darwinEFAULT, "_fstatfs", fd, 0)
	fail(darwinEBADF, "_fstatfs", 9999, stat)
	want(0, "_ftruncate", fd, 3)
	want(3, "_lseek", appendFD, 0, 2)
	want(0, "_fstat", fd, stat)
	if m.Read64(stat+96) != 3 {
		t.Fatal("fstat did not reflect truncated VFS data")
	}

	// Rename over a file and unlink a live descriptor without allowing its
	// later writes or close to affect the replacement at the old path.
	replaced := call("_open", newPath, oReadWrite|oCreate)
	want(2, "_write", replaced, src+4, 2)
	want(0, "_rename", p, newPath)
	want(3, "_pread", fd, dst, 8, 0)
	content(dst, "cfc")
	want(2, "_pread", replaced, dst, 8, 0)
	content(dst, "ef")
	want(0, "_unlinkat", dir, m.AllocCString("replacement"), 0)
	fresh := call("_open", newPath, oReadWrite|oCreate)
	want(1, "_pwrite", fd, src, 1, 0)
	want(3, "_pread", appendFD, dst, 8, 0)
	content(dst, "afc")
	want(0, "_close", fd)
	want(0, "_pread", fresh, dst, 8, 0)
	iov := m.Calloc(1, 32)
	m.Write64(iov, src)
	m.Write64(iov+8, 2)
	m.Write64(iov+16, src+4)
	m.Write64(iov+24, 2)
	want(4, "_writev", fresh, iov, 2)
	want(4, "_pread", fresh, dst, 8, 0)
	content(dst, "abef")
	want(4, "_lseek", fresh, 0, 1)
}
