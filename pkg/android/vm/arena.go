package vm

const (
	regArenaSize = 16384
	fastRegCap   = 2048
)

type frameArena struct {
	depth   int
	methods []*Method
	regI    [fastRegCap + 256]int64
	regR    [fastRegCap + 256]*Object
	maxRef  int
	regs    []Val
	top     int
	maxTop  int
}

func newFrameArena() *frameArena {
	return &frameArena{
		regs: make([]Val, regArenaSize),
	}
}

func (fa *frameArena) pushRegs(n, zeroPrefix int) ([]Val, int, bool) {
	saved := fa.top
	end := saved + n
	if end > len(fa.regs) {
		return make([]Val, n), saved, true
	}
	fa.top = end
	if end > fa.maxTop {
		fa.maxTop = end
	}
	sl := fa.regs[saved:end]
	if zeroPrefix > 0 {
		clear(sl[:zeroPrefix])
	}
	return sl, saved, false
}

func (fa *frameArena) popRegs(_ []Val, saved int, heapFallback bool) {
	if !heapFallback {
		fa.top = saved
	}
}

func (v *VM) acquireArena() *frameArena {
	if ptr := v.fastArena.Swap(nil); ptr != nil {
		return ptr
	}
	if anyArena := v.arenaPool.Get(); anyArena != nil {
		return anyArena.(*frameArena)
	}
	return newFrameArena()
}

func (v *VM) releaseArena(fa *frameArena) {
	if fa == nil {
		return
	}
	if fa.maxRef > 0 {
		clear(fa.regR[:fa.maxRef])
		fa.maxRef = 0
	}
	if fa.maxTop > 0 {
		clear(fa.regs[:fa.maxTop])
		fa.maxTop = 0
	}
	fa.top = 0
	if v.fastArena.CompareAndSwap(nil, fa) {
		return
	}
	v.arenaPool.Put(fa)
}
