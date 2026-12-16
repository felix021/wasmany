package vbox

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

const (
	vdiSignature = 0xBEDA107F
	vdiDynamic   = 1
	vdiFixed     = 2
)

// ApplianceInfo summarizes a parsed VirtualBox machine (.vbox), OVF/OVA appliance (.ova/.ovf),
// VirtualBox Disk Image (.vdi), or bootable El Torito ISO9660 LiveCD (.iso).
type ApplianceInfo struct {
	Kind          string   `json:"kind"` // "vbox" | "ova" | "vdi" | "iso"
	Name          string   `json:"name"`
	OSType        string   `json:"osType"`
	RAMMB         int      `json:"ramMB"`
	VRAMMB        int      `json:"vramMB"`
	CPUCount      int      `json:"cpuCount"`
	DiskFormat    string   `json:"diskFormat,omitempty"`
	VirtualSize   int64    `json:"virtualSize,omitempty"`
	ImageSize     int64    `json:"imageSize"`
	BootableX86   bool     `json:"bootableX86"`
	BootCatalog   uint32   `json:"bootCatalogLBA,omitempty"`
	VolumeID      string   `json:"volumeId,omitempty"`
	HasGUIExt     bool     `json:"hasGuiExtensions,omitempty"`
	AttachedMedia []string `json:"attachedMedia,omitempty"`
	Notes         string   `json:"notes,omitempty"`
}

// IsVirtualBoxArtifact reports whether name/data represents a VirtualBox .vbox, .ova/.ovf, .vdi, or bootable x86 .iso.
func IsVirtualBoxArtifact(name string, data []byte) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if IsVDI(data) || IsISO9660(data) || isVBoxXML(data) {
		return true
	}
	if strings.HasSuffix(lower, ".vbox") || strings.HasSuffix(lower, ".ova") || strings.HasSuffix(lower, ".ovf") || strings.HasSuffix(lower, ".vdi") {
		return true
	}
	if isOVATAR(data) {
		return true
	}
	return false
}

// IsVDI checks the Oracle VM VirtualBox Disk Image signature (0xBEDA107F at offset 0x40).
func IsVDI(data []byte) bool {
	if len(data) < 0x200 {
		return false
	}
	sig := binary.LittleEndian.Uint32(data[0x40:0x44])
	return sig == vdiSignature
}

// IsISO9660 checks the ISO9660 Primary Volume Descriptor magic ("CD001" at sector 16, offset 0x8001).
func IsISO9660(data []byte) bool {
	if len(data) < 0x8800 {
		return false
	}
	return string(data[0x8001:0x8006]) == "CD001"
}

func isVBoxXML(data []byte) bool {
	head := data
	if len(head) > 2048 {
		head = head[:2048]
	}
	s := string(head)
	return strings.Contains(s, "<VirtualBox") || strings.Contains(s, "http://www.virtualbox.org/")
}

func isOVATAR(data []byte) bool {
	if len(data) < 512 {
		return false
	}
	tr := tar.NewReader(bytes.NewReader(data))
	for i := 0; i < 8; i++ {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		l := strings.ToLower(hdr.Name)
		if strings.HasSuffix(l, ".ovf") || strings.HasSuffix(l, ".vbox") {
			return true
		}
	}
	return false
}

// InspectAppliance parses metadata from a .vbox, .ova/.ovf, .vdi, or .iso file.
func InspectAppliance(name string, data []byte) (*ApplianceInfo, error) {
	if IsISO9660(data) {
		return inspectISO(name, data)
	}
	if IsVDI(data) {
		return inspectVDI(name, data)
	}
	if isVBoxXML(data) {
		return inspectVBoxXML(name, data)
	}
	if isOVATAR(data) {
		return inspectOVA(name, data)
	}
	if strings.Contains(string(data[:min(len(data), 4096)]), "<Envelope") {
		return inspectOVFXML(name, data, int64(len(data)), nil)
	}
	return nil, fmt.Errorf("vbox: unrecognized VirtualBox / LiveCD image format (%s)", name)
}

func inspectISO(name string, data []byte) (*ApplianceInfo, error) {
	pvd := data[0x8000:0x8800]
	sysID := strings.TrimSpace(string(pvd[8:40]))
	volID := strings.TrimSpace(string(pvd[40:72]))
	volSpaceLE := binary.LittleEndian.Uint32(pvd[80:84])
	virtualSz := int64(volSpaceLE) * 2048
	if virtualSz <= 0 {
		virtualSz = int64(len(data))
	}

	bootable := false
	var bootCatLBA uint32
	if len(data) >= 0x9000 && data[0x8800] == 0 && string(data[0x8801:0x8806]) == "CD001" {
		bootSys := strings.TrimRight(string(data[0x8807:0x8827]), "\x00 ")
		if strings.Contains(strings.ToUpper(bootSys), "EL TORITO") {
			bootCatLBA = binary.LittleEndian.Uint32(data[0x8847:0x884B])
			catOff := int64(bootCatLBA) * 2048
			if catOff >= 0 && catOff+64 <= int64(len(data)) {
				if data[catOff] == 0x01 && data[catOff+32] == 0x88 {
					bootable = true
				}
			}
		}
	}

	var entries []string
	hasGUI := false
	rootRec := pvd[156 : 156+34]
	rootLBA := binary.LittleEndian.Uint32(rootRec[2:6])
	rootLen := binary.LittleEndian.Uint32(rootRec[10:14])
	for _, e := range readISODir(data, rootLBA, rootLen) {
		entries = append(entries, "/"+e.name)
		if strings.EqualFold(e.name, "cde") && e.isDir {
			for _, sub := range readISODir(data, e.lba, e.size) {
				entries = append(entries, "/cde/"+sub.name)
				if strings.EqualFold(sub.name, "optional") && sub.isDir {
					for _, pkg := range readISODir(data, sub.lba, sub.size) {
						ln := strings.ToLower(pkg.name)
						if strings.Contains(ln, "xvesa") || strings.Contains(ln, "xorg") || strings.Contains(ln, "flwm") || strings.Contains(ln, "wbar") {
							hasGUI = true
						}
					}
				}
			}
		}
	}
	if !hasGUI && (strings.Contains(strings.ToLower(name), "tinycore") || strings.Contains(strings.ToLower(volID), "tinycore")) {
		hasGUI = true
	}

	dispName := volID
	if dispName == "" {
		dispName = path.Base(name)
	}
	osType := "Linux_x86 (LiveCD)"
	if hasGUI {
		osType = "Linux_x86 Graphical LiveCD (X11/FLWM)"
	}
	_ = sysID
	return &ApplianceInfo{
		Kind:          "iso",
		Name:          dispName,
		OSType:        osType,
		RAMMB:         256,
		VRAMMB:        16,
		CPUCount:      1,
		DiskFormat:    "ISO9660 / El Torito",
		VirtualSize:   virtualSz,
		ImageSize:     int64(len(data)),
		BootableX86:   bootable,
		BootCatalog:   bootCatLBA,
		VolumeID:      volID,
		HasGUIExt:     hasGUI,
		AttachedMedia: entries,
		Notes:         "Bootable in WasmAny VirtualBox Ring-0 x86 WebAssembly Hypervisor (SeaBIOS + Bochs VBE SVGA).",
	}, nil
}

type isoDirEnt struct {
	name  string
	lba   uint32
	size  uint32
	isDir bool
}

func readISODir(data []byte, lba, length uint32) []isoDirEnt {
	off := int64(lba) * 2048
	end := off + int64(length)
	if off <= 0 || off >= int64(len(data)) {
		return nil
	}
	if end > int64(len(data)) {
		end = int64(len(data))
	}
	var out []isoDirEnt
	cur := off
	for cur+34 <= end {
		recLen := int64(data[cur])
		if recLen == 0 {
			nextSec := ((cur / 2048) + 1) * 2048
			if nextSec >= end {
				break
			}
			cur = nextSec
			continue
		}
		if cur+recLen > end {
			break
		}
		rec := data[cur : cur+recLen]
		extLBA := binary.LittleEndian.Uint32(rec[2:6])
		extLen := binary.LittleEndian.Uint32(rec[10:14])
		flags := rec[25]
		idLen := int(rec[32])
		if 33+idLen <= len(rec) && idLen > 0 {
			rawID := rec[33 : 33+idLen]
			if !(idLen == 1 && (rawID[0] == 0 || rawID[0] == 1)) {
				nm := strings.Split(string(rawID), ";")[0]
				nm = strings.TrimSuffix(nm, ".")
				suOff := 33 + idLen
				if suOff%2 == 1 {
					suOff++
				}
				if rr := parseRockRidgeName(rec[suOff:]); rr != "" {
					nm = rr
				}
				out = append(out, isoDirEnt{
					name:  nm,
					lba:   extLBA,
					size:  extLen,
					isDir: (flags & 0x02) != 0,
				})
			}
		}
		cur += recLen
	}
	return out
}

func parseRockRidgeName(su []byte) string {
	var b strings.Builder
	i := 0
	for i+4 <= len(su) {
		sig0, sig1 := su[i], su[i+1]
		ln := int(su[i+2])
		if ln < 4 || i+ln > len(su) {
			break
		}
		if sig0 == 'N' && sig1 == 'M' && ln > 5 {
			b.Write(su[i+5 : i+ln])
		}
		i += ln
	}
	return b.String()
}

func inspectVDI(name string, data []byte) (*ApplianceInfo, error) {
	if !IsVDI(data) {
		return nil, fmt.Errorf("vbox: invalid VDI header")
	}
	imgType := binary.LittleEndian.Uint32(data[0x4C:0x50])
	diskSize := int64(binary.LittleEndian.Uint64(data[0x170:0x178]))
	blockSize := binary.LittleEndian.Uint32(data[0x178:0x17C])
	blocksTotal := binary.LittleEndian.Uint32(data[0x180:0x184])
	blocksAlloc := binary.LittleEndian.Uint32(data[0x184:0x188])

	kindStr := "VDI (Dynamic)"
	if imgType == vdiFixed {
		kindStr = "VDI (Fixed)"
	}
	bootable := false
	if raw0, err := ReadVDISector0(data); err == nil && len(raw0) >= 512 {
		bootable = raw0[510] == 0x55 && raw0[511] == 0xAA
	}
	return &ApplianceInfo{
		Kind:        "vdi",
		Name:        path.Base(name),
		OSType:      "x86 PC Virtual Disk",
		RAMMB:       256,
		VRAMMB:      16,
		CPUCount:    1,
		DiskFormat:  fmt.Sprintf("%s (blockSize=%dKB, alloc=%d/%d)", kindStr, blockSize/1024, blocksAlloc, blocksTotal),
		VirtualSize: diskSize,
		ImageSize:   int64(len(data)),
		BootableX86: bootable,
	}, nil
}

// ReadVDISector0 reads the first 512-byte sector (MBR) from a Dynamic or Fixed VirtualBox .vdi image.
func ReadVDISector0(data []byte) ([]byte, error) {
	if !IsVDI(data) {
		return nil, fmt.Errorf("vbox: not a VDI image")
	}
	offBlocks := binary.LittleEndian.Uint32(data[0x154:0x158])
	offData := binary.LittleEndian.Uint32(data[0x158:0x15C])
	imgType := binary.LittleEndian.Uint32(data[0x4C:0x50])
	if imgType == vdiFixed {
		if int(offData)+512 > len(data) {
			return nil, fmt.Errorf("vbox: truncated fixed VDI")
		}
		return data[offData : offData+512], nil
	}
	if int(offBlocks)+4 > len(data) {
		return nil, fmt.Errorf("vbox: truncated VDI block map")
	}
	physIdx := binary.LittleEndian.Uint32(data[offBlocks : offBlocks+4])
	if physIdx >= 0xFFFFFFFE {
		return make([]byte, 512), nil
	}
	blockSize := binary.LittleEndian.Uint32(data[0x178:0x17C])
	pos := int64(offData) + int64(physIdx)*int64(blockSize)
	if pos+512 > int64(len(data)) {
		return nil, fmt.Errorf("vbox: VDI block 0 out of bounds")
	}
	return data[pos : pos+512], nil
}

// ConvertVDIToRaw expands a VirtualBox .vdi image (up to maxBytes) into a flat raw disk image
// suitable for direct IDE/VirtIO block execution in the WasmAny x86 hypervisor.
func ConvertVDIToRaw(data []byte, maxBytes int64) ([]byte, error) {
	if !IsVDI(data) {
		return nil, fmt.Errorf("vbox: invalid VDI signature")
	}
	imgType := binary.LittleEndian.Uint32(data[0x4C:0x50])
	offBlocks := binary.LittleEndian.Uint32(data[0x154:0x158])
	offData := binary.LittleEndian.Uint32(data[0x158:0x15C])
	diskSize := int64(binary.LittleEndian.Uint64(data[0x170:0x178]))
	blockSize := int64(binary.LittleEndian.Uint32(data[0x178:0x17C]))
	blocksTotal := int(binary.LittleEndian.Uint32(data[0x180:0x184]))

	if diskSize <= 0 || blockSize <= 0 {
		return nil, fmt.Errorf("vbox: invalid VDI geometry (disk=%d block=%d)", diskSize, blockSize)
	}
	if maxBytes > 0 && diskSize > maxBytes {
		return nil, fmt.Errorf("vbox: VDI virtual size %d exceeds limit %d", diskSize, maxBytes)
	}
	out := make([]byte, diskSize)
	if imgType == vdiFixed {
		avail := int64(len(data)) - int64(offData)
		if avail > 0 {
			copy(out, data[offData:int64(offData)+min(diskSize, avail)])
		}
		return out, nil
	}
	for b := 0; b < blocksTotal; b++ {
		entOff := int(offBlocks) + b*4
		if entOff+4 > len(data) {
			break
		}
		phys := binary.LittleEndian.Uint32(data[entOff : entOff+4])
		if phys >= 0xFFFFFFFE {
			continue
		}
		srcPos := int64(offData) + int64(phys)*blockSize
		dstPos := int64(b) * blockSize
		if srcPos >= int64(len(data)) || dstPos >= diskSize {
			continue
		}
		n := min(blockSize, min(int64(len(data))-srcPos, diskSize-dstPos))
		copy(out[dstPos:dstPos+n], data[srcPos:srcPos+n])
	}
	return out, nil
}

type vboxDocXML struct {
	Machine struct {
		Name     string `xml:"name,attr"`
		OSType   string `xml:"OSType,attr"`
		MediaReg struct {
			DVDs []struct {
				Location string `xml:"location,attr"`
			} `xml:"DVDImages>Image"`
			HardDisks []struct {
				Location string `xml:"location,attr"`
				Format   string `xml:"format,attr"`
			} `xml:"HardDisks>HardDisk"`
		} `xml:"MediaRegistry"`
		Hardware struct {
			CPU struct {
				Count int `xml:"count,attr"`
			} `xml:"CPU"`
			Memory struct {
				RAMSize int `xml:"RAMSize,attr"`
			} `xml:"Memory"`
			Display struct {
				VRAMSize int `xml:"VRAMSize,attr"`
			} `xml:"Display"`
		} `xml:"Hardware"`
	} `xml:"Machine"`
}

func inspectVBoxXML(name string, data []byte) (*ApplianceInfo, error) {
	var doc vboxDocXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("vbox: parse .vbox XML: %w", err)
	}
	ram := doc.Machine.Hardware.Memory.RAMSize
	if ram <= 0 {
		ram = 256
	}
	vram := doc.Machine.Hardware.Display.VRAMSize
	if vram <= 0 {
		vram = 16
	}
	cpus := doc.Machine.Hardware.CPU.Count
	if cpus <= 0 {
		cpus = 1
	}
	var media []string
	for _, d := range doc.Machine.MediaReg.DVDs {
		if d.Location != "" {
			media = append(media, "DVD: "+d.Location)
		}
	}
	for _, hd := range doc.Machine.MediaReg.HardDisks {
		if hd.Location != "" {
			media = append(media, fmt.Sprintf("HDD (%s): %s", hd.Format, hd.Location))
		}
	}
	mName := doc.Machine.Name
	if mName == "" {
		mName = path.Base(name)
	}
	return &ApplianceInfo{
		Kind:          "vbox",
		Name:          mName,
		OSType:        doc.Machine.OSType,
		RAMMB:         ram,
		VRAMMB:        vram,
		CPUCount:      cpus,
		DiskFormat:    "VirtualBox Machine XML (.vbox)",
		ImageSize:     int64(len(data)),
		BootableX86:   true,
		AttachedMedia: media,
	}, nil
}

func inspectOVA(name string, data []byte) (*ApplianceInfo, error) {
	tr := tar.NewReader(bytes.NewReader(data))
	var ovfBytes []byte
	var media []string
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if strings.HasSuffix(strings.ToLower(hdr.Name), ".ovf") {
			ovfBytes, _ = io.ReadAll(io.LimitReader(tr, 4<<20))
		} else if !hdr.FileInfo().IsDir() {
			media = append(media, fmt.Sprintf("%s (%d bytes)", hdr.Name, hdr.Size))
		}
	}
	if len(ovfBytes) > 0 {
		return inspectOVFXML(name, ovfBytes, int64(len(data)), media)
	}
	return &ApplianceInfo{
		Kind:          "ova",
		Name:          path.Base(name),
		OSType:        "OVF Appliance",
		RAMMB:         256,
		VRAMMB:        16,
		CPUCount:      1,
		ImageSize:     int64(len(data)),
		AttachedMedia: media,
	}, nil
}

func inspectOVFXML(name string, ovfData []byte, totalSize int64, media []string) (*ApplianceInfo, error) {
	dec := xml.NewDecoder(bytes.NewReader(ovfData))
	vmName := path.Base(name)
	osType := "Linux / x86"
	ramMB := 256
	cpus := 1
	var curElem string
	var resType int
	var vQuantity int
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			curElem = t.Name.Local
			if curElem == "VirtualSystem" {
				for _, a := range t.Attr {
					if a.Name.Local == "id" && a.Value != "" {
						vmName = a.Value
					}
				}
			} else if curElem == "OperatingSystemSection" {
				for _, a := range t.Attr {
					if a.Name.Local == "osType" && a.Value != "" {
						osType = a.Value
					}
				}
			} else if curElem == "Item" {
				resType, vQuantity = 0, 0
			}
		case xml.CharData:
			val := strings.TrimSpace(string(t))
			if val == "" {
				continue
			}
			switch curElem {
			case "Name":
				if vmName == path.Base(name) {
					vmName = val
				}
			case "ResourceType":
				resType, _ = strconv.Atoi(val)
			case "VirtualQuantity":
				vQuantity, _ = strconv.Atoi(val)
			}
		case xml.EndElement:
			if t.Name.Local == "Item" {
				if resType == 3 && vQuantity > 0 {
					cpus = vQuantity
				} else if resType == 4 && vQuantity > 0 {
					if vQuantity > 65536 {
						ramMB = vQuantity / (1024 * 1024)
					} else {
						ramMB = vQuantity
					}
				}
			}
			curElem = ""
		}
	}
	return &ApplianceInfo{
		Kind:          "ova",
		Name:          vmName,
		OSType:        osType,
		RAMMB:         ramMB,
		VRAMMB:        16,
		CPUCount:      cpus,
		DiskFormat:    "Open Virtualization Appliance (.ova/.ovf)",
		ImageSize:     totalSize,
		BootableX86:   true,
		AttachedMedia: media,
	}, nil
}
