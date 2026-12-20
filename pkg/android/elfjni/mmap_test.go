package elfjni

import (
	"sync"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestMmapSmallBackingRelease(t *testing.T) {
	r := &Runtime{Mem: mem.New()}
	// Small mappings must remain usable past the native CPU's 256 extra
	// regions. Each partial operation keeps the original heap backing alive
	// until the final mapped page in that backing has been released.
	const n = 300
	var addrs [n]uint64
	for i := range addrs {
		addr, errno := r.guestMmap(0, 3*mmapPage, 3, 0, -1, 0)
		if errno != 0 || addr >= mem.LargeBase {
			t.Fatalf("small map %d: address=%#x errno=%d", i, addr, errno)
		}
		addrs[i] = addr
		r.Mem.Write8(addr, 17)
		r.Mem.Write8(addr+2*mmapPage, 31)
	}
	for _, addr := range addrs {
		raw := r.mmapBackings[addr].raw
		if errno := r.guestMunmap(addr+mmapPage, 1); errno != 0 {
			t.Fatal(errno)
		}
		if r.Mem.Read8(addr) != 17 || r.Mem.Read8(addr+2*mmapPage) != 31 || !r.Mem.IsAlloc(raw) {
			t.Fatalf("middle unmap at %#x affected active neighbors", addr)
		}
		if result, errno := r.guestMmap(addr+mmapPage, mmapPage, 3, mmapFixed, -1, 0); errno != 0 || result != addr+mmapPage {
			t.Fatalf("fixed remap: address=%#x errno=%d", result, errno)
		}
		if r.Mem.Read8(addr+mmapPage) != 0 || r.Mem.Read8(addr) != 17 || r.Mem.Read8(addr+2*mmapPage) != 31 {
			t.Fatalf("fixed remap at %#x failed to clear only the replaced page", addr)
		}
		for _, offset := range []uint64{2 * mmapPage, mmapPage, 0} {
			if errno := r.guestMunmap(addr+offset, 1); errno != 0 {
				t.Fatal(errno)
			}
		}
		if r.Mem.IsAlloc(raw) {
			t.Fatalf("backing for %#x survived separate unmaps", addr)
		}
	}
	if len(r.mmapBackings) != 0 {
		t.Fatalf("%d heap backings retained", len(r.mmapBackings))
	}
}

func TestMmapPreservesOtherOwners(t *testing.T) {
	r := &Runtime{Mem: mem.New()}
	// The separately owned malloc region lies directly after the mmap
	// reservation. A broad munmap may pass over both and another mapping.
	base, errno := r.guestMmap(0, 1<<20, 3, 0, -1, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	p := r.Mem.Malloc(1 << 20)
	r.Mem.Write8(p, 93)
	after, errno := r.guestMmap(0, 1<<20, 3, 0, -1, 0)
	if errno != 0 || !(base < p && p < after) {
		t.Fatalf("unexpected layout: %#x %#x %#x, errno=%d", base, p, after, errno)
	}
	if _, errno := r.guestMmap(p, mmapPage, 3, mmapFixed, -1, 0); errno != errENOMEM {
		t.Fatalf("fixed mmap over malloc returned errno=%d", errno)
	}
	if errno := r.guestMunmap(base, after-base+mmapPage); errno != 0 {
		t.Fatal(errno)
	}
	if r.Mem.Read8(p) != 93 || !r.Mem.IsAlloc(p) {
		t.Fatal("mmap operations modified the malloc region")
	}
	for _, address := range []uint64{base, after} {
		if _, _, kind, ok := r.Mem.ContainInfo(address); ok {
			t.Fatalf("released page at %#x still belongs to %s", address, kind)
		}
	}
	if _, _, _, ok := r.Mem.ContainInfo(after + mmapPage); !ok {
		t.Fatal("remaining tail was removed")
	}
	if errno := r.guestMunmap(after+mmapPage, (1<<20)-mmapPage); errno != 0 {
		t.Fatal(errno)
	}
}

func TestMmapConcurrentAdjacentPages(t *testing.T) {
	r := &Runtime{Mem: mem.New()}
	base, errno := r.guestMmap(0, 1<<20, 3, 0, -1, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	left, ok := r.Mem.Slice(base, mmapPage)
	if !ok {
		t.Fatal("missing left page")
	}
	right, ok := r.Mem.Slice(base+(1<<20)-mmapPage, mmapPage)
	if !ok {
		t.Fatal("missing right page")
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 1024; i++ {
			left[i] = 17
			right[i] = 31
		}
	}()
	for _, offset := range []uint64{mmapPage, 2 * mmapPage} {
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if errno := r.guestMunmap(base+offset, mmapPage); errno != 0 {
					t.Errorf("removing page %#x: errno=%d", base+offset, errno)
					return
				}
				if addr, errno := r.guestMmap(base+offset, mmapPage, 3, mmapFixed, -1, 0); addr != base+offset || errno != 0 {
					t.Errorf("refilling page %#x: addr=%#x errno=%d", base+offset, addr, errno)
					return
				}
			}
		}()
	}
	wg.Wait()
	for i := range 1024 {
		if r.Mem.Read8(base+uint64(i)) != 17 || r.Mem.Read8(base+(1<<20)-mmapPage+uint64(i)) != 31 {
			t.Fatalf("adjacent mmap mutation lost a write at byte %d", i)
		}
	}
	if errno := r.guestMunmap(base, 1<<20); errno != 0 {
		t.Fatal(errno)
	}
	_, regions := r.Mem.SnapshotRegions()
	for _, region := range regions {
		if isMmapRegion(region) {
			t.Fatalf("backing at %#x was retained", region.Start)
		}
	}
}

func TestMmapAddressValidation(t *testing.T) {
	r := &Runtime{Mem: mem.New()}
	if _, errno := r.guestMmap(0, ^uint64(0)&^4095, 0, 0, -1, 0); errno != errENOMEM {
		t.Fatalf("oversized reservation returned errno=%d", errno)
	}
	if _, errno := r.guestMmap(mem.ImportBase-1, mmapPage, 3, mmapFixed, -1, 0); errno != errEINVAL {
		t.Fatalf("unaligned fixed mmap returned errno=%d", errno)
	}
	if errno := r.guestMunmap(^uint64(0)&^4095, mmapPage); errno != errEINVAL {
		t.Fatalf("wrapped munmap returned errno=%d", errno)
	}
	if addr, errno := r.guestMmap(0, 1<<20, 3, 0, -1, 0); addr != mem.LargeBase || errno != 0 {
		t.Fatalf("invalid request moved the allocation cursor: address=%#x errno=%d", addr, errno)
	}
}

func TestMmapCopiesFileAndRemappedBytes(t *testing.T) {
	r, call := pthreadRuntime(t)
	fileData := make([]byte, mmapPage+4)
	copy(fileData[mmapPage:], "cdef")
	fd := r.allocFD(&VFSFile{Data: fileData})
	defer r.CloseFD(fd)
	ptr := call("mmap", 0, 3, 3, 2, uint64(fd), mmapPage)
	if data := r.Mem.ReadBytes(ptr, 4); string(data) != "cde\x00" {
		t.Fatalf("file mapping contained %q", data)
	}
	moved := call("mremap", ptr, 4, 1<<20, 1)
	if data := r.Mem.ReadBytes(moved, 4); string(data) != "cde\x00" {
		t.Fatalf("remap contained %q", data)
	}
	if rc := call("munmap", moved, 1<<20); rc != 0 {
		t.Fatalf("munmap of mremap result returned %#x", rc)
	}
	if _, _, kind, ok := r.Mem.ContainInfo(moved); ok {
		t.Fatalf("munmap of mremap result left %s backing", kind)
	}
	if rc := call("munmap", ptr, 3); rc != 0 {
		t.Fatalf("munmap of file mapping returned %#x", rc)
	}
}
