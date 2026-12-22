package linux

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/png"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/x86"
	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/netbus"
)

// IsLinuxBinary reports whether data is an x86 (EM_386) or x86_64 (EM_X86_64) ELF binary,
// or a .tar.gz / .zip bundle containing an x86/x86_64 Linux executable (and not an APK/IPA/HAP).
func IsLinuxBinary(data []byte) bool {
	if isRawX86ELF(data) {
		return true
	}
	if _, _, ok := ExtractLinuxArchive(data); ok {
		return true
	}
	return false
}

func isRawX86ELF(data []byte) bool {
	if len(data) < 52 || data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
		return false
	}
	if elf.Data(data[5]) != elf.ELFDATA2LSB {
		return false
	}
	etype := elf.Type(binary.LittleEndian.Uint16(data[16:18]))
	emach := elf.Machine(binary.LittleEndian.Uint16(data[18:20]))
	if etype != elf.ET_EXEC && etype != elf.ET_DYN {
		return false
	}
	return emach == elf.EM_X86_64 || emach == elf.EM_386
}

// ExtractLinuxArchive unpacks a .tar.gz / .tar / .zip bundle if it contains an x86/x86_64 Linux ELF executable
// (skipping Android APKs, iOS IPAs, HarmonyOS HAPs, and Windows PE archives).
func ExtractLinuxArchive(data []byte) (elfBytes []byte, vfsFiles map[string][]byte, ok bool) {
	if len(data) < 4 {
		return nil, nil, false
	}
	// Check ZIP
	if data[0] == 'P' && data[1] == 'K' {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, nil, false
		}
		for _, f := range zr.File {
			n := f.Name
			if n == "AndroidManifest.xml" || n == "classes.dex" || n == "BundleConfig.pb" ||
				n == "module.json" || n == "module.json5" || n == "config.json" || n == "pack.info" ||
				(strings.HasPrefix(n, "Payload/") && strings.Contains(n, ".app/")) ||
				strings.HasSuffix(strings.ToLower(n), ".exe") || strings.HasSuffix(strings.ToLower(n), ".apk") {
				return nil, nil, false
			}
		}
		files := map[string][]byte{}
		var bestName string
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || f.UncompressedSize64 > 128<<20 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			clean := "/" + strings.TrimPrefix(path.Clean("/"+f.Name), "/")
			files[clean] = b
			if isRawX86ELF(b) && !strings.HasSuffix(strings.ToLower(clean), ".so") && !strings.Contains(strings.ToLower(clean), ".so.") {
				if bestName == "" || len(clean) < len(bestName) {
					bestName = clean
					elfBytes = b
				}
			}
		}
		if len(elfBytes) > 0 {
			return elfBytes, files, true
		}
		return nil, nil, false
	}

	// Check GZIP tar (.tar.gz / .tgz) or raw .gz ELF
	var tarReader io.Reader
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, nil, false
		}
		defer gz.Close()
		unz, err := io.ReadAll(io.LimitReader(gz, 128<<20))
		if err != nil {
			return nil, nil, false
		}
		if isRawX86ELF(unz) {
			return unz, nil, true
		}
		tarReader = bytes.NewReader(unz)
	} else if len(data) > 512 && string(data[257:262]) == "ustar" {
		tarReader = bytes.NewReader(data)
	}
	if tarReader != nil {
		tr := tar.NewReader(tarReader)
		files := map[string][]byte{}
		var bestName string
		for {
			hdr, err := tr.Next()
			if err != nil {
				break
			}
			if hdr.Typeflag == tar.TypeReg && hdr.Size <= 128<<20 {
				b, _ := io.ReadAll(tr)
				clean := "/" + strings.TrimPrefix(path.Clean("/"+hdr.Name), "/")
				files[clean] = b
				if isRawX86ELF(b) && !strings.HasSuffix(strings.ToLower(clean), ".so") && !strings.Contains(strings.ToLower(clean), ".so.") {
					if bestName == "" || len(clean) < len(bestName) {
						bestName = clean
						elfBytes = b
					}
				}
			}
		}
		if len(elfBytes) > 0 {
			return elfBytes, files, true
		}
	}
	return nil, nil, false
}

type fdKind uint8

const (
	fdStdin fdKind = iota + 1
	fdStdout
	fdStderr
	fdFile
	fdDir
	fdDevNull
	fdDevZero
	fdDevRandom
	fdDevFB0
	fdPipeR
	fdPipeW
	fdEvent
	fdSocket
)

type openFD struct {
	kind    fdKind
	path    string
	pos     int64
	flags   int
	dirRead bool
	pipeBuf *bytes.Buffer
	sock    *linuxSocket
}

type UIExport struct {
	Arch       string   `json:"arch"` // "x86_64" | "i386"
	ExecPath   string   `json:"execPath"`
	Args       []string `json:"args"`
	Cwd        string   `json:"cwd"`
	Stdout     string   `json:"stdout"`
	Stderr     string   `json:"stderr"`
	Exited     bool     `json:"exited"`
	ExitCode   int      `json:"exitCode"`
	Steps      uint64   `json:"steps"`
	HasFB        bool     `json:"hasFramebuffer"`
	FBWidth      int32    `json:"fbWidth,omitempty"`
	FBHeight     int32    `json:"fbHeight,omitempty"`
	FrameDataURI string   `json:"frameDataUri,omitempty"`
}

// Runtime executes standard 32-bit (i386) and 64-bit (x86_64) POSIX Linux ELF binaries.
type Runtime struct {
	mu       sync.Mutex
	Mem      *mem.Memory
	CPU      *x86.CPU
	Mode64   bool
	ArchName string
	ExecName string
	Args     []string
	EnvVars  []string
	Cwd      string

	Files map[string][]byte
	Dirs  map[string]bool
	fds   map[int]*openFD
	nextFD int

	stdinBuf  bytes.Buffer
	stdoutBuf bytes.Buffer
	stderrBuf bytes.Buffer

	brkBase uint64
	brkCur  uint64
	mmapCur uint64

	// Dynamic symbol trampolines for dynamically linked glibc / musl ELFs
	nextTramp   uint64
	trampByAddr map[uint64]string
	symByAddr   map[string]uint64
	errnoAddr   uint64
	optindAddr  uint64
	optargAddr  uint64
	environAddr uint64
	initFuncs   []uint64
	entryPoint  uint64
	phdrAddr    uint64
	phentSize   uint64
	phnum       uint64
	tlsImage    []byte
	tlsMemSize  uint64
	tlsAlign    uint64

	// Optional /dev/fb0 Linux Framebuffer -> WasmAny Canvas2D
	Canvas2D *gpu.Canvas2D
	FBWidth  int32
	FBHeight int32
	fbAddr   uint64
	fbDirty  bool

	NetDialer   netbus.Dialer
	dnsHostIP   map[string]uint32
	dnsIPHost   map[uint32]string
	dnsFIFO     []string
	nextSynthIP uint32
	rawPkgBytes []byte

	StartTime  time.Time
	LogFunc    func(msg string)
	OnUIUpdate func()
	OnVFSWrite func(op, path string, data []byte)
}

func NewRuntime(elfOrArchive []byte, execName string, args []string, envVars []string) (*Runtime, error) {
	elfBytes := elfOrArchive
	var extraFiles map[string][]byte
	if !isRawX86ELF(elfBytes) {
		eb, vf, ok := ExtractLinuxArchive(elfOrArchive)
		if !ok {
			return nil, fmt.Errorf("not a valid x86 / x86_64 Linux ELF executable")
		}
		elfBytes = eb
		extraFiles = vf
	}

	mode64 := elf.Class(elfBytes[4]) == elf.ELFCLASS64
	var m *mem.Memory
	if mode64 {
		m = mem.New()
	} else {
		m = mem.New32()
	}
	cpu := x86.New(m, mode64)
	arch := "x86_64"
	if !mode64 {
		arch = "i386"
	}
	if execName == "" {
		execName = "app"
	}
	if !strings.HasPrefix(execName, "/") {
		execName = "/usr/local/bin/" + path.Base(execName)
	}
	if len(args) == 0 {
		args = []string{execName}
	} else if path.Base(args[0]) != path.Base(execName) && args[0] != execName {
		args = append([]string{execName}, args...)
	}
	if len(envVars) == 0 {
		envVars = []string{
			"PATH=/usr/local/bin:/usr/bin:/bin",
			"HOME=/root",
			"USER=root",
			"LOGNAME=root",
			"TERM=xterm-256color",
			"LANG=C.UTF-8",
			"LC_ALL=C.UTF-8",
		}
	}

	rt := &Runtime{
		Mem:         m,
		CPU:         cpu,
		Mode64:      mode64,
		ArchName:    arch,
		ExecName:    execName,
		Args:        args,
		EnvVars:     envVars,
		Cwd:         "/root",
		Files:       make(map[string][]byte),
		Dirs:        make(map[string]bool),
		fds:         make(map[int]*openFD),
		nextFD:      3,
		nextTramp:   cpu.TrampolineBase,
		trampByAddr: make(map[uint64]string),
		symByAddr:   make(map[string]uint64),
		FBWidth:     640,
		FBHeight:    480,
		Canvas2D:    gpu.NewCanvas2D(nil, 640, 480),
		StartTime:   time.Now(),
		rawPkgBytes: elfOrArchive,
	}
	if mode64 {
		rt.mmapCur = 0x400000000
	} else {
		rt.mmapCur = 0x50000000
	}

	// Seed standard POSIX filesystem layout
	for _, d := range []string{"/", "/bin", "/usr", "/usr/bin", "/usr/local", "/usr/local/bin", "/lib", "/lib64", "/etc", "/tmp", "/var", "/root", "/proc", "/proc/self", "/dev", "/Shared"} {
		rt.mkdirAllLocked(d)
	}
	rt.Files["/etc/hostname"] = []byte("wasmany-linux\n")
	rt.Files["/etc/passwd"] = []byte("root:x:0:0:root:/root:/bin/sh\n")
	rt.Files["/etc/group"] = []byte("root:x:0:\n")
	rt.Files["/etc/os-release"] = []byte("NAME=\"WasmAny POSIX Linux\"\nID=wasmany\nVERSION_ID=\"6.12\"\nPRETTY_NAME=\"WasmAny x86_64 POSIX Linux\"\n")
	rt.Files["/proc/version"] = []byte("Linux version 6.12.0-wasmany (gcc 12.2.0) #1 SMP PREEMPT_DYNAMIC x86_64\n")
	rt.Files["/proc/cpuinfo"] = []byte("processor\t: 0\nvendor_id\t: GenuineIntel\ncpu family\t: 6\nmodel name\t: WasmAny Virtual x86_64 CPU\ncpu MHz\t\t: 3200.000\ncache size\t: 16384 KB\nflags\t\t: fpu tsc msr pae cx8 cmov mmx fxsr sse sse2 ssse3 sse4_1 sse4_2 popcnt avx bmi1 bmi2\n\n")
	rt.Files["/proc/meminfo"] = []byte("MemTotal:        1048576 kB\nMemFree:          786432 kB\nMemAvailable:     917504 kB\n")
	rt.Files[execName] = elfBytes
	for k, v := range extraFiles {
		rt.mkdirAllLocked(path.Dir(k))
		rt.Files[k] = v
	}

	rt.fds[0] = &openFD{kind: fdStdin, path: "/dev/stdin"}
	rt.fds[1] = &openFD{kind: fdStdout, path: "/dev/stdout"}
	rt.fds[2] = &openFD{kind: fdStderr, path: "/dev/stderr"}

	cpu.OnSyscall = rt.handleSyscall
	cpu.OnTrampoline = rt.handleTrampoline
	cpu.OnYield = func() {
		time.Sleep(time.Millisecond)
	}

	if err := rt.loadELF(elfBytes); err != nil {
		return nil, err
	}
	rt.setupTLSAndStack()
	return rt, nil
}

func (r *Runtime) mkdirAllLocked(p string) {
	clean := path.Clean("/" + p)
	r.Dirs["/"] = true
	cur := ""
	for _, seg := range strings.Split(strings.Trim(clean, "/"), "/") {
		if seg == "" {
			continue
		}
		cur += "/" + seg
		r.Dirs[cur] = true
	}
}

func (r *Runtime) resolvePath(p string) string {
	if p == "" {
		return r.Cwd
	}
	if !strings.HasPrefix(p, "/") {
		p = r.Cwd + "/" + p
	}
	clean := path.Clean(p)
	if clean == "/proc/self/exe" {
		return r.ExecName
	}
	return clean
}

type genericPhdr struct {
	Type   elf.ProgType
	Flags  elf.ProgFlag
	Off    uint64
	Vaddr  uint64
	Filesz uint64
	Memsz  uint64
	Align  uint64
}

func (r *Runtime) loadELF(data []byte) error {
	var etype elf.Type
	var entry uint64
	var phoff, phentsize, phnum uint64
	var progs []genericPhdr

	if r.Mode64 {
		etype = elf.Type(binary.LittleEndian.Uint16(data[16:18]))
		entry = binary.LittleEndian.Uint64(data[24:32])
		phoff = binary.LittleEndian.Uint64(data[32:40])
		phentsize = uint64(binary.LittleEndian.Uint16(data[54:56]))
		phnum = uint64(binary.LittleEndian.Uint16(data[56:58]))
		if phnum == 0 || phoff+phnum*phentsize > uint64(len(data)) {
			return fmt.Errorf("invalid ELF64 phdr table")
		}
		for i := uint64(0); i < phnum; i++ {
			off := phoff + i*phentsize
			progs = append(progs, genericPhdr{
				Type:   elf.ProgType(binary.LittleEndian.Uint32(data[off : off+4])),
				Flags:  elf.ProgFlag(binary.LittleEndian.Uint32(data[off+4 : off+8])),
				Off:    binary.LittleEndian.Uint64(data[off+8 : off+16]),
				Vaddr:  binary.LittleEndian.Uint64(data[off+16 : off+24]),
				Filesz: binary.LittleEndian.Uint64(data[off+32 : off+40]),
				Memsz:  binary.LittleEndian.Uint64(data[off+40 : off+48]),
				Align:  binary.LittleEndian.Uint64(data[off+48 : off+56]),
			})
		}
	} else {
		etype = elf.Type(binary.LittleEndian.Uint16(data[16:18]))
		entry = uint64(binary.LittleEndian.Uint32(data[24:28]))
		phoff = uint64(binary.LittleEndian.Uint32(data[28:32]))
		phentsize = uint64(binary.LittleEndian.Uint16(data[42:44]))
		phnum = uint64(binary.LittleEndian.Uint16(data[44:46]))
		if phnum == 0 || phoff+phnum*phentsize > uint64(len(data)) {
			return fmt.Errorf("invalid ELF32 phdr table")
		}
		for i := uint64(0); i < phnum; i++ {
			off := phoff + i*phentsize
			progs = append(progs, genericPhdr{
				Type:   elf.ProgType(binary.LittleEndian.Uint32(data[off : off+4])),
				Off:    uint64(binary.LittleEndian.Uint32(data[off+4 : off+8])),
				Vaddr:  uint64(binary.LittleEndian.Uint32(data[off+8 : off+12])),
				Filesz: uint64(binary.LittleEndian.Uint32(data[off+16 : off+20])),
				Memsz:  uint64(binary.LittleEndian.Uint32(data[off+20 : off+24])),
				Flags:  elf.ProgFlag(binary.LittleEndian.Uint32(data[off+24 : off+28])),
				Align:  uint64(binary.LittleEndian.Uint32(data[off+28 : off+32])),
			})
		}
	}

	var minV, maxV uint64 = ^uint64(0), 0
	var dynProg *genericPhdr
	for i := range progs {
		p := &progs[i]
		switch p.Type {
		case elf.PT_LOAD:
			if p.Memsz == 0 {
				continue
			}
			lo := p.Vaddr &^ 0xfff
			hi := (p.Vaddr + p.Memsz + 0xfff) &^ 0xfff
			if lo < minV {
				minV = lo
			}
			if hi > maxV {
				maxV = hi
			}
		case elf.PT_DYNAMIC:
			dynProg = p
		case elf.PT_TLS:
			if p.Off+p.Filesz <= uint64(len(data)) {
				r.tlsImage = make([]byte, p.Filesz)
				copy(r.tlsImage, data[p.Off:p.Off+p.Filesz])
			}
			r.tlsMemSize = p.Memsz
			r.tlsAlign = p.Align
			if r.tlsAlign == 0 {
				r.tlsAlign = 8
			}
		}
	}
	if minV == ^uint64(0) || maxV <= minV {
		return fmt.Errorf("ELF has no PT_LOAD segments")
	}

	var loadBias uint64
	if etype == elf.ET_DYN {
		if r.Mode64 {
			loadBias = 0x555555554000 - minV
		} else {
			loadBias = 0x08048000 - minV
		}
	}

	span := maxV - minV
	imgBuf := make([]byte, span)
	for _, p := range progs {
		if p.Type != elf.PT_LOAD || p.Filesz == 0 {
			continue
		}
		end := p.Off + p.Filesz
		if end > uint64(len(data)) {
			end = uint64(len(data))
		}
		dstOff := p.Vaddr - minV
		if dstOff < uint64(len(imgBuf)) {
			copy(imgBuf[dstOff:], data[p.Off:end])
		}
		if p.Type == elf.PT_LOAD && p.Off <= phoff && phoff < p.Off+p.Filesz {
			r.phdrAddr = loadBias + p.Vaddr + (phoff - p.Off)
		}
	}

	mappedBase := minV + loadBias
	r.Mem.Map(mappedBase, imgBuf, "linux-elf")
	if r.phdrAddr == 0 {
		// Map phdr explicitly if not covered by PT_LOAD
		phBytes := make([]byte, phnum*phentsize)
		copy(phBytes, data[phoff:phoff+phnum*phentsize])
		phAddr := mappedBase + span
		r.Mem.Map(phAddr, phBytes, "linux-phdr")
		r.phdrAddr = phAddr
		span += (uint64(len(phBytes)) + 0xfff) &^ 0xfff
	}
	r.phentSize = phentsize
	r.phnum = phnum
	r.entryPoint = entry + loadBias

	// Set up generous brk arena right above the executable image (16 MiB)
	r.brkBase = (mappedBase + span + 0x10000) &^ 0xfff
	r.brkCur = r.brkBase
	r.Mem.Map(r.brkBase, make([]byte, 16*1024*1024), "linux-brk")

	// Allocate libc global data variables before applying dynamic relocations
	r.initLibcGlobals()

	if dynProg != nil {
		r.applyDynamicRelocs(data, loadBias, dynProg)
	}
	return nil
}

func (r *Runtime) allocTrampoline(sym string) uint64 {
	if addr, ok := r.symByAddr[sym]; ok {
		return addr
	}
	addr := r.nextTramp
	r.nextTramp += 8
	r.trampByAddr[addr] = sym
	r.symByAddr[sym] = addr
	return addr
}

func (r *Runtime) applyDynamicRelocs(rawELF []byte, loadBias uint64, dyn *genericPhdr) {
	f, err := elf.NewFile(bytes.NewReader(rawELF))
	if err != nil {
		return
	}
	defer f.Close()

	dynsyms, _ := f.DynamicSymbols()
	resolveSym := func(symIdx uint32) (uint64, uint64, string) {
		if symIdx == 0 || int(symIdx-1) >= len(dynsyms) {
			return 0, 0, ""
		}
		sym := dynsyms[symIdx-1]
		name := sym.Name
		if at := strings.IndexByte(name, '@'); at > 0 {
			name = name[:at]
		}
		if sym.Section != elf.SHN_UNDEF && sym.Value != 0 {
			return sym.Value + loadBias, sym.Size, name
		}
		if gAddr, ok := r.lookupLibcDataGlobal(name); ok {
			return gAddr, sym.Size, name
		}
		return r.allocTrampoline(name), sym.Size, name
	}

	if r.Mode64 {
		for _, sec := range f.Sections {
			if sec.Type != elf.SHT_RELA {
				continue
			}
			b, serr := sec.Data()
			if serr != nil {
				continue
			}
			for off := 0; off+24 <= len(b); off += 24 {
				rOff := binary.LittleEndian.Uint64(b[off : off+8])
				rInfo := binary.LittleEndian.Uint64(b[off+8 : off+16])
				rAdd := int64(binary.LittleEndian.Uint64(b[off+16 : off+24]))
				rType := uint32(rInfo & 0xffffffff)
				symIdx := uint32(rInfo >> 32)
				target := rOff + loadBias
				switch rType {
				case 8: // R_X86_64_RELATIVE
					r.Mem.Write64(target, uint64(int64(loadBias)+rAdd))
				case 1, 6, 7: // R_X86_64_64, R_X86_64_GLOB_DAT, R_X86_64_JUMP_SLOT
					sAddr, _, _ := resolveSym(symIdx)
					r.Mem.Write64(target, uint64(int64(sAddr)+rAdd))
				case 5: // R_X86_64_COPY
					sAddr, sSize, _ := resolveSym(symIdx)
					if sAddr != 0 && sSize > 0 {
						if sl := r.Mem.ReadBytes(sAddr, sSize); len(sl) > 0 {
							r.Mem.WriteBytes(target, sl)
						}
					}
				case 18: // R_X86_64_TPOFF64
					tlsAligned := (r.tlsMemSize + 15) &^ 15
					r.Mem.Write64(target, uint64(-int64(tlsAligned)+rAdd))
				}
			}
		}
	} else {
		for _, sec := range f.Sections {
			if sec.Type != elf.SHT_REL {
				continue
			}
			b, serr := sec.Data()
			if serr != nil {
				continue
			}
			for off := 0; off+8 <= len(b); off += 8 {
				rOff := uint64(binary.LittleEndian.Uint32(b[off : off+4]))
				rInfo := binary.LittleEndian.Uint32(b[off+4 : off+8])
				rType := rInfo & 0xff
				symIdx := rInfo >> 8
				target := rOff + loadBias
				addend := r.Mem.Read32(target)
				switch rType {
				case 8: // R_386_RELATIVE
					r.Mem.Write32(target, uint32(loadBias)+addend)
				case 1: // R_386_32
					sAddr, _, _ := resolveSym(symIdx)
					r.Mem.Write32(target, uint32(sAddr)+addend)
				case 6, 7: // R_386_GLOB_DAT, R_386_JMP_SLOT
					sAddr, _, _ := resolveSym(symIdx)
					r.Mem.Write32(target, uint32(sAddr))
				case 2: // R_386_PC32
					sAddr, _, _ := resolveSym(symIdx)
					r.Mem.Write32(target, uint32(sAddr)+addend-uint32(target))
				case 5: // R_386_COPY
					sAddr, sSize, _ := resolveSym(symIdx)
					if sAddr != 0 && sSize > 0 {
						if sl := r.Mem.ReadBytes(sAddr, sSize); len(sl) > 0 {
							r.Mem.WriteBytes(target, sl)
						}
					}
				}
			}
		}
	}

	// Collect .init_array functions
	if sec := f.Section(".init_array"); sec != nil {
		if b, serr := sec.Data(); serr == nil {
			stride := 8
			if !r.Mode64 {
				stride = 4
			}
			for off := 0; off+stride <= len(b); off += stride {
				var fn uint64
				if r.Mode64 {
					fn = binary.LittleEndian.Uint64(b[off : off+8])
				} else {
					fn = uint64(binary.LittleEndian.Uint32(b[off : off+4]))
				}
				// Note: .init_array slots were already relocated in guest memory via R_X86_64_RELATIVE!
				memSlot := sec.Addr + loadBias + uint64(off)
				if r.Mode64 {
					fn = r.Mem.Read64(memSlot)
				} else {
					fn = uint64(r.Mem.Read32(memSlot))
				}
				if fn != 0 && fn != ^uint64(0) && fn != 0xffffffff {
					r.initFuncs = append(r.initFuncs, fn)
				}
			}
		}
	}
}

func (r *Runtime) setupTLSAndStack() {
	// 1. Set up initial TLS block (Variant II for x86_64 & i386: TLS data lies at negative offsets from TCB pointer!)
	tlsBlockSize := (r.tlsMemSize + 63) &^ 63
	tcbBase := r.Mem.TLSAddr() + tlsBlockSize + 64
	if len(r.tlsImage) > 0 {
		tlsStart := tcbBase - ((r.tlsMemSize + 15) &^ 15)
		r.Mem.WriteBytes(tlsStart, r.tlsImage)
	}
	if r.Mode64 {
		r.Mem.Write64(tcbBase, tcbBase)               // %fs:0x00 self-pointer
		r.Mem.Write64(tcbBase+0x10, tcbBase)          // dtv/self
		r.Mem.Write64(tcbBase+0x28, 0x9e3779b97f4a7c00) // %fs:0x28 stack protector canary (trailing NUL byte)
		r.CPU.FSBase = tcbBase
	} else {
		r.Mem.Write32(tcbBase, uint32(tcbBase))
		r.Mem.Write32(tcbBase+0x14, 0x9e377900) // %gs:0x14 stack canary
		r.CPU.GSBase = tcbBase
	}

	// 2. Map synthetic [vdso] page for fast __vdso_clock_gettime / gettimeofday / time
	var vdsoAddr uint64 = 0x7ffff7ffa000
	if !r.Mode64 {
		vdsoAddr = 0x7fffe000
	}
	vdsoPage := make([]byte, 4096)
	if !r.Mode64 {
		// __kernel_vsyscall at vdsoAddr + 0x400: int 0x80; ret
		vdsoPage[0x400] = 0xCD
		vdsoPage[0x401] = 0x80
		vdsoPage[0x402] = 0xC3
	}
	r.Mem.Map(vdsoAddr, vdsoPage, "[vdso]")

	// 3. Build System V initial stack: argc, argv..., NULL, envp..., NULL, auxv...
	argPtrs := make([]uint64, len(r.Args))
	for i, a := range r.Args {
		argPtrs[i] = r.Mem.AllocCString(a)
	}
	envPtrs := make([]uint64, len(r.EnvVars))
	for i, e := range r.EnvVars {
		envPtrs[i] = r.Mem.AllocCString(e)
	}
	// Populate guest `environ` pointer array too
	wordSz := uint64(8)
	if !r.Mode64 {
		wordSz = 4
	}
	envTable := r.Mem.Calloc(uint64(len(envPtrs)+1), wordSz)
	for i, ep := range envPtrs {
		if r.Mode64 {
			r.Mem.Write64(envTable+uint64(i)*8, ep)
		} else {
			r.Mem.Write32(envTable+uint64(i)*4, uint32(ep))
		}
	}
	if r.environAddr != 0 {
		if r.Mode64 {
			r.Mem.Write64(r.environAddr, envTable)
		} else {
			r.Mem.Write32(r.environAddr, uint32(envTable))
		}
	}

	rand16 := r.Mem.Malloc(16)
	r.Mem.Write64(rand16, 0x0123456789abcdef)
	r.Mem.Write64(rand16+8, 0xfedcba9876543210)
	platStr := r.Mem.AllocCString(r.ArchName)
	execFnStr := r.Mem.AllocCString(r.ExecName)

	type auxPair struct{ k, v uint64 }
	auxv := []auxPair{
		{3, r.phdrAddr},   // AT_PHDR
		{4, r.phentSize},  // AT_PHENT
		{5, r.phnum},      // AT_PHNUM
		{6, 4096},         // AT_PAGESZ
		{7, 0},            // AT_BASE
		{8, 0},            // AT_FLAGS
		{9, r.entryPoint}, // AT_ENTRY
		{11, 0},           // AT_UID
		{12, 0},           // AT_EUID
		{13, 0},           // AT_GID
		{14, 0},           // AT_EGID
		{15, platStr},     // AT_PLATFORM
		{16, 0x178bfbff},  // AT_HWCAP
		{17, 100},         // AT_CLKTCK
		{23, 0},           // AT_SECURE
		{25, rand16},      // AT_RANDOM
		{31, execFnStr},   // AT_EXECFN
	}
	if !r.Mode64 {
		auxv = append(auxv, auxPair{32, vdsoAddr + 0x400}) // AT_SYSINFO (__kernel_vsyscall)
	}
	auxv = append(auxv, auxPair{0, 0}) // AT_NULL

	totalWords := 1 + len(argPtrs) + 1 + len(envPtrs) + 1 + len(auxv)*2
	sp := (r.Mem.StackTop() - 256 - uint64(totalWords)*wordSz) &^ 0xf
	cur := sp
	writeWord := func(v uint64) {
		if r.Mode64 {
			r.Mem.Write64(cur, v)
			cur += 8
		} else {
			r.Mem.Write32(cur, uint32(v))
			cur += 4
		}
	}
	writeWord(uint64(len(argPtrs)))
	for _, ap := range argPtrs {
		writeWord(ap)
	}
	writeWord(0)
	for _, ep := range envPtrs {
		writeWord(ep)
	}
	writeWord(0)
	for _, ax := range auxv {
		writeWord(ax.k)
		writeWord(ax.v)
	}

	r.CPU.Reg[x86.RSP] = sp
	r.CPU.Reg[x86.RDX] = 0 // rtld_fini = NULL so CRT skips dynamic loader destructor
	r.CPU.RIP = r.entryPoint
}

// Run executes the loaded Linux binary until exit or MaxSteps.
func (r *Runtime) Run() error {
	err := r.CPU.Run()
	r.FlushFramebuffer()
	if r.OnUIUpdate != nil {
		r.OnUIUpdate()
	}
	return err
}

func (r *Runtime) SendStdin(input string) {
	r.mu.Lock()
	r.stdinBuf.WriteString(input)
	r.mu.Unlock()
}

func (r *Runtime) FlushFramebuffer() {
	if r.fbAddr == 0 || !r.fbDirty || r.Canvas2D == nil {
		return
	}
	r.fbDirty = false
	byteLen := uint64(r.FBWidth) * uint64(r.FBHeight) * 4
	if sl, ok := r.Mem.Slice(r.fbAddr, byteLen); ok {
		rgba := make([]byte, len(sl))
		// Linux /dev/fb0 BGRA -> RGBA conversion
		for i := 0; i+3 < len(sl); i += 4 {
			rgba[i+0] = sl[i+2]
			rgba[i+1] = sl[i+1]
			rgba[i+2] = sl[i+0]
			rgba[i+3] = 0xff
		}
		bmpID := r.Canvas2D.UploadBitmap(r.FBWidth, r.FBHeight, rgba)
		r.Canvas2D.DrawBitmap(bmpID, 0, 0, float32(r.FBWidth), float32(r.FBHeight), 0, 0, float32(r.FBWidth), float32(r.FBHeight), 1.0)
		r.Canvas2D.Present()
	}
}

func encodeLinuxFBToPNG(pix []byte, w, h int32) string {
	if w <= 0 || h <= 0 || len(pix) < int(w)*int(h)*4 {
		return ""
	}
	img := &image.NRGBA{Pix: pix[:int(w)*int(h)*4], Stride: int(w) * 4, Rect: image.Rect(0, 0, int(w), int(h))}
	var buf bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func (r *Runtime) ExportUI() UIExport {
	r.mu.Lock()
	defer r.mu.Unlock()
	var fbURI string
	if r.fbAddr != 0 && r.FBWidth > 0 && r.FBHeight > 0 {
		byteLen := uint64(r.FBWidth) * uint64(r.FBHeight) * 4
		if sl, ok := r.Mem.Slice(r.fbAddr, byteLen); ok {
			rgba := make([]byte, len(sl))
			for i := 0; i+3 < len(sl); i += 4 {
				rgba[i+0] = sl[i+2]
				rgba[i+1] = sl[i+1]
				rgba[i+2] = sl[i+0]
				rgba[i+3] = 0xff
			}
			fbURI = encodeLinuxFBToPNG(rgba, r.FBWidth, r.FBHeight)
		}
	}
	return UIExport{
		Arch:         r.ArchName,
		ExecPath:     r.ExecName,
		Args:         r.Args,
		Cwd:          r.Cwd,
		Stdout:       r.stdoutBuf.String(),
		Stderr:       r.stderrBuf.String(),
		Exited:       r.CPU.Exited || r.CPU.Halted,
		ExitCode:     r.CPU.ExitCode,
		Steps:        r.CPU.Steps,
		HasFB:        r.fbAddr != 0,
		FBWidth:      r.FBWidth,
		FBHeight:     r.FBHeight,
		FrameDataURI: fbURI,
	}
}

func (r *Runtime) ListVFS(dir string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	cleanDir := path.Clean("/" + dir)
	seen := map[string]bool{}
	var out []map[string]any
	prefix := cleanDir
	if prefix != "/" {
		prefix += "/"
	}
	for d := range r.Dirs {
		if d == cleanDir || !strings.HasPrefix(d, prefix) {
			continue
		}
		rest := strings.TrimPrefix(d, prefix)
		if strings.Contains(rest, "/") || rest == "" || seen[rest] {
			continue
		}
		seen[rest] = true
		out = append(out, map[string]any{"name": rest, "path": path.Join(cleanDir, rest), "isDir": true, "size": 0})
	}
	for f, b := range r.Files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		if strings.Contains(rest, "/") || rest == "" || seen[rest] {
			continue
		}
		seen[rest] = true
		out = append(out, map[string]any{"name": rest, "path": f, "isDir": false, "size": len(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return out
}

// Close releases all open sockets and background reader goroutines owned by r.
func (r *Runtime) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	var socks []*linuxSocket
	for _, ofd := range r.fds {
		if ofd != nil && ofd.sock != nil {
			socks = append(socks, ofd.sock)
		}
	}
	r.mu.Unlock()
	for _, s := range socks {
		s.Close()
	}
}

// RestartWithArgs re-initializes and runs the ELF binary cleanly with new CLI argv and optional initial stdin,
// preserving any user-created files in VFS and the configured NetDialer.
func (r *Runtime) RestartWithArgs(args []string, initialStdin string) (*Runtime, error) {
	r.Close()
	argv := args
	if len(argv) == 0 {
		argv = []string{r.ExecName}
	} else if argv[0] != r.ExecName {
		argv = append([]string{r.ExecName}, argv...)
	}
	fresh, err := NewRuntime(r.rawPkgBytes, r.ExecName, argv, r.EnvVars)
	if err != nil {
		return nil, err
	}
	fresh.NetDialer = r.NetDialer
	fresh.LogFunc = r.LogFunc
	fresh.OnUIUpdate = r.OnUIUpdate
	fresh.OnVFSWrite = r.OnVFSWrite
	fresh.Canvas2D = r.Canvas2D
	r.mu.Lock()
	for k, v := range r.Files {
		if _, exists := fresh.Files[k]; !exists {
			fresh.Files[k] = v
		}
	}
	for d := range r.Dirs {
		fresh.Dirs[d] = true
	}
	r.mu.Unlock()
	if initialStdin != "" {
		fresh.SendStdin(initialStdin)
	}
	_ = fresh.Run()
	return fresh, nil
}
