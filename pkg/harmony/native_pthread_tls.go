package harmony

import (
	"fmt"
	"slices"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const pthreadAttrSize = 56
const pthreadAttrTag = 0x41545452

func readPthreadAttr(memory *mem.Memory, addr uint64) (size uint64, detached, ok bool) {
	if addr%8 != 0 {
		return 0, false, false
	}
	if _, ok := memory.Slice(addr, pthreadAttrSize); !ok || memory.Read32(addr) != pthreadAttrTag {
		return 0, false, false
	}
	size = memory.Read64(addr + 8)
	state := memory.Read32(addr + 16)
	return size, state != 0, size >= pthreadMinStack && size <= pthreadMaxStack && state <= 1
}

func writePthreadAttr(memory *mem.Memory, addr, stack, size uint64, detached bool) {
	var data [pthreadAttrSize]byte
	memory.WriteBytes(addr, data[:])
	memory.Write32(addr, pthreadAttrTag)
	memory.Write64(addr+8, size)
	if detached {
		memory.Write32(addr+16, 1)
	}
	memory.Write64(addr+24, stack)
}

func (m *nativeModule) readRunningPthreadAttr(c *arm64.CPU) uint64 {
	id, out := c.X[0], c.X[1]
	if out%8 != 0 || !napiWritable(c.Mem, out, pthreadAttrSize) {
		return pthreadEINVAL
	}
	if id == pthreadMain {
		writePthreadAttr(c.Mem, out, mem.StackBase, uint64(len(c.Mem.StackData())), false)
		return 0
	}
	t := m.findPthread(id)
	if t == nil || t.cpu == nil {
		return pthreadESRCH
	}
	writePthreadAttr(c.Mem, out, t.stack, t.charge-pthreadTLSSize-pthreadThreadOverhead, t.detached)
	return 0
}

func (m *nativeModule) pthreadAttr(name string, c *arm64.CPU) uint64 {
	addr, arg := c.X[0], c.X[1]
	if addr%8 != 0 || !napiWritable(c.Mem, addr, pthreadAttrSize) {
		return pthreadEINVAL
	}
	if name == "pthread_attr_init" {
		writePthreadAttr(c.Mem, addr, 0, pthreadDefaultSize, false)
		return 0
	}
	size, detached, ok := readPthreadAttr(c.Mem, addr)
	if !ok {
		return pthreadEINVAL
	}
	switch name {
	case "pthread_attr_destroy":
		c.Mem.Write32(addr, 0)
	case "pthread_attr_setstacksize":
		if arg < pthreadMinStack || arg > pthreadMaxStack || c.Mem.Read64(addr+24) != 0 {
			return pthreadEINVAL
		}
		c.Mem.Write64(addr+8, arg)
	case "pthread_attr_getstack":
		if !napiWritable(c.Mem, arg, 8) || !napiWritable(c.Mem, c.X[2], 8) {
			return pthreadEINVAL
		}
		c.Mem.Write64(arg, c.Mem.Read64(addr+24))
		c.Mem.Write64(c.X[2], size)
	case "pthread_attr_getstacksize":
		if !napiWritable(c.Mem, arg, 8) {
			return pthreadEINVAL
		}
		c.Mem.Write64(arg, size)
	case "pthread_attr_setdetachstate":
		state := uint32(arg)
		if state > 1 {
			return pthreadEINVAL
		}
		c.Mem.Write32(addr+16, state)
	case "pthread_attr_getdetachstate":
		if !napiWritable(c.Mem, arg, 4) {
			return pthreadEINVAL
		}
		state := uint32(0)
		if detached {
			state = 1
		}
		c.Mem.Write32(arg, state)
	}
	return 0
}

func (m *nativeModule) pthreadTLS(name string, c *arm64.CPU) uint64 {
	x, state := &c.X, &m.pthreads
	key := uint32(x[0])
	switch name {
	case "pthread_key_create":
		if !napiWritable(c.Mem, x[0], 4) || x[1] != 0 && !m.image.callable(x[1]) {
			return pthreadEINVAL
		}
		if len(state.keys) == pthreadMaxKeys || state.nextKey == ^uint32(0) {
			return pthreadEAGAIN
		}
		state.nextKey++
		if state.keys == nil {
			state.keys = make(map[uint32]uint64)
		}
		state.keys[state.nextKey] = x[1]
		c.Mem.Write32(x[0], state.nextKey)
	case "pthread_key_delete":
		if _, exists := state.keys[key]; !exists {
			return pthreadEINVAL
		}
		delete(state.keys, key)
		delete(state.mainTSD, key)
		for _, t := range state.threads {
			if t != nil {
				delete(t.tsd, key)
			}
		}
	case "pthread_getspecific":
		if state.active != nil {
			return state.active.tsd[key]
		}
		return state.mainTSD[key]
	case "pthread_setspecific":
		if _, exists := state.keys[key]; !exists {
			return pthreadEINVAL
		}
		slots := &state.mainTSD
		if state.active != nil {
			slots = &state.active.tsd
		}
		if x[1] == 0 {
			delete(*slots, key)
		} else {
			if *slots == nil {
				*slots = make(map[uint32]uint64)
			}
			(*slots)[key] = x[1]
		}
	}
	return 0
}

func (m *nativeModule) runPthreadDestructors(t *nativePthread) error {
	if len(t.tsd) == 0 {
		return nil
	}
	t.inCleanup = true
	c := t.cpu
	c.MaxSteps = min(c.Steps+pthreadCleanupMax, pthreadMaxSteps)
	var keys [pthreadMaxKeys]uint32
	for range 4 { // PTHREAD_DESTRUCTOR_ITERATIONS.
		n := 0
		for key := range t.tsd {
			if m.pthreads.keys[key] != 0 {
				keys[n] = key
				n++
			}
		}
		if n == 0 {
			return nil
		}
		slices.Sort(keys[:n])
		for _, key := range keys[:n] {
			callback, value := m.pthreads.keys[key], t.tsd[key]
			if callback == 0 || value == 0 {
				continue
			}
			delete(t.tsd, key)
			if _, err := c.Call(callback, value); err != nil {
				return fmt.Errorf("pthread TLS destructor: %w", err)
			}
		}
	}
	return nil
}
