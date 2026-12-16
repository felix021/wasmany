package win32

import (
	"archive/zip"
	"bytes"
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
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/cpu/x86"
	"github.com/felix021/wasmany/pkg/gpu"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	imageFileMachineI386  = 0x014c
	imageFileMachineAMD64 = 0x8664

	peOptMagic32 = 0x010b
	peOptMagic64 = 0x020b

	imageSubsystemWindowsGUI = 2
	imageSubsystemWindowsCUI = 3
)

// IsWindowsBinary reports whether data is a Win32 (PE32 i386) or Win64 (PE32+ x86_64) .exe,
// or a .zip bundle containing a Win32/Win64 .exe application.
func IsWindowsBinary(data []byte) bool {
	if isRawPE(data) {
		return true
	}
	_, _, _, ok := ExtractWindowsArchive(data)
	return ok
}

func isRawPE(data []byte) bool {
	if len(data) < 0x100 || data[0] != 'M' || data[1] != 'Z' {
		return false
	}
	lfanew := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
	if lfanew < 0x40 || lfanew+26 > len(data) {
		return false
	}
	if string(data[lfanew:lfanew+4]) != "PE\x00\x00" {
		return false
	}
	machine := binary.LittleEndian.Uint16(data[lfanew+4 : lfanew+6])
	return machine == imageFileMachineI386 || machine == imageFileMachineAMD64
}

// ExtractWindowsArchive checks if a .zip contains a Win32/Win64 .exe (+ optional companion DLLs & assets).
func ExtractWindowsArchive(data []byte) (exeName string, exeBytes []byte, files map[string][]byte, ok bool) {
	if len(data) < 22 || data[0] != 'P' || data[1] != 'K' {
		return "", nil, nil, false
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, nil, false
	}
	for _, f := range zr.File {
		if f.Name == "AndroidManifest.xml" || f.Name == "module.json" || f.Name == "module.json5" ||
			(strings.HasPrefix(f.Name, "Payload/") && strings.Contains(f.Name, ".app/")) {
			return "", nil, nil, false
		}
	}
	files = make(map[string][]byte)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 > 256<<20 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		clean := "/" + strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, "\\", "/")), "/")
		files[clean] = b
		if strings.HasSuffix(strings.ToLower(clean), ".exe") && isRawPE(b) {
			if exeName == "" || len(clean) < len(exeName) {
				exeName = clean
				exeBytes = b
			}
		}
	}
	if len(exeBytes) > 0 {
		return exeName, exeBytes, files, true
	}
	return "", nil, nil, false
}

type winTrampoline struct {
	dll      string
	name     string
	cdecl32  bool
	nArgs32  int // number of 32-bit stack DWORDs popped by stdcall RET
	fn       func(r *Runtime, c *x86.CPU) error
	comObj   uint64
	comIface string
	comSlot  int
}

type WinControl struct {
	HWND    uint64 `json:"hwnd"`
	Class   string `json:"class"` // "BUTTON" | "EDIT" | "STATIC" | "LISTBOX"
	Text    string `json:"text"`
	ID      int    `json:"id"`
	X       int32  `json:"x"`
	Y       int32  `json:"y"`
	W       int32  `json:"w"`
	H       int32  `json:"h"`
	Style   uint32 `json:"style"`
	Visible bool   `json:"visible"`
	Checked bool   `json:"checked,omitempty"`
}

type WinMessageBox struct {
	Title   string   `json:"title"`
	Message string   `json:"message"`
	Buttons []string `json:"buttons"`
}

type UIExport struct {
	Arch        string         `json:"arch"`      // "win64" | "win32"
	Subsystem   string         `json:"subsystem"` // "gui" | "console"
	GraphicsAPI string         `json:"graphicsApi,omitempty"` // "gdi" | "d3d9" | "d3d11" | "d3d12"
	WindowTitle string         `json:"windowTitle"`
	Width       int32          `json:"width"`
	Height      int32          `json:"height"`
	Stdout      string         `json:"stdout,omitempty"`
	Stderr      string         `json:"stderr,omitempty"`
	Controls    []WinControl   `json:"controls,omitempty"`
	MessageBox  *WinMessageBox `json:"messageBox,omitempty"`
	FrameDataURI string        `json:"frameDataUri,omitempty"`
	FrameCount   uint64        `json:"frameCount"`
	Steps       uint64         `json:"steps"`
	Exited      bool           `json:"exited"`
	ExitCode    int            `json:"exitCode"`
}

type winWindow struct {
	hwnd     uint64
	parent   uint64
	class    string
	title    string
	wndProc  uint64
	ctrlID   int
	style    uint32
	exStyle  uint32
	x, y     int32
	w, h     int32
	visible  bool
	checked  bool
	needsPaint bool
	userData uint64
}

type winMsg struct {
	hwnd   uint64
	msg    uint32
	wParam uint64
	lParam uint64
}

type gdiObjKind uint8

const (
	gdiBrush gdiObjKind = iota + 1
	gdiPen
	gdiFont
	gdiBitmap
	gdiDC
)

type gdiObj struct {
	kind      gdiObjKind
	colorARGB uint32 // 0xAARRGGBB
	width     int32
	height    int32
	fontSize  int32
	pixels    []byte // RGBA8888 for memory bitmaps / DIB sections
	dibAddr   uint64 // guest address for CreateDIBSection!
	dibBPP    int
	dibTopDown bool
	// DC state
	hwnd      uint64
	selBmp    uint64
	selBrush  uint64
	selPen    uint64
	selFont   uint64
	textColor uint32
	bkColor   uint32
	bkMode    int // 1=TRANSPARENT, 2=OPAQUE
	curX      int32
	curY      int32
}

type winOpenFile struct {
	path  string
	pos   int64
	isDir bool
}

type Runtime struct {
	mu        sync.Mutex
	Mem       *mem.Memory
	CPU       *x86.CPU
	Mode64    bool
	ArchName  string
	Subsystem uint16
	ImageBase uint64
	EntryAddr uint64
	ExePath   string
	CmdLine   string
	Args      []string
	Cwd       string

	Files map[string][]byte
	Dirs  map[string]bool

	// Handles & file descriptors
	openFiles  map[uint64]*winOpenFile
	nextHandle uint64
	stdoutBuf  bytes.Buffer
	stderrBuf  bytes.Buffer

	// TEB / PEB / TLS
	tebAddr       uint64
	pebAddr       uint64
	lastError     uint32
	tlsSlots      map[uint32]uint64
	nextTLSSlot   uint32
	tlsCallbacks  []uint64

	// Trampolines & loaded modules
	nextTramp     uint64
	tramps        map[uint64]*winTrampoline
	apiCache      map[string]uint64 // "dll!func" -> trampAddr
	loadedModules map[string]uint64 // lower(dll) -> base/pseudo-handle

	// CRT globals
	acmdlnAddr  uint64
	wcmdlnAddr  uint64
	argcAddr    uint64
	argvAddr    uint64
	wargvAddr   uint64
	environAddr uint64
	fmodeAddr   uint64
	commodeAddr uint64
	iobAddr     uint64

	// Windowing, GDI & Input
	Canvas2D      *gpu.Canvas2D
	GLES          *gpu.GLESContext
	SurfaceW      int32
	SurfaceH      int32
	Framebuffer   []byte    // RGBA8888 main window pixel buffer
	DepthBuffer   []float32 // Z-buffer for DirectX 9/11/12 3D rendering
	fbDirty       bool
	FrameCount    uint64
	GraphicsAPI   string

	wndClasses    map[string]uint64 // lower(className) -> guest WndProc
	windows       map[uint64]*winWindow
	winOrder      []uint64
	mainHWND      uint64
	nextHWND      uint64
	msgQueue      []winMsg
	quitPosted    bool
	quitCode      int
	activeMsgBox  *WinMessageBox
	timers        map[uint64]uint32
	keyDown       map[int]bool
	mouseX        int32
	mouseY        int32
	mouseButtons  uint32

	gdiObjs       map[uint64]*gdiObj
	nextGDI       uint64

	// DirectX 9 / 11 / 12 state
	dx *dxState

	// Yield control for interactive browser event loops (PeekMessage / Present)
	InBrowserWorker bool
	YieldRequested  bool
	MaxFramesBoot   uint64

	StartTime  time.Time
	LogFunc    func(msg string)
	OnUIUpdate func()
	OnNeedVSync func()
}

func encodeUTF16Z(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	u16 = append(u16, 0)
	out := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(out[i*2:], v)
	}
	return out
}

func (r *Runtime) readWString(addr uint64) string {
	if addr == 0 {
		return ""
	}
	var u16 []uint16
	for i := uint64(0); i < 32768; i++ {
		w := r.Mem.Read16(addr + i*2)
		if w == 0 {
			break
		}
		u16 = append(u16, w)
	}
	return string(utf16.Decode(u16))
}

func (r *Runtime) allocWString(s string) uint64 {
	b := encodeUTF16Z(s)
	p := r.Mem.Malloc(uint64(len(b)))
	r.Mem.WriteBytes(p, b)
	return p
}

func NewRuntime(peOrZip []byte, exeName string, args []string) (*Runtime, error) {
	peBytes := peOrZip
	extraFiles := map[string][]byte{}
	if !isRawPE(peBytes) {
		en, eb, vf, ok := ExtractWindowsArchive(peOrZip)
		if !ok {
			return nil, fmt.Errorf("not a valid Win32 / Win64 PE executable (.exe)")
		}
		peBytes = eb
		extraFiles = vf
		if exeName == "" {
			exeName = path.Base(en)
		}
	}

	lfanew := int(binary.LittleEndian.Uint32(peBytes[0x3c:0x40]))
	machine := binary.LittleEndian.Uint16(peBytes[lfanew+4 : lfanew+6])
	mode64 := machine == imageFileMachineAMD64
	var m *mem.Memory
	if mode64 {
		m = mem.New()
	} else {
		m = mem.New32()
	}
	cpu := x86.New(m, mode64)
	arch := "win64"
	if !mode64 {
		arch = "win32"
	}
	if exeName == "" {
		exeName = "app.exe"
	}
	baseExe := path.Base(strings.ReplaceAll(exeName, "\\", "/"))
	if !strings.HasSuffix(strings.ToLower(baseExe), ".exe") {
		baseExe += ".exe"
	}
	winExePath := `C:\app\` + baseExe
	if len(args) == 0 {
		args = []string{winExePath}
	} else if path.Base(strings.ReplaceAll(args[0], "\\", "/")) != baseExe {
		args = append([]string{winExePath}, args...)
	}
	cmdLine := strings.Join(args, " ")

	rt := &Runtime{
		Mem:           m,
		CPU:           cpu,
		Mode64:        mode64,
		ArchName:      arch,
		ExePath:       winExePath,
		CmdLine:       cmdLine,
		Args:          args,
		Cwd:           "/c/app",
		Files:         make(map[string][]byte),
		Dirs:          make(map[string]bool),
		openFiles:     make(map[uint64]*winOpenFile),
		nextHandle:    0x100,
		tlsSlots:      make(map[uint32]uint64),
		nextTLSSlot:   1,
		nextTramp:     cpu.TrampolineBase,
		tramps:        make(map[uint64]*winTrampoline),
		apiCache:      make(map[string]uint64),
		loadedModules: make(map[string]uint64),
		SurfaceW:      640,
		SurfaceH:      480,
		Canvas2D:      gpu.NewCanvas2D(nil, 640, 480),
		GLES:          gpu.NewGLESContext(nil, 640, 480),
		wndClasses:    make(map[string]uint64),
		windows:       make(map[uint64]*winWindow),
		nextHWND:      0x10010,
		timers:        make(map[uint64]uint32),
		keyDown:       make(map[int]bool),
		gdiObjs:       make(map[uint64]*gdiObj),
		nextGDI:       0x3000,
		MaxFramesBoot: 3,
		StartTime:     time.Now(),
	}
	rt.resizeBuffers(640, 480)
	rt.initStockGDI()
	rt.initDirectXState()

	for _, d := range []string{"/", "/c", "/c/app", "/c/windows", "/c/windows/system32", "/c/temp"} {
		rt.mkdirAll(d)
	}
	rt.Files["/c/app/"+baseExe] = peBytes
	for k, v := range extraFiles {
		dst := "/c/app/" + strings.TrimPrefix(k, "/")
		rt.mkdirAll(path.Dir(dst))
		rt.Files[dst] = v
	}

	cpu.OnTrampoline = rt.handleTrampoline
	cpu.OnYield = func() {
		time.Sleep(time.Millisecond)
	}

	rt.initCRTGlobals()
	if err := rt.loadPE(peBytes, true); err != nil {
		return nil, err
	}
	rt.setupTEBandPEB()
	return rt, nil
}

func (r *Runtime) mkdirAll(p string) {
	clean := path.Clean("/" + p)
	r.Dirs["/"] = true
	cur := ""
	for _, s := range strings.Split(strings.Trim(clean, "/"), "/") {
		if s == "" {
			continue
		}
		cur += "/" + s
		r.Dirs[cur] = true
	}
}

func (r *Runtime) winToVFSPath(wp string) string {
	s := strings.TrimSpace(strings.ReplaceAll(wp, "\\", "/"))
	if len(s) >= 2 && s[1] == ':' {
		drive := strings.ToLower(s[:1])
		s = "/" + drive + "/" + strings.TrimPrefix(s[2:], "/")
	} else if !strings.HasPrefix(s, "/") {
		s = r.Cwd + "/" + s
	}
	return path.Clean(s)
}

func (r *Runtime) resizeBuffers(w, h int32) {
	if w <= 0 {
		w = 640
	}
	if h <= 0 {
		h = 480
	}
	if w > 1920 {
		w = 1920
	}
	if h > 1200 {
		h = 1200
	}
	r.SurfaceW = w
	r.SurfaceH = h
	r.Framebuffer = make([]byte, int(w)*int(h)*4)
	// Fill default Win32 client area background (#1e293b / light gray depending on paint)
	for i := 0; i < len(r.Framebuffer); i += 4 {
		r.Framebuffer[i+0] = 240
		r.Framebuffer[i+1] = 242
		r.Framebuffer[i+2] = 245
		r.Framebuffer[i+3] = 255
	}
	r.DepthBuffer = make([]float32, int(w)*int(h))
	for i := range r.DepthBuffer {
		r.DepthBuffer[i] = 1.0
	}
	if r.Canvas2D != nil {
		r.Canvas2D.Resize(w, h)
	}
}

type peDataDir struct {
	RVA  uint32
	Size uint32
}

func (r *Runtime) loadPE(data []byte, isMainExe bool) error {
	lfanew := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
	numSections := int(binary.LittleEndian.Uint16(data[lfanew+6 : lfanew+8]))
	sizeOptHdr := int(binary.LittleEndian.Uint16(data[lfanew+20 : lfanew+22]))
	optOff := lfanew + 24
	optMagic := binary.LittleEndian.Uint16(data[optOff : optOff+2])
	if (r.Mode64 && optMagic != peOptMagic64) || (!r.Mode64 && optMagic != peOptMagic32) {
		return fmt.Errorf("PE optional header magic mismatch (0x%x vs mode64=%v)", optMagic, r.Mode64)
	}

	entryRVA := binary.LittleEndian.Uint32(data[optOff+16 : optOff+20])
	var prefBase uint64
	var sizeOfImage uint32
	var sizeOfHeaders uint32
	var subsystem uint16
	var numDirs uint32
	var dirOff int

	if r.Mode64 {
		prefBase = binary.LittleEndian.Uint64(data[optOff+24 : optOff+32])
		sizeOfImage = binary.LittleEndian.Uint32(data[optOff+56 : optOff+60])
		sizeOfHeaders = binary.LittleEndian.Uint32(data[optOff+60 : optOff+64])
		subsystem = binary.LittleEndian.Uint16(data[optOff+68 : optOff+70])
		numDirs = binary.LittleEndian.Uint32(data[optOff+108 : optOff+112])
		dirOff = optOff + 112
	} else {
		prefBase = uint64(binary.LittleEndian.Uint32(data[optOff+28 : optOff+32]))
		sizeOfImage = binary.LittleEndian.Uint32(data[optOff+56 : optOff+60])
		sizeOfHeaders = binary.LittleEndian.Uint32(data[optOff+60 : optOff+64])
		subsystem = binary.LittleEndian.Uint16(data[optOff+68 : optOff+70])
		numDirs = binary.LittleEndian.Uint32(data[optOff+92 : optOff+96])
		dirOff = optOff + 96
	}

	if sizeOfImage == 0 || sizeOfImage > 256<<20 {
		return fmt.Errorf("invalid PE SizeOfImage %d", sizeOfImage)
	}
	loadBase := prefBase
	if loadBase == 0 {
		if r.Mode64 {
			loadBase = 0x140000000
		} else {
			loadBase = 0x00400000
		}
	}

	alignedImgSize := (uint64(sizeOfImage) + 0xfff) &^ 0xfff
	imgBuf := make([]byte, alignedImgSize)
	hdrCopy := min(int(sizeOfHeaders), len(data), len(imgBuf))
	copy(imgBuf[:hdrCopy], data[:hdrCopy])

	secOff := optOff + sizeOptHdr
	for i := 0; i < numSections; i++ {
		sh := secOff + i*40
		if sh+40 > len(data) {
			break
		}
		vAddr := binary.LittleEndian.Uint32(data[sh+12 : sh+16])
		rawSz := binary.LittleEndian.Uint32(data[sh+16 : sh+20])
		rawPtr := binary.LittleEndian.Uint32(data[sh+20 : sh+24])
		if rawSz > 0 && int(rawPtr) < len(data) && uint64(vAddr) < uint64(len(imgBuf)) {
			endRaw := min(int(rawPtr+rawSz), len(data))
			endDst := min(int(vAddr)+endRaw-int(rawPtr), len(imgBuf))
			copy(imgBuf[int(vAddr):endDst], data[int(rawPtr):int(rawPtr)+(endDst-int(vAddr))])
		}
	}

	r.Mem.Map(loadBase, imgBuf, "pe-image")

	var dirs [16]peDataDir
	for i := uint32(0); i < numDirs && i < 16; i++ {
		d := dirOff + int(i)*8
		if d+8 <= len(data) {
			dirs[i] = peDataDir{
				RVA:  binary.LittleEndian.Uint32(data[d : d+4]),
				Size: binary.LittleEndian.Uint32(data[d+4 : d+8]),
			}
		}
	}

	// Base Relocations (Directory 5) if loadBase != prefBase
	if delta := int64(loadBase) - int64(prefBase); delta != 0 && dirs[5].RVA != 0 && dirs[5].Size != 0 {
		relPos := uint64(dirs[5].RVA)
		relEnd := relPos + uint64(dirs[5].Size)
		for relPos+8 <= relEnd && relPos+8 <= uint64(len(imgBuf)) {
			pageRVA := binary.LittleEndian.Uint32(imgBuf[relPos : relPos+4])
			blkSize := binary.LittleEndian.Uint32(imgBuf[relPos+4 : relPos+8])
			if blkSize < 8 {
				break
			}
			nEntries := (blkSize - 8) / 2
			for j := uint32(0); j < nEntries; j++ {
				ent := binary.LittleEndian.Uint16(imgBuf[relPos+8+uint64(j)*2:])
				rtype := ent >> 12
				roff := uint64(pageRVA) + uint64(ent&0x0fff)
				switch rtype {
				case 3: // IMAGE_REL_BASED_HIGHLOW
					cur := r.Mem.Read32(loadBase + roff)
					r.Mem.Write32(loadBase+roff, uint32(int64(cur)+delta))
				case 10: // IMAGE_REL_BASED_DIR64
					cur := r.Mem.Read64(loadBase + roff)
					r.Mem.Write64(loadBase+roff, uint64(int64(cur)+delta))
				}
			}
			relPos += uint64(blkSize)
		}
	}

	// Import Directory (Directory 1)
	if dirs[1].RVA != 0 {
		impPos := loadBase + uint64(dirs[1].RVA)
		for {
			origFirstThunk := r.Mem.Read32(impPos + 0)
			nameRVA := r.Mem.Read32(impPos + 12)
			firstThunk := r.Mem.Read32(impPos + 16)
			if origFirstThunk == 0 && nameRVA == 0 && firstThunk == 0 {
				break
			}
			dllName := strings.ToLower(r.Mem.ReadCString(loadBase + uint64(nameRVA)))
			if _, seen := r.loadedModules[dllName]; !seen {
				r.loadedModules[dllName] = 0x70000000 + uint64(len(r.loadedModules)+1)*0x10000
			}
			iltRVA := origFirstThunk
			if iltRVA == 0 {
				iltRVA = firstThunk
			}
			ptrSz := uint64(4)
			ordFlag := uint64(0x80000000)
			if r.Mode64 {
				ptrSz = 8
				ordFlag = 0x8000000000000000
			}
			for slot := uint64(0); ; slot++ {
				var thunk uint64
				if r.Mode64 {
					thunk = r.Mem.Read64(loadBase + uint64(iltRVA) + slot*8)
				} else {
					thunk = uint64(r.Mem.Read32(loadBase + uint64(iltRVA) + slot*4))
				}
				if thunk == 0 {
					break
				}
				var symName string
				if (thunk & ordFlag) != 0 {
					ord := uint16(thunk & 0xffff)
					symName = resolveOrdinalName(dllName, ord)
				} else {
					hintNameAddr := loadBase + (thunk & 0x7fffffff)
					symName = r.Mem.ReadCString(hintNameAddr + 2)
				}
				iatSlotAddr := loadBase + uint64(firstThunk) + slot*ptrSz
				resolved := r.resolveWinImport(dllName, symName)
				if r.Mode64 {
					r.Mem.Write64(iatSlotAddr, resolved)
				} else {
					r.Mem.Write32(iatSlotAddr, uint32(resolved))
				}
			}
			impPos += 20
		}
	}

	// TLS Directory (Directory 9)
	if dirs[9].RVA != 0 {
		tlsDir := loadBase + uint64(dirs[9].RVA)
		if r.Mode64 {
			idxAddr := r.Mem.Read64(tlsDir + 16)
			cbArray := r.Mem.Read64(tlsDir + 24)
			if idxAddr != 0 {
				r.Mem.Write32(idxAddr, 0)
			}
			for i := uint64(0); cbArray != 0 && i < 32; i++ {
				cb := r.Mem.Read64(cbArray + i*8)
				if cb == 0 {
					break
				}
				r.tlsCallbacks = append(r.tlsCallbacks, cb)
			}
		} else {
			idxAddr := uint64(r.Mem.Read32(tlsDir + 8))
			cbArray := uint64(r.Mem.Read32(tlsDir + 12))
			if idxAddr != 0 {
				r.Mem.Write32(idxAddr, 0)
			}
			for i := uint64(0); cbArray != 0 && i < 32; i++ {
				cb := uint64(r.Mem.Read32(cbArray + i*4))
				if cb == 0 {
					break
				}
				r.tlsCallbacks = append(r.tlsCallbacks, cb)
			}
		}
	}

	if isMainExe {
		r.ImageBase = loadBase
		r.EntryAddr = loadBase + uint64(entryRVA)
		r.Subsystem = subsystem
		r.loadedModules[""] = loadBase
		r.loadedModules[strings.ToLower(path.Base(strings.ReplaceAll(r.ExePath, "\\", "/")))] = loadBase
	}
	return nil
}

func (r *Runtime) setupTEBandPEB() {
	base := r.Mem.TLSAddr()
	r.tebAddr = base
	r.pebAddr = base + 0x2000
	tlsArray := base + 0x3000
	tlsSlot0 := r.Mem.Calloc(1, 4096)

	if r.Mode64 {
		// Win64 TEB layout:
		// GS:[0x08] = StackBase, GS:[0x10] = StackLimit, GS:[0x30] = Linear Self Pointer,
		// GS:[0x40] = ProcessId, GS:[0x48] = ThreadId, GS:[0x58] = ThreadLocalStoragePointer, GS:[0x60] = PEB
		r.Mem.Write64(r.tebAddr+0x08, r.Mem.StackTop())
		r.Mem.Write64(r.tebAddr+0x10, r.Mem.StackTop()-4*1024*1024)
		r.Mem.Write64(r.tebAddr+0x30, r.tebAddr)
		r.Mem.Write64(r.tebAddr+0x40, 2048)
		r.Mem.Write64(r.tebAddr+0x48, 2049)
		r.Mem.Write64(r.tebAddr+0x58, tlsArray)
		r.Mem.Write64(r.tebAddr+0x60, r.pebAddr)
		r.Mem.Write64(tlsArray, tlsSlot0)
		r.Mem.Write64(r.pebAddr+0x10, r.ImageBase) // ImageBaseAddress
		r.CPU.GSBase = r.tebAddr
		// Win64 ABI requires RSP = 16n - 8 at entry point (return address pushed + 32B shadow space above!)
		sp := (r.Mem.StackTop() - 128) &^ 0xf
		r.CPU.Reg[x86.RSP] = sp
		r.CPU.Push(r.CPU.SentinelRet, 64)
		r.CPU.Reg[x86.RCX] = r.pebAddr
	} else {
		// Win32 TEB layout:
		// FS:[0x00] = SEH list (-1), FS:[0x04] = StackBase, FS:[0x08] = StackLimit,
		// FS:[0x18] = Self Pointer, FS:[0x20] = PID, FS:[0x24] = TID, FS:[0x2C] = TLS array, FS:[0x30] = PEB
		r.Mem.Write32(r.tebAddr+0x00, 0xffffffff)
		r.Mem.Write32(r.tebAddr+0x04, uint32(r.Mem.StackTop()))
		r.Mem.Write32(r.tebAddr+0x08, uint32(r.Mem.StackTop()-2*1024*1024))
		r.Mem.Write32(r.tebAddr+0x18, uint32(r.tebAddr))
		r.Mem.Write32(r.tebAddr+0x20, 2048)
		r.Mem.Write32(r.tebAddr+0x24, 2049)
		r.Mem.Write32(r.tebAddr+0x2c, uint32(tlsArray))
		r.Mem.Write32(r.tebAddr+0x30, uint32(r.pebAddr))
		r.Mem.Write32(tlsArray, uint32(tlsSlot0))
		r.Mem.Write32(r.pebAddr+0x08, uint32(r.ImageBase))
		r.CPU.FSBase = r.tebAddr
		sp := (r.Mem.StackTop() - 128) &^ 0xf
		r.CPU.Reg[x86.RSP] = sp
		r.CPU.Push(r.CPU.SentinelRet, 32)
	}
	r.CPU.RIP = r.EntryAddr
}

// Boot runs TLS callbacks and starts the PE entry point. For GUI/DirectX apps in interactive mode,
// it runs until the app yields at its message/present loop (or exits for console apps).
func (r *Runtime) Boot() error {
	for _, cb := range r.tlsCallbacks {
		if r.Mode64 {
			_, _ = r.CPU.CallWin64(cb, r.ImageBase, 1 /* DLL_PROCESS_ATTACH */, 0)
		} else {
			_, _ = r.CPU.CallStdcall32(cb, uint32(r.ImageBase), 1, 0)
		}
	}
	err := r.CPU.Run()
	r.FlushScreen()
	if r.OnUIUpdate != nil {
		r.OnUIUpdate()
	}
	return err
}

// StepFrame resumes a yielded GUI / DirectX game loop for one VSync frame!
func (r *Runtime) StepFrame() error {
	if r.CPU.Exited || r.quitPosted {
		return nil
	}
	r.YieldRequested = false
	r.CPU.Halted = false
	startFrame := r.FrameCount
	startSteps := r.CPU.Steps
	origMax := r.CPU.MaxSteps
	r.CPU.MaxSteps = startSteps + 8_000_000
	err := r.CPU.Run()
	r.CPU.MaxSteps = origMax
	if r.FrameCount > startFrame || r.fbDirty {
		r.FlushScreen()
	}
	if r.OnUIUpdate != nil {
		r.OnUIUpdate()
	}
	return err
}

func (r *Runtime) FlushScreen() {
	if !r.fbDirty || r.Canvas2D == nil {
		return
	}
	r.fbDirty = false
	bmpID := r.Canvas2D.UploadBitmap(r.SurfaceW, r.SurfaceH, r.Framebuffer)
	r.Canvas2D.DrawBitmap(bmpID, 0, 0, float32(r.SurfaceW), float32(r.SurfaceH), 0, 0, float32(r.SurfaceW), float32(r.SurfaceH), 1.0)
	r.Canvas2D.Present()
}

func encodeRGBAToPNGDataURI(pix []byte, w, h int32) string {
	if w <= 0 || h <= 0 || len(pix) < int(w)*int(h)*4 {
		return ""
	}
	img := &image.NRGBA{
		Pix:    pix[:int(w)*int(h)*4],
		Stride: int(w) * 4,
		Rect:   image.Rect(0, 0, int(w), int(h)),
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func (r *Runtime) ExportUI() UIExport {
	r.mu.Lock()
	defer r.mu.Unlock()
	sub := "gui"
	if r.Subsystem == imageSubsystemWindowsCUI && r.mainHWND == 0 {
		sub = "console"
	}
	title := path.Base(strings.ReplaceAll(r.ExePath, "\\", "/"))
	if w := r.windows[r.mainHWND]; w != nil && w.title != "" {
		title = w.title
	}
	var ctrls []WinControl
	for _, h := range r.winOrder {
		if h == r.mainHWND {
			continue
		}
		w := r.windows[h]
		if w == nil || !w.visible {
			continue
		}
		cls := strings.ToUpper(w.class)
		if cls == "BUTTON" || cls == "EDIT" || cls == "STATIC" || cls == "LISTBOX" {
			ctrls = append(ctrls, WinControl{
				HWND:    w.hwnd,
				Class:   cls,
				Text:    w.title,
				ID:      w.ctrlID,
				X:       w.x,
				Y:       w.y,
				W:       w.w,
				H:       w.h,
				Style:   w.style,
				Visible: w.visible,
				Checked: w.checked,
			})
		}
	}
	var frameURI string
	if sub == "gui" && len(r.Framebuffer) >= int(r.SurfaceW)*int(r.SurfaceH)*4 {
		frameURI = encodeRGBAToPNGDataURI(r.Framebuffer, r.SurfaceW, r.SurfaceH)
	}
	return UIExport{
		Arch:         r.ArchName,
		FrameDataURI: frameURI,
		Subsystem:   sub,
		GraphicsAPI: r.GraphicsAPI,
		WindowTitle: title,
		Width:       r.SurfaceW,
		Height:      r.SurfaceH,
		Stdout:      r.stdoutBuf.String(),
		Stderr:      r.stderrBuf.String(),
		Controls:    ctrls,
		MessageBox:  r.activeMsgBox,
		FrameCount:  r.FrameCount,
		Steps:       r.CPU.Steps,
		Exited:      r.CPU.Exited || r.quitPosted,
		ExitCode:    r.CPU.ExitCode,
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
		if !strings.Contains(rest, "/") && rest != "" && !seen[rest] {
			seen[rest] = true
			out = append(out, map[string]any{"name": rest, "path": path.Join(cleanDir, rest), "isDir": true, "size": 0})
		}
	}
	for f, b := range r.Files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		if !strings.Contains(rest, "/") && rest != "" && !seen[rest] {
			seen[rest] = true
			out = append(out, map[string]any{"name": rest, "path": f, "isDir": false, "size": len(b)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return out
}
