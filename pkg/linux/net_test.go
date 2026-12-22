package linux

import (
	"bytes"
	"encoding/binary"
	"net"
	"strings"
	"fmt"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

// buildTinyAMD64SocketELF synthesizes a minimal static 64-bit x86_64 Linux ELF binary
// that opens a TCP socket (sys_socket=41), connects to 127.0.0.1:port (sys_connect=42),
// sends "PING64" (sys_write=1), reads the reply into stack buffer (sys_read=0),
// writes the reply to stdout (sys_write=1), and exits cleanly with 0 (sys_exit=60).
func buildTinyAMD64SocketELF(port int) []byte {
	const loadAddr = 0x400000
	const codeOff = 0x100
	var code bytes.Buffer

	// sub rsp, 128
	code.Write([]byte{0x48, 0x81, 0xec, 0x80, 0x00, 0x00, 0x00})
	// socket(AF_INET=2, SOCK_STREAM=1, 0) -> rax = fd, save in r12
	code.Write([]byte{
		0xb8, 41, 0, 0, 0, // mov eax, 41
		0xbf, 2, 0, 0, 0, // mov edi, 2
		0xbe, 1, 0, 0, 0, // mov esi, 1
		0x31, 0xd2, // xor edx, edx
		0x0f, 0x05, // syscall
		0x49, 0x89, 0xc4, // mov r12, rax
	})
	// Build sockaddr_in at [rsp]: family=2, port=htons(port), ip=127.0.0.1
	var sa [8]byte
	binary.LittleEndian.PutUint16(sa[0:2], 2)
	binary.BigEndian.PutUint16(sa[2:4], uint16(port))
	copy(sa[4:8], []byte{127, 0, 0, 1})
	code.Write([]byte{0x48, 0xb8})
	code.Write(sa[:])
	code.Write([]byte{
		0x48, 0x89, 0x04, 0x24, // mov [rsp], rax
		0x48, 0xc7, 0x44, 0x24, 0x08, 0, 0, 0, 0, // mov qword [rsp+8], 0
	})
	// connect(r12, rsp, 16)
	code.Write([]byte{
		0xb8, 42, 0, 0, 0, // mov eax, 42
		0x4c, 0x89, 0xe7, // mov rdi, r12
		0x48, 0x89, 0xe6, // mov rsi, rsp
		0xba, 16, 0, 0, 0, // mov edx, 16
		0x0f, 0x05, // syscall
	})
	// Write "PING64" at [rsp+16] and sys_write(r12, rsp+16, 6)
	var msg [8]byte
	copy(msg[:], "PING64")
	code.Write([]byte{0x48, 0xb8})
	code.Write(msg[:])
	code.Write([]byte{
		0x48, 0x89, 0x44, 0x24, 0x10, // mov [rsp+16], rax
		0xb8, 1, 0, 0, 0, // mov eax, 1 (write)
		0x4c, 0x89, 0xe7, // mov rdi, r12
		0x48, 0x8d, 0x74, 0x24, 0x10, // lea rsi, [rsp+16]
		0xba, 6, 0, 0, 0, // mov edx, 6
		0x0f, 0x05, // syscall
	})
	// n = sys_read(r12, rsp+32, 64)
	code.Write([]byte{
		0x31, 0xc0, // xor eax, eax (read=0)
		0x4c, 0x89, 0xe7, // mov rdi, r12
		0x48, 0x8d, 0x74, 0x24, 0x20, // lea rsi, [rsp+32]
		0xba, 64, 0, 0, 0, // mov edx, 64
		0x0f, 0x05, // syscall
	})
	// sys_write(1, rsp+32, rax)
	code.Write([]byte{
		0x48, 0x89, 0xc2, // mov rdx, rax
		0xb8, 1, 0, 0, 0, // mov eax, 1
		0xbf, 1, 0, 0, 0, // mov edi, 1
		0x48, 0x8d, 0x74, 0x24, 0x20, // lea rsi, [rsp+32]
		0x0f, 0x05, // syscall
	})
	// sys_exit(0)
	code.Write([]byte{
		0xb8, 60, 0, 0, 0,
		0x31, 0xff,
		0x0f, 0x05,
	})

	elf := make([]byte, codeOff+code.Len())
	copy(elf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	elf[4] = 2 // ELFCLASS64
	elf[5] = 1 // ELFDATA2LSB
	elf[6] = 1 // EV_CURRENT
	binary.LittleEndian.PutUint16(elf[16:18], 2)  // ET_EXEC
	binary.LittleEndian.PutUint16(elf[18:20], 62) // EM_X86_64
	binary.LittleEndian.PutUint32(elf[20:24], 1)
	binary.LittleEndian.PutUint64(elf[24:32], loadAddr+codeOff) // e_entry
	binary.LittleEndian.PutUint64(elf[32:40], 64)               // e_phoff
	binary.LittleEndian.PutUint16(elf[52:54], 64)               // e_ehsize
	binary.LittleEndian.PutUint16(elf[54:56], 56)               // e_phentsize
	binary.LittleEndian.PutUint16(elf[56:58], 1)                // e_phnum

	ph := elf[64:120]
	binary.LittleEndian.PutUint32(ph[0:4], 1) // PT_LOAD
	binary.LittleEndian.PutUint32(ph[4:8], 7) // PF_R|PF_W|PF_X
	binary.LittleEndian.PutUint64(ph[8:16], 0)
	binary.LittleEndian.PutUint64(ph[16:24], loadAddr)
	binary.LittleEndian.PutUint64(ph[24:32], loadAddr)
	binary.LittleEndian.PutUint64(ph[32:40], uint64(len(elf)))
	binary.LittleEndian.PutUint64(ph[40:48], uint64(len(elf)))
	binary.LittleEndian.PutUint64(ph[48:56], 0x1000)

	copy(elf[codeOff:], code.Bytes())
	return elf
}

func TestLinuxAMD64SocketAndRestartWithArgs(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 64)
				n, _ := conn.Read(buf)
				if n > 0 {
					_, _ = conn.Write([]byte("ELF_NET_OK:" + string(buf[:n])))
				}
			}(c)
		}
	}()

	elfBytes := buildTinyAMD64SocketELF(port)
	rt, err := NewRuntime(elfBytes, "netclient", []string{"netclient"}, nil)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	if err := rt.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	ui := rt.ExportUI()
	if !ui.Exited || ui.ExitCode != 0 {
		t.Fatalf("unexpected exit: exited=%v code=%d", ui.Exited, ui.ExitCode)
	}
	if !strings.Contains(ui.Stdout, "ELF_NET_OK:PING64") {
		t.Fatalf("expected stdout 'ELF_NET_OK:PING64', got %q", ui.Stdout)
	}

	// Verify RestartWithArgs re-runs cleanly with new CLI argv
	rt2, err := rt.RestartWithArgs([]string{"--mode=tailnet"}, "")
	if err != nil {
		t.Fatalf("RestartWithArgs: %v", err)
	}
	ui2 := rt2.ExportUI()
	if len(ui2.Args) != 2 || ui2.Args[1] != "--mode=tailnet" || !strings.Contains(ui2.Stdout, "ELF_NET_OK:PING64") {
		t.Fatalf("RestartWithArgs unexpected output: args=%v stdout=%q", ui2.Args, ui2.Stdout)
	}
}

func TestLinuxGetAddrInfoFreeAndDNSCap(t *testing.T) {
	elfBytes := buildTinyAMD64SocketELF(8080)
	rt, err := NewRuntime(elfBytes, "dnstest", []string{"dnstest"}, nil)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}

	// 1. Bounded DNS cache (<= 1024 entries)
	for i := 0; i < 1500; i++ {
		host := fmt.Sprintf("host-%d.example.invalid", i)
		ip := rt.hostToIPv4(host)
		if ip == 0 {
			t.Fatalf("unexpected zero ip for %s", host)
		}
	}
	rt.mu.Lock()
	hLen, ipLen := len(rt.dnsHostIP), len(rt.dnsIPHost)
	rt.mu.Unlock()
	if hLen > 1024 || ipLen > 1024 || hLen != ipLen {
		t.Fatalf("DNS cache exceeded cap or drifted: dnsHostIP=%d dnsIPHost=%d", hLen, ipLen)
	}

	// 2. getaddrinfo + freeaddrinfo reclaims guest heap blocks without leak
	nodePtr := rt.Mem.Calloc(1, 32)
	rt.Mem.WriteBytes(nodePtr, []byte("api.example.invalid\x00"))
	servPtr := rt.Mem.Calloc(1, 16)
	rt.Mem.WriteBytes(servPtr, []byte("https\x00"))
	resPtr := rt.Mem.Calloc(1, 8)

	callLibc := func(name string, a0, a1, a2, a3 uint64) uint64 {
		rt.CPU.Push(64, 0x400100)
		rt.CPU.Reg[x86.RDI] = a0
		rt.CPU.Reg[x86.RSI] = a1
		rt.CPU.Reg[x86.RDX] = a2
		rt.CPU.Reg[x86.RCX] = a3
		if !rt.handleNetLibcSym(rt.CPU, name) {
			t.Fatalf("handleNetLibcSym(%s) not handled", name)
		}
		return rt.CPU.Reg[x86.RAX]
	}

	if rc := callLibc("getaddrinfo", nodePtr, servPtr, 0, resPtr); rc != 0 {
		t.Fatalf("getaddrinfo returned %d", rc)
	}
	firstAI := rt.Mem.Read64(resPtr)
	if firstAI == 0 {
		t.Fatal("getaddrinfo wrote nil addrinfo")
	}
	callLibc("freeaddrinfo", firstAI, 0, 0, 0)

	// Subsequent getaddrinfo allocations must reuse freed blocks rather than growing monotonically
	seenReuse := false
	for i := 0; i < 64; i++ {
		if rc := callLibc("getaddrinfo", nodePtr, servPtr, 0, resPtr); rc != 0 {
			t.Fatalf("getaddrinfo iter %d returned %d", i, rc)
		}
		ai := rt.Mem.Read64(resPtr)
		if ai == firstAI {
			seenReuse = true
		}
		callLibc("freeaddrinfo", ai, 0, 0, 0)
	}
	if !seenReuse {
		t.Fatal("expected freeaddrinfo to return addrinfo blocks to the guest allocator free list")
	}
}

func TestV063LinuxDNSFIFOEvictionAndRFC2544Wraparound(t *testing.T) {
	elfBytes := buildTinyAMD64SocketELF(8080)
	rt, err := NewRuntime(elfBytes, "dnsfifo", []string{"dnsfifo"}, nil)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}

	// Insert exactly 1024 hosts: host-0 is oldest, host-1023 is newest.
	ips := make([]uint32, 1025)
	for i := 0; i < 1024; i++ {
		ips[i] = rt.hostToIPv4(fmt.Sprintf("fifo-%d.example.invalid", i))
	}
	// Inserting host-1024 MUST deterministically evict fifo-0 (FIFO) while preserving ALL of fifo-1..fifo-1023!
	ips[1024] = rt.hostToIPv4("fifo-1024.example.invalid")

	rt.mu.Lock()
	_, hasZero := rt.dnsHostIP["fifo-0.example.invalid"]
	rt.mu.Unlock()
	if hasZero {
		t.Fatal("expected oldest entry fifo-0.example.invalid to be evicted first (FIFO)")
	}
	for i := 1; i <= 1024; i++ {
		wantHost := fmt.Sprintf("fifo-%d.example.invalid", i)
		if got := rt.ipv4ToHost(ips[i]); got != wantHost {
			t.Fatalf("recent entry %s lost or corrupted after FIFO eviction: ipv4ToHost(0x%x) = %q", wantHost, ips[i], got)
		}
	}

	// Force nextSynthIP near 198.19.255.254 upper boundary and verify wraparound stays inside 198.18.0.0/15 without colliding!
	rt.mu.Lock()
	rt.nextSynthIP = 0xC613FFFD
	rt.mu.Unlock()
	for i := 0; i < 8; i++ {
		h := fmt.Sprintf("wrap-%d.example.invalid", i)
		ip := rt.hostToIPv4(h)
		if ip < 0xC6120001 || ip > 0xC613FFFE {
			t.Fatalf("synthetic IP 0x%x escaped RFC 2544 198.18.0.0/15 range", ip)
		}
		if got := rt.ipv4ToHost(ip); got != h {
			t.Fatalf("wrapped IP 0x%x collided: got %q, want %q", ip, got, h)
		}
	}
}
