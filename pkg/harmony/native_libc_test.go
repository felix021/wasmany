package harmony

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestCompiledNativeLibc(t *testing.T) {
	path := os.Getenv("WASMANY_NATIVE_LIBC_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_LIBC_HAP")
		}
		dir := t.TempDir()
		if output, err := exec.Command("bash", "../../mobile/tests/nativelibc/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build native libc HAP: %v %s", err, output)
		}
		path = filepath.Join(dir, "native-libc.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(hap, "native-libc.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.Diagnostic != "" || ui.RenderMode != "abc" || findTaskNode(&ui.Root, "Text", "Libc memory and strings passed") == nil {
		t.Fatalf("SDK module did not complete the libc checks: %s %s", ui.RenderMode, ui.Diagnostic)
	}
	module := rt.native["liblibc_demo.so"]
	if module == nil || rt.nativeBytes <= uint64(len(module.image.data)) {
		t.Fatal("constructor allocation was not retained or accounted for")
	}

	release := findTaskNode(&ui.Root, "Button", "Free constructor storage")
	if release == nil {
		t.Fatal("missing SDK release action")
	}
	ui = rt.DispatchAction(release.Action, "")
	if ui.Diagnostic != "" || rt.nativeBytes != uint64(len(module.image.data)) {
		t.Fatalf("SDK action did not release native memory: %s, %d bytes remain", ui.Diagnostic, rt.nativeBytes)
	}
	violate := findTaskNode(&ui.Root, "Button", "Check capacity error")
	if violate == nil {
		t.Fatal("missing SDK capacity action")
	}
	ui = rt.DispatchAction(violate.Action, "")
	if !strings.Contains(ui.Diagnostic, "__memcpy_chk") {
		t.Fatalf("out-of-bounds checked copy did not fail: %s", ui.Diagnostic)
	}
}

func TestNativeLibcAllocatorOwnershipBudgetAndCleanup(t *testing.T) {
	memory := mem.NewModule()
	cpu := arm64.New(memory, nil)
	rt := &Runtime{}
	module := &nativeModule{rt: rt, cpu: cpu, image: &nativeImage{data: []byte{1}}}
	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		clear(cpu.X[:])
		copy(cpu.X[:], args)
		if err := module.libc(name, cpu); err != nil {
			t.Fatal(err)
		}
		return cpu.X[0]
	}

	foreign := memory.Malloc(40)
	cpu.X[0] = foreign
	if err := module.libc("free", cpu); err == nil || !memory.IsAlloc(foreign) {
		t.Fatal("libc free released an allocation owned by another API")
	}
	cpu.X[0], cpu.X[1] = foreign, 80
	if err := module.libc("realloc", cpu); err == nil || !memory.IsAlloc(foreign) {
		t.Fatal("libc realloc accepted an allocation owned by another API")
	}

	ptr := call("malloc", 32)
	if ptr == 0 || !memory.WriteBytes(ptr, []byte("retained")) {
		t.Fatal("malloc did not return writable guest storage")
	}
	notLibc := maxNativeBytes - rt.nativeBytes - 128
	rt.nativeBytes += notLibc
	if got := call("realloc", ptr, 1024); got != 0 || memory.Read32(libcErrno) != libcENOMEM {
		t.Fatalf("over-budget realloc returned %#x, errno %d", got, memory.Read32(libcErrno))
	}
	if got := memory.ReadBytes(ptr, 8); string(got) != "retained" {
		t.Fatalf("failed realloc modified the existing allocation: %q", got)
	}
	rt.nativeBytes -= notLibc
	ptr = call("realloc", ptr, 1024)
	if ptr == 0 || string(memory.ReadBytes(ptr, 8)) != "retained" {
		t.Fatal("realloc did not preserve bytes")
	}
	call("free", ptr)
	if len(module.libcHeap.allocations) != 0 || rt.nativeBytes != 0 {
		t.Fatalf("free retained allocator state: %v, %d bytes", module.libcHeap.allocations, rt.nativeBytes)
	}
	seed := call("malloc", 64)
	call("memset", seed, 0xe1, 64)
	call("free", seed)
	zero := call("calloc", 8, 8)
	if zero == 0 || !bytes.Equal(memory.ReadBytes(zero, 64), make([]byte, 64)) {
		t.Fatal("calloc exposed stale bytes")
	}
	if got := call("calloc", math.MaxUint64, 2); got != 0 || memory.Read32(libcErrno) != libcENOMEM {
		t.Fatal("calloc multiplication overflow was not rejected")
	}
	large := call("malloc", 2<<20)
	if large < mem.LargeBase || rt.nativeBytes <= 2<<20 {
		t.Fatal("large mapping was not accounted for")
	}
	call("free", large)
	if _, _, _, ok := memory.ContainInfo(large); ok {
		t.Fatal("free retained the large mapping")
	}

	rt.nativeBytes += uint64(len(module.image.data))
	module.releaseFailedStart()
	if rt.nativeBytes != 0 || module.cpu != nil || len(module.libcHeap.allocations) != 0 {
		t.Fatal("failed startup retained native libc storage")
	}
}

func TestNativeLibcCheckedRanges(t *testing.T) {
	memory := mem.NewModule()
	cpu := arm64.New(memory, nil)
	module := &nativeModule{rt: &Runtime{}, cpu: cpu}
	src, dst := memory.DupCString("abcdef"), memory.Malloc(16)
	memory.WriteBytes(dst, []byte("unchanged"))
	check := func(name string, wantError bool, args ...uint64) uint64 {
		t.Helper()
		clear(cpu.X[:])
		copy(cpu.X[:], args)
		if err := module.libc(name, cpu); (err != nil) != wantError {
			t.Fatalf("%s: want error=%t, got %v", name, wantError, err)
		}
		return cpu.X[0]
	}

	check("__memcpy_chk", true, dst, src, 7, 6)
	check("__memmove_chk", true, dst, src, 7, 6)
	check("__memset_chk", true, dst, 0, 7, 6)
	check("__memchr_chk", true, src, 'a', 7, 6)
	check("__strcpy_chk", true, dst, src, 6)
	check("__strncpy_chk", true, dst, src, 4, 3)
	check("__strlen_chk", true, src, 6)
	check("__strchr_chk", true, src, 'f', 6)
	if got := memory.ReadCString(dst); got != "unchanged" {
		t.Fatalf("checked failure partially modified the destination: %q", got)
	}

	check("strncpy", false, dst, src, 3)
	if got := string(memory.ReadBytes(dst, 4)); got != "abch" {
		t.Fatalf("bounded strncpy did not preserve the byte after the destination: %q", got)
	}
	check("__strncpy_chk", false, dst, src, 9, 16)
	if got := string(memory.ReadBytes(dst, 9)); got != "abcdef\x00\x00\x00" {
		t.Fatalf("strncpy omitted zero padding: %q", got)
	}

	const ro = mem.LargeBase + 1<<30
	region := memory.Map(ro, []byte("read only"), "read-only libc target")
	memory.SetReadOnlyPrefix(region, uint64(len(region.Data)))
	check("memcpy", true, ro, src, 3)
	check("memset", true, ro, 9, 3)
	check("strcpy", true, ro, src)
	if got := string(memory.ReadBytes(ro, 9)); got != "read only" {
		t.Fatalf("libc changed protected data: %q", got)
	}
	module.work = maxNativeWork - 3
	check("strlen", true, src)
	if module.work != maxNativeWork {
		t.Fatalf("bounded scan charged %d bytes, want %d", module.work, maxNativeWork)
	}
}
