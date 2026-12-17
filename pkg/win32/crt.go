package win32

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

func (r *Runtime) buildCRTHandler(
	dll, sym string,
	cdecl bool,
	mk func(int, func(*Runtime, *x86.CPU) error) *winTrampoline,
	retConst func(int, uint64) *winTrampoline,
) *winTrampoline {
	_ = cdecl
	switch sym {
	// ==================== MSVCRT / UCRT Startup & C Library ====================
	case "__getmainargs", "__wgetmainargs":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			pArgc := r.winArg(c, 0)
			pArgv := r.winArg(c, 1)
			pEnv := r.winArg(c, 2)
			if pArgc != 0 {
				r.Mem.Write32(pArgc, uint32(len(r.Args)))
			}
			if pArgv != 0 {
				if sym == "__wgetmainargs" {
					r.writePtr(pArgv, r.readPtr(r.wargvAddr))
				} else {
					r.writePtr(pArgv, r.readPtr(r.argvAddr))
				}
			}
			if pEnv != 0 {
				r.writePtr(pEnv, r.readPtr(r.environAddr))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "__p__acmdln":
		return retConst(0, r.acmdlnAddr)
	case "__p__wcmdln":
		return retConst(0, r.wcmdlnAddr)
	case "__p___argc":
		return retConst(0, r.argcAddr)
	case "__p___argv":
		return retConst(0, r.argvAddr)
	case "__p___wargv":
		return retConst(0, r.wargvAddr)
	case "__p__environ", "_get_initial_narrow_environment":
		if sym == "_get_initial_narrow_environment" {
			return retConst(0, r.readPtr(r.environAddr))
		}
		return retConst(0, r.environAddr)
	case "__p__fmode":
		return retConst(0, r.fmodeAddr)
	case "__p__commode":
		return retConst(0, r.commodeAddr)
	case "__iob_func":
		return retConst(0, r.iobAddr)
	case "__acrt_iob_func":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			idx := r.winArg(c, 0)
			if idx > 2 {
				idx = 1
			}
			r.winRet(c, tr, r.iobAddr+idx*48)
			return nil
		})
		return tr
	case "_initterm", "_initterm_e":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			first := r.winArg(c, 0)
			last := r.winArg(c, 1)
			step := uint64(4)
			if r.Mode64 {
				step = 8
			}
			for p := first; p < last; p += step {
				fn := r.readPtr(p)
				if fn != 0 {
					if r.Mode64 {
						_, _ = c.CallWin64(fn)
					} else {
						_, _ = c.CallStdcall32(fn)
					}
				}
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "__set_app_type", "__setusermatherr", "_set_invalid_parameter_handler",
		"_configure_narrow_argv", "_configure_wide_argv",
		"_initialize_narrow_environment", "_initialize_wide_environment",
		"_initialize_onexit_table", "_register_onexit_function", "_crt_atexit", "atexit", "_onexit",
		"_controlfp", "_controlfp_s", "__C_specific_handler", "_amsg_exit":
		if sym == "_onexit" {
			var tr *winTrampoline
			tr = mk(1, func(r *Runtime, c *x86.CPU) error {
				r.winRet(c, tr, r.winArg(c, 0))
				return nil
			})
			return tr
		}
		return retConst(1, 0)

	case "malloc":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, r.Mem.Malloc(r.winArg(c, 0)))
			return nil
		})
		return tr
	case "calloc":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, r.Mem.Calloc(r.winArg(c, 0), r.winArg(c, 1)))
			return nil
		})
		return tr
	case "realloc":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, r.Mem.Realloc(r.winArg(c, 0), r.winArg(c, 1)))
			return nil
		})
		return tr
	case "free":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.Mem.Free(r.winArg(c, 0))
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "memcpy", "memmove":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dst, src, n := r.winArg(c, 0), r.winArg(c, 1), r.winArg(c, 2)
			if n > 0 {
				if b := r.Mem.ReadBytes(src, n); len(b) > 0 {
					r.Mem.WriteBytes(dst, b)
				}
			}
			r.winRet(c, tr, dst)
			return nil
		})
		return tr
	case "memset":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dst, val, n := r.winArg(c, 0), byte(r.winArg(c, 1)), r.winArg(c, 2)
			if n > 0 {
				buf := make([]byte, n)
				for i := range buf {
					buf[i] = val
				}
				r.Mem.WriteBytes(dst, buf)
			}
			r.winRet(c, tr, dst)
			return nil
		})
		return tr
	case "memcmp":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			p1, p2, n := r.winArg(c, 0), r.winArg(c, 1), r.winArg(c, 2)
			var cmp int64
			for i := uint64(0); i < n; i++ {
				b1, b2 := r.Mem.Read8(p1+i), r.Mem.Read8(p2+i)
				if b1 != b2 {
					cmp = int64(b1) - int64(b2)
					break
				}
			}
			r.winRet(c, tr, uint64(cmp))
			return nil
		})
		return tr
	case "strlen", "lstrlenA":
		var tr *winTrampoline
		tr = &winTrampoline{dll: dll, name: sym, cdecl32: sym == "strlen", nArgs32: 1}
		tr.fn = func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, uint64(len(r.Mem.ReadCString(r.winArg(c, 0)))))
			return nil
		}
		return tr
	case "wcslen", "lstrlenW":
		var tr *winTrampoline
		tr = &winTrampoline{dll: dll, name: sym, cdecl32: sym == "wcslen", nArgs32: 1}
		tr.fn = func(r *Runtime, c *x86.CPU) error {
			s := r.readWString(r.winArg(c, 0))
			r.winRet(c, tr, uint64(len([]rune(s))))
			return nil
		}
		return tr
	case "strcpy":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			dst := r.winArg(c, 0)
			s := r.Mem.ReadCString(r.winArg(c, 1))
			r.Mem.WriteBytes(dst, append([]byte(s), 0))
			r.winRet(c, tr, dst)
			return nil
		})
		return tr
	case "strncpy":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dst, src, n := r.winArg(c, 0), r.winArg(c, 1), int(r.winArg(c, 2))
			buf := make([]byte, n)
			copy(buf, r.Mem.ReadCString(src))
			r.Mem.WriteBytes(dst, buf)
			r.winRet(c, tr, dst)
			return nil
		})
		return tr
	case "strcmp", "_stricmp":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			a, b := r.Mem.ReadCString(r.winArg(c, 0)), r.Mem.ReadCString(r.winArg(c, 1))
			if sym == "_stricmp" {
				a, b = strings.ToLower(a), strings.ToLower(b)
			}
			r.winRet(c, tr, uint64(int64(strings.Compare(a, b))))
			return nil
		})
		return tr
	case "strncmp":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			a, b, n := r.Mem.ReadCString(r.winArg(c, 0)), r.Mem.ReadCString(r.winArg(c, 1)), int(r.winArg(c, 2))
			if len(a) > n {
				a = a[:n]
			}
			if len(b) > n {
				b = b[:n]
			}
			r.winRet(c, tr, uint64(int64(strings.Compare(a, b))))
			return nil
		})
		return tr

	case "puts":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			s := r.Mem.ReadCString(r.winArg(c, 0)) + "\n"
			r.mu.Lock()
			r.stdoutBuf.WriteString(s)
			r.mu.Unlock()
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "putchar":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			ch := byte(r.winArg(c, 0))
			r.mu.Lock()
			r.stdoutBuf.WriteByte(ch)
			r.mu.Unlock()
			r.winRet(c, tr, uint64(ch))
			return nil
		})
		return tr
	case "printf":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fmtStr := r.Mem.ReadCString(r.winArg(c, 0))
			out := r.winSprintf(c, fmtStr, 1, 0)
			r.mu.Lock()
			r.stdoutBuf.WriteString(out)
			r.mu.Unlock()
			r.winRet(c, tr, uint64(len(out)))
			return nil
		})
		return tr
	case "fprintf":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			stream := r.winArg(c, 0)
			fmtStr := r.Mem.ReadCString(r.winArg(c, 1))
			out := r.winSprintf(c, fmtStr, 2, 0)
			r.mu.Lock()
			if stream == r.iobAddr+2*48 {
				r.stderrBuf.WriteString(out)
			} else {
				r.stdoutBuf.WriteString(out)
			}
			r.mu.Unlock()
			r.winRet(c, tr, uint64(len(out)))
			return nil
		})
		return tr
	case "sprintf", "wsprintfA":
		var tr *winTrampoline
		tr = &winTrampoline{dll: dll, name: sym, cdecl32: true} // note: wsprintfA IS cdecl in user32!
		tr.fn = func(r *Runtime, c *x86.CPU) error {
			dst := r.winArg(c, 0)
			fmtStr := r.Mem.ReadCString(r.winArg(c, 1))
			out := r.winSprintf(c, fmtStr, 2, 0)
			r.Mem.WriteBytes(dst, append([]byte(out), 0))
			r.winRet(c, tr, uint64(len(out)))
			return nil
		}
		return tr
	case "snprintf", "_snprintf":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dst, maxN := r.winArg(c, 0), int(r.winArg(c, 1))
			fmtStr := r.Mem.ReadCString(r.winArg(c, 2))
			out := r.winSprintf(c, fmtStr, 3, 0)
			full := len(out)
			if maxN > 0 && dst != 0 {
				if len(out) >= maxN {
					out = out[:maxN-1]
				}
				r.Mem.WriteBytes(dst, append([]byte(out), 0))
			}
			r.winRet(c, tr, uint64(full))
			return nil
		})
		return tr
	case "__stdio_common_vfprintf":
		// (uint64 options, FILE* stream, const char* format, _locale_t locale, va_list arglist)
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			var stream, fmtPtr, vaList uint64
			if r.Mode64 {
				stream = r.winArg(c, 1)
				fmtPtr = r.winArg(c, 2)
				vaList = r.winArg(c, 4)
			} else {
				// 32-bit: options takes 2 DWORDs (idx 0, 1)
				stream = r.winArg(c, 2)
				fmtPtr = r.winArg(c, 3)
				vaList = r.winArg(c, 5)
			}
			out := r.winSprintf(c, r.Mem.ReadCString(fmtPtr), 0, vaList)
			r.mu.Lock()
			if stream == r.iobAddr+2*48 {
				r.stderrBuf.WriteString(out)
			} else {
				r.stdoutBuf.WriteString(out)
			}
			r.mu.Unlock()
			r.winRet(c, tr, uint64(len(out)))
			return nil
		})
		return tr
	case "__stdio_common_vsprintf":
		// (uint64 options, char* buffer, size_t bufferCount, const char* format, _locale_t locale, va_list arglist)
		var tr *winTrampoline
		tr = mk(6, func(r *Runtime, c *x86.CPU) error {
			var dst, maxN, fmtPtr, vaList uint64
			if r.Mode64 {
				dst = r.winArg(c, 1)
				maxN = r.winArg(c, 2)
				fmtPtr = r.winArg(c, 3)
				vaList = r.winArg(c, 5)
			} else {
				dst = r.winArg(c, 2)
				maxN = r.winArg(c, 3)
				fmtPtr = r.winArg(c, 4)
				vaList = r.winArg(c, 6)
			}
			out := r.winSprintf(c, r.Mem.ReadCString(fmtPtr), 0, vaList)
			full := len(out)
			if dst != 0 && maxN > 0 {
				if uint64(len(out)) >= maxN {
					out = out[:maxN-1]
				}
				r.Mem.WriteBytes(dst, append([]byte(out), 0))
			}
			r.winRet(c, tr, uint64(full))
			return nil
		})
		return tr

	case "fflush", "_lock_file", "_unlock_file":
		return retConst(1, 0)
	case "_errno":
		var tr *winTrampoline
		tr = mk(0, func(r *Runtime, c *x86.CPU) error {
			// Reuse commodeAddr+4 as scratch errno int32
			r.winRet(c, tr, r.commodeAddr+4)
			return nil
		})
		return tr
	case "getenv":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			k := strings.ToUpper(r.Mem.ReadCString(r.winArg(c, 0)))
			switch k {
			case "HOME", "USERPROFILE":
				r.winRet(c, tr, r.Mem.AllocCString(`C:\app`))
			case "TEMP", "TMP":
				r.winRet(c, tr, r.Mem.AllocCString(`C:\temp`))
			default:
				r.winRet(c, tr, 0)
			}
			return nil
		})
		return tr
	case "strdup", "_strdup":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			p := r.winArg(c, 0)
			if p == 0 {
				r.winRet(c, tr, 0)
				return nil
			}
			s := r.Mem.ReadCString(p)
			r.winRet(c, tr, r.Mem.AllocCString(s))
			return nil
		})
		return tr
	case "strcat", "strncat":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dst, src := r.winArg(c, 0), r.winArg(c, 1)
			dStr := r.Mem.ReadCString(dst)
			sStr := r.Mem.ReadCString(src)
			if sym == "strncat" {
				n := int(r.winArg(c, 2))
				if n >= 0 && len(sStr) > n {
					sStr = sStr[:n]
				}
			}
			r.Mem.WriteBytes(dst+uint64(len(dStr)), append([]byte(sStr), 0))
			r.winRet(c, tr, dst)
			return nil
		})
		return tr
	case "strchr", "strrchr":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			p := r.winArg(c, 0)
			ch := byte(r.winArg(c, 1))
			s := r.Mem.ReadCString(p)
			if ch == 0 {
				r.winRet(c, tr, p+uint64(len(s)))
				return nil
			}
			idx := -1
			if sym == "strchr" {
				idx = strings.IndexByte(s, ch)
			} else {
				idx = strings.LastIndexByte(s, ch)
			}
			if idx < 0 {
				r.winRet(c, tr, 0)
			} else {
				r.winRet(c, tr, p+uint64(idx))
			}
			return nil
		})
		return tr
	case "strstr":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			p1, p2 := r.winArg(c, 0), r.winArg(c, 1)
			h, needle := r.Mem.ReadCString(p1), r.Mem.ReadCString(p2)
			idx := strings.Index(h, needle)
			if idx < 0 {
				r.winRet(c, tr, 0)
			} else {
				r.winRet(c, tr, p1+uint64(idx))
			}
			return nil
		})
		return tr
	case "isalpha", "isdigit", "isalnum", "isspace", "isupper", "islower", "isxdigit", "isprint", "iscntrl", "ispunct", "tolower", "toupper":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			ch := int(int32(r.winArg(c, 0)))
			var res uint64
			switch sym {
			case "isalpha":
				if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
					res = 1
				}
			case "isdigit":
				if ch >= '0' && ch <= '9' {
					res = 1
				}
			case "isalnum":
				if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
					res = 1
				}
			case "isspace":
				if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\v' || ch == '\f' {
					res = 1
				}
			case "isupper":
				if ch >= 'A' && ch <= 'Z' {
					res = 1
				}
			case "islower":
				if ch >= 'a' && ch <= 'z' {
					res = 1
				}
			case "isxdigit":
				if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') {
					res = 1
				}
			case "isprint":
				if ch >= 0x20 && ch <= 0x7e {
					res = 1
				}
			case "iscntrl":
				if (ch >= 0 && ch < 0x20) || ch == 0x7f {
					res = 1
				}
			case "ispunct":
				if ch >= 0x21 && ch <= 0x7e && !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
					res = 1
				}
			case "tolower":
				if ch >= 'A' && ch <= 'Z' {
					res = uint64(ch + 32)
				} else {
					res = uint64(uint32(ch))
				}
			case "toupper":
				if ch >= 'a' && ch <= 'z' {
					res = uint64(ch - 32)
				} else {
					res = uint64(uint32(ch))
				}
			}
			r.winRet(c, tr, res)
			return nil
		})
		return tr
	case "strtol", "strtoul", "strtoll", "strtoull", "_strtoi64", "_strtoui64":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			sPtr, endPtr, base := r.winArg(c, 0), r.winArg(c, 1), int(int32(r.winArg(c, 2)))
			s := r.Mem.ReadCString(sPtr)
			i := 0
			for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
				i++
			}
			start := i
			if i < len(s) && (s[i] == '+' || s[i] == '-') {
				i++
			}
			if (base == 0 || base == 16) && i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
				base = 16
				i += 2
			} else if base == 0 && i < len(s) && s[i] == '0' {
				base = 8
			} else if base == 0 {
				base = 10
			}
			digitsStart := i
			for i < len(s) {
				ch := s[i]
				var d int
				switch {
				case ch >= '0' && ch <= '9':
					d = int(ch - '0')
				case ch >= 'a' && ch <= 'z':
					d = int(ch-'a') + 10
				case ch >= 'A' && ch <= 'Z':
					d = int(ch-'A') + 10
				default:
					d = 99
				}
				if d >= base {
					break
				}
				i++
			}
			if i == digitsStart {
				if endPtr != 0 {
					r.writePtr(endPtr, sPtr)
				}
				r.winRet(c, tr, 0)
				return nil
			}
			if endPtr != 0 {
				r.writePtr(endPtr, sPtr+uint64(i))
			}
			sub := s[start:i]
			if strings.Contains(sym, "u") {
				uv, _ := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(sub, "+"), "0x"), base, 64)
				r.winRet(c, tr, uv)
			} else {
				iv, _ := strconv.ParseInt(sub, 0, 64)
				if iv == 0 && base != 10 {
					iv, _ = strconv.ParseInt(strings.Replace(strings.Replace(sub, "0x", "", 1), "0X", "", 1), base, 64)
				}
				r.winRet(c, tr, uint64(iv))
			}
			return nil
		})
		return tr
	case "strtod", "strtof", "atof":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			sPtr := r.winArg(c, 0)
			var endPtr uint64
			if sym != "atof" {
				endPtr = r.winArg(c, 1)
			}
			s := r.Mem.ReadCString(sPtr)
			i := 0
			for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
				i++
			}
			start := i
			if i < len(s) && (s[i] == '+' || s[i] == '-') {
				i++
			}
			hasDot, hasExp := false, false
			for i < len(s) {
				ch := s[i]
				if ch >= '0' && ch <= '9' {
					i++
				} else if ch == '.' && !hasDot && !hasExp {
					hasDot = true
					i++
				} else if (ch == 'e' || ch == 'E') && !hasExp {
					hasExp = true
					i++
					if i < len(s) && (s[i] == '+' || s[i] == '-') {
						i++
					}
				} else {
					break
				}
			}
			val, err := strconv.ParseFloat(strings.TrimSpace(s[start:i]), 64)
			if err != nil {
				if endPtr != 0 {
					r.writePtr(endPtr, sPtr)
				}
				val = 0
			} else if endPtr != 0 {
				r.writePtr(endPtr, sPtr+uint64(i))
			}
			if r.Mode64 {
				if sym == "strtof" {
					c.XMMSetF32(0, 0, float32(val))
				} else {
					c.XMMSetF64(0, 0, val)
				}
				c.RIP = c.Pop(64)
			} else {
				c.FPUTop = (c.FPUTop - 1) & 7
				c.FPU[c.FPUTop] = val
				c.RIP = c.Pop(32)
			}
			return nil
		})
		return tr
	case "fopen", "_wfopen", "fopen_s", "_wfopen_s":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			isS := strings.HasSuffix(sym, "_s")
			isW := strings.Contains(sym, "wfopen")
			var outPP, pathPtr, modePtr uint64
			if isS {
				outPP, pathPtr, modePtr = r.winArg(c, 0), r.winArg(c, 1), r.winArg(c, 2)
			} else {
				pathPtr, modePtr = r.winArg(c, 0), r.winArg(c, 1)
			}
			var raw, mode string
			if isW {
				raw = r.readWString(pathPtr)
				mode = r.readWString(modePtr)
			} else {
				raw = r.Mem.ReadCString(pathPtr)
				mode = r.Mem.ReadCString(modePtr)
			}
			vp := r.winToVFSPath(raw)
			r.mu.Lock()
			cur, exists := r.Files[vp]
			isWrite := strings.ContainsAny(mode, "wa+")
			if !exists && !isWrite {
				r.mu.Unlock()
				if isS {
					if outPP != 0 {
						r.writePtr(outPP, 0)
					}
					r.winRet(c, tr, 2) // ENOENT
				} else {
					r.winRet(c, tr, 0)
				}
				return nil
			}
			if strings.Contains(mode, "w") || !exists {
				r.mkdirAll(path.Dir(vp))
				cur = []byte{}
				r.Files[vp] = cur
			}
			h := r.nextHandle
			r.nextHandle++
			pos := int64(0)
			if strings.Contains(mode, "a") {
				pos = int64(len(cur))
			}
			r.openFiles[h] = &winOpenFile{path: vp, pos: pos}
			r.mu.Unlock()

			fStruct := r.Mem.Calloc(1, 48)
			r.Mem.Write32(fStruct+24, uint32(h))
			if isS {
				if outPP != 0 {
					r.writePtr(outPP, fStruct)
				}
				r.winRet(c, tr, 0)
			} else {
				r.winRet(c, tr, fStruct)
			}
			return nil
		})
		return tr
	case "fclose":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			if fp != 0 {
				h := uint64(r.Mem.Read32(fp + 24))
				if h >= 3 {
					r.mu.Lock()
					delete(r.openFiles, h)
					r.mu.Unlock()
				}
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "fread":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			dst, sz, cnt, fp := r.winArg(c, 0), r.winArg(c, 1), r.winArg(c, 2), r.winArg(c, 3)
			if fp == 0 || sz == 0 || cnt == 0 {
				r.winRet(c, tr, 0)
				return nil
			}
			total := sz * cnt
			h := uint64(r.Mem.Read32(fp + 24))
			r.mu.Lock()
			wf := r.openFiles[h]
			var chunk []byte
			if wf != nil {
				data := r.Files[wf.path]
				if int(wf.pos) < len(data) {
					end := min(len(data), int(wf.pos)+int(total))
					chunk = append([]byte(nil), data[int(wf.pos):end]...)
					wf.pos = int64(end)
				} else {
					r.Mem.Write32(fp+16, 1) // EOF flag
				}
			}
			r.mu.Unlock()
			if len(chunk) > 0 {
				r.Mem.WriteBytes(dst, chunk)
			}
			r.winRet(c, tr, uint64(len(chunk))/sz)
			return nil
		})
		return tr
	case "fwrite":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			src, sz, cnt, fp := r.winArg(c, 0), r.winArg(c, 1), r.winArg(c, 2), r.winArg(c, 3)
			if fp == 0 || sz == 0 || cnt == 0 {
				r.winRet(c, tr, 0)
				return nil
			}
			total := sz * cnt
			data := r.Mem.ReadBytes(src, min(total, 16<<20))
			h := uint64(r.Mem.Read32(fp + 24))
			r.mu.Lock()
			switch h {
			case 1:
				r.stdoutBuf.Write(data)
			case 2:
				r.stderrBuf.Write(data)
			default:
				if wf := r.openFiles[h]; wf != nil {
					cur := r.Files[wf.path]
					end := int(wf.pos) + len(data)
					if end > len(cur) {
						grown := make([]byte, end)
						copy(grown, cur)
						cur = grown
					}
					copy(cur[int(wf.pos):end], data)
					r.Files[wf.path] = cur
					wf.pos = int64(end)
				}
			}
			r.mu.Unlock()
			r.winRet(c, tr, cnt)
			return nil
		})
		return tr
	case "fputc", "putc":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			ch, fp := byte(r.winArg(c, 0)), r.winArg(c, 1)
			h := uint64(1)
			if fp != 0 {
				h = uint64(r.Mem.Read32(fp + 24))
			}
			r.mu.Lock()
			switch h {
			case 1:
				r.stdoutBuf.WriteByte(ch)
			case 2:
				r.stderrBuf.WriteByte(ch)
			default:
				if wf := r.openFiles[h]; wf != nil {
					cur := r.Files[wf.path]
					end := int(wf.pos) + 1
					if end > len(cur) {
						cur = append(cur, make([]byte, end-len(cur))...)
					}
					cur[int(wf.pos)] = ch
					r.Files[wf.path] = cur
					wf.pos = int64(end)
				}
			}
			r.mu.Unlock()
			r.winRet(c, tr, uint64(ch))
			return nil
		})
		return tr
	case "fputs":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			s, fp := r.Mem.ReadCString(r.winArg(c, 0)), r.winArg(c, 1)
			h := uint64(1)
			if fp != 0 {
				h = uint64(r.Mem.Read32(fp + 24))
			}
			r.mu.Lock()
			switch h {
			case 1:
				r.stdoutBuf.WriteString(s)
			case 2:
				r.stderrBuf.WriteString(s)
			default:
				if wf := r.openFiles[h]; wf != nil {
					b := []byte(s)
					cur := r.Files[wf.path]
					end := int(wf.pos) + len(b)
					if end > len(cur) {
						grown := make([]byte, end)
						copy(grown, cur)
						cur = grown
					}
					copy(cur[int(wf.pos):end], b)
					r.Files[wf.path] = cur
					wf.pos = int64(end)
				}
			}
			r.mu.Unlock()
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "fgetc", "getc":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			if fp == 0 {
				r.winRet(c, tr, ^uint64(0))
				return nil
			}
			h := uint64(r.Mem.Read32(fp + 24))
			r.mu.Lock()
			wf := r.openFiles[h]
			var out uint64 = ^uint64(0)
			if wf != nil {
				data := r.Files[wf.path]
				if int(wf.pos) < len(data) {
					out = uint64(data[int(wf.pos)])
					wf.pos++
				} else {
					r.Mem.Write32(fp+16, 1)
				}
			}
			r.mu.Unlock()
			if !r.Mode64 && out == ^uint64(0) {
				out = 0xffffffff
			}
			r.winRet(c, tr, out)
			return nil
		})
		return tr
	case "ungetc":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			ch, fp := r.winArg(c, 0), r.winArg(c, 1)
			if fp != 0 {
				h := uint64(r.Mem.Read32(fp + 24))
				r.mu.Lock()
				if wf := r.openFiles[h]; wf != nil && wf.pos > 0 {
					wf.pos--
				}
				r.mu.Unlock()
				r.Mem.Write32(fp+16, 0)
			}
			r.winRet(c, tr, ch)
			return nil
		})
		return tr
	case "fgets":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			dst, maxN, fp := r.winArg(c, 0), int(r.winArg(c, 1)), r.winArg(c, 2)
			if fp == 0 || maxN <= 0 || dst == 0 {
				r.winRet(c, tr, 0)
				return nil
			}
			h := uint64(r.Mem.Read32(fp + 24))
			r.mu.Lock()
			wf := r.openFiles[h]
			var line []byte
			if wf != nil {
				data := r.Files[wf.path]
				if int(wf.pos) >= len(data) {
					r.Mem.Write32(fp+16, 1)
					r.mu.Unlock()
					r.winRet(c, tr, 0)
					return nil
				}
				for len(line) < maxN-1 && int(wf.pos) < len(data) {
					b := data[int(wf.pos)]
					wf.pos++
					line = append(line, b)
					if b == '\n' {
						break
					}
				}
			}
			r.mu.Unlock()
			if len(line) == 0 {
				r.winRet(c, tr, 0)
				return nil
			}
			r.Mem.WriteBytes(dst, append(line, 0))
			r.winRet(c, tr, dst)
			return nil
		})
		return tr
	case "fseek", "_fseeki64":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			var off int64
			var whence int
			if sym == "_fseeki64" && !r.Mode64 {
				off = int64(r.winArg(c, 1) | (r.winArg(c, 2) << 32))
				whence = int(r.winArg(c, 3))
			} else if r.Mode64 {
				off = int64(r.winArg(c, 1))
				whence = int(int32(r.winArg(c, 2)))
			} else {
				off = int64(int32(r.winArg(c, 1)))
				whence = int(int32(r.winArg(c, 2)))
			}
			if fp != 0 {
				h := uint64(r.Mem.Read32(fp + 24))
				r.mu.Lock()
				if wf := r.openFiles[h]; wf != nil {
					sz := int64(len(r.Files[wf.path]))
					switch whence {
					case 0:
						wf.pos = off
					case 1:
						wf.pos += off
					case 2:
						wf.pos = sz + off
					}
					if wf.pos < 0 {
						wf.pos = 0
					}
				}
				r.mu.Unlock()
				r.Mem.Write32(fp+16, 0)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "ftell", "_ftelli64":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			var pos int64
			if fp != 0 {
				h := uint64(r.Mem.Read32(fp + 24))
				r.mu.Lock()
				if wf := r.openFiles[h]; wf != nil {
					pos = wf.pos
				}
				r.mu.Unlock()
			}
			r.winRet(c, tr, uint64(pos))
			return nil
		})
		return tr
	case "rewind":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			if fp != 0 {
				h := uint64(r.Mem.Read32(fp + 24))
				r.mu.Lock()
				if wf := r.openFiles[h]; wf != nil {
					wf.pos = 0
				}
				r.mu.Unlock()
				r.Mem.Write32(fp+16, 0)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "feof":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			var eof uint32
			if fp != 0 {
				eof = r.Mem.Read32(fp + 16)
				if eof == 0 {
					h := uint64(r.Mem.Read32(fp + 24))
					r.mu.Lock()
					if wf := r.openFiles[h]; wf != nil && int(wf.pos) >= len(r.Files[wf.path]) {
						eof = 1
					}
					r.mu.Unlock()
				}
			}
			r.winRet(c, tr, uint64(eof))
			return nil
		})
		return tr
	case "ferror":
		return retConst(1, 0)
	case "_fileno", "fileno":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fp := r.winArg(c, 0)
			if fp == 0 {
				r.winRet(c, tr, ^uint64(0))
				return nil
			}
			r.winRet(c, tr, uint64(r.Mem.Read32(fp+24)))
			return nil
		})
		return tr
	case "_isatty", "isatty":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			fd := r.winArg(c, 0)
			if fd <= 2 {
				r.winRet(c, tr, 1)
			} else {
				r.winRet(c, tr, 0)
			}
			return nil
		})
		return tr
	case "atoi", "atol":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			v, _ := strconv.ParseInt(strings.TrimSpace(r.Mem.ReadCString(r.winArg(c, 0))), 10, 64)
			r.winRet(c, tr, uint64(v))
			return nil
		})
		return tr
	case "rand":
		var tr *winTrampoline
		tr = mk(0, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, ((c.Steps*214013+2531011)>>16)&0x7fff)
			return nil
		})
		return tr
	case "srand":
		return retConst(1, 0)
	case "time", "_time64":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			now := uint64(time.Now().Unix())
			if p := r.winArg(c, 0); p != 0 {
				r.Mem.Write64(p, now)
			}
			r.winRet(c, tr, now)
			return nil
		})
		return tr
	case "qsort":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			base, n, sz, cmpFn := r.winArg(c, 0), int(r.winArg(c, 1)), r.winArg(c, 2), r.winArg(c, 3)
			if n > 1 && sz > 0 {
				items := make([][]byte, n)
				for i := 0; i < n; i++ {
					items[i] = r.Mem.ReadBytes(base+uint64(i)*sz, sz)
				}
				aPtr, bPtr := r.Mem.Malloc(sz), r.Mem.Malloc(sz)
				sort.SliceStable(items, func(i, j int) bool {
					r.Mem.WriteBytes(aPtr, items[i])
					r.Mem.WriteBytes(bPtr, items[j])
					if r.Mode64 {
						rv, _ := c.CallWin64(cmpFn, aPtr, bPtr)
						return int32(rv) < 0
					}
					rv, _ := c.CallStdcall32(cmpFn, uint32(aPtr), uint32(bPtr))
					return int32(rv) < 0
				})
				for i := 0; i < n; i++ {
					r.Mem.WriteBytes(base+uint64(i)*sz, items[i])
				}
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	// Math functions in msvcrt/ucrtbase
	case "sin", "sinf", "cos", "cosf", "tan", "tanf", "sqrt", "sqrtf", "fabs", "floor", "ceil", "atan2", "atan2f", "pow", "powf":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			isF32 := strings.HasSuffix(sym, "f") && sym != "floor"
			var a, b float64
			if r.Mode64 {
				if isF32 {
					a = float64(c.XMMGetF32(0, 0))
					b = float64(c.XMMGetF32(1, 0))
				} else {
					a = c.XMMGetF64(0, 0)
					b = c.XMMGetF64(1, 0)
				}
			} else {
				sp := uint64(uint32(c.Reg[x86.RSP]) + 4)
				if isF32 {
					a = float64(r.Mem.ReadF32(sp))
					b = float64(r.Mem.ReadF32(sp + 4))
				} else {
					a = r.Mem.ReadF64(sp)
					b = r.Mem.ReadF64(sp + 8)
				}
			}
			var res float64
			switch strings.TrimSuffix(sym, "f") {
			case "sin":
				res = math.Sin(a)
			case "cos":
				res = math.Cos(a)
			case "tan":
				res = math.Tan(a)
			case "sqrt":
				res = math.Sqrt(a)
			case "fa", "fabs":
				res = math.Abs(a)
			case "floor":
				res = math.Floor(a)
			case "ceil":
				res = math.Ceil(a)
			case "atan2":
				res = math.Atan2(a, b)
			case "pow":
				res = math.Pow(a, b)
			}
			if r.Mode64 {
				if isF32 {
					c.XMMSetF32(0, 0, float32(res))
				} else {
					c.XMMSetF64(0, 0, res)
				}
				c.RIP = c.Pop(64)
			} else {
				c.FPUTop = (c.FPUTop - 1) & 7
				c.FPU[c.FPUTop] = res
				c.RIP = c.Pop(32)
			}
			return nil
		})
		return tr
	}

	// Default safe fallback for unimplemented Win32/CRT query
	return retConst(0, 0)
}

func decodeUTF16(u16 []uint16) []rune {
	var out []rune
	for _, w := range u16 {
		if w == 0 {
			break
		}
		out = append(out, rune(w))
	}
	return out
}

func (r *Runtime) winSprintf(c *x86.CPU, format string, firstArg int, vaList uint64) string {
	var out strings.Builder
	argIdx := firstArg
	vaCur := vaList

	nextWord := func() uint64 {
		if vaList != 0 {
			if r.Mode64 {
				v := r.Mem.Read64(vaCur)
				vaCur += 8
				return v
			}
			v := uint64(r.Mem.Read32(vaCur))
			vaCur += 4
			return v
		}
		v := r.winArg(c, argIdx)
		argIdx++
		return v
	}
	nextF64 := func() float64 {
		if vaList != 0 {
			f := r.Mem.ReadF64(vaCur)
			vaCur += 8
			return f
		}
		if r.Mode64 {
			if argIdx < 4 {
				f := c.XMMGetF64(argIdx, 0)
				if f == 0 {
					// Variadic Win64 callers mirror XMM args into integer home registers!
					f = math.Float64frombits(r.winArg(c, argIdx))
				}
				argIdx++
				return f
			}
			return math.Float64frombits(nextWord())
		}
		lo := nextWord()
		hi := nextWord()
		return math.Float64frombits((hi << 32) | lo)
	}

	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			out.WriteByte(format[i])
			continue
		}
		i++
		if i >= len(format) {
			break
		}
		if format[i] == '%' {
			out.WriteByte('%')
			continue
		}
		start := i
		for i < len(format) && strings.ContainsRune("-+ #0", rune(format[i])) {
			i++
		}
		for i < len(format) && format[i] >= '0' && format[i] <= '9' {
			i++
		}
		if i < len(format) && format[i] == '.' {
			i++
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				i++
			}
		}
		is64 := false
		if i+2 < len(format) && format[i:i+3] == "I64" {
			is64 = true
			i += 3
		} else {
			for i < len(format) && (format[i] == 'l' || format[i] == 'h' || format[i] == 'z' || format[i] == 'I') {
				if format[i] == 'l' || format[i] == 'z' {
					is64 = true
				}
				i++
			}
		}
		if i >= len(format) {
			break
		}
		verb := format[i]
		cleanMod := strings.TrimRight(format[start:i], "lhzI64")

		switch verb {
		case 'd', 'i':
			if is64 && !r.Mode64 {
				lo := nextWord()
				hi := nextWord()
				out.WriteString(fmt.Sprintf("%"+cleanMod+"d", int64((hi<<32)|lo)))
			} else if is64 {
				out.WriteString(fmt.Sprintf("%"+cleanMod+"d", int64(nextWord())))
			} else {
				out.WriteString(fmt.Sprintf("%"+cleanMod+"d", int32(nextWord())))
			}
		case 'u':
			v := nextWord()
			if !is64 {
				v &= 0xffffffff
			}
			out.WriteString(fmt.Sprintf("%"+cleanMod+"d", v))
		case 'x', 'X':
			v := nextWord()
			if !is64 {
				v &= 0xffffffff
			}
			out.WriteString(fmt.Sprintf("%"+cleanMod+string(verb), v))
		case 'p':
			out.WriteString(fmt.Sprintf("0x%x", nextWord()))
		case 'c':
			out.WriteByte(byte(nextWord()))
		case 's':
			p := nextWord()
			if p == 0 {
				out.WriteString("(null)")
			} else {
				out.WriteString(r.Mem.ReadCString(p))
			}
		case 'S':
			p := nextWord()
			if p == 0 {
				out.WriteString("(null)")
			} else {
				out.WriteString(r.readWString(p))
			}
		case 'f', 'F', 'g', 'G', 'e', 'E':
			out.WriteString(fmt.Sprintf("%"+cleanMod+string(verb), nextF64()))
		default:
			out.WriteByte(verb)
		}
	}
	return out.String()
}
