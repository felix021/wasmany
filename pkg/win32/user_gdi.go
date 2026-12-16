package win32

import (
	"encoding/binary"
	"strings"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

// Standard Windows messages
const (
	WM_CREATE      = 0x0001
	WM_DESTROY     = 0x0002
	WM_MOVE        = 0x0003
	WM_SIZE        = 0x0005
	WM_SETFOCUS    = 0x0007
	WM_SETTEXT     = 0x000C
	WM_GETTEXT     = 0x000D
	WM_PAINT       = 0x000F
	WM_CLOSE       = 0x0010
	WM_QUIT        = 0x0012
	WM_ERASEBKGND  = 0x0014
	WM_SHOWWINDOW  = 0x0018
	WM_KEYDOWN     = 0x0100
	WM_KEYUP       = 0x0101
	WM_CHAR        = 0x0102
	WM_COMMAND     = 0x0111
	WM_TIMER       = 0x0113
	WM_MOUSEMOVE   = 0x0200
	WM_LBUTTONDOWN = 0x0201
	WM_LBUTTONUP   = 0x0202
	WM_RBUTTONDOWN = 0x0204
	WM_RBUTTONUP   = 0x0205
)

func colorrefToARGB(cr uint32) uint32 {
	// Win32 COLORREF is 0x00BBGGRR -> 0xFFRRGGBB
	red := cr & 0xff
	grn := (cr >> 8) & 0xff
	blu := (cr >> 16) & 0xff
	return 0xff000000 | (red << 16) | (grn << 8) | blu
}

func (r *Runtime) initStockGDI() {
	// Standard GetStockObject indices:
	// 0=WHITE_BRUSH, 1=LTGRAY_BRUSH, 2=GRAY_BRUSH, 3=DKGRAY_BRUSH, 4=BLACK_BRUSH, 5=NULL_BRUSH,
	// 6=WHITE_PEN, 7=BLACK_PEN, 8=NULL_PEN, 13=SYSTEM_FONT, 17=DEFAULT_GUI_FONT, 18=DC_BRUSH, 19=DC_PEN
	stock := map[uint64]*gdiObj{
		0x80000000: {kind: gdiBrush, colorARGB: 0xffffffff},
		0x80000001: {kind: gdiBrush, colorARGB: 0xffd1d5db},
		0x80000002: {kind: gdiBrush, colorARGB: 0xff9ca3af},
		0x80000003: {kind: gdiBrush, colorARGB: 0xff4b5563},
		0x80000004: {kind: gdiBrush, colorARGB: 0xff000000},
		0x80000005: {kind: gdiBrush, colorARGB: 0x00000000},
		0x80000006: {kind: gdiPen, colorARGB: 0xffffffff, width: 1},
		0x80000007: {kind: gdiPen, colorARGB: 0xff000000, width: 1},
		0x80000008: {kind: gdiPen, colorARGB: 0x00000000, width: 0},
		0x8000000D: {kind: gdiFont, fontSize: 14},
		0x80000011: {kind: gdiFont, fontSize: 13},
		0x80000012: {kind: gdiBrush, colorARGB: 0xffffffff},
		0x80000013: {kind: gdiPen, colorARGB: 0xff000000, width: 1},
	}
	for k, v := range stock {
		r.gdiObjs[k] = v
	}
}

func (r *Runtime) allocGDIObj(o *gdiObj) uint64 {
	h := r.nextGDI
	r.nextGDI++
	r.gdiObjs[h] = o
	return h
}

func (r *Runtime) targetPixelsForDC(dc *gdiObj) ([]byte, int32, int32) {
	if dc != nil && dc.selBmp != 0 {
		if bmp := r.gdiObjs[dc.selBmp]; bmp != nil && bmp.kind == gdiBitmap {
			if bmp.dibAddr != 0 {
				// Sync guest DIB section memory into pixels
				nBytes := uint64(bmp.width) * uint64(bmp.height) * 4
				if sl, ok := r.Mem.Slice(bmp.dibAddr, nBytes); ok {
					for y := int32(0); y < bmp.height; y++ {
						srcY := y
						if !bmp.dibTopDown {
							srcY = bmp.height - 1 - y
						}
						for x := int32(0); x < bmp.width; x++ {
							si := (int(srcY)*int(bmp.width) + int(x)) * 4
							di := (int(y)*int(bmp.width) + int(x)) * 4
							bmp.pixels[di+0] = sl[si+2] // R
							bmp.pixels[di+1] = sl[si+1] // G
							bmp.pixels[di+2] = sl[si+0] // B
							bmp.pixels[di+3] = 0xff
						}
					}
				}
			}
			return bmp.pixels, bmp.width, bmp.height
		}
	}
	return r.Framebuffer, r.SurfaceW, r.SurfaceH
}

func (r *Runtime) putPixel(pix []byte, w, h, x, y int32, argb uint32) {
	if x < 0 || y < 0 || x >= w || y >= h {
		return
	}
	a := (argb >> 24) & 0xff
	if a == 0 {
		return
	}
	idx := (int(y)*int(w) + int(x)) * 4
	pix[idx+0] = byte((argb >> 16) & 0xff)
	pix[idx+1] = byte((argb >> 8) & 0xff)
	pix[idx+2] = byte(argb & 0xff)
	pix[idx+3] = 0xff
}

func (r *Runtime) fillRectPixels(pix []byte, pw, ph, x0, y0, x1, y1 int32, argb uint32) {
	if (argb>>24)&0xff == 0 {
		return
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > pw {
		x1 = pw
	}
	if y1 > ph {
		y1 = ph
	}
	red := byte((argb >> 16) & 0xff)
	grn := byte((argb >> 8) & 0xff)
	blu := byte(argb & 0xff)
	for y := y0; y < y1; y++ {
		row := int(y) * int(pw) * 4
		for x := x0; x < x1; x++ {
			i := row + int(x)*4
			pix[i+0] = red
			pix[i+1] = grn
			pix[i+2] = blu
			pix[i+3] = 0xff
		}
	}
}

func (r *Runtime) drawLinePixels(pix []byte, pw, ph, x0, y0, x1, y1 int32, argb uint32) {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	sx := int32(1)
	if x0 >= x1 {
		sx = -1
	}
	dy := y1 - y0
	if dy > 0 {
		dy = -dy
	}
	sy := int32(1)
	if y0 >= y1 {
		sy = -1
	}
	err := dx + dy
	for {
		r.putPixel(pix, pw, ph, x0, y0, argb)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

// Crisp built-in 5x7 ASCII glyph bitmap scaled cleanly for GDI TextOut / DrawText
var glyph5x7 = map[byte][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'!': {4, 4, 4, 4, 4, 0, 4},
	'"': {10, 10, 0, 0, 0, 0, 0},
	'#': {10, 31, 10, 10, 31, 10, 0},
	'%': {25, 26, 4, 4, 11, 19, 0},
	'(': {2, 4, 8, 8, 8, 4, 2},
	')': {8, 4, 2, 2, 2, 4, 8},
	'*': {0, 10, 4, 31, 4, 10, 0},
	'+': {0, 4, 4, 31, 4, 4, 0},
	',': {0, 0, 0, 0, 4, 4, 8},
	'-': {0, 0, 0, 31, 0, 0, 0},
	'.': {0, 0, 0, 0, 0, 4, 4},
	'/': {1, 2, 2, 4, 8, 8, 16},
	'0': {14, 17, 19, 21, 25, 17, 14},
	'1': {4, 12, 4, 4, 4, 4, 14},
	'2': {14, 17, 1, 6, 8, 16, 31},
	'3': {31, 2, 4, 6, 1, 17, 14},
	'4': {2, 6, 10, 18, 31, 2, 2},
	'5': {31, 16, 30, 1, 1, 17, 14},
	'6': {6, 8, 16, 30, 17, 17, 14},
	'7': {31, 1, 2, 4, 8, 8, 8},
	'8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 2, 12},
	':': {0, 4, 4, 0, 4, 4, 0},
	'=': {0, 0, 31, 0, 31, 0, 0},
	'?': {14, 17, 1, 2, 4, 0, 4},
	'A': {14, 17, 17, 31, 17, 17, 17},
	'B': {30, 17, 17, 30, 17, 17, 30},
	'C': {14, 17, 16, 16, 16, 17, 14},
	'D': {28, 18, 17, 17, 17, 18, 28},
	'E': {31, 16, 16, 30, 16, 16, 31},
	'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 15},
	'H': {17, 17, 17, 31, 17, 17, 17},
	'I': {14, 4, 4, 4, 4, 4, 14},
	'J': {7, 2, 2, 2, 2, 18, 12},
	'K': {17, 18, 20, 24, 20, 18, 17},
	'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 21, 17, 17, 17},
	'N': {17, 25, 21, 19, 17, 17, 17},
	'O': {14, 17, 17, 17, 17, 17, 14},
	'P': {30, 17, 17, 30, 16, 16, 16},
	'Q': {14, 17, 17, 17, 21, 18, 13},
	'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {15, 16, 16, 14, 1, 1, 30},
	'T': {31, 4, 4, 4, 4, 4, 4},
	'U': {17, 17, 17, 17, 17, 17, 14},
	'V': {17, 17, 17, 17, 17, 10, 4},
	'W': {17, 17, 17, 21, 21, 27, 17},
	'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4},
	'Z': {31, 1, 2, 4, 8, 16, 31},
	'_': {0, 0, 0, 0, 0, 0, 31},
}

func (r *Runtime) drawBitmapText(pix []byte, pw, ph, x, y int32, text string, fgARGB, bgARGB uint32, opaque bool) {
	cx := x
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch == '\n' {
			cx = x
			y += 16
			continue
		}
		if ch >= 'a' && ch <= 'z' {
			ch -= 32
		}
		rows, ok := glyph5x7[ch]
		if !ok {
			rows = glyph5x7['?']
		}
		if opaque {
			r.fillRectPixels(pix, pw, ph, cx, y, cx+7, y+14, bgARGB)
		}
		for ry := int32(0); ry < 7; ry++ {
			bitsRow := rows[ry]
			for rx := int32(0); rx < 5; rx++ {
				if ((bitsRow >> (4 - rx)) & 1) != 0 {
					r.putPixel(pix, pw, ph, cx+rx, y+ry*2, fgARGB)
					r.putPixel(pix, pw, ph, cx+rx, y+ry*2+1, fgARGB)
				}
			}
		}
		cx += 7
	}
}

func (r *Runtime) enqueueMsg(hwnd uint64, msg uint32, wp, lp uint64) {
	r.msgQueue = append(r.msgQueue, winMsg{hwnd: hwnd, msg: msg, wParam: wp, lParam: lp})
}

func (r *Runtime) callGuestWndProc(wndProc, hwnd uint64, msg uint32, wp, lp uint64) uint64 {
	if wndProc == 0 {
		return r.defWindowProc(hwnd, msg, wp, lp)
	}
	if r.Mode64 {
		res, _ := r.CPU.CallWin64(wndProc, hwnd, uint64(msg), wp, lp)
		return res
	}
	res, _ := r.CPU.CallStdcall32(wndProc, uint32(hwnd), msg, uint32(wp), uint32(lp))
	return uint64(res)
}

func (r *Runtime) defWindowProc(hwnd uint64, msg uint32, wp, lp uint64) uint64 {
	switch msg {
	case WM_CLOSE:
		r.quitPosted = true
		r.enqueueMsg(0, WM_QUIT, 0, 0)
		return 0
	case WM_DESTROY:
		return 0
	case WM_ERASEBKGND:
		return 1
	}
	return 0
}

// External interaction hooks for WasmAny Browser UI & CLI
func (r *Runtime) ClickControl(hwnd uint64) {
	r.mu.Lock()
	w := r.windows[hwnd]
	var parent *winWindow
	var id int
	if w != nil {
		id = w.ctrlID
		if (w.style&0x0f) == 2 || (w.style&0x0f) == 3 { // BS_CHECKBOX / BS_AUTOCHECKBOX
			w.checked = !w.checked
		}
		parent = r.windows[w.parent]
	}
	r.mu.Unlock()
	if parent != nil && parent.wndProc != 0 {
		r.callGuestWndProc(parent.wndProc, parent.hwnd, WM_COMMAND, uint64(id&0xffff), hwnd)
		if r.mainHWND != 0 {
			if mw := r.windows[r.mainHWND]; mw != nil && mw.wndProc != 0 {
				r.callGuestWndProc(mw.wndProc, mw.hwnd, WM_PAINT, 0, 0)
			}
		}
		r.FlushScreen()
	}
}

func (r *Runtime) SetControlText(hwnd uint64, text string) {
	r.mu.Lock()
	if w := r.windows[hwnd]; w != nil {
		w.title = text
	}
	r.mu.Unlock()
}

func (r *Runtime) DismissMessageBox() {
	r.mu.Lock()
	r.activeMsgBox = nil
	r.mu.Unlock()
}

func (r *Runtime) SendTouchOrMouse(action int32, x, y float32) {
	ix, iy := int32(x), int32(y)
	r.mu.Lock()
	r.mouseX = ix
	r.mouseY = iy
	lp := uint64(uint32(ix)&0xffff) | (uint64(uint32(iy)&0xffff) << 16)
	hwnd := r.mainHWND
	switch action {
	case 0: // down
		r.mouseButtons |= 1
		r.enqueueMsg(hwnd, WM_LBUTTONDOWN, 1, lp)
	case 1: // up
		r.mouseButtons &^= 1
		r.enqueueMsg(hwnd, WM_LBUTTONUP, 0, lp)
	case 2: // move
		r.enqueueMsg(hwnd, WM_MOUSEMOVE, uint64(r.mouseButtons), lp)
	}
	r.mu.Unlock()
}

func (r *Runtime) SendKey(action, keyCode int32) {
	r.mu.Lock()
	vk := int(keyCode)
	if action == 0 {
		r.keyDown[vk] = true
		r.enqueueMsg(r.mainHWND, WM_KEYDOWN, uint64(vk), 1)
		if vk >= 32 && vk <= 126 {
			r.enqueueMsg(r.mainHWND, WM_CHAR, uint64(vk), 1)
		}
	} else {
		r.keyDown[vk] = false
		r.enqueueMsg(r.mainHWND, WM_KEYUP, uint64(vk), 0xC0000001)
	}
	r.mu.Unlock()
}

func (r *Runtime) buildUserGDIHandler(dll, sym string) *winTrampoline {
	isUserOrGDI := strings.HasPrefix(dll, "user32") ||
		strings.HasPrefix(dll, "gdi32") ||
		strings.HasPrefix(dll, "comctl32") ||
		strings.HasPrefix(dll, "comdlg32") ||
		strings.HasPrefix(dll, "shell32") ||
		strings.HasPrefix(dll, "advapi32") ||
		strings.HasPrefix(dll, "ole32") ||
		strings.HasPrefix(dll, "winmm") ||
		strings.HasPrefix(dll, "xinput") ||
		strings.HasPrefix(dll, "dinput")
	if !isUserOrGDI {
		return nil
	}

	mk := func(nArgs int, fn func(r *Runtime, c *x86.CPU) error) *winTrampoline {
		return &winTrampoline{dll: dll, name: sym, nArgs32: nArgs, fn: fn}
	}
	retConst := func(nArgs int, val uint64) *winTrampoline {
		var tr *winTrampoline
		tr = mk(nArgs, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, val)
			return nil
		})
		return tr
	}

	switch sym {
	// ==================== USER32 Windowing & Message Loop ====================
	case "RegisterClassA", "RegisterClassW", "RegisterClassExA", "RegisterClassExW":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			ptr := r.winArg(c, 0)
			isEx := strings.Contains(sym, "Ex")
			isW := strings.HasSuffix(sym, "W")
			var wndProc, clsNamePtr uint64
			if r.Mode64 {
				if isEx {
					wndProc = r.Mem.Read64(ptr + 8)
					clsNamePtr = r.Mem.Read64(ptr + 64)
				} else {
					wndProc = r.Mem.Read64(ptr + 8)
					clsNamePtr = r.Mem.Read64(ptr + 64)
				}
			} else {
				if isEx {
					wndProc = uint64(r.Mem.Read32(ptr + 8))
					clsNamePtr = uint64(r.Mem.Read32(ptr + 40))
				} else {
					wndProc = uint64(r.Mem.Read32(ptr + 4))
					clsNamePtr = uint64(r.Mem.Read32(ptr + 36))
				}
			}
			var clsName string
			if isW {
				clsName = r.readWString(clsNamePtr)
			} else {
				clsName = r.Mem.ReadCString(clsNamePtr)
			}
			r.wndClasses[strings.ToLower(clsName)] = wndProc
			r.winRet(c, tr, 0xC001)
			return nil
		})
		return tr

	case "CreateWindowExA", "CreateWindowExW":
		var tr *winTrampoline
		tr = mk(12, func(r *Runtime, c *x86.CPU) error {
			isW := strings.HasSuffix(sym, "W")
			exStyle := uint32(r.winArg(c, 0))
			clsPtr := r.winArg(c, 1)
			titlePtr := r.winArg(c, 2)
			style := uint32(r.winArg(c, 3))
			x := int32(r.winArg(c, 4))
			y := int32(r.winArg(c, 5))
			w := int32(r.winArg(c, 6))
			h := int32(r.winArg(c, 7))
			parent := r.winArg(c, 8)
			hMenu := int(r.winArg(c, 9))
			hInst := r.winArg(c, 10)
			lpParam := r.winArg(c, 11)

			var clsName, title string
			if clsPtr < 0x10000 {
				clsName = "ATOM"
			} else if isW {
				clsName = r.readWString(clsPtr)
			} else {
				clsName = r.Mem.ReadCString(clsPtr)
			}
			if titlePtr != 0 {
				if isW {
					title = r.readWString(titlePtr)
				} else {
					title = r.Mem.ReadCString(titlePtr)
				}
			}
			if x == -2147483648 { // CW_USEDEFAULT
				x = 0
			}
			if y == -2147483648 {
				y = 0
			}
			if w <= 0 || w == -2147483648 {
				w = 640
			}
			if h <= 0 || h == -2147483648 {
				h = 480
			}

			hwnd := r.nextHWND
			r.nextHWND++
			wndProc := r.wndClasses[strings.ToLower(clsName)]
			win := &winWindow{
				hwnd:       hwnd,
				parent:     parent,
				class:      clsName,
				title:      title,
				wndProc:    wndProc,
				ctrlID:     hMenu,
				style:      style,
				exStyle:    exStyle,
				x:          x,
				y:          y,
				w:          w,
				h:          h,
				visible:    (style & 0x10000000) != 0, // WS_VISIBLE
				needsPaint: true,
			}
			r.windows[hwnd] = win
			r.winOrder = append(r.winOrder, hwnd)
			if parent == 0 && r.mainHWND == 0 {
				r.mainHWND = hwnd
				r.resizeBuffers(w, h)
				if r.GraphicsAPI == "" {
					r.GraphicsAPI = "gdi"
				}
			}
			if wndProc != 0 {
				// Allocate CREATESTRUCT in guest memory so WndProc WM_NCCREATE/WM_CREATE receives lpCreateParams at offset 0!
				cs := r.Mem.Calloc(1, 96)
				if r.Mode64 {
					r.Mem.Write64(cs+0, lpParam)
					r.Mem.Write64(cs+8, hInst)
					r.Mem.Write64(cs+16, uint64(hMenu))
					r.Mem.Write64(cs+24, parent)
					r.Mem.Write32(cs+32, uint32(h))
					r.Mem.Write32(cs+36, uint32(w))
					r.Mem.Write32(cs+40, uint32(y))
					r.Mem.Write32(cs+44, uint32(x))
					r.Mem.Write32(cs+48, style)
					r.Mem.Write64(cs+56, titlePtr)
					r.Mem.Write64(cs+64, clsPtr)
					r.Mem.Write32(cs+72, exStyle)
				} else {
					r.Mem.Write32(cs+0, uint32(lpParam))
					r.Mem.Write32(cs+4, uint32(hInst))
					r.Mem.Write32(cs+8, uint32(hMenu))
					r.Mem.Write32(cs+12, uint32(parent))
					r.Mem.Write32(cs+16, uint32(h))
					r.Mem.Write32(cs+20, uint32(w))
					r.Mem.Write32(cs+24, uint32(y))
					r.Mem.Write32(cs+28, uint32(x))
					r.Mem.Write32(cs+32, style)
					r.Mem.Write32(cs+36, uint32(titlePtr))
					r.Mem.Write32(cs+40, uint32(clsPtr))
					r.Mem.Write32(cs+44, exStyle)
				}
				r.callGuestWndProc(wndProc, hwnd, WM_CREATE, 0, cs)
				r.callGuestWndProc(wndProc, hwnd, WM_SIZE, 0, uint64(uint32(w)&0xffff)|(uint64(uint32(h)&0xffff)<<16))
			}
			r.winRet(c, tr, hwnd)
			return nil
		})
		return tr

	case "ShowWindow":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hwnd := r.winArg(c, 0)
			cmdShow := r.winArg(c, 1)
			if w := r.windows[hwnd]; w != nil {
				w.visible = cmdShow != 0
				w.needsPaint = true
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "UpdateWindow":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			hwnd := r.winArg(c, 0)
			if w := r.windows[hwnd]; w != nil && w.wndProc != 0 {
				r.callGuestWndProc(w.wndProc, hwnd, WM_PAINT, 0, 0)
				w.needsPaint = false
				r.FlushScreen()
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "DestroyWindow":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			hwnd := r.winArg(c, 0)
			if w := r.windows[hwnd]; w != nil && w.wndProc != 0 {
				r.callGuestWndProc(w.wndProc, hwnd, WM_DESTROY, 0, 0)
			}
			delete(r.windows, hwnd)
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "DefWindowProcA", "DefWindowProcW":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			res := r.defWindowProc(r.winArg(c, 0), uint32(r.winArg(c, 1)), r.winArg(c, 2), r.winArg(c, 3))
			r.winRet(c, tr, res)
			return nil
		})
		return tr

	case "PostQuitMessage":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.quitPosted = true
			r.quitCode = int(int32(r.winArg(c, 0)))
			r.CPU.ExitCode = r.quitCode
			r.enqueueMsg(0, WM_QUIT, uint64(r.quitCode), 0)
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "PostMessageA", "PostMessageW":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			r.enqueueMsg(r.winArg(c, 0), uint32(r.winArg(c, 1)), r.winArg(c, 2), r.winArg(c, 3))
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "SendMessageA", "SendMessageW":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			hwnd := r.winArg(c, 0)
			msg := uint32(r.winArg(c, 1))
			wp := r.winArg(c, 2)
			lp := r.winArg(c, 3)
			var res uint64
			if w := r.windows[hwnd]; w != nil {
				if msg == WM_SETTEXT && lp != 0 {
					if strings.HasSuffix(sym, "W") {
						w.title = r.readWString(lp)
					} else {
						w.title = r.Mem.ReadCString(lp)
					}
					res = 1
				} else if w.wndProc != 0 {
					res = r.callGuestWndProc(w.wndProc, hwnd, msg, wp, lp)
				}
			}
			r.winRet(c, tr, res)
			return nil
		})
		return tr

	case "PeekMessageA", "PeekMessageW":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			msgPtr := r.winArg(c, 0)
			removeFlags := uint32(r.winArg(c, 4))
			if len(r.msgQueue) > 0 {
				m := r.msgQueue[0]
				if (removeFlags & 1) != 0 { // PM_REMOVE
					r.msgQueue = r.msgQueue[1:]
				}
				r.writeMSGStruct(msgPtr, m)
				r.winRet(c, tr, 1)
				return nil
			}
			// Synthesize timer or initial WM_PAINT if dirty
			for hwnd := range r.timers {
				m := winMsg{hwnd: hwnd, msg: WM_TIMER, wParam: 1}
				r.writeMSGStruct(msgPtr, m)
				r.winRet(c, tr, 1)
				if r.FrameCount >= r.MaxFramesBoot {
					c.Halted = true
				}
				return nil
			}
			if mw := r.windows[r.mainHWND]; mw != nil && mw.needsPaint {
				mw.needsPaint = false
				r.writeMSGStruct(msgPtr, winMsg{hwnd: mw.hwnd, msg: WM_PAINT})
				r.winRet(c, tr, 1)
				return nil
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "GetMessageA", "GetMessageW":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			msgPtr := r.winArg(c, 0)
			if len(r.msgQueue) > 0 {
				m := r.msgQueue[0]
				r.msgQueue = r.msgQueue[1:]
				r.writeMSGStruct(msgPtr, m)
				if m.msg == WM_QUIT {
					r.winRet(c, tr, 0)
				} else {
					r.winRet(c, tr, 1)
				}
				return nil
			}
			if mw := r.windows[r.mainHWND]; mw != nil && mw.needsPaint {
				mw.needsPaint = false
				r.writeMSGStruct(msgPtr, winMsg{hwnd: mw.hwnd, msg: WM_PAINT})
				r.winRet(c, tr, 1)
				return nil
			}
			// Idle GetMessage: yield back to WasmAny event loop without advancing past GetMessage!
			r.FlushScreen()
			if r.InBrowserWorker {
				// Re-push return address and rewind RIP? Even cleaner: synthesize WM_NULL (0) and halt!
				r.writeMSGStruct(msgPtr, winMsg{hwnd: r.mainHWND, msg: 0})
				r.winRet(c, tr, 1)
				c.Halted = true
				return nil
			}
			// In headless CLI mode, post WM_QUIT after initial paint & boot frames finish
			r.quitPosted = true
			r.writeMSGStruct(msgPtr, winMsg{hwnd: 0, msg: WM_QUIT})
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "TranslateMessage":
		return retConst(1, 1)

	case "DispatchMessageA", "DispatchMessageW":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			msgPtr := r.winArg(c, 0)
			m := r.readMSGStruct(msgPtr)
			var res uint64
			if m.hwnd != 0 {
				if w := r.windows[m.hwnd]; w != nil && w.wndProc != 0 {
					res = r.callGuestWndProc(w.wndProc, m.hwnd, m.msg, m.wParam, m.lParam)
				}
			}
			r.winRet(c, tr, res)
			return nil
		})
		return tr

	case "SetWindowTextA", "SetWindowTextW":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hwnd := r.winArg(c, 0)
			var txt string
			if strings.HasSuffix(sym, "W") {
				txt = r.readWString(r.winArg(c, 1))
			} else {
				txt = r.Mem.ReadCString(r.winArg(c, 1))
			}
			if w := r.windows[hwnd]; w != nil {
				w.title = txt
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "GetWindowTextA", "GetWindowTextW":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			hwnd, buf, maxC := r.winArg(c, 0), r.winArg(c, 1), int(r.winArg(c, 2))
			txt := ""
			if w := r.windows[hwnd]; w != nil {
				txt = w.title
			}
			if strings.HasSuffix(sym, "W") {
				b := encodeUTF16Z(txt)
				if maxC > 0 && len(b) > maxC*2 {
					b = b[:maxC*2]
				}
				r.Mem.WriteBytes(buf, b)
			} else {
				b := append([]byte(txt), 0)
				if maxC > 0 && len(b) > maxC {
					b = b[:maxC]
				}
				r.Mem.WriteBytes(buf, b)
			}
			r.winRet(c, tr, uint64(len(txt)))
			return nil
		})
		return tr

	case "GetWindowTextLengthA", "GetWindowTextLengthW":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			if w := r.windows[r.winArg(c, 0)]; w != nil {
				r.winRet(c, tr, uint64(len(w.title)))
			} else {
				r.winRet(c, tr, 0)
			}
			return nil
		})
		return tr

	case "GetDlgItem":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			parent, id := r.winArg(c, 0), int(r.winArg(c, 1))
			for _, h := range r.winOrder {
				if w := r.windows[h]; w != nil && w.parent == parent && w.ctrlID == id {
					r.winRet(c, tr, h)
					return nil
				}
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "SetWindowLongA", "SetWindowLongW", "SetWindowLongPtrA", "SetWindowLongPtrW":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			hwnd, idx, val := r.winArg(c, 0), int32(r.winArg(c, 1)), r.winArg(c, 2)
			var prev uint64
			if w := r.windows[hwnd]; w != nil {
				if idx == -21 { // GWLP_USERDATA
					prev = w.userData
					w.userData = val
				} else if idx == -4 { // GWLP_WNDPROC
					prev = w.wndProc
					w.wndProc = val
				}
			}
			r.winRet(c, tr, prev)
			return nil
		})
		return tr

	case "GetWindowLongA", "GetWindowLongW", "GetWindowLongPtrA", "GetWindowLongPtrW":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hwnd, idx := r.winArg(c, 0), int32(r.winArg(c, 1))
			var val uint64
			if w := r.windows[hwnd]; w != nil {
				if idx == -21 {
					val = w.userData
				} else if idx == -4 {
					val = w.wndProc
				} else if idx == -16 {
					val = uint64(w.style)
				}
			}
			r.winRet(c, tr, val)
			return nil
		})
		return tr

	case "GetClientRect", "GetWindowRect":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hwnd, rectPtr := r.winArg(c, 0), r.winArg(c, 1)
			w, h := r.SurfaceW, r.SurfaceH
			if win := r.windows[hwnd]; win != nil && win.w > 0 && win.h > 0 {
				w, h = win.w, win.h
			}
			if rectPtr != 0 {
				r.Mem.Write32(rectPtr+0, 0)
				r.Mem.Write32(rectPtr+4, 0)
				r.Mem.Write32(rectPtr+8, uint32(w))
				r.Mem.Write32(rectPtr+12, uint32(h))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "AdjustWindowRect", "AdjustWindowRectEx":
		n := 3
		if sym == "AdjustWindowRectEx" {
			n = 4
		}
		return retConst(n, 1)
	case "MoveWindow":
		return retConst(6, 1)
	case "SetWindowPos":
		return retConst(7, 1)
	case "InvalidateRect":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			if w := r.windows[r.winArg(c, 0)]; w != nil {
				w.needsPaint = true
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "SetTimer":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			hwnd, id, ms := r.winArg(c, 0), r.winArg(c, 1), uint32(r.winArg(c, 2))
			r.timers[hwnd] = ms
			if id == 0 {
				id = 1
			}
			r.winRet(c, tr, id)
			return nil
		})
		return tr
	case "KillTimer":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			delete(r.timers, r.winArg(c, 0))
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "GetSystemMetrics":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			switch r.winArg(c, 0) {
			case 0: // SM_CXSCREEN
				r.winRet(c, tr, 1280)
			case 1: // SM_CYSCREEN
				r.winRet(c, tr, 800)
			default:
				r.winRet(c, tr, 24)
			}
			return nil
		})
		return tr

	case "GetAsyncKeyState", "GetKeyState":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			vk := int(r.winArg(c, 0))
			r.mu.Lock()
			down := r.keyDown[vk]
			r.mu.Unlock()
			if down {
				r.winRet(c, tr, 0x8000)
			} else {
				r.winRet(c, tr, 0)
			}
			return nil
		})
		return tr

	case "GetCursorPos":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 0); p != 0 {
				r.Mem.Write32(p, uint32(r.mouseX))
				r.Mem.Write32(p+4, uint32(r.mouseY))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "ScreenToClient", "ClientToScreen":
		return retConst(2, 1)
	case "LoadIconA", "LoadIconW", "LoadCursorA", "LoadCursorW":
		return retConst(2, 0x2001)
	case "SetCursor", "ShowCursor", "SetFocus", "SetCapture", "ReleaseCapture", "SetProcessDPIAware":
		n := 1
		if sym == "ReleaseCapture" || sym == "SetProcessDPIAware" {
			n = 0
		}
		return retConst(n, 1)

	case "MessageBoxA", "MessageBoxW":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			var text, title string
			if strings.HasSuffix(sym, "W") {
				text = r.readWString(r.winArg(c, 1))
				title = r.readWString(r.winArg(c, 2))
			} else {
				text = r.Mem.ReadCString(r.winArg(c, 1))
				title = r.Mem.ReadCString(r.winArg(c, 2))
			}
			r.mu.Lock()
			r.activeMsgBox = &WinMessageBox{
				Title:   title,
				Message: text,
				Buttons: []string{"OK"},
			}
			r.mu.Unlock()
			if r.OnUIUpdate != nil {
				r.OnUIUpdate()
			}
			r.winRet(c, tr, 1) // IDOK
			return nil
		})
		return tr

	// ==================== XInput / WinMM ====================
	case "XInputGetState":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			idx := r.winArg(c, 0)
			statePtr := r.winArg(c, 1)
			if idx == 0 && statePtr != 0 {
				r.Mem.WriteBytes(statePtr, make([]byte, 16))
				r.winRet(c, tr, 0) // ERROR_SUCCESS
				return nil
			}
			r.winRet(c, tr, 1167) // ERROR_DEVICE_NOT_CONNECTED
			return nil
		})
		return tr
	case "timeBeginPeriod", "timeEndPeriod":
		return retConst(1, 0)

	// ==================== GDI32 Software Framebuffer & DIB Engine ====================
	case "GetDC":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			hdc := r.allocGDIObj(&gdiObj{
				kind:      gdiDC,
				hwnd:      r.winArg(c, 0),
				selBrush:  0x80000000,
				selPen:    0x80000007,
				textColor: 0xff0f172a,
				bkColor:   0xffffffff,
				bkMode:    2,
			})
			r.winRet(c, tr, hdc)
			return nil
		})
		return tr
	case "ReleaseDC":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			delete(r.gdiObjs, r.winArg(c, 1))
			r.FlushScreen()
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "BeginPaint":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hwnd, psPtr := r.winArg(c, 0), r.winArg(c, 1)
			hdc := r.allocGDIObj(&gdiObj{
				kind:      gdiDC,
				hwnd:      hwnd,
				selBrush:  0x80000000,
				selPen:    0x80000007,
				textColor: 0xff0f172a,
				bkColor:   0xffffffff,
				bkMode:    2,
			})
			if psPtr != 0 {
				r.writePtr(psPtr, hdc)
				off := uint64(8)
				if r.Mode64 {
					off = 12
				}
				r.Mem.Write32(psPtr+off+0, 0)
				r.Mem.Write32(psPtr+off+4, 0)
				r.Mem.Write32(psPtr+off+8, uint32(r.SurfaceW))
				r.Mem.Write32(psPtr+off+12, uint32(r.SurfaceH))
			}
			r.winRet(c, tr, hdc)
			return nil
		})
		return tr
	case "EndPaint":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			r.fbDirty = true
			r.FrameCount++
			r.FlushScreen()
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "CreateCompatibleDC":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			hdc := r.allocGDIObj(&gdiObj{
				kind:      gdiDC,
				selBrush:  0x80000000,
				selPen:    0x80000007,
				textColor: 0xff000000,
				bkColor:   0xffffffff,
				bkMode:    2,
			})
			r.winRet(c, tr, hdc)
			return nil
		})
		return tr
	case "DeleteDC":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			delete(r.gdiObjs, r.winArg(c, 0))
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "GetStockObject":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, 0x80000000|r.winArg(c, 0))
			return nil
		})
		return tr
	case "CreateSolidBrush":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			cr := uint32(r.winArg(c, 0))
			r.winRet(c, tr, r.allocGDIObj(&gdiObj{kind: gdiBrush, colorARGB: colorrefToARGB(cr)}))
			return nil
		})
		return tr
	case "CreatePen":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			w := int32(r.winArg(c, 1))
			if w <= 0 {
				w = 1
			}
			cr := uint32(r.winArg(c, 2))
			r.winRet(c, tr, r.allocGDIObj(&gdiObj{kind: gdiPen, width: w, colorARGB: colorrefToARGB(cr)}))
			return nil
		})
		return tr
	case "CreateFontA", "CreateFontW":
		var tr *winTrampoline
		tr = mk(14, func(r *Runtime, c *x86.CPU) error {
			h := int32(r.winArg(c, 0))
			if h < 0 {
				h = -h
			}
			if h == 0 {
				h = 14
			}
			r.winRet(c, tr, r.allocGDIObj(&gdiObj{kind: gdiFont, fontSize: h}))
			return nil
		})
		return tr
	case "CreateFontIndirectA", "CreateFontIndirectW":
		return retConst(1, 0x80000011)

	case "CreateCompatibleBitmap":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			w, h := int32(r.winArg(c, 1)), int32(r.winArg(c, 2))
			if w <= 0 {
				w = 1
			}
			if h <= 0 {
				h = 1
			}
			hbmp := r.allocGDIObj(&gdiObj{
				kind:   gdiBitmap,
				width:  w,
				height: h,
				pixels: make([]byte, int(w)*int(h)*4),
			})
			r.winRet(c, tr, hbmp)
			return nil
		})
		return tr

	case "CreateDIBSection":
		var tr *winTrampoline
		tr = mk(6, func(r *Runtime, c *x86.CPU) error {
			bmiPtr := r.winArg(c, 1)
			ppvBits := r.winArg(c, 3)
			w := int32(r.Mem.Read32(bmiPtr + 4))
			h := int32(r.Mem.Read32(bmiPtr + 8))
			topDown := false
			if h < 0 {
				h = -h
				topDown = true
			}
			if w <= 0 {
				w = 640
			}
			if h <= 0 {
				h = 480
			}
			bpp := int(r.Mem.Read16(bmiPtr + 14))
			if bpp == 0 {
				bpp = 32
			}
			guestBits := r.Mem.Calloc(1, uint64(w)*uint64(h)*4)
			if ppvBits != 0 {
				r.writePtr(ppvBits, guestBits)
			}
			hbmp := r.allocGDIObj(&gdiObj{
				kind:       gdiBitmap,
				width:      w,
				height:     h,
				pixels:     make([]byte, int(w)*int(h)*4),
				dibAddr:    guestBits,
				dibBPP:     bpp,
				dibTopDown: topDown,
			})
			r.winRet(c, tr, hbmp)
			return nil
		})
		return tr

	case "SelectObject":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hdc, hobj := r.winArg(c, 0), r.winArg(c, 1)
			dc := r.gdiObjs[hdc]
			obj := r.gdiObjs[hobj]
			var prev uint64
			if dc != nil && obj != nil {
				switch obj.kind {
				case gdiBrush:
					prev = dc.selBrush
					dc.selBrush = hobj
				case gdiPen:
					prev = dc.selPen
					dc.selPen = hobj
				case gdiFont:
					prev = dc.selFont
					dc.selFont = hobj
				case gdiBitmap:
					prev = dc.selBmp
					dc.selBmp = hobj
				}
			}
			r.winRet(c, tr, prev)
			return nil
		})
		return tr

	case "DeleteObject":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			h := r.winArg(c, 0)
			if h < 0x80000000 {
				delete(r.gdiObjs, h)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "SetTextColor":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			if dc := r.gdiObjs[r.winArg(c, 0)]; dc != nil {
				dc.textColor = colorrefToARGB(uint32(r.winArg(c, 1)))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "SetBkColor":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			if dc := r.gdiObjs[r.winArg(c, 0)]; dc != nil {
				dc.bkColor = colorrefToARGB(uint32(r.winArg(c, 1)))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "SetBkMode":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			if dc := r.gdiObjs[r.winArg(c, 0)]; dc != nil {
				dc.bkMode = int(r.winArg(c, 1))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "FillRect":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dc := r.gdiObjs[r.winArg(c, 0)]
			rectPtr := r.winArg(c, 1)
			hbr := r.winArg(c, 2)
			var col uint32 = 0xffe2e8f0
			if hbr < 32 { // COLOR_* + 1 system color index!
				col = 0xff1e293b
			} else if br := r.gdiObjs[hbr]; br != nil {
				col = br.colorARGB
			}
			pix, pw, ph := r.targetPixelsForDC(dc)
			x0 := int32(r.Mem.Read32(rectPtr + 0))
			y0 := int32(r.Mem.Read32(rectPtr + 4))
			x1 := int32(r.Mem.Read32(rectPtr + 8))
			y1 := int32(r.Mem.Read32(rectPtr + 12))
			r.fillRectPixels(pix, pw, ph, x0, y0, x1, y1, col)
			if dc == nil || dc.selBmp == 0 {
				r.fbDirty = true
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "Rectangle":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			dc := r.gdiObjs[r.winArg(c, 0)]
			x0, y0, x1, y1 := int32(r.winArg(c, 1)), int32(r.winArg(c, 2)), int32(r.winArg(c, 3)), int32(r.winArg(c, 4))
			pix, pw, ph := r.targetPixelsForDC(dc)
			var fillCol, penCol uint32 = 0xffffffff, 0xff000000
			if dc != nil {
				if br := r.gdiObjs[dc.selBrush]; br != nil {
					fillCol = br.colorARGB
				}
				if pn := r.gdiObjs[dc.selPen]; pn != nil {
					penCol = pn.colorARGB
				}
			}
			r.fillRectPixels(pix, pw, ph, x0, y0, x1, y1, fillCol)
			r.drawLinePixels(pix, pw, ph, x0, y0, x1-1, y0, penCol)
			r.drawLinePixels(pix, pw, ph, x1-1, y0, x1-1, y1-1, penCol)
			r.drawLinePixels(pix, pw, ph, x1-1, y1-1, x0, y1-1, penCol)
			r.drawLinePixels(pix, pw, ph, x0, y1-1, x0, y0, penCol)
			if dc == nil || dc.selBmp == 0 {
				r.fbDirty = true
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "MoveToEx":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			if dc := r.gdiObjs[r.winArg(c, 0)]; dc != nil {
				dc.curX = int32(r.winArg(c, 1))
				dc.curY = int32(r.winArg(c, 2))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "LineTo":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dc := r.gdiObjs[r.winArg(c, 0)]
			nx, ny := int32(r.winArg(c, 1)), int32(r.winArg(c, 2))
			if dc != nil {
				pix, pw, ph := r.targetPixelsForDC(dc)
				var penCol uint32 = 0xff000000
				if pn := r.gdiObjs[dc.selPen]; pn != nil {
					penCol = pn.colorARGB
				}
				r.drawLinePixels(pix, pw, ph, dc.curX, dc.curY, nx, ny, penCol)
				dc.curX, dc.curY = nx, ny
				if dc.selBmp == 0 {
					r.fbDirty = true
				}
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "SetPixel":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			dc := r.gdiObjs[r.winArg(c, 0)]
			x, y, cr := int32(r.winArg(c, 1)), int32(r.winArg(c, 2)), uint32(r.winArg(c, 3))
			pix, pw, ph := r.targetPixelsForDC(dc)
			r.putPixel(pix, pw, ph, x, y, colorrefToARGB(cr))
			if dc == nil || dc.selBmp == 0 {
				r.fbDirty = true
			}
			r.winRet(c, tr, uint64(cr))
			return nil
		})
		return tr

	case "TextOutA", "TextOutW":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			dc := r.gdiObjs[r.winArg(c, 0)]
			x, y := int32(r.winArg(c, 1)), int32(r.winArg(c, 2))
			strPtr, n := r.winArg(c, 3), int(r.winArg(c, 4))
			var txt string
			if strings.HasSuffix(sym, "W") {
				u16 := make([]uint16, max(0, n))
				for i := 0; i < len(u16); i++ {
					u16[i] = r.Mem.Read16(strPtr + uint64(i)*2)
				}
				txt = string(decodeUTF16(u16))
			} else if n > 0 {
				txt = string(r.Mem.ReadBytes(strPtr, uint64(n)))
			}
			pix, pw, ph := r.targetPixelsForDC(dc)
			fg, bg, opq := uint32(0xff000000), uint32(0xffffffff), true
			if dc != nil {
				fg, bg, opq = dc.textColor, dc.bkColor, dc.bkMode == 2
			}
			r.drawBitmapText(pix, pw, ph, x, y, txt, fg, bg, opq)
			if dc == nil || dc.selBmp == 0 {
				r.fbDirty = true
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "DrawTextA", "DrawTextW":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			dc := r.gdiObjs[r.winArg(c, 0)]
			strPtr, n, rectPtr := r.winArg(c, 1), int(int32(r.winArg(c, 2))), r.winArg(c, 3)
			var txt string
			if strings.HasSuffix(sym, "W") {
				if n < 0 {
					txt = r.readWString(strPtr)
				} else {
					u16 := make([]uint16, n)
					for i := 0; i < n; i++ {
						u16[i] = r.Mem.Read16(strPtr + uint64(i)*2)
					}
					txt = string(decodeUTF16(u16))
				}
			} else {
				if n < 0 {
					txt = r.Mem.ReadCString(strPtr)
				} else {
					txt = string(r.Mem.ReadBytes(strPtr, uint64(n)))
				}
			}
			x, y := int32(r.Mem.Read32(rectPtr+0)), int32(r.Mem.Read32(rectPtr+4))
			pix, pw, ph := r.targetPixelsForDC(dc)
			fg, bg, opq := uint32(0xff000000), uint32(0xffffffff), false
			if dc != nil {
				fg, bg, opq = dc.textColor, dc.bkColor, dc.bkMode == 2
			}
			r.drawBitmapText(pix, pw, ph, x+2, y+2, txt, fg, bg, opq)
			if dc == nil || dc.selBmp == 0 {
				r.fbDirty = true
			}
			r.winRet(c, tr, 16)
			return nil
		})
		return tr

	case "BitBlt":
		var tr *winTrampoline
		tr = mk(9, func(r *Runtime, c *x86.CPU) error {
			dstDC := r.gdiObjs[r.winArg(c, 0)]
			dx, dy, w, h := int32(r.winArg(c, 1)), int32(r.winArg(c, 2)), int32(r.winArg(c, 3)), int32(r.winArg(c, 4))
			srcDC := r.gdiObjs[r.winArg(c, 5)]
			sx, sy := int32(r.winArg(c, 6)), int32(r.winArg(c, 7))
			rop := uint32(r.winArg(c, 8))
			dstPix, dw, dh := r.targetPixelsForDC(dstDC)
			if rop == 0x00000042 { // BLACKNESS
				r.fillRectPixels(dstPix, dw, dh, dx, dy, dx+w, dy+h, 0xff000000)
			} else if rop == 0x00FF0062 { // WHITENESS
				r.fillRectPixels(dstPix, dw, dh, dx, dy, dx+w, dy+h, 0xffffffff)
			} else {
				srcPix, sw, sh := r.targetPixelsForDC(srcDC)
				for row := int32(0); row < h; row++ {
					if sy+row < 0 || sy+row >= sh || dy+row < 0 || dy+row >= dh {
						continue
					}
					for col := int32(0); col < w; col++ {
						if sx+col < 0 || sx+col >= sw || dx+col < 0 || dx+col >= dw {
							continue
						}
						si := (int(sy+row)*int(sw) + int(sx+col)) * 4
						di := (int(dy+row)*int(dw) + int(dx+col)) * 4
						copy(dstPix[di:di+4], srcPix[si:si+4])
					}
				}
			}
			if dstDC == nil || dstDC.selBmp == 0 {
				r.fbDirty = true
				r.FrameCount++
				r.FlushScreen()
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "StretchDIBits":
		var tr *winTrampoline
		tr = mk(13, func(r *Runtime, c *x86.CPU) error {
			dstDC := r.gdiObjs[r.winArg(c, 0)]
			dx, dy, dw, dh := int32(r.winArg(c, 1)), int32(r.winArg(c, 2)), int32(r.winArg(c, 3)), int32(r.winArg(c, 4))
			_, _, sw, sh := int32(r.winArg(c, 5)), int32(r.winArg(c, 6)), int32(r.winArg(c, 7)), int32(r.winArg(c, 8))
			bitsPtr := r.winArg(c, 9)
			bmiPtr := r.winArg(c, 10)
			bmiH := int32(r.Mem.Read32(bmiPtr + 8))
			topDown := bmiH < 0
			dstPix, dpw, dph := r.targetPixelsForDC(dstDC)
			if bitsPtr != 0 && dw > 0 && dh > 0 && sw > 0 && sh > 0 {
				for y := int32(0); y < dh; y++ {
					if dy+y < 0 || dy+y >= dph {
						continue
					}
					sy := (y * sh) / dh
					if !topDown {
						sy = sh - 1 - sy
					}
					for x := int32(0); x < dw; x++ {
						if dx+x < 0 || dx+x >= dpw {
							continue
						}
						sx := (x * sw) / dw
						px := r.Mem.Read32(bitsPtr + uint64(int(sy)*int(sw)+int(sx))*4)
						di := (int(dy+y)*int(dpw) + int(dx+x)) * 4
						dstPix[di+0] = byte((px >> 16) & 0xff)
						dstPix[di+1] = byte((px >> 8) & 0xff)
						dstPix[di+2] = byte(px & 0xff)
						dstPix[di+3] = 0xff
					}
				}
			}
			if dstDC == nil || dstDC.selBmp == 0 {
				r.fbDirty = true
				r.FrameCount++
				r.FlushScreen()
			}
			r.winRet(c, tr, uint64(sh))
			return nil
		})
		return tr
	}

	return retConst(0, 0)
}

func (r *Runtime) writeMSGStruct(ptr uint64, m winMsg) {
	if ptr == 0 {
		return
	}
	if r.Mode64 {
		var buf [48]byte
		binary.LittleEndian.PutUint64(buf[0:8], m.hwnd)
		binary.LittleEndian.PutUint32(buf[8:12], m.msg)
		binary.LittleEndian.PutUint64(buf[16:24], m.wParam)
		binary.LittleEndian.PutUint64(buf[24:32], m.lParam)
		binary.LittleEndian.PutUint32(buf[36:40], uint32(r.mouseX))
		binary.LittleEndian.PutUint32(buf[40:44], uint32(r.mouseY))
		r.Mem.WriteBytes(ptr, buf[:])
	} else {
		var buf [28]byte
		binary.LittleEndian.PutUint32(buf[0:4], uint32(m.hwnd))
		binary.LittleEndian.PutUint32(buf[4:8], m.msg)
		binary.LittleEndian.PutUint32(buf[8:12], uint32(m.wParam))
		binary.LittleEndian.PutUint32(buf[12:16], uint32(m.lParam))
		binary.LittleEndian.PutUint32(buf[20:24], uint32(r.mouseX))
		binary.LittleEndian.PutUint32(buf[24:28], uint32(r.mouseY))
		r.Mem.WriteBytes(ptr, buf[:])
	}
}

func (r *Runtime) readMSGStruct(ptr uint64) winMsg {
	if ptr == 0 {
		return winMsg{}
	}
	if r.Mode64 {
		return winMsg{
			hwnd:   r.Mem.Read64(ptr + 0),
			msg:    r.Mem.Read32(ptr + 8),
			wParam: r.Mem.Read64(ptr + 16),
			lParam: r.Mem.Read64(ptr + 24),
		}
	}
	return winMsg{
		hwnd:   uint64(r.Mem.Read32(ptr + 0)),
		msg:    r.Mem.Read32(ptr + 4),
		wParam: uint64(r.Mem.Read32(ptr + 8)),
		lParam: uint64(r.Mem.Read32(ptr + 12)),
	}
}
