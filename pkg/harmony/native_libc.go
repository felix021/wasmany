package harmony

import (
	"bytes"
	"fmt"
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

var nativeLibc = map[string]bool{
	"__stack_chk_fail": true, "__errno_location": true,
	"malloc": true, "calloc": true, "realloc": true, "free": true,
	"malloc_usable_size": true, "aligned_alloc": true, "posix_memalign": true,
	"memcpy": true, "memmove": true, "memset": true, "memcmp": true, "memchr": true, "memrchr": true,
	"bcmp": true, "bzero": true, "__memcpy_chk": true, "__memmove_chk": true, "__memset_chk": true,
	"__memchr_chk": true, "__memrchr_chk": true,
	"strlen": true, "strnlen": true, "strchr": true, "strrchr": true, "strcmp": true, "strncmp": true,
	"strcpy": true, "strncpy": true, "strcat": true, "strncat": true, "strdup": true, "strndup": true,
	"strstr": true, "strpbrk": true, "strspn": true, "strcspn": true,
	"__strlen_chk": true, "__strchr_chk": true, "__strrchr_chk": true, "__strcpy_chk": true,
	"__strncpy_chk": true, "__strcat_chk": true, "__strncat_chk": true,
}

func (m *nativeModule) libc(name string, cpu *arm64.CPU) error {
	var err error
	switch name {
	case "__stack_chk_fail":
		return fmt.Errorf("guest stack check failed")
	case "malloc", "calloc", "realloc", "free", "malloc_usable_size", "aligned_alloc", "posix_memalign", "__errno_location":
		err = m.libcAllocate(name, cpu)
	case "memcpy", "memmove", "memset", "memcmp", "memchr", "memrchr", "bcmp", "bzero",
		"__memcpy_chk", "__memmove_chk", "__memset_chk", "__memchr_chk", "__memrchr_chk":
		err = m.libcMemory(name, cpu)
	case "strlen", "strnlen", "strchr", "strrchr", "strcmp", "strncmp", "strcpy", "strncpy", "strcat",
		"strncat", "strdup", "strndup", "strstr", "strpbrk", "strspn", "strcspn", "__strlen_chk",
		"__strchr_chk", "__strrchr_chk", "__strcpy_chk", "__strncpy_chk", "__strcat_chk", "__strncat_chk":
		err = m.libcString(name, cpu)
	default:
		if fn := nativeMath[name]; fn != nil {
			fn(cpu)
			return nil
		}
		return fmt.Errorf("unsupported libc import %s", name)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (m *nativeModule) libcCanWork(size uint64) bool {
	return m.work <= maxNativeWork && size <= maxNativeWork-m.work
}

func (m *nativeModule) libcWork(size uint64) bool {
	if !m.libcCanWork(size) {
		return false
	}
	m.work += size
	return true
}

func (m *nativeModule) libcSlice(memory *mem.Memory, addr, size uint64) ([]byte, bool) {
	if block, ok := m.libcHeap.allocations[addr]; ok && size > block.capacity {
		return nil, false
	}
	return memory.Slice(addr, size)
}

func (m *nativeModule) libcWritable(memory *mem.Memory, addr, size uint64) ([]byte, error) {
	content, ok := m.libcSlice(memory, addr, size)
	// Slice checks bounds. The zero-length write also checks the mapping's
	// permission without altering even one byte of the guest destination.
	if !ok || !memory.WriteBytes(addr, nil) {
		return nil, fmt.Errorf("invalid writable guest range")
	}
	return content, nil
}

func (m *nativeModule) libcMemory(name string, cpu *arm64.CPU) error {
	x := &cpu.X
	ptr, src, count := x[0], x[1], x[2]
	switch name {
	case "bzero":
		name, src, count = "memset", 0, src
	case "__memcpy_chk", "__memmove_chk", "__memset_chk", "__memchr_chk", "__memrchr_chk":
		if count > x[3] {
			return fmt.Errorf("size exceeds object bounds")
		}
		name = name[2 : len(name)-4]
	}
	if count == 0 {
		switch name {
		case "memcmp", "bcmp", "memchr", "memrchr":
			x[0] = 0
		}
		return nil
	}
	if !m.libcWork(count) {
		return fmt.Errorf("native memory operation exceeds call budget")
	}
	memory := cpu.Mem
	first, valid := m.libcSlice(memory, ptr, count)
	if !valid {
		return fmt.Errorf("invalid first guest range")
	}
	switch name {
	case "memset":
		if !memory.WriteBytes(ptr, nil) {
			return fmt.Errorf("invalid writable guest range")
		}
		if b := byte(src); b == 0 {
			clear(first)
		} else {
			first[0] = b
			for copied := 1; copied < len(first); {
				copied += copy(first[copied:], first[:copied])
			}
		}
	case "memchr", "memrchr":
		i := bytes.IndexByte(first, byte(src))
		if name == "memrchr" {
			i = bytes.LastIndexByte(first, byte(src))
		}
		x[0] = 0
		if i >= 0 {
			x[0] = ptr + uint64(i)
		}
	default:
		second, valid := m.libcSlice(memory, src, count)
		if !valid {
			return fmt.Errorf("invalid second guest range")
		}
		if name == "memcmp" || name == "bcmp" {
			x[0] = uint64(bytes.Compare(first, second))
		} else if !memory.WriteBytes(ptr, second) {
			return fmt.Errorf("invalid writable guest range")
		}
	}
	return nil
}

// libcText borrows bytes without converting to a Go string. Bounded scans
// may end at count; unbounded and checked string operations require a NUL.
func (m *nativeModule) libcText(memory *mem.Memory, addr, count uint64, requireNUL bool) ([]byte, error) {
	if count == 0 && !requireNUL {
		return nil, nil
	}
	if m.work >= maxNativeWork {
		return nil, fmt.Errorf("native string operation exceeds call budget")
	}
	limit := min(count, maxNativeWork-m.work)
	if block, ok := m.libcHeap.allocations[addr]; ok {
		limit = min(limit, block.capacity)
	}
	data, terminated := memory.CStringBytes(addr, limit)
	m.work += uint64(len(data))
	if terminated {
		m.work++
		return data, nil
	}
	if !requireNUL && uint64(len(data)) == count {
		return data, nil
	}
	return nil, fmt.Errorf("unterminated string within object bounds or call budget")
}

func (m *nativeModule) libcString(name string, cpu *arm64.CPU) error {
	x := &cpu.X
	ptr, arg, count := x[0], x[1], x[2]
	memory := cpu.Mem
	limit := uint64(math.MaxUint64)
	switch name {
	case "__strlen_chk":
		name, limit = "strlen", arg
	case "__strchr_chk", "__strrchr_chk":
		name, limit = name[2:len(name)-4], count
	case "__strcpy_chk", "__strcat_chk":
		name, limit = name[2:len(name)-4], count
	case "__strncpy_chk", "__strncat_chk":
		name, limit = name[2:len(name)-4], x[3]
	}

	switch name {
	case "strcpy", "strncpy", "strcat", "strncat":
		return m.libcStringWrite(name, memory, ptr, arg, count, limit)
	case "strdup", "strndup":
		bounded := name == "strndup"
		if bounded {
			limit = arg
		}
		data, err := m.libcText(memory, ptr, limit, !bounded)
		if err != nil {
			return err
		}
		size := uint64(len(data)) + 1
		m.libcMalloc(cpu, size, 16, size)
		if x[0] != 0 {
			dst, _ := memory.Slice(x[0], size)
			copy(dst, data)
			dst[len(data)] = 0
		}
		return nil
	case "strncmp", "strnlen":
		limit = count
		if name == "strnlen" {
			limit = arg
		}
	}

	bounded := name == "strncmp" || name == "strnlen"
	first, err := m.libcText(memory, ptr, limit, !bounded)
	if err != nil {
		return err
	}
	switch name {
	case "strlen", "strnlen":
		x[0] = uint64(len(first))
	case "strchr", "strrchr":
		if byte(arg) == 0 {
			x[0] = ptr + uint64(len(first))
			return nil
		}
		i := bytes.IndexByte(first, byte(arg))
		if name == "strrchr" {
			i = bytes.LastIndexByte(first, byte(arg))
		}
		x[0] = 0
		if i >= 0 {
			x[0] = ptr + uint64(i)
		}
	default:
		second, err := m.libcText(memory, arg, limit, !bounded)
		if err != nil {
			return err
		}
		switch name {
		case "strcmp", "strncmp":
			x[0] = uint64(bytes.Compare(first, second))
		case "strstr":
			x[0] = 0
			if i := bytes.Index(first, second); i >= 0 {
				x[0] = ptr + uint64(i)
			}
		case "strpbrk", "strspn", "strcspn":
			var set [256]bool
			for _, b := range second {
				set[b] = true
			}
			i := 0
			for i < len(first) && set[first[i]] == (name == "strspn") {
				i++
			}
			x[0] = uint64(i)
			if name == "strpbrk" {
				x[0] = 0
				if i < len(first) {
					x[0] = ptr + uint64(i)
				}
			}
		}
	}
	return nil
}

func (m *nativeModule) libcStringWrite(name string, memory *mem.Memory, dst, src, count, limit uint64) error {
	bounded := name == "strncpy" || name == "strncat"
	prefix := uint64(0)
	if name == "strcat" || name == "strncat" {
		old, err := m.libcText(memory, dst, limit, true)
		if err != nil {
			return err
		}
		prefix = uint64(len(old))
	}
	if name == "strncpy" && count == 0 {
		return nil
	}
	if name == "strncpy" && count > limit {
		return fmt.Errorf("size exceeds object bounds")
	}
	srcLimit := limit - prefix
	if bounded {
		srcLimit = min(count, srcLimit)
	}
	data, err := m.libcText(memory, src, srcLimit, !bounded)
	if err != nil {
		return err
	}
	size := uint64(len(data)) + 1
	if name == "strncpy" {
		size = count
	}
	if size > limit-prefix {
		return fmt.Errorf("size exceeds object bounds")
	}
	if !m.libcWork(size) {
		return fmt.Errorf("native string operation exceeds call budget")
	}
	out, err := m.libcWritable(memory, dst, prefix+size)
	if err != nil {
		return err
	}
	written := copy(out[prefix:], data)
	clear(out[prefix+uint64(written):])
	return nil
}
