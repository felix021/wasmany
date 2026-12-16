package win32

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

const (
	stdInputHandle  = 0xFFFFFFF6
	stdOutputHandle = 0xFFFFFFF5
	stdErrorHandle  = 0xFFFFFFF4
	processHeapPtr  = 0x77001000
)

func resolveOrdinalName(dll string, ord uint16) string {
	switch {
	case strings.HasPrefix(dll, "ws2_32"):
		switch ord {
		case 1:
			return "accept"
		case 2:
			return "bind"
		case 3:
			return "closesocket"
		case 4:
			return "connect"
		case 9:
			return "htons"
		case 12:
			return "inet_ntoa"
		case 13:
			return "listen"
		case 16:
			return "recv"
		case 19:
			return "send"
		case 23:
			return "socket"
		case 111:
			return "WSAGetLastError"
		case 115:
			return "WSAStartup"
		case 116:
			return "WSACleanup"
		}
	}
	return fmt.Sprintf("Ordinal_%d", ord)
}

func (r *Runtime) initCRTGlobals() {
	ptrSz := uint64(4)
	if r.Mode64 {
		ptrSz = 8
	}
	cmdA := r.Mem.AllocCString(r.CmdLine)
	cmdW := r.allocWString(r.CmdLine)
	r.acmdlnAddr = r.Mem.Calloc(1, 8)
	r.wcmdlnAddr = r.Mem.Calloc(1, 8)
	r.writePtr(r.acmdlnAddr, cmdA)
	r.writePtr(r.wcmdlnAddr, cmdW)

	r.argcAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write32(r.argcAddr, uint32(len(r.Args)))

	argvTbl := r.Mem.Calloc(uint64(len(r.Args)+1), ptrSz)
	wargvTbl := r.Mem.Calloc(uint64(len(r.Args)+1), ptrSz)
	for i, a := range r.Args {
		r.writePtr(argvTbl+uint64(i)*ptrSz, r.Mem.AllocCString(a))
		r.writePtr(wargvTbl+uint64(i)*ptrSz, r.allocWString(a))
	}
	r.argvAddr = r.Mem.Calloc(1, 8)
	r.wargvAddr = r.Mem.Calloc(1, 8)
	r.writePtr(r.argvAddr, argvTbl)
	r.writePtr(r.wargvAddr, wargvTbl)

	envTbl := r.Mem.Calloc(4, ptrSz)
	r.writePtr(envTbl+0*ptrSz, r.Mem.AllocCString(`PATH=C:\Windows\System32;C:\app`))
	r.writePtr(envTbl+1*ptrSz, r.Mem.AllocCString(`USERPROFILE=C:\app`))
	r.writePtr(envTbl+2*ptrSz, r.Mem.AllocCString(`TEMP=C:\temp`))
	r.environAddr = r.Mem.Calloc(1, 8)
	r.writePtr(r.environAddr, envTbl)

	r.fmodeAddr = r.Mem.Calloc(1, 8)
	r.commodeAddr = r.Mem.Calloc(1, 8)
	// _iob array of 3 FILE structs (48 bytes each)
	r.iobAddr = r.Mem.Calloc(3, 64)
	r.Mem.Write32(r.iobAddr+0*48+24, 0)
	r.Mem.Write32(r.iobAddr+1*48+24, 1)
	r.Mem.Write32(r.iobAddr+2*48+24, 2)
}

func (r *Runtime) writePtr(addr, val uint64) {
	if r.Mode64 {
		r.Mem.Write64(addr, val)
	} else {
		r.Mem.Write32(addr, uint32(val))
	}
}

func (r *Runtime) readPtr(addr uint64) uint64 {
	if r.Mode64 {
		return r.Mem.Read64(addr)
	}
	return uint64(r.Mem.Read32(addr))
}

func (r *Runtime) winArg(c *x86.CPU, idx int) uint64 {
	if r.Mode64 {
		switch idx {
		case 0:
			return c.Reg[x86.RCX]
		case 1:
			return c.Reg[x86.RDX]
		case 2:
			return c.Reg[x86.R8]
		case 3:
			return c.Reg[x86.R9]
		default:
			// RSP+0 is return address, RSP+8..RSP+32 is 32B shadow space, RSP+40 is 5th arg (idx=4)!
			return r.Mem.Read64(c.Reg[x86.RSP] + 8 + uint64(idx)*8)
		}
	}
	return uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(idx)*4)))
}

func (r *Runtime) winRet(c *x86.CPU, tr *winTrampoline, val uint64) {
	if r.Mode64 {
		c.Reg[x86.RAX] = val
		c.RIP = c.Pop(64)
		return
	}
	c.SetReg(x86.RAX, 32, false, val)
	retAddr := c.Pop(32)
	if tr != nil && !tr.cdecl32 && tr.nArgs32 > 0 {
		c.Reg[x86.RSP] = uint64(uint32(c.Reg[x86.RSP]) + uint32(tr.nArgs32*4))
	}
	c.RIP = retAddr
}

func (r *Runtime) setLastError(code uint32) {
	r.lastError = code
	if r.tebAddr != 0 {
		if r.Mode64 {
			r.Mem.Write32(r.tebAddr+0x68, code)
		} else {
			r.Mem.Write32(r.tebAddr+0x34, code)
		}
	}
}

func (r *Runtime) registerTramp(tr *winTrampoline) uint64 {
	addr := r.nextTramp
	r.nextTramp += 8
	r.tramps[addr] = tr
	return addr
}

func (r *Runtime) handleTrampoline(c *x86.CPU, addr uint64) error {
	tr, ok := r.tramps[addr]
	if !ok {
		r.winRet(c, nil, 0)
		return nil
	}
	if tr.comIface != "" {
		return r.handleCOMMethod(c, tr)
	}
	if tr.fn != nil {
		return tr.fn(r, c)
	}
	r.winRet(c, tr, 0)
	return nil
}

func isCRTModule(dll string) bool {
	return strings.HasPrefix(dll, "msvcrt") ||
		strings.HasPrefix(dll, "ucrtbase") ||
		strings.HasPrefix(dll, "api-ms-win-crt-") ||
		strings.HasPrefix(dll, "vcruntime") ||
		strings.HasPrefix(dll, "msvcp")
}

func (r *Runtime) resolveWinImport(dll, sym string) uint64 {
	dll = strings.ToLower(strings.TrimSpace(dll))
	if !strings.HasSuffix(dll, ".dll") && dll != "" {
		dll += ".dll"
	}

	// Check CRT DATA exports first (PE IAT entries resolved directly to guest variable addresses!)
	if isCRTModule(dll) {
		switch sym {
		case "_acmdln":
			return r.acmdlnAddr
		case "_wcmdln":
			return r.wcmdlnAddr
		case "__argc":
			return r.argcAddr
		case "__argv":
			return r.argvAddr
		case "__wargv":
			return r.wargvAddr
		case "_environ":
			return r.environAddr
		case "_fmode":
			return r.fmodeAddr
		case "_commode":
			return r.commodeAddr
		case "_iob":
			return r.iobAddr
		}
	}

	key := dll + "!" + sym
	if addr, ok := r.apiCache[key]; ok {
		return addr
	}

	tr := r.buildWinAPIHandler(dll, sym)
	addr := r.registerTramp(tr)
	r.apiCache[key] = addr
	return addr
}

func (r *Runtime) buildWinAPIHandler(dll, sym string) *winTrampoline {
	// Delegate user32 / gdi32 / winmm / input
	if tr := r.buildUserGDIHandler(dll, sym); tr != nil {
		return tr
	}
	// Delegate DirectX 9 / 11 / 12 / DXGI / D3DCompiler
	if tr := r.buildDirectXHandler(dll, sym); tr != nil {
		return tr
	}

	cdecl := isCRTModule(dll)
	mk := func(nArgs int, fn func(r *Runtime, c *x86.CPU) error) *winTrampoline {
		var tr *winTrampoline
		tr = &winTrampoline{
			dll:     dll,
			name:    sym,
			cdecl32: cdecl,
			nArgs32: nArgs,
			fn:      fn,
		}
		return tr
	}
	retConst := func(nArgs int, val uint64) *winTrampoline {
		var tr *winTrampoline
		tr = &winTrampoline{
			dll:     dll,
			name:    sym,
			cdecl32: cdecl,
			nArgs32: nArgs,
			fn: func(r *Runtime, c *x86.CPU) error {
				r.winRet(c, tr, val)
				return nil
			},
		}
		return tr
	}

	switch sym {
	// ==================== Process, Modules & Dynamic Linking ====================
	case "ExitProcess", "RtlExitUserProcess":
		return mk(1, func(r *Runtime, c *x86.CPU) error {
			c.ExitCode = int(int32(r.winArg(c, 0)))
			return x86.ErrProcessExited
		})
	case "TerminateProcess":
		return mk(2, func(r *Runtime, c *x86.CPU) error {
			c.ExitCode = int(int32(r.winArg(c, 1)))
			return x86.ErrProcessExited
		})
	case "exit", "_exit", "_Exit", "quick_exit", "_cexit", "_c_exit":
		if sym == "_cexit" || sym == "_c_exit" {
			return retConst(0, 0)
		}
		return mk(1, func(r *Runtime, c *x86.CPU) error {
			c.ExitCode = int(int32(r.winArg(c, 0)))
			return x86.ErrProcessExited
		})
	case "abort":
		return mk(0, func(r *Runtime, c *x86.CPU) error {
			c.ExitCode = 3
			return x86.ErrProcessExited
		})

	case "GetModuleHandleA", "GetModuleHandleW":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			ptr := r.winArg(c, 0)
			if ptr == 0 {
				r.winRet(c, tr, r.ImageBase)
				return nil
			}
			var name string
			if strings.HasSuffix(sym, "W") {
				name = r.readWString(ptr)
			} else {
				name = r.Mem.ReadCString(ptr)
			}
			low := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
			if !strings.Contains(low, ".") {
				low += ".dll"
			}
			if h, ok := r.loadedModules[low]; ok {
				r.winRet(c, tr, h)
				return nil
			}
			h := 0x70000000 + uint64(len(r.loadedModules)+1)*0x10000
			r.loadedModules[low] = h
			r.winRet(c, tr, h)
			return nil
		})
		return tr

	case "GetModuleHandleExA", "GetModuleHandleExW":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			outPtr := r.winArg(c, 2)
			if outPtr != 0 {
				r.writePtr(outPtr, r.ImageBase)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "LoadLibraryA", "LoadLibraryW", "LoadLibraryExA", "LoadLibraryExW":
		nArgs := 1
		if strings.Contains(sym, "Ex") {
			nArgs = 3
		}
		var tr *winTrampoline
		tr = mk(nArgs, func(r *Runtime, c *x86.CPU) error {
			ptr := r.winArg(c, 0)
			var name string
			if strings.HasSuffix(sym, "W") {
				name = r.readWString(ptr)
			} else {
				name = r.Mem.ReadCString(ptr)
			}
			low := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
			if !strings.Contains(low, ".") {
				low += ".dll"
			}
			if h, ok := r.loadedModules[low]; ok {
				r.winRet(c, tr, h)
				return nil
			}
			h := 0x70000000 + uint64(len(r.loadedModules)+1)*0x10000
			r.loadedModules[low] = h
			r.winRet(c, tr, h)
			return nil
		})
		return tr

	case "FreeLibrary":
		return retConst(1, 1)

	case "GetProcAddress":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			hMod := r.winArg(c, 0)
			nameOrOrd := r.winArg(c, 1)
			dllName := "kernel32.dll"
			for k, v := range r.loadedModules {
				if v == hMod && k != "" {
					dllName = k
					break
				}
			}
			var fnName string
			if nameOrOrd < 0x10000 {
				fnName = resolveOrdinalName(dllName, uint16(nameOrOrd))
			} else {
				fnName = r.Mem.ReadCString(nameOrOrd)
			}
			r.winRet(c, tr, r.resolveWinImport(dllName, fnName))
			return nil
		})
		return tr

	case "GetModuleFileNameA", "GetModuleFileNameW":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			buf := r.winArg(c, 1)
			nSize := int(r.winArg(c, 2))
			if strings.HasSuffix(sym, "W") {
				w := encodeUTF16Z(r.ExePath)
				if len(w) > nSize*2 && nSize > 0 {
					w = w[:nSize*2]
				}
				r.Mem.WriteBytes(buf, w)
				r.winRet(c, tr, uint64(len(r.ExePath)))
			} else {
				b := append([]byte(r.ExePath), 0)
				if len(b) > nSize && nSize > 0 {
					b = b[:nSize]
				}
				r.Mem.WriteBytes(buf, b)
				r.winRet(c, tr, uint64(len(r.ExePath)))
			}
			return nil
		})
		return tr

	case "GetCommandLineA":
		return retConst(0, r.readPtr(r.acmdlnAddr))
	case "GetCommandLineW":
		return retConst(0, r.readPtr(r.wcmdlnAddr))

	case "GetStartupInfoA", "GetStartupInfoW":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			si := r.winArg(c, 0)
			if si != 0 {
				sz := 68
				if r.Mode64 {
					sz = 104
				}
				r.Mem.WriteBytes(si, make([]byte, sz))
				r.Mem.Write32(si, uint32(sz))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "GetEnvironmentStrings", "GetEnvironmentStringsA":
		var tr *winTrampoline
		tr = mk(0, func(r *Runtime, c *x86.CPU) error {
			env := "PATH=C:\\Windows\\System32\x00TEMP=C:\\temp\x00\x00"
			p := r.Mem.Malloc(uint64(len(env)))
			r.Mem.WriteBytes(p, []byte(env))
			r.winRet(c, tr, p)
			return nil
		})
		return tr
	case "GetEnvironmentStringsW":
		var tr *winTrampoline
		tr = mk(0, func(r *Runtime, c *x86.CPU) error {
			b := append(encodeUTF16Z("PATH=C:\\Windows\\System32"), 0, 0)
			p := r.Mem.Malloc(uint64(len(b)))
			r.Mem.WriteBytes(p, b)
			r.winRet(c, tr, p)
			return nil
		})
		return tr
	case "FreeEnvironmentStringsA", "FreeEnvironmentStringsW":
		return retConst(1, 1)
	case "GetEnvironmentVariableA", "GetEnvironmentVariableW":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			r.setLastError(203) // ERROR_ENVVAR_NOT_FOUND
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	// ==================== Memory & Heaps ====================
	case "GetProcessHeap", "HeapCreate":
		if sym == "HeapCreate" {
			return retConst(3, processHeapPtr)
		}
		return retConst(0, processHeapPtr)
	case "HeapDestroy":
		return retConst(1, 1)
	case "HeapAlloc", "RtlAllocateHeap":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			flags := r.winArg(c, 1)
			sz := r.winArg(c, 2)
			var ptr uint64
			if (flags & 0x08) != 0 { // HEAP_ZERO_MEMORY
				ptr = r.Mem.Calloc(1, sz)
			} else {
				ptr = r.Mem.Malloc(sz)
			}
			r.winRet(c, tr, ptr)
			return nil
		})
		return tr
	case "HeapReAlloc", "RtlReAllocateHeap":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			ptr := r.winArg(c, 2)
			sz := r.winArg(c, 3)
			r.winRet(c, tr, r.Mem.Realloc(ptr, sz))
			return nil
		})
		return tr
	case "HeapFree", "RtlFreeHeap":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			r.Mem.Free(r.winArg(c, 2))
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "HeapSize", "RtlSizeHeap":
		return retConst(3, 4096)
	case "HeapValidate":
		return retConst(3, 1)
	case "GlobalAlloc", "LocalAlloc":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, r.Mem.Calloc(1, r.winArg(c, 1)))
			return nil
		})
		return tr
	case "GlobalLock", "LocalLock":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, r.winArg(c, 0))
			return nil
		})
		return tr
	case "GlobalUnlock", "LocalUnlock":
		return retConst(1, 1)
	case "GlobalFree", "LocalFree":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.Mem.Free(r.winArg(c, 0))
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "VirtualAlloc":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			sz := (r.winArg(c, 1) + 4095) &^ 4095
			r.winRet(c, tr, r.Mem.Calloc(1, sz))
			return nil
		})
		return tr
	case "VirtualFree":
		var tr *winTrampoline
		tr = mk(3, func(r *Runtime, c *x86.CPU) error {
			r.Mem.Free(r.winArg(c, 0))
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "VirtualProtect":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			r.Mem.SetWritable(r.winArg(c, 0), r.winArg(c, 1))
			if oldPtr := r.winArg(c, 3); oldPtr != 0 {
				r.Mem.Write32(oldPtr, 0x40)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	// ==================== Threads, Sync, TLS/FLS & Timing ====================
	case "GetCurrentProcess":
		return retConst(0, ^uint64(0))
	case "GetCurrentThread":
		return retConst(0, ^uint64(1))
	case "GetCurrentProcessId":
		return retConst(0, 2048)
	case "GetCurrentThreadId":
		return retConst(0, 2049)
	case "GetLastError", "WSAGetLastError":
		var tr *winTrampoline
		tr = mk(0, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, uint64(r.lastError))
			return nil
		})
		return tr
	case "SetLastError", "RtlSetLastWin32Error":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.setLastError(uint32(r.winArg(c, 0)))
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	case "TlsAlloc", "FlsAlloc":
		nArgs := 0
		if sym == "FlsAlloc" {
			nArgs = 1
		}
		var tr *winTrampoline
		tr = mk(nArgs, func(r *Runtime, c *x86.CPU) error {
			slot := r.nextTLSSlot
			r.nextTLSSlot++
			r.winRet(c, tr, uint64(slot))
			return nil
		})
		return tr
	case "TlsGetValue", "FlsGetValue":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			slot := uint32(r.winArg(c, 0))
			r.setLastError(0)
			r.winRet(c, tr, r.tlsSlots[slot])
			return nil
		})
		return tr
	case "TlsSetValue", "FlsSetValue":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			slot := uint32(r.winArg(c, 0))
			r.tlsSlots[slot] = r.winArg(c, 1)
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "TlsFree", "FlsFree":
		return retConst(1, 1)

	case "InitializeCriticalSection", "EnterCriticalSection", "LeaveCriticalSection", "DeleteCriticalSection",
		"AcquireSRWLockExclusive", "ReleaseSRWLockExclusive", "AcquireSRWLockShared", "ReleaseSRWLockShared", "InitializeSRWLock":
		return retConst(1, 0)
	case "TryEnterCriticalSection":
		return retConst(1, 1)
	case "InitializeCriticalSectionAndSpinCount", "InitializeCriticalSectionEx":
		nArgs := 2
		if sym == "InitializeCriticalSectionEx" {
			nArgs = 3
		}
		return retConst(nArgs, 1)
	case "InitializeSListHead":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			p := r.winArg(c, 0)
			if p != 0 {
				r.Mem.Write64(p, 0)
				if r.Mode64 {
					r.Mem.Write64(p+8, 0)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "EncodePointer", "DecodePointer":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.winRet(c, tr, r.winArg(c, 0)^0x5a5a5a5a)
			return nil
		})
		return tr

	case "CreateEventA", "CreateEventW", "CreateEventExA", "CreateEventExW":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			h := r.nextHandle
			r.nextHandle++
			r.winRet(c, tr, h)
			return nil
		})
		return tr
	case "SetEvent", "ResetEvent", "ReleaseMutex":
		return retConst(1, 1)
	case "WaitForSingleObject":
		return retConst(2, 0) // WAIT_OBJECT_0
	case "WaitForSingleObjectEx":
		return retConst(3, 0)
	case "WaitForMultipleObjects":
		return retConst(4, 0)
	case "WaitForMultipleObjectsEx":
		return retConst(5, 0)
	case "DuplicateHandle":
		var tr *winTrampoline
		tr = mk(7, func(r *Runtime, c *x86.CPU) error {
			hSrc := r.winArg(c, 1)
			lpTarget := r.winArg(c, 3)
			if hSrc == 0 || hSrc == ^uint64(0) || hSrc == ^uint64(1) {
				hSrc = r.nextHandle
				r.nextHandle++
			}
			if lpTarget != 0 {
				r.writePtr(lpTarget, hSrc)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "SetThreadPriority", "SetPriorityClass", "ResumeThread":
		return retConst(2, 1)
	case "GetThreadPriority":
		return retConst(1, 0)

	case "Sleep":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			time.Sleep(time.Millisecond)
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "GetTickCount", "GetTickCount64", "timeGetTime":
		var tr *winTrampoline
		tr = mk(0, func(r *Runtime, c *x86.CPU) error {
			ms := uint64(time.Since(r.StartTime).Milliseconds()) + r.FrameCount*16
			r.winRet(c, tr, ms)
			return nil
		})
		return tr
	case "QueryPerformanceFrequency":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 0); p != 0 {
				r.Mem.Write64(p, 10_000_000) // 10 MHz
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "QueryPerformanceCounter":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 0); p != 0 {
				ticks := uint64(time.Since(r.StartTime).Microseconds())*10 + r.FrameCount*166667
				r.Mem.Write64(p, ticks)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "GetSystemTimeAsFileTime":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 0); p != 0 {
				ft := (uint64(time.Now().Unix()) + 11644473600) * 10_000_000
				r.Mem.Write64(p, ft)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "GetSystemTime", "GetLocalTime":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			p := r.winArg(c, 0)
			if p != 0 {
				now := time.Now()
				r.Mem.Write16(p+0, uint16(now.Year()))
				r.Mem.Write16(p+2, uint16(now.Month()))
				r.Mem.Write16(p+4, uint16(now.Weekday()))
				r.Mem.Write16(p+6, uint16(now.Day()))
				r.Mem.Write16(p+8, uint16(now.Hour()))
				r.Mem.Write16(p+10, uint16(now.Minute()))
				r.Mem.Write16(p+12, uint16(now.Second()))
				r.Mem.Write16(p+14, uint16(now.Nanosecond()/1_000_000))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "GetSystemInfo", "GetNativeSystemInfo":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			p := r.winArg(c, 0)
			if p != 0 {
				if r.Mode64 {
					r.Mem.Write16(p+0, 9) // PROCESSOR_ARCHITECTURE_AMD64
					r.Mem.Write32(p+4, 4096)
					r.Mem.Write32(p+32, 2) // dwNumberOfProcessors
					r.Mem.Write32(p+40, 65536)
				} else {
					r.Mem.Write16(p+0, 0)
					r.Mem.Write32(p+4, 4096)
					r.Mem.Write32(p+20, 2)
					r.Mem.Write32(p+28, 65536)
				}
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "IsProcessorFeaturePresent":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			feat := r.winArg(c, 0)
			// Return 0 for PF_FASTFAIL_AVAILABLE (23) so CRT calls ExitProcess cleanly instead of INT 0x29
			if feat == 23 {
				r.winRet(c, tr, 0)
			} else {
				r.winRet(c, tr, 1)
			}
			return nil
		})
		return tr
	case "IsDebuggerPresent":
		return retConst(0, 0)
	case "SetUnhandledExceptionFilter":
		return retConst(1, 0)
	case "RtlAddFunctionTable", "RtlLookupFunctionEntry", "RtlVirtualUnwind", "RtlCaptureContext":
		if sym == "RtlCaptureContext" || sym == "RtlLookupFunctionEntry" {
			n := 1
			if sym == "RtlLookupFunctionEntry" {
				n = 3
			}
			return retConst(n, 0)
		}
		return retConst(3, 1)

	// ==================== Console & File I/O ====================
	case "GetStdHandle":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			which := uint32(r.winArg(c, 0))
			switch which {
			case stdInputHandle:
				r.winRet(c, tr, stdInputHandle)
			case stdErrorHandle:
				r.winRet(c, tr, stdErrorHandle)
			default:
				r.winRet(c, tr, stdOutputHandle)
			}
			return nil
		})
		return tr
	case "GetFileType":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			h := uint32(r.winArg(c, 0))
			if h == stdInputHandle || h == stdOutputHandle || h == stdErrorHandle {
				r.winRet(c, tr, 2) // FILE_TYPE_CHAR
			} else {
				r.winRet(c, tr, 1) // FILE_TYPE_DISK
			}
			return nil
		})
		return tr
	case "GetConsoleMode":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 1); p != 0 {
				r.Mem.Write32(p, 7)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "SetConsoleMode", "SetConsoleCtrlHandler", "SetConsoleOutputCP", "SetConsoleCP":
		n := 2
		if sym == "SetConsoleOutputCP" || sym == "SetConsoleCP" {
			n = 1
		}
		return retConst(n, 1)
	case "GetACP", "GetOEMCP":
		return retConst(0, 65001) // UTF-8
	case "GetCPInfo":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 1); p != 0 {
				r.Mem.Write32(p, 4) // MaxCharSize
				r.Mem.Write8(p+4, '?')
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr
	case "IsValidCodePage":
		return retConst(1, 1)

	case "MultiByteToWideChar":
		var tr *winTrampoline
		tr = mk(6, func(r *Runtime, c *x86.CPU) error {
			mbPtr := r.winArg(c, 2)
			cbMB := int(int32(r.winArg(c, 3)))
			wcPtr := r.winArg(c, 4)
			cchWC := int(int32(r.winArg(c, 5)))
			var s string
			var incNull bool
			if cbMB < 0 {
				s = r.Mem.ReadCString(mbPtr)
				incNull = true
			} else if cbMB > 0 {
				s = string(r.Mem.ReadBytes(mbPtr, uint64(cbMB)))
			}
			u16 := encodeUTF16Z(s)
			if !incNull && len(u16) >= 2 {
				u16 = u16[:len(u16)-2]
			}
			nChars := len(u16) / 2
			if cchWC == 0 || wcPtr == 0 {
				r.winRet(c, tr, uint64(nChars))
				return nil
			}
			if nChars > cchWC {
				u16 = u16[:cchWC*2]
				nChars = cchWC
			}
			r.Mem.WriteBytes(wcPtr, u16)
			r.winRet(c, tr, uint64(nChars))
			return nil
		})
		return tr

	case "WideCharToMultiByte":
		var tr *winTrampoline
		tr = mk(8, func(r *Runtime, c *x86.CPU) error {
			wcPtr := r.winArg(c, 2)
			cchWC := int(int32(r.winArg(c, 3)))
			mbPtr := r.winArg(c, 4)
			cbMB := int(int32(r.winArg(c, 5)))
			var s string
			incNull := false
			if cchWC < 0 {
				s = r.readWString(wcPtr)
				incNull = true
			} else if cchWC > 0 {
				u16 := make([]uint16, cchWC)
				for i := 0; i < cchWC; i++ {
					u16[i] = r.Mem.Read16(wcPtr + uint64(i)*2)
				}
				s = string(decodeUTF16(u16))
			}
			b := []byte(s)
			if incNull {
				b = append(b, 0)
			}
			if cbMB == 0 || mbPtr == 0 {
				r.winRet(c, tr, uint64(len(b)))
				return nil
			}
			if len(b) > cbMB {
				b = b[:cbMB]
			}
			r.Mem.WriteBytes(mbPtr, b)
			r.winRet(c, tr, uint64(len(b)))
			return nil
		})
		return tr

	case "CreateFileA", "CreateFileW":
		var tr *winTrampoline
		tr = mk(7, func(r *Runtime, c *x86.CPU) error {
			var raw string
			if strings.HasSuffix(sym, "W") {
				raw = r.readWString(r.winArg(c, 0))
			} else {
				raw = r.Mem.ReadCString(r.winArg(c, 0))
			}
			disp := uint32(r.winArg(c, 4)) // CREATE_NEW=1, CREATE_ALWAYS=2, OPEN_EXISTING=3, OPEN_ALWAYS=4, TRUNCATE_EXISTING=5
			vp := r.winToVFSPath(raw)
			r.mu.Lock()
			_, exists := r.Files[vp]
			if !exists && (disp == 3 || disp == 5) {
				r.mu.Unlock()
				r.setLastError(2) // ERROR_FILE_NOT_FOUND
				if r.Mode64 {
					r.winRet(c, tr, ^uint64(0))
				} else {
					r.winRet(c, tr, 0xffffffff)
				}
				return nil
			}
			if !exists || disp == 2 || disp == 5 {
				r.mkdirAll(path.Dir(vp))
				r.Files[vp] = []byte{}
			}
			h := r.nextHandle
			r.nextHandle++
			r.openFiles[h] = &winOpenFile{path: vp}
			r.mu.Unlock()
			r.setLastError(0)
			r.winRet(c, tr, h)
			return nil
		})
		return tr

	case "WriteFile":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			h := r.winArg(c, 0)
			buf := r.winArg(c, 1)
			nBytes := r.winArg(c, 2)
			writtenPtr := r.winArg(c, 3)
			data := r.Mem.ReadBytes(buf, min(nBytes, 16<<20))
			r.mu.Lock()
			switch uint32(h) {
			case stdOutputHandle:
				r.stdoutBuf.Write(data)
			case stdErrorHandle:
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
			if writtenPtr != 0 {
				r.Mem.Write32(writtenPtr, uint32(len(data)))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "WriteConsoleA", "WriteConsoleW":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			h := uint32(r.winArg(c, 0))
			buf := r.winArg(c, 1)
			nChars := int(r.winArg(c, 2))
			writtenPtr := r.winArg(c, 3)
			var txt string
			if strings.HasSuffix(sym, "W") {
				u16 := make([]uint16, nChars)
				for i := 0; i < nChars; i++ {
					u16[i] = r.Mem.Read16(buf + uint64(i)*2)
				}
				txt = string(decodeUTF16(u16))
			} else {
				txt = string(r.Mem.ReadBytes(buf, uint64(nChars)))
			}
			r.mu.Lock()
			if h == stdErrorHandle {
				r.stderrBuf.WriteString(txt)
			} else {
				r.stdoutBuf.WriteString(txt)
			}
			r.mu.Unlock()
			if writtenPtr != 0 {
				r.Mem.Write32(writtenPtr, uint32(nChars))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "ReadFile":
		var tr *winTrampoline
		tr = mk(5, func(r *Runtime, c *x86.CPU) error {
			h := r.winArg(c, 0)
			buf := r.winArg(c, 1)
			nBytes := int(r.winArg(c, 2))
			readPtr := r.winArg(c, 3)
			var chunk []byte
			r.mu.Lock()
			if wf := r.openFiles[h]; wf != nil {
				fdata := r.Files[wf.path]
				if wf.pos < int64(len(fdata)) {
					end := min(int(wf.pos)+nBytes, len(fdata))
					chunk = make([]byte, end-int(wf.pos))
					copy(chunk, fdata[int(wf.pos):end])
					wf.pos = int64(end)
				}
			}
			r.mu.Unlock()
			if len(chunk) > 0 {
				r.Mem.WriteBytes(buf, chunk)
			}
			if readPtr != 0 {
				r.Mem.Write32(readPtr, uint32(len(chunk)))
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "GetFileSize":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			h := r.winArg(c, 0)
			hiPtr := r.winArg(c, 1)
			var sz uint64
			r.mu.Lock()
			if wf := r.openFiles[h]; wf != nil {
				sz = uint64(len(r.Files[wf.path]))
			}
			r.mu.Unlock()
			if hiPtr != 0 {
				r.Mem.Write32(hiPtr, uint32(sz>>32))
			}
			r.winRet(c, tr, sz&0xffffffff)
			return nil
		})
		return tr

	case "GetFileSizeEx":
		var tr *winTrampoline
		tr = mk(2, func(r *Runtime, c *x86.CPU) error {
			h := r.winArg(c, 0)
			outPtr := r.winArg(c, 1)
			var sz uint64
			r.mu.Lock()
			if wf := r.openFiles[h]; wf != nil {
				sz = uint64(len(r.Files[wf.path]))
			}
			r.mu.Unlock()
			if outPtr != 0 {
				r.Mem.Write64(outPtr, sz)
			}
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "SetFilePointer":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			h := r.winArg(c, 0)
			lo := int64(int32(r.winArg(c, 1)))
			whence := int(r.winArg(c, 3))
			var next int64
			r.mu.Lock()
			if wf := r.openFiles[h]; wf != nil {
				sz := int64(len(r.Files[wf.path]))
				switch whence {
				case 0:
					next = lo
				case 1:
					next = wf.pos + lo
				case 2:
					next = sz + lo
				}
				if next < 0 {
					next = 0
				}
				wf.pos = next
			}
			r.mu.Unlock()
			r.winRet(c, tr, uint64(uint32(next)))
			return nil
		})
		return tr

	case "CloseHandle":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			r.mu.Lock()
			delete(r.openFiles, r.winArg(c, 0))
			r.mu.Unlock()
			r.winRet(c, tr, 1)
			return nil
		})
		return tr

	case "OutputDebugStringA", "OutputDebugStringW":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			var s string
			if strings.HasSuffix(sym, "W") {
				s = r.readWString(r.winArg(c, 0))
			} else {
				s = r.Mem.ReadCString(r.winArg(c, 0))
			}
			if r.LogFunc != nil && strings.TrimSpace(s) != "" {
				r.LogFunc("[win32-dbg] " + strings.TrimSpace(s))
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr

	// ==================== Windows Hypervisor Platform (WinHvPlatform.dll) ====================
	case "WHvGetCapability":
		var tr *winTrampoline
		tr = mk(4, func(r *Runtime, c *x86.CPU) error {
			buf := r.winArg(c, 1)
			written := r.winArg(c, 3)
			if buf != 0 {
				r.Mem.Write64(buf, 1) // HypervisorPresent = TRUE
			}
			if written != 0 {
				r.Mem.Write32(written, 8)
			}
			r.winRet(c, tr, 0) // S_OK
			return nil
		})
		return tr
	case "WHvCreatePartition":
		var tr *winTrampoline
		tr = mk(1, func(r *Runtime, c *x86.CPU) error {
			if p := r.winArg(c, 0); p != 0 {
				r.writePtr(p, 0x56485031)
			}
			r.winRet(c, tr, 0)
			return nil
		})
		return tr
	case "WHvSetupPartition", "WHvDeletePartition":
		return retConst(1, 0)
	case "WHvCreateVirtualProcessor", "WHvDeleteVirtualProcessor":
		n := 3
		if sym == "WHvDeleteVirtualProcessor" {
			n = 2
		}
		return retConst(n, 0)
	case "WHvMapGpaRange":
		return retConst(5, 0)

	}
	return r.buildCRTHandler(dll, sym, cdecl, mk, retConst)
}
