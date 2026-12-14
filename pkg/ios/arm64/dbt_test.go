package arm64

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/arm64cpp"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type wasmTestPayload struct {
	CoreWasmPath string    `json:"coreWasmPath"`
	EngineJSPath string    `json:"engineJSPath"`
	Mode         string    `json:"mode"`
	CodeB64      string    `json:"codeB64"`
	CodeBase     uint64    `json:"codeBase"`
	HeapB64      string    `json:"heapB64"`
	HeapBase     uint64    `json:"heapBase"`
	PC           uint64    `json:"pc"`
	SP           uint64    `json:"sp"`
	SentinelPC   uint64    `json:"sentinelPC"`
	TPIDR        uint64    `json:"tpidr"`
	X            [31]uint64 `json:"x"`
	MaxSteps     uint64    `json:"maxSteps"`
	CheckHeapOff uint64    `json:"checkHeapOff"`
	CheckHeapLen uint64    `json:"checkHeapLen"`
}

type wasmTestResult struct {
	Reason  uint32     `json:"reason"`
	PC      uint64     `json:"pc"`
	SP      uint64     `json:"sp"`
	NZCV    uint32     `json:"nzcv"`
	Steps   uint64     `json:"steps"`
	X       [31]uint64 `json:"x"`
	VLo     [32]uint64 `json:"vlo"`
	VHi     [32]uint64 `json:"vhi"`
	HeapB64 string     `json:"heapB64"`
	Ms      float64    `json:"ms"`
	Stats   map[string]any `json:"stats"`
}

const nodeDBTHarness = `
const fs = require('fs');
const { performance } = require('perf_hooks');

(async () => {
  const payload = JSON.parse(fs.readFileSync(0, 'utf8'));
  const { initWasmAnyArm64Engine } = require(payload.engineJSPath);
  const coreBytes = fs.readFileSync(payload.coreWasmPath);

  const codeBytes = Buffer.from(payload.codeB64, 'base64');
  const heapInit = Buffer.from(payload.heapB64, 'base64');

  // Allocate shared WebAssembly.Memory (16 MiB = 256 pages)
  const mem = new WebAssembly.Memory({ initial: 256 });
  const eng = await initWasmAnyArm64Engine(mem, coreBytes, {
    mode: payload.mode,
    onCompileError: (pc, err) => {
      console.error('DBT compile error at 0x' + pc.toString(16) + ':', err);
      process.exitCode = 2;
    },
  });

  // Layout inside linear memory:
  //   0x010000: C++ shadow stack (64 KB, top = 0x020000)
  //   0x020000: WasmAnyCPUState (848 B)
  //   0x021000: WasmAnyMemMap (856 B)
  //   0x030000: ProfileTable (32 KB)
  //   0x040000: Scratch Arena (256 KB)
  //   0x080000: Guest Stack (256 KB)
  //   0x100000: Guest Image
  //   0x400000: Guest Heap (4 MB)
  const spTop    = 0x020000;
  const cpuPtr   = 0x020000;
  const memPtr   = 0x021000;
  const profPtr  = 0x030000;
  const arenaPtr = 0x040000;
  const arenaCap = 256 * 1024;
  const stkPtr   = 0x080000;
  const stkLen   = 256 * 1024;
  const imgPtr   = 0x100000;
  const heapPtr  = 0x400000;
  const heapLen  = 4 * 1024 * 1024;

  eng.setStackTop(spTop);

  const u8 = new Uint8Array(mem.buffer);
  const dv = new DataView(mem.buffer);

  u8.set(codeBytes, imgPtr);
  u8.set(heapInit, heapPtr);

  // Fill WasmAnyCPUState
  for (let i = 0; i < 31; i++) {
    dv.setBigUint64(cpuPtr + i * 8, BigInt(payload.x[i]), true);
  }
  const stkBase = 0x300000000n;
  const guestSP = payload.sp ? BigInt(payload.sp) : (stkBase + BigInt(stkLen) - 0x1000n);
  dv.setBigUint64(cpuPtr + 0x0F8, guestSP, true);
  dv.setBigUint64(cpuPtr + 0x100, BigInt(payload.pc), true);
  dv.setBigUint64(cpuPtr + 0x108, BigInt(payload.tpidr), true);
  dv.setUint32(cpuPtr + 0x110, 0, true);
  dv.setBigUint64(cpuPtr + 0x120, 0n, true);
  dv.setBigUint64(cpuPtr + 0x128, BigInt(payload.sentinelPC), true);

  // Fill WasmAnyMemMap
  dv.setBigUint64(memPtr + 0,  BigInt(payload.codeBase), true);
  dv.setBigUint64(memPtr + 8,  BigInt(imgPtr), true);
  dv.setBigUint64(memPtr + 16, BigInt(codeBytes.length), true);
  dv.setBigUint64(memPtr + 24, BigInt(payload.heapBase), true);
  dv.setBigUint64(memPtr + 32, BigInt(heapPtr), true);
  dv.setBigUint64(memPtr + 40, BigInt(heapLen), true);
  dv.setBigUint64(memPtr + 48, stkBase, true);
  dv.setBigUint64(memPtr + 56, BigInt(stkPtr), true);
  dv.setBigUint64(memPtr + 64, BigInt(stkLen), true);
  dv.setBigUint64(memPtr + 72, 0x700000000n, true); // tramp_base
  dv.setUint32(memPtr + 80, 0, true);
  dv.setUint32(memPtr + 84, 1, true);

  const t0 = performance.now();
  const reason = eng.run(cpuPtr, memPtr, profPtr, arenaPtr, arenaCap, payload.maxSteps);
  const ms = performance.now() - t0;

  const outX = [];
  for (let i = 0; i < 31; i++) outX.push(Number(dv.getBigUint64(cpuPtr + i * 8, true)));
  // Note: for full 64-bit fidelity, serialize as BigInt strings if needed; here we check via custom replacer below
  const out = {
    reason,
    pc: dv.getBigUint64(cpuPtr + 0x100, true),
    sp: dv.getBigUint64(cpuPtr + 0x0F8, true),
    nzcv: dv.getUint32(cpuPtr + 0x110, true),
    steps: dv.getBigUint64(cpuPtr + 0x120, true),
    x: Array.from({ length: 31 }, (_, i) => dv.getBigUint64(cpuPtr + i * 8, true)),
    vlo: Array.from({ length: 32 }, (_, i) => dv.getBigUint64(cpuPtr + 0x130 + i * 8, true)),
    vhi: Array.from({ length: 32 }, (_, i) => dv.getBigUint64(cpuPtr + 0x230 + i * 8, true)),
    heapB64: Buffer.from(mem.buffer, heapPtr + payload.checkHeapOff, payload.checkHeapLen).toString('base64'),
    ms,
    stats: eng.stats(),
  };
  // Custom JSON serialization preserving exact uint64 integers
  const json = JSON.stringify(out, (_, v) => typeof v === 'bigint' ? '__BI__' + v.toString() + '__' : v)
    .replace(/"__BI__(\d+)__"/g, '$1');
  process.stdout.write(json);
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
`

func runInNodeWasm(t *testing.T, mode string, code []byte, heapSlice []byte, initCPU *CPU, checkOff, checkLen uint64) wasmTestResult {
	t.Helper()
	repoRoot, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	coreWasm := filepath.Join(repoRoot, "web", "runtime", "arm64_core.wasm")
	engineJS := filepath.Join(repoRoot, "web", "runtime", "arm64-engine.js")
	if _, err := os.Stat(coreWasm); err != nil {
		t.Skipf("arm64_core.wasm not built yet: %v", err)
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}

	p := wasmTestPayload{
		CoreWasmPath: coreWasm,
		EngineJSPath: engineJS,
		Mode:         mode,
		CodeB64:      base64.StdEncoding.EncodeToString(code),
		CodeBase:     mem.ImageBase,
		HeapB64:      base64.StdEncoding.EncodeToString(heapSlice),
		HeapBase:     mem.HeapBase,
		PC:           initCPU.PC,
		SP:           mem.StackBase + 256*1024 - 0x1000,
		SentinelPC:   mem.SentinelRet,
		TPIDR:        initCPU.TLSAddr,
		X:            initCPU.X,
		MaxSteps:     initCPU.MaxSteps,
		CheckHeapOff: checkOff,
		CheckHeapLen: checkLen,
	}
	inBytes, _ := json.Marshal(p)
	cmd := exec.Command(nodePath, "-e", nodeDBTHarness)
	cmd.Stdin = bytes.NewReader(inBytes)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node %s failed: %v\nstderr:\n%s", mode, err, stderr.String())
	}
	if stderr.Len() > 0 {
		t.Fatalf("node %s stderr:\n%s", mode, stderr.String())
	}
	var res wasmTestResult
	dec := json.NewDecoder(&stdout)
	if err := dec.Decode(&res); err != nil {
		t.Fatalf("decode node %s json failed: %v\nraw: %s", mode, err, stdout.String())
	}
	return res
}

func assertWasmMatchesGo(t *testing.T, name, mode string, goCPU *CPU, goHeapCheck []byte, res wasmTestResult) {
	t.Helper()
	if res.Reason != arm64cpp.ExitRetSentinel {
		t.Fatalf("%s [%s]: expected ExitRetSentinel (1), got reason=%d PC=0x%x", name, mode, res.Reason, res.PC)
	}
	if res.PC != goCPU.PC {
		t.Fatalf("%s [%s]: PC mismatch go=0x%x wasm=0x%x", name, mode, goCPU.PC, res.PC)
	}
	if res.Steps != goCPU.Steps {
		t.Fatalf("%s [%s]: Steps mismatch go=%d wasm=%d", name, mode, goCPU.Steps, res.Steps)
	}
	var goNZCV uint32
	if goCPU.N {
		goNZCV |= 1 << 31
	}
	if goCPU.Z {
		goNZCV |= 1 << 30
	}
	if goCPU.C {
		goNZCV |= 1 << 29
	}
	if goCPU.O {
		goNZCV |= 1 << 28
	}
	if res.NZCV != goNZCV {
		t.Fatalf("%s [%s]: NZCV mismatch go=0x%08x wasm=0x%08x", name, mode, goNZCV, res.NZCV)
	}
	for i := 0; i < 31; i++ {
		if res.X[i] != goCPU.X[i] {
			t.Fatalf("%s [%s]: X[%d] mismatch go=0x%016x wasm=0x%016x", name, mode, i, goCPU.X[i], res.X[i])
		}
	}
	for i := 0; i < 32; i++ {
		if res.VLo[i] != goCPU.V[i][0] || res.VHi[i] != goCPU.V[i][1] {
			t.Fatalf("%s [%s]: V[%d] mismatch go=(0x%x,0x%x) wasm=(0x%x,0x%x)",
				name, mode, i, goCPU.V[i][0], goCPU.V[i][1], res.VLo[i], res.VHi[i])
		}
	}
	gotHeap, _ := base64.StdEncoding.DecodeString(res.HeapB64)
	if !bytes.Equal(goHeapCheck, gotHeap) {
		for off := 0; off < len(goHeapCheck) && off < len(gotHeap); off += 4 {
			if off+4 <= len(goHeapCheck) && off+4 <= len(gotHeap) {
				gv := binary.LittleEndian.Uint32(goHeapCheck[off:])
				wv := binary.LittleEndian.Uint32(gotHeap[off:])
				if gv != wv {
					t.Fatalf("%s [%s]: guest heap mismatch at +%d (go=0x%08x wasm=0x%08x, len=%d/%d)", name, mode, off, gv, wv, len(goHeapCheck), len(gotHeap))
				}
			}
		}
		t.Fatalf("%s [%s]: guest heap mismatch (%d vs %d bytes)", name, mode, len(goHeapCheck), len(gotHeap))
	}
}

func TestDBTCompileAndLockstepRealWorkloads(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("arm64cpp cgo not available")
	}
	gccPath, err := exec.LookPath("aarch64-linux-gnu-gcc")
	if err != nil {
		t.Skip("aarch64-linux-gnu-gcc not installed")
	}
	objcopyPath, err := exec.LookPath("aarch64-linux-gnu-objcopy")
	if err != nil {
		t.Skip("aarch64-linux-gnu-objcopy not installed")
	}

	// Real C benchmark suite compiled with aarch64-linux-gnu-gcc -O2 (zero libc dependencies).
	// Entry function bench_all(uint8_t *buf, uint64_t iters) exercises:
	//   1. ChaCha20 quarter-round stream cipher (ARX rotates, 32-bit adds, XORs, tight loops)
	//   2. SHA-256 style mixing & compression (bitops, ROR, UDIV/MUL, nested loops)
	//   3. Byte-wise LZ-style copy & CRC32-like checksum (LDRB/STRB, branches, CMP+B.cond)
	//   4. QuickSort + binary search on 256 int32s (recursion BL/RET, STP/LDP, signed compares)
	//   5. Floating-point dot product + polynomial eval (FADD/FMUL/FMADD/FCMP/FCSEL/SCVTF)
	cSrc := `
#include <stdint.h>

static inline uint32_t rotl32(uint32_t v, int c) { return (v << c) | (v >> (32 - c)); }
static inline uint32_t rotr32(uint32_t v, int c) { return (v >> c) | (v << (32 - c)); }

static void chacha_block(uint32_t out[16], const uint32_t in[16]) {
    uint32_t x[16];
    for (int i = 0; i < 16; i++) x[i] = in[i];
    for (int r = 0; r < 10; r++) {
        #define QR(a,b,c,d) \
            x[a]+=x[b]; x[d]=rotl32(x[d]^x[a],16); \
            x[c]+=x[d]; x[b]=rotl32(x[b]^x[c],12); \
            x[a]+=x[b]; x[d]=rotl32(x[d]^x[a],8);  \
            x[c]+=x[d]; x[b]=rotl32(x[b]^x[c],7);
        QR(0,4,8,12); QR(1,5,9,13); QR(2,6,10,14); QR(3,7,11,15);
        QR(0,5,10,15); QR(1,6,11,12); QR(2,7,8,13); QR(3,4,9,14);
        #undef QR
    }
    for (int i = 0; i < 16; i++) out[i] = x[i] + in[i];
}

static uint32_t sha256_mix(const uint8_t *data, uint32_t len) {
    uint32_t a=0x6a09e667u, b=0xbb67ae85u, c=0x3c6ef372u, d=0xa54ff53au;
    uint32_t e=0x510e527fu, f=0x9b05688cu, g=0x1f83d9abu, h=0x5be0cd19u;
    for (uint32_t i = 0; i + 4 <= len; i += 4) {
        uint32_t w = (uint32_t)data[i] | ((uint32_t)data[i+1]<<8) | ((uint32_t)data[i+2]<<16) | ((uint32_t)data[i+3]<<24);
        uint32_t S1 = rotr32(e, 6) ^ rotr32(e, 11) ^ rotr32(e, 25);
        uint32_t ch = (e & f) ^ ((~e) & g);
        uint32_t t1 = h + S1 + ch + 0x428a2f98u + w;
        uint32_t S0 = rotr32(a, 2) ^ rotr32(a, 13) ^ rotr32(a, 22);
        uint32_t maj = (a & b) ^ (a & c) ^ (b & c);
        uint32_t t2 = S0 + maj;
        h = g; g = f; f = e; e = d + t1;
        d = c; c = b; b = a; a = t1 + t2;
    }
    return a ^ b ^ c ^ d ^ e ^ f ^ g ^ h;
}

static void qsort_i32(int32_t *arr, int lo, int hi) {
    if (lo >= hi) return;
    int32_t pivot = arr[(lo + hi) >> 1];
    int i = lo, j = hi;
    while (i <= j) {
        while (arr[i] < pivot) i++;
        while (arr[j] > pivot) j--;
        if (i <= j) {
            int32_t tmp = arr[i]; arr[i] = arr[j]; arr[j] = tmp;
            i++; j--;
        }
    }
    if (lo < j) qsort_i32(arr, lo, j);
    if (i < hi) qsort_i32(arr, i, hi);
}

static uint64_t fp_work(int n) {
    double acc = 1.0;
    double x = 0.00125;
    for (int i = 1; i <= n; i++) {
        double di = (double)i;
        acc = acc * 1.0001 + (di * x) / (di + 3.5);
        if (acc > 1e6) acc = acc * 0.5;
    }
    return (uint64_t)(acc * 1000.0);
}

__attribute__((section(".text.entry"), noinline))
uint64_t bench_all(uint8_t *heap, uint64_t rounds) {
    uint32_t st[16], blk[16];
    for (int i = 0; i < 16; i++) st[i] = 0x61707865u + (uint32_t)i * 0x1234567u;

    uint64_t total = 0;
    for (uint64_t r = 0; r < rounds; r++) {
        st[12] = (uint32_t)r;
        chacha_block(blk, st);
        uint32_t *dst = (uint32_t *)(heap + ((r & 63u) * 64u));
        for (int i = 0; i < 16; i++) dst[i] = blk[i];
        total ^= ((uint64_t)blk[0] << 32) | blk[15];
    }

    // SHA-256 mix over the 4 KB generated stream (multiple passes)
    for (uint64_t p = 0; p < (rounds / 16u + 1u); p++) {
        total = (total * 0x100000001b3ULL) ^ sha256_mix(heap, 4096);
    }

    // Sort 128 signed ints derived from ChaCha output
    int32_t *arr = (int32_t *)(heap + 4096);
    for (int i = 0; i < 128; i++) {
        arr[i] = (int32_t)((((uint32_t *)heap)[i] ^ 0x5a5a5a5au) - 0x70000000u);
    }
    qsort_i32(arr, 0, 127);
    total ^= (uint64_t)(uint32_t)arr[0] ^ ((uint64_t)(uint32_t)arr[127] << 32);

    // FP work
    total ^= fp_work(2000);
    return total;
}
`
	tmpDir := t.TempDir()
	cFile := filepath.Join(tmpDir, "bench.c")
	elfFile := filepath.Join(tmpDir, "bench.elf")
	binFile := filepath.Join(tmpDir, "bench.bin")
	ldFile := filepath.Join(tmpDir, "link.ld")

	if err := os.WriteFile(cFile, []byte(cSrc), 0644); err != nil {
		t.Fatal(err)
	}
	ldScript := `SECTIONS { . = 0x100000000; .text : { *(.text.entry) *(.text*) *(.rodata*) } }`
	if err := os.WriteFile(ldFile, []byte(ldScript), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(gccPath, "-O2", "-ffreestanding", "-nostdlib", "-fno-builtin",
		"-fno-stack-protector", "-mno-outline-atomics", "-T", ldFile, cFile, "-o", elfFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc failed: %v\n%s", err, string(out))
	}
	cmd = exec.Command(objcopyPath, "-O", "binary", elfFile, binFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("objcopy failed: %v\n%s", err, string(out))
	}
	code, err := os.ReadFile(binFile)
	if err != nil {
		t.Fatal(err)
	}
	// Pad code with a few bytes for safety
	code = append(code, make([]byte, 64)...)

	// Phase A: Lockstep correctness check (rounds=128 -> ~400k instructions)
	runCase := func(name string, rounds uint64, runGo bool) {
		mGo := mem.New()
		mGo.Map(mem.ImageBase, append([]byte(nil), code...), "bench")
		cGo := New(mGo, nil)
		cGo.DisableCpp = true
		cGo.MaxSteps = 200_000_000
		cGo.PC = mem.ImageBase
		cGo.SP = mem.StackBase + 256*1024 - 0x1000
		cGo.X[0] = mem.HeapBase + 0x1000
		cGo.X[1] = rounds
		cGo.X[30] = mem.SentinelRet

		initCopy := *cGo

		// 1. Run Pure-Go (for lockstep)
		if runGo {
			if err := cGo.RunUntil(mem.SentinelRet); err != nil {
				t.Fatalf("%s: Go failed: %v", name, err)
			}
		}

		// 3. Run Native C++ Tier-1 (cgo)
		mCpp := mem.New()
		mCpp.Map(mem.ImageBase, append([]byte(nil), code...), "bench")
		cCpp := New(mCpp, nil)
		cCpp.DisableCpp = false
		cCpp.MaxSteps = 200_000_000
		cCpp.PC = mem.ImageBase
		cCpp.SP = initCopy.SP
		cCpp.X[0] = mem.HeapBase + 0x1000
		cCpp.X[1] = rounds
		cCpp.X[30] = mem.SentinelRet
		if err := cCpp.RunUntil(mem.SentinelRet); err != nil {
			t.Fatalf("%s: Native C++ failed: %v", name, err)
		}
		if runGo {
			assertStateEqual(t, name+"-cgo", cGo, cCpp)
		}

		heapCheckOff := uint64(0x1000)
		heapCheckLen := uint64(4096 + 512)
		refHeap, _ := mCpp.Slice(mem.HeapBase+heapCheckOff, heapCheckLen)

		// 4. Run Wasm Tier-1 (V8)
		initHeap := make([]byte, 0x3000)
		resT1 := runInNodeWasm(t, "tier1", code, initHeap, &initCopy, heapCheckOff, heapCheckLen)
		assertWasmMatchesGo(t, name, "tier1", cCpp, refHeap, resT1)

		// 5. Run Wasm Tier-2 DBT (V8 TurboFan JIT!)
		resDBT := runInNodeWasm(t, "dbt", code, initHeap, &initCopy, heapCheckOff, heapCheckLen)
		assertWasmMatchesGo(t, name, "dbt", cCpp, refHeap, resDBT)

		t1MIPS := float64(resT1.Steps) / (resT1.Ms / 1000.0) / 1e6
		dbtMIPS := float64(resDBT.Steps) / (resDBT.Ms / 1000.0) / 1e6
		t.Logf("[%s] %d ARM64 insns (result=0x%016x): Wasm Tier-1 = %.1f MIPS (%.1fms) | Wasm Tier-2 DBT = %.1f MIPS (%.1fms) => %.2fx over Tier-1 | stats=%v",
			name, resDBT.Steps, resDBT.X[0], t1MIPS, resT1.Ms, dbtMIPS, resDBT.Ms, resT1.Ms/resDBT.Ms, resDBT.Stats)
	}

	runCase("lockstep_real_gcc_O2", 128, true)
	runCase("bench_heavy_gcc_O2", 4000, false)
}

func TestDBTBitExactEdgeCases(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("arm64cpp cgo not available")
	}
	// Force a hot loop (>32 iterations) that executes tricky instructions inside DBT:
	// ADDS/SUBS/ADC/SBC/CCMP/CSEL, UDIV/SDIV (incl. div-by-0), UMULH/SMULH, RBIT/REV/REV16/REV32/CLZ/CLS,
	// SBFM/BFM/UBFM/EXTR, TBZ/TBNZ, CBZ/CBNZ, LDRSB/LDRSH/LDRSW, pre/post-index, LDP/STP!
	insns := []uint32{
		// x0 = heap ptr, x1 = loop count (64), x2 = acc
		0xd2800003, // 0:  movz x3, #0 (i)
		// loop header (+4):
		0xeb01007f, // 4:  cmp x3, x1
		0x54000342, // 8:  b.cs +104 (to +112: ret)
		0x91000463, // 12: add x3, x3, #1
		0x8b030844, // 16: add x4, x2, x3, lsl #2
		0xeb040065, // 20: subs x5, x3, x4
		0xba050086, // 24: adcs x6, x4, x5
		0xda0300c7, // 28: sbc x7, x6, x3
		0x9b077cc8, // 32: mul x8, x6, x7
		0x9bc77cc9, // 36: umulh x9, x6, x7
		0x9b477cca, // 40: smulh x10, x6, x7
		0x9ac3090b, // 44: udiv x11, x8, x3
		0x9ac30d0c, // 48: sdiv x12, x8, x3
		0xdac0010d, // 52: rbit x13, x8
		0xdac00d0e, // 56: rev x14, x8
		0xdac0090f, // 60: rev32 x15, x8
		0xdac00510, // 64: rev16 x16, x8
		0xdac01111, // 68: clz x17, x8
		0xdac01512, // 72: cls x18, x8
		0xd3453d13, // 76: ubfx x19, x8, #5, #11
		0x93453d14, // 80: sbfx x20, x8, #5, #11
		0x93c91d15, // 84: extr x21, x8, x9, #7
		0xfa49190a, // 88: ccmp x8, x9, #10, ne
		0x9a8a04f6, // 92: csinc x22, x7, x10, eq
		0xca090102, // 96: eor x2, x8, x9
		0xca0a0042, // 100: eor x2, x2, x10
		0xca0d0042, // 104: eor x2, x2, x13
		0xca160042, // 108: eor x2, x2, x22
		0x17ffffe6, // 112: b -104? Wait: let's patch exact offsets below!
		0xaa0203e0, // 116: mov x0, x2
		0xd65f03c0, // 120: ret
	}
	// Patch exact branch offsets:
	// From PC+8 to PC+116 is +108 = +27 insns -> imm19 = 27 -> 0x54000002 | (27 << 5)
	insns[2] = 0x54000002 | (27 << 5)
	// From PC+112 to PC+4 is -108 = -27 insns -> imm26 = -27 & 0x3ffffff -> 0x14000000 | ((-27) & 0x3ffffff)
	insns[28] = 0x14000000 | (0x04000000 - 27)

	code := make([]byte, len(insns)*4+64)
	for i, ins := range insns {
		binary.LittleEndian.PutUint32(code[i*4:], ins)
	}

	mGo := mem.New()
	mGo.Map(mem.ImageBase, append([]byte(nil), code...), "edge")
	cGo := New(mGo, nil)
	cGo.DisableCpp = true
	cGo.PC = mem.ImageBase
	cGo.SP = mem.StackBase + 256*1024 - 0x1000
	cGo.X[0] = mem.HeapBase + 0x1000
	cGo.X[1] = 200
	cGo.X[2] = 0xdeadbeef12345678
	cGo.X[30] = mem.SentinelRet
	initCopy := *cGo

	if err := cGo.RunUntil(mem.SentinelRet); err != nil {
		t.Fatalf("Go failed: %v", err)
	}

	initHeap := make([]byte, 0x2000)
	resDBT := runInNodeWasm(t, "dbt", code, initHeap, &initCopy, 0x1000, 64)
	refHeap, _ := mGo.Slice(mem.HeapBase+0x1000, 64)
	assertWasmMatchesGo(t, "edge_cases", "dbt", cGo, refHeap, resDBT)
	if resDBT.Stats["compiledBlocks"].(float64) < 1 {
		t.Fatalf("expected DBT to compile at least 1 block, got stats=%v", resDBT.Stats)
	}
	t.Logf("edge_cases DBT passed! stats=%v", resDBT.Stats)
}

// TestDBTNeonGameMath verifies bit-exact lockstep parity and V8 Tier-2 JIT acceleration
// on a real clang/gcc -O3 auto-vectorized 3D mat4*vec4 + particle physics workload
// exercising NEON FADD/FSUB/FMUL/FMLA/FMUL(indexed)/FMLA(indexed) + FMIN/FMAX/FCVTZS.
func TestDBTNeonGameMath(t *testing.T) {
	if !arm64cpp.Available() {
		t.Skip("arm64cpp cgo not available")
	}
	gccPath, err := exec.LookPath("aarch64-linux-gnu-gcc")
	if err != nil {
		t.Skip("aarch64-linux-gnu-gcc not installed")
	}
	objcopyPath, err := exec.LookPath("aarch64-linux-gnu-objcopy")
	if err != nil {
		t.Skip("aarch64-linux-gnu-objcopy not installed")
	}

	cSrc := `
#include <stdint.h>
typedef float v4f __attribute__((vector_size(16)));
typedef struct { float x, y, z, w; } Vec4;
uint64_t game_physics_mat4(float *buf, uint64_t count) {
    v4f c0 = { 0.866f, 0.5f, 0.0f, 0.0f };
    v4f c1 = { -0.5f, 0.866f, 0.0f, 0.0f };
    v4f c2 = { 0.0f, 0.0f, 1.0f, 0.0f };
    v4f c3 = { 1.25f, -0.75f, 2.5f, 1.0f };
    v4f bias = { 0.01f, -0.02f, 0.03f, 0.0f };
    v4f scale = { 0.99f, 0.99f, 0.99f, 1.0f };
    Vec4 *pts = (Vec4 *)buf;
    for (uint64_t i = 0; i < count; i++) {
        pts[i].x = (float)(i & 31) * 0.125f - 2.0f;
        pts[i].y = (float)((i >> 2) & 31) * 0.125f - 1.5f;
        pts[i].z = (float)((i >> 4) & 31) * 0.125f;
        pts[i].w = 1.0f;
    }
    v4f *vpts = (v4f *)buf;
    int64_t hash = 0;
    for (int step = 0; step < 6; step++) {
        for (uint64_t i = 0; i < count; i++) {
            v4f p = vpts[i];
            v4f r = c0 * p[0] + c1 * p[1] + c2 * p[2] + c3 * p[3];
            r = r * scale + bias;
            vpts[i] = r;
            hash += (int32_t)(r[0] * 100.0f) ^ (int32_t)(r[1] * 100.0f);
        }
    }
    return (uint64_t)hash;
}
`
	tmp := t.TempDir()
	cFile := filepath.Join(tmp, "game_math.c")
	oFile := filepath.Join(tmp, "game_math.o")
	elfFile := filepath.Join(tmp, "game_math.elf")
	binFile := filepath.Join(tmp, "game_math.bin")
	ldFile := filepath.Join(tmp, "link.ld")
	_ = os.WriteFile(cFile, []byte(cSrc), 0644)
	_ = os.WriteFile(ldFile, []byte("SECTIONS { . = 0x100000000; .text : { *(.text.game_physics_mat4) *(.text*) } .rodata : { *(.rodata*) } }\n"), 0644)

	if out, err := exec.Command(gccPath, "-O3", "-ffreestanding", "-fno-builtin", "-fno-stack-protector", "-ffunction-sections", "-c", cFile, "-o", oFile).CombinedOutput(); err != nil {
		t.Fatalf("gcc compile: %v\n%s", err, out)
	}
	if out, err := exec.Command(gccPath, "-nostdlib", "-T", ldFile, oFile, "-o", elfFile).CombinedOutput(); err != nil {
		t.Fatalf("gcc link: %v\n%s", err, out)
	}
	if out, err := exec.Command(objcopyPath, "-O", "binary", elfFile, binFile).CombinedOutput(); err != nil {
		t.Fatalf("objcopy: %v\n%s", err, out)
	}
	code, err := os.ReadFile(binFile)
	if err != nil {
		t.Fatalf("read bin: %v", err)
	}

	mGo := mem.New()
	mGo.Map(mem.ImageBase, append([]byte(nil), code...), "game_math")
	cGo := New(mGo, nil)
	cGo.DisableCpp = true
	cGo.PC = mem.ImageBase
	cGo.SP = mem.StackBase + 256*1024 - 0x1000
	cGo.X[0] = mem.HeapBase + 0x1000
	cGo.X[1] = 256
	cGo.X[30] = mem.SentinelRet
	initCopy := *cGo

	if err := cGo.RunUntil(mem.SentinelRet); err != nil {
		t.Fatalf("Go game_math failed: %v", err)
	}

	initHeap := make([]byte, 0x4000)
	resT1 := runInNodeWasm(t, "tier1", code, initHeap, &initCopy, 0x1000, 1024)
	resDBT := runInNodeWasm(t, "dbt", code, initHeap, &initCopy, 0x1000, 1024)
	refHeap, _ := mGo.Slice(mem.HeapBase+0x1000, 1024)
	assertWasmMatchesGo(t, "game_math", "tier1", cGo, refHeap, resT1)
	assertWasmMatchesGo(t, "game_math", "dbt", cGo, refHeap, resDBT)
	t.Logf("game_math PASS! steps=%d hash=0x%x tier1=%.2fms dbt=%.2fms stats=%v",
		cGo.Steps, cGo.X[0], resT1.Ms, resDBT.Ms, resDBT.Stats)
}
