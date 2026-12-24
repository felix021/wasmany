package macho

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func buildMinimalARM64MachO(entryOff uint64, withLegacyBind bool) []byte {
	ncmds := uint32(3)
	sizeofcmds := uint32(72 + (72 + 80) + 24)
	if withLegacyBind {
		ncmds = 4
		sizeofcmds += 48
	}
	page := make([]byte, 0x4000)
	binary.LittleEndian.PutUint32(page[0:4], 0xfeedfacf) // MH_MAGIC_64
	binary.LittleEndian.PutUint32(page[4:8], 0x0100000c) // CPU_TYPE_ARM64
	binary.LittleEndian.PutUint32(page[12:16], 0x2)      // MH_EXECUTE
	binary.LittleEndian.PutUint32(page[16:20], ncmds)
	binary.LittleEndian.PutUint32(page[20:24], sizeofcmds)
	binary.LittleEndian.PutUint32(page[24:28], 0x00200085) // MH_PIE

	off := 32
	// Command 1: LC_SEGMENT_64 (__TEXT) at vmaddr 0x100000000, filesize 0x1000
	binary.LittleEndian.PutUint32(page[off:off+4], 0x19)
	binary.LittleEndian.PutUint32(page[off+4:off+8], 72)
	copy(page[off+8:off+24], "__TEXT")
	binary.LittleEndian.PutUint64(page[off+24:off+32], 0x100000000)
	binary.LittleEndian.PutUint64(page[off+32:off+40], 0x1000)
	binary.LittleEndian.PutUint64(page[off+40:off+48], 0)
	binary.LittleEndian.PutUint64(page[off+48:off+56], 0x1000)
	binary.LittleEndian.PutUint32(page[off+56:off+60], 5)
	binary.LittleEndian.PutUint32(page[off+60:off+64], 5)
	off += 72

	// Command 2: LC_SEGMENT_64 (__DATA, index 1) at vmaddr 0x100001000, fileoff 0x1000, filesize 0x1000
	binary.LittleEndian.PutUint32(page[off:off+4], 0x19)
	binary.LittleEndian.PutUint32(page[off+4:off+8], 72+80)
	copy(page[off+8:off+24], "__DATA")
	binary.LittleEndian.PutUint64(page[off+24:off+32], 0x100001000)
	binary.LittleEndian.PutUint64(page[off+32:off+40], 0x1000)
	binary.LittleEndian.PutUint64(page[off+40:off+48], 0x1000)
	binary.LittleEndian.PutUint64(page[off+48:off+56], 0x1000)
	binary.LittleEndian.PutUint32(page[off+56:off+60], 3)
	binary.LittleEndian.PutUint32(page[off+60:off+64], 3)
	binary.LittleEndian.PutUint32(page[off+64:off+68], 1) // nsects = 1
	sect := page[off+72 : off+152]
	copy(sect[0:16], "__mod_init_func")
	copy(sect[16:32], "__DATA")
	binary.LittleEndian.PutUint64(sect[32:40], 0x100001020)
	binary.LittleEndian.PutUint64(sect[40:48], 8)
	binary.LittleEndian.PutUint32(sect[48:52], 0x1020)
	binary.LittleEndian.PutUint32(sect[64:68], 0x9) // S_MOD_INIT_FUNC_POINTERS
	binary.LittleEndian.PutUint64(page[0x1020:0x1028], 0x100000800)
	off += 72 + 80

	// Command 3: LC_MAIN (0x80000028)
	binary.LittleEndian.PutUint32(page[off:off+4], 0x80000028)
	binary.LittleEndian.PutUint32(page[off+4:off+8], 24)
	binary.LittleEndian.PutUint64(page[off+8:off+16], entryOff)
	off += 24

	if withLegacyBind {
		var bindOps bytes.Buffer
		bindOps.WriteByte(0x51) // BIND_OPCODE_SET_TYPE_IMM | 1
		bindOps.WriteByte(0x71) // BIND_OPCODE_SET_SEGMENT_AND_OFFSET_ULEB | 1
		bindOps.WriteByte(0x00)
		bindOps.WriteByte(0x40) // BIND_OPCODE_SET_SYMBOL_TRAILING_FLAGS_IMM
		bindOps.WriteString("_malloc")
		bindOps.WriteByte(0x00)
		bindOps.WriteByte(0x90) // BIND_OPCODE_DO_BIND
		bindOps.WriteByte(0x00) // BIND_OPCODE_DONE
		copy(page[0x2000:], bindOps.Bytes())

		binary.LittleEndian.PutUint32(page[off:off+4], 0x80000022) // LC_DYLD_INFO_ONLY
		binary.LittleEndian.PutUint32(page[off+4:off+8], 48)
		binary.LittleEndian.PutUint32(page[off+16:off+20], 0x2000)
		binary.LittleEndian.PutUint32(page[off+20:off+24], uint32(bindOps.Len()))
	}
	binary.LittleEndian.PutUint32(page[entryOff:entryOff+4], 0xd65f03c0) // RET
	return page
}

func TestV067FatMachOUnwrapAndLegacyDyldBind(t *testing.T) {
	armSlice := buildMinimalARM64MachO(0x600, true)

	fat := make([]byte, 0x100+len(armSlice))
	binary.BigEndian.PutUint32(fat[0:4], 0xcafebabe)
	binary.BigEndian.PutUint32(fat[4:8], 2)
	binary.BigEndian.PutUint32(fat[8:12], 0x01000007) // CPU_TYPE_X86_64
	binary.BigEndian.PutUint32(fat[16:20], 0x80)
	binary.BigEndian.PutUint32(fat[20:24], 16)
	binary.BigEndian.PutUint32(fat[28:32], 0x0100000c) // CPU_TYPE_ARM64
	binary.BigEndian.PutUint32(fat[36:40], 0x100)
	binary.BigEndian.PutUint32(fat[40:44], uint32(len(armSlice)))
	copy(fat[0x100:], armSlice)

	const wantMallocStub = uint64(0x7ff0001230)
	m := mem.New()
	img, err := Load(fat, m, func(sym *ImportSym) (uint64, bool) {
		if sym != nil && sym.Name == "_malloc" {
			return wantMallocStub, true
		}
		return 0x7ff0009990, true
	})
	if err != nil {
		t.Fatalf("Load Fat Mach-O failed: %v", err)
	}
	if img.EntryPoint != 0x100000600 {
		t.Fatalf("EntryPoint = 0x%x, want 0x100000600", img.EntryPoint)
	}
	if len(img.InitFuncs) != 1 || img.InitFuncs[0] != 0x100000800 {
		t.Fatalf("InitFuncs = %x, want [0x100000800]", img.InitFuncs)
	}
	if got := m.Read64(0x100001000); got != wantMallocStub {
		t.Fatalf("LC_DYLD_INFO_ONLY bound pointer = 0x%x, want 0x%x", got, wantMallocStub)
	}
}

func TestV068B4WeakBindPreservesInImageRebasedVtableAndOverridesHostData(t *testing.T) {
	page := buildMinimalARM64MachO(0x600, true)

	// Pre-populate two weak slots in __DATA:
	// - offset 0x10 (VA 0x100001010): in-image C++ weak vtable pointer 0x100000940 (must NOT be clobbered)
	// - offset 0x18 (VA 0x100001018): weak external host symbol (should resolve via resolveData)
	const inImageVtableVA = uint64(0x100000940)
	const hostStrongDataVA = uint64(0x7ff0005500)
	binary.LittleEndian.PutUint64(page[0x1010:0x1018], inImageVtableVA)
	binary.LittleEndian.PutUint64(page[0x1018:0x1020], inImageVtableVA)

	var weakOps bytes.Buffer
	weakOps.WriteByte(0x51) // BIND_OPCODE_SET_TYPE_IMM | POINTER
	weakOps.WriteByte(0x71) // BIND_OPCODE_SET_SEGMENT_AND_OFFSET_ULEB | seg 1 (__DATA)
	weakOps.WriteByte(0x10) // offset 0x10
	weakOps.WriteByte(0x40) // BIND_OPCODE_SET_SYMBOL_TRAILING_FLAGS_IMM
	weakOps.WriteString("__ZTVN3app10WeakWidgetE")
	weakOps.WriteByte(0x00)
	weakOps.WriteByte(0x90) // BIND_OPCODE_DO_BIND (advances offset to 0x18)
	weakOps.WriteByte(0x40) // BIND_OPCODE_SET_SYMBOL_TRAILING_FLAGS_IMM
	weakOps.WriteString("__ZN3std5coutE")
	weakOps.WriteByte(0x00)
	weakOps.WriteByte(0x90) // BIND_OPCODE_DO_BIND
	weakOps.WriteByte(0x00) // BIND_OPCODE_DONE
	copy(page[0x2200:], weakOps.Bytes())

	// LC_DYLD_INFO_ONLY starts at header(32) + seg0(72) + seg1(152) + LC_MAIN(24) = 280.
	dyldOff := 32 + 72 + 152 + 24
	binary.LittleEndian.PutUint32(page[dyldOff+24:dyldOff+28], 0x2200) // weak_bind_off
	binary.LittleEndian.PutUint32(page[dyldOff+28:dyldOff+32], uint32(weakOps.Len()))

	m := mem.New()
	_, err := Load(page, m, func(sym *ImportSym) (uint64, bool) {
		if sym != nil && sym.Name == "__ZN3std5coutE" {
			return hostStrongDataVA, true
		}
		return 0, false
	})
	if err != nil {
		t.Fatalf("Load with weak_bind failed: %v", err)
	}
	if got := m.Read64(0x100001010); got != inImageVtableVA {
		t.Fatalf("B4 failed: weak_bind clobbered in-image C++ vtable pointer: got 0x%x, want 0x%x", got, inImageVtableVA)
	}
	if got := m.Read64(0x100001018); got != hostStrongDataVA {
		t.Fatalf("weak_bind failed to apply explicit host override: got 0x%x, want 0x%x", got, hostStrongDataVA)
	}
}

func TestV068H15MalformedMachOBoundsChecksNoPanicOrHang(t *testing.T) {
	// 1. Fat64 wrapping uint64 offset + size.
	fat64 := make([]byte, 64)
	binary.BigEndian.PutUint32(fat64[0:4], 0xcafebabf) // FAT_MAGIC_64
	binary.BigEndian.PutUint32(fat64[4:8], 1)
	binary.BigEndian.PutUint32(fat64[8:12], 0x0100000c)
	binary.BigEndian.PutUint64(fat64[16:24], ^uint64(0)-15)
	binary.BigEndian.PutUint64(fat64[24:32], 32)
	if _, err := Load(fat64, mem.New(), nil); err == nil {
		t.Fatal("expected error on overflowing Fat64 slice offset+size")
	}

	// 2. Truncated LC_SEGMENT_64 (cmdsize < 72).
	badCmd := buildMinimalARM64MachO(0x600, false)
	binary.LittleEndian.PutUint32(badCmd[32+4:32+8], 16) // cmdsize = 16 < 72
	if _, err := Load(badCmd, mem.New(), nil); err == nil {
		t.Fatal("expected error on undersized LC_SEGMENT_64 cmdsize")
	}

	// 3. Overflowing segment fileoff + filesize.
	badSeg := buildMinimalARM64MachO(0x600, false)
	binary.LittleEndian.PutUint64(badSeg[32+40:32+48], ^uint64(0)-3)
	binary.LittleEndian.PutUint64(badSeg[32+48:32+56], 64)
	if _, err := Load(badSeg, mem.New(), nil); err == nil {
		t.Fatal("expected error on wrapping segment fileoff+filesize")
	}

	// 4. Huge ULEB128 repeat count in legacy bind stream must fail immediately without hanging.
	hugeBind := buildMinimalARM64MachO(0x600, true)
	var malOps bytes.Buffer
	malOps.WriteByte(0x71) // seg 1
	malOps.WriteByte(0x00)
	malOps.WriteByte(0x40)
	malOps.WriteString("_free")
	malOps.WriteByte(0x00)
	malOps.WriteByte(0xC0) // BIND_OPCODE_DO_BIND_ULEB_TIMES_SKIPPING_ULEB
	// Encode count = 1<<30 (exceeds segment size / maxRepeat)
	malOps.Write([]byte{0x80, 0x80, 0x80, 0x80, 0x04})
	malOps.WriteByte(0x08)
	malOps.WriteByte(0x00)
	copy(hugeBind[0x2000:], malOps.Bytes())
	dyldOff := 32 + 72 + 152 + 24
	binary.LittleEndian.PutUint32(hugeBind[dyldOff+20:dyldOff+24], uint32(malOps.Len()))
	if _, err := Load(hugeBind, mem.New(), nil); err == nil {
		t.Fatal("expected error on unbounded ULEB128 repeat count in bind stream")
	}

	// 5. Out-of-bounds LC_DYLD_CHAINED_FIXUPS startsOffset / huge importsCount.
	chainedBad := buildMinimalARM64MachO(0x600, false)
	// Replace LC_MAIN + add LC_DYLD_CHAINED_FIXUPS with huge importsCount (10,000,000)
	binary.LittleEndian.PutUint32(chainedBad[16:20], 4)
	binary.LittleEndian.PutUint32(chainedBad[20:24], 72+152+24+16)
	lcOff := 32 + 72 + 152 + 24
	binary.LittleEndian.PutUint32(chainedBad[lcOff:lcOff+4], 0x80000034) // LC_DYLD_CHAINED_FIXUPS
	binary.LittleEndian.PutUint32(chainedBad[lcOff+4:lcOff+8], 16)
	binary.LittleEndian.PutUint32(chainedBad[lcOff+8:lcOff+12], 0x2400)
	binary.LittleEndian.PutUint32(chainedBad[lcOff+12:lcOff+16], 64)
	binary.LittleEndian.PutUint32(chainedBad[0x2400+4:0x2400+8], 28)          // starts_offset
	binary.LittleEndian.PutUint32(chainedBad[0x2400+8:0x2400+12], 28)         // imports_offset
	binary.LittleEndian.PutUint32(chainedBad[0x2400+12:0x2400+16], 0x7fffffff) // huge imports_count
	binary.LittleEndian.PutUint32(chainedBad[0x2400+16:0x2400+20], 1)         // DYLD_CHAINED_IMPORT
	if _, err := Load(chainedBad, mem.New(), nil); err == nil {
		t.Fatal("expected error on huge imports_count in LC_DYLD_CHAINED_FIXUPS")
	}
}

func TestV068ChainedFixupsUnsignedAddendHigh8AndStartMulti(t *testing.T) {
	page := buildMinimalARM64MachO(0x600, false)
	binary.LittleEndian.PutUint32(page[16:20], 4)
	binary.LittleEndian.PutUint32(page[20:24], 72+152+24+16)
	lcOff := 32 + 72 + 152 + 24
	const cfBase = 0x2400
	binary.LittleEndian.PutUint32(page[lcOff:lcOff+4], 0x80000034) // LC_DYLD_CHAINED_FIXUPS
	binary.LittleEndian.PutUint32(page[lcOff+4:lcOff+8], 16)
	binary.LittleEndian.PutUint32(page[lcOff+8:lcOff+12], cfBase)
	binary.LittleEndian.PutUint32(page[lcOff+12:lcOff+16], 0x400)

	// Header at cfBase (28 bytes): starts_offset=32, imports_offset=128, symbols_offset=144, imports_count=1, imports_format=1 (4B)
	binary.LittleEndian.PutUint32(page[cfBase+4:cfBase+8], 32)
	binary.LittleEndian.PutUint32(page[cfBase+8:cfBase+12], 128)
	binary.LittleEndian.PutUint32(page[cfBase+12:cfBase+16], 144)
	binary.LittleEndian.PutUint32(page[cfBase+16:cfBase+20], 1)
	binary.LittleEndian.PutUint32(page[cfBase+20:cfBase+24], 1) // DYLD_CHAINED_IMPORT

	// Import #0 at cfBase+128: lib_ordinal=1, weak=0, name_offset=1 -> "_extBuf"
	binary.LittleEndian.PutUint32(page[cfBase+128:cfBase+132], (1<<9)|1)
	copy(page[cfBase+144+1:], "_extBuf\x00")

	// starts_in_image at cfBase+32: seg_count=2, seg_info_offset[0]=0, seg_info_offset[1]=16 -> cfBase+48
	si := cfBase + 32
	binary.LittleEndian.PutUint32(page[si+0:si+4], 2)
	binary.LittleEndian.PutUint32(page[si+4:si+8], 0)
	binary.LittleEndian.PutUint32(page[si+8:si+12], 16)

	// starts_in_segment for seg 1 (__DATA at fileoff 0x1000, vmaddr 0x100001000) at cfBase+48:
	// Use DYLD_CHAINED_PTR_64 (format=2) + DYLD_CHAINED_PTR_START_MULTI (0x8000 | 1) pointing to overflow array at page_start[1..2]
	ss := cfBase + 48
	binary.LittleEndian.PutUint32(page[ss+0:ss+4], 32)
	binary.LittleEndian.PutUint16(page[ss+4:ss+6], 0x1000)
	binary.LittleEndian.PutUint16(page[ss+6:ss+8], 2) // DYLD_CHAINED_PTR_64 (stride 4)
	binary.LittleEndian.PutUint64(page[ss+8:ss+16], 0x1000)
	binary.LittleEndian.PutUint16(page[ss+20:ss+22], 1)            // page_count = 1
	binary.LittleEndian.PutUint16(page[ss+22:ss+24], 0x8000|1)     // START_MULTI -> index 1
	binary.LittleEndian.PutUint16(page[ss+24:ss+26], 0x0000)       // sub-start 0 at page+0x0
	binary.LittleEndian.PutUint16(page[ss+26:ss+28], 0x8000|0x008) // final sub-start 1 at page+0x8 (0x8000 end marker)

	// Chain 1 at __DATA+0x0 (VA 0x100001000): DYLD_CHAINED_PTR_64 bind ordinal=0, unsigned addend=0x80 (+128, NOT -128!), next=0
	bindSlot := (uint64(1) << 63) | (uint64(0x80) << 24) | 0
	binary.LittleEndian.PutUint64(page[0x1000:0x1008], bindSlot)

	// Chain 2 at __DATA+0x8 (VA 0x100001008): DYLD_CHAINED_PTR_64 rebase target=0x100000500, high8=0xab, next=0
	rebaseSlot := (uint64(0xab) << 36) | 0x100000500
	binary.LittleEndian.PutUint64(page[0x1008:0x1010], rebaseSlot)

	const extBufBase = uint64(0x7ff0004000)
	m := mem.New()
	_, err := Load(page, m, func(sym *ImportSym) (uint64, bool) {
		if sym != nil && sym.Name == "_extBuf" {
			return extBufBase, true
		}
		return 0, false
	})
	if err != nil {
		t.Fatalf("Load chained fixups failed: %v", err)
	}
	if got := m.Read64(0x100001000); got != extBufBase+0x80 {
		t.Fatalf("unsigned 8-bit addend failed: got 0x%x, want 0x%x", got, extBufBase+0x80)
	}
	wantRebase := (uint64(0xab) << 56) | 0x100000500
	if got := m.Read64(0x100001008); got != wantRebase {
		t.Fatalf("START_MULTI + high8 rebase failed: got 0x%x, want 0x%x", got, wantRebase)
	}
}

func TestV068DyldInfoRejectsPagezeroRepeatDoS(t *testing.T) {
	// Crafted Mach-O with huge __PAGEZERO (segIdx=0) + LC_DYLD_INFO_ONLY REBASE_OPCODE_DO_REBASE_ULEB_TIMES
	// targeting segIdx=0 must fail fast instead of looping 2^61 times.
	buf := make([]byte, 0x2000)
	binary.LittleEndian.PutUint32(buf[0:4], 0xfeedfacf)   // MH_MAGIC_64
	binary.LittleEndian.PutUint32(buf[4:8], 0x0100000c)   // CPU_TYPE_ARM64
	binary.LittleEndian.PutUint32(buf[12:16], 6)          // MH_DYLIB
	binary.LittleEndian.PutUint32(buf[16:20], 2)          // 2 load commands: __PAGEZERO + LC_DYLD_INFO_ONLY
	binary.LittleEndian.PutUint32(buf[20:24], 72+48)

	// LC_SEGMENT_64 __PAGEZERO with huge vmsize
	lc0 := 32
	binary.LittleEndian.PutUint32(buf[lc0:lc0+4], 0x19) // LC_SEGMENT_64
	binary.LittleEndian.PutUint32(buf[lc0+4:lc0+8], 72)
	copy(buf[lc0+8:lc0+24], "__PAGEZERO")
	binary.LittleEndian.PutUint64(buf[lc0+24:lc0+32], 0)
	binary.LittleEndian.PutUint64(buf[lc0+32:lc0+40], 0xfffffffffffffff8)

	// LC_DYLD_INFO_ONLY with bind stream at offset 0x1000
	lc1 := lc0 + 72
	binary.LittleEndian.PutUint32(buf[lc1:lc1+4], 0x80000022) // LC_DYLD_INFO_ONLY
	binary.LittleEndian.PutUint32(buf[lc1+4:lc1+8], 48)
	binary.LittleEndian.PutUint32(buf[lc1+16:lc1+20], 0x1000) // bind_off
	binary.LittleEndian.PutUint32(buf[lc1+20:lc1+24], 24)     // bind_size

	// Bind stream: SET_SYMBOL("_x\0"), SET_SEGMENT_AND_OFFSET_ULEB(seg=0, off=0),
	// DO_BIND_ULEB_TIMES_SKIPPING_ULEB(0x1fffffffffffffff, 0), DONE
	bind := []byte{
		0x40, '_', 'x', 0x00,
		0x70, 0x00,
		0xc0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x1f, 0x00,
		0x00,
	}
	copy(buf[0x1000:], bind)

	m := mem.New()
	if _, err := Load(buf, m, nil); err == nil {
		t.Fatal("expected error when LC_DYLD_INFO_ONLY targets unmapped __PAGEZERO")
	}
}
