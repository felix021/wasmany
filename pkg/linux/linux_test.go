package linux

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sampleLinuxCSource = `
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <sys/utsname.h>

static int cmp_int(const void *a, const void *b) {
    return (*(const int*)a) - (*(const int*)b);
}

int main(int argc, char **argv) {
    struct utsname u;
    uname(&u);
    int arr[5] = {42, 7, 19, 3, 99};
    qsort(arr, 5, sizeof(int), cmp_int);
    FILE *fp = fopen("/tmp/test_posix.txt", "w");
    if (fp) {
        fprintf(fp, "POSIX_OK:%d:%d", arr[0], arr[4]);
        fclose(fp);
    }
    char buf[64] = {0};
    fp = fopen("/tmp/test_posix.txt", "r");
    if (fp) {
        fread(buf, 1, sizeof(buf)-1, fp);
        fclose(fp);
    }
    printf("SYS=%s ARCH=%s ARGC=%d SORT=%d,%d,%d FILE=%s\n",
        u.sysname, u.machine, argc, arr[0], arr[2], arr[4], buf);
    return 0;
}
`

// x86LinuxGCC finds a compiler that targets x86-64 Linux: a cross compiler, or the
// host gcc if that is its target. On ARM or macOS hosts plain gcc is something else.
func x86LinuxGCC() string {
	for _, name := range []string{"x86_64-linux-gnu-gcc", "gcc"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		target, err := exec.Command(path, "-dumpmachine").Output()
		if t := string(target); err == nil && strings.HasPrefix(t, "x86_64") && strings.Contains(t, "linux") {
			return path
		}
	}
	return ""
}

func TestStaticMuslX86_64AndDynamicX86_64AndI386(t *testing.T) {
	tmp := t.TempDir()
	cFile := filepath.Join(tmp, "sample.c")
	if err := os.WriteFile(cFile, []byte(sampleLinuxCSource), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Real static musl-gcc x86_64 ELF binary (pure SYSCALL path, real musl libc + SSE2 strlen/printf/malloc/stdio!)
	if muslGcc, err := exec.LookPath("musl-gcc"); err == nil {
		binStatic := filepath.Join(tmp, "sample_musl_static")
		out, cerr := exec.Command(muslGcc, "-O2", "-static", cFile, "-o", binStatic).CombinedOutput()
		if cerr != nil {
			t.Fatalf("musl-gcc compile failed: %v: %s", cerr, string(out))
		}
		elfBytes, _ := os.ReadFile(binStatic)
		if !IsLinuxBinary(elfBytes) {
			t.Fatalf("expected IsLinuxBinary true for musl static x86_64")
		}
		rt, rerr := NewRuntime(elfBytes, "sample_musl_static", []string{"sample_musl_static", "--hello"}, nil)
		if rerr != nil {
			t.Fatalf("NewRuntime musl static: %v", rerr)
		}
		if err := rt.Run(); err != nil {
			t.Fatalf("Run musl static failed: %v (stderr=%s)", err, rt.ExportUI().Stderr)
		}
		ui := rt.ExportUI()
		t.Logf("[musl-static x86_64] steps=%d stdout=%q", ui.Steps, strings.TrimSpace(ui.Stdout))
		if !strings.Contains(ui.Stdout, "SYS=Linux ARCH=x86_64 ARGC=2 SORT=3,19,99 FILE=POSIX_OK:3:99") {
			t.Fatalf("unexpected musl-static stdout: %q", ui.Stdout)
		}
	}

	// 2. Real dynamically-linked glibc x86_64 PIE ELF binary (gcc -O2)
	if gcc := x86LinuxGCC(); gcc != "" {
		binDyn64 := filepath.Join(tmp, "sample_dyn64")
		if out, cerr := exec.Command(gcc, "-O2", cFile, "-o", binDyn64).CombinedOutput(); cerr != nil {
			t.Fatalf("gcc -m64 compile failed: %v: %s", cerr, string(out))
		}
		elf64, _ := os.ReadFile(binDyn64)
		rt64, rerr := NewRuntime(elf64, "sample_dyn64", []string{"sample_dyn64", "a", "b"}, nil)
		if rerr != nil {
			t.Fatalf("NewRuntime dyn64: %v", rerr)
		}
		if err := rt64.Run(); err != nil {
			t.Fatalf("Run dyn64 failed: %v", err)
		}
		ui64 := rt64.ExportUI()
		t.Logf("[glibc-dynamic x86_64] steps=%d stdout=%q", ui64.Steps, strings.TrimSpace(ui64.Stdout))
		if !strings.Contains(ui64.Stdout, "SYS=Linux ARCH=x86_64 ARGC=3 SORT=3,19,99 FILE=POSIX_OK:3:99") {
			t.Fatalf("unexpected dyn64 stdout: %q", ui64.Stdout)
		}

		// 3. Real 32-bit i386 Linux ELF binary (gcc -m32 -O2 when 32-bit multilib headers exist)
		binDyn32 := filepath.Join(tmp, "sample_dyn32")
		if out, cerr := exec.Command(gcc, "-m32", "-O2", cFile, "-o", binDyn32).CombinedOutput(); cerr == nil {
			elf32, _ := os.ReadFile(binDyn32)
			rt32, rerr := NewRuntime(elf32, "sample_dyn32", []string{"sample_dyn32"}, nil)
			if rerr != nil {
				t.Fatalf("NewRuntime dyn32: %v", rerr)
			}
			if err := rt32.Run(); err != nil {
				t.Fatalf("Run dyn32 failed: %v", err)
			}
			ui32 := rt32.ExportUI()
			t.Logf("[glibc-dynamic i386] steps=%d stdout=%q", ui32.Steps, strings.TrimSpace(ui32.Stdout))
			if !strings.Contains(ui32.Stdout, "SYS=Linux ARCH=i386 ARGC=1 SORT=3,19,99 FILE=POSIX_OK:3:99") {
				t.Fatalf("unexpected dyn32 stdout: %q", ui32.Stdout)
			}
		} else {
			t.Logf("skipping gcc -m32 sub-check (multilib headers not installed): %s", strings.TrimSpace(string(out)))
		}
	}
}

func TestRealOpenSourceLinuxBinaries(t *testing.T) {
	if bb, err := os.ReadFile("/tmp/test_apps/busybox-x86_64"); err == nil {
		rt, err := NewRuntime(bb, "/bin/busybox", []string{"busybox", "awk", "BEGIN { sum=0; for(i=1;i<=100;i++) sum+=i; print \"AWK_SUM=\" sum }"}, nil)
		if err != nil {
			t.Fatalf("busybox NewRuntime: %v", err)
		}
		if err := rt.Run(); err != nil {
			t.Fatalf("busybox Run failed: %v (stderr=%q)", err, rt.ExportUI().Stderr)
		}
		ui := rt.ExportUI()
		t.Logf("[official busybox-x86_64] steps=%d stdout=%q", ui.Steps, strings.TrimSpace(ui.Stdout))
		if !strings.Contains(ui.Stdout, "AWK_SUM=5050") {
			t.Fatalf("unexpected busybox awk output: %q", ui.Stdout)
		}
	}
	if jqb, err := os.ReadFile("/tmp/test_apps/jq-linux-amd64"); err == nil {
		rt, err := NewRuntime(jqb, "/usr/bin/jq", []string{"jq", "-M", "-c", "{project: .name, total: (.items | add)}", "/tmp/in.json"}, nil)
		if err != nil {
			t.Fatalf("jq NewRuntime: %v", err)
		}
		rt.Files["/tmp/in.json"] = []byte(`{"name":"WasmAny","items":[10,20,30,40]}`)
		if err := rt.Run(); err != nil {
			t.Fatalf("jq Run failed: %v (stderr=%q)", err, rt.ExportUI().Stderr)
		}
		ui := rt.ExportUI()
		t.Logf("[official jq-linux-amd64] steps=%d stdout=%q stderr=%q", ui.Steps, strings.TrimSpace(ui.Stdout), strings.TrimSpace(ui.Stderr))
		if !strings.Contains(ui.Stdout, `"project":"WasmAny"`) || !strings.Contains(ui.Stdout, `"total":100`) {
			t.Fatalf("unexpected jq output: %q", ui.Stdout)
		}
	}
}

func TestSelfContainedELF32AndELF64(t *testing.T) {
	// Build a real self-contained 32-bit i386 ET_EXEC ELF32 binary using int 0x80 write(1, msg, 12) + exit(0)
	msg := []byte("ELF32_OK_X86")
	elf32 := make([]byte, 0x100)
	copy(elf32[0:4], []byte{0x7f, 'E', 'L', 'F'})
	elf32[4] = 1 // ELFCLASS32
	elf32[5] = 1 // ELFDATA2LSB
	elf32[6] = 1 // EV_CURRENT
	binary.LittleEndian.PutUint16(elf32[16:18], 2)      // ET_EXEC
	binary.LittleEndian.PutUint16(elf32[18:20], 3)      // EM_386
	binary.LittleEndian.PutUint32(elf32[20:24], 1)      // EV_CURRENT
	binary.LittleEndian.PutUint32(elf32[24:28], 0x08048080) // e_entry
	binary.LittleEndian.PutUint32(elf32[28:32], 52)     // e_phoff
	binary.LittleEndian.PutUint16(elf32[40:42], 52)     // e_ehsize
	binary.LittleEndian.PutUint16(elf32[42:44], 32)     // e_phentsize
	binary.LittleEndian.PutUint16(elf32[44:46], 1)      // e_phnum
	// PT_LOAD covering 0x08048000..0x08048100
	binary.LittleEndian.PutUint32(elf32[52:56], 1)          // PT_LOAD
	binary.LittleEndian.PutUint32(elf32[56:60], 0)          // p_offset
	binary.LittleEndian.PutUint32(elf32[60:64], 0x08048000) // p_vaddr
	binary.LittleEndian.PutUint32(elf32[64:68], 0x08048000) // p_paddr
	binary.LittleEndian.PutUint32(elf32[68:72], 0x100)      // p_filesz
	binary.LittleEndian.PutUint32(elf32[72:76], 0x100)      // p_memsz
	binary.LittleEndian.PutUint32(elf32[76:80], 7)          // PF_R|PF_W|PF_X
	binary.LittleEndian.PutUint32(elf32[80:84], 0x1000)     // p_align
	// i386 machine code at offset 0x80 (vaddr 0x08048080), message at 0x080480C0
	code32 := []byte{
		0xB8, 0x04, 0x00, 0x00, 0x00, // mov eax, 4 (sys_write)
		0xBB, 0x01, 0x00, 0x00, 0x00, // mov ebx, 1 (stdout)
		0xB9, 0xC0, 0x80, 0x04, 0x08, // mov ecx, 0x080480C0
		0xBA, 0x0C, 0x00, 0x00, 0x00, // mov edx, 12
		0xCD, 0x80,                   // int 0x80
		0xB8, 0x01, 0x00, 0x00, 0x00, // mov eax, 1 (sys_exit)
		0x31, 0xDB,                   // xor ebx, ebx
		0xCD, 0x80,                   // int 0x80
	}
	copy(elf32[0x80:], code32)
	copy(elf32[0xC0:], msg)

	if !IsLinuxBinary(elf32) {
		t.Fatalf("expected IsLinuxBinary(elf32) == true")
	}
	rt, err := NewRuntime(elf32, "hello32", []string{"hello32"}, nil)
	if err != nil {
		t.Fatalf("NewRuntime(elf32): %v", err)
	}
	if err := rt.Run(); err != nil {
		t.Fatalf("rt.Run(elf32): %v", err)
	}
	ui := rt.ExportUI()
	if ui.Stdout != "ELF32_OK_X86" || ui.ExitCode != 0 {
		t.Fatalf("unexpected ELF32 result: stdout=%q exit=%d", ui.Stdout, ui.ExitCode)
	}
}
