package vbox

import (
	"encoding/binary"
	"os"
	"testing"
)

func TestVBoxXMLAndDynamicVDIConversion(t *testing.T) {
	vboxXML := []byte(`<?xml version="1.0"?>
<VirtualBox xmlns="http://www.virtualbox.org/" version="1.19-linux">
  <Machine uuid="{d2b5b2a0-1234-4567-89ab-cdef01234567}" name="TinyCore-GUI-Live" OSType="Linux26">
    <MediaRegistry>
      <DVDImages>
        <Image uuid="{11111111-2222-3333-4444-555555555555}" location="TinyCore-current.iso"/>
      </DVDImages>
    </MediaRegistry>
    <Hardware>
      <CPU count="1"/>
      <Memory RAMSize="256"/>
      <Display VRAMSize="16"/>
    </Hardware>
  </Machine>
</VirtualBox>`)

	if !IsVirtualBoxArtifact("TinyCore.vbox", vboxXML) {
		t.Fatalf("expected .vbox XML to be detected")
	}
	info, err := InspectAppliance("TinyCore.vbox", vboxXML)
	if err != nil {
		t.Fatalf("InspectAppliance(.vbox): %v", err)
	}
	if info.Name != "TinyCore-GUI-Live" || info.RAMMB != 256 || len(info.AttachedMedia) != 1 {
		t.Fatalf("unexpected .vbox info: %+v", info)
	}

	blockSz := uint32(1024 * 1024)
	offBlocks := uint32(0x200)
	offData := uint32(0x400)
	vdi := make([]byte, int(offData)+int(blockSz))
	copy(vdi[0:], []byte("<<< Oracle VM VirtualBox Disk Image >>>\n"))
	binary.LittleEndian.PutUint32(vdi[0x40:0x44], vdiSignature)
	binary.LittleEndian.PutUint32(vdi[0x44:0x48], 0x00010001)
	binary.LittleEndian.PutUint32(vdi[0x4C:0x50], vdiDynamic)
	binary.LittleEndian.PutUint32(vdi[0x154:0x158], offBlocks)
	binary.LittleEndian.PutUint32(vdi[0x158:0x15C], offData)
	binary.LittleEndian.PutUint64(vdi[0x170:0x178], uint64(2*blockSz))
	binary.LittleEndian.PutUint32(vdi[0x178:0x17C], blockSz)
	binary.LittleEndian.PutUint32(vdi[0x180:0x184], 2)
	binary.LittleEndian.PutUint32(vdi[0x184:0x188], 1)
	binary.LittleEndian.PutUint32(vdi[offBlocks:offBlocks+4], 0)
	binary.LittleEndian.PutUint32(vdi[offBlocks+4:offBlocks+8], 0xFFFFFFFF)
	vdi[offData+510] = 0x55
	vdi[offData+511] = 0xAA

	vdiInfo, err := InspectAppliance("boot.vdi", vdi)
	if err != nil {
		t.Fatalf("InspectAppliance(.vdi): %v", err)
	}
	if !vdiInfo.BootableX86 || vdiInfo.VirtualSize != int64(2*blockSz) {
		t.Fatalf("unexpected .vdi info: %+v", vdiInfo)
	}
	rawDisk, err := ConvertVDIToRaw(vdi, 8<<20)
	if err != nil {
		t.Fatalf("ConvertVDIToRaw: %v", err)
	}
	if len(rawDisk) != int(2*blockSz) || rawDisk[510] != 0x55 || rawDisk[511] != 0xAA {
		t.Fatalf("invalid raw disk conversion")
	}
}

func TestTinyCoreGraphicalLiveCDISO(t *testing.T) {
	isoPath := "/tmp/test_apps/vbox/TinyCore-current.iso"
	data, err := os.ReadFile(isoPath)
	if err != nil {
		synth := make([]byte, 20*2048)
		synth[0x8000] = 1
		copy(synth[0x8001:], "CD001")
		copy(synth[0x8000+40:], "TINYCORE_HERMETIC               ")
		binary.LittleEndian.PutUint32(synth[0x8000+80:], 20)
		synth[0x8800] = 0
		copy(synth[0x8801:], "CD001")
		copy(synth[0x8807:], "EL TORITO SPECIFICATION")
		binary.LittleEndian.PutUint32(synth[0x8847:], 18)
		synth[18*2048] = 0x01
		synth[18*2048+32] = 0x88
		info, err := InspectAppliance("TinyCore-synth.iso", synth)
		if err != nil || !info.BootableX86 {
			t.Fatalf("synthetic El Torito ISO failed: info=%+v err=%v", info, err)
		}
		return
	}

	info, err := InspectAppliance("TinyCore-current.iso", data)
	if err != nil {
		t.Fatalf("InspectAppliance(TinyCore-current.iso): %v", err)
	}
	t.Logf("[TinyCore LiveCD] name=%q os=%q size=%dMB bootable=%v bootCatalogLBA=%d hasGUI=%v media=%v",
		info.Name, info.OSType, info.ImageSize/(1024*1024), info.BootableX86, info.BootCatalog, info.HasGUIExt, info.AttachedMedia)
	if !info.BootableX86 || !info.HasGUIExt {
		t.Fatalf("expected TinyCore-current.iso to be x86 bootable with GUI X11/FLWM extensions: %+v", info)
	}
}
