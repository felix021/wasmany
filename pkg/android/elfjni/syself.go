package elfjni

import (
	"encoding/binary"
	"fmt"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

// buildSyntheticELF64 constructs a valid, self-consistent AArch64 ELF64 shared object
// image containing ELF header, PT_LOAD + PT_DYNAMIC program headers, .dynsym, .dynstr,
// .hash, .text (executable AArch64 stubs), and standard section headers (.shstrtab,
// .dynsym, .dynstr, .dynamic, .text).
//
// Mounting synthetic /apex/com.android.runtime/lib64/bionic/libc.so and /system/lib64/libart.so
// in both VFS and guest memory (matching /proc/self/maps) allows Android apps, security SDKs,
// and packers that inspect system ELFs on disk or in memory (fake_dlopen / integrity checks)
// to parse genuine ELF structures without failing.
func buildSyntheticELF64(soname string, symNames []string, svcNums map[string]uint16, trapAddrs map[string]uint64) []byte {
	// Layout (all 16-byte / page aligned, total 0x4000 = 16 KiB):
	//   0x0000: ELF64 Header (64 bytes)
	//   0x0040: Program Headers (2 * 56 = 112 bytes: PT_LOAD + PT_DYNAMIC)
	//   0x0100: .hash (SysV hash table)
	//   0x0400: .dynsym (24 bytes per symbol; index 0 = STN_UNDEF)
	//   0x1000: .dynstr (NUL-terminated strings)
	//   0x2000: .dynamic (16 bytes per entry)
	//   0x2400: .text (16 bytes per symbol stub: either MOV X8,#nr; SVC #0; RET or NOP; RET)
	//   0x3800: .shstrtab
	//   0x3A00: Section Headers (6 * 64 = 384 bytes)
	const (
		totalSize   = 0x4000
		phOff       = 0x0040
		hashOff     = 0x0100
		dynsymOff   = 0x0400
		dynstrOff   = 0x1000
		dynamicOff  = 0x2000
		textOff     = 0x2400
		shstrtabOff = 0x3800
		shOff       = 0x3A00
	)
	img := make([]byte, totalSize)

	// Build .dynstr
	dynstr := []byte{0}
	addDynStr := func(s string) uint32 {
		off := uint32(len(dynstr))
		dynstr = append(dynstr, []byte(s)...)
		dynstr = append(dynstr, 0)
		return off
	}
	sonameOff := addDynStr(soname)
	symStrOffs := make([]uint32, len(symNames))
	for i, name := range symNames {
		symStrOffs[i] = addDynStr(name)
	}
	copy(img[dynstrOff:], dynstr)

	// Build .dynsym (index 0 is STN_UNDEF, symbols are 1..N) and .text stubs
	numSyms := len(symNames) + 1
	for i, name := range symNames {
		symIdx := i + 1
		off := dynsymOff + symIdx*24
		stubVA := uint64(textOff + i*16)
		binary.LittleEndian.PutUint32(img[off:off+4], symStrOffs[i])
		img[off+4] = (1 << 4) | 2                          // STB_GLOBAL | STT_FUNC
		img[off+5] = 0                                     // STV_DEFAULT
		binary.LittleEndian.PutUint16(img[off+6:off+8], 5) // shndx = .text (section 5)
		binary.LittleEndian.PutUint64(img[off+8:off+16], stubVA)
		binary.LittleEndian.PutUint64(img[off+16:off+24], 16)

		// Emit real AArch64 function body at stubVA (16 bytes per symbol)
		if trapAddr, hasTrap := trapAddrs[name]; hasTrap && trapAddr != 0 {
			// LDR X16, [PC, #8] (0x58000050); BR X16 (0xd61f0200); .quad trapAddr
			binary.LittleEndian.PutUint32(img[stubVA:stubVA+4], 0x58000050)
			binary.LittleEndian.PutUint32(img[stubVA+4:stubVA+8], 0xd61f0200)
			binary.LittleEndian.PutUint64(img[stubVA+8:stubVA+16], trapAddr)
		} else if nr, hasSVC := svcNums[name]; hasSVC {
			// MOVZ X8, #nr  (0xd2800008 | (nr << 5))
			binary.LittleEndian.PutUint32(img[stubVA:stubVA+4], 0xd2800008|(uint32(nr)<<5))
			// SVC #0        (0xd4000001)
			binary.LittleEndian.PutUint32(img[stubVA+4:stubVA+8], 0xd4000001)
			// RET           (0xd65f03c0)
			binary.LittleEndian.PutUint32(img[stubVA+8:stubVA+12], 0xd65f03c0)
			// NOP           (0xd503201f)
			binary.LittleEndian.PutUint32(img[stubVA+12:stubVA+16], 0xd503201f)
		} else {
			// MOV X0, #0 ; RET ; NOP ; NOP
			binary.LittleEndian.PutUint32(img[stubVA:stubVA+4], 0xd2800000)
			binary.LittleEndian.PutUint32(img[stubVA+4:stubVA+8], 0xd65f03c0)
			binary.LittleEndian.PutUint32(img[stubVA+8:stubVA+12], 0xd503201f)
			binary.LittleEndian.PutUint32(img[stubVA+12:stubVA+16], 0xd503201f)
		}
	}

	// Build SysV .hash (1 bucket chaining 1 -> 2 -> ... -> N -> 0)
	binary.LittleEndian.PutUint32(img[hashOff:hashOff+4], 1)
	binary.LittleEndian.PutUint32(img[hashOff+4:hashOff+8], uint32(numSyms))
	if len(symNames) > 0 {
		binary.LittleEndian.PutUint32(img[hashOff+8:hashOff+12], 1) // bucket[0] = 1
		for i := 1; i < len(symNames); i++ {
			binary.LittleEndian.PutUint32(img[hashOff+12+i*4:hashOff+16+i*4], uint32(i+1))
		}
	}

	// Build .dynamic
	dynEnts := [][2]uint64{
		{14, uint64(sonameOff)},   // DT_SONAME
		{4, hashOff},              // DT_HASH
		{5, dynstrOff},            // DT_STRTAB
		{10, uint64(len(dynstr))}, // DT_STRSZ
		{6, dynsymOff},            // DT_SYMTAB
		{11, 24},                  // DT_SYMENT
		{0, 0},                    // DT_NULL
	}
	for i, de := range dynEnts {
		off := dynamicOff + i*16
		binary.LittleEndian.PutUint64(img[off:off+8], de[0])
		binary.LittleEndian.PutUint64(img[off+8:off+16], de[1])
	}
	dynamicSize := uint64(len(dynEnts) * 16)

	// Build .shstrtab
	shstr := []byte{0}
	addShStr := func(s string) uint32 {
		off := uint32(len(shstr))
		shstr = append(shstr, []byte(s)...)
		shstr = append(shstr, 0)
		return off
	}
	shNameShstr := addShStr(".shstrtab")
	shNameHash := addShStr(".hash")
	shNameDynsym := addShStr(".dynsym")
	shNameDynstr := addShStr(".dynstr")
	shNameText := addShStr(".text")
	shNameDyn := addShStr(".dynamic")
	shNameSymtab := addShStr(".symtab")
	copy(img[shstrtabOff:], shstr)

	// Build Section Headers (8 entries: 0=NULL, 1=.shstrtab, 2=.hash, 3=.dynsym, 4=.dynstr, 5=.text, 6=.dynamic, 7=.symtab)
	writeShdr := func(idx int, name uint32, typ uint32, flags, addr, off, size uint64, link, info uint32, align, entsz uint64) {
		o := shOff + idx*64
		binary.LittleEndian.PutUint32(img[o:o+4], name)
		binary.LittleEndian.PutUint32(img[o+4:o+8], typ)
		binary.LittleEndian.PutUint64(img[o+8:o+16], flags)
		binary.LittleEndian.PutUint64(img[o+16:o+24], addr)
		binary.LittleEndian.PutUint64(img[o+24:o+32], off)
		binary.LittleEndian.PutUint64(img[o+32:o+40], size)
		binary.LittleEndian.PutUint32(img[o+40:o+44], link)
		binary.LittleEndian.PutUint32(img[o+44:o+48], info)
		binary.LittleEndian.PutUint64(img[o+48:o+56], align)
		binary.LittleEndian.PutUint64(img[o+56:o+64], entsz)
	}
	writeShdr(1, shNameShstr, 3, 0, 0, shstrtabOff, uint64(len(shstr)), 0, 0, 1, 0)
	writeShdr(2, shNameHash, 5, 2, hashOff, hashOff, uint64(12+numSyms*4), 3, 0, 8, 4)
	writeShdr(3, shNameDynsym, 11, 2, dynsymOff, dynsymOff, uint64(numSyms*24), 4, 1, 8, 24)
	writeShdr(4, shNameDynstr, 3, 2, dynstrOff, dynstrOff, uint64(len(dynstr)), 0, 0, 1, 0)
	writeShdr(5, shNameText, 1, 6, textOff, textOff, uint64(len(symNames)*16), 0, 0, 16, 0)
	writeShdr(6, shNameDyn, 6, 3, dynamicOff, dynamicOff, dynamicSize, 4, 0, 8, 16)
	writeShdr(7, shNameSymtab, 2, 0, 0, dynsymOff, uint64(numSyms*24), 4, 1, 8, 24)

	// Build ELF64 Header
	copy(img[0:4], []byte{0x7f, 'E', 'L', 'F'})
	img[4] = 2                                       // ELFCLASS64
	img[5] = 1                                       // ELFDATA2LSB
	img[6] = 1                                       // EV_CURRENT
	binary.LittleEndian.PutUint16(img[16:18], 3)     // ET_DYN
	binary.LittleEndian.PutUint16(img[18:20], 183)   // EM_AARCH64
	binary.LittleEndian.PutUint32(img[20:24], 1)     // EV_CURRENT
	binary.LittleEndian.PutUint64(img[32:40], phOff) // e_phoff
	binary.LittleEndian.PutUint64(img[40:48], shOff) // e_shoff
	binary.LittleEndian.PutUint16(img[52:54], 64)    // e_ehsize
	binary.LittleEndian.PutUint16(img[54:56], 56)    // e_phentsize
	binary.LittleEndian.PutUint16(img[56:58], 2)     // e_phnum
	binary.LittleEndian.PutUint16(img[58:60], 64)    // e_shentsize
	binary.LittleEndian.PutUint16(img[60:62], 8)     // e_shnum
	binary.LittleEndian.PutUint16(img[62:64], 1)     // e_shstrndx = 1 (.shstrtab)

	// Build Program Headers
	writePhdr := func(idx int, typ, flags uint32, off, vaddr, filesz, memsz, align uint64) {
		o := phOff + idx*56
		binary.LittleEndian.PutUint32(img[o:o+4], typ)
		binary.LittleEndian.PutUint32(img[o+4:o+8], flags)
		binary.LittleEndian.PutUint64(img[o+8:o+16], off)
		binary.LittleEndian.PutUint64(img[o+16:o+24], vaddr)
		binary.LittleEndian.PutUint64(img[o+24:o+32], vaddr)
		binary.LittleEndian.PutUint64(img[o+32:o+40], filesz)
		binary.LittleEndian.PutUint64(img[o+40:o+48], memsz)
		binary.LittleEndian.PutUint64(img[o+48:o+56], align)
	}
	writePhdr(0, 1, 5, 0, 0, totalSize, totalSize, 0x1000)                  // PT_LOAD (R-X)
	writePhdr(1, 2, 6, dynamicOff, dynamicOff, dynamicSize, dynamicSize, 8) // PT_DYNAMIC

	return img
}

func (r *Runtime) mountSystemELFs() {
	// Back host trampoline range [ImportBase, ImportBase+256KiB) with valid AArch64 RET (0xd65f03c0) words
	// so callers inspecting function prologues on JNI/libc pointers never read unmapped zero instructions.
	trampStubs := make([]byte, 0x40000)
	for off := 0; off+4 <= len(trampStubs); off += 4 {
		binary.LittleEndian.PutUint32(trampStubs[off:off+4], 0xd65f03c0)
	}
	r.Mem.Map(mem.ImportBase, trampStubs, "sys:trampolines")
	libcSyms := []string{
		"open", "open64", "__open_2", "openat", "openat64", "__openat_2", "__openat",
		"close", "__close", "___close", "read", "__read", "write", "__write",
		"pread", "pread64", "__pread64", "lseek", "lseek64", "__lseek",
		"mmap", "mmap64", "__mmap2", "munmap", "mprotect", "madvise",
		"fstat", "__fstat", "stat", "lstat", "fstatat", "access", "faccessat",
		"readlink", "readlinkat", "getpid", "gettid", "getuid", "geteuid",
		"clone", "prctl", "ptrace", "kill", "tgkill", "rt_sigaction",
		"fopen", "fclose", "fread", "fwrite", "fgets", "fseek", "ftell",
		"memcpy", "memmove", "memset", "strcmp", "strncmp", "strlen", "strstr", "strchr", "strrchr",
		"malloc", "calloc", "realloc", "free", "dlopen", "dlsym", "dlclose",
		"__system_property_get", "syscall",
	}
	libcSVCs := map[string]uint16{
		"openat":     56,
		"openat64":   56,
		"__openat_2": 56,
		"__openat":   56,
		"close":      57,
		"__close":    57,
		"___close":   57,
		"read":       63,
		"__read":     63,
		"write":      64,
		"__write":    64,
		"pread":      67,
		"pread64":    67,
		"__pread64":  67,
		"lseek":      62,
		"lseek64":    62,
		"__lseek":    62,
		"fstat":      80,
		"__fstat":    80,
		"fstatat":    79,
		"faccessat":  48,
		"readlinkat": 78,
		"mmap":       222,
		"mmap64":     222,
		"__mmap2":    222,
		"munmap":     215,
		"mprotect":   226,
		"madvise":    233,
		"getpid":     172,
		"gettid":     178,
		"getuid":     174,
		"geteuid":    175,
		"prctl":      167,
		"kill":       129,
		"tgkill":     131,
	}
	// Register 64-bit / fortified / internal Bionic aliases BEFORE building synthetic libc traps
	aliasSym := func(dst, srcSym string) {
		r.trapMu.RLock()
		tramp, hasTramp := r.symTramp[srcSym]
		var fn TrapFunc
		var isLeaf bool
		if hasTramp {
			fn = r.traps[tramp]
			isLeaf = r.leafTraps[tramp]
		}
		r.trapMu.RUnlock()
		if fn != nil {
			r.trapMu.RLock()
			_, exists := r.symTramp[dst]
			r.trapMu.RUnlock()
			if !exists {
				if isLeaf {
					r.regLeaf(dst, fn)
				} else {
					r.regSym(dst, fn)
				}
			}
		}
	}
	aliasSym("open64", "open")
	aliasSym("__open_2", "open")
	aliasSym("openat64", "openat")
	aliasSym("__openat_2", "openat")
	aliasSym("__openat", "openat")
	aliasSym("__close", "close")
	aliasSym("___close", "close")
	aliasSym("__read", "read")
	aliasSym("__write", "write")
	aliasSym("pread64", "pread")
	aliasSym("__pread64", "pread")
	aliasSym("lseek64", "lseek")
	aliasSym("__lseek", "lseek")
	aliasSym("mmap64", "mmap")
	aliasSym("__mmap2", "mmap")
	aliasSym("__fstat", "fstat")
	aliasSym("rt_sigaction", "sigaction")
	r.trapMu.RLock()
	_, hasCloneSym := r.symTramp["clone"]
	r.trapMu.RUnlock()
	if !hasCloneSym {
		// Bionic C wrapper: int clone(int (*fn)(void*), void* child_stack, int flags, void* arg, ...)
		r.regSym("clone", func(cpu *arm64.CPU) error {
			fnPtr, childStack, flags, arg := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
			ptid, tlsVal, ctid := cpu.X[4], cpu.X[5], cpu.X[6]
			if fnPtr == 0 || childStack == 0 {
				r.setErrno(cpu, errEINVAL)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			tid := r.bionicCloneFunc(cpu, fnPtr, childStack, flags, arg, ptid, tlsVal, ctid)
			if int64(tid) < 0 {
				r.setErrno(cpu, int32(-int64(tid)))
				cpu.X[0] = ^uint64(0)
				return nil
			}
			cpu.X[0] = tid
			return nil
		})
	}

	registerSysTraps := func(base uint64, syms []string, trapFnMap map[string]TrapFunc) {
		r.trapMu.Lock()
		defer r.trapMu.Unlock()
		for i, name := range syms {
			va := base + 0x2400 + uint64(i)*16
			if fn, ok := trapFnMap[name]; ok {
				r.traps[va] = fn
				r.trapNames[va] = name
				if _, exists := r.symTramp[name]; !exists {
					r.symTramp[name] = va
				}
			} else if tramp, ok := r.symTramp[name]; ok {
				if fn, ok2 := r.traps[tramp]; ok2 {
					r.traps[va] = fn
					r.trapNames[va] = name
					if r.leafTraps[tramp] {
						r.leafTraps[va] = true
					}
					continue
				}
			}
			if _, exists := r.traps[va]; !exists {
				r.traps[va] = func(cpu *arm64.CPU) error {
					cpu.X[0] = 0
					return nil
				}
				r.trapNames[va] = name
			}
		}
	}

	libcImg := buildSyntheticELF64("libc.so", libcSyms, libcSVCs, nil)
	// Map at 0x7f80000000 matching /proc/self/maps in hwsim.go
	libcMem := make([]byte, 0x100000)
	copy(libcMem, libcImg)
	r.Mem.Map(0x7f80000000, libcMem, "sys:libc.so")
	r.Mem.Map(0x7f80100000, make([]byte, 0x20000), "sys:libc.so.data")
	registerSysTraps(0x7f80000000, libcSyms, nil)

	// Generic AOSP art::DexFileLoader::OpenCommon / ArtDexFileLoader::Open host bridge.
	openCommonSeq := 0
	openCommonFn := func(cpu *arm64.CPU) error {
		var dexBase, dexSize uint64
		cand := [][2]uint64{
			{cpu.X[0], cpu.X[1]},
			{cpu.X[1], cpu.X[2]},
			{cpu.X[2], cpu.X[3]},
		}
		for _, pair := range cand {
			b, s := pair[0], pair[1]
			if b < 0x10000 || s < 112 || s > 64<<20 {
				continue
			}
			if sl, ok := r.Mem.Slice(b, 8); ok && sl[0] == 'd' && sl[1] == 'e' && sl[2] == 'x' && sl[3] == '\n' {
				dexBase, dexSize = b, s
				break
			}
		}
		if dexBase == 0 {
			for _, pair := range cand {
				b := pair[0]
				if b < 0x10000 {
					continue
				}
				if sl, ok := r.Mem.Slice(b, 40); ok && sl[0] == 'd' && sl[1] == 'e' && sl[2] == 'x' && sl[3] == '\n' {
					sz := uint64(binary.LittleEndian.Uint32(sl[32:36]))
					if sz >= 112 && sz <= 64<<20 {
						dexBase, dexSize = b, sz
						break
					}
				}
			}
		}
		var artDexPtr uint64
		if dexBase != 0 && dexSize >= 112 && r.Env != nil {
			if raw, ok := r.Mem.Slice(dexBase, dexSize); ok {
				key := fmt.Sprintf("%x:%x", dexBase, dexSize)
				fp := dexContentFingerprint(raw)
				r.artDexMu.Lock()
				if r.loadedDexHashes == nil {
					r.loadedDexHashes = make(map[string]uint64)
				}
				prev, already := r.loadedDexHashes[key]
				changed := !already || prev != fp
				if changed {
					r.loadedDexHashes[key] = fp
				}
				r.artDexMu.Unlock()
				if changed {
					openCommonSeq++
					r.Env.LoadDynamicDexBytesLive(fmt.Sprintf("art_open_%d.dex", openCommonSeq), raw)
				}
			}
			if r.Env.AllocArtDexFile != nil {
				artDexPtr = r.Env.AllocArtDexFile(dexBase, dexSize)
			}
		}
		if cpu.X[8] >= 0x10000 {
			if _, ok := r.Mem.Slice(cpu.X[8], 8); ok {
				r.Mem.Write64(cpu.X[8], artDexPtr)
			}
		}
		cpu.X[0] = artDexPtr
		return nil
	}
	openCommonTrap := r.allocTrap("art::DexFileLoader::OpenCommon", openCommonFn)
	artOpenSym1 := "_ZN3art13DexFileLoader10OpenCommonEPKhmS2_mRKNSt3__112basic_stringIcNS3_11char_traitsIcEENS3_9allocatorIcEEEEjPKNS_10OatDexFileEbbPS9_NS3_10unique_ptrINS_16DexFileContainerENS3_14default_deleteISH_EEEEPNS0_12VerifyResultE"
	artOpenSym2 := "_ZN3art13DexFileLoader10OpenCommonENSt3__110shared_ptrINS_16DexFileContainerEEEPKhmRKNS1_12basic_stringIcNS1_11char_traitsIcEENS1_9allocatorIcEEEENS1_8optionalIjEEPKNS_10OatDexFileEbbPSC_PNS_22DexFileLoaderErrorCodeE"
	artOpenSym3 := "_ZNK3art16ArtDexFileLoader4OpenEPKhmRKNSt3__112basic_stringIcNS3_11char_traitsIcEENS3_9allocatorIcEEEEjPKNS_10OatDexFileEbbPS9_"
	artOpenSym4 := "_ZN3art7DexFile10OpenMemoryEPKhmRKNSt3__112basic_stringIcNS2_11char_traitsIcEENS2_9allocatorIcEEEEjPNS_6MemMapEPKNS_10OatDexFileEPS8_"
	artTraps := map[string]uint64{
		artOpenSym1: openCommonTrap,
		artOpenSym2: openCommonTrap,
		artOpenSym3: openCommonTrap,
		artOpenSym4: openCommonTrap,
	}
	artTrapFns := map[string]TrapFunc{
		artOpenSym1: openCommonFn,
		artOpenSym2: openCommonFn,
		artOpenSym3: openCommonFn,
		artOpenSym4: openCommonFn,
	}

	artSyms := []string{
		"JNI_CreateJavaVM", "JNI_GetCreatedJavaVMs", "JNI_GetDefaultJavaVMInitArgs",
		"_ZN3art7Runtime9instance_E",
		"_ZNK3art7Runtime21IsVerificationEnabledEv",
		"_ZN3art7Runtime21SetVerificationEnabledEb",
		"_ZN3art7Runtime22SetHiddenApiEnforcementPolicyENS_9hiddenapi17EnforcementPolicyE",
		"_ZN3art7Runtime14GetClassLinkerEv",
		"_ZNK3art7Runtime9GetJavaVMEv",
		"_ZN3art10ThreadList10SuspendAllEPKcb",
		"_ZN3art10ThreadList9ResumeAllEv",
		"_ZN3art11ClassLinker19RegisterDexFileLockedERKNS_7DexFileENS_6ObjPtrINS_6mirror8DexCacheEEE",
		artOpenSym4,
		artOpenSym1,
		artOpenSym2,
		artOpenSym3,
	}
	artImg := buildSyntheticELF64("libart.so", artSyms, nil, artTraps)
	artMem := make([]byte, 0x80000)
	copy(artMem, artImg)
	// Point art::Runtime::instance_ slot (symbol index 4 -> stub offset textOff + 3*16) to a synthetic Runtime struct
	binary.LittleEndian.PutUint64(artMem[0x2400+3*16:0x2400+3*16+8], 0x7f80240000)
	r.Mem.Map(0x7f80200000, artMem, "sys:libart.so")
	registerSysTraps(0x7f80200000, artSyms, artTrapFns)

	dexfileSyms := []string{
		artOpenSym4,
		artOpenSym1,
		artOpenSym2,
		artOpenSym3,
	}
	dexfileImg := buildSyntheticELF64("libdexfile.so", dexfileSyms, nil, artTraps)
	dexfileMem := make([]byte, 0x40000)
	copy(dexfileMem, dexfileImg)
	r.Mem.Map(0x7f80300000, dexfileMem, "sys:libdexfile.so")
	registerSysTraps(0x7f80300000, dexfileSyms, artTrapFns)

	linkerSyms := []string{
		"dlopen", "dlsym", "dlclose", "dlerror", "dladdr", "dl_iterate_phdr",
		"android_dlopen_ext", "__loader_dlopen", "__loader_dlsym", "__loader_android_dlopen_ext",
		"__dl__Z8__dlopenPKciPKv",
		"__dl__Z9do_dlopenPKciPK17android_dlextinfoPv",
		"__dl__Z9do_dlopenPKciPK17android_dlextinfoPKv",
		"__dl__ZL10dlopen_extPKciPK17android_dlextinfoPv",
		"__dl__ZL10dlopen_extPKciPK17android_dlextinfoPKv",
		"__dl__Z8do_dlsymPvPKcS1_PKvPS_",
		"rtld_db_dlactivity",
		"__dl_rtld_db_dlactivity",
	}
	linkerImg := buildSyntheticELF64("linker64", linkerSyms, nil, nil)
	linkerMem := make([]byte, 0x40000)
	copy(linkerMem, linkerImg)
	r.Mem.Map(0x7f80400000, linkerMem, "sys:linker64")
	registerSysTraps(0x7f80400000, linkerSyms, nil)

	registerSysMod := func(key, fullPath string, base, size uint64, syms []string) {
		symMap := make(map[string]uint64, len(syms))
		for i, s := range syms {
			symMap[s] = base + 0x2400 + uint64(i)*16
		}
		r.mu.Lock()
		if _, exists := r.LoadedLibs[key]; !exists {
			r.LoadedLibs[key] = &LoadedELF{
				Name:        key,
				NameAddr:    r.Mem.AllocCString(fullPath),
				Base:        base,
				End:         base + size,
				PhdrAddr:    base + 0x40,
				Phnum:       2,
				Symbols:     symMap,
				IsSynthetic: true,
			}
		}
		r.mu.Unlock()
	}
	registerSysMod("c", "/apex/com.android.runtime/lib64/bionic/libc.so", 0x7f80000000, 0x120000, libcSyms)
	registerSysMod("art", "/system/lib64/libart.so", 0x7f80200000, 0x80000, artSyms)
	registerSysMod("dexfile", "/apex/com.android.art/lib64/libdexfile.so", 0x7f80300000, 0x40000, dexfileSyms)
	registerSysMod("linker64", "/system/bin/linker64", 0x7f80400000, 0x40000, linkerSyms)

	if r.Env != nil && r.Env.VFS != nil {
		r.Env.VFS.MountReadOnly("/apex/com.android.runtime/lib64/bionic/libc.so", libcImg)
		r.Env.VFS.MountReadOnly("/system/lib64/libc.so", libcImg)
		r.Env.VFS.MountReadOnly("/system/lib64/libart.so", artImg)
		r.Env.VFS.MountReadOnly("/apex/com.android.art/lib64/libart.so", artImg)
		r.Env.VFS.MountReadOnly("/apex/com.android.art/lib64/libdexfile.so", dexfileImg)
		r.Env.VFS.MountReadOnly("/system/lib64/libdexfile.so", dexfileImg)
		r.Env.VFS.MountReadOnly("/system/bin/linker64", linkerImg)
		r.Env.VFS.MountReadOnly("/apex/com.android.runtime/bin/linker64", linkerImg)
		r.Env.VFS.MountReadOnly("/system/bin/app_process64", linkerImg)
	}

}
