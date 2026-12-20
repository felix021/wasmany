// Package elf64 reads AArch64 program headers shared by the mobile loaders.
package elf64

import (
	"debug/elf"
	"encoding/binary"
	"fmt"
)

type Program struct {
	Type   elf.ProgType
	Flags  elf.ProgFlag
	Off    uint64
	Vaddr  uint64
	Paddr  uint64
	Filesz uint64
	Memsz  uint64
	Align  uint64
}

// Headers uses the program table only. Stripped libraries may omit sections.
func Headers(data []byte) ([]Program, error) {
	if len(data) < 64 {
		return nil, fmt.Errorf("file too short (%d bytes)", len(data))
	}
	if data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
		return nil, fmt.Errorf("invalid ELF magic")
	}
	if elf.Class(data[4]) != elf.ELFCLASS64 {
		return nil, fmt.Errorf("not ELFCLASS64 (class=%d)", data[4])
	}
	if elf.Data(data[5]) != elf.ELFDATA2LSB {
		return nil, fmt.Errorf("not little-endian ELF (data=%d)", data[5])
	}
	machine := elf.Machine(binary.LittleEndian.Uint16(data[18:20]))
	if machine != elf.EM_AARCH64 {
		return nil, fmt.Errorf("not AArch64 (machine=%v)", machine)
	}
	phoff := binary.LittleEndian.Uint64(data[32:40])
	phentsize := uint64(binary.LittleEndian.Uint16(data[54:56]))
	phnum := uint64(binary.LittleEndian.Uint16(data[56:58]))
	if phentsize < 56 || phnum == 0 || phoff > uint64(len(data)) || phnum*phentsize > uint64(len(data))-phoff {
		return nil, fmt.Errorf("invalid ELF program header table (phoff=0x%x phentsize=%d phnum=%d)", phoff, phentsize, phnum)
	}
	progs := make([]Program, 0, phnum)
	for i := uint64(0); i < phnum; i++ {
		off := phoff + i*phentsize
		progs = append(progs, Program{
			Type:   elf.ProgType(binary.LittleEndian.Uint32(data[off : off+4])),
			Flags:  elf.ProgFlag(binary.LittleEndian.Uint32(data[off+4 : off+8])),
			Off:    binary.LittleEndian.Uint64(data[off+8 : off+16]),
			Vaddr:  binary.LittleEndian.Uint64(data[off+16 : off+24]),
			Paddr:  binary.LittleEndian.Uint64(data[off+24 : off+32]),
			Filesz: binary.LittleEndian.Uint64(data[off+32 : off+40]),
			Memsz:  binary.LittleEndian.Uint64(data[off+40 : off+48]),
			Align:  binary.LittleEndian.Uint64(data[off+48 : off+56]),
		})
	}
	return progs, nil
}
