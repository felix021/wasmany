package arm64

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	infoWrite = 1 << 8
	infoMap   = 1 << 16
	early     = 1 << 32 // the access already fails one iteration before the others
)

// Every kind of access walks off the end of a mapping in a loop that is hot by then.
// Both tiers must agree on the state, and on which instruction faulted where.
func TestEngineFaultModes(t *testing.T) {
	const (
		end   = testExtraBase + 0x10000
		good  = 60 // iterations before the first fault
		total = 100
	)
	accesses := []struct {
		name string
		word uint32
		addr uint64 // first missing byte
		info uint64
	}{
		{"ldr", 0xf9400022, end, 8 | infoMap},                        // ldr x2, [x1]
		{"ldr post", 0xf8408622, end, 8 | infoMap},                   // ldr x2, [x17], #8
		{"ldr over the end", 0xb9403c22, end + 60, 4 | infoMap},      // ldr w2, [x1, #60]
		{"straddle", 0xf843c022, end, 8 | infoMap | early},           // ldur x2, [x1, #60]
		{"stp", 0xa9038c22, end, 8 | infoMap | infoWrite | early},    // stp x2, x3, [x1, #56]
		{"ldp over its base", 0xa9401231, end, 8 | infoMap},          // ldp x17, x4, [x17]
		{"str q pre", 0x3c830e21, end + 48, 8 | infoMap | infoWrite}, // str q1, [x17, #48]!
		{"ldrsw", 0xb9800022, end, 4 | infoMap},                      // ldrsw x2, [x1]
		{"ldxr", 0xc85f7c22, end, 8 | infoMap},                       // ldxr x2, [x1]
		{"ldaddal", 0xb8ed002e, end, 4 | infoMap},                    // ldaddal w13, w14, [x1]
		{"casal", 0xc8e2fc23, end, 8 | infoMap},                      // casal x2, x3, [x1]
		{"st1", 0x4c9fa222, end, 8 | infoMap | infoWrite},            // st1 {v2.16b, v3.16b}, [x17], #32
		{"ld1 lane", 0x0d409022, end, 4 | infoMap},                   // ld1 {v2.s}[1], [x1]
		{"ld3", 0x0c404022, end, 1 | infoMap},                        // ld3 {v2.8b, v3.8b, v4.8b}, [x1]
		{"ldr h", 0x7d400022, end, 2 | infoMap},                      // ldr h2, [x1]
		{"ldrb", 0x386c6822, end, 1 | infoMap},                       // ldrb w2, [x1, x12]
		{"stlr", 0x889ffc22, end, 4 | infoMap | infoWrite},           // stlr w2, [x1]
		{"ldp q", 0xad410821, end + 32, 8 | infoMap},                 // ldp q1, q2, [x1, #32]
		{"dc zva", 0xd50b7421, end, 8 | infoMap | infoWrite},         // dc zva, x1
	}
	var image []byte
	var runs []engineRun
	for _, mode := range []arm64cpp.FaultMode{arm64cpp.FaultOff, arm64cpp.FaultAudit, arm64cpp.FaultStrict} {
		for _, a := range accesses {
			st := startState(uint64(len(image)))
			for i := range 15 {
				st.X[i] = uint64(i) * 0x1111
			}
			for i := range 6 {
				st.V[i] = [2]uint64{uint64(i+1) * 0x101010101010101, uint64(i+1) * 0x202020202020202}
			}
			st.X[1], st.X[12] = end-64*good, 0
			image = append(image, words(
				0xd2800000|total<<5|28, // mov x28, #total
				0xaa0103f1,             // mov x17, x1
				a.word,
				0x8b020129,                          // add x9, x9, x2
				0x91010021,                          // add x1, x1, #64
				0xd100079c,                          // sub x28, x28, #1
				0xb5000000|uint32(-5&0x7ffff)<<5|28, // cbnz x28, loop
				0xd65f03c0,
			)...)
			runs = append(runs, engineRun{State: st, Space: 1, Repeat: 1, FaultMode: mode})
		}
	}
	want, got := runEngine(t, "tier1", image, runs), runEngine(t, "dbt", image, runs)
	same := func(a, b arm64cpp.CPUState) bool {
		return a.X == b.X && a.V == b.V && a.PC == b.PC && a.SP == b.SP && a.NZCV == b.NZCV && a.Steps == b.Steps
	}
	for i, run := range runs {
		a, mode := accesses[i%len(accesses)], run.FaultMode
		pc := run.State.PC + 8
		ok, info := good-a.info/early, a.info%early // iterations without a fault
		if !same(want.States[i], got.States[i]) || want.Reasons[i] != got.Reasons[i] {
			t.Errorf("%s %s: tiers disagree\ntier-1 %d %+v\ntier-2 %d %+v", mode, a.name, want.Reasons[i], want.States[i], got.Reasons[i], got.States[i])
		}
		for tier, res := range map[string]engineResult{"tier1": want, "dbt": got} {
			f, st := res.Faults[i], res.States[i]
			switch mode {
			case arm64cpp.FaultStrict:
				if res.Reasons[i] != arm64cpp.ExitMemMiss || st.PC != pc || f.Addr != a.addr || uint64(f.Info) != info {
					t.Errorf("strict %s %s: reason %d at %#x (want %#x), address %#x (want %#x), info %#x (want %#x)",
						tier, a.name, res.Reasons[i], st.PC, pc, f.Addr, a.addr, f.Info, info)
				}
				if st.X[1] != run.State.X[1]+64*ok || st.X[17] != st.X[1] || st.X[28] != total-ok || st.Steps != 2+ok*6 {
					t.Errorf("strict %s %s: x1=%#x x17=%#x x28=%d steps=%d", tier, a.name, st.X[1], st.X[17], st.X[28], st.Steps)
				}
			case arm64cpp.FaultAudit:
				if len(f.Sites) != 1 || f.Sites[0] != [4]uint64{pc, a.addr, info, total - ok} {
					t.Errorf("audit %s %s: sites %#x", tier, a.name, f.Sites)
				}
				if off := res.States[i-len(accesses)]; !same(st, off) {
					t.Errorf("audit %s %s changes the result\noff   %+v\naudit %+v", tier, a.name, off, st)
				}
			default:
				if len(f.Sites) != 0 || f.Info != 0 || res.Reasons[i] != arm64cpp.ExitRetSentinel {
					t.Errorf("off %s %s: %+v, reason %d", tier, a.name, f, res.Reasons[i])
				}
			}
		}
	}
	if n := got.Stats["tier2Steps"].(float64); n < 5000 {
		t.Errorf("only %v steps in tier-2: %v", n, got.Stats)
	}
}

func withFaultMode(t *testing.T, mode arm64cpp.FaultMode) {
	old := arm64cpp.CurrentFaultMode()
	arm64cpp.SetFaultMode(mode)
	arm64cpp.ResetFaultReport()
	t.Cleanup(func() { arm64cpp.SetFaultMode(old) })
}

func TestFaultStrict(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("C++ engine unavailable")
	}
	withFaultMode(t, arm64cpp.FaultStrict)
	m, pc := setupCode([]uint32{
		0xf9400000, // ldr x0, [x0]
		0xf9000041, // str x1, [x2]
		0xc85ffc22, // ldaxr x2, [x1]
		0xd65f03c0, // ret
	})
	readOnly := uint64(mem.LargeBase)
	m.SetReadOnlyPrefix(m.Map(readOnly, make([]byte, 4096), "rodata"), 4096)
	pages := uint64(mem.LargeBase + 1<<20)
	m.Map(pages, make([]byte, 4096), "page1") // two regions side by side
	m.Map(pages+4096, make([]byte, 4096), "page2")
	m.Write32(pages+4092, 0x11223344)
	m.Write32(pages+4096, 0x55667788)

	run := func(x0, x1, x2 uint64) (*CPU, error) {
		cpu := New(m, nil)
		cpu.PC, cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[30] = pc, x0, x1, x2, mem.SentinelRet
		return cpu, cpu.RunUntil(mem.SentinelRet)
	}
	for _, tc := range []struct {
		x0, x1, x2 uint64
		want       arm64cpp.Fault
	}{
		{16, 0, 0, arm64cpp.Fault{PC: pc, Addr: 16, Size: 8, Kind: arm64cpp.FaultUnmapped}},
		{readOnly, pages, readOnly + 8, arm64cpp.Fault{PC: pc + 4, Addr: readOnly + 8, Size: 8, Write: true, Kind: arm64cpp.FaultReadOnly}},
		{readOnly, pages + 12, pages + 8, arm64cpp.Fault{PC: pc + 8, Addr: pages + 12, Size: 8, Kind: arm64cpp.FaultAlignment}},
	} {
		cpu, err := run(tc.x0, tc.x1, tc.x2)
		var fault *arm64cpp.Fault
		if !errors.As(err, &fault) {
			t.Fatalf("want a fault, got %v", err)
		}
		where := fault.Where
		fault.Where = ""
		if *fault != tc.want || cpu.PC != tc.want.PC || where == "" {
			t.Errorf("fault %+v in %q, PC %#x, want %+v", *fault, where, cpu.PC, tc.want)
		}
	}
	cpu, err := run(pages+4092, pages, pages+8)
	if err != nil {
		t.Fatalf("access across adjacent mappings: %v", err)
	}
	if cpu.X[0] != 0x5566778811223344 {
		t.Errorf("x0 = %#x", cpu.X[0])
	}

	// The handler maps the page, and the instruction runs again.
	cpu = New(m, nil)
	missing := uint64(mem.LargeBase + 2<<20)
	cpu.PC, cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[30] = pc, missing+8, pages, pages+8, mem.SentinelRet
	calls := 0
	cpu.OnFault = func(c *CPU, f *arm64cpp.Fault) error {
		calls++
		m.Map(f.Addr&^4095, slices.Repeat([]byte{7}, 4096), "lazy")
		return nil
	}
	if err := cpu.RunUntil(mem.SentinelRet); err != nil || calls != 1 || cpu.X[0] != 0x0707070707070707 {
		t.Errorf("after the handler: %v, %d calls, x0 = %#x", err, calls, cpu.X[0])
	}
}

func TestFaultAudit(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("C++ engine unavailable")
	}
	withFaultMode(t, arm64cpp.FaultAudit)
	m, pc := setupCode([]uint32{
		0xd2800000 | 50<<5 | 28, // mov x28, #50
		0xf9400800,              // loop: ldr x0, [x0, #16]
		0xf9000041,              // str x1, [x2]
		0xd100079c,              // sub x28, x28, #1
		0xb5000000 | uint32(-3&0x7ffff)<<5 | 28,
		0xd65f03c0,
	})
	cpu := New(m, nil)
	cpu.PC, cpu.X[2], cpu.X[30] = pc, mem.HeapBase, mem.SentinelRet
	if err := cpu.RunUntil(mem.SentinelRet); err != nil {
		t.Fatal(err)
	}
	sites, total := arm64cpp.FaultReport()
	if total != 50 || len(sites) != 1 || sites[0].Count != 50 || sites[0].PC != pc+4 || sites[0].Addr != 16 ||
		!strings.Contains(sites[0].Error(), "SIGSEGV: 8-byte read of unmapped address 0x10") {
		t.Errorf("total %d, sites %+v", total, sites)
	}
}

func TestParseFaultMode(t *testing.T) {
	for _, mode := range []arm64cpp.FaultMode{arm64cpp.FaultOff, arm64cpp.FaultAudit, arm64cpp.FaultStrict} {
		if got, err := arm64cpp.ParseFaultMode(mode.String()); err != nil || got != mode {
			t.Errorf("%v: %v, %v", mode, got, err)
		}
	}
	if _, err := arm64cpp.ParseFaultMode("on"); err == nil {
		t.Error("no error for an unknown mode")
	}
}
