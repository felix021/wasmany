package x86

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestCPU64FibonacciAndSSE2(t *testing.T) {
	m := mem.New()
	c := New(m, true)

	// Hand-assembled x86_64 iterative Fibonacci: fib(rdi) -> rax
	//   xor eax, eax       (31 C0)
	//   mov edx, 1         (BA 01 00 00 00)
	//   test rdi, rdi      (48 85 FF)
	//   jz done            (74 0E)
	// loop:
	//   lea rcx, [rax+rdx] (48 8D 0C 10)
	//   mov rax, rdx       (48 89 D0)
	//   mov rdx, rcx       (48 89 CA)
	//   sub rdi, 1         (48 83 EF 01)
	//   jnz loop           (75 F1)
	// done:
	//   ret                (C3)
	code := []byte{
		0x31, 0xC0,
		0xBA, 0x01, 0x00, 0x00, 0x00,
		0x48, 0x85, 0xFF,
		0x74, 0x0E,
		0x48, 0x8D, 0x0C, 0x10,
		0x48, 0x89, 0xD0,
		0x48, 0x89, 0xCA,
		0x48, 0x83, 0xEF, 0x01,
		0x75, 0xF1,
		0xC3,
	}
	fnAddr := uint64(0x400000)
	buf := make([]byte, 4096)
	copy(buf, code)
	m.Map(fnAddr, buf, "code")

	got, err := c.CallGuest64(fnAddr, 20)
	if err != nil {
		t.Fatalf("CallGuest64 fib(20) failed: %v", err)
	}
	if got != 6765 {
		t.Fatalf("expected fib(20)=6765, got %d", got)
	}

	// Test SSE2 ADDSD + MULSD + CVTTSD2SI: int64((3.5 + 2.5) * 7.0) == 42
	sseCode := []byte{
		0xF2, 0x0F, 0x58, 0xC1, // addsd xmm0, xmm1
		0xF2, 0x0F, 0x59, 0xC2, // mulsd xmm0, xmm2
		0xF2, 0x48, 0x0F, 0x2C, 0xC0, // cvttsd2si rax, xmm0
		0xC3,
	}
	copy(buf[256:], sseCode)
	c.XMMSetF64(0, 0, 3.5)
	c.XMMSetF64(1, 0, 2.5)
	c.XMMSetF64(2, 0, 7.0)
	gotSSE, err := c.CallGuest64(fnAddr + 256)
	if err != nil {
		t.Fatalf("SSE2 test failed: %v", err)
	}
	if gotSSE != 42 {
		t.Fatalf("expected SSE2 result 42, got %d", gotSSE)
	}
}

func TestCPU32StdcallAndX87(t *testing.T) {
	m := mem.New32()
	c := New(m, false)

	// 32-bit stdcall function taking 2 uint32 args ([esp+4], [esp+8]), returning a*b + 10, ret 8 (C2 08 00)
	code32 := []byte{
		0x8B, 0x44, 0x24, 0x04, // mov eax, [esp+4]
		0x0F, 0xAF, 0x44, 0x24, 0x08, // imul eax, [esp+8]
		0x83, 0xC0, 0x0A, // add eax, 10
		0xC2, 0x08, 0x00, // ret 8
	}
	buf := make([]byte, 4096)
	copy(buf, code32)
	m.Map(0x00401000, buf, "code32")

	res, err := c.CallStdcall32(0x00401000, 6, 7)
	if err != nil {
		t.Fatalf("CallStdcall32 failed: %v", err)
	}
	if res != 52 {
		t.Fatalf("expected 6*7+10=52, got %d", res)
	}

	// Test x87 FPU: FLDPI, FLD1, FADDP -> pi + 1.0 stored to [0x20001000]
	fpuCode := []byte{
		0xD9, 0xEB, // fldpi
		0xD9, 0xE8, // fld1
		0xDE, 0xC1, // faddp st(1), st(0)
		0xDD, 0x1D, 0x00, 0x10, 0x00, 0x20, // fstp qword ptr [0x20001000]
		0x31, 0xC0, // xor eax, eax
		0xC3,
	}
	copy(buf[256:], fpuCode)
	if _, err := c.CallStdcall32(0x00401100); err != nil {
		t.Fatalf("x87 FPU call failed: %v", err)
	}
	gotF64 := m.ReadF64(0x20001000)
	if math.Abs(gotF64-(math.Pi+1.0)) > 1e-9 {
		t.Fatalf("expected pi+1=%v, got %v", math.Pi+1.0, gotF64)
	}
}
