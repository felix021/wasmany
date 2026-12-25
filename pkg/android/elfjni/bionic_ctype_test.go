package elfjni

import (
	"bytes"
	"compress/zlib"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

func TestBionicCtypePointerAndVersionedSymLookup(t *testing.T) {
	r, _ := pthreadRuntime(t)

	ptrVA, ok := r.lookupDataSym("_ctype_@LIBC")
	if !ok || ptrVA == 0 {
		t.Fatalf("lookupDataSym(_ctype_@LIBC) failed: va=0x%x ok=%v", ptrVA, ok)
	}
	tabVA, ok := r.lookupDataSym("_C_ctype_@LIBC")
	if !ok || tabVA == 0 {
		t.Fatalf("lookupDataSym(_C_ctype_@LIBC) failed: va=0x%x ok=%v", tabVA, ok)
	}
	if got := r.Mem.Read64(ptrVA); got != tabVA {
		t.Fatalf("expected *_ctype_ (0x%x) == _C_ctype_ (0x%x)", got, tabVA)
	}

	// Index 0 corresponds to EOF (-1); ASCII byte c is at tabVA + 1 + c.
	const (
		bUpper = 0x01
		bLower = 0x02
		bDigit = 0x04
		bSpace = 0x08
		bPunct = 0x10
		bX     = 0x40
	)
	if f := r.Mem.Read8(tabVA + 1 + 'A'); f&(bUpper|bX) != (bUpper | bX) {
		t.Fatalf("'A' flags mismatch: 0x%02x", f)
	}
	if f := r.Mem.Read8(tabVA + 1 + 'z'); f&bLower == 0 || f&bX != 0 {
		t.Fatalf("'z' flags mismatch: 0x%02x", f)
	}
	if f := r.Mem.Read8(tabVA + 1 + '9'); f&bDigit == 0 {
		t.Fatalf("'9' flags mismatch: 0x%02x", f)
	}
	if f := r.Mem.Read8(tabVA + 1 + '_'); f&bPunct == 0 || f&(bUpper|bLower|bDigit) != 0 {
		t.Fatalf("'_' flags mismatch: 0x%02x", f)
	}
	if f := r.Mem.Read8(tabVA + 1 + ' '); f&bSpace == 0 {
		t.Fatalf("' ' flags mismatch: 0x%02x", f)
	}

	tlPtr, ok := r.lookupDataSym("_tolower_tab_@LIBC")
	if !ok || tlPtr == 0 {
		t.Fatalf("missing _tolower_tab_@LIBC")
	}
	tlTab := r.Mem.Read64(tlPtr)
	if got := r.Mem.Read16(tlTab + uint64(1+'M')*2); got != 'm' {
		t.Fatalf("_tolower_tab_['M'] = %d, want 'm'", got)
	}
	tuPtr, ok := r.lookupDataSym("_toupper_tab_@LIBC")
	if !ok || tuPtr == 0 {
		t.Fatalf("missing _toupper_tab_@LIBC")
	}
	tuTab := r.Mem.Read64(tuPtr)
	if got := r.Mem.Read16(tuTab + uint64(1+'m')*2); got != 'M' {
		t.Fatalf("_toupper_tab_['m'] = %d, want 'M'", got)
	}

	// Verify stripSymVersion preserves leading '@' and strips version suffix cleanly.
	if got, ok := stripSymVersion("malloc@LIBC"); !ok || got != "malloc" {
		t.Fatalf("stripSymVersion(malloc@LIBC) = %q", got)
	}
	if got, ok := stripSymVersion("calloc@@LIBC_N"); !ok || got != "calloc" {
		t.Fatalf("stripSymVersion(calloc@@LIBC_N) = %q", got)
	}
	if got, ok := stripSymVersion("@leading"); ok || got != "@leading" {
		t.Fatalf("stripSymVersion(@leading) = %q, want @leading", got)
	}
}

func TestZlibUncompressBombInflateLeftoverBackpressureAndWmemGuards(t *testing.T) {
	r := newTestELFRuntime(t)
	defer r.Close()

	callTrap := func(sym string, args ...uint64) int64 {
		t.Helper()
		va, ok := r.symTramp[sym]
		if !ok || va == 0 {
			t.Fatalf("missing trap for %s", sym)
		}
		c := arm64.New(r.Mem, r.onTrap)
		for i, a := range args {
			c.X[i] = a
		}
		if err := r.traps[va](c); err != nil {
			t.Fatalf("%s trap error: %v", sym, err)
		}
		return int64(c.X[0])
	}

	// 1. uncompress bomb (256 KiB payload into 512-byte buffer) must fail with Z_BUF_ERROR (-5).
	var bombBuf bytes.Buffer
	zw := zlib.NewWriter(&bombBuf)
	_, _ = zw.Write(bytes.Repeat([]byte{'Z'}, 256*1024))
	_ = zw.Close()
	compBomb := bombBuf.Bytes()

	srcAddr := r.Mem.Calloc(1, uint64(len(compBomb)))
	if sl, ok := r.Mem.Slice(srcAddr, uint64(len(compBomb))); ok {
		copy(sl, compBomb)
	}
	dstAddr := r.Mem.Calloc(1, 1024)
	dstLenPtr := r.Mem.Calloc(1, 8)
	r.Mem.Write64(dstLenPtr, 512) // maxDst = 512

	rc := callTrap("uncompress", dstAddr, dstLenPtr, srcAddr, uint64(len(compBomb)))
	if rc != -5 { // Z_BUF_ERROR
		t.Fatalf("uncompress bomb returned %d, want -5 (Z_BUF_ERROR)", rc)
	}

	// Valid uncompress round-trip
	validPlain := []byte("clean-zlib-uncompress-round-trip-payload")
	var validComp bytes.Buffer
	zw2 := zlib.NewWriter(&validComp)
	_, _ = zw2.Write(validPlain)
	_ = zw2.Close()
	vc := validComp.Bytes()
	vcAddr := r.Mem.Calloc(1, uint64(len(vc)))
	if sl, ok := r.Mem.Slice(vcAddr, uint64(len(vc))); ok {
		copy(sl, vc)
	}
	r.Mem.Write64(dstLenPtr, 1024)
	rc = callTrap("uncompress", dstAddr, dstLenPtr, vcAddr, uint64(len(vc)))
	if rc != 0 {
		t.Fatalf("valid uncompress returned %d, want 0 (Z_OK)", rc)
	}
	if gotLen := r.Mem.Read64(dstLenPtr); gotLen != uint64(len(validPlain)) {
		t.Fatalf("uncompress dstLen = %d, want %d", gotLen, len(validPlain))
	}
	if gotSlice, ok := r.Mem.Slice(dstAddr, uint64(len(validPlain))); !ok || !bytes.Equal(gotSlice, validPlain) {
		t.Fatalf("uncompress output mismatch")
	}

	// 2. inflate: leftover == availIn (0 bytes consumed when stream already ended or trailing bytes present)
	// plus >512 KiB streaming backpressure verification!
	bigPlain := make([]byte, 700*1024)
	for i := range bigPlain {
		bigPlain[i] = byte((i*31 + 7) & 0xff)
	}
	var bigCompBuf bytes.Buffer
	zw3 := zlib.NewWriter(&bigCompBuf)
	_, _ = zw3.Write(bigPlain)
	_ = zw3.Close()
	trailing := []byte("TRAILING16BYTES!")
	streamIn := append(append([]byte(nil), bigCompBuf.Bytes()...), trailing...)

	inAddr := r.Mem.Calloc(1, uint64(len(streamIn)))
	if sl, ok := r.Mem.Slice(inAddr, uint64(len(streamIn))); ok {
		copy(sl, streamIn)
	}
	outChunkAddr := r.Mem.Calloc(1, 64 * 1024)
	strmAddr := r.Mem.Calloc(1, 128)
	if rc := callTrap("inflateInit_", strmAddr); rc != 0 {
		t.Fatalf("inflateInit_ = %d", rc)
	}
	r.Mem.Write64(strmAddr+0x00, inAddr)
	r.Mem.Write32(strmAddr+0x08, uint32(len(streamIn)))

	var outAccum bytes.Buffer
	for iter := 0; iter < 64; iter++ {
		r.Mem.Write64(strmAddr+0x18, outChunkAddr)
		r.Mem.Write32(strmAddr+0x20, 64*1024)
		irc := callTrap("inflate", strmAddr, 0)
		availOutLeft := r.Mem.Read32(strmAddr + 0x20)
		produced := uint64(64*1024 - availOutLeft)
		if produced > 0 {
			sl, _ := r.Mem.Slice(outChunkAddr, produced)
			outAccum.Write(sl)
		}
		if irc == 1 { // Z_STREAM_END
			break
		}
		if irc != 0 {
			t.Fatalf("inflate returned unexpected code %d at iter %d", irc, iter)
		}
	}
	if !bytes.Equal(outAccum.Bytes(), bigPlain) {
		t.Fatalf("backpressured inflate output len=%d, want %d", outAccum.Len(), len(bigPlain))
	}
	// Verify trailing bytes were NOT silently swallowed and another inflate with 0 consumption preserves avail_in!
	remBefore := r.Mem.Read32(strmAddr + 0x08)
	if int(remBefore) != len(trailing) {
		t.Fatalf("expected %d unconsumed trailing bytes after Z_STREAM_END, got %d", len(trailing), remBefore)
	}
	r.Mem.Write64(strmAddr+0x18, outChunkAddr)
	r.Mem.Write32(strmAddr+0x20, 64)
	_ = callTrap("inflate", strmAddr, 0)
	remAfter := r.Mem.Read32(strmAddr + 0x08)
	if remAfter != remBefore {
		t.Fatalf("inflate with 0 consumed bytes dropped avail_in from %d to %d", remBefore, remAfter)
	}
	// Leave an extra unclosed inflate stream to verify r.Close() cleans up zStates cleanly without hanging.
	strmLeak := r.Mem.Calloc(1, 128)
	_ = callTrap("inflateInit_", strmLeak)

	// 3. wmemcpy / wmemmove / wmemset / wmemcmp overflow & huge count rejection
	wbufA := r.Mem.Calloc(8, 4)
	wbufB := r.Mem.Calloc(8, 4)
	// Huge counts (1<<62 overflows n*4 in uint64; 1<<30 exceeds maxWCharCount / guest memory) must not panic or hang.
	_ = callTrap("wmemcpy", wbufA, wbufB, 1<<62)
	_ = callTrap("wmemmove", wbufA, wbufB, 1<<62)
	_ = callTrap("wmemset", wbufA, 0x41, 1<<62)
	_ = callTrap("wmemset", wbufA, 0x41, 1<<30)
	_ = callTrap("wmemcmp", wbufA, wbufB, 1<<62)

	// Valid 4-wchar round-trip
	_ = callTrap("wmemset", wbufA, 0x03a9, 4)
	_ = callTrap("wmemcpy", wbufB, wbufA, 4)
	if cmp := callTrap("wmemcmp", wbufA, wbufB, 4); cmp != 0 {
		t.Fatalf("wmemcmp after wmemset+wmemcpy = %d, want 0", cmp)
	}

	// 4. R2: Streaming inflate with small 4 KiB output chunks over >2 MiB payload must compact st.outBuf (bounded cap).
	var streamBuf bytes.Buffer
	zwStream := zlib.NewWriter(&streamBuf)
	streamPlain := bytes.Repeat([]byte("ABCDEFGH01234567"), 192*1024) // 3 MiB
	_, _ = zwStream.Write(streamPlain)
	_ = zwStream.Close()
	compStream := streamBuf.Bytes()

	stStream := r.Mem.Calloc(1, 128)
	if rc := callTrap("inflateInit_", stStream); rc != 0 {
		t.Fatalf("inflateInit_ (streaming) failed: %d", rc)
	}
	inStreamAddr := r.Mem.Calloc(1, uint64(len(compStream)))
	if sl, ok := r.Mem.Slice(inStreamAddr, uint64(len(compStream))); ok {
		copy(sl, compStream)
	}
	r.Mem.Write64(stStream+0x00, inStreamAddr)
	r.Mem.Write32(stStream+0x08, uint32(len(compStream)))
	smallOut := r.Mem.Calloc(1, 4096)
	var gotTotal int
	for iter := 0; iter < 5000; iter++ {
		r.Mem.Write64(stStream+0x18, smallOut)
		r.Mem.Write32(stStream+0x20, 4096)
		irc := callTrap("inflate", stStream, 0)
		produced := 4096 - int(r.Mem.Read32(stStream+0x20))
		gotTotal += produced
		if irc == 1 {
			break
		}
		if irc != 0 {
			t.Fatalf("streaming inflate failed with %d at iter %d", irc, iter)
		}
	}
	if gotTotal != len(streamPlain) {
		t.Fatalf("streaming inflate total=%d, want %d", gotTotal, len(streamPlain))
	}
	_ = callTrap("inflateEnd", stStream)
}
