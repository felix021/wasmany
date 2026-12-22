package harmony

import (
	"fmt"
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	libcErrnoOffset     = 0x108
	libcErrno           = mem.TLSBase + libcErrnoOffset
	libcEBADF           = 9
	libcENOMEM          = 12
	libcEINVAL          = 22
	libcAllocationEntry = 32
)

func nativeErrnoAddr(cpu *arm64.CPU) uint64 {
	if cpu.ThreadID == arm64.MainThreadID || cpu.TLSAddr == 0 {
		return libcErrno
	}
	return cpu.TLSAddr + libcErrnoOffset
}

type nativeLibcAllocation struct {
	size, capacity, charge uint64
}

type nativeLibcHeap struct {
	allocations map[uint64]nativeLibcAllocation
	bytes       uint64
}

func (m *nativeModule) libcAlloc(memory *mem.Memory, size, align, work uint64) uint64 {
	if size > maxNativeBytes || align > 1<<20 || m.rt.nativeBytes >= maxNativeBytes {
		return 0
	}
	capacity := (max(size, 1) + 15) &^ 15
	available := maxNativeBytes - m.rt.nativeBytes
	// Whole buffers are zeroed by the Go allocator on growth. Count
	// allocation churn, even when the guest immediately frees a block.
	work += capacity / 8
	if capacity+libcAllocationEntry > available || !m.libcCanWork(work) {
		return 0
	}
	ptr := memory.MallocAlign(max(size, 1), align)
	if ptr == 0 {
		return 0
	}
	charge := capacity + libcAllocationEntry
	if ptr >= mem.LargeBase {
		// Count the whole guest mapping, including its alignment padding.
		_, mapped, _, ok := memory.ContainInfo(ptr)
		charge = mapped + libcAllocationEntry
		if !ok || charge > available {
			memory.Free(ptr)
			return 0
		}
	}
	heap := &m.libcHeap
	if heap.allocations == nil {
		heap.allocations = make(map[uint64]nativeLibcAllocation)
	}
	heap.allocations[ptr] = nativeLibcAllocation{size: size, capacity: capacity, charge: charge}
	heap.bytes += charge
	m.rt.nativeBytes += charge
	m.work += work
	return ptr
}

func (m *nativeModule) libcFree(memory *mem.Memory, ptr uint64) bool {
	if ptr == 0 {
		return true
	}
	heap := &m.libcHeap
	block, ok := heap.allocations[ptr]
	if !ok {
		return false
	}
	delete(heap.allocations, ptr)
	heap.bytes -= block.charge
	m.rt.nativeBytes -= block.charge
	memory.Free(ptr)
	return true
}

func (m *nativeModule) libcMalloc(cpu *arm64.CPU, size, align, work uint64) {
	ptr := m.libcAlloc(cpu.Mem, size, align, work)
	if ptr == 0 {
		cpu.Mem.Write32(nativeErrnoAddr(cpu), libcENOMEM)
	}
	cpu.X[0] = ptr
}

func (m *nativeModule) libcAllocate(name string, cpu *arm64.CPU) error {
	x := &cpu.X
	memory := cpu.Mem
	switch name {
	case "__errno_location":
		x[0] = nativeErrnoAddr(cpu)
	case "malloc":
		m.libcMalloc(cpu, x[0], 16, 0)
	case "calloc":
		count, size := x[0], x[1]
		if size != 0 && count > math.MaxUint64/size {
			x[0] = 0
			memory.Write32(nativeErrnoAddr(cpu), libcENOMEM)
			break
		}
		total := count * size
		var clearWork uint64
		if total < 1<<20 {
			clearWork = total
		}
		m.libcMalloc(cpu, total, 16, clearWork)
		if x[0] != 0 && x[0] < mem.LargeBase {
			buf, _ := memory.Slice(x[0], total)
			clear(buf)
		}
	case "free":
		if !m.libcFree(memory, x[0]) {
			return fmt.Errorf("invalid allocation in free")
		}
	case "malloc_usable_size":
		x[0] = m.libcHeap.allocations[x[0]].capacity
	case "realloc":
		ptr, size := x[0], x[1]
		if ptr == 0 {
			m.libcMalloc(cpu, size, 16, 0)
			break
		}
		block, ok := m.libcHeap.allocations[ptr]
		if !ok {
			return fmt.Errorf("invalid allocation in realloc")
		}
		if size == 0 {
			m.libcFree(memory, ptr)
			x[0] = 0
			break
		}
		if size <= block.capacity {
			block.size = size
			m.libcHeap.allocations[ptr] = block
			break
		}
		m.libcMalloc(cpu, size, 16, block.size)
		if x[0] != 0 {
			src, _ := memory.Slice(ptr, block.size)
			if !memory.WriteBytes(x[0], src) {
				m.libcFree(memory, x[0])
				return fmt.Errorf("invalid destination in realloc")
			}
			m.libcFree(memory, ptr)
		}
	case "aligned_alloc":
		align, size := x[0], x[1]
		if align == 0 || align&(align-1) != 0 || size%align != 0 {
			x[0] = 0
			memory.Write32(nativeErrnoAddr(cpu), libcEINVAL)
			break
		}
		m.libcMalloc(cpu, size, align, 0)
	case "posix_memalign":
		out, align, size := x[0], x[1], x[2]
		if align < 8 || align&(align-1) != 0 {
			x[0] = libcEINVAL
			break
		}
		if _, err := m.libcWritable(memory, out, 8); err != nil {
			return fmt.Errorf("invalid result pointer in posix_memalign")
		}
		ptr := m.libcAlloc(memory, size, align, 0)
		if ptr == 0 {
			x[0] = libcENOMEM
			break
		}
		memory.Write64(out, ptr)
		x[0] = 0
	}
	return nil
}
