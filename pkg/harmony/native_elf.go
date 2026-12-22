package harmony

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/felix021/wasmany/pkg/cpu/elf64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type nativeImage struct {
	data    []byte
	init    []uint64
	exec    []elf64.Program
	imports []string
}

func (m *nativeImage) callable(pc uint64) bool {
	for _, p := range m.exec {
		if pc%4 == 0 && pc-mem.ImageBase-p.Vaddr < p.Filesz {
			return true
		}
	}
	return false
}

// Native modules run in guest memory only. Resolve imports against the N-API
// bridge before executing constructors, never through the host dynamic linker.
func linkNative(data []byte, limit uint64) (*nativeImage, error) {
	return parseNative(data, limit, nil)
}

// Inspection uses the same DT_NEEDED and relocation checks as loading but
// collects missing imports without mapping the image or starting guest code.
func parseNative(data []byte, limit uint64, report *NativeImports) (*nativeImage, error) {
	programs, err := elf64.Headers(data)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	if le.Uint16(data[16:]) != uint16(elf.ET_DYN) || len(programs) > 256 {
		return nil, fmt.Errorf("invalid shared object")
	}
	var span, total uint64
	var dyn []byte
	image := &nativeImage{}
	for _, p := range programs {
		if p.Type != elf.PT_LOAD && p.Type != elf.PT_DYNAMIC {
			continue
		}
		if p.Off > uint64(len(data)) || p.Filesz > uint64(len(data))-p.Off || p.Filesz > p.Memsz || p.Vaddr > limit || p.Memsz > limit-p.Vaddr {
			return nil, fmt.Errorf("segment exceeds file or module memory budget")
		}
		if p.Type == elf.PT_DYNAMIC {
			dyn = data[p.Off : p.Off+p.Filesz]
			continue
		}
		total += p.Filesz
		if total > limit {
			return nil, fmt.Errorf("excessive mapped data")
		}
		span = max(span, p.Vaddr+p.Memsz)
		if p.Flags&elf.PF_X != 0 {
			image.exec = append(image.exec, p)
		}
	}
	if len(dyn) == 0 || len(dyn) > 65536 || len(dyn)%16 != 0 || len(image.exec) == 0 {
		return nil, fmt.Errorf("invalid ELF dynamic or executable segment")
	}
	tags := map[elf.DynTag]uint64{}
	var needed []uint64
	for ; len(dyn) > 0; dyn = dyn[16:] {
		tag, v := elf.DynTag(le.Uint64(dyn)), le.Uint64(dyn[8:])
		if tag == elf.DT_NULL {
			break
		}
		if tag == elf.DT_NEEDED {
			needed = append(needed, v)
		}
		tags[tag] = v
	}
	// Virtual addresses in DT_* refer to file-backed parts of PT_LOAD.
	table := func(va, n uint64) []byte {
		for _, p := range programs {
			off := va - p.Vaddr
			if p.Type == elf.PT_LOAD && off <= p.Filesz && n <= p.Filesz-off {
				return data[p.Off+off : p.Off+off+n]
			}
		}
		return nil
	}
	names := table(tags[elf.DT_STRTAB], tags[elf.DT_STRSZ])
	nameAt := func(off uint64) string {
		if off >= uint64(len(names)) {
			return ""
		}
		b := names[off:min(off+1024, uint64(len(names)))]
		if i := bytes.IndexByte(b, 0); i >= 0 {
			return string(b[:i])
		}
		return ""
	}
	drawing, window, buffer, vsync, deviceInfo, xcomponent, rawfile := false, false, false, false, false, false, false
	hilog, hiTrace, uv, egl, gles := false, false, false, false, ""
	imageSource, pixelmap, legacyPixelmap, imageConsumer := false, false, false, false
	qos, imageNDK := false, false
	var unsupportedLibraries []string
	var unsupportedCount int
	for _, off := range needed {
		name := nameAt(off)
		if report != nil {
			report.Libraries = append(report.Libraries, name)
		}
		switch name {
		case "libace_napi.z.so", "libc.so", "libm.so":
		case nativeImageSourceLibrary:
			imageSource = true
		case nativeLegacyPixelMapLibrary:
			legacyPixelmap = true
		case nativePixelMapLibrary:
			pixelmap = true
		case nativeEGLLibrary:
			egl = true
		case "libGLESv2.so", "libGLESv3.so":
			gles = name
		case "libnative_drawing.so":
			drawing = true
		case "libace_ndk.z.so":
			xcomponent = true
		case nativeImageConsumerLibrary:
			imageConsumer = true
		case "libnative_window.so":
			window = true
		case "libnative_buffer.so":
			buffer = true
		case "libnative_vsync.so":
			vsync = true
		case rawFileLibrary:
			rawfile = true
		case nativeDeviceLibrary:
			deviceInfo = true
		case nativeUVLibrary:
			uv = true
		case nativeHiLogLibrary:
			hilog = true
		case nativeHiTraceLibrary:
			hiTrace = true
		case nativeQoSLibrary:
			qos = true
		case nativeImageNDKLibrary, nativeImageReceiverNDKLibrary:
			imageNDK = true
		default:
			if report != nil {
				report.MissingLibraries = append(report.MissingLibraries, name)
				continue
			}
			unsupportedCount++
			if len(unsupportedLibraries) < 5 {
				unsupportedLibraries = append(unsupportedLibraries, name)
			}
		}
	}
	if unsupportedCount == 1 {
		return nil, fmt.Errorf("unavailable shared library %q", unsupportedLibraries[0])
	}
	if unsupportedCount > 1 {
		return nil, fmt.Errorf("unavailable shared library %q (%d more unsupported, starting with %q)",
			unsupportedLibraries[0], unsupportedCount-1, unsupportedLibraries[1:])
	}
	const (
		dtRelrSize        = 35
		dtAndroidRelaSize = 0x60000012
	)
	if tags[elf.DT_RELSZ] != 0 || tags[dtRelrSize] != 0 || tags[dtAndroidRelaSize] != 0 {
		return nil, fmt.Errorf("unsupported packed or implicit relocations")
	}
	if tags[elf.DT_RELAENT] != 0 && tags[elf.DT_RELAENT] != 24 || tags[elf.DT_SYMENT] != 0 && tags[elf.DT_SYMENT] != 24 || tags[elf.DT_PLTRELSZ] != 0 && tags[elf.DT_PLTREL] != uint64(elf.DT_RELA) {
		return nil, fmt.Errorf("invalid ELF dynamic entry size")
	}
	if report == nil {
		image.data = make([]byte, span)
		for _, p := range programs {
			if p.Type == elf.PT_LOAD {
				copy(image.data[p.Vaddr:], data[p.Off:p.Off+p.Filesz])
			}
		}
	}
	resolved := make(map[uint64]uint64)
	for _, pair := range [][2]elf.DynTag{{elf.DT_RELA, elf.DT_RELASZ}, {elf.DT_JMPREL, elf.DT_PLTRELSZ}} {
		n := tags[pair[1]]
		if n == 0 {
			continue
		}
		rows := table(tags[pair[0]], n)
		if rows == nil || n%24 != 0 || n > 24*262144 {
			return nil, fmt.Errorf("invalid RELA table")
		}
		for ; len(rows) > 0; rows = rows[24:] {
			dst, info, add := le.Uint64(rows), le.Uint64(rows[8:]), le.Uint64(rows[16:])
			if dst > span || span-dst < 8 {
				return nil, fmt.Errorf("invalid relocation target")
			}
			switch typ := elf.R_AARCH64(uint32(info)); typ {
			case elf.R_AARCH64_NONE:
				continue
			case elf.R_AARCH64_RELATIVE:
				add += mem.ImageBase
			case elf.R_AARCH64_ABS64, elf.R_AARCH64_GLOB_DAT, elf.R_AARCH64_JUMP_SLOT:
				idx := info >> 32
				value, ok := resolved[idx]
				if !ok {
					sym := table(tags[elf.DT_SYMTAB]+24*idx, 24)
					if sym == nil || len(resolved) >= 16384 {
						return nil, fmt.Errorf("invalid symbol table")
					}
					if le.Uint16(sym[6:]) != 0 {
						value = mem.ImageBase + le.Uint64(sym[8:])
					} else {
						name := nameAt(uint64(le.Uint32(sym)))
						_, supportedDeviceInfo := nativeDeviceInfoValues[name]
						known := napiCalls[name] || nativeLibc[name] || nativePthreadCalls[name] || drawing && nativeDrawingCalls[name] ||
							window && nativeWindowCalls[name] || buffer && nativeBufferCalls[name] ||
							vsync && nativeVSyncCalls[name] || deviceInfo && supportedDeviceInfo ||
							xcomponent && nativeXComponentCalls[name] || rawfile && nativeRawFileCalls[name] ||
							hilog && nativeHiLogCalls[name] || hiTrace && nativeHiTraceCalls[name] || uv && nativeUVCalls[name] || name == "napi_get_uv_event_loop" ||
							egl && nativeEGLCalls[name] || gles != "" && nativeGLESCalls[name] ||
							imageSource && nativeImageSourceCalls[name] || pixelmap && nativePixelMapCalls[name] ||
							legacyPixelmap && nativeLegacyPixelMapCalls[name] || imageConsumer && nativeImageConsumerCalls[name] ||
							qos && nativeQoSCalls[name] || imageNDK && nativeImageNDKCalls[name]
						if report != nil {
							if elf.ST_BIND(sym[4]) == elf.STB_WEAK {
								report.Weak++
							} else {
								report.Required++
								if known || name == "__stack_chk_guard" {
									report.Matched++
								} else {
									report.Missing = append(report.Missing, name)
								}
							}
						} else if name == "__stack_chk_guard" {
							value = stackGuard
						} else if known {
							value = mem.ImportBase + 4*uint64(len(image.imports))
							image.imports = append(image.imports, name)
						} else if strings.HasPrefix(name, "OH_ImageSourceNative_") || strings.HasPrefix(name, "OH_ImageSourceInfo_") || strings.HasPrefix(name, "OH_DecodingOptions") {
							if !imageSource {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeImageSourceLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeImageSourceLibrary, name)
						} else if strings.HasPrefix(name, "OH_PixelMap_") || nativeLegacyPixelMapCalls[name] {
							if !legacyPixelmap {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeLegacyPixelMapLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeLegacyPixelMapLibrary, name)
						} else if strings.HasPrefix(name, "OH_Pixelmap") {
							if !pixelmap {
								return nil, fmt.Errorf("native import %q requires %s", name, nativePixelMapLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativePixelMapLibrary, name)
						} else if strings.HasPrefix(name, "egl") && (egl || nativeEGLCalls[name]) {
							if !egl {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeEGLLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeEGLLibrary, name)
						} else if nativeGLESCalls[name] || gles != "" && len(name) > 2 && strings.HasPrefix(name, "gl") && name[2] >= 'A' && name[2] <= 'Z' {
							if gles == "" {
								return nil, fmt.Errorf("native import %q requires libGLESv2.so or libGLESv3.so", name)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", gles, name)
						} else if strings.HasPrefix(name, "uv_") && (uv || nativeUVCalls[name]) {
							if !uv {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeUVLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeUVLibrary, name)
						} else if strings.HasPrefix(name, "OH_QoS_") {
							if !qos {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeQoSLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeQoSLibrary, name)
						} else if strings.HasPrefix(name, "OH_Image_") {
							if !imageNDK {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeImageNDKLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeImageNDKLibrary, name)
						} else if strings.HasPrefix(name, "OH_HiTrace_") {
							if !hiTrace {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeHiTraceLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeHiTraceLibrary, name)
						} else if strings.HasPrefix(name, "OH_LOG_") {
							if !hilog {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeHiLogLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeHiLogLibrary, name)
						} else if strings.HasPrefix(name, "OH_Drawing_") {
							if !drawing {
								return nil, fmt.Errorf("native import %q requires libnative_drawing.so", name)
							}
							return nil, fmt.Errorf("unavailable libnative_drawing.so symbol %q", name)
						} else if strings.HasPrefix(name, "OH_NativeImage_") || strings.HasPrefix(name, "OH_ConsumerSurface_") {
							if !imageConsumer {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeImageConsumerLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeImageConsumerLibrary, name)
						} else if strings.HasPrefix(name, "OH_NativeWindow_") {
							if !window {
								return nil, fmt.Errorf("native import %q requires libnative_window.so", name)
							}
							return nil, fmt.Errorf("unavailable libnative_window.so symbol %q", name)
						} else if strings.HasPrefix(name, "OH_NativeXComponent_") || strings.HasPrefix(name, "OH_ArkUI_") {
							if !xcomponent {
								return nil, fmt.Errorf("native import %q requires libace_ndk.z.so", name)
							}
							return nil, fmt.Errorf("unavailable libace_ndk.z.so symbol %q", name)
						} else if strings.HasPrefix(name, "OH_NativeBuffer_") {
							if !buffer {
								return nil, fmt.Errorf("native import %q requires libnative_buffer.so", name)
							}
							return nil, fmt.Errorf("unavailable libnative_buffer.so symbol %q", name)
						} else if strings.HasPrefix(name, "OH_NativeVSync_") {
							if !vsync {
								return nil, fmt.Errorf("native import %q requires libnative_vsync.so", name)
							}
							return nil, fmt.Errorf("unavailable libnative_vsync.so symbol %q", name)
						} else if strings.HasPrefix(name, "OH_ResourceManager_") && (rawfile || nativeRawFileCalls[name]) {
							if !rawfile {
								return nil, fmt.Errorf("native import %q requires %s", name, rawFileLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", rawFileLibrary, name)
						} else if isNativeDeviceInfoSymbol(name) {
							if !deviceInfo {
								return nil, fmt.Errorf("native import %q requires %s", name, nativeDeviceLibrary)
							}
							return nil, fmt.Errorf("unavailable %s symbol %q", nativeDeviceLibrary, name)
						} else if elf.ST_BIND(sym[4]) != elf.STB_WEAK {
							return nil, fmt.Errorf("unresolved native import %q", name)
						}
					}
					resolved[idx] = value
				}
				add += value
			default:
				return nil, fmt.Errorf("unsupported relocation %v", typ)
			}
			if report == nil {
				le.PutUint64(image.data[dst:], add)
			}
		}
	}
	if report != nil {
		return nil, nil
	}
	if init := tags[elf.DT_INIT]; init != 0 {
		image.init = append(image.init, mem.ImageBase+init)
	}
	off, n := tags[elf.DT_INIT_ARRAY], tags[elf.DT_INIT_ARRAYSZ]
	if off > span || n > span-off || n%8 != 0 || n > 8192 {
		return nil, fmt.Errorf("invalid init array")
	}
	for ; n > 0; n -= 8 {
		pc := le.Uint64(image.data[off:])
		if pc != 0 && pc != ^uint64(0) {
			image.init = append(image.init, pc)
		}
		off += 8
	}
	return image, nil
}
