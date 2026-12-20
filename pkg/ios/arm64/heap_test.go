package arm64

import (
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestARM64SegmentedHeap(t *testing.T) {
	for _, mode := range []string{"go", "native"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "native" && !arm64cpp.Available() {
				t.Skip("native C++ engine unavailable")
			}
			m, pc := setupCode([]uint32{
				0xf9400001, // ldr x1, [x0]
				0xf9000002, // str x2, [x0]
				0x79400003, // ldrh w3, [x0]
				0x79000004, // strh w4, [x0]
				0xb9400005, // ldr w5, [x0]
				0xf94000c7, // ldr x7, [x6]
				0xd65f03c0, // ret
			})
			var lastExtra uint64
			for i := 0; i < arm64cpp.MaxExtraRegions-2; i++ {
				lastExtra = mem.LargeBase + uint64(i)*16
				m.Map(lastExtra, make([]byte, 8), "extra")
			}
			m.Write64(lastExtra, 0xdd)
			cpu := New(m, nil)
			cpu.DisableCpp = mode == "go"
			run := func(addr uint64) {
				t.Helper()
				cpu.PC = pc
				cpu.X[0], cpu.X[2], cpu.X[4], cpu.X[6] = addr, 0xcafebabe11223344, 0xddee, lastExtra
				cpu.X[30] = mem.SentinelRet
				if err := cpu.RunUntil(mem.SentinelRet); err != nil {
					t.Fatal(err)
				}
				if cpu.X[7] != 0xdd {
					t.Fatalf("ordinary mapping displaced by heap table, got %#x", cpu.X[7])
				}
			}
			edge := mem.HeapBase + mem.HeapSegmentSize
			m.Write8(edge-1, 0x55)
			run(edge - 1)
			if cpu.X[1] != 0 || cpu.X[3] != 0 || cpu.X[5] != 0 || m.Read8(edge-1) != 0x55 {
				t.Fatal("an access into missing backing had a partial effect")
			}
			if !m.EnsureMapped(edge, mem.HeapSegmentSize+8) {
				t.Fatal("failed to map following segments")
			}
			for _, address := range []uint64{edge - 1, edge + 32, edge + mem.HeapSegmentSize - 1} {
				m.Write64(address, 0x0102030405060708)
				run(address)
				if cpu.X[1] != 0x0102030405060708 || cpu.X[3] != 0x3344 || cpu.X[5] != 0x1122ddee ||
					m.Read64(address) != 0xcafebabe1122ddee {
					t.Fatalf("load/store at %#x produced x1=%#x x3=%#x x5=%#x memory=%#x",
						address, cpu.X[1], cpu.X[3], cpu.X[5], m.Read64(address))
				}
			}
		})
	}
}
